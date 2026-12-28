"""Pruebas del módulo rss."""

import asyncio
import json
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime

import pytest

import orxata.rss as rss_module
from orxata.film import FilmLookup, FilmNotFound
from orxata.rss import (
    BROWSE_LINKS_LIMIT,
    FEED_DEFAULTS,
    INTERVAL_RANGE_MIN,
    MAX_CONCURRENT_CARDS,
    MAX_ITEMS_RANGE,
    SEEN_KEEP_DAYS,
    FeedItem,
    RssError,
    RssPoller,
    feed_kind,
    parse_feed,
    public_id,
    rule_matches,
    stamp_added,
    validate_feed_settings,
    validate_rule,
)
from orxata.store import Store
from orxata.tmdb import TmdbToImdb

PUBDATE = "Mon, 06 Oct 2025 10:00:00 GMT"
PUB_TS = int(parsedate_to_datetime(PUBDATE).timestamp())
ISO = "2025-10-06T10:00:00Z"
ISO_TS = int(datetime(2025, 10, 6, 10, 0, tzinfo=timezone.utc).timestamp())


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


def _rule(**overrides):
    data = {
        "name": "regla",
        "feed_id": None,
        "include": "foo",
        "exclude": "",
        "kind": "puntual",
        "share_sub": None,
        "move_to": None,
        "enabled": True,
    }
    data.update(overrides)
    return data


def _collector():
    calls = []

    async def add(link, rule):
        calls.append((link, rule))

    return calls, add


def _rss(item_xml):
    return (
        '<?xml version="1.0" encoding="UTF-8"?>'
        '<rss version="2.0"><channel><title>Feed</title>'
        f"{item_xml}</channel></rss>"
    ).encode("utf-8")


RSS_TORZNAB = (
    '<?xml version="1.0" encoding="UTF-8"?>'
    '<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">'
    "<channel><item><title>Torznab</title><guid>g-t</guid>"
    '<torznab:attr name="magneturl" value="magnet:?xt=urn:btih:torznab"/>'
    "</item></channel></rss>"
).encode("utf-8")

ATOM = (
    '<?xml version="1.0" encoding="UTF-8"?>'
    '<feed xmlns="http://www.w3.org/2005/Atom">'
    "<entry><id>a1</id><title>Atom uno</title>"
    '<link rel="enclosure" href="magnet:?xt=urn:btih:atom"/>'
    f"<updated>{ISO}</updated></entry></feed>"
).encode("utf-8")


# --- parse_feed -----------------------------------------------------------

def test_parse_rss_los_tres_links_y_fecha():
    xml = (
        '<?xml version="1.0" encoding="UTF-8"?>'
        '<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">'
        "<channel>"
        "<item><title>Enclosure</title><guid>g1</guid>"
        '<enclosure url="http://x/a.torrent"'
        ' type="application/x-bittorrent" length="1"/>'
        f"<pubDate>{PUBDATE}</pubDate></item>"
        "<item><title>Torznab</title><guid>g2</guid>"
        '<torznab:attr name="magneturl" value="magnet:?xt=1"/></item>'
        "<item><title>Enlace</title><guid>g3</guid>"
        "<link>http://x/b.torrent</link></item>"
        "</channel></rss>"
    ).encode("utf-8")
    item1, item2, item3 = parse_feed(xml)
    assert (item1.guid, item1.link, item1.published) == (
        "g1",
        "http://x/a.torrent",
        PUB_TS,
    )
    assert item2.link == "magnet:?xt=1"
    assert item3.link == "http://x/b.torrent"
    assert item3.published is None


def test_parse_rss_torznab_magneturl():
    (item,) = parse_feed(RSS_TORZNAB)
    assert item.link == "magnet:?xt=urn:btih:torznab"
    assert item.guid == "g-t"


def test_parse_rss_prefiere_enclosure_bittorrent_sobre_link():
    xml = _rss(
        "<item><title>X</title>"
        '<enclosure url="http://x/a.torrent" type="application/x-bittorrent"/>'
        "<link>http://x/pagina</link></item>"
    )
    assert parse_feed(xml)[0].link == "http://x/a.torrent"


def test_parse_rss_guid_cae_a_link_y_descarta_sin_link():
    xml = _rss("<item><title>T</title><link>http://x/l</link></item>")
    assert parse_feed(xml)[0].guid == "http://x/l"
    xml2 = _rss("<item><title>Solo titulo</title></item>")
    assert parse_feed(xml2) == []


def test_parse_atom_enclosure_y_fecha():
    (item,) = parse_feed(ATOM)
    assert item == FeedItem(
        guid="a1", title="Atom uno", link="magnet:?xt=urn:btih:atom", published=ISO_TS
    )


def test_parse_rechaza_doctype():
    xml = (
        '<?xml version="1.0"?>'
        '<!DOCTYPE rss [<!ENTITY x "y">]><rss><channel/></rss>'
    ).encode("utf-8")
    with pytest.raises(RssError, match="DOCTYPE/ENTITY"):
        parse_feed(xml)


def test_parse_xml_roto():
    with pytest.raises(RssError, match="XML válido"):
        parse_feed(b"<rss><channel><item>")


def test_rule_matches_include_y_exclude():
    rule = {"include": "foo.*1080p", "exclude": "", "enabled": True}
    assert rule_matches(rule, "Foo S01 1080p") is True
    con_exclude = {"include": "foo.*1080p", "exclude": "x265", "enabled": True}
    assert rule_matches(con_exclude, "Foo 1080p x265") is False
    inactiva = {"include": "foo", "exclude": "", "enabled": False}
    assert rule_matches(inactiva, "foo") is False


def test_validate_rule_normaliza():
    assert validate_rule({"name": "N", "include": "foo", "kind": "puntual"}) == {
        "name": "N",
        "feed_id": None,
        "include": "foo",
        "exclude": "",
        "kind": "puntual",
        "share_sub": None,
        "move_to": None,
        "enabled": True,
    }


# --- kind y ajustes del feed ---------------------------------------------

def test_feed_kind_y_defaults():
    assert feed_kind("https://yts.gg/rss") == "yts"
    assert feed_kind("https://xbytesv2.li/rss/1.x") == "rss"
    assert FEED_DEFAULTS["rss"] == {"max_items": 100, "interval_min": 60}
    assert FEED_DEFAULTS["yts"] == {"max_items": 200, "interval_min": 1440}


def test_validate_feed_settings_ok_y_rangos():
    assert validate_feed_settings({"max_items": 50}) == {"max_items": 50}
    assert validate_feed_settings({"interval_min": 60}) == {"interval_min": 60}
    assert validate_feed_settings({}) == {}
    assert MAX_ITEMS_RANGE == (10, 500)
    assert INTERVAL_RANGE_MIN == (15, 10080)


@pytest.mark.parametrize(
    "fields",
    [
        {"max_items": 5},
        {"max_items": 501},
        {"interval_min": 10},
        {"interval_min": 10081},
        {"max_items": True},
        {"interval_min": "60"},
    ],
)
def test_validate_feed_settings_invalidos(fields):
    with pytest.raises(ValueError):
        validate_feed_settings(fields)


# --- fecha de alta (stamp_added) -----------------------------------------

def test_stamp_added_conserva_el_de_stored():
    items = [{"guid": "g1", "published": 500}]
    stored = [{"guid": "g1", "added": 111}]
    result = stamp_added(items, stored, 999)
    assert result[0]["added"] == 111
    assert "added" not in items[0]  # no se modifica la entrada


def test_stamp_added_stored_sin_added_usa_published_o_now():
    stored = [{"guid": "g1"}, {"guid": "g2"}]
    items = [{"guid": "g1", "published": 500}, {"guid": "g2", "published": None}]
    result = stamp_added(items, stored, 999)
    assert [item["added"] for item in result] == [500, 999]


def test_stamp_added_primera_lectura_usa_published_si_no_es_futuro():
    items = [{"guid": "g1", "published": 500}, {"guid": "g2", "published": 2000}]
    result = stamp_added(items, [], 1000)
    assert [item["added"] for item in result] == [500, 1000]


def test_stamp_added_no_estaba_con_stored_usa_now():
    stored = [{"guid": "otro", "added": 1}]
    items = [{"guid": "g1", "published": 500}]
    assert stamp_added(items, stored, 999)[0]["added"] == 999


# --- is_due / poll_all ----------------------------------------------------

async def test_is_due_y_force(store):
    ahora, advance = _clock(10_000.0)
    leido = store.add_feed("http://a/feed", "A")
    store.update_feed(leido["id"], last_checked=int(ahora()) - 600)
    nuevo = store.add_feed("http://b/feed", "B")
    assert nuevo["last_checked"] is None

    vistas = []
    xml = _rss("<item><title>X</title><guid>g</guid><link>magnet:?xt=1</link></item>")

    async def fetch(url):
        vistas.append(url)
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert poller.is_due(store.list_feeds()[0]) is False
    assert await poller.poll_all() == 0
    assert vistas == ["http://b/feed"]  # solo el nunca leído

    vistas.clear()
    await poller.poll_all(force=True)
    assert sorted(vistas) == ["http://a/feed", "http://b/feed"]


# --- primera y segunda lectura -------------------------------------------

async def test_primera_lectura_no_añade_y_marca_vistos(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid>"
        "<link>magnet:?xt=urn:btih:1</link></item>"
    )
    calls, add = _collector()

    async def fetch(url):
        return xml

    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0)
    assert await poller.poll_all() == 0
    assert calls == []
    assert store.is_seen(feed["id"], "g1") is True


async def test_segunda_lectura_añade_solo_lo_nuevo(store):
    store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    ahora, advance = _clock()
    primera = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
    )
    segunda = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
        "<item><title>Foo S02 1080p</title><guid>g2</guid>"
        "<link>magnet:?xt=2</link></item>"
        "<item><title>Otro</title><guid>g3</guid><link>magnet:?xt=3</link></item>"
    )
    respuestas = [primera, segunda]
    calls, add = _collector()

    async def fetch(url):
        return respuestas.pop(0)

    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_all()
    advance(3601)
    assert await poller.poll_all() == 1
    assert calls == [("magnet:?xt=2", store.list_rules()[0])]


async def test_poll_feed_guarda_added_y_last_items_lo_expone(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, advance = _clock(1_000_000.0)
    primera = _rss(
        "<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link>"
        f"<pubDate>{PUBDATE}</pubDate></item>"
    )
    segunda = _rss(
        "<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link>"
        f"<pubDate>{PUBDATE}</pubDate></item>"
        "<item><title>Bar</title><guid>g2</guid><link>magnet:?xt=2</link></item>"
    )
    respuestas = [primera, segunda]
    calls, add = _collector()

    async def fetch(url):
        return respuestas.pop(0)

    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_all()
    guardados = store.feed_items(feed["id"])
    assert all(isinstance(item["added"], int) for item in guardados)
    g1_added = next(item["added"] for item in guardados if item["guid"] == "g1")

    advance(3601)
    await poller.poll_all()
    por_guid = {item["guid"]: item for item in store.feed_items(feed["id"])}
    assert por_guid["g1"]["added"] == g1_added  # se conserva el de la primera lectura
    assert por_guid["g2"]["added"] == int(ahora())  # nuevo: la fecha de alta es ahora

    items = {item["guid"]: item for item in poller.last_items(feed["id"])}
    assert items[public_id("g2")]["added"] == por_guid["g2"]["added"]
    assert isinstance(items[public_id("g1")]["added"], int)


async def test_add_que_falla_no_marca_y_reintenta(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    ahora, advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
    )

    async def add_falla(link, rule):
        raise RuntimeError("no se pudo añadir")

    async def fetch(url):
        return xml

    poller = RssPoller(store, fetch, add_falla, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0
    assert store.is_seen(feed["id"], "g1") is False
    assert store.list_feeds()[0]["last_error"] == "no se pudo añadir"

    calls, add_ok = _collector()
    poller._add = add_ok  # noqa: SLF001 - se cambia el falso entre sondeos
    advance(3601)
    assert await poller.poll_all() == 1
    assert calls == [("magnet:?xt=1", store.list_rules()[0])]
    assert store.is_seen(feed["id"], "g1") is True
    assert store.list_feeds()[0]["last_error"] is None


async def test_fallo_de_fetch_no_impide_siguiente(store):
    roto = store.add_feed("http://a/feed", "A")
    bueno = store.add_feed("http://b/feed", "B")
    ahora, _advance = _clock()
    store.update_feed(roto["id"], last_checked=int(ahora()))
    store.update_feed(bueno["id"], last_checked=int(ahora()))
    store.add_rule(_rule())
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
    )
    calls, add = _collector()

    async def fetch(url):
        if url == "http://a/feed":
            raise RssError("sin conexión")
        return xml

    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_all(force=True) == 1
    feeds = {feed["url"]: feed for feed in store.list_feeds()}
    assert feeds["http://a/feed"]["last_error"] == "sin conexión"
    assert feeds["http://b/feed"]["last_error"] is None


async def test_regla_de_otro_feed_no_se_aplica(store):
    feed1 = store.add_feed("http://a/feed", "A")
    feed2 = store.add_feed("http://b/feed", "B")
    ahora, _advance = _clock()
    store.update_feed(feed1["id"], last_checked=int(ahora()))
    store.add_rule(_rule(feed_id=feed2["id"]))
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
    )
    calls, add = _collector()

    async def fetch(url):
        return xml

    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0
    assert calls == []
    assert store.is_seen(feed1["id"], "g1") is True


# --- last_items y errores ------------------------------------------------

async def test_last_items_lleva_meta_sin_link_y_guid_opaco(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    xml = _rss(
        "<item><title>Foo</title><guid>g1</guid>"
        "<link>magnet:?xt=urn:btih:1</link>"
        "<contentlength>639690506</contentlength><category>TV</category></item>"
    )

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 1

    (item,) = poller.last_items(feed["id"])
    assert item["guid"] == public_id("g1")
    assert "link" not in item
    assert item["meta"]["size"] == 639690506
    assert item["meta"]["category"] == "TV"


async def test_add_que_falla_limpia_la_url_en_el_error(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    xml = _rss("<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link></item>")

    async def add_falla(link, rule):
        raise RuntimeError(
            "Error HTTP 403 al descargar "
            "https://xbytesv2.li/torrent/download/69136.0123abcd"
        )

    async def fetch(url):
        return xml

    poller = RssPoller(store, fetch, add_falla, clock=ahora)
    await poller.poll_feed(store.list_feeds()[0])

    error = store.list_feeds()[0]["last_error"]
    assert "Error HTTP 403" in error
    assert "0123abcd" not in error
    assert "xbytesv2.li" not in error
    assert "el enlace" in error


async def test_fallo_de_lectura_limpia_la_url_y_no_reintenta(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, _advance = _clock(1_000_000.0)
    store.update_feed(feed["id"], last_checked=int(ahora()) - 3600)
    vistas = []

    async def fetch(url):
        vistas.append(url)
        raise RuntimeError("Error HTTP 500 en https://tracker.example/feed?passkey=secreto")

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0

    actualizado = store.list_feeds()[0]
    assert "secreto" not in actualizado["last_error"]
    assert "el enlace" in actualizado["last_error"]
    assert actualizado["last_checked"] == int(ahora())
    assert poller.is_due(actualizado) is False

    vistas.clear()
    assert await poller.poll_all() == 0
    assert vistas == []  # un fallo de lectura no reintenta cada minuto


async def test_fallo_de_lectura_en_yts_limpia_la_url(store):
    feed = store.add_feed(
        "https://yts.gg/rss", "YTS", kind="yts", max_items=200, interval_min=1440
    )
    ahora, _advance = _clock(1_000_000.0)
    store.update_feed(feed["id"], last_checked=int(ahora()) - 60)

    async def fetch(url):
        raise RuntimeError(
            "Error HTTP 503 en https://yts.gg/api/v2/list_movies.json?key=secreto"
        )

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0

    actualizado = store.list_feeds()[0]
    assert "secreto" not in actualizado["last_error"]
    assert "el enlace" in actualizado["last_error"]
    assert actualizado["last_checked"] == int(ahora())


async def test_add_que_falla_en_yts_limpia_la_url(store):
    feed = store.add_feed(
        "https://yts.gg/rss", "YTS", kind="yts", max_items=200, interval_min=1440
    )
    store.add_rule(_rule(include="Peli"))
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    page = _yts_page(
        [_yts_movie(1, "Peli (2000)", [_yts_torrent("1080p", "web", "A" * 40)])]
    )

    async def add_falla(link, rule):
        raise RuntimeError(
            "Error HTTP 403 al descargar https://yts.gg/torrent/download/secreto"
        )

    async def fetch(url):
        return page

    poller = RssPoller(store, fetch, add_falla, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0

    error = store.list_feeds()[0]["last_error"]
    assert "secreto" not in error
    assert "el enlace" in error


# --- pósters --------------------------------------------------------------

async def test_posters_completa_sin_pisar_la_imagen(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(
        "<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link>"
        '<description><![CDATA[<a href="https://www.imdb.com/title/tt10982034/">x</a>]]>'
        "</description></item>"
        "<item><title>Bar</title><guid>g2</guid><link>magnet:?xt=2</link>"
        '<enclosure url="http://x/cover.jpg" type="image/jpeg"/>'
        '<description><![CDATA[<a href="https://www.imdb.com/title/tt0000001/">x</a>]]>'
        "</description></item>"
    )
    requested = []

    async def posters(ids):
        requested.extend(ids)
        return {"tt10982034": {"image": "http://cdn/p.jpg", "title": "Trying", "year": 2020}}

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, posters=posters)
    assert await poller.poll_all() == 0  # primera lectura: no añade, pero pinta
    assert requested == ["tt10982034"]
    items = {item["guid"]: item for item in poller.last_items(feed["id"])}
    assert items[public_id("g1")]["meta"]["image"] == "http://cdn/p.jpg"
    assert items[public_id("g1")]["meta"]["poster_source"] == "imdb"
    assert items[public_id("g1")]["meta"]["imdb_title"] == "Trying"
    assert items[public_id("g2")]["meta"]["image"] == "http://x/cover.jpg"
    assert "poster_source" not in items[public_id("g2")]["meta"]


async def test_posters_que_falla_no_tumba_el_sondeo(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    store.add_rule(_rule())
    xml = _rss(
        "<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link>"
        '<description><![CDATA[<a href="https://www.imdb.com/title/tt10982034/">x</a>]]>'
        "</description></item>"
    )

    async def posters(ids):
        raise RuntimeError("sin IMDb")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora, posters=posters)
    assert await poller.poll_feed(store.list_feeds()[0]) == 1
    (item,) = poller.last_items(feed["id"])
    assert "image" not in item["meta"]


# --- fetch_item -----------------------------------------------------------

async def test_fetch_item_magnet_torrent_y_desconocido(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))
    store.add_rule(_rule())
    xml = _rss(
        "<item><title>Foo</title><guid>m</guid><link>magnet:?xt=1</link></item>"
        "<item><title>Bar</title><guid>t</guid><link>http://x/a.torrent</link></item>"
    )
    fetched = []

    async def fetch(url):
        fetched.append(url)
        if url == "http://x/a.torrent":
            return b"torrent"
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_feed(store.list_feeds()[0])

    fetched.clear()
    assert await poller.fetch_item(feed["id"], public_id("m")) == "magnet:?xt=1"
    assert fetched == []
    assert await poller.fetch_item(feed["id"], public_id("t")) == b"torrent"
    assert fetched == ["http://x/a.torrent"]
    with pytest.raises(KeyError):
        await poller.fetch_item(feed["id"], public_id("desconocido"))


# --- max_items y persistencia --------------------------------------------

async def test_max_items_sustituye_y_sobrevive_al_reinicio(store):
    feed = store.add_feed("http://a/feed", "A", max_items=4)
    ahora, advance = _clock()
    primera = _rss(
        "<item><title>Uno</title><guid>g1</guid><link>magnet:?xt=1</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:01 GMT</pubDate></item>"
        "<item><title>Dos</title><guid>g2</guid><link>magnet:?xt=2</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:02 GMT</pubDate></item>"
        "<item><title>Tres</title><guid>g3</guid><link>magnet:?xt=3</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:03 GMT</pubDate></item>"
    )
    segunda = _rss(
        "<item><title>Tres</title><guid>g3</guid><link>magnet:?xt=3</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:03 GMT</pubDate></item>"
        "<item><title>Cuatro</title><guid>g4</guid><link>magnet:?xt=4</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:04 GMT</pubDate></item>"
        "<item><title>Cinco</title><guid>g5</guid><link>magnet:?xt=5</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:05 GMT</pubDate></item>"
    )
    respuestas = [primera, segunda]
    calls, add = _collector()

    async def fetch(url):
        return respuestas.pop(0)

    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_all()
    advance(3601)
    await poller.poll_all()

    otro = RssPoller(store, fetch, add, clock=ahora)
    items = otro.last_items(feed["id"])
    assert [item["guid"] for item in items] == [
        public_id("g5"),
        public_id("g4"),
        public_id("g3"),
        public_id("g2"),
    ]


async def test_historico_guarda_lo_que_sale_de_la_ventana(store):
    feed = store.add_feed("http://a/feed", "A", max_items=2)
    ahora, _advance = _clock()
    xml = _rss(
        "<item><title>Uno</title><guid>g1</guid><link>magnet:?xt=1</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:01 GMT</pubDate></item>"
        "<item><title>Dos</title><guid>g2</guid><link>magnet:?xt=2</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:02 GMT</pubDate></item>"
        "<item><title>Tres</title><guid>g3</guid><link>magnet:?xt=3</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:03 GMT</pubDate></item>"
        "<item><title>Cuatro</title><guid>g4</guid><link>magnet:?xt=4</link>"
        "<pubDate>Mon, 06 Oct 2025 10:00:04 GMT</pubDate></item>"
    )

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_feed(store.list_feeds()[0])

    # La lista visible mantiene el tope; el histórico conserva las cuatro.
    assert [item["guid"] for item in poller.last_items(feed["id"])] == [
        public_id("g4"),
        public_id("g3"),
    ]
    history = poller.history_items(feed["id"])
    assert history["total"] == 4
    assert history["unread_count"] == 4
    assert [item["guid"] for item in history["items"]] == [
        public_id("g4"),
        public_id("g3"),
        public_id("g2"),
        public_id("g1"),
    ]

    # La segunda página vuelve a traer lo antiguo y se puede descargar.
    page = poller.history_items(feed["id"], offset=2, limit=2)
    assert page["total"] == 4
    assert [item["guid"] for item in page["items"]] == [public_id("g2"), public_id("g1")]
    assert (
        await poller.fetch_item(feed["id"], public_id("g1")) == "magnet:?xt=1"
    )

    # Marcar una entrada antigua como leída no toca las demás.
    left = poller.mark_read(feed["id"], [public_id("g1")], int(ahora()))
    assert left == 3
    by_guid = {item["guid"]: item for item in poller.history_items(feed["id"])["items"]}
    assert by_guid[public_id("g1")]["read"] is True
    assert by_guid[public_id("g4")]["read"] is False
    assert poller.mark_all_read(feed["id"], int(ahora())) == 0
    assert poller.history_items(feed["id"])["unread_count"] == 0


async def test_poll_all_poda_vistos_mas_antiguos(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, _advance = _clock(1_000_000.0)
    viejo = int(ahora()) - SEEN_KEEP_DAYS * 86400 - 1
    store.mark_seen(feed["id"], ["viejo"], viejo)
    xml = _rss("<item><title>X</title><guid>g</guid><link>magnet:?xt=1</link></item>")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_all()
    assert store.is_seen(feed["id"], "viejo") is False
    assert store.is_seen(feed["id"], "g") is True


async def test_elemento_visto_hace_90_dias_que_sigue_en_la_lista_no_caduca(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule(include="Foo"))
    ahora, advance = _clock(1_000_000.0)
    viejo = int(ahora()) - (SEEN_KEEP_DAYS + 1) * 86400
    store.update_feed(feed["id"], last_checked=int(ahora()))
    item = {
        "guid": "g1",
        "title": "Foo 1080p",
        "link": "magnet:?xt=1",
        "published": viejo,
        "added": viejo,
    }
    store.save_feed_items(feed["id"], [item])
    store.save_feed_history(feed["id"], [item], viejo)
    store.mark_seen(feed["id"], ["g1"], viejo)
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid>"
        "<link>magnet:?xt=1</link></item>"
    )

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    advance(3601)
    assert await poller.poll_all(force=True) == 0
    assert calls == []
    assert store.is_seen(feed["id"], "g1") is True


async def test_poll_feed_si_se_borra_durante_la_lectura_no_escribe(store):
    feed = store.add_feed("http://a/feed", "A")
    ahora, _advance = _clock(1_000_000.0)
    xml = _rss(
        "<item><title>Foo</title><guid>g1</guid><link>magnet:?xt=1</link></item>"
    )

    async def fetch(url):
        store.delete_feed(feed["id"])
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(feed) == 0
    assert calls == []
    assert store.list_feeds() == []


async def test_poll_all_sigue_si_un_feed_se_borra_al_sondeando(store):
    borrado = store.add_feed("http://a/feed", "A")
    bueno = store.add_feed("http://b/feed", "B")
    store.add_rule(_rule(include="Foo"))
    ahora, _advance = _clock(1_000_000.0)
    store.update_feed(borrado["id"], last_checked=int(ahora()))
    store.update_feed(bueno["id"], last_checked=int(ahora()))
    viejo = int(ahora()) - SEEN_KEEP_DAYS * 86400 - 1
    store.mark_seen(bueno["id"], ["viejo"], viejo)
    xml = _rss(
        "<item><title>Foo 1080p</title><guid>g1</guid>"
        "<link>magnet:?xt=1</link></item>"
    )

    async def fetch(url):
        if url == "http://a/feed":
            store.delete_feed(borrado["id"])
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_all(force=True) == 1
    assert calls == [("magnet:?xt=1", store.list_rules()[0])]
    assert store.is_seen(bueno["id"], "g1") is True
    assert store.is_seen(bueno["id"], "viejo") is False


# --- YTS ------------------------------------------------------------------


def _yts_torrent(quality, type_, hash_, codec="x264", size=800000000, seed=1):
    return {
        "url": f"https://yts.gg/torrent/download/{hash_}",
        "hash": hash_,
        "quality": quality,
        "type": type_,
        "is_repack": "0",
        "video_codec": codec,
        "bit_depth": "8",
        "audio_channels": "2.0",
        "seeds": seed,
        "peers": 0,
        "size": "800 MB",
        "size_bytes": size,
        "date_uploaded_unix": 1791662226,
    }


def _yts_movie(mid, title_long, torrents):
    return {
        "id": mid,
        "url": f"https://yts.gg/movies/m{mid}",
        "imdb_code": "tt0044072",
        "title": title_long,
        "title_long": title_long,
        "year": 1951,
        "rating": 7.4,
        "runtime": 85,
        "genres": ["Action"],
        "summary": "Sinopsis de ejemplo suficientemente larga para el meta.",
        "yt_trailer_code": "",
        "language": "en",
        "mpa_rating": "Approved",
        "medium_cover_image": "https://yts.gg/cover.jpg",
        "torrents": torrents,
        "date_uploaded_unix": 1791662226,
    }


def _yts_page(movies):
    return json.dumps(
        {"status": "ok", "data": {"movie_count": 2, "movies": movies}}
    ).encode("utf-8")


async def test_yts_versiones_y_fetch_item(store):
    feed = store.add_feed(
        "https://yts.gg/rss", "YTS", kind="yts", max_items=200, interval_min=1440
    )
    store.add_rule(_rule(include="1080p"))
    ahora, advance = _clock()

    h720 = "B" * 40
    h1080 = "C" * 40
    primera = _yts_page(
        [  # película ya vista, solo 720p
            _yts_movie(1, "Vieja (1950)", [_yts_torrent("720p", "bluray", "A" * 40)])
        ]
    )
    nueva = _yts_movie(
        2,
        "Nueva (1951)",
        [_yts_torrent("720p", "bluray", h720), _yts_torrent("1080p", "web", h1080)],
    )
    segunda = _yts_page([nueva])
    respuestas = [primera, segunda]

    async def fetch(url):
        if url == f"https://yts.gg/torrent/download/{h1080}":
            return b"torrent1080"
        return respuestas.pop(0)

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_all() == 0  # primera lectura
    advance(1440 * 60 + 1)
    assert await poller.poll_all() == 1
    assert calls == [(f"https://yts.gg/torrent/download/{h1080}", store.list_rules()[0])]

    items = poller.last_items(feed["id"])
    assert all("link" not in item for item in items)
    assert all("link" not in v for item in items for v in item.get("versions", []))
    nueva_item = next(item for item in items if item["guid"] == public_id("yts:2"))
    assert nueva_item["meta"]["genres"] == ["Action"]
    assert nueva_item["meta"]["year"] == 1951
    assert [v["quality"] for v in nueva_item["versions"]] == ["720p", "1080p"]

    assert (
        await poller.fetch_item(feed["id"], public_id(f"yts:{h1080.lower()}"))
        == b"torrent1080"
    )
    with pytest.raises(KeyError):
        await poller.fetch_item(feed["id"], public_id("yts:2"))


async def test_yts_guarda_la_version_con_su_guid(store):
    feed = store.add_feed("https://yts.gg/rss", "YTS", kind="yts")
    ahora, _advance = _clock()
    h = "D" * 40
    page = _yts_page([_yts_movie(9, "Peli (2000)", [_yts_torrent("2160p", "bluray", h)])])

    async def fetch(url):
        return page

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    await poller.poll_all()
    (item,) = poller.last_items(feed["id"])
    assert item["guid"] == public_id("yts:9")
    assert item["versions"][0]["guid"] == public_id(f"yts:{h.lower()}")


async def test_yts_no_baja_dos_veces_la_misma_pelicula(store):
    feed = store.add_feed(
        "https://yts.gg/rss", "YTS", kind="yts", max_items=200, interval_min=1440
    )
    store.add_rule(_rule(include="Peli"))
    ahora, _advance = _clock()
    store.update_feed(feed["id"], last_checked=int(ahora()))

    h720 = "B" * 40
    h1080 = "C" * 40
    primera = _yts_page(
        [_yts_movie(1, "Peli (2000)", [_yts_torrent("720p", "bluray", h720)])]
    )
    segunda = _yts_page(
        [
            _yts_movie(
                1,
                "Peli (2000)",
                [
                    _yts_torrent("720p", "bluray", h720),
                    _yts_torrent("1080p", "web", h1080),
                ],
            )
        ]
    )
    respuestas = [primera, segunda]

    async def fetch(url):
        return respuestas.pop(0)

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=ahora)
    assert await poller.poll_feed(store.list_feeds()[0]) == 1
    assert calls == [(f"https://yts.gg/torrent/download/{h720}", store.list_rules()[0])]

    # La película ya se bajó: su nueva versión no la vuelve a bajar.
    assert await poller.poll_feed(store.list_feeds()[0]) == 0
    assert len(calls) == 1


# --- catálogo YTS (browse_yts / fetch_yts) --------------------------------


async def test_browse_yts_limite_de_enlaces():
    assert BROWSE_LINKS_LIMIT == 2000


async def test_browse_yts_publica_y_deja_descargar_versiones(store):
    store.add_rule(_rule(include="1080p"))
    h720 = "B" * 40
    h1080 = "C" * 40
    page = _yts_page(
        [
            _yts_movie(
                1,
                "Peli (2000)",
                [_yts_torrent("720p", "bluray", h720), _yts_torrent("1080p", "web", h1080)],
            )
        ]
    )

    async def fetch(url):
        if url.startswith("https://yts.gg/torrent/download/"):
            return b"torrent"
        return page

    calls, add = _collector()
    poller = RssPoller(store, fetch, add)
    result = await poller.browse_yts({})
    assert set(result) == {"items", "movie_count", "page", "page_size"}
    assert result["movie_count"] == 2
    assert result["page"] == 1
    (item,) = result["items"]
    assert "link" not in item
    assert all("link" not in version for version in item["versions"])
    # Ninguna URL de torrent (ni ningún enlace) puede salir de browse_yts.
    salida = json.dumps(result)
    assert "link" not in salida
    assert "yts.gg/torrent" not in salida
    assert h720 not in salida and h1080 not in salida
    # El guid es opaco y matched_rule sale de las reglas que valen para todos.
    assert item["guid"] == public_id("yts:1")
    assert item["matched_rule"] == store.list_rules()[0]["id"]
    version = next(v for v in item["versions"] if v["quality"] == "1080p")
    assert version["guid"] == public_id(f"yts:{h1080.lower()}")
    assert await poller.fetch_yts(version["guid"]) == b"torrent"
    with pytest.raises(KeyError):
        await poller.fetch_yts(public_id("yts:desconocido"))


async def test_browse_yts_olvida_los_enlaces_mas_antiguos(store, monkeypatch):
    monkeypatch.setattr(rss_module, "BROWSE_LINKS_LIMIT", 3)
    hashes = ["A" * 40, "B" * 40, "C" * 40, "D" * 40]
    page = _yts_page(
        [_yts_movie(1, "Peli (2000)", [_yts_torrent("1080p", "web", h) for h in hashes])]
    )

    async def fetch(url):
        return b"torrent" if url.startswith("https://yts.gg/torrent/") else page

    calls, add = _collector()
    poller = RssPoller(store, fetch, add)
    await poller.browse_yts({})
    with pytest.raises(KeyError):
        await poller.fetch_yts(public_id(f"yts:{hashes[0].lower()}"))
    assert await poller.fetch_yts(public_id(f"yts:{hashes[3].lower()}")) == b"torrent"


async def test_browse_yts_deja_pasar_el_valueerror(store):
    calls, add = _collector()
    poller = RssPoller(store, lambda url: None, add)
    with pytest.raises(ValueError, match="quality"):
        await poller.browse_yts({"quality": "4K"})


# --- enriquecimiento TMDB/IMDb -------------------------------------------

def _tmdb_item(guid, tmdb_id, extra=""):
    return (
        f"<item><title>Peli {guid}</title><guid>{guid}</guid>"
        f"<link>magnet:?xt=urn:btih:{guid}</link>"
        '<description><![CDATA[<a href="https://www.themoviedb.org/movie/'
        f'{tmdb_id}">x</a>{extra}]]></description></item>'
    )


def _imdb_item(guid, imdb_id):
    return (
        f"<item><title>Peli {guid}</title><guid>{guid}</guid>"
        f"<link>magnet:?xt=urn:btih:{guid}</link>"
        '<description><![CDATA[<a href="https://www.imdb.com/title/'
        f'{imdb_id}/">x</a>]]></description></item>'
    )


def _card(**overrides):
    card = {
        "plot": "Una sinopsis de IMDb suficientemente larga para la ficha.",
        "genres": ["Drama"],
        "runtime_min": 142,
        "rating": 9.3,
        "title": "Cadena perpetua",
        "year": 1994,
        "poster": "https://cdn.example/p.jpg",
    }
    card.update(overrides)
    return card


async def test_tmdb_sin_imdb_recibe_imdb_poster_y_ficha(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(_tmdb_item("g1", 433))
    pedidos = []
    fichas = []

    async def tmdb(pairs):
        pedidos.append(list(pairs))
        return {("movie", 433): "tt0111161"}

    async def film(imdb_id):
        fichas.append(imdb_id)
        return _card()

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(
        store,
        fetch,
        add,
        clock=lambda: 1000.0,
        tmdb_to_imdb=tmdb,
        film=film,
    )
    await poller.poll_all()
    assert pedidos == [[("movie", 433)]]
    assert fichas == ["tt0111161"]

    (item,) = poller.last_items(feed["id"])
    meta = item["meta"]
    assert meta["tmdb"] == {"kind": "movie", "id": 433}
    assert meta["imdb"] == "tt0111161"
    assert meta["synopsis"] == _card()["plot"]
    assert meta["genres"] == ["Drama"]
    assert meta["runtime"] == 142
    assert meta["rating"] == 9.3
    assert meta["imdb_title"] == "Cadena perpetua"
    assert meta["imdb_year"] == 1994
    assert meta["image"] == "https://cdn.example/p.jpg"
    assert meta["poster_source"] == "imdb"


async def test_guardado_que_ya_no_sale_en_el_feed_recibe_ficha(store):
    # El feed solo devuelve lo reciente: lo guardado antes también se completa.
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xmls = [_rss(_imdb_item("viejo", "tt0111161")), _rss(_imdb_item("nuevo", "tt0068646"))]
    film_ready = []

    async def film(imdb_id):
        if not film_ready:
            raise RuntimeError("IMDb caído")
        return _card(plot=f"Sinopsis de {imdb_id} bastante larga para la ficha.")

    async def fetch(url):
        return xmls.pop(0)

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, film=film)
    await poller.poll_all()
    film_ready.append(True)
    await poller.poll_all(force=True)

    by_guid = {item["guid"]: item["meta"] for item in store.feed_items(feed["id"])}
    assert by_guid["viejo"]["synopsis"].startswith("Sinopsis de tt0111161")
    assert by_guid["nuevo"]["synopsis"].startswith("Sinopsis de tt0068646")


async def test_guardado_con_tmdb_que_ya_no_sale_recibe_imdb_y_poster(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xmls = [_rss(_tmdb_item("viejo", 433)), _rss(_tmdb_item("nuevo", 575))]
    tmdb_ready = []

    async def tmdb(pairs):
        if not tmdb_ready:
            raise RuntimeError("TMDB caído")
        return {pair: f"tt00{pair[1]:05d}" for pair in pairs}

    async def film(imdb_id):
        return _card()

    async def fetch(url):
        return xmls.pop(0)

    calls, add = _collector()
    poller = RssPoller(
        store, fetch, add, clock=lambda: 1000.0, tmdb_to_imdb=tmdb, film=film
    )
    await poller.poll_all()
    tmdb_ready.append(True)
    await poller.poll_all(force=True)

    by_guid = {item["guid"]: item["meta"] for item in store.feed_items(feed["id"])}
    assert by_guid["viejo"]["imdb"] == "tt0000433"
    assert by_guid["viejo"]["image"] == "https://cdn.example/p.jpg"
    assert by_guid["nuevo"]["imdb"] == "tt0000575"


async def test_sinopsis_existente_no_se_pisa_ni_pide_ficha(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    sinopsis = "Una sinopsis larga de sobra para superar el mínimo de cuarenta caracteres."
    xml = _rss(_tmdb_item("g1", 433, extra=f"<br/>{sinopsis}"))
    fichas = []

    async def tmdb(pairs):
        return {("movie", 433): "tt0111161"}

    async def film(imdb_id):
        fichas.append(imdb_id)
        return _card()

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(
        store, fetch, add, clock=lambda: 1000.0, tmdb_to_imdb=tmdb, film=film
    )
    await poller.poll_all()

    (item,) = poller.last_items(feed["id"])
    assert item["meta"]["imdb"] == "tt0111161"
    assert item["meta"]["synopsis"] == sinopsis
    assert fichas == []


async def test_error_de_una_ficha_no_impide_las_demas(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(
        _imdb_item("g1", "tt0111161") + _imdb_item("g2", "tt0068646")
    )
    pedidas = []

    async def film(imdb_id):
        pedidas.append(imdb_id)
        if imdb_id == "tt0111161":
            raise FilmNotFound("IMDb no tiene ficha")
        return _card(plot="Sinopsis de la segunda película que llega bien.")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, film=film)
    await poller.poll_feed(store.list_feeds()[0])
    assert sorted(pedidas) == ["tt0068646", "tt0111161"]

    items = {item["guid"]: item for item in poller.last_items(feed["id"])}
    assert "synopsis" not in items[public_id("g1")]["meta"]
    assert (
        items[public_id("g2")]["meta"]["synopsis"]
        == "Sinopsis de la segunda película que llega bien."
    )


async def test_feed_yts_no_pasa_por_tmdb_ni_ficha(store):
    store.add_feed(
        "https://yts.gg/rss", "YTS", kind="yts", max_items=200, interval_min=1440
    )
    page = _yts_page(
        [_yts_movie(9, "Peli (2000)", [_yts_torrent("1080p", "bluray", "D" * 40)])]
    )
    llamadas = []

    async def tmdb(pairs):
        llamadas.append(("tmdb", list(pairs)))
        return {}

    async def film(imdb_id):
        llamadas.append(("film", imdb_id))
        return _card()

    async def fetch(url):
        return page

    calls, add = _collector()
    poller = RssPoller(
        store, fetch, add, clock=lambda: 1000.0, tmdb_to_imdb=tmdb, film=film
    )
    await poller.poll_all()
    assert llamadas == []


async def test_fichas_como_mucho_4_a_la_vez(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(
        "".join(_imdb_item(f"g{n}", f"tt{n:07d}") for n in range(1, 7))
    )
    activas = 0
    max_activas = 0

    async def film(imdb_id):
        nonlocal activas, max_activas
        activas += 1
        max_activas = max(max_activas, activas)
        try:
            await asyncio.sleep(0)
        finally:
            activas -= 1
        return _card(plot=f"Sinopsis de {imdb_id}")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, film=film)
    await poller.poll_feed(store.list_feeds()[0])
    assert max_activas == MAX_CONCURRENT_CARDS


def _tmdb_html():
    return (
        '<html><body><a href="https://www.imdb.com/title/tt0111161/">x</a>'
        "</body></html>"
    ).encode("utf-8")


def _film_response():
    return json.dumps(
        {
            "data": {
                "title": {
                    "titleText": {"text": "Cadena perpetua"},
                    "releaseYear": {"year": 1994},
                    "plot": {"plotText": {"plainText": "Una sinopsis de IMDb."}},
                    "ratingsSummary": {"aggregateRating": 9.3, "voteCount": 100},
                    "runtime": {"seconds": 8520},
                    "titleGenres": {"genres": [{"genre": {"text": "Drama"}}]},
                    "primaryImage": {"url": "https://cdn.example/p.jpg"},
                }
            }
        }
    ).encode("utf-8")


async def test_segundo_sondeo_no_hace_peticiones_nuevas(store):
    store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    ahora, advance = _clock()
    xml = _rss(_tmdb_item("g1", 433))
    tmdb_calls = 0
    post_calls = 0

    async def fetch(url):
        return xml

    async def tmdb_fetch(url):
        nonlocal tmdb_calls
        tmdb_calls += 1
        return _tmdb_html()

    async def post(url, payload, headers):
        nonlocal post_calls
        post_calls += 1
        return _film_response()

    tmdb = TmdbToImdb(store, tmdb_fetch, clock=ahora)
    film = FilmLookup(store, post, clock=ahora)
    calls, add = _collector()
    poller = RssPoller(
        store,
        fetch,
        add,
        clock=ahora,
        tmdb_to_imdb=tmdb.get_many,
        film=film.get,
    )
    await poller.poll_feed(store.list_feeds()[0])
    assert (tmdb_calls, post_calls) == (1, 1)

    advance(3600)
    await poller.poll_feed(store.list_feeds()[0])
    assert (tmdb_calls, post_calls) == (1, 1)


def _page_item(guid, page_url, extra=""):
    return (
        f"<item><title>Peli {guid}</title><guid>{guid}</guid>"
        f"<link>{page_url}</link>"
        f'<enclosure url="http://x/{guid}.torrent"'
        ' type="application/x-bittorrent"/>'
        f"<description><![CDATA[{extra}]]></description></item>"
    )


async def test_pagina_yts_sin_imdb_completa_el_imdb(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(_page_item("g1", "https://yts.pw/movies/peli-2000"))
    pedidas = []

    async def pagina(urls):
        pedidas.append(list(urls))
        return {"https://yts.pw/movies/peli-2000": "tt0111161"}

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, page_to_imdb=pagina)
    await poller.poll_all()
    assert pedidas == [["https://yts.pw/movies/peli-2000"]]

    (item,) = poller.last_items(feed["id"])
    assert item["meta"]["page"] == "https://yts.pw/movies/peli-2000"
    assert item["meta"]["imdb"] == "tt0111161"


async def test_con_imdb_no_se_pide_la_pagina(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(_page_item("g1", "https://yts.pw/movies/peli-2000", extra="tt0111161"))
    pedidas = []

    async def pagina(urls):
        pedidas.append(list(urls))
        return {}

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, page_to_imdb=pagina)
    await poller.poll_all()
    assert pedidas == []

    (item,) = poller.last_items(feed["id"])
    assert item["meta"]["imdb"] == "tt0111161"


async def test_fallo_del_resolver_de_pagina_no_tumba_el_sondeo(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(_page_item("g1", "https://yts.pw/movies/peli-2000"))

    async def pagina(urls):
        raise RuntimeError("YTS caída")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(store, fetch, add, clock=lambda: 1000.0, page_to_imdb=pagina)
    assert await poller.poll_feed(store.list_feeds()[0]) == 0

    (item,) = poller.last_items(feed["id"])
    assert "imdb" not in item["meta"]
    assert store.list_feeds()[0]["last_error"] is None


async def test_fallo_del_resolver_tmdb_no_tumba_el_sondeo(store):
    feed = store.add_feed("http://a/feed", "A")
    store.add_rule(_rule())
    xml = _rss(_tmdb_item("g1", 433))

    async def tmdb(pairs):
        raise RuntimeError("TMDB caída")

    async def fetch(url):
        return xml

    calls, add = _collector()
    poller = RssPoller(
        store, fetch, add, clock=lambda: 1000.0, tmdb_to_imdb=tmdb
    )
    await poller.poll_feed(store.list_feeds()[0])

    items = poller.last_items(feed["id"])
    assert len(items) == 1
    assert "imdb" not in items[0]["meta"]
    assert store.list_feeds()[0]["last_error"] is None

