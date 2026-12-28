"""Datos útiles de un elemento RSS: póster, tamaño, campos y enlaces."""

from __future__ import annotations

import re
import unicodedata
import xml.etree.ElementTree as ET
from html.parser import HTMLParser

MIN_ENCLOSURE_BYTES = 1024 * 1024  # un length menor es falso (YTS pone 10000)
MIN_SYNOPSIS_CHARS = 40

# Prefijos de redirectores de anonimato que se quitan a los href.
_REDIRECT_PREFIXES = (
    "https://anon.to?",
    "https://anonym.to/?",
    "https://href.li/?",
)

_RESOLUTION_RE = re.compile(r"\b(2160p|1080p|720p|480p)\b", re.IGNORECASE)
_SIZE_RE = re.compile(
    r"^\s*([0-9]+(?:[.,][0-9]+)?)\s*([kmgt]?i?b)\s*$", re.IGNORECASE
)
_SIZE_POWERS = {
    "b": 0,
    "kb": 1,
    "kib": 1,
    "mb": 2,
    "mib": 2,
    "gb": 3,
    "gib": 3,
    "tb": 4,
    "tib": 4,
}
_FIELD_RE = re.compile(r"^\s*([^:]{1,30}):\s*(.*?)\s*$")
_NUMBER_RE = re.compile(r"\d+(?:[.,]\d+)?")
_TT_RE = re.compile(r"\btt\d{7,9}\b")
_TMDB_RE = re.compile(r"themoviedb\.org/(movie|tv)/(\d+)")
# El \S* va acotado: una descripción enorme no debe hacer backtracking sin fin.
_TVDB_RE = re.compile(r"thetvdb\.com\S{0,200}[?&]id=(\d+)")
_URL_RE = re.compile(r"^https?://\S{0,200}$")
# Una URL de descarga lleva el fichero o la clave del tracker: nunca es página.
_DOWNLOAD_RE = re.compile(
    r"/download|passkey|apikey|rsskey|torrent_pass", re.IGNORECASE
)

_UPLOADER_PREFIX = "Subido por "


def parse_size(text: str) -> int | None:
    """Bytes de un tamaño tipo «610.06 MiB» o «1,5 GB»; None si no encaja.

    Todas las unidades (KB, MB, GB, TB y sus formas Ki, Mi, Gi, Ti) son
    potencias de 1024: los trackers dicen GB queriendo decir GiB.
    """
    if not isinstance(text, str):
        return None
    match = _SIZE_RE.match(text)
    if match is None:
        return None
    power = _SIZE_POWERS.get(match.group(2).lower())
    if power is None:
        return None
    number = float(match.group(1).replace(",", "."))
    return int(round(number * 1024**power))


def _fold(text: str) -> str:
    """Minúsculas y sin tildes, para comparar claves de campo."""
    decomposed = unicodedata.normalize("NFKD", text)
    return "".join(c for c in decomposed if not unicodedata.combining(c)).lower()


def _local_name(tag: object) -> object:
    """Nombre local de una etiqueta XML, sin namespace."""
    if isinstance(tag, str) and "}" in tag:
        return tag.rsplit("}", 1)[1]
    return tag


def _is_http(url: str) -> bool:
    return url.startswith("http://") or url.startswith("https://")


def _clean_href(href: str) -> str:
    """Quita el prefijo de un redirector de anonimato, si lo lleva."""
    for prefix in _REDIRECT_PREFIXES:
        if href.startswith(prefix):
            return href[len(prefix):]
    return href


def _find_text(item: ET.Element, name: str) -> str | None:
    """Texto de la primera etiqueta con ese nombre local y no vacía, o None."""
    for element in item.iter():
        if _local_name(element.tag) == name:
            text = (element.text or "").strip()
            if text:
                return text
    return None


def _looks_like_download(url: str) -> bool:
    """True si la URL parece de descarga (fichero o clave del tracker)."""
    return bool(_DOWNLOAD_RE.search(url))


def _as_positive_int(value: object) -> int | None:
    """Entero positivo de un texto; None si no es un número mayor que cero."""
    if not isinstance(value, str):
        return None
    try:
        number = int(value.strip())
    except ValueError:
        return None
    return number if number > 0 else None


class _DescriptionHTML(HTMLParser):
    """Recoge hrefs, imágenes y líneas de la descripción HTML de un item."""

    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.hrefs: list[str] = []
        self.images: list[tuple[str, str | None]] = []  # (src, href que lo rodea)
        self.comments: str | None = None
        self.lines: list[str] = []
        self._current_href: str | None = None
        self._in_comments = False
        self._comments_buffer: list[str] = []
        self._buffer: list[str] = []

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        attributes = dict(attrs)
        if tag == "a":
            href = attributes.get("href")
            if href:
                self.hrefs.append(href)
                self._current_href = href
        elif tag == "img":
            src = attributes.get("src")
            if src:
                self.images.append((src, self._current_href))
        elif tag in ("br", "p", "div", "li", "tr"):
            self._buffer.append("\n")
        elif tag == "comments":
            self._in_comments = True
            self._comments_buffer = []

    def handle_endtag(self, tag: str) -> None:
        if tag == "a":
            self._current_href = None
        elif tag in ("p", "div", "li", "tr"):
            self._buffer.append("\n")
        elif tag == "comments":
            self._in_comments = False
            text = "".join(self._comments_buffer).strip()
            if text and self.comments is None:
                self.comments = text

    def handle_data(self, data: str) -> None:
        if self._in_comments:
            self._comments_buffer.append(data)
        else:
            self._buffer.append(data)

    def finish(self) -> None:
        """Cierra el análisis y deja las líneas limpias en `lines`."""
        for raw in "".join(self._buffer).split("\n"):
            line = " ".join(raw.split())
            if line:
                self.lines.append(line)


def _parse_description(description: str) -> _DescriptionHTML:
    parser = _DescriptionHTML()
    parser.feed(description)
    parser.close()
    parser.finish()
    return parser


def _line_fields(line: str) -> tuple[dict[str, str], bool]:
    """Campos «Clave: valor» de una línea y si la línea es solo campos."""
    fields: dict[str, str] = {}
    has_field = False
    all_fields = True
    for piece in line.split("|"):
        piece = piece.strip()
        if not piece:
            continue
        match = _FIELD_RE.match(piece)
        if match is None:
            all_fields = False
            continue
        has_field = True
        key = _fold(match.group(1).strip())
        value = match.group(2).strip()
        if key and value:
            fields.setdefault(key, value)
    return fields, has_field and all_fields


def _collect_fields(lines: list[str]) -> dict[str, str]:
    fields: dict[str, str] = {}
    for line in lines:
        line_fields, _all = _line_fields(line)
        for key, value in line_fields.items():
            fields.setdefault(key, value)
    return fields


def _field(fields: dict[str, str], *names: str) -> str | None:
    """Primer campo no vacío de los nombres dados."""
    for name in names:
        value = fields.get(_fold(name))
        if value:
            return value
    return None


def _first_image(item: ET.Element, parser: _DescriptionHTML) -> str | None:
    thumbnails: list[str] = []
    contents: list[str] = []
    for element in item.iter():
        name = _local_name(element.tag)
        url = element.get("url")
        if not url:
            continue
        if name == "thumbnail":
            thumbnails.append(url)
        elif name == "content" and element.get("medium") == "image":
            contents.append(url)
    for url in thumbnails + contents:
        if _is_http(url):
            return url
    for element in item.iter():
        if _local_name(element.tag) != "enclosure":
            continue
        url = element.get("url")
        if url and (element.get("type") or "").startswith("image/") and _is_http(url):
            return url
    for src, _href in parser.images:
        if _is_http(src):
            return src
    return None


def _page(item: ET.Element, link: str, parser: _DescriptionHTML) -> str | None:
    """Página del item, distinta del enlace de descarga."""
    xml_link = _find_text(item, "link")
    if (
        xml_link
        and _is_http(xml_link)
        and xml_link != link
        and not _looks_like_download(xml_link)
    ):
        return xml_link
    comments = _find_text(item, "comments")
    if comments and _is_http(comments) and not _looks_like_download(comments):
        return comments
    for _src, href in parser.images:
        if href:
            cleaned = _clean_href(href)
            if _is_http(cleaned) and not _looks_like_download(cleaned):
                return cleaned
    return None


def _size(item: ET.Element, fields: dict[str, str]) -> int | None:
    for element in item.iter():
        if _local_name(element.tag) == "contentlength":
            value = _as_positive_int(element.text)
            if value is not None:
                return value
    for element in item.iter():
        if _local_name(element.tag) != "enclosure":
            continue
        length = _as_positive_int(element.get("length"))
        if length is not None and length >= MIN_ENCLOSURE_BYTES:
            return length
    text = _field(fields, "size", "tamaño")
    if text:
        return parse_size(text)
    return None


def _category(item: ET.Element, fields: dict[str, str]) -> str | None:
    for element in item.iter():
        if _local_name(element.tag) == "category":
            text = (element.text or "").strip()
            if text:
                return text
    return _field(fields, "category", "categoría")


def _resolution(item: ET.Element, fields: dict[str, str]) -> str | None:
    text = _field(fields, "resolution", "resolución")
    if text:
        return text
    title = _find_text(item, "title") or ""
    match = _RESOLUTION_RE.search(title)
    return match.group(1).lower() if match else None


def _first_number(text: str) -> float | None:
    match = _NUMBER_RE.search(text)
    if match is None:
        return None
    return float(match.group(0).replace(",", "."))


def _int_field(fields: dict[str, str], *names: str) -> int | None:
    text = _field(fields, *names)
    if text is None:
        return None
    try:
        return int(text)
    except ValueError:
        return None


def _uploader(item: ET.Element, fields: dict[str, str]) -> str | None:
    text = _find_text(item, "creator") or _field(fields, "uploader", "subido por")
    if not text:
        return None
    text = text.strip()
    if _fold(text).startswith(_fold(_UPLOADER_PREFIX)):
        text = text[len(_UPLOADER_PREFIX):].strip()
    return text or None


def _note(item: ET.Element, parser: _DescriptionHTML) -> str | None:
    comments = _find_text(item, "comments")
    if comments and not _is_http(comments):
        return comments
    return parser.comments


def _synopsis(lines: list[str]) -> str | None:
    best: str | None = None
    for line in lines:
        if len(line) < MIN_SYNOPSIS_CHARS or _URL_RE.match(line):
            continue
        _fields, is_field_line = _line_fields(line)
        if is_field_line:
            continue
        if best is None or len(line) > len(best):
            best = line
    return best


def _cleaned_hrefs(parser: _DescriptionHTML) -> list[str]:
    return [_clean_href(href) for href in parser.hrefs]


def _imdb(item: ET.Element, hrefs: list[str], parser: _DescriptionHTML) -> str | None:
    for href in hrefs:
        match = _TT_RE.search(href)
        if match:
            return match.group(0)
    link = _find_text(item, "link")
    match = _TT_RE.search(link or "")
    if match:
        return match.group(0)
    match = _TT_RE.search("\n".join(parser.lines))
    return match.group(0) if match else None


def _tmdb(hrefs: list[str], parser: _DescriptionHTML) -> dict | None:
    for text in hrefs + ["\n".join(parser.lines)]:
        match = _TMDB_RE.search(text)
        if match:
            return {"kind": match.group(1), "id": int(match.group(2))}
    return None


def _tvdb(hrefs: list[str], parser: _DescriptionHTML) -> int | None:
    for text in hrefs + ["\n".join(parser.lines)]:
        match = _TVDB_RE.search(text)
        if match:
            return int(match.group(1))
    return None


def item_meta(item: ET.Element, link: str) -> dict:
    """Datos útiles de un `<item>` RSS; solo las claves encontradas.

    `link` es el enlace de descarga ya elegido por `rss`; sirve para no
    devolverlo como página del item. Nunca lanza por datos raros.
    """
    description = _find_text(item, "description") or _find_text(item, "encoded") or ""
    parser = _parse_description(description)
    fields = _collect_fields(parser.lines)
    hrefs = _cleaned_hrefs(parser)

    meta: dict = {}

    image = _first_image(item, parser)
    if image:
        meta["image"] = image
    page = _page(item, link, parser)
    if page:
        meta["page"] = page
    size = _size(item, fields)
    if size is not None:
        meta["size"] = size
    category = _category(item, fields)
    if category:
        meta["category"] = category
    type_ = _field(fields, "type", "tipo")
    if type_:
        meta["type"] = type_
    resolution = _resolution(item, fields)
    if resolution:
        meta["resolution"] = resolution
    genre = _field(fields, "genre", "género")
    if genre:
        meta["genre"] = genre
    rating = _field(fields, "imdb rating", "rating")
    if rating:
        number = _first_number(rating)
        if number is not None:
            meta["rating"] = number
    runtime = _field(fields, "runtime", "duración")
    if runtime:
        meta["runtime"] = runtime
    for key, names in (
        ("seeders", ("seeders", "semillas")),
        ("leechers", ("leechers", "pares")),
        ("completed", ("completed", "completados")),
    ):
        value = _int_field(fields, *names)
        if value is not None:
            meta[key] = value
    uploader = _uploader(item, fields)
    if uploader:
        meta["uploader"] = uploader
    note = _note(item, parser)
    if note:
        meta["note"] = note
    synopsis = _synopsis(parser.lines)
    if synopsis:
        meta["synopsis"] = synopsis
    imdb = _imdb(item, hrefs, parser)
    if imdb:
        meta["imdb"] = imdb
    tmdb = _tmdb(hrefs, parser)
    if tmdb:
        meta["tmdb"] = tmdb
    tvdb = _tvdb(hrefs, parser)
    if tvdb is not None:
        meta["tvdb"] = tvdb

    return meta
