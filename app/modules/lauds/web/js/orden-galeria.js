/* El orden elegido en Artistas y en Álbumes, guardado en este dispositivo.
 * Un valor que no esté en la lista cae al de serie, que es el primero. */

const ORDENES = {
  artistas: ['az', 'pistas', 'albumes', 'nuevo', 'fav'],
  albumes: ['nuevo', 'az', 'artista', 'anio', 'largo'],
};

export function leerOrdenGaleria(galeria) {
  let guardado = null;
  try { guardado = localStorage.getItem(`gb-orden-${galeria}`); } catch { /* ventana privada */ }
  const validos = ORDENES[galeria];
  return validos.includes(guardado) ? guardado : validos[0];
}

export function guardarOrdenGaleria(galeria, orden) {
  try { localStorage.setItem(`gb-orden-${galeria}`, orden); } catch { /* ventana privada */ }
}
