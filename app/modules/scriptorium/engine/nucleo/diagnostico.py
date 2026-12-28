# -*- coding: utf-8 -*-
"""Si un descarte 'no_rentable' fue de la pelicula o solo de la medida.

Todo esto vivia en `_por_que_no_rentable.py`, un script de consola de usar y
tirar, y de ahi sale casi literal. Se ha traido a `nucleo` porque la ficha de
una descartada en la cola tiene que poder decir lo mismo, y el script NO se
puede importar: tiene codigo suelto a nivel de modulo que busca el journal por
los discos y lo abre en cuanto alguien lo importa (linea 74), asi que un
`import` desde la app abriria una segunda conexion a la base y escupiria media
pantalla de consola nada mas arrancar.

`nucleo.config` no se importa a nivel de modulo, y es a proposito: instanciar
Config CREA la carpeta de datos, y el script importa este fichero desde
maquinas donde la app no corre. Alli los umbrales los trae el propio script
leidos de los ficheros sueltos; aqui el import va dentro de la funcion.
"""
from __future__ import annotations

import re
import sqlite3
from collections import Counter
from typing import NamedTuple

# Umbrales del veredicto. Por debajo de esto, la diferencia entre el descartado
# y sus hermanos es la clase de margen de decimas que motivo todo esto: no dice
# nada del contenido, dice que la sonda rozo el corte.
MARGEN_VMAF = 1.5
MARGEN_AHORRO_PP = 3.0


class Analisis(NamedTuple):
    """Lo que se sabe del descarte, ya masticado y sin redactar.

    Separar el analisis de la frase es lo que deja que la consola siga
    escribiendo sus parrafos largos —con la coletilla de `journal.resondear`,
    que ahi es lo unico util— y la ficha de la cola una sola linea, sin que
    ninguno de los dos tenga que repetir la logica del otro. Cuando se
    duplicaba, la consola y la pantalla podian llegar a decir cosas distintas
    del mismo descarte, que es peor que no decir nada.
    """

    clase: str            # sin_hermanos | sin_convergencia | sin_margen |
                          # frontera | ahorro | vmaf | lejos
    crf_top: int | None   # el CRF en el que converge el resto de la obra
    puntos: float         # por cuanto fallo, en la unidad que diga `clase`
    otros: int            # hermanos con CRF con los que se ha comparado


def margen_de_historial(eventos_sonda, umbrales) -> tuple[str, float] | None:
    """Calcula el margen a partir de los intentos de verdad, si se puede.

    Usa el evento "Lo que se probo" que deja `nucleo/cola.py` con el CRF, el
    ahorro y el VMAF de cada intento de la sonda (ver `_lo_que_se_probo`).
    Trabajar sobre esos numeros en vez de sobre el texto del motivo final
    aguanta cualquier forma que tome ese texto —incluida la busqueda que se
    queda acorralada entre dos CRF sin poder dar un solo numero— porque no
    depende de como este redactada la frase, solo de los intentos.
    """
    if umbrales is None:
        return None
    ahorro_minimo, vmaf_minimo = umbrales
    intentos = []
    for e in eventos_sonda:
        if not e["texto"].startswith("Lo que se probo"):
            continue
        for m in re.finditer(
                r"CRF (\d+): ahorro (-?[\d.]+) %"
                r"(?:, VMAF ([\d.]+)|, sin medir calidad)", e["texto"]):
            ahorro = float(m.group(2)) / 100
            vmaf = float(m.group(3)) if m.group(3) else None
            intentos.append((ahorro, vmaf))
    if not intentos:
        return None
    mejor_ahorro = max(a for a, _ in intentos)
    con_vmaf = [v for _, v in intentos if v is not None]
    mejor_vmaf = max(con_vmaf) if con_vmaf else None

    candidatos = []
    falta_ahorro = (ahorro_minimo - mejor_ahorro) * 100
    if falta_ahorro > 0:
        candidatos.append(("ahorro", falta_ahorro))
    if mejor_vmaf is not None and (vmaf_minimo - mejor_vmaf) > 0:
        candidatos.append(("vmaf", vmaf_minimo - mejor_vmaf))
    if not candidatos:
        # Cada dimension por separado llega a su minimo en ALGUN intento, solo
        # que no las dos a la vez en el mismo CRF: es la definicion misma de un
        # margen fino, la busqueda acorralada entre dos CRF.
        return "frontera", 0.0
    return min(candidatos, key=lambda x: x[1])


def margen_de_mensaje(mensaje: str | None) -> tuple[str, float] | None:
    """Igual que `margen_de_historial`, pero para journals sin ese evento.

    `sonda._explicar` deja el minimo exigido y lo conseguido escritos en el
    propio texto de las dos formas mas comunes ("...ahorra solo 22 %
    (minimo 25 %)" o "...mejor VMAF 90.4 (minimo 92)"). Es el respaldo para
    descartes de antes de que esto existiera, cuando la bitacora todavia no
    guardaba el historial de intentos.
    """
    if not mensaje:
        return None
    m = re.search(r"ahorra solo (-?[\d.]+) %\s*\(minimo ([\d.]+) %\)", mensaje)
    if m:
        return "ahorro", float(m.group(2)) - float(m.group(1))
    m = re.search(r"mejor VMAF ([\d.]+) \(minimo ([\d.]+)\)", mensaje)
    if m:
        return "vmaf", float(m.group(2)) - float(m.group(1))
    return None


def analizar(fila, hermanos: list, eventos_sonda,
             umbrales: tuple[float, float] | None) -> Analisis:
    """Compara el descarte con sus hermanos de obra y mide por cuanto fallo.

    Un episodio suelto marcado no rentable entre veinte hermanos codificados
    todos al mismo CRF no dice lo mismo que una pelicula sola que no ahorra:
    en el primer caso lo raro es la medida, no el contenido. La convergencia
    tiene que ser MAYORITARIA (mas de la mitad de los hermanos con CRF en el
    mismo numero) o no hay tal patron con el que comparar.
    """
    otros = [h for h in hermanos
             if h["id"] != fila["id"] and h["crf"] is not None]
    if not otros:
        return Analisis("sin_hermanos", None, 0.0, 0)
    conteo = Counter(int(h["crf"]) for h in otros)
    crf_top, n_top = conteo.most_common(1)[0]
    if not n_top > len(otros) / 2:
        return Analisis("sin_convergencia", crf_top, 0.0, len(otros))
    margen = (margen_de_historial(eventos_sonda, umbrales)
              or margen_de_mensaje(fila["mensaje"]))
    if margen is None:
        return Analisis("sin_margen", crf_top, 0.0, len(otros))
    tipo, puntos = margen
    if tipo == "frontera":
        return Analisis("frontera", crf_top, 0.0, len(otros))
    if tipo == "ahorro" and 0 <= puntos < MARGEN_AHORRO_PP:
        return Analisis("ahorro", crf_top, puntos, len(otros))
    if tipo == "vmaf" and 0 <= puntos < MARGEN_VMAF:
        return Analisis("vmaf", crf_top, puntos, len(otros))
    return Analisis("lejos", crf_top, puntos, len(otros))


def veredicto(fila, hermanos: list, eventos_sonda,
              umbrales: tuple[float, float] | None) -> str:
    """La frase larga, la de la consola: se copia y se pega en un informe.

    Lleva dentro como devolver la pelicula a la cola porque quien lee esto
    esta en una terminal, no delante de la aplicacion. El texto es palabra por
    palabra el que escribia `_por_que_no_rentable._veredicto`: la salida del
    script no puede cambiar solo porque el codigo se haya mudado de fichero.
    """
    a = analizar(fila, hermanos, eventos_sonda, umbrales)
    if a.clase == "sin_hermanos":
        return ("parece un descarte legitimo (no hay otro episodio de la obra "
                "con CRF con el que comparar).")
    if a.clase == "sin_convergencia":
        return ("parece un descarte legitimo (el resto de la obra no converge "
                "en un CRF mayoritario).")
    if a.clase == "sin_margen":
        return ("parece un descarte legitimo (no se pudo calcular un margen: "
                "revisa el mensaje completo y los eventos de arriba).")
    if a.clase == "frontera":
        return (f"parece un descarte DE MEDIDA, no de contenido: el resto de "
                f"la obra converge en CRF {a.crf_top} y aqui la busqueda se "
                f"quedo acorralada entre dos CRF que, cada uno por su lado, "
                f"ya llegaban al minimo. Se puede devolver a la cola con "
                f"journal.resondear([{fila['id']}]) o desde la cola: filtro "
                f"'Descartadas' y 'Volver a sondear esta' en su ficha.")
    if a.clase == "ahorro":
        return (f"parece un descarte DE MEDIDA, no de contenido: el resto de "
                f"la obra converge en CRF {a.crf_top} y aqui fallo por solo "
                f"{a.puntos:.1f} puntos porcentuales de ahorro. Se puede "
                f"devolver a la cola con journal.resondear([{fila['id']}]) o "
                f"desde la cola: filtro 'Descartadas' y 'Volver a sondear "
                f"esta' en su ficha.")
    if a.clase == "vmaf":
        return (f"parece un descarte DE MEDIDA, no de contenido: el resto de "
                f"la obra converge en CRF {a.crf_top} y aqui fallo por solo "
                f"{a.puntos:.1f} puntos de VMAF. Se puede devolver a la cola "
                f"con journal.resondear([{fila['id']}]) o desde la cola: "
                f"filtro 'Descartadas' y 'Volver a sondear esta' en su ficha.")
    return (f"parece un descarte legitimo (el resto de la obra converge en "
            f"CRF {a.crf_top}, pero aqui fallo por {a.puntos:.1f} de margen: "
            f"eso ya no es cosa de decimas).")


def veredicto_descarte(journal, trabajo,
                       umbrales: tuple[float, float] | None = None
                       ) -> tuple[str, bool] | None:
    """Una linea para la ficha de la cola: (texto, es_de_medida).

    La misma comparacion que hace la consola, pero dicha en una frase y sin la
    coletilla de `journal.resondear`: quien esta mirando la ficha tiene el
    boton «Volver a sondear esta» dos centimetros mas abajo. El booleano es
    para pintarla: en ambar cuando la sonda rozo el corte —eso pide una
    decision— y en gris cuando el descarte se sostiene.

    Devuelve None si el trabajo no tiene obra: sin hermanos no hay con que
    comparar, y una frase diciendo eso en la ficha seria ruido, no un dato.
    """
    obra = _columna(trabajo, "obra")
    if not obra:
        return None
    hermanos = journal.con.execute(
        "SELECT * FROM trabajos WHERE obra=? ORDER BY id", (obra,)).fetchall()
    # La fase 'sonda' la escribe `nucleo/cola.py` al anotar la medida; el
    # evento que sirve es el «Lo que se probo -> ...», con el CRF, el ahorro y
    # el VMAF de cada intento. 200 y no el limite de 60 por defecto: una sonda
    # con desempate deja varias lineas y detras puede haber bitacora de
    # codificacion de un intento anterior empujandolas fuera.
    eventos = [e for e in journal.eventos(int(trabajo["id"]), 200)
               if e["fase"] == "sonda"]
    if umbrales is None:
        umbrales = _umbrales_de_la_app()
    a = analizar(trabajo, hermanos, eventos, umbrales)

    otros = (f"Los otros {a.otros} episodios convergen" if a.otros != 1
             else "El otro episodio converge")
    if a.clase == "sin_hermanos":
        return ("Parece un descarte legitimo: no hay otro episodio de la obra "
                "con CRF con el que comparar.", False)
    if a.clase == "sin_convergencia":
        return ("Parece un descarte legitimo: el resto de la obra no converge "
                "en un CRF.", False)
    if a.clase == "sin_margen":
        return ("Parece un descarte legitimo: no se ha podido calcular por "
                "cuanto fallo.", False)
    if a.clase == "frontera":
        return (f"{otros} en CRF {a.crf_top} y aqui la busqueda se quedo "
                f"entre dos CRF que por separado ya llegaban al minimo: "
                f"parece un descarte de medida, no de contenido.", True)
    if a.clase == "ahorro":
        return (f"{otros} en CRF {a.crf_top} y esta fallo por {a.puntos:.1f} "
                f"puntos de ahorro: parece un descarte de medida, no de "
                f"contenido.", True)
    if a.clase == "vmaf":
        return (f"{otros} en CRF {a.crf_top} y esta fallo por {a.puntos:.1f} "
                f"puntos de VMAF: parece un descarte de medida, no de "
                f"contenido.", True)
    return (f"{otros} en CRF {a.crf_top}, pero esta fallo por "
            f"{a.puntos:.1f} de margen: parece un descarte legitimo.", False)


def _columna(fila: sqlite3.Row, campo: str):
    """Lee una columna que puede no existir en un journal sin migrar.

    'obra' se añadio despues de la primera version (ver `_COLUMNAS_NUEVAS` en
    nucleo/bd.py) y un sqlite3.Row lanza IndexError, no None, cuando le pides
    una columna que no trae. Un panel que revienta al seleccionar una fila
    vieja es peor que un panel sin veredicto.
    """
    try:
        return fila[campo]
    except (IndexError, KeyError):
        return None


def _umbrales_de_la_app() -> tuple[float, float] | None:
    """(ahorro_minimo, vmaf_minimo) tal como los tiene puestos la aplicacion.

    El import va DENTRO a proposito: `nucleo.config` crea la carpeta de datos
    al instanciarse, y `_por_que_no_rentable.py` importa este modulo desde
    maquinas donde la app no corre. Alli este camino no se usa nunca —el
    script trae sus umbrales leidos de los ficheros sueltos— y lo que no se
    usa no debe crear carpetas.

    Si los ajustes estan rotos se devuelve None y el veredicto se queda sin
    margen que calcular, en vez de inventarse un umbral.
    """
    try:
        from .config import config
        s = config().sonda
        return float(s["ahorro_minimo"]), float(s["vmaf_minimo"])
    except Exception:  # noqa: BLE001
        return None
