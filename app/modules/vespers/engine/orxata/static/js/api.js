// Cliente HTTP y SSE contra la API de docs/API.md.
// Errores del servidor → ApiError con `status` y el `message` del JSON.

export class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

const CSRF_HEADER = "X-Orxata-Request";

// Raíz de la web según de dónde se cargó este módulo: «/» en orxata suelta y
// «/api/vespers/web/» dentro de lauds.
const BASE = new URL("../../", import.meta.url);

function resolve(path) {
  return new URL(path.replace(/^\//, ""), BASE).href;
}

function reportAuthRequired() {
  window.dispatchEvent(new Event("auth-required"));
}

async function handle(res) {
  const type = res.headers.get("content-type") || "";
  const data = type.includes("application/json") ? await res.json().catch(() => null) : null;
  if (res.status === 401) {
    reportAuthRequired();
    throw new ApiError(401, data?.error || "No autenticado.");
  }
  if (!res.ok) {
    throw new ApiError(
      res.status,
      data?.error || `Falló la petición (código ${res.status}). Reintenta en unos segundos.`,
    );
  }
  return data;
}

export async function request(method, path, body, options = {}) {
  const fetchOptions = {
    method,
    credentials: "same-origin",
    headers: { [CSRF_HEADER]: "1" },
  };
  if (options.signal) fetchOptions.signal = options.signal;
  if (body !== undefined) {
    fetchOptions.headers["Content-Type"] = "application/json";
    fetchOptions.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(resolve(path), fetchOptions);
  } catch {
    throw new ApiError(0, "El servidor no responde.");
  }
  return handle(res);
}

export async function upload(path, formData) {
  let res;
  try {
    res = await fetch(resolve(path), {
      method: "POST",
      credentials: "same-origin",
      headers: { [CSRF_HEADER]: "1" },
      body: formData,
    });
  } catch {
    throw new ApiError(0, "El servidor no responde.");
  }
  return handle(res);
}

// Conexión SSE con reconexión y espera creciente (docs/UI.md §17).
export function connectEvents(handlers = {}) {
  const delays = [1, 2, 5, 10, 30];
  let source = null;
  let retry = 0;
  let timer = null;

  function status(state, seconds) {
    handlers.status?.(state, seconds);
  }

  function schedule() {
    const wait = delays[Math.min(retry, delays.length - 1)];
    retry += 1;
    status("closed", wait);
    timer = setTimeout(open, wait * 1000);
  }

  function open() {
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
    source?.close();
    source = new EventSource(resolve("/api/events"));
    source.addEventListener("open", () => {
      retry = 0;
      status("connected");
    });
    source.addEventListener("full", (event) => {
      handlers.full?.(JSON.parse(event.data));
    });
    source.addEventListener("delta", (event) => {
      handlers.delta?.(JSON.parse(event.data));
    });
    source.addEventListener("notice", (event) => {
      handlers.notice?.(JSON.parse(event.data));
    });
    source.addEventListener("error", () => {
      if (source.readyState === EventSource.CLOSED) {
        handleClosed();
      } else {
        status("reconnecting");
      }
    });
  }

  // Si la conexión queda cerrada, comprueba la sesión antes de reintentar.
  async function handleClosed() {
    try {
      const res = await fetch(resolve("/api/session"), { credentials: "same-origin" });
      const data = await res.json().catch(() => null);
      if (res.ok && data && !data.authenticated && !data.trusted) {
        reportAuthRequired();
        return;
      }
    } catch {
      // Sin red: se reintenta con espera creciente.
    }
    schedule();
  }

  open();
  return {
    retryNow() {
      retry = 0;
      open();
    },
  };
}

// «Cerrar sesión» no se ofrece solo en red de confianza sin contraseña: dejaría fuera sin forma de volver.
export function canLogout(session) {
  return !(session?.trusted && !session?.password_set);
}
