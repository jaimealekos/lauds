"""Persistencia en SQLite: torrents, totales, tráfico, ajustes, búsqueda y RSS."""

from __future__ import annotations

import json
import os
import sqlite3
import dataclasses
from dataclasses import dataclass

from orxata.config import Settings, settings_from_dict, settings_to_dict
from orxata.destinations import Destination

SCHEMA_VERSION = 7

_DEFAULT_MAX_ITEMS = 100
_DEFAULT_INTERVAL_MIN = 60

_SCHEMA = f"""
CREATE TABLE IF NOT EXISTS torrents (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    share_sub TEXT,
    save_path TEXT NOT NULL,
    move_to TEXT,
    added_at INTEGER NOT NULL,
    finished_at INTEGER,
    moved INTEGER NOT NULL DEFAULT 0,
    seeding_stopped_at INTEGER,
    guard TEXT,
    user_paused INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS torrent_totals (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    uploaded INTEGER NOT NULL,
    downloaded INTEGER NOT NULL,
    seeding_seconds INTEGER NOT NULL,
    removed_at INTEGER
);
CREATE TABLE IF NOT EXISTS traffic (
    hour INTEGER PRIMARY KEY,
    up INTEGER NOT NULL,
    down INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    data TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS kv (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS search_tabs (
    id TEXT PRIMARY KEY,
    query TEXT NOT NULL,
    category TEXT NOT NULL,
    plugins_json TEXT,
    at INTEGER NOT NULL,
    status TEXT NOT NULL,
    engines_json TEXT NOT NULL,
    results_json TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS saved_searches (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    query TEXT NOT NULL,
    category TEXT NOT NULL,
    UNIQUE (query, category)
);
CREATE TABLE IF NOT EXISTS plugins (
    name TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL DEFAULT 0,
    source_url TEXT
);
CREATE TABLE IF NOT EXISTS rss_feeds (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    url TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_checked INTEGER,
    last_error TEXT,
    kind TEXT NOT NULL DEFAULT 'rss',
    max_items INTEGER NOT NULL DEFAULT {_DEFAULT_MAX_ITEMS},
    interval_min INTEGER NOT NULL DEFAULT {_DEFAULT_INTERVAL_MIN},
    items_json TEXT,
    quick_puntual INTEGER NOT NULL DEFAULT 0,
    position INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS rss_rules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    feed_id INTEGER REFERENCES rss_feeds(id) ON DELETE SET NULL,
    include TEXT NOT NULL,
    exclude TEXT NOT NULL DEFAULT '',
    kind TEXT NOT NULL,
    share_sub TEXT,
    move_to TEXT,
    enabled INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS rss_seen (
    feed_id INTEGER NOT NULL REFERENCES rss_feeds(id) ON DELETE CASCADE,
    guid TEXT NOT NULL,
    at INTEGER NOT NULL,
    PRIMARY KEY (feed_id, guid)
);
CREATE TABLE IF NOT EXISTS rss_history (
    feed_id INTEGER NOT NULL REFERENCES rss_feeds(id) ON DELETE CASCADE,
    guid TEXT NOT NULL,
    sort_at INTEGER NOT NULL,
    published INTEGER,
    read_at INTEGER,
    first_seen INTEGER NOT NULL,
    item_json TEXT NOT NULL,
    PRIMARY KEY (feed_id, guid)
);
CREATE INDEX IF NOT EXISTS idx_rss_history_feed_sort
    ON rss_history(feed_id, sort_at DESC);
CREATE TABLE IF NOT EXISTS destinations (
    id INTEGER PRIMARY KEY,
    label TEXT NOT NULL UNIQUE COLLATE NOCASE,
    kind TEXT NOT NULL,
    path TEXT NOT NULL,
    username TEXT NOT NULL DEFAULT '',
    password TEXT NOT NULL DEFAULT '',
    position INTEGER NOT NULL
);
"""

_BOOL_FIELDS = ("moved", "user_paused")
_SETTING_FIELDS = {f.name for f in dataclasses.fields(Settings)}
_FEED_FIELDS = (
    "name",
    "enabled",
    "last_checked",
    "last_error",
    "max_items",
    "interval_min",
    "quick_puntual",
)
_RULE_FIELDS = ("name", "feed_id", "include", "exclude", "kind", "share_sub", "move_to", "enabled")


class StoreError(Exception):
    """Error de acceso o de datos de la base de datos."""


@dataclass
class TorrentRecord:
    id: str
    name: str
    kind: str
    share_sub: str | None
    save_path: str
    move_to: str | None
    added_at: int
    finished_at: int | None = None
    moved: bool = False
    seeding_stopped_at: int | None = None
    guard: str | None = None
    user_paused: bool = False


@dataclass
class TorrentTotals:
    id: str
    name: str
    uploaded: int
    downloaded: int
    seeding_seconds: int
    removed_at: int | None


_TORRENT_UPDATABLE = {f.name for f in dataclasses.fields(TorrentRecord)} - {"id"}


def _row_to_torrent(row: sqlite3.Row) -> TorrentRecord:
    return TorrentRecord(
        id=row["id"],
        name=row["name"],
        kind=row["kind"],
        share_sub=row["share_sub"],
        save_path=row["save_path"],
        move_to=row["move_to"],
        added_at=row["added_at"],
        finished_at=row["finished_at"],
        moved=bool(row["moved"]),
        seeding_stopped_at=row["seeding_stopped_at"],
        guard=row["guard"],
        user_paused=bool(row["user_paused"]),
    )


def _row_to_totals(row: sqlite3.Row) -> TorrentTotals:
    return TorrentTotals(
        id=row["id"],
        name=row["name"],
        uploaded=row["uploaded"],
        downloaded=row["downloaded"],
        seeding_seconds=row["seeding_seconds"],
        removed_at=row["removed_at"],
    )


def _row_to_feed(row: sqlite3.Row) -> dict:
    return {
        "id": row["id"],
        "url": row["url"],
        "name": row["name"],
        "enabled": bool(row["enabled"]),
        "last_checked": row["last_checked"],
        "last_error": row["last_error"],
        "kind": row["kind"],
        "max_items": row["max_items"],
        "interval_min": row["interval_min"],
        "quick_puntual": bool(row["quick_puntual"]),
    }


def _row_to_rule(row: sqlite3.Row) -> dict:
    return {
        "id": row["id"],
        "name": row["name"],
        "feed_id": row["feed_id"],
        "include": row["include"],
        "exclude": row["exclude"],
        "kind": row["kind"],
        "share_sub": row["share_sub"],
        "move_to": row["move_to"],
        "enabled": bool(row["enabled"]),
    }


def _row_to_destination(row: sqlite3.Row) -> Destination:
    return Destination(
        id=row["id"],
        label=row["label"],
        kind=row["kind"],
        path=row["path"],
        username=row["username"],
        password=row["password"],
    )


def _loads(value: str, message: str):
    """Decodifica un JSON guardado; StoreError si está roto."""
    try:
        return json.loads(value)
    except json.JSONDecodeError as exc:
        raise StoreError(f"{message}: {exc}") from exc


class Store:
    """Acceso a la base de datos SQLite de orxata."""

    def __init__(self, db_path: str):
        self._path = db_path
        directory = os.path.dirname(db_path)
        if directory:
            os.makedirs(directory, exist_ok=True)
        self._conn = sqlite3.connect(db_path, check_same_thread=False)
        self._conn.row_factory = sqlite3.Row
        self._conn.execute("PRAGMA journal_mode=WAL")
        self._conn.execute("PRAGMA synchronous=NORMAL")
        self._conn.execute("PRAGMA foreign_keys=ON")
        version = self._conn.execute("PRAGMA user_version").fetchone()[0]
        if version > SCHEMA_VERSION:
            self._conn.close()
            raise StoreError(
                f"La base de datos {db_path} es de una versión más nueva "
                f"({version}); actualiza orxata"
            )
        if version < SCHEMA_VERSION:
            # El esquema es idempotente: crea las tablas que falten.
            with self._conn:
                self._conn.executescript(_SCHEMA)
            self._migrate(version)

    def close(self) -> None:
        """Cierra la conexión con la base de datos."""
        self._conn.close()

    # torrents

    def add_torrent(self, rec: TorrentRecord) -> None:
        """Registra un torrent; falla si su id ya existe."""
        try:
            with self._conn:
                self._conn.execute(
                    "INSERT INTO torrents (id, name, kind, share_sub, save_path, move_to,"
                    " added_at, finished_at, moved, seeding_stopped_at, guard, user_paused)"
                    " VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
                    (
                        rec.id,
                        rec.name,
                        rec.kind,
                        rec.share_sub,
                        rec.save_path,
                        rec.move_to,
                        rec.added_at,
                        rec.finished_at,
                        int(rec.moved),
                        rec.seeding_stopped_at,
                        rec.guard,
                        int(rec.user_paused),
                    ),
                )
        except sqlite3.IntegrityError as exc:
            raise StoreError(f"El torrent {rec.id} ya está registrado") from exc

    def get_torrent(self, id: str) -> TorrentRecord | None:
        """Devuelve el torrent o None si no existe."""
        row = self._conn.execute("SELECT * FROM torrents WHERE id = ?", (id,)).fetchone()
        return _row_to_torrent(row) if row is not None else None

    def list_torrents(self) -> list[TorrentRecord]:
        """Lista los torrents por fecha de alta ascendente."""
        rows = self._conn.execute(
            "SELECT * FROM torrents ORDER BY added_at ASC, rowid ASC"
        ).fetchall()
        return [_row_to_torrent(row) for row in rows]

    def update_torrent(self, id: str, **fields) -> None:
        """Actualiza campos del torrent; falla si no existe o el campo es desconocido."""
        unknown = set(fields) - _TORRENT_UPDATABLE
        if unknown:
            raise StoreError(f"Campo desconocido: {sorted(unknown)[0]}")
        with self._conn:
            if not self._exists("torrents", id):
                raise StoreError(f"El torrent {id} no está registrado")
            if fields:
                self._update("torrents", id, fields, _BOOL_FIELDS)

    def delete_torrent(self, id: str) -> None:
        """Borra el torrent; no falla si no existe."""
        with self._conn:
            self._conn.execute("DELETE FROM torrents WHERE id = ?", (id,))

    # totales por torrent

    def upsert_totals(
        self, id: str, name: str, uploaded: int, downloaded: int, seeding_seconds: int
    ) -> None:
        """Crea o reemplaza los totales acumulados de un torrent."""
        with self._conn:
            self._conn.execute(
                "INSERT INTO torrent_totals (id, name, uploaded, downloaded, seeding_seconds,"
                " removed_at) VALUES (?, ?, ?, ?, ?, NULL)"
                " ON CONFLICT(id) DO UPDATE SET name=excluded.name, uploaded=excluded.uploaded,"
                " downloaded=excluded.downloaded, seeding_seconds=excluded.seeding_seconds",
                (id, name, uploaded, downloaded, seeding_seconds),
            )

    def mark_totals_removed(self, id: str, at: int) -> None:
        """Fija la fecha de borrado de los totales de un torrent."""
        with self._conn:
            self._conn.execute(
                "UPDATE torrent_totals SET removed_at = ? WHERE id = ?", (at, id)
            )

    def list_totals(self) -> list[TorrentTotals]:
        """Lista los totales por torrent."""
        rows = self._conn.execute(
            "SELECT * FROM torrent_totals ORDER BY name ASC, id ASC"
        ).fetchall()
        return [_row_to_totals(row) for row in rows]

    # tráfico por horas

    def add_traffic(self, hour: int, up: int, down: int) -> None:
        """Suma el tráfico a la hora indicada."""
        with self._conn:
            self._conn.execute(
                "INSERT INTO traffic (hour, up, down) VALUES (?, ?, ?)"
                " ON CONFLICT(hour) DO UPDATE SET up=up + excluded.up, down=down + excluded.down",
                (hour, up, down),
            )

    def traffic_range(self, start_hour: int, end_hour: int) -> list[tuple[int, int, int]]:
        """Devuelve las filas con start ≤ hour < end, ascendente."""
        rows = self._conn.execute(
            "SELECT hour, up, down FROM traffic WHERE hour >= ? AND hour < ? ORDER BY hour ASC",
            (start_hour, end_hour),
        ).fetchall()
        return [(row["hour"], row["up"], row["down"]) for row in rows]

    def traffic_totals(self) -> tuple[int, int, int | None]:
        """Devuelve (up total, down total, primera hora o None)."""
        row = self._conn.execute(
            "SELECT COALESCE(SUM(up), 0) AS up, COALESCE(SUM(down), 0) AS down, MIN(hour) AS first"
            " FROM traffic"
        ).fetchone()
        return (row["up"], row["down"], row["first"])

    # ajustes y kv

    def load_settings(self) -> Settings:
        """Carga los ajustes; sin nada guardado devuelve los valores por defecto."""
        row = self._conn.execute("SELECT data FROM settings WHERE id = 1").fetchone()
        if row is None:
            return Settings()
        try:
            data = json.loads(row["data"])
        except json.JSONDecodeError as exc:
            raise StoreError(f"Ajustes guardados ilegibles: {exc}") from exc
        if not isinstance(data, dict):
            raise StoreError("Ajustes guardados no válidos: se esperaba un objeto")
        known = {key: value for key, value in data.items() if key in _SETTING_FIELDS}
        try:
            return settings_from_dict(known)
        except ValueError as exc:
            raise StoreError(f"Ajustes guardados no válidos: {exc}") from exc

    def save_settings(self, s: Settings) -> None:
        """Guarda los ajustes como JSON."""
        payload = json.dumps(settings_to_dict(s))
        with self._conn:
            self._conn.execute(
                "INSERT INTO settings (id, data) VALUES (1, ?)"
                " ON CONFLICT(id) DO UPDATE SET data=excluded.data",
                (payload,),
            )

    def kv_get(self, key: str, default=None):
        """Devuelve el valor JSON de la clave o el valor por defecto."""
        row = self._conn.execute("SELECT value FROM kv WHERE key = ?", (key,)).fetchone()
        if row is None:
            return default
        try:
            return json.loads(row["value"])
        except json.JSONDecodeError as exc:
            raise StoreError(f"Valor guardado ilegible para {key}: {exc}") from exc

    def kv_set(self, key: str, value) -> None:
        """Guarda un valor JSON en la clave."""
        with self._conn:
            self._conn.execute(
                "INSERT INTO kv (key, value) VALUES (?, ?)"
                " ON CONFLICT(key) DO UPDATE SET value=excluded.value",
                (key, json.dumps(value)),
            )

    # pestañas de búsqueda

    def add_search_tab(self, tab: dict, keep: int) -> None:
        """Guarda una pestaña y borra las más antiguas hasta dejar `keep`."""
        with self._conn:
            self._conn.execute(
                "INSERT INTO search_tabs (id, query, category, plugins_json, at, status,"
                " engines_json, results_json) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                (
                    tab["id"],
                    tab["query"],
                    tab["category"],
                    None if tab.get("plugins") is None else json.dumps(tab["plugins"]),
                    tab["at"],
                    tab["status"],
                    json.dumps(tab.get("engines") or {}),
                    json.dumps(tab.get("results") or []),
                ),
            )
            self._prune_search_tabs(keep)

    def update_search_tab(
        self, id: str, status: str, engines: dict, results: list
    ) -> None:
        """Actualiza estado, motores y resultados de una pestaña."""
        with self._conn:
            self._conn.execute(
                "UPDATE search_tabs SET status = ?, engines_json = ?, results_json = ?"
                " WHERE id = ?",
                (status, json.dumps(engines), json.dumps(results), id),
            )

    def list_search_tabs(self, keep: int) -> list[dict]:
        """Lista las pestañas sin resultados, de la más antigua a la más nueva."""
        with self._conn:
            self._prune_search_tabs(keep)
        rows = self._conn.execute(
            "SELECT id, query, category, plugins_json, at, status,"
            " json_array_length(results_json) AS count"
            " FROM search_tabs ORDER BY at ASC, rowid ASC"
        ).fetchall()
        return [
            {
                "id": row["id"],
                "query": row["query"],
                "category": row["category"],
                "plugins": (
                    None
                    if row["plugins_json"] is None
                    else _loads(row["plugins_json"], "Plugins guardados ilegibles")
                ),
                "at": row["at"],
                "status": row["status"],
                "count": row["count"],
            }
            for row in rows
        ]

    def get_search_tab(self, id: str) -> dict | None:
        """Devuelve la pestaña con motores y resultados, o None si no existe."""
        row = self._conn.execute(
            "SELECT * FROM search_tabs WHERE id = ?", (id,)
        ).fetchone()
        if row is None:
            return None
        return {
            "id": row["id"],
            "query": row["query"],
            "category": row["category"],
            "plugins": (
                None
                if row["plugins_json"] is None
                else _loads(row["plugins_json"], "Plugins guardados ilegibles")
            ),
            "at": row["at"],
            "status": row["status"],
            "engines": _loads(row["engines_json"], "Motores guardados ilegibles"),
            "results": _loads(row["results_json"], "Resultados guardados ilegibles"),
        }

    def remove_search_tab(self, id: str) -> bool:
        """Borra una pestaña; True si existía."""
        with self._conn:
            cur = self._conn.execute("DELETE FROM search_tabs WHERE id = ?", (id,))
        return cur.rowcount > 0

    def clear_search_tabs(self) -> None:
        """Vacía las pestañas de búsqueda."""
        with self._conn:
            self._conn.execute("DELETE FROM search_tabs")

    def interrupt_search_tabs(self) -> None:
        """Marca como canceladas las pestañas y los motores que quedaron corriendo."""
        rows = self._conn.execute(
            "SELECT id, status, engines_json FROM search_tabs"
        ).fetchall()
        with self._conn:
            for row in rows:
                engines = _loads(row["engines_json"], "Motores guardados ilegibles")
                cancelled = {
                    name: "cancelled" if state == "running" else state
                    for name, state in engines.items()
                }
                if row["status"] != "running" and cancelled == engines:
                    continue
                self._conn.execute(
                    "UPDATE search_tabs SET status = 'cancelled', engines_json = ?"
                    " WHERE id = ?",
                    (json.dumps(cancelled), row["id"]),
                )

    def list_saved_searches(self) -> list[dict]:
        """Búsquedas guardadas en orden de alta."""
        rows = self._conn.execute(
            "SELECT query, category FROM saved_searches ORDER BY id ASC"
        ).fetchall()
        return [{"query": row["query"], "category": row["category"]} for row in rows]

    def add_saved_search(self, query: str, category: str) -> None:
        """Guarda una búsqueda; repetirla no la duplica."""
        with self._conn:
            self._conn.execute(
                "INSERT OR IGNORE INTO saved_searches (query, category) VALUES (?, ?)",
                (query, category),
            )

    def remove_saved_search(self, query: str, category: str) -> None:
        """Borra una búsqueda guardada."""
        with self._conn:
            self._conn.execute(
                "DELETE FROM saved_searches WHERE query = ? AND category = ?",
                (query, category),
            )

    def get_plugin_state(self, name: str) -> dict | None:
        """Devuelve el estado guardado de un plugin o None."""
        row = self._conn.execute(
            "SELECT enabled, source_url FROM plugins WHERE name = ?", (name,)
        ).fetchone()
        if row is None:
            return None
        return {"enabled": bool(row["enabled"]), "source_url": row["source_url"]}

    def set_plugin_state(self, name: str, enabled: bool, source_url: str | None) -> None:
        """Guarda el estado de un plugin."""
        with self._conn:
            self._conn.execute(
                "INSERT INTO plugins (name, enabled, source_url) VALUES (?, ?, ?)"
                " ON CONFLICT(name) DO UPDATE SET enabled=excluded.enabled,"
                " source_url=excluded.source_url",
                (name, int(bool(enabled)), source_url),
            )

    def delete_plugin_state(self, name: str) -> None:
        """Borra el estado guardado de un plugin."""
        with self._conn:
            self._conn.execute("DELETE FROM plugins WHERE name = ?", (name,))

    # RSS

    def add_feed(
        self,
        url: str,
        name: str,
        kind: str = "rss",
        max_items: int = _DEFAULT_MAX_ITEMS,
        interval_min: int = _DEFAULT_INTERVAL_MIN,
    ) -> dict:
        """Añade un feed al final; falla si la url ya existe."""
        try:
            with self._conn:
                position = self._conn.execute(
                    "SELECT COALESCE(MAX(position), 0) + 1 FROM rss_feeds"
                ).fetchone()[0]
                cur = self._conn.execute(
                    "INSERT INTO rss_feeds (url, name, kind, max_items, interval_min, position)"
                    " VALUES (?, ?, ?, ?, ?, ?)",
                    (url, name, kind, max_items, interval_min, position),
                )
                row = self._conn.execute(
                    "SELECT * FROM rss_feeds WHERE id = ?", (cur.lastrowid,)
                ).fetchone()
        except sqlite3.IntegrityError as exc:
            raise StoreError("Ese feed ya está registrado.") from exc
        return _row_to_feed(row)

    def list_feeds(self) -> list[dict]:
        """Lista los feeds por posición y, a igualdad, por orden de alta."""
        rows = self._conn.execute(
            "SELECT * FROM rss_feeds ORDER BY position ASC, id ASC"
        ).fetchall()
        return [_row_to_feed(row) for row in rows]

    def get_feed(self, id: int) -> dict | None:
        """Devuelve el feed o None si no existe."""
        row = self._conn.execute(
            "SELECT * FROM rss_feeds WHERE id = ?", (id,)
        ).fetchone()
        return _row_to_feed(row) if row is not None else None

    def reorder_feeds(self, ids: list[int]) -> None:
        """Reordena los feeds según `ids` (todos, sin repetidos).

        `ids` debe ser exactamente el conjunto de feeds existentes; si no,
        StoreError. Asigna `position = índice + 1` en una transacción.
        """
        existing = [
            row["id"] for row in self._conn.execute("SELECT id FROM rss_feeds").fetchall()
        ]
        is_int_list = isinstance(ids, list) and all(
            isinstance(item, int) and not isinstance(item, bool) for item in ids
        )
        if (
            not is_int_list
            or len(ids) != len(set(ids))
            or set(ids) != set(existing)
        ):
            raise StoreError(
                "ids debe traer exactamente los feeds existentes, sin repetidos"
            )
        with self._conn:
            for index, feed_id in enumerate(ids):
                self._conn.execute(
                    "UPDATE rss_feeds SET position = ? WHERE id = ?",
                    (index + 1, feed_id),
                )

    def update_feed(self, id: int, **fields) -> dict:
        """Actualiza campos del feed y lo devuelve."""
        unknown = set(fields) - set(_FEED_FIELDS)
        if unknown:
            raise StoreError(f"Campo desconocido: {sorted(unknown)[0]}")
        with self._conn:
            row = self._conn.execute("SELECT * FROM rss_feeds WHERE id = ?", (id,)).fetchone()
            if row is None:
                raise StoreError(f"El feed {id} no está registrado")
            if fields:
                self._update("rss_feeds", id, fields, ("enabled", "quick_puntual"))
                row = self._conn.execute("SELECT * FROM rss_feeds WHERE id = ?", (id,)).fetchone()
        return _row_to_feed(row)

    def delete_feed(self, id: int) -> None:
        """Borra el feed, sus vistos y desvincula sus reglas."""
        with self._conn:
            self._conn.execute("DELETE FROM rss_feeds WHERE id = ?", (id,))

    def save_feed_items(self, feed_id: int, items: list[dict]) -> None:
        """Guarda la última lectura de un feed como JSON."""
        with self._conn:
            self._conn.execute(
                "UPDATE rss_feeds SET items_json = ? WHERE id = ?",
                (json.dumps(items), feed_id),
            )

    def feed_items(self, feed_id: int) -> list[dict]:
        """Última lectura guardada de un feed; [] si no hay o no existe."""
        row = self._conn.execute(
            "SELECT items_json FROM rss_feeds WHERE id = ?", (feed_id,)
        ).fetchone()
        if row is None or not row["items_json"]:
            return []
        try:
            data = json.loads(row["items_json"])
        except json.JSONDecodeError as exc:
            raise StoreError(f"Elementos guardados ilegibles: {exc}") from exc
        return data if isinstance(data, list) else []

    def save_feed_history(self, feed_id: int, items: list[dict], now: int) -> None:
        """Guarda o actualiza el histórico de un feed.

        Conserva de cada elemento ya guardado su `added`, su `sort_at`, su
        `first_seen` y si estaba leído; lo nuevo nace sin leer.
        """
        prepared = []
        guids = []
        for item in items:
            guid = item.get("guid")
            if not isinstance(guid, str) or not guid:
                continue
            guids.append(guid)
        existing: dict[str, sqlite3.Row] = {}
        for start in range(0, len(guids), 400):
            chunk = guids[start : start + 400]
            placeholders = ",".join("?" for _ in chunk)
            rows = self._conn.execute(
                f"SELECT guid, item_json, sort_at, first_seen, read_at"
                f" FROM rss_history WHERE feed_id = ? AND guid IN ({placeholders})",
                (feed_id, *chunk),
            ).fetchall()
            for row in rows:
                existing[row["guid"]] = row
        for item in items:
            guid = item.get("guid")
            if not isinstance(guid, str) or not guid:
                continue
            entry = dict(item)
            published = entry.get("published")
            if isinstance(published, bool) or not isinstance(published, int):
                published = None
            old = existing.get(guid)
            if old is not None:
                try:
                    old_item = json.loads(old["item_json"])
                except json.JSONDecodeError:
                    old_item = {}
                old_added = old_item.get("added") if isinstance(old_item, dict) else None
                if isinstance(old_added, int) and not isinstance(old_added, bool):
                    entry["added"] = old_added
                sort_at = old["sort_at"]
                first_seen = old["first_seen"]
                read_at = old["read_at"]
            else:
                added = entry.get("added")
                if isinstance(added, bool) or not isinstance(added, int):
                    added = published if published is not None else now
                sort_at = added
                first_seen = now
                read_at = None
            prepared.append(
                (
                    feed_id,
                    guid,
                    sort_at,
                    published,
                    read_at,
                    first_seen,
                    json.dumps(entry),
                )
            )
        if not prepared:
            return
        with self._conn:
            self._conn.executemany(
                "INSERT INTO rss_history"
                " (feed_id, guid, sort_at, published, read_at, first_seen, item_json)"
                " VALUES (?, ?, ?, ?, ?, ?, ?)"
                " ON CONFLICT(feed_id, guid) DO UPDATE SET"
                " sort_at = excluded.sort_at,"
                " published = excluded.published,"
                " item_json = excluded.item_json",
                prepared,
            )

    def feed_history(
        self, feed_id: int, offset: int = 0, limit: int | None = None
    ) -> list[dict]:
        """Página del histórico, de lo más reciente a lo más antiguo.

        Cada entrada es `{"item": dict, "read": bool}`. Sin `limit`, devuelve
        todo el histórico.
        """
        sql = (
            "SELECT item_json, read_at FROM rss_history"
            " WHERE feed_id = ? ORDER BY sort_at DESC, rowid ASC"
        )
        params: list = [feed_id]
        if limit is not None:
            sql += " LIMIT ? OFFSET ?"
            params.extend([limit, offset])
        rows = self._conn.execute(sql, params).fetchall()
        result = []
        for row in rows:
            try:
                item = json.loads(row["item_json"])
            except json.JSONDecodeError as exc:
                raise StoreError(f"Histórico ilegible: {exc}") from exc
            result.append({"item": item, "read": row["read_at"] is not None})
        return result

    def feed_history_count(self, feed_id: int) -> int:
        """Número de elementos guardados en el histórico de un feed."""
        row = self._conn.execute(
            "SELECT COUNT(*) FROM rss_history WHERE feed_id = ?", (feed_id,)
        ).fetchone()
        return int(row[0])

    def feed_unread_count(self, feed_id: int) -> int:
        """Elementos del histórico que aún no se han marcado como leídos."""
        row = self._conn.execute(
            "SELECT COUNT(*) FROM rss_history WHERE feed_id = ? AND read_at IS NULL",
            (feed_id,),
        ).fetchone()
        return int(row[0])

    def mark_feed_history_read(
        self, feed_id: int, guids: list[str], at: int
    ) -> None:
        """Marca como leídos los elementos del histórico con esos guids."""
        if not guids:
            return
        with self._conn:
            for start in range(0, len(guids), 400):
                chunk = guids[start : start + 400]
                placeholders = ",".join("?" for _ in chunk)
                self._conn.execute(
                    f"UPDATE rss_history SET read_at = ?"
                    f" WHERE feed_id = ? AND read_at IS NULL"
                    f" AND guid IN ({placeholders})",
                    (at, feed_id, *chunk),
                )

    def mark_all_feed_history_read(self, feed_id: int, at: int) -> None:
        """Marca como leído todo el histórico de un feed."""
        with self._conn:
            self._conn.execute(
                "UPDATE rss_history SET read_at = ?"
                " WHERE feed_id = ? AND read_at IS NULL",
                (at, feed_id),
            )

    def add_rule(self, rule: dict) -> dict:
        """Añade una regla RSS sin id y la devuelve con id."""
        unknown = set(rule) - set(_RULE_FIELDS) - {"id"}
        if unknown:
            raise StoreError(f"Campo desconocido: {sorted(unknown)[0]}")
        values = (
            rule.get("name", ""),
            rule.get("feed_id"),
            rule.get("include", ""),
            rule.get("exclude", ""),
            rule.get("kind", ""),
            rule.get("share_sub"),
            rule.get("move_to"),
            int(bool(rule.get("enabled", True))),
        )
        with self._conn:
            cur = self._conn.execute(
                "INSERT INTO rss_rules (name, feed_id, include, exclude, kind, share_sub,"
                " move_to, enabled) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
                values,
            )
            row = self._conn.execute(
                "SELECT * FROM rss_rules WHERE id = ?", (cur.lastrowid,)
            ).fetchone()
        return _row_to_rule(row)

    def list_rules(self) -> list[dict]:
        """Lista las reglas RSS por orden de alta."""
        rows = self._conn.execute("SELECT * FROM rss_rules ORDER BY id ASC").fetchall()
        return [_row_to_rule(row) for row in rows]

    def update_rule(self, id: int, rule: dict) -> dict:
        """Reemplaza los campos de una regla y la devuelve."""
        unknown = set(rule) - set(_RULE_FIELDS) - {"id"}
        if unknown:
            raise StoreError(f"Campo desconocido: {sorted(unknown)[0]}")
        fields = {key: rule[key] for key in _RULE_FIELDS if key in rule}
        with self._conn:
            row = self._conn.execute("SELECT * FROM rss_rules WHERE id = ?", (id,)).fetchone()
            if row is None:
                raise StoreError(f"La regla {id} no está registrada")
            if fields:
                self._update("rss_rules", id, fields, ("enabled",))
                row = self._conn.execute("SELECT * FROM rss_rules WHERE id = ?", (id,)).fetchone()
        return _row_to_rule(row)

    def delete_rule(self, id: int) -> None:
        """Borra una regla; no falla si no existe."""
        with self._conn:
            self._conn.execute("DELETE FROM rss_rules WHERE id = ?", (id,))

    def is_seen(self, feed_id: int, guid: str) -> bool:
        """Indica si el elemento ya se vio."""
        row = self._conn.execute(
            "SELECT 1 FROM rss_seen WHERE feed_id = ? AND guid = ?", (feed_id, guid)
        ).fetchone()
        return row is not None

    def mark_seen(self, feed_id: int, guids: list[str], at: int) -> None:
        """Marca elementos como vistos."""
        with self._conn:
            self._conn.executemany(
                "INSERT OR REPLACE INTO rss_seen (feed_id, guid, at) VALUES (?, ?, ?)",
                [(feed_id, guid, at) for guid in guids],
            )

    def touch_seen(self, feed_id: int, guids: list[str], at: int) -> None:
        """Actualiza la fecha de los vistos que siguen en la lista del feed."""
        if not guids:
            return
        with self._conn:
            for start in range(0, len(guids), 400):
                chunk = guids[start : start + 400]
                placeholders = ",".join("?" for _ in chunk)
                self._conn.execute(
                    f"UPDATE rss_seen SET at = ?"
                    f" WHERE feed_id = ? AND guid IN ({placeholders})",
                    (at, feed_id, *chunk),
                )

    def prune_seen(self, older_than: int) -> None:
        """Borra los vistos anteriores a la fecha indicada."""
        with self._conn:
            self._conn.execute("DELETE FROM rss_seen WHERE at < ?", (older_than,))

    # destinos de procesado

    def list_destinations(self) -> list[Destination]:
        """Lista los destinos por posición y, a igualdad, por orden de alta."""
        rows = self._conn.execute(
            "SELECT * FROM destinations ORDER BY position ASC, id ASC"
        ).fetchall()
        return [_row_to_destination(row) for row in rows]

    def get_destination(self, id: int) -> Destination | None:
        """Devuelve el destino o None si no existe."""
        row = self._conn.execute(
            "SELECT * FROM destinations WHERE id = ?", (id,)
        ).fetchone()
        return _row_to_destination(row) if row is not None else None

    def add_destination(
        self, label: str, kind: str, path: str, username: str, password: str
    ) -> Destination:
        """Añade un destino al final; falla si la etiqueta ya existe."""
        try:
            with self._conn:
                position = self._conn.execute(
                    "SELECT COALESCE(MAX(position), 0) + 1 FROM destinations"
                ).fetchone()[0]
                cur = self._conn.execute(
                    "INSERT INTO destinations (label, kind, path, username, password,"
                    " position) VALUES (?, ?, ?, ?, ?, ?)",
                    (label, kind, path, username, password, position),
                )
                row = self._conn.execute(
                    "SELECT * FROM destinations WHERE id = ?", (cur.lastrowid,)
                ).fetchone()
        except sqlite3.IntegrityError as exc:
            raise StoreError(f"Ya hay un destino llamado «{label}».") from exc
        return _row_to_destination(row)

    def update_destination(
        self,
        id: int,
        label: str,
        kind: str,
        path: str,
        username: str,
        password: str | None,
    ) -> Destination:
        """Actualiza un destino; `password=None` conserva la contraseña actual."""
        with self._conn:
            row = self._conn.execute(
                "SELECT * FROM destinations WHERE id = ?", (id,)
            ).fetchone()
            if row is None:
                raise StoreError(f"El destino {id} no está registrado")
            current = _row_to_destination(row)
            if password is None:
                password = current.password
            self._conn.execute(
                "UPDATE destinations SET label = ?, kind = ?, path = ?, username = ?,"
                " password = ? WHERE id = ?",
                (label, kind, path, username, password, id),
            )
        return self.get_destination(id)

    def remove_destination(self, id: int) -> bool:
        """Borra un destino; True si existía."""
        with self._conn:
            cur = self._conn.execute("DELETE FROM destinations WHERE id = ?", (id,))
        return cur.rowcount > 0

    # utilidades internas

    def _migrate(self, from_version: int) -> None:
        """Sube el esquema a la versión actual en una transacción explícita."""
        self._conn.execute("BEGIN")
        try:
            if from_version < 2:
                self._upgrade_to_2()
            if from_version < 3:
                self._upgrade_to_3()
            if from_version < 4:
                self._upgrade_to_4()
            if from_version < 5:
                self._upgrade_to_5()
            if from_version < 6:
                self._upgrade_to_6()
            if from_version < 7:
                self._upgrade_to_7()
            self._conn.execute(f"PRAGMA user_version = {SCHEMA_VERSION}")
            self._conn.execute("COMMIT")
        except Exception:
            self._conn.execute("ROLLBACK")
            raise

    def _upgrade_to_2(self) -> None:
        """Añade a rss_feeds las columnas del esquema 2 que falten (idempotente)."""
        existing = {
            row["name"]
            for row in self._conn.execute("PRAGMA table_info(rss_feeds)").fetchall()
        }
        for name, definition in (
            ("kind", "TEXT NOT NULL DEFAULT 'rss'"),
            ("max_items", f"INTEGER NOT NULL DEFAULT {_DEFAULT_MAX_ITEMS}"),
            ("interval_min", f"INTEGER NOT NULL DEFAULT {_DEFAULT_INTERVAL_MIN}"),
            ("items_json", "TEXT"),
        ):
            if name not in existing:
                self._conn.execute(
                    f"ALTER TABLE rss_feeds ADD COLUMN {name} {definition}"
                )
        # Import local: `rss` importa `store`, así que no puede hacerse arriba.
        from orxata.rss import FEED_DEFAULTS, feed_kind

        rows = self._conn.execute(
            "SELECT id, url, last_checked, items_json FROM rss_feeds"
        ).fetchall()
        for row in rows:
            kind = feed_kind(row["url"])
            last_checked = row["last_checked"]
            if row["items_json"] is None and last_checked is not None:
                # Sin lista guardada: se lee en el siguiente sondeo. Un feed YTS
                # cuenta como primera lectura (sus guids son nuevos y si no se
                # bajaría todo lo que encaje); uno RSS conserva sus vistos.
                last_checked = None if kind == "yts" else 0
            defaults = FEED_DEFAULTS[kind]
            self._conn.execute(
                "UPDATE rss_feeds SET kind = ?, max_items = ?, interval_min = ?,"
                " last_checked = ? WHERE id = ?",
                (kind, defaults["max_items"], defaults["interval_min"],
                 last_checked, row["id"]),
            )

    def _upgrade_to_3(self) -> None:
        """Añade a rss_feeds la columna del esquema 3 que falte (idempotente)."""
        existing = {
            row["name"]
            for row in self._conn.execute("PRAGMA table_info(rss_feeds)").fetchall()
        }
        if "quick_puntual" not in existing:
            self._conn.execute(
                "ALTER TABLE rss_feeds ADD COLUMN quick_puntual INTEGER NOT NULL DEFAULT 0"
            )

    def _upgrade_to_4(self) -> None:
        """Añade a rss_feeds la columna position del esquema 4 (idempotente).

        Al migrar, `position = id` para conservar el orden de alta actual.
        """
        existing = {
            row["name"]
            for row in self._conn.execute("PRAGMA table_info(rss_feeds)").fetchall()
        }
        if "position" not in existing:
            self._conn.execute(
                "ALTER TABLE rss_feeds ADD COLUMN position INTEGER NOT NULL DEFAULT 0"
            )
        self._conn.execute("UPDATE rss_feeds SET position = id WHERE position = 0")

    def _upgrade_to_5(self) -> None:
        """Crea la tabla de destinos del esquema 5 (idempotente)."""
        self._conn.execute(
            "CREATE TABLE IF NOT EXISTS destinations ("
            " id INTEGER PRIMARY KEY,"
            " label TEXT NOT NULL UNIQUE COLLATE NOCASE,"
            " kind TEXT NOT NULL,"
            " path TEXT NOT NULL,"
            " username TEXT NOT NULL DEFAULT '',"
            " password TEXT NOT NULL DEFAULT '',"
            " position INTEGER NOT NULL)"
        )

    def _upgrade_to_6(self) -> None:
        """Crea las pestañas de búsqueda y retira el historial (esquema 6)."""
        self._conn.execute(
            "CREATE TABLE IF NOT EXISTS search_tabs ("
            " id TEXT PRIMARY KEY,"
            " query TEXT NOT NULL,"
            " category TEXT NOT NULL,"
            " plugins_json TEXT,"
            " at INTEGER NOT NULL,"
            " status TEXT NOT NULL,"
            " engines_json TEXT NOT NULL,"
            " results_json TEXT NOT NULL)"
        )
        self._conn.execute("DROP TABLE IF EXISTS search_history")

    def _upgrade_to_7(self) -> None:
        """Crea el histórico de RSS y pasa a él las listas guardadas (esquema 7).

        Lo ya guardado se considera leído: el aviso de novedades empieza con lo
        que llegue a partir de esta versión.
        """
        self._conn.execute(
            "CREATE TABLE IF NOT EXISTS rss_history ("
            " feed_id INTEGER NOT NULL REFERENCES rss_feeds(id) ON DELETE CASCADE,"
            " guid TEXT NOT NULL,"
            " sort_at INTEGER NOT NULL,"
            " published INTEGER,"
            " read_at INTEGER,"
            " first_seen INTEGER NOT NULL,"
            " item_json TEXT NOT NULL,"
            " PRIMARY KEY (feed_id, guid))"
        )
        self._conn.execute(
            "CREATE INDEX IF NOT EXISTS idx_rss_history_feed_sort"
            " ON rss_history(feed_id, sort_at DESC)"
        )
        rows = self._conn.execute(
            "SELECT id, items_json FROM rss_feeds WHERE items_json IS NOT NULL"
        ).fetchall()
        for row in rows:
            try:
                items = json.loads(row["items_json"])
            except (TypeError, json.JSONDecodeError):
                continue
            if not isinstance(items, list):
                continue
            for item in items:
                if not isinstance(item, dict):
                    continue
                guid = item.get("guid")
                if not isinstance(guid, str) or not guid:
                    continue
                added = item.get("added")
                published = item.get("published")
                if isinstance(added, bool) or not isinstance(added, int):
                    added = None
                if isinstance(published, bool) or not isinstance(published, int):
                    published = None
                sort_at = added if added is not None else published if published is not None else 0
                self._conn.execute(
                    "INSERT OR IGNORE INTO rss_history"
                    " (feed_id, guid, sort_at, published, read_at, first_seen, item_json)"
                    " VALUES (?, ?, ?, ?, ?, ?, ?)",
                    (row["id"], guid, sort_at, published, sort_at, sort_at, json.dumps(item)),
                )

    def _prune_search_tabs(self, keep: int) -> None:
        """Borra las pestañas más antiguas por `at` y `rowid` hasta dejar `keep`."""
        self._conn.execute(
            "DELETE FROM search_tabs WHERE rowid NOT IN ("
            "SELECT rowid FROM search_tabs ORDER BY at DESC, rowid DESC LIMIT ?)",
            (keep,),
        )

    def _exists(self, table: str, id: str) -> bool:
        row = self._conn.execute(f"SELECT 1 FROM {table} WHERE id = ?", (id,)).fetchone()
        return row is not None

    def _update(self, table: str, id, fields: dict, bool_fields: tuple[str, ...]) -> None:
        columns = []
        values = []
        for key, value in fields.items():
            if key in bool_fields:
                value = int(bool(value))
            columns.append(f"{key} = ?")
            values.append(value)
        values.append(id)
        self._conn.execute(
            f"UPDATE {table} SET {', '.join(columns)} WHERE id = ?", values
        )
