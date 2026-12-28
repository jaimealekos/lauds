// Rutas por almohadilla (docs/UI.md §4). Las pantallas se cargan con import() y,
// si aún no existen, se muestra un aviso en vez de fallar. El cargador se puede
// inyectar para probar el enrutador sin navegador.

import { parseSearchRoute, routeAction } from "./routes.js";

let container = null;
let current = null;

// Las pantallas acceden a `document` al evaluarse, así que se cargan al entrar.
async function defaultLoader(name) {
  if (name === "lista") return import("./list.js");
  if (name === "ajustes") return import("./settings.js");
  if (name === "buscar") return import("./search.js");
  if (name === "estadisticas") return import("./stats.js");
  return import("./rss.js");
}

let loader = defaultLoader;

function parseHash() {
  const raw = location.hash.replace(/^#/, "");
  const [path, query] = raw.split("?");
  const parts = path.split("/").filter(Boolean);
  const params = Object.fromEntries(new URLSearchParams(query || ""));
  if (!parts.length || parts[0] === "lista") {
    return { name: "lista", params: { tab: parts[1] } };
  }
  if (parts[0] === "buscar") {
    if (parts[1] === "motores") {
      return { name: "ajustes", params: { section: "motores" } };
    }
    return { name: "buscar", params: parseSearchRoute(location.hash) || { kind: "last" } };
  }
  if (parts[0] === "estadisticas") {
    return { name: "estadisticas", params };
  }
  if (parts[0] === "rss") {
    if (parts[1] === "feed") return { name: "rss", params: { ...params, section: "feed", feedId: parts[2] } };
    if (parts[1] === "nuevo") return { name: "rss", params: { ...params, section: "new" } };
    if (parts[1] === "yts") return { name: "rss", params: { ...params, section: "yts" } };
    if (parts[1] === "reglas") return { name: "rss", params: { ...params, section: "rules" } };
    return { name: "rss", params: { ...params, section: "feeds" } };
  }
  if (parts[0] === "ajustes") {
    return { name: "ajustes", params: { section: parts[1] } };
  }
  return { name: "lista", params: { tab: parts[1] } };
}

function renderUnavailable(element) {
  element.replaceChildren();
  const empty = document.createElement("div");
  empty.className = "empty";
  empty.innerHTML =
    `<h1 class="sr-only">No se pudo cargar</h1>` +
    `<svg class="i empty-icon tone-danger" aria-hidden="true"><use href="#i-alert"/></svg>` +
    `<h2>No se pudo cargar</h2>` +
    `<p>Esta pantalla aún no está instalada.</p>`;
  const retry = document.createElement("button");
  retry.type = "button";
  retry.className = "btn btn-secondary";
  retry.innerHTML = `<svg class="i i-sm" aria-hidden="true"><use href="#i-refresh"/></svg><span>Reintentar</span>`;
  retry.addEventListener("click", () => route());
  empty.appendChild(retry);
  element.appendChild(empty);
}

export async function route() {
  if (!container) return;
  const parsed = parseHash();
  let module;
  try {
    module = await loader(parsed.name);
  } catch {
    if (current) {
      current.unmount?.();
      current = null;
    }
    container.replaceChildren();
    container.setAttribute("aria-busy", "false");
    renderUnavailable(container);
    return;
  }
  // La misma pantalla ya montada puede actualizarse sin desmontar (docs/UI.md §4).
  if (routeAction(current, module) === "update") {
    module.update(parsed.params || {});
    announce();
    return;
  }
  if (current) {
    current.unmount?.();
    current = null;
  }
  container.replaceChildren();
  container.setAttribute("aria-busy", "false");
  current = module;
  module.mount?.(container, parsed.params || {});
  announce();
}

// Avisa tras montar o actualizar para que la barra marque el destino activo con
// el `listTab` que acaba de fijar la Lista (docs/UI.md §5).
function announce() {
  window.dispatchEvent?.(new Event("orxata:route"));
}

export function start(element, options = {}) {
  container = element;
  if (typeof options.load === "function") loader = options.load;
  window.addEventListener("hashchange", () => route());
  return route();
}
