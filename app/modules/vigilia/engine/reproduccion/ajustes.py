# -*- coding: utf-8 -*-
"""Configuración del servicio de reproducción (variables de entorno)."""
from __future__ import annotations

import math
import os
from dataclasses import dataclass
from pathlib import Path
from typing import Mapping

PUERTO_DEFECTO = 8099
FFMPEG_DEFECTO = "/opt/ffmpeg/bin/ffmpeg"
MAX_DEFECTO = 3
PLAZO_SUBTITULO_DEFECTO = 900.0
# Plazo sin actividad de la conexión y de la salida de ffmpeg, en segundos.
PLAZO_INACTIVIDAD_DEFECTO = 60.0
# Plazo máximo que el cliente puede dejar de leer el vídeo (una pausa larga)
# antes de cortar el remux y liberar su hueco, en segundos.
PAUSA_MAXIMA_DEFECTO = 3600.0


class AjustesInvalidos(ValueError):
    """Falta una variable obligatoria o un número no es válido."""


@dataclass(frozen=True)
class Ajustes:
    puerto: int
    raices: tuple[str, ...]
    ffmpeg: str
    cache: Path
    max_remuxes: int
    plazo_subtitulo: float
    plazo_inactividad: float
    pausa_maxima: float

    @property
    def ffprobe(self) -> str:
        """ffprobe hermano del ffmpeg configurado."""
        return str(Path(self.ffmpeg).with_name("ffprobe"))


def _obligatorio(entorno: Mapping[str, str], nombre: str) -> str:
    valor = entorno.get(nombre)
    if valor is None or not valor.strip():
        raise AjustesInvalidos(f"falta la variable obligatoria {nombre}")
    return valor.strip()


def _opcional(entorno: Mapping[str, str], nombre: str, defecto: str) -> str:
    if nombre not in entorno:
        return defecto
    valor = entorno[nombre].strip()
    if not valor:
        raise AjustesInvalidos(f"{nombre} no puede estar vacía")
    return valor


def _entero(entorno: Mapping[str, str], nombre: str, defecto: int | None,
            minimo: int, maximo: int | None = None) -> int:
    if nombre not in entorno:
        if defecto is None:
            raise AjustesInvalidos(f"falta la variable obligatoria {nombre}")
        return defecto
    crudo = entorno[nombre].strip()
    try:
        valor = int(crudo)
    except ValueError as e:
        raise AjustesInvalidos(
            f"{nombre} no es un número entero válido: {crudo!r}") from e
    if valor < minimo or (maximo is not None and valor > maximo):
        if maximo is None:
            rango = f"mayor o igual que {minimo}"
        else:
            rango = f"entre {minimo} y {maximo}"
        raise AjustesInvalidos(f"{nombre} debe estar {rango}: {valor}")
    return valor


def _numero(entorno: Mapping[str, str], nombre: str,
            defecto: float) -> float:
    if nombre not in entorno:
        return defecto
    crudo = entorno[nombre].strip()
    try:
        valor = float(crudo)
    except ValueError as e:
        raise AjustesInvalidos(
            f"{nombre} no es un número válido: {crudo!r}") from e
    if not math.isfinite(valor) or valor <= 0:
        raise AjustesInvalidos(
            f"{nombre} debe ser un número positivo: {crudo!r}")
    return valor


def cargar(entorno: Mapping[str, str] | None = None) -> Ajustes:
    """Valida el entorno y devuelve los ajustes del servicio."""
    if entorno is None:
        entorno = os.environ
    raices_txt = _obligatorio(entorno, "REPRODUCCION_RAICES")
    raices = tuple(r for r in raices_txt.split(":") if r)
    if not raices:
        raise AjustesInvalidos(
            "REPRODUCCION_RAICES no define ninguna carpeta")
    for raiz in raices:
        if not os.path.isabs(raiz):
            raise AjustesInvalidos(
                "REPRODUCCION_RAICES debe contener rutas absolutas: "
                f"{raiz!r}")
    cache = Path(_obligatorio(entorno, "REPRODUCCION_CACHE"))
    return Ajustes(
        puerto=_entero(entorno, "REPRODUCCION_PUERTO", PUERTO_DEFECTO,
                       0, 65535),
        raices=raices,
        ffmpeg=_opcional(entorno, "REPRODUCCION_FFMPEG", FFMPEG_DEFECTO),
        cache=cache,
        max_remuxes=_entero(entorno, "REPRODUCCION_MAX", MAX_DEFECTO, 1),
        plazo_subtitulo=_numero(
            entorno, "REPRODUCCION_PLAZO_SUBTITULO",
            PLAZO_SUBTITULO_DEFECTO),
        plazo_inactividad=_numero(
            entorno, "REPRODUCCION_PLAZO_INACTIVIDAD",
            PLAZO_INACTIVIDAD_DEFECTO),
        pausa_maxima=_numero(
            entorno, "REPRODUCCION_PAUSA_MAXIMA", PAUSA_MAXIMA_DEFECTO),
    )
