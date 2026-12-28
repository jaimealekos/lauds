"""Subtítulos en español: búsqueda local, pista incrustada o descarga web."""

from __future__ import annotations

import base64
import binascii
import io
import json
import logging
import os
import re
import subprocess
import urllib.parse
import zipfile
import zlib
from collections.abc import Awaitable, Callable, Sequence
from html import unescape
from pathlib import Path

MIN_SUB_BYTES = 1024
MAX_SUB_BYTES = 5_000_000
DEFAULT_BASE_URL = "https://yts-subs.com"
OPENSUBTITLES_URL = "https://rest.opensubtitles.org"  # API REST antigua: sin clave
SUBDL_URL = "https://subdl.com"
SOURCES = ("yts-subs", "opensubtitles", "subdl")  # nombres válidos en config.subs_sources
PROVIDERS = {
    "yts-subs": "yts-subs.com",
    "opensubtitles": "opensubtitles.org",
    "subdl": "subdl.com",
}
TEXT_CODECS = frozenset(
    {"subrip", "srt", "ass", "ssa", "mov_text", "webvtt", "text"}
)

# Anuncios que las webs de subtítulos meten como si fueran diálogo.
AD_PATTERNS = (
    re.compile(r"opensubtitles", re.IGNORECASE),
    re.compile(r"%url%", re.IGNORECASE),
    re.compile(r"califica este subt[ií]tulo", re.IGNORECASE),
    re.compile(r"rate this subtitle", re.IGNORECASE),
    re.compile(r"advertise your product", re.IGNORECASE),
    re.compile(r"tryray\.app", re.IGNORECASE),
    re.compile(r"m[aá]s de \d+ idiomas", re.IGNORECASE),
)

Fetch = Callable[[str], Awaitable[bytes]]
Run = Callable[[list[str]], tuple[int, bytes]]
Accept = Callable[[str], bool]

# Marcadores que se buscan entre los tokens del nombre del subtítulo.
_FORCED = {"forced", "forzado", "forzados"}
_SPANISH = {
    "spa", "es", "esp", "spanish", "español", "espanol",
    "castellano", "castilian", "latino", "latam",
}
_EUROPEAN = {"european", "castellano", "castilian", "spain", "españa", "espana", "esp"}
_LATIN = {"latin", "latino", "latam", "american", "lat", "419", "mx", "mex"}
_SDH = {"sdh", "hi", "cc", "hoh"}
_EMBEDDED_LANGUAGES = {"spa", "es", "esp"}

_TOKEN_SPLIT = re.compile(r"[^0-9a-zà-ÿñ]+")
_EPISODE_SHOW_RE = re.compile(r'"([^"]*)"')
_SUBDL_LINK_RE = re.compile(r'href="(/subtitle/sd\d+/[^"]*)"')
_SUBDL_LI_RE = re.compile(r"<li\b[^>]*>", re.S)
_DATA_HI_RE = re.compile(r"(?<![-\w])data-hi(?![-\w])")
_DATA_ROW_RE = re.compile(r"(?<![-\w])data-row(?![-\w])")


class SubsError(Exception):
    """Error de subtítulos con un mensaje listo para mostrar al usuario."""


class _IncompleteSubs(SubsError):
    """Una fuente solo dio subtítulos incompletos; guarda la mejor cobertura."""

    def __init__(self, message: str, coverage_ratio: float):
        super().__init__(message)
        self.coverage_ratio = coverage_ratio


def tokens(text: str) -> set[str]:
    """Parte el texto en tokens en minúsculas, sin cadenas vacías."""
    return {piece for piece in _TOKEN_SPLIT.split(text.lower()) if piece}


def _region(words: set[str]) -> int:
    """Región del subtítulo: 0 europeo, 2 latino, 1 sin marcar."""
    if words & _EUROPEAN:
        return 0
    if words & _LATIN:
        return 2
    return 1


def spanish_score(rel_path: str, video_stem: str) -> tuple[int, int] | None:
    """Puntúa un .srt español; None si no es español o está forzado."""
    stem = os.path.splitext(rel_path)[0]
    words = tokens(stem) - tokens(video_stem)
    if words & _FORCED:
        return None
    if not words & _SPANISH:
        return None
    return (_region(words), 1 if words & _SDH else 0)


def _raise(error: OSError) -> None:
    """Propaga los errores de recorrido de os.walk."""
    raise error


def _has_episode(rel_path: str, episode: tuple[int, int]) -> bool:
    """True si algún segmento de la ruta es ese mismo episodio."""
    # Importación local: series importa movie, que importa este módulo.
    from .series import episode_of

    return any(episode_of(part) == episode for part in rel_path.split("/"))


def find_local_spanish(
    folder: str, video: str, episode: tuple[int, int] | None = None
) -> str | None:
    """Devuelve el mejor .srt español de la carpeta, o None.

    Con `episode`, solo cuentan los .srt cuya ruta contenga ese SxxEyy.
    """
    video_stem = Path(video).stem
    best: tuple[tuple, str] | None = None
    for root, _dirs, files in os.walk(folder, onerror=_raise):
        for name in files:
            if not name.lower().endswith(".srt"):
                continue
            full = os.path.join(root, name)
            try:
                size = os.path.getsize(full)
            except OSError:
                # Enlace roto o entrada ilegible: se ignora.
                continue
            if size < MIN_SUB_BYTES:
                continue
            rel = os.path.relpath(full, folder).replace(os.sep, "/")
            if episode is not None and not _has_episode(rel, episode):
                continue
            score = spanish_score(rel, video_stem)
            if score is None:
                continue
            key = (score, len(rel), rel)
            if best is None or key < best[0]:
                best = (key, os.path.abspath(full))
    return best[1] if best is not None else None


def _decode(data: bytes) -> str:
    return data.decode("utf-8", errors="replace")


def _probe_command(video: str) -> list[str]:
    return [
        "ffprobe",
        "-v", "error",
        "-select_streams", "s",
        "-show_entries",
        "stream=index,codec_name:stream_tags=language,title:stream_disposition=forced",
        "-of", "json",
        video,
    ]


def _embedded_candidates(streams: list[dict]) -> list[tuple[int, int]]:
    """Pistas de texto españolas ordenadas por (región, índice)."""
    candidates: list[tuple[int, int]] = []
    for stream in streams:
        if stream.get("codec_name") not in TEXT_CODECS:
            continue
        tags = stream.get("tags") or {}
        if (stream.get("disposition") or {}).get("forced", 0) == 1:
            continue
        language = tags.get("language") or ""
        title = tags.get("title") or ""
        spanish_language = language.lower() in _EMBEDDED_LANGUAGES
        if not spanish_language and not tokens(title) & _SPANISH:
            continue
        region = _region(tokens(f"{title} {language}"))
        candidates.append((region, int(stream["index"])))
    candidates.sort(key=lambda item: (item[0], item[1]))
    return candidates


def extract_embedded(video: str, dest_path: str, run: Run) -> str | None:
    """Extrae la mejor pista de texto española a dest_path, o None."""
    try:
        code, out = run(_probe_command(video))
    except (subprocess.TimeoutExpired, OSError) as exc:
        logging.warning("No se pudo ejecutar ffprobe: %s", exc)
        return None
    if code != 0:
        logging.warning("ffprobe falló con código %s", code)
        return None
    try:
        streams = json.loads(out.decode("utf-8", errors="replace"))["streams"]
    except (ValueError, KeyError, TypeError):
        logging.warning("ffprobe devolvió JSON inválido (código %s)", code)
        return None

    tmp = dest_path + ".part"
    for _region, index in _embedded_candidates(streams):
        try:
            fcode, _out = run([
                "ffmpeg",
                "-v", "error",
                "-y",
                "-i", video,
                "-map", f"0:{index}",
                "-c:s", "srt",
                "-f", "srt",
                tmp,
            ])
        except (subprocess.TimeoutExpired, OSError) as exc:
            logging.warning("No se pudo ejecutar ffmpeg: %s", exc)
            return None
        if fcode == 0 and os.path.exists(tmp) and os.path.getsize(tmp) >= MIN_SUB_BYTES:
            os.replace(tmp, dest_path)
            return dest_path
        if os.path.exists(tmp):
            os.remove(tmp)
    return None


def parse_search(html: str) -> list[tuple[str, str, int | None]]:
    """Extrae (imdb_path, título, año) de la página de búsqueda."""
    starts = list(
        re.finditer(r'href="(/movie-imdb/tt\d+)" itemprop="url"', html)
    )
    results: list[tuple[str, str, int | None]] = []
    for index, match in enumerate(starts):
        end = starts[index + 1].start() if index + 1 < len(starts) else len(html)
        block = html[match.end():end]
        title_match = re.search(r'itemprop="name">(.*?)</h3>', block, re.S)
        if title_match is None:
            continue
        title = unescape(title_match.group(1)).strip()
        if not title:
            continue
        year_match = re.search(r"(\d{4})\s*<small>year</small>", block)
        year = int(year_match.group(1)) if year_match else None
        results.append((match.group(1), title, year))
    return results


def parse_movie(html: str) -> list[tuple[int, str, str]]:
    """Extrae (rating, sub_path, versión) de los subtítulos españoles."""
    results: list[tuple[int, str, str]] = []
    seen: set[str] = set()
    for block in html.split("<tr data-id=")[1:]:
        lang_match = re.search(
            r'<span class="sub-lang">(.*?)</span>', block, re.S
        )
        if lang_match is None:
            continue
        language = re.sub(r"\s+", "", lang_match.group(1)).lower()
        if language != "spanish":
            continue
        rating_match = re.search(
            r'<span class="label\s*">\s*(-?\d+)\s*</span>', block
        )
        link_match = re.search(r'<a href="(/subtitles/[^"]+)"', block)
        if rating_match is None or link_match is None:
            continue
        sub_path = link_match.group(1)
        if sub_path in seen:
            continue
        seen.add(sub_path)
        release_match = re.search(
            r'<span class="text-muted">\s*subtitle\s*</span>(.*?)</a>',
            block,
            re.S,
        )
        release = unescape(release_match.group(1)).strip() if release_match else ""
        results.append((int(rating_match.group(1)), sub_path, release))
    return results


def parse_download(html: str, base_url: str = DEFAULT_BASE_URL) -> str:
    """Devuelve la URL del zip del enlace de descarga, validada contra base_url."""
    raw: str | None = None
    for tag in re.findall(r"<a\b[^>]*>", html):
        if "download-subtitle" not in tag:
            continue
        link_match = re.search(r'data-link="([^"]+)"', tag)
        if link_match is not None:
            raw = link_match.group(1)
            break
    if raw is None:
        link_match = re.search(r'data-link="([^"]+)"', html)
        if link_match is not None:
            raw = link_match.group(1)
    if raw is None:
        raise SubsError("No se encuentra el enlace de descarga en yts-subs.com.")
    try:
        decoded = base64.b64decode(raw).decode("utf-8")
    except (binascii.Error, UnicodeDecodeError) as exc:
        raise SubsError("El enlace de descarga de yts-subs.com no es válido.") from exc

    url = urllib.parse.urljoin(base_url, decoded)
    parsed = urllib.parse.urlparse(url)
    base = urllib.parse.urlparse(base_url)
    host = parsed.hostname or ""
    same_site = host == base.hostname or host.endswith("." + (base.hostname or ""))
    if parsed.scheme not in ("http", "https") or not same_site:
        raise SubsError("El enlace de descarga no apunta a yts-subs.com.")
    return url


def parse_subdl_search(html: str) -> list[tuple[str, str, int | None]]:
    """Extrae (ruta, título, año) de la búsqueda de subdl.com."""
    starts = list(_SUBDL_LINK_RE.finditer(html))
    results: list[tuple[str, str, int | None]] = []
    for index, match in enumerate(starts):
        end = starts[index + 1].start() if index + 1 < len(starts) else len(html)
        block = html[match.end():end]
        heading = re.search(r"<h3\b[^>]*>(.*?)</h3>", block, re.S)
        if heading is None:
            continue
        text = unescape(heading.group(1)).strip()
        if not text:
            continue
        year_match = re.search(r"\((\d{4})\)\s*$", text)
        if year_match is None:
            title, year = text, None
        else:
            title = text[:year_match.start()].strip()
            year = int(year_match.group(1))
        if not title:
            continue
        results.append((match.group(1), title, year))
    return results


def parse_subdl_movie(html: str) -> list[tuple[int, bool, str, str]]:
    """Extrae (descargas, sordos, título, url) de la página de subdl.com."""
    starts = list(_SUBDL_LI_RE.finditer(html))
    results: list[tuple[int, bool, str, str]] = []
    for index, match in enumerate(starts):
        tag = match.group(0)
        if _DATA_ROW_RE.search(tag) is None:
            continue
        end = starts[index + 1].start() if index + 1 < len(starts) else len(html)
        block = html[match.end():end]
        downloads_match = re.search(r'data-downloads="([^"]*)"', tag)
        try:
            downloads = int(downloads_match.group(1)) if downloads_match else 0
        except ValueError:
            downloads = 0
        sordos = _DATA_HI_RE.search(tag) is not None
        heading = re.search(r"<h4\b[^>]*>(.*?)</h4>", block, re.S)
        title = unescape(heading.group(1)).strip() if heading else ""
        link_tag = re.search(r"<a\b[^>]*\bdata-subtitle-download\b[^>]*>", block, re.S)
        if link_tag is None:
            continue
        href_match = re.search(r'href="([^"]+)"', link_tag.group(0))
        if href_match is None:
            continue
        url = unescape(href_match.group(1))
        parsed = urllib.parse.urlparse(url)
        if parsed.scheme != "https" or (parsed.hostname or "") != "dl.subdl.com":
            continue
        results.append((downloads, sordos, title, url))
    return results


def default_run(cmd: list[str]) -> tuple[int, bytes]:
    """Ejecuta una orden y devuelve (código de salida, stdout)."""
    try:
        process = subprocess.run(cmd, capture_output=True, timeout=600)
    except subprocess.TimeoutExpired as exc:
        logging.warning("La orden %s agotó el tiempo: %s", cmd[0], exc)
        return 1, b""
    except OSError as exc:
        logging.warning("No se pudo ejecutar %s: %s", cmd[0], exc)
        return 1, b""
    if process.returncode != 0:
        logging.warning(
            "%s falló con código %s: %s",
            cmd[0],
            process.returncode,
            process.stderr.decode("utf-8", errors="replace").strip(),
        )
    return process.returncode, process.stdout


def _norm(text: str) -> str:
    return "".join(character for character in text.lower() if character.isalnum())


def _as_int(value: object) -> int:
    """Convierte a entero; los valores ausentes o no numéricos cuentan como 0."""
    try:
        return int(value)  # type: ignore[arg-type]
    except (TypeError, ValueError):
        return 0


async def _get(fetch: Fetch, url: str, site: str) -> bytes:
    try:
        return await fetch(url)
    except Exception as exc:
        raise SubsError(f"No se pudo consultar {site}: {exc}") from exc


def _write_subtitle(data: bytes, dest_path: str) -> None:
    part = dest_path + ".part"
    with open(part, "wb") as handle:
        handle.write(data)
    os.replace(part, dest_path)


def _remove_subtitle(path: str) -> None:
    """Borra el subtítulo descargado que se ha rechazado."""
    try:
        os.remove(path)
    except FileNotFoundError:
        pass
    except OSError as exc:
        logging.warning("No se pudo borrar el subtítulo rechazado %s: %s", path, exc)


def _has_ad(text: str) -> bool:
    return any(pattern.search(text) for pattern in AD_PATTERNS)


def strip_ads(path: str) -> int:
    """Quita las entradas de anuncio del .srt y lo renumera; devuelve cuántas."""
    # Importación local: subsync arrastra numpy y solo hace falta al usarlo.
    from .subsync import parse_srt, render_srt

    with open(path, "rb") as handle:
        cues = parse_srt(handle.read())
    kept = [cue for cue in cues if not _has_ad(cue[2])]
    removed = len(cues) - len(kept)
    if removed == 0 or not kept:
        return 0
    _write_subtitle(render_srt(kept), path)
    return removed


def video_duration(video: str, run: Run) -> float | None:
    """Duración del vídeo en segundos con ffprobe; None si no se puede medir."""
    command = [
        "ffprobe",
        "-v", "error",
        "-show_entries", "format=duration",
        "-of", "default=noprint_wrappers=1:nokey=1",
        video,
    ]
    try:
        code, out = run(command)
    except (subprocess.TimeoutExpired, OSError) as exc:
        logging.warning("No se pudo ejecutar ffprobe: %s", exc)
        return None
    if code != 0:
        logging.warning("ffprobe falló con código %s", code)
        return None
    try:
        return float(out.decode("utf-8", errors="replace").strip())
    except ValueError:
        logging.warning(
            "ffprobe no dio una duración válida: %r",
            out[:80].decode("utf-8", errors="replace"),
        )
        return None


def coverage(path: str, duration: float) -> float:
    """Fracción del vídeo que cubre el subtítulo, recortada a [0, 1].

    Cuenta el fin más tardío: hay .srt con entradas desordenadas.
    """
    from .subsync import parse_srt

    try:
        with open(path, "rb") as handle:
            cues = parse_srt(handle.read())
    except OSError as exc:
        logging.warning("No se pudo leer el subtítulo %s: %s", path, exc)
        return 0.0
    if not cues or duration <= 0:
        return 0.0
    return min(1.0, max(0.0, max(cue[1] for cue in cues) / duration))


def is_complete(path: str, duration: float | None, min_coverage: float) -> bool:
    """True si el subtítulo cubre lo suficiente o no se puede medir la duración."""
    if duration is None:
        return True
    return coverage(path, duration) >= min_coverage


def _accept_all(path: str) -> bool:
    return True


def _rejected_coverage(
    path: str, accept: Accept, duration: float | None, source: str
) -> float | None:
    """None si se acepta; si no, cobertura del rechazo (0 sin duración)."""
    if accept(path):
        return None
    ratio = coverage(path, duration) if duration is not None else 0.0
    logging.info(
        "Subtítulo de %s incompleto: cubre %d %% del vídeo.",
        source,
        round(ratio * 100),
    )
    return ratio


def _incomplete_message(coverage_ratio: float, duration: float | None) -> str:
    """Mensaje para cuando ningún candidato es completo."""
    if duration is None or duration <= 0:
        return "Solo hay subtítulos incompletos."
    best_minutes = round(coverage_ratio * duration / 60)
    total_minutes = round(duration / 60)
    return (
        "Solo hay subtítulos incompletos: el mejor cubre "
        f"{best_minutes} de {total_minutes} min."
    )


def _pick_subtitle(data: bytes, dest_path: str, provider: str) -> None:
    """Escribe en dest_path el .srt más grande del zip dentro de los límites."""
    try:
        archive = zipfile.ZipFile(io.BytesIO(data))
    except zipfile.BadZipFile as exc:
        raise SubsError(f"{provider} devolvió un zip dañado.") from exc
    with archive:
        members = [
            info for info in archive.infolist()
            if info.filename.lower().endswith(".srt")
            and MIN_SUB_BYTES <= info.file_size <= MAX_SUB_BYTES
        ]
        if not members:
            raise SubsError("El zip de subtítulos no trae ningún .srt válido.")
        best = max(members, key=lambda info: info.file_size)
        try:
            payload = archive.read(best)
        except zipfile.BadZipFile as exc:
            raise SubsError(f"{provider} devolvió un zip dañado.") from exc
    _write_subtitle(payload, dest_path)


def _choose_movie(
    results: list[tuple[str, str, int | None]], title: str, year: int | None
) -> tuple[str, str, int | None] | None:
    """Elige la película del año pedido y, si hay varias, la de título exacto."""
    candidates = [row for row in results if year is None or row[2] == year]
    if not candidates:
        return None
    wanted = _norm(title)
    return next(
        (row for row in candidates if _norm(row[1]) == wanted), candidates[0]
    )


def rank_opensubtitles(
    results: list[dict], title: str, year: int | None
) -> list[dict]:
    """Resultados válidos de opensubtitles.org, del mejor al peor."""
    valid: list[dict] = []
    for item in results:
        if not isinstance(item, dict):
            continue
        if item.get("SubFormat") != "srt":
            continue
        if item.get("SubSumCD") != "1":
            continue
        if item.get("SubForeignPartsOnly") != "0":
            continue
        if year is not None and item.get("MovieYear") != str(year):
            continue
        valid.append(item)
    wanted = _norm(title)

    def key(item: dict) -> tuple[bool, bool, int]:
        name_match = _norm(str(item.get("MovieName", ""))) == wanted
        not_hi = item.get("SubHearingImpaired") == "0"
        return (name_match, not_hi, _as_int(item.get("SubDownloadsCnt")))

    return sorted(valid, key=key, reverse=True)


def _episode_show(movie_name: str) -> str:
    """Serie de un episodio: lo que va entre las primeras comillas."""
    match = _EPISODE_SHOW_RE.search(str(movie_name))
    return match.group(1) if match else ""


def _rank_episode(
    results: list[dict], show: str, season: int, episode: int
) -> list[dict]:
    """Resultados válidos del episodio en opensubtitles.org, del mejor al peor."""
    valid: list[dict] = []
    for item in results:
        if not isinstance(item, dict):
            continue
        if item.get("SubFormat") != "srt":
            continue
        if item.get("SubSumCD") != "1":
            continue
        if item.get("SubForeignPartsOnly") != "0":
            continue
        if item.get("SeriesSeason") != str(season):
            continue
        if item.get("SeriesEpisode") != str(episode):
            continue
        valid.append(item)
    wanted = _norm(show)

    def key(item: dict) -> tuple[bool, bool, int]:
        name_match = _norm(_episode_show(item.get("MovieName", ""))) == wanted
        not_hi = item.get("SubHearingImpaired") == "0"
        return (name_match, not_hi, _as_int(item.get("SubDownloadsCnt")))

    return sorted(valid, key=key, reverse=True)


async def _from_yts(
    title: str,
    year: int | None,
    dest_path: str,
    fetch: Fetch,
    base_url: str,
    accept: Accept,
    duration: float | None,
) -> str:
    """Descarga de yts-subs.com el mejor subtítulo español."""
    site = PROVIDERS["yts-subs"]
    search_url = f"{base_url}/search/{urllib.parse.quote(title, safe='')}"
    search_html = _decode(await _get(fetch, search_url, site))
    chosen = _choose_movie(parse_search(search_html), title, year)
    if chosen is None:
        raise SubsError(f"yts-subs.com no tiene «{title}» ({year}).")

    movie_html = _decode(await _get(fetch, base_url + chosen[0], site))
    rows = parse_movie(movie_html)
    if not rows:
        raise SubsError(
            f"No hay subtítulos en español para «{title}» ({year}) en yts-subs.com."
        )
    best = max(rows, key=lambda row: row[0])

    download_html = _decode(await _get(fetch, base_url + best[1], site))
    zip_url = parse_download(download_html, base_url)
    data = await _get(fetch, zip_url, site)
    _pick_subtitle(data, dest_path, site)
    strip_ads(dest_path)
    ratio = _rejected_coverage(dest_path, accept, duration, site)
    if ratio is not None:
        _remove_subtitle(dest_path)
        raise _IncompleteSubs(f"El subtítulo de {site} está incompleto.", ratio)
    return dest_path


async def _opensubtitles_results(fetch: Fetch, url: str, site: str) -> list[dict]:
    """Consulta la API antigua y devuelve la lista de resultados."""
    body = await _get(fetch, url, site)
    try:
        results = json.loads(body)
    except (json.JSONDecodeError, UnicodeDecodeError) as exc:
        raise SubsError(
            "opensubtitles.org devolvió una respuesta no válida."
        ) from exc
    if not isinstance(results, list):
        raise SubsError("opensubtitles.org devolvió una respuesta no válida.")
    return results


async def _download_opensubtitles(
    chosen: dict, dest_path: str, fetch: Fetch, site: str
) -> None:
    """Descarga el .gz elegido, lo descomprime y lo escribe validado."""
    link = str(chosen.get("SubDownloadLink") or "")
    parsed = urllib.parse.urlparse(link)
    host = parsed.hostname or ""
    same_site = host == "opensubtitles.org" or host.endswith(".opensubtitles.org")
    if parsed.scheme != "https" or not same_site:
        raise SubsError("El enlace de descarga no apunta a opensubtitles.org.")
    data = await _get(fetch, link, site)
    try:
        payload = zlib.decompressobj(wbits=31).decompress(data, MAX_SUB_BYTES + 1)
    except (zlib.error, OSError, EOFError) as exc:
        raise SubsError("opensubtitles.org devolvió un fichero dañado.") from exc
    if not MIN_SUB_BYTES <= len(payload) <= MAX_SUB_BYTES:
        raise SubsError(
            f"El subtítulo de opensubtitles.org pesa {len(payload)} bytes, "
            "fuera del rango admitido."
        )
    _write_subtitle(payload, dest_path)


async def _try_download(
    chosen: dict, dest_path: str, fetch: Fetch, site: str
) -> SubsError | None:
    """Descarga un candidato; si falla, borra lo que hubiera y devuelve el error."""
    try:
        await _download_opensubtitles(chosen, dest_path, fetch, site)
    except SubsError as exc:
        logging.info("Candidato de %s descartado: %s", site, exc)
        _remove_subtitle(dest_path)
        return exc
    return None


async def _results_or_clean(
    fetch: Fetch, url: str, site: str, dest_path: str
) -> list[dict]:
    """Busca candidatos; si falla, borra el rechazado que hubiera en dest_path."""
    try:
        return await _opensubtitles_results(fetch, url, site)
    except SubsError:
        _remove_subtitle(dest_path)
        raise


async def _from_opensubtitles(
    title: str,
    year: int | None,
    dest_path: str,
    fetch: Fetch,
    opensubtitles_url: str,
    accept: Accept,
    max_candidates: int,
    duration: float | None,
) -> str:
    """Prueba los candidatos de opensubtitles.org (spa y luego spl)."""
    site = PROVIDERS["opensubtitles"]
    query = urllib.parse.quote(title.lower(), safe="")
    attempts = 0
    best_ratio = 0.0
    rejected = False
    failure: SubsError | None = None
    for language in ("spa", "spl"):
        if attempts >= max_candidates:
            break
        url = f"{opensubtitles_url}/search/query-{query}/sublanguageid-{language}"
        results = await _results_or_clean(fetch, url, site, dest_path)
        for chosen in rank_opensubtitles(results, title, year):
            if attempts >= max_candidates:
                break
            attempts += 1
            failure = await _try_download(chosen, dest_path, fetch, site)
            if failure is not None:
                continue
            strip_ads(dest_path)
            ratio = _rejected_coverage(dest_path, accept, duration, site)
            if ratio is None:
                return dest_path
            rejected = True
            best_ratio = max(best_ratio, ratio)
    if rejected:
        _remove_subtitle(dest_path)
        raise _IncompleteSubs(
            "El subtítulo de opensubtitles.org está incompleto.", best_ratio
        )
    if failure is not None:
        raise failure
    raise SubsError(
        f"opensubtitles.org no tiene subtítulos en español para «{title}» ({year})."
    )


async def _from_subdl(
    title: str,
    year: int | None,
    dest_path: str,
    fetch: Fetch,
    subdl_url: str,
    accept: Accept,
    duration: float | None,
) -> str:
    """Descarga de subdl.com el mejor subtítulo español."""
    site = PROVIDERS["subdl"]
    search_url = f"{subdl_url}/search/{urllib.parse.quote(title, safe='')}"
    search_html = _decode(await _get(fetch, search_url, site))
    chosen = _choose_movie(parse_subdl_search(search_html), title, year)
    if chosen is None:
        raise SubsError(f"subdl.com no tiene «{title}» ({year}).")

    movie_url = f"{subdl_url}{chosen[0]}/spanish"
    movie_html = _decode(await _get(fetch, movie_url, site))
    rows = parse_subdl_movie(movie_html)
    if not rows:
        raise SubsError(
            f"No hay subtítulos en español para «{title}» ({year}) en subdl.com."
        )
    best = max(rows, key=lambda row: (0 if row[1] else 1, row[0]))
    data = await _get(fetch, best[3], site)
    _pick_subtitle(data, dest_path, site)
    strip_ads(dest_path)
    ratio = _rejected_coverage(dest_path, accept, duration, site)
    if ratio is not None:
        _remove_subtitle(dest_path)
        raise _IncompleteSubs(f"El subtítulo de {site} está incompleto.", ratio)
    return dest_path


async def download_spanish(
    title: str,
    year: int | None,
    dest_path: str,
    fetch: Fetch,
    sources: Sequence[str] = SOURCES,
    base_url: str = DEFAULT_BASE_URL,
    opensubtitles_url: str = OPENSUBTITLES_URL,
    subdl_url: str = SUBDL_URL,
    accept: Accept = _accept_all,
    max_candidates: int = 5,
    duration: float | None = None,
) -> tuple[str, str]:
    """Prueba las fuentes en orden y devuelve (dest_path, proveedor)."""
    failures: list[str] = []
    best_incomplete: float | None = None
    for name in sources:
        if name == "yts-subs":
            attempt = _from_yts(
                title, year, dest_path, fetch, base_url, accept, duration
            )
        elif name == "opensubtitles":
            attempt = _from_opensubtitles(
                title,
                year,
                dest_path,
                fetch,
                opensubtitles_url,
                accept,
                max_candidates,
                duration,
            )
        elif name == "subdl":
            attempt = _from_subdl(
                title, year, dest_path, fetch, subdl_url, accept, duration
            )
        else:
            raise ValueError(
                f"Fuente de subtítulos desconocida: {name!r}. Válidas: {SOURCES}"
            )
        try:
            await attempt
        except SubsError as exc:
            logging.info("La fuente %s no dio subtítulos: %s", name, exc)
            if isinstance(exc, _IncompleteSubs):
                best_incomplete = max(best_incomplete or 0.0, exc.coverage_ratio)
            failures.append(f"{PROVIDERS[name]}: {str(exc).rstrip('.')}")
            continue
        return dest_path, PROVIDERS[name]
    if best_incomplete is not None:
        raise SubsError(_incomplete_message(best_incomplete, duration))
    detail = "; ".join(failures)
    raise SubsError(
        f"No encontré subtítulos en español para «{title}» ({year}): {detail}."
    )


async def download_episode_spanish(
    show: str,
    season: int,
    episode: int,
    dest_path: str,
    fetch: Fetch,
    opensubtitles_url: str = OPENSUBTITLES_URL,
    accept: Accept = _accept_all,
    max_candidates: int = 5,
    duration: float | None = None,
) -> tuple[str, str]:
    """Prueba los candidatos de opensubtitles.org para un episodio.

    Las demás fuentes no tienen episodios. Devuelve (dest_path, proveedor).
    """
    site = PROVIDERS["opensubtitles"]
    query = urllib.parse.quote(show.lower(), safe="")
    attempts = 0
    best_ratio = 0.0
    rejected = False
    failure: SubsError | None = None
    for language in ("spa", "spl"):
        if attempts >= max_candidates:
            break
        url = (
            f"{opensubtitles_url}/search/episode-{episode}/query-{query}"
            f"/season-{season}/sublanguageid-{language}"
        )
        results = await _results_or_clean(fetch, url, site, dest_path)
        for chosen in _rank_episode(results, show, season, episode):
            if attempts >= max_candidates:
                break
            attempts += 1
            failure = await _try_download(chosen, dest_path, fetch, site)
            if failure is not None:
                continue
            strip_ads(dest_path)
            ratio = _rejected_coverage(dest_path, accept, duration, site)
            if ratio is None:
                return dest_path, site
            rejected = True
            best_ratio = max(best_ratio, ratio)
    if rejected:
        _remove_subtitle(dest_path)
        raise SubsError(_incomplete_message(best_ratio, duration))
    if failure is not None:
        raise failure
    raise SubsError(
        f"opensubtitles.org no tiene subtítulos en español para «{show}» "
        f"S{season:02d}E{episode:02d}."
    )
