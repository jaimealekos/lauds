// Pruebas de la lógica pura del catálogo YTS (ytscat.js, docs/UI.md §14.8).
// Sin DOM y sin red.

import { test } from "node:test";
import assert from "node:assert/strict";

import {
  QUALITIES,
  GENRES,
  SORTS,
  MAX_QUERY_LEN,
  MAX_PAGE,
  MAX_RATING,
  SKELETON_BLOCKS,
  SEARCH_DEBOUNCE_MS,
  CATALOG_TIMEOUT_MS,
  DEFAULTS,
  genreLabel,
  readFilters,
  needsCorrection,
  filtersQuery,
  hashFor,
  hasFilters,
  filterCount,
  pageCount,
  isCapped,
  clampPage,
  pagerPage,
  searchTarget,
  catalogStatus,
  historyAction,
  navigation,
  retryActionFor,
  sortVersions,
  catalogVersions,
  filterBarHtml,
  catalogHeadHtml,
  summaryHtml,
  resultsLineHtml,
  bottomPagerHtml,
  emptyStateHtml,
  movieBlockHtml,
  skeletonHtml,
} from "../../orxata/static/js/ytscat.js";
import { mpaBadge } from "../../orxata/static/js/rsscard.js";

test("constantes copiadas del servidor", () => {
  assert.deepEqual(QUALITIES, ["all", "720p", "1080p", "2160p", "3D"]);
  assert.equal(GENRES.length, 23);
  assert.equal(GENRES[0], "all");
  assert.deepEqual(SORTS, ["date_added", "rating", "seeds", "year", "title"]);
  assert.equal(MAX_QUERY_LEN, 100);
  assert.equal(MAX_PAGE, 500);
  assert.equal(MAX_RATING, 9);
  assert.equal(SKELETON_BLOCKS, 6);
  assert.equal(SEARCH_DEBOUNCE_MS, 400);
  assert.equal(CATALOG_TIMEOUT_MS, 20000);
  assert.deepEqual(DEFAULTS, { q: "", quality: "all", genre: "all", min_rating: 0, sort: "date_added", page: 1 });
});

test("genreLabel traduce los géneros de YTS y deja el resto", () => {
  assert.equal(genreLabel("Action"), "Acción");
  assert.equal(genreLabel("Film-Noir"), "Cine negro");
  assert.equal(genreLabel("Sci-Fi"), "Ciencia ficción");
  assert.equal(genreLabel("Drama"), "Drama");
  assert.equal(genreLabel("Acción"), "Acción");
  assert.equal(genreLabel(""), "");
  assert.equal(genreLabel(null), "");
});

test("mpaBadge oculta lo que no aporta", () => {
  assert.equal(mpaBadge("PG-13"), "PG-13");
  assert.equal(mpaBadge(" R "), "R");
  for (const hidden of ["", "NR", "Not Rated", "Unrated", "nr"]) {
    assert.equal(mpaBadge(hidden), "");
  }
});

test("readFilters normaliza y corrige sin lanzar", () => {
  assert.deepEqual(readFilters({}), DEFAULTS);
  assert.deepEqual(readFilters(""), DEFAULTS);
  assert.deepEqual(readFilters(new URLSearchParams()), DEFAULTS);
  const bad = readFilters({
    q: "  ",
    quality: "4K",
    genre: "Terror",
    min_rating: "10",
    sort: "x",
    page: "0",
  });
  assert.deepEqual(bad, DEFAULTS);
  assert.deepEqual(readFilters({ min_rating: "7", quality: "1080p", sort: "title", page: "3" }), {
    q: "",
    quality: "1080p",
    genre: "all",
    min_rating: 7,
    sort: "title",
    page: 3,
  });
});

test("readFilters recorta la búsqueda y topa la página", () => {
  assert.equal(readFilters({ q: "x".repeat(120) }).q.length, 100);
  assert.equal(readFilters({ page: "501" }).page, 500);
  assert.equal(readFilters({ page: "-1" }).page, 1);
  assert.equal(readFilters({ page: "abc" }).page, 1);
  assert.equal(readFilters({ min_rating: "9" }).min_rating, 9);
});

test("needsCorrection detecta solo lo que hay que corregir", () => {
  assert.equal(needsCorrection({ quality: "1080p", page: "2" }), false);
  assert.equal(needsCorrection({ quality: "4K" }), true);
  assert.equal(needsCorrection({ page: "900" }), true);
  assert.equal(needsCorrection({ q: "" }), false);
});

test("filtersQuery solo escribe los valores no por defecto, en orden", () => {
  assert.equal(filtersQuery(DEFAULTS), "");
  const query = filtersQuery({ q: "the matrix", quality: "1080p", genre: "Sci-Fi", min_rating: 7, sort: "rating", page: 2 });
  assert.equal(query, "q=the+matrix&quality=1080p&genre=Sci-Fi&min_rating=7&sort=rating&page=2");
  assert.equal(filtersQuery({ page: 1, quality: "all" }), "");
  assert.equal(hashFor(DEFAULTS), "#/rss/yts");
  assert.equal(hashFor({ q: "matrix", page: 2 }), "#/rss/yts?q=matrix&page=2");
});

test("hasFilters y filterCount siguen el contrato", () => {
  assert.equal(hasFilters(DEFAULTS), false);
  assert.equal(hasFilters({ sort: "rating" }), false, "el orden solo no cuenta como filtro");
  assert.equal(hasFilters({ q: "x" }), true);
  assert.equal(hasFilters({ min_rating: 5 }), true);
  assert.equal(filterCount(DEFAULTS), 0);
  assert.equal(filterCount({ q: "x", quality: "1080p", genre: "Drama", min_rating: 7, sort: "rating" }), 4);
});

test("pageCount topa a 500 páginas y cuenta bien", () => {
  assert.equal(pageCount(0), 0);
  assert.equal(pageCount(1), 1);
  assert.equal(pageCount(20), 1);
  assert.equal(pageCount(21), 2);
  assert.equal(pageCount(1234), 62);
  assert.equal(pageCount(10000), 500);
  assert.equal(pageCount(10001), 500);
  assert.equal(isCapped(10000), false);
  assert.equal(isCapped(10001), true);
});

test("clampPage acota a [1, maxPage] sin maxPage conocido", () => {
  assert.equal(clampPage(0, 62), 1);
  assert.equal(clampPage(63, 62), 62);
  assert.equal(clampPage(2, 62), 2);
  assert.equal(clampPage(2, 0), 2);
  assert.equal(clampPage(2, undefined), 2);
  assert.equal(clampPage("x", 62), 1);
});

test("pagerPage muestra la página pedida mientras carga y luego la acota", () => {
  assert.equal(pagerPage("loading", 90, 62), 90);
  assert.equal(pagerPage("loaded", 90, 62), 62);
  assert.equal(pagerPage("outofrange", 90, 62), 62);
  assert.equal(pagerPage("loading", 2, 62), 2);
});

test("searchTarget solo devuelve texto si cambia de verdad", () => {
  assert.equal(searchTarget("", "matrix"), "matrix");
  assert.equal(searchTarget("matrix", "matrix"), null);
  assert.equal(searchTarget("matrix", "  matrix  "), null);
  assert.equal(searchTarget("matrix", ""), "");
  assert.equal(searchTarget("", ""), null);
});

test("catalogStatus decide el estado a pintar (14.8.5)", () => {
  assert.equal(catalogStatus({ loading: true }), "loading");
  assert.equal(catalogStatus({ error: "timeout" }), "timeout");
  assert.equal(catalogStatus({ movieCount: 0, filtered: false }), "empty");
  assert.equal(catalogStatus({ movieCount: 0, filtered: true }), "noresults");
  assert.equal(catalogStatus({ movieCount: 1234, itemsCount: 0, page: 90, maxPage: 62 }), "outofrange");
  assert.equal(catalogStatus({ movieCount: 1234, itemsCount: 20, page: 2, maxPage: 62 }), "loaded");
});

test("historyAction marca push o replace por motivo (14.8.1)", () => {
  assert.equal(historyAction("correction"), "replace");
  assert.equal(historyAction("searchNext"), "replace");
  assert.equal(historyAction("reset"), "replace");
  assert.equal(historyAction("filter"), "push");
  assert.equal(historyAction("page"), "push");
  assert.equal(historyAction("searchFirst"), "push");
  assert.equal(historyAction("cualquiera"), "push");
});

test("navigation devuelve el hash y el modo de historial del cambio (14.8.1)", () => {
  assert.deepEqual(navigation(DEFAULTS, { ...DEFAULTS, quality: "1080p", page: 1 }, "filter"), {
    hash: "#/rss/yts?quality=1080p",
    history: "push",
  });
  assert.deepEqual(navigation({ ...DEFAULTS, q: "a" }, { ...DEFAULTS, q: "ab" }, "searchNext").history, "replace");
  assert.deepEqual(navigation({ ...DEFAULTS, q: "matrix" }, DEFAULTS, "correction"), {
    hash: "#/rss/yts",
    history: "replace",
  });
  assert.deepEqual(navigation(DEFAULTS, DEFAULTS, "filter").history, "none");
});

test("retryActionFor solo ofrece repetir la búsqueda al catálogo con 404 (14.8.3)", () => {
  assert.deepEqual(retryActionFor("yts", 404), { label: "Volver a buscar" });
  assert.equal(retryActionFor(7, 404), null);
  assert.equal(retryActionFor("yts", 502), null);
  assert.equal(retryActionFor("yts", undefined), null);
});

test("el segmentado de calidad tiene una sola parada de tab (14.8.7)", () => {
  const html = filterBarHtml({ quality: "2160p" });
  const stops = [...html.matchAll(/data-quality="[^"]+" tabindex="(-?\d+)"/g)].map((m) => m[1]);
  assert.deepEqual(stops, ["-1", "-1", "-1", "0", "-1"]);
});

test("sortVersions ordena por calidad y luego por semillas", () => {
  const versions = [
    { guid: "d", quality: "3D", seeders: 5 },
    { guid: "c", quality: "2160p", seeders: 1 },
    { guid: "a", quality: "720p", seeders: 10 },
    { guid: "b", quality: "720p", seeders: 50 },
    { guid: "e", quality: "576p", seeders: 99 },
  ];
  assert.deepEqual(sortVersions(versions).map((v) => v.guid), ["b", "a", "c", "d", "e"]);
  assert.deepEqual(sortVersions(undefined), []);
});

test("catalogVersions filtra por calidad y mantiene el orden", () => {
  const item = { versions: [
    { guid: "a", quality: "1080p", seeders: 10 },
    { guid: "b", quality: "720p", seeders: 5 },
    { guid: "c", quality: "1080p", seeders: 40 },
  ] };
  assert.deepEqual(catalogVersions(item, "all").map((v) => v.guid), ["b", "c", "a"]);
  assert.deepEqual(catalogVersions(item, "1080p").map((v) => v.guid), ["c", "a"]);
  assert.deepEqual(catalogVersions(item, "3D"), []);
  assert.deepEqual(catalogVersions({}, "all"), []);
});

test("filterBarHtml arma búsqueda, segmentado y selectores", () => {
  const html = filterBarHtml({ q: "matrix", quality: "1080p", genre: "Sci-Fi", min_rating: 7, sort: "rating" }, { moreOpen: true });
  assert.match(html, /role="search" aria-label="Buscar en el catálogo YTS"/);
  assert.match(html, /maxlength="100"/);
  assert.match(html, /value="matrix"/);
  assert.match(html, /role="radiogroup" aria-label="Calidad"/);
  assert.match(html, /data-quality="1080p" tabindex="0" aria-checked="true"/);
  assert.match(html, /data-quality="all" tabindex="-1" aria-checked="false"/);
  assert.match(html, /<option value="all">Todos los géneros<\/option>/);
  assert.match(html, /<option value="Sci-Fi" selected>Ciencia ficción<\/option>/);
  assert.match(html, /<option value="7" selected>Nota 7 o más<\/option>/);
  assert.match(html, /<option value="rating" selected>Mejor nota<\/option>/);
  assert.match(html, /id="yts-more" class="yts-more is-open"/);
});

test("filterBarHtml ordena los géneros en castellano y el value es el inglés", () => {
  const html = filterBarHtml(DEFAULTS);
  const select = /<select id="yts-genre"[^>]*>([\s\S]*?)<\/select>/.exec(html)[1];
  const options = [...select.matchAll(/<option value="([^"]+)"[^>]*>([^<]+)<\/option>/g)].map((m) => [m[1], m[2]]);
  assert.deepEqual(options[0], ["all", "Todos los géneros"]);
  const genres = options.slice(1);
  assert.equal(genres.length, 22);
  assert.deepEqual(genres[0], ["Action", "Acción"]);
  const spanish = genres.map(([, label]) => label);
  assert.deepEqual(spanish, [...spanish].sort((a, b) => a.localeCompare(b, "es")));
});

test("skeletonHtml pinta solo carátula y título, como la ficha de una línea", () => {
  const html = skeletonHtml();
  assert.equal(html.includes("rss-skel-cell"), false);
  assert.equal(html.match(/class="rss-skeleton"/g).length, SKELETON_BLOCKS);
  assert.equal((html.match(/rss-skel-poster/g) || []).length, SKELETON_BLOCKS);
  assert.equal((html.match(/class="rss-skel-title"/g) || []).length, SKELETON_BLOCKS);
  assert.match(html, /class="rss-skel rss-skel-poster"><\/span><span class="rss-skel-title">/);
});

test("catalogHeadHtml marca la columna ordenada sin ser pulsable", () => {
  // La nota ya no tiene columna: con sort=rating no se marca ninguna.
  const byRating = catalogHeadHtml("rating");
  assert.equal(byRating.includes("Nota"), false);
  assert.equal(byRating.includes('aria-sort="descending"'), false);
  assert.equal(byRating.includes("<button"), false);
  const byPublished = catalogHeadHtml("date_added");
  assert.match(byPublished, /role="columnheader" aria-sort="descending"/);
  assert.match(byPublished, /Publicado/);
  const byTitle = catalogHeadHtml("title");
  assert.match(byTitle, /#i-chev-up/);
  assert.match(byTitle, /aria-sort="ascending"/);
  const byYear = catalogHeadHtml("year");
  assert.equal(byYear.includes("aria-sort=\"descending\""), false);
});

test("summaryHtml compone el resumen y lo deja vacío cuando toca", () => {
  assert.equal(summaryHtml({ movieCount: 0 }), "");
  assert.equal(summaryHtml({ loading: true }), `${'<svg class="i i-sm spinner" aria-hidden="true"><use href="#i-spinner"/></svg>'}Buscando en YTS…`);
  assert.equal(summaryHtml({ movieCount: 1, page: 1, maxPage: 1 }), `<span class="num">1</span> película`);
  const full = summaryHtml({ movieCount: 1234, page: 2, maxPage: 62 });
  assert.match(full, /<span class="num">1\.234<\/span> películas · página <span class="num">2<\/span> de <span class="num">62<\/span>/);
  assert.match(summaryHtml({ movieCount: 10001, page: 1, maxPage: 500 }), /se llega hasta la página 500/);
});

test("resultsLineHtml incluye resumen, quitar filtros, interruptor y paginador corto", () => {
  const html = resultsLineHtml({ filters: { q: "matrix", quality: "1080p" }, movieCount: 1234, page: 2, maxPage: 62, quickOn: true });
  assert.match(html, /id="yts-summary"/);
  assert.match(html, /role="status" aria-live="polite" tabindex="-1"/);
  assert.match(html, /id="yts-clear"/);
  assert.match(html, /id="yts-quick" role="switch" aria-checked="true"/);
  assert.match(html, /aria-labelledby="yts-quick-label"/);
  assert.match(html, /aria-describedby="yts-quick-help"/);
  assert.match(html, /aria-label="Paginación, arriba"/);
  assert.match(html, /id="yts-prev"/);
  assert.match(html, /aria-hidden="true">2 \/ 62</);
  // Sin filtros no hay botón de quitar; sin varias páginas no hay paginador.
  const clean = resultsLineHtml({ filters: DEFAULTS, movieCount: 20, page: 1, maxPage: 1 });
  assert.equal(clean.includes("yts-clear"), false);
  assert.equal(clean.includes("yts-pager"), false);
  assert.match(clean, /aria-checked="false"/);
  // Los ocultos por idioma se añaden al resumen (docs/UI.md §14.8.2).
  assert.match(
    resultsLineHtml({ filters: DEFAULTS, movieCount: 20, hiddenCount: 3 }),
    / · 3 ocultas por idioma<\/p>/,
  );
  assert.equal(resultsLineHtml({ filters: DEFAULTS, movieCount: 20 }).includes("ocultas por idioma"), false);
});

test("interruptor en reposo se llama Descarga rápida puntual y en móvil deja puntual para lectores", () => {
  const html = resultsLineHtml({ filters: DEFAULTS, movieCount: 1, quickOn: false });
  assert.match(html, /Descarga rápida<span class="yts-quick-puntual"> puntual<\/span>/);
  assert.match(html, /<span class="yts-quick-puntual-sr sr-only"> puntual<\/span>/);
});

test("shortPagerHtml desactiva en los extremos", () => {
  assert.match(resultsLineHtml({ filters: DEFAULTS, movieCount: 100, page: 1, maxPage: 5 }), /id="yts-prev" aria-label="Página anterior" title="Página anterior" disabled/);
  assert.match(resultsLineHtml({ filters: DEFAULTS, movieCount: 100, page: 5, maxPage: 5 }), /id="yts-next"[^>]*disabled/);
  assert.match(resultsLineHtml({ filters: DEFAULTS, movieCount: 100, page: 3, maxPage: 5 }), /id="yts-next" aria-label="Página siguiente" title="Página siguiente">/);
});

test("el paginador corto sigue activo al cargar y desaparece sin lista", () => {
  const loading = resultsLineHtml({ filters: DEFAULTS, loading: true, page: 2, maxPage: 62, pager: true });
  assert.match(loading, /Buscando en YTS…/);
  assert.match(loading, /id="yts-prev"/);
  assert.match(loading, /aria-hidden="true">2 \/ 62</);
  // Fuera de rango y demás estados sin lista: ni resumen ni paginadores.
  const outOfRange = resultsLineHtml({ filters: DEFAULTS, movieCount: 0, page: 90, maxPage: 62, pager: false });
  assert.equal(outOfRange.includes("yts-pager"), false);
  assert.equal(/<p id="yts-summary"[^>]*><\/p>/.test(outOfRange), true);
});

test("bottomPagerHtml arma el pie y la nota del tope", () => {
  const nav = bottomPagerHtml(2, 62, 1234);
  assert.match(nav, /aria-label="Paginación"/);
  assert.match(nav, /id="yts-prev-bottom"/);
  assert.match(nav, /Página <span class="num">2<\/span> de <span class="num">62<\/span> · 1\.234 películas/);
  assert.match(nav, /id="yts-next-bottom"/);
  assert.equal(bottomPagerHtml(1, 1, 10), "");
  assert.equal(bottomPagerHtml(1, 0, 0), "");
  assert.match(bottomPagerHtml(1, 500, 10001), /Se llega hasta la página 500\. Afina la búsqueda para ver el resto\./);
});

test("emptyStateHtml cubre los estados de 14.8.5", () => {
  assert.match(emptyStateHtml("empty"), /YTS no devuelve películas/);
  assert.match(emptyStateHtml("empty"), /yts_url/);
  assert.match(emptyStateHtml("empty"), /data-yts-retry/);
  assert.match(emptyStateHtml("noresults"), /Ninguna película coincide/);
  assert.match(emptyStateHtml("noresults"), /data-yts-clear/);
  const range = emptyStateHtml("outofrange", { movieCount: 1234, maxPage: 62 });
  assert.match(range, /Esa página no existe/);
  assert.match(range, /Con estos filtros hay 62 páginas \(1\.234 películas\)\./);
  assert.match(range, /data-yts-last>[\s\S]*Ir a la página 62/);
  assert.match(range, /data-yts-first/);
  assert.match(emptyStateHtml("error", { message: "genre: no" }), /genre: no/);
  assert.match(emptyStateHtml("error"), /data-yts-reset/);
  assert.match(emptyStateHtml("error"), /tone-danger/);
  assert.match(emptyStateHtml("ytsfail"), /No se pudo consultar YTS\./);
  assert.match(emptyStateHtml("timeout"), /YTS no responde\. Prueba de nuevo en un rato\./);
  assert.match(emptyStateHtml("rssdown", { message: "RSS no disponible" }), /RSS no disponible/);
  assert.equal(emptyStateHtml("rssdown").includes("data-yts-retry"), false);
  assert.match(emptyStateHtml("offline"), /El servidor no responde\./);
});

test("movieBlockHtml pinta la clasificación, el tráiler y las versiones ordenadas", () => {
  const movie = {
    guid: "m1",
    title: "Ciclos (2026)",
    meta: { imdb: "tt1234567", mpa_rating: "PG-13", trailer: "https://youtu.be/x", genres: ["Acción"], rating: 7.4 },
    versions: [
      { guid: "v4k", quality: "2160p", seeders: 10, source: "BluRay" },
      { guid: "v720", quality: "720p", seeders: 2, source: "WEB" },
    ],
  };
  const html = movieBlockHtml(movie);
  assert.match(html, /class="rss-mpa"><span class="sr-only">Clasificación: <\/span>PG-13/);
  assert.match(html, /class="btn btn-secondary rss-trailer" href="https:\/\/youtu.be\/x"/);
  assert.match(html, /title="Ver el tráiler en YouTube"/);
  assert.match(html, /aria-label="Tráiler de Ciclos en YouTube \(se abre en otra pestaña\)"/);
  const v720 = html.indexOf('data-download="v720"');
  const v4k = html.indexOf('data-download="v4k"');
  assert.ok(v720 >= 0 && v4k >= 0 && v720 < v4k, "las versiones van en orden del catálogo");
  // Filtro de calidad: solo la versión pedida.
  const only = movieBlockHtml(movie, { quality: "720p" });
  assert.match(only, /data-download="v720"/);
  assert.equal(only.includes('data-download="v4k"'), false);
});

test("movieBlockHtml sin mpa_rating ni tráiler v\u00e1lido no pinta insignia ni enlace", () => {
  const movie = { guid: "m", title: "X (2020)", meta: { mpa_rating: "NR", trailer: "magnet:?xt=1" }, versions: [{ guid: "v", quality: "720p", seeders: 1 }] };
  const html = movieBlockHtml(movie);
  assert.equal(html.includes("rss-mpa"), false);
  assert.equal(html.includes("rss-trailer"), false);
});
