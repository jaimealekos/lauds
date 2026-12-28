# -*- coding: utf-8 -*-
"""Pruebas de arranque del servicio y de la limpieza de la caché."""
from __future__ import annotations

import http.client
import os
import shutil
import signal
import socket
import subprocess
import sys
import time
from pathlib import Path
from urllib.parse import urlencode

import pytest

from reproduccion import ajustes

PROYECTO = Path(__file__).resolve().parents[1]
VARIABLES = (
    "REPRODUCCION_RAICES",
    "REPRODUCCION_CACHE",
    "REPRODUCCION_FFMPEG",
    "REPRODUCCION_PUERTO",
    "REPRODUCCION_MAX",
    "REPRODUCCION_PLAZO_SUBTITULO",
    "REPRODUCCION_PLAZO_INACTIVIDAD",
)


def _entorno(**cambios) -> dict[str, str]:
    entorno = os.environ.copy()
    for nombre in VARIABLES:
        entorno.pop(nombre, None)
    entorno.update({clave: str(valor) for clave, valor in cambios.items()})
    return entorno


def test_falta_variable_obligatoria_sale_con_2(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    cache = tmp_path / "cache"
    cache.mkdir()
    casos = {
        "REPRODUCCION_RAICES": {
            "REPRODUCCION_CACHE": str(cache)},
        "REPRODUCCION_CACHE": {
            "REPRODUCCION_RAICES": str(raiz)},
    }
    for faltante, extra in casos.items():
        proceso = subprocess.run(
            [sys.executable, "-m", "reproduccion"], cwd=PROYECTO,
            env=_entorno(**extra), capture_output=True, text=True,
            timeout=10)
        assert proceso.returncode == 2, faltante
        assert faltante in proceso.stderr


@pytest.mark.parametrize(
    ("variable", "valor"),
    [("REPRODUCCION_PUERTO", "no"),
     ("REPRODUCCION_MAX", "0"),
     ("REPRODUCCION_PLAZO_SUBTITULO", "0")])
def test_numero_invalido_sale_con_2(tmp_path, variable, valor):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    cache = tmp_path / "cache"
    cache.mkdir()
    entorno = _entorno(
        REPRODUCCION_RAICES=str(raiz),
        REPRODUCCION_CACHE=str(cache),
        REPRODUCCION_FFMPEG="/usr/bin/ffmpeg",
        **{variable: valor})
    proceso = subprocess.run(
        [sys.executable, "-m", "reproduccion"], cwd=PROYECTO,
        env=entorno, capture_output=True, text=True, timeout=10)
    assert proceso.returncode == 2
    assert variable in proceso.stderr


def test_arranque_borra_temporales_de_cache(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    cache = tmp_path / "cache"
    cache.mkdir()
    temporal = cache / "abc.vtt.tmp-123"
    temporal.write_bytes(b"parcial")
    bueno = cache / "bueno.vtt"
    bueno.write_bytes(b"WEBVTT\n\n")
    entorno = _entorno(
        REPRODUCCION_RAICES=str(raiz),
        REPRODUCCION_CACHE=str(cache),
        REPRODUCCION_FFMPEG=shutil.which("ffmpeg") or "/usr/bin/ffmpeg",
        REPRODUCCION_PUERTO="0")
    proceso = subprocess.Popen(
        [sys.executable, "-m", "reproduccion"], cwd=PROYECTO, env=entorno,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    try:
        limite = time.monotonic() + 5
        while time.monotonic() < limite and temporal.exists():
            if proceso.poll() is not None:
                raise AssertionError(
                    f"el servicio salió antes: {proceso.stderr.read()}")
            time.sleep(0.02)
        assert not temporal.exists(), "el temporal *.tmp-123 no se borró"
        assert bueno.exists(), "se borró un .vtt que no era temporal"
        assert proceso.poll() is None, "el servicio terminó al arrancar"
    finally:
        if proceso.poll() is None:
            proceso.terminate()
            try:
                proceso.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proceso.kill()
                proceso.wait()
        for flujo in (proceso.stdout, proceso.stderr):
            if flujo is not None:
                flujo.close()


def test_raiz_relativa_sale_con_2(tmp_path):
    cache = tmp_path / "cache"
    cache.mkdir()
    entorno = _entorno(
        REPRODUCCION_RAICES="relativa",
        REPRODUCCION_CACHE=str(cache),
        REPRODUCCION_FFMPEG="/usr/bin/ffmpeg",
        REPRODUCCION_PUERTO="0")
    proceso = subprocess.run(
        [sys.executable, "-m", "reproduccion"], cwd=PROYECTO,
        env=entorno, capture_output=True, text=True, timeout=10)
    assert proceso.returncode == 2
    assert "REPRODUCCION_RAICES" in proceso.stderr


def _vivo(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def test_sigterm_apaga_y_mata_ffmpeg_vivo(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    cache = tmp_path / "cache"
    cache.mkdir()
    pid_file = tmp_path / "pids.txt"
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    falso = bin_dir / "ffmpeg"
    falso.write_text(
        f"""#!{sys.executable}
# -*- coding: utf-8 -*-
import os, sys, time
if "-version" in sys.argv[1:]:
    print("ffmpeg version falso")
    raise SystemExit(0)
with open({str(pid_file)!r}, "a", encoding="utf-8") as fh:
    fh.write(str(os.getpid()) + "\\n")
trozo = b"x" * 4096
try:
    for _ in range(600):
        sys.stdout.buffer.write(trozo)
        sys.stdout.buffer.flush()
        time.sleep(0.05)
except (BrokenPipeError, ConnectionResetError):
    pass
""", encoding="utf-8")
    falso.chmod(0o755)
    ffprobe = bin_dir / "ffprobe"
    ffprobe.write_text(
        f"#!{sys.executable}\n# -*- coding: utf-8 -*-\nprint('h264')\n",
        encoding="utf-8")
    ffprobe.chmod(0o755)

    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        puerto = s.getsockname()[1]
    entorno = _entorno(
        REPRODUCCION_RAICES=str(raiz),
        REPRODUCCION_CACHE=str(cache),
        REPRODUCCION_FFMPEG=str(falso),
        REPRODUCCION_PUERTO=str(puerto))
    proceso = subprocess.Popen(
        [sys.executable, "-m", "reproduccion"], cwd=PROYECTO, env=entorno,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
    conn = None
    try:
        limite = time.monotonic() + 5
        listo = False
        while time.monotonic() < limite:
            if proceso.poll() is not None:
                raise AssertionError(
                    f"el servicio salió antes: {proceso.stderr.read()}")
            try:
                sonda = http.client.HTTPConnection(
                    "127.0.0.1", puerto, timeout=1)
                sonda.request("GET", "/salud")
                respuesta = sonda.getresponse()
                respuesta.read()
                sonda.close()
                if respuesta.status == 200:
                    listo = True
                    break
            except OSError:
                time.sleep(0.05)
        assert listo, "el servicio no abrió el puerto"

        url = "/remux?" + urlencode({
            "ruta": str(fichero), "video": 0, "audio_modo": "copy"})
        conn = http.client.HTTPConnection(
            "127.0.0.1", puerto, timeout=10)
        conn.request("GET", url)
        respuesta = conn.getresponse()
        assert respuesta.status == 200
        limite = time.monotonic() + 3
        while time.monotonic() < limite and not (
                pid_file.exists()
                and pid_file.read_text(encoding="utf-8").strip()):
            time.sleep(0.02)
        pids = [int(x) for x in
                pid_file.read_text(encoding="utf-8").splitlines() if x.strip()]
        assert len(pids) == 1
        proceso.send_signal(signal.SIGTERM)
        proceso.wait(timeout=5)
        assert proceso.returncode == 0
        limite = time.monotonic() + 5
        while time.monotonic() < limite and _vivo(pids[0]):
            time.sleep(0.02)
        assert not _vivo(pids[0]), (
            f"el ffmpeg {pids[0]} sigue vivo tras SIGTERM")
    finally:
        if conn is not None:
            conn.close()
        if proceso.poll() is None:
            proceso.terminate()
            try:
                proceso.wait(timeout=5)
            except subprocess.TimeoutExpired:
                proceso.kill()
                proceso.wait()
        for flujo in (proceso.stdout, proceso.stderr):
            if flujo is not None:
                flujo.close()


def test_ajustes_por_defecto():
    config = ajustes.cargar({
        "REPRODUCCION_RAICES": "/una:/dos",
        "REPRODUCCION_CACHE": "/cache",
    })
    assert config.puerto == 8099
    assert config.raices == ("/una", "/dos")
    assert config.ffmpeg == "/opt/ffmpeg/bin/ffmpeg"
    assert config.max_remuxes == 3
    assert config.plazo_subtitulo == 900
    assert config.plazo_inactividad == 60
    assert config.ffprobe == "/opt/ffmpeg/bin/ffprobe"
