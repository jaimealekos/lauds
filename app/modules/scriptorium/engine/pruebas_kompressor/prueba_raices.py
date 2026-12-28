# -*- coding: utf-8 -*-
"""Un disco apagado no puede llevarse el catalogo por delante.

Recorrer una carpeta inalcanzable NO da error: os.walk se lo traga y devuelve
cero ficheros, exactamente igual que una carpeta vacia. Quien retira del
catalogo lo que «ya no aparecio» no distingue las dos cosas, asi que una unidad
de red caida o un disco externo desenchufado vaciaban el catalogo entero de esa
carpeta y lo presentaban como un escaneo correcto.

Aqui se comprueban los cuatro casos, que son faciles de confundir entre si:
carpeta muda, carpeta vacia de verdad, un fichero borrado, y la negativa de la
base a vaciar sin que se lo pidan a proposito.

    python prueba_raices.py
"""
from __future__ import annotations

import json
import os
import shutil
import subprocess
import sys
import tempfile


def _entorno_limpio() -> None:
    """Bases y ajustes de usar y tirar, para no tocar los del usuario."""
    base = tempfile.mkdtemp(prefix="kompressor_raices_")
    os.environ["LOCALAPPDATA"] = base
    d = os.path.join(base, "kompressor")
    os.makedirs(d, exist_ok=True)
    # Sin minimo de tamaño: los videos de prueba son de kilobytes.
    with open(os.path.join(d, "ajustes.json"), "w", encoding="utf-8") as fh:
        json.dump({"escaneo": {"tamano_minimo_mb": 0}}, fh)


def _video(ruta: str, ffmpeg: str) -> None:
    subprocess.run([ffmpeg, "-y", "-loglevel", "error", "-f", "lavfi",
                    "-i", "testsrc2=size=160x120:rate=10:duration=1",
                    "-c:v", "libx264", ruta], check=True)


def main() -> int:
    _entorno_limpio()
    from nucleo import catalogo
    from nucleo.bd import BaseCatalogo
    from nucleo.config import recargar

    cfg = recargar()
    c = BaseCatalogo()
    fallos = []

    def marca(bien: bool, texto: str) -> None:
        print(f"  [{'ok' if bien else 'NO'}] {texto}")
        if not bien:
            fallos.append(texto)

    # 1. carpeta que deja de responder -------------------------------------
    muda = tempfile.mkdtemp(prefix="apagada_")
    for n in ("a.mkv", "b.mkv"):
        _video(os.path.join(muda, n), cfg.ffmpeg)
    rid = c.anadir_raiz(muda)
    catalogo.refrescar_raiz(rid, muda, usar_plex=False)
    antes = c.contar(rid)
    shutil.rmtree(muda)                       # el disco se apaga

    marca(not catalogo.raiz_legible(muda),
          "una carpeta que no responde se detecta como ilegible")
    res = catalogo.refrescar_raiz(rid, muda, usar_plex=False)
    marca(antes == 2 and c.contar(rid) == 2,
          f"con el disco apagado el catalogo sobrevive ({antes} -> {c.contar(rid)})")
    marca(muda in res.ilegibles, "y se avisa de que no se pudo leer")

    # 2. el cinturon de la base --------------------------------------------
    marca(c.retirar_ausentes(rid, set()) == 0,
          "la base se niega a vaciar una raiz si no vio nada")
    marca(c.retirar_ausentes(rid, set(), permitir_vaciado=True) == 2,
          "pero la vacia si se lo piden a proposito")

    # 3. carpeta accesible y vacia de verdad SI se limpia -------------------
    vacia = tempfile.mkdtemp(prefix="vacia_")
    rid2 = c.anadir_raiz(vacia)
    c.guardar_lote([{"raiz_id": rid2, "ruta_local": os.path.join(vacia, "x.mkv"),
                     "relativa": "x.mkv", "titulo": "x", "tamano": 1,
                     "codec": "h264"}])
    catalogo.refrescar_raiz(rid2, vacia, usar_plex=False)
    marca(c.contar(rid2) == 0,
          "una carpeta accesible y vacia si se limpia del catalogo")

    # 4. y un borrado normal sigue funcionando ------------------------------
    mixta = tempfile.mkdtemp(prefix="mixta_")
    for n in ("p.mkv", "q.mkv"):
        _video(os.path.join(mixta, n), cfg.ffmpeg)
    rid3 = c.anadir_raiz(mixta)
    catalogo.refrescar_raiz(rid3, mixta, usar_plex=False)
    dos = c.contar(rid3)
    os.remove(os.path.join(mixta, "q.mkv"))
    catalogo.refrescar_raiz(rid3, mixta, usar_plex=False)
    marca(dos == 2 and c.contar(rid3) == 1,
          f"borrar un fichero si lo retira del catalogo ({dos} -> {c.contar(rid3)})")

    print("-" * 70)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("Un disco apagado no vacia el catalogo, y una carpeta que si se vacio")
    print("de verdad se limpia igual que siempre.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
