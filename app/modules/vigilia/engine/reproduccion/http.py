# -*- coding: utf-8 -*-
"""Servidor HTTP del servicio de reproducción."""
from __future__ import annotations

import json
import logging
import os
import select
import subprocess
import sys
import threading
import time
from collections import deque
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import parse_qs, urlsplit

from . import ordenes, subtitulos
from .ajustes import Ajustes

logger = logging.getLogger(__name__)


class ParametroInvalido(ValueError):
    """Un parámetro de la consulta no es válido."""


def resolver_ruta(ruta: object,
                  raices: list[str] | tuple[str, ...]
                  ) -> tuple[str | None, int, str]:
    """Devuelve (ruta real, 0, '') si se puede usar, o (None, estado, motivo)."""
    if not isinstance(ruta, str) or not ruta.strip():
        return None, 400, "la ruta está vacía"
    if not os.path.isabs(ruta):
        return None, 400, f"la ruta no es absoluta: {ruta}"
    if not os.path.exists(ruta):
        return None, 404, f"la ruta no existe: {ruta}"
    if not os.path.isfile(ruta):
        return None, 400, f"la ruta no es un fichero normal: {ruta}"
    real = os.path.realpath(ruta)
    for raiz in raices:
        r = os.path.realpath(str(raiz))
        try:
            if os.path.commonpath([real, r]) == r:
                return real, 0, ""
        except ValueError:
            continue
    return None, 403, f"la ruta está fuera de las raíces permitidas: {ruta}"


def _parametro(params: dict[str, list[str]], nombre: str) -> str | None:
    valores = params.get(nombre)
    if not valores:
        return None
    return valores[0]


def _entero(texto: str | None, nombre: str, minimo: int,
            maximo: int | None = None) -> int:
    if texto is None:
        raise ParametroInvalido(nombre, f"falta el parámetro {nombre}")
    try:
        valor = int(texto)
    except (TypeError, ValueError) as e:
        raise ParametroInvalido(
            nombre, f"{nombre} no es un número entero: {texto!r}") from e
    if valor < minimo or (maximo is not None and valor > maximo):
        if maximo is None:
            rango = f"mayor o igual que {minimo}"
        else:
            rango = f"entre {minimo} y {maximo}"
        raise ParametroInvalido(
            nombre, f"{nombre} debe estar {rango}: {texto!r}")
    return valor


def _matar(proceso: subprocess.Popen) -> None:
    """Termina ffmpeg y, si no obedece en 2 s, lo mata."""
    if proceso.poll() is not None:
        return
    try:
        proceso.terminate()
    except ProcessLookupError:
        return
    try:
        proceso.wait(timeout=2)
    except subprocess.TimeoutExpired:
        try:
            proceso.kill()
        except ProcessLookupError:
            return
        try:
            proceso.wait(timeout=2)
        except subprocess.TimeoutExpired:
            pass


def _leer_trozo(flujo, plazo: float) -> bytes:
    """Lee de la salida de ffmpeg; falla si no hay datos en `plazo` segundos."""
    listos, _, _ = select.select([flujo], [], [], plazo)
    if not listos:
        raise TimeoutError(f"sin salida de ffmpeg durante {plazo:g} s")
    return flujo.read(65536)


def _esperar_fin(proceso: subprocess.Popen,
                 plazo: float) -> tuple[int | None, str | None]:
    """Espera a que ffmpeg termine; al vencer el plazo lo mata."""
    try:
        return proceso.wait(timeout=plazo), None
    except subprocess.TimeoutExpired:
        _matar(proceso)
        motivo = f"ffmpeg no terminó en {plazo:g} s"
        return proceso.returncode, motivo


def _leer_stderr(flujo, cola: deque[str]) -> None:
    try:
        for linea in iter(flujo.readline, b""):
            texto = linea.decode("utf-8", errors="replace").strip()
            if texto:
                cola.append(texto)
    except (OSError, ValueError):
        pass
    finally:
        try:
            flujo.close()
        except OSError:
            pass


def _codec_video(ffprobe: str, ruta: str, video: int) -> str:
    try:
        proceso = subprocess.run(
            [ffprobe, "-select_streams", str(video),
             "-show_entries", "stream=codec_name", "-of", "csv=p=0", ruta],
            stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
            shell=False)
    except (OSError, subprocess.SubprocessError) as e:
        logger.warning(
            "ffprobe no se pudo ejecutar para %s (vídeo %s): %s",
            ruta, video, e)
        return ""
    if proceso.returncode != 0:
        detalle = (proceso.stderr or b"").decode(
            "utf-8", errors="replace").strip()
        logger.warning(
            "ffprobe falló para %s (vídeo %s) con código %s%s",
            ruta, video, proceso.returncode,
            f": {detalle}" if detalle else "")
        return ""
    salida = (proceso.stdout or b"").decode("utf-8", errors="replace").strip()
    if not salida:
        logger.warning(
            "ffprobe no devolvió códec de vídeo para %s (vídeo %s)",
            ruta, video)
        return ""
    return salida.splitlines()[0].strip()


def _version_ffmpeg(ffmpeg: str) -> str:
    try:
        proceso = subprocess.run(
            [ffmpeg, "-version"], stdin=subprocess.DEVNULL,
            capture_output=True, timeout=5, shell=False)
    except (OSError, subprocess.SubprocessError) as e:
        logger.warning("no se pudo ejecutar ffmpeg %s: %s", ffmpeg, e)
        return ""
    if proceso.returncode != 0:
        logger.warning("ffmpeg -version devolvió código %s", proceso.returncode)
        return ""
    salida = (proceso.stdout or b"").decode("utf-8", errors="replace")
    lineas = salida.splitlines()
    return lineas[0].strip() if lineas else ""


def _registrar_remux(ruta: str, modo: str, duracion: float,
                     resultado: str) -> None:
    print(f"remux ruta={ruta} modo={modo} duracion={duracion:.3f}s "
          f"resultado={resultado}", file=sys.stderr, flush=True)


class Manejador(BaseHTTPRequestHandler):
    server_version = "reproduccion/1"
    protocol_version = "HTTP/1.1"

    def log_message(self, format: str, *args) -> None:  # noqa: A002
        pass

    def setup(self) -> None:
        self.timeout = self.server.ajustes.plazo_inactividad
        super().setup()

    @property
    def ajustes(self) -> Ajustes:
        return self.server.ajustes

    # -- utilidades --------------------------------------------------------
    def _enviar_json(self, estado: int, objeto) -> None:
        datos = json.dumps(objeto, ensure_ascii=False).encode("utf-8")
        self._respondido = True
        self.send_response(estado)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(datos)))
        self.end_headers()
        self.wfile.write(datos)

    def _error(self, estado: int, mensaje: str) -> None:
        self._enviar_json(estado, {"error": mensaje})

    def _cabeceras_video(self) -> None:
        # La petición ya se leyó con el plazo corto; mientras se envía el
        # vídeo, el cliente puede estar en pausa y no leer: plazo largo.
        self.connection.settimeout(self.ajustes.pausa_maxima)
        self._respondido = True
        self.send_response(200)
        self.send_header("Content-Type", "video/mp4")
        self.send_header("Cache-Control", "no-store")
        self.send_header("Transfer-Encoding", "chunked")
        self.end_headers()

    def _enviar_chunk(self, trozo: bytes) -> None:
        self.wfile.write(f"{len(trozo):x}\r\n".encode("ascii"))
        self.wfile.write(trozo)
        self.wfile.write(b"\r\n")

    def _fin_chunked(self) -> None:
        self.wfile.write(b"0\r\n\r\n")

    def _enviar_vtt(self, datos: bytes) -> None:
        self._respondido = True
        self.send_response(200)
        self.send_header("Content-Type", "text/vtt; charset=utf-8")
        self.send_header("Cache-Control", "max-age=86400")
        self.send_header("Content-Length", str(len(datos)))
        self.end_headers()
        self.wfile.write(datos)

    # -- rutas -------------------------------------------------------------
    def _get_salud(self) -> None:
        version = _version_ffmpeg(self.ajustes.ffmpeg)
        datos = {
            "ok": bool(version),
            "ffmpeg": version,
            "activos": self.server.activos,
            "max": self.ajustes.max_remuxes,
        }
        if not version:
            datos["error"] = "no se pudo ejecutar ffmpeg"
            self._enviar_json(503, datos)
            return
        self._enviar_json(200, datos)

    def _get_remux(self, params: dict[str, list[str]]) -> None:
        ruta, estado, motivo = resolver_ruta(
            _parametro(params, "ruta"), self.ajustes.raices)
        if ruta is None:
            self._error(estado, motivo)
            return
        inicio_ms = 0
        if "inicio_ms" in params:
            inicio_ms = _entero(_parametro(params, "inicio_ms"),
                                "inicio_ms", 0)
        video = _entero(_parametro(params, "video"), "video", 0)
        audio = None
        if "audio" in params:
            texto_audio = _parametro(params, "audio")
            if texto_audio:
                audio = _entero(texto_audio, "audio", 0)
        audio_modo = "copy"
        if "audio_modo" in params:
            valor_modo = _parametro(params, "audio_modo")
            if valor_modo not in ordenes.AUDIO_MODOS:
                raise ParametroInvalido(
                    "audio_modo",
                    f"audio_modo debe ser copy o aac: {valor_modo!r}")
            audio_modo = valor_modo
        canales = 2
        if "canales" in params:
            canales = _entero(_parametro(params, "canales"), "canales", 1, 6)
        if not self.server.adquirir_hueco():
            self._error(503, "hay demasiadas reproducciones a la vez")
            return
        try:
            self._servir_remux(ruta, inicio_ms, video, audio, audio_modo,
                               canales)
        finally:
            self.server.liberar_hueco()

    def _servir_remux(self, ruta: str, inicio_ms: int, video: int,
                      audio: int | None, audio_modo: str,
                      canales: int) -> None:
        inicio = time.monotonic()
        resultado = "ok"
        proceso = None
        hilo_err = None
        plazo = self.ajustes.plazo_inactividad
        cola_err: deque[str] = deque(maxlen=5)
        try:
            codec = _codec_video(self.ajustes.ffprobe, ruta, video)
            argumentos = [self.ajustes.ffmpeg] + ordenes.argumentos_remux(
                ruta, inicio_ms, video, audio, audio_modo, canales, codec)
            try:
                proceso = subprocess.Popen(
                    argumentos, stdin=subprocess.DEVNULL,
                    stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                    bufsize=0, shell=False)
            except OSError as e:
                resultado = f"error: {e}"
                self._error(500, f"no se pudo lanzar ffmpeg: {e}")
                return
            self.server.registrar_proceso(proceso)
            hilo_err = threading.Thread(
                target=_leer_stderr, args=(proceso.stderr, cola_err),
                daemon=True)
            hilo_err.start()
            try:
                primero = _leer_trozo(proceso.stdout, plazo)
            except TimeoutError as e:
                _matar(proceso)
                resultado = f"error: {e}"
                self._error(
                    500, f"ffmpeg no respondió a tiempo: {e}")
                return
            if not primero:
                codigo, plazo_agotado = _esperar_fin(proceso, plazo)
                hilo_err.join(timeout=2)
                if plazo_agotado is not None:
                    resultado = f"error: {plazo_agotado}"
                    self._error(
                        500, f"ffmpeg falló al preparar el remux: "
                        f"{plazo_agotado}")
                    return
                if codigo != 0:
                    detalle = (" | ".join(cola_err)
                               or f"ffmpeg devolvió {codigo}")
                    resultado = f"error: {detalle}"
                    self._error(
                        500, f"ffmpeg falló al preparar el remux: {detalle}")
                    return
                try:
                    self._cabeceras_video()
                    self._fin_chunked()
                except (BrokenPipeError, ConnectionResetError):
                    resultado = "cliente desconectado"
                    self.close_connection = True
                return
            try:
                self._cabeceras_video()
                self._enviar_chunk(primero)
                while True:
                    try:
                        trozo = _leer_trozo(proceso.stdout, plazo)
                    except TimeoutError as e:
                        _matar(proceso)
                        resultado = f"error tras enviar datos: {e}"
                        self.close_connection = True
                        return
                    if not trozo:
                        break
                    self._enviar_chunk(trozo)
                codigo, plazo_agotado = _esperar_fin(proceso, plazo)
                hilo_err.join(timeout=2)
                if plazo_agotado is not None:
                    resultado = f"error tras enviar datos: {plazo_agotado}"
                    self.close_connection = True
                elif codigo != 0:
                    detalle = (" | ".join(cola_err)
                               or f"ffmpeg devolvió {codigo}")
                    resultado = f"error tras enviar datos: {detalle}"
                    self.close_connection = True
                else:
                    self._fin_chunked()
            except (BrokenPipeError, ConnectionResetError):
                resultado = "cliente desconectado"
                self.close_connection = True
        except Exception as e:  # noqa: BLE001 - el servidor no muere
            resultado = f"error: {type(e).__name__}: {e}"
            if not getattr(self, "_respondido", False):
                self._error(500, f"error interno: {e}")
            else:
                self.close_connection = True
        finally:
            if proceso is not None:
                if proceso.poll() is None:
                    _matar(proceso)
                if hilo_err is not None:
                    hilo_err.join(timeout=2)
                for flujo in (proceso.stdout, proceso.stderr):
                    try:
                        if flujo is not None:
                            flujo.close()
                    except OSError:
                        pass
                self.server.retirar_proceso(proceso)
            _registrar_remux(ruta, audio_modo,
                             time.monotonic() - inicio, resultado)

    def _get_subtitulo(self, params: dict[str, list[str]]) -> None:
        ruta, estado, motivo = resolver_ruta(
            _parametro(params, "ruta"), self.ajustes.raices)
        if ruta is None:
            self._error(estado, motivo)
            return
        indice = None
        if "indice" in params:
            indice = _entero(_parametro(params, "indice"), "indice", 0)
        elif not subtitulos.extension_externa_valida(ruta):
            raise ParametroInvalido(
                "ruta",
                f"ruta: extensión de subtítulo no admitida: {ruta}")
        try:
            datos = self.server.subtitulos.obtener(ruta, indice)
        except subtitulos.ErrorSubtitulo as e:
            self._error(500, str(e))
            return
        try:
            self._enviar_vtt(datos)
        except (BrokenPipeError, ConnectionResetError):
            self.close_connection = True

    def do_GET(self) -> None:  # noqa: N802
        self._respondido = False
        try:
            partes_url = urlsplit(self.path)
            limpia = partes_url.path.strip("/")
            partes = limpia.split("/") if limpia else []
            params = parse_qs(partes_url.query, keep_blank_values=True)
            if partes == ["salud"]:
                self._get_salud()
            elif partes == ["remux"]:
                self._get_remux(params)
            elif partes == ["subtitulo"]:
                self._get_subtitulo(params)
            else:
                self._error(404, "no encontrado")
        except ParametroInvalido as e:
            if not self._respondido:
                self._error(400, str(e))
            else:
                self.close_connection = True
        except (BrokenPipeError, ConnectionResetError):
            self.close_connection = True
        except Exception as e:  # noqa: BLE001 - el servidor no muere
            if not self._respondido:
                self._error(500, f"error interno: {type(e).__name__}: {e}")
            else:
                self.close_connection = True

    def _metodo_no_permitido(self) -> None:
        self._respondido = False
        try:
            self._error(405, "método no permitido")
        except (BrokenPipeError, ConnectionResetError):
            self.close_connection = True

    def __getattr__(self, nombre: str):
        if nombre.startswith("do_"):
            return self._metodo_no_permitido
        raise AttributeError(nombre)


class Servidor(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True

    def __init__(self, direccion: tuple[str, int], ajustes: Ajustes) -> None:
        self.ajustes = ajustes
        self._guardia = threading.Lock()
        self._activos = 0
        self._procesos: set[subprocess.Popen] = set()
        self.subtitulos = subtitulos.CacheSubtitulos(
            ajustes.cache, ajustes.ffmpeg, ajustes.plazo_subtitulo)
        super().__init__(direccion, Manejador)

    @property
    def activos(self) -> int:
        with self._guardia:
            return self._activos

    def adquirir_hueco(self) -> bool:
        with self._guardia:
            if self._activos >= self.ajustes.max_remuxes:
                return False
            self._activos += 1
            return True

    def liberar_hueco(self) -> None:
        with self._guardia:
            self._activos = max(0, self._activos - 1)

    def registrar_proceso(self, proceso: subprocess.Popen) -> None:
        with self._guardia:
            self._procesos.add(proceso)

    def retirar_proceso(self, proceso: subprocess.Popen) -> None:
        with self._guardia:
            self._procesos.discard(proceso)

    def server_close(self) -> None:
        with self._guardia:
            procesos = list(self._procesos)
        for proceso in procesos:
            _matar(proceso)
        super().server_close()


def crear_servidor(host: str, puerto: int, ajustes: Ajustes) -> Servidor:
    """Crea el servidor HTTP, sin arrancarlo todavía."""
    return Servidor((host, puerto), ajustes)
