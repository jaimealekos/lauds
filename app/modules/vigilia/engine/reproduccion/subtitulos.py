# -*- coding: utf-8 -*-
"""Extracción de subtítulos a WebVTT y caché en disco."""
from __future__ import annotations

import hashlib
import os
import subprocess
import sys
import threading
from contextlib import contextmanager
from pathlib import Path

from . import ordenes

EXTENSIONES_EXTERNAS = (".srt", ".ass", ".ssa", ".vtt")


class ErrorSubtitulo(RuntimeError):
    """No se pudo extraer o servir el subtítulo."""


def extension_externa_valida(ruta: str) -> bool:
    """True si la ruta tiene una extensión de subtítulo externo admitida."""
    return Path(ruta).suffix.lower() in EXTENSIONES_EXTERNAS


def limpiar_temporales(carpeta: Path) -> int:
    """Borra los restos `*.tmp-*` que dejó un corte anterior."""
    if not carpeta.is_dir():
        return 0
    eliminados = 0
    for ruta in carpeta.glob("*.tmp-*"):
        try:
            if ruta.is_file() or ruta.is_symlink():
                ruta.unlink()
                eliminados += 1
        except OSError as e:
            print(f"Aviso: no se pudo borrar el temporal {ruta}: {e}",
                  file=sys.stderr, flush=True)
    return eliminados


def _es_utf8(ruta: str) -> bool:
    try:
        with open(ruta, "rb") as fh:
            datos = fh.read()
    except OSError as e:
        raise ErrorSubtitulo(f"no se pudo leer el subtítulo {ruta}: {e}") from e
    try:
        datos.decode("utf-8")
    except UnicodeDecodeError:
        return False
    return True


def _ultimas_lineas(crudo: bytes | None, maximo: int = 5) -> str:
    texto = (crudo or b"").decode("utf-8", errors="replace")
    lineas = [linea.strip() for linea in texto.splitlines() if linea.strip()]
    return " | ".join(lineas[-maximo:])


def clave_cache(ruta: str, indice: int | None) -> str:
    """sha256 de `ruta|tamaño|mtime_ns|indice`."""
    try:
        estado = os.stat(ruta)
    except OSError as e:
        raise ErrorSubtitulo(f"no se pudo leer el fichero {ruta}: {e}") from e
    indice_txt = "" if indice is None else str(indice)
    texto = f"{ruta}|{estado.st_size}|{estado.st_mtime_ns}|{indice_txt}"
    return hashlib.sha256(texto.encode("utf-8")).hexdigest()


class CacheSubtitulos:
    """Extrae subtítulos con ffmpeg y reutiliza el WebVTT ya extraído."""

    def __init__(self, carpeta: Path, ffmpeg: str, plazo: float) -> None:
        self.carpeta = Path(carpeta)
        self.ffmpeg = ffmpeg
        self.plazo = plazo
        try:
            self.carpeta.mkdir(parents=True, exist_ok=True)
        except OSError as e:
            raise ErrorSubtitulo(
                f"no se pudo crear la caché {self.carpeta}: {e}") from e
        limpiar_temporales(self.carpeta)
        self._guardia = threading.Lock()
        self._candados: dict[str, threading.Lock] = {}
        self._usos: dict[str, int] = {}

    def ruta_cache(self, ruta: str, indice: int | None) -> Path:
        return self.carpeta / f"{clave_cache(ruta, indice)}.vtt"

    @contextmanager
    def _candado(self, clave: str):
        with self._guardia:
            candado = self._candados.get(clave)
            if candado is None:
                candado = threading.Lock()
                self._candados[clave] = candado
            self._usos[clave] = self._usos.get(clave, 0) + 1
        try:
            with candado:
                yield
        finally:
            with self._guardia:
                restantes = self._usos[clave] - 1
                if restantes <= 0:
                    del self._usos[clave]
                    self._candados.pop(clave, None)
                else:
                    self._usos[clave] = restantes

    def obtener(self, ruta: str, indice: int | None = None) -> bytes:
        """Devuelve el WebVTT, de caché o extrayéndolo si aún no existe."""
        destino = self.ruta_cache(ruta, indice)
        try:
            return destino.read_bytes()
        except FileNotFoundError:
            pass
        except OSError as e:
            raise ErrorSubtitulo(
                f"no se pudo leer la caché {destino}: {e}") from e
        with self._candado(destino.name):
            try:
                return destino.read_bytes()
            except FileNotFoundError:
                pass
            except OSError as e:
                raise ErrorSubtitulo(
                    f"no se pudo leer la caché {destino}: {e}") from e
            return self._extraer(ruta, indice, destino)

    def _extraer(self, ruta: str, indice: int | None,
                 destino: Path) -> bytes:
        externo = indice is None
        if externo and not extension_externa_valida(ruta):
            raise ErrorSubtitulo(
                f"extensión de subtítulo no admitida: {ruta}")
        sub_charenc = None
        if externo and not _es_utf8(ruta):
            sub_charenc = "CP1252"
        temporal = destino.with_name(
            f"{destino.name}.tmp-{os.getpid()}")
        try:
            temporal.unlink()
        except FileNotFoundError:
            pass
        except OSError as e:
            raise ErrorSubtitulo(
                f"no se pudo preparar el temporal {temporal}: {e}") from e
        args = [self.ffmpeg] + ordenes.argumentos_subtitulo(
            ruta, indice, sub_charenc, str(temporal))
        try:
            proceso = subprocess.run(
                args, stdin=subprocess.DEVNULL, capture_output=True,
                timeout=self.plazo, shell=False)
        except subprocess.TimeoutExpired as e:
            self._borrar(temporal)
            raise ErrorSubtitulo(
                "la extracción del subtítulo superó el plazo de "
                f"{self.plazo:g} s") from e
        except OSError as e:
            self._borrar(temporal)
            raise ErrorSubtitulo(
                f"no se pudo lanzar ffmpeg para el subtítulo: {e}") from e
        if proceso.returncode != 0:
            self._borrar(temporal)
            motivo = _ultimas_lineas(proceso.stderr, 5)
            if not motivo:
                motivo = f"ffmpeg devolvió {proceso.returncode}"
            raise ErrorSubtitulo(
                f"ffmpeg falló al extraer el subtítulo: {motivo}")
        if not temporal.is_file() or temporal.stat().st_size == 0:
            self._borrar(temporal)
            raise ErrorSubtitulo("ffmpeg no escribió el subtítulo")
        try:
            os.replace(temporal, destino)
            return destino.read_bytes()
        except OSError as e:
            self._borrar(temporal)
            raise ErrorSubtitulo(
                f"no se pudo guardar el subtítulo en caché {destino}: {e}"
            ) from e

    @staticmethod
    def _borrar(ruta: Path) -> None:
        try:
            ruta.unlink()
        except FileNotFoundError:
            pass
        except OSError as e:
            print(f"Aviso: no se pudo borrar el temporal {ruta}: {e}",
                  file=sys.stderr, flush=True)
