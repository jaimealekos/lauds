"""Pruebas del módulo stats."""

from datetime import datetime, timezone
from zoneinfo import ZoneInfo

import pytest

from orxata.stats import DEFAULT_COUNT, MAX_POINTS, Stats
from orxata.store import Store

MADRID = ZoneInfo("Europe/Madrid")


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


def _epoch(year, month, day, hour=0, minute=0):
    momento = datetime(year, month, day, hour, minute, tzinfo=timezone.utc)
    return int(momento.timestamp())


def test_sample_primera_llamada_no_suma(store):
    stats = Stats(store, MADRID)
    stats.sample(100, 50, 3600)
    assert store.traffic_totals() == (0, 0, None)


def test_sample_suma_el_delta_en_su_hora(store):
    stats = Stats(store, MADRID)
    stats.sample(100, 50, 3600)
    stats.sample(300, 80, 3660)
    assert store.traffic_range(3600, 3601) == [(3600, 200, 30)]


def test_sample_con_reinicio_suma_el_actual(store):
    stats = Stats(store, MADRID)
    stats.sample(500, 200, 3600)
    stats.sample(10, 5, 3660)
    assert store.traffic_range(3600, 3601) == [(3600, 10, 5)]


def test_muestras_en_dos_horas_dan_dos_filas(store):
    stats = Stats(store, MADRID)
    stats.sample(0, 0, 3600)
    stats.sample(10, 5, 3660)
    stats.sample(30, 15, 7200)
    assert store.traffic_range(3600, 10800) == [(3600, 10, 5), (7200, 20, 10)]


def test_series_hour_tres_puntos_con_ceros(store):
    store.add_traffic(9 * 3600, 7, 3)
    stats = Stats(store, MADRID)
    salida = stats.series("hour", 3, 10 * 3600)
    assert salida["granularity"] == "hour"
    assert [p["t"] for p in salida["points"]] == [8 * 3600, 9 * 3600, 10 * 3600]
    assert salida["points"] == [
        {"t": 8 * 3600, "up": 0, "down": 0},
        {"t": 9 * 3600, "up": 7, "down": 3},
        {"t": 10 * 3600, "up": 0, "down": 0},
    ]


def test_series_day_usa_la_medianoche_local(store):
    now = _epoch(2024, 1, 15, 12)
    store.add_traffic(_epoch(2024, 1, 14, 12), 4, 0)
    store.add_traffic(_epoch(2024, 1, 14, 23, 30), 9, 0)
    stats = Stats(store, MADRID)
    puntos = stats.series("day", 2, now)["points"]
    assert puntos[0]["t"] == int(datetime(2024, 1, 14, tzinfo=MADRID).timestamp())
    assert puntos[1]["t"] == int(datetime(2024, 1, 15, tzinfo=MADRID).timestamp())
    assert puntos[0]["up"] == 4
    assert puntos[1]["up"] == 9


def test_series_day_cruzando_el_cambio_de_hora(store):
    now = _epoch(2024, 4, 1, 12)
    store.add_traffic(_epoch(2024, 3, 31, 10), 8, 2)
    stats = Stats(store, MADRID)
    puntos = stats.series("day", 3, now)["points"]
    mar30 = int(datetime(2024, 3, 30, tzinfo=MADRID).timestamp())
    mar31 = int(datetime(2024, 3, 31, tzinfo=MADRID).timestamp())
    abr1 = int(datetime(2024, 4, 1, tzinfo=MADRID).timestamp())
    assert [p["t"] for p in puntos] == [mar30, mar31, abr1]
    assert abr1 - mar31 == 23 * 3600  # el 31 de marzo de 2024 dura 23 h en Madrid
    assert puntos[1] == {"t": mar31, "up": 8, "down": 2}


def test_series_month_cruzando_el_ano(store):
    now = _epoch(2024, 1, 15, 12)
    stats = Stats(store, MADRID)
    puntos = stats.series("month", 2, now)["points"]
    assert puntos[0]["t"] == int(datetime(2023, 12, 1, tzinfo=MADRID).timestamp())
    assert puntos[1]["t"] == int(datetime(2024, 1, 1, tzinfo=MADRID).timestamp())


def test_series_limita_count(store):
    stats = Stats(store, MADRID)
    assert len(stats.series("hour", 0, 0)["points"]) == 1
    assert len(stats.series("hour", 10**6, 0)["points"]) == MAX_POINTS
    assert len(stats.series("hour", None, 0)["points"]) == DEFAULT_COUNT["hour"]


def test_series_granularidad_invalida(store):
    stats = Stats(store, MADRID)
    with pytest.raises(ValueError, match="Granularidad no válida"):
        stats.series("semana", 3, 0)


def test_summary_ratio_cero_y_today_local(store):
    now = _epoch(2024, 1, 15, 12)
    store.add_traffic(_epoch(2024, 1, 14, 12), 100, 0)
    store.add_traffic(_epoch(2024, 1, 15, 10), 5, 0)
    stats = Stats(store, MADRID)
    salida = stats.summary(now, active=2, seeding=1)
    assert salida["all_time"] == {"up": 105, "down": 0, "ratio": 0.0}
    assert salida["today"] == {"up": 5, "down": 0}
    assert salida["month"] == {"up": 105, "down": 0}
    assert salida["torrents"] == {"active": 2, "seeding": 1, "total_ever": 0}
    assert salida["since"] == _epoch(2024, 1, 14, 12)


def test_summary_ratio_dos_decimales(store):
    now = _epoch(2024, 1, 15, 12)
    store.add_traffic(_epoch(2024, 1, 15, 10), 1, 3)
    stats = Stats(store, MADRID)
    assert stats.summary(now, 0, 0)["all_time"]["ratio"] == 0.33


def test_top_ordena_por_uploaded_y_marca_activos(store):
    store.upsert_totals("a", "A", 100, 50, 10)
    store.upsert_totals("b", "B", 300, 10, 20)
    stats = Stats(store, MADRID)
    items = stats.top(10, "uploaded", {"b"})["items"]
    assert [i["id"] for i in items] == ["b", "a"]
    assert items[0]["active"] is True
    assert items[1]["active"] is False


def test_top_ordena_por_ratio(store):
    store.upsert_totals("a", "A", 100, 100, 0)
    store.upsert_totals("b", "B", 300, 100, 0)
    stats = Stats(store, MADRID)
    assert [i["id"] for i in stats.top(10, "ratio", set())["items"]] == ["b", "a"]


def test_top_ratio_sin_descarga_usa_gib(store):
    store.upsert_totals("a", "A", 2 * 1024**3, 0, 0)
    store.upsert_totals("b", "B", 1024**3, 0, 0)
    stats = Stats(store, MADRID)
    items = stats.top(10, "ratio", set())["items"]
    assert [i["id"] for i in items] == ["a", "b"]
    assert [i["ratio"] for i in items] == [2.0, 1.0]


def test_top_limita_limit(store):
    for i in range(3):
        store.upsert_totals(f"t{i}", f"T{i}", 10, 1, 0)
    stats = Stats(store, MADRID)
    assert len(stats.top(0, "uploaded", set())["items"]) == 1
    assert len(stats.top(9999, "uploaded", set())["items"]) == 3


def test_top_orden_invalido(store):
    stats = Stats(store, MADRID)
    with pytest.raises(ValueError, match="Orden no válido"):
        stats.top(10, "inventado", set())
