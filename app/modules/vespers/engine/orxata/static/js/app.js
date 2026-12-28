// Arranque de la interfaz: sesión, estado inicial, SSE y rutas.

import * as api from "./api.js";
import * as state from "./state.js";
import * as router from "./router.js";
import * as topbar from "./topbar.js";
import * as details from "./details.js";
import * as add from "./add.js";
import * as keys from "./keys.js";
import { toast } from "./toast.js";
import { showLogin } from "./login.js";

const $ = (id) => document.getElementById(id);

const RECONNECT_BAND_MS = 3000;
const RECOVERED_NOTICE_MS = 10000;

let controller = null;
let downSince = null;
let reconnectTimer = null;

function onStatus(kind, seconds) {
  const band = $("conn");
  if (kind === "connected") {
    clearTimeout(reconnectTimer);
    band.hidden = true;
    topbar.setConnected(true);
    if (downSince && Date.now() - downSince > RECOVERED_NOTICE_MS) {
      toast({ level: "success", title: "Conexión recuperada" });
    }
    downSince = null;
  } else if (kind === "reconnecting") {
    topbar.setConnected(false);
    if (!downSince) downSince = Date.now();
    clearTimeout(reconnectTimer);
    reconnectTimer = setTimeout(() => {
      band.hidden = false;
      band.className = "band conn";
      $("conn-text").textContent = "Sin conexión con el servidor. Reintentando…";
    }, RECONNECT_BAND_MS);
  } else if (kind === "closed") {
    topbar.setConnected(false);
    if (!downSince) downSince = Date.now();
    band.hidden = false;
    band.className = "band conn closed";
    $("conn-text").textContent = `No se puede conectar con orxata. Siguiente intento en ${seconds} s.`;
  }
}

function connect() {
  controller = api.connectEvents({
    full: (payload) => {
      state.applyFull(payload);
      document.body.dataset.loaded = "1";
    },
    delta: (payload) => state.applyDelta(payload),
    notice: (notice) =>
      toast({
        level: notice.level,
        title: notice.title,
        message: notice.message,
        action:
          notice.torrent_id && state.get(notice.torrent_id)
            ? { label: "Ver", onClick: () => details.open(notice.torrent_id) }
            : null,
      }),
    status: onStatus,
  });
}

async function handleAddTokens() {
  const match = location.hash.match(/^#add=(.+)$/);
  if (!match) return;
  const tokens = match[1].split(",").filter(Boolean);
  history.replaceState(null, "", location.pathname + location.search);
  const previews = [];
  for (const token of tokens) {
    try {
      previews.push(await api.request("GET", `/api/inspect/${encodeURIComponent(token)}`));
    } catch (error) {
      toast({ level: "error", title: "La vista previa caducó", message: "Vuelve a añadirlo." });
    }
  }
  if (previews.length) add.open(previews);
}

async function startApp(session) {
  topbar.setSession(session);
  topbar.init();
  keys.init();
  add.initGlobal();
  try {
    const data = await api.request("GET", "/api/state");
    state.applyFull(data);
    document.body.dataset.loaded = "1";
  } catch {
    // El SSE enviará el full en cuanto conecte.
  }
  await router.start($("view"));
  await handleAddTokens();
  connect();
}

async function boot() {
  try {
    const session = await api.request("GET", "/api/session");
    if (!session.authenticated && !session.trusted) {
      showLogin({ onSuccess: () => startApp(session) });
      return;
    }
    await startApp(session);
  } catch {
    showLogin({ onSuccess: () => startApp({}) });
  }
}

window.addEventListener("auth-required", () => {
  showLogin({ onSuccess: () => location.reload() });
});
window.addEventListener("sse-retry", () => controller?.retryNow());

boot();
