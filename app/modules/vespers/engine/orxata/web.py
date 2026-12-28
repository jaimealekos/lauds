"""Servidor HTTP aiohttp de orxata: middlewares, estáticos, SSE y rutas de la API.

Convierte las excepciones de dominio en respuestas JSON, aplica la
autenticación de docs/API.md y delega cada ruta en el contexto de la
aplicación. webextra añade sobre esta misma app sus rutas de búsqueda, RSS y
estadísticas.
"""

from __future__ import annotations

import asyncio
import hmac
import json
import logging
import os
import time
import urllib.parse
from dataclasses import dataclass
from typing import Awaitable, Callable

from aiohttp import web

from .auth import SESSION_DAYS, Auth, AuthError
from .config import Config, settings_to_dict
from .film import FilmLookup
from .inspect import InspectError
from .notify import Notifier
from .paths import PathError, Paths
from .rss import RssError, RssPoller
from .search import JobNotFound, PluginManager, SearchError
from .service import NotFound, ServiceError, TorrentService
from .stats import Stats
from .store import Store

logger = logging.getLogger(__name__)

MAX_BODY = 32 * 1024 * 1024
LOGIN_MAX_FAILS = 5
LOGIN_WINDOW_S = 300
SSE_INTERVAL_S = 1.0
SSE_PING_S = 15.0
COOKIE = "orxata_session"
# Tras «Cerrar sesión», el navegador deja de valerse de la IP de confianza hasta volver a entrar.
OUT_COOKIE = "orxata_out"
# Marca de la red de confianza que lleva cada navegador; al cambiar la contraseña deja de coincidir.
TRUST_COOKIE = "orxata_trust"

_STATIC = os.path.join(os.path.dirname(os.path.abspath(__file__)), "static")
_INDEX = os.path.join(_STATIC, "index.html")
_SESSION_MAX_AGE = SESSION_DAYS * 86400
_BAD_BODY = "El cuerpo debe ser JSON válido"
_TOO_MANY = "Demasiados intentos; espera 5 minutos."
_NO_PASSWORD = "Define una contraseña con `orxata passwd` en el servidor"
# Límite de clientes SSE simultáneos; el contrato no fija un nombre público.
_MAX_SSE_CLIENTS = 32
_HTTP_REASONS = {
    400: "Petición inválida.",
    404: "No encontrado.",
    405: "Método no permitido.",
    413: "El cuerpo de la petición es demasiado grande.",
    415: "El contenido debe ser application/json.",
}


@dataclass
class AppContext:
    """Todo lo que las rutas necesitan para atender una petición."""

    config: Config
    store: Store
    auth: Auth
    service: TorrentService
    stats: Stats
    notifier: Notifier
    paths: Paths
    net_status: Callable[[], dict]
    refresh_blocklist: Callable[[], Awaitable[int]]
    search: PluginManager | None = None
    rss: RssPoller | None = None
    film: FilmLookup | None = None
    version: str = "0.1.0"


CTX = web.AppKey("ctx", AppContext)
_LOGIN = web.AppKey("login_fails", dict)
_SSE = web.AppKey("sse_clients", list)
_STOPPING = web.AppKey("stopping", asyncio.Event)


def json_error(status: int, message: str) -> web.Response:
    """Respuesta de error en el formato de docs/API.md."""
    return web.json_response({"error": message}, status=status)


# --- middlewares ----------------------------------------------------------

@web.middleware
async def error_mw(request: web.Request, handler) -> web.StreamResponse:
    """Convierte las excepciones en JSON de error según el contrato."""
    try:
        return await handler(request)
    except web.HTTPException as exc:
        if not request.path.startswith("/api/"):
            raise
        return json_error(exc.status, _HTTP_REASONS.get(exc.status, exc.reason))
    except (NotFound, JobNotFound) as exc:
        return json_error(404, str(exc))
    except SearchError as exc:
        return json_error(400, str(exc))
    except json.JSONDecodeError:
        return json_error(400, _BAD_BODY)
    except (ServiceError, PathError, ValueError, InspectError, AuthError, RssError) as exc:
        return json_error(400, str(exc))
    except Exception as exc:
        logger.exception("Error interno en %s %s", request.method, request.path)
        return json_error(500, f"Error interno: {type(exc).__name__}")


@web.middleware
async def auth_mw(request: web.Request, handler) -> web.StreamResponse:
    """Aplica las reglas de autenticación de docs/API.md."""
    if _is_public(request):
        return await handler(request)
    via = _auth_via(request)
    if via is None:
        return json_error(401, "Sin autenticar.")
    if (
        via == "cookie"
        and request.method != "GET"
        and request.headers.get("X-Orxata-Request") != "1"
    ):
        return json_error(403, "Falta la cabecera X-Orxata-Request.")
    if request.method not in ("GET", "HEAD"):
        token = request.headers.get("X-Orxata-Token")
        token_ok = bool(token) and request.app[CTX].auth.check_token(token)
        origin = request.headers.get("Origin")
        if not token_ok and origin and not _same_origin(request, origin):
            return json_error(403, "Origen no permitido.")
    request["via"] = via
    if via == "trusted":
        request["trust_mark"] = request.app[CTX].auth.trust_mark()
    response = await handler(request)
    if via == "trusted":
        _stamp_trust(request, response)
    return response


def _same_origin(request: web.Request, origin: str) -> bool:
    """True si el `Origin` de la petición coincide con su Host."""
    try:
        netloc = urllib.parse.urlsplit(origin).netloc
    except ValueError:
        return False
    return bool(netloc) and netloc.lower() == (request.host or "").lower()


def _is_public(request: web.Request) -> bool:
    path = request.path
    if path.startswith("/static/"):
        return True
    if path == "/" and request.method in ("GET", "HEAD"):
        return True
    if path == "/api/health" and request.method == "GET":
        return True
    if path == "/api/session" and request.method == "GET":
        return True
    return path == "/api/login" and request.method == "POST"


def _trusted(request: web.Request) -> bool:
    """IP de confianza, salvo que este navegador haya cerrado sesión (OUT_COOKIE) o lleve la
    marca de antes del último cambio de contraseña (TRUST_COOKIE)."""
    auth = request.app[CTX].auth
    if request.cookies.get(OUT_COOKIE) == "1":
        return False
    if not auth.is_trusted(request.remote or ""):
        return False
    if not auth.password_set():
        return True
    mark = request.cookies.get(TRUST_COOKIE)
    return mark is None or hmac.compare_digest(mark.encode(), auth.trust_mark().encode())


def _secure(request: web.Request) -> bool:
    config = request.app[CTX].config
    return bool(config.tls_cert and config.tls_key)


def _stamp_trust(request: web.Request, response: web.StreamResponse) -> None:
    """Pone la marca de confianza al navegador que entra por IP de confianza sin llevarla."""
    auth = request.app[CTX].auth
    if response.prepared or not auth.password_set():
        return
    mark = auth.trust_mark()
    if request.cookies.get(TRUST_COOKIE) != mark:
        response.set_cookie(
            TRUST_COOKIE, mark, httponly=True, samesite="Strict",
            max_age=10 * 365 * 86400, secure=_secure(request),
        )


def _auth_via(request: web.Request) -> str | None:
    ctx = request.app[CTX]
    if _trusted(request):
        return "trusted"
    if ctx.auth.check_token(request.headers.get("X-Orxata-Token")):
        return "token"
    if ctx.auth.valid_session(request.cookies.get(COOKIE)):
        return "cookie"
    return None


# --- cuerpo de la petición ------------------------------------------------

async def _json_body(request: web.Request) -> dict:
    """Cuerpo JSON obligatoriamente objeto; un cuerpo inválido lanza excepción."""
    if request.content_type != "application/json":
        raise web.HTTPUnsupportedMediaType()
    data = await request.json()
    if not isinstance(data, dict):
        raise ValueError(_BAD_BODY)
    return data


def _require_bool(value, name: str) -> bool:
    if not isinstance(value, bool):
        raise ValueError(f"{name} debe ser true o false.")
    return value


def _require_str(value, name: str) -> str:
    if not isinstance(value, str):
        raise ValueError(f"{name} debe ser texto.")
    return value


def _require_str_list(value, name: str) -> list[str]:
    if not isinstance(value, list) or any(not isinstance(item, str) for item in value):
        raise ValueError(f"{name} debe ser una lista de textos.")
    return value


def _require_int_list(value, name: str) -> list[int]:
    if not isinstance(value, list) or any(
        isinstance(item, bool) or not isinstance(item, int) for item in value
    ):
        raise ValueError(f"{name} debe ser una lista de enteros.")
    return value


async def _read_part(part, total: int) -> tuple[bytes, int]:
    """Lee una parte por trozos y controla el tamaño de la parte y del total."""
    chunks: list[bytes] = []
    size = 0
    while True:
        chunk = await part.read_chunk()
        if not chunk:
            break
        size += len(chunk)
        total += len(chunk)
        if size > MAX_BODY or total > MAX_BODY:
            raise web.HTTPRequestEntityTooLarge(MAX_BODY, max(size, total))
        chunks.append(chunk)
    return b"".join(chunks), total


async def _multipart(request: web.Request) -> tuple[list[tuple[str, bytes]], dict[str, str]]:
    """Lee las partes `file` (bytes y nombre) y los campos de texto."""
    if not (request.content_type or "").startswith("multipart/"):
        raise ValueError("La petición debe ser multipart/form-data.")
    files: list[tuple[str, bytes]] = []
    fields: dict[str, str] = {}
    total = 0
    reader = await request.multipart()
    async for part in reader:
        if part.name == "file":
            data, total = await _read_part(part, total)
            files.append((part.filename or "", data))
        else:
            text = await part.text()
            total += len(text.encode("utf-8"))
            if total > MAX_BODY:
                raise web.HTTPRequestEntityTooLarge(MAX_BODY, total)
            if part.name == "magnets":
                fields["magnets"] = fields.get("magnets", "") + text + "\n"
            else:
                fields[part.name] = text
    return files, fields


# --- sesión y acceso ------------------------------------------------------

async def _health(request: web.Request) -> web.Response:
    return web.json_response({"ok": True, "version": request.app[CTX].version})


async def _session(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    trusted = _trusted(request)
    response = web.json_response(
        {
            "authenticated": _auth_via(request) is not None,
            "trusted": trusted,
            "password_set": ctx.auth.password_set(),
        }
    )
    if trusted:
        _stamp_trust(request, response)
    return response


async def _login(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    remote = request.remote or ""
    fails: dict[str, list[float]] = request.app[_LOGIN]
    now = time.monotonic()
    recent = [moment for moment in fails.get(remote, []) if now - moment < LOGIN_WINDOW_S]
    if recent:
        fails[remote] = recent
    else:
        fails.pop(remote, None)
    if len(recent) >= LOGIN_MAX_FAILS:
        return json_error(429, _TOO_MANY)
    if not ctx.auth.password_set():
        return json_error(409, _NO_PASSWORD)
    body = await _json_body(request)
    if not ctx.auth.check_password(str(body.get("password", ""))):
        recent.append(now)
        fails[remote] = recent
        return json_error(401, "Contraseña incorrecta.")
    fails.pop(remote, None)
    response = web.json_response({"ok": True})
    response.set_cookie(
        COOKIE,
        ctx.auth.new_session(),
        httponly=True,
        samesite="Strict",
        max_age=_SESSION_MAX_AGE,
        secure=bool(ctx.config.tls_cert and ctx.config.tls_key),
    )
    response.del_cookie(OUT_COOKIE)
    _stamp_trust(request, response)
    return response


async def _logout(request: web.Request) -> web.Response:
    """Borra la sesión y, si hay contraseña, marca el navegador para que la IP de confianza no le valga."""
    ctx = request.app[CTX]
    response = web.json_response({"ok": True})
    response.del_cookie(COOKIE)
    if ctx.auth.password_set():
        response.set_cookie(
            OUT_COOKIE,
            "1",
            httponly=True,
            samesite="Strict",
            max_age=10 * 365 * 86400,
            secure=bool(ctx.config.tls_cert and ctx.config.tls_key),
        )
    return response


async def _password(request: web.Request) -> web.Response:
    """Cambia la contraseña y cierra todas las sesiones: las cookies firmadas y las marcas de la
    red de confianza dejan de valer. Quien la cambia sale también, venga por donde venga."""
    body = await _json_body(request)
    request.app[CTX].auth.set_password(str(body.get("password", "")))
    response = web.json_response({"ok": True, "relogin": True})
    response.del_cookie(COOKIE)
    response.del_cookie(TRUST_COOKIE)
    response.set_cookie(
        OUT_COOKIE, "1", httponly=True, samesite="Strict",
        max_age=10 * 365 * 86400, secure=_secure(request),
    )
    return response


async def _token(request: web.Request) -> web.Response:
    return web.json_response({"token": request.app[CTX].auth.api_token()})


async def _rotate_token(request: web.Request) -> web.Response:
    return web.json_response({"token": request.app[CTX].auth.rotate_token()})


# --- estado y torrents ----------------------------------------------------

async def _state(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    return web.json_response(
        {"torrents": ctx.service.views(), "global": ctx.service.global_view()}
    )


async def _torrent(request: web.Request) -> web.Response:
    return web.json_response(
        request.app[CTX].service.details(request.match_info["id"])
    )


async def _torrent_action(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    getattr(ctx.service, request.match_info["action"])(request.match_info["id"])
    return web.json_response({"ok": True})


async def _process(request: web.Request) -> web.Response:
    body = await _json_body(request)
    ids = _require_str_list(body.get("ids"), "ids")
    if not ids:
        raise ValueError("ids debe tener al menos un elemento.")
    destination = body.get("destination")
    if isinstance(destination, bool) or not isinstance(destination, int):
        raise ValueError("Elige un destino.")
    years = body.get("years")
    if years is None:
        years = {}
    if not isinstance(years, dict) or any(
        isinstance(year, bool) or not isinstance(year, int) for year in years.values()
    ):
        raise ValueError("Año no válido.")
    results = request.app[CTX].service.process_enqueue(ids, destination, years)
    return web.json_response({"results": results})


async def _destinations(request: web.Request) -> web.Response:
    return web.json_response(
        {"destinations": request.app[CTX].service.list_destinations()}
    )


async def _add_destination(request: web.Request) -> web.Response:
    body = await _json_body(request)
    dest = await request.app[CTX].service.add_destination(body)
    return web.json_response(dest, status=201)


async def _update_destination(request: web.Request) -> web.Response:
    body = await _json_body(request)
    dest = await request.app[CTX].service.update_destination(
        _destination_id(request), body
    )
    return web.json_response(dest)


async def _remove_destination(request: web.Request) -> web.Response:
    result = await request.app[CTX].service.remove_destination(_destination_id(request))
    return web.json_response(result)


def _destination_id(request: web.Request) -> int:
    try:
        return int(request.match_info["id"])
    except ValueError as exc:
        raise NotFound("No encontrado.") from exc


async def _process_force(request: web.Request) -> web.Response:
    body = await _json_body(request)
    ids = _require_str_list(body.get("ids"), "ids")
    if not ids:
        raise ValueError("ids debe tener al menos un elemento.")
    results = request.app[CTX].service.process_force(ids)
    return web.json_response({"results": results})


async def _delete_torrent(request: web.Request) -> web.Response:
    delete_files = request.query.get("files", "0") == "1"
    request.app[CTX].service.remove(request.match_info["id"], delete_files)
    return web.json_response({"ok": True})


async def _set_files(request: web.Request) -> web.Response:
    body = await _json_body(request)
    priorities = _require_int_list(body.get("priorities"), "priorities")
    request.app[CTX].service.set_file_priorities(request.match_info["id"], priorities)
    return web.json_response({"ok": True})


async def _bulk(request: web.Request) -> web.Response:
    body = await _json_body(request)
    ids = _require_str_list(body.get("ids", []), "ids")
    action = _require_str(body.get("action"), "action")
    results = request.app[CTX].service.bulk(ids, action)
    return web.json_response({"results": results})


# --- alta -----------------------------------------------------------------

async def _inspect(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    files, fields = await _multipart(request)
    items, errors = ctx.service.inspect_files(files)
    magnet_items, magnet_errors = ctx.service.inspect_magnets(fields.get("magnets", ""))
    return web.json_response({"items": items + magnet_items, "errors": errors + magnet_errors})


async def _inspect_token(request: web.Request) -> web.Response:
    return web.json_response(
        request.app[CTX].service.get_pending(request.match_info["token"])
    )


async def _add(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    body = await _json_body(request)
    items = body.get("items")
    if not isinstance(items, list) or not items:
        raise ValueError("items debe ser una lista no vacía.")
    paused = _require_bool(body.get("paused", False), "paused")
    results = ctx.service.add_batch(
        items,
        body.get("kind"),
        body.get("share_sub"),
        body.get("move_to"),
        paused,
    )
    return web.json_response({"results": results})


async def _add_direct(request: web.Request) -> web.Response:
    ctx = request.app[CTX]
    files, fields = await _multipart(request)
    results = ctx.service.add_direct(
        files,
        fields.get("magnets", ""),
        fields.get("kind"),
        fields.get("share_sub"),
        fields.get("move_to"),
    )
    return web.json_response({"results": results})


# --- carpetas -------------------------------------------------------------

async def _share_subs(request: web.Request) -> web.Response:
    return web.json_response({"subs": request.app[CTX].service.share_subs()})


async def _create_share_sub(request: web.Request) -> web.Response:
    body = await _json_body(request)
    return web.json_response(
        request.app[CTX].service.create_share_sub(str(body.get("name", "")))
    )


async def _dirs(request: web.Request) -> web.Response:
    path = request.query.get("path") or None
    return web.json_response(request.app[CTX].paths.list_dir(path))


async def _mkdir(request: web.Request) -> web.Response:
    body = await _json_body(request)
    parent = _require_str(body.get("parent"), "parent")
    name = _require_str(body.get("name"), "name")
    path = request.app[CTX].paths.make_dir(parent, name)
    return web.json_response({"path": path})


async def _places(request: web.Request) -> web.Response:
    return web.json_response(request.app[CTX].service.places())


async def _favorite(request: web.Request) -> web.Response:
    body = await _json_body(request)
    favorite = _require_bool(body.get("favorite"), "favorite")
    out = request.app[CTX].service.set_favorite(body.get("path"), favorite)
    return web.json_response(out)


# --- ajustes, red y avisos ------------------------------------------------

async def _get_settings(request: web.Request) -> web.Response:
    return web.json_response(settings_to_dict(request.app[CTX].service.settings()))


async def _put_settings(request: web.Request) -> web.Response:
    body = await _json_body(request)
    updated = request.app[CTX].service.update_settings(body)
    return web.json_response(settings_to_dict(updated))


async def _net(request: web.Request) -> web.Response:
    return web.json_response(request.app[CTX].net_status())


async def _refresh_blocklist(request: web.Request) -> web.Response:
    ranges = await request.app[CTX].refresh_blocklist()
    return web.json_response({"ranges": ranges})


async def _notifications(request: web.Request) -> web.Response:
    raw = request.query.get("since", "0")
    try:
        since = int(raw)
    except ValueError:
        raise ValueError("since debe ser un número entero.") from None
    ctx = request.app[CTX]
    items = [notice.to_dict() for notice in ctx.notifier.since(since)]
    return web.json_response({"last_id": ctx.notifier.last_id, "items": items})


# --- SSE ------------------------------------------------------------------

def _still_authenticated(request: web.Request) -> bool:
    """Un SSE se corta si su sesión deja de valer (p. ej., cambio de contraseña)."""
    auth = request.app[CTX].auth
    via = request.get("via")
    if via == "cookie":
        return auth.valid_session(request.cookies.get(COOKIE))
    if via == "trusted":
        return _trusted(request) and request.get("trust_mark") == auth.trust_mark()
    return True


def _event(name: str, data: dict) -> bytes:
    payload = json.dumps(data, ensure_ascii=False, separators=(",", ":"))
    return f"event: {name}\ndata: {payload}\n\n".encode("utf-8")


async def _events(request: web.Request) -> web.StreamResponse:
    ctx = request.app[CTX]
    app = request.app
    clients = app[_SSE]
    if clients[0] >= _MAX_SSE_CLIENTS:
        return json_error(503, "Demasiados clientes SSE conectados.")
    clients[0] += 1
    queue = None
    try:
        response = web.StreamResponse(
            headers={
                "Content-Type": "text/event-stream",
                "Cache-Control": "no-cache",
                "X-Accel-Buffering": "no",
            }
        )
        await response.prepare(request)
        queue = ctx.notifier.subscribe()
        loop = asyncio.get_running_loop()
        last_delta = loop.time()
        last_ping = loop.time()
        views = ctx.service.views()
        last = {view["id"]: view for view in views}
        try:
            await response.write(
                _event("full", {"torrents": views, "global": ctx.service.global_view()})
            )
            while not app[_STOPPING].is_set():
                timeout = SSE_INTERVAL_S - (loop.time() - last_delta)
                notice = None
                if timeout > 0:
                    try:
                        notice = await asyncio.wait_for(queue.get(), timeout)
                    except asyncio.TimeoutError:
                        notice = None
                if app[_STOPPING].is_set():
                    break
                if notice is not None:
                    await response.write(_event("notice", notice.to_dict()))
                now = loop.time()
                if not _still_authenticated(request):
                    break
                if now - last_delta >= SSE_INTERVAL_S:
                    current = {view["id"]: view for view in ctx.service.views()}
                    upsert = [
                        view for key, view in current.items() if last.get(key) != view
                    ]
                    removed = [key for key in last if key not in current]
                    await response.write(
                        _event(
                            "delta",
                            {
                                "upsert": upsert,
                                "removed": removed,
                                "global": ctx.service.global_view(),
                            },
                        )
                    )
                    last = current
                    last_delta = now
                if now - last_ping >= SSE_PING_S:
                    await response.write(b": ping\n\n")
                    last_ping = now
        except ConnectionResetError:
            pass
        return response
    finally:
        if queue is not None:
            ctx.notifier.unsubscribe(queue)
        clients[0] -= 1


# --- montaje --------------------------------------------------------------

async def _index(request: web.Request) -> web.Response:
    response = web.FileResponse(_INDEX)
    response.headers["Cache-Control"] = "no-cache"
    return response


def _add_routes(app: web.Application) -> None:
    app.router.add_get("/api/health", _health)
    app.router.add_get("/api/session", _session)
    app.router.add_post("/api/login", _login)
    app.router.add_post("/api/logout", _logout)
    app.router.add_post("/api/password", _password)
    app.router.add_get("/api/token", _token)
    app.router.add_post("/api/token/rotate", _rotate_token)

    app.router.add_get("/api/state", _state)
    app.router.add_get("/api/events", _events)
    app.router.add_get("/api/torrents/{id}", _torrent)
    app.router.add_post(
        "/api/torrents/{id}/{action:pause|resume|recheck|reannounce}", _torrent_action
    )
    app.router.add_post("/api/process", _process)
    app.router.add_post("/api/process/force", _process_force)
    app.router.add_get("/api/destinations", _destinations)
    app.router.add_post("/api/destinations", _add_destination)
    app.router.add_put("/api/destinations/{id}", _update_destination)
    app.router.add_delete("/api/destinations/{id}", _remove_destination)
    app.router.add_delete("/api/torrents/{id}", _delete_torrent)
    app.router.add_post("/api/torrents/{id}/files", _set_files)
    app.router.add_post("/api/torrents/bulk", _bulk)

    app.router.add_post("/api/inspect", _inspect)
    app.router.add_get("/api/inspect/{token}", _inspect_token)
    app.router.add_post("/api/add", _add)
    app.router.add_post("/api/add-direct", _add_direct)

    app.router.add_get("/api/share-subs", _share_subs)
    app.router.add_post("/api/share-subs", _create_share_sub)
    app.router.add_get("/api/dirs", _dirs)
    app.router.add_post("/api/dirs/mkdir", _mkdir)
    app.router.add_get("/api/dirs/places", _places)
    app.router.add_post("/api/dirs/favorites", _favorite)

    app.router.add_get("/api/settings", _get_settings)
    app.router.add_put("/api/settings", _put_settings)
    app.router.add_get("/api/net", _net)
    app.router.add_post("/api/blocklist/refresh", _refresh_blocklist)
    app.router.add_get("/api/notifications", _notifications)


async def _static_revalidate(request: web.Request, response: web.StreamResponse) -> None:
    """Obliga al navegador a revalidar los estáticos (ETag) para no servir versiones viejas tras desplegar."""
    if request.path.startswith("/static/"):
        response.headers["Cache-Control"] = "no-cache"


async def _mark_stopping(app: web.Application) -> None:
    """Avisa a los SSE de que la aplicación se está cerrando."""
    app[_STOPPING].set()


def create_app(ctx: AppContext) -> web.Application:
    """Crea la aplicación con los middlewares, las rutas y los estáticos."""
    app = web.Application(
        client_max_size=MAX_BODY, middlewares=[error_mw, auth_mw]
    )
    app[CTX] = ctx
    app[_LOGIN] = {}
    app[_SSE] = [0]
    app[_STOPPING] = asyncio.Event()
    app.on_shutdown.append(_mark_stopping)
    _add_routes(app)
    app.router.add_get("/", _index)
    app.router.add_static("/static/", _STATIC)
    app.on_response_prepare.append(_static_revalidate)
    return app
