"""Pruebas del módulo subs (sin red ni ffmpeg real)."""

from __future__ import annotations

import base64
import gzip
import io
import json
import os
import re
import subprocess
import zipfile
from pathlib import Path

import pytest

from orxata import subsync
from orxata.subs import (
    AD_PATTERNS,
    DEFAULT_BASE_URL,
    MAX_SUB_BYTES,
    MIN_SUB_BYTES,
    OPENSUBTITLES_URL,
    SUBDL_URL,
    SubsError,
    coverage,
    default_run,
    download_episode_spanish,
    download_spanish,
    extract_embedded,
    find_local_spanish,
    is_complete,
    parse_download,
    parse_movie,
    parse_search,
    parse_subdl_movie,
    parse_subdl_search,
    rank_opensubtitles,
    spanish_score,
    strip_ads,
    tokens,
    video_duration,
)

VIDEO_STEM = "Tony.2026.1080p.WEBRip.x265.10bit.AAC5.1-[YTS.GG - YTS.BZ]"


def _write(path: Path, size: int) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(b"x" * size)


# --- tokens ----------------------------------------------------------------


def test_tokens_parte_por_no_alfanumericos():
    assert tokens("Subs/Latin American.spa") == {
        "subs",
        "latin",
        "american",
        "spa",
    }


def test_tokens_vacio():
    assert tokens("") == set()
    assert tokens("... __ ...") == set()


# --- spanish_score ---------------------------------------------------------


@pytest.mark.parametrize(
    ("rel_path", "expected"),
    [
        ("Subs/European.spa.srt", (0, 0)),
        ("Subs/spa.srt", (1, 0)),
        ("Subs/SDH.spa.HI.srt", (1, 1)),
        ("Subs/Latin American.spa.srt", (2, 0)),
        ("Subs/2_Spanish.srt", (1, 0)),
        ("Subs/English.srt", None),
        ("Subs/Forced.spa.srt", None),
        (VIDEO_STEM + ".srt", None),
        (VIDEO_STEM + ".es.srt", (1, 0)),
    ],
)
def test_spanish_score_casos(rel_path, expected):
    assert spanish_score(rel_path, VIDEO_STEM) == expected


def test_spanish_score_no_cuenta_el_nombre_del_video():
    assert spanish_score("Subs/" + VIDEO_STEM + ".es.srt", VIDEO_STEM) == (1, 0)


# --- find_local_spanish ----------------------------------------------------


def test_find_local_prefiere_european(tmp_path):
    subs = tmp_path / "Subs"
    for name in (
        "English.srt",
        "Latin American.spa.srt",
        "European.spa.srt",
        "spa.srt",
        "Forced.spa.srt",
    ):
        _write(subs / name, 2048)

    got = find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv"))

    assert got == str(subs / "European.spa.srt")


def test_find_local_sin_european_elige_spa(tmp_path):
    subs = tmp_path / "Subs"
    for name in ("English.srt", "Latin American.spa.srt", "spa.srt", "Forced.spa.srt"):
        _write(subs / name, 2048)

    got = find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv"))

    assert got == str(subs / "spa.srt")


def test_find_local_ignora_ficheros_pequenos(tmp_path):
    subs = tmp_path / "Subs"
    _write(subs / "English.srt", 2048)
    _write(subs / "spa.srt", 100)

    assert find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv")) is None


def test_find_local_solo_ingles_devuelve_none(tmp_path):
    _write(tmp_path / "Subs" / "English.srt", 2048)
    _write(tmp_path / "Subs" / "French.srt", 4096)

    assert find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv")) is None


def test_find_local_carpeta_vacia(tmp_path):
    assert find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv")) is None


def test_find_local_ignora_enlace_roto(tmp_path):
    subs = tmp_path / "Subs"
    subs.mkdir()
    os.symlink(subs / "no-existe.srt", subs / "spa.srt")

    assert find_local_spanish(str(tmp_path), str(tmp_path / "movie.mkv")) is None


# --- find_local_spanish con episodio --------------------------------------


def test_find_local_con_episodio_elige_el_suyo(tmp_path):
    uno = tmp_path / "Subs" / "Serie - S01E01 - Uno" / "Spanish.srt"
    dos = tmp_path / "Subs" / "Serie - S01E02 - Dos" / "Spanish.srt"
    _write(uno, 2048)
    _write(dos, 2048)
    video = str(tmp_path / "Serie - S01E02 - Dos.mkv")

    assert find_local_spanish(str(tmp_path), video, (1, 2)) == str(dos)
    assert find_local_spanish(str(tmp_path), video, (1, 1)) == str(uno)


def test_find_local_con_episodio_sin_coincidencias(tmp_path):
    _write(tmp_path / "Subs" / "Serie - S01E01 - Uno" / "Spanish.srt", 2048)
    video = str(tmp_path / "Serie - S01E02 - Dos.mkv")

    assert find_local_spanish(str(tmp_path), video, (1, 2)) is None


# --- extract_embedded ------------------------------------------------------


class FakeRun:
    """run falso: responde a ffprobe y escribe el tmp de ffmpeg."""

    def __init__(self, probe):
        self.probe = probe
        self.calls: list[list[str]] = []

    def __call__(self, cmd):
        self.calls.append(cmd)
        if cmd[0] == "ffprobe":
            if isinstance(self.probe, BaseException):
                raise self.probe
            return self.probe
        if cmd[0] == "ffmpeg":
            Path(cmd[-1]).write_bytes(b"0" * 2048)
            return (0, b"")
        raise AssertionError(cmd)


def _probe(*streams) -> tuple[int, bytes]:
    return (0, json.dumps({"streams": list(streams)}).encode())


def test_extract_embedded_elige_spa_y_mapea(tmp_path):
    video = str(tmp_path / "movie.mkv")
    dest = str(tmp_path / "movie.es.srt")
    run = FakeRun(
        _probe(
            {
                "index": 0,
                "codec_name": "subrip",
                "tags": {"language": "eng"},
                "disposition": {"forced": 0},
            },
            {
                "index": 2,
                "codec_name": "subrip",
                "tags": {"language": "spa"},
                "disposition": {"forced": 0},
            },
        )
    )

    assert extract_embedded(video, dest, run) == dest
    assert Path(dest).exists()
    assert not Path(dest + ".part").exists()
    ffmpeg_calls = [c for c in run.calls if c[0] == "ffmpeg"]
    assert ffmpeg_calls == [
        [
            "ffmpeg",
            "-v",
            "error",
            "-y",
            "-i",
            video,
            "-map",
            "0:2",
            "-c:s",
            "srt",
            "-f",
            "srt",
            dest + ".part",
        ]
    ]


def test_extract_embedded_pgs_no_es_texto(tmp_path):
    run = FakeRun(
        _probe(
            {
                "index": 1,
                "codec_name": "hdmv_pgs_subtitle",
                "tags": {"language": "spa"},
                "disposition": {"forced": 0},
            }
        )
    )

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None
    assert [c for c in run.calls if c[0] == "ffmpeg"] == []


def test_extract_embedded_ignora_forzada(tmp_path):
    run = FakeRun(
        _probe(
            {
                "index": 1,
                "codec_name": "subrip",
                "tags": {"language": "spa"},
                "disposition": {"forced": 1},
            }
        )
    )

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None
    assert [c for c in run.calls if c[0] == "ffmpeg"] == []


def test_extract_embedded_sin_ffprobe(tmp_path):
    run = FakeRun(FileNotFoundError("ffprobe"))

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None


def test_extract_embedded_prefiere_castellano_sobre_latino(tmp_path):
    video = str(tmp_path / "v.mkv")
    dest = str(tmp_path / "d.srt")
    run = FakeRun(
        _probe(
            {
                "index": 5,
                "codec_name": "subrip",
                "tags": {"language": "und", "title": "Español (Latino)"},
                "disposition": {"forced": 0},
            },
            {
                "index": 7,
                "codec_name": "subrip",
                "tags": {"language": "und", "title": "Castellano"},
                "disposition": {"forced": 0},
            },
        )
    )

    assert extract_embedded(video, dest, run) == dest
    ffmpeg_calls = [c for c in run.calls if c[0] == "ffmpeg"]
    assert ffmpeg_calls[0][ffmpeg_calls[0].index("-map") + 1] == "0:7"


def test_extract_embedded_ffprobe_falla(tmp_path):
    run = FakeRun((1, b""))

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None
    assert [c for c in run.calls if c[0] == "ffmpeg"] == []


def test_extract_embedded_json_invalido(tmp_path):
    run = FakeRun((0, b"no soy json"))

    assert extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run) is None


def test_extract_embedded_ffprobe_agota_tiempo(tmp_path):
    run = FakeRun(subprocess.TimeoutExpired("ffprobe", 600))

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None


def test_extract_embedded_ffmpeg_agota_tiempo(tmp_path):
    class TimeoutRun(FakeRun):
        def __call__(self, cmd):
            if cmd[0] == "ffprobe":
                return super().__call__(cmd)
            raise subprocess.TimeoutExpired("ffmpeg", 600)

    run = TimeoutRun(
        _probe(
            {
                "index": 1,
                "codec_name": "subrip",
                "tags": {"language": "spa"},
                "disposition": {"forced": 0},
            }
        )
    )

    got = extract_embedded(str(tmp_path / "v.mkv"), str(tmp_path / "d.srt"), run)

    assert got is None
    assert not Path(str(tmp_path / "d.srt") + ".part").exists()


# --- default_run -----------------------------------------------------------


def test_default_run_binario_ausente_no_lanza():
    code, out = default_run(["orxata-binario-que-no-existe"])

    assert code != 0
    assert out == b""


# --- parsers yts -----------------------------------------------------------


SEARCH_HTML = """
<div class="media">
  <a href="/movie-imdb/tt99999999" itemprop="url">ficha</a>
  <h3 class="media-heading" itemprop="name">Kill Tony</h3>
  <span class="movinfo-section">
    2026 <small>year</small>
  </span>
</div>
<div class="media">
  <a href="/movie-imdb/tt11111111" itemprop="url">ficha</a>
  <h3 class="media-heading" itemprop="name">Tony</h3>
  <span class="movinfo-section">
    2026 <small>year</small>
  </span>
</div>
<div class="media">
  <a href="/movie-imdb/tt22222222" itemprop="url">ficha</a>
  <span class="movinfo-section">2024 <small>year</small></span>
</div>
"""


def test_parse_search():
    assert parse_search(SEARCH_HTML) == [
        ("/movie-imdb/tt99999999", "Kill Tony", 2026),
        ("/movie-imdb/tt11111111", "Tony", 2026),
    ]


def test_parse_search_sin_anio():
    html = (
        '<a href="/movie-imdb/tt12345678" itemprop="url">x</a>'
        '<h3 class="media-heading" itemprop="name">Algo</h3>'
    )

    assert parse_search(html) == [("/movie-imdb/tt12345678", "Algo", None)]


MOVIE_HTML = """
<table>
<tr data-id="1">
  <td><span class="label ">0</span></td>
  <td><span class="sub-lang">Arabic</span></td>
  <td><a href="/subtitles/tony-2026-arabic-1"><span class="text-muted">subtitle</span> Ara</a></td>
</tr>
<tr data-id="2">
  <td><span class="label ">0</span></td>
  <td><span class="sub-lang">Spanish</span></td>
  <td><a href="/subtitles/tony-2026-spanish-yify-0"><span class="text-muted">subtitle</span> YIFY</a></td>
</tr>
<tr data-id="3">
  <td><span class="label ">3</span></td>
  <td><span class="sub-lang"> Spanish </span></td>
  <td><a href="/subtitles/tony-2026-spanish-yify-3"><span class="text-muted">subtitle</span> YIFY HD</a></td>
</tr>
<tr data-id="4">
  <td><span class="label ">3</span></td>
  <td><span class="sub-lang">Spanish</span></td>
  <td><a href="/subtitles/tony-2026-spanish-yify-3"><span class="text-muted">subtitle</span> repetida</a></td>
</tr>
</table>
"""


def test_parse_movie_solo_espanol_y_sin_duplicados():
    assert parse_movie(MOVIE_HTML) == [
        (0, "/subtitles/tony-2026-spanish-yify-0", "YIFY"),
        (3, "/subtitles/tony-2026-spanish-yify-3", "YIFY HD"),
    ]


def test_parse_movie_rating_negativo():
    html = (
        '<tr data-id="9"><span class="sub-lang">Spanish</span>'
        '<span class="label ">-2</span>'
        '<a href="/subtitles/x"><span class="text-muted">subtitle</span> v</a></tr>'
    )

    assert parse_movie(html) == [(-2, "/subtitles/x", "v")]


def test_parse_download_decodifica_base64():
    url = "https://yts-subs.com/download/tony.zip"
    encoded = base64.b64encode(url.encode()).decode()
    html = (
        '<a href="#" class="btn-icon download-subtitle" '
        f'data-link="{encoded}">Descargar</a>'
    )

    assert parse_download(html) == url


def test_parse_download_sin_enlace():
    with pytest.raises(SubsError, match="No se encuentra el enlace"):
        parse_download("<a href='#'>nada</a>")


def test_parse_download_base64_invalido():
    html = '<a class="download-subtitle" data-link="abc">d</a>'

    with pytest.raises(SubsError, match="no es válido"):
        parse_download(html)


def test_parse_download_bytes_no_utf8():
    encoded = base64.b64encode(b"\xff\xfe\xfd").decode()
    html = f'<a class="download-subtitle" data-link="{encoded}">d</a>'

    with pytest.raises(SubsError, match="no es válido"):
        parse_download(html)


def test_parse_download_rechaza_otro_host():
    encoded = base64.b64encode(b"https://evil.example/tony.zip").decode()
    html = f'<a class="download-subtitle" data-link="{encoded}">d</a>'

    with pytest.raises(SubsError, match="no apunta"):
        parse_download(html)


def test_parse_download_acepta_subdominio():
    url = "https://subtitles.yts-subs.com/subtitles/tony-2026-spanish-yify-1.zip"
    encoded = base64.b64encode(url.encode()).decode()
    html = f'<a class="download-subtitle" data-link="{encoded}">d</a>'

    assert parse_download(html) == url


def test_parse_download_rechaza_host_que_solo_acaba_igual():
    encoded = base64.b64encode(b"https://evilyts-subs.com/tony.zip").decode()
    html = f'<a class="download-subtitle" data-link="{encoded}">d</a>'

    with pytest.raises(SubsError, match="no apunta"):
        parse_download(html)


def test_parse_download_rechaza_esquema():
    encoded = base64.b64encode(b"ftp://yts-subs.com/tony.zip").decode()
    html = f'<a class="download-subtitle" data-link="{encoded}">d</a>'

    with pytest.raises(SubsError, match="no apunta"):
        parse_download(html)


# --- parsers subdl ---------------------------------------------------------


SUBDL_SEARCH_HTML = (
    '<a href="/subtitle/sd100/tony-2010">'
    '<div><img alt="Tony" src="x"></div>'
    '<h3 class="break-words text-sm md:text-lg">Tony (2010)</h3>'
    "</a>"
    '<a href="/subtitle/sd111/tony">'
    '<div><img alt="Tony" src="x"></div>'
    '<h3 class="break-words text-sm md:text-lg">Tony (2026)</h3>'
    "</a>"
    '<a href="/subtitle/sd222/sin-anio">'
    '<h3 class="x">Otra cosa</h3>'
    "</a>"
)


def test_parse_subdl_search():
    assert parse_subdl_search(SUBDL_SEARCH_HTML) == [
        ("/subtitle/sd100/tony-2010", "Tony", 2010),
        ("/subtitle/sd111/tony", "Tony", 2026),
        ("/subtitle/sd222/sin-anio", "Otra cosa", None),
    ]


SUBDL_MOVIE_HTML = (
    '<li class="…" data-n-id="qE830CoKOS" data-hi data-downloads="1644" '
    'data-row data-id="3670548">'
    "<h4>Tony (2026) sdh</h4>"
    '<a data-subtitle-download href="https://dl.subdl.com/subtitle/sdh.zip" '
    'class="inline-flex">bajar</a>'
    "</li>"
    '<li class="…" data-n-id="x" data-downloads="900" data-row data-id="2">'
    "<h4>Tony (2026) normal</h4>"
    '<a data-subtitle-download href="https://dl.subdl.com/subtitle/normal.zip" '
    'class="inline-flex">bajar</a>'
    "</li>"
)


def test_parse_subdl_movie():
    assert parse_subdl_movie(SUBDL_MOVIE_HTML) == [
        (1644, True, "Tony (2026) sdh", "https://dl.subdl.com/subtitle/sdh.zip"),
        (900, False, "Tony (2026) normal", "https://dl.subdl.com/subtitle/normal.zip"),
    ]


def test_parse_subdl_movie_descargas_ausentes_o_no_numericas():
    html = (
        '<li data-row><h4>T</h4>'
        '<a data-subtitle-download href="https://dl.subdl.com/a.zip">x</a></li>'
        '<li data-row data-downloads="no-num"><h4>T</h4>'
        '<a data-subtitle-download href="https://dl.subdl.com/b.zip">x</a></li>'
    )

    assert parse_subdl_movie(html) == [
        (0, False, "T", "https://dl.subdl.com/a.zip"),
        (0, False, "T", "https://dl.subdl.com/b.zip"),
    ]


def test_parse_subdl_movie_ignora_enlaces_ajenos():
    html = (
        '<li data-row data-downloads="10"><h4>T</h4>'
        '<a data-subtitle-download href="https://evil.example/x.zip">x</a></li>'
        '<li data-row data-downloads="20"><h4>T</h4>'
        '<a data-subtitle-download href="http://dl.subdl.com/x.zip">x</a></li>'
    )

    assert parse_subdl_movie(html) == []


# --- rank_opensubtitles ----------------------------------------------------


def _os(**overrides) -> dict:
    item = {
        "SubFileName": "Tony 2026 1080p.srt",
        "MovieName": "Tony",
        "MovieYear": "2026",
        "SubLanguageID": "spa",
        "SubFormat": "srt",
        "SubSumCD": "1",
        "SubForeignPartsOnly": "0",
        "SubHearingImpaired": "0",
        "SubDownloadsCnt": "15796",
        "SubDownloadLink": "https://dl.opensubtitles.org/en/download/file.gz",
    }
    item.update(overrides)
    return item


def test_rank_opensubtitles_ignora_anio_sordos_y_multiples_cds():
    results = [
        _os(MovieYear="1999", SubDownloadsCnt="99999"),
        _os(SubSumCD="2", SubDownloadsCnt="99999"),
        _os(SubHearingImpaired="1", SubDownloadsCnt="20000"),
        _os(SubDownloadsCnt="900"),
    ]

    got = rank_opensubtitles(results, "Tony", 2026)

    assert [item["SubDownloadsCnt"] for item in got] == ["900", "20000"]


def test_rank_opensubtitles_prefiere_titulo_exacto():
    results = [
        _os(MovieName="Kill Tony", SubDownloadsCnt="99999"),
        _os(MovieName="Tony", SubDownloadsCnt="1"),
    ]

    got = rank_opensubtitles(results, "Tony", None)

    assert [item["MovieName"] for item in got] == ["Tony", "Kill Tony"]


def test_rank_opensubtitles_sin_validos():
    assert rank_opensubtitles([_os(SubFormat="sub")], "Tony", 2026) == []


def test_rank_opensubtitles_campos_ausentes_o_no_numericos_no_lanza():
    results = [
        {},
        {"SubFormat": "srt", "SubSumCD": "1", "SubForeignPartsOnly": "0",
         "MovieYear": "2026", "MovieName": "Tony", "SubDownloadsCnt": "x"},
    ]

    got = rank_opensubtitles(results, "Tony", 2026)

    assert [item["MovieName"] for item in got] == ["Tony"]


# --- download_spanish ------------------------------------------------------


def _zip_bytes(members: dict[str, bytes]) -> bytes:
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w") as archive:
        for name, payload in members.items():
            archive.writestr(name, payload)
    return buffer.getvalue()


def _download_html(zip_url: str) -> str:
    encoded = base64.b64encode(zip_url.encode()).decode()
    return (
        '<html><a class="btn-icon download-subtitle" '
        f'data-link="{encoded}">Descargar</a></html>'
    )


YTS_SEARCH_URL = f"{DEFAULT_BASE_URL}/search/Tony"
YTS_MOVIE_URL = f"{DEFAULT_BASE_URL}/movie-imdb/tt11111111"
YTS_DOWNLOAD_URL = f"{DEFAULT_BASE_URL}/subtitles/tony-2026-spanish-yify-3"
YTS_ZIP_URL = f"{DEFAULT_BASE_URL}/download/tony.zip"

OS_SPA_URL = f"{OPENSUBTITLES_URL}/search/query-tony/sublanguageid-spa"
OS_SPL_URL = f"{OPENSUBTITLES_URL}/search/query-tony/sublanguageid-spl"
OS_DOWNLOAD_URL = "https://dl.opensubtitles.org/en/download/file.gz"

SUBDL_SEARCH_URL = f"{SUBDL_URL}/search/Tony"
SUBDL_MOVIE_URL = f"{SUBDL_URL}/subtitle/sd111/tony/spanish"
SUBDL_ZIP_URL = "https://dl.subdl.com/subtitle/normal.zip"


class FakeFetch:
    def __init__(self, responses: dict[str, object]):
        self.responses = responses
        self.calls: list[str] = []

    async def __call__(self, url: str) -> bytes:
        self.calls.append(url)
        if url not in self.responses:
            raise AssertionError(f"URL no esperada: {url}")
        value = self.responses[url]
        if isinstance(value, BaseException):
            raise value
        return value  # type: ignore[return-value]


def _ok_yts_fetch(zip_data: bytes | None = None) -> FakeFetch:
    if zip_data is None:
        zip_data = _zip_bytes({"small.srt": b"a" * 100, "big.srt": b"b" * 5000})
    return FakeFetch(
        {
            YTS_SEARCH_URL: SEARCH_HTML.encode(),
            YTS_MOVIE_URL: MOVIE_HTML.encode(),
            YTS_DOWNLOAD_URL: _download_html("/download/tony.zip").encode(),
            YTS_ZIP_URL: zip_data,
        }
    )


async def test_download_spanish_yts_ok(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch()

    got = await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))

    assert got == (dest, "yts-subs.com")
    assert Path(dest).read_bytes() == b"b" * 5000
    assert not Path(dest + ".part").exists()
    assert fetch.calls == [YTS_SEARCH_URL, YTS_MOVIE_URL, YTS_DOWNLOAD_URL, YTS_ZIP_URL]


async def test_download_spanish_anio_sin_coincidencias(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch({YTS_SEARCH_URL: SEARCH_HTML.encode()})

    with pytest.raises(SubsError, match="no tiene"):
        await download_spanish("Tony", 1999, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_sin_filas_espanolas(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    movie = (
        '<tr data-id="1"><span class="sub-lang">English</span>'
        '<span class="label ">5</span>'
        '<a href="/subtitles/eng"><span class="text-muted">subtitle</span> v</a></tr>'
    )
    fetch = FakeFetch({YTS_SEARCH_URL: SEARCH_HTML.encode(), YTS_MOVIE_URL: movie.encode()})

    with pytest.raises(SubsError, match="No hay subtítulos en español"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_zip_sin_srt(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch(_zip_bytes({"notes.txt": b"c" * 5000}))

    with pytest.raises(SubsError, match="no trae ningún"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))

    assert not Path(dest + ".part").exists()


async def test_download_spanish_zip_solo_miembros_pequenos(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch(_zip_bytes({"small.srt": b"a" * 100}))

    with pytest.raises(SubsError, match="no trae ningún"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_zip_miembro_demasiado_grande(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch(_zip_bytes({"big.srt": b"b" * (MAX_SUB_BYTES + 1)}))

    with pytest.raises(SubsError, match="no trae ningún"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_zip_danado(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch(b"esto no es un zip")

    with pytest.raises(SubsError, match="zip dañado"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))

    assert not Path(dest + ".part").exists()


async def test_download_spanish_fetch_falla(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch({YTS_SEARCH_URL: RuntimeError("sin conexión")})

    with pytest.raises(SubsError, match="No se pudo consultar"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_year_none_admite_cualquiera(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")

    got = await download_spanish("Tony", None, dest, _ok_yts_fetch(), sources=("yts-subs",))

    assert got == (dest, "yts-subs.com")
    assert Path(dest).exists()


async def test_download_spanish_base64_invalido(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: SEARCH_HTML.encode(),
            YTS_MOVIE_URL: MOVIE_HTML.encode(),
            YTS_DOWNLOAD_URL: b'<a class="download-subtitle" data-link="abc">d</a>',
        }
    )

    with pytest.raises(SubsError, match="no es válido"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


async def test_download_spanish_enlace_otro_host(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    bad = base64.b64encode(b"https://evil.example/tony.zip").decode()
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: SEARCH_HTML.encode(),
            YTS_MOVIE_URL: MOVIE_HTML.encode(),
            YTS_DOWNLOAD_URL: f'<a class="download-subtitle" data-link="{bad}">d</a>'.encode(),
        }
    )

    with pytest.raises(SubsError, match="no apunta"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("yts-subs",))


# --- download_spanish: varias fuentes --------------------------------------


async def test_download_spanish_usa_opensubtitles(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    payload = b"s" * 2048
    results = [
        _os(MovieYear="1999", SubDownloadsCnt="99999"),
        _os(SubSumCD="2", SubDownloadsCnt="99999"),
        _os(SubHearingImpaired="1", SubDownloadsCnt="20000"),
        _os(SubDownloadsCnt="900"),
    ]
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: b"",
            OS_SPA_URL: json.dumps(results).encode(),
            OS_DOWNLOAD_URL: gzip.compress(payload),
        }
    )

    got = await download_spanish("Tony", 2026, dest, fetch)

    assert got == (dest, "opensubtitles.org")
    assert Path(dest).read_bytes() == payload
    assert not Path(dest + ".part").exists()
    assert fetch.calls == [YTS_SEARCH_URL, OS_SPA_URL, OS_DOWNLOAD_URL]


async def test_download_spanish_opensubtitles_usa_spl_si_spa_vacio(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    payload = b"l" * 2048
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: b"",
            OS_SPA_URL: b"[]",
            OS_SPL_URL: json.dumps([_os(SubLanguageID="spl")]).encode(),
            OS_DOWNLOAD_URL: gzip.compress(payload),
        }
    )

    got = await download_spanish("Tony", 2026, dest, fetch)

    assert got == (dest, "opensubtitles.org")
    assert Path(dest).read_bytes() == payload
    assert fetch.calls == [YTS_SEARCH_URL, OS_SPA_URL, OS_SPL_URL, OS_DOWNLOAD_URL]


async def test_download_spanish_opensubtitles_respuesta_no_valida(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch({OS_SPA_URL: b"no soy json"})

    with pytest.raises(SubsError, match="respuesta no válida"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("opensubtitles",))


async def test_download_spanish_opensubtitles_enlace_ajeno(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    results = [_os(SubDownloadLink="https://evil.example/file.gz")]
    fetch = FakeFetch({OS_SPA_URL: json.dumps(results).encode(), OS_SPL_URL: b"[]"})

    with pytest.raises(SubsError, match="no apunta a opensubtitles.org"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("opensubtitles",))


async def test_download_spanish_opensubtitles_gzip_danado(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps([_os()]).encode(),
            OS_SPL_URL: b"[]",
            OS_DOWNLOAD_URL: b"no es gzip",
        }
    )

    with pytest.raises(SubsError, match="fichero dañado"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("opensubtitles",))


async def test_download_spanish_opensubtitles_gzip_bomba(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    # 20 MB de ceros comprimidos: no debe descomprimirse entero.
    bomb = gzip.compress(b"\x00" * (20 * 1024 * 1024))
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps([_os()]).encode(),
            OS_SPL_URL: b"[]",
            OS_DOWNLOAD_URL: bomb,
        }
    )

    with pytest.raises(SubsError, match="fuera del rango"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("opensubtitles",))

    assert not Path(dest).exists()


async def test_download_spanish_opensubtitles_deflate_corrupto(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    corrupto = b"\x1f\x8b\x08\x00\x00\x00\x00\x00\x00\x03" + b"\xff" * 20
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps([_os()]).encode(),
            OS_SPL_URL: b"[]",
            OS_DOWNLOAD_URL: corrupto,
        }
    )

    with pytest.raises(SubsError, match="fichero dañado"):
        await download_spanish("Tony", 2026, dest, fetch, sources=("opensubtitles",))

    assert not Path(dest).exists()


async def test_download_spanish_usa_subdl(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: b"",
            OS_SPA_URL: b"[]",
            OS_SPL_URL: b"[]",
            SUBDL_SEARCH_URL: SUBDL_SEARCH_HTML.encode(),
            SUBDL_MOVIE_URL: SUBDL_MOVIE_HTML.encode(),
            SUBDL_ZIP_URL: _zip_bytes({"small.srt": b"a" * 100, "big.srt": b"b" * 5000}),
        }
    )

    got = await download_spanish("Tony", 2026, dest, fetch)

    assert got == (dest, "subdl.com")
    assert Path(dest).read_bytes() == b"b" * 5000
    assert fetch.calls == [
        YTS_SEARCH_URL,
        OS_SPA_URL,
        OS_SPL_URL,
        SUBDL_SEARCH_URL,
        SUBDL_MOVIE_URL,
        SUBDL_ZIP_URL,
    ]


async def test_download_spanish_todas_fallan(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            YTS_SEARCH_URL: b"",
            OS_SPA_URL: b"[]",
            OS_SPL_URL: b"[]",
            SUBDL_SEARCH_URL: b"",
        }
    )

    with pytest.raises(SubsError) as exc:
        await download_spanish("Tony", 2026, dest, fetch)

    message = str(exc.value)
    assert "yts-subs.com" in message
    assert "opensubtitles.org" in message
    assert "subdl.com" in message
    assert not Path(dest).exists()
    assert not Path(dest + ".part").exists()


async def test_download_spanish_solo_subdl_no_consulta_las_otras(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            SUBDL_SEARCH_URL: SUBDL_SEARCH_HTML.encode(),
            SUBDL_MOVIE_URL: SUBDL_MOVIE_HTML.encode(),
            SUBDL_ZIP_URL: _zip_bytes({"big.srt": b"b" * 5000}),
        }
    )

    got = await download_spanish("Tony", 2026, dest, fetch, sources=("subdl",))

    assert got == (dest, "subdl.com")


async def test_download_spanish_fuente_desconocida(tmp_path):
    with pytest.raises(ValueError):
        await download_spanish(
            "Tony", 2026, str(tmp_path / "x.srt"), FakeFetch({}), sources=("bogus",)
        )


# --- download_episode_spanish ----------------------------------------------


EP_SPA_URL = (
    f"{OPENSUBTITLES_URL}/search/episode-1/query-american%20hostage"
    "/season-1/sublanguageid-spa"
)
EP_SPL_URL = EP_SPA_URL.replace("sublanguageid-spa", "sublanguageid-spl")
EP2_SPA_URL = (
    f"{OPENSUBTITLES_URL}/search/episode-7/query-american%20hostage"
    "/season-2/sublanguageid-spa"
)


def _episode(**overrides) -> dict:
    item = {
        "MovieName": '"American Hostage" Episodio uno',
        "MovieYear": "2026",
        "SubLanguageID": "spa",
        "SubFormat": "srt",
        "SubSumCD": "1",
        "SubForeignPartsOnly": "0",
        "SubHearingImpaired": "0",
        "SubDownloadsCnt": "500",
        "SeriesSeason": "1",
        "SeriesEpisode": "1",
        "SubDownloadLink": OS_DOWNLOAD_URL,
    }
    item.update(overrides)
    return item


async def test_download_episode_spanish_ok(tmp_path):
    dest = str(tmp_path / "Serie - S01E01 - Uno.es.srt")
    payload = b"e" * 2048
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps([_episode()]).encode(),
            OS_DOWNLOAD_URL: gzip.compress(payload),
        }
    )

    got = await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert got == (dest, "opensubtitles.org")
    assert Path(dest).read_bytes() == payload
    assert not Path(dest + ".part").exists()
    assert fetch.calls == [EP_SPA_URL, OS_DOWNLOAD_URL]


async def test_download_episode_spanish_url_con_temporada_y_episodio(tmp_path):
    dest = str(tmp_path / "Serie - S02E07.es.srt")
    results = [_episode(SeriesSeason="2", SeriesEpisode="7")]
    fetch = FakeFetch(
        {
            EP2_SPA_URL: json.dumps(results).encode(),
            OS_DOWNLOAD_URL: gzip.compress(b"v" * 2048),
        }
    )

    got = await download_episode_spanish("American Hostage", 2, 7, dest, fetch)

    assert got == (dest, "opensubtitles.org")
    assert fetch.calls == [EP2_SPA_URL, OS_DOWNLOAD_URL]


async def test_download_episode_spanish_filtra_campos(tmp_path):
    dest = str(tmp_path / "Serie - S01E01 - Uno.es.srt")
    ajeno = "https://dl.opensubtitles.org/en/download/ajeno.gz"
    results = [
        _episode(SubFormat="sub", SubDownloadsCnt="99999", SubDownloadLink=ajeno),
        _episode(SubSumCD="2", SubDownloadsCnt="99999", SubDownloadLink=ajeno),
        _episode(SubForeignPartsOnly="1", SubDownloadsCnt="99999", SubDownloadLink=ajeno),
        _episode(SeriesSeason="2", SubDownloadsCnt="99999", SubDownloadLink=ajeno),
        _episode(SeriesEpisode="2", SubDownloadsCnt="99999", SubDownloadLink=ajeno),
        _episode(SubDownloadsCnt="1"),
    ]
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps(results).encode(),
            OS_DOWNLOAD_URL: gzip.compress(b"v" * 2048),
        }
    )

    got = await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert got == (dest, "opensubtitles.org")


async def test_download_episode_spanish_prefiere_el_nombre_de_la_serie(tmp_path):
    dest = str(tmp_path / "x.es.srt")
    results = [
        _episode(
            MovieName='"Otra Serie" Episodio uno',
            SubDownloadsCnt="99999",
            SubDownloadLink="https://dl.opensubtitles.org/en/download/otra.gz",
        ),
        _episode(MovieName='"American Hostage" Episodio uno', SubDownloadsCnt="1"),
    ]
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps(results).encode(),
            OS_DOWNLOAD_URL: gzip.compress(b"v" * 2048),
        }
    )

    got = await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert got == (dest, "opensubtitles.org")


async def test_download_episode_spanish_prefiere_sin_sordos(tmp_path):
    dest = str(tmp_path / "x.es.srt")
    results = [
        _episode(
            SubHearingImpaired="1",
            SubDownloadsCnt="99999",
            SubDownloadLink="https://dl.opensubtitles.org/en/download/sorda.gz",
        ),
        _episode(SubDownloadsCnt="1"),
    ]
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps(results).encode(),
            OS_DOWNLOAD_URL: gzip.compress(b"v" * 2048),
        }
    )

    got = await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert got == (dest, "opensubtitles.org")


async def test_download_episode_spanish_usa_spl_si_spa_no_vale(tmp_path):
    dest = str(tmp_path / "x.es.srt")
    payload = b"l" * 2048
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps([_episode(SeriesEpisode="2")]).encode(),
            EP_SPL_URL: json.dumps([_episode(SubLanguageID="spl")]).encode(),
            OS_DOWNLOAD_URL: gzip.compress(payload),
        }
    )

    got = await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert got == (dest, "opensubtitles.org")
    assert fetch.calls == [EP_SPA_URL, EP_SPL_URL, OS_DOWNLOAD_URL]


async def test_download_episode_spanish_sin_resultados(tmp_path):
    dest = str(tmp_path / "x.es.srt")
    fetch = FakeFetch({EP_SPA_URL: b"[]", EP_SPL_URL: b"[]"})

    with pytest.raises(SubsError, match="opensubtitles.org"):
        await download_episode_spanish("American Hostage", 1, 1, dest, fetch)

    assert not Path(dest).exists()
    assert fetch.calls == [EP_SPA_URL, EP_SPL_URL]


async def test_download_episode_spanish_enlace_ajeno(tmp_path):
    dest = str(tmp_path / "x.es.srt")
    results = [_episode(SubDownloadLink="https://evil.example/x.gz")]
    fetch = FakeFetch({EP_SPA_URL: json.dumps(results).encode(), EP_SPL_URL: b"[]"})

    with pytest.raises(SubsError, match="no apunta a opensubtitles.org"):
        await download_episode_spanish("American Hostage", 1, 1, dest, fetch)


# --- anuncios y cobertura -------------------------------------------------


def _ts(seconds: float) -> str:
    millis = int(round(seconds * 1000))
    hours, rest = divmod(millis, 3_600_000)
    minutes, rest = divmod(rest, 60_000)
    secs, millis = divmod(rest, 1000)
    return f"{hours:02d}:{minutes:02d}:{secs:02d},{millis:03d}"


def _srt(cues) -> bytes:
    blocks = [
        f"{index}\r\n{_ts(start)} --> {_ts(end)}\r\n{text}"
        for index, (start, end, text) in enumerate(cues, 1)
    ]
    return ("\r\n\r\n".join(blocks) + "\r\n").encode("utf-8")


def test_ad_patterns_son_siete_y_sin_mayusculas():
    assert len(AD_PATTERNS) == 7
    assert all(pattern.flags & re.IGNORECASE for pattern in AD_PATTERNS)


def test_strip_ads_quita_las_dos_del_caso_real_y_renumera(tmp_path):
    path = tmp_path / "peli.srt"
    path.write_bytes(
        _srt(
            [
                (0.5, 5.0, "Por favor califica este subtitulo en %url% para mejorar."),
                (10.0, 12.0, "Diálogo uno"),
                (20.0, 22.0, "Diálogo dos"),
                (515.0, 518.0, "Advertise your product at www.opensubtitles.org"),
            ]
        )
    )

    assert strip_ads(str(path)) == 2

    raw = path.read_bytes()
    assert b"califica" not in raw
    assert b"Advertise" not in raw
    assert raw.startswith(b"1\r\n")
    assert b"\r\n2\r\n" in raw
    assert not raw.startswith(b"\xef\xbb\xbf")
    cues = subsync.parse_srt(raw)
    assert [text for _start, _end, text in cues] == ["Diálogo uno", "Diálogo dos"]


def test_strip_ads_sin_anuncios_no_reescribe(tmp_path):
    path = tmp_path / "peli.srt"
    original = b"7\r\n00:00:01,000 --> 00:00:02,000\r\nHola\r\n"
    path.write_bytes(original)
    before = path.stat().st_mtime_ns

    assert strip_ads(str(path)) == 0
    assert path.read_bytes() == original
    assert path.stat().st_mtime_ns == before


def test_strip_ads_si_quitarlas_lo_deja_vacio_no_toca(tmp_path):
    path = tmp_path / "peli.srt"
    original = (
        "5\n00:00:00,000 --> 00:00:02,000\nRate this subtitle\n\n"
        "6\n00:00:03,000 --> 00:00:04,000\n%url%\n"
    ).encode("utf-8")
    path.write_bytes(original)

    assert strip_ads(str(path)) == 0
    assert path.read_bytes() == original


def test_coverage_recorta_y_cubre_cero_sin_entradas(tmp_path):
    path = tmp_path / "peli.srt"
    path.write_bytes(_srt([(0.0, 10.0, "a"), (100.0, 3000.0, "b")]))
    assert coverage(str(path), 2803) == 1.0

    path.write_bytes(b"")
    assert coverage(str(path), 2803) == 0.0
    assert coverage(str(path), 0) == 0.0


def test_strip_ads_quita_el_anuncio_cp1252_del_latino(tmp_path):
    path = tmp_path / "e07.srt"
    path.write_bytes(
        "1\r\n00:00:01,000 --> 00:00:02,000\r\nDiles que ya bajo.\r\n\r\n"
        "2\r\n00:00:01,305 --> 00:01:01,361\r\nDale play. Los subtítulos aparecen.\r\n"
        "Más de 200 idiomas. Una app:  tryray.app\r\n".encode("cp1252")
    )

    assert strip_ads(str(path)) == 1
    cues = subsync.parse_srt(path.read_bytes())
    assert [text for _start, _end, text in cues] == ["Diles que ya bajo."]


def test_coverage_cuenta_el_fin_mas_tardio_con_entradas_desordenadas(tmp_path):
    path = tmp_path / "e07.srt"
    path.write_bytes(
        _srt([(0.0, 2.0, "a"), (2727.1, 2728.4, "Diles que ya bajo."), (0.01, 0.02, "b")])
    )
    assert coverage(str(path), 2803) == pytest.approx(2728.4 / 2803)
    assert is_complete(str(path), 2803, 0.8) is True


def test_coverage_y_completo_en_el_caso_real(tmp_path):
    path = tmp_path / "peli.srt"
    path.write_bytes(_srt([(0.0, 1.0, "Hola"), (500.0, 518.0, "Final")]))
    duration = 46 * 60 + 43

    assert coverage(str(path), duration) == pytest.approx(518 / 2803)
    assert is_complete(str(path), duration, 0.8) is False

    path.write_bytes(_srt([(0.0, 2640.0, "Casi todo")]))
    assert is_complete(str(path), duration, 0.8) is True
    assert is_complete(str(path), None, 0.8) is True


def test_video_duration_con_ffprobe():
    seen = []

    def run(cmd):
        seen.append(cmd)
        return 0, b"1234.500000\n"

    assert video_duration("peli.mkv", run) == 1234.5
    assert "format=duration" in seen[0]


@pytest.mark.parametrize("run", [(lambda cmd: (1, b"")), (lambda cmd: (0, b"N/A"))])
def test_video_duration_sin_numero_devuelve_none(run):
    assert video_duration("peli.mkv", run) is None


def test_video_duration_sin_ffprobe_devuelve_none():
    def run(cmd):
        raise OSError("ffprobe no está")

    assert video_duration("peli.mkv", run) is None


# --- descarga con varios candidatos ---------------------------------------


DURATION = 46 * 60 + 43


def _payload(end: float, text: str = "x" * 2000) -> bytes:
    return _srt([(0.0, 1.0, "Hola"), (1.0, end, text)])


def _os_candidate(link: str, downloads: int) -> dict:
    return _os(SubDownloadLink=link, SubDownloadsCnt=str(downloads))


def _accept_full(path: str) -> bool:
    return is_complete(path, DURATION, 0.8)


TRUNC_URL = "https://dl.opensubtitles.org/en/download/trunc.gz"
FULL_URL = "https://dl.opensubtitles.org/en/download/full.gz"


async def test_opensubtitles_usa_el_segundo_si_el_primero_es_incompleto(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    truncated = _payload(518)
    full = _payload(DURATION)
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps(
                [_os_candidate(TRUNC_URL, 999), _os_candidate(FULL_URL, 1)]
            ).encode(),
            TRUNC_URL: gzip.compress(truncated),
            FULL_URL: gzip.compress(full),
        }
    )

    got = await download_spanish(
        "Tony",
        2026,
        dest,
        fetch,
        sources=("opensubtitles",),
        accept=_accept_full,
        duration=DURATION,
    )

    assert got == (dest, "opensubtitles.org")
    assert Path(dest).read_bytes() == full
    assert fetch.calls == [OS_SPA_URL, TRUNC_URL, FULL_URL]


async def test_todos_los_candidatos_incompletos_da_la_cobertura(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    segundo = "https://dl.opensubtitles.org/en/download/corto.gz"
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps(
                [_os_candidate(TRUNC_URL, 99), _os_candidate(segundo, 1)]
            ).encode(),
            OS_SPL_URL: b"[]",
            TRUNC_URL: gzip.compress(_payload(518)),
            segundo: gzip.compress(_payload(300)),
        }
    )

    with pytest.raises(SubsError, match="Solo hay subtítulos incompletos") as exc:
        await download_spanish(
            "Tony",
            2026,
            dest,
            fetch,
            sources=("opensubtitles",),
            accept=_accept_full,
            duration=DURATION,
        )

    assert "cubre 9 de 47 min" in str(exc.value)
    assert not Path(dest).exists()


async def test_opensubtitles_salta_un_candidato_danado(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    broken = "https://dl.opensubtitles.org/en/download/roto.gz"
    full = _payload(DURATION)
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps(
                [_os_candidate(broken, 99), _os_candidate(FULL_URL, 1)]
            ).encode(),
            broken: b"esto no es gzip",
            FULL_URL: gzip.compress(full),
        }
    )

    got = await download_spanish(
        "Tony", 2026, dest, fetch, sources=("opensubtitles",),
        accept=_accept_full, duration=DURATION,
    )

    assert got == (dest, "opensubtitles.org")
    assert Path(dest).read_bytes() == full


async def test_rechazado_y_luego_danado_no_deja_dest(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    broken = "https://dl.opensubtitles.org/en/download/roto.gz"
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps(
                [_os_candidate(TRUNC_URL, 99), _os_candidate(broken, 1)]
            ).encode(),
            OS_SPL_URL: b"[]",
            TRUNC_URL: gzip.compress(_payload(518)),
            broken: b"esto no es gzip",
        }
    )

    with pytest.raises(SubsError, match="cubre 9 de 47 min"):
        await download_spanish(
            "Tony", 2026, dest, fetch, sources=("opensubtitles",),
            accept=_accept_full, duration=DURATION,
        )

    assert not Path(dest).exists()


async def test_yts_incompleto_no_deja_dest(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = _ok_yts_fetch(_zip_bytes({"big.srt": _payload(518)}))

    with pytest.raises(SubsError, match="incompleto"):
        await download_spanish(
            "Tony",
            2026,
            dest,
            fetch,
            sources=("yts-subs",),
            accept=_accept_full,
            duration=DURATION,
        )

    assert not Path(dest).exists()


async def test_subdl_incompleto_no_deja_dest(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    fetch = FakeFetch(
        {
            SUBDL_SEARCH_URL: SUBDL_SEARCH_HTML.encode(),
            SUBDL_MOVIE_URL: SUBDL_MOVIE_HTML.encode(),
            SUBDL_ZIP_URL: _zip_bytes({"big.srt": _payload(518)}),
        }
    )

    with pytest.raises(SubsError, match="incompleto"):
        await download_spanish(
            "Tony",
            2026,
            dest,
            fetch,
            sources=("subdl",),
            accept=_accept_full,
            duration=DURATION,
        )

    assert not Path(dest).exists()


async def test_como_mucho_prueba_max_candidates_descargas(tmp_path):
    dest = str(tmp_path / "Tony.es.srt")
    links = [f"https://dl.opensubtitles.org/en/download/{n}.gz" for n in range(4)]
    fetch = FakeFetch(
        {
            OS_SPA_URL: json.dumps(
                [_os_candidate(link, 10 - n) for n, link in enumerate(links)]
            ).encode(),
            links[0]: gzip.compress(_payload(518, "a" * 2000)),
            links[1]: gzip.compress(_payload(518, "b" * 2000)),
        }
    )

    with pytest.raises(SubsError, match="incompletos"):
        await download_spanish(
            "Tony",
            2026,
            dest,
            fetch,
            sources=("opensubtitles",),
            accept=lambda path: False,
            max_candidates=2,
            duration=DURATION,
        )

    assert [url for url in fetch.calls if url in links] == links[:2]
    assert not Path(dest).exists()


async def test_episodio_todos_incompletos_da_la_cobertura(tmp_path):
    dest = str(tmp_path / "Serie - S01E01.es.srt")
    fetch = FakeFetch(
        {
            EP_SPA_URL: json.dumps(
                [_episode(SubDownloadLink=TRUNC_URL)]
            ).encode(),
            EP_SPL_URL: b"[]",
            TRUNC_URL: gzip.compress(_payload(518)),
        }
    )

    with pytest.raises(SubsError, match="cubre 9 de 47 min"):
        await download_episode_spanish(
            "American Hostage",
            1,
            1,
            dest,
            fetch,
            accept=_accept_full,
            duration=DURATION,
        )

    assert not Path(dest).exists()
