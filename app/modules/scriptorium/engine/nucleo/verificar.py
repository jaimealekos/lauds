# -*- coding: utf-8 -*-
"""Verificacion del resultado ANTES de tocar la biblioteca.

Ninguna comprobacion de aqui es opcional: es lo unico que separa "he ahorrado
espacio" de "he perdido una pelicula". Si algo falla, el original no se toca.
"""
from __future__ import annotations

from collections import Counter
from dataclasses import dataclass, field

from . import ffmpeg
from .config import config

# Codigos que significan "no consta", no un idioma. Matroska ni siquiera escribe
# el elemento cuando es indeterminado, asi que un MP4 con 'und' sale como MKV sin
# etiqueta: es la misma informacion, o sea ninguna.
_SIN_IDIOMA = {"", "und", "unk", "unknown", "mis", "zxx", "?", "none", "qaa"}


def _idioma(codigo: str) -> str:
    """Normaliza el codigo de idioma; devuelve '' si no dice nada."""
    c = (codigo or "").strip().lower()
    return "" if c in _SIN_IDIOMA else c


def _fmt_pistas(pistas) -> str:
    return ", ".join(f"{c} {n}ch" for c, n in pistas) or "ninguna"


@dataclass
class Comprobacion:
    nombre: str
    pasa: bool
    detalle: str


@dataclass
class Veredicto:
    pasa: bool
    comprobaciones: list[Comprobacion] = field(default_factory=list)
    tamano_original: int = 0
    tamano_nuevo: int = 0

    @property
    def ahorro(self) -> int:
        return self.tamano_original - self.tamano_nuevo

    @property
    def fallos(self) -> list[Comprobacion]:
        return [c for c in self.comprobaciones if not c.pasa]

    def resumen(self) -> str:
        if self.pasa:
            return (f"Verificado: {self.tamano_original / 2**30:.2f} GB -> "
                    f"{self.tamano_nuevo / 2**30:.2f} GB "
                    f"(ahorra {self.ahorro / 2**30:.2f} GB)")
        return "; ".join(f"{c.nombre}: {c.detalle}" for c in self.fallos)


def verificar(original: str, nuevo: str) -> Veredicto:
    """Compara el fichero recien codificado contra su original."""
    cfg = config().verificacion
    v = Veredicto(pasa=True)

    try:
        a = ffmpeg.analizar(original)
    except ffmpeg.FalloFfmpeg as e:
        v.comprobaciones.append(Comprobacion("original legible", False, str(e)))
        v.pasa = False
        return v

    try:
        b = ffmpeg.analizar(nuevo)
    except ffmpeg.FalloFfmpeg as e:
        v.comprobaciones.append(Comprobacion("resultado legible", False, str(e)))
        v.pasa = False
        return v

    v.tamano_original, v.tamano_nuevo = a.tamano, b.tamano

    def anota(nombre: str, pasa: bool, detalle: str) -> None:
        v.comprobaciones.append(Comprobacion(nombre, pasa, detalle))
        if not pasa:
            v.pasa = False

    # 1. el video es HEVC de verdad
    anota("codec", b.codec_video.lower() in ("hevc", "h265"),
          f"el resultado es {b.codec_video or 'desconocido'}")

    # 2. duracion: una diferencia real delata un corte distinto o un truncado
    tol = float(cfg.get("tolerancia_duracion", 0.005))
    if a.duracion > 0:
        desvio = abs(b.duracion - a.duracion) / a.duracion
        anota("duracion", desvio <= tol,
              f"{a.duracion:.1f}s -> {b.duracion:.1f}s ({desvio * 100:.2f}% de desvio, "
              f"maximo {tol * 100:.2f}%)")
    else:
        anota("duracion", False, "el original no declara duracion")

    # 3. resolucion intacta
    anota("resolucion", (a.ancho, a.alto) == (b.ancho, b.alto),
          f"{a.ancho}x{a.alto} -> {b.ancho}x{b.alto}")

    # 4. todas las pistas de audio. Aqui es donde se perderia el castellano, asi
    #    que se comparan tres cosas por separado, de la mas dura a la mas blanda.
    if cfg.get("exigir_mismas_pistas_audio", True):
        # 4a. mismo numero de pistas: si falta una, se ha perdido audio
        anota("numero de pistas de audio", len(a.audio) == len(b.audio),
              f"{len(a.audio)} -> {len(b.audio)}")

        # 4b. mismo codec y mismos canales en cada una. Como el audio se copia
        #     sin recodificar, esto tiene que coincidir exactamente, y es una
        #     prueba mucho mas dura que la etiqueta de idioma.
        fa = sorted((p.codec.lower(), p.canales) for p in a.audio)
        fb = sorted((p.codec.lower(), p.canales) for p in b.audio)
        anota("codec y canales del audio", fa == fb,
              f"{_fmt_pistas(fa)} -> {_fmt_pistas(fb)}")

        # 4c. los idiomas. Hay que distinguir tres cosas que no son iguales:
        #
        #   - la etiqueta se degrada a indeterminada -> el audio sigue ahi, y con
        #     el codec y los canales ya comprobados no se ha perdido nada. Pasa.
        #     ('und' y "sin etiqueta" son lo mismo: Matroska no escribe el
        #      elemento cuando es indeterminado.)
        #   - aparece un idioma que antes no estaba -> es otra pelicula, u otra
        #     mezcla. Suspende.
        #   - desaparece un idioma sin que nadie quede sin etiquetar -> se ha
        #     perdido de verdad. Suspende.
        ka = Counter(i for i in map(_idioma, a.idiomas_audio) if i)
        kb = Counter(i for i in map(_idioma, b.idiomas_audio) if i)
        perdidos, aparecidos = ka - kb, kb - ka
        sin_etiqueta_a = len(a.audio) - sum(ka.values())
        sin_etiqueta_b = len(b.audio) - sum(kb.values())
        degradados = sin_etiqueta_b - sin_etiqueta_a

        if aparecidos:
            anota("idiomas del audio", False,
                  f"aparece {', '.join(sorted(aparecidos))}, que no estaba")
        elif perdidos and degradados < sum(perdidos.values()):
            anota("idiomas del audio", False,
                  f"desaparece {', '.join(sorted(perdidos))}")
        elif perdidos:
            v.comprobaciones.append(Comprobacion(
                "idiomas del audio", True,
                f"{', '.join(sorted(perdidos))} se queda sin etiquetar, "
                f"pero la pista sigue ahi intacta"))
        else:
            v.comprobaciones.append(Comprobacion(
                "idiomas del audio", True,
                f"{', '.join(sorted(ka.elements())) or 'sin etiquetar'} conservados"))

    # 5. subtitulos incrustados conservados
    anota("subtitulos incrustados", len(b.subtitulos) >= len(a.subtitulos),
          f"{len(a.subtitulos)} -> {len(b.subtitulos)}")

    # 5b. adjuntos de Matroska conservados (las fuentes que usan los ASS)
    anota("adjuntos incrustados", len(b.adjuntos) >= len(a.adjuntos),
          f"{len(a.adjuntos)} -> {len(b.adjuntos)}")

    # 6. y lo que motiva todo esto: que de verdad ocupe menos
    if cfg.get("exigir_menor_tamano", True):
        anota("tamano", b.tamano < a.tamano,
              f"{a.tamano / 2**30:.2f} GB -> {b.tamano / 2**30:.2f} GB")

    return v


# Señales de que el fichero esta roto de verdad.
_CORRUPCION = (
    "error while decoding", "invalid data found", "corrupt", "truncat",
    "could not find codec parameters", "concealing", "missing picture",
    "moov atom not found", "error splitting the input", "no frame",
    "decode_slice_header error", "invalid nal unit", "packet corrupt",
)

# Quejas del multiplexor sobre marcas de tiempo. NO dicen nada del contenido:
# muchas peliculas de esta filmoteca traen marcas irregulares —lo mismo que
# desalineaba el VMAF— y el fichero se reproduce perfectamente. Tratarlas como
# fallo tiraba a la basura codificaciones de 39 minutos que estaban bien.
_INOCUAS = (
    "non monotonically increasing dts", "non-monotonous dts", "past duration",
    "vbv underflow", "more samples than frame size", "timestamps are unset",
    "queue input is backward in time",
)


def decodifica(ruta: str, segundos: float = 20.0) -> tuple[bool, str]:
    """Decodifica un tramo de verdad para descartar un fichero corrupto.

    Comprueba dos cosas en positivo —que ffmpeg termina bien y que salen
    fotogramas— y solo suspende ante señales explicitas de corrupcion. Lo que no
    reconoce se devuelve como informacion, no como veredicto: castigar cualquier
    linea de stderr convertia un aviso del multiplexor en una pelicula perdida.
    """
    cfg = config()
    info = ffmpeg.analizar(ruta)
    inicio = max(0.0, info.duracion * 0.5)
    esperados = segundos * (info.fps or 24.0)

    proc = ffmpeg.ejecutar(
        [cfg.ffmpeg, "-nostdin", "-hide_banner", "-v", "error",
         "-progress", "pipe:1", "-nostats",
         "-ss", f"{inicio:.3f}", "-t", f"{segundos:.1f}", "-i", ruta,
         "-map", "0:v:0", "-fps_mode", "cfr", "-f", "null", "-"],
        timeout=int(config().get('tiempos', {}).get('verificacion', 1800)))

    salida = (proc.stderr or "").strip()
    lineas = [l.strip() for l in salida.splitlines() if l.strip()]
    graves = [l for l in lineas
              if any(p in l.lower() for p in _CORRUPCION)]
    ruido = [l for l in lineas
             if l not in graves and not any(p in l.lower() for p in _INOCUAS)]

    fotogramas = 0
    for linea in (proc.stdout or "").splitlines():
        if linea.startswith("frame="):
            try:
                fotogramas = max(fotogramas, int(linea.split("=", 1)[1]))
            except ValueError:
                pass

    if proc.returncode != 0:
        return False, f"ffmpeg devolvio {proc.returncode}: {salida[-300:]}"
    if graves:
        return False, "; ".join(graves[:3])[:400]
    if esperados > 0 and fotogramas < esperados * 0.5:
        return False, (f"solo salieron {fotogramas} fotogramas de los "
                       f"~{esperados:.0f} esperados")

    nota = f"{fotogramas} fotogramas decodificados"
    if ruido:
        nota += f"; avisos sin importancia: {ruido[0][:120]}"
    return True, nota
