"""Compatibilidad con los plugins nova2: descargas y utilidades.

Sigue la interfaz de helpers.py de qBittorrent: mismos nombres y parámetros,
entidades HTML decodificadas por defecto y errores de conexión que se
escriben en stderr y devuelven texto vacío.
"""

from __future__ import annotations

import gzip
import html
import os
import sys
import tempfile
import urllib.error
import urllib.request

_USER_AGENT = (
    "Mozilla/5.0 (X11; Linux x86_64; rv:128.0) Gecko/20100101 Firefox/128.0"
)
_TIMEOUT_S = 30
_GZIP_MAGIC = b"\x1f\x8b"

headers = {"User-Agent": _USER_AGENT}


def getBrowserUserAgent() -> str:
    """User-Agent de navegador que usan las peticiones."""
    return _USER_AGENT


def htmlentitydecode(s):
    """Revierte las entidades HTML de un texto."""
    return html.unescape(s)


def _open(url, extra_headers, request_data, ssl_context):
    request = urllib.request.Request(
        url, data=request_data, headers={**headers, **(extra_headers or {})}
    )
    return urllib.request.urlopen(request, timeout=_TIMEOUT_S, context=ssl_context)


def _body(response) -> bytes:
    data = response.read()
    if data[:2] == _GZIP_MAGIC:
        data = gzip.decompress(data)
    return data


def retrieve_url(
    url,
    custom_headers={},
    request_data=None,
    ssl_context=None,
    unescape_html_entities=True,
) -> str:
    """Descarga una URL y devuelve su texto, o "" si la conexión falla."""
    if isinstance(request_data, str):
        request_data = request_data.encode("utf-8")
    try:
        with _open(url, custom_headers, request_data, ssl_context) as response:
            raw = _body(response)
            charset = response.headers.get_content_charset() or "utf-8"
    except urllib.error.URLError as exc:
        print(f"Error de conexión con {url}: {exc}", file=sys.stderr)
        return ""
    text = raw.decode(charset, errors="replace")
    if unescape_html_entities:
        text = htmlentitydecode(text)
    return text


def download_file(url, referer=None, ssl_context=None) -> str:
    """Descarga un .torrent a un temporal e imprime y devuelve "<ruta> <url>"."""
    extra = {"Referer": referer} if referer else {}
    with _open(url, extra, None, ssl_context) as response:
        data = _body(response)
    fd, path = tempfile.mkstemp(suffix=".torrent")
    with os.fdopen(fd, "wb") as fh:
        fh.write(data)
    printed = f"{path} {url}"
    print(printed)
    return printed
