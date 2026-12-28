# -*- coding: utf-8 -*-
"""Hilo de recompresión: envuelve el `Orquestador` de kompressor.

Replica su `bucle()` sin interfaz: completa las obras pendientes, toma el
`Lock` de CPU compartido con las sondas sueltas, saca el siguiente trabajo y
lo procesa. Aprobar una sustitución es E/S y corre en otro hilo, de uno en uno.
"""
from __future__ import annotations

import os
import queue
import sys
import threading
import time
import traceback
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any, Callable

from nucleo import ffmpeg, motor, obras, reemplazo
from nucleo.bd import BaseCatalogo, BaseJournal
from nucleo.cola import Orquestador
from nucleo.config import config

# Vigencia del estado de la estación GPU y espera máxima la primera vez que se
# pide (el núcleo consulta /status con un plazo de 2 s).
_VIGENCIA_STATION_S = 30.0
_ESPERA_PRIMERA_STATION_S = 1.0

_DIAS_RETENCION_DEFECTO = 30
_INTERVALO_PURGA_DEFECTO = 3600


def _cfg_papelera() -> dict:
    return config().get("papelera") or {}


def _dias_retencion() -> int:
    """Días efectivos de retención; 0 si el valor no sirve (no se purga nada)."""
    valor = _cfg_papelera().get("dias_retencion", _DIAS_RETENCION_DEFECTO)
    if isinstance(valor, bool) or not isinstance(valor, int) or valor <= 0:
        return 0
    return valor


def _intervalo_purga() -> float:
    valor = _cfg_papelera().get("intervalo_purga_s", _INTERVALO_PURGA_DEFECTO)
    if isinstance(valor, bool) or not isinstance(valor, (int, float)) \
            or valor <= 0:
        return float(_INTERVALO_PURGA_DEFECTO)
    return float(valor)


def _fila_a_dict(fila: Any) -> dict | None:
    if fila is None:
        return None
    return {clave: fila[clave] for clave in fila.keys()}


def _carpetas_estacion() -> list[str]:
    """Rutas absolutas que la estación debe ver, sin repetidas ni anidadas."""
    rutas = set()
    for fila in BaseCatalogo().raices():
        ruta = fila["ruta"]
        if ruta:
            rutas.add(os.path.normpath(os.path.abspath(str(ruta))))
    rutas.add(os.path.normpath(os.path.abspath(str(config().trabajo))))
    ordenadas = sorted(rutas)

    def contiene(base: str, ruta: str) -> bool:
        partes_base = Path(base).parts
        partes_ruta = Path(ruta).parts
        return (len(partes_base) < len(partes_ruta)
                and partes_ruta[:len(partes_base)] == partes_base)

    return [ruta for ruta in ordenadas
            if not any(contiene(otra, ruta) for otra in ordenadas
                       if otra != ruta)]


class Recompresion:
    """Trabajos de recompresión completos sobre el journal de kompressor."""

    def __init__(self, cpu: threading.Lock,
                 orquestador_factory: Callable[[], Orquestador] | None = None,
                 sondas=None) -> None:
        self.cpu = cpu
        self._sondas = sondas
        self._lock = threading.RLock()
        self._cv = threading.Condition(self._lock)
        self._parar_evento = threading.Event()
        self._paused = False
        self._current: int | None = None
        self._progress: dict | None = None
        self._hilo: threading.Thread | None = None
        self._papelera_lock = threading.Lock()
        self._hilo_papelera: threading.Thread | None = None
        self._aprobaciones: queue.Queue[int] = queue.Queue()
        self._hilo_aprobaciones: threading.Thread | None = None
        self._station_lock = threading.Lock()
        self._station_cache: tuple[float, dict] | None = None
        self._station_hilo: threading.Thread | None = None

        self.journal: BaseJournal | None = None
        if orquestador_factory is not None:
            self.orquestador = orquestador_factory()
            j = getattr(self.orquestador, "journal", None)
            if j is not None:
                self.journal = j
        if self.journal is None:
            self.journal = BaseJournal()
        if orquestador_factory is None:
            self.orquestador = Orquestador(
                journal=self.journal,
                al_avanzar=self._al_avanzar,
                al_cambiar_estado=lambda _i, _e: None)

    # -- arranque y control ------------------------------------------------
    def arrancar(self) -> None:
        with self._lock:
            if self._hilo is not None and self._hilo.is_alive():
                return
            self._parar_evento.clear()
            try:
                reemplazo.recuperar_sustituciones(self.journal)
            except Exception as e:  # noqa: BLE001 - el arranque no muere por esto
                print(f"Aviso: no pude recuperar sustituciones al arrancar: "
                      f"{e}", file=sys.stderr)
            self._hilo = threading.Thread(target=self._bucle,
                                          name="recompresion", daemon=True)
            self._hilo.start()
            self._hilo_papelera = threading.Thread(
                target=self._bucle_papelera, name="papelera", daemon=True)
            self._hilo_papelera.start()

    def parar(self) -> None:
        self._parar_evento.set()
        with self._cv:
            self._cv.notify_all()
        self.orquestador.abortar()
        hilo = self._hilo
        if hilo is not None and hilo is not threading.current_thread():
            hilo.join()
        hilo_papelera = self._hilo_papelera
        if (hilo_papelera is not None
                and hilo_papelera is not threading.current_thread()):
            hilo_papelera.join()

    def pausar(self) -> None:
        with self._cv:
            self._paused = True
            self._cv.notify_all()
        self.orquestador.parar()

    def reanudar(self) -> None:
        with self._cv:
            self._paused = False
            self._cv.notify_all()
        self.orquestador.reanudar()

    def _al_avanzar(self, avance) -> None:
        with self._lock:
            self._progress = {
                "trabajo_id": avance.trabajo_id,
                "fase": avance.fase,
                "texto": avance.texto,
                "fraccion": avance.fraccion,
                "fps": avance.fps,
            }

    def _sondas_esperan(self) -> bool:
        if self._sondas is None:
            return False
        try:
            return bool(self._sondas.hay_pendientes())
        except Exception as e:  # noqa: BLE001
            print(f"Aviso: no pude mirar si quedan sondas: {e}", file=sys.stderr)
            return False

    def _bucle(self) -> None:
        try:
            self.orquestador.completar_obras()
        except Exception:  # noqa: BLE001 - una obra rota no para la cola
            print("Aviso: fallo al completar obras:\n"
                  f"{traceback.format_exc(limit=3)}", file=sys.stderr)

        while not self._parar_evento.is_set():
            with self._lock:
                pausado = self._paused
            if pausado:
                with self._cv:
                    self._cv.wait(timeout=5.0)
                continue

            # Ceder el turno a las sondas antes de volver a coger la CPU: el
            # Lock no es justo y este hilo lo soltaria y volveria a pedirlo sin
            # dar tiempo a que despierten.
            while (not self._parar_evento.is_set()
                   and self._sondas_esperan()):
                with self._cv:
                    if not self._parar_evento.is_set():
                        self._cv.wait(timeout=1.0)

            trabajo = None
            esperar = False
            with self.cpu:
                if self._parar_evento.is_set():
                    break
                with self._lock:
                    if self._paused:
                        continue
                try:
                    trabajo = self.journal.siguiente_pendiente()
                except Exception as e:  # noqa: BLE001
                    print("Error: no pude obtener el siguiente trabajo:\n"
                          f"{traceback.format_exc(limit=3)}", file=sys.stderr)
                    esperar = True
                if trabajo is not None:
                    tid = int(trabajo["id"])
                    with self._lock:
                        self._current = tid
                        self._progress = None
                    try:
                        self.orquestador.procesar(trabajo)
                    except Exception as e:  # noqa: BLE001 - el hilo no puede morir
                        print(f"Error: fallo inesperado procesando el trabajo "
                              f"#{tid}: {type(e).__name__}: {e}\n"
                              f"{traceback.format_exc(limit=3)}", file=sys.stderr)
                        try:
                            self.journal.actualizar(
                                tid, estado="error",
                                mensaje=f"fallo inesperado: {e}"[:500])
                        except Exception as e2:  # noqa: BLE001
                            print(f"Error: tampoco pude anotar el fallo del "
                                  f"trabajo #{tid}: {type(e2).__name__}: {e2}",
                                  file=sys.stderr)
                        esperar = True
                    finally:
                        with self._lock:
                            self._current = None
                            self._progress = None

            if esperar:
                with self._cv:
                    if not self._parar_evento.is_set():
                        self._cv.wait(timeout=5.0)
                continue
            if trabajo is None:
                with self._cv:
                    if not self._parar_evento.is_set():
                        self._cv.wait(timeout=5.0)

    # -- trabajos ----------------------------------------------------------
    def _peli(self, ruta: str, titulo: str) -> dict[str, Any]:
        ruta = os.path.normpath(ruta)
        st = os.stat(ruta)
        tamano = st.st_size
        raiz = reemplazo.raiz_de(ruta)
        obra, temporada, episodio = obras.derivar(
            ruta, raiz or os.path.dirname(ruta))
        peli: dict[str, Any] = {
            "ruta_local": ruta,
            "ruta_remota": None,
            "titulo": titulo or os.path.basename(ruta),
            "obra": obra,
            "temporada": temporada,
            "episodio": episodio,
            "tamano": tamano,
            "mtime": st.st_mtime,
            "tamano_origen_codificado": tamano,
            "mtime_origen_codificado": st.st_mtime,
            "existe": 1,
            "origen": "ffprobe",
        }
        try:
            info = ffmpeg.analizar(ruta)
        except ffmpeg.FalloFfmpeg as e:
            print(f"Aviso: {ruta} sin vídeo analizable, se encola sin metadatos: "
                  f"{e}", file=sys.stderr)
            return peli
        peli.update({
            "codec": info.codec_video.lower(),
            "contenedor": info.contenedor,
            "duracion": info.duracion,
            "ancho": info.ancho,
            "alto": info.alto,
            "fps": info.fps,
            "idiomas_audio": ",".join(sorted({p.idioma or "?" for p in info.audio})),
            "n_audio": len(info.audio),
            "n_subs": len(info.subtitulos),
        })
        return peli

    def encolar(self, ruta: str, titulo: str) -> dict:
        peli = self._peli(ruta, titulo)
        tid = self.journal.encolar(peli)
        self.journal.actualizar(
            tid, tamano_origen_codificado=peli["tamano_origen_codificado"],
            mtime_origen_codificado=peli["mtime_origen_codificado"])
        with self._cv:
            self._cv.notify_all()
        return _fila_a_dict(self.journal.trabajo(tid))

    def listar(self) -> list[dict]:
        return [_fila_a_dict(f) for f in self.journal.todos()]

    def obtener(self, id: int) -> dict | None:
        fila = self.journal.trabajo(id)
        if fila is None:
            return None
        trabajo = _fila_a_dict(fila)
        trabajo["eventos"] = [_fila_a_dict(e) for e in self.journal.eventos(id)]
        return trabajo

    def aprobar(self, id: int) -> tuple[int, dict]:
        fila = self.journal.trabajo(id)
        if fila is None:
            return 404, {"error": "trabajo inexistente"}
        with self.journal.con:
            cur = self.journal.con.execute(
                "UPDATE trabajos SET estado='sustituyendo' "
                "WHERE id=? AND estado='revision'", (id,))
        if cur.rowcount != 1:
            actual = self.journal.trabajo(id) or fila
            return 409, {
                "error": f"el trabajo está en {actual['estado']}, no en revision",
                "estado": actual["estado"],
            }
        self._encolar_aprobacion(id)
        return 202, _fila_a_dict(self.journal.trabajo(id))

    def rechazar(self, id: int, motivo: str) -> tuple[int, dict]:
        fila = self.journal.trabajo(id)
        if fila is None:
            return 404, {"error": "trabajo inexistente"}
        if fila["estado"] != "revision":
            return 409, {
                "error": f"el trabajo está en {fila['estado']}, no en revision",
                "estado": fila["estado"],
            }
        self.orquestador.rechazar(id, motivo)
        return 200, _fila_a_dict(self.journal.trabajo(id))

    def reintentar(self, id: int) -> tuple[int, dict]:
        fila = self.journal.trabajo(id)
        if fila is None:
            return 404, {"error": "trabajo inexistente"}
        if fila["estado"] != "error":
            return 409, {
                "error": f"el trabajo está en {fila['estado']}, no en error",
                "estado": fila["estado"],
            }
        self.journal.reintentar([id])
        with self._cv:
            self._cv.notify_all()
        return 202, _fila_a_dict(self.journal.trabajo(id))

    def quitar(self, id: int) -> tuple[int, dict | None]:
        fila = self.journal.trabajo(id)
        if fila is None:
            return 404, None
        with self._lock:
            en_marcha = self._current == id
        if fila["estado"] == "sustituyendo":
            return 409, {"error": "el trabajo está en sustituyendo",
                         "estado": fila["estado"]}
        if en_marcha:
            return 409, {"error": "el trabajo está en marcha",
                         "estado": fila["estado"]}
        quitados, ficheros, vetados = self.journal.quitar([id])
        for fichero in ficheros:
            try:
                os.remove(fichero)
            except OSError as e:
                print(f"Aviso: no pude borrar el codificado {fichero}: {e}",
                      file=sys.stderr)
        if quitados:
            return 204, None
        if vetados:
            return 409, {"error": "no se puede quitar un trabajo aprobado",
                         "estado": fila["estado"]}
        return 404, None

    # -- papelera ----------------------------------------------------------
    def papelera(self) -> list[dict]:
        dias = _dias_retencion()
        salida: list[dict] = []
        for fila in self.journal.papelera_viva():
            caduca_en = None
            if dias > 0 and fila["movido_en"]:
                try:
                    movido = datetime.fromisoformat(fila["movido_en"])
                    if movido.tzinfo is None:
                        movido = movido.astimezone()
                    caduca_en = (movido + timedelta(days=dias)).isoformat()
                except (TypeError, ValueError, OverflowError):
                    print(f"Aviso: movido_en ilegible en la papelera "
                          f"#{fila['id']}: {fila['movido_en']!r}",
                          file=sys.stderr)
            salida.append({
                "id": fila["id"],
                "trabajo_id": fila["trabajo_id"],
                "titulo": fila["titulo"],
                "tamano": fila["tamano"],
                "tamano_nuevo": fila["tamano_nuevo"],
                "movido_en": fila["movido_en"],
                "caduca_en": caduca_en,
            })
        return salida

    def purgar_caducados(self, ahora_dt: datetime | None = None) -> tuple[int, int, list[str]]:
        with self._papelera_lock:
            dias = _dias_retencion()
            if dias <= 0:
                print("Aviso: papelera.dias_retencion debe ser un entero "
                      "positivo; la purga automática no borra nada hasta "
                      "corregirlo.", file=sys.stderr)
                return 0, 0, []
            filas = []
            for fila in self.journal.papelera_caducada(dias, ahora_dt):
                # Sin el H.265 en el sitio del original, el de la papelera es la
                # única copia de la película: no se borra.
                if reemplazo.estorba_al_deshacer(fila) is None:
                    print(f"Aviso: papelera #{fila['id']}: el H.265 ya no está "
                          f"en el sitio del original; no borro "
                          f"{fila['destino_local']}, que es la única copia.",
                          file=sys.stderr)
                    continue
                filas.append(fila)
            borrados, bytes_, errores = reemplazo.purgar(filas, self.journal)
            for error in errores:
                print(f"Aviso: papelera: {error}", file=sys.stderr)
            if filas:
                vivas = {f["id"] for f in self.journal.papelera_viva()}
                for fila in filas:
                    if fila["id"] in vivas:
                        continue
                    self.journal.registrar(
                        int(fila["trabajo_id"]), "papelera",
                        f"Original borrado de la papelera tras {dias} días "
                        f"({ffmpeg._bulto(int(fila['tamano'] or 0))})")
            return borrados, bytes_, errores

    def deshacer(self, id_fila: int) -> tuple[int, dict]:
        with self._papelera_lock:
            fila = self.journal.con.execute(
                "SELECT * FROM papelera WHERE id=? AND purgado_en IS NULL",
                (id_fila,)).fetchone()
            if fila is None:
                return 404, {"error": "esa entrada ya no está en la papelera"}
            trabajo = self.journal.trabajo(int(fila["trabajo_id"]))
            estado = trabajo["estado"] if trabajo is not None else None
            if estado != "aprobado":
                return 409, {
                    "error": f"el trabajo está en {estado}, no en aprobado",
                    "estado": estado,
                }
            ok, mensaje = reemplazo.deshacer(fila, retirar_codificado=True)
            tid = int(fila["trabajo_id"])
            if not ok:
                if reemplazo.estorba_al_deshacer(fila) is None:
                    # El H.265 ya se borró y el original no llegó a volver: sacar
                    # el trabajo de «aprobado» para que la purga no lo toque.
                    aviso = (f"deshacer a medias: el original sigue en "
                             f"{fila['destino_local']}; devuélvelo a mano")
                    self.journal.actualizar(tid, estado="error", mensaje=aviso)
                    self.journal.registrar(tid, "papelera", f"{aviso} ({mensaje})")
                    return 409, {"error": f"{aviso}: {mensaje}"}
                return 409, {"error": mensaje}
            self.journal.quitar_de_papelera(id_fila)
            self.journal.actualizar(
                tid, estado="rechazado",
                mensaje="deshecho: original restaurado")
            self.journal.registrar(
                tid, "papelera",
                "Deshecho desde la web: original restaurado y H.265 borrado")
            return 200, _fila_a_dict(self.journal.trabajo(tid))

    def _bucle_papelera(self) -> None:
        while not self._parar_evento.is_set():
            try:
                self.purgar_caducados()
            except Exception:  # noqa: BLE001 - una pasada rota no para el hilo
                print("Error: fallo al purgar la papelera:\n"
                      f"{traceback.format_exc(limit=5)}", file=sys.stderr)
            if self._parar_evento.wait(_intervalo_purga()):
                break

    def _station_info(self) -> dict:
        """Estado de la estación GPU sin bloquear /status.

        La consulta a la estación puede tardar el plazo entero del cliente si no
        responde, y el núcleo pide /status con un plazo de 2 s: se refresca
        en un hilo aparte y se devuelve lo último conocido (la primera vez se
        espera como mucho _ESPERA_PRIMERA_STATION_S).
        """
        lanzado = False
        with self._station_lock:
            cache = self._station_cache
            vigente = (cache is not None and
                       time.monotonic() - cache[0] < _VIGENCIA_STATION_S)
            if not vigente and (self._station_hilo is None
                                or not self._station_hilo.is_alive()):
                self._station_hilo = threading.Thread(
                    target=self._refrescar_station, daemon=True,
                    name="estado-estacion")
                self._station_hilo.start()
                lanzado = True
            hilo = self._station_hilo
        if cache is None and lanzado:
            hilo.join(timeout=_ESPERA_PRIMERA_STATION_S)
            with self._station_lock:
                cache = self._station_cache
        if cache is None:
            return {"configured": motor.estacion() is not None,
                    "available": False, "gpu": "", "url": ""}
        return dict(cache[1])

    def _refrescar_station(self) -> None:
        est = motor.estacion()
        if est is None:
            info = {"configured": False, "available": False,
                    "gpu": "", "url": ""}
        else:
            disponible, gpu = est.resumen()
            info = {"configured": True, "available": disponible,
                    "gpu": gpu, "url": est.url}
        with self._station_lock:
            self._station_cache = (time.monotonic(), info)

    def estado(self) -> dict:
        with self._lock:
            pausado = self._paused
            actual = self._current
            progreso = dict(self._progress) if self._progress is not None else None
            vivo = bool(self._hilo is not None and self._hilo.is_alive())
        engine = None
        if actual is not None:
            fila = self.journal.trabajo(actual)
            if fila is not None:
                engine = fila["motor"] or "cpu"
        entradas, bytes_ = self.journal.resumen_papelera()
        return {
            "paused": pausado,
            "current": actual,
            "progress": progreso,
            "worker_alive": vivo,
            "counts": self.journal.cuentas(),
            "saving": self.journal.resumen_ahorro(),
            "trash": {
                "entries": entradas,
                "bytes": bytes_,
                "retention_days": _dias_retencion(),
            },
            "engine": engine,
            "station": self._station_info(),
            "folders": _carpetas_estacion(),
        }

    # -- sustituciones en segundo plano ------------------------------------
    def _encolar_aprobacion(self, id: int) -> None:
        with self._lock:
            if (self._hilo_aprobaciones is None
                    or not self._hilo_aprobaciones.is_alive()):
                self._hilo_aprobaciones = threading.Thread(
                    target=self._bucle_aprobaciones,
                    name="aprobaciones", daemon=True)
                self._hilo_aprobaciones.start()
        self._aprobaciones.put(id)

    def _bucle_aprobaciones(self) -> None:
        while True:
            id = self._aprobaciones.get()
            try:
                self.orquestador.aprobar(id)
            except Exception as e:  # noqa: BLE001 - un fallo no para el hilo
                try:
                    self.journal.actualizar(
                        id, estado="error",
                        mensaje=f"fallo al sustituir: {e}"[:500])
                except Exception as e2:  # noqa: BLE001
                    print(f"Error: no pude anotar en el journal el fallo de "
                          f"sustitución del trabajo #{id} (estado): "
                          f"{type(e2).__name__}: {e2}", file=sys.stderr)
                try:
                    self.journal.registrar(
                        id, "sustitucion",
                        f"Fallo: {type(e).__name__}: {e}\n"
                        f"{traceback.format_exc(limit=3)}")
                except Exception as e2:  # noqa: BLE001
                    print(f"Error: no pude anotar en el journal el fallo de "
                          f"sustitución del trabajo #{id} (evento): "
                          f"{type(e2).__name__}: {e2}", file=sys.stderr)
