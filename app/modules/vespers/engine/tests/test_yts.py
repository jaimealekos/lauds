"""Pruebas del módulo yts."""

import json

import pytest

from orxata.yts import (
    BROWSE_PAGE_SIZE,
    GENRES,
    MAX_PAGE,
    MAX_QUERY_LEN,
    PAGE_LIMIT,
    QUALITIES,
    SORTS,
    YtsError,
    api_base,
    browse,
    browse_url,
    fetch_latest,
    is_yts_url,
    parse_page,
    validate_browse,
)

BASE = "https://yts.gg/api/v2/list_movies.json"

TORRENT_720 = {
    "url": "https://yts.gg/torrent/download/EEE9FA2509A3DDCC35AAE4E80BED6C21ECDE37E6",
    "hash": "EEE9FA2509A3DDCC35AAE4E80BED6C21ECDE37E6",
    "quality": "720p",
    "type": "bluray",
    "is_repack": "0",
    "video_codec": "x264",
    "bit_depth": "8",
    "audio_channels": "2.0",
    "seeds": 3,
    "peers": 1,
    "size": "775.1 MB",
    "size_bytes": 812751258,
    "date_uploaded": "2026-10-10 21:57:06",
    "date_uploaded_unix": 1791662226,
}

TORRENT_1080 = {
    "url": "https://yts.gg/torrent/download/AAA9FA2509A3DDCC35AAE4E80BED6C21ECDE37E6",
    "hash": "AAA9FA2509A3DDCC35AAE4E80BED6C21ECDE37E6",
    "quality": "1080p",
    "type": "web",
    "is_repack": "1",
    "video_codec": "x265",
    "bit_depth": "10",
    "audio_channels": "5.1",
    "seeds": 10,
    "peers": 2,
    "size": "2.1 GB",
    "size_bytes": 2254857830,
    "date_uploaded": "2026-10-10 22:00:00",
    "date_uploaded_unix": 1791662400,
}


def _movie(**overrides):
    movie = {
        "id": 79016,
        "url": "https://yts.gg/movies/the-steel-helmet-1951",
        "imdb_code": "tt0044072",
        "title": "The Steel Helmet",
        "title_long": "The Steel Helmet (1951)",
        "year": 1951,
        "rating": 7.4,
        "runtime": 85,
        "genres": ["Action", "Drama", "War"],
        "summary": "Un sargento y su pelotón.",
        "description_full": "Descripción larga.",
        "yt_trailer_code": "",
        "language": "en",
        "mpa_rating": "Approved",
        "medium_cover_image": (
            "https://yts.gg/assets/images/movies/the_steel_helmet_1951/medium-cover.jpg"
        ),
        "torrents": [dict(TORRENT_720)],
        "date_uploaded_unix": 1791662226,
    }
    movie.update(overrides)
    return movie


def _page(movies, movie_count=None):
    data = {"movies": movies}
    if movie_count is not None:
        data["movie_count"] = movie_count
    return json.dumps({"status": "ok", "data": data}).encode("utf-8")


# --- detección ------------------------------------------------------------

@pytest.mark.parametrize(
    "url,expected",
    [
        ("https://yts.gg/rss", True),
        ("https://yts.mx/", True),
        ("https://www.yts.gg/rss", True),
        ("https://movies-api.accel.li/", True),
        ("https://xbytesv2.li/rss/1.x", False),
        ("https://yts.gg.evil.com/rss", False),
        ("https://a.yts.gg/", False),
        ("nada", False),
    ],
)
def test_is_yts_url(url, expected):
    assert is_yts_url(url) is expected


def test_api_base():
    assert api_base("https://yts.gg/rss") == BASE


# --- parse_page -----------------------------------------------------------

def test_parse_page_agrupa_y_ordena_versiones():
    movie = _movie(torrents=[dict(TORRENT_1080), dict(TORRENT_720)])
    (item,), count = parse_page(_page([movie], movie_count=77674), BASE)
    assert count == 77674
    assert item["guid"] == "yts:79016"
    assert item["title"] == "The Steel Helmet (1951)"
    assert item["link"] is None
    assert item["published"] == 1791662400
    assert item["meta"] == {
        "image": (
            "https://yts.gg/assets/images/movies/the_steel_helmet_1951/medium-cover.jpg"
        ),
        "page": "https://yts.gg/movies/the-steel-helmet-1951",
        "rating": 7.4,
        "genres": ["Action", "Drama", "War"],
        "genre": "Action, Drama, War",
        "runtime": 85,
        "synopsis": "Un sargento y su pelotón.",
        "imdb": "tt0044072",
        "year": 1951,
        "language": "en",
        "mpa_rating": "Approved",
    }
    versions = item["versions"]
    assert [v["quality"] for v in versions] == ["720p", "1080p"]
    first, second = versions
    assert first["source"] == "BluRay"
    assert second["source"] == "WEB"
    assert first["size"] == 812751258
    assert first["guid"] == "yts:" + TORRENT_720["hash"].lower()
    assert first["title"] == "The Steel Helmet (1951) [720p] [bluray] [x264]"
    assert first["bit_depth"] == 8
    assert first["audio"] == "2.0"
    assert (first["seeders"], first["leechers"]) == (3, 1)
    assert first["repack"] is False
    assert second["repack"] is True
    assert second["bit_depth"] == 10


def test_parse_page_meta_trailer_e_imdb_invalido():
    movie = _movie(yt_trailer_code="abc123", imdb_code="tt12")
    (item,), _ = parse_page(_page([movie]), BASE)
    assert item["meta"]["trailer"] == "https://www.youtube.com/watch?v=abc123"
    assert "imdb" not in item["meta"]

    sin_trailer = _movie(yt_trailer_code="")
    (otro,), _ = parse_page(_page([sin_trailer]), BASE)
    assert "trailer" not in otro["meta"]


def test_parse_page_conserva_las_siglas_del_tipo():
    torrent = dict(TORRENT_720, type="DVD")
    (item,), _ = parse_page(_page([_movie(torrents=[torrent])]), BASE)
    assert item["versions"][0]["source"] == "DVD"


def test_parse_page_descarta_torrent_en_otro_host():
    ajeno = dict(TORRENT_720, url="https://evil.example/torrent/1")
    (item,), _ = parse_page(_page([_movie(torrents=[dict(TORRENT_720), ajeno])]), BASE)
    assert len(item["versions"]) == 1


def test_parse_page_descarta_pelicula_sin_versiones_validas():
    sin_hash = dict(TORRENT_720, hash="")
    sin_url = dict(TORRENT_720, url="")
    items, count = parse_page(
        _page([_movie(torrents=[sin_hash, sin_url])], movie_count=5), BASE
    )
    assert items == []
    assert count == 5


def test_parse_page_movies_ausente_es_lista_vacia():
    items, count = parse_page(b'{"status": "ok", "data": {"movie_count": 0}}', BASE)
    assert items == []
    assert count == 0


def test_parse_page_status_error():
    with pytest.raises(YtsError, match="no válida"):
        parse_page(b'{"status": "error", "data": {}}', BASE)


def test_parse_page_sin_data():
    with pytest.raises(YtsError, match="no válida"):
        parse_page(b'{"status": "ok"}', BASE)


def test_parse_page_json_roto():
    with pytest.raises(YtsError, match="no válida"):
        parse_page(b"{no json", BASE)


# --- fetch_latest ---------------------------------------------------------

def _fake_fetch(pages):
    """fetch falso: sirve páginas por número y registra las URL pedidas."""
    calls = []

    async def fetch(url):
        calls.append(url)
        page = int(url.split("page=")[1].split("&")[0])
        return pages[page - 1]

    return fetch, calls


def _page_of(count, start=0):
    movies = [_movie(id=start + i, title_long=f"Peli {start + i}") for i in range(count)]
    return _page(movies, movie_count=10000)


async def test_fetch_latest_tres_paginas_sin_repetidos_y_corte():
    pages = [
        _page_of(50, 0),
        _page_of(50, 49),  # repite una película de la primera página
        _page_of(50, 99),
    ]
    fetch, calls = _fake_fetch(pages)
    items = await fetch_latest(fetch, "https://yts.gg/rss", 120)
    assert len(calls) == 3
    assert len(items) == 120
    assert len({item["guid"] for item in items}) == 120
    assert calls[0] == (
        "https://yts.gg/api/v2/list_movies.json?limit=50&page=1"
        "&sort_by=date_added&order_by=desc"
    )


async def test_fetch_latest_cuenta_pequena_una_llamada():
    fetch, calls = _fake_fetch([_page_of(50)])
    items = await fetch_latest(fetch, "https://yts.gg/rss", 30)
    assert len(calls) == 1
    assert len(items) == 30


async def test_fetch_latest_pagina_corta_para():
    fetch, calls = _fake_fetch([_page_of(10)])
    items = await fetch_latest(fetch, "https://yts.gg/rss", 120)
    assert len(calls) == 1
    assert len(items) == 10


async def test_fetch_latest_pagina_corta_cuenta_sin_filtrar():
    # 50 películas crudas, una sin torrent válido: la página no es corta.
    movies = [_movie(id=i, title_long=f"Peli {i}") for i in range(50)]
    movies[0] = _movie(
        id=0,
        title_long="Peli 0",
        torrents=[dict(TORRENT_720, url="https://evil.example/x")],
    )
    first = _page(movies, movie_count=10000)
    second = _page_of(50, 50)
    fetch, calls = _fake_fetch([first, second])
    items = await fetch_latest(fetch, "https://yts.gg/rss", 99)
    assert len(calls) == 2
    assert len(items) == 99


async def test_fetch_latest_error_de_fetch_propaga():
    async def fetch(url):
        raise RuntimeError("sin conexión")

    with pytest.raises(RuntimeError, match="sin conexión"):
        await fetch_latest(fetch, "https://yts.gg/rss", 50)


def test_page_limit():
    assert PAGE_LIMIT == 50


# --- catálogo (browse) ----------------------------------------------------

def test_constantes_del_catalogo():
    assert BROWSE_PAGE_SIZE == 20
    assert MAX_QUERY_LEN == 100
    assert MAX_PAGE == 500
    assert QUALITIES == ("all", "720p", "1080p", "2160p", "3D")
    assert SORTS == ("date_added", "rating", "seeds", "year", "title")
    assert GENRES[0] == "all" and "Sci-Fi" in GENRES


def test_validate_browse_por_defecto():
    assert validate_browse({}) == {
        "q": "",
        "quality": "all",
        "genre": "all",
        "min_rating": 0,
        "sort": "date_added",
        "page": 1,
    }


def test_validate_browse_normaliza():
    assert validate_browse(
        {
            "q": "  the matrix  ",
            "quality": "1080p",
            "genre": "Sci-Fi",
            "min_rating": "7",
            "sort": "title",
            "page": "3",
        }
    ) == {
        "q": "the matrix",
        "quality": "1080p",
        "genre": "Sci-Fi",
        "min_rating": 7,
        "sort": "title",
        "page": 3,
    }


@pytest.mark.parametrize(
    "params,field",
    [
        ({"quality": "4K"}, "quality"),
        ({"genre": "Nope"}, "genre"),
        ({"min_rating": "10"}, "min_rating"),
        ({"min_rating": "x"}, "min_rating"),
        ({"page": "0"}, "page"),
        ({"page": str(MAX_PAGE + 1)}, "page"),
        ({"page": "x"}, "page"),
        ({"sort": "x"}, "sort"),
        ({"q": "a" * (MAX_QUERY_LEN + 1)}, "q"),
    ],
)
def test_validate_browse_invalidos(params, field):
    with pytest.raises(ValueError, match=f"^{field}:"):
        validate_browse(params)


def test_browse_url_por_defecto_sin_filtros():
    url = browse_url("https://yts.gg/rss", validate_browse({}))
    assert url == (
        "https://yts.gg/api/v2/list_movies.json?limit=20&page=1"
        "&sort_by=date_added&order_by=desc"
    )
    assert "query_term" not in url
    assert "quality" not in url
    assert "genre" not in url
    assert "minimum_rating" not in url


def test_browse_url_con_filtros_y_orden_asc():
    url = browse_url(
        "https://yts.gg",
        validate_browse(
            {"q": "the matrix", "genre": "Sci-Fi", "min_rating": "7", "sort": "title"}
        ),
    )
    assert url.startswith("https://yts.gg/api/v2/list_movies.json?")
    assert "limit=20&page=1" in url
    assert "sort_by=title&order_by=asc" in url
    assert "query_term=the%20matrix" in url
    assert "genre=Sci-Fi" in url
    assert "minimum_rating=7" in url


def _browse_page(movies, movie_count):
    return json.dumps(
        {"status": "ok", "data": {"movie_count": movie_count, "movies": movies}}
    ).encode("utf-8")


async def test_browse_interpreta_la_pagina():
    calls = []
    movie = _movie(torrents=[dict(TORRENT_720), dict(TORRENT_1080)])
    otra = _movie(
        id=2,
        title_long="Otra (2000)",
        torrents=[
            dict(
                TORRENT_1080,
                hash="F" * 40,
                url="https://yts.gg/torrent/download/" + "F" * 40,
            )
        ],
    )
    page = _browse_page([movie, otra], movie_count=77674)

    async def fetch(url):
        calls.append(url)
        return page

    result = await browse(fetch, "https://yts.gg", validate_browse({}))
    assert calls == [
        "https://yts.gg/api/v2/list_movies.json?limit=20&page=1"
        "&sort_by=date_added&order_by=desc"
    ]
    assert result["movie_count"] == 77674
    assert result["page"] == 1
    assert result["page_size"] == BROWSE_PAGE_SIZE
    assert len(result["items"]) == 2
    assert [item["guid"] for item in result["items"]] == ["yts:79016", "yts:2"]
    first = result["items"][0]
    assert [v["quality"] for v in first["versions"]] == ["720p", "1080p"]


async def test_browse_status_error():
    async def fetch(url):
        return b'{"status": "error", "data": {}}'

    with pytest.raises(YtsError):
        await browse(fetch, "https://yts.gg", validate_browse({}))


async def test_browse_pagina_mas_alla_del_final():
    async def fetch(url):
        return _browse_page([], movie_count=77674)

    result = await browse(fetch, "https://yts.gg", validate_browse({"page": "500"}))
    assert result["items"] == []
    assert result["movie_count"] == 77674
