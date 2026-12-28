// Seguimiento de una escritura de Edición: lanzarla, sondear la operación del
// servidor mientras Plex se pone al día, enseñar el aviso con su paso, reindexar
// y ofrecer el deshacer (botón del aviso y Ctrl+Z, una sola vez).
//
// No toca `document` al importarse: las vistas se enteran por eventos
// (`lauds:edicion-op` al empezar y al terminar, `lauds:enrutar` para repintar).

import { edicionApi } from './edicion-api.js';
import { api } from './api.js';
import { avisoOperacion, confirmModal, toast } from './ui.js';
import { apuntar, quitar } from './deshacer.js';
import { applyView, artistLabel, decadaDe, fijarPistasVisibles, indiceDelServidor, republicarIndice, setIndex, state } from './store.js';
import { remapearClaves } from './edicion-remapeo.js';
import { norm } from './fmt.js';
import { texto } from './idiomas.js';
import { traducirError } from './errores-servidor.js';
import { enMismaRama } from './edicion-utiles.js';
import { ignoraMayusculas, partes, unir } from './rutas.js';

export const INTERVALO_SONDEO = 1000;      // ms entre consultas de la operación
export const MS_HECHO = 8000, MS_FALLO_PLEX = 10000, MS_ERROR = 8000;
const MS_CREADA = 3200;                    // la carpeta creada no espera a Plex
const FALLOS_SONDEO_SEGUIDOS = 3;          // consultas fallidas antes de avisar de que no se sabe cómo va
const INTERVALO_APARTADA = 5000;           // ms entre consultas mientras espera a Plex o a la red
const ESTADO_SIN_RESPUESTA = 0;            // ApiError de un corte de red o de un plazo agotado
const ESTADO_CONFLICTO = 409;
const ESTADO_NO_ENCONTRADO = 404;
// La operación apartada que nombra un 409 de edi-cola, en castellano o traducido.
const OPERACION_QUE_ESTORBA = /^(?:La operación|Operation) (\S+) /;

// Estados en los que los ficheros todavía no están escritos.
const ESTADOS_DE_DISCO = new Set(['en-cola', 'disco']);

const PASOS = {
  disco: 'edicion.op.pasoDisco',
  'en-cola': 'edicion.op.pasoCola',
  asentando: 'edicion.op.pasoAsentando',
  escaneando: 'edicion.op.pasoEscaneo',
  reasignando: 'edicion.op.pasoReasignar',
};

/* La clave de texto del paso que describe un estado de la operación; null si
 * el estado ya es final (listo, fallo) o no se conoce. */
export function pasoDe(estado) {
  return PASOS[estado] || null;
}

// ------------------------------------------------------- rutas de una operación

/* El árbol de componentes de un mapa. Se construye UNA vez por mapa y por
 * repintado: buscar un prefijo es recorrer la ruta, no todo el mapa. */
function trieDelMapa(mapa) {
  const entradas = Object.entries(mapa || {});
  const ignora = entradas.length > 0 && ignoraMayusculas(entradas[0][0]);
  const raiz = { hijos: new Map(), valor: null };
  for (const [de, a] of entradas) {
    let nodo = raiz;
    for (const pieza of partes(de)) {
      const clave = ignora ? pieza.toLowerCase() : pieza;
      let hijo = nodo.hijos.get(clave);
      if (!hijo) { hijo = { hijos: new Map(), valor: null }; nodo.hijos.set(clave, hijo); }
      nodo = hijo;
    }
    nodo.valor = a;
  }
  return { raiz, ignora };
}

/* La entrada del mapa que afecta a esas piezas de ruta (gana el prefijo más
 * largo) y cuántas piezas cubre; null si ninguna. */
function entradaDeLaRuta(piezas, { raiz, ignora }) {
  let nodo = raiz;
  let mejor = null;
  for (let i = 0; i < piezas.length; i++) {
    nodo = nodo.hijos.get(ignora ? piezas[i].toLowerCase() : piezas[i]);
    if (!nodo) break;
    if (nodo.valor !== null) mejor = { nodo, corte: i + 1 };
  }
  return mejor;
}

/* La ruta (ya troceada en `piezasDeLaRuta`) con el mapa aplicado. Resuelve cadenas
 * dentro de un mismo mapa (A→B y B→C), pero cada entrada se usa una sola vez:
 * A→A/sub o A/A→A no se reaplican sobre su propio resultado. */
function aplicarTrie(ruta, piezasDeLaRuta, indice) {
  let actual = ruta;
  let piezas = piezasDeLaRuta;
  let usados = null;
  for (;;) {
    const hallada = entradaDeLaRuta(piezas, indice);
    if (!hallada || (usados && usados.has(hallada.nodo))) return actual;
    (usados ||= new Set()).add(hallada.nodo);
    actual = hallada.nodo.valor;
    for (let i = hallada.corte; i < piezas.length; i++) actual = unir(actual, piezas[i]);
    piezas = partes(actual);
  }
}

/* Aplica uno o varios mapas (en orden) a las pistas y devuelve un array NUEVO:
 * la caché del árbol del Explorador mira la referencia de `state.tracks`. No
 * muta la entrada; las pistas que cambian salen copiadas y las demás se
 * reutilizan. Los mapas se indexan una sola vez y cada ruta se trocea solo si
 * cambia, así que ni 200 entradas ni una pila larga cuestan por pista. */
export function aplicarRutas(pistas, mapas) {
  const indices = (Array.isArray(mapas) ? mapas : [mapas]).filter(Boolean).map(trieDelMapa);
  const entrada = pistas || [];
  const salida = new Array(entrada.length);
  for (let i = 0; i < entrada.length; i++) {
    const pista = entrada[i];
    let ruta = pista.f;
    if (ruta) {
      let piezas = null;
      for (const indice of indices) {
        piezas ||= partes(ruta);
        const nueva = aplicarTrie(ruta, piezas, indice);
        if (nueva !== ruta) { ruta = nueva; piezas = null; }
      }
    }
    salida[i] = ruta === pista.f ? pista : { ...pista, f: ruta };
  }
  return salida;
}

// ---------------------------------------------------------- la pila de mapas

/* Lo visible es SIEMPRE el último índice del servidor (lo guarda store.js) con
 * la pila aplicada en orden; `setIndex` rehace los derivados. Revertir es quitar
 * una entrada y recalcular, nunca aplicar una inversa: una inversa ignora lo que
 * hayan hecho las operaciones posteriores. `salioEn` es cuándo se vio la
 * operación fuera del disco: el servidor apunta la ruta antes de tocarlo, así
 * que un índice pedido después ya la trae y la entrada sobra. Si no se retirara,
 * una carpeta que ocupe luego la ruta vieja se pintaría en la nueva. */
let pilaMapas = [];                 // [{ mapa, salioEn }]
let seccionDeLaPila = null;

function retirarAsentados(pedidoEn) {
  if (!pedidoEn) return;
  let i = 0;
  while (i < pilaMapas.length && pilaMapas[i].salioEn && pilaMapas[i].salioEn < pedidoEn) i++;
  if (i) pilaMapas = pilaMapas.slice(i);
}

/* Cambiar de sección tira la pila: sus rutas son de otra biblioteca. */
function pistasConLaPila(payload, esNuevo) {
  if (esNuevo) {
    const seccion = payload.section ? String(payload.section.id) : null;
    if (seccion && seccionDeLaPila && seccion !== seccionDeLaPila) pilaMapas = [];
    if (seccion) seccionDeLaPila = seccion;
    retirarAsentados(payload._pedidoEn);
  }
  return aplicarRutas(payload.tracks, pilaMapas.map((entrada) => entrada.mapa));
}

fijarPistasVisibles(pistasConLaPila);

/* Vacía la pila; es para empezar de cero en las pruebas. */
export function olvidarRutas() {
  pilaMapas = [];
  seccionDeLaPila = null;
}

function apilarMapa(mapa) {
  const entrada = { mapa, salioEn: null };
  pilaMapas = [...pilaMapas, entrada];
  republicarIndice();
  return entrada;
}

function cambiarMapa(entrada, mapa) {
  entrada.mapa = mapa;
  republicarIndice();
}

function sacarDeLaPila(entrada) {
  pilaMapas = pilaMapas.filter((otra) => otra !== entrada);
}

function quitarMapa(entrada) {
  sacarDeLaPila(entrada);
  republicarIndice();
}

/* Solo para saber a dónde mirar al revertir, nunca para calcular lo visible: de
 * dónde está ahora cada carpeta de la entrada a dónde quedará sin ella, contando
 * con las operaciones posteriores (A→X/A y X→Y: de /m/Y/A a /m/A). */
function mapaDeVuelta(entrada) {
  const tras = rutaTrasPosteriores(entrada);
  const vuelta = {};
  for (const [de, a] of Object.entries(entrada.mapa)) vuelta[tras(a)] = tras(de);
  return vuelta;
}

/* La ruta tras las operaciones apiladas después de esa entrada. Una entrada fuera
 * de la pila (operación de otra carga de la página) no tiene ninguna. */
function rutaTrasPosteriores(entrada) {
  const indice = pilaMapas.indexOf(entrada);
  const posteriores = indice < 0 ? [] : pilaMapas.slice(indice + 1).map((otra) => otra.mapa);
  return (ruta) => aplicarRutas([{ f: ruta }], posteriores)[0].f;
}

/* ¿El índice trae el cambio de esa entrada? Si no hay pistas ni en el origen ni en
 * el destino no hay nada que contradiga al servidor, y cuenta como que sí. */
function llegoAlIndice(indice, entrada) {
  const tras = rutaTrasPosteriores(entrada);
  const pistas = (indice.tracks || []).filter((t) => t.f);
  const hayEn = (rutas) => pistas.some((t) => rutas.some((ruta) => enMismaRama(t.f, ruta)));
  const destinos = Object.values(entrada.mapa);
  return hayEn([...destinos, ...destinos.map(tras)]) || !hayEn(Object.keys(entrada.mapa));
}

// ------------------------------------------------- cambios en el índice

// Rehace los campos derivados de búsqueda y orden de una pista.
function derivarPista(t) {
  t._q = norm(`${t.t}\n${artistLabel(t)}\n${t.b}\n${t.f}\n${t._g.join('\n')}`);
  t._st = norm(t.t);
  t._sa = norm(artistLabel(t));
  t._sb = norm(t.b);
}

// Rehace los campos derivados de búsqueda y orden de un disco.
function derivarDisco(a) {
  a._dec = decadaDe(a.y);
  a._st = a._sb = norm(a.t);
  a._sa = norm(artistLabel(a));
  a._q = norm(`${a.t}\n${artistLabel(a)}\n${a.f}\n${a._g.join('\n')}`);
}

/* Aplica a una pista los campos de disco del cuerpo (título, artista, año,
 * género). `ak` es la clave del artista que ya está indexado con ese nombre,
 * o undefined si no hay ninguno. */
function aplicarDiscoAPista(t, disco, ak) {
  if (disco.titulo !== undefined) t.b = disco.titulo;
  if (disco.artista !== undefined) { t.a = disco.artista; if (ak !== undefined) t.ak = ak; }
  if (disco.anio !== undefined) { t.y = disco.anio; t._dec = decadaDe(t.y); }
  if (disco.genero !== undefined) t._g = disco.genero ? [disco.genero] : [];
}

// Aplica a una pista sus propios campos (título, número, disco, artista de la pista).
function aplicarPropiosAPista(t, propios) {
  if (propios.titulo !== undefined) t.t = propios.titulo;
  if (propios.numero !== undefined) t.n = propios.numero;
  if (propios.disco !== undefined) {
    if (propios.disco > 1) t.dn = propios.disco; else delete t.dn;
  }
  if (propios.artista !== undefined) {
    if (propios.artista) t.oa = propios.artista; else delete t.oa;
  }
}

/* Sin DOM ni eventos, sobre el índice en memoria (`state` o algo con sus
 * mismas colecciones `tracks`, `albums` y `byKey`): aplica al disco `bk` el
 * cuerpo de un PUT de edición, para que se vea sin esperar a Plex. Devuelve
 * true si tocó algo. Si el artista nuevo ya está indexado, el disco toma su
 * `ak`; si no, conserva el que tenía y la vista de artistas (que agrupa por
 * `ak`) no cambia hasta el reindexado final. */
export function aplicarCambiosAlIndice(indice, bk, cuerpo) {
  const disco = cuerpo.disco || {};
  const propios = cuerpo.pistas || [];
  const album = indice.albums.find((a) => String(a.k) === String(bk));
  const delDisco = indice.tracks.filter((t) => String(t.bk) === String(bk));
  if (!album && delDisco.length === 0) return false;

  const otra = disco.artista === undefined ? undefined
    : indice.tracks.find((t) => String(t.bk) !== String(bk) && t.a === disco.artista);
  const ak = otra ? otra.ak : undefined;
  for (const t of delDisco) aplicarDiscoAPista(t, disco, ak);
  for (const cambio of propios) {
    const t = indice.byKey.get(Number(cambio.clave));
    if (t) aplicarPropiosAPista(t, cambio);
  }
  for (const t of delDisco) derivarPista(t);
  for (const cambio of propios) {
    const t = indice.byKey.get(Number(cambio.clave));
    if (t && String(t.bk) !== String(bk)) derivarPista(t);
  }
  if (album) {
    if (disco.titulo !== undefined) { album.t = disco.titulo; album.b = disco.titulo; }
    if (disco.artista !== undefined) { album.a = disco.artista; if (ak !== undefined) album.ak = ak; }
    if (disco.anio !== undefined) album.y = disco.anio;
    if (disco.genero !== undefined) album._g = disco.genero ? [disco.genero] : [];
    derivarDisco(album);
  }
  return true;
}

/* El artista derivado deja de contar el disco quitado; si se queda sin discos,
 * sale del índice (su `_na`, número de discos, es lo que calcula buildArtists
 * de store.js). */
function quitarDeArtistas(indice, delDisco) {
  if (!indice.artists) return;
  const porArtista = new Map();
  for (const t of delDisco) {
    if (!t.ak) continue;
    const cuenta = porArtista.get(t.ak) || { pistas: 0, duracion: 0 };
    cuenta.pistas++;
    cuenta.duracion += t.d || 0;
    porArtista.set(t.ak, cuenta);
  }
  for (const [ak, cuenta] of porArtista) {
    const artista = indice.artists.find((a) => String(a.k) === String(ak));
    if (!artista) continue;
    artista._nt = Math.max(0, (artista._nt || 0) - cuenta.pistas);
    artista.d = Math.max(0, (artista.d || 0) - cuenta.duracion);
    // `ad` es el máximo de las pistas del artista (buildArtists de store.js):
    // se recalcula sobre lo que queda, no se resta.
    artista.ad = indice.tracks.reduce(
      (max, t) => (String(t.ak) === String(ak) ? Math.max(max, t.ad || 0) : max), 0);
    artista._na = Math.max(0, (artista._na || 0) - 1);
    if (artista._na > 0) continue;
    indice.artists = indice.artists.filter((a) => a !== artista);
    if (indice.artistByKey) indice.artistByKey.delete(artista.k);
  }
}

/* Sin DOM ni eventos, sobre el índice en memoria (`state` o algo con sus
 * mismas colecciones): quita el disco `bk` y todas sus pistas, para que
 * desaparezca en cuanto el servidor acepta el borrado, sin esperar al
 * reindexado de Plex. Muta el índice que recibe (como aplicarCambiosAlIndice):
 * `tracks`, `albums`, `byKey` y, si los hay, `albumByKey` y los `artists`
 * derivados. Devuelve true si quitó algo. Acepta la clave como número o texto. */
export function quitarDiscoDelIndice(indice, bk) {
  const clave = String(bk);
  const album = indice.albums ? indice.albums.find((a) => String(a.k) === clave) : undefined;
  const delDisco = indice.tracks ? indice.tracks.filter((t) => String(t.bk) === clave) : [];
  if (!album && delDisco.length === 0) return false;

  if (indice.tracks) indice.tracks = indice.tracks.filter((t) => String(t.bk) !== clave);
  if (indice.byKey) for (const t of delDisco) indice.byKey.delete(t.k);
  if (indice.albums) indice.albums = indice.albums.filter((a) => String(a.k) !== clave);
  if (indice.albumByKey) {
    if (album) indice.albumByKey.delete(album.k);
    else { indice.albumByKey.delete(bk); indice.albumByKey.delete(Number(bk)); }
  }
  quitarDeArtistas(indice, delDisco);
  return true;
}

/* Rehace los totales de un disco a partir de las pistas que le quedan (las
 * mismas cuentas que buildAlbums de store.js, sobre lo que hay). */
function recalcularAlbum(album, suyas) {
  album._nt = suyas.length;
  album.d = suyas.reduce((suma, t) => suma + (t.d || 0), 0);
  album.z = suyas.reduce((suma, t) => suma + (t.z || 0), 0);
  album.ad = suyas.reduce((max, t) => Math.max(max, t.ad || 0), 0);
  album.lv = suyas.reduce((max, t) => Math.max(max, t.lv || 0), 0);
  album.vc = suyas.reduce((suma, t) => suma + (t.vc || 0), 0);
  if (!album.y) {
    const conAnio = suyas.find((t) => t.y);
    if (conAnio) album.y = conAnio.y;
  }
  if (!album.th) {
    const conTh = suyas.find((t) => t.th);
    if (conTh) album.th = conTh.th;
  }
}

/* El artista derivado pierde las pistas quitadas; cada disco que se queda sin
 * ninguna pista cuenta uno menos en `_na`. Si se queda sin discos, sale. */
function quitarPistasDeArtistas(indice, quitadas, vaciados) {
  if (!indice.artists) return;
  const porArtista = new Map();
  const cuenta = (ak) => {
    if (!porArtista.has(ak)) porArtista.set(ak, { pistas: 0, duracion: 0, discos: 0 });
    return porArtista.get(ak);
  };
  for (const t of quitadas) {
    if (!t.ak) continue;
    const c = cuenta(t.ak);
    c.pistas++;
    c.duracion += t.d || 0;
  }
  for (const v of vaciados) if (v.ak) cuenta(v.ak).discos++;
  for (const [ak, c] of porArtista) {
    const artista = indice.artists.find((a) => String(a.k) === String(ak));
    if (!artista) continue;
    artista._nt = Math.max(0, (artista._nt || 0) - c.pistas);
    artista.d = Math.max(0, (artista.d || 0) - c.duracion);
    // `ad` es el máximo de las pistas del artista (buildArtists de store.js):
    // se recalcula sobre lo que queda, no se resta.
    artista.ad = indice.tracks.reduce(
      (max, t) => (String(t.ak) === String(ak) ? Math.max(max, t.ad || 0) : max), 0);
    artista._na = Math.max(0, (artista._na || 0) - c.discos);
    if (artista._na > 0) continue;
    indice.artists = indice.artists.filter((a) => a !== artista);
    if (indice.artistByKey) indice.artistByKey.delete(artista.k);
  }
}

/* Sin DOM ni eventos, sobre el índice en memoria (`state` o algo con sus
 * mismas colecciones): quita esas pistas y deja al día los discos y artistas
 * que las contenían, para que desaparezcan en cuanto el servidor acepta el
 * borrado, sin esperar al reindexado de Plex. Muta el índice que recibe (como
 * quitarDiscoDelIndice): `tracks`, `byKey`, `albums`, `albumByKey` y, si los
 * hay, los `artists` derivados. Devuelve true si quitó algo. Acepta las claves
 * como número o texto. */
export function quitarPistasDelIndice(indice, claves) {
  const pedidas = new Set([...claves].map((k) => String(k)));
  const quitadas = indice.tracks ? indice.tracks.filter((t) => pedidas.has(String(t.k))) : [];
  if (quitadas.length === 0) return false;

  indice.tracks = indice.tracks.filter((t) => !pedidas.has(String(t.k)));
  if (indice.byKey) for (const t of quitadas) indice.byKey.delete(t.k);

  const vaciados = [];
  if (indice.albums) {
    for (const bk of new Set(quitadas.map((t) => String(t.bk)))) {
      const suyas = indice.tracks.filter((t) => String(t.bk) === bk);
      const album = indice.albums.find((a) => String(a.k) === bk);
      if (suyas.length) {
        if (album) recalcularAlbum(album, suyas);
        continue;
      }
      if (album) vaciados.push({ bk: album.k, ak: album.ak });
      indice.albums = indice.albums.filter((a) => String(a.k) !== bk);
      if (indice.albumByKey) {
        if (album) indice.albumByKey.delete(album.k);
        else { indice.albumByKey.delete(bk); indice.albumByKey.delete(Number(bk)); }
      }
    }
  }
  quitarPistasDeArtistas(indice, quitadas, vaciados);
  return true;
}

// Lo aplica al índice real, rehace la vista filtrada y repinta.
function aplicarYRepintar({ bk, cuerpo }, deps) {
  try {
    if (deps.aplicarCambios(bk, cuerpo)) deps.emitir('lauds:enrutar');
  } catch (error) {
    // Basta avisar por consola: es solo una vista previa y el reindexado final
    // de la operación deja el índice como diga Plex.
    console.error('edicion-operaciones: no se pudieron aplicar los cambios al índice', error);
  }
}

/* Un borrado no tiene contenido que aplicar: basta con que el disco
 * desaparezca del índice real. Devuelve si quitó algo; el repintado lo emite
 * `ejecutar` DESPUÉS de `alResponder` (que navega), para no enseñar un instante
 * la página de un álbum que ya no está. */
function quitarDiscoDelIndiceReal(bk, deps) {
  try {
    return deps.aplicarBorrado(bk);
  } catch (error) {
    console.error('edicion-operaciones: no se pudo quitar el disco del índice', error);
    return false;
  }
}

/* Como el anterior, pero con pistas sueltas: quita del índice real las que el
 * servidor acaba de borrar. */
function quitarPistasDelIndiceReal(claves, deps) {
  try {
    return deps.aplicarBorradoPistas(claves);
  } catch (error) {
    console.error('edicion-operaciones: no se pudieron quitar las pistas del índice', error);
    return false;
  }
}

// --------------------------------------------------------------- objetivos

const objetivosOcupados = new Map();       // 'tipo:clave' → operaciones en marcha sobre ella

// Discos con un borrado en marcha (tarea 70): mientras están aquí no se pueden
// abrir ni reproducir. La clave va como texto, como la del índice; se guarda su
// título (para el aviso) y su carpeta (para bloquear el Explorador).
const discosBorrandose = new Map();        // clave → { titulo, carpeta }

export function estaBorrandoDisco(bk) {
  return discosBorrandose.has(String(bk));
}

export function estaBorrandoPista(t) {
  return !!t && discosBorrandose.has(String(t.bk));
}

/* ¿Esa carpeta (absoluta) cuelga de un disco que se está borrando? Bloquea
 * abrir su carpeta en el Explorador mientras el borrado está en marcha. */
export function carpetaEnBorrado(abs) {
  if (!abs) return false;
  for (const { carpeta } of discosBorrandose.values()) {
    if (carpeta && enMismaRama(abs, carpeta)) return true;
  }
  return false;
}

const idObjetivo = ({ tipo, clave }) => `${tipo}:${clave}`;

export function ocupado(tipo, clave) {
  return (objetivosOcupados.get(idObjetivo({ tipo, clave })) || 0) > 0;
}

function marcar(objetivo, sumando) {
  if (!objetivo) return;
  const id = idObjetivo(objetivo);
  const cuenta = (objetivosOcupados.get(id) || 0) + (sumando ? 1 : -1);
  if (cuenta > 0) objetivosOcupados.set(id, cuenta); else objetivosOcupados.delete(id);
}

/* ¿Esa carpeta (absoluta) está en la misma rama que una operación activa? Es
 * lo que impide pintar una tarjeta de carpeta vacía mientras se renombra o se
 * mueve: la rama ocupada incluye el origen y el destino del mapa. */
export function carpetaEnOperacion(abs) {
  if (!abs) return false;
  for (const id of objetivosOcupados.keys()) {
    if (!id.startsWith('carpeta:')) continue;
    const clave = id.slice('carpeta:'.length);
    if (enMismaRama(abs, clave) || enMismaRama(clave, abs)) return true;
  }
  return false;
}

// Marca (o desmarca) las dos puntas de un mapa de rutas como rama ocupada.
function marcarRamas(mapa, marcas) {
  if (!mapa) return;
  for (const ruta of new Set([...Object.keys(mapa), ...Object.values(mapa)])) {
    if (!ruta) continue;
    const objetivo = { tipo: 'carpeta', clave: ruta };
    marcar(objetivo, true);
    marcas.push(objetivo);
  }
}

// -------------------------------------------------------------- dependencias

function emitirEvento(nombre, detalle) {
  document.dispatchEvent(new CustomEvent(nombre, { detail: detalle }));
}

/* Las pistas borradas salen también de la cola y de las playlists en memoria:
 * de eso se encarga main.js al oír este evento. */
function avisarPistasBorradas(claves) {
  if (claves.length) emitirEvento('lauds:pistas-borradas', { claves });
}

const esperarMs = (ms) => new Promise((resolver) => setTimeout(resolver, ms));

/* Un cambio al vuelo de editar o borrar vale también para el índice guardado
 * del servidor: si no, volvería a verse al recalcular la pila antes de que
 * llegue el índice nuevo. Los discos y artistas salen de las pistas al publicar. */
function tambienEnLaBase(cambio) {
  const base = indiceDelServidor();
  if (!base || !base.tracks) return;
  const indice = { tracks: base.tracks, albums: [], byKey: new Map(base.tracks.map((t) => [t.k, t])) };
  cambio(indice);
  base.tracks = indice.tracks;
}

/* Lo que toca el mundo (red, DOM, reloj, store): las pruebas lo sustituyen
 * pasando `deps` como segundo parámetro. */
const DEPS_REALES = {
  edicionApi,
  api,
  setIndex,
  avisoOperacion,
  confirmar: confirmModal,
  toast,
  apuntar,
  quitar,
  esperar: esperarMs,
  emitir: emitirEvento,
  aplicarCambios: (bk, cuerpo) => {
    const tocado = aplicarCambiosAlIndice(state, bk, cuerpo);
    tambienEnLaBase((base) => aplicarCambiosAlIndice(base, bk, cuerpo));
    if (tocado) applyView();
    return tocado;
  },
  aplicarBorrado: (bk) => {
    const claves = (state.tracks || []).filter((t) => String(t.bk) === String(bk)).map((t) => t.k);
    const tocado = quitarDiscoDelIndice(state, bk);
    tambienEnLaBase((base) => quitarDiscoDelIndice(base, bk));
    if (tocado) applyView();
    avisarPistasBorradas(claves);
    return tocado;
  },
  aplicarBorradoPistas: (claves) => {
    const tocado = quitarPistasDelIndice(state, claves);
    tambienEnLaBase((base) => quitarPistasDelIndice(base, claves));
    if (tocado) applyView();
    avisarPistasBorradas(claves);
    return tocado;
  },
  remapear: (operacion) => remapearClaves(operacion && operacion.claves),
};

// --------------------------------------------------------------- el sondeo

const operacionesSeguidas = new Set();     // ids que ya sondea esta página

/* Sin operación (el servidor no la conoce) o con fallo: no consta que el cambio llegara. */
const acaboMal = (operacion) => !operacion || operacion.estado === 'fallo';

/* Consulta la operación hasta que acaba y devuelve la operación final, o null
 * si el servidor ya no la conoce (404). Avisa con
 * `alSalirDeDisco` una vez, en cuanto los ficheros están escritos; con `alPaso`
 * solo cuando el paso cambia, porque repintar el aviso rehace sus botones y un
 * clic a medias se perdería. Sin respuesta varias veces seguidas no se inventa
 * un fallo: la operación puede seguir viva, así que se avisa con `alDesconocido`,
 * se sigue preguntando y `alVolver` corre cuando contesta. */
async function seguirOperacion(id, escuchas, deps) {
  operacionesSeguidas.add(String(id));
  try {
    return await sondear(id, escuchas, deps);
  } finally {
    operacionesSeguidas.delete(String(id));
  }
}

async function sondear(id, { alPaso, alSalirDeDisco, alApartada, alDesconocido, alVolver }, deps) {
  let fallos = 0;
  let salioDeDisco = false;
  let vistaApartada = false;
  let ultimoPaso = null;
  for (;;) {
    let operacion;
    try {
      operacion = await deps.edicionApi.operacion(id);
    } catch (error) {
      if (error.status === ESTADO_NO_ENCONTRADO) return null;
      fallos++;
      if (fallos === FALLOS_SONDEO_SEGUIDOS && alDesconocido) alDesconocido(error);
      await deps.esperar(fallos >= FALLOS_SONDEO_SEGUIDOS ? INTERVALO_APARTADA : INTERVALO_SONDEO);
      continue;
    }
    if (fallos >= FALLOS_SONDEO_SEGUIDOS) {
      vistaApartada = false;
      ultimoPaso = null;
      if (alVolver) await alVolver();
    }
    fallos = 0;
    if (!salioDeDisco && !ESTADOS_DE_DISCO.has(operacion.estado)) {
      salioDeDisco = true;
      alSalirDeDisco(operacion);
    }
    if (operacion.estado === 'listo' || operacion.estado === 'fallo') return operacion;
    if (operacion.apartada) {
      if (!vistaApartada && alApartada) alApartada(operacion);
      vistaApartada = true;
      ultimoPaso = null;
    } else {
      vistaApartada = false;
      const paso = pasoDe(operacion.estado);
      if (paso && paso !== ultimoPaso) alPaso(texto(paso));
      ultimoPaso = paso;
    }
    await deps.esperar(operacion.apartada ? INTERVALO_APARTADA : INTERVALO_SONDEO);
  }
}

// --------------------------------------------------------------- deshacer

/* Apunta en deshacer.js la vuelta atrás y la devuelve para el botón del aviso.
 * Mientras hay una en marcha, una segunda llamada devuelve la misma promesa, así
 * que el botón y Ctrl+Z no lanzan dos peticiones. Si falla se puede reintentar:
 * una operación apartada sigue ofreciendo su salida. `alDeshecho` corre si llega
 * a hacerse. */
function prepararDeshacer({ opciones, rotulo, pedirInversa, deps, alDeshecho }) {
  let promesa = null;
  let mensajeFallo = '';                     // lo fija alFallar, que corre antes de que ejecutar devuelva null
  const volver = () => {
    if (!promesa) {
      promesa = ejecutar({
        enCurso: texto('edicion.op.deshaciendo'),
        verbo: 'edicion.op.verboDeshacer',
        pedir: pedirInversa,
        // Límite: la inversa la calcula el servidor y el cliente no conoce sus
        // valores, así que no lleva `cambiosIndice`; se ve al reindexar. En una
        // ruta, en cambio, trae su `mapa`: solo se heredan navegación y destello.
        listo: () => texto('edicion.op.deshecho'),
        ocupar: opciones.ocupar,
        navegar: opciones.navegar,
        alAplicar: opciones.alAplicar,
        alFallar: (_error, mensaje) => { mensajeFallo = mensaje; },
      }, deps, { esDeshacer: true }).then((resultado) => {
        if (resultado === null) throw new Error(mensajeFallo);
        if (resultado.revertido) throw new Error(motivoDeRevertida(resultado.operacion));
        if (alDeshecho) alDeshecho();
        return resultado;
      }).catch((error) => {
        promesa = null;
        throw error;
      });
    }
    return promesa;
  };
  deps.apuntar(rotulo, volver);
  // El botón del aviso saca la entrada de la pila: Ctrl+Z no debe repetirla. Si
  // falla, vuelve a ella: el botón pudo cerrarse y no puede quedarse sin salida.
  const accion = () => {
    deps.quitar(volver);
    return volver().catch(() => { deps.apuntar(rotulo, volver); });
  };
  accion.retirar = () => deps.quitar(volver);
  return accion;
}

// El motivo de una operación revertida; sin operación, el servidor ya no la conoce.
function motivoDeRevertida(operacion) {
  return operacion ? traducirError(operacion.error) : texto('edicion.op.perdida');
}

// ---------------------------------------------------------------- la tarea

function textoDeError(opciones, error, esDeshacer) {
  // Al deshacer, el servidor ya dice por qué no se puede (ya deshecha, colisión…).
  if (esDeshacer && error.status === ESTADO_CONFLICTO) return error.message;
  // `verbo` es la clave de texto (`edicion.op.verbo*`), no un literal suelto.
  return texto('edicion.op.error', { verbo: texto(opciones.verbo), error: error.message });
}

/* Si lo que estorba es otra operación apartada, el mensaje nombra su carpeta en
 * vez de un id y su aviso ofrece las salidas, aunque no hubiera ninguno a la
 * vista (otra ventana, recarga). Null si el mensaje no habla de otra operación
 * o el servidor ya no la conoce: entonces vale el mensaje tal como llegó. */
async function conflictoConOtra(mensaje, opciones, deps) {
  const coincide = OPERACION_QUE_ESTORBA.exec(mensaje || '');
  if (!coincide) return null;
  let otra;
  try {
    otra = await deps.edicionApi.operacion(coincide[1]);
  } catch (error) {
    console.error('edicion-operaciones: no se pudo consultar la operación que estorba', error);
    return null;
  }
  const carpetas = Object.values((otra && otra.mapa) || {});
  if (!carpetas.length) return null;
  if (otra.apartada) seguirOperacionAjena(otra, { navegar: opciones.navegar }, deps);
  return texto('edicion.op.errorConflicto', { verbo: texto(opciones.verbo), carpetas: carpetas.join(', ') });
}

async function mensajeDeError(opciones, error, esDeshacer, deps) {
  const otra = error.status === ESTADO_CONFLICTO ? await conflictoConOtra(error.message, opciones, deps) : null;
  return otra || textoDeError(opciones, error, esDeshacer);
}

/* Lanza una escritura y la sigue hasta el final. Devuelve { respuesta,
 * operacion } o null si la petición falló (el error ya se avisó). */
export function lanzarOperacion(opciones, deps = {}) {
  return ejecutar(opciones, { ...DEPS_REALES, ...deps }, { esDeshacer: false });
}

/* Avisa a la vista y navega tras un cambio de la pila. El mapa es solo para
 * saber a dónde mirar; lo visible ya está recalculado. */
function anunciarMapa(mapa, opciones, deps) {
  deps.emitir('lauds:rutas-cambiadas', { mapa });
  let navegado = false;
  if (opciones.navegar) {
    try { navegado = opciones.navegar(mapa) === true; }
    catch (error) { console.error('edicion-operaciones: no se pudo navegar a la ruta nueva', error); }
  }
  if (opciones.alAplicar) {
    try { opciones.alAplicar(mapa); }
    catch (error) { console.error('edicion-operaciones: no se pudo señalar la carpeta', error); }
  }
  if (!navegado) deps.emitir('lauds:enrutar');
}

/* Quita de la pila el cambio que no llegó, repinta y lleva la vista de vuelta. */
function revertirMapa(ctx) {
  const vuelta = mapaDeVuelta(ctx.entrada);
  quitarMapa(ctx.entrada);
  ctx.entrada = null;
  anunciarMapa(vuelta, ctx.opciones, ctx.deps);
}

/* La petición no se pudo hacer. Un corte de red con un cambio ya pintado no dice
 * si llegó al disco; cualquier otra respuesta del servidor dice que no. */
async function falloAlPedir(ctx, error) {
  const { opciones, aviso, deps, esDeshacer } = ctx;
  if (ctx.entrada && error.status === ESTADO_SIN_RESPUESTA) return resolverCorte(ctx, error);
  if (ctx.entrada) revertirMapa(ctx);
  const mensaje = await mensajeDeError(opciones, error, esDeshacer, deps);
  aviso.actualizar(mensaje, { error: true, ms: MS_ERROR });
  if (opciones.alFallar) opciones.alFallar(error, mensaje);
  return null;
}

/* Insiste hasta que el servidor conteste: su índice dice si el cambio llegó. */
async function indiceCuandoVuelva(deps) {
  for (;;) {
    try {
      return await deps.api.libraryIndex(state.sectionId);
    } catch (error) {
      console.warn('edicion-operaciones: sigue sin poder pedirse el índice', error);
      await deps.esperar(INTERVALO_APARTADA);
    }
  }
}

/* Corte en la petición: el cambio queda pintado mientras no se sepa más y, al
 * volver el servidor, se mira en su índice. Si la petición sigue en camino y
 * llega después, el sondeo de versión traerá el índice que lo refleje. */
async function resolverCorte(ctx, error) {
  const { opciones, aviso, deps, entrada } = ctx;
  aviso.actualizar(texto('edicion.op.desconocido', { error: error.message }), { error: true });
  const indice = await indiceCuandoVuelva(deps);
  if (llegoAlIndice(indice, entrada)) {
    entrada.salioEn = Date.now();
    deps.setIndex(indice);
    deps.emitir('lauds:enrutar');
    aviso.actualizar(opciones.listo({}), { hecho: true, ms: MS_HECHO });
    if (opciones.alResponder) opciones.alResponder({});
    return null;
  }
  const vuelta = mapaDeVuelta(entrada);
  sacarDeLaPila(entrada);
  ctx.entrada = null;
  deps.setIndex(indice);
  anunciarMapa(vuelta, opciones, deps);
  const mensaje = texto('edicion.op.falloDisco', { error: error.message });
  aviso.actualizar(mensaje, { error: true, ms: MS_ERROR });
  if (opciones.alFallar) opciones.alFallar(error, mensaje);
  return null;
}

/* La operación acabó sin confirmar que el cambio llegara (fallo o 404) y puede que
 * `builtAt` no cambie: el índice dice dónde quedó. Lo pintado sale de la pila en
 * cualquier caso, porque ya lo refleja ese índice. Devuelve si no llegó. */
async function contrastarConIndice(ctx) {
  const { entrada, opciones, deps } = ctx;
  const indice = await indiceCuandoVuelva(deps);
  const llego = llegoAlIndice(indice, entrada);
  const vuelta = mapaDeVuelta(entrada);
  sacarDeLaPila(entrada);
  ctx.entrada = null;
  deps.setIndex(indice);
  if (llego) return false;
  if (ctx.accionDeshacer) {
    ctx.accionDeshacer.retirar();
    ctx.accionDeshacer = null;
  }
  anunciarMapa(vuelta, opciones, deps);
  return true;
}

/* Cierra la entrada de la pila al acabar el sondeo. Devuelve si se revirtió. Lo
 * deshecho o descartado a mano ya se sabe cómo quedó y no necesita contraste. */
async function cerrarEntrada(ctx, operacion, id) {
  if (!ctx.entrada) return false;
  const acabaBien = operacion && operacion.estado !== 'fallo';
  if (acabaBien || ctx.deshecha || descartadas.has(String(id))) {
    if (!ctx.entrada.salioEn) ctx.entrada.salioEn = Date.now();
    return false;
  }
  if (operacion && !ctx.fuera) {
    revertirMapa(ctx);
    return true;
  }
  return contrastarConIndice(ctx);
}

// Apunta en la pila el cambio que el servidor dice haber hecho, si es otro.
function adoptarMapa(ctx, mapa) {
  if (!mapa) return;
  if (ctx.entrada) {
    if (JSON.stringify(ctx.entrada.mapa) !== JSON.stringify(mapa)) cambiarMapa(ctx.entrada, mapa);
    return;
  }
  ctx.entrada = apilarMapa(mapa);
  marcarRamas(mapa, ctx.marcasDeMapa);
  anunciarMapa(mapa, ctx.opciones, ctx.deps);
}

/* Cuándo sale una operación de rutas de la fase de disco. Un fallo sin mapa no
 * llegó al disco: no se apunta deshacer ni se da el cambio por hecho. */
function rutasFueraDeDisco(ctx, estadoOperacion, id, textoListo) {
  if (estadoOperacion.estado === 'fallo' && !estadoOperacion.mapa) return;
  ctx.fuera = true;
  adoptarMapa(ctx, estadoOperacion.mapa);
  if (ctx.entrada) ctx.entrada.salioEn = Date.now();
  if (estadoOperacion.deshacible && !ctx.esDeshacer && !ctx.accionDeshacer) {
    ctx.accionDeshacer = prepararDeshacer({
      opciones: ctx.opciones, rotulo: textoListo, deps: ctx.deps,
      pedirInversa: () => ctx.deps.edicionApi.deshacer(id),
      alDeshecho: () => { ctx.deshecha = true; },
    });
  }
  avisoDeRutas(ctx, textoListo, texto('edicion.op.pasoAsentando'));
}

// El aviso de un cambio ya hecho, con su botón de deshacer si lo tiene.
function avisoDeRutas(ctx, textoListo, paso) {
  ctx.aviso.actualizar(textoListo, {
    hecho: true,
    paso,
    accion: ctx.accionDeshacer ? texto('edicion.accion.deshacer') : undefined,
    alPulsar: ctx.accionDeshacer || undefined,
  });
}

/* Lo que se escucha del sondeo de una operación de rutas. */
function seguimientoDeRutas(ctx, id, textoListo) {
  return {
    alPaso: (paso) => {
      if (ctx.fuera) avisoDeRutas(ctx, textoListo, paso);
      else ctx.aviso.actualizar(ctx.opciones.enCurso, { paso });
    },
    alSalirDeDisco: (estadoOperacion) => rutasFueraDeDisco(ctx, estadoOperacion, id, textoListo),
    alApartada: (estadoOperacion) => {
      if (!ctx.deshecha) mostrarApartada(ctx, estadoOperacion, id, textoListo);
    },
    alDesconocido: (error) => avisarDesconocido(ctx.aviso, error),
    alVolver: async () => {
      try {
        ctx.deps.setIndex(await ctx.deps.api.libraryIndex(state.sectionId));
        ctx.deps.emitir('lauds:enrutar');
      } catch (error) {
        console.error('edicion-operaciones: no se pudo recuperar el índice al volver el sondeo', error);
      }
    },
  };
}

function avisarDesconocido(aviso, error) {
  aviso.actualizar(texto('edicion.op.desconocido', { error: error.message }), { error: true });
}

async function ejecutar(opciones, deps, { esDeshacer }) {
  const { enCurso: textoEnCurso, pedir, ocupar, alResponder } = opciones;
  marcar(ocupar, true);
  // La rama de la operación también queda ocupada: mientras dure no se pinta
  // una tarjeta de carpeta vacía en el origen ni en el destino.
  const marcasDeMapa = [];
  marcarRamas(opciones.mapa, marcasDeMapa);
  deps.emitir('lauds:edicion-op', { ocupar, estado: 'empieza' });
  const aviso = deps.avisoOperacion(textoEnCurso, {
    paso: opciones.enFondo ? undefined : texto('edicion.op.pasoDisco'),
  });
  try {
    if (opciones.enFondo) {
      return await operacionEnFondo(opciones, { aviso, deps, esDeshacer });
    }
    const ctx = {
      opciones, aviso, deps, esDeshacer, marcasDeMapa,
      entrada: null, fuera: false, accionDeshacer: null, deshecha: false,
    };
    if (opciones.mapa) {
      ctx.entrada = apilarMapa(opciones.mapa);
      anunciarMapa(opciones.mapa, opciones, deps);
    }
    let respuesta;
    try {
      respuesta = await pedir();
    } catch (error) {
      return await falloAlPedir(ctx, error);
    }
    adoptarMapa(ctx, respuesta.mapa);
    const deRutas = !!ctx.entrada;
    const textoListo = opciones.listo(respuesta);
    try {
      // El borrado quita del índice en cuanto el servidor acepta, sin esperar a
      // Plex. El repintado va tras `alResponder`, que ya ha navegado.
      let borrado = false;
      if (opciones.quitarIndice !== undefined) borrado = quitarDiscoDelIndiceReal(opciones.quitarIndice, deps);
      if (opciones.quitarPistas !== undefined) {
        borrado = quitarPistasDelIndiceReal(opciones.quitarPistas.claves, deps) || borrado;
      }
      if (alResponder) alResponder(respuesta);
      if (borrado) deps.emitir('lauds:enrutar');
      if (!respuesta.operacion) {
        if (ctx.entrada) ctx.entrada.salioEn = Date.now();
        return terminarSinOperacion({ opciones, respuesta, aviso, deps, esDeshacer });
      }
      const seguimiento = deRutas ? seguimientoDeRutas(ctx, respuesta.operacion, textoListo) : {
        alPaso: (paso) => aviso.actualizar(textoEnCurso, { paso }),
        alSalirDeDisco: () => { if (opciones.cambiosIndice) aplicarYRepintar(opciones.cambiosIndice, deps); },
        alDesconocido: (error) => avisarDesconocido(aviso, error),
      };
      const operacion = await seguirOperacion(respuesta.operacion, seguimiento, deps);
      const indiceAlDia = deRutas && acaboMal(operacion);
      const revertido = await cerrarEntrada(ctx, operacion, respuesta.operacion);
      return await rematar({
        opciones, respuesta, operacion, aviso: ctx.aviso, deps, esDeshacer: esDeshacer || ctx.deshecha,
        textoListo, accionDeshacer: ctx.accionDeshacer, revertido, deRutas, indiceAlDia,
      });
    } catch (error) {
      // La retirada de la pila va en orden: esta entrada no puede bloquear las demás.
      if (ctx.entrada && !ctx.entrada.salioEn) ctx.entrada.salioEn = Date.now();
      // Un fallo de código de las vistas no puede dejar el aviso girando para siempre.
      aviso.actualizar(textoDeError(opciones, error, esDeshacer), { error: true, ms: MS_ERROR });
      throw error;
    }
  } finally {
    for (const objetivo of marcasDeMapa) marcar(objetivo, false);
    marcar(ocupar, false);
    deps.emitir('lauds:edicion-op', { ocupar, estado: 'termina' });
  }
}

/* Una operación que NO espera a la red: el diálogo ya se ha cerrado, el disco
 * (si es un borrado suyo) sale del índice y la vista se va en el acto, y la
 * petición sigue en segundo plano bajo un aviso que no caduca. El sondeo cuenta
 * por dónde va: al salir del paso «disco» (ficheros ya borrados) el aviso pasa a
 * «Borrado» y el paso de Plex queda como línea secundaria. Si algo falla, el
 * aviso se queda con el motivo (con «Cerrar») y, si el disco no llegó a
 * borrarse, se vuelve a pedir el índice al servidor en vez de restaurarlo a
 * ciegas. */
async function operacionEnFondo(opciones, { aviso, deps, esDeshacer }) {
  const { pedir, quitarIndice, alResponder, alFallar } = opciones;
  const clave = quitarIndice !== undefined ? String(quitarIndice) : null;
  if (clave) {
    discosBorrandose.set(clave, {
      titulo: opciones.tituloEnBorrado || '',
      carpeta: opciones.carpetaEnBorrado || '',
    });
  }
  let hecha = false;   // la petición llegó a salir
  try {
    let borrado = false;
    if (quitarIndice !== undefined) borrado = quitarDiscoDelIndiceReal(quitarIndice, deps);
    if (alResponder) alResponder();
    if (borrado) deps.emitir('lauds:enrutar');
    let respuesta;
    try {
      hecha = true;
      respuesta = await pedir();
    } catch (error) {
      aviso.actualizar(textoDeError(opciones, error, esDeshacer), { error: true, accion: texto('ui.cerrar') });
      if (quitarIndice !== undefined) await restaurarIndiceTrasBorrado(deps);
      if (alFallar) alFallar(error);
      return null;
    }
    if (!respuesta.operacion) {
      return terminarSinOperacion({ opciones, respuesta, aviso, deps, esDeshacer });
    }
    let fuera = false;
    const operacion = await seguirOperacion(respuesta.operacion, {
      alPaso: (paso) => aviso.actualizar(fuera ? opciones.listo(respuesta) : opciones.enCurso, { hecho: fuera, paso }),
      alSalirDeDisco: () => { fuera = true; aviso.actualizar(opciones.listo(respuesta), { hecho: true }); },
      alDesconocido: (error) => avisarDesconocido(aviso, error),
    }, deps);
    if (operacion && operacion.estado === 'fallo') {
      aviso.actualizar(texto('edicion.op.falloPlex', { error: traducirError(operacion.error) }),
        { error: true, accion: texto('ui.cerrar') });
      mostrarAvisos(operacion, deps);
      if (quitarIndice !== undefined) await restaurarIndiceTrasBorrado(deps);
      deps.emitir('lauds:enrutar');
      return { respuesta, operacion };
    }
    return await rematar({ opciones, respuesta, operacion, aviso, deps, esDeshacer });
  } catch (error) {
    // Un fallo de las vistas (navegar, rematar) no puede dejar «Borrando…» girando.
    aviso.actualizar(textoDeError(opciones, error, esDeshacer), { error: true, accion: texto('ui.cerrar') });
    if (!hecha && quitarIndice !== undefined) await restaurarIndiceTrasBorrado(deps);
    if (alFallar) alFallar(error);
    return null;
  } finally {
    if (clave) discosBorrandose.delete(clave);
  }
}

/* El borrado falló antes de tocar el disco: se vuelve a pedir el índice al
 * servidor para que el disco reaparezca tal y como está, en vez de reinsertarlo
 * a mano con lo que el cliente creyera recordar. */
async function restaurarIndiceTrasBorrado(deps) {
  try {
    deps.setIndex(await deps.api.libraryIndex(state.sectionId, true));
    deps.emitir('lauds:enrutar');
  } catch (error) {
    console.error('edicion-operaciones: no se pudo recuperar el índice tras fallar el borrado', error);
  }
}

/* Crear carpeta (201): no hay nada que esperar de Plex. Su inversa es borrar
 * esa carpeta, porque el servidor no registra la creación con id. */
function terminarSinOperacion({ opciones, respuesta, aviso, deps, esDeshacer }) {
  const textoListo = opciones.listo(respuesta);
  let accion;
  let alPulsar;
  if (!esDeshacer && respuesta.ruta) {
    alPulsar = prepararDeshacer({
      opciones, rotulo: textoListo, deps,
      pedirInversa: () => deps.edicionApi.borrarCarpetas([respuesta.ruta]),
    });
    accion = texto('edicion.accion.deshacer');
  }
  aviso.actualizar(textoListo, { hecho: true, ms: MS_CREADA, accion, alPulsar });
  if (opciones.alTerminar) opciones.alTerminar(respuesta, null);
  return { respuesta, operacion: null };
}

/* Lo que el servidor dejó a medias sin que la operación fallara (escaneos sin
 * acabar, ficheros sin casar, papelera sin vaciar). Los textos vienen de él. */
function mostrarAvisos(operacion, deps) {
  if (operacion && operacion.avisos) deps.toast(operacion.avisos.map(traducirError).join(' · '), { error: true, ms: MS_ERROR });
}

// ------------------------------------------------------- operaciones apartadas

const descartadas = new Set();             // ids descartados a mano: su fallo ya está explicado

/* Operación apartada: el disco ya cambió y Plex no lo ha podido confirmar. No
 * bloquea nada y ofrece las dos salidas: deshacer (si es deshacible) o
 * descartar. Los botones no cierran el aviso al pulsarse: descartar aún pregunta
 * y deshacer puede fallar, y no puede quedarse sin salida. Si el aviso ya estaba
 * cerrado, se abre otro. */
function mostrarApartada(ctx, operacion, id, textoListo) {
  const { deps } = ctx;
  if (ctx.aviso.estaCerrado && ctx.aviso.estaCerrado()) ctx.aviso = deps.avisoOperacion(textoListo, {});
  if (operacion.deshacible && !ctx.esDeshacer && !ctx.accionDeshacer) {
    ctx.accionDeshacer = prepararDeshacer({
      opciones: ctx.opciones, rotulo: textoListo, deps,
      pedirInversa: () => deps.edicionApi.deshacer(id),
      alDeshecho: () => { ctx.deshecha = true; },
    });
  }
  const acciones = [];
  if (ctx.accionDeshacer) {
    acciones.push({
      texto: texto('edicion.accion.deshacer'),
      alPulsar: async () => { if (await ctx.accionDeshacer()) ctx.aviso.cerrar(); },
    });
  }
  acciones.push({
    texto: texto('edicion.op.descartar'),
    alPulsar: () => descartarApartada(id, ctx),
  });
  const motivo = (operacion.avisos || []).map(traducirError).join(' · ');
  ctx.aviso.actualizar(
    motivo ? texto('edicion.op.apartada', { aviso: motivo }) : texto('edicion.op.apartadaSinMotivo'),
    { hecho: true, acciones },
  );
}

/* La salida manual de una apartada: POST .../descartar, con confirmación. Plex
 * se reconstruirá con lo que haya en el disco; el cambio del disco se queda. */
async function descartarApartada(id, { aviso, deps }) {
  const ok = await deps.confirmar({
    title: texto('edicion.op.descartarTitulo'),
    message: texto('edicion.op.descartarPregunta'),
    okLabel: texto('edicion.op.descartar'),
    cancelLabel: texto('ui.cancelar'),
    danger: true,
  });
  if (!ok) return;
  try {
    await deps.edicionApi.descartar(id);
    descartadas.add(String(id));
    aviso.actualizar(texto('edicion.op.descartada'), { hecho: true, ms: MS_HECHO });
  } catch (error) {
    deps.toast(texto('edicion.op.errorDescartar', { error: error.message }), { error: true });
  }
}

/* Lleva una operación sin terminar que no lanzó esta página (recarga, otra
 * ventana), con el mismo aviso y las mismas salidas si queda apartada. Su mapa no
 * se apila, porque el índice del servidor ya lo trae; la entrada solo sirve para
 * contrastar con él si acaba mal. */
async function seguirOperacionAjena(operacion, vista, deps) {
  const id = operacion.id;
  if (operacionesSeguidas.has(String(id))) return;
  const rotulo = texto('edicion.op.apartadaRotulo');
  const marcasDeMapa = [];
  marcarRamas(operacion.mapa, marcasDeMapa);
  const opciones = {
    verbo: 'edicion.op.verboDeshacer', enCurso: rotulo, listo: () => texto('edicion.op.apartadaConfirmada'),
    navegar: vista.navegar,
  };
  const ctx = {
    opciones, aviso: deps.avisoOperacion(rotulo, {}), deps, esDeshacer: false, marcasDeMapa,
    entrada: operacion.mapa ? { mapa: operacion.mapa, salioEn: null } : null,
    fuera: true, accionDeshacer: null, deshecha: false,
  };
  try {
    const final = await seguirOperacion(id, {
      ...seguimientoDeRutas(ctx, id, rotulo),
      alSalirDeDisco: () => {},
    }, deps);
    const indiceAlDia = !!ctx.entrada && acaboMal(final);
    const revertido = await cerrarEntrada(ctx, final, id);
    await rematar({
      opciones, respuesta: { operacion: id }, operacion: final, aviso: ctx.aviso, deps,
      esDeshacer: true, accionDeshacer: ctx.accionDeshacer, revertido, deRutas: true, indiceAlDia,
    });
  } catch (error) {
    console.error('edicion-operaciones: no se pudo seguir la operación', error);
  } finally {
    for (const objetivo of marcasDeMapa) marcar(objetivo, false);
  }
}

/* Al cargar la biblioteca: sigue todo lo que el servidor tenga sin terminar, para
 * que una apartada avise aunque llegue a serlo después de recargar. `vista.navegar`
 * lleva la vista si se deshace. Sin respuesta no hay nada que enseñar todavía. */
export async function recuperarOperaciones(vista = {}, deps = DEPS_REALES) {
  let respuesta;
  try {
    respuesta = await deps.edicionApi.operaciones();
  } catch (error) {
    console.warn('edicion-operaciones: no se pudieron consultar las operaciones sin terminar', error);
    return;
  }
  for (const operacion of respuesta.operaciones || []) seguirOperacionAjena(operacion, vista, deps);
}

// ------------------------------------------------------------------ el remate

/* El aviso de una operación que acabó en fallo. Revertida no llegó a tocar el
 * disco; si no, el cambio está hecho y es Plex quien no se ha puesto al día. */
async function textoDeFallo(opciones, operacion, revertido, deps) {
  const error = traducirError(operacion.error);
  if (!revertido) return texto('edicion.op.falloPlex', { error });
  const otra = await conflictoConOtra(error, opciones, deps);
  return otra || texto('edicion.op.falloDisco', { error });
}

/* Operación terminada (listo o fallo). El aviso final sale al momento (el cambio
 * ya se ve por la pila o por `cambiosIndice`). El índice nuevo se pide después:
 * en mover y renombrar solo si el servidor reconstruyó y sin forzar, porque
 * forzarlo encadena reconstrucciones de 20 s y lo pintado ya es correcto; en
 * editar o borrar, forzado, porque sus cambios no viven en la pila. */
async function rematar({
  opciones, respuesta, operacion, aviso, deps, esDeshacer,
  textoListo = opciones.listo(respuesta), accionDeshacer = null, revertido = false, deRutas = false,
  indiceAlDia = false,
}) {
  if (operacion && descartadas.delete(String(respuesta.operacion))) {
    deps.emitir('lauds:enrutar');
    return { respuesta, operacion };
  }
  let alPulsar = accionDeshacer || undefined;
  if (!alPulsar && !revertido && operacion && operacion.deshacible && !esDeshacer) {
    alPulsar = prepararDeshacer({
      opciones, rotulo: textoListo, deps,
      pedirInversa: () => deps.edicionApi.deshacer(respuesta.operacion),
    });
  }
  const accion = alPulsar ? texto('edicion.accion.deshacer') : undefined;
  if (operacion && operacion.estado === 'fallo') {
    aviso.actualizar(await textoDeFallo(opciones, operacion, revertido, deps),
      { error: true, ms: MS_FALLO_PLEX, accion, alPulsar });
  } else if (revertido) {
    aviso.actualizar(texto('edicion.op.falloDisco', { error: motivoDeRevertida(operacion) }),
      { error: true, ms: MS_FALLO_PLEX });
  } else {
    aviso.actualizar(textoListo, { hecho: true, ms: MS_HECHO, accion, alPulsar });
  }
  mostrarAvisos(operacion, deps);

  const reconstruido = !!operacion && operacion.reconstruido === true;
  if (!deRutas || reconstruido || (acaboMal(operacion) && !indiceAlDia)) {
    if (!indiceAlDia) {
      try {
        deps.setIndex(await (deRutas
          ? deps.api.libraryIndex(state.sectionId)
          : deps.api.libraryIndex(state.sectionId, true)));
      } catch (error) {
        console.error('edicion-operaciones: no se pudo refrescar el índice', error);
        deps.toast(texto('edicion.op.falloIndice', { error: error.message }), { error: true });
      }
    }
    // Después del reindexado: la cola, la pista que suena y la vista abierta
    // pasan a las claves nuevas que dio Plex (remapeo, tarea 48).
    if (deps.remapear) {
      try {
        deps.remapear(operacion);
      } catch (error) {
        deps.toast(texto('edicion.remapeo.error', { error: error.message }), { error: true });
      }
    }
  }
  if (opciones.alTerminar) opciones.alTerminar(respuesta, operacion);
  deps.emitir('lauds:enrutar');
  return { respuesta, operacion, revertido };
}
