# -*- coding: utf-8 -*-
"""Medios de prueba generados con el ffmpeg del sistema en tmp_path."""
from __future__ import annotations

import shutil
import subprocess
from pathlib import Path

import pytest


def _ffmpeg_y_ffprobe() -> tuple[Path, Path] | None:
    ffmpeg = shutil.which("ffmpeg")
    ffprobe = shutil.which("ffprobe")
    if not ffmpeg or not ffprobe:
        return None
    return Path(ffmpeg).resolve(), Path(ffprobe).resolve()


def _ejecutar(args: list[str]) -> None:
    proceso = subprocess.run(args, capture_output=True, text=True)
    if proceso.returncode != 0:
        raise AssertionError(
            f"falló {' '.join(args)}:\n{proceso.stderr[-1000:]}")


@pytest.fixture
def medios(tmp_path):
    rutas = _ffmpeg_y_ffprobe()
    if rutas is None:
        pytest.skip("sin ffmpeg o ffprobe en el PATH")
    ffmpeg, ffprobe = rutas
    raiz = tmp_path / "raiz"
    cache = tmp_path / "cache"
    raiz.mkdir()
    cache.mkdir()

    sub = tmp_path / "sub.srt"
    sub.write_text(
        "1\n"
        "00:00:00,500 --> 00:00:02,000\n"
        "Hola mundo\n"
        "\n"
        "2\n"
        "00:00:03,000 --> 00:00:05,000\n"
        "Segunda cue\n",
        encoding="utf-8")

    mkv = raiz / "peli.mkv"
    _ejecutar([
        str(ffmpeg), "-hide_banner", "-loglevel", "error", "-y",
        "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=25:duration=6",
        "-f", "lavfi",
        "-i", "sine=frequency=440:sample_rate=48000:duration=6",
        "-i", str(sub),
        "-map", "0:v:0", "-map", "1:a:0", "-map", "2:s:0",
        "-c:v", "libx264", "-preset", "ultrafast", "-g", "12",
        "-keyint_min", "12", "-sc_threshold", "0",
        "-pix_fmt", "yuv420p",
        "-c:a", "ac3", "-ac", "6", "-b:a", "384k",
        "-c:s", "srt",
        str(mkv),
    ])

    mp4 = raiz / "peli.mp4"
    _ejecutar([
        str(ffmpeg), "-hide_banner", "-loglevel", "error", "-y",
        "-f", "lavfi", "-i", "testsrc2=size=160x90:rate=25:duration=6",
        "-f", "lavfi",
        "-i", "sine=frequency=440:sample_rate=48000:duration=6",
        "-map", "0:v:0", "-map", "1:a:0",
        "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
        "-c:a", "aac", "-ac", "2", "-b:a", "96k",
        str(mp4),
    ])

    srt_cp1252 = raiz / "externo.srt"
    srt_cp1252.write_bytes(
        "1\n00:00:01,000 --> 00:00:03,000\n"
        "La canción suena bien\n".encode("cp1252"))
    txt = raiz / "notas.txt"
    txt.write_text("no es un subtítulo\n", encoding="utf-8")

    return {
        "raiz": raiz,
        "cache": cache,
        "mkv": mkv,
        "mp4": mp4,
        "srt_cp1252": srt_cp1252,
        "txt": txt,
        "indice_srt": 2,
        "ffmpeg": str(ffmpeg),
        "ffprobe": str(ffprobe),
    }
