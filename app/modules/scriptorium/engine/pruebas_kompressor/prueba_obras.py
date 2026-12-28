# -*- coding: utf-8 -*-
"""Prueba del agrupado por obra sobre las formas de carpeta que existen de verdad.

Los casos salen de carpetas reales, que no se parecen entre si: series con
carpeta de temporada, anime sin ella, documentales de un fichero por carpeta,
episodios numerados sin marca S/E, y ficheros sueltos en la raiz.

    python prueba_obras.py
"""
from __future__ import annotations

import os
import sys

from nucleo.obras import derivar, etiqueta

# (raiz, ruta, obra esperada, temporada, episodio)
CASOS = [
    # series con carpeta de temporada, con y sin el nombre delante
    (r"Y:\SERIES", r"Y:\SERIES\1923\1923 T1\1923.S01E01.1080p.mp4",
     "1923", 1, 1),
    (r"Y:\SERIES", r"Y:\SERIES\Gigantes\Temporada 2\Gigantes 2x03.mkv",
     "Gigantes", 2, 3),
    (r"Y:\SERIES", r"Y:\SERIES\Dark\Dark S02\Dark.S02E05.mkv",
     "Dark", 2, 5),
    # anime: sin carpeta de temporada, y con numeros en el TITULO
    (r"Y:\ANIME", r"Y:\ANIME\3X3 EYES\3x3 Eyes Ep 01.mkv",
     "3X3 EYES", None, 1),
    (r"Y:\ANIME", r"Y:\ANIME\COWBOY BEBOP\Cowboy Bebop Ep 05.mkv",
     "COWBOY BEBOP", None, 5),
    # documental de un solo fichero: es una obra de un episodio
    (r"Y:\DOCUS", r"Y:\DOCUS\20 Days In Mariupol (2023)\20 Days In Mariupol (2023).mp4",
     "20 Days In Mariupol (2023)", None, None),
    # episodios numerados sin marca S/E
    (r"Y:\DOCUS-EPS", r"Y:\DOCUS-EPS\11M EL PRINCIPIO (2022)\01 - Tres dias.mp4",
     "11M EL PRINCIPIO (2022)", None, 1),
    # sueltos en la raiz: cada uno es su propia obra
    (r"Y:\FUTBOL", r"Y:\FUTBOL\1960.05.18 - UCL (Final) - Madrid 7-3.mp4",
     "1960.05.18 - UCL (Final) - Madrid 7-3", None, None),
    # peliculas en arbol profundo
    (r"Z:\PELIS", r"Z:\PELIS\NONESP\1952\Ikiru (1952)\Ikiru.mkv",
     "Ikiru (1952)", None, None),
    # trampas: nombres que TERMINAN en numero pero no son temporadas
    (r"Z:\PELIS", r"Z:\PELIS\Blade Runner 2049\Blade Runner 2049.mkv",
     "Blade Runner 2049", None, None),
    (r"Z:\PELIS", r"Z:\PELIS\Rocky 3\Rocky 3.mkv", "Rocky 3", None, None),
    (r"Z:\PELIS", r"Z:\PELIS\Gigantes 2\Gigantes 2.mkv", "Gigantes 2", None, None),
]


def main() -> int:
    fallos = []
    print("=" * 88)
    print("AGRUPADO POR OBRA")
    print("=" * 88)
    print(f"  {'obra deducida':<34}{'T':>3}{'E':>4}   {'esperado':<30}")
    print("-" * 88)
    for raiz, ruta, obra_ok, t_ok, e_ok in CASOS:
        obra, t, e = derivar(ruta, raiz)
        bien = (obra == obra_ok and t == t_ok and e == e_ok)
        print(f"  [{'ok' if bien else 'NO'}] {obra[:31]:<31}"
              f"{(t if t is not None else '-'):>3}{(e if e is not None else '-'):>4}"
              f"   {obra_ok[:28]:<30}")
        if not bien:
            fallos.append(f"{ruta}\n        salio ({obra!r},{t},{e}) "
                          f"esperaba ({obra_ok!r},{t_ok},{e_ok})")

    print("\n  como se ve en la cola (tiene que entenderse leido solo):")
    for raiz, ruta, *_ in CASOS[:6]:
        obra, t, e = derivar(ruta, raiz)
        print(f"     {etiqueta(obra, t, e)}")

    fallos += herencia_de_crf()

    print("\n" + "-" * 88)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("Las formas de carpeta reales se agrupan bien, los numeros del titulo")
    print("no se confunden con la numeracion, y el CRF se hereda entre episodios")
    print("de la misma obra sin heredarlo de quien no debe.")
    return 0


def herencia_de_crf() -> list[str]:
    """El CRF de un episodio sirve de primer intento para sus hermanos.

    Lo caro de una serie es sondear 200 veces lo mismo. Pero heredar a ciegas
    seria regalar la calidad, asi que aqui solo se comprueba de QUIEN se hereda;
    que el valor heredado se verifica en el fichero antes de aceptarlo lo prueba
    la sonda, no esta funcion.
    """
    import tempfile
    os.environ["LOCALAPPDATA"] = tempfile.mkdtemp(prefix="kompressor_obras_")
    from nucleo import bd, sonda
    from nucleo.config import recargar
    recargar()

    j = bd.BaseJournal()
    V = sonda.VERSION_SONDA
    a, b, c = j.encolar_muchas([
        {"ruta_local": r"Y:\SERIES\Fringe\T1\e01.mkv", "titulo": "e01",
         "obra": "Fringe", "tamano": 2**30},
        {"ruta_local": r"Y:\SERIES\Fringe\T1\e02.mkv", "titulo": "e02",
         "obra": "Fringe", "tamano": 2**30},
        {"ruta_local": r"Z:\PELIS\Solaris\Solaris.mkv", "titulo": "Solaris",
         "obra": "Solaris", "tamano": 2**30},
    ])

    casos = []
    casos.append(("sin nadie delante, nada que heredar",
                  j.crf_de_obra("Fringe", b, V), None))
    j.actualizar(a, crf=24, vmaf=94.0, version_sonda=V, estado="verificado")
    casos.append(("el e02 hereda del e01", j.crf_de_obra("Fringe", b, V), 24))
    casos.append(("una pelicula suelta no hereda",
                  j.crf_de_obra("Solaris", c, V), None))
    casos.append(("nadie hereda de si mismo", j.crf_de_obra("Fringe", a, V), None))
    j.actualizar(b, crf=28, version_sonda=V, estado="no_rentable")
    casos.append(("un descartado no guia a nadie",
                  j.crf_de_obra("Fringe", c, V), 24))
    d = j.encolar_muchas([{"ruta_local": r"Y:\SERIES\Fringe\T1\e03.mkv",
                           "titulo": "e03", "obra": "Fringe", "tamano": 2**30}])[0]
    j.actualizar(d, crf=22, version_sonda=V, estado="aprobado")
    casos.append(("el aprobado gana al sondeado",
                  j.crf_de_obra("Fringe", b, V), 22))
    casos.append(("una sonda caducada no vale",
                  j.crf_de_obra("Fringe", b, V + 1), None))

    print("\n  de quien se hereda el CRF:")
    fallos = []
    for texto, salio, esperaba in casos:
        bien = salio == esperaba
        print(f"  [{'ok' if bien else 'NO'}] {texto:<38} "
              f"{str(salio):>4}  (esperaba {esperaba})")
        if not bien:
            fallos.append(f"{texto}: salio {salio}, esperaba {esperaba}")
    return fallos + presupuesto_de_pasos()


def presupuesto_de_pasos() -> list[str]:
    """Heredar un CRF lejano no puede marcar «no rentable» lo que si lo era.

    La fase 1 arranca en el CRF heredado, pero el presupuesto de evaluaciones
    estaba dimensionado para arrancar en `crf_inicial`. Como un fallo de calidad
    baja de uno en uno, heredar un 26 gastaba los 7 pasos descendiendo y salia
    sin haber probado los CRF bajos que si cumplian.

    Aqui se sustituyen codificacion y medida por funciones deterministas: lo que
    se prueba es el presupuesto, no ffmpeg.
    """
    import tempfile
    from unittest import mock
    from nucleo import ffmpeg, sonda

    def cod_falsa(ref, dst, crf, *a, **k):
        open(dst, "wb").write(b"0" * 1000)          # siempre cumple el ahorro

    def vmaf_falso(codificado, referencia, *a, **k):
        crf = int(os.path.basename(codificado).split("_")[0][3:])
        return 99.0 if crf <= 19 else 80.0          # solo pasa de 19 para abajo

    print("\n  presupuesto de pasos de la sonda:")
    fallos = []
    for arranque, texto in ((21, "arrancando donde siempre"),
                            (26, "heredando el tope de la horquilla")):
        with mock.patch.object(ffmpeg, "codificar_video", cod_falsa), \
             mock.patch.object(ffmpeg, "vmaf", vmaf_falso), \
             mock.patch.object(ffmpeg, "extraer_referencia",
                               lambda o, t, d, dst: open(dst, "wb").write(b"0" * 100)), \
             mock.patch.object(ffmpeg, "analizar",
                               lambda p: mock.Mock(duracion=3600.0,
                                                   tamano=8 * 2 ** 30, fps=24.0)), \
             mock.patch.object(ffmpeg, "bitrate_audio", lambda p, i: 128000):
            f = os.path.join(tempfile.mkdtemp(prefix="sonda_"), "x.mkv")
            open(f, "wb").write(b"0" * 4096)
            r = sonda.sondear(f, **({} if arranque == 21
                                    else {"crf_sugerido": arranque}))
        probados = [i.crf for i in r.historial]
        bien = r.rentable and r.crf == 19
        print(f"  [{'ok' if bien else 'NO'}] {texto:<34} {len(probados):>2} pasos "
              f"-> {'CRF ' + str(r.crf) if r.rentable else 'NO RENTABLE'}")
        if not bien:
            fallos.append(f"arrancando en {arranque} no llego al CRF 19 "
                          f"(probo {probados})")
    return fallos


if __name__ == "__main__":
    sys.exit(main())
