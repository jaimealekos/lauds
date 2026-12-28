/* El orden de los grupos del Inicio, sin DOM ni red.
 *
 * Hay cuatro grupos fijos —dos de módulo, Podcasts y Radio, que pueden no estar
 * en pantalla, y dos de la biblioteca—. Lo guardado puede venir incompleto o
 * roto de una instalación vieja: aquí se limpia y se completa, y se decide qué
 * orden queda al soltar un grupo encima de otro. Quien mueve los envoltorios y
 * guarda es inicio-arrastre.js.
 */

export const GRUPOS_INICIO = [
  { id: 'podcasts', modulo: true },
  { id: 'recientes', modulo: false },
  { id: 'radio', modulo: true },
  { id: 'armario', modulo: false },
];

const IDS = GRUPOS_INICIO.map((g) => g.id);

/* Un orden guardado, limpio y completo. Lo desconocido y lo repetido se van (gana
 * la primera aparición); lo que falta entra detrás, primero los grupos fijos y
 * después los de módulo, cada bloque en el orden de GRUPOS_INICIO. */
export function ordenCompleto(guardado) {
  const lista = Array.isArray(guardado) ? guardado : [];
  const vistos = new Set();
  const salida = [];
  for (const id of lista) {
    if (IDS.includes(id) && !vistos.has(id)) {
      vistos.add(id);
      salida.push(id);
    }
  }
  /* Sin nada guardado, el orden es el de siempre, no «los fijos primero»: una
   * lista vacía es el estado de reposo, y completarla es no cambiar nada. */
  if (!lista.length) return GRUPOS_INICIO.map((g) => g.id);
  for (const grupo of GRUPOS_INICIO) {
    if (!grupo.modulo && !vistos.has(grupo.id)) {
      vistos.add(grupo.id);
      salida.push(grupo.id);
    }
  }
  for (const grupo of GRUPOS_INICIO) {
    if (grupo.modulo && !vistos.has(grupo.id)) {
      vistos.add(grupo.id);
      salida.push(grupo.id);
    }
  }
  return salida;
}

/* El orden completo tras soltar `id` delante de `antesDe` (null = al final de
 * los visibles). Solo cambian los puestos que ocupan los visibles en `completo`;
 * los grupos que no están en pantalla se quedan donde estaban. */
export function ordenTrasSoltar(completo, visibles, id, antesDe) {
  const base = Array.isArray(completo) ? completo.slice() : [];
  const enPantalla = Array.isArray(visibles) ? visibles.slice() : [];
  const visiblesOrden = enPantalla.filter((v) => base.includes(v));
  if (!visiblesOrden.includes(id)) return base;

  const nuevoVisible = visiblesOrden.filter((v) => v !== id);
  const posicion = antesDe == null ? -1 : nuevoVisible.indexOf(antesDe);
  if (posicion === -1) nuevoVisible.push(id);
  else nuevoVisible.splice(posicion, 0, id);

  if (nuevoVisible.every((v, i) => v === visiblesOrden[i])) return base;

  const puestos = [];
  base.forEach((v, i) => { if (visiblesOrden.includes(v)) puestos.push(i); });
  puestos.forEach((puesto, i) => { base[puesto] = nuevoVisible[i]; });
  return base;
}
