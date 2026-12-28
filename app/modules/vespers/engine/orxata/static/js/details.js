// Panel de detalles (docs/UI.md §8): General, Ficheros, Pares y Trackers.

import * as state from "./state.js";
import * as api from "./api.js";
import * as process from "./process.js";
import { toast } from "./toast.js";
import { bytes, rate, eta, ratio, duration, percent, dateTime } from "./format.js";

const SECTIONS = [
  ["general", "General"],
  ["ficheros", "Ficheros"],
  ["pares", "Pares"],
  ["trackers", "Trackers"],
];
const PRIORITY_LABEL = { 0: "No descargar", 1: "Baja", 4: "Normal", 7: "Alta" };
const POLL_MS = 2000;
const SAVE_MS = 400;

let current = null;
let section = "general";
let detail = null;
let unsubscribe = null;
let poll = null;
let pendingPriorities = null;
let saveTimer = null;
let renderedSignature = "";

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

export function currentId() {
  return current;
}

function asides() {
  return document.getElementById("details");
}

// Insignia de procesado que gana al estado (docs/UI.md §7.6): process_stage,
// y process_error solo si no hay guardia ni error del torrent.
function processBadge(t) {
  if (t.process_stage == null && (t.guard || t.state === "error")) return null;
  return process.panelBadge(t);
}

function statusLabel(t) {
  const stage = t.process_stage != null ? processBadge(t) : null;
  if (stage) return stage.label;
  if (t.guard) return t.guard === "mount" ? "En pausa: disco no montado" : "En pausa: poco espacio";
  const labels = {
    metadata: "Obteniendo metadatos",
    checking: "Comprobando",
    queued: "En cola",
    downloading: "Descargando",
    seeding: t.seeding_stopped ? "Siembra terminada" : "Sembrando",
    paused: "En pausa",
    moving: "Moviendo",
    error: t.error || "Error",
  };
  return processBadge(t)?.label || labels[t.state] || t.state;
}

// Clase de la insignia de estado según docs/UI.md §8.
function badgeClass(t) {
  const tone = processBadge(t)?.tone;
  return tone ? ` badge-${tone}` : "";
}

// Lo que obliga a repintar la cabecera y las acciones cuando cambia.
function headSignature(t) {
  return [
    t.process_stage,
    t.process_error,
    t.paused,
    process.canProcess(t),
    process.canForceMove(t),
    Boolean(t.process_progress),
  ].join("|");
}

// Barra de 6 px de la cabecera: progreso de la descarga o, en procesado,
// indeterminada (determinada con process_progress en la copia).
function headBar(t) {
  if (process.isRunning(t)) {
    const pp = t.process_stage === "moving" ? t.process_progress : null;
    if (!pp) return `<div class="bar indeterminate"><i style="--p:1"></i></div>`;
    return `<div class="bar"><i style="--p:${process.copyFraction(pp.copied, pp.total)}"></i></div>`;
  }
  if (t.finished_at == null) {
    return `<div class="bar"><i style="--p:${Math.max(0, Math.min(1, t.progress || 0))}"></i></div>`;
  }
  return "";
}

// Botón «Mover igualmente» (docs/UI.md §7.11 y §8).
function forceButton(t, cls = "btn btn-secondary") {
  const folder = t.movie?.folder || t.name;
  const title = `El subtítulo ya está revisado: mover a ${esc(folder)}`;
  return `<button type="button" class="${cls}" data-action="force-move" title="${title}">${icon("i-film", "i-sm")}<span>Mover igualmente</span></button>`;
}

// Motivo completo del último fallo de procesado (docs/UI.md §8).
function processErrorHtml(t) {
  if (t.process_stage != null || t.process_error == null) return "";
  return (
    `<p class="panel-error">${icon("i-alert", "i-sm")}<span>${esc(t.process_error)}</span>` +
    `${process.canForceMove(t) ? forceButton(t) : ""}</p>`
  );
}

function generalRows(t) {
  const rows = [
    ["Estado", statusLabel(t)],
    ["Progreso", `${bytes(t.done)} / ${bytes(t.size)}`],
    ["Bajada", rate(t.down_rate)],
    ["Subida", rate(t.up_rate)],
  ];
  if (t.finished_at == null) rows.push(["Tiempo restante", eta(t.eta)]);
  rows.push(["Ratio", ratio(t.ratio)]);
  rows.push(["Subido", bytes(t.uploaded)]);
  rows.push(["Descargado", bytes(t.downloaded)]);
  rows.push(["Tiempo sembrando", duration(t.seeding_seconds)]);
  rows.push(["Semillas / pares", `${esc(t.seeds ?? 0)} / ${esc(t.peers ?? 0)}`]);
  rows.push(["Tipo", t.kind === "compartir" ? `Compartir · ${esc(t.share_sub || "")}` : "Puntual"]);
  rows.push(["Mover al terminar a", esc(t.moved ? `Movido a ${t.move_to || ""}` : t.move_to || "No")]);
  rows.push(["Carpeta", `<span class="mono">${esc(t.content_path)}</span>`]);
  rows.push([
    "Ruta de Windows",
    t.windows_path
      ? `<span class="mono">${esc(t.windows_path)}</span><button type="button" class="icon-btn" data-action="copy" aria-label="Copiar ruta" title="Copiar ruta">${icon("i-copy", "i-sm")}</button><a class="icon-btn" href="orxata-abrir:${encodeURIComponent(t.windows_path)}" aria-label="Abrir en el Explorador" title="Abrir en el Explorador">${icon("i-folder", "i-sm")}</a>`
      : "—",
  ]);
  rows.push(["Añadido", dateTime(t.added_at)]);
  rows.push(["Terminado", t.finished_at ? dateTime(t.finished_at) : "—"]);
  rows.push([
    "Identificador",
    `<span class="mono break">${esc(t.id)}</span><button type="button" class="icon-btn" data-action="copy-id" aria-label="Copiar identificador" title="Copiar identificador">${icon("i-copy", "i-sm")}</button>`,
  ]);
  if (t.error) rows.push(["Error", `<span class="tone-danger">${esc(t.error)}</span>`]);
  return rows.map(([k, v]) => `<div class="dl-row"><dt>${k}</dt><dd>${v}</dd></div>`).join("");
}

function filesHtml() {
  if (!detail) return `<p class="muted">Cargando…</p>`;
  if (!detail.files.length) return `<p class="muted">La lista de ficheros aparecerá cuando lleguen los metadatos.</p>`;
  const total = detail.files.reduce((sum, f) => sum + f.size, 0);
  const options = (priority) =>
    [0, 1, 4, 7].map((p) => `<option value="${p}"${Number(priority) === p ? " selected" : ""}>${PRIORITY_LABEL[p]}</option>`).join("");
  return (
    `<div class="files-head"><span>${esc(detail.files.length)} ficheros · ${bytes(total)}</span>` +
    `<label class="files-all">Prioridad de todos <select id="files-all"><option value="">—</option>${options(-1)}</select></label></div>` +
    `<ul class="files">` +
    detail.files
      .map(
        (f) =>
          `<li class="file-row${Number(f.priority) === 0 ? " off" : ""}" data-index="${esc(f.index)}">` +
          `<span class="file-path"><span class="dir">${esc(f.path.split("/").slice(0, -1).join("/"))}${f.path.includes("/") ? "/" : ""}</span><span>${esc(f.path.split("/").pop())}</span></span>` +
          `<span class="file-meta">${percent(f.progress)} · ${bytes(f.size)}</span>` +
          `<select class="file-priority" aria-label="Prioridad de ${esc(f.path)}">${options(f.priority)}</select>` +
          `</li>`,
      )
      .join("") +
    `</ul>`
  );
}

function peersHtml() {
  if (!detail) return `<p class="muted">Cargando…</p>`;
  if (!detail.peers.length) return `<p class="muted">Sin pares conectados.</p>`;
  const rows = [...detail.peers].sort((a, b) => b.down_rate - a.down_rate);
  return (
    `<table class="peers"><thead><tr><th>IP</th><th>Cliente</th><th class="num">↓</th><th class="num">↑</th><th class="num">Progreso</th></tr></thead><tbody>` +
    rows
      .map(
        (p) =>
          `<tr><td class="mono">${esc(p.ip)}</td><td>${esc(p.client)}</td><td class="num">${rate(p.down_rate)}</td><td class="num">${rate(p.up_rate)}</td><td class="num">${percent(p.progress)}</td></tr>`,
      )
      .join("") +
    `</tbody></table>`
  );
}

function trackersHtml() {
  if (!detail) return `<p class="muted">Cargando…</p>`;
  if (!detail.trackers.length) return `<p class="muted">Sin trackers.</p>`;
  const badge = { working: ["Funciona", "up"], updating: ["Actualizando", "accent"], error: ["Error", "danger"], idle: ["Inactivo", "text-2"] };
  return detail.trackers
    .map((t) => {
      const [label, tone] = badge[t.status] || ["Inactivo", "text-2"];
      return (
        `<div class="tracker"><div class="tracker-url mono">${esc(t.url)}</div>` +
        `<div class="tracker-meta"><span class="badge tone-${tone}-soft tone-${tone}">${label}</span> Nivel ${esc(t.tier)} · ${esc(t.seeds)} semillas · ${esc(t.peers)} pares</div>` +
        (t.message ? `<div class="tracker-msg${t.status === "error" ? " tone-danger" : ""}">${esc(t.message)}</div>` : "") +
        `</div>`
      );
    })
    .join("");
}

function sectionHtml() {
  if (section === "general") return `<div class="dl">${generalRows(state.get(current) || {})}</div>`;
  return `<div class="panel-section">${section === "ficheros" ? filesHtml() : section === "pares" ? peersHtml() : trackersHtml()}</div>`;
}

function updateNarrow() {
  document.body.classList.toggle("narrow", Boolean(current) && window.innerWidth >= 1280 && window.innerWidth < 1480);
}

function render() {
  const t = state.get(current);
  const aside = asides();
  if (!t || !aside) return;
  aside.innerHTML =
    headHtml(t) +
    `<div class="panel-actions">${actionsHtml(t)}</div>` +
    `<nav class="panel-tabs" role="tablist">${SECTIONS.map(([id, label]) => `<button type="button" role="tab" class="ptab" aria-selected="${id === section}" data-section="${id}">${label}</button>`).join("")}</nav>` +
    `<div class="panel-body">${sectionHtml()}</div>`;
  renderedSignature = headSignature(t);
  aside.hidden = false;
  aside.classList.add("open");
  aside.setAttribute("aria-modal", String(window.innerWidth < 1280));
  document.body.classList.toggle("panel-open", true);
  updateNarrow();
  if (section !== "general" && !detail) loadDetail();
}

function headHtml(t) {
  return (
    `<header class="panel-head"><h2 id="details-title">${esc(t.name)}</h2>` +
    `<button type="button" class="icon-btn" data-action="close" aria-label="Cerrar" title="Cerrar">${icon("i-x")}</button>` +
    `<div class="panel-status"><span class="badge${badgeClass(t)}">${esc(statusLabel(t))}</span><span class="num pct">${percent(t.progress)}</span></div>` +
    headBar(t) +
    processErrorHtml(t) +
    `</header>`
  );
}

// Repinta solo cabecera y acciones (cambio de etapa de procesado), sin tocar
// las pestañas ni el cuerpo, y devuelve el foco si estaba en ellas.
function renderHead(t, aside) {
  const active = document.activeElement;
  const head = aside.querySelector(".panel-head");
  const actions = aside.querySelector(".panel-actions");
  if (!head || !actions) {
    render();
    return;
  }
  const focusKey = [head, actions].some((zone) => zone.contains(active))
    ? active.dataset?.action
      ? `[data-action="${active.dataset.action}"]`
      : active.id
        ? `#${active.id}`
        : null
    : null;
  head.outerHTML = headHtml(t);
  actions.innerHTML = actionsHtml(t);
  renderedSignature = headSignature(t);
  if (focusKey) aside.querySelector(`.panel-head ${focusKey}, .panel-actions ${focusKey}`)?.focus();
}

function actionsHtml(t) {
  const actions = [];
  const force = process.canForceMove(t);
  if (force) {
    actions.push(`<button type="button" class="btn btn-primary" data-action="force-move" title="Mover igualmente">${icon("i-film", "i-sm")}<span>Mover igualmente</span></button>`);
  }
  if (process.canProcess(t)) {
    const cls = force ? "btn btn-secondary" : "btn btn-primary";
    actions.push(`<button type="button" class="${cls}" data-action="process" title="Procesar película">${icon("i-film", "i-sm")}<span>Procesar película</span></button>`);
  }
  const queueTitle = t.process_stage === "queued" ? "Está en la cola de procesado" : "Se está procesando";
  const resumeBlocked = t.paused && t.process_stage != null;
  actions.push(`<button type="button" class="btn btn-secondary" data-action="pause"${resumeBlocked ? ` disabled title="${queueTitle}"` : ""}>${t.paused ? "Reanudar" : "Pausar"}</button>`);
  actions.push(`<button type="button" class="btn btn-secondary" data-action="copy">${icon("i-copy", "i-sm")}<span>Copiar ruta</span></button>`);
  const removeDisabled = process.isRunning(t) ? ` disabled title="No se puede borrar mientras se procesa"` : "";
  const recheckDisabled = t.process_stage != null ? ` disabled title="${queueTitle}"` : "";
  actions.push(
    `<div class="menu-wrap"><button type="button" class="icon-btn" id="details-more" aria-label="Más acciones" title="Más acciones" aria-haspopup="menu">${icon("i-more")}</button><div class="menu" id="details-menu" role="menu" hidden>` +
      `<button type="button" role="menuitem" data-action="recheck"${recheckDisabled}>Comprobar datos</button>` +
      `<button type="button" role="menuitem" data-action="reannounce">Volver a anunciar</button>` +
      `<button type="button" role="menuitem" class="tone-danger" data-action="remove"${removeDisabled}>Borrar…</button></div></div>`,
  );
  return actions.join("");
}

// Parchea solo lo que cambia en cada delta, sin reescribir el panel.
function onState() {
  if (!current) return;
  const t = state.get(current);
  if (!t) {
    close();
    return;
  }
  const aside = asides();
  if (!aside) return;
  if (headSignature(t) !== renderedSignature) renderHead(t, aside);
  const title = aside.querySelector("#details-title");
  if (title) title.textContent = t.name;
  const badge = aside.querySelector(".panel-status .badge");
  if (badge) badge.textContent = statusLabel(t);
  const pct = aside.querySelector(".panel-status .pct");
  if (pct) pct.textContent = percent(t.progress);
  const bar = aside.querySelector(".panel-head .bar > i");
  if (bar) {
    const pp = process.isRunning(t) && t.process_stage === "moving" ? t.process_progress : null;
    const fraction = process.isRunning(t) ? (pp ? process.copyFraction(pp.copied, pp.total) : 1) : t.progress || 0;
    bar.style.setProperty("--p", Math.max(0, Math.min(1, fraction)));
  }
  if (section === "general") {
    const dl = aside.querySelector(".panel-body .dl");
    if (dl) dl.innerHTML = generalRows(t);
  }
}

async function loadDetail() {
  const id = current;
  if (!id) return;
  try {
    const data = await api.request("GET", `/api/torrents/${id}`);
    if (current !== id) return; // respuesta obsoleta
    detail = data;
    if (section !== "general") patchSection();
  } catch (error) {
    if (current === id) {
      toast({ level: "error", title: "No se pudieron cargar los detalles", message: error.message });
    }
  }
}

function patchSection() {
  const container = asides()?.querySelector(".panel-section");
  if (!container) {
    render();
    return;
  }
  if (section === "ficheros") {
    patchFiles(container);
  } else {
    container.innerHTML = section === "pares" ? peersHtml() : trackersHtml();
  }
}

// Actualiza progreso y tamaño de cada fichero sin tocar los <select>.
function patchFiles(container) {
  const rows = container.querySelectorAll(".file-row");
  if (!detail || rows.length !== detail.files.length) {
    container.innerHTML = filesHtml();
    return;
  }
  for (const f of detail.files) {
    const row = container.querySelector(`.file-row[data-index="${f.index}"]`);
    if (!row) {
      container.innerHTML = filesHtml();
      return;
    }
    const meta = row.querySelector(".file-meta");
    if (meta) meta.textContent = `${percent(f.progress)} · ${bytes(f.size)}`;
    row.classList.toggle("off", Number(f.priority) === 0);
  }
}

function startPoll() {
  stopPoll();
  if (section === "general") return;
  poll = setInterval(() => {
    if (!document.hidden && current) loadDetail();
  }, POLL_MS);
}

function stopPoll() {
  if (poll) clearInterval(poll);
  poll = null;
}

export function open(id) {
  current = id;
  section = "general";
  detail = null;
  if (!unsubscribe) unsubscribe = state.subscribe(onState);
  render();
  startPoll();
}

export function close() {
  current = null;
  detail = null;
  stopPoll();
  const aside = asides();
  if (aside) {
    aside.hidden = true;
    aside.classList.remove("open");
    aside.innerHTML = "";
  }
  document.body.classList.remove("panel-open", "narrow");
  document.dispatchEvent(new Event("details-closed"));
}

function isOpen() {
  return Boolean(current);
}

function openConfirm(name, queued) {
  return new Promise((resolve) => {
    const dialog = document.getElementById("confirm");
    document.getElementById("confirm-title").textContent = `¿Borrar «${name}»?`;
    document.getElementById("confirm-text").textContent = "Se quita de orxata. Los ficheros se conservan salvo que marques la casilla.";
    const files = document.getElementById("confirm-files");
    const accept = document.getElementById("confirm-accept");
    const form = document.getElementById("confirm-form");
    const cancel = document.getElementById("confirm-cancel");
    const queueNote = document.getElementById("confirm-queue");
    let settled = false;
    queueNote.hidden = !queued;
    queueNote.textContent = "Sale también de la cola de procesado.";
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
    function onCancel() {
      finish(null);
    }
    function onFiles() {
      accept.textContent = files.checked ? "Borrar con ficheros" : "Borrar";
    }
    function onSubmit(event) {
      event.preventDefault();
      finish(files.checked);
    }
    function onClose() {
      finish(null);
    }
    form.addEventListener("submit", onSubmit);
    cancel.addEventListener("click", onCancel);
    files.addEventListener("change", onFiles);
    dialog.addEventListener("close", onClose);
    dialog.showModal();
    cancel.focus();
  });
}

async function doAction(action, t, element) {
  if (action === "close") return close();
  if (action === "pause") {
    try {
      await api.request("POST", `/api/torrents/${t.id}/${t.paused ? "resume" : "pause"}`);
    } catch (error) {
      toast({ level: "error", title: "No se pudo", message: error.message });
    }
  } else if (action === "process") {
    process.open(t, element);
  } else if (action === "force-move") {
    process.forceMove([t.id]);
  } else if (action === "recheck" || action === "reannounce") {
    try {
      await api.request("POST", `/api/torrents/${t.id}/${action}`);
    } catch (error) {
      toast({ level: "error", title: "No se pudo", message: error.message });
    }
  } else if (action === "remove") {
    const withFiles = await openConfirm(t.name, t.process_stage === "queued");
    if (withFiles === null) return;
    try {
      await api.request("DELETE", `/api/torrents/${t.id}?files=${withFiles ? 1 : 0}`);
      close();
    } catch (error) {
      toast({ level: "error", title: "No se pudo borrar", message: error.message });
    }
  }
}

function schedulePriorities() {
  if (saveTimer) clearTimeout(saveTimer);
  saveTimer = setTimeout(async () => {
    if (!current || !pendingPriorities) return;
    const priorities = pendingPriorities;
    pendingPriorities = null;
    try {
      await api.request("POST", `/api/torrents/${current}/files`, { priorities });
    } catch (error) {
      toast({ level: "error", title: "No se pudieron guardar las prioridades", message: error.message });
    }
  }, SAVE_MS);
}

function trapFocus(event) {
  if (event.key !== "Tab" || window.innerWidth >= 1280 || !isOpen()) return;
  const aside = asides();
  const focusables = aside.querySelectorAll('a[href], button:not([disabled]), input, select, textarea, [tabindex]:not([tabindex="-1"])');
  if (!focusables.length) return;
  const first = focusables[0];
  const last = focusables[focusables.length - 1];
  if (event.shiftKey && document.activeElement === first) {
    event.preventDefault();
    last.focus();
  } else if (!event.shiftKey && document.activeElement === last) {
    event.preventDefault();
    first.focus();
  }
}

function bind() {
  const aside = asides();
  aside.addEventListener("click", (event) => {
    const t = state.get(current);
    if (!t) return;
    const sec = event.target.closest("[data-section]");
    if (sec) {
      section = sec.dataset.section;
      detail = null;
      render();
      if (section !== "general") loadDetail();
      startPoll();
      return;
    }
    const action = event.target.closest("[data-action]");
    if (action) {
      const what = action.dataset.action;
      if (what === "copy") {
        if (t.windows_path) copy(t.windows_path);
      } else if (what === "copy-id") {
        copy(t.id);
      } else {
        doAction(what, t, action);
      }
      return;
    }
    if (event.target.closest("#details-more")) {
      const menu = document.getElementById("details-menu");
      menu.hidden = !menu.hidden;
    }
  });
  aside.addEventListener("keydown", trapFocus);
  aside.addEventListener("change", (event) => {
    if (!detail) return;
    if (event.target.id === "files-all") {
      const value = event.target.value;
      if (value === "") return;
      const priority = Number(value);
      pendingPriorities = detail.files.map(() => priority);
      detail.files.forEach((f) => {
        f.priority = priority;
      });
      schedulePriorities();
      render();
      return;
    }
    if (event.target.classList.contains("file-priority")) {
      const row = event.target.closest(".file-row");
      const index = Number(row.dataset.index);
      const priority = Number(event.target.value);
      detail.files = detail.files.map((f) => (f.index === index ? { ...f, priority } : f));
      pendingPriorities = detail.files.map((f) => f.priority);
      schedulePriorities();
    }
  });
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) stopPoll();
    else if (isOpen() && section !== "general") startPoll();
  });
  window.addEventListener("resize", updateNarrow);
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

function copy(text) {
  const done = () => toast({ level: "success", title: "Copiado", message: text });
  if (navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(text).then(done, () => fallbackCopy(text, done));
  } else {
    fallbackCopy(text, done);
  }
}

bind();
