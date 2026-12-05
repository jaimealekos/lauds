'use strict';
/* Genera la ilustración de la casete de «Acerca de». Determinista: misma
 * semilla, mismo SVG. Uso: node herramientas/casete-acerca.js [salida.svg];
 * sin salida escribe en public/img/acerca-casete.svg, que es donde la sirve la
 * página. */
const fs = require('fs');
const path = require('path');

let semilla = 0x1a0d5;
function rnd() {
  semilla |= 0; semilla = semilla + 0x6D2B79F5 | 0;
  let t = Math.imul(semilla ^ semilla >>> 15, 1 | semilla);
  t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t;
  return ((t ^ t >>> 14) >>> 0) / 4294967296;
}
const R = (a, b) => a + (b - a) * rnd();
/* Corre fn con otra semilla y deja la principal como estaba: lo que solo se ve
 * animado (la cinta que falta por bobinar) no mueve el resto del dibujo. */
function conSemilla(s, fn) {
  const guardada = semilla;
  semilla = s;
  try { return fn(); } finally { semilla = guardada; }
}
function f(n, dec = 1) {
  const k = 10 ** dec;
  let v = Math.round(n * k) / k;
  if (Object.is(v, -0)) v = 0;
  return String(v).replace(/^(-?)0\./, '$1.');
}
const P = (x, y) => `${f(x)} ${f(y)}`;
const rad = (g) => g * Math.PI / 180;
const clamp = (v, a = 0, b = 1) => Math.max(a, Math.min(b, v));

// ---------------------------------------------------------------- geometría
// Logo (128×128) ×6, desplazado: X = 34 + (x−13)·6, Y = 32 + (y−26)·6.
const CASCO = { x: 34, y: 32, w: 612, h: 456, r: 42 };
const COSTURA = { x: 43, y: 41, w: 594, h: 438, r: 33 };
const ETIQ = { x: 106, y: 52, w: 468, h: 148, r: 7 };
const VENT = { x: 112, y: 212, w: 456, h: 174, r: 24 };
const CRISTAL = { x: 117, y: 217, w: 446, h: 164, r: 19 };
const IZQ = { cx: 232, cy: 299, r: 63.6 };
const DER = { cx: 448, cy: 299, r: 44.4 };
const BOBINA = 40;
// Animación: radio de un rollo vacío (la cola) y del lleno; la cinta se conserva
// (r_izq² + r_der² es constante), así que el lleno sale de los dos rollos dibujados.
const RADIO_VACIO = 41.2;
const RADIO_LLENO = Math.sqrt(IZQ.r ** 2 + DER.r ** 2 - RADIO_VACIO ** 2);
const HUECOS = [
  { x: 178, y: 422, w: 66, h: 54, r: 9 },
  { x: 286, y: 422, w: 108, h: 54, r: 9 },
  { x: 436, y: 422, w: 66, h: 54, r: 9 },
];
const TORNILLOS = [[88, 80, 12], [592, 80, 57], [88, 440, 33], [592, 440, 81]];
const RODILLOS = [{ cx: 138, cy: 362, r: 9 }, { cx: 542, cy: 362, r: 9 }];
const CINTA_Y = 463;
// muescas de protección contra grabación, en el canto superior (la izquierda, rota)
const MUESCAS = [{ x: 150, y: 33.4, w: 26, h: 6.2, r: 1 }, { x: 504, y: 33.4, w: 26, h: 6.2, r: 1 }];
// cajas de los textos en relieve: el punteado del plástico las respeta
const CAJAS_RELIEVE = [
  { x: 69, y: 130, w: 14, h: 70, r: 0 }, { x: 597, y: 130, w: 15, h: 70, r: 0 },
  { x: 116, y: 392, w: 104, h: 11, r: 0 }, { x: 460, y: 392, w: 104, h: 11, r: 0 },
  { x: 290, y: 394, w: 100, h: 8, r: 0 }, { x: 59, y: 197, w: 19, h: 17, r: 0 },
  { x: 603, y: 198, w: 18, h: 17, r: 0 },
];

function enRect(px, py, q, m = 0) {
  const x = q.x - m, y = q.y - m, w = q.w + 2 * m, h = q.h + 2 * m, r = Math.max(0, q.r + m);
  if (px < x || px > x + w || py < y || py > y + h) return false;
  const cx = clamp(px, x + r, x + w - r), cy = clamp(py, y + r, y + h - r);
  return (px - cx) ** 2 + (py - cy) ** 2 <= r * r;
}
const enCirc = (px, py, cx, cy, r) => (px - cx) ** 2 + (py - cy) ** 2 <= r * r;
function rrect(q) {
  const { x, y, w, h, r } = q;
  return `M${P(x + r, y)}H${f(x + w - r)}A${f(r)} ${f(r)} 0 0 1 ${P(x + w, y + r)}V${f(y + h - r)}A${f(r)} ${f(r)} 0 0 1 ${P(x + w - r, y + h)}H${f(x + r)}A${f(r)} ${f(r)} 0 0 1 ${P(x, y + h - r)}V${f(y + r)}A${f(r)} ${f(r)} 0 0 1 ${P(x + r, y)}Z`;
}
// Arco de a0 a a1 grados en el sentido de las agujas; dec: decimales de las cifras.
function arco(cx, cy, r, a0, a1, dec = 1) {
  const x0 = cx + r * Math.cos(rad(a0)), y0 = cy + r * Math.sin(rad(a0));
  const x1 = cx + r * Math.cos(rad(a1)), y1 = cy + r * Math.sin(rad(a1));
  const grande = ((a1 - a0) % 360 + 360) % 360 > 180 ? 1 : 0;
  const n = (v) => f(v, dec);
  return `M${n(x0)} ${n(y0)}A${n(r)} ${n(r)} 0 ${grande} 1 ${n(x1)} ${n(y1)}`;
}
const circ = (cx, cy, r, extra = '') => `<circle cx="${f(cx)}" cy="${f(cy)}" r="${f(r)}"${extra}/>`;
const camino = (d, extra = '') => (d ? `<path d="${d}"${extra}/>` : '');
const linea = (x1, y1, x2, y2) => `M${P(x1, y1)}L${P(x2, y2)}`;
// Longitud de un camino absoluto de M, L, Q y C (los trazos del rotulador), muestreando las curvas.
function longitud(d) {
  const toks = d.match(/[MLQC]|-?[\d.]+/g);
  let total = 0, x = 0, y = 0, cmd = 'M';
  for (let i = 0; i < toks.length;) {
    if (/[MLQC]/.test(toks[i])) { cmd = toks[i++]; continue; }
    const n = { M: 1, L: 1, Q: 2, C: 3 }[cmd];
    const pts = [[x, y]];
    for (let k = 0; k < n; k++, i += 2) pts.push([+toks[i], +toks[i + 1]]);
    if (cmd !== 'M') {
      let [px, py] = pts[0];
      for (let s = 1; s <= 24; s++) {
        let q = pts.map((p) => p.slice());
        for (let g = q.length - 1; g > 0; g--) for (let j = 0; j < g; j++) q[j] = [q[j][0] + (q[j + 1][0] - q[j][0]) * s / 24, q[j][1] + (q[j + 1][1] - q[j][1]) * s / 24];
        total += Math.hypot(q[0][0] - px, q[0][1] - py);
        [px, py] = q[0];
      }
    }
    [x, y] = pts[n];
  }
  return total;
}
// Caja de una pieza animable: su centro es el de giro y escala, y si se desliza, su recorte.
const caja = (x, y, w, h) => ` data-caja="${f(x)} ${f(y)} ${f(w)} ${f(h)}"`;
const cajaCentrada = (cx, cy, semi) => caja(cx - semi, cy - semi, 2 * semi, 2 * semi);

/* Trayecto compacto: el primer punto absoluto y los demás relativos, contados
 * en décimas enteras para que el redondeo no se acumule. Ahorra un tercio de
 * bytes en las tramas y los punteados, que son casi todo el fichero. */
function trayecto() {
  let d = '', x = null, y = null;
  const par = (a, b) => {
    const sa = f(a / 10), sb = f(b / 10);
    return sa + (sb[0] === '-' || (sa.includes('.') && sb[0] === '.') ? '' : ' ') + sb;
  };
  return {
    m(px, py) {
      const X = Math.round(px * 10), Y = Math.round(py * 10);
      d += x === null ? `M${par(X, Y)}` : `m${par(X - x, Y - y)}`;
      x = X; y = Y;
    },
    l(px, py) {
      const X = Math.round(px * 10), Y = Math.round(py * 10);
      d += `l${par(X - x, Y - y)}`;
      x = X; y = Y;
    },
    punto(px, py) { this.m(px, py); d += 'h0'; },
    get d() { return d; },
  };
}

/* Trama de líneas paralelas sobre una región dada por un predicado. Cada línea
 * tiene su propio umbral: se pinta donde el tono supera ese umbral, y así los
 * extremos siguen las curvas de tono con la irregularidad de una mano. */
function trama({ caja, angulo, paso, dentro, tono = () => 1, minimo = 2.5 }) {
  const a = rad(angulo), ux = Math.cos(a), uy = Math.sin(a), vx = -uy, vy = ux;
  const cx = caja[0] + caja[2] / 2, cy = caja[1] + caja[3] / 2;
  const semi = Math.hypot(caja[2], caja[3]) / 2 + 2;
  const tr = trayecto();
  for (let t = -semi; t <= semi; t += paso * R(0.82, 1.18)) {
    const umbral = R(0.02, 0.98);
    let ini = null, ultimo = null;
    for (let s = -semi; s <= semi + 1; s += 0.8) {
      const x = cx + vx * t + ux * s, y = cy + vy * t + uy * s;
      const dentroCaja = x >= caja[0] && x <= caja[0] + caja[2] && y >= caja[1] && y <= caja[1] + caja[3];
      const on = dentroCaja && dentro(x, y) && tono(x, y) > umbral;
      if (on && !ini) ini = [x, y];
      if (on) ultimo = [x, y];
      if (!on && ini) {
        if (Math.hypot(ultimo[0] - ini[0], ultimo[1] - ini[1]) >= minimo) {
          const enc = R(0, 0.9);
          tr.m(ini[0] + ux * enc, ini[1] + uy * enc);
          tr.l(ultimo[0] - ux * enc, ultimo[1] - uy * enc);
        }
        ini = null;
      }
    }
  }
  return tr.d;
}

/* Rayado en arcos concéntricos: como la trama, pero siguiendo la curvatura,
 * para los volúmenes redondos (cabezas de tornillo, rodillos, cabrestantes). */
function tramaArcos({ cx, cy, r0, r1, paso, dentro, tono = () => 1, minimo = 1.5 }) {
  let d = '';
  for (let r = r0; r <= r1; r += paso * R(0.8, 1.2)) {
    const umbral = R(0.02, 0.98), dA = 36 / r;
    let ini = null, fin = null;
    for (let a = -180; a <= 180 + dA; a += dA) {
      const on = a <= 180 && dentro(cx + r * Math.cos(rad(a)), cy + r * Math.sin(rad(a)))
        && tono(cx + r * Math.cos(rad(a)), cy + r * Math.sin(rad(a))) > umbral;
      if (on) { if (ini === null) ini = a; fin = a; }
      else if (ini !== null) {
        if (rad(fin - ini) * r >= minimo) d += arco(cx, cy, r, ini, fin);
        ini = null;
      }
    }
  }
  return d;
}

/* Punteado: puntos como subtrayectos de longitud cero con extremo redondo,
 * ordenados en zigzag por filas para que los saltos relativos sean cortos. */
function puntos(lista) {
  const FILA = 8, fila = (p) => Math.floor(p[1] / FILA);
  lista.sort((a, b) => fila(a) - fila(b) || (fila(a) % 2 ? b[0] - a[0] : a[0] - b[0]));
  const tr = trayecto();
  for (const [x, y] of lista) tr.punto(x, y);
  return tr.d;
}
function punteado({ n, caja, dentro, tono = () => 1, intentos = 40 }) {
  const lista = [];
  for (let i = 0; i < n * intentos && lista.length < n; i++) {
    const x = R(caja[0], caja[0] + caja[2]), y = R(caja[1], caja[1] + caja[3]);
    if (dentro(x, y) && rnd() < tono(x, y)) lista.push([x, y]);
  }
  return puntos(lista);
}
// Nube de puntos de reparto normal (roces, manchas de grasa).
function nube(cx, cy, sx, sy, n, dentro) {
  const lista = [];
  for (let i = 0; i < n * 8 && lista.length < n; i++) {
    const a = R(0, Math.PI * 2), r = Math.sqrt(-2 * Math.log(R(0.001, 1))) * 0.6;
    const x = cx + Math.cos(a) * r * sx, y = cy + Math.sin(a) * r * sy;
    if (dentro(x, y)) lista.push([x, y]);
  }
  return puntos(lista);
}

// Puntos a lo largo de un rectángulo redondeado, en el sentido de las agujas.
function perimetro(q, paso) {
  const { x, y, w, h, r } = q, pts = [];
  const recta = (x0, y0, x1, y1) => {
    const n = Math.max(1, Math.ceil(Math.hypot(x1 - x0, y1 - y0) / paso));
    for (let i = 0; i < n; i++) pts.push([x0 + (x1 - x0) * i / n, y0 + (y1 - y0) * i / n]);
  };
  const curva = (cx, cy, a0) => {
    const n = Math.ceil(rad(90) * r / paso);
    for (let i = 0; i < n; i++) { const a = rad(a0 + 90 * i / n); pts.push([cx + r * Math.cos(a), cy + r * Math.sin(a)]); }
  };
  recta(x + r, y, x + w - r, y); curva(x + w - r, y + r, -90);
  recta(x + w, y + r, x + w, y + h - r); curva(x + w - r, y + h - r, 0);
  recta(x + w - r, y + h, x + r, y + h); curva(x + r, y + h - r, 90);
  recta(x, y + h - r, x, y + r); curva(x + r, y + r, 180);
  pts.push(pts[0]);
  return pts;
}

// --------------------------------------------------------------- predicados
const enCasco = (x, y) => enRect(x, y, CASCO);
const enCara = (x, y) => enRect(x, y, COSTURA);
const enMuesca = (x, y, m = 0.8) => MUESCAS.some((q) => enRect(x, y, q, m));
const enBisel = (x, y) => enCasco(x, y) && !enCara(x, y) && !enMuesca(x, y);
const enHueco = (x, y) => HUECOS.some((h) => enRect(x, y, h));
const enTornillo = (x, y, m = 0) => TORNILLOS.some(([cx, cy]) => enCirc(x, y, cx, cy, 15.5 + m));
const rejillas = [];
for (const x0 of [120, 514]) {
  for (let c = 0; c < 3; c++) for (let f2 = 0; f2 < 4; f2++) {
    rejillas.push({ x: x0 + c * 16, y: 426 + f2 * 12.5, w: 10, h: 6, r: 2.2 });
  }
}
const AGUJEROS = [[265, 449], [415, 449]];
const enZonaBaja = (x, y) => y > 404 && x > 103 && x < 577;
const enLibreCara = (x, y) => enCara(x, y) && !enRect(x, y, ETIQ, 2) && !enRect(x, y, VENT, 2)
  && !enHueco(x, y) && !enTornillo(x, y, 1) && !rejillas.some((q) => enRect(x, y, q, 1.5))
  && !AGUJEROS.some(([cx, cy]) => enCirc(x, y, cx, cy, 8))
  && !CAJAS_RELIEVE.some((q) => enRect(x, y, q));
// Luz desde arriba a la izquierda: 0 en la esquina iluminada, 1 en la opuesta.
const sombraGlobal = (x, y) => clamp(0.5 + 0.62 * ((x - 340) / 306) + 0.62 * ((y - 260) / 228));

const o = [];
const add = (s) => { if (s) o.push(s); };

// ------------------------------------------------------------------ cabecera
add(`<!-- lauds · «Acerca de»: la casete del logo (public/icons/icon.svg), dibujada
     a plumilla. Misma silueta y proporciones que el icono, a escala ×6:
     X = 34 + (x − 13)·6, Y = 32 + (y − 26)·6 sobre las coordenadas de iconos.js.
     Generada por herramientas/casete-acerca.js (determinista): no se edita a mano.

     Solo trazo, salvo los textos impresos. Dos tintas, variables CSS que pone la
     página (llevan los dos guiones delante; aquí no, porque un comentario XML no
     admite dos guiones):
       acerca-tinta     (trazo general; por defecto currentColor)
       acerca-acento    (rotulador, franja de la etiqueta; por defecto currentColor)
     Tiene que ir EN LÍNEA en el documento (no como <img>): si no, ni las
     variables ni currentColor llegan, ni se pueden girar los carretes.

     Ganchos para la página (docs/modulos/acerca-grafico.md, §1 y §7). Todo lo que
     lleva data-caja="x y ancho alto" es una pieza animable: la página la saca a
     una capa propia (otro svg del mismo tamaño y viewBox, encima) para no repintar
     el dibujo entero; gira o escala sobre el centro de su caja.
       #rotulador                   «lauds», visto y versión; cada trazo con su
                                    tiempo (variables acs-ini y acs-dur):
                                    .acs-trazo, .acs-gota, .acs-humedo, .acs-visto
       #etiqueta-version            <text> vacío: la página escribe «v1.2.3»
       #etiqueta-version-caja       caja disponible para la versión (270×40)
       #flecha-sentido              flecha de la ventana: se da la vuelta en la cara B
       #regla-indice                aguja de la regla (.acs-extra: invisible quieto)
       #rollo-izq, #rollo-der       rollos (data-cx, data-cy, data-r, data-r-vacio,
                                    data-r-lleno); dentro, #rollo-*-cuerpo,
                                    #rollo-*-limite, #rollo-*-limite-resto,
                                    #rollo-*-borde y #rollo-*-detalle
       #cinta-tramos                cinta entre rollos y rodillos (#cinta-tramo,
                                    #cinta-tramo-fino); la cuenta, en caminoCinta
       #rodillo-izq, #rodillo-der   ranura del eje de cada rodillo (gira)
       #carrete-izq, #carrete-der   carretes (giran; caja centrada en data-cx, data-cy)
       #reflejo-izq, #reflejo-der   reflejos del plástico
       #fieltro                     fieltro de presión con su pelusa (vibra)
       #cinta-grano                 grano de la cinta (se desliza; data-desborde)
       #cabrestante-izq, -der       fondo del agujero del cabrestante (gira)
     Identificadores internos con el prefijo acs- para no chocar con la página. -->
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 680 520" class="acs-dibujo" aria-hidden="true" focusable="false" fill="none" stroke-linecap="round" stroke-linejoin="round" style="stroke:var(--acerca-tinta, currentColor)">
<defs>
<filter id="acs-rotulador" x="-4%" y="-25%" width="108%" height="150%">
<feTurbulence type="fractalNoise" baseFrequency=".9" numOctaves="2" seed="7" result="ruido"/>
<feDisplacementMap in="SourceGraphic" in2="ruido" scale="2.4" xChannelSelector="R" yChannelSelector="G"/>
</filter>
</defs>`);

const FUENTE = `font-family="'Arial Narrow','Helvetica Neue',Arial,sans-serif"`;
const TINTA_LLENA = 'stroke="none" style="fill:var(--acerca-tinta, currentColor)"';
// Texto impreso (relleno, sin trazo).
function impreso(texto, x, y, { size, ls = 0, ancla = 'start', peso = 400, extra = '' }) {
  return `<text x="${f(x)}" y="${f(y)}" ${FUENTE} font-size="${size}" font-weight="${peso}" letter-spacing="${ls}" text-anchor="${ancla}" ${TINTA_LLENA}${extra}>${texto}</text>`;
}
// Texto en relieve del molde: contorno de la letra y su sombra abajo a la derecha.
function relieve(texto, x, y, { size, ls = 0, ancla = 'start', giro = 0 }) {
  const rot = giro ? ` rotate(${giro} ${f(x)} ${f(y)})` : '';
  const t = (w, op) => `<text x="${f(x)}" y="${f(y)}" ${FUENTE} font-size="${size}" font-weight="700" letter-spacing="${ls}" text-anchor="${ancla}" stroke-width="${w}"${op}>${texto}</text>`;
  return `<g transform="translate(.55 .55)${rot}">${t('.55', ' opacity=".35"')}</g>`
    + `<g${rot ? ` transform="${rot.trim()}"` : ''}>${t('.42', '')}</g>`;
}

// ---------------------------------------------------- sombra arrojada (fuera)
{
  const fuera = { x: CASCO.x + 7, y: CASCO.y + 9, w: CASCO.w, h: CASCO.h, r: CASCO.r };
  const dentro = (x, y) => enRect(x, y, fuera) && !enCasco(x, y);
  const d1 = trama({ caja: [30, 30, 650, 490], angulo: 52, paso: 3.1, dentro, tono: (x, y) => 0.35 + 0.65 * sombraGlobal(x, y) });
  const d2 = trama({ caja: [30, 30, 650, 490], angulo: -38, paso: 3.6, dentro, tono: (x, y) => (sombraGlobal(x, y) - 0.5) * 2.2 });
  // la sombra se cierra junto al canto: rayitas cortas pegadas a él
  const pegada = (x, y) => dentro(x, y) && !enRect(x, y, { ...CASCO, x: CASCO.x + 3.4, y: CASCO.y + 4.4 });
  const d3 = trama({ caja: [30, 30, 650, 490], angulo: 8, paso: 1.4, dentro: pegada, tono: (x, y) => sombraGlobal(x, y) * 1.4 - 0.1, minimo: 1.5 });
  add(`<!-- sombra arrojada: trama cruzada que se cierra junto al canto -->`);
  add(`<g stroke-width=".55" opacity=".55">${camino(d1)}</g><g stroke-width=".4" opacity=".45">${camino(d2)}</g><g stroke-width=".4" opacity=".6">${camino(d3)}</g>`);
}

// ------------------------------------------------------------ carcasa y bisel
add(`<!-- carcasa: canto gastado (más grueso en la sombra, roto donde se ha comido),
     chaflán iluminado, costura con rebaba y bisel sombreado -->`);
{
  const pts = perimetro(CASCO, 2.4), n = pts.length - 1;
  const desgastes = Array.from({ length: 16 }, () => [R(0, 1), R(0.003, 0.016), R(0.4, 1.1)]);
  const clases = new Map();
  let actual = null, tr = null;
  for (let i = 0; i < n; i++) {
    const [x0, y0] = pts[i], [x1, y1] = pts[i + 1], u = i / n;
    let w = 2.2 + 1.3 * sombraGlobal((x0 + x1) / 2, (y0 + y1) / 2);
    for (const [c, s, p] of desgastes) {
      const dd = Math.min(Math.abs(u - c), 1 - Math.abs(u - c));
      if (dd < s) w -= p * (1 - dd / s);
    }
    w = Math.round(w * 5) / 5;
    if (w < 0.8) { actual = null; continue; }
    if (w !== actual) {
      if (!clases.has(w)) clases.set(w, trayecto());
      tr = clases.get(w); tr.m(x0, y0); actual = w;
    }
    tr.l(x1, y1);
  }
  let s = '';
  for (const [w, t] of [...clases].sort((a, b) => a[0] - b[0])) s += camino(t.d, ` stroke-width="${f(w)}"`);
  add(`<g>${s}</g>`);
  // chaflán del canto: brilla del lado de la luz, a tramos
  const ch = trayecto(), pc = perimetro({ x: CASCO.x + 2.6, y: CASCO.y + 2.6, w: CASCO.w - 5.2, h: CASCO.h - 5.2, r: CASCO.r - 2.6 }, 2.4);
  let pintando = false;
  for (let i = 0; i < pc.length - 1; i++) {
    const [x, y] = pc[i];
    const on = sombraGlobal(x, y) < 0.55 && rnd() > 0.06 && !enMuesca(x, y, 1.5);
    if (on && !pintando) ch.m(x, y);
    if (on) ch.l(...pc[i + 1]);
    pintando = on;
  }
  add(camino(ch.d, ' stroke-width=".35" opacity=".8"'));
  add(camino(rrect(COSTURA), ' stroke-width=".9"'));
  // rebaba del molde, por dentro de la costura
  add(camino(rrect({ x: 44.1, y: 42.1, w: 591.8, h: 435.8, r: 31.9 }), ' stroke-width=".28" opacity=".7" stroke-dasharray="9 2 3 1.6 14 2.4 5 3"'));
}
{
  const d1 = trama({
    caja: [30, 28, 620, 464], angulo: 62, paso: 2.2, dentro: enBisel,
    tono: (x, y) => sombraGlobal(x, y) * 1.15 - 0.12,
  });
  const d2 = trama({
    caja: [30, 28, 620, 464], angulo: -28, paso: 2.5, dentro: enBisel,
    tono: (x, y) => (sombraGlobal(x, y) - 0.55) * 2.4,
  });
  const d3 = trama({
    caja: [30, 28, 620, 464], angulo: 17, paso: 2.9, dentro: enBisel,
    tono: (x, y) => (sombraGlobal(x, y) - 0.75) * 3.5,
  });
  add(`<g stroke-width=".5">${camino(d1)}</g><g stroke-width=".42" opacity=".8">${camino(d2)}</g><g stroke-width=".35" opacity=".7">${camino(d3)}</g>`);
  const pts = punteado({ n: 650, caja: [34, 32, 612, 456], dentro: enBisel, tono: (x, y) => 1 - sombraGlobal(x, y) * 0.8 });
  add(`<g stroke-width="1.1" opacity=".7">${camino(pts)}</g>`);
}
// roces en las cuatro esquinas: rayitas tangentes y mellas del canto
{
  const ESQ = [[76, 74, 180], [604, 74, 270], [604, 446, 0], [76, 446, 90]];
  const roce = trayecto(), golpe = trayecto();
  for (const [cx, cy, a0] of ESQ) {
    for (let i = 0; i < 16; i++) {
      const a = rad(a0 + R(5, 85)), r = R(34.5, 41), l = R(1.5, 5.5), g = a + Math.PI / 2 + R(-0.35, 0.35);
      const x = cx + r * Math.cos(a), y = cy + r * Math.sin(a);
      roce.m(x, y); roce.l(x + l * Math.cos(g), y + l * Math.sin(g));
    }
    for (let i = 0; i < 7; i++) {
      const a = rad(a0 + R(8, 82)), r1 = R(39.4, 40.4);
      golpe.m(cx + 41.2 * Math.cos(a), cy + 41.2 * Math.sin(a));
      golpe.l(cx + r1 * Math.cos(a + R(-0.02, 0.02)), cy + r1 * Math.sin(a + R(-0.02, 0.02)));
    }
  }
  add(camino(roce.d, ' stroke-width=".32" opacity=".75"') + camino(golpe.d, ' stroke-width=".35" opacity=".7"'));
  // mellas: la de abajo a la izquierda y otra arriba a la derecha
  add(`<g stroke-width=".8">${camino('M41.6 469.4L45.2 470.3L44.1 474.1L48.3 474.6L47.9 478.6L51.6 481.6')}${camino('M44.4 472.4l2.6-.6M45.3 476.2l3-.5M47.6 479.5l2.4-.9', ' stroke-width=".5"')}</g>`);
  add(`<g stroke-width=".7">${camino('M626.6 45.4L627.6 49.2L631.6 48.6L631.4 52.6L635.4 53.4')}${camino('M628.6 47.6l.4 1.4M630 50.6l1.6-.2M632.8 52.4l.5 1', ' stroke-width=".4"')}</g>`);
}
// muescas de protección: la izquierda arrancada (no se puede grabar la cara A)
{
  const [m1, m2] = MUESCAS;
  let roto = `M${P(m1.x, m1.y)}V${f(m1.y + m1.h)}H${f(m1.x + m1.w)}V${f(m1.y)}`;
  roto += `M${P(m1.x + 1, m1.y + m1.h - 1.2)}`;
  for (let x = m1.x + 2.4; x < m1.x + m1.w - 1; x += R(1.6, 2.6)) roto += `L${P(x, m1.y + m1.h - R(0.6, 2.4))}`;
  const hueco = (x, y) => enRect(x, y, m1, -0.4);
  add(`<!-- muescas contra grabación: la de la cara A arrancada, la de la B entera con sus cortes -->`);
  add(camino(roto, ' stroke-width=".7"')
    + camino(trama({ caja: [m1.x, m1.y, m1.w, m1.h], angulo: 45, paso: 0.8, dentro: hueco, minimo: 0.6 }), ' stroke-width=".35"')
    + camino(trama({ caja: [m1.x, m1.y, m1.w, m1.h], angulo: -40, paso: 1.1, dentro: hueco, minimo: 0.6 }), ' stroke-width=".3"'));
  add(camino(rrect(m2), ' stroke-width=".7"') + camino(`M${P(m2.x + 2.4, m2.y + 0.6)}V${f(m2.y + m2.h - 0.6)}M${P(m2.x + m2.w - 2.4, m2.y + 0.6)}V${f(m2.y + m2.h - 0.6)}M${P(m2.x + 4, m2.y + m2.h - 1.4)}H${f(m2.x + m2.w - 4)}`, ' stroke-width=".35"'));
}

// --------------------------------------------------- textura de la cara (puntos)
{
  add(`<!-- plástico: punteado más denso hacia la sombra, grano fino y roces -->`);
  add(camino(punteado({
    n: 3200, caja: [43, 41, 594, 438], dentro: enLibreCara,
    tono: (x, y) => 0.05 + 0.55 * sombraGlobal(x, y) ** 2,
  }), ' stroke-width="1.25" opacity=".75"'));
  add(camino(punteado({ n: 1300, caja: [43, 41, 594, 438], dentro: enLibreCara, tono: () => 0.5 }), ' stroke-width=".6" opacity=".55"'));
  // roces y una mancha de grasa con el borde más cargado
  let roce = '';
  for (const [cx, cy, sx, n] of [[70, 170, 9, 60], [610, 300, 7, 45], [330, 454, 5, 25], [600, 226, 6, 40]]) {
    roce += nube(cx, cy, sx, sx * 0.6, n, enLibreCara);
  }
  add(camino(roce, ' stroke-width="1" opacity=".8"'));
  const grasa = [];
  for (let i = 0; i < 90; i++) {
    const a = R(0, Math.PI * 2), r = i < 60 ? R(8.6, 10) : R(0, 8);
    const x = 92 + Math.cos(a) * r * 1.3, y = 396 + Math.sin(a) * r * 0.8;
    if (enLibreCara(x, y)) grasa.push([x, y]);
  }
  add(camino(puntos(grasa), ' stroke-width=".8" opacity=".6"'));
}

// ------------------------------------------------------------------- arañazos
{
  const finos = trayecto(), hondos = trayecto();
  let hechos = 0;
  while (hechos < 46) {
    const x = R(48, 632), y = R(46, 474);
    if (!enLibreCara(x, y)) continue;
    const a = rad(R(-35, 50)), l = R(5, 36);
    const x2 = x + Math.cos(a) * l, y2 = y + Math.sin(a) * l;
    if (!enLibreCara(x2, y2)) continue;
    const t = rnd() < 0.3 ? hondos : finos;
    t.m(x, y);
    const k = Math.max(2, Math.round(l / 6));
    for (let i = 1; i <= k; i++) t.l(x + (x2 - x) * i / k + R(-0.5, 0.5), y + (y2 - y) * i / k + R(-0.5, 0.5));
    // los hondos llevan su gemelo y la rebaba del lado de la sombra
    if (t === hondos) { finos.m(x + 0.9, y + 1.1); finos.l(x2 + 0.6, y2 + 0.9); }
    hechos++;
  }
  add(`<!-- arañazos: los hondos con su rebaba -->`);
  add(camino(finos.d, ' stroke-width=".32" opacity=".6"') + camino(hondos.d, ' stroke-width=".55" opacity=".7"'));
}

// ------------------------------------------------- estrías de agarre laterales
{
  let d = '', s = '';
  for (const x0 of [52, 608]) {
    for (let y = 236; y <= 380; y += 7) {
      d += linea(x0, y, x0 + 20, y);
      s += linea(x0 + 1, y + 1.9, x0 + 20, y + 1.9);
    }
  }
  add(`<!-- estrías de agarre: arista, sombra y el fondo rayado entre estrías -->`);
  add(`<g stroke-width=".9">${camino(d)}</g><g stroke-width=".45" opacity=".75">${camino(s)}</g>`);
  add(camino(`${rrect({ x: 48, y: 230, w: 28, h: 156, r: 6 })}${rrect({ x: 604, y: 230, w: 28, h: 156, r: 6 })}`, ' stroke-width=".7"'));
  const fondo = (x, y) => (enRect(x, y, { x: 49, y: 231, w: 26, h: 154, r: 5 }) || enRect(x, y, { x: 605, y: 231, w: 26, h: 154, r: 5 }))
    && ((y - 236) % 7 + 7) % 7 > 2.6 && ((y - 236) % 7 + 7) % 7 < 6.3;
  add(camino(trama({ caja: [48, 230, 588, 156], angulo: 80, paso: 1.5, dentro: fondo, tono: (x, y) => 0.25 + sombraGlobal(x, y), minimo: 0.8 }), ' stroke-width=".3" opacity=".7"'));
}

// --------------------------------------------------------- textos en relieve
add(`<!-- textos en relieve del molde (y su sombra), marca de cavidad y de material -->`);
add(relieve('SIDE A', 80, 165, { size: 11, ls: 2.2, ancla: 'middle', giro: -90 }));
add(relieve('90 min', 600, 165, { size: 11, ls: 1.6, ancla: 'middle', giro: 90 }));
add(relieve('HIGH BIAS · TYPE II', 120, 400.6, { size: 6.6, ls: 1 }));
add(relieve('CrO2 · 70 µs EQ', 560, 400.6, { size: 6.6, ls: 1, ancla: 'end' }));
add(relieve('PAT. Nº 4.118.931 · D.R.G.M. · MADE IN JAPAN · MOD. 7', 340, 399.6, { size: 3.3, ls: 0.4, ancla: 'middle' }));
add(camino('M68.5 199L76 212H61Z', ' stroke-width=".5"') + relieve('PS', 68.5, 210.2, { size: 4.4, ancla: 'middle' }));
add(circ(612, 206, 6, ' stroke-width=".5"') + circ(612.6, 206.6, 6, ' stroke-width=".7" opacity=".25"') + relieve('07', 612, 207.8, { size: 5, ancla: 'middle' }));

// ------------------------------------------------------------------ tornillos
add(`<!-- tornillos: avellanado, cabeza abombada con su canto, ranura de estrella honda -->`);
for (const [cx, cy, giro] of TORNILLOS) {
  let s = circ(cx, cy, 15.5, ' stroke-width="1.1"') + circ(cx, cy, 14.2, ' stroke-width=".3" opacity=".7"');
  // avellanado: rayas radiales; la pared de arriba a la izquierda queda en sombra
  // (es cóncava) y la de abajo a la derecha recibe la sombra de la cabeza
  const av = trayecto();
  for (let a = 0; a < 360; a += R(3.2, 5.6)) {
    const tn = Math.max(Math.cos(rad(a - 225)), 0.85 * Math.cos(rad(a - 45)));
    if (rnd() > 0.2 + 0.8 * clamp(tn)) continue;
    const r1 = R(13.2, 15.1);
    av.m(cx + 11.8 * Math.cos(rad(a)), cy + 11.8 * Math.sin(rad(a)));
    av.l(cx + r1 * Math.cos(rad(a)), cy + r1 * Math.sin(rad(a)));
  }
  s += camino(av.d, ' stroke-width=".4"');
  // canto de la cabeza: dos contornos desplazados dan el grosor
  s += circ(cx + 0.6, cy + 0.7, 11, ' stroke-width=".45"') + circ(cx, cy, 11, ' stroke-width="1.4"');
  // ranura en cruz: contorno, pared interior y fondo
  const g = rad(giro), L = 7.4, A = 1.7;
  const ux = Math.cos(g), uy = Math.sin(g), vx = -uy, vy = ux;
  const pt = (a, b) => P(cx + ux * a + vx * b, cy + uy * a + vy * b);
  const cruz = (l, w) => `M${pt(l, -w)}L${pt(w, -w)}L${pt(w, -l)}L${pt(-w, -l)}L${pt(-w, -w)}L${pt(-l, -w)}L${pt(-l, w)}L${pt(-w, w)}L${pt(-w, l)}L${pt(w, l)}L${pt(w, w)}L${pt(l, w)}Z`;
  s += camino(cruz(L, A), ' stroke-width=".9"') + camino(cruz(L - 1, A - 0.75), ' stroke-width=".3"');
  const enCruz = (x, y, m = 0) => {
    const a = Math.abs((x - cx) * ux + (y - cy) * uy), b = Math.abs((x - cx) * vx + (y - cy) * vy);
    return (a <= L + m && b <= A + m) || (b <= L + m && a <= A + m);
  };
  s += camino(trama({ caja: [cx - 9, cy - 9, 18, 18], angulo: giro + 45, paso: 0.7, dentro: (x, y) => enCruz(x, y, -0.5), minimo: 0.5 }), ' stroke-width=".3"');
  s += camino(trama({ caja: [cx - 9, cy - 9, 18, 18], angulo: giro - 45, paso: 0.9, dentro: (x, y) => enCruz(x, y, -0.5), tono: (x, y) => 0.4 + ((x - cx) + (y - cy)) / 10, minimo: 0.5 }), ' stroke-width=".25"');
  s += circ(cx, cy, 1.1, ' stroke-width=".4"');
  // cabeza abombada: arcos de sombra alrededor del punto de luz, brillo y punteado
  s += camino(tramaArcos({
    cx: cx - 3.4, cy: cy - 3.4, r0: 4.2, r1: 16, paso: 0.95,
    dentro: (x, y) => enCirc(x, y, cx, cy, 10.3) && !enCruz(x, y, 0.7),
    tono: (x, y) => clamp((Math.hypot(x - cx + 3.4, y - cy + 3.4) - 5) / 10),
  }), ' stroke-width=".32"');
  s += camino(arco(cx - 3.2, cy - 3.2, 3.6, 195, 255) + arco(cx - 3.2, cy - 3.2, 5.2, 205, 245), ' stroke-width=".45"');
  s += camino(punteado({ n: 22, caja: [cx - 11, cy - 11, 22, 22], dentro: (x, y) => enCirc(x, y, cx, cy, 10.2) && !enCruz(x, y, 0.6), tono: (x, y) => clamp(((x - cx) + (y - cy)) / 12) }), ' stroke-width=".7"');
  add(`<g>${s}</g>`);
}
// rebaba en la ranura del tornillo inferior izquierdo
add(camino('M93.2 444.6l2.4 1.1', ' stroke-width=".5"'));

// -------------------------------------------------------------------- etiqueta
add(`<!-- etiqueta: papel con la esquina despegada, renglones y rótulos impresos, marca
     inventada, cara A, casillas NR, franja, marca de taza, una gota y su sombra -->`);
{
  const { x, y, w, h, r } = ETIQ; // 106..574 × 52..200
  // grosor del papel: su sombra abajo y a la derecha
  add(camino('M116 201.6H567.6Q575.6 201.6 575.6 193.6V79', ' stroke-width=".5" opacity=".7"'));
  const cont = `M550 52H${f(x + r)}A7 7 0 0 0 ${P(x, y + r)}V${f(y + h - r)}A7 7 0 0 0 ${P(x + r, y + h)}H${f(x + w - r)}A7 7 0 0 0 ${P(x + w, y + h - r)}V76`;
  add(camino(cont, ' stroke-width="1.6"'));
  // la esquina despegada: pliegue, solapa curvada y su revés rayado
  add(camino('M550 52L574 76', ' stroke-width="1.1"'));
  add(camino('M550 52Q546.6 64.6 548.4 77.2Q561.6 80.2 574 76', ' stroke-width="1.3"'));
  const solapa = (px, py) => px > 548.6 && py < 77 && py > px - 498 + 1.2 && px < 573;
  add(camino(trama({ caja: [546, 50, 30, 30], angulo: 45, paso: 1.6, dentro: solapa, tono: (px, py) => 0.3 + (py - 52) / 30, minimo: 1.2 }), ' stroke-width=".4"'));
  add(camino(trama({ caja: [546, 50, 30, 30], angulo: -30, paso: 2.2, dentro: solapa, tono: (px, py) => (py - 60) / 18, minimo: 1.2 }), ' stroke-width=".3"'));
  // lo que queda al aire bajo la esquina: plástico con restos de pegamento
  const bajo = (px, py) => py >= 53 && px <= 573 && py < px - 498 - 1.2 && enCara(px, py);
  add(camino(punteado({ n: 60, caja: [550, 52, 24, 24], dentro: bajo }), ' stroke-width="1.1"'));
  add(camino('M556.5 55.6q3 1.4 5.4 4.2M561.4 55.2q2.6 1 4.2 3.1M565.6 61.4q1.4.6 2.2 2', ' stroke-width=".45"'));
  // filete impreso interior (se interrumpe donde está la solapa)
  add(camino('M550 58H116A4 4 0 0 0 112 62V190A4 4 0 0 0 116 194H564A4 4 0 0 0 568 190V78', ' stroke-width=".7" opacity=".85"'));
  add(camino('M550 56.6H116A5.4 5.4 0 0 0 110.6 62V190A5.4 5.4 0 0 0 116 195.4H564A5.4 5.4 0 0 0 569.4 190V79', ' stroke-width=".25" opacity=".7"'));
  // renglones (los dos del logo) y los impresos finos para escribir
  add(camino('M118 116H562M118 167H418', ' stroke-width="1.1" opacity=".85"'));
  add(camino('M118 141H562', ' stroke-width=".5" stroke-dasharray="1.2 3.6" opacity=".7"'));
  add(camino('M150 128.6H430M150 154.2H430M424 167H562', ' stroke-width=".28" opacity=".6"'));
  let marcas = '';
  for (let yy = 121; yy < 166; yy += 2.6) marcas += `M114.6 ${f(yy)}h1.6`;
  add(camino(marcas, ' stroke-width=".3" opacity=".7"'));
  // rótulos impresos diminutos
  add(impreso('LADO', 120, 83.2, { size: 4.2, ls: 0.9 }));
  add(impreso('TÍTULO', 118, 122.4, { size: 4.2, ls: 0.9 }));
  add(impreso('VERSIÓN', 118, 133.4, { size: 3.6, ls: 0.7 }));
  add(impreso('GRABADO · DOLBY · FECHA', 118, 173.2, { size: 4, ls: 0.8 }));
  add(impreso('C-90 · 2×45 MIN', 562, 122.4, { size: 4, ls: 0.8, ancla: 'end' }));
  // cara A, en su cajita impresa (con sombra de imprenta)
  add(camino(`${rrect({ x: 120, y: 86, w: 24, h: 24, r: 3 })}M126 105.6L132 90.4L138 105.6M128.3 100.2H135.7`, ' stroke-width="1.1"'));
  add(camino(`${rrect({ x: 121.6, y: 87.6, w: 20.8, h: 20.8, r: 2 })}`, ' stroke-width=".25" opacity=".7"'));
  // «90» impreso (minutos) y una raya de tipo «C-»
  add(camino(arco(539.4, 102.6, 5.6, 42, 318) + 'M550.6 94.8A3.8 3.8 0 1 0 550.6 102.4A3.8 3.8 0 1 0 550.6 94.8M554.4 98.6Q554.6 106.4 550.8 110.4', ' stroke-width="1.1"') + '<ellipse cx="562.2" cy="102.6" rx="3.6" ry="7.8" stroke-width="1.1"/>');
  // la marca inventada: ONDINA, una onda en un círculo
  add(`<g>${circ(447, 70, 6.2, ' stroke-width=".8"')}${circ(447, 70, 4.9, ' stroke-width=".3"')}${camino('M442.4 68.6q1.15-1.9 2.3 0t2.3 0 2.3 0M442.4 71.6q1.15-1.9 2.3 0t2.3 0 2.3 0', ' stroke-width=".6"')}</g>`);
  add(impreso('ONDINA', 456, 73.6, { size: 9.2, ls: 1.6, peso: 700 }));
  add(impreso('CROMO · ALTA FIDELIDAD · IEC II', 456.4, 79.2, { size: 3.3, ls: 0.45 }));
  // casillas NR / sin NR
  add(camino(`${rrect({ x: 446, y: 149, w: 10, h: 10, r: 1.5 })}${rrect({ x: 494, y: 149, w: 10, h: 10, r: 1.5 })}`, ' stroke-width=".9"'));
  add(impreso('NR ON', 461, 156.6, { size: 6.2, ls: 0.4 }) + impreso('NR OFF', 509, 156.6, { size: 6.2, ls: 0.4 }));
  // papel: fibras y punteado muy ralo
  const enPapel = (px, py) => enRect(px, py, { x: 108, y: 54, w: 464, h: 144, r: 6 }) && !(px > 546 && py < 80);
  add(camino(punteado({ n: 520, caja: [106, 52, 468, 148], dentro: enPapel, tono: (px, py) => 0.4 + 0.6 * sombraGlobal(px, py) }), ' stroke-width=".85" opacity=".55"'));
  const fibras = trayecto();
  for (let i = 0; i < 90; i++) {
    const px = R(114, 566), py = R(58, 196), l = R(2.5, 9), a = rad(R(-25, 25));
    const qx = px + l * Math.cos(a), qy = py + l * Math.sin(a);
    if (!enPapel(px, py) || !enPapel(qx, qy)) continue;
    fibras.m(px, py); fibras.l((px + qx) / 2 + R(-0.6, 0.6), (py + qy) / 2 + R(-0.6, 0.6)); fibras.l(qx, qy);
  }
  add(camino(fibras.d, ' stroke-width=".3" opacity=".6"'));
  // arrugas en la esquina de abajo a la izquierda
  add(camino('M112 184.6q3.4 2.6 5 8.4M109.6 178.8q2.8 1.4 3.6 4.6M118.4 193.4q-2.4-1.2-5.6-.6', ' stroke-width=".3" opacity=".8"'));
  // marca de taza de café: anillo incompleto, punteado
  const taza = [];
  for (let i = 0; i < 340; i++) {
    const a = R(-200, 95), rr = 27 + R(-1.2, 1.4) + (a > 40 ? R(0, 1.6) : 0);
    const px = 508 + rr * Math.cos(rad(a)), py = 114 + rr * Math.sin(rad(a)) * 0.94;
    if (enPapel(px, py)) taza.push([px, py]);
  }
  add(camino(puntos(taza), ' stroke-width=".8" opacity=".45"'));
  add(camino(arco(508, 114, 25.4, -160, 40), ' stroke-width=".4" opacity=".4" stroke-dasharray="14 3 6 4"'));
  // gota seca: borde cargado y centro ralo
  const gota = [];
  for (let i = 0; i < 110; i++) {
    const a = R(0, Math.PI * 2), rr = i < 75 ? R(6.6, 7.6) : R(0, 6.2);
    gota.push([546 + rr * Math.cos(a) * 1.1, 156 + rr * Math.sin(a)]);
  }
  add(camino(puntos(gota), ' stroke-width=".7" opacity=".5"'));
}

// franja de color de la etiqueta (acento)
{
  let d = '';
  for (let px = 119.2; px < 561; px += 2.3) d += `M${f(px)} 181V190`;
  let fina = '';
  for (let px = 120.35; px < 561; px += 2.3) fina += `M${f(px)} 182.4V188.6`;
  add(`<g style="stroke:var(--acerca-acento, currentColor)">${camino('M118 176H562', ' stroke-width=".6"')}${camino('M118 180H562M118 191H562', ' stroke-width="1"')}${camino(d, ' stroke-width=".7" opacity=".7"')}${camino(fina, ' stroke-width=".3" opacity=".5"')}${camino('M118 177.8H562', ' stroke-width=".25" stroke-dasharray="2 1.4"')}</g>`);
}

// ------------------------------------------------- rotulador: «lauds» y versión
{
  const GLIFOS = [
    [0, 'M9 -46C7 -31 4 -15 4 -5Q4 1 10 -1'],
    [15, 'M23 -20C19 -25 7 -25 4 -15C1 -6 5 1 11 0C17 -1 21 -8 23 -19M24 -24C23 -16 22 -6 25 0'],
    [45, 'M2 -24C1 -14 2 -2 10 0C16 1 21 -6 22 -14M23 -24C22 -15 22 -6 24 0'],
    [75, 'M21 -20C17 -25 6 -25 3 -15C0 -6 4 1 10 0C16 -1 20 -8 21 -18M25 -46C23 -31 22 -14 23 0'],
    [108, 'M19 -21C15 -25 5 -25 4 -18C3 -12 18 -13 18 -5C18 2 5 2 1 -3'],
  ];
  const X0 = 158, Y0 = 111, SX = 1.8, SY = 1.15, INCL = 0.16;
  const trazos = [];
  for (const [dx, d] of GLIFOS) {
    const ddy = R(-1.6, 1.6), gir = rad(R(-2.5, 2.5));
    const toks = d.match(/[MCQL]|-?\d+(\.\d+)?/g);
    let salida = '', par = [];
    for (const t of toks) {
      if (/[MCQL]/.test(t)) { salida += t; continue; }
      par.push(+t);
      if (par.length === 2) {
        let [px, py] = par; par = [];
        const rx = px * Math.cos(gir) - py * Math.sin(gir), ry = px * Math.sin(gir) + py * Math.cos(gir);
        const X = X0 + (dx + rx) * SX - INCL * ry * SY + R(-.5, .5);
        const Y = Y0 + ry * SY + ddy + R(-.5, .5);
        salida += `${P(X, Y)} `;
      }
    }
    salida = salida.replace(/ ([MCQL])/g, '$1').trim();
    trazos.push(...salida.split(/(?=M)/));
  }
  /* La estrella se retiró en la tarea 119, pero se siguen gastando sus doce
   * llamadas a rnd() para que el resto del dibujo (determinista) no se mueva. */
  for (let i = 0; i <= 5; i++) { R(-.8, .8); R(-.8, .8); }
  const visto = 'M447.6 153.6L451.6 158.2L460.4 145';
  /* Tiempos de la escritura (segundos desde que la pluma toca el papel): la
   * pluma va a velocidad constante y se levanta un instante entre trazos. La
   * página los lee de --acs-ini y --acs-dur. */
  const PLUMA = { velocidad: 380, levantar: 0.06, minimo: 0.12, antesVersion: 0.22, version: 0.6, antesVisto: 0.2, antesCruz: 0.3, relleno: 0.5 };
  let reloj = 0;
  const tiempo = (d, pausa, fija) => {
    reloj += pausa;
    const dur = fija ?? Math.max(PLUMA.minimo, longitud(d) / PLUMA.velocidad), t = `--acs-ini:${f(reloj, 2)}s;--acs-dur:${f(dur, 2)}s`;
    reloj += dur;
    return t;
  };
  const tiempos = trazos.map((d, i) => tiempo(d, i ? PLUMA.levantar : 0));
  // la versión la escribe la página: se reserva su hueco tras «lauds»
  const tVersion = tiempo('', PLUMA.antesVersion, PLUMA.version);
  const tVisto = tiempo(visto, PLUMA.antesVisto);
  /* Cruz de Santiago (tareas 116, 119 y 122; docs/modulos/acerca-cruz.md), lo
   * último que se dibuja. Calcada del modelo de partida (Cross_Santiago.svg,
   * 750 × 1019, cruce en 377 366): el rotulador fino traza su contorno y,
   * al acabar, la silueta entera se rellena de tinta (122: con trazos de
   * relleno siempre quedaban huecos). Coordenadas del modelo, llevadas a la etiqueta con
   * `aEtiqueta` (escala, cruce en CENTRO_CRUZ e inclinación de 3°). Fijas: no
   * gastan rnd() y no mueven el resto del dibujo. */
  const CENTRO_CRUZ = { x: 454, y: 105 }, INCLINACION_CRUZ = 3, ESCALA_CRUZ = 0.0555;
  const MODELO_CRUZ = { x: 377, y: 366 };
  const aEtiqueta = (d) => {
    const a = rad(INCLINACION_CRUZ), c = Math.cos(a), sn = Math.sin(a);
    return d.replace(/(-?[\d.]+) (-?[\d.]+)/g, (_, px, py) => {
      const x = (px - MODELO_CRUZ.x) * ESCALA_CRUZ, y = (py - MODELO_CRUZ.y) * ESCALA_CRUZ;
      return `${f(CENTRO_CRUZ.x + x * c - y * sn)} ${f(CENTRO_CRUZ.y + x * sn + y * c)}`;
    });
  };
  const SILUETA_CRUZ = aEtiqueta('M377.1 0C371.9 28.9 265.2 117.1 263.2 151C262.1 168 260.5 178.1 265.8 196C271.1 213.9 277.9 223.6 296.4 223.7C367.8 224.1 293.9 169.5 330.2 168.6C333.6 168.5 336.2 169.1 338.2 170.6C343.4 174.6 344.7 186.5 345.7 217.1C346.8 254.1 346.6 295 346.2 337.2C303.7 337.5 261.6 337.3 225.5 333.1C183.1 328.2 164.5 295.6 171.6 264.4C171.8 263.7 172 262.9 172.5 262.3C172.8 261.9 173.3 261.4 173.7 261.1C184.9 252.8 231.4 270.2 244.3 274.6C243.8 255.8 201.8 205.6 167.9 207.7C133.9 209.8 97.3 256.2 108.6 286.8C120 317.6 149 320 149 329.5C149.1 340 120.6 336.5 102.2 337.2C88.9 337.7 92.6 317.1 69 318.1C42.7 319.3 28.8 360.1 0 366.5C28.8 372.9 42.7 413.9 69 415C92.6 416.1 88.9 395.5 102.2 396C120.6 396.7 149.1 393.2 149 403.7C149 413.2 120 415.6 108.6 446.3C97.3 477 133.9 523.4 167.9 525.5C201.8 527.6 243.8 477.4 244.3 458.6C231.4 463 184.9 480.4 173.7 472.1C173.3 471.8 172.8 471.3 172.5 470.9C172 470.3 171.8 469.5 171.6 468.7C164.5 437.6 183.1 405 225.5 400.1C258.9 396.2 297.4 395.7 346.7 395.8C347.4 404.4 348.2 400.6 347.6 429.6C347.2 451.8 307.4 493.3 286.3 493.6C287.3 504.4 374.7 1010.8 378 1018.7C381.3 1010.8 466.9 504.4 468 493.6C446.9 493.3 407.1 451.8 406.7 429.6C406 400.7 406.7 404.4 407.4 396C437.3 395.6 484.6 395.5 524.5 400.1C566.9 405 585.5 437.6 578.4 468.7C578.3 469.1 578.2 469.5 578.1 469.8C577.9 470.1 577.7 470.6 577.5 470.9C569.1 481.9 519.2 463.2 505.7 458.6C506.2 477.4 548.2 527.6 582.1 525.5C616.1 523.4 652.7 477 641.4 446.3C630 415.6 601 413.2 601 403.7C600.9 393.2 629.3 396.7 647.6 396C660.9 395.5 657.4 416.1 681 415C707.3 413.9 721.2 372.9 750 366.5C721.2 360.1 707.3 319.3 681 318.1C657.4 317.1 660.9 337.7 647.6 337.2C631.8 336.6 608.6 339 602.4 333.1C601.5 332.1 601 330.9 601 329.5C601 320 630 317.6 641.4 286.8C652.7 256.2 616.1 209.8 582.1 207.7C548.2 205.6 506.2 255.8 505.7 274.6C519.2 270 569.1 251.3 577.5 262.3C578 262.9 578.2 263.7 578.4 264.4C585.5 295.6 566.9 328.2 524.5 333.1C489.6 337.1 449.1 337.6 408.1 337.3C407.7 295.1 407.3 254.1 408.4 217.1C409.8 174.5 411.7 168.3 424.1 168.6C460.3 169.5 386.3 224.1 457.7 223.7C476.1 223.6 483 213.9 488.3 196C493.6 178.1 492.2 168 491.1 151C489 117.1 382.3 28.9 377.1 0z');
  const CRUZ = [['cruz', SILUETA_CRUZ]];
  const tCruz = CRUZ.map(([, d], i) => tiempo(d, i ? PLUMA.levantar : PLUMA.antesCruz));
  const tRelleno = tiempo('', PLUMA.levantar, PLUMA.relleno);
  const CANTO = {
    ancho: { trazo: 5.4, pasada: 3.2, desvio: '.8 .6', gota: 7.2, humedo: 1.1 },
    fino: { trazo: 2.4, pasada: 1.4, desvio: '.4 .3', gota: 3.2, humedo: 0.6 },
    // La cruz del modelo: rizos y puntas de 1 a 3 u.; con el fino se empastan.
    cruz: { trazo: 1.5, pasada: 0.9, desvio: '.25 .2', gota: 2, humedo: 0.4 },
  };
  // Un subgrupo por canto con su grosor (prop) y, dentro, cada trazo de ese canto con su tiempo.
  const porCanto = (prop, clase, extra, d, masGrupo = () => '') => Object.entries(CANTO).map(([canto, c]) =>
    `<g stroke-width="${c[prop]}"${masGrupo(c)}>${CRUZ.map(([k, t], i) => (k === canto ? `<path class="${clase}"${extra} style="${tCruz[i]}" d="${d(t)}"/>` : '')).join('')}</g>`).join('');
  const cada = (clase, extra, d) => trazos.map((t, i) => `<path class="${clase}"${extra} style="${tiempos[i]}" d="${d(t)}"/>`).join('');
  const inicio = (t) => t.match(/^M(-?[\d.]+ -?[\d.]+)/)[1];
  add(`<!-- rotulador: «lauds», visto, cruz de Santiago y versión, en una capa propia (#rotulador).
     Cada trazo es un camino con su tiempo (variables acs-ini y acs-dur): trazo principal,
     segunda pasada desplazada (la tinta que se acumula), una gota donde arranca y el
     brillo de la tinta húmeda (.acs-humedo, invisible si no se anima). Las opacidades
     van en los grupos para que los cruces no se carguen el doble. -->`);
  add(`<g id="rotulador"${caja(146, 44, 336, 130)}>
<g id="etiqueta-titulo" style="stroke:var(--acerca-acento, currentColor)" filter="url(#acs-rotulador)">
<g opacity=".93" stroke-width="5.4">${cada('acs-trazo', ' pathLength="1"', (t) => t)}</g>
<g opacity=".45" stroke-width="3.2" transform="translate(.8 .6)">${cada('acs-trazo', ' pathLength="1"', (t) => t)}</g>
<g class="acs-gotas" opacity=".8" stroke-width="7.2">${cada('acs-gota', '', (t) => `M${inicio(t)}h0`)}</g>
<g class="acs-humedos" stroke-width="1.1" style="stroke:var(--acerca-tinta, currentColor)">${cada('acs-humedo', ' pathLength="1" opacity="0"', (t) => t)}</g>
<path class="acs-visto" pathLength="1" style="${tVisto}" d="${visto}" stroke-width="2.6" opacity=".95"/>
<g id="etiqueta-cruz">
<path class="acs-relleno" opacity=".93" style="${tRelleno};fill:var(--acerca-acento, currentColor);stroke:none" d="${SILUETA_CRUZ}"/>
<g opacity=".93">${porCanto('trazo', 'acs-trazo', ' pathLength="1"', (t) => t)}</g>
<g opacity=".45">${porCanto('pasada', 'acs-trazo', ' pathLength="1"', (t) => t, (c) => ` transform="translate(${c.desvio})"`)}</g>
<g class="acs-gotas" opacity=".8">${porCanto('gota', 'acs-gota', '', (t) => `M${inicio(t)}h0`)}</g>
<g class="acs-humedos" style="stroke:var(--acerca-tinta, currentColor)">${porCanto('humedo', 'acs-humedo', ' pathLength="1" opacity="0"', (t) => t)}</g>
</g>
</g>`);
  add(`<rect id="etiqueta-version-caja" x="156" y="128" width="270" height="40" stroke="none" pointer-events="none"/>`);
  add(`<text id="etiqueta-version" x="160" y="161" transform="rotate(-1.6 160 161)" filter="url(#acs-rotulador)" font-family="'Segoe Print', 'Bradley Hand', 'Chalkboard SE', 'Comic Sans MS', cursive" font-size="30" font-weight="700" letter-spacing=".5" stroke-width=".7" style="${tVersion};fill:var(--acerca-acento, currentColor);stroke:var(--acerca-acento, currentColor)"></text>
</g>`);
  console.log(`escritura: ${f(reloj, 2)} s`);
}

// --------------------------------------------------------------------- ventana
add(`<!-- ventana: rebaje, cristal, sombra interior, fondo, regla con minutos y flecha -->`);
add(camino(rrect(VENT), ' stroke-width="1.9"'));
add(camino(rrect(CRISTAL), ' stroke-width=".8"'));
add(camino(rrect({ x: 114.4, y: 214.4, w: 451.2, h: 169.2, r: 21.6 }), ' stroke-width=".25" opacity=".7"'));
const libreVentana = (x, y) => enRect(x, y, CRISTAL) && !enCirc(x, y, IZQ.cx, IZQ.cy, IZQ.r + 1.5)
  && !enCirc(x, y, DER.cx, DER.cy, DER.r + 1.5) && !RODILLOS.some((q) => enCirc(x, y, q.cx, q.cy, q.r + 2));
{
  const rebaje = (x, y) => enRect(x, y, VENT) && !enRect(x, y, CRISTAL);
  add(camino(trama({ caja: [110, 210, 460, 178], angulo: 45, paso: 1.7, dentro: rebaje, tono: (x, y) => 1.05 - sombraGlobal(x, y) * 1.3 }), ' stroke-width=".45"'));
  add(camino(trama({ caja: [110, 210, 460, 178], angulo: -45, paso: 2.1, dentro: rebaje, tono: (x, y) => 0.8 - sombraGlobal(x, y) * 1.6 }), ' stroke-width=".35"'));
  // sombra que el borde superior del rebaje echa sobre el cristal
  add(camino(trama({ caja: [117, 217, 446, 20], angulo: 0, paso: 1.6, dentro: libreVentana, tono: (x, y) => 1 - (y - 217) / 14 }), ' stroke-width=".38" opacity=".85"'));
  add(camino(trama({ caja: [117, 217, 14, 164], angulo: 90, paso: 1.6, dentro: libreVentana, tono: (x, y) => 1 - (x - 117) / 11 }), ' stroke-width=".38" opacity=".85"'));
  add(camino(trama({ caja: [117, 217, 446, 30], angulo: 60, paso: 2.2, dentro: libreVentana, tono: (x, y) => 0.9 - (y - 217) / 12 }), ' stroke-width=".3" opacity=".6"'));
  // el forro del fondo, visto a través: punteado ralo
  add(camino(punteado({ n: 700, caja: [117, 217, 446, 164], dentro: libreVentana, tono: (x, y) => 0.15 + 0.6 * ((y - 217) / 164) }), ' stroke-width=".9" opacity=".6"'));
  // flecha del sentido de la cinta y regla de minutos (cara de 45 min)
  add(`<g id="flecha-sentido"${caja(330, 226, 22, 20)}>${camino('M334 229L348 236L334 243Z', ' stroke-width="1"')}${camino('M336 233.4L343.6 236L336 238.6', ' stroke-width=".3"')}</g>`);
  let regla = 'M304 372H376';
  for (let k = 0; k <= 9; k++) regla += `M${f(304 + 8 * k)} 372V${k % 3 === 0 ? 363 : 367.4}`;
  for (let k = 0; k < 9; k++) regla += `M${f(308 + 8 * k)} 372V369.6`;
  add(camino(regla, ' stroke-width=".8"'));
  for (const [k, n] of [[0, '0'], [3, '15'], [6, '30'], [9, '45']]) add(impreso(n, 304 + 8 * k, 360.6, { size: 4.6, ancla: 'middle' }));
  // aguja de la regla: solo se ve animada (.acs-extra); la página la lleva de 0 a 45
  add(`<g id="regla-indice" class="acs-extra" opacity="0"${caja(301, 373, 6, 5)} style="stroke:var(--acerca-acento, currentColor)">${camino('M304 373.8L302 377.4H306Z', ' stroke-width=".8"')}</g>`);
}

// ------------------------------------------------------------- rollos de cinta
/* Cientos de vueltas finas, de grosor que cambia a tramos (cada grabación se
 * bobinó con otra tensión). El brillo de la cinta es anisótropo: dos cuñas
 * opuestas (arriba a la izquierda y abajo a la derecha) donde las vueltas se
 * cortan con borde dentado, y dentro de las cuñas un rayado de vueltas sueltas.
 * No giran con el carrete: el brillo es de la luz, no de la cinta.
 * Para la animación cada rollo trae también la cinta que le falta hasta estar
 * lleno (RADIO_LLENO), dibujada con otra semilla y escondida tras su recorte
 * (#rollo-*-limite-resto). La página pone el recorte del cuerpo
 * (acs-rollo-*-cuerpo; aquí no va puesto porque cambia el suavizado del borde),
 * mueve los dos recortes y el canto (#rollo-*-borde) y escala el detalle del
 * canto (#rollo-*-detalle). */
const RECORTE_CUERPO = 0.3;   // el recorte del cuerpo, así de fuera del canto
const RECORTE_RESTO = -0.75;  // el del resto, así de dentro: nunca se ven a la vez
const HUECO_ROLLO = 41;       // el detalle escalado no entra en la bobina
function rollo(id, { cx, cy, r }, semillaResto) {
  const clases = new Map(), resto = new Map();
  let destino = clases;
  const poner = (w, op, d) => { const k = `${w}|${op}`; destino.set(k, (destino.get(k) || '') + d); };
  const GROSORES = [0.06, 0.09, 0.12, 0.16, 0.22];
  const onda = (t) => 0.5 + 0.3 * Math.sin(t * 0.61) + 0.2 * Math.sin(t * 2.3 + 1);
  let rr = BOBINA + 0.7, banda = 0, base = 0.18;
  const vuelta = () => {
    if (--banda <= 0) { banda = Math.round(R(5, 22)); base = GROSORES[Math.floor(rnd() * GROSORES.length)]; }
    let w = base * R(0.8, 1.25), op = R(0.4, 0.9);
    if (rnd() < 0.05) { w = R(0.35, 0.6); op = 0.8; }
    w = Math.round(w * 20) / 20 || 0.05; op = Math.round(op * 5) / 5;
    const sA = 8 + 9 * onda(rr) + R(-2.5, 2.5), sB = 3 + 6 * onda(rr + 9) + R(-2, 2);
    const cA = -135 + R(-1.5, 1.5), cB = 45 + R(-1.5, 1.5);
    if (rnd() < 0.08) poner(w, op, arco(cx, cy, rr, 0, 359.9, 2));
    else poner(w, op, arco(cx, cy, rr, cA + sA, cB - Math.max(sB, 0.5), 2) + arco(cx, cy, rr, cB + Math.max(sB, 0.5), cA - sA + 360, 2));
    rr += R(0.1, 0.21);
  };
  // rayado dentro de las cuñas de brillo
  const rayas = (n, q0, q1) => {
    let raya = '';
    for (let i = 0; i < n; i++) {
      const q = R(q0, q1), c = rnd() < 0.7 ? -135 : 45, a0 = c + R(-14, 14), l = R(2, 9);
      raya += arco(cx, cy, q, a0, a0 + l);
    }
    return camino(raya, ' stroke-width=".12" opacity=".7"');
  };
  const pintar = (m) => [...m].map(([k, d]) => { const [w, op] = k.split('|'); return camino(d, ` stroke-width="${f(+w, 2)}" opacity="${f(+op)}"`); }).join('');
  while (rr < r - 0.4) vuelta();
  const cuerpo = pintar(clases) + rayas(Math.round((r - BOBINA) * 5), BOBINA + 1, r - 0.8);
  // el canto del rollo y la capa de arriba, algo más suelta
  let detalle = camino(arco(cx, cy, r - R(1.8, 3), 100, 330), ' stroke-width=".55" opacity=".8"');
  // sombra del lado opuesto a la luz: rayas radiales que se cruzan con las vueltas
  const rad1 = trayecto();
  for (let a = -20; a < 125; a += R(0.9, 1.8)) {
    const tn = Math.cos(rad(a - 52));
    if (rnd() > tn) continue;
    const l = (r - BOBINA - 1.5) * R(0.15, 0.85) * tn;
    rad1.m(cx + (r - 0.8) * Math.cos(rad(a)), cy + (r - 0.8) * Math.sin(rad(a)));
    rad1.l(cx + (r - 0.8 - l) * Math.cos(rad(a)), cy + (r - 0.8 - l) * Math.sin(rad(a)));
  }
  detalle += camino(rad1.d, ' stroke-width=".22" opacity=".8"');
  // dos vueltas sueltas que asoman del rollo
  detalle += camino(arco(cx, cy, r + 1.1, 62, 81) + arco(cx, cy, r + 0.7, 208, 219), ' stroke-width=".5"');
  // la cinta que falta hasta el rollo lleno, con su propia semilla
  const masCinta = conSemilla(semillaResto, () => {
    destino = resto;
    while (rr < RADIO_LLENO - 0.4) vuelta();
    return pintar(resto) + rayas(Math.round((RADIO_LLENO - r) * 5), r, RADIO_LLENO - 0.8);
  });
  const semi = RADIO_LLENO + 2.5, L = HUECO_ROLLO;
  const hueco = `M${P(cx - semi, cy - semi)}h${f(2 * semi)}v${f(2 * semi)}h${f(-2 * semi)}Z`
    + `M${P(cx + L, cy)}A${L} ${L} 0 1 0 ${P(cx - L, cy)}A${L} ${L} 0 1 0 ${P(cx + L, cy)}Z`;
  return `<g id="${id}"${cajaCentrada(cx, cy, semi)} data-cx="${cx}" data-cy="${cy}" data-r="${r}" data-r-vacio="${RADIO_VACIO}" data-r-lleno="${f(RADIO_LLENO, 2)}">
<clipPath id="acs-${id}-cuerpo"><circle id="${id}-limite" cx="${cx}" cy="${cy}" r="${f(r + RECORTE_CUERPO, 2)}"/></clipPath>
<clipPath id="acs-${id}-resto"><circle id="${id}-limite-resto" cx="${cx}" cy="${cy}" r="${f(r + RECORTE_RESTO, 2)}"/></clipPath>
<clipPath id="acs-${id}-hueco"><path clip-rule="evenodd" d="${hueco}"/></clipPath>
<g id="${id}-cuerpo">${cuerpo}</g>
<g clip-path="url(#acs-${id}-resto)">${masCinta}</g>
${circ(cx, cy, BOBINA + 0.6, ' stroke-width=".9"')}
<circle id="${id}-borde" cx="${cx}" cy="${cy}" r="${r}" stroke-width="1.7"/>
<g clip-path="url(#acs-${id}-hueco)"><g id="${id}-detalle">${detalle}</g></g>
</g>`;
}
add(`<!-- rollos de cinta: el izquierdo casi lleno, el derecho gastado (como el logo) -->`);
add(rollo('rollo-izq', IZQ, 0x2c41));
add(rollo('rollo-der', DER, 0x5e77));

// --------------------------------------------------------- recorrido de la cinta
function tangenteExterior(c1, r1, c2, r2, signo) {
  const dx = c2.cx - c1.cx, dy = c2.cy - c1.cy, d = Math.hypot(dx, dy);
  const th = Math.atan2(dy, dx), al = Math.acos((r1 - r2) / d);
  const a = th + signo * al;
  return [[c1.cx + r1 * Math.cos(a), c1.cy + r1 * Math.sin(a)], [c2.cx + r2 * Math.cos(a), c2.cy + r2 * Math.sin(a)]];
}
/* El camino de la cinta para unos radios de rollo dados. Del rollo izquierdo
 * al derecho va el trazo del logo: sus extremos se acercan o se alejan del
 * centro con el radio y el control queda COMBA por debajo del punto medio. A
 * los rodillos, la tangente exterior. temblor (unidades) comba los tramos
 * libres hacia un lado; 0 es el dibujo quieto. La página repite esta cuenta
 * (caminoCinta en acerca.js): si cambia aquí, cambia allí. */
const CINTA_ENTRE = [[295.1, 291.2, 408.9, 278], [295.1, 292.7, 408.9, 279.5]];
const CINTA_ENTRE_FINO = [295.1, 291.95, 408.9, 278.75];
const COMBA = 3.8;
function caminoCinta(rIzq, rDer, temblor = 0) {
  const kI = rIzq / IZQ.r, kD = rDer / DER.r;
  const entre = ([ax0, ay0, bx0, by0]) => {
    const ax = IZQ.cx + (ax0 - IZQ.cx) * kI, ay = IZQ.cy + (ay0 - IZQ.cy) * kI;
    const bx = DER.cx + (bx0 - DER.cx) * kD, by = DER.cy + (by0 - DER.cy) * kD;
    return `M${P(ax, ay)}Q${P((ax + bx) / 2, (ay + by) / 2 + COMBA + temblor)} ${P(bx, by)}`;
  };
  const libre = ([ax, ay], [bx, by]) => {
    if (!temblor) return `M${P(ax, ay)}L${P(bx, by)}`;
    const l = Math.hypot(bx - ax, by - ay), k = 0.8 * temblor / l;
    return `M${P(ax, ay)}Q${P((ax + bx) / 2 - (by - ay) * k, (ay + by) / 2 + (bx - ax) * k)} ${P(bx, by)}`;
  };
  let d = CINTA_ENTRE.map(entre).join(''), fino = entre(CINTA_ENTRE_FINO);
  const l = RODILLOS[0], rr = RODILLOS[1];
  for (const [e, ancho] of [[0, 1], [1.2, 0.45]]) {
    const [a1, b1] = tangenteExterior(IZQ, rIzq + e, l, l.r + e, 1);
    const [a2, b2] = tangenteExterior(DER, rDer + e, rr, rr.r + e, -1);
    const tramo = `${libre(a1, b1)}A${f(l.r + e)} ${f(l.r + e)} 0 0 0 ${P(l.cx - l.r - e, l.cy)}V381`
      + `${libre(a2, b2)}A${f(rr.r + e)} ${f(rr.r + e)} 0 0 1 ${P(rr.cx + rr.r + e, rr.cy)}V381`;
    if (ancho === 1) d += tramo; else fino += tramo;
  }
  return { d, fino };
}
{
  add(`<!-- la cinta: cruza de rollo a rollo (el trazo del logo) y baja por los rodillos hacia el canto;
     dos cantos (la cinta tiene grueso). Capa propia: la página la rehace con los radios y la hace temblar -->`);
  const { d, fino } = caminoCinta(IZQ.r, DER.r);
  add(`<g id="cinta-tramos"${caja(125, 262, 430, 121)}><path id="cinta-tramo" d="${d}" stroke-width="1"/><path id="cinta-tramo-fino" d="${fino}" stroke-width=".3" opacity=".7"/></g>`);
  // rodillos guía: pestaña, cuerpo abombado, eje con su ranura (gira) y la sombra que echan
  RODILLOS.forEach((q, i) => {
    const sombra = (x, y) => enCirc(x, y, q.cx + 2.6, q.cy + 2.8, q.r + 1.6) && !enCirc(x, y, q.cx, q.cy, q.r + 1.4) && enRect(x, y, CRISTAL);
    let s = camino(trama({ caja: [q.cx - 12, q.cy - 12, 26, 26], angulo: 45, paso: 1, dentro: sombra, minimo: 0.6 }), ' stroke-width=".3"');
    s += circ(q.cx, q.cy, q.r + 1.4, ' stroke-width=".35"') + circ(q.cx, q.cy, q.r, ' stroke-width="1.1"');
    s += circ(q.cx, q.cy, 6.4, ' stroke-width=".5"') + circ(q.cx, q.cy, 2.4, ' stroke-width=".9"');
    s += `<g id="rodillo-${i ? 'der' : 'izq'}"${cajaCentrada(q.cx, q.cy, 3)}>${camino(linea(q.cx - 1.6, q.cy + 0.4, q.cx + 1.6, q.cy - 0.4), ' stroke-width=".4"')}</g>`;
    s += camino(tramaArcos({ cx: q.cx, cy: q.cy, r0: 3, r1: 8.6, paso: 0.6, dentro: (x, y) => !(enCirc(x, y, q.cx, q.cy, 6.9) && !enCirc(x, y, q.cx, q.cy, 5.9)), tono: (x, y) => clamp((x - q.cx + y - q.cy) / 9 + 0.45) }), ' stroke-width=".28"');
    s += camino(arco(q.cx, q.cy, 7.6, 200, 250), ' stroke-width=".4"');
    add(`<g>${s}</g>`);
  });
}

// --------------------------------------------------------------- carretes (giran)
function carrete(id, { cx, cy }) {
  let s = '';
  s += circ(cx, cy, BOBINA, ' stroke-width="1.4"');
  s += circ(cx, cy, BOBINA - 2.6, ' stroke-width=".6"');
  // moleteado fino del borde de la bobina
  const mol = trayecto();
  for (let k = 0; k < 120; k++) {
    const a = rad(k * 3);
    mol.m(cx + 37.9 * Math.cos(a), cy + 37.9 * Math.sin(a)); mol.l(cx + 39.3 * Math.cos(a), cy + 39.3 * Math.sin(a));
  }
  s += camino(mol.d, ' stroke-width=".22"');
  s += circ(cx, cy, 25.2, ' stroke-width=".3"') + circ(cx, cy, 23.6, ' stroke-width=".4"');
  // agujero de arrastre con seis dientes hacia dentro, biselados y con su sombra
  const R0 = 21.6;
  const dientes = [];
  let dd = '', bis = '';
  for (let k = 0; k < 6; k++) {
    const a = rad(30 + k * 60), ux = Math.cos(a), uy = Math.sin(a), vx = -uy, vy = ux;
    dientes.push([ux, uy, vx, vy]);
    const base = Math.sqrt(R0 * R0 - 2.6 * 2.6);
    const p = (r, b) => P(cx + ux * r + vx * b, cy + uy * r + vy * b);
    dd += `M${p(base, -2.6)}L${p(16.2, -2.1)}Q${p(14.8, 0)} ${p(16.2, 2.1)}L${p(base, 2.6)}`;
    bis += `M${p(base - 0.4, -1.7)}L${p(17.1, -1.35)}Q${p(16.1, 0)} ${p(17.1, 1.35)}L${p(base - 0.4, 1.7)}`;
  }
  s += circ(cx, cy, R0, ' stroke-width="1.6"') + circ(cx, cy, R0 - 1, ' stroke-width=".3"');
  s += camino(dd, ' stroke-width="1"') + camino(bis, ' stroke-width=".3"');
  const enDiente = (x, y, b0 = -3.1, b1 = 3.1) => dientes.some(([ux, uy, vx, vy]) => {
    const a = (x - cx) * ux + (y - cy) * uy, b = (x - cx) * vx + (y - cy) * vy;
    return a > 14.4 && b > b0 && b < b1;
  });
  // flanco en sombra de cada diente
  s += camino(trama({ caja: [cx - 22, cy - 22, 44, 44], angulo: 0, paso: 0.75, dentro: (x, y) => enCirc(x, y, cx, cy, R0 - 1.2) && enDiente(x, y, 0.9, 2.3), minimo: 0.5 }), ' stroke-width=".25"');
  const hueco = (x, y) => enCirc(x, y, cx, cy, R0 - 1.1) && !enDiente(x, y);
  s += camino(trama({ caja: [cx - 22, cy - 22, 44, 44], angulo: 45, paso: 1.4, dentro: hueco, minimo: 1 }), ' stroke-width=".42"');
  s += camino(trama({ caja: [cx - 22, cy - 22, 44, 44], angulo: -45, paso: 1.8, dentro: hueco, tono: (x, y) => clamp(0.4 + ((x - cx) + (y - cy)) / 30), minimo: 1 }), ' stroke-width=".38"');
  s += camino(trama({ caja: [cx - 22, cy - 22, 44, 44], angulo: 0, paso: 2.2, dentro: (x, y) => hueco(x, y) && !enCirc(x, y, cx, cy, 12), minimo: 1 }), ' stroke-width=".3" opacity=".8"');
  // cuatro ranuras en cruz (los radios del logo): bisel, fondo rayado y travesaños
  let ran = '', bisel = '', fondo = '';
  for (let k = 0; k < 4; k++) {
    const a = rad(k * 90), ux = Math.cos(a), uy = Math.sin(a), vx = -uy, vy = ux;
    const p = (r, b) => P(cx + ux * r + vx * b, cy + uy * r + vy * b);
    ran += `M${p(26, -2.5)}L${p(34.6, -2.5)}A2.5 2.5 0 0 1 ${p(34.6, 2.5)}L${p(26, 2.5)}A2.5 2.5 0 0 1 ${p(26, -2.5)}Z`;
    bisel += `M${p(26.4, -1.75)}L${p(34.6, -1.75)}A1.75 1.75 0 0 1 ${p(34.6, 1.75)}L${p(26.4, 1.75)}A1.75 1.75 0 0 1 ${p(26.4, -1.75)}Z`;
    fondo += `M${p(26.4, -1)}L${p(34.4, -1)}M${p(26.4, .4)}L${p(34.4, .4)}M${p(26.8, 1.5)}L${p(34, 1.5)}`;
    for (let q = 26.9; q < 34.6; q += 0.95) fondo += `M${p(q, -1.4)}L${p(q, 1.4)}`;
    // nervio entre ranuras, con su sombra
    const a2 = rad(k * 90 + 45), u2x = Math.cos(a2), u2y = Math.sin(a2), w2x = -u2y, w2y = u2x;
    ran += linea(cx + u2x * 27, cy + u2y * 27, cx + u2x * 34, cy + u2y * 34);
    bisel += linea(cx + u2x * 27.4 + w2x * 0.8, cy + u2y * 27.4 + w2y * 0.8, cx + u2x * 33.6 + w2x * 0.8, cy + u2y * 33.6 + w2y * 0.8);
    // marca del expulsor del molde
    const a3 = rad(k * 90 + 22);
    s += circ(cx + 30.8 * Math.cos(a3), cy + 30.8 * Math.sin(a3), 1.2, ' stroke-width=".3"');
  }
  s += camino(ran, ' stroke-width=".9"') + camino(bisel, ' stroke-width=".3"') + camino(fondo, ' stroke-width=".28"');
  // pinza de la cola de la cinta, en el borde de la bobina
  {
    const a = rad(118), ux = Math.cos(a), uy = Math.sin(a), vx = -uy, vy = ux;
    const p = (r, b) => P(cx + ux * r + vx * b, cy + uy * r + vy * b);
    s += camino(`M${p(BOBINA - .6, -5.4)}L${p(30.6, -3.6)}L${p(30.6, 3.6)}L${p(BOBINA - .6, 5.4)}M${p(33.4, -4.2)}L${p(33.4, 4.2)}`, ' stroke-width=".8"');
    let rayas = '';
    for (let b = -3.2; b <= 3.2; b += 0.8) rayas += `M${p(31.2, b)}L${p(33, b)}`;
    s += camino(rayas, ' stroke-width=".25"');
  }
  // tres puntos de molde junto al borde: dejan ver que gira
  let marcas = '';
  for (const g of [292, 299, 306]) marcas += `M${P(cx + 36.8 * Math.cos(rad(g)), cy + 36.8 * Math.sin(rad(g)))}h0`;
  s += camino(marcas, ' stroke-width="1.5"');
  return `<g id="${id}"${cajaCentrada(cx, cy, BOBINA + 1.5)} data-cx="${cx}" data-cy="${cy}">${s}</g>`;
}
add(`<!-- carretes: giran sobre su centro (el de los rollos); su caja está centrada en él -->`);
add(carrete('carrete-izq', IZQ));
add(carrete('carrete-der', DER));
// sombra fija de la bobina, que no gira con ella
for (const c of [IZQ, DER]) {
  let d = '';
  for (let q = 23.4; q < 37.6; q += R(0.8, 1.3)) d += arco(c.cx, c.cy, q, R(-5, 15), R(95, 125));
  add(camino(d, ' stroke-width=".28" opacity=".55"'));
}

// ------------------------------------------- el plástico de la ventana, encima
add(`<!-- el plástico de la ventana, por encima de todo lo de dentro: reflejos, arañazos,
     remolinos de limpiarlo con la manga, huella, un pelo y polvo -->`);
{
  // reflejos: dos haces de rayas paralelas y un velo cruzando entre los rollos
  const haz = (x0, y0, ang, n, lmin, lmax) => {
    const t = trayecto(), a = rad(ang), ux = Math.cos(a), uy = Math.sin(a);
    for (let k = 0; k < n; k++) {
      const off = k * R(1.4, 2.8), x = x0 + off * -uy + R(-2, 2) * ux, y = y0 + off * ux + R(-2, 2) * uy;
      let l = 0;
      const max = R(lmin, lmax);
      while (l < max && enRect(x + ux * (l + 1), y + uy * (l + 1), CRISTAL, -2)) l += 1;
      if (l > 2) { t.m(x, y); t.l(x + ux * l, y + uy * l); }
    }
    return t.d;
  };
  // los dos grupos de reflejos van en capas propias: brillan cuando pasa el barrido
  const hazIzq = haz(122, 271, -47.9, 14, 10, 52), hazDer = haz(522, 380, -47.5, 9, 8, 36);
  add(`<g id="reflejo-izq"${caja(117, 217, 70, 72)}>${camino('M124 266L162 224M131 276L173 229.6M137.6 283.4L151 268.6', ' stroke-width=".9" opacity=".9"')}${camino(hazIzq, ' stroke-width=".25" opacity=".8"')}${camino(arco(136, 236, 15.4, 190, 262) + arco(136, 236, 13.8, 200, 250), ' stroke-width=".45" opacity=".85"')}</g>`);
  add(`<g id="reflejo-der"${caja(505, 330, 58, 51)}>${camino('M526 378L556 345.4M534 379.4L558.8 352.4', ' stroke-width=".9" opacity=".9"')}${camino(hazDer, ' stroke-width=".25" opacity=".8"')}</g>`);
  add(camino(haz(318, 380, -64, 6, 60, 150), ' stroke-width=".3" opacity=".45" stroke-dasharray="11 3 2 3 24 4"'));
  // arañazos finos del plástico
  const ar = trayecto();
  for (let i = 0, hechos = 0; hechos < 70 && i < 2000; i++) {
    const x = R(120, 560), y = R(220, 378), a = rad(R(-180, 180)), l = R(2.5, 15);
    const x2 = x + l * Math.cos(a), y2 = y + l * Math.sin(a);
    if (!enRect(x, y, CRISTAL, -2) || !enRect(x2, y2, CRISTAL, -2)) continue;
    ar.m(x, y); ar.l((x + x2) / 2 + R(-0.4, 0.4), (y + y2) / 2 + R(-0.4, 0.4)); ar.l(x2, y2);
    hechos++;
  }
  add(camino(ar.d, ' stroke-width=".22" opacity=".6"'));
  // remolinos: arcos cortos alrededor de tres centros
  let rem = '';
  for (const [cx, cy, r0, r1, n] of [[262, 330, 30, 70, 26], [470, 252, 18, 46, 18], [372, 318, 12, 34, 14]]) {
    for (let i = 0; i < n; i++) {
      const r = R(r0, r1), a0 = R(-180, 180), a1 = a0 + R(8, 34);
      const ok = [a0, a1].every((a) => enRect(cx + r * Math.cos(rad(a)), cy + r * Math.sin(rad(a)), CRISTAL, -2));
      if (ok) rem += arco(cx, cy, r, a0, a1);
    }
  }
  add(camino(rem, ' stroke-width=".2" opacity=".45"'));
  // huella dactilar en el cristal
  let huella = '';
  for (let k = 1; k <= 13; k++) {
    const dash = `${f(R(4, 12))} ${f(R(1, 3))} ${f(R(2, 8))} ${f(R(1.5, 4))}`;
    huella += `<ellipse cx="527" cy="250" rx="${f(k * 1.9)}" ry="${f(k * 2.4)}" transform="rotate(24 527 250)" stroke-dasharray="${dash}"/>`;
  }
  add(`<g stroke-width=".4" opacity=".3">${huella}</g>`);
  // un pelo y motas de polvo
  add(camino('M180 236c4-3 7 2 11-1s6-5 9-2 5 1 7-1', ' stroke-width=".4" opacity=".7"'));
  add(camino(punteado({ n: 16, caja: [120, 220, 440, 158], dentro: (x, y) => enRect(x, y, CRISTAL, -3) }), ' stroke-width="1.5" opacity=".8"'));
  add(camino('M392 338h0M206 372h0M471 230h0', ' stroke-width="1.6" opacity=".8"'));
}

// ------------------------------------------------------- canto inferior (trapecio)
add(`<!-- canto inferior: filo, rejillas, agujeros de posición y las tres aberturas -->`);
add(camino('M106 407H574', ' stroke-width="1.4"'));
add(camino('M106 410.6H574M106 407V478.6M574 407V478.6', ' stroke-width=".6"'));
{
  let d = '';
  for (let x = 108; x < 573; x += R(1.6, 2.2)) d += `M${f(x)} 407.9V${f(R(409.6, 410.2))}`;
  add(camino(d, ' stroke-width=".35" opacity=".8"'));
  // lado derecho del escalón en sombra
  const zona = (x, y) => enZonaBaja(x, y) && y > 411 && enCara(x, y) && !enHueco(x, y) && !enTornillo(x, y, 2) && !rejillas.some((q) => enRect(x, y, q, 2)) && !AGUJEROS.some(([cx, cy]) => enCirc(x, y, cx, cy, 8.5));
  add(camino(trama({ caja: [100, 404, 480, 78], angulo: 70, paso: 2.1, dentro: zona, tono: (x, y) => (x - 380) / 220 + (y - 440) / 120 }), ' stroke-width=".4" opacity=".8"'));
  add(camino(trama({ caja: [100, 404, 480, 78], angulo: -20, paso: 2.6, dentro: zona, tono: (x, y) => (x - 460) / 160 + (y - 450) / 90 }), ' stroke-width=".3" opacity=".7"'));
}
{
  let d = '', h = '';
  for (const q of rejillas) {
    d += rrect(q);
    h += linea(q.x + 2, q.y + 2.2, q.x + q.w - 2, q.y + 2.2) + linea(q.x + 2, q.y + 3.9, q.x + q.w - 2, q.y + 3.9);
    h += linea(q.x + 1.2, q.y + q.h + 0.8, q.x + q.w - 0.4, q.y + q.h + 0.8);
  }
  add(camino(d, ' stroke-width=".8"') + camino(h, ' stroke-width=".35"'));
}
for (const [cx, cy] of AGUJEROS) {
  add(`<g>${circ(cx, cy, 6.5, ' stroke-width="1.1"')}${circ(cx, cy, 3.2, ' stroke-width=".6"')}${camino(trama({ caja: [cx - 7, cy - 7, 14, 14], angulo: 45, paso: 1.1, dentro: (x, y) => enCirc(x, y, cx, cy, 5.6) && !enCirc(x, y, cx, cy, 2.4) && (x - cx) + (y - cy) < 4, minimo: .8 }), ' stroke-width=".35"')}${camino(trama({ caja: [cx - 3, cy - 3, 6, 6], angulo: -45, paso: 0.7, dentro: (x, y) => enCirc(x, y, cx, cy, 2.6), minimo: .4 }), ' stroke-width=".3"')}</g>`);
}
{
  const [h1, , h3] = HUECOS;
  for (const q of HUECOS) add(camino(rrect(q), ' stroke-width="1.6"') + camino(rrect({ x: q.x + 3, y: q.y + 3, w: q.w - 6, h: q.h - 6, r: q.r - 3 }), ' stroke-width=".55"'));
  // contenido: cinta, blindaje, fieltro con su lámina, cabrestantes y pines guía
  const banda = (y) => y > CINTA_Y - 1.5 && y < CINTA_Y + 3.5;
  const fieltro = { x: 320, y: 447.4, w: 40, h: 15, r: 1.5 };
  const blindaje = { x: 307, y: 438, w: 66, h: 24.6, r: 1 };
  const capstan = [[211, 444], [469, 444]];
  const guias = [[193, 467.6], [487, 467.6]];
  // la lámina: arco de muelle que baja hasta apoyarse en el fieltro
  const muelle = (x) => 435.6 + 11 * Math.exp(-(((x - 340) / 19) ** 2));
  const enMuelle = (x, y) => x > 297 && x < 383 && y > muelle(x) - 1 && y < muelle(x) + 2.8;
  const postes = [{ x: 295.4, y: 431.4, w: 5.4, h: 8.4, r: 0.6 }, { x: 379.2, y: 431.4, w: 5.4, h: 8.4, r: 0.6 }];
  const interiores = HUECOS.map((q) => ({ x: q.x + 3, y: q.y + 3, w: q.w - 6, h: q.h - 6, r: q.r - 3 }));
  const libre = (x, y) => interiores.some((q) => enRect(x, y, q))
    && !banda(y) && !enRect(x, y, blindaje, 0.8) && !enMuelle(x, y) && !postes.some((q) => enRect(x, y, q, 0.8))
    && !capstan.some(([cx, cy]) => enCirc(x, y, cx, cy, 9.5)) && !guias.some(([cx, cy]) => enCirc(x, y, cx, cy, 6.2));
  add(`<!-- aberturas a contraluz: rayado cruzado denso, más cerrado bajo el borde de arriba -->`);
  add(camino(trama({ caja: [176, 420, 330, 58], angulo: 40, paso: 1.5, dentro: libre }), ' stroke-width=".42"'));
  add(camino(trama({ caja: [176, 420, 330, 58], angulo: -50, paso: 2, dentro: libre, tono: () => 0.75 }), ' stroke-width=".38"'));
  add(camino(trama({ caja: [176, 420, 330, 58], angulo: 0, paso: 1.1, dentro: libre, tono: (x, y) => 1 - (y - 425) / 13, minimo: 1 }), ' stroke-width=".3"'));
  // blindaje metálico detrás del fieltro: chapa con pestañas, cepillado vertical y remache
  add(`<!-- blindaje magnético, fieltro de presión y su lámina de muelle -->`);
  add(camino(rrect(blindaje), ' stroke-width=".8"') + camino('M309.6 440.6V462M370.4 440.6V462', ' stroke-width=".35"'));
  add(camino(trama({ caja: [blindaje.x, blindaje.y, blindaje.w, blindaje.h], angulo: 90, paso: 0.9, dentro: (x, y) => enRect(x, y, blindaje, -0.8) && !enRect(x, y, fieltro, 1.2) && !enMuelle(x, y) && !banda(y), tono: (x) => 0.35 + 0.5 * Math.abs(x - 340) / 33, minimo: 0.8 }), ' stroke-width=".22"'));
  add(circ(313.4, 443.6, 1.4, ' stroke-width=".5"') + circ(366.6, 443.6, 1.4, ' stroke-width=".5"') + camino('M312.6 443.2h1.4M365.8 443.2h1.4', ' stroke-width=".3"'));
  // fieltro: contorno, pelusa y fibras
  // el fieltro (con su pelusa) va en una capa propia: vibra con la cinta
  const fieltroSvg = camino(rrect(fieltro), ' stroke-width=".9"') + camino(punteado({ n: 150, caja: [fieltro.x, fieltro.y, fieltro.w, fieltro.h], dentro: (x, y) => enRect(x, y, fieltro, -1) }), ' stroke-width=".8"');
  const pelusa = trayecto();
  for (let i = 0; i < 70; i++) {
    const x = R(fieltro.x + 1.2, fieltro.x + fieltro.w - 1.2), y = R(fieltro.y + 1.2, fieltro.y + fieltro.h - 1.2), a = R(0, Math.PI * 2), l = R(0.8, 2.2);
    pelusa.m(x, y); pelusa.l(x + l * Math.cos(a), y + l * Math.sin(a));
  }
  for (let x = fieltro.x + 1; x < fieltro.x + fieltro.w; x += R(1.2, 2.2)) { pelusa.m(x, fieltro.y + fieltro.h); pelusa.l(x + R(-0.6, 0.6), fieltro.y + fieltro.h + R(0.5, 1.2)); }
  add(`<g id="fieltro"${caja(fieltro.x - 2, fieltro.y - 2, fieltro.w + 4, fieltro.h + 4)}>${fieltroSvg}${camino(pelusa.d, ' stroke-width=".25"')}</g>`);
  // lámina de muelle: dos cantos, brillo y el rayado de su cara de abajo
  const lm = trayecto(), lb = trayecto(), br = trayecto();
  for (let x = 298; x <= 382; x += 2) { if (x === 298) { lm.m(x, muelle(x)); lb.m(x, muelle(x) + 1.8); } else { lm.l(x, muelle(x)); lb.l(x, muelle(x) + 1.8); } }
  for (let x = 304; x <= 334; x += 2) { if (x === 304) br.m(x, muelle(x) + 0.7); else br.l(x, muelle(x) + 0.7); }
  add(camino(lm.d, ' stroke-width=".9"') + camino(lb.d, ' stroke-width=".7"') + camino(br.d, ' stroke-width=".25"'));
  const sombraMuelle = trayecto();
  for (let x = 340; x <= 380; x += 0.9) { sombraMuelle.m(x, muelle(x) + 0.5); sombraMuelle.l(x, muelle(x) + 1.4); }
  add(camino(sombraMuelle.d, ' stroke-width=".22"'));
  add(camino(postes.map((q) => rrect(q)).join('') + 'M296.4 435.6h3.4M380.2 435.6h3.4', ' stroke-width=".7"'));
  // la cinta pasa de lado a lado por las tres aberturas, rozando el fieltro y los pines
  add(camino(`M${f(h1.x + 3)} ${CINTA_Y}H${f(h3.x + h3.w - 3)}M${f(h1.x + 3)} ${CINTA_Y + 2}H${f(h3.x + h3.w - 3)}`, ' stroke-width=".9"'));
  /* el grano de la cinta (raya discontinua del centro): empieza un periodo del
   * discontinuo antes, tapado por su recorte, para que la página lo deslice sin
   * que se vea el empalme (data-desborde; la página pasa el recorte a un marco quieto) */
  const GRANO = 30, gx0 = h1.x + 3 - 1.5, gx1 = h3.x + h3.w - 3 + 1;
  add(`<g id="cinta-grano"${caja(gx0, CINTA_Y - 1, gx1 - gx0, 4)} data-desborde="${GRANO}" clip-path="url(#acs-grano-recorte)"><clipPath id="acs-grano-recorte"><rect x="${f(gx0)}" y="${CINTA_Y - 1}" width="${f(gx1 - gx0)}" height="4"/></clipPath>`
    + camino(`M${f(h1.x + 3 - GRANO)} ${CINTA_Y + 1}H${f(h3.x + h3.w - 3)}`, ' stroke-width=".2" opacity=".7" stroke-dasharray="18 2 7 3"') + '</g>');
  // cabrestantes: agujero hondo con su casquillo
  capstan.forEach(([cx, cy], i) => {
    let s = circ(cx, cy, 8.4, ' stroke-width="1"') + circ(cx, cy, 7.4, ' stroke-width=".3"') + circ(cx, cy, 4.2, ' stroke-width=".7"');
    s += camino(tramaArcos({ cx, cy, r0: 4.8, r1: 7.9, paso: 0.55, dentro: () => true, tono: (x, y) => clamp(0.5 - ((x - cx) + (y - cy)) / 12) }), ' stroke-width=".25"');
    // el fondo rayado del agujero va en su capa: es el eje que gira
    s += `<g id="cabrestante-${i ? 'der' : 'izq'}"${cajaCentrada(cx, cy, 4.5)}>`
      + camino(trama({ caja: [cx - 4, cy - 4, 8, 8], angulo: 45, paso: 0.6, dentro: (x, y) => enCirc(x, y, cx, cy, 3.6), minimo: 0.4 }), ' stroke-width=".3"')
      + camino(trama({ caja: [cx - 4, cy - 4, 8, 8], angulo: -45, paso: 0.8, dentro: (x, y) => enCirc(x, y, cx, cy, 3.6), minimo: 0.4 }), ' stroke-width=".25"') + '</g>';
    add(`<g>${s}</g>`);
  });
  // pines guía: pestaña, brillo vertical y sombra en arcos
  for (const [cx, cy] of guias) {
    let s = circ(cx, cy, 5.6, ' stroke-width=".4"') + circ(cx, cy, 4.2, ' stroke-width=".9"') + circ(cx, cy, 1.2, ' stroke-width=".8"');
    s += camino(tramaArcos({ cx, cy, r0: 1.8, r1: 3.8, paso: 0.45, dentro: () => true, tono: (x, y) => clamp(((x - cx) + (y - cy)) / 5 + 0.4), minimo: 0.6 }), ' stroke-width=".22"');
    s += camino(arco(cx, cy, 3, 200, 245), ' stroke-width=".35"');
    add(`<g>${s}</g>`);
  }
}

add(`</svg>`);
const salida = o.join('\n') + '\n';
const destino = process.argv[2] || path.join(__dirname, '..', 'public', 'img', 'acerca-casete.svg');
fs.writeFileSync(destino, salida);
console.log(`${Buffer.byteLength(salida)} bytes`);
