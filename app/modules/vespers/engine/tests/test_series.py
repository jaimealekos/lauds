"""Pruebas del módulo series (sin red ni disco real de la biblioteca)."""

from __future__ import annotations

import re
from dataclasses import FrozenInstanceError
from pathlib import Path

import pytest

from orxata.movie import MovieError
from orxata.series import (
    EPISODE_RE,
    MAX_SEASON,
    Episode,
    episode_of,
    find_episodes,
    looks_like_series,
    season_folder,
    show_folder,
    show_title,
)


def _touch(path: Path, size: int = 1024) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"x" * size)
    return path


# --- EPISODE_RE y episode_of ------------------------------------------------


def test_episode_re_es_una_expresion_compilada_sin_mayusculas():
    assert isinstance(EPISODE_RE, re.Pattern)
    assert EPISODE_RE.flags & re.IGNORECASE
    assert EPISODE_RE.search("S01E05") is not None


@pytest.mark.parametrize(
    ("name", "expected"),
    [
        ("American Hostage - S01E05 - Un día", (1, 5)),
        ("american.hostage.s1e5.1080p", (1, 5)),
        ("Serie 1x05", None),
        ("Serie S2025 1080p", None),
        ("Serie S51E01 1080p", None),
        ("Serie S00E05", None),
        ("Serie S01E00", None),
        ("Tony 2026 1080p", None),
        ("Serie S01E05 y S02E07", (2, 7)),
    ],
)
def test_episode_of_casos(name, expected):
    assert episode_of(name) == expected


def test_episode_of_temporada_en_el_limite():
    assert episode_of("Serie S50E01") == (50, 1)
    assert MAX_SEASON == 50
    assert episode_of("Serie S51E01") is None


def test_episode_of_no_empareja_pegado_a_letras_o_numeros():
    assert episode_of("CasaS01E05") is None
    assert episode_of("9S01E05") is None
    assert episode_of("Serie S01E1234") is None


# --- Episode ---------------------------------------------------------------


def test_episode_code():
    assert Episode("uno.mkv", 1, 5).code == "S01E05"
    assert Episode("dos.mkv", 12, 100).code == "S12E100"


def test_episode_es_inmutable():
    episode = Episode("uno.mkv", 1, 5)

    with pytest.raises(FrozenInstanceError):
        episode.season = 2


# --- find_episodes ---------------------------------------------------------


def test_find_episodes_temporada_en_una_carpeta(tmp_path):
    root = tmp_path / "American Hostage (2026) S01 (1080p WEB-DL)"
    _touch(root / "American Hostage - S01E02 - Dos.mkv")
    _touch(root / "American Hostage - S01E01 - Uno.mkv")
    _touch(root / "American Hostage - S01E01 - Uno.sample.mkv")
    _touch(root / "American Hostage - S01E03 - Tres.es.srt")
    _touch(root / "notas.txt")

    got = find_episodes(str(root))

    assert got == [
        Episode(str(root / "American Hostage - S01E01 - Uno.mkv"), 1, 1),
        Episode(str(root / "American Hostage - S01E02 - Dos.mkv"), 1, 2),
    ]


def test_find_episodes_subcarpetas_por_temporada(tmp_path):
    show = tmp_path / "Serie"
    _touch(show / "Season 01" / "Serie - S01E01.mkv")
    _touch(show / "Season 02" / "Serie - S02E02.mkv")
    _touch(show / "Season 02" / "Serie - S02E01.mkv")

    got = find_episodes(str(show))

    assert [episode.code for episode in got] == ["S01E01", "S02E01", "S02E02"]


def test_find_episodes_temporadas_juntas_ordenadas(tmp_path):
    _touch(tmp_path / "Serie S02E01 1080p.mkv")
    _touch(tmp_path / "Serie S01E10 1080p.mkv")
    _touch(tmp_path / "Serie S01E02 1080p.mkv")

    got = find_episodes(str(tmp_path))

    assert [(episode.season, episode.episode) for episode in got] == [
        (1, 2),
        (1, 10),
        (2, 1),
    ]


def test_find_episodes_duplicado(tmp_path):
    uno = _touch(tmp_path / "Serie - S01E05 - uno.mkv")
    dos = _touch(tmp_path / "Serie - S01E05 - dos.mkv")

    with pytest.raises(MovieError) as exc:
        find_episodes(str(tmp_path))

    message = str(exc.value)
    assert message.startswith("Hay dos vídeos del episodio S01E05: ")
    assert str(uno) in message
    assert str(dos) in message


def test_find_episodes_pelicula_devuelve_vacio(tmp_path):
    _touch(tmp_path / "Tony.2026.1080p.WEBRip.x265.mkv")
    _touch(tmp_path / "Subs" / "Tony.es.srt")

    assert find_episodes(str(tmp_path)) == []


def test_find_episodes_fichero_suelto(tmp_path):
    video = _touch(tmp_path / "Serie - S01E05 - Uno.mkv")

    assert find_episodes(str(video)) == [Episode(str(video), 1, 5)]


def test_find_episodes_fichero_suelto_pelicula(tmp_path):
    video = _touch(tmp_path / "Tony.2026.1080p.mkv")

    assert find_episodes(str(video)) == []


def test_find_episodes_fichero_que_no_es_video(tmp_path):
    assert find_episodes(str(_touch(tmp_path / "notas.txt"))) == []


# --- show_title ------------------------------------------------------------


@pytest.mark.parametrize(
    ("name", "expected"),
    [
        (
            "American Hostage (2026) S01 (1080p WEB-DL x265)",
            ("American Hostage", 2026),
        ),
        ("American.Hostage.2026.S01.1080p.WEB", ("American Hostage", 2026)),
        ("American Hostage (2026) S01E01 1080p", ("American Hostage", 2026)),
        ("Serie.S02.1080p", ("Serie", None)),
        ("Serie Season 3", ("Serie", None)),
        ("Serie Temporada 1", ("Serie", None)),
        ("Serie Complete 1080p", ("Serie", None)),
        ("Serie (2020)", ("Serie", 2020)),
        ("Serie.S01E05.1080p.mkv", ("Serie", None)),
        ("Serie (2020) - S01E05 - Titulo", ("Serie", 2020)),
    ],
)
def test_show_title_casos(name, expected):
    assert show_title(name) == expected


# --- show_folder y season_folder -------------------------------------------


@pytest.mark.parametrize(
    ("title", "expected"),
    [
        ("American Hostage", "American Hostage"),
        ("Serie.mkv", "Serie"),
        ("Otra Serie", "Otra Serie"),
    ],
)
def test_show_folder_casos(title, expected):
    assert show_folder(title) == expected


def test_show_folder_no_lleva_el_ano_aunque_el_torrent_lo_traiga():
    title, year = show_title("American Hostage (2026) S01 (1080p WEB-DL)")
    assert year == 2026
    assert show_folder(title) == "American Hostage"


@pytest.mark.parametrize(
    ("title", "season", "expected"),
    [
        ("American Hostage", 1, "American Hostage S01"),
        ("American Hostage", 9, "American Hostage S09"),
        ("American Hostage", 12, "American Hostage S12"),
    ],
)
def test_season_folder_casos(title, season, expected):
    assert season_folder(title, season) == expected


# --- looks_like_series -----------------------------------------------------


@pytest.mark.parametrize(
    ("name", "expected"),
    [
        ("American Hostage (2026) S01 (1080p WEB-DL x265)", True),
        ("Serie - S01E05 - Un día 1080p", True),
        ("Serie.Season.3.1080p", True),
        ("Serie Temporada 1", True),
        ("Show S3", True),
        ("Tony.2026.1080p.WEBRip.x265.10bit.AAC5.1-[YTS.GG - YTS.BZ]", False),
        ("Kill Tony 2026", False),
    ],
)
def test_looks_like_series_casos(name, expected):
    assert looks_like_series(name) is expected
