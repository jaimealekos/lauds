"""Pruebas del módulo webextra."""

import aiohttp
import pytest
from aiohttp import FormData

from orxata import webextra
from orxata.auth import Auth
from orxata.config import Config, Settings, settings_from_dict
from orxata.film import FilmNotFound, FilmUnavailable
from orxata.inspect import InspectError
from orxata.notify import Notifier
from orxata.paths import Paths
from orxata.search import JobNotFound, SearchError
from orxata.store import Store
from orxata.web import AppContext, create_app
from orxata.yts import YtsError


class FakeSearch:
    """Gestor de búsqueda en memoria con los métodos que usan las rutas."""

    def __init__(self):
        self.calls = []
        self.plugins = [{"name": "p", "enabled": True}]
        self.jobs = {"j1": {"job": "j1", "status": "done"}}
        self.install_result = {"name": "p", "enabled": True}
        self.fetch_result = "magnet:?xt=urn:btih:" + "a" * 40
        self.sources = {}
        self.tab_states = {}

    async def list_plugins(self):
        return list(self.plugins)

    async def get_source(self, name):
        self.calls.append(("get_source", name))
        if name not in self.sources:
            raise SearchError(f"Plugin desconocido: {name}")
        return self.sources[name]

    async def edit(self, name, **changes):
        self.calls.append(("edit", name, changes))
        if name not in {plugin["name"] for plugin in self.plugins}:
            raise SearchError(f"Plugin desconocido: {name}")
        return {**self.plugins[0], **changes}

    def is_installed(self, name):
        self.calls.append(("is_installed", name))
        return any(plugin["name"] == name for plugin in self.plugins)

    async def install_bytes(self, filename, data, source_url=None):
        self.calls.append(("install_bytes", filename, data))
        if not filename.endswith(".py") or not filename[:-3].isidentifier():
            raise SearchError(f"Nombre de plugin no válido: {filename}")
        return dict(self.install_result)

    async def install_url(self, url):
        self.calls.append(("install_url", url))
        return dict(self.install_result)

    async def uninstall(self, name):
        self.calls.append(("uninstall", name))

    async def set_enabled(self, name, enabled):
        self.calls.append(("set_enabled", name, enabled))
        return {"name": name, "enabled": enabled}

    async def update_all(self):
        self.calls.append(("update_all",))
        return {"updated": ["p"], "errors": []}

    def start_search(self, query, category, plugins, keep):
        self.calls.append(("start_search", query, category, plugins, keep))
        return "j1"

    def tab(self, tab_id):
        self.calls.append(("tab", tab_id))
        if tab_id not in self.tab_states:
            raise JobNotFound(f"Trabajo desconocido: {tab_id}")
        return dict(self.tab_states[tab_id])

    def close_tab(self, tab_id):
        self.calls.append(("close_tab", tab_id))
        if self.tab_states.pop(tab_id, None) is None:
            raise JobNotFound(f"Trabajo desconocido: {tab_id}")

    def close_all_tabs(self):
        self.calls.append(("close_all_tabs",))
        self.tab_states.clear()

    def job(self, job_id):
        self.calls.append(("job", job_id))
        if job_id not in self.jobs:
            raise JobNotFound(f"Trabajo desconocido: {job_id}")
        return dict(self.jobs[job_id])

    def cancel(self, job_id):
        self.calls.append(("cancel", job_id))

    async def fetch_torrent(self, plugin, link):
        self.calls.append(("fetch_torrent", plugin, link))
        return self.fetch_result


class FakeRss:
    """Sondeador RSS en memoria."""

    def __init__(self):
        self.calls = []
        self.added = 3
        self.poll_feed_added = 2
        self.items = [{"guid": "g", "title": "t", "matched_rule": None}]
        self.history_result = {
            "items": [{"guid": "g", "title": "t", "read": False}],
            "total": 1,
            "unread_count": 1,
        }
        self.unread_count = 0
        self.fetch_results = {"g": b"torrent"}
        self.fetch_errors = {}
        self.browse_result = {
            "items": [],
            "movie_count": 0,
            "page": 1,
            "page_size": 20,
        }
        self.browse_error = None

    async def poll_all(self, force=False):
        self.calls.append(("poll_all", force))
        return self.added

    async def poll_feed(self, feed):
        self.calls.append(("poll_feed", feed["id"]))
        return self.poll_feed_added

    def last_items(self, feed_id):
        self.calls.append(("last_items", feed_id))
        return list(self.items)

    def history_items(self, feed_id, offset=0, limit=None):
        self.calls.append(("history_items", feed_id, offset, limit))
        return dict(self.history_result)

    def mark_read(self, feed_id, guids, at):
        self.calls.append(("mark_read", feed_id, tuple(guids), at))
        return self.unread_count

    def mark_all_read(self, feed_id, at):
        self.calls.append(("mark_all_read", feed_id, at))
        return 0

    async def fetch_item(self, feed_id, guid):
        self.calls.append(("fetch_item", feed_id, guid))
        if guid in self.fetch_errors:
            raise self.fetch_errors[guid]
        return self.fetch_results[guid]

    async def browse_yts(self, params):
        self.calls.append(("browse_yts", dict(params)))
        if self.browse_error is not None:
            raise self.browse_error
        return dict(self.browse_result)

    async def fetch_yts(self, guid):
        self.calls.append(("fetch_yts", guid))
        if guid in self.fetch_errors:
            raise self.fetch_errors[guid]
        return self.fetch_results[guid]


class FakeStats:
    """Estadísticas en memoria que registran las delegaciones."""

    def __init__(self):
        self.calls = []
        self.summary_result = {"torrents": {"active": 1}}
        self.series_result = {"granularity": "day", "points": []}
        self.top_result = {"items": []}

    def summary(self, now, active, seeding):
        self.calls.append(("summary", now, active, seeding))
        return dict(self.summary_result)

    def series(self, granularity, count, now):
        self.calls.append(("series", granularity, count, now))
        if granularity not in ("hour", "day", "month"):
            raise ValueError(
                f"Granularidad no válida: {granularity}. Usa hour, day o month."
            )
        return dict(self.series_result)

    def top(self, limit, order, active_ids):
        self.calls.append(("top", limit, order, active_ids))
        return dict(self.top_result)


class FakeService:
    """Servicio mínimo para las rutas de webextra."""

    def __init__(self):
        self.calls = []
        self.activity_result = ({"a" * 40}, 1, 1)
        self.preview = {"token": "t", "source": "url"}
        self._settings = Settings()

    def activity(self):
        return self.activity_result

    def register_parsed(self, parsed, source):
        self.calls.append(("register_parsed", parsed, source))
        return dict(self.preview)

    def settings(self):
        return self._settings

    def update_settings(self, partial):
        self._settings = settings_from_dict(partial, self._settings)
        return self._settings


class FakeFilm:
    """Buscador de fichas en memoria."""

    def __init__(self):
        self.calls = []
        self.result = {"imdb": "tt0111161", "title": "Cadena perpetua"}
        self.error = None

    async def get(self, imdb_id):
        self.calls.append(imdb_id)
        if self.error is not None:
            raise self.error
        return dict(self.result)


async def _refresh_blocklist():
    return 0


@pytest.fixture
def make_context(tmp_path):
    stores = []

    def _make(*, search=True, rss=True, film=True, trusted=("127.0.0.0/8",)):
        config = Config(
            data_root=str(tmp_path / "data"),
            state_dir=str(tmp_path / "state"),
            mount_point=str(tmp_path / "mnt"),
            browse_roots=(str(tmp_path),),
            trusted_networks=trusted,
        )
        store = Store(str(tmp_path / f"db-{len(stores)}.db"))
        stores.append(store)
        ctx = AppContext(
            config=config,
            store=store,
            auth=Auth(store, trusted),
            service=FakeService(),
            stats=FakeStats(),
            notifier=Notifier(),
            paths=Paths(config),
            net_status=lambda: {"listen_port": 6881, "listening": True},
            refresh_blocklist=_refresh_blocklist,
            search=FakeSearch() if search else None,
            rss=FakeRss() if rss else None,
            film=FakeFilm() if film else None,
        )
        return ctx

    yield _make
    for store in stores:
        store.close()


async def _client(aiohttp_client, ctx):
    app = create_app(ctx)
    webextra.setup(app)
    return await aiohttp_client(app)


# --- estadísticas ---------------------------------------------------------

async def test_stats_series_delega_y_valida(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    response = await client.get("/api/stats/series?granularity=day&count=7")
    assert response.status == 200
    call = [c for c in ctx.stats.calls if c[0] == "series"][-1]
    assert call[1] == "day"
    assert call[2] == 7
    assert isinstance(call[3], int)
    assert (await response.json())["granularity"] == "day"

    bad = await client.get("/api/stats/series?granularity=day&count=x")
    assert bad.status == 400
    assert (await bad.json())["error"]

    invalid = await client.get("/api/stats/series?granularity=year&count=5")
    assert invalid.status == 400
    assert "Granularidad" in (await invalid.json())["error"]


async def test_stats_summary_y_top_delegan(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    summary = await client.get("/api/stats/summary")
    assert summary.status == 200
    call = [c for c in ctx.stats.calls if c[0] == "summary"][-1]
    assert isinstance(call[1], int)
    assert (call[2], call[3]) == (1, 1)

    top = await client.get("/api/stats/top?limit=5&order=ratio")
    assert top.status == 200
    call = [c for c in ctx.stats.calls if c[0] == "top"][-1]
    assert call[1] == 5
    assert call[2] == "ratio"
    assert call[3] == {"a" * 40}

    bad = await client.get("/api/stats/top?limit=x")
    assert bad.status == 400


# --- búsqueda -------------------------------------------------------------

async def test_search_crea_job_y_desconocido_404(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    created = await client.post("/api/search", json={"query": "x"})
    assert created.status == 200
    assert (await created.json()) == {"job": "j1", "tab": "j1"}
    assert ("start_search", "x", "all", None, 20) in ctx.search.calls

    known = await client.get("/api/search/jobs/j1")
    assert known.status == 200
    assert (await known.json())["job"] == "j1"

    unknown = await client.get("/api/search/jobs/nope")
    assert unknown.status == 404
    assert (await unknown.json())["error"]

    cancelled = await client.delete("/api/search/jobs/j1")
    assert cancelled.status == 200
    assert (await cancelled.json()) == {"ok": True}
    assert ("cancel", "j1") in ctx.search.calls


async def test_search_plugins_instalar_multipart_y_url(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    form = FormData()
    form.add_field("file", b"class P: ...", filename="p.py")
    response = await client.post("/api/search/plugins", data=form)
    assert response.status == 200
    assert ("install_bytes", "p.py", b"class P: ...") in ctx.search.calls

    by_url = await client.post("/api/search/plugins", json={"url": "https://x/p.py"})
    assert by_url.status == 200
    assert ("install_url", "https://x/p.py") in ctx.search.calls

    nothing = await client.post("/api/search/plugins", json={})
    assert nothing.status == 400
    assert (await nothing.json())["error"]


async def test_search_plugin_source_instalado_y_desconocido(
    aiohttp_client, make_context
):
    ctx = make_context()
    ctx.search.sources["p"] = "#VERSION: 1.0\n"
    client = await _client(aiohttp_client, ctx)

    ok = await client.get("/api/search/plugins/p/source")
    assert ok.status == 200
    assert (await ok.json()) == {"name": "p", "source": "#VERSION: 1.0\n"}
    assert ("get_source", "p") in ctx.search.calls

    missing = await client.get("/api/search/plugins/nope/source")
    assert missing.status == 400
    assert "Plugin desconocido" in (await missing.json())["error"]


async def test_search_plugin_edit_valida_y_delega(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    empty = await client.put("/api/search/plugins/p", json={})
    assert empty.status == 400
    assert (await empty.json())["error"] == "Indica `source` o `source_url`."

    both = await client.put(
        "/api/search/plugins/p", json={"source": "x = 1\n", "source_url": ""}
    )
    assert both.status == 200
    call = [c for c in ctx.search.calls if c[0] == "edit"][-1]
    assert call[1] == "p"
    assert call[2] == {"source": "x = 1\n", "source_url": ""}

    url_only = await client.put(
        "/api/search/plugins/p", json={"source_url": None}
    )
    assert url_only.status == 200
    call = [c for c in ctx.search.calls if c[0] == "edit"][-1]
    assert call[2] == {"source_url": None}

    unknown = await client.put(
        "/api/search/plugins/nope", json={"source_url": "http://x/p.py"}
    )
    assert unknown.status == 400
    assert "Plugin desconocido" in (await unknown.json())["error"]

    assert (
        await client.put("/api/search/plugins/p", json={"source": 5})
    ).status == 400
    assert (
        await client.put("/api/search/plugins/p", json={"source_url": 5})
    ).status == 400


async def test_search_plugins_alta_con_codigo(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    ok = await client.post(
        "/api/search/plugins",
        json={"filename": "nuevo.py", "source": "x = 1\n"},
    )
    assert ok.status == 200
    assert ("install_bytes", "nuevo.py", b"x = 1\n") in ctx.search.calls

    duplicate = await client.post(
        "/api/search/plugins", json={"filename": "p.py", "source": "x = 1\n"}
    )
    assert duplicate.status == 400
    assert (
        (await duplicate.json())["error"]
        == "Ya hay un motor llamado p; edítalo en vez de añadirlo."
    )

    ctx.search.plugins = [{"name": "roto", "enabled": True, "error": "no carga"}]
    broken = await client.post(
        "/api/search/plugins", json={"filename": "roto.py", "source": "x = 1\n"}
    )
    assert broken.status == 400
    assert "Ya hay un motor llamado roto" in (await broken.json())["error"]

    incomplete = await client.post(
        "/api/search/plugins", json={"filename": "nuevo.py"}
    )
    assert incomplete.status == 400


async def test_search_plugins_listar_activar_borrar(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    listing = await client.get("/api/search/plugins")
    assert listing.status == 200
    assert (await listing.json())["plugins"][0]["name"] == "p"

    toggled = await client.post("/api/search/plugins/p", json={"enabled": False})
    assert toggled.status == 200
    assert (await toggled.json()) == {"name": "p", "enabled": False}
    assert ("set_enabled", "p", False) in ctx.search.calls

    removed = await client.delete("/api/search/plugins/p")
    assert removed.status == 200
    assert (await removed.json()) == {"ok": True}
    assert ("uninstall", "p") in ctx.search.calls

    updated = await client.post("/api/search/plugins/update")
    assert updated.status == 200
    assert (await updated.json())["updated"] == ["p"]


async def test_search_fetch_magnet_y_torrent(aiohttp_client, make_context, monkeypatch):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)
    magnet_parsed = object()
    torrent_parsed = object()
    monkeypatch.setattr(webextra, "parse_magnet", lambda uri: magnet_parsed)
    monkeypatch.setattr(webextra, "parse_torrent", lambda data: torrent_parsed)

    ctx.search.fetch_result = "magnet:x"
    response = await client.post(
        "/api/search/fetch", json={"plugin": "p", "link": "magnet:x"}
    )
    assert response.status == 200
    assert (await response.json())["source"] == "url"
    assert ("register_parsed", magnet_parsed, "url") in ctx.service.calls

    ctx.search.fetch_result = b"bytes"
    response = await client.post(
        "/api/search/fetch", json={"plugin": "p", "link": "http://x/t"}
    )
    assert response.status == 200
    assert ("register_parsed", torrent_parsed, "url") in ctx.service.calls


async def test_search_pestanas_y_guardadas(aiohttp_client, make_context):
    ctx = make_context()
    tab = {
        "id": "t1",
        "query": "q1",
        "category": "all",
        "plugins": None,
        "at": 100,
        "status": "done",
        "engines": {"p": "done"},
        "results": [{"name": "r"}],
    }
    ctx.store.add_search_tab(tab, 20)
    ctx.search.tab_states["t1"] = tab
    ctx.store.add_saved_search("q1", "all")
    client = await _client(aiohttp_client, ctx)

    listing = await client.get("/api/search/tabs")
    assert (await listing.json())["items"] == [
        {
            "id": "t1",
            "query": "q1",
            "category": "all",
            "plugins": None,
            "at": 100,
            "status": "done",
            "count": 1,
        }
    ]

    detail = await client.get("/api/search/tabs/t1")
    assert (await detail.json())["results"] == [{"name": "r"}]
    assert ("tab", "t1") in ctx.search.calls

    missing = await client.get("/api/search/tabs/nope")
    assert missing.status == 404

    removed = await client.delete("/api/search/tabs/t1")
    assert (await removed.json()) == {"ok": True}
    assert ("close_tab", "t1") in ctx.search.calls

    missing_delete = await client.delete("/api/search/tabs/t1")
    assert missing_delete.status == 404

    cleared = await client.delete("/api/search/tabs")
    assert (await cleared.json()) == {"ok": True}
    assert ("close_all_tabs",) in ctx.search.calls
    assert (await (await client.get("/api/search/tabs")).json())["items"] == []

    saved = await client.get("/api/search/saved")
    assert (await saved.json())["items"] == [{"query": "q1", "category": "all"}]

    added = await client.post("/api/search/saved", json={"query": "q2", "category": "tv"})
    assert added.status == 200
    assert {"query": "q2", "category": "tv"} in (await added.json())["items"]

    removed_saved = await client.delete(
        "/api/search/saved", json={"query": "q2", "category": "tv"}
    )
    assert removed_saved.status == 200
    assert all(item["query"] != "q2" for item in (await removed_saved.json())["items"])


async def test_search_keep_sale_del_ajuste(aiohttp_client, make_context):
    ctx = make_context()
    ctx.store.save_settings(Settings(search_tabs_max=7))
    client = await _client(aiohttp_client, ctx)

    created = await client.post("/api/search", json={"query": "x"})
    assert created.status == 200
    assert ("start_search", "x", "all", None, 7) in ctx.search.calls


async def test_put_settings_search_tabs_max_fuera_de_rango(
    aiohttp_client, make_context
):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    bad = await client.put("/api/settings", json={"search_tabs_max": 101})
    assert bad.status == 400
    assert "search_tabs_max" in (await bad.json())["error"]

    low = await client.put("/api/settings", json={"search_tabs_max": 0})
    assert low.status == 400

    ok = await client.put("/api/settings", json={"search_tabs_max": 5})
    assert ok.status == 200
    assert (await ok.json())["search_tabs_max"] == 5


# --- RSS ------------------------------------------------------------------

async def test_rss_regla_invalida_y_valida(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    invalid = await client.post(
        "/api/rss/rules",
        json={"name": "r", "include": "(", "exclude": "", "kind": "puntual"},
    )
    assert invalid.status == 400
    assert (await invalid.json())["error"]

    valid = await client.post(
        "/api/rss/rules",
        json={"name": "r", "include": "foo", "exclude": "", "kind": "puntual"},
    )
    assert valid.status == 200
    body = await valid.json()
    assert body["id"] >= 1
    assert body["include"] == "foo"

    listed = await client.get("/api/rss/rules")
    assert (await listed.json())["rules"][0]["id"] == body["id"]

    updated = await client.put(
        f"/api/rss/rules/{body['id']}",
        json={"name": "r", "include": "bar", "exclude": "", "kind": "puntual"},
    )
    assert updated.status == 200
    assert (await updated.json())["include"] == "bar"

    deleted = await client.delete(f"/api/rss/rules/{body['id']}")
    assert deleted.status == 200
    assert (await deleted.json()) == {"ok": True}


async def test_rss_feed_url_invalida_y_creacion(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    bad = await client.post("/api/rss/feeds", json={"url": "ftp://x", "name": "n"})
    assert bad.status == 400
    assert "http" in (await bad.json())["error"]

    good = await client.post(
        "/api/rss/feeds",
        json={"url": "https://x/feed?passkey=secreto", "name": "n"},
    )
    assert good.status == 200
    body = await good.json()
    assert body["host"] == "x"
    assert "url" not in body
    assert "secreto" not in str(body)
    assert body["id"] >= 1

    updated = await client.post(f"/api/rss/feeds/{body['id']}", json={"enabled": False})
    assert updated.status == 200
    assert (await updated.json())["enabled"] is False
    assert "url" not in (await updated.json())
    assert (await updated.json())["host"] == "x"

    listing = await client.get("/api/rss/feeds")
    feeds = (await listing.json())["feeds"]
    assert len(feeds) == 1
    assert feeds[0]["host"] == "x"
    assert "url" not in feeds[0]
    assert "secreto" not in str(feeds)

    deleted = await client.delete(f"/api/rss/feeds/{body['id']}")
    assert (await deleted.json()) == {"ok": True}


async def test_rss_feeds_order(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    async def add(url, name):
        response = await client.post("/api/rss/feeds", json={"url": url, "name": name})
        return (await response.json())["id"]

    a = await add("https://a/feed", "A")
    b = await add("https://b/feed", "B")
    c = await add("https://c/feed", "C")

    listing = await client.get("/api/rss/feeds")
    assert [f["id"] for f in (await listing.json())["feeds"]] == [a, b, c]

    ok = await client.post("/api/rss/feeds/order", json={"ids": [c, a, b]})
    assert ok.status == 200
    feeds = (await ok.json())["feeds"]
    assert [f["id"] for f in feeds] == [c, a, b]
    assert feeds[0]["host"] == "c"
    assert "url" not in feeds[0]

    # El orden queda guardado.
    listing = await client.get("/api/rss/feeds")
    assert [f["id"] for f in (await listing.json())["feeds"]] == [c, a, b]

    # 400: no es lista de enteros, o no coincide con los feeds existentes.
    assert (await client.post("/api/rss/feeds/order", json={"ids": "x"})).status == 400
    assert (await client.post("/api/rss/feeds/order", json={})).status == 400
    assert (await client.post("/api/rss/feeds/order", json={"ids": [a, b]})).status == 400
    assert (
        await client.post("/api/rss/feeds/order", json={"ids": [a, a, b, c]})
    ).status == 400
    assert (
        await client.post("/api/rss/feeds/order", json={"ids": [a, b, 999]})
    ).status == 400
    assert (
        await client.post("/api/rss/feeds/order", json={"ids": [a, b, True]})
    ).status == 400


async def test_rss_items_y_refresh(aiohttp_client, make_context):
    ctx = make_context()
    ctx.rss.items = [
        {
            "guid": "g",
            "title": "t",
            "published": 100,
            "added": 1700000000,
            "matched_rule": None,
        }
    ]
    client = await _client(aiohttp_client, ctx)

    items = await client.get("/api/rss/feeds/1/items")
    assert items.status == 200
    body = await items.json()
    assert body["items"] == ctx.rss.items
    assert body["items"][0]["added"] == 1700000000
    assert "link" not in body["items"][0]
    assert ("last_items", 1) in ctx.rss.calls

    refresh = await client.post("/api/rss/refresh")
    assert refresh.status == 200
    assert (await refresh.json()) == {"added": 3}
    assert ("poll_all", True) in ctx.rss.calls


async def test_rss_history_paginado_y_leidos(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)
    created = await client.post(
        "/api/rss/feeds", json={"url": "https://x/feed", "name": "n"}
    )
    feed_id = (await created.json())["id"]
    ctx.rss.history_result = {
        "items": [{"guid": "g", "title": "t", "read": True}],
        "total": 4,
        "unread_count": 2,
    }

    response = await client.get(
        f"/api/rss/feeds/{feed_id}/history?offset=2&limit=50"
    )
    assert response.status == 200
    assert (await response.json())["total"] == 4
    assert ("history_items", feed_id, 2, 50) in ctx.rss.calls

    for query in ("offset=-1", "offset=x", "limit=0", "limit=501", "limit=x"):
        bad = await client.get(f"/api/rss/feeds/{feed_id}/history?{query}")
        assert bad.status == 400, query

    missing = await client.get("/api/rss/feeds/999/history")
    assert missing.status == 404

    ctx.rss.unread_count = 1
    read = await client.post(
        f"/api/rss/feeds/{feed_id}/read", json={"guids": ["g", "h"]}
    )
    assert read.status == 200
    assert (await read.json())["unread_count"] == 1
    assert any(
        call[0] == "mark_read" and call[1] == feed_id and call[2] == ("g", "h")
        for call in ctx.rss.calls
    )

    all_read = await client.post(
        f"/api/rss/feeds/{feed_id}/read", json={"all": True}
    )
    assert all_read.status == 200
    assert (await all_read.json())["unread_count"] == 0
    assert any(call[0] == "mark_all_read" for call in ctx.rss.calls)

    for body in ({}, {"guids": []}, {"guids": [1]}, {"all": False}):
        bad = await client.post(f"/api/rss/feeds/{feed_id}/read", json=body)
        assert bad.status == 400, body
    missing_read = await client.post(
        "/api/rss/feeds/999/read", json={"guids": ["g"]}
    )
    assert missing_read.status == 404


async def test_rss_feed_defaults_edicion_y_refresh(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    yts = await client.post(
        "/api/rss/feeds", json={"url": "https://yts.gg/rss", "name": "Y"}
    )
    yts_body = await yts.json()
    assert yts_body["kind"] == "yts"
    assert (yts_body["max_items"], yts_body["interval_min"]) == (200, 1440)
    assert yts_body["next_check"] is None
    assert yts_body["item_count"] == 0
    assert yts_body["host"] == "yts.gg"
    assert "url" not in yts_body

    otro = await client.post(
        "/api/rss/feeds", json={"url": "https://x/feed", "name": "R"}
    )
    otro_body = await otro.json()
    assert otro_body["kind"] == "rss"
    assert (otro_body["max_items"], otro_body["interval_min"]) == (100, 60)
    assert otro_body["host"] == "x"
    assert "url" not in otro_body

    bad = await client.post(
        f"/api/rss/feeds/{otro_body['id']}", json={"max_items": 600}
    )
    assert bad.status == 400

    ok = await client.post(
        f"/api/rss/feeds/{otro_body['id']}", json={"interval_min": 360}
    )
    assert ok.status == 200
    ok_body = await ok.json()
    assert ok_body["interval_min"] == 360
    assert ok_body["host"] == "x"
    assert "url" not in ok_body

    refresh = await client.post(f"/api/rss/feeds/{otro_body['id']}/refresh")
    assert refresh.status == 200
    refresh_body = await refresh.json()
    assert refresh_body["added"] == 2
    assert refresh_body["feed"]["id"] == otro_body["id"]
    assert refresh_body["feed"]["host"] == "x"
    assert "url" not in refresh_body["feed"]
    assert ("poll_feed", otro_body["id"]) in ctx.rss.calls

    missing = await client.post("/api/rss/feeds/999/refresh")
    assert missing.status == 404


async def test_rss_feed_quick_puntual(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    created = await client.post(
        "/api/rss/feeds", json={"url": "https://x/feed", "name": "n"}
    )
    body = await created.json()
    assert body["quick_puntual"] is False

    for bad_value in ("si", 1):
        bad = await client.post(
            f"/api/rss/feeds/{body['id']}", json={"quick_puntual": bad_value}
        )
        assert bad.status == 400
        assert (await bad.json())["error"] == "quick_puntual debe ser true o false."

    ok = await client.post(
        f"/api/rss/feeds/{body['id']}", json={"quick_puntual": True}
    )
    assert ok.status == 200
    assert (await ok.json())["quick_puntual"] is True

    listing = await client.get("/api/rss/feeds")
    assert (await listing.json())["feeds"][0]["quick_puntual"] is True


async def test_rss_feed_fetch_preview_404_y_502(
    aiohttp_client, make_context, monkeypatch
):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)
    parsed = object()
    monkeypatch.setattr(webextra, "parse_torrent", lambda data: parsed)
    monkeypatch.setattr(webextra, "parse_magnet", lambda uri: parsed)

    ok = await client.post("/api/rss/feeds/1/fetch", json={"guid": "g"})
    assert ok.status == 200
    assert (await ok.json())["source"] == "url"
    assert ("fetch_item", 1, "g") in ctx.rss.calls
    assert ("register_parsed", parsed, "url") in ctx.service.calls

    missing = await client.post("/api/rss/feeds/1/fetch", json={"guid": "nope"})
    assert missing.status == 404
    assert "Comprobar ahora" in (await missing.json())["error"]

    ctx.rss.fetch_errors["boom"] = RuntimeError("sin conexión")
    broken = await client.post("/api/rss/feeds/1/fetch", json={"guid": "boom"})
    assert broken.status == 502
    assert "sin conexión" in (await broken.json())["error"]

    ctx.rss.fetch_errors["key"] = RuntimeError(
        "Error HTTP 403 al descargar https://tracker.example/torrent/download/1.secreto"
    )
    leaked = await client.post("/api/rss/feeds/1/fetch", json={"guid": "key"})
    assert leaked.status == 502
    message = (await leaked.json())["error"]
    assert "secreto" not in message and "Error HTTP 403" in message

    ctx.rss.fetch_errors["client"] = aiohttp.InvalidURL(
        "tracker.example/x.secreto"
    )
    client_error = await client.post(
        "/api/rss/feeds/1/fetch", json={"guid": "client"}
    )
    assert client_error.status == 502
    assert (await client_error.json())["error"] == (
        "No se pudo descargar el torrent del tracker."
    )

    def invalid(data):
        raise InspectError("no es un torrent válido")

    monkeypatch.setattr(webextra, "parse_torrent", invalid)
    ctx.rss.fetch_results["bad"] = b"x"
    bad_torrent = await client.post("/api/rss/feeds/1/fetch", json={"guid": "bad"})
    assert bad_torrent.status == 502
    assert "no es un torrent" in (await bad_torrent.json())["error"]


# --- validaciones de la revisión ------------------------------------------

async def test_search_plugin_demasiado_grande(aiohttp_client, make_context, monkeypatch):
    monkeypatch.setattr(webextra, "MAX_PLUGIN_BYTES", 8)
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    form = FormData()
    form.add_field("file", b"123456789", filename="p.py")
    response = await client.post("/api/search/plugins", data=form)
    assert response.status == 400
    assert "tamaño" in (await response.json())["error"]
    assert all(call[0] != "install_bytes" for call in ctx.search.calls)


async def test_search_plugin_nombre_invalido(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    form = FormData()
    form.add_field("file", b"x", filename="1malo.py")
    response = await client.post("/api/search/plugins", data=form)
    assert response.status == 400
    assert "no válido" in (await response.json())["error"]


async def test_campos_mal_tipados(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    assert (await client.post("/api/search", json={"query": 5})).status == 400
    assert (
        await client.post("/api/search", json={"query": "x", "category": 5})
    ).status == 400
    assert (
        await client.post("/api/search", json={"query": "x", "plugins": "p"})
    ).status == 400
    assert (
        await client.post("/api/search", json={"query": "x", "plugins": [1]})
    ).status == 400
    assert (
        await client.post("/api/search/plugins/p", json={"enabled": "si"})
    ).status == 400
    assert (await client.post("/api/search/plugins/p", json={})).status == 400

    wrong_type = await client.post(
        "/api/search", data="query=x", headers={"Content-Type": "text/plain"}
    )
    assert wrong_type.status == 415


async def test_store_error_duplicado_y_no_registrado(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    first = await client.post(
        "/api/rss/feeds", json={"url": "https://x/feed", "name": "n"}
    )
    assert first.status == 200

    duplicate = await client.post(
        "/api/rss/feeds", json={"url": "https://x/feed", "name": "n"}
    )
    assert duplicate.status == 400
    assert "ya está registrado" in (await duplicate.json())["error"]

    missing_feed = await client.post("/api/rss/feeds/999", json={"enabled": False})
    assert missing_feed.status == 404

    rule = {"name": "r", "include": "foo", "exclude": "", "kind": "puntual"}
    missing_rule = await client.put("/api/rss/rules/999", json=rule)
    assert missing_rule.status == 404


async def test_rutas_nuevas_sin_autenticacion(aiohttp_client, make_context):
    ctx = make_context(trusted=())
    client = await _client(aiohttp_client, ctx)

    assert (await client.get("/api/stats/summary")).status == 401
    assert (await client.get("/api/search/plugins")).status == 401
    assert (await client.get("/api/rss/feeds")).status == 401
    assert (await client.get("/api/yts/movies")).status == 401


# --- servicios no disponibles ---------------------------------------------

async def test_search_y_rss_no_disponibles(aiohttp_client, make_context):
    ctx = make_context(search=False, rss=False)
    client = await _client(aiohttp_client, ctx)

    search = await client.get("/api/search/plugins")
    assert search.status == 503
    assert (await search.json())["error"] == "Búsqueda no disponible"

    rss = await client.get("/api/rss/feeds")
    assert rss.status == 503
    assert (await rss.json())["error"] == "RSS no disponible"


# --- ficha de película ----------------------------------------------------

async def test_film_ok_cache_y_errores(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    ok = await client.get("/api/film/tt0111161")
    assert ok.status == 200
    assert (await ok.json()) == {"film": ctx.film.result}
    assert ok.headers["Cache-Control"] == "private, max-age=3600"
    assert "tt0111161" in ctx.film.calls

    ctx.film.error = FilmNotFound("IMDb no tiene ficha de tt9999999")
    not_found = await client.get("/api/film/tt9999999")
    assert not_found.status == 404
    assert "no tiene ficha" in (await not_found.json())["error"]

    ctx.film.error = FilmUnavailable("No se pudo consultar IMDb: sin red")
    unavailable = await client.get("/api/film/tt0111161")
    assert unavailable.status == 502
    assert "sin red" in (await unavailable.json())["error"]

    ctx.film.error = ValueError("Código de IMDb no válido: abc")
    bad = await client.get("/api/film/abc")
    assert bad.status == 400
    assert "no válido" in (await bad.json())["error"]


async def test_film_no_disponible(aiohttp_client, make_context):
    ctx = make_context(film=False)
    client = await _client(aiohttp_client, ctx)

    response = await client.get("/api/film/tt0111161")
    assert response.status == 503
    assert (await response.json())["error"] == "Ficha de película no disponible"


# --- catálogo YTS ---------------------------------------------------------

async def test_yts_movies_delega_y_valida(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)
    ctx.rss.browse_result = {
        "items": [
            {
                "guid": "g",
                "title": "Peli (2000)",
                "matched_rule": None,
                "versions": [
                    {
                        "guid": "v",
                        "quality": "1080p",
                        "matched_rule": None,
                    }
                ],
            }
        ],
        "movie_count": 7,
        "page": 2,
        "page_size": 20,
    }

    ok = await client.get("/api/yts/movies?q=matrix&page=2")
    assert ok.status == 200
    body = await ok.json()
    assert body["movie_count"] == 7
    assert body["page"] == 2
    browse = [c for c in ctx.rss.calls if c[0] == "browse_yts"][-1]
    assert browse[1] == {"q": "matrix", "page": "2"}
    assert "link" not in str(body)

    ctx.rss.browse_error = ValueError("quality: debe ser uno de ('all', '720p')")
    bad = await client.get("/api/yts/movies?quality=4K")
    assert bad.status == 400
    assert "quality" in (await bad.json())["error"]


async def test_yts_movies_502(aiohttp_client, make_context):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    ctx.rss.browse_error = YtsError("YTS devolvió una respuesta no válida")
    broken = await client.get("/api/yts/movies")
    assert broken.status == 502
    assert (await broken.json())["error"] == "No se pudo consultar YTS."

    ctx.rss.browse_error = aiohttp.ClientError("sin conexión")
    down = await client.get("/api/yts/movies")
    assert down.status == 502
    assert (await down.json())["error"] == "No se pudo consultar YTS."


async def test_yts_fetch_preview_400_y_404(aiohttp_client, make_context, monkeypatch):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)
    parsed = object()
    monkeypatch.setattr(webextra, "parse_torrent", lambda data: parsed)
    monkeypatch.setattr(webextra, "parse_magnet", lambda uri: parsed)
    ctx.rss.fetch_results["v"] = b"torrent"

    ok = await client.post("/api/yts/fetch", json={"guid": "v"})
    assert ok.status == 200
    assert (await ok.json())["source"] == "url"
    assert ("fetch_yts", "v") in ctx.rss.calls
    assert ("register_parsed", parsed, "url") in ctx.service.calls

    missing = await client.post("/api/yts/fetch", json={"guid": "nope"})
    assert missing.status == 404
    assert "vuelve a buscar" in (await missing.json())["error"]

    no_guid = await client.post("/api/yts/fetch", json={})
    assert no_guid.status == 400
    assert (await no_guid.json())["error"]


async def test_yts_fetch_502(aiohttp_client, make_context, monkeypatch):
    ctx = make_context()
    client = await _client(aiohttp_client, ctx)

    ctx.rss.fetch_errors["client"] = aiohttp.InvalidURL("yts.gg/x.secreto")
    down = await client.post("/api/yts/fetch", json={"guid": "client"})
    assert down.status == 502
    assert (await down.json())["error"] == (
        "No se pudo descargar el torrent del tracker."
    )

    ctx.rss.fetch_errors["key"] = RuntimeError(
        "Error HTTP 403 al descargar https://yts.gg/torrent/download/1.secreto"
    )
    leaked = await client.post("/api/yts/fetch", json={"guid": "key"})
    assert leaked.status == 502
    message = (await leaked.json())["error"]
    assert "secreto" not in message and "Error HTTP 403" in message

    def invalid(data):
        raise InspectError("no es un torrent válido")

    monkeypatch.setattr(webextra, "parse_torrent", invalid)
    ctx.rss.fetch_results["bad"] = b"x"
    bad = await client.post("/api/yts/fetch", json={"guid": "bad"})
    assert bad.status == 502
    assert "no es un torrent" in (await bad.json())["error"]


async def test_yts_no_disponible(aiohttp_client, make_context):
    ctx = make_context(rss=False)
    client = await _client(aiohttp_client, ctx)

    assert (await client.get("/api/yts/movies")).status == 503
    assert (await client.post("/api/yts/fetch", json={"guid": "v"})).status == 503
