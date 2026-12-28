"""Pruebas del módulo engine."""

import json
import os
import time
from types import SimpleNamespace

import libtorrent as lt
import pytest

from orxata.engine import (
    AddRequest,
    DuplicateTorrent,
    Engine,
    EngineError,
    EngineOptions,
    Event,
    RESUME_EXT,
    _peer_to_dict,
)


def _options(tmp_path, **overrides):
    data = {
        "listen_interfaces": "127.0.0.1:0",
        "connections_limit": 20,
        "resume_dir": str(tmp_path / "resume"),
        "session_path": str(tmp_path / "session.bin"),
        "enable_dht": False,
        "enable_lsd": False,
    }
    data.update(overrides)
    return EngineOptions(**data)


def _torrent(base, files, v1_only=True):
    """Crea los ficheros en `base/contenido` y devuelve el .torrent en bytes."""
    content = base / "contenido"
    content.mkdir(parents=True, exist_ok=True)
    for name, payload in files.items():
        (content / name).write_bytes(payload)
    storage = lt.file_storage()
    lt.add_files(storage, str(content))
    if v1_only:
        creator = lt.create_torrent(storage, 0, lt.create_torrent.v1_only)
    else:
        creator = lt.create_torrent(storage)
    lt.set_piece_hashes(creator, str(base))
    return lt.bencode(creator.generate())


def _wait(engine, predicate, timeout=10.0):
    """Hace poll() hasta que se cumpla `predicate` o se agote el tiempo."""
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        engine.poll()
        if predicate():
            return True
        time.sleep(0.05)
    return False


def _wait_event(engine, kind, timeout=10.0):
    """Hace poll() hasta ver un evento de tipo `kind` y devuelve los eventos."""
    deadline = time.monotonic() + timeout
    events = []
    while time.monotonic() < deadline:
        events.extend(engine.poll())
        if any(event.kind == kind for event in events):
            return events
        time.sleep(0.05)
    return events


@pytest.fixture
def engine(tmp_path):
    eng = Engine(_options(tmp_path))
    eng.start()
    eng.apply_limits(0, 0, 3, False)
    yield eng
    eng.stop()


def test_start_vacio_y_puerto(tmp_path):
    eng = Engine(_options(tmp_path))
    try:
        assert eng.start() == 0
        assert eng.ids() == []
        eng.apply_limits(0, 0, 3, False)
        assert _wait(eng, lambda: eng.net_status().listen_port > 0)
        assert eng.net_status().listening is True
        assert eng.net_status().upnp == "off"
    finally:
        eng.stop()


def test_alta_contenido_existente_seeding(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
        status = eng.statuses()[tid]
        assert status.finished is True
        assert status.progress == 1.0
        assert status.has_metadata is True
    finally:
        eng.stop()


def test_alta_duplicada(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        with pytest.raises(DuplicateTorrent) as exc:
            eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert exc.value.id == tid
    finally:
        eng.stop()


def test_alta_pausada_y_resume(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent, paused=True))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "paused")
        eng.resume(tid)
        assert _wait(eng, lambda: eng.statuses()[tid].state != "paused")
    finally:
        eng.stop()


def test_alta_magnet_sin_metadata(tmp_path):
    magnet = "magnet:?xt=urn:btih:" + os.urandom(20).hex()
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), magnet=magnet))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "metadata")
        assert eng.statuses()[tid].has_metadata is False
    finally:
        eng.stop()


def test_add_trackers_solo_nuevos(engine, tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    tid = engine.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    assert engine.add_trackers(tid, ["http://a.example/announce", "http://a.example/announce"]) == 1
    assert engine.add_trackers(tid, ["http://a.example/announce"]) == 0


def test_move(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
        dest = tmp_path / "destino"
        dest.mkdir()
        eng.move(tid, str(dest))
        events = _wait_event(eng, "moved")
        assert any(event.kind == "moved" for event in events)
        assert (dest / "contenido" / "a.txt").exists()
    finally:
        eng.stop()


def test_remove_borra_ficheros_y_resume(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
        resume_path = tmp_path / "resume" / (tid + RESUME_EXT)
        assert _wait(eng, lambda: resume_path.exists())
        eng.remove(tid, True)
        assert eng._deleting[tid] == "contenido"
        events = _wait_event(eng, "removed")
        assert any(event.kind == "removed" for event in events)
        assert not (tmp_path / "contenido").exists()
        assert not resume_path.exists()
        assert not eng.has(tid)
    finally:
        eng.stop()


class _InfoHashes:
    def __init__(self, v1):
        self.v1 = v1

    def has_v1(self):
        return True


def _alert(name, tid, message=None):
    alert = type(name, (), {})()
    alert.info_hashes = _InfoHashes(tid)
    if message is not None:
        alert.message = lambda: message
    return alert


def test_alerta_delete_failed_usa_el_nombre_guardado(tmp_path):
    eng = Engine(_options(tmp_path))
    tid = "a" * 40
    eng._deleting[tid] = "Peli"
    events = []

    eng._handle_alert(
        _alert("torrent_delete_failed_alert", tid, "sin permiso"), events
    )

    assert events == [Event("delete_failed", tid, "Peli: sin permiso")]
    assert tid not in eng._deleting


def test_alerta_torrent_deleted_limpia_la_cola_de_borrado(tmp_path):
    eng = Engine(_options(tmp_path))
    tid = "a" * 40
    eng._deleting[tid] = "Peli"
    events = []

    eng._handle_alert(_alert("torrent_deleted_alert", tid), events)

    assert events == []
    assert tid not in eng._deleting


def test_persistencia_resume(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000, "b.txt": b"y" * 6000})
    opts = _options(tmp_path)
    eng = Engine(opts)
    eng.start()
    tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
    # Cambios sin más poll(): solo stop() puede persistirlos.
    eng.pause(tid)
    eng.set_file_priorities(tid, [0, 4])
    time.sleep(0.3)
    eng.stop()

    eng2 = Engine(opts)
    try:
        assert eng2.start() == 1
        assert tid in eng2.ids()
        status = eng2.statuses()[tid]
        assert status.paused is True
        assert status.state == "paused"
        assert [file["priority"] for file in eng2.details(tid)["files"]] == [0, 4]
    finally:
        eng2.stop()


def test_stop_con_varios_y_magnet(tmp_path):
    base_a = tmp_path / "a"
    base_b = tmp_path / "b"
    torrent_a = _torrent(base_a, {"a.txt": b"x" * 5000})
    torrent_b = _torrent(base_b, {"b.txt": b"y" * 6000})
    opts = _options(tmp_path)
    eng = Engine(opts)
    eng.start()
    id_a = eng.add(AddRequest(save_path=str(base_a), torrent_data=torrent_a))
    id_b = eng.add(AddRequest(save_path=str(base_b), torrent_data=torrent_b))
    assert _wait(
        eng,
        lambda: eng.statuses()[id_a].state == "seeding"
        and eng.statuses()[id_b].state == "seeding",
    )
    # Cambios sin poll(): stop() debe esperar a los dos ids con metadatos.
    eng.pause(id_a)
    eng.pause(id_b)
    # El magnet se añade justo antes: su alerta de resume no debe colarse en pending.
    magnet = "magnet:?xt=urn:btih:" + os.urandom(20).hex()
    id_magnet = eng.add(AddRequest(save_path=str(tmp_path), magnet=magnet))
    eng.stop()

    eng2 = Engine(opts)
    try:
        assert eng2.start() == 3
        assert {id_a, id_b, id_magnet} == set(eng2.ids())
        assert eng2.statuses()[id_a].state == "paused"
        assert eng2.statuses()[id_b].state == "paused"
    finally:
        eng2.stop()


def test_poll_tras_remove_no_lanza(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        time.sleep(0.3)  # acumula alertas sin procesarlas
        eng.remove(tid, False)
        eng.poll()  # no debe lanzar por handles ya destruidos
        assert not eng.has(tid)
    finally:
        eng.stop()


def test_resume_corrupto(tmp_path):
    resume_dir = tmp_path / "resume"
    resume_dir.mkdir()
    bad = resume_dir / "malo.fastresume"
    bad.write_bytes(b"esto no es resume data")
    eng = Engine(_options(tmp_path))
    try:
        assert eng.start() == 0
        assert not bad.exists()
        assert (resume_dir / "malo.fastresume.corrupt").exists()
    finally:
        eng.stop()


def test_details_y_prioridades(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000, "b.txt": b"y" * 6000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].has_metadata)
        files = eng.details(tid)["files"]
        assert len(files) == 2
        assert all(file["priority"] == 4 for file in files)
        eng.set_file_priorities(tid, [0, 4])
        assert _wait(
            eng,
            lambda: [file["priority"] for file in eng.details(tid)["files"]] == [0, 4],
        )
    finally:
        eng.stop()


def test_details_y_prioridades_con_pads(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000, "b.txt": b"y" * 6000}, v1_only=False)
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].has_metadata)
        assert len(eng.details(tid)["files"]) == 2
        eng.set_file_priorities(tid, [0, 4])
        assert _wait(
            eng,
            lambda: [file["priority"] for file in eng.details(tid)["files"]] == [0, 4],
        )
    finally:
        eng.stop()


def test_set_file_priorities_longitud_incorrecta(engine, tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000, "b.txt": b"y" * 6000})
    tid = engine.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    with pytest.raises(EngineError):
        engine.set_file_priorities(tid, [4])


def test_start_paused_carga_en_pausa(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    opts = _options(tmp_path)
    eng = Engine(opts)
    eng.start()
    tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
    eng.stop()

    eng2 = Engine(opts)
    try:
        assert eng2.start(paused=True) == 1
        assert eng2.statuses()[tid].paused is True
        assert eng2.statuses()[tid].state == "paused"
    finally:
        eng2.stop()


def test_start_borra_temporales_huerfanos(tmp_path):
    resume_dir = tmp_path / "resume"
    resume_dir.mkdir()
    old_resume = resume_dir / ".orxata-resume"
    old_resume.write_bytes(b"x")
    old_session = tmp_path / ".orxata-session"
    old_session.write_bytes(b"y")
    eng = Engine(_options(tmp_path))
    try:
        eng.start()
        assert not old_resume.exists()
        assert not old_session.exists()
    finally:
        eng.stop()


def test_alta_datos_invalidos(engine):
    with pytest.raises(EngineError):
        engine.add(AddRequest(save_path="/tmp", torrent_data=b"basura"))
    with pytest.raises(EngineError):
        engine.add(AddRequest(save_path="/tmp"))


def test_operacion_id_inexistente(engine):
    with pytest.raises(EngineError):
        engine.pause("nada")
    with pytest.raises(EngineError):
        engine.resume("nada")
    with pytest.raises(EngineError):
        engine.recheck("nada")
    with pytest.raises(EngineError):
        engine.reannounce("nada")
    with pytest.raises(EngineError):
        engine.remove("nada", False)
    with pytest.raises(EngineError):
        engine.move("nada", "/tmp")
    with pytest.raises(EngineError):
        engine.set_file_priorities("nada", [4])
    with pytest.raises(EngineError):
        engine.details("nada")
    with pytest.raises(EngineError):
        engine.add_trackers("nada", ["http://a.example/announce"])


def test_session_totals(tmp_path):
    eng = Engine(_options(tmp_path))
    try:
        eng.start()
        assert eng.session_totals() == (0, 0)
        _wait(eng, lambda: eng.net_status().listen_port > 0)
        assert eng.session_totals() == (0, 0)
    finally:
        eng.stop()


def test_net_status(tmp_path):
    eng = Engine(_options(tmp_path))
    try:
        eng.start()
        eng.apply_limits(0, 0, 3, False)
        assert _wait(eng, lambda: eng.net_status().listen_port > 0)
        status = eng.net_status()
        assert status.listening is True
        assert status.listen_port > 0
        assert isinstance(status.incoming, bool)
        assert isinstance(status.dht_nodes, int)
        assert status.upnp == "off"
    finally:
        eng.stop()


def test_apply_limits_upnp(tmp_path):
    eng = Engine(_options(tmp_path))
    try:
        eng.start()
        eng.apply_limits(100, 50, 5, True)
        assert eng.net_status().upnp == "pending"
        eng.apply_limits(100, 50, 5, False)
        assert eng.net_status().upnp == "off"
        eng.apply_limits(100, 50, 5, True)
        assert eng.net_status().upnp == "pending"
        eng._upnp = "ok"
        eng.apply_limits(100, 50, 5, True)
        assert eng.net_status().upnp == "ok"
    finally:
        eng.stop()


def test_set_ip_filter(tmp_path):
    eng = Engine(_options(tmp_path))
    try:
        eng.start()
        eng.set_ip_filter([])
        eng.set_ip_filter([("1.2.3.4", "1.2.3.9")])
        with pytest.raises(EngineError):
            eng.set_ip_filter([("999.1.1.1", "999.1.1.2")])
    finally:
        eng.stop()


def test_pause_y_resume(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
        eng.pause(tid)
        assert _wait(eng, lambda: eng.statuses()[tid].state == "paused")
        assert eng.statuses()[tid].paused is True
        eng.resume(tid)
        assert _wait(eng, lambda: eng.statuses()[tid].state != "paused")
    finally:
        eng.stop()


def test_remove_sin_borrar_ficheros(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        assert _wait(eng, lambda: eng.statuses()[tid].state == "seeding")
        eng.remove(tid, False)
        _wait_event(eng, "removed")
        assert (tmp_path / "contenido" / "a.txt").exists()
        assert not eng.has(tid)
    finally:
        eng.stop()


def test_details_peers_y_trackers(engine, tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    tid = engine.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    engine.add_trackers(tid, ["http://a.example/announce"])
    details = engine.details(tid)
    assert details["peers"] == []
    assert len(details["trackers"]) == 1
    assert details["trackers"][0]["url"] == "http://a.example/announce"
    assert details["trackers"][0]["status"] in ("working", "updating", "error", "idle")


def test_recheck_y_reannounce(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    eng = Engine(_options(tmp_path))
    eng.start()
    try:
        tid = eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
        eng.recheck(tid)
        eng.reannounce(tid)
        assert _wait(
            eng,
            lambda: eng.statuses()[tid].state
            in ("checking", "seeding", "downloading", "paused"),
        )
    finally:
        eng.stop()


def test_estado_sesion_guardado_y_carga(tmp_path):
    torrent = _torrent(tmp_path, {"a.txt": b"x" * 5000})
    opts = _options(tmp_path)
    eng = Engine(opts)
    eng.start()
    eng.add(AddRequest(save_path=str(tmp_path), torrent_data=torrent))
    eng.stop()
    assert (tmp_path / "session.bin").exists()

    eng2 = Engine(opts)
    try:
        assert eng2.start() == 1
    finally:
        eng2.stop()


def test_estado_sesion_corrupto(tmp_path):
    (tmp_path / "session.bin").write_bytes(b"esto no es un estado")
    eng = Engine(_options(tmp_path))
    try:
        assert eng.start() == 0
        assert _wait(eng, lambda: eng.net_status().listen_port > 0)
    finally:
        eng.stop()


def test_llamadas_sin_sesion(tmp_path):
    magnet = "magnet:?xt=urn:btih:" + os.urandom(20).hex()
    eng = Engine(_options(tmp_path))
    with pytest.raises(EngineError):
        eng.add(AddRequest(save_path=str(tmp_path), magnet=magnet))
    with pytest.raises(EngineError):
        eng.apply_limits(0, 0, 3, False)
    with pytest.raises(EngineError):
        eng.set_ip_filter([])
    eng.start()
    eng.stop()
    with pytest.raises(EngineError):
        eng.add(AddRequest(save_path=str(tmp_path), magnet=magnet))
    assert eng.ids() == []
    assert eng.statuses() == {}


def test_peer_to_dict_serializa_json():
    peer = SimpleNamespace(
        client=b"qB\xff",
        ip=("1.2.3.4", 6881),
        down_speed=10,
        up_speed=20,
        progress=0.5,
        flags=0,
    )
    result = _peer_to_dict(peer)
    assert result["ip"] == "1.2.3.4"
    assert result["client"] == "qB\ufffd"
    assert result["down_rate"] == 10
    assert result["up_rate"] == 20
    assert result["progress"] == 0.5
    json.dumps(result)


def test_peer_to_dict_ipv6_y_cliente_str():
    peer = SimpleNamespace(
        client="qBittorrent 4.6",
        ip=("2001:db8::1", 51413),
        down_speed=0,
        up_speed=0,
        progress=1.0,
        flags=0,
    )
    result = _peer_to_dict(peer)
    assert result["ip"] == "2001:db8::1"
    assert result["client"] == "qBittorrent 4.6"
    json.dumps(result)
