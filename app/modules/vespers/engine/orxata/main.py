"""Punto de entrada del servicio orxata.

Cablea todos los módulos, lanza las tareas periódicas y el servidor web, y
hace un apagado ordenado. `run` es el arranque real del servicio.
"""

from __future__ import annotations

import asyncio
import logging
import os
import signal
import ssl
import sys
import time
from dataclasses import asdict
from urllib.parse import urlsplit

import aiohttp
from aiohttp import web

from . import __version__, webextra
from .auth import Auth
from .blocklist import parse_blocklist
from .config import Config, ConfigError, load_config
from .engine import Engine, EngineOptions
from .film import FilmLookup
from .imdb import ImdbLookup
from .inspect import parse_magnet, parse_torrent
from .notify import Notifier
from .paths import Paths
from .rss import RssPoller
from .search import PluginManager
from .service import ServiceError, TorrentService
from .stats import Stats
from .store import Store
from .tmdb import TmdbToImdb
from .web import AppContext, create_app
from .ytspage import YtsPageToImdb

logger = logging.getLogger(__name__)

EVENTS_EVERY_S = 0.5
TICK_EVERY_S = 5.0
STATS_EVERY_S = 60.0
BLOCKLIST_EVERY_S = 7 * 86400
BLOCKLIST_RETRY_S = 3600.0
RSS_TICK_S = 60.0
SHUTDOWN_TIMEOUT_S = 5.0

HTTP_TIMEOUT_S = 30.0
MAX_FETCH_BYTES = 50 * 1024 * 1024
# Clave del kv donde se anota el resultado de la última lista de bloqueo.
BLOCKLIST_KEY = "blocklist.info"


def _host(url: str) -> str:
    """Solo el host de una URL: la completa puede llevar la clave de un tracker."""
    return urlsplit(url).hostname or ""


async def _read_body(response, url: str) -> bytes:
    """Comprueba el estado HTTP y lee el cuerpo por trozos con tope de tamaño.

    Los mensajes de error nombran solo el host: nunca la URL completa, que
    puede llevar la clave privada de un tracker.
    """
    if response.status >= 400:
        raise RuntimeError(
            f"Error HTTP {response.status} al descargar de {_host(url)}"
        )
    # read(n) devuelve lo que haya llegado, no el cuerpo entero: se
    # acumula por trozos hasta el final o hasta superar el tope.
    data = bytearray()
    async for chunk in response.content.iter_any():
        data.extend(chunk)
        if len(data) > MAX_FETCH_BYTES:
            raise RuntimeError(
                f"El recurso de {_host(url)} supera el máximo de "
                f"{MAX_FETCH_BYTES} bytes"
            )
    return bytes(data)


async def http_fetch(url: str) -> bytes:
    """Descarga una URL por HTTP con aiohttp, con tope de tamaño y tiempo.

    Los mensajes de error nombran solo el host: nunca la URL completa, que
    puede llevar la clave privada de un tracker.
    """
    timeout = aiohttp.ClientTimeout(total=HTTP_TIMEOUT_S)
    headers = {"User-Agent": f"orxata/{__version__}"}
    async with aiohttp.ClientSession(timeout=timeout, headers=headers) as session:
        async with session.get(url) as response:
            return await _read_body(response, url)


async def http_post_json(url: str, payload: dict, headers: dict) -> bytes:
    """Envía un cuerpo JSON por POST con aiohttp y devuelve la respuesta.

    Mismos topes, tiempo y mensajes de error que http_fetch: solo el host,
    nunca la URL completa.
    """
    timeout = aiohttp.ClientTimeout(total=HTTP_TIMEOUT_S)
    all_headers = {"User-Agent": f"orxata/{__version__}", **headers}
    async with aiohttp.ClientSession(timeout=timeout, headers=all_headers) as session:
        async with session.post(url, json=payload) as response:
            return await _read_body(response, url)


def _mount_ok(config: Config) -> bool:
    """Misma sonda de montaje que usa service: punto de montaje más marcador."""
    return os.path.ismount(config.mount_point) and os.path.exists(config.marker_path)


async def _run_every(action, interval, fallback: float) -> None:
    """Ejecuta `action` en bucle; un fallo se registra y el bucle continúa.

    El intervalo se recalcula tras cada vuelta y, si el cálculo falla, se usa
    `fallback` para que la tarea no muera.
    """
    while True:
        try:
            await action()
            delay = interval() if callable(interval) else interval
        except asyncio.CancelledError:
            raise
        except Exception:
            logger.exception("Fallo en una tarea periódica")
            delay = fallback
        await asyncio.sleep(delay)


async def _safe_async(coro, what: str) -> None:
    """Espera `coro` y registra cualquier fallo sin propagarlo."""
    try:
        await coro
    except Exception:
        logger.exception("Fallo al %s", what)


def _safe_sync(action, what: str) -> None:
    """Ejecuta una llamada síncrona y registra cualquier fallo sin propagarlo."""
    try:
        action()
    except Exception:
        logger.exception("Fallo al %s", what)


def _add_from_rss(service: TorrentService):
    """Devuelve la función que RssPoller usa para añadir un enlace."""

    async def add(link: str, rule: dict) -> None:
        if link.startswith("magnet:"):
            parsed = parse_magnet(link)
        else:
            parsed = parse_torrent(await http_fetch(link))
        preview = service.register_parsed(parsed, "url")
        results = service.add_batch(
            [{"token": preview["token"], "priorities": None}],
            rule["kind"],
            rule.get("share_sub"),
            rule.get("move_to"),
            False,
        )
        if results and results[0]["status"] == "error":
            raise ServiceError(results[0]["message"])

    return add


def _make_refresh_blocklist(service, engine, store):
    """Devuelve la función que descarga y aplica la lista de bloqueo."""

    def apply(data: bytes) -> int:
        result = parse_blocklist(data)
        engine.set_ip_filter(result.ranges)
        return len(result.ranges)

    async def refresh() -> int:
        settings = service.settings()
        if not settings.blocklist_enabled:
            engine.set_ip_filter([])
            return 0
        data = await http_fetch(settings.blocklist_url)
        count = await asyncio.to_thread(apply, data)
        store.kv_set(
            BLOCKLIST_KEY,
            {"ranges": count, "updated_at": int(time.time())},
        )
        return count

    return refresh


async def serve(
    config: Config,
    stop: asyncio.Event,
    engine_options: EngineOptions | None = None,
) -> None:
    """Cablea el servicio y espera en `stop` para apagarlo de forma ordenada."""
    os.makedirs(config.state_dir, exist_ok=True)
    os.makedirs(config.resume_dir, exist_ok=True)
    os.makedirs(config.plugins_dir, exist_ok=True)

    store = Store(config.db_path)
    # Los trabajos de búsqueda no sobreviven a un reinicio: nada queda `running`.
    store.interrupt_search_tabs()
    paths = Paths(config)
    notifier = Notifier(config.ntfy_url)
    engine = Engine(
        engine_options
        or EngineOptions(
            listen_interfaces=f"0.0.0.0:{config.bt_port},[::]:{config.bt_port}",
            connections_limit=config.connections_limit,
            resume_dir=config.resume_dir,
            session_path=config.session_path,
        )
    )
    # Sin montaje no arranca nada a escribir; el primer tick pone la guardia.
    engine.start(paused=not _mount_ok(config))

    service = None
    stats = None
    search = None
    runner = None
    tasks: list[asyncio.Task] = []

    try:
        service = TorrentService(config, store, engine, paths, notifier)
        service.reconcile()
        service.tick()

        auth = Auth(store, config.trusted_networks)
        stats = Stats(store)
        search = PluginManager(
            config.plugins_dir, store, config.search_timeout_s, http_fetch
        )
        imdb = ImdbLookup(store, http_fetch)
        film = FilmLookup(store, http_post_json)
        tmdb = TmdbToImdb(store, http_fetch)
        ytspage = YtsPageToImdb(store, http_fetch)
        rss = RssPoller(
            store,
            http_fetch,
            _add_from_rss(service),
            posters=imdb.get_many,
            tmdb_to_imdb=tmdb.get_many,
            page_to_imdb=ytspage.get_many,
            film=film.get,
            yts_url=config.yts_url,
        )
        refresh_blocklist = _make_refresh_blocklist(service, engine, store)

        def net_status() -> dict:
            info = store.kv_get(BLOCKLIST_KEY) or {}
            data = asdict(engine.net_status())
            data["blocklist_ranges"] = info.get("ranges", 0)
            data["blocklist_updated_at"] = info.get("updated_at")
            return data

        ctx = AppContext(
            config=config,
            store=store,
            auth=auth,
            service=service,
            stats=stats,
            notifier=notifier,
            paths=paths,
            net_status=net_status,
            refresh_blocklist=refresh_blocklist,
            search=search,
            rss=rss,
            film=film,
            version=__version__,
        )
        app = create_app(ctx)
        webextra.setup(app)

        runner = web.AppRunner(app, shutdown_timeout=2.0)
        await runner.setup()
        ssl_context = None
        if config.tls_cert:
            ssl_context = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH)
            ssl_context.load_cert_chain(config.tls_cert, config.tls_key)
        site = web.TCPSite(
            runner, config.web_host, config.web_port, ssl_context=ssl_context
        )
        await site.start()

        async def poll_events() -> None:
            service.handle_events(engine.poll())

        async def tick_service() -> None:
            service.tick()

        async def poll_rss() -> None:
            await rss.poll_all()

        async def sample_stats() -> None:
            stats.sample(*engine.session_totals(), int(time.time()))

        async def refresh_blocklist_if_enabled() -> None:
            if service.settings().blocklist_enabled:
                await refresh_blocklist()

        tasks = [
            asyncio.create_task(
                _run_every(poll_events, EVENTS_EVERY_S, EVENTS_EVERY_S)
            ),
            asyncio.create_task(
                _run_every(tick_service, TICK_EVERY_S, TICK_EVERY_S)
            ),
            asyncio.create_task(
                _run_every(sample_stats, STATS_EVERY_S, STATS_EVERY_S)
            ),
            asyncio.create_task(
                _run_every(poll_rss, RSS_TICK_S, RSS_TICK_S)
            ),
            asyncio.create_task(
                _run_every(
                    refresh_blocklist_if_enabled,
                    BLOCKLIST_EVERY_S,
                    BLOCKLIST_RETRY_S,
                )
            ),
        ]

        await stop.wait()
    finally:
        if runner is not None:
            await _safe_async(runner.cleanup(), "cerrar el servidor web")
        for task in tasks:
            task.cancel()
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        if service is not None:
            await _safe_async(
                service.wait_processing(), "esperar el procesado de películas"
            )
        if search is not None:
            await _safe_async(search.aclose(), "cerrar las búsquedas")
        await _safe_async(notifier.aclose(), "cerrar los avisos")
        if stats is not None:
            _safe_sync(
                lambda: stats.sample(*engine.session_totals(), int(time.time())),
                "muestrear las estadísticas finales",
            )
        _safe_sync(lambda: engine.stop(SHUTDOWN_TIMEOUT_S), "parar el motor")
        _safe_sync(store.close, "cerrar la base de datos")


def run() -> None:
    """Arranca el servicio: carga la configuración, registra las señales y sirve."""
    try:
        config = load_config()
    except ConfigError as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(2)
    logging.basicConfig(
        level=config.log_level, format="%(levelname)s %(name)s: %(message)s"
    )
    stop = asyncio.Event()

    async def _serve() -> None:
        loop = asyncio.get_running_loop()
        for sig in (signal.SIGTERM, signal.SIGINT):
            try:
                loop.add_signal_handler(sig, stop.set)
            except (NotImplementedError, RuntimeError):
                logger.warning("No se pudo registrar la señal %s", sig)
        await serve(config, stop)

    asyncio.run(_serve())
