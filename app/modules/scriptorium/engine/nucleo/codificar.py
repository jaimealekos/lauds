# -*- coding: utf-8 -*-
"""Codificacion completa a un area de trabajo local.

Nunca se escribe en la biblioteca: el resultado se queda en `trabajo/` hasta que
pasa la verificacion y tu le das el visto bueno. Asi un corte de luz o un fallo
de red no dejan un fichero a medias en el NAS ni Plex indexa basura.
"""
from __future__ import annotations

import os
import re
import shutil
import unicodedata
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

from . import ffmpeg
from .config import config


@dataclass
class ResultadoCodificacion:
    ruta: str
    tamano: int
    segundos: float
    fps_medio: float


def _nombre_seguro(texto: str, limite: int = 90) -> str:
    """Quita lo que Windows no admite en un nombre, pero conserva las tildes.

    NFC y no NFKD: descomponer dejaria 'unico' con la tilde suelta detras de la
    letra, y el nombre saldria como 'Uńico'.
    """
    limpio = unicodedata.normalize("NFC", texto)
    limpio = re.sub(r'[<>:"/\\|?*\x00-\x1f]', "_", limpio).strip(" .")
    return (limpio or "pelicula")[:limite]


def carpeta_trabajo(trabajo_id: int, titulo: str) -> Path:
    d = config().trabajo / f"{trabajo_id:05d}_{_nombre_seguro(titulo, 60)}"
    d.mkdir(parents=True, exist_ok=True)
    return d


def destino_provisional(trabajo_id: int, titulo: str, origen: str) -> Path:
    """Como se llama el codificado. **Conserva la extension del original.**

    Aunque por dentro sea otro contenedor, y aunque eso sea engañoso: la
    sustitucion deja el fichero nuevo con el nombre del viejo, asi que si la
    extension cambiara, cambiaria la ruta. Y una ruta nueva es, para Plex, una
    pelicula nueva: adios a la caratula que pusiste a mano y al titulo que
    cambiaste. Lo que va dentro lo decide `ffmpeg.familia_destino`.
    """
    ext = Path(origen).suffix.lstrip(".") or config().codificacion.get(
        "contenedor", "mkv")
    base = Path(origen).stem
    return carpeta_trabajo(trabajo_id, titulo) / f"{_nombre_seguro(base)}.{ext}"


# Rendimiento sostenido medido en esta maquina: ~70 fotogramas por segundo y
# megapixel, con preset medium. Sirve para saber cuanto DEBERIA tardar algo, y
# por tanto cuando ha dejado de ser lentitud para ser un cuelgue.
FPS_POR_MEGAPIXEL = 70.0


def presupuesto(info: ffmpeg.Analisis, duracion: float) -> float:
    """Cuanto tiempo se le concede a una codificacion antes de abandonarla.

    El vigilante de "sin avanzar" es la proteccion buena; esto es el respaldo
    para el caso raro de un ffmpeg que sigue emitiendo progreso pero a paso de
    tortuga. Se calcula sobre lo que deberia tardar, no sobre un numero fijo:
    una pelicula de 4K y tres horas no puede medirse con la misma vara que un
    corto en blanco y negro.
    """
    cfg = config().get("tiempos", {})
    mpx = max(0.01, (info.ancho * info.alto) / 1e6)
    fotogramas = duracion * (info.fps or 24.0)
    estimado = fotogramas / max(1.0, FPS_POR_MEGAPIXEL / mpx)
    return max(float(cfg.get("minimo_codificacion", 1800)),
               estimado * float(cfg.get("factor_codificacion", 8)))


def codificar(origen: str, destino: str | Path, crf: int,
              duracion: float = 0.0,
              progreso: Callable[[float, float], None] | None = None,
              cancelar: Callable[[], bool] | None = None,
              marcas: str | None = None) -> ResultadoCodificacion:
    """Codifica la pelicula entera: video a HEVC, todo lo demas copiado."""
    import time

    cfg = config()
    c = cfg.codificacion
    destino = str(destino)
    Path(destino).parent.mkdir(parents=True, exist_ok=True)

    info = ffmpeg.analizar(origen)
    if duracion <= 0:
        duracion = info.duracion

    # ¿Trae el original las marcas de tiempo rotas? Entonces se endereza ANTES
    # de codificar, en vez de descartarlo. Codificar sobre marcas rotas no da un
    # error: da una pelicula estropeada —el partido del 66 perdia 52.542
    # fotogramas y se estiraba de 5.805 a 7.288 segundos— que la verificacion
    # rechaza al final, despues de haber gastado la CPU entera.
    #
    # El enderezado no toca el contenido: copia todas las pistas y solo rehace
    # los relojes, y los rehace A LA VEZ para todas, que es lo que impide que el
    # audio se desplace respecto al video. Cuesta segundos y se borra al acabar.
    fuente, enderezado = origen, None
    if marcas is None:                  # la cola ya lo pregunta; si no, aqui
        marcas = ffmpeg.marcas_rotas(origen)

    # Nunca puede salir mas grande que el original: eso es exactamente lo que
    # la verificacion rechaza al final, asi que se corta en cuanto ocurre en vez
    # de terminar de codificar para tirarlo. Si alguien ha desactivado esa
    # comprobacion, tampoco se corta aqui: manda lo que diga la configuracion.
    tope = 0
    if cfg.verificacion.get("exigir_menor_tamano", True):
        try:
            tope = os.path.getsize(origen)
        except OSError:
            tope = 0

    t0 = time.time()
    try:
        if marcas:
            enderezado = str(Path(destino).with_name("_enderezado.mkv"))
            ffmpeg.remuxar_normalizando(origen, enderezado,
                                        cancelar=cancelar, duracion=duracion)
            fuente = enderezado
        ffmpeg.codificar_video(
            fuente, destino, crf, c.get("preset", "medium"),
            parametros_x265=c.get("parametros_x265", "log-level=error"),
            solo_video=False,
            copiar_audio=bool(c.get("copiar_audio", True)),
            copiar_subtitulos=bool(c.get("copiar_subtitulos", True)),
            duracion=duracion, progreso=progreso, cancelar=cancelar,
            etiqueta="codificacion",
            total=presupuesto(info, duracion),
            tope_bytes=tope,
            referencia=origen,
        )
    except Exception:
        # no dejar restos a medias
        if os.path.exists(destino):
            try:
                os.remove(destino)
            except OSError:
                pass
        raise
    finally:
        # El enderezado es un intermedio del tamaño del original: se va SIEMPRE,
        # salga bien o mal. Dejarlo seria duplicar la pelicula en el area de
        # trabajo sin que nadie sepa que esta ahi.
        if enderezado and os.path.exists(enderezado):
            try:
                os.remove(enderezado)
            except OSError:
                pass

    transcurrido = max(0.001, time.time() - t0)
    info = ffmpeg.analizar(destino)
    fotogramas = duracion * (info.fps or 24.0)
    return ResultadoCodificacion(destino, os.path.getsize(destino),
                                 transcurrido, fotogramas / transcurrido)


def limpiar_trabajo(trabajo_id: int, titulo: str) -> None:
    """Borra el area de trabajo de una pelicula ya resuelta."""
    d = config().trabajo / f"{trabajo_id:05d}_{_nombre_seguro(titulo, 60)}"
    shutil.rmtree(d, ignore_errors=True)
