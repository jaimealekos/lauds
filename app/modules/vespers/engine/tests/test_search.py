"""Pruebas del módulo search."""

import asyncio
import base64
import gzip
import json
import logging
import os
import time

import pytest

from orxata.search import CATEGORIES, PluginManager, SearchError
from orxata.search.compat import helpers, novaprinter
from orxata.search import runner
from orxata.search.manager import _btih
from orxata.store import Store, StoreError

NORMAL_SRC = '''#VERSION: 1.0
from novaprinter import prettyPrinter


class normal:
    url = "http://engine.example"
    name = "Normal Engine"
    supported_categories = {"all": "All", "movies": "Movies"}

    def search(self, what, cat="all"):
        prettyPrinter({
            "link": "magnet:?xt=urn:btih:" + "a" * 40,
            "name": "Pelicula Grande",
            "size": "1.5 GB",
            "seeds": 10,
            "leech": 2,
            "engine_url": self.url,
        })
        prettyPrinter({
            "link": "magnet:?xt=urn:btih:" + "b" * 40,
            "name": "Pelicula Pequena",
            "size": 100,
            "seeds": 5,
            "leech": 1,
            "engine_url": self.url,
        })
'''

DUPLICATE_SRC = '''#VERSION: 0.9
from novaprinter import prettyPrinter


class duplicate:
    url = "http://dup.example"
    name = "Duplicate"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        prettyPrinter({
            "link": "magnet:?xt=urn:btih:" + "a" * 40,
            "name": "Pelicula Grande",
            "size": "1.5 GB",
            "seeds": 1,
            "leech": 0,
            "engine_url": self.url,
        })
'''

SLOW_SRC = '''#VERSION: 2.0
import time


class slow:
    url = "http://slow.example"
    name = "Slow"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        time.sleep(30)
'''

THROW_SRC = '''#VERSION: 3.0


class thrower:
    url = "http://throw.example"
    name = "Thrower"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        raise RuntimeError("explota")
'''

DOWNLOADER_SRC = '''#VERSION: 1.1


class downloader:
    url = "http://dl.example"
    name = "Downloader"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        return

    def download_torrent(self, info):
        with open("__TORRENT_PATH__", "wb") as fh:
            fh.write(b"TORRENT-BYTES")
        print("__TORRENT_PATH__ %s" % info)
'''

HANG_SRC = '''#VERSION: 1.0
import time

time.sleep(30)
'''

HANG_DOWNLOAD_SRC = '''#VERSION: 1.0


class hangdl:
    url = "http://hang.example"
    name = "HangDl"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        return

    def download_torrent(self, info):
        import time
        time.sleep(30)
'''

BROKEN_SRC = "raise RuntimeError('fallo al cargar')\n"

GARBAGE_SRC = '''#VERSION: 1.0
import json


class garbage:
    url = "http://g.example"
    name = "Garbage"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        print("linea que no es json")
        print(json.dumps({
            "link": "magnet:?xt=urn:btih:" + "d" * 40,
            "name": "Valida",
            "size": 10,
            "seeds": 3,
            "leech": 0,
            "engine_url": self.url,
        }))
        print(json.dumps({"link": 5, "name": "Mala", "size": 10, "seeds": 3}))
        print(json.dumps({
            "link": "magnet:?xt=urn:btih:" + "e" * 40,
            "name": "TamanoTexto",
            "size": "10",
            "seeds": 3,
        }))
'''

LONG_LINE_SRC = '''#VERSION: 1.0
import os
import sys
import time


class longline:
    url = "http://long.example"
    name = "Long Line"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        with open("__PID_PATH__", "w") as fh:
            fh.write(str(os.getpid()))
        sys.stdout.write("x" * (70 * 1024) + "\\n")
        sys.stdout.flush()
        time.sleep(10)
'''

CROWD_SRC = '''#VERSION: 1.0
from novaprinter import prettyPrinter


class crowd:
    url = "http://crowd.example"
    name = "Crowd"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        for index in range(5):
            prettyPrinter({
                "link": "magnet:?xt=urn:btih:" + str(index) * 40,
                "name": "Resultado %d" % index,
                "size": 1,
                "seeds": index,
                "leech": 0,
                "engine_url": self.url,
            })
'''


async def _default_fetch(url):
    raise AssertionError(f"fetch no esperado: {url}")


def _run(tmp_path, flow, fetch=None, timeout_s=2):
    async def runner():
        store = Store(str(tmp_path / "orxata.db"))
        manager = PluginManager(
            plugins_dir=str(tmp_path / "plugins"),
            store=store,
            timeout_s=timeout_s,
            fetch=fetch or _default_fetch,
        )
        try:
            return await flow(manager, store)
        finally:
            await manager.aclose()
            store.close()

    return asyncio.run(runner())


async def _install(manager, name, source, source_url=None):
    return await manager.install_bytes(name + ".py", source.encode("utf-8"), source_url)


async def _wait(manager, job_id, timeout=20):
    deadline = time.monotonic() + timeout
    while manager.job(job_id)["status"] == "running":
        if time.monotonic() > deadline:
            raise AssertionError("el trabajo no terminó a tiempo")
        await asyncio.sleep(0.05)
    return manager.job(job_id)


def test_categorias_publicas():
    assert CATEGORIES[0] == "all"
    assert set(CATEGORIES) == {
        "all",
        "anime",
        "books",
        "games",
        "movies",
        "music",
        "pictures",
        "software",
        "tv",
    }


def test_instalar_y_listar(tmp_path):
    async def flow(manager, store):
        info = await _install(manager, "normal", NORMAL_SRC)
        assert info["name"] == "normal"
        assert info["display_name"] == "Normal Engine"
        assert info["url"] == "http://engine.example"
        assert info["version"] == "1.0"
        assert info["categories"] == ["all", "movies"]
        assert info["enabled"] is True
        assert info["source_url"] is None
        assert info["error"] is None
        plugins = await manager.list_plugins()
        assert plugins == [info]
        assert store.get_plugin_state("normal") == {"enabled": True, "source_url": None}

    _run(tmp_path, flow)


def test_instalar_invalido(tmp_path):
    plugins_dir = tmp_path / "plugins"

    async def flow(manager, store):
        with pytest.raises(SearchError):
            await manager.install_bytes("roto.py", b"def (")
        assert not (plugins_dir / "roto.py").exists()
        with pytest.raises(SearchError):
            await manager.install_bytes("../x.py", b"x = 1\n")
        assert not (tmp_path / "x.py").exists()
        with pytest.raises(SearchError):
            await manager.install_bytes("json.py", NORMAL_SRC.encode("utf-8"))
        with pytest.raises(SearchError, match="tamaño"):
            grande = NORMAL_SRC + "# relleno\n" * (600 * 1024 // 10)
            await manager.install_bytes("grande.py", grande.encode("utf-8"))
        assert not (plugins_dir / "grande.py").exists()

    _run(tmp_path, flow)


def test_plugin_colgado_al_importar(tmp_path):
    plugins_dir = tmp_path / "plugins"

    async def flow(manager, store):
        with pytest.raises(SearchError, match="tiempo agotado"):
            await manager.install_bytes("colgado.py", HANG_SRC.encode("utf-8"))
        assert not (plugins_dir / "colgado.py").exists()

    _run(tmp_path, flow, timeout_s=1)


def test_lista_con_plugin_roto(tmp_path):
    async def flow(manager, store):
        (tmp_path / "plugins" / "roto.py").write_text(BROKEN_SRC, encoding="utf-8")
        assert manager.is_installed("roto")
        assert not manager.is_installed("nope")
        plugins = await manager.list_plugins()
        assert len(plugins) == 1
        assert plugins[0]["name"] == "roto"
        assert plugins[0]["error"]
        await _install(manager, "normal", NORMAL_SRC)
        names = {plugin["name"] for plugin in await manager.list_plugins()}
        assert names == {"roto", "normal"}

    _run(tmp_path, flow)


def test_reemplazo_restaura_anterior(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        with pytest.raises(SearchError):
            await manager.install_bytes("normal.py", BROKEN_SRC.encode("utf-8"))
        plugins = await manager.list_plugins()
        assert plugins[0]["display_name"] == "Normal Engine"
        assert plugins[0]["error"] is None

    _run(tmp_path, flow)


def test_desactivar_no_usa(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        await _install(manager, "duplicate", DUPLICATE_SRC)
        result = await manager.set_enabled("duplicate", False)
        assert result["enabled"] is False
        job = await _wait(manager, manager.start_search("peli", "all", None, 20))
        assert job["status"] == "done"
        assert job["engines"] == {"normal": "done"}
        grande = [r for r in job["results"] if r["name"] == "Pelicula Grande"][0]
        assert grande["sources"] == ["normal"]

    _run(tmp_path, flow)


def test_busqueda_cuatro_plugins(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        await _install(manager, "slow", SLOW_SRC)
        await _install(manager, "thrower", THROW_SRC)
        await _install(manager, "duplicate", DUPLICATE_SRC)
        job_id = manager.start_search("consulta", "all", None, 20)
        assert manager.job(job_id)["status"] == "running"
        job = await _wait(manager, job_id)
        assert job["status"] == "done"
        assert job["engines"]["slow"] == "timeout"
        assert job["engines"]["thrower"].startswith("error:")
        assert job["engines"]["normal"] == "done"
        grande = [r for r in job["results"] if r["name"] == "Pelicula Grande"][0]
        assert set(grande["sources"]) == {"normal", "duplicate"}
        assert grande["seeds"] == 10

    _run(tmp_path, flow)


def test_orden_y_tamano(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        job = await _wait(manager, manager.start_search("x", "all", None, 20))
        seeds = [r["seeds"] for r in job["results"]]
        assert seeds == sorted(seeds, reverse=True)
        grande = job["results"][0]
        assert grande["name"] == "Pelicula Grande"
        assert grande["size"] == 1610612736
        assert grande["seeds"] == 10
        assert grande["plugin"] == "normal"
        assert grande["desc_link"] is None
        assert grande["pub_date"] is None
        assert grande["sources"] == ["normal"]

    _run(tmp_path, flow)


def test_categoria_no_soportada(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        job = await _wait(manager, manager.start_search("x", "tv", ["normal"], 20))
        assert job["status"] == "done"
        assert job["engines"]["normal"] == "done"
        assert job["results"] == []

    _run(tmp_path, flow)


def test_stdout_con_basura(tmp_path):
    async def flow(manager, store):
        await _install(manager, "garbage", GARBAGE_SRC)
        job = await _wait(manager, manager.start_search("x", "all", ["garbage"], 20))
        assert job["status"] == "done"
        assert [r["name"] for r in job["results"]] == ["Valida"]

    _run(tmp_path, flow)


def test_linea_demasiado_larga_mata_el_proceso(tmp_path):
    pid_path = tmp_path / "pid"
    source = LONG_LINE_SRC.replace("__PID_PATH__", str(pid_path))

    async def flow(manager, store):
        await _install(manager, "longline", source)
        job = await _wait(
            manager, manager.start_search("x", "all", ["longline"], 20)
        )
        assert job["status"] == "done"
        assert job["engines"]["longline"].startswith("error:")
        pid = int(pid_path.read_text(encoding="utf-8"))
        alive = True
        deadline = time.monotonic() + 2
        while time.monotonic() < deadline:
            try:
                os.kill(pid, 0)
            except ProcessLookupError:
                alive = False
                break
            await asyncio.sleep(0.05)
        if alive:
            try:
                os.kill(pid, 9)
            except ProcessLookupError:
                pass
        assert not alive

    _run(tmp_path, flow, timeout_s=5)


def test_tope_de_resultados(tmp_path, monkeypatch):
    import orxata.search.manager as manager_module

    monkeypatch.setattr(manager_module, "MAX_RESULTS_PER_PLUGIN", 2)

    async def flow(manager, store):
        await _install(manager, "crowd", CROWD_SRC)
        job = await _wait(manager, manager.start_search("x", "all", ["crowd"], 20))
        assert job["status"] == "done"
        assert job["engines"]["crowd"] == "done"
        assert len(job["results"]) == 2

    _run(tmp_path, flow)


def test_cancel_y_aclose(tmp_path):
    async def flow(manager, store):
        await _install(manager, "slow", SLOW_SRC)
        job_id = manager.start_search("x", "all", None, 20)
        manager.cancel(job_id)
        job = manager.job(job_id)
        assert job["status"] == "cancelled"
        assert job["engines"]["slow"] == "cancelled"
        await asyncio.sleep(0.2)

    _run(tmp_path, flow)


def test_cancelar_guarda_la_pestana(tmp_path):
    async def flow(manager, store):
        await _install(manager, "slow", SLOW_SRC)
        job_id = manager.start_search("x", "all", None, 20)
        manager.cancel(job_id)
        guardada = store.get_search_tab(job_id)
        assert guardada["status"] == "cancelled"
        assert guardada["engines"] == {"slow": "cancelled"}
        await asyncio.sleep(0.2)

    _run(tmp_path, flow)


def test_pestana_con_resultados_tras_purgar_el_trabajo(tmp_path, monkeypatch):
    import orxata.search.manager as manager_module

    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        job_id = manager.start_search("peli", "all", ["normal"], 20)
        assert manager.tab(job_id)["status"] == "running"
        await _wait(manager, job_id)
        tab = manager.tab(job_id)
        assert tab["status"] == "done"
        assert tab["engines"] == {"normal": "done"}
        nombres = [r["name"] for r in tab["results"]]
        assert nombres == ["Pelicula Grande", "Pelicula Pequena"]

        monkeypatch.setattr(manager_module, "JOB_TTL_S", -1)
        manager.start_search("otra", "all", [], 20)  # purga el trabajo anterior
        with pytest.raises(SearchError):
            manager.job(job_id)
        guardada = manager.tab(job_id)
        assert guardada["status"] == "done"
        assert [r["name"] for r in guardada["results"]] == nombres

    _run(tmp_path, flow)


def test_pestanas_conserva_las_mas_nuevas(tmp_path):
    async def flow(manager, store):
        ids = [manager.start_search(f"q{i}", "all", [], 3) for i in range(4)]
        assert [item["id"] for item in store.list_search_tabs(3)] == ids[1:]

    _run(tmp_path, flow)


def test_close_tab_cancela_y_borra(tmp_path):
    async def flow(manager, store):
        await _install(manager, "slow", SLOW_SRC)
        job_id = manager.start_search("x", "all", None, 20)
        manager.close_tab(job_id)
        with pytest.raises(SearchError):
            manager.tab(job_id)
        with pytest.raises(SearchError):
            manager.job(job_id)
        with pytest.raises(SearchError):
            manager.close_tab(job_id)
        await asyncio.sleep(0.2)

    _run(tmp_path, flow)


def test_fallo_del_store_se_registra_y_no_rompe(tmp_path, monkeypatch, caplog):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)

        def rompe(*args, **kwargs):
            raise StoreError("store roto")

        monkeypatch.setattr(store, "add_search_tab", rompe)
        monkeypatch.setattr(store, "update_search_tab", rompe)
        with caplog.at_level(logging.WARNING, logger="orxata.search.manager"):
            job_id = manager.start_search("x", "all", ["normal"], 20)
            job = await _wait(manager, job_id)

        assert job["status"] == "done"
        assert job["results"]
        assert f"pestaña {job_id}" in caplog.text
        assert "store roto" in caplog.text

    _run(tmp_path, flow)


def test_close_all_tabs_cancela_los_trabajos(tmp_path):
    async def flow(manager, store):
        await _install(manager, "slow", SLOW_SRC)
        job_id = manager.start_search("x", "all", None, 20)
        manager.close_all_tabs()
        with pytest.raises(SearchError):
            manager.job(job_id)
        await asyncio.sleep(0.2)

    _run(tmp_path, flow)


def test_uninstall(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC)
        await manager.uninstall("normal")
        assert await manager.list_plugins() == []
        assert not (tmp_path / "plugins" / "normal.py").exists()
        assert store.get_plugin_state("normal") is None
        job = await _wait(manager, manager.start_search("x", "all", ["normal"], 20))
        assert job["results"] == []
        assert job["engines"] == {}

    _run(tmp_path, flow)


def test_fetch_torrent_magnet_y_bytes(tmp_path):
    torrent_path = tmp_path / "falso.torrent"
    source = DOWNLOADER_SRC.replace("__TORRENT_PATH__", str(torrent_path))

    async def flow(manager, store):
        magnet = "magnet:?xt=urn:btih:" + "c" * 40
        assert await manager.fetch_torrent("x", magnet) == magnet
        await _install(manager, "downloader", source)
        data = await manager.fetch_torrent("downloader", "http://host/f.torrent")
        assert data == b"TORRENT-BYTES"
        assert not torrent_path.exists()

    _run(tmp_path, flow)


def test_fetch_torrent_timeout(tmp_path):
    async def flow(manager, store):
        await _install(manager, "hangdl", HANG_DOWNLOAD_SRC)
        with pytest.raises(SearchError, match="No se pudo descargar"):
            await manager.fetch_torrent("hangdl", "http://host/f.torrent")

    _run(tmp_path, flow, timeout_s=1)


def test_install_url_y_update_all(tmp_path):
    calls = []

    async def fetch(url):
        calls.append(url)
        return NORMAL_SRC.encode("utf-8")

    async def flow(manager, store):
        info = await manager.install_url("http://host/plugins/normal.py")
        assert info["source_url"] == "http://host/plugins/normal.py"
        listed = await manager.list_plugins()
        assert listed[0]["source_url"] == "http://host/plugins/normal.py"
        await _install(manager, "duplicate", DUPLICATE_SRC)
        result = await manager.update_all()
        assert result["updated"] == ["normal"]
        assert result["errors"] == []
        assert calls == ["http://host/plugins/normal.py", "http://host/plugins/normal.py"]

    _run(tmp_path, flow, fetch=fetch)


def test_update_all_con_errores(tmp_path):
    calls = []

    async def fetch(url):
        calls.append(url)
        if len(calls) == 1:
            return NORMAL_SRC.encode("utf-8")
        raise RuntimeError("sin red")

    async def flow(manager, store):
        await manager.install_url("http://host/plugins/normal.py")
        result = await manager.update_all()
        assert result["updated"] == []
        assert result["errors"] == [{"name": "normal", "message": "sin red"}]

    _run(tmp_path, flow, fetch=fetch)


def test_get_source_y_desconocido(tmp_path):
    async def flow(manager, store):
        with pytest.raises(SearchError, match="Plugin desconocido: nope"):
            await manager.get_source("nope")
        with pytest.raises(SearchError, match="Plugin desconocido: nope"):
            await manager.edit("nope", source="x = 1\n")
        await _install(manager, "normal", NORMAL_SRC)
        assert await manager.get_source("normal") == NORMAL_SRC

    _run(tmp_path, flow)


def test_edit_conserva_estado_y_origen(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC, "http://host/normal.py")
        await manager.set_enabled("normal", False)
        updated = NORMAL_SRC.replace("#VERSION: 1.0", "#VERSION: 2.0")

        result = await manager.edit("normal", source=updated)
        assert result["name"] == "normal"
        assert result["version"] == "2.0"
        assert result["enabled"] is False
        assert result["source_url"] == "http://host/normal.py"
        assert await manager.get_source("normal") == updated
        listed = (await manager.list_plugins())[0]
        assert listed["enabled"] is False
        assert listed["source_url"] == "http://host/normal.py"

        # Solo source_url="": deja el origen vacío y no toca el fichero.
        result = await manager.edit("normal", source_url="")
        assert result["source_url"] is None
        assert result["enabled"] is False
        assert await manager.get_source("normal") == updated

        result = await manager.edit("normal", source_url=None)
        assert result["source_url"] is None

        result = await manager.edit("normal", source_url="http://host/otro.py")
        assert result["source_url"] == "http://host/otro.py"
        assert await manager.get_source("normal") == updated

    _run(tmp_path, flow)


def test_edit_codigo_invalido_no_toca_fichero(tmp_path):
    async def flow(manager, store):
        await _install(manager, "normal", NORMAL_SRC, "http://host/normal.py")
        with pytest.raises(SearchError):
            await manager.edit("normal", source="def (")
        assert await manager.get_source("normal") == NORMAL_SRC
        plugin = (await manager.list_plugins())[0]
        assert plugin["error"] is None
        assert plugin["source_url"] == "http://host/normal.py"

    _run(tmp_path, flow)


def test_purga_por_ttl(tmp_path, monkeypatch):
    import orxata.search.manager as manager_module

    async def flow(manager, store):
        first = manager.start_search("uno", "all", [], 20)
        assert manager.job(first)["status"] == "done"
        monkeypatch.setattr(manager_module, "JOB_TTL_S", -1)
        manager.start_search("dos", "all", [], 20)
        with pytest.raises(SearchError):
            manager.job(first)

    _run(tmp_path, flow)


def test_errores_de_interfaz(tmp_path):
    async def flow(manager, store):
        with pytest.raises(SearchError):
            manager.start_search("   ", "all", None, 20)
        with pytest.raises(SearchError):
            manager.start_search("x", "nope", None, 20)
        with pytest.raises(SearchError):
            manager.job("noexiste")
        with pytest.raises(SearchError):
            await manager.set_enabled("nope", True)
        with pytest.raises(SearchError):
            await manager.uninstall("nope")
        with pytest.raises(SearchError):
            await manager.fetch_torrent("nope", "http://host/f.torrent")

    _run(tmp_path, flow)


def test_btih():
    hex_hash = "aa" * 20
    base32_hash = base64.b32encode(bytes.fromhex(hex_hash)).decode().rstrip("=")
    assert len(base32_hash) == 32
    assert _btih("magnet:?xt=urn:btih:" + hex_hash) == hex_hash
    assert _btih("magnet:?xt=urn:btih:" + base32_hash) == hex_hash
    assert _btih("magnet:?xt=urn:btih:" + "0" * 32) is None
    assert _btih("http://host/f.torrent") is None


def test_any_size_to_bytes():
    assert novaprinter.anySizeToBytes("1.5 GB") == 1610612736
    assert novaprinter.anySizeToBytes("1,234.5 MB") == 1294467072
    assert novaprinter.anySizeToBytes("500M") == 500 * 1024**2
    assert novaprinter.anySizeToBytes("1,5 GB") == 1610612736
    assert novaprinter.anySizeToBytes("100") == 100
    assert novaprinter.anySizeToBytes(None) == 0
    assert novaprinter.anySizeToBytes(42) == 42


def test_pretty_printer(capsys):
    novaprinter.prettyPrinter(
        {
            "link": "l",
            "name": "n",
            "size": "1 GB",
            "seeds": "7",
            "leech": None,
            "engine_url": "e",
            "desc_link": "d",
            "pub_date": 5,
        }
    )
    out = json.loads(capsys.readouterr().out.strip())
    assert out["size"] == 1024**3
    assert out["seeds"] == 7
    assert out["leech"] == -1
    assert out["desc_link"] == "d"
    assert out["pub_date"] == 5


class _FakeHeaders(dict):
    def __init__(self, charset="utf-8", encoding=None):
        super().__init__()
        self._charset = charset
        if encoding:
            self["Content-Encoding"] = encoding

    def get_content_charset(self):
        return self._charset


class _FakeResponse:
    def __init__(self, body, charset="utf-8", encoding=None):
        self._body = body
        self.headers = _FakeHeaders(charset, encoding)

    def read(self):
        return self._body

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False


def test_retrieve_url_gzip_y_request_data(monkeypatch):
    captured = {}

    def fake_urlopen(request, timeout=None, context=None):
        captured["data"] = request.data
        return _FakeResponse(gzip.compress("hola".encode("utf-8")), encoding="gzip")

    monkeypatch.setattr(helpers.urllib.request, "urlopen", fake_urlopen)
    assert helpers.retrieve_url("http://host", request_data="consulta") == "hola"
    assert captured["data"] == b"consulta"


def test_download_file_gzip(monkeypatch, capsys):
    def fake_urlopen(request, timeout=None, context=None):
        return _FakeResponse(gzip.compress(b"TORRENT"), encoding="gzip")

    monkeypatch.setattr(helpers.urllib.request, "urlopen", fake_urlopen)
    printed = helpers.download_file("http://host/f.torrent")
    assert capsys.readouterr().out.strip() == printed
    path, url = printed.rsplit(" ", 1)
    assert url == "http://host/f.torrent"
    with open(path, "rb") as fh:
        assert fh.read() == b"TORRENT"
    os.remove(path)


def test_htmlentitydecode():
    assert helpers.htmlentitydecode("a&amp;b") == "a&b"


def test_version_con_espacio_tras_almohadilla(tmp_path):
    (tmp_path / "p.py").write_text("# VERSION: 1.4\n", encoding="utf-8")
    assert runner._version(str(tmp_path / "p.py")) == "1.4"


def test_retrieve_url_decodifica_entidades_y_acepta_ssl_context(monkeypatch):
    def fake_urlopen(request, timeout=None, context=None):
        return _FakeResponse("a&amp;b".encode("utf-8"))

    monkeypatch.setattr(helpers.urllib.request, "urlopen", fake_urlopen)
    assert helpers.retrieve_url("http://host", ssl_context=None) == "a&b"
    assert helpers.retrieve_url("http://host", unescape_html_entities=False) == "a&amp;b"


def test_retrieve_url_error_de_conexion_devuelve_vacio(monkeypatch, capsys):
    def fake_urlopen(request, timeout=None, context=None):
        raise helpers.urllib.error.URLError("rechazada")

    monkeypatch.setattr(helpers.urllib.request, "urlopen", fake_urlopen)
    assert helpers.retrieve_url("http://host") == ""
    assert "rechazada" in capsys.readouterr().err


def test_helpers_exporta_interfaz_de_qbittorrent():
    assert helpers.headers["User-Agent"] == helpers.getBrowserUserAgent()


QUIET_FAIL_SRC = '''#VERSION: 1.0
import sys


class quietfail:
    url = "http://quiet.example"
    name = "QuietFail"
    supported_categories = {"all": "All"}

    def search(self, what, cat="all"):
        print("Error de conexión con http://quiet.example: rechazada", file=sys.stderr)
'''


def test_plugin_que_falla_sin_excepcion_sale_como_error(tmp_path):
    async def flow(manager, store):
        await _install(manager, "quietfail", QUIET_FAIL_SRC)
        job = await _wait(manager, manager.start_search("consulta", "all", None, 20))
        assert job["engines"]["quietfail"].startswith("error: Error de conexión")

    _run(tmp_path, flow)
