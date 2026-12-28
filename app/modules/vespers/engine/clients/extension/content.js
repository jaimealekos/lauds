// Content script: intercepta clics en enlaces magnet y .torrent y se los
// envía al service worker. No puede importar módulos, así que classifyLink
// está copiada de lib.js (mantener ambas sincronizadas); la copia es
// intencionada porque los content scripts no importan módulos ES.

function classifyLink(href) {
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

// Las webs con capa de anuncios relanzan el clic con a.click(): el clic llega
// como sintético justo después de uno real. Solo se acepta dentro de esta
// ventana y un único sintético por clic real, no toda la activación del usuario.
const SYNTHETIC_CLICK_WINDOW_MS = 1000;
let lastTrustedClickAt = 0;

window.addEventListener(
  "click",
  (event) => {
    if (event.isTrusted) {
      lastTrustedClickAt = Date.now();
    } else if (
      lastTrustedClickAt === 0 ||
      Date.now() - lastTrustedClickAt > SYNTHETIC_CLICK_WINDOW_MS
    ) {
      // 0 es el centinela de «sin clic real» (y de gesto ya consumido).
      return;
    }
    if (event.button !== 0) {
      return;
    }
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) {
      return;
    }
    if (!(event.target instanceof Element)) {
      return;
    }
    const anchor = event.target.closest("a[href]");
    if (!anchor) {
      return;
    }
    const type = classifyLink(anchor.href);
    if (!type) {
      return;
    }
    if (!event.isTrusted) {
      // Consume el gesto solo al enviar, para que un clic real no dispare varios.
      lastTrustedClickAt = 0;
    }
    // Tras recargar o desinstalar la extensión, este script queda huérfano
    // (chrome.runtime.id desaparece). Sin tocar el evento, el enlace sigue su
    // curso normal y lo abre el manejador del sistema.
    if (!chrome.runtime || !chrome.runtime.id) {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    // En MV3 sendMessage devuelve una promesa: se recoge tanto su rechazo
    // como un fallo inmediato, para que el clic nunca se pierda sin aviso.
    const warn = (error) => {
      console.error(
        "orxata: no se pudo enviar el enlace a la extensión; recarga la página (F5) y vuelve a intentarlo.",
        error,
      );
    };
    try {
      chrome.runtime
        .sendMessage({ type, href: anchor.href, referrer: location.href })
        .catch(warn);
    } catch (error) {
      warn(error);
    }
  },
  true,
);
