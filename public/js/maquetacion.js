/* La maquetación que sigue al ancho de la ventana: la parte que se puede
 * probar sin navegador.
 *
 * La regla de fondo está en el CSS: `.vista-in` no tiene ancho máximo y las
 * retículas son `repeat(auto-fill, minmax(var(--tam-tarjeta), 1fr))`, así que
 * al cambiar el ancho de la ventana —a mano, maximizada o en pantalla
 * completa— el navegador recoloca las tarjetas solo, sin recargar. Lo que
 * queda para JavaScript son dos decisiones que dependen de MEDIR el DOM, y
 * aquí están separadas de la medida para poder ejecutarlas en Node:
 *
 *   - `contarColumnas`: cuántas columnas ha creado de verdad el `auto-fill`,
 *     leído del `grid-template-columns` ya resuelto. main.js lo usa para que
 *     las estanterías del Inicio salgan con las filas completas.
 *   - `faltaPorLlenar`: si hay que pintar otra tanda de una retícula grande
 *     (Álbumes, Artistas, Explorador). Con más ancho caben más tarjetas por
 *     fila, la misma tanda ocupa menos alto, y sin esta cuenta una pantalla
 *     ancha se quedaba con sesenta discos y sin barra de scroll con la que
 *     pedir el resto.
 */

/* Cuando quedan menos de estos píxeles por debajo de lo visible se pide la
 * tanda siguiente: una pantalla de margen, más o menos, para que quien baja
 * no llegue nunca al final. */
export const MARGEN_TANDA = 700;

/* Cuánta reserva de tarjetas pintadas hay que dejar por debajo de lo visible:
 * nunca menos que el margen de siempre, y al menos una pantalla entera. El
 * recolocado de un ensanchado puede quitarle a la página la mitad de su alto de
 * una vez —una fila de dieciocho tarjetas en ultrapanorámica pasa a media fila—,
 * y una pantalla de tarjetas YA PINTADAS es lo que absorbe ese hueco sin que se
 * vea vacío mientras llega la tanda siguiente. Sin medida útil (`alto` no
 * finito o <= 0, la vista todavía no está en pantalla) no hay pantalla que
 * reservar: queda el margen de siempre. */
export function margenDeReserva(alto) {
  return Number.isFinite(alto) && alto > 0 ? Math.max(MARGEN_TANDA, alto) : MARGEN_TANDA;
}

/* Cuenta las columnas de un `grid-template-columns` YA RESUELTO, que es una
 * medida por columna creada («158px 158px 158px»). Devuelve 0 cuando todavía
 * no se sabe: antes de que la rejilla tenga ancho el navegador contesta
 * `none`, y una rejilla que no está pintada devuelve la regla sin resolver
 * («repeat(auto-fill, …)»), que no son columnas. Ese 0 no es «cero columnas»
 * sino «reintenta», y quien llama lo trata así. */
export function contarColumnas(plantilla) {
  const pistas = String(plantilla ?? '').trim().split(/\s+/).filter(Boolean);
  if (!pistas.length || !pistas.every((p) => /^\d+(\.\d+)?px$/.test(p))) return 0;
  return pistas.length;
}

/* Si hace falta pintar otra tanda: cuando lo que queda por debajo de lo
 * visible no llega al margen. Sin medida (`alto` 0: la vista todavía no está
 * en pantalla) contesta que no, porque pintar a ciegas sería pintar la
 * biblioteca entera de golpe. `scrollTop` es lo bajado, `alto` lo visible y
 * `altoTotal` todo el contenido; los tres en píxeles, como los da el DOM. */
export function faltaPorLlenar({ scrollTop, alto, altoTotal }, margen = MARGEN_TANDA) {
  if (!(alto > 0)) return false;
  return altoTotal - (scrollTop + alto) <= margen;
}

/* Cuánto hay que sumarle al `scrollTop` para que lo que se está mirando no
 * salte cuando una región de la página cambia de alto: al meter o sacar filas
 * de la lista de favoritas de una carpeta, todo lo que viene por debajo se
 * desplaza.
 *
 * Solo hay algo que compensar si la región empieza POR ENCIMA de lo visible
 * (`topeRegion <= scrollTop`): entonces lo de abajo se ha movido con ella y el
 * mismo desplazamiento lo devuelve a su sitio. Si la región se ve, que crezca
 * a la vista es justo lo que se espera, y devolver 0 deja el scroll quieto.
 * Sin medida útil —la vista todavía no está en pantalla— tampoco se toca: un
 * `scrollTop` inventado salta más que no hacer nada. `delta` es la variación
 * de alto de la región y puede ser negativa; si tampoco es finito se contesta
 * 0, porque sumarle un `NaN` al `scrollTop` lo manda a cero, que es justo el
 * salto que esta función viene a evitar. */
export function ajusteDeScroll(scrollTop, topeRegion, delta) {
  if (!Number.isFinite(scrollTop) || !Number.isFinite(topeRegion) || !Number.isFinite(delta)) return 0;
  return topeRegion <= scrollTop ? delta : 0;
}

/* El ancho del carril —la columna de la izquierda— que el tirador ensancha o
 * encoge (tarea 47). Son constantes con nombre para que la horquilla viva en un
 * solo sitio: el carril nunca baja de 180 px ni pasa de 480, y el doble clic lo
 * devuelve a 236, que es el ancho de serie. Se aplica sobre `--rail`, la
 * columna del armazón, así que el contenido gana o cede exactamente lo mismo. */
export const ANCHO_RAIL_MIN = 180;
export const ANCHO_RAIL_MAX = 480;
export const ANCHO_RAIL_DEF = 236;
export const PASO_RAIL = 16;

/* El ancho metido en la horquilla, redondeado a píxeles. Un valor que no sea un
 * número cae al de serie: es lo que evita que un `localStorage` manipulado deje
 * el carril en un ancho imposible. */
export function limitarAnchoRail(px) {
  if (!Number.isFinite(px)) return ANCHO_RAIL_DEF;
  return Math.round(Math.min(ANCHO_RAIL_MAX, Math.max(ANCHO_RAIL_MIN, px)));
}

/* El ancho al pulsar una flecha con el tirador enfocado: 16 px por pulsación,
 * sin salirse de la horquilla. Devuelve `null` si la tecla no toca el ancho,
 * para que quien llama no tenga que conocer las flechas. */
export function anchoRailConTecla(ancho, tecla, paso = PASO_RAIL) {
  const base = limitarAnchoRail(ancho);
  if (tecla === 'ArrowLeft') return Math.max(ANCHO_RAIL_MIN, base - paso);
  if (tecla === 'ArrowRight') return Math.min(ANCHO_RAIL_MAX, base + paso);
  return null;
}
