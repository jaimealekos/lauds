# -*- coding: utf-8 -*-
"""Prueba del camino peligroso: sustituir, papelera, restaurar y purgar.

Se hace con ficheros de usar y tirar generados al vuelo en Z:\\_prueba_kompressor,
NUNCA con una pelicula de verdad. Al terminar lo limpia todo.

    python prueba_sustitucion.py
"""
from __future__ import annotations

import os
import shutil
import subprocess
import sys
from pathlib import Path

from nucleo import reemplazo
from nucleo.bd import BaseJournal
from nucleo.config import config

CARPETA = "_prueba_kompressor"

def _raiz_de_pruebas() -> Path:
    """Carpeta de usar y tirar, dada de alta como raiz de verdad.

    Registrarla importa: la papelera se ancla a la raiz que contiene el fichero,
    asi que sin esto los originales de prueba acabarian en la papelera de la
    raiz del volumen y la prueba no estaria comprobando el camino real.
    """
    from nucleo.bd import BaseCatalogo
    from nucleo.config import config as _cfg
    raices = BaseCatalogo().raices()
    base = Path(raices[0]["ruta"]).anchor if raices else Path.cwd().anchor
    raiz = Path(base) / CARPETA
    raiz.mkdir(parents=True, exist_ok=True)
    BaseCatalogo().anadir_raiz(str(raiz), "pruebas")
    _ = _cfg()
    return raiz


def _quitar_raiz_de_pruebas(raiz: Path) -> None:
    from nucleo.bd import BaseCatalogo
    c = BaseCatalogo()
    for r in c.raices():
        if Path(r["ruta"]) == raiz:
            c.quitar_raiz(r["id"])



def genera(destino: Path, segundos: int, tam: str, tono: int) -> None:
    cfg = config()
    destino.parent.mkdir(parents=True, exist_ok=True)
    subprocess.run(
        [cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
         "-f", "lavfi", "-i", f"testsrc=size={tam}:rate=24:duration={segundos}",
         "-f", "lavfi", "-i", f"sine=frequency={tono}:duration={segundos}",
         "-c:v", "libx264", "-crf", "30", "-c:a", "aac", "-shortest", str(destino)],
        check=True, capture_output=True)


def main() -> int:
    cfg = config()
    raiz = _raiz_de_pruebas()
    peli = raiz / "Pelicula De Prueba (1999)"
    original = peli / "Pelicula De Prueba (1999).mp4"
    nuevo_local = config().trabajo / "prueba_nuevo.mkv"
    fallos = []

    print("=" * 72)
    print("PRUEBA DE SUSTITUCION, PAPELERA, RESTAURACION Y PURGA")
    print("=" * 72)
    print(f"  banco de pruebas: {raiz}")

    try:
        print("\n  generando ficheros de usar y tirar...")
        genera(original, 6, "320x240", 440)
        genera(nuevo_local, 6, "320x240", 660)
        tam_original = original.stat().st_size
        tam_codificado = nuevo_local.stat().st_size
        print(f"    original {original.name}  {tam_original} B")
        print(f"    nuevo    {nuevo_local.name}  {tam_codificado} B")

        j = BaseJournal()

        # ---- sustituir --------------------------------------------------
        print("\n  1. sustituir")
        r = reemplazo.sustituir(-9011, "Pelicula De Prueba", str(original),
                                str(nuevo_local), None, j)
        print(f"     ok={r.ok}  {r.mensaje}")
        if not r.ok:
            fallos.append(f"sustituir fallo: {r.mensaje}")
        else:
            destino = Path(r.destino)
            if destino.exists():
                print(f"     [ok] el nuevo esta en su sitio: {destino.name}")
            else:
                fallos.append("el nuevo no aparecio en la carpeta destino")
            # La ruta es la MISMA que la del original, extension incluida: eso es
            # lo que hace que Plex no lo tome por otra pelicula. Asi que ya no
            # vale mirar si el fichero existe —claro que existe—, hay que mirar
            # que lo que hay ahi sea el nuevo y no el viejo.
            if destino != original:
                fallos.append(f"el nuevo cambio de ruta: {destino}")
            elif original.stat().st_size != tam_codificado:
                fallos.append("en la ruta del original no quedo el codificado")
            else:
                print("     [ok] el nuevo ocupa la ruta exacta del original")
            pap = Path(r.papelera)
            if pap.exists():
                print(f"     [ok] el original espera en la papelera:")
                print(f"          {pap}")
                if CARPETA in str(pap):
                    print("     [ok] la papelera conserva la ruta relativa")
                else:
                    fallos.append("la papelera no conservo la ruta relativa")
            else:
                fallos.append("el original no llego a la papelera")
            provisionales = list(peli.glob("*.h265-nuevo*"))
            if provisionales:
                fallos.append(f"quedaron provisionales: {provisionales}")
            else:
                print("     [ok] no quedan ficheros provisionales")

        # ---- estado de la papelera --------------------------------------
        print("\n  2. la papelera lo sabe")
        # La ULTIMA, no la primera: papelera_viva() ordena por movido_en
        # ascendente, y el journal acumula filas de ejecuciones anteriores con
        # este mismo trabajo_id. Cogiendo vivas[0] se agarraba una de hace
        # semanas, con su ruta ya muerta, y la prueba fallaba culpando al codigo
        # en vez de a su propia basura. Pasaba solo cuando quedaban restos, que
        # es la peor clase de prueba: la que falla los martes.
        vivas = [e for e in j.papelera_viva() if e["trabajo_id"] == -9011][-1:]
        if vivas:
            e = vivas[0]
            print(f"     [ok] anotada: {e['titulo']} ({e['tamano']} B)")
        else:
            fallos.append("la papelera no quedo anotada en el journal")

        # ---- restaurar ---------------------------------------------------
        # El codificado ocupa la ruta exacta del original, asi que restaurar
        # tiene que pasarle por encima. No se hace sin que te lo pidan: primero
        # se comprueba que a secas se niega, y luego que con el permiso va.
        if vivas:
            print("\n  3. restaurar")
            estorbo = reemplazo.estorba_al_deshacer(vivas[0])
            if estorbo is None:
                fallos.append("no vio el codificado ocupando el sitio")
            else:
                print(f"     [ok] avisa de que estorba {estorbo.name}")

            ok, msg = reemplazo.deshacer(vivas[0])
            if ok:
                fallos.append("borro el codificado sin que nadie se lo pidiera")
            else:
                print(f"     [ok] a secas se niega: {msg[:64]}")

            ok, msg = reemplazo.deshacer(vivas[0], retirar_codificado=True)
            print(f"     ok={ok}  {msg}")
            if ok and original.exists() and original.stat().st_size == tam_original:
                print("     [ok] el original volvio entero a su sitio")
                j.marcar_purgado([vivas[0]["id"]])
            else:
                fallos.append("la restauracion no dejo el original como estaba")

        # ---- purgar ------------------------------------------------------
        print("\n  4. sustituir otra vez y purgar de verdad")
        genera(nuevo_local, 6, "320x240", 880)
        r2 = reemplazo.sustituir(-9012, "Pelicula De Prueba", str(original),
                                 str(nuevo_local), None, j)
        vivas2 = [e for e in j.papelera_viva() if e["trabajo_id"] == -9012][-1:]
        if r2.ok and vivas2:
            n, bytes_, errores = reemplazo.purgar(vivas2, j)
            print(f"     purgados {n}, {bytes_} B recuperados, errores: {errores}")
            if Path(r2.papelera).exists():
                fallos.append("la purga no borro el fichero")
            else:
                print("     [ok] el fichero de la papelera ya no existe")
            if [e for e in j.papelera_viva() if e["trabajo_id"] == -9012]:
                fallos.append("la purga no lo marco en el journal")
            else:
                print("     [ok] el journal lo da por purgado")
        else:
            fallos.append("no pude preparar la prueba de purga")

        # ---- 5. no destruir ficheros ajenos ------------------------------
        # El nuevo se queda con la ruta EXACTA del original, extension incluida.
        # Antes se le ponia la extension del codificado ('Con Gemelo.mp4' ->
        # 'Con Gemelo.mkv'), y ese nombre podia ser el de otro fichero del
        # usuario: primero esta rama lo borraba, y luego se nego a seguir. Ahora
        # no se estrena ningun nombre, asi que se sustituye con normalidad y el
        # vecino ni se entera. Lo que se comprueba es justo eso.
        print("\n  5. un fichero ajeno con el mismo nombre base")
        peli2 = raiz / "Con Gemelo"
        original2 = peli2 / "Con Gemelo.mp4"
        ajeno = peli2 / "Con Gemelo.mkv"
        genera(original2, 5, "320x240", 500)
        genera(ajeno, 9, "320x240", 700)
        huella = ajeno.stat().st_size
        genera(nuevo_local, 5, "320x240", 900)
        tam_nuevo = nuevo_local.stat().st_size
        r3 = reemplazo.sustituir(-9013, "Con Gemelo", str(original2),
                                 str(nuevo_local), None, j)
        print(f"     ok={r3.ok}  {r3.mensaje[:66]}")
        if not r3.ok:
            fallos.append(f"no sustituyo teniendo un vecino inocente al lado: "
                          f"{r3.mensaje}")
        if not ajeno.exists() or ajeno.stat().st_size != huella:
            fallos.append("DESTRUYO el fichero ajeno")
        else:
            print("     [ok] el fichero ajeno sigue intacto")
        if r3.destino != str(original2):
            fallos.append(f"cambio la ruta del original: {r3.destino}")
        elif original2.stat().st_size != tam_nuevo:
            fallos.append("la ruta es la de siempre pero el contenido no es el nuevo")
        else:
            print("     [ok] el nuevo ocupa la ruta exacta del viejo, con su .mp4")

        # ---- 6. no pisar el subtitulo del usuario ------------------------
        print("\n  6. un .srt que ya existe en el destino")
        peli3 = raiz / "Con Subtitulo"
        original3 = peli3 / "Con Subtitulo.mkv"
        genera(original3, 5, "320x240", 520)
        srt_usuario = peli3 / "Con Subtitulo.srt"
        srt_usuario.write_text("1\n00:00:01,000 --> 00:00:02,000\nel del usuario\n",
                               encoding="utf-8")
        huella_srt = srt_usuario.read_text(encoding="utf-8")
        srt_nuestro = config().trabajo / "prueba_nuestro.srt"
        srt_nuestro.write_text("1\n00:00:01,000 --> 00:00:02,000\nel nuestro\n",
                               encoding="utf-8")
        genera(nuevo_local, 5, "320x240", 950)
        r4 = reemplazo.sustituir(-9014, "Con Subtitulo", str(original3),
                                 str(nuevo_local), str(srt_nuestro), j)
        if not r4.ok:
            fallos.append(f"la sustitucion con srt fallo: {r4.mensaje}")
        elif srt_usuario.read_text(encoding="utf-8") != huella_srt:
            fallos.append("PISO el subtitulo del usuario")
        else:
            print("     [ok] sustituyo el video y respeto el .srt que ya estaba")
        srt_nuestro.unlink(missing_ok=True)

    finally:
        print("\n  limpiando el banco de pruebas...")
        papelera_prueba = reemplazo.carpeta_papelera(str(raiz / "x.mkv"))
        shutil.rmtree(papelera_prueba, ignore_errors=True)
        shutil.rmtree(raiz, ignore_errors=True)
        _quitar_raiz_de_pruebas(raiz)
        for f in (nuevo_local,):
            if f.exists():
                f.unlink()
        try:
            j = BaseJournal()
            with j.con:
                marcas = "(-9011,-9012,-9013,-9014)"
            j.con.execute(f"DELETE FROM papelera WHERE trabajo_id IN {marcas}")
            j.con.execute(f"DELETE FROM eventos WHERE trabajo_id IN {marcas}")
            j.con.execute(f"DELETE FROM trabajos WHERE id IN {marcas}")
        except Exception:  # noqa: BLE001
            pass
        print(f"     borrado {raiz}")

    print("\n" + "-" * 72)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("Todo correcto: sustituye, guarda, restaura y purga como debe.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
