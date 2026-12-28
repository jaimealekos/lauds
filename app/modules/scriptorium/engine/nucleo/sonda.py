# -*- coding: utf-8 -*-
"""Sonda: decide el CRF de cada pelicula midiendo, no adivinando.

El benchmark sobre la propia biblioteca demostro que el ahorro NO se puede
predecir desde los metadatos: dos ficheros con bpp casi identico (0,371 y 0,331)
dieron -76 % y +5 %. La diferencia era el grano de pelicula, que es carisimo de
codificar. Por eso cada pelicula se sondea antes de codificarla entera: 90 s de
muestra cuestan 1/40 de la codificacion completa y dan la respuesta cierta.

Criterio doble, y los dos tienen que cumplirse:
  - ahorro proyectado >= `ahorro_minimo`   (si no, sube el CRF)
  - VMAF >= `vmaf_minimo`                  (si no, baja el CRF)
Si ningun CRF satisface ambos, la pelicula se marca "no rentable" y NO se codifica.
"""
from __future__ import annotations

import os
import shutil
import tempfile
from dataclasses import dataclass, field
from typing import Callable

from . import ffmpeg, motor
from .config import config

# Sube este numero cuando cambie COMO se mide, no cuando cambien los umbrales.
# Los trabajos sondeados con una version anterior quedan marcados como caducados
# y la app los rehace en vez de fiarse de un CRF que ya no es comparable.
#
#   1 -> referencia cortada con -c copy: heredaba las marcas de tiempo del
#        original y en las peliculas de marcas rotas inflaba el VMAF 1-2 puntos
#        (o lo destrozaba del todo, como en E.T.)
#   2 -> referencia decodificada a cadencia constante, sin perdida
#
# El desempate de mas abajo (candidato a un pelo de cumplir, remedido con mas
# muestras) NO sube este numero: no cambia COMO se mide cada muestra, solo
# como se decide un empate cuando la primera medida no basta. Subirla
# invalidaria el CRF de cada pelicula ya sondeada de la biblioteca entera y
# obligaria a resondearla desde cero para nada, cuando lo unico que cambio
# fue darle una segunda oportunidad a los casos que ya se quedaban al borde.
VERSION_SONDA = 2


@dataclass
class Intento:
    crf: int
    bitrate_video: float          # bits/s proyectados
    tamano_estimado: int          # bytes de la pelicula entera
    ahorro: float                 # fraccion 0..1 (negativa si crece)
    vmaf: float | None = None     # None = no se llego a medir

    @property
    def cumple_tamano(self) -> bool:
        return self.ahorro >= config().sonda_de(motor.actual())["ahorro_minimo"]

    @property
    def cumple_calidad(self) -> bool:
        return (self.vmaf is not None
                and self.vmaf >= config().sonda_de(motor.actual())["vmaf_minimo"])


@dataclass
class ResultadoSonda:
    rentable: bool
    motivo: str
    crf: int | None = None
    vmaf: float | None = None
    ahorro: float = 0.0
    tamano_estimado: int = 0
    tamano_original: int = 0
    historial: list[Intento] = field(default_factory=list)

    @property
    def ahorro_bytes(self) -> int:
        return max(0, self.tamano_original - self.tamano_estimado)


def _instantes(duracion: float, n: int, desfase: float = 0.0) -> list[float]:
    """Reparte n muestras evitando el 8 % inicial y final (creditos, negros).

    `desfase` corre la rejilla una fraccion de paso. Sirve para que la medida
    del resultado no caiga en los mismos sitios que miro la sonda: si cayera
    encima, no seria una comprobacion, seria repetir la misma pregunta.
    """
    util_ini, util_fin = duracion * 0.08, duracion * 0.92
    if util_fin <= util_ini:
        return [max(0.0, duracion / 2)]
    paso = (util_fin - util_ini) / (n + 1)
    puntos = [util_ini + paso * (i + 1 + desfase) for i in range(n)]
    return [min(max(p, 0.0), max(0.0, duracion - 1)) for p in puntos]


def sondear(ruta: str,
            progreso: Callable[[str, float], None] | None = None,
            cancelar: Callable[[], bool] | None = None,
            crf_sugerido: int | None = None) -> ResultadoSonda:
    """Busca el CRF adecuado para `ruta`. No modifica nada.

    `crf_sugerido` viene del CRF que ya funciono en otro episodio de la misma
    obra. NO se acepta a ciegas: se prueba el primero, y solo si cumple las dos
    condiciones en ESTE fichero se da por bueno. Si falla, la busqueda sigue
    igual que siempre desde ahi. Una serie se codifica con los mismos ajustes
    episodio a episodio, asi que casi siempre acierta a la primera: una ronda de
    muestras en vez de cuatro o cinco. Y cuando un episodio sale distinto —el
    rodado en pelicula con grano, el recopilatorio— se nota y se corrige solo.
    """
    cfg = config()
    s = cfg.sonda_de(motor.actual())
    avisa = progreso or (lambda _t, _f: None)

    info = ffmpeg.analizar(ruta)
    if info.duracion <= 0:
        return ResultadoSonda(False, "No se pudo leer la duracion del fichero")

    tam_original = info.tamano or os.path.getsize(ruta)
    # El audio se copia sin tocar, asi que su bitrate sobrevive intacto y hay
    # que sumarlo al proyectar el tamano final.
    bitrate_audio = ffmpeg.bitrate_audio(ruta, info)

    dur_seg = float(s["duracion_segmento"])
    n_seg = int(s["segmentos"])
    trabajo = tempfile.mkdtemp(prefix="sonda_", dir=str(cfg.trabajo))

    try:
        # 1. referencias, se extraen una sola vez y sirven para todos los CRF
        refs: list[tuple[str, float]] = []
        for i, t in enumerate(_instantes(info.duracion, n_seg)):
            if cancelar and cancelar():
                raise ffmpeg.CancelarCodificacion("sonda")
            avisa(f"Extrayendo muestra {i + 1}/{n_seg}", (i + 1) / (n_seg * 4))
            dst = os.path.join(trabajo, f"ref{i}.mkv")
            ffmpeg.extraer_referencia(ruta, t, dur_seg, dst)
            d = ffmpeg.analizar(dst).duracion or dur_seg
            refs.append((dst, d))
        dur_muestra = sum(d for _, d in refs)
        if dur_muestra <= 0:
            return ResultadoSonda(False, "Las muestras salieron vacias")

        historial: list[Intento] = []
        probados: dict[int, Intento] = {}
        pasos = [0]

        # De donde arranca la busqueda, y cuanto presupuesto necesita.
        heredado = None
        if crf_sugerido is not None:
            heredado = max(int(s["crf_minimo"]),
                           min(int(s["crf_maximo"]), int(crf_sugerido)))
        arranque = heredado if heredado is not None else int(s["crf_inicial"])

        # Los 7 pasos estaban dimensionados para arrancar en `crf_inicial`. Si
        # se hereda un CRF alto y la calidad no llega, se baja de uno en uno: un
        # heredado en 26 gasta las 7 evaluaciones bajando y sale sin haber
        # probado los CRF que si cumplian, marcando «no rentable» una pelicula
        # que si lo era. El presupuesto tiene que contar desde donde se arranca.
        MAX_PASOS = 7 + max(0, arranque - int(s["crf_inicial"]))

        def evalua(crf: int) -> Intento:
            """Codifica las muestras a ese CRF y proyecta tamaño y calidad."""
            if crf in probados:
                return probados[crf]
            pasos[0] += 1
            avisa(f"Probando CRF {crf}", 0.25 + 0.6 * (pasos[0] / MAX_PASOS))

            bytes_cod = 0
            codificadas: list[str] = []
            for i, (ref, _d) in enumerate(refs):
                if cancelar and cancelar():
                    raise ffmpeg.CancelarCodificacion("sonda")
                dst = os.path.join(trabajo, f"crf{crf}_{i}.mkv")
                ffmpeg.codificar_video(ref, dst, crf, s["preset"],
                                       solo_video=True, duracion=_d,
                                       cancelar=cancelar,
                                       etiqueta=f"sonda CRF {crf}")
                bytes_cod += os.path.getsize(dst)
                codificadas.append(dst)

            vbr = bytes_cod * 8 / dur_muestra
            tam_est = int((vbr + bitrate_audio) * info.duracion / 8)
            ahorro = 1.0 - (tam_est / tam_original) if tam_original else 0.0
            intento = Intento(crf, vbr, tam_est, ahorro)

            # El VMAF es el paso caro: no tiene sentido medir la calidad de algo
            # que vamos a descartar por gordo.
            if intento.cumple_tamano:
                avisa(f"Midiendo calidad a CRF {crf}",
                      0.25 + 0.6 * (pasos[0] / MAX_PASOS))
                puntos = []
                for ref_cod, (ref, _d) in zip(codificadas, refs):
                    if cancelar and cancelar():
                        raise ffmpeg.CancelarCodificacion("sonda")
                    puntos.append(ffmpeg.vmaf(ref_cod, ref))
                intento.vmaf = sum(puntos) / len(puntos)

            for f in codificadas:
                _borrar(f)
            probados[crf] = intento
            historial.append(intento)
            return intento

        # --- fase 1: encontrar un CRF que cumpla las dos condiciones ---------
        crf = arranque
        mejor: Intento | None = None
        frontera = False
        while (pasos[0] < MAX_PASOS
               and s["crf_minimo"] <= crf <= s["crf_maximo"]):
            if crf in probados:
                # Aqui es donde se rebotaba en silencio. Subir CRF gana
                # ahorro y pierde calidad; bajarlo hace justo lo contrario.
                # Cuando las dos correcciones se cruzan, el siguiente CRF a
                # probar es uno que ya se midio, y eso no es un fallo de la
                # pelicula: es que la frontera entre "ahorra lo suficiente"
                # y "da la calidad suficiente" cae entre dos enteros que no
                # coinciden. Antes la guarda del `while` cortaba aqui sin
                # dejar rastro y `_explicar` le echaba la culpa entera al
                # ultimo VMAF medido, como si la pelicula "no diera la
                # calidad" cuando en realidad nunca se llego a probar un
                # CRF que diera las dos cosas a la vez.
                frontera = True
                break
            intento = evalua(crf)
            if intento.cumple_tamano and intento.cumple_calidad:
                mejor = intento
                break
            crf += int(s["paso_crf"]) if not intento.cumple_tamano else -1

        # --- fase 2: apretar mientras siga cumpliendo -----------------------
        # Aceptar el primer CRF que cumple deja ahorro sin recoger: si arranca en
        # 21 y pasa, nadie comprueba que el 23 tambien pasaria con un 15 % mas.
        # Acotado a `pasos_extra`: cada paso cuesta otra ronda de muestras, y en
        # una pelicula de 2 h una sonda larga se come el ahorro de tiempo.
        # Un CRF heredado ya paso por la fase 2 en el episodio que lo descubrio:
        # apretarlo otra vez seria pagar dos veces por lo mismo.
        # Se compara con lo que se pidio, no con lo que quedo tras recortarlo a
        # la horquilla: un valor fuera de rango no lo ha heredado nadie, y decir
        # "heredado" en la bitacora seria mentir sobre de donde salio.
        confirmado = (mejor is not None and len(historial) == 1
                      and crf_sugerido is not None and mejor.crf == crf_sugerido)
        extra = int(s.get("pasos_extra", 2))
        if mejor and extra > 0 and not confirmado:
            siguiente = mejor.crf + 1
            tope = min(int(s["crf_maximo"]), mejor.crf + extra)
            while pasos[0] < MAX_PASOS and siguiente <= tope:
                intento = evalua(siguiente)
                if not (intento.cumple_tamano and intento.cumple_calidad):
                    break
                mejor = intento
                siguiente += 1

        if mejor:
            nota = " (heredado de la misma obra)" if confirmado else ""
            return ResultadoSonda(
                True, f"CRF {mejor.crf}{nota}: ahorra {mejor.ahorro * 100:.0f} % "
                      f"con VMAF {mejor.vmaf:.1f}",
                crf=mejor.crf, vmaf=mejor.vmaf, ahorro=mejor.ahorro,
                tamano_estimado=mejor.tamano_estimado, tamano_original=tam_original,
                historial=historial)

        motivo = _explicar(historial, s, agotado=pasos[0] >= MAX_PASOS,
                           frontera=frontera)

        # --- segunda opinion: el fallo por los pelos no es del contenido ----
        # Un umbral duro sobre 3 muestras de 30 s —90 s de una pelicula de
        # dos horas, y siempre en las mismas tres posiciones— decide con un
        # instrumento cuyo error se ha medido: comparando el VMAF que
        # proyecta la sonda con el `vmaf_real` del fichero ya codificado, en
        # 25 episodios de una misma serie salio desviacion tipica 1,03 y un
        # desacuerdo maximo de 3,6 puntos. Y ojo, que el ahorro y el VMAF
        # salen de LAS MISMAS tres ventanas: si caen en la parte dificil,
        # los dos numeros bajan a la vez, asi que parecen dos indicios que
        # se confirman y son uno solo contado dos veces.
        # Aqui interesa equivocarse hacia el "si": si se
        # cuela una pelicula que en realidad no llegaba, `medir_calidad_real`
        # vuelve a medirla ENTERA con mas muestras tras codificarla y avisa
        # si se queda corta, y nada sustituye al original sin que el usuario
        # lo apruebe. En cambio "no rentable" es un estado terminal que la
        # interfaz no puede reintentar sola: un falso "no" se queda ahi para
        # siempre y nadie se entera, y un falso "si" es visible y reversible.
        margen_ahorro = float(s.get("margen_ahorro", 0.03))
        margen_vmaf = float(s.get("margen_vmaf", 2.0))
        #
        # El CRF heredado, si lo hay, gana el desempate SIN exigirle ningun
        # margen. Veinticinco hermanos de la misma obra confirmados al mismo
        # CRF son una evidencia solida; tres muestras de 30 s con un umbral
        # duro de decimas son una evidencia debil, y cuando las dos se
        # contradicen sale mas barato gastar una ronda mas de muestras que
        # tirar el episodio entero. El caso que motivo esta regla ni
        # siquiera era un empate de verdad: el episodio hereda el CRF 22 de
        # sus 25 hermanos, pero a CRF 22 nunca se le llego a medir el VMAF
        # porque el ahorro se quedo por debajo del minimo y la fase 1 nunca
        # paso del filtro de tamano; la sonda acabo diciendo "no rentable"
        # con un VMAF de 89,8 medido a CRF 23, un CRF que no usa ningun
        # hermano. La ronda de desempate de aqui abajo es entonces la
        # PRIMERA medida de la unica cifra que de verdad hacia falta
        # conocer. Se usa `heredado`, el valor ya recortado a la horquilla
        # de CRF, porque es el que de verdad se evaluo (`crf_sugerido`
        # puede venir de fuera de la horquilla, y ahi no se evaluo nada).
        #
        # Con una excepcion, porque el trato de favor no puede ser ciego: el
        # ahorro CRECE con el CRF, asi que si algun CRF por encima del
        # heredado ya se quedo corto de ahorro —y no por poco, sino fuera
        # del margen—, el heredado, que esta por debajo, se quedara mas
        # corto todavia. Es el caso de la fuente que ya venia bien
        # comprimida: si ni al CRF 26 baja del 13 %, remedir el 22 solo
        # gastaria otra ronda de muestras para volver a decir que no.
        sin_remedio = any(
            i.crf > heredado and not i.cumple_tamano
            and i.ahorro < s["ahorro_minimo"] - margen_ahorro
            for i in historial) if heredado is not None else False

        candidato = None
        if heredado is not None and not sin_remedio:
            # Puede estar en `historial` con `vmaf=None` (se descarto por
            # ahorro antes de medirle la calidad, el caso normal) o no
            # estar en absoluto (si la busqueda jamas llego a tocarlo). En
            # los dos casos se remide con las muestras anchas igual.
            candidato = probados.get(heredado) or Intento(heredado, 0.0, 0, 0.0)
        else:
            # Sin CRF heredado no hay a quien darle ese trato de favor, asi
            # que se busca el intento mas cerca de cumplir dentro de su
            # margen. Los dos lados de la frontera se miran, pero NO son
            # simetricos, y esto es facil de programar mal: `cumple_calidad`
            # no puede ser cierto sin `cumple_tamano`, porque el VMAF solo
            # se mide cuando el ahorro ya ha pasado. Buscar "un intento que
            # cumple calidad y casi cumple tamano" es buscar algo que no
            # puede existir: seria codigo muerto. El intento que se queda a
            # un pelo del ahorro es justo el que NUNCA llego a medirse la
            # calidad, y por eso hay que mirarle el `vmaf is None`. Ademas
            # es el candidato mas prometedor de los dos: esta un CRF por
            # debajo, o sea que su calidad es MEJOR que la del que si
            # ahorraba, y lo unico que le falta es un punto de ahorro.
            #
            # La distancia se guarda normalizada por su margen. Sin eso se
            # estarian comparando puntos de VMAF (0,35) con fracciones de
            # ahorro (0,01) dentro del mismo `min()`, y el ahorro ganaba
            # siempre por ser un numero mas pequeño, no por estar mas cerca
            # de cumplir.
            cercanos: list[tuple[float, Intento]] = []
            for i in historial:
                if (i.cumple_tamano and i.vmaf is not None
                        and i.vmaf >= s["vmaf_minimo"] - margen_vmaf):
                    cercanos.append(
                        ((s["vmaf_minimo"] - i.vmaf) / margen_vmaf, i))
                elif (not i.cumple_tamano and i.vmaf is None
                        and i.ahorro >= s["ahorro_minimo"] - margen_ahorro):
                    cercanos.append(
                        ((s["ahorro_minimo"] - i.ahorro) / margen_ahorro, i))
            if cercanos:
                candidato = min(cercanos, key=lambda par: par[0])[1]

        if candidato is not None:
            n_desemp = int(s.get("segmentos_desempate", 5))
            avisa(f"Segunda oportunidad para CRF {candidato.crf} "
                  f"con {n_desemp} muestras", 0.9)
            refs_d: list[tuple[str, float]] = []
            for i, t in enumerate(_instantes(info.duracion, n_desemp,
                                             desfase=0.5)):
                if cancelar and cancelar():
                    raise ffmpeg.CancelarCodificacion("sonda")
                dst = os.path.join(trabajo, f"desempate_ref{i}.mkv")
                ffmpeg.extraer_referencia(ruta, t, dur_seg, dst)
                d = ffmpeg.analizar(dst).duracion or dur_seg
                refs_d.append((dst, d))
            dur_muestra_d = sum(d for _, d in refs_d)
            if dur_muestra_d > 0:
                bytes_d = 0
                codificadas_d: list[str] = []
                for i, (ref, d) in enumerate(refs_d):
                    if cancelar and cancelar():
                        raise ffmpeg.CancelarCodificacion("sonda")
                    dst = os.path.join(
                        trabajo, f"desempate_crf{candidato.crf}_{i}.mkv")
                    ffmpeg.codificar_video(
                        ref, dst, candidato.crf, s["preset"], solo_video=True,
                        duracion=d, cancelar=cancelar,
                        etiqueta=f"desempate CRF {candidato.crf}")
                    bytes_d += os.path.getsize(dst)
                    codificadas_d.append(dst)

                vbr_d = bytes_d * 8 / dur_muestra_d
                tam_est_d = int((vbr_d + bitrate_audio) * info.duracion / 8)
                ahorro_d = (1.0 - (tam_est_d / tam_original)
                           if tam_original else 0.0)
                # Misma economia que en `evalua`: el VMAF es el paso caro y
                # no se paga por algo que ya se ha descartado por gordo. Si
                # con las muestras anchas el ahorro sigue sin llegar, la
                # respuesta ya esta dada y medir la calidad no la cambiaria.
                vmaf_d = None
                if ahorro_d >= s["ahorro_minimo"]:
                    avisa(f"Midiendo calidad a CRF {candidato.crf} "
                          f"({n_desemp} muestras)", 0.95)
                    puntos_d = [ffmpeg.vmaf(cod, ref)
                               for cod, (ref, _d) in zip(codificadas_d, refs_d)]
                    vmaf_d = sum(puntos_d) / len(puntos_d)
                for f in codificadas_d:
                    _borrar(f)

                intento_d = Intento(candidato.crf, vbr_d, tam_est_d,
                                    ahorro_d, vmaf_d)
                historial.append(intento_d)

                if intento_d.cumple_tamano and intento_d.cumple_calidad:
                    return ResultadoSonda(
                        True,
                        f"CRF {intento_d.crf} (desempate con {n_desemp} "
                        f"muestras): ahorra {intento_d.ahorro * 100:.0f} % "
                        f"con VMAF {intento_d.vmaf:.1f}",
                        crf=intento_d.crf, vmaf=intento_d.vmaf,
                        ahorro=intento_d.ahorro,
                        tamano_estimado=intento_d.tamano_estimado,
                        tamano_original=tam_original, historial=historial)

                calidad = ("sin medir la calidad, que ya no cambiaba nada"
                           if intento_d.vmaf is None
                           else f"VMAF {intento_d.vmaf:.1f}")
                motivo += (
                    f" Se le dio una segunda oportunidad al CRF "
                    f"{intento_d.crf} remidiendolo con {n_desemp} muestras "
                    f"y siguio sin llegar: ahorro {intento_d.ahorro * 100:.0f} "
                    f"%, {calidad}.")

        return ResultadoSonda(False, motivo, tamano_original=tam_original,
                              historial=historial)
    finally:
        shutil.rmtree(trabajo, ignore_errors=True)


def _explicar(historial: list[Intento], s: dict, agotado: bool = False,
              frontera: bool = False) -> str:
    if not historial:
        return "No se pudo sondear"
    if agotado:
        # Decir «la calidad cae» cuando en realidad nos quedamos sin pasos es
        # mentir sobre la pelicula: no se llego a probar la horquilla entera.
        probados = sorted(i.crf for i in historial)
        return (f"La busqueda se quedo corta: se probaron los CRF "
                f"{probados[0]}-{probados[-1]} sin dar con uno que cumpla, y se "
                f"agoto el presupuesto de pasos. Reintentala para sondearla "
                f"desde cero.")
    if frontera:
        # No se le puede echar la culpa al ultimo VMAF medido: la busqueda
        # rebota entre subir CRF (mas ahorro, menos calidad) y bajarlo (al
        # reves) hasta pedir un CRF que ya se probo. Se cuentan los dos
        # lados de la frontera, no solo el que se midio en ultimo lugar.
        # Y hay que contarlos bien: el intento de MEJOR VMAF no es el otro
        # lado de la frontera. El VMAF solo se mide cuando el ahorro ya ha
        # pasado, asi que todos los que tienen VMAF ahorran de sobra, y decir
        # de uno de ellos que «no llega al ahorro» seria falso. El otro lado
        # es el CRF mas alto que se quedo corto de ahorro: ese al que nunca
        # se le llego a mirar la calidad.
        ahorran = [i for i in historial if i.vmaf is not None]
        no_ahorran = [i for i in historial if i.vmaf is None]
        if ahorran and no_ahorran:
            barato = min(ahorran, key=lambda i: i.crf)      # el que si ahorra
            corto = max(no_ahorran, key=lambda i: i.crf)    # el que casi
            return (f"No hay hueco entre los dos umbrales: el CRF {corto.crf} "
                    f"solo ahorra {corto.ahorro * 100:.0f} % (hace falta "
                    f"{s['ahorro_minimo'] * 100:.0f} %), y el siguiente que si "
                    f"ahorra, el CRF {barato.crf} "
                    f"({barato.ahorro * 100:.0f} %), ya se queda en VMAF "
                    f"{barato.vmaf:.1f} (minimo {s['vmaf_minimo']}). La "
                    f"frontera cae entre dos enteros.")
        probados = sorted(i.crf for i in historial)
        return (f"La busqueda se quedo acorralada entre los CRF "
                f"{probados[0]}-{probados[-1]} sin dar con uno que cumpla "
                f"ahorro y calidad a la vez.")
    mejor_ahorro = max(historial, key=lambda i: i.ahorro)
    if mejor_ahorro.ahorro < s["ahorro_minimo"]:
        return (f"Ni al CRF {s['crf_maximo']} baja lo suficiente: el mejor caso "
                f"ahorra solo {mejor_ahorro.ahorro * 100:.0f} % "
                f"(minimo {s['ahorro_minimo'] * 100:.0f} %). "
                f"Fuente ya eficiente o con mucho grano.")
    con_vmaf = [i for i in historial if i.vmaf is not None]
    if con_vmaf:
        mejor_v = max(con_vmaf, key=lambda i: i.vmaf or 0)
        return (f"Adelgaza, pero la calidad cae: mejor VMAF {mejor_v.vmaf:.1f} "
                f"(minimo {s['vmaf_minimo']}) a CRF {mejor_v.crf}.")
    return "No se encontro un CRF que cumpla ahorro y calidad a la vez"


# Margen por debajo del mejor tramo a partir del cual se descarta una muestra.
# La variacion legitima entre escenas de una misma codificacion a CRF fijo esta
# en unos pocos puntos; caidas de 15 o mas son desalineacion, no calidad.
MARGEN_DESCARTE = 15.0


@dataclass
class MedidaCalidad:
    """Resultado de medir el fichero ya codificado. Lleva su propia confianza."""
    vmaf: float | None
    medidos: int
    total: int
    descartados: int = 0

    @property
    def fiable(self) -> bool:
        """Con la mitad o menos de las muestras, el numero dice poco."""
        return self.vmaf is not None and self.medidos > self.total // 2

    def __str__(self) -> str:
        if self.vmaf is None:
            return f"no se pudo medir ninguna de las {self.total} muestras"
        etiqueta = f"VMAF {self.vmaf:.2f}"
        usadas = self.total - self.descartados
        if self.medidos < self.total:
            etiqueta += f" ({self.medidos} de {self.total} muestras"
            if self.descartados:
                etiqueta += f", {self.descartados} descartadas por desalineacion"
            etiqueta += ")"
        return etiqueta


def medir_calidad_real(original: str, codificado: str,
                       n_segmentos: int | None = None,
                       progreso: Callable[[str, float], None] | None = None,
                       cancelar: Callable[[], bool] | None = None) -> MedidaCalidad:
    """VMAF del fichero YA CODIFICADO contra su original.

    La sonda solo proyecta desde unas muestras; esto mide el resultado de verdad.

    Toma **mas puntos y corridos media rejilla** respecto a los de la sonda: si
    midiera en los mismos sitios no seria una comprobacion, seria repetir la
    misma pregunta y obtener, claro, la misma respuesta.

    Devuelve None si la medida no sale fiable, en vez de un numero inventado.
    """
    cfg = config()
    s = cfg.sonda_de(motor.actual())
    avisa = progreso or (lambda _t, _f: None)
    n_seg = int(n_segmentos or s.get("segmentos_calidad", 5))
    dur_seg = float(s["duracion_segmento"])

    info = ffmpeg.analizar(original)
    if info.duracion <= 0:
        # Quien llama (nucleo/cola.py) hace `medida.fiable` sin comprobar
        # nada antes: devolver None aqui reventaria con AttributeError en
        # vez de con el mensaje claro que ya sabe dar `MedidaCalidad`.
        return MedidaCalidad(None, 0, n_seg)

    tasa = ffmpeg.cadencia(original)
    puntos: list[float] = []
    for i, t in enumerate(_instantes(info.duracion, n_seg, desfase=0.5)):
        if cancelar and cancelar():
            raise ffmpeg.CancelarCodificacion("medida de calidad")
        avisa(f"Midiendo calidad real {i + 1}/{n_seg}", (i + 1) / (n_seg + 1))
        try:
            # una sola orden para los dos ficheros, recortando por marcas
            # absolutas: buscar por separado los desfasa un fotograma
            puntos.append(ffmpeg.vmaf_de_tramo(codificado, original, t, dur_seg,
                                               fps=tasa))
        except ffmpeg.EstacionPerdida:
            # Si se pierde la estación no es un tramo desalineado: se propaga.
            raise
        except ffmpeg.FalloFfmpeg:
            # Un tramo que no se deja medir no invalida los demas. Pasa cuando
            # el original trae marcas duplicadas: al codificar, ffmpeg descarta
            # esos fotogramas, y a partir de ahi el codificado ya no cuadra
            # fotograma a fotograma con el original en ese punto concreto.
            continue
    if not puntos:
        return MedidaCalidad(None, 0, n_seg)

    # Segundo filtro, y el que de verdad limpia: **la desalineacion solo puede
    # bajar la puntuacion, nunca subirla**. Asi que dentro de una misma pelicula
    # codificada a CRF fijo, los tramos mas altos son los fiables, y una caida
    # de 15 puntos respecto al mejor no es una escena mas dificil: es una
    # comparacion que se ha ido de sitio.
    #
    # Si la codificacion fuese mala de verdad lo seria de forma pareja, el mejor
    # tramo tambien puntuaria bajo, y no se descartaria nada.
    mejor = max(puntos)
    buenos = [p for p in puntos if p >= mejor - MARGEN_DESCARTE]
    return MedidaCalidad(sum(buenos) / len(buenos), len(buenos), n_seg,
                         descartados=len(puntos) - len(buenos))


def _borrar(ruta: str) -> None:
    try:
        os.remove(ruta)
    except OSError:
        pass
