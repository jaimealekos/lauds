# -*- coding: utf-8 -*-
"""Pruebas de las rutas HTTP del servicio."""
from __future__ import annotations

import http.client
import json
import os
import shutil
import threading
import time
from contextlib import contextmanager

import pytest

from nucleo import config as config_mod
from nucleo import reemplazo
from nucleo.bd import BaseCatalogo, BaseJournal
from nucleo.sonda import ResultadoSonda
from servicio.http import crear_servidor
from servicio.recompresion import Recompresion
from servicio.sondas import Sondas


@pytest.fixture
def xdg(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_DATA_HOME", str(tmp_path / "xdg"))
    config_mod.recargar()
    yield config_mod.config()


@contextmanager
def _servicio(tmp_path, raiz, orquestador_factory=None, sondear=None):
    cpu = threading.Lock()
    recompresion = Recompresion(cpu, orquestador_factory)
    if sondear is None:
        sondear = lambda ruta, progreso, cancelar: ResultadoSonda(True, "ok")
    sondas = Sondas(tmp_path / "sondas", cpu, sondear)
    servidor = crear_servidor("127.0.0.1", 0, sondas, recompresion, [str(raiz)])
    hilo = threading.Thread(target=servidor.serve_forever, daemon=True)
    hilo.start()
    srv = type("Srv", (), {})()
    srv.puerto = servidor.server_address[1]
    srv.sondas = sondas
    srv.recompresion = recompresion
    try:
        yield srv
    finally:
        servidor.shutdown()
        servidor.server_close()
        hilo.join(timeout=2)
        recompresion.parar()
        sondas.parar()


def _peticion(srv, metodo: str, ruta: str, cuerpo=None) -> tuple[int, object]:
    conexion = http.client.HTTPConnection("127.0.0.1", srv.puerto, timeout=5)
    datos = None if cuerpo is None else json.dumps(cuerpo).encode("utf-8")
    cabeceras = {"Content-Type": "application/json"} if datos is not None else {}
    conexion.request(metodo, ruta, body=datos, headers=cabeceras)
    respuesta = conexion.getresponse()
    crudo = respuesta.read()
    estado = respuesta.status
    conexion.close()
    objeto = json.loads(crudo.decode("utf-8")) if crudo else None
    return estado, objeto


class _OrquestadorFalso:
    def __init__(self):
        self.journal = BaseJournal()
        self.empezo = threading.Event()
        self.soltar = threading.Event()
        self.bloquear = False
        self.aprobado = threading.Event()
        self.aprobados: list[int] = []

    def completar_obras(self) -> int:
        return 0

    def procesar(self, trabajo) -> None:
        self.empezo.set()
        if self.bloquear:
            self.soltar.wait(3)
        self.journal.actualizar(int(trabajo["id"]), estado="rechazado")

    def aprobar(self, trabajo_id: int, progreso=None) -> None:
        self.aprobados.append(trabajo_id)
        self.journal.actualizar(trabajo_id, estado="aprobado")
        self.aprobado.set()

    def rechazar(self, trabajo_id: int, motivo: str = "") -> None:
        self.journal.actualizar(trabajo_id, estado="rechazado", mensaje=motivo)

    def parar(self) -> None:
        pass

    def abortar(self) -> None:
        pass

    def reanudar(self) -> None:
        pass


@pytest.mark.parametrize("endpoint", ["/probes", "/jobs"])
def test_validacion_de_rutas(xdg, tmp_path, endpoint):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    dentro = raiz / "peli.mkv"
    dentro.write_bytes(b"x")
    fuera_dir = tmp_path / "fuera"
    fuera_dir.mkdir()
    fuera = fuera_dir / "fuera.mkv"
    fuera.write_bytes(b"x")
    enlace = raiz / "enlace.mkv"
    os.symlink(fuera, enlace)

    casos = {
        "relativa": "peli.mkv",
        "inexistente": str(raiz / "noexiste.mkv"),
        "directorio": str(raiz),
        "fuera": str(fuera),
        "punto_punto": str(raiz / ".." / "fuera" / "fuera.mkv"),
        "enlace": str(enlace),
    }
    with _servicio(tmp_path, raiz) as srv:
        for nombre, ruta in casos.items():
            cuerpo = {"path": ruta}
            if endpoint == "/jobs":
                cuerpo["title"] = "x"
            estado, respuesta = _peticion(srv, "POST", endpoint, cuerpo)
            assert estado == 400, f"{nombre}: {estado} {respuesta}"
            assert respuesta and respuesta.get("error"), nombre


def test_post_jobs_con_fichero_pequeno_y_get(xdg, tmp_path):
    if shutil.which("ffprobe") is None:
        pytest.skip("sin ffprobe en el PATH")
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"no es un video de verdad")

    with _servicio(tmp_path, raiz) as srv:
        estado, trabajo = _peticion(
            srv, "POST", "/jobs",
            {"path": str(fichero), "title": ""})
        assert estado == 202
        assert isinstance(trabajo["id"], int)
        assert trabajo["titulo"] == "peli.mkv"

        estado, detalle = _peticion(srv, "GET", f"/jobs/{trabajo['id']}")
        assert estado == 200
        assert detalle["id"] == trabajo["id"]
        assert isinstance(detalle["eventos"], list)

        estado, lista = _peticion(srv, "GET", "/jobs")
        assert estado == 200
        assert any(j["id"] == trabajo["id"] for j in lista)


def test_aprobar_y_rechazar_trabajos(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")

    with _servicio(tmp_path, raiz) as srv:
        journal = BaseJournal()
        tid = journal.encolar({"ruta_local": str(fichero), "titulo": "Peli",
                               "tamano": 1})

        estado, cuerpo = _peticion(srv, "POST", f"/jobs/{tid}/approve")
        assert estado == 409
        assert cuerpo["estado"] == "pendiente"

        estado, _ = _peticion(srv, "POST", "/jobs/999999/approve")
        assert estado == 404

        journal.actualizar(tid, estado="revision")
        estado, cuerpo = _peticion(
            srv, "POST", f"/jobs/{tid}/reject", {"reason": "no convence"})
        assert estado == 200
        assert cuerpo["estado"] == "rechazado"
        assert journal.trabajo(tid)["estado"] == "rechazado"

        estado, _ = _peticion(
            srv, "POST", f"/jobs/{tid}/reject", {"reason": "otra vez"})
        assert estado == 409


def test_approve_en_revision_responde_202(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    falso = _OrquestadorFalso()

    with _servicio(tmp_path, raiz, orquestador_factory=lambda: falso) as srv:
        job = srv.recompresion.encolar(str(fichero), "Peli")
        falso.journal.actualizar(int(job["id"]), estado="revision")
        estado, cuerpo = _peticion(
            srv, "POST", f"/jobs/{job['id']}/approve")
        assert estado == 202
        assert cuerpo["id"] == job["id"]
        assert falso.aprobado.wait(2)
        assert falso.aprobados == [job["id"]]


def test_delete_de_trabajo_por_http(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    with _servicio(tmp_path, raiz) as srv:
        job = srv.recompresion.encolar(str(fichero), "Peli")
        estado, cuerpo = _peticion(srv, "DELETE", f"/jobs/{job['id']}")
        assert estado == 204 and cuerpo is None
        estado, _ = _peticion(srv, "GET", f"/jobs/{job['id']}")
        assert estado == 404
        estado, _ = _peticion(srv, "DELETE", "/jobs/999999")
        assert estado == 404


def test_delete_de_trabajo_en_marcha_responde_409(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    falso = _OrquestadorFalso()
    falso.bloquear = True

    with _servicio(tmp_path, raiz, orquestador_factory=lambda: falso) as srv:
        srv.recompresion.arrancar()
        estado, job = _peticion(
            srv, "POST", "/jobs", {"path": str(fichero), "title": "Peli"})
        assert estado == 202
        assert falso.empezo.wait(2)
        try:
            estado, _ = _peticion(srv, "DELETE", f"/jobs/{job['id']}")
            assert estado == 409
        finally:
            falso.soltar.set()


def test_usa_ruta_real_y_raiz_de_la_encuentra(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    real = raiz / "peli.mkv"
    real.write_bytes(b"x")
    enlace = raiz / "enlace.mkv"
    os.symlink(real, enlace)
    BaseCatalogo().anadir_raiz(str(raiz))

    with _servicio(tmp_path, raiz) as srv:
        estado, sonda = _peticion(srv, "POST", "/probes", {"path": str(enlace)})
        assert estado == 202
        assert sonda["path"] == os.path.realpath(str(enlace))

        estado, trabajo = _peticion(
            srv, "POST", "/jobs", {"path": str(enlace), "title": "Peli"})
        assert estado == 202
        assert trabajo["ruta_local"] == os.path.realpath(str(enlace))
        raiz_vista = reemplazo.raiz_de(trabajo["ruta_local"])
        assert raiz_vista is not None
        assert os.path.realpath(raiz_vista) == os.path.realpath(str(raiz))


def test_content_length_invalido_y_cuerpo_demasiado_grande(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    with _servicio(tmp_path, raiz) as srv:
        conexion = http.client.HTTPConnection(
            "127.0.0.1", srv.puerto, timeout=5)
        conexion.putrequest("POST", "/probes")
        conexion.putheader("Content-Type", "application/json")
        conexion.putheader("Content-Length", "abc")
        conexion.endheaders()
        respuesta = conexion.getresponse()
        crudo = respuesta.read()
        estado = respuesta.status
        conexion.close()
        assert estado == 400
        assert json.loads(crudo.decode("utf-8"))["error"]

        cuerpo = {"path": str(fichero),
                  "relleno": "a" * (1024 * 1024)}
        estado, respuesta = _peticion(srv, "POST", "/probes", cuerpo)
        assert estado == 413
        assert respuesta.get("error")


def test_status_pause_y_resume(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    with _servicio(tmp_path, raiz) as srv:
        estado, datos = _peticion(srv, "GET", "/status")
        assert estado == 200
        assert datos["paused"] is False
        assert datos["probes_running"] is None
        assert "current" in datos and "progress" in datos
        assert isinstance(datos["counts"], dict)
        assert isinstance(datos["saving"], dict)

        estado, datos = _peticion(srv, "POST", "/pause")
        assert estado == 200
        assert datos["paused"] is True
        estado, datos = _peticion(srv, "GET", "/status")
        assert estado == 200 and datos["paused"] is True

        estado, datos = _peticion(srv, "POST", "/resume")
        assert estado == 200
        assert datos["paused"] is False
        estado, datos = _peticion(srv, "GET", "/status")
        assert estado == 200 and datos["paused"] is False


def test_delete_de_sonda_por_http(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    with _servicio(tmp_path, raiz) as srv:
        estado, sonda = _peticion(srv, "POST", "/probes", {"path": str(fichero)})
        assert estado == 202
        assert sonda["state"] == "queued"

        estado, cuerpo = _peticion(srv, "DELETE", f"/probes/{sonda['id']}")
        assert estado == 200
        assert cuerpo["state"] == "cancelled"

        estado, cuerpo = _peticion(srv, "DELETE", f"/probes/{sonda['id']}")
        assert estado == 204 and cuerpo is None

        estado, _ = _peticion(srv, "GET", f"/probes/{sonda['id']}")
        assert estado == 404


def test_delete_de_sonda_en_marcha_por_http(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    empezo = threading.Event()
    soltar = threading.Event()

    def falso(ruta, progreso, cancelar):
        empezo.set()
        soltar.wait(3)
        return ResultadoSonda(True, "ok")

    with _servicio(tmp_path, raiz, sondear=falso) as srv:
        srv.sondas.arrancar()
        estado, sonda = _peticion(srv, "POST", "/probes", {"path": str(fichero)})
        assert estado == 202
        assert empezo.wait(2)

        estado, _ = _peticion(srv, "DELETE", f"/probes/{sonda['id']}")
        assert estado == 202
        soltar.set()

        limite = time.monotonic() + 3.0
        final = None
        while time.monotonic() < limite:
            estado, final = _peticion(srv, "GET", f"/probes/{sonda['id']}")
            if estado == 200 and final["state"] == "cancelled":
                break
            time.sleep(0.01)
        assert final["state"] == "cancelled"
