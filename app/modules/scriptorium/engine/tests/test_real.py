# -*- coding: utf-8 -*-
"""Prueba con ffmpeg real: solo corre si el entorno da sus rutas."""
from __future__ import annotations

import json
import os
import subprocess

import pytest

from nucleo import config as config_mod
from nucleo import sonda


def test_sonda_real_con_ffmpeg(tmp_path, monkeypatch):
    ffmpeg = os.environ.get("COMPRESION_FFMPEG_REAL")
    ffprobe = os.environ.get("COMPRESION_FFPROBE_REAL")
    if not ffmpeg or not ffprobe:
        pytest.skip("faltan COMPRESION_FFMPEG_REAL y COMPRESION_FFPROBE_REAL")
    if not (os.path.isfile(ffmpeg) and os.path.isfile(ffprobe)):
        pytest.skip("las rutas de ffmpeg real no existen")

    base = tmp_path / "xdg"
    monkeypatch.setenv("XDG_DATA_HOME", str(base))
    carpeta = base / "kompressor"
    carpeta.mkdir(parents=True)
    ajustes = {
        "rutas": {
            "ffmpeg": ffmpeg,
            "ffprobe": ffprobe,
            "trabajo": str(tmp_path / "trabajo"),
        },
        "plex": {"usar": False},
        "sonda": {
            "segmentos": 3,
            "duracion_segmento": 10,
            "preset": "ultrafast",
        },
    }
    (carpeta / "ajustes.json").write_text(
        json.dumps(ajustes), encoding="utf-8")
    config_mod.recargar()

    video = tmp_path / "origen.mp4"
    subprocess.run(
        [ffmpeg, "-y", "-loglevel", "error",
         "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=180",
         "-c:v", "libx264", "-crf", "10", "-an", str(video)],
        check=True, timeout=300)

    resultado = sonda.sondear(str(video))
    assert isinstance(resultado, sonda.ResultadoSonda)
    assert resultado.historial
