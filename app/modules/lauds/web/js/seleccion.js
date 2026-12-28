/* La decisión pura de qué filas quedan seleccionadas tras un clic.
 *
 * Sin DOM: recibe el estado de selección de UNA lista —sus índices y el ancla—
 * y los modificadores del clic, y devuelve el estado nuevo. Quién lo traduce a
 * elementos de `.pista` y quién enciende `.sel` es main.js; así la regla rara
 * de Mayús y Ctrl se prueba sin navegador.
 *
 * El ancla es el índice de la última fila pulsada, o -1 si no hay ninguna. Con
 * Mayús se selecciona el tramo entre el ancla y la fila pulsada, en cualquier
 * dirección; con Ctrl se suma o se quita la fila suelta. La selección que sale
 * siempre va ordenada de menor a mayor y sin repetidos, y el estado recibido
 * no se toca nunca.
 */

/** El estado de partida: nada seleccionado y sin ancla. */
export const SIN_SELECCION = Object.freeze({ seleccion: Object.freeze([]), ancla: -1 });

/**
 * @param {{ seleccion: number[], ancla: number }} estado
 *        índices de fila dentro de UNA lista; ancla = -1 si no hay
 * @param {number} indice  posición de la fila pulsada entre las `.pista` de su `.pistas`
 * @param {{ mayus?: boolean, ctrl?: boolean }} mods  ctrl = e.ctrlKey || e.metaKey
 * @returns {{ seleccion: number[], ancla: number }}
 *        estado nuevo (no muta el recibido); seleccion ordenada de menor a mayor, sin repetidos
 */
export function clicEnSeleccion(estado, indice, mods) {
  const ancla = estado.ancla;

  // 1. Mayús (con o sin Ctrl), con ancla ya puesta: el tramo entre las dos.
  if (mods.mayus && ancla >= 0) {
    const desde = Math.min(ancla, indice);
    const hasta = Math.max(ancla, indice);
    const seleccion = [];
    for (let i = desde; i <= hasta; i++) seleccion.push(i);
    return { seleccion, ancla };
  }

  // 2. Ctrl sin Mayús: la fila suelta entra o sale; el ancla pasa a ser ella.
  if (mods.ctrl) {
    const seleccion = estado.seleccion.filter((i) => i !== indice);
    if (seleccion.length === estado.seleccion.length) seleccion.push(indice);
    seleccion.sort((a, b) => a - b);
    return { seleccion, ancla: indice };
  }

  // 3. Sin modificadores, o Mayús sin ancla: una sola fila, y de ancla.
  return { seleccion: [indice], ancla: indice };
}
