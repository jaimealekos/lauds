// Catálogo YTS (docs/UI.md §14.8): lógica pura y HTML.
// Filtros, paginación y normalización de valores, más los bloques de la lista;
// no toca el DOM ni la red: rss.js monta el comportamiento con este HTML.

import { esc, icon } from "./format.js";
import { rowHtml, hiddenCountText } from "./rsscard.js";

// Copia de las constantes del servidor.
export const QUALITIES = ["all", "720p", "1080p", "2160p", "3D"];
export const GENRES = [
  "all", "Action", "Adventure", "Animation", "Biography", "Comedy", "Crime",
  "Documentary", "Drama", "Family", "Fantasy", "Film-Noir", "History", "Horror",
  "Music", "Musical", "Mystery", "Romance", "Sci-Fi", "Sport", "Thriller", "War",
  "Western",
];
export const SORTS = ["date_added", "rating", "seeds", "year", "title"];
export const MAX_QUERY_LEN = 100;
export const MAX_PAGE = 500;
export const PAGE_SIZE = 20;
export const MAX_RATING = 9;
export const SKELETON_BLOCKS = 6;
// Espera de la búsqueda escrita y tope de la petición (docs/UI.md §14.8.1–14.8.2).
export const SEARCH_DEBOUNCE_MS = 400;
export const CATALOG_TIMEOUT_MS = 20000;

export const DEFAULTS = Object.freeze({
  q: "",
  quality: "all",
  genre: "all",
  min_rating: 0,
  sort: "date_added",
  page: 1,
});

// Nombres en castellano de los géneros de YTS (docs/UI.md §14.8.2).
export const GENRE_LABELS = {
  Action: "Acción",
  Adventure: "Aventura",
  Animation: "Animación",
  Biography: "Biografía",
  Comedy: "Comedia",
  Crime: "Crimen",
  Documentary: "Documental",
  Drama: "Drama",
  Family: "Familiar",
  Fantasy: "Fantasía",
  "Film-Noir": "Cine negro",
  History: "Historia",
  Horror: "Terror",
  Music: "Música",
  Musical: "Musical",
  Mystery: "Misterio",
  Romance: "Romance",
  "Sci-Fi": "Ciencia ficción",
  Sport: "Deporte",
  Thriller: "Suspense",
  War: "Bélica",
  Western: "Western",
};

export const SORT_OPTIONS = [
  ["date_added", "Más recientes"],
  ["rating", "Mejor nota"],
  ["seeds", "Más semillas"],
  ["year", "Por año"],
  ["title", "Por título"],
];

// Cómo escribir el hash en cada cambio (docs/UI.md §14.8.1): "push" crea una
// entrada de historial; "replace" corrige o rehace la vigente.
export const HISTORY = Object.freeze({
  correction: "replace",
  filter: "push",
  page: "push",
  searchFirst: "push",
  searchNext: "replace",
  clamp: "replace",
  reset: "replace",
});

export function historyAction(reason) {
  return HISTORY[reason] || "push";
}

// Orden de las versiones dentro de un bloque (docs/UI.md §14.8.3).
const VERSION_ORDER = ["720p", "1080p", "2160p", "3D"];

function asText(value) {
  return typeof value === "string" ? value : value == null ? "" : String(value);
}

export function genreLabel(name) {
  const value = asText(name).trim();
  if (!value) return "";
  return GENRE_LABELS[value] || value;
}

export function normalizeQuality(value) {
  const v = asText(value).trim();
  return QUALITIES.includes(v) ? v : DEFAULTS.quality;
}

export function normalizeGenre(value) {
  const v = asText(value).trim();
  return GENRES.includes(v) ? v : DEFAULTS.genre;
}

export function normalizeSort(value) {
  const v = asText(value).trim();
  return SORTS.includes(v) ? v : DEFAULTS.sort;
}

export function normalizeRating(value) {
  const v = asText(value).trim();
  if (!/^\d+$/.test(v)) return DEFAULTS.min_rating;
  const n = Number(v);
  return n >= 0 && n <= MAX_RATING ? n : DEFAULTS.min_rating;
}

export function normalizePage(value) {
  const v = asText(value).trim();
  if (!/^\d+$/.test(v)) return DEFAULTS.page;
  const n = Number(v);
  if (n < 1) return DEFAULTS.page;
  return Math.min(n, MAX_PAGE);
}

export function normalizeQuery(value) {
  return asText(value).trim().slice(0, MAX_QUERY_LEN);
}

// Query del hash o parámetros del enrutador → filtros normalizados.
export function readFilters(params) {
  let raw = params || {};
  if (params instanceof URLSearchParams) raw = Object.fromEntries(params);
  else if (typeof params === "string") raw = Object.fromEntries(new URLSearchParams(params));
  return {
    q: normalizeQuery(raw.q),
    quality: normalizeQuality(raw.quality),
    genre: normalizeGenre(raw.genre),
    min_rating: normalizeRating(raw.min_rating),
    sort: normalizeSort(raw.sort),
    page: normalizePage(raw.page),
  };
}

// ¿El hash trae algo que haya que corregir? (docs/UI.md §14.8.1).
export function needsCorrection(params) {
  const raw = params || {};
  const next = readFilters(raw);
  for (const key of ["q", "quality", "genre", "min_rating", "sort", "page"]) {
    if (raw[key] == null) continue;
    if (String(raw[key]) !== String(next[key])) return true;
  }
  return false;
}

// Solo los filtros que no son el valor por defecto, en su orden (docs/UI.md §14.8.1).
export function filtersQuery(filters) {
  const f = readFilters(filters);
  const params = new URLSearchParams();
  if (f.q) params.set("q", f.q);
  if (f.quality !== DEFAULTS.quality) params.set("quality", f.quality);
  if (f.genre !== DEFAULTS.genre) params.set("genre", f.genre);
  if (f.min_rating !== DEFAULTS.min_rating) params.set("min_rating", String(f.min_rating));
  if (f.sort !== DEFAULTS.sort) params.set("sort", f.sort);
  if (f.page !== DEFAULTS.page) params.set("page", String(f.page));
  return params.toString();
}

export function hashFor(filters) {
  const query = filtersQuery(filters);
  return `#/rss/yts${query ? `?${query}` : ""}`;
}

// Cambio del catálogo: hash a escribir y modo de historial (docs/UI.md §14.8.1).
// `history` es "none" si nada cambia.
export function navigation(previous, next, reason) {
  const from = readFilters(previous);
  const to = readFilters(next);
  const same = ["q", "quality", "genre", "min_rating", "sort", "page"].every((key) => from[key] === to[key]);
  return { hash: hashFor(to), history: same ? "none" : historyAction(reason) };
}

// Acción del toast de Descargar del catálogo si su guid caducó (docs/UI.md §14.8.3).
// Solo el catálogo: un 404 de un feed no tiene «Volver a buscar».
export function retryActionFor(feedId, status) {
  return feedId === "yts" && status === 404 ? { label: "Volver a buscar" } : null;
}

// Hay filtros de valor: búsqueda, calidad, género o nota (sin el orden, §14.8.2).
export function hasFilters(filters) {
  const f = readFilters(filters);
  return Boolean(f.q) || f.quality !== DEFAULTS.quality || f.genre !== DEFAULTS.genre || f.min_rating !== DEFAULTS.min_rating;
}

// Número de filtros distintos del valor por defecto para el contador del botón
// «Filtros» en móvil (docs/UI.md §14.8.6).
export function filterCount(filters) {
  const f = readFilters(filters);
  let count = 0;
  if (f.quality !== DEFAULTS.quality) count += 1;
  if (f.genre !== DEFAULTS.genre) count += 1;
  if (f.min_rating !== DEFAULTS.min_rating) count += 1;
  if (f.sort !== DEFAULTS.sort) count += 1;
  return count;
}

// Última página con estos resultados, topada a 500 (docs/UI.md §14.8.1).
export function pageCount(movieCount) {
  const n = Number(movieCount);
  if (!Number.isInteger(n) || n <= 0) return 0;
  return Math.min(Math.ceil(n / PAGE_SIZE), MAX_PAGE);
}

// Si el total pasa de 500 páginas, el servidor no da más (docs/UI.md §14.8.2).
export function isCapped(movieCount) {
  return Number(movieCount) > MAX_PAGE * PAGE_SIZE;
}

// Página destino acotada a [1, maxPage]; sin maxPage se deja tal cual (§14.8.4).
export function clampPage(page, maxPage) {
  const value = Number.isInteger(page) ? page : DEFAULTS.page;
  const max = Number.isInteger(maxPage) && maxPage > 0 ? maxPage : value;
  return Math.max(1, Math.min(value, max));
}

// Página que muestra el paginador: la pedida mientras carga; ya cargada, la
// acotada a M (docs/UI.md §14.8.5).
export function pagerPage(status, page, maxPage) {
  return status === "loading" ? page : clampPage(page, maxPage);
}

// Texto al que hay que ir al buscar; null si no cambia (docs/UI.md §14.8.2).
export function searchTarget(currentQuery, rawValue) {
  const next = normalizeQuery(rawValue);
  return next === normalizeQuery(currentQuery) ? null : next;
}

// Estado que toca pintar (docs/UI.md §14.8.5). `error` es el tipo del fallo.
export function catalogStatus({ loading = false, error = null, movieCount = 0, itemsCount = 0, page = 1, maxPage = 0, filtered = false } = {}) {
  if (loading) return "loading";
  if (error) return error;
  const total = Number(movieCount) || 0;
  if (total === 0) return filtered ? "noresults" : "empty";
  if (!itemsCount && page > maxPage) return "outofrange";
  return "loaded";
}

function num(value) {
  return Number(value).toLocaleString("es-ES", { useGrouping: "always" });
}

// Versiones de una película en el orden del catálogo (docs/UI.md §14.8.3).
export function sortVersions(versions) {
  const list = (Array.isArray(versions) ? versions : []).filter((v) => v && typeof v === "object");
  const rank = (version) => {
    const index = VERSION_ORDER.indexOf(asText(version?.quality).trim());
    return index < 0 ? VERSION_ORDER.length : index;
  };
  const seeders = (version) => (Number.isFinite(version?.seeders) ? version.seeders : -1);
  return list.slice().sort((a, b) => {
    const diff = rank(a) - rank(b);
    return diff !== 0 ? diff : seeders(b) - seeders(a);
  });
}

// Versiones visibles con el filtro de calidad vigente (docs/UI.md §14.8.3).
export function catalogVersions(item, quality = "all") {
  const list = Array.isArray(item?.versions) ? item.versions : [];
  const wanted = normalizeQuality(quality);
  const filtered = wanted === "all" ? list : list.filter((v) => asText(v?.quality).trim() === wanted);
  return sortVersions(filtered);
}

/* ------------------------------ Barra de filtros ------------------------------ */

function qualitySegmentsHtml(quality) {
  return QUALITIES.map((value) => {
    const label = value === "all" ? "Todas" : value;
    return (
      `<button type="button" role="radio" data-quality="${esc(value)}" ` +
      `tabindex="${value === quality ? 0 : -1}" aria-checked="${value === quality}">${esc(label)}</button>`
    );
  }).join("");
}

function genreOptionsHtml(genre) {
  const items = GENRES.filter((value) => value !== "all")
    .map((value) => ({ value, label: genreLabel(value) }))
    .sort((a, b) => a.label.localeCompare(b.label, "es"));
  const options = items.map(
    ({ value, label }) => `<option value="${esc(value)}"${value === genre ? " selected" : ""}>${esc(label)}</option>`,
  );
  return `<option value="all"${genre === "all" ? " selected" : ""}>Todos los géneros</option>${options.join("")}`;
}

function ratingOptionsHtml(minRating) {
  let options = `<option value="0"${minRating === 0 ? " selected" : ""}>Cualquier nota</option>`;
  for (let n = 1; n <= MAX_RATING; n += 1) {
    options += `<option value="${n}"${minRating === n ? " selected" : ""}>Nota ${n} o más</option>`;
  }
  return options;
}

function sortOptionsHtml(sort) {
  return SORT_OPTIONS.map(
    ([value, label]) => `<option value="${esc(value)}"${value === sort ? " selected" : ""}>${esc(label)}</option>`,
  ).join("");
}

export function filterBarHtml(filters, { moreOpen = false } = {}) {
  const f = readFilters(filters);
  const count = filterCount(f);
  return (
    `<form id="yts-filters" class="yts-filters" role="search" aria-label="Buscar en el catálogo YTS" novalidate>` +
    `<div class="yts-search-row">` +
    `<label class="yts-search">${icon("i-search", "i-sm")}` +
    `<input type="search" id="yts-q" maxlength="${MAX_QUERY_LEN}" autocomplete="off" enterkeyhint="search" ` +
    `placeholder="Título, actor, director o código IMDb" aria-label="Buscar en YTS" value="${esc(f.q)}"></label>` +
    `<button type="button" class="btn btn-secondary yts-more-btn" id="yts-more-btn" ` +
    `aria-expanded="${moreOpen}" aria-controls="yts-more">${icon("i-settings", "i-sm")}<span>Filtros</span>` +
    `${count ? `<span class="counter">${count}</span>` : ""}</button>` +
    `</div>` +
    `<div id="yts-more" class="yts-more${moreOpen ? " is-open" : ""}">` +
    `<div class="segmented yts-quality" id="yts-quality" role="radiogroup" aria-label="Calidad">${qualitySegmentsHtml(f.quality)}</div>` +
    `<select id="yts-genre" aria-label="Género">${genreOptionsHtml(f.genre)}</select>` +
    `<select id="yts-rating" aria-label="Nota mínima">${ratingOptionsHtml(f.min_rating)}</select>` +
    `<select id="yts-sort" aria-label="Ordenar por">${sortOptionsHtml(f.sort)}</select>` +
    `</div>` +
    `</form>`
  );
}

/* ------------------------------ Línea de resultados ------------------------------ */

export function summaryHtml({ loading = false, movieCount = 0, page = 1, maxPage = 1 } = {}) {
  if (loading) return `${icon("i-spinner", "i-sm spinner")}Buscando en YTS…`;
  if (!Number.isInteger(movieCount) || movieCount <= 0) return "";
  if (movieCount === 1) return `<span class="num">1</span> película`;
  let summary = `<span class="num">${num(movieCount)}</span> películas`;
  if (maxPage >= 2) summary += ` · página <span class="num">${page}</span> de <span class="num">${maxPage}</span>`;
  if (isCapped(movieCount)) summary += ` · se llega hasta la página ${MAX_PAGE}`;
  return summary;
}

const QUICK_HELP =
  "Al pulsar Descargar se añade al momento como puntual, sin abrir el diálogo de alta: " +
  "todos los ficheros, sin mover al terminar y sin pausar. Se guarda en este navegador.";

export function quickLineHtml(quickOn) {
  return (
    `<label class="switch-line yts-quick-line" id="yts-quick-line" for="yts-quick">` +
    `${icon("i-bolt", "i-sm yts-quick-icon")}` +
    `<span id="yts-quick-label" class="yts-quick-label">Descarga rápida` +
    `<span class="yts-quick-puntual"> puntual</span>` +
    `<span class="yts-quick-puntual-sr sr-only"> puntual</span></span>` +
    `<button type="button" class="switch" id="yts-quick" role="switch" aria-checked="${Boolean(quickOn)}" ` +
    `aria-labelledby="yts-quick-label" aria-describedby="yts-quick-help"></button>` +
    `<span id="yts-quick-help" class="sr-only">${esc(QUICK_HELP)}</span>` +
    `</label>`
  );
}

export function shortPagerHtml(page, maxPage) {
  if (maxPage < 2) return "";
  return (
    `<nav class="yts-pager" aria-label="Paginación, arriba">` +
    `<button type="button" class="icon-btn" id="yts-prev" aria-label="Página anterior" title="Página anterior"${page <= 1 ? " disabled" : ""}>${icon("i-chev-left")}</button>` +
    `<span class="yts-page num" aria-hidden="true">${page} / ${maxPage}</span>` +
    `<button type="button" class="icon-btn" id="yts-next" aria-label="Página siguiente" title="Página siguiente"${page >= maxPage ? " disabled" : ""}>${icon("i-chev-right")}</button>` +
    `</nav>`
  );
}

export function resultsLineHtml({ filters, movieCount = 0, page = 1, maxPage = 1, loading = false, quickOn = false, pager = true, hiddenCount = 0 } = {}) {
  const f = readFilters(filters || {});
  const clear = !loading && hasFilters(f) ? `<button type="button" class="btn btn-ghost" id="yts-clear">Quitar filtros</button>` : "";
  const nav = pager ? shortPagerHtml(page, maxPage) : "";
  const hidden = !loading ? hiddenCountText(hiddenCount) : "";
  return (
    `<div class="yts-results">` +
    `<p id="yts-summary" class="yts-summary" role="status" aria-live="polite" tabindex="-1">${summaryHtml({ loading, movieCount, page, maxPage })}${hidden ? ` · ${hidden}` : ""}</p>` +
    clear +
    quickLineHtml(quickOn) +
    nav +
    `</div>`
  );
}

export function bottomPagerHtml(page, maxPage, movieCount) {
  if (maxPage < 2 || !(Number(movieCount) > 0)) return "";
  const capped = isCapped(movieCount)
    ? `<p class="yts-cap-note">Se llega hasta la página ${MAX_PAGE}. Afina la búsqueda para ver el resto.</p>`
    : "";
  return (
    `<nav class="yts-bottom-pager" aria-label="Paginación">` +
    `<button type="button" class="btn btn-secondary" id="yts-prev-bottom" aria-label="Página anterior"${page <= 1 ? " disabled" : ""}>${icon("i-chev-left", "i-sm")}<span>Anterior</span></button>` +
    `<span class="yts-bottom-count">Página <span class="num">${page}</span> de <span class="num">${maxPage}</span> · ${num(movieCount)} películas</span>` +
    `<button type="button" class="btn btn-secondary" id="yts-next-bottom" aria-label="Página siguiente"${page >= maxPage ? " disabled" : ""}><span>Siguiente</span>${icon("i-chev-right", "i-sm")}</button>` +
    `</nav>${capped}`
  );
}

/* ------------------------------ Cabecera y bloques ------------------------------ */

function headCell(label, { sort, key, cls = "" }) {
  const active = sort === key;
  const arrow = active ? icon(sort === "title" ? "i-chev-up" : "i-chev-down", "i-sm") : "";
  const aria = active ? (sort === "title" ? "ascending" : "descending") : "none";
  return `<span class="rss-h${cls ? ` ${cls}` : ""}${active ? " rss-h-active" : ""}" role="columnheader" aria-sort="${aria}">${esc(label)}${arrow}</span>`;
}

// Cabecera de la lista: la columna del orden vigente lleva flecha y aria-sort;
// ninguna ordena al pulsarla (docs/UI.md §14.8.3).
export function catalogHeadHtml(sort) {
  const f = normalizeSort(sort);
  return (
    `<div class="rss-table-head yts-head" role="row">` +
    headCell("Título", { sort: f, key: "title" }) +
    `<span class="rss-h rss-c-category" role="columnheader">Género</span>` +
    `<span class="rss-h rss-c-quality" role="columnheader">Calidad</span>` +
    `<span class="rss-h rss-h-num" role="columnheader">Tamaño</span>` +
    headCell("Semillas", { sort: f, key: "seeds", cls: "rss-h-num" }) +
    `<span class="rss-h rss-h-num rss-c-leechers" role="columnheader">Pares</span>` +
    headCell("Publicado", { sort: f, key: "date_added", cls: "rss-c-published" }) +
    `<span class="rss-h rss-c-actions" role="columnheader" aria-label="Acciones"></span>` +
    `</div>`
  );
}

// Bloque de una película: lo de 14.5b más la insignia de clasificación y el
// Tráiler en la línea de acciones (docs/UI.md §14.8.3).
export function movieBlockHtml(item, options = {}) {
  const { quality = "all", ruleNameOf = () => "", ...rest } = options;
  return rowHtml(item, {
    feedId: "yts",
    versions: catalogVersions(item, quality),
    trailer: true,
    badge: true,
    ruleNameOf,
    ...rest,
  });
}

export function rowsHtml(items, options = {}) {
  return (Array.isArray(items) ? items : []).map((item) => movieBlockHtml(item, options)).join("");
}

/* ------------------------------ Estados ------------------------------ */

function retryButton() {
  return `<button type="button" class="btn btn-secondary" data-yts-retry>${icon("i-refresh", "i-sm")}<span>Reintentar</span></button>`;
}

function box(iconName, title, message, action = "", danger = false) {
  const cls = `empty-icon${danger ? " tone-danger" : ""}`;
  return `<div class="empty">${icon(iconName, cls)}<h2>${esc(title)}</h2>${message ? `<p>${esc(message)}</p>` : ""}${action}</div>`;
}

// Estados de 14.8.5. `kind`: empty, noresults, outofrange, error, ytsfail,
// timeout, rssdown u offline.
export function emptyStateHtml(kind, { message = "", movieCount = 0, maxPage = 1 } = {}) {
  if (kind === "empty") {
    return box(
      "i-film",
      "YTS no devuelve películas",
      "La API respondió sin ninguna película. Puede que YTS haya cambiado de dirección (opción yts_url de la configuración).",
      retryButton(),
    );
  }
  if (kind === "noresults") {
    return box(
      "i-search",
      "Ninguna película coincide",
      "Prueba otra búsqueda, baja la nota mínima o elige otra calidad o género.",
      `<button type="button" class="btn btn-secondary" data-yts-clear>Quitar filtros</button>`,
    );
  }
  if (kind === "outofrange") {
    const total = Number(movieCount) || 0;
    const last = Number(maxPage) || 1;
    return box(
      "i-info",
      "Esa página no existe",
      `Con estos filtros hay ${last} páginas (${num(total)} películas).`,
      `<button type="button" class="btn btn-primary" data-yts-last>Ir a la página ${last}</button>` +
        `<button type="button" class="btn btn-secondary" data-yts-first>Ir a la primera</button>`,
    );
  }
  if (kind === "rssdown") {
    return box("i-alert", "No se pudo cargar", message || "RSS no disponible", "", true);
  }
  if (kind === "error") {
    return box(
      "i-alert",
      "No se pudo cargar",
      message,
      `<button type="button" class="btn btn-secondary" data-yts-reset>Restablecer filtros</button>`,
      true,
    );
  }
  if (kind === "timeout") {
    return box("i-alert", "No se pudo cargar", message || "YTS no responde. Prueba de nuevo en un rato.", retryButton(), true);
  }
  if (kind === "offline") {
    return box("i-alert", "No se pudo cargar", message || "El servidor no responde.", retryButton(), true);
  }
  // ytsfail
  return box("i-alert", "No se pudo cargar", message || "No se pudo consultar YTS.", retryButton(), true);
}

export function skeletonHtml() {
  const title = `<span class="rss-skel-title"><span class="rss-skel rss-skel-title-a"></span><span class="rss-skel rss-skel-title-b"></span></span>`;
  let rows = "";
  for (let i = 0; i < SKELETON_BLOCKS; i += 1) {
    rows += `<div class="rss-skeleton" aria-hidden="true"><span class="rss-skel rss-skel-poster"></span>${title}</div>`;
  }
  return `<div class="rss-table" aria-busy="true">${rows}</div>`;
}
