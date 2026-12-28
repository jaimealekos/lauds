# -*- coding: utf-8 -*-
"""Orquestador de la tuberia. No sabe nada de Qt: habla por llamadas de vuelta.

    pendiente -> sondando -> codificando -> verificando -> subtitulos -> revision
                    |                          |
                    v                          v
               no_rentable                   error

De `revision` no se sale solo: espera tu visto bueno. Aprobar dispara la
sustitucion; rechazar tira el resultado y deja el original intacto.
"""
from __future__ import annotations

import os
import sqlite3
import sys
import traceback
from dataclasses import dataclass
from typing import Callable

from . import codificar, ffmpeg, motor, reemplazo, sonda, subtitulos, verificar
from .bd import BaseJournal
from .config import config


def _lo_que_se_probo(historial: list[sonda.Intento]) -> str:
    """Resume el historial de la sonda para dejarlo en la bitacora.

    Una serie con todos los episodios codificados igual tuvo un episodio
    descartado por un margen de decimas, y al ir a mirar por que solo quedaba
    el motivo final: los CRF que se probaron, con su ahorro y su VMAF, se
    habian perdido. Sin ese rastro, un descarte injusto es indistinguible de
    uno legitimo en cuanto pasan unos dias, porque no hay con que compararlo.
    """
    return "; ".join(
        f"CRF {i.crf}: ahorro {i.ahorro * 100:.1f} %" +
        (f", VMAF {i.vmaf:.2f}" if i.vmaf is not None else ", sin medir calidad")
        for i in historial)


def _sitio_que_falta(origen: str, con_enderezado: bool = False) -> str:
    """Mensaje si no cabe el fichero nuevo, o cadena vacia si cabe.

    Quedarse sin disco a mitad de una codificacion de tres horas deja un fichero
    truncado y tira el trabajo entero. Mirarlo antes cuesta una llamada: se pide
    el tamaño del original —el nuevo casi siempre sale mas pequeño, pero no hay
    garantia— mas un margen para lo que la sonda deje por medio.
    """
    import shutil
    cfg = config()
    margen = int(cfg.get("codificacion", {}).get("margen_disco_gb", 5)) * 2**30
    try:
        # Con enderezado por medio caben DOS copias a la vez: el intermedio con
        # las marcas rehechas, que ocupa como el original, y el codificado que
        # se escribe leyendolo. El intermedio se borra al acabar, pero mientras
        # tanto esta ahi, y quedarse sin disco a mitad tira las dos cosas.
        necesario = os.path.getsize(origen) * (2 if con_enderezado else 1) + margen
        libre = shutil.disk_usage(str(cfg.trabajo)).free
    except OSError:
        return ""                    # si no se puede mirar, no se bloquea nada
    if libre >= necesario:
        return ""
    return (f"no cabe: en {cfg.trabajo} quedan {libre / 2**30:.1f} GB y hacen "
            f"falta {necesario / 2**30:.1f} GB. Haz sitio y reintentala.")


@dataclass
class Avance:
    trabajo_id: int
    fase: str
    texto: str
    fraccion: float = 0.0
    fps: float = 0.0


class Orquestador:
    """Procesa trabajos uno a uno. Pensado para vivir en un hilo aparte."""

    def __init__(self,
                 journal: BaseJournal | None = None,
                 al_avanzar: Callable[[Avance], None] | None = None,
                 al_cambiar_estado: Callable[[int, str], None] | None = None) -> None:
        self.journal = journal or BaseJournal()
        self._al_avanzar = al_avanzar or (lambda _a: None)
        self._al_cambiar = al_cambiar_estado or (lambda _i, _e: None)
        self._parar = False
        self._cancelar_actual = False

    # -- control -----------------------------------------------------------
    def parar(self) -> None:
        """Termina la pelicula en curso y no empieza otra."""
        self._parar = True

    def abortar(self) -> None:
        """Corta tambien la pelicula en curso."""
        self._parar = True
        self._cancelar_actual = True

    def reanudar(self) -> None:
        self._parar = False
        self._cancelar_actual = False

    @property
    def parando(self) -> bool:
        return self._parar

    def _cancelado(self) -> bool:
        return self._cancelar_actual

    # -- utilidades internas ----------------------------------------------
    def _estado(self, trabajo_id: int, estado: str, **campos) -> None:
        self.journal.actualizar(trabajo_id, estado=estado, **campos)
        self._al_cambiar(trabajo_id, estado)

    def _anota(self, trabajo_id: int, fase: str, texto: str,
               fraccion: float = 0.0, fps: float = 0.0) -> None:
        self.journal.registrar(trabajo_id, fase, texto)
        self._al_avanzar(Avance(trabajo_id, fase, texto, fraccion, fps))

    def _paso(self, trabajo_id: int, fase: str, texto: str,
              fraccion: float, fps: float = 0.0) -> None:
        """Progreso continuo: se muestra pero no ensucia el journal."""
        self._al_avanzar(Avance(trabajo_id, fase, texto, fraccion, fps))

    # -- bucle principal ---------------------------------------------------
    def bucle(self) -> int:
        """Procesa pendientes hasta agotarlos o hasta que le digan que pare."""
        self.completar_obras()
        hechos = 0
        while not self._parar:
            trabajo = self.journal.siguiente_pendiente()
            if trabajo is None:
                break
            self.procesar(trabajo)
            hechos += 1
        return hechos

    def completar_obras(self) -> int:
        """Rellena la obra de los trabajos encolados antes de que existiera.

        Quien venga de una version anterior tiene la cola llena de episodios sin
        obra, y sin ella no se hereda el CRF: cada uno volveria a sondear desde
        cero lo que su hermano ya midio. El dato esta en el catalogo, asi que
        basta con ir a buscarlo.
        """
        from .bd import BaseCatalogo, _etiqueta_de
        sin_obra = self.journal.con.execute(
            "SELECT id, ruta_local FROM trabajos WHERE obra IS NULL "
            "AND estado NOT IN ('aprobado','rechazado')").fetchall()
        if not sin_obra:
            return 0
        cat = BaseCatalogo()
        cambios = []
        for t in sin_obra:
            f = cat.por_ruta(t["ruta_local"])
            if f is None or not f["obra"]:
                continue
            cambios.append((f["obra"], _etiqueta_de(dict(f)), int(t["id"])))
        if cambios:
            with self.journal.con:
                self.journal.con.executemany(
                    "UPDATE trabajos SET obra=?, etiqueta=? WHERE id=?", cambios)
        return len(cambios)

    # -- una pelicula ------------------------------------------------------
    def _anunciar_pendientes(self) -> None:
        """Anuncia en la estación cuántos trabajos quedan y lo que tardarán."""
        try:
            pendientes = int(self.journal.cuentas().get("pendiente", 0))
            segundos = float((config().get("estacion") or {}).get(
                "segundos_por_trabajo", 600))
        except Exception as e:  # noqa: BLE001 - el anuncio no impide trabajar
            print(f"Aviso: no pude calcular los pendientes que anunciar: {e}",
                  file=sys.stderr)
            return
        motor.anunciar(pendientes, pendientes * segundos)

    def procesar(self, trabajo: sqlite3.Row) -> None:
        self._anunciar_pendientes()
        elegido = motor.elegir()
        nuevo = trabajo["fichero_nuevo"]
        if (nuevo and os.path.exists(nuevo)
                and trabajo["estado"] != "codificando"):
            # Ya hay un codificado: verificar y medir no dependen del CRF, y en
            # CPU no hace falta la estacion. El motor guardado se conserva.
            elegido = "cpu"
        with motor.usar(elegido):
            self._procesar(trabajo, elegido)

    def _procesar(self, trabajo: sqlite3.Row, elegido: str) -> None:
        tid = int(trabajo["id"])
        titulo = trabajo["titulo"] or os.path.basename(trabajo["ruta_local"])
        origen = trabajo["ruta_local"]

        try:
            if not os.path.exists(origen):
                self._estado(tid, "error", mensaje="el fichero original ya no esta")
                self._anota(tid, "error", f"No se encuentra {origen}")
                return

            # Subtitulos que no caben en el contenedor de salida. Se pregunta
            # ANTES de la sonda: el resultado tendria menos pistas que el
            # original, la verificacion lo rechazaria —con razon— y para
            # entonces ya se habrian gastado la medicion y la codificacion
            # enteras. Es un «no» que se puede dar en un segundo.
            perdidos = ffmpeg.subtitulos_que_se_pierden(origen)
            if perdidos:
                cuales = ", ".join(sorted({p.codec for p in perdidos}))
                motivo = (f"Se perderian {len(perdidos)} subtitulo(s) incrustado(s) "
                          f"({cuales}): ese formato no se puede llevar al "
                          f"contenedor de salida ni convertir a texto.")
                self._estado(tid, "no_rentable", mensaje=motivo)
                self._anota(tid, "subtitulos", motivo)
                return

            crf = trabajo["crf"]
            nuevo = trabajo["fichero_nuevo"]
            ya_codificado = bool(nuevo and os.path.exists(nuevo)
                                 and trabajo["estado"] != "codificando")

            # El CRF de x265 y el CQ de NVENC no son la misma escala: un
            # trabajo que cambio de motor vuelve a sondearse desde cero. Un
            # codificado que ya existe, en cambio, no se tira por haber
            # cambiado el motor elegido: se verifica con el motor guardado.
            anterior = trabajo["motor"] or "cpu"
            if crf is not None and anterior != elegido and not ya_codificado:
                crf = None
                self.journal.actualizar(
                    tid, motor=elegido, crf=None, vmaf=None,
                    ahorro_sondeado=None)
                self._anota(
                    tid, "sonda",
                    f"cambia el motor de {anterior} a {elegido}: se vuelve a "
                    f"sondear")
            else:
                self.journal.actualizar(
                    tid, motor=anterior if ya_codificado else elegido)

            # Si la app murio a media codificacion, lo que hay en el area de
            # trabajo esta a medias: no sirve y hay que rehacerlo. Un fichero
            # truncado pasaria a verificacion y fallaria por duracion, pero
            # mejor no gastar el viaje.
            if trabajo["estado"] == "codificando" and nuevo:
                if os.path.exists(nuevo):
                    try:
                        os.remove(nuevo)
                    except OSError:
                        pass
                self._anota(tid, "reanudacion",
                            "Codificacion interrumpida: se rehace desde cero")
                nuevo = None
                self.journal.actualizar(tid, fichero_nuevo=None, tamano_nuevo=None)

            # ---- 1. sonda ------------------------------------------------
            if crf is None:
                self._estado(tid, "sondando")
                sugerido = self.journal.crf_de_obra(
                    trabajo["obra"], tid, sonda.VERSION_SONDA, motor=elegido)
                self._anota(tid, "sonda",
                            f"Sondeando desde el CRF {sugerido} de la misma obra"
                            if sugerido is not None else
                            "Sondeando para decidir el CRF")
                res = sonda.sondear(
                    origen,
                    progreso=lambda t, f: self._paso(tid, "sonda", t, f),
                    cancelar=self._cancelado,
                    crf_sugerido=sugerido)
                if not res.rentable:
                    # `res.ahorro` en un resultado no rentable se queda en
                    # 0.0 porque nunca hubo un CRF ganador al que colgarselo,
                    # y guardar eso deja al episodio en la tabla comparativa
                    # de `_por_que_no_rentable.py` con un "0.0 %" de ahorro
                    # que es mentira: la sonda probo CRF que ahorraban un
                    # 20-30 % y lo descarto por la calidad, no por el tamano.
                    # El numero que de verdad sirve para comparar con los
                    # hermanos es el mejor ahorro que se llego a ver entre
                    # todos los intentos del historial.
                    mejor_ahorro = (max(i.ahorro for i in res.historial)
                                    if res.historial else None)
                    self._estado(tid, "no_rentable", mensaje=res.motivo,
                                 ahorro_sondeado=mejor_ahorro)
                    self._anota(tid, "sonda", f"Descartada: {res.motivo}")
                    # El motivo final por si solo no dice por cuanto fallo ni
                    # que otros CRF se llegaron a probar: sin esto, un
                    # descarte por decimas queda indistinguible de uno de
                    # verdad en cuanto se quiere auditar despues.
                    if res.historial:
                        self._anota(
                            tid, "sonda",
                            f"Lo que se probo -> {_lo_que_se_probo(res.historial)}")
                    return
                crf = res.crf
                self.journal.actualizar(
                    tid, crf=crf, vmaf=res.vmaf, ahorro_sondeado=res.ahorro,
                    tamano_original=res.tamano_original,
                    version_sonda=sonda.VERSION_SONDA)
                self._anota(tid, "sonda", res.motivo)
                # Mismo motivo que arriba: si hizo falta mas de un intento para
                # dar con el CRF bueno, conviene dejar constancia de todos, no
                # solo del ganador, para poder comparar mas tarde con otros
                # episodios de la misma obra. Con un solo intento no aporta
                # nada que el mensaje de arriba no diga ya.
                if len(res.historial) > 1:
                    self._anota(
                        tid, "sonda",
                        f"Lo que se probo -> {_lo_que_se_probo(res.historial)}")

            # ---- 2. codificacion -----------------------------------------
            if not nuevo or not os.path.exists(nuevo):
                # Un origen con las marcas de tiempo rotas no da error al
                # codificar: da una pelicula estropeada que la verificacion
                # rechaza al final. Se mira antes —cuesta medio segundo— y si
                # esta roto se endereza en vez de descartarlo.
                marcas = ffmpeg.marcas_rotas(origen)
                falta = _sitio_que_falta(origen, con_enderezado=bool(marcas))
                if falta:
                    self._estado(tid, "error", mensaje=falta)
                    self._anota(tid, "codificacion", falta)
                    return
                if marcas:
                    self._anota(tid, "enderezado",
                                f"Marcas de tiempo dañadas ({marcas}). Se "
                                f"endereza una copia antes de codificar; el "
                                f"contenido no se toca.")
                self._estado(tid, "codificando")
                destino = codificar.destino_provisional(tid, titulo, origen)
                self._anota(tid, "codificacion", f"Codificando a CRF {crf}")
                r = codificar.codificar(
                    origen, destino, int(crf), marcas=marcas,
                    progreso=lambda f, fps: self._paso(
                        tid, "codificacion", f"Codificando a CRF {crf}", f, fps),
                    cancelar=self._cancelado)
                nuevo = r.ruta
                campos = {"fichero_nuevo": nuevo, "tamano_nuevo": r.tamano}
                try:
                    st = os.stat(origen)
                    campos["tamano_origen_codificado"] = st.st_size
                    campos["mtime_origen_codificado"] = st.st_mtime
                except OSError:
                    pass
                self.journal.actualizar(tid, **campos)
                self._anota(tid, "codificacion",
                            f"Codificada en {r.segundos / 60:.0f} min a "
                            f"{r.fps_medio:.0f} fps de media")

            # ---- 3. verificacion -----------------------------------------
            self._estado(tid, "verificando")
            self._paso(tid, "verificacion", "Verificando el resultado", 0.3)
            veredicto = verificar.verificar(origen, nuevo)
            if not veredicto.pasa:
                self._estado(tid, "error", mensaje=veredicto.resumen())
                self._anota(tid, "verificacion", f"NO pasa: {veredicto.resumen()}")
                return
            self._paso(tid, "verificacion", "Decodificando una muestra", 0.7)
            ok, detalle = verificar.decodifica(nuevo)
            if not ok:
                self._estado(tid, "error",
                             mensaje=f"el resultado no decodifica limpio: {detalle}")
                self._anota(tid, "verificacion", f"Decodificacion sucia: {detalle}")
                return
            self.journal.actualizar(tid, tamano_nuevo=veredicto.tamano_nuevo)
            self._anota(tid, "verificacion", f"{veredicto.resumen()}; {detalle}")

            # La sonda proyecta desde 90 s de muestras; esto mide el resultado.
            # No suspende por si solo —el fichero existe y tienes el boton de
            # comparar—, pero si no llega al suelo hay que verlo bien claro.
            self._paso(tid, "verificacion", "Midiendo la calidad real", 0.85)
            medida = sonda.medir_calidad_real(
                origen, nuevo,
                progreso=lambda t, f: self._paso(tid, "verificacion", t, 0.7 + f * 0.3),
                cancelar=self._cancelado)
            suelo = float(config().sonda["vmaf_minimo"])
            if not medida.fiable:
                self._anota(tid, "verificacion",
                            f"Calidad real: {medida}. Usa la sonda y el "
                            f"boton de comparar.")
            else:
                self.journal.actualizar(tid, vmaf_real=medida.vmaf)
                if medida.vmaf < suelo:
                    self.journal.actualizar(
                        tid, mensaje=f"Aviso: calidad real {medida.vmaf:.1f}, por "
                                     f"debajo del suelo de {suelo:.0f}. Compara "
                                     f"antes de darla por buena.")
                    self._anota(tid, "verificacion",
                                f"Calidad real {medida}: NO llega al suelo "
                                f"de {suelo:.0f}")
                else:
                    self._anota(tid, "verificacion", f"Calidad real medida: {medida}")

            # ---- 4. subtitulos -------------------------------------------
            self._estado(tid, "subtitulos")
            self._paso(tid, "subtitulos", "Buscando subtitulos en español", 0.4)
            carpeta = codificar.carpeta_trabajo(tid, titulo)
            destino_srt = str(carpeta / f"{os.path.splitext(os.path.basename(nuevo))[0]}.srt")
            try:
                est = subtitulos.preparar(nuevo, destino_srt, ruta_original=origen)
                self.journal.actualizar(tid, srt=est.ruta,
                                        desfase_sub=est.desfase,
                                        estado_sub=est.estado)
                self._anota(tid, "subtitulos", est.mensaje or "sin subtitulos")
            except Exception as e:  # noqa: BLE001 - los subtitulos no tiran el codificado
                self.journal.actualizar(tid, estado_sub="ninguno")
                self._anota(tid, "subtitulos",
                            f"No se han podido preparar subtítulos "
                            f"({type(e).__name__}: {e}); el vídeo sigue a "
                            f"revisión sin subtítulo extra.")

            # ---- 5. a tu mesa --------------------------------------------
            self._estado(tid, "revision")
            self._anota(tid, "revision", "Listo para tu visto bueno")

        except ffmpeg.CancelarCodificacion:
            self._estado(tid, "pendiente", mensaje="cancelado, se reanudara")
            self._anota(tid, "cancelado", "Cancelado por el usuario")
        except ffmpeg.EstacionPerdida as e:
            # No es un error de la pelicula: sin estacion se reintenta luego.
            self._estado(tid, "pendiente",
                         mensaje="estación GPU perdida, se reintentará")
            self._anota(tid, "estacion", str(e))
        except ffmpeg.SeHaceMasGrande as e:
            # No es una averia: es la respuesta. La sonda dijo que compensaba y
            # la pelicula entera dice que no, asi que va al mismo sitio que
            # cualquier otra que no compensa, y no a la lista de errores.
            motivo = (f"{e}. Se abandona: comprimirla la hace mas grande. "
                      f"Fuente con mucho grano o ya eficiente.")
            self._estado(tid, "no_rentable", mensaje=motivo[:500])
            self._anota(tid, "codificacion", motivo)
        except Exception as e:  # noqa: BLE001 - la cola no puede morir por una pelicula
            self._estado(tid, "error", mensaje=str(e)[:500])
            self._anota(tid, "error", f"{type(e).__name__}: {e}\n"
                                      f"{traceback.format_exc(limit=3)}")

    # -- decisiones del usuario -------------------------------------------
    def aprobar(self, trabajo_id: int,
                progreso: Callable[[float, str], None] | None = None
                ) -> reemplazo.ResultadoSustitucion:
        t = self.journal.trabajo(trabajo_id)
        if t is None:
            return reemplazo.ResultadoSustitucion(False, mensaje="trabajo inexistente")
        if t["estado"] not in ("revision", "sustituyendo"):
            return reemplazo.ResultadoSustitucion(
                False, mensaje=f"no esta pendiente de revision (esta en {t['estado']})")
        if t["estado"] != "sustituyendo":
            self.journal.actualizar(trabajo_id, estado="sustituyendo")

        titulo = t["titulo"] or os.path.basename(t["ruta_local"])
        r = reemplazo.sustituir(trabajo_id, titulo, t["ruta_local"],
                                t["fichero_nuevo"], t["srt"], self.journal,
                                progreso=progreso)
        if r.ok:
            self._estado(trabajo_id, "aprobado", mensaje=r.mensaje)
            self._anota(trabajo_id, "sustitucion",
                        f"Sustituida. Original en la papelera: {r.papelera}")
            codificar.limpiar_trabajo(trabajo_id, titulo)
        elif r.recuperable:
            # El fichero codificado sigue ahi y sigue valiendo: se queda esperando
            # para que baste con volver a darle al boton. Mandarlo a `error` por
            # un parpadeo del SMB costaria otros cuarenta minutos de CPU.
            self._estado(trabajo_id, "revision", mensaje=r.mensaje)
            self._anota(trabajo_id, "sustitucion",
                        f"No pudo ser, se puede reintentar: {r.mensaje}")
        else:
            self._estado(trabajo_id, "error", mensaje=r.mensaje)
            self._anota(trabajo_id, "sustitucion", f"Fallo: {r.mensaje}")
        return r

    def rechazar(self, trabajo_id: int, motivo: str = "") -> None:
        t = self.journal.trabajo(trabajo_id)
        if t is None:
            return
        titulo = t["titulo"] or os.path.basename(t["ruta_local"])
        self._estado(trabajo_id, "rechazado",
                     mensaje=motivo or "rechazada tras revision")
        self._anota(trabajo_id, "revision",
                    f"Rechazada: {motivo or 'sin motivo'}. El original no se ha tocado.")
        codificar.limpiar_trabajo(trabajo_id, titulo)


def encolar_peliculas(peliculas: list[dict]) -> list[int]:
    """Da de alta en el journal las peliculas marcadas en la pantalla 1."""
    j = BaseJournal()
    return [j.encolar(p) for p in peliculas]
