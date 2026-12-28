"""Series: detectar episodios en una descarga y nombrar sus carpetas de destino."""

from __future__ import annotations

import os
import re
from dataclasses import dataclass

from .movie import MovieError, VIDEO_EXTS, folder_name, parse_title_year
from .subs import tokens

MAX_SEASON = 50
EPISODE_RE = re.compile(
    r"(?<![a-z0-9])s(\d{1,2})[ ._-]?e(\d{1,3})(?![0-9])", re.IGNORECASE
)

# Marcas que cortan el título de la serie en el nombre del torrent.
_SHOW_MARKS = re.compile(
    r"(?<![a-z0-9])(?:s\d{1,2}|season|temporada|complete)(?![a-z0-9])",
    re.IGNORECASE,
)
# Indicios de serie cuando todavía no se conocen los episodios (enqueue).
_SERIES_MARK = re.compile(r"\bS\d{1,2}\b|\bseason\b|\btemporada\b", re.IGNORECASE)


@dataclass(frozen=True)
class Episode:
    """Un episodio: su fichero de vídeo, la temporada y el número."""

    path: str
    season: int
    episode: int

    @property
    def code(self) -> str:
        """Código del episodio, por ejemplo «S01E05»."""
        return f"S{self.season:02d}E{self.episode:02d}"


def _valid(match: re.Match[str]) -> tuple[int, int] | None:
    """(temporada, episodio) del emparejamiento, o None si está fuera de rango."""
    season, episode = int(match.group(1)), int(match.group(2))
    if not 1 <= season <= MAX_SEASON or episode < 1:
        return None
    return (season, episode)


def episode_of(name: str) -> tuple[int, int] | None:
    """(temporada, episodio) del último SxxEyy válido del nombre, o None."""
    result: tuple[int, int] | None = None
    for match in EPISODE_RE.finditer(name):
        pair = _valid(match)
        if pair is not None:
            result = pair
    return result


def _videos(content_path: str) -> list[str]:
    """Vídeos de la carpeta o el fichero suelto, sin los que son un sample."""
    if not os.path.isdir(content_path):
        name = os.path.basename(content_path)
        if os.path.splitext(name)[1].lower() not in VIDEO_EXTS:
            return []
        return [] if "sample" in tokens(name) else [content_path]

    found: list[str] = []
    for folder, _dirs, files in os.walk(content_path):
        for name in files:
            if os.path.splitext(name)[1].lower() not in VIDEO_EXTS:
                continue
            if "sample" in tokens(name):
                continue
            found.append(os.path.join(folder, name))
    return found


def find_episodes(content_path: str) -> list[Episode]:
    """Episodios de la descarga, ordenados; lista vacía si no es una serie."""
    found: dict[tuple[int, int], str] = {}
    for path in _videos(content_path):
        pair = episode_of(os.path.basename(path))
        if pair is None:
            continue
        previous = found.get(pair)
        if previous is not None:
            raise MovieError(
                f"Hay dos vídeos del episodio {Episode(path, *pair).code}: "
                f"{previous} y {path}."
            )
        found[pair] = path
    return [Episode(found[pair], pair[0], pair[1]) for pair in sorted(found)]


def show_title(name: str) -> tuple[str, int | None]:
    """Título y año de la serie a partir del nombre del torrent."""
    starts = [
        match.start()
        for match in (_SHOW_MARKS.search(name), EPISODE_RE.search(name))
        if match is not None
    ]
    return parse_title_year(name[: min(starts)] if starts else name)


def show_folder(title: str) -> str:
    """Carpeta de la serie, sin año: «American Hostage»."""
    return folder_name(title)


def season_folder(title: str, season: int) -> str:
    """Carpeta de temporada: «American Hostage S01»."""
    return f"{show_folder(title)} S{season:02d}"


def looks_like_series(name: str) -> bool:
    """True si el nombre del torrent parece una serie y no una película."""
    return bool(EPISODE_RE.search(name) or _SERIES_MARK.search(name))
