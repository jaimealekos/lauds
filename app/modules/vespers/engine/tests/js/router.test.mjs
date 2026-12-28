// Pruebas del enrutador (router.js, docs/UI.md §4) con un cargador inyectado,
// sin navegador: solo hacen falta `window`, `location` y `document` mínimos.

import { test } from "node:test";
import assert from "node:assert/strict";

function makeNode() {
  return {
    className: "",
    innerHTML: "",
    type: "",
    setAttribute() {},
    appendChild() {},
    addEventListener() {},
    remove() {},
    replaceChildren() {},
    querySelector() {
      return null;
    },
  };
}

globalThis.window = { addEventListener() {} };
globalThis.location = { hash: "" };
globalThis.document = { createElement: () => makeNode() };

function makeContainer() {
  return {
    children: [],
    replaceChildren() {
      this.children = [];
    },
    setAttribute() {},
    appendChild() {},
  };
}

const { start, route } = await import("../../orxata/static/js/router.js");

test("route actualiza la misma pantalla y remonta al cambiar de módulo", async () => {
  const calls = [];
  const rss = {
    mount: () => calls.push("rss.mount"),
    update: () => calls.push("rss.update"),
    unmount: () => calls.push("rss.unmount"),
  };
  const list = { mount: () => calls.push("list.mount") };
  const modules = { rss, lista: list };
  const container = makeContainer();

  location.hash = "#/rss/yts";
  await start(container, { load: async (name) => modules[name] });
  assert.deepEqual(calls, ["rss.mount"], "la primera entrada monta");

  location.hash = "#/rss/yts?page=2";
  await route();
  assert.deepEqual(calls, ["rss.mount", "rss.update"], "la misma pantalla se actualiza sin remontar");

  location.hash = "#/lista";
  await route();
  assert.deepEqual(
    calls,
    ["rss.mount", "rss.update", "rss.unmount", "list.mount"],
    "al cambiar de módulo se desmonta y se monta el nuevo",
  );
});

test("#/buscar/motores abre Ajustes en la sección Motores", async () => {
  let loaded = null;
  let received = null;
  const ajustes = { mount: (_container, params) => { received = params; } };
  const container = makeContainer();
  location.hash = "#/buscar/motores";
  await start(container, {
    load: async (name) => {
      loaded = name;
      return ajustes;
    },
  });
  assert.equal(loaded, "ajustes");
  assert.deepEqual(received, { section: "motores" });
});

test("route reenvía los parámetros de la ruta al update", async () => {
  let received = null;
  const rss = { mount() {}, update: (params) => { received = params; }, unmount() {} };
  const container = makeContainer();
  location.hash = "#/rss/yts?q=matrix&quality=1080p&page=2";
  await start(container, { load: async () => rss });
  assert.deepEqual(received, null, "el primer route monta y no llama a update");
  location.hash = "#/rss/yts?q=matrix&quality=1080p&page=3";
  await route();
  assert.deepEqual(received, { q: "matrix", quality: "1080p", page: "3", section: "yts" });
});
