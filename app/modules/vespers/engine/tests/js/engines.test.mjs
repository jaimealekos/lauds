// Pruebas de las funciones puras de Motores (engines.js): validación del alta
// y marcado de la fila. Solo importan la parte sin DOM.

import { test } from "node:test";
import assert from "node:assert/strict";

import { enginesHtml, pluginRowHtml, validateNewEngine } from "../../orxata/static/js/engines.js";

test("validateNewEngine exige nombre .py identificador y código", () => {
  assert.equal(validateNewEngine({ filename: "", source: "x = 1" }), "Escribe el nombre del fichero.");
  assert.equal(validateNewEngine({ filename: "   ", source: "x = 1" }), "Escribe el nombre del fichero.");
  assert.equal(validateNewEngine({ filename: "motor", source: "x = 1" }), "El nombre debe terminar en .py.");
  assert.equal(
    validateNewEngine({ filename: "mi-motor.py", source: "x = 1" }),
    "El nombre debe ser un identificador de Python (letras, números y _).",
  );
  assert.equal(validateNewEngine({ filename: "1motor.py", source: "x = 1" }), "El nombre debe ser un identificador de Python (letras, números y _).");
  assert.equal(validateNewEngine({ filename: "motor.py", source: "" }), "El código no puede estar vacío.");
  assert.equal(validateNewEngine({ filename: "motor.py", source: "   \n" }), "El código no puede estar vacío.");
  assert.equal(validateNewEngine({ filename: "mi_motor.py", source: "x = 1" }), null);
  assert.equal(validateNewEngine({ filename: "_privado.py", source: "x = 1" }), null);
});

test("pluginRowHtml pinta nombre, metadatos, URL, interruptor y botones", () => {
  const html = pluginRowHtml({
    name: "motor",
    display_name: "Motor",
    version: "1.2",
    categories: ["movies", "tv"],
    url: "http://engine.example",
    enabled: false,
  });
  assert.match(html, /class="plugin-row" data-plugin="motor"/);
  assert.match(html, /class="plugin-name">Motor</);
  assert.match(html, /v1\.2 · movies, tv/);
  assert.match(html, /class="plugin-url mono">http:\/\/engine\.example</);
  assert.match(html, /aria-checked="false"/);
  assert.match(html, /data-edit="motor"/);
  assert.match(html, /#i-edit/);
  assert.match(html, /data-remove="motor"/);
});

test("pluginRowHtml muestra el error bajo la URL", () => {
  const html = pluginRowHtml({ name: "roto", error: "El plugin no compila", enabled: true });
  assert.match(html, /class="field-error">El plugin no compila</);
  assert.ok(html.indexOf("plugin-url") < html.indexOf("field-error"));
  assert.match(html, /aria-checked="true"/);
});

test("pluginRowHtml escapa los textos del plugin", () => {
  const html = pluginRowHtml({ name: "x", display_name: "<b>", error: "\"x\" & y" });
  assert.match(html, /&lt;b&gt;/);
  assert.match(html, /&quot;x&quot; &amp; y/);
});

test("enginesHtml incluye alta por URL, fichero, código pegado y actualización", () => {
  const html = enginesHtml();
  assert.match(html, /id="engine-install-url"/);
  assert.match(html, /id="engine-upload"/);
  assert.match(html, /Pegar código…/);
  assert.match(html, /id="engines-update"/);
  assert.match(html, /#i-refresh/);
  assert.match(html, /id="engine-rows"/);
});
