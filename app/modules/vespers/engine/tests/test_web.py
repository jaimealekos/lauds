"""Pruebas del módulo web."""

import asyncio
import json
from types import SimpleNamespace

import pytest
from aiohttp import FormData

from orxata import web as web_module
from orxata.auth import Auth
from orxata.config import Config, Settings
from orxata.inspect import InspectError
from orxata.notify import Notifier
from orxata.paths import PathError, Paths
from orxata.rss import RssError
from orxata.search import JobNotFound, SearchError
from orxata.service import NotFound, ServiceError
from orxata.store import Store
from orxata.web import COOKIE, AppContext, create_app


class FakeService:
    """Servicio en memoria con los métodos que usan las rutas de web."""

    def __init__(self):
        self.calls = []
        self.views_result = []
        self.global_result = {"down_rate": 0, "up_rate": 0}
        self.add_exc = None
        self.settings_exc = None
        self.settings_result = Settings()
        self.destination_exc = None

    def views(self):
        return list(self.views_result)

    def global_view(self):
        return dict(self.global_result)

    def details(self, id):
        self.calls.append(("details", id))
        return {"torrent": {"id": id}, "files": [], "peers": [], "trackers": []}

    def pause(self, id):
        self.calls.append(("pause", id))

    def resume(self, id):
        self.calls.append(("resume", id))

    def recheck(self, id):
        self.calls.append(("recheck", id))

    def reannounce(self, id):
        self.calls.append(("reannounce", id))

    def process_enqueue(self, ids, destination, years):
        self.calls.append(("process_enqueue", ids, destination, years))
        return [{"id": id, "ok": True, "message": ""} for id in ids]

    def process_force(self, ids):
        self.calls.append(("process_force", ids))
        return [{"id": id, "ok": True, "message": ""} for id in ids]

    def list_destinations(self):
        self.calls.append(("list_destinations",))
        return [
            {
                "id": 1,
                "label": "Pelis",
                "kind": "local",
                "path": "/mnt/pelis",
                "username": "",
                "has_password": False,
                "shown": "/mnt/pelis",
            }
        ]

    async def add_destination(self, body):
        self.calls.append(("add_destination", body))
        if self.destination_exc is not None:
            raise self.destination_exc
        return {
            "id": 2,
            "label": body["label"],
            "kind": body["kind"],
            "path": body["path"],
            "username": body.get("username", ""),
            "has_password": bool(body.get("password")),
            "shown": body["path"],
        }

    async def update_destination(self, id, body):
        self.calls.append(("update_destination", id, body))
        if self.destination_exc is not None:
            raise self.destination_exc
        return {
            "id": id,
            "label": body.get("label", "Pelis"),
            "kind": body.get("kind", "local"),
            "path": body.get("path", "/mnt/pelis"),
            "username": body.get("username", ""),
            "has_password": bool(body.get("password")),
            "shown": body.get("path", "/mnt/pelis"),
        }

    async def remove_destination(self, id):
        self.calls.append(("remove_destination", id))
        if self.destination_exc is not None:
            raise self.destination_exc
        return {"ok": True}

    def remove(self, id, delete_files):
        self.calls.append(("remove", id, delete_files))

    def set_file_priorities(self, id, priorities):
        self.calls.append(("set_file_priorities", id, priorities))

    def bulk(self, ids, action):
        self.calls.append(("bulk", ids, action))
        return [{"id": id, "ok": True, "message": ""} for id in ids]

    def inspect_files(self, files):
        self.calls.append(("inspect_files", [name for name, _ in files]))
        return (
            [{"token": f"f{index}", "source": "file"} for index in range(len(files))],
            [],
        )

    def inspect_magnets(self, text):
        self.calls.append(("inspect_magnets", text))
        lines = [line for line in text.splitlines() if line.strip()]
        return (
            [{"token": f"m{index}", "source": "magnet"} for index in range(len(lines))],
            [],
        )

    def add_batch(self, items, kind, share_sub, move_to, paused):
        self.calls.append(("add_batch", items, kind, share_sub, move_to, paused))
        if self.add_exc is not None:
            raise self.add_exc
        return [{"status": "added"} for _ in items]

    def add_direct(self, files, magnets, kind, share_sub, move_to):
        self.calls.append(("add_direct", files, magnets, kind, share_sub, move_to))
        return [{"status": "added"}]

    def get_pending(self, token):
        self.calls.append(("get_pending", token))
        return {"token": token, "id": "a" * 40, "name": "t", "size": 1, "files": []}

    def share_subs(self):
        return [{"name": "Libros", "path": "/x", "windows_path": None, "count": 1}]

    def create_share_sub(self, name):
        return {"name": name, "path": f"/x/{name}", "windows_path": None, "count": 0}

    def places(self):
        return {"favorites": [], "recent": []}

    def set_favorite(self, path, favorite):
        self.calls.append(("set_favorite", path, favorite))
        return {"favorites": [path] if favorite else [], "recent": []}

    def settings(self):
        return self.settings_result

    def update_settings(self, body):
        self.calls.append(("update_settings", body))
        if self.settings_exc is not None:
            raise self.settings_exc
        return self.settings_result


async def _refresh_blocklist():
    return 7


@pytest.fixture
def make_context(tmp_path):
    stores = []

    def _make(*, trusted=("127.0.0.0/8",), password=None):
        config = Config(
            data_root=str(tmp_path / "data"),
            state_dir=str(tmp_path / "state"),
            mount_point=str(tmp_path / "mnt"),
            browse_roots=(str(tmp_path),),
            trusted_networks=trusted,
        )
        store = Store(str(tmp_path / f"db-{len(stores)}.db"))
        stores.append(store)
        auth = Auth(store, trusted)
        if password is not None:
            auth.set_password(password)
        service = FakeService()
        ctx = AppContext(
            config=config,
            store=store,
            auth=auth,
            service=service,
            stats=SimpleNamespace(),
            notifier=Notifier(),
            paths=Paths(config),
            net_status=lambda: {"listen_port": 6881, "listening": True},
            refresh_blocklist=_refresh_blocklist,
        )
        return ctx

    yield _make
    for store in stores:
        store.close()


async def _next_event(resp):
    """Lee un bloque SSE completo (o un comentario ping)."""
    event = None
    data = None
    while True:
        raw = await resp.content.readline()
        if not raw:
            return event, data
        line = raw.decode("utf-8").rstrip("\r\n")
        if line.startswith(":"):
            return "ping", None
        if line == "":
            if event is not None:
                return event, data
            continue
        if line.startswith("event:"):
            event = line.split(":", 1)[1].strip()
        elif line.startswith("data:"):
            data = line.split(":", 1)[1].strip()


def _spy_unsubscribe(monkeypatch, notifier):
    """Registra las bajas de suscripción sin tocar atributos privados."""
    calls = []
    original = notifier.unsubscribe

    def spy(queue):
        calls.append(queue)
        original(queue)

    monkeypatch.setattr(notifier, "unsubscribe", spy)
    return calls


# --- autenticación --------------------------------------------------------

async def test_health_publico_y_state_protegido(aiohttp_client, make_context):
    ctx = make_context(trusted=())
    client = await aiohttp_client(create_app(ctx))

    health = await client.get("/api/health")
    assert health.status == 200
    assert (await health.json())["ok"] is True

    state = await client.get("/api/state")
    assert state.status == 401
    assert (await state.json())["error"]


async def test_token_correcto_e_incorrecto(aiohttp_client, make_context):
    ctx = make_context(trusted=())
    client = await aiohttp_client(create_app(ctx))
    token = ctx.auth.api_token()

    ok = await client.get("/api/state", headers={"X-Orxata-Token": token})
    assert ok.status == 200

    bad = await client.get("/api/state", headers={"X-Orxata-Token": "no-vale"})
    assert bad.status == 401


async def test_login_cookie_y_csrf(aiohttp_client, make_context):
    ctx = make_context(trusted=(), password="larga123")
    client = await aiohttp_client(create_app(ctx))

    login = await client.post("/api/login", json={"password": "larga123"})
    assert login.status == 200
    assert COOKIE in login.cookies

    state = await client.get("/api/state")
    assert state.status == 200

    blind = await client.post("/api/torrents/x/pause")
    assert blind.status == 403

    allowed = await client.post(
        "/api/torrents/x/pause", headers={"X-Orxata-Request": "1"}
    )
    assert allowed.status == 200
    assert ("pause", "x") in ctx.service.calls


async def test_seis_logins_fallidos(aiohttp_client, make_context):
    ctx = make_context(trusted=(), password="larga123")
    client = await aiohttp_client(create_app(ctx))

    for _ in range(5):
        wrong = await client.post("/api/login", json={"password": "mala"})
        assert wrong.status == 401

    blocked = await client.post("/api/login", json={"password": "mala"})
    assert blocked.status == 429
    assert "Demasiados intentos" in (await blocked.json())["error"]


async def test_login_sin_password(aiohttp_client, make_context):
    ctx = make_context(trusted=())
    client = await aiohttp_client(create_app(ctx))

    response = await client.post("/api/login", json={"password": "x"})
    assert response.status == 409
    assert "orxata passwd" in (await response.json())["error"]


async def test_logout_en_red_de_confianza_pide_contrasena(aiohttp_client, make_context):
    ctx = make_context(password="larga123")
    client = await aiohttp_client(create_app(ctx))
    assert (await client.get("/api/state")).status == 200

    out = await client.post("/api/logout", headers={"X-Orxata-Request": "1"})
    assert out.status == 200
    assert web_module.OUT_COOKIE in out.cookies

    assert (await client.get("/api/state")).status == 401
    data = await (await client.get("/api/session")).json()
    assert data == {"authenticated": False, "trusted": False, "password_set": True}

    login = await client.post("/api/login", json={"password": "larga123"})
    assert login.status == 200
    assert login.cookies[web_module.OUT_COOKIE].value == ""
    data = await (await client.get("/api/session")).json()
    assert data["authenticated"] and data["trusted"]


async def test_logout_sin_contrasena_no_deja_fuera(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    out = await client.post("/api/logout", headers={"X-Orxata-Request": "1"})
    assert out.status == 200
    assert web_module.OUT_COOKIE not in out.cookies
    assert (await client.get("/api/state")).status == 200


async def test_session_indica_estado(aiohttp_client, make_context):
    ctx = make_context(trusted=())
    client = await aiohttp_client(create_app(ctx))

    data = await (await client.get("/api/session")).json()
    assert data == {"authenticated": False, "trusted": False, "password_set": False}


async def test_origin_ajeno_en_ip_de_confianza(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(
        "/api/torrents/x/pause", headers={"Origin": "http://evil.example"}
    )
    assert response.status == 403
    assert "error" in await response.json()


async def test_token_exento_de_origin(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(
        "/api/torrents/x/pause",
        headers={
            "X-Orxata-Token": ctx.auth.api_token(),
            "Origin": "chrome-extension://abc",
        },
    )
    assert response.status == 200
    assert ("pause", "x") in ctx.service.calls


async def test_cuerpo_no_json_es_415(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(
        "/api/add", data="hola", headers={"Content-Type": "text/plain"}
    )
    assert response.status == 415
    assert "error" in await response.json()


async def test_inspect_sin_multipart(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(
        "/api/inspect", data="hola", headers={"Content-Type": "text/plain"}
    )
    assert response.status == 400
    assert "multipart" in (await response.json())["error"]


@pytest.mark.parametrize(
    "path,payload",
    [
        ("/api/torrents/bulk", {"ids": [1], "action": "pause"}),
        ("/api/torrents/bulk", {"ids": ["a"], "action": 5}),
        ("/api/torrents/x/files", {"priorities": [1, "dos"]}),
        ("/api/dirs/mkdir", {"parent": 1, "name": "x"}),
        ("/api/dirs/favorites", {"path": "/x", "favorite": "false"}),
        (
            "/api/add",
            {"items": [{"token": "t"}], "kind": "puntual", "paused": "false"},
        ),
    ],
)
async def test_tipos_invalidos(aiohttp_client, make_context, path, payload):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(path, json=payload)
    assert response.status == 400
    assert (await response.json())["error"]


# --- alta -----------------------------------------------------------------

async def test_inspect_multipart(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    form = FormData()
    form.add_field("file", b"uno", filename="a.torrent")
    form.add_field("file", b"dos", filename="b.torrent")
    form.add_field("magnets", "magnet:a\nmagnet:b")

    response = await client.post("/api/inspect", data=form)
    assert response.status == 200
    data = await response.json()
    assert len(data["items"]) == 4
    assert data["errors"] == []
    assert ("inspect_files", ["a.torrent", "b.torrent"]) in ctx.service.calls
    assert ("inspect_magnets", "magnet:a\nmagnet:b\n") in ctx.service.calls


async def test_multipart_limite(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(web_module, "MAX_BODY", 128)
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    form = FormData()
    form.add_field("file", b"x" * 4096, filename="grande.torrent")
    response = await client.post("/api/inspect", data=form)

    assert response.status == 413
    assert "error" in await response.json()


async def test_add_sin_items(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.post("/api/add", json={"items": [], "kind": "puntual"})
    assert response.status == 400
    assert (await response.json())["error"]


@pytest.mark.parametrize(
    "exc,status",
    [
        (ServiceError("Tipo de alta no válido."), 400),
        (NotFound("No existe el torrent x"), 404),
        (JobNotFound("Trabajo desconocido: x"), 404),
        (SearchError("Plugin desconocido: x"), 400),
        (PathError("Fuera de las carpetas permitidas."), 400),
        (InspectError("El fichero no es un .torrent válido."), 400),
        (RssError("Feed mal formado."), 400),
        (RuntimeError("boom"), 500),
    ],
)
async def test_add_errores_del_servicio(aiohttp_client, make_context, exc, status):
    ctx = make_context()
    ctx.service.add_exc = exc
    client = await aiohttp_client(create_app(ctx))

    response = await client.post(
        "/api/add", json={"items": [{"token": "t"}], "kind": "puntual"}
    )
    assert response.status == status
    body = await response.json()
    assert body["error"]
    if status == 500:
        assert "Traceback" not in body["error"]


# --- ajustes y carpetas ---------------------------------------------------

async def test_put_settings_campo_invalido(aiohttp_client, make_context):
    ctx = make_context()
    ctx.service.settings_exc = ValueError(
        "clave desconocida: 'no-existe'. Claves válidas: [...]"
    )
    client = await aiohttp_client(create_app(ctx))

    response = await client.put("/api/settings", json={"no-existe": 1})
    assert response.status == 400
    assert "no-existe" in (await response.json())["error"]


async def test_get_settings_devuelve_objeto(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    data = await (await client.get("/api/settings")).json()
    assert data["down_limit_kib"] == 0
    assert "alt_mode" not in data


async def test_carpetas_delegan(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    assert (await (await client.get("/api/share-subs")).json())["subs"][0]["name"] == "Libros"
    created = await (await client.post("/api/share-subs", json={"name": "Nueva"})).json()
    assert created["name"] == "Nueva"
    places = await (await client.get("/api/dirs/places")).json()
    assert places == {"favorites": [], "recent": []}

    favorite = await client.post(
        "/api/dirs/favorites", json={"path": "/x", "favorite": True}
    )
    assert favorite.status == 200
    assert ("set_favorite", "/x", True) in ctx.service.calls


async def test_net_y_blocklist(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    net = await (await client.get("/api/net")).json()
    assert net["listen_port"] == 6881
    refresh = await (await client.post("/api/blocklist/refresh")).json()
    assert refresh == {"ranges": 7}


async def test_ip_confianza_y_xff_ignorada(aiohttp_client, make_context):
    trusted_ctx = make_context()
    trusted_client = await aiohttp_client(create_app(trusted_ctx))
    assert (await trusted_client.get("/api/state")).status == 200

    ctx = make_context(trusted=())
    client = await aiohttp_client(create_app(ctx))
    spoof = await client.get("/api/state", headers={"X-Forwarded-For": "127.0.0.1"})
    assert spoof.status == 401


async def test_cambiar_password_cierra_todas_las_sesiones(aiohttp_client, make_context):
    ctx = make_context(trusted=(), password="larga123")
    client = await aiohttp_client(create_app(ctx))

    first = await client.post("/api/login", json={"password": "larga123"})
    other = first.cookies[COOKIE].value
    client.session.cookie_jar.clear()
    await client.post("/api/login", json={"password": "larga123"})

    changed = await client.post(
        "/api/password", json={"password": "nueva1234"},
        headers={"X-Orxata-Request": "1"},
    )
    assert changed.status == 200
    assert await changed.json() == {"ok": True, "relogin": True}
    assert changed.cookies[COOKIE].value == ""

    assert (await client.get("/api/state")).status == 401
    client.session.cookie_jar.clear()
    stale = await client.get("/api/state", headers={"Cookie": f"{COOKIE}={other}"})
    assert stale.status == 401

    old = await client.post("/api/login", json={"password": "larga123"})
    assert old.status == 401
    fresh = await client.post("/api/login", json={"password": "nueva1234"})
    assert fresh.status == 200
    assert (await client.get("/api/state")).status == 200


async def test_cambiar_password_desde_red_de_confianza(aiohttp_client, make_context):
    ctx = make_context(password="larga123")
    client = await aiohttp_client(create_app(ctx))
    other = await aiohttp_client(create_app(ctx))

    session = await client.get("/api/session")
    assert web_module.TRUST_COOKIE in session.cookies
    assert (await other.get("/api/state")).status == 200

    changed = await client.post("/api/password", json={"password": "nueva1234"})
    assert changed.status == 200
    assert await changed.json() == {"ok": True, "relogin": True}
    assert changed.cookies[web_module.OUT_COOKIE].value == "1"
    assert ctx.auth.check_password("nueva1234") is True

    assert (await client.get("/api/state")).status == 401
    assert (await other.get("/api/state")).status == 401
    data = await (await other.get("/api/session")).json()
    assert data == {"authenticated": False, "trusted": False, "password_set": True}

    login = await other.post("/api/login", json={"password": "nueva1234"})
    assert login.status == 200
    assert login.cookies[web_module.TRUST_COOKIE].value == ctx.auth.trust_mark()
    assert (await other.get("/api/state")).status == 200


async def test_red_de_confianza_sin_marca_sigue_dentro(aiohttp_client, make_context):
    ctx = make_context(password="larga123")
    client = await aiohttp_client(create_app(ctx))
    response = await client.get("/api/state")
    assert response.status == 200
    assert response.cookies[web_module.TRUST_COOKIE].value == ctx.auth.trust_mark()


async def test_sse_de_confianza_se_corta_al_cambiar_password(
    aiohttp_client, make_context, monkeypatch
):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    ctx = make_context(password="larga123")
    client = await aiohttp_client(create_app(ctx))
    await client.get("/api/session")

    resp = await client.get("/api/events")
    assert resp.status == 200
    event, _ = await asyncio.wait_for(_next_event(resp), 2)
    assert event == "full"

    ctx.auth.set_password("nueva1234")
    for _ in range(80):
        event, _ = await asyncio.wait_for(_next_event(resp), 2)
        if event is None:
            break
    assert event is None
    assert (await client.get("/api/events")).status == 401


async def test_cookie_flags(aiohttp_client, make_context):
    ctx = make_context(trusted=(), password="larga123")
    client = await aiohttp_client(create_app(ctx))

    login = await client.post("/api/login", json={"password": "larga123"})
    header = login.headers["Set-Cookie"]
    assert "HttpOnly" in header
    assert "SameSite=Strict" in header


async def test_router_errores_json(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    missing = await client.get("/api/no-existe")
    assert missing.status == 404
    assert "error" in await missing.json()

    wrong_method = await client.get("/api/login")
    assert wrong_method.status == 405
    assert "error" in await wrong_method.json()


async def test_static_traversal(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.get("/static/..%2fweb.py")
    assert response.status == 404


async def test_static_revalidated(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.get("/static/style.css")
    assert response.status == 200
    assert response.headers["Cache-Control"] == "no-cache"


async def test_delete_files_flag(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    deleted = await client.delete("/api/torrents/x?files=1")
    assert deleted.status == 200
    assert ("remove", "x", True) in ctx.service.calls

    kept = await client.delete("/api/torrents/y")
    assert kept.status == 200
    assert ("remove", "y", False) in ctx.service.calls


async def test_process_encola_el_lote(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    ok = await client.post(
        "/api/process",
        json={"ids": ["x", "y"], "destination": 1, "years": {"x": 1998}},
    )
    assert ok.status == 200
    assert (await ok.json()) == {
        "results": [
            {"id": "x", "ok": True, "message": ""},
            {"id": "y", "ok": True, "message": ""},
        ]
    }
    assert ("process_enqueue", ["x", "y"], 1, {"x": 1998}) in ctx.service.calls

    sin_anios = await client.post(
        "/api/process", json={"ids": ["z"], "destination": 2}
    )
    assert sin_anios.status == 200
    assert ("process_enqueue", ["z"], 2, {}) in ctx.service.calls

    anulado = await client.post(
        "/api/process", json={"ids": ["w"], "destination": 1, "years": None}
    )
    assert anulado.status == 200
    assert ("process_enqueue", ["w"], 1, {}) in ctx.service.calls


@pytest.mark.parametrize(
    "body, message",
    [
        ({"ids": [], "destination": 1}, "ids"),
        ({"destination": 1}, "ids"),
        ({"ids": [1], "destination": 1}, "ids"),
        ({"ids": ["x"]}, "Elige un destino."),
        ({"ids": ["x"], "destination": "1"}, "Elige un destino."),
        ({"ids": ["x"], "destination": True}, "Elige un destino."),
        ({"ids": ["x"], "destination": 1, "years": {"a": "1998"}}, "Año no válido."),
        ({"ids": ["x"], "destination": 1, "years": {"a": True}}, "Año no válido."),
        ({"ids": ["x"], "destination": 1, "years": [1998]}, "Año no válido."),
    ],
)
async def test_process_cuerpo_invalido(aiohttp_client, make_context, body, message):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    bad = await client.post("/api/process", json=body)

    assert bad.status == 400
    assert message in (await bad.json())["error"]
    assert not any(call[0] == "process_enqueue" for call in ctx.service.calls)


async def test_destinations_crud(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    listed = await client.get("/api/destinations")
    assert listed.status == 200
    assert (await listed.json())["destinations"][0]["label"] == "Pelis"
    assert ("list_destinations",) in ctx.service.calls

    body = {
        "label": "Series",
        "kind": "smb",
        "path": "//nas/series",
        "username": "usuario",
        "password": "x",
    }
    created = await client.post("/api/destinations", json=body)
    assert created.status == 201
    assert (await created.json())["label"] == "Series"
    assert ("add_destination", body) in ctx.service.calls

    updated = await client.put("/api/destinations/2", json={"label": "Otra"})
    assert updated.status == 200
    assert (await updated.json())["label"] == "Otra"
    assert ("update_destination", 2, {"label": "Otra"}) in ctx.service.calls

    removed = await client.delete("/api/destinations/2")
    assert removed.status == 200
    assert (await removed.json()) == {"ok": True}
    assert ("remove_destination", 2) in ctx.service.calls


async def test_destinations_validacion_y_no_encontrado(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    ctx.service.destination_exc = ServiceError("La etiqueta no puede estar vacía.")
    bad = await client.post(
        "/api/destinations", json={"label": "", "kind": "local", "path": "/x"}
    )
    assert bad.status == 400
    assert "etiqueta" in (await bad.json())["error"]

    ctx.service.destination_exc = NotFound("No existe el destino 9.")
    gone = await client.delete("/api/destinations/9")
    assert gone.status == 404
    assert "No existe" in (await gone.json())["error"]

    gone_update = await client.put("/api/destinations/9", json={"label": "X"})
    assert gone_update.status == 404

    malformed = await client.delete("/api/destinations/abc")
    assert malformed.status == 404


async def test_process_force_mueve_los_ids(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    ok = await client.post("/api/process/force", json={"ids": ["x", "y"]})

    assert ok.status == 200
    assert (await ok.json()) == {
        "results": [
            {"id": "x", "ok": True, "message": ""},
            {"id": "y", "ok": True, "message": ""},
        ]
    }
    assert ("process_force", ["x", "y"]) in ctx.service.calls


@pytest.mark.parametrize(
    "body",
    [{}, {"ids": []}, {"ids": ["x", 1]}, {"ids": "x"}],
)
async def test_process_force_cuerpo_invalido(aiohttp_client, make_context, body):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    bad = await client.post("/api/process/force", json=body)

    assert bad.status == 400
    assert "ids" in (await bad.json())["error"]
    assert not any(call[0] == "process_force" for call in ctx.service.calls)


async def test_process_rutas_viejas_ya_no_existen(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    for path in ("/api/torrents/x/process/prepare", "/api/torrents/x/process"):
        gone = await client.post(path, json={"category": "ESP", "year": 2026})
        assert gone.status in (404, 405)


async def test_dirs_fuera_de_browse_roots(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    response = await client.get("/api/dirs?path=/etc")
    assert response.status == 400
    assert (await response.json())["error"]


# --- notificaciones y estáticos -------------------------------------------

async def test_index_y_notifications(aiohttp_client, make_context):
    ctx = make_context()
    client = await aiohttp_client(create_app(ctx))

    index = await client.get("/")
    assert index.status == 200
    assert index.headers["Cache-Control"] == "no-cache"
    assert "<html" in (await index.text()).lower()

    notice = ctx.notifier.emit("info", "Título", "Mensaje")
    data = await (await client.get("/api/notifications?since=0")).json()
    assert data["last_id"] == notice.id
    assert data["items"][0]["title"] == "Título"

    bad = await client.get("/api/notifications?since=x")
    assert bad.status == 400


# --- SSE ------------------------------------------------------------------


async def test_sse_con_cookie_se_corta_al_cambiar_password(
    aiohttp_client, make_context, monkeypatch
):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    ctx = make_context(trusted=(), password="larga123")
    client = await aiohttp_client(create_app(ctx))
    await client.post("/api/login", json={"password": "larga123"})

    resp = await client.get("/api/events")
    assert resp.status == 200
    event, _ = await asyncio.wait_for(_next_event(resp), 2)
    assert event == "full"

    ctx.auth.set_password("nueva1234")
    for _ in range(80):
        event, _ = await asyncio.wait_for(_next_event(resp), 2)
        if event is None:
            break
    assert event is None
    assert (await client.get("/api/events")).status == 401

async def test_sse_full_notice_y_delta(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    ctx = make_context()
    unsubscribed = _spy_unsubscribe(monkeypatch, ctx.notifier)
    client = await aiohttp_client(create_app(ctx))

    resp = await client.get("/api/events")
    assert resp.status == 200
    assert resp.headers["Content-Type"].startswith("text/event-stream")

    event, data = await asyncio.wait_for(_next_event(resp), 2)
    assert event == "full"
    assert json.loads(data)["torrents"] == []

    ctx.notifier.emit("warning", "Aviso", "Cuerpo")
    ctx.service.views_result = [{"id": "a" * 40, "name": "nuevo"}]

    notice = None
    delta = None
    for _ in range(40):
        event, data = await asyncio.wait_for(_next_event(resp), 2)
        if event == "notice":
            notice = json.loads(data)
        elif event == "delta" and json.loads(data)["upsert"]:
            delta = json.loads(data)
        if notice is not None and delta is not None:
            break

    assert notice is not None and notice["title"] == "Aviso"
    assert delta is not None and delta["upsert"][0]["id"] == "a" * 40
    assert delta["removed"] == []
    assert "global" in delta

    resp.close()
    for _ in range(40):
        if unsubscribed:
            break
        await asyncio.sleep(0.05)
    assert unsubscribed


async def test_sse_limite_de_clientes(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(web_module, "_MAX_SSE_CLIENTS", 1)
    ctx = make_context()
    unsubscribed = _spy_unsubscribe(monkeypatch, ctx.notifier)
    client = await aiohttp_client(create_app(ctx))

    first = await client.get("/api/events")
    assert first.status == 200

    second = await client.get("/api/events")
    assert second.status == 503
    assert "SSE" in (await second.json())["error"]

    first.close()
    for _ in range(40):
        if unsubscribed:
            break
        await asyncio.sleep(0.05)
    assert unsubscribed


async def test_sse_quita_ids_desaparecidos(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    ctx = make_context()
    ctx.service.views_result = [{"id": "a" * 40, "name": "uno"}]
    unsubscribed = _spy_unsubscribe(monkeypatch, ctx.notifier)
    client = await aiohttp_client(create_app(ctx))

    resp = await client.get("/api/events")
    await asyncio.wait_for(_next_event(resp), 2)

    ctx.service.views_result = []
    delta = None
    for _ in range(40):
        event, data = await asyncio.wait_for(_next_event(resp), 2)
        if event == "delta":
            payload = json.loads(data)
            if payload["removed"]:
                delta = payload
                break

    assert delta is not None and delta["removed"] == ["a" * 40]
    resp.close()
    for _ in range(40):
        if unsubscribed:
            break
        await asyncio.sleep(0.05)
    assert unsubscribed


async def test_sse_sale_al_apagar_la_app(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(web_module, "SSE_INTERVAL_S", 0.05)
    monkeypatch.setattr(web_module, "SSE_PING_S", 5.0)
    ctx = make_context()
    unsubscribed = _spy_unsubscribe(monkeypatch, ctx.notifier)
    app = create_app(ctx)
    client = await aiohttp_client(app)

    resp = await client.get("/api/events")
    assert resp.status == 200
    event, _ = await asyncio.wait_for(_next_event(resp), 2)
    assert event == "full"

    await app.shutdown()
    event, _ = await asyncio.wait_for(_next_event(resp), 2)
    assert event is None
    for _ in range(40):
        if unsubscribed:
            break
        await asyncio.sleep(0.05)
    assert unsubscribed
