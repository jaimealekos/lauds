"""Resolución TMDB → IMDb con la página pública de TMDB.

Descarga la ficha pública de TMDB (sin clave) y busca en su HTML el enlace a
IMDb. El resultado se cachea en el Store. Un fallo de red no resuelve nada
nuevo y deja intacta la caché.

Se descartó el endpoint SPARQL de Wikidata: exige un User-Agent con URL o
correo de contacto y responde 403 sin él.
"""

from __future__ import annotations

import asyncio
import logging
import re
import time
from collections.abc import Awaitable, Callable, Iterable

from orxata.store import Store

PAGE_URL = "https://www.themoviedb.org/{kind}/{id}"
MISS_RETRY_S = 7 * 86400  # un TMDB sin IMDb no se repite hasta pasado esto
MAX_CONCURRENT = 4  # peticiones simultáneas como máximo
CACHE_PREFIX = "tmdb:"  # clave del kv del Store: "tmdb:movie:433"

Fetch = Callable[[str], Awaitable[bytes]]

_IMDB_HREF_RE = re.compile(r"imdb\.com/title/(tt\d{7,9})")


def _is_time(value) -> bool:
    """True si el valor parece una marca de tiempo numérica."""
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def page_url(kind: str, tmdb_id) -> str:
    """URL pública de la ficha de TMDB del tipo e id dados."""
    return PAGE_URL.format(kind=kind, id=tmdb_id)


def parse_page(html: bytes) -> str | None:
    """IMDb del HTML de una ficha de TMDB; None si no hay exactamente uno."""
    text = html.decode("utf-8", errors="replace")
    found = set(_IMDB_HREF_RE.findall(text))
    return next(iter(found)) if len(found) == 1 else None


class TmdbToImdb:
    """Resuelve TMDB a IMDb con la página de TMDB y lo cachea en el Store."""

    def __init__(
        self,
        store: Store,
        fetch: Fetch,
        clock: Callable[[], float] = time.time,
    ):
        self._store = store
        self._fetch = fetch
        self._clock = clock

    def _cache_state(self, kind: str, tmdb_id) -> tuple[str | None, bool]:
        """(imdb cacheado, si hay que preguntar) con una sola lectura del kv."""
        cached = self._store.kv_get(f"{CACHE_PREFIX}{kind}:{tmdb_id}")
        if not isinstance(cached, dict):
            return None, True
        imdb = cached.get("imdb")
        if isinstance(imdb, str):
            return imdb, False
        miss_at = cached.get("miss_at")
        if _is_time(miss_at) and self._clock() - miss_at < MISS_RETRY_S:
            return None, False
        return None, True

    async def get_many(
        self, pairs: Iterable[tuple[str, int]]
    ) -> dict[tuple[str, int], str]:
        """IMDb de los pares pedidos; omite los que no tienen resultado."""
        result: dict[tuple[str, int], str] = {}
        pending: list[tuple[str, int]] = []
        seen: set[tuple[str, int]] = set()
        for pair in pairs:
            if pair in seen:
                continue
            seen.add(pair)
            imdb, needs_query = self._cache_state(*pair)
            if imdb is not None:
                result[pair] = imdb
            elif needs_query:
                pending.append(pair)
        if not pending:
            return result
        semaphore = asyncio.Semaphore(MAX_CONCURRENT)

        async def one(pair: tuple[str, int]) -> None:
            async with semaphore:
                imdb = await self._resolve(*pair)
            if imdb is not None:
                result[pair] = imdb

        await asyncio.gather(*(one(pair) for pair in pending))
        return result

    async def _resolve(self, kind: str, tmdb_id: int) -> str | None:
        """Pide la ficha, guarda en caché el acierto o el fallo y lo devuelve."""
        url = page_url(kind, tmdb_id)
        try:
            data = await self._fetch(url)
        except Exception as exc:
            logging.info("Sin página de TMDB para %s %s: %s", kind, tmdb_id, exc)
            return None
        imdb = parse_page(data)
        key = f"{CACHE_PREFIX}{kind}:{tmdb_id}"
        if imdb is None:
            self._store.kv_set(key, {"miss_at": int(self._clock())})
            return None
        self._store.kv_set(key, {"imdb": imdb})
        return imdb
