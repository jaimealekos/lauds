"""Pruebas del módulo cli."""

import json
import socket
import threading
from http.server import BaseHTTPRequestHandler, HTTPServer

import pytest

from orxata import cli
from orxata.auth import Auth
from orxata.config import Config, ConfigError
from orxata.store import Store


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):  # silencia el registro del servidor
        pass

    def do_GET(self):
        self._respond()

    def do_POST(self):
        self._respond()

    def _respond(self):
        length = int(self.headers.get("Content-Length", 0))
        body = self.rfile.read(length) if length else b""
        self.server.requests.append(
            {
                "method": self.command,
                "path": self.path,
                "headers": dict(self.headers),
                "body": body,
            }
        )
        status, payload = self.server.responses.get(self.path, (200, {}))
        data = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


@pytest.fixture
def server():
    srv = HTTPServer(("127.0.0.1", 0), _Handler)
    srv.requests = []
    srv.responses = {}
    thread = threading.Thread(target=srv.serve_forever, daemon=True)
    thread.start()
    yield srv
    srv.shutdown()
    srv.server_close()


def _config(port: int, tmp_path) -> Config:
    return Config(web_port=port, state_dir=str(tmp_path))


def _patch(monkeypatch, config):
    monkeypatch.setattr(cli, "load_config", lambda: config)


def _view(name, tab, progress=0.5, down=1024, up=2048, ratio=1.0):
    return {
        "name": name,
        "tab": tab,
        "progress": progress,
        "down_rate": down,
        "up_rate": up,
        "ratio": ratio,
    }


def _torrent(tmp_path, name="a.torrent"):
    path = tmp_path / name
    path.write_bytes(b"d4:infod4:name4:testee")
    return str(path)


_GLOBAL = {
    "down_rate": 2048,
    "up_rate": 4096,
    "guard": None,
    "free_bytes": 2 * 1024 ** 3,
    "dht_nodes": 12,
    "counts": {
        "descargando": 1,
        "descargado": 0,
        "compartiendo": 2,
        "errores": 0,
    },
}

_NET = {
    "listen_port": 6881,
    "listening": True,
    "upnp": "ok",
    "incoming": True,
    "dht_nodes": 12,
    "blocklist_ranges": 5,
    "blocklist_updated_at": None,
}


# --- add ------------------------------------------------------------------


def test_add_envia_multipart_y_sale_cero(monkeypatch, tmp_path, server, capsys):
    config = _config(server.server_address[1], tmp_path)
    _patch(monkeypatch, config)
    server.responses["/api/add-direct"] = (
        200,
        {"results": [{"status": "added", "name": "a", "message": "Añadido."}]},
    )
    code = cli.main(
        ["add", _torrent(tmp_path), "magnet:?xt=urn:btih:abc123"]
    )
    assert code == 0
    assert "✔ añadido  a" in capsys.readouterr().out
    request = server.requests[0]
    assert request["path"] == "/api/add-direct"
    assert request["headers"]["Content-Type"].startswith("multipart/form-data; boundary=")
    store = Store(config.db_path)
    try:
        token = Auth(store, []).api_token()
    finally:
        store.close()
    assert request["headers"]["X-Orxata-Token"] == token
    assert b'name="file"' in request["body"]
    assert b'filename="a.torrent"' in request["body"]
    assert b'name="magnets"' in request["body"]
    assert b"magnet:?xt=urn:btih:abc123" in request["body"]


def test_add_campos_opcionales(monkeypatch, tmp_path, server):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/add-direct"] = (
        200,
        {"results": [{"status": "added", "name": "a", "message": ""}]},
    )
    code = cli.main(
        [
            "add",
            _torrent(tmp_path),
            "--tipo",
            "puntual",
            "--sub",
            "Musica",
            "--mover",
            "/datos/destino",
        ]
    )
    assert code == 0
    body = server.requests[0]["body"]
    assert b'name="kind"' in body and b"puntual" in body
    assert b'name="share_sub"' in body and b"Musica" in body
    assert b'name="move_to"' in body and b"/datos/destino" in body


def test_add_resultado_error_sale_uno(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/add-direct"] = (
        200,
        {"results": [{"status": "error", "name": "a", "message": "ya existe"}]},
    )
    code = cli.main(["add", _torrent(tmp_path)])
    assert code == 1
    assert "✘ error    a: ya existe" in capsys.readouterr().out


def test_add_resultado_merged(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/add-direct"] = (
        200,
        {"results": [{"status": "merged", "name": "a", "message": "2 trackers"}]},
    )
    code = cli.main(["add", _torrent(tmp_path)])
    assert code == 0
    assert "↺ ya estaba a (2 trackers)" in capsys.readouterr().out


def test_add_fichero_inexistente_sale_dos_sin_peticion(
    monkeypatch, tmp_path, server, capsys
):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    code = cli.main(["add", str(tmp_path / "noexiste.torrent")])
    assert code == 2
    assert server.requests == []
    assert "No existe el fichero" in capsys.readouterr().err


def test_add_fichero_no_torrent_sale_dos(monkeypatch, tmp_path, server):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    raro = tmp_path / "notas.txt"
    raro.write_text("no es un torrent")
    assert cli.main(["add", str(raro)]) == 2
    assert server.requests == []


def test_add_error_http_imprime_error(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/add-direct"] = (400, {"error": "kind no válido"})
    code = cli.main(["add", _torrent(tmp_path)])
    assert code == 1
    assert "kind no válido" in capsys.readouterr().err


# --- list -----------------------------------------------------------------


def test_list_dos_filas_y_filtro(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/state"] = (
        200,
        {
            "torrents": [
                _view("Dos", "descargando"),
                _view("Uno", "descargado"),
            ],
            "global": _GLOBAL,
        },
    )
    assert cli.main(["list"]) == 0
    out = capsys.readouterr().out
    assert "PESTAÑA" in out and "NOMBRE" in out
    assert "Uno" in out and "Dos" in out

    assert cli.main(["list", "--tab", "descargado"]) == 0
    out = capsys.readouterr().out
    assert "Uno" in out and "Dos" not in out


def test_list_sin_torrents(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/state"] = (200, {"torrents": [], "global": _GLOBAL})
    assert cli.main(["list"]) == 0
    assert "No hay torrents." in capsys.readouterr().out


def test_list_ordena_por_pestana_y_nombre(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/state"] = (
        200,
        {
            "torrents": [
                _view("Zeta", "descargando"),
                _view("Beta", "descargado"),
                _view("Alfa", "descargando"),
                _view("Gamma", "descargando"),
            ],
            "global": _GLOBAL,
        },
    )
    assert cli.main(["list"]) == 0
    out = capsys.readouterr().out
    # descargando (Alfa, Gamma, Zeta) antes que descargado (Beta), y por nombre.
    assert out.index("Alfa") < out.index("Gamma") < out.index("Zeta") < out.index("Beta")


def test_add_escapa_comillas_en_el_nombre(monkeypatch, tmp_path, server):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/add-direct"] = (
        200,
        {"results": [{"status": "added", "name": "a", "message": ""}]},
    )
    raro = tmp_path / 'a"b.torrent'
    raro.write_bytes(b"d4:infod4:name4:testee")
    assert cli.main(["add", str(raro)]) == 0
    assert b'filename="a\\"b.torrent"' in server.requests[0]["body"]


def test_config_invalida_sale_dos(monkeypatch, capsys):
    def _falla():
        raise ConfigError("puerto fuera de rango")

    monkeypatch.setattr(cli, "load_config", _falla)
    assert cli.main(["list"]) == 2
    assert "Configuración no válida" in capsys.readouterr().err


# --- status ---------------------------------------------------------------


def test_status_imprime_resumen(monkeypatch, tmp_path, server, capsys):
    _patch(monkeypatch, _config(server.server_address[1], tmp_path))
    server.responses["/api/state"] = (200, {"torrents": [], "global": _GLOBAL})
    server.responses["/api/net"] = (200, _NET)
    assert cli.main(["status"]) == 0
    out = capsys.readouterr().out
    assert "Guardia: ninguna" in out
    assert "Espacio libre: 2.0 GiB" in out
    assert "Puerto: 6881" in out
    assert "Nodos DHT: 12" in out
    assert "Rangos bloqueados: 5" in out


# --- servidor apagado -----------------------------------------------------


def _puerto_libre() -> int:
    sock = socket.socket()
    sock.bind(("127.0.0.1", 0))
    port = sock.getsockname()[1]
    sock.close()
    return port


def test_servidor_apagado_sale_tres(monkeypatch, tmp_path, capsys):
    port = _puerto_libre()
    _patch(monkeypatch, _config(port, tmp_path))
    code = cli.main(["list"])
    assert code == 3
    err = capsys.readouterr().err
    assert f"No se puede conectar con orxata en http://127.0.0.1:{port}" in err
    assert "compose.yaml ps descargas" in err


# --- passwd ---------------------------------------------------------------


def test_passwd_iguales_guarda(monkeypatch, tmp_path):
    config = _config(8095, tmp_path)
    _patch(monkeypatch, config)
    monkeypatch.setattr(cli.getpass, "getpass", lambda prompt: "secreto123")
    assert cli.main(["passwd"]) == 0
    store = Store(config.db_path)
    try:
        assert Auth(store, []).check_password("secreto123") is True
    finally:
        store.close()


def test_passwd_distintas_sale_uno(monkeypatch, tmp_path, capsys):
    config = _config(8095, tmp_path)
    _patch(monkeypatch, config)
    respuestas = iter(["secreto123", "otra12345"])
    monkeypatch.setattr(cli.getpass, "getpass", lambda prompt: next(respuestas))
    assert cli.main(["passwd"]) == 1
    store = Store(config.db_path)
    try:
        assert Auth(store, []).password_set() is False
    finally:
        store.close()
    assert "no coinciden" in capsys.readouterr().err


# --- token ----------------------------------------------------------------


def test_token_imprime_el_mismo(monkeypatch, tmp_path, capsys):
    config = _config(8095, tmp_path)
    _patch(monkeypatch, config)
    store = Store(config.db_path)
    try:
        esperado = Auth(store, []).api_token()
    finally:
        store.close()
    assert cli.main(["token"]) == 0
    assert capsys.readouterr().out.strip() == esperado


def test_token_rotar_lo_cambia(monkeypatch, tmp_path, capsys):
    config = _config(8095, tmp_path)
    _patch(monkeypatch, config)
    store = Store(config.db_path)
    try:
        original = Auth(store, []).api_token()
    finally:
        store.close()
    assert cli.main(["token", "--rotar"]) == 0
    nuevo = capsys.readouterr().out.strip()
    assert nuevo != original
    store = Store(config.db_path)
    try:
        assert Auth(store, []).api_token() == nuevo
    finally:
        store.close()
