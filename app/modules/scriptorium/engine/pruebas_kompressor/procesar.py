# -*- coding: utf-8 -*-
"""Ejecutor sin interfaz, para tandas largas y desatendidas.

    python procesar.py --listar                  ver el estado de la cola
    python procesar.py --encolar "titulo"        añadir por titulo
    python procesar.py --encolar-bpp 0.12 --max 20
    python procesar.py --correr                  procesar hasta agotar la cola

Nunca sustituye nada: deja los trabajos en `revision` para que los apruebes en
la app. El original no se toca sin tu visto bueno.
"""
from __future__ import annotations

import argparse
import sys

from nucleo import sonda
from nucleo.bd import BaseCatalogo, BaseJournal
from nucleo.cola import Avance, Orquestador
from nucleo.config import config

GB = 1073741824.0
ETIQUETA = {"pendiente": "en espera", "revision": "TU VISTO BUENO",
            "no_rentable": "no rentable", "aprobado": "sustituida"}


def _pinta(a: Avance) -> None:
    barra = ""
    if a.fraccion:
        lleno = int(a.fraccion * 28)
        barra = f" [{'#' * lleno}{'.' * (28 - lleno)}] {a.fraccion * 100:3.0f}%"
        if a.fps:
            barra += f" {a.fps:4.0f} fps"
    sys.stdout.write(f"\r  {a.texto[:44]:<44}{barra}   ")
    sys.stdout.flush()


def listar() -> None:
    j = BaseJournal()
    trabajos = j.todos()
    if not trabajos:
        print("La cola esta vacia.")
    for t in trabajos:
        ahorro = ""
        if t["tamano_original"] and t["tamano_nuevo"]:
            ahorro = f"  ahorra {(t['tamano_original'] - t['tamano_nuevo']) / GB:5.2f} GB"
        print(f"  #{t['id']:<4} {ETIQUETA.get(t['estado'], t['estado']):<16}"
              f"{(t['titulo'] or '')[:42]:<42}{ahorro}")
        if t["mensaje"] and t["estado"] in ("no_rentable", "error"):
            print(f"        -> {t['mensaje'][:110]}")
    n, bytes_ = j.resumen_papelera()
    if n:
        print(f"\n  Papelera: {n} originales, {bytes_ / GB:.2f} GB retenidos.")


def encolar_por_titulo(patron: str, maximo: int) -> int:
    c = BaseCatalogo()
    filas = c.con.execute(
        "SELECT * FROM peliculas WHERE existe=1 AND codec NOT IN ('hevc','av1') "
        "AND titulo LIKE ? ORDER BY ahorro_estimado DESC LIMIT ?",
        (f"%{patron}%", maximo)).fetchall()
    return _encolar(filas)


def encolar_por_bpp(umbral: float, maximo: int, obra: str | None) -> int:
    c = BaseCatalogo()
    sql = ("SELECT * FROM peliculas WHERE existe=1 AND codec NOT IN ('hevc','av1') "
           "AND bpp >= ?")
    args: list = [umbral]
    if obra:
        sql += " AND obra LIKE ?"
        args.append(f"%{obra}%")
    sql += " ORDER BY ahorro_estimado DESC LIMIT ?"
    args.append(maximo)
    return _encolar(c.con.execute(sql, args).fetchall())


def _encolar(filas) -> int:
    """Una sola transaccion: con miles de episodios, uno a uno son minutos."""
    j = BaseJournal()
    for f in filas:
        print(f"  + {(f['titulo'] or '')[:50]:<50} {f['tamano'] / GB:5.2f} GB  "
              f"bpp {f['bpp'] or 0:.3f}")
    return len(j.encolar_muchas([dict(f) for f in filas]))


def correr(maximo: int | None) -> None:
    j = BaseJournal()
    orq = Orquestador(journal=j, al_avanzar=_pinta,
                      al_cambiar_estado=lambda i, e: print(f"\n  #{i} -> {e}"))
    hechos = 0
    while True:
        if maximo is not None and hechos >= maximo:
            break
        t = j.siguiente_pendiente()
        if t is None:
            break
        print(f"\n=== #{t['id']} {t['titulo']}")
        orq.procesar(t)
        hechos += 1
    print(f"\n\nProcesadas {hechos}. Revisa y aprueba en la app.")
    listar()


def resondear() -> None:
    """Caduca las sondas de un metodo anterior que aun no han costado CPU."""
    j = BaseJournal()
    caducadas = j.sondas_caducadas(sonda.VERSION_SONDA)
    sin_codificar = [t for t in caducadas if not j.conserva_codificado(t)]
    codificadas = [t for t in caducadas if j.conserva_codificado(t)]

    for t in sin_codificar:
        print(f"  ~ {(t['titulo'] or '')[:46]:<46} CRF {t['crf']} -> se rehara")
    n = j.caducar_sondas([t["id"] for t in sin_codificar])
    print(f"Sondas caducadas: {n}. Se rehacen al arrancar la cola.")
    if codificadas:
        print(f"\n{len(codificadas)} ya estan codificadas y NO se tocan: seria tirar "
              f"horas de CPU.\nPara saber si valen, mide el resultado de verdad:")
        print("    python procesar.py --medir-calidad")


def medir_calidad() -> None:
    """Mide el VMAF real de lo ya codificado que espera visto bueno."""
    j = BaseJournal()
    suelo = float(config().sonda["vmaf_minimo"])
    pendientes = [t for t in j.en_revision()
                  if j.conserva_codificado(t) and t["vmaf_real"] is None]
    if not pendientes:
        print("No hay nada codificado pendiente de medir.")
        return

    print(f"Midiendo la calidad real de {len(pendientes)} peliculas "
          f"(suelo {suelo:.0f}).\n")
    bajas, sin_medir = [], []
    for i, t in enumerate(pendientes, 1):
        titulo = (t["titulo"] or "")[:40]
        print(f"  {i:>3}/{len(pendientes)}  {titulo:<40} ", end="", flush=True)
        try:
            medida = sonda.medir_calidad_real(t["ruta_local"], t["fichero_nuevo"])
        except Exception as e:  # noqa: BLE001
            print(f"error: {str(e)[:40]}")
            sin_medir.append(titulo)
            continue
        if not medida.fiable:
            print(str(medida))
            sin_medir.append(titulo)
            continue
        real = medida.vmaf
        j.actualizar(t["id"], vmaf_real=real)
        proyectado = t["vmaf"]
        desvio = f"{real - proyectado:+5.2f}" if proyectado else "    -"
        parcial = f" [{medida.medidos}/{medida.total}]" if medida.medidos < medida.total else ""
        marca = "  <-- POR DEBAJO DEL SUELO" if real < suelo else ""
        print(f"VMAF real {real:6.2f}{parcial}  (la sonda dijo "
              f"{proyectado if proyectado else 0:.2f}, {desvio}){marca}")
        if real < suelo:
            bajas.append((titulo, real))
            j.actualizar(t["id"],
                         mensaje=f"OJO: calidad real {real:.1f}, por debajo del "
                                 f"suelo de {suelo:.0f}")

    print()
    if bajas:
        print(f"{len(bajas)} no llegan al suelo. Compara antes de aprobarlas:")
        for titulo, real in bajas:
            print(f"  · {titulo:<42} {real:.1f}")
    else:
        print("Todas llegan al suelo.")
    if sin_medir:
        print(f"\n{len(sin_medir)} no se pudieron medir: {', '.join(sin_medir[:5])}")


def main() -> int:
    p = argparse.ArgumentParser(description=__doc__,
                                formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--listar", action="store_true")
    p.add_argument("--encolar", metavar="TITULO")
    p.add_argument("--encolar-bpp", type=float, metavar="UMBRAL")
    p.add_argument("--obra", help="filtra por serie o carpeta")
    p.add_argument("--max", type=int, default=None,
                   help="tope de peliculas (por defecto: 10 al encolar, "
                        "sin tope al correr)")
    p.add_argument("--correr", action="store_true")
    p.add_argument("--reintentar", action="store_true",
                   help="devuelve a la cola las fallidas que conservan su fichero "
                        "codificado; se reverifican sin volver a codificar")
    p.add_argument("--resondear", action="store_true",
                   help="borra el resultado de las sondas hechas con un metodo "
                        "anterior, para que se rehagan. No toca las que ya estan "
                        "codificadas: para esas usa --medir-calidad")
    p.add_argument("--medir-calidad", action="store_true",
                   help="mide el VMAF REAL de las peliculas ya codificadas que "
                        "esperan visto bueno, en vez de fiarse de la proyeccion")
    a = p.parse_args()

    if a.resondear:
        resondear()
    if a.medir_calidad:
        medir_calidad()

    if a.reintentar:
        j = BaseJournal()
        candidatas = j.reintentables()
        for t in candidatas:
            que = ("solo reverificar" if j.conserva_codificado(t)
                   else "rehacer entera")
            print(f"  ~ {(t['titulo'] or '')[:44]:<44} {que}")
        rapidas, completas = j.reintentar([t["id"] for t in candidatas])
        print(f"Devueltas a la cola: {rapidas + completas} "
              f"({rapidas} a reverificar, {completas} a rehacer).")

    if a.encolar:
        print(f"Encoladas {encolar_por_titulo(a.encolar, a.max or 10)}.")
    if a.encolar_bpp is not None:
        print(f"Encoladas {encolar_por_bpp(a.encolar_bpp, a.max or 10, a.obra)}.")
    if a.correr:
        correr(a.max)
    if a.listar or not (a.encolar or a.encolar_bpp is not None or a.correr
                        or a.reintentar or a.resondear or a.medir_calidad):
        listar()
    return 0


if __name__ == "__main__":
    sys.exit(main())
