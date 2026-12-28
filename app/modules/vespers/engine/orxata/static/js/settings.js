// Ajustes: guardado automático por campo (docs/UI.md §15).

import * as api from "./api.js";
import * as state from "./state.js";
import { toast } from "./toast.js";
import { bytes } from "./format.js";
import { enginesHtml, mountEngines } from "./engines.js";

const SECTIONS = [
  ["velocidad", "Velocidad", "Límites de bajada y subida."],
  ["puntuales", "Puntuales", "Comportamiento por defecto de las descargas puntuales."],
  ["disco", "Disco", "Espacio libre y margen de seguridad."],
  ["red", "Red", "Estado de la red y UPnP/NAT-PMP."],
  ["blocklist", "Lista de bloqueo", "Filtro de IPs."],
  ["avisos", "Avisos", "Notificaciones al terminar o al fallar."],
  ["motores", "Motores de búsqueda", "Añade, edita y quita los plugins de búsqueda."],
  ["acceso", "Acceso", "Contraseña, token de API y sesión."],
];

const FIELDS = [
  { key: "down_limit_kib", section: "velocidad", label: "Bajada", type: "speed" },
  { key: "up_limit_kib", section: "velocidad", label: "Subida", type: "speed" },
  { key: "default_kind", section: "puntuales", label: "Tipo por defecto al añadir", type: "select", options: [["compartir", "Compartir"], ["puntual", "Puntual"]] },
  { key: "default_share_sub", section: "puntuales", label: "Subcarpeta de compartir por defecto", type: "sharesub" },
  { key: "temp_seed_ratio", section: "puntuales", label: "Sembrar hasta ratio", type: "number", help: "0 = sin criterio" },
  { key: "temp_seed_hours", section: "puntuales", label: "o durante (horas)", type: "number", help: "Se para al cumplir lo primero; con los dos a 0, no siembra" },
  { key: "temp_autoremove_days", section: "puntuales", label: "Retirar tras (días)", type: "number", help: "0 = nunca" },
  { key: "max_active_downloads", section: "puntuales", label: "Descargas activas a la vez", type: "number" },
  { key: "min_free_gb", section: "disco", label: "Espacio libre mínimo (GB)", type: "number", help: "Por debajo de esta cifra se pausan las descargas." },
  { key: "upnp", section: "red", label: "UPnP/NAT-PMP", type: "switch" },
  { key: "blocklist_url", section: "blocklist", label: "URL", type: "text" },
  { key: "blocklist_enabled", section: "blocklist", label: "Activa", type: "switch" },
  { key: "notify_finished", section: "avisos", label: "Avisar al terminar una descarga", type: "switch" },
  { key: "notify_errors", section: "avisos", label: "Avisar de errores", type: "switch" },
  { key: "search_tabs_max", section: "motores", label: "Pestañas de búsqueda guardadas", type: "number" },
];

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const $ = (id) => document.getElementById(id);

let root = null;
let settings = null;
let net = null;
let subs = [];
let token = null;
let tokenVisible = false;
let logoutVisible = true;
let lastGlobal = state.getGlobal();
let stateUnsub = null;
let observer = null;
let enginesUnmount = null;

function speedInput(key, value) {
  return (
    `<div class="field" data-key="${key}"><span class="field-label">${fieldLabel(key)}</span>` +
    `<div class="row"><input type="number" min="0" class="speed-value" value="${esc(value || "")}" placeholder="Sin límite">` +
    `<select class="speed-unit" aria-label="Unidad"><option value="kib">KB/s</option><option value="mib">MB/s</option></select></div>` +
    `<p class="field-error" hidden></p><span class="field-status" aria-live="polite"></span></div>`
  );
}

function fieldLabel(key) {
  return FIELDS.find((f) => f.key === key)?.label || key;
}

function fieldHtml(f) {
  const value = settings[f.key];
  if (f.type === "speed") {
    return speedInput(f.key, value);
  }
  if (f.type === "switch") {
    return `<div class="field field-switch" data-key="${f.key}"><button type="button" role="switch" class="switch" aria-checked="${Boolean(value)}" aria-label="${esc(f.label)}">${icon("i-check", "i-sm switch-check")}</button><span class="field-label">${esc(f.label)}</span><span class="field-status" aria-live="polite"></span></div>`;
  }
  if (f.type === "select" || f.type === "sharesub") {
    const options =
      f.type === "sharesub"
        ? `<option value="">—</option>${subs.map((s) => `<option value="${esc(s.name)}"${s.name === value ? " selected" : ""}>${esc(s.name)}</option>`).join("")}`
        : f.options.map(([v, label]) => `<option value="${v}"${v === value ? " selected" : ""}>${label}</option>`).join("");
    return `<div class="field" data-key="${f.key}"><span class="field-label">${esc(f.label)}</span><select>${options}</select>${f.help ? `<p class="help">${esc(f.help)}</p>` : ""}<p class="field-error" hidden></p><span class="field-status" aria-live="polite"></span></div>`;
  }
  if (f.type === "number") {
    return `<div class="field" data-key="${f.key}"><span class="field-label">${esc(f.label)}</span><input type="number" value="${esc(value)}" min="0" step="any">${f.help ? `<p class="help">${esc(f.help)}</p>` : ""}<p class="field-error" hidden></p><span class="field-status" aria-live="polite"></span></div>`;
  }
  return `<div class="field" data-key="${f.key}"><span class="field-label">${esc(f.label)}</span><input type="text" class="mono" value="${esc(value)}">${f.help ? `<p class="help">${esc(f.help)}</p>` : ""}<p class="field-error" hidden></p><span class="field-status" aria-live="polite"></span></div>`;
}

function searchTabsField() {
  const value = settings.search_tabs_max ?? 20;
  return (
    `<div class="field" data-key="search_tabs_max"><span class="field-label">Pestañas de búsqueda guardadas</span>` +
    `<input type="number" class="num search-tabs-max" min="1" max="100" step="1" inputmode="numeric" value="${esc(value)}">` +
    `<p class="help">Cuántas búsquedas se conservan como pestañas en Buscar (1 a 100). Al pasar de esta cifra se cierran las más antiguas.</p>` +
    `<p class="field-error" hidden></p><span class="field-status" aria-live="polite"></span></div>`
  );
}

function sectionHtml(id) {
  const [, title, desc] = SECTIONS.find((s) => s[0] === id) || [];
  let inner = FIELDS.filter((f) => f.section === id).map(fieldHtml).join("");
  if (id === "disco") {
    inner =
      `<div class="net-block"><span class="field-label">Estado</span>` +
      `<div class="dl-row"><dt>Libres en /datos</dt><dd>${bytes(globalFree())}</dd></div>` +
      `<div class="dl-row"><dt>Disco</dt><dd>${guardMount() ? `${icon("i-shield", "i-sm warning")} Disco no montado` : `${icon("i-check", "i-sm up")} Disco montado`}</dd></div></div>` +
      inner;
  }
  if (id === "red") {
    inner = netBlock() + inner;
  }
  if (id === "blocklist") {
    inner += `<div class="net-block"><div class="dl-row"><dt>Estado</dt><dd>${net ? `${esc(net.blocklist_ranges)} rangos` : "—"}</dd></div><button type="button" class="btn btn-secondary" id="blocklist-refresh">${icon("i-refresh", "i-sm")}<span>Actualizar ahora</span></button></div>`;
  }
  if (id === "motores") {
    inner = searchTabsField() + enginesHtml();
  }
  if (id === "acceso") {
    inner += accesoHtml();
  }
  return `<section class="settings-card" id="ajustes-${id}"><h2>${esc(title)}</h2><p class="muted">${esc(desc)}</p>${inner}</section>`;
}

function globalFree() {
  // El valor llega en el snapshot global; se guarda en el último render.
  return lastGlobal?.free_bytes ?? 0;
}

function guardMount() {
  return lastGlobal?.guard === "mount";
}

function netBlock() {
  if (!net) return `<div class="net-block"><p class="muted">Cargando…</p></div>`;
  const upnp = { ok: ["ok", "up"], pending: ["pendiente", "accent"], error: ["error", "danger"], off: ["off", "text-2"] }[net.upnp] || ["—", "text-2"];
  return (
    `<div class="net-block"><span class="field-label">Estado</span>` +
    `<div class="dl-row"><dt>Puerto de escucha</dt><dd>${esc(net.listen_port)}</dd></div>` +
    `<div class="dl-row"><dt>Escuchando</dt><dd>${net.listening ? "Sí" : "No"}</dd></div>` +
    `<div class="dl-row"><dt>UPnP/NAT-PMP</dt><dd><span class="badge tone-${upnp[1]}-soft tone-${upnp[1]}">${upnp[0]}</span></dd></div>` +
    `<div class="dl-row"><dt>Conexiones entrantes</dt><dd>${net.incoming ? "Sí" : "No"}</dd></div>` +
    `<div class="dl-row"><dt>Nodos DHT</dt><dd>${esc(net.dht_nodes)}</dd></div></div>`
  );
}

function accesoHtml() {
  return (
    `<div class="net-block"><span class="field-label">Contraseña</span>` +
    `<div class="field"><span class="field-label">Nueva contraseña</span><input type="password" id="new-password" autocomplete="new-password" minlength="8"></div>` +
    `<div class="field"><span class="field-label">Repítela</span><input type="password" id="repeat-password" autocomplete="new-password" minlength="8"><p class="field-error" id="password-error" hidden>Las contraseñas no coinciden</p></div>` +
    `<button type="button" class="btn btn-secondary" id="change-password" disabled>Cambiar contraseña</button></div>` +
    `<div class="net-block"><span class="field-label">Token de API</span>` +
    `<div class="row"><input type="text" class="mono" id="api-token" readonly value="••••••••••••••••">` +
    `<button type="button" class="icon-btn" id="token-eye" aria-label="Mostrar" title="Mostrar" aria-pressed="false">${icon("i-eye")}</button>` +
    `<button type="button" class="icon-btn" id="token-copy" aria-label="Copiar" title="Copiar">${icon("i-copy")}</button></div>` +
    `<div class="row-end"><button type="button" class="btn btn-secondary" id="token-rotate">Generar otro</button></div></div>` +
    `<div class="net-block"><span class="field-label">Extensión de Brave</span>` +
    `<p class="help">En Brave: brave://extensions → Modo desarrollador → Cargar descomprimida → <span class="mono">F:\\code\\github\\orxata\\clients\\extension</span>. Luego pega el token en sus opciones.</p>` +
    (!logoutVisible ? "" : `<div class="row-end"><button type="button" class="btn btn-secondary" id="logout-button">${icon("i-logout", "i-sm")}Cerrar sesión</button></div>`) +
    `</div>`
  );
}

function render() {
  if (!root) return;
  root.innerHTML =
    `<h1 class="sr-only">Ajustes</h1>` +
    `<div class="settings-index">${SECTIONS.map(([id, title]) => `<a href="#/ajustes/${id}" data-index="${id}">${esc(title)}</a>`).join("")}</div>` +
    `<div class="settings-body">${SECTIONS.map(([id]) => sectionHtml(id)).join("")}</div>`;
  wire();
}

async function save(key, value, field) {
  const status = field.querySelector(".field-status");
  const errorEl = field.querySelector(".field-error");
  if (errorEl) {
    errorEl.hidden = true;
    errorEl.textContent = "";
  }
  if (status) status.innerHTML = icon("i-spinner", "i-sm spinner");
  try {
    settings = await api.request("PUT", "/api/settings", { [key]: value });
    if (status) {
      status.innerHTML = `${icon("i-check", "i-sm up")}<span class="saved">Guardado</span>`;
      setTimeout(() => {
        if (status.isConnected) status.innerHTML = "";
      }, 1500);
    }
  } catch (error) {
    if (errorEl) {
      errorEl.textContent = error.message;
      errorEl.hidden = false;
    }
    if (status) status.innerHTML = "";
  }
}

function fieldOf(el) {
  return el.closest(".field");
}

function wire() {
  if (root.dataset.wired === "1") return;
  root.dataset.wired = "1";
  root.addEventListener("click", (event) => {
    const sw = event.target.closest(".switch");
    if (sw) {
      const field = fieldOf(sw);
      if (!field?.dataset.key) return;
      const value = sw.getAttribute("aria-checked") !== "true";
      sw.setAttribute("aria-checked", String(value));
      save(field.dataset.key, value, field);
      return;
    }
    if (event.target.closest("#change-password")) changePassword();
    else if (event.target.closest("#token-eye")) toggleToken();
    else if (event.target.closest("#token-copy")) copyToken();
    else if (event.target.closest("#token-rotate")) rotateToken();
    else if (event.target.closest("#logout-button")) api.request("POST", "/api/logout").then(() => location.reload());
    else if (event.target.closest("#blocklist-refresh")) refreshBlocklist();
  });

  root.addEventListener("change", (event) => {
    const field = fieldOf(event.target);
    if (!field || !field.dataset.key) return;
    const key = field.dataset.key;
    if (event.target.classList.contains("speed-value") || event.target.classList.contains("speed-unit")) {
      const value = Number(field.querySelector(".speed-value").value || 0);
      const unit = field.querySelector(".speed-unit").value;
      save(key, unit === "mib" ? value * 1024 : value, field);
      return;
    }
    let value = event.target.value;
    const def = FIELDS.find((f) => f.key === key);
    if (def && def.type === "number") value = Number(value);
    if (key === "upnp" || key === "blocklist_enabled" || key === "notify_finished" || key === "notify_errors") value = value === "true";
    save(key, value, field);
  });
  root.addEventListener("input", (event) => {
    if (event.target.id !== "new-password" && event.target.id !== "repeat-password") return;
    const newPass = $("new-password");
    const repeat = $("repeat-password");
    const ok = newPass.value.length >= 8 && newPass.value === repeat.value;
    $("change-password").disabled = !ok;
    $("password-error").hidden = !(repeat.value && newPass.value !== repeat.value);
  });
}

async function changePassword() {
  try {
    const result = await api.request("POST", "/api/password", { password: $("new-password").value });
    $("new-password").value = "";
    $("repeat-password").value = "";
    $("change-password").disabled = true;
    if (result?.relogin) {
      toast({ level: "success", title: "Contraseña cambiada", message: "Se han cerrado todas las sesiones. Entra con la nueva." });
      window.dispatchEvent(new Event("auth-required"));
    } else {
      toast({ level: "success", title: "Contraseña cambiada" });
    }
  } catch (error) {
    toast({ level: "error", title: "No se pudo cambiar", message: error.message });
  }
}

function toggleToken() {
  tokenVisible = !tokenVisible;
  const input = $("api-token");
  input.value = tokenVisible && token ? token : "••••••••••••••••";
  $("token-eye").setAttribute("aria-pressed", String(tokenVisible));
}

function copyToken() {
  const text = token || "";
  const done = () => toast({ level: "success", title: "Token copiado" });
  const failed = () => {
    tokenVisible = true;
    toggleToken();
    toast({ level: "warning", title: "No se pudo copiar", message: "El token está visible para copiarlo a mano." });
  };
  if (navigator.clipboard?.writeText) {
    navigator.clipboard.writeText(text).then(done, () => (fallbackCopy(text) ? done() : failed()));
  } else if (fallbackCopy(text)) {
    done();
  } else {
    failed();
  }
}

function fallbackCopy(text) {
  const area = document.createElement("textarea");
  area.value = text;
  area.setAttribute("readonly", "");
  area.style.position = "fixed";
  area.style.opacity = "0";
  document.body.appendChild(area);
  area.select();
  const ok = document.execCommand("copy");
  area.remove();
  return ok;
}

async function rotateToken() {
  const ok = confirm("El token actual dejará de valer. La extensión y el manejador de Windows tendrán que usar el nuevo.");
  if (!ok) return;
  try {
    const data = await api.request("POST", "/api/token/rotate");
    token = data.token;
    tokenVisible = true;
    $("api-token").value = token;
    $("token-eye").setAttribute("aria-pressed", "true");
    toast({ level: "success", title: "Token renovado" });
  } catch (error) {
    toast({ level: "error", title: "No se pudo renovar", message: error.message });
  }
}

async function refreshBlocklist() {
  const button = $("blocklist-refresh");
  if (button) button.disabled = true;
  try {
    const data = await api.request("POST", "/api/blocklist/refresh");
    toast({ level: "success", title: `${data.ranges} rangos` });
    if (net) net.blocklist_ranges = data.ranges;
  } catch (error) {
    toast({ level: "error", title: "No se pudo actualizar", message: error.message });
  } finally {
    if (button) button.disabled = false;
  }
}

export async function mount(container, params = {}) {
  root = container;
  try {
    [settings, subs] = await Promise.all([api.request("GET", "/api/settings"), api.request("GET", "/api/share-subs").then((d) => d.subs || [])]);
  } catch (error) {
    if (container === root) {
      container.innerHTML = `<div class="empty">${icon("i-alert", "empty-icon tone-danger")}<h2>No se pudo cargar</h2><p>${esc(error.message)}</p><button type="button" class="btn btn-secondary" onclick="location.reload()">${icon("i-refresh", "i-sm")}<span>Reintentar</span></button></div>`;
    }
    return;
  }
  net = await api.request("GET", "/api/net").catch(() => null);
  token = await api.request("GET", "/api/token").then((d) => d.token).catch(() => null);
  logoutVisible = await api.request("GET", "/api/session").then(api.canLogout).catch(() => true);
  if (!root) return;
  render();
  const enginesSection = $("ajustes-motores");
  if (enginesSection) enginesUnmount = await mountEngines(enginesSection);
  if (params.section) {
    const target = $(`ajustes-${params.section}`);
    target?.scrollIntoView();
  }
  stateUnsub = state.subscribe((snapshot) => {
    const previous = lastGlobal;
    lastGlobal = snapshot.global;
    const section = root?.querySelector("#ajustes-disco");
    if (section && previous && (previous.free_bytes !== lastGlobal.free_bytes || previous.guard !== lastGlobal.guard)) {
      const replacement = document.createElement("div");
      replacement.innerHTML = sectionHtml("disco");
      section.replaceWith(replacement.firstElementChild);
    }
  });
  observeSections();
}

// Resalta en el índice la sección visible (docs/UI.md §15).
function observeSections() {
  if (!root || !("IntersectionObserver" in window)) return;
  observer = new IntersectionObserver(
    (entries) => {
      for (const entry of entries) {
        if (!entry.isIntersecting) continue;
        const id = entry.target.id.replace("ajustes-", "");
        for (const link of root.querySelectorAll("[data-index]")) {
          link.classList.toggle("active", link.dataset.index === id);
        }
      }
    },
    { rootMargin: "-60px 0px -60% 0px" },
  );
  for (const card of root.querySelectorAll(".settings-card")) observer.observe(card);
}

export function unmount() {
  enginesUnmount?.();
  enginesUnmount = null;
  stateUnsub?.();
  stateUnsub = null;
  observer?.disconnect();
  observer = null;
  root = null;
  settings = null;
}
