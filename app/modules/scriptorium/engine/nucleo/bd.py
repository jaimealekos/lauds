# -*- coding: utf-8 -*-
"""Dos bases SQLite con proposito distinto.

- catalogo.sqlite : cache reconstruible desde Plex. Se puede borrar sin perder nada.
- journal.sqlite  : historia de lo que se ha hecho y de lo que hay en la papelera.
                    Esto NO se borra: es el unico rastro de que un original existio.
"""
from __future__ import annotations

import os
import shutil
import sqlite3
import sys
import threading
from datetime import datetime, timedelta, timezone
from pathlib import Path
from typing import Any, Iterable

from .config import config
from .obras import etiqueta as _componer_etiqueta


def _etiqueta_de(p: dict[str, Any]) -> str:
    """Como se llamara esta fila en la cola."""
    return _componer_etiqueta(p.get("obra") or "", p.get("temporada"),
                              p.get("episodio"), p.get("titulo") or "")

# Sube cuando cambie la FORMA de la tabla de peliculas. El catalogo es cache
# reconstruible, asi que ante un cambio de esquema se tira y se vuelve a llenar;
# el journal, que no se puede tirar, se migra columna a columna.
VERSION_CATALOGO = 2

ESQUEMA_CATALOGO = """
CREATE TABLE IF NOT EXISTS raices (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ruta        TEXT UNIQUE NOT NULL,
    etiqueta    TEXT,
    activa      INTEGER DEFAULT 1,
    escaneada   TEXT,
    seccion_plex TEXT
);

CREATE TABLE IF NOT EXISTS peliculas (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    raiz_id          INTEGER,
    ruta_local       TEXT UNIQUE NOT NULL,
    ruta_remota      TEXT,
    relativa         TEXT,
    obra             TEXT,
    temporada        INTEGER,
    episodio         INTEGER,
    mtime            REAL,
    origen           TEXT,
    titulo           TEXT,
    anio             INTEGER,
    codec            TEXT,
    contenedor       TEXT,
    tamano           INTEGER NOT NULL,
    duracion         REAL,
    ancho            INTEGER,
    alto             INTEGER,
    fps              REAL,
    vbr              REAL,
    abr              REAL,
    idiomas_audio    TEXT,
    n_audio          INTEGER DEFAULT 0,
    n_subs           INTEGER DEFAULT 0,
    bpp              REAL,
    ahorro_estimado  INTEGER DEFAULT 0,
    existe           INTEGER DEFAULT 1,
    refrescado       TEXT
);
CREATE INDEX IF NOT EXISTS idx_pelis_bpp    ON peliculas (bpp DESC);
CREATE INDEX IF NOT EXISTS idx_pelis_ahorro ON peliculas (ahorro_estimado DESC);
CREATE INDEX IF NOT EXISTS idx_pelis_raiz   ON peliculas (raiz_id);
CREATE INDEX IF NOT EXISTS idx_pelis_obra   ON peliculas (obra);
"""

ESQUEMA_JOURNAL = """
CREATE TABLE IF NOT EXISTS trabajos (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    ruta_remota       TEXT,
    ruta_local        TEXT NOT NULL,
    titulo            TEXT,
    estado            TEXT NOT NULL DEFAULT 'pendiente',
    crf               INTEGER,
    vmaf              REAL,
    ahorro_sondeado   REAL,
    tamano_original   INTEGER,
    tamano_nuevo      INTEGER,
    fichero_nuevo     TEXT,
    srt               TEXT,
    desfase_sub       REAL,
    estado_sub        TEXT,
    mensaje           TEXT,
    vmaf_real         REAL,
    version_sonda     INTEGER DEFAULT 0,
    tamano_origen_codificado INTEGER,
    mtime_origen_codificado REAL,
    creado            TEXT,
    actualizado       TEXT
);
CREATE INDEX IF NOT EXISTS idx_trab_estado ON trabajos (estado);
CREATE UNIQUE INDEX IF NOT EXISTS idx_trab_ruta_local ON trabajos (ruta_local);

CREATE TABLE IF NOT EXISTS eventos (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    trabajo_id  INTEGER NOT NULL,
    ts          TEXT NOT NULL,
    fase        TEXT,
    texto       TEXT
);
CREATE INDEX IF NOT EXISTS idx_ev_trabajo ON eventos (trabajo_id);

CREATE TABLE IF NOT EXISTS papelera (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    trabajo_id     INTEGER,
    titulo         TEXT,
    origen_remoto  TEXT,
    destino_remoto TEXT,
    destino_local  TEXT NOT NULL,
    tamano         INTEGER,
    movido_en      TEXT,
    purgado_en     TEXT
);
CREATE INDEX IF NOT EXISTS idx_pap_purgado ON papelera (purgado_en);
"""

# Estados de la tuberia, en orden
ESTADOS = [
    "pendiente", "sondando", "codificando", "verificando",
    "subtitulos", "revision", "sustituyendo", "aprobado", "rechazado",
    "no_rentable", "error",
]

TERMINALES = {"aprobado", "rechazado", "no_rentable", "error"}

# Lo que `archivar_cerrados` saca de la vista: decision tomada y sin nada que
# pedirle a nadie. 'error' NO esta aqui aunque sea terminal, porque un error se
# reintenta: sigue esperando algo de ti. La lista se repite literal en el SQL de
# `archivar_cerrados` a proposito; si un dia cambia, tienen que cambiar las dos.
ARCHIVABLES = ("aprobado", "rechazado", "no_rentable")


def ahora() -> str:
    return datetime.now(timezone.utc).astimezone().isoformat(timespec="seconds")


# Columnas añadidas despues de la primera version. `CREATE TABLE IF NOT EXISTS`
# no toca una tabla que ya existe, asi que hay que agregarlas a mano o las bases
# de sesiones anteriores se quedan sin ellas.
_COLUMNAS_NUEVAS = {
    "trabajos": {
        "vmaf_real": "REAL",
        "version_sonda": "INTEGER DEFAULT 0",
        # Sacar un trabajo de la vista NO puede borrar su fila: de las filas
        # 'aprobado' sale el total ahorrado de toda la vida. Se archiva, no se
        # borra.
        "archivado": "INTEGER DEFAULT 0",
        # Los episodios de una serie se codificaron todos igual, asi que el CRF
        # que funciono en uno sirve de primer intento para los demas. Sin este
        # campo habria que ir a preguntarselo al catalogo, que es otra base.
        "obra": "TEXT",
        # Como se escribe en la cola: «Serie · T02E05 · Nombre». Ahi no hay fila
        # madre que de contexto, y doscientos episodios llamados «Capitulo 3» no
        # se distinguen entre si. `titulo` se deja intacto porque de el sale el
        # nombre del fichero provisional.
        "etiqueta": "TEXT",
        # Motor con el que se sondeo y codifico el trabajo: "cpu" o "gpu".
        # NULL en los trabajos viejos, que se tratan como "cpu".
        "motor": "TEXT",
        # Huella del original en el momento de codificarlo: tamano y mtime.
        # Antes de sustituir se compara con el fichero que hay en su sitio; si
        # la descarga o una herramienta lo han cambiado, la sustitucion se
        # niega en vez de mandar a la papelera una version distinta.
        "tamano_origen_codificado": "INTEGER",
        "mtime_origen_codificado": "REAL",
    },
    "papelera": {
        # El tamaño del fichero NUEVO, no solo el del original. Sin esto, el
        # total ahorrado solo se puede reconstruir yendo al disco a medir cada
        # sustitucion, y eso deja de funcionar en cuanto alguien mueve o
        # renombra algo. Con las dos cifras aqui, el historico se recalcula
        # desde una tabla que ademas casi no se toca.
        "tamano_nuevo": "INTEGER",
        # De donde salio, en terminos de ESTE disco. Antes se guardaba la ruta
        # como la veia el servidor de medios y habia que traducirla para
        # devolver el fichero a su sitio; sin servidor de medios no habia nada
        # que traducir.
        "origen_local": "TEXT",
    },
}

# Cuantas copias del journal se guardan. Es barato —son cientos de KB— y es lo
# unico que separa "he perdido el historico" de "abro la copia de ayer".
COPIAS_JOURNAL = 7


class BaseCorrupta(RuntimeError):
    """La base no pasa el chequeo de integridad."""

    def __init__(self, mensaje: str, ruta: Path | None = None) -> None:
        super().__init__(mensaje)
        self.ruta = ruta


def _copia_de_seguridad(ruta: Path, cuantas: int = COPIAS_JOURNAL) -> None:
    """Guarda una copia fechada del fichero y va tirando las mas viejas.

    Esto existe porque un dia el journal aparecio con ocho bytes dentro y sin
    ninguna copia detras. Se pudo reconstruir de milagro, porque Plex guardaba
    respaldos diarios por su cuenta; un usuario cualquiera no tiene esa red.
    """
    if not ruta.exists() or ruta.stat().st_size < 1024:
        return
    copias = ruta.parent / "copias"
    copias.mkdir(parents=True, exist_ok=True)
    sello = datetime.now().strftime("%Y%m%d")
    destino = copias / f"{ruta.stem}-{sello}{ruta.suffix}"
    if not destino.exists():
        try:
            # copia consistente aunque haya WAL pendiente
            con = sqlite3.connect(str(ruta))
            aparte = sqlite3.connect(str(destino))
            with aparte:
                con.backup(aparte)
            aparte.close()
            con.close()
        except sqlite3.Error:
            try:
                shutil.copyfile(ruta, destino)
            except OSError:
                return
    viejas = sorted(copias.glob(f"{ruta.stem}-*{ruta.suffix}"))
    for p in viejas[:-cuantas]:
        # Tambien su -wal y su -shm. El patron de arriba solo casa con el
        # .sqlite, asi que al caducar una copia se borraba el fichero y sus dos
        # acompañantes se quedaban en la carpeta para siempre, huerfanos de una
        # base que ya no esta.
        for sufijo in ("", "-wal", "-shm"):
            try:
                Path(f"{p}{sufijo}").unlink(missing_ok=True)
            except OSError:
                pass


# Que base de cache se ha tenido que rehacer en este arranque, y por que. Lo lee
# app.py para contarlo: un catalogo que aparece vacio sin explicacion se lee como
# «la app ha perdido mis carpetas».
catalogo_rehecho: str = ""

# Bases de cache apartadas en este arranque, a la espera de que su sustituta ya
# tenga esquema y pueda recibir lo poco que hay que rescatar de ellas.
_apartadas: dict[str, Path] = {}


# Averias que NO tocan el dato: el indice no cuadra con la tabla, pero la tabla
# esta entera. Un indice es dato derivado —se reconstruye leyendo la tabla— asi
# que esto se arregla con un REINDEX y sin perder una fila.
_SOLO_INDICE = (
    "wrong # of entries in index",
    "missing from index",
    "missing index entry",
    "non-unique entry in index",
)

# Journals a los que ha habido que reconstruirles los indices en este arranque.
indices_rehechos: str = ""


def _solo_indices(motivo: str) -> bool:
    """True si TODO lo que se queja el chequeo son indices descuadrados.

    Basta con que una sola linea hable de otra cosa —una pagina, una fila, el
    arbol— para que esto devuelva False: entonces el dato si esta en juego y no
    se toca nada.
    """
    lineas = [l.strip() for l in (motivo or "").splitlines() if l.strip()]
    lineas = [l for l in lineas if not l.startswith("***")]
    return bool(lineas) and all(
        any(p in l for p in _SOLO_INDICE) for l in lineas)


def _rehacer_indices(ruta: Path) -> str:
    """REINDEX y vuelta a comprobar. Devuelve '' si quedo sana.

    Se llama solo cuando `_solo_indices` dice que el dato no esta en juego, y
    SIEMPRE despues de haber guardado copia: reconstruir un indice no puede
    perder filas, pero escribir sobre una base de la que se sospecha si.
    """
    global indices_rehechos
    try:
        con = sqlite3.connect(str(ruta))
        try:
            con.execute("REINDEX")
            con.commit()
        finally:
            con.close()
    except sqlite3.DatabaseError as e:
        return str(e)
    queda = comprobar_integridad(ruta)
    if not queda:
        indices_rehechos = ruta.name
    return queda


def _apartar_rota(ruta: Path) -> Path:
    """Aparta una base de CACHE dañada para que se rehaga desde cero.

    Se lleva tambien el -wal y el -shm. Dejarlos junto a una base recien creada
    es peor que la corrupcion de partida: SQLite le aplicaria a la base nueva el
    registro de la que ya no esta.

    Se guarda en `copias/` en vez de borrarla. No sirve para recuperar datos —el
    catalogo se rehace del disco en minutos—, pero si esto vuelve a pasar, tener
    delante la base rota es la diferencia entre averiguar por que y adivinarlo.
    """
    copias = ruta.parent / "copias"
    copias.mkdir(parents=True, exist_ok=True)
    destino = copias / f"{ruta.stem}-rota{ruta.suffix}"
    for sufijo in ("", "-wal", "-shm"):
        origen = Path(f"{ruta}{sufijo}")
        if not origen.exists():
            continue
        try:
            origen.replace(Path(f"{destino}{sufijo}"))
        except OSError:
            try:
                origen.unlink()
            except OSError as e:
                # Casi siempre significa que hay otra instancia con la base
                # abierta. Seguir adelante seria abrir la base rota otra vez.
                raise BaseCorrupta(
                    f"{ruta.name} esta dañado y no se puede apartar ({e.strerror or e}). "
                    f"Comprueba que no haya otra ventana de la app abierta.", ruta) from e
    return destino


def comprobar_integridad(ruta: Path) -> str:
    """Devuelve '' si la base esta sana, o el motivo si no.

    El `finally` no es cosmetico. Cuando el daño es lo bastante gordo, el propio
    `integrity_check` revienta, y cerrando solo en el camino bueno la conexion
    se quedaba abierta justo sobre la base rota. En Windows eso deja el fichero
    tomado, y el que viene detras a apartarlo no puede: la unica base que no se
    podia rehacer era precisamente la que mas falta hacia.
    """
    if not ruta.exists():
        return ""
    con = None
    try:
        con = sqlite3.connect(f"file:{ruta}?mode=ro", uri=True)
        r = con.execute("PRAGMA integrity_check").fetchone()
    except sqlite3.DatabaseError as e:
        return str(e)
    finally:
        if con is not None:
            con.close()
    return "" if r and r[0] == "ok" else (r[0] if r else "sin respuesta")


def copias_disponibles(ruta: Path) -> list[Path]:
    """Las copias guardadas, de la mas reciente a la mas vieja."""
    copias = ruta.parent / "copias"
    if not copias.exists():
        return []
    return sorted(copias.glob(f"{ruta.stem}-*{ruta.suffix}"), reverse=True)


def _migrar(con: sqlite3.Connection) -> None:
    for tabla, columnas in _COLUMNAS_NUEVAS.items():
        existe = con.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name=?",
            (tabla,)).fetchone()
        if not existe:
            continue
        ya = {f["name"] for f in con.execute(f"PRAGMA table_info({tabla})")}
        for nombre, tipo in columnas.items():
            if nombre not in ya:
                con.execute(f"ALTER TABLE {tabla} ADD COLUMN {nombre} {tipo}")

    # La identidad de un fichero pasa a ser su RUTA LOCAL, no la que tenga en un
    # servidor de medios. Sin Plex no hay ruta remota que poner, y ademas la
    # local sirve igual para cruzar el catalogo con el journal.
    hay = {f["name"] for f in con.execute("PRAGMA table_info(trabajos)")} \
        if con.execute("SELECT name FROM sqlite_master WHERE type='table' "
                       "AND name='trabajos'").fetchone() else set()
    if hay and "ruta_local" not in hay:
        # Base tan antigua que solo conocia la ruta del servidor. Sin esta
        # columna, el indice del esquema falla con «no such column».
        con.execute("ALTER TABLE trabajos ADD COLUMN ruta_local TEXT")
        con.execute("UPDATE trabajos SET ruta_local=ruta_remota "
                    "WHERE ruta_local IS NULL")
        hay.add("ruta_local")

    if "ruta_local" in hay:
        indices = {r["name"] for r in con.execute("PRAGMA index_list(trabajos)")}
        if "idx_trab_ruta_local" not in indices:
            # Duplicados historicos: cuando la identidad era la ruta remota, dos
            # filas podian apuntar al mismo fichero local. Hay que quedarse con
            # UNA, y no puede ser «la mas reciente» sin mas: si el par es
            # (aprobado, con su tamaño nuevo) y (rechazado, posterior), quedarse
            # con el segundo borra una sustitucion real y su parte del historico
            # de ahorro. Manda quien lleva el dato.
            con.execute(
                "DELETE FROM trabajos WHERE id NOT IN ("
                "  SELECT (SELECT t2.id FROM trabajos t2"
                "          WHERE t2.ruta_local IS t.ruta_local"
                "          ORDER BY (t2.estado='aprobado') DESC,"
                "                   (t2.tamano_nuevo IS NOT NULL) DESC,"
                "                   t2.id DESC LIMIT 1)"
                "  FROM trabajos t GROUP BY t.ruta_local)")
            con.execute("DROP INDEX IF EXISTS idx_trab_ruta")
            con.execute("CREATE UNIQUE INDEX IF NOT EXISTS idx_trab_ruta_local "
                        "ON trabajos (ruta_local)")
    con.commit()


# Bases ya revisadas en este proceso. El chequeo son ~120 ms sobre un catalogo de
# 12 MB, pero `BaseCatalogo()` se construye a cada repintado de la barra de
# estado y a cada cambio de pestaña: revisar en todas seria pagarlo cien veces.
_revisadas: set[str] = set()


def _abrir(ruta: Path, esquema: str | None, precioso: bool = False,
           rehacer_si_rota: bool = False) -> sqlite3.Connection:
    """Abre la base y, antes, se asegura de que esta entera.

    La app estuvo funcionando sobre un journal roto sin decir ni una palabra: el
    marcador daba cero y todo lo demas parecia normal. Revisar al abrir cuesta
    milisegundos y convierte un desastre silencioso en un aviso.

    Lo que se hace con una base rota depende de si se puede rehacer:

      - `precioso` (el journal): no se toca NADA y se avisa. Dentro esta el
        unico rastro de que un original existio.
      - `rehacer_si_rota` (el catalogo): se aparta y se empieza de cero. Es
        cache; volver a escanear cuesta minutos y no pierde nada.

    Sin la segunda rama, el catalogo roto no daba ni un aviso al abrir: se
    colaba, y reventaba despues en la primera consulta que recorriese la tabla
    —`contar()`, en el repintado de la barra de estado— con la ventana ya a
    medio construir. Es decir, la app no abria y no decia por que.
    """
    ruta.parent.mkdir(parents=True, exist_ok=True)
    if precioso:
        motivo = comprobar_integridad(ruta)
        if motivo and _solo_indices(motivo):
            # Un indice descuadrado NO es el historial en peligro: la tabla
            # esta entera y el indice se reconstruye desde ella. Mandar a
            # restaurar la copia de ayer por esto es tirar el trabajo del dia
            # para arreglar algo que se arregla en un segundo y sin perder nada.
            _copia_de_seguridad(ruta)
            motivo = _rehacer_indices(ruta)
        if motivo:
            raise BaseCorrupta(
                f"{ruta.name} no pasa el chequeo de integridad: {motivo[:200]}",
                ruta)
        _copia_de_seguridad(ruta)
    elif rehacer_si_rota and str(ruta) not in _revisadas:
        _revisadas.add(str(ruta))
        motivo = comprobar_integridad(ruta)
        if motivo:
            global catalogo_rehecho
            apartada = _apartar_rota(ruta)
            _apartadas[str(ruta)] = apartada
            catalogo_rehecho = (
                f"{ruta.name} estaba dañado y lo he apartado en {apartada}. "
                f"Se rehace volviendo a escanear tus carpetas.")
    con = sqlite3.connect(str(ruta), check_same_thread=False)
    con.row_factory = sqlite3.Row
    con.execute("PRAGMA journal_mode=WAL")
    con.execute("PRAGMA foreign_keys=ON")
    # Se migra ANTES y DESPUES del esquema, y las dos pasadas hacen falta:
    #
    #  - Antes, por una base que ya existe. El esquema crea un indice UNIQUE
    #    sobre trabajos.ruta_local; si se ejecuta primero, una base de la version
    #    anterior con rutas repetidas revienta ahi con IntegrityError y no vuelve
    #    a abrir NUNCA, ni siquiera para rescatar el historial. Ademas, con el
    #    indice ya creado, el codigo que deduplica no llegaba a ejecutarse.
    #  - Despues, por una base nueva. En la primera pasada no habia tablas que
    #    migrar; el esquema acaba de crearlas, y las columnas que se anadieron
    #    despues de la primera version viven en _COLUMNAS_NUEVAS, no en el
    #    esquema. Sin esta segunda pasada, una instalacion recien hecha se queda
    #    sin ellas.
    #
    # _migrar mira lo que hay antes de tocar nada, asi que la segunda pasada no
    # cuesta mas que unas consultas a sqlite_master.
    _migrar(con)
    if esquema:
        con.executescript(esquema)
        _migrar(con)
    con.commit()
    return con


COLUMNAS_PELICULA = [
    "raiz_id", "ruta_local", "ruta_remota", "relativa", "obra", "temporada",
    "episodio", "mtime", "origen", "titulo", "anio", "codec", "contenedor",
    "tamano", "duracion", "ancho", "alto", "fps", "vbr", "abr", "idiomas_audio",
    "n_audio", "n_subs", "bpp", "ahorro_estimado", "existe", "refrescado",
]


class BaseCatalogo:
    """Cache de lo que hay en las carpetas del usuario.

    Se puede borrar entera sin perder nada: se reconstruye desde el disco. Por
    eso aqui si se puede tirar la tabla ante un cambio de esquema, cosa que con
    el journal seria impensable.
    """

    def __init__(self) -> None:
        ruta = config().datos / "catalogo.sqlite"
        # El esquema se aplica DESPUES de tirar la tabla vieja: si no, los
        # indices nuevos se intentan crear sobre columnas que aun no existen.
        self.con = _abrir(ruta, esquema=None, rehacer_si_rota=True)
        self._asegurar_version()
        apartada = _apartadas.pop(str(ruta), None)
        if apartada is not None:
            self._rescatar_raices(apartada)

    def _rescatar_raices(self, apartada: Path) -> None:
        """Devuelve sus carpetas a un catalogo recien rehecho.

        Las peliculas se recuperan solas volviendo a escanear. LAS CARPETAS no:
        viven en esta misma base y en ningun otro sitio del que la app las lea
        —ajustes.json guarda una copia, pero solo la mira para saber si esto ya
        se ha configurado alguna vez—. Sin este rescate, rehacer el catalogo se
        lleva por delante la configuracion y la app abre como recien instalada,
        que es peor que el problema que estaba arreglando.

        La corrupcion casi nunca alcanza a `raices`: son cuatro filas en una
        pagina que no se toca desde hace meses, mientras que `peliculas` se
        reescribe entera en cada escaneo. Aun asi, si tampoco se puede leer,
        queda la lista de ajustes.json.
        """
        rutas: list[str] = []
        try:
            vieja = sqlite3.connect(f"file:{apartada}?mode=ro", uri=True)
            try:
                rutas = [r[0] for r in vieja.execute(
                    "SELECT ruta FROM raices ORDER BY id")]
            finally:
                vieja.close()
        except sqlite3.DatabaseError:
            pass
        if not rutas:
            rutas = [str(r) for r in (config().get("raices", []) or [])]
        for r in rutas:
            try:
                self.anadir_raiz(r)
            except sqlite3.DatabaseError:
                pass

    def _asegurar_version(self) -> None:
        actual = self.con.execute("PRAGMA user_version").fetchone()[0]
        cols = {f["name"] for f in self.con.execute("PRAGMA table_info(peliculas)")}
        if cols and (actual < VERSION_CATALOGO or "raiz_id" not in cols):
            # es cache: se tira y se vuelve a llenar desde el disco
            with self.con:
                self.con.execute("DROP TABLE IF EXISTS peliculas")
                for idx in ("idx_pelis_bpp", "idx_pelis_ahorro", "idx_pelis_rama",
                            "idx_pelis_raiz", "idx_pelis_obra"):
                    self.con.execute(f"DROP INDEX IF EXISTS {idx}")
        self.con.executescript(ESQUEMA_CATALOGO)
        if actual != VERSION_CATALOGO:
            with self.con:
                self.con.execute(f"PRAGMA user_version={VERSION_CATALOGO}")

    # -- raices ------------------------------------------------------------
    def raices(self, solo_activas: bool = False) -> list[sqlite3.Row]:
        sql = "SELECT * FROM raices"
        if solo_activas:
            sql += " WHERE activa=1"
        return self.con.execute(sql + " ORDER BY id").fetchall()

    def anadir_raiz(self, ruta: str, etiqueta: str = "") -> int:
        ruta = os.path.normpath(str(ruta))
        with self.con:
            self.con.execute(
                "INSERT OR IGNORE INTO raices (ruta, etiqueta) VALUES (?,?)",
                (ruta, etiqueta or os.path.basename(ruta.rstrip("\\/")) or ruta))
        f = self.con.execute("SELECT id FROM raices WHERE ruta=?", (ruta,)).fetchone()
        return int(f["id"])

    def quitar_raiz(self, raiz_id: int) -> None:
        """Quita la raiz y SUS peliculas; las de las demas no se tocan."""
        with self.con:
            self.con.execute("DELETE FROM peliculas WHERE raiz_id=?", (raiz_id,))
            self.con.execute("DELETE FROM raices WHERE id=?", (raiz_id,))

    def marcar_escaneada(self, raiz_id: int, seccion_plex: str | None = None) -> None:
        with self.con:
            self.con.execute(
                "UPDATE raices SET escaneada=?, seccion_plex=COALESCE(?, seccion_plex) "
                "WHERE id=?", (ahora(), seccion_plex, raiz_id))

    # -- peliculas ---------------------------------------------------------
    def huellas(self, raiz_id: int) -> dict[str, tuple[int, float]]:
        """{ruta: (tamaño, mtime)} de lo ya catalogado bajo una raiz.

        Es lo que permite que el segundo escaneo no vuelva a llamar a ffprobe:
        con os.stat se ve en segundos que fichero ha cambiado.
        """
        return {r["ruta_local"]: (r["tamano"] or 0, r["mtime"] or 0.0)
                for r in self.con.execute(
                    "SELECT ruta_local, tamano, mtime FROM peliculas WHERE raiz_id=?",
                    (raiz_id,))}

    def guardar_lote(self, filas: Iterable[dict[str, Any]]) -> int:
        """UPSERT por lotes. Un corte deja hecho lo que ya se habia escrito."""
        marca = ahora()
        datos = []
        for f in filas:
            f = dict(f)
            f.setdefault("refrescado", marca)
            f.setdefault("existe", 1)
            datos.append(tuple(f.get(c) for c in COLUMNAS_PELICULA))
        if not datos:
            return 0
        marcas = ",".join("?" * len(COLUMNAS_PELICULA))
        actualiza = ",".join(f"{c}=excluded.{c}" for c in COLUMNAS_PELICULA
                             if c != "ruta_local")
        with self.con:
            self.con.executemany(
                f"INSERT INTO peliculas ({','.join(COLUMNAS_PELICULA)}) "
                f"VALUES ({marcas}) "
                f"ON CONFLICT(ruta_local) DO UPDATE SET {actualiza}", datos)
        return len(datos)

    def retirar_ausentes(self, raiz_id: int, vistas: set[str],
                         permitir_vaciado: bool = False) -> int:
        """Borra las filas de esa raiz que ya no aparecieron en el escaneo.

        Un escaneo que no vio NADA casi nunca significa «la carpeta esta vacia»:
        significa que la unidad de red no responde, que el disco externo no esta
        enchufado o que la letra cambio. Recorrer una carpeta inalcanzable no da
        error —os.walk se lo traga y devuelve cero ficheros—, asi que sin esta
        guarda un mapeo caducado borraba el catalogo entero de esa carpeta y lo
        presentaba como un escaneo correcto.

        Vaciar de verdad una carpeta hay que pedirlo a proposito.
        """
        previas = {r["ruta_local"] for r in self.con.execute(
            "SELECT ruta_local FROM peliculas WHERE raiz_id=?", (raiz_id,))}
        if previas and not vistas and not permitir_vaciado:
            return 0
        fuera = previas - vistas
        if fuera:
            with self.con:
                self.con.executemany(
                    "DELETE FROM peliculas WHERE ruta_local=?",
                    [(r,) for r in fuera])
        return len(fuera)

    def todas(self, solo_existentes: bool = True,
              raiz_id: int | None = None) -> list[sqlite3.Row]:
        sql = "SELECT * FROM peliculas"
        cond, args = [], []
        if solo_existentes:
            cond.append("existe=1")
        if raiz_id is not None:
            cond.append("raiz_id=?")
            args.append(raiz_id)
        if cond:
            sql += " WHERE " + " AND ".join(cond)
        return self.con.execute(sql + " ORDER BY ahorro_estimado DESC", args).fetchall()

    # Cuanto puede diferir la duracion de dos ficheros y seguir siendo la misma
    # obra. Un reencode conserva la duracion casi exacta; un 2 % cubre los
    # segundos que se van en cortes de cabecera o en el redondeo del contenedor.
    MARGEN_DURACION = 0.02

    def gemelos_hevc(self) -> dict[str, dict[str, Any]]:
        """Candidatas que YA existen convertidas en otro fichero.

        Pasa de verdad: se convierte una temporada entera y queda un original
        sin borrar. Codificarlo otra vez son cuarenta minutos de CPU para
        fabricar algo que ya esta ahi al lado.

        La identidad es el NOMBRE DEL FICHERO sin extension, dentro de la misma
        carpeta. Convertir deja «peli.mkv» y «peli.mp4» uno al lado del otro, y
        eso no admite discusion.

        Lo que se probo antes y NO vale:
          - solo la carpeta: para una pelicula la «obra» ES la carpeta, asi que
            dos peliculas guardadas juntas se emparejaban entre si. 21 falsos
            positivos y 45 GB de «duplicados» inventados.
          - carpeta + titulo + duracion: sigue fallando, porque distintas
            peliculas comparten titulo en español y duran parecido. Emparejo
            «We Die Young» con «Rumble Fish» (las dos «La ley de la calle») y
            «Pursued» con «The Running Man» (las dos «Perseguido»).

        Tampoco se admite que un nombre sea prefijo del otro: «Rocky.mkv» y
        «Rocky 2.mkv» pasarian el filtro. Si alguien renombro el convertido, se
        pierde la deteccion; eso es preferible a senalar mal un fichero.
        """
        filas = self.con.execute("""
            SELECT ruta_local, tamano, codec, ancho, alto, duracion, existe
            FROM peliculas WHERE existe=1
        """).fetchall()

        # (carpeta, nombre sin extension) -> las versiones que hay de ese nombre
        por_nombre: dict[tuple[str, str], list[sqlite3.Row]] = {}
        for f in filas:
            carpeta, nombre = os.path.split(f["ruta_local"])
            clave = (os.path.normcase(carpeta),
                     os.path.normcase(os.path.splitext(nombre)[0]))
            por_nombre.setdefault(clave, []).append(f)

        salida: dict[str, dict[str, Any]] = {}
        for hermanos in por_nombre.values():
            if len(hermanos) < 2:
                continue
            hechos = [h for h in hermanos if h["codec"] in ("hevc", "av1")]
            pendientes = [h for h in hermanos if h["codec"] not in ("hevc", "av1")]
            if not hechos or not pendientes:
                continue
            gemelo = min(hechos, key=lambda h: h["tamano"] or 0)
            for p in pendientes:
                # Cinturon: mismo nombre pero duraciones distintas es otra cosa
                # (un corte del director, un montaje distinto). No se toca.
                da, db = p["duracion"] or 0, gemelo["duracion"] or 0
                if da > 0 and db > 0 and \
                        abs(da - db) / max(da, db) > self.MARGEN_DURACION:
                    continue
                salida[p["ruta_local"]] = {
                    "ruta": gemelo["ruta_local"], "tamano": gemelo["tamano"],
                    "codec": gemelo["codec"], "ancho": gemelo["ancho"],
                    "alto": gemelo["alto"]}
        return salida

    def por_ruta(self, ruta: str):
        return self.con.execute(
            "SELECT * FROM peliculas WHERE ruta_local=?",
            (os.path.normpath(str(ruta)),)).fetchone()

    def contar(self, raiz_id: int | None = None) -> int:
        if raiz_id is None:
            return self.con.execute("SELECT count(*) FROM peliculas").fetchone()[0]
        return self.con.execute(
            "SELECT count(*) FROM peliculas WHERE raiz_id=?", (raiz_id,)).fetchone()[0]

    def refrescado(self) -> str | None:
        r = self.con.execute("SELECT max(refrescado) FROM peliculas").fetchone()
        return r[0] if r else None


class _ConexionProtegida:
    """Conexion SQLite compartida entre hilos, serializada con un RLock.

    Varios hilos del servicio usan el mismo `journal.con`. Sin cerrojo, la
    transaccion implicita de uno se mezcla con la del otro: el `commit` de un
    hilo confirma escrituras a medias del otro, y un `rollback` puede deshacer
    las suyas. El cerrojo se toma por llamada y por bloque `with self.con:`.
    """

    def __init__(self, con: sqlite3.Connection, cerrojo: threading.RLock) -> None:
        self._con = con
        self._cerrojo = cerrojo

    def __getattr__(self, nombre: str):
        atributo = getattr(self._con, nombre)
        if not callable(atributo):
            return atributo

        def llamado(*args, **kwargs):
            with self._cerrojo:
                return atributo(*args, **kwargs)

        return llamado

    def __enter__(self):
        self._cerrojo.acquire()
        try:
            self._con.__enter__()
        except BaseException:
            self._cerrojo.release()
            raise
        return self._con

    def __exit__(self, exc_type, exc, tb):
        try:
            return self._con.__exit__(exc_type, exc, tb)
        finally:
            self._cerrojo.release()


class BaseJournal:
    def __init__(self) -> None:
        # precioso=True: el catalogo se reconstruye desde el disco en minutos,
        # esto no se reconstruye desde ningun sitio.
        self._cerrojo = threading.RLock()
        self.con = _ConexionProtegida(
            _abrir(config().datos / "journal.sqlite", ESQUEMA_JOURNAL,
                   precioso=True),
            self._cerrojo)

    # -- trabajos ----------------------------------------------------------
    def encolar(self, peli: dict[str, Any]) -> int:
        """Alta idempotente. Una pelicula ya sustituida NO se reabre sola."""
        return self.encolar_muchas([peli])[0]

    def encolar_muchas(self, peliculas: list[dict[str, Any]]) -> list[int]:
        """Da de alta muchas en UNA transaccion.

        Antes era un commit con fsync por pelicula: 2 ms cada una, o sea catorce
        segundos congelado al mandar una serie de 7.000 episodios.

        Una pelicula ya 'aprobado' no vuelve a la cola aunque se marque: esta
        hecha, y reabrirla la codificaria dos veces.
        """
        if not peliculas:
            return []
        marca = ahora()
        rutas = [p["ruta_local"] for p in peliculas]
        existentes = {}
        for trozo in range(0, len(rutas), 400):
            grupo = rutas[trozo:trozo + 400]
            marcas = ",".join("?" * len(grupo))
            for f in self.con.execute(
                    f"SELECT id, ruta_local, estado, fichero_nuevo FROM trabajos "
                    f"WHERE ruta_local IN ({marcas})", grupo):
                existentes[f["ruta_local"]] = (
                    f["id"], f["estado"], f["fichero_nuevo"])

        nuevas, reabrir, reabrir_rapido, ids = [], [], [], []
        for p in peliculas:
            r = p["ruta_local"]
            if r in existentes:
                tid, estado, fichero_nuevo = existentes[r]
                ids.append(tid)
                if estado in TERMINALES and estado != "aprobado":
                    if (estado == "error" and fichero_nuevo
                            and os.path.exists(fichero_nuevo)):
                        # El fallo fue posterior a la codificacion: conservar el
                        # fichero y su CRF evita volver a pagar horas de CPU.
                        reabrir_rapido.append(tid)
                    else:
                        reabrir.append(tid)
            else:
                nuevas.append((p.get("ruta_remota") or r, r, p.get("titulo"),
                               p.get("obra"), _etiqueta_de(p), p.get("tamano"),
                               marca, marca))
        with self.con:
            if reabrir:
                self.con.executemany(
                    "UPDATE trabajos SET estado='pendiente', mensaje=NULL, crf=NULL,"
                    " vmaf=NULL, vmaf_real=NULL, tamano_nuevo=NULL,"
                    " fichero_nuevo=NULL, archivado=0, actualizado=? WHERE id=?",
                    [(marca, t) for t in reabrir])
            if reabrir_rapido:
                self.con.executemany(
                    "UPDATE trabajos SET estado='pendiente', mensaje=NULL,"
                    " archivado=0, actualizado=? WHERE id=?",
                    [(marca, t) for t in reabrir_rapido])
            if nuevas:
                self.con.executemany(
                    "INSERT INTO trabajos (ruta_remota, ruta_local, titulo, obra,"
                    " etiqueta, estado, tamano_original, creado, actualizado) "
                    "VALUES (?,?,?,?,?,'pendiente',?,?,?) "
                    "ON CONFLICT(ruta_local) DO NOTHING", nuevas)
        if nuevas:
            marcas = ",".join("?" * len(nuevas))
            for f in self.con.execute(
                    f"SELECT id FROM trabajos WHERE ruta_local IN ({marcas})",
                    [n[1] for n in nuevas]):
                ids.append(int(f["id"]))
        return ids

    def actualizar(self, trabajo_id: int, **campos: Any) -> None:
        if not campos:
            return
        campos["actualizado"] = ahora()
        sets = ", ".join(f"{k}=?" for k in campos)
        with self.con:
            self.con.execute(f"UPDATE trabajos SET {sets} WHERE id=?",
                             (*campos.values(), trabajo_id))

    def registrar(self, trabajo_id: int, fase: str, texto: str) -> None:
        with self.con:
            self.con.execute(
                "INSERT INTO eventos (trabajo_id, ts, fase, texto) VALUES (?,?,?,?)",
                (trabajo_id, ahora(), fase, texto))

    def trabajo(self, trabajo_id: int) -> sqlite3.Row | None:
        return self.con.execute("SELECT * FROM trabajos WHERE id=?",
                                (trabajo_id,)).fetchone()

    def quitar(self, ids: Iterable[int]) -> tuple[int, list[str], list[str]]:
        """Saca trabajos de la cola del todo. Devuelve (quitados, ficheros, vetados).

        `ficheros` son los codificados que quedaban en el area de trabajo y que
        el llamante deberia borrar: si no, ocupan gigabytes que ya no sirven.

        Una sustitucion aprobada NO se quita nunca. De esas filas sale el total
        ahorrado de toda la vida, y ademas el original ya esta en la papelera:
        borrar la fila dejaria el fichero viejo ahi sin nadie que sepa por que.
        Para sacarlas de la vista esta `archivar_cerrados`.
        """
        ids = [int(i) for i in ids]
        if not ids:
            return 0, [], []
        marcas = ",".join("?" * len(ids))
        filas = self.con.execute(
            f"SELECT id, estado, fichero_nuevo, titulo, etiqueta FROM trabajos "
            f"WHERE id IN ({marcas})", ids).fetchall()

        quitar, ficheros, vetados = [], [], []
        for f in filas:
            if f["estado"] in ("aprobado", "sustituyendo"):
                vetados.append(f["etiqueta"] or f["titulo"] or f"#{f['id']}")
                continue
            quitar.append(f["id"])
            if f["fichero_nuevo"]:
                ficheros.append(f["fichero_nuevo"])
        if quitar:
            marcas = ",".join("?" * len(quitar))
            with self.con:
                self.con.execute(
                    f"DELETE FROM eventos WHERE trabajo_id IN ({marcas})", quitar)
                self.con.execute(
                    f"DELETE FROM trabajos WHERE id IN ({marcas})", quitar)
        return len(quitar), ficheros, vetados

    def abiertos(self) -> list[sqlite3.Row]:
        marcas = ",".join("?" * len(TERMINALES))
        return self.con.execute(
            f"SELECT * FROM trabajos WHERE estado NOT IN ({marcas}) ORDER BY id",
            tuple(TERMINALES)).fetchall()

    def todos(self, incluir_archivados: bool = False) -> list[sqlite3.Row]:
        sql = "SELECT * FROM trabajos"
        if not incluir_archivados:
            sql += " WHERE COALESCE(archivado,0)=0"
        return self.con.execute(sql + " ORDER BY id DESC").fetchall()

    def archivar_cerrados(self) -> int:
        """Saca de la vista los trabajos cerrados SIN borrar su fila.

        Borrarlos perdia el historico de espacio ahorrado, que es justo lo que
        alimenta el marcador. Un boton de presentacion no puede destruir la
        unica cifra que la app no puede reconstruir.
        """
        with self.con:
            cur = self.con.execute(
                "UPDATE trabajos SET archivado=1, actualizado=? "
                "WHERE COALESCE(archivado,0)=0 AND estado IN "
                "('aprobado','rechazado','no_rentable')", (ahora(),))
            return cur.rowcount

    def cuentas(self) -> dict[str, int]:
        """Cuantos trabajos hay de cada estado, en UNA sola consulta.

        La cola se repinta cada 1,2 segundos y ahora cada chip lleva su cuenta
        escrita dentro («Te esperan · 3»). Con una consulta por chip serian
        ocho viajes a la base por repintado, y sobre una biblioteca grande eso
        se nota justo cuando intentas pulsar uno. Un GROUP BY sobre el indice
        de estado los trae todos de golpe.

        Las claves de estado cuentan TODAS las filas, archivadas incluidas:
        cada chip de estado es el registro completo de su estado y no una vista
        de trabajo. Aparte van las dos cuentas que si miran el archivo, con
        nombres que ningun estado usa:

          - `en_la_cola`: filas sin archivar. Es la cuenta del chip «Todas».
          - `resueltas`: filas sin archivar ya decididas. Es lo que se llevaria
            «Archivar lo resuelto», y hay que saber si es cero para no ofrecer
            un boton que no haria nada.

        Los estados sin ninguna fila salen a cero y no ausentes: quien pinta un
        chip no deberia tener que acordarse de poner un `.get`.
        """
        cuenta = {e: 0 for e in ESTADOS}
        cuenta["en_la_cola"] = 0
        cuenta["resueltas"] = 0
        for f in self.con.execute(
                "SELECT estado, COUNT(*) AS n, "
                "SUM(CASE WHEN COALESCE(archivado,0)=0 THEN 1 ELSE 0 END) AS vivas "
                "FROM trabajos GROUP BY estado"):
            vivas = int(f["vivas"] or 0)
            cuenta[f["estado"]] = int(f["n"])
            cuenta["en_la_cola"] += vivas
            if f["estado"] in ARCHIVABLES:
                cuenta["resueltas"] += vivas
        return cuenta

    def por_estado(self, estados: str | Iterable[str],
                   incluir_archivados: bool = True) -> list[sqlite3.Row]:
        """Las filas de uno o varios estados, de la mas nueva a la mas vieja.

        Es lo que pide cada chip de la cola. El orden es el de `todos()` —id
        descendente— y no el de `descartados()`: la tabla se lee de arriba
        abajo, asi que lo ultimo que ha pasado tiene que salir arriba. Con el
        orden ascendente, el descarte que acabas de ver fallar aparecia el
        ultimo de doscientas filas.

        `incluir_archivados` viene puesto a True a proposito: un chip de estado
        es el registro COMPLETO de su estado, archivo incluido. Quien quiera la
        lista de trabajo —lo que queda por hacer— tiene `todos()`.
        """
        if isinstance(estados, str):
            estados = (estados,)
        estados = tuple(estados)
        if not estados:
            return []
        marcas = ",".join("?" * len(estados))
        sql = f"SELECT * FROM trabajos WHERE estado IN ({marcas})"
        if not incluir_archivados:
            sql += " AND COALESCE(archivado,0)=0"
        return self.con.execute(sql + " ORDER BY id DESC", estados).fetchall()

    def eventos(self, trabajo_id: int, limite: int = 60) -> list[sqlite3.Row]:
        return self.con.execute(
            "SELECT * FROM eventos WHERE trabajo_id=? ORDER BY id DESC LIMIT ?",
            (trabajo_id, limite)).fetchall()

    def sondas_caducadas(self, version_actual: int) -> list[sqlite3.Row]:
        """Trabajos cuyo CRF salio de una sonda de un metodo anterior.

        Cuando cambia como se mide, los resultados viejos dejan de ser
        comparables. Sin esta marca, un CRF elegido con una medida que ya sabemos
        mala se quedaba en la base para siempre y nadie se enteraba.
        """
        return self.con.execute(
            "SELECT * FROM trabajos WHERE crf IS NOT NULL "
            "AND COALESCE(version_sonda,0) < ? "
            "AND estado NOT IN ('aprobado','rechazado') ORDER BY id",
            (version_actual,)).fetchall()

    def crf_de_obra(self, obra: str | None, excluir: int,
                    version_actual: int, motor: str = "cpu") -> int | None:
        """CRF que ya funciono en otro episodio de la misma obra.

        Solo cuenta si lo midio la version de sonda vigente y con el mismo
        motor (el CRF de x265 y el CQ de NVENC no son comparables), y se
        prefiere el de un episodio ya aprobado: ese ha pasado ademas por la
        verificacion y por el ojo del usuario. Los descartados por no rentables
        no valen de guia.
        """
        if not obra:
            return None
        f = self.con.execute(
            "SELECT crf FROM trabajos WHERE obra=? AND id<>? AND crf IS NOT NULL"
            " AND COALESCE(version_sonda,0)>=? AND estado NOT IN"
            " ('rechazado','no_rentable','error')"
            " AND COALESCE(motor,'cpu')=?"
            " ORDER BY (estado='aprobado') DESC, id DESC LIMIT 1",
            (obra, excluir, version_actual, motor)).fetchone()
        return int(f["crf"]) if f else None

    def caducar_sondas(self, ids: Iterable[int]) -> int:
        """Borra el resultado de la sonda para que se rehaga desde cero."""
        ids = list(ids)
        if not ids:
            return 0
        with self.con:
            self.con.executemany(
                "UPDATE trabajos SET crf=NULL, vmaf=NULL, vmaf_real=NULL, "
                "ahorro_sondeado=NULL, version_sonda=0, actualizado=? WHERE id=?",
                [(ahora(), i) for i in ids])
        return len(ids)

    def reintentables(self) -> list[sqlite3.Row]:
        """Todos los trabajos que quedaron en error.

        Da igual en que fase cayeron: si fallo, se puede volver a intentar. Lo
        unico que cambia es cuanto trabajo hay que rehacer, y de eso se ocupa
        `reintentar`.
        """
        return self.con.execute(
            "SELECT * FROM trabajos WHERE estado='error' ORDER BY id").fetchall()

    def descartados(self) -> list[sqlite3.Row]:
        """Todos los trabajos marcados 'no_rentable', archivados incluidos.

        A diferencia de `todos()`, que oculta lo archivado por defecto, aqui
        hace falta verlo entero: un descarte de hace semanas que ya se saco de
        la vista con «Archivar lo resuelto» tiene que poder revisarse igual que
        uno de ayer. Es lo que consulta la pantalla para decidir si mostrar el
        boton de volver a sondear, y lo que usa `_por_que_no_rentable.py` para
        comparar un descarte con sus hermanos de obra.
        """
        return self.con.execute(
            "SELECT * FROM trabajos WHERE estado='no_rentable' "
            "ORDER BY id").fetchall()

    def cuantos_descartados(self) -> int:
        """Solo el numero, para el refresco de la pantalla.

        La cola se repinta cada 1,2 segundos y los descartados no se archivan
        nunca del todo: en una biblioteca grande son miles de filas, y traerlas
        enteras con `SELECT *` para acabar preguntando solo si la lista esta
        vacia es justo la consulta cara que el resto de esta pantalla evita a
        proposito. Las filas se piden solo cuando alguien pulsa el boton.
        """
        f = self.con.execute(
            "SELECT COUNT(*) n FROM trabajos WHERE estado='no_rentable'"
        ).fetchone()
        return int(f["n"]) if f else 0

    def resondear(self, ids: Iterable[int]) -> int:
        """Devuelve a la cola trabajos 'no_rentable', repitiendo la sonda entera.

        Aparece por un caso real: una serie con todos los episodios codificados
        igual tuvo uno solo descartado por un margen de decimas en la medida de
        la sonda, y `no_rentable` es terminal, asi que se quedaba ahi para
        siempre sin forma de pedir una segunda opinion.

        Es deliberadamente DISTINTO de `reintentar`: alli se conserva el
        fichero ya codificado si sobrevive, porque el fallo fue posterior a la
        codificacion y repetirla seria tirar horas de CPU sin necesidad. Aqui
        lo que esta en duda es la MEDIDA misma —el CRF, el VMAF, el ahorro que
        dijo la sonda—, asi que conservar el CRF seria repetir exactamente la
        decision que se quiere poner en duda. Por eso se borra todo el
        resultado de la sonda y se vuelve a medir desde cero, igual que
        `caducar_sondas` pero ademas devolviendo el trabajo a 'pendiente'.

        Devuelve cuantos trabajos se han movido.
        """
        ids = list(ids)
        if not ids:
            return 0
        with self.con:
            self.con.executemany(
                # Se limpia lo mismo que limpia la rama «rehacer entera» de
                # `reintentar`, y por la misma razon: si quedara un
                # `fichero_nuevo` de un intento anterior, `procesar` lo daria
                # por bueno —solo mira si el fichero existe— y pasaria a
                # verificar un codificado que ya no corresponde al CRF que
                # acaba de decidir la sonda nueva.
                "UPDATE trabajos SET estado='pendiente', mensaje=NULL,"
                " crf=NULL, vmaf=NULL, vmaf_real=NULL, ahorro_sondeado=NULL,"
                " fichero_nuevo=NULL, tamano_nuevo=NULL, srt=NULL,"
                " estado_sub=NULL, desfase_sub=NULL,"
                " version_sonda=0, archivado=0, actualizado=? WHERE id=?",
                [(ahora(), i) for i in ids])
        return len(ids)

    @staticmethod
    def conserva_codificado(trabajo: sqlite3.Row) -> bool:
        """True si el fichero ya codificado sigue en el area de trabajo."""
        import os
        return bool(trabajo["fichero_nuevo"] and os.path.exists(trabajo["fichero_nuevo"]))

    def reintentar(self, ids: Iterable[int]) -> tuple[int, int]:
        """Devuelve a la cola los trabajos indicados.

        Si el fichero codificado sobrevive, se conserva junto con su CRF y la
        pelicula solo se reverifica: seria absurdo repetir horas de CPU por un
        fallo posterior a la codificacion. Si no, se limpia todo y vuelve a
        sondear desde cero —tambien el CRF, porque puede venir de una medida
        que ya sabemos mala—.

        Devuelve (cuantas se reverifican, cuantas se rehacen enteras).
        """
        rapidas, completas = 0, 0
        for tid in list(ids):
            t = self.trabajo(tid)
            if t is None:
                continue
            if self.conserva_codificado(t):
                self.actualizar(tid, estado="pendiente", mensaje=None)
                rapidas += 1
            else:
                self.actualizar(tid, estado="pendiente", mensaje=None, crf=None,
                                vmaf=None, fichero_nuevo=None, tamano_nuevo=None,
                                ahorro_sondeado=None, srt=None, estado_sub=None,
                                desfase_sub=None)
                completas += 1
        return rapidas, completas

    def en_revision(self) -> list[sqlite3.Row]:
        """Las que ya estan codificadas y verificadas, esperando el visto bueno.

        Ordenadas por ahorro descendente: si se aprueba una tanda a medias, que
        lo primero que entre sea lo que mas espacio libera.
        """
        return self.con.execute(
            "SELECT * FROM trabajos WHERE estado='revision' "
            "ORDER BY (COALESCE(tamano_original,0) - COALESCE(tamano_nuevo,0)) DESC"
        ).fetchall()

    def siguiente_pendiente(self) -> sqlite3.Row | None:
        """El primero que la cola debe procesar: pendiente, o cortado a medias."""
        return self.con.execute(
            "SELECT * FROM trabajos WHERE estado IN "
            "('pendiente','sondando','codificando','verificando','subtitulos') "
            "ORDER BY id LIMIT 1").fetchone()

    # -- papelera ----------------------------------------------------------
    def anotar_papelera(self, trabajo_id: int, titulo: str, origen: str,
                        destino_remoto: str, destino_local: str, tamano: int,
                        tamano_nuevo: int | None = None,
                        origen_local: str | None = None) -> int:
        """Anota un original retirado, con lo que ocupaba y lo que ocupa ahora.

        Guardar las DOS cifras aqui es lo que hace que el total ahorrado sea
        reconstruible: esta tabla se escribe una vez por sustitucion y casi no
        se vuelve a tocar, asi que es la que mejor sobrevive.
        """
        with self.con:
            cur = self.con.execute(
                "INSERT INTO papelera (trabajo_id, titulo, origen_remoto, "
                "origen_local, destino_remoto, destino_local, tamano, "
                "tamano_nuevo, movido_en) VALUES (?,?,?,?,?,?,?,?,?)",
                (trabajo_id, titulo, origen, origen_local or origen,
                 destino_remoto, destino_local, tamano, tamano_nuevo, ahora()))
            return int(cur.lastrowid)

    def papelera_viva(self) -> list[sqlite3.Row]:
        return self.con.execute(
            "SELECT * FROM papelera WHERE purgado_en IS NULL ORDER BY movido_en"
        ).fetchall()

    def papelera_caducada(self, dias: int,
                          ahora_dt: datetime | None = None
                          ) -> list[sqlite3.Row]:
        """Filas vivas cuyo original ya paso su plazo y cuyo trabajo sigue aprobado.

        Un trabajo en sustitucion o revision no se toca: ahi manda la
        recuperacion de sustituciones interrumpidas. `movido_en` se compara
        como fecha, no como texto, porque distintos husos horarios no ordenan
        igual en ISO.
        """
        if ahora_dt is None:
            ahora_dt = datetime.now(timezone.utc).astimezone()
        elif ahora_dt.tzinfo is None:
            ahora_dt = ahora_dt.astimezone()
        limite = ahora_dt - timedelta(days=dias)
        filas = self.con.execute(
            "SELECT p.* FROM papelera p JOIN trabajos t ON t.id = p.trabajo_id "
            "WHERE p.purgado_en IS NULL AND t.estado='aprobado' "
            "ORDER BY p.movido_en, p.id").fetchall()
        caducadas: list[sqlite3.Row] = []
        for fila in filas:
            try:
                movido = datetime.fromisoformat(fila["movido_en"])
            except (TypeError, ValueError):
                print(f"Aviso: movido_en ilegible en la papelera #{fila['id']}: "
                      f"{fila['movido_en']!r}", file=sys.stderr)
                continue
            if movido.tzinfo is None:
                movido = movido.replace(tzinfo=ahora_dt.tzinfo)
            if movido < limite:
                caducadas.append(fila)
        return caducadas

    def entrada_papelera_viva(self, trabajo_id: int) -> sqlite3.Row | None:
        return self.con.execute(
            "SELECT * FROM papelera WHERE trabajo_id=? AND purgado_en IS NULL "
            "ORDER BY id DESC LIMIT 1", (trabajo_id,)).fetchone()

    def quitar_de_papelera(self, id_fila: int) -> None:
        """Borra la anotacion tras deshacer: el original ya no esta en la papelera."""
        with self.con:
            self.con.execute("DELETE FROM papelera WHERE id=?", (id_fila,))

    def marcar_purgado(self, ids: Iterable[int]) -> None:
        ids = list(ids)
        if not ids:
            return
        with self.con:
            self.con.executemany("UPDATE papelera SET purgado_en=? WHERE id=?",
                                 [(ahora(), i) for i in ids])

    def estados_por_ruta(self) -> dict[str, str]:
        """Que sabe el journal de cada fichero, indexado por su ruta original.

        Lo usa la pantalla de candidatas para no seguir ofreciendo peliculas que
        ya estan hechas. El catalogo viene de Plex y no se entera de una
        sustitucion hasta el siguiente refresco, asi que sin este cruce una
        pelicula ya convertida seguiria en la lista como si faltara por hacer.
        """
        return {t["ruta_local"]: t["estado"] for t in self.con.execute(
            "SELECT ruta_local, estado FROM trabajos")}

    def resumen_ahorro(self) -> dict[str, Any]:
        """Cuanto espacio se ha ganado de verdad desde el principio.

        Distingue dos cosas que no son iguales, y confundirlas seria mentir:

        - **liberado**: peliculas sustituidas cuyo original ya se purgo. Ese
          espacio esta libre en el disco, se puede usar.
        - **retenido**: sustituidas pero con el original todavia en la papelera.
          Ese espacio NO esta libre; mientras la papelera no se vacie el disco
          ocupa incluso mas que antes, porque estan las dos copias.
        """
        aprobadas = self.con.execute(
            "SELECT id, titulo, tamano_original, tamano_nuevo FROM trabajos "
            "WHERE estado='aprobado' AND tamano_original IS NOT NULL "
            "AND tamano_nuevo IS NOT NULL").fetchall()
        en_papelera = {e["trabajo_id"] for e in self.papelera_viva()}

        liberado = retenido = 0
        n_liberadas = n_retenidas = 0
        mejor = ("", 0)
        for t in aprobadas:
            ahorro = int(t["tamano_original"]) - int(t["tamano_nuevo"])
            if t["id"] in en_papelera:
                retenido += ahorro
                n_retenidas += 1
            else:
                liberado += ahorro
                n_liberadas += 1
            if ahorro > mejor[1]:
                mejor = (t["titulo"] or "", ahorro)

        antes = sum(int(t["tamano_original"]) for t in aprobadas)
        despues = sum(int(t["tamano_nuevo"]) for t in aprobadas)
        return {
            "liberado": liberado, "retenido": retenido,
            "peliculas": n_liberadas, "peliculas_retenidas": n_retenidas,
            "antes": antes, "despues": despues,
            "mejor_titulo": mejor[0], "mejor_ahorro": mejor[1],
            "proporcion": (antes - despues) / antes if antes else 0.0,
        }

    def resumen_papelera(self) -> tuple[int, int]:
        r = self.con.execute(
            "SELECT count(*), COALESCE(sum(tamano),0) FROM papelera "
            "WHERE purgado_en IS NULL").fetchone()
        return int(r[0]), int(r[1])
