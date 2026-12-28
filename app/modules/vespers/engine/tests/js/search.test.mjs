// Pruebas de las funciones puras de Buscar (search.js): fusión y orden.
// Solo importan la parte sin DOM; los módulos que usa no tocan el DOM al cargar.

import { test } from "node:test";
import assert from "node:assert/strict";

import { mergeResults, sortResults, filterResults, resultKey } from "../../orxata/static/js/search.js";

const RAW = [
  { name: "Uno", size: 100, seeds: 5, leech: 2, sources: ["a"], link: "l1", plugin: "a" },
  { name: "Uno", size: 100, seeds: 9, leech: 3, sources: ["b"], link: "l2", plugin: "b" },
  { name: "Dos", size: 200, seeds: 1, leech: 0, sources: ["a"], link: "l3", plugin: "a" },
  { name: "Sin semillas", size: -1, seeds: -1, leech: -1, sources: ["a"], link: "l4", plugin: "a" },
];

test("mergeResults fusiona por nombre y tamaño, une motores y ordena por semillas", () => {
  const merged = mergeResults(RAW);
  assert.equal(merged.length, 3);
  assert.equal(merged[0].name, "Uno");
  assert.equal(merged[0].seeds, 9);
  assert.deepEqual([...merged[0].sources].sort(), ["a", "b"]);
  assert.deepEqual(merged.map((r) => r.name), ["Uno", "Dos", "Sin semillas"]);
});

test("mergeResults tolera el campo plugin y listas vacías", () => {
  const merged = mergeResults([{ name: "X", size: 1, seeds: 3, plugin: "p" }]);
  assert.deepEqual(merged[0].sources, ["p"]);
  assert.deepEqual(mergeResults(null), []);
});

test("sortResults ordena por la clave pedida en ambos sentidos", () => {
  const list = [
    { name: "A", size: 300, seeds: 1 },
    { name: "B", size: 100, seeds: 5 },
    { name: "C", size: 200, seeds: 3 },
  ];
  assert.deepEqual(sortResults(list, "size", "asc").map((r) => r.name), ["B", "C", "A"]);
  assert.deepEqual(sortResults(list, "seeds", "desc").map((r) => r.name), ["B", "C", "A"]);
});

test("filterResults filtra por texto y por semillas", () => {
  assert.deepEqual(filterResults(RAW, { text: "dos" }).map((r) => r.name), ["Dos"]);
  const withSeeds = filterResults(RAW, { seedsOnly: true });
  assert.equal(withSeeds.length, 3);
  assert.equal(filterResults(RAW, { text: "zzz" }).length, 0);
});

test("resultKey distingue por nombre y tamaño", () => {
  assert.notEqual(resultKey(RAW[0]), resultKey(RAW[2]));
  assert.equal(resultKey(RAW[0]), resultKey(RAW[1]));
});
