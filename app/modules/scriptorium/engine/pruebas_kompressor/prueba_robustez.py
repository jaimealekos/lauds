# -*- coding: utf-8 -*-
"""Prueba de que la app no se queda clavada en una pelicula.

El criterio es explicito: **antes de congelarse en un fichero, que diga que no
puede con el, lo abandone y pase al siguiente**. Aqui se comprueban las dos
mitades de esa frase:

  1. que se entera de que algo dejo de avanzar, y lo mata
  2. que ningun desastre en una pelicula escapa de `procesar` y tumba la cola

    python prueba_robustez.py
"""
from __future__ import annotations

import os
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

from nucleo import ffmpeg
from nucleo.bd import BaseJournal
from nucleo.cola import Orquestador
from nucleo.config import config

IDS_PRUEBA = (-9101, -9102, -9103, -9104, -9105)


class ServidorMudo:
    """Acepta la conexion y no contesta jamas.

    Una direccion inalcanzable no sirve para esto: la red la rechaza en segundos
    y ffmpeg termina con error, que es justo lo que la app ya sabe manejar. El
    caso peligroso es el otro, el que no da ninguna señal — un servidor que
    saluda y se calla, o un disco de red que deja de responder a mitad. Eso es lo
    que hay que reproducir para saber si el vigilante sirve de algo.
    """

    def __init__(self) -> None:
        import socket
        self.sock = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
        self.sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        self.sock.bind(("127.0.0.1", 0))
        self.sock.listen(4)
        self.puerto = self.sock.getsockname()[1]
        self.vivo = True
        self.clientes: list = []
        self.hilo = threading.Thread(target=self._servir, daemon=True)
        self.hilo.start()

    def _servir(self) -> None:
        while self.vivo:
            try:
                cliente, _ = self.sock.accept()
                self.clientes.append(cliente)   # aceptada y en silencio
            except OSError:
                return

    @property
    def url(self) -> str:
        return f"http://127.0.0.1:{self.puerto}/pelicula.mkv"

    def cerrar(self) -> None:
        self.vivo = False
        for c in self.clientes:
            try:
                c.close()
            except OSError:
                pass
        try:
            self.sock.close()
        except OSError:
            pass


def _clip(destino: str, segundos: int = 6) -> str:
    cfg = config()
    ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                     "-f", "lavfi",
                     "-i", f"testsrc=size=256x144:rate=24:duration={segundos}",
                     "-f", "lavfi", "-i", f"sine=frequency=440:duration={segundos}",
                     "-c:v", "libx264", "-crf", "30", "-c:a", "aac", "-shortest",
                     destino], timeout=180)
    return destino


def main() -> int:  # noqa: C901
    cfg = config()
    tmp = tempfile.mkdtemp(prefix="robustez_", dir=str(cfg.trabajo))
    j = BaseJournal()
    fallos: list[str] = []
    err_previos = {f for f in os.listdir(str(cfg.trabajo)) if f.endswith(".err")}

    print("=" * 78)
    print("PRUEBA DE ROBUSTEZ: ANTES DE COLGARSE, ABANDONAR Y SEGUIR")
    print("=" * 78)

    try:
        # ---- 1. el vigilante se entera de un atasco ----------------------
        print("\n  1. ffmpeg atascado: servidor que acepta y no contesta nunca")
        servidor = ServidorMudo()
        resultado: dict = {}

        def atascar() -> None:
            t0 = time.time()
            try:
                ffmpeg._lanzar_con_progreso(
                    [cfg.ffmpeg, "-y", "-i", servidor.url, "-f", "null", "-"],
                    60.0, None, None, "prueba de atasco", sin_avance=5.0)
                resultado["salida"] = "termino sin quejarse"
            except ffmpeg.SeAtascó as e:
                resultado["atasco"] = str(e)
            except Exception as e:  # noqa: BLE001
                resultado["otra"] = f"{type(e).__name__}: {e}"
            resultado["segundos"] = time.time() - t0

        hilo = threading.Thread(target=atascar, daemon=True)
        hilo.start()
        hilo.join(60)

        if hilo.is_alive():
            print("     [FALLO] sigue colgado a los 60 s: el vigilante no funciona")
            fallos.append("el vigilante no mato un ffmpeg atascado")
        elif "atasco" in resultado:
            print(f"     [ok] cortado en {resultado['segundos']:.1f} s "
                  f"(limite 5 s)")
            print(f"          {resultado['atasco'][:88]}")
            if resultado["segundos"] > 25:
                fallos.append(f"tardo {resultado['segundos']:.0f} s en reaccionar")
        else:
            print(f"     [FALLO] no lanzo SeAtascó: {resultado}")
            fallos.append(f"no detecto el atasco: {resultado}")
        servidor.cerrar()

        # ---- 2. el presupuesto total tambien corta ------------------------
        print("\n  2. una codificacion que se pasa del tiempo concedido")
        largo = _clip(os.path.join(tmp, "largo.mkv"), 120)
        r2: dict = {}

        def pasarse() -> None:
            t0 = time.time()
            try:
                ffmpeg.codificar_video(
                    largo, os.path.join(tmp, "lento.mkv"), 20, "veryslow",
                    solo_video=True, duracion=120, total=4.0)
                r2["salida"] = "termino"
            except ffmpeg.SeAtascó as e:
                r2["corte"] = str(e)
            except Exception as e:  # noqa: BLE001
                r2["otra"] = f"{type(e).__name__}: {e}"
            r2["segundos"] = time.time() - t0

        h2 = threading.Thread(target=pasarse, daemon=True)
        h2.start()
        h2.join(60)
        if h2.is_alive():
            print("     [FALLO] no respeto el presupuesto")
            fallos.append("el presupuesto total no corta")
        elif "corte" in r2:
            print(f"     [ok] cortada en {r2['segundos']:.1f} s (presupuesto 4 s)")
        elif "salida" in r2:
            print(f"     [--] termino sola en {r2['segundos']:.1f} s, "
                  f"demasiado rapida para probar el corte")
        else:
            print(f"     [FALLO] {r2}")
            fallos.append(f"presupuesto: {r2}")

        # ---- 3. ninguna pelicula puede tumbar la cola ---------------------
        # Se llama a `procesar` una por una en vez de a `bucle()` a proposito:
        # `bucle()` cogeria tambien los trabajos REALES que haya pendientes y se
        # pondria a codificar la filmoteca del usuario.
        print("\n  3. peliculas hostiles: ninguna puede escapar de `procesar`")
        bueno = _clip(os.path.join(tmp, "bueno.mkv"), 6)
        vacio = os.path.join(tmp, "vacio.mkv")
        Path(vacio).write_bytes(b"")
        basura = os.path.join(tmp, "basura.mkv")
        Path(basura).write_bytes(os.urandom(400000))
        truncado = os.path.join(tmp, "truncado.mkv")
        datos = Path(bueno).read_bytes()
        Path(truncado).write_bytes(datos[:len(datos) // 3])

        casos = [
            (IDS_PRUEBA[0], "no existe", os.path.join(tmp, "fantasma.mkv")),
            (IDS_PRUEBA[1], "fichero vacio", vacio),
            (IDS_PRUEBA[2], "bytes al azar", basura),
            (IDS_PRUEBA[3], "truncado a un tercio", truncado),
            (IDS_PRUEBA[4], "carpeta en vez de fichero", tmp),
        ]
        with j.con:
            for tid, nombre, ruta in casos:
                j.con.execute(
                    "INSERT OR REPLACE INTO trabajos (id, ruta_remota, ruta_local,"
                    " titulo, estado, creado, actualizado) "
                    "VALUES (?,?,?,?,'pendiente',?,?)",
                    (tid, ruta, ruta, f"[prueba] {nombre}", "2026-01-01",
                     "2026-01-01"))

        orq = Orquestador(journal=j)
        for tid, nombre, _ruta in casos:
            fila = j.trabajo(tid)
            t0 = time.time()
            try:
                orq.procesar(fila)
                escapo = None
            except Exception as e:  # noqa: BLE001
                escapo = f"{type(e).__name__}: {e}"
            estado = j.trabajo(tid)["estado"]
            tardo = time.time() - t0
            bien = escapo is None and estado in ("error", "no_rentable", "rechazado")
            print(f"     [{'ok' if bien else 'FALLO'}] {nombre:<26} "
                  f"-> {estado:<12} en {tardo:5.1f} s")
            if escapo:
                print(f"            se escapo: {escapo[:70]}")
                fallos.append(f"{nombre}: la excepcion escapo de procesar")
            elif estado not in ("error", "no_rentable", "rechazado"):
                fallos.append(f"{nombre}: quedo en '{estado}', deberia estar cerrada")
            if tardo > 240:
                fallos.append(f"{nombre}: tardo {tardo:.0f} s en rendirse")

        # ---- 4. sin restos -----------------------------------------------
        # Solo los .err que aparezcan DURANTE la prueba. El area de trabajo es
        # compartida: si la app esta codificando en otra ventana, su registro
        # abierto esta ahi y contarlo daba un FALLO que no lo era, mandando a
        # buscar una fuga inexistente.
        restos = [f for f in os.listdir(str(cfg.trabajo))
                  if f.endswith(".err") and f not in err_previos]
        print(f"\n  4. [{'ok' if not restos else 'FALLO'}] no quedan registros "
              f"sueltos en el area de trabajo")
        if restos:
            fallos.append(f"quedaron .err: {restos[:3]}")

    finally:
        shutil.rmtree(tmp, ignore_errors=True)
        try:
            marcas = ",".join(str(i) for i in IDS_PRUEBA)
            with j.con:
                j.con.execute(f"DELETE FROM eventos WHERE trabajo_id IN ({marcas})")
                j.con.execute(f"DELETE FROM trabajos WHERE id IN ({marcas})")
        except Exception as e:  # noqa: BLE001
            print(f"  (no pude limpiar el journal: {e})")

    print("\n" + "-" * 78)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("La app detecta los atascos, respeta el tiempo concedido y ninguna")
    print("pelicula rota consigue tumbar la cola: se cierran y se sigue.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
