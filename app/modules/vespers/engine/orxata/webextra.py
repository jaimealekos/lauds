"""Rutas HTTP de búsqueda, RSS y estadísticas de orxata.

Amplía la aplicación creada por ``web`` con las secciones «Estadísticas»,
«Búsqueda» y «RSS» de docs/API.md. Las validaciones propias se responden con
``json_error(...)``; las excepciones de dominio las convierte el middleware de
``web``.
"""

from __future__ import annotations

import functools
import time
from urllib.parse import urlsplit

import aiohttp
from aiohttp import web

from .film import FilmNotFound, FilmUnavailable
from .inspect import InspectError, parse_magnet, parse_torrent
from .rss import (
    FEED_DEFAULTS,
    SECONDS_PER_MINUTE,
    _strip_urls,
    feed_kind,
    validate_feed_settings,
    validate_rule,
)
from .search import MAX_PLUGIN_BYTES, JobNotFound, SearchError
from .store import StoreError
from .web import CTX, json_error
from .yts import YtsError

# Granularidad por defecto cuando la petición no la indica (48 horas).
_DEFAULT_GRANULARITY = "hour"
_DEFAULT_LIMIT = 20
_PLUGIN_CHUNK = 64 * 1024
_NO_SEARCH = "Búsqueda no disponible"
_NO_RSS = "RSS no disponible"
_NO_FILM = "Ficha de película no disponible"
_BAD_BODY = "El cuerpo debe ser JSON válido"
_BAD_PLUGIN = (
    "Envía el plugin como multipart `file`, JSON con `url` "
    "o JSON con `filename` y `source`."
)
_NO_EDIT = "Indica `source` o `source_url`."
_BAD_FEED_URL = "La URL del feed debe empezar por http:// o https://."
_NEED_JSON = "Se espera Content-Type application/json."


def _need(component: str, message: str):
    """Devuelve 503 si falta el componente (search o rss) del contexto."""

    def decorator(handler):
        @functools.wraps(handler)
        async def wrapper(request: web.Request) -> web.Response:
            if getattr(request.app[CTX], component) is None:
                return json_error(503, message)
            return await handler(request)

        return wrapper

    return decorator


def _store_errors(handler):
    """Convierte StoreError en 404 (id inexistente) o 400."""

    @functools.wraps(handler)
    async def wrapper(request: web.Request) -> web.Response:
        try:
            return await handler(request)
        except StoreError as exc:
            status = 404 if "no está registrad" in str(exc) else 400
            return json_error(status, str(exc))

    return wrapper


async def _json_body(request: web.Request) -> tuple[dict | None, web.Response | None]:
    """Cuerpo JSON de un objeto; (cuerpo, error) con error None si es válido."""
    if request.content_type != "application/json":
        return None, json_error(415, _NEED_JSON)
    try:
        data = await request.json()
    except ValueError:
        return None, json_error(400, _BAD_BODY)
    if not isinstance(data, dict):
        return None, json_error(400, _BAD_BODY)
    return data, None


def _is_str_list(value) -> bool:
    """True si ``value`` es una lista de cadenas."""
    return isinstance(value, list) and all(isinstance(item, str) for item in value)


# --- estadísticas ---------------------------------------------------------

async def _stats_summary(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    _, active, seeding = ctx.service.activity()
    return web.json_response(ctx.stats.summary(int(time.time()), active, seeding))


async def _stats_series(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    granularity = request.query.get("granularity", _DEFAULT_GRANULARITY)
    raw_count = request.query.get("count")
    if raw_count is None:
        count = None
    else:
        try:
            count = int(raw_count)
        except ValueError:
            return json_error(400, "count debe ser un número entero.")
    return web.json_response(ctx.stats.series(granularity, count, int(time.time())))


async def _stats_top(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    try:
        limit = int(request.query.get("limit", str(_DEFAULT_LIMIT)))
    except ValueError:
        return json_error(400, "limit debe ser un número entero.")
    order = request.query.get("order", "uploaded")
    active_ids, _, _ = ctx.service.activity()
    return web.json_response(ctx.stats.top(limit, order, active_ids))


# --- búsqueda -------------------------------------------------------------

@_need("search", _NO_SEARCH)
async def _search_plugins_list(request: web.Request) -> web.Response:
    return web.json_response({"plugins": await request.app[CTX].search.list_plugins()})


@_need("search", _NO_SEARCH)
async def _search_plugins_install(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    if request.content_type.startswith("multipart/"):
        reader = await request.multipart()
        async for part in reader:
            if part.name != "file":
                continue
            chunks = []
            total = 0
            while True:
                chunk = await part.read_chunk(_PLUGIN_CHUNK)
                if not chunk:
                    break
                total += len(chunk)
                if total > MAX_PLUGIN_BYTES:
                    return json_error(
                        400,
                        f"El plugin supera el tamaño máximo ({MAX_PLUGIN_BYTES} bytes).",
                    )
                chunks.append(chunk)
            return web.json_response(
                await ctx.search.install_bytes(part.filename or "", b"".join(chunks))
            )
        return json_error(400, "Falta la parte `file` con el plugin .py.")
    body, error = await _json_body(request)
    if error is not None:
        return error
    url = body.get("url")
    if isinstance(url, str) and url:
        return web.json_response(await ctx.search.install_url(url))
    filename = body.get("filename")
    source = body.get("source")
    if isinstance(filename, str) and isinstance(source, str):
        name = filename[:-3] if filename.endswith(".py") else None
        if name and ctx.search.is_installed(name):
            return json_error(
                400,
                f"Ya hay un motor llamado {name}; edítalo en vez de añadirlo.",
            )
        return web.json_response(
            await ctx.search.install_bytes(filename, source.encode("utf-8"))
        )
    return json_error(400, _BAD_PLUGIN)


@_need("search", _NO_SEARCH)
async def _search_plugin_source(request: web.Request) -> web.Response:
    name = request.match_info["name"]
    try:
        source = await request.app[CTX].search.get_source(name)
    except SearchError as exc:
        return json_error(400, str(exc))
    return web.json_response({"name": name, "source": source})


@_need("search", _NO_SEARCH)
async def _search_plugin_edit(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    if "source" not in body and "source_url" not in body:
        return json_error(400, _NO_EDIT)
    changes = {}
    if "source" in body:
        if not isinstance(body["source"], str):
            return json_error(400, "source debe ser una cadena de texto.")
        changes["source"] = body["source"]
    if "source_url" in body:
        if body["source_url"] is not None and not isinstance(
            body["source_url"], str
        ):
            return json_error(
                400, "source_url debe ser una cadena de texto o null."
            )
        changes["source_url"] = body["source_url"]
    try:
        plugin = await ctx.search.edit(request.match_info["name"], **changes)
    except SearchError as exc:
        return json_error(400, str(exc))
    return web.json_response(plugin)


@_need("search", _NO_SEARCH)
async def _search_plugins_update(request: web.Request) -> web.Response:
    return web.json_response(await request.app[CTX].search.update_all())


@_need("search", _NO_SEARCH)
async def _search_plugins_toggle(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    enabled = body.get("enabled")
    if not isinstance(enabled, bool):
        return json_error(400, "enabled debe ser true o false.")
    return web.json_response(
        await ctx.search.set_enabled(request.match_info["name"], enabled)
    )


@_need("search", _NO_SEARCH)
async def _search_plugins_remove(request: web.Request) -> web.Response:
    await request.app[CTX].search.uninstall(request.match_info["name"])
    return web.json_response({"ok": True})


@_need("search", _NO_SEARCH)
async def _search_start(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    query = body.get("query")
    if not isinstance(query, str):
        return json_error(400, "query debe ser una cadena de texto.")
    category = body.get("category", "all")
    if not isinstance(category, str):
        return json_error(400, "category debe ser una cadena de texto.")
    plugins = body.get("plugins")
    if plugins is not None and not _is_str_list(plugins):
        return json_error(400, "plugins debe ser una lista de nombres o null.")
    keep = ctx.store.load_settings().search_tabs_max
    job = ctx.search.start_search(query, category, plugins, keep)
    return web.json_response({"job": job, "tab": job})


@_need("search", _NO_SEARCH)
async def _search_job(request: web.Request) -> web.Response:
    try:
        job = request.app[CTX].search.job(request.match_info["job"])
    except JobNotFound as exc:
        return json_error(404, str(exc))
    return web.json_response(job)


@_need("search", _NO_SEARCH)
async def _search_cancel(request: web.Request) -> web.Response:
    try:
        request.app[CTX].search.cancel(request.match_info["job"])
    except JobNotFound as exc:
        return json_error(404, str(exc))
    return web.json_response({"ok": True})


@_need("search", _NO_SEARCH)
async def _search_fetch(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    data = await ctx.search.fetch_torrent(
        str(body.get("plugin", "")), str(body.get("link", ""))
    )
    parsed = parse_magnet(data) if isinstance(data, str) else parse_torrent(data)
    return web.json_response(ctx.service.register_parsed(parsed, "url"))


@_need("search", _NO_SEARCH)
async def _search_tabs_list(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    keep = ctx.store.load_settings().search_tabs_max
    return web.json_response({"items": ctx.store.list_search_tabs(keep)})


@_need("search", _NO_SEARCH)
async def _search_tab(request: web.Request) -> web.Response:
    try:
        tab = request.app[CTX].search.tab(request.match_info["id"])
    except JobNotFound as exc:
        return json_error(404, str(exc))
    return web.json_response(tab)


@_need("search", _NO_SEARCH)
async def _search_tab_remove(request: web.Request) -> web.Response:
    try:
        request.app[CTX].search.close_tab(request.match_info["id"])
    except JobNotFound as exc:
        return json_error(404, str(exc))
    return web.json_response({"ok": True})


@_need("search", _NO_SEARCH)
async def _search_tabs_clear(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    ctx.search.close_all_tabs()
    ctx.store.clear_search_tabs()
    return web.json_response({"ok": True})


@_need("search", _NO_SEARCH)
async def _search_saved(request: web.Request) -> web.Response:
    return web.json_response({"items": request.app[CTX].store.list_saved_searches()})


@_need("search", _NO_SEARCH)
async def _search_saved_add(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    query = body.get("query")
    category = body.get("category")
    if not isinstance(query, str) or not isinstance(category, str):
        return json_error(400, "query y category deben ser cadenas de texto.")
    ctx.store.add_saved_search(query, category)
    return web.json_response({"items": ctx.store.list_saved_searches()})


@_need("search", _NO_SEARCH)
async def _search_saved_remove(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    query = body.get("query")
    category = body.get("category")
    if not isinstance(query, str) or not isinstance(category, str):
        return json_error(400, "query y category deben ser cadenas de texto.")
    ctx.store.remove_saved_search(query, category)
    return web.json_response({"items": ctx.store.list_saved_searches()})


# --- RSS ------------------------------------------------------------------

def _feed_with_extra(ctx, feed: dict) -> dict:
    """Feed tal como lo devuelve la API: con `host` (nunca la URL) y extras."""
    data = dict(feed)
    data["host"] = urlsplit(data.pop("url", "")).hostname
    if feed.get("last_checked") is not None:
        data["next_check"] = (
            feed["last_checked"] + feed["interval_min"] * SECONDS_PER_MINUTE
        )
    else:
        data["next_check"] = None
    data["item_count"] = len(ctx.store.feed_items(feed["id"]))
    data["history_count"] = ctx.store.feed_history_count(feed["id"])
    data["unread_count"] = ctx.store.feed_unread_count(feed["id"])
    return data


@_need("rss", _NO_RSS)
async def _rss_feeds(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    return web.json_response(
        {"feeds": [_feed_with_extra(ctx, feed) for feed in ctx.store.list_feeds()]}
    )


@_need("rss", _NO_RSS)
@_store_errors
async def _rss_feed_add(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    url = body.get("url")
    if not isinstance(url, str) or not url.startswith(("http://", "https://")):
        return json_error(400, _BAD_FEED_URL)
    name = body.get("name", "")
    if not isinstance(name, str):
        return json_error(400, "name debe ser una cadena de texto.")
    kind = feed_kind(url)
    settings = dict(FEED_DEFAULTS[kind])
    try:
        settings.update(
            validate_feed_settings(
                {key: body[key] for key in ("max_items", "interval_min") if key in body}
            )
        )
    except ValueError as exc:
        return json_error(400, str(exc))
    feed = ctx.store.add_feed(url, name, kind=kind, **settings)
    return web.json_response(_feed_with_extra(ctx, feed))


@_need("rss", _NO_RSS)
@_store_errors
async def _rss_feeds_order(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    ids = body.get("ids")
    if not isinstance(ids, list) or not all(
        isinstance(item, int) and not isinstance(item, bool) for item in ids
    ):
        return json_error(400, "ids debe ser una lista de números de feed.")
    ctx.store.reorder_feeds(ids)
    return web.json_response(
        {"feeds": [_feed_with_extra(ctx, feed) for feed in ctx.store.list_feeds()]}
    )


@_need("rss", _NO_RSS)
@_store_errors
async def _rss_feed_update(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    fields = {key: body[key] for key in ("name", "enabled") if key in body}
    if "quick_puntual" in body:
        if not isinstance(body["quick_puntual"], bool):
            return json_error(400, "quick_puntual debe ser true o false.")
        fields["quick_puntual"] = body["quick_puntual"]
    try:
        fields.update(
            validate_feed_settings(
                {key: body[key] for key in ("max_items", "interval_min") if key in body}
            )
        )
    except ValueError as exc:
        return json_error(400, str(exc))
    feed_id = int(request.match_info["id"])
    feed = ctx.store.update_feed(feed_id, **fields)
    return web.json_response(_feed_with_extra(ctx, feed))


@_need("rss", _NO_RSS)
async def _rss_feed_refresh(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    feed_id = int(request.match_info["id"])
    feed = next(
        (item for item in ctx.store.list_feeds() if item["id"] == feed_id), None
    )
    if feed is None:
        return json_error(404, f"El feed {feed_id} no está registrado")
    added = await ctx.rss.poll_feed(feed)
    fresh = next(
        (item for item in ctx.store.list_feeds() if item["id"] == feed_id), feed
    )
    return web.json_response({"added": added, "feed": _feed_with_extra(ctx, fresh)})


@_need("rss", _NO_RSS)
async def _rss_feed_delete(request: web.Request) -> web.Response:
    request.app[CTX].store.delete_feed(int(request.match_info["id"]))
    return web.json_response({"ok": True})


@_need("rss", _NO_RSS)
async def _rss_feed_items(request: web.Request) -> web.Response:
    items = request.app[CTX].rss.last_items(int(request.match_info["id"]))
    return web.json_response({"items": items})


def _query_int(
    request: web.Request, name: str, default: int, low: int, high: int
) -> int | None:
    """Entero de la query entre `low` y `high`; None si no vale."""
    raw = request.query.get(name)
    if raw is None:
        return default
    if not raw.isdigit():
        return None
    value = int(raw)
    return value if low <= value <= high else None


@_need("rss", _NO_RSS)
async def _rss_feed_history(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    feed_id = int(request.match_info["id"])
    if not any(feed["id"] == feed_id for feed in ctx.store.list_feeds()):
        return json_error(404, f"El feed {feed_id} no está registrado")
    offset = _query_int(request, "offset", 0, 0, 1_000_000)
    limit = _query_int(request, "limit", 100, 1, 500)
    if offset is None or limit is None:
        return json_error(400, "offset debe ser 0 o más y limit entre 1 y 500.")
    return web.json_response(ctx.rss.history_items(feed_id, offset, limit))


@_need("rss", _NO_RSS)
async def _rss_feed_read(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    feed_id = int(request.match_info["id"])
    if not any(feed["id"] == feed_id for feed in ctx.store.list_feeds()):
        return json_error(404, f"El feed {feed_id} no está registrado")
    body, error = await _json_body(request)
    if error is not None:
        return error
    now = int(time.time())
    if body.get("all") is True:
        return web.json_response({"unread_count": ctx.rss.mark_all_read(feed_id, now)})
    guids = body.get("guids")
    if (
        not isinstance(guids, list)
        or not guids
        or not all(isinstance(guid, str) and guid for guid in guids)
    ):
        return json_error(400, "guids debe ser una lista no vacía de cadenas.")
    return web.json_response(
        {"unread_count": ctx.rss.mark_read(feed_id, guids, now)}
    )


async def _preview(request: web.Request, fetch, missing: str) -> web.Response:
    """Cuerpo con `guid`, descarga por `fetch` y registra el preview.

    `fetch` recibe el guid y devuelve el .torrent (bytes) o el magnet (str);
    `missing` es el mensaje del 404 cuando la versión ya no está en la lista.
    """
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    guid = body.get("guid")
    if not isinstance(guid, str) or not guid:
        return json_error(400, "guid debe ser una cadena de texto.")
    try:
        data = await fetch(guid)
        parsed = parse_magnet(data) if isinstance(data, str) else parse_torrent(data)
    except KeyError:
        return json_error(404, missing)
    except aiohttp.ClientError:
        return json_error(502, "No se pudo descargar el torrent del tracker.")
    except (InspectError, OSError, RuntimeError, TimeoutError) as exc:
        # El enlace lleva la clave privada del tracker: nunca sale en el mensaje.
        return json_error(502, _strip_urls(str(exc)))
    return web.json_response(ctx.service.register_parsed(parsed, "url"))


@_need("rss", _NO_RSS)
async def _rss_feed_fetch(request: web.Request) -> web.Response:
    feed_id = int(request.match_info["id"])
    rss = request.app[CTX].rss
    return await _preview(
        request,
        lambda guid: rss.fetch_item(feed_id, guid),
        "Ese elemento ya no está en el feed; pulsa Comprobar ahora.",
    )


@_need("rss", _NO_RSS)
async def _rss_rules(request: web.Request) -> web.Response:
    return web.json_response({"rules": request.app[CTX].store.list_rules()})


@_need("rss", _NO_RSS)
@_store_errors
async def _rss_rule_add(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    return web.json_response(ctx.store.add_rule(validate_rule(body)))


@_need("rss", _NO_RSS)
@_store_errors
async def _rss_rule_update(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body, error = await _json_body(request)
    if error is not None:
        return error
    rule = validate_rule(body)
    return web.json_response(ctx.store.update_rule(int(request.match_info["id"]), rule))


@_need("rss", _NO_RSS)
async def _rss_rule_delete(request: web.Request) -> web.Response:
    request.app[CTX].store.delete_rule(int(request.match_info["id"]))
    return web.json_response({"ok": True})


@_need("rss", _NO_RSS)
async def _rss_refresh(request: web.Request) -> web.Response:
    return web.json_response({"added": await request.app[CTX].rss.poll_all(force=True)})


# --- catálogo YTS ---------------------------------------------------------

@_need("rss", _NO_RSS)
async def _yts_movies(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    try:
        data = await ctx.rss.browse_yts(request.query)
    except ValueError as exc:
        return json_error(400, str(exc))
    except (aiohttp.ClientError, YtsError, TimeoutError):
        return json_error(502, "No se pudo consultar YTS.")
    return web.json_response(data)


@_need("rss", _NO_RSS)
async def _yts_fetch(request: web.Request) -> web.Response:
    rss = request.app[CTX].rss
    return await _preview(
        request,
        rss.fetch_yts,
        "Esa versión ya no está en la lista; vuelve a buscar.",
    )


# --- ficha de película ----------------------------------------------------

@_need("film", _NO_FILM)
async def _film(request: web.Request) -> web.Response:
    try:
        card = await request.app[CTX].film.get(request.match_info["imdb"])
    except ValueError as exc:
        return json_error(400, str(exc))
    except FilmNotFound as exc:
        return json_error(404, str(exc))
    except FilmUnavailable as exc:
        return json_error(502, str(exc))
    response = web.json_response({"film": card})
    response.headers["Cache-Control"] = "private, max-age=3600"
    return response


# --- montaje --------------------------------------------------------------

def setup(app: web.Application) -> None:
    """Añade a la app las rutas de estadísticas, búsqueda y RSS."""
    app.router.add_get("/api/stats/summary", _stats_summary)
    app.router.add_get("/api/stats/series", _stats_series)
    app.router.add_get("/api/stats/top", _stats_top)

    app.router.add_get("/api/search/plugins", _search_plugins_list)
    app.router.add_post("/api/search/plugins", _search_plugins_install)
    app.router.add_post("/api/search/plugins/update", _search_plugins_update)
    app.router.add_get("/api/search/plugins/{name}/source", _search_plugin_source)
    app.router.add_put("/api/search/plugins/{name}", _search_plugin_edit)
    app.router.add_post("/api/search/plugins/{name}", _search_plugins_toggle)
    app.router.add_delete("/api/search/plugins/{name}", _search_plugins_remove)
    app.router.add_post("/api/search", _search_start)
    app.router.add_get("/api/search/jobs/{job}", _search_job)
    app.router.add_delete("/api/search/jobs/{job}", _search_cancel)
    app.router.add_post("/api/search/fetch", _search_fetch)
    app.router.add_get("/api/search/tabs", _search_tabs_list)
    app.router.add_delete("/api/search/tabs", _search_tabs_clear)
    app.router.add_get("/api/search/tabs/{id}", _search_tab)
    app.router.add_delete("/api/search/tabs/{id}", _search_tab_remove)
    app.router.add_get("/api/search/saved", _search_saved)
    app.router.add_post("/api/search/saved", _search_saved_add)
    app.router.add_delete("/api/search/saved", _search_saved_remove)

    app.router.add_get("/api/rss/feeds", _rss_feeds)
    app.router.add_post("/api/rss/feeds", _rss_feed_add)
    # Antes que /api/rss/feeds/{id}: «order» no es un número de feed.
    app.router.add_post("/api/rss/feeds/order", _rss_feeds_order)
    app.router.add_post("/api/rss/feeds/{id}", _rss_feed_update)
    app.router.add_delete("/api/rss/feeds/{id}", _rss_feed_delete)
    app.router.add_get("/api/rss/feeds/{id}/items", _rss_feed_items)
    app.router.add_get("/api/rss/feeds/{id}/history", _rss_feed_history)
    app.router.add_post("/api/rss/feeds/{id}/read", _rss_feed_read)
    app.router.add_post("/api/rss/feeds/{id}/fetch", _rss_feed_fetch)
    app.router.add_post("/api/rss/feeds/{id}/refresh", _rss_feed_refresh)
    app.router.add_get("/api/rss/rules", _rss_rules)
    app.router.add_post("/api/rss/rules", _rss_rule_add)
    app.router.add_put("/api/rss/rules/{id}", _rss_rule_update)
    app.router.add_delete("/api/rss/rules/{id}", _rss_rule_delete)
    app.router.add_post("/api/rss/refresh", _rss_refresh)

    app.router.add_get("/api/yts/movies", _yts_movies)
    app.router.add_post("/api/yts/fetch", _yts_fetch)

    app.router.add_get("/api/film/{imdb}", _film)
