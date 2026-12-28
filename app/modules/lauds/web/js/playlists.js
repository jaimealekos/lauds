/* El módulo opcional «Apuntes»: las playlists de trabajo aparte.
 *
 * Aquí vive solo la lógica PURA de la partición —qué playlists son normales y
 * cuáles de apuntes, y qué claves marcadas siguen existiendo en Plex—, para
 * poder probarla sin DOM ni red. El estado (los ajustes, el carril, el menú)
 * vive en main.js y en config.js.
 *
 * La marca no está en Plex: es una lista de claves (ratingKey) guardada en
 * `ajustes.json` con el resto de ajustes de la instalación. Una clave que ya
 * no existe —la playlist se borró en Plex— se ignora al partir y se purga al
 * leer la lista de playlists.
 */

import { rutaApi } from './direccion.js';

/* Las claves marcadas de unos ajustes, siempre como lista de números. La API
 * las devuelve ya así; esto tolera que falten (módulo nunca configurado). */
export function clavesDeApuntes(ajustes) {
  return ajustes && Array.isArray(ajustes.apuntesClaves)
    ? ajustes.apuntesClaves.map(Number)
    : [];
}

/* Parte las playlists en normales y de apuntes, cada grupo en su orden de
 * entrada. Lo que no está marcado (o una marca que ya no existe) cae en las
 * normales. */
export function partirPlaylists(playlists, claves) {
  const marcadas = new Set(clavesDeApuntes({ apuntesClaves: claves }));
  const normales = [];
  const apuntes = [];
  for (const p of playlists || []) {
    (marcadas.has(Number(p.key)) ? apuntes : normales).push(p);
  }
  return { normales, apuntes };
}

/* Deja solo las claves marcadas que siguen existiendo en Plex, en su orden. Es
 * la purga: una playlist borrada no puede quedarse para siempre en
 * ajustes.json. Quien llama guarda de vuelta solo si la longitud cambió. */
export function purgarApuntes(claves, playlists) {
  const existen = new Set((playlists || []).map((p) => Number(p.key)));
  return clavesDeApuntes({ apuntesClaves: claves }).filter((k) => existen.has(k));
}

/* Una clave concreta, ¿está marcada? Se usa en el menú del botón derecho. */
export function esApunte(claves, key) {
  return clavesDeApuntes({ apuntesClaves: claves }).includes(Number(key));
}

/* La versión de la carátula de una lista: su `updatedAt` de Plex, que persiste
 * entre recargas. Antes era un `Date.now()` en memoria; al recargar volvía la
 * URL sin versión y /api/img la servía de su caché inmutable de una semana
 * (tarea 30). */
export function versionCaratula(lista) {
  return (lista && lista.updatedAt) || 0;
}

/* La URL de /api/img de la carátula de una lista, versionada a partir de sus
 * datos. Plex casi nunca cambia la ruta del `thumb`, así que la versión —su
 * `updatedAt`— es lo que hace que sea otra URL y no salga la de la caché. Sin
 * `thumb` no hay carátula. */
export function urlCaratulaLista(lista, w = 160, h = w) {
  if (!lista || !lista.thumb) return '';
  const v = versionCaratula(lista);
  const version = v ? `&v=${encodeURIComponent(v)}` : '';
  return rutaApi(`/img?p=${encodeURIComponent(lista.thumb)}&w=${w}&h=${h}${version}`);
}

/* El orden del menú del botón derecho de una fila del carril (tarea 55):
 * «Renombrar» va siempre primero y, en una playlist con el módulo Apuntes
 * encendido, la entrada de Apuntes la última, tras un separador. Puro para
 * poder probar el orden sin abrir ningún menú. */
export function ordenMenuCarril({ tipo, apuntesActivo }) {
  const items = ['renombrar'];
  if (tipo === 'playlist' && apuntesActivo) items.push('sep', 'apuntes');
  return items;
}

/* El nombre nuevo de una fila tras renombrarla en el sitio: sin espacios de
 * sobra, no vacío y distinto del actual. Devuelve el nombre limpio, o `null`
 * cuando no hay nada que guardar (vacío, solo espacios o igual que antes). */
export function nombreRenombrado(actual, nuevo) {
  const limpio = String(nuevo == null ? '' : nuevo).trim();
  if (!limpio || limpio === String(actual == null ? '' : actual).trim()) return null;
  return limpio;
}
