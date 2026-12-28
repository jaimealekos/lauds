// Pruebas del gráfico puro (chart.js) con la especificación de docs/UI.md §13.2.

import { test } from "node:test";
import assert from "node:assert/strict";

import { scaleTop, buildChart, buildTable, chartLabel } from "../../orxata/static/js/chart.js";

const HOUR = 3600;

function points(ups, downs) {
  return ups.map((up, i) => ({ t: 1_700_000_000 + i * HOUR, up, down: downs[i] }));
}

test("scaleTop redondea a 1, 2, 5 o 10 y usa 1024 sin datos", () => {
  assert.equal(scaleTop(0), 1024);
  assert.equal(scaleTop(1536), 2048);
  assert.equal(scaleTop(1024 ** 3), 1024 ** 3);
});

test("buildChart dibuja una barra por valor mayor que cero", () => {
  const svg = buildChart(points([100, 0, 300], [50, 0, 0]), { width: 720, height: 240, granularity: "hour" });
  const bars = svg.match(/class="chart-bar/g) || [];
  assert.equal(bars.length, 3);
});

test("buildChart no dibuja barras cuando todos los valores son cero", () => {
  const svg = buildChart(points([0, 0], [0, 0]), { width: 720, height: 240, granularity: "hour" });
  const bars = svg.match(/class="chart-bar/g) || [];
  assert.equal(bars.length, 0);
  assert.match(svg, /viewBox="0 0 720 240"/);
});

test("buildChart mantiene las alturas proporcionales a los valores", () => {
  const svg = buildChart(points([100, 300], [50, 150]), { width: 720, height: 240, granularity: "hour" });
  const up = svg.split('<g class="chart-up"')[1].split("</g>")[0];
  const heights = [...up.matchAll(/height="([0-9.]+)"/g)].map((m) => Number(m[1]));
  assert.equal(heights.length, 2);
  assert.ok(Math.abs(heights[0] / heights[1] - 100 / 300) < 0.01, `${heights[0]} / ${heights[1]}`);
  const down = svg.split('<g class="chart-down"')[1].split("</g>")[0];
  const downHeights = [...down.matchAll(/height="([0-9.]+)"/g)].map((m) => Number(m[1]));
  assert.ok(Math.abs(downHeights[0] / downHeights[1] - 50 / 150) < 0.01);
});

test("buildTable genera la tabla accesible con una fila por punto", () => {
  const table = buildTable(points([100, 200, 0], [50, 0, 0]), "hour");
  assert.match(table, /<table class="sr-only">/);
  assert.equal((table.match(/<tr>/g) || []).length, 4);
  assert.match(table, /Subida/);
  assert.match(table, /Bajada/);
});

test("chartLabel describe el rango y los totales", () => {
  const label = chartLabel(points([100, 200, 100], [50, 0, 0]), "hour");
  assert.ok(label.startsWith("Tráfico de"));
  assert.ok(label.includes("las últimas 3 horas"));
  assert.ok(label.includes("subido"));
  assert.ok(label.includes("bajado"));
});

test("el aria-label del SVG usa chartLabel", () => {
  const list = points([1], [2]);
  const svg = buildChart(list, { width: 400, height: 240, granularity: "day" });
  assert.match(svg, /aria-label="Tráfico de los últimos 1 día/);
});
