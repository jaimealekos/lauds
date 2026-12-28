"""Lectura de feeds RSS/Atom, reglas de autodescarga y sondeo periódico."""

from __future__ import annotations

import asyncio
import codecs
import hashlib
import logging
import re
import time
import xml.etree.ElementTree as ET
from collections.abc import Awaitable, Callable, Iterable, Mapping
from dataclasses import dataclass, field
from datetime import datetime, timezone
from email.utils import parsedate_to_datetime

from orxata import feedmeta, yts
from orxata.config import KINDS, Config
from orxata.store import Store, StoreError

logger = logging.getLogger(__name__)

SEEN_KEEP_DAYS = 90
SECONDS_PER_MINUTE = 60
SECONDS_PER_DAY = 86400
MAX_CONCURRENT_CARDS = 4  # fichas de IMDb simultáneas como máximo
TMDB_KINDS = ("movie", "tv")  # tipos de TMDB que entiende la ficha

FEED_DEFAULTS = {
    "rss": {"max_items": 100, "interval_min": 60},
    "yts": {"max_items": 200, "interval_min": 1440},
}
MAX_ITEMS_RANGE = (10, 500)
INTERVAL_RANGE_MIN = (15, 10080)  # de 15 min a una semana
BROWSE_LINKS_LIMIT = 2000  # enlaces de versiones del catálogo YTS recordados

_ATOM_NS = "{http://www.w3.org/2005/Atom}"
_ATOM_FEED_TAG = f"{_ATOM_NS}feed"
_BITTORRENT_TYPE = "application/x-bittorrent"

# Los mensajes de error pueden llevar la URL del .torrent con la clave del
# tracker; se sustituye cualquier enlace por «el enlace» antes de guardarlos.
_URL_RE = re.compile(r"(https?|magnet):\S+")


def public_id(guid: str) -> str:
    """Identificador opaco de un guid: no expone el enlace con la clave del tracker."""
    return hashlib.sha256(guid.encode()).hexdigest()[:16]


def _strip_urls(message: str) -> str:
    """Sustituye los enlaces de un mensaje por «el enlace»."""
    return _URL_RE.sub("el enlace", message)


@dataclass(frozen=True)
class FeedItem:
    """Elemento de un feed ya interpretado."""

    guid: str
    title: str
    link: str  # URL del .torrent o magnet
    published: int | None
    meta: dict = field(default_factory=dict, compare=False)  # datos para mostrar


class RssError(Exception):
    """Error al interpretar un feed."""


Fetch = Callable[[str], Awaitable[bytes]]
AddFn = Callable[[str, dict], Awaitable[None]]  # (link, rule) → añade; puede lanzar
Posters = Callable[[Iterable[str]], Awaitable[dict[str, dict]]]  # ImdbLookup.get_many
TmdbResolver = Callable[
    [Iterable[tuple[str, int]]], Awaitable[dict[tuple[str, int], str]]
]  # TmdbToImdb.get_many
PageResolver = Callable[[list[str]], Awaitable[dict[str, str]]]  # YtsPageToImdb.get_many
Film = Callable[[str], Awaitable[dict]]  # FilmLookup.get


def _local_name(tag: object) -> object:
    """Nombre local de una etiqueta XML, sin namespace."""
    if isinstance(tag, str) and "}" in tag:
        return tag.rsplit("}", 1)[1]
    return tag


def _text(element: ET.Element | None) -> str | None:
    """Texto de una etiqueta, sin espacios alrededor, o None."""
    if element is None or element.text is None:
        return None
    value = element.text.strip()
    return value or None


def _parse_pubdate(text: str | None) -> int | None:
    """Convierte una fecha RFC 822 en timestamp UTC."""
    if not text:
        return None
    try:
        moment = parsedate_to_datetime(text)
    except (TypeError, ValueError):
        return None
    if moment is None:
        return None
    if moment.tzinfo is None:
        moment = moment.replace(tzinfo=timezone.utc)
    return int(moment.timestamp())


def _parse_iso(text: str | None) -> int | None:
    """Convierte una fecha ISO 8601 (Atom) en timestamp UTC."""
    if not text:
        return None
    try:
        moment = datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError:
        return None
    if moment.tzinfo is None:
        moment = moment.replace(tzinfo=timezone.utc)
    return int(moment.timestamp())


def _rss_link(item: ET.Element) -> str | None:
    """Link de un item RSS por orden de preferencia del contrato."""
    enclosure_torrent = None
    enclosure_any = None
    for enclosure in item.findall("enclosure"):
        url = enclosure.get("url")
        if not url:
            continue
        if enclosure.get("type") == _BITTORRENT_TYPE and enclosure_torrent is None:
            enclosure_torrent = url
        if enclosure_any is None:
            enclosure_any = url
    if enclosure_torrent:
        return enclosure_torrent
    for element in item.iter():
        if _local_name(element.tag) == "attr" and element.get("name") == "magneturl":
            value = element.get("value")
            if value:
                return value
    link = _text(item.find("link"))
    if link:
        return link
    return enclosure_any


def _atom_link(entry: ET.Element) -> str | None:
    """Link de una entry Atom, prefiriendo rel="enclosure"."""
    fallback = None
    for link in entry.findall(f"{_ATOM_NS}link"):
        href = link.get("href")
        if not href:
            continue
        if link.get("rel") == "enclosure":
            return href
        if fallback is None:
            fallback = href
    return fallback


def _parse_rss(root: ET.Element) -> list[FeedItem]:
    items = []
    for item in root.iter("item"):
        link = _rss_link(item)
        if not link:
            continue
        title = _text(item.find("title")) or ""
        guid = _text(item.find("guid")) or link
        published = _parse_pubdate(_text(item.find("pubDate")))
        meta = feedmeta.item_meta(item, link)
        items.append(
            FeedItem(guid=guid, title=title, link=link, published=published, meta=meta)
        )
    return items


def _parse_atom(root: ET.Element) -> list[FeedItem]:
    items = []
    for entry in root.findall(f"{_ATOM_NS}entry"):
        link = _atom_link(entry)
        if not link:
            continue
        title = _text(entry.find(f"{_ATOM_NS}title")) or ""
        guid = _text(entry.find(f"{_ATOM_NS}id")) or link
        published = _parse_iso(
            _text(entry.find(f"{_ATOM_NS}updated"))
            or _text(entry.find(f"{_ATOM_NS}published"))
        )
        items.append(FeedItem(guid=guid, title=title, link=link, published=published))
    return items


def _decode(data: bytes) -> str:
    """Decodifica respetando el BOM; RssError si la codificación no se admite."""
    for bom, encoding in (
        (codecs.BOM_UTF8, "utf-8-sig"),
        (codecs.BOM_UTF16_LE, "utf-16"),
        (codecs.BOM_UTF16_BE, "utf-16"),
    ):
        if data.startswith(bom):
            try:
                return data.decode(encoding)
            except UnicodeDecodeError as exc:
                raise RssError(f"El feed no se puede decodificar: {exc}") from exc
    try:
        return data.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise RssError(f"El feed usa una codificación no soportada: {exc}") from exc


def parse_feed(data: bytes) -> list[FeedItem]:
    """Interpreta un feed RSS 2.0 o Atom; los elementos sin link se descartan."""
    text = _decode(data)
    upper = text.upper()
    if "<!DOCTYPE" in upper or "<!ENTITY" in upper:
        raise RssError("El feed contiene DOCTYPE/ENTITY y se rechaza por seguridad.")
    try:
        root = ET.fromstring(data)
    except ET.ParseError as exc:
        raise RssError(f"El feed no es XML válido: {exc}") from exc
    if root.tag == _ATOM_FEED_TAG:
        return _parse_atom(root)
    return _parse_rss(root)


def _compile(pattern: str, field: str) -> None:
    """Comprueba que el patrón compila; ValueError nombrando el campo si no."""
    try:
        re.compile(pattern, re.IGNORECASE)
    except re.error as exc:
        raise ValueError(f"{field}: expresión regular no válida: {exc}") from exc


def validate_rule(rule: dict) -> dict:
    """Normaliza una Rule; ValueError con el campo inválido."""
    if not isinstance(rule, dict):
        raise ValueError("rule: se esperaba un diccionario")
    name = rule.get("name")
    if not isinstance(name, str) or not name.strip():
        raise ValueError("name: no puede estar vacío")
    include = rule.get("include")
    if not isinstance(include, str):
        raise ValueError("include: se esperaba una expresión regular")
    _compile(include, "include")
    exclude = rule.get("exclude", "")
    if exclude is None:
        exclude = ""
    if not isinstance(exclude, str):
        raise ValueError("exclude: se esperaba una expresión regular")
    _compile(exclude, "exclude")
    kind = rule.get("kind")
    if kind not in KINDS:
        raise ValueError(f"kind: debe ser uno de {KINDS}")
    share_sub = rule.get("share_sub")
    if kind == "compartir" and (not isinstance(share_sub, str) or not share_sub):
        raise ValueError("share_sub: obligatorio cuando kind es compartir")
    enabled = rule.get("enabled", True)
    if not isinstance(enabled, bool):
        raise ValueError("enabled: se esperaba true o false")
    normalized = {
        "name": name,
        "feed_id": rule.get("feed_id"),
        "include": include,
        "exclude": exclude,
        "kind": kind,
        "share_sub": share_sub,
        "move_to": rule.get("move_to"),
        "enabled": enabled,
    }
    if "id" in rule:
        normalized["id"] = rule["id"]
    return normalized


def rule_matches(rule: dict, title: str) -> bool:
    """Indica si una regla activa encaja con el título."""
    if not rule.get("enabled", True):
        return False
    include = rule.get("include", "")
    if not re.search(include, title, re.IGNORECASE):
        return False
    exclude = rule.get("exclude") or ""
    if exclude and re.search(exclude, title, re.IGNORECASE):
        return False
    return True


def stamp_added(items: list[dict], stored: list[dict], now: int) -> list[dict]:
    """Devuelve los elementos con `added` (epoch de alta) puesto, por `guid`.

    - Si el guid ya estaba en `stored` con `added` entero, se conserva.
    - Si estaba sin `added`, `added = published` si es entero, si no `now`.
    - Si no estaba y `stored` está vacío (primera lectura), `added = published`
      si es entero y no posterior a `now`, si no `now` (la primera lectura no
      marca todo como añadido hoy).
    - Si no estaba y `stored` no está vacío, `added = now`.

    No modifica las listas de entrada: copia los dicts.
    """
    previous = {}
    for entry in stored:
        guid = entry.get("guid")
        if guid is not None:
            previous[guid] = entry
    first_read = not stored
    out = []
    for item in items:
        entry = dict(item)
        published = entry.get("published")
        has_published = isinstance(published, int) and not isinstance(published, bool)
        old = previous.get(entry.get("guid"))
        if old is not None:
            previous_added = old.get("added")
            if isinstance(previous_added, int) and not isinstance(previous_added, bool):
                entry["added"] = previous_added
            else:
                entry["added"] = published if has_published else now
        elif first_read and has_published and published <= now:
            entry["added"] = published
        else:
            entry["added"] = now
        out.append(entry)
    return out


def _first_match(rules: list[dict], title: str) -> dict | None:
    """Primera regla que encaja, o None."""
    for rule in rules:
        if rule_matches(rule, title):
            return rule
    return None


def _public_item(item: dict, rules: list[dict]) -> dict:
    """Elemento en la forma pública de `last_items`: guid opaco y sin enlaces."""
    versions = item.get("versions") or []
    rule = _first_match(rules, item["title"])
    matched = rule["id"] if rule is not None else None
    public_versions = []
    for version in versions:
        version_rule = _first_match(rules, version["title"])
        if matched is None and version_rule is not None:
            matched = version_rule["id"]
        public_versions.append(
            {
                "guid": public_id(version["guid"]),
                "quality": version["quality"],
                "source": version["source"],
                "codec": version["codec"],
                "bit_depth": version["bit_depth"],
                "audio": version["audio"],
                "size": version["size"],
                "seeders": version["seeders"],
                "leechers": version["leechers"],
                "published": version["published"],
                "repack": version["repack"],
                "matched_rule": version_rule["id"] if version_rule is not None else None,
            }
        )
    entry = {
        "guid": public_id(item["guid"]),
        "title": item["title"],
        "published": item["published"],
        "added": item.get("added"),
        "matched_rule": matched,
        "meta": dict(item.get("meta") or {}),
    }
    if versions:
        entry["versions"] = public_versions
    return entry


def _tmdb_pair(meta: dict) -> tuple[str, int] | None:
    """Par (tipo, id) de TMDB válido del `meta`, o None si no sirve."""
    if meta.get("imdb"):
        return None
    tmdb = meta.get("tmdb")
    if not isinstance(tmdb, dict):
        return None
    kind = tmdb.get("kind")
    tmdb_id = tmdb.get("id")
    if kind not in TMDB_KINDS or isinstance(tmdb_id, bool):
        return None
    if not isinstance(tmdb_id, int):
        return None
    return kind, tmdb_id


def _apply_card(meta: dict, card: dict) -> None:
    """Copia a `meta` los datos de la ficha de IMDb que falten."""
    if not meta.get("synopsis") and card.get("plot"):
        meta["synopsis"] = card["plot"]
    if not meta.get("genres") and card.get("genres"):
        meta["genres"] = list(card["genres"])
    if meta.get("runtime") is None and card.get("runtime_min") is not None:
        meta["runtime"] = card["runtime_min"]
    if meta.get("rating") is None and card.get("rating") is not None:
        meta["rating"] = card["rating"]
    if not meta.get("imdb_title") and card.get("title"):
        meta["imdb_title"] = card["title"]
    if meta.get("imdb_year") is None and card.get("year") is not None:
        meta["imdb_year"] = card["year"]
    if not meta.get("image") and card.get("poster"):
        meta["image"] = card["poster"]
        meta["poster_source"] = "imdb"


def feed_kind(url: str) -> str:
    """Tipo de feed según su URL: "yts" para YTS, "rss" para el resto."""
    return "yts" if yts.is_yts_url(url) else "rss"


def validate_feed_settings(fields: dict) -> dict:
    """Normaliza max_items/interval_min; ValueError con el campo y el rango."""
    normalized: dict = {}
    for key, (low, high) in (
        ("max_items", MAX_ITEMS_RANGE),
        ("interval_min", INTERVAL_RANGE_MIN),
    ):
        if key not in fields:
            continue
        value = fields[key]
        if isinstance(value, bool) or not isinstance(value, int):
            raise ValueError(f"{key}: se esperaba un entero entre {low} y {high}")
        if not low <= value <= high:
            raise ValueError(f"{key}: debe estar entre {low} y {high}")
        normalized[key] = value
    return normalized


class RssPoller:
    """Sondea feeds, aplica reglas y entrega los elementos nuevos."""

    def __init__(
        self,
        store: Store,
        fetch: Fetch,
        add: AddFn,
        clock: Callable[[], float] = time.time,
        posters: Posters | None = None,
        tmdb_to_imdb: TmdbResolver | None = None,
        page_to_imdb: PageResolver | None = None,
        film: Film | None = None,
        yts_url: str = Config().yts_url,
    ):
        self._store = store
        self._fetch = fetch
        self._add = add
        self._clock = clock
        self._posters = posters
        self._tmdb_to_imdb = tmdb_to_imdb
        self._page_to_imdb = page_to_imdb
        self._film = film
        self._yts_url = yts_url
        self._yts_links: dict[str, str] = {}

    def _applicable_rules(self, feed_id: int) -> list[dict]:
        return [
            rule
            for rule in self._store.list_rules()
            if rule["feed_id"] is None or rule["feed_id"] == feed_id
        ]

    def is_due(self, feed: dict) -> bool:
        """True si al feed le toca leerse según su intervalo."""
        last = feed.get("last_checked")
        if last is None:
            return True
        interval = feed.get("interval_min")
        if not isinstance(interval, int) or isinstance(interval, bool):
            kind = feed.get("kind", "rss")
            interval = FEED_DEFAULTS.get(kind, FEED_DEFAULTS["rss"])["interval_min"]
        return self._clock() - last >= interval * SECONDS_PER_MINUTE

    async def poll_all(self, force: bool = False) -> int:
        """Sondea los feeds activos que tocan; un fallo no impide los demás."""
        added = 0
        for feed in self._store.list_feeds():
            if not feed["enabled"]:
                continue
            if not force and not self.is_due(feed):
                continue
            try:
                added += await self.poll_feed(feed)
            except Exception as exc:  # un feed roto no detiene el resto
                try:
                    self._store.update_feed(
                        feed["id"], last_error=_strip_urls(str(exc))
                    )
                except StoreError:
                    logger.info(
                        "El feed %s se borró durante el sondeo; no se apunta el fallo",
                        feed["id"],
                    )
        now = int(self._clock())
        self._store.prune_seen(now - SEEN_KEEP_DAYS * SECONDS_PER_DAY)
        return added

    async def _complete_imdb(self, metas: list[dict]) -> None:
        """Completa con IMDb desde TMDB y desde la página de YTS, por orden."""
        await self._resolve_tmdb(metas)
        await self._resolve_page(metas)

    async def _resolve_tmdb(self, metas: list[dict]) -> None:
        """Completa con IMDb los `meta` que traen un TMDB válido."""
        if self._tmdb_to_imdb is None:
            return
        pairs = [pair for meta in metas if (pair := _tmdb_pair(meta)) is not None]
        if not pairs:
            return
        try:
            resolved = await self._tmdb_to_imdb(pairs)
        except Exception:  # un fallo de TMDB nunca tumba el sondeo
            logger.warning("No se pudo resolver TMDB a IMDb", exc_info=True)
            return
        for meta in metas:
            pair = _tmdb_pair(meta)
            if pair is None:
                continue
            imdb = resolved.get(pair)
            if imdb:
                meta["imdb"] = imdb

    async def _resolve_page(self, metas: list[dict]) -> None:
        """Completa con IMDb los `meta` que traen la página de la película."""
        if self._page_to_imdb is None:
            return
        pages = [
            meta["page"]
            for meta in metas
            if not meta.get("imdb") and isinstance(meta.get("page"), str)
        ]
        if not pages:
            return
        try:
            resolved = await self._page_to_imdb(pages)
        except Exception:  # un fallo de la página nunca tumba el sondeo
            logger.warning("No se pudo resolver la página a IMDb", exc_info=True)
            return
        for meta in metas:
            page = meta.get("page")
            if meta.get("imdb") or not isinstance(page, str):
                continue
            imdb = resolved.get(page)
            if imdb:
                meta["imdb"] = imdb

    async def _complete_posters(self, metas: list[dict]) -> None:
        """Completa con pósteres de IMDb los `meta` que no traen imagen."""
        if self._posters is None:
            return
        ids = [
            meta["imdb"]
            for meta in metas
            if meta.get("imdb") and not meta.get("image")
        ]
        if not ids:
            return
        try:
            infos = await self._posters(ids)
        except Exception:  # un fallo de pósteres nunca tumba el sondeo
            logger.warning("No se pudieron obtener los pósteres de IMDb", exc_info=True)
            return
        for meta in metas:
            if meta.get("image"):
                continue
            info = infos.get(meta.get("imdb"))
            if not info or not info.get("image"):
                continue
            meta["image"] = info["image"]
            meta["poster_source"] = "imdb"
            if info.get("title"):
                meta["imdb_title"] = info["title"]
            if info.get("year") is not None:
                meta["imdb_year"] = info["year"]

    async def _complete_cards(self, metas: list[dict]) -> None:
        """Completa con la ficha de IMDb los `meta` que no traen sinopsis.

        Recibe también los elementos guardados que el feed ya no devuelve: la
        ficha está en caché, así que completarlos no cuesta peticiones nuevas.
        """
        if self._film is None:
            return
        wanted: list[str] = []
        for meta in metas:
            imdb = meta.get("imdb")
            if not imdb or meta.get("synopsis") or imdb in wanted:
                continue
            wanted.append(imdb)
        if not wanted:
            return
        cards: dict[str, dict] = {}
        semaphore = asyncio.Semaphore(MAX_CONCURRENT_CARDS)

        async def one(imdb: str) -> None:
            async with semaphore:
                try:
                    card = await self._film(imdb)
                except Exception as exc:  # una ficha rota no impide las demás
                    logger.info("Sin ficha de IMDb para %s: %s", imdb, exc)
                    return
            if isinstance(card, dict):
                cards[imdb] = card

        await asyncio.gather(*(one(imdb) for imdb in wanted))
        for meta in metas:
            card = cards.get(meta.get("imdb"))
            if card is not None:
                _apply_card(meta, card)

    def _max_items(self, feed: dict) -> int:
        max_items = feed.get("max_items")
        if isinstance(max_items, int) and not isinstance(max_items, bool):
            return max_items
        kind = feed.get("kind", "rss")
        return FEED_DEFAULTS.get(kind, FEED_DEFAULTS["rss"])["max_items"]

    async def _read(self, feed: dict) -> tuple[list[dict], list[dict]]:
        """Lee el feed y devuelve (lista a mostrar, lista completa para el histórico).

        La lista a mostrar se corta en `max_items`; el histórico conserva todo lo
        leído, incluidas las entradas que caen fuera de esa ventana.
        """
        max_items = self._max_items(feed)
        if feed.get("kind") == "yts":
            items = await yts.fetch_latest(self._fetch, feed["url"], max_items)
            return items, items
        data = await self._fetch(feed["url"])
        fresh = parse_feed(data)
        # Se completa tras mezclar: el feed solo trae lo reciente y lo guardado
        # antes también debe quedar completo (todo sale de caché tras la 1.ª vez).
        merged = self._merge(fresh, self._store.feed_items(feed["id"]), None)
        metas = [item["meta"] for item in merged if isinstance(item.get("meta"), dict)]
        await self._complete_imdb(metas)
        await self._complete_posters(metas)
        await self._complete_cards(metas)
        return merged[:max_items], merged

    def _merge(
        self, fresh: list[FeedItem], stored: list[dict], max_items: int | None
    ) -> list[dict]:
        """Leídos + guardados que no reaparecen, por fecha descendente, cortado."""
        read = [
            {
                "guid": item.guid,
                "title": item.title,
                "link": item.link,
                "published": item.published,
                "meta": dict(item.meta),
            }
            for item in fresh
        ]
        read_guids = {item["guid"] for item in read}
        merged = read + [item for item in stored if item.get("guid") not in read_guids]
        # Orden estable: los elementos sin fecha quedan al final, en su orden.
        merged.sort(
            key=lambda item: (item.get("published") is None, -(item.get("published") or 0))
        )
        return merged if max_items is None else merged[:max_items]

    async def _add_movie(
        self, feed_id: int, versions: list[dict], rules: list[dict], now: int
    ) -> tuple[int, str | None]:
        """Añade la primera versión no vista que encaje; una película, una vez.

        Si alguna de sus versiones ya está vista (añadida o descartada), la
        película entera se salta para no bajarla dos veces.
        """
        if any(self._store.is_seen(feed_id, version["guid"]) for version in versions):
            return 0, None
        chosen: dict | None = None
        chosen_rule: dict | None = None
        for version in versions:
            rule = _first_match(rules, version["title"])
            if rule is not None:
                chosen = version
                chosen_rule = rule
                break
        if chosen is None or chosen_rule is None:
            self._store.mark_seen(feed_id, [v["guid"] for v in versions], now)
            return 0, None
        try:
            await self._add(chosen["link"], chosen_rule)
        except Exception as exc:  # se reintenta en el siguiente sondeo
            return 0, _strip_urls(str(exc))
        self._store.mark_seen(feed_id, [v["guid"] for v in versions], now)
        return 1, None

    async def _add_item(
        self, feed_id: int, item: dict, rules: list[dict], now: int
    ) -> tuple[int, str | None]:
        """Evalúa un elemento sin versiones; devuelve (añadidos, error)."""
        if self._store.is_seen(feed_id, item["guid"]):
            return 0, None
        rule = _first_match(rules, item["title"])
        if rule is None:
            self._store.mark_seen(feed_id, [item["guid"]], now)
            return 0, None
        try:
            await self._add(item["link"], rule)
        except Exception as exc:  # se reintenta en el siguiente sondeo
            return 0, _strip_urls(str(exc))
        self._store.mark_seen(feed_id, [item["guid"]], now)
        return 1, None

    async def poll_feed(self, feed: dict) -> int:
        """Lee un feed y añade lo nuevo que encaja. Devuelve añadidos."""
        feed_id = feed["id"]
        now = int(self._clock())
        try:
            items, history = await self._read(feed)
        except Exception as exc:
            # Se apunta también last_checked: un fallo no reintenta cada minuto.
            try:
                self._store.update_feed(
                    feed_id, last_checked=now, last_error=_strip_urls(str(exc))
                )
            except StoreError:
                logger.info(
                    "El feed %s se borró durante la lectura; no se apunta el fallo",
                    feed_id,
                )
            return 0
        if self._store.get_feed(feed_id) is None:
            logger.info("El feed %s se borró durante la lectura; se descarta", feed_id)
            return 0
        history = stamp_added(history, self._store.feed_items(feed_id), now)
        items = history[: self._max_items(feed)]
        self._store.save_feed_items(feed_id, items)
        self._store.save_feed_history(feed_id, history, now)
        seen_guids: list[str] = []
        for item in history:
            seen_guids.append(item["guid"])
            seen_guids.extend(v["guid"] for v in item.get("versions") or [])
        self._store.touch_seen(feed_id, seen_guids, now)
        rules = self._applicable_rules(feed_id)
        if feed.get("last_checked") is None:
            self._store.mark_seen(feed_id, seen_guids, now)
            self._store.update_feed(feed_id, last_checked=now, last_error=None)
            return 0
        added = 0
        error: str | None = None
        for item in items:
            versions = item.get("versions") or []
            if versions:
                count, failure = await self._add_movie(feed_id, versions, rules, now)
            else:
                count, failure = await self._add_item(feed_id, item, rules, now)
            added += count
            if failure is not None:
                error = failure
        self._store.update_feed(feed_id, last_checked=now, last_error=error)
        return added

    def last_items(self, feed_id: int) -> list[dict]:
        """Elementos de la última lectura: guid opaco y sin ningún enlace."""
        rules = self._applicable_rules(feed_id)
        return [_public_item(item, rules) for item in self._store.feed_items(feed_id)]

    def history_items(
        self, feed_id: int, offset: int = 0, limit: int | None = None
    ) -> dict:
        """Página del histórico: forma pública, `read` por elemento y totales."""
        rules = self._applicable_rules(feed_id)
        entries = self._store.feed_history(feed_id, offset, limit)
        items = []
        for entry in entries:
            public = _public_item(entry["item"], rules)
            public["read"] = entry["read"]
            items.append(public)
        return {
            "items": items,
            "total": self._store.feed_history_count(feed_id),
            "unread_count": self._store.feed_unread_count(feed_id),
        }

    def mark_read(self, feed_id: int, public_guids: list[str], at: int) -> int:
        """Marca como leídos esos elementos; devuelve los no leídos restantes."""
        wanted = set(public_guids)
        raw = [
            entry["item"]["guid"]
            for entry in self._store.feed_history(feed_id)
            if public_id(entry["item"]["guid"]) in wanted
        ]
        self._store.mark_feed_history_read(feed_id, raw, at)
        return self._store.feed_unread_count(feed_id)

    def mark_all_read(self, feed_id: int, at: int) -> int:
        """Marca todo el histórico como leído; devuelve 0."""
        self._store.mark_all_feed_history_read(feed_id, at)
        return 0

    async def browse_yts(self, params: Mapping[str, str]) -> dict:
        """Una página del catálogo YTS en la forma pública de `last_items`.

        Los enlaces de las versiones se recuerdan en memoria (acotados) para
        poder descargarlas después con `fetch_yts`; no se guardan en la base.
        """
        query = yts.validate_browse(params)
        result = await yts.browse(self._fetch, self._yts_url, query)
        rules = [rule for rule in self._store.list_rules() if rule["feed_id"] is None]
        items = []
        for item in result["items"]:
            items.append(_public_item(item, rules))
            for version in item.get("versions") or []:
                self._remember_yts(public_id(version["guid"]), version["link"])
        return {
            "items": items,
            "movie_count": result["movie_count"],
            "page": result["page"],
            "page_size": result["page_size"],
        }

    def _remember_yts(self, guid: str, link: str) -> None:
        """Guarda el enlace de una versión, olvidando los más antiguos.

        Un guid que vuelve se mueve al final para no caducar antes de tiempo.
        """
        self._yts_links.pop(guid, None)
        self._yts_links[guid] = link
        while len(self._yts_links) > BROWSE_LINKS_LIMIT:
            self._yts_links.pop(next(iter(self._yts_links)))

    async def fetch_yts(self, guid: str) -> bytes | str:
        """El .torrent (bytes) o el magnet (str) de una versión del catálogo."""
        return await self._fetch_link(self._yts_links[guid])

    async def _fetch_link(self, link: str) -> bytes | str:
        if link.startswith("magnet:"):
            return link
        return await self._fetch(link)

    async def fetch_item(self, feed_id: int, guid: str) -> bytes | str:
        """El .torrent (bytes) o el magnet (str) de un elemento o versión.

        `guid` es el `public_id`; una película con versiones se pide por el
        de una versión, no por el de la película.
        """
        for entry in self._store.feed_history(feed_id):
            item = entry["item"]
            versions = item.get("versions") or []
            if public_id(item["guid"]) == guid:
                if versions:
                    raise KeyError(guid)
                return await self._fetch_link(item["link"])
            for version in versions:
                if public_id(version["guid"]) == guid:
                    return await self._fetch_link(version["link"])
        raise KeyError(guid)
