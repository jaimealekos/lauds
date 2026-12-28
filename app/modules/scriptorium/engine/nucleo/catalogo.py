# -*- coding: utf-8 -*-
"""De donde salen los datos de cada fichero.

Dos origenes, y ninguno obligatorio:

  - **Escaneo con ffprobe.** Siempre funciona: solo necesita la carpeta. Lee la
    fisica del propio fichero, asi que no puede mentir. Cuesta ~15 min para
    17.000 ficheros por red la primera vez; despues solo mira lo que ha cambiado.
  - **API HTTP de Plex.** Opcional, para acelerar. Los mismos 17.000 en 10 s, y
    ademas trae titulos, años y serie/temporada/episodio, que un fichero no sabe.

La regla cuando estan los dos: **Plex manda en los nombres, el fichero manda en
la fisica.** Plex va por detras de la realidad —tras sustituir una pelicula
sigue creyendo durante horas que es H.264 y que pesa lo de antes—, asi que todo
lo que se pueda comprobar en el disco se comprueba en el disco.
"""
from __future__ import annotations

import json
import os
import time
import urllib.error
import urllib.parse
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from dataclasses import dataclass, field
from typing import Any, Callable, Iterator

from . import ffmpeg, obras
from .bd import BaseCatalogo
from .config import CARPETAS_IGNORADAS, EXTENSIONES_VIDEO, config

CODECS_EFICIENTES = {"hevc", "av1", "vp9"}

# Mediana de bits por pixel y fotograma de una codificacion H.265 razonable, por
# clase de resolucion. Es el objetivo del estimador: "que pese lo que pesaria si
# estuviera bien codificado". Solo sirve para ORDENAR la tabla; el ahorro de
# verdad lo mide la sonda pelicula a pelicula.
BPP_OBJETIVO = {"4K/UHD": 0.0479, "1080p": 0.0479, "720p": 0.0532,
                "SD": 0.0484, "sub-SD": 0.0484}

_ETIQUETAS_FPS = {"pal": 25.0, "ntsc": 29.97, "film": 23.976}


@dataclass
class Avance:
    fase: str
    hechos: int = 0
    total: int = 0
    mensaje: str = ""

    @property
    def fraccion(self) -> float:
        return self.hechos / self.total if self.total else 0.0


@dataclass
class Resultado:
    encontrados: int = 0
    analizados: int = 0
    reutilizados: int = 0
    retirados: int = 0
    ilegibles: list[str] = field(default_factory=list)
    segundos: float = 0.0


def clase_resolucion(alto: int) -> str:
    if alto >= 1600:
        return "4K/UHD"
    if alto >= 900:
        return "1080p"
    if alto >= 700:
        return "720p"
    if alto >= 400:
        return "SD"
    return "sub-SD"


def estimar_ahorro(f: dict[str, Any]) -> int:
    """Cuanto se le podria sacar, para poder ordenar por ahi.

    Deliberadamente prudente: lleva el video al bpp de una codificacion H.265
    normal y ya. El benchmark demostro que el ahorro real no se puede predecir
    desde los metadatos —dos ficheros con el mismo bpp dieron -76 % y +5 %,
    segun el grano—, asi que esto ordena la lista y nada mas.
    """
    if (f.get("codec") in CODECS_EFICIENTES or not f.get("duracion")
            or not f.get("alto") or not f.get("bpp")):
        return 0
    objetivo = BPP_OBJETIVO[clase_resolucion(f["alto"])]
    if f["bpp"] <= objetivo:
        return 0
    px = f["ancho"] * f["alto"] * (f["fps"] or 24.0)
    nuevo = (objetivo * px + (f.get("abr") or 0)) * f["duracion"] / 8.0
    return max(0, int(f["tamano"] - nuevo))


def _completar(f: dict[str, Any]) -> dict[str, Any]:
    """Rellena bpp y ahorro a partir de lo que ya se sabe."""
    px = (f.get("ancho") or 0) * (f.get("alto") or 0) * (f.get("fps") or 0)
    vbr = f.get("vbr") or 0.0
    if vbr <= 0 and f.get("duracion"):
        vbr = max(0.0, f["tamano"] * 8 / f["duracion"] - (f.get("abr") or 0))
        f["vbr"] = vbr
    f["bpp"] = vbr / px if px > 0 and vbr > 0 else 0.0
    f["ahorro_estimado"] = estimar_ahorro(f)
    return f


# ---------------------------------------------------------------------------
# Recorrido de carpetas
# ---------------------------------------------------------------------------
def raiz_legible(raiz: str) -> bool:
    """Si se puede leer la carpeta de verdad, no solo si «existe».

    os.walk sobre una unidad de red caida no lanza nada: devuelve cero ficheros,
    igual que una carpeta vacia. Distinguir las dos cosas es lo que impide que un
    mapeo caducado se lleve por delante el catalogo.
    """
    try:
        with os.scandir(raiz) as it:
            next(it, None)
        return True
    except (OSError, ValueError):
        return False


def enumerar(raiz: str, seguir_enlaces: bool = False,
             minimo_bytes: int = 0) -> Iterator[tuple[str, int, float]]:
    """(ruta, tamaño, mtime) de cada video bajo la raiz.

    Cuesta segundos incluso con miles de ficheros, y es lo que permite que el
    segundo escaneo no vuelva a llamar a ffprobe: con estos tres datos ya se ve
    que ha cambiado.
    """
    for base, carpetas, nombres in os.walk(raiz, followlinks=seguir_enlaces):
        carpetas[:] = [c for c in carpetas
                       if c not in CARPETAS_IGNORADAS and not c.startswith(".")]
        for n in nombres:
            if os.path.splitext(n)[1].lower() not in EXTENSIONES_VIDEO:
                continue
            p = os.path.join(base, n)
            try:
                st = os.stat(p)
            except OSError:
                continue
            if minimo_bytes and st.st_size < minimo_bytes:
                continue
            yield p, st.st_size, st.st_mtime


def _fila_base(ruta: str, raiz: str, raiz_id: int, tamano: int,
               mtime: float) -> dict[str, Any]:
    obra, temporada, episodio = obras.derivar(ruta, raiz)
    try:
        relativa = os.path.relpath(ruta, raiz)
    except ValueError:
        relativa = os.path.basename(ruta)
    return {
        "raiz_id": raiz_id, "ruta_local": os.path.normpath(ruta),
        "ruta_remota": None, "relativa": relativa,
        "obra": obra, "temporada": temporada, "episodio": episodio,
        "mtime": mtime, "tamano": tamano, "existe": 1,
        "titulo": os.path.splitext(os.path.basename(ruta))[0],
        "anio": None, "origen": "ffprobe",
    }


def _analizar(ruta: str) -> dict[str, Any] | None:
    """Lo que ffprobe sabe del fichero. None si no se deja leer."""
    try:
        a = ffmpeg.analizar(ruta)
    except Exception:  # noqa: BLE001 - un fichero roto no para el escaneo
        return None
    if not a.codec_video or a.duracion <= 0:
        return None
    abr = 0.0
    for p in a.audio:
        abr += 128_000.0 * max(1, p.canales)     # se afina abajo si hay dato
    return {
        "codec": a.codec_video.lower(), "contenedor": a.contenedor,
        "duracion": a.duracion, "ancho": a.ancho, "alto": a.alto, "fps": a.fps,
        "vbr": 0.0, "abr": abr,
        "idiomas_audio": ",".join(sorted({p.idioma or "?" for p in a.audio})),
        "n_audio": len(a.audio), "n_subs": len(a.subtitulos),
    }


def escanear(raiz_id: int, raiz: str,
             progreso: Callable[[Avance], None] | None = None,
             cancelar: Callable[[], bool] | None = None,
             solo_nuevos: bool = True) -> Resultado:
    """Recorre la carpeta y analiza con ffprobe lo que haga falta.

    Incremental y reanudable a proposito: se escribe por lotes, asi que un corte
    a los diez minutos deja diez minutos de trabajo hecho. Con 17.000 ficheros
    por red la primera pasada son ~15 minutos, y no puede ser todo o nada.
    """
    cfg = config()
    esc = cfg.get("escaneo", {})
    avisa = progreso or (lambda _a: None)
    base = BaseCatalogo()
    res = Resultado()
    t0 = time.time()

    avisa(Avance("mirando", mensaje=f"Recorriendo {raiz}..."))
    if not raiz_legible(raiz):
        res.segundos = time.time() - t0
        res.ilegibles.append(raiz)
        avisa(Avance("aviso", mensaje=f"No se puede leer {raiz}. No se toca su "
                                      f"catalogo: puede ser un disco apagado."))
        return res
    ficheros = list(enumerar(raiz, bool(esc.get("seguir_enlaces", False)),
                             int(esc.get("tamano_minimo_mb", 0)) * 1024 * 1024))
    res.encontrados = len(ficheros)
    conocidos = base.huellas(raiz_id) if solo_nuevos else {}
    vistas = {os.path.normpath(p) for p, _, _ in ficheros}

    pendientes = []
    for p, tam, mt in ficheros:
        pn = os.path.normpath(p)
        previo = conocidos.get(pn)
        if previo and previo[0] == tam and abs((previo[1] or 0) - mt) < 2:
            res.reutilizados += 1
            continue
        pendientes.append((pn, tam, mt))

    avisa(Avance("analizando", 0, len(pendientes),
                 f"{len(pendientes)} por analizar, {res.reutilizados} ya estaban"))

    hilos = max(1, int(esc.get("hilos", 8)))
    lote: list[dict[str, Any]] = []
    hechos = 0
    with ThreadPoolExecutor(max_workers=hilos) as ex:
        for (p, tam, mt), datos in zip(pendientes,
                                       ex.map(_analizar, [x[0] for x in pendientes])):
            if cancelar and cancelar():
                break
            hechos += 1
            if datos is None:
                res.ilegibles.append(p)
            else:
                fila = _fila_base(p, raiz, raiz_id, tam, mt)
                fila.update(datos)
                lote.append(_completar(fila))
                res.analizados += 1
            if len(lote) >= 200:
                base.guardar_lote(lote)
                lote.clear()
            if hechos % 25 == 0:
                avisa(Avance("analizando", hechos, len(pendientes),
                             os.path.basename(p)))
    if lote:
        base.guardar_lote(lote)

    if not (cancelar and cancelar()):
        # Aqui ya se comprobo arriba que la carpeta se deja leer, asi que un
        # escaneo sin resultados si significa «esta vacia» y puede vaciarse.
        res.retirados = base.retirar_ausentes(raiz_id, vistas,
                                              permitir_vaciado=True)
        base.marcar_escaneada(raiz_id)
    res.segundos = time.time() - t0
    avisa(Avance("listo", res.analizados, len(pendientes),
                 f"{res.analizados} analizados en {res.segundos:.0f} s"))
    return res


# ---------------------------------------------------------------------------
# Plex por HTTP
# ---------------------------------------------------------------------------
class ErrorPlex(RuntimeError):
    pass


def _fps_de_etiqueta(valor) -> float:
    """Plex no da la cadencia como numero, da una etiqueta: '24p', 'PAL', 'NTSC'."""
    if valor is None:
        return 24.0
    t = str(valor).strip().lower()
    if t in _ETIQUETAS_FPS:
        return _ETIQUETAS_FPS[t]
    try:
        return float(t.rstrip("p")) or 24.0
    except ValueError:
        return 24.0


def _pedir(servidor: str, ruta: str, token: str, timeout: int = 120) -> dict:
    url = f"{servidor.rstrip('/')}{ruta}"
    req = urllib.request.Request(url, headers={
        "X-Plex-Token": token, "Accept": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            return json.loads(r.read().decode("utf-8", "replace"))["MediaContainer"]
    except urllib.error.HTTPError as e:
        if e.code == 401:
            raise ErrorPlex("Plex rechaza el token") from e
        raise ErrorPlex(f"Plex respondio {e.code}") from e
    except (urllib.error.URLError, TimeoutError, OSError) as e:
        raise ErrorPlex(f"no se pudo conectar con Plex: {e}") from e
    except (KeyError, json.JSONDecodeError) as e:
        raise ErrorPlex("respuesta de Plex no reconocida") from e


def secciones(servidor: str, token: str,
              timeout: int | None = None) -> list[dict[str, Any]]:
    """Las bibliotecas de Plex, con su tipo y sus carpetas.

    El `timeout` se puede acortar desde la interfaz: los 120 s de por defecto
    estan pensados para catalogar 17.000 ficheros, no para un boton de «probar»
    que deja al usuario mirando un dialogo que no responde.
    """
    d = _pedir(servidor, "/library/sections", token,
               timeout or int(config().get("tiempos", {}).get("plex", 120)))
    salida = []
    for s in d.get("Directory", []):
        salida.append({
            "clave": s.get("key"), "titulo": s.get("title", ""),
            "tipo": s.get("type", ""),
            "rutas": [l.get("path", "") for l in s.get("Location", [])],
        })
    return salida


def emparejar_seccion(raiz: str, secs: list[dict[str, Any]]) -> dict[str, Any] | None:
    """Que seccion de Plex corresponde a esta carpeta.

    Plex reporta SUS rutas ('/volume1/media/PELIS') y el usuario monta las
    suyas ('Z:\\PELIS'), asi que no se pueden comparar directamente. Se empareja
    por el ultimo tramo, que es lo que sobrevive a cualquier montaje.
    """
    hoja = os.path.basename(os.path.normpath(raiz).rstrip("\\/")).lower()
    if not hoja:
        return None
    for s in secs:
        if s["tipo"] not in ("movie", "show"):
            continue
        for r in s["rutas"]:
            if os.path.basename(r.rstrip("/")).lower() == hoja:
                return s
    return None


def _traducir(remota: str, raiz_plex: str, raiz_local: str) -> str:
    """La ruta de Plex, en terminos del disco de este usuario."""
    r = remota.replace("\\", "/")
    base = raiz_plex.rstrip("/")
    if r.lower().startswith(base.lower()):
        resto = r[len(base):].lstrip("/")
        return os.path.normpath(os.path.join(raiz_local, resto))
    return os.path.normpath(r)


def desde_plex(raiz_id: int, raiz: str, seccion: dict[str, Any],
               progreso: Callable[[Avance], None] | None = None) -> list[dict[str, Any]]:
    """Las filas que Plex conoce para esta carpeta, sin comprobar todavia."""
    cfg = config()
    plex = cfg.plex
    avisa = progreso or (lambda _a: None)
    consulta = f"/library/sections/{seccion['clave']}/all"
    if seccion["tipo"] == "show":
        consulta += "?type=4"                   # 4 = episodio
    avisa(Avance("plex", mensaje=f"Preguntando a Plex por {seccion['titulo']}..."))
    d = _pedir(plex["servidor"], consulta, plex["token"],
               int(cfg.get("tiempos", {}).get("plex", 120)))

    raiz_plex = seccion["rutas"][0] if seccion["rutas"] else ""
    filas = []
    for m in d.get("Metadata", []):
        for med in m.get("Media", []):
            for part in med.get("Part", []):
                remota = part.get("file")
                if not remota:
                    continue
                local = _traducir(remota, raiz_plex, raiz)
                obra = m.get("grandparentTitle") or m.get("title") or ""
                filas.append({
                    "raiz_id": raiz_id, "ruta_local": local, "ruta_remota": remota,
                    "relativa": os.path.relpath(local, raiz)
                    if local.lower().startswith(os.path.normpath(raiz).lower())
                    else os.path.basename(local),
                    "obra": obra,
                    "temporada": m.get("parentIndex"), "episodio": m.get("index"),
                    "titulo": m.get("title") or os.path.basename(local),
                    "anio": m.get("year"),
                    "codec": (med.get("videoCodec") or "").lower(),
                    "contenedor": (part.get("container") or "").lower(),
                    "duracion": float(med.get("duration") or 0) / 1000.0,
                    "ancho": int(med.get("width") or 0),
                    "alto": int(med.get("height") or 0),
                    "fps": _fps_de_etiqueta(med.get("videoFrameRate")),
                    "vbr": 0.0,
                    "abr": 128_000.0 * max(1, int(med.get("audioChannels") or 2)),
                    "idiomas_audio": "", "n_audio": 0, "n_subs": 0,
                    "tamano": int(part.get("size") or 0),
                    "mtime": 0.0, "existe": 1, "origen": "plex",
                })
    return filas


def refrescar_raiz(raiz_id: int, raiz: str, usar_plex: bool = False,
                   progreso: Callable[[Avance], None] | None = None,
                   cancelar: Callable[[], bool] | None = None) -> Resultado:
    """Pone al dia una carpeta, con Plex si se puede y con ffprobe siempre.

    Con Plex el camino es: pedirle lo que sabe (segundos), comprobar en el disco
    fichero a fichero (`os.stat`, otros segundos) y mandar a ffprobe SOLO lo que
    no cuadre. Un catalogo completo en menos de un minuto, y estructuralmente
    incapaz de mentir sobre lo que ya se convirtio.
    """
    avisa = progreso or (lambda _a: None)
    if not usar_plex:
        return escanear(raiz_id, raiz, progreso, cancelar)

    cfg = config()
    plex = cfg.plex
    if not plex.get("servidor") or not plex.get("token"):
        return escanear(raiz_id, raiz, progreso, cancelar)

    base = BaseCatalogo()
    t0 = time.time()
    res = Resultado()
    # Plex puede responder perfectamente mientras el disco no esta: viven en
    # maquinas distintas. Si no se comprueba, se cataloga sobre datos de Plex y
    # se retira todo lo que el disco «no confirma», que es todo.
    if not raiz_legible(raiz):
        res.segundos = time.time() - t0
        res.ilegibles.append(raiz)
        avisa(Avance("aviso", mensaje=f"No se puede leer {raiz}. No se toca su "
                                      f"catalogo: puede ser un disco apagado."))
        return res
    try:
        secs = secciones(plex["servidor"], plex["token"])
        sec = emparejar_seccion(raiz, secs)
        if sec is None:
            avisa(Avance("plex", mensaje="Plex no tiene esta carpeta; escaneo normal"))
            return escanear(raiz_id, raiz, progreso, cancelar)
        filas = desde_plex(raiz_id, raiz, sec, progreso)
    except ErrorPlex as e:
        avisa(Avance("plex", mensaje=f"{e}; se escanea con ffprobe"))
        return escanear(raiz_id, raiz, progreso, cancelar)

    # --- el disco tiene la ultima palabra -------------------------------
    avisa(Avance("comprobando", 0, len(filas), "Comprobando en el disco..."))
    buenas, dudosas = [], []
    presentes: set[str] = set()                 # solo lo que el disco confirma
    for i, f in enumerate(filas):
        if cancelar and cancelar():
            break
        try:
            st = os.stat(f["ruta_local"])
        except OSError:
            continue        # Plex lo cree ahi y no esta: fuera del catalogo
        presentes.add(os.path.normpath(f["ruta_local"]))
        f["mtime"] = st.st_mtime
        if st.st_size != f["tamano"] or not f["codec"]:
            # Plex va por detras: el fichero ya no es el que el cree
            f["tamano"] = st.st_size
            dudosas.append(f)
        else:
            buenas.append(_completar(f))
        if i % 500 == 0:
            avisa(Avance("comprobando", i, len(filas)))

    if buenas:
        base.guardar_lote(buenas)
        res.reutilizados = len(buenas)

    # --- lo que no cuadraba, a ffprobe ----------------------------------
    if dudosas:
        avisa(Avance("analizando", 0, len(dudosas),
                     f"{len(dudosas)} no cuadran con Plex: se miden"))
        hilos = max(1, int(cfg.get("escaneo", {}).get("hilos", 8)))
        lote = []
        with ThreadPoolExecutor(max_workers=hilos) as ex:
            for hechos, (f, datos) in enumerate(zip(dudosas, ex.map(
                    _analizar, [d["ruta_local"] for d in dudosas])), 1):
                # Avisar solo al principio dejaba la barra clavada en 0/N todo
                # el rato: parece colgada justo en la fase mas lenta.
                if hechos % 10 == 0 or hechos == len(dudosas):
                    avisa(Avance("analizando", hechos, len(dudosas),
                                 os.path.basename(f["ruta_local"])))
                if datos is None:
                    res.ilegibles.append(f["ruta_local"])
                    continue
                f.update(datos)
                f["origen"] = "plex+ffprobe"
                lote.append(_completar(f))
                res.analizados += 1
        base.guardar_lote(lote)

    # --- y lo que Plex no conoce ----------------------------------------
    # Se parte de lo que el disco confirmo, no de lo que Plex dijo: si no, un
    # fichero que Plex cree tener y ya no esta se cuenta como conocido y
    # `retirar_ausentes` no lo saca nunca del catalogo.
    conocidas = set(presentes)
    huerfanos = [(p, t, m) for p, t, m in enumerate_seguro(raiz)
                 if os.path.normpath(p) not in conocidas]
    if huerfanos:
        avisa(Avance("analizando", 0, len(huerfanos),
                     f"{len(huerfanos)} que Plex no conoce"))
        hilos = max(1, int(cfg.get("escaneo", {}).get("hilos", 8)))
        lote = []
        with ThreadPoolExecutor(max_workers=hilos) as ex:
            for hechos, ((p, tam, mt), datos) in enumerate(zip(huerfanos, ex.map(
                    _analizar, [h[0] for h in huerfanos])), 1):
                if hechos % 10 == 0 or hechos == len(huerfanos):
                    avisa(Avance("analizando", hechos, len(huerfanos),
                                 os.path.basename(p)))
                if datos is None:
                    res.ilegibles.append(p)
                    continue
                fila = _fila_base(p, raiz, raiz_id, tam, mt)
                fila.update(datos)
                lote.append(_completar(fila))
                res.analizados += 1
        base.guardar_lote(lote)
        conocidas |= {os.path.normpath(h[0]) for h in huerfanos}

    res.retirados = base.retirar_ausentes(raiz_id, conocidas,
                                          permitir_vaciado=True)
    # Se le pregunta a la base en vez de sumar lo que creemos haber escrito.
    # Plex reporta a veces el mismo fichero dos veces (un item con dos Media,
    # o el mismo fichero en dos items) y el UPSERT los funde en una fila: la
    # suma daba 72 de mas sobre 17.605 y no cuadraba con lo que se veia luego.
    res.encontrados = base.contar(raiz_id)
    base.marcar_escaneada(raiz_id, str(sec["clave"]))
    res.segundos = time.time() - t0
    avisa(Avance("listo", res.encontrados, res.encontrados,
                 f"{res.encontrados} ficheros en {res.segundos:.0f} s"))
    return res


def refrescar_plex(carpeta_local: str) -> bool:
    """Pide a Plex que reindexe esa carpeta. Es "si se puede": nunca es fatal.

    Antes esto entraba por ssh y llamaba al escaner de Plex con rutas de
    Synology cableadas. Por HTTP funciona con cualquier instalacion, y si no hay
    Plex configurado simplemente no hace nada.
    """
    cfg = config()
    plex = cfg.plex
    if not plex.get("usar") or not plex.get("servidor") or not plex.get("token"):
        return False
    base = BaseCatalogo()
    fila = base.con.execute(
        "SELECT p.ruta_remota, r.seccion_plex FROM peliculas p "
        "JOIN raices r ON r.id = p.raiz_id "
        "WHERE p.ruta_local LIKE ? AND r.seccion_plex IS NOT NULL LIMIT 1",
        (os.path.normpath(carpeta_local) + "%",)).fetchone()
    if not fila or not fila["seccion_plex"]:
        return False
    ruta = "/library/sections/%s/refresh" % fila["seccion_plex"]
    if fila["ruta_remota"]:
        carpeta_remota = fila["ruta_remota"].replace("\\", "/").rsplit("/", 1)[0]
        ruta += "?path=" + urllib.parse.quote(carpeta_remota)
    try:
        _pedir(plex["servidor"], ruta, plex["token"],
               int(cfg.get("tiempos", {}).get("plex", 120)))
        return True
    except ErrorPlex:
        return False
    except Exception:  # noqa: BLE001 - refrescar Plex jamas puede tumbar nada
        return False


def enumerate_seguro(raiz: str):
    """enumerar() sin reventar si la carpeta desaparece a mitad."""
    try:
        yield from enumerar(raiz)
    except OSError:
        return
