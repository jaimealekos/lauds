# -*- coding: utf-8 -*-
"""Pruebas de los arreglos de la revisión de compresión."""
from __future__ import annotations

import http.client
import json
import threading
import time
from contextlib import contextmanager
from pathlib import Path

import pytest

from nucleo import codificar, config as config_mod, ffmpeg, motor, reemplazo
from nucleo import sonda, subtitulos, verificar
from nucleo.bd import BaseCatalogo, BaseJournal
from nucleo.cola import Orquestador
from nucleo.config import Config
from nucleo.sonda import ResultadoSonda
from servicio.http import crear_servidor, resolver_ruta
from servicio.recompresion import Recompresion
from servicio.sondas import Sondas


@pytest.fixture
def xdg(tmp_path, monkeypatch):
    monkeypatch.setenv("XDG_DATA_HOME", str(tmp_path / "xdg"))
    monkeypatch.delenv("COMPRESION_TRABAJO", raising=False)
    monkeypatch.delenv("COMPRESION_ESTACION", raising=False)
    monkeypatch.delenv("COMPRESION_ESTACION_TOKEN", raising=False)
    config_mod.recargar()
    yield config_mod.config()


def _peticion(puerto: int, metodo: str, ruta: str,
              cuerpo=None) -> tuple[int, object]:
    conexion = http.client.HTTPConnection("127.0.0.1", puerto, timeout=5)
    datos = None if cuerpo is None else json.dumps(cuerpo).encode("utf-8")
    cabeceras = {"Content-Type": "application/json"} if datos is not None else {}
    conexion.request(metodo, ruta, body=datos, headers=cabeceras)
    respuesta = conexion.getresponse()
    crudo = respuesta.read()
    estado = respuesta.status
    conexion.close()
    return estado, (json.loads(crudo.decode("utf-8")) if crudo else None)


@contextmanager
def _servidor(tmp_path: Path, raiz: Path):
    cpu = threading.Lock()
    recompresion = Recompresion(cpu)
    sondas = Sondas(tmp_path / "sondas", cpu,
                    lambda ruta, progreso, cancelar: ResultadoSonda(True, "ok"))
    servidor = crear_servidor("127.0.0.1", 0, sondas, recompresion,
                              [str(raiz)])
    hilo = threading.Thread(target=servidor.serve_forever, daemon=True)
    hilo.start()
    try:
        yield servidor.server_address[1], recompresion
    finally:
        servidor.shutdown()
        servidor.server_close()
        hilo.join(timeout=2)
        recompresion.parar()
        sondas.parar()


def _resultado_sin_subtitulos():
    return subtitulos.EstadoSubtitulo(None, "ninguno", None, "ninguno", "sin")


def _preparar_procesado(monkeypatch, motor_elegido: str = "cpu",
                        llama_sonda: list[str] | None = None):
    monkeypatch.setattr(ffmpeg, "subtitulos_que_se_pierden",
                        lambda *a, **k: [])
    monkeypatch.setattr(motor, "elegir", lambda: motor_elegido)
    monkeypatch.setattr(
        verificar, "verificar",
        lambda original, nuevo: verificar.Veredicto(
            True, tamano_original=100, tamano_nuevo=50))
    monkeypatch.setattr(verificar, "decodifica", lambda ruta: (True, "ok"))
    monkeypatch.setattr(
        sonda, "medir_calidad_real",
        lambda *a, **k: sonda.MedidaCalidad(None, 0, 5))
    monkeypatch.setattr(subtitulos, "preparar",
                        lambda *a, **k: _resultado_sin_subtitulos())

    def sonda_falsa(*a, **k):
        if llama_sonda is not None:
            llama_sonda.append("sonda")
        return ResultadoSonda(False, "no")

    monkeypatch.setattr(sonda, "sondear", sonda_falsa)


def _job_en_revision(journal: BaseJournal, tmp_path: Path,
                     estado: str = "revision", crf: int | None = 22,
                     motor_guardado: str | None = "cpu"):
    raiz = tmp_path / "raiz"
    raiz.mkdir(exist_ok=True)
    origen = raiz / "Peli.mkv"
    origen.write_bytes(b"original")
    nuevo = tmp_path / "trabajo" / "Peli.mkv"
    nuevo.parent.mkdir(exist_ok=True)
    nuevo.write_bytes(b"nuevo")
    tid = journal.encolar({
        "ruta_local": str(origen), "titulo": "Peli", "tamano": 8})
    journal.actualizar(
        tid, estado=estado, crf=crf, motor=motor_guardado,
        fichero_nuevo=str(nuevo), tamano_nuevo=5,
        tamano_original=8, tamano_origen_codificado=8,
        mtime_origen_codificado=origen.stat().st_mtime)
    return tid, origen, nuevo


# COMP-2 -----------------------------------------------------------------
def test_sustituir_rechaza_original_cambiado(xdg, tmp_path):
    journal = BaseJournal()
    tid, origen, nuevo = _job_en_revision(journal, tmp_path)
    origen.write_bytes(b"otra version distinta")
    r = reemplazo.sustituir(tid, "Peli", str(origen), str(nuevo), None,
                            journal)
    assert r.ok is False
    assert r.recuperable is False
    assert "el original ha cambiado" in r.mensaje
    assert origen.read_bytes() == b"otra version distinta"
    # El codificado del original viejo se descarta: al reencolar se recodifica.
    assert not nuevo.exists()
    assert journal.trabajo(tid)["fichero_nuevo"] is None


# COMP-3 -----------------------------------------------------------------
def test_verificar_suspende_si_se_pierden_adjuntos(xdg, tmp_path,
                                                   monkeypatch):
    original = ffmpeg.Analisis(
        ruta="a.mkv", duracion=10.0, tamano=1000, contenedor="matroska",
        ancho=640, alto=360, codec_video="h264",
        pistas=[ffmpeg.Pista(0, "video", "h264"),
                ffmpeg.Pista(1, "attachment", "ttf")])
    nuevo = ffmpeg.Analisis(
        ruta="b.mkv", duracion=10.0, tamano=500, contenedor="matroska",
        ancho=640, alto=360, codec_video="hevc",
        pistas=[ffmpeg.Pista(0, "video", "hevc")])
    monkeypatch.setattr(ffmpeg, "analizar",
                        lambda ruta: original if ruta == "a.mkv" else nuevo)
    v = verificar.verificar("a.mkv", "b.mkv")
    assert not v.pasa
    assert any(c.nombre == "adjuntos incrustados" and not c.pasa
               for c in v.comprobaciones)


def test_codificar_video_mkv_copia_adjuntos(xdg, tmp_path, monkeypatch):
    capturado: list[list[str]] = []

    def lanzar(cmd, *args, **kwargs):
        capturado.append(list(cmd))
        Path(cmd[-1]).write_bytes(b"x")
        return ""

    monkeypatch.setattr(ffmpeg, "_plan_subtitulos", lambda origen, familia: [])
    monkeypatch.setattr(ffmpeg, "_lanzar_con_progreso", lanzar)
    destino = tmp_path / "salida.mkv"
    ffmpeg.codificar_video("origen.mkv", str(destino), 22, "medium",
                           solo_video=False)
    cmd = capturado[0]
    pos = cmd.index("0:t?")
    assert cmd[pos - 1] == "-map"
    assert cmd[pos + 1:pos + 3] == ["-c:t", "copy"]


def test_remuxar_normalizando_copia_adjuntos(xdg, tmp_path, monkeypatch):
    capturado: list[list[str]] = []

    def lanzar(cmd, *args, **kwargs):
        capturado.append(list(cmd))
        Path(cmd[-1]).write_bytes(b"x")
        return ""

    monkeypatch.setattr(ffmpeg, "_plan_subtitulos", lambda origen, familia: [])
    monkeypatch.setattr(ffmpeg, "_lanzar_con_progreso", lanzar)
    destino = tmp_path / "derecho.mkv"
    ffmpeg.remuxar_normalizando("origen.mkv", str(destino))
    cmd = capturado[0]
    pos = cmd.index("0:t?")
    assert cmd[pos - 1] == "-map"
    assert cmd[pos + 1:pos + 3] == ["-c:t", "copy"]


# COMP-4 -----------------------------------------------------------------
def test_recuperar_sustitucion_con_parte_completo(xdg, tmp_path):
    journal = BaseJournal()
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    origen = raiz / "Peli.mkv"
    part = raiz / "Peli.h265-nuevo.part"
    part.write_bytes(b"nuevo-entero")
    papelera = tmp_path / "papelera" / "Peli.mkv"
    papelera.parent.mkdir()
    papelera.write_bytes(b"original")
    tid = journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                           "tamano": 8})
    journal.actualizar(tid, estado="revision", titulo="Peli",
                       tamano_nuevo=len(b"nuevo-entero"),
                       fichero_nuevo=str(tmp_path / "cod.mkv"))
    journal.anotar_papelera(tid, "Peli", str(origen), str(papelera),
                            str(papelera), 8,
                            tamano_nuevo=len(b"nuevo-entero"),
                            origen_local=str(origen))
    reemplazo.recuperar_sustituciones(journal)
    assert origen.read_bytes() == b"nuevo-entero"
    assert journal.trabajo(tid)["estado"] == "aprobado"
    assert not part.exists()


def test_recuperar_sustitucion_sin_parte_devuelve_original(xdg, tmp_path):
    journal = BaseJournal()
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    origen = raiz / "Peli.mkv"
    papelera = tmp_path / "papelera" / "Peli.mkv"
    papelera.parent.mkdir()
    papelera.write_bytes(b"original")
    tid = journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                           "tamano": 8})
    journal.actualizar(tid, estado="sustituyendo", tamano_nuevo=5)
    journal.anotar_papelera(tid, "Peli", str(origen), str(papelera),
                            str(papelera), 8, tamano_nuevo=5,
                            origen_local=str(origen))
    reemplazo.recuperar_sustituciones(journal)
    assert origen.read_bytes() == b"original"
    assert journal.trabajo(tid)["estado"] == "revision"
    assert journal.papelera_viva() == []


def test_recuperar_borra_partes_huerfanos(xdg, tmp_path):
    journal = BaseJournal()
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    origen = raiz / "Peli.mkv"
    origen.write_bytes(b"x")
    part = raiz / "Peli.h265-nuevo.part"
    part.write_bytes(b"resto")
    tid = journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                           "tamano": 1})
    journal.actualizar(tid, estado="rechazado")
    reemplazo.recuperar_sustituciones(journal)
    assert not part.exists()


# COMP-5 -----------------------------------------------------------------
def test_recompresion_sobrevive_a_excepcion_de_procesar(xdg, tmp_path):
    journal = BaseJournal()
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")
    tid = journal.encolar({"ruta_local": str(fichero), "titulo": "Peli",
                           "tamano": 1})

    class Falso:
        def __init__(self):
            self.journal = journal

        def completar_obras(self):
            return 0

        def procesar(self, trabajo):
            raise RuntimeError("boom")

        def parar(self):
            pass

        def abortar(self):
            pass

        def reanudar(self):
            pass

    recompresion = Recompresion(threading.Lock(), Falso)
    recompresion.arrancar()
    try:
        limite = time.monotonic() + 2.0
        while time.monotonic() < limite:
            if journal.trabajo(tid)["estado"] == "error":
                break
            time.sleep(0.01)
        assert journal.trabajo(tid)["estado"] == "error"
        assert recompresion.estado()["worker_alive"] is True
    finally:
        recompresion.parar()


def test_sondas_sobrevive_a_excepcion_fuera_del_sondear(tmp_path, monkeypatch):
    def explota():
        raise RuntimeError("motor roto")

    monkeypatch.setattr(motor, "elegir", explota)
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")
    sondas = Sondas(tmp_path / "sondas", threading.Lock(),
                    lambda r, p, c: ResultadoSonda(True, "ok"))
    rec = sondas.crear(str(fichero))
    sondas.arrancar()
    try:
        limite = time.monotonic() + 2.0
        while time.monotonic() < limite:
            actual = sondas.obtener(rec["id"])
            if actual and actual["state"] == "error":
                break
            time.sleep(0.01)
        actual = sondas.obtener(rec["id"])
        assert actual["state"] == "error"
        assert "RuntimeError: motor roto" in actual["error"]
        assert sondas._hilo.is_alive()
    finally:
        sondas.parar()


# COMP-6 -----------------------------------------------------------------
def test_aprobar_pasa_por_sustituyendo_y_bloquea_rechazar_y_quitar(
        xdg, tmp_path):
    journal = BaseJournal()
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")
    tid = journal.encolar({"ruta_local": str(fichero), "titulo": "Peli",
                           "tamano": 1})
    journal.actualizar(tid, estado="revision")
    empezo = threading.Event()
    soltar = threading.Event()

    class Falso:
        def __init__(self):
            self.journal = journal

        def completar_obras(self):
            return 0

        def procesar(self, trabajo):
            pass

        def aprobar(self, trabajo_id, progreso=None):
            empezo.set()
            soltar.wait(3)
            self.journal.actualizar(trabajo_id, estado="aprobado")

        def rechazar(self, trabajo_id, motivo=""):
            raise AssertionError("no debería rechazar en sustituyendo")

        def parar(self):
            pass

        def abortar(self):
            pass

        def reanudar(self):
            pass

    recompresion = Recompresion(threading.Lock(), Falso)
    try:
        estado, cuerpo = recompresion.aprobar(tid)
        assert estado == 202
        assert cuerpo["estado"] == "sustituyendo"
        assert empezo.wait(2)
        assert recompresion.rechazar(tid, "x")[0] == 409
        estado_q, cuerpo_q = recompresion.quitar(tid)
        assert estado_q == 409 and cuerpo_q["estado"] == "sustituyendo"
        assert journal.trabajo(tid)["estado"] == "sustituyendo"
        quitados, _ficheros, vetados = journal.quitar([tid])
        assert quitados == 0 and vetados
    finally:
        soltar.set()
        recompresion.parar()


# COMP-7 -----------------------------------------------------------------
def test_gpu_no_cuenta_sin_avance_antes_de_la_primera_linea(
        xdg, tmp_path, monkeypatch):
    capturado = threading.Event()
    visto: dict = {}
    resultado: dict = {}

    class Flujo:
        def __iter__(self):
            capturado.wait(2)
            yield "out_time_ms=1000000\n"
            yield "progress=continue\n"

        def close(self):
            pass

    class Proceso:
        returncode = None

        def __init__(self):
            self.stdout = Flujo()

        def poll(self):
            return self.returncode

        def wait(self, timeout=None):
            self.returncode = 0
            return 0

        def kill(self):
            self.returncode = -9

    class EstacionFalsa:
        def popen(self, *args, **kwargs):
            return Proceso()

    def vigilante_falso(proc, estado, sin_avance, total):
        visto["ultimo"] = estado["ultimo"]
        capturado.set()

    monkeypatch.setattr(ffmpeg, "_vigilante", vigilante_falso)
    monkeypatch.setattr(motor, "estacion", lambda: EstacionFalsa())

    def correr():
        try:
            with motor.usar("gpu"):
                ffmpeg._lanzar_con_progreso(
                    ["ffmpeg", "-i", "origen.mkv", str(tmp_path / "o.mkv")],
                    duracion=10.0, progreso=None, cancelar=None,
                    etiqueta="prueba")
        except BaseException as e:  # noqa: BLE001
            resultado["error"] = e

    hilo = threading.Thread(target=correr)
    hilo.start()
    try:
        hilo.join(timeout=3)
        assert not hilo.is_alive()
        assert "error" not in resultado
        assert visto["ultimo"] == float("inf")
    finally:
        capturado.set()
        hilo.join(timeout=2)


# COMP-8 -----------------------------------------------------------------
def test_recompresion_cede_el_turno_a_sondas_pendientes(xdg, tmp_path):
    journal = BaseJournal()
    primero = tmp_path / "uno.mkv"
    segundo = tmp_path / "dos.mkv"
    for f in (primero, segundo):
        f.write_bytes(b"x")
    tid1 = journal.encolar({"ruta_local": str(primero), "titulo": "Uno",
                            "tamano": 1})
    tid2 = journal.encolar({"ruta_local": str(segundo), "titulo": "Dos",
                            "tamano": 1})
    hecho_uno = threading.Event()
    procesados: list[int] = []
    sondas_falsas = None

    class Falso:
        def __init__(self):
            self.journal = journal

        def completar_obras(self):
            return 0

        def procesar(self, trabajo):
            tid = int(trabajo["id"])
            procesados.append(tid)
            if tid == tid1:
                hecho_uno.set()
                if sondas_falsas is not None:
                    sondas_falsas.pendientes = True
            self.journal.actualizar(tid, estado="rechazado")

        def parar(self):
            pass

        def abortar(self):
            pass

        def reanudar(self):
            pass

    class SondasFalsas:
        def __init__(self):
            self.pendientes = False

        def hay_pendientes(self):
            return self.pendientes

    sondas_falsas = SondasFalsas()
    recompresion = Recompresion(threading.Lock(), Falso, sondas=sondas_falsas)
    recompresion.arrancar()
    try:
        assert hecho_uno.wait(2)
        time.sleep(0.1)
        assert procesados == [tid1]
        sondas_falsas.pendientes = False
        limite = time.monotonic() + 2.0
        while time.monotonic() < limite and tid2 not in procesados:
            time.sleep(0.02)
        assert tid2 in procesados
    finally:
        sondas_falsas.pendientes = False
        recompresion.parar()


# COMP-9 -----------------------------------------------------------------
def test_retry_http_conserva_codificado(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    origen = raiz / "Peli.mkv"
    origen.write_bytes(b"x")
    codificado = tmp_path / "codificado.mkv"
    codificado.write_bytes(b"nuevo")
    journal = BaseJournal()
    tid = journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                           "tamano": 1})
    journal.actualizar(tid, estado="error", crf=22,
                       fichero_nuevo=str(codificado), tamano_nuevo=5)
    with _servidor(tmp_path, raiz) as (puerto, _recompresion):
        estado, cuerpo = _peticion(puerto, "POST", f"/jobs/{tid}/retry")
        assert estado == 202
        assert cuerpo["estado"] == "pendiente"
        assert cuerpo["crf"] == 22
        assert cuerpo["fichero_nuevo"] == str(codificado)
        assert _peticion(puerto, "POST", "/jobs/999999/retry")[0] == 404


def test_encolar_error_con_codificado_conserva_crff(xdg, tmp_path):
    journal = BaseJournal()
    origen = tmp_path / "peli.mkv"
    origen.write_bytes(b"x")
    codificado = tmp_path / "cod.mkv"
    codificado.write_bytes(b"nuevo")
    tid = journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                           "tamano": 1})
    journal.actualizar(tid, estado="error", crf=22,
                       fichero_nuevo=str(codificado), tamano_nuevo=5)
    assert journal.encolar({"ruta_local": str(origen), "titulo": "Peli",
                            "tamano": 1}) == tid
    fila = journal.trabajo(tid)
    assert fila["estado"] == "pendiente"
    assert fila["crf"] == 22
    assert fila["fichero_nuevo"] == str(codificado)


def test_fallo_de_subtitulos_no_tira_el_codificado(xdg, tmp_path,
                                                   monkeypatch):
    journal = BaseJournal()
    tid, origen, nuevo = _job_en_revision(journal, tmp_path,
                                         estado="subtitulos")
    _preparar_procesado(monkeypatch)

    def falla(*a, **k):
        raise TimeoutError("se agoto la espera")

    monkeypatch.setattr(subtitulos, "preparar", falla)
    monkeypatch.setattr(codificar, "carpeta_trabajo",
                        lambda tid_, titulo: tmp_path)
    Orquestador(journal=journal).procesar(journal.trabajo(tid))
    fila = journal.trabajo(tid)
    assert fila["estado"] == "revision"
    assert fila["estado_sub"] == "ninguno"
    assert any("No se han podido preparar subtítulos"
               in (e["texto"] or "") for e in journal.eventos(tid))


# COMP-10 ----------------------------------------------------------------
def test_cambio_de_motor_no_borra_crff_de_codificado_existente(
        xdg, tmp_path, monkeypatch):
    journal = BaseJournal()
    tid, origen, nuevo = _job_en_revision(
        journal, tmp_path, estado="verificando", crf=22,
        motor_guardado="cpu")
    llamadas: list[str] = []
    _preparar_procesado(monkeypatch, motor_elegido="gpu",
                        llama_sonda=llamadas)
    motor_visto: list[str] = []

    def verifica(original, nuevo_):
        motor_visto.append(motor.actual())
        return verificar.Veredicto(True, tamano_original=100, tamano_nuevo=50)

    monkeypatch.setattr(verificar, "verificar", verifica)
    Orquestador(journal=journal).procesar(journal.trabajo(tid))
    fila = journal.trabajo(tid)
    assert fila["estado"] == "revision"
    assert fila["crf"] == 22
    assert fila["motor"] == "cpu"
    assert llamadas == []
    assert motor_visto == ["cpu"]
    assert not any("cambia el motor" in (e["texto"] or "")
                   for e in journal.eventos(tid))


# COMP-11 ----------------------------------------------------------------
def test_limpiar_restos_del_area_de_trabajo(tmp_path):
    from servicio.__main__ import _limpiar_restos

    (tmp_path / "sonda_abc").mkdir()
    (tmp_path / "sonda_abc" / "x").write_bytes(b"x")
    (tmp_path / "tmp123").mkdir()
    (tmp_path / "tmp123" / "y").write_bytes(b"y")
    (tmp_path / "tmpresto.err").write_bytes(b"e")
    (tmp_path / "00001_peli").mkdir()
    (tmp_path / "nota.txt").write_bytes(b"n")
    _limpiar_restos(tmp_path)
    assert not (tmp_path / "sonda_abc").exists()
    assert not (tmp_path / "tmp123").exists()
    assert not (tmp_path / "tmpresto.err").exists()
    assert (tmp_path / "00001_peli").exists()
    assert (tmp_path / "nota.txt").exists()


# COMP-12 ----------------------------------------------------------------
def test_journal_serializa_transacciones_entre_hilos(xdg, tmp_path):
    journal = BaseJournal()
    fichero = tmp_path / "peli.mkv"
    fichero.write_bytes(b"x")
    tid = journal.encolar({"ruta_local": str(fichero), "titulo": "Peli",
                           "tamano": 1})
    dentro = threading.Event()
    soltar = threading.Event()
    hecho = threading.Event()

    def transaccion():
        try:
            with journal.con:
                journal.con.execute(
                    "UPDATE trabajos SET mensaje='a' WHERE id=?", (tid,))
                dentro.set()
                soltar.wait(2)
                raise RuntimeError("rollback")
        except RuntimeError:
            pass

    def actualiza():
        dentro.wait(2)
        journal.actualizar(tid, estado="aprobado")
        hecho.set()

    hilo_a = threading.Thread(target=transaccion)
    hilo_b = threading.Thread(target=actualiza)
    hilo_a.start()
    assert dentro.wait(2)
    hilo_b.start()
    time.sleep(0.1)
    assert not hecho.is_set()
    soltar.set()
    hilo_a.join(timeout=2)
    hilo_b.join(timeout=2)
    assert hecho.is_set()
    assert journal.trabajo(tid)["estado"] == "aprobado"


# COMP-14 ----------------------------------------------------------------
def test_sidecar_no_toma_subtitulo_de_otro_idioma(tmp_path):
    video = tmp_path / "Peli.mkv"
    video.write_bytes(b"x")
    (tmp_path / "Peli.en.srt").write_text("1\n00:00:01,000 --> 00:00:02,000\nhola\n" * 3,
                                           encoding="utf-8")
    assert subtitulos.sidecar_existente(str(video)) is None
    es = tmp_path / "Peli.es.srt"
    es.write_text("1\n00:00:01,000 --> 00:00:02,000\nhola\n" * 3,
                  encoding="utf-8")
    assert subtitulos.sidecar_existente(str(video)) == str(es)


# COMP-15 ----------------------------------------------------------------
def test_resolver_ruta_rechaza_carpetas_reservadas(xdg, tmp_path):
    raiz = tmp_path / "raiz"
    normal = raiz / "Peli.mkv"
    normal.parent.mkdir()
    normal.write_bytes(b"x")
    oculto = raiz / ".bibliotecario" / "x.mkv"
    oculto.parent.mkdir()
    oculto.write_bytes(b"x")
    papelera = raiz / "_papelera_kompressor" / "viejo.mkv"
    papelera.parent.mkdir()
    papelera.write_bytes(b"x")
    ruta, motivo = resolver_ruta(str(normal), [str(raiz)])
    assert ruta == str(normal.resolve()) and motivo == ""
    for r in (oculto, papelera):
        ruta, motivo = resolver_ruta(str(r), [str(raiz)])
        assert ruta is None and "reservada" in motivo


# COMP-16 ----------------------------------------------------------------
def test_ajustes_corruptos_avisan_por_stderr(tmp_path, capsys,
                                             monkeypatch):
    xdg = tmp_path / "xdg"
    carpeta = xdg / "kompressor"
    carpeta.mkdir(parents=True)
    (carpeta / "ajustes.json").write_text("{roto", encoding="utf-8")
    cfg = Config(carpeta_usuario=carpeta)
    assert any("no es JSON válido" in a for a in cfg.avisos)
    err = capsys.readouterr().err
    assert "no es JSON válido" in err
    assert str(carpeta / "ajustes.json") in err


def test_arranque_sale_si_faltan_binarios(tmp_path, monkeypatch, capsys):
    from servicio import __main__ as main_mod

    monkeypatch.setenv("COMPRESION_RAICES", str(tmp_path))
    monkeypatch.setenv("COMPRESION_SONDAS", str(tmp_path / "sondas"))
    monkeypatch.setenv("COMPRESION_ESCUCHAR", "127.0.0.1:0")

    class Cfg:
        faltan_binarios = ["ffmpeg"]
        fichero_ajustes = Path(str(tmp_path / "ajustes.json"))

    monkeypatch.setattr(main_mod, "config", lambda: Cfg())
    assert main_mod.main() == 1
    err = capsys.readouterr().err
    assert "ffmpeg" in err
    assert str(Cfg.fichero_ajustes) in err


# COMP-19 ----------------------------------------------------------------
def test_borrar_avisa_si_no_puede_limpiar(tmp_path, capsys):
    carpeta = tmp_path / "carpeta"
    carpeta.mkdir()
    reemplazo._borrar(carpeta)
    err = capsys.readouterr().err
    assert "no pude borrar" in err
    assert str(carpeta) in err
