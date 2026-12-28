"""Pruebas del módulo ytspage."""

import asyncio

import pytest

from orxata.store import Store
from orxata.ytspage import (
    MAX_CONCURRENT,
    MISS_RETRY_S,
    YtsPageToImdb,
    is_yts_page,
    parse_page,
)


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


def _clock(start=1_000_000.0):
    """Reloj controlable: se avanza con `advance`."""
    state = {"now": start}

    def now():
        return state["now"]

    def advance(seconds):
        state["now"] += seconds

    return now, advance


def _page(*imdb_ids):
    links = "".join(
        f'<a href="https://www.imdb.com/title/{imdb_id}/">x</a>'
        for imdb_id in imdb_ids
    )
    return f"<html><body>{links}</body></html>".encode("utf-8")


PAGE_URL = "https://yts.pw/movies/peli-2000"


# --- URL y parseo ---------------------------------------------------------

def test_is_yts_page_acepta_paginas_de_pelicula():
    assert is_yts_page("https://yts.pw/movies/peli-2000") is True
    assert is_yts_page("https://www.yts.mx/movies/otra") is True
    assert is_yts_page("https://YTS.PW/movies/peli-2000") is True


def test_is_yts_page_rechaza_lo_que_no_es():
    assert is_yts_page("http://yts.pw/movies/peli-2000") is False  # sin TLS
    assert is_yts_page("https://otro.example/movies/peli-2000") is False
    assert is_yts_page("https://yts.pw/browse-movies") is False
    assert is_yts_page("https://yts.pw/") is False


def test_parse_page_un_solo_enlace():
    assert parse_page(_page("tt0058331")) == "tt0058331"


def test_parse_page_repite_el_mismo_enlace():
    assert parse_page(_page("tt0058331", "tt0058331")) == "tt0058331"


def test_parse_page_sin_enlace_o_varios_distintos():
    assert parse_page(_page()) is None
    assert parse_page(b"<html>sin enlaces</html>") is None
    assert parse_page(_page("tt0058331", "tt0068646")) is None


# --- caché ----------------------------------------------------------------

async def test_get_many_cachea_el_acierto(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page("tt0058331")

    ahora, advance = _clock()
    lookup = YtsPageToImdb(store, fetch, clock=ahora)
    assert await lookup.get_many([PAGE_URL]) == {PAGE_URL: "tt0058331"}
    assert urls == [PAGE_URL]
    assert store.kv_get(f"ytspage:{PAGE_URL}") == {"imdb": "tt0058331"}

    advance(MISS_RETRY_S - 1)
    assert await lookup.get_many([PAGE_URL]) == {PAGE_URL: "tt0058331"}
    assert len(urls) == 1


async def test_get_many_cachea_el_fallo_y_reintenta(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page()

    ahora, advance = _clock()
    lookup = YtsPageToImdb(store, fetch, clock=ahora)
    assert await lookup.get_many([PAGE_URL]) == {}
    assert store.kv_get(f"ytspage:{PAGE_URL}") == {"miss_at": int(ahora())}

    assert await lookup.get_many([PAGE_URL]) == {}
    assert len(urls) == 1
    advance(MISS_RETRY_S)
    assert await lookup.get_many([PAGE_URL]) == {}
    assert len(urls) == 2


async def test_get_many_fallo_de_red_no_cachea_ni_pierde_la_cache(store):
    otra = "https://yts.pw/movies/otra"
    store.kv_set(f"ytspage:{PAGE_URL}", {"imdb": "tt0058331"})

    async def fetch(url):
        raise RuntimeError("sin red")

    lookup = YtsPageToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many([PAGE_URL, otra]) == {PAGE_URL: "tt0058331"}
    assert store.kv_get(f"ytspage:{otra}") is None


async def test_get_many_mezcla_acierto_y_fallo(store):
    otra = "https://yts.pw/movies/otra"

    async def fetch(url):
        return _page("tt0058331") if url == PAGE_URL else _page()

    lookup = YtsPageToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many([PAGE_URL, otra]) == {PAGE_URL: "tt0058331"}
    assert store.kv_get(f"ytspage:{PAGE_URL}") == {"imdb": "tt0058331"}
    assert store.kv_get(f"ytspage:{otra}") == {"miss_at": 1000}


# --- una petición por URL y concurrencia ----------------------------------

async def test_get_many_ignora_las_urls_que_no_son_yts(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page("tt0058331")

    lookup = YtsPageToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many(["https://otro.example/movies/peli"]) == {}
    assert await lookup.get_many(["http://yts.pw/movies/peli"]) == {}
    assert await lookup.get_many([f"{PAGE_URL}/"]) == {f"{PAGE_URL}/": "tt0058331"}
    assert urls == [f"{PAGE_URL}/"]


async def test_get_many_duplicadas_una_sola_descarga(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page("tt0058331")

    lookup = YtsPageToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many([PAGE_URL, PAGE_URL]) == {PAGE_URL: "tt0058331"}
    assert urls == [PAGE_URL]


async def test_get_many_como_mucho_4_a_la_vez(store):
    activas = 0
    max_activas = 0

    async def fetch(url):
        nonlocal activas, max_activas
        activas += 1
        max_activas = max(max_activas, activas)
        try:
            await asyncio.sleep(0)
        finally:
            activas -= 1
        return _page("tt0058331")

    lookup = YtsPageToImdb(store, fetch, clock=lambda: 1000.0)
    urls = [f"https://yts.pw/movies/peli-{n}" for n in range(1, 7)]
    assert len(await lookup.get_many(urls)) == len(urls)

    assert MAX_CONCURRENT == 4
    assert max_activas == MAX_CONCURRENT
