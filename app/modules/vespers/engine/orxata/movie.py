"""Procesar película: título y año, vídeo principal y montaje en la biblioteca."""

from __future__ import annotations

import logging
import os
import re
import shutil
from pathlib import Path
from typing import Callable

from .subs import tokens

VIDEO_EXTS = frozenset({".mp4", ".mkv", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".ts"})
COPY_CHUNK = 8 * 1024 * 1024
# La caché de páginas sucias cuenta contra el límite de memoria del servicio
# (MemoryHigh/MemoryMax); al llenarlo, CIFS falla al escribir con EFAULT.
# Cada FLUSH_EVERY bytes se vuelca a disco y se descartan las páginas.
FLUSH_EVERY = 64 * 1024 * 1024
Progress = Callable[[int, int], None]

_PAREN_YEAR = re.compile(r"\(((?:19|20)\d{2})\)")
_BARE_YEAR = re.compile(r"(?:^|[ ._])((?:19|20)\d{2})(?=[ ._\[\(]|$)")
_BLOCKS = re.compile(r"\[[^\]]*\]|\([^)]*\)")


class MovieError(Exception):
    """Error al procesar una película; el mensaje se muestra al usuario."""


def parse_title_year(name: str) -> tuple[str, int | None]:
    """Deduce el título y el año a partir del nombre del fichero o carpeta."""
    parenthesized = list(_PAREN_YEAR.finditer(name))
    if parenthesized:
        last = parenthesized[-1]
        return _clean_title(name[: last.start()]), int(last.group(1))

    for match in _BARE_YEAR.finditer(name):
        if match.start() == 0:
            continue
        return _clean_title(name[: match.start()]), int(match.group(1))

    without_extension = _strip_video_extension(name)
    return _clean_title(_BLOCKS.sub(" ", without_extension)), None


def find_video(content_path: str) -> str:
    """Devuelve el vídeo principal: el fichero suelto o el mayor de la carpeta."""
    if not os.path.isdir(content_path):
        if _extension(content_path) in VIDEO_EXTS:
            return content_path
        raise MovieError(f"«{os.path.basename(content_path)}» no es un vídeo.")

    best: str | None = None
    best_size = -1
    for folder, _dirs, files in os.walk(content_path):
        for name in files:
            if _extension(name) not in VIDEO_EXTS or "sample" in tokens(name):
                continue
            path = os.path.join(folder, name)
            try:
                size = os.path.getsize(path)
            except OSError:
                # Enlace roto o entrada ilegible: se ignora.
                continue
            if size > best_size:
                best_size = size
                best = path

    if best is None:
        raise MovieError(f"No hay ningún vídeo en {content_path}.")
    return best


def target_name(content_path: str, video: str) -> str:
    """Nombre de la carpeta de destino."""
    if os.path.isdir(content_path):
        return Path(content_path).name
    return Path(video).stem


def finalize(
    content_path: str,
    video: str,
    sub: str,
    target,
    year: int,
    progress: Progress | None = None,
) -> str:
    """Deja el vídeo y su .srt en <año>/<carpeta> y devuelve esa ruta relativa."""
    if not os.path.isfile(sub):
        raise MovieError(f"No se encuentra el subtítulo {sub}.")
    dest_rel = f"{year}/{target_name(content_path, video)}"
    files = [
        (video, os.path.basename(video)),
        (sub, f"{Path(video).stem}.srt"),
    ]
    transfer(content_path, files, target, dest_rel, progress)
    return dest_rel


def transfer(
    content_path: str,
    files: list[tuple[str, str]],
    target,
    dest_rel: str,
    progress: Progress | None = None,
    allow_existing: bool = False,
) -> None:
    """Mueve los ficheros indicados a dest_rel y borra el origen entero.

    `files` son pares (fichero de origen, ruta relativa dentro de dest_rel).
    Si todos admiten `try_rename` se mueven; si no, se copian por trozos.
    Con `allow_existing`, dest_rel puede existir (otra temporada de la serie),
    pero ninguno de los ficheros finales; si falla, solo se borra lo creado.
    """
    if not target.root_exists():
        raise MovieError(f"No se encuentra {target.shown}. Comprueba que está encendido el NAS.")
    existed = target.exists(dest_rel)
    if existed and not allow_existing:
        raise MovieError(f"Ya existe {target.shown}/{dest_rel}; no se ha tocado nada.")
    if allow_existing:
        for _src, rel in files:
            if target.exists(f"{dest_rel}/{rel}"):
                raise MovieError(
                    f"Ya existe {target.shown}/{dest_rel}/{rel}; "
                    "no se ha tocado nada."
                )
    new_dirs = _new_dirs(target, dest_rel, files) if allow_existing else []
    try:
        target.makedirs(dest_rel)
        for _src, rel in files:
            parent = os.path.dirname(rel)
            if parent:
                target.makedirs(f"{dest_rel}/{parent}")
    except OSError as exc:
        cleaned = _cleanup(target, dest_rel, files, allow_existing, new_dirs, existed)
        raise MovieError(
            _move_error(target.shown, dest_rel, content_path, exc, cleaned)
        ) from exc

    moved: list[tuple[str, str]] = []
    pending: list[tuple[str, str]] = list(files)
    try:
        for index, (src, rel) in enumerate(files):
            dest_file = f"{dest_rel}/{rel}"
            if target.try_rename(src, dest_file):
                moved.append((src, dest_file))
                continue
            if moved:
                stuck = _undo_moves(target, moved)
                if stuck:
                    raise MovieError(
                        _stuck_error(
                            target.shown,
                            dest_rel,
                            content_path,
                            OSError("no se pudo deshacer el renombrado"),
                            stuck,
                        )
                    )
                moved = []
            pending = list(files)
            break
        else:
            pending = []
    except MovieError:
        raise
    except OSError as exc:
        stuck = _undo_moves(target, moved)
        if stuck:
            raise MovieError(
                _stuck_error(target.shown, dest_rel, content_path, exc, stuck)
            ) from exc
        cleaned = _cleanup(target, dest_rel, files, allow_existing, new_dirs, existed)
        raise MovieError(
            _move_error(target.shown, dest_rel, content_path, exc, cleaned)
        ) from exc

    if pending:
        done = 0
        try:
            total = sum(os.path.getsize(src) for src, _rel in pending)
            for src, rel in pending:
                dest_file = f"{dest_rel}/{rel}"
                done = target.copy_in(src, dest_file, done, total, progress)
                if target.size(dest_file) != os.path.getsize(src):
                    raise OSError(
                        f"La copia de {os.path.basename(src)} quedó incompleta."
                    )
        except Exception as exc:
            cleaned = _cleanup(
                target, dest_rel, files, allow_existing, new_dirs, existed
            )
            raise MovieError(
                _move_error(target.shown, dest_rel, content_path, exc, cleaned)
            ) from exc

    try:
        _remove_origin(content_path)
    except OSError as exc:
        raise MovieError(
            f"Copiado a {target.shown}/{dest_rel}, "
            f"pero quedan restos en {content_path}: {exc}."
        ) from exc


def _clean_title(title: str) -> str:
    """Limpia el título deducido del nombre."""
    if " " not in title:
        title = title.replace(".", " ").replace("_", " ")
    return " ".join(title.rstrip(" -([.").split())


def folder_name(name: str) -> str:
    """Nombre de la carpeta de destino de un torrent puntual, sin acceder a disco."""
    return _strip_video_extension(name)


def _strip_video_extension(name: str) -> str:
    """Quita la extensión si es de vídeo."""
    stem, extension = os.path.splitext(name)
    return stem if extension.lower() in VIDEO_EXTS else name


def _extension(name: str) -> str:
    return os.path.splitext(name)[1].lower()


def _undo_moves(target, moved: list[tuple[str, str]]) -> list[tuple[str, str]]:
    """Deshace los movimientos ya hechos y devuelve los que no pudieron volver."""
    stuck: list[tuple[str, str]] = []
    for src, rel in reversed(moved):
        try:
            target.undo_rename(rel, src)
        except OSError as exc:
            stuck.append((src, rel))
            logging.warning("No se pudo deshacer el movimiento de %s: %s", src, exc)
    return stuck


def _move_error(
    shown: str, dest_rel: str, content_path: str, exc: BaseException, cleaned: bool
) -> str:
    """Mensaje de fallo indicando qué quedó en cada sitio."""
    message = f"No se pudo mover a {shown}/{dest_rel}: {exc}. Sigue en {content_path}."
    if not cleaned:
        message += f" Quedan restos en {shown}/{dest_rel}."
    return message


def _stuck_error(
    shown: str,
    dest_rel: str,
    content_path: str,
    exc: BaseException,
    stuck: list[tuple[str, str]],
) -> str:
    """Mensaje de fallo cuando algunos ficheros ya no pueden volver al origen."""
    names = ", ".join(os.path.basename(src) for src, _rel in stuck)
    return (
        f"No se pudo mover a {shown}/{dest_rel}: {exc}. "
        f"Quedaron en {shown}/{dest_rel}: {names}; "
        f"el resto sigue en {content_path}."
    )


def _new_dirs(target, dest_rel: str, files: list[tuple[str, str]]) -> list[str]:
    """Carpetas de dest_rel que aún no existían antes de crear ninguna."""
    seen: set[str] = set()
    missing: list[str] = []
    for _src, rel in files:
        current = dest_rel
        for part in os.path.dirname(rel).split("/"):
            if not part:
                continue
            current = f"{current}/{part}"
            if current in seen:
                continue
            seen.add(current)
            if not target.exists(current):
                missing.append(current)
    return missing


def _cleanup(
    target,
    dest_rel: str,
    files: list[tuple[str, str]],
    allow_existing: bool,
    new_dirs: list[str],
    existed: bool,
) -> bool:
    """Borra lo que dejó la copia a medias; False si quedan restos."""
    if not allow_existing:
        return _discard(target, dest_rel)
    return _discard_created(target, dest_rel, files, new_dirs, existed)


def _discard_created(
    target,
    dest_rel: str,
    files: list[tuple[str, str]],
    new_dirs: list[str],
    existed: bool,
) -> bool:
    """Con dest_rel compartido, borra solo los ficheros y carpetas creados.

    En SMB, `rmtree` del target ya elimina únicamente lo que creó esta copia.
    En local se borran los ficheros finales uno a uno y, después, las carpetas
    nuevas que hayan quedado vacías.
    """
    # Importación local: destinations importa este módulo.
    from .destinations import LocalTarget

    if not isinstance(target, LocalTarget):
        try:
            if target.exists(dest_rel):
                target.rmtree(dest_rel)
        except OSError as cleanup:
            logging.warning(
                "No se pudo borrar la copia a medias de %s: %s", dest_rel, cleanup
            )
            return False
        return True

    cleaned = True
    for _src, rel in files:
        path = os.path.join(target.path, dest_rel, rel)
        try:
            os.remove(path)
        except FileNotFoundError:
            pass
        except OSError as cleanup:
            logging.warning("No se pudo borrar %s: %s", path, cleanup)
            cleaned = False
    dirs = list(new_dirs)
    if not existed:
        dirs.append(dest_rel)
    for rel in sorted(set(dirs), key=lambda name: name.count("/"), reverse=True):
        path = os.path.join(target.path, rel)
        try:
            os.rmdir(path)
        except FileNotFoundError:
            pass
        except OSError as cleanup:
            logging.warning("No se pudo borrar la carpeta %s: %s", path, cleanup)
            cleaned = False
    return cleaned


def _discard(target, dest_rel: str) -> bool:
    """Borra la copia a medias; False si no se pudo y quedan restos."""
    try:
        if not target.exists(dest_rel):
            return True
        target.rmtree(dest_rel)
    except OSError as cleanup:
        logging.warning(
            "No se pudo borrar la copia a medias de %s: %s", dest_rel, cleanup
        )
        return False
    return True


def _remove_origin(path: str) -> None:
    """Borra el origen entero (carpeta o fichero suelto) si aún queda algo."""
    if not os.path.lexists(path):
        return
    if os.path.isdir(path) and not os.path.islink(path):
        shutil.rmtree(path)
    else:
        os.remove(path)
