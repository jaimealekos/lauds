# -*- coding: utf-8 -*-
"""Envoltorio de ffmpeg/ffprobe: analisis, extraccion, codificacion y VMAF.

Todo lo que lanza un proceso largo acepta un `cancelar` (un callable que devuelve
True cuando hay que abortar) y un `progreso` que recibe fraccion 0..1 y fps.
"""
from __future__ import annotations

import json
import os
import re
import subprocess
import tempfile
import threading
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any, Callable

from .config import config

# Sin ventana de consola al lanzar procesos desde la GUI en Windows
_SIN_VENTANA = subprocess.CREATE_NO_WINDOW if os.name == "nt" else 0


class CancelarCodificacion(Exception):
    """Se aborto a peticion del usuario."""


# Las direcciones de los contextos de ffmpeg ("[matroska @ 0000014d2c772bc0]")
# solo estorban al leer el motivo.
_RE_DIRECCION = re.compile(r"\s@\s(?:0x)?[0-9a-fA-F]+(?=\])")


def _motivo(salida: str, lineas: int = 2, limite: int = 300) -> str:
    """El motivo del fallo, sacado de lo que ffmpeg dejo escrito.

    Se cogen las PRIMERAS lineas y no las ultimas: ffmpeg cuenta el problema y
    despues encadena las consecuencias, asi que el final del volcado habla de
    hilos que terminan y de ficheros que no se escribieron, nunca de por que.
    Como los procesos largos se lanzan siempre con `-loglevel error`, ahi no hay
    otra cosa que errores y no hace falta filtrar el progreso.
    """
    utiles: list[str] = []
    for linea in (salida or "").splitlines():
        limpia = _RE_DIRECCION.sub("", linea).strip()
        if limpia:
            utiles.append(limpia)
        if len(utiles) >= lineas:
            break
    return "; ".join(utiles)[:limite]


class FalloFfmpeg(RuntimeError):
    """Fallo de ffmpeg, con el motivo dentro del mensaje.

    `ffmpeg devolvio 1` a secas no deja arreglar nada. La linea que explica el
    fallo estaba capturada en `salida` desde el principio, pero no la leia nadie:
    se guardaba en el atributo y el mensaje se quedaba con el numero.
    """

    def __init__(self, mensaje: str, salida: str = "") -> None:
        razon = _motivo(salida)
        super().__init__(f"{mensaje} -- {razon}" if razon else mensaje)
        self.salida = salida


class EstacionPerdida(FalloFfmpeg):
    """La estacion GPU dejo de responder a mitad de una orden."""


@dataclass
class Pista:
    indice: int
    tipo: str
    codec: str
    idioma: str = ""
    titulo: str = ""
    canales: int = 0
    extra: dict[str, Any] = field(default_factory=dict)


@dataclass
class Analisis:
    ruta: str
    duracion: float
    tamano: int
    contenedor: str
    ancho: int = 0
    alto: int = 0
    fps: float = 0.0
    codec_video: str = ""
    bitrate_total: float = 0.0
    pistas: list[Pista] = field(default_factory=list)

    @property
    def audio(self) -> list[Pista]:
        return [p for p in self.pistas if p.tipo == "audio"]

    @property
    def subtitulos(self) -> list[Pista]:
        return [p for p in self.pistas if p.tipo == "subtitle"]

    @property
    def adjuntos(self) -> list[Pista]:
        return [p for p in self.pistas if p.tipo == "attachment"]

    @property
    def idiomas_audio(self) -> list[str]:
        return [p.idioma or "?" for p in self.audio]


def _espera(clave: str, defecto: int) -> int:
    """Segundos concedidos a una operacion, de config.json.

    Todas las esperas son finitas y configurables a proposito: antes de que la
    app se congele en una pelicula, prefiere abandonarla y seguir con la
    siguiente.
    """
    try:
        return int(config().get("tiempos", {}).get(clave, defecto))
    except Exception:  # noqa: BLE001 - la configuracion no puede tumbar nada
        return defecto


def ejecutar(cmd: list[str], timeout: int | None = None,
             cwd: str | None = None) -> subprocess.CompletedProcess:
    """Lanza un proceso corto y captura su salida. Sin ventana de consola."""
    return subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8",
                          errors="replace", timeout=timeout, cwd=cwd,
                          creationflags=_SIN_VENTANA)


_capacidades: list[str] | None = None


def lo_que_falta(refrescar: bool = False) -> list[str]:
    """Que le falta a este ffmpeg para poder trabajar. Lista vacia = todo bien.

    No basta con que ffmpeg exista: hay compilaciones sin libx265 (no codifica) y
    muchas sin libvmaf (no puede medir la calidad, que es la pieza sobre la que
    se decide todo). Sin esta comprobacion, cada pelicula gastaba su sonda o su
    codificacion entera para morir con un error de ffmpeg al final.

    Se pregunta una vez y se guarda: son dos procesos de ~100 ms.
    """
    global _capacidades
    if _capacidades is not None and not refrescar:
        return list(_capacidades)

    cfg = config()
    falta = []
    if not cfg.ffmpeg:
        falta.append("ffmpeg")
    if not cfg.ffprobe:
        falta.append("ffprobe")
    if not falta:
        try:
            cods = ejecutar([cfg.ffmpeg, "-hide_banner", "-encoders"],
                            timeout=30).stdout or ""
            filtros = ejecutar([cfg.ffmpeg, "-hide_banner", "-filters"],
                               timeout=30).stdout or ""
        except (OSError, subprocess.SubprocessError):
            falta.append("un ffmpeg que responda")
        else:
            if "libx265" not in cods:
                falta.append("libx265 (este ffmpeg no codifica H.265)")
            if "libvmaf" not in filtros:
                falta.append("libvmaf (sin el no se puede medir la calidad)")
    _capacidades = falta
    return list(falta)


_ejecutar = ejecutar  # alias interno historico


def _etiqueta(etiquetas: dict, clave: str) -> str:
    """Lee una etiqueta de pista sin que la caja de las letras importe.

    Matroska guarda el idioma en DOS sitios distintos y ffprobe los devuelve con
    nombres que solo se diferencian en mayusculas:

      - el elemento Language de la pista -> `language`
      - una etiqueta del bloque Tags     -> `LANGUAGE` (la convencion de
        Matroska es escribir los nombres de Tags en mayusculas)

    Cuando un fichero trae la segunda, ffmpeg la sobrescribe encima de la
    primera —su diccionario de metadatos compara claves sin distinguir caja— y
    solo queda `LANGUAGE`. Al recodificar, el multiplexor la devuelve al
    elemento de la pista y sale `language`. Misma pista, mismo idioma, otro
    nombre de clave: buscando solo en minusculas, el original salia "sin idioma" y
    el resultado con "eng", y la verificacion tiraba a la basura una codificacion
    de 55 minutos que estaba perfecta.
    """
    v = etiquetas.get(clave)
    if v is None:
        for k, valor in etiquetas.items():
            if k.lower() == clave:
                v = valor
                break
    return (v or "").strip()


def analizar(ruta: str | Path) -> Analisis:
    """ffprobe completo del fichero."""
    cfg = config()
    ruta = str(ruta)
    proc = _ejecutar([cfg.ffprobe, "-v", "error", "-print_format", "json",
                      "-show_format", "-show_streams", ruta],
                     timeout=_espera("analisis", 180))
    if proc.returncode != 0:
        raise FalloFfmpeg(f"ffprobe no pudo leer {os.path.basename(ruta)}", proc.stderr)
    d = json.loads(proc.stdout or "{}")
    fmt = d.get("format", {})

    a = Analisis(
        ruta=ruta,
        duracion=float(fmt.get("duration") or 0.0),
        tamano=int(fmt.get("size") or 0),
        contenedor=(fmt.get("format_name") or "").split(",")[0],
        bitrate_total=float(fmt.get("bit_rate") or 0.0),
    )
    for s in d.get("streams", []):
        tipo = s.get("codec_type", "")
        etiquetas = s.get("tags", {}) or {}
        p = Pista(
            indice=int(s.get("index", 0)),
            tipo=tipo,
            codec=s.get("codec_name", "") or "",
            idioma=_etiqueta(etiquetas, "language").lower(),
            titulo=_etiqueta(etiquetas, "title"),
            canales=int(s.get("channels") or 0),
            extra={"disposition": s.get("disposition", {})},
        )
        a.pistas.append(p)
        if tipo == "video" and not a.codec_video and not s.get("disposition", {}).get("attached_pic"):
            a.codec_video = p.codec
            a.ancho = int(s.get("width") or 0)
            a.alto = int(s.get("height") or 0)
            a.fps = _fraccion(s.get("avg_frame_rate") or s.get("r_frame_rate") or "0/0")
    if a.duracion <= 0:
        for s in d.get("streams", []):
            if s.get("duration"):
                a.duracion = float(s["duration"])
                break
    return a


def _fraccion(txt: str) -> float:
    try:
        n, _, d = txt.partition("/")
        return float(n) / float(d) if d and float(d) else float(n or 0)
    except (ValueError, ZeroDivisionError):
        return 0.0


# ---------------------------------------------------------------------------
# Ejecucion con progreso
# ---------------------------------------------------------------------------
_RE_PROGRESO = re.compile(r"^(out_time_ms|frame|fps|total_size|progress)=(.*)$")


class SeHaceMasGrande(FalloFfmpeg):
    """El resultado ha superado al original y ya no puede ahorrar nada.

    No es un fallo de ffmpeg: es una respuesta. Se corta ahi porque a partir de
    ese byte la codificacion solo puede empeorar, y terminarla es gastar horas
    de CPU para que la verificacion la rechace por tamaño al final. Paso con dos
    peliculas la misma noche —«Olympia 2» (1,97 -> 2,54 GB) y «Musica en la
    oscuridad» (1,67 -> 1,90 GB)—, ambas de grano grueso, donde la sonda midio
    en tramos que no representaban al resto.
    """


class SeAtascó(FalloFfmpeg):
    """ffmpeg dejo de avanzar y hubo que matarlo.

    Se trata como cualquier otro fallo: esta pelicula se abandona y la cola sigue
    con la siguiente. Vale mas perder una que quedarse clavado en ella.
    """


def _bulto(bytes_: int) -> str:
    """Un tamaño en la unidad que se lee, no siempre en GB."""
    if bytes_ >= 2 ** 30:
        return f"{bytes_ / 2**30:.2f} GB"
    if bytes_ >= 2 ** 20:
        return f"{bytes_ / 2**20:.0f} MB"
    return f"{bytes_} bytes"


def _reloj(segundos: float) -> str:
    if segundos < 90:
        return f"{segundos:.0f} s"
    if segundos < 5400:
        return f"{segundos / 60:.0f} min"
    return f"{segundos / 3600:.1f} h"


def _vigilante(proc: subprocess.Popen, estado: dict,
               sin_avance: float, total: float) -> None:
    """Mata el proceso si deja de avanzar o si se pasa del tiempo total.

    Sin esto, un ffmpeg atascado deja el bucle de lectura esperando para siempre:
    no hay excepcion, no hay error, no hay nada. Solo una cola parada toda la
    noche. Un vigilante aparte es la unica forma de enterarse.
    """
    arranque = time.monotonic()
    while proc.poll() is None:
        ahora_ = time.monotonic()
        if estado["ultimo"] == float("inf"):
            quieto = 0.0
        else:
            quieto = ahora_ - estado["ultimo"]
        if quieto > sin_avance:
            estado["motivo"] = (f"sin dar señales durante {_reloj(quieto)} "
                                f"(el limite es {_reloj(sin_avance)})")
        elif total > 0 and ahora_ - arranque > total:
            estado["motivo"] = (f"llevaba {_reloj(ahora_ - arranque)}, mucho mas "
                                f"de lo que deberia costar ({_reloj(total)})")
        if estado["motivo"]:
            try:
                proc.kill()
            except OSError:
                pass
            return
        time.sleep(2.0)


def _lanzar_con_progreso(cmd: list[str], duracion: float,
                         progreso: Callable[[float, float], None] | None,
                         cancelar: Callable[[], bool] | None,
                         etiqueta: str,
                         sin_avance: float = 0.0,
                         total: float = 0.0,
                         tope_bytes: int = 0) -> str:
    """Lanza ffmpeg con -progress y traduce la salida a fraccion completada.

    **stderr va a un fichero, no a una tuberia.** Aqui solo se lee stdout, asi
    que una tuberia de stderr se llena (~64 KB en Windows), ffmpeg se bloquea
    escribiendo, no cierra stdout, y el bucle de abajo espera para siempre.

    No es hipotetico: pasa con cualquier pelicula de marcas de tiempo rotas,
    porque `non monotonically increasing dts` se emite a nivel de error una vez
    por fotograma afectado y llena 64 KB en unos miles de fotogramas. Colgo
    'Our Blushing Brides' (1930) nueve horas y media al llegar al final.
    """
    cfg = config()
    es_gpu = _motor().actual() == "gpu"
    cmd = [*cmd[:1], "-nostdin", "-hide_banner", "-loglevel", "error",
           "-progress", "pipe:1", "-nostats", *cmd[1:]]

    sin_avance = sin_avance or float(cfg.get("tiempos", {}).get("sin_avance", 300))

    registro = tempfile.NamedTemporaryFile(
        mode="w+", suffix=".err", dir=str(cfg.trabajo), delete=False,
        encoding="utf-8", errors="replace")
    fps_actual = 0.0
    # En la GPU el encargo puede esperar en cola antes de arrancar: el plazo de
    # "sin avance" no empieza hasta que llega la primera linea de progreso.
    estado: dict[str, Any] = {
        "ultimo": float("inf") if es_gpu else time.monotonic(),
        "motivo": "", "gordo": 0}
    try:
        if es_gpu:
            est = _motor().estacion()
            if est is None:
                raise EstacionPerdida(
                    f"{etiqueta}: estación GPU perdida: no está configurada")
            origen_nombre = ""
            for i, arg in enumerate(cmd):
                if arg == "-i" and i + 1 < len(cmd):
                    origen_nombre = os.path.basename(cmd[i + 1])
                    break
            etiqueta_est = (f"{etiqueta} · {origen_nombre}"
                            if origen_nombre else etiqueta)
            proc = est.popen(cmd[1:], cwd=None, stderr=registro,
                             etiqueta=etiqueta_est, duracion=duracion)
        else:
            proc = subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=registro,
                                    text=True, encoding="utf-8", errors="replace",
                                    creationflags=_SIN_VENTANA)
        guardia = threading.Thread(target=_vigilante,
                                   args=(proc, estado, sin_avance, total),
                                   daemon=True)
        guardia.start()
        try:
            for linea in proc.stdout:  # type: ignore[union-attr]
                estado["ultimo"] = time.monotonic()
                if cancelar and cancelar():
                    proc.kill()
                    proc.wait(timeout=10)
                    raise CancelarCodificacion(etiqueta)
                m = _RE_PROGRESO.match(linea.strip())
                if not m:
                    continue
                clave, valor = m.group(1), m.group(2)
                if clave == "fps":
                    try:
                        fps_actual = float(valor)
                    except ValueError:
                        pass
                elif clave == "total_size" and tope_bytes > 0:
                    # En cuanto pasa al original, seguir es tirar CPU: el
                    # resultado ya no puede ahorrar nada y la verificacion lo
                    # rechazaria por tamaño despues de horas.
                    try:
                        if int(valor) > tope_bytes:
                            estado["gordo"] = int(valor)
                            proc.kill()
                            break
                    except ValueError:
                        pass
                elif clave == "out_time_ms" and progreso and duracion > 0:
                    try:
                        hechos = int(valor) / 1_000_000.0
                        progreso(min(1.0, max(0.0, hechos / duracion)), fps_actual)
                    except ValueError:
                        pass
            proc.wait()
        finally:
            if proc.poll() is None:
                proc.kill()
            if proc.stdout:
                proc.stdout.close()
            guardia.join(timeout=5)

        registro.flush()
        registro.seek(0)
        err = _cola_de_texto(registro, 8000)
        if getattr(proc, "perdida", False):
            raise EstacionPerdida(
                f"{etiqueta}: {err.strip() or 'estación GPU perdida'}")
        if estado["gordo"]:
            raise SeHaceMasGrande(
                f"{etiqueta}: el resultado ya ocupa {_bulto(estado['gordo'])} "
                f"y el original son {_bulto(tope_bytes)}", err[-2000:])
        if estado["motivo"]:
            raise SeAtascó(f"{etiqueta}: {estado['motivo']}. Se abandona esta "
                           f"pelicula y se sigue con la siguiente.", err[-2000:])
        if proc.returncode != 0:
            raise FalloFfmpeg(f"{etiqueta}: ffmpeg devolvio {proc.returncode}",
                              err[-2000:])
        return err
    finally:
        try:
            registro.close()
            os.remove(registro.name)
        except OSError:
            pass


def _cola_de_texto(fichero, limite: int) -> str:
    """Las ultimas `limite` letras del fichero. Puede tener megabytes de avisos."""
    try:
        fichero.seek(0, os.SEEK_END)
        tam = fichero.tell()
        fichero.seek(max(0, tam - limite))
        return fichero.read()
    except OSError:
        return ""


# ---------------------------------------------------------------------------
# Operaciones
# ---------------------------------------------------------------------------
def extraer_referencia(origen: str, inicio: float, duracion: float, destino: str,
                       cfr: bool = True) -> str:
    """Corta un trozo de video para usarlo como referencia del VMAF.

    Por defecto **decodifica y rehace el segmento a cadencia constante, sin
    perdida**, en vez de copiarlo tal cual. Cuesta medio segundo y ~180 MB por
    muestra, y evita el problema que tumbaba peliculas enteras:

    Cortar con `-c copy` arrastra las marcas de tiempo del original, y buena
    parte de esta filmoteca las tiene irregulares —E.T. llega a repetir la marca
    0.125 dos veces—. libvmaf empareja por marca de tiempo, asi que emparejaba
    fotogramas que no se correspondian y devolvia 44 donde la verdad era 96.
    Reordenar los filtros no lo arregla: se probaron `fps` antes y despues de
    `setpts`, y con `settb`, y las tres daban lo mismo. El problema no esta en
    como se compara, sino en unas marcas que ya vienen rotas.

    Con la referencia rehecha a cadencia constante, lo que se codifica encima
    hereda esa linea temporal limpia y el emparejamiento es exacto. Ademas se
    parece mas a lo que hace la codificacion real, que tambien decodifica antes.
    """
    cfg = config()
    if cfr:
        tasa = cadencia(origen)
        cmd = [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
               "-ss", f"{inicio:.3f}", "-t", f"{duracion:.3f}", "-i", origen,
               "-map", "0:v:0", "-vf", f"fps={tasa},format=yuv420p",
               "-c:v", "libx264", "-qp", "0", "-preset", "ultrafast", destino]
        proc = _ejecutar(cmd, timeout=_espera('analisis', 600))
        if proc.returncode == 0 and os.path.exists(destino) and os.path.getsize(destino):
            return destino
        # si no se pudo decodificar, al menos intentar la copia cruda

    cmd = [cfg.ffmpeg, "-y", "-ss", f"{inicio:.3f}", "-t", f"{duracion:.3f}",
           "-i", origen, "-map", "0:v:0", "-c", "copy", "-avoid_negative_ts", "1",
           destino]
    proc = _ejecutar(cmd, timeout=600)
    if proc.returncode != 0 or not os.path.exists(destino) or os.path.getsize(destino) == 0:
        raise FalloFfmpeg("No se pudo extraer el segmento de referencia", proc.stderr)
    return destino


# Que subtitulos admite cada contenedor tal cual, y a cual convertir el texto
# que no admite. Copiar es siempre lo preferible: convertir aplana (un ASS con
# posiciones y estilos pierde las dos cosas al pasar a SRT), asi que solo se
# convierte lo que el contenedor rechazaria de plano.
_SUBS_ADMITIDOS = {
    "mkv": {"subrip", "srt", "ass", "ssa", "webvtt",
            "hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle"},
    "mp4": {"mov_text"},
}
_SUB_TEXTO_NATIVO = {"mkv": "srt", "mp4": "mov_text"}

# De una pista de imagen no sale texto sin OCR: si el contenedor de salida no la
# admite, no hay conversion posible.
_SUBS_DE_IMAGEN = {"hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub"}

# Lo que SI se puede convertir a texto plano. Es una lista blanca a proposito:
# antes se daba por convertible todo lo que no fuese imagen, y eso incluia el
# teletexto de las grabaciones de TDT. `dvb_teletext` no entra en el codificador
# de srt —«Error while opening encoder»— y ffmpeg muere en el fotograma cero
# dejando un fichero de cero bytes: una grabacion de la tele se abandonaba en
# tres segundos sin que nadie supiera por que.
_SUBS_DE_TEXTO = {
    "subrip", "srt", "ass", "ssa", "webvtt", "mov_text", "text",
    "subviewer", "subviewer1", "microdvd", "sami", "realtext", "vplayer",
    "mpl2", "jacosub", "pjs", "stl",
}


def _familia_contenedor(ruta: str) -> str:
    """Familia de contenedor, por la extension. Cadena vacia = no se sabe."""
    ext = Path(ruta).suffix.lower().lstrip(".")
    if ext in ("mkv", "mka"):
        return "mkv"
    if ext in ("mp4", "m4v", "mov"):
        return "mp4"
    return ""


def familia_destino(origen: str) -> str:
    """En que contenedor se escribe el resultado de codificar `origen`.

    **El nombre del fichero no lo dice**, y es a proposito: el resultado conserva
    la extension del original, sea la que sea, para que Plex vea la misma ruta de
    siempre y no pierda la caratula ni el titulo que hayas puesto a mano. Un
    original `.avi` acaba siendo un Matroska llamado `.avi`.

    Por eso esta decision vive aqui y no se deduce de la extension del destino:
    ahi ya no queda ni rastro de cual es el contenedor de verdad. Y por eso el
    muxer se le pasa a ffmpeg con `-f`, que si no lo elegiria por el nombre.

    Un MP4 se queda en MP4 —admite HEVC de sobra— y todo lo demas pasa a lo que
    diga `codificacion.contenedor`, que para eso sigue estando.
    """
    if _familia_contenedor(origen) == "mp4":
        return "mp4"
    pedido = config().codificacion.get("contenedor", "mkv")
    return _familia_contenedor(f"x.{str(pedido).lstrip('.')}") or "mkv"


def marcas_rotas(origen: str, muestra: float = 30.0) -> str:
    """Averigua si el fichero trae las marcas de tiempo rotas. '' = esta sano.

    Se copia un tramo TAL CUAL —sin decodificar— y se mira si sale con la
    duracion que se ha pedido. Es la prueba mas barata que existe (copiar no
    cuesta CPU) y detecta justo lo que hace daño: un origen cuyas marcas no se
    pueden arrastrar es un origen que la codificacion va a estropear.

    Y estropear no es poca cosa: en el partido del 66 entraron 145.130
    fotogramas y salieron 92.588, con la pelicula estirada de 5.805 a 7.288
    segundos. ffmpeg descarta los fotogramas cuya marca va hacia atras, y ese
    fichero tenia 202 paquetes sin marca ninguna.
    """
    cfg = config()
    try:
        info = analizar(origen)
    except (FalloFfmpeg, ValueError, OSError, subprocess.SubprocessError):
        return ""
    if info.duracion <= muestra * 2:
        return ""                        # demasiado corto para muestrear

    with tempfile.TemporaryDirectory(dir=str(cfg.trabajo)) as tmp:
        trozo = os.path.join(tmp, "marcas.mkv")
        inicio = info.duracion * 0.4
        proc = _ejecutar(
            [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
             "-ss", f"{inicio:.3f}", "-t", f"{muestra:.3f}", "-i", origen,
             "-map", "0:v:0", "-c", "copy", "-f", "matroska", trozo],
            timeout=_espera("analisis", 180))
        if proc.returncode != 0 or not os.path.exists(trozo)                 or os.path.getsize(trozo) == 0:
            return "no se puede copiar un tramo sin decodificarlo"
        try:
            sale = analizar(trozo).duracion
        except (FalloFfmpeg, ValueError, OSError, subprocess.SubprocessError):
            return "el tramo copiado no se puede ni leer"

    # Solo se mira que NO SE QUEDE CORTO. Pasarse es normal y no significa nada:
    # cortar por copia arranca en el fotograma clave anterior al punto pedido,
    # asi que con GOP largo salen tramos mas largos —una pelicula sana de 8,8 GB
    # devuelve 38,6 s cuando se le piden 30—. Quedarse corto, en cambio, es que
    # los paquetes no se pueden colocar en una linea temporal: el partido del 66
    # devolvia 45 s de los 120 pedidos, cuando no fallaba directamente.
    if sale < muestra * 0.75:
        return (f"un tramo de {muestra:.0f} s copiado tal cual sale de "
                f"{sale:.1f} s")
    return ""


def remuxar_normalizando(origen: str, destino: str,
                         cancelar: Callable[[], bool] | None = None,
                         progreso: Callable[[float, float], None] | None = None,
                         duracion: float = 0.0) -> str:
    """Reescribe el fichero con marcas de tiempo nuevas, SIN tocar el contenido.

    Todas las pistas se copian: ni un fotograma se recodifica ni una muestra de
    audio se remuestrea, asi que el resultado sigue siendo bit a bit el mismo
    material y la verificacion posterior —que compara codec y canales del
    audio— sigue teniendo sentido.

    Lo que cambia son los relojes, y cambian A LA VEZ para todas las pistas:
    `+igndts` tira las marcas de decodificacion rotas, `+genpts` fabrica las de
    presentacion a partir del orden de los paquetes, y `make_zero` desplaza el
    conjunto para que empiece en cero. Ese desplazamiento es el MISMO para
    video y audio —medido en el partido del 66: 0,569 s en las dos pistas—, que
    es exactamente lo que hay que garantizar para no desincronizarlas.

    `-max_interleave_delta 0` evita que el multiplexor se guarde paquetes
    esperando a la otra pista cuando una de las dos viene con huecos.
    """
    cfg = config()
    cmd = [cfg.ffmpeg, "-y",
           "-fflags", "+genpts+igndts",
           "-i", origen,
           "-map", "0:v:0", "-map", "0:a?",
           "-map_metadata", "0", "-map_chapters", "0",
           "-c:v", "copy", "-c:a", "copy"]
    # Los subtitulos, por el mismo camino que la codificacion: un `-c copy` a
    # secas contra Matroska muere con lo que Matroska no admite, y enderezar el
    # fichero no puede ser una segunda forma de perderlo.
    cmd += _plan_subtitulos(origen, "mkv")
    cmd += ["-map", "0:t?", "-c:t", "copy"]
    cmd += ["-avoid_negative_ts", "make_zero",
            "-max_interleave_delta", "0",
            "-f", "matroska", destino]
    # El enderezado es copia y siempre va en el NAS, aunque el trabajo use GPU.
    with _motor().usar("cpu"):
        _lanzar_con_progreso(cmd, duracion, progreso, cancelar, "enderezado")
    if not os.path.exists(destino) or os.path.getsize(destino) == 0:
        raise FalloFfmpeg("enderezado: no se genero el fichero")
    return destino


def destino_de_subtitulo(codec: str, familia: str) -> str | None:
    """Que hacer con una pista de subtitulos: 'copy', a que convertirla, o None.

    None significa dejarla fuera, y es la respuesta por defecto: solo se
    convierte lo que consta como texto. Al reves —dar por convertible todo lo
    que no fuese imagen— es como el teletexto de las grabaciones de TDT acababa
    entrando en el codificador de srt, que lo rechaza al abrirse y se lleva por
    delante la codificacion entera en el fotograma cero.
    """
    admitidos = _SUBS_ADMITIDOS.get(familia)
    if not admitidos:
        return "copy"                       # contenedor raro: como siempre
    c = (codec or "").lower()
    if not c or c in admitidos:
        return "copy"
    if c in _SUBS_DE_TEXTO:
        return _SUB_TEXTO_NATIVO[familia]
    return None


def _plan_subtitulos(origen: str, familia: str) -> list[str]:
    """Como llevar cada pista de subtitulos al contenedor de salida.

    `familia` se recibe hecha, no se deduce del nombre del destino: desde que el
    resultado conserva la extension del original, el nombre miente sobre lo que
    lleva dentro y preguntarselo daria la respuesta equivocada.

    Un `-c:s copy` a secas rompe en un caso de todos los dias: `mov_text`, que es
    el subtitulo de texto corriente dentro de un MP4, Matroska no lo admite, y
    ffmpeg aborta la codificacion entera en el fotograma cero con "Subtitle codec
    mov_text (94213) is not supported". Y lo hace DESPUES de la sonda, que va en
    `solo_video` y por eso pasa sin enterarse: se tira el rato largo de medir
    para morir al empezar de verdad.

    Asi que se decide pista por pista: copiar cuando el contenedor lo acepta, y
    convertir a su formato de texto nativo solo cuando no. Un codec que ffprobe
    no sepa nombrar se copia, que es lo que se hacia antes de todo esto.

    Ojo con la numeracion: el N de `-c:s:N` cuenta pistas de SALIDA, asi que va
    por su cuenta y no coincide con el indice de entrada del `-map`.
    """
    admitidos = _SUBS_ADMITIDOS.get(familia)
    if not admitidos:
        return ["-map", "0:s?", "-c:s", "copy"]  # contenedor raro: como siempre

    try:
        pistas = analizar(origen).subtitulos
    except (FalloFfmpeg, ValueError, OSError, subprocess.SubprocessError):
        return ["-map", "0:s?", "-c:s", "copy"]

    args: list[str] = []
    n = 0
    for pista in pistas:
        salida = destino_de_subtitulo(pista.codec, familia)
        if salida is None:
            continue
        args += ["-map", f"0:{pista.indice}", f"-c:s:{n}", salida]
        n += 1
    return args


def subtitulos_que_se_pierden(origen: str, familia: str = "") -> list[Pista]:
    """Pistas de subtitulos que NO cabran en el contenedor de salida.

    Contesta antes de codificar la pregunta que hasta ahora solo se contestaba
    despues: si una pista no se puede copiar ni convertir, el resultado tendra
    menos subtitulos que el original y la verificacion lo rechazara —con razon—.
    Saberlo de antemano ahorra la codificacion entera, que es de donde salia el
    gasto: horas de CPU para llegar a un «no» que ya se podia dar en un segundo.
    """
    familia = familia or familia_destino(origen)
    admitidos = _SUBS_ADMITIDOS.get(familia)
    if not admitidos:
        return []
    try:
        pistas = analizar(origen).subtitulos
    except (FalloFfmpeg, ValueError, OSError, subprocess.SubprocessError):
        return []
    return [p for p in pistas
            if destino_de_subtitulo(p.codec, familia) is None]


def codificar_video(origen: str, destino: str, crf: int, preset: str,
                    parametros_x265: str = "log-level=error",
                    solo_video: bool = True,
                    copiar_audio: bool = True,
                    copiar_subtitulos: bool = True,
                    duracion: float = 0.0,
                    progreso: Callable[[float, float], None] | None = None,
                    cancelar: Callable[[], bool] | None = None,
                    etiqueta: str = "codificacion",
                    total: float = 0.0,
                    tope_bytes: int = 0,
                    referencia: str = "") -> str:
    """Codifica a HEVC con libx265.

    El audio se copia. Los subtitulos tambien, salvo los que el contenedor de
    salida no admita: esos se convierten, uno a uno, en `_plan_subtitulos`.

    La codificacion de verdad **elige el contenedor por el origen, no por el
    nombre del destino** (ver `familia_destino`), y se lo dice a ffmpeg con `-f`.
    La sonda no: escribe muestras de usar y tirar en el area de trabajo, donde el
    nombre no engaña a nadie, y perturbar como se miden seria tocar la pieza
    sobre la que se decide todo.
    """
    cfg = config()
    cmd = [cfg.ffmpeg, "-y", "-i", origen]
    if solo_video:
        cmd += ["-map", "0:v:0", "-an", "-sn"]
    else:
        # solo la primera pista de video: mapear 0:v entero arrastraria las
        # caratulas incrustadas (mjpeg) y libx265 intentaria codificarlas
        cmd += ["-map", "0:v:0", "-map", "0:a?",
                "-map_metadata", "0", "-map_chapters", "0"]
        cmd += ["-c:a", "copy"] if copiar_audio else ["-c:a", "aac", "-b:a", "192k"]
        # los subtitulos traen su propio -map: cual se lleva depende de si el
        # contenedor lo admite, y uno que no se pueda convertir no se mapea
        # El contenedor lo decide el ORIGINAL de verdad, no el fichero que se
        # esta leyendo: si hubo que enderezar, lo que se lee es un Matroska
        # provisional, y dejarle decidir convertiria en Matroska el resultado de
        # cualquier MP4 —que debe seguir siendo MP4—. Los indices de las pistas,
        # en cambio, son los del fichero que SE LEE: el enderezado renumera.
        familia = familia_destino(referencia or origen)
        cmd += _plan_subtitulos(origen, familia) if copiar_subtitulos else ["-sn"]
        if familia == "mkv":
            # Fuentes y demas adjuntos de Matroska: sin ellos los subtitulos ASS
            # se ven con otra tipografia y con los estilos rotos.
            cmd += ["-map", "0:t?", "-c:t", "copy"]
        if familia == "mp4":
            # hvc1 y no hev1: es la etiqueta que reconocen los cacharros de
            # Apple y la que deja a Plex servir el fichero tal cual, sin
            # recodificarlo al vuelo. Y el indice al principio, para que se pueda
            # empezar a ver sin haber leido los cuatro gigas.
            cmd += ["-tag:v", "hvc1", "-movflags", "+faststart"]
        cmd += ["-f", "matroska" if familia == "mkv" else "mp4"]
    if _motor().actual() == "gpu":
        nvenc = config().codificacion.get("nvenc") or {}
        parametros_nvenc = list(nvenc.get("parametros") or [
            "-preset", "p7", "-tune", "hq", "-rc", "vbr", "-b:v", "0",
            "-spatial-aq", "1", "-rc-lookahead", "32"])
        pix_nvenc = nvenc.get("pix_fmt", "p010le")
        cmd += ["-c:v", "hevc_nvenc", "-cq", str(crf), *parametros_nvenc,
                "-pix_fmt", pix_nvenc, destino]
    else:
        pix_fmt = config().codificacion.get("pix_fmt", "yuv420p10le")
        cmd += ["-c:v", "libx265", "-crf", str(crf), "-preset", preset,
                "-pix_fmt", pix_fmt, "-x265-params", parametros_x265, destino]
    _lanzar_con_progreso(cmd, duracion, progreso, cancelar, etiqueta, total=total,
                         tope_bytes=tope_bytes)
    if not os.path.exists(destino) or os.path.getsize(destino) == 0:
        raise FalloFfmpeg(f"{etiqueta}: no se genero el fichero de salida")
    return destino


def cadencia(ruta: str) -> str:
    """Cadencia declarada del video, como fraccion ('24000/1001')."""
    cfg = config()
    p = ejecutar([cfg.ffprobe, "-v", "error", "-select_streams", "v:0",
                  "-show_entries", "stream=r_frame_rate", "-of",
                  "default=nw=1:nk=1", ruta], timeout=120)
    valor = (p.stdout or "").strip().splitlines()
    return valor[0].strip() if valor and "/" in valor[0] else "24000/1001"


def _motor():
    """Módulo `motor`, importado tarde: él importa este módulo (circular)."""
    from . import motor
    return motor


def _hilos_vmaf(hilos: int) -> int:
    """Hilos de libvmaf: los de la estación con motor gpu; si no, los pedidos o los de la CPU."""
    if _motor().actual() == "gpu":
        return int((config().get("estacion") or {}).get("hilos_vmaf", 8))
    return hilos or max(1, (os.cpu_count() or 4) - 2)


def _ejecutar_vmaf(cmd: list[str], tmp: str, fallo: str) -> dict:
    """Lanza libvmaf (en la estación con motor gpu) y devuelve su informe JSON.

    `tmp` es el cwd de la orden y donde ésta deja `vmaf.json`.
    """
    log = os.path.join(tmp, "vmaf.json")
    espera = _espera('verificacion', 1800)
    if _motor().actual() == "gpu":
        est = _motor().estacion()
        if est is None:
            raise EstacionPerdida(
                f"{fallo}: estación GPU perdida: no está configurada")
        proc = est.ejecutar(cmd[1:], cwd=tmp, timeout=espera)
    else:
        proc = ejecutar(cmd, timeout=espera, cwd=tmp)
    if proc.returncode != 0 or not os.path.exists(log):
        raise FalloFfmpeg(
            f"{fallo}: {(proc.stderr or '').strip()[-300:]}", proc.stderr)
    with open(log, encoding="utf-8") as fh:
        return json.load(fh)


def vmaf(distorsionada: str, referencia: str, hilos: int = 0) -> float:
    """Puntuacion VMAF media de `distorsionada` contra `referencia`.

    Dos trampas resueltas aqui, las dos costaron caro:

    1. `log_path` va como nombre pelado y ffmpeg se lanza DENTRO del directorio
       temporal. Una ruta de Windows en un grafo de filtros obliga a escapar los
       dos puntos a traves de dos niveles de parseo, y acababa en
       "No option name near '/...'". Sin dos puntos no hay nada que escapar.

    2. **`fps=` en las dos ramas.** La referencia se corta con `-c copy`, asi que
       conserva las marcas de tiempo originales, mientras que el fichero
       codificado empieza en cero con marcas nuevas. libvmaf empareja por PTS, y
       sin una rejilla comun emparejaba fotogramas que no se correspondian: el
       minimo caia a 0 y la media se desplomaba de 90 a 63. Un `setpts` NO basta,
       porque los saltos entre marcas siguen siendo irregulares. Comprobado
       contra una referencia decodificada sin perdida: 89,96 frente a 90,14.
       Sin esto la puerta de calidad mide ruido.
    """
    cfg = config()
    hilos = _hilos_vmaf(hilos)
    fps = cadencia(referencia)
    with tempfile.TemporaryDirectory(dir=str(cfg.trabajo)) as tmp:
        filtro = (f"[0:v]fps={fps},format=yuv420p,setpts=PTS-STARTPTS[dist];"
                  f"[1:v]fps={fps},format=yuv420p,setpts=PTS-STARTPTS[ref];"
                  f"[dist][ref]libvmaf=n_threads={hilos}:log_fmt=json:"
                  f"log_path=vmaf.json")
        cmd = [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
               "-i", os.path.abspath(distorsionada),
               "-i", os.path.abspath(referencia), "-lavfi", filtro,
               "-f", "null", "-"]
        d = _ejecutar_vmaf(cmd, tmp, "No se pudo calcular el VMAF")

    return _resumir_vmaf(d)


# Suelo del minimo por debajo del cual la medida no es creible. Medido sobre
# esta biblioteca, la separacion es limpia y no ambigua:
#
#   tramos bien alineados   media 93-97   minimo 76-89
#   tramos desalineados     media 28-53   minimo  0,0-4,5
#
# Un fotograma a VMAF 4 dentro de un tramo que promedia 47 no es una pelicula
# mal codificada: es comparar imagenes que no se corresponden. Una codificacion
# de verdad mala lo seria de forma pareja, no a saltos.
_MINIMO_CREIBLE = 20.0


def _resumir_vmaf(informe: dict) -> float:
    """Media del informe, o excepcion si la medida se delata como desalineada."""
    agrupado = informe.get("pooled_metrics", {}).get("vmaf", {})
    marcos = informe.get("frames", [])
    if not marcos and "mean" not in agrupado:
        raise FalloFfmpeg("El informe de VMAF vino vacio")

    media = float(agrupado["mean"]) if "mean" in agrupado else \
        sum(f["metrics"]["vmaf"] for f in marcos) / len(marcos)
    if "min" in agrupado:
        minimo = float(agrupado["min"])
    elif marcos:
        minimo = min(f["metrics"]["vmaf"] for f in marcos)
    else:
        minimo = media

    if minimo < _MINIMO_CREIBLE and media > 30:
        raise FalloFfmpeg(
            f"Medida de VMAF incoherente (media {media:.1f}, minimo {minimo:.1f}): "
            f"los fotogramas no estan alineados")
    return media


def vmaf_de_tramo(distorsionada: str, referencia: str, inicio: float,
                  duracion: float, fps: str | None = None,
                  hilos: int = 0) -> float:
    """VMAF de un tramo concreto de dos ficheros que cubren la misma pelicula.

    Los dos se abren en la MISMA orden de ffmpeg y se recortan con `trim` sobre
    marcas absolutas (`-copyts`), en vez de buscar por separado en cada uno.

    Buscar dos veces no vale: el original y el codificado tienen estructuras de
    GOP distintas, asi que `-ss` al mismo segundo arranca en sitios que difieren
    una fraccion de fotograma —se veia en las duraciones, 30,07 s contra
    30,03 s— y un solo fotograma de desfase hunde el VMAF de 95 a 40.

    Se busca un poco antes del tramo para no decodificar la pelicula entera, pero
    el recorte fino lo hace el filtro, igual para los dos.
    """
    cfg = config()
    hilos = _hilos_vmaf(hilos)
    fps = fps or cadencia(referencia)
    margen = 4.0
    arranque = max(0.0, inicio - margen)
    fin = inicio + duracion

    with tempfile.TemporaryDirectory(dir=str(cfg.trabajo)) as tmp:
        recorte = (f"trim=start={inicio:.6f}:end={fin:.6f},"
                   f"fps={fps},format=yuv420p,setpts=PTS-STARTPTS")
        filtro = (f"[0:v]{recorte}[dist];[1:v]{recorte}[ref];"
                  f"[dist][ref]libvmaf=n_threads={hilos}:log_fmt=json:"
                  f"log_path=vmaf.json")
        cmd = [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
               "-copyts", "-ss", f"{arranque:.3f}", "-t",
               f"{duracion + margen * 2:.3f}", "-i", os.path.abspath(distorsionada),
               "-copyts", "-ss", f"{arranque:.3f}", "-t",
               f"{duracion + margen * 2:.3f}", "-i", os.path.abspath(referencia),
               "-lavfi", filtro, "-f", "null", "-"]
        d = _ejecutar_vmaf(cmd, tmp, "No se pudo medir el tramo")

    return _resumir_vmaf(d)


def bitrate_audio(ruta: str, info: Analisis | None = None) -> float:
    """Bitrate sumado de las pistas de audio, en bits/s.

    Es lo que sobrevive intacto a la recodificacion (el audio se copia), asi que
    hay que sumarlo al proyectar el tamano final. Si ffprobe no lo declara —los
    MKV suelen callarlo— se deduce del tamano real de las pistas.
    """
    cfg = config()
    info = info or analizar(ruta)
    if not info.audio:
        return 0.0

    declarado, faltan = 0.0, False
    proc = _ejecutar([cfg.ffprobe, "-v", "error", "-select_streams", "a",
                      "-show_entries", "stream=bit_rate", "-of", "csv=p=0", ruta],
                     timeout=120)
    for linea in (proc.stdout or "").splitlines():
        linea = linea.strip().rstrip(",")
        try:
            declarado += float(linea)
        except ValueError:
            faltan = True
    if declarado > 0 and not faltan:
        return declarado

    # El contenedor no lo dice: remultiplexar solo el audio a un fichero nulo y
    # pesar lo que sale. Es rapido, no recodifica.
    if info.duracion > 0:
        with tempfile.TemporaryDirectory(dir=str(cfg.trabajo)) as tmp:
            salida = os.path.join(tmp, "solo_audio.mka")
            p = _ejecutar([cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
                           "-y", "-i", ruta, "-map", "0:a", "-c", "copy", salida],
                          timeout=_espera('analisis', 600))
            if p.returncode == 0 and os.path.exists(salida):
                return os.path.getsize(salida) * 8 / info.duracion

    canales = sum(max(1, p.canales) for p in info.audio) or 2
    return 128_000.0 * canales


def extraer_fotograma(origen: str, instante: float, destino: str,
                      ancho: int = 480) -> str | None:
    """Un fotograma JPEG para la vista previa de la tabla."""
    cfg = config()
    cmd = [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
           "-ss", f"{instante:.3f}", "-i", origen, "-frames:v", "1",
           "-vf", f"scale={ancho}:-2", "-q:v", "4", destino]
    proc = _ejecutar(cmd, timeout=180)
    return destino if proc.returncode == 0 and os.path.exists(destino) else None


def extraer_subtitulo(origen: str, indice_pista: int, destino: str) -> str | None:
    """Vuelca una pista de subtitulos incrustada a .srt."""
    cfg = config()
    cmd = [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
           "-i", origen, "-map", f"0:{indice_pista}", "-c:s", "srt", destino]
    proc = _ejecutar(cmd, timeout=600)
    if proc.returncode != 0 or not os.path.exists(destino) or os.path.getsize(destino) < 32:
        return None
    return destino
