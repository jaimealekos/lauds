# -*- coding: utf-8 -*-
"""Cola de sondas sueltas, con registro en disco y exclusión de CPU.

Cada sonda es un fichero JSON en su carpeta. El trabajador las ejecuta de una
en una: toma el `Lock` compartido con la recompresión mientras llama a
`sondear`, de modo que nunca se pisan la CPU.
"""
from __future__ import annotations

import copy
import dataclasses
import json
import os
import secrets
import sys
import threading
import time
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Callable

from nucleo import motor

ESTADOS = ("queued", "running", "done", "error", "cancelled")

_INTERVALO_PROGRESO = 1.0


def _ahora() -> str:
    return datetime.now(timezone.utc).isoformat(timespec="microseconds")


class Sondas:
    """Sondas sueltas: solo miden, no tocan el fichero original."""

    def __init__(self, carpeta: Path, cpu: threading.Lock,
                 sondear: Callable) -> None:
        self.carpeta = Path(carpeta)
        self.cpu = cpu
        self._sondear = sondear
        self._lock = threading.RLock()
        self._cv = threading.Condition(self._lock)
        self._registros: dict[str, dict] = {}
        self._cancelar: dict[str, threading.Event] = {}
        self._cargado = False
        self._parar_evento = threading.Event()
        self._hilo: threading.Thread | None = None
        self._ultimo_creado: datetime | None = None

    # -- arranque y parada -------------------------------------------------
    def _nuevo_instante(self) -> str:
        """Marca de creación monótona, para que el orden FIFO no empate."""
        t = datetime.now(timezone.utc)
        if self._ultimo_creado is not None and t <= self._ultimo_creado:
            t = self._ultimo_creado + timedelta(microseconds=1)
        self._ultimo_creado = t
        return t.isoformat(timespec="microseconds")

    def _cargar(self) -> None:
        with self._lock:
            if self._cargado:
                return
            self.carpeta.mkdir(parents=True, exist_ok=True)
            for p in sorted(self.carpeta.iterdir()):
                if not p.is_file():
                    continue
                if p.name.endswith(".tmp"):
                    try:
                        p.unlink()
                    except OSError as e:
                        print(f"Aviso: no pude borrar el temporal {p}: {e}",
                              file=sys.stderr)
                    continue
                if not p.name.endswith(".json"):
                    continue
                try:
                    datos = json.loads(p.read_text(encoding="utf-8"))
                    if not isinstance(datos, dict) or datos.get("state") not in ESTADOS:
                        raise ValueError("registro sin estado válido")
                except (OSError, UnicodeDecodeError, ValueError,
                        json.JSONDecodeError) as e:
                    destino = p.with_name(p.name + ".corrupto")
                    try:
                        os.replace(p, destino)
                    except OSError as e2:
                        print(f"Aviso: {p.name} corrupto y no pude apartarlo "
                              f"en {destino.name}: {e2}", file=sys.stderr)
                    else:
                        print(f"Aviso: {p.name} corrupto, apartado en "
                              f"{destino.name}: {e}", file=sys.stderr)
                    continue

                ident = datos.get("id")
                if not isinstance(ident, str) or not ident:
                    ident = p.stem
                rec = {
                    "id": ident,
                    "path": datos.get("path", ""),
                    "state": datos["state"],
                    "created_at": datos.get("created_at") or _ahora(),
                    "started_at": datos.get("started_at"),
                    "finished_at": datos.get("finished_at"),
                    "progress": datos.get("progress"),
                    "result": datos.get("result"),
                    "error": datos.get("error"),
                    "engine": datos.get("engine") or "cpu",
                }
                if rec["state"] == "running":
                    rec["state"] = "error"
                    rec["error"] = "interrumpida al reiniciar el servicio"
                    rec["finished_at"] = rec["finished_at"] or _ahora()
                    self._guardar(rec)
                self._registros[ident] = rec
                creado = rec["created_at"]
                if isinstance(creado, str):
                    try:
                        instante = datetime.fromisoformat(creado)
                        if instante.tzinfo is None:
                            instante = instante.replace(tzinfo=timezone.utc)
                        if self._ultimo_creado is None or instante > self._ultimo_creado:
                            self._ultimo_creado = instante
                    except ValueError:
                        pass
            self._cargado = True

    def arrancar(self) -> None:
        self._cargar()
        with self._lock:
            if self._hilo is not None and self._hilo.is_alive():
                return
            self._parar_evento.clear()
            self._hilo = threading.Thread(target=self._bucle,
                                          name="sondas", daemon=True)
            self._hilo.start()

    def parar(self, espera: float = 10) -> None:
        self._cargar()
        self._parar_evento.set()
        with self._cv:
            self._cv.notify_all()
        hilo = self._hilo
        if hilo is not None and hilo is not threading.current_thread():
            hilo.join(timeout=espera)

    # -- API pública -------------------------------------------------------
    def crear(self, ruta: str) -> dict:
        self._cargar()
        with self._lock:
            ident = secrets.token_hex(6)
            while ident in self._registros:
                ident = secrets.token_hex(6)
            rec = {
                "id": ident,
                "path": ruta,
                "state": "queued",
                "created_at": self._nuevo_instante(),
                "started_at": None,
                "finished_at": None,
                "progress": None,
                "result": None,
                "error": None,
                "engine": None,
            }
            self._registros[ident] = rec
            self._guardar(rec)
            self._cv.notify_all()
            return copy.deepcopy(rec)

    def listar(self) -> list[dict]:
        self._cargar()
        with self._lock:
            registros = sorted(
                self._registros.values(),
                key=lambda r: (r.get("created_at") or "", r["id"]),
                reverse=True)
            return [copy.deepcopy(r) for r in registros]

    def obtener(self, id: str) -> dict | None:
        self._cargar()
        with self._lock:
            rec = self._registros.get(id)
            return copy.deepcopy(rec) if rec is not None else None

    def hay_pendientes(self) -> bool:
        """True si hay alguna sonda en cola o ejecutandose."""
        self._cargar()
        with self._lock:
            return any(r.get("state") in ("queued", "running")
                       for r in self._registros.values())

    def borrar(self, id: str) -> tuple[int, dict | None]:
        self._cargar()
        with self._lock:
            rec = self._registros.get(id)
            if rec is None:
                return 404, None
            estado = rec["state"]
            if estado == "queued":
                rec["state"] = "cancelled"
                rec["finished_at"] = _ahora()
                self._guardar(rec)
                return 200, copy.deepcopy(rec)
            if estado == "running":
                evento = self._cancelar.get(id)
                if evento is not None:
                    evento.set()
                return 202, copy.deepcopy(rec)
            self._registros.pop(id, None)
            self._borrar_fichero(id)
            return 204, None

    # -- interno -----------------------------------------------------------
    def _borrar_fichero(self, id: str) -> None:
        ruta = self.carpeta / f"{id}.json"
        try:
            ruta.unlink()
        except OSError as e:
            print(f"Aviso: no pude borrar {ruta}: {e}", file=sys.stderr)

    def _guardar(self, registro: dict) -> None:
        ruta = self.carpeta / f"{registro['id']}.json"
        tmp = self.carpeta / f"{registro['id']}.json.tmp"
        with open(tmp, "w", encoding="utf-8") as fh:
            json.dump(registro, fh, ensure_ascii=False, indent=2)
        os.replace(tmp, ruta)

    def _marcar_error_inesperado(self, ident: str, motivo: str) -> None:
        with self._lock:
            actual = self._registros.get(ident)
            if actual is not None:
                actual["state"] = "error"
                actual["error"] = motivo
                actual["finished_at"] = _ahora()
                try:
                    self._guardar(actual)
                except Exception as e:  # noqa: BLE001
                    print(f"Aviso: no pude guardar el error de la sonda {ident}: "
                          f"{e}", file=sys.stderr)
            self._cancelar.pop(ident, None)

    def _bucle(self) -> None:
        while not self._parar_evento.is_set():
            siguiente = None
            evento = None
            try:
                with self._cv:
                    pendientes = [r for r in self._registros.values()
                                  if r["state"] == "queued"]
                    if pendientes:
                        siguiente = min(
                            pendientes,
                            key=lambda r: (r.get("created_at") or "", r["id"]))
                        evento = threading.Event()
                        self._cancelar[siguiente["id"]] = evento
                        siguiente["state"] = "running"
                        siguiente["started_at"] = _ahora()
                        self._guardar(siguiente)
                    else:
                        self._cv.wait(timeout=1.0)
            except Exception as e:  # noqa: BLE001 - la cola no muere por un fallo
                if siguiente is not None:
                    self._marcar_error_inesperado(
                        siguiente["id"], f"{type(e).__name__}: {e}")
                else:
                    print(f"Aviso: fallo interno en la cola de sondas: "
                          f"{type(e).__name__}: {e}", file=sys.stderr)
                self._parar_evento.wait(1.0)
                continue
            if self._parar_evento.is_set():
                break
            if siguiente is not None and evento is not None:
                try:
                    self._ejecutar(siguiente, evento)
                except Exception as e:  # noqa: BLE001
                    motivo = f"{type(e).__name__}: {e}"
                    print(f"Aviso: la sonda {siguiente['id']} fallo de forma "
                          f"inesperada: {motivo}", file=sys.stderr)
                    self._marcar_error_inesperado(siguiente["id"], motivo)

    def _ejecutar(self, rec: dict, evento: threading.Event) -> None:
        ident = rec["id"]
        ruta = rec["path"]
        ultimo_guardado = [0.0]
        elegido = motor.elegir()
        with self._lock:
            actual = self._registros.get(ident)
            if actual is not None:
                actual["engine"] = elegido
                self._guardar(actual)
        rec["engine"] = elegido

        def progreso(texto: str, fraccion: float) -> None:
            with self._lock:
                actual = self._registros.get(ident)
                if actual is None or actual["state"] != "running":
                    return
                actual["progress"] = {"text": texto, "fraction": fraccion}
                ahora = time.monotonic()
                if ahora - ultimo_guardado[0] >= _INTERVALO_PROGRESO:
                    ultimo_guardado[0] = ahora
                    self._guardar(actual)

        def cancelar() -> bool:
            return evento.is_set()

        resultado = None
        error = None
        with motor.usar(elegido):
            with self.cpu:
                if not evento.is_set():
                    try:
                        resultado = self._sondear(ruta, progreso, cancelar)
                    except motor.EstacionPerdida as e:
                        texto = str(e)
                        marca = "estación GPU perdida"
                        pos = texto.find(marca)
                        error = (texto[pos:] if pos >= 0
                                 else f"estación GPU perdida: {texto}")
                    except Exception as e:  # noqa: BLE001 - la sonda no tumba la cola
                        error = f"{type(e).__name__}: {e}"

        with self._lock:
            actual = self._registros.get(ident)
            if actual is not None:
                if evento.is_set():
                    actual["state"] = "cancelled"
                    actual["error"] = None
                    actual["result"] = None
                    actual["finished_at"] = _ahora()
                    self._guardar(actual)
                elif error is not None:
                    actual["state"] = "error"
                    actual["error"] = error
                    actual["finished_at"] = _ahora()
                    self._guardar(actual)
                else:
                    datos = dataclasses.asdict(resultado)
                    datos["ahorro_bytes"] = resultado.ahorro_bytes
                    actual["result"] = datos
                    actual["state"] = "done"
                    actual["error"] = None
                    actual["finished_at"] = _ahora()
                    self._guardar(actual)
            self._cancelar.pop(ident, None)
