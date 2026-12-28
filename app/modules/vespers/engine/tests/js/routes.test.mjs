// Pruebas de las decisiones puras de navegación (routes.js, docs/UI.md §4).

import { test } from "node:test";
import assert from "node:assert/strict";

import { activeNav, addDestination, parseSearchRoute, routeAction, rssSectionOf } from "../../orxata/static/js/routes.js";

test("rssSectionOf reconoce todas las secciones de #/rss…", () => {
  assert.equal(rssSectionOf({ section: "feeds" }), "feed");
  assert.equal(rssSectionOf({ section: "feed", feedId: "3" }), "feed");
  assert.equal(rssSectionOf({ section: "new" }), "new");
  assert.equal(rssSectionOf({ section: "rules" }), "rules");
  assert.equal(rssSectionOf({ section: "yts", q: "matrix", page: "2" }), "yts");
  assert.equal(rssSectionOf({}), "feed");
  assert.equal(rssSectionOf(), "feed");
});

test("parseSearchRoute reconoce las cuatro formas de #/buscar…", () => {
  assert.deepEqual(parseSearchRoute("#/buscar"), { kind: "last" });
  assert.deepEqual(parseSearchRoute("#/buscar/"), { kind: "last" });
  assert.deepEqual(parseSearchRoute("#/buscar/nueva"), { kind: "new" });
  assert.deepEqual(parseSearchRoute("#/buscar/0123456789abcdef0123456789abcdef"), {
    kind: "tab",
    id: "0123456789abcdef0123456789abcdef",
  });
  assert.deepEqual(parseSearchRoute("#/buscar?q=matrix&cat=movies"), {
    kind: "legacy",
    query: "matrix",
    category: "movies",
  });
});

test("parseSearchRoute: reservadas, valores vacíos y rutas ajenas", () => {
  assert.deepEqual(parseSearchRoute("#/buscar/nueva?q=x"), { kind: "new" });
  assert.deepEqual(parseSearchRoute("#/buscar/motores"), { kind: "new" });
  assert.deepEqual(parseSearchRoute("#/buscar?q=%20&cat=tv"), { kind: "new" });
  assert.deepEqual(parseSearchRoute("#/buscar?q=a+b"), {
    kind: "legacy",
    query: "a b",
    category: "all",
  });
  assert.deepEqual(parseSearchRoute("#/buscar?q=x&cat="), {
    kind: "legacy",
    query: "x",
    category: "all",
  });
  assert.equal(parseSearchRoute("#/rss"), null);
  assert.equal(parseSearchRoute("#/lista/errores"), null);
});

test("activeNav marca un solo destino según la ruta y listTab", () => {
  assert.equal(activeNav("#/", "errores"), "errores");
  assert.equal(activeNav("", "descargado"), "descargado");
  assert.equal(activeNav("#/lista/compartiendo", "errores"), "compartiendo");
  assert.equal(activeNav("#/lista/inexistente", "descargado"), "descargado");
  assert.equal(activeNav("#/ruta/desconocida", "descargando"), "descargando");
  assert.equal(activeNav("#/", null), "descargando");
  assert.equal(activeNav("#/buscar", "errores"), "buscar");
  assert.equal(activeNav("#/buscar/nueva", "descargando"), "buscar");
  assert.equal(activeNav("#/buscar/abc?q=x", "descargando"), "buscar");
  assert.equal(activeNav("#/buscar/motores", "descargando"), "ajustes");
  assert.equal(activeNav("#/estadisticas", "errores"), "estadisticas");
  assert.equal(activeNav("#/rss/yts?q=x", "errores"), "rss");
  assert.equal(activeNav("#/rss/reglas", "errores"), "rss");
  assert.equal(activeNav("#/ajustes/motores", "errores"), "ajustes");
});

test("tras añadir no se sale de RSS ni de Descargando; en el resto, se va a Descargando", () => {
  assert.equal(addDestination("#/rss"), null);
  assert.equal(addDestination("#/rss/feed/3"), null);
  assert.equal(addDestination("#/rss/yts?q=matrix&page=2"), null);
  assert.equal(addDestination("#/rss/reglas"), null);
  assert.equal(addDestination("#/lista/descargando"), null);
  assert.equal(addDestination("#/lista/descargado"), "#/lista/descargando");
  assert.equal(addDestination("#/buscar/abc"), "#/lista/descargando");
  assert.equal(addDestination(""), "#/lista/descargando");
});

test("routeAction actualiza si es el mismo módulo con update; si no, remonta", () => {
  const rss = { update() {} };
  const list = { mount() {} };
  assert.equal(routeAction(rss, rss), "update");
  assert.equal(routeAction(null, rss), "mount");
  assert.equal(routeAction(list, rss), "mount");
  assert.equal(routeAction(rss, list), "mount");
  assert.equal(routeAction(rss, { update: "no" }), "mount");
});
