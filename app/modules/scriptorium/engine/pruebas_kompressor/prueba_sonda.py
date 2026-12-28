# -*- coding: utf-8 -*-
"""Prueba de la sonda y de su desempate ante un fallo por los pelos.

El caso real que motivo esto: una serie de episodios codificados igual, uno
solo salio "no rentable". La sonda mide 3 muestras de 30 s y aplica dos
umbrales duros (ahorro y VMAF); en ese episodio la busqueda rebotaba entre
los dos umbrales hasta pedir un CRF ya probado, y la guarda del `while` lo
sacaba en silencio dandole la culpa entera a la calidad. Sus hermanos, con la
misma fuente, cayeron del lado bueno por 0,3 puntos de VMAF: puro ruido de
muestreo. Aqui se comprueba que ese episodio ahora se rescata con una segunda
medida mas ancha, y que un episodio que de verdad no compensa sigue saliendo
"no rentable" tanto antes como despues de intentar el desempate.

Se sustituyen codificacion y medida por funciones deterministas: lo que se
prueba es la logica de decision, no ffmpeg.

    python prueba_sonda.py
"""
from __future__ import annotations

import os
import sys
import tempfile

# Aislado de los ajustes reales del usuario, igual que hace
# herencia_de_crf() en prueba_obras.py: si el ajustes.json de esta maquina
# cambiara los umbrales o la horquilla de CRF, las curvas de abajo (pensadas
# para los valores por defecto de config.json) dejarian de significar lo
# mismo.
os.environ["LOCALAPPDATA"] = tempfile.mkdtemp(prefix="kompressor_sonda_")

from unittest import mock

from nucleo import ffmpeg, sonda
from nucleo.config import recargar

recargar()

# "Pelicula" de mentira: con que se comparan los ahorros. Un numero redondo
# grande para que el redondeo de bytes no se note en el porcentaje.
TAM_ORIGINAL = 1_000_000_000
# Duracion de la muestra Y de la "pelicula entera": al ser el mismo numero,
# el numero de muestras (3 en la sonda normal, 5 en el desempate) se
# cancela en la cuenta del bitrate y el ahorro de un CRF sale igual sin
# importar cuantos trozos se pidan, tal como pasaria de verdad: el bitrate
# medio no depende de cuantas veces se muestree, solo la CONFIANZA en el
# numero cambia con eso.
DUR_SEG = 30.0


def _crf_de(nombre: str) -> int:
    for parte in os.path.basename(nombre).split("_"):
        if parte.startswith("crf"):
            return int(parte[3:])
    raise ValueError(f"sin CRF en el nombre: {nombre}")


def _sondear_con(ahorro_de_crf, vmaf_de, **kw) -> sonda.ResultadoSonda:
    """Monta una sonda con codificacion y medida deterministas.

    `ahorro_de_crf(crf, ancho)` da el ahorro que se "obtiene" al codificar
    a ese CRF; `ancho` es True cuando la llamada viene del desempate, porque
    la medida mas ancha tampoco da el mismo numero que la corta, igual que
    pasa con la calidad. `vmaf_de(crf, ancho)` da el VMAF
    medido para ese CRF; `ancho` es True cuando la llamada viene del
    desempate. Asi el mock reproduce lo que pasa de verdad: la misma
    pelicula, medida con mas muestras, da un numero de VMAF distinto, no
    porque el fichero cambie sino porque la muestra es mas fiable.
    """
    with tempfile.TemporaryDirectory(prefix="prueba_sonda_") as carpeta:
        fichero = os.path.join(carpeta, "x.mkv")
        with open(fichero, "wb") as fh:
            fh.write(b"0" * 4096)
        fichero_abs = os.path.abspath(fichero)

        def analizar_falso(ruta):
            if os.path.abspath(str(ruta)) == fichero_abs:
                return mock.Mock(duracion=DUR_SEG, tamano=TAM_ORIGINAL,
                                 fps=24.0)
            return mock.Mock(duracion=DUR_SEG, tamano=None, fps=24.0)

        def cod_falsa(ref, dst, crf, *a, **k):
            ancho = "desempate" in os.path.basename(dst)
            n = max(1, round(TAM_ORIGINAL * (1 - ahorro_de_crf(crf, ancho))))
            with open(dst, "wb") as fh:
                fh.write(b"0" * n)

        def vmaf_falso(distorsionada, referencia, *a, **k):
            nombre = os.path.basename(distorsionada)
            return vmaf_de(_crf_de(nombre), "desempate" in nombre)

        def ref_falsa(o, t, d, dst):
            with open(dst, "wb") as fh:
                fh.write(b"0" * 100)

        with mock.patch.object(ffmpeg, "analizar", analizar_falso), \
             mock.patch.object(ffmpeg, "codificar_video", cod_falsa), \
             mock.patch.object(ffmpeg, "vmaf", vmaf_falso), \
             mock.patch.object(ffmpeg, "extraer_referencia", ref_falsa), \
             mock.patch.object(ffmpeg, "bitrate_audio", lambda p, i: 0.0):
            return sonda.sondear(fichero, **kw)


def caso_episodio_marginal() -> list[str]:
    """El fallo real: acorralado en fase 1, rescatado por el desempate.

    ahorro(crf) = 0.10 + 0.035*(crf-18) - 0.015
    vmaf(crf)   = 96.5 - 0.85*(crf-18) - 0.9
    heredando CRF 23 (el de sus hermanos de la misma obra).

    Con 3 muestras la busqueda va 23 (cumple tamano, no calidad) -> 22 (no
    cumple tamano) -> 24 (cumple tamano, no calidad) -> 23 otra vez: frontera.
    El candidato mas cercano es el propio CRF heredado, 23 (VMAF 91.35,
    a menos de 1 punto del minimo). La medida ancha (5 muestras, mock aparte)
    le da 92.4: con eso ya cumple las dos condiciones.
    """
    def ahorro(crf, ancho):
        return 0.10 + 0.035 * (crf - 18) - 0.015

    def vmaf_de(crf, ancho):
        if ancho:
            return 92.4  # la medida ancha sube justo por encima del minimo
        return 96.5 - 0.85 * (crf - 18) - 0.9

    r = _sondear_con(ahorro, vmaf_de, crf_sugerido=23)
    fallos = []
    bien = r.rentable and r.crf == 23 and "desempate" in r.motivo
    print(f"  [{'ok' if bien else 'NO'}] episodio marginal (rescatado)"
          f"{'':<8}-> {'CRF ' + str(r.crf) if r.rentable else 'NO RENTABLE'}"
          f"  ({r.motivo})")
    if not bien:
        fallos.append(f"episodio marginal: salio rentable={r.rentable} "
                      f"crf={r.crf} motivo={r.motivo!r}")
    return fallos


def caso_fuente_eficiente() -> list[str]:
    """Ya viene comprimida: el ahorro no llega ni al CRF maximo.

    Como nunca cumple tamano, el VMAF no se mide nunca (igual que en la
    sonda real, que no paga la medida cara de algo que va a descartar por
    gordo) y por tanto tampoco hay ningun candidato "a un pelo" para el
    desempate: no tiene sentido darle una segunda oportunidad a una
    pelicula que nunca estuvo cerca.
    """
    def ahorro(crf, ancho):
        return 0.05 + 0.01 * (crf - 18)          # max en CRF 26: 13 %

    def vmaf_de(crf, ancho):
        return 95.0                                # no deberia ni medirse

    r = _sondear_con(ahorro, vmaf_de)
    fallos = []
    bien = (not r.rentable and "26" in r.motivo
           and "remid" not in r.motivo.lower())
    print(f"  [{'ok' if bien else 'NO'}] fuente ya eficiente"
          f"{'':<21}-> NO RENTABLE  ({r.motivo})")
    if not bien:
        fallos.append(f"fuente eficiente: salio rentable={r.rentable} "
                      f"motivo={r.motivo!r}")
    return fallos


def caso_mucho_grano() -> list[str]:
    """Grano de verdad: la medida ancha confirma que la calidad no llega.

    El ahorro sobra en toda la horquilla, asi que el VMAF se mide siempre y
    la busqueda baja el CRF paso a paso sin encontrar nunca los 92 puntos.
    Al CRF mas bajo probado (18) la medida corta da 91.2 por puro ruido de
    muestreo -"a un pelo"- y dispara el desempate; la medida ancha, con mas
    muestras, revela el numero de verdad: 85. Sigue sin llegar, pero ahora
    el motivo lo dice con la medida buena, no con la optimista.
    """
    def ahorro(crf, ancho):
        return 0.35                                # de sobra en toda la horquilla

    vmaf_estrecho = {21: 83.0, 20: 84.5, 19: 86.0, 18: 91.2}

    def vmaf_de(crf, ancho):
        if ancho:
            return 85.0                            # la medida de verdad
        return vmaf_estrecho[crf]

    r = _sondear_con(ahorro, vmaf_de)
    fallos = []
    bien = (not r.rentable and "remid" in r.motivo.lower()
           and "85" in r.motivo)
    print(f"  [{'ok' if bien else 'NO'}] mucho grano (confirmado)"
          f"{'':<12}-> NO RENTABLE  ({r.motivo})")
    if not bien:
        fallos.append(f"mucho grano: salio rentable={r.rentable} "
                      f"motivo={r.motivo!r}")
    return fallos


def caso_ahorro_a_un_pelo() -> list[str]:
    """El CRF que llevaba la respuesta y al que nunca se le miro la calidad.

    Este es el agujero estructural, y no se ve hasta que se dibuja: el VMAF
    solo se mide cuando el ahorro YA ha pasado el minimo. Asi que de un CRF
    que se queda corto de ahorro por un punto no se sabe nada de su calidad
    —y es justo el que mas calidad tiene de todos, porque esta un escalon
    por debajo del que si ahorraba—. La busqueda lo descarta sin mirarlo y
    despues se acorrala arriba, entre CRF que ahorran de sobra y no dan los
    92 puntos.

    Aqui el CRF 21 ahorra 23 % (le falta 1,8 puntos de los 25 que hacen
    falta, dentro del margen) y su calidad, que nadie llego a medir, es
    92,2. La medida ancha le saca 25,5 % de ahorro y lo rescata en el CRF
    que la busqueda habia tirado en el primer paso.
    """
    def ahorro(crf, ancho):
        base = 0.097 + 0.045 * (crf - 18)
        return base + 0.023 if ancho else base

    def vmaf_de(crf, ancho):
        return 97.0 - 1.6 * (crf - 18)

    r = _sondear_con(ahorro, vmaf_de)
    fallos = []
    bien = r.rentable and r.crf == 21 and "desempate" in r.motivo
    print(f"  [{'ok' if bien else 'NO'}] corto de ahorro, sin medir calidad"
          f"{'':<1}-> {'CRF ' + str(r.crf) if r.rentable else 'NO RENTABLE'}"
          f"  ({r.motivo})")
    if not bien:
        fallos.append(f"ahorro a un pelo: salio rentable={r.rentable} "
                      f"crf={r.crf} motivo={r.motivo!r}")
    return fallos


def caso_heredado_de_hermanos_sin_medir() -> list[str]:
    """El CRF de los hermanos, al que nadie llego a medir la calidad.

    Reproduce el E08 real: 25 hermanos confirmados a CRF 22, y a este
    episodio nunca se le llego a medir la calidad a CRF 22 porque en la
    fase 1 se quedo corto de ahorro (0.21, hace falta 0.25) y el VMAF solo
    se mide cuando el ahorro ya paso. La busqueda subio a CRF 24 (ahorro de
    sobra, VMAF 88.9), bajo a 23 (ahorro de sobra, VMAF 89.8) y al volver a
    bajar a 22 se lo encontro ya probado: frontera. El "no rentable"
    original se apoyaba entero en el VMAF medido a CRF 23, un CRF que
    ningun hermano usa.

    Con las muestras anchas, CRF 22 da ahorro 0.26 y VMAF 92.5: las dos
    condiciones se cumplen y rescata el mismo CRF que sus 25 hermanos.
    Ademas se comprueba que el CRF remedido fue el 22 y nunca el 23:
    normalizando por su margen, el CRF 23 (VMAF 89.8) queda mas cerca de
    cumplir que el 22 (que ni siquiera tiene VMAF), asi que la busqueda
    por margenes de toda la vida se habria fijado en el candidato
    equivocado -o ni eso, porque con margen_vmaf ya en 2.0 el VMAF de 23
    tampoco llega a limpiar el margen (92 - 2 = 90, y 89.8 < 90) y se
    habria quedado sin ningun candidato-. La regla del heredado no
    necesita limpiar ningun margen: va derecha al CRF que ya usan los
    hermanos.
    """
    llamadas_anchas: list[int] = []

    def ahorro(crf, ancho):
        estrecho = {22: 0.21, 23: 0.27, 24: 0.32}
        return 0.26 if ancho else estrecho[crf]

    def vmaf_de(crf, ancho):
        if ancho:
            llamadas_anchas.append(crf)
            return 92.5
        return {23: 89.8, 24: 88.9}[crf]

    r = _sondear_con(ahorro, vmaf_de, crf_sugerido=22)
    fallos = []
    # vmaf_de(ancho=True) se llama una vez por cada una de las 5 muestras
    # anchas, asi que lo que importa no es la lista entera sino que ningun
    # CRF salvo el 22 -el heredado- llegue nunca a remedirse.
    bien = (r.rentable and r.crf == 22 and "desempate" in r.motivo
           and llamadas_anchas and set(llamadas_anchas) == {22})
    print(f"  [{'ok' if bien else 'NO'}] CRF de los hermanos, sin medir"
          f"{'':<9}-> {'CRF ' + str(r.crf) if r.rentable else 'NO RENTABLE'}"
          f"  ({r.motivo})")
    if not bien:
        fallos.append(f"heredado sin medir: salio rentable={r.rentable} "
                      f"crf={r.crf} anchas={llamadas_anchas} "
                      f"motivo={r.motivo!r}")
    return fallos


def caso_heredado_remedido_sigue_sin_llegar() -> list[str]:
    """El heredado se remide y de verdad no compensa: sigue "no rentable".

    Misma forma que el caso anterior -mismo heredado 22, mismas curvas
    estrechas- pero aqui la medida ancha no lo salva: ahorro 0.21, que
    sigue sin llegar al 0.25 minimo. El VMAF de 90.5 que se le da a la
    medida ancha ni se llega a consultar, porque el codigo del desempate
    se salta la medida de calidad cuando el ahorro ancho no llega al
    minimo -eso ya estaba bien y no se toca-. El resultado tiene que
    seguir siendo "no rentable", con el motivo dejando constancia de que
    al heredado se le dio una segunda oportunidad antes de descartarlo.
    """
    def ahorro(crf, ancho):
        estrecho = {22: 0.21, 23: 0.27, 24: 0.32}
        return 0.21 if ancho else estrecho[crf]

    def vmaf_de(crf, ancho):
        if ancho:
            return 90.5  # no deberia ni consultarse: el ahorro no llega
        return {23: 89.8, 24: 88.9}[crf]

    r = _sondear_con(ahorro, vmaf_de, crf_sugerido=22)
    fallos = []
    bien = not r.rentable and "remid" in r.motivo.lower()
    print(f"  [{'ok' if bien else 'NO'}] heredado remedido, sigue sin llegar"
          f"{'':<3}-> NO RENTABLE  ({r.motivo})")
    if not bien:
        fallos.append(f"heredado remedido: salio rentable={r.rentable} "
                      f"motivo={r.motivo!r}")
    return fallos


def caso_motivo_de_la_frontera() -> list[str]:
    """El motivo del acorralamiento tiene que contar los dos lados de verdad.

    La primera version de este mensaje decia que el intento de mejor VMAF
    «no llega al ahorro necesario», y eso es imposible: el VMAF solo se mide
    cuando el ahorro ya ha pasado, asi que TODOS los intentos que tienen
    VMAF ahorran de sobra. El otro lado de la frontera es el CRF mas alto
    que se quedo corto de ahorro, ese al que nunca se le miro la calidad.
    """
    from nucleo.config import config
    s = config().sonda
    historial = [
        sonda.Intento(21, 0.0, 0, 0.232),                    # corto de ahorro
        sonda.Intento(23, 0.0, 0, 0.322, vmaf=89.0),
        sonda.Intento(22, 0.0, 0, 0.277, vmaf=90.6),
    ]
    motivo = sonda._explicar(historial, s, agotado=False, frontera=True)
    fallos = []
    bien = ("CRF 21" in motivo and "CRF 22" in motivo
            and "90.6" in motivo and "hueco" in motivo)
    print(f"  [{'ok' if bien else 'NO'}] motivo honesto de la frontera"
          f"{'':<6}-> {motivo}")
    if not bien:
        fallos.append(f"motivo de la frontera: {motivo!r}")
    return fallos


def caso_heredado_sin_remedio() -> list[str]:
    """Heredar un CRF no da derecho a una ronda de muestras siempre.

    El trato de favor al CRF heredado existe para el episodio que se queda
    a las puertas, no para el que no estuvo cerca en ningun momento. Aqui la
    fuente ya viene bien comprimida: ni al CRF 26 se llega al 13 % de
    ahorro. Como el ahorro crece con el CRF, el 22 heredado ahorraria menos
    todavia, asi que remedirlo con cinco muestras solo serviria para gastar
    otra ronda y volver a decir que no. La sonda tiene que verlo y no
    pagarla.
    """
    def ahorro(crf, ancho):
        return 0.05 + 0.01 * (crf - 18)          # max en CRF 26: 13 %

    def vmaf_de(crf, ancho):
        return 95.0                                # no deberia ni medirse

    r = _sondear_con(ahorro, vmaf_de, crf_sugerido=22)
    fallos = []
    remedidos = [i.crf for i in r.historial if i.crf == 22]
    bien = (not r.rentable and "remid" not in r.motivo.lower()
            and len(remedidos) <= 1)
    print(f"  [{'ok' if bien else 'NO'}] heredado sin remedio, sin gastar"
          f"{'':<3}-> NO RENTABLE  ({r.motivo})")
    if not bien:
        fallos.append(f"heredado sin remedio: rentable={r.rentable} "
                      f"intentos a CRF 22 = {len(remedidos)} "
                      f"motivo={r.motivo!r}")
    return fallos


def caso_normal_sin_desempate() -> list[str]:
    """El caso comun: el CRF heredado cumple a la primera.

    No tiene que disparar el desempate ni gastar una segunda ronda de
    muestras: el historial se queda con un solo intento.
    """
    def ahorro(crf, ancho):
        return 0.30

    def vmaf_de(crf, ancho):
        return 95.0

    r = _sondear_con(ahorro, vmaf_de, crf_sugerido=23)
    fallos = []
    bien = r.rentable and r.crf == 23 and len(r.historial) == 1
    print(f"  [{'ok' if bien else 'NO'}] heredado que acierta a la primera"
          f"{'':<3}-> {'CRF ' + str(r.crf) if r.rentable else 'NO RENTABLE'}"
          f"  ({len(r.historial)} intento(s))")
    if not bien:
        fallos.append(f"caso normal: salio rentable={r.rentable} "
                      f"crf={r.crf} intentos={len(r.historial)}")
    return fallos


def main() -> int:
    print("=" * 88)
    print("SONDA Y DESEMPATE")
    print("=" * 88)
    fallos: list[str] = []
    fallos += caso_episodio_marginal()
    fallos += caso_fuente_eficiente()
    fallos += caso_mucho_grano()
    fallos += caso_ahorro_a_un_pelo()
    fallos += caso_heredado_de_hermanos_sin_medir()
    fallos += caso_heredado_remedido_sigue_sin_llegar()
    fallos += caso_motivo_de_la_frontera()
    fallos += caso_heredado_sin_remedio()
    fallos += caso_normal_sin_desempate()

    print("\n" + "-" * 88)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("El episodio que se acorralaba entre los dos umbrales se rescata")
    print("con una segunda medida mas ancha; el que de verdad no compensa,")
    print("con o sin grano, sigue saliendo no rentable; y el caso normal no")
    print("paga la segunda ronda.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
