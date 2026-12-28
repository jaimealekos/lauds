"""Pruebas del módulo main."""

import asyncio
import os
import socket
import time

import aiohttp
import pytest
from aiohttp import web

from orxata import main as main_module
from orxata import web as web_module
from orxata.config import Config, ConfigError, Settings
from orxata.engine import Engine, EngineOptions
from orxata.main import http_fetch, http_post_json, run, serve
from orxata.service import ServiceError, TorrentService
from orxata.store import Store


def _free_port() -> int:
    """Puerto TCP libre en 127.0.0.1."""
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def _config(tmp_path, port: int) -> Config:
    return Config(
        web_host="127.0.0.1",
        web_port=port,
        state_dir=str(tmp_path / "state"),
        data_root=str(tmp_path / "data"),
        mount_point=str(tmp_path / "mnt"),
        browse_roots=(str(tmp_path),),
        trusted_networks=("127.0.0.0/8",),
    )


def _options(tmp_path) -> EngineOptions:
    return EngineOptions(
        listen_interfaces="127.0.0.1:0",
        connections_limit=10,
        resume_dir=str(tmp_path / "state" / "resume"),
        session_path=str(tmp_path / "state" / "session.dat"),
        enable_dht=False,
        enable_lsd=False,
    )


async def _wait_health(session: aiohttp.ClientSession, url: str, timeout: float = 5.0):
    """Reintenta GET /api/health hasta que el servidor responda."""
    deadline = time.monotonic() + timeout
    last: Exception | None = None
    while time.monotonic() < deadline:
        try:
            async with session.get(url) as response:
                return response.status, await response.json()
        except aiohttp.ClientError as exc:
            last = exc
            await asyncio.sleep(0.05)
    raise AssertionError(f"El servidor no respondió: {last}")


async def test_serve_salud_estado_y_apagado(tmp_path):
    port = _free_port()
    config = _config(tmp_path, port)
    stop = asyncio.Event()
    task = asyncio.create_task(serve(config, stop, _options(tmp_path)))
    base = f"http://127.0.0.1:{port}"
    try:
        async with aiohttp.ClientSession() as session:
            status, health = await _wait_health(session, base + "/api/health")
            assert status == 200
            assert health["ok"] is True

            async with session.get(base + "/api/state") as response:
                assert response.status == 200
                state = await response.json()
            assert state["torrents"] == []
    finally:
        started = time.monotonic()
        stop.set()
        await asyncio.wait_for(task, timeout=10)
        elapsed = time.monotonic() - started

    assert elapsed < 10
    assert os.path.exists(config.session_path)
    assert os.path.exists(config.db_path)


async def test_tarea_periodica_con_fallo_no_tumba_el_servicio(tmp_path, monkeypatch):
    monkeypatch.setattr(main_module, "TICK_EVERY_S", 0.05)
    calls = {"count": 0}
    original = TorrentService.tick

    def tick(self):
        calls["count"] += 1
        if calls["count"] > 1:
            raise RuntimeError("tick roto")
        return original(self)

    monkeypatch.setattr(TorrentService, "tick", tick)

    port = _free_port()
    config = _config(tmp_path, port)
    stop = asyncio.Event()
    task = asyncio.create_task(serve(config, stop, _options(tmp_path)))
    base = f"http://127.0.0.1:{port}"
    try:
        async with aiohttp.ClientSession() as session:
            await _wait_health(session, base + "/api/health")
            deadline = time.monotonic() + 3.0
            while calls["count"] < 3 and time.monotonic() < deadline:
                await asyncio.sleep(0.02)
            assert calls["count"] >= 3
            async with session.get(base + "/api/health") as response:
                assert response.status == 200
    finally:
        stop.set()
        await asyncio.wait_for(task, timeout=10)


async def test_arranque_sin_montaje_pausa_el_motor(tmp_path, monkeypatch):
    monkeypatch.setattr(main_module, "_mount_ok", lambda config: False)
    seen: dict = {}
    original_start = Engine.start

    def start(self, paused: bool = False):
        seen["paused"] = paused
        return original_start(self, paused)

    monkeypatch.setattr(Engine, "start", start)

    port = _free_port()
    config = _config(tmp_path, port)
    stop = asyncio.Event()
    task = asyncio.create_task(serve(config, stop, _options(tmp_path)))
    try:
        async with aiohttp.ClientSession() as session:
            await _wait_health(session, f"http://127.0.0.1:{port}/api/health")
        assert seen["paused"] is True
    finally:
        stop.set()
        await asyncio.wait_for(task, timeout=10)


async def test_apagado_cierra_la_web_antes_del_motor(tmp_path, monkeypatch):
    order: list[str] = []
    original_stop = Engine.stop

    def stop(self, timeout_s: float = 10.0):
        order.append("engine")
        return original_stop(self, timeout_s)

    monkeypatch.setattr(Engine, "stop", stop)

    original_cleanup = web.AppRunner.cleanup

    async def cleanup(self):
        order.append("web")
        return await original_cleanup(self)

    monkeypatch.setattr(web.AppRunner, "cleanup", cleanup)

    port = _free_port()
    config = _config(tmp_path, port)
    stop_event = asyncio.Event()
    task = asyncio.create_task(serve(config, stop_event, _options(tmp_path)))
    try:
        async with aiohttp.ClientSession() as session:
            await _wait_health(session, f"http://127.0.0.1:{port}/api/health")
    finally:
        stop_event.set()
        await asyncio.wait_for(task, timeout=10)
    assert order.index("web") < order.index("engine")


async def test_apagado_espera_el_procesado(tmp_path, monkeypatch):
    order: list[str] = []
    original_wait = TorrentService.wait_processing

    async def wait(self):
        order.append("processing")
        return await original_wait(self)

    monkeypatch.setattr(TorrentService, "wait_processing", wait)

    original_stop = Engine.stop

    def stop(self, timeout_s: float = 10.0):
        order.append("engine")
        return original_stop(self, timeout_s)

    monkeypatch.setattr(Engine, "stop", stop)

    port = _free_port()
    config = _config(tmp_path, port)
    stop_event = asyncio.Event()
    task = asyncio.create_task(serve(config, stop_event, _options(tmp_path)))
    try:
        async with aiohttp.ClientSession() as session:
            await _wait_health(session, f"http://127.0.0.1:{port}/api/health")
    finally:
        stop_event.set()
        await asyncio.wait_for(task, timeout=10)

    assert order.index("processing") < order.index("engine")


async def test_apagado_rapido_con_sse_abierto(tmp_path, monkeypatch):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    port = _free_port()
    config = _config(tmp_path, port)
    stop_event = asyncio.Event()
    task = asyncio.create_task(serve(config, stop_event, _options(tmp_path)))
    base = f"http://127.0.0.1:{port}"
    resp = None
    try:
        async with aiohttp.ClientSession() as session:
            await _wait_health(session, base + "/api/health")
            resp = await session.get(base + "/api/events")
            assert resp.status == 200
            while True:
                line = await asyncio.wait_for(resp.content.readline(), 2)
                assert line
                if line in (b"\n", b"\r\n"):
                    break
            started = time.monotonic()
            stop_event.set()
            await asyncio.wait_for(task, timeout=5)
            assert time.monotonic() - started < 5
    finally:
        if resp is not None and not resp.closed:
            resp.close()
        stop_event.set()
        if not task.done():
            task.cancel()
            await asyncio.gather(task, return_exceptions=True)


@pytest.fixture
async def local_server():
    """Servidor HTTP local que registra el User-Agent recibido."""
    seen: dict = {}
    port = _free_port()

    async def handler(request: web.Request) -> web.Response:
        seen["user_agent"] = request.headers.get("User-Agent")
        if request.path == "/ok":
            return web.Response(body=b"datos")
        if request.path == "/grande":
            return web.Response(body=b"x" * 100)
        if request.path == "/troceado":
            response = web.StreamResponse()
            await response.prepare(request)
            for _ in range(5):
                await response.write(b"y" * 1000)
                await asyncio.sleep(0.02)
            await response.write_eof()
            return response
        return web.Response(status=404, text="no existe")

    app = web.Application()
    app.router.add_get("/{name}", handler)
    runner = web.AppRunner(app)
    await runner.setup()
    site = web.TCPSite(runner, "127.0.0.1", port)
    await site.start()
    try:
        yield f"http://127.0.0.1:{port}", seen
    finally:
        await runner.cleanup()


async def test_http_fetch_ok_y_user_agent(local_server):
    base, seen = local_server
    data = await http_fetch(base + "/ok")
    assert data == b"datos"
    assert seen["user_agent"].startswith("orxata/")


async def test_http_fetch_lee_el_cuerpo_entero_por_trozos(local_server):
    """Un cuerpo que llega en varios trozos se devuelve completo."""
    base, _seen = local_server
    data = await http_fetch(base + "/troceado")
    assert data == b"y" * 5000


async def test_http_fetch_error_http(local_server):
    base, _seen = local_server
    with pytest.raises(RuntimeError) as exc:
        await http_fetch(base + "/no-existe")
    assert "404" in str(exc.value)


async def test_http_fetch_error_http_solo_muestra_el_host(local_server):
    base, _seen = local_server
    secreto = "clave-secretisima"
    with pytest.raises(RuntimeError) as exc:
        await http_fetch(base + f"/no-existe?passkey={secreto}")
    message = str(exc.value)
    assert "404" in message
    assert "127.0.0.1" in message
    assert secreto not in message
    assert "/no-existe" not in message


async def test_http_fetch_excede_el_maximo(local_server, monkeypatch):
    base, _seen = local_server
    monkeypatch.setattr(main_module, "MAX_FETCH_BYTES", 4)
    with pytest.raises(RuntimeError) as exc:
        await http_fetch(base + "/grande?key=SECRETO")
    message = str(exc.value)
    assert "127.0.0.1" in message
    assert "SECRETO" not in message
    assert "/grande" not in message


@pytest.fixture
async def local_post_server():
    """Servidor HTTP local que registra el cuerpo y las cabeceras del POST."""
    seen: dict = {}
    port = _free_port()

    async def handler(request: web.Request) -> web.Response:
        seen["user_agent"] = request.headers.get("User-Agent")
        if request.path == "/troceado":
            response = web.StreamResponse()
            await response.prepare(request)
            for _ in range(5):
                await response.write(b"z" * 1000)
                await asyncio.sleep(0.02)
            await response.write_eof()
            return response
        seen["content_type"] = request.headers.get("Content-Type")
        seen["x_test"] = request.headers.get("X-Test")
        seen["body"] = await request.json()
        if request.path == "/ok":
            return web.Response(body=b"respuesta")
        return web.Response(status=403, text="no")

    app = web.Application()
    app.router.add_post("/{name}", handler)
    runner = web.AppRunner(app)
    await runner.setup()
    site = web.TCPSite(runner, "127.0.0.1", port)
    await site.start()
    try:
        yield f"http://127.0.0.1:{port}", seen
    finally:
        await runner.cleanup()


async def test_http_post_json_envia_cuerpo_y_cabeceras(local_post_server):
    base, seen = local_post_server
    data = await http_post_json(
        base + "/ok",
        {"query": "q", "variables": {"id": "tt1"}},
        {"X-Test": "1"},
    )
    assert data == b"respuesta"
    assert seen["body"] == {"query": "q", "variables": {"id": "tt1"}}
    assert seen["content_type"] == "application/json"
    assert seen["user_agent"].startswith("orxata/")
    assert seen["x_test"] == "1"


async def test_http_post_json_lee_el_cuerpo_entero_por_trozos(local_post_server):
    """Un cuerpo de respuesta que llega en varios trozos se devuelve completo."""
    base, _seen = local_post_server
    data = await http_post_json(base + "/troceado", {}, {})
    assert data == b"z" * 5000


async def test_http_post_json_error_http_solo_muestra_el_host(local_post_server):
    base, _seen = local_post_server
    secreto = "clave-secretisima"
    with pytest.raises(RuntimeError) as exc:
        await http_post_json(base + f"/no-existe?passkey={secreto}", {}, {})
    message = str(exc.value)
    assert "403" in message
    assert "127.0.0.1" in message
    assert secreto not in message
    assert "/no-existe" not in message


class _FakeBlocklistService:
    def __init__(self, enabled: bool):
        self._settings = Settings(
            blocklist_enabled=enabled, blocklist_url="http://test/blocklist"
        )

    def settings(self) -> Settings:
        return self._settings


class _FakeEngineFilter:
    def __init__(self):
        self.ranges = None

    def set_ip_filter(self, ranges) -> None:
        self.ranges = ranges


async def test_refresh_blocklist_activa_aplica_y_guarda(tmp_path, monkeypatch):
    store = Store(str(tmp_path / "db.db"))
    engine = _FakeEngineFilter()

    async def fetch(url: str) -> bytes:
        assert url == "http://test/blocklist"
        return b"1.2.3.0/24\n5.6.7.8\n"

    monkeypatch.setattr(main_module, "http_fetch", fetch)
    refresh = main_module._make_refresh_blocklist(
        _FakeBlocklistService(True), engine, store
    )
    try:
        count = await refresh()
        assert count == 2
        assert len(engine.ranges) == 2
        info = store.kv_get(main_module.BLOCKLIST_KEY)
        assert info["ranges"] == 2
        assert isinstance(info["updated_at"], int)
    finally:
        store.close()


async def test_refresh_blocklist_desactivada_vacia_el_filtro(tmp_path):
    store = Store(str(tmp_path / "db.db"))
    engine = _FakeEngineFilter()
    refresh = main_module._make_refresh_blocklist(
        _FakeBlocklistService(False), engine, store
    )
    try:
        assert await refresh() == 0
        assert engine.ranges == []
        assert store.kv_get(main_module.BLOCKLIST_KEY) is None
    finally:
        store.close()


class _FakeAddService:
    def __init__(self, status: str = "added", message: str = ""):
        self.calls: dict = {}
        self._status = status
        self._message = message

    def register_parsed(self, parsed, source):
        self.calls["source"] = source
        self.calls["parsed"] = parsed
        return {"token": "tok"}

    def add_batch(self, items, kind, share_sub, move_to, paused):
        self.calls["batch"] = (items, kind, share_sub, move_to, paused)
        return [{"status": self._status, "message": self._message}]


async def test_add_from_rss_registra_y_anade():
    service = _FakeAddService()
    add = main_module._add_from_rss(service)
    magnet = "magnet:?xt=urn:btih:" + "a" * 40
    await add(magnet, {"kind": "puntual", "share_sub": None, "move_to": None})

    assert service.calls["source"] == "url"
    assert service.calls["parsed"].source == "magnet"
    assert service.calls["batch"] == (
        [{"token": "tok", "priorities": None}],
        "puntual",
        None,
        None,
        False,
    )


async def test_add_from_rss_error_lanza_service_error():
    service = _FakeAddService(status="error", message="no vale")
    add = main_module._add_from_rss(service)
    magnet = "magnet:?xt=urn:btih:" + "b" * 40
    with pytest.raises(ServiceError) as exc:
        await add(magnet, {"kind": "puntual"})
    assert "no vale" in str(exc.value)


def test_run_con_config_error_sale_dos(monkeypatch, capsys):
    def boom():
        raise ConfigError("falta la clave web_port")

    monkeypatch.setattr(main_module, "load_config", boom)
    with pytest.raises(SystemExit) as exc:
        run()
    assert exc.value.code == 2
    assert "falta la clave web_port" in capsys.readouterr().err


def test_rss_tick_es_sesenta_segundos():
    assert main_module.RSS_TICK_S == 60.0
