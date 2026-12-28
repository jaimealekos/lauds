// Barra superior: marca, navegación principal, velocidades y navegación
// secundaria (docs/UI.md §5).

import * as api from "./api.js";
import * as state from "./state.js";
import * as list from "./list.js";
import { activeNav } from "./routes.js";
import { toast } from "./toast.js";
import { bytes } from "./format.js";

let online = true;
let lastTitle = 0;

const $ = (id) => document.getElementById(id);

function closeMenus() {
  const el = $("details-menu");
  if (el) el.hidden = true;
}

function updateCounts() {
  const counts = state.counts();
  const loaded = document.body.dataset.loaded === "1";
  for (const el of document.querySelectorAll("[data-count]")) {
    const key = el.dataset.count;
    el.textContent = loaded ? String(counts[key] ?? 0) : "–";
    el.classList.toggle("counter-danger", loaded && key === "errores" && counts.errores > 0);
  }
}

function renderGlobal(global) {
  $("speed-down").textContent = online ? bytes(global.down_rate) + "/s" : "—";
  $("speed-up").textContent = online ? bytes(global.up_rate) + "/s" : "—";
  const speeds = document.querySelector(".speeds");
  speeds?.classList.toggle("offline", !online);

  const band = $("guard");
  if (global.guard) {
    const text =
      global.guard === "mount"
        ? "El disco /datos no está montado. Todos los torrents están en pausa y se reanudarán solos cuando vuelva."
        : `Queda poco espacio en /datos: ${bytes(global.free_bytes)} libres. Las descargas están en pausa hasta que se libere espacio.`;
    $("guard-text").innerHTML = `<strong>${text.split(".")[0]}.</strong>${text.slice(text.indexOf(".") + 1)}`;
    band.hidden = false;
  } else {
    band.hidden = true;
  }

  const now = Date.now();
  if (now - lastTitle > 2000) {
    lastTitle = now;
    const prefix = state.counts().errores > 0 ? `(${state.counts().errores}) ` : "";
    document.title = `${prefix}orxata · ↓ ${global.down_rate ? bytes(global.down_rate) + "/s" : "0 B/s"} ↑ ${global.up_rate ? bytes(global.up_rate) + "/s" : "0 B/s"}`;
  }
  updateCounts();
}

async function logout() {
  const button = $("nav-logout");
  const svg = button.querySelector("svg");
  const use = svg?.querySelector("use");
  const previous = use?.getAttribute("href");
  button.disabled = true;
  button.setAttribute("aria-busy", "true");
  svg?.classList.add("spinner");
  use?.setAttribute("href", "#i-spinner");
  try {
    await api.request("POST", "/api/logout");
    location.reload();
  } catch (error) {
    button.disabled = false;
    button.removeAttribute("aria-busy");
    svg?.classList.remove("spinner");
    if (use && previous) use.setAttribute("href", previous);
    toast({ level: "error", title: "No se pudo cerrar sesión", message: error.message });
  }
}

// Un solo destino activo en toda la barra (docs/UI.md §5). La pestaña de la
// Lista sale de list.js; se recalcula tras montar o actualizar la pantalla.
function syncActiveNav() {
  const active = activeNav(location.hash || "#/", list.activeTabId());
  for (const link of document.querySelectorAll("[data-nav]")) {
    if (link.dataset.nav === active) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
}

// La tecla `/` va a «Nueva búsqueda» con el foco en la consulta (docs/UI.md §18).
export function focusSearch() {
  if (location.hash === "#/buscar/nueva") {
    $("search-q")?.focus();
    return;
  }
  location.hash = "#/buscar/nueva";
}

export function init() {
  $("nav-keys").addEventListener("click", () => $("keys").showModal());
  $("keys-close").addEventListener("click", () => $("keys").close());
  $("nav-logout").addEventListener("click", logout);
  document.addEventListener("click", (event) => {
    if (!event.target.closest(".menu-wrap")) closeMenus();
  });
  $("conn-retry").addEventListener("click", () => window.dispatchEvent(new Event("sse-retry")));
  $("guard-action").addEventListener("click", () => {
    location.hash = "#/lista/errores";
  });
  window.addEventListener("hashchange", syncActiveNav);
  window.addEventListener("orxata:route", syncActiveNav);
  syncActiveNav();
  renderGlobal(state.getGlobal() || {});
  state.subscribe((snapshot) => {
    renderGlobal(snapshot.global || {});
    queueMicrotask(updateCounts);
  });
}

export function setSession(session) {
  $("nav-logout").hidden = !api.canLogout(session);
}

export function setConnected(value) {
  online = value;
  document.body.classList.toggle("offline", !value);
  if (!value) {
    $("speed-down").textContent = "—";
    $("speed-up").textContent = "—";
  }
}
