# -*- coding: utf-8 -*-
"""Prueba de las comprobaciones que protegen el audio.

La verificacion se relajo dos veces (los avisos del multiplexor y la etiqueta
'und') porque estaba tirando codificaciones buenas. Cada vez que se afloja algo
que protege ficheros hay que demostrar que sigue cazando lo que importa, y eso
es lo que hace este fichero: construye casos rotos a proposito y exige que fallen.

    python prueba_verificacion.py
"""
from __future__ import annotations

import os
import shutil
import subprocess
import sys
import tempfile

from nucleo import verificar
from nucleo.config import config

DUR = 6


def _ff(*args: str) -> None:
    cfg = config()
    p = subprocess.run([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y", *args],
                       capture_output=True, text=True, errors="replace")
    if p.returncode != 0:
        raise RuntimeError(p.stderr[-400:])


def base(destino: str, idiomas: list[str]) -> str:
    """Un video con una pista de audio ESTEREO por idioma pedido.

    El video va a x264 CRF 16 a proposito: asi el HEVC de despues sale mas
    pequeño de verdad y la comprobacion de tamaño no enturbia estas pruebas,
    que van de audio.
    """
    args = ["-f", "lavfi", "-i", f"testsrc=size=320x240:rate=24:duration={DUR}"]
    for i, _ in enumerate(idiomas):
        # sine= es mono; hay que pedir estereo explicitamente o -ac 1 no cambia nada
        args += ["-f", "lavfi",
                 "-i", f"sine=frequency={300 + i * 120}:duration={DUR},"
                       f"aformat=channel_layouts=stereo"]
    args += ["-map", "0:v"]
    for i in range(len(idiomas)):
        args += ["-map", f"{i + 1}:a"]
    args += ["-c:v", "libx264", "-crf", "16", "-c:a", "aac", "-shortest"]
    for i, idi in enumerate(idiomas):
        args += [f"-metadata:s:a:{i}", f"language={idi}"]
    _ff(*args, destino)
    return destino


def idioma_en_mayusculas(destino: str) -> str:
    """Un MKV con el idioma SOLO en el bloque Tags, escrito 'LANGUAGE'.

    Es lo que traen los ficheros de otros programas: el elemento Language de la
    pista se queda en 'und' y el idioma de verdad va en una etiqueta del bloque
    Tags, que Matroska nombra en mayusculas. ffprobe las devuelve tal cual, y
    como el diccionario de metadatos de ffmpeg no distingue mayusculas, la
    mayuscula pisa a la minuscula y en el original solo queda 'LANGUAGE'.

    ffmpeg no sabe escribir esto —su multiplexor recoge cualquier caja de
    'language' y la devuelve al elemento de la pista—, asi que se fabrica
    poniendo un nombre de etiqueta postizo de los mismos ocho caracteres y
    cambiandolo despues en el fichero: EBML lleva la longitud delante, y al no
    variar no hay que tocar ningun tamaño.
    """
    intermedio = destino + ".tmp.mkv"
    base(intermedio, ["und"])
    _ff("-i", intermedio, "-map", "0", "-c", "copy",
        "-metadata:s:a:0", "XLANGUAG=eng", destino)
    os.remove(intermedio)
    crudo = open(destino, "rb").read()
    if crudo.count(b"XLANGUAG") != 1:
        raise RuntimeError("no se pudo fabricar la etiqueta en mayusculas")
    open(destino, "wb").write(crudo.replace(b"XLANGUAG", b"LANGUAGE"))
    return destino


def recodifica(origen: str, destino: str, **opciones) -> str:
    """Simula lo que hace la app: video a HEVC, audio copiado."""
    args = ["-i", origen, "-map", "0:v:0"]
    if opciones.get("tirar_una_pista"):
        args += ["-map", "0:a:0"]
    else:
        args += ["-map", "0:a?"]
    args += ["-c:v", "libx265", "-crf", "32", "-preset", "ultrafast",
             "-x265-params", "log-level=error"]
    if opciones.get("recodificar_audio"):
        args += ["-c:a", "aac", "-ac", "1", "-b:a", "48k"]
    else:
        args += ["-c:a", "copy"]
    for i, idi in enumerate(opciones.get("reetiquetar", [])):
        args += [f"-metadata:s:a:{i}", f"language={idi}"]
    _ff(*args, destino)
    return destino


def main() -> int:  # noqa: C901
    cfg = config()
    tmp = tempfile.mkdtemp(prefix="verif_", dir=str(cfg.trabajo))
    fallos: list[str] = []

    def caso(nombre: str, original: str, nuevo: str, debe_pasar: bool,
             espera: str = "") -> None:
        v = verificar.verificar(original, nuevo)
        bien = v.pasa == debe_pasar
        motivo = "; ".join(f"{c.nombre}" for c in v.fallos) or "-"
        if bien and not debe_pasar and espera and espera not in motivo:
            bien = False
            motivo += f"  (esperaba que fallase por '{espera}')"
        print(f"  [{'ok' if bien else 'FALLO'}] {nombre:<44} "
              f"{'pasa' if v.pasa else 'suspende'}: {motivo[:48]}")
        if not bien:
            fallos.append(f"{nombre}: pasa={v.pasa}, esperaba {debe_pasar}. {motivo}")

    try:
        print("=" * 82)
        print("PRUEBA DE LAS COMPROBACIONES QUE PROTEGEN EL AUDIO")
        print("=" * 82)
        print("  (deben PASAR las inofensivas y SUSPENDER las que pierden audio)\n")

        # -- lo que debe pasar ------------------------------------------------
        dos = base(os.path.join(tmp, "dos.mkv"), ["spa", "eng"])
        caso("copia fiel de dos pistas",
             dos, recodifica(dos, os.path.join(tmp, "dos_ok.mkv")), True)

        # el caso de Kalebegiak: 'und' en MP4 -> sin etiqueta en MKV
        und = base(os.path.join(tmp, "und.mp4"), ["und"])
        caso("'und' que pierde la etiqueta al pasar a MKV",
             und, recodifica(und, os.path.join(tmp, "und_ok.mkv")), True)

        # el caso del Madrid - City: 'LANGUAGE' en el bloque Tags del original
        # contra 'language' en la pista del resultado. Mismo idioma, misma pista;
        # solo cambia la caja del nombre de la clave.
        mayus = idioma_en_mayusculas(os.path.join(tmp, "mayus.mkv"))
        caso("el idioma viene en 'LANGUAGE' (bloque Tags)",
             mayus, recodifica(mayus, os.path.join(tmp, "mayus_ok.mkv")), True)

        # una etiqueta que se degrada a indeterminada, con el audio intacto
        caso("etiqueta que se degrada a 'und' (audio intacto)",
             dos, recodifica(dos, os.path.join(tmp, "degradada.mkv"),
                             reetiquetar=["spa", "und"]), True)

        # -- lo que NO debe pasar ---------------------------------------------
        caso("se pierde una pista de audio entera",
             dos, recodifica(dos, os.path.join(tmp, "falta.mkv"),
                             tirar_una_pista=True), False, "numero de pistas")

        caso("de dos pistas se queda solo el ingles",
             dos, recodifica(dos, os.path.join(tmp, "sin_es.mkv"),
                             tirar_una_pista=True, reetiquetar=["eng"]),
             False, "numero de pistas")

        tres = base(os.path.join(tmp, "tres.mkv"), ["spa", "eng"])
        caso("el audio se recodifica y pierde canales",
             tres, recodifica(tres, os.path.join(tmp, "mono.mkv"),
                              recodificar_audio=True), False, "codec y canales")

        solo_es = base(os.path.join(tmp, "es.mkv"), ["spa"])
        otro = base(os.path.join(tmp, "en.mkv"), ["eng"])
        caso("el castellano se sustituye por ingles",
             solo_es, recodifica(otro, os.path.join(tmp, "cambiado.mkv")),
             False, "idiomas")

        # -- y el resto de la verificacion sigue viva -------------------------
        corto = os.path.join(tmp, "corto.mkv")
        _ff("-i", dos, "-t", "3", "-map", "0", "-c", "copy", corto)
        caso("el resultado dura la mitad", dos, corto, False, "duracion")

        pequeno = os.path.join(tmp, "chico.mkv")
        _ff("-i", dos, "-map", "0:v:0", "-map", "0:a?", "-vf", "scale=160:120",
            "-c:v", "libx265", "-crf", "30", "-preset", "ultrafast",
            "-x265-params", "log-level=error", "-c:a", "copy", pequeno)
        caso("el resultado baja de resolucion", dos, pequeno, False, "resolucion")

    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    print("\n" + "-" * 82)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("La verificacion deja pasar lo inofensivo y sigue parando todo lo que")
    print("pierde audio, acorta la pelicula o le baja la resolucion.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
