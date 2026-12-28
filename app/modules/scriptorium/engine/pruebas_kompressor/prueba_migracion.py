# -*- coding: utf-8 -*-
"""Una base de la version anterior tiene que poder abrirse. Siempre.

El journal no se reconstruye desde ningun sitio: dentro esta el historico de
sustituciones y los gigabytes ahorrados de toda la vida. Si un dia deja de
abrirse, no hay de donde sacarlo.

Cuando la identidad de un fichero paso de ser su ruta en el servidor a ser su
ruta local, dos filas distintas pudieron quedar apuntando al mismo fichero. El
esquema nuevo pone un indice UNIQUE sobre esa columna, y se ejecutaba ANTES que
la migracion que quitaba los duplicados: la base reventaba con IntegrityError en
el primer arranque y en todos los siguientes.

Y al deduplicar no vale quedarse con «la fila mas reciente»: si el par es una
sustitucion aprobada y un rechazo posterior sobre el mismo fichero, quedarse con
el segundo borra una sustitucion real y su parte del ahorro historico.

    python prueba_migracion.py
"""
from __future__ import annotations

import os
import sqlite3
import sys
import tempfile

GB = 2 ** 30

# Como era el journal antes: identidad por ruta_remota, sin indice unico y sin
# las columnas que se anadieron despues (vmaf_real, obra, etiqueta...).
ESQUEMA_VIEJO = """
CREATE TABLE trabajos (
  id INTEGER PRIMARY KEY AUTOINCREMENT, ruta_remota TEXT, ruta_local TEXT,
  titulo TEXT, estado TEXT NOT NULL DEFAULT 'pendiente', crf INTEGER,
  vmaf REAL, ahorro_sondeado REAL, tamano_original INTEGER,
  tamano_nuevo INTEGER, fichero_nuevo TEXT, srt TEXT, desfase_sub REAL,
  estado_sub TEXT, mensaje TEXT, creado TEXT, actualizado TEXT);
CREATE INDEX idx_trab_estado ON trabajos (estado);
CREATE TABLE eventos (id INTEGER PRIMARY KEY AUTOINCREMENT,
  trabajo_id INTEGER NOT NULL, ts TEXT NOT NULL, fase TEXT, texto TEXT);
CREATE TABLE papelera (id INTEGER PRIMARY KEY AUTOINCREMENT,
  trabajo_id INTEGER, titulo TEXT, origen_remoto TEXT, destino_remoto TEXT,
  destino_local TEXT NOT NULL, tamano INTEGER, movido_en TEXT,
  purgado_en TEXT);
"""


def _base_vieja(filas, con_ruta_local: bool = True):
    """Deja una base de la version anterior donde la app la va a buscar."""
    base = tempfile.mkdtemp(prefix="kompressor_mig_")
    os.environ["LOCALAPPDATA"] = base
    os.environ["XDG_DATA_HOME"] = base
    from nucleo.config import recargar
    cfg = recargar()
    p = cfg.datos / "journal.sqlite"
    p.parent.mkdir(parents=True, exist_ok=True)

    esquema = ESQUEMA_VIEJO
    if not con_ruta_local:
        esquema = esquema.replace("ruta_local TEXT,\n", "")
    con = sqlite3.connect(str(p))
    con.executescript(esquema)
    campos = ("ruta_remota, ruta_local, titulo, estado, tamano_original,"
              " tamano_nuevo") if con_ruta_local else \
             ("ruta_remota, titulo, estado, tamano_original, tamano_nuevo")
    marcas = ",".join("?" * len(campos.split(",")))
    con.executemany(f"INSERT INTO trabajos ({campos}) VALUES ({marcas})", filas)
    con.commit()
    con.close()
    return p


def main() -> int:
    fallos = []

    def marca(bien: bool, texto: str) -> None:
        print(f"  [{'ok' if bien else 'NO'}] {texto}")
        if not bien:
            fallos.append(texto)

    # --- 1. duplicados, con la trampa del aprobado + rechazado posterior ---
    # El rechazo es POSTERIOR: quedarse con «el ultimo» perderia los 5 GB reales.
    _base_vieja([
        ("/v/Heat.mkv", r"Z:\P\Heat.mkv", "Heat", "aprobado", 8 * GB, 3 * GB),
        ("/w/Heat.mkv", r"Z:\P\Heat.mkv", "Heat", "rechazado", 8 * GB, None),
        ("/v/Solaris.mkv", r"Z:\P\Solaris.mkv", "Solaris", "aprobado",
         5 * GB, 2 * GB),
    ])
    from nucleo import bd

    try:
        j = bd.BaseJournal()
        abrio = True
    except Exception as e:  # noqa: BLE001
        abrio = False
        print(f"       {type(e).__name__}: {e}")
    marca(abrio, "una base con ruta_local repetida se abre")
    if not abrio:
        return 1

    filas = j.con.execute("SELECT titulo, estado, tamano_nuevo FROM trabajos "
                          "ORDER BY id").fetchall()
    marca(len(filas) == 2, f"el duplicado se resuelve a una fila ({len(filas)})")
    marca([f["estado"] for f in filas] == ["aprobado", "aprobado"],
          "se conserva la fila APROBADA, no la mas reciente")
    ahorro = (j.con.execute(
        "SELECT sum(tamano_original-tamano_nuevo) FROM trabajos WHERE "
        "estado='aprobado' AND tamano_nuevo IS NOT NULL").fetchone()[0] or 0) / GB
    marca(ahorro == 8, f"el historico de ahorro sobrevive intacto: {ahorro:.0f} GB")
    idx = {r["name"] for r in j.con.execute("PRAGMA index_list(trabajos)")}
    marca("idx_trab_ruta_local" in idx, "y queda creado el indice unico")

    cols = {r[1] for r in j.con.execute("PRAGMA table_info(trabajos)")}
    marca({"obra", "etiqueta", "vmaf_real", "archivado"} <= cols,
          "las columnas nuevas se anaden en la misma pasada")

    try:
        bd.BaseJournal()
        marca(True, "y vuelve a abrir las veces que haga falta")
    except Exception as e:  # noqa: BLE001
        marca(False, f"al segundo intento fallo: {e}")

    # --- 2. base tan vieja que ni siquiera tenia ruta_local ---------------
    _base_vieja([("/v/Alien.mkv", "Alien", "aprobado", 9 * GB, 4 * GB)],
                con_ruta_local=False)
    try:
        j2 = bd.BaseJournal()
        f = j2.con.execute("SELECT ruta_local FROM trabajos").fetchone()
        marca(f["ruta_local"] == "/v/Alien.mkv",
              "una base sin ruta_local se abre y la rellena desde la remota")
    except Exception as e:  # noqa: BLE001
        marca(False, f"una base sin ruta_local no abre: {type(e).__name__}: {e}")

    # --- 3. un journal danado avisa y deja el camino a las copias ---------
    fallos += rescate_de_copias()

    # --- 4. un catalogo danado se rehace solo, sin llevarse las carpetas --
    fallos += catalogo_que_se_rehace()

    # --- 5. un indice descuadrado se repara, no manda a restaurar nada ----
    fallos += indice_descuadrado()

    print("-" * 70)
    if fallos:
        print("FALLOS:")
        for f in fallos:
            print(f"  · {f}")
        return 1
    print("Una base de la version anterior abre, se deduplica por la fila que")
    print("lleva el dato, el historico no pierde un byte, y si se daña hay")
    print("copias y alguien que las ofrece. El catalogo, que si se puede")
    print("rehacer, se rehace solo y sin llevarse las carpetas por delante.")
    return 0


def rescate_de_copias() -> list[str]:
    """Se guardan siete copias rotando. Que existan y nadie las ofrezca es igual
    que no tenerlas: la app murio una vez sobre un journal roto sin decir nada.
    """
    from nucleo import bd
    from nucleo.config import config

    fallos = []
    print()
    # una base sana, abierta un par de veces para que deje copias
    _base_vieja([("/v/Ran.mkv", r"Z:\P\Ran.mkv", "Ran", "aprobado", 6 * GB, 2 * GB)])
    j = bd.BaseJournal()
    # En Windows el -wal sigue tomado mientras la conexion viva, y hay que
    # poder tocarlo para simular el daño.
    j.con.close()
    ruta = config().datos / "journal.sqlite"
    copias = bd.copias_disponibles(ruta)
    tiene = len(copias) > 0
    print(f"  [{'ok' if tiene else 'NO'}] abrir el journal deja copia "
          f"({len(copias)} guardada(s))")
    if not tiene:
        fallos.append("no se guardo ninguna copia al abrir")

    # ahora se daña el fichero
    with open(ruta, "r+b") as fh:
        fh.seek(64)
        fh.write(b"ESTO NO ES UNA BASE DE DATOS" * 40)
    for extra in (".wal", "-wal", ".shm", "-shm"):
        p = ruta.with_name(ruta.name + extra)
        if p.exists():
            p.unlink()

    try:
        bd.BaseJournal()
        aviso = False
        detalle = "abrio como si nada"
    except bd.BaseCorrupta as e:
        aviso = True
        detalle = str(e)[:54]
    except Exception as e:  # noqa: BLE001
        aviso = False
        detalle = f"{type(e).__name__} en vez de BaseCorrupta: {e}"
    print(f"  [{'ok' if aviso else 'NO'}] un journal dañado se detecta al abrir")
    print(f"       «{detalle}...»")
    if not aviso:
        fallos.append(f"el journal dañado no dio BaseCorrupta: {detalle}")

    quedan = bd.copias_disponibles(ruta)
    hay = len(quedan) > 0
    print(f"  [{'ok' if hay else 'NO'}] y las copias siguen ahi para recuperarlo "
          f"({len(quedan)})")
    if not hay:
        fallos.append("no quedan copias tras el fallo")
    return fallos


def catalogo_que_se_rehace() -> list[str]:
    """El catalogo es cache: ante un daño se aparta y se rehace, sin preguntar.

    Es la otra mitad de `rescate_de_copias`. Las dos bases se dañan igual y
    tienen que reaccionar al reves: el journal no se toca y se avisa, el
    catalogo se tira y se rehace. Un catalogo roto que se colaba reventaba
    despues, con la ventana a medio construir, en la primera consulta que
    recorriese la tabla; y rehacerlo sin mas se llevaba por delante las
    carpetas del usuario, que viven ahi dentro y en ningun otro sitio.
    """
    from nucleo import bd
    from nucleo.config import config

    fallos = []
    print()
    _base_vieja([("/v/Ran.mkv", r"Z:\P\Ran.mkv", "Ran", "aprobado", 6 * GB, 2 * GB)])
    carpetas = [r"Z:\PELIS", r"Y:\SERIES"]
    cat = bd.BaseCatalogo()
    for r in carpetas:
        cat.anadir_raiz(r)
    # La pantalla de ajustes guarda las carpetas en los dos sitios. Aqui se hace
    # igual, porque el rescate se apoya en eso: si el destrozo alcanza tambien a
    # la tabla de raices —que es lo que se simula abajo, machacando la cabecera—
    # lo unico que queda es la lista de ajustes.json.
    config().guardar(raices=carpetas)
    cat.con.close()          # en Windows el -wal sigue tomado si la conexion vive
    bd._revisadas.clear()    # otro arranque: vuelve a mirar

    ruta = config().datos / "catalogo.sqlite"
    with open(ruta, "r+b") as fh:
        fh.seek(64)
        fh.write(b"ESTO NO ES UNA BASE DE DATOS" * 40)

    bd.catalogo_rehecho = ""
    try:
        nueva = bd.BaseCatalogo()
        abrio, detalle = True, ""
    except Exception as e:  # noqa: BLE001
        abrio, detalle = False, f"{type(e).__name__}: {e}"
    print(f"  [{'ok' if abrio else 'NO'}] un catalogo dañado no impide abrir "
          f"{detalle}")
    if not abrio:
        fallos.append(f"el catalogo dañado tumbo la apertura: {detalle}")
        return fallos

    dijo = bool(bd.catalogo_rehecho)
    print(f"  [{'ok' if dijo else 'NO'}] y lo cuenta en vez de aparecer vacio")
    if not dijo:
        fallos.append("se rehizo el catalogo sin decirselo a nadie")

    raices = sorted(r["ruta"] for r in nueva.raices())
    bien = raices == sorted(carpetas)
    print(f"  [{'ok' if bien else 'NO'}] las carpetas del usuario siguen ahi "
          f"({len(raices)})")
    if not bien:
        fallos.append(f"rehacer el catalogo se llevo las carpetas: {raices}")

    sano = bd.comprobar_integridad(ruta) == ""
    print(f"  [{'ok' if sano else 'NO'}] la base nueva pasa el chequeo")
    if not sano:
        fallos.append("el catalogo rehecho tampoco esta sano")

    # y lo que NO debe pasar: que de paso se toque el journal
    intacto = bd.comprobar_integridad(config().datos / "journal.sqlite") == ""
    print(f"  [{'ok' if intacto else 'NO'}] el journal de al lado no se ha tocado")
    if not intacto:
        fallos.append("rehacer el catalogo daño el journal")
    return fallos


def _descuadrar_indice(ruta) -> None:
    """Deja `idx_trab_estado` contando mas filas de las que hay en la tabla.

    Se le esconde el indice a SQLite tocando su esquema, se borran filas —que
    entonces no tocan el arbol del indice, porque para SQLite ese indice no
    existe— y se le vuelve a ensenar. Sale el mismo «wrong # of entries in
    index idx_trab_estado» que aparecio en la app, con la tabla intacta.
    """
    con = sqlite3.connect(str(ruta))
    con.execute("PRAGMA writable_schema=ON")
    guardado = con.execute(
        "SELECT sql, rootpage FROM sqlite_master WHERE name='idx_trab_estado'"
    ).fetchone()
    con.execute("DELETE FROM sqlite_master WHERE name='idx_trab_estado'")
    con.commit()
    con.close()

    con = sqlite3.connect(str(ruta))
    con.execute("DELETE FROM trabajos WHERE estado='relleno'")
    con.commit()
    con.execute("PRAGMA writable_schema=ON")
    con.execute("INSERT INTO sqlite_master (type,name,tbl_name,rootpage,sql) "
                "VALUES ('index','idx_trab_estado','trabajos',?,?)",
                (guardado[1], guardado[0]))
    con.commit()
    con.close()


def indice_descuadrado() -> list[str]:
    """Un indice roto NO es el historial en peligro, y no se trata igual.

    El chequeo daba un unico veredicto para todo: «no pasa, restaura una copia».
    Pero un indice es dato derivado —se reconstruye leyendo la tabla— y mandar a
    restaurar la copia de ayer por eso tira el trabajo del dia entero para
    arreglar algo que un REINDEX deja como nuevo sin perder una fila.
    """
    from nucleo import bd
    from nucleo.config import config

    fallos = []
    print()
    _base_vieja([("/v/Ran.mkv", r"Z:\P\Ran.mkv", "Ran", "aprobado", 6 * GB, 2 * GB)])
    j = bd.BaseJournal()
    # filas de sobra, para que al borrarlas el indice quede descontado
    for i in range(60):
        j.con.execute(
            "INSERT INTO trabajos (ruta_local, titulo, estado) VALUES (?,?,?)",
            (f"/v/relleno{i}.mkv", f"relleno {i}", "relleno"))
    j.con.commit()
    historia = j.con.execute(
        "SELECT count(*) FROM trabajos WHERE estado='aprobado'").fetchone()[0]
    j.con.close()

    ruta = config().datos / "journal.sqlite"
    _descuadrar_indice(ruta)

    motivo = bd.comprobar_integridad(ruta)
    esperado = "wrong # of entries in index" in motivo
    print(f"  [{'ok' if esperado else 'NO'}] se fabrica el fallo del dialogo: "
          f"«{motivo.splitlines()[-1][:46]}»")
    if not esperado:
        fallos.append(f"no se pudo reproducir el fallo de indice: {motivo[:60]}")
        return fallos

    clasifica = bd._solo_indices(motivo)
    print(f"  [{'ok' if clasifica else 'NO'}] se reconoce como avería de indice, "
          f"no de dato")
    if not clasifica:
        fallos.append("un fallo de indice se toma por dato en peligro")

    bd.indices_rehechos = ""
    try:
        nueva = bd.BaseJournal()
        abrio, detalle = True, ""
    except Exception as e:  # noqa: BLE001
        abrio, detalle = False, f"{type(e).__name__}: {e}"
    print(f"  [{'ok' if abrio else 'NO'}] el journal abre en vez de mandar a "
          f"restaurar {detalle[:40]}")
    if not abrio:
        fallos.append(f"un indice descuadrado sigue tumbando la apertura: {detalle}")
        return fallos

    quedan = nueva.con.execute(
        "SELECT count(*) FROM trabajos WHERE estado='aprobado'").fetchone()[0]
    intacta = quedan == historia
    print(f"  [{'ok' if intacta else 'NO'}] y el historico sigue entero "
          f"({quedan} de {historia} aprobadas)")
    if not intacta:
        fallos.append(f"reparar el indice perdio historial: {quedan} de {historia}")

    sano = bd.comprobar_integridad(ruta) == ""
    print(f"  [{'ok' if sano else 'NO'}] la base queda sana")
    if not sano:
        fallos.append("tras el REINDEX la base sigue sin pasar el chequeo")

    # y lo que NO debe pasar: que esto se trague un daño de verdad
    con = sqlite3.connect(str(ruta))
    con.close()
    duro = bd._solo_indices("*** in database main ***\n"
                            "Tree 5 page 9 cell 0: invalid page number 22")
    print(f"  [{'ok' if not duro else 'NO'}] un daño en el arbol NO se toma por "
          f"un indice")
    if duro:
        fallos.append("un daño de paginas se trataria como si fuera un indice")
    return fallos


if __name__ == "__main__":
    sys.exit(main())
