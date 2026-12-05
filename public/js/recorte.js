/* El paso «Encuadre» de la carátula: elegir qué cuadrado de una imagen no
 * cuadrada se usa como carátula.
 *
 * Toda la geometría vive aquí como funciones PURAS sobre un modelo en píxeles
 * de la imagen —`{ x, y, c }`: esquina superior izquierda y lado del cuadro—,
 * para poder probarla sin navegador. El dibujo (el marco, los tiradores, la
 * vista previa) y los gestos los lleva editor.js; el recorte final lo hace el
 * `canvas` del navegador en `recortar`.
 */

/* Lado máximo del recorte que se sube: ni 4K de carátula hace falta. */
export const RECORTE_LADO_MAX = 1600;
/* Calidad del JPEG de salida (el PNG de un original PNG va sin pérdida). */
export const RECORTE_CALIDAD = 0.92;
/* Nunca menos de esto en píxeles de imagen, aunque el hueco en pantalla dé
 * para menos: por debajo, la carátula de la cabecera se ve de barro. */
export const RECORTE_MIN_IMAGEN = 256;
/* Hasta un 1 % de diferencia cuenta como cuadrada (no pedir encuadre por un
 * píxel). */
export const RECORTE_TOLERANCIA = 0.01;

/* Velocidad de la rueda: el deltaY por esto es el exponente del factor. Más
 * grande, más rápido. */
const VELOCIDAD_RUEDA = 0.0015;
/* Cuánto mueve una flecha: el 1 % del lado menor de la imagen. */
const PASO_TECLADO = 0.01;
/* Y Mayús, diez veces eso. */
const PASO_TECLADO_MAYUS = 10;
/* Cuánto agranda (o encoge) cada pulsación de `+` / `−`. */
const FACTOR_TECLA = 1.05;

/* ¿La imagen es cuadrada dentro de la tolerancia? */
export function esCuadrada(w, h) {
  if (!w || !h) return false;
  return Math.abs(w - h) / Math.max(w, h) <= RECORTE_TOLERANCIA;
}

function acotar(n, min, max) {
  return Math.min(max, Math.max(min, n));
}

/* Encuadre inicial: el centrado de siempre, con el lado completo. */
export function encuadreInicial(w, h) {
  const c = Math.min(w, h);
  return { x: Math.round((w - c) / 2), y: Math.round((h - c) / 2), c };
}

/* Lado mínimo del cuadro en píxeles de imagen: nunca menos de 256 ni menos de
 * `minCss` en pantalla (72, 88 con dedo). Con `s` = escala de la imagen a la
 * escena. Si la imagen es tan alargada que ni eso cabe, el mínimo es el lado
 * máximo y el cuadro queda fijo: solo se mueve. */
export function ladoMinimo(w, h, s, minCss) {
  const max = Math.min(w, h);
  const minimo = Math.max(RECORTE_MIN_IMAGEN, Math.ceil(minCss / s));
  return Math.min(max, minimo);
}

/* Acota el cuadro: lado entre mínimo y máximo, y siempre dentro de la imagen.
 * Al agrandar contra un borde, desplaza el cuadro hacia dentro en vez de
 * pararlo. */
export function limitar(enc, w, h, s, minCss) {
  const max = Math.min(w, h);
  const min = ladoMinimo(w, h, s, minCss);
  const c = acotar(Math.round(enc.c), Math.min(min, max), max);
  const x = acotar(Math.round(enc.x), 0, w - c);
  const y = acotar(Math.round(enc.y), 0, h - c);
  return { x, y, c };
}

/* Mueve el cuadro en píxeles de imagen. */
export function mover(enc, dx, dy, w, h, s, minCss) {
  return limitar({ x: enc.x + dx, y: enc.y + dy, c: enc.c }, w, h, s, minCss);
}

/* Escala el cuadro por `factor`. Sin `centro`, mantiene el centro donde está
 * (rueda y teclas + −); con `centro` en píxeles de imagen, deja ese punto
 * quieto (zoom alrededor de un punto, y el pellizco pasa su punto medio). */
export function escalar(enc, factor, w, h, s, minCss, centro) {
  const cx = centro ? centro.x : enc.x + enc.c / 2;
  const cy = centro ? centro.y : enc.y + enc.c / 2;
  const nc = enc.c * factor;
  const fx = (cx - enc.x) / enc.c;
  const fy = (cy - enc.y) / enc.c;
  return limitar({ x: cx - fx * nc, y: cy - fy * nc, c: nc }, w, h, s, minCss);
}

/* La rueda: arriba agranda y abajo encoge, la misma dirección que «+» (deltaMode
 * 1, líneas, se multiplica por 16 como el navegador). */
export function rueda(enc, deltaY, deltaMode, w, h, s, minCss) {
  const dy = deltaMode === 1 ? deltaY * 16 : deltaY;
  return escalar(enc, Math.exp(-dy * VELOCIDAD_RUEDA), w, h, s, minCss);
}

/* Cuánto mueve una flecha: el 1 % del lado menor, nunca menos de 1 px. Mayús,
 * diez veces eso. */
export function pasoTeclado(w, h, mayus) {
  return Math.max(1, Math.round(Math.min(w, h) * PASO_TECLADO)) * (mayus ? PASO_TECLADO_MAYUS : 1);
}

/* Mueve el cuadro con una flecha; otra tecla devuelve el mismo encuadre. */
export function teclaMover(enc, tecla, w, h, s, minCss, mayus) {
  const p = pasoTeclado(w, h, mayus);
  switch (tecla) {
    case 'ArrowLeft': return mover(enc, -p, 0, w, h, s, minCss);
    case 'ArrowRight': return mover(enc, p, 0, w, h, s, minCss);
    case 'ArrowUp': return mover(enc, 0, -p, w, h, s, minCss);
    case 'ArrowDown': return mover(enc, 0, p, w, h, s, minCss);
    default: return enc;
  }
}

/* Agranda o encoge con `+` / `−`, centro fijo. `signo` > 0 agranda. */
export function teclaEscalar(enc, signo, w, h, s, minCss) {
  return escalar(enc, signo > 0 ? FACTOR_TECLA : 1 / FACTOR_TECLA, w, h, s, minCss);
}

/* La imagen encajada en la escena: `s` y el tamaño en pantalla. Se recalcula al
 * cambiar el tamaño de la ventana. */
export function escena(w, h, ladoCss) {
  const s = Math.min(ladoCss / w, ladoCss / h);
  return { s, ancho: Math.round(w * s), alto: Math.round(h * s) };
}

/* Cuántos píxeles mide el lado que se sube (nunca más de RECORTE_LADO_MAX). */
export function ladoRecorte(c, ladoMax = RECORTE_LADO_MAX) {
  return Math.min(c, ladoMax);
}

/* El recorte de verdad, con el `canvas` del navegador. No es puro —toca
 * `document`—, por eso no se prueba aquí. PNG si el original era PNG
 * (conserva transparencias), JPEG de calidad alta en lo demás. */
export function recortar(imagen, enc, { png = false, ladoMax = RECORTE_LADO_MAX } = {}) {
  const lado = ladoRecorte(enc.c, ladoMax);
  const lienzo = document.createElement('canvas');
  lienzo.width = lado;
  lienzo.height = lado;
  const ctx = lienzo.getContext('2d');
  ctx.imageSmoothingEnabled = true;
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(imagen, enc.x, enc.y, enc.c, enc.c, 0, 0, lado, lado);
  return new Promise((resolver, rechazar) => {
    lienzo.toBlob((blob) => {
      if (!blob) { rechazar(new Error('toBlob')); return; }
      resolver(blob);
    }, png ? 'image/png' : 'image/jpeg', png ? undefined : RECORTE_CALIDAD);
  });
}
