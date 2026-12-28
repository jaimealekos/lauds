# -*- coding: utf-8 -*-
"""Prueba del lanzador de ffmpeg con progreso.

El caso que importa es el interbloqueo de tuberias: si stderr fuese una tuberia
y aqui solo se leyera stdout, ffmpeg se bloquearia al llenarla (~64 KB) y el
bucle esperaria para siempre. Colgo una pelicula nueve horas y media.

Se reproduce pidiendo a ffmpeg que hable por stderr mucho mas de lo que cabe en
un bufer, y exigiendo que aun asi termine.

    python prueba_ffmpeg.py
"""
from __future__ import annotations

import os
import shutil
import sys
import tempfile
import threading
import time

from nucleo import codificar, ffmpeg
from nucleo.config import config

LIMITE = 120  # segundos: de sobra para 6 s de video, imposible si se bloquea


def main() -> int:  # noqa: C901
    cfg = config()
    tmp = tempfile.mkdtemp(prefix="ffmpeg_", dir=str(cfg.trabajo))
    fallos: list[str] = []

    print("=" * 76)
    print("PRUEBA DEL LANZADOR CON PROGRESO")
    print("=" * 76)

    err_previos = {f for f in os.listdir(str(cfg.trabajo)) if f.endswith(".err")}

    try:
        origen = os.path.join(tmp, "origen.mkv")
        ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                         "-f", "lavfi",
                         "-i", "testsrc=size=320x240:rate=24:duration=6",
                         "-c:v", "libx264", "-crf", "28", origen], timeout=180)

        # --- 1. caso normal, con progreso ---------------------------------
        avances: list[float] = []
        destino = os.path.join(tmp, "normal.mkv")
        ffmpeg.codificar_video(origen, destino, 28, "ultrafast", solo_video=True,
                               duracion=6,
                               progreso=lambda f, _fps: avances.append(f))
        ok = os.path.exists(destino) and os.path.getsize(destino) > 0
        print(f"  [{'ok' if ok else 'FALLO'}] codifica y avisa del progreso "
              f"({len(avances)} avisos, hasta {max(avances or [0]) * 100:.0f} %)")
        if not ok:
            fallos.append("la codificacion normal no produjo fichero")
        if not avances:
            fallos.append("no llego ningun aviso de progreso")

        # --- 2. el interbloqueo -------------------------------------------
        # -loglevel trace al final gana sobre el que pone la funcion, asi que
        # ffmpeg escupe cientos de KB por stderr mientras codifica.
        # una fuente mas larga: con 6 s salen ~76 KB, que pasan del bufer pero
        # por muy poco. Con 40 s el margen es de casi diez veces y la prueba no
        # depende de que la version de ffmpeg hable mas o menos.
        ruidosa = os.path.join(tmp, "ruidosa_origen.mkv")
        ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                         "-f", "lavfi",
                         "-i", "testsrc=size=320x240:rate=24:duration=40",
                         "-c:v", "libx264", "-crf", "28", ruidosa], timeout=300)

        print("\n  comprobando primero que la avalancha es de verdad")
        prueba_err = os.path.join(tmp, "medida.err")
        with open(prueba_err, "w", encoding="utf-8") as fh:
            import subprocess
            subprocess.run(
                [cfg.ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "trace",
                 "-y", "-i", ruidosa, "-map", "0:v:0", "-an", "-sn",
                 "-c:v", "libx264", "-crf", "30", "-preset", "ultrafast",
                 os.path.join(tmp, "medida.mkv")],
                stdout=subprocess.DEVNULL, stderr=fh)
        volumen = os.path.getsize(prueba_err)
        basta = volumen > 65536
        print(f"  [{'ok' if basta else 'FALLO'}] genera {volumen / 1024:.0f} KB por "
              f"stderr (el bufer de la tuberia son ~64 KB)")
        if not basta:
            fallos.append(f"la prueba no satura la tuberia: solo {volumen} bytes, "
                          f"asi que no demuestra nada")

        print(f"\n  ahora con el lanzador de la app (limite {LIMITE} s)...")
        destino2 = os.path.join(tmp, "ruidoso.mkv")
        salida: dict = {}

        def ruidoso() -> None:
            try:
                t0 = time.time()
                err = ffmpeg._lanzar_con_progreso(
                    [cfg.ffmpeg, "-y", "-i", ruidosa, "-map", "0:v:0", "-an", "-sn",
                     "-c:v", "libx264", "-crf", "30", "-preset", "ultrafast",
                     "-loglevel", "trace", destino2],
                    40.0, None, None, "prueba de avalancha")
                salida["err"] = err
                salida["segundos"] = time.time() - t0
            except Exception as e:  # noqa: BLE001
                salida["excepcion"] = f"{type(e).__name__}: {e}"

        hilo = threading.Thread(target=ruidoso, daemon=True)
        hilo.start()
        hilo.join(LIMITE)

        if hilo.is_alive():
            print(f"  [FALLO] sigue colgado despues de {LIMITE} s: el interbloqueo "
                  f"esta ahi")
            fallos.append("interbloqueo: no termino con stderr saturado")
        elif "excepcion" in salida:
            print(f"  [FALLO] {salida['excepcion']}")
            fallos.append(salida["excepcion"])
        else:
            err = salida.get("err", "")
            hecho = os.path.exists(destino2) and os.path.getsize(destino2) > 0
            print(f"  [{'ok' if hecho else 'FALLO'}] termino en "
                  f"{salida['segundos']:.1f} s con el fichero hecho")
            print(f"  [ok] devolvio la cola del registro ({len(err)} letras, "
                  f"acotada a 8000)")
            if not hecho:
                fallos.append("no genero el fichero con stderr saturado")
            if len(err) > 8200:
                fallos.append(f"la cola del registro no se acoto: {len(err)}")

        # --- 3. no deja restos --------------------------------------------
        # Solo los .err que aparezcan DURANTE la prueba. El area de trabajo es
        # compartida: si la app esta codificando en otra ventana, su registro
        # abierto esta ahi y contarlo daba un FALLO que no lo era, mandando a
        # buscar una fuga inexistente.
        restos = [f for f in os.listdir(str(cfg.trabajo))
                  if f.endswith(".err") and f not in err_previos]
        print(f"  [{'ok' if not restos else 'FALLO'}] no deja registros sueltos "
              f"en el area de trabajo")
        if restos:
            fallos.append(f"quedaron ficheros .err: {restos[:3]}")

        # --- 4. la cancelacion sigue funcionando ---------------------------
        print("\n  probando la cancelacion")
        largo = os.path.join(tmp, "largo.mkv")
        ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                         "-f", "lavfi",
                         "-i", "testsrc=size=640x480:rate=24:duration=90",
                         "-c:v", "libx264", "-crf", "28", largo], timeout=600)
        cancelado = {"si": False}

        def cancelar() -> bool:
            cancelado["si"] = True
            return True

        t0 = time.time()
        try:
            ffmpeg.codificar_video(largo, os.path.join(tmp, "cancelado.mkv"), 22,
                                   "veryslow", solo_video=True, duracion=90,
                                   cancelar=cancelar)
            print("  [FALLO] no lanzo CancelarCodificacion")
            fallos.append("la cancelacion no interrumpio la codificacion")
        except ffmpeg.CancelarCodificacion:
            print(f"  [ok] cancelada en {time.time() - t0:.1f} s")

        # --- 5. subtitulos: copiar lo que el contenedor admita, convertir lo
        #        que no. Un MP4 con mov_text tumbaba la codificacion entera, y
        #        encima despues de la sonda, que va en solo_video y no se entera.
        print("\n  probando el mapeo de subtitulos")
        srt = os.path.join(tmp, "dialogo.srt")
        with open(srt, "w", encoding="utf-8") as fh:
            fh.write("1\n00:00:00,500 --> 00:00:02,500\nHola que tal\n\n")

        def _con_subtitulo(nombre: str, codec_sub: str) -> str:
            ruta = os.path.join(tmp, nombre)
            ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                             "-f", "lavfi",
                             "-i", "testsrc=size=320x240:rate=24:duration=4",
                             "-f", "lavfi", "-i", "sine=duration=4",
                             "-i", srt,
                             "-map", "0:v", "-map", "1:a", "-map", "2:s",
                             "-c:v", "libx264", "-crf", "30", "-c:a", "aac",
                             "-c:s", codec_sub, ruta], timeout=180)
            return ruta

        # 5a. un MP4 se queda en MP4, asi que su mov_text se copia tal cual
        origen_mp4 = _con_subtitulo("con_movtext.mp4", "mov_text")
        destino_mp4 = os.path.join(tmp, "de_mp4.mp4")
        try:
            ffmpeg.codificar_video(origen_mp4, destino_mp4, 30, "ultrafast",
                                   solo_video=False, duracion=4)
            a = ffmpeg.analizar(destino_mp4)
            salida = [p.codec for p in a.subtitulos]
            ok = salida == ["mov_text"] and a.codec_video.lower() == "hevc"
            print(f"  [{'ok' if ok else 'FALLO'}] MP4 con mov_text -> "
                  f"{a.contenedor} con {salida or 'nada'}")
            if not ok:
                fallos.append(f"el MP4 no se resolvio como MP4+mov_text: {salida}")
        except ffmpeg.FalloFfmpeg as e:
            print(f"  [FALLO] la codificacion murio: {e}")
            fallos.append(f"un MP4 con mov_text tumba la codificacion: {e}")

        # 5a-bis. y si ese mismo mov_text tuviera que ir a Matroska, que no cabe,
        #         se convierte en vez de tumbar la codificacion. Ya no pasa por
        #         el camino de arriba, pero la red sigue puesta y hay que mirarla.
        plan = ffmpeg._plan_subtitulos(origen_mp4, "mkv")
        ok = "srt" in plan and "copy" not in plan
        print(f"  [{'ok' if ok else 'FALLO'}] mov_text hacia Matroska se convierte: "
              f"{' '.join(plan)}")
        if not ok:
            fallos.append(f"el plan para mov_text->mkv no convierte: {plan}")

        # 5b. y lo que si cabe se copia. Que siga siendo ASS y no subrip es la
        #     prueba de que se copio: convertirlo lo habria aplanado a texto.
        origen_ass = _con_subtitulo("con_ass.mkv", "ass")
        destino_ass = os.path.join(tmp, "de_mkv.mkv")
        try:
            ffmpeg.codificar_video(origen_ass, destino_ass, 30, "ultrafast",
                                   solo_video=False, duracion=4)
            salida = [p.codec for p in ffmpeg.analizar(destino_ass).subtitulos]
            ok = salida == ["ass"]
            print(f"  [{'ok' if ok else 'FALLO'}] ASS de un MKV -> "
                  f"{salida or 'nada'}, sin aplanar")
            if not ok:
                fallos.append(f"el ASS no se copio tal cual: {salida}")
        except ffmpeg.FalloFfmpeg as e:
            print(f"  [FALLO] la codificacion murio: {e}")
            fallos.append(f"un MKV con ASS tumba la codificacion: {e}")

        # 5b-bis. lo que NO se puede convertir se queda fuera, y se dice antes
        #         de codificar. El teletexto de una grabacion de TDT no entra en
        #         el codificador de srt: ffmpeg moria en el fotograma cero
        #         dejando un fichero de cero bytes, y una pelicula se abandonaba
        #         en tres segundos sin que nadie supiera por que.
        casos = [
            ("subrip", "mkv", "copy"), ("ass", "mkv", "copy"),
            ("mov_text", "mkv", "srt"), ("subrip", "mp4", "mov_text"),
            ("dvb_teletext", "mkv", None), ("dvb_teletext", "mp4", None),
            ("hdmv_pgs_subtitle", "mp4", None), ("loquesea_raro", "mkv", None),
        ]
        malos = [(c, f, esp, ffmpeg.destino_de_subtitulo(c, f))
                 for c, f, esp in casos
                 if ffmpeg.destino_de_subtitulo(c, f) != esp]
        print(f"  [{'ok' if not malos else 'FALLO'}] cada codec de subtitulo va "
              f"a donde debe ({len(casos)} casos)")
        for c, f, esp, dio in malos:
            print(f"        {c} -> {f}: esperaba {esp!r} y dio {dio!r}")
            fallos.append(f"subtitulo {c}->{f}: {dio!r} en vez de {esp!r}")

        # y que el aviso previo los enumere, que es lo que evita el gasto
        # un ASS SI se convierte a mov_text, asi que no se pierde ninguno
        pierde = ffmpeg.subtitulos_que_se_pierden(origen_ass, "mp4")
        ok = not pierde
        print(f"  [{'ok' if ok else 'FALLO'}] un ASS hacia MP4 no se da por "
              f"perdido: {[p.codec for p in pierde] or 'ninguno'}")
        if not ok:
            fallos.append(f"da por perdido un ASS que si se convierte: {pierde}")

        # --- 6. una codificacion que engorda se corta en seco ---------------
        #     Dos peliculas de grano grueso se pasaron horas codificando para
        #     acabar MAS grandes que el original y ser rechazadas por tamaño.
        #     Pasado el tamaño del original ya no hay nada que ahorrar.
        print("\n  probando el corte por tamaño")
        gordo = os.path.join(tmp, "gordo.mkv")
        t0 = time.time()
        try:
            ffmpeg.codificar_video(origen_ass, gordo, 30, "ultrafast",
                                   solo_video=False, duracion=4,
                                   tope_bytes=1024)      # 1 KB: se pasa enseguida
            corto, detalle = False, "termino sin cortar"
        except ffmpeg.SeHaceMasGrande as e:
            corto, detalle = True, str(e)[:70]
        except ffmpeg.FalloFfmpeg as e:
            corto, detalle = False, f"murio con otro error: {e}"
        print(f"  [{'ok' if corto else 'FALLO'}] cortada en {time.time() - t0:.1f} s: "
              f"{detalle}")
        if not corto:
            fallos.append(f"no corto la codificacion que engorda: {detalle}")

        # y sin tope no se corta nada: la red no puede estorbar a lo normal
        normal = os.path.join(tmp, "normal.mkv")
        try:
            ffmpeg.codificar_video(origen_ass, normal, 30, "ultrafast",
                                   solo_video=False, duracion=4, tope_bytes=0)
            ok = os.path.exists(normal) and os.path.getsize(normal) > 0
            detalle = f"{os.path.getsize(normal)} bytes"
        except ffmpeg.FalloFfmpeg as e:
            ok, detalle = False, str(e)[:70]
        print(f"  [{'ok' if ok else 'FALLO'}] sin tope, una codificacion normal "
              f"termina: {detalle}")
        if not ok:
            fallos.append(f"el tope estorba a una codificacion normal: {detalle}")

        # --- 7. enderezar un fichero con las marcas de tiempo rotas ---------
        print("\n  probando el enderezado de marcas de tiempo")

        # 7a. una pelicula sana NO se toca. Es lo que mas importa de todo esto:
        #     el detector se ejecuta en TODAS, y un falso positivo pondria a
        #     enderezar peliculas que estan perfectas.
        sanas = [origen_ass, origen_mp4, largo]
        falsos = [os.path.basename(f) for f in sanas if ffmpeg.marcas_rotas(f, 3.0)]
        print(f"  [{'ok' if not falsos else 'FALLO'}] no da por rotas las sanas "
              f"({len(sanas)} miradas)")
        if falsos:
            fallos.append(f"da por rotas peliculas sanas: {falsos}")

        # 7b. enderezar copia el contenido tal cual: ni un fotograma se
        #     recodifica ni el audio se remuestrea, o la verificacion —que
        #     compara codec y canales— dejaria de significar nada.
        derecho = os.path.join(tmp, "enderezado.mkv")
        try:
            ffmpeg.remuxar_normalizando(origen_ass, derecho)
            antes, despues = ffmpeg.analizar(origen_ass), ffmpeg.analizar(derecho)
            iguales = (
                [(p.codec, p.canales) for p in antes.audio]
                == [(p.codec, p.canales) for p in despues.audio]
                and antes.codec_video == despues.codec_video
                and abs(antes.duracion - despues.duracion) < 0.5)
            print(f"  [{'ok' if iguales else 'FALLO'}] enderezar no toca el "
                  f"contenido: video {despues.codec_video}, audio "
                  f"{[(p.codec, p.canales) for p in despues.audio]}, "
                  f"{despues.duracion:.1f} s")
            if not iguales:
                fallos.append(f"el enderezado altero el contenido: "
                              f"{antes.codec_video}/{[(p.codec, p.canales) for p in antes.audio]}"
                              f" -> {despues.codec_video}/"
                              f"{[(p.codec, p.canales) for p in despues.audio]}")
        except ffmpeg.FalloFfmpeg as e:
            print(f"  [FALLO] el enderezado murio: {e}")
            fallos.append(f"el enderezado murio: {e}")

        # 7c. y lo que puede romperse sin que se note: al codificar desde el
        #     intermedio, el CONTENEDOR lo sigue decidiendo el original. Un MP4
        #     que hubiera que enderezar se lee de un Matroska provisional, y sin
        #     `referencia` acabaria siendo Matroska: adios al MP4 que Plex sirve
        #     tal cual.
        puente = os.path.join(tmp, "puente.mkv")
        salida_mp4 = os.path.join(tmp, "vuelve_a_mp4.mp4")
        try:
            ffmpeg.remuxar_normalizando(origen_mp4, puente)
            ffmpeg.codificar_video(puente, salida_mp4, 30, "ultrafast",
                                   solo_video=False, duracion=4,
                                   referencia=origen_mp4)
            dentro = ffmpeg.analizar(salida_mp4).contenedor
            ok = "mp4" in dentro or "mov" in dentro
            print(f"  [{'ok' if ok else 'FALLO'}] un MP4 enderezado sigue "
                  f"saliendo MP4: lleva dentro «{dentro}»")
            if not ok:
                fallos.append(f"el enderezado cambio el contenedor a {dentro}")
        except ffmpeg.FalloFfmpeg as e:
            print(f"  [FALLO] no se pudo codificar desde el intermedio: {e}")
            fallos.append(f"codificar desde el enderezado murio: {e}")

        # 5c. la extension del original se conserva SIEMPRE, aunque mienta: un
        #     .avi sale llamandose .avi y siendo Matroska por dentro. Es lo que
        #     hace que Plex vea la misma ruta y no pierda caratula ni titulo.
        print("\n  probando que la extension del original se conserva")
        origen_avi = os.path.join(tmp, "vieja.avi")
        ffmpeg.ejecutar([cfg.ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
                         "-f", "lavfi",
                         "-i", "testsrc=size=320x240:rate=24:duration=4",
                         "-f", "lavfi", "-i", "sine=duration=4",
                         "-c:v", "libx264", "-crf", "30", "-c:a", "mp3",
                         origen_avi], timeout=180)

        provisional = codificar.destino_provisional(99999, "prueba avi", origen_avi)
        ok = provisional.suffix == ".avi"
        print(f"  [{'ok' if ok else 'FALLO'}] el codificado se llamaria "
              f"«{provisional.name}»")
        if not ok:
            fallos.append(f"perdio la extension del original: {provisional.name}")
        shutil.rmtree(provisional.parent, ignore_errors=True)

        destino_avi = os.path.join(tmp, "nueva.avi")
        try:
            ffmpeg.codificar_video(origen_avi, destino_avi, 30, "ultrafast",
                                   solo_video=False, duracion=4)
            a = ffmpeg.analizar(destino_avi)
            ok = a.contenedor == "matroska" and a.codec_video.lower() == "hevc"
            print(f"  [{'ok' if ok else 'FALLO'}] «nueva.avi» lleva dentro "
                  f"{a.contenedor}/{a.codec_video}, no AVI")
            if not ok:
                fallos.append(f"el .avi no se muxeo como matroska: "
                              f"{a.contenedor}/{a.codec_video}")
        except ffmpeg.FalloFfmpeg as e:
            print(f"  [FALLO] la codificacion murio: {e}")
            fallos.append(f"un .avi tumba la codificacion: {e}")

        # --- 6. el fallo tiene que decir POR QUE ---------------------------
        # "ffmpeg devolvio 1" a secas no deja arreglar nada.
        print("\n  probando que un fallo explica su motivo")
        try:
            ffmpeg.codificar_video(os.path.join(tmp, "no_existe.mkv"),
                                   os.path.join(tmp, "nada.mkv"), 30, "ultrafast",
                                   solo_video=True, duracion=1)
            print("  [FALLO] no lanzo FalloFfmpeg con un origen inexistente")
            fallos.append("codificar un origen inexistente no fallo")
        except ffmpeg.FalloFfmpeg as e:
            ok = " -- " in str(e)
            print(f"  [{'ok' if ok else 'FALLO'}] {str(e)[:96]}")
            if not ok:
                fallos.append(f"el mensaje no lleva el motivo: {e}")

    finally:
        shutil.rmtree(tmp, ignore_errors=True)

    print("\n" + "-" * 76)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("El lanzador aguanta una avalancha por stderr sin bloquearse, acota lo")
    print("que devuelve, no deja restos y sigue obedeciendo a la cancelacion.")
    print("Los subtitulos llegan al contenedor de salida, copiados si caben y")
    print("convertidos si no, y un fallo de ffmpeg dice por que fallo.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
