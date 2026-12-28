# -*- coding: utf-8 -*-
"""Pruebas con la estación GPU real y un ffmpeg falso."""
from __future__ import annotations

import http.client
import io
import json
import os
import signal
import threading
import time

import pytest

from nucleo import config as config_mod
from nucleo import estacion_cliente, ffmpeg, motor
from nucleo.bd import BaseJournal
from nucleo.cola import Orquestador
from nucleo.sonda import ResultadoSonda
from servicio.http import crear_servidor
from servicio.recompresion import Recompresion
from servicio.sondas import Sondas


def test_criterio_13_elegir_con_estacion(arrancar_estacion, tmp_path,
                                          monkeypatch):
    monkeypatch.setenv("XDG_DATA_HOME", str(tmp_path / "xdg"))
    monkeypatch.delenv("COMPRESION_ESTACION", raising=False)
    monkeypatch.delenv("COMPRESION_ESTACION_TOKEN", raising=False)
    config_mod.recargar()
    assert motor.elegir() == "cpu"

    est = arrancar_estacion(nvenc=True)
    assert motor.elegir() == "gpu"

    malo = tmp_path / "token_malo.txt"
    malo.write_text("otro-token", encoding="utf-8")
    monkeypatch.setenv("COMPRESION_ESTACION_TOKEN", str(malo))
    assert motor.elegir() == "cpu"
    monkeypatch.setenv("COMPRESION_ESTACION_TOKEN", str(est.token_path))
    assert motor.elegir() == "gpu"

    estado, _ = est.local("POST", "/local/perfil", {"perfil": "pausa"})
    assert estado == 204
    assert motor.elegir() == "cpu"
    estado, _ = est.local("POST", "/local/perfil", {"perfil": ""})
    assert estado == 204
    assert motor.elegir() == "gpu"

    inicio = time.monotonic()
    est.detener_estacion()
    assert motor.elegir() == "cpu"
    assert time.monotonic() - inicio < 4.0

    arrancar_estacion(nvenc=False)
    assert motor.elegir() == "cpu"


def test_criterio_14_proceso_remoto_progreso_tope_y_cancelar(estacion,
                                                             tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    salida = tmp_path / "salida.mkv"
    fracciones: list[float] = []
    fps_vistos: list[float] = []

    def progreso(fraccion: float, fps: float) -> None:
        fracciones.append(fraccion)
        fps_vistos.append(fps)

    with motor.usar("gpu"):
        ffmpeg._lanzar_con_progreso(
            [str(estacion.ffmpeg_falso), "-i", str(origen), str(salida)],
            duracion=1.0, progreso=progreso, cancelar=None,
            etiqueta="progreso")
    assert len(fracciones) >= 5
    assert fracciones == sorted(fracciones)
    assert fracciones[0] < fracciones[-1]
    assert any(f > 0 for f in fps_vistos)
    assert estacion.esperar_sin_encargos()

    with pytest.raises(ffmpeg.SeHaceMasGrande):
        with motor.usar("gpu"):
            ffmpeg._lanzar_con_progreso(
                [str(estacion.ffmpeg_falso), "-i", str(origen), "-__tope__",
                 str(tmp_path / "tope.mkv")],
                duracion=10.0, progreso=None, cancelar=None,
                etiqueta="tope", tope_bytes=1000)
    assert estacion.esperar_sin_encargos()

    llamadas = [0]

    def cancelar() -> bool:
        llamadas[0] += 1
        return llamadas[0] >= 2

    with pytest.raises(ffmpeg.CancelarCodificacion):
        with motor.usar("gpu"):
            ffmpeg._lanzar_con_progreso(
                [str(estacion.ffmpeg_falso), "-i", str(origen), "__lento__",
                 str(tmp_path / "cancelar.mkv")],
                duracion=10.0, progreso=None, cancelar=cancelar,
                etiqueta="cancelar")
    assert estacion.esperar_sin_encargos()


def test_criterio_15_estacion_perdida_a_mitad(arrancar_estacion, tmp_path):
    est = arrancar_estacion(perdida_s=2.0)
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    resultado: dict[str, BaseException] = {}

    def correr() -> None:
        try:
            with motor.usar("gpu"):
                ffmpeg._lanzar_con_progreso(
                    [str(est.ffmpeg_falso), "-i", str(origen),
                     "__perdida__", str(tmp_path / "perdida.mkv")],
                    duracion=10.0, progreso=None, cancelar=None,
                    etiqueta="perdida")
        except BaseException as e:  # noqa: BLE001
            resultado["error"] = e

    hilo = threading.Thread(target=correr, daemon=True)
    hilo.start()
    limite = time.monotonic() + 5.0
    while time.monotonic() < limite:
        if est.pids.exists() and est.pids.read_text(encoding="utf-8").strip():
            break
        time.sleep(0.02)
    assert est.pids.exists() and est.pids.read_text(encoding="utf-8").strip()

    inicio = time.monotonic()
    est.detener_estacion()
    hilo.join(timeout=6.0)
    transcurrido = time.monotonic() - inicio
    assert not hilo.is_alive()
    assert isinstance(resultado.get("error"), ffmpeg.EstacionPerdida), \
        f"resultado: {resultado}"
    assert transcurrido < 6.0


def test_criterio_16_codificar_video_gpu_y_cpu(estacion, tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    destino_cpu = tmp_path / "cpu.mkv"
    with motor.usar("cpu"):
        ffmpeg.codificar_video(str(origen), str(destino_cpu), 23, "medium")
    assert destino_cpu.exists()
    linea_cpu = estacion.registro.read_text(
        encoding="utf-8").splitlines()[-1]
    args_cpu = json.loads(linea_cpu)
    esperado_cpu = [
        "-nostdin", "-hide_banner", "-loglevel", "error",
        "-progress", "pipe:1", "-nostats",
        "-y", "-i", str(origen),
        "-map", "0:v:0", "-an", "-sn",
        "-c:v", "libx265", "-crf", "23", "-preset", "medium",
        "-pix_fmt", "yuv420p10le", "-x265-params", "log-level=error",
        str(destino_cpu),
    ]
    assert args_cpu == esperado_cpu

    destino_gpu = tmp_path / "gpu.mkv"
    with motor.usar("gpu"):
        ffmpeg.codificar_video(str(origen), str(destino_gpu), 23, "medium")
    assert destino_gpu.exists()
    lineas = estacion.registro.read_text(encoding="utf-8").splitlines()
    args_gpu = json.loads(lineas[-1])
    nvenc = config_mod.config().codificacion["nvenc"]
    assert "-c:v" in args_gpu
    assert args_gpu[args_gpu.index("-c:v") + 1] == "hevc_nvenc"
    assert args_gpu[args_gpu.index("-cq") + 1] == "23"
    pos = args_gpu.index("-c:v")
    for parametro in nvenc["parametros"]:
        assert parametro in args_gpu[pos:]
    assert "-pix_fmt" in args_gpu
    assert args_gpu[args_gpu.index("-pix_fmt") + 1] == nvenc["pix_fmt"]
    assert "libx265" not in args_gpu
    assert "-x265-params" not in args_gpu


def test_criterio_19_cambia_motor_y_vuelve_a_sondear(estacion, tmp_path,
                                                      monkeypatch):
    journal = BaseJournal()
    origen = tmp_path / "peli.mkv"
    origen.write_bytes(b"x")
    tid = journal.encolar({
        "ruta_local": str(origen), "titulo": "Peli", "tamano": 1,
    })
    journal.actualizar(tid, estado="pendiente", crf=22, vmaf=93.0,
                       ahorro_sondeado=0.3, motor="cpu")
    monkeypatch.setattr(ffmpeg, "subtitulos_que_se_pierden",
                        lambda *a, **k: [])
    monkeypatch.setattr(ffmpeg, "marcas_rotas", lambda *a, **k: "")
    llamadas: list[str] = []

    def sonda_falsa(ruta, progreso=None, cancelar=None,
                    crf_sugerido=None):
        llamadas.append(ruta)
        return ResultadoSonda(False, "no rentable")

    monkeypatch.setattr("nucleo.sonda.sondear", sonda_falsa)
    Orquestador(journal=journal).procesar(journal.trabajo(tid))

    assert llamadas == [str(origen)]
    fila = journal.trabajo(tid)
    assert fila["motor"] == "gpu"
    assert fila["estado"] == "no_rentable"
    assert fila["crf"] is None
    assert fila["vmaf"] is None
    assert fila["ahorro_sondeado"] is None
    eventos = journal.eventos(tid)
    assert any("cambia el motor de cpu a gpu: se vuelve a sondear"
               in (e["texto"] or "") for e in eventos)


def test_criterio_21_status_incluye_station(estacion, tmp_path):
    cpu = threading.Lock()
    recompresion = Recompresion(cpu)
    sondas = Sondas(tmp_path / "sondas", cpu,
                    lambda ruta, progreso, cancelar: ResultadoSonda(True, "ok"))
    servidor = crear_servidor("127.0.0.1", 0, sondas, recompresion,
                              [str(tmp_path)])
    hilo = threading.Thread(target=servidor.serve_forever, daemon=True)
    hilo.start()
    try:
        puerto = servidor.server_address[1]
        conexion = http.client.HTTPConnection("127.0.0.1", puerto, timeout=5)
        conexion.request("GET", "/status")
        respuesta = conexion.getresponse()
        crudo = respuesta.read()
        estado = respuesta.status
        conexion.close()
        assert estado == 200
        datos = json.loads(crudo.decode("utf-8"))
        station = datos["station"]
        assert station["configured"] is True
        assert station["available"] is True
        assert station["url"] == estacion.url
        assert "engine" in datos
    finally:
        servidor.shutdown()
        servidor.server_close()
        hilo.join(timeout=2)
        recompresion.parar()
        sondas.parar()


def test_criterio_23_anunciar_llega_a_la_estacion(estacion, tmp_path,
                                                  monkeypatch):
    journal = BaseJournal()
    for nombre in ("peli.mkv", "otra.mkv"):
        fichero = tmp_path / nombre
        fichero.write_bytes(b"x")
        journal.encolar({
            "ruta_local": str(fichero), "titulo": nombre, "tamano": 1,
        })

    monkeypatch.setattr(Orquestador, "_procesar",
                        lambda self, trabajo, elegido: None)
    tid = journal.todos()[0]["id"]
    Orquestador(journal=journal).procesar(journal.trabajo(tid))

    limite = time.monotonic() + 3.0
    atraso = None
    while time.monotonic() < limite:
        estado, datos = estacion.local("GET", "/local/estado")
        assert estado == 200
        for cliente in datos["panel"]["clientes"]:
            if cliente["nombre"] == "bibliotecario":
                atraso = cliente.get("atraso")
        if atraso is not None:
            break
        time.sleep(0.05)
    assert atraso is not None
    assert atraso["pending"] == 2
    assert atraso["estimate_s"] == 1200
    assert atraso["executor"] == "ffmpeg"
    assert atraso["note"] == "2 películas por comprimir"


def test_criterio_24_kill_vuelve_rapido_sin_respuesta(estacion, tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    proc = motor.estacion().popen(
        ["-i", str(origen), "__lento__", str(tmp_path / "salida.mkv")],
        None, io.StringIO(), etiqueta="kill")
    limite = time.monotonic() + 5.0
    while time.monotonic() < limite:
        if estacion.pids.exists() \
                and estacion.pids.read_text(encoding="utf-8").strip():
            break
        time.sleep(0.02)
    assert estacion.pids.exists() \
        and estacion.pids.read_text(encoding="utf-8").strip()

    os.kill(estacion.proc.pid, signal.SIGSTOP)
    try:
        inicio = time.monotonic()
        proc.kill()
        transcurrido = time.monotonic() - inicio
    finally:
        try:
            os.kill(estacion.proc.pid, signal.SIGCONT)
        except OSError:
            pass
    assert transcurrido < 0.1
    assert proc.returncode == -9


class _ClienteFalso:
    def __init__(self, encargo):
        self.encargo = encargo
        self.borrados: list[str] = []
        self.cancelados: list[str] = []

    def encargar(self, **kw):
        return estacion_cliente.Encargo(id="enc-1")

    def esperar(self, id, *, al_cambiar=None, al_linea=None,
                perdida_s=300, espera=25, **kw):
        if al_cambiar is not None:
            al_cambiar(self.encargo)
        return self.encargo

    def cancelar(self, id):
        self.cancelados.append(id)
        return estacion_cliente.Encargo(id=id, state="canceled")

    def borrar(self, id):
        self.borrados.append(id)


class _ClienteFallaEspera(_ClienteFalso):
    def __init__(self, exc):
        super().__init__(None)
        self.exc = exc
        self.listo = threading.Event()
        self.soltar = threading.Event()

    def esperar(self, id, *, al_cambiar=None, al_linea=None,
                perdida_s=300, espera=25, **kw):
        self.listo.set()
        self.soltar.wait(5.0)
        raise self.exc


def _estacion_falsa(cliente):
    est = motor.Estacion("http://127.0.0.1:9", "token", perdida_s=1.0)
    est.cliente = cliente
    return est


def test_seguir_failed_codigo_3_escribe_stderr_y_borra(estacion, tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    buf = io.StringIO()
    proc = motor.estacion().popen(
        ["-i", str(origen), "__falla3__", str(tmp_path / "salida.mkv")],
        None, buf, etiqueta="falla")
    assert proc.wait(timeout=10) == 3
    assert proc.returncode == 3
    texto = buf.getvalue()
    assert texto.count("fallo de ffmpeg falso") == 1
    assert estacion.esperar_sin_encargos()


def test_seguir_failed_con_codigo_nulo_es_perdida():
    encargo = estacion_cliente.Encargo(
        id="enc-1", state="failed", exit={"code": None},
        result={"stderr": "sin codigo"})
    fake = _ClienteFalso(encargo)
    buf = io.StringIO()
    proc = _estacion_falsa(fake).popen(["-i", "origen"], None, buf)
    assert proc.wait(timeout=2) == -1
    assert proc.perdida
    assert "estación GPU perdida" in buf.getvalue()
    assert motor._pausa_hasta > time.monotonic()
    assert fake.borrados == ["enc-1"]


def test_seguir_exit_code_no_entero_en_done_es_perdida():
    encargo = estacion_cliente.Encargo(
        id="enc-1", state="done", exit={"code": "0"},
        result={"stderr": ""})
    fake = _ClienteFalso(encargo)
    buf = io.StringIO()
    proc = _estacion_falsa(fake).popen(["-i", "origen"], None, buf)
    assert proc.wait(timeout=2) == -1
    assert proc.perdida
    assert "exit.code no entero" in buf.getvalue()
    assert fake.borrados == ["enc-1"]


def test_seguir_canceled_ajeno_es_perdida(estacion, tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    buf = io.StringIO()
    proc = motor.estacion().popen(
        ["-i", str(origen), "__lento__", str(tmp_path / "salida.mkv")],
        None, buf, etiqueta="cancelado")
    limite = time.monotonic() + 5.0
    while time.monotonic() < limite:
        if estacion.pids.exists() \
                and estacion.pids.read_text(encoding="utf-8").strip():
            break
        time.sleep(0.02)
    assert estacion.pids.exists() \
        and estacion.pids.read_text(encoding="utf-8").strip()
    estado, _ = estacion.local(
        "POST", f"/local/encargos/{proc.id}/cancelar")
    assert estado == 204
    assert proc.wait(timeout=10) == -1
    assert proc.perdida
    texto = buf.getvalue()
    assert "estación GPU perdida" in texto
    assert "cancelado desde el panel" in texto
    assert motor._pausa_hasta > time.monotonic()
    assert estacion.esperar_sin_encargos()


def test_seguir_done_borra_encargo(estacion, tmp_path):
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    buf = io.StringIO()
    proc = motor.estacion().popen(
        ["-i", str(origen), str(tmp_path / "salida.mkv")],
        None, buf, etiqueta="hecho")
    assert proc.wait(timeout=10) == 0
    assert estacion.esperar_sin_encargos()


@pytest.mark.parametrize("tipo", ["SinConexion", "ErrorEstacion"])
def test_seguir_tras_kill_propio_no_es_perdida(tipo):
    exc = (estacion_cliente.SinConexion("sin respuesta")
           if tipo == "SinConexion"
           else estacion_cliente.ErrorEstacion(503, "internal", "fallo"))
    fake = _ClienteFallaEspera(exc)
    buf = io.StringIO()
    proc = _estacion_falsa(fake).popen(["-i", "origen"], None, buf)
    assert fake.listo.wait(2.0)
    proc.kill()
    fake.soltar.set()
    proc._hilo.join(timeout=2.0)
    assert not proc._hilo.is_alive()
    assert proc.returncode == -9
    assert buf.getvalue() == ""
    assert motor._pausa_hasta == 0.0


def test_encargo_en_cola_por_pausa_es_perdida_por_plazo(estacion, tmp_path):
    datos = json.loads(estacion.ajustes_path.read_text(encoding="utf-8"))
    datos.setdefault("estacion", {})["max_espera_cola_s"] = 0.5
    estacion.ajustes_path.write_text(
        json.dumps(datos), encoding="utf-8")
    config_mod.recargar()
    origen = tmp_path / "origen.mkv"
    origen.write_bytes(b"x")
    buf = io.StringIO()
    proc = motor.estacion().popen(
        ["-i", str(origen), "__lento__", str(tmp_path / "salida.mkv")],
        None, buf, etiqueta="plazo")
    estado, _ = estacion.local(
        "POST", "/local/perfil", {"perfil": "pausa"})
    assert estado == 204
    assert proc.wait(timeout=8) == -1
    assert proc.perdida
    assert "estación GPU perdida" in buf.getvalue()
    assert motor._pausa_hasta > time.monotonic()
    assert estacion.esperar_sin_encargos()


def test_anunciar_una_vez_por_minuto_visible_en_estado(estacion):
    def atraso_actual():
        estado, datos = estacion.local("GET", "/local/estado")
        assert estado == 200
        for cliente in datos["panel"]["clientes"]:
            if cliente["nombre"] == "bibliotecario":
                return cliente.get("atraso")
        return None

    motor.anunciar(2, 1200.0)
    limite = time.monotonic() + 3.0
    atraso = None
    while time.monotonic() < limite:
        atraso = atraso_actual()
        if atraso is not None:
            break
        time.sleep(0.05)
    assert atraso is not None
    assert atraso["pending"] == 2
    assert atraso["estimate_s"] == 1200
    assert atraso["note"] == "2 películas por comprimir"

    motor.anunciar(7, 999.0)
    time.sleep(0.4)
    atraso = atraso_actual()
    assert atraso is not None
    assert atraso["pending"] == 2
    assert atraso["estimate_s"] == 1200
    assert atraso["note"] == "2 películas por comprimir"


def test_status_no_espera_a_una_estacion_lenta(monkeypatch):
    """El núcleo pide /status con 2 s de plazo: la estación lenta no lo bloquea."""
    liberar = threading.Event()

    class EstacionLenta:
        url = "http://lenta.invalid:8099"

        def resumen(self):
            liberar.wait(10)
            return True, "GPU lenta"

    monkeypatch.setattr(motor, "estacion", lambda: EstacionLenta())
    recompresion = Recompresion(threading.Lock())
    try:
        inicio = time.monotonic()
        primera = recompresion.estado()["station"]
        segunda = recompresion.estado()["station"]
        assert time.monotonic() - inicio < 2.0
        assert primera == segunda == {"configured": True, "available": False,
                                      "gpu": "", "url": ""}
        liberar.set()
        recompresion._station_hilo.join(timeout=2)
        assert recompresion.estado()["station"]["available"] is True
    finally:
        liberar.set()
        recompresion.parar()
