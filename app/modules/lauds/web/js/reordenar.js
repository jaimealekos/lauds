/* La decisión pura de qué orden queda y qué movimientos hay que mandar al
 * servidor cuando se suelta un BLOQUE de filas dentro de una playlist.
 *
 * Sin DOM y sin red: recibe identidades (`ii`) y devuelve identidades, así que
 * el caso raro —un bloque NO contiguo, que es lo que deja Ctrl+clic— se prueba
 * sin navegador ni Plex. Quién traduce esto a elementos y a llamadas de red es
 * main.js.
 *
 * El servidor solo sabe mover UNA pista detrás de otra (`after`), así que un
 * bloque viaja encadenado: se mueve su primera pista al sitio y las demás, una a
 * una, detrás de la anterior —el `after` de cada movimiento es la que se acaba
 * de mover—, y el orden relativo se conserva solo.
 */

/**
 * Coloca un bloque de pistas en el hueco donde se suelta.
 *
 * @param {Array<string|number>} orden
 *        identidades (`ii`) en el orden actual, todas distintas: una playlist
 *        puede repetir una canción, pero no la identidad de una de sus filas.
 * @param {Array<string|number>} bloque
 *        identidades que viajan juntas, en su orden actual; pueden NO ser
 *        contiguas y su orden relativo no se toca.
 * @param {number} destino
 *        hueco de inserción sobre `orden`, de 0 a `orden.length`; con un bloque
 *        CONTIGUO, si cae dentro del tramo que ya ocupa (o pegado a él) no hay
 *        nada que mover; con las filas sueltas, el mismo hueco las reúne.
 * @returns {{ orden: Array, movimientos: Array<{item: *, after: *}> }}
 *        el orden final y la secuencia para el servidor; sin cambio,
 *        `movimientos` va vacío y `orden` es una copia.
 */
export function reordenarBloque(orden, bloque, destino) {
  if (!bloque.length) return { orden: orden.slice(), movimientos: [] };

  const posiciones = bloque.map((id) => orden.indexOf(id));
  const primera = Math.min(...posiciones);
  const ultima = Math.max(...posiciones);
  /* Soltar sobre el tramo que el bloque ya ocupa es no hacer nada SOLO si el
   * bloque es contiguo: ahí está donde caería. Si las filas van sueltas
   * —Ctrl+clic—, el mismo hueco sí mueve, porque al caer se reúnen. */
  if (ultima - primera + 1 === bloque.length && destino >= primera && destino <= ultima + 1) {
    return { orden: orden.slice(), movimientos: [] };
  }

  const antes = posiciones.filter((p) => p < destino).length;
  const dentro = new Set(bloque);
  const resto = orden.filter((id) => !dentro.has(id));
  const corte = destino - antes;
  const ordenFinal = [...resto.slice(0, corte), ...bloque, ...resto.slice(corte)];

  const movimientos = bloque.map((id, i) => ({
    item: id,
    // El primero va detrás de quien queda delante en el orden final —lo que
    // puede no ser ninguno, y entonces 0—; los demás, detrás del anterior.
    after: i === 0
      ? (ordenFinal.indexOf(id) === 0 ? 0 : ordenFinal[ordenFinal.indexOf(id) - 1])
      : bloque[i - 1],
  }));
  return { orden: ordenFinal, movimientos };
}

/**
 * La secuencia de movimientos SUELTOS que lleva `actual` hasta `objetivo`, los
 * dos con las mismas identidades. La usa el deshacer: devolver un bloque a su
 * sitio exacto no siempre es otro movimiento de bloque —si las filas se habían
 * seleccionado sueltas, quedaban separadas—, así que se recolocan las que hagan
 * falta, una a una, dentro del único paso de deshacer que ve el usuario.
 *
 * @param {Array<string|number>} actual   orden de partida
 * @param {Array<string|number>} objetivo orden al que se quiere llegar
 * @returns {Array<{item: *, after: *}>}
 */
export function movimientosDeOrdenar(actual, objetivo) {
  const lista = actual.slice();
  const movimientos = [];
  for (let i = 0; i < objetivo.length; i++) {
    if (lista[i] === objetivo[i]) continue;
    const de = lista.indexOf(objetivo[i]);
    if (de < 0) throw new Error('movimientosDeOrdenar: clave ausente ' + objetivo[i]);
    lista.splice(de, 1);
    lista.splice(i, 0, objetivo[i]);
    movimientos.push({ item: objetivo[i], after: i === 0 ? 0 : objetivo[i - 1] });
  }
  return movimientos;
}

/**
 * Comprueba que dos listas de nodos son LOS MISMOS, sin repetir: ni uno de más
 * ni uno de menos, y en cualquier orden. Devuelve los del objetivo tal cual,
 * que es el orden al que se quiere llegar. La usa quien recoloca filas en el
 * DOM para no dejar la lista a medias si los dos juegos no cuadran: eso es un
 * fallo de quien llama y lanza.
 *
 * @param {Array<*>} actual   elementos que hay
 * @param {Array<*>} objetivo elementos que se piden
 * @returns {Array<*>} los de `objetivo`
 */
export function comprobarMismosNodos(actual, objetivo) {
  const unicos = new Set(actual);
  if (actual.length !== objetivo.length) {
    throw new Error('comprobarMismosNodos: longitudes distintas');
  }
  if (unicos.size !== actual.length || new Set(objetivo).size !== objetivo.length) {
    throw new Error('comprobarMismosNodos: nodos repetidos');
  }
  for (const x of objetivo) {
    if (!unicos.has(x)) throw new Error('comprobarMismosNodos: nodo ausente ' + x);
  }
  return objetivo.slice();
}
