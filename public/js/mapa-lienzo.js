/* El lienzo del mapa de la biblioteca: pinta un fotograma con lo que decide
 * `mapa.js` (ventana visible, línea base, portadas, barras, subrayado, cursor
 * y marcador). No decide nada ni escucha nada: recibe la escena entera y la
 * pinta. Medidas y colores salen de los tokens `--mapa-*` de `app.css`.
 *
 * No toca `document` ni `window` al cargar, así que `herramientas/pruebas.js`
 * lo carga en Node con un contexto de mentira. Contrato:
 * `docs/modulos/mapa-lienzo.md`; geometría y orden de pintado:
 * `docs/modulos/mapa-grafico.md` §1.
 */

import { pxPorDisco, xDeDisco, detalle } from './mapa.js';

// Cada medida de `leerMedidas`, con su variable CSS (en px).
const TOKENS_DE_MEDIDA = {
  alto: '--mapa-alto',
  franja: '--mapa-franja',
  relleno: '--mapa-relleno',
  suelo: '--mapa-suelo',
  barrasMin: '--mapa-barras-min',
  ejeAlto: '--mapa-eje-alto',
  zoomAlto: '--mapa-zoom-alto',
  sangria: '--mapa-sangria',
  cursorMin: '--mapa-cursor-min',
  marcadorAncho: '--mapa-marcador-ancho',
  marcadorAlto: '--mapa-marcador-alto',
};

// Cada color de `leerPaleta`, con su variable CSS (hex o rgba literal).
const TOKENS_DE_COLOR = {
  sinSonar: '--mapa-sin-sonar',
  sonado: '--mapa-sonado',
  ventana: '--mapa-ventana',
  subrayado: '--mapa-subrayado',
  base: '--mapa-base',
  cursor: '--mapa-cursor',
  cursorFilete: '--mapa-cursor-filete',
  cursorMargen: '--mapa-cursor-margen',
  marcador: '--mapa-marcador',
  marcadorBorde: '--mapa-marcador-borde',
  portadaVacia: '--mapa-portada-vacia',
};

// Grosores fijos del dibujo, en px CSS: línea base, subrayado, márgenes y
// filete del cursor, marco de su portada y trazo del marcador.
const GROSOR_BASE = 1;
const GROSOR_SUBRAYADO = 2;
const GROSOR_MARGEN = 1;
const GROSOR_FILETE = 1;
const GROSOR_MARCO = 2;
const GROSOR_MARCADOR = 1;

const clamp = (v, min, max) => Math.min(max, Math.max(min, v));

// --- tokens ----------------------------------------------------------------

/* Los errores de estas dos funciones son fallos de programación (el CSS y el
 * JS no casan), nunca algo que haga quien usa lauds. */
export function leerMedidas(estilo) {
  const medidas = {};
  for (const [campo, nombre] of Object.entries(TOKENS_DE_MEDIDA)) {
    const valor = parseFloat(estilo.getPropertyValue(nombre));
    if (Number.isNaN(valor)) {
      throw new Error(`mapa-lienzo.js: falta la variable CSS ${nombre} en el :root de app.css, o no es una medida en px`);
    }
    medidas[campo] = valor;
  }
  return medidas;
}

export function leerPaleta(estilo) {
  const paleta = {};
  for (const [campo, nombre] of Object.entries(TOKENS_DE_COLOR)) {
    const valor = (estilo.getPropertyValue(nombre) ?? '').trim();
    if (!valor) {
      throw new Error(`mapa-lienzo.js: falta la variable CSS ${nombre} en el :root de app.css, o está vacía`);
    }
    paleta[campo] = valor;
  }
  return paleta;
}

// --- lienzo ----------------------------------------------------------------

/* Sin ancho o sin alto el lienzo está dentro de algo oculto (el fallo del 6 de
 * septiembre): no se pinta a ciegas. `width` y `height` se reasignan solo si
 * cambian, porque reasignarlos borra el lienzo y cuesta. */
export function prepararLienzo(lienzo, dpr) {
  if (!lienzo) return null;
  const ancho = lienzo.clientWidth;
  const alto = lienzo.clientHeight;
  if (!(ancho > 0) || !(alto > 0)) return null;
  const ctx = lienzo.getContext('2d');
  if (!ctx) return null;

  const fisicoAncho = Math.round(ancho * dpr);
  const fisicoAlto = Math.round(alto * dpr);
  if (lienzo.width !== fisicoAncho) lienzo.width = fisicoAncho;
  if (lienzo.height !== fisicoAlto) lienzo.height = fisicoAlto;
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  return { ctx, ancho, alto, dpr };
}

// --- fotograma -------------------------------------------------------------

/* Todo lo que el fotograma calcula una vez: medidas del lienzo, píxeles por
 * disco, detalle, lado de las portadas y base de las barras. */
function geometria(preparado, escena) {
  const { ancho: W, alto: H, dpr } = preparado;
  const { ventana, posiciones, pegada, medidas } = escena;
  const p = pxPorDisco(ventana, W);
  const d = detalle(p);
  const conPortadas = d.portadas && !pegada;
  const a = conPortadas ? d.alfa : 0;
  const l = Math.min(p - 1, H - medidas.suelo - medidas.barrasMin);
  // Desde 3 px por disco, al píxel físico para que el hueco de 1 px sea nítido.
  const redondear = d.barras ? (x) => Math.round(x * dpr) / dpr : (x) => x;
  return {
    W, H, p, a, l, conPortadas, redondear,
    anchoBarra: d.barras ? p - 1 : p,
    suelo: H - medidas.suelo,
    yb: H - medidas.suelo - (l + 1) * a,
    x: (i) => redondear(xDeDisco(posiciones ? posiciones[i] : i, ventana, W)),
  };
}

const seVe = (g, x) => x + g.p > 0 && x < g.W;

// Los índices de las columnas que se ven. Sin reorden, solo el tramo de la
// ventana; con reorden cualquiera puede estar en cualquier sitio.
function columnasVisibles(g, escena) {
  const total = escena.columnas.length;
  const desde = escena.posiciones ? 0 : Math.max(0, Math.floor(escena.ventana.inicio));
  const hasta = escena.posiciones ? total : Math.min(total, Math.ceil(escena.ventana.fin));
  const visibles = [];
  for (let i = desde; i < hasta; i++) if (seVe(g, g.x(i))) visibles.push(i);
  return visibles;
}

function rellenar(ctx, color, x, y, w, h) {
  ctx.fillStyle = color;
  ctx.fillRect(x, y, w, h);
}

// [x0, x1] del rango de la retícula recortado al lienzo, o null si está vacío.
function tramoDelRango(g, escena) {
  const { rango, ventana } = escena;
  if (!(rango.hasta > rango.desde)) return null;
  const xr = (i) => clamp(g.redondear(xDeDisco(i, ventana, g.W)), 0, g.W);
  return { x0: xr(rango.desde), x1: xr(rango.hasta) };
}

function pintarPortadas(ctx, g, escena, visibles) {
  ctx.globalAlpha = g.a;
  for (const i of visibles) {
    const px = g.redondear(g.x(i) + (g.anchoBarra - g.l) / 2);
    const imagen = escena.portada(i);
    if (imagen) ctx.drawImage(imagen, px, g.suelo - g.l, g.l, g.l);
    else rellenar(ctx, escena.paleta.portadaVacia, px, g.suelo - g.l, g.l, g.l);
  }
  ctx.globalAlpha = 1;
}

function pintarBarras(ctx, g, columnas, visibles) {
  for (const i of visibles) {
    const alto = columnas[i].alto * g.yb;
    rellenar(ctx, columnas[i].color, g.x(i), g.yb - alto, g.anchoBarra, alto);
  }
}

function pintarCursor(ctx, g, escena, i) {
  const { medidas, paleta } = escena;
  const x = g.x(i);
  const centro = x + g.anchoBarra / 2;
  const w = Math.max(medidas.cursorMin, g.anchoBarra);
  const xc = g.redondear(centro - w / 2);
  const alto = escena.columnas[i].alto * g.yb;
  const tope = g.yb - alto;

  rellenar(ctx, paleta.cursorMargen, xc - GROSOR_MARGEN, tope, GROSOR_MARGEN, alto);
  rellenar(ctx, paleta.cursorMargen, xc + w, tope, GROSOR_MARGEN, alto);
  rellenar(ctx, paleta.cursor, xc, tope, w, alto);
  rellenar(ctx, paleta.cursorFilete, g.redondear(centro - GROSOR_FILETE / 2), 0, GROSOR_FILETE, tope);

  if (!g.conPortadas) return;
  const px = g.redondear(x + (g.anchoBarra - g.l) / 2);
  const sangria = GROSOR_MARCO / 2;
  ctx.globalAlpha = g.a;
  ctx.strokeStyle = paleta.cursor;
  ctx.lineWidth = GROSOR_MARCO;
  ctx.strokeRect(px + sangria, g.suelo - g.l + sangria, g.l - GROSOR_MARCO, g.l - GROSOR_MARCO);
  ctx.globalAlpha = 1;
}

function pintarMarcador(ctx, g, escena, i) {
  const { medidas, paleta } = escena;
  const centro = g.x(i) + g.anchoBarra / 2;
  const media = medidas.marcadorAncho / 2;
  ctx.beginPath();
  ctx.moveTo(centro - media, g.H);
  ctx.lineTo(centro, g.H - medidas.marcadorAlto);
  ctx.lineTo(centro + media, g.H);
  ctx.closePath();
  ctx.fillStyle = paleta.marcador;
  ctx.fill();
  ctx.strokeStyle = paleta.marcadorBorde;
  ctx.lineWidth = GROSOR_MARCADOR;
  ctx.lineJoin = 'miter';
  ctx.stroke();
}

// Un índice de columna que existe y cae dentro del lienzo.
const indiceVisible = (g, escena, i) => i >= 0 && i < escena.columnas.length && seVe(g, g.x(i));

/* Borra y pinta, de atrás adelante, en el orden de `mapa-grafico` §1. No
 * valida la escena: la arma `mapa-vista`, y un campo que falte es un fallo de
 * programación que salta solo. */
export function dibujarFotograma(preparado, escena) {
  const { ctx } = preparado;
  const { paleta } = escena;
  const g = geometria(preparado, escena);
  const visibles = columnasVisibles(g, escena);
  const tramo = tramoDelRango(g, escena);

  ctx.clearRect(0, 0, g.W, g.H);
  if (tramo) rellenar(ctx, paleta.ventana, tramo.x0, 0, tramo.x1 - tramo.x0, g.suelo);
  rellenar(ctx, paleta.base, 0, g.H - GROSOR_BASE, g.W, GROSOR_BASE);
  if (g.conPortadas) pintarPortadas(ctx, g, escena, visibles);
  pintarBarras(ctx, g, escena.columnas, visibles);
  if (tramo) rellenar(ctx, paleta.subrayado, tramo.x0, g.H - GROSOR_SUBRAYADO, tramo.x1 - tramo.x0, GROSOR_SUBRAYADO);
  if (indiceVisible(g, escena, escena.cursor)) pintarCursor(ctx, g, escena, escena.cursor);
  if (indiceVisible(g, escena, escena.marcador)) pintarMarcador(ctx, g, escena, escena.marcador);
}
