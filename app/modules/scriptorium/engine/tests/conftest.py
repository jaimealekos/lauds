# -*- coding: utf-8 -*-
"""Estado global de `motor` limpio y estación real de pruebas."""
from __future__ import annotations

import http.client
import json
import os
import signal
import socket
import subprocess
import tempfile
import time
from pathlib import Path

import pytest

from nucleo import config as config_mod
from nucleo import motor


@pytest.fixture(autouse=True)
def _motor_limpio(monkeypatch):
    monkeypatch.setattr(motor, "_pausa_hasta", 0.0)
    monkeypatch.setattr(motor, "_avisado_token", False)
    monkeypatch.setattr(motor, "_avisado_config", False)
    monkeypatch.setattr(motor, "_estacion_cache", None)
    monkeypatch.setattr(motor, "_ultimo_anuncio", -1e9)
    monkeypatch.setattr(motor, "_ultimo_aviso_anuncio", -1e9)


def _binario_estacion() -> Path:
    ruta = os.environ.get("ESTACION_BIN")
    if ruta and Path(ruta).is_file():
        return Path(ruta)
    pytest.skip("define ESTACION_BIN con el ejecutable de la estación GPU")


def _puerto_libre() -> int:
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def _dos_puertos_libres() -> tuple[int, int]:
    primero = _puerto_libre()
    segundo = _puerto_libre()
    while segundo == primero:
        segundo = _puerto_libre()
    return primero, segundo


def escribir_ffmpeg(ruta: Path, registro: Path, pids: Path,
                    nvenc: bool) -> None:
    codigo = f'''#!/usr/bin/env python3
import json, os, sys, time
ARGS = sys.argv[1:]
REGISTRO = {str(registro)!r}
PIDS = {str(pids)!r}
NVENC = {nvenc!r}
if ARGS and ARGS[0] == "-version":
    print("ffmpeg version falso")
    sys.exit(0)
if "-encoders" in ARGS:
    print(" V..... hevc_nvenc" if NVENC else " V..... libx265")
    sys.exit(0)
with open(PIDS, "a") as f:
    f.write(str(os.getpid()) + "\\n")
with open(REGISTRO, "a") as f:
    f.write(json.dumps(ARGS) + "\\n")
if any("__falla3__" in a for a in ARGS):
    print("fallo de ffmpeg falso", file=sys.stderr, flush=True)
    sys.exit(3)
if any("libvmaf" in a for a in ARGS):
    log_path = "vmaf.json"
    for a in ARGS:
        if "log_path=" in a:
            log_path = a.split("log_path=", 1)[1].split(":", 1)[0].strip("'\\"")
    try:
        with open(log_path, "w") as f:
            json.dump({{"pooled_metrics": {{"vmaf": {{"mean": 93.0, "min": 80.0}}}},
                        "frames": []}}, f)
    except OSError:
        pass
    sys.exit(0)
if any("__tope__" in a for a in ARGS):
    print("out_time_ms=1000000")
    print("total_size=999999999")
    print("progress=continue", flush=True)
    time.sleep(20)
    sys.exit(0)
if any("__lento__" in a for a in ARGS) or any("__perdida__" in a for a in ARGS):
    for i in range(1, 300):
        print("fps=24.0")
        print(f"out_time_ms={{i * 100000}}")
        print(f"total_size={{i * 1000}}")
        print("progress=continue", flush=True)
        time.sleep(0.05)
    sys.exit(0)
for i in range(1, 6):
    print("fps=24.0")
    print(f"out_time_ms={{i * 100000}}")
    print(f"total_size={{i * 1000}}")
    print("progress=continue", flush=True)
    time.sleep(0.01)
print("progress=end", flush=True)
salida = ARGS[-1] if ARGS else ""
if salida and salida != "-" and not salida.startswith("-"):
    try:
        os.makedirs(os.path.dirname(salida) or ".", exist_ok=True)
        with open(salida, "wb") as f:
            f.write(b"x" * 128)
    except OSError:
        pass
sys.exit(0)
'''
    ruta.write_text(codigo, encoding="utf-8")
    ruta.chmod(0o755)


def _matar_pids(fichero: Path) -> None:
    if not fichero.exists():
        return
    for linea in fichero.read_text(encoding="utf-8").splitlines():
        try:
            pid = int(linea.strip())
        except ValueError:
            continue
        try:
            os.kill(pid, signal.SIGKILL)
        except (ProcessLookupError, PermissionError, OSError):
            pass


def peticion(puerto: int, metodo: str, ruta: str, cuerpo=None,
             token: str | None = None,
             timeout: float = 5.0) -> tuple[int, object]:
    conexion = http.client.HTTPConnection("127.0.0.1", puerto, timeout=timeout)
    cabeceras = {}
    datos = None
    if token:
        cabeceras["Authorization"] = f"Bearer {token}"
    if cuerpo is not None:
        datos = json.dumps(cuerpo).encode("utf-8")
        cabeceras["Content-Type"] = "application/json"
    try:
        conexion.request(metodo, ruta, body=datos, headers=cabeceras)
        respuesta = conexion.getresponse()
        crudo = respuesta.read()
        estado = respuesta.status
    finally:
        conexion.close()
    objeto = None
    if crudo:
        try:
            objeto = json.loads(crudo.decode("utf-8"))
        except ValueError:
            objeto = crudo.decode("utf-8", errors="replace")
    return estado, objeto


class EstacionPrueba:
    def __init__(self, **campos) -> None:
        self.__dict__.update(campos)
        self._cerrada = False

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self.puerto}"

    def api(self, metodo: str, ruta: str, cuerpo=None,
            token: str | None = None) -> tuple[int, object]:
        return peticion(self.puerto, metodo, ruta, cuerpo,
                        token=self.token if token is None else token)

    def local(self, metodo: str, ruta: str,
              cuerpo=None) -> tuple[int, object]:
        return peticion(self.puerto_local, metodo, ruta, cuerpo,
                        token=self.token_admin)

    def detener_estacion(self) -> None:
        if self.proc.poll() is None:
            try:
                os.kill(self.proc.pid, signal.SIGCONT)
            except OSError:
                pass
            self.proc.terminate()
            try:
                self.proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                self.proc.kill()
                try:
                    self.proc.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    pass

    def cerrar(self) -> None:
        if self._cerrada:
            return
        self._cerrada = True
        self.detener_estacion()
        _matar_pids(self.pids)
        try:
            self.salida_fh.close()
        except OSError:
            pass

    def esperar_sin_encargos(self, tiempo: float = 3.0) -> bool:
        limite = time.monotonic() + tiempo
        while time.monotonic() < limite:
            try:
                estado, datos = self.api("GET", "/v1/jobs")
            except OSError:
                time.sleep(0.02)
                continue
            if estado == 200 and isinstance(datos, dict) \
                    and not datos.get("jobs"):
                return True
            time.sleep(0.02)
        return False


def _arrancar_estacion(tmp_path: Path, monkeypatch, *, nvenc: bool = True,
                       perdida_s: float = 60.0,
                       pausa_perdida_s: float = 30.0,
                       hilos_vmaf: int = 8,
                       nombre: str = "estacion") -> EstacionPrueba:
    binario = _binario_estacion()
    base = Path(tempfile.mkdtemp(prefix=f"{nombre}_", dir=str(tmp_path)))
    xdg = base / "xdg"
    carpeta_ajustes = xdg / "kompressor"
    carpeta_ajustes.mkdir(parents=True)
    trabajo = base / "trabajo"
    trabajo.mkdir()
    token = "token-bibliotecario-prueba"
    token_path = base / "token.txt"
    token_path.write_text(token, encoding="utf-8")
    registro = base / "ffmpeg_args.jsonl"
    pids = base / "ffmpeg_pids.txt"
    ffmpeg_falso = base / "ffmpeg_falso"
    escribir_ffmpeg(ffmpeg_falso, registro, pids, nvenc)
    puerto, puerto_local = _dos_puertos_libres()
    datos = base / "datos"
    cfg_estacion = {
        "escuchar": [f"127.0.0.1:{puerto}"],
        "local": f"127.0.0.1:{puerto_local}",
        "datos": str(datos),
        "registro": "estacion.log",
        "lineas_max": 2000,
        "ciclo_gpu_ms": 200,
        "abandono_s": 120,
        "reten_s": 86400,
        "intentos": 2,
        "clientes": [{
            "nombre": "bibliotecario",
            "token_fichero": str(token_path),
            "peso": 1,
            "ejecutores": ["ffmpeg"],
            "rutas": [{"cliente": str(tmp_path), "local": str(tmp_path)}],
            "max_en_cola": 1000,
            "max_blob_mb": 2048,
        }],
        "recursos": {
            "vram_mb": 0,
            "reserva_vram_mb": 1024,
            "nvenc": 3,
            "hilos_cpu": 0,
            "nvidia_smi": "nvidia-smi",
        },
        "ejecutores": {
            "ffmpeg": {
                "tipo": "ffmpeg",
                "demanda": {"vram_mb": 0, "nvenc": 0, "hilos_cpu": 1},
                "programa": str(ffmpeg_falso),
            },
        },
        "perfiles": {
            "ausente": {"modo": "compartido", "simultaneos": 2,
                        "tope_cpu": 100, "tope_gpu": 100,
                        "prioridad": "baja"},
            "pausa": {"modo": "exclusivo", "pausa": True},
        },
        "reglas": {
            "programas_pausa": [],
            "perfil_programas": "pausa",
            "horario": [],
            "inactividad_min": 5,
            "perfil_presente": "ausente",
            "perfil_ausente": "ausente",
        },
    }
    cfg_path = base / "estacion.json"
    cfg_path.write_text(json.dumps(cfg_estacion), encoding="utf-8")
    salida_path = base / "estacion_salida.log"
    salida_fh = open(salida_path, "wb")
    proc = subprocess.Popen(
        [str(binario), "consola", "--config", str(cfg_path)],
        stdout=salida_fh, stderr=subprocess.STDOUT)

    limite = time.monotonic() + 8.0
    lista = False
    while time.monotonic() < limite:
        if proc.poll() is not None:
            salida_fh.flush()
            texto = salida_path.read_text(encoding="utf-8", errors="replace")
            raise AssertionError(
                f"la estación murió al arrancar (código {proc.returncode}): "
                f"{texto[-2000:]}")
        try:
            estado, _ = peticion(puerto, "GET", "/v1/station", token=token,
                                 timeout=1.0)
            if estado == 200:
                lista = True
                break
        except OSError:
            pass
        time.sleep(0.02)
    if not lista:
        proc.terminate()
        try:
            proc.wait(timeout=2)
        except subprocess.TimeoutExpired:
            proc.kill()
        salida_fh.close()
        texto = salida_path.read_text(encoding="utf-8", errors="replace")
        raise AssertionError(
            f"la estación no respondió a GET /v1/station: {texto[-2000:]}")

    token_admin = (datos / "token-admin").read_text(encoding="utf-8").strip()
    ajustes_path = carpeta_ajustes / "ajustes.json"
    ajustes_path.write_text(json.dumps({
        "rutas": {
            "ffmpeg": str(ffmpeg_falso),
            "trabajo": str(trabajo),
        },
        "estacion": {
            "hilos_vmaf": hilos_vmaf,
            "perdida_s": perdida_s,
            "pausa_perdida_s": pausa_perdida_s,
        },
    }), encoding="utf-8")
    nas_cfg = base / "estacion_nas.json"
    nas_cfg.write_text(
        json.dumps({"url": f"http://127.0.0.1:{puerto}"}), encoding="utf-8")
    monkeypatch.setenv("XDG_DATA_HOME", str(xdg))
    monkeypatch.setenv("COMPRESION_ESTACION", str(nas_cfg))
    monkeypatch.setenv("COMPRESION_ESTACION_TOKEN", str(token_path))
    monkeypatch.delenv("COMPRESION_TRABAJO", raising=False)
    config_mod.recargar()
    return EstacionPrueba(
        proc=proc, puerto=puerto, puerto_local=puerto_local,
        token=token, token_admin=token_admin, token_path=token_path,
        datos=datos, xdg=xdg, trabajo=trabajo, ajustes_path=ajustes_path,
        ffmpeg_falso=ffmpeg_falso, registro=registro, pids=pids,
        nas_cfg=nas_cfg, cfg_path=cfg_path, salida_path=salida_path,
        salida_fh=salida_fh, nvenc=nvenc,
    )


@pytest.fixture
def arrancar_estacion(tmp_path, monkeypatch):
    abiertas: list[EstacionPrueba] = []

    def arrancar(**kwargs) -> EstacionPrueba:
        est = _arrancar_estacion(tmp_path, monkeypatch, **kwargs)
        abiertas.append(est)
        return est

    yield arrancar
    for est in reversed(abiertas):
        est.cerrar()


@pytest.fixture
def estacion(arrancar_estacion):
    return arrancar_estacion()
