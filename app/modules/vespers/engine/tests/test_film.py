"""Pruebas del módulo film."""

import asyncio
import copy
import json

import pytest

from orxata.film import (
    CACHE_PREFIX,
    CARD_TTL_S,
    GRAPHQL_HEADERS,
    GRAPHQL_URL,
    MISS_RETRY_S,
    QUERY,
    FilmLookup,
    FilmNotFound,
    FilmUnavailable,
    image_url,
    parse_card,
)
from orxata.store import Store

TT = "tt0111161"

# Respuesta GraphQL con la forma real de IMDb para Cadena perpetua.
CARD_RESPONSE = {
    "data": {
        "title": {
            "titleText": {"text": "Cadena perpetua"},
            "originalTitleText": {"text": "The Shawshank Redemption"},
            "releaseYear": {"year": 1994},
            "plot": {"plotText": {"plainText": "Andy Dufresne es encarcelado…"}},
            "ratingsSummary": {"aggregateRating": 9.3, "voteCount": 3250750},
            "metacritic": {"metascore": {"score": 82}},
            "runtime": {"seconds": 8520},
            "certificate": {"rating": "13"},
            "countriesOfOrigin": {"countries": [{"text": "Estados Unidos"}]},
            "titleGenres": {"genres": [{"genre": {"text": "Drama"}}]},
            "primaryImage": {
                "url": "https://m.media-amazon.com/images/M/poster@._V1_.jpg"
            },
            "directors": {
                "edges": [
                    {"node": {"name": {"nameText": {"text": "Frank Darabont"}}}}
                ]
            },
            "writers": {
                "edges": [
                    {"node": {"name": {"nameText": {"text": "Stephen King"}}}},
                    {"node": {"name": {"nameText": {"text": "Frank Darabont"}}}},
                    {"node": {"name": {"nameText": {"text": "Frank Darabont"}}}},
                ]
            },
            "cast": {
                "edges": [
                    {
                        "node": {
                            "name": {
                                "nameText": {"text": "Tim Robbins"},
                                "primaryImage": {
                                    "url": (
                                        "https://m.media-amazon.com/images/M/"
                                        "tim@._V1_.jpg"
                                    )
                                },
                            },
                            "characters": [{"name": "Andy Dufresne"}],
                        }
                    }
                ]
            },
        }
    }
}

EXPECTED = {
    "imdb": "tt0111161",
    "url": "https://www.imdb.com/title/tt0111161/",
    "title": "Cadena perpetua",
    "original_title": "The Shawshank Redemption",
    "year": 1994,
    "certificate": "13",
    "runtime_min": 142,
    "countries": ["Estados Unidos"],
    "genres": ["Drama"],
    "rating": 9.3,
    "votes": 3250750,
    "metascore": 82,
    "plot": "Andy Dufresne es encarcelado…",
    "poster": (
        "https://m.media-amazon.com/images/M/poster@._V1_QL75_UX600_.jpg"
    ),
    "directors": ["Frank Darabont"],
    "writers": ["Stephen King", "Frank Darabont"],
    "cast": [
        {
            "name": "Tim Robbins",
            "character": "Andy Dufresne",
            "photo": (
                "https://m.media-amazon.com/images/M/tim@._V1_QL75_UX128_.jpg"
            ),
        }
    ],
}


def _body(payload: dict) -> bytes:
    return json.dumps(payload).encode("utf-8")


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


class Recorder:
    """`post` falso que guarda las llamadas y devuelve un cuerpo dado."""

    def __init__(self, body: bytes, delay: float = 0.0):
        self.body = body
        self.delay = delay
        self.calls: list[tuple[str, dict, dict]] = []

    async def __call__(self, url: str, payload: dict, headers: dict) -> bytes:
        self.calls.append((url, payload, headers))
        if self.delay:
            await asyncio.sleep(self.delay)
        return self.body


# --- image_url ------------------------------------------------------------

def test_image_url_recorta_al_ancho():
    base = "https://m.media-amazon.com/images/M/p@._V1_.jpg"
    assert image_url(base, 600) == (
        "https://m.media-amazon.com/images/M/p@._V1_QL75_UX600_.jpg"
    )
    assert image_url(base, 128) == (
        "https://m.media-amazon.com/images/M/p@._V1_QL75_UX128_.jpg"
    )


def test_image_url_sin_marca_y_no_validas():
    sin_marca = "https://m.media-amazon.com/images/M/p.jpg"
    assert image_url(sin_marca, 600) == sin_marca
    assert image_url("", 600) is None
    assert image_url("http://x/p.jpg", 600) is None
    assert image_url(None, 600) is None
    assert image_url(123, 600) is None


# --- parse_card -----------------------------------------------------------

def test_parse_card_completa():
    card = parse_card(_body(CARD_RESPONSE), TT)
    assert card == EXPECTED
    # Los guionistas repetidos salen una sola vez.
    assert card["writers"] == ["Stephen King", "Frank Darabont"]


def test_parse_card_original_igual_votos_cero_sin_metacritic():
    payload = copy.deepcopy(CARD_RESPONSE)
    title = payload["data"]["title"]
    title["originalTitleText"] = {"text": "Cadena perpetua"}
    title["ratingsSummary"]["voteCount"] = 0
    del title["metacritic"]
    card = parse_card(_body(payload), TT)
    assert card["original_title"] is None
    assert card["votes"] is None
    assert card["metascore"] is None
    assert card["title"] == "Cadena perpetua"


def test_parse_card_title_sin_ficha():
    payload = {"data": {"title": {"titleText": None}}}
    with pytest.raises(FilmNotFound) as exc:
        parse_card(_body(payload), TT)
    assert TT in str(exc.value)


def test_parse_card_json_roto():
    with pytest.raises(FilmUnavailable):
        parse_card(b"{", TT)
    with pytest.raises(FilmUnavailable):
        parse_card(b"null", TT)


def test_parse_card_errors_sin_data():
    with pytest.raises(FilmUnavailable):
        parse_card(_body({"errors": [{"message": "boom"}]}), TT)


def test_parse_card_errors_con_title_nulo():
    payload = {"data": {"title": None}, "errors": [{"message": "boom"}]}
    with pytest.raises(FilmUnavailable):
        parse_card(_body(payload), TT)


def test_parse_card_nan_es_unavailable():
    raw = (
        b'{"data": {"title": {"titleText": {"text": "P"}, '
        b'"ratingsSummary": {"aggregateRating": NaN}}}}'
    )
    with pytest.raises(FilmUnavailable):
        parse_card(raw, TT)
    with pytest.raises(FilmUnavailable):
        parse_card(b'{"data": {"title": {"titleText": {"text": "P"}}, "x": Infinity}}', TT)


def test_parse_card_tipos_raros():
    payload = {
        "data": {
            "title": {
                "titleText": {"text": "Película"},
                "runtime": "x",
                "cast": {"edges": None},
                "ratingsSummary": {"aggregateRating": "mala", "voteCount": None},
                "countriesOfOrigin": {"countries": "España"},
                "titleGenres": {"genres": [{"genre": {"text": 5}}]},
            }
        }
    }
    card = parse_card(_body(payload), TT)
    assert card["runtime_min"] is None
    assert card["cast"] == []
    assert card["rating"] is None
    assert card["votes"] is None
    assert card["countries"] == []
    assert card["genres"] == []


def test_parse_card_salta_actor_sin_nombre():
    payload = {
        "data": {
            "title": {
                "titleText": {"text": "P"},
                "cast": {
                    "edges": [
                        {"node": {"name": {"nameText": {}}}},
                        {
                            "node": {
                                "name": {"nameText": {"text": "Con nombre"}},
                                "characters": [{"name": "Papel"}],
                            }
                        },
                    ]
                },
            }
        }
    }
    card = parse_card(_body(payload), TT)
    assert card["cast"] == [
        {"name": "Con nombre", "character": "Papel", "photo": None}
    ]


# --- FilmLookup.get -------------------------------------------------------

async def test_get_codigo_invalido_no_llama_a_post(store):
    post = Recorder(_body(CARD_RESPONSE))
    lookup = FilmLookup(store, post)
    with pytest.raises(ValueError):
        await lookup.get("abc")
    with pytest.raises(ValueError):
        await lookup.get("tt123")
    assert post.calls == []


async def test_get_usa_cache_y_renueva_pasado_el_ttl(store):
    now = [1000.0]
    post = Recorder(_body(CARD_RESPONSE))
    lookup = FilmLookup(store, post, clock=lambda: now[0])

    assert await lookup.get(TT) == EXPECTED
    assert await lookup.get(TT) == EXPECTED
    assert len(post.calls) == 1

    # Otro FilmLookup sobre el mismo Store sale de la caché.
    otra = FilmLookup(store, post, clock=lambda: now[0])
    assert await otra.get(TT) == EXPECTED
    assert len(post.calls) == 1

    now[0] += CARD_TTL_S + 1
    assert await lookup.get(TT) == EXPECTED
    assert len(post.calls) == 2


async def test_get_inexistente_no_reintenta_hasta_pasado_el_tiempo(store):
    now = [1000.0]
    post = Recorder(_body({"data": {"title": {"titleText": None}}}))
    lookup = FilmLookup(store, post, clock=lambda: now[0])

    with pytest.raises(FilmNotFound):
        await lookup.get(TT)
    assert len(post.calls) == 1

    with pytest.raises(FilmNotFound):
        await lookup.get(TT)
    assert len(post.calls) == 1

    now[0] += MISS_RETRY_S + 1
    with pytest.raises(FilmNotFound):
        await lookup.get(TT)
    assert len(post.calls) == 2


async def test_get_post_que_lanza_sin_cache(store):
    async def post(url, payload, headers):
        raise RuntimeError("sin red")

    lookup = FilmLookup(store, post)
    with pytest.raises(FilmUnavailable) as exc:
        await lookup.get(TT)
    assert "sin red" in str(exc.value)
    assert store.kv_get(CACHE_PREFIX + TT) is None


async def test_get_post_que_lanza_con_ficha_caducada(store):
    store.kv_set(CACHE_PREFIX + TT, {"card": EXPECTED, "at": 0})

    async def post(url, payload, headers):
        raise RuntimeError("sin red")

    lookup = FilmLookup(store, post)
    assert await lookup.get(TT) == EXPECTED


async def test_get_parse_card_falla_con_ficha_caducada(store):
    store.kv_set(CACHE_PREFIX + TT, {"card": EXPECTED, "at": 0})
    post = Recorder(b"{")
    lookup = FilmLookup(store, post)
    assert await lookup.get(TT) == EXPECTED


async def test_get_timeout_sin_mensaje_usa_tiempo_agotado(store):
    async def post(url, payload, headers):
        raise asyncio.TimeoutError()

    lookup = FilmLookup(store, post)
    with pytest.raises(FilmUnavailable) as exc:
        await lookup.get(TT)
    assert "tiempo agotado" in str(exc.value)


async def test_get_tras_fallo_vuelve_a_pedir(store):
    intentos = {"n": 0}

    async def post(url, payload, headers):
        intentos["n"] += 1
        if intentos["n"] == 1:
            raise RuntimeError("sin red")
        return _body(CARD_RESPONSE)

    lookup = FilmLookup(store, post)
    with pytest.raises(FilmUnavailable):
        await lookup.get(TT)
    # `_inflight` queda limpio: el segundo get vuelve a pedir y sale bien.
    assert await lookup.get(TT) == EXPECTED
    assert intentos["n"] == 2


async def test_get_dos_concurrentes_una_sola_peticion(store):
    post = Recorder(_body(CARD_RESPONSE), delay=0.05)
    lookup = FilmLookup(store, post)
    primera, segunda = await asyncio.gather(lookup.get(TT), lookup.get(TT))
    assert primera == EXPECTED
    assert segunda == EXPECTED
    assert len(post.calls) == 1


async def test_cancelar_un_llamador_no_cancela_al_otro(store):
    post = Recorder(_body(CARD_RESPONSE), delay=0.05)
    lookup = FilmLookup(store, post)
    primera = asyncio.ensure_future(lookup.get(TT))
    await asyncio.sleep(0.01)
    segunda = asyncio.ensure_future(lookup.get(TT))
    await asyncio.sleep(0.01)
    segunda.cancel()
    with pytest.raises(asyncio.CancelledError):
        await segunda
    # La tarea compartida sigue viva: el primer llamador termina bien.
    assert await primera == EXPECTED
    assert len(post.calls) == 1


async def test_get_envia_url_cuerpo_y_cabeceras(store):
    post = Recorder(_body(CARD_RESPONSE))
    lookup = FilmLookup(store, post)
    await lookup.get(TT)

    url, payload, headers = post.calls[0]
    assert url == GRAPHQL_URL
    assert payload == {"query": QUERY, "variables": {"id": TT}}
    assert headers == GRAPHQL_HEADERS
