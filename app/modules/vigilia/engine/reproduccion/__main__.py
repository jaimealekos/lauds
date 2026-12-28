# -*- coding: utf-8 -*-
"""Arranque del servicio: `cd modules/vigilia/engine && python3 -m reproduccion`."""
from __future__ import annotations

import signal
import sys
import threading

from . import ajustes, subtitulos
from .http import crear_servidor


def _instalar_sigterm(servidor) -> None:
    """Al recibir SIGTERM, pide el apagado del servidor sin bloquear la señal."""
    def _manejar(_numero, _marco) -> None:
        threading.Thread(target=servidor.shutdown, daemon=True).start()
    signal.signal(signal.SIGTERM, _manejar)


def main() -> int:
    try:
        configuracion = ajustes.cargar()
    except ajustes.AjustesInvalidos as e:
        print(f"Error: {e}", file=sys.stderr)
        return 2
    try:
        servidor = crear_servidor("127.0.0.1", configuracion.puerto,
                                  configuracion)
    except subtitulos.ErrorSubtitulo as e:
        print(f"Error: REPRODUCCION_CACHE no utilizable: {e}",
              file=sys.stderr)
        return 2
    except OSError as e:
        print(f"Error: no se pudo escuchar en 127.0.0.1:"
              f"{configuracion.puerto}: {e}", file=sys.stderr)
        return 1
    _instalar_sigterm(servidor)
    try:
        servidor.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        servidor.server_close()
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
