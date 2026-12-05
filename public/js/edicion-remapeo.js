/* Remapeo de claves tras una operación de edición.
 *
 * Cuando Plex le da a un disco o a una pista una clave nueva (renombrar o
 * mover la carpeta, o reimportar), todo lo que el navegador guardaba con la
 * clave vieja —la cola, la pista que suena, la vista abierta, lo guardado en
 * localStorage— se queda apuntando a algo que ya no existe. Este módulo lo
 * pone al día con el mapa clave vieja → nueva que devuelve el servidor en la
 * operación, y con la ruta del fichero en el índice nuevo para las claves que
 * el mapa no traiga.
 *
 * Lo usa `edicion-operaciones.js` al terminar una edición, después del
 * reindexado, y lo reutiliza la tarea 45 (mover carpeta desde el panel
 * «Carpeta» de una pista). Las funciones puras (solucionador, remapearLista,
 * remapearConjunto, remapearEstado) se prueban sin navegador; remapearClaves es
 * el envoltorio que toca el estado real y avisa por `lauds:claves-remapeadas`
 * para que main.js remapee con el mismo resolver las memorias suyas (la caché
 * de las playlists y las colecciones).
 */

import { state } from './store.js';
import { remapearCola } from './engine.js';

// Prefijos de ruta con clave numérica: «#/album/123», «#/artista/50»…
const RUTA_CON_CLAVE = /^#\/(album|artista|coleccion)\/(\d+)/;

// Claves de localStorage de la reproducción.
const GUARDA_COLA = 'gb-cola';
const GUARDA_PLAYER = 'gb-player';

// La clave de una pista o de una clave suelta (el propio valor si no es objeto).
function claveDe(x) {
  if (x == null) return null;
  return typeof x === 'object' ? x.k : x;
}

/* solucionador devuelve una función que, dada una pista (objeto con `k` y `f`)
 * o una clave suelta, devuelve su equivalente nuevo: la pista del índice nuevo
 * para la clave que el mapa indique, la del fichero para una clave sin entrada
 * en el mapa, o null si no hay nada que cambiar (también si el índice no trae
 * aún la clave nueva, para no devolver una pista a medias). `indice` es
 * `{ tracks:[{k,f,…}], byKey?:Map }` (vale el `state`). Pura. */
export function solucionador(mapa, indice) {
  const claves = new Map();
  for (const [vieja, nueva] of Object.entries(mapa || {})) claves.set(String(vieja), nueva);
  const porClave = new Map();
  const porRuta = new Map();
  const tracks = (indice && indice.tracks) || [];
  for (const t of tracks) {
    if (t == null || t.k == null) continue;
    porClave.set(String(t.k), t);
    if (t.f) porRuta.set(t.f, t);
  }
  if (indice && indice.byKey) for (const [k, t] of indice.byKey) porClave.set(String(k), t);

  return (pista) => {
    if (pista == null) return null;
    if (typeof pista !== 'object') {
      const suelta = String(pista);
      return claves.has(suelta) ? claves.get(suelta) : null;
    }
    const clave = String(pista.k);
    if (claves.has(clave)) {
      const nueva = claves.get(clave);
      const t = porClave.get(String(nueva));
      if (t) return t;
      // El índice nuevo no trae la pista con esa clave: se deja la vieja (no
      // se devuelve una pista a medias con `p`/`f` viejos) y cuenta como sin
      // casar.
      return null;
    }
    // La cola conserva la `f` vieja: si su clave sigue en el índice es esa misma
    // pista, aunque otra ocupe ahora su ruta (A→B y luego C→A con el mismo fichero).
    if (porClave.has(clave)) return null;
    if (pista.f && porRuta.has(pista.f)) return porRuta.get(pista.f);
    return null;
  };
}

/* remapearLista cambia en el sitio cada elemento de una lista (pistas u
 * claves sueltas) por su equivalente del solucionador; los que no cambian se
 * quedan. Devuelve cuántos cambió. Pura sobre la lista que recibe. */
export function remapearLista(lista, resolver) {
  let cambios = 0;
  for (let i = 0; i < lista.length; i++) {
    const nuevo = resolver(lista[i]);
    if (nuevo == null || nuevo === lista[i]) continue;
    const objeto = typeof nuevo === 'object' && typeof lista[i] === 'object';
    if (objeto && String(nuevo.k) === String(lista[i].k)) continue;
    lista[i] = nuevo;
    cambios++;
  }
  return cambios;
}

/* remapearConjunto cambia en el sitio las claves de un conjunto (Set) por las
 * nuevas; las que no tienen entrada en el mapa se quedan. Devuelve cuántas
 * cambió. Lo usan las memorias de claves del navegador (lo que ya está en una
 * playlist, la selección de un capítulo…), que son Sets y no listas. Pura. */
export function remapearConjunto(claves, resolver) {
  let cambios = 0;
  const nuevas = new Set();
  for (const clave of claves) {
    const nueva = resolver(clave);
    if (nueva == null) { nuevas.add(clave); continue; }
    if (String(nueva) !== String(clave)) cambios++;
    nuevas.add(nueva);
  }
  if (cambios) {
    claves.clear();
    for (const clave of nuevas) claves.add(clave);
  }
  return cambios;
}

/* remapearEstado aplica el solucionador a un estado con las piezas que guardan
 * claves: `cola` (pistas), `sonando` (pista), `recientes` y `seleccion`
 * (pistas o claves), `guardadoCola` ({claves:[…]}, lo que hay en localStorage)
 * y `hash` (la ruta abierta, «#/album/123»). Muta el estado que recibe y
 * devuelve cuántas claves cambió. Pura salvo esa mutación. La cola de
 * reproducción la remapea el motor (remapearCola), que es quien no corta el
 * audio; aquí se cubre el resto. */
export function remapearEstado(estado, resolver) {
  let cambios = 0;
  if (Array.isArray(estado.cola)) cambios += remapearLista(estado.cola, resolver);
  if (estado.sonando) {
    const nuevo = resolver(estado.sonando);
    if (nuevo && nuevo !== estado.sonando && String(claveDe(nuevo)) !== String(claveDe(estado.sonando))) {
      estado.sonando = nuevo;
      cambios++;
    }
  }
  if (Array.isArray(estado.recientes)) cambios += remapearLista(estado.recientes, resolver);
  if (Array.isArray(estado.seleccion)) cambios += remapearLista(estado.seleccion, resolver);
  if (estado.guardadoCola && Array.isArray(estado.guardadoCola.claves)) {
    cambios += remapearLista(estado.guardadoCola.claves, resolver);
  }
  if (typeof estado.hash === 'string') {
    const m = estado.hash.match(RUTA_CON_CLAVE);
    if (m) {
      const nueva = claveDe(resolver(Number(m[2])));
      if (nueva != null && String(nueva) !== m[2]) {
        estado.hash = `#/${m[1]}/${nueva}${estado.hash.slice(m[0].length)}`;
        cambios++;
      }
    }
  }
  return cambios;
}

/* remapearAlmacen pone al día lo guardado con claves en el almacén
 * (`gb-cola` y el origen de `gb-player`). Devuelve cuántas cambió. */
export function remapearAlmacen(resolver, almacen) {
  let cambios = 0;
  if (!almacen) return 0;
  const cola = leerJSON(almacen.getItem(GUARDA_COLA));
  if (cola && Array.isArray(cola.claves)) {
    const n = remapearLista(cola.claves, resolver);
    if (n) almacen.setItem(GUARDA_COLA, JSON.stringify(cola));
    cambios += n;
  }
  const pl = leerJSON(almacen.getItem(GUARDA_PLAYER));
  if (pl && pl.origen && pl.origen.key != null) {
    const nueva = claveDe(resolver(pl.origen.key));
    if (nueva != null && String(nueva) !== String(pl.origen.key)) {
      pl.origen.key = nueva;
      almacen.setItem(GUARDA_PLAYER, JSON.stringify(pl));
      cambios++;
    }
  }
  return cambios;
}

/* leerJSON descodifica lo que haya guardado. Un valor corrupto o ausente deja
 * `null` (no hay nada que remapear); los fallos del propio almacén —ventana
 * privada, cuota— suben a quien llama, que ya avisa. */
function leerJSON(texto) {
  try {
    return JSON.parse(texto || 'null');
  } catch {
    return null;
  }
}

/* remapearClaves es el envoltorio real: con el mapa del servidor, pone al día
 * la cola (sin cortar el audio), la pista que suena, la reproducción guardada
 * y la ruta abierta. Devuelve cuántas claves cambió. `deps` solo existe para
 * las pruebas (índice, almacén y motor falsos). */
export function remapearClaves(mapa, deps = {}) {
  const indice = deps.indice || state;
  const resolver = solucionador(mapa, indice);
  const motor = deps.motor || { remapearCola };
  let cambios = motor.remapearCola(resolver);

  const hash = leerHash(deps);
  const estado = { sonando: state.playing, hash };
  cambios += remapearEstado(estado, resolver);
  state.playing = estado.sonando;
  if (estado.hash !== hash) escribirHash(deps, estado.hash);

  cambios += remapearAlmacen(resolver, deps.almacen || globalThis.localStorage);
  avisarRemapeo(mapa, resolver);
  return cambios;
}

/* Las piezas que guardan claves fuera del estado —la caché de las playlists y
 * las colecciones del navegador, que no puede importar este módulo sin un
 * ciclo— se enteran por este suceso y se remapean con el mismo `resolver`, en
 * el mismo paso: así la vista abierta queda al día sin recargar. Sin `document`
 * (pruebas en Node) no hay a quién avisar. */
function avisarRemapeo(mapa, resolver) {
  if (!mapa || !Object.keys(mapa).length) return;
  if (typeof document === 'undefined' || typeof CustomEvent !== 'function') return;
  document.dispatchEvent(new CustomEvent('lauds:claves-remapeadas', { detail: { resolver } }));
}

// La ruta abierta, si hay dónde leerla (en Node no hay `location`).
function leerHash(deps) {
  const loc = deps.location || globalThis.location;
  return loc && typeof loc.hash === 'string' ? loc.hash : '';
}

function escribirHash(deps, hash) {
  const loc = deps.location || globalThis.location;
  if (loc) loc.hash = hash;
}
