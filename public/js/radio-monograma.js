// El monograma de una emisora: sus iniciales y el matiz de su color, en lógica
// pura. Lo usan la barra y el escenario del módulo radio, las tarjetas de
// radio-vista y las filas de historial de radio-memoria. Sin DOM y sin red.
//
// Algoritmo (docs/modulos/radio-grafico.md §5.1): el nombre se parte por
// espacios, guiones y puntos, y se descartan los trozos sin letra ni cifra. Con
// dos o más trozos se coge la primera letra o cifra del primero y, como segunda
// inicial, el número de la emisora si lo lleva («Radio 3» → R3, «RNE Radio 3» →
// R3) o la primera letra o cifra del segundo («Radio Clásica» → RC). Con un
// solo trozo, una inicial («jazz» → J). El matiz es FNV-1a de 32 bits sobre el
// nombre normalizado, módulo 360.

import { esc } from './fmt.js';

const SEPARADORES = /[\s\-–—._]+/;
const LETRA_O_CIFRA = /[\p{L}\p{N}]/u;

// La primera letra o cifra de un trozo, saltando lo que no lo sea.
function primerCaracter(trozo) {
  for (const c of trozo) if (LETRA_O_CIFRA.test(c)) return c;
  return '';
}

/* Iniciales del monograma. Devuelve '' si el nombre no tiene ninguna letra ni
 * cifra. Ejemplos: «Radio Clásica» → «RC»; «RNE Radio 3» → «R3»; «jazz» → «J». */
export function iniciales(nombre) {
  const trozos = String(nombre ?? '').normalize('NFC').split(SEPARADORES)
    .filter((t) => LETRA_O_CIFRA.test(t));
  if (!trozos.length) return '';
  const primera = primerCaracter(trozos[0]);
  if (trozos.length === 1) return primera.toUpperCase();
  const digito = String(nombre).match(/\d/);
  const segunda = digito ? digito[0] : primerCaracter(trozos[1]);
  return (primera + segunda).toUpperCase();
}

/* Matiz (0–359) del color del monograma: FNV-1a de 32 bits por puntos de código
 * sobre el nombre normalizado (NFC, sin espacios de sobra, en minúsculas). Es
 * estable: el mismo nombre da siempre el mismo matiz. */
export function matiz(nombre) {
  let h = 0x811c9dc5;
  for (const c of String(nombre ?? '').normalize('NFC').trim().toLowerCase()) {
    h ^= c.codePointAt(0);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return h % 360;
}

/* País por defecto de la búsqueda del catálogo: el del idioma de la interfaz.
 * «es» → España; «en» (y cualquier otro) → sin filtro, «Todos». Vive en un
 * módulo puro para que radio-vista y radio-dialogos la compartan sin que el
 * diálogo tenga que importar la vista (era un ciclo de importación). */
export function paisPorDefecto(idioma) {
  return idioma === 'es' ? 'ES' : '';
}

/* HTML del monograma: un `<span class="radio-mono">` con el matiz en
 * `--mono-h`. `clase` se añade a «radio-mono» (por ejemplo «mini» en los huecos
 * pequeños). Devuelve '' si el nombre no da iniciales. */
export function monogramaHtml(nombre, clase = '') {
  const ini = iniciales(nombre);
  if (!ini) return '';
  const clases = clase ? `radio-mono ${esc(clase)}` : 'radio-mono';
  return `<span class="${clases}" style="--mono-h: ${matiz(nombre)}" aria-hidden="true">${esc(ini)}</span>`;
}
