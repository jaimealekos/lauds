// Los cambios sobre el árbol de carpetas (crear y mover) y a dónde va la vista
// cuando una operación termina. Módulo neutro: lo usan el diálogo de borrar, el
// Explorador y «Mover a…» sin tener que importarse unos a otros.

import { edicionApi } from './edicion-api.js';
import { nombreDe, padreDe, enMismaRama } from './edicion-utiles.js';
import { lanzarOperacion } from './edicion-operaciones.js';
import { rutaTrasCambio } from './edicion-carpetas.js';
import { rutaExploradorDe } from './explorador.js';
import { unir } from './rutas.js';
import { state } from './store.js';
import { texto } from './idiomas.js';
import { hashActual, ir } from './direccion.js';

const MS_DESTELLO = 1400;
const MS_ESPERA_REPINTADO = 200;     // margen para que la vista repinte antes de buscar la tarjeta que destella
const PREFIJO_ALBUM = '#/album/';
const PREFIJO_EXPLORADOR = '#/explorador/';
const RAIZ_EXPLORADOR = '#/explorador';

const artistaAntesDeBorrar = new Map();    // bk → ak, guardado antes de que el disco salga del índice

// La última pantalla por la que se pasó, para volver a ella al borrar un disco:
// el hash y, si era el Explorador, la carpeta que enseñaba (absoluta, que es lo
// que permite saber si cuelga del disco). La apunta main.js en cada cambio de
// ruta; aquí solo se guarda.
let pantallaAnterior = '';
let carpetaAnterior = null;

/* Apunta la pantalla de la que se viene, para que `navegarTras` sepa a dónde
 * volver al borrar. La llama main.js en cada cambio de ruta. */
export function recordarPantalla(hash, carpeta = null) {
  pantallaAnterior = hash || '';
  carpetaAnterior = carpeta || null;
}

/* Apunta el artista de un disco que se va a borrar: al terminar, el disco ya no
 * está en el índice y `navegarTras` no podría averiguarlo. */
export function recordarArtista(bk, ak) {
  artistaAntesDeBorrar.set(bk, ak);
}

/* La carpeta que enseña la vista del Explorador (ruta absoluta), leída de su
 * última miga: al terminar una operación la vista aún es la anterior. */
export function carpetaAbierta() {
  const miga = document.querySelector('#vista-in .miga.actual[data-carpeta]');
  return miga ? miga.dataset.carpeta : null;
}

const sinBarraFinal = (hash) => hash.replace(/\/$/, '');

/* El hash de la primera carpeta, de `abs` hacia arriba, que el árbol conoce. */
function hashDelAncestro(abs) {
  for (let ruta = abs; ruta && ruta !== '/'; ruta = padreDe(ruta)) {
    const hash = rutaExploradorDe(ruta);
    if (hash) return sinBarraFinal(hash);
  }
  return RAIZ_EXPLORADOR;
}

/* A dónde va la vista cuando se borra un disco: la pantalla solo se abandona si
 * la actual es el disco o algo que solo existe por él (su ficha, una carpeta del
 * Explorador dentro de su carpeta). En ese caso se vuelve a la pantalla anterior
 * si no es también del disco; si no, a la ficha de su artista si aún le quedan
 * discos; y si no, a Inicio. `null` si la página abierta es otra (en una rejilla
 * basta con el repintado). `indice` = state; llega por parámetro para poder
 * probarla sin store.js.
 *
 * Las carpetas se juzgan por su ruta absoluta, no por el hash del Explorador
 * (que guarda la ruta relativa dentro de la biblioteca): `carpetaAbierta` es la
 * de la pantalla actual y `anteriorCarpeta` la de la pantalla de la que se
 * viene. `carpeta` es la ruta absoluta del disco borrado. */
export function hashDestinoBorrado(hash, bk, ak, indice, { anterior = null, anteriorCarpeta = null, carpeta = null, carpetaAbierta = null } = {}) {
  if (!pantallaDelDisco(hash, bk, carpeta, carpetaAbierta)) return null;
  if (anterior && !pantallaDelDisco(anterior, bk, carpeta, anteriorCarpeta)
      && pantallaSigueViva(anterior, ak, indice)) {
    return anterior;
  }
  if (ak && indice.albums.some((a) => String(a.ak) === String(ak))) return `#/artista/${ak}`;
  return '#/';
}

/* ¿La pantalla de la que se viene sigue existiendo tras el borrado? La ficha de
 * un disco que ya no está en el índice (borrado o en borrado) y la del artista
 * que se queda sin discos no valen como vuelta: mejor el artista o Inicio. */
function pantallaSigueViva(hash, ak, indice) {
  const album = /^#\/album\/(\d+)/.exec(hash);
  if (album) return indice.albums.some((a) => String(a.k) === album[1]);
  if (ak && hash === `#/artista/${ak}`) return indice.albums.some((a) => String(a.ak) === String(ak));
  return true;
}

/* ¿Ese hash es una pantalla que solo existe por el disco: su ficha o una carpeta
 * del Explorador dentro de su carpeta? La carpeta abierta llega aparte porque el
 * hash del Explorador no lleva la ruta absoluta. */
function pantallaDelDisco(hash, bk, carpeta, carpetaAbs) {
  if (hash === PREFIJO_ALBUM + bk || hash === PREFIJO_ALBUM + encodeURIComponent(bk)) return true;
  return !!hash && hash.startsWith(PREFIJO_EXPLORADOR) && enMismaRama(carpetaAbs, carpeta);
}

/* Tras una operación ya reindexada, lleva la vista a donde sigue estando lo que
 * enseñaba: el artista de un disco borrado, la carpeta movida o renombrada, o el
 * padre de una borrada. `tipo`: borrarDisco | borrarCarpetas | mover | renombrar.
 * Devuelve si movió el hash (para que quien llama sepa si hace falta repintar). */
export function navegarTras(tipo, { antes, despues, carpeta } = {}) {
  if (tipo === 'borrarDisco') {
    const ak = artistaAntesDeBorrar.get(antes);
    artistaAntesDeBorrar.delete(antes);
    const destino = hashDestinoBorrado(hashActual(), antes, ak, state, {
      anterior: pantallaAnterior,
      anteriorCarpeta: carpetaAnterior,
      carpeta,
      carpetaAbierta: carpetaAbierta(),
    });
    if (destino !== null) { ir(destino); return true; }
    return false;
  }
  if (!hashActual().startsWith(PREFIJO_EXPLORADOR)) return false;
  const actual = carpetaAbierta();
  if (!actual) return false;
  const nueva = rutaTrasCambio(actual, antes, tipo === 'borrarCarpetas' ? [] : despues);
  if (nueva === null) return false;
  ir(tipo === 'borrarCarpetas'
    ? hashDelAncestro(nueva)
    : (sinBarraFinal(rutaExploradorDe(nueva) || '') || hashDelAncestro(padreDe(nueva))));
  return true;
}

/* La navegación de un cambio optimista: el mapa ruta vieja → nueva ya está
 * aplicado al árbol, así que la misma regla que al terminar vale ahora. */
export function navegarPorMapa(mapa) {
  const antes = Object.keys(mapa || {});
  if (!antes.length) return false;
  return navegarTras('mover', { antes, despues: Object.values(mapa) });
}

/* Cuando la vista termina de repintarse, hace destellar las tarjetas de esas carpetas. */
export function destellarTrasRepintar(rutas) {
  document.addEventListener('lauds:enrutar', () => {
    setTimeout(() => {
      for (const ruta of rutas) {
        const tarjeta = [...document.querySelectorAll('.tarjeta[data-carpeta]')].find((t) => t.dataset.carpeta === ruta);
        if (!tarjeta) continue;
        tarjeta.classList.add('destello');
        setTimeout(() => tarjeta.classList.remove('destello'), MS_DESTELLO);
      }
    }, MS_ESPERA_REPINTADO);
  }, { once: true });
}

/* Crea la carpeta; devuelve la promesa de `lanzarOperacion`. `callbacks` son
 * los de `lanzarOperacion`. */
export function crearCarpeta(padre, nombre, callbacks = {}) {
  return lanzarOperacion({
    verbo: 'edicion.op.verboCrear',
    enCurso: '',
    pedir: () => edicionApi.crearCarpeta(padre, nombre),
    listo: () => texto('edicion.op.listoCreada'),
    ...callbacks,
  });
}

/* Mueve las carpetas; `callbacks` son los de `lanzarOperacion`. También la usa
 * el diálogo «Mover a…». */
export function moverCarpetas(rutas, destino, callbacks = {}) {
  const una = rutas.length === 1;
  const mapa = {};
  for (const ruta of rutas) {
    if (padreDe(ruta) === destino) continue;
    mapa[ruta] = unir(destino, nombreDe(ruta));
  }
  return lanzarOperacion({
    verbo: 'edicion.op.verboMover',
    enCurso: una ? texto('edicion.op.moviendo', { nombre: nombreDe(rutas[0]) }) : texto('edicion.op.moviendoN', { n: rutas.length }),
    pedir: () => edicionApi.mover(rutas, destino),
    listo: () => (una
      ? texto('edicion.op.listoMovida', { destino: nombreDe(destino) })
      : texto('edicion.op.listoMovidas', { n: rutas.length, destino: nombreDe(destino) })),
    ocupar: { tipo: 'carpeta', clave: rutas[0] },
    mapa,
    navegar: navegarPorMapa,
    alAplicar: (aplicado) => destellarTrasRepintar(Object.values(aplicado)),
    ...callbacks,
  });
}
