// Reintento de carátulas: una <img> de /api/img que falla no se queda en
// blanco para siempre.
//
// Plex puede no tener la portada todavía (disco recién importado) o haberse
// quedado sin descriptores un momento. En vez de enseñar un hueco, cada imagen
// que da `error` se reintenta con espera creciente y un parámetro que salta la
// caché; agotados los reintentos, se sustituye por el icono de disco de lauds.
// Está todo aquí y no en cada etiqueta `<img>`: un solo sitio común.
//
// Lo que se puede probar sin navegador (esperas y URL) es puro y vive arriba;
// el manejo del DOM está en montarReintentos.

import { I } from './icons.js';
import { texto } from './idiomas.js';
import { rutaApi } from './direccion.js';

// Espera creciente entre reintentos, en milisegundos.
export const ESPERA_REINTENTO_1 = 2000;
export const ESPERA_REINTENTO_2 = 8000;
export const ESPERA_REINTENTO_3 = 30000;
const ESPERAS = [ESPERA_REINTENTO_1, ESPERA_REINTENTO_2, ESPERA_REINTENTO_3];

// Clase que marca una carátula definitivamente perdida.
export const CLASE_FALLO = 'caratula-fallo';

/* Espera antes del reintento número `intento` (0 = el primero). Agotados los
 * tres, repite la última por si el error llega más de lo previsto: quien llama
 * deja de reintentar al tercero, así que no debería usarse, pero así nunca
 * devuelve NaN. */
export function esperaDeReintento(intento) {
  return ESPERAS[intento] || ESPERAS[ESPERAS.length - 1];
}

/* Añade a la URL un parámetro que cambia en cada reintento: /api/img se sirve
 * con caché inmutable, así que la misma URL no se volvería a pedir. */
export function urlSinCache(url, intento) {
  if (!url) return url;
  const separador = url.includes('?') ? '&' : '?';
  return `${url}${separador}reintento=${intento}`;
}

// ¿Es una carátula servida por lauds? El src absoluto que da el DOM se
// descarta: se mira el atributo tal cual se escribió.
function esCaratula(img) {
  const src = img.getAttribute('src') || '';
  return src.startsWith(rutaApi('/img'));
}

/* Sustituye la imagen por el icono de disco, como el hueco que ya usa `arte()`
 * cuando no hay carátula. */
function huecoDeDisco(img) {
  const hueco = document.createElement('span');
  hueco.className = 'vacia';
  hueco.setAttribute('title', texto('caratula.noDisponible'));
  hueco.innerHTML = I.disco;
  img.replaceWith(hueco);
}

/* Monta UNA vez el reintento de carátulas sobre `raiz` (el documento entero).
 * El `error` de una imagen no burbujea, así que hace falta capturarlo. */
export function montarReintentos(raiz) {
  raiz.addEventListener('error', (e) => {
    const img = e.target;
    if (!img || img.tagName !== 'IMG' || !esCaratula(img)) return;
    const intento = Number(img.dataset.reintento) || 0;
    if (intento >= ESPERAS.length) {
      img.classList.add(CLASE_FALLO);
      huecoDeDisco(img);
      return;
    }
    img.dataset.reintento = String(intento + 1);
    setTimeout(() => {
      // Si la imagen ya salió del documento, no se toca nada.
      if (!img.isConnected) return;
      img.src = urlSinCache(img.getAttribute('src'), intento + 1);
    }, esperaDeReintento(intento));
  }, true);
}
