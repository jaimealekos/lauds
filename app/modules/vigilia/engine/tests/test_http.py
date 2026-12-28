# -*- coding: utf-8 -*-
"""Pruebas de las rutas HTTP del servicio de reproducción."""
from __future__ import annotations

import http.client
import json
import os
import sys
import threading
import time
from contextlib import contextmanager
from urllib.parse import urlencode

import pytest

from reproduccion import ajustes
from reproduccion.http import crear_servidor


def _entorno(raiz, cache, ffmpeg, **cambios) -> ajustes.Ajustes:
    entorno = {
        "REPRODUCCION_RAICES": str(raiz),
        "REPRODUCCION_CACHE": str(cache),
        "REPRODUCCION_FFMPEG": str(ffmpeg),
        "REPRODUCCION_PUERTO": "0",
        "REPRODUCCION_MAX": "3",
        "REPRODUCCION_PLAZO_SUBTITULO": "30",
    }
    entorno.update({clave: str(valor) for clave, valor in cambios.items()})
    return ajustes.cargar(entorno)


@contextmanager
def _servicio(config: ajustes.Ajustes):
    servidor = crear_servidor("127.0.0.1", 0, config)
    hilo = threading.Thread(target=servidor.serve_forever, daemon=True)
    hilo.start()
    try:
        yield servidor
    finally:
        servidor.shutdown()
        servidor.server_close()
        hilo.join(timeout=3)


def _url(camino: str, **params) -> str:
    return f"{camino}?{urlencode(params)}"


def _peticion(srv, camino: str, metodo: str = "GET"
              ) -> tuple[int, dict[str, str], bytes]:
    puerto = srv.server_address[1]
    conexion = http.client.HTTPConnection("127.0.0.1", puerto, timeout=30)
    conexion.request(metodo, camino)
    respuesta = conexion.getresponse()
    cuerpo = respuesta.read()
    estado = respuesta.status
    cabeceras = {k.lower(): v for k, v in respuesta.getheaders()}
    conexion.close()
    return estado, cabeceras, cuerpo


def _peticion_json(srv, camino: str, metodo: str = "GET"
                   ) -> tuple[int, object]:
    estado, _, cuerpo = _peticion(srv, camino, metodo)
    objeto = json.loads(cuerpo.decode("utf-8")) if cuerpo else None
    return estado, objeto


def _ffprobe(ffprobe: str, ruta) -> dict:
    import subprocess
    proceso = subprocess.run(
        [ffprobe, "-v", "error", "-show_entries",
         "stream=codec_type,codec_name,channels:format=format_name,duration",
         "-of", "json", str(ruta)],
        capture_output=True, text=True)
    if proceso.returncode != 0:
        raise AssertionError(f"ffprobe falló: {proceso.stderr}")
    return json.loads(proceso.stdout)


def _esperar(condicion, segundos: float, mensaje: str) -> None:
    limite = time.monotonic() + segundos
    while time.monotonic() < limite:
        if condicion():
            return
        time.sleep(0.02)
    raise AssertionError(mensaje)


def _vivo(pid: int) -> bool:
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def _escribir_falso_ffmpeg(bin_dir, pid_file, mudo: bool = False):
    bin_dir.mkdir()
    ffmpeg = bin_dir / "ffmpeg"
    if mudo:
        cuerpo = """while True:
    time.sleep(0.1)
"""
    else:
        cuerpo = """trozo = b"x" * 4096
try:
    for _ in range(600):
        sys.stdout.buffer.write(trozo)
        sys.stdout.buffer.flush()
        time.sleep(0.05)
except (BrokenPipeError, ConnectionResetError):
    pass
"""
    ffmpeg.write_text(
        f"""#!{sys.executable}
# -*- coding: utf-8 -*-
import os, sys, time
if "-version" in sys.argv[1:]:
    print("ffmpeg version falso")
    raise SystemExit(0)
with open({str(pid_file)!r}, "a", encoding="utf-8") as fh:
    fh.write(str(os.getpid()) + "\\n")
{cuerpo}""", encoding="utf-8")
    ffmpeg.chmod(0o755)
    ffprobe = bin_dir / "ffprobe"
    ffprobe.write_text(
        f"#!{sys.executable}\n# -*- coding: utf-8 -*-\nprint('h264')\n",
        encoding="utf-8")
    ffprobe.chmod(0o755)
    return ffmpeg, ffprobe


def test_remux_aac_mp4_hevc_y_recorte(medios, tmp_path):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    params = {
        "ruta": str(medios["mkv"]),
        "video": 0,
        "audio": 1,
        "audio_modo": "aac",
        "canales": 6,
    }
    with _servicio(config) as srv:
        estado, cabeceras, cuerpo = _peticion(
            srv, _url("/remux", **params))
        assert estado == 200
        assert cabeceras.get("content-type") == "video/mp4"
        assert cabeceras.get("cache-control") == "no-store"
        assert cabeceras.get("content-length") is None
        assert cabeceras.get("transfer-encoding") == "chunked"
        assert cuerpo
        salida = tmp_path / "salida.mp4"
        salida.write_bytes(cuerpo)
        datos = _ffprobe(medios["ffprobe"], salida)
        assert "mp4" in datos["format"]["format_name"]
        video = next(p for p in datos["streams"]
                     if p["codec_type"] == "video")
        audio = next(p for p in datos["streams"]
                     if p["codec_type"] == "audio")
        assert video["codec_name"] == "h264"
        assert audio["codec_name"] == "aac"
        assert audio["channels"] == 6
        duracion = float(datos["format"]["duration"])
        assert 5.4 <= duracion <= 6.6

        params_recorte = dict(params, inicio_ms=3000)
        estado, _, cuerpo = _peticion(
            srv, _url("/remux", **params_recorte))
        assert estado == 200
        assert cuerpo
        salida_recorte = tmp_path / "recorte.mp4"
        salida_recorte.write_bytes(cuerpo)
        datos_recorte = _ffprobe(medios["ffprobe"], salida_recorte)
        duracion_recorte = float(datos_recorte["format"]["duration"])
        assert 2.4 <= duracion_recorte <= 3.8


def test_remux_errores_de_ruta_y_parametros(medios, tmp_path):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    fuera = tmp_path / "fuera.mkv"
    fuera.write_bytes(b"x")
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(fuera), video=0))
        assert estado == 403
        assert cuerpo.get("error")

        inexistente = medios["raiz"] / "noexiste.mkv"
        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(inexistente), video=0))
        assert estado == 404
        assert cuerpo.get("error")

        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(medios["mkv"]), video="x"))
        assert estado == 400
        assert "video" in cuerpo["error"]

        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(medios["mkv"]), video=0,
                      audio_modo="mp3"))
        assert estado == 400
        assert "audio_modo" in cuerpo["error"]

        estado, cuerpo = _peticion_json(srv, "/remux?ruta=&video=0")
        assert estado == 400
        assert cuerpo.get("error")


def test_remux_rechaza_enlace_simbolico_fuera_y_ruta_con_punto_punto(
        medios, tmp_path):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    fuera = tmp_path / "fuera.mkv"
    fuera.write_bytes(b"x")
    enlace = medios["raiz"] / "enlace.mkv"
    try:
        enlace.symlink_to(fuera)
    except OSError as e:
        pytest.skip(f"no se pudo crear el enlace simbólico: {e}")
    salto = medios["raiz"] / ".." / "fuera.mkv"
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(enlace), video=0))
        assert estado == 403
        assert cuerpo.get("error")

        estado, cuerpo = _peticion_json(
            srv, _url("/remux", ruta=str(salto), video=0))
        assert estado == 403
        assert cuerpo.get("error")


def test_subtitulo_rechaza_ruta_fuera_de_raices(medios, tmp_path):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    fuera = tmp_path / "fuera.srt"
    fuera.write_text(
        "1\n00:00:01,000 --> 00:00:02,000\najeno\n", encoding="utf-8")
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(
            srv, _url("/subtitulo", ruta=str(fuera)))
        assert estado == 403
        assert cuerpo.get("error")


def test_ffmpeg_mudo_se_mata_al_vencer_plazo_y_libera_hueco(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    cache = tmp_path / "cache"
    cache.mkdir()
    pid_file = tmp_path / "pids.txt"
    ffmpeg, _ = _escribir_falso_ffmpeg(
        tmp_path / "bin", pid_file, mudo=True)
    config = _entorno(
        raiz, cache, ffmpeg, REPRODUCCION_MAX="1",
        REPRODUCCION_PLAZO_INACTIVIDAD="0.5")
    url = _url("/remux", ruta=str(fichero), video=0, audio_modo="copy")
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(srv, url)
        assert estado == 500
        assert cuerpo.get("error")
        pids = [int(x) for x in
                pid_file.read_text(encoding="utf-8").splitlines() if x.strip()]
        assert len(pids) == 1
        _esperar(lambda: not _vivo(pids[0]), 5,
                 f"el ffmpeg mudo {pids[0]} sigue vivo tras el plazo")
        _esperar(lambda: srv.activos == 0, 3,
                 "el hueco de REPRODUCCION_MAX no se liberó")
        estado2, _ = _peticion_json(srv, url)
        assert estado2 == 500, f"la segunda petición dio {estado2}"
        _esperar(lambda: srv.activos == 0, 3,
                 "el hueco de REPRODUCCION_MAX no se liberó tras la segunda")


def test_salud_indica_fallo_si_ffmpeg_no_arranca(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    cache = tmp_path / "cache"
    cache.mkdir()
    config = _entorno(
        raiz, cache, tmp_path / "no-existe" / "ffmpeg")
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(srv, "/salud")
        assert estado == 503
        assert cuerpo["ok"] is False
        assert cuerpo.get("error")


def test_max_uno_rechaza_y_al_cerrar_mata_ffmpeg(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    cache = tmp_path / "cache"
    cache.mkdir()
    pid_file = tmp_path / "pids.txt"
    ffmpeg, _ = _escribir_falso_ffmpeg(tmp_path / "bin", pid_file)
    config = _entorno(raiz, cache, ffmpeg, REPRODUCCION_MAX="1")
    url = _url("/remux", ruta=str(fichero), video=0, audio_modo="copy")
    with _servicio(config) as srv:
        puerto = srv.server_address[1]
        conn1 = http.client.HTTPConnection("127.0.0.1", puerto, timeout=10)
        conn1.request("GET", url)
        resp1 = conn1.getresponse()
        assert resp1.status == 200
        _esperar(
            lambda: pid_file.exists()
            and bool(pid_file.read_text(encoding="utf-8").strip()),
            3, "el ffmpeg falso no arrancó")
        pids = [int(x) for x in
                pid_file.read_text(encoding="utf-8").splitlines() if x.strip()]
        assert len(pids) == 1
        pid1 = pids[0]

        estado, cuerpo = _peticion_json(srv, url)
        assert estado == 503
        assert cuerpo == {"error": "hay demasiadas reproducciones a la vez"}
        pids = [int(x) for x in
                pid_file.read_text(encoding="utf-8").splitlines() if x.strip()]
        assert len(pids) == 1

        resp1.close()
        conn1.close()
        _esperar(lambda: not _vivo(pid1), 6,
                 f"el ffmpeg {pid1} sigue vivo tras cerrar el cliente")

        limite = time.monotonic() + 5
        conn3 = None
        estado3 = None
        while time.monotonic() < limite:
            try:
                conn3 = http.client.HTTPConnection(
                    "127.0.0.1", puerto, timeout=10)
                conn3.request("GET", url)
                resp3 = conn3.getresponse()
                estado3 = resp3.status
            except OSError:
                estado3 = None
            if estado3 == 200:
                break
            if conn3 is not None:
                conn3.close()
                conn3 = None
            time.sleep(0.05)
        assert estado3 == 200, f"la nueva petición no entró: {estado3}"
        resp3.close()
        conn3.close()

    pids = [int(x) for x in
            pid_file.read_text(encoding="utf-8").splitlines() if x.strip()]
    for pid in pids:
        _esperar(lambda p=pid: not _vivo(p), 5,
                 f"el ffmpeg {pid} quedó vivo")


def test_subtitulo_incrustado_y_cache(medios, tmp_path):
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    contador = tmp_path / "llamadas.txt"
    falso = bin_dir / "ffmpeg"
    falso.write_text(
        f"""#!{sys.executable}
# -*- coding: utf-8 -*-
import os, sys
with open({str(contador)!r}, "a", encoding="utf-8") as fh:
    fh.write(" ".join(sys.argv[1:]) + "\\n")
os.execv({str(medios["ffmpeg"])!r},
         [{str(medios["ffmpeg"])!r}] + sys.argv[1:])
""", encoding="utf-8")
    falso.chmod(0o755)
    config = _entorno(medios["raiz"], medios["cache"], falso)
    url = _url("/subtitulo", ruta=str(medios["mkv"]),
               indice=medios["indice_srt"])
    with _servicio(config) as srv:
        estado, cabeceras, cuerpo = _peticion(srv, url)
        assert estado == 200
        assert cabeceras.get("content-type") == "text/vtt; charset=utf-8"
        assert cabeceras.get("cache-control") == "max-age=86400"
        texto = cuerpo.decode("utf-8")
        assert texto.startswith("WEBVTT")
        assert "Hola mundo" in texto
        assert "Segunda cue" in texto
        lineas = [l for l in
                  contador.read_text(encoding="utf-8").splitlines()
                  if l.strip()]
        assert len(lineas) == 1

        estado2, _, cuerpo2 = _peticion(srv, url)
        assert estado2 == 200
        assert cuerpo2 == cuerpo
        lineas = [l for l in
                  contador.read_text(encoding="utf-8").splitlines()
                  if l.strip()]
        assert len(lineas) == 1
        assert len(list(medios["cache"].glob("*.vtt"))) == 1
        assert srv.subtitulos._candados == {}


def test_subtitulo_externo_cp1252_y_extension_invalida(medios):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    with _servicio(config) as srv:
        url = _url("/subtitulo", ruta=str(medios["srt_cp1252"]))
        estado, cabeceras, cuerpo = _peticion(srv, url)
        assert estado == 200
        assert cabeceras.get("content-type") == "text/vtt; charset=utf-8"
        texto = cuerpo.decode("utf-8")
        assert texto.startswith("WEBVTT")
        assert "canción" in texto

        estado, cuerpo_json = _peticion_json(
            srv, _url("/subtitulo", ruta=str(medios["txt"])))
        assert estado == 400
        assert cuerpo_json.get("error")


def test_salud(medios):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(srv, "/salud")
        assert estado == 200
        assert cuerpo["ok"] is True
        assert cuerpo["ffmpeg"].startswith("ffmpeg version")
        assert cuerpo["activos"] == 0
        assert cuerpo["max"] == 3


def test_ruta_desconocida_y_metodo_no_permitido(medios):
    config = _entorno(medios["raiz"], medios["cache"], medios["ffmpeg"])
    with _servicio(config) as srv:
        estado, cuerpo = _peticion_json(srv, "/no-existe")
        assert estado == 404
        assert cuerpo.get("error")
        estado, cuerpo = _peticion_json(srv, "/salud", metodo="POST")
        assert estado == 405
        assert cuerpo.get("error")


def test_pausa_del_cliente_mas_larga_que_el_plazo_no_corta_el_remux(tmp_path):
    raiz = tmp_path / "raiz"
    raiz.mkdir()
    fichero = raiz / "peli.mkv"
    fichero.write_bytes(b"x")
    cache = tmp_path / "cache"
    cache.mkdir()
    bin_dir = tmp_path / "bin"
    bin_dir.mkdir()
    total = 2000 * 4096
    ffmpeg = bin_dir / "ffmpeg"
    ffmpeg.write_text(
        f"""#!{sys.executable}
import sys
if "-version" in sys.argv[1:]:
    print("ffmpeg version falso")
    raise SystemExit(0)
for _ in range(2000):
    sys.stdout.buffer.write(b"x" * 4096)
sys.stdout.buffer.flush()
""", encoding="utf-8")
    ffmpeg.chmod(0o755)
    ffprobe = bin_dir / "ffprobe"
    ffprobe.write_text(f"#!{sys.executable}\nprint('h264')\n", encoding="utf-8")
    ffprobe.chmod(0o755)
    config = _entorno(raiz, cache, ffmpeg,
                      REPRODUCCION_PLAZO_INACTIVIDAD="0.5")
    url = _url("/remux", ruta=str(fichero), video=0, audio_modo="copy")
    with _servicio(config) as srv:
        conn = http.client.HTTPConnection(
            "127.0.0.1", srv.server_address[1], timeout=10)
        conn.request("GET", url)
        resp = conn.getresponse()
        assert resp.status == 200
        primero = resp.read(4096)
        # Pausa: el cliente no lee durante más que el plazo de inactividad.
        time.sleep(2)
        resto = resp.read()
        conn.close()
    assert len(primero) + len(resto) == total
