# -*- coding: utf-8 -*-
"""A que OBRA pertenece cada fichero, y que numero hace dentro de ella.

Una obra es una clave de agrupacion y nada mas: **nunca es una unidad de
trabajo**. Sondar, codificar, verificar y sustituir siguen actuando sobre un
fichero suelto, exactamente igual que antes. Eso es lo que hace que meter series
no obligue a rehacer el motor.

**Una pelicula es una obra de un episodio.** Con esa regla no hay dos modelos de
datos, hay uno, y el codigo de agregacion vale para las dos cosas.

Las carpetas reales sobre las que se probo esto no se parecen entre si:

    SERIES     Serie/Serie T1/Serie.S01E01.mp4
    ANIME      Serie/Serie Ep 01.mkv                (sin carpeta de temporada)
    DOCUS      Titulo (2021)/Titulo (2021).mkv      (una pelicula por carpeta)
    DOCUS-EPS  Titulo (2022)/01 - Capitulo.mp4      (sin marca S/E)
    FUTBOL     1960.05.18 - Final - Madrid 7-3.mp4  (sueltos en la raiz)

Por eso el agrupado NO se hace parseando nombres, sino por carpeta: es
estructural y siempre esta. Los nombres solo se miran para sacar el numero de
temporada y episodio, y si no se ve, se dice que no se ve.
"""
from __future__ import annotations

import os
import re
from pathlib import Path

_MARCA = r"(?:season|temporada|saison|staffel|stagione|s|t)"

# Carpetas que solo dicen "temporada": 'Temporada 3', 'S02', o simplemente '3'.
_RE_SOLO_TEMPORADA = re.compile(rf"^{_MARCA}\s*\.?\s*(\d{{1,3}})$|^(\d{{1,3}})$", re.I)

# Carpetas de temporada con el nombre de la serie delante: '1923 T1', 'Dark S02'.
# El separador es obligatorio, o 'Gigantes 2' se leeria como la temporada 2 de
# 'Gigante' aprovechando la ese del final.
_RE_TEMPORADA_CON_NOMBRE = re.compile(
    rf"^(.+?)[\s._-]+{_MARCA}\s*\.?\s*(\d{{1,3}})$", re.I)

# Marcas de temporada+episodio, de mas a menos fiable.
_RE_SE = (
    re.compile(r"[sS](\d{1,3})[\s._-]*[eE](\d{1,4})"),          # S01E02
    re.compile(r"[tT](\d{1,2})[\s._-]*[cCeE][pP]?(\d{1,4})"),   # T1C02, T1Ep02
    # 1x02: el episodio necesita DOS digitos. Con uno solo, '3x3 Eyes' se leia
    # como temporada 3 episodio 3, cuando '3x3' es parte del titulo.
    re.compile(r"(?<![\dxX])(\d{1,2})[xX](\d{2,3})(?!\d)"),
)
# Solo numero de episodio, sin temporada. Se prueban ANTES que el patron NxNN
# porque un 'Ep 01' explicito es mas de fiar que cualquier deduccion.
_RE_EP = (
    re.compile(r"\b(?:ep|episodio|episode|cap|capitulo|folge)\s*\.?\s*(\d{1,4})\b",
               re.I),
    re.compile(r"^\s*(\d{1,3})\s*[-–_.]\s+"),                   # "01 - Titulo"
)


def _limpia(nombre: str) -> str:
    return re.sub(r"\s+", " ", nombre.replace("_", " ")).strip()


def temporada_de_carpeta(nombre: str) -> tuple[int | None, str]:
    """Lee una carpeta de temporada.

    Devuelve (numero, nombre_de_la_obra_si_venia_delante). 'Temporada 3' da
    (3, ''); '1923 T1' da (1, '1923'); 'Ikiru (1952)' da (None, '').
    """
    limpio = _limpia(nombre)
    m = _RE_SOLO_TEMPORADA.match(limpio)
    if m:
        valor = m.group(1) or m.group(2)
        try:
            return int(valor), ""
        except (TypeError, ValueError):
            return None, ""
    m = _RE_TEMPORADA_CON_NOMBRE.match(limpio)
    if m:
        try:
            return int(m.group(2)), _limpia(m.group(1))
        except (TypeError, ValueError):
            return None, ""
    return None, ""


def derivar(ruta: str, raiz: str) -> tuple[str, int | None, int | None]:
    """(obra, temporada, episodio) a partir de la ruta.

    La obra es la carpeta que contiene al fichero; si esa carpeta solo indica
    temporada, se sube un nivel. Y si el fichero cuelga directo de la raiz
    elegida, **el fichero es su propia obra**: eso es lo que hace que una carpeta
    plana de peliculas siga funcionando sin ninguna rama especial.
    """
    p = Path(os.path.normpath(ruta))
    raizp = Path(os.path.normpath(raiz))
    carpeta = p.parent

    if os.path.normcase(str(carpeta)) == os.path.normcase(str(raizp)):
        obra, temporada = p.stem, None      # suelto en la raiz: obra de uno
    else:
        temporada, nombre_delante = temporada_de_carpeta(carpeta.name)
        if temporada is None:
            obra = carpeta.name
        elif carpeta.parent and os.path.normcase(str(carpeta.parent)) != \
                os.path.normcase(str(raizp.parent)) and carpeta.parent != carpeta:
            # 'Serie/Serie T1/x.mkv' -> la obra es la carpeta de arriba
            obra = carpeta.parent.name or nombre_delante or carpeta.name
            if os.path.normcase(str(carpeta.parent)) == os.path.normcase(str(raizp)):
                obra = nombre_delante or carpeta.name
        else:
            obra = nombre_delante or carpeta.name

    t, e = numeracion(p.name)
    if t is None:
        t = temporada
    return _limpia(obra) or p.stem, t, e


def numeracion(nombre: str) -> tuple[int | None, int | None]:
    """Temporada y episodio leidos del nombre del fichero."""
    base = os.path.splitext(nombre)[0]
    # SxxExx y TxCxx son inequivocos: se miran primero.
    for r in _RE_SE[:2]:
        m = r.search(base)
        if m:
            try:
                return int(m.group(1)), int(m.group(2))
            except ValueError:
                pass
    # Un 'Ep 01' explicito vale mas que deducir de un 'NxNN' que puede ser titulo.
    for r in _RE_EP:
        m = r.search(base)
        if m:
            try:
                return None, int(m.group(1))
            except ValueError:
                pass
    m = _RE_SE[2].search(base)
    if m:
        try:
            return int(m.group(1)), int(m.group(2))
        except ValueError:
            pass
    return None, None


def etiqueta(obra: str, temporada: int | None, episodio: int | None,
             titulo: str = "", con_obra: bool = True) -> str:
    """Como se escribe esto para que se entienda leido solo.

    En la pantalla de la cola no hay fila madre que de contexto, asi que el
    titulo tiene que bastarse: `Serie · T02E05 · Nombre del episodio`.
    """
    trozos = []
    if con_obra and obra:
        trozos.append(obra)
    if temporada is not None and episodio is not None:
        trozos.append(f"T{temporada:02d}E{episodio:02d}")
    elif episodio is not None:
        trozos.append(f"E{episodio:02d}")
    if titulo and titulo != obra:
        trozos.append(titulo)
    return " · ".join(trozos) or titulo or obra
