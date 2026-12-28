/* Traducción de la letra: idiomas de destino, nombre de un idioma y destino
 * recordado.
 *
 * Lógica pura y persistencia, sin `document` ni `localStorage` directos: el
 * almacén se pasa como argumento (como en `busquedas.js`) y `Nombres` se puede
 * inyectar para que las pruebas no dependan del ICU del Node que las corre.
 */

// Los idiomas a los que se puede traducir, en el orden del selector.
export const IDIOMAS_DESTINO = ['es', 'en', 'fr', 'de', 'it', 'pt', 'ca', 'gl', 'eu', 'nl', 'ja', 'zh-CN', 'ko', 'ru'];

// La misma clave con prefijo `gb-` que el resto de la aplicación.
export const CLAVE_DESTINO = 'gb-letra-destino';

// La parte de un código de idioma anterior a la variante, en minúsculas.
function base(codigo) {
  return String(codigo == null ? '' : codigo).split('-')[0].toLowerCase();
}

/* IDIOMAS_DESTINO sin el idioma de origen. La comparación es por la parte
 * anterior a '-', así que 'zh' quita 'zh-CN' y 'en-GB' quita 'en'. */
export function idiomasDestino(origen) {
  const de = base(origen);
  return IDIOMAS_DESTINO.filter((codigo) => base(codigo) !== de);
}

/* El nombre de `codigo` escrito en `idiomaUI`, con la primera letra en
 * mayúscula. Si Intl no lo sabe o lanza, se devuelve el propio código. */
export function nombreIdioma(codigo, idiomaUI, Nombres = Intl.DisplayNames) {
  let nombre;
  try {
    nombre = new Nombres([idiomaUI], { type: 'language' }).of(codigo);
  } catch {
    return String(codigo);
  }
  if (typeof nombre !== 'string' || !nombre) return String(codigo);
  return nombre.charAt(0).toUpperCase() + nombre.slice(1);
}

// ¿Mismo idioma? 'en' y 'en-GB' sí; la cadena vacía nunca coincide con nada.
export function mismoIdioma(a, b) {
  const x = base(a);
  const y = base(b);
  return x !== '' && x === y;
}

/* El destino recordado en `almacen` (con getItem/setItem). Devuelve '' si no
 * hay, si el valor no está en IDIOMAS_DESTINO o si el almacén lanza. */
export function destinoGuardado(almacen) {
  let valor;
  try { valor = almacen.getItem(CLAVE_DESTINO); } catch { return ''; }
  if (typeof valor !== 'string') return '';
  return IDIOMAS_DESTINO.includes(valor) ? valor : '';
}

/* Guarda `destino` ('' = sin traducción, se borra la clave). Nunca lanza: sin
 * almacén se pierde el recuerdo, pero la letra sigue funcionando. */
export function guardarDestino(almacen, destino) {
  try {
    if (destino) almacen.setItem(CLAVE_DESTINO, String(destino));
    else if (typeof almacen.removeItem === 'function') almacen.removeItem(CLAVE_DESTINO);
    else almacen.setItem(CLAVE_DESTINO, '');
  } catch {
    // Cuota llena o datos del sitio bloqueados: se calla a propósito.
  }
}

/* Las líneas que se mandan al servidor: el texto `x` de cada línea de la
 * respuesta de /api/lyrics, en orden, '' si no tiene. */
export function lineasDeLetra(datos) {
  const lineas = datos && Array.isArray(datos.lineas) ? datos.lineas : [];
  return lineas.map((l) => (l && typeof l.x === 'string' ? l.x : ''));
}
