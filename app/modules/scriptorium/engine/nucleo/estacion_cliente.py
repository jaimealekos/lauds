# Copia de estacion/clientes/python/estacion_cliente.py (protocolo 1); no editar aquí.
"""Biblioteca cliente del protocolo de la estación (versión 1).

Solo usa la biblioteca estándar. Cada cliente la copia en su repositorio.
"""

from __future__ import annotations

import hashlib
import http.client
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass, field

VERSION_PROTOCOLO = 1

_ESTADOS_TERMINALES = ("done", "failed", "canceled")
_TAMANO_BLOQUE = 64 * 1024
_USER_AGENT = "estacion-cliente/1"
_ERRORES_CONEXION = (
    urllib.error.URLError, http.client.IncompleteRead, TimeoutError,
    ConnectionError, OSError,
)


class ErrorEstacion(Exception):
    """Error del protocolo: atributos http (int), codigo (str), mensaje (str)."""

    def __init__(self, http: int, codigo: str, mensaje: str) -> None:
        self.http = http
        self.codigo = codigo
        self.mensaje = mensaje
        super().__init__(f"{http} {codigo}: {mensaje}")


class SinConexion(Exception):
    """La estación no responde (conexión rechazada, plazo, DNS)."""


@dataclass
class Encargo:
    """Vista del JSON de un encargo (§3.3); campos en inglés como el protocolo."""

    id: str = ""
    key: str = ""
    executor: str = ""
    state: str = ""
    position: int | None = None
    reason: str = ""
    progress: dict = field(default_factory=dict)
    exit: dict | None = None
    result: object = None
    outputs: dict = field(default_factory=dict)
    attempt: int = 0
    raw: dict = field(default_factory=dict)

    @property
    def terminado(self) -> bool:
        return self.state in _ESTADOS_TERMINALES

    @property
    def hecho(self) -> bool:
        return self.state == "done"

    @classmethod
    def desde_json(cls, datos: dict) -> "Encargo":
        return cls(
            id=datos.get("id", ""),
            key=datos.get("key", ""),
            executor=datos.get("executor", ""),
            state=datos.get("state", ""),
            position=datos.get("position"),
            reason=datos.get("reason", ""),
            progress=datos.get("progress") or {},
            exit=datos.get("exit"),
            result=datos.get("result"),
            outputs=datos.get("outputs") or {},
            attempt=datos.get("attempt", 0),
            raw=datos,
        )


def ruta(p: str) -> dict:
    """Ayuda para entradas o salidas: ruta del espacio de nombres del cliente."""
    return {"path": p}


def blob(h: str) -> dict:
    """Ayuda para entradas: blob identificado por su hash."""
    return {"blob": h}


GUARDADA: dict = {}


class Estacion:
    """Cliente de una estación."""

    def __init__(self, url: str, token: str, plazo: float = 30.0) -> None:
        self.url = url.rstrip("/")
        self.token = token
        self.plazo = plazo

    # -- transporte ---------------------------------------------------------

    def _cabeceras(self, extra: dict | None = None) -> dict:
        cabeceras = {
            "Authorization": f"Bearer {self.token}",
            "Accept": "application/json",
            "User-Agent": _USER_AGENT,
        }
        if extra:
            cabeceras.update(extra)
        return cabeceras

    def _url(self, camino: str) -> str:
        return self.url + camino

    def _comprobar_protocolo(self, status: int, cabeceras) -> None:
        valor = cabeceras.get("X-Estacion-Protocolo")
        if valor is None:
            habla = "desconocido"
        else:
            habla = str(valor).strip()
        if habla != str(VERSION_PROTOCOLO):
            raise ErrorEstacion(
                status,
                "protocolo",
                f"la estación habla el protocolo {habla}; este cliente, el {VERSION_PROTOCOLO}",
            )

    def _leer(self, respuesta, tamano: int = -1) -> bytes:
        try:
            return respuesta.read(tamano)
        except _ERRORES_CONEXION as exc:
            raise SinConexion(str(exc)) from exc

    def _error_http(self, exc: urllib.error.HTTPError) -> ErrorEstacion:
        cuerpo = self._leer(exc)
        self._comprobar_protocolo(exc.code, exc.headers)
        texto = cuerpo.decode("utf-8", errors="replace")
        try:
            datos = json.loads(texto) if texto else None
        except ValueError:
            datos = None
        if isinstance(datos, dict):
            error = datos.get("error")
            if isinstance(error, dict) and "code" in error and "message" in error:
                return ErrorEstacion(exc.code, str(error["code"]), str(error["message"]))
        return ErrorEstacion(exc.code, "http", texto[:200])

    def _abrir(self, peticion: urllib.request.Request, espera: float = 0):
        try:
            return urllib.request.urlopen(peticion, timeout=self.plazo + espera)
        except urllib.error.HTTPError as exc:
            raise self._error_http(exc)
        except _ERRORES_CONEXION as exc:
            raise SinConexion(str(exc)) from exc

    def _pedir_json(self, metodo: str, camino: str, cuerpo: dict | None = None,
                    espera: float = 0) -> tuple[int, object]:
        datos = None
        extra = {}
        if cuerpo is not None:
            datos = json.dumps(cuerpo, ensure_ascii=False).encode("utf-8")
            extra["Content-Type"] = "application/json"
        peticion = urllib.request.Request(
            self._url(camino), data=datos, method=metodo,
            headers=self._cabeceras(extra),
        )
        with self._abrir(peticion, espera) as respuesta:
            self._comprobar_protocolo(respuesta.status, respuesta.headers)
            status = respuesta.status
            texto = self._leer(respuesta).decode("utf-8", errors="replace")
        if not texto:
            return status, None
        try:
            return status, json.loads(texto)
        except ValueError as exc:
            raise ErrorEstacion(status, "http", texto[:200]) from exc

    # -- API ----------------------------------------------------------------

    def info(self) -> dict:
        _, datos = self._pedir_json("GET", "/v1/station")
        if not isinstance(datos, dict):
            raise ErrorEstacion(200, "http", "respuesta inesperada de /v1/station")
        return datos

    def disponible(self, ejecutor: str) -> tuple[bool, str]:
        try:
            datos = self.info()
        except SinConexion as exc:
            return False, f"sin conexión: {exc}"
        ejecutor_info = (datos.get("executors") or {}).get(ejecutor)
        if not isinstance(ejecutor_info, dict):
            return False, f"el ejecutor {ejecutor} no está permitido para este cliente"
        return bool(ejecutor_info.get("available")), str(ejecutor_info.get("reason", ""))

    def encargar(self, key: str, ejecutor: str, *, params: dict | None = None,
                 entradas: dict | None = None, salidas: dict | None = None,
                 clase: str = "batch", prioridad: int = 0, etiqueta: str = "",
                 estimado_s: float = 0, abandono_s: float | None = None,
                 retencion_s: float | None = None, intentos: int | None = None) -> Encargo:
        cuerpo = {
            "key": key,
            "executor": ejecutor,
            "class": clase,
            "priority": prioridad,
            "label": etiqueta,
            "params": params or {},
            "inputs": entradas or {},
            "outputs": salidas or {},
            "estimate_s": estimado_s,
        }
        if abandono_s is not None:
            cuerpo["abandon_s"] = abandono_s
        if retencion_s is not None:
            cuerpo["retain_s"] = retencion_s
        if intentos is not None:
            cuerpo["max_attempts"] = intentos

        esperas = (1, 2)
        for intento in range(3):
            try:
                _, datos = self._pedir_json("POST", "/v1/jobs", cuerpo)
                return Encargo.desde_json(datos)
            except SinConexion:
                if intento >= len(esperas):
                    raise
            except ErrorEstacion as exc:
                if exc.http < 500 or intento >= len(esperas):
                    raise
            time.sleep(esperas[intento])

    def subir(self, fichero: str | os.PathLike) -> str:
        resumen = hashlib.sha256()
        with open(fichero, "rb") as f:
            while True:
                trozo = f.read(_TAMANO_BLOQUE)
                if not trozo:
                    break
                resumen.update(trozo)
        identificador = "sha256:" + resumen.hexdigest()
        camino = "/v1/blobs/" + identificador

        peticion_head = urllib.request.Request(
            self._url(camino), method="HEAD", headers=self._cabeceras(),
        )
        try:
            with self._abrir(peticion_head) as respuesta:
                self._comprobar_protocolo(respuesta.status, respuesta.headers)
                return identificador
        except ErrorEstacion as exc:
            if exc.http != 404 or exc.codigo == "protocolo":
                raise

        tamano = os.path.getsize(fichero)
        with open(fichero, "rb") as f:
            extra = {
                "Content-Type": "application/octet-stream",
                "Content-Length": str(tamano),
            }
            peticion_put = urllib.request.Request(
                self._url(camino), data=f, method="PUT",
                headers=self._cabeceras(extra),
            )
            with self._abrir(peticion_put) as respuesta:
                self._comprobar_protocolo(respuesta.status, respuesta.headers)
        return identificador

    def ver(self, id: str, *, lineas_desde: int | None = None,
            espera: float = 0) -> tuple[Encargo, list[str], int]:
        parametros = {}
        if lineas_desde is not None:
            parametros["lines_from"] = str(lineas_desde)
        if espera:
            parametros["wait"] = str(espera)
        camino = "/v1/jobs/" + urllib.parse.quote(id, safe="")
        if parametros:
            camino += "?" + urllib.parse.urlencode(parametros)
        _, datos = self._pedir_json("GET", camino, espera=espera)
        encargo = Encargo.desde_json(datos)
        if lineas_desde is None:
            return encargo, [], 0
        registro = datos.get("log") or {}
        lineas = list(registro.get("lines") or [])
        siguiente = int(registro.get("next", lineas_desde))
        return encargo, lineas, siguiente

    def listar(self, estados: list[str] | None = None,
               key: str | None = None) -> list[Encargo]:
        parametros = {}
        if estados:
            parametros["state"] = ",".join(estados)
        if key is not None:
            parametros["key"] = key
        camino = "/v1/jobs"
        if parametros:
            camino += "?" + urllib.parse.urlencode(parametros)
        _, datos = self._pedir_json("GET", camino)
        return [Encargo.desde_json(j) for j in (datos or {}).get("jobs", [])]

    def cancelar(self, id: str) -> Encargo:
        camino = "/v1/jobs/" + urllib.parse.quote(id, safe="")
        _, datos = self._pedir_json("DELETE", camino)
        return Encargo.desde_json(datos)

    def borrar(self, id: str) -> None:
        camino = "/v1/jobs/" + urllib.parse.quote(id, safe="")
        try:
            self._pedir_json("DELETE", camino)
        except ErrorEstacion as exc:
            if exc.http == 404 and exc.codigo != "protocolo":
                return
            raise

    def descargar(self, id: str, nombre: str,
                  destino: str | os.PathLike) -> None:
        camino = (
            "/v1/jobs/" + urllib.parse.quote(id, safe="")
            + "/outputs/" + urllib.parse.quote(nombre, safe="")
        )
        peticion = urllib.request.Request(
            self._url(camino), method="GET", headers=self._cabeceras(),
        )
        parcial = str(destino) + ".parcial"
        completado = False
        try:
            with self._abrir(peticion) as respuesta:
                self._comprobar_protocolo(respuesta.status, respuesta.headers)
                esperado = (respuesta.headers.get("X-Sha256") or "").strip().lower()
                resumen = hashlib.sha256()
                with open(parcial, "wb") as f:
                    while True:
                        trozo = self._leer(respuesta, _TAMANO_BLOQUE)
                        if not trozo:
                            break
                        resumen.update(trozo)
                        f.write(trozo)
            if resumen.hexdigest() != esperado:
                raise ErrorEstacion(
                    0, "hash_mismatch",
                    "el fichero descargado no coincide con el SHA-256 anunciado",
                )
            os.replace(parcial, destino)
            completado = True
        finally:
            if not completado:
                try:
                    os.remove(parcial)
                except OSError:
                    pass

    def esperar(self, id: str, *, al_cambiar=None, al_linea=None,
                perdida_s: float = 300, espera: float = 25) -> Encargo:
        siguiente = 0
        inicio_perdida: float | None = None
        while True:
            try:
                encargo, lineas, siguiente = self.ver(
                    id, lineas_desde=siguiente, espera=espera,
                )
            except (SinConexion, ErrorEstacion) as exc:
                if isinstance(exc, ErrorEstacion) and exc.http < 500:
                    raise
                ahora = time.monotonic()
                if inicio_perdida is None:
                    inicio_perdida = ahora
                if ahora - inicio_perdida > perdida_s:
                    if isinstance(exc, ErrorEstacion):
                        raise SinConexion(str(exc)) from exc
                    raise
                time.sleep(2)
                continue
            inicio_perdida = None
            if al_cambiar is not None:
                al_cambiar(encargo)
            if al_linea is not None:
                for linea in lineas:
                    al_linea(linea)
            if encargo.terminado:
                return encargo

    def eventos(self, desde: int = 1,
                espera: float = 25) -> tuple[list[dict], int, bool]:
        parametros = urllib.parse.urlencode({"from": str(desde), "wait": str(espera)})
        _, datos = self._pedir_json("GET", "/v1/events?" + parametros, espera=espera)
        datos = datos or {}
        return (
            list(datos.get("events") or []),
            int(datos.get("next", desde)),
            bool(datos.get("reset", False)),
        )

    def anunciar(self, pendientes: int, estimado_s: float = 0,
                 ejecutor: str = "", nota: str = "") -> None:
        cuerpo = {
            "pending": pendientes,
            "estimate_s": estimado_s,
            "executor": ejecutor,
            "note": nota,
        }
        self._pedir_json("PUT", "/v1/backlog", cuerpo)

    def ejecutar(self, key: str, ejecutor: str, *, al_cambiar=None,
                 al_linea=None, perdida_s: float = 300, borrar: bool = True,
                 **kw) -> Encargo:
        encargo = self.encargar(key, ejecutor, **kw)
        terminado = self.esperar(
            encargo.id, al_cambiar=al_cambiar, al_linea=al_linea,
            perdida_s=perdida_s,
        )
        if borrar:
            self._borrar_con_aviso(terminado.id)
        return terminado

    def _borrar_con_aviso(self, id: str) -> None:
        esperas = (1, 2)
        error: Exception
        for intento in range(3):
            try:
                self.borrar(id)
                return
            except SinConexion as exc:
                error = exc
            except ErrorEstacion as exc:
                error = exc
                if exc.http < 500:
                    break
            if intento < len(esperas):
                time.sleep(esperas[intento])
        print(
            f"AVISO: no se pudo borrar el encargo {id}: {error}",
            file=sys.stderr, flush=True,
        )
