// Lógica pura de la pantalla RSS (docs/UI.md §14).
// Compone la fila y el detalle de la tabla de novedades, los filtros, el orden
// y el troceado del título. No toca el DOM ni la red; el comportamiento
// (descargar, desplegar) lo monta rss.js con el HTML que devuelven estas
// funciones.

import { bytes, dateTime, relTime, esc, icon } from "./format.js";

const HTTP = /^https?:\/\//;
const YEAR = /^(19|20)\d{2}$/;
const RESOLUTIONS = ["2160p", "1080p", "720p", "480p"];
// Chips de género que se muestran sin pulsar "Más…" (docs/UI.md §14.5b).
export const MAX_GENRE_CHIPS = 8;
// Géneros que caben en la línea de datos de la cabecera.
const MAX_DATA_GENRES = 3;
// Lenguas de la India que se agrupan en el token @india (docs/UI.md §14.2).
export const INDIA_LANGUAGES = [
  "as",
  "bn",
  "bho",
  "gu",
  "hi",
  "kn",
  "kok",
  "mai",
  "ml",
  "mni",
  "mr",
  "or",
  "pa",
  "sa",
  "sd",
  "ta",
  "te",
];
const LANGUAGE_ALIASES = { cn: "zh", spa: "es" };
// Duración de los estados finales del botón de descarga rápida (docs/UI.md §14.3.1).
export const QUICK_DONE_MS = 3000;
export const QUICK_ERROR_MS = 8000;
// A partir de aquí la fecha de publicación pasa a dd/mm/aaaa (docs/UI.md §14.3).
const RELATIVE_MAX_SECONDS = 7 * 86400;
// Calidad relativa: la recomendada no pasa de 1080p (docs/UI.md §14.5b).
const QUALITY_RANK = { "2160p": 4, "1080p": 3, "720p": 2, "480p": 1 };
// Intervalos del diálogo de ajustes, en minutos (docs/UI.md §14.2.1).
const INTERVAL_LABELS = new Map([
  [15, "15 min"],
  [30, "30 min"],
  [60, "1 hora"],
  [180, "3 horas"],
  [360, "6 horas"],
  [720, "12 horas"],
  [1440, "24 horas"],
  [2880, "2 días"],
  [10080, "1 semana"],
]);

// Filtros y orden que se recuerdan por feed en el navegador (docs/UI.md §14.2).
const RSS_SORT_KEYS = ["added", "title", "size", "seeders", "rating"];
const RSS_VIEW_LIST_FIELDS = ["categories", "genres", "resolutions", "languages"];

export function defaultRssView() {
  return {
    query: "",
    categories: [],
    genres: [],
    resolutions: [],
    languages: [],
    minRating: null,
    moreGenres: false,
    moreLanguages: false,
    showHidden: false,
    sortKey: "added",
    sortDir: "desc",
  };
}

function viewList(value) {
  const list = Array.isArray(value) ? value : [];
  return [...new Set(list.filter((item) => typeof item === "string" && item.trim()).map((item) => item.trim()))];
}

// Normaliza una vista guardada: lo que no valga vuelve a su valor por defecto.
export function normalizeRssView(raw) {
  const base = defaultRssView();
  if (!raw || typeof raw !== "object") return base;
  base.query = typeof raw.query === "string" ? raw.query : "";
  for (const field of RSS_VIEW_LIST_FIELDS) base[field] = viewList(raw[field]);
  base.minRating =
    Number.isFinite(raw.minRating) && raw.minRating >= 0 && raw.minRating <= 10
      ? raw.minRating
      : null;
  base.moreGenres = raw.moreGenres === true;
  base.moreLanguages = raw.moreLanguages === true;
  base.showHidden = raw.showHidden === true;
  base.sortKey = RSS_SORT_KEYS.includes(raw.sortKey) ? raw.sortKey : "added";
  base.sortDir = raw.sortDir === "asc" ? "asc" : "desc";
  return base;
}

// JSON guardado en localStorage; cualquier error o valor viejo da la vista por defecto.
export function parseStoredRssView(raw) {
  if (typeof raw !== "string" || !raw) return defaultRssView();
  try {
    return normalizeRssView(JSON.parse(raw));
  } catch {
    return defaultRssView();
  }
}

export function serializeRssView(view) {
  return JSON.stringify(normalizeRssView(view));
}

// Texto para lectores de pantalla de una entrada sin leer; el punto visual lo
// pinta el CSS sobre la fila (`.rss-entry.is-unread`).
function unreadMarkHtml(unread) {
  return unread ? `<span class="sr-only rss-unread-sr">Sin leer. </span>` : "";
}

const dash = `<span class="rss-none">—</span>`;

// Nota mínima escrita por el usuario: coma o punto, vacío o no numérico = sin
// filtro; fuera de 0–10 se recorta al rango (docs/UI.md §14.2).
export function parseMinRating(text) {
  const raw = typeof text === "string" ? text.trim().replace(",", ".") : "";
  if (!raw || !/^-?(\d+\.?\d*|\.\d+)$/.test(raw)) return null;
  const value = Number(raw);
  if (!Number.isFinite(value)) return null;
  return Math.min(10, Math.max(0, value));
}

// URL solo si es http(s); cualquier otro esquema se descarta.
export function safeUrl(url) {
  return typeof url === "string" && HTTP.test(url) ? url : "";
}

export function imdbUrl(imdb) {
  return typeof imdb === "string" && /^tt\d+$/.test(imdb) ? `https://www.imdb.com/title/${imdb}/` : "";
}

export function tmdbUrl(tmdb) {
  if (!tmdb || typeof tmdb !== "object") return "";
  const { kind, id } = tmdb;
  if ((kind !== "movie" && kind !== "tv") || !Number.isInteger(id) || id <= 0) return "";
  return `https://www.themoviedb.org/${kind}/${id}`;
}

export function tvdbUrl(tvdb) {
  return Number.isInteger(tvdb) && tvdb > 0 ? `https://www.thetvdb.com/?tab=series&id=${tvdb}` : "";
}

// Líneas enteras de sinopsis que caben en un hueco.
// Puro: sin DOM y sin red; 0 si no hay hueco o las medidas no sirven.
export function synopsisLines(slotHeight, lineHeight) {
  const height = Number(slotHeight);
  const line = Number(lineHeight);
  if (!Number.isFinite(height) || !Number.isFinite(line) || height <= 0 || line <= 0) return 0;
  return Math.floor(height / line);
}

const HIDDEN_RATINGS = new Set(["", "nr", "not rated", "unrated"]);

// Clasificación por edades tal cual; vacía si no aporta (docs/UI.md §14.8.3).
export function mpaBadge(value) {
  const v = typeof value === "string" ? value.trim() : "";
  return HIDDEN_RATINGS.has(v.toLowerCase()) ? "" : v;
}

// Enlaces externos en el orden del contrato: Página, IMDb, TMDB, TVDB.
export function externalLinks(meta) {
  if (!meta || typeof meta !== "object") return [];
  const links = [];
  const page = safeUrl(meta.page);
  if (page) links.push({ label: "Página", href: page });
  const imdb = imdbUrl(meta.imdb);
  if (imdb) links.push({ label: "IMDb", href: imdb });
  const tmdb = tmdbUrl(meta.tmdb);
  if (tmdb) links.push({ label: "TMDB", href: tmdb });
  const tvdb = tvdbUrl(meta.tvdb);
  if (tvdb) links.push({ label: "TVDB", href: tvdb });
  const trailer = safeUrl(meta.trailer);
  if (trailer) links.push({ label: "Tráiler", href: trailer });
  return links;
}

function metaOf(item) {
  return item && typeof item.meta === "object" && item.meta ? item.meta : {};
}

function bracketTags(text) {
  const out = [];
  const re = /\[([^\]]*)\]/g;
  let match;
  while ((match = re.exec(text))) {
    const tag = match[1].trim();
    if (tag) out.push(tag);
  }
  return out;
}

// Trocea el título de una novedad (docs/UI.md §14.5). Nunca lanza.
export function splitTitle(title) {
  const source = typeof title === "string" ? title : title == null ? "" : String(title);
  const text = source.trim();

  // Forma 1: Nombre (A/B/C…) [tag]…  (el paréntesis lleva «/»)
  const slashed = /^([\s\S]*?)\(([^()]*\/[^()]*)\)([\s\S]*)$/.exec(text);
  if (slashed) {
    const inside = slashed[2].split("/").map((part) => part.trim()).filter(Boolean);
    let year = null;
    const tags = [];
    for (const part of inside) {
      if (year === null && YEAR.test(part)) year = Number(part);
      else tags.push(part);
    }
    for (const tag of bracketTags(slashed[3])) tags.push(tag);
    return { name: slashed[1].trim(), year, tags };
  }

  // Forma 2: Nombre (2024) [720p] [BluRay] [YTS…]
  const bracketed = /^([\s\S]*?)\s*\((\d{4})\)\s*((?:\[[^\]]*\]\s*)*)$/.exec(text);
  if (bracketed) {
    const year = Number(bracketed[2]);
    if (year >= 1900 && year <= 2099) {
      const tags = bracketTags(bracketed[3]).filter((tag) => !/^YTS/i.test(tag));
      return { name: bracketed[1].trim(), year, tags };
    }
  }

  return { name: text, year: null, tags: [] };
}

// Sin tildes ni mayúsculas, para el filtro de texto y de chips.
function normalize(value) {
  return String(value ?? "")
    .normalize("NFD")
    .replace(/[\u0300-\u036f]/g, "")
    .toLowerCase()
    .trim();
}

// Etiquetas de temporada o episodio de un torrent (docs/UI.md §14.3).
const SEASON_TAG = /^S(\d{1,2})(?:E(\d{1,3})(?:-E?(\d{1,3}))?)?$/i;

function seasonMatch(tag) {
  return typeof tag === "string" ? SEASON_TAG.exec(tag.trim()) : null;
}

// Clave de agrupación de un torrent: IMDb manda; si no hay, nombre y año; sin
// nombre, el guid para no juntar cosas distintas.
export function groupKey(item) {
  const meta = metaOf(item);
  const imdb = imdbCode(meta.imdb);
  if (imdb) return `imdb:${imdb}`;
  const { name, year } = splitTitle(item?.title);
  if (name) return `name:${normalize(name)}|${year}`;
  return `guid:${item?.guid ?? ""}`;
}

// Etiquetas de temporada/episodio en forma «T5 E06», «T1» o «T1 · T2»; vacío
// si no hay ninguna.
export function episodeTag(tags) {
  const parts = [];
  for (const tag of Array.isArray(tags) ? tags : []) {
    const match = seasonMatch(tag);
    if (!match) continue;
    const season = `T${Number(match[1])}`;
    if (match[2] == null) {
      parts.push(season);
    } else {
      const end = match[3] == null ? "" : `-E${match[3]}`;
      parts.push(`${season} E${match[2]}${end}`);
    }
  }
  return parts.join(" · ");
}

// Temporada y episodio numéricos de la primera etiqueta de temporada; episodio
// `null` si es temporada completa y ambos `null` si no hay (rssgrupos.md).
export function seasonEpisode(tags) {
  for (const tag of Array.isArray(tags) ? tags : []) {
    const match = seasonMatch(tag);
    if (!match) continue;
    return {
      season: Number(match[1]),
      episode: match[2] == null ? null : Number(match[2]),
    };
  }
  return { season: null, episode: null };
}

// Agrupa la lista ya filtrada y ordenada: en el orden del primer elemento de
// cada clave y, dentro del grupo, temporada y episodio descendentes (la
// temporada completa antes que sus episodios). A igualdad, orden de entrada.
export function groupItems(items) {
  const groups = new Map();
  for (const item of Array.isArray(items) ? items : []) {
    const key = groupKey(item);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(item);
  }
  const out = [];
  for (const [key, group] of groups) {
    const ordered = group
      .map((item, index) => ({ item, index, ...seasonEpisode(splitTitle(item?.title).tags) }))
      .sort((a, b) => {
        if (a.season !== b.season) {
          if (a.season == null) return 1;
          if (b.season == null) return -1;
          return b.season - a.season;
        }
        if (a.episode !== b.episode) {
          if (a.episode == null) return -1;
          if (b.episode == null) return 1;
          return b.episode - a.episode;
        }
        return a.index - b.index;
      })
      .map((entry) => entry.item);
    out.push({ key, items: ordered });
  }
  return out;
}

// Clave de idioma: minúsculas y sin espacios; alias cn→zh y spa→es; xx o vacío
// no llevan idioma (docs/UI.md §14.2).
export function languageKey(code) {
  if (typeof code !== "string") return null;
  const key = code.replace(/\s+/g, "").toLowerCase();
  if (!key || key === "xx") return null;
  return LANGUAGE_ALIASES[key] || key;
}

// Token de los chips de idioma: @india agrupa las lenguas de la India.
export function languageToken(code) {
  const key = languageKey(code);
  if (key === null) return null;
  return INDIA_LANGUAGES.includes(key) ? "@india" : key;
}

// Nombre en castellano del token; un código sin traducción queda en mayúsculas.
export function languageLabel(token) {
  if (typeof token !== "string" || !token) return "";
  if (token === "@india") return "India";
  let label = token;
  try {
    label = new Intl.DisplayNames(["es"], { type: "language" }).of(token) || token;
  } catch {
    label = token;
  }
  if (!label || label.toLowerCase() === token.toLowerCase()) return token.toUpperCase();
  return label.charAt(0).toUpperCase() + label.slice(1);
}

// Un elemento está oculto si su clave está en la lista o si es de la India y
// @india está en la lista (docs/UI.md §14.2).
export function isHiddenLanguage(item, hidden = []) {
  const key = languageKey(metaOf(item).language);
  if (key === null) return false;
  const list = Array.isArray(hidden) ? hidden : [];
  if (list.includes(key)) return true;
  return INDIA_LANGUAGES.includes(key) && list.includes("@india");
}

// Texto del recuento de ocultos por idioma (docs/UI.md §14.2).
export function hiddenCountText(n) {
  const count = Number(n);
  if (!Number.isFinite(count) || count <= 0) return "";
  return count === 1 ? "1 oculta por idioma" : `${count} ocultas por idioma`;
}

// Un elemento de feed agrupado (YTS) lleva una lista de versiones (docs/UI.md §14.5b).
export function isVersioned(item) {
  return Array.isArray(item?.versions) && item.versions.length > 0;
}

// Versiones que pasan el filtro de calidad: si no hay filtro, todas.
export function visibleVersions(item, filters = {}) {
  const versions = Array.isArray(item?.versions) ? item.versions : [];
  const wanted = (filters.resolutions || []).map(normalize);
  if (!wanted.length) return versions.slice();
  return versions.filter((version) => wanted.includes(normalize(version?.quality)));
}

function rankOf(version) {
  return QUALITY_RANK[version?.quality] ?? 0;
}

function seedersOf(version) {
  return Number.isFinite(version?.seeders) ? version.seeders : -1;
}

function bestBySeeders(versions) {
  return versions.reduce((best, version) => (seedersOf(version) > seedersOf(best) ? version : best));
}

// Versión recomendada: la de más semillas entre las de mayor calidad sin pasar
// de 1080p; si no hay ninguna, la de más semillas (docs/UI.md §14.5b).
export function recommendedVersion(versions) {
  const list = (Array.isArray(versions) ? versions : []).filter((v) => v && typeof v === "object");
  if (!list.length) return null;
  const capped = list.filter((v) => rankOf(v) >= 1 && rankOf(v) <= 3);
  if (!capped.length) return bestBySeeders(list);
  const top = Math.max(...capped.map(rankOf));
  return bestBySeeders(capped.filter((v) => rankOf(v) === top));
}

// Filtra en el navegador: O dentro de un grupo, Y entre grupos (docs/UI.md §14.2).
// En feeds agrupados, la calidad se comprueba contra las versiones y el género
// sustituye a la categoría.
export function filterItems(items, filters = {}) {
  const query = normalize(filters.query);
  const categories = (filters.categories || []).map(normalize);
  const genres = (filters.genres || []).map(normalize);
  const resolutions = (filters.resolutions || []).map(normalize);
  const languages = filters.languages || [];
  const hiddenLanguages = filters.hiddenLanguages || [];
  const minRating = Number.isFinite(filters.minRating) ? filters.minRating : null;
  return (Array.isArray(items) ? items : []).filter((item) => {
    const meta = metaOf(item);
    const versioned = isVersioned(item);
    // Los idiomas ocultos se quitan antes de cualquier otro filtro.
    if (isHiddenLanguage(item, hiddenLanguages)) return false;
    if (languages.length) {
      const token = languageToken(meta.language);
      if (!token || !languages.includes(token)) return false;
    }
    if (minRating !== null && (!Number.isFinite(meta.rating) || meta.rating < minRating)) {
      return false;
    }
    if (query) {
      const haystack = normalize(`${item?.title ?? ""} ${meta.imdb_title ?? ""}`);
      if (!haystack.includes(query)) return false;
    }
    if (categories.length && !versioned && !categories.includes(normalize(meta.category))) return false;
    if (genres.length) {
      const present = (Array.isArray(meta.genres) ? meta.genres : []).map(normalize);
      if (!genres.some((genre) => present.includes(genre))) return false;
    }
    if (resolutions.length) {
      if (versioned ? !visibleVersions(item, { resolutions }).length : !resolutions.includes(normalize(meta.resolution))) {
        return false;
      }
    }
    return true;
  });
}

// Valores y recuentos de los chips de filtro. Un grupo con un solo valor no se
// pinta; esa decisión la toma la interfaz. En feeds agrupados, las calidades
// cuentan versiones y los géneros salen de `meta.genres`.
export function filterFacets(items, hiddenLanguages = []) {
  const categories = new Map();
  const resolutions = new Map();
  const genres = new Map();
  const languages = new Map();
  let hiddenCount = 0;
  for (const item of Array.isArray(items) ? items : []) {
    if (isHiddenLanguage(item, hiddenLanguages)) {
      hiddenCount += 1;
      continue;
    }
    const meta = metaOf(item);
    const key = languageKey(meta.language);
    if (key !== null) {
      const token = languageToken(meta.language);
      const entry = languages.get(token) || { count: 0, codes: new Set() };
      entry.count += 1;
      entry.codes.add(key);
      languages.set(token, entry);
    }
    for (const genre of Array.isArray(meta.genres) ? meta.genres : []) {
      if (typeof genre === "string" && genre.trim()) {
        const value = genre.trim();
        genres.set(value, (genres.get(value) || 0) + 1);
      }
    }
    if (isVersioned(item)) {
      for (const version of item.versions) {
        if (typeof version?.quality === "string" && RESOLUTIONS.includes(version.quality)) {
          resolutions.set(version.quality, (resolutions.get(version.quality) || 0) + 1);
        }
      }
      continue;
    }
    if (typeof meta.category === "string" && meta.category.trim()) {
      const value = meta.category.trim();
      categories.set(value, (categories.get(value) || 0) + 1);
    }
    if (typeof meta.resolution === "string" && RESOLUTIONS.includes(meta.resolution)) {
      resolutions.set(meta.resolution, (resolutions.get(meta.resolution) || 0) + 1);
    }
  }
  return {
    categories: [...categories].map(([value, count]) => ({ value, count })),
    resolutions: RESOLUTIONS.filter((value) => resolutions.has(value)).map((value) => ({
      value,
      count: resolutions.get(value),
    })),
    genres: [...genres]
      .map(([value, count]) => ({ value, count }))
      .sort((a, b) => b.count - a.count),
    languages: [...languages]
      .map(([value, entry]) => ({ value, count: entry.count, codes: [...entry.codes] }))
      .sort((a, b) => b.count - a.count),
    hiddenCount,
  };
}

// En feeds agrupados, tamaño y semillas usan el máximo de las versiones
// (docs/UI.md §14.5b); publicado y nota son los de la película.
function maxVersionValue(item, key) {
  const values = item.versions.map((v) => (Number.isFinite(v?.[key]) ? v[key] : null)).filter((v) => v !== null);
  return values.length ? Math.max(...values) : null;
}

function sortValue(item, key) {
  const meta = metaOf(item);
  if (key === "title") return splitTitle(item?.title).name || null;
  if (key === "added") {
    if (Number.isFinite(item?.added)) return item.added;
    return Number.isFinite(item?.published) ? item.published : null;
  }
  if (key === "published") return Number.isFinite(item?.published) ? item.published : null;
  if (isVersioned(item) && (key === "size" || key === "seeders")) return maxVersionValue(item, key);
  if (key === "size") return Number.isFinite(meta.size) ? meta.size : null;
  if (key === "seeders") return Number.isFinite(meta.seeders) ? meta.seeders : null;
  if (key === "rating") return Number.isFinite(meta.rating) ? meta.rating : null;
  return null;
}

// Ordena por una columna; los valores que faltan van siempre al final.
export function sortItems(items, key, dir = "desc") {
  const list = (Array.isArray(items) ? items : []).slice();
  const sign = dir === "asc" ? 1 : -1;
  return list.sort((a, b) => {
    const va = sortValue(a, key);
    const vb = sortValue(b, key);
    if (va === null && vb === null) return 0;
    if (va === null) return 1;
    if (vb === null) return -1;
    if (typeof va === "string" || typeof vb === "string") {
      return sign * String(va).localeCompare(String(vb), "es", { sensitivity: "base" });
    }
    return sign * (va - vb);
  });
}

// Mueve `fromId` antes o después de `toId` en una lista de ids
// (docs/UI.md §14.1). Sin cambios si alguno no está o son el mismo.
export function moveId(ids, fromId, toId, after) {
  const list = Array.isArray(ids) ? ids.slice() : [];
  if (fromId === toId) return list;
  const from = list.indexOf(fromId);
  if (from < 0) return list;
  if (list.indexOf(toId) < 0) return list;
  list.splice(from, 1);
  const target = list.indexOf(toId);
  list.splice(after ? target + 1 : target, 0, fromId);
  return list;
}

/* --- Barra del feed: intervalos y estado (docs/UI.md §14.2, §14.2.1) --- */

// Etiqueta de una opción de «Comprobar cada»; un valor fuera de la lista cae a
// "N min" (la interfaz lo añade como opción).
export function intervalLabel(minutes) {
  const m = Number(minutes);
  if (INTERVAL_LABELS.has(m)) return INTERVAL_LABELS.get(m);
  return Number.isFinite(m) && m > 0 ? `${m} min` : "";
}

// Opciones del selector de intervalo, en orden; añade el guardado si no está.
export function intervalOptions(current) {
  const options = [...INTERVAL_LABELS].map(([value, label]) => ({ value, label }));
  const value = Number(current);
  if (Number.isFinite(value) && value > 0 && !INTERVAL_LABELS.has(value)) {
    options.push({ value, label: intervalLabel(value) });
  }
  return options.sort((a, b) => a.value - b.value);
}

// Intervalo en forma corta para la línea de estado ("cada 24 h").
function intervalShort(minutes) {
  const m = Number(minutes);
  if (!Number.isFinite(m) || m <= 0) return "";
  if (m > 1440 && m % 1440 === 0) return `${m / 1440} d`;
  if (m % 60 === 0) return `${m / 60} h`;
  return `${m} min`;
}

// Tiempo que falta hasta una marca ("22 h"); ya pasada, "breve".
function untilText(epoch, now) {
  const t = Number.isFinite(now) ? now : Math.floor(Date.now() / 1000);
  const diff = Math.floor(epoch - t);
  if (diff <= 0) return "breve";
  if (diff < 60) return "menos de 1 min";
  if (diff < 3600) return `${Math.floor(diff / 60)} min`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} h`;
  return `${Math.floor(diff / 86400)} d`;
}

// Línea de estado del feed (docs/UI.md §14.2). Nunca leído: "Sin leer todavía".
export function feedStatusText(feed, now) {
  const f = feed && typeof feed === "object" ? feed : {};
  if (!Number.isFinite(f.last_checked)) return "Sin leer todavía";
  const parts = [`Actualizado ${relTime(f.last_checked, now)}`];
  if (!f.enabled) {
    parts.push("desactivado");
  } else {
    if (Number.isFinite(f.next_check)) parts.push(`siguiente en ${untilText(f.next_check, now)}`);
    if (Number.isFinite(f.interval_min)) parts.push(`cada ${intervalShort(f.interval_min)}`);
    if (Number.isFinite(f.max_items)) parts.push(`${f.max_items} por página`);
  }
  return parts.join(" · ");
}

// Contador de la barra de filtros en feeds agrupados (docs/UI.md §14.5b).
export function moviesCounter(shownMovies, totalMovies, versions) {
  return `${shownMovies} de ${totalMovies} películas · ${versions} versiones`;
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

// Fecha de publicación: relativa hasta 7 días; después, dd/mm/aaaa.
function publishedText(epoch, now) {
  if (!Number.isFinite(epoch)) return "";
  const t = Number.isFinite(now) ? now : Math.floor(Date.now() / 1000);
  const diff = Math.max(0, Math.floor(t - epoch));
  if (diff > RELATIVE_MAX_SECONDS) {
    const d = new Date(epoch * 1000);
    return `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}/${d.getFullYear()}`;
  }
  return relTime(epoch, t);
}

function publishedCell(epoch, now) {
  if (!Number.isFinite(epoch)) return dash;
  const full = dateTime(epoch);
  return `<span class="rss-published" title="${esc(full)}">${esc(publishedText(epoch, now))}</span>`;
}

// Fecha de alta en forma absoluta (docs/UI.md §14.3): "dd/mm hh:mm" si es del
// año en curso, "dd/mm/aaaa" si no.
export function addedText(epoch, now) {
  if (!Number.isFinite(epoch)) return "";
  const t = Number.isFinite(now) ? now : Math.floor(Date.now() / 1000);
  const date = new Date(epoch * 1000);
  const current = new Date(t * 1000);
  const day = `${pad2(date.getDate())}/${pad2(date.getMonth() + 1)}`;
  if (date.getFullYear() === current.getFullYear()) {
    return `${day} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
  }
  return `${day}/${date.getFullYear()}`;
}

// Celda «Añadido»: usa `added` y, si falta, `published`. El `title` nombra las
// dos fechas que existan.
function addedCell(item, now) {
  const added = Number.isFinite(item?.added) ? item.added : null;
  const published = Number.isFinite(item?.published) ? item.published : null;
  const shown = added ?? published;
  if (!Number.isFinite(shown)) return dash;
  const parts = [];
  if (added !== null) parts.push(`Añadido: ${dateTime(added)}`);
  if (published !== null) parts.push(`Publicado: ${dateTime(published)}`);
  return `<span class="rss-published" title="${esc(parts.join(" · "))}">${esc(addedText(shown, now))}</span>`;
}

// Sinopsis: texto limpio del elemento; vacío si no hay.
function synopsisText(meta) {
  return typeof meta?.synopsis === "string" ? meta.synopsis.trim() : "";
}

// Hueco de sinopsis de toda ficha. El párrafo se pinta solo con texto y su
// recorte lo ajusta rss.js con un ResizeObserver.
function synopsisSlotHtml(meta, { toggle = false } = {}) {
  const text = synopsisText(meta);
  const paragraph = text
    ? `<p class="rss-synopsis" style="--rss-syn-lines:0" hidden${toggle ? " data-toggle" : ""}>${esc(text)}</p>`
    : "";
  return `<div class="rss-synopsis-slot">${paragraph}</div>`;
}

function genresText(meta, max = MAX_DATA_GENRES) {
  const list = Array.isArray(meta?.genres) ? meta.genres : [];
  return list
    .filter((genre) => typeof genre === "string" && genre.trim())
    .map((genre) => genre.trim())
    .slice(0, max)
    .join(", ");
}

// Línea de datos de la cabecera: categoría ·
// géneros (como mucho 3) · duración · idioma, sin partes vacías.
export function dataLineText(meta, { category = true } = {}) {
  const m = meta && typeof meta === "object" ? meta : {};
  const parts = [];
  if (category && typeof m.category === "string" && m.category.trim()) parts.push(m.category.trim());
  const genres = genresText(m);
  if (genres) parts.push(genres);
  const runtime = runtimeText(m.runtime);
  if (runtime) parts.push(runtime);
  const language = languageText(m.language);
  if (language) parts.push(language);
  return parts.join(" · ");
}

// Una carátula del tamaño fijo de su punto de ruptura. La carátula comparte
// disparador con el título, pero no es enfocable: el teclado entra por el
// `row-open` (docs/UI.md §14.7.1).
function posterHtml(meta) {
  const image = safeUrl(meta?.image);
  const imdb = imdbCode(meta?.imdb);
  const inner = image
    ? `<img class="rss-poster-img" src="${esc(image)}" alt="" loading="lazy" decoding="async" referrerpolicy="no-referrer">`
    : `<span class="rss-poster-fallback">${icon("i-film")}</span>`;
  const trigger = imdb ? ` film-trigger" data-imdb="${esc(imdb)}` : "";
  return `<span class="rss-poster${trigger}">${inner}</span>`;
}

function qualityHtml(meta) {
  if (!meta.resolution && !meta.type) return dash;
  const resolution = meta.resolution ? `<span class="rss-res">${esc(meta.resolution)}</span>` : "";
  const type = meta.type ? `<span class="rss-type">${esc(meta.type)}</span>` : "";
  return `<span class="rss-quality">${resolution}${type}</span>`;
}

// Nota en la línea del título (docs/UI.md §14.3): justo detrás del año. Sin nota
// no se pinta nada (ni guion).
function ratingHtml(rating) {
  if (!Number.isFinite(rating)) return "";
  return (
    `<span class="rss-rating"><span class="sr-only">Nota: </span>` +
    `<span class="rss-star" aria-hidden="true">★</span> ${rating.toFixed(1).replace(".", ",")}</span>`
  );
}

// Estado vigente de un botón de descarga rápida (docs/UI.md §14.3.1): vive en un
// Map con clave "<feedId>:<guid>"; la entrada caducada se borra para volver a
// reposo. `now` en milisegundos.
export function quickPhase(states, feedId, guid, now = Date.now()) {
  const key = `${feedId}:${guid}`;
  const entry = states && states.get(key);
  if (!entry) return "idle";
  if (entry.until != null && now >= entry.until) {
    states.delete(key);
    return "idle";
  }
  return entry.phase || "idle";
}

// Nombre para el botón de descarga rápida: el del elemento, o el de su versión
// con calidad y fuente (docs/UI.md §14.3.1). Cadena vacía si no se encuentra.
export function downloadName(items, guid) {
  for (const item of Array.isArray(items) ? items : []) {
    if (item?.guid === guid) return splitTitle(item?.title).name;
    for (const version of Array.isArray(item?.versions) ? item.versions : []) {
      if (version?.guid === guid) {
        return `${splitTitle(item?.title).name} ${version?.quality ?? ""} ${version?.source ?? ""}`.trim();
      }
    }
  }
  return "";
}

function quickAriaLabel(phase, name) {
  if (phase === "loading") return `Añadiendo ${name}…`;
  if (phase === "added") return `Añadido como puntual: ${name}`;
  if (phase === "merged") return `Ya estaba en la lista: ${name}`;
  if (phase === "error") return `Reintentar descarga de ${name}`;
  return `Descargar ya como puntual: ${name}`;
}

// El `title` del reposo es explícito; en el resto de estados coincide con el
// nombre accesible (docs/UI.md §14.3.1).
function quickTitle(phase, name) {
  return phase === "idle" ? "Descarga rápida: se añade como puntual sin abrir el diálogo" : quickAriaLabel(phase, name);
}

function quickInner(phase) {
  if (phase === "loading") return icon("i-spinner", "i-sm spinner");
  if (phase === "added") return `${icon("i-check", "i-sm")}<span>Añadido</span>`;
  if (phase === "merged") return `${icon("i-check", "i-sm")}<span>Ya estaba</span>`;
  if (phase === "error") return `${icon("i-alert", "i-sm")}<span>Reintentar</span>`;
  return `${icon("i-bolt", "i-sm")}<span>Descargar</span>`;
}

// Piezas de un botón de descarga rápida, para pintarlo desde una cadena o
// actualizarlo en sitio sin DOM (docs/UI.md §14.3.1). Función pura.
export function quickButtonParts(name, phase) {
  return {
    phase,
    label: quickAriaLabel(phase, name),
    title: quickTitle(phase, name),
    html: quickInner(phase),
    busy: phase === "loading",
    disabled: phase === "loading" || phase === "added" || phase === "merged",
  };
}

// Resultado de una descarga rápida: fase del botón y toast (docs/UI.md §14.3.1).
// Todo lo que no sea «added» o «merged» se trata como error, nunca como éxito.
export function quickOutcome(result, preview) {
  const name = result?.name || preview?.name || "";
  const status = result?.status;
  if (status === "added") {
    return { phase: "added", toast: { level: "success", title: "Añadido como puntual", message: name } };
  }
  if (status === "merged") {
    return {
      phase: "merged",
      toast: { level: "info", title: "Ya estaba en la lista", message: `${name}: se le añadieron los trackers nuevos.` },
    };
  }
  const message =
    status === "error" && result?.message
      ? result.message
      : status
        ? `el servidor respondió «${status}»`
        : "el servidor no devolvió resultado";
  return {
    phase: "error",
    toast: { level: "error", title: "No se pudo añadir", message: name ? `${name}: ${message}` : message },
  };
}

// Botón de descarga rápida con el estado vigente. Cargando, añadido y ya estaba
// llevan `aria-disabled` (no `disabled`) para no perder el foco del teclado; el
// error se puede repetir (docs/UI.md §14.3.1).
function quickButton(guid, name, phase, baseClass) {
  const parts = quickButtonParts(name, phase);
  const state = phase === "idle" ? "" : ` is-${phase}`;
  const busy = parts.busy ? ' aria-busy="true"' : "";
  const disabled = parts.disabled ? ' aria-disabled="true"' : "";
  return (
    `<button type="button" class="${baseClass} rss-quick${state}" data-download="${esc(guid)}" ` +
    `aria-label="${esc(parts.label)}" title="${esc(parts.title)}"${busy}${disabled}>${parts.html}</button>`
  );
}

function downloadButton(guid, { quick = false, feedId = null, quickStates = null, name = "" } = {}) {
  if (quick) return quickButton(guid, name, quickPhase(quickStates, feedId, guid), "btn btn-secondary rss-download");
  return (
    `<button type="button" class="btn btn-secondary rss-download" data-download="${esc(guid)}" ` +
    `aria-label="Descargar" title="Descargar">${icon("i-down", "i-sm")}<span>Descargar</span></button>`
  );
}

function moreButton(expanded) {
  return (
    `<button type="button" class="icon-btn rss-more${expanded ? " flipped" : ""}" data-toggle ` +
    `aria-expanded="${expanded}" aria-label="Más datos" title="Más datos">${icon("i-chev-down")}</button>`
  );
}

// Enlace al tráiler de YouTube del catálogo YTS (docs/UI.md §14.8.3). Sin URL
// http(s) válida no hay botón.
function trailerButton(meta, name) {
  const href = safeUrl(meta?.trailer);
  if (!href) return "";
  return (
    `<a class="btn btn-secondary rss-trailer" href="${esc(href)}" target="_blank" rel="noopener noreferrer" ` +
    `aria-label="${esc(`Tráiler de ${name} en YouTube (se abre en otra pestaña)`)}" title="Ver el tráiler en YouTube">` +
    `${icon("i-play", "i-sm")}<span>Tráiler</span>${icon("i-external")}</a>`
  );
}

// Botón «Ficha» del modo táctil, hermano del título (docs/UI.md §14.7.1).
function filmButton(meta, name) {
  const imdb = imdbCode(meta?.imdb);
  if (!imdb) return "";
  return (
    `<button type="button" class="icon-btn film-btn" data-imdb="${esc(imdb)}" ` +
    `aria-label="Ficha de ${esc(name)}" title="Ficha" aria-haspopup="dialog" aria-expanded="false">${icon("i-card")}</button>`
  );
}

// El `row-open` con disparador pierde el `title` nativo y describe la ficha
// (docs/UI.md §14.7.1).
function openAttrs(imdb, rawTitle) {
  const described = imdb ? ' aria-describedby="film-hint"' : "";
  const nativeTitle = imdb ? "" : ` title="${esc(rawTitle)}"`;
  return { described, nativeTitle };
}

function nameSpan(name, imdb) {
  const trigger = imdb ? ` film-trigger" data-imdb="${esc(imdb)}` : "";
  const title = imdb ? "" : ` title="${esc(name)}"`;
  return `<span class="rss-name${trigger}"${title}>${esc(name)}</span>`;
}

// Nombre, año y nota en una línea, compartido por filas sueltas, bloques YTS y
// grupos (rssgrupos.md). `unread` pinta el punto de novedad.
function nameYearRatingHtml(name, year, meta, unread = false) {
  const imdb = imdbCode(meta?.imdb);
  const yearHtml = Number.isFinite(year) ? `<span class="rss-year">(${year})</span>` : "";
  return `${unreadMarkHtml(unread)}${nameSpan(name, imdb)}${yearHtml}${ratingHtml(meta?.rating)}`;
}

function titleLineHtml(name, year, meta, unread = false) {
  return `<span class="rss-title-line">${nameYearRatingHtml(name, year, meta, unread)}</span>`;
}

function ruleBadge(ruleName) {
  return ruleName ? `<span class="badge tone-up tone-up-soft">Regla: ${esc(ruleName)}</span>` : "";
}

// Cabecera de toda ficha: título con elipsis a la izquierda, acciones a la
// derecha y la línea de datos debajo.
function entryHeadHtml({ name, year, meta, unread = false, fullTitle = "", expanded = false, toggle = false, dataLine = "", dataPrefix = "", actions = "" }) {
  const imdb = imdbCode(meta?.imdb);
  const line = titleLineHtml(name, year, meta, unread);
  let title;
  if (toggle) {
    const { described, nativeTitle } = openAttrs(imdb, fullTitle || name);
    title =
      `<button type="button" class="row-open rss-title" data-toggle aria-expanded="${expanded}"${nativeTitle}${described}>` +
      line +
      `</button>`;
  } else {
    title = `<span class="rss-title">${line}</span>`;
  }
  const data =
    dataPrefix || dataLine
      ? `<span class="rss-entry-data"${dataLine ? ` title="${esc(dataLine)}"` : ""}>${dataPrefix}${dataLine ? esc(dataLine) : ""}</span>`
      : "";
  return (
    `<div class="rss-entry-head">` +
    `<div class="rss-entry-title">${title}</div>` +
    (actions ? `<div class="rss-entry-tools">${actions}</div>` : "") +
    data +
    `</div>`
  );
}

// Código de IMDb válido para llevar ficha (docs/UI.md §14.7.1).
export function imdbCode(imdb) {
  return typeof imdb === "string" && /^tt\d{7,9}$/.test(imdb) ? imdb : "";
}

// Duración en minutos (número o cadena) → "1 h 25 min" / "45 min".
export function runtimeText(runtime) {
  const raw = typeof runtime === "number" ? runtime : /^\d+$/.test(String(runtime ?? "").trim()) ? Number(runtime) : null;
  if (raw == null || raw <= 0) return typeof runtime === "string" ? runtime.trim() : "";
  const h = Math.floor(raw / 60);
  const m = raw % 60;
  return h ? `${h} h ${String(m).padStart(2, "0")} min` : `${m} min`;
}

// Código de idioma ISO → nombre en castellano ("en" → "inglés"); un nombre ya
// escrito (p. ej. "English") se deja tal cual.
export function languageText(language) {
  if (typeof language !== "string" || !language.trim()) return "";
  const value = language.trim();
  if (!/^[a-z]{2,3}$/i.test(value)) return value;
  try {
    return new Intl.DisplayNames(["es"], { type: "language" }).of(value.toLowerCase()) || value;
  } catch {
    return value;
  }
}

// Etiquetas técnicas de una línea, en mono y con elipsis.
function lineTagsHtml(text) {
  return text ? `<span class="rss-line-tag mono" title="${esc(text)}">${esc(text)}</span>` : dash;
}

function versionQualityHtml(version, ruleName) {
  const quality = typeof version?.quality === "string" ? version.quality : "";
  if (!quality) return dash;
  const tone = quality === "2160p" ? "rss-q-4k" : quality === "1080p" ? "rss-q-1080" : "rss-q-other";
  const repack = version?.repack ? `<span class="badge tone-warning tone-warning-soft">REPACK</span>` : "";
  const rule = ruleName ? `<span class="badge tone-up tone-up-soft">Regla</span>` : "";
  return `<span class="rss-version-badges"><span class="rss-version-quality ${tone}">${esc(quality)}</span>${repack}${rule}</span>`;
}

function versionTagsText(version) {
  const parts = [];
  for (const key of ["source", "codec"]) {
    if (typeof version?.[key] === "string" && version[key]) parts.push(version[key]);
  }
  if (Number.isFinite(version?.bit_depth)) parts.push(`${version.bit_depth} bit`);
  if (typeof version?.audio === "string" && version.audio) parts.push(version.audio);
  return parts.join(" · ");
}

function versionDownloadButton(name, version, recommended, { quick = false, feedId = null, quickStates = null } = {}) {
  const base = `${recommended ? "btn btn-primary" : "btn btn-secondary"} rss-download`;
  const guid = version?.guid ?? "";
  const label = `${name} ${version?.quality ?? ""} ${version?.source ?? ""}`.trim();
  if (quick) return quickButton(guid, label, quickPhase(quickStates, feedId, guid), base);
  return (
    `<button type="button" class="${base}" data-download="${esc(guid)}" ` +
    `aria-label="${esc(`Descargar ${label}`)}" title="Descargar">${icon("i-down", "i-sm")}<span>Descargar</span></button>`
  );
}

function seedersCell(seeders) {
  return Number.isFinite(seeders)
    ? `<span class="${seeders > 0 ? "rss-up" : "rss-none"}">${seeders}</span>`
    : dash;
}

// Una línea por versión YTS (docs/UI.md §14.5b): etiquetas técnicas, calidad,
// tamaño, semillas, pares y publicado; el botón usa el guid de la versión.
function versionLine(version, ruleName, recommended, now, quickOptions, name) {
  const guid = version?.guid ?? "";
  const tags = versionTagsText(version);
  const download = versionDownloadButton(name, version, recommended, quickOptions);
  const added = Number.isFinite(version?.published) ? addedText(version.published, now) : "";
  return {
    guid,
    labelsHtml: lineTagsHtml(tags),
    qualityHtml: versionQualityHtml(version, ruleName),
    sizeHtml: Number.isFinite(version?.size) ? esc(bytes(version.size)) : dash,
    seedersHtml: seedersCell(version?.seeders),
    leechersHtml: Number.isFinite(version?.leechers) ? String(version.leechers) : dash,
    addedHtml: publishedCell(version?.published, now),
    actionsHtml: download,
    mobileLabelsHtml: lineTagsHtml(tags),
    mobileQualityHtml: versionQualityHtml(version, ruleName),
    mobileMeta: [
      Number.isFinite(version?.size) ? bytes(version.size) : "",
      Number.isFinite(version?.seeders) ? `↑ ${version.seeders}` : "",
      added,
    ]
      .filter(Boolean)
      .join(" · "),
    mobileActionsHtml: download,
  };
}

// Bloque de un elemento con versiones (YTS): una ficha con una línea por versión
// (docs/UI.md §14.5b).
function versionedRowHtml(item, { feedId = null, now, expanded = false, ruleNameOf = () => "", versions = null, quick = false, quickStates = null, trailer = false, badge = false, unreadGuids = null } = {}) {
  const meta = metaOf(item);
  const list = Array.isArray(versions) ? versions : Array.isArray(item?.versions) ? item.versions : [];
  const recommended = recommendedVersion(list);
  const parsed = splitTitle(item?.title);
  const name = parsed.name;
  const quickOptions = { quick, feedId, quickStates };
  const lines = list.map((version) =>
    versionLine(version, ruleNameOf(version?.matched_rule), version === recommended, now, quickOptions, name),
  );
  const mpa = badge ? mpaBadge(meta?.mpa_rating) : "";
  const mpaHtml = mpa ? `<span class="rss-mpa"><span class="sr-only">Clasificación: </span>${esc(mpa)}</span>` : "";
  const film = filmButton(meta, name);
  const trail = trailer ? trailerButton(meta, name) : "";
  const unread = Array.isArray(unreadGuids) ? unreadGuids : item?.read === false ? [item?.guid].filter(Boolean) : [];
  return entryHtml({
    key: item?.guid ?? "",
    feedId,
    unreadGuids: unread,
    meta,
    name,
    year: parsed.year,
    dataLine: dataLineText(meta, { category: false }),
    dataPrefix: mpaHtml,
    toggle: true,
    expanded,
    fullTitle: item?.title ?? name,
    actions: `${trail}${film}${moreButton(expanded)}`,
    mobileActions: `${film}${trail}`,
    synopsisToggle: true,
    lines,
    detail: expanded ? detailHtml(item) : "",
  });
}

/* --- Grupos de torrents de la misma serie o película (rssgrupos.md) --- */

// Carátula del primer elemento que tenga imagen; si ninguno, la del primero.
function groupPosterMeta(items) {
  for (const item of items) {
    if (safeUrl(metaOf(item).image)) return metaOf(item);
  }
  return metaOf(items[0]);
}

// Nombre y año de la cabecera: `imdb_title` manda si existe (rssgrupos.md).
function groupName(item) {
  const meta = metaOf(item);
  const imdbTitle = typeof meta.imdb_title === "string" ? meta.imdb_title.trim() : "";
  const { name, year } = splitTitle(item?.title);
  return {
    meta,
    name: imdbTitle || name,
    year: Number.isFinite(meta.imdb_year) ? meta.imdb_year : year,
  };
}

// Etiquetas propias del torrent: fuera temporada/episodio y el año.
function ownTags({ year, tags }) {
  return tags.filter((tag) => !seasonMatch(tag) && tag !== String(year));
}

// Una línea por torrent del grupo: episodio en negrita + etiquetas propias,
// tamaño, semillas, pares, añadido y las acciones (rssgrupos.md).
function groupLine(item, { feedId, ruleNameOf, now, expanded, quick, quickStates }) {
  const meta = metaOf(item);
  const guid = item?.guid ?? "";
  const parsed = splitTitle(item?.title);
  const episode = episodeTag(parsed.tags);
  const own = ownTags(parsed).join(" · ");
  const ruleHtml = ruleBadge(ruleNameOf(item?.matched_rule));
  const download = downloadButton(guid, { quick, feedId, quickStates, name: parsed.name });
  const more = moreButton(expanded);
  const labels =
    (episode ? `<strong class="rss-episode">${esc(episode)}</strong>` : "") +
    `<span class="rss-line-tag mono" title="${esc(own)}">${own ? esc(own) : dash}</span>`;
  const added = addedCell(item, now);
  return {
    guid,
    group: true,
    labelsHtml: labels,
    qualityHtml: ruleHtml,
    sizeHtml: Number.isFinite(meta.size) ? esc(bytes(meta.size)) : dash,
    seedersHtml: seedersCell(meta.seeders),
    leechersHtml: Number.isFinite(meta.leechers) ? String(meta.leechers) : dash,
    addedHtml: added,
    actionsHtml: `${download}${more}`,
    detail: expanded ? detailHtml(item) : "",
    mobileLabelsHtml: labels,
    mobileQualityHtml: ruleHtml,
    mobileMeta: [
      Number.isFinite(meta.size) ? bytes(meta.size) : "",
      Number.isFinite(meta.seeders) ? `↑ ${meta.seeders}` : "",
      Number.isFinite(item?.added) ? addedText(item.added, now) : "",
    ]
      .filter(Boolean)
      .join(" · "),
    mobileActionsHtml: `${download}${more}`,
    mobileDetail: expanded ? detailHtml(item) : "",
  };
}

// Bloque de un grupo de 2 o más torrents: una ficha con una cabecera y una
// línea por torrent (rssgrupos.md, docs/UI.md §14.4).
export function groupRowHtml(group, options = {}) {
  const items = Array.isArray(group?.items) ? group.items : [];
  const first = items[0];
  if (!first) return "";
  const {
    feedId = null,
    ruleNameOf = () => "",
    now,
    expandedOf = () => false,
    quick = false,
    quickStates = null,
    unreadGuids = null,
  } = options;
  const { meta, name, year } = groupName(first);
  const lines = items.map((item) =>
    groupLine(item, {
      feedId,
      ruleNameOf,
      now,
      expanded: expandedOf(item),
      quick,
      quickStates,
    }),
  );
  const unread = Array.isArray(unreadGuids)
    ? unreadGuids
    : items.filter((item) => item?.read === false).map((item) => item?.guid).filter(Boolean);
  return entryHtml({
    key: "",
    feedId,
    group: true,
    unreadGuids: unread,
    meta,
    posterMeta: groupPosterMeta(items),
    name,
    year,
    dataLine: dataLineText(meta, { category: true }),
    actions: filmButton(meta, name),
    mobileActions: filmButton(meta, name),
    lines,
  });
}

// --- Ficha única: el mismo marcado para suelto, YTS y grupo (rssficha.md) ---

// Una línea de torrent de la ficha.
function lineHtml(line) {
  return (
    `<div class="rss-line" data-guid="${esc(line.guid ?? "")}">` +
    `<span class="rss-line-labels">${line.labelsHtml ?? dash}</span>` +
    `<span class="rss-line-quality">${line.qualityHtml ?? ""}</span>` +
    `<span class="num rss-line-size">${line.sizeHtml ?? dash}</span>` +
    `<span class="num rss-line-seeders">${line.seedersHtml ?? dash}</span>` +
    `<span class="num rss-line-leechers">${line.leechersHtml ?? dash}</span>` +
    `<span class="rss-line-added">${line.addedHtml ?? dash}</span>` +
    `<span class="rss-line-actions rss-actions">${line.actionsHtml ?? ""}</span>` +
    `</div>` +
    (line.detail ?? "")
  );
}

function mobileLineHtml(line) {
  const body =
    `<span class="rss-line-labels">${line.mobileLabelsHtml ?? dash}</span>` +
    (line.mobileQualityHtml ?? "") +
    `<span class="rss-version-mobile-meta">${esc(line.mobileMeta ?? "")}</span>` +
    (line.mobileActionsHtml ?? "");
  const guid = `data-guid="${esc(line.guid ?? "")}"`;
  if (line.group || line.mobileDetail) {
    return `<li class="rss-group-mobile-item" ${guid}><div class="rss-version-mobile">${body}</div>${line.mobileDetail ?? ""}</li>`;
  }
  return `<li class="rss-version-mobile" ${guid}>${body}</li>`;
}

function entryMobileHtml({ meta, name, year, unread = false, dataLine, toggle = false, expanded = false, actions = "", lines = [] }) {
  const head =
    `<div class="rss-entry-mobile-head"${toggle ? ` data-toggle aria-expanded="${expanded}"` : ""}>` +
    posterHtml(meta) +
    `<div class="rss-entry-mobile-body">` +
    `<span class="rss-card-title">${nameYearRatingHtml(name, year, meta, unread)}</span>` +
    (dataLine ? `<span class="rss-entry-data" title="${esc(dataLine)}">${esc(dataLine)}</span>` : "") +
    synopsisSlotHtml(meta) +
    `</div>` +
    (actions ? `<div class="rss-entry-mobile-actions">${actions}</div>` : "") +
    `</div>`;
  const list = lines.length ? `<ul class="rss-version-list">${lines.map(mobileLineHtml).join("")}</ul>` : "";
  return `<div class="rss-entry-mobile">${head}${list}</div>`;
}

// Único punto de pintado de una entrada: carátula fija + cabecera + hueco de
// sinopsis + N líneas de torrent. Los tres caminos solo cambian las líneas.
function entryHtml({
  key,
  feedId = null,
  group = false,
  unreadGuids = [],
  meta,
  posterMeta = meta,
  name,
  year,
  dataLine = "",
  dataPrefix = "",
  toggle = false,
  expanded = false,
  fullTitle = "",
  actions = "",
  mobileActions = "",
  synopsisToggle = false,
  lines = [],
  detail = "",
}) {
  const guid = key ?? "";
  const unreadList = Array.isArray(unreadGuids) ? unreadGuids.filter((value) => typeof value === "string" && value) : [];
  const unread = unreadList.length > 0;
  const unreadAttr = unread ? ` data-unread-guids="${esc(unreadList.join(" "))}"` : "";
  return (
    `<li class="rss-row rss-entry${group ? " rss-group" : ""}${unread ? " is-unread" : ""}" data-guid="${esc(guid)}" data-feed="${feedId == null ? "" : esc(feedId)}"${unreadAttr}${group ? ' data-group="true"' : ""}>` +
    entryMobileHtml({ meta, name, year, unread, dataLine, toggle, expanded, actions: mobileActions, lines }) +
    posterHtml(posterMeta) +
    `<div class="rss-entry-main">` +
    entryHeadHtml({ name, year, meta, unread, fullTitle, expanded, toggle, dataLine, dataPrefix, actions }) +
    synopsisSlotHtml(meta, { toggle: synopsisToggle }) +
    `<div class="rss-lines">${lines.map(lineHtml).join("")}</div>` +
    `</div>` +
    detail +
    `</li>`
  );
}

function mobileMetaText(meta, epoch, now) {
  return [
    Number.isFinite(meta.size) ? bytes(meta.size) : "",
    Number.isFinite(meta.seeders) ? `↑ ${meta.seeders}` : "",
    Number.isFinite(epoch) ? addedText(epoch, now) : "",
  ]
    .filter(Boolean)
    .join(" · ");
}

// Línea de un torrent suelto: sus etiquetas, su calidad, tamaño, semillas,
// pares, añadido, Descargar y «Más».
function itemLine(item, meta, { feedId, now, quick, quickStates, expanded, ruleName }) {
  const guid = item?.guid ?? "";
  const parsed = splitTitle(item?.title);
  const labels = lineTagsHtml(parsed.tags.join(" · "));
  const download = downloadButton(guid, { quick, feedId, quickStates, name: parsed.name });
  const more = moreButton(expanded);
  const epoch = Number.isFinite(item?.added) ? item.added : item?.published;
  return {
    guid,
    labelsHtml: labels,
    qualityHtml: `${qualityHtml(meta)}${ruleBadge(ruleName)}`,
    sizeHtml: Number.isFinite(meta.size) ? esc(bytes(meta.size)) : dash,
    seedersHtml: seedersCell(meta.seeders),
    leechersHtml: Number.isFinite(meta.leechers) ? String(meta.leechers) : dash,
    addedHtml: addedCell(item, now),
    actionsHtml: `${download}${more}`,
    mobileLabelsHtml: labels,
    mobileQualityHtml: qualityHtml(meta),
    mobileMeta: mobileMetaText(meta, epoch, now),
    mobileActionsHtml: `${download}${more}`,
  };
}

// HTML de una fila de la tabla (docs/UI.md §14.3). `feedId`, `quick` y `expanded`
// los usa rss.js para descargar y desplegar. Los elementos con `versions` (YTS) se
// pintan como ficha con una línea por versión (docs/UI.md §14.5b).
export function rowHtml(item, options = {}) {
  if (isVersioned(item)) return versionedRowHtml(item, options);
  const { ruleName = "", feedId = null, now, expanded = false, quick = false, quickStates = null } = options;
  const meta = metaOf(item);
  const parsed = splitTitle(item?.title);
  const line = itemLine(item, meta, { feedId, now, quick, quickStates, expanded, ruleName });
  const unreadGuids = Array.isArray(options.unreadGuids)
    ? options.unreadGuids
    : item?.read === false
      ? [item?.guid].filter(Boolean)
      : [];
  return entryHtml({
    key: item?.guid ?? "",
    feedId,
    unreadGuids,
    meta,
    name: parsed.name,
    year: parsed.year,
    dataLine: dataLineText(meta, { category: true }),
    toggle: true,
    expanded,
    fullTitle: item?.title ?? parsed.name,
    actions: filmButton(meta, parsed.name),
    mobileActions: filmButton(meta, parsed.name),
    synopsisToggle: true,
    lines: [line],
    detail: expanded ? detailHtml(item) : "",
  });
}

// HTML del detalle desplegado (docs/UI.md §14.3). `extraClass` separa la copia
// de escritorio en los bloques agrupados, que en móvil va dentro de la tarjeta.
export function detailHtml(item, extraClass = "") {
  const meta = metaOf(item);
  const title = item?.title ?? "";
  const imdbTitle = typeof meta.imdb_title === "string" ? meta.imdb_title.trim() : "";
  const imdbYear = Number.isFinite(meta.imdb_year) ? meta.imdb_year : null;
  const note = typeof meta.note === "string" ? meta.note.trim() : "";
  const synopsis = typeof meta.synopsis === "string" ? meta.synopsis.trim() : "";

  const left =
    `<div class="rss-detail-left">` +
    `<p class="rss-original mono">${esc(title)}</p>` +
    (imdbTitle ? `<p class="rss-imdb">${esc(imdbTitle)}${imdbYear != null ? ` (${imdbYear})` : ""}</p>` : "") +
    (note ? `<p class="rss-note">${esc(note)}</p>` : "") +
    (synopsis ? `<p class="rss-synopsis-full">${esc(synopsis)}</p>` : "") +
    `</div>`;

  const genre = Array.isArray(meta.genres) ? meta.genres.filter((g) => typeof g === "string" && g).join(", ") : "";
  const rows = [];
  if (typeof meta.type === "string" && meta.type) rows.push(["Tipo", meta.type]);
  if (typeof meta.genre === "string" && meta.genre) rows.push(["Género", meta.genre]);
  else if (genre) rows.push(["Género", genre]);
  const runtime = runtimeText(meta.runtime);
  if (runtime) rows.push(["Duración", runtime]);
  if (typeof meta.language === "string" && meta.language) rows.push(["Idioma", languageText(meta.language)]);
  if (typeof meta.mpa_rating === "string" && meta.mpa_rating) rows.push(["Clasificación", meta.mpa_rating]);
  if (Number.isFinite(meta.completed)) rows.push(["Completados", String(meta.completed)]);
  if (typeof meta.uploader === "string" && meta.uploader) rows.push(["Subido por", meta.uploader]);
  const kv = rows.length
    ? `<dl class="rss-kv">${rows
        .map(([key, value]) => `<div class="rss-kv-row"><dt>${esc(key)}</dt><dd>${esc(value)}</dd></div>`)
        .join("")}</dl>`
    : "";

  const links = externalLinks(meta)
    .map(
      (link) =>
        `<a class="rss-link" href="${esc(link.href)}" target="_blank" rel="noopener noreferrer">${icon("i-external", "i-sm")}${esc(link.label)}</a>`,
    )
    .join("");

  const right = `<div class="rss-detail-right">${kv}${links ? `<div class="rss-links">${links}</div>` : ""}</div>`;
  return `<div class="rss-detail${extraClass ? ` ${extraClass}` : ""}">${left}${right}</div>`;
}
