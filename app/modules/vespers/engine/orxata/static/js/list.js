// Lista de torrents: pestañas, filas, selección y acciones (docs/UI.md §7).

import * as state from "./state.js";
import * as api from "./api.js";
import * as details from "./details.js";
import * as add from "./add.js";
import * as process from "./process.js";
import { toast } from "./toast.js";
import { bytes, rate, eta, ratio, duration, percent, relTime } from "./format.js";

const TABS = [
  { id: "descargando", label: "Descargando" },
  { id: "descargado", label: "Descargado" },
  { id: "compartiendo", label: "Compartiendo" },
  { id: "errores", label: "Errores" },
];
const STATE_ICON = {
  metadata: ["i-magnet", "text-2"],
  checking: ["i-refresh", "accent"],
  queued: ["i-clock", "text-2"],
  downloading: ["i-down", "accent"],
  seeding: ["i-up", "up"],
  paused: ["i-pause", "text-2"],
  moving: ["i-move", "accent"],
  error: ["i-alert", "danger"],
};
const INDETERMINATE = new Set(["metadata", "moving"]);
const MUTED_BAR = new Set(["queued", "paused"]);
const PROGRESS_LINE = new Set(["downloading", "metadata", "checking", "moving", "queued", "paused"]);

let root = null;
let activeTab = "descargando";
let chosenTab = null;
let selection = new Set();
let lastChecked = null;
let collapsed = new Set();
let unsubscribe = null;

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

function isTab(tab) {
  return TABS.some((t) => t.id === tab);
}

function readCollapsed() {
  try {
    const raw = JSON.parse(localStorage.getItem("orxata.collapsed") || "[]");
    return new Set(Array.isArray(raw) ? raw : []);
  } catch {
    return new Set();
  }
}

function defaultTab() {
  const c = state.counts();
  if (c.errores > 0) return "errores";
  if (c.descargando > 0) return "descargando";
  if (c.descargado > 0) return "descargado";
  return "descargando";
}

// Precedencia de docs/UI.md §7.6: process_stage → guardia → error →
// process_error → estado.
function statusOf(t) {
  const stage = process.stageStatus(t);
  if (stage) return stage;
  if (t.guard) {
    const label = t.guard === "mount" ? "En pausa: disco no montado" : "En pausa: poco espacio en disco";
    return { icon: "i-shield", tone: "warning", label };
  }
  if (t.state !== "error" && t.process_error != null) {
    return { icon: "i-alert", tone: "danger", label: "No se pudo procesar" };
  }
  if (t.state === "seeding" && t.seeding_stopped) {
    return { icon: "i-check", tone: "text-2", label: "Siembra terminada" };
  }
  if (t.state === "moving") {
    return { icon: "i-move", tone: "accent", label: `Moviendo a ${t.move_to || ""}…`.trim() };
  }
  if (t.state === "checking") {
    return { icon: "i-refresh", tone: "accent", label: `Comprobando ${percent(t.progress)}` };
  }
  const [name, tone] = STATE_ICON[t.state] || ["i-info", "text-2"];
  const labels = {
    metadata: "Obteniendo metadatos",
    queued: "En cola",
    downloading: "Descargando",
    seeding: "Sembrando",
    paused: "En pausa",
    error: t.error || "Error",
  };
  return { icon: name, tone, label: labels[t.state] || t.state };
}

function barColor(t) {
  if (t.state === "error") return "danger";
  if (t.guard) return "warning";
  if (MUTED_BAR.has(t.state)) return "muted";
  return "";
}

function progressBar(t) {
  const pp = t.process_stage === "moving" ? t.process_progress : null;
  const indeterminate = INDETERMINATE.has(t.state) || (process.isRunning(t) && !pp);
  const p = pp ? process.copyFraction(pp.copied, pp.total) : Math.max(0, Math.min(1, t.progress || 0));
  const now = indeterminate ? "" : ` aria-valuenow="${esc(pp ? Math.floor(p * 100) : Math.round(p * 100))}"`;
  const tone = barColor(t);
  return (
    `<div class="bar${indeterminate ? " indeterminate" : ""}${tone ? ` ${tone}` : ""}" ` +
    `role="progressbar" aria-valuemin="0" aria-valuemax="100"${now} aria-label="Progreso de ${esc(t.name)}">` +
    `<i style="--p:${p}"></i></div>`
  );
}

function line2(t) {
  if (activeTab === "descargando" && PROGRESS_LINE.has(t.state)) {
    return `<div class="row-progress"><div class="bar-wrap">${progressBar(t)}</div><span class="pct num">${percent(t.progress)}</span></div>`;
  }
  if (activeTab === "descargado") {
    if (process.isRunning(t)) {
      const pp = t.process_stage === "moving" ? t.process_progress : null;
      const right = pp
        ? `<span class="pct pct-process num">${esc(process.copyPercent(pp.copied, pp.total))}</span>`
        : `<span class="pct pct-process"></span>`;
      // La línea de estado se reserva desde la primera etapa para que la fila
      // no cambie de altura al pasar de una a otra.
      const status = `<span class="row-sub row-copy">${esc(process.runningStatus(t))}</span>`;
      return `<div class="row-progress"><div class="bar-wrap">${progressBar(t)}</div>${right}</div>${status}`;
    }
    if (t.process_stage === "queued") {
      return `<span class="row-sub">En cola · n.º <span class="num">${esc(t.process_queue_pos ?? "")}</span></span>`;
    }
    if (t.process_error != null) {
      return (
        `<span class="row-sub row-error tone-danger" title="No se pudo procesar: ${esc(t.process_error)}">` +
        `${icon("i-alert", "i-sm")}<span class="row-error-text">${esc(t.process_error)}</span></span>` +
        forceButton(t)
      );
    }
    const dest = t.windows_path || t.content_path || "";
    return `<span class="row-sub">${esc(statusOf(t).label)} · <span class="path rtl">${esc(dest)}</span></span>`;
  }
  if (activeTab === "compartiendo") {
    return `<span class="row-sub">${esc(statusOf(t).label)} · ${esc(t.seeds ?? 0)} semillas · ${esc(t.peers ?? 0)} pares</span>`;
  }
  if (activeTab === "errores") {
    const tone = t.guard ? "warning" : "danger";
    const ico = t.guard ? "i-shield" : "i-alert";
    return `<span class="row-sub tone-${tone}">${icon(ico, "i-sm")} ${esc(statusOf(t).label)}</span>`;
  }
  return `<span class="row-sub">${esc(statusOf(t).label)}</span>`;
}

// Línea 3 de las tarjetas móviles (docs/UI.md §7.8).
function line3(t) {
  if (activeTab === "descargando") {
    return `<span class="num">${percent(t.progress)}</span> · ↓ <span class="num">${rate(t.down_rate)}</span> · <span class="num eta">${eta(t.eta)}</span>`;
  }
  if (activeTab === "descargado") {
    if (t.process_stage === "queued") {
      return `En cola · n.º <span class="num">${esc(t.process_queue_pos ?? "")}</span>`;
    }
    if (process.isRunning(t)) {
      const pp = t.process_stage === "moving" ? t.process_progress : null;
      if (!pp) {
        return esc(process.runningStatus(t));
      }
      return (
        `Copiando al NAS · <span class="num">${esc(process.copyGB(pp.copied))}</span> de ` +
        `<span class="num">${esc(process.copyGB(pp.total))}</span> GB · ` +
        `<span class="num">${esc(process.copyPercent(pp.copied, pp.total))}</span> · ` +
        `${esc(process.copyRemaining(pp.eta, pp.copied))}`
      );
    }
    if (t.process_error != null) {
      return `<span class="row-error tone-danger">${icon("i-alert", "i-sm")}<span class="row-error-text">${esc(t.process_error)}</span></span>${forceButton(t)}`;
    }
    return `Ratio <span class="num">${ratio(t.ratio)}</span> · ↑ <span class="num">${rate(t.up_rate)}</span> · ${esc(statusOf(t).label)}`;
  }
  if (activeTab === "compartiendo") {
    return `Ratio <span class="num">${ratio(t.ratio)}</span> · ↑ <span class="num">${rate(t.up_rate)}</span> · <span class="num">${bytes(t.uploaded)}</span>`;
  }
  const tone = t.guard ? "warning" : "danger";
  return `<span class="tone-${tone}">${esc(statusOf(t).label)}</span>`;
}

function cellA(t) {
  return `${bytes(t.done)} / ${bytes(t.size)}`;
}

function processButton(t) {
  if (activeTab !== "descargado" || !process.canProcess(t)) {
    return "";
  }
  return `<button type="button" class="btn btn-secondary btn-process hit" data-action="process" aria-label="Procesar película" title="Procesar película">${icon("i-film", "i-sm")}<span>Procesar</span></button>`;
}

// Mover sin volver a buscar ni sincronizar (docs/UI.md §7.11): solo cuando el
// servidor guardó el subtítulo revisado.
function forceButton(t) {
  if (!process.canForceMove(t)) {
    return "";
  }
  const folder = t.movie?.folder || t.name;
  const title = `El subtítulo ya está revisado: mover a ${esc(folder)}`;
  return `<button type="button" class="btn btn-secondary force-move" data-action="force-move" title="${title}">${icon("i-film", "i-sm")}<span>Mover igualmente</span></button>`;
}

function actionsHtml(t) {
  const pauseIcon = t.paused ? "i-play" : "i-pause";
  const pauseLabel = t.paused ? "Reanudar" : "Pausar";
  const removing = process.isRunning(t);
  const removeTitle = removing ? "No se puede borrar mientras se procesa" : "Borrar";
  // Reanudar no tiene sentido con la película en la cola de procesado.
  const resumeBlocked = t.paused && t.process_stage != null;
  const pauseTitle = !resumeBlocked
    ? pauseLabel
    : t.process_stage === "queued"
      ? "Está en la cola de procesado"
      : "Se está procesando";
  return (
    `<div class="row-actions">` +
    processButton(t) +
    (activeTab === "errores" && t.state === "error"
      ? `<button type="button" class="btn btn-secondary btn-resume-one" data-action="resume-one">Reanudar</button>`
      : "") +
    `<button type="button" class="icon-btn" data-action="pause" aria-label="${pauseLabel}" title="${pauseTitle}"${resumeBlocked ? " disabled" : ""}>${icon(pauseIcon)}</button>` +
    `<button type="button" class="icon-btn" data-action="copy" aria-label="Copiar ruta de Windows" title="Copiar ruta de Windows"${t.windows_path ? "" : " disabled"}>${icon("i-copy")}</button>` +
    (t.windows_path
      ? `<a class="icon-btn" href="orxata-abrir:${encodeURIComponent(t.windows_path)}" data-action="open-folder" aria-label="Abrir en el Explorador" title="Abrir en el Explorador">${icon("i-folder")}</a>`
      : "") +
    `<button type="button" class="icon-btn danger-hover" data-action="remove" aria-label="Borrar" title="${removeTitle}"${removing ? " disabled" : ""}>${icon("i-trash")}</button>` +
    `</div>`
  );
}

function cSize(t) {
  return activeTab === "descargando" ? cellA(t) : bytes(t.size);
}

function cA(t) {
  if (activeTab === "descargando") return rate(t.down_rate);
  if (activeTab === "errores") return percent(t.progress);
  return rate(t.up_rate);
}

function cB(t) {
  if (activeTab === "descargando") return rate(t.up_rate);
  if (activeTab === "descargado" || activeTab === "compartiendo") return ratio(t.ratio);
  return "";
}

function cC(t) {
  if (activeTab === "descargando") return eta(t.eta);
  if (activeTab === "descargado") return duration(t.seeding_seconds);
  if (activeTab === "compartiendo") return bytes(t.uploaded);
  return relTime(t.added_at);
}

// Contenido interno de una fila (sin el <li>), para poder parchear por data-id.
function rowInner(t) {
  const s = statusOf(t);
  const selected = selection.has(t.id);
  const open = details.currentId() === t.id;
  return (
    `<label class="check hit"><input type="checkbox" class="row-check"${selected ? " checked" : ""} aria-label="Seleccionar ${esc(t.name)}"></label>` +
    `<div class="row-name">` +
    `<button type="button" class="row-open" aria-label="${esc(t.name)}, ${esc(s.label)}, ${percent(t.progress)}">` +
    `<span class="row-title">${icon(s.icon, `i-sm tone-${s.tone}`)}<span class="name">${esc(t.name)}</span></span>` +
    `</button>` +
    line2(t) +
    `<span class="row-mobile">${line3(t)}</span>` +
    `</div>` +
    `<span class="num c-size">${esc(cSize(t))}</span>` +
    `<span class="num c-a ${activeTab === "descargando" ? "down" : ""}">${esc(cA(t))}</span>` +
    `<span class="num c-b">${esc(cB(t))}</span>` +
    `<span class="num c-c">${esc(cC(t))}</span>` +
    actionsHtml(t)
  );
}

function groupInner(name, list) {
  const key = name || "";
  const isCollapsed = collapsed.has(key);
  const total = list.reduce((sum, t) => sum + (t.size || 0), 0);
  const up = list.reduce((sum, t) => sum + (t.up_rate || 0), 0);
  return (
    `<button type="button" class="group-head" data-group="${esc(key)}" aria-expanded="${!isCollapsed}">` +
    `${icon("i-chev-down", `i-sm group-chev${isCollapsed ? " collapsed" : ""}`)}` +
    `<span class="group-name">${esc(name || "(sin subcarpeta)")}</span>` +
    `<span class="group-meta">${esc(list.length)} torrents · ${bytes(total)} · ↑ ${rate(up)}</span>` +
    `</button>`
  );
}

function emptyState() {
  const map = {
    descargando: { icon: "i-down", title: "Nada descargando", text: "Suelta un .torrent o pega un magnet en cualquier parte de la página.", action: "Añadir torrent" },
    descargado: { icon: "i-film", title: "Nada descargado", text: "Aquí aparecen las descargas puntuales terminadas." },
    compartiendo: { icon: "i-up", title: "Aún no compartes nada", text: "Añade un torrent de tipo Compartir para sembrarlo de forma permanente.", action: "Añadir torrent" },
    errores: { icon: "i-check", title: "Todo en orden", text: "No hay torrents con error ni en pausa por guardia.", tone: "up" },
  };
  const e = map[activeTab];
  return (
    `<div class="empty">` +
    `${icon(e.icon, `empty-icon tone-${e.tone || "text-2"}`)}` +
    `<h2>${e.title}</h2><p>${e.text}</p>` +
    (e.action
      ? `<button type="button" class="btn ${activeTab === "descargando" ? "btn-primary" : "btn-secondary"}" data-action="add-empty">${icon("i-plus", "i-sm")}<span>${e.action}</span></button>`
      : "") +
    `</div>`
  );
}

function headerHtml() {
  const headers = {
    descargando: ["Tamaño", "Bajada", "Subida", "Tiempo restante"],
    descargado: ["Tamaño", "Subida", "Ratio", "Sembrando"],
    compartiendo: ["Tamaño", "Subida", "Ratio", "Subido"],
    errores: ["Tamaño", "Progreso", "", "Añadido"],
  };
  const h = headers[activeTab];
  return (
    `<div class="list-head">` +
    `<label class="check hit"><input type="checkbox" id="master-check" aria-label="Seleccionar todas las filas"></label>` +
    `<span class="head-name">Nombre</span>` +
    `<span class="num">${h[0]}</span><span class="num">${h[1]}</span><span class="num">${h[2]}</span><span class="num">${h[3]}</span>` +
    `<span></span></div>`
  );
}

function summaryText() {
  const list = state.byTab(activeTab);
  if (!list.length || document.body.dataset.loaded !== "1") return "";
  const total = list.reduce((sum, t) => sum + (t.size > 0 ? t.size : 0), 0);
  return `${list.length} torrent${list.length === 1 ? "" : "s"} · ${bytes(total)}`;
}

function rowClass(t) {
  const cls = ["row"];
  if (selection.has(t.id)) cls.push("selected");
  if (details.currentId() === t.id) cls.push("open");
  return cls.join(" ");
}

function buildDesired() {
  const rows = state.byTab(activeTab);
  if (activeTab !== "compartiendo") {
    return rows.map((t) => ({ key: `r:${t.id}`, id: t.id, cls: rowClass(t), html: rowInner(t) }));
  }
  const groups = new Map();
  for (const t of rows) {
    const key = t.share_sub || "";
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(t);
  }
  const out = [];
  for (const [key, list] of groups) {
    out.push({ key: `g:${key}`, id: "", cls: "group", html: groupInner(key, list) });
    if (!collapsed.has(key)) {
      for (const t of list) out.push({ key: `r:${t.id}`, id: t.id, cls: rowClass(t), html: rowInner(t) });
    }
  }
  return out;
}

function setHtmlPreservingFocus(node, html) {
  const active = document.activeElement;
  const inside = active && node.contains(active) && active !== node;
  let selector = null;
  if (inside) {
    if (active.classList.contains("row-open")) selector = ".row-open";
    else if (active.dataset && active.dataset.action) selector = `[data-action="${active.dataset.action}"]`;
    else if (active.id) selector = `#${active.id}`;
  }
  node.innerHTML = html;
  if (selector) {
    node.querySelector(selector)?.focus();
  }
}

function updateRows() {
  const ul = root?.querySelector("#rows");
  const empty = root?.querySelector("#list-empty");
  if (!ul || !empty) return;
  const desired = buildDesired();
  const foot = root?.querySelector(".list-foot");
  if (foot) foot.hidden = desired.length === 0;
  if (!desired.length) {
    ul.replaceChildren();
    ul.hidden = true;
    empty.hidden = false;
    if (empty.dataset.tab !== activeTab) {
      empty.innerHTML = emptyState();
      empty.dataset.tab = activeTab;
    }
    return;
  }
  ul.hidden = false;
  empty.hidden = true;
  empty.replaceChildren();
  const existing = new Map();
  for (const child of Array.from(ul.children)) existing.set(child.dataset.key, child);
  const ordered = [];
  for (const d of desired) {
    let node = existing.get(d.key);
    if (!node) {
      node = document.createElement("li");
      node.dataset.key = d.key;
      node.className = d.cls;
      node.innerHTML = d.html;
      node._html = d.html;
    } else {
      if (node.className !== d.cls) node.className = d.cls;
      if (node._html !== d.html) {
        setHtmlPreservingFocus(node, d.html);
        node._html = d.html;
      }
    }
    node.dataset.id = d.id || "";
    ordered.push(node);
  }
  for (const child of Array.from(ul.children)) {
    if (!ordered.includes(child)) child.remove();
  }
  const currentKeys = Array.from(ul.children).map((c) => c.dataset.key).join("\u0000");
  const targetKeys = ordered.map((c) => c.dataset.key).join("\u0000");
  if (currentKeys !== targetKeys) {
    for (const node of ordered) ul.appendChild(node);
  }
}

function updateSummary() {
  if (!root) return;
  const text = summaryText();
  for (const el of root.querySelectorAll(".list-summary")) el.textContent = text;
}

function updateSelbar() {
  const selbar = document.getElementById("selbar");
  if (!selbar) return;
  const count = selection.size;
  selbar.hidden = count === 0;
  document.body.classList.toggle("has-selection", count > 0);
  if (!count) return;
  document.getElementById("selbar-count").textContent = `${count} seleccionado${count === 1 ? "" : "s"}`;
  const actions = document.getElementById("selbar-actions");
  const buttons = [];
  if (activeTab === "errores") {
    buttons.push(["resume", "Reanudar", "i-play"]);
  } else {
    buttons.push(["pause", "Pausar", "i-pause"]);
    buttons.push(["resume", "Reanudar", "i-play"]);
  }
  buttons.push(["remove", "Borrar", "i-trash"]);
  const html = buttons
    .map(
      ([action, label, ico]) =>
        `<button type="button" class="btn ${action === "remove" ? "btn-secondary tone-danger" : "btn-secondary"}" data-bulk="${action}" aria-label="${label}" title="${label}">${icon(ico, "i-sm")}<span>${label}</span></button>`,
    )
    .join("");
  const processLabel = "Procesar películas seleccionadas";
  const selected = selectedTorrents();
  const processHtml =
    activeTab === "descargado" && selected.some(process.canProcess)
      ? `<button type="button" class="btn btn-secondary btn-selbar-process" data-bulk="process" aria-label="${processLabel}" title="${processLabel}">${icon("i-film", "i-sm")}<span>Procesar</span></button>`
      : "";
  const forceHtml =
    activeTab === "descargado" &&
    selected.length > 0 &&
    selected.every((t) => process.canForceMove(t))
      ? `<button type="button" class="btn btn-secondary" data-bulk="force-move" aria-label="Mover igualmente" title="Mover igualmente">${icon("i-film", "i-sm")}<span>Mover igualmente</span></button>`
      : "";
  const markup = forceHtml + processHtml + html;
  // Solo se repinta si cambia, para no perder el foco del botón pulsado.
  if (actions.dataset.markup !== markup) {
    actions.innerHTML = markup;
    actions.dataset.markup = markup;
  }
}

function renderShell() {
  if (!root) return;
  const loaded = document.body.dataset.loaded === "1";
  const tab = TABS.find((t) => t.id === activeTab) || TABS[0];
  root.dataset.listTab = activeTab;
  root.innerHTML =
    `<h1 class="sr-only">${tab.label}</h1>` +
    `<div class="list" id="list-panel">` +
    headerHtml() +
    `<ul class="list-rows" id="rows"${loaded ? "" : " hidden"}></ul>` +
    `<div id="list-empty"${loaded ? " hidden" : ""}></div>` +
    `</div>` +
    `<div class="list-foot"><p class="list-summary num" aria-live="off"></p>` +
    `<button type="button" class="btn btn-ghost" id="select-mode">Seleccionar</button></div>`;
  root.setAttribute("aria-busy", String(!loaded));
  if (!loaded) {
    const ul = root.querySelector("#rows");
    ul.innerHTML = Array.from({ length: 6 }, () => `<li class="skeleton-row" aria-hidden="true"></li>`).join("");
  }
}

// Ids de las filas visibles: en Compartiendo, las de un grupo plegado no
// cuentan (docs/UI.md §7.3).
function visibleIds() {
  const rows = state.byTab(activeTab);
  if (activeTab !== "compartiendo") return rows.map((t) => t.id);
  return rows.filter((t) => !collapsed.has(t.share_sub || "")).map((t) => t.id);
}

// Copia el estado de la selección a la casilla maestra.
function syncMaster() {
  const { checked, indeterminate } = state.masterCheckState(visibleIds(), selection);
  const box = document.getElementById("master-check");
  if (!box) return;
  box.checked = checked;
  box.indeterminate = indeterminate;
}

// Actualiza la pantalla sin recrear las filas: conserva foco y desplazamiento.
function render() {
  if (!root) return;
  updateSummary();
  if (document.body.dataset.loaded === "1") {
    root.setAttribute("aria-busy", "false");
    updateRows();
  }
  updateSelbar();
  syncMaster();
}

function selectRow(id) {
  if (selection.has(id)) selection.delete(id);
  else selection.add(id);
  lastChecked = id;
  render();
}

function addSelection(ids) {
  for (const id of ids) selection.add(id);
  render();
}

// Ctrl+A: todas las filas de la pestaña, también las de grupos plegados.
function selectAll() {
  addSelection(state.byTab(activeTab).map((t) => t.id));
}

// Casilla maestra: solo las filas visibles.
function selectVisible() {
  addSelection(visibleIds());
}

function clearSelection() {
  selection.clear();
  render();
}

function changeTab(tab) {
  if (!isTab(tab)) return;
  activeTab = tab;
  chosenTab = tab;
  selection.clear();
  location.hash = `#/lista/${tab}`;
  renderShell();
  render();
  window.scrollTo(0, 0);
}

function focusRow(delta) {
  const items = Array.from(root.querySelectorAll(".row .row-open"));
  if (!items.length) return;
  const current = document.activeElement;
  let index = items.indexOf(current);
  index = Math.max(0, Math.min(items.length - 1, index === -1 ? (delta > 0 ? 0 : items.length - 1) : index + delta));
  items[index].focus();
}

function openFocused() {
  const row = document.activeElement?.closest?.(".row");
  if (row) {
    details.open(row.dataset.id);
    render();
  }
}

function toggleFocused() {
  const row = document.activeElement?.closest?.(".row");
  if (row) selectRow(row.dataset.id);
}

function selectedTorrents() {
  // En el orden de la lista (docs/UI.md §7.2), no en el de selección.
  return state.byTab(activeTab).filter((t) => selection.has(t.id));
}

async function runBulk(action) {
  const ids = Array.from(selection);
  if (!ids.length) return;
  const verb = { pause: "pausados", resume: "reanudados", remove: "borrados", remove_files: "borrados" }[action];
  try {
    const data = await api.request("POST", "/api/torrents/bulk", { ids, action });
    const failed = (data?.results || []).filter((r) => !r.ok);
    if (failed.length) {
      const names = failed.slice(0, 3).map((r) => `«${state.get(r.id)?.name || r.id}»: ${r.message}`);
      toast({ level: "error", title: `${failed.length} de ${ids.length} ${verb}`, message: names.join("\n") });
      selection = new Set(failed.map((r) => r.id));
    } else {
      toast({ level: "success", title: `${ids.length} ${verb}` });
      selection.clear();
    }
    render();
  } catch (error) {
    toast({ level: "error", title: "No se pudo completar", message: error.message });
  }
}

function confirmDelete(count, name, queued = 0) {
  return new Promise((resolve) => {
    const dialog = document.getElementById("confirm");
    const title = document.getElementById("confirm-title");
    const text = document.getElementById("confirm-text");
    const files = document.getElementById("confirm-files");
    const accept = document.getElementById("confirm-accept");
    const cancel = document.getElementById("confirm-cancel");
    const form = document.getElementById("confirm-form");
    const queueNote = document.getElementById("confirm-queue");
    let settled = false;

    queueNote.hidden = queued === 0;
    queueNote.textContent =
      count === 1 ? "Sale también de la cola de procesado." : "Las que están en la cola de procesado salen de ella.";
    title.textContent = count === 1 ? `¿Borrar «${name}»?` : `¿Borrar ${count} torrents?`;
    text.textContent = "Se quitan de orxata. Los ficheros se conservan salvo que marques la casilla.";
    files.checked = false;
    accept.textContent = "Borrar";

    function cleanup() {
      form.removeEventListener("submit", onSubmit);
      cancel.removeEventListener("click", onCancel);
      files.removeEventListener("change", onFiles);
      dialog.removeEventListener("close", onClose);
    }
    function finish(value) {
      if (settled) return;
      settled = true;
      cleanup();
      if (dialog.open) dialog.close();
      resolve(value);
    }
    function onFiles() {
      accept.textContent = files.checked ? "Borrar con ficheros" : "Borrar";
    }
    function onCancel() {
      finish(null);
    }
    function onSubmit(event) {
      event.preventDefault();
      finish(files.checked);
    }
    function onClose() {
      finish(null);
    }

    files.addEventListener("change", onFiles);
    form.addEventListener("submit", onSubmit);
    cancel.addEventListener("click", onCancel);
    dialog.addEventListener("close", onClose);
    dialog.showModal();
    cancel.focus();
  });
}

function fallbackCopy(text, done) {
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.opacity = "0";
  document.body.appendChild(area);
  area.select();
  const ok = document.execCommand("copy");
  area.remove();
  if (ok) done();
}

function copyPath(t) {
  if (!t.windows_path) return;
  const text = t.windows_path;
  const done = () => toast({ level: "success", title: "Ruta copiada", message: text });
  if (navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(text).then(done, () => fallbackCopy(text, done));
  } else {
    fallbackCopy(text, done);
  }
}

async function removeOne(t) {
  const withFiles = await confirmDelete(1, t.name, t.process_stage === "queued" ? 1 : 0);
  if (withFiles === null) return;
  try {
    await api.request("DELETE", `/api/torrents/${t.id}?files=${withFiles ? 1 : 0}`);
    if (details.currentId() === t.id) details.close();
    selection.delete(t.id);
    render();
  } catch (error) {
    toast({ level: "error", title: "No se pudo borrar", message: error.message });
  }
}

async function removeSelected() {
  const list = selectedTorrents();
  if (!list.length) return;
  const queued = list.filter((t) => t.process_stage === "queued").length;
  const withFiles = await confirmDelete(list.length, list[0]?.name || "", queued);
  if (withFiles === null) return;
  await runBulk(withFiles ? "remove_files" : "remove");
}

// Procesar de la barra de selección (docs/UI.md §7.9 y §7.11): lote con las
// seleccionadas que cumplen canProcess.
function processSelected(opener) {
  process.openBatch(selectedTorrents(), opener, (results, noYearIds) => {
    selection = new Set(process.remainingSelection(results, noYearIds));
    render();
    const button = document.querySelector('#selbar [data-bulk="process"]');
    if (button && !document.getElementById("selbar").hidden) {
      button.focus();
      return;
    }
    const sent = results[0]?.id;
    if (sent) document.querySelector(`.row[data-id="${CSS.escape(sent)}"] .row-open`)?.focus();
  });
}

function runBulkAction(bulk) {
  const action = bulk.dataset.bulk;
  if (action === "process") processSelected(bulk);
  else if (action === "force-move") process.forceMove(selectedTorrents().map((t) => t.id));
  else if (action === "remove") removeSelected();
  else runBulk(action);
}

function bindRoot() {
  if (root.dataset.bound === "1") {
    return;
  }
  root.dataset.bound = "1";
  root.addEventListener("click", (event) => {
    const group = event.target.closest(".group-head");
    if (group) {
      const key = group.dataset.group;
      if (collapsed.has(key)) collapsed.delete(key);
      else collapsed.add(key);
      localStorage.setItem("orxata.collapsed", JSON.stringify(Array.from(collapsed)));
      render();
      return;
    }
    const input = event.target;
    if (input.matches?.(".row-check, #master-check")) {
      if (input.id === "master-check") {
        if (input.checked) selectVisible();
        else clearSelection();
        return;
      }
      const row = input.closest(".row");
      if (!row) return;
      if (event.shiftKey && lastChecked) {
        const ids = state.byTab(activeTab).map((t) => t.id);
        const from = ids.indexOf(lastChecked);
        const to = ids.indexOf(row.dataset.id);
        const [a, b] = from < to ? [from, to] : [to, from];
        for (let i = a; i <= b; i += 1) selection.add(ids[i]);
        render();
      } else {
        selectRow(row.dataset.id);
      }
      return;
    }
    if (event.target.closest("#select-mode")) {
      document.body.classList.add("select-mode");
      render();
      return;
    }
    const open = event.target.closest(".row-open");
    if (open) {
      const row = open.closest(".row");
      if (!row) return;
      if (document.body.classList.contains("select-mode")) selectRow(row.dataset.id);
      else {
        details.open(row.dataset.id);
        render();
      }
      return;
    }
    const action = event.target.closest("[data-action]");
    if (action) {
      const row = action.closest(".row");
      if (!row) {
        if (action.dataset.action === "add-empty") add.open();
        return;
      }
      const t = state.get(row.dataset.id);
      if (!t) return;
      const what = action.dataset.action;
      if (what === "process") process.open(t, action);
      else if (what === "force-move") process.forceMove([t.id]);
      else if (what === "pause") api.request("POST", `/api/torrents/${t.id}/${t.paused ? "resume" : "pause"}`).catch((e) => toast({ level: "error", title: "No se pudo", message: e.message }));
      else if (what === "resume-one") api.request("POST", `/api/torrents/${t.id}/resume`).catch((e) => toast({ level: "error", title: "No se pudo", message: e.message }));
      else if (what === "copy") copyPath(t);
      else if (what === "remove") removeOne(t);
      return;
    }
    const bulk = event.target.closest("[data-bulk]");
    if (bulk) runBulkAction(bulk);
  });
  const selbar = document.getElementById("selbar");
  if (selbar && selbar.dataset.bound !== "1") {
    selbar.dataset.bound = "1";
    selbar.addEventListener("click", (event) => {
      if (event.target.closest("#selbar-clear")) {
        clearSelection();
        return;
      }
      const bulk = event.target.closest("[data-bulk]");
      if (bulk) runBulkAction(bulk);
    });
  }
}

export function mount(container, params = {}) {
  root = container;
  collapsed = readCollapsed();
  if (isTab(params.tab)) {
    activeTab = params.tab;
    chosenTab = params.tab;
  } else if (chosenTab) {
    activeTab = chosenTab;
  } else {
    activeTab = defaultTab();
    chosenTab = activeTab;
  }
  selection.clear();
  bindRoot();
  renderShell();
  render();
  unsubscribe = state.subscribe(() => render());
}

export function unmount() {
  details.close();
  unsubscribe?.();
  unsubscribe = null;
  if (root) delete root.dataset.listTab;
  root = null;
  selection.clear();
  const selbar = document.getElementById("selbar");
  if (selbar) selbar.hidden = true;
  document.body.classList.remove("has-selection", "select-mode");
}

export function changeTabByIndex(index) {
  changeTab(TABS[index]?.id);
}
export { focusRow, openFocused, toggleFocused, selectAll, clearSelection };

export function activeTabId() {
  return activeTab;
}

// Tecla `p` en Descargado (docs/UI.md §18): con selección que tenga alguna
// película procesable, el lote; si no, la fila enfocada.
export function processShortcut() {
  if (selection.size > 0 && selectedTorrents().some(process.canProcess)) {
    processSelected(document.querySelector('#selbar [data-bulk="process"]'));
    return;
  }
  const row = document.activeElement?.closest?.(".row");
  if (!row) return;
  const t = state.get(row.dataset.id);
  if (!t || !process.canProcess(t)) return;
  process.open(t, row.querySelector(".row-open"));
}

export function selectionPause() {
  runBulk("pause");
}
export function selectionResume() {
  runBulk("resume");
}
export function selectionDelete() {
  removeSelected();
}
export function copyFocused() {
  const row = document.activeElement?.closest?.(".row");
  if (row) copyPath(state.get(row.dataset.id));
}
