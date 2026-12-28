"""Pruebas del módulo feedmeta."""

import time
from xml.etree import ElementTree as ET

from orxata.feedmeta import (
    MIN_ENCLOSURE_BYTES,
    MIN_SYNOPSIS_CHARS,
    item_meta,
    parse_size,
)

# Elemento real de xbytes (UNIT3D); la rsskey del enlace se ha sustituido por
# 0123abcd. Copiado de la muestra, no se lee de disco.
XBYTES_ITEM = """
<item>
    <title>Ciclos (2026/S05E06/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/ING/EAC3+ATMOS 5.1/SUB)</title>
    <category>TV</category>
    <contentlength>639690506</contentlength>
    <link>https://xbytesv2.li/torrent/download/69136.0123abcd</link>
    <guid>69136</guid>
    <description><![CDATA[<p>
        <strong>Name</strong>: Ciclos (2026/S05E06/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/ING/EAC3+ATMOS 5.1/SUB)<br>
        <strong>Category</strong>: TV<br>
        <strong>Type</strong>: Encode<br>
        <strong>Resolution</strong>: 1080p<br>
        <strong>Size</strong>: 610.06 MiB<br>
        <strong>Uploaded</strong>: hace 1 mes<br>
        <strong>Seeders</strong>: 1 |
        <strong>Leechers</strong>: 0 |
        <strong>Completed</strong>: 3<br>
        <strong>Uploader</strong>:
                            Subido por chang02_
        <br>
                            IMDB Link:<a href="https://anon.to?http://www.imdb.com/title/tt10982034"
                                     target="_blank">tt10982034</a><br>
                            TMDB Link: <a href="https://anon.to?https://www.themoviedb.org/tv/98177"
                              target="_blank">98177</a><br>
                            TVDB Link:<a href="https://anon.to?https://www.thetvdb.com/?tab=series&id=375903"
                              target="_blank">375903</a><br>
                                                </p>]]></description>
    <dc:creator xmlns:dc="http://purl.org/dc/elements/1.1/">
                                    Subido por chang02_
                            </dc:creator>
    <pubDate>Fri, 21 Aug 2026 03:16:24 +0200</pubDate>
</item>
"""

XBYTES_DOWNLOAD = "https://xbytesv2.li/torrent/download/69136.0123abcd"

# Elemento de xbytes con <comments> dentro de la descripción (nota interna).
XBYTES_COMMENTS = """
<item>
    <title>El partido (2020/WEB-DL/1080p/ESP/ING/EAC3 2.0/SUB) [Txv2]</title>
    <category>Movies</category>
    <contentlength>8134566017</contentlength>
    <link>https://xbytesv2.li/torrent/download/68142.0123abcd</link>
    <guid>68142</guid>
    <description><![CDATA[<p>
        <strong>Name</strong>: El partido (2020/WEB-DL/1080p/ESP/ING/EAC3 2.0/SUB) [Txv2]<br>
        <strong>Category</strong>: Movies<br>
        <strong>Type</strong>: WEB-DL<br>
        <strong>Resolution</strong>: 1080p<br>
        <strong>Size</strong>: 7.58 GiB<br>
        <strong>Uploaded</strong>: hace 3 meses<br>
        <strong>Seeders</strong>: 1 |
        <strong>Leechers</strong>: 0 |
        <strong>Completed</strong>: 13<br>
        <strong>Uploader</strong>:
                            Subido por F40
        <br>
                            TMDB Link: <a href="https://anon.to?https://www.themoviedb.org/movie/840283"
                              target="_blank">840283</a><br>
        <comments>This is a high quality internal release!</comments>
                            </p>]]></description>
    <dc:creator xmlns:dc="http://purl.org/dc/elements/1.1/">
                                    Subido por F40
                            </dc:creator>
    <pubDate>Mon, 22 Jun 2026 13:14:19 +0200</pubDate>
</item>
"""

XBYTES_COMMENTS_DOWNLOAD = (
    "https://xbytesv2.li/torrent/download/68142.0123abcd"
)

# Elemento real de YTS.GG.
YTS_ITEM = """
<item>
    <title><![CDATA[Casanova '70 (1965) [720p] [BluRay] [YTS.GG-YTS.BZ]]]></title>
    <description><![CDATA[<a href="https://yts.gg/movies/casanova-70-1965"><img src="https://img.yts.gg/assets/images/movies/casanova_70_1965/medium-cover.jpg" alt="Casanova '70 (1965)" /></a><br />IMDB Rating: 6.4/10<br />Genre: Comedy<br />Size: 1.03 GB<br />Runtime: 1hr 53 min<br /><br />The amorous adventures of Andrea Rossi-Colombotti, an army officer who finds pleasure with beautiful women in life-threatening situations.]]></description>
    <link>https://yts.gg/movies/casanova-70-1965</link>
    <guid>https://yts.gg/movies/casanova-70-1965#720p.blu</guid>
    <pubDate>Sat, 10 Oct 2026 01:42:02 +0200</pubDate>
    <enclosure url="https://yts.gg/torrent/download/C6CFE0B3EEFE07EF20954DC6D0F70FCFB624286C" type="application/x-bittorrent" length="10000" />
</item>
"""

YTS_DOWNLOAD = "https://yts.gg/torrent/download/C6CFE0B3EEFE07EF20954DC6D0F70FCFB624286C"

_SYNOPSIS = (
    "The amorous adventures of Andrea Rossi-Colombotti, an army officer who "
    "finds pleasure with beautiful women in life-threatening situations."
)

_HEAD = (
    '<?xml version="1.0" encoding="UTF-8"?>'
    '<rss version="2.0"'
    ' xmlns:dc="http://purl.org/dc/elements/1.1/"'
    ' xmlns:content="http://purl.org/rss/1.0/modules/content/"'
    ' xmlns:media="http://search.yahoo.com/mrss/">'
    "<channel>"
)
_TAIL = "</channel></rss>"


def _item(xml: str):
    root = ET.fromstring(_HEAD + xml + _TAIL)
    return next(root.iter("item"))


def test_xbytes_item_completo():
    meta = item_meta(_item(XBYTES_ITEM), XBYTES_DOWNLOAD)
    assert meta == {
        "size": 639690506,
        "category": "TV",
        "type": "Encode",
        "resolution": "1080p",
        "seeders": 1,
        "leechers": 0,
        "completed": 3,
        "uploader": "chang02_",
        "imdb": "tt10982034",
        "tmdb": {"kind": "tv", "id": 98177},
        "tvdb": 375903,
    }
    assert "image" not in meta
    assert "page" not in meta


def test_xbytes_comments_nota_sin_sinopsis_ni_page():
    meta = item_meta(_item(XBYTES_COMMENTS), XBYTES_COMMENTS_DOWNLOAD)
    assert meta["note"] == "This is a high quality internal release!"
    assert meta["tmdb"] == {"kind": "movie", "id": 840283}
    assert meta["size"] == 8134566017
    assert "imdb" not in meta
    assert "page" not in meta
    assert "synopsis" not in meta


def test_yts_item():
    meta = item_meta(_item(YTS_ITEM), YTS_DOWNLOAD)
    assert meta["image"].endswith("medium-cover.jpg")
    assert meta["page"] == "https://yts.gg/movies/casanova-70-1965"
    assert meta["rating"] == 6.4
    assert meta["genre"] == "Comedy"
    assert meta["runtime"] == "1hr 53 min"
    assert meta["size"] == parse_size("1.03 GB")
    assert meta["resolution"] == "720p"
    assert meta["synopsis"] == _SYNOPSIS
    assert "type" not in meta


def test_media_thumbnail_gana_y_descarta_src_no_http():
    item = _item(
        "<item><title>X 1080p</title>"
        '<media:thumbnail url="https://cdn.example/poster.jpg"/>'
        "<description><![CDATA["
        '<img src="javascript:alert(1)"/><img src="/relativa.jpg"/>'
        "]]></description></item>"
    )
    assert item_meta(item, "https://x/a.torrent")["image"] == (
        "https://cdn.example/poster.jpg"
    )


def test_sin_media_los_src_no_http_se_ignoran():
    item = _item(
        "<item><title>X 1080p</title>"
        "<description><![CDATA["
        '<img src="javascript:alert(1)"/><img src="/relativa.jpg"/>'
        "]]></description></item>"
    )
    assert "image" not in item_meta(item, "https://x/a.torrent")


def test_enclosure_imagen_como_ultimo_recurso():
    item = _item(
        "<item><title>X</title>"
        '<enclosure url="https://x/poster.png" type="image/png"/>'
        "</item>"
    )
    assert item_meta(item, "https://x/a.torrent")["image"] == "https://x/poster.png"


def test_enclosure_pequeno_no_es_size_y_usa_el_campo():
    item = _item(
        "<item><title>X</title>"
        '<enclosure url="https://x/a.torrent"'
        ' type="application/x-bittorrent" length="10000"/>'
        '<description><![CDATA[Size: 700 MB]]></description></item>'
    )
    assert item_meta(item, "https://x/a.torrent")["size"] == parse_size("700 MB")
    assert parse_size("700 MB") > MIN_ENCLOSURE_BYTES


def test_descripcion_vacia_solo_etiquetas():
    item = _item("<item><title>X</title><category>TV</category></item>")
    assert item_meta(item, "https://x/a.torrent") == {"category": "TV"}


def test_sin_nada_devuelve_vacio():
    item = _item("<item><title>X</title></item>")
    assert item_meta(item, "https://x/a.torrent") == {}


def test_sinopsis_ignora_lineas_cortas():
    corta = "Un texto corto."
    assert len(corta) < MIN_SYNOPSIS_CHARS
    item = _item(
        "<item><title>X</title>"
        f"<description><![CDATA[{corta}]]></description></item>"
    )
    assert "synopsis" not in item_meta(item, "https://x/a.torrent")


def test_parse_size_unidades():
    assert parse_size("610.06 MiB") == round(610.06 * 1024**2)
    assert parse_size("1,5 GB") == 1610612736
    assert parse_size("700 MB") == 700 * 1024**2
    assert parse_size("1 KiB") == 1024
    assert parse_size("2 B") == 2


def test_parse_size_invalido():
    assert parse_size("abc") is None
    assert parse_size("12 XB") is None
    assert parse_size("") is None
    assert parse_size("GB") is None


def test_link_vacio_no_tapa_al_siguiente():
    item = _item(
        "<item><title>X</title>"
        "<link/><link>https://tracker.test/pagina</link></item>"
    )
    assert item_meta(item, "https://x/a.torrent")["page"] == (
        "https://tracker.test/pagina"
    )


def test_page_por_ancla_de_la_imagen():
    item = _item(
        "<item><title>X</title><description><![CDATA["
        '<a href="https://tracker.test/t/1"><img src="https://cdn/p.jpg"/></a>'
        "]]></description></item>"
    )
    meta = item_meta(item, "https://x/a.torrent")
    assert meta["page"] == "https://tracker.test/t/1"
    assert meta["image"] == "https://cdn/p.jpg"


def test_page_por_comments_url():
    item = _item(
        "<item><title>X</title>"
        "<comments>https://tracker.test/comments/1</comments></item>"
    )
    assert item_meta(item, "https://x/a.torrent")["page"] == (
        "https://tracker.test/comments/1"
    )


def test_page_quita_el_redirector_anon_to():
    item = _item(
        "<item><title>X</title><description><![CDATA["
        '<a href="https://anon.to?https://tracker.test/t/2">'
        '<img src="https://cdn/p.jpg"/></a>'
        "]]></description></item>"
    )
    assert item_meta(item, "https://x/a.torrent")["page"] == (
        "https://tracker.test/t/2"
    )


def test_link_de_descarga_no_es_page():
    item = _item(
        "<item><title>X</title>"
        "<link>https://xbytesv2.li/torrent/download/69136.0123abcd</link></item>"
    )
    assert "page" not in item_meta(item, "https://otro/a.torrent")


def test_link_con_passkey_no_es_page():
    item = _item(
        "<item><title>X</title>"
        "<link>https://tracker.test/rss?passkey=abc</link></item>"
    )
    assert "page" not in item_meta(item, "https://otro/a.torrent")


def test_imdb_tt_usa_limites_de_palabra():
    item = _item(
        "<item><title>X</title>"
        "<description><![CDATA[att1234567]]></description></item>"
    )
    assert "imdb" not in item_meta(item, "https://x/a.torrent")


def test_descripcion_enorme_no_se_atasca():
    # 200 KB con «thetvdb.com» repetido: la regex acotada no debe tardar.
    relleno = "thetvdb.com" * 20000
    item = _item(
        f"<item><title>X</title>"
        f"<description><![CDATA[{relleno}]]></description></item>"
    )
    started = time.monotonic()
    item_meta(item, "https://x/a.torrent")
    assert time.monotonic() - started < 0.5
