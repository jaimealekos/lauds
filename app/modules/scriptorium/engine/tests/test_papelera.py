# -*- coding: utf-8 -*-
"""Pruebas de la papelera de la compresión y su purga."""
from __future__ import annotations

import http.client
import json
import threading
import time
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone

import pytest

from nucleo import config as config_mod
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

    def completar_obras(self) -> int:
        return 0

    def procesar(self, trabajo) -> None:
        self.journal.actualizar(int(trabajo["id"]), estado="rechazado")

    def aprobar(self, trabajo_id: int, progreso=None) -> None:
        self.journal.actualizar(trabajo_id, estado="aprobado")

    def rechazar(self, trabajo_id: int, motivo: str = "") -> None:
        self.journal.actualizar(trabajo_id, estado="rechazado", mensaje=motivo)

    def parar(self) -> None:
        pass

    def abortar(self) -> None:
        pass

    def reanudar(self) -> None:
        pass


def _crear_trabajo(journal, ruta, titulo="Peli", estado="aprobado",
                   tamano_original=1000, tamano_nuevo=400) -> int:
    tid = journal.encolar({
        "ruta_local": str(ruta), "titulo": titulo, "tamano": tamano_original})
    journal.actualizar(
        tid, estado=estado, tamano_original=tamano_original,
        tamano_nuevo=tamano_nuevo)
    return int(tid)


def _poner_en_papelera(journal, raiz, nombre, trabajo_id, titulo="Peli",
                       tamano=1000, tamano_nuevo=400, movido_en=None):
    original = raiz / nombre
    carpeta = raiz / "_papelera_kompressor"
    destino = carpeta / nombre
    carpeta.mkdir(parents=True, exist_ok=True)
    destino.write_bytes(b"original" * 100)
    original.write_bytes(b"h265")
    fila_id = journal.anotar_papelera(
        trabajo_id, titulo, str(original), str(destino), str(destino),
        tamano, tamano_nuevo=tamano_nuevo, origen_local=str(original))
    if movido_en is not None:
        with journal.con:
            journal.con.execute(
                "UPDATE papelera SET movido_en=? WHERE id=?",
                (movido_en.isoformat(), fila_id))
    return int(fila_id), original, destino


def test_papelera_caducada_filtra_por_antiguedad_estado_y_purga(
        xdg, tmp_path, capsys):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    journal = BaseJournal()
    tid = _crear_trabajo(journal, raiz / "peli.mkv")
    movido = datetime.now(timezone.utc).astimezone().replace(microsecond=0)
    fid, _, _ = _poner_en_papelera(
        journal, raiz, "peli.mkv", tid, movido_en=movido)

    caducadas = journal.papelera_caducada(30, movido + timedelta(days=31))
    assert [f["id"] for f in caducadas] == [fid]
    assert journal.papelera_caducada(30, movido + timedelta(days=29)) == []

    journal.actualizar(tid, estado="revision")
    assert journal.papelera_caducada(30, movido + timedelta(days=31)) == []
    journal.actualizar(tid, estado="sustituyendo")
    assert journal.papelera_caducada(30, movido + timedelta(days=31)) == []
    journal.actualizar(tid, estado="aprobado")

    journal.marcar_purgado([fid])
    assert journal.papelera_caducada(30, movido + timedelta(days=31)) == []

    tid2 = _crear_trabajo(journal, raiz / "otra.mkv")
    fid2, _, _ = _poner_en_papelera(
        journal, raiz, "otra.mkv", tid2, movido_en=movido)
    with journal.con:
        journal.con.execute(
            "UPDATE papelera SET movido_en='no es una fecha' WHERE id=?",
            (fid2,))
    capsys.readouterr()
    assert journal.papelera_caducada(30, movido + timedelta(days=31)) == []
    assert "ilegible" in capsys.readouterr().err


def test_purgar_caducados_borra_y_pasa_ahorro_a_liberado(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    rec = Recompresion(threading.Lock(), lambda: _OrquestadorFalso())
    journal = rec.journal
    tid = _crear_trabajo(
        journal, raiz / "peli.mkv",
        tamano_original=1000, tamano_nuevo=400)
    movido = (datetime.now(timezone.utc).astimezone()
              - timedelta(days=31)).replace(microsecond=0)
    fid, original, destino = _poner_en_papelera(
        journal, raiz, "peli.mkv", tid, movido_en=movido)
    assert destino.exists()
    antes = journal.resumen_ahorro()
    assert antes["retenido"] == 600
    assert antes["peliculas_retenidas"] == 1

    borrados, _bytes, errores = rec.purgar_caducados()
    assert borrados == 1
    assert errores == []
    assert not destino.exists()
    with journal.con:
        fila = journal.con.execute(
            "SELECT purgado_en FROM papelera WHERE id=?", (fid,)).fetchone()
    assert fila["purgado_en"] is not None
    eventos = journal.eventos(tid)
    assert any(
        e["fase"] == "papelera"
        and "Original borrado de la papelera tras 30 días" in e["texto"]
        for e in eventos)
    despues = journal.resumen_ahorro()
    assert despues["retenido"] == 0
    assert despues["liberado"] == 600
    assert despues["peliculas_retenidas"] == 0
    assert despues["peliculas"] == 1


@pytest.mark.parametrize("dias", [0, -1, "muchos", 2.5, True])
def test_purgar_con_retencion_desactivada_no_borra_nada(
        xdg, tmp_path, capsys, dias):
    xdg.guardar(papelera={"dias_retencion": dias})
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    rec = Recompresion(threading.Lock(), lambda: _OrquestadorFalso())
    journal = rec.journal
    tid = _crear_trabajo(journal, raiz / "peli.mkv")
    movido = (datetime.now(timezone.utc).astimezone()
              - timedelta(days=31)).replace(microsecond=0)
    fid, _, destino = _poner_en_papelera(
        journal, raiz, "peli.mkv", tid, movido_en=movido)
    assert rec.papelera()[0]["caduca_en"] is None

    capsys.readouterr()
    borrados, _bytes, errores = rec.purgar_caducados()
    assert (borrados, _bytes, errores) == (0, 0, [])
    assert destino.exists()
    with journal.con:
        fila = journal.con.execute(
            "SELECT purgado_en FROM papelera WHERE id=?", (fid,)).fetchone()
    assert fila["purgado_en"] is None
    assert "dias_retencion" in capsys.readouterr().err


def test_restore_devuelve_original_y_rechaza_trabajo(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    with _servicio(tmp_path, raiz) as srv:
        journal = BaseJournal()
        tid = _crear_trabajo(journal, raiz / "peli.mkv")
        fid, original, destino = _poner_en_papelera(
            journal, raiz, "peli.mkv", tid)
        assert original.read_bytes() == b"h265"

        estado, cuerpo = _peticion(srv, "POST", f"/trash/{fid}/restore")
        assert estado == 200
        assert cuerpo["estado"] == "rechazado"
        assert cuerpo["mensaje"] == "deshecho: original restaurado"
        assert original.read_bytes().startswith(b"original")
        assert not destino.exists()
        estado, lista = _peticion(srv, "GET", "/trash")
        assert estado == 200
        assert all(e["id"] != fid for e in lista)
        assert any(
            e["fase"] == "papelera" and "Deshecho desde la web" in e["texto"]
            for e in journal.eventos(tid))


def test_restore_dos_veces_inexistente_y_trabajo_no_aprobado(
        xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    with _servicio(tmp_path, raiz) as srv:
        journal = BaseJournal()
        tid = _crear_trabajo(journal, raiz / "peli.mkv")
        fid, _, _ = _poner_en_papelera(journal, raiz, "peli.mkv", tid)

        estado, _ = _peticion(srv, "POST", f"/trash/{fid}/restore")
        assert estado == 200
        estado, _ = _peticion(srv, "POST", f"/trash/{fid}/restore")
        assert estado == 404
        estado, _ = _peticion(srv, "POST", "/trash/abc/restore")
        assert estado == 404

        tid2 = _crear_trabajo(
            journal, raiz / "otra.mkv", estado="sustituyendo")
        fid2, _, destino2 = _poner_en_papelera(
            journal, raiz, "otra.mkv", tid2)
        estado, cuerpo = _peticion(srv, "POST", f"/trash/{fid2}/restore")
        assert estado == 409
        assert cuerpo["estado"] == "sustituyendo"
        assert destino2.exists()


def test_get_trash_trae_caduca_en_30_dias(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    with _servicio(tmp_path, raiz) as srv:
        journal = BaseJournal()
        tid = _crear_trabajo(
            journal, raiz / "peli.mkv",
            tamano_original=1000, tamano_nuevo=400)
        movido = datetime.now(timezone.utc).astimezone().replace(microsecond=0)
        fid, _, _ = _poner_en_papelera(
            journal, raiz, "peli.mkv", tid, movido_en=movido)
        estado, lista = _peticion(srv, "GET", "/trash")
        assert estado == 200
        assert len(lista) == 1
        entrada = lista[0]
        assert entrada["id"] == fid
        assert entrada["trabajo_id"] == tid
        assert entrada["titulo"] == "Peli"
        assert entrada["tamano"] == 1000
        assert entrada["tamano_nuevo"] == 400
        assert entrada["movido_en"] == movido.isoformat()
        caduca = datetime.fromisoformat(entrada["caduca_en"])
        assert caduca - datetime.fromisoformat(entrada["movido_en"]) \
            == timedelta(days=30)
        assert caduca.tzinfo is not None


def test_status_trae_trash(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    with _servicio(tmp_path, raiz) as srv:
        journal = BaseJournal()
        tid1 = _crear_trabajo(journal, raiz / "peli.mkv")
        _poner_en_papelera(journal, raiz, "peli.mkv", tid1, tamano=1000)
        tid2 = _crear_trabajo(journal, raiz / "otra.mkv")
        _poner_en_papelera(journal, raiz, "otra.mkv", tid2, tamano=500)
        estado, datos = _peticion(srv, "GET", "/status")
        assert estado == 200
        assert datos["trash"] == {
            "entries": 2, "bytes": 1500, "retention_days": 30}


def test_parar_termina_hilo_papelera_con_intervalo_largo(xdg, tmp_path):
    xdg.guardar(papelera={"intervalo_purga_s": 3600})
    rec = Recompresion(threading.Lock(), lambda: _OrquestadorFalso())
    rec.arrancar()
    limite = time.monotonic() + 2.0
    while time.monotonic() < limite:
        if any(t.name == "papelera" and t.is_alive()
               for t in threading.enumerate()):
            break
        time.sleep(0.01)
    assert any(t.name == "papelera" and t.is_alive()
               for t in threading.enumerate())
    inicio = time.monotonic()
    rec.parar()
    assert time.monotonic() - inicio < 2.0
    assert not any(t.name == "papelera" and t.is_alive()
                   for t in threading.enumerate())


def test_purgar_no_borra_si_el_h265_ya_no_esta(xdg, tmp_path, capsys):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    BaseCatalogo().anadir_raiz(str(raiz))
    rec = Recompresion(threading.Lock(), lambda: _OrquestadorFalso())
    journal = rec.journal
    tid = _crear_trabajo(journal, raiz / "peli.mkv")
    movido = (datetime.now(timezone.utc).astimezone()
              - timedelta(days=31)).replace(microsecond=0)
    fid, original, destino = _poner_en_papelera(
        journal, raiz, "peli.mkv", tid, movido_en=movido)
    original.unlink()

    borrados, _bytes, _errores = rec.purgar_caducados()

    assert borrados == 0
    assert destino.exists()
    assert "única copia" in capsys.readouterr().err
    with journal.con:
        fila = journal.con.execute(
            "SELECT purgado_en FROM papelera WHERE id=?", (fid,)).fetchone()
    assert fila["purgado_en"] is None
