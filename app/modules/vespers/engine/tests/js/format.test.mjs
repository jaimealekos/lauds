// Pruebas de los formatos puros (format.js) con los ejemplos de docs/UI.md §1.4.

import { test } from "node:test";
import assert from "node:assert/strict";

import {
  bytes,
  rate,
  eta,
  ratio,
  duration,
  percent,
  dateTime,
  relTime,
  formatVotes,
  metascoreTone,
  initials,
} from "../../orxata/static/js/format.js";

const NARROW = "\u202f";

test("bytes usa base 1024 y coma decimal", () => {
  assert.equal(bytes(0), `0${NARROW}B`);
  assert.equal(bytes(1536), `1,5${NARROW}KB`);
  assert.equal(bytes(812 * 1024), `812${NARROW}KB`);
  assert.equal(bytes(1024 ** 2), `1${NARROW}MB`);
  assert.equal(bytes(1024 ** 3), `1${NARROW}GB`);
});

test("bytes desconocido o negativo es —", () => {
  assert.equal(bytes(-1), "—");
  assert.equal(bytes(null), "—");
  assert.equal(bytes(undefined), "—");
});

test("rate omite lo que baja de 1 KB/s", () => {
  assert.equal(rate(0), "—");
  assert.equal(rate(512), "—");
  assert.equal(rate(null), "—");
  assert.equal(rate(1024), `1${NARROW}KB/s`);
  assert.equal(rate(2527068), `2,41${NARROW}MB/s`);
});

test("eta cubre todos los tramos", () => {
  assert.equal(eta(null), "∞");
  assert.equal(eta(30), "<1 min");
  assert.equal(eta(720), "12 min");
  assert.equal(eta(3 * 3600 + 5 * 60), "3 h 05 min");
  assert.equal(eta(4 * 86400 + 7 * 3600), "4 d 7 h");
  assert.equal(eta(100 * 86400), ">99 d");
});

test("ratio usa dos decimales y tope 100+", () => {
  assert.equal(ratio(1.45), "1,45");
  assert.equal(ratio(0), "0,00");
  assert.equal(ratio(99), "99,00");
  assert.equal(ratio(100), "100+");
});

test("duration de siembra", () => {
  assert.equal(duration(42 * 60), "42 min");
  assert.equal(duration(5 * 3600 + 20 * 60), "5 h 20 min");
  assert.equal(duration(12 * 86400 + 4 * 3600), "12 d 4 h");
});

test("percent no redondea a 100 sin llegar a 1", () => {
  assert.equal(percent(0.452), `45,2${NARROW}%`);
  assert.equal(percent(0), `0,0${NARROW}%`);
  assert.equal(percent(0.9999), `99,9${NARROW}%`);
  assert.equal(percent(1), `100${NARROW}%`);
});

test("dateTime formatea dd/mm/aaaa hh:mm en hora local", () => {
  const epoch = new Date(2026, 9, 7, 14, 5).getTime() / 1000;
  assert.equal(dateTime(epoch), "07/10/2026 14:05");
  assert.equal(dateTime(null), "—");
});

test("relTime usa minutos, horas y días, y fecha a partir de 30 días", () => {
  const epoch = 1_000_000_000;
  assert.equal(relTime(epoch, epoch + 5), "hace 5 s");
  assert.equal(relTime(epoch, epoch + 5 * 60), "hace 5 min");
  assert.equal(relTime(epoch, epoch + 3 * 3600), "hace 3 h");
  assert.equal(relTime(epoch, epoch + 2 * 86400), "hace 2 d");
  const old = new Date(epoch * 1000);
  const expected =
    `${String(old.getDate()).padStart(2, "0")}/` +
    `${String(old.getMonth() + 1).padStart(2, "0")}/${old.getFullYear()}`;
  assert.equal(relTime(epoch, epoch + 30 * 86400), expected);
});

test("formatVotes abrevia miles y millones como pide §14.7.2", () => {
  assert.equal(formatVotes(null), "");
  assert.equal(formatVotes(0), "");
  assert.equal(formatVotes(1), "1 voto");
  assert.equal(formatVotes(2), "2 votos");
  assert.equal(formatVotes(812), "812 votos");
  assert.equal(formatVotes(5287), "5.287 votos");
  assert.equal(formatVotes(9999), "9.999 votos");
  assert.equal(formatVotes(10000), `10${NARROW}mil votos`);
  assert.equal(formatVotes(45000), `45${NARROW}mil votos`);
  assert.equal(formatVotes(312000), `312${NARROW}mil votos`);
  assert.equal(formatVotes(999499), `999${NARROW}mil votos`);
  assert.equal(formatVotes(999500), `1${NARROW}M votos`);
  assert.equal(formatVotes(1000000), `1${NARROW}M votos`);
  assert.equal(formatVotes(3200000), `3,2${NARROW}M votos`);
  assert.equal(formatVotes(12400000), `12,4${NARROW}M votos`);
  assert.equal(formatVotes(3250750), `3,3${NARROW}M votos`);
});

test("metascoreTone corta en 39/40/60/61", () => {
  assert.equal(metascoreTone(39), "lo");
  assert.equal(metascoreTone(40), "mid");
  assert.equal(metascoreTone(60), "mid");
  assert.equal(metascoreTone(61), "hi");
  assert.equal(metascoreTone(null), null);
  assert.equal(metascoreTone(undefined), null);
});

test("initials coge la primera y la última palabra", () => {
  assert.equal(initials("Morgan Freeman"), "MF");
  assert.equal(initials("Zendaya"), "Z");
  assert.equal(initials("  Tim   Robbins "), "TR");
  assert.equal(initials(""), "?");
  assert.equal(initials(null), "?");
});
