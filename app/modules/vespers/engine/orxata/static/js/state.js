// Almacén en memoria de torrents y estado global, con suscriptores.
// Módulo ES puro (sin DOM) para poder probarlo con node:test.

const TAB_KEYS = ["descargando", "descargado", "compartiendo", "errores"];
// Orden fijo de los estados dentro de la pestaña Descargando (docs/UI.md §7.2).
const DOWNLOAD_ORDER = ["downloading", "metadata", "checking", "moving", "queued", "paused"];

let torrents = new Map();
let global = emptyGlobal();
const listeners = new Set();

function emptyGlobal() {
  return {
    down_rate: 0,
    up_rate: 0,
    guard: null,
    free_bytes: 0,
    dht_nodes: 0,
    counts: { descargando: 0, descargado: 0, compartiendo: 0, errores: 0 },
  };
}

// Pestaña de un torrent según la regla de docs/API.md. El campo `tab` del
// servidor manda; si no viene, se calcula con los mismos campos.
function tabOf(t) {
  if (t.tab && TAB_KEYS.includes(t.tab)) {
    return t.tab;
  }
  if (t.guard) {
    return "errores";
  }
  if (t.state === "error") {
    return "errores";
  }
  if (t.finished_at == null) {
    return "descargando";
  }
  return t.kind === "puntual" ? "descargado" : "compartiendo";
}

function snapshot() {
  return { torrents: Array.from(torrents.values()), global };
}

function notify() {
  const snap = snapshot();
  for (const fn of listeners) {
    fn(snap);
  }
}

export function applyFull(payload) {
  torrents = new Map();
  for (const t of payload.torrents || []) {
    torrents.set(t.id, t);
  }
  global = payload.global || emptyGlobal();
  notify();
}

export function applyDelta(payload) {
  for (const t of payload.upsert || []) {
    torrents.set(t.id, t);
  }
  for (const id of payload.removed || []) {
    torrents.delete(id);
  }
  if (payload.global) {
    global = payload.global;
  }
  notify();
}

// Filas de una pestaña en el orden fijo de docs/UI.md §7.2.
export function byTab(tab) {
  const rows = Array.from(torrents.values()).filter((t) => tabOf(t) === tab);
  if (tab === "descargando") {
    rows.sort((a, b) => {
      const ra = DOWNLOAD_ORDER.indexOf(a.state);
      const rb = DOWNLOAD_ORDER.indexOf(b.state);
      const pa = ra === -1 ? DOWNLOAD_ORDER.length : ra;
      const pb = rb === -1 ? DOWNLOAD_ORDER.length : rb;
      if (pa !== pb) {
        return pa - pb;
      }
      return (b.added_at || 0) - (a.added_at || 0);
    });
  } else if (tab === "descargado") {
    rows.sort((a, b) => (b.finished_at || 0) - (a.finished_at || 0));
  } else if (tab === "compartiendo") {
    rows.sort((a, b) => {
      const ka = a.share_sub || "\uffff";
      const kb = b.share_sub || "\uffff";
      const cmp = ka.localeCompare(kb, "es");
      return cmp !== 0 ? cmp : (a.name || "").localeCompare(b.name || "", "es");
    });
  } else if (tab === "errores") {
    rows.sort((a, b) => (b.added_at || 0) - (a.added_at || 0));
  }
  return rows;
}

// Contadores por pestaña, coherentes con byTab.
export function counts() {
  const result = { descargando: 0, descargado: 0, compartiendo: 0, errores: 0 };
  for (const t of torrents.values()) {
    result[tabOf(t)] += 1;
  }
  return result;
}

// Estado de la casilla maestra de la lista (docs/UI.md §7.3): marcada si hay
// filas y todas están en la selección; indeterminada si solo algunas.
export function masterCheckState(ids, selection) {
  if (!ids.length) {
    return { checked: false, indeterminate: false };
  }
  const selected = ids.filter((id) => selection.has(id)).length;
  return {
    checked: selected === ids.length,
    indeterminate: selected > 0 && selected < ids.length,
  };
}

export function get(id) {
  return torrents.get(id) || null;
}

// Estado global actual (velocidades, guardia, contadores del servidor).
export function getGlobal() {
  return global;
}

// Los suscriptores reciben un retrato {torrents, global} en cada cambio.
// Devuelve una función para darse de baja.
export function subscribe(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
