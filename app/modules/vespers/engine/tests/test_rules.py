"""Pruebas del módulo rules."""

from orxata.config import Settings
from orxata.rules import (
    GiB,
    SPACE_RESUME_FACTOR,
    Action,
    Facts,
    FsState,
    plan,
    seeding_should_stop,
)


def _f(**overrides) -> Facts:
    data = {
        "id": "t",
        "kind": "puntual",
        "state": "seeding",
        "finished": True,
        "ratio": 0.0,
        "seeding_seconds": 0,
        "finished_at": None,
        "save_path": "/data/puntual/t",
        "move_to": None,
        "moved": False,
        "guard": None,
        "seeding_stopped": False,
        "user_paused": False,
    }
    data.update(overrides)
    return Facts(**data)


def _fs(free_bytes: int = 10 ** 12, mount_ok: bool = True) -> FsState:
    return FsState(mount_ok=mount_ok, free_bytes=free_bytes)


def test_constantes():
    assert SPACE_RESUME_FACTOR == 1.2
    assert GiB == 1024 ** 3


def test_seeding_should_stop_ratio_alcanzado():
    s = Settings(temp_seed_ratio=1.0, temp_seed_hours=0.0)
    assert seeding_should_stop(_f(ratio=1.0), s) is True
    assert seeding_should_stop(_f(ratio=0.5), s) is False


def test_seeding_should_stop_horas_cumplidas():
    s = Settings(temp_seed_ratio=0.0, temp_seed_hours=24.0)
    assert seeding_should_stop(_f(seeding_seconds=25 * 3600), s) is True
    assert seeding_should_stop(_f(seeding_seconds=23 * 3600), s) is False


def test_seeding_should_stop_ambos_cero():
    s = Settings(temp_seed_ratio=0.0, temp_seed_hours=0.0)
    assert seeding_should_stop(_f(), s) is True


def test_seeding_should_stop_solo_puntuales():
    s = Settings(temp_seed_ratio=0.0, temp_seed_hours=0.0)
    assert seeding_should_stop(_f(kind="compartir"), s) is False


def test_seeding_should_stop_ya_parado_o_no_terminado():
    s = Settings(temp_seed_ratio=0.0, temp_seed_hours=0.0)
    assert seeding_should_stop(_f(seeding_stopped=True), s) is False
    assert seeding_should_stop(_f(finished=False), s) is False


def test_montaje_perdido_pausa_a_todos_y_nada_mas():
    facts = [
        _f(id="a", kind="compartir", finished=False, guard="space"),
        _f(id="b", move_to="/dest"),
    ]
    got = plan(facts, _fs(mount_ok=False), Settings(), 1000, "/data/puntual")
    assert got == [
        Action("guard_pause", "a", reason="mount"),
        Action("guard_pause", "b", reason="mount"),
    ]


def test_montaje_recuperado_no_mueve_en_el_mismo_ciclo():
    facts = [_f(id="a", guard="mount", move_to="/dest")]
    got = plan(facts, _fs(), Settings(), 1000, "/data/puntual")
    assert got == [Action("guard_release", "a")]


def test_espacio_bajo_pausa_solo_los_correspondientes():
    s = Settings(min_free_gb=1)
    facts = [
        _f(id="fin", finished=True),
        _f(id="open", finished=False),
        _f(id="guarded", finished=False, guard="space"),
        _f(id="paused", finished=False, user_paused=True),
    ]
    got = plan(facts, _fs(free_bytes=0), s, 1000, "/data/puntual")
    assert got == [Action("guard_pause", "open", reason="space")]


def test_espacio_entre_umbrales_sin_acciones():
    s = Settings(min_free_gb=1)
    facts = [_f(id="open", finished=False), _f(id="sp", guard="space")]
    got = plan(facts, _fs(free_bytes=int(1 * GiB)), s, 1000, "/data/puntual")
    assert got == []


def test_espacio_reanuda_los_space():
    s = Settings(min_free_gb=1)
    facts = [_f(id="sp", guard="space"), _f(id="open", finished=False)]
    got = plan(facts, _fs(free_bytes=int(2 * GiB)), s, 1000, "/data/puntual")
    assert got == [Action("guard_release", "sp")]


def test_espacio_histeresis_en_el_limite():
    s = Settings(min_free_gb=5)
    facts = [_f(id="sp", guard="space")]
    umbral = int(1.2 * (5 * GiB))
    got = plan(facts, _fs(free_bytes=umbral), s, 1000, "/data/puntual")
    assert got == [Action("guard_release", "sp")]
    got = plan(facts, _fs(free_bytes=umbral - 1), s, 1000, "/data/puntual")
    assert got == []


def test_mover_puntual_terminado():
    facts = [_f(id="m", move_to="/dest")]
    got = plan(facts, _fs(), Settings(), 1000, "/data/puntual")
    assert got == [Action("move", "m", dest="/dest")]


def test_no_mover_si_esta_moviendose():
    facts = [_f(id="m", move_to="/dest", state="moving")]
    got = plan(facts, _fs(), Settings(), 1000, "/data/puntual")
    assert got == []


def test_parar_siembra_tras_mover_y_cumplir_ratio():
    facts = [_f(id="m", move_to="/dest", moved=True, ratio=1.0)]
    s = Settings(temp_seed_ratio=1.0, temp_seed_hours=0.0)
    got = plan(facts, _fs(), s, 1000, "/data/puntual")
    assert got == [Action("stop_seeding", "m")]


def test_mover_pendiente_no_para_siembra_en_el_mismo_ciclo():
    facts = [_f(id="m", move_to="/dest", ratio=1.0)]
    s = Settings(temp_seed_ratio=1.0, temp_seed_hours=0.0)
    got = plan(facts, _fs(), s, 1000, "/data/puntual")
    assert got == [Action("move", "m", dest="/dest")]


def test_no_mover_con_guardia_space_ni_ya_movido():
    s = Settings(min_free_gb=1)
    facts = [
        _f(id="guardado", move_to="/dest", guard="space"),
        _f(id="movido", move_to="/dest", moved=True),
    ]
    got = plan(facts, _fs(free_bytes=int(1 * GiB)), s, 1000, "/data/puntual")
    assert got == []


def test_compartir_solo_recibe_acciones_de_guardia():
    ahora = 1_000_000
    s = Settings(temp_seed_ratio=0.0, temp_seed_hours=0.0, temp_autoremove_days=14)
    facts = [
        _f(id="c1", kind="compartir", move_to="/dest", ratio=1.0),
        _f(id="c2", kind="compartir", ratio=1.0),
        _f(
            id="c3",
            kind="compartir",
            seeding_stopped=True,
            finished_at=ahora - 30 * 86400,
        ),
    ]
    assert plan(facts, _fs(), s, ahora, "/data/puntual") == []


def test_auto_retirada_a_los_catorce_dias():
    now = 1_000_000
    finished_at = now - 14 * 86400
    s = Settings(temp_autoremove_days=14, temp_seed_ratio=1.0, temp_seed_hours=24.0)
    facts = [
        _f(id="a", seeding_stopped=True, finished_at=finished_at, save_path="/data/puntual/a"),
        _f(
            id="b",
            seeding_stopped=True,
            finished_at=finished_at,
            moved=True,
            save_path="/data/puntual/b",
        ),
        _f(id="c", seeding_stopped=True, finished_at=finished_at, save_path="/data/puntuales/c"),
    ]
    got = plan(facts, _fs(), s, now, "/data/puntual")
    assert got == [
        Action("auto_remove", "a", delete_files=True),
        Action("auto_remove", "b", delete_files=False),
        Action("auto_remove", "c", delete_files=False),
    ]


def test_auto_retirada_no_antes_de_plazo():
    now = 1_000_000
    s = Settings(temp_autoremove_days=14, temp_seed_ratio=1.0, temp_seed_hours=24.0)
    facts = [_f(id="a", seeding_stopped=True, finished_at=now - 14 * 86400 + 1)]
    got = plan(facts, _fs(), s, now, "/data/puntual")
    assert got == []


def test_auto_retirada_desactivada_o_si_todavia_siembra():
    now = 1_000_000
    finished_at = now - 20 * 86400
    apagada = Settings(temp_autoremove_days=0, temp_seed_ratio=1.0, temp_seed_hours=24.0)
    sembrando = Settings(temp_autoremove_days=14, temp_seed_ratio=1.0, temp_seed_hours=24.0)
    hecho = _f(id="a", seeding_stopped=True, finished_at=finished_at)
    sembrado = _f(id="a", seeding_stopped=False, finished_at=finished_at)
    assert plan([hecho], _fs(), apagada, now, "/data/puntual") == []
    assert plan([sembrado], _fs(), sembrando, now, "/data/puntual") == []
