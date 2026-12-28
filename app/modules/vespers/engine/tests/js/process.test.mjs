// Pruebas de la parte pura de process.js (docs/UI.md §7.11): canProcess,
// validación del año, texto del destino, estados por etapa y reparto del
// lote. Sin DOM y sin red.

import { test } from "node:test";
import assert from "node:assert/strict";

import {
  canProcess,
  canForceMove,
  isRunning,
  isValidYear,
  isYearMessage,
  destinationText,
  seriesDestinationText,
  stageStatus,
  runningStatus,
  panelBadge,
  planBatch,
  skippedText,
  batchToast,
  remainingSelection,
  validResults,
  submitState,
  destinationPayload,
  copyGB,
  copyFraction,
  copyPercent,
  copyRemaining,
  copyStatus,
} from "../../orxata/static/js/process.js";

const NARROW = "\u202f";

function torrent(overrides) {
  return {
    id: "x",
    name: "X",
    kind: "puntual",
    finished_at: 1000,
    process_stage: null,
    process_queue_pos: null,
    process_error: null,
    process_progress: null,
    state: "seeding",
    guard: null,
    movie: { title: "X", year: 1998, folder: "X (1998)" },
    ...overrides,
  };
}

test("canProcess acepta un puntual terminado y en reposo", () => {
  assert.equal(canProcess(torrent()), true);
});

test("canProcess rechaza los estados no procesables", () => {
  assert.equal(canProcess(null), false);
  assert.equal(canProcess(torrent({ kind: "compartir" })), false);
  assert.equal(canProcess(torrent({ finished_at: null })), false);
  for (const stage of ["queued", "subs", "sync", "moving"]) {
    assert.equal(canProcess(torrent({ process_stage: stage })), false, stage);
  }
  assert.equal(canProcess(torrent({ state: "moving" })), false);
  assert.equal(canProcess(torrent({ state: "error" })), false);
  assert.equal(canProcess(torrent({ guard: "mount" })), false);
});

test("canForceMove acepta el subtítulo pendiente de confirmar", () => {
  assert.equal(canForceMove(torrent({ process_unsynced: true })), true);
});

test("canForceMove rechaza lo que no tiene subtítulo pendiente", () => {
  assert.equal(canForceMove(null), false);
  assert.equal(canForceMove(torrent()), false);
  assert.equal(canForceMove(torrent({ process_unsynced: false })), false);
  assert.equal(canForceMove(torrent({ process_unsynced: "true" })), false);
});

test("canForceMove rechaza la cola, el movimiento y los bloqueos", () => {
  const base = { process_unsynced: true };
  for (const stage of ["queued", "subs", "sync", "moving"]) {
    assert.equal(canForceMove(torrent({ ...base, process_stage: stage })), false, stage);
  }
  assert.equal(canForceMove(torrent({ ...base, state: "moving" })), false);
  assert.equal(canForceMove(torrent({ ...base, state: "error" })), false);
  assert.equal(canForceMove(torrent({ ...base, guard: "mount" })), false);
});

test("canForceMove admite el fallo que dejó el pendiente", () => {
  assert.equal(
    canForceMove(torrent({ process_unsynced: true, process_error: "Sin sincronía" })),
    true,
  );
});

test("isValidYear solo admite cuatro cifras entre 1900 y 2100", () => {
  assert.equal(isValidYear("1900"), true);
  assert.equal(isValidYear("2100"), true);
  assert.equal(isValidYear("2024"), true);
  assert.equal(isValidYear("1899"), false);
  assert.equal(isValidYear("2101"), false);
  assert.equal(isValidYear("20"), false);
  assert.equal(isValidYear("abcd"), false);
  assert.equal(isValidYear(""), false);
  assert.equal(isValidYear(null), false);
  assert.equal(isValidYear(undefined), false);
});

test("destinationText une destino, año y carpeta con barras", () => {
  assert.equal(destinationText("D:\\Pelis\\ESP", "Movie", "2024"), "D:\\Pelis\\ESP\\2024\\Movie");
  assert.equal(destinationText("", "", ""), "\\\\");
});

test("destinationText escribe ???? cuando no hay año válido", () => {
  assert.equal(destinationText("D:\\Pelis\\ESP", "Movie", null), "D:\\Pelis\\ESP\\????\\Movie");
});

test("seriesDestinationText usa la carpeta de serie sin año y la temporada", () => {
  assert.equal(
    seriesDestinationText("D:\\Series", "American Hostage"),
    "D:\\Series\\American Hostage\\American Hostage S01",
  );
  assert.equal(
    seriesDestinationText("D:\\Series", "Otra Serie"),
    "D:\\Series\\Otra Serie\\Otra Serie S01",
  );
});

test("copyGB pasa bytes a GB con un decimal y coma, sin unidad", () => {
  assert.equal(copyGB(12.3e9), "12,3");
  assert.equal(copyGB(45.6e9), "45,6");
  assert.equal(copyGB(1e9), "1,0");
  assert.equal(copyGB(0), "0,0");
  assert.equal(copyGB(null), "—");
  assert.equal(copyGB(-1), "—");
});

test("copyFraction da 0 sin total", () => {
  assert.equal(copyFraction(50, 200), 0.25);
  assert.equal(copyFraction(50, 0), 0);
  assert.equal(copyFraction(50, -1), 0);
});

test("copyPercent trunca hacia abajo y da 0 sin total", () => {
  assert.equal(copyPercent(50, 200), `25${NARROW}%`);
  assert.equal(copyPercent(27, 100), `27${NARROW}%`);
  assert.equal(copyPercent(1, 3), `33${NARROW}%`);
  assert.equal(copyPercent(200, 200), `100${NARROW}%`);
  assert.equal(copyPercent(50, 0), `0${NARROW}%`);
});

test("copyRemaining cubre calculando, minutos y horas", () => {
  assert.equal(copyRemaining(null, 50), "calculando…");
  assert.equal(copyRemaining(30, 0), "calculando…");
  assert.equal(copyRemaining(30, 50), "quedan menos de 1 min");
  assert.equal(copyRemaining(180, 50), "quedan 3 min");
  assert.equal(copyRemaining(181, 50), "quedan 4 min");
  assert.equal(copyRemaining(3600, 50), "quedan 1 h 00 min");
  assert.equal(copyRemaining(3659, 50), "quedan 1 h 01 min");
});

test("copyStatus compone la línea de la fila", () => {
  assert.equal(
    copyStatus({ copied: 12.3e9, total: 45.6e9, eta: 180 }),
    "Copiando al NAS · 12,3 de 45,6 GB · quedan 3 min",
  );
  assert.equal(copyStatus(null), "Procesando…");
});

test("canProcess admite el reintento tras un fallo de procesado", () => {
  assert.equal(canProcess(torrent({ process_error: "Sin subtítulos" })), true);
});

test("isRunning solo cuenta subs, sync y moving, no la cola", () => {
  assert.equal(isRunning(torrent({ process_stage: "subs" })), true);
  assert.equal(isRunning(torrent({ process_stage: "sync" })), true);
  assert.equal(isRunning(torrent({ process_stage: "moving" })), true);
  assert.equal(isRunning(torrent({ process_stage: "queued" })), false);
  assert.equal(isRunning(torrent()), false);
  assert.equal(isRunning(null), false);
});

test("stageStatus da icono, tono y etiqueta de cada etapa", () => {
  assert.deepEqual(stageStatus(torrent({ process_stage: "queued", process_queue_pos: 2 })), {
    icon: "i-clock",
    tone: "text-2",
    label: "En cola · n.º 2",
  });
  assert.equal(stageStatus(torrent({ process_stage: "queued" })).label, "En cola");
  assert.deepEqual(stageStatus(torrent({ process_stage: "subs" })), {
    icon: "i-film",
    tone: "accent",
    label: "Buscando subtítulos…",
  });
  assert.equal(stageStatus(torrent({ process_stage: "sync" })).label, "Sincronizando subtítulos…");
  assert.equal(stageStatus(torrent({ process_stage: "moving" })).label, "Procesando…");
  assert.equal(stageStatus(torrent()), null);
});

test("stageStatus cuenta los episodios cuando process_episodes existe", () => {
  assert.equal(
    stageStatus(torrent({ process_stage: "subs", process_episodes: { done: 0, total: 8 } })).label,
    "Buscando subtítulos · episodio 1 de 8…",
  );
  assert.equal(
    stageStatus(torrent({ process_stage: "sync", process_episodes: { done: 2, total: 8 } })).label,
    "Sincronizando · episodio 3 de 8…",
  );
  assert.equal(
    stageStatus(torrent({ process_stage: "subs" })).label,
    "Buscando subtítulos…",
  );
  assert.equal(
    stageStatus(torrent({ process_stage: "sync" })).label,
    "Sincronizando subtítulos…",
  );
});

test("runningStatus usa la copia solo en moving con progreso", () => {
  assert.equal(runningStatus(torrent({ process_stage: "subs" })), "Buscando subtítulos…");
  assert.equal(runningStatus(torrent({ process_stage: "sync" })), "Sincronizando subtítulos…");
  assert.equal(runningStatus(torrent({ process_stage: "moving" })), "Procesando…");
  assert.equal(
    runningStatus(torrent({ process_stage: "moving", process_progress: { copied: 12.3e9, total: 45.6e9, eta: 180 } })),
    "Copiando al NAS · 12,3 de 45,6 GB · quedan 3 min",
  );
});

test("panelBadge distingue cola, etapas, copia y fallo", () => {
  assert.deepEqual(panelBadge(torrent({ process_stage: "queued", process_queue_pos: 2 })), {
    label: "En cola · n.º 2",
    tone: "neutral",
  });
  assert.deepEqual(panelBadge(torrent({ process_stage: "sync" })), {
    label: "Sincronizando subtítulos…",
    tone: "accent",
  });
  assert.deepEqual(panelBadge(torrent({ process_stage: "moving", process_progress: { copied: 27, total: 100 } })), {
    label: `Copiando 27${NARROW}%`,
    tone: "accent",
  });
  assert.deepEqual(panelBadge(torrent({ process_error: "x" })), { label: "No se pudo procesar", tone: "danger" });
  assert.equal(panelBadge(torrent()), null);
  assert.equal(panelBadge(null), null);
});

test("planBatch separa procesables, con año, sin año y omitidas", () => {
  const ok = torrent({ id: "a" });
  const noYear = torrent({ id: "b", movie: { title: "B", year: null, folder: "B" } });
  const queued = torrent({ id: "c", process_stage: "queued" });
  const shared = torrent({ id: "d", kind: "compartir" });
  const plan = planBatch([ok, queued, noYear, shared]);
  assert.deepEqual(plan.eligible.map((t) => t.id), ["a", "b"]);
  assert.deepEqual(plan.sendable.map((t) => t.id), ["a"]);
  assert.deepEqual(plan.noYear.map((t) => t.id), ["b"]);
  assert.equal(plan.skipped, 2);
});

test("planBatch deja pasar una serie sin año y no una película sin año", () => {
  const series = torrent({ id: "s", movie: { title: "Serie", year: null, folder: "Serie", series: true } });
  const movie = torrent({ id: "m", movie: { title: "Peli", year: null, folder: "Peli" } });
  const plan = planBatch([series, movie]);
  assert.deepEqual(plan.sendable.map((t) => t.id), ["s"]);
  assert.deepEqual(plan.noYear.map((t) => t.id), ["m"]);
});

test("planBatch conserva el orden recibido y admite lista vacía", () => {
  const plan = planBatch([torrent({ id: "z" }), torrent({ id: "a" })]);
  assert.deepEqual(plan.eligible.map((t) => t.id), ["z", "a"]);
  assert.deepEqual(planBatch([]), { eligible: [], sendable: [], noYear: [], skipped: 0 });
});

test("skippedText concuerda en singular y plural", () => {
  assert.equal(skippedText(0), "");
  assert.equal(skippedText(1), "No se incluye 1 seleccionada que no se puede procesar ahora.");
  assert.equal(skippedText(2), "No se incluyen 2 seleccionadas que no se pueden procesar ahora.");
});

test("batchToast: todo en cola es éxito", () => {
  const results = [
    { id: "a", ok: true, message: "" },
    { id: "b", ok: true, message: "" },
    { id: "c", ok: true, message: "" },
  ];
  assert.deepEqual(batchToast(results, (id) => id), { level: "success", title: "3 en cola" });
});

test("batchToast: con fallos lista hasta 3 y cuenta el resto", () => {
  const results = [{ id: "a", ok: true, message: "" }];
  for (const id of ["b", "c", "d", "e"]) results.push({ id, ok: false, message: `mal ${id}` });
  const toast = batchToast(results, (id) => id.toUpperCase());
  assert.equal(toast.level, "error");
  assert.equal(toast.title, "1 de 5 en cola");
  assert.equal(toast.message, ["Falló «B»: mal b", "Falló «C»: mal c", "Falló «D»: mal d", "y 1 más"].join("\n"));
});

test("remainingSelection deja fallidas y sin año; vacío si todo fue bien", () => {
  const results = [
    { id: "a", ok: true, message: "" },
    { id: "b", ok: false, message: "x" },
  ];
  assert.deepEqual(remainingSelection(results, ["n"]), ["b", "n"]);
  assert.deepEqual(remainingSelection([{ id: "a", ok: true, message: "" }], []), []);
});

test("isYearMessage reconoce los mensajes que hablan del año", () => {
  assert.equal(isYearMessage("Año no válido."), true);
  assert.equal(isYearMessage("No encuentro el año en el nombre: procésala sola y escríbelo."), true);
  assert.equal(isYearMessage("Ya está en la cola de procesado."), false);
  assert.equal(isYearMessage(null), false);
});

test("planBatch deja las sin año en su sitio dentro de eligible", () => {
  const noYear = { movie: { title: "B", year: null, folder: "B" } };
  const plan = planBatch([torrent({ id: "a" }), torrent({ id: "b", ...noYear }), torrent({ id: "c" })]);
  assert.deepEqual(plan.eligible.map((t) => t.id), ["a", "b", "c"]);
});

test("submitState exige destino en todos los modos", () => {
  const movie = torrent();
  const series = torrent({ movie: { title: "Serie", year: null, folder: "Serie", series: true } });
  assert.deepEqual(submitState({ single: true, sendable: [movie] }, null, "2024"), {
    ok: false,
    title: "Elige el destino y escribe el año",
  });
  assert.deepEqual(submitState({ single: true, sendable: [movie] }, 1, "2024"), { ok: true, title: "" });
  assert.deepEqual(submitState({ single: false, sendable: [movie] }, null, ""), {
    ok: false,
    title: "Elige el destino",
  });
  assert.deepEqual(submitState({ single: false, sendable: [movie] }, 1, ""), { ok: true, title: "" });
  assert.deepEqual(submitState({ single: false, sendable: [] }, 1, ""), {
    ok: false,
    title: "Ninguna tiene año: procésalas de una en una",
  });
});

test("submitState admite una serie sin año con destino elegido", () => {
  const series = torrent({ movie: { title: "Serie", year: null, folder: "Serie", series: true } });
  assert.deepEqual(submitState({ single: true, sendable: [series] }, 1, ""), { ok: true, title: "" });
  assert.deepEqual(submitState({ single: true, sendable: [series] }, null, ""), {
    ok: false,
    title: "Elige el destino",
  });
});

test("submitState ignora el año de una serie aunque llegue", () => {
  const series = torrent({ movie: { title: "Serie", year: 2026, folder: "Serie", series: true } });
  assert.deepEqual(submitState({ single: true, sendable: [series] }, 1, "20"), { ok: true, title: "" });
  assert.deepEqual(submitState({ single: true, sendable: [series] }, 1, "2024"), { ok: true, title: "" });
});

test("destinationPayload de local no manda usuario ni contraseña", () => {
  assert.deepEqual(
    destinationPayload(
      { label: "  Pelis  ", kind: "local", path: " /mnt/pelis ", username: "u", password: "p" },
      null,
    ),
    { label: "Pelis", kind: "local", path: "/mnt/pelis" },
  );
});

test("destinationPayload de Samba manda usuario y solo la contraseña escrita", () => {
  assert.deepEqual(
    destinationPayload(
      { label: "NAS", kind: "smb", path: " //nas/pelis ", username: " usuario ", password: "" },
      null,
    ),
    { label: "NAS", kind: "smb", path: "//nas/pelis", username: "usuario" },
  );
  assert.deepEqual(
    destinationPayload(
      { label: "NAS", kind: "smb", path: "//nas/pelis", username: "", password: "secreto" },
      { username: "viejo" },
    ),
    { label: "NAS", kind: "smb", path: "//nas/pelis", username: "", password: "secreto" },
  );
  assert.deepEqual(
    destinationPayload(
      { label: "NAS", kind: "smb", path: "//nas/pelis", username: "", password: "" },
      { username: "viejo" },
    ),
    { label: "NAS", kind: "smb", path: "//nas/pelis", username: "" },
  );
});

test("validResults exige un array con un resultado por id", () => {
  const results = [{ id: "a", ok: true, message: "" }];
  assert.equal(validResults({ results }, 1), results);
  assert.throws(() => validResults({}, 1), /Respuesta inesperada/);
  assert.throws(() => validResults(null, 1), /Respuesta inesperada/);
  assert.throws(() => validResults({ results: "x" }, 1), /Respuesta inesperada/);
  assert.throws(() => validResults({ results }, 2), /Respuesta inesperada/);
});
