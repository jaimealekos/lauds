/* El idioma de la interfaz: detectarlo, guardarlo en memoria, traducir con la
 * tabla de textos.js, interpolar valores, elegir plural y aplicar la tabla al
 * HTML marcado con data-i18n. Sin dependencias.
 *
 * El idioma se fija UNA vez, antes de pintar (contrato idiomas-web); ningún
 * otro módulo lo cambia. El módulo es puro salvo aplicarTraducciones, que toca
 * el DOM.
 */

import { TEXTOS } from './textos.js';

/** Los idiomas que entiende la interfaz. */
export const IDIOMAS = ['es', 'en'];

/** El idioma al que se cae cuando nada dice otra cosa. */
export const IDIOMA_POR_DEFECTO = 'en';

// El idioma en curso, en memoria. Empieza en el de por defecto y solo cambia
// con fijarIdioma().
let idioma = IDIOMA_POR_DEFECTO;

// La regla «es» / no-«es» vive aquí una sola vez: solo decide la primera
// etiqueta y la comparación con «es» ignora mayúsculas (vale «ES-mx»).
function esEspanol(etiqueta) {
  return /^es(-.*)?$/i.test(etiqueta);
}

/** El idioma de una lista de etiquetas BCP 47 (navigator.languages). Solo
 *  decide la PRIMERA: si es «es» o empieza por «es-» da «es»; cualquier otra
 *  cosa da IDIOMA_POR_DEFECTO. Lista vacía o sin primera cadena, lo mismo. */
export function idiomaDeEtiquetas(etiquetas) {
  const primera = Array.isArray(etiquetas) ? etiquetas[0] : undefined;
  if (typeof primera !== 'string' || primera === '') return IDIOMA_POR_DEFECTO;
  return esEspanol(primera) ? 'es' : IDIOMA_POR_DEFECTO;
}

// Etiqueta BCP 47 razonable: dos o más segmentos alfanuméricos de 1 a 8
// caracteres, el primero solo letras, separados por guiones.
const RX_ETIQUETA = /^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/;

/** El idioma del parámetro de la carcasa, o null si no vale. `valor` es lo que
 *  devuelve URLSearchParams.get: cadena, o null si no está. Se acepta solo si
 *  casa con /^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/ después de recortar espacios;
 *  entonces se aplica la misma regla que a una etiqueta. */
export function idiomaDeParametro(valor) {
  if (typeof valor !== 'string') return null;
  const recortado = valor.trim();
  if (!RX_ETIQUETA.test(recortado)) return null;
  return esEspanol(recortado) ? 'es' : IDIOMA_POR_DEFECTO;
}

/** Fija el idioma en curso. Lanza si no es uno de IDIOMAS. */
export function fijarIdioma(nuevo) {
  if (!IDIOMAS.includes(nuevo)) {
    throw new Error(`Idioma desconocido «${nuevo}»: los válidos son ${IDIOMAS.join(', ')}`);
  }
  idioma = nuevo;
}

/** El idioma en curso; al cargar el módulo, IDIOMA_POR_DEFECTO. */
export function idiomaActual() {
  return idioma;
}

// Sustituye los marcadores {nombre} de un texto por datos[nombre]; el
// marcador que no está en datos se deja tal cual.
const RX_MARCADOR = /\{(\w+)\}/g;
function interpolar(cadena, datos) {
  if (!datos) return cadena;
  return cadena.replace(RX_MARCADOR, (marcador, nombre) => (
    Object.prototype.hasOwnProperty.call(datos, nombre) ? String(datos[nombre]) : marcador
  ));
}

/** Traduce una clave. `datos` sustituye los marcadores `{nombre}`. Clave que no
 *  está en la tabla: devuelve la propia clave, para que se vea el fallo. */
export function texto(clave, datos) {
  const tabla = TEXTOS[idioma];
  if (!Object.prototype.hasOwnProperty.call(tabla, clave)) return clave;
  return interpolar(tabla[clave], datos);
}

/** Traduce una clave con plural: usa `clave.uno` si n === 1 y `clave.otros` si
 *  no, y añade n a los datos. */
export function plural(clave, n, datos) {
  const sufijo = n === 1 ? 'uno' : 'otros';
  return texto(`${clave}.${sufijo}`, { ...datos, n });
}

/** Aplica la tabla al DOM: `[data-i18n]` pone el textContent y cada
 *  `data-i18n-<attr>` pone ese atributo. `raiz` es un Element o Document. NO
 *  toca `<html lang>`: eso lo hace `main.js` (contrato `idiomas-web`). */
export function aplicarTraducciones(raiz) {
  // querySelectorAll no incluye el propio nodo raíz: si es un Element (tiene
  // getAttribute, a diferencia de Document) y lleva la marca, se añade a mano.
  const esElemento = typeof raiz.getAttribute === 'function';

  const conTexto = [...raiz.querySelectorAll('[data-i18n]')];
  if (esElemento && raiz.getAttribute('data-i18n') !== null) conTexto.unshift(raiz);
  for (const el of conTexto) {
    el.textContent = texto(el.getAttribute('data-i18n'));
  }

  const todos = [...raiz.querySelectorAll('*')];
  if (esElemento) todos.unshift(raiz);
  for (const el of todos) {
    // Copia de los atributos: en el DOM real, `attributes` es una lista viva
    // y añadir uno nuevo mientras se recorre podría saltarse otro.
    for (const atributo of [...el.attributes]) {
      if (atributo.name.startsWith('data-i18n-')) {
        const destino = atributo.name.slice('data-i18n-'.length);
        el.setAttribute(destino, texto(atributo.value));
      }
    }
  }
}
