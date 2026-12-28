"""Pósteres de IMDb para las novedades RSS que no traen imagen.

Usa la API de sugerencias de IMDb (sin clave) y guarda el resultado en caché
en el Store. Todo fallo de red se traduce en None.
"""

from __future__ import annotations

import asyncio
import json
import logging
import re
import time
from collections.abc import Awaitable, Callable, Iterable

from orxata.store import Store

SUGGEST_URL = "https://v3.sg.media-imdb.com/suggestion/t/{imdb_id}.json"
POSTER_WIDTH = 300  # ancho en px del póster que se pide a la CDN de Amazon
MISS_RETRY_S = 7 * 86400  # un código sin póster no se repite hasta pasado esto
MAX_CONCURRENT = 4  # peticiones simultáneas como máximo
CACHE_PREFIX = "imdb:"  # clave del kv del Store: "imdb:tt1234567"

Fetch = Callable[[str], Awaitable[bytes]]

_ID_RE = re.compile(r"tt\d{7,9}")
_POSTER_MARKER = "._V1_"


def poster_url(url: str) -> str:
    """Recorta la URL de la CDN al ancho de póster configurado."""
    index = url.find(_POSTER_MARKER)
    if index == -1:
        return url
    return f"{url[:index]}{_POSTER_MARKER}UX{POSTER_WIDTH}_.jpg"


def parse_suggestion(data: bytes, imdb_id: str) -> dict | None:
    """Datos de la entrada pedida en la respuesta de sugerencias, o None.

    Devuelve `{"image", "title", "year"?, "kind"?}`. Sin entrada o sin
    `i.imageUrl` http(s), o con JSON inválido, devuelve None.
    """
    try:
        payload = json.loads(data)
    except (json.JSONDecodeError, UnicodeDecodeError):
        return None
    if not isinstance(payload, dict):
        return None
    entries = payload.get("d")
    if not isinstance(entries, list):
        return None
    for entry in entries:
        if not isinstance(entry, dict) or entry.get("id") != imdb_id:
            continue
        image = entry.get("i")
        url = image.get("imageUrl") if isinstance(image, dict) else None
        if not isinstance(url, str) or not url.startswith(("http://", "https://")):
            return None
        info: dict = {"image": poster_url(url)}
        title = entry.get("l")
        if title:
            info["title"] = title
        year = entry.get("y")
        if isinstance(year, int):
            info["year"] = year
        kind = entry.get("q")
        if kind:
            info["kind"] = kind
        return info
    return None


class ImdbLookup:
    """Consulta y cachea los pósteres de IMDb en el Store."""

    def __init__(
        self,
        store: Store,
        fetch: Fetch,
        clock: Callable[[], float] = time.time,
    ):
        self._store = store
        self._fetch = fetch
        self._clock = clock

    async def get(self, imdb_id: str) -> dict | None:
        """Info de IMDb para un código válido, o None; usa la caché."""
        if not isinstance(imdb_id, str) or _ID_RE.fullmatch(imdb_id) is None:
            return None
        key = CACHE_PREFIX + imdb_id
        cached = self._store.kv_get(key)
        if isinstance(cached, dict):
            info = cached.get("info")
            if isinstance(info, dict):
                return info
            miss_at = cached.get("miss_at")
            if isinstance(miss_at, (int, float)) and (
                self._clock() - miss_at < MISS_RETRY_S
            ):
                return None
        try:
            data = await self._fetch(SUGGEST_URL.format(imdb_id=imdb_id))
        except Exception as exc:
            logging.info("Sin póster de IMDb para %s: %s", imdb_id, exc)
            return None
        info = parse_suggestion(data, imdb_id)
        if info is None:
            self._store.kv_set(key, {"miss_at": int(self._clock())})
            return None
        self._store.kv_set(key, {"info": info})
        return info

    async def get_many(self, imdb_ids: Iterable[str]) -> dict[str, dict]:
        """Info de varios códigos; solo los que tienen resultado."""
        unique = list(dict.fromkeys(imdb_ids))
        semaphore = asyncio.Semaphore(MAX_CONCURRENT)
        results: dict[str, dict] = {}

        async def one(imdb_id: str) -> None:
            async with semaphore:
                info = await self.get(imdb_id)
            if info is not None:
                results[imdb_id] = info

        await asyncio.gather(*(one(imdb_id) for imdb_id in unique))
        return results
