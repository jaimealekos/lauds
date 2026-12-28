# -*- coding: utf-8 -*-
"""Configuracion en dos capas.

  - `config.json` del repo: valores por defecto del programa. Se versiona, es
    igual para todo el mundo y no contiene nada de nadie.
  - `ajustes.json` en la carpeta de datos del usuario: sus carpetas, su area de
    trabajo, sus rutas a ffmpeg, su Plex. Nunca se versiona.

Antes todo estaba junto en el repo, con la unidad Z:, un alias ssh y la IP del
NAS dentro. Eso servia para una maquina y para ninguna otra.
"""
from __future__ import annotations

import json
import os
import shutil
import sys
from pathlib import Path
from typing import Any

RAIZ = Path(__file__).resolve().parent.parent

# Decide donde vive %LOCALAPPDATA%\<esto>\: los ajustes, el catalogo y —lo que
# no se puede reconstruir— el journal. Cambiarlo sin mover la carpeta a mano
# deja el historial huerfano: la app arranca como si fuera la primera vez y los
# originales que esperan en la papelera se quedan sin nadie que sepa que estan
# ahi. Paso el 29-08-2026 y costo una hora reconstruirlo desde las copias.
#
# Por eso el cambio de nombre del 05-09-2026 («kompresor» -> «kompressor») NO
# movio la carpeta de nadie: `carpeta_de_datos` se queda con la vieja mientras
# tenga un journal dentro. Renombrarla es cosa del usuario, con la app cerrada,
# y el dia que lo haga esto la encuentra sola en el sitio nuevo.
NOMBRE_APP = "kompressor"

# El nombre de antes. Solo se usa para no perder de vista la carpeta de datos
# de quien ya tenia la app instalada; no se escribe nunca.
NOMBRE_APP_ANTERIOR = "kompresor"

# Nombres que el escaneo no mira nunca, vengan de donde vengan.
CARPETAS_IGNORADAS = {
    "@eaDir", "#recycle", ".@__thumb", "lost+found", "$RECYCLE.BIN",
    "System Volume Information", ".Trash-1000", "@Recycle",
    "_papelera_kompressor",     # la nuestra: si se escanea, se recatalogan
    "_papelera_kompresor",      # los originales retirados y vuelven a salir
    "_papelera_h265",           # como candidatas. Los nombres viejos se quedan
}                               # en la lista a proposito: en cuanto quede una
                                # carpeta antigua sin migrar —otra maquina, una
                                # raiz que se paso por alto—, volveria a pasar.

EXTENSIONES_VIDEO = {
    ".mkv", ".mp4", ".avi", ".m4v", ".mov", ".mpg", ".mpeg", ".ts", ".m2ts",
    ".wmv", ".flv", ".webm", ".vob", ".ogm", ".divx", ".rmvb", ".3gp",
}


def ruta_icono() -> Path:
    """El icono de la aplicacion, en formato .ico con siete tamaños dentro.

    Se genera con `python recursos/generar_icono.py` a partir de los dos SVG de
    esa misma carpeta; el .ico no se edita a mano.
    """
    return RAIZ / "recursos" / "kompressor.ico"


def carpeta_de_datos() -> Path:
    """Donde van los ajustes y las bases de este usuario.

    Se lee de la variable del sistema, no de Qt, para que el nucleo se pueda
    usar sin interfaz (procesar.py, las pruebas).

    Si la carpeta con el nombre de ahora todavia no existe y la del nombre
    anterior tiene un journal dentro, se sigue usando esa. El renombrado del
    programa no puede costarle a nadie su historial: el journal es lo unico que
    no se reconstruye, y el usuario ni siquiera tiene por que enterarse de que
    la carpeta se llamaba de otra forma.
    """
    # A proposito NO se usa QStandardPaths: lo que devuelve depende de si hay un
    # QApplication vivo y de si alguien le puso nombre. Sin nombre da
    # 'AppData/Local/python', asi que los ajustes acababan en un sitio distinto
    # segun quien preguntara —la interfaz, las pruebas o el ejecutor sin GUI—.
    # La variable del sistema siempre dice lo mismo.
    if os.name == "nt":
        base = os.environ.get("LOCALAPPDATA") or os.path.expanduser("~")
    else:
        base = (os.environ.get("XDG_DATA_HOME")
                or os.path.expanduser("~/.local/share"))
    carpeta = Path(base) / NOMBRE_APP
    if not carpeta.exists():
        anterior = Path(base) / NOMBRE_APP_ANTERIOR
        if (anterior / "datos" / "journal.sqlite").exists():
            return anterior
    return carpeta


def _fusionar(base: dict, encima: dict) -> dict:
    """Mezcla recursiva: lo del usuario pisa lo del programa, clave a clave."""
    salida = dict(base)
    for k, v in encima.items():
        if isinstance(v, dict) and isinstance(salida.get(k), dict):
            salida[k] = _fusionar(salida[k], v)
        else:
            salida[k] = v
    return salida


def es_unidad_de_red(ruta: Path | str) -> bool:
    """True si la ruta esta en una unidad de red (mapeada o UNC)."""
    texto = str(ruta)
    if texto.startswith("\\\\") or texto.startswith("//"):
        return True
    if os.name != "nt" or len(texto) < 2 or texto[1] != ":":
        return False
    try:
        import ctypes
        return ctypes.windll.kernel32.GetDriveTypeW(f"{texto[0]}:\\") == 4  # DRIVE_REMOTE
    except Exception:  # noqa: BLE001
        return False


def volumen_de(ruta: Path | str) -> str:
    """Identificador del volumen donde vive la ruta.

    Mover un fichero dentro del mismo volumen es un renombrado instantaneo;
    entre volumenes es copiar gigabytes. Toda la papelera depende de eso, asi
    que hay que poder compararlo ANTES de mover nada.
    """
    p = Path(ruta).resolve()
    if os.name == "nt":
        try:
            import ctypes
            buf = ctypes.create_unicode_buffer(512)
            ctypes.windll.kernel32.GetVolumePathNameW(str(p), buf, 512)
            return os.path.normcase(buf.value or str(p.anchor))
        except Exception:  # noqa: BLE001
            return os.path.normcase(str(p.anchor))
    try:
        # en POSIX el numero de dispositivo; se sube hasta un ancestro que exista
        q = p
        while not q.exists() and q != q.parent:
            q = q.parent
        return str(os.stat(q).st_dev)
    except OSError:
        return str(p.anchor)


def mismo_volumen(a: Path | str, b: Path | str) -> bool:
    return volumen_de(a) == volumen_de(b)


class Config:
    """Valores del programa + ajustes de este usuario, ya resueltos."""

    def __init__(self, fichero_defectos: Path | None = None,
                 carpeta_usuario: Path | None = None) -> None:
        self.fichero_defectos = fichero_defectos or (RAIZ / "config.json")
        with open(self.fichero_defectos, encoding="utf-8") as fh:
            defectos = json.load(fh)

        self.carpeta_usuario = carpeta_usuario or carpeta_de_datos()
        self.carpeta_usuario.mkdir(parents=True, exist_ok=True)
        self.fichero_ajustes = self.carpeta_usuario / "ajustes.json"
        self.avisos: list[str] = []
        ajustes = {}
        if self.fichero_ajustes.exists():
            try:
                with open(self.fichero_ajustes, encoding="utf-8") as fh:
                    ajustes = json.load(fh)
            except (json.JSONDecodeError, OSError) as e:
                ajustes = {}
                aviso = (f"ajustes.json no es JSON válido ({e}): se usan los "
                         f"valores por defecto; corrígelo en "
                         f"{self.fichero_ajustes}")
                self.avisos.append(aviso)
                print(aviso, file=sys.stderr)

        self._d: dict[str, Any] = _fusionar(defectos, ajustes)
        self._ajustes = ajustes

        r = self._d.get("rutas", {})
        self.datos = self._absoluta(r.get("datos") or (self.carpeta_usuario / "datos"))
        # El servicio del NAS puede fijar la carpeta de trabajo por entorno
        # (tiene que estar en una carpeta compartida con la estación).
        trabajo_cfg = os.environ.get("COMPRESION_TRABAJO") or r.get("trabajo") \
            or (self.carpeta_usuario / "trabajo")
        self.trabajo = self._absoluta(trabajo_cfg)
        # `datos` tiene que existir si o si, y si no se puede crear hay que
        # fallar: recolocarlo en otro sitio en silencio crearia un catalogo y un
        # journal nuevos y vacios, y ocultaria el historico de sustituciones.
        self.datos.mkdir(parents=True, exist_ok=True)
        # `trabajo` no. Puede estar en un disco que hoy no esta enchufado, y eso
        # no puede impedir que la app abra: dentro esta la unica pantalla donde
        # se puede cambiar.
        try:
            self.trabajo.mkdir(parents=True, exist_ok=True)
        except OSError as e:
            self.avisos.append(
                f"La carpeta de trabajo {self.trabajo} no esta disponible "
                f"({e.strerror or e}). ¿Disco desconectado? Cambiala en "
                f"Programa → Ajustes; el valor esta en {self.fichero_ajustes}.")

        # Que falte ffmpeg NO puede impedir que la app arranque: la unica
        # pantalla donde se puede decir donde esta ffmpeg es la de ajustes, y
        # si el arranque muere antes, el usuario queda encerrado fuera y sin
        # forma de salir salvo editando un JSON a mano.
        self.ffmpeg = self._binario(r.get("ffmpeg", "ffmpeg"), "ffmpeg",
                                    obligatorio=False)
        self.ffprobe = self._binario(r.get("ffprobe", "ffprobe"), "ffprobe",
                                     obligatorio=False)
        self.faltan_binarios = [n for n, v in (("ffmpeg", self.ffmpeg),
                                               ("ffprobe", self.ffprobe)) if not v]
        self.reproductor = self._binario(r.get("reproductor", "mpv"), "reproductor",
                                         obligatorio=False)
        self.mpv = self.reproductor            # nombre historico

        for nombre, ruta in (("trabajo", self.trabajo), ("datos", self.datos)):
            if es_unidad_de_red(ruta):
                self.avisos.append(
                    f"rutas.{nombre} apunta a {ruta}, que es una unidad de RED. "
                    f"Codificar ahi manda cada fotograma por la red, y SQLite "
                    f"sobre red se corrompe. Ponlo en un disco local.")

    # -- acceso ------------------------------------------------------------
    def __getitem__(self, clave: str) -> Any:
        return self._d[clave]

    def get(self, clave: str, defecto: Any = None) -> Any:
        return self._d.get(clave, defecto)

    @property
    def sonda(self) -> dict[str, Any]:
        return self._d["sonda"]

    def sonda_de(self, motor: str) -> dict[str, Any]:
        """Ajustes de sonda para el motor pedido: cpu o gpu."""
        if motor != "gpu":
            return self._d["sonda"]
        s = dict(self._d["sonda"])
        nvenc = s.get("nvenc") or {}
        for clave, valor in nvenc.items():
            if not clave.startswith("_"):
                s[clave] = valor
        return s

    @property
    def codificacion(self) -> dict[str, Any]:
        return self._d["codificacion"]

    @property
    def verificacion(self) -> dict[str, Any]:
        return self._d["verificacion"]

    @property
    def subtitulos(self) -> dict[str, Any]:
        return self._d["subtitulos"]

    @property
    def plex(self) -> dict[str, Any]:
        return self._d.get("plex", {})

    @property
    def configurado(self) -> bool:
        """False la primera vez: no hay ninguna carpeta que mirar todavia."""
        return bool(self._ajustes.get("raices"))

    # -- ajustes del usuario ----------------------------------------------
    def guardar(self, **cambios: Any) -> None:
        """Escribe cambios en ajustes.json, sin tocar los valores del programa."""
        self._ajustes = _fusionar(self._ajustes, cambios)
        self._d = _fusionar(self._d, cambios)
        tmp = self.fichero_ajustes.with_suffix(".json.tmp")
        with open(tmp, "w", encoding="utf-8") as fh:
            json.dump(self._ajustes, fh, ensure_ascii=False, indent=2)
        os.replace(tmp, self.fichero_ajustes)

    # -- utilidades --------------------------------------------------------
    def _absoluta(self, ruta) -> Path:
        p = Path(str(ruta).replace("\\", "/"))
        return p if p.is_absolute() else (RAIZ / p)

    def _binario(self, valor: str, nombre: str, obligatorio: bool = True) -> str:
        candidato = self._absoluta(valor)
        if candidato.is_file():
            return str(candidato)
        hallado = shutil.which(str(valor))
        if hallado:
            return hallado
        # `ext/` junto al programa. El LEEME dice que dejes ahi mpv.exe y que se
        # encuentra solo; hasta ahora eso solo era verdad si ademas escribias la
        # ruta completa en los ajustes.
        for sufijo in ("", ".exe"):
            en_ext = RAIZ / "ext" / f"{Path(str(valor)).name}{sufijo}"
            if en_ext.is_file():
                return str(en_ext)
        if obligatorio:
            raise FileNotFoundError(
                f"No se encuentra «{nombre}». Instalalo, ponlo en el PATH, o indica "
                f"su ruta en {self.fichero_ajustes}")
        return ""


_cfg: Config | None = None


def config() -> Config:
    global _cfg
    if _cfg is None:
        _cfg = Config()
    return _cfg


def recargar() -> Config:
    """Vuelve a leer los ajustes; se usa tras el asistente de primer arranque."""
    global _cfg
    _cfg = Config()
    return _cfg
