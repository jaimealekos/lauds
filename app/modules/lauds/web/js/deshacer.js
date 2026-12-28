/* El deshacer de la sesión.
 *
 * Una pila en memoria con TODO lo que se ha editado desde que se abrió la
 * pestaña —quitar pistas de una playlist, reordenarlas, añadir discos a una
 * colección o quitarlos, poner y quitar notas, renombrar— y Ctrl+Z va tirando
 * de ella hasta el principio. No se guarda en ningún sitio: al recargar se
 * empieza de cero, y así tiene que ser, porque lo que hay dentro son promesas
 * de poder devolver el mundo a como estaba y esas caducan en cuanto alguien
 * toca la biblioteca por otro lado.
 *
 * POR QUÉ EXISTE ESTO Y NO UNA CONFIRMACIÓN. Preguntar «¿seguro?» en cada
 * borrado es lo cómodo de programar y lo incómodo de usar: convierte cada gesto
 * en un trámite y, como se contesta que sí sin leer, tampoco protege de nada.
 * Un deshacer de verdad permite quitar una pista de un plumazo, que es lo que
 * se quiere hacer, sin que un error cueste nada.
 *
 * LA REGLA, y hay que mantenerla porque es lo que hace el sistema legible:
 * lo que se puede deshacer NO pregunta, y lo que pregunta es porque NO se puede
 * deshacer. Sustituir una carátula y eliminar una playlist entera se quedan
 * fuera de esta pila a propósito —Plex no guarda la carátula anterior, y
 * recrear una lista borrada no devuelve la misma— y por eso esas dos siguen
 * pidiendo confirmación. Si algún día se mete aquí algo que no sabe volver
 * atrás del todo, la regla se rompe y con ella la confianza en el atajo.
 *
 * CADA ACCIÓN TRAE SU PROPIA VUELTA ATRÁS. La pila no sabe nada de playlists ni
 * de notas: solo guarda un rótulo y una función. Quien hace algo es quien sabe
 * deshacerlo, y lo apunta en el mismo momento, con los datos que tiene en la
 * mano —la posición de la que salió la pista, la nota que había antes—, que es
 * justo cuando se saben y un segundo después ya no.
 *
 * Este módulo no avisa por su cuenta: devuelve qué ha pasado y de decirlo se
 * encarga quien llama. No es remilgo, es que `ui.js` va a apuntar aquí sus
 * notas, y si esto importara los avisos de allí tendríamos dos módulos
 * importándose el uno al otro.
 */

import { texto } from './idiomas.js';

const pila = [];
const TOPE = 500;          // un tope por cordura, no por memoria: cada entrada son bytes

/* Apunta algo que se acaba de hacer.
 *
 * `rotulo` es lo que se le dirá al usuario al deshacerlo, ya en pasado y en
 * su forma corta («Quitada «Bola 2» de DEEP LOOPS»). `volver` es una función,
 * puede ser asíncrona, y su trabajo es dejar el mundo como estaba. Si el
 * usuario nunca pulsa Ctrl+Z no se ejecuta jamás, así que puede permitirse
 * hacer varias llamadas si hace falta. */
export function apuntar(rotulo, volver) {
  pila.push({ rotulo, volver });
  if (pila.length > TOPE) pila.shift();
}

/* Saca de la pila la entrada cuya vuelta atrás es `volver`. Lo usa quien ofrece
 * otro camino para deshacer (el botón de un aviso), para que Ctrl+Z no la
 * repita. Si ya no está, no hace nada. */
export function quitar(volver) {
  const posicion = pila.findIndex((entrada) => entrada.volver === volver);
  if (posicion >= 0) pila.splice(posicion, 1);
}

export function hayAlgoQueDeshacer() { return pila.length > 0; }

/* Deshace lo último. Si la vuelta atrás falla —Plex caído, la playlist ya no
 * existe— la entrada NO se devuelve a la pila: reintentarla en el siguiente
 * Ctrl+Z dejaría al usuario atascado en un error que se repite, en vez de
 * seguir deshaciendo lo de antes, que probablemente sí funcione. */
export async function deshacer() {
  const ultimo = pila.pop();
  if (!ultimo) return { vacia: true };
  try {
    await ultimo.volver();
    return { rotulo: ultimo.rotulo };
  } catch (err) {
    return { error: err.message || texto('apunte.errorDesconocido') };
  }
}

/* Cuando algo deja de tener sentido —se recarga la biblioteca entera, se cierra
 * la sesión— la pila entera se tira: sus promesas ya no valen. */
export function olvidar() { pila.length = 0; }
