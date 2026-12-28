"""Ficha de película de IMDb para la ficha flotante del RSS.

Usa la API GraphQL pública de IMDb (sin clave; uso personal y no comercial, el
que permite su aviso) pidiendo los textos en castellano de España, y guarda el
resultado en caché en el Store.
"""

from __future__ import annotations

import asyncio
import json
import logging
import re
import time
from collections.abc import Awaitable, Callable

from orxata.store import Store

GRAPHQL_URL = "https://caching.graphql.imdb.com/"
GRAPHQL_HEADERS = {  # sin la cabecera de cliente IMDb responde 403
    "Content-Type": "application/json",
    "x-imdb-client-name": "imdb-web-next-localized",
    "x-imdb-user-language": "es-ES",
    "x-imdb-user-country": "ES",
}
QUERY = """query Film($id: ID!) { title(id: $id) {
  titleText { text } originalTitleText { text } releaseYear { year }
  plot { plotText { plainText } }
  ratingsSummary { aggregateRating voteCount } metacritic { metascore { score } }
  runtime { seconds } certificate { rating } countriesOfOrigin { countries { text } }
  titleGenres { genres { genre { text } } }
  primaryImage { url }
  directors: credits(first: 4, filter: {categories: ["director"]}) { edges { node { name { nameText { text } } } } }
  writers: credits(first: 8, filter: {categories: ["writer"]}) { edges { node { name { nameText { text } } } } }
  cast: credits(first: 8, filter: {categories: ["actor","actress"]}) { edges { node { name { nameText { text } primaryImage { url } } ... on Cast { characters { name } } } } }
} }"""
POSTER_WIDTH = 600  # px del póster grande (se muestra a 300 px CSS, pantallas 2x)
PHOTO_WIDTH = 128  # px de cada foto del reparto
MAX_DIRECTORS = 4
MAX_WRITERS = 4
MAX_CAST = 8
CARD_TTL_S = 14 * 86400  # una ficha se renueva pasado este tiempo
MISS_RETRY_S = 86400  # un código sin ficha no se vuelve a pedir hasta pasado esto
CACHE_PREFIX = "film:"  # clave del kv del Store: "film:tt1234567"

Post = Callable[[str, dict, dict], Awaitable[bytes]]

_ID_RE = re.compile(r"tt\d{7,9}")
_BAD_RESPONSE = "IMDb devolvió una respuesta que no se entiende"


def _reject_constant(value: str):
    """JSON no admite NaN/Infinity: json.loads falla y parse_card lo rechaza."""
    raise ValueError(f"Constante JSON no admitida: {value}")


class FilmNotFound(Exception):
    """IMDb no tiene ese título."""


class FilmUnavailable(Exception):
    """No se pudo consultar IMDb (red, HTTP, JSON); el mensaje dice el motivo."""


def image_url(url: str, width: int) -> str | None:
    """URL de la imagen recortada al ancho pedido; None si no vale."""
    if not isinstance(url, str) or not url.startswith("https://"):
        return None
    index = url.find("._V1_")
    if index == -1:
        return url
    return f"{url[:index]}._V1_QL75_UX{width}_.jpg"


def _obj(value) -> dict:
    """El valor si es un objeto JSON; {} en cualquier otro caso."""
    return value if isinstance(value, dict) else {}


def _text(value) -> str | None:
    """El campo `text` de un nodo de IMDb, o None si no es texto."""
    text = _obj(value).get("text")
    return text if isinstance(text, str) else None


def _name(node) -> str | None:
    """Nombre de un nodo de crédito: node.name.nameText.text."""
    return _text(_obj(_obj(node).get("name")).get("nameText"))


def _photo(node) -> str | None:
    """Foto de un nodo de reparto: node.name.primaryImage.url."""
    url = _obj(_obj(_obj(node).get("name")).get("primaryImage")).get("url")
    return image_url(url, PHOTO_WIDTH)


def _first_character(node) -> str | None:
    """Primer personaje de un nodo de reparto: characters[].name."""
    characters = _obj(node).get("characters")
    if not isinstance(characters, list):
        return None
    for character in characters:
        name = _obj(character).get("name")
        if isinstance(name, str):
            return name
    return None


def _texts(value) -> list[str]:
    """Los `text` de una lista de nodos, saltando los que no son texto."""
    if not isinstance(value, list):
        return []
    return [text for node in value if (text := _text(node)) is not None]


def _genres(data: dict) -> list[str]:
    """Los géneros de `titleGenres.genres[].genre.text`."""
    genres = _obj(data.get("titleGenres")).get("genres")
    if not isinstance(genres, list):
        return []
    return [
        text for item in genres if (text := _text(_obj(item).get("genre"))) is not None
    ]


def _runtime_min(data: dict) -> int | None:
    """Minutos redondeados de `runtime.seconds`, o None si no es un número."""
    seconds = _obj(data.get("runtime")).get("seconds")
    if isinstance(seconds, bool) or not isinstance(seconds, (int, float)):
        return None
    return round(seconds / 60)


def _credit_names(data: dict, key: str, limit: int) -> list[str]:
    """Nombres de un bloque de créditos, en orden, sin repetir y cortados."""
    edges = _obj(data.get(key)).get("edges")
    if not isinstance(edges, list):
        return []
    names: list[str] = []
    for edge in edges:
        name = _name(_obj(edge).get("node"))
        if name is None or name in names:
            continue
        names.append(name)
        if len(names) >= limit:
            break
    return names


def _cast(data: dict) -> list[dict]:
    """Reparto: hasta MAX_CAST fichas con nombre, personaje y foto."""
    edges = _obj(data.get("cast")).get("edges")
    if not isinstance(edges, list):
        return []
    cast: list[dict] = []
    for edge in edges:
        node = _obj(edge).get("node")
        name = _name(node)
        if name is None:
            continue
        cast.append(
            {"name": name, "character": _first_character(node), "photo": _photo(node)}
        )
        if len(cast) >= MAX_CAST:
            break
    return cast


def parse_card(data: bytes, imdb_id: str) -> dict:
    """Ficha a partir de la respuesta GraphQL de IMDb.

    FilmUnavailable si la respuesta no se entiende; FilmNotFound si IMDb no
    tiene ficha de ese código. Todo campo que falte o venga mal tipado se
    devuelve como None o [].
    """
    try:
        payload = json.loads(data, parse_constant=_reject_constant)
    except (ValueError, UnicodeDecodeError):
        raise FilmUnavailable(_BAD_RESPONSE) from None
    if not isinstance(payload, dict):
        raise FilmUnavailable(_BAD_RESPONSE)
    title_data = payload.get("data")
    if not isinstance(title_data, dict):
        raise FilmUnavailable(_BAD_RESPONSE)
    title_node = title_data.get("title")
    if not isinstance(title_node, dict):
        if payload.get("errors"):
            raise FilmUnavailable(_BAD_RESPONSE)
        raise FilmNotFound(f"IMDb no tiene ficha de {imdb_id}")
    title = _text(title_node.get("titleText"))
    if title is None:
        raise FilmNotFound(f"IMDb no tiene ficha de {imdb_id}")

    original = _text(title_node.get("originalTitleText"))
    if original == title:
        original = None

    summary = _obj(title_node.get("ratingsSummary"))
    rating = summary.get("aggregateRating")
    if isinstance(rating, bool) or not isinstance(rating, (int, float)):
        rating = None
    else:
        rating = float(rating)

    votes = summary.get("voteCount")
    if isinstance(votes, bool) or not isinstance(votes, int) or votes == 0:
        votes = None

    year = _obj(title_node.get("releaseYear")).get("year")
    if isinstance(year, bool) or not isinstance(year, int):
        year = None

    metascore = _obj(_obj(title_node.get("metacritic")).get("metascore")).get("score")
    if isinstance(metascore, bool) or not isinstance(metascore, int):
        metascore = None

    certificate = _obj(title_node.get("certificate")).get("rating")
    if not isinstance(certificate, str):
        certificate = None

    plot = _obj(_obj(title_node.get("plot")).get("plotText")).get("plainText")
    if not isinstance(plot, str):
        plot = None

    return {
        "imdb": imdb_id,
        "url": f"https://www.imdb.com/title/{imdb_id}/",
        "title": title,
        "original_title": original,
        "year": year,
        "certificate": certificate,
        "runtime_min": _runtime_min(title_node),
        "countries": _texts(_obj(title_node.get("countriesOfOrigin")).get("countries")),
        "genres": _genres(title_node),
        "rating": rating,
        "votes": votes,
        "metascore": metascore,
        "plot": plot,
        "poster": image_url(
            _obj(title_node.get("primaryImage")).get("url"), POSTER_WIDTH
        ),
        "directors": _credit_names(title_node, "directors", MAX_DIRECTORS),
        "writers": _credit_names(title_node, "writers", MAX_WRITERS),
        "cast": _cast(title_node),
    }


def _is_time(value) -> bool:
    """True si el valor parece una marca de tiempo numérica."""
    return isinstance(value, (int, float)) and not isinstance(value, bool)


class FilmLookup:
    """Consulta y cachea la ficha de una película de IMDb en el Store."""

    def __init__(
        self,
        store: Store,
        post: Post,
        clock: Callable[[], float] = time.time,
    ):
        self._store = store
        self._post = post
        self._clock = clock
        self._inflight: dict[str, asyncio.Task] = {}

    async def get(self, imdb_id: str) -> dict:
        """Ficha de un código válido; usa la caché y agrupa las peticiones vivas."""
        if not isinstance(imdb_id, str) or _ID_RE.fullmatch(imdb_id) is None:
            raise ValueError(f"Código de IMDb no válido: {imdb_id}")
        pending = self._inflight.get(imdb_id)
        if pending is not None:
            return await asyncio.shield(pending)
        task = asyncio.ensure_future(self._load(imdb_id))
        self._inflight[imdb_id] = task
        try:
            return await asyncio.shield(task)
        finally:
            self._inflight.pop(imdb_id, None)

    async def _load(self, imdb_id: str) -> dict:
        key = CACHE_PREFIX + imdb_id
        cached = self._store.kv_get(key)
        stale = cached.get("card") if isinstance(cached, dict) else None
        if isinstance(cached, dict):
            at = cached.get("at")
            if isinstance(stale, dict) and _is_time(at) and (
                self._clock() - at < CARD_TTL_S
            ):
                return stale
            miss_at = cached.get("miss_at")
            if _is_time(miss_at) and self._clock() - miss_at < MISS_RETRY_S:
                raise FilmNotFound(f"IMDb no tiene ficha de {imdb_id}")

        try:
            data = await self._post(
                GRAPHQL_URL,
                {"query": QUERY, "variables": {"id": imdb_id}},
                GRAPHQL_HEADERS,
            )
        except Exception as exc:
            if isinstance(stale, dict):
                logging.info(
                    "Sin IMDb, se usa la ficha caducada de %s: %s", imdb_id, exc
                )
                return stale
            raise FilmUnavailable(
                f"No se pudo consultar IMDb: {str(exc) or 'tiempo agotado'}"
            ) from exc

        try:
            card = parse_card(data, imdb_id)
        except FilmNotFound:
            # IMDb responde sin título a los códigos que no existen.
            self._store.kv_set(key, {"miss_at": int(self._clock())})
            raise
        except FilmUnavailable as exc:
            if isinstance(stale, dict):
                logging.info(
                    "Sin IMDb, se usa la ficha caducada de %s: %s", imdb_id, exc
                )
                return stale
            raise FilmUnavailable(f"No se pudo consultar IMDb: {exc}") from exc

        self._store.kv_set(key, {"card": card, "at": int(self._clock())})
        return card
