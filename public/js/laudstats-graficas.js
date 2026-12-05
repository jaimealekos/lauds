// Motor de gráficas de laudstats: funciones puras que devuelven marcado (SVG
// o HTML) y su tabla equivalente, sin tocar el DOM ni usar Math.random ni el
// reloj. Porta web/charts.js de starsmusic (líneas 91-330); el
// interactivo (tooltip, alternar tabla) vive en laudstats-pantalla, que
// inyecta este marcado y engancha los eventos sobre las «zonas» (data-*) que
// dejan aquí abajo la línea, el mapa de calor y el reloj.

import { esc } from './fmt.js';
import { texto } from './idiomas.js';

/** Paleta de series de color (charts.js:12-13). */
export const SERIES = [
  '#3987e5', '#d95926', '#199e70', '#c98500',
  '#d55181', '#008300', '#9085e9', '#e66767',
];

/** Color de acento, usado por la chispa y por defecto en detalles sueltos
 *  (charts.js:14). */
export const ACENTO = '#e8c268';

// Los siete días, lunes primero, con la clave interna que enlaza con las
// claves de traducción stats.dias.* (nunca se pinta la clave, solo el texto()
// que devuelve).
const DIAS = ['lun', 'mar', 'mie', 'jue', 'vie', 'sab', 'dom'];
const diaCorto = (indice) => texto(`stats.dias.${DIAS[indice]}`);

function maxDe(valores) {
  let m = 0;
  for (const v of valores) if (v > m) m = v;
  return m;
}

/** Número corto, con punto decimal siempre: 12345 → '12.3k'; 12.34 → '12.3';
 *  12000 → '12k'; 9999 → '9999'. Igual que Charts.fnum (charts.js:34-37). */
export function fnum(n) {
  if (n >= 10000) return `${(n / 1000).toFixed(1).replace('.0', '')}k`;
  return String(Math.round(n * 10) / 10);
}

/** Paso «bonito» de eje (1, 2, 5 o 10 por potencia de diez). charts.js:26-32. */
export function pasoBonito(max, tramos = 4) {
  const crudo = max / (tramos || 4);
  const pot = 10 ** Math.floor(Math.log10(crudo || 1));
  const norm = crudo / pot;
  const paso = norm <= 1 ? 1 : norm <= 2 ? 2 : norm <= 5 ? 5 : 10;
  return paso * pot;
}

/** Tabla equivalente de cualquier gráfica. */
export function tablaHtml({ columnas, filas }) {
  const cab = columnas.map((c) => `<th>${esc(c)}</th>`).join('');
  const cuerpo = filas
    .map((fila) => `<tr>${fila.map((v) => `<td>${esc(v)}</td>`).join('')}</tr>`)
    .join('');
  return `<table class="ls-tabla"><thead><tr>${cab}</tr></thead><tbody>${cuerpo}</tbody></table>`;
}

/**
 * Línea con área. etiquetas: string[]; series: [{nombre, valores, color?}].
 * opts: {alto=240, area=true, id='ls-deg'}.
 */
export function linea(etiquetas, series, opts = {}) {
  const alto = opts.alto ?? 240;
  const area = opts.area !== false;
  const id = opts.id ?? 'ls-deg';
  const ancho = 720;
  const m = { t: 14, r: 12, b: 26, l: 40 };
  const iw = ancho - m.l - m.r;
  const ih = alto - m.t - m.b;

  // String(...), no esc(): tabla.filas la escapa tablaHtml al convertirla a
  // HTML (contrato, línea 128); escapar aquí la dejaría doblemente escapada.
  const columnas = ['', ...series.map((s) => String(s.nombre))];
  const filas = etiquetas.map((etq, i) => [String(etq), ...series.map((s) => fnum(s.valores[i]))]);

  // Vacío: sin categorías o sin series no hay nada que dibujar (bullet
  // «estado vacío» del contrato).
  if (etiquetas.length === 0 || series.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  let max = 0;
  for (const s of series) max = Math.max(max, maxDe(s.valores));
  if (!max) max = 1;
  const paso = pasoBonito(max);
  const techo = Math.ceil(max / paso) * paso;

  let rejilla = '';
  for (let g = 0; g <= techo; g += paso) {
    const y = m.t + ih - (ih * g) / techo;
    rejilla += `<line x1="${m.l}" x2="${ancho - m.r}" y1="${y}" y2="${y}" class="ls-eje"/>`;
    rejilla += `<text x="${m.l - 6}" y="${y + 3}" text-anchor="end" class="ls-eje">${fnum(g)}</text>`;
  }

  const cadaX = Math.max(1, Math.ceil(etiquetas.length / 8));
  let ejeX = '';
  etiquetas.forEach((etq, i) => {
    if (i % cadaX) return;
    const x = m.l + (etiquetas.length < 2 ? 0 : (iw * i) / (etiquetas.length - 1));
    ejeX += `<text x="${x}" y="${alto - 8}" text-anchor="middle" class="ls-eje">${esc(etq)}</text>`;
  });

  let capas = '';
  series.forEach((s, si) => {
    const color = s.color || SERIES[si % SERIES.length];
    const pts = s.valores.map((v, i) => {
      const x = m.l + (s.valores.length < 2 ? 0 : (iw * i) / (s.valores.length - 1));
      const y = m.t + ih - (ih * v) / techo;
      return [x, y];
    });
    const lineaD = `M${pts.map((p) => `${p[0]},${p[1]}`).join('L')}`;
    if (si === 0 && area) {
      const primero = pts[0];
      const ultimo = pts[pts.length - 1];
      const areaD = `${lineaD}L${ultimo[0]},${m.t + ih}L${primero[0]},${m.t + ih}Z`;
      // opts.id se escapa en los DOS sitios donde aparece (el id del
      // <linearGradient> y el url(#...) que lo referencia) o en ninguno: si
      // solo uno escapase una comilla, el degradado dejaría de encontrarse.
      const idEsc = esc(id);
      capas += `<defs><linearGradient id="${idEsc}" x1="0" y1="0" x2="0" y2="1">`
        + `<stop offset="0%" stop-color="${color}" stop-opacity="0.25"/>`
        + `<stop offset="100%" stop-color="${color}" stop-opacity="0"/>`
        + '</linearGradient></defs>'
        + `<path d="${areaD}" fill="url(#${idEsc})"/>`;
    }
    capas += `<path d="${lineaD}" fill="none" stroke="${color}" stroke-width="2" `
      + 'stroke-linejoin="round" stroke-linecap="round"/>';
  });

  // Zonas de tooltip: un círculo transparente por etiqueta, que laudstats-
  // pantalla usa para saber sobre qué índice está el ratón.
  let zonas = '';
  etiquetas.forEach((_, i) => {
    const x = m.l + (etiquetas.length < 2 ? 0 : (iw * i) / (etiquetas.length - 1));
    zonas += `<circle class="ls-zona" data-i="${i}" cx="${x}" cy="${m.t + ih / 2}" r="10"/>`;
  });

  const dibujo = `<svg viewBox="0 0 ${ancho} ${alto}" role="img" `
    + `aria-label="${texto('stats.grafLinea')}">${rejilla}${ejeX}${capas}${zonas}</svg>`;

  return { dibujo, tabla: { columnas, filas } };
}

/** Barras horizontales. filas: [{nombre, valor, extra?, icono?}].
 *  `icono` es HTML ya montado (el logo de una emisora) que se pinta dentro de
 *  `.ls-quien` antes del nombre. opts: {unidad='', titulo=''}. */
export function barras(filas, opts = {}) {
  const unidad = opts.unidad ?? '';
  const titulo = opts.titulo ?? '';
  const columnas = [titulo, unidad || 'n'];
  const tablaFilas = filas.map((f) => [String(f.nombre), fnum(f.valor)]);

  if (filas.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  let max = 0;
  for (const f of filas) max = Math.max(max, f.valor);

  const etiqueta = titulo || texto('stats.ranking');
  const items = filas.map((f, i) => {
    const pct = (max ? (100 * f.valor) / max : 0).toFixed(1);
    const valorTxt = `${fnum(f.valor)}${unidad ? ` ${esc(unidad)}` : ''}`;
    const tituloAttr = f.extra ? ` title="${esc(f.extra)}"` : '';
    // ls-barra va anidada dentro de ls-quien (como .quien en charts.js:211-213):
    // su width:<pct>% es relativo al ancho de ls-quien, no al del <li> entero,
    // si no la barra del primer puesto (100%) sangra por el lado del valor.
    return `<li${tituloAttr}><span class="ls-pos">${i + 1}</span>`
      + '<span class="ls-quien">'
      + (f.icono || '')
      + `<span class="ls-nombre">${esc(f.nombre)}</span>`
      + `<span class="ls-barra" style="width:${pct}%"></span>`
      + '</span>'
      + `<span class="ls-valor">${valorTxt}</span></li>`;
  }).join('');

  const dibujo = `<ol class="ls-ranking" role="img" aria-label="${esc(etiqueta)}">${items}</ol>`;
  return { dibujo, tabla: { columnas, filas: tablaFilas } };
}

/** Mapa de calor 7×24 (lunes primero). */
export function calor(matriz) {
  const columnas = [texto('stats.dia'), ...Array.from({ length: 24 }, (_, h) => String(h))];
  const filas = matriz.map((fila, d) => [diaCorto(d), ...fila.map(String)]);

  // Vacío: sin filas (matriz.length === 0). Una matriz con filas pero toda a
  // cero SÍ se dibuja (168 celdas al mínimo de luz): así lo exige el criterio
  // 7 del contrato.
  if (matriz.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  const ancho = 720;
  const alto = 210;
  const m = { t: 6, r: 8, b: 22, l: 34 };
  const cw = (ancho - m.l - m.r) / 24;
  const ch = (alto - m.t - m.b) / 7;

  let max = 0;
  for (const fila of matriz) max = Math.max(max, maxDe(fila));

  let rects = '';
  let ejes = '';
  for (let d = 0; d < 7; d++) {
    ejes += `<text x="${m.l - 7}" y="${m.t + d * ch + ch / 2 + 3}" text-anchor="end" `
      + `class="ls-eje">${diaCorto(d)}</text>`;
    for (let h = 0; h < 24; h++) {
      const v = matriz[d][h];
      const f = max ? v / max : 0;
      const luz = f ** 0.6;
      const relleno = v === 0
        ? 'rgba(255,255,255,0.03)'
        : `rgba(232,194,104,${(0.08 + 0.9 * luz).toFixed(3)})`;
      rects += `<rect x="${m.l + h * cw + 1}" y="${m.t + d * ch + 1}" width="${cw - 2}" `
        + `height="${ch - 2}" rx="3" fill="${relleno}" data-dia="${d}" data-hora="${h}" data-v="${v}"/>`;
    }
  }
  for (let h = 0; h < 24; h += 3) {
    ejes += `<text x="${m.l + h * cw + cw / 2}" y="${alto - 6}" text-anchor="middle" `
      + `class="ls-eje">${String(h).padStart(2, '0')}</text>`;
  }

  const dibujo = `<svg viewBox="0 0 ${ancho} ${alto}" role="img" `
    + `aria-label="${texto('stats.mapaCalor')}">${ejes}${rects}</svg>`;
  return { dibujo, tabla: { columnas, filas } };
}

/** Reloj radial de 24 sectores. */
export function reloj(horas) {
  const columnas = [texto('stats.hora'), texto('stats.colEscuchas')];
  const filas = horas.map((v, h) => [`${String(h).padStart(2, '0')}:00`, String(v)]);

  if (horas.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  const r0 = 38;
  const r1 = 116;
  const ANILLO = 15;
  const TIPO = 10.5;
  const MARGEN = Math.ceil(ANILLO + TIPO + 6);
  const S = 2 * (r1 + MARGEN);
  const cx = S / 2;
  const cy = S / 2;
  const max = maxDe(horas) || 1;

  let sectores = '';
  for (let h = 0; h < 24; h++) {
    const v = horas[h] ?? 0;
    const a0 = (h / 24) * Math.PI * 2 - Math.PI / 2 + 0.012;
    const a1 = ((h + 1) / 24) * Math.PI * 2 - Math.PI / 2 - 0.012;
    const rr = r0 + (r1 - r0) * (v / max) ** 0.7;
    const d = `M${cx + r0 * Math.cos(a0)},${cy + r0 * Math.sin(a0)}`
      + `A${r0},${r0} 0 0 1 ${cx + r0 * Math.cos(a1)},${cy + r0 * Math.sin(a1)}`
      + `L${cx + rr * Math.cos(a1)},${cy + rr * Math.sin(a1)}`
      + `A${rr},${rr} 0 0 0 ${cx + rr * Math.cos(a0)},${cy + rr * Math.sin(a0)}Z`;
    const alfa = (0.16 + (0.7 * v) / max).toFixed(3);
    sectores += `<path d="${d}" fill="rgba(232,194,104,${alfa})" data-hora="${h}" data-v="${v}"/>`;
  }

  let cardinales = '';
  for (const [h, rotulo] of [[0, '00'], [6, '06'], [12, '12'], [18, '18']]) {
    const a = (h / 24) * Math.PI * 2 - Math.PI / 2;
    const x = cx + (r1 + ANILLO) * Math.cos(a);
    const y = cy + (r1 + ANILLO) * Math.sin(a) + TIPO * 0.35;
    cardinales += `<text x="${x}" y="${y}" text-anchor="middle" class="ls-eje">${rotulo}</text>`;
  }

  const dibujo = `<svg viewBox="0 0 ${S} ${S}" role="img" `
    + `aria-label="${texto('stats.relojEscucha')}">${sectores}${cardinales}</svg>`;
  return { dibujo, tabla: { columnas, filas } };
}

/** Donut. piezas: [{nombre, valor, color?}]. opts: {centro='', subcentro=''}. */
export function donut(piezas, opts = {}) {
  const columnas = [texto('stats.parte'), texto('stats.valor')];
  const filas = piezas.map((p) => [String(p.nombre), fnum(p.valor)]);

  if (piezas.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  const S = 190;
  const cx = S / 2;
  const cy = S / 2;
  const r = 74;
  const grosor = 16;
  const hueco = 0.03;

  let total = 0;
  for (const p of piezas) total += p.valor;
  if (!total) total = 1;

  let arcos = '';
  let angulo = -Math.PI / 2;
  piezas.forEach((p, i) => {
    const frac = p.valor / total;
    const a1 = angulo + frac * Math.PI * 2;
    const grande = frac > 0.5 ? 1 : 0;
    if (frac > 0.001) {
      const color = p.color || SERIES[i % SERIES.length];
      arcos += `<path d="M${cx + r * Math.cos(angulo + hueco)},${cy + r * Math.sin(angulo + hueco)}`
        + `A${r},${r} 0 ${grande} 1 ${cx + r * Math.cos(a1 - hueco)},${cy + r * Math.sin(a1 - hueco)}" `
        + `fill="none" stroke="${color}" stroke-width="${grosor}" stroke-linecap="round"/>`;
    }
    angulo = a1;
  });

  const centro = `<text x="${cx}" y="${cy + 2}" text-anchor="middle">${esc(opts.centro || '')}</text>`;
  const subcentro = `<text x="${cx}" y="${cy + 20}" text-anchor="middle" `
    + `class="ls-eje">${esc(opts.subcentro || '')}</text>`;

  const dibujo = `<svg viewBox="0 0 ${S} ${S}" role="img" `
    + `aria-label="${texto('stats.donut')}">${arcos}${centro}${subcentro}</svg>`;
  return { dibujo, tabla: { columnas, filas } };
}

/** Chispa de 120×34. */
export function chispa(valores, color = ACENTO) {
  const columnas = ['', texto('stats.valor')];
  const filas = valores.map((v, i) => [String(i + 1), fnum(v)]);

  if (valores.length === 0) {
    return { dibujo: '', tabla: { columnas, filas: [] } };
  }

  const W = 120;
  const H = 34;
  const max = maxDe(valores) || 1;
  const pts = valores.map((v, i) => {
    const x = ((W - 4) * i) / Math.max(1, valores.length - 1) + 2;
    const y = H - 4 - ((H - 8) * v) / max;
    return [x, y];
  });
  const d = `M${pts.map((p) => `${p[0]},${p[1]}`).join('L')}`;

  const dibujo = `<svg viewBox="0 0 ${W} ${H}" style="width:120px" role="img" `
    + `aria-label="${texto('stats.chispa')}">`
    + `<path d="${d}" fill="none" stroke="${esc(color)}" stroke-width="1.6" `
    + 'stroke-linecap="round" opacity="0.9"/></svg>';
  return { dibujo, tabla: { columnas, filas } };
}
