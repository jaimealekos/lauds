// Diálogo de alta por lotes con explorador de carpetas (docs/UI.md §9).

import * as api from "./api.js";
import { toast } from "./toast.js";
import { bytes } from "./format.js";
import { addDestination } from "./routes.js";

let previews = [];
let errors = [];
let kind = "puntual";
let shareSub = "";
let subs = [];
let moveTo = "";
let moveActive = false;
let explorerOpen = false;
let explorerData = null;
let explorerMkdir = false;
let places = null;
let settings = null;
let reading = 0;
let newSub = false;

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const dialog = () => document.getElementById("add");
const $ = (id) => document.getElementById(id);

function itemHtml(p) {
  const size = p.size === -1 ? "Tamaño desconocido hasta recibir los metadatos" : bytes(p.size);
  const files = p.files || [];
  const expandable = files.length > 1;
  return (
    `<li class="add-item" data-token="${esc(p.token)}">` +
    `<div class="add-item-main">` +
    `${icon(p.source === "magnet" ? "i-magnet" : "i-file", "i-lg")}` +
    `<div class="add-item-info"><span class="add-item-name">${esc(p.name)}</span>` +
    `<span class="add-item-meta">${size} · ${esc(files.length)} ficheros</span>` +
    (p.duplicate ? `<span class="badge tone-warning-soft tone-warning">Ya existe: se añadirán sus trackers</span>` : "") +
    (p.error ? `<span class="add-item-error tone-danger">${esc(p.error)}</span>` : "") +
    `</div>` +
    `<div class="add-item-actions">` +
    (expandable ? `<button type="button" class="btn btn-ghost" data-act="expand" aria-expanded="${p.expanded}">Ficheros (${esc(p.selected.size)} de ${esc(files.length)})${icon("i-chev-down", `i-sm${p.expanded ? " flipped" : ""}`)}</button>` : "") +
    `<button type="button" class="icon-btn" data-act="remove" aria-label="Quitar de la lista" title="Quitar de la lista">${icon("i-x")}</button>` +
    `</div></div>` +
    (p.expanded && expandable ? `<div class="add-files">${filesHtml(p)}</div>` : "") +
    `</li>`
  );
}

function filesHtml(p) {
  const all = p.selected.size === p.files.length;
  const some = p.selected.size > 0 && !all;
  const selectedSize = p.files.reduce((sum, f) => (p.selected.has(f.index) ? sum + f.size : sum), 0);
  return (
    `<div class="add-files-head"><label class="check hit"><input type="checkbox" data-act="all"${all ? " checked" : ""} data-indeterminate="${some}" aria-label="Todos"></label><span class="num">${bytes(selectedSize)} de ${bytes(p.size)}</span></div>` +
    `<ul class="add-files-list">` +
    p.files
      .map((f) => {
        const last = p.selected.size === 1 && p.selected.has(f.index);
        return (
          `<li class="add-file"><label class="check hit"><input type="checkbox" data-file="${f.index}"${p.selected.has(f.index) ? " checked" : ""}${last ? ' disabled title="Debe quedar al menos un fichero"' : ""}></label>` +
          `<span class="file-path-sm">${esc(f.path)}</span><span class="num muted">${bytes(f.size)}</span></li>`
        );
      })
      .join("") +
    `</ul>`
  );
}

function kindHelp() {
  return kind === "compartir"
    ? "Se queda sembrando para siempre en la subcarpeta elegida."
    : "Se descarga en puntual y queda en Descargado; si eliges carpeta, se mueve allí al terminar y sale de la lista.";
}

function renderSubs() {
  const container = $("share-subs");
  if (newSub) {
    container.innerHTML = `<input type="text" id="new-sub-name" class="new-sub" placeholder="Nombre" size="12"><button type="button" class="btn btn-secondary" data-act="create-sub">Crear</button>`;
    $("new-sub-name").focus();
    return;
  }
  container.innerHTML =
    subs
      .map((s) => `<button type="button" class="chip${s.name === shareSub ? " chip-on" : ""}" data-sub="${esc(s.name)}">${esc(s.name)} ${esc(s.count)}</button>`)
      .join("") +
    `<button type="button" class="chip" data-act="new-sub">+ Nueva</button>`;
}

function renderExplorer() {
  const container = $("explorer");
  container.hidden = !explorerOpen;
  if (!explorerOpen) return;
  if (!explorerData) {
    container.innerHTML = `<p class="muted">Cargando…</p>`;
    return;
  }
  const crumbs = [];
  const parts = explorerData.path ? explorerData.path.split("/").filter(Boolean) : [];
  let acc = "";
  crumbs.push(`<button type="button" class="crumb" data-path="">Raíces</button>`);
  for (const part of parts) {
    acc += `/${part}`;
    crumbs.push(`<button type="button" class="crumb" data-path="${esc(acc)}">${esc(part)}</button>`);
  }
  const favorites = (places?.favorites || [])
    .map((p) => `<button type="button" class="chip" data-path="${esc(p)}" title="${esc(p)}">${icon("i-star", "i-sm star-on")}${esc(p.split("/").pop() || p)}</button>`)
    .join("");
  const recent = (places?.recent || [])
    .map((p) => `<button type="button" class="chip" data-path="${esc(p)}" title="${esc(p)}">${icon("i-clock", "i-sm")}${esc(p.split("/").pop() || p)}</button>`)
    .join("");
  const dirs = explorerData.dirs || [];
  container.innerHTML =
    (favorites ? `<div class="explorer-row"><span class="field-label">Favoritos</span><div class="chips">${favorites}</div></div>` : "") +
    (recent ? `<div class="explorer-row"><span class="field-label">Recientes</span><div class="chips">${recent}</div></div>` : "") +
    `<div class="explorer-nav"><button type="button" class="icon-btn" data-act="up" aria-label="Subir" title="Subir"${explorerData.parent ? "" : " disabled"}>${icon("i-chev-left")}</button>` +
    `<div class="crumbs">${crumbs.join('<span class="sep">/</span>')}</div>` +
    `<button type="button" class="icon-btn" data-act="favorite" aria-label="Marcar favorita" title="Marcar favorita" aria-pressed="${(places?.favorites || []).includes(explorerData.path)}">${icon("i-star", (places?.favorites || []).includes(explorerData.path) ? "star-on" : "")}</button></div>` +
    `<ul class="explorer-list">${dirs.map((d) => `<li><button type="button" class="explorer-dir" data-path="${esc(d.path)}">${icon("i-folder", "i-lg")}${esc(d.name)}</button></li>`).join("") || '<li class="muted">No hay subcarpetas.</li>'}</ul>` +
    `<div class="explorer-foot">` +
    (explorerMkdir
      ? `<input type="text" id="new-dir-name" class="new-sub" placeholder="Nombre" size="12"><button type="button" class="btn btn-secondary" data-act="create-dir">Crear</button>`
      : `<button type="button" class="btn btn-ghost" data-act="mkdir">${icon("i-folder-plus", "i-sm")}<span>Nueva carpeta</span></button>`) +
    `<div class="spacer"></div><button type="button" class="btn btn-primary" data-act="use"${explorerData.path ? "" : " disabled"}>Usar esta carpeta</button></div>`;
}

function render() {
  const itemsBlock = $("add-items-block");
  itemsBlock.hidden = previews.length === 0;
  $("add-count").textContent = String(previews.length);
  $("add-items").innerHTML = previews.map(itemHtml).join("");

  const errorList = $("add-errors");
  errorList.hidden = errors.length === 0;
  errorList.innerHTML = errors
    .map((e, i) => `<li>«${esc(e.name)}»: ${esc(e.message)}<button type="button" class="icon-btn" data-error="${i}" aria-label="Descartar" title="Descartar">${icon("i-x", "i-sm")}</button></li>`)
    .join("");

  const readingRow = $("add-reading");
  readingRow.hidden = reading === 0;
  if (reading) $("add-reading-text").textContent = `Leyendo ${reading} elementos…`;

  const submit = $("add-submit");
  submit.textContent = previews.length ? `Añadir ${previews.length}` : "Añadir";
  submit.disabled = previews.length === 0 || (kind === "compartir" && !shareSub) || (kind === "puntual" && moveActive && !moveTo);
  submit.removeAttribute("aria-busy");

  $("kind-help").textContent = kindHelp();
  for (const button of $("kind-seg").querySelectorAll("[role=radio]")) {
    button.setAttribute("aria-checked", String(button.dataset.kind === kind));
  }
  $("share-block").hidden = kind !== "compartir";
  $("punctual-block").hidden = kind !== "puntual";
  $("share-help").textContent = kind === "compartir" && !shareSub ? "Elige una subcarpeta" : "";
  $("move-row").hidden = !(kind === "puntual" && moveActive);
  renderExplorer();

  for (const cb of $("add-items").querySelectorAll("[data-indeterminate='true']")) {
    cb.indeterminate = true;
  }
}

async function loadSettings() {
  if (settings) return;
  try {
    settings = await api.request("GET", "/api/settings");
  } catch (error) {
    settings = {};
    toast({ level: "error", title: "No se pudieron leer los ajustes", message: error.message });
  }
  kind = settings.default_kind || "puntual";
  shareSub = settings.default_share_sub || "";
}

async function loadSubs() {
  try {
    const data = await api.request("GET", "/api/share-subs");
    subs = data?.subs || [];
  } catch (error) {
    subs = [];
    toast({ level: "error", title: "No se pudieron leer las subcarpetas", message: error.message });
  }
  renderSubs();
}

async function loadPlaces() {
  try {
    places = await api.request("GET", "/api/dirs/places");
  } catch (error) {
    places = { favorites: [], recent: [] };
    toast({ level: "error", title: "No se pudieron leer las carpetas", message: error.message });
  }
}

async function loadDir(path) {
  explorerData = null;
  renderExplorer();
  try {
    const query = path ? `?path=${encodeURIComponent(path)}` : "";
    explorerData = await api.request("GET", `/api/dirs${query}`);
    explorerMkdir = false;
  } catch (error) {
    toast({ level: "error", title: "No se pudo abrir la carpeta", message: error.message });
  }
  renderExplorer();
}

async function openExplorer() {
  explorerOpen = true;
  explorerMkdir = false;
  renderExplorer();
  if (!places) await loadPlaces();
  await loadDir(explorerData?.path || null);
}

async function inspectForm(form) {
  reading = Math.max(1, form.getAll("file").length);
  render();
  try {
    const data = await api.upload("/api/inspect", form);
    for (const item of data?.items || []) {
      previews.push(normalize(item));
    }
    for (const error of data?.errors || []) {
      errors.push(error);
    }
  } catch (error) {
    toast({ level: "error", title: "No se pudo leer", message: error.message });
  } finally {
    reading = 0;
    render();
  }
}

function normalize(item) {
  return {
    ...item,
    selected: new Set((item.files || []).map((f) => f.index)),
    expanded: false,
    error: null,
  };
}

function inspectFiles(fileList) {
  const files = Array.from(fileList);
  const torrents = [];
  for (const file of files) {
    if (file.name.toLowerCase().endsWith(".torrent")) torrents.push(file);
    else toast({ level: "warning", title: "Solo se aceptan ficheros .torrent", message: `se ignoró «${file.name}»` });
  }
  if (!torrents.length) return;
  const form = new FormData();
  for (const file of torrents) form.append("file", file, file.name);
  inspectForm(form);
}

function inspectMagnets(text) {
  if (!text.trim()) return;
  const form = new FormData();
  form.set("magnets", text);
  $("magnets").value = "";
  $("read-magnets").disabled = true;
  inspectForm(form);
}

function buildItems() {
  return previews
    .filter((p) => p.token)
    .map((p) => {
      let priorities = null;
      if (p.files.length) {
        const all = p.selected.size === p.files.length;
        priorities = all ? null : p.files.map((f) => (p.selected.has(f.index) ? 4 : 0));
      }
      return { token: p.token, priorities };
    });
}

async function submit() {
  const button = $("add-submit");
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.innerHTML = `${icon("i-spinner", "spinner")}`;
  try {
    const payload = {
      items: buildItems(),
      kind,
      share_sub: kind === "compartir" ? shareSub : null,
      move_to: kind === "puntual" && moveActive && moveTo ? moveTo : null,
      paused: $("add-paused").checked,
    };
    const data = await api.request("POST", "/api/add", payload);
    const results = data?.results || [];
    const failed = results.filter((r) => r.status === "error");
    for (const result of failed) {
      const item = previews.find((p) => p.token === result.token);
      if (item) item.error = result.message;
    }
    previews = previews.filter((p) => failed.some((r) => r.token === p.token));
    if (failed.length) {
      toast({ level: "error", title: `${failed.length} no se pudo añadir` });
      render();
    } else {
      const added = results.filter((r) => r.status === "added").length;
      const merged = results.filter((r) => r.status === "merged").length;
      toast({ level: "success", title: `${added} añadidos · ${merged} fusionado${merged === 1 ? "" : "s"}` });
      previews = [];
      errors = [];
      if (dialog().open) dialog().close();
      const destination = addDestination(location.hash);
      if (destination) location.hash = destination;
    }
  } catch (error) {
    toast({ level: "error", title: "No se pudo añadir", message: error.message });
    render();
  }
}

export async function open(initial = []) {
  await loadSettings();
  for (const item of initial) previews.push(normalize(item));
  if (kind === "compartir") loadSubs();
  render();
  const el = dialog();
  if (!el.open) el.showModal();
  $("drop-zone").focus();
}

export function close() {
  const el = dialog();
  if (el.open) el.close();
}

function bind() {
  const el = dialog();
  el.addEventListener("click", (event) => {
    if (event.target.closest("#add-close") || event.target.closest("#add-cancel")) {
      close();
      return;
    }
    if (event.target.closest("#pick-files")) {
      $("file-input").click();
      return;
    }
    if (event.target.closest("#drop-zone")) {
      $("file-input").click();
      return;
    }
    if (event.target.closest("#read-magnets")) {
      inspectMagnets($("magnets").value);
      return;
    }
    const kindButton = event.target.closest("[data-kind]");
    if (kindButton) {
      kind = kindButton.dataset.kind;
      if (kind === "compartir") loadSubs();
      render();
      return;
    }
    if (event.target.closest("[data-act='new-sub']")) {
      newSub = true;
      renderSubs();
      return;
    }
    if (event.target.closest("[data-act='create-sub']")) {
      const name = $("new-sub-name").value.trim();
      if (!name) return;
      api
        .request("POST", "/api/share-subs", { name })
        .then(() => {
          shareSub = name;
          newSub = false;
          return loadSubs();
        })
        .then(render)
        .catch((error) => toast({ level: "error", title: "No se pudo crear", message: error.message }));
      return;
    }
    const subChip = event.target.closest("[data-sub]");
    if (subChip) {
      shareSub = subChip.dataset.sub;
      renderSubs();
      render();
      return;
    }
    if (event.target.closest("#pick-folder")) {
      if (explorerOpen) {
        explorerOpen = false;
        renderExplorer();
      } else {
        openExplorer();
      }
      return;
    }
    const explorerAct = event.target.closest("#explorer [data-act]");
    if (explorerAct && explorerOpen) {
      const act = explorerAct.dataset.act;
      if (act === "up") loadDir(explorerData.parent);
      else if (act === "favorite" && explorerData.path) {
        const isFav = (places?.favorites || []).includes(explorerData.path);
        api
          .request("POST", "/api/dirs/favorites", { path: explorerData.path, favorite: !isFav })
          .then((data) => {
            places = data;
            renderExplorer();
          })
          .catch((error) => toast({ level: "error", title: "No se pudo marcar", message: error.message }));
      } else if (act === "mkdir") {
        explorerMkdir = true;
        renderExplorer();
        $("new-dir-name")?.focus();
      } else if (act === "create-dir") {
        const name = $("new-dir-name")?.value.trim();
        if (!name) return;
        api
          .request("POST", "/api/dirs/mkdir", { parent: explorerData.path, name })
          .then((data) => loadDir(data.path))
          .catch((error) => toast({ level: "error", title: "No se pudo crear", message: error.message }));
      } else if (act === "use") {
        moveTo = explorerData.path;
        $("move-path").value = explorerData.windows_path || explorerData.path;
        $("move-path").title = explorerData.path;
        explorerOpen = false;
        render();
      }
      return;
    }
    const favChip = event.target.closest(".explorer-row .chip[data-path]");
    if (favChip && explorerOpen) {
      moveTo = favChip.dataset.path;
      $("move-path").value = favChip.dataset.path;
      $("move-path").title = favChip.dataset.path;
      explorerOpen = false;
      render();
      return;
    }
    const crumb = event.target.closest("[data-path]");
    if (crumb && explorerOpen) {
      loadDir(crumb.dataset.path || null);
      return;
    }
    const itemAct = event.target.closest("[data-act]");
    if (itemAct) {
      const li = itemAct.closest(".add-item");
      if (!li) return;
      const index = previews.findIndex((p) => p.token === li.dataset.token);
      const p = previews[index];
      if (!p) return;
      if (itemAct.dataset.act === "remove") {
        previews.splice(index, 1);
        render();
      } else if (itemAct.dataset.act === "expand") {
        p.expanded = !p.expanded;
        render();
      }
      return;
    }
    const errorButton = event.target.closest("[data-error]");
    if (errorButton) {
      errors.splice(Number(errorButton.dataset.error), 1);
      render();
    }
  });

  el.addEventListener("change", (event) => {
    if (event.target.id === "file-input") {
      inspectFiles(event.target.files);
      event.target.value = "";
      return;
    }
    if (event.target.name === "after") {
      moveActive = event.target.value === "move";
      render();
      return;
    }
    const li = event.target.closest(".add-item");
    if (!li) return;
    const p = previews.find((x) => x.token === li.dataset.token);
    if (!p) return;
    if (event.target.dataset.act === "all") {
      p.selected = event.target.checked ? new Set(p.files.map((f) => f.index)) : new Set();
      render();
    } else if (event.target.dataset.file !== undefined) {
      const index = Number(event.target.dataset.file);
      if (event.target.checked) p.selected.add(index);
      else if (p.selected.size > 1) p.selected.delete(index);
      render();
    }
  });

  $("magnets").addEventListener("input", () => {
    $("read-magnets").disabled = !$("magnets").value.trim();
  });
  $("magnets").addEventListener("paste", (event) => {
    const text = event.clipboardData?.getData("text");
    if (text && text.includes("magnet:?")) {
      event.preventDefault();
      inspectMagnets(text);
    }
  });

  const explorer = $("explorer");
  explorer.addEventListener("keydown", (event) => {
    if (!explorerOpen) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      explorerOpen = false;
      renderExplorer();
      return;
    }
    if (event.key === "Backspace" && document.activeElement?.tagName !== "INPUT") {
      event.preventDefault();
      if (explorerData?.parent) loadDir(explorerData.parent);
      return;
    }
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      const dirs = Array.from(explorer.querySelectorAll(".explorer-dir"));
      if (!dirs.length) return;
      event.preventDefault();
      const index = dirs.indexOf(document.activeElement);
      const next = index === -1 ? 0 : event.key === "ArrowDown" ? Math.min(dirs.length - 1, index + 1) : Math.max(0, index - 1);
      dirs[next].focus();
    } else if (event.key === "Enter") {
      const dir = document.activeElement?.closest?.(".explorer-dir");
      if (dir) {
        event.preventDefault();
        dir.click();
      }
    }
  });

  $("add-form").addEventListener("submit", (event) => {
    event.preventDefault();
    if (!$("add-submit").disabled) submit();
  });
  $("add-form").addEventListener("keydown", (event) => {
    if (event.key === "Escape" && explorerOpen) {
      event.preventDefault();
      event.stopPropagation();
      explorerOpen = false;
      renderExplorer();
      return;
    }
    if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
      event.preventDefault();
      if (!$("add-submit").disabled) submit();
    }
  });
}

export function openWithFiles(fileList) {
  open().then(() => inspectFiles(fileList));
}

export function pasteMagnets(text) {
  const magnets = text.split(/\s+/).filter((part) => part.startsWith("magnet:?"));
  if (!magnets.length) return false;
  open().then(() => inspectMagnets(magnets.join("\n")));
  return true;
}

// Entradas globales: soltar y pegar en cualquier parte (docs/UI.md §9).
export function initGlobal() {
  const drop = $("drop");
  let depth = 0;
  window.addEventListener("dragenter", (event) => {
    if (!Array.from(event.dataTransfer?.types || []).includes("Files")) return;
    depth += 1;
    drop.hidden = false;
  });
  window.addEventListener("dragover", (event) => {
    if (!drop.hidden) event.preventDefault();
  });
  window.addEventListener("dragleave", () => {
    depth -= 1;
    if (depth <= 0) {
      depth = 0;
      drop.hidden = true;
    }
  });
  window.addEventListener("drop", (event) => {
    const files = Array.from(event.dataTransfer?.files || []);
    if (!files.length) return;
    event.preventDefault();
    depth = 0;
    drop.hidden = true;
    openWithFiles(files);
  });
  document.addEventListener("paste", (event) => {
    const active = document.activeElement;
    if (active && (active.tagName === "INPUT" || active.tagName === "TEXTAREA" || active.isContentEditable)) return;
    const text = event.clipboardData?.getData("text");
    if (text && text.includes("magnet:?") && pasteMagnets(text)) event.preventDefault();
  });
}

// Abre el diálogo de alta con una lista de Preview ya obtenidas y, si las hay,
// con los errores que se muestran en el bloque 1. Lo usa uiextra (docs/UI.md §12.4).
export function openAddDialog(list, failed = []) {
  for (const error of Array.isArray(failed) ? failed : []) {
    errors.push(error);
  }
  return open(Array.isArray(list) ? list : []);
}

bind();
