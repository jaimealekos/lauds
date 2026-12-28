# -*- coding: utf-8 -*-
"""Rutas HTTP del servicio de compresión."""
from __future__ import annotations

import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit

from nucleo.config import config

LIMITE_CUERPO = 1024 * 1024


class PeticionInvalida(ValueError):
    """El cuerpo de la petición no se puede interpretar."""


class CuerpoDemasiadoGrande(PeticionInvalida):
    """El cuerpo supera `LIMITE_CUERPO`."""


def resolver_ruta(ruta: object, raices: list[str]) -> tuple[str | None, str]:
    """Devuelve (ruta real, '') si se puede usar, o (None, motivo)."""
    if not isinstance(ruta, str) or not ruta.strip():
        return None, "la ruta está vacía"
    if not os.path.isabs(ruta):
        return None, f"la ruta no es absoluta: {ruta}"
    if not os.path.exists(ruta):
        return None, f"la ruta no existe: {ruta}"
    if not os.path.isfile(ruta):
        return None, f"la ruta no es un fichero normal: {ruta}"
    real = os.path.realpath(ruta)
    papelera = config().get("papelera", {}).get(
        "nombre", "_papelera_kompressor")
    for parte in Path(real).parts:
        if parte.startswith(".") or parte == papelera:
            return None, (f"la ruta está en una carpeta reservada por la app: "
                          f"{ruta}")
    for raiz in raices:
        r = os.path.realpath(str(raiz))
        try:
            if os.path.commonpath([real, r]) == r:
                return real, ""
        except ValueError:
            continue
    return None, f"la ruta está fuera de las raíces permitidas: {ruta}"


def validar_ruta(ruta: object, raices: list[str]) -> str:
    """Devuelve '' si la ruta se puede usar, o el motivo del rechazo."""
    _, motivo = resolver_ruta(ruta, raices)
    return motivo


class Manejador(BaseHTTPRequestHandler):
    server_version = "compresion/1"

    def log_message(self, format: str, *args) -> None:  # noqa: A002
        pass

    # -- utilidades --------------------------------------------------------
    @property
    def sondas(self):
        return self.server.sondas

    @property
    def recompresion(self):
        return self.server.recompresion

    @property
    def raices(self) -> list[str]:
        return self.server.raices

    def _enviar_json(self, estado: int, objeto) -> None:
        datos = json.dumps(objeto, ensure_ascii=False).encode("utf-8")
        self.send_response(estado)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(datos)))
        self.end_headers()
        self.wfile.write(datos)

    def _error(self, estado: int, mensaje: str) -> None:
        self._enviar_json(estado, {"error": mensaje})

    def _sin_contenido(self) -> None:
        self.send_response(204)
        self.end_headers()

    def _leer_json(self) -> dict:
        valor = self.headers.get("Content-Length")
        if valor is None:
            largo = 0
        else:
            try:
                largo = int(valor)
            except ValueError as e:
                raise PeticionInvalida(
                    f"Content-Length no numérico: {valor}") from e
            if largo < 0:
                raise PeticionInvalida(f"Content-Length negativo: {valor}")
        if largo == 0:
            return {}
        if largo > LIMITE_CUERPO:
            # Tragar el cuerpo (con tope) antes de responder: si se cierra la
            # conexión mientras el cliente aún escribe, le llega BrokenPipe.
            restante = min(largo, LIMITE_CUERPO * 2)
            while restante > 0:
                trozo = self.rfile.read(min(65536, restante))
                if not trozo:
                    break
                restante -= len(trozo)
            raise CuerpoDemasiadoGrande(
                f"el cuerpo supera el máximo de {LIMITE_CUERPO} bytes")
        datos = self.rfile.read(largo)
        try:
            objeto = json.loads(datos.decode("utf-8"))
        except (UnicodeDecodeError, json.JSONDecodeError) as e:
            raise PeticionInvalida("JSON inválido") from e
        if not isinstance(objeto, dict):
            raise PeticionInvalida("se esperaba un objeto JSON")
        return objeto

    def _partes(self) -> list[str]:
        ruta = urlsplit(self.path).path
        limpia = ruta.strip("/")
        return limpia.split("/") if limpia else []

    def _sonda_en_marcha(self) -> str | None:
        for sonda in self.sondas.listar():
            if sonda.get("state") == "running":
                return sonda.get("id")
        return None

    # -- verbos ------------------------------------------------------------
    def do_GET(self) -> None:  # noqa: N802
        try:
            partes = self._partes()
            if partes == ["probes"]:
                self._enviar_json(200, self.sondas.listar())
                return
            if len(partes) == 2 and partes[0] == "probes":
                sonda = self.sondas.obtener(partes[1])
                if sonda is None:
                    self._error(404, "sonda inexistente")
                else:
                    self._enviar_json(200, sonda)
                return
            if partes == ["jobs"]:
                self._enviar_json(200, self.recompresion.listar())
                return
            if partes == ["trash"]:
                self._enviar_json(200, self.recompresion.papelera())
                return
            if len(partes) == 2 and partes[0] == "jobs":
                try:
                    ident = int(partes[1])
                except ValueError:
                    self._error(404, "trabajo inexistente")
                    return
                trabajo = self.recompresion.obtener(ident)
                if trabajo is None:
                    self._error(404, "trabajo inexistente")
                else:
                    self._enviar_json(200, trabajo)
                return
            if partes == ["status"]:
                datos = dict(self.recompresion.estado())
                datos["probes_running"] = self._sonda_en_marcha()
                self._enviar_json(200, datos)
                return
            self._error(404, "no encontrado")
        except Exception as e:  # noqa: BLE001 - el servidor no muere por una ruta
            self._error(500, f"{type(e).__name__}: {e}")

    def _id_trabajo(self, texto: str) -> int | None:
        try:
            return int(texto)
        except ValueError:
            return None

    def _post_probes(self) -> None:
        cuerpo = self._leer_json()
        ruta, motivo = resolver_ruta(cuerpo.get("path"), self.raices)
        if motivo:
            self._error(400, motivo)
            return
        self._enviar_json(202, self.sondas.crear(ruta))

    def _post_jobs(self) -> None:
        cuerpo = self._leer_json()
        ruta, motivo = resolver_ruta(cuerpo.get("path"), self.raices)
        if motivo:
            self._error(400, motivo)
            return
        titulo = cuerpo.get("title") or ""
        if not isinstance(titulo, str):
            self._error(400, "title debe ser texto")
            return
        if not titulo:
            titulo = os.path.basename(ruta)
        self._enviar_json(202, self.recompresion.encolar(ruta, titulo))

    def _post_approve(self, texto_id: str) -> None:
        ident = self._id_trabajo(texto_id)
        if ident is None:
            self._error(404, "trabajo inexistente")
            return
        estado, cuerpo = self.recompresion.aprobar(ident)
        self._enviar_json(estado, cuerpo)

    def _post_retry(self, texto_id: str) -> None:
        ident = self._id_trabajo(texto_id)
        if ident is None:
            self._error(404, "trabajo inexistente")
            return
        estado, cuerpo = self.recompresion.reintentar(ident)
        self._enviar_json(estado, cuerpo)

    def _post_reject(self, texto_id: str) -> None:
        ident = self._id_trabajo(texto_id)
        if ident is None:
            self._error(404, "trabajo inexistente")
            return
        datos = self._leer_json()
        motivo = datos.get("reason") or ""
        if not isinstance(motivo, str):
            self._error(400, "reason debe ser texto")
            return
        estado, cuerpo = self.recompresion.rechazar(ident, motivo)
        self._enviar_json(estado, cuerpo)

    def _post_restore(self, texto_id: str) -> None:
        ident = self._id_trabajo(texto_id)
        if ident is None:
            self._error(404, "entrada de papelera inexistente")
            return
        estado, cuerpo = self.recompresion.deshacer(ident)
        self._enviar_json(estado, cuerpo)

    def _post_pause(self) -> None:
        self.recompresion.pausar()
        self._enviar_json(200, self.recompresion.estado())

    def _post_resume(self) -> None:
        self.recompresion.reanudar()
        self._enviar_json(200, self.recompresion.estado())

    def do_POST(self) -> None:  # noqa: N802
        try:
            partes = self._partes()
            if partes == ["probes"]:
                self._post_probes()
            elif partes == ["jobs"]:
                self._post_jobs()
            elif (len(partes) == 3 and partes[0] == "jobs"
                    and partes[2] == "approve"):
                self._post_approve(partes[1])
            elif (len(partes) == 3 and partes[0] == "jobs"
                    and partes[2] == "reject"):
                self._post_reject(partes[1])
            elif (len(partes) == 3 and partes[0] == "jobs"
                    and partes[2] == "retry"):
                self._post_retry(partes[1])
            elif (len(partes) == 3 and partes[0] == "trash"
                    and partes[2] == "restore"):
                self._post_restore(partes[1])
            elif partes == ["pause"]:
                self._post_pause()
            elif partes == ["resume"]:
                self._post_resume()
            else:
                self._error(404, "no encontrado")
        except CuerpoDemasiadoGrande as e:
            self._error(413, str(e))
        except PeticionInvalida as e:
            self._error(400, str(e))
        except Exception as e:  # noqa: BLE001
            self._error(500, f"{type(e).__name__}: {e}")

    def do_DELETE(self) -> None:  # noqa: N802
        try:
            partes = self._partes()
            if len(partes) == 2 and partes[0] == "probes":
                estado, cuerpo = self.sondas.borrar(partes[1])
                if estado == 204:
                    self._sin_contenido()
                elif cuerpo is None:
                    self._error(estado, "sonda inexistente")
                else:
                    self._enviar_json(estado, cuerpo)
                return
            if len(partes) == 2 and partes[0] == "jobs":
                try:
                    ident = int(partes[1])
                except ValueError:
                    self._error(404, "trabajo inexistente")
                    return
                estado, cuerpo = self.recompresion.quitar(ident)
                if estado == 204:
                    self._sin_contenido()
                elif cuerpo is None:
                    self._error(estado, "trabajo inexistente")
                else:
                    self._enviar_json(estado, cuerpo)
                return
            self._error(404, "no encontrado")
        except Exception as e:  # noqa: BLE001
            self._error(500, f"{type(e).__name__}: {e}")


class Servidor(ThreadingHTTPServer):
    daemon_threads = True
    allow_reuse_address = True

    def __init__(self, direccion: tuple[str, int], sondas, recompresion,
                 raices: list[str]) -> None:
        self.sondas = sondas
        self.recompresion = recompresion
        self.raices = list(raices)
        super().__init__(direccion, Manejador)


def crear_servidor(host: str, puerto: int, sondas, recompresion,
                   raices: list[str]) -> Servidor:
    """Crea el servidor HTTP, sin arrancarlo todavía."""
    return Servidor((host, puerto), sondas, recompresion, raices)
