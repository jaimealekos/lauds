// Decisiones puras de navegación (docs/UI.md §4). Sin DOM.

const LIST_TABS = ["descargando", "descargado", "compartiendo", "errores"];

// Con la pantalla ya montada: ¿actualizar en sitio o remontar? Solo se actualiza
// si es el mismo módulo y exporta update(params).
export function routeAction(current, next) {
  return current === next && typeof next?.update === "function" ? "update" : "mount";
}

// Sección de la pantalla RSS a partir de los parámetros de la ruta (#/rss…).
// "#/rss" y "#/rss/feeds" son la pestaña de feeds.
export function rssSectionOf(params = {}) {
  if (params.section === "rules") return "rules";
  if (params.section === "new") return "new";
  if (params.section === "yts") return "yts";
  return "feed";
}

// Ruta de Buscar (docs/UI.md §4 y §12): #/buscar, #/buscar/nueva,
// #/buscar/<id> y #/buscar?q=…&cat=… (enlaces antiguos).
export function parseSearchRoute(hash) {
  const raw = String(hash || "").replace(/^#/, "");
  const [path, query = ""] = raw.split("?");
  const parts = path.split("/").filter(Boolean);
  if (parts[0] !== "buscar") return null;
  const params = new URLSearchParams(query);
  const q = (params.get("q") || "").trim();
  const segment = parts[1];
  if (segment === "motores") return { kind: "new" };
  if (segment === "nueva") return { kind: "new" };
  if (segment) return { kind: "tab", id: segment };
  if (q) {
    return { kind: "legacy", query: q, category: params.get("cat") || "all" };
  }
  if (params.has("q")) return { kind: "new" };
  return { kind: "last" };
}

// A dónde ir tras añadir desde el diálogo (docs/UI.md §9): la pestaña
// Descargando, salvo que ya se esté en ella o que se venga de RSS, donde el
// usuario debe volver al feed en el mismo sitio.
export function addDestination(hash) {
  const path = String(hash || "").replace(/^#/, "").replace(/^\/+/, "").split("?")[0];
  if (path === "lista/descargando" || path === "rss" || path.startsWith("rss/")) {
    return null;
  }
  return "#/lista/descargando";
}

// Destino activo único de la barra (docs/UI.md §5): la pestaña de la Lista en
// #/, #/lista/… o rutas desconocidas; Buscar en #/buscar…; y el destino de la
// derecha en Estadísticas, RSS y Ajustes.
export function activeNav(hash, listTab) {
  const raw = String(hash || "").replace(/^#/, "");
  const path = raw.split("?")[0];
  const parts = path.split("/").filter(Boolean);
  const fallback = LIST_TABS.includes(listTab) ? listTab : "descargando";
  const first = parts[0];
  if (!first || first === "lista") {
    return LIST_TABS.includes(parts[1]) ? parts[1] : fallback;
  }
  if (first === "buscar") {
    return parts[1] === "motores" ? "ajustes" : "buscar";
  }
  if (first === "estadisticas") return "estadisticas";
  if (first === "rss") return "rss";
  if (first === "ajustes") return "ajustes";
  return fallback;
}
