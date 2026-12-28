"""Pruebas del módulo tmdb."""

import asyncio

import pytest

from orxata.store import Store
from orxata.tmdb import (
    MAX_CONCURRENT,
    MISS_RETRY_S,
    TmdbToImdb,
    page_url,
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


# --- URL y parseo ---------------------------------------------------------

def test_page_url():
    assert page_url("movie", 433) == "https://www.themoviedb.org/movie/433"
    assert page_url("tv", "1399") == "https://www.themoviedb.org/tv/1399"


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
    lookup = TmdbToImdb(store, fetch, clock=ahora)
    assert await lookup.get_many([("movie", 433)]) == {("movie", 433): "tt0058331"}
    assert urls == ["https://www.themoviedb.org/movie/433"]
    assert store.kv_get("tmdb:movie:433") == {"imdb": "tt0058331"}

    advance(MISS_RETRY_S - 1)
    assert await lookup.get_many([("movie", 433)]) == {("movie", 433): "tt0058331"}
    assert len(urls) == 1


async def test_get_many_cachea_el_fallo_y_reintenta(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page()

    ahora, advance = _clock()
    lookup = TmdbToImdb(store, fetch, clock=ahora)
    assert await lookup.get_many([("movie", 433)]) == {}
    assert store.kv_get("tmdb:movie:433") == {"miss_at": int(ahora())}

    assert await lookup.get_many([("movie", 433)]) == {}
    assert len(urls) == 1
    advance(MISS_RETRY_S)
    assert await lookup.get_many([("movie", 433)]) == {}
    assert len(urls) == 2


async def test_get_many_fallo_de_red_no_cachea_ni_pierde_la_cache(store):
    store.kv_set("tmdb:movie:433", {"imdb": "tt0058331"})

    async def fetch(url):
        raise RuntimeError("sin red")

    lookup = TmdbToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many([("movie", 433), ("movie", 575)]) == {
        ("movie", 433): "tt0058331"
    }
    assert store.kv_get("tmdb:movie:575") is None


async def test_get_many_mezcla_acierto_y_fallo(store):
    async def fetch(url):
        return _page("tt0058331") if url.endswith("/433") else _page()

    lookup = TmdbToImdb(store, fetch, clock=lambda: 1000.0)
    assert await lookup.get_many([("movie", 433), ("movie", 575)]) == {
        ("movie", 433): "tt0058331"
    }
    assert store.kv_get("tmdb:movie:433") == {"imdb": "tt0058331"}
    assert store.kv_get("tmdb:movie:575") == {"miss_at": 1000}


# --- una petición por id y concurrencia -----------------------------------

async def test_get_many_una_peticion_por_id(store):
    urls = []

    async def fetch(url):
        urls.append(url)
        return _page("tt0058331")

    lookup = TmdbToImdb(store, fetch, clock=lambda: 1000.0)
    await lookup.get_many([("movie", 433), ("tv", 1399)])
    assert set(urls) == {
        "https://www.themoviedb.org/movie/433",
        "https://www.themoviedb.org/tv/1399",
    }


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

    lookup = TmdbToImdb(store, fetch, clock=lambda: 1000.0)
    await lookup.get_many([("movie", tmdb_id) for tmdb_id in range(1, 7)])

    assert MAX_CONCURRENT == 4
    assert max_activas == MAX_CONCURRENT
