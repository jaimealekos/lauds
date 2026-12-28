"""Pruebas del módulo imdb."""

import asyncio
import json

import pytest

from orxata.imdb import (
    CACHE_PREFIX,
    MAX_CONCURRENT,
    MISS_RETRY_S,
    ImdbLookup,
    parse_suggestion,
    poster_url,
)
from orxata.store import Store

# Respuesta real de la API de sugerencias de IMDb para tt10982034.
SUGGESTION = (
    b'{"d":[{"i":{"height":3000,"imageUrl":"https://m.media-amazon.com/images/M/'
    b'MV5BMjMxYWE5ZDQtNmY3Ni00NjgzLTk1ZTAtMzFkNzRhN2M3MmIyXkEyXkFqcGc@._V1_.jpg",'
    b'"width":2000},"id":"tt10982034","l":"Trying","q":"TV series","qid":"tvSeries",'
    b'"rank":1628,"s":"Rafe Spall, Esther Smith","tl":"2020 TV Series","y":2020}],'
    b'"q":"tt10982034","v":1}'
)

TT = "tt10982034"


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


def _lookup(store, fetch, clock=None):
    if clock is None:
        return ImdbLookup(store, fetch)
    return ImdbLookup(store, fetch, clock)


def test_parse_suggestion_real():
    info = parse_suggestion(SUGGESTION, TT)
    assert info["image"].endswith("._V1_UX300_.jpg")
    assert info["title"] == "Trying"
    assert info["year"] == 2020
    assert info["kind"] == "TV series"


def test_parse_suggestion_sin_entrada_o_sin_imagen():
    otro = json.dumps({"d": [{"id": "tt9999999", "l": "Otra",
                              "i": {"imageUrl": "https://x/a.jpg"}}]}).encode()
    assert parse_suggestion(otro, TT) is None
    sin_imagen = json.dumps({"d": [{"id": TT, "l": "Trying"}]}).encode()
    assert parse_suggestion(sin_imagen, TT) is None


def test_parse_suggestion_json_roto_o_sin_d():
    assert parse_suggestion(b"{", TT) is None
    assert parse_suggestion(b'"texto"', TT) is None
    assert parse_suggestion(b"{}", TT) is None


def test_poster_url_recorta_al_ancho():
    base = "https://m.media-amazon.com/images/M/abc._V1_.jpg"
    assert poster_url(base) == (
        "https://m.media-amazon.com/images/M/abc._V1_UX300_.jpg"
    )
    sin_marca = "https://x/poster.jpg"
    assert poster_url(sin_marca) == sin_marca


async def test_get_usa_cache(store):
    calls = []

    async def fetch(url):
        calls.append(url)
        return SUGGESTION

    lookup = _lookup(store, fetch)
    primero = await lookup.get(TT)
    assert primero["title"] == "Trying"
    assert await lookup.get(TT) == primero
    assert len(calls) == 1

    # Otro ImdbLookup sobre el mismo Store sale de la caché.
    otra = _lookup(store, fetch)
    assert await otra.get(TT) == primero
    assert len(calls) == 1


async def test_miss_no_reintenta_hasta_pasado_el_tiempo(store):
    calls = []
    ahora = [1000.0]

    async def fetch(url):
        calls.append(url)
        return b'{"d": []}'

    lookup = _lookup(store, fetch, clock=lambda: ahora[0])
    assert await lookup.get(TT) is None
    assert len(calls) == 1
    ahora[0] += MISS_RETRY_S - 1
    assert await lookup.get(TT) is None
    assert len(calls) == 1
    ahora[0] += 2
    assert await lookup.get(TT) is None
    assert len(calls) == 2


async def test_fetch_que_lanza_no_anota_y_reintenta(store):
    intentos = []

    async def fetch(url):
        intentos.append(url)
        raise RuntimeError("corte de red")

    lookup = _lookup(store, fetch)
    assert await lookup.get(TT) is None
    assert store.kv_get(CACHE_PREFIX + TT) is None
    assert await lookup.get(TT) is None
    assert len(intentos) == 2


async def test_get_many_limita_concurrencia_y_no_repite(store):
    activos = 0
    pico = 0
    calls = []

    async def fetch(url):
        nonlocal activos, pico
        activos += 1
        pico = max(pico, activos)
        calls.append(url)
        await asyncio.sleep(0.01)
        activos -= 1
        return b'{"d": []}'

    ids = [f"tt{i:07d}" for i in range(1, 10)] + ["tt0000001"]
    lookup = _lookup(store, fetch)
    assert await lookup.get_many(ids) == {}
    assert pico <= MAX_CONCURRENT
    assert len(calls) == 9


async def test_get_many_devuelve_solo_con_resultado(store):
    async def fetch(url):
        imdb_id = url.rsplit("/", 1)[-1].removesuffix(".json")
        if imdb_id == TT:
            return SUGGESTION
        return b'{"d": []}'

    lookup = _lookup(store, fetch)
    resultado = await lookup.get_many([TT, "tt9999999"])
    assert set(resultado) == {TT}
    assert resultado[TT]["title"] == "Trying"


async def test_get_id_invalido_no_llama_a_fetch(store):
    llamadas = []

    async def fetch(url):
        llamadas.append(url)
        return SUGGESTION

    lookup = _lookup(store, fetch)
    assert await lookup.get("abc") is None
    assert await lookup.get("tt123") is None
    assert llamadas == []
