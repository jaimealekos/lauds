# -*- coding: utf-8 -*-
"""Abrir un video en el instante justo, con su subtitulo cargado.

El objetivo es que revisar una pelicula cueste cinco segundos y no cinco minutos:
en vez de abrirla por el principio y buscar dialogo a mano, se salta directamente
a una frase larga sacada del propio .srt.

Soporta mpv (el mejor para esto), VLC y, como ultimo recurso, el reproductor que
Windows tenga asociado (sin poder situar el instante).
"""
from __future__ import annotations

import os
import shutil
import subprocess
from pathlib import Path

from .config import config

_RUTAS_HABITUALES = [
    r"C:\Program Files\mpv\mpv.exe",
    r"C:\Program Files\VideoLAN\VLC\vlc.exe",
    r"C:\Program Files (x86)\VideoLAN\VLC\vlc.exe",
    r"C:\Program Files\MPC-HC64\mpc-hc64.exe",
]


def localizar() -> tuple[str, str]:
    """Devuelve (ruta, familia) del mejor reproductor disponible."""
    cfg = config()
    if cfg.mpv and os.path.exists(cfg.mpv):
        return cfg.mpv, "mpv"
    for nombre, familia in (("mpv", "mpv"), ("vlc", "vlc")):
        hallado = shutil.which(nombre)
        if hallado:
            return hallado, familia
    for ruta in _RUTAS_HABITUALES:
        if os.path.exists(ruta):
            return ruta, ("mpv" if "mpv" in ruta.lower() else
                          "vlc" if "vlc" in ruta.lower() else "otro")
    return "", "ninguno"


def abrir(video: str, instante: float = 0.0, subtitulo: str | None = None,
          titulo: str | None = None) -> tuple[bool, str]:
    """Abre `video` en el segundo `instante` con `subtitulo` cargado."""
    if not os.path.exists(video):
        return False, "el fichero no esta"

    ruta, familia = localizar()
    instante = max(0.0, float(instante))

    if familia == "mpv":
        cmd = [ruta, video, f"--start={instante:.2f}",
               "--force-window=yes", "--keep-open=yes"]
        if titulo:
            cmd.append(f"--title={titulo}")
        if subtitulo and os.path.exists(subtitulo):
            cmd += [f"--sub-file={subtitulo}", "--sid=1"]
    elif familia == "vlc":
        # --no-one-instance: si no, la segunda pelicula sustituye a la primera
        # en la misma ventana y la comparacion lado a lado no funciona
        cmd = [ruta, "--no-one-instance", video, f"--start-time={instante:.2f}"]
        if titulo:
            cmd.append(f"--meta-title={titulo}")
        if subtitulo and os.path.exists(subtitulo):
            cmd.append(f"--sub-file={subtitulo}")
    elif familia == "otro":
        cmd = [ruta, video]
    else:
        try:
            os.startfile(video)  # type: ignore[attr-defined]
            return True, ("abierto con el reproductor de Windows: no se puede situar el "
                          "instante ni cargar el subtitulo")
        except OSError as e:
            return False, str(e)

    try:
        subprocess.Popen(cmd, close_fds=True)
    except OSError as e:
        return False, str(e)

    aviso = ""
    if familia == "vlc" and subtitulo:
        aviso = " (VLC a veces ignora --sub-file: cargalo desde el menu si no sale)"
    return True, f"abierto con {Path(ruta).stem}{aviso}"


def comparar(original: str, nuevo: str, instante: float = 0.0) -> tuple[bool, str]:
    """Abre las dos versiones en el mismo instante para juzgar si se ve peor."""
    ok1, m1 = abrir(original, instante, titulo="ORIGINAL (H.264)")
    ok2, m2 = abrir(nuevo, instante, titulo="NUEVO (H.265)")
    if ok1 and ok2:
        return True, "abiertas las dos versiones en el mismo instante"
    return False, f"original: {m1}; nuevo: {m2}"
