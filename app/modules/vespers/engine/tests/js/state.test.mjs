// Pruebas del almacén puro (state.js): full, delta, byTab, counts, subscribe
// y el estado de la casilla maestra.

import { test } from "node:test";
import assert from "node:assert/strict";

import {
  applyFull,
  applyDelta,
  byTab,
  counts,
  get,
  masterCheckState,
  subscribe,
} from "../../orxata/static/js/state.js";

function torrent(overrides) {
  return {
    id: "x",
    name: "X",
    kind: "compartir",
    share_sub: null,
    state: "downloading",
    tab: "descargando",
    added_at: 0,
    finished_at: null,
    guard: null,
    ...overrides,
  };
}

function full() {
  return {
    torrents: [
      torrent({ id: "a", name: "B", added_at: 100 }),
      torrent({ id: "b", name: "A", state: "paused", added_at: 50 }),
      torrent({ id: "c", name: "C", state: "metadata", added_at: 200 }),
      torrent({ id: "d", name: "D", kind: "puntual", tab: "descargado", state: "seeding", finished_at: 1000 }),
      torrent({ id: "e", name: "E", kind: "puntual", tab: "descargado", state: "seeding", finished_at: 2000 }),
      torrent({ id: "f", name: "Z", tab: "compartiendo", state: "seeding", share_sub: "zzz", finished_at: 500 }),
      torrent({ id: "g", name: "A", tab: "compartiendo", state: "seeding", share_sub: "aaa", finished_at: 500 }),
      torrent({ id: "h", name: "H", tab: "errores", state: "error", added_at: 300 }),
      torrent({ id: "i", name: "I", tab: "errores", kind: "puntual", state: "paused", guard: "mount", added_at: 400 }),
    ],
    global: { down_rate: 10, up_rate: 20 },
  };
}

test("applyFull deja counts coherentes con las pestañas", () => {
  applyFull(full());
  assert.deepEqual(counts(), { descargando: 3, descargado: 2, compartiendo: 2, errores: 2 });
});

test("byTab ordena Descargando por estado y luego por added_at", () => {
  applyFull(full());
  assert.deepEqual(byTab("descargando").map((t) => t.id), ["a", "c", "b"]);
});

test("byTab ordena Descargado por finished_at descendente", () => {
  applyFull(full());
  assert.deepEqual(byTab("descargado").map((t) => t.id), ["e", "d"]);
});

test("byTab agrupa Compartiendo por subcarpeta y nombre", () => {
  applyFull(full());
  assert.deepEqual(byTab("compartiendo").map((t) => t.id), ["g", "f"]);
});

test("byTab ordena Errores por added_at descendente", () => {
  applyFull(full());
  assert.deepEqual(byTab("errores").map((t) => t.id), ["i", "h"]);
});

test("byTab calcula la pestaña si falta el campo tab", () => {
  applyFull({
    torrents: [
      torrent({ id: "p", tab: undefined, kind: "puntual", state: "seeding", finished_at: 10 }),
      torrent({ id: "q", tab: undefined, state: "downloading" }),
      torrent({ id: "r", tab: undefined, state: "error" }),
    ],
    global: {},
  });
  assert.deepEqual(byTab("descargado").map((t) => t.id), ["p"]);
  assert.deepEqual(byTab("descargando").map((t) => t.id), ["q"]);
  assert.deepEqual(byTab("errores").map((t) => t.id), ["r"]);
});

test("applyDelta hace upsert, quita y reemplaza global", () => {
  applyFull(full());
  applyDelta({
    upsert: [
      torrent({ id: "a", name: "B", state: "moving", added_at: 100 }),
      torrent({ id: "j", name: "J" }),
    ],
    removed: ["b"],
    global: { down_rate: 99 },
  });
  assert.equal(get("a").state, "moving");
  assert.equal(get("b"), null);
  assert.equal(get("j").name, "J");
  assert.equal(get("nope"), null);
  assert.deepEqual(counts(), { descargando: 3, descargado: 2, compartiendo: 2, errores: 2 });
});

test("un torrent processing sigue en Descargado y se cuenta ahí", () => {
  applyFull({
    torrents: [
      torrent({ id: "m", kind: "puntual", state: "seeding", tab: "descargado", finished_at: 10, processing: true }),
    ],
    global: {},
  });
  assert.deepEqual(byTab("descargado").map((t) => t.id), ["m"]);
  assert.deepEqual(counts(), { descargando: 0, descargado: 1, compartiendo: 0, errores: 0 });
});

test("masterCheckState sin filas no marca ni indetermina", () => {
  assert.deepEqual(masterCheckState([], new Set()), { checked: false, indeterminate: false });
});

test("masterCheckState sin ninguna seleccionada no marca", () => {
  assert.deepEqual(masterCheckState(["a", "b"], new Set()), { checked: false, indeterminate: false });
});

test("masterCheckState con algunas seleccionadas queda indeterminada", () => {
  assert.deepEqual(masterCheckState(["a", "b"], new Set(["a"])), {
    checked: false,
    indeterminate: true,
  });
});

test("masterCheckState con todas seleccionadas queda marcada", () => {
  assert.deepEqual(masterCheckState(["a", "b"], new Set(["a", "b"])), {
    checked: true,
    indeterminate: false,
  });
});

test("subscribe avisa en cada cambio y se puede dar de baja", () => {
  applyFull(full());
  let calls = 0;
  let lastGlobal = null;
  const off = subscribe((snapshot) => {
    calls += 1;
    lastGlobal = snapshot.global;
  });
  applyDelta({ upsert: [], removed: [], global: { down_rate: 7 } });
  assert.equal(calls, 1);
  assert.equal(lastGlobal.down_rate, 7);
  off();
  applyDelta({ upsert: [], removed: [], global: { down_rate: 8 } });
  assert.equal(calls, 1);
});
