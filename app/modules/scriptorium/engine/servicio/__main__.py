# -*- coding: utf-8 -*-
"""Arranque del servicio: `cd modules/scriptorium/engine && python3 -m servicio`."""
from __future__ import annotations

import os
import shutil
import signal
import sys
import threading
from pathlib import Path

from nucleo import ffmpeg, sonda
from nucleo.bd import BaseCatalogo
from nucleo.config import config

from .http import crear_servidor
from .recompresion import Recompresion
from .sondas import Sondas

ESCUCHAR_DEFECTO = "127.0.0.1:8098"
RAICES_DEFECTO = "/volume1/media:/volume2/media2"
SONDAS_DEFECTO = "/volume1/apps/bibliotecario/compresion/sondas"


def _fallo(mensaje: str) -> int:
    print(mensaje, file=sys.stderr)
    return 1


def _parsear_escucha(valor: str) -> tuple[str, int] | None:
    host, sep, puerto_txt = valor.rpartition(":")
    if not sep or not host or not puerto_txt:
        return None
    try:
        puerto = int(puerto_txt)
    except ValueError:
        return None
    if not 0 <= puerto <= 65535:
        return None
    return host, puerto


def _limpiar_restos(carpeta: Path) -> None:
    """Borra restos temporales que un corte anterior dejo en el area de trabajo."""
    try:
        entradas = list(carpeta.iterdir())
    except OSError as e:
        print(f"Aviso: no pude revisar restos en {carpeta}: {e}", file=sys.stderr)
        return
    for p in entradas:
        try:
            if p.is_dir() and (p.name.startswith("sonda_")
                               or p.name.startswith("tmp")):
                shutil.rmtree(p)
            elif (p.is_file() and p.name.startswith("tmp")
                    and p.name.endswith(".err")):
                p.unlink()
        except OSError as e:
            print(f"Aviso: no pude borrar el resto {p}: {e}", file=sys.stderr)


def main() -> int:
    escucha = os.environ.get("COMPRESION_ESCUCHAR", ESCUCHAR_DEFECTO)
    direccion = _parsear_escucha(escucha)
    if direccion is None:
        return _fallo(f"COMPRESION_ESCUCHAR no es host:puerto válido: {escucha}")

    raices_txt = os.environ.get("COMPRESION_RAICES", RAICES_DEFECTO)
    raices = [r for r in raices_txt.split(":") if r]
    if not raices:
        return _fallo("COMPRESION_RAICES no define ninguna raíz")
    for raiz in raices:
        if not os.path.exists(raiz):
            return _fallo(f"La raíz {raiz} no existe o no está disponible")
        if not os.path.isdir(raiz):
            return _fallo(f"La raíz {raiz} no es una carpeta")
        if not os.access(raiz, os.R_OK | os.X_OK):
            return _fallo(f"La raíz {raiz} no se puede leer")
        try:
            with os.scandir(raiz) as it:
                next(it, None)
        except OSError as e:
            return _fallo(f"La raíz {raiz} no se puede leer: {e}")

    carpeta_sondas = Path(os.environ.get("COMPRESION_SONDAS", SONDAS_DEFECTO))
    try:
        carpeta_sondas.mkdir(parents=True, exist_ok=True)
    except OSError as e:
        return _fallo(f"La carpeta de sondas {carpeta_sondas} no se puede crear: {e}")
    if not carpeta_sondas.is_dir():
        return _fallo(f"La carpeta de sondas {carpeta_sondas} no es una carpeta")
    if not os.access(carpeta_sondas, os.W_OK | os.X_OK):
        return _fallo(f"La carpeta de sondas {carpeta_sondas} no se puede escribir")

    cfg = config()
    if cfg.faltan_binarios:
        return _fallo(f"Faltan binarios necesarios: {', '.join(cfg.faltan_binarios)}. "
                      f"Revisa rutas.ffmpeg y rutas.ffprobe en {cfg.fichero_ajustes}")
    falta = ffmpeg.lo_que_falta()
    if falta:
        return _fallo(f"ffmpeg no sirve para comprimir: falta {', '.join(falta)}. "
                      f"Revisa rutas.ffmpeg en {cfg.fichero_ajustes}")
    _limpiar_restos(cfg.trabajo)

    try:
        catalogo = BaseCatalogo()
        existentes = {
            os.path.normcase(os.path.normpath(str(r["ruta"])))
            for r in catalogo.raices()
        }
        for raiz in raices:
            norm = os.path.normpath(raiz)
            if os.path.normcase(norm) not in existentes:
                catalogo.anadir_raiz(norm)
    except Exception as e:  # noqa: BLE001 - arranque: mensaje y código 1
        return _fallo(f"No se pudo preparar el catálogo: {e}")

    cpu = threading.Lock()
    try:
        sondas = Sondas(carpeta_sondas, cpu, sonda.sondear)
        recompresion = Recompresion(cpu, sondas=sondas)
    except OSError as e:
        return _fallo(f"No se pudo abrir el servicio: {e}")

    host, puerto = direccion
    try:
        servidor = crear_servidor(host, puerto, sondas, recompresion, raices)
    except OSError as e:
        return _fallo(f"No se pudo escuchar en {host}:{puerto}: {e}")

    def _pedir_parada(*_args) -> None:
        threading.Thread(target=servidor.shutdown, daemon=True).start()

    try:
        signal.signal(signal.SIGTERM, _pedir_parada)
    except (AttributeError, ValueError):
        pass

    sondas.arrancar()
    recompresion.arrancar()
    try:
        servidor.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        servidor.server_close()
        recompresion.parar()
        sondas.parar()
    return 0


if __name__ == "__main__":
    sys.exit(main())
