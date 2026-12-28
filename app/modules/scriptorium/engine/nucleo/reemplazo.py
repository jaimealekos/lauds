# -*- coding: utf-8 -*-
"""Sustitucion del original por el nuevo, con papelera y sin puntos de no retorno.

Orden deliberado de las operaciones:
  1. copiar el nuevo a la carpeta destino con nombre provisional
  2. comprobar que la copia llego entera
  3. mover el original a la papelera  (dentro del mismo volumen: es un renombrado
     instantaneo, no una copia de 4 GB)
  4. renombrar el provisional al nombre definitivo

Si algo se cae entre el 3 y el 4, el original esta en la papelera y el journal
sabe donde. Nunca hay un instante con dos versiones jugables ni con ninguna.
"""
from __future__ import annotations

import os
import shutil
import sys
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Callable

from .bd import BaseCatalogo, BaseJournal, ahora
from .config import config, mismo_volumen


def refrescar_plex(carpeta_local: str) -> bool:
    """Avisa a Plex, si el usuario lo tiene configurado. Nunca es fatal."""
    try:
        from .catalogo import refrescar_plex as _hacerlo
        return _hacerlo(carpeta_local)
    except Exception:  # noqa: BLE001
        return False


@dataclass
class ResultadoSustitucion:
    ok: bool
    destino: str = ""
    papelera: str = ""
    srt: str = ""
    mensaje: str = ""
    recuperable: bool = False
    """True si volver a darle al boton puede funcionar.

    Un corte de red a mitad de copia se reintenta y ya: el fichero codificado
    sigue ahi y sigue siendo valido. Perder el codificado, en cambio, obliga a
    rehacerlo, y una sustitucion a medias necesita que alguien mire. Sin esta
    distincion, un parpadeo del SMB mandaba la pelicula a `error` y costaba
    otros cuarenta minutos de CPU."""


def raiz_de(ruta: str) -> str | None:
    """Bajo que carpeta de las configuradas cae este fichero."""
    p = os.path.normcase(os.path.normpath(str(ruta)))
    mejor = None
    try:
        raices = [r["ruta"] for r in BaseCatalogo().raices()]
    except Exception:  # noqa: BLE001 - sin catalogo aun
        raices = []
    for r in raices:
        rn = os.path.normcase(os.path.normpath(r))
        if p.startswith(rn.rstrip("\\/") + os.sep) or p == rn:
            if mejor is None or len(rn) > len(mejor):
                mejor = rn
    if mejor is None:
        return None
    for r in raices:                       # devolver con las mayusculas buenas
        if os.path.normcase(os.path.normpath(r)) == mejor:
            return os.path.normpath(r)
    return mejor


def carpeta_papelera(origen_local: str) -> Path:
    """Donde esperan los originales retirados de este fichero.

    Va **dentro de la carpeta que el usuario eligio**, no en una ruta fija. Dos
    razones, y las dos son de seguridad:

    - Asi esta siempre en el MISMO VOLUMEN que el fichero, y retirar un original
      es un renombrado instantaneo. Entre volumenes seria copiar gigabytes sin
      cronometro ni progreso, y un corte a mitad deja un fichero huerfano que
      luego nadie purga.
    - Su nombre esta en `CARPETAS_IGNORADAS`, asi que el escaneo no la mira. Si
      no, la app se recatalogaria sus propios originales retirados y volveria a
      ofrecerlos como candidatos.
    """
    nombre = config().get("papelera", {}).get("nombre", "_papelera_kompressor")
    raiz = raiz_de(origen_local)
    if raiz:
        return Path(raiz) / nombre
    # fichero fuera de toda raiz conocida: al menos, su mismo volumen
    p = Path(os.path.normpath(origen_local))
    return Path(p.anchor) / nombre


def _part_provisional(origen: Path) -> Path:
    """Nombre provisional de la copia del codificado en la biblioteca."""
    return origen.parent / f"{origen.stem}.h265-nuevo.part"


def _ruta_papelera(origen_local: str) -> Path:
    """Conserva la ruta relativa dentro de la papelera, para poder deshacer."""
    papelera = carpeta_papelera(origen_local)
    origen = Path(os.path.normpath(origen_local))
    raiz = raiz_de(origen_local)
    try:
        relativa = origen.relative_to(Path(raiz)) if raiz else Path(origen.name)
    except ValueError:
        relativa = Path(origen.name)
    return papelera / relativa


def comprobar_papelera(origen_local: str) -> str:
    """Devuelve '' si se puede retirar sin sustos, o el motivo si no.

    Se llama ANTES de encolar y antes de sustituir, no en mitad de la primera
    copia de cuatro gigas.
    """
    destino = _ruta_papelera(origen_local)
    papelera = carpeta_papelera(origen_local)
    origen = Path(os.path.normpath(origen_local))

    # la papelera no puede estar dentro de si misma ni contener al origen al reves
    try:
        if os.path.normcase(str(origen)).startswith(
                os.path.normcase(str(papelera)) + os.sep):
            return "el fichero ya esta dentro de la papelera"
    except (OSError, ValueError):
        pass

    try:
        papelera.mkdir(parents=True, exist_ok=True)
    except OSError as e:
        return f"no se puede crear la papelera en {papelera}: {e}"
    if not os.access(papelera, os.W_OK):
        return f"no se puede escribir en la papelera {papelera}"

    if config().get("papelera", {}).get("exigir_mismo_volumen", True):
        if not mismo_volumen(origen.parent, papelera):
            return (f"la papelera ({papelera}) esta en otro volumen que la "
                    f"pelicula. Retirar el original dejaria de ser instantaneo "
                    f"y pasaria a ser copiar {origen.stat().st_size / 2**30:.1f} "
                    f"GB por la red.")
    _ = destino
    return ""


class CopiaAtascada(OSError):
    """La copia al NAS dejo de avanzar a un ritmo razonable."""


def _copiar_con_progreso(origen: Path, destino: Path,
                         progreso: Callable[[float], None] | None = None,
                         trozo: int = 8 * 1024 * 1024) -> None:
    """Copia por trozos, informando del avance y vigilando que avance.

    Copiar 4 GB por SMB tarda minutos: hacerlo de una tacada dejaria la ventana
    congelada sin decir por que.

    Y ademas se cronometra cada trozo. Si la red se degrada a la mitad, una copia
    de minutos se convierte en uno de esos cuelgues sin sintomas que es justo lo
    que no queremos: preferimos abandonar esta pelicula y seguir con la siguiente.

    (Un montaje SMB completamente muerto bloquea dentro de la llamada al sistema
    y de ahi no rescata nadie desde Python. Esto cubre lo que si se puede cubrir:
    el que va lentisimo pero responde.)
    """
    cfg = config().get("tiempos", {})
    limite = float(cfg.get("sin_avance", 300))
    total = origen.stat().st_size or 1
    hechos = 0
    with open(origen, "rb") as fe, open(destino, "wb") as fs:
        while True:
            marca = time.monotonic()
            datos = fe.read(trozo)
            if not datos:
                break
            fs.write(datos)
            tardo = time.monotonic() - marca
            if tardo > limite:
                raise CopiaAtascada(
                    f"la copia al NAS tardo {tardo:.0f} s en mover "
                    f"{len(datos) / 2**20:.0f} MB (limite {limite:.0f} s). "
                    f"Se abandona: revisa la red o la unidad Z:.")
            hechos += len(datos)
            if progreso:
                progreso(hechos / total)
        fs.flush()
        os.fsync(fs.fileno())


def sustituir(trabajo_id: int, titulo: str, origen_local: str, nuevo_local: str,
              srt_local: str | None = None,
              journal: BaseJournal | None = None,
              progreso: Callable[[float, str], None] | None = None
              ) -> ResultadoSustitucion:
    """Coloca el fichero nuevo en la biblioteca y retira el original."""
    journal = journal or BaseJournal()
    cfg = config()
    avisa = progreso or (lambda _f, _t: None)
    origen = Path(origen_local)
    nuevo = Path(nuevo_local)

    if not nuevo.exists():
        return ResultadoSustitucion(False, mensaje="el fichero codificado ya no esta")
    if not origen.exists():
        # Un corte entre el paso 3 (original a la papelera) y el 4 dejo el
        # original fuera y la sustitucion a medias. Si el journal lo sabe, se
        # completa o se devuelve el original en vez de dar la pelicula por
        # perdida.
        entrada = journal.con.execute(
            "SELECT * FROM papelera WHERE trabajo_id=? AND purgado_en IS NULL "
            "ORDER BY id DESC LIMIT 1", (trabajo_id,)).fetchone()
        if entrada is not None:
            origen = _sitio_de_vuelta(entrada)
            part = _part_provisional(origen)
            fila = journal.trabajo(trabajo_id)
            tam_nuevo = fila["tamano_nuevo"] if fila is not None else None
            if not origen.exists() and part.exists():
                try:
                    if (tam_nuevo is None
                            or part.stat().st_size == int(tam_nuevo)):
                        os.replace(part, origen)
                        return ResultadoSustitucion(
                            True, str(origen), str(entrada["destino_local"]),
                            mensaje="sustituido")
                except OSError as e:
                    print(f"Aviso: no pude completar la sustitución interrumpida "
                          f"del trabajo #{trabajo_id}: {e}", file=sys.stderr)
            if not origen.exists():
                try:
                    origen.parent.mkdir(parents=True, exist_ok=True)
                    os.replace(Path(entrada["destino_local"]), origen)
                except OSError as e:
                    return ResultadoSustitucion(
                        False, recuperable=True,
                        mensaje=f"el original no está en su sitio y no se pudo "
                                f"recuperarlo de la papelera: {e}")
                try:
                    with journal.con:
                        journal.con.execute(
                            "DELETE FROM papelera WHERE id=?", (entrada["id"],))
                except Exception as e:  # noqa: BLE001
                    print(f"Aviso: devolví el original del trabajo #{trabajo_id} "
                          f"a su sitio pero no pude borrar su fila de papelera: "
                          f"{e}", file=sys.stderr)
                    try:
                        with journal.con:
                            journal.con.execute(
                                "UPDATE papelera SET purgado_en=? WHERE id=?",
                                (ahora(), entrada["id"]))
                    except Exception as e2:  # noqa: BLE001
                        print(f"Aviso: tampoco pude marcar como purgada la fila "
                              f"{entrada['id']} de la papelera ({e2}); bórrala a "
                              f"mano en journal.sqlite.", file=sys.stderr)
        if not origen.exists():
            return ResultadoSustitucion(False, mensaje="el original ya no esta en su sitio")

    try:
        info_origen = origen.stat()
    except OSError:
        return ResultadoSustitucion(False, mensaje="el original ya no esta en su sitio")
    fila = journal.trabajo(trabajo_id)
    if fila is not None and "tamano_origen_codificado" in fila.keys():
        tam_guardado = fila["tamano_origen_codificado"]
        mtime_guardado = fila["mtime_origen_codificado"]
        if (tam_guardado is not None and mtime_guardado is not None
                and (info_origen.st_size != int(tam_guardado)
                     or info_origen.st_mtime != float(mtime_guardado))):
            # El codificado es de un original que ya no existe: se descarta para
            # que al reencolar se codifique de nuevo y no sustituya al actual.
            viejo = fila["fichero_nuevo"]
            if viejo:
                try:
                    Path(viejo).unlink(missing_ok=True)
                except OSError as e:
                    print(f"Aviso: no pude borrar el codificado obsoleto {viejo} "
                          f"({e}); bórralo a mano.", file=sys.stderr)
            journal.actualizar(trabajo_id, fichero_nuevo=None, tamano_nuevo=None)
            return ResultadoSustitucion(
                False, recuperable=False,
                mensaje="el original ha cambiado desde que se codificó; "
                        "vuelve a encolarlo")

    carpeta = origen.parent
    # El nuevo se queda con la ruta EXACTA del viejo, extension incluida, aunque
    # por dentro lleve otro contenedor. Se decide aqui y no por como se llame el
    # codificado, para que valga tambien para los que se codificaron antes de que
    # esto fuera asi.
    #
    # Inventar un nombre nuevo ('Peli.avi' -> 'Peli.mkv') era lo que hacia que
    # Plex lo tomara por otra pelicula y perdiera la caratula y el titulo puestos
    # a mano. De paso desaparece el riesgo de pisar un fichero ajeno: si no se
    # estrena ningun nombre, no hay ninguno que robar.
    definitivo = origen
    # extension .part a proposito: copiar 4 GB por SMB tarda minutos, y con una
    # extension de video Plex podria indexar el fichero a medias durante ese rato
    provisional = _part_provisional(origen)

    if provisional.exists():
        _borrar(provisional)      # resto de un intento anterior interrumpido

    # La papelera se comprueba ANTES de copiar gigabytes, no a mitad de camino.
    problema = comprobar_papelera(origen_local)
    if problema:
        return ResultadoSustitucion(False, recuperable=True, mensaje=problema)

    # 1. copiar a la carpeta destino con nombre provisional
    try:
        _copiar_con_progreso(nuevo, provisional,
                             lambda f: avisa(f * 0.9, "Copiando al NAS"))
    except CopiaAtascada as e:
        _borrar(provisional)
        return ResultadoSustitucion(False, mensaje=str(e), recuperable=True)
    except OSError as e:
        _borrar(provisional)
        return ResultadoSustitucion(False, mensaje=f"no se pudo copiar al NAS: {e}",
                                    recuperable=True)

    # 2. la copia tiene que haber llegado entera
    try:
        if provisional.stat().st_size != nuevo.stat().st_size:
            _borrar(provisional)
            return ResultadoSustitucion(
                False, mensaje="la copia al NAS quedo incompleta", recuperable=True)
    except OSError as e:
        _borrar(provisional)
        return ResultadoSustitucion(False, mensaje=f"no se pudo verificar la copia: {e}",
                                    recuperable=True)

    # 3. el original a la papelera (renombrado dentro del volumen, instantaneo)
    avisa(0.92, "Moviendo el original a la papelera")
    destino_papelera = _ruta_papelera(origen_local)
    tam_original = origen.stat().st_size
    try:
        destino_papelera.parent.mkdir(parents=True, exist_ok=True)
        if destino_papelera.exists():
            destino_papelera = destino_papelera.with_name(
                f"{destino_papelera.stem}.{trabajo_id}{destino_papelera.suffix}")
        os.replace(origen, destino_papelera)
    except OSError:
        try:
            shutil.move(str(origen), str(destino_papelera))
        except OSError as e:
            _borrar(provisional)
            return ResultadoSustitucion(
                False, mensaje=f"no se pudo mover el original a la papelera: {e}",
                recuperable=True)

    try:
        tam_nuevo = provisional.stat().st_size
    except OSError:
        tam_nuevo = None
    journal.anotar_papelera(
        trabajo_id, titulo, str(origen), str(destino_papelera),
        str(destino_papelera), tam_original, tamano_nuevo=tam_nuevo,
        origen_local=str(origen))

    # 4. y ahora si, el nombre definitivo
    try:
        os.replace(provisional, definitivo)
    except OSError as e:
        # La biblioteca se ha quedado sin la pelicula: el original esta en la
        # papelera y el nuevo no ha llegado a ponerse. Se deshace el paso 3 para
        # dejarlo todo como estaba, en vez de dejar un agujero y un mensaje.
        vuelto = _revertir_papelera(destino_papelera, origen, journal, trabajo_id)
        _borrar(provisional)
        if vuelto:
            return ResultadoSustitucion(
                False, recuperable=True,
                mensaje=f"no se pudo dejar el nuevo con su nombre ({e}). Se ha devuelto "
                        f"el original a su sitio: la biblioteca esta como estaba.")
        return ResultadoSustitucion(
            False, papelera=str(destino_papelera),
            mensaje=f"el original esta a salvo en la papelera, pero no se pudo dejar "
                    f"el nuevo con su nombre: {e}")

    # 5. el subtitulo, junto al video y con su mismo nombre.
    #    Si ya hay uno del usuario, NO se pisa: es la segunda cosa de esta app
    #    que podria borrar algo que no ha creado.
    srt_final = ""
    if srt_local and os.path.exists(srt_local):
        candidato = carpeta / f"{definitivo.stem}.srt"
        if candidato.exists():
            srt_final = str(candidato)     # el del usuario manda; el nuestro sobra
        else:
            try:
                shutil.copyfile(srt_local, candidato)
                srt_final = str(candidato)
            except OSError:
                srt_final = ""

    refrescar_plex(str(carpeta))
    return ResultadoSustitucion(True, str(definitivo), str(destino_papelera), srt_final,
                                "sustituido")


def _revertir_papelera(en_papelera: Path, destino: Path, journal: BaseJournal,
                       trabajo_id: int) -> bool:
    """Devuelve el original desde la papelera a su sitio y borra la anotacion.

    Se usa cuando la sustitucion se cae despues de mover el original: sin esto,
    la biblioteca se queda sin la pelicula y con un trabajo en un estado del que
    no se sale.
    """
    try:
        if destino.exists():
            return False
        os.replace(en_papelera, destino)
    except OSError:
        return False
    try:
        with journal.con:
            journal.con.execute(
                "DELETE FROM papelera WHERE trabajo_id=? AND destino_local=?",
                (trabajo_id, str(en_papelera)))
    except Exception as e:  # noqa: BLE001
        print(f"Aviso: devolví el original del trabajo #{trabajo_id} a su sitio "
              f"pero no pude borrar su fila de papelera: {e}", file=sys.stderr)
        try:
            with journal.con:
                journal.con.execute(
                    "UPDATE papelera SET purgado_en=? "
                    "WHERE trabajo_id=? AND destino_local=?",
                    (ahora(), trabajo_id, str(en_papelera)))
        except Exception as e2:  # noqa: BLE001
            print(f"Aviso: tampoco pude marcar como purgada esa fila ({e2}); "
                  f"bórrala a mano en journal.sqlite (tabla papelera, "
                  f"trabajo {trabajo_id}).", file=sys.stderr)
    return True


def _sitio_de_vuelta(entrada_papelera) -> Path:
    """A que ruta volveria este original si se deshiciera la sustitucion."""
    vuelta = (entrada_papelera["origen_local"]
              if "origen_local" in entrada_papelera.keys()
              and entrada_papelera["origen_local"]
              else entrada_papelera["origen_remoto"])
    return Path(os.path.normpath(vuelta))


def estorba_al_deshacer(entrada_papelera) -> Path | None:
    """Que fichero ocupa el sitio al que volveria este original, si hay alguno.

    Desde que el codificado se queda con la ruta EXACTA del original, ese sitio
    esta siempre ocupado por el H.265 que hizo la app. Antes no, porque el nuevo
    se llamaba distinto, y por eso deshacer no tenia que preguntar nada.

    El que llama lo usa para avisar ANTES: devolver el original significa borrar
    las horas de CPU que costo el otro, y eso no se hace sin decirlo.
    """
    destino = _sitio_de_vuelta(entrada_papelera)
    return destino if destino.exists() else None


def deshacer(entrada_papelera, retirar_codificado: bool = False) -> tuple[bool, str]:
    """Devuelve un original desde la papelera a su sitio.

    Con `retirar_codificado`, borra antes lo que ocupe ese sitio. Sin el se
    niega: `os.replace` pisaria el H.265 en silencio, y son horas de CPU.
    """
    origen = Path(entrada_papelera["destino_local"])
    destino = _sitio_de_vuelta(entrada_papelera)
    if not origen.exists():
        return False, "el fichero ya no esta en la papelera"
    if destino.exists():
        if not retirar_codificado:
            return False, (
                f"en su sitio esta ahora «{destino.name}», el H.265 que hizo la "
                f"app. Devolver el original significa borrarlo, y son las horas "
                f"de CPU que costo.")
        try:
            os.remove(destino)
        except OSError as e:
            return False, f"no se pudo quitar {destino.name} de en medio: {e}"
    try:
        destino.parent.mkdir(parents=True, exist_ok=True)
        os.replace(origen, destino)
    except OSError as e:
        return False, str(e)
    refrescar_plex(str(destino.parent))
    return True, f"restaurado en {destino}"


def recuperar_sustituciones(journal: BaseJournal | None = None) -> None:
    """Rehace al arrancar las sustituciones que un corte dejo a medias.

    Mira los trabajos en `revision` o `sustituyendo` con una fila viva de
    papelera: si el original no esta en su sitio y el `.part` del nuevo llego
    entero, completa el paso 4 y da el trabajo por aprobado; si no, devuelve el
    original desde la papelera y lo deja en revision. Los `.part` de trabajos
    que ya no esperan sustitucion se borran.
    """
    journal = journal or BaseJournal()
    try:
        filas = journal.con.execute(
            "SELECT * FROM trabajos WHERE estado IN ('revision','sustituyendo')"
        ).fetchall()
    except Exception as e:  # noqa: BLE001 - el arranque no muere por esto
        print(f"Aviso: no pude revisar sustituciones interrumpidas: {e}",
              file=sys.stderr)
        return
    activos = {int(t["id"]) for t in filas}
    for t in filas:
        tid = int(t["id"])
        estado = t["estado"]
        origen = Path(os.path.normpath(t["ruta_local"]))
        try:
            entrada = journal.con.execute(
                "SELECT * FROM papelera WHERE trabajo_id=? AND purgado_en IS NULL "
                "ORDER BY id DESC LIMIT 1", (tid,)).fetchone()
            if entrada is not None:
                origen = _sitio_de_vuelta(entrada)
                if not origen.exists():
                    part = _part_provisional(origen)
                    tam_nuevo = t["tamano_nuevo"]
                    if part.exists() and (
                            tam_nuevo is None
                            or part.stat().st_size == int(tam_nuevo)):
                        os.replace(part, origen)
                        journal.actualizar(
                            tid, estado="aprobado",
                            mensaje="sustitución completada al arrancar")
                        journal.registrar(
                            tid, "sustitucion",
                            "Recuperada la sustitución interrumpida; original "
                            f"en la papelera: {entrada['destino_local']}")
                        continue
                    os.replace(Path(entrada["destino_local"]), origen)
                    with journal.con:
                        journal.con.execute(
                            "DELETE FROM papelera WHERE id=?", (entrada["id"],))
                elif estado == "sustituyendo":
                    # El paso 4 ya estaba hecho: el original esta en la
                    # papelera y el nuevo ocupa su ruta.
                    journal.actualizar(
                        tid, estado="aprobado",
                        mensaje="sustitución completada al arrancar")
                    continue
            if estado == "sustituyendo":
                journal.actualizar(tid, estado="revision", mensaje=None)
        except Exception as e:  # noqa: BLE001 - un trabajo roto no para el resto
            print(f"Aviso: no pude recuperar la sustitución del trabajo #{tid}: "
                  f"{e}", file=sys.stderr)
            if estado == "sustituyendo":
                try:
                    journal.actualizar(tid, estado="revision", mensaje=None)
                except Exception as e2:  # noqa: BLE001
                    print(f"Aviso: tampoco pude devolver el trabajo #{tid} a "
                          f"revision: {e2}", file=sys.stderr)

    try:
        todos = journal.con.execute(
            "SELECT id, ruta_local FROM trabajos").fetchall()
    except Exception as e:  # noqa: BLE001
        print(f"Aviso: no pude limpiar copias provisionales huérfanas: {e}",
              file=sys.stderr)
        return
    for t in todos:
        if int(t["id"]) in activos:
            continue
        part = _part_provisional(Path(os.path.normpath(t["ruta_local"])))
        if part.exists():
            _borrar(part)


def purgar(entradas, journal: BaseJournal | None = None) -> tuple[int, int, list[str]]:
    """Borra de verdad. Devuelve (borrados, bytes, errores).

    Cada ruta se comprueba contra la papelera que le corresponde antes de
    tocarla. Hoy solo llegan aqui rutas que escribio la propia app, pero esta es
    la unica funcion del programa que borra sin red y no puede depender de que
    quien la llame se haya portado bien.
    """
    journal = journal or BaseJournal()
    hechos, bytes_ = [], 0
    errores: list[str] = []
    papeleras = set()
    for e in entradas:
        ruta = Path(e["destino_local"]).resolve()
        papelera = carpeta_papelera(
            e["origen_local"] if "origen_local" in e.keys() and e["origen_local"]
            else e["destino_local"]).resolve()
        try:
            dentro = str(ruta).lower().startswith(str(papelera).lower() + os.sep)
        except (OSError, ValueError):
            dentro = False
        if not dentro:
            errores.append(f"{ruta.name}: no esta dentro de la papelera, no lo borro")
            continue
        papeleras.add(papelera)
        try:
            if ruta.exists():
                bytes_ += ruta.stat().st_size
                ruta.unlink()
            hechos.append(e["id"])
        except OSError as err:
            errores.append(f"{ruta.name}: {err}")
    journal.marcar_purgado(hechos)
    for p in papeleras:
        _limpiar_vacias(p)
    return len(hechos), bytes_, errores


def _borrar(ruta: Path) -> None:
    try:
        if ruta.exists():
            ruta.unlink()
    except OSError as e:
        print(f"Aviso: no pude borrar {ruta}: {e}. Bórralo a mano.", file=sys.stderr)


def _limpiar_vacias(raiz: Path) -> None:
    if not raiz.exists():
        return
    for carpeta, subs, ficheros in os.walk(str(raiz), topdown=False):
        if not subs and not ficheros and Path(carpeta) != raiz:
            try:
                os.rmdir(carpeta)
            except OSError:
                pass
