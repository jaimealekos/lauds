# -*- coding: utf-8 -*-
"""Pruebas de las órdenes puras de ffmpeg."""
from __future__ import annotations

import pytest

from reproduccion import ordenes


def test_remux_con_audio_copiado_h264():
    argumentos = ordenes.argumentos_remux(
        ruta="/pelis/peli.mkv", inicio_ms=61500, video=0, audio=1,
        audio_modo="copy", canales=2, codec_video="h264")
    assert argumentos == [
        "-hide_banner", "-loglevel", "error", "-nostdin",
        "-ss", "61.500",
        "-i", "/pelis/peli.mkv",
        "-map", "0:0",
        "-map", "0:1",
        "-map_metadata", "-1",
        "-map_chapters", "-1",
        "-sn", "-dn",
        "-c:v", "copy",
        "-c:a", "copy",
        "-movflags", "frag_keyframe+empty_moov+default_base_moof",
        "-frag_duration", "2000000",
        "-f", "mp4", "pipe:1",
    ]


def test_remux_aac_seis_canales_hevc():
    argumentos = ordenes.argumentos_remux(
        ruta="/pelis/peli.mkv", inicio_ms=0, video=0, audio=2,
        audio_modo="aac", canales=6, codec_video="hevc")
    assert "-ss" in argumentos
    assert argumentos[argumentos.index("-ss") + 1] == "0.000"
    assert argumentos[argumentos.index("-tag:v") + 1] == "hvc1"
    assert argumentos[argumentos.index("-c:v") + 1] == "copy"
    assert argumentos[argumentos.index("-c:a") + 1] == "aac"
    assert argumentos[argumentos.index("-b:a") + 1] == "384k"
    assert argumentos[argumentos.index("-ac") + 1] == "6"
    assert argumentos.count("-map") == 2
    assert argumentos.index("-map") < argumentos.index("-map_metadata")
    assert argumentos[-5:] == [
        "-frag_duration", "2000000", "-f", "mp4", "pipe:1"]


def test_remux_sin_audio_no_tiene_segundo_map():
    argumentos = ordenes.argumentos_remux(
        ruta="/pelis/peli.mp4", inicio_ms=0, video=0, audio=None,
        audio_modo="copy", canales=2, codec_video="h264")
    assert argumentos.count("-map") == 1
    assert argumentos[argumentos.index("-map") + 1] == "0:0"


@pytest.mark.parametrize(
    ("canales", "esperado"),
    [(1, "64k"), (2, "128k"), (5, "320k"), (6, "384k")])
def test_aac_bitrate_por_canal_con_tope(canales, esperado):
    argumentos = ordenes.argumentos_remux(
        ruta="/peli.mkv", inicio_ms=0, video=0, audio=1,
        audio_modo="aac", canales=canales, codec_video="h264")
    assert argumentos[argumentos.index("-b:a") + 1] == esperado
    assert argumentos[argumentos.index("-ac") + 1] == str(canales)


def test_subtitulo_externo_sin_sub_charenc():
    argumentos = ordenes.argumentos_subtitulo(
        "/pelis/peli.srt", indice=None, sub_charenc=None,
        salida="/cache/x.vtt")
    assert argumentos == [
        "-hide_banner", "-loglevel", "error", "-nostdin",
        "-i", "/pelis/peli.srt",
        "-f", "webvtt", "/cache/x.vtt",
    ]


def test_subtitulo_externo_con_sub_charenc():
    argumentos = ordenes.argumentos_subtitulo(
        "/pelis/peli.srt", indice=None, sub_charenc="CP1252",
        salida="/cache/x.vtt")
    assert argumentos == [
        "-hide_banner", "-loglevel", "error", "-nostdin",
        "-sub_charenc", "CP1252",
        "-i", "/pelis/peli.srt",
        "-f", "webvtt", "/cache/x.vtt",
    ]


def test_subtitulo_incrustado_con_map():
    argumentos = ordenes.argumentos_subtitulo(
        "/pelis/peli.mkv", indice=2, sub_charenc=None,
        salida="/cache/x.vtt")
    assert argumentos == [
        "-hide_banner", "-loglevel", "error", "-nostdin",
        "-i", "/pelis/peli.mkv",
        "-map", "0:2",
        "-f", "webvtt", "/cache/x.vtt",
    ]
