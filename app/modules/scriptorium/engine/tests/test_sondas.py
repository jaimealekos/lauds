# -*- coding: utf-8 -*-
"""Pruebas de la cola de sondas sueltas."""
from __future__ import annotations

import json
import threading
import time

from nucleo import motor
from nucleo.sonda import ResultadoSonda
from servicio.sondas import Sondas


def _esperar(sondas: Sondas, ident: str, estado: str, tiempo: float = 3.0) -> dict:
    limite = time.monotonic() + tiempo
    while time.monotonic() < limite:
        rec = sondas.obtener(ident)
        if rec is not None and rec["state"] == estado:
            return rec
        time.sleep(0.01)
    raise AssertionError(f"la sonda {ident} no llegó a {estado}: {sondas.obtener(ident)}")


def _fichero(tmp_path, nombre: str = "peli.mkv"):
    ruta = tmp_path / nombre
    ruta.write_bytes(b"x")
    return ruta


def test_sonda_rentable_guarda_resultado_y_ahorro(tmp_path):
    carpeta = tmp_path / "sondas"
    fichero = _fichero(tmp_path)
    llamadas = []

    def falso(ruta, progreso, cancelar):
        llamadas.append(ruta)
        progreso("mitad", 0.5)
        return ResultadoSonda(rentable=True, motivo="x", crf=22, vmaf=93.1,
                              ahorro=0.4, tamano_estimado=600,
                              tamano_original=1000)

    sondas = Sondas(carpeta, threading.Lock(), falso)
    rec = sondas.crear(str(fichero))
    assert rec["state"] == "queued"
    en_disco = json.loads((carpeta / f"{rec['id']}.json").read_text(encoding="utf-8"))
    assert en_disco["state"] == "queued"

    sondas.arrancar()
    try:
        final = _esperar(sondas, rec["id"], "done")
    finally:
        sondas.parar()

    assert llamadas == [str(fichero)]
    assert final["result"]["crf"] == 22
    assert final["result"]["ahorro_bytes"] == 400
    assert final["result"]["motivo"] == "x"
    assert final["result"]["vmaf"] == 93.1
    assert final["progress"] == {"text": "mitad", "fraction": 0.5}
    assert final["created_at"] and final["started_at"] and final["finished_at"]


def test_sonda_con_error_guarda_excepcion(tmp_path):
    carpeta = tmp_path / "sondas"
    fichero = _fichero(tmp_path)

    def falso(ruta, progreso, cancelar):
        raise RuntimeError("boom")

    sondas = Sondas(carpeta, threading.Lock(), falso)
    rec = sondas.crear(str(fichero))
    sondas.arrancar()
    try:
        final = _esperar(sondas, rec["id"], "error")
    finally:
        sondas.parar()
    assert final["error"] == "RuntimeError: boom"


def test_segunda_sonda_espera_a_la_primera(tmp_path):
    carpeta = tmp_path / "sondas"
    primero = _fichero(tmp_path, "primero.mkv")
    segundo = _fichero(tmp_path, "segundo.mkv")
    empezo = threading.Event()
    soltar = threading.Event()
    iniciados = []

    def falso(ruta, progreso, cancelar):
        iniciados.append(ruta)
        if len(iniciados) == 1:
            empezo.set()
            soltar.wait(3)
        return ResultadoSonda(True, "ok", crf=22, vmaf=93.0, ahorro=0.3,
                              tamano_estimado=700, tamano_original=1000)

    sondas = Sondas(carpeta, threading.Lock(), falso)
    id1 = sondas.crear(str(primero))["id"]
    id2 = sondas.crear(str(segundo))["id"]
    sondas.arrancar()
    try:
        assert empezo.wait(2)
        time.sleep(0.05)
        assert iniciados == [str(primero)]
        soltar.set()
        _esperar(sondas, id1, "done")
        _esperar(sondas, id2, "done")
    finally:
        soltar.set()
        sondas.parar()
    assert iniciados == [str(primero), str(segundo)]


def test_borrar_sonda_en_cola_la_deja_cancelada(tmp_path):
    carpeta = tmp_path / "sondas"
    fichero = _fichero(tmp_path)

    def falso(ruta, progreso, cancelar):
        return ResultadoSonda(True, "ok")

    sondas = Sondas(carpeta, threading.Lock(), falso)
    rec = sondas.crear(str(fichero))
    estado, cuerpo = sondas.borrar(rec["id"])
    assert estado == 200
    assert cuerpo["state"] == "cancelled"
    assert sondas.obtener(rec["id"])["state"] == "cancelled"


def test_borrar_sonda_en_marcha_pasa_a_cancelada_al_volver(tmp_path):
    carpeta = tmp_path / "sondas"
    fichero = _fichero(tmp_path)
    empezo = threading.Event()
    soltar = threading.Event()

    def falso(ruta, progreso, cancelar):
        empezo.set()
        soltar.wait(3)
        return ResultadoSonda(True, "ok")

    sondas = Sondas(carpeta, threading.Lock(), falso)
    rec = sondas.crear(str(fichero))
    sondas.arrancar()
    try:
        assert empezo.wait(2)
        estado, cuerpo = sondas.borrar(rec["id"])
        assert estado == 202
        assert cuerpo["state"] == "running"
        assert sondas.obtener(rec["id"])["state"] == "running"
        soltar.set()
        final = _esperar(sondas, rec["id"], "cancelled")
    finally:
        soltar.set()
        sondas.parar()
    assert final["result"] is None


def test_borrar_sonda_terminada_la_elimina(tmp_path):
    carpeta = tmp_path / "sondas"
    fichero = _fichero(tmp_path)

    def falso(ruta, progreso, cancelar):
        return ResultadoSonda(True, "ok")

    sondas = Sondas(carpeta, threading.Lock(), falso)
    rec = sondas.crear(str(fichero))
    sondas.arrancar()
    try:
        _esperar(sondas, rec["id"], "done")
    finally:
        sondas.parar()
    estado, cuerpo = sondas.borrar(rec["id"])
    assert estado == 204
    assert cuerpo is None
    assert sondas.obtener(rec["id"]) is None
    assert not (carpeta / f"{rec['id']}.json").exists()


def _registro(ident: str, estado: str, ruta: str) -> dict:
    return {
        "id": ident, "path": ruta, "state": estado,
        "created_at": "2026-01-01T00:00:00+00:00",
        "started_at": None, "finished_at": None,
        "progress": None, "result": None, "error": None,
    }


def test_arranque_repara_sondas_e_ignora_restos(tmp_path):
    carpeta = tmp_path / "sondas"
    carpeta.mkdir()
    fichero = _fichero(tmp_path)
    id_running = "aaaaaaaaaaaa"
    id_queued = "bbbbbbbbbbbb"
    id_corrupto = "cccccccccccc"
    id_tmp = "dddddddddddd"
    (carpeta / f"{id_running}.json").write_text(
        json.dumps(_registro(id_running, "running", str(fichero))), encoding="utf-8")
    (carpeta / f"{id_queued}.json").write_text(
        json.dumps(_registro(id_queued, "queued", str(fichero))), encoding="utf-8")
    (carpeta / f"{id_tmp}.json.tmp").write_text("{}", encoding="utf-8")
    (carpeta / f"{id_corrupto}.json").write_text("{no es json", encoding="utf-8")

    empezo = threading.Event()
    soltar = threading.Event()
    llamadas = []

    def falso(ruta, progreso, cancelar):
        llamadas.append(ruta)
        empezo.set()
        soltar.wait(3)
        return ResultadoSonda(True, "ok")

    sondas = Sondas(carpeta, threading.Lock(), falso)
    try:
        sondas.arrancar()
        assert empezo.wait(2)
        assert llamadas == [str(fichero)]

        error = sondas.obtener(id_running)
        assert error["state"] == "error"
        assert error["error"] == "interrumpida al reiniciar el servicio"
        assert error["finished_at"] is not None

        assert sondas.obtener(id_queued)["state"] == "running"
        assert not (carpeta / f"{id_tmp}.json.tmp").exists()
        assert not (carpeta / f"{id_corrupto}.json").exists()
        assert (carpeta / f"{id_corrupto}.json.corrupto").exists()

        soltar.set()
        _esperar(sondas, id_queued, "done")
    finally:
        soltar.set()
        sondas.parar()


def test_sonda_estacion_perdida_queda_en_error_y_el_motor_se_fija_al_ejecutar(tmp_path):
    fichero = _fichero(tmp_path)

    def pierde(ruta, progreso, cancelar):
        raise motor.EstacionPerdida("estación GPU perdida: se fue")

    sondas = Sondas(tmp_path / "sondas", threading.Lock(), pierde)
    rec = sondas.crear(str(fichero))
    assert rec["engine"] is None  # crear() no pregunta a la estación
    sondas.arrancar()
    try:
        final = _esperar(sondas, rec["id"], "error")
    finally:
        sondas.parar()
    assert final["error"].startswith("estación GPU perdida")
    assert final["engine"] == "cpu"
