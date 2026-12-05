/* Decisión pura de cuándo el navegador tiene que volver a pedir el índice.
 *
 * El servidor publica en `builtAt` la marca de la última RECONSTRUCCIÓN del
 * índice (no la de los parches de notas o escuchas, que el navegador ya aplica
 * por su cuenta). Compararla con la que trae el índice cargado evita descargar
 * nada mientras no haya cambiado. Sin DOM ni red: se prueba sin navegador.
 */

// Cada cuánto se pregunta por la versión mientras la página está visible.
export const INTERVALO_VERSION_MS = 30 * 1000;

// La marca de reconstrucción del índice, o null si no hay o no es un número.
export function builtAtDe(payload) {
  const valor = payload && payload.builtAt;
  return typeof valor === 'number' && valor > 0 ? valor : null;
}

/* True solo cuando la marca remota es válida y distinta de la conocida. Una
 * respuesta sin marca no invalida el índice que ya se tiene. */
export function esVersionNueva(remota, conocida) {
  return remota != null && remota !== conocida;
}

/* Una sola bajada del índice a la vez. La usan el sondeo de versión, el
 * reindexado manual y el de Soulseek: sin ella, dos caminos podían pedir los
 * mismos 1,9 MB y repintar dos veces. Quien llega mientras hay una en marcha
 * recibe undefined y se queda con la que ya está en camino. */
let indiceEnCamino = false;

export function conIndiceEnCamino(tarea) {
  if (indiceEnCamino) return Promise.resolve(undefined);
  indiceEnCamino = true;
  return Promise.resolve()
    .then(tarea)
    .finally(() => { indiceEnCamino = false; });
}
