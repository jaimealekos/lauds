"""Resolución IMDb desde la página pública de una película de YTS.

El feed RSS de YTS no trae código IMDb, pero cada entrada apunta a la página
de la película y su HTML enlaza `imdb.com/title/ttNNNNNNN`. El resultado se
cachea en el Store. Un fallo de red no resuelve nada nuevo y deja intacta la
caché.
"""

from __future__ import annotations

import asyncio
import logging
import re
import time
from collections.abc import Awaitable, Callable, Iterable
from urllib.parse import urlsplit

from orxata.store import Store

logger = logging.getLogger(__name__)

MISS_RETRY_S = 7 * 86400  # una página sin IMDb no se repite hasta pasado esto
MAX_CONCURRENT = 4  # peticiones simultáneas como máximo
CACHE_PREFIX = "ytspage:"  # clave del kv del Store: "ytspage:https://yts.pw/..."

Fetch = Callable[[str], Awaitable[bytes]]

_PAGE_HOST_RE = re.compile(r"^(www\.)?yts\.[a-z]{2,}$")
_IMDB_HREF_RE = re.compile(r"imdb\.com/title/(tt\d{7,9})")


def _is_time(value) -> bool:
    """True si el valor parece una marca de tiempo numérica."""
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def is_yts_page(url: str) -> bool:
    """True si es una página de película de YTS: https, host `yts.<tld>` y
    ruta bajo `/movies/`."""
    try:
        parsed = urlsplit(url)
        host = parsed.hostname
    except ValueError:
        return False
    if parsed.scheme != "https" or not host:
        return False
    if not _PAGE_HOST_RE.match(host.lower()):
        return False
    return parsed.path.startswith("/movies/")


def parse_page(html: bytes) -> str | None:
    """IMDb del HTML de una página de YTS; None si no hay exactamente uno."""
    text = html.decode("utf-8", errors="replace")
    found = set(_IMDB_HREF_RE.findall(text))
    return next(iter(found)) if len(found) == 1 else None


class YtsPageToImdb:
    """Resuelve la página de YTS a IMDb y lo cachea en el Store."""

    def __init__(
        self,
        store: Store,
        fetch: Fetch,
        clock: Callable[[], float] = time.time,
    ):
        self._store = store
        self._fetch = fetch
        self._clock = clock

    def _cache_state(self, url: str) -> tuple[str | None, bool]:
        """(imdb cacheado, si hay que preguntar) con una sola lectura del kv."""
        cached = self._store.kv_get(f"{CACHE_PREFIX}{url}")
        if not isinstance(cached, dict):
            return None, True
        imdb = cached.get("imdb")
        if isinstance(imdb, str):
            return imdb, False
        miss_at = cached.get("miss_at")
        if _is_time(miss_at) and self._clock() - miss_at < MISS_RETRY_S:
            return None, False
        return None, True

    async def get_many(self, urls: Iterable[str]) -> dict[str, str]:
        """IMDb de las URLs pedidas; omite las que no resuelven o no son YTS."""
        result: dict[str, str] = {}
        pending: list[str] = []
        seen: set[str] = set()
        for url in urls:
            if url in seen or not is_yts_page(url):
                continue
            seen.add(url)
            imdb, needs_query = self._cache_state(url)
            if imdb is not None:
                result[url] = imdb
            elif needs_query:
                pending.append(url)
        if not pending:
            return result
        semaphore = asyncio.Semaphore(MAX_CONCURRENT)

        async def one(url: str) -> None:
            async with semaphore:
                imdb = await self._resolve(url)
            if imdb is not None:
                result[url] = imdb

        await asyncio.gather(*(one(url) for url in pending))
        return result

    async def _resolve(self, url: str) -> str | None:
        """Pide la página, guarda en caché el acierto o el fallo y lo devuelve."""
        try:
            data = await self._fetch(url)
        except Exception as exc:
            logger.info("Sin página de YTS para %s: %s", url, exc)
            return None
        imdb = parse_page(data)
        key = f"{CACHE_PREFIX}{url}"
        if imdb is None:
            self._store.kv_set(key, {"miss_at": int(self._clock())})
            return None
        self._store.kv_set(key, {"imdb": imdb})
        return imdb
