# -*- coding: utf-8 -*-
"""Subtitulos: localizar, extraer, comprobar sincronia y elegir donde mirar.

La ruta preferente es SIEMPRE el subtitulo que ya viene incrustado en el fichero:
2.449 de tus H.264 lo traen. Es el unico que esta garantizado en sincronia con
esa copia concreta. Solo cuando falta hay que ir a buscarlo fuera.

Como el audio se copia sin recodificar, la linea temporal no se mueve: un .srt
que estaba sincronizado antes lo sigue estando despues.
"""
from __future__ import annotations

import os
import re
import shutil
import subprocess
from dataclasses import dataclass
from pathlib import Path

from . import ffmpeg
from .config import config

VERDE, AMBAR, ROJO, NINGUNO = "verde", "ambar", "rojo", "ninguno"

_RE_TIEMPO = re.compile(
    r"(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})")
_RE_DESFASE = re.compile(r"offset seconds\s*:\s*(-?\d+(?:\.\d+)?)", re.I)
_RE_ESCALA = re.compile(r"framerate scale factor\s*:\s*(-?\d+(?:\.\d+)?)", re.I)


@dataclass
class Linea:
    inicio: float
    fin: float
    texto: str


@dataclass
class EstadoSubtitulo:
    ruta: str | None
    estado: str            # verde | ambar | rojo | ninguno
    desfase: float | None  # segundos que hubo que corregir
    origen: str            # incrustado | sidecar | externo | ninguno
    mensaje: str = ""


# ---------------------------------------------------------------------------
# Lectura de .srt
# ---------------------------------------------------------------------------
def leer_srt(ruta: str) -> list[Linea]:
    for codec in ("utf-8-sig", "utf-8", "cp1252", "latin-1"):
        try:
            with open(ruta, encoding=codec) as fh:
                crudo = fh.read()
            break
        except (UnicodeDecodeError, LookupError):
            continue
    else:
        return []

    lineas: list[Linea] = []
    bloque_texto: list[str] = []
    ini = fin = None
    for linea in crudo.splitlines():
        m = _RE_TIEMPO.search(linea)
        if m:
            if ini is not None:
                lineas.append(Linea(ini, fin or ini, " ".join(bloque_texto).strip()))
            h1, m1, s1, ms1, h2, m2, s2, ms2 = (int(x) for x in m.groups())
            ini = h1 * 3600 + m1 * 60 + s1 + ms1 / 1000
            fin = h2 * 3600 + m2 * 60 + s2 + ms2 / 1000
            bloque_texto = []
        elif linea.strip() and not linea.strip().isdigit():
            bloque_texto.append(re.sub(r"<[^>]+>", "", linea).strip())
    if ini is not None:
        lineas.append(Linea(ini, fin or ini, " ".join(bloque_texto).strip()))
    return [l for l in lineas if l.texto]


def instante_de_dialogo(ruta_srt: str, fraccion: float = 0.35,
                        minimo_palabras: int = 6) -> float | None:
    """Devuelve un segundo de la pelicula donde SEGURO hay dialogo.

    Es lo que hace util el boton de comprobar: en vez de abrir la pelicula por
    el principio y buscar a mano, se cae directamente sobre una frase larga.
    """
    lineas = leer_srt(ruta_srt)
    if not lineas:
        return None
    largas = [l for l in lineas if len(l.texto.split()) >= minimo_palabras]
    candidatas = largas or lineas
    objetivo = candidatas[min(len(candidatas) - 1,
                              max(0, int(len(candidatas) * fraccion)))]
    return max(0.0, objetivo.inicio - 2.0)


# ---------------------------------------------------------------------------
# Localizacion
# ---------------------------------------------------------------------------
def _es_preferido(pista: ffmpeg.Pista) -> bool:
    idiomas = [i.lower() for i in config().subtitulos["idiomas_preferidos"]]
    campo = f"{pista.idioma} {pista.titulo}".lower()
    return any(i in campo for i in idiomas)


def _puntuar(pista: ffmpeg.Pista) -> tuple[int, int, int]:
    """Ordena las candidatas: castellano antes que latino, y texto antes que imagen."""
    titulo = f"{pista.idioma} {pista.titulo}".lower()
    es_imagen = pista.codec.lower() in ("hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle")
    latino = any(p in titulo for p in ("latino", "latin", "mx", "419"))
    forzado = bool(pista.extra.get("disposition", {}).get("forced"))
    return (int(es_imagen), int(latino), int(forzado))


def sidecar_existente(ruta_video: str) -> str | None:
    """Un .srt que ya este junto al video, con el mismo nombre base."""
    base = Path(ruta_video)
    for sufijo in ("", ".es", ".spa", ".esp", ".castellano"):
        cand = base.with_suffix(f"{sufijo}.srt")
        if cand.exists() and cand.stat().st_size > 32:
            return str(cand)
    return None


def extraer_incrustado(ruta_video: str, destino: str) -> tuple[str | None, str]:
    """Vuelca a .srt la mejor pista de subtitulos en español que traiga el fichero."""
    try:
        info = ffmpeg.analizar(ruta_video)
    except ffmpeg.FalloFfmpeg as e:
        return None, f"no se pudo analizar el video: {e}"

    candidatas = [p for p in info.subtitulos if _es_preferido(p)]
    if not candidatas:
        if not info.subtitulos:
            return None, "el fichero no trae subtitulos incrustados"
        return None, (f"trae {len(info.subtitulos)} pistas de subtitulos, "
                      f"ninguna en español ({[p.idioma or '?' for p in info.subtitulos]})")

    for pista in sorted(candidatas, key=_puntuar):
        if pista.codec.lower() in ("hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle"):
            continue  # son imagenes: harian falta OCR
        salida = ffmpeg.extraer_subtitulo(ruta_video, pista.indice, destino)
        if salida:
            return salida, f"extraido de la pista {pista.indice} ({pista.idioma or '?'})"
    return None, "las pistas en español son de imagen (PGS/VobSub), harian falta OCR"


# ---------------------------------------------------------------------------
# Sincronia
# ---------------------------------------------------------------------------
def hay_ffsubsync() -> bool:
    return bool(shutil.which("ffsubsync") or shutil.which("ffs"))


def comprobar_sincronia(ruta_video: str, ruta_srt: str,
                        corregir: bool = True) -> EstadoSubtitulo:
    """Alinea el .srt contra el audio y devuelve el desfase que hizo falta.

    El desfase ES la medida: si hay que mover el subtitulo mas de unas decimas,
    es que no estaba sincronizado. Si ffsubsync no encuentra alineacion fiable,
    se marca en rojo para que lo mires tu.
    """
    cfg = config().subtitulos
    umbral = float(cfg.get("desfase_aceptable", 0.3))

    if not cfg.get("usar_ffsubsync", True):
        return EstadoSubtitulo(ruta_srt, AMBAR, None, "sidecar",
                               "comprobacion automatica desactivada")
    binario = shutil.which("ffsubsync") or shutil.which("ffs")
    if not binario:
        return EstadoSubtitulo(ruta_srt, AMBAR, None, "sidecar",
                               "ffsubsync no esta instalado: revisalo a mano")

    salida_tmp = str(Path(ruta_srt).with_suffix(".sincronizado.srt"))
    proc = ffmpeg.ejecutar([binario, ruta_video, "-i", ruta_srt, "-o", salida_tmp],
                           timeout=int(config().get('tiempos', {})
                                       .get('subtitulos', 900)))
    texto = f"{proc.stdout or ''}\n{proc.stderr or ''}"

    m = _RE_DESFASE.search(texto)
    escala = _RE_ESCALA.search(texto)
    fallo = ("sync was unsuccessful" in texto.lower()
             or "unsuccessful" in texto.lower()
             or proc.returncode != 0)

    if fallo or m is None:
        _borrar(salida_tmp)
        return EstadoSubtitulo(ruta_srt, ROJO, None, "sidecar",
                               "ffsubsync no encontro una alineacion fiable")

    desfase = float(m.group(1))
    cambio_de_cadencia = escala is not None and abs(float(escala.group(1)) - 1.0) > 0.001

    if abs(desfase) <= umbral and not cambio_de_cadencia:
        _borrar(salida_tmp)
        return EstadoSubtitulo(ruta_srt, VERDE, desfase, "sidecar",
                               f"sincronizado (desfase {desfase:+.2f} s)")

    if corregir and os.path.exists(salida_tmp) and os.path.getsize(salida_tmp) > 32:
        try:
            os.replace(salida_tmp, ruta_srt)
        except OSError as e:
            _borrar(salida_tmp)
            return EstadoSubtitulo(ruta_srt, ROJO, desfase, "sidecar",
                                   f"no se pudo escribir la correccion: {e}")
        detalle = f"corregido {desfase:+.2f} s"
        if cambio_de_cadencia:
            detalle += f" y reescalado x{float(escala.group(1)):.4f}"
        return EstadoSubtitulo(ruta_srt, AMBAR, desfase, "sidecar", detalle)

    _borrar(salida_tmp)
    return EstadoSubtitulo(ruta_srt, ROJO, desfase, "sidecar",
                           f"desfase de {desfase:+.2f} s sin corregir")


def preparar(ruta_video: str, destino_srt: str,
             ruta_original: str | None = None) -> EstadoSubtitulo:
    """Deja un .srt en español junto al video y dice en que estado quedo.

    `ruta_video` es el fichero recien codificado, que esta en el area de trabajo.
    `ruta_original` es el de la biblioteca: **el .srt vecino hay que buscarlo
    ahi**, no junto al codificado, donde por definicion no hay nada.
    """
    ruta, nota = extraer_incrustado(ruta_video, destino_srt)
    origen = "incrustado"
    if not ruta:
        vecino = sidecar_existente(ruta_original or ruta_video)
        if vecino:
            try:
                shutil.copyfile(vecino, destino_srt)
                ruta, origen = destino_srt, "sidecar"
                nota = f"copiado de {os.path.basename(vecino)}"
            except OSError as e:
                return EstadoSubtitulo(None, NINGUNO, None, "ninguno", str(e))
    if not ruta:
        return EstadoSubtitulo(None, NINGUNO, None, "ninguno", nota)

    estado = comprobar_sincronia(ruta_video, ruta)
    estado.origen = origen
    estado.mensaje = f"{nota}; {estado.mensaje}"
    return estado


def _borrar(ruta: str) -> None:
    try:
        os.remove(ruta)
    except OSError:
        pass
