"""Análisis de ficheros .torrent y enlaces magnet para la vista previa del alta."""

from __future__ import annotations

import os
from dataclasses import dataclass

import libtorrent as lt


class InspectError(Exception):
    """Error al analizar un .torrent o un enlace magnet."""


@dataclass(frozen=True)
class FileEntry:
    index: int
    path: str
    size: int


@dataclass(frozen=True)
class Parsed:
    id: str
    name: str
    size: int
    files: tuple[FileEntry, ...]
    trackers: tuple[str, ...]
    source: str
    data: bytes | None
    magnet: str | None


def torrent_id(info_hashes) -> str:
    """Identificador hexadecimal del torrent: v1 si existe, si no v2."""
    if info_hashes.has_v1():
        return str(info_hashes.v1)
    return str(info_hashes.v2)


def _normalize_path(path: str) -> str:
    return path.replace(os.sep, "/")


def parse_torrent(data: bytes) -> Parsed:
    """Analiza los bytes de un .torrent."""
    if not data:
        raise InspectError(
            "El fichero no es un .torrent válido: está vacío. "
            "Comprueba que se descargó entero."
        )
    try:
        info = lt.torrent_info(lt.bdecode(data))
    except Exception as exc:
        raise InspectError(
            f"El fichero no es un .torrent válido: {exc}. "
            "Comprueba que se descargó entero."
        ) from exc

    storage = info.files()
    entries: list[FileEntry] = []
    total = 0
    for i in range(storage.num_files()):
        if storage.file_flags(i) & lt.file_storage.flag_pad_file:
            continue
        size = storage.file_size(i)
        entries.append(FileEntry(i, _normalize_path(storage.file_path(i)), size))
        total += size

    return Parsed(
        id=torrent_id(info.info_hashes()),
        name=info.name(),
        size=total,
        files=tuple(entries),
        trackers=tuple(tracker.url for tracker in info.trackers()),
        source="file",
        data=data,
        magnet=None,
    )


def parse_magnet(uri: str) -> Parsed:
    """Analiza un enlace magnet."""
    if not uri.startswith("magnet:?"):
        raise InspectError("Enlace magnet inválido: no empieza por 'magnet:?'")
    try:
        params = lt.parse_magnet_uri(uri)
    except Exception as exc:
        raise InspectError(f"Enlace magnet inválido: {exc}") from exc

    identifier = torrent_id(params.info_hashes)
    return Parsed(
        id=identifier,
        name=params.name or identifier,
        size=-1,
        files=(),
        trackers=tuple(params.trackers),
        source="magnet",
        data=None,
        magnet=uri,
    )


def parse_magnet_lines(text: str) -> tuple[list[Parsed], list[tuple[str, str]]]:
    """Analiza varias líneas magnet y devuelve (válidos, errores por línea)."""
    parsed: list[Parsed] = []
    errors: list[tuple[str, str]] = []
    seen: set[str] = set()
    for raw in text.splitlines():
        line = raw.strip()
        if not line:
            continue
        try:
            item = parse_magnet(line)
        except InspectError as exc:
            errors.append((line, str(exc)))
            continue
        if item.id in seen:
            continue
        seen.add(item.id)
        parsed.append(item)
    return parsed, errors
