// Pantalla Buscar con pestañas guardadas en el servidor (docs/UI.md §12).
// Monta y desmonta la vista; reutiliza api, format y toast de ui.

import * as api from "./api.js";
import { toast } from "./toast.js";
import { bytes, relTime } from "./format.js";

const CATEGORIES = [
  ["all", "Todas"],
  ["anime", "Anime"],
  ["books", "Libros"],
  ["games", "Juegos"],
  ["movies", "Películas"],
  ["music", "Música"],
  ["pictures", "Imágenes"],
  ["software", "Software"],
  ["tv", "Series"],
];

const SORT_KEYS = {
  seeds: (r) => (r.seeds ?? -1),
  size: (r) => (r.size ?? -1),
  leech: (r) => (r.leech ?? -1),
  pub_date: (r) => (r.pub_date ?? 0),
};
const POLL_MS = 1000;
const LIST_POLL_MS = 3000;
const FETCH_CONCURRENCY = 3;
const ENGINE_ERROR_CHARS = 48;

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

let root = null;
let active = false;
let tabs = [];
let activeId = null;
let lastActiveId = null;
const cache = new Map();
let pollTimer = null;
let pollErrorShown = false;
let listPollTimer = null;
let docClick = null;
let visibilityHandler = null;
let selbar = null;
let observer = null;
let plugins = [];
let selectedEngines = new Set();
let savedItems = [];

function norm(value) {
  return String(value || "").trim().toLowerCase();
}

// Clave estable de un resultado para fusionar y seleccionar.
export function resultKey(result) {
  return `${norm(result.name)}|${result.size ?? -1}`;
}

function sourcesOf(result) {
  if (Array.isArray(result.sources) && result.sources.length) {
    return result.sources.slice();
  }
  return result.plugin ? [result.plugin] : [];
}

// Fusiona resultados de varios motores por nombre y tamaño, une sus fuentes
// y deja la lista ordenada por semillas descendente (docs/UI.md §12.3).
export function mergeResults(list) {
  const map = new Map();
  for (const item of Array.isArray(list) ? list : []) {
    const key = resultKey(item);
    const previous = map.get(key);
    if (!previous) {
      map.set(key, { ...item, sources: sourcesOf(item) });
      continue;
    }
    const sources = new Set([...previous.sources, ...sourcesOf(item)]);
    previous.sources = [...sources];
    previous.seeds = Math.max(previous.seeds ?? -1, item.seeds ?? -1);
    previous.leech = Math.max(previous.leech ?? -1, item.leech ?? -1);
    if ((previous.size ?? -1) < 0 && (item.size ?? -1) >= 0) previous.size = item.size;
    if (!previous.link && item.link) previous.link = item.link;
    if (!previous.desc_link && item.desc_link) previous.desc_link = item.desc_link;
    if ((previous.pub_date ?? 0) < (item.pub_date ?? 0)) previous.pub_date = item.pub_date;
  }
  return [...map.values()].sort((a, b) => (b.seeds ?? -1) - (a.seeds ?? -1));
}

export function sortResults(list, key, dir = "desc") {
  const get = SORT_KEYS[key] || SORT_KEYS.seeds;
  const mul = dir === "asc" ? 1 : -1;
  return [...(list || [])].sort((a, b) => (get(a) - get(b)) * mul);
}

export function filterResults(list, { text = "", seedsOnly: onlySeeds = false } = {}) {
  const query = norm(text);
  return (list || []).filter((r) => {
    if (onlySeeds && !((r.seeds ?? 0) > 0)) return false;
    if (!query) return true;
    if (norm(r.name).includes(query)) return true;
    return sourcesOf(r).some((s) => norm(s).includes(query));
  });
}

function storeOf(id) {
  let tab = cache.get(id);
  if (!tab) {
    tab = {
      id,
      query: "",
      category: "all",
      plugins: null,
      at: 0,
      status: "running",
      engines: {},
      results: [],
      count: 0,
      loaded: false,
      loading: false,
      filterText: "",
      seedsOnly: false,
      sortKey: "seeds",
      sortDir: "desc",
      selection: new Set(),
      signature: null,
    };
    cache.set(id, tab);
  }
  return tab;
}

function activeStore() {
  return activeId ? cache.get(activeId) || null : null;
}

function enabledPlugins() {
  return plugins.filter((p) => p.enabled);
}

function categoryLabel(category) {
  return CATEGORIES.find(([value]) => value === category)?.[1] || category;
}

function writeHash(hash) {
  history.replaceState(null, "", hash);
}

function currentResults(tab) {
  return sortResults(filterResults(tab.results, { text: tab.filterText, seedsOnly: tab.seedsOnly }), tab.sortKey, tab.sortDir);
}

function clearTimer(name) {
  if (name === "active" && pollTimer) {
    clearTimeout(pollTimer);
    pollTimer = null;
  }
  if (name === "list" && listPollTimer) {
    clearTimeout(listPollTimer);
    listPollTimer = null;
  }
}

function clearPoll() {
  clearTimer("active");
}

function removeSelbar() {
  if (selbar) {
    selbar.remove();
    selbar = null;
  }
  document.body.classList.remove("has-selection");
}

/* ------------------------------ Marco ------------------------------ */

function searchShell() {
  const catOptions = CATEGORIES.map(([value, label]) => `<option value="${value}">${label}</option>`).join("");
  root.innerHTML =
    `<header class="screen-head"><h1>Buscar</h1><div class="screen-actions">` +
    `<button type="button" class="btn btn-ghost" id="search-close-all" hidden>${icon("i-x", "i-sm")}<span>Cerrar todas</span></button>` +
    `<a class="btn btn-secondary" href="#/ajustes/motores">${icon("i-settings", "i-sm")}<span>Gestionar motores</span></a>` +
    `</div></header>` +
    `<div class="search-tabs-bar">` +
    `<div class="search-tabs" role="tablist" aria-label="Búsquedas">` +
    `<div class="search-tabs-scroll" id="search-tabs-scroll"></div>` +
    `<button type="button" class="tab" id="search-tab-new" role="tab" aria-controls="results-block">` +
    `${icon("i-plus", "i-sm")}<span class="search-tab-new-label">Nueva búsqueda</span></button>` +
    `</div>` +
    `<button type="button" class="icon-btn" id="search-tabs-all" aria-haspopup="menu" hidden>` +
    `${icon("i-chev-down")}</button>` +
    `<div class="menu" id="search-tabs-menu" role="menu" hidden></div>` +
    `</div>` +
    `<form id="search-page-form" class="search-form" role="search">` +
    `<label class="field search-query" for="search-q"><span class="field-label">Consulta</span>` +
    `<span class="search-field">${icon("i-search", "i-sm")}<input id="search-q" type="search" placeholder="Buscar torrents…">` +
    `<span id="search-error" class="field-error" role="alert" hidden></span></span></label>` +
    `<label class="field search-cat" for="search-cat"><span class="field-label">Categoría</span>` +
    `<select id="search-cat">${catOptions}</select></label>` +
    `<div class="field search-engines"><span class="field-label">Motores</span>` +
    `<div class="menu-wrap"><button type="button" class="btn btn-secondary" id="engines-btn" aria-haspopup="true" aria-expanded="false">` +
    `Motores <span id="engines-count" class="num"></span> ${icon("i-chev-down", "i-sm")}</button>` +
    `<div class="menu" id="engines-menu" role="menu" hidden></div></div></div>` +
    `<div class="field search-submit"><span class="field-label">&nbsp;</span><div class="field-row">` +
    `<button type="submit" class="btn btn-primary" id="search-go">Buscar</button>` +
    `<button type="button" class="icon-btn" id="search-save" aria-pressed="false" aria-label="Guardar búsqueda" title="Guardar búsqueda">${icon("i-star")}</button>` +
    `</div></div>` +
    `</form>` +
    `<p id="search-live" class="sr-only" aria-live="polite"></p>` +
    `<div id="saved-block" class="search-block"></div>` +
    `<section id="results-block" hidden>` +
    `<div id="engines-status" class="engines-status" aria-live="polite"></div>` +
    `<div class="results-head">` +
    `<label class="search-field search-field-sm">${icon("i-search", "i-sm")}<input id="filter-input" type="search" placeholder="Filtrar resultados" aria-label="Filtrar resultados"></label>` +
    `<label class="check-line"><input type="checkbox" id="seeds-only"> Solo con semillas</label>` +
    `<span class="spacer"></span><span id="results-count" class="muted num"></span>` +
    `</div>` +
    `<div class="search-table-wrap"><table class="search-table"><thead><tr>` +
    `<th class="r-check"><label class="check hit"><input type="checkbox" id="search-master" aria-label="Seleccionar todos los resultados"></label></th>` +
    `<th class="th-name">Nombre</th>` +
    `<th>${sortHeader("size", "Tamaño")}</th>` +
    `<th>${sortHeader("seeds", "Semillas")}</th>` +
    `<th>${sortHeader("leech", "Pares")}</th>` +
    `<th>${sortHeader("pub_date", "Fecha")}</th>` +
    `<th></th></tr></thead><tbody id="search-rows"></tbody></table></div>` +
    `<div id="results-empty"></div>` +
    `</section>`;
}

function sortHeader(key, label) {
  return `<button type="button" class="sort-btn" data-sort="${key}">${esc(label)}<span class="sort-ind"></span></button>`;
}

function pluginAllows(plugin, category) {
  const cats = plugin.categories || [];
  return !cats.length || category === "all" || cats.includes(category);
}

function renderEnginesMenu() {
  const menu = root.querySelector("#engines-menu");
  if (!menu) return;
  const category = root.querySelector("#search-cat")?.value || "all";
  const enabled = enabledPlugins();
  menu.innerHTML =
    `<div class="menu-actions"><button type="button" data-engines-all>Todos</button><button type="button" data-engines-none>Ninguno</button></div>` +
    `<div class="menu-sep"></div>` +
    (enabled.length
      ? enabled
          .map((p) => {
            const ok = pluginAllows(p, category);
            return (
              `<label class="menu-check${ok ? "" : " off"}"${ok ? "" : ` title="No tiene la categoría ${esc(category)}"`}>` +
              `<input type="checkbox" data-engine="${esc(p.name)}"${selectedEngines.has(p.name) ? " checked" : ""}${ok ? "" : " disabled"}>` +
              `<span>${esc(p.display_name || p.name)}<small>${esc((p.categories || []).join(", "))}</small></span></label>`
            );
          })
          .join("")
      : `<p class="menu-empty">No hay motores habilitados.</p>`);
}

function renderEnginesStatus() {
  const status = root.querySelector("#engines-status");
  const button = root.querySelector("#engines-btn");
  const count = root.querySelector("#engines-count");
  const enabled = enabledPlugins();
  if (button) button.setAttribute("aria-expanded", String(!root.querySelector("#engines-menu")?.hidden));
  if (count) count.textContent = `(${selectedEngines.size} de ${enabled.length})`;
  if (!status) return;
  const tab = activeStore();
  if (!tab?.engines) {
    status.innerHTML = "";
    return;
  }
  const perPlugin = {};
  for (const r of tab.results) for (const s of sourcesOf(r)) perPlugin[s] = (perPlugin[s] || 0) + 1;
  const stop = tab.status === "running"
    ? `<button type="button" class="btn btn-secondary" id="search-stop">${icon("i-x", "i-sm")}<span>Detener</span></button>`
    : "";
  status.innerHTML =
    `<div class="engines-chips">` +
    Object.entries(tab.engines)
      .map(([name, state]) => {
        if (state === "running") return `<span class="engine-chip">${icon("i-spinner", "i-sm spinner")}${esc(name)}</span>`;
        if (state === "done") return `<span class="engine-chip">${icon("i-check", "i-sm tone-up")}${esc(name)} <span class="num">${perPlugin[name] || 0}</span></span>`;
        if (state === "timeout") return `<span class="engine-chip">${icon("i-clock", "i-sm tone-warning")}${esc(name)}: sin respuesta</span>`;
        if (state === "cancelled") return `<span class="engine-chip">${icon("i-x", "i-sm")}${esc(name)}: detenido</span>`;
        const reason = state.replace(/^error:\s*/, "");
        const short = reason.length > ENGINE_ERROR_CHARS ? `${reason.slice(0, ENGINE_ERROR_CHARS)}…` : reason;
        return `<span class="engine-chip engine-chip-error" title="${esc(reason)}">${icon("i-alert", "i-sm tone-danger")}${esc(name)}: ${esc(short)}</span>`;
      })
      .join("") +
    `</div>${stop}`;
  syncSearchButton();
}

function renderSaved() {
  const block = root.querySelector("#saved-block");
  if (!block) return;
  const query = root.querySelector("#search-q")?.value.trim();
  if (activeId || query) {
    block.hidden = true;
    block.innerHTML = "";
    return;
  }
  block.hidden = false;
  if (!enabledPlugins().length) {
    block.innerHTML = emptyState("i-search", "No hay motores de búsqueda", "Instala un plugin de qBittorrent para buscar.", {
      href: "#/ajustes/motores",
      label: "Gestionar motores",
    });
    return;
  }
  if (!savedItems.length) {
    block.innerHTML =
      `<div class="search-group"><span class="field-label">Guardadas</span>` +
      `<p class="help">Pulsa la estrella junto a Buscar para guardar una búsqueda y lanzarla desde aquí.</p></div>`;
    return;
  }
  block.innerHTML =
    `<div class="search-group"><span class="field-label">Guardadas</span><div class="chips">${savedItems
      .map((s) => {
        const category = s.category && s.category !== "all" ? ` · ${categoryLabel(s.category)}` : "";
        return `<button type="button" class="chip" data-run="${esc(s.query)}" data-cat="${esc(s.category || "all")}">${icon("i-star", "i-sm star-on")}${esc(s.query)}<span class="muted">${esc(category)}</span></button>`;
      })
      .join("")}</div></div>`;
}

function resultRow(r, tab) {
  const key = resultKey(r);
  const sources = sourcesOf(r);
  const fused = sources.length > 1;
  const seeds = (r.seeds ?? -1) > 0 ? String(r.seeds) : "—";
  return (
    `<tr class="result-row" data-key="${esc(key)}">` +
    `<td class="r-check"><label class="check hit"><input type="checkbox" data-check="${esc(key)}"${tab.selection.has(key) ? " checked" : ""} aria-label="Seleccionar ${esc(r.name)}"></label></td>` +
    `<td class="r-name"><span class="r-title">${esc(r.name)}</span>` +
    `<span class="r-sources">${fused ? `<span class="badge tone-accent tone-accent-soft">×${sources.length}</span>` : ""}${esc(sources.join(" · "))}</span></td>` +
    `<td class="num">${esc(r.size >= 0 ? bytes(r.size) : "—")}</td>` +
    `<td class="num ${seeds === "—" ? "" : "up"}">${esc(seeds)}</td>` +
    `<td class="num">${esc(r.leech >= 0 ? String(r.leech) : "—")}</td>` +
    `<td class="num muted">${r.pub_date ? esc(relTime(r.pub_date)) : "—"}</td>` +
    `<td class="r-actions">` +
    (/^https?:\/\//i.test(r.desc_link || "")
      ? `<a class="icon-btn" href="${esc(r.desc_link)}" target="_blank" rel="noopener noreferrer" aria-label="Abrir ficha" title="Abrir ficha">${icon("i-external")}</a>`
      : "") +
    `<button type="button" class="icon-btn tone-accent" data-add="${esc(key)}" aria-label="Añadir" title="Añadir">${icon("i-plus")}</button>` +
    `</td></tr>`
  );
}

function rowsSignature(tab, list) {
  const selected = [...tab.selection].sort().join("|");
  const rows = list
    .map((r) =>
      [resultKey(r), r.seeds ?? -1, r.leech ?? -1, r.pub_date ?? 0, r.desc_link || "", sourcesOf(r).join(",")].join("~")
    )
    .join("\n");
  return `${selected}\n${rows}`;
}

function renderResults() {
  const block = root.querySelector("#results-block");
  const tab = activeStore();
  if (!block) return;
  block.hidden = !tab;
  if (!tab) {
    removeSelbar();
    return;
  }
  if (!tab.loaded && !tab.results.length) {
    root.querySelector("#results-count").textContent = "";
    root.querySelector("#search-rows").innerHTML =
      `<tr class="search-skeleton"><td colspan="7"><span class="skeleton-block"></span></td></tr>`.repeat(4);
    root.querySelector("#results-empty").innerHTML = "";
    renderEnginesStatus();
    return;
  }
  const list = currentResults(tab);
  const total = tab.results.length;
  root.querySelector("#results-count").textContent = `${list.length} de ${total} resultado${total === 1 ? "" : "s"}`;
  const tbody = root.querySelector("#search-rows");
  const signature = rowsSignature(tab, list);
  if (signature !== tab.signature) {
    const activeEl = document.activeElement;
    const focusKey = activeEl && tbody.contains(activeEl) ? activeEl.dataset.check || activeEl.dataset.add || null : null;
    tbody.innerHTML = list.map((r) => resultRow(r, tab)).join("");
    tab.signature = signature;
    if (focusKey) {
      const restored = [...tbody.querySelectorAll("[data-check], [data-add]")].find(
        (el) => el.dataset.check === focusKey || el.dataset.add === focusKey
      );
      restored?.focus();
    }
  }
  const master = root.querySelector("#search-master");
  if (master) {
    const all = list.length > 0 && list.every((r) => tab.selection.has(resultKey(r)));
    master.checked = all;
    master.indeterminate = !all && list.some((r) => tab.selection.has(resultKey(r)));
  }
  for (const button of root.querySelectorAll(".sort-btn")) {
    const on = button.dataset.sort === tab.sortKey;
    const th = button.closest("th");
    th.setAttribute("aria-sort", on ? (tab.sortDir === "asc" ? "ascending" : "descending") : "none");
    const ind = button.querySelector(".sort-ind");
    if (ind) ind.innerHTML = on ? icon(tab.sortDir === "asc" ? "i-chev-up" : "i-chev-down", "i-sm") : "";
  }
  root.querySelector("#results-empty").innerHTML =
    tab.status === "done" && !total
      ? emptyState("i-search", "Sin resultados", "Prueba otra palabra, otra categoría o activa más motores.")
      : "";
  renderEnginesStatus();
  updateSelbar();
}

function emptyState(iconName, title, text, action = null) {
  return (
    `<div class="empty">${icon(iconName, "empty-icon")}<h2>${esc(title)}</h2><p>${esc(text)}</p>` +
    (action ? `<a class="btn btn-secondary" href="${action.href}">${esc(action.label)}</a>` : "") +
    `</div>`
  );
}

function updateSelbar() {
  const tab = activeStore();
  if (!tab || !tab.selection.size) {
    removeSelbar();
    return;
  }
  if (!selbar) {
    selbar = document.createElement("div");
    selbar.className = "selbar";
    selbar.id = "search-selbar";
    selbar.setAttribute("role", "toolbar");
    selbar.setAttribute("aria-label", "Acciones de selección");
    // La barra cuelga de body, fuera de root: necesita su propio manejador.
    selbar.addEventListener("click", onSelbarClick);
    document.body.appendChild(selbar);
  }
  document.body.classList.add("has-selection");
  const count = tab.selection.size;
  selbar.innerHTML =
    `<span class="num" id="search-selbar-count">${count} seleccionado${count === 1 ? "" : "s"}</span>` +
    `<div class="spacer"></div>` +
    `<button type="button" class="btn btn-primary" id="search-add-lot">${icon("i-plus", "i-sm")}<span>Añadir ${count} al lote</span></button>` +
    `<button type="button" class="icon-btn" id="search-clear" aria-label="Quitar selección" title="Quitar selección">${icon("i-x")}</button>`;
}

function onSelbarClick(event) {
  if (event.target.closest("#search-add-lot")) {
    addSelected();
    return;
  }
  if (event.target.closest("#search-clear")) {
    const tab = activeStore();
    if (tab) {
      tab.selection.clear();
      updateSelbar();
      renderResults();
    }
  }
}

function runPool(items, size, worker) {
  let index = 0;
  const workers = Array.from({ length: Math.min(size, items.length) }, async () => {
    while (index < items.length) {
      const current = items[index];
      index += 1;
      await worker(current);
    }
  });
  return Promise.all(workers);
}

async function addSelected() {
  const tab = activeStore();
  if (!tab) return;
  const chosen = tab.results.filter((r) => tab.selection.has(resultKey(r)));
  if (!chosen.length) return;
  tab.selection.clear();
  updateSelbar();
  renderResults();
  const { openAddDialog } = await import("./add.js");
  const failures = [];
  let opened = false;
  await runPool(chosen, FETCH_CONCURRENCY, async (r) => {
    try {
      const preview = await api.request("POST", "/api/search/fetch", { plugin: sourcesOf(r)[0] || "", link: r.link });
      opened = true;
      openAddDialog([preview]);
    } catch (error) {
      failures.push({ name: r.name, message: error.message });
    }
  });
  if (failures.length || !opened) {
    openAddDialog([], failures);
    if (!opened && failures.length) toast({ level: "error", title: "No se pudo añadir", message: `${failures.length} resultado(s) fallaron.` });
  }
}

/* --------------------------- Pestañas --------------------------- */

function tabAria(tab) {
  if (tab.status === "running") return `${tab.query}, buscando`;
  if (tab.status === "cancelled") return `${tab.query}, detenida, ${tab.count} resultados`;
  return `${tab.query}, ${tab.count} resultados`;
}

function tabTitle(tab) {
  return tab.category && tab.category !== "all" ? `${tab.query} · ${categoryLabel(tab.category)}` : tab.query;
}

function tabIndicator(tab) {
  if (tab.status === "running") return icon("i-spinner", "i-sm spinner");
  return `<span class="counter">${tab.count}</span>`;
}

function renderTabs() {
  const scroll = root.querySelector("#search-tabs-scroll");
  const newButton = root.querySelector("#search-tab-new");
  if (!scroll || !newButton) return;
  scroll.innerHTML = tabs
    .map((tab) => {
      const selected = tab.id === activeId;
      return (
        `<div class="search-tab${selected ? " is-active" : ""}" role="presentation">` +
        `<button type="button" class="tab" role="tab" data-activate-tab="${esc(tab.id)}" aria-selected="${selected}" aria-controls="results-block" tabindex="${selected ? 0 : -1}" title="${esc(tabTitle(tab))}" aria-label="${esc(tabAria(tab))}">` +
        `<span class="search-tab-query">${esc(tab.query)}</span>${tabIndicator(tab)}</button>` +
        `<button type="button" class="search-tab-close hit" data-close-tab="${esc(tab.id)}" tabindex="-1" aria-label="Cerrar la búsqueda «${esc(tab.query)}»" title="Cerrar la búsqueda «${esc(tab.query)}»">${icon("i-x", "i-sm")}</button>` +
        `</div>`
      );
    })
    .join("");
  newButton.setAttribute("aria-selected", String(activeId === null));
  newButton.setAttribute("tabindex", activeId === null ? "0" : "-1");
  newButton.setAttribute("title", "Nueva búsqueda");
  newButton.setAttribute("aria-label", "Nueva búsqueda");
  const closeAll = root.querySelector("#search-close-all");
  if (closeAll) closeAll.hidden = tabs.length === 0;
  const allButton = root.querySelector("#search-tabs-all");
  if (allButton) {
    allButton.setAttribute("aria-label", `Todas las búsquedas (${tabs.length})`);
    allButton.setAttribute("title", `Todas las búsquedas (${tabs.length})`);
  }
  updateOverflow();
  const target = activeId === null ? newButton : scroll.querySelector(`[data-activate-tab="${CSS.escape(activeId)}"]`);
  target?.scrollIntoView?.({ inline: "nearest", block: "nearest" });
}

function updateOverflow() {
  const scroll = root?.querySelector("#search-tabs-scroll");
  const button = root?.querySelector("#search-tabs-all");
  if (!scroll || !button) return;
  button.hidden = scroll.scrollWidth <= scroll.clientWidth;
}

function buildTabsMenu() {
  const menu = root.querySelector("#search-tabs-menu");
  if (!menu) return;
  menu.innerHTML =
    tabs
      .map((tab) => {
        const checked = tab.id === activeId;
        return (
          `<button type="button" role="menuitemradio" aria-checked="${checked}" data-menu-tab="${esc(tab.id)}">` +
          `${checked ? icon("i-check", "i-sm") : `<span class="menu-gap"></span>`}` +
          `<span class="menu-query">${esc(tab.query)}</span>${tabIndicator(tab)}</button>`
        );
      })
      .join("") +
    `<div class="menu-sep"></div>` +
    `<button type="button" role="menuitem" data-menu-new>${icon("i-plus", "i-sm")}<span>Nueva búsqueda</span></button>`;
}

function fillForm(tab) {
  const query = root.querySelector("#search-q");
  const category = root.querySelector("#search-cat");
  if (query) query.value = tab?.query || "";
  if (category) category.value = tab?.category || "all";
  const all = enabledPlugins().map((p) => p.name);
  selectedEngines = new Set(tab ? (Array.isArray(tab.plugins) ? tab.plugins : all) : all);
  renderEnginesMenu();
  renderEnginesStatus();
  renderSaved();
  syncSearchButton();
}

function syncSearchButton() {
  const button = root?.querySelector("#search-go");
  if (!button) return;
  const query = root.querySelector("#search-q")?.value.trim() || "";
  button.disabled = !query || selectedEngines.size === 0;
  button.title = !query ? "Escribe qué buscar" : selectedEngines.size === 0 ? "Elige al menos un motor" : "";
}

/* ----------------------------- Rutas ----------------------------- */

async function handleRoute(params = {}) {
  const kind = params.kind || "last";
  if (kind === "legacy") {
    if (!params.query) {
      activate(null, { focus: true });
      return;
    }
    await startSearch(params.query, params.category || "all");
    return;
  }
  if (kind === "new") {
    activate(null, { focus: true });
    return;
  }
  if (kind === "tab") {
    if (!tabs.some((tab) => tab.id === params.id)) {
      toast({ level: "info", title: "Esa búsqueda ya no está" });
      writeHash("#/buscar");
      activate(tabs[tabs.length - 1]?.id || null, { write: false });
      return;
    }
    activate(params.id);
    return;
  }
  const target = tabs.find((tab) => tab.id === lastActiveId) || tabs[tabs.length - 1];
  activate(target?.id || null);
}

function syncResultControls(tab) {
  const filter = root?.querySelector("#filter-input");
  const seeds = root?.querySelector("#seeds-only");
  if (filter) filter.value = tab?.filterText || "";
  if (seeds) seeds.checked = Boolean(tab?.seedsOnly);
}

function activate(id, { focus = false, write = true } = {}) {
  clearPoll();
  activeId = id;
  const tab = id ? storeOf(id) : null;
  if (tab) {
    lastActiveId = id;
    tab.signature = null;
    if (write) writeHash(`#/buscar/${id}`);
    fillForm(tab);
    if (!tab.loaded && !tab.loading) loadDetail(id);
  } else {
    if (write) writeHash("#/buscar/nueva");
    fillForm(null);
  }
  syncResultControls(tab);
  renderTabs();
  renderResults();
  if (focus) {
    setTimeout(() => root?.querySelector("#search-q")?.focus(), 0);
  }
  scheduleActivePoll();
}

function applyDetail(tab, data) {
  const wasRunning = tab.status === "running";
  tab.query = data.query || tab.query;
  tab.category = data.category || "all";
  tab.plugins = data.plugins ?? null;
  tab.at = data.at || tab.at;
  tab.status = data.status || "done";
  tab.engines = data.engines || {};
  tab.results = mergeResults(data.results || []);
  tab.count = tab.results.length;
  tab.loaded = true;
  const item = tabs.find((t) => t.id === tab.id);
  if (item) {
    item.query = tab.query;
    item.category = tab.category;
    item.plugins = tab.plugins;
    item.at = tab.at;
    item.status = tab.status;
    item.count = tab.count;
  }
  if (wasRunning && tab.status === "done") {
    const done = Object.values(tab.engines).filter((s) => s === "done").length;
    const live = root?.querySelector("#search-live");
    if (live) live.textContent = `Búsqueda terminada: ${tab.results.length} resultados de ${done} motores`;
  } else if (wasRunning && tab.status === "cancelled") {
    const live = root?.querySelector("#search-live");
    if (live) live.textContent = `Búsqueda detenida: ${tab.results.length} resultados`;
  }
}

async function loadDetail(id) {
  const tab = storeOf(id);
  if (tab.loading) return;
  tab.loading = true;
  if (activeId === id) renderResults();
  try {
    const data = await api.request("GET", `/api/search/tabs/${encodeURIComponent(id)}`);
    if (!active) return;
    applyDetail(tab, data);
  } catch (error) {
    if (!active) return;
    if (error.status === 404) {
      forgetTab(id);
      toast({ level: "info", title: "Esa búsqueda ya no está" });
      writeHash("#/buscar");
      activate(tabs[tabs.length - 1]?.id || null, { write: false });
      return;
    }
    toast({ level: "error", title: "No se pudo leer la búsqueda", message: error.message });
  } finally {
    tab.loading = false;
    if (active) {
      if (activeId === id) {
        renderTabs();
        renderResults();
      }
      scheduleActivePoll();
      scheduleListPoll();
    }
  }
}

function forgetTab(id) {
  tabs = tabs.filter((tab) => tab.id !== id);
  cache.delete(id);
  if (lastActiveId === id) lastActiveId = null;
}

/* ---------------------------- Sondeo ---------------------------- */

function scheduleActivePoll() {
  clearPoll();
  const tab = activeStore();
  if (!active || !tab || tab.status !== "running") return;
  pollTimer = setTimeout(pollActive, POLL_MS);
}

async function pollActive() {
  const id = activeId;
  if (!active || !id) return;
  try {
    const data = await api.request("GET", `/api/search/tabs/${encodeURIComponent(id)}`);
    if (!active || activeId !== id) return;
    pollErrorShown = false;
    applyDetail(storeOf(id), data);
    renderTabs();
    renderResults();
  } catch (error) {
    if (!active) return;
    if (error.status === 404) {
      forgetTab(id);
      toast({ level: "info", title: "Esa búsqueda ya no está" });
      writeHash("#/buscar");
      activate(tabs[tabs.length - 1]?.id || null, { write: false });
      return;
    }
    if (!pollErrorShown) {
      toast({ level: "error", title: "No se pudo leer la búsqueda", message: error.message });
      pollErrorShown = true;
    }
  }
  scheduleActivePoll();
  scheduleListPoll();
}

function scheduleListPoll() {
  if (listPollTimer) return;
  if (!active || document.hidden || !tabs.some((tab) => tab.status === "running")) return;
  listPollTimer = setTimeout(pollList, LIST_POLL_MS);
}

async function pollList() {
  listPollTimer = null;
  if (!active || document.hidden) return;
  try {
    const data = await api.request("GET", "/api/search/tabs");
    if (!active) return;
    mergeList(data?.items || []);
  } catch (error) {
    console.warn("No se pudo refrescar la lista de búsquedas.", error);
  }
  scheduleListPoll();
}

function mergeList(items) {
  const byId = new Map(items.map((item) => [item.id, item]));
  for (const item of items) {
    const tab = cache.get(item.id);
    if (tab) {
      if (tab.loaded && (tab.status !== item.status || tab.count !== item.count)) {
        tab.loaded = false;
        tab.signature = null;
      }
      tab.status = item.status;
      tab.count = item.count;
      tab.query = item.query;
      tab.category = item.category;
      tab.plugins = item.plugins ?? null;
      tab.at = item.at;
    } else {
      cache.set(item.id, {
        ...storeOf(item.id),
        query: item.query,
        category: item.category,
        plugins: item.plugins ?? null,
        at: item.at,
        status: item.status,
        count: item.count,
      });
    }
  }
  tabs = items.map((item) => ({
    id: item.id,
    query: item.query,
    category: item.category,
    plugins: item.plugins ?? null,
    at: item.at,
    status: item.status,
    count: item.count,
  }));
  if (activeId && !byId.has(activeId)) {
    forgetTab(activeId);
    toast({ level: "info", title: "Esa búsqueda ya no está" });
    writeHash("#/buscar");
    activate(tabs[tabs.length - 1]?.id || null, { write: false });
    return;
  }
  renderTabs();
  const activeTab = activeId ? cache.get(activeId) : null;
  if (activeTab && !activeTab.loaded && !activeTab.loading) loadDetail(activeId);
}

/* --------------------------- Acciones --------------------------- */

async function startSearch(query, category, { form = true } = {}) {
  const q = String(query || "").trim();
  if (!q) {
    activate(null, { focus: true });
    return;
  }
  const errorEl = root.querySelector("#search-error");
  if (errorEl) {
    errorEl.hidden = true;
    errorEl.textContent = "";
  }
  if (form) {
    const input = root.querySelector("#search-q");
    if (input) input.value = q;
    if (category) root.querySelector("#search-cat").value = category;
  }
  const chosenCategory = root.querySelector("#search-cat")?.value || category || "all";
  const enabled = enabledPlugins();
  if (!selectedEngines.size) {
    if (errorEl) {
      errorEl.textContent = "Elige al menos un motor.";
      errorEl.hidden = false;
    }
    return;
  }
  const pluginsPayload = selectedEngines.size === enabled.length ? null : [...selectedEngines];
  const button = root.querySelector("#search-go");
  if (button) button.disabled = true;
  const requestActive = activeId;
  try {
    const data = await api.request("POST", "/api/search", {
      query: q,
      category: chosenCategory,
      plugins: pluginsPayload,
    });
    if (!active) return;
    const id = data.tab || data.job;
    const tab = storeOf(id);
    Object.assign(tab, {
      query: q,
      category: chosenCategory,
      plugins: pluginsPayload,
      at: Math.floor(Date.now() / 1000),
      status: "running",
      engines: {},
      results: [],
      count: 0,
      loaded: false,
      loading: false,
    });
    if (!tabs.some((item) => item.id === id)) {
      tabs.push({ id, query: q, category: chosenCategory, plugins: pluginsPayload, at: tab.at, status: "running", count: 0 });
    }
    const live = root.querySelector("#search-live");
    if (live) live.textContent = `Buscando «${q}»`;
    const activateNew = activeId === requestActive;
    if (activateNew) {
      activeId = id;
      lastActiveId = id;
      writeHash(`#/buscar/${id}`);
    }
    renderTabs();
    if (activateNew) {
      syncResultControls(tab);
      renderResults();
      scheduleActivePoll();
      loadDetail(id);
    }
    scheduleListPoll();
  } catch (error) {
    if (!active) return;
    if (errorEl) {
      errorEl.textContent = error.message;
      errorEl.hidden = false;
    }
  } finally {
    syncSearchButton();
  }
}

async function stopSearch() {
  const tab = activeStore();
  if (!tab) return;
  try {
    await api.request("DELETE", `/api/search/jobs/${encodeURIComponent(tab.id)}`);
    if (!active) return;
  } catch (error) {
    if (!active) return;
    if (error.status !== 404) toast({ level: "error", title: "No se pudo detener", message: error.message });
    return;
  }
  tab.status = "cancelled";
  const item = tabs.find((t) => t.id === tab.id);
  if (item) item.status = "cancelled";
  clearPoll();
  const live = root.querySelector("#search-live");
  if (live) live.textContent = `Búsqueda detenida: ${tab.results.length} resultados`;
  renderTabs();
  renderResults();
}

async function closeTab(id) {
  const index = tabs.findIndex((tab) => tab.id === id);
  if (index === -1) return;
  const removedItem = tabs[index];
  const removedStore = cache.get(id);
  const wasActive = activeId === id;
  tabs = tabs.filter((tab) => tab.id !== id);
  cache.delete(id);
  if (lastActiveId === id) lastActiveId = null;
  if (wasActive) {
    const next = tabs[index]?.id || tabs[index - 1]?.id || null;
    activate(next);
  } else {
    renderTabs();
  }
  try {
    await api.request("DELETE", `/api/search/tabs/${encodeURIComponent(id)}`);
    if (!active) return;
  } catch (error) {
    if (!active) return;
    if (error.status === 404) return;
    tabs.splice(Math.min(index, tabs.length), 0, removedItem);
    if (removedStore) cache.set(id, removedStore);
    if (wasActive) activate(id);
    else renderTabs();
    toast({ level: "error", title: "No se pudo cerrar", message: error.message });
  }
  scheduleListPoll();
}

function confirmDialog(title, text, acceptLabel) {
  return new Promise((resolve) => {
    const dialog = document.getElementById("confirm");
    const form = document.getElementById("confirm-form");
    const titleEl = document.getElementById("confirm-title");
    const textEl = document.getElementById("confirm-text");
    const queueNote = document.getElementById("confirm-queue");
    const files = document.getElementById("confirm-files");
    const filesLabel = files.closest("label");
    const accept = document.getElementById("confirm-accept");
    const cancel = document.getElementById("confirm-cancel");
    const previousFilesHidden = filesLabel.hidden;
    const previousQueueHidden = queueNote.hidden;
    let settled = false;

    titleEl.textContent = title;
    textEl.textContent = text;
    queueNote.hidden = true;
    filesLabel.hidden = true;
    accept.textContent = acceptLabel;

    function cleanup() {
      form.removeEventListener("submit", onSubmit);
      cancel.removeEventListener("click", onCancel);
      dialog.removeEventListener("close", onClose);
      filesLabel.hidden = previousFilesHidden;
      queueNote.hidden = previousQueueHidden;
    }
    function finish(value) {
      if (settled) return;
      settled = true;
      cleanup();
      if (dialog.open) dialog.close();
      resolve(value);
    }
    function onCancel() {
      finish(false);
    }
    function onSubmit(event) {
      event.preventDefault();
      finish(true);
    }
    function onClose() {
      finish(false);
    }

    form.addEventListener("submit", onSubmit);
    cancel.addEventListener("click", onCancel);
    dialog.addEventListener("close", onClose);
    dialog.showModal();
    cancel.focus();
  });
}

async function closeAllTabs() {
  if (!tabs.length) return;
  const ok = await confirmDialog(
    "¿Cerrar todas las búsquedas?",
    `Se cierran las ${tabs.length} pestañas con sus resultados. Las búsquedas guardadas con la estrella se conservan.`,
    "Cerrar todas",
  );
  if (!ok) return;
  if (!active) return;
  try {
    await api.request("DELETE", "/api/search/tabs");
    if (!active) return;
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudieron cerrar", message: error.message });
    return;
  }
  tabs = [];
  cache.clear();
  activeId = null;
  lastActiveId = null;
  clearPoll();
  writeHash("#/buscar/nueva");
  fillForm(null);
  syncResultControls(null);
  renderTabs();
  renderResults();
  toast({ level: "success", title: "Búsquedas cerradas" });
}

function isSaved(query) {
  return savedItems.some((s) => s.query === query);
}

async function toggleSaved() {
  const query = root.querySelector("#search-q")?.value.trim();
  if (!query) return;
  const category = root.querySelector("#search-cat")?.value || "all";
  try {
    const data = isSaved(query)
      ? await api.request("DELETE", "/api/search/saved", { query, category })
      : await api.request("POST", "/api/search/saved", { query, category });
    if (!active) return;
    if (Array.isArray(data)) savedItems = data;
    else if (data?.items) savedItems = data.items;
    else {
      const fresh = await api.request("GET", "/api/search/saved");
      if (!active) return;
      savedItems = fresh?.items || [];
    }
    const star = root.querySelector("#search-save");
    star?.setAttribute("aria-pressed", String(isSaved(query)));
    renderSaved();
  } catch (error) {
    toast({ level: "error", title: "No se pudo guardar", message: error.message });
  }
}

/* ---------------------------- Eventos ---------------------------- */

function activateFromId(id) {
  if (id === activeId) {
    renderTabs();
    return;
  }
  activate(id);
}

function handleTabKey(event) {
  const current = event.target.closest?.("[data-activate-tab], #search-tab-new");
  if (!current) return;
  const order = [...tabs.map((tab) => tab.id), null];
  const index = current.id === "search-tab-new" ? order.length - 1 : order.indexOf(current.dataset.activateTab);
  let nextIndex = null;
  if (event.key === "ArrowRight") nextIndex = (index + 1) % order.length;
  else if (event.key === "ArrowLeft") nextIndex = (index - 1 + order.length) % order.length;
  else if (event.key === "Home") nextIndex = 0;
  else if (event.key === "End") nextIndex = order.length - 1;
  else if (event.key === "Delete" && current.dataset.activateTab) {
    event.preventDefault();
    closeTab(current.dataset.activateTab);
    return;
  }
  if (nextIndex === null) return;
  event.preventDefault();
  const id = order[nextIndex];
  activate(id);
  const target = id === null ? root.querySelector("#search-tab-new") : root.querySelector(`[data-activate-tab="${CSS.escape(id)}"]`);
  target?.focus();
  target?.scrollIntoView?.({ inline: "nearest", block: "nearest" });
}

function bindSearch() {
  const form = root.querySelector("#search-page-form");
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    startSearch(root.querySelector("#search-q").value, root.querySelector("#search-cat").value);
  });
  root.querySelector("#search-q").addEventListener("input", () => {
    syncSearchButton();
    renderSaved();
  });
  root.querySelector("#filter-input").addEventListener("input", (event) => {
    const tab = activeStore();
    if (!tab) return;
    tab.filterText = event.target.value;
    renderResults();
  });
  root.querySelector("#seeds-only").addEventListener("change", (event) => {
    const tab = activeStore();
    if (!tab) return;
    tab.seedsOnly = event.target.checked;
    renderResults();
  });
  root.querySelector("#search-cat").addEventListener("change", () => {
    renderEnginesMenu();
    syncSearchButton();
    renderResults();
  });
  root.querySelector("#search-save").addEventListener("click", toggleSaved);
  root.querySelector("#engines-btn").addEventListener("click", (event) => {
    event.stopPropagation();
    const menu = root.querySelector("#engines-menu");
    const willOpen = menu.hidden;
    menu.hidden = !willOpen;
    if (willOpen) renderEnginesMenu();
    renderEnginesStatus();
  });
  root.querySelector("#engines-menu").addEventListener("change", (event) => {
    const input = event.target.closest("[data-engine]");
    if (!input) return;
    if (input.checked) selectedEngines.add(input.dataset.engine);
    else selectedEngines.delete(input.dataset.engine);
    renderEnginesStatus();
    syncSearchButton();
  });
  root.querySelector("#search-tab-new").addEventListener("click", () => activate(null, { focus: true }));
  root.querySelector("#search-tabs-all").addEventListener("click", (event) => {
    event.stopPropagation();
    const menu = root.querySelector("#search-tabs-menu");
    const willOpen = menu.hidden;
    menu.hidden = !willOpen;
    if (willOpen) buildTabsMenu();
  });
  root.querySelector("#search-tabs-menu").addEventListener("click", (event) => {
    const pick = event.target.closest("[data-menu-tab]");
    if (pick) {
      root.querySelector("#search-tabs-menu").hidden = true;
      activate(pick.dataset.menuTab);
      return;
    }
    if (event.target.closest("[data-menu-new]")) {
      root.querySelector("#search-tabs-menu").hidden = true;
      activate(null, { focus: true });
    }
  });
  root.querySelector(".search-tabs").addEventListener("keydown", handleTabKey);
  root.querySelector("#search-close-all").addEventListener("click", closeAllTabs);

  root.addEventListener("click", (event) => {
    const close = event.target.closest("[data-close-tab]");
    if (close) {
      event.stopPropagation();
      closeTab(close.dataset.closeTab);
      return;
    }
    const activateTab = event.target.closest("[data-activate-tab]");
    if (activateTab) {
      activateFromId(activateTab.dataset.activateTab);
      return;
    }
    const enginesAction = event.target.closest("[data-engines-all], [data-engines-none]");
    if (enginesAction) {
      const category = root.querySelector("#search-cat")?.value || "all";
      for (const p of enabledPlugins()) {
        if (!pluginAllows(p, category)) continue;
        if (enginesAction.hasAttribute("data-engines-all")) selectedEngines.add(p.name);
        else selectedEngines.delete(p.name);
      }
      renderEnginesMenu();
      renderEnginesStatus();
      syncSearchButton();
      return;
    }
    if (event.target.closest("#search-stop")) {
      stopSearch();
      return;
    }
    const sort = event.target.closest("[data-sort]");
    if (sort) {
      const tab = activeStore();
      if (!tab) return;
      const key = sort.dataset.sort;
      if (key === tab.sortKey) tab.sortDir = tab.sortDir === "asc" ? "desc" : "asc";
      else {
        tab.sortKey = key;
        tab.sortDir = key === "seeds" || key === "leech" || key === "pub_date" ? "desc" : "asc";
      }
      renderResults();
      return;
    }
    const run = event.target.closest("[data-run]");
    if (run) {
      startSearch(run.dataset.run, run.dataset.cat);
      return;
    }
    const add = event.target.closest("[data-add]");
    if (add) {
      const tab = activeStore();
      if (!tab) return;
      tab.selection.clear();
      tab.selection.add(add.dataset.add);
      addSelected();
      return;
    }
  });

  root.addEventListener("change", (event) => {
    const tab = activeStore();
    const check = event.target.closest("[data-check]");
    if (check && tab) {
      if (check.checked) tab.selection.add(check.dataset.check);
      else tab.selection.delete(check.dataset.check);
      updateSelbar();
      renderResults();
      return;
    }
    if (event.target.id === "search-master" && tab) {
      const list = currentResults(tab);
      if (event.target.checked) for (const r of list) tab.selection.add(resultKey(r));
      else tab.selection.clear();
      renderResults();
    }
  });

  docClick = (event) => {
    if (!event.target.closest(".menu-wrap")) {
      const menu = root?.querySelector("#engines-menu");
      if (menu && !menu.hidden) {
        menu.hidden = true;
        renderEnginesStatus();
      }
    }
    if (!event.target.closest("#search-tabs-all") && !event.target.closest("#search-tabs-menu")) {
      const menu = root?.querySelector("#search-tabs-menu");
      if (menu && !menu.hidden) menu.hidden = true;
    }
  };
  document.addEventListener("click", docClick);
  visibilityHandler = () => {
    if (document.hidden) return;
    scheduleListPoll();
    scheduleActivePoll();
  };
  document.addEventListener("visibilitychange", visibilityHandler);

  const scroll = root.querySelector("#search-tabs-scroll");
  if (window.ResizeObserver && scroll) {
    observer = new ResizeObserver(updateOverflow);
    observer.observe(scroll);
  }
  scroll?.addEventListener("wheel", (event) => {
    if (event.deltaX !== 0) return;
    if (scroll.scrollWidth <= scroll.clientWidth) return;
    scroll.scrollLeft += event.deltaY;
    event.preventDefault();
  });
}

/* ------------------------------- Ciclo ------------------------------- */

async function loadAll() {
  const [pluginData, savedData, tabsData] = await Promise.all([
    api.request("GET", "/api/search/plugins"),
    api.request("GET", "/api/search/saved"),
    api.request("GET", "/api/search/tabs"),
  ]);
  if (!active) return false;
  plugins = pluginData?.plugins || [];
  savedItems = savedData?.items || [];
  mergeList(tabsData?.items || []);
  return true;
}

function renderLoadError(error) {
  const block = root.querySelector("#saved-block");
  if (!block) return;
  block.hidden = false;
  block.innerHTML =
    `<div class="empty">${icon("i-alert", "empty-icon tone-danger")}<h2>No se pudo cargar</h2>` +
    `<p>${esc(error.message || "El servidor no responde.")}</p>` +
    `<button type="button" class="btn btn-secondary" id="search-retry">${icon("i-refresh", "i-sm")}<span>Reintentar</span></button></div>`;
  block.querySelector("#search-retry").addEventListener("click", async () => {
    try {
      await loadAll();
      await handleRoute(currentRoute);
      renderTabs();
    } catch (retryError) {
      renderLoadError(retryError);
    }
  });
}

let currentRoute = { kind: "last" };

export async function mount(container, params = {}) {
  root = container;
  active = true;
  currentRoute = params;
  for (const tab of cache.values()) tab.signature = null;
  searchShell();
  bindSearch();
  try {
    await loadAll();
  } catch (error) {
    if (active) renderLoadError(error);
    return;
  }
  if (!active) return;
  fillForm(null);
  await handleRoute(params);
  scheduleListPoll();
}

export async function update(params = {}) {
  currentRoute = params;
  await handleRoute(params);
}

export function unmount() {
  active = false;
  clearTimer("active");
  clearTimer("list");
  removeSelbar();
  observer?.disconnect();
  observer = null;
  if (docClick) {
    document.removeEventListener("click", docClick);
    docClick = null;
  }
  if (visibilityHandler) {
    document.removeEventListener("visibilitychange", visibilityHandler);
    visibilityHandler = null;
  }
  root = null;
}
