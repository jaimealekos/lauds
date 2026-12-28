"""Decisiones puras, sin E/S, sobre guardias, siembra temporal y ciclo de vida.

No realiza ninguna operación de red ni de disco: recibe los hechos de cada
torrent y el estado del sistema de ficheros y devuelve las acciones a ejecutar.
"""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import PurePosixPath

from .config import Settings

SPACE_RESUME_FACTOR = 1.2
GiB = 1024 ** 3

_SECONDS_PER_HOUR = 3600
_SECONDS_PER_DAY = 86400


@dataclass(frozen=True)
class Facts:
    """Lo que service sabe de un torrent en este ciclo."""

    id: str
    kind: str
    state: str
    finished: bool
    ratio: float
    seeding_seconds: int
    finished_at: int | None
    save_path: str
    move_to: str | None
    moved: bool
    guard: str | None
    seeding_stopped: bool
    user_paused: bool


@dataclass(frozen=True)
class FsState:
    """Estado del sistema de ficheros en este ciclo."""

    mount_ok: bool
    free_bytes: int


@dataclass(frozen=True)
class Action:
    """Acción a ejecutar sobre un torrent."""

    kind: str
    id: str
    reason: str | None = None
    dest: str | None = None
    delete_files: bool = False


def seeding_should_stop(f: Facts, s: Settings) -> bool:
    """Indica si un puntual terminado ha cumplido su objetivo de siembra."""
    if f.kind != "puntual" or not f.finished or f.seeding_stopped:
        return False
    ratio = s.temp_seed_ratio
    hours = s.temp_seed_hours
    if ratio == 0 and hours == 0:
        return True
    if ratio > 0 and f.ratio >= ratio:
        return True
    return hours > 0 and f.seeding_seconds >= hours * _SECONDS_PER_HOUR


def _hangs_from(save_path: str, temp_root: str) -> bool:
    """Comprueba por componentes de ruta si `save_path` cuelga de `temp_root`."""
    if not save_path or not temp_root:
        return False
    path = PurePosixPath(save_path).parts
    root = PurePosixPath(temp_root).parts
    return path[: len(root)] == root


def plan(
    facts: list[Facts],
    fs: FsState,
    s: Settings,
    now: int,
    temp_root: str,
) -> list[Action]:
    """Devuelve las acciones a ejecutar en este ciclo, en orden de prioridad."""
    if not fs.mount_ok:
        return [
            Action("guard_pause", f.id, reason="mount")
            for f in facts
            if f.guard != "mount"
        ]

    actions: list[Action] = []
    released: set[str] = set()
    for f in facts:
        if f.guard == "mount":
            actions.append(Action("guard_release", f.id))
            released.add(f.id)

    candidates = [f for f in facts if f.id not in released]
    min_free = s.min_free_gb * GiB
    if fs.free_bytes < min_free:
        for f in candidates:
            if not f.finished and f.guard is None and not f.user_paused:
                actions.append(Action("guard_pause", f.id, reason="space"))
    if fs.free_bytes >= min_free * SPACE_RESUME_FACTOR:
        for f in candidates:
            if f.guard == "space":
                actions.append(Action("guard_release", f.id))

    for f in candidates:
        if (
            f.kind == "puntual"
            and f.finished
            and f.move_to
            and not f.moved
            and f.state != "moving"
            and f.guard is None
        ):
            actions.append(Action("move", f.id, dest=f.move_to))

    for f in candidates:
        if (
            seeding_should_stop(f, s)
            and f.guard is None
            and not (f.move_to and not f.moved)
        ):
            actions.append(Action("stop_seeding", f.id))

    if s.temp_autoremove_days > 0:
        for f in candidates:
            if (
                f.kind == "puntual"
                and f.seeding_stopped
                and f.finished_at is not None
                and now - f.finished_at >= s.temp_autoremove_days * _SECONDS_PER_DAY
            ):
                actions.append(
                    Action(
                        "auto_remove",
                        f.id,
                        delete_files=(not f.moved) and _hangs_from(f.save_path, temp_root),
                    )
                )

    return actions
