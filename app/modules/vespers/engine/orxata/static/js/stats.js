// Pantalla Estadísticas: tarjetas, gráfico de tráfico y top torrents (docs/UI.md §13).

import * as api from "./api.js";
import * as state from "./state.js";
import * as details from "./details.js";
import { toast } from "./toast.js";
import { bytes, ratio, duration, dateTime } from "./format.js";
import { buildChart, buildTable, rangeLabel } from "./chart.js";

const REFRESH_MS = 60000;
const RESIZE_MS = 150;
const GRANULARITIES = [
  ["hour", "48 horas", 48],
  ["day", "30 días", 30],
  ["month", "12 meses", 12],
];
const ORDERS = [
  ["uploaded", "Más subido"],
  ["ratio", "Mejor ratio"],
  ["seeding_time", "Más tiempo sembrando"],
];

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

let root = null;
let active = false;
let refreshTimer = null;
let resizeObserver = null;
let resizeTimer = null;
let summary = null;
let points = [];
let granularity = "hour";
let topItems = [];
let order = "uploaded";
let activeIndex = 0;
let chartW = 720;
let chartH = 240;
let topRequest = 0;

function segmented(id, items, selected) {
  return (
    `<div class="segmented" id="${id}" role="radiogroup" aria-label="${esc(id)}">` +
    items
      .map(([value, label]) => `<button type="button" role="radio" data-value="${value}" aria-checked="${value === selected}">${esc(label)}</button>`)
      .join("") +
    `</div>`
  );
}

function shell() {
  root.innerHTML =
    `<header class="screen-head"><h1>Estadísticas</h1><div class="screen-actions"><span id="stats-since" class="muted"></span></div></header>` +
    `<section class="stats-cards" id="stats-cards" aria-busy="true"></section>` +
    `<section class="settings-card chart-card"><div class="chart-head"><h2>Tráfico</h2>` +
    segmented("gran-seg", GRANULARITIES.map(([v, l]) => [v, l]), granularity) +
    `<span class="spacer"></span><span class="legend"><i class="legend-up"></i><span>Subida</span><i class="legend-down"></i><span>Bajada</span></span></div>` +
    `<div class="chart" id="chart"></div></section>` +
    `<section class="settings-card"><div class="chart-head"><h2>Torrents destacados</h2>` +
    segmented("order-seg", ORDERS, order) +
    `</div><div id="top-table" aria-busy="true"></div></section>`;
}

function summaryCards() {
  if (!summary) return "";
  const all = summary.all_time || {};
  const torrents = summary.torrents || {};
  const card = (label, value, tone, detail) =>
    `<div class="stat-card"><span class="stat-label">${esc(label)}</span>` +
    `<span class="stat-value num${tone ? ` tone-${tone}` : ""}">${value}</span>` +
    (detail ? `<span class="stat-detail">${detail}</span>` : "") +
    `</div>`;
  return (
    card("Subido en total", bytes(all.up), "up", `Ratio global ${ratio(all.ratio)}`) +
    card("Bajado en total", bytes(all.down), "accent") +
    card("Hoy", `↑ ${bytes(summary.today?.up)}`, "", `↓ ${bytes(summary.today?.down)}`) +
    card("Este mes", `↑ ${bytes(summary.month?.up)}`, "", `↓ ${bytes(summary.month?.down)}`) +
    card("Torrents", `${torrents.active ?? 0} activos`, "", `${torrents.seeding ?? 0} sembrando · ${torrents.total_ever ?? 0} en total`)
  );
}

function renderSummary() {
  if (!active || !root) return;
  const cards = root.querySelector("#stats-cards");
  if (!cards) return;
  cards.innerHTML = summaryCards();
  cards.setAttribute("aria-busy", "false");
  const since = root.querySelector("#stats-since");
  if (since) since.textContent = summary?.since ? `Datos desde ${dateTime(summary.since).split(" ")[0]}` : "";
}

function updateHighlight(index) {
  const container = root?.querySelector("#chart");
  if (!container) return;
  const hit = container.querySelector(`.chart-hit[data-index="${index}"]`);
  const highlight = container.querySelector(".chart-hl");
  const tooltip = container.querySelector("#chart-tooltip");
  const live = container.querySelector("#chart-live");
  if (!hit || !points[index]) return;
  if (highlight) {
    highlight.setAttribute("x", hit.getAttribute("x"));
    highlight.setAttribute("width", hit.getAttribute("width"));
    highlight.hidden = false;
  }
  const point = points[index];
  const text = `↑ ${bytes(point.up)} · ↓ ${bytes(point.down)}`;
  if (tooltip) {
    tooltip.innerHTML = `<strong>${esc(rangeLabel(point.t, granularity))}</strong><span>${esc(text)}</span>`;
    tooltip.hidden = false;
  }
  if (live) live.textContent = `${rangeLabel(point.t, granularity)}: ${text}`;
}

function placeTooltip(clientX, clientY, index) {
  const container = root?.querySelector("#chart");
  const tooltip = container?.querySelector("#chart-tooltip");
  if (!container || !tooltip) return;
  const box = container.getBoundingClientRect();
  let x;
  let y;
  if (clientX == null) {
    const slot = chartW ? (chartW - 72) / Math.max(1, points.length) : 0;
    x = 64 + index * slot + slot / 2;
    y = 8;
  } else {
    x = clientX - box.left;
    y = clientY - box.top;
  }
  tooltip.style.left = `${x}px`;
  tooltip.style.top = `${y - 8}px`;
}

function bindChart() {
  const container = root.querySelector("#chart");
  const svg = container.querySelector("svg");
  if (!svg) return;
  svg.addEventListener("pointermove", (event) => {
    const hit = event.target.closest?.(".chart-hit");
    if (!hit) return;
    activeIndex = Number(hit.dataset.index);
    updateHighlight(activeIndex);
    placeTooltip(event.clientX, event.clientY, activeIndex);
  });
  svg.addEventListener("pointerleave", () => {
    container.querySelector("#chart-tooltip")?.setAttribute("hidden", "");
    const highlight = container.querySelector(".chart-hl");
    if (highlight) highlight.hidden = true;
  });
  svg.addEventListener("keydown", (event) => {
    if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
    event.preventDefault();
    activeIndex = Math.max(0, Math.min(points.length - 1, activeIndex + (event.key === "ArrowRight" ? 1 : -1)));
    updateHighlight(activeIndex);
    placeTooltip(null, null, activeIndex);
  });
}

function renderChart() {
  const container = root?.querySelector("#chart");
  if (!container) return;
  chartW = Math.max(320, Math.round(container.clientWidth || 720));
  chartH = window.innerWidth < 640 ? 180 : 240;
  container.innerHTML =
    buildChart(points, { width: chartW, height: chartH, granularity }) +
    `<div class="chart-tooltip" id="chart-tooltip" hidden></div>` +
    `<div class="sr-only" id="chart-live" aria-live="polite"></div>` +
    buildTable(points, granularity);
  bindChart();
}

async function loadSeries() {
  const entry = GRANULARITIES.find(([value]) => value === granularity) || GRANULARITIES[0];
  try {
    const data = await api.request("GET", `/api/stats/series?granularity=${entry[0]}&count=${entry[2]}`);
    if (!active) return;
    points = data?.points || [];
    activeIndex = points.length - 1;
  } catch (error) {
    if (!active) return;
    points = [];
    toast({ level: "error", title: "No se pudo leer el tráfico", message: error.message });
  }
  renderChart();
}

function topValue(item) {
  return order === "seeding_time" ? (item.seeding_seconds ?? 0) : (item[order] ?? 0);
}

function topRow(item, index, maxValue) {
  const value = topValue(item);
  const bar = maxValue > 0 ? Math.max(0, Math.min(1, value / maxValue)) : 0;
  const barHtml = `<span class="top-bar"><i style="--p:${bar}"></i></span>`;
  return (
    `<tr class="top-row" data-id="${esc(item.id)}">` +
    `<td class="top-pos num">${index + 1}</td>` +
    `<td class="top-name"><button type="button" class="row-open" data-open="${esc(item.id)}">` +
    `<span class="dot ${item.active ? "dot-up" : "dot-off"}" aria-label="${item.active ? "activo" : "inactivo"}"></span>${esc(item.name)}</button></td>` +
    `<td class="num${order === "uploaded" ? " sel" : ""}">${bytes(item.uploaded)}${order === "uploaded" ? barHtml : ""}</td>` +
    `<td class="num">${bytes(item.downloaded)}</td>` +
    `<td class="num${order === "ratio" ? " sel" : ""}">${ratio(item.ratio)}${order === "ratio" ? barHtml : ""}</td>` +
    `<td class="num${order === "seeding_time" ? " sel" : ""}">${duration(item.seeding_seconds)}${order === "seeding_time" ? barHtml : ""}</td>` +
    `</tr>`
  );
}

function renderTop() {
  const table = root?.querySelector("#top-table");
  if (!table) return;
  if (!topItems.length) {
    table.innerHTML = `<div class="empty">${icon("i-stats", "empty-icon")}<h2>Aún no hay datos</h2><p>Las estadísticas empiezan a contar desde que orxata está en marcha.</p></div>`;
    return;
  }
  const maxValue = Math.max(...topItems.map((i) => topValue(i)), 0);
  table.innerHTML =
    `<table class="top-table"><thead><tr><th></th><th>Torrent</th>` +
    `<th class="num">Subido</th><th class="num">Bajado</th><th class="num">Ratio</th><th class="num">Sembrando</th>` +
    `</tr></thead><tbody>${topItems.map((item, i) => topRow(item, i, maxValue)).join("")}</tbody></table>`;
}

async function loadTop() {
  const request = ++topRequest;
  try {
    const data = await api.request("GET", `/api/stats/top?limit=20&order=${order}`);
    if (request !== topRequest || !active) return;
    topItems = data?.items || [];
  } catch (error) {
    if (request !== topRequest || !active) return;
    topItems = [];
    toast({ level: "error", title: "No se pudieron leer los destacados", message: error.message });
  }
  renderTop();
}

async function loadAll() {
  try {
    const data = await api.request("GET", "/api/stats/summary");
    if (!active) return;
    summary = data;
  } catch (error) {
    if (!active) return;
    summary = null;
    toast({ level: "error", title: "No se pudieron leer las estadísticas", message: error.message });
  }
  renderSummary();
  await Promise.all([loadSeries(), loadTop()]);
}

function bind() {
  root.querySelector("#gran-seg").addEventListener("click", (event) => {
    const button = event.target.closest("[data-value]");
    if (!button) return;
    granularity = button.dataset.value;
    for (const b of root.querySelectorAll("#gran-seg [data-value]")) {
      b.setAttribute("aria-checked", String(b.dataset.value === granularity));
    }
    loadSeries();
  });
  root.querySelector("#order-seg").addEventListener("click", (event) => {
    const button = event.target.closest("[data-value]");
    if (!button) return;
    order = button.dataset.value;
    for (const b of root.querySelectorAll("#order-seg [data-value]")) {
      b.setAttribute("aria-checked", String(b.dataset.value === order));
    }
    loadTop();
  });
  root.querySelector("#top-table").addEventListener("click", (event) => {
    const open = event.target.closest("[data-open]");
    if (!open) return;
    if (state.get(open.dataset.open)) details.open(open.dataset.open);
  });
}

function observeResize() {
  const container = root?.querySelector("#chart");
  if (!container || !("ResizeObserver" in window)) return;
  resizeObserver = new ResizeObserver(() => {
    clearTimeout(resizeTimer);
    resizeTimer = setTimeout(renderChart, RESIZE_MS);
  });
  resizeObserver.observe(container);
}

export async function mount(container) {
  root = container;
  active = true;
  granularity = "hour";
  order = "uploaded";
  activeIndex = 0;
  shell();
  bind();
  observeResize();
  await loadAll();
  if (!active) return;
  refreshTimer = setInterval(() => {
    if (!active || document.hidden) return;
    loadAll();
  }, REFRESH_MS);
}

export function unmount() {
  active = false;
  clearInterval(refreshTimer);
  refreshTimer = null;
  clearTimeout(resizeTimer);
  resizeTimer = null;
  resizeObserver?.disconnect();
  resizeObserver = null;
  root = null;
}
