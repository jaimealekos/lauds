"""Interpretación de listas de bloqueo de IPs (P2P, DAT y CIDR)."""

from __future__ import annotations

import gzip
import io
import ipaddress
import zlib
from dataclasses import dataclass

MAX_BYTES = 200 * 1024 * 1024


class BlocklistError(Exception):
    """Error al interpretar una lista de bloqueo."""


@dataclass(frozen=True)
class ParseResult:
    """Rangos válidos y número de líneas descartadas."""

    ranges: list[tuple[str, str]]
    invalid_lines: int


def parse_blocklist(data: bytes) -> ParseResult:
    """Interpreta una lista de bloqueo y devuelve sus rangos."""
    if data[:2] == b"\x1f\x8b":
        data = _gunzip(data)

    text = data.decode("utf-8", errors="replace")
    ranges: list[tuple[str, str]] = []
    invalid = 0

    for raw_line in text.splitlines():
        line = raw_line.strip()
        if not line or line.startswith("#") or line.startswith("//"):
            continue
        try:
            parsed = _parse_line(line)
        except ValueError:
            invalid += 1
            continue
        if parsed is not None:
            ranges.append(parsed)

    if not ranges:
        raise BlocklistError(
            "La lista de bloqueo no contiene ningún rango válido "
            f"({invalid} líneas inválidas). Revisa la URL."
        )
    return ParseResult(ranges=ranges, invalid_lines=invalid)


def _parse_line(line: str) -> tuple[str, str] | None:
    """Interpreta una línea no vacía; None si el formato la ignora."""
    if "," in line:
        columns = line.split(",")
        ip_column = columns[0]
        if "-" in ip_column:
            if int(columns[1].strip()) > 127:
                return None
            start, end = ip_column.split("-", 1)
            return _range(start, end)

    if ":" in line:
        candidate = line.rsplit(":", 1)[1]
        if "-" in candidate:
            start, end = candidate.split("-", 1)
            return _range(start, end)

    return _cidr(line)


def _range(start_text: str, end_text: str) -> tuple[str, str]:
    """Valida un rango explícito inicio-fin."""
    start = ipaddress.ip_address(_clean_ipv4(start_text))
    end = ipaddress.ip_address(_clean_ipv4(end_text))
    if start.version != end.version:
        raise ValueError("el rango mezcla IPv4 e IPv6")
    if int(start) > int(end):
        raise ValueError("el inicio del rango es mayor que el fin")
    return (str(start), str(end))


def _cidr(text: str) -> tuple[str, str]:
    """Convierte un CIDR o una IP sola en su rango."""
    network = ipaddress.ip_network(_clean_ipv4(text), strict=False)
    return (str(network.network_address), str(network.broadcast_address))


def _clean_ipv4(text: str) -> str:
    """Quita ceros a la izquierda de los octetos de una IPv4."""
    text = text.strip()
    if ":" in text or "." not in text:
        return text
    address, separator, prefix = text.partition("/")
    octets = address.split(".")
    if len(octets) != 4:
        return text
    address = ".".join(octet.lstrip("0") or "0" for octet in octets)
    return f"{address}/{prefix}" if separator else address


def _gunzip(data: bytes) -> bytes:
    """Descomprime gzip sin superar MAX_BYTES."""
    try:
        with gzip.GzipFile(fileobj=io.BytesIO(data)) as stream:
            return stream.read(MAX_BYTES)
    except (OSError, EOFError, zlib.error) as exc:
        raise BlocklistError(f"Fichero gzip corrupto: {exc}") from exc
