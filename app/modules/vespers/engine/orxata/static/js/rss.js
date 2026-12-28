// Pantalla RSS: feeds y reglas de autodescarga (docs/UI.md §14).

import * as api from "./api.js";
import { toast } from "./toast.js";
import { esc, icon } from "./format.js";
import { filterItems, filterFacets, sortItems, moveId, parseMinRating, rowHtml, groupItems, groupRowHtml, feedStatusText, intervalOptions, visibleVersions, moviesCounter, MAX_GENRE_CHIPS, QUICK_DONE_MS, QUICK_ERROR_MS, downloadName, quickButtonParts, quickOutcome, languageLabel, isHiddenLanguage, hiddenCountText, synopsisLines, defaultRssView, parseStoredRssView, serializeRssView } from "./rsscard.js";
import * as yts from "./ytscat.js";
import { rssSectionOf } from "./routes.js";
import { initFilmPop } from "./filmpop.js";

const SORT_OPTIONS = [
  ["added:desc", "Añadido (reciente)"],
  ["added:asc", "Añadido (antiguo)"],
  ["title:asc", "Título (A-Z)"],
  ["title:desc", "Título (Z-A)"],
  ["size:desc", "Tamaño (mayor)"],
  ["size:asc", "Tamaño (menor)"],
  ["seeders:desc", "Semillas (más)"],
  ["seeders:asc", "Semillas (menos)"],
  ["rating:desc", "Nota (mayor)"],
  ["rating:asc", "Nota (menor)"],
];

let root = null;
let active = false;
let section = "feed"; // "feed" | "new" | "rules" | "yts"
let activeFeedId = null;
let pendingFeedId = null;
let feeds = [];
let rules = [];
let subs = [];
let places = { favorites: [], recent: [] };
const itemsCache = new Map();
const loading = new Set();
const expanded = new Set();
// Estado de los botones de descarga rápida (docs/UI.md §14.3.1): clave
// "<feedId>:<guid>"; sobrevive a los repintados de las filas.
const quickStates = new Map();
const views = new Map();
// Total del histórico cargado de cada feed y marcas de leído pendientes de enviar.
const historyTotals = new Map();
const historyLoading = new Set();
const pendingRead = new Map();
let readFlushTimer = null;
const VIEW_STORAGE_PREFIX = "orxata.rss.view.";
// Idiomas ocultos en todos los feeds (docs/UI.md §14.2); viajan en los ajustes.
// `hiddenLanguagesReady` evita guardar una lista a medias si falló la lectura.
let hiddenLanguages = [];
let hiddenLanguagesReady = false;
let hiddenSaveQueue = Promise.resolve();
let feedDialog = null;
let lastTabKey = "";
// Id del feed que se está arrastrando entre pestañas (docs/UI.md §14.1).
let dragFeedId = null;

// Catálogo YTS (docs/UI.md §14.8). El estado vive aquí: la pestaña se recupera
// con sus últimos filtros y página al volver en la misma visita.
const catalog = {
  filters: yts.readFilters({}),
  items: [],
  movieCount: 0,
  page: 1,
  maxPage: 0,
  loading: false,
  error: null,
  controller: null,
  moreOpen: false,
};
let ytsQuick = false;
let ytsSearchTimer = null;
let ytsSearchPushed = false;
// A dónde va el foco tras cargar: "#yts-prev"/"#yts-next" o "summary" (14.8.4).
let ytsFocusAfterLoad = null;

let editor = null;
let editorDialog = null;
let editorPreview = [];
let explorer = { open: false, path: null, data: null };
let filmPopOff = null;

function emptyState(iconName, title, text, action = "") {
  return `<div class="empty">${icon(iconName, "empty-icon")}<h2>${esc(title)}</h2>${text ? `<p>${esc(text)}</p>` : ""}${action}</div>`;
}

function readStoredView(feedId) {
  try {
    return parseStoredRssView(localStorage.getItem(`${VIEW_STORAGE_PREFIX}${feedId}`));
  } catch {
    return defaultRssView();
  }
}

function saveView(feedId) {
  const view = views.get(feedId);
  if (!view) return;
  try {
    localStorage.setItem(`${VIEW_STORAGE_PREFIX}${feedId}`, serializeRssView(view));
  } catch {
    // Sin almacenamiento (navegación privada) los filtros valen para la visita.
  }
}

function saveAllViews() {
  for (const feedId of views.keys()) saveView(feedId);
}

function forgetView(feedId) {
  views.delete(feedId);
  historyTotals.delete(feedId);
  try {
    localStorage.removeItem(`${VIEW_STORAGE_PREFIX}${feedId}`);
  } catch {
    // Sin almacenamiento no hay nada que borrar.
  }
}

function viewFor(feedId) {
  if (!views.has(feedId)) views.set(feedId, readStoredView(feedId));
  return views.get(feedId);
}

function hasFilters(view) {
  return (
    Boolean(view.query) ||
    view.categories.length > 0 ||
    view.genres.length > 0 ||
    view.resolutions.length > 0 ||
    view.languages.length > 0 ||
    Number.isFinite(view.minRating)
  );
}

function keyOf(feedId, guid) {
  return `${feedId}:${guid}`;
}

function activeFeed() {
  return feeds.find((f) => f.id === activeFeedId) || null;
}

function ruleName(id) {
  const rule = id ? rules.find((r) => r.id === id) : null;
  return rule ? rule.name : "";
}

function feedLabel(id) {
  const feed = feeds.find((f) => f.id === id);
  return feed ? feed.name || feed.host : "Todos los feeds";
}

// Datos de respaldo de la ficha: la FeedMeta de la fila con ese código, más el
// título original para poder trocearlo si falta `imdb_title` (docs/UI.md §14.7.2).
function filmFallback(imdb) {
  for (const items of itemsCache.values()) {
    for (const item of items) {
      if (item?.meta && item.meta.imdb === imdb) return { ...item.meta, title: item.title };
    }
  }
  return null;
}

/* ------------------------------- Carga ------------------------------- */

async function loadFeeds() {
  try {
    const data = await api.request("GET", "/api/rss/feeds");
    if (!active) return;
    feeds = data?.feeds || [];
  } catch (error) {
    feeds = [];
    toast({ level: "error", title: "No se pudieron leer los feeds", message: error.message });
  }
}

async function loadRules() {
  try {
    const data = await api.request("GET", "/api/rss/rules");
    if (!active) return;
    rules = data?.rules || [];
  } catch (error) {
    rules = [];
    toast({ level: "error", title: "No se pudieron leer las reglas", message: error.message });
  }
}

async function loadSubs() {
  try {
    const data = await api.request("GET", "/api/share-subs");
    if (!active) return;
    subs = data?.subs || [];
  } catch (error) {
    subs = [];
    toast({ level: "error", title: "No se pudieron leer las subcarpetas", message: error.message });
  }
}

async function loadHiddenLanguages() {
  try {
    const data = await api.request("GET", "/api/settings");
    if (!active) return;
    hiddenLanguages = Array.isArray(data?.rss_hidden_languages) ? data.rss_hidden_languages : [];
    hiddenLanguagesReady = true;
  } catch (error) {
    hiddenLanguages = [];
    hiddenLanguagesReady = false;
    toast({ level: "error", title: "No se pudieron leer los idiomas ocultos", message: error.message });
  }
}

function pageSizeFor(feed) {
  const value = Number(feed?.max_items);
  return Number.isInteger(value) ? Math.min(500, Math.max(10, value)) : 100;
}

function historyTotalFor(feed) {
  const loaded = historyTotals.get(feed.id);
  if (Number.isFinite(loaded)) return loaded;
  return Number.isFinite(feed.history_count) ? feed.history_count : itemsCache.get(feed.id)?.length || 0;
}

function unreadCountFor(feed) {
  if (Number.isFinite(feed.unread_count)) return feed.unread_count;
  return (itemsCache.get(feed.id) || []).filter((item) => item.read === false).length;
}

// Vista previa de reglas: la lista actual del feed, sin tocar el histórico ya cargado.
async function getItems(feedId) {
  if (itemsCache.has(feedId)) return itemsCache.get(feedId);
  const data = await api.request("GET", `/api/rss/feeds/${feedId}/items`);
  return data?.items || [];
}

function mergeHistory(existing, page) {
  const seen = new Set((existing || []).map((item) => item?.guid));
  const merged = (existing || []).slice();
  for (const item of page) {
    if (!seen.has(item?.guid)) {
      seen.add(item?.guid);
      merged.push(item);
    }
  }
  return merged;
}

async function loadItems(feedId, { append = false } = {}) {
  const feed = feeds.find((f) => f.id === feedId);
  const offset = append ? itemsCache.get(feedId)?.length || 0 : 0;
  if (append && !offset) return;
  if (append) historyLoading.add(feedId);
  else loading.add(feedId);
  if (!append) render();
  try {
    const data = await api.request(
      "GET",
      `/api/rss/feeds/${feedId}/history?offset=${offset}&limit=${pageSizeFor(feed)}`,
    );
    if (!active) return;
    const page = Array.isArray(data?.items) ? data.items : [];
    const merged = append ? mergeHistory(itemsCache.get(feedId), page) : page;
    itemsCache.set(feedId, merged);
    historyTotals.set(feedId, Number.isFinite(data?.total) ? data.total : merged.length);
    const target = feeds.find((f) => f.id === feedId);
    if (target) {
      if (Number.isFinite(data?.unread_count)) target.unread_count = data.unread_count;
      if (Number.isFinite(data?.total)) target.history_count = data.total;
    }
  } catch (error) {
    if (!append) itemsCache.set(feedId, []);
    if (active) {
      toast({ level: "error", title: append ? "No se pudieron cargar las anteriores" : "No se pudieron leer las novedades", message: error.message });
    }
  }
  historyLoading.delete(feedId);
  loading.delete(feedId);
  if (!active) return;
  if (append && section === "feed" && activeFeedId === feedId) {
    renderRows();
    updateFilterMeta();
    updateUnreadUi(feedId);
  } else {
    render();
  }
}

async function loadOlder(button) {
  const feed = activeFeed();
  if (!feed || historyLoading.has(feed.id)) return;
  if (button) {
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
  }
  await loadItems(feed.id, { append: true });
}

/* ------------------------------- Pestañas ------------------------------- */

function feedTab(feed) {
  const selected = section === "feed" && activeFeedId === feed.id;
  const total = historyTotals.get(feed.id);
  const count = Number.isFinite(total) ? total : Number.isFinite(feed.history_count) ? feed.history_count : Number.isFinite(feed.item_count) ? feed.item_count : itemsCache.get(feed.id)?.length;
  const counter = Number.isFinite(count) ? `<span class="counter">${count}</span>` : "";
  const error = feed.last_error ? icon("i-alert", "i-sm tone-danger") : "";
  const label = `<span class="tab-label${feed.enabled ? "" : " tone-text-2"}">${esc(feed.name || feed.host)}</span>`;
  return (
    `<button type="button" class="tab" role="tab" id="rss-tab-${feed.id}" data-rss-tab="feed" data-feed-id="${feed.id}" ` +
    `draggable="true" aria-selected="${selected}" aria-controls="rss-body">${error}${label}${counter}</button>`
  );
}

function tabsHtml() {
  const feedTabs = feeds.map(feedTab).join("");
  const newTab =
    `<button type="button" class="tab" role="tab" id="rss-tab-new" data-rss-tab="new" ` +
    `aria-selected="${section === "new"}" aria-controls="rss-body" aria-label="Añadir feed">` +
    `${icon("i-plus", "i-sm")}<span class="tab-label">Añadir feed</span></button>`;
  const rulesTab =
    `<button type="button" class="tab" role="tab" id="rss-tab-rules" data-rss-tab="rules" ` +
    `aria-selected="${section === "rules"}" aria-controls="rss-body">` +
    `<span class="tab-label">Reglas</span>${rules.length ? `<span class="counter">${rules.length}</span>` : ""}</button>`;
  const ytsTab =
    `<button type="button" class="tab" role="tab" id="rss-tab-yts" data-rss-tab="yts" ` +
    `aria-selected="${section === "yts"}" aria-controls="rss-body">` +
    `${icon("i-film", "i-sm")}<span class="tab-label"><span class="sr-only">Catálogo </span>YTS</span></button>`;
  return `<div class="tabs rss-tabs" role="tablist" aria-label="RSS"><div class="tabs-row">${feedTabs}${newTab}<span class="rss-tab-sep" aria-hidden="true"></span>${ytsTab}${rulesTab}</div></div>`;
}

function renderTabs() {
  const box = root.querySelector("#rss-tabs");
  if (!box) return;
  box.innerHTML = tabsHtml();
  const current = section === "feed" ? `feed:${activeFeedId}` : section;
  if (current !== lastTabKey) {
    lastTabKey = current;
    box.querySelector('.tab[aria-selected="true"]')?.scrollIntoView({ inline: "nearest", block: "nearest" });
  }
}

/* --------------- Orden de las pestañas de feeds (docs/UI.md §14.1) --------------- */

function clearDropMarks() {
  for (const tab of root.querySelectorAll(".rss-tabs .drop-before, .rss-tabs .drop-after")) {
    tab.classList.remove("drop-before", "drop-after");
  }
}

function finishDrag() {
  dragFeedId = null;
  root.querySelector(".rss-tabs .tab.is-dragging")?.classList.remove("is-dragging");
  clearDropMarks();
}

// Reordena en memoria y repinta las pestañas al momento; el guardado va aparte.
function applyFeedOrder(ids) {
  const byId = new Map(feeds.map((feed) => [feed.id, feed]));
  feeds = ids.map((id) => byId.get(id)).filter(Boolean);
  renderTabs();
  saveFeedOrder(ids);
}

async function saveFeedOrder(ids) {
  try {
    const data = await api.request("POST", "/api/rss/feeds/order", { ids });
    if (!active) return;
    if (Array.isArray(data?.feeds)) {
      const focused = document.activeElement?.closest?.(".rss-tabs .tab[data-feed-id]");
      const focusId = focused ? focused.dataset.feedId : null;
      feeds = data.feeds;
      renderTabs();
      if (focusId) root.querySelector(`#rss-tab-${CSS.escape(focusId)}`)?.focus();
    }
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudo guardar el orden", message: error.message });
    await loadFeeds();
    if (active) renderTabs();
  }
}

function handleDragStart(event) {
  const tab = event.target instanceof Element ? event.target.closest(".rss-tabs .tab[data-feed-id]") : null;
  if (!tab) return;
  dragFeedId = Number(tab.dataset.feedId);
  tab.classList.add("is-dragging");
  event.dataTransfer.effectAllowed = "move";
  event.dataTransfer.setData("text/plain", String(dragFeedId));
}

function dropSide(tab, clientX) {
  const rect = tab.getBoundingClientRect();
  return clientX > rect.left + rect.width / 2;
}

function handleDragOver(event) {
  if (dragFeedId == null) return;
  const tab = event.target instanceof Element ? event.target.closest(".rss-tabs .tab[data-feed-id]") : null;
  if (!tab) {
    clearDropMarks();
    return;
  }
  event.preventDefault();
  event.dataTransfer.dropEffect = "move";
  clearDropMarks();
  tab.classList.add(dropSide(tab, event.clientX) ? "drop-after" : "drop-before");
}

// Al salir de la fila de pestañas, quita la raya de colocación.
function handleDragLeave(event) {
  if (dragFeedId == null) return;
  const next = event.relatedTarget;
  if (next instanceof Element && next.closest(".rss-tabs")) return;
  clearDropMarks();
}

function handleDrop(event) {
  if (dragFeedId == null) return;
  const tab = event.target.closest(".rss-tabs .tab[data-feed-id]");
  if (!tab) {
    finishDrag();
    return;
  }
  event.preventDefault();
  const toId = Number(tab.dataset.feedId);
  if (toId !== dragFeedId) {
    const ids = feeds.map((feed) => feed.id);
    applyFeedOrder(moveId(ids, dragFeedId, toId, dropSide(tab, event.clientX)));
  }
  finishDrag();
}

// Alt+← / Alt+→ mueve la pestaña de feed enfocada una posición; el foco se queda.
function handleTabMoveKey(event) {
  const tab = event.target.closest(".rss-tabs .tab[data-feed-id]");
  if (!tab || !event.altKey || (event.key !== "ArrowLeft" && event.key !== "ArrowRight")) return false;
  event.preventDefault();
  // Sin esto, keys.js.handleTabKeys recibiría el evento y movería el foco.
  event.stopPropagation();
  const id = Number(tab.dataset.feedId);
  const ids = feeds.map((feed) => feed.id);
  const target = ids[ids.indexOf(id) + (event.key === "ArrowRight" ? 1 : -1)];
  if (target == null) return true;
  applyFeedOrder(moveId(ids, id, target, event.key === "ArrowRight"));
  root.querySelector(`#rss-tab-${CSS.escape(String(id))}`)?.focus();
  return true;
}

/* -------------------------------- Feeds -------------------------------- */

function unreadBadgeHtml(unread) {
  return `<span class="rss-unread-badge num${unread ? "" : " is-zero"}" id="rss-unread-badge" role="status">${unread ? `${unread} sin leer` : "Todo leído"}</span>`;
}

function feedBarHtml(feed) {
  const name = feed.name || feed.host;
  const host = feed.host;
  const status = feedStatusText(feed);
  const unread = unreadCountFor(feed);
  return (
    `<div class="rss-feed-bar">` +
    `<div class="rss-feed-head">` +
    `<span class="rss-feed-title">` +
    `<span class="rss-feed-name${feed.enabled ? "" : " tone-text-2"}">${esc(name)}</span>` +
    (host ? `<span class="rss-feed-host mono" title="${esc(host)}">${esc(host)}</span>` : "") +
    (feed.quick_puntual
      ? `<span class="rss-quick-badge" title="Descargar añade el torrent al momento como puntual, sin abrir el diálogo. Se cambia en Ajustes del feed.">${icon("i-bolt", "i-sm")}Descarga rápida</span>`
      : "") +
    unreadBadgeHtml(unread) +
    `</span>` +
    `<span class="rss-feed-meta">${icon("i-clock", "i-sm")}${esc(status)}</span>` +
    `</div>` +
    `<span class="spacer"></span>` +
    `<button type="button" class="btn btn-secondary rss-mark-all" data-mark-all-read aria-label="Marcar todas como leídas" title="Marcar todas como leídas"${unread ? "" : " disabled"}>` +
    `${icon("i-check", "i-sm")}<span>Marcar todas como leídas</span></button>` +
    `<button type="button" class="btn btn-secondary rss-refresh-feed" data-feed-refresh="${feed.id}" aria-label="Actualizar ahora" title="Actualizar ahora">` +
    `${icon("i-refresh", "i-sm")}<span>Actualizar ahora</span></button>` +
    `<button type="button" class="icon-btn rss-feed-settings" data-feed-settings="${feed.id}" aria-label="Ajustes del feed" title="Ajustes del feed">${icon("i-settings")}</button>` +
    `</div>`
  );
}

function chipHtml(group, value, count, view) {
  const list = group === "category" ? view.categories : group === "genre" ? view.genres : view.resolutions;
  const pressed = list.includes(value);
  return (
    `<button type="button" class="chip${pressed ? " chip-on" : ""}" data-filter="${group}" data-value="${esc(value)}" ` +
    `aria-pressed="${pressed}">${esc(value)} <span class="counter">${count}</span></button>`
  );
}

// En feeds agrupados (YTS) la categoría pasa a ser Género y la calidad cuenta
// versiones (docs/UI.md §14.5b); los 8 géneros más frecuentes y un chip "Más…".
function genreChipsHtml(facets, view) {
  const shown = view.moreGenres ? facets : facets.slice(0, MAX_GENRE_CHIPS);
  const chips = shown.map((f) => chipHtml("genre", f.value, f.count, view)).join("");
  const more =
    facets.length > MAX_GENRE_CHIPS && !view.moreGenres ? `<button type="button" class="chip" data-more-genres>Más…</button>` : "";
  return chips + more;
}

// Un idioma oculto no se pinta como chip de filtro; los ocultos viven al final
// de la fila Idioma (docs/UI.md §14.2).
function languageChipHtml(facet, view) {
  const label = languageLabel(facet.value);
  const pressed = view.languages.includes(facet.value);
  const title =
    facet.value === "@india"
      ? ` title="${esc(facet.codes.map((code) => languageLabel(code).toLowerCase()).join(", "))}"`
      : "";
  return (
    `<span class="chip-pair">` +
    `<button type="button" class="chip${pressed ? " chip-on" : ""}" data-filter="language" data-value="${esc(facet.value)}" ` +
    `aria-pressed="${pressed}"${title}>${esc(label)} <span class="counter">${facet.count}</span></button>` +
    `<button type="button" class="chip-hide" data-hide-language="${esc(facet.value)}" ` +
    `aria-label="${esc(`Ocultar siempre ${label.toLowerCase()}`)}" title="Ocultar siempre en todos los feeds">` +
    `${icon("i-eye-off", "i-sm")}</button>` +
    `</span>`
  );
}

function hiddenLanguagesHtml(view) {
  if (!hiddenLanguages.length) return "";
  const toggle =
    `<button type="button" class="chip chip-muted" data-show-hidden aria-expanded="${view.showHidden}">` +
    `${icon("i-eye-off", "i-sm")}Ocultos <span class="counter">${hiddenLanguages.length}</span></button>`;
  if (!view.showHidden) return toggle;
  const chips = hiddenLanguages
    .map((token) => {
      const label = languageLabel(token);
      return (
        `<span class="chip-pair">` +
        `<span class="chip chip-muted chip-hidden">${esc(label)}</span>` +
        `<button type="button" class="chip-hide" data-show-language="${esc(token)}" ` +
        `aria-label="${esc(`Mostrar de nuevo ${label.toLowerCase()}`)}" title="Mostrar en todos los feeds">` +
        `${icon("i-eye", "i-sm")}</button>` +
        `</span>`
      );
    })
    .join("");
  return toggle + chips;
}

function languageChipsHtml(facets, view) {
  const shown = view.moreLanguages ? facets : facets.slice(0, MAX_GENRE_CHIPS);
  const chips = shown.map((facet) => languageChipHtml(facet, view)).join("");
  const more =
    facets.length > MAX_GENRE_CHIPS && !view.moreLanguages
      ? `<button type="button" class="chip" data-more-languages>Más…</button>`
      : "";
  return chips + more + hiddenLanguagesHtml(view);
}

function facetRowHtml(label, chips) {
  return (
    `<div class="rss-facet-row">` +
    `<span class="field-label rss-facet-label">${label}</span>` +
    `<div class="rss-chips">${chips}</div>` +
    `</div>`
  );
}

function countText(feed, view, items) {
  const list = Array.isArray(items) ? items : [];
  const hidden = filterFacets(list, hiddenLanguages).hiddenCount;
  const filtered = filterItems(list, { ...view, hiddenLanguages });
  const total = list.length - hidden;
  const suffix = hidden ? ` · ${hiddenCountText(hidden)}` : "";
  if (feed.kind !== "yts") return `${filtered.length} de ${total}${suffix}`;
  let versions = 0;
  for (const item of filtered) versions += visibleVersions(item, view).length;
  return moviesCounter(filtered.length, total, versions) + suffix;
}

function filterBarHtml(feed, items) {
  const view = viewFor(feed.id);
  const facets = filterFacets(items || [], hiddenLanguages);
  const isYts = feed.kind === "yts";
  const primary = isYts ? (facets.genres.length >= 2 ? genreChipsHtml(facets.genres, view) : "") : facets.categories.length >= 2 ? facets.categories.map((f) => chipHtml("category", f.value, f.count, view)).join("") : "";
  const resolutions = facets.resolutions.length >= 2 ? facets.resolutions.map((f) => chipHtml("resolution", f.value, f.count, view)).join("") : "";
  const languages = facets.languages.length >= 2 || hiddenLanguages.length ? languageChipsHtml(facets.languages, view) : "";
  const rows = [];
  if (primary) rows.push(facetRowHtml(isYts ? "Género" : "Categoría", primary));
  if (resolutions) rows.push(facetRowHtml("Resolución", resolutions));
  if (languages) rows.push(facetRowHtml("Idioma", languages));
  const facetRows = rows.length ? `<div class="rss-facets">${rows.join("")}</div>` : "";
  const sortValue = `${view.sortKey}:${view.sortDir}`;
  const options = SORT_OPTIONS.map(([value, label]) => `<option value="${value}"${value === sortValue ? " selected" : ""}>${label}</option>`).join("");
  const minRatingValue = Number.isFinite(view.minRating) ? String(view.minRating).replace(".", ",") : "";
  return (
    `<div class="rss-filters">` +
    `<label class="rss-filter-search">${icon("i-search", "i-sm")}` +
    `<input type="search" id="rss-search" placeholder="Filtrar por título…" aria-label="Filtrar por título" value="${esc(view.query)}"></label>` +
    `<label class="rss-filter-rating"><span class="field-label">Nota ≥</span>` +
    `<input type="text" inputmode="decimal" id="rss-min-rating" placeholder="0" aria-label="Nota mínima" size="4" value="${esc(minRatingValue)}"></label>` +
    `<label class="rss-sort"><span class="field-label">Ordenar por</span><select id="rss-sort">${options}</select></label>` +
    `<span class="spacer"></span>` +
    `<span class="rss-count num" id="rss-count">${countText(feed, view, items)}</span>` +
    `<button type="button" class="btn btn-ghost" id="rss-clear" data-clear-filters${hasFilters(view) ? "" : " hidden"}>Quitar filtros</button>` +
    facetRows +
    `</div>`
  );
}

function headSort(label, key, view, extra = "") {
  const active = view.sortKey === key;
  const dir = active ? (view.sortDir === "asc" ? "ascending" : "descending") : "none";
  const chevron = active ? icon(view.sortDir === "asc" ? "i-chev-up" : "i-chev-down", "i-sm") : "";
  return (
    `<span class="rss-h${extra ? ` ${extra}` : ""}${active ? " rss-h-active" : ""}" role="columnheader" aria-sort="${dir}">` +
    `<button type="button" class="sort-btn" data-sort="${key}">${label}${chevron}</button></span>`
  );
}

function tableHeadHtml(view) {
  return (
    `<div class="rss-table-head" role="row">` +
    headSort("Título", "title", view) +
    `<span class="rss-h rss-c-quality" role="columnheader">Calidad</span>` +
    headSort("Tamaño", "size", view, "rss-h-num") +
    headSort("Semillas", "seeders", view, "rss-h-num") +
    `<span class="rss-h rss-h-num rss-c-leechers" role="columnheader">Pares</span>` +
    headSort("Añadido", "added", view, "rss-c-published") +
    `<span class="rss-h rss-c-actions" role="columnheader" aria-label="Acciones"></span>` +
    `</div>`
  );
}

function skeletonHtml() {
  const title = `<span class="rss-skel-title"><span class="rss-skel rss-skel-title-a"></span><span class="rss-skel rss-skel-title-b"></span></span>`;
  let rows = "";
  for (let i = 0; i < 6; i += 1) {
    rows += `<div class="rss-skeleton" aria-hidden="true"><span class="rss-skel rss-skel-poster"></span>${title}</div>`;
  }
  return `<div class="rss-table" aria-busy="true">${rows}</div>`;
}

function historyFootHtml(feed, loaded) {
  const total = historyTotalFor(feed);
  if (!total) return "";
  const more = loaded < total;
  return (
    `<div class="rss-history-foot">` +
    `<span class="rss-count num">${loaded} de ${total}</span>` +
    (more
      ? `<button type="button" class="btn btn-secondary rss-load-older" data-load-older${historyLoading.has(feed.id) ? ' aria-busy="true" disabled' : ""}>` +
        `${historyLoading.has(feed.id) ? icon("i-spinner", "i-sm spinner") : icon("i-chev-down", "i-sm")}<span>${historyLoading.has(feed.id) ? "Cargando…" : "Cargar anteriores"}</span></button>`
      : `<span class="rss-history-end">No hay más novedades</span>`) +
    `</div>`
  );
}

function rowsInner() {
  const feed = activeFeed();
  if (!feed) return "";
  const view = viewFor(feed.id);
  const items = itemsCache.get(feed.id);
  if (!items) return skeletonHtml();
  if (!items.length) {
    return `<div class="rss-table">${emptyState("i-rss", "Sin novedades", "Pulsa «Actualizar ahora» para leer el feed.", `<button type="button" class="btn btn-secondary" data-feed-refresh="${feed.id}">Actualizar ahora</button>`)}</div>`;
  }
  const sorted = sortItems(filterItems(items, { ...view, hiddenLanguages }), view.sortKey, view.sortDir);
  const head = tableHeadHtml(view);
  const foot = historyFootHtml(feed, items.length);
  if (!sorted.length) {
    return `<div class="rss-table">${head}${emptyState("i-search", "Nada coincide con el filtro", "", `<button type="button" class="btn btn-secondary" data-clear-filters>Quitar filtros</button>`)}</div>${foot}`;
  }
  // YTS ya agrupa por versiones; el resto se agrupa por serie o película
  //. Un grupo de uno se pinta como fila normal.
  const entries =
    feed.kind === "yts"
      ? sorted.map((item) => ({ key: item.guid, items: [item] }))
      : groupItems(sorted);
  const rows = entries
    .map((entry) => {
      if (entry.items.length >= 2) {
        return groupRowHtml(entry, {
          ruleNameOf: ruleName,
          feedId: feed.id,
          expandedOf: (item) => expanded.has(keyOf(feed.id, item.guid)),
          quick: feed.quick_puntual === true,
          quickStates,
        });
      }
      const item = entry.items[0];
      return rowHtml(item, {
        ruleName: ruleName(item.matched_rule),
        ruleNameOf: ruleName,
        feedId: feed.id,
        versions: visibleVersions(item, view),
        expanded: expanded.has(keyOf(feed.id, item.guid)),
        quick: feed.quick_puntual === true,
        quickStates,
      });
    })
    .join("");
  return `<div class="rss-table">${head}<ul class="rss-rows" role="list">${rows}</ul></div>${foot}`;
}

/* --- Sinopsis a líneas enteras --- */

// Alto de línea real del párrafo; sin medida utilizable, 0 oculta la sinopsis.
function synopsisLineHeight(paragraph) {
  const style = getComputedStyle(paragraph);
  const line = parseFloat(style.lineHeight);
  if (Number.isFinite(line) && line > 0) return line;
  const token = parseFloat(style.getPropertyValue("--lh-md"));
  return Number.isFinite(token) && token > 0 ? token : 0;
}

// Pinta en cada párrafo las líneas enteras que caben en su hueco; con 0 se oculta.
function paintSynopsis(slot) {
  const paragraph = slot.querySelector(".rss-synopsis");
  if (!paragraph) return;
  const lines = synopsisLines(slot.clientHeight, synopsisLineHeight(paragraph));
  paragraph.style.setProperty("--rss-syn-lines", String(lines));
  paragraph.hidden = lines < 1;
}

// Un único ResizeObserver sobre todos los huecos visibles de la pantalla; se
// vuelve a enganchar tras cada repintado y también al cambiar el ancho.
const synopsisObserver =
  typeof ResizeObserver === "function"
    ? new ResizeObserver((entries) => {
        for (const entry of entries) paintSynopsis(entry.target);
      })
    : null;

function observeSynopsis(container) {
  if (!synopsisObserver || !container) return;
  synopsisObserver.disconnect();
  for (const slot of container.querySelectorAll(".rss-synopsis-slot")) {
    synopsisObserver.observe(slot);
    paintSynopsis(slot);
  }
}

// Una entrada se marca leída cuando al menos la mitad está en pantalla; un
// grupo más alto que la ventana se marca al asomar. `read` viaja del servidor.
const unreadObserver =
  typeof IntersectionObserver === "function"
    ? new IntersectionObserver(
        (entries) => {
          for (const entry of entries) {
            if (!entry.isIntersecting) continue;
            const row = entry.target;
            const visible = entry.intersectionRatio >= 0.5 || entry.boundingClientRect.height > window.innerHeight * 0.6;
            if (!visible) continue;
            const guids = (row.dataset.unreadGuids || "").split(" ").filter(Boolean);
            const feedId = Number(row.dataset.feed);
            unreadObserver.unobserve(row);
            if (feedId && guids.length) markRead(feedId, guids);
          }
        },
        { threshold: [0, 0.5] },
      )
    : null;

function observeUnread(container) {
  if (!unreadObserver || !container) return;
  unreadObserver.disconnect();
  for (const row of container.querySelectorAll(".rss-row[data-unread-guids]")) {
    if (row.dataset.unreadGuids) unreadObserver.observe(row);
  }
}

// Quita de las filas los guids recién leídos; si no queda ninguno, apaga la marca.
function applyReadToRows(feedId, guids) {
  if (!root) return;
  const read = new Set(guids);
  for (const row of root.querySelectorAll(`.rss-row[data-feed="${feedId}"][data-unread-guids]`)) {
    const remaining = (row.dataset.unreadGuids || "").split(" ").filter((guid) => guid && !read.has(guid));
    if (remaining.length) {
      row.dataset.unreadGuids = remaining.join(" ");
      continue;
    }
    row.removeAttribute("data-unread-guids");
    row.classList.remove("is-unread");
    for (const mark of row.querySelectorAll(".rss-unread-sr")) mark.remove();
  }
}

function updateUnreadUi(feedId) {
  if (!root || section !== "feed" || activeFeedId !== feedId) return;
  const feed = feeds.find((item) => item.id === feedId);
  if (!feed) return;
  const unread = unreadCountFor(feed);
  const badge = root.querySelector("#rss-unread-badge");
  if (badge) {
    badge.textContent = unread ? `${unread} sin leer` : "Todo leído";
    badge.classList.toggle("is-zero", unread === 0);
  }
  const all = root.querySelector("[data-mark-all-read]");
  if (all) all.disabled = unread === 0;
}

function queueRead(feedId, guids) {
  if (!guids.length) return;
  const set = pendingRead.get(feedId) || new Set();
  for (const guid of guids) set.add(guid);
  pendingRead.set(feedId, set);
  clearTimeout(readFlushTimer);
  readFlushTimer = setTimeout(flushPendingRead, 300);
}

async function flushPendingRead() {
  readFlushTimer = null;
  const batches = [...pendingRead.entries()];
  pendingRead.clear();
  for (const [feedId, set] of batches) {
    const guids = [...set];
    try {
      const data = await api.request("POST", `/api/rss/feeds/${feedId}/read`, { guids });
      const feed = feeds.find((item) => item.id === feedId);
      if (feed && Number.isFinite(data?.unread_count)) {
        feed.unread_count = Number.isFinite(feed.unread_count)
          ? Math.min(feed.unread_count, data.unread_count)
          : data.unread_count;
      }
    } catch (error) {
      if (active) toast({ level: "error", title: "No se pudo marcar como leído", message: error.message });
      await loadFeeds();
    }
  }
  if (!active) return;
  updateUnreadUi(activeFeedId);
}

function markRead(feedId, guids) {
  const unique = [...new Set(guids.filter(Boolean))];
  if (!unique.length) return;
  const items = itemsCache.get(feedId) || [];
  const changed = [];
  for (const guid of unique) {
    const item = items.find((entry) => entry?.guid === guid);
    if (item) {
      if (item.read === false) {
        item.read = true;
        changed.push(guid);
      }
    } else {
      changed.push(guid);
    }
  }
  if (!changed.length) return;
  const feed = feeds.find((item) => item.id === feedId);
  if (feed && Number.isFinite(feed.unread_count)) {
    feed.unread_count = Math.max(0, feed.unread_count - changed.length);
  }
  applyReadToRows(feedId, changed);
  updateUnreadUi(feedId);
  queueRead(feedId, changed);
}

function renderRows() {
  const wrap = root.querySelector("#rss-rows-wrap");
  if (wrap) wrap.innerHTML = rowsInner();
  observeSynopsis(wrap);
  observeUnread(wrap);
}

function updateFilterMeta() {
  const feed = activeFeed();
  if (!feed) return;
  const view = viewFor(feed.id);
  const items = itemsCache.get(feed.id) || [];
  const count = root.querySelector("#rss-count");
  if (count) count.textContent = countText(feed, view, items);
  const clear = root.querySelector("#rss-clear");
  if (clear) clear.hidden = !hasFilters(view);
}

function renderFeed() {
  const feed = activeFeed();
  if (!feed) {
    renderNew();
    return;
  }
  if (!itemsCache.has(feed.id) && !loading.has(feed.id)) loadItems(feed.id);
  const body = root.querySelector("#rss-body");
  body.innerHTML =
    `<div class="rss-feed">` +
    feedBarHtml(feed) +
    (feed.last_error ? `<p class="rss-error">${icon("i-alert", "i-sm")}${esc(feed.last_error)}</p>` : "") +
    filterBarHtml(feed, itemsCache.get(feed.id)) +
    `<div id="rss-rows-wrap">${rowsInner()}</div>` +
    `</div>`;
  observeSynopsis(body);
  observeUnread(body);
}

function feedFormHtml() {
  return (
    `<form id="rss-feed-form" class="rss-form" novalidate>` +
    `<label class="field rss-url-field" for="rss-url"><span class="field-label">URL</span>` +
    `<input id="rss-url" type="url" placeholder="https://…/feed">` +
    `<span id="rss-form-error" class="field-error" hidden></span></label>` +
    `<label class="field rss-name-field" for="rss-name"><span class="field-label">Nombre</span>` +
    `<input id="rss-name" type="text" placeholder="Nombre"></label>` +
    `<div class="field rss-submit"><span class="field-label">&nbsp;</span>` +
    `<button type="submit" class="btn btn-primary">Añadir feed</button></div>` +
    `</form>` +
    `<p class="help">Pega la dirección RSS de tu tracker (suele estar en tu perfil). Al añadirlo no se descarga nada: solo lo nuevo que encaje con una regla.</p>`
  );
}

function renderNew() {
  root.querySelector("#rss-body").innerHTML = `<div class="rss-form-wrap">${feedFormHtml()}</div>`;
}

/* ------------------------- Catálogo YTS (docs/UI.md §14.8) ------------------------- */

// Escribe el hash del catálogo según el cambio (docs/UI.md §14.8.1).
function writeYtsHash(nav) {
  if (nav.history === "replace") history.replaceState(null, "", nav.hash);
  else if (nav.history === "push") history.pushState(null, "", nav.hash);
}

// Aplica unos filtros nuevos: hash, historial y recarga de la página.
function goYts(next, reason) {
  const previous = catalog.filters;
  catalog.filters = next;
  writeYtsHash(yts.navigation(previous, next, reason));
  loadYts();
}

// Toma los filtros de la ruta; si el hash traía valores que no valen, los
// corrige en el propio hash antes de pedir nada (docs/UI.md §14.8.1).
function applyYtsParams(params = {}) {
  const previous = catalog.filters;
  catalog.filters = yts.readFilters(params);
  catalog.error = null;
  if (yts.needsCorrection(params)) writeYtsHash(yts.navigation(previous, catalog.filters, "correction"));
}

function readYtsQuick() {
  try {
    return localStorage.getItem("orxata.ytsQuick") === "1";
  } catch {
    return false;
  }
}

function ytsState() {
  return yts.catalogStatus({
    loading: catalog.loading,
    error: catalog.error?.kind || null,
    movieCount: catalog.movieCount,
    itemsCount: catalog.items.length,
    page: catalog.filters.page,
    maxPage: catalog.maxPage,
    filtered: yts.hasFilters(catalog.filters),
  });
}

// Las películas con idioma oculto se quitan de la página pintada (la paginación
// del servidor no cambia, docs/UI.md §14.8).
function ytsVisibleItems() {
  return catalog.items.filter((item) => !isHiddenLanguage(item, hiddenLanguages));
}

function ytsListHtml(state) {
  if (state === "loading") return yts.skeletonHtml();
  if (state === "loaded") {
    const head = yts.catalogHeadHtml(catalog.filters.sort);
    const rows = ytsVisibleItems()
      .map((item) =>
        yts.movieBlockHtml(item, {
          quality: catalog.filters.quality,
          ruleName: ruleName(item.matched_rule),
          ruleNameOf: ruleName,
          expanded: expanded.has(keyOf("yts", item.guid)),
          quick: ytsQuick,
          quickStates,
        }),
      )
      .join("");
    return `<div class="rss-table yts-table">${head}<ul class="rss-rows" role="list">${rows}</ul></div>`;
  }
  if (state === "outofrange") return yts.emptyStateHtml("outofrange", { movieCount: catalog.movieCount, maxPage: catalog.maxPage });
  if (state === "empty" || state === "noresults") return yts.emptyStateHtml(state);
  return yts.emptyStateHtml(state, { message: catalog.error?.message || "" });
}

function ytsContentHtml() {
  const state = ytsState();
  // Al cargar se muestra la página pedida; ya cargada, la acotada a M (§14.8.5).
  const page = yts.pagerPage(state, catalog.filters.page, catalog.maxPage);
  const showPager = state === "loading" || state === "loaded";
  const busy = catalog.loading ? ' aria-busy="true"' : "";
  const hiddenCount = catalog.items.length - ytsVisibleItems().length;
  return (
    yts.resultsLineHtml({
      filters: catalog.filters,
      loading: state === "loading",
      movieCount: state === "loaded" ? catalog.movieCount : 0,
      page,
      maxPage: catalog.maxPage,
      quickOn: ytsQuick,
      pager: showPager,
      hiddenCount,
    }) +
    `<section id="yts-list" class="yts-list" aria-labelledby="yts-h2"${busy}>${ytsListHtml(state)}</section>` +
    (showPager ? yts.bottomPagerHtml(page, catalog.maxPage, catalog.movieCount) : "")
  );
}

function renderYts() {
  const body = root.querySelector("#rss-body");
  if (!body) return;
  body.innerHTML =
    `<div class="yts-catalog">` +
    `<h2 class="sr-only" id="yts-h2">Catálogo YTS</h2>` +
    `<div id="yts-filters-wrap">${yts.filterBarHtml(catalog.filters, { moreOpen: catalog.moreOpen })}</div>` +
    `<div id="yts-content">${ytsContentHtml()}</div>` +
    `</div>`;
  observeSynopsis(body);
}

function renderYtsContent() {
  const box = root?.querySelector("#yts-content");
  if (box) box.innerHTML = ytsContentHtml();
  observeSynopsis(box);
}

function ytsError(error, timedOut) {
  if (timedOut) return { kind: "timeout", message: "YTS no responde. Prueba de nuevo en un rato." };
  const status = error?.status;
  if (status === 502) return { kind: "ytsfail", message: "No se pudo consultar YTS." };
  if (status === 400) return { kind: "error", message: error?.message || "No se pudo cargar" };
  if (status === 503) return { kind: "rssdown", message: error?.message || "RSS no disponible" };
  if (status === 0) return { kind: "offline", message: "El servidor no responde." };
  return { kind: "error", message: error?.message || "El servidor no responde." };
}

async function loadYts() {
  if (!root || section !== "yts") return;
  catalog.controller?.abort();
  const controller = new AbortController();
  catalog.controller = controller;
  catalog.loading = true;
  catalog.error = null;
  renderYtsContent();
  let timedOut = false;
  const timer = setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, yts.CATALOG_TIMEOUT_MS);
  try {
    const query = yts.filtersQuery(catalog.filters);
    const data = await api.request("GET", `/api/yts/movies${query ? `?${query}` : ""}`, undefined, { signal: controller.signal });
    if (!active || catalog.controller !== controller) return;
    catalog.items = Array.isArray(data?.items) ? data.items : [];
    catalog.movieCount = Number.isFinite(data?.movie_count) ? data.movie_count : 0;
    catalog.page = Number.isFinite(data?.page) ? data.page : catalog.filters.page;
    catalog.maxPage = yts.pageCount(catalog.movieCount);
    itemsCache.set("yts", catalog.items);
  } catch (error) {
    if (!active || catalog.controller !== controller) return;
    catalog.items = [];
    catalog.movieCount = 0;
    catalog.maxPage = 0;
    catalog.error = ytsError(error, timedOut);
  } finally {
    clearTimeout(timer);
  }
  if (!active || catalog.controller !== controller) return;
  catalog.loading = false;
  renderYtsContent();
  const focus = ytsFocusAfterLoad;
  ytsFocusAfterLoad = null;
  if (focus === "summary") {
    const summary = root.querySelector("#yts-summary");
    summary?.scrollIntoView({ block: "start" });
    summary?.focus();
  } else if (focus) {
    root.querySelector(focus)?.focus();
  }
}

function ytsGoToPage(page, mode = "push") {
  const target = yts.clampPage(page, catalog.maxPage);
  if (target === catalog.filters.page) {
    ytsFocusAfterLoad = null;
    return;
  }
  goYts({ ...catalog.filters, page: target }, mode === "replace" ? "clamp" : "page");
}

function runYtsSearch() {
  clearTimeout(ytsSearchTimer);
  ytsSearchTimer = null;
  const input = root.querySelector("#yts-q");
  if (!input) return;
  const next = yts.searchTarget(catalog.filters.q, input.value);
  if (next === null) return;
  // La primera búsqueda desde el foco crea entrada; las siguientes la sustituyen.
  goYts({ ...catalog.filters, q: next, page: 1 }, ytsSearchPushed ? "searchNext" : "searchFirst");
  ytsSearchPushed = true;
}

function scheduleYtsSearch() {
  clearTimeout(ytsSearchTimer);
  ytsSearchTimer = setTimeout(runYtsSearch, yts.SEARCH_DEBOUNCE_MS);
}

function clearYtsFilters() {
  const previous = catalog.filters;
  const next = { ...catalog.filters, q: "", quality: "all", genre: "all", min_rating: 0, page: 1 };
  catalog.filters = next;
  writeYtsHash(yts.navigation(previous, next, "filter"));
  renderYts();
  loadYts();
  root.querySelector("#yts-q")?.focus();
}

// Repinta el flujo de Descargar del catálogo, sin tocar los feeds (docs/UI.md §14.8.2).
function setYtsQuick(on) {
  ytsQuick = on;
  try {
    localStorage.setItem("orxata.ytsQuick", on ? "1" : "0");
  } catch {
    // Sin almacenamiento (navegación privada) vale para la visita.
  }
  root.querySelector("#yts-quick")?.setAttribute("aria-checked", String(on));
  root.querySelector("#yts-quick-line")?.classList.toggle("is-on", on);
  const list = root.querySelector("#yts-list");
  if (list) list.innerHTML = ytsListHtml(ytsState());
  observeSynopsis(list);
  root.querySelector("#yts-quick")?.focus();
}

// Repinta el contador del botón «Filtros» en móvil (docs/UI.md §14.8.6).
function updateYtsFilterBadge() {
  const button = root?.querySelector("#yts-more-btn");
  if (!button) return;
  const count = yts.filterCount(catalog.filters);
  button.innerHTML = `${icon("i-settings", "i-sm")}<span>Filtros</span>${count ? `<span class="counter">${count}</span>` : ""}`;
}

// Deja una sola parada de tab en el segmentado de calidad (docs/UI.md §14.8.7).
function paintYtsQuality(value) {
  for (const button of root.querySelectorAll("#yts-quality [data-quality]")) {
    button.setAttribute("aria-checked", String(button.dataset.quality === value));
    button.setAttribute("tabindex", button.dataset.quality === value ? "0" : "-1");
  }
}

function resetYtsFilters() {
  const previous = catalog.filters;
  const next = yts.readFilters({});
  catalog.filters = next;
  catalog.moreOpen = false;
  writeYtsHash(yts.navigation(previous, next, "reset"));
  renderYts();
  loadYts();
}

/* ------------------------------- Reglas ------------------------------- */

function ruleSummary(rule) {
  const dest =
    rule.kind === "compartir"
      ? `Compartir → ${rule.share_sub || "—"}`
      : `Puntual${rule.move_to ? ` → ${rule.move_to}` : ""}`;
  return `${rule.feed_id ? feedLabel(rule.feed_id) : "Todos los feeds"} · incluye ${rule.include}${rule.exclude ? ` · excluye ${rule.exclude}` : ""} · ${dest}`;
}

function ruleRow(rule) {
  return (
    `<li class="rule-row" data-rule="${rule.id}">` +
    `<div class="rule-info"><span class="rule-name">${esc(rule.name)}</span>` +
    `<span class="rule-meta">${esc(ruleSummary(rule))}</span></div>` +
    `<span class="spacer"></span>` +
    `<button type="button" class="switch" role="switch" aria-checked="${Boolean(rule.enabled)}" data-rule-enable="${rule.id}" aria-label="Activar regla"></button>` +
    `<button type="button" class="icon-btn" data-rule-edit="${rule.id}" aria-label="Editar" title="Editar">${icon("i-settings")}</button>` +
    `<button type="button" class="icon-btn danger-hover" data-rule-remove="${rule.id}" aria-label="Quitar" title="Quitar">${icon("i-trash")}</button>` +
    `</li>`
  );
}

function renderRules() {
  root.querySelector("#rss-body").innerHTML =
    `<div class="rss-form-wrap">` +
    `<div class="rules-head"><button type="button" class="btn btn-primary" id="new-rule">${icon("i-plus", "i-sm")}<span>Nueva regla</span></button></div>` +
    (rules.length
      ? `<ul class="rule-list">${rules.map(ruleRow).join("")}</ul>`
      : emptyState("i-rss", "Sin reglas", "Una regla añade sola lo que coincide con su patrón.", `<button type="button" class="btn btn-secondary" data-new-rule>Nueva regla</button>`)) +
    `</div>`;
}

/* ------------------------------ Editor ------------------------------ */

function defaultRule() {
  return { name: "", feed_id: null, include: "", exclude: "", kind: "compartir", share_sub: "", move_to: null, enabled: true };
}

function editorHtml() {
  const rule = editor.rule;
  const feedOptions =
    `<option value="">Todos los feeds</option>` +
    feeds.map((f) => `<option value="${f.id}"${rule.feed_id === f.id ? " selected" : ""}>${esc(f.name || f.host)}</option>`).join("");
  return (
    `<form id="rule-form" novalidate>` +
    `<header class="dialog-head"><h2 id="rule-title">${editor.mode === "edit" ? "Editar regla" : "Nueva regla"}</h2>` +
    `<button type="button" class="icon-btn" data-rule-close aria-label="Cerrar" title="Cerrar">${icon("i-x")}</button></header>` +
    `<div class="dialog-body">` +
    `<label class="field"><span class="field-label">Nombre</span><input type="text" id="rule-name" value="${esc(rule.name)}"></label>` +
    `<label class="field"><span class="field-label">Feed</span><select id="rule-feed">${feedOptions}</select></label>` +
    `<label class="field"><span class="field-label">Incluye (expresión regular)</span><input type="text" id="rule-include" class="mono" value="${esc(rule.include)}"></label>` +
    `<p id="rule-include-error" class="field-error" hidden></p>` +
    `<label class="field"><span class="field-label">Excluye (opcional)</span><input type="text" id="rule-exclude" class="mono" value="${esc(rule.exclude)}"></label>` +
    `<div class="field"><span class="field-label">Tipo</span><div class="segmented" id="rule-kind" role="radiogroup" aria-label="Tipo de torrent">` +
    `<button type="button" role="radio" data-kind="compartir" aria-checked="${rule.kind === "compartir"}">Compartir</button>` +
    `<button type="button" role="radio" data-kind="puntual" aria-checked="${rule.kind === "puntual"}">Puntual</button></div></div>` +
    `<div id="editor-dest"></div>` +
    `<div class="field"><span class="field-label">Activa</span>` +
    `<span class="switch-line"><button type="button" class="switch" id="rule-enabled" role="switch" aria-checked="${Boolean(rule.enabled)}" aria-label="Activa"></button></span></div>` +
    `<div class="rule-preview" id="rule-preview"></div>` +
    `</div>` +
    `<footer class="dialog-foot"><div class="spacer"></div>` +
    `<button type="button" class="btn btn-secondary" data-rule-cancel>Cancelar</button>` +
    `<button type="submit" class="btn btn-primary">Guardar</button></footer>` +
    `</form>`
  );
}

function destHtml() {
  const rule = editor.rule;
  if (rule.kind === "compartir") {
    return (
      `<div class="field"><span class="field-label">Subcarpeta</span><div class="chips">` +
      subs.map((s) => `<button type="button" class="chip${s.name === rule.share_sub ? " chip-on" : ""}" data-dest-sub="${esc(s.name)}">${esc(s.name)}</button>`).join("") +
      `</div></div>`
    );
  }
  const move = rule.move_to || "";
  return (
    `<div class="field"><span class="field-label">Al terminar</span>` +
    `<label class="radio-line"><input type="radio" name="rule-after" value="keep"${move ? "" : " checked"}> Dejarlo en puntual</label>` +
    `<label class="radio-line"><input type="radio" name="rule-after" value="move"${move ? " checked" : ""}> Moverlo a:</label>` +
    `<div class="row${move ? "" : " hidden"}" id="rule-move-row"><input type="text" id="rule-move-path" class="mono" readonly value="${esc(move)}">` +
    `<button type="button" class="btn btn-secondary" data-explorer-toggle>Elegir carpeta…</button></div>` +
    `<div id="rule-explorer" class="explorer" hidden></div></div>`
  );
}

function renderDest() {
  const dest = editorDialog.querySelector("#editor-dest");
  if (!dest) return;
  dest.innerHTML = destHtml();
  if (editor.rule.kind === "puntual" && editor.rule.move_to) explorer.open = false;
  renderExplorer();
}

function explorerHtml() {
  if (!explorer.open) return "";
  if (!explorer.data) return `<p class="muted">Cargando…</p>`;
  const crumbs = [];
  const parts = explorer.data.path ? explorer.data.path.split("/").filter(Boolean) : [];
  let acc = "";
  crumbs.push(`<button type="button" class="crumb" data-explorer-path="">Raíces</button>`);
  for (const part of parts) {
    acc += `/${part}`;
    crumbs.push(`<button type="button" class="crumb" data-explorer-path="${esc(acc)}">${esc(part)}</button>`);
  }
  const favorites = (places.favorites || [])
    .map((p) => `<button type="button" class="chip" data-explorer-path="${esc(p)}" title="${esc(p)}">${icon("i-star", "i-sm star-on")}${esc(p.split("/").pop() || p)}</button>`)
    .join("");
  const recent = (places.recent || [])
    .map((p) => `<button type="button" class="chip" data-explorer-path="${esc(p)}" title="${esc(p)}">${icon("i-clock", "i-sm")}${esc(p.split("/").pop() || p)}</button>`)
    .join("");
  return (
    (favorites ? `<div class="explorer-row"><span class="field-label">Favoritos</span><div class="chips">${favorites}</div></div>` : "") +
    (recent ? `<div class="explorer-row"><span class="field-label">Recientes</span><div class="chips">${recent}</div></div>` : "") +
    `<div class="explorer-nav"><button type="button" class="icon-btn" data-explorer-up aria-label="Subir" title="Subir"${explorer.data.parent ? "" : " disabled"}>${icon("i-chev-left")}</button>` +
    `<div class="crumbs">${crumbs.join('<span class="sep">/</span>')}</div></div>` +
    `<ul class="explorer-list">${(explorer.data.dirs || []).map((d) => `<li><button type="button" class="explorer-dir" data-explorer-enter="${esc(d.path)}">${icon("i-folder", "i-lg")}${esc(d.name)}</button></li>`).join("") || '<li class="muted">No hay subcarpetas.</li>'}</ul>` +
    `<div class="explorer-foot"><div class="spacer"></div><button type="button" class="btn btn-primary" data-explorer-use${explorer.data.path ? "" : " disabled"}>Usar esta carpeta</button></div>`
  );
}

function renderExplorer() {
  const box = editorDialog?.querySelector("#rule-explorer");
  if (!box) return;
  box.hidden = !explorer.open;
  if (explorer.open) box.innerHTML = explorerHtml();
}

async function loadDir(path) {
  explorer.data = null;
  renderExplorer();
  try {
    explorer.data = await api.request("GET", `/api/dirs${path ? `?path=${encodeURIComponent(path)}` : ""}`);
  } catch (error) {
    toast({ level: "error", title: "No se pudo abrir la carpeta", message: error.message });
  }
  if (!active) return;
  renderExplorer();
}

function updatePreview() {
  const preview = editorDialog?.querySelector("#rule-preview");
  if (!preview) return;
  const include = editorDialog.querySelector("#rule-include").value.trim();
  const exclude = editorDialog.querySelector("#rule-exclude").value.trim();
  const errorEl = editorDialog.querySelector("#rule-include-error");
  let error = null;
  let re = null;
  let reEx = null;
  if (include) {
    try {
      re = new RegExp(include, "i");
    } catch (e) {
      error = e.message;
    }
  }
  if (!error && exclude) {
    try {
      reEx = new RegExp(exclude, "i");
    } catch (e) {
      error = e.message;
    }
  }
  if (errorEl) {
    errorEl.hidden = !error;
    errorEl.textContent = error ? `Expresión no válida: ${error}` : "";
  }
  const matches = !error && re ? editorPreview.filter((it) => re.test(it.title) && !(reEx && reEx.test(it.title))) : [];
  preview.innerHTML =
    `<p class="muted">Coincidirían ${matches.length} de ${editorPreview.length} elementos leídos</p>` +
    `<ul class="preview-list">${matches.slice(0, 10).map((it) => `<li>${esc(it.title)}</li>`).join("")}</ul>` +
    `<p class="help">Aproximada: el servidor usa expresiones regulares de Python.</p>`;
}

async function loadPreviewItems() {
  const feedId = editorDialog.querySelector("#rule-feed").value;
  editorPreview = [];
  try {
    if (feedId) {
      editorPreview = await getItems(Number(feedId));
    } else {
      const lists = await Promise.all(feeds.map((f) => getItems(f.id).catch(() => [])));
      editorPreview = lists.flat();
    }
  } catch {
    editorPreview = [];
  }
  if (!active) return;
  updatePreview();
}

function closeEditor() {
  if (editorDialog) {
    if (editorDialog.open) editorDialog.close();
    editorDialog.remove();
  }
  editorDialog = null;
  editor = null;
  explorer = { open: false, path: null, data: null };
}

async function saveEditor() {
  const rule = {
    name: editorDialog.querySelector("#rule-name").value.trim(),
    feed_id: editorDialog.querySelector("#rule-feed").value ? Number(editorDialog.querySelector("#rule-feed").value) : null,
    include: editorDialog.querySelector("#rule-include").value.trim(),
    exclude: editorDialog.querySelector("#rule-exclude").value.trim(),
    kind: editor.rule.kind,
    share_sub: editor.rule.kind === "compartir" ? editor.rule.share_sub || null : null,
    move_to: editor.rule.kind === "puntual" ? editor.rule.move_to || null : null,
    enabled: editorDialog.querySelector("#rule-enabled").getAttribute("aria-checked") === "true",
  };
  const nameError = editorDialog.querySelector("#rule-name");
  if (!rule.name) {
    nameError.focus();
    return;
  }
  if (!rule.include) {
    editorDialog.querySelector("#rule-include").focus();
    return;
  }
  try {
    if (editor.mode === "edit") await api.request("PUT", `/api/rss/rules/${editor.rule.id}`, rule);
    else await api.request("POST", "/api/rss/rules", rule);
    if (!active) return;
    closeEditor();
    await loadRules();
    if (!active) return;
    render();
    toast({ level: "success", title: "Regla guardada" });
  } catch (error) {
    toast({ level: "error", title: "No se pudo guardar", message: error.message });
  }
}

async function openEditor(id) {
  const rule = id ? { ...rules.find((r) => r.id === id) } : defaultRule();
  if (!rule) return;
  editor = { mode: id ? "edit" : "new", rule };
  editorDialog = document.createElement("dialog");
  editorDialog.className = "dialog dialog-rule";
  editorDialog.setAttribute("aria-labelledby", "rule-title");
  editorDialog.innerHTML = editorHtml();
  document.body.appendChild(editorDialog);
  explorer = { open: false, path: null, data: null };

  editorDialog.addEventListener("click", (event) => {
    if (event.target.closest("[data-rule-close], [data-rule-cancel]")) {
      closeEditor();
      return;
    }
    if (event.target.closest("#rule-enabled")) {
      const button = editorDialog.querySelector("#rule-enabled");
      button.setAttribute("aria-checked", String(button.getAttribute("aria-checked") !== "true"));
      return;
    }
    const kind = event.target.closest("[data-kind]");
    if (kind) {
      editor.rule.kind = kind.dataset.kind;
      for (const b of editorDialog.querySelectorAll("#rule-kind [data-kind]")) {
        b.setAttribute("aria-checked", String(b.dataset.kind === editor.rule.kind));
      }
      renderDest();
      return;
    }
    const sub = event.target.closest("[data-dest-sub]");
    if (sub) {
      editor.rule.share_sub = sub.dataset.destSub;
      renderDest();
      return;
    }
    if (event.target.closest("[data-explorer-toggle]")) {
      explorer.open = !explorer.open;
      if (explorer.open && !explorer.data) loadDir(explorer.path);
      else renderExplorer();
      return;
    }
    const enter = event.target.closest("[data-explorer-enter]");
    if (enter) {
      explorer.path = enter.dataset.explorerEnter;
      loadDir(explorer.path);
      return;
    }
    if (event.target.closest("[data-explorer-up]")) {
      loadDir(explorer.data?.parent || null);
      return;
    }
    const path = event.target.closest("[data-explorer-path]");
    if (path) {
      explorer.path = path.dataset.explorerPath || null;
      loadDir(explorer.path);
      return;
    }
    if (event.target.closest("[data-explorer-use]")) {
      editor.rule.move_to = explorer.data?.path || null;
      explorer.open = false;
      renderDest();
      const input = editorDialog.querySelector("#rule-move-path");
      if (input) input.value = editor.rule.move_to || "";
      return;
    }
  });
  editorDialog.addEventListener("change", (event) => {
    if (event.target.id === "rule-feed") {
      loadPreviewItems();
      return;
    }
    if (event.target.name === "rule-after") {
      const move = event.target.value === "move";
      const row = editorDialog.querySelector("#rule-move-row");
      if (row) row.hidden = !move;
      if (!move) {
        editor.rule.move_to = null;
        const input = editorDialog.querySelector("#rule-move-path");
        if (input) input.value = "";
      }
    }
  });
  editorDialog.addEventListener("input", (event) => {
    if (event.target.id === "rule-include" || event.target.id === "rule-exclude") updatePreview();
  });
  editorDialog.querySelector("#rule-form").addEventListener("submit", (event) => {
    event.preventDefault();
    saveEditor();
  });

  editorDialog.showModal();
  renderDest();
  api.request("GET", "/api/dirs/places")
    .then((data) => {
      if (!active) return;
      places = data || { favorites: [], recent: [] };
      renderExplorer();
    })
    .catch(() => {});
  loadPreviewItems();
}

/* ------------------------------- Marco ------------------------------- */

function shell() {
  root.innerHTML =
    // Sin cabecera visible (el título ya está en la barra superior). La barra de
    // pestañas queda fija bajo la barra superior con «Actualizar todos» a la derecha;
    // el botón va fuera de #rss-tabs para que repintar las pestañas no lo rehaga.
    `<h1 class="sr-only">RSS</h1>` +
    `<div class="rss-bar"><div id="rss-tabs"></div>` +
    `<button type="button" class="btn btn-ghost rss-refresh-all" id="rss-refresh" title="Actualizar todos">${icon("i-refresh", "i-sm")}<span>Actualizar todos</span></button></div>` +
    `<div id="rss-body"></div>`;
}

function replaceHash() {
  const hash =
    section === "rules"
      ? "#/rss/reglas"
      : section === "yts"
        ? yts.hashFor(catalog.filters)
        : section === "new"
          ? "#/rss/nuevo"
          : section === "feed" && activeFeedId != null
            ? `#/rss/feed/${activeFeedId}`
            : "#/rss";
  history.replaceState(null, "", hash);
}

function setSection(next, feedId) {
  if (next !== "yts" && catalog.controller) {
    catalog.controller.abort();
    catalog.controller = null;
    catalog.loading = false;
  }
  if (next === "feed") {
    section = "feed";
    activeFeedId = Number(feedId);
  } else {
    section = next;
    activeFeedId = null;
  }
  replaceHash();
  render();
  if (section === "new") root.querySelector("#rss-url")?.focus();
  if (section === "yts") loadYts();
}

function render() {
  if (!root) return;
  renderTabs();
  if (section === "rules") renderRules();
  else if (section === "new") renderNew();
  else if (section === "yts") renderYts();
  else renderFeed();
}

function resolveSection() {
  if (section === "rules" || section === "new" || section === "yts") {
    activeFeedId = null;
    return;
  }
  const requested = feeds.find((f) => f.id === pendingFeedId);
  if (requested) {
    section = "feed";
    activeFeedId = requested.id;
    return;
  }
  if (feeds.length) {
    section = "feed";
    activeFeedId = feeds[0].id;
    return;
  }
  section = "new";
  activeFeedId = null;
}

function feedError(message) {
  const error = root.querySelector("#rss-form-error");
  if (!error) return;
  error.hidden = !message;
  error.textContent = message || "";
}

/* ------------------------------ Acciones ------------------------------ */

function setLoading(button, text) {
  if (!button) return;
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.dataset.original = button.innerHTML;
  button.innerHTML = `${icon("i-spinner", "i-sm spinner")}<span>${esc(text)}</span>`;
}

function clearLoading(button) {
  if (!button || !button.dataset.original) return;
  button.disabled = false;
  button.removeAttribute("aria-busy");
  button.innerHTML = button.dataset.original;
  delete button.dataset.original;
}

async function refreshAll() {
  const button = root.querySelector("#rss-refresh");
  setLoading(button, "Actualizando…");
  try {
    const data = await api.request("POST", "/api/rss/refresh");
    if (!active) return;
    itemsCache.clear();
    historyTotals.clear();
    await loadFeeds();
    if (!active) return;
    const feed = activeFeed();
    if (feed) await loadItems(feed.id);
    if (!active) return;
    render();
    const added = data?.added ?? 0;
    toast({ level: "success", title: added ? `Feeds actualizados: ${added} añadidos` : "Feeds actualizados" });
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudieron actualizar", message: error.message });
  } finally {
    clearLoading(button);
  }
}

// Lee un feed ahora, sin esperar a su intervalo (docs/UI.md §14.2).
async function refreshFeed(id, button) {
  const btn = button || root.querySelector(`[data-feed-refresh="${id}"]`);
  setLoading(btn, "Actualizando…");
  try {
    const data = await api.request("POST", `/api/rss/feeds/${id}/refresh`);
    if (!active) return;
    itemsCache.delete(id);
    historyTotals.delete(id);
    await loadFeeds();
    if (!active) return;
    if (activeFeedId === id) {
      await loadItems(id);
      if (!active) return;
    }
    render();
    const added = data?.added ?? 0;
    if (added > 0) toast({ level: "success", title: `${added} añadidos por reglas` });
    const updated = feeds.find((f) => f.id === id);
    if (updated?.last_error) toast({ level: "error", title: "No se pudo actualizar", message: updated.last_error });
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudo actualizar", message: error.message });
  } finally {
    clearLoading(btn);
  }
}

async function markAllRead(button) {
  const feed = activeFeed();
  if (!feed || unreadCountFor(feed) === 0) return;
  setLoading(button, "Marcando…");
  try {
    const data = await api.request("POST", `/api/rss/feeds/${feed.id}/read`, { all: true });
    if (!active) return;
    feed.unread_count = Number.isFinite(data?.unread_count) ? data.unread_count : 0;
    for (const item of itemsCache.get(feed.id) || []) item.read = true;
    applyReadToRows(feed.id, (itemsCache.get(feed.id) || []).map((item) => item.guid));
    updateUnreadUi(feed.id);
    toast({ level: "success", title: "Todas marcadas como leídas" });
  } catch (error) {
    if (active) toast({ level: "error", title: "No se pudieron marcar como leídas", message: error.message });
  } finally {
    clearLoading(button);
    if (active) updateUnreadUi(feed.id);
  }
}

async function addFeed() {
  const url = root.querySelector("#rss-url").value.trim();
  const name = root.querySelector("#rss-name").value.trim();
  if (!url) {
    feedError("Escribe la dirección del feed.");
    return;
  }
  try {
    const created = await api.request("POST", "/api/rss/feeds", { url, name });
    if (!active) return;
    feedError("");
    await loadFeeds();
    if (!active) return;
    if (created && created.id != null) {
      section = "feed";
      activeFeedId = created.id;
      replaceHash();
    }
    render();
    toast({ level: "success", title: "Feed añadido" });
  } catch (error) {
    feedError(error.message);
  }
}

// Confirmación reutilizando #confirm, sin la casilla de ficheros (docs/UI.md §14.2).
function confirmDialog(titleText, text) {
  return new Promise((resolve) => {
    const dialog = document.getElementById("confirm");
    if (!dialog) {
      resolve(false);
      return;
    }
    const title = document.getElementById("confirm-title");
    const body = document.getElementById("confirm-text");
    const files = document.getElementById("confirm-files");
    const filesLine = files?.closest(".check-line");
    const accept = document.getElementById("confirm-accept");
    const cancel = document.getElementById("confirm-cancel");
    const form = document.getElementById("confirm-form");
    let settled = false;

    title.textContent = titleText;
    body.textContent = text;
    if (filesLine) filesLine.hidden = true;
    accept.textContent = "Borrar";

    function cleanup() {
      form.removeEventListener("submit", onSubmit);
      cancel.removeEventListener("click", onCancel);
      dialog.removeEventListener("close", onClose);
      if (filesLine) filesLine.hidden = false;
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

async function removeFeed(id) {
  const feed = feeds.find((f) => f.id === id);
  const ok = await confirmDialog(`¿Borrar «${feed?.name || feed?.host || id}»?`, "Se quita el feed de orxata. Lo ya descargado no se toca.");
  if (!ok) return;
  try {
    await api.request("DELETE", `/api/rss/feeds/${id}`);
    if (!active) return;
    closeFeedSettings();
    itemsCache.delete(id);
    forgetView(id);
    for (const key of [...expanded]) if (key.startsWith(`${id}:`)) expanded.delete(key);
    await loadFeeds();
    if (!active) return;
    if (activeFeedId === id) {
      if (feeds.length) activeFeedId = feeds[0].id;
      else {
        section = "new";
        activeFeedId = null;
      }
      replaceHash();
    }
    render();
  } catch (error) {
    toast({ level: "error", title: "No se pudo borrar", message: error.message });
  }
}

/* --------------------- Ajustes del feed (docs/UI.md §14.2.1) --------------------- */

function feedSettingsHtml(feed) {
  const isYts = feed.kind === "yts";
  const options = intervalOptions(feed.interval_min)
    .map((o) => `<option value="${o.value}"${o.value === feed.interval_min ? " selected" : ""}>${esc(o.label)}</option>`)
    .join("");
  const maxValue = Number.isFinite(feed.max_items) ? feed.max_items : 100;
  return (
    `<form id="feed-settings-form" novalidate>` +
    `<header class="dialog-head"><h2 id="feed-settings-title">Ajustes de ${esc(feed.name || feed.host)}</h2>` +
    `<button type="button" class="icon-btn" data-feed-close aria-label="Cerrar" title="Cerrar">${icon("i-x")}</button></header>` +
    `<div class="dialog-body">` +
    `<label class="field"><span class="field-label">Nombre</span>` +
    `<input type="text" id="feed-settings-name" value="${esc(feed.name || "")}">` +
    `<span class="field-error" id="feed-settings-name-error" hidden></span></label>` +
    `<label class="field"><span class="field-label">Novedades por página</span>` +
    `<span class="field-inline"><input type="number" id="feed-settings-max" class="num" min="10" max="500" step="10" value="${maxValue}">` +
    `<span class="field-suffix">por página</span></span>` +
    `<span class="field-error" id="feed-settings-max-error" hidden></span>` +
    `<span class="help">El histórico se conserva; se cargan de esta cifra en cifra con «Cargar anteriores».${isYts ? " YTS se lee de 50 en 50 por su API." : ""}</span></label>` +
    `<label class="field"><span class="field-label">Comprobar cada</span>` +
    `<select id="feed-settings-interval">${options}</select>` +
    `<span class="field-error" id="feed-settings-interval-error" hidden></span>` +
    `<span class="help">Las reglas de autodescarga actúan en cada comprobación.</span></label>` +
    `<div class="field"><span class="field-label">Activo</span>` +
    `<span class="switch-line"><button type="button" class="switch" id="feed-settings-enabled" role="switch" aria-checked="${Boolean(feed.enabled)}" aria-label="Activo"></button></span>` +
    `<span class="help">Desactivado no se comprueba ni descarga nada.</span></div>` +
    `<div class="field"><span class="field-label" id="feed-settings-quick-label">Descarga rápida puntual</span>` +
    `<span class="switch-line"><button type="button" class="switch" id="feed-settings-quick" role="switch" aria-checked="${Boolean(feed.quick_puntual)}" aria-labelledby="feed-settings-quick-label" aria-describedby="feed-settings-quick-help"></button></span>` +
    `<span class="help" id="feed-settings-quick-help">Al pulsar Descargar se añade al momento como puntual, sin abrir el diálogo de alta: todos los ficheros, sin mover al terminar y sin pausar.</span>` +
    `<span class="field-error" id="feed-settings-quick-error" hidden></span></div>` +
    `<p class="field-error" id="feed-settings-error" role="alert" hidden></p>` +
    `</div>` +
    `<footer class="dialog-foot rss-feed-foot">` +
    `<button type="button" class="btn btn-ghost danger-hover" data-feed-delete>${icon("i-trash", "i-sm")}<span>Borrar feed</span></button>` +
    `<div class="spacer"></div>` +
    `<button type="button" class="btn btn-secondary" data-feed-cancel>Cancelar</button>` +
    `<button type="submit" class="btn btn-primary">Guardar</button>` +
    `</footer></form>`
  );
}

// Muestra un error bajo el campo indicado y limpia los demás (docs/UI.md §14.2.1).
function showFeedError(elementId, message) {
  for (const el of feedDialog.querySelectorAll(".field-error")) {
    el.hidden = true;
    el.textContent = "";
  }
  if (!message) return;
  const target = feedDialog.querySelector(`#${elementId}`) || feedDialog.querySelector("#feed-settings-error");
  target.hidden = false;
  target.textContent = message;
}

// Coloca el error del servidor bajo el campo que nombra el mensaje ("campo: …").
function showFeedServerError(message) {
  const field = /^(\w+):/.exec(message)?.[1];
  const map = { name: "feed-settings-name-error", max_items: "feed-settings-max-error", interval_min: "feed-settings-interval-error", quick_puntual: "feed-settings-quick-error" };
  showFeedError(map[field] || "feed-settings-error", message);
}

function closeFeedSettings() {
  if (!feedDialog) return;
  if (feedDialog.open) feedDialog.close();
  feedDialog.remove();
  feedDialog = null;
}

function openFeedSettings(id) {
  const feed = feeds.find((f) => f.id === id);
  if (!feed) return;
  closeFeedSettings();
  feedDialog = document.createElement("dialog");
  feedDialog.className = "dialog dialog-feed";
  feedDialog.setAttribute("aria-labelledby", "feed-settings-title");
  feedDialog.innerHTML = feedSettingsHtml(feed);
  document.body.appendChild(feedDialog);

  feedDialog.addEventListener("click", (event) => {
    if (event.target.closest("[data-feed-close], [data-feed-cancel]")) {
      closeFeedSettings();
      return;
    }
    if (event.target.closest("#feed-settings-enabled")) {
      const button = feedDialog.querySelector("#feed-settings-enabled");
      button.setAttribute("aria-checked", String(button.getAttribute("aria-checked") !== "true"));
      return;
    }
    if (event.target.closest("#feed-settings-quick")) {
      const button = feedDialog.querySelector("#feed-settings-quick");
      button.setAttribute("aria-checked", String(button.getAttribute("aria-checked") !== "true"));
      return;
    }
    if (event.target.closest("[data-feed-delete]")) removeFeed(id);
  });
  feedDialog.querySelector("#feed-settings-form").addEventListener("submit", (event) => {
    event.preventDefault();
    saveFeedSettings(feed);
  });
  feedDialog.showModal();
}

async function saveFeedSettings(feed) {
  const name = feedDialog.querySelector("#feed-settings-name").value.trim();
  if (!name) {
    feedDialog.querySelector("#feed-settings-name").focus();
    showFeedError("feed-settings-name-error", "Escribe un nombre para el feed.");
    return;
  }
  showFeedError("feed-settings-error", "");
  const maxItems = Number(feedDialog.querySelector("#feed-settings-max").value);
  const interval = Number(feedDialog.querySelector("#feed-settings-interval").value);
  const enabled = feedDialog.querySelector("#feed-settings-enabled").getAttribute("aria-checked") === "true";
  const quick = feedDialog.querySelector("#feed-settings-quick").getAttribute("aria-checked") === "true";
  const body = {};
  if (name !== feed.name) body.name = name;
  if (Number.isFinite(maxItems) && maxItems !== feed.max_items) body.max_items = maxItems;
  if (Number.isFinite(interval) && interval !== feed.interval_min) body.interval_min = interval;
  if (enabled !== feed.enabled) body.enabled = enabled;
  if (quick !== Boolean(feed.quick_puntual)) body.quick_puntual = quick;
  if (!Object.keys(body).length) {
    closeFeedSettings();
    return;
  }
  try {
    await api.request("POST", `/api/rss/feeds/${feed.id}`, body);
    if (!active) return;
    const maxChanged = body.max_items != null;
    closeFeedSettings();
    itemsCache.delete(feed.id);
    historyTotals.delete(feed.id);
    await loadFeeds();
    if (!active) return;
    render();
    if (maxChanged) refreshFeed(feed.id);
  } catch (requestError) {
    if (!active) return;
    showFeedServerError(requestError.message);
  }
}

async function removeRule(id) {
  const rule = rules.find((r) => r.id === id);
  if (!window.confirm(`¿Quitar la regla «${rule?.name || id}»?`)) return;
  try {
    await api.request("DELETE", `/api/rss/rules/${id}`);
    await loadRules();
    render();
  } catch (error) {
    toast({ level: "error", title: "No se pudo quitar", message: error.message });
  }
}

async function toggleRule(rule, enabled) {
  try {
    await api.request("PUT", `/api/rss/rules/${rule.id}`, { ...rule, enabled });
    rule.enabled = enabled;
    render();
  } catch (error) {
    toast({ level: "error", title: "No se pudo cambiar", message: error.message });
  }
}

async function downloadItem(button) {
  if (button.getAttribute("aria-disabled") === "true") return;
  const row = button.closest(".rss-row");
  const isYts = row?.dataset.feed === "yts";
  const feedId = isYts ? "yts" : Number(row?.dataset.feed);
  const guid = button.dataset.download;
  if (isYts) {
    if (ytsQuick) downloadQuick("yts", guid);
    else await downloadYts(button, guid);
    return;
  }
  const feed = feeds.find((f) => f.id === feedId);
  if (feed?.quick_puntual) {
    downloadQuick(feedId, guid);
    return;
  }
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.innerHTML = `${icon("i-spinner", "i-sm spinner")}<span>Descargando…</span>`;
  try {
    const preview = await api.request("POST", `/api/rss/feeds/${feedId}/fetch`, { guid });
    if (!active) return;
    const { openAddDialog } = await import("./add.js");
    openAddDialog([preview]);
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudo descargar", message: error.message });
  } finally {
    if (active) {
      button.disabled = false;
      button.removeAttribute("aria-busy");
      button.innerHTML = `${icon("i-down", "i-sm")}<span>Descargar</span>`;
    }
  }
}

// Un 404 del catálogo ofrece repetir la búsqueda (docs/UI.md §14.8.3).
function ytsRetryAction(feedId, error) {
  const action = yts.retryActionFor(feedId, error?.status);
  return action ? { ...action, onClick: () => loadYts() } : null;
}

// Descarga desde el catálogo YTS sin descarga rápida: adelanto + diálogo (docs/UI.md §14.8.3).
async function downloadYts(button, guid) {
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  button.innerHTML = `${icon("i-spinner", "i-sm spinner")}<span>Descargando…</span>`;
  try {
    const preview = await api.request("POST", "/api/yts/fetch", { guid });
    if (!active) return;
    const { openAddDialog } = await import("./add.js");
    openAddDialog([preview]);
  } catch (error) {
    if (!active) return;
    toast({ level: "error", title: "No se pudo descargar", message: error.message, action: ytsRetryAction("yts", error) });
  } finally {
    if (active) {
      button.disabled = false;
      button.removeAttribute("aria-busy");
      button.innerHTML = `${icon("i-down", "i-sm")}<span>Descargar</span>`;
    }
  }
}

/* ------------------- Descarga rápida puntual (docs/UI.md §14.3.1) ------------------- */

// Fija la fase de un botón; añadido, ya estaba y error caducan y vuelven a reposo.
// El nombre viaja en la entrada de estado: al empezar se toma de la caché y luego
// se reutiliza, así no queda un aria-label sin nombre si la caché cambia.
function setQuickState(feedId, guid, phase) {
  const key = keyOf(feedId, guid);
  const name = quickStates.get(key)?.name || downloadName(itemsCache.get(feedId) || [], guid) || "";
  if (phase === "loading") {
    quickStates.set(key, { phase, until: null, name });
    paintQuickState(feedId, guid, name, phase);
    return;
  }
  const duration = phase === "error" ? QUICK_ERROR_MS : QUICK_DONE_MS;
  quickStates.set(key, { phase, until: Date.now() + duration, name });
  paintQuickState(feedId, guid, name, phase);
  setTimeout(() => {
    const entry = quickStates.get(key);
    if (entry && entry.until != null && Date.now() >= entry.until) {
      quickStates.delete(key);
      if (active) paintQuickState(feedId, guid, name, "idle");
    }
  }, duration);
}

function toggleAttr(element, name, on) {
  if (on) element.setAttribute(name, "true");
  else element.removeAttribute(name);
}

// Pinta el botón rápido en sitio, sin repintar la lista: así el foco se queda
// donde estaba y se actualizan las dos copias (rejilla y tarjeta) del mismo
// guid (docs/UI.md §14.3.1).
function paintQuickState(feedId, guid, name, phase) {
  if (!root) return;
  const parts = quickButtonParts(name, phase);
  const selector = `.rss-row[data-feed="${CSS.escape(String(feedId))}"]`;
  for (const row of root.querySelectorAll(selector)) {
    for (const button of row.querySelectorAll(`[data-download="${CSS.escape(guid)}"]`)) {
      button.classList.remove("is-loading", "is-added", "is-merged", "is-error");
      if (phase !== "idle") button.classList.add(`is-${phase}`);
      button.innerHTML = parts.html;
      button.setAttribute("aria-label", parts.label);
      button.setAttribute("title", parts.title);
      toggleAttr(button, "aria-busy", parts.busy);
      toggleAttr(button, "aria-disabled", parts.disabled);
    }
  }
}

// Baja el torrent directamente: fetch + alta puntual, sin diálogo. El estado vive
// en `quickStates`, así que sobrevive a los repintados (docs/UI.md §14.3.1).
async function downloadQuick(feedId, guid) {
  setQuickState(feedId, guid, "loading");
  let preview = null;
  try {
    preview = await fetchPreview(feedId, guid);
  } catch (error) {
    setQuickState(feedId, guid, "error");
    toast({ level: "error", title: "No se pudo descargar", message: error.message, action: ytsRetryAction(feedId, error) });
    return;
  }
  try {
    const data = await api.request("POST", "/api/add", {
      items: [{ token: preview.token, priorities: null }],
      kind: "puntual",
      share_sub: null,
      move_to: null,
      paused: false,
    });
    const outcome = quickOutcome(data?.results?.[0], preview);
    setQuickState(feedId, guid, outcome.phase);
    toast(outcome.toast);
  } catch (error) {
    setQuickState(feedId, guid, "error");
    toast({ level: "error", title: "No se pudo añadir", message: error.message });
  }
}

// Adelanto de un guid, del feed o del catálogo YTS (docs/UI.md §14.3.1, §14.8.3).
function fetchPreview(feedId, guid) {
  const path = feedId === "yts" ? "/api/yts/fetch" : `/api/rss/feeds/${feedId}/fetch`;
  return api.request("POST", path, { guid });
}

// Despliega o pliega el detalle; el estado vive en `expanded`, así que se
// vuelven a pintar las filas y las abiertas se conservan (docs/UI.md §14.2).
function toggleDetail(trigger) {
  // En un grupo, cada línea de torrent lleva su propio guid; en el resto, la
  // fila o el bloque. El estado abierto/cerrado sigue siendo por torrent.
  const owner = trigger?.closest("[data-guid]") || trigger?.closest(".rss-row");
  if (!owner) return;
  const guid = owner.dataset.guid;
  const row = trigger?.closest(".rss-row");
  const isYts = row?.dataset.feed === "yts";
  const feedId = isYts ? "yts" : Number(row?.dataset.feed);
  const key = keyOf(feedId, guid);
  const open = !expanded.has(key);
  if (open) expanded.add(key);
  else expanded.delete(key);
  if (isYts) {
    const list = root.querySelector("#yts-list");
    if (list) list.innerHTML = ytsListHtml(ytsState());
    observeSynopsis(list);
  } else {
    renderRows();
  }
  const toggles = [...root.querySelectorAll(`[data-guid="${CSS.escape(guid)}"] button[data-toggle]`)];
  toggles.find((button) => button.offsetParent !== null)?.focus();
}

function clearFilters() {
  const feed = activeFeed();
  if (!feed) return;
  const view = viewFor(feed.id);
  view.query = "";
  view.categories = [];
  view.genres = [];
  view.resolutions = [];
  view.languages = [];
  view.minRating = null;
  saveView(feed.id);
  renderFeed();
}

// --- Idiomas ocultos (docs/UI.md §14.2) ---

// Encola el PUT: dos cambios seguidos no se pisan. Si falla, la compensación se
// aplica sobre la lista actual, no sobre una copia vieja.
function saveHiddenLanguages(compensate) {
  const run = hiddenSaveQueue.then(async () => {
    try {
      await api.request("PUT", "/api/settings", { rss_hidden_languages: hiddenLanguages });
      return true;
    } catch (error) {
      if (active) {
        hiddenLanguages = compensate(hiddenLanguages);
        render();
        toast({ level: "error", title: "No se pudo guardar", message: error.message });
      }
      return false;
    }
  });
  hiddenSaveQueue = run.catch(() => {});
  return run;
}

// Tras un fallo de lectura, no se guarda a ciegas: se reintenta leer antes del PUT.
async function ensureHiddenLanguages() {
  if (hiddenLanguagesReady) return true;
  await loadHiddenLanguages();
  return hiddenLanguagesReady;
}

function dropSelectedLanguage(token) {
  for (const view of views.values()) {
    const index = view.languages.indexOf(token);
    if (index >= 0) view.languages.splice(index, 1);
  }
}

async function hideLanguage(token) {
  if (!token) return;
  if (!(await ensureHiddenLanguages())) return;
  if (hiddenLanguages.includes(token)) return;
  dropSelectedLanguage(token);
  hiddenLanguages = [...hiddenLanguages, token];
  saveAllViews();
  render();
  const label = languageLabel(token);
  const saved = await saveHiddenLanguages((current) => current.filter((value) => value !== token));
  if (!saved || !active) return;
  toast({
    level: "info",
    title: `${label} oculto en todos los feeds`,
    action: { label: "Deshacer", onClick: () => undoHidden(token) },
  });
}

async function undoHidden(token) {
  if (!hiddenLanguages.includes(token)) return;
  hiddenLanguages = hiddenLanguages.filter((value) => value !== token);
  render();
  await saveHiddenLanguages((current) => (current.includes(token) ? current : [...current, token]));
}

async function showLanguage(token) {
  if (!(await ensureHiddenLanguages())) return;
  if (!hiddenLanguages.includes(token)) return;
  const label = languageLabel(token);
  hiddenLanguages = hiddenLanguages.filter((value) => value !== token);
  render();
  const saved = await saveHiddenLanguages((current) => (current.includes(token) ? current : [...current, token]));
  if (!saved || !active) return;
  toast({ level: "info", title: `${label} visible de nuevo` });
}

// --- Manejadores del clic, por zonas de la pantalla ---

function handleTabsClick(event) {
  const tab = event.target.closest("[data-rss-tab]");
  if (!tab) return false;
  setSection(tab.dataset.rssTab, tab.dataset.feedId);
  return true;
}

function handleFeedBarClick(event) {
  if (event.target.closest("#rss-refresh")) {
    refreshAll();
    return true;
  }
  if (event.target.closest("[data-mark-all-read]")) {
    markAllRead(event.target.closest("[data-mark-all-read]"));
    return true;
  }
  const feedRefresh = event.target.closest("[data-feed-refresh]");
  if (feedRefresh) {
    refreshFeed(Number(feedRefresh.dataset.feedRefresh), feedRefresh);
    return true;
  }
  const feedSettings = event.target.closest("[data-feed-settings]");
  if (feedSettings) {
    openFeedSettings(Number(feedSettings.dataset.feedSettings));
    return true;
  }
  return false;
}

function handleFiltersClick(event) {
  if (event.target.closest("[data-more-genres]")) {
    const feed = activeFeed();
    if (feed) {
      viewFor(feed.id).moreGenres = true;
      saveView(feed.id);
      renderFeed();
    }
    return true;
  }
  if (event.target.closest("[data-more-languages]")) {
    const feed = activeFeed();
    if (feed) {
      viewFor(feed.id).moreLanguages = true;
      saveView(feed.id);
      renderFeed();
    }
    return true;
  }
  if (event.target.closest("[data-show-hidden]")) {
    const feed = activeFeed();
    if (feed) {
      const view = viewFor(feed.id);
      view.showHidden = !view.showHidden;
      saveView(feed.id);
      renderFeed();
    }
    return true;
  }
  const hide = event.target.closest("[data-hide-language]");
  if (hide) {
    hideLanguage(hide.dataset.hideLanguage);
    return true;
  }
  const show = event.target.closest("[data-show-language]");
  if (show) {
    showLanguage(show.dataset.showLanguage);
    return true;
  }
  if (event.target.closest("[data-clear-filters]")) {
    clearFilters();
    return true;
  }
  const sort = event.target.closest("[data-sort]");
  if (sort) {
    applySort(sort.dataset.sort);
    return true;
  }
  const filter = event.target.closest("[data-filter]");
  if (filter) {
    toggleFilter(filter);
    return true;
  }
  return false;
}

function applySort(key) {
  const feed = activeFeed();
  if (!feed) return;
  const view = viewFor(feed.id);
  if (view.sortKey === key) view.sortDir = view.sortDir === "asc" ? "desc" : "asc";
  else {
    view.sortKey = key;
    view.sortDir = key === "title" ? "asc" : "desc";
  }
  saveView(feed.id);
  renderRows();
}

function toggleFilter(chip) {
  const feed = activeFeed();
  if (!feed) return;
  const view = viewFor(feed.id);
  const group = chip.dataset.filter;
  const list =
    group === "category"
      ? view.categories
      : group === "genre"
        ? view.genres
        : group === "language"
          ? view.languages
          : view.resolutions;
  const value = chip.dataset.value;
  const index = list.indexOf(value);
  if (index >= 0) list.splice(index, 1);
  else list.push(value);
  chip.classList.toggle("chip-on", index < 0);
  chip.setAttribute("aria-pressed", String(index < 0));
  saveView(feed.id);
  renderRows();
  updateFilterMeta();
}

function handleRulesClick(event) {
  if (event.target.closest("#new-rule") || event.target.closest("[data-new-rule]")) {
    openEditor(null);
    return true;
  }
  const ruleEnable = event.target.closest("[data-rule-enable]");
  if (ruleEnable) {
    const rule = rules.find((r) => r.id === Number(ruleEnable.dataset.ruleEnable));
    if (rule) toggleRule(rule, ruleEnable.getAttribute("aria-checked") !== "true");
    return true;
  }
  const ruleEdit = event.target.closest("[data-rule-edit]");
  if (ruleEdit) {
    openEditor(Number(ruleEdit.dataset.ruleEdit));
    return true;
  }
  const ruleRemove = event.target.closest("[data-rule-remove]");
  if (ruleRemove) {
    removeRule(Number(ruleRemove.dataset.ruleRemove));
    return true;
  }
  return false;
}

// Clic en la tarjeta/fila (fuera de un control) despliega el detalle. En los
// bloques YTS, tocar una versión no despliega la película (docs/UI.md §14.5b).
function handleItemsClick(event) {
  // El botón «Ficha» es un control propio: no despliega el detalle (docs/UI.md §14.7.1).
  if (event.target.closest(".film-btn")) return true;
  const older = event.target.closest("[data-load-older]");
  if (older) {
    loadOlder(older);
    return true;
  }
  const download = event.target.closest("[data-download]");
  if (download) {
    downloadItem(download);
    return;
  }
  const toggle = event.target.closest("[data-toggle]");
  if (toggle) {
    toggleDetail(toggle);
    return;
  }
  const row = event.target.closest(".rss-row");
  if (!row) return;
  // En un grupo, la línea entera abre el detalle de su torrent: en tableta el
  // botón «Más» puede no ser el único camino (rssgrupos.md).
  if (row.dataset.group) {
    const line = event.target.closest(".rss-line");
    if (!line) return;
    const control = event.target.closest("a, button, input, select, textarea, label, .rss-detail");
    if (!control) toggleDetail(line.querySelector("[data-toggle]"));
    return;
  }
  const control = event.target.closest(".rss-detail, .rss-lines, .rss-version-list, .rss-line, a, button, input, select, textarea, label");
  if (!control) toggleDetail(row.querySelector("[data-toggle]"));
}

function handleYtsClick(event) {
  if (section !== "yts") return false;
  if (event.target.closest("#yts-more-btn")) {
    catalog.moreOpen = !catalog.moreOpen;
    root.querySelector("#yts-more-btn")?.setAttribute("aria-expanded", String(catalog.moreOpen));
    root.querySelector("#yts-more")?.classList.toggle("is-open", catalog.moreOpen);
    return true;
  }
  const quality = event.target.closest("#yts-quality [data-quality]");
  if (quality) {
    const value = quality.dataset.quality;
    if (value !== catalog.filters.quality) {
      paintYtsQuality(value);
      updateYtsFilterBadge();
      goYts({ ...catalog.filters, quality: value, page: 1 }, "filter");
    }
    return true;
  }
  if (event.target.closest("#yts-quick-line")) {
    // preventDefault corta la activación que el <label> reenviaría al botón.
    event.preventDefault();
    setYtsQuick(!ytsQuick);
    return true;
  }
  if (event.target.closest("#yts-clear") || event.target.closest("[data-yts-clear]")) {
    clearYtsFilters();
    return true;
  }
  if (event.target.closest("[data-yts-reset]")) {
    resetYtsFilters();
    return true;
  }
  if (event.target.closest("[data-yts-retry]")) {
    loadYts();
    return true;
  }
  if (event.target.closest("[data-yts-last]")) {
    ytsGoToPage(catalog.maxPage, "replace");
    return true;
  }
  if (event.target.closest("[data-yts-first]")) {
    ytsGoToPage(1, "replace");
    return true;
  }
  if (event.target.closest("#yts-prev")) {
    ytsFocusAfterLoad = "#yts-prev";
    ytsGoToPage(catalog.filters.page - 1);
    return true;
  }
  if (event.target.closest("#yts-next")) {
    ytsFocusAfterLoad = "#yts-next";
    ytsGoToPage(catalog.filters.page + 1);
    return true;
  }
  if (event.target.closest("#yts-prev-bottom")) {
    ytsFocusAfterLoad = "summary";
    ytsGoToPage(catalog.filters.page - 1);
    return true;
  }
  if (event.target.closest("#yts-next-bottom")) {
    ytsFocusAfterLoad = "summary";
    ytsGoToPage(catalog.filters.page + 1);
    return true;
  }
  return false;
}

function handleClick(event) {
  if (handleTabsClick(event)) return;
  if (handleYtsClick(event)) return;
  if (handleFeedBarClick(event)) return;
  if (handleFiltersClick(event)) return;
  if (handleRulesClick(event)) return;
  handleItemsClick(event);
}

function bind() {
  root.addEventListener("click", handleClick);
  root.addEventListener("dragstart", handleDragStart);
  root.addEventListener("dragover", handleDragOver);
  root.addEventListener("dragleave", handleDragLeave);
  root.addEventListener("drop", handleDrop);
  root.addEventListener("dragend", finishDrag);

  // Si el póster falla al cargar, deja el mismo hueco con i-film (docs/UI.md §14.3).
  root.addEventListener(
    "error",
    (event) => {
      const img = event.target;
      if (!(img instanceof HTMLImageElement) || !img.classList.contains("rss-poster-img")) return;
      const fallback = document.createElement("span");
      fallback.className = "rss-poster-fallback";
      fallback.innerHTML = icon("i-film");
      img.replaceWith(fallback);
    },
    true,
  );

  root.addEventListener("input", (event) => {
    if (event.target.id === "yts-q") {
      if (section === "yts") scheduleYtsSearch();
      return;
    }
    if (event.target.id === "rss-min-rating") {
      const feed = activeFeed();
      if (!feed) return;
      viewFor(feed.id).minRating = parseMinRating(event.target.value);
      saveView(feed.id);
      renderRows();
      updateFilterMeta();
      return;
    }
    if (event.target.id !== "rss-search") return;
    const feed = activeFeed();
    if (!feed) return;
    viewFor(feed.id).query = event.target.value;
    saveView(feed.id);
    renderRows();
    updateFilterMeta();
  });

  root.addEventListener("focusin", (event) => {
    if (event.target.id === "yts-q") ytsSearchPushed = false;
  });

  root.addEventListener("change", (event) => {
    if (event.target.id === "yts-genre" || event.target.id === "yts-rating" || event.target.id === "yts-sort") {
      if (section !== "yts") return;
      const key = event.target.id === "yts-genre" ? "genre" : event.target.id === "yts-rating" ? "min_rating" : "sort";
      const value = key === "min_rating" ? yts.normalizeRating(event.target.value) : event.target.value;
      updateYtsFilterBadge();
      goYts({ ...catalog.filters, [key]: value, page: 1 }, "filter");
      return;
    }
    if (event.target.id !== "rss-sort") return;
    const feed = activeFeed();
    if (!feed) return;
    const [sortKey, sortDir] = event.target.value.split(":");
    const view = viewFor(feed.id);
    view.sortKey = sortKey;
    view.sortDir = sortDir;
    saveView(feed.id);
    renderRows();
  });

  // Búsqueda del catálogo: Intro busca al momento; Escape vacía; las flechas
  // mueven el segmentado de calidad (docs/UI.md §14.8.2).
  root.addEventListener("keydown", (event) => {
    if (handleTabMoveKey(event)) return;
    if (section !== "yts") return;
    if (event.target.id === "yts-q") {
      if (event.key === "Enter") {
        event.preventDefault();
        runYtsSearch();
      } else if (event.key === "Escape" && event.target.value) {
        event.preventDefault();
        clearTimeout(ytsSearchTimer);
        ytsSearchTimer = null;
        const next = yts.searchTarget(catalog.filters.q, "");
        event.target.value = "";
        if (next === null) return;
        goYts({ ...catalog.filters, q: next, page: 1 }, "filter");
      }
      return;
    }
    const segment = event.target.closest("#yts-quality [data-quality]");
    if (segment && (event.key === "ArrowLeft" || event.key === "ArrowRight")) {
      event.preventDefault();
      const buttons = [...root.querySelectorAll("#yts-quality [data-quality]")];
      const index = buttons.indexOf(segment);
      const next = buttons[(index + (event.key === "ArrowRight" ? 1 : -1) + buttons.length) % buttons.length];
      next.focus();
      next.click();
    }
  });

  root.addEventListener("submit", (event) => {
    if (event.target.id === "yts-filters") {
      event.preventDefault();
      runYtsSearch();
      return;
    }
    if (event.target.id === "rss-feed-form") {
      event.preventDefault();
      addFeed();
    }
  });

}

export async function mount(container, params = {}) {
  root = container;
  active = true;
  section = rssSectionOf(params);
  pendingFeedId = params.feedId != null ? Number(params.feedId) : null;
  activeFeedId = null;
  expanded.clear();
  itemsCache.clear();
  historyTotals.clear();
  historyLoading.clear();
  views.clear();
  loading.clear();
  lastTabKey = "";
  catalog.controller?.abort();
  catalog.controller = null;
  catalog.items = [];
  catalog.movieCount = 0;
  catalog.maxPage = 0;
  catalog.page = 1;
  catalog.loading = false;
  catalog.error = null;
  catalog.moreOpen = false;
  ytsQuick = readYtsQuick();
  ytsSearchPushed = false;
  hiddenLanguagesReady = false;
  if (section === "yts") applyYtsParams(params);
  else catalog.filters = yts.readFilters({});
  closeFeedSettings();
  shell();
  bind();
  filmPopOff = initFilmPop(root, filmFallback);
  await Promise.all([loadFeeds(), loadRules(), loadSubs(), loadHiddenLanguages()]);
  if (!active) return;
  if (section === "yts") {
    replaceHash();
    render();
    loadYts();
    return;
  }
  resolveSection();
  replaceHash();
  render();
}

// Atrás y Adelante con la pantalla ya montada: se cambian filtros o página sin
// desmontar ni recargar los feeds (docs/UI.md §4, §14.8.1).
export function update(params = {}) {
  if (!root) return;
  const next = rssSectionOf(params);
  if (next !== "yts" && catalog.controller) {
    catalog.controller.abort();
    catalog.controller = null;
    catalog.loading = false;
  }
  if (next === "yts") {
    section = "yts";
    activeFeedId = null;
    applyYtsParams(params);
    render();
    loadYts();
    return;
  }
  if (next === "feed") {
    section = "feed";
    pendingFeedId = params.feedId != null ? Number(params.feedId) : null;
    activeFeedId = null;
    resolveSection();
    render();
    return;
  }
  section = next;
  activeFeedId = null;
  render();
}

export function unmount() {
  active = false;
  unreadObserver?.disconnect();
  clearTimeout(readFlushTimer);
  readFlushTimer = null;
  flushPendingRead();
  catalog.controller?.abort();
  catalog.controller = null;
  clearTimeout(ytsSearchTimer);
  ytsSearchTimer = null;
  if (filmPopOff) {
    filmPopOff();
    filmPopOff = null;
  }
  closeEditor();
  closeFeedSettings();
  root = null;
}
