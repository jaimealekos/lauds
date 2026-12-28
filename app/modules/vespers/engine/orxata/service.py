"""Lógica de aplicación sobre engine y store: alta, acciones, ciclo y vistas.

Coordina el motor BitTorrent con el almacén, las rutas y los avisos, y devuelve
las estructuras con las formas de docs/API.md. No habla con libtorrent ni con la
web directamente.
"""

from __future__ import annotations

import asyncio
import logging
import os
import secrets
import shutil
import time
from collections import deque
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

import aiohttp

from . import destinations, movie, rules, series, subs, subsync
from .config import KINDS, Config, Settings, settings_from_dict
from .destinations import Destination, DestinationError
from .engine import AddRequest, EngineError, Event
from .inspect import InspectError, Parsed, parse_magnet_lines, parse_torrent
from .notify import Notifier
from .paths import PathError, Paths
from .rules import Facts, FsState
from .store import Store, StoreError, TorrentRecord

logger = logging.getLogger(__name__)

PENDING_TTL_S = 3600
MAX_RECENT_DIRS = 8
MIN_YEAR = 1900
MAX_YEAR = 2100
FETCH_MAX_BYTES = 10 * 1024 * 1024
MAX_MISSING_DETAIL = 220

_RECENT_KEY = "dirs.recent"
_FAVORITES_KEY = "dirs.favorites"
_PREVIEW_EXPIRED = "La vista previa caducó; vuelve a añadirlo."
_ACTIVE_STATES = ("metadata", "checking", "downloading", "moving")
_RUNNING_STAGES = ("subs", "sync", "moving")


class ServiceError(Exception):
    """Error de aplicación con un mensaje mostrable al usuario."""


class NotFound(ServiceError):
    """El recurso pedido no existe."""


class UnsyncedSubtitle(ServiceError):
    """El subtítulo quedó junto al vídeo sin sincronía fiable."""

    def __init__(self, message: str, unsynced: "_Unsynced"):
        super().__init__(message)
        self.unsynced = unsynced


@dataclass(frozen=True)
class _Unsynced:
    """Datos de un título parado a la espera de moverlo a mano.

    `files` son parejas (vídeo, subtítulo): una para una película y todas las
    de la serie cuando `series` es true.
    """

    destination: int
    year: int | None
    files: tuple[tuple[str, str], ...]
    series: bool
    source: str
    provider: str | None


@dataclass(frozen=True)
class _QueueItem:
    """Una película o serie en la cola de procesado."""

    id: str
    destination: int
    year: int | None
    force: bool = False


@dataclass(frozen=True)
class _Progress:
    """Avance de la copia de una película en proceso."""

    copied: int
    total: int
    started_at: float
    first: int = 0


def _owned_subtitle(video: str, path: str) -> bool:
    """True si `path` es el `<vídeo>.srt` o `<vídeo>.orig.srt` junto al vídeo."""
    stem = Path(video).stem
    return (
        os.path.dirname(os.path.abspath(path))
        == os.path.dirname(os.path.abspath(video))
        and os.path.basename(path) in (stem + ".srt", stem + ".orig.srt")
    )


def _remove_temp(path: str) -> None:
    """Borra un temporal propio, sin fallar si ya no está."""
    try:
        os.remove(path)
    except FileNotFoundError:
        pass
    except OSError as exc:
        logger.warning("No se pudo borrar el subtítulo temporal %s: %s", path, exc)


def _place_final_sub(video: str, sub: str, dest: str) -> str:
    """Deja el subtítulo español como `<vídeo>.srt` junto al vídeo.

    Un `<vídeo>.srt` previo distinto (el inglés que trae el torrent) pasa a
    `<vídeo>.orig.srt`, salvo que ese ya exista: entonces el previo lo dejó una
    preparación anterior y se sobrescribe. El temporal de la extracción o la
    descarga se mueve; el local se copia y su original no se toca. Si algo
    falla, el `<vídeo>.srt` previo vuelve a su sitio.
    """
    final = os.path.join(os.path.dirname(video), Path(video).stem + ".srt")
    if sub == final:
        return final
    original = os.path.join(os.path.dirname(video), Path(video).stem + ".orig.srt")
    renamed = os.path.exists(final) and not os.path.exists(original)
    if renamed:
        os.replace(final, original)
    try:
        if sub == dest:
            os.replace(sub, final)
        else:
            shutil.copyfile(sub, final)
    except OSError:
        if renamed:
            os.replace(original, final)
        raise
    return final


class TorrentService:
    """Capa de aplicación del cliente BitTorrent."""

    def __init__(
        self,
        config: Config,
        store: Store,
        engine,
        paths: Paths,
        notifier: Notifier,
        fs_probe: Callable[[], FsState] | None = None,
        clock: Callable[[], float] = time.time,
        fetch: subs.Fetch | None = None,
        run: subs.Run = subs.default_run,
        speech: subsync.Speech = subsync.default_speech,
    ):
        self._config = config
        self._store = store
        self._engine = engine
        self._paths = paths
        self._notifier = notifier
        self._fs_probe = fs_probe if fs_probe is not None else self._default_fs_probe
        self._clock = clock
        self._fetch = fetch if fetch is not None else self._default_fetch
        self._run = run
        self._speech = speech
        self._settings = store.load_settings()
        self._pending: dict[str, tuple[Parsed, str, float]] = {}
        self._last_fs: FsState | None = None
        self._limits_applied = False
        self._limits_error_notified = False
        self._space_low = False
        self._action_errors: set[tuple[str, str]] = set()
        self._queue: deque[_QueueItem] = deque()
        self._stage: dict[str, str] = {}
        self._process_errors: dict[str, str] = {}
        self._unsynced: dict[str, _Unsynced] = {}
        self._progress: dict[str, _Progress] = {}
        self._episodes: dict[str, tuple[int, int]] = {}
        self._worker: asyncio.Task | None = None

    # --- pendientes -------------------------------------------------------

    def _default_fs_probe(self) -> FsState:
        mount_ok = os.path.ismount(self._config.mount_point) and os.path.exists(
            self._config.marker_path
        )
        free_bytes = shutil.disk_usage(self._config.data_root).free if mount_ok else 0
        return FsState(mount_ok=mount_ok, free_bytes=free_bytes)

    async def _default_fetch(self, url: str) -> bytes:
        """GET con aiohttp, una sesión por llamada; la usan las tres fuentes.

        No sigue redirecciones (un 3xx es un error con su código) y lee el
        cuerpo por trozos hasta FETCH_MAX_BYTES.
        """
        timeout = aiohttp.ClientTimeout(total=self._config.subs_timeout_s)
        # Un User-Agent de navegador falso lo bloquea Cloudflare (dl.subdl.com).
        headers = {"User-Agent": "orxata/1.0"}
        async with aiohttp.ClientSession(timeout=timeout, headers=headers) as session:
            async with session.get(url, allow_redirects=False) as response:
                if 300 <= response.status < 400:
                    raise ServiceError(
                        f"La respuesta de {url} fue un redireccionamiento "
                        f"HTTP {response.status}."
                    )
                response.raise_for_status()
                chunks = bytearray()
                async for chunk in response.content.iter_chunked(65536):
                    chunks.extend(chunk)
                    if len(chunks) > FETCH_MAX_BYTES:
                        raise ServiceError(
                            f"La respuesta de {url} supera los "
                            f"{FETCH_MAX_BYTES} bytes."
                        )
                return bytes(chunks)

    def _purge_pending(self) -> None:
        now = self._clock()
        expired = [
            token
            for token, (_, _, created_at) in self._pending.items()
            if now - created_at > PENDING_TTL_S
        ]
        for token in expired:
            del self._pending[token]

    def _preview(self, token: str, parsed: Parsed, source: str | None = None) -> dict:
        return {
            "token": token,
            "id": parsed.id,
            "name": parsed.name,
            "size": parsed.size,
            "files": [
                {"index": entry.index, "path": entry.path, "size": entry.size}
                for entry in parsed.files
            ],
            "duplicate": self._engine.has(parsed.id),
            "source": source or parsed.source,
        }

    def _store_pending(self, parsed: Parsed, source: str) -> str:
        token = secrets.token_hex(16)
        self._pending[token] = (parsed, source, self._clock())
        return token

    def inspect_files(
        self, files: list[tuple[str, bytes]]
    ) -> tuple[list[dict], list[dict]]:
        self._purge_pending()
        previews: list[dict] = []
        errors: list[dict] = []
        for name, data in files:
            try:
                parsed = parse_torrent(data)
            except InspectError as exc:
                errors.append({"name": name, "message": str(exc)})
                continue
            token = self._store_pending(parsed, parsed.source)
            previews.append(self._preview(token, parsed))
        return previews, errors

    def inspect_magnets(self, text: str) -> tuple[list[dict], list[dict]]:
        self._purge_pending()
        parsed_items, failures = parse_magnet_lines(text)
        previews: list[dict] = []
        errors: list[dict] = []
        for parsed in parsed_items:
            token = self._store_pending(parsed, parsed.source)
            previews.append(self._preview(token, parsed))
        for name, message in failures:
            errors.append({"name": name, "message": message})
        return previews, errors

    def register_parsed(self, parsed: Parsed, source: str) -> dict:
        self._purge_pending()
        token = self._store_pending(parsed, source)
        return self._preview(token, parsed, source)

    def get_pending(self, token: str) -> dict:
        self._purge_pending()
        entry = self._pending.get(token)
        if entry is None:
            raise NotFound("La vista previa no existe o ha caducado.")
        parsed, source, _created_at = entry
        return self._preview(token, parsed, source)

    # --- alta -------------------------------------------------------------

    def _push_recent(self, path: str) -> None:
        recent = [
            item
            for item in (self._store.kv_get(_RECENT_KEY, []) or [])
            if item != path
        ]
        recent.insert(0, path)
        self._store.kv_set(_RECENT_KEY, recent[:MAX_RECENT_DIRS])

    @staticmethod
    def _result(token, id, name, status, message) -> dict:
        return {
            "token": token,
            "id": id,
            "name": name,
            "status": status,
            "message": message,
        }

    def _check_temp_collision(self, parsed: Parsed) -> None:
        """Rechaza una puntual cuyo nombre ya ocupa otra descarga en temp_root."""
        target = os.path.join(self._config.temp_root, parsed.name)
        if os.path.lexists(target):
            raise ServiceError(
                f"Ya existe {target}; no se añade otra descarga con el mismo nombre."
            )
        for record in self._store.list_torrents():
            if record.kind == "puntual" and record.name == parsed.name:
                raise ServiceError(
                    f"Ya hay una descarga puntual con el nombre {parsed.name}; "
                    "espera a que termine o bórrala antes de añadir otra."
                )

    def add_batch(
        self,
        items: list[dict],
        kind: str,
        share_sub: str | None,
        move_to: str | None,
        paused: bool,
    ) -> list[dict]:
        self._ensure_mounted("añadir")
        if kind not in KINDS:
            raise ServiceError(f"Tipo de alta no válido: {kind}.")
        self._purge_pending()
        if kind == "compartir":
            if not share_sub:
                raise ServiceError("Elige una subcarpeta de compartir.")
            try:
                save_path = self._paths.ensure_share_sub(share_sub)
            except PathError as exc:
                raise ServiceError(str(exc)) from exc
            record_share = os.path.basename(save_path)
            move_to = None
        else:
            save_path = self._config.temp_root
            os.makedirs(save_path, exist_ok=True)
            if move_to:
                try:
                    move_to = self._paths.validate_dest(move_to)
                except PathError as exc:
                    raise ServiceError(str(exc)) from exc
                self._push_recent(move_to)
            record_share = None

        results: list[dict] = []
        for item in items:
            token = item.get("token")
            priorities = item.get("priorities")
            entry = self._pending.get(token)
            if entry is None:
                results.append(
                    self._result(token, None, "", "error", _PREVIEW_EXPIRED)
                )
                continue
            parsed = entry[0]
            try:
                if priorities is not None and len(priorities) != len(parsed.files):
                    raise ServiceError("Número de prioridades distinto al de ficheros.")
                if self._engine.has(parsed.id):
                    added = self._engine.add_trackers(parsed.id, parsed.trackers)
                    results.append(
                        self._result(
                            token,
                            parsed.id,
                            parsed.name,
                            "merged",
                            f"Ya estaba; se añadieron {added} trackers.",
                        )
                    )
                else:
                    if kind == "puntual":
                        self._check_temp_collision(parsed)
                    request = AddRequest(
                        save_path=save_path,
                        torrent_data=parsed.data,
                        magnet=parsed.magnet,
                        file_priorities=priorities,
                        paused=paused,
                    )
                    id = self._engine.add(request)
                    try:
                        self._store.add_torrent(
                            TorrentRecord(
                                id=id,
                                name=parsed.name,
                                kind=kind,
                                share_sub=record_share,
                                save_path=save_path,
                                move_to=move_to,
                                added_at=int(self._clock()),
                            )
                        )
                    except Exception:
                        try:
                            self._engine.remove(id, False)
                        except Exception:
                            logger.exception(
                                "No se pudo deshacer el alta de %s", id
                            )
                        raise
                    results.append(
                        self._result(token, id, parsed.name, "added", "Añadido.")
                    )
            except Exception as exc:
                results.append(
                    self._result(token, parsed.id, parsed.name, "error", str(exc))
                )

        for result in results:
            if result["status"] in ("added", "merged") and result["token"] is not None:
                self._pending.pop(result["token"], None)
        return results

    def add_direct(
        self,
        files: list[tuple[str, bytes]],
        magnets: str,
        kind: str | None,
        share_sub: str | None,
        move_to: str | None,
    ) -> list[dict]:
        self._ensure_mounted("añadir")
        previews, errors = self.inspect_files(files)
        magnet_previews, magnet_errors = self.inspect_magnets(magnets)
        if kind is None:
            kind = self._settings.default_kind
        if share_sub is None:
            share_sub = self._settings.default_share_sub or None
        items = [
            {"token": preview["token"], "priorities": None}
            for preview in previews + magnet_previews
        ]
        results = self.add_batch(items, kind, share_sub, move_to, paused=False)
        error_results = [
            self._result(None, None, error["name"], "error", error["message"])
            for error in errors + magnet_errors
        ]
        return error_results + results

    # --- acciones ---------------------------------------------------------

    def _ensure_mounted(self, accion: str) -> None:
        if self._last_fs is not None and not self._last_fs.mount_ok:
            raise ServiceError(f"Disco no montado: no se puede {accion} ahora.")

    def _record(self, id: str) -> TorrentRecord:
        record = self._store.get_torrent(id)
        if record is None:
            raise NotFound(f"No existe el torrent {id}")
        return record

    def _real_save_path(self, record: TorrentRecord) -> str:
        status = self._engine.statuses().get(record.id)
        return status.save_path if status is not None else record.save_path

    def pause(self, id: str) -> None:
        self._record(id)
        self._engine.pause(id)
        self._store.update_torrent(id, user_paused=True)

    def resume(self, id: str) -> None:
        self._reject_if_processing(id)
        self._ensure_mounted("reanudar")
        self._record(id)
        self._engine.resume(id)
        self._store.update_torrent(
            id, user_paused=False, guard=None, seeding_stopped_at=None
        )
        self._process_errors.pop(id, None)
        self._unsynced.pop(id, None)

    def recheck(self, id: str) -> None:
        self._reject_if_processing(id)
        self._ensure_mounted("comprobar")
        self._record(id)
        self._engine.recheck(id)

    def reannounce(self, id: str) -> None:
        self._record(id)
        self._engine.reannounce(id)

    def set_file_priorities(self, id: str, priorities: list[int]) -> None:
        self._record(id)
        self._engine.set_file_priorities(id, priorities)

    def remove(self, id: str, delete_files: bool) -> None:
        if self._is_processing(id):
            raise ServiceError("Se está procesando; espera a que termine.")
        self._ensure_mounted("eliminar")
        self._record(id)
        if self._stage.get(id) == "queued":
            self._queue = deque(item for item in self._queue if item.id != id)
            del self._stage[id]
        status = self._engine.statuses().get(id)
        if status is not None:
            self._store.upsert_totals(
                id,
                status.name,
                status.uploaded,
                status.downloaded,
                status.seeding_seconds,
            )
        try:
            self._engine.remove(id, delete_files)
        except EngineError:
            logger.warning("El torrent %s ya no está en el motor", id)
        self._store.mark_totals_removed(id, int(self._clock()))
        self._store.delete_torrent(id)
        self._process_errors.pop(id, None)
        self._unsynced.pop(id, None)

    def bulk(self, ids: list[str], action: str) -> list[dict]:
        handlers = {
            "pause": self.pause,
            "resume": self.resume,
            "remove": lambda id: self.remove(id, False),
            "remove_files": lambda id: self.remove(id, True),
        }
        handle = handlers.get(action)
        results: list[dict] = []
        for id in ids:
            if handle is None:
                results.append(
                    {"id": id, "ok": False, "message": f"Acción no válida: {action}."}
                )
                continue
            try:
                handle(id)
                results.append({"id": id, "ok": True, "message": ""})
            except Exception as exc:
                results.append({"id": id, "ok": False, "message": str(exc)})
        return results

    # --- destinos de procesado -------------------------------------------

    @staticmethod
    def _destination_view(dest: Destination, paths: Paths) -> dict:
        return {
            "id": dest.id,
            "label": dest.label,
            "kind": dest.kind,
            "path": dest.path,
            "username": dest.username,
            "has_password": bool(dest.password),
            "shown": destinations.shown(dest, paths),
        }

    def list_destinations(self) -> list[dict]:
        return [
            self._destination_view(dest, self._paths)
            for dest in self._store.list_destinations()
        ]

    @staticmethod
    def _destination_fields(body: dict, base: Destination | None = None) -> tuple:
        def value(name: str, default):
            return body[name] if name in body else default

        label = value("label", base.label if base is not None else "")
        kind = value("kind", base.kind if base is not None else "")
        path = value("path", base.path if base is not None else "")
        username = value("username", base.username if base is not None else "")
        try:
            return destinations.validate(label, kind, path, username)
        except DestinationError as exc:
            raise ServiceError(str(exc)) from exc

    def _ensure_label_free(self, label: str, ignore_id: int | None = None) -> None:
        for existing in self._store.list_destinations():
            if existing.id != ignore_id and existing.label.casefold() == label.casefold():
                raise ServiceError(f"Ya hay un destino llamado «{label}».")

    async def _check_destination(self, dest: Destination) -> None:
        try:
            await asyncio.to_thread(destinations.check, dest)
        except DestinationError as exc:
            raise ServiceError(str(exc)) from exc

    async def add_destination(self, body: dict) -> dict:
        """Valida, comprueba la raíz y guarda un destino nuevo."""
        label, kind, path, username = self._destination_fields(body)
        self._ensure_label_free(label)
        password = body.get("password", "")
        if not isinstance(password, str):
            raise ServiceError("La contraseña no es válida.")
        await self._check_destination(
            Destination(0, label, kind, path, username, password)
        )
        try:
            saved = self._store.add_destination(label, kind, path, username, password)
        except StoreError as exc:
            raise ServiceError(str(exc)) from exc
        return self._destination_view(saved, self._paths)

    async def update_destination(self, id: int, body: dict) -> dict:
        """Valida, comprueba la raíz y actualiza un destino existente."""
        current = self._store.get_destination(id)
        if current is None:
            raise NotFound(f"No existe el destino {id}.")
        label, kind, path, username = self._destination_fields(body, current)
        self._ensure_label_free(label, ignore_id=id)
        password = body.get("password")
        if password is not None and not isinstance(password, str):
            raise ServiceError("La contraseña no es válida.")
        effective = current.password if password is None else password
        await self._check_destination(
            Destination(id, label, kind, path, username, effective)
        )
        try:
            saved = self._store.update_destination(
                id, label, kind, path, username, password
            )
        except StoreError as exc:
            raise ServiceError(str(exc)) from exc
        return self._destination_view(saved, self._paths)

    async def remove_destination(self, id: int) -> dict:
        """Borra un destino; NotFound si no existe."""
        if not self._store.remove_destination(id):
            raise NotFound(f"No existe el destino {id}.")
        return {"ok": True}

    # --- procesar película ------------------------------------------------

    def _is_processing(self, id: str) -> bool:
        return self._stage.get(id) in _RUNNING_STAGES

    def _reject_if_processing(self, id: str) -> None:
        """Rechaza reanudar, recomprobar o borrar mientras el id está en la cola."""
        stage = self._stage.get(id)
        if stage in _RUNNING_STAGES:
            raise ServiceError("Se está procesando; espera a que termine.")
        if stage == "queued":
            raise ServiceError(
                "Está en la cola de procesado; quítala borrándola o espera."
            )

    def _queue_position(self, id: str) -> int | None:
        for position, item in enumerate(self._queue, 1):
            if item.id == id:
                return position
        return None

    def _check_processable(self, id: str) -> TorrentRecord:
        """Devuelve el registro si es una descarga puntual terminada y sin guardia."""
        record = self._record(id)
        status = self._engine.statuses().get(id)
        if (
            record.kind != "puntual"
            or status is None
            or not status.finished
            or status.state in ("moving", "error")
            or record.guard
        ):
            raise ServiceError("Solo se pueden procesar descargas puntuales terminadas.")
        return record

    def _enqueue_one(self, id: str, destination: int, year: int | None) -> None:
        if self._store.get_torrent(id) is None:
            raise NotFound(f"No existe el torrent {id}")
        if id in self._stage:
            raise ServiceError("Ya está en la cola de procesado.")
        record = self._check_processable(id)
        is_series = series.looks_like_series(record.name)
        if is_series:
            # En las series el año no se usa: se ignora aunque llegue.
            year = None
        else:
            if year is None:
                year = movie.parse_title_year(record.name)[1]
            if year is None:
                raise ServiceError(
                    "Falta el año en el nombre: procésala sola y escríbelo."
                )
            if (
                isinstance(year, bool)
                or not isinstance(year, int)
                or not (MIN_YEAR <= year <= MAX_YEAR)
            ):
                raise ServiceError("Año no válido.")
        self._ensure_mounted("procesar")
        self._engine.pause(id)
        self._process_errors.pop(id, None)
        self._unsynced.pop(id, None)
        self._queue.append(_QueueItem(id, destination, year))
        self._stage[id] = "queued"

    def process_enqueue(
        self, ids: list[str], destination: int, years: dict[str, int] | None
    ) -> list[dict]:
        """Encola películas para procesarlas una a una en segundo plano.

        Devuelve un resultado por id, en orden: un fallo no para a los demás.
        """
        if (
            isinstance(destination, bool)
            or not isinstance(destination, int)
            or self._store.get_destination(destination) is None
        ):
            raise ServiceError("Elige un destino.")
        years = years or {}
        results: list[dict] = []
        for id in ids:
            try:
                self._enqueue_one(id, destination, years.get(id))
            except (ServiceError, EngineError) as exc:
                results.append({"id": id, "ok": False, "message": str(exc)})
            except Exception as exc:
                logger.exception("Fallo inesperado al encolar %s", id)
                results.append({"id": id, "ok": False, "message": str(exc)})
            else:
                results.append({"id": id, "ok": True, "message": ""})
        self._start_worker()
        return results

    def _start_worker(self) -> None:
        """Arranca el worker de la cola si hay algo y no está corriendo."""
        if self._queue and (self._worker is None or self._worker.done()):
            self._worker = asyncio.get_running_loop().create_task(
                self._process_worker()
            )

    def _force_one(self, id: str) -> None:
        if id not in self._unsynced:
            raise ServiceError(
                "Esta película no tiene un subtítulo pendiente de confirmar."
            )
        if id in self._stage:
            raise ServiceError("Ya está en la cola de procesado.")
        self._check_processable(id)
        self._ensure_mounted("procesar")
        entry = self._unsynced[id]
        if any(
            not os.path.exists(video) or not os.path.exists(sub)
            for video, sub in entry.files
        ):
            del self._unsynced[id]
            raise ServiceError(
                "El vídeo o el subtítulo ya no están junto a la descarga; "
                "vuelve a procesarla."
            )
        self._engine.pause(id)
        self._process_errors.pop(id, None)
        self._queue.append(
            _QueueItem(id, entry.destination, entry.year, force=True)
        )
        self._stage[id] = "queued"

    def process_force(self, ids: list[str]) -> list[dict]:
        """Encola el movimiento de películas con el subtítulo ya revisado.

        Devuelve un resultado por id, en orden: un fallo no para a los demás.
        """
        results: list[dict] = []
        for id in ids:
            try:
                self._force_one(id)
            except (ServiceError, EngineError) as exc:
                results.append({"id": id, "ok": False, "message": str(exc)})
            except Exception as exc:
                logger.exception("Fallo inesperado al mover a mano %s", id)
                results.append({"id": id, "ok": False, "message": str(exc)})
            else:
                results.append({"id": id, "ok": True, "message": ""})
        self._start_worker()
        return results

    async def _process_worker(self) -> None:
        """Procesa la cola de uno en uno; nunca muere a medias."""
        try:
            while self._queue:
                item = self._queue.popleft()
                try:
                    await self._process_one(item)
                except Exception as exc:
                    logger.exception("Fallo inesperado al procesar %s", item.id)
                    self._stage.pop(item.id, None)
                    try:
                        self._fail(item.id, exc)
                    except Exception:
                        logger.exception("No se pudo registrar el fallo de %s", item.id)
        finally:
            self._worker = None

    def _fail(self, id: str, exc: BaseException) -> None:
        record = self._store.get_torrent(id)
        name = record.name if record is not None else id
        logger.warning("No se pudo procesar %s: %s", id, exc)
        self._notifier.emit("error", "No se pudo procesar", f"{name}: {exc}", id)
        if record is not None:
            self._store.update_torrent(id, user_paused=True)
        self._process_errors[id] = str(exc)
        if isinstance(exc, UnsyncedSubtitle):
            self._unsynced[id] = exc.unsynced

    @staticmethod
    def _coverage_percent(path: str, duration: float | None) -> int:
        if duration is None or duration <= 0:
            return 0
        return round(subs.coverage(path, duration) * 100)

    def _local_subtitle(
        self,
        video: str,
        local: str,
        dest: str,
        duration: float | None,
        accept: Callable[[str], bool],
        origin: str,
    ) -> str | None:
        """Quita anuncios al local y lo descarta si es incompleto.

        Solo se toca el fichero si es el `<vídeo>.srt` o `.orig.srt` junto al
        vídeo; cualquier otro se copia antes a dest y la copia se limpia.
        """
        if _owned_subtitle(video, local):
            candidate = local
        elif local == dest:
            candidate = dest
        else:
            shutil.copyfile(local, dest)
            candidate = dest
        subs.strip_ads(candidate)
        if accept(candidate):
            return candidate
        logger.info(
            "%s: se descarta el subtítulo local incompleto (cubre %d %% del vídeo).",
            origin,
            self._coverage_percent(candidate, duration),
        )
        if candidate == dest:
            _remove_temp(dest)
        return None

    async def _find_subtitle(
        self, record: TorrentRecord, content_path: str
    ) -> tuple[str, str, str, str | None]:
        """Busca el vídeo y deja el subtítulo español junto a él.

        Orden: incrustado, local, descargado. Devuelve (vídeo, subtítulo,
        origen, proveedor); el proveedor solo existe si se descargó.
        """
        title, year = movie.parse_title_year(record.name)
        video = await asyncio.to_thread(movie.find_video, content_path)
        dest = os.path.join(os.path.dirname(video), Path(video).stem + ".es.srt")
        duration = await asyncio.to_thread(subs.video_duration, video, self._run)

        def accept(path: str) -> bool:
            return subs.is_complete(path, duration, self._config.subs_min_coverage)

        sub: str | None = None
        source = ""
        provider: str | None = None
        sub = await asyncio.to_thread(subs.extract_embedded, video, dest, self._run)
        if sub is not None:
            subs.strip_ads(sub)
            if accept(sub):
                source = "embedded"
            else:
                logger.info(
                    "Película: se descarta el subtítulo incrustado incompleto "
                    "(cubre %d %% del vídeo).",
                    self._coverage_percent(sub, duration),
                )
                _remove_temp(sub)
                sub = None
        if sub is None and os.path.isdir(content_path):
            local = await asyncio.to_thread(
                subs.find_local_spanish, content_path, video
            )
            if local is not None:
                sub = await asyncio.to_thread(
                    self._local_subtitle,
                    video,
                    local,
                    dest,
                    duration,
                    accept,
                    "Película",
                )
                if sub is not None:
                    source = "local"
        if sub is None:
            try:
                sub, provider = await subs.download_spanish(
                    title,
                    year,
                    dest,
                    self._fetch,
                    self._config.subs_sources,
                    self._config.subs_url,
                    accept=accept,
                    max_candidates=self._config.subs_max_candidates,
                    duration=duration,
                )
            except (subs.SubsError, OSError) as exc:
                raise ServiceError(f"{exc} No se ha tocado nada.") from exc
            source = "downloaded"
        sub = await asyncio.to_thread(_place_final_sub, video, sub, dest)
        return video, sub, source, provider

    def _cleanup_temp_sub(self, content_path: str, sub: str) -> None:
        """Borra el .srt temporal de un fichero suelto ya copiado a la biblioteca."""
        if Paths.is_under(sub, content_path):
            return
        if not Paths.is_under(sub, self._config.temp_root):
            return
        try:
            os.remove(sub)
        except OSError as exc:
            logger.warning("No se pudo borrar el subtítulo temporal %s: %s", sub, exc)

    async def _process_one(self, item: _QueueItem) -> None:
        id = item.id
        try:
            try:
                record = self._check_processable(id)
                self._ensure_mounted("procesar")
            except ServiceError as exc:
                logger.info("Se descarta %s de la cola de procesado: %s", id, exc)
                self._release_discarded(id, str(exc))
                return
            try:
                await self._process_steps(item, record)
            except Exception as exc:
                self._fail(id, exc)
        finally:
            self._stage.pop(id, None)
            self._progress.pop(id, None)
            self._episodes.pop(id, None)

    def _release_discarded(self, id: str, reason: str) -> None:
        """Reanuda una descarga encolada en pausa que ya no se va a procesar.

        Si no se puede reanudar (pausa del usuario, guardia o siembra parada),
        anota el motivo y la marca como pausada para que se vea en la interfaz.
        """
        record = self._store.get_torrent(id)
        if record is None:
            return
        if (
            not record.user_paused
            and record.guard is None
            and record.seeding_stopped_at is None
        ):
            try:
                self._engine.resume(id)
            except EngineError as exc:
                logger.info("No se pudo reanudar %s tras descartar la cola: %s", id, exc)
                self._store.update_torrent(id, user_paused=True)
                self._process_errors[id] = f"{reason} (no se pudo reanudar: {exc})"
            return
        self._store.update_torrent(id, user_paused=True)
        self._process_errors[id] = reason

    async def _process_steps(self, item: _QueueItem, record: TorrentRecord) -> None:
        id = item.id
        # Desde aquí el elemento cuenta como en curso para wait_processing.
        self._stage[id] = "subs"
        status = self._engine.statuses()[id]
        content_path = f"{status.save_path}/{record.name}"
        if not await asyncio.to_thread(os.path.exists, content_path):
            raise ServiceError(f"No se encuentra {content_path}.")
        destination = self._store.get_destination(item.destination)
        if destination is None:
            raise ServiceError(
                "El destino ya no existe; vuelve a procesarla eligiendo otro."
            )

        if item.force:
            await self._process_forced(item, record, content_path, destination)
            return

        episodes = await asyncio.to_thread(series.find_episodes, content_path)
        if episodes:
            await self._process_series(
                item, record, content_path, episodes, destination
            )
            return
        if item.year is None:
            raise ServiceError(
                "Falta el año en el nombre: procésala sola y escríbelo."
            )
        video, sub, source, provider = await self._find_subtitle(
            record, content_path
        )

        self._stage[id] = "sync"
        result = await asyncio.to_thread(subsync.sync, video, sub, sub, self._speech)
        if result.status not in ("ok", "fixed"):
            raise UnsyncedSubtitle(
                f"Subtítulo sin sincronía fiable: {result.message} "
                "Queda junto al vídeo: si está bien, pulsa «Mover igualmente».",
                _Unsynced(
                    item.destination,
                    item.year,
                    ((video, sub),),
                    False,
                    source,
                    provider,
                ),
            )
        sub = result.path

        on_progress = self._copy_progress(id)
        self._stage[id] = "moving"
        target = destinations.open_target(destination)
        dest_rel = await asyncio.to_thread(
            movie.finalize, content_path, video, sub, target, item.year, on_progress
        )
        self._cleanup_temp_sub(content_path, sub)
        # remove rechaza los ids en proceso: la película ya está en su sitio.
        self._stage.pop(id, None)
        shown = f"{destinations.shown(destination, self._paths)}/{dest_rel}"
        self._notify_processed(record, shown, source, provider, False)

    async def _process_forced(
        self,
        item: _QueueItem,
        record: TorrentRecord,
        content_path: str,
        destination: Destination,
    ) -> None:
        """Mueve un título con el subtítulo ya revisado a mano."""
        id = item.id
        force_entry = self._unsynced.pop(id, None)
        if force_entry is None:
            raise ServiceError(
                "No hay datos del subtítulo revisado; vuelve a procesarla."
            )
        self._stage[id] = "moving"
        if force_entry.series:
            await self._force_series(
                item, record, force_entry, content_path, destination
            )
            return

        video, sub = force_entry.files[0]
        try:
            target = destinations.open_target(destination)
            dest_rel = await asyncio.to_thread(
                movie.finalize,
                content_path,
                video,
                sub,
                target,
                item.year,
                self._copy_progress(id),
            )
        except Exception:
            # El subtítulo revisado sigue disponible para reintentar.
            self._unsynced[id] = force_entry
            raise
        self._cleanup_temp_sub(content_path, sub)
        self._stage.pop(id, None)
        shown = f"{destinations.shown(destination, self._paths)}/{dest_rel}"
        self._notify_processed(
            record, shown, force_entry.source, force_entry.provider, True
        )

    async def _force_series(
        self,
        item: _QueueItem,
        record: TorrentRecord,
        force_entry: _Unsynced,
        content_path: str,
        destination: Destination,
    ) -> None:
        """Mueve una serie cuyo subtítulo por episodio se revisó a mano."""
        try:
            move_files = []
            for video, sub in force_entry.files:
                pair = series.episode_of(os.path.basename(video))
                if pair is None:
                    raise ServiceError(
                        f"No se encuentra el episodio en {os.path.basename(video)}."
                    )
                move_files.append((series.Episode(video, *pair), sub))
            await self._move_series(
                item, record, move_files, content_path, destination
            )
        except Exception:
            self._unsynced[item.id] = force_entry
            raise
        self._finish_series(
            item, record, destination, len(force_entry.files), reviewed=True
        )

    def _copy_progress(self, id: str) -> Callable[[int, int], None]:
        """Devuelve el callback que apunta el avance de la copia al NAS."""

        def on_progress(copied: int, total: int) -> None:
            entry = self._progress.get(id)
            first = copied if entry is None else entry.first
            started = self._clock() if entry is None else entry.started_at
            self._progress[id] = _Progress(copied, total, started, first)

        return on_progress

    async def _find_episode_subtitle(
        self,
        show: str,
        episode: series.Episode,
        content_path: str,
        reasons: dict[str, str],
    ) -> tuple[str, str] | None:
        """Deja el subtítulo español del episodio junto al vídeo, o None.

        Orden: incrustado, local y descargado. Si la descarga falla, guarda el
        motivo en `reasons` para el mensaje final.
        """
        video = episode.path
        dest = os.path.join(os.path.dirname(video), Path(video).stem + ".es.srt")
        duration = await asyncio.to_thread(subs.video_duration, video, self._run)

        def accept(path: str) -> bool:
            return subs.is_complete(path, duration, self._config.subs_min_coverage)

        origin = f"Episodio {episode.code}"
        sub = await asyncio.to_thread(subs.extract_embedded, video, dest, self._run)
        if sub is not None:
            subs.strip_ads(sub)
            if not accept(sub):
                logger.info(
                    "%s: se descarta el subtítulo incrustado incompleto "
                    "(cubre %d %% del vídeo).",
                    origin,
                    self._coverage_percent(sub, duration),
                )
                _remove_temp(sub)
                sub = None
        if sub is None and os.path.isdir(content_path):
            local = await asyncio.to_thread(
                subs.find_local_spanish,
                content_path,
                video,
                (episode.season, episode.episode),
            )
            if local is not None:
                sub = await asyncio.to_thread(
                    self._local_subtitle,
                    video,
                    local,
                    dest,
                    duration,
                    accept,
                    origin,
                )
        if sub is None:
            if "opensubtitles" not in self._config.subs_sources:
                return None
            try:
                sub, _provider = await subs.download_episode_spanish(
                    show,
                    episode.season,
                    episode.episode,
                    dest,
                    self._fetch,
                    accept=accept,
                    max_candidates=self._config.subs_max_candidates,
                    duration=duration,
                )
            except (subs.SubsError, OSError) as exc:
                logger.info("Sin subtítulo para %s: %s", episode.code, exc)
                reasons[episode.code] = f"opensubtitles.org: {exc}"
                return None
        sub = await asyncio.to_thread(_place_final_sub, video, sub, dest)
        return video, sub

    @staticmethod
    def _missing_message(missing: list[str], reasons: dict[str, str]) -> str:
        """Mensaje de episodios sin subtítulo, con el motivo si lo hay."""
        parts = [
            f"{code} ({reasons[code]})" if code in reasons else code
            for code in missing
        ]
        detail = ", ".join(parts)
        if len(detail) > MAX_MISSING_DETAIL:
            detail = detail[: MAX_MISSING_DETAIL - 1] + "…"
        return f"Sin subtítulo español: {detail}. No se ha movido nada."

    async def _process_series(
        self,
        item: _QueueItem,
        record: TorrentRecord,
        content_path: str,
        episodes: list[series.Episode],
        destination: Destination,
    ) -> None:
        """Busca y sincroniza el subtítulo de cada episodio y mueve la serie."""
        id = item.id
        title = series.show_title(record.name)[0]
        total = len(episodes)
        self._episodes[id] = (0, total)
        move_files: list[tuple[series.Episode, str]] = []
        missing: list[str] = []
        reasons: dict[str, str] = {}
        unsynced: list[str] = []
        for done, episode in enumerate(episodes, 1):
            self._stage[id] = "subs"
            found = await self._find_episode_subtitle(
                title, episode, content_path, reasons
            )
            if found is None:
                missing.append(episode.code)
            else:
                video, sub = found
                self._stage[id] = "sync"
                result = await asyncio.to_thread(
                    subsync.sync, video, sub, sub, self._speech
                )
                if result.status not in ("ok", "fixed"):
                    unsynced.append(episode.code)
                else:
                    sub = result.path
                move_files.append((episode, sub))
            self._episodes[id] = (done, total)
        if missing:
            raise ServiceError(self._missing_message(missing, reasons))
        if unsynced:
            raise UnsyncedSubtitle(
                f"Subtítulos sin sincronía fiable: {', '.join(unsynced)}. "
                "Quedan junto a los vídeos: si están bien, pulsa "
                "«Mover igualmente».",
                _Unsynced(
                    item.destination,
                    None,
                    tuple((episode.path, sub) for episode, sub in move_files),
                    True,
                    "",
                    None,
                ),
            )
        await self._move_series(
            item, record, move_files, content_path, destination
        )
        self._finish_series(item, record, destination, total, reviewed=False)

    async def _move_series(
        self,
        item: _QueueItem,
        record: TorrentRecord,
        files: list[tuple[series.Episode, str]],
        content_path: str,
        destination: Destination,
    ) -> None:
        """Copia los vídeos y sus .srt a show_folder/show_folder Sxx."""
        title = series.show_title(record.name)[0]
        dest_rel = series.show_folder(title)
        pairs: list[tuple[str, str]] = []
        for episode, sub in files:
            video = episode.path
            folder = series.season_folder(title, episode.season)
            pairs.append((video, f"{folder}/{os.path.basename(video)}"))
            pairs.append((sub, f"{folder}/{Path(video).stem}.srt"))
        self._stage[item.id] = "moving"
        target = destinations.open_target(destination)
        await asyncio.to_thread(
            movie.transfer,
            content_path,
            pairs,
            target,
            dest_rel,
            self._copy_progress(item.id),
            True,
        )

    def _finish_series(
        self,
        item: _QueueItem,
        record: TorrentRecord,
        destination: Destination,
        episodes: int,
        reviewed: bool,
    ) -> None:
        """Quita el torrent y avisa de la serie procesada."""
        self._episodes.pop(item.id, None)
        self._stage.pop(item.id, None)
        title = series.show_title(record.name)[0]
        dest_rel = series.show_folder(title)
        shown = f"{destinations.shown(destination, self._paths)}/{dest_rel}"
        self._notify_series_processed(record, title, shown, episodes, reviewed)

    def _notify_series_processed(
        self,
        record: TorrentRecord,
        title: str,
        shown: str,
        episodes: int,
        reviewed: bool,
    ) -> None:
        try:
            self.remove(record.id, delete_files=False)
        except Exception as exc:
            logger.warning(
                "Serie %s movida, pero no se pudo quitar el torrent: %s",
                record.id,
                exc,
            )
            self._notifier.emit(
                "error",
                "Serie movida",
                f"Serie movida a {shown} pero no se pudo quitar el torrent: {exc}",
                record.id,
            )
            return
        note = " · sincronía revisada a mano" if reviewed else ""
        self._notifier.emit(
            "success",
            "Serie procesada",
            f"{title} → {shown} · {episodes} episodios{note}",
            record.id,
        )

    def _notify_processed(
        self,
        record: TorrentRecord,
        shown: str,
        source: str,
        provider: str | None,
        reviewed: bool = False,
    ) -> None:
        try:
            self.remove(record.id, delete_files=False)
        except Exception as exc:
            logger.warning(
                "Película %s movida, pero no se pudo quitar el torrent: %s",
                record.id,
                exc,
            )
            self._notifier.emit(
                "error",
                "Película movida",
                f"Película movida a {shown} pero no se pudo quitar el torrent: {exc}",
                record.id,
            )
            return
        origin = {
            "local": "de la descarga",
            "embedded": "pista del vídeo",
            "downloaded": f"de {provider}",
        }[source]
        title = movie.parse_title_year(record.name)[0]
        note = " · sincronía revisada a mano" if reviewed else ""
        self._notifier.emit(
            "success",
            "Película procesada",
            f"{title} → {shown} · subtítulo {origin}{note}",
            record.id,
        )

    async def drain_processing(self) -> None:
        """Espera a que el worker termine la cola entera."""
        worker = self._worker
        if worker is not None:
            await worker

    async def wait_processing(self) -> None:
        """Descarta la cola y para la película en curso si aún no ha movido nada.

        En `subs` y `sync` no se ha tocado nada (solo se deja el subtítulo junto
        al vídeo): se cancela, sin aviso ni `process_error`, porque esperar
        podría pasar de los 1800 s de ffmpeg. En `moving` se espera a que acabe
        la copia. El hilo bloqueante de una etapa cancelada termina por su cuenta.
        """
        for item in self._queue:
            self._stage.pop(item.id, None)
            self._release_discarded(
                item.id, "Se descartó la cola al apagar el servicio."
            )
        self._queue.clear()
        worker = self._worker
        if worker is None:
            return
        cancelled = [
            id
            for id, stage in self._stage.items()
            if stage in ("subs", "sync")
        ]
        if cancelled:
            worker.cancel()
        await asyncio.gather(worker, return_exceptions=True)
        for id in cancelled:
            self._release_discarded(
                id, "Se canceló el procesado al apagar el servicio."
            )

    # --- ajustes ----------------------------------------------------------

    def settings(self) -> Settings:
        return self._settings

    def update_settings(self, partial: dict) -> Settings:
        self._settings = settings_from_dict(partial, self._settings)
        self._store.save_settings(self._settings)
        self._push_limits()
        return self._settings

    # --- ciclo ------------------------------------------------------------

    def _notify_fs_changes(self, fs: FsState) -> None:
        previous_ok = self._last_fs.mount_ok if self._last_fs is not None else True
        if previous_ok and not fs.mount_ok:
            self._notifier.emit(
                "error",
                "Disco no montado",
                f"Disco no montado ({self._config.mount_point}): todo en pausa.",
            )
        elif not previous_ok and fs.mount_ok:
            self._notifier.emit(
                "success",
                "Disco disponible",
                "Disco de nuevo disponible: se reanuda.",
            )

    def _push_limits(self) -> None:
        self._engine.apply_limits(
            self._settings.down_limit_kib,
            self._settings.up_limit_kib,
            self._settings.max_active_downloads,
            self._settings.upnp,
        )

    def _facts(self, record: TorrentRecord, status) -> Facts:
        return Facts(
            id=record.id,
            kind=record.kind,
            state=status.state,
            finished=status.finished,
            ratio=status.ratio,
            seeding_seconds=status.seeding_seconds,
            finished_at=record.finished_at,
            save_path=status.save_path,
            move_to=record.move_to,
            moved=record.moved,
            guard=record.guard,
            seeding_stopped=record.seeding_stopped_at is not None,
            user_paused=record.user_paused,
        )

    def _apply_action(self, action: rules.Action) -> None:
        kind = action.kind
        if kind == "guard_pause":
            self._engine.pause(action.id)
            self._store.update_torrent(action.id, guard=action.reason)
        elif kind == "guard_release":
            self._store.update_torrent(action.id, guard=None)
            record = self._store.get_torrent(action.id)
            if (
                record is not None
                and not record.user_paused
                and record.seeding_stopped_at is None
            ):
                self._engine.resume(action.id)
        elif kind == "move":
            self._engine.move(action.id, action.dest)
        elif kind == "stop_seeding":
            self._engine.pause(action.id)
            self._store.update_torrent(
                action.id, seeding_stopped_at=int(self._clock())
            )
        elif kind == "auto_remove":
            record = self._store.get_torrent(action.id)
            if record is None:
                raise NotFound(f"No existe el torrent {action.id}")
            save_path = self._real_save_path(record)
            delete_files = not record.moved and Paths.is_under(
                save_path, self._config.temp_root
            )
            self.remove(action.id, delete_files)
        else:
            raise ServiceError(f"Acción desconocida: {kind}.")

    def tick(self) -> None:
        fs = self._fs_probe()
        self._notify_fs_changes(fs)
        self._last_fs = fs
        umbral_rearme = (
            self._settings.min_free_gb * rules.GiB * rules.SPACE_RESUME_FACTOR
        )
        if fs.mount_ok and fs.free_bytes >= umbral_rearme:
            self._space_low = False
        if not self._limits_applied:
            try:
                self._push_limits()
                self._limits_applied = True
                self._limits_error_notified = False
            except Exception as exc:
                logger.error("Fallo al aplicar los límites: %s", exc)
                if not self._limits_error_notified:
                    self._notifier.emit("error", "Error en el ciclo", str(exc))
                    self._limits_error_notified = True

        statuses = self._engine.statuses()
        facts = []
        for record in self._store.list_torrents():
            if record.id in self._stage:
                continue
            status = statuses.get(record.id)
            if status is not None:
                facts.append(self._facts(record, status))

        actions = rules.plan(
            facts, fs, self._settings, int(self._clock()), self._config.temp_root
        )
        for action in actions:
            key = (action.kind, action.id)
            try:
                self._apply_action(action)
            except Exception as exc:
                logger.error(
                    "Fallo al ejecutar %s en %s: %s", action.kind, action.id, exc
                )
                if key not in self._action_errors:
                    self._notifier.emit(
                        "error", "Error en el ciclo", str(exc), action.id
                    )
                    self._action_errors.add(key)
            else:
                self._action_errors.discard(key)
                if (
                    action.kind == "guard_pause"
                    and action.reason == "space"
                    and not self._space_low
                ):
                    self._notifier.emit(
                        "warning",
                        "Poco espacio",
                        "Poco espacio libre: descargas en pausa.",
                    )
                    self._space_low = True

        for record in self._store.list_torrents():
            status = statuses.get(record.id)
            if status is not None:
                self._store.upsert_totals(
                    record.id,
                    status.name,
                    status.uploaded,
                    status.downloaded,
                    status.seeding_seconds,
                )

    # --- eventos ----------------------------------------------------------

    def handle_events(self, events: list[Event]) -> None:
        for event in events:
            try:
                self._handle_event(event)
            except Exception:
                logger.exception(
                    "Fallo al procesar el evento %s de %s", event.kind, event.id
                )

    def _handle_event(self, event: Event) -> None:
        if event.kind == "delete_failed":
            self._notifier.emit(
                "error",
                "Borrado fallido",
                f"No se pudieron borrar los ficheros de {event.detail}",
                event.id,
            )
            return
        record = self._store.get_torrent(event.id)
        if record is None:
            return
        if event.kind == "finished":
            if record.finished_at is None:
                self._store.update_torrent(
                    event.id, finished_at=int(self._clock())
                )
                if self._settings.notify_finished:
                    self._notifier.emit(
                        "success",
                        "Descarga terminada",
                        f"Descarga terminada: {record.name}",
                        event.id,
                    )
        elif event.kind == "metadata":
            self._store.update_torrent(event.id, name=event.detail)
        elif event.kind == "error":
            if self._settings.notify_errors:
                self._notifier.emit(
                    "error",
                    "Error",
                    f"Error en {record.name}: {event.detail}",
                    event.id,
                )
        elif event.kind == "moved":
            self._store.update_torrent(
                event.id, moved=True, save_path=event.detail
            )
            shown = self._paths.to_windows(event.detail) or event.detail
            self.remove(event.id, delete_files=False)
            self._notifier.emit(
                "info",
                "Torrent movido",
                f"Movido a {shown}; quitado de la lista.",
                event.id,
            )
        elif event.kind == "move_failed":
            self._store.update_torrent(event.id, move_to=None)
            self._notifier.emit(
                "error",
                "Movimiento fallido",
                f"No se pudo mover {record.name}: {event.detail}. "
                f"Sigue en {record.save_path}.",
                event.id,
            )

    # --- vistas -----------------------------------------------------------

    @staticmethod
    def _tab(record: TorrentRecord, status) -> str:
        if status.state == "error" or record.guard is not None:
            return "errores"
        if not status.finished:
            return "descargando"
        if record.kind == "puntual":
            return "descargado"
        return "compartiendo"

    def _process_progress(self, id: str) -> dict | None:
        entry = self._progress.get(id)
        if entry is None:
            return None
        elapsed = self._clock() - entry.started_at
        rate = (entry.copied - entry.first) / elapsed if elapsed > 0 else 0.0
        eta = int((entry.total - entry.copied) / rate) if rate else None
        return {"copied": entry.copied, "total": entry.total, "rate": rate, "eta": eta}

    @staticmethod
    def _movie_view(record: TorrentRecord) -> dict | None:
        if record.kind != "puntual":
            return None
        is_series = series.looks_like_series(record.name)
        if is_series:
            title = series.show_title(record.name)[0]
            year = None
            folder = series.show_folder(title)
        else:
            title, year = movie.parse_title_year(record.name)
            folder = movie.folder_name(record.name)
        return {
            "title": title,
            "year": year,
            "folder": folder,
            "series": is_series,
        }

    def _view(self, record: TorrentRecord, status) -> dict:
        content_path = f"{record.save_path}/{record.name}"
        episodes = self._episodes.get(record.id)
        return {
            "id": record.id,
            "name": record.name,
            "kind": record.kind,
            "share_sub": record.share_sub,
            "state": status.state,
            "tab": self._tab(record, status),
            "progress": status.progress,
            "size": status.size,
            "done": status.done,
            "down_rate": status.down_rate,
            "up_rate": status.up_rate,
            "eta": status.eta,
            "ratio": status.ratio,
            "uploaded": status.uploaded,
            "downloaded": status.downloaded,
            "seeding_seconds": status.seeding_seconds,
            "peers": status.peers,
            "seeds": status.seeds,
            "save_path": record.save_path,
            "content_path": content_path,
            "windows_path": self._paths.to_windows(content_path),
            "move_to": record.move_to,
            "moved": record.moved,
            "paused": status.paused,
            "guard": record.guard,
            "seeding_stopped": record.seeding_stopped_at is not None,
            "processing": self._is_processing(record.id),
            "process_stage": self._stage.get(record.id),
            "process_queue_pos": self._queue_position(record.id),
            "process_progress": self._process_progress(record.id),
            "process_episodes": (
                {"done": episodes[0], "total": episodes[1]}
                if episodes is not None
                else None
            ),
            "process_error": self._process_errors.get(record.id),
            "process_unsynced": (
                record.id in self._unsynced
                and self._stage.get(record.id) is None
            ),
            "movie": self._movie_view(record),
            "error": status.error,
            "added_at": record.added_at,
            "finished_at": record.finished_at,
        }

    def _views(self, statuses) -> list[dict]:
        views: list[dict] = []
        for record in self._store.list_torrents():
            status = statuses.get(record.id)
            if status is not None:
                views.append(self._view(record, status))
        return views

    def views(self) -> list[dict]:
        return self._views(self._engine.statuses())

    def global_view(self) -> dict:
        statuses = self._engine.statuses()
        counts = {"descargando": 0, "descargado": 0, "compartiendo": 0, "errores": 0}
        for view in self._views(statuses):
            counts[view["tab"]] += 1
        if self._last_fs is not None and not self._last_fs.mount_ok:
            guard = "mount"
        elif any(
            record.guard == "space" for record in self._store.list_torrents()
        ):
            guard = "space"
        else:
            guard = None
        return {
            "down_rate": sum(status.down_rate for status in statuses.values()),
            "up_rate": sum(status.up_rate for status in statuses.values()),
            "guard": guard,
            "free_bytes": self._last_fs.free_bytes if self._last_fs is not None else 0,
            "dht_nodes": self._engine.net_status().dht_nodes,
            "counts": counts,
        }

    def details(self, id: str) -> dict:
        record = self._record(id)
        status = self._engine.statuses().get(id)
        if status is None:
            raise NotFound(f"No existe el torrent {id}")
        details = self._engine.details(id)
        return {
            "torrent": self._view(record, status),
            "files": details["files"],
            "peers": details["peers"],
            "trackers": details["trackers"],
        }

    def share_subs(self) -> list[dict]:
        counts: dict[str, int] = {}
        for record in self._store.list_torrents():
            if record.kind == "compartir" and record.share_sub:
                counts[record.share_sub] = counts.get(record.share_sub, 0) + 1
        subs = []
        for name in self._paths.list_share_subs():
            path = self._paths.share_path(name)
            subs.append(
                {
                    "name": name,
                    "path": path,
                    "windows_path": self._paths.to_windows(path),
                    "count": counts.get(name, 0),
                }
            )
        return subs

    def create_share_sub(self, name: str) -> dict:
        self._ensure_mounted("crear la subcarpeta")
        try:
            path = self._paths.ensure_share_sub(name)
        except PathError as exc:
            raise ServiceError(str(exc)) from exc
        return {
            "name": os.path.basename(path),
            "path": path,
            "windows_path": self._paths.to_windows(path),
            "count": 0,
        }

    def places(self) -> dict:
        return {
            "favorites": self._store.kv_get(_FAVORITES_KEY, []) or [],
            "recent": self._store.kv_get(_RECENT_KEY, []) or [],
        }

    def set_favorite(self, path: str, favorite: bool) -> dict:
        try:
            resolved = self._paths.validate_dest(path)
        except PathError as exc:
            raise ServiceError(str(exc)) from exc
        favorites = list(self._store.kv_get(_FAVORITES_KEY, []) or [])
        if favorite:
            if resolved not in favorites:
                favorites.append(resolved)
        else:
            favorites = [item for item in favorites if item != resolved]
        self._store.kv_set(_FAVORITES_KEY, favorites)
        return self.places()

    def activity(self) -> tuple[set[str], int, int]:
        statuses = self._engine.statuses()
        active = {
            id for id, status in statuses.items() if status.state in _ACTIVE_STATES
        }
        seeding = sum(
            1 for status in statuses.values() if status.state == "seeding"
        )
        return active, len(active), seeding

    # --- arranque ---------------------------------------------------------

    def _classify(self, save_path: str) -> tuple[str, str | None]:
        share_root = self._config.share_root
        if save_path and Paths.is_under(save_path, share_root):
            relative = os.path.relpath(
                os.path.realpath(save_path), os.path.realpath(share_root)
            )
            first = relative.split(os.sep)[0]
            if first and first not in (".", ".."):
                return "compartir", first
        return "puntual", None

    def reconcile(self) -> None:
        records = {record.id: record for record in self._store.list_torrents()}
        ids = self._engine.ids()
        statuses = self._engine.statuses()

        for id, record in records.items():
            if id not in ids:
                logger.warning(
                    "El registro %s no está en el motor; se elimina", id
                )
                self._store.mark_totals_removed(id, int(self._clock()))
                self._store.delete_torrent(id)
                continue
            status = statuses.get(id)
            if status is None or status.save_path == record.save_path:
                continue
            moved = record.moved
            if record.move_to is not None and os.path.realpath(
                status.save_path
            ) == os.path.realpath(record.move_to):
                moved = True
            self._store.update_torrent(
                id, moved=moved, save_path=status.save_path
            )

        for id in ids:
            if id in records:
                continue
            status = statuses.get(id)
            save_path = status.save_path if status is not None else ""
            kind, share_sub = self._classify(save_path)
            self._store.add_torrent(
                TorrentRecord(
                    id=id,
                    name=status.name if status is not None else id,
                    kind=kind,
                    share_sub=share_sub,
                    save_path=save_path,
                    move_to=None,
                    added_at=(
                        status.added_at
                        if status is not None
                        else int(self._clock())
                    ),
                )
            )

        for record in self._store.list_torrents():
            if record.user_paused or record.seeding_stopped_at is not None:
                self._engine.pause(record.id)

        for record in self._store.list_torrents():
            if record.moved:
                self.remove(record.id, delete_files=False)
