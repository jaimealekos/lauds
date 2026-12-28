# -*- coding: utf-8 -*-
"""Pruebas del hilo de recompresión y de la exclusión de CPU."""
from __future__ import annotations

import threading
import time

import pytest

from nucleo import config as config_mod
from nucleo.bd import BaseJournal
from nucleo.sonda import ResultadoSonda
from servicio.recompresion import Recompresion
from servicio.sondas import Sondas


@pytest.fixture
def xdg(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_DATA_HOME", str(tmp_path / "xdg"))
    config_mod.recargar()
    yield config_mod.config()


class OrquestadorFalso:
    def __init__(self, journal=None, dormir: float = 0.0, intervalos=None):
        self.journal = journal or BaseJournal()
        self.dormir = dormir
        self.intervalos = intervalos if intervalos is not None else []
        self.procesados: list[int] = []
        self.iniciado = threading.Event()
        self._parar = False

    def completar_obras(self) -> int:
        return 0

    def procesar(self, trabajo) -> None:
        tid = int(trabajo["id"])
        self.iniciado.set()
        inicio = time.monotonic()
        if self.dormir:
            time.sleep(self.dormir)
        self.intervalos.append(("recompresion", inicio, time.monotonic()))
        self.procesados.append(tid)
        self.journal.actualizar(tid, estado="rechazado", mensaje="prueba")

    def aprobar(self, trabajo_id: int, progreso=None):
        self.journal.actualizar(trabajo_id, estado="aprobado", mensaje="aprobado")

    def rechazar(self, trabajo_id: int, motivo: str = "") -> None:
        self.journal.actualizar(trabajo_id, estado="rechazado", mensaje=motivo)
        self.journal.registrar(trabajo_id, "revision", f"Rechazada: {motivo}")

    def parar(self) -> None:
        self._parar = True

    def abortar(self) -> None:
        self._parar = True

    def reanudar(self) -> None:
        self._parar = False


def _esperar_sonda(sondas: Sondas, ident: str, estado: str,
                   tiempo: float = 4.0) -> dict:
    limite = time.monotonic() + tiempo
    while time.monotonic() < limite:
        rec = sondas.obtener(ident)
        if rec is not None and rec["state"] == estado:
            return rec
        time.sleep(0.01)
    raise AssertionError(f"la sonda no llegó a {estado}: {sondas.obtener(ident)}")


def test_cpu_no_se_solapa_entre_recompresion_y_sonda(xdg, tmp_path):
    cpu = threading.Lock()
    intervalos: list[tuple[str, float, float]] = []
    falso = OrquestadorFalso(dormir=0.3, intervalos=intervalos)
    recompresion = Recompresion(cpu, lambda: falso)

    def sondear_falso(ruta, progreso, cancelar):
        inicio = time.monotonic()
        time.sleep(0.3)
        intervalos.append(("sonda", inicio, time.monotonic()))
        return ResultadoSonda(True, "ok", crf=22, vmaf=93.0, ahorro=0.3,
                              tamano_estimado=700, tamano_original=1000)

    sondas = Sondas(tmp_path / "sondas", cpu, sondear_falso)
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")

    recompresion.arrancar()
    sondas.arrancar()
    try:
        job = recompresion.encolar(str(fichero), "Peli")
        assert falso.iniciado.wait(2)
        sonda = sondas.crear(str(fichero))
        _esperar_sonda(sondas, sonda["id"], "done", tiempo=5.0)

        limite = time.monotonic() + 3.0
        while time.monotonic() < limite:
            if recompresion.obtener(int(job["id"]))["estado"] != "pendiente":
                break
            time.sleep(0.01)
    finally:
        recompresion.parar()
        sondas.parar()

    assert len(intervalos) == 2
    (_, ini1, fin1), (_, ini2, fin2) = sorted(
        intervalos, key=lambda x: x[1])
    assert fin1 <= ini2


def test_trabajo_en_fase_intermedia_se_procesa_al_arrancar(xdg, tmp_path):
    journal = BaseJournal()
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")
    tid = journal.encolar({"ruta_local": str(fichero), "titulo": "Peli",
                           "tamano": 1})
    journal.actualizar(tid, estado="codificando")

    falso = OrquestadorFalso(journal=journal)
    recompresion = Recompresion(threading.Lock(), lambda: falso)
    recompresion.arrancar()
    try:
        limite = time.monotonic() + 3.0
        while time.monotonic() < limite and tid not in falso.procesados:
            time.sleep(0.01)
    finally:
        recompresion.parar()

    assert tid in falso.procesados
    final = journal.trabajo(tid)
    assert final["estado"] == "rechazado"
