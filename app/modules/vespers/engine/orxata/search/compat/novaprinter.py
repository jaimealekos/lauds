"""Compatibilidad con los plugins nova2: impresión de resultados."""

from __future__ import annotations

import json
import re

_UNITS = {
    "b": 1,
    "k": 1024,
    "kb": 1024,
    "kib": 1024,
    "m": 1024**2,
    "mb": 1024**2,
    "mib": 1024**2,
    "g": 1024**3,
    "gb": 1024**3,
    "gib": 1024**3,
    "t": 1024**4,
    "tb": 1024**4,
    "tib": 1024**4,
    "p": 1024**5,
    "pb": 1024**5,
    "pib": 1024**5,
}
_SIZE_RE = re.compile(r"^([0-9]*\.?[0-9]+)\s*([a-zA-Z]*)$")


def _normalize_number(text: str) -> str:
    """Interpreta comas como millares si hay punto y como decimal si no."""
    if "." in text:
        return text.replace(",", "")
    return text.replace(",", ".")


def anySizeToBytes(size_string) -> int:
    """Convierte "1.5 GB", "1,234.5 MB" o bytes a un entero en bytes."""
    if isinstance(size_string, (int, float)):
        return int(size_string)
    if size_string is None:
        return 0
    text = _normalize_number(str(size_string).strip())
    match = _SIZE_RE.match(text)
    if not match:
        try:
            return int(float(text))
        except ValueError:
            return 0
    value = float(match.group(1))
    unit = match.group(2).lower()
    return int(value * _UNITS.get(unit, 1))


def _as_int(value) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return -1


def prettyPrinter(result: dict) -> None:
    """Imprime un resultado como una línea JSON con el tamaño ya en bytes."""
    item = {
        "link": result.get("link", ""),
        "name": result.get("name", ""),
        "size": anySizeToBytes(result.get("size", 0)),
        "seeds": _as_int(result.get("seeds", -1)),
        "leech": _as_int(result.get("leech", -1)),
        "engine_url": result.get("engine_url", ""),
    }
    if "desc_link" in result:
        item["desc_link"] = result["desc_link"]
    if "pub_date" in result:
        item["pub_date"] = result["pub_date"]
    print(json.dumps(item, ensure_ascii=False))
