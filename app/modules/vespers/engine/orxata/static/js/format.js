// Formatos puros de cifras de la interfaz (docs/UI.md §1.4).
// Módulo ES sin DOM: lo usan la UI y las pruebas con node:test.

// Espacio fino no separable entre cifra y unidad y antes de "%".
const NARROW = "\u202f";

// Escapa un valor para insertarlo como texto o atributo HTML.
export function esc(value) {
  return String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

// Icono del sprite SVG en línea (docs/UI.md §2).
export function icon(name, cls = "") {
  return `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

// Número con separador decimal de es-ES y sin decimales de relleno.
function decimal(value, digits) {
  return value.toLocaleString("es-ES", { maximumFractionDigits: digits });
}

// Número con un número fijo de decimales (los rellena con ceros).
function fixed(value, digits) {
  return value.toLocaleString("es-ES", {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
  });
}

// Base 1024 con tres cifras significativas (un decimal a partir de 10,
// ninguno a partir de 100) y unidad B, KB, MB, GB o TB.
export function bytes(n) {
  if (n == null || !Number.isFinite(n) || n < 0) {
    return "—";
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = n;
  let i = 0;
  while (value >= 1024 && i < units.length - 1) {
    value /= 1024;
    i += 1;
  }
  const digits = value >= 100 ? 0 : value >= 10 ? 1 : 2;
  return `${decimal(value, digits)}${NARROW}${units[i]}`;
}

// Tamaño + "/s"; 0 o menos de 1 KB/s se muestra "—".
export function rate(n) {
  if (n == null || !Number.isFinite(n) || n < 1024) {
    return "—";
  }
  return `${bytes(n)}/s`;
}

// Tiempo restante: null → ∞.
export function eta(s) {
  if (s == null || !Number.isFinite(s)) {
    return "∞";
  }
  if (s < 60) {
    return "<1 min";
  }
  if (s < 3600) {
    return `${Math.floor(s / 60)} min`;
  }
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return `${h} h ${pad2(m)} min`;
  }
  const d = Math.floor(s / 86400);
  if (d >= 100) {
    return ">99 d";
  }
  return `${d} d ${Math.floor((s % 86400) / 3600)} h`;
}

// Ratio con dos decimales; a partir de 100, "100+".
export function ratio(x) {
  if (x == null || !Number.isFinite(x)) {
    return "—";
  }
  if (x >= 100) {
    return "100+";
  }
  return fixed(x, 2);
}

// Duración de siembra.
export function duration(s) {
  if (s == null || !Number.isFinite(s) || s < 0) {
    return "—";
  }
  if (s < 3600) {
    return `${Math.floor(s / 60)} min`;
  }
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    return `${h} h ${pad2(m)} min`;
  }
  const d = Math.floor(s / 86400);
  return `${d} d ${Math.floor((s % 86400) / 3600)} h`;
}

// Porcentaje: progress es una fracción 0..1; nunca llega a 100 si no es 1.
export function percent(p) {
  if (p == null || !Number.isFinite(p)) {
    return "—";
  }
  if (p >= 1) {
    return `100${NARROW}%`;
  }
  let v = p * 100;
  if (v > 99.9) {
    v = 99.9;
  }
  return `${fixed(v, 1)}${NARROW}%`;
}

// Votos abreviados de la ficha de película (docs/UI.md §14.7.2).
export function formatVotes(n) {
  if (n == null || !Number.isFinite(n) || n <= 0) {
    return "";
  }
  const value = Math.round(n);
  if (value <= 1) {
    return "1 voto";
  }
  if (value < 10000) {
    return `${value.toLocaleString("es-ES", { useGrouping: "always", maximumFractionDigits: 0 })} votos`;
  }
  if (value < 999500) {
    return `${Math.round(value / 1000)}${NARROW}mil votos`;
  }
  return `${decimal(value / 1e6, 1)}${NARROW}M votos`;
}

// Tramo de color del Metascore (docs/UI.md §14.7.2).
export function metascoreTone(score) {
  if (score == null || !Number.isFinite(score)) {
    return null;
  }
  if (score >= 61) {
    return "hi";
  }
  if (score >= 40) {
    return "mid";
  }
  return "lo";
}

// Iniciales de un nombre para el reparto sin foto (docs/UI.md §14.7.2).
export function initials(name) {
  const words = String(name ?? "").trim().split(/\s+/).filter(Boolean);
  if (!words.length) {
    return "?";
  }
  const first = words[0].charAt(0);
  const last = words[words.length - 1].charAt(0);
  return (words.length > 1 ? first + last : first).toUpperCase();
}

// Fecha absoluta dd/mm/aaaa hh:mm.
export function dateTime(epoch) {
  if (epoch == null || !Number.isFinite(epoch)) {
    return "—";
  }
  const d = new Date(epoch * 1000);
  return (
    `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}/${d.getFullYear()} ` +
    `${pad2(d.getHours())}:${pad2(d.getMinutes())}`
  );
}

// Fecha relativa de las listas; a partir de 30 días, fecha dd/mm/aaaa.
export function relTime(epoch, now) {
  if (epoch == null || !Number.isFinite(epoch)) {
    return "—";
  }
  const t = Number.isFinite(now) ? now : Math.floor(Date.now() / 1000);
  const diff = Math.max(0, Math.floor(t - epoch));
  if (diff < 60) {
    return `hace ${diff} s`;
  }
  if (diff < 3600) {
    return `hace ${Math.floor(diff / 60)} min`;
  }
  if (diff < 86400) {
    return `hace ${Math.floor(diff / 3600)} h`;
  }
  if (diff < 30 * 86400) {
    return `hace ${Math.floor(diff / 86400)} d`;
  }
  const d = new Date(epoch * 1000);
  return `${pad2(d.getDate())}/${pad2(d.getMonth() + 1)}/${d.getFullYear()}`;
}
