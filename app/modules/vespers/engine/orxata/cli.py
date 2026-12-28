"""Orden `orxata` en el servidor: añadir, listar, estado, contraseña y token.

Habla con la API HTTP local (docs/API.md) para el alta, el listado y el estado,
y escribe directamente en la base de datos para la contraseña y el token.
"""

from __future__ import annotations

import argparse
import getpass
import json
import os
import secrets
import ssl
import sys
import urllib.error
import urllib.request

from .auth import Auth, AuthError
from .config import KINDS, Config, ConfigError, load_config
from .store import Store

TIMEOUT_S = 30
GIB = 1024 ** 3
TABS = ("descargando", "descargado", "compartiendo", "errores")

_MAGNET_PREFIX = "magnet:?"
_TORRENT_SUFFIX = ".torrent"


class CliError(Exception):
    """Error mostrable al usuario, con el código de salida que corresponde."""

    def __init__(self, message: str, code: int = 1):
        super().__init__(message)
        self.code = code


# --- cliente HTTP ---------------------------------------------------------


def _server_url(cfg: Config) -> str:
    """URL base de la web local, con TLS si hay certificado configurado."""
    scheme = "https" if cfg.tls_cert and cfg.tls_key else "http"
    return f"{scheme}://127.0.0.1:{cfg.web_port}"


def _ssl_context(cfg: Config) -> ssl.SSLContext | None:
    """Contexto sin verificación porque se trata de localhost."""
    if not (cfg.tls_cert and cfg.tls_key):
        return None
    context = ssl.create_default_context()
    context.check_hostname = False
    context.verify_mode = ssl.CERT_NONE
    return context


def _api_token(cfg: Config) -> str:
    """Token de API leído de la base, por si localhost no fuera de confianza."""
    store = Store(cfg.db_path)
    try:
        return Auth(store, []).api_token()
    finally:
        store.close()


def _unreachable(url: str) -> str:
    return (
        f"No se puede conectar con orxata en {url}. "
        "Comprueba que está en marcha: docker compose -f /volume1/apps/bibliotecario/trabajador/compose.yaml ps descargas"
    )


def _http_error(exc: urllib.error.HTTPError) -> str:
    try:
        payload = json.loads(exc.read().decode("utf-8"))
        return str(payload["error"])
    except (ValueError, KeyError, TypeError, OSError):
        return f"Error HTTP {exc.code}."


def _request(
    cfg: Config,
    method: str,
    path: str,
    data: bytes | None = None,
    content_type: str | None = None,
) -> dict:
    """Hace una petición a la API y devuelve el JSON de la respuesta."""
    headers = {"X-Orxata-Token": _api_token(cfg)}
    if content_type:
        headers["Content-Type"] = content_type
    url = _server_url(cfg) + path
    request = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(
            request, timeout=TIMEOUT_S, context=_ssl_context(cfg)
        ) as response:
            raw = response.read()
    except urllib.error.HTTPError as exc:
        raise CliError(_http_error(exc), 1) from exc
    except (urllib.error.URLError, TimeoutError) as exc:
        raise CliError(_unreachable(url), 3) from exc
    except OSError as exc:
        raise CliError(
            f"Fallo al leer la respuesta de orxata en {url}: {exc}", 1
        ) from exc
    try:
        return json.loads(raw.decode("utf-8"))
    except ValueError as exc:
        raise CliError(
            f"Respuesta no válida de orxata en {url}: se esperaba JSON.", 1
        ) from exc


def _get_json(cfg: Config, path: str) -> dict:
    return _request(cfg, "GET", path)


# --- alta -----------------------------------------------------------------


def _read_target(target: str) -> tuple[str, str | bytes]:
    """Clasifica un OBJETIVO en un magnet o el contenido de un .torrent."""
    if target.startswith(_MAGNET_PREFIX):
        return "magnet", target
    if not os.path.exists(target):
        raise CliError(f"No existe el fichero: {target}", 2)
    if not os.path.isfile(target) or not target.lower().endswith(_TORRENT_SUFFIX):
        raise CliError(f"No es un magnet ni un fichero .torrent: {target}", 2)
    with open(target, "rb") as handle:
        return "file", handle.read()


def _multipart(
    files: list[tuple[str, bytes]], magnets: list[str], fields: dict[str, str]
) -> tuple[str, bytes]:
    """Construye un cuerpo multipart con las partes `file`, `magnets` y campos."""
    boundary = "----orxata" + secrets.token_hex(16)

    def part(name: str, filename: str | None = None) -> bytes:
        disposition = f'Content-Disposition: form-data; name="{name}"'
        if filename is not None:
            safe = filename.replace("\\", "\\\\").replace('"', '\\"')
            disposition += f'; filename="{safe}"'
        header = f"--{boundary}\r\n{disposition}\r\n"
        if filename is not None:
            header += "Content-Type: application/x-bittorrent\r\n"
        return (header + "\r\n").encode("utf-8")

    chunks: list[bytes] = []
    for path, content in files:
        chunks.append(part("file", os.path.basename(path)))
        chunks.append(content)
        chunks.append(b"\r\n")
    if magnets:
        chunks.append(part("magnets"))
        chunks.append("\n".join(magnets).encode("utf-8"))
        chunks.append(b"\r\n")
    for key, value in fields.items():
        chunks.append(part(key))
        chunks.append(str(value).encode("utf-8"))
        chunks.append(b"\r\n")
    chunks.append(f"--{boundary}--\r\n".encode("utf-8"))
    return boundary, b"".join(chunks)


def _print_result(result: dict) -> bool:
    """Imprime una línea por resultado; devuelve si fue error."""
    name = result.get("name", "")
    status = result.get("status")
    message = result.get("message", "")
    if status == "added":
        print(f"✔ añadido  {name}")
    elif status == "merged":
        print(f"↺ ya estaba {name} ({message})")
    else:
        print(f"✘ error    {name}: {message}")
        return True
    return False


def _cmd_add(cfg: Config, args: argparse.Namespace) -> int:
    files: list[tuple[str, bytes]] = []
    magnets: list[str] = []
    for target in args.objetivos:
        kind, value = _read_target(target)
        if kind == "magnet":
            magnets.append(value)
        else:
            files.append((target, value))

    fields: dict[str, str] = {}
    if args.tipo is not None:
        fields["kind"] = args.tipo
    if args.sub is not None:
        fields["share_sub"] = args.sub
    if args.mover is not None:
        fields["move_to"] = args.mover

    boundary, body = _multipart(files, magnets, fields)
    payload = _request(
        cfg,
        "POST",
        "/api/add-direct",
        data=body,
        content_type=f"multipart/form-data; boundary={boundary}",
    )
    failed = False
    for result in payload.get("results", []):
        failed = _print_result(result) or failed
    return 1 if failed else 0


# --- listado --------------------------------------------------------------


def _cmd_list(cfg: Config, args: argparse.Namespace) -> int:
    payload = _get_json(cfg, "/api/state")
    torrents = list(payload.get("torrents", []))
    if args.tab is not None:
        torrents = [t for t in torrents if t.get("tab") == args.tab]
    if not torrents:
        print("No hay torrents.")
        return 0
    order = {tab: index for index, tab in enumerate(TABS)}
    torrents.sort(key=lambda t: (order.get(t.get("tab"), len(TABS)), t.get("name", "")))
    print(
        f"{'PESTAÑA':<12} {'%':>6} {'↓ KiB/s':>9} {'↑ KiB/s':>9} "
        f"{'RATIO':>7} NOMBRE"
    )
    for torrent in torrents:
        print(
            f"{str(torrent.get('tab', '')):<12} "
            f"{torrent.get('progress', 0.0) * 100:>6.1f} "
            f"{torrent.get('down_rate', 0) / 1024:>9.1f} "
            f"{torrent.get('up_rate', 0) / 1024:>9.1f} "
            f"{torrent.get('ratio', 0.0):>7.2f} "
            f"{torrent.get('name', '')}"
        )
    return 0


# --- estado ---------------------------------------------------------------


def _guard_text(guard) -> str:
    return {"mount": "montaje", "space": "espacio"}.get(guard, "ninguna")


def _cmd_status(cfg: Config, _args: argparse.Namespace) -> int:
    global_data = _get_json(cfg, "/api/state").get("global", {})
    net = _get_json(cfg, "/api/net")
    counts = global_data.get("counts", {})
    print(
        f"Velocidad: ↓ {global_data.get('down_rate', 0) / 1024:.1f} KiB/s  "
        f"↑ {global_data.get('up_rate', 0) / 1024:.1f} KiB/s"
    )
    print(f"Guardia: {_guard_text(global_data.get('guard'))}")
    print(f"Espacio libre: {global_data.get('free_bytes', 0) / GIB:.1f} GiB")
    print(
        f"Contadores: descargando {counts.get('descargando', 0)}, "
        f"descargado {counts.get('descargado', 0)}, "
        f"compartiendo {counts.get('compartiendo', 0)}, "
        f"errores {counts.get('errores', 0)}"
    )
    print(
        f"Puerto: {net.get('listen_port', '')} "
        f"(escuchando: {'sí' if net.get('listening') else 'no'})"
    )
    print(f"UPnP: {net.get('upnp', '')}")
    print(f"Entrantes: {'sí' if net.get('incoming') else 'no'}")
    print(f"Nodos DHT: {global_data.get('dht_nodes', 0)}")
    print(f"Rangos bloqueados: {net.get('blocklist_ranges', 0)}")
    return 0


# --- contraseña y token ---------------------------------------------------


def _cmd_passwd(_args: argparse.Namespace) -> int:
    first = getpass.getpass("Contraseña: ")
    second = getpass.getpass("Repite la contraseña: ")
    if first != second:
        print("Las contraseñas no coinciden.", file=sys.stderr)
        return 1
    cfg = load_config()
    store = Store(cfg.db_path)
    try:
        Auth(store, []).set_password(first)
    except AuthError as exc:
        print(str(exc), file=sys.stderr)
        return 1
    finally:
        store.close()
    print("Contraseña actualizada.")
    return 0


def _cmd_token(args: argparse.Namespace) -> int:
    cfg = load_config()
    store = Store(cfg.db_path)
    try:
        auth = Auth(store, [])
        token = auth.rotate_token() if args.rotar else auth.api_token()
    finally:
        store.close()
    print(token)
    return 0


# --- entrada --------------------------------------------------------------


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="orxata", description="Cliente BitTorrent orxata."
    )
    subparsers = parser.add_subparsers(dest="command", required=True)

    add = subparsers.add_parser("add", help="Añade magnets o ficheros .torrent.")
    add.add_argument("objetivos", nargs="+", metavar="OBJETIVO")
    add.add_argument("--tipo", choices=KINDS, default=None)
    add.add_argument("--sub", default=None)
    add.add_argument("--mover", default=None)

    listar = subparsers.add_parser("list", help="Lista los torrents.")
    listar.add_argument("--tab", choices=TABS, default=None)

    subparsers.add_parser("status", help="Muestra el estado global y de red.")
    subparsers.add_parser("passwd", help="Define la contraseña de la web.")

    token = subparsers.add_parser("token", help="Muestra o rota el token de API.")
    token.add_argument("--rotar", action="store_true")

    return parser


def main(argv: list[str] | None = None) -> int:
    """Ejecuta la orden pedida y devuelve su código de salida."""
    args = _build_parser().parse_args(argv)
    try:
        if args.command == "add":
            return _cmd_add(load_config(), args)
        if args.command == "list":
            return _cmd_list(load_config(), args)
        if args.command == "status":
            return _cmd_status(load_config(), args)
        if args.command == "passwd":
            return _cmd_passwd(args)
        return _cmd_token(args)
    except ConfigError as exc:
        print(f"Configuración no válida: {exc}", file=sys.stderr)
        return 2
    except CliError as exc:
        print(str(exc), file=sys.stderr)
        return exc.code
