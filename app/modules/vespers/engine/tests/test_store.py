"""Pruebas del módulo store."""

import json
import sqlite3

import pytest

from orxata.config import Settings, settings_to_dict
from orxata.store import Store, StoreError, TorrentRecord


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


def _record(**overrides):
    data = {
        "id": "abc",
        "name": "Torrent",
        "kind": "puntual",
        "share_sub": None,
        "save_path": "/tmp",
        "move_to": None,
        "added_at": 100,
    }
    data.update(overrides)
    return TorrentRecord(**data)


def _rule(feed_id):
    return {
        "name": "regla",
        "feed_id": feed_id,
        "include": "x",
        "exclude": "",
        "kind": "puntual",
        "share_sub": None,
        "move_to": None,
        "enabled": True,
    }


def test_crea_directorio_y_esquema(tmp_path):
    path = tmp_path / "sub" / "orxata.db"
    s = Store(str(path))
    s.add_torrent(_record())
    s.close()
    assert path.exists()
    conn = sqlite3.connect(str(path))
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    conn.close()


def test_alta_y_lectura(store):
    rec = _record()
    store.add_torrent(rec)
    assert store.get_torrent("abc") == rec
    assert store.get_torrent("nada") is None


def test_list_torrents_orden_por_alta(store):
    store.add_torrent(_record(id="b", added_at=200))
    store.add_torrent(_record(id="a", added_at=100))
    assert [t.id for t in store.list_torrents()] == ["a", "b"]


def test_update_persiste_tras_cerrar_y_reabrir(tmp_path):
    path = str(tmp_path / "orxata.db")
    s = Store(path)
    s.add_torrent(_record())
    s.update_torrent("abc", moved=True, guard="space")
    s.close()
    s2 = Store(path)
    got = s2.get_torrent("abc")
    s2.close()
    assert got.moved is True
    assert got.guard == "space"


def test_alta_duplicada_falla(store):
    store.add_torrent(_record())
    with pytest.raises(StoreError):
        store.add_torrent(_record())


def test_update_inexistente_o_campo_desconocido(store):
    with pytest.raises(StoreError):
        store.update_torrent("nada", moved=True)
    store.add_torrent(_record())
    with pytest.raises(StoreError):
        store.update_torrent("abc", inventado=1)
    assert store.get_torrent("abc").moved is False


def test_delete_torrent(store):
    store.delete_torrent("nada")
    store.add_torrent(_record())
    store.delete_torrent("abc")
    assert store.get_torrent("abc") is None


def test_totales_upsert_y_removed(store):
    store.upsert_totals("abc", "Torrent", 10, 20, 30)
    store.upsert_totals("abc", "Torrent", 50, 60, 70)
    totales = store.list_totals()
    assert len(totales) == 1
    assert (totales[0].uploaded, totales[0].downloaded, totales[0].seeding_seconds) == (50, 60, 70)
    assert totales[0].removed_at is None
    store.mark_totals_removed("abc", 999)
    assert store.list_totals()[0].removed_at == 999


def test_totales_sobreviven_al_borrado(store):
    store.add_torrent(_record())
    store.upsert_totals("abc", "Torrent", 10, 20, 30)
    store.delete_torrent("abc")
    assert store.get_torrent("abc") is None
    assert store.list_totals()[0].id == "abc"


def test_traffic_suma_en_la_misma_hora(store):
    store.add_traffic(3600, 10, 5)
    store.add_traffic(3600, 10, 5)
    assert store.traffic_range(3600, 3601) == [(3600, 20, 10)]


def test_traffic_range_limites(store):
    store.add_traffic(3600, 1, 1)
    store.add_traffic(7200, 2, 2)
    assert store.traffic_range(3600, 7200) == [(3600, 1, 1)]
    assert store.traffic_range(7200, 10800) == [(7200, 2, 2)]
    assert store.traffic_range(0, 3600) == []
    assert store.traffic_range(0, 10800) == [(3600, 1, 1), (7200, 2, 2)]


def test_traffic_totals(store):
    assert store.traffic_totals() == (0, 0, None)
    store.add_traffic(7200, 3, 4)
    store.add_traffic(3600, 1, 2)
    assert store.traffic_totals() == (4, 6, 3600)


def test_settings_vacio_y_ida_vuelta(store):
    assert store.load_settings() == Settings()
    store.save_settings(Settings(up_limit_kib=42, rss_hidden_languages=["tr"]))
    got = store.load_settings()
    assert got.up_limit_kib == 42
    assert got.rss_hidden_languages == ["tr"]


def test_settings_antiguos_con_claves_alt_cargan(tmp_path):
    path = str(tmp_path / "orxata.db")
    Store(path).close()
    conn = sqlite3.connect(path)
    conn.execute(
        "INSERT INTO settings (id, data) VALUES (1, ?)",
        (
            json.dumps(
                {
                    "down_limit_kib": 5,
                    "alt_down_limit_kib": 2048,
                    "alt_up_limit_kib": 512,
                    "alt_schedule_enabled": True,
                    "alt_days": [0, 1, 2],
                    "alt_from": "08:00",
                    "alt_to": "23:00",
                    "alt_mode": "on",
                }
            ),
        ),
    )
    conn.commit()
    conn.close()
    s = Store(path)
    try:
        ajustes = s.load_settings()
        assert ajustes.down_limit_kib == 5
        assert not hasattr(ajustes, "alt_mode")
        assert "alt_down_limit_kib" not in settings_to_dict(ajustes)
    finally:
        s.close()


def test_settings_claves_desconocidas_se_ignoran(tmp_path):
    path = str(tmp_path / "orxata.db")
    Store(path).close()
    conn = sqlite3.connect(path)
    conn.execute(
        "INSERT INTO settings (id, data) VALUES (1, ?)",
        (json.dumps({"clave_rara": 1, "up_limit_kib": 7}),),
    )
    conn.commit()
    conn.close()
    s = Store(path)
    try:
        assert s.load_settings().up_limit_kib == 7
    finally:
        s.close()


def test_load_settings_ignora_rss_interval_min_antiguo(tmp_path):
    path = str(tmp_path / "orxata.db")
    Store(path).close()
    conn = sqlite3.connect(path)
    conn.execute(
        "INSERT INTO settings (id, data) VALUES (1, ?)",
        (json.dumps({"rss_interval_min": 15, "up_limit_kib": 7}),),
    )
    conn.commit()
    conn.close()
    s = Store(path)
    try:
        assert s.load_settings().up_limit_kib == 7
    finally:
        s.close()


def test_load_settings_json_no_objeto(tmp_path):
    path = str(tmp_path / "orxata.db")
    Store(path).close()
    conn = sqlite3.connect(path)
    conn.execute("INSERT INTO settings (id, data) VALUES (1, '[1, 2]')")
    conn.commit()
    conn.close()
    s = Store(path)
    try:
        with pytest.raises(StoreError):
            s.load_settings()
    finally:
        s.close()


def test_kv_get_valor_ilegible(tmp_path):
    path = str(tmp_path / "orxata.db")
    Store(path).close()
    conn = sqlite3.connect(path)
    conn.execute("INSERT INTO kv (key, value) VALUES ('roto', 'no-json')")
    conn.commit()
    conn.close()
    s = Store(path)
    try:
        with pytest.raises(StoreError):
            s.kv_get("roto")
    finally:
        s.close()


def test_kv_get_y_set(store):
    assert store.kv_get("nada", 5) == 5
    store.kv_set("x", {"a": [1]})
    assert store.kv_get("x") == {"a": [1]}
    store.kv_set("x", 2)
    assert store.kv_get("x") == 2


def _tab(**overrides):
    data = {
        "id": "t1",
        "query": "q",
        "category": "all",
        "plugins": None,
        "at": 100,
        "status": "running",
        "engines": {"p": "running"},
        "results": [],
    }
    data.update(overrides)
    return data


def test_search_tabs_alta_lista_y_detalle(store):
    store.add_search_tab(
        _tab(results=[{"name": "r1"}, {"name": "r2"}], engines={"p": "done"}), 20
    )
    store.add_search_tab(_tab(id="t2", query="q2", at=200, status="done", engines={}), 20)
    listed = store.list_search_tabs(20)
    assert [item["id"] for item in listed] == ["t1", "t2"]
    assert listed[0] == {
        "id": "t1",
        "query": "q",
        "category": "all",
        "plugins": None,
        "at": 100,
        "status": "running",
        "count": 2,
    }
    detalle = store.get_search_tab("t1")
    assert detalle["plugins"] is None
    assert detalle["engines"] == {"p": "done"}
    assert detalle["results"] == [{"name": "r1"}, {"name": "r2"}]
    assert store.get_search_tab("nada") is None


def test_search_tabs_actualiza_y_guarda_plugins(store):
    store.add_search_tab(_tab(plugins=["p"]), 20)
    store.update_search_tab("t1", "done", {"p": "done"}, [{"name": "r"}])
    detalle = store.get_search_tab("t1")
    assert detalle["plugins"] == ["p"]
    assert detalle["status"] == "done"
    assert detalle["engines"] == {"p": "done"}
    assert detalle["results"] == [{"name": "r"}]
    assert store.list_search_tabs(20)[0]["count"] == 1


def test_search_tabs_poda_baja_y_vaciado(store):
    for i in range(4):
        store.add_search_tab(_tab(id=f"t{i}", at=i), 3)
    assert [item["id"] for item in store.list_search_tabs(3)] == ["t1", "t2", "t3"]
    assert store.remove_search_tab("t2") is True
    assert store.remove_search_tab("t2") is False
    assert [item["id"] for item in store.list_search_tabs(3)] == ["t1", "t3"]
    store.clear_search_tabs()
    assert store.list_search_tabs(3) == []


def test_interrupt_search_tabs_cancela_las_corriendo(tmp_path):
    path = str(tmp_path / "orxata.db")
    s = Store(path)
    s.add_search_tab(_tab(status="running", engines={"a": "running", "b": "done"}), 20)
    s.add_search_tab(_tab(id="t2", at=200, status="done", engines={"a": "done"}), 20)
    s.close()

    s2 = Store(path)
    try:
        # Reabrir no cancela nada: lo hace el arranque del servicio.
        assert s2.get_search_tab("t1")["status"] == "running"
        s2.interrupt_search_tabs()
        primera = s2.get_search_tab("t1")
        assert primera["status"] == "cancelled"
        assert primera["engines"] == {"a": "cancelled", "b": "done"}
        segunda = s2.get_search_tab("t2")
        assert segunda["status"] == "done"
        assert segunda["engines"] == {"a": "done"}
    finally:
        s2.close()


def test_migracion_v5_a_6_crea_pestanas_y_quita_historial(tmp_path):
    path = str(tmp_path / "v5.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE search_history ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " query TEXT NOT NULL,"
        " category TEXT NOT NULL,"
        " at INTEGER NOT NULL,"
        " UNIQUE (query, category))"
    )
    conn.execute("INSERT INTO search_history (query, category, at) VALUES ('q', 'all', 1)")
    conn.execute(
        "CREATE TABLE torrents ("
        " id TEXT PRIMARY KEY,"
        " name TEXT NOT NULL,"
        " kind TEXT NOT NULL,"
        " share_sub TEXT,"
        " save_path TEXT NOT NULL,"
        " move_to TEXT,"
        " added_at INTEGER NOT NULL,"
        " finished_at INTEGER,"
        " moved INTEGER NOT NULL DEFAULT 0,"
        " seeding_stopped_at INTEGER,"
        " guard TEXT,"
        " user_paused INTEGER NOT NULL DEFAULT 0)"
    )
    conn.execute(
        "INSERT INTO torrents (id, name, kind, save_path, added_at)"
        " VALUES ('abc', 'Torrent', 'puntual', '/tmp', 100)"
    )
    conn.execute("PRAGMA user_version = 5")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        assert s.get_torrent("abc").name == "Torrent"
        assert s.list_search_tabs(20) == []
        s.add_search_tab(_tab(status="done", engines={}), 20)
    finally:
        s.close()

    conn = sqlite3.connect(path)
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    tables = {
        row[0]
        for row in conn.execute("SELECT name FROM sqlite_master WHERE type = 'table'")
    }
    assert "search_tabs" in tables
    assert "search_history" not in tables
    assert conn.execute("SELECT COUNT(*) FROM torrents").fetchone()[0] == 1
    conn.close()


def test_saved_searches(store):
    store.add_saved_search("a", "all")
    store.add_saved_search("a", "all")
    store.add_saved_search("b", "tv")
    assert store.list_saved_searches() == [
        {"query": "a", "category": "all"},
        {"query": "b", "category": "tv"},
    ]
    store.remove_saved_search("a", "all")
    assert store.list_saved_searches() == [{"query": "b", "category": "tv"}]


def test_plugin_state(store):
    assert store.get_plugin_state("p") is None
    store.set_plugin_state("p", True, "http://x")
    assert store.get_plugin_state("p") == {"enabled": True, "source_url": "http://x"}
    store.set_plugin_state("p", False, None)
    assert store.get_plugin_state("p") == {"enabled": False, "source_url": None}
    store.delete_plugin_state("p")
    assert store.get_plugin_state("p") is None


def test_add_feed_y_duplicado(store):
    feed = store.add_feed("http://a", "A")
    assert feed == {
        "id": 1,
        "url": "http://a",
        "name": "A",
        "enabled": True,
        "last_checked": None,
        "last_error": None,
        "kind": "rss",
        "max_items": 100,
        "interval_min": 60,
        "quick_puntual": False,
    }
    with pytest.raises(StoreError):
        store.add_feed("http://a", "Otra")


def test_update_feed(store):
    feed = store.add_feed("http://a", "A")
    actualizado = store.update_feed(
        feed["id"],
        name="B",
        enabled=False,
        last_checked=5,
        last_error="fallo",
        max_items=200,
        interval_min=90,
    )
    assert actualizado["name"] == "B"
    assert actualizado["enabled"] is False
    assert actualizado["last_checked"] == 5
    assert actualizado["last_error"] == "fallo"
    assert actualizado["max_items"] == 200
    assert actualizado["interval_min"] == 90
    with pytest.raises(StoreError):
        store.update_feed(feed["id"], inventado=1)
    with pytest.raises(StoreError):
        store.update_feed(999, name="X")


def test_feed_quick_puntual_por_defecto_y_persistencia(tmp_path):
    path = str(tmp_path / "orxata.db")
    s = Store(path)
    feed = s.add_feed("http://a", "A")
    assert feed["quick_puntual"] is False
    actualizado = s.update_feed(feed["id"], quick_puntual=True)
    assert actualizado["quick_puntual"] is True
    s.close()

    s2 = Store(path)
    try:
        assert s2.list_feeds()[0]["quick_puntual"] is True
    finally:
        s2.close()


def test_rules_crud(store):
    feed = store.add_feed("http://a", "A")
    with pytest.raises(StoreError):
        store.add_rule({**_rule(feed["id"]), "inventado": 1})
    rule = store.add_rule(_rule(feed["id"]))
    assert rule["id"] == 1
    assert rule["enabled"] is True
    assert store.list_rules() == [rule]
    actualizada = store.update_rule(rule["id"], {**rule, "name": "otra", "enabled": False})
    assert actualizada["name"] == "otra"
    assert actualizada["enabled"] is False
    with pytest.raises(StoreError):
        store.update_rule(999, _rule(feed["id"]))
    with pytest.raises(StoreError):
        store.update_rule(rule["id"], {**_rule(feed["id"]), "inventado": 1})
    store.delete_rule(rule["id"])
    assert store.list_rules() == []


def test_borrar_feed_borra_vistos_y_desvincula_reglas(store):
    feed = store.add_feed("http://a", "A")
    store.add_rule(_rule(feed["id"]))
    store.mark_seen(feed["id"], ["g1", "g2"], 100)
    assert store.is_seen(feed["id"], "g1") is True
    store.delete_feed(feed["id"])
    assert store.is_seen(feed["id"], "g1") is False
    assert store.list_rules()[0]["feed_id"] is None


def test_is_seen_y_prune_seen(store):
    feed = store.add_feed("http://a", "A")
    assert store.is_seen(feed["id"], "g") is False
    store.mark_seen(feed["id"], ["g1"], 100)
    store.mark_seen(feed["id"], ["g2"], 200)
    assert store.is_seen(feed["id"], "g1") is True
    store.prune_seen(150)
    assert store.is_seen(feed["id"], "g1") is False
    assert store.is_seen(feed["id"], "g2") is True


def test_touch_seen_renueva_solo_los_presentes_y_por_trozos(store):
    feed = store.add_feed("http://a", "A")
    other = store.add_feed("http://b", "B")
    store.mark_seen(feed["id"], ["g1", "g2"], 100)
    store.mark_seen(other["id"], ["g1"], 100)
    guids = [f"h{i}" for i in range(450)]
    store.mark_seen(feed["id"], guids, 100)

    store.touch_seen(feed["id"], ["g1", *guids], 500)
    store.prune_seen(300)

    assert store.is_seen(feed["id"], "g1") is True
    assert store.is_seen(feed["id"], "g2") is False
    assert store.is_seen(other["id"], "g1") is False
    assert all(store.is_seen(feed["id"], guid) for guid in guids)
    assert store.get_feed(feed["id"])["id"] == feed["id"]
    assert store.get_feed(999) is None


def test_add_feed_al_final(store):
    store.add_feed("http://a", "A")
    store.add_feed("http://b", "B")
    store.reorder_feeds([2, 1])
    assert [f["name"] for f in store.list_feeds()] == ["B", "A"]
    store.add_feed("http://c", "C")
    assert [f["name"] for f in store.list_feeds()] == ["B", "A", "C"]


def test_reorder_feeds_valido_e_invalidos(store):
    ids = [store.add_feed(f"http://{i}", str(i))["id"] for i in range(3)]
    store.reorder_feeds([ids[2], ids[0], ids[1]])
    assert [f["id"] for f in store.list_feeds()] == [ids[2], ids[0], ids[1]]

    store.reorder_feeds(list(reversed(ids)))
    assert [f["id"] for f in store.list_feeds()] == list(reversed(ids))

    # Falta uno, repetido, desconocido o no entero: StoreError y sin cambios.
    with pytest.raises(StoreError):
        store.reorder_feeds(ids[:2])
    with pytest.raises(StoreError):
        store.reorder_feeds([ids[0], ids[0], ids[2]])
    with pytest.raises(StoreError):
        store.reorder_feeds([ids[0], ids[1], 999])
    with pytest.raises(StoreError):
        store.reorder_feeds([ids[0], ids[1], "2"])
    assert [f["id"] for f in store.list_feeds()] == list(reversed(ids))


def test_migracion_v3_a_4_conserva_el_orden(tmp_path):
    path = str(tmp_path / "v3.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT,"
        " kind TEXT NOT NULL DEFAULT 'rss',"
        " max_items INTEGER NOT NULL DEFAULT 100,"
        " interval_min INTEGER NOT NULL DEFAULT 60,"
        " items_json TEXT,"
        " quick_puntual INTEGER NOT NULL DEFAULT 0)"
    )
    for name in ("A", "B", "C"):
        conn.execute(
            "INSERT INTO rss_feeds (url, name) VALUES (?, ?)", (f"http://{name}", name)
        )
    conn.execute("PRAGMA user_version = 3")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        # El orden de alta se conserva: position = id.
        assert [f["name"] for f in s.list_feeds()] == ["A", "B", "C"]
        assert (s.list_feeds()[0]["id"], s.list_feeds()[2]["id"]) == (1, 3)
        s.reorder_feeds([3, 1, 2])
        assert [f["name"] for f in s.list_feeds()] == ["C", "A", "B"]
    finally:
        s.close()

    conn = sqlite3.connect(path)
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    positions = conn.execute("SELECT id, position FROM rss_feeds ORDER BY id").fetchall()
    assert positions == [(1, 2), (2, 3), (3, 1)]
    conn.close()


def test_version_mas_nueva_falla(tmp_path):
    path = str(tmp_path / "futura.db")
    conn = sqlite3.connect(path)
    conn.execute("PRAGMA user_version = 99")
    conn.commit()
    conn.close()
    with pytest.raises(StoreError):
        Store(path)


def test_feed_items_ida_y_vuelta(store):
    feed = store.add_feed("http://a", "A", kind="yts", max_items=200, interval_min=1440)
    assert feed["kind"] == "yts"
    assert store.feed_items(feed["id"]) == []
    assert store.feed_items(999) == []
    items = [{"guid": "g", "title": "t", "versions": [{"guid": "v"}]}]
    store.save_feed_items(feed["id"], items)
    assert store.feed_items(feed["id"]) == items
    assert "items_json" not in store.list_feeds()[0]


def test_feed_history_pagina_conserva_added_y_marca_leidos(store):
    feed = store.add_feed("http://a", "A")
    items = [
        {"guid": "g1", "title": "Uno", "published": 10, "added": 100},
        {"guid": "g2", "title": "Dos", "published": 20, "added": 200},
        {"guid": "g3", "title": "Tres", "published": 30, "added": 300},
    ]
    store.save_feed_history(feed["id"], items, 1000)
    assert store.feed_history_count(feed["id"]) == 3
    assert store.feed_unread_count(feed["id"]) == 3
    entries = store.feed_history(feed["id"])
    assert [entry["item"]["guid"] for entry in entries] == ["g3", "g2", "g1"]
    assert all(entry["read"] is False for entry in entries)

    page = store.feed_history(feed["id"], offset=1, limit=1)
    assert [entry["item"]["guid"] for entry in page] == ["g2"]

    store.mark_feed_history_read(feed["id"], ["g2"], 1100)
    assert store.feed_unread_count(feed["id"]) == 2
    assert [entry["read"] for entry in store.feed_history(feed["id"])] == [False, True, False]

    # Volver a guardar el mismo elemento conserva su alta, su orden y su lectura.
    updated = [
        {"guid": "g1", "title": "Uno bis", "published": 10, "added": 999},
        {"guid": "g4", "title": "Cuatro", "published": 40, "added": 400},
    ]
    store.save_feed_history(feed["id"], updated, 2000)
    history = {entry["item"]["guid"]: entry for entry in store.feed_history(feed["id"])}
    assert history["g1"]["item"]["title"] == "Uno bis"
    assert history["g1"]["item"]["added"] == 100
    assert history["g1"]["read"] is False
    assert history["g4"]["read"] is False

    store.mark_all_feed_history_read(feed["id"], 2100)
    assert store.feed_unread_count(feed["id"]) == 0
    assert all(entry["read"] is True for entry in store.feed_history(feed["id"]))


def test_borrar_feed_borra_su_historico(store):
    feed = store.add_feed("http://a", "A")
    store.save_feed_history(
        feed["id"], [{"guid": "g", "title": "T", "added": 1}], 10
    )
    assert store.feed_history_count(feed["id"]) == 1
    store.delete_feed(feed["id"])
    assert store.feed_history_count(feed["id"]) == 0


def test_migracion_al_esquema_7_rellena_el_historico(tmp_path):
    path = str(tmp_path / "v6.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT,"
        " kind TEXT NOT NULL DEFAULT 'rss',"
        " max_items INTEGER NOT NULL DEFAULT 100,"
        " interval_min INTEGER NOT NULL DEFAULT 60,"
        " items_json TEXT,"
        " quick_puntual INTEGER NOT NULL DEFAULT 0,"
        " position INTEGER NOT NULL DEFAULT 0)"
    )
    items = [{"guid": "g1", "title": "Uno", "published": 10, "added": 100}]
    conn.execute(
        "INSERT INTO rss_feeds (url, name, items_json, position)"
        " VALUES ('http://a', 'A', ?, 1)",
        (json.dumps(items),),
    )
    conn.execute("PRAGMA user_version = 6")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        assert s.feed_history_count(1) == 1
        # Lo que ya se mostraba antes del histórico no nace como novedad.
        assert s.feed_unread_count(1) == 0
        assert s.feed_history(1)[0]["item"]["title"] == "Uno"
    finally:
        s.close()


def test_migracion_v1_al_esquema_actual(tmp_path):
    path = str(tmp_path / "vieja.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT)"
    )
    conn.execute("INSERT INTO rss_feeds (url, name) VALUES ('http://a', 'A')")
    conn.execute("PRAGMA user_version = 1")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        feed = s.list_feeds()[0]
        assert (feed["url"], feed["name"]) == ("http://a", "A")
        assert feed["kind"] == "rss"
        assert feed["max_items"] == 100
        assert feed["interval_min"] == 60
        items = [{"guid": "g", "title": "t"}]
        s.save_feed_items(feed["id"], items)
        assert s.feed_items(feed["id"]) == items
        assert s.update_feed(feed["id"], max_items=200)["max_items"] == 200
    finally:
        s.close()
    conn = sqlite3.connect(path)
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    conn.close()


def test_migracion_v2_anade_quick_puntual_sin_perder_feeds(tmp_path):
    path = str(tmp_path / "v2.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT,"
        " kind TEXT NOT NULL DEFAULT 'rss',"
        " max_items INTEGER NOT NULL DEFAULT 100,"
        " interval_min INTEGER NOT NULL DEFAULT 60,"
        " items_json TEXT)"
    )
    conn.execute("INSERT INTO rss_feeds (url, name) VALUES ('http://a', 'A')")
    conn.execute("PRAGMA user_version = 2")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        feeds = s.list_feeds()
        assert len(feeds) == 1
        assert (feeds[0]["url"], feeds[0]["name"]) == ("http://a", "A")
        assert feeds[0]["quick_puntual"] is False
        assert s.update_feed(feeds[0]["id"], quick_puntual=True)["quick_puntual"] is True
    finally:
        s.close()
    conn = sqlite3.connect(path)
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    conn.close()


def _v1_feed_db(path, url="http://a", name="A"):
    """Crea una base v1 con un feed."""
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT)"
    )
    conn.execute("INSERT INTO rss_feeds (url, name) VALUES (?, ?)", (url, name))
    conn.execute("PRAGMA user_version = 1")
    conn.commit()
    conn.close()


def test_migracion_fija_el_kind_de_los_feeds_yts(tmp_path):
    path = str(tmp_path / "yts.db")
    _v1_feed_db(path, url="https://yts.gg/rss", name="Y")

    s = Store(path)
    try:
        assert s.list_feeds()[0]["kind"] == "yts"
    finally:
        s.close()


def test_migracion_parcial_y_repetida(tmp_path):
    path = str(tmp_path / "parcial.db")
    conn = sqlite3.connect(path)
    conn.execute(
        "CREATE TABLE rss_feeds ("
        " id INTEGER PRIMARY KEY AUTOINCREMENT,"
        " url TEXT NOT NULL UNIQUE,"
        " name TEXT NOT NULL,"
        " enabled INTEGER NOT NULL DEFAULT 1,"
        " last_checked INTEGER,"
        " last_error TEXT,"
        " kind TEXT NOT NULL DEFAULT 'rss')"
    )
    conn.execute(
        "INSERT INTO rss_feeds (url, name, kind) VALUES ('https://yts.gg/rss', 'Y', 'rss')"
    )
    conn.execute("PRAGMA user_version = 1")
    conn.commit()
    conn.close()

    s = Store(path)  # no debe fallar por la columna ya presente
    try:
        feed = s.list_feeds()[0]
        assert feed["kind"] == "yts"  # se relee de la URL
        assert feed["max_items"] == 200  # valores por defecto de YTS
        assert feed["interval_min"] == 1440
    finally:
        s.close()

    otra = Store(path)  # migrar dos veces no rompe nada
    try:
        assert otra.list_feeds()[0]["kind"] == "yts"
    finally:
        otra.close()


def test_migracion_feed_ya_leido_sin_lista_vuelve_a_leerse(tmp_path):
    path = str(tmp_path / "leidos.db")
    _v1_feed_db(path, url="http://a", name="A")
    _v1_feed_db_add(path, url="https://yts.gg/rss", name="Y")
    conn = sqlite3.connect(path)
    conn.execute("UPDATE rss_feeds SET last_checked = 1000")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        feeds = {f["name"]: f for f in s.list_feeds()}
        assert feeds["A"]["last_checked"] == 0  # toca ya, conserva sus vistos
        assert feeds["Y"]["last_checked"] is None  # primera lectura: no baja nada
    finally:
        s.close()


def _v1_feed_db_add(path, url, name):
    """Añade un feed a una base v1 ya creada."""
    conn = sqlite3.connect(path)
    conn.execute("INSERT INTO rss_feeds (url, name) VALUES (?, ?)", (url, name))
    conn.commit()
    conn.close()


def test_settings_guardan_los_idiomas_ocultos(store):
    store.save_settings(Settings(rss_hidden_languages=["@india", "tr"]))
    assert store.load_settings().rss_hidden_languages == ["@india", "tr"]


def test_migracion_v4_a_5_crea_destinos(tmp_path):
    path = str(tmp_path / "v4.db")
    conn = sqlite3.connect(path)
    conn.execute("PRAGMA user_version = 4")
    conn.commit()
    conn.close()

    s = Store(path)
    try:
        assert s.list_destinations() == []
        assert s.add_destination("Pelis", "local", "/mnt/pelis", "", "").id == 1
    finally:
        s.close()

    conn = sqlite3.connect(path)
    assert conn.execute("PRAGMA user_version").fetchone()[0] == 7
    assert conn.execute("SELECT COUNT(*) FROM destinations").fetchone()[0] == 1
    conn.close()


def test_destinations_alta_lista_edicion_y_baja(store):
    first = store.add_destination("Pelis", "local", "/mnt/pelis", "", "")
    second = store.add_destination("Series", "smb", "//nas/series", "usuario", "secreto")
    assert (first.id, second.id) == (1, 2)
    assert [d.label for d in store.list_destinations()] == ["Pelis", "Series"]
    assert store.get_destination(2) == second
    assert store.get_destination(99) is None

    saved = store.update_destination(2, "Series", "smb", "//nas/series", "otro", None)
    assert saved.password == "secreto"
    assert saved.username == "otro"
    assert (
        store.update_destination(2, "Series", "smb", "//nas/series", "otro", "").password
        == ""
    )

    assert store.remove_destination(1) is True
    assert store.remove_destination(1) is False
    assert [d.id for d in store.list_destinations()] == [2]


def test_destination_etiqueta_unica_sin_mayusculas(store):
    store.add_destination("Pelis", "local", "/mnt/pelis", "", "")
    with pytest.raises(StoreError):
        store.add_destination("pelis", "local", "/otra", "", "")
