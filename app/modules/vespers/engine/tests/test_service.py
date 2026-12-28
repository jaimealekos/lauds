"""Pruebas del módulo service."""

import asyncio
import base64
import gzip
import io
import json
import os
import shutil
import threading
import time
import zipfile
from collections import deque
from dataclasses import replace
from pathlib import Path
from types import SimpleNamespace

import numpy as np
import pytest

from orxata import movie, subs, subsync
from orxata.config import Config, PathMap, Settings
from orxata.engine import DuplicateTorrent, EngineError, Event, NetStatus, TorrentStatus
from orxata.inspect import Parsed
from orxata.notify import Notifier
from orxata.paths import Paths
from orxata.rules import FsState, GiB
from orxata.service import (
    MAX_RECENT_DIRS,
    PENDING_TTL_S,
    NotFound,
    ServiceError,
    TorrentService,
    _place_final_sub,
)
from orxata.store import Store, TorrentRecord


def _torrent_bytes(name: str = "uno", length: int = 4) -> bytes:
    """Construye un .torrent v1 mínimo válido, sin libtorrent."""
    encoded = name.encode()
    info = (
        b"d6:lengthi"
        + str(length).encode()
        + b"e4:name"
        + str(len(encoded)).encode()
        + b":"
        + encoded
        + b"12:piece lengthi16384e6:pieces20:"
        + b"\x00" * 20
        + b"e"
    )
    return b"d4:info" + info + b"e"


def _parsed(id: str, name: str = "t", *, data=b"x", magnet=None, files=(),
            trackers=(), size=1, source="file") -> Parsed:
    return Parsed(
        id=id,
        name=name,
        size=size,
        files=tuple(files),
        trackers=tuple(trackers),
        source=source,
        data=data,
        magnet=magnet,
    )


def _status(id: str, name: str = "t", state: str = "downloading",
            finished: bool = False, save_path: str = "/tmp", **overrides) -> TorrentStatus:
    data = {
        "id": id,
        "name": name,
        "state": state,
        "finished": finished,
        "progress": 0.0,
        "size": 0,
        "done": 0,
        "down_rate": 0,
        "up_rate": 0,
        "eta": None,
        "ratio": 0.0,
        "uploaded": 0,
        "downloaded": 0,
        "seeding_seconds": 0,
        "peers": 0,
        "seeds": 0,
        "save_path": save_path,
        "error": None,
        "paused": False,
        "auto_managed": True,
        "added_at": 0,
        "has_metadata": True,
    }
    data.update(overrides)
    return TorrentStatus(**data)


# --- voz sintética para las pruebas de sincronía (sin ffmpeg) -------------

_FRAME_RATE = 100
_VOICE_LENGTH = 120 * _FRAME_RATE  # 120 s


def _format_ts(seconds: float) -> str:
    ms = int(round(seconds * 1000))
    hours, remainder = divmod(ms, 3_600_000)
    minutes, remainder = divmod(remainder, 60_000)
    secs, millis = divmod(remainder, 1000)
    return f"{hours:02d}:{minutes:02d}:{secs:02d},{millis:03d}"


def _srt_bytes(cues) -> bytes:
    blocks = []
    for index, (start, end, text) in enumerate(cues, 1):
        blocks.append(
            f"{index}\r\n{_format_ts(start)} --> {_format_ts(end)}\r\n{text}\r\n"
        )
    return "\r\n".join(blocks).encode("utf-8")


def _voice_segments(length: int, seed: int):
    """Voz 0/1 con tramos aleatorios y las entradas correspondientes."""
    rng = np.random.default_rng(seed)
    signal = np.zeros(length, dtype=np.float32)
    cues = []
    position = 0
    while position < length:
        position += int(rng.integers(10, 200))
        if position >= length:
            break
        end = min(length, position + int(rng.integers(20, 300)))
        signal[position:end] = 1.0
        cues.append(
            (position / _FRAME_RATE, end / _FRAME_RATE, f"Subtítulo {len(cues) + 1}")
        )
        position = end
    return signal, cues


_VOICE_SIGNAL, _VOICE_CUES = _voice_segments(_VOICE_LENGTH, seed=99)
_SRT_BYTES = _srt_bytes(_VOICE_CUES)


def _voice_signal(shift: float = 0.0) -> np.ndarray:
    signal = np.zeros(_VOICE_LENGTH, dtype=np.float32)
    for start, end, _text in _VOICE_CUES:
        begin = max(0, int((start + shift) * _FRAME_RATE))
        finish = min(_VOICE_LENGTH, int((end + shift) * _FRAME_RATE))
        if finish > begin:
            signal[begin:finish] = 1.0
    return signal


def _fake_speech(video: str) -> np.ndarray:
    return _VOICE_SIGNAL


def _shifted_speech(shift: float):
    def speech(video: str) -> np.ndarray:
        return _voice_signal(shift)

    return speech


def _failing_speech(video: str) -> np.ndarray:
    raise subsync.SyncError("sin audio detectable")


class FakeEngine:
    """Motor en memoria con los mismos métodos que Engine, sin libtorrent."""

    def __init__(self):
        self.data_ids: dict[bytes, str] = {}
        self.magnet_ids: dict[str, str] = {}
        self.statuses_map: dict[str, TorrentStatus] = {}
        self.trackers: dict[str, list[str]] = {}
        self.calls: list[tuple] = []
        self.limits: list[tuple] = []
        self.net = NetStatus(listen_port=0, listening=False, upnp="off",
                             incoming=False, dht_nodes=0)

    def expect(self, data: bytes, id: str) -> None:
        self.data_ids[data] = id

    def expect_magnet(self, uri: str, id: str) -> None:
        self.magnet_ids[uri] = id

    def _id(self, req) -> str:
        if req.magnet is not None:
            return self.magnet_ids[req.magnet]
        return self.data_ids[req.torrent_data]

    def add(self, req):
        tid = self._id(req)
        if tid in self.statuses_map:
            raise DuplicateTorrent(tid)
        self.calls.append(("add", tid, req))
        self.statuses_map[tid] = _status(tid, save_path=req.save_path,
                                         paused=req.paused)
        return tid

    def add_trackers(self, id, urls) -> int:
        self.calls.append(("add_trackers", id, list(urls)))
        have = list(self.trackers.get(id, []))
        added = 0
        for url in urls:
            if url not in have:
                have.append(url)
                added += 1
        self.trackers[id] = have
        return added

    def pause(self, id):
        self.calls.append(("pause", id))
        self._set(id, paused=True)

    def resume(self, id):
        self.calls.append(("resume", id))
        self._set(id, paused=False)

    def recheck(self, id):
        self.calls.append(("recheck", id))

    def reannounce(self, id):
        self.calls.append(("reannounce", id))

    def remove(self, id, delete_files):
        self.calls.append(("remove", id, delete_files))
        if id not in self.statuses_map:
            raise EngineError(f"No existe el torrent {id}")
        self.statuses_map.pop(id, None)

    def move(self, id, dest):
        self.calls.append(("move", id, dest))

    def set_file_priorities(self, id, priorities):
        self.calls.append(("set_file_priorities", id, list(priorities)))

    def has(self, id) -> bool:
        return id in self.statuses_map

    def ids(self):
        return list(self.statuses_map)

    def statuses(self):
        return dict(self.statuses_map)

    def details(self, id):
        return {"files": [], "peers": [], "trackers": []}

    def apply_limits(self, down_kib, up_kib, max_active_downloads, upnp):
        self.limits.append((down_kib, up_kib, max_active_downloads, upnp))

    def set_ip_filter(self, ranges):
        self.calls.append(("set_ip_filter", list(ranges)))

    def session_totals(self):
        return (0, 0)

    def net_status(self):
        return self.net

    def poll(self):
        return []

    def start(self, paused=False):
        return 0

    def stop(self, timeout_s=10.0):
        pass

    def _set(self, id, **fields):
        if id in self.statuses_map:
            self.statuses_map[id] = replace(self.statuses_map[id], **fields)


@pytest.fixture
def env(tmp_path):
    config = Config(
        data_root=str(tmp_path / "data"),
        state_dir=str(tmp_path / "state"),
        mount_point=str(tmp_path / "mnt"),
        browse_roots=(str(tmp_path),),
        path_maps=(PathMap(str(tmp_path / "data"), "F:\\"),),
        subs_sources=["yts-subs"],
    )
    store = Store(str(tmp_path / "state" / "orxata.db"))
    esp = store.add_destination("ESP", "local", str(tmp_path / "pelis" / "ESP"), "", "")
    nonesp = store.add_destination(
        "NONESP", "local", str(tmp_path / "pelis" / "NONESP"), "", ""
    )
    paths = Paths(config)
    engine = FakeEngine()
    notifier = Notifier()
    fs = {"state": FsState(mount_ok=True, free_bytes=10 ** 12)}
    now = {"t": 1_000_000.0}
    service = TorrentService(
        config,
        store,
        engine,
        paths,
        notifier,
        fs_probe=lambda: fs["state"],
        clock=lambda: now["t"],
    )
    ns = SimpleNamespace(
        tmp_path=tmp_path,
        config=config,
        store=store,
        paths=paths,
        engine=engine,
        notifier=notifier,
        service=service,
        fs=fs,
        now=now,
        esp_id=esp.id,
        esp_root=esp.path,
        nonesp_id=nonesp.id,
        nonesp_root=nonesp.path,
    )
    yield ns
    store.close()


def _add(env, id, name="t", kind="puntual", share_sub=None, save_path=None,
         move_to=None, added_at=1, finished_at=None, moved=False,
         seeding_stopped_at=None, guard=None, user_paused=False):
    env.store.add_torrent(
        TorrentRecord(
            id=id,
            name=name,
            kind=kind,
            share_sub=share_sub,
            save_path=save_path if save_path is not None else env.config.temp_root,
            move_to=move_to,
            added_at=added_at,
            finished_at=finished_at,
            moved=moved,
            seeding_stopped_at=seeding_stopped_at,
            guard=guard,
            user_paused=user_paused,
        )
    )


def _set_status(env, id, **overrides):
    overrides.setdefault("save_path", env.config.temp_root)
    env.engine.statuses_map[id] = _status(id, **overrides)
    return env.engine.statuses_map[id]


def _register(env, parsed, source="file"):
    if parsed.data:
        env.engine.expect(parsed.data, parsed.id)
    else:
        env.engine.expect_magnet(parsed.magnet, parsed.id)
    return env.service.register_parsed(parsed, source)


class FakeFetch:
    """fetch falso para yts-subs: mapa URL → bytes (o excepción)."""

    def __init__(self, responses=None):
        self.responses = responses or {}
        self.calls: list[str] = []

    async def __call__(self, url: str) -> bytes:
        self.calls.append(url)
        if url not in self.responses:
            raise AssertionError(f"URL no esperada: {url}")
        value = self.responses[url]
        if isinstance(value, BaseException):
            raise value
        return value


def _process_service(env, fetch=None, run=None, speech=None):
    """Servicio nuevo con fetch/run/speech falsos para procesar película."""
    return TorrentService(
        env.config,
        env.store,
        env.engine,
        env.paths,
        env.notifier,
        fs_probe=lambda: env.fs["state"],
        clock=lambda: env.now["t"],
        fetch=fetch if fetch is not None else FakeFetch(),
        run=run if run is not None else (lambda cmd: (1, b"")),
        speech=speech if speech is not None else _fake_speech,
    )


def _emb_probe_run():
    """run falso: ffprobe da una pista spa y ffmpeg escribe el destino."""

    def run(cmd):
        if cmd[0] == "ffprobe":
            return (
                0,
                json.dumps(
                    {
                        "streams": [
                            {
                                "index": 0,
                                "codec_name": "subrip",
                                "tags": {"language": "spa"},
                                "disposition": {"forced": 0},
                            }
                        ]
                    }
                ).encode(),
            )
        Path(cmd[-1]).write_bytes(_SRT_BYTES)
        return 0, b""

    return run


def _no_embedded_run():
    """run falso: ffprobe no encuentra pistas incrustadas."""

    def run(cmd):
        if cmd[0] == "ffprobe":
            return 0, b'{"streams": []}'
        raise AssertionError("ffmpeg no debe llamarse")

    return run


def _duration_embedded_run(duration: float, embedded: bytes | None = None):
    """run falso: ffprobe da duración y, si `embedded`, una pista española."""

    def run(cmd):
        if cmd[0] == "ffprobe":
            if "format=duration" in cmd:
                return 0, str(duration).encode()
            if embedded is None:
                return 0, b'{"streams": []}'
            return (
                0,
                json.dumps(
                    {
                        "streams": [
                            {
                                "index": 0,
                                "codec_name": "subrip",
                                "tags": {"language": "spa"},
                                "disposition": {"forced": 0},
                            }
                        ]
                    }
                ).encode(),
            )
        Path(cmd[-1]).write_bytes(embedded)
        return 0, b""

    return run


def _zip_bytes(members: dict[str, bytes]) -> bytes:
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w") as archive:
        for name, payload in members.items():
            archive.writestr(name, payload)
    return buffer.getvalue()


def _yts_fetch(base: str, title: str, year: int) -> FakeFetch:
    """fetch falso que sirve búsqueda, película, descarga y zip de yts-subs."""
    imdb = f"{base}/movie-imdb/tt11111111"
    sub_path = f"{base}/subtitles/peli-sub"
    zip_url = f"{base}/download/peli.zip"
    search = (
        f'<a href="/movie-imdb/tt11111111" itemprop="url">f</a>'
        f'<h3 class="media-heading" itemprop="name">{title}</h3>'
        f'<span class="movinfo-section">{year} <small>year</small></span>'
    )
    movie = (
        '<tr data-id="1"><span class="label ">3</span>'
        '<span class="sub-lang">Spanish</span>'
        f'<a href="/subtitles/peli-sub">'
        '<span class="text-muted">subtitle</span> v</a></tr>'
    )
    encoded = base64.b64encode(zip_url.encode()).decode()
    download = (
        f'<a class="btn-icon download-subtitle" data-link="{encoded}">d</a>'
    )
    return FakeFetch(
        {
            f"{base}/search/{title}": search.encode(),
            imdb: movie.encode(),
            sub_path: download.encode(),
            zip_url: _zip_bytes({"big.srt": _SRT_BYTES}),
        }
    )


def _prepare_folder(env, name):
    """Crea una carpeta de película con vídeo y subtítulo español local."""
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / f"{name}.mp4").write_bytes(b"x" * 5000)
    subs_dir = folder / "Subs"
    subs_dir.mkdir()
    (subs_dir / "spa.srt").write_bytes(_SRT_BYTES)
    return folder


def _finished_puntual(env, id, name, save_path):
    _add(env, id, name, finished_at=1, save_path=save_path)
    return _set_status(
        env, id, name=name, state="seeding", finished=True, save_path=save_path
    )


# --- alta por lotes -------------------------------------------------------

def test_alta_lote_compartir_crea_subcarpeta(env):
    p1 = _parsed("a" * 40, "uno", data=b"uno")
    p2 = _parsed("b" * 40, "dos", data=b"dos")
    magnet = "magnet:?xt=urn:btih:" + "c" * 40
    p3 = _parsed("c" * 40, "tres", data=None, magnet=magnet, source="magnet")
    t1 = _register(env, p1)
    t2 = _register(env, p2)
    t3 = _register(env, p3, "magnet")

    result = env.service.add_batch(
        [{"token": t1["token"]}, {"token": t2["token"]}, {"token": t3["token"]}],
        "compartir", "Libros", None, False,
    )

    assert [r["status"] for r in result] == ["added", "added", "added"]
    assert os.path.isdir(os.path.join(env.config.share_root, "Libros"))
    records = {r.id: r for r in env.store.list_torrents()}
    assert records["a" * 40].share_sub == "Libros"
    assert records["c" * 40].share_sub == "Libros"
    assert records["a" * 40].save_path == os.path.join(env.config.share_root, "Libros")


def test_compartir_sin_subcarpeta(env):
    with pytest.raises(ServiceError):
        env.service.add_batch([], "compartir", None, None, False)


def test_puntual_con_move_to_fuera(env):
    with pytest.raises(ServiceError):
        env.service.add_batch([], "puntual", None, str(env.tmp_path.parent), False)


def test_alta_duplicada_merge(env):
    p = _parsed("a" * 40, "uno", data=b"uno", trackers=("http://a", "http://b"))
    token = _register(env, p)
    _add(env, "a" * 40, "uno", save_path=env.config.temp_root)
    _set_status(env, "a" * 40, name="uno")
    env.engine.trackers["a" * 40] = []

    result = env.service.add_batch([{"token": token["token"]}], "puntual", None, None, False)

    assert result[0]["status"] == "merged"
    assert "2 trackers" in result[0]["message"]
    assert env.engine.trackers["a" * 40] == ["http://a", "http://b"]
    with pytest.raises(NotFound):
        env.service.get_pending(token["token"])


def test_puntual_rechaza_otra_con_el_mismo_nombre(env):
    p1 = _parsed("a" * 40, "Movie.2020.1080p", data=b"uno")
    p2 = _parsed("b" * 40, "Movie.2020.1080p", data=b"dos")
    t1 = _register(env, p1)
    t2 = _register(env, p2)

    first = env.service.add_batch(
        [{"token": t1["token"]}], "puntual", None, None, False
    )
    second = env.service.add_batch(
        [{"token": t2["token"]}], "puntual", None, None, False
    )

    assert first[0]["status"] == "added"
    assert second[0]["status"] == "error"
    assert "Movie.2020.1080p" in second[0]["message"]
    assert env.store.get_torrent("a" * 40) is not None
    assert env.store.get_torrent("b" * 40) is None
    assert not env.engine.has("b" * 40)


def test_puntual_rechaza_si_ya_existe_la_carpeta_en_temp_root(env):
    target = Path(env.config.temp_root) / "Movie.2020.1080p"
    target.mkdir(parents=True)
    token = _register(env, _parsed("a" * 40, "Movie.2020.1080p", data=b"uno"))

    result = env.service.add_batch(
        [{"token": token["token"]}], "puntual", None, None, False
    )

    assert result[0]["status"] == "error"
    assert str(target) in result[0]["message"]
    assert not env.engine.has("a" * 40)
    assert env.store.get_torrent("a" * 40) is None


def test_token_desconocido(env):
    result = env.service.add_batch(
        [{"token": "no-existe"}], "puntual", None, None, False
    )
    assert result[0]["status"] == "error"
    assert "caducó" in result[0]["message"]


def test_un_error_no_impide_los_demas(env):
    p1 = _parsed("a" * 40, data=b"uno")
    p2 = _parsed("b" * 40, data=b"dos")
    t1 = _register(env, p1)
    t2 = _register(env, p2)

    result = env.service.add_batch(
        [
            {"token": t1["token"], "priorities": [4, 4]},
            {"token": "no-existe"},
            {"token": t2["token"]},
        ],
        "puntual", None, None, False,
    )

    assert [r["status"] for r in result] == ["error", "error", "added"]


def test_token_caducado(env):
    token = _register(env, _parsed("a" * 40, data=b"uno"))
    env.now["t"] += PENDING_TTL_S + 1
    with pytest.raises(NotFound):
        env.service.get_pending(token["token"])


def test_add_direct_completa_valores_por_defecto(env):
    data = _torrent_bytes("uno")
    previews, _ = env.service.inspect_files([("uno.torrent", data)])
    env.engine.expect(data, previews[0]["id"])

    result = env.service.add_direct([("uno.torrent", data)], "", None, None, None)

    assert result[0]["status"] == "added"
    assert env.store.get_torrent(previews[0]["id"]).kind == "puntual"


def test_add_direct_devuelve_errores_de_inspeccion(env):
    result = env.service.add_direct([], "esto no es un magnet", None, None, None)
    assert result[0]["status"] == "error"
    assert result[0]["token"] is None


# --- recientes ------------------------------------------------------------

def test_move_to_va_a_recientes(env):
    dest = str(env.tmp_path / "destino")
    os.makedirs(dest)
    token = _register(env, _parsed("a" * 40, data=b"uno"))

    result = env.service.add_batch(
        [{"token": token["token"]}], "puntual", None, dest, False
    )

    assert result[0]["status"] == "added"
    resolved = os.path.realpath(dest)
    assert env.store.get_torrent("a" * 40).move_to == resolved
    assert env.service.places()["recent"][0] == resolved


def test_recientes_sin_repetidos_y_con_maximo(env):
    for index in range(10):
        dest = str(env.tmp_path / f"d{index}")
        os.makedirs(dest)
        token = _register(env, _parsed(f"{index:040x}", data=f"x{index}".encode()))
        env.service.add_batch(
            [{"token": token["token"]}], "puntual", None, dest, False
        )
    dest = str(env.tmp_path / "d5")
    token = _register(env, _parsed("f" * 40, data=b"otro"))
    env.service.add_batch([{"token": token["token"]}], "puntual", None, dest, False)

    recent = env.service.places()["recent"]
    assert len(recent) == MAX_RECENT_DIRS
    assert recent[0] == os.path.realpath(dest)
    assert recent.count(os.path.realpath(dest)) == 1


# --- acciones -------------------------------------------------------------

def test_accion_id_desconocido(env):
    with pytest.raises(NotFound):
        env.service.pause("no-existe")


def test_pause_resume(env):
    _add(env, "a" * 40)
    _set_status(env, "a" * 40)

    env.service.pause("a" * 40)
    assert env.store.get_torrent("a" * 40).user_paused is True
    assert env.engine.statuses_map["a" * 40].paused is True

    env.service.resume("a" * 40)
    record = env.store.get_torrent("a" * 40)
    assert record.user_paused is False
    assert record.guard is None
    assert record.seeding_stopped_at is None


def test_remove_conserva_totales(env):
    _add(env, "a" * 40, "uno", save_path=env.config.temp_root)
    _set_status(env, "a" * 40, name="uno", uploaded=100, downloaded=50,
                seeding_seconds=10)
    env.now["t"] = 12345.0

    env.service.remove("a" * 40, delete_files=False)

    assert env.store.get_torrent("a" * 40) is None
    totals = {t.id: t for t in env.store.list_totals()}
    assert totals["a" * 40].removed_at == 12345
    assert totals["a" * 40].uploaded == 100


def test_bulk_recoge_errores(env):
    _add(env, "a" * 40)
    _add(env, "b" * 40)
    _set_status(env, "a" * 40)
    _set_status(env, "b" * 40)

    result = env.service.bulk(["a" * 40, "no-existe", "b" * 40], "pause")

    assert [r["ok"] for r in result] == [True, False, True]
    assert result[1]["message"]
    assert env.store.get_torrent("a" * 40).user_paused is True
    assert env.store.get_torrent("b" * 40).user_paused is True


def test_bulk_collect_falla(env):
    _add(env, "a" * 40)
    _set_status(env, "a" * 40)

    result = env.service.bulk(["a" * 40, "b" * 40], "collect")

    assert [r["ok"] for r in result] == [False, False]
    assert all(r["message"] for r in result)
    assert env.store.get_torrent("a" * 40) is not None


# --- ajustes y vistas -----------------------------------------------------

def test_update_settings_y_validacion(env):
    updated = env.service.update_settings({"down_limit_kib": 5})
    assert updated.down_limit_kib == 5
    assert env.service.settings().down_limit_kib == 5
    with pytest.raises(ValueError):
        env.service.update_settings({"no-existe": 1})


def test_favoritos(env):
    folder = str(env.tmp_path / "fav")
    os.makedirs(folder)

    out = env.service.set_favorite(folder, True)
    assert out["favorites"] == [os.path.realpath(folder)]
    out = env.service.set_favorite(folder, False)
    assert out["favorites"] == []


def test_share_subs_y_create(env):
    _add(env, "a" * 40, kind="compartir", share_sub="Libros",
         save_path=os.path.join(env.config.share_root, "Libros"))
    env.paths.ensure_share_sub("Libros")

    by_name = {s["name"]: s for s in env.service.share_subs()}
    assert by_name["Libros"]["count"] == 1

    created = env.service.create_share_sub("Nueva")
    assert created["name"] == "Nueva"
    assert os.path.isdir(created["path"])


def test_activity(env):
    _set_status(env, "d" * 40, state="downloading")
    _set_status(env, "s" * 40, state="seeding", finished=True)

    ids, active, seeding = env.service.activity()

    assert ids == {"d" * 40}
    assert active == 1
    assert seeding == 1


def test_views_tab_y_windows_path(env):
    _add(env, "e" * 40, "malo", save_path=env.config.temp_root)
    _set_status(env, "e" * 40, name="malo", state="error")
    _add(env, "d" * 40, "bajando", save_path=env.config.temp_root)
    _set_status(env, "d" * 40, name="bajando", state="downloading")
    _add(env, "r" * 40, "listo", save_path=env.config.temp_root)
    _set_status(env, "r" * 40, name="listo", state="seeding", finished=True)
    share = os.path.join(env.config.share_root, "Libros")
    _add(env, "c" * 40, "compartido", kind="compartir", share_sub="Libros",
         save_path=share)
    _set_status(env, "c" * 40, name="compartido", state="seeding", finished=True,
                save_path=share)

    tabs = {v["name"]: v["tab"] for v in env.service.views()}
    assert tabs == {
        "malo": "errores",
        "bajando": "descargando",
        "listo": "descargado",
        "compartido": "compartiendo",
    }
    compartido = [v for v in env.service.views() if v["name"] == "compartido"][0]
    assert compartido["content_path"] == os.path.join(share, "compartido")
    assert compartido["windows_path"] == "F:\\compartir\\Libros\\compartido"


def test_global_view_guard_mount(env):
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, down_rate=10, up_rate=5)
    env.fs["state"] = FsState(mount_ok=False, free_bytes=0)

    env.service.tick()
    global_view = env.service.global_view()

    assert global_view["guard"] == "mount"
    assert global_view["free_bytes"] == 0


# --- ciclo ----------------------------------------------------------------

def test_tick_montaje_perdido_un_solo_aviso(env):
    _add(env, "a" * 40, "uno")
    _set_status(env, "a" * 40, name="uno", state="downloading")
    _add(env, "b" * 40, "pausado", user_paused=True)
    _set_status(env, "b" * 40, name="pausado", state="paused", paused=True)
    env.fs["state"] = FsState(mount_ok=False, free_bytes=0)

    env.service.tick()
    env.service.tick()

    assert env.store.get_torrent("a" * 40).guard == "mount"
    errors = [n for n in env.notifier.since(0) if n.level == "error"]
    assert len(errors) == 1
    assert env.service.global_view()["guard"] == "mount"

    env.fs["state"] = FsState(mount_ok=True, free_bytes=10 ** 12)
    env.service.tick()

    assert env.store.get_torrent("a" * 40).guard is None
    assert env.engine.statuses_map["a" * 40].paused is False
    assert ("resume", "b" * 40) not in env.engine.calls


def test_tick_mueve_puntual_terminado(env):
    dest = str(env.tmp_path / "dest")
    os.makedirs(dest)
    _add(env, "a" * 40, "uno", move_to=dest)
    _set_status(env, "a" * 40, name="uno", state="seeding", finished=True)

    env.service.tick()

    assert ("move", "a" * 40, dest) in env.engine.calls


def test_eventos_moved_y_move_failed(env):
    dest = str(env.tmp_path / "dest")
    _add(env, "a" * 40, "uno", move_to=dest)
    _set_status(env, "a" * 40, name="uno")

    env.service.handle_events([Event("moved", "a" * 40, detail=dest)])
    assert env.store.get_torrent("a" * 40) is None
    assert ("remove", "a" * 40, False) in env.engine.calls
    assert any("quitado de la lista" in n.message for n in env.notifier.since(0))

    env.service.handle_events([Event("move_failed", "a" * 40, detail="boom")])
    assert env.store.get_torrent("a" * 40) is None


def test_tick_para_siembra_por_ratio(env):
    _add(env, "a" * 40, "uno")
    _set_status(env, "a" * 40, name="uno", state="seeding", finished=True,
                ratio=2.0)

    env.service.tick()

    record = env.store.get_torrent("a" * 40)
    assert record.seeding_stopped_at is not None
    assert ("pause", "a" * 40) in env.engine.calls
    assert env.service.views()[0]["tab"] == "descargado"


def test_tick_aplica_limites_la_primera_vez(env):
    env.service.tick()
    assert env.engine.limits[-1] == (0, 0, 3, True)

    env.service.tick()
    assert len(env.engine.limits) == 1


def test_tick_reintenta_limites_tras_fallo(env):
    original = env.engine.apply_limits
    fallos = {"n": 1}

    def apply_limits(*args):
        if fallos["n"]:
            fallos["n"] -= 1
            raise RuntimeError("boom")
        original(*args)

    env.engine.apply_limits = apply_limits

    env.service.tick()
    assert env.engine.limits == []
    errores = [n for n in env.notifier.since(0) if n.level == "error"]
    assert len(errores) == 1

    env.service.tick()
    assert env.engine.limits[-1] == (0, 0, 3, True)

    env.service.tick()
    assert len(env.engine.limits) == 1
    assert len([n for n in env.notifier.since(0) if n.level == "error"]) == 1


# --- eventos y reconciliación --------------------------------------------

def test_evento_finished_avisa_una_vez(env):
    _add(env, "a" * 40, "uno")

    env.service.handle_events([Event("finished", "a" * 40)])
    assert env.store.get_torrent("a" * 40).finished_at is not None
    total = len(env.notifier.since(0))

    env.service.handle_events([Event("finished", "a" * 40)])
    assert len(env.notifier.since(0)) == total


def test_eventos_sin_registro_se_ignoran(env):
    env.service.handle_events([
        Event("finished", "no-existe"),
        Event("error", "no-existe", detail="x"),
    ])
    assert env.notifier.since(0) == []


def test_evento_metadata_actualiza_nombre(env):
    _add(env, "a" * 40, "viejo")
    env.service.handle_events([Event("metadata", "a" * 40, detail="nuevo")])
    assert env.store.get_torrent("a" * 40).name == "nuevo"


def test_reconcile_crea_y_borra(env):
    share = os.path.join(env.config.share_root, "Música")
    env.engine.statuses_map["a" * 40] = _status(
        "a" * 40, name="disco", state="seeding", finished=True,
        save_path=share, added_at=99,
    )
    _add(env, "b" * 40, "huerfano", save_path=env.config.temp_root)

    env.service.reconcile()

    assert env.store.get_torrent("b" * 40) is None
    record = env.store.get_torrent("a" * 40)
    assert record.kind == "compartir"
    assert record.share_sub == "Música"
    assert record.added_at == 99


def test_reconcile_pausa_los_marcados(env):
    _add(env, "a" * 40, user_paused=True)
    _set_status(env, "a" * 40, state="paused", paused=True)

    env.service.reconcile()

    assert ("pause", "a" * 40) in env.engine.calls


# --- inspección -----------------------------------------------------------

def test_inspect_files_valido_y_error(env):
    data = _torrent_bytes("uno")

    previews, errors = env.service.inspect_files(
        [("bueno.torrent", data), ("malo.torrent", b"")]
    )

    assert len(previews) == 1
    assert previews[0]["source"] == "file"
    assert previews[0]["duplicate"] is False
    assert errors == [
        {"name": "malo.torrent", "message": errors[0]["message"]},
    ]
    assert "no es un .torrent" in errors[0]["message"]


def test_inspect_magnets_valido_y_error(env):
    uri = "magnet:?xt=urn:btih:" + "a" * 40 + "&dn=uno"

    previews, errors = env.service.inspect_magnets(uri + "\nno-magnet")

    assert len(previews) == 1
    assert previews[0]["source"] == "magnet"
    assert previews[0]["name"] == "uno"
    assert previews[0]["size"] == -1
    assert len(errors) == 1
    assert errors[0]["name"] == "no-magnet"


# --- correcciones del revisor --------------------------------------------

def test_auto_remove_fuera_de_temp_root_no_borra(env):
    fuera = str(env.tmp_path / "fuera")
    os.makedirs(fuera)
    env.service.update_settings({"temp_autoremove_days": 1})
    _add(env, "a" * 40, save_path=fuera, seeding_stopped_at=1, finished_at=0)
    _set_status(env, "a" * 40, state="paused", finished=True, save_path=fuera)
    env.now["t"] = 10 * 86400

    env.service.tick()

    assert ("remove", "a" * 40, False) in env.engine.calls


def test_remove_captura_engine_error_y_borra(env):
    _add(env, "a" * 40, "uno")
    env.store.upsert_totals("a" * 40, "uno", 5, 1, 2)
    env.now["t"] = 777.0

    env.service.remove("a" * 40, False)

    assert env.store.get_torrent("a" * 40) is None
    totals = {t.id: t for t in env.store.list_totals()}
    assert totals["a" * 40].removed_at == 777


def test_reconcile_quita_movido(env):
    dest = str(env.tmp_path / "dest")
    os.makedirs(dest)
    _add(env, "a" * 40, kind="puntual", save_path=env.config.temp_root,
         move_to=dest)
    _set_status(env, "a" * 40, state="seeding", finished=True, save_path=dest)

    env.service.reconcile()

    assert env.store.get_torrent("a" * 40) is None
    assert ("remove", "a" * 40, False) in env.engine.calls


def test_path_error_se_convierte_en_service_error(env):
    with pytest.raises(ServiceError):
        env.service.create_share_sub("mala/nombre")
    with pytest.raises(ServiceError):
        env.service.add_batch([], "compartir", "mala/nombre", None, False)
    with pytest.raises(ServiceError):
        env.service.set_favorite(str(env.tmp_path.parent), True)


def test_poco_espacio_un_solo_aviso(env):
    env.service.update_settings({"min_free_gb": 10})
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, state="downloading")

    for mult in (0.5, 1.05, 0.5, 1.05):
        env.fs["state"] = FsState(mount_ok=True, free_bytes=int(mult * 10 * GiB))
        env.service.tick()

    warnings = [
        n for n in env.notifier.since(0) if "Poco espacio" in n.message
    ]
    assert len(warnings) == 1
    assert env.store.get_torrent("a" * 40).guard == "space"


def test_error_de_accion_no_repite_aviso_hasta_exito(env):
    dest = str(env.tmp_path / "dest")
    os.makedirs(dest)
    _add(env, "a" * 40, "uno", move_to=dest)
    _set_status(env, "a" * 40, name="uno", state="seeding", finished=True)

    def falla(id, destino):
        raise EngineError("no se pudo mover")

    env.engine.move = falla
    env.service.tick()
    env.service.tick()
    errores = [
        n for n in env.notifier.since(0) if "no se pudo mover" in n.message
    ]
    assert len(errores) == 1

    env.engine.move = lambda id, destino: env.engine.calls.append(
        ("move", id, destino)
    )
    env.service.tick()
    env.engine.move = falla
    env.service.tick()
    errores = [
        n for n in env.notifier.since(0) if "no se pudo mover" in n.message
    ]
    assert len(errores) == 2


def test_fallo_de_limites_no_impide_guardia_de_montaje(env):
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, state="downloading")

    def falla(*args):
        raise EngineError("limites")

    env.engine.apply_limits = falla
    env.fs["state"] = FsState(mount_ok=False, free_bytes=0)
    env.service.tick()
    env.service.tick()

    assert env.store.get_torrent("a" * 40).guard == "mount"
    assert env.service.global_view()["guard"] == "mount"
    errores = [n for n in env.notifier.since(0) if n.message == "limites"]
    assert len(errores) == 1


def test_alta_revierte_en_el_motor_si_falla_el_store(env, monkeypatch):
    token = _register(env, _parsed("a" * 40, data=b"uno"))

    def falla(record):
        raise RuntimeError("store roto")

    monkeypatch.setattr(env.store, "add_torrent", falla)

    result = env.service.add_batch(
        [{"token": token["token"]}], "puntual", None, None, False
    )

    assert result[0]["status"] == "error"
    assert ("remove", "a" * 40, False) in env.engine.calls
    assert env.store.get_torrent("a" * 40) is None


def test_montaje_caido_bloquea_acciones(env):
    _add(env, "a" * 40)
    _set_status(env, "a" * 40)
    token = _register(env, _parsed("b" * 40, data=b"b"))
    env.fs["state"] = FsState(mount_ok=False, free_bytes=0)
    env.service.tick()

    llamadas = [
        lambda: env.service.recheck("a" * 40),
        lambda: env.service.resume("a" * 40),
        lambda: env.service.remove("a" * 40, False),
        lambda: env.service.add_batch(
            [{"token": token["token"]}], "puntual", None, None, False
        ),
        lambda: env.service.add_direct([], "", None, None, None),
        lambda: env.service.create_share_sub("Nueva"),
    ]
    for llamada in llamadas:
        with pytest.raises(ServiceError) as info:
            llamada()
        assert "Disco no montado" in str(info.value)


def test_update_settings_reaplica_limites(env):
    env.service.update_settings({
        "down_limit_kib": 7,
        "up_limit_kib": 8,
        "max_active_downloads": 5,
        "upnp": True,
    })

    assert env.engine.limits[-1] == (7, 8, 5, True)


def test_guard_release_no_reanuda_si_siembra_parada(env):
    _add(env, "a" * 40, guard="mount", seeding_stopped_at=123)
    _set_status(env, "a" * 40, state="paused", paused=True)

    env.service.tick()

    assert env.store.get_torrent("a" * 40).guard is None
    assert ("resume", "a" * 40) not in env.engine.calls


def test_evento_move_failed(env):
    _add(env, "a" * 40, "uno", move_to="/tmp/dest")

    env.service.handle_events([Event("move_failed", "a" * 40, detail="boom")])

    assert env.store.get_torrent("a" * 40).move_to is None
    assert any("No se pudo mover" in n.message for n in env.notifier.since(0))


def test_evento_delete_failed(env):
    _add(env, "a" * 40, "uno")

    env.service.handle_events([Event("delete_failed", "a" * 40, detail="boom")])

    assert any("No se pudieron borrar" in n.message for n in env.notifier.since(0))


def test_evento_delete_failed_tras_borrar_el_registro(env):
    _add(env, "a" * 40, "uno")
    _set_status(env, "a" * 40, name="uno")

    env.service.remove("a" * 40, True)
    assert env.store.get_torrent("a" * 40) is None
    env.service.handle_events(
        [Event("delete_failed", "a" * 40, detail="uno: sin permiso")]
    )

    notices = [
        notice
        for notice in env.notifier.since(0)
        if notice.title == "Borrado fallido"
    ]
    assert notices and "uno: sin permiso" in notices[0].message


def test_global_view_counts(env):
    _add(env, "d" * 40, "bajando")
    _set_status(env, "d" * 40, name="bajando", state="downloading")
    _add(env, "r" * 40, "listo")
    _set_status(env, "r" * 40, name="listo", state="seeding", finished=True)
    _add(env, "e" * 40, "malo")
    _set_status(env, "e" * 40, name="malo", state="error")

    counts = env.service.global_view()["counts"]

    assert counts == {
        "descargando": 1,
        "descargado": 1,
        "compartiendo": 0,
        "errores": 1,
    }


def test_details(env):
    _add(env, "a" * 40, "uno")
    _set_status(env, "a" * 40, name="uno")

    out = env.service.details("a" * 40)

    assert out["torrent"]["id"] == "a" * 40
    assert out["files"] == [] and out["peers"] == [] and out["trackers"] == []
    with pytest.raises(NotFound):
        env.service.details("no-existe")


def test_reconcile_crea_puntual(env):
    save = os.path.join(env.config.temp_root, "suelto")
    env.engine.statuses_map["a" * 40] = _status(
        "a" * 40, name="suelto", state="downloading", save_path=save, added_at=7
    )

    env.service.reconcile()

    record = env.store.get_torrent("a" * 40)
    assert record.kind == "puntual"
    assert record.share_sub is None
    assert record.added_at == 7


def test_espacio_nuevo_a_105x_no_avisa(env):
    env.service.update_settings({"min_free_gb": 10})
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, state="downloading")

    env.fs["state"] = FsState(mount_ok=True, free_bytes=int(1.05 * 10 * GiB))
    env.service.tick()

    assert env.store.get_torrent("a" * 40).guard is None
    assert [n for n in env.notifier.since(0) if "Poco espacio" in n.message] == []


def test_espacio_rearma_y_avisa_dos_veces(env):
    env.service.update_settings({"min_free_gb": 10})
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, state="downloading")

    for mult in (0.5, 1.3, 0.5):
        env.fs["state"] = FsState(mount_ok=True, free_bytes=int(mult * 10 * GiB))
        env.service.tick()

    avisos = [n for n in env.notifier.since(0) if "Poco espacio" in n.message]
    assert len(avisos) == 2


def test_espacio_no_rearma_con_105x(env):
    env.service.update_settings({"min_free_gb": 10})
    _add(env, "a" * 40)
    _set_status(env, "a" * 40, state="downloading")

    env.fs["state"] = FsState(mount_ok=True, free_bytes=int(0.5 * 10 * GiB))
    env.service.tick()
    env.service.resume("a" * 40)
    env.fs["state"] = FsState(mount_ok=True, free_bytes=int(1.05 * 10 * GiB))
    env.service.tick()
    env.fs["state"] = FsState(mount_ok=True, free_bytes=int(0.5 * 10 * GiB))
    env.service.tick()

    avisos = [n for n in env.notifier.since(0) if "Poco espacio" in n.message]
    assert len(avisos) == 1


def test_save_path_real_en_auto_remove(env):
    fuera = str(env.tmp_path / "fuera")
    os.makedirs(fuera)
    env.service.update_settings({"temp_autoremove_days": 1})
    _add(env, "a" * 40, save_path=env.config.temp_root, moved=False,
         seeding_stopped_at=1, finished_at=0)
    _set_status(env, "a" * 40, state="paused", finished=True, save_path=fuera)
    env.now["t"] = 10 * 86400

    env.service.tick()

    assert ("remove", "a" * 40, False) in env.engine.calls


def test_add_direct_no_inspecciona_sin_montaje(env, monkeypatch):
    inspecciones = []
    monkeypatch.setattr(
        env.service,
        "inspect_files",
        lambda files: inspecciones.append(files) or ([], []),
    )
    env.fs["state"] = FsState(mount_ok=False, free_bytes=0)
    env.service.tick()

    with pytest.raises(ServiceError):
        env.service.add_direct([("x.torrent", b"")], "", None, None, None)
    assert inspecciones == []


# --- procesar película (cola) ---------------------------------------------

ID_A, ID_B, ID_C = "a" * 40, "b" * 40, "c" * 40


def _read_if_exists(path: Path) -> bytes | None:
    return path.read_bytes() if path.exists() else None


def _spy_finalize(monkeypatch, pause_s=0.0):
    """Envuelve movie.finalize: anota la entrada y cuántas corren a la vez."""
    real = movie.finalize
    calls: list[dict] = []
    state = {"active": 0, "max": 0}
    lock = threading.Lock()

    def spy(content_path, video, sub, target, year, progress=None):
        with lock:
            state["active"] += 1
            state["max"] = max(state["max"], state["active"])
        try:
            calls.append(
                {
                    "content_path": content_path,
                    "listing": (
                        sorted(os.listdir(content_path))
                        if os.path.isdir(content_path)
                        else None
                    ),
                    "sub": sub,
                    "sub_bytes": Path(sub).read_bytes(),
                    "orig_bytes": _read_if_exists(Path(video).with_suffix(".orig.srt")),
                }
            )
            time.sleep(pause_s)
            return real(content_path, video, sub, target, year, progress)
        finally:
            with lock:
                state["active"] -= 1

    monkeypatch.setattr("orxata.service.movie.finalize", spy)
    return SimpleNamespace(calls=calls, state=state)


def _blocking_finalize(monkeypatch, fail=True):
    """finalize falso que avisa de que ha empezado y espera a `release`."""
    started = threading.Event()
    release = threading.Event()
    seen: list[str] = []

    def fake(content_path, video, sub, target, year, progress=None):
        seen.append(content_path)
        progress(100, 200)
        started.set()
        release.wait(timeout=5)
        if fail:
            raise RuntimeError("boom")
        return f"{year}/{os.path.basename(content_path)}"

    monkeypatch.setattr("orxata.service.movie.finalize", fake)
    return SimpleNamespace(started=started, release=release, seen=seen)


def _notices(env, level, title):
    return [
        notice
        for notice in env.notifier.since(0)
        if notice.level == level and notice.title == title
    ]


def _esp_ready(env, id, name):
    """Película puntual terminada con vídeo y subtítulo local, destino ESP creado."""
    os.makedirs(env.esp_root, exist_ok=True)
    folder = _prepare_folder(env, name)
    _finished_puntual(env, id, name, str(env.tmp_path))
    return folder


def _dest(env, name, year=2026):
    return os.path.join(env.esp_root, str(year), name)


async def test_process_sub_local(env, monkeypatch):
    name = "Peli (2026) [1080p] [YTS.GG]"
    _esp_ready(env, ID_A, name)
    spy = _spy_finalize(monkeypatch)

    async def nofetch(url):
        raise AssertionError("fetch no debe llamarse")

    service = _process_service(env, fetch=nofetch, run=_no_embedded_run())
    results = service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    assert sorted(os.listdir(_dest(env, name))) == [f"{name}.mp4", f"{name}.srt"]
    assert spy.calls[0]["listing"] == sorted([f"{name}.mp4", f"{name}.srt", "Subs"])
    assert ("pause", ID_A) in env.engine.calls
    assert env.store.get_torrent(ID_A) is None
    ok = _notices(env, "success", "Película procesada")
    assert len(ok) == 1
    assert ok[0].message.startswith("Peli → ")
    assert ok[0].message.endswith(" · subtítulo de la descarga")
    assert service._stage == {} and service._queue == deque()


async def test_process_sub_incrustado(env):
    name = "Peli (2026)"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Peli.mp4").write_bytes(b"x" * 5000)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    service = _process_service(env, run=_emb_probe_run())
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert sorted(os.listdir(_dest(env, name))) == ["Peli.mp4", "Peli.srt"]
    assert _notices(env, "success", "Película procesada")[0].message.endswith(
        " · subtítulo pista del vídeo"
    )


async def test_process_sub_incrustado_gana_al_local(env):
    name = "Peli (2026)"
    _prepare_folder(env, name)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    service = _process_service(env, run=_emb_probe_run())
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert _notices(env, "success", "Película procesada")[0].message.endswith(
        " · subtítulo pista del vídeo"
    )


async def test_process_sub_incrustado_incompleto_pasa_al_local(env):
    name = "Peli (2026)"
    _prepare_folder(env, name)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    incomplete = _srt_bytes([(0.0, 10.0, "Incrustado incompleto " + "x" * 2000)])

    service = _process_service(
        env, run=_duration_embedded_run(120.0, incomplete)
    )
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert _notices(env, "success", "Película procesada")[0].message.endswith(
        " · subtítulo de la descarga"
    )
    assert (Path(_dest(env, name)) / f"{name}.srt").read_bytes() == _SRT_BYTES


async def test_process_local_ajeno_con_anuncios_no_se_toca(env, monkeypatch):
    name = "Peli (2026)"
    folder = _prepare_folder(env, name)
    local = folder / "Subs" / "spa.srt"
    with_ad = _srt_bytes(
        list(_VOICE_CUES) + [(119.0, 119.5, "Advertise your product here")]
    )
    local.write_bytes(with_ad)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    seen = []
    real = movie.finalize

    def spy(content_path, video, sub, target, year, progress=None):
        seen.append(local.read_bytes())
        return real(content_path, video, sub, target, year, progress)

    monkeypatch.setattr("orxata.service.movie.finalize", spy)
    service = _process_service(env, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert seen == [with_ad]
    final = (Path(_dest(env, name)) / f"{name}.srt").read_bytes()
    assert b"Advertise" not in final


async def test_process_local_es_el_propio_dest(env):
    name = "Peli (2026)"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / f"{name}.mp4").write_bytes(b"x" * 5000)
    dest = folder / f"{name}.es.srt"
    dest.write_bytes(
        _srt_bytes(
            list(_VOICE_CUES) + [(119.0, 119.5, "Advertise your product here")]
        )
    )
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    service = _process_service(env, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    final = (Path(_dest(env, name)) / f"{name}.srt").read_bytes()
    assert b"Advertise" not in final
    assert env.store.get_torrent(ID_A) is None


async def test_process_pelicula_sin_duracion_acepta_el_local(env):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)

    service = _process_service(env, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    final = Path(_dest(env, name)) / f"{name}.srt"
    assert final.read_bytes() == _SRT_BYTES
    assert _notices(env, "success", "Película procesada")


async def test_process_sub_descargado(env):
    name = "Tony (2026) [1080p]"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Tony.mp4").write_bytes(b"x" * 5000)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    fetch = _yts_fetch(env.config.subs_url, "Tony", 2026)
    service = _process_service(env, fetch=fetch, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert sorted(os.listdir(_dest(env, name))) == ["Tony.mp4", "Tony.srt"]
    assert _notices(env, "success", "Película procesada")[0].message.endswith(
        " · subtítulo de yts-subs.com"
    )


async def test_process_corrige_sincronia(env, monkeypatch):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    # La voz va 2 s antes que el subtítulo local: hay que adelantarlo.
    service = _process_service(env, speech=_shifted_speech(-2.0))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    cues = subsync.parse_srt((Path(_dest(env, name)) / f"{name}.srt").read_bytes())
    assert len(cues) == len(_VOICE_CUES)
    assert cues[5][0] == pytest.approx(_VOICE_CUES[5][0] - 2.0, abs=0.1)
    assert env.store.get_torrent(ID_A) is None


async def test_process_ingles_previo_pasa_a_orig(env, monkeypatch):
    name = "Peli (2026)"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Peli (2026).mp4").write_bytes(b"x" * 5000)
    english = b"1\r\n00:00:01,000 --> 00:00:02,000\r\nhello\r\n"
    (folder / "Peli (2026).srt").write_bytes(english)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    spy = _spy_finalize(monkeypatch)

    fetch = _yts_fetch(env.config.subs_url, "Peli", 2026)
    service = _process_service(env, fetch=fetch, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert spy.calls[0]["listing"] == [
        "Peli (2026).mp4",
        "Peli (2026).orig.srt",
        "Peli (2026).srt",
    ]
    assert spy.calls[0]["sub_bytes"] == _SRT_BYTES
    assert spy.calls[0]["orig_bytes"] == english


async def test_process_sub_local_se_copia_y_conserva_el_original(env, monkeypatch):
    name = "Peli (2026)"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Peli (2026).mp4").write_bytes(b"x" * 5000)
    subs_dir = folder / "Subs"
    subs_dir.mkdir()
    (subs_dir / "Spanish.srt").write_bytes(_SRT_BYTES)
    os.makedirs(env.esp_root)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    originals = []

    real = movie.finalize

    def spy(content_path, video, sub, target, year, progress=None):
        originals.append((subs_dir / "Spanish.srt").read_bytes())
        originals.append(Path(sub).read_bytes())
        return real(content_path, video, sub, target, year, progress)

    monkeypatch.setattr("orxata.service.movie.finalize", spy)
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert originals == [_SRT_BYTES, _SRT_BYTES]


async def test_process_lote_de_tres_en_orden_y_una_a_una(env, monkeypatch):
    names = ["Uno (2026)", "Dos (2026)", "Tres (2026)"]
    ids = [ID_A, ID_B, ID_C]
    for id, name in zip(ids, names):
        _esp_ready(env, id, name)
    spy = _spy_finalize(monkeypatch, pause_s=0.05)

    service = _process_service(env)
    results = service.process_enqueue(ids, env.esp_id, None)
    await service.drain_processing()

    assert [r["id"] for r in results] == ids and all(r["ok"] for r in results)
    assert spy.state["max"] == 1
    assert [Path(call["content_path"]).name for call in spy.calls] == names
    for name in names:
        assert os.path.isdir(_dest(env, name))
        assert not (env.tmp_path / name).exists()
    assert env.store.list_torrents() == []


async def test_process_lote_una_sin_subtitulos_no_para_las_demas(env):
    os.makedirs(env.esp_root)
    _prepare_folder(env, "Uno (2026)")
    sin_subs = env.tmp_path / "Dos (2026)"
    sin_subs.mkdir()
    (sin_subs / "Dos.mp4").write_bytes(b"x" * 5000)
    _prepare_folder(env, "Tres (2026)")
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)"), (ID_C, "Tres (2026)")):
        _finished_puntual(env, id, name, str(env.tmp_path))

    fetch = FakeFetch({f"{env.config.subs_url}/search/Dos": b"<html></html>"})
    service = _process_service(env, fetch=fetch, run=lambda cmd: (1, b""))
    service.process_enqueue([ID_A, ID_B, ID_C], env.esp_id, None)
    await service.drain_processing()

    assert env.store.get_torrent(ID_A) is None
    assert env.store.get_torrent(ID_C) is None
    assert os.path.isdir(_dest(env, "Uno (2026)"))
    assert os.path.isdir(_dest(env, "Tres (2026)"))
    assert env.store.get_torrent(ID_B).user_paused is True
    assert "No se ha tocado nada" in service._process_errors[ID_B]
    errors = _notices(env, "error", "No se pudo procesar")
    assert len(errors) == 1 and errors[0].torrent_id == ID_B
    view = next(v for v in service.views() if v["id"] == ID_B)
    assert view["process_error"] == service._process_errors[ID_B]
    assert view["process_stage"] is None


@pytest.mark.parametrize("garbage", [False, True])
async def test_process_sin_sincronia_fiable_no_mueve(env, garbage):
    name = "Peli (2026)"
    folder = _esp_ready(env, ID_A, name)
    if garbage:
        # Voz que no casa con los tiempos del subtítulo: la sincronía sale «unsure».
        noise = np.random.default_rng(7).random(_VOICE_LENGTH).astype(np.float32)
        speech = lambda video: (noise > 0.5).astype(np.float32)
    else:
        speech = _failing_speech

    service = _process_service(env, speech=speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert "sin sincronía fiable" in service._process_errors[ID_A]
    assert (
        "Queda junto al vídeo: si está bien, pulsa «Mover igualmente»."
        in service._process_errors[ID_A]
    )
    assert env.store.get_torrent(ID_A).user_paused is True
    assert (folder / f"{name}.srt").exists()
    assert (folder / f"{name}.mp4").exists()
    assert not os.path.exists(_dest(env, name))
    assert len(_notices(env, "error", "No se pudo procesar")) == 1


async def test_process_sin_sincronia_fiable_guarda_el_pendiente(env):
    name = "Peli (2026)"
    folder = _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, {ID_A: 1999})
    await service.drain_processing()

    pending = service._unsynced[ID_A]
    assert pending.destination == env.esp_id
    assert pending.year == 1999
    assert pending.files == ((str(folder / f"{name}.mp4"), str(folder / f"{name}.srt")),)
    assert pending.series is False
    assert pending.source == "local"
    assert pending.provider is None
    view = next(v for v in service.views() if v["id"] == ID_A)
    assert view["process_error"] == service._process_errors[ID_A]
    assert view["process_unsynced"] is True


async def test_process_force_mueve_sin_buscar_ni_sincronizar(env, monkeypatch):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, {ID_A: 1998})
    await service.drain_processing()
    assert ID_A in service._unsynced

    def prohibido(*args, **kwargs):
        raise AssertionError("no debe buscar ni sincronizar")

    monkeypatch.setattr("orxata.service.subsync.sync", prohibido)
    monkeypatch.setattr("orxata.service.movie.find_video", prohibido)

    results = service.process_force([ID_A])
    # Ya en cola: el botón desaparece aunque el pendiente siga guardado.
    assert next(v for v in service.views() if v["id"] == ID_A)["process_unsynced"] is False
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    dest = _dest(env, name, year=1998)
    assert sorted(os.listdir(dest)) == [f"{name}.mp4", f"{name}.srt"]
    assert env.store.get_torrent(ID_A) is None
    assert ID_A not in service._unsynced
    ok = _notices(env, "success", "Película procesada")
    assert len(ok) == 1
    assert ok[0].message.endswith(
        " · subtítulo de la descarga · sincronía revisada a mano"
    )


async def test_process_force_sin_pendiente(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)

    results = service.process_force([ID_A])

    assert results == [
        {
            "id": ID_A,
            "ok": False,
            "message": "Esta película no tiene un subtítulo pendiente de confirmar.",
        }
    ]
    assert service._queue == deque() and service._stage == {}


async def test_process_force_si_falta_el_sub_limpia_el_pendiente(env):
    name = "Peli (2026)"
    folder = _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    os.remove(folder / f"{name}.srt")

    results = service.process_force([ID_A])

    assert results[0]["ok"] is False
    assert results[0]["message"] == (
        "El vídeo o el subtítulo ya no están junto a la descarga; "
        "vuelve a procesarla."
    )
    assert ID_A not in service._unsynced
    view = next(v for v in service.views() if v["id"] == ID_A)
    assert view["process_unsynced"] is False


async def test_process_force_remove_durante_el_worker_no_borra(env, monkeypatch):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    started = threading.Event()
    release = threading.Event()
    real_exists = os.path.exists
    content_path = str(env.tmp_path / name)

    def blocked_exists(path):
        if path == content_path:
            started.set()
            release.wait(timeout=5)
        return real_exists(path)

    monkeypatch.setattr("orxata.service.os.path.exists", blocked_exists)
    results = service.process_force([ID_A])
    assert results[0]["ok"] is True
    await asyncio.to_thread(started.wait, 5)

    # Mientras el worker está en el primer await, el id ya cuenta como en curso.
    with pytest.raises(ServiceError, match="Se está procesando"):
        service.remove(ID_A, False)
    assert env.store.get_torrent(ID_A) is not None

    release.set()
    await service.drain_processing()

    assert os.path.isdir(_dest(env, name))
    assert env.store.get_torrent(ID_A) is None


async def test_process_force_doble_clic_solo_encola_una_vez(env):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    first = service.process_force([ID_A])
    second = service.process_force([ID_A])

    assert first == [{"id": ID_A, "ok": True, "message": ""}]
    assert second == [
        {
            "id": ID_A,
            "ok": False,
            "message": "Ya está en la cola de procesado.",
        }
    ]
    await service.drain_processing()
    assert os.path.isdir(_dest(env, name))
    assert env.store.get_torrent(ID_A) is None


async def test_process_force_fallo_al_mover_conserva_el_pendiente(env, monkeypatch):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    def falla(*args, **kwargs):
        raise RuntimeError("boom")

    monkeypatch.setattr("orxata.service.movie.finalize", falla)
    results = service.process_force([ID_A])
    await service.drain_processing()

    assert results[0]["ok"] is True
    assert ID_A in service._unsynced
    view = next(v for v in service.views() if v["id"] == ID_A)
    assert view["process_unsynced"] is True
    assert view["process_error"] == "boom"
    assert not os.path.exists(_dest(env, name))


async def test_process_force_reanudar_borra_el_pendiente(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    service.resume(ID_A)

    assert ID_A not in service._unsynced


async def test_process_force_reencolar_borra_el_pendiente(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    service.process_enqueue([ID_A], env.esp_id, None)

    assert ID_A not in service._unsynced
    await service.drain_processing()


async def test_process_force_borrar_borra_el_pendiente(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env, speech=_failing_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()
    assert ID_A in service._unsynced

    service.remove(ID_A, False)

    assert ID_A not in service._unsynced


async def test_process_rechazos_por_id(env):
    os.makedirs(env.esp_root)
    _prepare_folder(env, "Buena (2026)")
    _finished_puntual(env, ID_A, "Buena (2026)", str(env.tmp_path))
    _prepare_folder(env, "Sinanio")
    _finished_puntual(env, ID_B, "Sinanio", str(env.tmp_path))
    share = os.path.join(env.config.share_root, "Libros")
    _add(env, "c" * 40, "comp (2020)", kind="compartir", share_sub="Libros",
         save_path=share)
    _set_status(env, "c" * 40, state="seeding", finished=True, save_path=share)
    _add(env, "d" * 40, "bajando (2020)")
    _set_status(env, "d" * 40, state="downloading", finished=False)
    _add(env, "e" * 40, "moviendo (2020)")
    _set_status(env, "e" * 40, state="moving", finished=True)
    _add(env, "f" * 40, "fallo (2020)")
    _set_status(env, "f" * 40, state="error", finished=True)
    _add(env, "1" * 40, "guardia (2020)", guard="space")
    _set_status(env, "1" * 40, state="seeding", finished=True)
    _add(env, "2" * 40, "fuera de rango")
    _set_status(env, "2" * 40, state="seeding", finished=True)

    service = _process_service(env)
    ids = [ID_A, ID_A, "x" * 40, "c" * 40, "d" * 40, "e" * 40, "f" * 40, "1" * 40,
           ID_B, "2" * 40]
    results = service.process_enqueue(ids, env.esp_id, {"2" * 40: 1850})
    by_position = [(r["ok"], r["message"]) for r in results]
    solo = "Solo se pueden procesar descargas puntuales terminadas."

    assert [r["id"] for r in results] == ids
    assert by_position == [
        (True, ""),
        (False, "Ya está en la cola de procesado."),
        (False, f"No existe el torrent {'x' * 40}"),
        (False, solo),
        (False, solo),
        (False, solo),
        (False, solo),
        (False, solo),
        (False, "Falta el año en el nombre: procésala sola y escríbelo."),
        (False, "Año no válido."),
    ]
    assert list(service._stage) == [ID_A]
    await service.drain_processing()
    assert os.path.isdir(_dest(env, "Buena (2026)"))


async def test_process_years_da_el_anio_que_falta(env):
    os.makedirs(env.esp_root)
    _prepare_folder(env, "Sinanio")
    _finished_puntual(env, ID_A, "Sinanio", str(env.tmp_path))

    service = _process_service(env)
    results = service.process_enqueue([ID_A], env.esp_id, {ID_A: 1998})
    await service.drain_processing()

    assert results[0]["ok"] is True
    assert os.path.isdir(_dest(env, "Sinanio", year=1998))


async def test_process_years_pisa_al_del_nombre(env):
    os.makedirs(env.esp_root)
    _prepare_folder(env, "Peli (2026)")
    _finished_puntual(env, ID_A, "Peli (2026)", str(env.tmp_path))

    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, {ID_A: 1999})
    await service.drain_processing()

    assert os.path.isdir(_dest(env, "Peli (2026)", year=1999))


async def test_process_categoria_nonesp_usa_su_destino(env):
    os.makedirs(env.nonesp_root)
    _prepare_folder(env, "Peli (2026)")
    _finished_puntual(env, ID_A, "Peli (2026)", str(env.tmp_path))

    service = _process_service(env)
    service.process_enqueue([ID_A], env.nonesp_id, None)
    await service.drain_processing()

    assert os.path.isdir(
        os.path.join(env.nonesp_root, "2026", "Peli (2026)")
    )


async def test_process_enqueue_destino_inexistente(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)

    with pytest.raises(ServiceError, match="Elige un destino"):
        service.process_enqueue([ID_A], 999, None)
    with pytest.raises(ServiceError, match="Elige un destino"):
        service.process_enqueue([ID_A], True, None)

    assert service._stage == {} and service._worker is None
    assert ("pause", ID_A) not in env.engine.calls


async def test_process_destino_borrado_entre_encolar_y_procesar(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    env.store.remove_destination(env.esp_id)
    await service.drain_processing()

    assert "El destino ya no existe" in service._process_errors[ID_A]
    assert env.store.get_torrent(ID_A).user_paused is True


async def test_process_enqueue_sin_montaje(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)
    service._last_fs = FsState(mount_ok=False, free_bytes=0)

    results = service.process_enqueue([ID_A], env.esp_id, None)

    assert results[0]["ok"] is False
    assert "Disco no montado" in results[0]["message"]
    assert service._stage == {}


async def test_process_vista_con_dos_en_cola_y_una_en_curso(env, monkeypatch):
    names = ["Uno (2026)", "Dos (2026)", "Tres (2026)"]
    ids = [ID_A, ID_B, ID_C]
    for id, name in zip(ids, names):
        _esp_ready(env, id, name)
    block = _blocking_finalize(monkeypatch)
    service = _process_service(env)

    service.process_enqueue(ids, env.esp_id, None)
    await asyncio.to_thread(block.started.wait, 5)
    views = {view["id"]: view for view in service.views()}

    assert views[ID_A]["process_stage"] == "moving"
    assert views[ID_A]["process_queue_pos"] is None
    assert views[ID_A]["processing"] is True
    for id, position in ((ID_B, 1), (ID_C, 2)):
        assert views[id]["process_stage"] == "queued"
        assert views[id]["process_queue_pos"] == position
        assert views[id]["processing"] is False

    block.release.set()
    await service.drain_processing()
    views = {view["id"]: view for view in service.views()}
    for id in ids:
        assert views[id]["process_stage"] is None
        assert views[id]["process_queue_pos"] is None
        assert views[id]["process_error"] == "boom"


async def test_process_etapa_subs_cuenta_como_procesando(env):
    name = "Peli (2026)"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Peli.mp4").write_bytes(b"x" * 5000)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    started = threading.Event()
    release = threading.Event()

    def blocked_run(cmd):
        started.set()
        release.wait(timeout=5)
        return 1, b""

    fetch = FakeFetch({f"{env.config.subs_url}/search/Peli": b"<html></html>"})
    service = _process_service(env, fetch=fetch, run=blocked_run)
    service.process_enqueue([ID_A], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)
    view = service.views()[0]

    assert view["process_stage"] == "subs"
    assert view["processing"] is True

    release.set()
    await service.drain_processing()


async def test_process_etapa_sync(env):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    started = threading.Event()
    release = threading.Event()

    def blocked_speech(video):
        started.set()
        release.wait(timeout=5)
        return _VOICE_SIGNAL

    service = _process_service(env, speech=blocked_speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)
    view = service.views()[0]

    assert view["process_stage"] == "sync"
    assert view["processing"] is True

    release.set()
    await service.drain_processing()


async def test_process_progress_en_vista(env, monkeypatch):
    _esp_ready(env, ID_A, "Peli (2026)")
    started = threading.Event()
    release = threading.Event()

    def finalize_falso(content_path, video, sub, target, year, progress=None):
        progress(50, 200)
        progress(100, 200)
        started.set()
        release.wait(timeout=5)
        raise RuntimeError("boom")

    monkeypatch.setattr("orxata.service.movie.finalize", finalize_falso)
    service = _process_service(env)
    assert service.views()[0]["process_progress"] is None

    service.process_enqueue([ID_A], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)
    env.now["t"] += 4.0
    view = service.views()[0]

    assert view["processing"] is True
    assert view["process_progress"] == {
        "copied": 100,
        "total": 200,
        "rate": 12.5,
        "eta": 8,
    }

    release.set()
    await service.drain_processing()

    assert service.views()[0]["process_progress"] is None


async def test_process_destino_inexistente(env):
    name = "Peli (2026)"
    folder = _prepare_folder(env, name)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert env.store.get_torrent(ID_A).user_paused is True
    assert "No se encuentra" in service._process_errors[ID_A]
    assert (folder / f"{name}.mp4").exists()
    assert (folder / "Subs" / "spa.srt").exists()
    assert len(_notices(env, "error", "No se pudo procesar")) == 1


async def test_process_excepcion_generica(env, monkeypatch):
    _esp_ready(env, ID_A, "Peli (2026)")

    def falla(*args, **kwargs):
        raise RuntimeError("boom")

    monkeypatch.setattr("orxata.service.movie.finalize", falla)
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert env.store.get_torrent(ID_A).user_paused is True
    assert service._process_errors[ID_A] == "boom"
    assert _notices(env, "error", "No se pudo procesar")[0].message.endswith(": boom")
    assert service._stage == {} and service._worker is None


async def test_process_el_worker_sobrevive_a_un_fallo_inesperado(env, monkeypatch):
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)")):
        _esp_ready(env, id, name)
    service = _process_service(env)
    real = service._process_one

    async def one(item):
        if item.id == ID_A:
            raise RuntimeError("inesperado")
        await real(item)

    monkeypatch.setattr(service, "_process_one", one)
    service.process_enqueue([ID_A, ID_B], env.esp_id, None)
    await service.drain_processing()

    assert service._process_errors[ID_A] == "inesperado"
    assert os.path.isdir(_dest(env, "Dos (2026)"))
    assert service._stage == {}


async def test_process_avisa_si_falla_remove(env):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env)

    def falla(id, delete_files):
        raise ServiceError("no se pudo quitar el torrent")

    service.remove = falla
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert os.path.isdir(_dest(env, name))
    assert any(
        "Película movida a" in notice.message
        and "no se pudo quitar el torrent" in notice.message
        for notice in env.notifier.since(0)
    )
    assert not _notices(env, "success", "Película procesada")
    assert ID_A not in service._process_errors


async def test_process_oserror_de_find_video(env, monkeypatch):
    _esp_ready(env, ID_A, "Peli (2026)")

    def falla(path):
        raise OSError("disco roto")

    monkeypatch.setattr("orxata.service.movie.find_video", falla)
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert service._process_errors[ID_A] == "disco roto"
    assert env.store.get_torrent(ID_A).user_paused is True


async def test_process_pausa_antes_de_encolar(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)

    def falla(id):
        raise EngineError("no se pudo pausar")

    env.engine.pause = falla
    results = service.process_enqueue([ID_A], env.esp_id, None)

    assert results == [{"id": ID_A, "ok": False, "message": "no se pudo pausar"}]
    assert ID_A not in service._stage
    assert not service._queue
    assert service._worker is None


async def test_process_fichero_suelto_borra_srt_temporal(env):
    os.makedirs(env.esp_root)
    os.makedirs(env.config.temp_root, exist_ok=True)
    name = "Tony (2026).mkv"
    (Path(env.config.temp_root) / name).write_bytes(b"x" * 5000)
    _finished_puntual(env, ID_A, name, env.config.temp_root)
    fetch = _yts_fetch(env.config.subs_url, "Tony", 2026)
    service = _process_service(env, fetch=fetch, run=lambda cmd: (1, b""))

    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert not (Path(env.config.temp_root) / "Tony (2026).srt").exists()
    assert not (Path(env.config.temp_root) / "Tony (2026).es.srt").exists()
    assert sorted(os.listdir(_dest(env, "Tony (2026)"))) == [name, "Tony (2026).srt"]


async def test_process_descarta_en_silencio_si_ya_no_vale(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    # El torrent deja de estar terminado antes de que le llegue el turno.
    _set_status(env, ID_A, state="downloading", finished=False)
    await service.drain_processing()

    assert service._stage == {}
    assert ID_A not in service._process_errors
    assert not _notices(env, "error", "No se pudo procesar")
    assert env.store.get_torrent(ID_A).user_paused is False
    assert ("resume", ID_A) in env.engine.calls


async def test_process_descarta_marca_error_si_no_puede_reanudar(env):
    _esp_ready(env, ID_A, "Peli (2026)")
    env.store.update_torrent(ID_A, user_paused=True)
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    _set_status(env, ID_A, state="downloading", finished=False)

    await service.drain_processing()

    assert env.store.get_torrent(ID_A).user_paused is True
    assert ID_A in service._process_errors
    assert ("resume", ID_A) not in env.engine.calls


async def test_process_remove_de_uno_en_cola_lo_saca_y_lo_borra(env, monkeypatch):
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)"), (ID_C, "Tres (2026)")):
        _esp_ready(env, id, name)
    block = _blocking_finalize(monkeypatch)
    service = _process_service(env)
    service.process_enqueue([ID_A, ID_B, ID_C], env.esp_id, None)
    await asyncio.to_thread(block.started.wait, 5)

    service.remove(ID_B, False)

    assert env.store.get_torrent(ID_B) is None
    assert ("remove", ID_B, False) in env.engine.calls
    assert ID_B not in service._stage
    assert [item.id for item in service._queue] == [ID_C]
    with pytest.raises(ServiceError, match="Se está procesando"):
        service.remove(ID_A, False)

    block.release.set()
    await service.drain_processing()
    assert len(block.seen) == 2


async def test_process_wait_deja_terminar_la_actual_y_vacia_la_cola(env, monkeypatch):
    names = ["Uno (2026)", "Dos (2026)", "Tres (2026)"]
    ids = [ID_A, ID_B, ID_C]
    for id, name in zip(ids, names):
        _esp_ready(env, id, name)
    block = _blocking_finalize(monkeypatch, fail=False)
    service = _process_service(env)
    service.process_enqueue(ids, env.esp_id, None)
    await asyncio.to_thread(block.started.wait, 5)

    waiting = asyncio.create_task(service.wait_processing())
    await asyncio.sleep(0)
    assert service._stage == {ID_A: "moving"}
    block.release.set()
    await waiting

    assert len(block.seen) == 1
    assert service._stage == {} and not service._queue and service._worker is None
    assert env.store.get_torrent(ID_A) is None
    assert env.store.get_torrent(ID_B) is not None
    assert env.store.get_torrent(ID_C) is not None
    assert ("resume", ID_B) in env.engine.calls
    assert ("resume", ID_C) in env.engine.calls


async def test_process_ya_en_cola_con_uno_en_curso(env, monkeypatch):
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)"), (ID_C, "Tres (2026)")):
        _esp_ready(env, id, name)
    block = _blocking_finalize(monkeypatch)
    service = _process_service(env)
    service.process_enqueue([ID_A, ID_B], env.esp_id, None)
    await asyncio.to_thread(block.started.wait, 5)

    # A va en curso y B está encolado de una llamada anterior.
    results = service.process_enqueue([ID_A, ID_B, ID_C], env.esp_id, None)

    assert [(r["ok"], r["message"]) for r in results] == [
        (False, "Ya está en la cola de procesado."),
        (False, "Ya está en la cola de procesado."),
        (True, ""),
    ]
    assert [item.id for item in service._queue] == [ID_B, ID_C]

    block.release.set()
    await service.drain_processing()


async def test_process_worker_sobrevive_si_falla_el_registro_del_fallo(env, monkeypatch):
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)")):
        _esp_ready(env, id, name)
    real_finalize = movie.finalize

    def finalize(content_path, video, sub, target, year, progress=None):
        if Path(content_path).name == "Uno (2026)":
            raise RuntimeError("boom")
        return real_finalize(content_path, video, sub, target, year, progress)

    monkeypatch.setattr("orxata.service.movie.finalize", finalize)
    real_update = env.store.update_torrent

    def update(id, **fields):
        if id == ID_A:
            raise RuntimeError("store roto")
        return real_update(id, **fields)

    monkeypatch.setattr(env.store, "update_torrent", update)
    service = _process_service(env)
    service.process_enqueue([ID_A, ID_B], env.esp_id, None)
    await service.drain_processing()

    assert os.path.isdir(_dest(env, "Dos (2026)"))
    assert env.store.get_torrent(ID_B) is None
    assert service._stage == {} and service._worker is None


async def test_process_enqueue_excepcion_inesperada_se_registra(env, caplog):
    _esp_ready(env, ID_A, "Peli (2026)")
    service = _process_service(env)

    def falla(id):
        raise RuntimeError("raro")

    env.engine.pause = falla
    results = service.process_enqueue([ID_A], env.esp_id, None)

    assert results == [{"id": ID_A, "ok": False, "message": "raro"}]
    assert "Fallo inesperado al encolar" in caplog.text


async def test_process_se_descarta_si_se_desmonta_antes_del_turno(env):
    name = "Peli (2026)"
    folder = _esp_ready(env, ID_A, name)
    service = _process_service(env)
    service.process_enqueue([ID_A], env.esp_id, None)
    service._last_fs = FsState(mount_ok=False, free_bytes=0)
    await service.drain_processing()

    assert service._stage == {}
    assert ID_A not in service._process_errors
    assert not _notices(env, "error", "No se pudo procesar")
    assert (folder / f"{name}.mp4").exists()


@pytest.mark.parametrize("stage", ["subs", "sync"])
async def test_process_wait_cancela_subs_y_sync(env, stage):
    for id, name in ((ID_A, "Uno (2026)"), (ID_B, "Dos (2026)")):
        _esp_ready(env, id, name)
    started = threading.Event()
    release = threading.Event()

    def block():
        started.set()
        release.wait(timeout=5)

    def blocked_run(cmd):
        block()
        return 1, b""

    def blocked_speech(video):
        block()
        return _VOICE_SIGNAL

    if stage == "subs":
        # El subtítulo local lo evita borrando Subs: obliga a pasar por `run`.
        shutil.rmtree(env.tmp_path / "Uno (2026)" / "Subs")
        service = _process_service(env, run=blocked_run)
    else:
        service = _process_service(env, speech=blocked_speech)
    service.process_enqueue([ID_A, ID_B], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)
    assert service._stage[ID_A] == stage

    # No espera a que termine el hilo bloqueado: vuelve enseguida.
    await asyncio.wait_for(service.wait_processing(), timeout=2)
    release.set()

    assert service._stage == {} and service._progress == {}
    assert not service._queue and service._worker is None
    assert service._process_errors == {}
    assert not _notices(env, "error", "No se pudo procesar")
    assert env.store.get_torrent(ID_A).user_paused is False
    assert env.store.get_torrent(ID_B) is not None
    assert not os.path.exists(_dest(env, "Uno (2026)"))


async def test_process_reencolar_borra_el_error(env, monkeypatch):
    name = "Peli (2026)"
    _esp_ready(env, ID_A, name)
    service = _process_service(env)
    service._process_errors[ID_A] = "fallo anterior"

    service.process_enqueue([ID_A], env.esp_id, None)

    assert service.views()[0]["process_error"] is None
    await service.drain_processing()
    assert os.path.isdir(_dest(env, name))


async def test_process_error_se_ve_y_resume_lo_borra(env):
    _add(env, ID_A, "Peli (2026)")
    _set_status(env, ID_A, name="Peli (2026)", finished=True, state="seeding")
    env.service._process_errors[ID_A] = "fallo"

    assert env.service.views()[0]["process_error"] == "fallo"
    env.service.resume(ID_A)

    assert env.service.views()[0]["process_error"] is None


def test_process_remove_borra_el_error(env):
    _add(env, ID_A, "Peli (2026)")
    _set_status(env, ID_A, name="Peli (2026)")
    env.service._process_errors[ID_A] = "fallo"

    env.service.remove(ID_A, False)

    assert ID_A not in env.service._process_errors


def test_tick_ignora_en_cola_y_en_proceso(env):
    dest = str(env.tmp_path / "dest")
    os.makedirs(dest)
    for id, stage in ((ID_A, "queued"), (ID_B, "sync")):
        _add(env, id, "uno", move_to=dest)
        _set_status(env, id, name="uno", state="seeding", finished=True)
        env.service._stage[id] = stage

    env.service.tick()

    assert not any(call[0] == "move" for call in env.engine.calls)


@pytest.mark.parametrize("stage, message", [
    ("queued", "Está en la cola de procesado"),
    ("subs", "Se está procesando"),
    ("sync", "Se está procesando"),
    ("moving", "Se está procesando"),
])
def test_resume_y_recheck_bloqueados_en_cola_y_en_proceso(env, stage, message):
    _add(env, ID_A)
    _set_status(env, ID_A)
    env.service._stage[ID_A] = stage

    with pytest.raises(ServiceError, match=message):
        env.service.resume(ID_A)
    with pytest.raises(ServiceError, match=message):
        env.service.recheck(ID_A)


def test_movie_en_la_vista(env):
    _add(env, ID_A, "Peli (1998) [1080p]")
    _set_status(env, ID_A, name="Peli (1998) [1080p]")
    _add(env, ID_B, "Peli.1998.mkv")
    _set_status(env, ID_B, name="Peli.1998.mkv")
    _add(env, ID_C, "Libro (2001)", kind="compartir", share_sub="Libros")
    _set_status(env, ID_C, name="Libro (2001)")

    views = {view["id"]: view for view in env.service.views()}

    assert views[ID_A]["movie"] == {
        "title": "Peli",
        "year": 1998,
        "folder": "Peli (1998) [1080p]",
        "series": False,
    }
    assert views[ID_B]["movie"] == {
        "title": "Peli",
        "year": 1998,
        "folder": "Peli.1998",
        "series": False,
    }
    assert views[ID_C]["movie"] is None
    for view in views.values():
        assert view["process_episodes"] is None
    for view in views.values():
        assert view["process_stage"] is None
        assert view["process_queue_pos"] is None
        assert view["process_error"] is None
        assert view["processing"] is False


def test_global_view_no_lleva_destinos(env):
    assert "process_destinations" not in env.service.global_view()


def test_list_destinations_no_lleva_password(env):
    env.store.update_destination(
        env.esp_id, "ESP", "local", env.esp_root, "usuario", "secreto"
    )

    item = next(
        dest for dest in env.service.list_destinations() if dest["id"] == env.esp_id
    )

    assert item["has_password"] is True
    assert "password" not in item
    assert "secreto" not in str(item)


async def test_add_update_remove_destinations(env):
    service = _process_service(env)
    root = env.tmp_path / "nueva"
    root.mkdir()

    created = await service.add_destination(
        {"label": "Nueva", "kind": "local", "path": str(root)}
    )
    assert created["label"] == "Nueva"
    assert created["path"] == str(root)
    assert created["username"] == ""
    assert created["has_password"] is False
    assert created["shown"] == str(root)
    assert service.list_destinations()[-1] == created

    updated = await service.update_destination(created["id"], {"label": "Otra"})
    assert updated["label"] == "Otra"
    assert updated["path"] == str(root)

    assert await service.remove_destination(created["id"]) == {"ok": True}
    with pytest.raises(NotFound):
        await service.update_destination(created["id"], {"label": "X"})
    with pytest.raises(NotFound):
        await service.remove_destination(created["id"])


async def test_add_destination_valida_y_comprueba_la_raiz(env):
    service = _process_service(env)

    with pytest.raises(ServiceError, match="La etiqueta no puede estar vacía"):
        await service.add_destination({"label": "", "kind": "local", "path": "/x"})
    with pytest.raises(ServiceError, match="No se encuentra"):
        await service.add_destination(
            {"label": "Fantasma", "kind": "local", "path": str(env.tmp_path / "no")}
        )
    with pytest.raises(ServiceError, match="Ya hay un destino llamado"):
        await service.add_destination(
            {"label": "esp", "kind": "local", "path": str(env.tmp_path)}
        )


async def test_update_destination_conserva_la_password(env):
    service = _process_service(env)
    root = env.tmp_path / "pelis" / "ESP"
    root.mkdir(parents=True, exist_ok=True)
    dest = await service.add_destination(
        {"label": "Nueva", "kind": "local", "path": str(root), "password": "uno"}
    )

    await service.update_destination(dest["id"], {"label": "Otra"})
    assert env.store.get_destination(dest["id"]).password == "uno"

    await service.update_destination(dest["id"], {"label": "Otra", "password": ""})
    assert env.store.get_destination(dest["id"]).password == ""


def test_handle_events_un_fallo_no_aborta(env):
    _add(env, "a" * 40, "uno")
    _add(env, "b" * 40, "dos")
    _set_status(env, "a" * 40, name="uno")
    _set_status(env, "b" * 40, name="dos")

    def falla(id, delete_files):
        raise RuntimeError("boom")

    env.service.remove = falla
    env.service.handle_events([
        Event("moved", "a" * 40, detail="/tmp/x"),
        Event("metadata", "b" * 40, detail="nuevo"),
    ])

    assert env.store.get_torrent("b" * 40).name == "nuevo"


def test_place_final_sub_conserva_orig_previo(tmp_path):
    """Una segunda preparación no pisa el .orig.srt que dejó la primera."""
    video = tmp_path / "Peli.mp4"
    video.write_bytes(b"v")
    (tmp_path / "Peli.orig.srt").write_bytes(b"ingles")
    (tmp_path / "Peli.srt").write_bytes(b"espanol viejo")
    temp = tmp_path / "Peli.es.srt"
    temp.write_bytes(b"espanol nuevo")
    final = _place_final_sub(str(video), str(temp), str(temp))
    assert (tmp_path / "Peli.srt").read_bytes() == b"espanol nuevo"
    assert (tmp_path / "Peli.orig.srt").read_bytes() == b"ingles"
    assert final == str(tmp_path / "Peli.srt")


def test_place_final_sub_deshace_si_falla(tmp_path):
    """Si no se puede colocar el subtítulo, el .srt previo vuelve a su sitio."""
    video = tmp_path / "Peli.mp4"
    video.write_bytes(b"v")
    (tmp_path / "Peli.srt").write_bytes(b"ingles")
    missing = tmp_path / "Subs" / "Spanish.srt"
    with pytest.raises(OSError):
        _place_final_sub(str(video), str(missing), str(tmp_path / "Peli.es.srt"))
    assert (tmp_path / "Peli.srt").read_bytes() == b"ingles"
    assert not (tmp_path / "Peli.orig.srt").exists()


# --- procesar serie (temporadas y series enteras) -------------------------


def _series_folder(env, name, episodes, subtitles=None):
    """Carpeta de descarga de una serie con sus vídeos y .srt locales."""
    folder = env.tmp_path / name
    for season, episode in episodes:
        code = f"S{season:02d}E{episode:02d}"
        video = folder / f"Serie - {code} - Titulo.mkv"
        video.parent.mkdir(parents=True, exist_ok=True)
        video.write_bytes(b"x" * 5000)
        if subtitles is None or (season, episode) in subtitles:
            sub = folder / "Subs" / code / "Spanish.srt"
            sub.parent.mkdir(parents=True, exist_ok=True)
            sub.write_bytes(_SRT_BYTES)
    return folder


def _series_dest(env, root_name="American Hostage", season=1):
    return Path(env.esp_root) / root_name / f"{root_name} S{season:02d}"


async def test_process_serie_temporada_completa(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    folder = _series_folder(env, name, [(1, 1), (1, 2), (1, 3)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())

    results = service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    dest = _series_dest(env)
    assert sorted(os.listdir(dest)) == sorted(
        [f"Serie - S01E0{number} - Titulo.mkv" for number in (1, 2, 3)]
        + [f"Serie - S01E0{number} - Titulo.srt" for number in (1, 2, 3)]
    )
    assert not folder.exists()
    assert env.store.get_torrent(ID_A) is None
    ok = _notices(env, "success", "Serie procesada")
    assert len(ok) == 1
    assert ok[0].message.startswith("American Hostage → ")
    assert ok[0].message.endswith(" · 3 episodios")


async def test_process_serie_vista_con_process_episodes(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1), (1, 2), (1, 3)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    started = threading.Event()
    release = threading.Event()

    def blocked_speech(video):
        if not started.is_set():
            started.set()
            release.wait(timeout=5)
        return _VOICE_SIGNAL

    service = _process_service(
        env, run=_no_embedded_run(), speech=blocked_speech
    )
    service.process_enqueue([ID_A], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)
    view = service.views()[0]

    assert view["process_stage"] == "sync"
    assert view["process_episodes"] == {"done": 0, "total": 3}

    release.set()
    await service.drain_processing()

    assert service._episodes == {}
    assert env.store.get_torrent(ID_A) is None


async def test_process_serie_sin_subtitulo_no_mueve_nada(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    folder = _series_folder(
        env, name, [(1, 1), (1, 2), (1, 3)], subtitles={(1, 1), (1, 3)}
    )
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())

    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert service._process_errors[ID_A] == (
        "Sin subtítulo español: S01E02. No se ha movido nada."
    )
    assert env.store.get_torrent(ID_A).user_paused is True
    assert folder.exists()
    assert not _series_dest(env).exists()
    assert _notices(env, "error", "No se pudo procesar")[0].torrent_id == ID_A
    assert service._episodes == {}
    view = next(v for v in service.views() if v["id"] == ID_A)
    assert view["process_episodes"] is None


async def test_process_serie_sin_sincronia_y_mover_igualmente(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1), (1, 2), (1, 3)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    def speech(video):
        if "S01E02" in video:
            raise subsync.SyncError("sin audio detectable")
        return _VOICE_SIGNAL

    service = _process_service(env, run=_no_embedded_run(), speech=speech)
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert service._process_errors[ID_A].startswith(
        "Subtítulos sin sincronía fiable: S01E02."
    )
    pending = service._unsynced[ID_A]
    assert pending.series is True
    assert len(pending.files) == 3
    assert not _series_dest(env).exists()

    results = service.process_force([ID_A])
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    dest = _series_dest(env)
    assert len(os.listdir(dest)) == 6
    assert env.store.get_torrent(ID_A) is None
    assert ID_A not in service._unsynced
    assert _notices(env, "success", "Serie procesada")[0].message.endswith(
        " · 3 episodios · sincronía revisada a mano"
    )


async def test_process_serie_segunda_temporada_se_anade(env):
    os.makedirs(env.esp_root, exist_ok=True)
    name1 = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name1, [(1, 1), (1, 2)])
    _finished_puntual(env, ID_A, name1, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    name2 = "American Hostage (2026) S02 (1080p WEB-DL)"
    _series_folder(env, name2, [(2, 1)])
    _finished_puntual(env, ID_B, name2, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())
    service.process_enqueue([ID_B], env.esp_id, None)
    await service.drain_processing()

    assert sorted(os.listdir(_series_dest(env, season=1))) == [
        "Serie - S01E01 - Titulo.mkv",
        "Serie - S01E01 - Titulo.srt",
        "Serie - S01E02 - Titulo.mkv",
        "Serie - S01E02 - Titulo.srt",
    ]
    assert sorted(os.listdir(_series_dest(env, season=2))) == [
        "Serie - S02E01 - Titulo.mkv",
        "Serie - S02E01 - Titulo.srt",
    ]
    assert service._process_errors == {}


async def test_process_enqueue_serie_sin_ano_en_el_nombre(env):
    name = "American Hostage S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())

    results = service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    dest = Path(env.esp_root) / "American Hostage" / "American Hostage S01"
    assert sorted(os.listdir(dest)) == [
        "Serie - S01E01 - Titulo.mkv",
        "Serie - S01E01 - Titulo.srt",
    ]


async def test_process_serie_ignora_el_ano_recibido(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())

    results = service.process_enqueue([ID_A], env.esp_id, {ID_A: 1999})
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    dest = _series_dest(env)
    assert sorted(os.listdir(dest)) == [
        "Serie - S01E01 - Titulo.mkv",
        "Serie - S01E01 - Titulo.srt",
    ]
    assert not (Path(env.esp_root) / "American Hostage (1999)").exists()
    assert not (Path(env.esp_root) / "American Hostage (2026)").exists()


async def test_process_parece_serie_sin_episodios_ni_ano_falla_limpio(env):
    name = "Season of the Witch 1080p"
    folder = env.tmp_path / name
    folder.mkdir()
    (folder / "Season of the Witch.mkv").write_bytes(b"x" * 5000)
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=_no_embedded_run())

    results = service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert results == [{"id": ID_A, "ok": True, "message": ""}]
    assert service._process_errors[ID_A] == (
        "Falta el año en el nombre: procésala sola y escríbelo."
    )
    assert env.store.get_torrent(ID_A).user_paused is True
    assert folder.exists()
    assert not (Path(env.esp_root) / "Season of the Witch").exists()


async def test_process_serie_orden_incrustado_local_descargado(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    folder = _series_folder(
        env, name, [(1, 1), (1, 2), (1, 3)], subtitles={(1, 2)}
    )
    local_payload = _srt_bytes(
        [(start, end, "Local") for start, end, _text in _VOICE_CUES]
    )
    (folder / "Subs" / "S01E02" / "Spanish.srt").write_bytes(local_payload)
    env.config = replace(env.config, subs_sources=("opensubtitles",))
    episode3 = (
        f"{subs.OPENSUBTITLES_URL}/search/episode-3/query-american%20hostage"
        "/season-1/sublanguageid-spa"
    )
    download_url = "https://dl.opensubtitles.org/en/download/file.gz"
    downloaded = _srt_bytes(
        [(start, end, "Descargado") for start, end, _text in _VOICE_CUES]
    )
    result = {
        "MovieName": '"American Hostage" Episodio tres',
        "SubFormat": "srt",
        "SubSumCD": "1",
        "SubForeignPartsOnly": "0",
        "SubHearingImpaired": "0",
        "SubDownloadsCnt": "10",
        "SeriesSeason": "1",
        "SeriesEpisode": "3",
        "SubDownloadLink": download_url,
    }
    fetch = FakeFetch(
        {
            episode3: json.dumps([result]).encode(),
            download_url: gzip.compress(downloaded),
        }
    )

    def run(cmd):
        if cmd[0] == "ffprobe":
            if "S01E01" in cmd[-1]:
                streams = {
                    "streams": [
                        {
                            "index": 0,
                            "codec_name": "subrip",
                            "tags": {"language": "spa"},
                            "disposition": {"forced": 0},
                        }
                    ]
                }
                return 0, json.dumps(streams).encode()
            return 0, b'{"streams": []}'
        Path(cmd[-1]).write_bytes(_SRT_BYTES)
        return 0, b""

    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, fetch=fetch, run=run)

    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    dest = _series_dest(env)
    assert (dest / "Serie - S01E01 - Titulo.srt").read_bytes() == _SRT_BYTES
    assert (dest / "Serie - S01E02 - Titulo.srt").read_bytes() == local_payload
    assert (dest / "Serie - S01E03 - Titulo.srt").read_bytes() == downloaded


async def test_process_serie_srt_del_video_incompleto_se_descarta_y_descarga(
    env, monkeypatch
):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    folder = _series_folder(env, name, [(1, 1)], subtitles=set())
    own = folder / "Serie - S01E01 - Titulo.srt"
    incomplete = _srt_bytes([(0.0, 10.0, "Incompleto")])
    own.write_bytes(incomplete)
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    env.config = replace(env.config, subs_sources=("opensubtitles",))
    episode_url = (
        f"{subs.OPENSUBTITLES_URL}/search/episode-1/query-american%20hostage"
        "/season-1/sublanguageid-spa"
    )
    download_url = "https://dl.opensubtitles.org/en/download/file.gz"
    result = {
        "MovieName": '"American Hostage" Episodio uno',
        "SubFormat": "srt",
        "SubSumCD": "1",
        "SubForeignPartsOnly": "0",
        "SubHearingImpaired": "0",
        "SubDownloadsCnt": "10",
        "SeriesSeason": "1",
        "SeriesEpisode": "1",
        "SubDownloadLink": download_url,
    }
    fetch = FakeFetch(
        {
            episode_url: json.dumps([result]).encode(),
            download_url: gzip.compress(_SRT_BYTES),
        }
    )
    monkeypatch.setattr(
        "orxata.service.subs.find_local_spanish", lambda *args: str(own)
    )

    service = _process_service(
        env, fetch=fetch, run=_duration_embedded_run(120.0)
    )
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    dest = _series_dest(env) / "Serie - S01E01 - Titulo.srt"
    assert dest.read_bytes() == _SRT_BYTES
    assert dest.read_bytes() != incomplete
    assert fetch.calls == [episode_url, download_url]


async def test_process_serie_sin_duracion_acepta_el_local(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    service = _process_service(env, run=lambda cmd: (1, b""))

    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    dest = _series_dest(env) / "Serie - S01E01 - Titulo.srt"
    assert dest.read_bytes() == _SRT_BYTES
    assert env.store.get_torrent(ID_A) is None


async def test_process_serie_sin_opensubtitles_no_descarga(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1)], subtitles=set())
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    fetch = FakeFetch({})
    service = _process_service(env, fetch=fetch, run=_no_embedded_run())

    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    assert service._process_errors[ID_A] == (
        "Sin subtítulo español: S01E01. No se ha movido nada."
    )
    assert fetch.calls == []


async def test_process_serie_motivo_de_red_en_el_error(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    _series_folder(env, name, [(1, 1)], subtitles=set())
    env.config = replace(env.config, subs_sources=("opensubtitles",))
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))

    async def fetch(url):
        raise OSError("sin red")

    service = _process_service(env, fetch=fetch, run=_no_embedded_run())
    service.process_enqueue([ID_A], env.esp_id, None)
    await service.drain_processing()

    message = service._process_errors[ID_A]
    assert message.startswith(
        "Sin subtítulo español: S01E01 (opensubtitles.org: "
    )
    assert "sin red" in message
    assert len(message) <= 300
    assert message.endswith(". No se ha movido nada.")


async def test_process_wait_cancela_serie_en_subs(env):
    name = "American Hostage (2026) S01 (1080p WEB-DL)"
    folder = _series_folder(env, name, [(1, 1), (1, 2)])
    os.makedirs(env.esp_root, exist_ok=True)
    _finished_puntual(env, ID_A, name, str(env.tmp_path))
    started = threading.Event()
    release = threading.Event()

    def blocked_run(cmd):
        started.set()
        release.wait(timeout=5)
        return 1, b""

    service = _process_service(env, run=blocked_run)
    service.process_enqueue([ID_A], env.esp_id, None)
    await asyncio.to_thread(started.wait, 5)

    assert service._stage[ID_A] == "subs"
    assert service.views()[0]["process_episodes"] == {"done": 0, "total": 2}

    await asyncio.wait_for(service.wait_processing(), timeout=2)
    release.set()

    assert service._stage == {} and service._episodes == {}
    assert not service._queue and service._worker is None
    assert service._process_errors == {}
    assert env.store.get_torrent(ID_A).user_paused is False
    assert folder.exists()
    assert not _series_dest(env).exists()


def test_movie_view_serie(env):
    _add(env, ID_A, "American Hostage (2026) S01 (1080p WEB-DL)")
    _set_status(env, ID_A, name="American Hostage (2026) S01 (1080p WEB-DL)")

    view = env.service.views()[0]

    assert view["movie"] == {
        "title": "American Hostage",
        "year": None,
        "folder": "American Hostage",
        "series": True,
    }
    assert view["process_episodes"] is None
