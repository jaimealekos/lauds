# -*- coding: utf-8 -*-
r"""Lanza todas las pruebas, una detras de otra.

    python pruebas.py

Toca ficheros de usar y tirar en Z:\_prueba_kompressor y en el area de trabajo, y los
limpia al terminar. Nunca toca una pelicula de verdad.
"""
from __future__ import annotations

import os
import subprocess
import sys
import time

SUITES = [
    ("entorno", "comprobar_entorno.py", {}),
    ("lanzador de ffmpeg", "prueba_ffmpeg.py", {}),
    ("robustez ante atascos", "prueba_robustez.py", {}),
    ("verificacion del audio", "prueba_verificacion.py", {}),
    ("sustitucion y papelera", "prueba_sustitucion.py", {}),
    ("sustitucion en lote", "prueba_lote.py", {"QT_QPA_PLATFORM": "offscreen"}),
    ("agrupado por obra", "prueba_obras.py", {}),
    ("sonda y desempate", "prueba_sonda.py", {}),
    ("raices que no responden", "prueba_raices.py", {}),
    ("migrar una base vieja", "prueba_migracion.py", {}),
    ("vigilante del journal", "vigila_journal.py --autoprueba", {}),
    ("interfaz", "prueba_ui.py", {"QT_QPA_PLATFORM": "offscreen"}),
    ("primer arranque", "prueba_ajustes.py", {"QT_QPA_PLATFORM": "offscreen"}),
]


def main() -> int:
    raiz = os.path.dirname(os.path.abspath(__file__))
    fallos = []
    print("=" * 70)
    print("TODAS LAS PRUEBAS")
    print("=" * 70)
    for nombre, script, entorno in SUITES:
        env = {**os.environ, "PYTHONIOENCODING": "utf-8", **entorno}
        t0 = time.time()
        print(f"\n  {nombre} ...", end="", flush=True)
        partes = script.split()
        p = subprocess.run([sys.executable, os.path.join(raiz, partes[0]), *partes[1:]],
                           capture_output=True, text=True, encoding="utf-8",
                           errors="replace", env=env, cwd=raiz)
        marca = "ok" if p.returncode == 0 else "FALLO"
        print(f"\r  [{marca}] {nombre:<28} {time.time() - t0:6.1f} s")
        if p.returncode != 0:
            fallos.append(nombre)
            for linea in (p.stdout or "").splitlines()[-14:]:
                print(f"        {linea}")
            for linea in (p.stderr or "").splitlines()[-6:]:
                print(f"        ! {linea}")

    print("\n" + "-" * 70)
    if fallos:
        print(f"Fallan {len(fallos)}: {', '.join(fallos)}")
        return 1
    print(f"Las {len(SUITES)} pasan.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
