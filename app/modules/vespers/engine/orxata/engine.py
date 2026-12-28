"""Envoltura de una sesión de libtorrent 2.0: alta, control, estado, ajustes y persistencia."""

from __future__ import annotations

import glob
import logging
import math
import os
import tempfile
import time
from dataclasses import dataclass
from typing import Iterable

import libtorrent as lt

from orxata import inspect as torrent_inspect

logger = logging.getLogger(__name__)

RESUME_EXT = ".fastresume"
POLL_STATS_EVERY_S = 1.0

# Ligereza en memoria: acotamos la cola de disco y la caché de lectura.
_MAX_QUEUED_DISK_BYTES = 16 * 1024 * 1024  # 16 MiB pendientes de escribir a disco
_READ_CACHE_BLOCKS = 512  # 512 bloques de 16 KiB = 8 MiB de caché de lectura

# Cada cuánto se pide resume data a los torrents con cambios (segundos).
_RESUME_SWEEP_EVERY_S = 300.0
_POLL_SLEEP_S = 0.05
_PEER_FLAG_NAMES = (
    ("interesting", lt.peer_info.interesting),
    ("choked", lt.peer_info.choked),
    ("remote_interested", lt.peer_info.remote_interested),
    ("remote_choked", lt.peer_info.remote_choked),
    ("seed", lt.peer_info.seed),
    ("upload_only", lt.peer_info.upload_only),
    ("snubbed", lt.peer_info.snubbed),
    ("on_parole", lt.peer_info.on_parole),
    ("optimistic_unchoke", lt.peer_info.optimistic_unchoke),
    ("local_connection", lt.peer_info.local_connection),
    ("handshake", lt.peer_info.handshake),
    ("connecting", lt.peer_info.connecting),
    ("queued", lt.peer_info.queued),
    ("endgame_mode", lt.peer_info.endgame_mode),
)


class EngineError(Exception):
    """Error al operar con la sesión de libtorrent."""


class DuplicateTorrent(EngineError):
    """El torrent ya está dado de alta."""

    def __init__(self, id: str):
        super().__init__(f"El torrent {id} ya está dado de alta")
        self.id = id


@dataclass(frozen=True)
class EngineOptions:
    """Lo que engine necesita de Config, más los interruptores de prueba."""

    listen_interfaces: str
    connections_limit: int
    resume_dir: str
    session_path: str
    enable_dht: bool = True
    enable_lsd: bool = True
    user_agent: str = "orxata/0.1.0"


@dataclass(frozen=True)
class AddRequest:
    """Petición de alta de un torrent."""

    save_path: str
    torrent_data: bytes | None = None
    magnet: str | None = None
    file_priorities: list[int] | None = None
    paused: bool = False


@dataclass(frozen=True)
class TorrentStatus:
    """Estado resumido de un torrent."""

    id: str
    name: str
    state: str
    finished: bool
    progress: float
    size: int
    done: int
    down_rate: int
    up_rate: int
    eta: int | None
    ratio: float
    uploaded: int
    downloaded: int
    seeding_seconds: int
    peers: int
    seeds: int
    save_path: str
    error: str | None
    paused: bool
    auto_managed: bool
    added_at: int
    has_metadata: bool


@dataclass(frozen=True)
class Event:
    """Evento derivado de una alerta de libtorrent."""

    kind: str
    id: str
    detail: str = ""


@dataclass(frozen=True)
class NetStatus:
    """Estado de red de la sesión."""

    listen_port: int
    listening: bool
    upnp: str
    incoming: bool
    dht_nodes: int


def _atomic_write(path: str, data: bytes) -> None:
    """Escribe `data` en `path` de forma atómica (temporal + fsync + replace)."""
    directory = os.path.dirname(path) or "."
    fd, tmp_path = tempfile.mkstemp(dir=directory, prefix=".orxata-")
    try:
        with os.fdopen(fd, "wb") as fh:
            fh.write(data)
            fh.flush()
            os.fsync(fh.fileno())
        os.replace(tmp_path, path)
    except BaseException:
        try:
            os.unlink(tmp_path)
        except OSError:
            pass
        raise


class Engine:
    """Sesión de libtorrent con caché de estado y persistencia de resume data."""

    def __init__(self, options: EngineOptions):
        self._options = options
        self._session: lt.session | None = None
        self._handles: dict[str, lt.torrent_handle] = {}
        self._cache: dict[str, TorrentStatus] = {}
        self._deleting: dict[str, str] = {}
        self._sent = 0
        self._recv = 0
        self._dht_nodes = 0
        self._incoming = False
        self._listening = False
        self._listen_port = 0
        self._upnp_enabled = True
        self._upnp: str | None = None
        self._last_stats = 0.0
        self._last_resume_sweep = 0.0

    # arranque y parada

    def start(self, paused: bool = False) -> int:
        """Crea la sesión, carga el estado y todos los resume; devuelve cuántos cargó."""
        if self._session is not None:
            raise EngineError("La sesión ya está iniciada")
        os.makedirs(self._options.resume_dir, exist_ok=True)
        self._clean_orphan_temps()
        settings = self._settings()
        self._session = lt.session(settings)
        if self._options.session_path and os.path.exists(self._options.session_path):
            self._load_session_state()
            self._session.apply_settings(settings)
        self._handles = {}
        self._cache = {}
        self._deleting = {}
        now = time.monotonic()
        self._last_stats = now
        self._last_resume_sweep = now
        loaded = 0
        for path in sorted(glob.glob(os.path.join(self._options.resume_dir, "*" + RESUME_EXT))):
            if self._load_resume(path, paused):
                loaded += 1
        return loaded

    def stop(self, timeout_s: float = 10.0) -> None:
        """Guarda todos los resume y el estado de sesión, y destruye la sesión."""
        if self._session is None:
            return
        session = self._session
        try:
            session.pause()
            pending: set[str] = set()
            for tid, handle in self._handles.items():
                if handle.status().has_metadata:
                    handle.save_resume_data(lt.save_resume_flags_t.save_info_dict)
                    pending.add(tid)
            deadline = time.monotonic() + timeout_s
            while pending and time.monotonic() < deadline:
                for alert in session.pop_alerts():
                    name = type(alert).__name__
                    if name not in ("save_resume_data_alert", "save_resume_data_failed_alert"):
                        continue
                    tid = self._id_of_handle_unsafe(alert.handle)
                    if name == "save_resume_data_alert":
                        self._store_resume(alert.handle, alert.params)
                    else:
                        logger.warning("No se pudo guardar el resume data: %s", alert.message())
                    pending.discard(tid)
                time.sleep(_POLL_SLEEP_S)
            self._save_session_state(session)
        finally:
            self._session = None
            self._handles.clear()
            self._cache.clear()
            self._deleting.clear()

    def _settings(self) -> dict:
        mask = (
            lt.alert_category.error
            | lt.alert_category.status
            | lt.alert_category.storage
            | lt.alert_category.port_mapping
            | lt.alert_category.tracker
        )
        return {
            "listen_interfaces": self._options.listen_interfaces,
            "connections_limit": self._options.connections_limit,
            "enable_dht": self._options.enable_dht,
            "enable_lsd": self._options.enable_lsd,
            "enable_upnp": True,
            "enable_natpmp": True,
            "user_agent": self._options.user_agent,
            "alert_mask": int(mask),
            "active_seeds": -1,
            "active_limit": -1,
            "active_downloads": 3,
            "max_queued_disk_bytes": _MAX_QUEUED_DISK_BYTES,
            "cache_size": _READ_CACHE_BLOCKS,
        }

    def _load_session_state(self) -> None:
        try:
            with open(self._options.session_path, "rb") as fh:
                state = lt.bdecode(fh.read())
            self._session.load_state(state)
        except Exception as exc:
            logger.warning(
                "Estado de sesión ilegible en %s (%s); se empieza limpio",
                self._options.session_path,
                exc,
            )

    def _save_session_state(self, session: lt.session) -> None:
        if not self._options.session_path:
            return
        try:
            data = lt.bencode(session.save_state())
            _atomic_write(self._options.session_path, data)
        except Exception as exc:
            logger.error("No se pudo guardar el estado de sesión: %s", exc)

    def _load_resume(self, path: str, paused: bool) -> bool:
        try:
            with open(path, "rb") as fh:
                params = lt.read_resume_data(fh.read())
        except Exception as exc:
            corrupt = path + ".corrupt"
            logger.error("Resume data corrupto en %s (%s); se renombra a %s", path, exc, corrupt)
            try:
                os.replace(path, corrupt)
            except OSError as rename_exc:
                logger.error("No se pudo renombrar %s: %s", path, rename_exc)
            return False
        if paused:
            # Arranque para la guardia de montaje: todo cargado en pausa.
            params.flags |= lt.torrent_flags.paused
            params.flags &= ~lt.torrent_flags.auto_managed
        handle = self._session.add_torrent(params)
        tid = self._id_of_handle(handle)
        self._handles[tid] = handle
        self._cache[tid] = self._to_status(handle.status())
        return True

    def _clean_orphan_temps(self) -> None:
        """Borra los temporales .orxata-* que dejó una escritura atómica interrumpida."""
        directories = {self._options.resume_dir}
        if self._options.session_path:
            directories.add(os.path.dirname(self._options.session_path) or ".")
        for directory in directories:
            for path in glob.glob(os.path.join(directory, ".orxata-*")):
                try:
                    os.remove(path)
                except OSError as exc:
                    logger.warning("No se pudo borrar el temporal %s: %s", path, exc)

    # alta

    def add(self, req: AddRequest) -> str:
        """Da de alta un torrent y devuelve su id; falla si ya existe."""
        atp = self._build_params(req)
        tid = torrent_inspect.torrent_id(atp.ti.info_hashes() if atp.ti else atp.info_hashes)
        if tid in self._handles:
            raise DuplicateTorrent(tid)
        atp.save_path = req.save_path
        if req.file_priorities is not None and atp.ti is not None:
            atp.file_priorities = self._expand_priorities(atp.ti.files(), list(req.file_priorities))
        if req.paused:
            atp.flags |= lt.torrent_flags.paused
            atp.flags &= ~lt.torrent_flags.auto_managed
        else:
            atp.flags |= lt.torrent_flags.auto_managed
            atp.flags &= ~lt.torrent_flags.paused
        handle = self._require_session().add_torrent(atp)
        self._handles[tid] = handle
        self._cache[tid] = self._to_status(handle.status())
        handle.save_resume_data(lt.save_resume_flags_t.save_info_dict)
        return tid

    def _build_params(self, req: AddRequest) -> lt.add_torrent_params:
        if (req.torrent_data is None) == (req.magnet is None):
            raise EngineError("Indica un .torrent o un magnet, pero no ambos")
        if req.torrent_data is not None:
            try:
                atp = lt.add_torrent_params()
                atp.ti = lt.torrent_info(lt.bdecode(req.torrent_data))
            except Exception as exc:
                raise EngineError(f"El .torrent no es válido: {exc}") from exc
            return atp
        try:
            return lt.parse_magnet_uri(req.magnet)
        except Exception as exc:
            raise EngineError(f"El enlace magnet no es válido: {exc}") from exc

    # control

    def add_trackers(self, id: str, urls: Iterable[str]) -> int:
        """Añade solo los trackers que no tiene; devuelve cuántos añadió."""
        handle = self._require(id)
        known = {tracker["url"] for tracker in handle.trackers()}
        added = 0
        for url in urls:
            if url in known:
                continue
            handle.add_tracker({"url": url})
            known.add(url)
            added += 1
        return added

    def pause(self, id: str) -> None:
        """Pausa el torrent."""
        handle = self._require(id)
        handle.unset_flags(lt.torrent_flags.auto_managed)
        handle.pause()

    def resume(self, id: str) -> None:
        """Reanuda el torrent."""
        handle = self._require(id)
        handle.set_flags(lt.torrent_flags.auto_managed)
        handle.resume()

    def recheck(self, id: str) -> None:
        """Fuerza la comprobación de los datos."""
        self._require(id).force_recheck()

    def reannounce(self, id: str) -> None:
        """Fuerza el anuncio a los trackers."""
        self._require(id).force_reannounce()

    def remove(self, id: str, delete_files: bool) -> None:
        """Elimina el torrent; si delete_files, también sus ficheros."""
        handle = self._require(id)
        if delete_files:
            self._deleting[id] = handle.status().name or id
            self._session.remove_torrent(handle, lt.session.delete_files)
        else:
            self._deleting.pop(id, None)
            self._session.remove_torrent(handle)
        del self._handles[id]
        self._cache.pop(id, None)
        resume_path = self._resume_path(id)
        if os.path.exists(resume_path):
            os.remove(resume_path)

    def move(self, id: str, dest: str) -> None:
        """Mueve los datos del torrent a otra carpeta."""
        self._require(id).move_storage(dest, lt.move_flags_t.fail_if_exist)

    def set_file_priorities(self, id: str, priorities: list[int]) -> None:
        """Fija la prioridad de cada fichero visible (los pads quedan en 0)."""
        handle = self._require(id)
        info = handle.torrent_file()
        if info is None:
            raise EngineError("El torrent no tiene metadatos; no se pueden fijar prioridades")
        handle.prioritize_files(self._expand_priorities(info.files(), list(priorities)))

    def has(self, id: str) -> bool:
        """Indica si el torrent está dado de alta."""
        return id in self._handles

    def ids(self) -> list[str]:
        """Ids de los torrents dados de alta."""
        return list(self._handles)

    def statuses(self) -> dict[str, TorrentStatus]:
        """Copia de la caché de estados."""
        return dict(self._cache)

    def details(self, id: str) -> dict:
        """Ficheros, pares y trackers de un torrent."""
        handle = self._require(id)
        return {
            "files": self._files(handle),
            "peers": self._peers(handle),
            "trackers": self._trackers(handle),
        }

    def apply_limits(
        self,
        down_kib: int,
        up_kib: int,
        max_active_downloads: int,
        upnp: bool,
    ) -> None:
        """Aplica límites de velocidad, descargas activas y UPnP/NAT-PMP."""
        self._require_session().apply_settings(
            {
                "download_rate_limit": down_kib * 1024,
                "upload_rate_limit": up_kib * 1024,
                "active_downloads": max_active_downloads,
                "enable_upnp": upnp,
                "enable_natpmp": upnp,
            }
        )
        if upnp != self._upnp_enabled:
            # Al reactivar, vuelve a "pending" hasta que llegue una alerta de mapeo.
            self._upnp = None if upnp else "off"
            self._upnp_enabled = upnp

    def set_ip_filter(self, ranges: list[tuple[str, str]]) -> None:
        """Sustituye el filtro IP por los rangos indicados."""
        session = self._require_session()
        ip_filter = lt.ip_filter()
        try:
            for start, end in ranges:
                ip_filter.add_rule(start, end, 1)
        except RuntimeError as exc:
            raise EngineError(f"Rango IP no válido: {exc}") from exc
        session.set_ip_filter(ip_filter)

    def session_totals(self) -> tuple[int, int]:
        """(bytes enviados, bytes recibidos) de carga útil desde start."""
        return (self._sent, self._recv)

    def net_status(self) -> NetStatus:
        """Estado de red de la sesión."""
        if not self._upnp_enabled:
            upnp = "off"
        elif self._upnp is None:
            upnp = "pending"
        else:
            upnp = self._upnp
        return NetStatus(
            listen_port=self._listen_port,
            listening=self._listening,
            upnp=upnp,
            incoming=self._incoming,
            dht_nodes=self._dht_nodes,
        )

    # poll

    def poll(self) -> list[Event]:
        """Procesa las alertas pendientes; no bloquea."""
        if self._session is None:
            return []
        self._session.post_torrent_updates()
        now = time.monotonic()
        if now - self._last_stats >= POLL_STATS_EVERY_S:
            self._session.post_session_stats()
            self._last_stats = now
        events = self._handle_alerts(self._session.pop_alerts())
        if now - self._last_resume_sweep >= _RESUME_SWEEP_EVERY_S:
            self._save_modified_resumes()
            self._last_resume_sweep = now
        return events

    def _save_modified_resumes(self) -> None:
        flags = lt.save_resume_flags_t.save_info_dict | lt.save_resume_flags_t.only_if_modified
        for handle in self._handles.values():
            if handle.need_save_resume_data():
                handle.save_resume_data(flags)

    def _handle_alerts(self, alerts: list) -> list[Event]:
        events: list[Event] = []
        for alert in alerts:
            try:
                self._handle_alert(alert, events)
            except RuntimeError as exc:
                # Un handle ya destruido no debe tumbar el lote de alertas.
                logger.warning("Alerta %s ignorada: %s", type(alert).__name__, exc)
        return events

    def _handle_alert(self, alert, events: list[Event]) -> None:
        name = type(alert).__name__
        if name == "state_update_alert":
            for status in alert.status:
                tid = torrent_inspect.torrent_id(status.info_hashes)
                if tid in self._handles:
                    self._cache[tid] = self._to_status(status)
        elif name == "torrent_finished_alert":
            tid = self._known_handle_id(alert.handle)
            if tid is None:
                return
            events.append(Event("finished", tid))
            alert.handle.save_resume_data(lt.save_resume_flags_t.save_info_dict)
        elif name == "metadata_received_alert":
            tid = self._known_handle_id(alert.handle)
            if tid is None:
                return
            events.append(Event("metadata", tid, alert.handle.status().name))
            alert.handle.save_resume_data(lt.save_resume_flags_t.save_info_dict)
        elif name in ("torrent_error_alert", "file_error_alert"):
            tid = self._known_handle_id(alert.handle)
            if tid is None:
                return
            events.append(Event("error", tid, alert.message()))
        elif name == "storage_moved_alert":
            tid = self._known_handle_id(alert.handle)
            if tid is None:
                return
            events.append(Event("moved", tid, alert.storage_path()))
            alert.handle.save_resume_data(lt.save_resume_flags_t.save_info_dict)
        elif name == "storage_moved_failed_alert":
            tid = self._known_handle_id(alert.handle)
            if tid is None:
                return
            events.append(Event("move_failed", tid, alert.message()))
        elif name == "torrent_removed_alert":
            events.append(Event("removed", torrent_inspect.torrent_id(alert.info_hashes)))
        elif name == "torrent_deleted_alert":
            tid = torrent_inspect.torrent_id(alert.info_hashes)
            self._deleting.pop(tid, None)
        elif name == "torrent_delete_failed_alert":
            tid = torrent_inspect.torrent_id(alert.info_hashes)
            deleted_name = self._deleting.pop(tid, None) or tid
            events.append(
                Event(
                    "delete_failed",
                    tid,
                    f"{deleted_name}: {alert.message()}",
                )
            )
        elif name == "save_resume_data_alert":
            self._store_resume(alert.handle, alert.params)
        elif name == "save_resume_data_failed_alert":
            logger.warning("No se pudo guardar el resume data: %s", alert.message())
        elif name == "session_stats_alert":
            self._apply_stats(alert.values)
        elif name == "listen_succeeded_alert":
            self._listening = True
            self._listen_port = alert.port
        elif name == "listen_failed_alert":
            self._listening = False
            self._listen_port = alert.port
        elif name == "portmap_alert":
            self._upnp = "ok"
        elif name == "portmap_error_alert":
            self._upnp = "error"

    def _apply_stats(self, values: dict) -> None:
        def value(metric: str, default: int = 0) -> int:
            try:
                return int(values.get(metric, default))
            except (TypeError, ValueError):
                return default

        self._sent = value("net.sent_payload_bytes")
        self._recv = value("net.recv_payload_bytes")
        self._dht_nodes = value("dht.dht_nodes")
        self._incoming = bool(value("net.has_incoming_connections"))

    # conversión de estado

    def _to_status(self, st) -> TorrentStatus:
        paused = bool(st.flags & lt.torrent_flags.paused)
        auto_managed = bool(st.flags & lt.torrent_flags.auto_managed)
        if st.errc.value() != 0:
            state = "error"
        elif st.moving_storage:
            state = "moving"
        elif paused:
            state = "queued" if auto_managed else "paused"
        elif st.state in (
            lt.torrent_status.checking_files,
            lt.torrent_status.checking_resume_data,
        ):
            state = "checking"
        elif st.state == lt.torrent_status.downloading_metadata:
            state = "metadata"
        elif st.is_finished:
            state = "seeding"
        else:
            state = "downloading"

        size = st.total_wanted
        done = st.total_wanted_done
        down_rate = st.download_payload_rate
        if down_rate > 0 and not st.is_finished:
            eta = (size - done) // down_rate
        else:
            eta = None
        divisor = max(st.all_time_download, done)
        ratio = round(st.all_time_upload / divisor, 3) if divisor else 0.0
        duration = st.seeding_duration
        seeding_seconds = duration if isinstance(duration, int) else int(duration.total_seconds())
        return TorrentStatus(
            id=torrent_inspect.torrent_id(st.info_hashes),
            name=st.name,
            state=state,
            finished=bool(st.is_finished),
            progress=math.floor(st.progress * 1000) / 1000,
            size=size,
            done=done,
            down_rate=down_rate,
            up_rate=st.upload_payload_rate,
            eta=eta,
            ratio=ratio,
            uploaded=st.all_time_upload,
            downloaded=st.all_time_download,
            seeding_seconds=seeding_seconds,
            peers=st.num_peers - st.num_seeds,
            seeds=st.num_seeds,
            save_path=st.save_path,
            error=st.errc.message() if st.errc.value() != 0 else None,
            paused=paused,
            auto_managed=auto_managed,
            added_at=st.added_time,
            has_metadata=bool(st.has_metadata),
        )

    # detalles

    def _files(self, handle) -> list[dict]:
        info = handle.torrent_file()
        if info is None:
            return []
        storage = info.files()
        progress = handle.file_progress()
        priorities = handle.get_file_priorities()
        files = []
        for index in range(storage.num_files()):
            if storage.file_flags(index) & lt.file_storage.flag_pad_file:
                continue
            size = storage.file_size(index)
            done = progress[index] if index < len(progress) else 0
            files.append(
                {
                    "index": index,
                    "path": _as_text(storage.file_path(index)),
                    "size": size,
                    "progress": math.floor(done / size * 1000) / 1000 if size else 0.0,
                    "priority": priorities[index] if index < len(priorities) else 4,
                }
            )
        return files

    def _peers(self, handle) -> list[dict]:
        return [_peer_to_dict(peer) for peer in handle.get_peer_info()]

    def _trackers(self, handle) -> list[dict]:
        trackers = []
        for tracker in handle.trackers():
            trackers.append(
                {
                    "url": _as_text(tracker["url"]),
                    "tier": tracker["tier"],
                    "status": _tracker_status(tracker),
                    "message": _as_text(tracker["message"]),
                    "seeds": tracker["scrape_complete"],
                    "peers": tracker["scrape_incomplete"],
                }
            )
        return trackers

    # utilidades internas

    def _require(self, id: str) -> lt.torrent_handle:
        handle = self._handles.get(id)
        if handle is None:
            raise EngineError(f"No existe el torrent {id}")
        return handle

    def _require_session(self) -> lt.session:
        if self._session is None:
            raise EngineError("La sesión no está iniciada")
        return self._session

    def _id_of_handle(self, handle) -> str:
        return torrent_inspect.torrent_id(handle.info_hashes())

    def _known_handle_id(self, handle) -> str | None:
        """Id del handle si sigue dado de alta; None si ya se quitó."""
        tid = self._id_of_handle(handle)
        return tid if tid in self._handles else None

    def _id_of_handle_unsafe(self, handle) -> str | None:
        """Id del handle o None si el handle ya no es válido."""
        try:
            return self._id_of_handle(handle)
        except RuntimeError:
            return None

    def _resume_path(self, id: str) -> str:
        return os.path.join(self._options.resume_dir, id + RESUME_EXT)

    def _expand_priorities(self, storage, priorities: list[int]) -> list[int]:
        """Reparte prioridades visibles sobre los índices reales; los pads van a 0."""
        real = [
            index
            for index in range(storage.num_files())
            if not storage.file_flags(index) & lt.file_storage.flag_pad_file
        ]
        if len(priorities) != len(real):
            raise EngineError(
                f"Se esperaban {len(real)} prioridades y se recibieron {len(priorities)}"
            )
        full = [0] * storage.num_files()
        for index, priority in zip(real, priorities):
            full[index] = priority
        return full

    def _store_resume(self, handle, params) -> None:
        tid = self._id_of_handle(handle)
        if tid not in self._handles:
            return
        try:
            _atomic_write(self._resume_path(tid), lt.write_resume_data_buf(params))
        except Exception as exc:
            logger.error("No se pudo escribir el resume de %s: %s", tid, exc)


def _as_text(value) -> str:
    """Convierte bytes a str UTF-8 (con reemplazo); deja el texto tal cual."""
    if isinstance(value, bytes):
        return value.decode("utf-8", errors="replace")
    if isinstance(value, str):
        return value
    return str(value)


def _peer_to_dict(peer) -> dict:
    """Convierte un lt.peer_info al dict de la API; puro y serializable a JSON."""
    address = peer.ip
    host = address[0] if isinstance(address, tuple) else str(address)
    return {
        "ip": _as_text(host),
        "client": _as_text(peer.client),
        "down_rate": peer.down_speed,
        "up_rate": peer.up_speed,
        "progress": peer.progress,
        "flags": _peer_flags(peer),
    }


def _peer_flags(peer) -> str:
    """Nombres de los flags activos de un par, separados por espacios."""
    names = [name for name, flag in _PEER_FLAG_NAMES if peer.flags & flag]
    return " ".join(names)


def _tracker_status(tracker: dict) -> str:
    """Estado del tracker en la nomenclatura de la API."""
    if tracker.get("updating"):
        return "updating"
    if tracker.get("last_error", {}).get("value", 0) != 0:
        return "error"
    if tracker.get("verified"):
        return "working"
    return "idle"
