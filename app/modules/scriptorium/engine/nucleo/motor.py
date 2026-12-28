# -*- coding: utf-8 -*-
"""Motor de codificación: CPU del NAS (libx265) o GPU de la estación (hevc_nvenc).

La estación es otro proyecto y habla el protocolo v1; este módulo es
un cliente más con la copia local de estacion_cliente.py. Si no está
configurada o no responde, se sigue en la CPU del NAS como siempre.
"""
from __future__ import annotations

import io
import json
import os
import subprocess
import sys
import threading
import time
import uuid
from collections import deque
from contextlib import contextmanager
from typing import Iterator

from . import estacion_cliente
from .config import config
from .ffmpeg import EstacionPerdida


_local = threading.local()
_PAUSA_DEFECTO_S = 30.0
_MAX_ESPERA_COLA_DEFECTO_S = 300.0
_PAUSA_ANUNCIO_S = 60.0
_AVISO_ANUNCIO_S = 3600.0
_pausa_hasta = 0.0
_anuncio_lock = threading.Lock()
_ultimo_anuncio = -1e9
_ultimo_aviso_anuncio = -1e9


def marcar_perdida() -> None:
    """Da la estación por no disponible durante `estacion.pausa_perdida_s`.

    Sin esto, un trabajo devuelto a pendiente tras perder la estación se
    reintentaría al instante en bucle caliente: durante la pausa `elegir()`
    da la CPU.
    """
    global _pausa_hasta
    cfg_est = config().get("estacion") or {}
    pausa = float(cfg_est.get("pausa_perdida_s", _PAUSA_DEFECTO_S))
    _pausa_hasta = time.monotonic() + pausa


@contextmanager
def usar(motor: str) -> Iterator[None]:
    """Fija el motor del hilo actual dentro del bloque."""
    anterior = getattr(_local, "motor", "cpu")
    _local.motor = motor
    try:
        yield
    finally:
        _local.motor = anterior


def actual() -> str:
    """Motor del hilo actual; fuera de `usar()` es la CPU."""
    return getattr(_local, "motor", "cpu")


def _motivo_error(e: BaseException) -> str:
    if isinstance(e, estacion_cliente.ErrorEstacion):
        return f"{e.codigo}: {e.mensaje}"
    return f"{type(e).__name__}: {e}"


class Estacion:
    """Cliente HTTP de la estación GPU."""

    def __init__(self, url: str, token: str, perdida_s: float = 60.0) -> None:
        self.url = url.rstrip("/")
        self.token = token
        self.perdida_s = float(perdida_s)
        self.cliente = estacion_cliente.Estacion(url, token, plazo=10)

    def estado(self) -> dict | None:
        try:
            return self.cliente.info()
        except (estacion_cliente.SinConexion, estacion_cliente.ErrorEstacion,
                ValueError):
            return None

    def disponible(self) -> bool:
        return self._disponible_en(self.estado())

    def gpu(self) -> str:
        return self._gpu_en(self.estado())

    def resumen(self) -> tuple[bool, str]:
        """Disponibilidad y nombre de la GPU con una sola consulta."""
        datos = self.estado()
        return self._disponible_en(datos), self._gpu_en(datos)

    @staticmethod
    def _disponible_en(datos: dict | None) -> bool:
        if not datos or datos.get("state") != "running":
            return False
        ejecutor = (datos.get("executors") or {}).get("ffmpeg")
        if not isinstance(ejecutor, dict) or ejecutor.get("available") is not True:
            return False
        info = ejecutor.get("info")
        return isinstance(info, dict) and info.get("nvenc") is True

    @staticmethod
    def _gpu_en(datos: dict | None) -> str:
        if not datos:
            return ""
        gpu = datos.get("gpu")
        if isinstance(gpu, dict):
            return str(gpu.get("name") or "")
        return ""

    def popen(self, args: list[str], cwd: str | None, stderr,
              etiqueta: str = "", duracion: float = 0.0) -> "ProcesoRemoto":
        return ProcesoRemoto(self, args, cwd, stderr, etiqueta, duracion)

    def ejecutar(self, args: list[str], cwd: str | None,
                 timeout: float | None,
                 etiqueta: str = "") -> subprocess.CompletedProcess:
        """Como subprocess.run(capture_output=True, text=True)."""
        errores = io.StringIO()
        proc = self.popen(list(args), cwd, errores, etiqueta=etiqueta)
        try:
            try:
                proc.wait(timeout=timeout)
            except subprocess.TimeoutExpired:
                proc.kill()
                raise
            if proc.perdida:
                raise EstacionPerdida(
                    proc.error_perdida or "estación GPU perdida")
            codigo = proc.returncode if proc.returncode is not None else -1
            texto = "".join(proc.stdout)  # type: ignore[union-attr]
            return subprocess.CompletedProcess(
                args, codigo, texto, errores.getvalue())
        finally:
            proc.stdout.close()  # type: ignore[union-attr]


class _PlazoColaVencido(Exception):
    """El encargo siguió en cola o suspendido más de lo permitido."""


class _Flujo:
    """Iterable de líneas que termina cuando la orden remota acaba."""

    def __init__(self, proc: "ProcesoRemoto") -> None:
        self._proc = proc

    def __iter__(self) -> "_Flujo":
        return self

    def __next__(self) -> str:
        proc = self._proc
        with proc._cv:
            while True:
                if proc._lineas:
                    return proc._lineas.popleft()
                if proc._terminado:
                    raise StopIteration
                proc._cv.wait(0.5)

    def close(self) -> None:
        pass


class ProcesoRemoto:
    """Lo justo de subprocess.Popen que usa nucleo/ffmpeg.py."""

    def __init__(self, estacion: Estacion, args: list[str], cwd: str | None,
                 stderr, etiqueta: str, duracion: float) -> None:
        self._estacion = estacion
        self.args = list(args)
        self.returncode: int | None = None
        self.perdida = False
        self.error_perdida = ""
        self._lock = threading.RLock()
        self._cv = threading.Condition(self._lock)
        self._lineas: deque[str] = deque()
        self._terminado = False
        self._cancelado_por_mi = False
        self._stderr = stderr
        self._stderr_escrito = False
        self.id = ""

        try:
            encargo = estacion.cliente.encargar(
                key=f"bibliotecario-{uuid.uuid4().hex}",
                ejecutor="ffmpeg",
                params={"args": list(args), "cwd": cwd,
                        "duration_s": duracion},
                etiqueta=etiqueta,
                clase="batch",
                abandono_s=max(120, 2 * estacion.perdida_s),
            )
        except estacion_cliente.ErrorEstacion as e:
            marcar_perdida()
            raise EstacionPerdida(
                f"estación GPU perdida: {e.codigo}: {e.mensaje}") from e
        except estacion_cliente.SinConexion as e:
            marcar_perdida()
            raise EstacionPerdida(
                f"estación GPU perdida: sin_conexion: {e}") from e
        self.id = str(encargo.id)
        self.stdout = _Flujo(self)
        self._hilo = threading.Thread(
            target=self._seguir, name="estacion-orden", daemon=True)
        self._hilo.start()

    def _escribir_stderr(self, texto: str) -> None:
        with self._lock:
            if self._stderr_escrito:
                return
            self._stderr_escrito = True
        try:
            if self._stderr is not None and texto:
                self._stderr.write(texto)
            flush = getattr(self._stderr, "flush", None)
            if flush is not None:
                flush()
        except Exception as e:  # noqa: BLE001 - un fallo de log no tumba nada
            print(f"Aviso: no pude escribir el stderr de la orden remota "
                  f"{self.id}: {_motivo_error(e)}", file=sys.stderr)

    def _terminar(self, codigo: int, perdida: bool = False,
                  mensaje: str = "") -> None:
        with self._cv:
            if self._terminado:
                return
            self._terminado = True
            self.returncode = codigo
            if perdida:
                self.perdida = True
                self.error_perdida = mensaje
            self._cv.notify_all()

    def _anadir_linea(self, linea: str) -> None:
        texto = linea if linea.endswith("\n") else linea + "\n"
        with self._cv:
            if self._terminado:
                return
            self._lineas.append(texto)
            self._cv.notify_all()

    def _borrar(self) -> None:
        try:
            self._estacion.cliente.borrar(self.id)
        except Exception as e:  # noqa: BLE001 - solo se anota
            print(f"Aviso: no pude borrar la orden remota {self.id}: "
                  f"{_motivo_error(e)}", file=sys.stderr)

    def _perder(self, motivo: str, borrar: bool) -> None:
        with self._lock:
            if self._cancelado_por_mi:
                return
        mensaje = f"estación GPU perdida: {motivo}"
        self._escribir_stderr(mensaje)
        marcar_perdida()
        self._terminar(-1, perdida=True, mensaje=mensaje)
        if borrar:
            self._borrar()

    def _seguir(self) -> None:
        cfg_est = config().get("estacion") or {}
        max_cola = float(cfg_est.get(
            "max_espera_cola_s", _MAX_ESPERA_COLA_DEFECTO_S))
        inicio_cola: list[float | None] = [None]

        def al_cambiar(encargo) -> None:
            if encargo.state in ("queued", "suspended"):
                if inicio_cola[0] is None:
                    inicio_cola[0] = time.monotonic()
                elif time.monotonic() - inicio_cola[0] >= max_cola:
                    raise _PlazoColaVencido(
                        f"el encargo {encargo.id} sigue en {encargo.state} "
                        f"más de {max_cola:g} s")
            else:
                inicio_cola[0] = None

        try:
            encargo = self._estacion.cliente.esperar(
                self.id,
                al_cambiar=al_cambiar,
                al_linea=self._anadir_linea,
                perdida_s=self._estacion.perdida_s,
                espera=max(0.1, min(25.0, max_cola)),
            )
        except _PlazoColaVencido as e:
            try:
                self._estacion.cliente.cancelar(self.id)
            except Exception as exc:  # noqa: BLE001 - el fallo ya es pérdida
                print(f"Aviso: no pude cancelar la orden remota {self.id}: "
                      f"{_motivo_error(exc)}", file=sys.stderr)
            self._perder(str(e), borrar=True)
            return
        except estacion_cliente.SinConexion as e:
            self._perder(f"sin_conexion: {e}", borrar=False)
            return
        except estacion_cliente.ErrorEstacion as e:
            self._perder(f"{e.codigo}: {e.mensaje}", borrar=False)
            return
        except Exception as e:  # noqa: BLE001 - la orden no puede quedar colgada
            self._perder(_motivo_error(e), borrar=False)
            return

        estado = encargo.state
        codigo = None
        codigo_invalido = False
        bruto = None
        if isinstance(encargo.exit, dict):
            bruto = encargo.exit.get("code")
            if bruto is not None and (
                    isinstance(bruto, bool) or not isinstance(bruto, int)):
                codigo_invalido = True
            elif isinstance(bruto, int):
                codigo = bruto

        if estado == "canceled" and self._cancelado_por_mi:
            self._terminar(-9)
            return

        if codigo_invalido:
            self._perder(
                f"exit.code no entero en el encargo {encargo.id}: {bruto!r}",
                borrar=True)
            return

        if (estado in ("done", "failed")
                and (codigo is not None or estado == "done")):
            valor = codigo if codigo is not None else 0
            texto = ""
            if isinstance(encargo.result, dict):
                stderr = encargo.result.get("stderr")
                if isinstance(stderr, str):
                    texto = stderr
            self._escribir_stderr(texto)
            self._terminar(valor)
            self._borrar()
            return

        motivo = ""
        if isinstance(encargo.exit, dict):
            motivo = str(encargo.exit.get("error") or "")
        if not motivo:
            motivo = f"el encargo {encargo.id} terminó en {estado}"
        self._perder(motivo, borrar=True)

    def poll(self) -> int | None:
        with self._lock:
            return self.returncode if self._terminado else None

    def wait(self, timeout: float | None = None) -> int:
        limite = None if timeout is None else time.monotonic() + timeout
        with self._cv:
            while not self._terminado:
                if limite is None:
                    self._cv.wait()
                    continue
                restante = limite - time.monotonic()
                if restante <= 0:
                    raise subprocess.TimeoutExpired(self.args, timeout)
                self._cv.wait(restante)
            return self.returncode if self.returncode is not None else -1

    def kill(self) -> None:
        with self._cv:
            if self._terminado:
                return
            self._cancelado_por_mi = True
            self._terminado = True
            self.returncode = -9
            self._cv.notify_all()
        threading.Thread(target=self._cancelar_y_borrar,
                         name="estacion-cancelar", daemon=True).start()

    def _cancelar_y_borrar(self) -> None:
        try:
            self._estacion.cliente.cancelar(self.id)
        except Exception as e:  # noqa: BLE001 - solo se anota
            print(f"Aviso: no pude cancelar la orden remota {self.id}: "
                  f"{_motivo_error(e)}", file=sys.stderr)
        self._borrar()


_estacion_cache: tuple[tuple, Estacion] | None = None
_avisado_token = False
_avisado_config = False


def estacion() -> Estacion | None:
    """La estación configurada por entorno, o None si falta o no es válida."""
    global _estacion_cache, _avisado_token, _avisado_config
    fichero = os.environ.get("COMPRESION_ESTACION")
    if not fichero:
        return None
    try:
        mtime = os.stat(fichero).st_mtime_ns
        with open(fichero, encoding="utf-8") as fh:
            datos = json.load(fh)
    except FileNotFoundError:
        return None
    except (OSError, ValueError) as e:
        datos = e
    if not isinstance(datos, dict):
        if not _avisado_config:
            _avisado_config = True
            motivo = (_motivo_error(datos) if isinstance(datos, BaseException)
                      else "no es un objeto JSON")
            print(f"Aviso: no puedo leer {fichero} ({motivo}); se usa la CPU. "
                  f"Revisa que sea JSON con la clave \"url\".", file=sys.stderr)
        return None
    if datos.get("enabled", True) is False:
        return None
    url = str(datos.get("url") or "").strip()
    if not url:
        return None

    fichero_token = os.environ.get("COMPRESION_ESTACION_TOKEN")
    token = ""
    if fichero_token:
        try:
            with open(fichero_token, encoding="utf-8") as fh:
                token = fh.read().strip()
        except OSError:
            token = ""
    if not token:
        if not _avisado_token:
            _avisado_token = True
            print("Aviso: sin token de la estación GPU; se usa la CPU",
                  file=sys.stderr)
        return None

    cfg_est = config().get("estacion") or {}
    perdida_s = float(cfg_est.get("perdida_s", 60.0))
    clave = (fichero, mtime, url, fichero_token, token, perdida_s)
    if _estacion_cache is not None and _estacion_cache[0] == clave:
        return _estacion_cache[1]
    obj = Estacion(url, token, perdida_s=perdida_s)
    _estacion_cache = (clave, obj)
    return obj


def elegir() -> str:
    """Motor para el próximo trabajo o sonda: gpu si la estación vale."""
    if time.monotonic() < _pausa_hasta:
        return "cpu"
    est = estacion()
    return "gpu" if est is not None and est.disponible() else "cpu"


def anunciar(pendientes: int, estimado_s: float) -> None:
    """Anuncia en la estación el trabajo futuro, sin bloquear ni repetirse."""
    global _ultimo_anuncio, _ultimo_aviso_anuncio
    est = estacion()
    if est is None:
        return
    ahora = time.monotonic()
    with _anuncio_lock:
        if ahora - _ultimo_anuncio < _PAUSA_ANUNCIO_S:
            return
        _ultimo_anuncio = ahora
    pendientes = int(pendientes)
    estimado_s = float(estimado_s)

    def _enviar() -> None:
        global _ultimo_aviso_anuncio
        try:
            est.cliente.anunciar(
                pendientes, estimado_s, "ffmpeg",
                f"{pendientes} películas por comprimir")
        except Exception as e:  # noqa: BLE001 - el anuncio no es esencial
            momento = time.monotonic()
            with _anuncio_lock:
                if momento - _ultimo_aviso_anuncio < _AVISO_ANUNCIO_S:
                    return
                _ultimo_aviso_anuncio = momento
            print("Aviso: no pude anunciar el trabajo pendiente a la "
                  f"estación: {_motivo_error(e)}", file=sys.stderr)

    threading.Thread(target=_enviar, name="estacion-anuncio",
                     daemon=True).start()
