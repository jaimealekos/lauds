/* Modo podcast del motor, en lógica pura: el estado que comparten engine.js y la
 * barra, y los cálculos que no dependen del DOM —cuándo un episodio cuenta como
 * escuchado, cuál es el siguiente de la cola y a dónde lleva un salto—. Sin DOM,
 * sin red y sin `localStorage`, siguiendo el patrón de radio-motor.js.
 *
 * Firmas puras:
 *   esEscuchado(pos, duracion)         >= 95 % de la duración
 *   siguienteDeCola(cola, eid)         el siguiente id, o null al final
 *   calcularSalto(t, delta, duracion)  recortado a [0, duración]
 *
 * engine.js pone el resto (audio, servidor y Media Session) y reexporta `podcast`
 * junto a `radio`, para que la barra los lea desde el motor como `player`.
 */

/* Desde este tanto por uno cuenta como escuchado. El mismo valor que usa
 * podcasts-puro.js para el estado visible. */
export const UMBRAL_ESCUCHADO = 0.95;

/* Las velocidades del menú de la barra (0,8×–2×), el paso de los saltos y las
 * cadencias del guardado de posición y del tiempo escuchado, todas con nombre
 * para no dejarlas sueltas por el motor. */
export const VELOCIDADES = [0.8, 1, 1.1, 1.25, 1.5, 1.75, 2];
export const SALTO_ATRAS = 15;
export const SALTO_ADELANTE = 30;
export const INTERVALO_POSICION_MS = 15000;
export const INTERVALO_TIEMPO_MS = 60000;
// Espera tras el último salto (J/L, capítulo) antes de guardar la posición.
export const ESPERA_GUARDAR_SALTO_MS = 2000;

/* El estado del modo podcast. `episodio` es el objeto del servidor en curso (con
 * `podcastTitulo`), `cola` son ids en orden y `capitulos` la lista del servidor
 * `[{t, titulo, …}]`. `pos`/`dur` en segundos; `desde` en ms para el tiempo
 * escuchado; `escuchadoEnviado` evita mandar el escuchado más de una vez. */
export const podcast = {
  activa: false,
  episodio: null,
  podcastTitulo: '',
  podcastId: '',
  cola: [],
  capitulos: [],
  velocidad: 1,
  realce: false,
  sonando: false,
  conexion: 'parada',   // 'conectando' | 'sonando' | 'parada'
  pos: 0,
  dur: 0,
  desde: 0,
  escuchadoEnviado: false,
};

/* ¿Cuenta el episodio como escuchado con esta posición? Sin duración conocida
 * no se puede decidir, así que no. Pura. */
export function esEscuchado(pos, duracion) {
  const d = Number(duracion) || 0;
  if (!(d > 0)) return false;
  return (Number(pos) || 0) / d >= UMBRAL_ESCUCHADO;
}

/* El episodio que va después de `eid` en la cola. En podcast, al acabar la cola
 * se para (arquitectura): por eso el último devuelve null y no da la vuelta,
 * al contrario que `vecina` de radio-motor.js. Si `eid` no está, null. Pura. */
export function siguienteDeCola(cola, eid) {
  const lista = Array.isArray(cola) ? cola : [];
  const i = lista.indexOf(eid);
  if (i < 0 || i + 1 >= lista.length) return null;
  return lista[i + 1];
}

/* El segundo al que lleva un salto relativo: nunca por debajo de 0 ni por encima
 * de la duración (si se conoce). Pura. */
export function calcularSalto(t, delta, duracion) {
  const d = Number(duracion) || 0;
  let destino = (Number(t) || 0) + (Number(delta) || 0);
  if (destino < 0) destino = 0;
  if (d > 0 && destino > d) destino = d;
  return destino;
}
