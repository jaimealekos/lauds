"""Gestión de plugins nova2 y ejecución de búsquedas en paralelo."""

from __future__ import annotations

import asyncio
import base64
import binascii
import json
import logging
import os
import sys
import tempfile
import time
import uuid
import urllib.parse
from typing import Awaitable, Callable

from orxata.store import Store

CATEGORIES = (
    "all",
    "anime",
    "books",
    "games",
    "movies",
    "music",
    "pictures",
    "software",
    "tv",
)
MAX_PLUGIN_BYTES = 512 * 1024
JOB_TTL_S = 1800
MAX_RESULTS_PER_PLUGIN = 500

_RESERVED_NAMES = ("helpers", "novaprinter")
_UNSET = object()
_ERROR_EXCERPT = 500
_RUNNER_MODULE = "orxata.search.runner"
_PROJECT_ROOT = os.path.dirname(
    os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
)

logger = logging.getLogger(__name__)

Fetch = Callable[[str], Awaitable[bytes]]


class SearchError(Exception):
    """Error de gestión de plugins o de ejecución de búsquedas."""


class JobNotFound(SearchError):
    """El trabajo de búsqueda pedido no existe."""


def _excerpt(text: str) -> str:
    """Recorta la salida de error del runner al máximo contractual."""
    return text.strip()[:_ERROR_EXCERPT]


def _first_line(text: str) -> str:
    """Devuelve la primera línea no vacía de un texto."""
    for line in text.splitlines():
        if line.strip():
            return line.strip()
    return ""


def _is_int(value) -> bool:
    """True para enteros reales; excluye bool, que es subclase de int."""
    return isinstance(value, int) and not isinstance(value, bool)


def _clean_source_url(value: str | None) -> str | None:
    """Cadena vacía o None significan «sin URL de origen»."""
    return None if value in (None, "") else value


def _btih(link: str) -> str | None:
    """Extrae el btih en minúsculas de un magnet, o None si no lo hay."""
    if not link.lower().startswith("magnet:"):
        return None
    params = urllib.parse.parse_qs(urllib.parse.urlparse(link).query)
    for xt in params.get("xt", []):
        if xt.lower().startswith("urn:btih:"):
            value = xt[len("urn:btih:") :]
            if len(value) == 32:
                try:
                    return base64.b32decode(value.upper()).hex().lower()
                except binascii.Error:
                    # btih base32 ilegible: no hay clave de fusión fiable
                    return None
            return value.lower()
    return None


def _result_key(item: dict) -> tuple:
    """Clave de fusión de un resultado: btih del magnet o nombre y tamaño."""
    digest = _btih(str(item.get("link", "")))
    if digest:
        return ("btih", digest)
    return ("name", str(item.get("name", "")).lower().strip(), item.get("size", 0))


def _merge_results(results: list[dict], plugin: str, items: list[dict]) -> None:
    """Fusiona los resultados de un plugin, quedándose con el de más seeds."""
    index = {_result_key(item): pos for pos, item in enumerate(results)}
    for raw in items:
        item = dict(raw)
        item["plugin"] = plugin
        sources = list(item.get("sources") or [])
        if plugin not in sources:
            sources.append(plugin)
        item["sources"] = sources
        key = _result_key(item)
        if key in index:
            current = results[index[key]]
            merged = list(current.get("sources") or [])
            for source in sources:
                if source not in merged:
                    merged.append(source)
            if item.get("seeds", -1) > current.get("seeds", -1):
                item["sources"] = merged
                results[index[key]] = item
            else:
                current["sources"] = merged
        else:
            index[key] = len(results)
            results.append(item)
    results.sort(key=lambda r: r.get("seeds", -1), reverse=True)


def _parse_results(text: str) -> list[dict]:
    """Normaliza la salida del runner y descarta las líneas con tipos inválidos."""
    results = []
    for line in text.splitlines():
        line = line.strip()
        if not line:
            continue
        try:
            item = json.loads(line)
        except json.JSONDecodeError:
            continue
        if not isinstance(item, dict):
            continue
        if not isinstance(item.get("link"), str):
            continue
        if not isinstance(item.get("name"), str):
            continue
        if not _is_int(item.get("size")):
            continue
        if not _is_int(item.get("seeds")):
            continue
        results.append(
            {
                "name": item["name"],
                "link": item["link"],
                "size": item["size"],
                "seeds": item["seeds"],
                "leech": item["leech"] if _is_int(item.get("leech")) else -1,
                "engine_url": (
                    item["engine_url"]
                    if isinstance(item.get("engine_url"), str)
                    else ""
                ),
                "desc_link": (
                    item["desc_link"]
                    if isinstance(item.get("desc_link"), str)
                    else None
                ),
                "pub_date": item["pub_date"] if _is_int(item.get("pub_date")) else None,
            }
        )
    return results


class PluginManager:
    """Instala, consulta y ejecuta plugins de búsqueda nova2."""

    def __init__(
        self,
        plugins_dir: str,
        store: Store,
        timeout_s: int,
        fetch: Fetch,
        python: str = sys.executable,
    ):
        self._plugins_dir = plugins_dir
        self._store = store
        self._timeout_s = timeout_s
        self._fetch = fetch
        self._python = python
        self._info_cache: dict[str, tuple[int, dict]] = {}
        self._jobs: dict[str, dict] = {}
        os.makedirs(plugins_dir, exist_ok=True)

    # plugins

    async def list_plugins(self) -> list[dict]:
        """Lista los plugins instalados; uno roto no impide listar el resto."""
        names = self._installed_names()
        infos = await asyncio.gather(*(self._plugin_info(name) for name in names))
        plugins = []
        for name, info in zip(names, infos):
            if info is None:
                continue
            state = self._store.get_plugin_state(name)
            enabled = True if state is None else bool(state["enabled"])
            source_url = None if state is None else state["source_url"]
            plugins.append({**info, "enabled": enabled, "source_url": source_url})
        return plugins

    async def install_bytes(
        self, filename: str, data: bytes, source_url: str | None = None
    ) -> dict:
        """Instala un plugin desde sus bytes y lo valida con el runner."""
        name = self._validate_filename(filename)
        if len(data) > MAX_PLUGIN_BYTES:
            raise SearchError(
                f"El plugin {filename} supera el tamaño máximo de "
                f"{MAX_PLUGIN_BYTES} bytes"
            )
        try:
            source = data.decode("utf-8")
        except UnicodeDecodeError as exc:
            raise SearchError(f"El plugin {filename} no es UTF-8 válido: {exc}") from exc
        try:
            compile(source, filename, "exec")
        except SyntaxError as exc:
            raise SearchError(f"El plugin {filename} no compila: {exc}") from exc

        path = self._path(name)
        previous = None
        if os.path.exists(path):
            with open(path, "rb") as fh:
                previous = fh.read()
        self._atomic_write(path, data)
        try:
            base = await self._load_info(name)
        except Exception:
            self._restore(path, previous)
            raise
        info = {**base, "error": None}
        self._info_cache[name] = (os.stat(path).st_mtime_ns, info)
        self._store.set_plugin_state(name, True, source_url)
        return {**info, "enabled": True, "source_url": source_url}

    async def install_url(self, url: str) -> dict:
        """Descarga un plugin de una URL y lo instala."""
        data = await self._fetch(url)
        filename = os.path.basename(urllib.parse.urlparse(url).path)
        if not filename:
            raise SearchError(f"La URL no incluye el nombre del plugin: {url}")
        return await self.install_bytes(filename, data, url)

    async def get_source(self, name: str) -> str:
        """Devuelve el código UTF-8 del plugin instalado."""
        if name not in self._installed_names():
            raise SearchError(f"Plugin desconocido: {name}")
        with open(self._path(name), "r", encoding="utf-8") as fh:
            return fh.read()

    async def edit(
        self, name: str, source: str | None = None, source_url=_UNSET
    ) -> dict:
        """Reemplaza código y/o origen conservando el estado de activación."""
        if name not in self._installed_names():
            raise SearchError(f"Plugin desconocido: {name}")
        state = self._store.get_plugin_state(name)
        enabled = True if state is None else bool(state["enabled"])
        previous_url = None if state is None else state["source_url"]
        if source is not None:
            await self.install_bytes(f"{name}.py", source.encode("utf-8"))
        url = previous_url if source_url is _UNSET else _clean_source_url(source_url)
        self._store.set_plugin_state(name, enabled, url)
        info = await self._plugin_info(name)
        if info is None:
            raise SearchError(f"Plugin desconocido: {name}")
        return {**info, "enabled": enabled, "source_url": url}

    def is_installed(self, name: str) -> bool:
        """True si hay un fichero <name>.py instalado, cargue o no."""
        return name in self._installed_names()

    async def uninstall(self, name: str) -> None:
        """Borra el plugin instalado y su estado."""
        if name not in self._installed_names():
            raise SearchError(f"Plugin desconocido: {name}")
        path = self._path(name)
        if os.path.exists(path):
            os.remove(path)
        self._info_cache.pop(name, None)
        self._store.delete_plugin_state(name)

    async def set_enabled(self, name: str, enabled: bool) -> dict:
        """Activa o desactiva un plugin manteniendo su origen."""
        if name not in self._installed_names():
            raise SearchError(f"Plugin desconocido: {name}")
        state = self._store.get_plugin_state(name)
        source_url = None if state is None else state["source_url"]
        self._store.set_plugin_state(name, enabled, source_url)
        info = await self._plugin_info(name)
        if info is None:
            info = {
                "name": name,
                "display_name": name,
                "url": "",
                "categories": [],
                "version": None,
                "error": "Plugin no disponible",
            }
        return {**info, "enabled": bool(enabled), "source_url": source_url}

    async def update_all(self) -> dict:
        """Vuelve a descargar los plugins que tienen source_url."""
        updated = []
        errors = []
        for name in self._installed_names():
            state = self._store.get_plugin_state(name)
            if not state or not state.get("source_url"):
                continue
            url = state["source_url"]
            enabled = bool(state["enabled"])
            try:
                data = await self._fetch(url)
                await self.install_bytes(f"{name}.py", data, url)
                self._store.set_plugin_state(name, enabled, url)
                updated.append(name)
            except Exception as exc:  # el error de un plugin no aborta el resto
                errors.append({"name": name, "message": str(exc)})
        return {"updated": updated, "errors": errors}

    # búsquedas

    def start_search(
        self, query: str, category: str, plugins: list[str] | None, keep: int
    ) -> str:
        """Crea un trabajo de búsqueda, guarda su pestaña y lanza una tarea por plugin."""
        query = query.strip()
        if not query:
            raise SearchError("Búsqueda vacía")
        if category not in CATEGORIES:
            raise SearchError(f"Categoría no válida: {category}")
        self._purge_jobs()
        installed = self._installed_names()
        if plugins is None:
            selected = [name for name in installed if self._is_enabled(name)]
        else:
            selected = [name for name in plugins if name in installed]

        job_id = uuid.uuid4().hex
        job = {
            "id": job_id,
            "query": query,
            "category": category,
            "plugins": None if plugins is None else list(plugins),
            "at": int(time.time()),
            "status": "running" if selected else "done",
            "results": [],
            "engines": {name: "running" for name in selected},
            "_tasks": [],
            "_created": time.time(),
        }
        self._jobs[job_id] = job
        self._add_tab(job, keep)
        loop = asyncio.get_running_loop()
        for name in selected:
            job["_tasks"].append(loop.create_task(self._run_search(job_id, name)))
        return job_id

    def job(self, job_id: str) -> dict:
        """Devuelve el estado público de un trabajo de búsqueda."""
        job = self._jobs.get(job_id)
        if job is None:
            raise JobNotFound(f"Trabajo desconocido: {job_id}")
        return {
            "job": job["id"],
            "query": job["query"],
            "status": job["status"],
            "engines": dict(job["engines"]),
            "results": job["results"],
        }

    def tab(self, tab_id: str) -> dict:
        """Estado de la pestaña: el vivo si el trabajo sigue en memoria, si no el guardado."""
        job = self._jobs.get(tab_id)
        if job is not None:
            return {
                "id": job["id"],
                "query": job["query"],
                "category": job["category"],
                "plugins": job["plugins"],
                "at": job["at"],
                "status": job["status"],
                "engines": dict(job["engines"]),
                "results": list(job["results"]),
            }
        stored = self._store.get_search_tab(tab_id)
        if stored is None:
            raise JobNotFound(f"Trabajo desconocido: {tab_id}")
        return stored

    def cancel(self, job_id: str) -> None:
        """Cancela un trabajo y sus subprocesos."""
        job = self._jobs.get(job_id)
        if job is None:
            raise JobNotFound(f"Trabajo desconocido: {job_id}")
        for task in job["_tasks"]:
            task.cancel()
        job["status"] = "cancelled"
        for name, status in job["engines"].items():
            if status == "running":
                job["engines"][name] = "cancelled"
        self._update_tab(job)

    def close_tab(self, tab_id: str) -> None:
        """Cancela el trabajo si corre y borra la pestaña."""
        job = self._jobs.pop(tab_id, None)
        if job is not None:
            for task in job["_tasks"]:
                task.cancel()
            self._store.remove_search_tab(tab_id)
            return
        if not self._store.remove_search_tab(tab_id):
            raise JobNotFound(f"Trabajo desconocido: {tab_id}")

    def close_all_tabs(self) -> None:
        """Cancela los trabajos vivos y los olvida."""
        for job in self._jobs.values():
            for task in job["_tasks"]:
                task.cancel()
        self._jobs.clear()

    async def fetch_torrent(self, plugin: str, link: str) -> bytes | str:
        """Devuelve los bytes del .torrent o el texto magnet."""
        if link.startswith("magnet:"):
            return link
        if plugin not in self._installed_names():
            raise SearchError(f"Plugin desconocido: {plugin}")
        try:
            code, out, err = await self._run_runner(
                [self._plugins_dir, "download", plugin, link], self._timeout_s
            )
        except asyncio.TimeoutError as exc:
            raise SearchError("No se pudo descargar el torrent: tiempo agotado") from exc
        if code != 0:
            detail = _first_line(err) or f"código de salida {code}"
            raise SearchError(f"No se pudo descargar el torrent: {detail}")
        lines = [line for line in out.splitlines() if line.strip()]
        if not lines:
            raise SearchError(
                "No se pudo descargar el torrent: el plugin no devolvió ninguna ruta"
            )
        printed = lines[-1].strip()
        if printed.startswith("magnet:"):
            return printed
        parts = printed.rsplit(" ", 1)
        if len(parts) != 2:
            raise SearchError(
                f"No se pudo descargar el torrent: salida no válida: {printed}"
            )
        path = parts[0]
        try:
            with open(path, "rb") as fh:
                data = fh.read()
        except OSError as exc:
            raise SearchError(f"No se pudo descargar el torrent: {exc}") from exc
        finally:
            try:
                os.remove(path)
            except OSError:
                pass
        return data

    async def aclose(self) -> None:
        """Cancela los trabajos en marcha y espera a que terminen."""
        tasks = []
        for job in self._jobs.values():
            tasks.extend(job.get("_tasks", []))
        for task in tasks:
            task.cancel()
        if tasks:
            await asyncio.gather(*tasks, return_exceptions=True)
        self._jobs.clear()

    # interno

    async def _run_search(self, job_id: str, name: str) -> None:
        job = self._jobs.get(job_id)
        if job is None:
            return
        args = [self._plugins_dir, "search", name, job["category"], job["query"]]
        try:
            capped, code, lines, err = await self._stream_search(args)
            text = b"".join(lines).decode("utf-8", "replace")
            if capped:
                _merge_results(job["results"], name, _parse_results(text))
                status = "done"
            elif code != 0:
                status = f"error: {_first_line(err) or f'código de salida {code}'}"
            else:
                items = _parse_results(text)
                _merge_results(job["results"], name, items)
                # Sin resultados y con avisos en stderr: el plugin falló sin salir con error.
                if not items and err.strip():
                    status = f"error: {_first_line(err)}"
                else:
                    status = "done"
        except asyncio.TimeoutError:
            status = "timeout"
        except Exception as exc:  # lanzar el subproceso, fusionar u otros fallos
            status = f"error: {exc}"
        job = self._jobs.get(job_id)
        if job is None:
            return
        job["engines"][name] = status
        self._finish(job)

    def _finish(self, job: dict) -> None:
        if any(status == "running" for status in job["engines"].values()):
            return
        job["status"] = "done"
        self._update_tab(job)

    def _add_tab(self, job: dict, keep: int) -> None:
        """Guarda la pestaña inicial; un fallo del store no rompe la búsqueda."""
        try:
            self._store.add_search_tab(
                {
                    "id": job["id"],
                    "query": job["query"],
                    "category": job["category"],
                    "plugins": job["plugins"],
                    "at": job["at"],
                    "status": job["status"],
                    "engines": job["engines"],
                    "results": job["results"],
                },
                keep,
            )
        except Exception as exc:
            logger.warning("No se pudo guardar la pestaña %s: %s", job["id"], exc)

    def _update_tab(self, job: dict) -> None:
        """Vuelca estado, motores y resultados; un fallo del store no rompe la búsqueda."""
        try:
            self._store.update_search_tab(
                job["id"], job["status"], job["engines"], job["results"]
            )
        except Exception as exc:
            logger.warning("No se pudo guardar la pestaña %s: %s", job["id"], exc)

    async def _stream_search(self, args: list[str]) -> tuple[bool, int, list, str]:
        proc = await asyncio.create_subprocess_exec(
            self._python,
            "-m",
            _RUNNER_MODULE,
            *args,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
            cwd=_PROJECT_ROOT,
        )
        lines: list[bytes] = []
        capped = False
        stderr_task = asyncio.ensure_future(proc.stderr.read())

        async def drain() -> None:
            nonlocal capped
            while True:
                line = await proc.stdout.readline()
                if not line:
                    break
                if len(lines) >= MAX_RESULTS_PER_PLUGIN:
                    capped = True
                    proc.kill()
                    break
                lines.append(line)

        try:
            await asyncio.wait_for(drain(), self._timeout_s)
        except asyncio.TimeoutError:
            proc.kill()
            await proc.wait()
            stderr_task.cancel()
            raise
        except BaseException:
            proc.kill()
            await proc.wait()
            stderr_task.cancel()
            raise
        stderr = await stderr_task
        await proc.wait()
        return capped, proc.returncode, lines, stderr.decode("utf-8", "replace")

    async def _run_runner(self, args: list[str], timeout: int) -> tuple[int, str, str]:
        proc = await asyncio.create_subprocess_exec(
            self._python,
            "-m",
            _RUNNER_MODULE,
            *args,
            stdout=asyncio.subprocess.PIPE,
            stderr=asyncio.subprocess.PIPE,
            cwd=_PROJECT_ROOT,
        )
        try:
            out, err = await asyncio.wait_for(proc.communicate(), timeout)
        except asyncio.TimeoutError:
            proc.kill()
            await proc.wait()
            raise
        except asyncio.CancelledError:
            proc.kill()
            await proc.wait()
            raise
        return (
            proc.returncode,
            out.decode("utf-8", "replace"),
            err.decode("utf-8", "replace"),
        )

    async def _load_info(self, name: str) -> dict:
        try:
            code, out, err = await self._run_runner(
                [self._plugins_dir, "info", name], self._timeout_s
            )
        except asyncio.TimeoutError as exc:
            raise SearchError("El plugin no se pudo cargar: tiempo agotado") from exc
        if code != 0:
            raise SearchError(
                f"El plugin no se pudo cargar: {_excerpt(err) or 'fallo del runner'}"
            )
        data = None
        for line in reversed(out.splitlines()):
            line = line.strip()
            if not line:
                continue
            try:
                data = json.loads(line)
            except json.JSONDecodeError:
                continue
            break
        if not isinstance(data, dict):
            raise SearchError(
                "El plugin no se pudo cargar: el runner no devolvió información"
            )
        return {
            "name": name,
            "display_name": data.get("display_name"),
            "url": data.get("url", ""),
            "categories": data.get("categories", []),
            "version": data.get("version"),
        }

    async def _plugin_info(self, name: str) -> dict | None:
        path = self._path(name)
        if not os.path.isfile(path):
            return None
        mtime = os.stat(path).st_mtime_ns
        cached = self._info_cache.get(name)
        if cached is not None and cached[0] == mtime:
            return cached[1]
        try:
            base = await self._load_info(name)
        except SearchError as exc:
            info = {
                "name": name,
                "display_name": None,
                "url": "",
                "categories": [],
                "version": None,
                "error": str(exc),
            }
        else:
            info = {**base, "error": None}
        self._info_cache[name] = (mtime, info)
        return info

    def _purge_jobs(self) -> None:
        now = time.time()
        for job_id, job in list(self._jobs.items()):
            if job["status"] == "running":
                continue
            if now - job.get("_created", now) > JOB_TTL_S:
                self._jobs.pop(job_id, None)

    def _installed_names(self) -> list[str]:
        if not os.path.isdir(self._plugins_dir):
            return []
        names = []
        for entry in sorted(os.listdir(self._plugins_dir)):
            if not entry.endswith(".py"):
                continue
            name = entry[:-3]
            if name in _RESERVED_NAMES or not name.isidentifier():
                continue
            names.append(name)
        return names

    def _is_enabled(self, name: str) -> bool:
        state = self._store.get_plugin_state(name)
        return True if state is None else bool(state["enabled"])

    def _path(self, name: str) -> str:
        return os.path.join(self._plugins_dir, f"{name}.py")

    def _validate_filename(self, filename: str) -> str:
        if not filename.endswith(".py"):
            raise SearchError(f"Nombre de plugin no válido: {filename}")
        name = filename[:-3]
        if (
            not name.isidentifier()
            or name in _RESERVED_NAMES
            or name in sys.stdlib_module_names
        ):
            raise SearchError(f"Nombre de plugin no válido: {filename}")
        return name

    def _atomic_write(self, path: str, data: bytes) -> None:
        fd, tmp = tempfile.mkstemp(dir=self._plugins_dir, suffix=".tmp")
        try:
            with os.fdopen(fd, "wb") as fh:
                fh.write(data)
            os.replace(tmp, path)
        except BaseException:
            if os.path.exists(tmp):
                os.remove(tmp)
            raise

    def _restore(self, path: str, previous: bytes | None) -> None:
        if previous is None:
            if os.path.exists(path):
                os.remove(path)
            return
        self._atomic_write(path, previous)
