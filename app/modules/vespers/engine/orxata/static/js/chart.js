// Gráfico de barras en espejo y tabla accesible (docs/UI.md §13.2).
// Módulo puro: recibe los puntos y las medidas y devuelve cadenas de SVG y HTML.
// No toca el DOM; la interacción (tooltip, teclado) la monta quien lo usa.

import { bytes } from "./format.js";

const MESES = ["ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"];
const MESES_LARGOS = [
  "enero", "febrero", "marzo", "abril", "mayo", "junio",
  "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre",
];
const DIAS = ["dom", "lun", "mar", "mié", "jue", "vie", "sáb"];

// Márgenes del gráfico (docs/UI.md §13.2).
const ML = 64;
const MR = 8;
const MT = 8;
const MB = 24;

function pad2(n) {
  return String(n).padStart(2, "0");
}

function esc(value) {
  return String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

// Redondeo a milésimas para no arrastrar decimales largos en el SVG.
function r3(x) {
  return Math.round(x * 1000) / 1000;
}

// Escala superior "bonita" (1, 2, 5 o 10 por potencia de 1024).
export function scaleTop(maxValue) {
  const m = Number.isFinite(maxValue) && maxValue > 0 ? maxValue : 0;
  if (m === 0) {
    return 1024;
  }
  let unit = 1;
  for (let k = 0; k < 4 && m / unit >= 1024; k += 1) {
    unit *= 1024;
  }
  const v = m / unit;
  const p = 10 ** Math.floor(Math.log10(v));
  const f = v / p;
  const nf = f <= 1 ? 1 : f <= 2 ? 2 : f <= 5 ? 5 : 10;
  return nf * p * unit;
}

function maxValue(points) {
  return points.reduce((m, p) => Math.max(m, p.up || 0, p.down || 0), 0);
}

function sumValue(points, key) {
  return points.reduce((s, p) => s + (p[key] || 0), 0);
}

// Etiqueta del eje X según la granularidad (docs/UI.md §13.2).
export function axisLabel(epoch, granularity) {
  const d = new Date(epoch * 1000);
  if (granularity === "hour") {
    const h = d.getHours();
    return h === 0 ? `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}` : `${h} h`;
  }
  if (granularity === "day") {
    return d.getDate() === 1 ? MESES[d.getMonth()] : String(d.getDate());
  }
  return d.getMonth() === 0 ? String(d.getFullYear()) : MESES[d.getMonth()];
}

// Fecha completa de la tabla accesible.
export function rowDate(epoch, granularity) {
  const d = new Date(epoch * 1000);
  if (granularity === "hour") {
    return `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}/${d.getFullYear()} ${pad2(d.getHours())}:00`;
  }
  if (granularity === "day") {
    return `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}/${d.getFullYear()}`;
  }
  return `${MESES_LARGOS[d.getMonth()]} ${d.getFullYear()}`;
}

// Rango de un punto para el tooltip (docs/UI.md §13.2).
export function rangeLabel(epoch, granularity) {
  const d = new Date(epoch * 1000);
  if (granularity === "hour") {
    const end = new Date((epoch + 3600) * 1000);
    return `${DIAS[d.getDay()]} ${pad2(d.getDate())}/${pad2(d.getMonth() + 1)} ${pad2(d.getHours())}:00–${pad2(end.getHours())}:00`;
  }
  if (granularity === "day") {
    return `${DIAS[d.getDay()]} ${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}`;
  }
  return `${MESES_LARGOS[d.getMonth()]} ${d.getFullYear()}`;
}

export function chartLabel(points, granularity) {
  const unit = { hour: "horas", day: "días", month: "meses" }[granularity] || "puntos";
  const many = points.length === 1 ? unit.slice(0, -1) : unit;
  const text = granularity === "hour" ? `las últimas ${points.length} ${many}` : `los últimos ${points.length} ${many}`;
  return `Tráfico de ${text}: subido ${bytes(sumValue(points, "up"))}, bajado ${bytes(sumValue(points, "down"))}`;
}

function gridHtml(W, H, top, ph) {
  const y0 = MT + ph / 2;
  const lines = [0, 0.25, 0.5, 0.75, 1].map((f) => {
    const y = r3(MT + ph * f);
    const strong = f === 0.5;
    return `<line x1="${ML}" y1="${y}" x2="${W - MR}" y2="${y}" stroke="${strong ? "var(--ctrl-border)" : "var(--border)"}" stroke-width="1"/>`;
  });
  const values = [top, top / 2, 0, top / 2, top];
  const labels = values.map((value, i) => {
    const y = r3(MT + ph * (i / 4));
    return `<text x="56" y="${y}" text-anchor="end" dominant-baseline="middle" font-size="12" fill="var(--text-2)">${esc(bytes(value))}</text>`;
  });
  return `<g class="chart-grid">${lines.join("")}${labels.join("")}</g><line class="chart-axis" x1="${ML}" y1="${r3(y0)}" x2="${W - MR}" y2="${r3(y0)}" stroke="var(--ctrl-border)" stroke-width="1"/>`;
}

export function buildChart(points, { width = 720, height = 240, granularity = "hour" } = {}) {
  const list = Array.isArray(points) ? points : [];
  const W = Math.max(1, Math.round(width));
  const H = Math.max(1, Math.round(height));
  const n = list.length;
  const pw = Math.max(1, W - ML - MR);
  const ph = Math.max(1, H - MT - MB);
  const y0 = MT + ph / 2;
  const slot = n ? pw / n : pw;
  const bw = Math.max(1, slot * 0.7);
  const off = (slot - bw) / 2;
  const top = scaleTop(maxValue(list));

  const bar = (value, up, i) => {
    if (!(value > 0)) {
      return "";
    }
    const h = Math.max(1, (value / top) * (ph / 2));
    const x = r3(ML + i * slot + off);
    const y = r3(up ? y0 - h : y0);
    return `<rect class="chart-bar" x="${x}" y="${y}" width="${r3(bw)}" height="${r3(h)}" rx="${r3(Math.min(2, bw / 2))}" fill="currentColor"/>`;
  };

  const upBars = list.map((p, i) => bar(p.up, true, i)).join("");
  const downBars = list.map((p, i) => bar(p.down, false, i)).join("");

  const xStep = Math.max(1, Math.ceil(n / Math.max(1, Math.floor(pw / 56))));
  const xLabels = [];
  for (let i = n - 1; i >= 0; i -= xStep) {
    const x = r3(ML + i * slot + slot / 2);
    xLabels.push(`<text x="${x}" y="${H - 6}" text-anchor="middle" font-size="12" fill="var(--text-2)">${esc(axisLabel(list[i].t, granularity))}</text>`);
  }

  const hits = list
    .map((_, i) => `<rect class="chart-hit" data-index="${i}" x="${r3(ML + i * slot)}" y="${MT}" width="${r3(slot)}" height="${r3(ph)}" fill="transparent"/>`)
    .join("");

  return (
    `<svg class="chart-svg" viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" ` +
    `aria-label="${esc(chartLabel(list, granularity))}" tabindex="0">` +
    gridHtml(W, H, top, ph) +
    `<g class="chart-x">${xLabels.join("")}</g>` +
    `<rect class="chart-hl" x="0" y="${MT}" width="${r3(slot)}" height="${r3(ph)}" fill="var(--surface-2)" hidden/>` +
    `<g class="chart-up" style="color: var(--up)">${upBars}</g>` +
    `<g class="chart-down" style="color: var(--accent)">${downBars}</g>` +
    `<g class="chart-hits">${hits}</g>` +
    `</svg>`
  );
}

export function buildTable(points, granularity = "hour") {
  const list = Array.isArray(points) ? points : [];
  const rows = list
    .map(
      (p) =>
        `<tr><td>${esc(rowDate(p.t, granularity))}</td><td>${esc(bytes(p.up || 0))}</td><td>${esc(bytes(p.down || 0))}</td></tr>`,
    )
    .join("");
  return (
    `<table class="sr-only"><caption>Tráfico</caption>` +
    `<thead><tr><th>Fecha</th><th>Subida</th><th>Bajada</th></tr></thead>` +
    `<tbody>${rows}</tbody></table>`
  );
}
