// Pruebas de la lógica pura de RSS (rsscard.js, docs/UI.md §14.5).
// Sin DOM y sin red; la fecha relativa se fija con `now`.

import { test } from "node:test";
import assert from "node:assert/strict";

import {
  INDIA_LANGUAGES,
  languageKey,
  languageToken,
  languageLabel,
  isHiddenLanguage,
  hiddenCountText,
  splitTitle,
  filterItems,
  filterFacets,
  sortItems,
  moveId,
  addedText,
  parseMinRating,
  rowHtml,
  detailHtml,
  synopsisLines,
  dataLineText,
  safeUrl,
  externalLinks,
  feedStatusText,
  intervalLabel,
  intervalOptions,
  recommendedVersion,
  visibleVersions,
  moviesCounter,
  imdbCode,
  quickPhase,
  QUICK_DONE_MS,
  QUICK_ERROR_MS,
  downloadName,
  quickButtonParts,
  quickOutcome,
  groupKey,
  episodeTag,
  seasonEpisode,
  groupItems,
  groupRowHtml,
  defaultRssView,
  normalizeRssView,
  parseStoredRssView,
  serializeRssView,
} from "../../orxata/static/js/rsscard.js";
import * as rsscardModule from "../../orxata/static/js/rsscard.js";

const NOW = 1_700_000_000;

test("splitTitle: forma con paréntesis que lleva «/» (ejemplo 1)", () => {
  const result = splitTitle(
    "Ciclos (2026/S05E06/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/ING/EAC3+ATMOS 5.1/SUB)",
  );
  assert.deepEqual(result, {
    name: "Ciclos",
    year: 2026,
    tags: ["S05E06", "MHD", "1080P", "X265", "10BIT", "ESP", "EAC3 5.1", "ING", "EAC3+ATMOS 5.1", "SUB"],
  });
});

test("splitTitle: lo que va detrás del paréntesis es una etiqueta más (ejemplo 2)", () => {
  const result = splitTitle("El partido (2020/WEB-DL/1080p/ESP/ING/EAC3 2.0/SUB) [Txv2]");
  assert.deepEqual(result, {
    name: "El partido",
    year: 2020,
    tags: ["WEB-DL", "1080p", "ESP", "ING", "EAC3 2.0", "SUB", "Txv2"],
  });
});

test("splitTitle: forma con año y corchetes, quitando el grupo YTS (ejemplo 3)", () => {
  const result = splitTitle("Casanova '70 (1965) [720p] [BluRay] [YTS.GG-YTS.BZ]");
  assert.deepEqual(result, { name: "Casanova '70", year: 1965, tags: ["720p", "BluRay"] });
});

test("splitTitle: casos raros, sin lanzar nunca", () => {
  assert.deepEqual(splitTitle("Solo un nombre"), { name: "Solo un nombre", year: null, tags: [] });
  assert.deepEqual(splitTitle(""), { name: "", year: null, tags: [] });
  assert.deepEqual(splitTitle(null), { name: "", year: null, tags: [] });
  assert.deepEqual(splitTitle(undefined), { name: "", year: null, tags: [] });
  assert.deepEqual(splitTitle(42), { name: "42", year: null, tags: [] });
  assert.deepEqual(splitTitle({}), { name: "[object Object]", year: null, tags: [] });

  // Año fuera de 1900-2099: no es año, es etiqueta.
  assert.deepEqual(splitTitle("Nombre (1800/ABC)"), { name: "Nombre", year: null, tags: ["1800", "ABC"] });
  assert.deepEqual(splitTitle("Nombre (2999/ABC)"), { name: "Nombre", year: null, tags: ["2999", "ABC"] });

  // Año sin corchetes.
  assert.deepEqual(splitTitle("Nombre (2024)"), { name: "Nombre", year: 2024, tags: [] });

  // Forma 2 que empieza por YTS: se quita y no queda etiqueta.
  assert.deepEqual(splitTitle("Nombre (2024) [YTS.MX]"), { name: "Nombre", year: 2024, tags: [] });

  // Paréntesis sin cerrar y texto suelto tras el año: no encaja.
  assert.deepEqual(splitTitle("Nombre (2024"), { name: "Nombre (2024", year: null, tags: [] });
  assert.deepEqual(splitTitle("Nombre (2024) hola"), { name: "Nombre (2024) hola", year: null, tags: [] });

  // Espacios sobrantes.
  assert.deepEqual(splitTitle("   Nombre   (2024)   [720p]  "), { name: "Nombre", year: 2024, tags: ["720p"] });
});

const ITEMS = [
  { guid: "1", title: "Camión (2020) [1080p]", published: 100, meta: { category: "TV", resolution: "1080p", imdb_title: "Truck" } },
  { guid: "2", title: "Otra (2021) [720p]", published: 200, meta: { category: "Movies", resolution: "720p" } },
  { guid: "3", title: "Tercera", published: 300, meta: { category: "TV", resolution: "1080p" } },
];

test("filterItems: O dentro de un grupo", () => {
  const ids = filterItems(ITEMS, { categories: ["TV", "Movies"] }).map((i) => i.guid);
  assert.deepEqual(ids, ["1", "2", "3"]);
});

test("filterItems: Y entre grupos", () => {
  const ids = filterItems(ITEMS, { categories: ["TV"], resolutions: ["1080p"] }).map((i) => i.guid);
  assert.deepEqual(ids, ["1", "3"]);
  assert.deepEqual(filterItems(ITEMS, { categories: ["TV"], resolutions: ["720p"] }), []);
});

test("parseMinRating: coma o punto, vacío o no numérico y recorte a 0–10", () => {
  assert.equal(parseMinRating("6,5"), 6.5);
  assert.equal(parseMinRating("6.5"), 6.5);
  assert.equal(parseMinRating("7"), 7);
  assert.equal(parseMinRating(""), null);
  assert.equal(parseMinRating("   "), null);
  assert.equal(parseMinRating("abc"), null);
  assert.equal(parseMinRating(null), null);
  assert.equal(parseMinRating(undefined), null);
  assert.equal(parseMinRating("12"), 10);
  assert.equal(parseMinRating("-3"), 0);
});

test("vista de RSS: valores por defecto, normalización y JSON guardado", () => {
  const defaults = defaultRssView();
  assert.deepEqual(defaults, {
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
  });
  assert.notEqual(defaultRssView().categories, defaultRssView().categories);

  const parsed = parseStoredRssView(
    JSON.stringify({
      query: " Matrix ",
      categories: ["Películas", "Películas", 7],
      genres: null,
      resolutions: ["1080p"],
      languages: ["en"],
      minRating: 8.5,
      moreGenres: true,
      moreLanguages: false,
      showHidden: true,
      sortKey: "rating",
      sortDir: "asc",
    }),
  );
  assert.equal(parsed.query, " Matrix ");
  assert.deepEqual(parsed.categories, ["Películas"]);
  assert.deepEqual(parsed.genres, []);
  assert.deepEqual(parsed.resolutions, ["1080p"]);
  assert.equal(parsed.minRating, 8.5);
  assert.equal(parsed.moreGenres, true);
  assert.equal(parsed.showHidden, true);
  assert.equal(parsed.sortKey, "rating");
  assert.equal(parsed.sortDir, "asc");

  assert.deepEqual(parseStoredRssView("no es json"), defaults);
  assert.deepEqual(parseStoredRssView(null), defaults);
  assert.deepEqual(parseStoredRssView("[]"), defaults);
  const weird = normalizeRssView({ minRating: 23, sortKey: "nada", sortDir: "x", categories: "x" });
  assert.equal(weird.minRating, null);
  assert.equal(weird.sortKey, "added");
  assert.equal(weird.sortDir, "desc");
  assert.deepEqual(weird.categories, []);

  const round = parseStoredRssView(serializeRssView(parsed));
  assert.deepEqual(round, parsed);
});

test("una entrada sin leer lleva marca, datos para el observador y texto accesible", () => {
  const unread = rowHtml({ ...ITEMS[0], read: false }, { feedId: 7, now: NOW });
  assert.match(unread, /class="[^"]*rss-entry[^"]* is-unread/);
  assert.match(unread, /data-unread-guids="1"/);
  assert.match(unread, /Sin leer\./);
  assert.match(unread, /data-feed="7"/);

  const read = rowHtml({ ...ITEMS[0], read: true }, { feedId: 7, now: NOW });
  assert.doesNotMatch(read, /is-unread/);
  assert.doesNotMatch(read, /data-unread-guids/);
  assert.doesNotMatch(read, /Sin leer\./);

  const legacy = rowHtml(ITEMS[0], { feedId: 7, now: NOW });
  assert.doesNotMatch(legacy, /is-unread/);
});

test("filterItems por nota mínima: sin nota queda fuera y el valor se respeta", () => {
  const items = [
    { guid: "a", meta: { rating: 7.4 } },
    { guid: "b", meta: { rating: 5 } },
    { guid: "c", meta: {} },
  ];
  assert.deepEqual(filterItems(items, { minRating: 6 }).map((i) => i.guid), ["a"]);
  assert.deepEqual(filterItems(items, { minRating: 5 }).map((i) => i.guid), ["a", "b"]);
  assert.deepEqual(filterItems(items, { minRating: null }).map((i) => i.guid), ["a", "b", "c"]);
  assert.deepEqual(filterItems(items, {}).map((i) => i.guid), ["a", "b", "c"]);
});

test("filterItems: sin filtros devuelve todo; el texto ignora tildes y busca en imdb_title", () => {
  assert.deepEqual(filterItems(ITEMS, {}).map((i) => i.guid), ["1", "2", "3"]);
  assert.deepEqual(filterItems(ITEMS, { query: "CAMION" }).map((i) => i.guid), ["1"]);
  assert.deepEqual(filterItems(ITEMS, { query: "truck" }).map((i) => i.guid), ["1"]);
  assert.deepEqual(filterItems(ITEMS, { query: "nada" }), []);
});

test("filterFacets cuenta por valor y respeta el orden de las calidades", () => {
  const facets = filterFacets(ITEMS);
  assert.deepEqual(facets.categories, [
    { value: "TV", count: 2 },
    { value: "Movies", count: 1 },
  ]);
  assert.deepEqual(facets.resolutions, [
    { value: "1080p", count: 2 },
    { value: "720p", count: 1 },
  ]);
});

test("sortItems: los valores que faltan van siempre al final", () => {
  const items = [
    { guid: "a", published: 10, meta: { size: 300 } },
    { guid: "b", published: null, meta: {} },
    { guid: "c", published: 30, meta: { size: 100 } },
    { guid: "d", meta: { size: null } },
  ];
  assert.deepEqual(sortItems(items, "size", "desc").map((i) => i.guid), ["a", "c", "b", "d"]);
  assert.deepEqual(sortItems(items, "size", "asc").map((i) => i.guid), ["c", "a", "b", "d"]);
  assert.deepEqual(sortItems(items, "published", "desc").map((i) => i.guid), ["c", "a", "b", "d"]);
  assert.deepEqual(sortItems(items, "published", "asc").map((i) => i.guid), ["a", "c", "b", "d"]);
});

test("sortItems: 0 es un valor, no un dato que falta", () => {
  const items = [
    { guid: "a", meta: { seeders: 5 } },
    { guid: "b", meta: { seeders: 0 } },
    { guid: "c" },
  ];
  assert.deepEqual(sortItems(items, "seeders", "desc").map((i) => i.guid), ["a", "b", "c"]);
});

test("sortItems por título usa el nombre limpio y no distingue mayúsculas", () => {
  const items = [
    { guid: "a", title: "Zeta (2020) [1080p]" },
    { guid: "b", title: "alfa (2021) [720p]" },
    { guid: "c" },
  ];
  assert.deepEqual(sortItems(items, "title", "asc").map((i) => i.guid), ["b", "a", "c"]);
});

test("sortItems por added usa published cuando falta added", () => {
  const items = [
    { guid: "a", added: 100 },
    { guid: "b", published: 50 },
    { guid: "c", added: 200, published: 10 },
    { guid: "d" },
  ];
  assert.deepEqual(sortItems(items, "added", "desc").map((i) => i.guid), ["c", "a", "b", "d"]);
  assert.deepEqual(sortItems(items, "added", "asc").map((i) => i.guid), ["b", "a", "c", "d"]);
});

test("addedText: año en curso en dd/mm hh:mm y otro año en dd/mm/aaaa", () => {
  const now = Math.floor(new Date(2026, 5, 1, 12, 0).getTime() / 1000);
  const sameYear = Math.floor(new Date(2026, 2, 5, 8, 7).getTime() / 1000);
  assert.equal(addedText(sameYear, now), "05/03 08:07");
  const otherYear = Math.floor(new Date(2025, 11, 31, 23, 59).getTime() / 1000);
  assert.equal(addedText(otherYear, now), "31/12/2025");
  assert.equal(addedText(null, now), "");
  assert.equal(addedText(undefined, now), "");
});

test("moveId mueve antes o después y no cambia si falta o es el mismo", () => {
  assert.deepEqual(moveId([1, 2, 3, 4], 1, 3, false), [2, 1, 3, 4]);
  assert.deepEqual(moveId([1, 2, 3, 4], 1, 3, true), [2, 3, 1, 4]);
  assert.deepEqual(moveId([1, 2, 3, 4], 4, 2, false), [1, 4, 2, 3]);
  assert.deepEqual(moveId([1, 2, 3], 2, 2, true), [1, 2, 3]);
  assert.deepEqual(moveId([1, 2, 3], 9, 2, false), [1, 2, 3]);
  assert.deepEqual(moveId([1, 2, 3], 1, 9, true), [1, 2, 3]);
  assert.deepEqual(moveId(null, 1, 2, false), []);
});

// --- Feeds agrupados de YTS (docs/UI.md §14.5b) ---

const MOVIE = {
  guid: "m1",
  title: "Ciclos (2026)",
  published: 500,
  meta: { genres: ["Acción", "Drama"], rating: 7.4, runtime: "85", language: "English", mpa_rating: "R" },
  versions: [
    { guid: "v4k", quality: "2160p", source: "WEB", codec: "x265", bit_depth: 10, audio: "EAC3", size: 20_000_000_000, seeders: 900, leechers: 10, published: 400 },
    { guid: "v1080", quality: "1080p", source: "BluRay", codec: "x264", size: 8_000_000_000, seeders: 40, leechers: 5, published: 490 },
    { guid: "v720", quality: "720p", source: "BluRay", codec: "x264", size: 3_000_000_000, seeders: 120, leechers: 3, published: 480 },
  ],
};

test("recommendedVersion prefiere la mejor calidad sin pasar de 1080p y, ahí, más semillas", () => {
  assert.equal(recommendedVersion(MOVIE.versions).guid, "v1080");

  const tie = [
    { guid: "a", quality: "1080p", seeders: 10 },
    { guid: "b", quality: "1080p", seeders: 55 },
    { guid: "c", quality: "720p", seeders: 90 },
  ];
  assert.equal(recommendedVersion(tie).guid, "b");
});

test("recommendedVersion cae a más semillas si no hay ninguna ≤ 1080p", () => {
  const versions = [
    { guid: "a", quality: "2160p", seeders: 5 },
    { guid: "b", quality: "2160p", seeders: 70 },
    { guid: "c", quality: "2160p", seeders: 20 },
  ];
  assert.equal(recommendedVersion(versions).guid, "b");
  assert.equal(recommendedVersion([]), null);
  assert.equal(recommendedVersion(undefined), null);
});

test("visibleVersions recorta a las calidades elegidas y no toca lo que no tiene versiones", () => {
  assert.equal(visibleVersions(MOVIE, { resolutions: ["720p"] }).length, 1);
  assert.equal(visibleVersions(MOVIE, { resolutions: ["720p"] })[0].guid, "v720");
  assert.equal(visibleVersions(MOVIE, {}).length, 3);
  assert.deepEqual(visibleVersions({ guid: "x", meta: {} }, { resolutions: ["720p"] }), []);
});

test("filterItems filtra películas por la calidad de sus versiones", () => {
  const items = [MOVIE, { guid: "x", title: "Otra (2020)", meta: {} }];
  assert.deepEqual(filterItems(items, { resolutions: ["1080p"] }).map((i) => i.guid), ["m1"]);
  assert.deepEqual(filterItems(items, { resolutions: ["480p"] }), []);
});

test("filterItems y filterFacets trabajan con géneros en feeds agrupados", () => {
  const items = [MOVIE, { guid: "x", title: "Otra (2020)", meta: { genres: ["Comedia"] } }];
  assert.deepEqual(filterItems(items, { genres: ["Drama"] }).map((i) => i.guid), ["m1"]);
  assert.deepEqual(filterItems(items, { genres: ["Terror"] }), []);

  const facets = filterFacets(items);
  assert.deepEqual(facets.genres, [
    { value: "Acción", count: 1 },
    { value: "Drama", count: 1 },
    { value: "Comedia", count: 1 },
  ]);
  assert.deepEqual(facets.resolutions, [
    { value: "2160p", count: 1 },
    { value: "1080p", count: 1 },
    { value: "720p", count: 1 },
  ]);
});

test("sortItems usa el máximo de las versiones en tamaño y semillas", () => {
  const items = [
    { guid: "a", versions: [{ size: 100 }, { size: 900 }] },
    { guid: "b", meta: { size: 500 } },
  ];
  assert.deepEqual(sortItems(items, "size", "desc").map((i) => i.guid), ["a", "b"]);
  assert.deepEqual(sortItems(items, "size", "asc").map((i) => i.guid), ["b", "a"]);

  const seeds = [
    { guid: "a", versions: [{ seeders: 2 }, { seeders: 300 }] },
    { guid: "b", versions: [{ seeders: 50 }] },
  ];
  assert.deepEqual(sortItems(seeds, "seeders", "desc").map((i) => i.guid), ["a", "b"]);
});

test("vista agrupada de YTS con versión recomendada y descarga por guid de versión", () => {
  const html = rowHtml(MOVIE, { feedId: 7, now: NOW });
  assert.match(html, /class="rss-row rss-entry\b/);
  assert.match(html, /data-guid="m1"/);
  assert.match(html, /data-download="v1080"/);
  assert.match(html, /data-download="v4k"/);
  assert.match(html, /rss-version-quality/);
  // La recomendada (1080p) lleva el botón primario; la 2160p, no.
  assert.match(html, /btn btn-primary rss-download[^>]*data-download="v1080"/);
  assert.match(html, /btn btn-secondary rss-download[^>]*data-download="v4k"/);
});

test("un grupo con parte sin leer marca la ficha y conserva los guids pendientes", () => {
  const group = groupItems([
    { guid: "g1", title: "Serie (2024/S01E01)", read: true, meta: { imdb: "tt1234567" } },
    { guid: "g2", title: "Serie (2024/S01E02)", read: false, meta: { imdb: "tt1234567" } },
    { guid: "g3", title: "Serie (2024/S01E03)", read: false, meta: { imdb: "tt1234567" } },
  ]);
  const html = groupRowHtml(group[0], { feedId: 3, now: NOW });
  assert.match(html, /is-unread/);
  assert.match(html, /data-unread-guids="g3 g2"/);
  assert.match(html, /Sin leer\./);

  const allRead = groupItems([
    { guid: "g1", title: "Serie (2024/S01E01)", read: true, meta: { imdb: "tt1234567" } },
    { guid: "g2", title: "Serie (2024/S01E02)", read: true, meta: { imdb: "tt1234567" } },
  ]);
  assert.doesNotMatch(groupRowHtml(allRead[0], { feedId: 3, now: NOW }), /is-unread/);
});

test("moviesCounter describe películas y versiones", () => {
  assert.equal(moviesCounter(23, 200, 61), "23 de 200 películas · 61 versiones");
});

// --- Una carátula y una estructura para toda entrada (rssficha.md) ---

const IMAGE = "https://img.test/p.jpg";

test("synopsisLines: líneas enteras que caben, con 0 y decimales", () => {
  assert.equal(synopsisLines(0, 20), 0);
  assert.equal(synopsisLines(19, 20), 0);
  assert.equal(synopsisLines(20, 20), 1);
  assert.equal(synopsisLines(39.9, 20), 1);
  assert.equal(synopsisLines(40.5, 20), 2);
  assert.equal(synopsisLines(-40, 20), 0);
  assert.equal(synopsisLines(80, 0), 0);
  assert.equal(synopsisLines(undefined, 20), 0);
  assert.equal(synopsisLines(80, "20"), 4);
});

test("dataLineText: categoría · géneros (máx. 3) · duración · idioma, sin huecos", () => {
  assert.equal(
    dataLineText({ category: "Movies", genres: ["Drama", "Thriller"], runtime: 112 }),
    "Movies · Drama, Thriller · 1 h 52 min",
  );
  assert.equal(
    dataLineText({ genres: ["Drama"], runtime: 89, language: "fr" }, { category: false }),
    "Drama · 1 h 29 min · francés",
  );
  assert.equal(
    dataLineText({ category: "TV", genres: ["A", "B", "C", "D"], runtime: "45" }),
    "TV · A, B, C · 45 min",
  );
  assert.equal(dataLineText({}), "");
  assert.equal(dataLineText(null), "");
});

const entry = (item, options = {}) => rowHtml(item, { feedId: 1, now: NOW, ...options });

test("las tres clases de entrada comparten li.rss-entry, carátula, cabecera y hueco", () => {
  const suelto = entry({ guid: "s", title: "Suelta (2020)", meta: { image: IMAGE } });
  for (const html of [suelto, rowHtml(MOVIE, { feedId: 7, now: NOW })]) {
    assert.match(html, /class="rss-row rss-entry\b/);
    assert.match(html, /class="rss-poster/);
    assert.match(html, /class="rss-entry-head"/);
    assert.match(html, /class="rss-synopsis-slot"/);
  }
  const [group] = groupItems([EPISODES[0], EPISODES[2]]);
  const grouped = groupRowHtml(group, { feedId: 1, now: NOW });
  assert.match(grouped, /class="rss-row rss-entry rss-group"/);
  assert.match(grouped, /class="rss-entry-head"/);
  assert.match(grouped, /class="rss-synopsis-slot"/);
});

test("una línea por torrent: suelto 1, YTS una por versión y grupo una por torrent", () => {
  const one = entry({ guid: "s", title: "Suelta (2020)", meta: {} });
  assert.equal((one.match(/class="rss-line"/g) || []).length, 1);

  const movie = rowHtml(MOVIE, { feedId: 7, now: NOW });
  assert.equal((movie.match(/class="rss-line"/g) || []).length, MOVIE.versions.length);

  const [group] = groupItems([EPISODES[0], EPISODES[2], EPISODES[3]]);
  const grouped = groupRowHtml(group, { feedId: 1, now: NOW });
  assert.equal((grouped.match(/class="rss-line"/g) || []).length, 3);
});

test("el hueco de sinopsis lleva párrafo solo si hay sinopsis", () => {
  const sin = entry({ guid: "s", title: "Suelta (2020)", meta: {} });
  assert.match(sin, /class="rss-synopsis-slot"><\/div>/);
  assert.equal(sin.includes('<p class="rss-synopsis"'), false);

  const con = entry({ guid: "s", title: "Suelta (2020)", meta: { synopsis: "x".repeat(400) } });
  assert.match(con, /<p class="rss-synopsis" style="--rss-syn-lines:0" hidden data-toggle>x{400}<\/p>/);
});

test("la línea de datos de la cabecera va en orden y sin categoría en YTS", () => {
  const suelto = entry({
    guid: "s",
    title: "Suelta (2020)",
    meta: { category: "Movies", genres: ["Drama", "Thriller"], runtime: 112 },
  });
  assert.match(suelto, /class="rss-entry-data" title="Movies · Drama, Thriller · 1 h 52 min">Movies · Drama, Thriller · 1 h 52 min</);

  const noCategory = rowHtml(
    { ...MOVIE, meta: { ...MOVIE.meta, language: "fr" } },
    { feedId: 7, now: NOW },
  );
  assert.match(noCategory, /class="rss-entry-data" title="Acción, Drama · 1 h 25 min · francés">/);
  assert.equal(noCategory.includes("Movies"), false);
});

test("suelto sin imagen pinta el marcador de película", () => {
  const html = entry({ guid: "s", title: "Suelta (2020)", meta: { image: "" } });
  assert.match(html, /<span class="rss-poster"><span class="rss-poster-fallback">[\s\S]*#i-film[\s\S]*<\/span><\/span>/);
  assert.equal(html.includes("rss-poster-img"), false);
});

test("ya no quedan escalones de carátula ni posterFit", () => {
  const html = entry({ guid: "s", title: "Suelta (2020)", meta: { image: IMAGE, synopsis: "x" } });
  assert.doesNotMatch(html, /rss-pt-|rss-n-/);
  assert.equal("posterFit" in rsscardModule, false);
});

// --- Barra del feed (docs/UI.md §14.2) ---

test("intervalLabel traduce los minutos conocidos y deja el resto en minutos", () => {
  assert.equal(intervalLabel(15), "15 min");
  assert.equal(intervalLabel(60), "1 hora");
  assert.equal(intervalLabel(1440), "24 horas");
  assert.equal(intervalLabel(2880), "2 días");
  assert.equal(intervalLabel(10080), "1 semana");
  assert.equal(intervalLabel(90), "90 min");
});

test("intervalOptions añade el valor guardado que no está en la lista", () => {
  assert.equal(intervalOptions(1440).length, 9);
  const extra = intervalOptions(90);
  assert.equal(extra.length, 10);
  assert.deepEqual(
    extra.find((o) => o.value === 90),
    { value: 90, label: "90 min" },
  );
});

test("feedStatusText compone estado, siguiente comprobación, intervalo y últimas", () => {
  const now = NOW;
  const feed = {
    last_checked: now - 7200,
    enabled: true,
    next_check: now + 22 * 3600,
    interval_min: 1440,
    max_items: 200,
  };
  assert.equal(
    feedStatusText(feed, now),
    "Actualizado hace 2 h · siguiente en 22 h · cada 24 h · 200 por página",
  );
  assert.equal(
    feedStatusText({ last_checked: now - 7200, enabled: false }, now),
    "Actualizado hace 2 h · desactivado",
  );
  assert.equal(feedStatusText({ enabled: true }, now), "Sin leer todavía");
});

test("rowHtml escapa el texto y no pinta la URL del feed", () => {
  // `link` y `url` llevan la clave del tracker y no deben salir nunca (docs/API.md).
  const html = rowHtml(
    {
      guid: "g1",
      title: '<b>Foo</b> (2024) [1080p]',
      published: null,
      link: "https://tracker.test/rss/SECRETKEY",
      url: "https://tracker.test/rss/SECRETKEY",
      meta: { category: "<x>", resolution: "1080p", type: "Encode" },
    },
    { ruleName: "Re<g>la", feedId: 3 },
  );
  assert.equal(html.includes("<script>"), false);
  assert.equal(html.includes("<b>Foo"), false);
  assert.equal(html.includes("SECRETKEY"), false);
  assert.match(html, /&lt;b&gt;Foo&lt;\/b&gt;/);
  assert.match(html, /Regla: Re&lt;g&gt;la/);
  assert.match(html, /data-download="g1"/);
  assert.match(html, /data-feed="3"/);
});

test("rowHtml incluye el detalle solo con la fila abierta", () => {
  const item = { guid: "g", title: "X (2020)", meta: { synopsis: "Sinopsis única" } };
  const closed = rowHtml(item, { feedId: 1, now: NOW });
  assert.equal(closed.includes("rss-detail"), false);
  const open = rowHtml(item, { feedId: 1, now: NOW, expanded: true });
  assert.match(open, /class="rss-detail"/);
  assert.match(open, /Sinopsis única/);
});

test("rowHtml de YTS abierta deja el detalle tras las líneas, una sola vez", () => {
  const html = rowHtml(MOVIE, { feedId: 7, now: NOW, expanded: true });
  assert.equal((html.match(/class="rss-detail"/g) || []).length, 1);
  const lines = html.indexOf('class="rss-lines"');
  const detail = html.indexOf('class="rss-detail"');
  assert.ok(detail > lines, "el detalle va después de las líneas y la ficha crece");
});

test("rowHtml de YTS escapa el título y el aria-label de descarga", () => {
  const item = {
    guid: "g",
    title: "<b>Ciclos</b> (2026)",
    published: 500,
    meta: { genres: ["Acción"], rating: 7.4 },
    versions: [{ guid: 'v"1', quality: "1080p", source: "<img>", size: 1_000, seeders: 1 }],
  };
  const html = rowHtml(item, { feedId: 1, now: NOW });
  assert.equal(html.includes("<b>"), false);
  assert.equal(html.includes("<img>"), false);
  assert.match(html, /&lt;b&gt;Ciclos&lt;\/b&gt;/);
  assert.match(html, /aria-label="[^"]*&lt;img&gt;/);
  assert.match(html, /data-download="v&quot;1"/);
});

test("rowHtml con versions filtradas pinta solo esas versiones", () => {
  const html = rowHtml(MOVIE, { feedId: 1, now: NOW, versions: [MOVIE.versions[2]] });
  assert.match(html, /data-download="v720"/);
  assert.equal(html.includes('data-download="v1080"'), false);
  assert.equal(html.includes('data-download="v4k"'), false);
});

test("la cabecera de YTS lleva los géneros, la duración y el idioma en su línea de datos", () => {
  const html = rowHtml(MOVIE, { feedId: 1, now: NOW });
  assert.match(html, /class="rss-entry-data" title="Acción, Drama · 1 h 25 min · English">/);
  assert.equal(html.includes("rss-c-category"), false);
});

test("detailHtml muestra la duración con un número entero", () => {
  const html = detailHtml({ guid: "g", title: "X", meta: { runtime: 85 } });
  assert.match(html, /Duración/);
  assert.match(html, /1 h 25 min/);
});

test("rowHtml aplica splitTitle al nombre, el año y las etiquetas", () => {
  const html = rowHtml({ guid: "g", title: "Ciclos (2026/S05E06/1080P)", meta: {} });
  assert.match(html, /class="rss-name" title="Ciclos">Ciclos</);
  assert.match(html, /class="rss-year">\(2026\)</);
  assert.match(html, /class="rss-line-tag mono" title="S05E06 · 1080P">S05E06 · 1080P</);
});

test("el nombre recortado lleva el texto completo escapado en title", () => {
  const html = rowHtml(
    { guid: "g", title: 'A & B "x" (2026) [1080p]', meta: {} },
    { feedId: 1 },
  );
  assert.match(html, /class="rss-name" title="A &amp; B &quot;x&quot;">A &amp; B &quot;x&quot;<\/span>/);
});

test("la nota va justo detrás del año en la línea del título (docs/UI.md §14.3)", () => {
  const html = rowHtml(
    { guid: "g", title: "Ciclos (2026) [1080p]", meta: { rating: 7.4 } },
    { feedId: 1, now: NOW },
  );
  assert.match(
    html,
    /class="rss-year">\(2026\)<\/span><span class="rss-rating"><span class="sr-only">Nota: <\/span><span class="rss-star" aria-hidden="true">★<\/span> 7,4<\/span>/,
  );
  assert.equal(html.includes("rss-c-rating"), false);
});

test("la nota va detrás del año en la línea de película YTS", () => {
  const html = rowHtml(MOVIE, { feedId: 7, now: NOW });
  assert.match(
    html,
    /class="rss-year">\(2026\)<\/span><span class="rss-rating"><span class="sr-only">Nota: <\/span><span class="rss-star" aria-hidden="true">★<\/span> 7,4<\/span>/,
  );
  assert.equal(html.includes("rss-c-rating"), false);
});

test("la nota va detrás del año en la tarjeta móvil, con y sin versiones", () => {
  const normal = rowHtml({ guid: "g", title: "Ciclos (2026) [1080p]", meta: { rating: 7.4 } }, { feedId: 1, now: NOW });
  const normalMobile = normal.slice(normal.indexOf("rss-entry-mobile"));
  assert.match(normalMobile, /class="rss-card-title">[\s\S]*?\(2026\)<\/span><span class="rss-rating">/);
  assert.match(normalMobile, /★<\/span> 7,4<\/span>/);

  const movie = rowHtml(MOVIE, { feedId: 7, now: NOW });
  const movieMobile = movie.slice(movie.indexOf("rss-entry-mobile"));
  assert.match(movieMobile, /class="rss-card-title">[\s\S]*?\(2026\)<\/span><span class="rss-rating">/);
  assert.match(movieMobile, /★<\/span> 7,4<\/span>/);
});

test("sin nota no se pinta nada (ni guion) y ya no hay celda rss-c-rating", () => {
  const html = rowHtml({ guid: "g", title: "Ciclos (2026) [1080p]", meta: {} }, { feedId: 1, now: NOW });
  assert.equal(html.includes("rss-rating"), false);
  assert.equal(html.includes("rss-c-rating"), false);
  assert.equal(html.includes("★"), false);
});

test("detailHtml escapa y enlaza página, IMDb, TMDB y TVDB", () => {
  const html = detailHtml({
    guid: "g",
    title: "<script>x</script>",
    meta: {
      synopsis: "5 < 6",
      note: "<i>nota</i>",
      imdb_title: "Casanova 70",
      imdb_year: 1965,
      page: "https://tracker.test/t/1",
      imdb: "tt10982034",
      tmdb: { kind: "tv", id: 98177 },
      tvdb: 375903,
    },
  });
  assert.equal(html.includes("<script>"), false);
  assert.match(html, /&lt;script&gt;x&lt;\/script&gt;/);
  assert.match(html, /5 &lt; 6/);
  assert.match(html, /Casanova 70 \(1965\)/);
  assert.match(html, /href="https:\/\/www\.imdb\.com\/title\/tt10982034\/"/);
  assert.match(html, /href="https:\/\/www\.themoviedb\.org\/tv\/98177"/);
  assert.match(html, /href="https:\/\/www\.thetvdb\.com\/\?tab=series&amp;id=375903"/);
  assert.match(html, /rel="noopener noreferrer"/);
});

test("safeUrl y externalLinks siguen descartando lo que no es http(s)", () => {
  assert.equal(safeUrl("https://x.test/a"), "https://x.test/a");
  assert.equal(safeUrl("javascript:alert(1)"), "");
  assert.equal(safeUrl("/relativa"), "");
  assert.deepEqual(
    externalLinks({ page: "magnet:?xt=1", imdb: "x", tmdb: { kind: "tv" }, tvdb: -1 }),
    [],
  );
});

// --- Disparador de la ficha de película (docs/UI.md §14.7.1) ---

test("imdbCode solo acepta tt con 7 a 9 dígitos", () => {
  assert.equal(imdbCode("tt0111161"), "tt0111161");
  assert.equal(imdbCode("tt1234567"), "tt1234567");
  assert.equal(imdbCode("tt123456789"), "tt123456789");
  assert.equal(imdbCode("tt123456"), "");
  assert.equal(imdbCode("tt1234567890"), "");
  assert.equal(imdbCode("0111161"), "");
  assert.equal(imdbCode("tt01111a1"), "");
  assert.equal(imdbCode(null), "");
  assert.equal(imdbCode(undefined), "");
  assert.equal(imdbCode(123), "");
});

test("la cabecera no pinta línea de datos si no hay ningún dato", () => {
  assert.match(rowHtml(MOVIE, { feedId: 7, now: NOW }), /class="rss-entry-data"/);
  const bare = rowHtml({ ...MOVIE, meta: {}, published: undefined }, { feedId: 7, now: NOW });
  assert.equal(bare.includes('class="rss-entry-data"'), false);
  assert.match(bare, /class="rss-entry-head"/);
});

test("rowHtml con código válido marca el nombre y el botón «Ficha»", () => {
  const html = rowHtml(
    { guid: "g", title: "Cadena perpetua (1994) [1080p]", meta: { imdb: "tt0111161" } },
    { feedId: 1 },
  );
  assert.match(html, /<span class="rss-name film-trigger" data-imdb="tt0111161">Cadena perpetua</);
  assert.equal(/class="rss-name film-trigger"[^>]*title=/.test(html), false);
  assert.match(html, /class="icon-btn film-btn" data-imdb="tt0111161"/);
  assert.match(html, /aria-label="Ficha de Cadena perpetua"/);
  assert.match(html, /aria-haspopup="dialog"/);
  const open = html.match(/<button[^>]*class="row-open rss-title"[^>]*>/)[0];
  assert.match(open, /aria-describedby="film-hint"/);
  assert.equal(/\stitle=/.test(open), false);
});

test("la carátula con código IMDb lleva film-trigger y data-imdb y no es enfocable", () => {
  const html = rowHtml(
    { guid: "g", title: "Cadena perpetua (1994) [1080p]", meta: { imdb: "tt0111161", image: "https://img.test/p.jpg" } },
    { feedId: 1 },
  );
  assert.match(html, /<span class="rss-poster film-trigger" data-imdb="tt0111161">/);
  assert.equal(/<span class="rss-poster[^>]*tabindex/.test(html), false);
});

test("la carátula sin código IMDb no es disparador", () => {
  const html = rowHtml(
    { guid: "g", title: "Cadena perpetua (1994) [1080p]", meta: { image: "https://img.test/p.jpg" } },
    { feedId: 1 },
  );
  assert.match(html, /<span class="rss-poster">/);
  assert.equal(html.includes("data-imdb"), false);
});

test("la carátula del bloque YTS con IMDb también es disparador", () => {
  const item = {
    ...MOVIE,
    meta: { ...MOVIE.meta, imdb: "tt0111161", image: "https://img.test/p.jpg" },
  };
  const html = rowHtml(item, { feedId: 7, now: NOW });
  assert.match(html, /<span class="rss-poster film-trigger" data-imdb="tt0111161">/);
});

test("rowHtml sin código válido no pinta disparador ni botón y conserva el title", () => {
  const html = rowHtml(
    { guid: "g", title: "Cadena perpetua (1994) [1080p]", meta: { imdb: "tt123" } },
    { feedId: 1 },
  );
  assert.equal(html.includes("film-trigger"), false);
  assert.equal(html.includes("film-btn"), false);
  const open = html.match(/<button[^>]*class="row-open rss-title"[^>]*>/)[0];
  assert.equal(open.includes("aria-describedby"), false);
  assert.match(open, /title="Cadena perpetua \(1994\) \[1080p\]"/);
});

// --- Descarga rápida puntual (docs/UI.md §14.3.1) ---

test("quickPhase devuelve la fase vigente y borra la caducada", () => {
  const states = new Map();
  assert.equal(quickPhase(states, 7, "v1", 1000), "idle");
  states.set("7:v1", { phase: "added", until: 1000 + QUICK_DONE_MS });
  assert.equal(quickPhase(states, 7, "v1", 1000), "added");
  assert.equal(quickPhase(states, 7, "v1", 1000 + QUICK_DONE_MS), "idle");
  assert.equal(states.size, 0);
  states.set("7:loading", { phase: "loading", until: null });
  assert.equal(quickPhase(states, 7, "loading", 1e12), "loading");
  assert.equal(QUICK_ERROR_MS, 8000);
});

test("downloadName saca el nombre limpio del elemento y el de su versión", () => {
  const items = [
    { guid: "m1", title: "Ciclos (2026)", versions: [{ guid: "v1", quality: "1080p", source: "BluRay" }] },
  ];
  assert.equal(downloadName(items, "m1"), "Ciclos");
  assert.equal(downloadName(items, "v1"), "Ciclos 1080p BluRay");
  assert.equal(downloadName(items, "nada"), "");
  assert.equal(downloadName(undefined, "x"), "");
});

test("rowHtml en modo rápido usa i-bolt y el nombre accesible", () => {
  const html = rowHtml(
    { guid: "g1", title: "Cadena perpetua (1994) [1080p]", meta: {} },
    { feedId: 4, quick: true, quickStates: new Map() },
  );
  assert.match(html, /class="[^"]*rss-quick[^"]*" data-download="g1"/);
  assert.match(html, /aria-label="Descargar ya como puntual: Cadena perpetua"/);
  assert.match(html, /title="Descarga rápida: se añade como puntual sin abrir el diálogo"/);
  assert.match(html, /#i-bolt/);
});

test("rowHtml en modo rápido pinta cada estado con aria-disabled en vez de disabled", () => {
  const item = { guid: "g1", title: "Ciclos (2026)", meta: {} };
  const states = new Map([["4:g1", { phase: "loading", until: null }]]);
  const loading = rowHtml(item, { feedId: 4, quick: true, quickStates: states });
  assert.match(loading, /aria-busy="true"/);
  assert.match(loading, /aria-disabled="true"/);
  assert.match(loading, /#i-spinner/);
  assert.equal(loading.includes(" disabled"), false);

  states.set("4:g1", { phase: "added", until: Date.now() + QUICK_DONE_MS });
  const added = rowHtml(item, { feedId: 4, quick: true, quickStates: states });
  assert.match(added, /is-added/);
  assert.match(added, /<span>Añadido<\/span>/);
  assert.match(added, /#i-check/);
  assert.match(added, /aria-label="Añadido como puntual: Ciclos"/);
  assert.match(added, /aria-disabled="true"/);

  states.set("4:g1", { phase: "merged", until: Date.now() + QUICK_DONE_MS });
  const merged = rowHtml(item, { feedId: 4, quick: true, quickStates: states });
  assert.match(merged, /is-merged/);
  assert.match(merged, /<span>Ya estaba<\/span>/);
  assert.match(merged, /aria-label="Ya estaba en la lista: Ciclos"/);
  assert.match(merged, /aria-disabled="true"/);

  states.set("4:g1", { phase: "error", until: Date.now() + QUICK_ERROR_MS });
  const error = rowHtml(item, { feedId: 4, quick: true, quickStates: states });
  assert.match(error, /is-error/);
  assert.match(error, /<span>Reintentar<\/span>/);
  assert.match(error, /aria-label="Reintentar descarga de Ciclos"/);
  assert.equal(error.includes('aria-disabled="true"'), false);
});

test("las versiones YTS en modo rápido usan su guid y la recomendada conserva el primario", () => {
  const html = rowHtml(MOVIE, { feedId: 7, now: NOW, quick: true, quickStates: new Map() });
  assert.match(html, /btn btn-primary rss-download[^>]*data-download="v1080"/);
  assert.match(html, /aria-label="Descargar ya como puntual: Ciclos 1080p BluRay"/);
  assert.match(html, /aria-label="Descargar ya como puntual: Ciclos 720p BluRay"/);
  assert.match(html, /#i-bolt/);
});

test("quickButtonParts describe cada fase sin tocar el DOM", () => {
  const idle = quickButtonParts("Ciclos", "idle");
  assert.equal(idle.disabled, false);
  assert.equal(idle.busy, false);
  assert.match(idle.html, /#i-bolt/);
  assert.equal(idle.title, "Descarga rápida: se añade como puntual sin abrir el diálogo");

  const loading = quickButtonParts("Ciclos", "loading");
  assert.equal(loading.disabled, true);
  assert.equal(loading.busy, true);
  assert.match(loading.html, /#i-spinner/);
  assert.equal(loading.label, "Añadiendo Ciclos…");

  for (const phase of ["added", "merged"]) {
    const parts = quickButtonParts("Ciclos", phase);
    assert.equal(parts.disabled, true, `${phase} debe llevar aria-disabled`);
    assert.equal(parts.busy, false);
  }
  const error = quickButtonParts("Ciclos", "error");
  assert.equal(error.disabled, false, "el error debe poder repetirse");
  assert.equal(error.label, "Reintentar descarga de Ciclos");
});

test("quickOutcome decide fase y toast; lo desconocido es error", () => {
  const added = quickOutcome({ status: "added", name: "Ciclos" }, { name: "Otro" });
  assert.equal(added.phase, "added");
  assert.deepEqual(added.toast, { level: "success", title: "Añadido como puntual", message: "Ciclos" });

  const merged = quickOutcome({ status: "merged", name: "Ciclos" }, null);
  assert.equal(merged.phase, "merged");
  assert.equal(merged.toast.level, "info");
  assert.equal(merged.toast.title, "Ya estaba en la lista");
  assert.match(merged.toast.message, /Ciclos: se le añadieron los trackers nuevos\./);

  const error = quickOutcome({ status: "error", name: "Ciclos", message: "sin espacio" }, null);
  assert.equal(error.phase, "error");
  assert.deepEqual(error.toast, { level: "error", title: "No se pudo añadir", message: "Ciclos: sin espacio" });

  // status desconocido o ausente: nunca «added», y el mensaje dice qué falló.
  const unknown = quickOutcome({ status: "raro", name: "Ciclos" }, null);
  assert.equal(unknown.phase, "error");
  assert.match(unknown.toast.message, /Ciclos: el servidor respondió «raro»/);
  const empty = quickOutcome(undefined, { name: "Ciclos" });
  assert.equal(empty.phase, "error");
  assert.equal(empty.toast.message, "Ciclos: el servidor no devolvió resultado");
  const unnamed = quickOutcome({ status: "error", message: "fallo" }, null);
  assert.equal(unnamed.phase, "error");
  assert.equal(unnamed.toast.message, "fallo");
  assert.equal(unnamed.toast.message.includes("undefined"), false);
});

// --- Idiomas del feed (docs/UI.md §14.2, §14.5b) ---

test("languageKey normaliza, aplica alias y deja sin idioma xx o vacío", () => {
  assert.equal(languageKey("TR"), "tr");
  assert.equal(languageKey("  en "), "en");
  assert.equal(languageKey("cn"), "zh");
  assert.equal(languageKey("spa"), "es");
  assert.equal(languageKey("xx"), null);
  assert.equal(languageKey(""), null);
  assert.equal(languageKey("   "), null);
  assert.equal(languageKey(null), null);
  assert.equal(languageKey(undefined), null);
  assert.equal(languageKey(42), null);
});

test("languageToken agrupa los códigos de la India y devuelve la clave en el resto", () => {
  assert.ok(INDIA_LANGUAGES.includes("hi"));
  assert.ok(INDIA_LANGUAGES.includes("te"));
  assert.ok(INDIA_LANGUAGES.includes("ta"));
  assert.ok(INDIA_LANGUAGES.includes("ml"));
  assert.ok(INDIA_LANGUAGES.includes("kn"));
  assert.ok(INDIA_LANGUAGES.includes("mr"));
  assert.ok(INDIA_LANGUAGES.includes("pa"));
  assert.equal(INDIA_LANGUAGES.includes("tr"), false);
  assert.equal(languageToken("hi"), "@india");
  assert.equal(languageToken("HI"), "@india");
  assert.equal(languageToken("cn"), "zh");
  assert.equal(languageToken("tr"), "tr");
  assert.equal(languageToken("xx"), null);
  assert.equal(languageToken(null), null);
});

test("languageLabel traduce a castellano con mayúscula y @india es India", () => {
  assert.equal(languageLabel("@india"), "India");
  assert.equal(languageLabel("tr"), "Turco");
  assert.equal(languageLabel("en"), "Inglés");
  assert.equal(languageLabel("es"), "Español");
  assert.equal(languageLabel(""), "");
});

test("isHiddenLanguage distingue el grupo India, el código suelto y el elemento sin idioma", () => {
  const hindi = { guid: "a", meta: { language: "hi" } };
  const turco = { guid: "b", meta: { language: "tr" } };
  const sinIdioma = { guid: "c", meta: {} };
  assert.equal(isHiddenLanguage(hindi, ["@india"]), true);
  assert.equal(isHiddenLanguage(hindi, ["hi"]), true);
  assert.equal(isHiddenLanguage(hindi, ["te"]), false);
  assert.equal(isHiddenLanguage(turco, ["@india"]), false);
  assert.equal(isHiddenLanguage(turco, ["tr"]), true);
  assert.equal(isHiddenLanguage(sinIdioma, ["@india"]), false);
  assert.equal(isHiddenLanguage({ meta: { language: "cn" } }, ["zh"]), true);
});

test("filterItems cruza idioma con los demás grupos y quita los ocultos primero", () => {
  const items = [
    { guid: "tr", meta: { language: "tr", category: "Movies" } },
    { guid: "en", meta: { language: "en", category: "Movies" } },
    { guid: "hi", meta: { language: "hi", category: "Movies" } },
    { guid: "te", meta: { language: "te", category: "TV" } },
    { guid: "nada", meta: { category: "Movies" } },
  ];
  assert.deepEqual(filterItems(items, { languages: ["tr", "en"] }).map((i) => i.guid), ["tr", "en"]);
  assert.deepEqual(filterItems(items, { languages: ["@india"] }).map((i) => i.guid), ["hi", "te"]);
  assert.deepEqual(
    filterItems(items, { languages: ["@india"], categories: ["Movies"] }).map((i) => i.guid),
    ["hi"],
  );
  assert.deepEqual(
    filterItems(items, { languages: ["tr"], hiddenLanguages: ["@india"] }).map((i) => i.guid),
    ["tr"],
  );
  assert.deepEqual(
    filterItems(items, { hiddenLanguages: ["@india"] }).map((i) => i.guid),
    ["tr", "en", "nada"],
  );
});

test("filterFacets lista idiomas por recuento, con sus códigos, y cuenta los ocultos", () => {
  const items = [
    { guid: "1", meta: { language: "tr", category: "Movies", resolution: "1080p", genres: ["Drama"] } },
    { guid: "2", meta: { language: "tr", category: "Movies", resolution: "1080p", genres: ["Drama"] } },
    { guid: "3", meta: { language: "hi", category: "TV", resolution: "720p", genres: ["Comedia"] } },
    { guid: "4", meta: { language: "te", category: "Movies", resolution: "720p", genres: ["Drama"] } },
    { guid: "5", meta: { language: "en", category: "TV", resolution: "1080p", genres: ["Comedia"] } },
    { guid: "6", meta: { category: "Movies", resolution: "1080p", genres: ["Drama"] } },
  ];
  const facets = filterFacets(items, ["@india"]);
  assert.equal(facets.hiddenCount, 2);
  assert.deepEqual(facets.languages, [
    { value: "tr", count: 2, codes: ["tr"] },
    { value: "en", count: 1, codes: ["en"] },
  ]);
  assert.deepEqual(facets.categories, [
    { value: "Movies", count: 3 },
    { value: "TV", count: 1 },
  ]);
  assert.deepEqual(facets.genres, [
    { value: "Drama", count: 3 },
    { value: "Comedia", count: 1 },
  ]);
  assert.deepEqual(facets.resolutions, [{ value: "1080p", count: 4 }]);
});

test("filterFacets agrupa las lenguas indias en @india y conserva los códigos presentes", () => {
  const facets = filterFacets([
    { meta: { language: "hi" } },
    { meta: { language: "ta" } },
    { meta: { language: "ml" } },
    { meta: { language: "tr" } },
  ]);
  assert.equal(facets.hiddenCount, 0);
  assert.deepEqual(facets.languages, [
    { value: "@india", count: 3, codes: ["hi", "ta", "ml"] },
    { value: "tr", count: 1, codes: ["tr"] },
  ]);
});

test("hiddenCountText escribe el recuento con singular y plural", () => {
  assert.equal(hiddenCountText(0), "");
  assert.equal(hiddenCountText(1), "1 oculta por idioma");
  assert.equal(hiddenCountText(18), "18 ocultas por idioma");
});

// --- Grupos de torrents de la misma serie o película (rssgrupos.md) ---

test("groupKey usa IMDb, luego nombre y año, y el guid si no hay nombre", () => {
  assert.equal(
    groupKey({ guid: "a", title: "Ciclos (2026/S05E06)", meta: { imdb: "tt1000001" } }),
    "imdb:tt1000001",
  );
  assert.equal(groupKey({ guid: "b", title: "Ciclos (2026/S05E06)", meta: {} }), "name:ciclos|2026");
  assert.equal(groupKey({ guid: "c", title: "  Sicario  (2015/WEB-DL)", meta: {} }), "name:sicario|2015");
  assert.equal(groupKey({ guid: "d", title: "", meta: {} }), "guid:d");
  // IMDb inválido: cae al nombre y año.
  assert.equal(groupKey({ guid: "e", title: "Ciclos (2026)", meta: { imdb: "tt123" } }), "name:ciclos|2026");
});

test("episodeTag traduce temporadas y episodios y une varios con « · »", () => {
  assert.equal(episodeTag(["S05E06", "MHD", "1080P"]), "T5 E06");
  assert.equal(episodeTag(["S01"]), "T1");
  assert.equal(episodeTag(["S01", "S02"]), "T1 · T2");
  assert.equal(episodeTag(["S01E01-E03"]), "T1 E01-E03");
  assert.equal(episodeTag(["s5e6"]), "T5 E6");
  assert.equal(episodeTag(["MHD", "1080P"]), "");
  assert.equal(episodeTag([]), "");
  assert.equal(episodeTag(null), "");
});

test("seasonEpisode lee la primera etiqueta de temporada", () => {
  assert.deepEqual(seasonEpisode(["S05E06", "S04E01"]), { season: 5, episode: 6 });
  assert.deepEqual(seasonEpisode(["MHD", "S01"]), { season: 1, episode: null });
  assert.deepEqual(seasonEpisode(["WEB-DL"]), { season: null, episode: null });
  assert.deepEqual(seasonEpisode(null), { season: null, episode: null });
});

const EPISODES = [
  {
    guid: "c7",
    title: "Ciclos (2026/S05E07/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/SUB)",
    published: 1070,
    meta: { imdb: "tt1000001", category: "TV", rating: 7.4 },
  },
  {
    guid: "movie",
    title: "The History of Sound (2025/WEB-DL/1080P/X264/ESP)",
    published: 1060,
    meta: { imdb: "tt2000002", category: "Movies" },
  },
  {
    guid: "c6",
    title: "Ciclos (2026/S05E06/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/SUB)",
    published: 1050,
    meta: { imdb: "tt1000001", category: "TV", rating: 7.4 },
  },
  {
    guid: "c5",
    title: "Ciclos (2026/S05E05/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/SUB)",
    published: 1040,
    meta: { imdb: "tt1000001", category: "TV", rating: 7.4 },
  },
];

test("groupItems junta los episodios separados en el orden del primer elemento", () => {
  const groups = groupItems(EPISODES);
  assert.equal(groups.length, 2);
  assert.equal(groups[0].key, "imdb:tt1000001");
  assert.deepEqual(groups[0].items.map((i) => i.guid), ["c7", "c6", "c5"]);
  assert.equal(groups[1].key, "imdb:tt2000002");
  assert.deepEqual(groups[1].items.map((i) => i.guid), ["movie"]);
});

test("groupItems ordena temporada y episodio descendentes, temporada completa antes", () => {
  const items = [
    { guid: "s1e1", title: "Serie (2020/S01E01)" },
    { guid: "s2", title: "Serie (2020/S02)" },
    { guid: "s2e3", title: "Serie (2020/S02E03)" },
    { guid: "s2e1", title: "Serie (2020/S02E01)" },
    { guid: "s1", title: "Serie (2020/S01)" },
  ];
  const [group] = groupItems(items);
  assert.deepEqual(group.items.map((i) => i.guid), ["s2", "s2e3", "s2e1", "s1", "s1e1"]);
});

test("dos versiones de la misma película con el mismo IMDb se agrupan; otra película no", () => {
  const items = [
    { guid: "bdrip", title: "The History of Sound (2025/BDRIP/1080P/X264/ESP)", meta: { imdb: "tt2000002" } },
    { guid: "otra", title: "Otra película (2024/WEB-DL/1080P)", meta: { imdb: "tt3000003" } },
    { guid: "bdremux", title: "The History of Sound (2025/BDREMUX/2160P/X265/ESP)", meta: { imdb: "tt2000002" } },
  ];
  const groups = groupItems(items);
  assert.deepEqual(
    groups.map((g) => g.items.map((i) => i.guid)),
    [["bdrip", "bdremux"], ["otra"]],
  );
});

test("filtrar y ordenar siguen funcionando antes de agrupar; un grupo de uno es fila normal", () => {
  const filtered = filterItems(EPISODES, { query: "ciclos", minRating: 7 });
  const sorted = sortItems(filtered, "published", "desc");
  const [group] = groupItems(sorted);
  assert.deepEqual(group.items.map((i) => i.guid), ["c7", "c6", "c5"]);

  const one = groupItems(filterItems(EPISODES, { query: "history" }));
  assert.equal(one.length, 1);
  assert.equal(one[0].items.length, 1);
  const html = rowHtml(one[0].items[0], { feedId: 1, now: NOW });
  assert.match(html, /class="rss-row rss-entry\b/);
  assert.equal(html.includes("rss-group"), false);
});

test("un grupo se pinta con una cabecera y una línea por torrent, con Descargar, rápida y Más", () => {
  const groups = groupItems(EPISODES);
  const html = groupRowHtml(groups[0], {
    feedId: 4,
    now: NOW,
    quick: true,
    quickStates: new Map(),
    expandedOf: (item) => item.guid === "c6",
  });
  assert.match(html, /class="rss-row rss-entry rss-group\b/);
  // La copia de escritorio va del póster (fuera de la tarjeta móvil) en adelante.
  const desktop = html.slice(html.lastIndexOf('class="rss-poster'));
  // Una carátula y una cabecera con una sola línea de título.
  assert.equal((desktop.match(/class="rss-poster/g) || []).length, 1);
  const header = desktop.slice(desktop.indexOf("rss-entry-head"), desktop.indexOf("rss-lines"));
  assert.equal((header.match(/class="rss-title-line"/g) || []).length, 1);
  // Una línea por torrent, con los episodios en orden descendente.
  assert.equal((desktop.match(/class="rss-line"/g) || []).length, 3);
  const e7 = desktop.indexOf("T5 E07");
  const e6 = desktop.indexOf("T5 E06");
  const e5 = desktop.indexOf("T5 E05");
  assert.ok(e7 > -1 && e7 < e6 && e6 < e5);
  // Cada torrent descarga y despliega su propio detalle.
  for (const guid of ["c7", "c6", "c5"]) {
    assert.match(desktop, new RegExp(`data-download="${guid}"`));
    assert.match(desktop, new RegExp(`data-guid="${guid}"`));
  }
  assert.match(desktop, /class="[^"]*rss-quick[^"]*" data-download="c7"/);
  assert.equal((desktop.match(/data-toggle/g) || []).length, 3);
  assert.equal((desktop.match(/class="rss-detail"/g) || []).length, 1);
  // La copia móvil también lleva el guid de cada torrent en su línea.
  const mobile = html.slice(0, html.lastIndexOf('class="rss-poster'));
  for (const guid of ["c7", "c6", "c5"]) {
    assert.match(mobile, new RegExp(`rss-group-mobile-item" data-guid="${guid}"`));
  }
  assert.equal((mobile.match(/data-toggle/g) || []).length, 3);
});

test("la línea del torrent separa episodio y etiquetas propias, con el texto completo en title", () => {
  const [group] = groupItems([EPISODES[0], EPISODES[2]]);
  const html = groupRowHtml(group, { feedId: 1, now: NOW });
  const desktop = html.slice(html.indexOf("rss-entry-main"));
  assert.match(desktop, /class="rss-episode">T5 E07</);
  assert.match(desktop, /class="rss-line-tag mono" title="MHD · 1080P · X265 · 10BIT · ESP · EAC3 5\.1 · SUB"/);
  assert.equal(desktop.includes("S05E07"), false);
});

test("la regla se marca en la línea del torrent, no en la cabecera", () => {
  const items = [
    { ...EPISODES[0], matched_rule: "r1" },
    { ...EPISODES[2], matched_rule: "r1" },
  ];
  const [group] = groupItems(items);
  const html = groupRowHtml(group, { feedId: 1, now: NOW, ruleNameOf: (id) => (id === "r1" ? "x265" : "") });
  const desktop = html.slice(html.indexOf("rss-entry-main"));
  const header = desktop.slice(desktop.indexOf("rss-entry-head"), desktop.indexOf("rss-lines"));
  assert.equal(header.includes("Regla:"), false);
  assert.equal((desktop.match(/Regla: x265/g) || []).length, 2);
});
