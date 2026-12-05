/* Qué discos de la biblioteca no suenan, y cuáles de ellos enseñar hoy.
 *
 * Se distinguen dos clases de olvido, porque no son lo mismo: las VÍRGENES no
 * han sonado nunca, y las CALLADAS sonaron y llevan tiempo sin hacerlo.
 *
 * Las vírgenes salen de la más vieja en casa a la más nueva, al revés que en
 * `favoritos.js`, donde «El fondo del cajón» las ordena por novedad porque allí
 * «son promesas, no ruinas». Aquí no vale: la estantería de ARRIBA del inicio
 * ya es «Añadido hace poco», y con ese mismo orden las dos enseñarían casi lo
 * mismo. Lo que no aporta la de arriba es justo lo contrario: lo que lleva más
 * tiempo en casa sin que nadie lo abra.
 *
 * Y sí hay sorteo, aunque el problema que se venía a arreglar fuese el azar. Lo
 * que se quita es que el azar decida QUÉ MERECE ENSEÑARSE; elegir unos cuantos
 * de entre los más olvidados sí puede sortearse, porque esos se han ganado el
 * sitio con un criterio. El número lo manda la estantería —doce de siempre, más
 * en ventanas anchas—, y la reserva de candidatos crece con él. Con la semilla
 * del día, además, la portada cambia una vez al día y no en cada recarga: el
 * mismo trato que «La sesión de hoy» de Favoritos, de donde viene el generador.
 *
 * Todo esto es lógica pura sobre `state.albums`: no toca `document`. */

import { state } from './store.js';

// ------------------------------------------------------------------ utilidades

/* Generador con semilla (mulberry32). Vive aquí, y no en `favoritos.js` donde
 * nació, porque ahora lo necesitan los dos y `views.js` no puede importar de
 * `favoritos.js` —`favoritos.js` ya importa de `views.js`—. */
export function mulberry32(a) {
  return () => {
    a |= 0; a = a + 0x6D2B79F5 | 0;
    let t = Math.imul(a ^ a >>> 15, 1 | a);
    t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t;
    return ((t ^ t >>> 14) >>> 0) / 4294967296;
  };
}

export function semillaHoy() {
  const d = new Date();
  return d.getFullYear() * 10000 + (d.getMonth() + 1) * 100 + d.getDate();
}

export function barajada(arr, rnd) {
  const a = [...arr];
  for (let i = a.length - 1; i > 0; i--) {
    const j = Math.floor(rnd() * (i + 1));
    [a[i], a[j]] = [a[j], a[i]];
  }
  return a;
}

// ---------------------------------------------------------- lógica de olvido

export function albumesOlvidados({ tope = 60 } = {}) {
  const virgenes = state.albums
    .filter(al => !(al.vc > 0))
    .sort((a, b) => (a.ad || 0) - (b.ad || 0) || (b._nt || 0) - (a._nt || 0))
    .slice(0, tope);

  const calladas = state.albums
    .filter(al => al.vc > 0 && al.lv)
    .sort((a, b) => (a.lv || 0) - (b.lv || 0))
    .slice(0, tope);

  return { virgenes, calladas };
}

/* Los `n` discos que enseña la estantería del inicio, alternando un virgen y
 * una callada para que se vean los dos estados. Si a quien le toca se le acaba
 * la reserva, tira el otro; cuando no queda ninguno, se devuelve lo que haya.
 * → [{ album, estado: 'virgen' | 'callada' }] */
export function elFondoDelArmario(n = 12, semilla = semillaHoy()) {
  const rnd = mulberry32(semilla);
  // La reserva crece con lo que pide la estantería: en ventanas anchas n pasa
  // de los sesenta de siempre.
  const { virgenes, calladas } = albumesOlvidados({ tope: Math.max(60, n) });
  const reserva = { virgen: barajada(virgenes, rnd), callada: barajada(calladas, rnd) };
  const sacados = { virgen: 0, callada: 0 };
  const quedan = (clase) => sacados[clase] < reserva[clase].length;

  const elegidos = [];
  let turno = 'virgen';
  while (elegidos.length < n) {
    const otro = turno === 'virgen' ? 'callada' : 'virgen';
    const clase = quedan(turno) ? turno : quedan(otro) ? otro : null;
    if (!clase) break;
    elegidos.push({ album: reserva[clase][sacados[clase]++], estado: clase });
    turno = otro;
  }
  return elegidos;
}
