// Procesar película o serie (docs/UI.md §7.11): diálogo de destino, de un
// título o de un lote, y gestión de las carpetas de destino. Solo encola en el
// servidor (POST /api/process); el resto del flujo llega en process_stage con
// cada delta del SSE.
// Módulo ES con DOM; lo usan list.js y details.js.

import * as api from "./api.js";
import * as state from "./state.js";
import { toast } from "./toast.js";

const MIN_YEAR = 1900;
const MAX_YEAR = 2100;
const RUNNING_STAGES = ["subs", "sync", "moving"];
const MAX_LISTED_FAILURES = 3;
// Espacio fino no separable antes de "%" (docs/UI.md §1.4).
const NARROW = "\u202f";

const pad2 = (n) => String(n).padStart(2, "0");

let opener = null; // elemento al que devolver el foco
let openerId = null;
let openerKind = "row"; // selbar | panel | row
let ctx = null; // {single, sendable, noYear, skipped, onDone} del diálogo abierto
let destination = null; // id del destino elegido
let destinationList = [];
let destinationsLoading = false;
let managing = false;
let destinationFormOpen = false;
let editingDestination = null;
let destFormKind = "local";
let submitting = false;
let savingDestination = false;
let suppressRestore = false;
let bound = false;

const $ = (id) => document.getElementById(id);
const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

// Condición única de docs/UI.md §7.11: puntual terminado, fuera de la cola de
// procesado y sin moverse. Con process_error se puede reintentar.
export function canProcess(t) {
  return (
    Boolean(t) &&
    t.kind === "puntual" &&
    t.finished_at != null &&
    t.process_stage == null &&
    t.state !== "moving" &&
    t.state !== "error" &&
    !t.guard
  );
}

// Botón «Mover igualmente» (docs/UI.md §7.11): hay un subtítulo revisado
// esperando a que se mueva el título, sin buscarlo ni sincronizarlo otra vez.
export function canForceMove(t) {
  return (
    Boolean(t) &&
    t.process_unsynced === true &&
    t.process_stage == null &&
    t.state !== "moving" &&
    t.state !== "error" &&
    !t.guard
  );
}

function forceName(t) {
  return t?.movie?.title || t?.movie?.folder || t?.name || "";
}

// Mueve los títulos con el subtítulo ya revisado (docs/UI.md §7.11).
export async function forceMove(ids) {
  if (!Array.isArray(ids) || ids.length === 0) return;
  let results;
  try {
    results = validResults(
      await api.request("POST", "/api/process/force", { ids }),
      ids.length,
    );
  } catch (error) {
    toast({ level: "error", title: "No se pudo mover", message: error.message });
    return;
  }
  for (const result of results) {
    if (result.ok) {
      toast({
        level: "success",
        title: `Moviendo ${forceName(state.get(result.id))} a la biblioteca`,
      });
    } else {
      toast({ level: "error", title: result.message || "No se pudo mover" });
    }
  }
}

// true si el servidor está trabajando en este título (no solo en cola).
export function isRunning(t) {
  return Boolean(t) && RUNNING_STAGES.includes(t.process_stage);
}

// Año válido según docs/UI.md §7.11.1a: cuatro cifras entre 1900 y 2100.
export function isValidYear(value) {
  const text = String(value ?? "").trim();
  if (!/^\d{4}$/.test(text)) return false;
  const n = Number(text);
  return n >= MIN_YEAR && n <= MAX_YEAR;
}

// Texto del destino de una película (docs/UI.md §7.11.1a). `year` nulo → «????».
export function destinationText(dest, folder, year) {
  return `${dest}\\${year == null ? "????" : year}\\${folder}`;
}

// Texto del destino de una serie (docs/UI.md §7.11): sin año y con la primera
// temporada, que es la que se conoce al abrir el diálogo.
export function seriesDestinationText(shown, title) {
  const name = String(title ?? "");
  return `${shown}\\${name}\\${name} S01`;
}

// ¿El mensaje del servidor habla del año? Entonces se repite bajo el campo.
export function isYearMessage(message) {
  return /año/i.test(String(message ?? ""));
}

// Estado de la fila por etapa (docs/UI.md §7.6). Null sin process_stage.
// Con process_episodes, subs y sync indican el episodio en curso.
export function stageStatus(t) {
  switch (t?.process_stage) {
    case "queued":
      return {
        icon: "i-clock",
        tone: "text-2",
        label: t.process_queue_pos == null ? "En cola" : `En cola · n.º ${t.process_queue_pos}`,
      };
    case "subs":
      return {
        icon: "i-film",
        tone: "accent",
        label: t.process_episodes
          ? `Buscando subtítulos · episodio ${t.process_episodes.done + 1} de ${t.process_episodes.total}…`
          : "Buscando subtítulos…",
      };
    case "sync":
      return {
        icon: "i-film",
        tone: "accent",
        label: t.process_episodes
          ? `Sincronizando · episodio ${t.process_episodes.done + 1} de ${t.process_episodes.total}…`
          : "Sincronizando subtítulos…",
      };
    case "moving":
      return { icon: "i-film", tone: "accent", label: "Procesando…" };
    default:
      return null;
  }
}

// GB de la copia al destino: bytes / 1e9 con un decimal y coma, sin unidad (la
// unidad se escribe una sola vez: «12,3 de 45,6 GB»). docs/UI.md §7.11.
export function copyGB(n) {
  if (n == null || !Number.isFinite(n) || n < 0) {
    return "—";
  }
  return (n / 1e9).toLocaleString("es-ES", {
    minimumFractionDigits: 1,
    maximumFractionDigits: 1,
  });
}

// Fracción 0..1 copiada; 0 si no hay total. docs/UI.md §7.11.
export function copyFraction(copied, total) {
  if (!Number.isFinite(copied) || !Number.isFinite(total) || total <= 0) {
    return 0;
  }
  return Math.max(0, Math.min(1, copied / total));
}

// Porcentaje entero de la copia (truncado); 0 si total == 0. docs/UI.md §7.11.
export function copyPercent(copied, total) {
  const p = total > 0 && Number.isFinite(copied) ? Math.floor((copied * 100) / total) : 0;
  return `${p}${NARROW}%`;
}

// Tiempo restante de la copia (docs/UI.md §7.11).
export function copyRemaining(eta, copied) {
  if (eta == null || !Number.isFinite(eta) || !copied) {
    return "calculando…";
  }
  if (eta < 60) {
    return "quedan menos de 1 min";
  }
  const totalMin = Math.ceil(eta / 60);
  if (eta < 3600) {
    return `quedan ${totalMin} min`;
  }
  return `quedan ${Math.floor(totalMin / 60)} h ${pad2(totalMin % 60)} min`;
}

// Línea de estado de la fila con copia en curso (docs/UI.md §7.4).
export function copyStatus(progress) {
  if (!progress) {
    return "Procesando…";
  }
  return (
    `Copiando al NAS · ${copyGB(progress.copied)} de ${copyGB(progress.total)} GB · ` +
    copyRemaining(progress.eta, progress.copied)
  );
}

// Línea de estado de una fila en curso (subs, sync o moving), docs/UI.md §7.4.
export function runningStatus(t) {
  if (t?.process_stage === "moving") return copyStatus(t.process_progress);
  return stageStatus(t)?.label ?? "";
}

// Insignia del panel (docs/UI.md §7.11.3 y §8). tone: neutral | accent | danger.
// Null si no hay nada que mostrar de procesado.
export function panelBadge(t) {
  if (!t) return null;
  if (t.process_stage === "moving" && t.process_progress) {
    const p = t.process_progress;
    return { label: `Copiando ${copyPercent(p.copied, p.total)}`, tone: "accent" };
  }
  const status = stageStatus(t);
  if (status) return { label: status.label, tone: t.process_stage === "queued" ? "neutral" : "accent" };
  if (t.process_error != null) return { label: "No se pudo procesar", tone: "danger" };
  return null;
}

const isSeries = (t) => Boolean(t?.movie?.series);

// Reparto de una selección para el modo lote (docs/UI.md §7.11.1b): las que
// cumplen canProcess (en el orden recibido), cuáles de ellas se pueden enviar
// y cuántas se quedan fuera. Las series no necesitan año.
export function planBatch(list) {
  const eligible = list.filter(canProcess);
  return {
    eligible,
    sendable: eligible.filter((t) => isSeries(t) || t.movie?.year != null),
    noYear: eligible.filter((t) => !isSeries(t) && t.movie?.year == null),
    skipped: list.length - eligible.length,
  };
}

// Nota bajo la lista del lote (docs/UI.md §7.11.1b). Vacía si no hay omitidas.
export function skippedText(n) {
  if (n <= 0) return "";
  return n === 1
    ? "No se incluye 1 seleccionada que no se puede procesar ahora."
    : `No se incluyen ${n} seleccionadas que no se pueden procesar ahora.`;
}

// Toast del resultado de un lote (docs/UI.md §7.11.2). `nameOf(id)` da el
// nombre que se muestra de cada título.
export function batchToast(results, nameOf) {
  const failed = results.filter((r) => !r.ok);
  if (!failed.length) {
    return { level: "success", title: `${results.length} en cola` };
  }
  const lines = failed
    .slice(0, MAX_LISTED_FAILURES)
    .map((r) => `Falló «${nameOf(r.id)}»: ${r.message}`);
  if (failed.length > MAX_LISTED_FAILURES) {
    lines.push(`y ${failed.length - MAX_LISTED_FAILURES} más`);
  }
  return {
    level: "error",
    title: `${results.length - failed.length} de ${results.length} en cola`,
    message: lines.join("\n"),
  };
}

// Ids que quedan seleccionados tras un lote: los fallidos y los que se
// quedaron fuera por no tener año. Vacío si todo fue bien.
export function remainingSelection(results, noYearIds) {
  return [...results.filter((r) => !r.ok).map((r) => r.id), ...noYearIds];
}

// Estado del botón Procesar (docs/UI.md §7.11). `context` es el ctx del
// diálogo; `destination` el id elegido; `year` el texto del campo Año.
export function submitState(context, destination, year) {
  if (!context) return { ok: false, title: "" };
  if (context.single) {
    const series = isSeries(context.sendable[0]);
    if (destination == null) {
      return { ok: false, title: series ? "Elige el destino" : "Elige el destino y escribe el año" };
    }
    if (series) {
      // En las series no hay campo Año: se ignora lo que llegue.
      return { ok: true, title: "" };
    }
    if (!isValidYear(year)) return { ok: false, title: "Elige el destino y escribe el año" };
    return { ok: true, title: "" };
  }
  if (destination == null) return { ok: false, title: "Elige el destino" };
  if (context.sendable.length === 0) {
    return { ok: false, title: "Ninguna tiene año: procésalas de una en una" };
  }
  return { ok: true, title: "" };
}

// Cuerpo de POST/PUT de un destino (docs/UI.md §7.11): local no lleva usuario
// ni contraseña; Samba lleva usuario y contraseña solo si se escribió una.
export function destinationPayload(form, editing) {
  const kind = form?.kind === "smb" ? "smb" : "local";
  const body = {
    label: String(form?.label ?? "").trim(),
    kind,
    path: String(form?.path ?? "").trim(),
  };
  if (kind === "smb") {
    body.username = String(form?.username ?? editing?.username ?? "").trim();
    const password = form?.password ?? "";
    if (password !== "") body.password = password;
  }
  return body;
}

function folderOf(t) {
  return t.movie?.folder || t.name;
}

function selectedDestination() {
  return destinationList.find((d) => Number(d.id) === Number(destination)) || null;
}

function focusOpener() {
  if (opener?.isConnected) {
    opener.focus();
    return;
  }
  const row = openerId ? `.row[data-id="${CSS.escape(openerId)}"]` : null;
  const byKind = {
    selbar: ['#selbar [data-bulk="process"]'],
    panel: ['#details [data-action="process"]'],
    row: row ? [`${row} [data-action="process"]`, `${row} .row-open`] : [],
  };
  for (const selector of byKind[openerKind]) {
    const el = document.querySelector(selector);
    if (el) {
      el.focus();
      return;
    }
  }
}

// De dónde vino la apertura, para devolver el foco aunque el botón se repinte.
function kindOf(openerEl) {
  if (openerEl?.dataset?.bulk === "process") return "selbar";
  if (openerEl?.closest?.("#details")) return "panel";
  return "row";
}

// Diálogo de un título (docs/UI.md §7.11.1a).
export function open(t, openerEl) {
  if (!canProcess(t) || document.querySelector("dialog[open]")) return;
  showDialog({ single: true, sendable: [t], noYear: [], skipped: 0, onDone: null }, openerEl, t.id);
}

// Diálogo del lote (docs/UI.md §7.11.1b). `onDone(results, noYearIds)` se
// llama al cerrar tras enviar; con una sola elegible abre el de un título.
export function openBatch(list, openerEl, onDone) {
  const plan = planBatch(list);
  if (plan.eligible.length === 0 || document.querySelector("dialog[open]")) return;
  if (plan.eligible.length === 1) {
    open(plan.eligible[0], openerEl);
    return;
  }
  showDialog({ single: false, ...plan, onDone }, openerEl, plan.eligible[0].id);
}

function showDialog(context, openerEl, firstId) {
  bind();
  ctx = context;
  opener = openerEl || null;
  openerKind = kindOf(openerEl);
  openerId = firstId;
  destination = null;
  destinationList = [];
  destinationsLoading = true;
  managing = false;
  destinationFormOpen = false;
  editingDestination = null;
  destFormKind = "local";
  submitting = false;
  savingDestination = false;
  suppressRestore = false;

  $("process-view").hidden = false;
  $("process-manage").hidden = true;
  $("process-foot").hidden = false;
  $("process-back").hidden = true;
  $("process-single").hidden = !ctx.single;
  $("process-batch").hidden = ctx.single;
  $("process-error").hidden = true;
  $("process-year-error").hidden = true;
  if (ctx.single) fillSingle(ctx.sendable[0]);
  else fillBatch();
  updateTitle();
  renderDestinations();
  updateDest();
  updateSubmit();

  const dialog = $("process");
  dialog.showModal();
  if (!ctx.single) {
    const list = $("process-list");
    list.tabIndex = list.scrollHeight > list.clientHeight ? 0 : -1;
  }
  focusInitial();
  loadDestinations().then(() => {
    const active = document.activeElement;
    if (
      ctx &&
      (!active || active === document.body || ["process-close", "process-manage-open", "process-add-dest"].includes(active.id))
    ) {
      focusInitial();
    }
  });
}

function focusInitial() {
  if (!ctx) return;
  const t = ctx.single ? ctx.sendable[0] : null;
  if (ctx.single && !isSeries(t) && !isValidYear(yearValue())) {
    $("process-year").focus();
    return;
  }
  focusDestinations();
}

function focusDestinations() {
  const group = $("process-dest-group");
  if (!group.hidden) {
    const button = group.querySelector('[role="radio"][tabindex="0"]') || group.querySelector('[role="radio"]');
    if (button) {
      button.focus();
      return;
    }
  }
  $("process-manage-open")?.focus();
}

function updateTitle() {
  if (managing) {
    $("process-title").textContent = "Carpetas de destino";
    return;
  }
  if (!ctx) return;
  if (ctx.single) {
    $("process-title").textContent = isSeries(ctx.sendable[0]) ? "Procesar serie" : "Procesar película";
    return;
  }
  const total = ctx.eligible.length;
  const mixed = ctx.eligible.some(isSeries);
  $("process-title").innerHTML = mixed
    ? `Procesar <span class="num">${total}</span>`
    : `Procesar <span class="num">${total}</span> películas`;
}

function fillSingle(t) {
  const series = isSeries(t);
  const folder = folderOf(t);
  const name = $("process-name");
  name.textContent = folder;
  name.title = folder;
  const year = t.movie?.year;
  const yearField = $("process-year").closest(".field");
  if (yearField) yearField.hidden = series;
  $("process-year").value = series || year == null ? "" : String(year);
  $("process-year-help").hidden = series || year != null;
  $("process-warn-sync").textContent = series
    ? "Se busca y sincroniza el subtítulo de cada episodio; en la carpeta de destino quedan los vídeos y sus .srt por temporadas."
    : "El subtítulo en español se busca y se sincroniza en segundo plano. Si no hay ninguno con sincronía fiable, la película se queda en Descargado, marcada con el motivo y sin moverse.";
}

function fillBatch() {
  const total = ctx.eligible.length;
  const mixed = ctx.eligible.some(isSeries);
  $("process-list-label").textContent = `${mixed ? "Títulos" : "Películas"} (${total})`;
  $("process-list").innerHTML = ctx.eligible
    .map((t) => {
      const folder = esc(folderOf(t));
      let tail = "";
      if (t.movie?.year != null) {
        tail = `<span class="process-item-year num">${esc(t.movie.year)}</span>`;
      } else if (!isSeries(t)) {
        tail = `<span class="badge tone-warning tone-warning-soft process-item-year">sin año: procésala sola</span>`;
      }
      return `<li class="process-item"><span class="process-item-name" title="${folder}">${folder}</span>${tail}</li>`;
    })
    .join("");
  const skipped = $("process-skipped");
  skipped.textContent = skippedText(ctx.skipped);
  skipped.hidden = ctx.skipped === 0;
  $("process-noyear").hidden = ctx.sendable.length > 0;
  $("process-warn-sync").textContent =
    "Cada película busca y sincroniza su subtítulo en español en segundo plano, una detrás de otra. Si no hay subtítulo con sincronía fiable, esa película se queda en Descargado, marcada con el motivo y sin moverse.";
}

// Pide los destinos cada vez que se abre el diálogo o se vuelve a la vista de
// procesar (docs/UI.md §7.11). Conserva la elección si sigue existiendo; si la
// petición falla, conserva también la lista y la elección anteriores.
async function loadDestinations() {
  destinationsLoading = true;
  renderDestinations();
  if (managing && !destinationFormOpen) renderDestinationList();
  try {
    const data = await api.request("GET", "/api/destinations");
    destinationList = Array.isArray(data?.destinations) ? data.destinations : [];
    destinationsLoading = false;
    if (destination != null && !destinationList.some((d) => Number(d.id) === Number(destination))) {
      destination = null;
    }
    if (ctx) {
      $("process-error").hidden = true;
      renderDestinations();
      updateDest();
      updateSubmit();
    }
    if (managing && !destinationFormOpen) renderDestinationList();
    return true;
  } catch (error) {
    destinationsLoading = false;
    if (ctx) {
      renderDestinations();
      updateDest();
      updateSubmit();
    }
    if (managing && !destinationFormOpen) renderDestinationList();
    toast({
      level: "error",
      title: "No se pudieron cargar los destinos",
      message: error.message,
    });
    return false;
  }
}

function renderDestinations() {
  const group = $("process-dest-group");
  if (!group) return;
  const loading = $("process-dest-loading");
  const empty = $("process-dest-empty");
  const add = $("process-add-dest");
  group.hidden = destinationsLoading || destinationList.length === 0;
  loading.hidden = !destinationsLoading;
  empty.hidden = destinationsLoading || destinationList.length > 0;
  add.hidden = destinationsLoading || destinationList.length > 0;
  if (destinationsLoading || destinationList.length === 0) {
    group.innerHTML = "";
    return;
  }
  const hasSelection = destinationList.some((d) => Number(d.id) === Number(destination));
  group.innerHTML = destinationList
    .map((d, index) => {
      const on = hasSelection && Number(d.id) === Number(destination);
      const tabIndex = on || (!hasSelection && index === 0) ? 0 : -1;
      return `<button type="button" role="radio" data-dest="${esc(d.id)}" aria-checked="${on}" tabindex="${tabIndex}" title="${esc(d.shown)}">${esc(d.label)}</button>`;
    })
    .join("");
}

function selectDestination(value) {
  const id = Number(value);
  if (!destinationList.some((d) => Number(d.id) === id)) return;
  destination = id;
  for (const btn of $("process-dest-group").querySelectorAll("[data-dest]")) {
    const on = Number(btn.dataset.dest) === id;
    btn.setAttribute("aria-checked", String(on));
    btn.tabIndex = on ? 0 : -1;
  }
  updateDest();
  updateSubmit();
}

function yearValue() {
  return $("process-year").value.trim();
}

function validateYear(show) {
  if (!show) {
    $("process-year-error").hidden = true;
    return true;
  }
  const error = $("process-year-error");
  const value = yearValue();
  if (ctx?.single && isSeries(ctx.sendable[0])) {
    error.hidden = true;
    return true;
  }
  if (!value) {
    error.textContent = "Escribe el año de la película.";
    error.hidden = false;
    return false;
  }
  if (!isValidYear(value)) {
    error.textContent = "El año debe tener 4 cifras, entre 1900 y 2100.";
    error.hidden = false;
    return false;
  }
  error.hidden = true;
  return true;
}

// Caja de ruta final (docs/UI.md §7.11.1a y 1b). El contenido va aislado en
// <bdi dir="ltr"> para que el recorte por la izquierda no reordene la ruta.
function updateDest() {
  const box = $("process-dest");
  const dest = selectedDestination();
  if (!dest) {
    box.textContent = "Elige un destino para ver la ruta.";
    box.classList.add("muted");
    box.classList.remove("rtl");
    box.removeAttribute("title");
    return;
  }
  box.classList.remove("muted");
  box.classList.add("rtl");
  const shown = dest.shown || "";
  if (!ctx.single) {
    box.innerHTML = `<bdi dir="ltr">${esc(shown)}<span class="tone-text-2">${esc("\\<año>\\<carpeta>")}</span></bdi>`;
    box.title = `${shown}\\<año>\\<carpeta>`;
    return;
  }
  const t = ctx.sendable[0];
  if (isSeries(t)) {
    const text = seriesDestinationText(shown, t.movie?.title || folderOf(t));
    box.innerHTML = `<bdi dir="ltr">${esc(text)}</bdi>`;
    box.title = text;
    return;
  }
  const folder = folderOf(t);
  const valid = isValidYear(yearValue());
  const text = destinationText(shown, folder, valid ? yearValue() : null);
  if (valid) {
    box.innerHTML = `<bdi dir="ltr">${esc(text)}</bdi>`;
  } else {
    // El tramo del año inválido va en --text-2 (docs/UI.md §7.11.1a).
    box.innerHTML = `<bdi dir="ltr">${esc(`${shown}\\`)}<span class="tone-text-2">????</span>${esc(`\\${folder}`)}</bdi>`;
  }
  box.title = text;
}

function submitLabel() {
  const text = ctx.single ? "Procesar" : `Procesar <span class="num">${ctx.sendable.length}</span>`;
  return `${icon("i-film", "i-sm")}<span>${text}</span>`;
}

function updateSubmit() {
  if (!ctx) return;
  const { ok, title } = submitState(ctx, destination, yearValue());
  const submit = $("process-submit");
  submit.disabled = !ok || submitting;
  submit.title = ok ? "" : title;
  if (!submitting) submit.innerHTML = submitLabel();
}

function setFormDisabled(disabled) {
  for (const el of $("process-form").querySelectorAll("input, button")) {
    if (el.id === "process-submit") continue;
    el.disabled = disabled;
  }
  const submit = $("process-submit");
  submit.setAttribute("aria-busy", String(disabled));
  if (disabled) {
    submit.disabled = true;
    submit.innerHTML = `${icon("i-spinner", "i-sm spinner")}<span>Procesando…</span>`;
  } else {
    updateSubmit();
  }
}

function closeDialog() {
  if (savingDestination) return;
  const dialog = $("process");
  if (dialog.open) dialog.close();
}

function onDialogClose() {
  if (!suppressRestore) focusOpener();
  suppressRestore = false;
  ctx = null;
  destination = null;
  destinationList = [];
  destinationsLoading = false;
  managing = false;
  destinationFormOpen = false;
  editingDestination = null;
  submitting = false;
  savingDestination = false;
  $("dest-password").value = "";
  setFormDisabled(false);
}

function showError(message) {
  const box = $("process-error");
  box.hidden = false;
  box.innerHTML = `${icon("i-alert", "i-sm")}<span>${esc(message)}</span>`;
  if (ctx?.single && isYearMessage(message)) {
    const error = $("process-year-error");
    error.textContent = message;
    error.hidden = false;
  }
}

function payload() {
  const ids = ctx.sendable.map((t) => t.id);
  const years = {};
  for (const t of ctx.sendable) {
    if (!ctx.single) {
      if (t.movie?.year != null) years[t.id] = t.movie.year;
      continue;
    }
    if (isSeries(t)) continue;
    years[t.id] = Number(yearValue());
  }
  return { ids, destination, years };
}

// Envía la cola: la respuesta es inmediata (solo encola). docs/UI.md §7.11.2.
async function onSubmit(event) {
  event.preventDefault();
  if (managing) {
    if (destinationFormOpen) saveDestination();
    return;
  }
  if (submitting || !ctx || !submitState(ctx, destination, yearValue()).ok) return;
  if (ctx.single && !validateYear(true)) {
    $("process-year").focus();
    return;
  }
  const sent = ctx;
  const body = payload();
  submitting = true;
  $("process-error").hidden = true;
  setFormDisabled(true);
  let results;
  try {
    results = validResults(await api.request("POST", "/api/process", body), body.ids.length);
  } catch (error) {
    submitting = false;
    setFormDisabled(false);
    showError(error.message);
    $("process-submit").focus();
    return;
  }
  if (sent.single) finishSingle(sent, results[0]);
  else finishBatch(sent, results);
}

// Una respuesta sin results (uno por id enviado) es un error, no un éxito.
export function validResults(data, expected) {
  if (!Array.isArray(data?.results) || data.results.length !== expected) {
    throw new Error("Respuesta inesperada del servidor: recarga la página y comprueba la cola.");
  }
  return data.results;
}

function finishSingle(sent, result) {
  const t = sent.sendable[0];
  if (!result.ok) {
    submitting = false;
    setFormDisabled(false);
    showError(result.message);
    $("process-submit").focus();
    return;
  }
  suppressRestore = true;
  closeDialog();
  document.querySelector(`.row[data-id="${CSS.escape(t.id)}"] .row-open`)?.focus();
  toast({ level: "success", title: `«${folderOf(t)}» en cola` });
}

function finishBatch(sent, results) {
  const names = new Map(sent.sendable.map((t) => [t.id, folderOf(t)]));
  suppressRestore = true;
  closeDialog();
  const note = batchToast(results, (id) => names.get(id) ?? id);
  toast(note);
  sent.onDone?.(results, sent.noYear.map((t) => t.id));
}

// --- Gestión de destinos (docs/UI.md §7.11) --------------------------------

function showManagement(directForm) {
  managing = true;
  destinationFormOpen = false;
  editingDestination = null;
  $("process-view").hidden = true;
  $("process-manage").hidden = false;
  $("process-foot").hidden = true;
  $("process-back").hidden = false;
  updateTitle();
  hideDestinationError();
  if (directForm) {
    showDestinationForm(null);
    return;
  }
  renderDestinationList();
  loadDestinations();
  $("process-back").focus();
}

// Vuelve a la vista de procesar con los destinos recargados y la elección
// conservada si sigue existiendo (docs/UI.md §7.11).
function showProcessView() {
  if (savingDestination) return;
  managing = false;
  destinationFormOpen = false;
  editingDestination = null;
  $("dest-password").value = "";
  $("process-manage").hidden = true;
  $("process-view").hidden = false;
  $("process-foot").hidden = false;
  $("process-back").hidden = true;
  updateTitle();
  loadDestinations().then(() => {
    if (!managing && ctx) focusDestinations();
  });
}

function destinationRowHtml(d) {
  const samba =
    d.kind === "smb"
      ? `<span class="plugin-meta">Samba · ${d.username ? `usuario ${esc(d.username)}` : "invitado"}</span>`
      : "";
  return (
    `<div class="plugin-row" data-dest-id="${esc(d.id)}">` +
    `<div class="plugin-info"><span class="plugin-name">${esc(d.label)}</span>` +
    `<span class="plugin-url mono">${esc(d.shown || d.path || "")}</span>${samba}</div>` +
    `<button type="button" class="icon-btn" data-dest-edit="${esc(d.id)}" aria-label="Editar" title="Editar">${icon("i-edit")}</button>` +
    `<button type="button" class="icon-btn danger-hover" data-dest-remove="${esc(d.id)}" aria-label="Quitar" title="Quitar">${icon("i-trash")}</button>` +
    `</div>`
  );
}

function renderDestinationList() {
  if (destinationFormOpen) return;
  const list = $("process-dest-list");
  list.hidden = false;
  $("process-dest-add").hidden = false;
  $("process-dest-form").hidden = true;
  if (destinationsLoading) {
    list.innerHTML = `<p class="help">Cargando destinos…</p>`;
    return;
  }
  list.innerHTML = destinationList.length
    ? destinationList.map(destinationRowHtml).join("")
    : `<p class="help">Aún no hay carpetas de destino.</p>`;
}

function showDestinationForm(d) {
  destinationFormOpen = true;
  editingDestination = d || null;
  destFormKind = d?.kind === "smb" ? "smb" : "local";
  $("process-dest-list").hidden = true;
  $("process-dest-add").hidden = true;
  $("process-dest-form").hidden = false;
  $("dest-label").value = d?.label || "";
  $("dest-path").value = d?.path || "";
  $("dest-username").value = d?.username || "";
  $("dest-password").value = "";
  $("dest-password").placeholder = d?.has_password ? "Sin cambios" : "";
  renderDestinationKind();
  hideDestinationError();
  resetDestinationSave();
  $("dest-label").focus();
}

function showDestinationList() {
  if (savingDestination) return;
  destinationFormOpen = false;
  editingDestination = null;
  $("process-dest-form").hidden = true;
  renderDestinationList();
  $("process-back").focus();
}

function renderDestinationKind() {
  const group = $("dest-kind");
  for (const button of group.querySelectorAll("[data-kind]")) {
    const on = button.dataset.kind === destFormKind;
    button.setAttribute("aria-checked", String(on));
    button.tabIndex = on ? 0 : -1;
  }
  const samba = destFormKind === "smb";
  $("dest-path").placeholder = samba ? "//nas/recurso/carpeta" : "/mnt/peliculas";
  $("dest-path-help").textContent = samba
    ? "También vale \\\\nas\\recurso\\carpeta."
    : "Ruta en el servidor donde corre orxata.";
  $("dest-smb-fields").hidden = !samba;
}

function selectDestinationKind(kind) {
  if (kind !== "local" && kind !== "smb") return;
  destFormKind = kind;
  renderDestinationKind();
}

function hideDestinationError() {
  const error = $("dest-error");
  error.hidden = true;
  error.textContent = "";
}

function showDestinationError(message) {
  const error = $("dest-error");
  error.textContent = message;
  error.hidden = false;
}

function resetDestinationSave() {
  const save = $("dest-save");
  save.disabled = false;
  save.textContent = "Guardar";
}

async function saveDestination() {
  if (savingDestination || !destinationFormOpen) return;
  const body = destinationPayload(
    {
      label: $("dest-label").value,
      kind: destFormKind,
      path: $("dest-path").value,
      username: $("dest-username").value,
      password: $("dest-password").value,
    },
    editingDestination,
  );
  savingDestination = true;
  const save = $("dest-save");
  save.disabled = true;
  save.textContent = "Comprobando…";
  hideDestinationError();
  try {
    if (editingDestination) {
      await api.request("PUT", `/api/destinations/${encodeURIComponent(editingDestination.id)}`, body);
    } else {
      await api.request("POST", "/api/destinations", body);
    }
    editingDestination = null;
    const reloaded = await loadDestinations();
    savingDestination = false;
    resetDestinationSave();
    showDestinationList();
    if (reloaded) toast({ level: "success", title: "Destino guardado" });
  } catch (error) {
    savingDestination = false;
    resetDestinationSave();
    showDestinationError(error.message);
    save.focus();
  }
}

async function removeDestination(id) {
  const d = destinationList.find((item) => Number(item.id) === Number(id));
  if (!d) return;
  if (!window.confirm(`¿Quitar el destino «${d.label}»? No se borra nada del disco.`)) return;
  try {
    await api.request("DELETE", `/api/destinations/${encodeURIComponent(d.id)}`);
    await loadDestinations();
    toast({ level: "success", title: "Destino quitado" });
  } catch (error) {
    toast({ level: "error", title: "No se pudo quitar", message: error.message });
  }
}

function onManagementClick(event) {
  const edit = event.target.closest("[data-dest-edit]");
  if (edit) {
    const d = destinationList.find((item) => Number(item.id) === Number(edit.dataset.destEdit));
    if (d) showDestinationForm(d);
    return;
  }
  const remove = event.target.closest("[data-dest-remove]");
  if (remove) removeDestination(remove.dataset.destRemove);
}

function onDestinationKeydown(event) {
  const btn = event.target.closest?.("[data-dest]");
  if (!btn) return;
  const buttons = Array.from($("process-dest-group").querySelectorAll("[data-dest]"));
  const index = buttons.indexOf(btn);
  if (event.key === "ArrowRight" || event.key === "ArrowDown") {
    event.preventDefault();
    const next = buttons[(index + 1) % buttons.length];
    next.focus();
    selectDestination(next.dataset.dest);
  } else if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
    event.preventDefault();
    const prev = buttons[(index - 1 + buttons.length) % buttons.length];
    prev.focus();
    selectDestination(prev.dataset.dest);
  } else if (event.key === " ") {
    event.preventDefault();
    selectDestination(btn.dataset.dest);
  } else if (event.key === "Enter") {
    event.preventDefault();
    if (!$("process-submit").disabled) $("process-form").requestSubmit();
  }
}

function onKindKeydown(event) {
  const btn = event.target.closest?.("[data-kind]");
  if (!btn) return;
  const buttons = Array.from($("dest-kind").querySelectorAll("[data-kind]"));
  const index = buttons.indexOf(btn);
  if (event.key === "ArrowRight" || event.key === "ArrowDown") {
    event.preventDefault();
    const next = buttons[(index + 1) % buttons.length];
    next.focus();
    selectDestinationKind(next.dataset.kind);
  } else if (event.key === "ArrowLeft" || event.key === "ArrowUp") {
    event.preventDefault();
    const prev = buttons[(index - 1 + buttons.length) % buttons.length];
    prev.focus();
    selectDestinationKind(prev.dataset.kind);
  } else if (event.key === " ") {
    event.preventDefault();
    selectDestinationKind(btn.dataset.kind);
  }
}

function onCancel(event) {
  if (submitting || savingDestination) {
    event.preventDefault();
    return;
  }
  if (managing) {
    event.preventDefault();
    showProcessView();
  }
}

function bind() {
  if (bound) return;
  bound = true;
  const dialog = $("process");
  if (!dialog) return;
  $("process-close").addEventListener("click", closeDialog);
  $("process-cancel").addEventListener("click", closeDialog);
  $("process-form").addEventListener("submit", onSubmit);
  dialog.addEventListener("close", onDialogClose);
  // Durante el envío, Esc no cierra el diálogo; en la gestión, vuelve atrás.
  dialog.addEventListener("cancel", onCancel);
  $("process-manage-open").addEventListener("click", () => showManagement(false));
  $("process-add-dest").addEventListener("click", () => showManagement(true));
  $("process-back").addEventListener("click", showProcessView);
  $("process-manage").addEventListener("click", onManagementClick);
  $("process-dest-add").addEventListener("click", () => showDestinationForm(null));
  $("dest-cancel").addEventListener("click", showDestinationList);
  $("dest-save").addEventListener("click", saveDestination);
  // Enter en un campo guarda el destino; nunca envía el procesado.
  $("process-dest-form").addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || event.target.closest("button")) return;
    event.preventDefault();
    saveDestination();
  });
  const group = $("process-dest-group");
  group.addEventListener("click", (event) => {
    const btn = event.target.closest("[data-dest]");
    if (btn) selectDestination(btn.dataset.dest);
  });
  group.addEventListener("keydown", onDestinationKeydown);
  const kind = $("dest-kind");
  kind.addEventListener("click", (event) => {
    const btn = event.target.closest("[data-kind]");
    if (btn) selectDestinationKind(btn.dataset.kind);
  });
  kind.addEventListener("keydown", onKindKeydown);
  for (const id of ["dest-label", "dest-path", "dest-username", "dest-password"]) {
    $(id).addEventListener("input", () => {
      if (!$("dest-error").hidden) hideDestinationError();
    });
  }
  const year = $("process-year");
  year.addEventListener("input", () => {
    if (!ctx) return;
    if (!$("process-year-error").hidden) validateYear(true);
    updateDest();
    updateSubmit();
  });
  year.addEventListener("blur", () => {
    if (!ctx) return;
    validateYear(true);
    updateDest();
    updateSubmit();
  });
}
