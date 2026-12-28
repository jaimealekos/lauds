# -*- coding: utf-8 -*-
"""Órdenes de ffmpeg para remux y subtítulos (funciones puras)."""
from __future__ import annotations

AUDIO_MODOS = ("copy", "aac")
# 64k por canal, con un máximo de 384k para 6 canales.
KILOBITS_POR_CANAL = 64
KILOBITS_MAXIMOS = 384


def bitrate_audio(canales: int) -> str:
    """Bitrate AAC en kbps para el número de canales."""
    return f"{min(KILOBITS_POR_CANAL * canales, KILOBITS_MAXIMOS)}k"


def argumentos_remux(ruta: str, inicio_ms: int, video: int,
                     audio: int | None, audio_modo: str, canales: int,
                     codec_video: str = "") -> list[str]:
    """Argumentos de ffmpeg para remuxar a MP4 fragmentado por pipe."""
    if audio_modo not in AUDIO_MODOS:
        raise ValueError(f"modo de audio no admitido: {audio_modo!r}")
    argumentos = [
        "-hide_banner", "-loglevel", "error", "-nostdin",
        "-ss", f"{inicio_ms / 1000:.3f}",
        "-i", ruta,
        "-map", f"0:{video}",
    ]
    if audio is not None:
        argumentos += ["-map", f"0:{audio}"]
    argumentos += [
        "-map_metadata", "-1",
        "-map_chapters", "-1",
        "-sn", "-dn",
        "-c:v", "copy",
    ]
    if codec_video == "hevc":
        argumentos += ["-tag:v", "hvc1"]
    if audio_modo == "aac":
        argumentos += [
            "-c:a", "aac",
            "-b:a", bitrate_audio(canales),
            "-ac", str(canales),
        ]
    else:
        argumentos += ["-c:a", "copy"]
    argumentos += [
        "-movflags", "frag_keyframe+empty_moov+default_base_moof",
        "-frag_duration", "2000000",
        "-f", "mp4", "pipe:1",
    ]
    return argumentos


def argumentos_subtitulo(ruta: str, indice: int | None = None,
                        sub_charenc: str | None = None,
                        salida: str = "pipe:1") -> list[str]:
    """Argumentos de ffmpeg para volcar un subtítulo a WebVTT."""
    argumentos = ["-hide_banner", "-loglevel", "error", "-nostdin"]
    if sub_charenc:
        argumentos += ["-sub_charenc", sub_charenc]
    argumentos += ["-i", ruta]
    if indice is not None:
        argumentos += ["-map", f"0:{indice}"]
    argumentos += ["-f", "webvtt", salida]
    return argumentos
