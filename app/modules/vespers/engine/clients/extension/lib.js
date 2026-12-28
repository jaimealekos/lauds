// Funciones puras de la extensión de orxata. Módulo ES (lo importan las
// pruebas, el service worker y la página de opciones).

/** Configuración por defecto de la extensión. */
export const DEFAULTS = {
  server: "http://nas:8096",
  token: "",
  interceptDownloads: true,
};

/**
 * Clasifica un enlace: "magnet", "torrent" o null si no interesa.
 * Un magnet empieza por "magnet:?"; un torrent es http(s) con el pathname
 * o algún valor de la query acabados en ".torrent". URL inválida → null.
 */
export function classifyLink(href) {
  if (typeof href !== "string") {
    return null;
  }
  if (/^magnet:\?/i.test(href)) {
    return "magnet";
  }
  let url;
  try {
    url = new URL(href);
  } catch {
    return null;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") {
    return null;
  }
  if (url.pathname.toLowerCase().endsWith(".torrent")) {
    return "torrent";
  }
  for (const value of url.searchParams.values()) {
    if (value.toLowerCase().endsWith(".torrent")) {
      return "torrent";
    }
  }
  return null;
}

/**
 * Normaliza la URL del servidor: le quita la barra final y le añade
 * "http://" si le falta el esquema. Lanza Error si no es una URL válida.
 */
export function normalizeServer(url) {
  const value = String(url == null ? "" : url).trim();
  const withScheme = /^[a-z][a-z0-9+.-]*:\/\//i.test(value) ? value : `http://${value}`;
  let parsed;
  try {
    parsed = new URL(withScheme);
  } catch {
    throw new Error(`URL de servidor no válida: ${url}`);
  }
  return parsed.toString().replace(/\/+$/, "");
}

/**
 * Indica si unos bytes parecen un .torrent: el fichero bencode empieza por
 * "d" y contiene la clave "4:info".
 */
export function looksLikeTorrent(bytes) {
  if (!bytes || bytes.length === 0) {
    return false;
  }
  if (bytes[0] !== 0x64) {
    return false;
  }
  return new TextDecoder("latin1").decode(bytes).includes("4:info");
}

/**
 * Texto de la notificación a partir de una lista de AddResult.
 * Uno: "Añadido: <nombre>", "Ya estaba: <nombre>" o "Error: <mensaje>".
 * Varios: "N añadidos, M ya estaban, K con error".
 */
export function resultMessage(results) {
  if (!Array.isArray(results) || results.length === 0) {
    return "";
  }
  if (results.length === 1) {
    const result = results[0];
    if (result.status === "added") {
      return `Añadido: ${result.name}`;
    }
    if (result.status === "merged") {
      return `Ya estaba: ${result.name}`;
    }
    return `Error: ${result.message}`;
  }
  let added = 0;
  let merged = 0;
  let failed = 0;
  for (const result of results) {
    if (result.status === "added") {
      added += 1;
    } else if (result.status === "merged") {
      merged += 1;
    } else {
      failed += 1;
    }
  }
  return `${added} añadidos, ${merged} ya estaban, ${failed} con error`;
}
