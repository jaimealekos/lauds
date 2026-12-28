# -*- coding: utf-8 -*-
"""Pruebas del motor, la configuración, el journal y la estación GPU."""
from __future__ import annotations

import json
import os
import sqlite3
import threading
from pathlib import Path

import pytest

from nucleo import codificar, config as config_mod, ffmpeg, motor
from nucleo.bd import BaseCatalogo, BaseJournal, ESQUEMA_JOURNAL
from nucleo.cola import Orquestador
from servicio.recompresion import Recompresion


@pytest.fixture
def xdg(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_DATA_HOME", str(tmp_path / "xdg"))
    monkeypatch.delenv("COMPRESION_ESTACION", raising=False)
    monkeypatch.delenv("COMPRESION_ESTACION_TOKEN", raising=False)
    monkeypatch.delenv("COMPRESION_TRABAJO", raising=False)
    config_mod.recargar()
    yield config_mod.config()


def test_criterio_17_sonda_de_motor(xdg):
    assert xdg.sonda_de("cpu") == xdg.sonda
    gpu = xdg.sonda_de("gpu")
    assert gpu["crf_inicial"] == 26
    assert gpu["crf_minimo"] == 22
    assert gpu["crf_maximo"] == 32
    for clave, valor in xdg.sonda.items():
        if clave not in ("crf_inicial", "crf_minimo", "crf_maximo"):
            assert gpu[clave] == valor


def test_criterio_18_journal_migra_motor_y_crf_por_motor(xdg, tmp_path):
    base = xdg.datos / "journal.sqlite"
    base.parent.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(str(base))
    con.executescript(ESQUEMA_JOURNAL)
    con.close()
    journal = BaseJournal()
    columnas = {f["name"] for f in journal.con.execute(
        "PRAGMA table_info(trabajos)")}
    assert "motor" in columnas

    def alta(nombre: str, obra: str, crf: int, motor: str | None) -> int:
        ruta = tmp_path / nombre
        ruta.write_bytes(b"x")
        tid = journal.encolar({
            "ruta_local": str(ruta), "titulo": nombre, "obra": obra,
            "tamano": 1,
        })
        journal.actualizar(tid, crf=crf, version_sonda=2)
        if motor is not None:
            journal.actualizar(tid, motor=motor)
        return tid

    alta("cpu.mkv", "SoloCPU", 20, "cpu")
    alta("gpu.mkv", "SoloGPU", 24, "gpu")
    alta("nulo.mkv", "Vieja", 19, None)

    version = 2
    assert journal.crf_de_obra("SoloCPU", 0, version, motor="cpu") == 20
    assert journal.crf_de_obra("SoloCPU", 0, version, motor="gpu") is None
    assert journal.crf_de_obra("SoloGPU", 0, version, motor="gpu") == 24
    assert journal.crf_de_obra("SoloGPU", 0, version, motor="cpu") is None
    assert journal.crf_de_obra("Vieja", 0, version, motor="cpu") == 19
    assert journal.crf_de_obra("Vieja", 0, version) == 19
    assert journal.crf_de_obra("Vieja", 0, version, motor="gpu") is None


def test_criterio_20_procesar_estacion_perdida_reintenta(xdg, tmp_path,
                                                         monkeypatch):
    journal = BaseJournal()
    origen = tmp_path / "peli.mkv"
    origen.write_bytes(b"x")
    tid = journal.encolar({
        "ruta_local": str(origen), "titulo": "Peli", "tamano": 1,
    })
    journal.actualizar(tid, estado="pendiente", crf=22, motor="cpu")

    monkeypatch.setattr(ffmpeg, "subtitulos_que_se_pierden",
                        lambda *a, **k: [])
    monkeypatch.setattr(ffmpeg, "marcas_rotas", lambda *a, **k: "")

    def falla(*args, **kwargs):
        raise ffmpeg.EstacionPerdida("estación GPU perdida: se fue")

    monkeypatch.setattr(codificar, "codificar", falla)
    monkeypatch.setattr("nucleo.cola._sitio_que_falta", lambda *a, **k: "")

    Orquestador(journal=journal).procesar(journal.trabajo(tid))

    fila = journal.trabajo(tid)
    assert fila["estado"] == "pendiente"
    assert "estación GPU perdida" in (fila["mensaje"] or "")
    eventos = journal.eventos(tid)
    assert any(e["fase"] == "estacion" for e in eventos)
    assert not any(e["fase"] == "error" for e in eventos)


def test_estacion_corrupta_da_cpu_y_avisa_una_sola_vez(xdg, tmp_path,
                                                       monkeypatch, capsys):
    fichero = tmp_path / "estacion_nas.json"
    fichero.write_text("{no es json", encoding="utf-8")
    monkeypatch.setenv("COMPRESION_ESTACION", str(fichero))
    assert motor.elegir() == "cpu"
    assert motor.elegir() == "cpu"
    err = capsys.readouterr().err
    assert err.count("no puedo leer") == 1
    assert str(fichero) in err


def test_estacion_sin_fichero_no_avisa(xdg, tmp_path, monkeypatch, capsys):
    monkeypatch.setenv("COMPRESION_ESTACION", str(tmp_path / "no_existe.json"))
    assert motor.elegir() == "cpu"
    assert "no puedo leer" not in capsys.readouterr().err


def test_estacion_desactivada_da_cpu_sin_aviso_y_vuelve_al_activarla(
        xdg, tmp_path, monkeypatch, capsys):
    fichero = tmp_path / "estacion_nas.json"
    token = tmp_path / "token.txt"
    token.write_text("tok", encoding="utf-8")

    def escribir(datos):
        fichero.write_text(json.dumps(datos), encoding="utf-8")
        mtime = fichero.stat().st_mtime_ns
        os.utime(fichero, ns=(mtime + 1_000_000, mtime + 1_000_000))

    monkeypatch.setenv("COMPRESION_ESTACION", str(fichero))
    monkeypatch.setenv("COMPRESION_ESTACION_TOKEN", str(token))
    monkeypatch.setattr(motor.Estacion, "disponible", lambda self: True)

    escribir({"url": "http://127.0.0.1:1"})
    assert motor.estacion() is not None

    escribir({"url": "http://127.0.0.1:1", "enabled": False})
    assert motor.estacion() is None
    assert motor.elegir() == "cpu"
    assert capsys.readouterr().err == ""

    escribir({"url": "http://127.0.0.1:1", "enabled": True})
    assert motor.estacion() is not None
    assert motor.elegir() == "gpu"


def test_estacion_sin_token_avisa_una_sola_vez(xdg, tmp_path, monkeypatch,
                                              capsys):
    fichero = tmp_path / "estacion_nas.json"
    fichero.write_text(json.dumps({"url": "http://127.0.0.1:1"}),
                       encoding="utf-8")
    monkeypatch.setenv("COMPRESION_ESTACION", str(fichero))
    monkeypatch.delenv("COMPRESION_ESTACION_TOKEN", raising=False)
    assert motor.elegir() == "cpu"
    assert motor.elegir() == "cpu"
    err = capsys.readouterr().err
    assert err.count("sin token") == 1


def test_popen_con_ruta_fuera_es_estacion_perdida_y_pausa(estacion):
    assert motor.elegir() == "gpu"
    with pytest.raises(ffmpeg.EstacionPerdida, match="forbidden"):
        motor.estacion().popen(["-i", "/etc/hosts"], None, None)
    assert motor.elegir() == "cpu"


def test_popen_con_token_malo_es_estacion_perdida(estacion, tmp_path,
                                                  monkeypatch):
    malo = tmp_path / "token_malo.txt"
    malo.write_text("otro-token", encoding="utf-8")
    monkeypatch.setenv("COMPRESION_ESTACION_TOKEN", str(malo))
    with pytest.raises(ffmpeg.EstacionPerdida, match="unauthorized"):
        motor.estacion().popen(["-i", "/etc/hosts"], None, None)


def test_pausa_termina_y_se_configura(estacion, monkeypatch):
    assert motor.elegir() == "gpu"
    motor.marcar_perdida()
    assert motor.elegir() == "cpu"
    monkeypatch.setattr(motor, "_pausa_hasta", 0.0)
    assert motor.elegir() == "gpu"
    datos = json.loads(estacion.ajustes_path.read_text(encoding="utf-8"))
    datos.setdefault("estacion", {})["pausa_perdida_s"] = 0
    estacion.ajustes_path.write_text(json.dumps(datos), encoding="utf-8")
    config_mod.recargar()
    motor.marcar_perdida()
    assert motor.elegir() == "gpu"


def test_defecto_de_pausa_documentado_en_config(xdg):
    assert xdg.get("estacion")["pausa_perdida_s"] == 30
    assert xdg.get("estacion")["max_espera_cola_s"] == 300
    assert xdg.get("estacion")["segundos_por_trabajo"] == 600
    assert "sondeo_s" not in xdg.get("estacion")


def test_migracion_abierta_dos_veces_no_duplica_ni_pierde(xdg, tmp_path):
    base = xdg.datos / "journal.sqlite"
    base.parent.mkdir(parents=True, exist_ok=True)
    con = sqlite3.connect(str(base))
    con.executescript(ESQUEMA_JOURNAL)
    con.close()
    primero = BaseJournal()
    ruta = tmp_path / "a.mkv"
    ruta.write_bytes(b"x")
    tid = primero.encolar({"ruta_local": str(ruta), "titulo": "A", "tamano": 1})
    primero.actualizar(tid, motor="gpu")
    primero.con.close()

    segundo = BaseJournal()
    columnas = [f["name"] for f in segundo.con.execute(
        "PRAGMA table_info(trabajos)")]
    assert columnas.count("motor") == 1
    assert segundo.trabajo(tid)["motor"] == "gpu"


@pytest.mark.parametrize("funcion", ["vmaf", "vmaf_de_tramo"])
def test_vmaf_con_motor_gpu_va_a_la_estacion_con_sus_hilos(
        arrancar_estacion, tmp_path, monkeypatch, funcion):
    est = arrancar_estacion(hilos_vmaf=5)
    monkeypatch.setattr(ffmpeg, "cadencia", lambda ruta: "24/1")
    a = tmp_path / "a.mkv"
    b = tmp_path / "b.mkv"
    a.write_bytes(b"x")
    b.write_bytes(b"x")
    with motor.usar("gpu"):
        if funcion == "vmaf":
            media = ffmpeg.vmaf(str(a), str(b))
        else:
            media = ffmpeg.vmaf_de_tramo(str(a), str(b), 10.0, 30.0)
    assert media == pytest.approx(93.0)
    args = json.loads(est.registro.read_text(encoding="utf-8").splitlines()[-1])
    assert any("n_threads=5" in argumento for argumento in args)


def test_vmaf_gpu_sin_estacion_es_estacion_perdida(xdg, tmp_path,
                                                   monkeypatch):
    monkeypatch.setattr(ffmpeg, "cadencia", lambda ruta: "24/1")
    with motor.usar("gpu"):
        with pytest.raises(ffmpeg.EstacionPerdida, match="no está configurada"):
            ffmpeg.vmaf("a.mkv", "b.mkv")


def test_estado_folders_raices_y_trabajo_sin_repetidas_ni_anidadas(
        xdg, monkeypatch, tmp_path):
    catalogo = BaseCatalogo()
    catalogo.anadir_raiz("/x/ab", "ab")
    catalogo.anadir_raiz("/x/a", "a")
    catalogo.anadir_raiz("/x/a", "repetida")
    monkeypatch.setattr(xdg, "trabajo", Path("/x/a/t"))
    recompresion = Recompresion(threading.Lock())
    assert recompresion.estado()["folders"] == ["/x/a", "/x/ab"]
    monkeypatch.setattr(xdg, "trabajo", Path("/y/t"))
    assert recompresion.estado()["folders"] == ["/x/a", "/x/ab", "/y/t"]
