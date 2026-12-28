"""Lectura de las últimas películas de YTS por su API JSON.

Devuelve cada película completa con sus versiones (una por torrent), en la
forma que consume `rss`. Sin dependencias internas.
"""

from __future__ import annotations

import json
import math
import re
from collections.abc import Awaitable, Callable, Mapping
from urllib.parse import quote, urlsplit

PAGE_LIMIT = 50  # máximo que admite la API por página

BROWSE_PAGE_SIZE = 20  # películas por página del catálogo
QUALITIES = ("all", "720p", "1080p", "2160p", "3D")
GENRES = (
    "all",
    "Action",
    "Adventure",
    "Animation",
    "Biography",
    "Comedy",
    "Crime",
    "Documentary",
    "Drama",
    "Family",
    "Fantasy",
    "Film-Noir",
    "History",
    "Horror",
    "Music",
    "Musical",
    "Mystery",
    "Romance",
    "Sci-Fi",
    "Sport",
    "Thriller",
    "War",
    "Western",
)
SORTS = ("date_added", "rating", "seeds", "year", "title")
MAX_QUERY_LEN = 100
MAX_PAGE = 500

Fetch = Callable[[str], Awaitable[bytes]]

_IMDB_RE = re.compile(r"tt\d{7,9}")
_QUALITY_RE = re.compile(r"(\d{3,4})")

_SOURCE_RANK = {"WEB": 0, "BluRay": 1}


class YtsError(Exception):
    """Respuesta de YTS con formato inesperado."""


def is_yts_url(url: str) -> bool:
    """True si el host es de YTS (`yts.<tld>`) o su API de aceleración."""
    try:
        host = urlsplit(url).hostname
    except ValueError:
        return False
    if not host:
        return False
    if host.startswith("www."):
        host = host[4:]
    if host == "movies-api.accel.li":
        return True
    if host.startswith("yts."):
        rest = host[4:]
        return bool(rest) and "." not in rest
    return False


def api_base(url: str) -> str:
    """URL base de `list_movies.json` con el esquema y el host de `url`."""
    parsed = urlsplit(url)
    host = parsed.hostname or ""
    if parsed.port:
        host = f"{host}:{parsed.port}"
    return f"{parsed.scheme}://{host}/api/v2/list_movies.json"


def _browse_choice(params: Mapping[str, str], field: str, allowed: tuple, default: str) -> str:
    """Valor de `field` dentro de `allowed`; ValueError nombrando el campo si no."""
    value = params.get(field)
    if value is None:
        return default
    if not isinstance(value, str) or value not in allowed:
        raise ValueError(f"{field}: debe ser uno de {', '.join(allowed)}")
    return value


def _browse_number(params: Mapping[str, str], field: str, low: int, high: int, default: int) -> int:
    """Entero de `field` entre `low` y `high`; ValueError nombrando el campo si no."""
    raw = params.get(field)
    if raw is None:
        return default
    if not isinstance(raw, str) or not raw.isdigit():
        raise ValueError(f"{field}: se esperaba un entero entre {low} y {high}")
    value = int(raw)
    if not low <= value <= high:
        raise ValueError(f"{field}: se esperaba un entero entre {low} y {high}")
    return value


def validate_browse(params: Mapping[str, str]) -> dict:
    """Normaliza los filtros de la consulta; ValueError con el campo inválido."""
    q = params.get("q")
    if q is None:
        q = ""
    if not isinstance(q, str):
        raise ValueError("q: se esperaba texto")
    q = q.strip()
    if len(q) > MAX_QUERY_LEN:
        raise ValueError(f"q: no puede superar {MAX_QUERY_LEN} caracteres")
    return {
        "q": q,
        "quality": _browse_choice(params, "quality", QUALITIES, "all"),
        "genre": _browse_choice(params, "genre", GENRES, "all"),
        "min_rating": _browse_number(params, "min_rating", 0, 9, 0),
        "sort": _browse_choice(params, "sort", SORTS, "date_added"),
        "page": _browse_number(params, "page", 1, MAX_PAGE, 1),
    }


def browse_url(base_url: str, query: dict) -> str:
    """URL de `list_movies.json` para una consulta ya normalizada.

    Solo añade los filtros que no son su valor por defecto.
    """
    parts = [
        f"limit={BROWSE_PAGE_SIZE}",
        f"page={query['page']}",
        f"sort_by={query['sort']}",
        f"order_by={'asc' if query['sort'] == 'title' else 'desc'}",
    ]
    if query["q"]:
        parts.append(f"query_term={quote(query['q'], safe='')}")
    if query["quality"] != "all":
        parts.append(f"quality={quote(query['quality'], safe='')}")
    if query["genre"] != "all":
        parts.append(f"genre={quote(query['genre'], safe='')}")
    if query["min_rating"]:
        parts.append(f"minimum_rating={query['min_rating']}")
    return f"{api_base(base_url)}?{'&'.join(parts)}"


def _is_http(url: object) -> bool:
    return isinstance(url, str) and (url.startswith("http://") or url.startswith("https://"))


def _int(value: object) -> int:
    """Entero de un valor JSON (los `bit_depth` de YTS vienen como texto)."""
    if isinstance(value, bool):
        return 0
    if isinstance(value, int):
        return value
    if isinstance(value, str):
        try:
            return int(value)
        except ValueError:
            return 0
    return 0


def _same_site(url: str, base_host: str) -> bool:
    """True si el host de `url` es el de la base o un subdominio suyo.

    Los torrents de YTS viven en el mismo host que la web; cualquier otro se
    descarta porque la URL la elige un servidor remoto y la descarga orxata.
    """
    if not base_host:
        return False
    host = urlsplit(url).hostname
    if not host:
        return False
    return host == base_host or host.endswith("." + base_host)


def _title_long(movie: dict) -> str:
    long = movie.get("title_long")
    if isinstance(long, str) and long.strip():
        return long.strip()
    title = movie.get("title")
    if isinstance(title, str) and title.strip():
        title = title.strip()
        year = movie.get("year")
        if isinstance(year, int) and not isinstance(year, bool):
            return f"{title} ({year})"
        return title
    return ""


def _source(type_: str) -> str:
    if type_ == "web":
        return "WEB"
    if type_ == "bluray":
        return "BluRay"
    return type_[:1].upper() + type_[1:] if type_ else ""


def _quality_number(quality: object) -> int | None:
    if not isinstance(quality, str):
        return None
    match = _QUALITY_RE.search(quality)
    return int(match.group(1)) if match else None


def _version(movie_title: str, torrent: object, base_host: str) -> dict | None:
    """Versión de un torrent; None si le falta hash/url o el host no es de YTS."""
    if not isinstance(torrent, dict):
        return None
    hashed = torrent.get("hash")
    url = torrent.get("url")
    if not isinstance(hashed, str) or not hashed:
        return None
    if not _is_http(url):
        return None
    if not _same_site(url, base_host):
        return None
    type_ = torrent.get("type")
    if not isinstance(type_, str):
        type_ = ""
    quality = torrent.get("quality")
    if not isinstance(quality, str):
        quality = ""
    codec = torrent.get("video_codec")
    if not isinstance(codec, str):
        codec = ""
    audio = torrent.get("audio_channels")
    if not isinstance(audio, str):
        audio = ""
    published = torrent.get("date_uploaded_unix")
    if not isinstance(published, int) or isinstance(published, bool):
        published = None
    return {
        "guid": f"yts:{hashed.lower()}",
        "link": url,
        "title": f"{movie_title} [{quality}] [{type_}] [{codec}]",
        "quality": quality,
        "source": _source(type_),
        "codec": codec,
        "bit_depth": _int(torrent.get("bit_depth")),
        "audio": audio,
        "size": _int(torrent.get("size_bytes")),
        "seeders": _int(torrent.get("seeds")),
        "leechers": _int(torrent.get("peers")),
        "published": published,
        "repack": torrent.get("is_repack") == "1",
    }


def _version_key(version: dict) -> tuple:
    number = _quality_number(version["quality"])
    return (
        0 if number is not None else 1,
        number if number is not None else 0,
        _SOURCE_RANK.get(version["source"], 2),
        version["size"],
    )


def _meta(movie: dict) -> dict:
    meta: dict = {}
    image = movie.get("medium_cover_image")
    if _is_http(image):
        meta["image"] = image
    page = movie.get("url")
    if _is_http(page):
        meta["page"] = page
    rating = movie.get("rating")
    if isinstance(rating, (int, float)) and not isinstance(rating, bool):
        meta["rating"] = float(rating)
    genres = movie.get("genres")
    if isinstance(genres, list) and genres:
        meta["genres"] = list(genres)
        meta["genre"] = ", ".join(str(genre) for genre in genres)
    runtime = movie.get("runtime")
    if isinstance(runtime, int) and not isinstance(runtime, bool) and runtime > 0:
        meta["runtime"] = runtime
    synopsis = movie.get("summary") or movie.get("description_full")
    if isinstance(synopsis, str) and synopsis.strip():
        meta["synopsis"] = synopsis.strip()
    imdb = movie.get("imdb_code")
    if isinstance(imdb, str) and _IMDB_RE.fullmatch(imdb):
        meta["imdb"] = imdb
    year = movie.get("year")
    if isinstance(year, int) and not isinstance(year, bool):
        meta["year"] = year
    language = movie.get("language")
    if isinstance(language, str) and language:
        meta["language"] = language
    mpa = movie.get("mpa_rating")
    if isinstance(mpa, str) and mpa:
        meta["mpa_rating"] = mpa
    trailer = movie.get("yt_trailer_code")
    if isinstance(trailer, str) and trailer:
        meta["trailer"] = f"https://www.youtube.com/watch?v={trailer}"
    return meta


def _movie_item(movie: dict, base_host: str) -> dict | None:
    """Película agrupada; None si no le queda ninguna versión válida."""
    title = _title_long(movie)
    versions = []
    for torrent in movie.get("torrents") or []:
        version = _version(title, torrent, base_host)
        if version is not None:
            versions.append(version)
    if not versions:
        return None
    versions.sort(key=_version_key)
    published = [v["published"] for v in versions if v["published"] is not None]
    if published:
        published_at = max(published)
    else:
        movie_date = movie.get("date_uploaded_unix")
        if isinstance(movie_date, int) and not isinstance(movie_date, bool):
            published_at = movie_date
        else:
            published_at = None
    return {
        "guid": f"yts:{movie.get('id')}",
        "title": title,
        "link": None,
        "published": published_at,
        "meta": _meta(movie),
        "versions": versions,
    }


def _parse_payload(data: bytes, base: str) -> tuple[list[dict], int, int]:
    """Interpreta una página: (películas válidas, movie_count, crudas)."""
    try:
        payload = json.loads(data)
    except (json.JSONDecodeError, UnicodeDecodeError) as exc:
        raise YtsError(f"YTS devolvió una respuesta no válida: {exc}") from exc
    if not isinstance(payload, dict):
        raise YtsError("YTS devolvió una respuesta no válida: se esperaba un objeto")
    if payload.get("status") != "ok":
        raise YtsError(
            f"YTS devolvió una respuesta no válida: status {payload.get('status')!r}"
        )
    data_obj = payload.get("data")
    if not isinstance(data_obj, dict):
        raise YtsError("YTS devolvió una respuesta no válida: sin datos")
    movies = data_obj.get("movies")
    if movies is None:
        movies = []
    if not isinstance(movies, list):
        raise YtsError("YTS devolvió una respuesta no válida: movies no es una lista")
    movie_count = data_obj.get("movie_count")
    if not isinstance(movie_count, int) or isinstance(movie_count, bool):
        movie_count = 0
    base_host = urlsplit(base).hostname or ""
    items = []
    for movie in movies:
        if not isinstance(movie, dict):
            continue
        item = _movie_item(movie, base_host)
        if item is not None:
            items.append(item)
    return items, movie_count, len(movies)


def parse_page(data: bytes, base: str) -> tuple[list[dict], int]:
    """Interpreta una página de `list_movies.json`: (películas, movie_count)."""
    items, movie_count, _ = _parse_payload(data, base)
    return items, movie_count


async def fetch_latest(fetch: Fetch, url: str, count: int) -> list[dict]:
    """Pide las últimas `count` películas por páginas, sin repetir `guid`.

    Para antes si una página llega corta o si ya se alcanzó `movie_count`.
    """
    base = api_base(url)
    pages = max(1, math.ceil(count / PAGE_LIMIT))
    items: list[dict] = []
    seen: set[str] = set()
    movie_count: int | None = None
    for page in range(1, pages + 1):
        query = (
            f"{base}?limit={PAGE_LIMIT}&page={page}"
            "&sort_by=date_added&order_by=desc"
        )
        data = await fetch(query)
        page_items, page_count, page_total = _parse_payload(data, base)
        if movie_count is None:
            movie_count = page_count
        for item in page_items:
            guid = item["guid"]
            if guid in seen:
                continue
            seen.add(guid)
            items.append(item)
            if len(items) >= count:
                break
        if len(items) >= count:
            break
        if page_total < PAGE_LIMIT:
            break
        if movie_count and page * PAGE_LIMIT >= movie_count:
            break
    return items[:count]


async def browse(fetch: Fetch, base_url: str, query: dict) -> dict:
    """Una página del catálogo con la misma interpretación que `parse_page`.

    `query` es una consulta ya normalizada por `validate_browse`.
    """
    data = await fetch(browse_url(base_url, query))
    items, movie_count = parse_page(data, base_url)
    return {
        "items": items,
        "movie_count": movie_count,
        "page": query["page"],
        "page_size": BROWSE_PAGE_SIZE,
    }
