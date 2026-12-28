"""Carga de la configuración de arranque y definición de los ajustes de ejecución."""

from __future__ import annotations

import ipaddress
import os
import re
import tomllib
from dataclasses import asdict, dataclass, field, fields

from orxata import subs

DEFAULT_CONFIG_PATH = "/volume1/apps/bibliotecario/descargas/config.toml"
KINDS = ("compartir", "puntual")
MARKER_NAME = ".orxata"
MAX_PORT = 65535

_LOG_LEVELS = ("DEBUG", "INFO", "WARNING", "ERROR")
_LANGUAGE_TOKEN_RE = re.compile(r"^(@india|[a-z]{2,3})$")
_MAX_HIDDEN_LANGUAGES = 64


class ConfigError(Exception):
    """Error de configuración de arranque."""


@dataclass(frozen=True)
class PathMap:
    """Correspondencia entre un prefijo de ruta Linux y su equivalente Windows."""

    linux: str
    windows: str


@dataclass(frozen=True)
class Config:
    """Configuración de arranque de orxata."""

    web_host: str = "0.0.0.0"
    web_port: int = 8096
    bt_port: int = 6882
    connections_limit: int = 200
    state_dir: str = "/volume1/apps/bibliotecario/descargas/estado"
    data_root: str = "/volume1/media/.bibliotecario/descargas"
    mount_point: str = "/volume1/media"
    browse_roots: tuple[str, ...] = ("/volume1/media",)
    path_maps: tuple[PathMap, ...] = (
        PathMap("/volume1/media", "\\\\nas\\media"),
        PathMap("/volume2/media2", "\\\\nas\\media2"),
    )
    trusted_networks: tuple[str, ...] = (
        "127.0.0.0/8",
        "::1/128",
        "100.64.0.0/10",
        "fd7a:115c:a1e0::/48",
    )
    tls_cert: str = ""
    tls_key: str = ""
    ntfy_url: str = ""
    search_timeout_s: int = 30
    yts_url: str = "https://yts.gg"
    subs_url: str = "https://yts-subs.com"
    subs_timeout_s: int = 20
    subs_sources: tuple[str, ...] = ("yts-subs", "opensubtitles", "subdl")
    subs_min_coverage: float = 0.8
    subs_max_candidates: int = 5
    log_level: str = "INFO"

    @property
    def share_root(self) -> str:
        """Raíz de los torrents compartidos."""
        return f"{self.data_root}/compartir"

    @property
    def temp_root(self) -> str:
        """Raíz de los torrents puntuales."""
        return f"{self.data_root}/puntual"

    @property
    def marker_path(self) -> str:
        """Fichero marcador del montaje de datos."""
        return f"{self.data_root}/{MARKER_NAME}"

    @property
    def db_path(self) -> str:
        """Ruta de la base de datos."""
        return f"{self.state_dir}/orxata.db"

    @property
    def resume_dir(self) -> str:
        """Directorio de ficheros de reanudación."""
        return f"{self.state_dir}/resume"

    @property
    def plugins_dir(self) -> str:
        """Directorio de complementos de la sesión BitTorrent."""
        return f"{self.state_dir}/plugins"

    @property
    def session_path(self) -> str:
        """Ruta del estado serializado de la sesión."""
        return f"{self.state_dir}/session.dat"


_CONFIG_TYPES = {
    "web_host": str,
    "web_port": int,
    "bt_port": int,
    "connections_limit": int,
    "state_dir": str,
    "data_root": str,
    "mount_point": str,
    "browse_roots": tuple,
    "trusted_networks": tuple,
    "tls_cert": str,
    "tls_key": str,
    "ntfy_url": str,
    "search_timeout_s": int,
    "yts_url": str,
    "subs_url": str,
    "subs_timeout_s": int,
    "subs_sources": tuple,
    "subs_min_coverage": float,
    "subs_max_candidates": int,
    "log_level": str,
}
_PATH_FIELDS = (
    "state_dir",
    "data_root",
    "mount_point",
)


def _normalize_path(path: str, field: str) -> str:
    """Valida que la ruta no esté vacía y quita la barra final salvo en la raíz."""
    if path == "/":
        return path
    if not path.strip("/"):
        raise ConfigError(f"{field}: se esperaba una ruta no vacía: {path!r}")
    return path.rstrip("/")


def _config_valid_keys() -> list[str]:
    keys = ["path_map" if f.name == "path_maps" else f.name for f in fields(Config)]
    return sorted(keys)


def _parse_path_maps(raw: object) -> tuple[PathMap, ...]:
    if not isinstance(raw, list):
        raise ConfigError("path_map: se esperaba un array de tablas [[path_map]]")
    maps: list[PathMap] = []
    for item in raw:
        if not isinstance(item, dict):
            raise ConfigError("path_map: cada entrada debe ser una tabla con linux y windows")
        for key in ("linux", "windows"):
            if key not in item:
                raise ConfigError(f"path_map: falta la clave {key}")
            if not isinstance(item[key], str):
                raise ConfigError(f"path_map.{key}: se esperaba texto")
        maps.append(
            PathMap(
                linux=_normalize_path(item["linux"], "path_map.linux"),
                windows=item["windows"],
            )
        )
    return tuple(maps)


def _coerce_config(key: str, raw: object) -> object:
    expected = _CONFIG_TYPES[key]
    if expected is int:
        if isinstance(raw, bool) or not isinstance(raw, int):
            raise ConfigError(f"{key}: se esperaba un entero")
        return raw
    if expected is float:
        if isinstance(raw, bool) or not isinstance(raw, (int, float)):
            raise ConfigError(f"{key}: se esperaba un número")
        return float(raw)
    if expected is str:
        if not isinstance(raw, str):
            raise ConfigError(f"{key}: se esperaba texto")
        if key in _PATH_FIELDS:
            return _normalize_path(raw, key)
        if key in ("subs_url", "yts_url"):
            return raw.rstrip("/")
        return raw
    if not isinstance(raw, (list, tuple)):
        raise ConfigError(f"{key}: se esperaba una lista")
    items = list(raw)
    for item in items:
        if not isinstance(item, str):
            raise ConfigError(f"{key}: se esperaba una lista de textos")
    if expected is list:
        return items
    if key == "browse_roots":
        items = [_normalize_path(item, "browse_roots") for item in items]
    return tuple(items)


def _validate_config(cfg: Config) -> None:
    for name in ("web_port", "bt_port"):
        port = getattr(cfg, name)
        if not 1 <= port <= MAX_PORT:
            raise ConfigError(f"{name}: puerto fuera de rango (1-{MAX_PORT}): {port}")
    for network in cfg.trusted_networks:
        try:
            ipaddress.ip_network(network, strict=False)
        except ValueError as exc:
            raise ConfigError(f"trusted_networks: red inválida {network!r}: {exc}") from exc
    if cfg.log_level not in _LOG_LEVELS:
        raise ConfigError(f"log_level: debe ser uno de {_LOG_LEVELS}: {cfg.log_level!r}")
    if bool(cfg.tls_cert) != bool(cfg.tls_key):
        raise ConfigError("tls_cert y tls_key deben configurarse juntos")
    for name in _PATH_FIELDS:
        value = getattr(cfg, name)
        if not os.path.isabs(value):
            raise ConfigError(f"{name}: se esperaba una ruta absoluta: {value!r}")
    if not (cfg.subs_url.startswith("http://") or cfg.subs_url.startswith("https://")):
        raise ConfigError(f"subs_url: se esperaba una URL http(s): {cfg.subs_url!r}")
    if not (cfg.yts_url.startswith("http://") or cfg.yts_url.startswith("https://")):
        raise ConfigError(f"yts_url: se esperaba una URL http(s): {cfg.yts_url!r}")
    if cfg.subs_timeout_s < 1:
        raise ConfigError(f"subs_timeout_s: debe ser al menos 1: {cfg.subs_timeout_s}")
    if not 0 < cfg.subs_min_coverage <= 1:
        raise ConfigError(
            "subs_min_coverage: debe estar entre 0 (sin incluir) y 1: "
            f"{cfg.subs_min_coverage}"
        )
    if cfg.subs_max_candidates < 1:
        raise ConfigError(
            f"subs_max_candidates: debe ser al menos 1: {cfg.subs_max_candidates}"
        )
    if not cfg.subs_sources:
        raise ConfigError("subs_sources: no puede estar vacía")
    if len(set(cfg.subs_sources)) != len(cfg.subs_sources):
        raise ConfigError("subs_sources: sin valores repetidos")
    for source in cfg.subs_sources:
        if source not in subs.SOURCES:
            raise ConfigError(
                f"subs_sources: fuente desconocida {source!r}. Válidas: {subs.SOURCES}"
            )
    for root in cfg.browse_roots:
        if not os.path.isabs(root):
            raise ConfigError(f"browse_roots: se esperaba una ruta absoluta: {root!r}")
    for mapping in cfg.path_maps:
        if not os.path.isabs(mapping.linux):
            raise ConfigError(f"path_map.linux: se esperaba una ruta absoluta: {mapping.linux!r}")


def load_config(path: str | None = None) -> Config:
    """Carga la configuración desde TOML; sin fichero devuelve los valores por defecto."""
    if path is None:
        path = os.environ.get("ORXATA_CONFIG") or DEFAULT_CONFIG_PATH
    if not os.path.exists(path):
        return Config()
    try:
        with open(path, "rb") as handle:
            raw = tomllib.load(handle)
    except tomllib.TOMLDecodeError as exc:
        raise ConfigError(f"TOML mal formado en {path}: {exc}") from exc
    values: dict[str, object] = {}
    for key, value in raw.items():
        if key == "path_map":
            values["path_maps"] = _parse_path_maps(value)
        elif key in _CONFIG_TYPES:
            values[key] = _coerce_config(key, value)
        else:
            raise ConfigError(f"clave desconocida: {key!r}. Claves válidas: {_config_valid_keys()}")
    cfg = Config(**values)
    _validate_config(cfg)
    return cfg


@dataclass
class Settings:
    """Ajustes de ejecución modificables en caliente."""

    down_limit_kib: int = 0
    up_limit_kib: int = 0
    rss_hidden_languages: list[str] = field(default_factory=list)
    max_active_downloads: int = 3
    search_tabs_max: int = 20
    temp_seed_ratio: float = 1.0
    temp_seed_hours: float = 24.0
    temp_autoremove_days: int = 14
    min_free_gb: float = 20.0
    upnp: bool = True
    blocklist_enabled: bool = False
    blocklist_url: str = "https://github.com/Naunter/BT_BlockLists/raw/master/bt_blocklists.gz"
    default_kind: str = "puntual"
    default_share_sub: str = ""
    notify_finished: bool = True
    notify_errors: bool = True


_SETTINGS_FIELDS = {f.name for f in fields(Settings)}
_SETTINGS_BOOL = {
    "upnp",
    "blocklist_enabled",
    "notify_finished",
    "notify_errors",
}
_SETTINGS_INT_MIN = {
    "down_limit_kib": 0,
    "up_limit_kib": 0,
    "temp_autoremove_days": 0,
    "max_active_downloads": 1,
    "search_tabs_max": 1,
}
_SETTINGS_INT_MAX = {
    "search_tabs_max": 100,
}
_SETTINGS_FLOAT_MIN = {
    "temp_seed_ratio": 0.0,
    "temp_seed_hours": 0.0,
    "min_free_gb": 0.0,
}
_SETTINGS_ENUM = {
    "default_kind": KINDS,
}
_SETTINGS_TEXT = {"blocklist_url", "default_share_sub"}


def _coerce_hidden_languages(value: object) -> list[str]:
    """Valida la lista de idiomas ocultos y la devuelve en minúsculas."""
    if not isinstance(value, (list, tuple)):
        raise ValueError("rss_hidden_languages: se esperaba una lista de códigos de idioma")
    tokens = []
    for raw in value:
        if not isinstance(raw, str):
            raise ValueError(
                "rss_hidden_languages: cada valor debe ser un código de idioma de 2 o 3 letras o @india"
            )
        token = raw.strip().lower()
        if not _LANGUAGE_TOKEN_RE.match(token):
            raise ValueError(
                "rss_hidden_languages: cada valor debe ser un código de idioma de 2 o 3 letras o @india"
            )
        tokens.append(token)
    if len(set(tokens)) != len(tokens):
        raise ValueError("rss_hidden_languages: sin valores repetidos")
    if len(tokens) > _MAX_HIDDEN_LANGUAGES:
        raise ValueError(f"rss_hidden_languages: como mucho {_MAX_HIDDEN_LANGUAGES} valores")
    return tokens


def _coerce_setting(key: str, value: object) -> object:
    if key == "rss_hidden_languages":
        return _coerce_hidden_languages(value)
    if key in _SETTINGS_BOOL:
        if not isinstance(value, bool):
            raise ValueError(f"{key}: se esperaba true o false")
        return value
    if key in _SETTINGS_INT_MIN:
        if isinstance(value, bool) or not isinstance(value, int):
            raise ValueError(f"{key}: se esperaba un entero")
        if value < _SETTINGS_INT_MIN[key]:
            raise ValueError(f"{key}: debe ser mayor o igual que {_SETTINGS_INT_MIN[key]}")
        top = _SETTINGS_INT_MAX.get(key)
        if top is not None and value > top:
            raise ValueError(f"{key}: debe ser menor o igual que {top}")
        return value
    if key in _SETTINGS_FLOAT_MIN:
        if isinstance(value, bool) or not isinstance(value, (int, float)):
            raise ValueError(f"{key}: se esperaba un número")
        if value < _SETTINGS_FLOAT_MIN[key]:
            raise ValueError(f"{key}: debe ser mayor o igual que {_SETTINGS_FLOAT_MIN[key]}")
        return float(value)
    if key in _SETTINGS_ENUM:
        if not isinstance(value, str) or value not in _SETTINGS_ENUM[key]:
            raise ValueError(f"{key}: valores admitidos {_SETTINGS_ENUM[key]}")
        return value
    if key in _SETTINGS_TEXT:
        if not isinstance(value, str):
            raise ValueError(f"{key}: se esperaba texto")
        return value
    raise ValueError(f"clave desconocida: {key}")


def settings_from_dict(data: dict, base: Settings | None = None) -> Settings:
    """Aplica sobre `base` (o los valores por defecto) solo las claves presentes y valida."""
    if base is None:
        base = Settings()
    values = {f.name: getattr(base, f.name) for f in fields(Settings)}
    values["rss_hidden_languages"] = list(values["rss_hidden_languages"])
    for key, value in data.items():
        if key == "rss_interval_min":
            # Clave antigua: el intervalo pasó a cada feed; se ignora sin error.
            continue
        if key not in _SETTINGS_FIELDS:
            raise ValueError(f"clave desconocida: {key!r}. Claves válidas: {sorted(_SETTINGS_FIELDS)}")
        values[key] = _coerce_setting(key, value)
    return Settings(**values)


def settings_to_dict(settings: Settings) -> dict:
    """Devuelve un dict JSON-serializable con todos los ajustes."""
    return asdict(settings)
