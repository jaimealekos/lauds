/* Búsquedas recientes del buscador: las últimas veces que se buscó algo,
 * guardadas en `localStorage` para que sigan ahí entre visitas.
 *
 * El buscador lanza una búsqueda a cada tecla, así que la lista no se puede
 * llenar desde el `input` —«r», «ro», «roc»…—: se anota cuando la búsqueda se
 * da por hecha (Intro, elegir una entrada o salir de `#/buscar` hacia un
 * resultado). Este módulo es lógica pura y persistencia: no toca `document` ni
 * `localStorage` salvo por el `almacen` que le pasa quien llama, y por eso
 * `herramientas/pruebas.js` lo carga y lo prueba sin navegador.
 */

import { norm } from './fmt.js';

// Cuántas se recuerdan. La más reciente, primero.
export const MAX_BUSQUEDAS = 5;

// La misma clave con prefijo `gb-` que el resto de la aplicación.
const CLAVE = 'gb-busquedas';

/* La forma de comparar dos búsquedas: sin mayúsculas, sin acentos y con los
 * espacios interiores colapsados, de modo que «  Rock  » y «rock» sean la
 * misma. `norm` de fmt.js ya baja a minúsculas y quita diacríticos; aquí se
 * rematan los espacios. */
function comparable(valor) {
  return norm(String(valor == null ? '' : valor)).trim().replace(/\s+/g, ' ');
}

/* Anota una búsqueda y devuelve la lista nueva (no muta la que llega). El texto
 * se recorta; si queda vacío no se anota. Si ya estaba —comparando sin
 * mayúsculas ni acentos— se quita la vieja y la nueva sube arriba con su grafía
 * actual. Nunca pasa de MAX_BUSQUEDAS. */
export function anotar(lista, texto) {
  const valor = String(texto == null ? '' : texto).trim();
  if (!valor) return lista.slice();
  const clave = comparable(valor);
  const sinVieja = lista.filter((x) => comparable(x) !== clave);
  return [valor, ...sinVieja].slice(0, MAX_BUSQUEDAS);
}

// Quita una entrada con la misma comparación que `anotar`. Devuelve lista nueva.
export function quitar(lista, texto) {
  const clave = comparable(texto);
  return lista.filter((x) => comparable(x) !== clave);
}

/* Las entradas que contienen el texto, sin distinguir mayúsculas ni acentos,
 * con la misma comparación que `anotar` (espacios colapsados incluidos). Con
 * la consulta vacía salen todas, en su orden; si no casa ninguna, [].
 * Devuelve una lista nueva y no muta la que llega. */
export function filtrar(lista, texto) {
  const consulta = comparable(texto);
  if (!consulta) return lista.slice();
  return lista.filter((x) => comparable(x).includes(consulta));
}

/* Lee la lista guardada. Nunca lanza: un JSON roto, algo que no sea un array o
 * elementos que no sean cadenas se descartan y queda lo válido, como mucho
 * MAX_BUSQUEDAS. Sin almacén que responda tampoco hay lista. */
export function leer(almacen) {
  let bruto;
  try { bruto = almacen.getItem(CLAVE); } catch { return []; }
  if (typeof bruto !== 'string') return [];
  let datos;
  try { datos = JSON.parse(bruto); } catch { return []; }
  if (!Array.isArray(datos)) return [];
  return datos.filter((x) => typeof x === 'string').slice(0, MAX_BUSQUEDAS);
}

/* Guarda la lista. Si `setItem` falla —cuota o acceso denegado, típico en una
 * ventana privada— se traga el error y se avisa por consola: la lista sigue
 * viva en memoria y no se rompe nada. */
export function guardar(almacen, lista) {
  try {
    almacen.setItem(CLAVE, JSON.stringify(lista));
  } catch (err) {
    console.warn('gb-busquedas: setItem ha fallado', err);
  }
}
