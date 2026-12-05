// Formateo y normalización de texto, según el idioma en curso.

import { idiomaActual, texto, plural } from './idiomas.js';

/* El paso con el que se refrescan los `aria-label`/`aria-valuenow` de progreso:
 * de 10 en 10 para no inundar al lector de pantalla. Lo comparten Soulseek y
 * Podcasts, así que vive aquí y no en la vista de ninguno. */
export const PASO_ARIA = 10;

// Separadores de miles y decimales por idioma, escritos a mano: el Node del
// NAS no trae datos de idioma español y un `Intl.NumberFormat('es-ES')`
// devolvería los separadores en inglés.
const SEPARADORES = { es: { miles: '.', decimal: ',' }, en: { miles: ',', decimal: '.' } };

// Agrupa la parte entera de tres en tres con el separador del idioma en curso
// y une los decimales con el suyo; el signo negativo se conserva. Se exporta
// porque store.js la necesita para los kHz de formatoDetalle: sin ella se
// quedaba con la coma española clavada también en inglés.
export function conDecimales(numero, cifras) {
  const [entero, decimales] = numero.toFixed(cifras).split('.');
  const { miles, decimal } = SEPARADORES[idiomaActual()];
  const agrupado = entero.replace(/\B(?=(\d{3})+(?!\d))/g, miles);
  return decimales === undefined ? agrupado : `${agrupado}${decimal}${decimales}`;
}

export function fmtNum(n) { return conDecimales(Number(n), 0); }

/* Reloj del reproductor: aquí el cero es un valor legítimo («0:00»), no un
 * dato que falta, así que no puede compartir formateador con las duraciones de
 * la biblioteca, donde un cero sí significa «no se sabe». */
export function fmtReloj(ms) {
  const s = Math.max(0, Math.floor((ms || 0) / 1000));
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), ss = s % 60;
  return h
    ? `${h}:${String(m).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
    : `${m}:${String(ss).padStart(2, '0')}`;
}

export function fmtDur(ms) {
  if (!ms) return '—';
  const s = Math.round(ms / 1000);
  const h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), ss = s % 60;
  return h
    ? `${h}:${String(m).padStart(2, '0')}:${String(ss).padStart(2, '0')}`
    : `${m}:${String(ss).padStart(2, '0')}`;
}

export function fmtDurLong(ms) {
  const min = Math.round(ms / 60000);
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  const m = min % 60;
  return m ? `${fmtNum(h)} h ${m} min` : `${fmtNum(h)} h`;
}

/* «12 mar 2025», que es la fecha en su forma más corta que se sigue leyendo de
 * un vistazo en una columna de una lista.
 *
 * Escrita a mano y no con `Intl` a propósito: `Intl` depende de los datos de
 * idioma que traiga cada sistema, y hay compilaciones de Node —la del NAS, sin
 * ir más lejos— que no traen español y devuelven «Mar 12, 2025». Veinticuatro
 * abreviaturas —doce por idioma— no son una biblioteca.
 *
 * En inglés sale «día mes año» igual que en español («12 Mar 2025»), que es
 * inglés británico válido: es la misma columna de ancho fijo en las dos
 * lenguas, y el orden americano «mes día, año» no cabe. No es un descuido a
 * «arreglar» a la forma americana. */
const MESES = {
  es: ['ene', 'feb', 'mar', 'abr', 'may', 'jun', 'jul', 'ago', 'sep', 'oct', 'nov', 'dic'],
  en: ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'],
};
function fechaCorta(unixSec) {
  const d = new Date(unixSec * 1000);
  const meses = MESES[idiomaActual()];
  return `${d.getDate()} ${meses[d.getMonth()]} ${d.getFullYear()}`;
}
export function fmtDate(unixSec) {
  if (!unixSec) return '—';
  return fechaCorta(unixSec);
}
export function fmtFechaCorta(unixSec) {
  if (!unixSec) return '';
  return fechaCorta(unixSec);
}
// «mar 2024»: las etiquetas finas del eje del mapa ordenado por alta.
export function fmtMesAnio(unixSec) {
  if (!unixSec) return '';
  const d = new Date(unixSec * 1000);
  return `${MESES[idiomaActual()][d.getMonth()]} ${d.getFullYear()}`;
}

/* Días de calendario local entre dos instantes, no bloques de 24 h: lo de ayer
 * a las 23:00 visto hoy a las 8:00 es de ayer, y lo de hoy a primera hora es
 * «hoy». El redondeo absorbe los cambios de hora, en los que un día local dura
 * 23 o 25 h. */
function diasDeCalendario(segundosEpoca, ahora) {
  const desde = new Date(segundosEpoca * 1000);
  const hasta = new Date(ahora * 1000);
  const diaDesde = new Date(desde.getFullYear(), desde.getMonth(), desde.getDate());
  const diaHasta = new Date(hasta.getFullYear(), hasta.getMonth(), hasta.getDate());
  return Math.round((diaHasta - diaDesde) / 86400000);
}

/* Cuánto hace, en cristiano y corto, de un instante en segundos de época.
 *
 * Corto a propósito: esto va bajo la carátula de una tarjeta, compartiendo
 * anchura con el título, y en 158 px no cabe «nunca sonó · 15 meses en casa».
 * Por eso se salta el «hace» y por eso los años llevan un decimal en vez de
 * meses aparte.
 *
 * `ahora` se pasa para poder probarla sin depender del reloj de la máquina. */
export function fmtDesde(segundosEpoca, ahora = Date.now() / 1000) {
  if (!segundosEpoca) return '';
  const dias = diasDeCalendario(segundosEpoca, ahora);
  // Una fecha futura (el reloj del feed adelantado) también es «hoy».
  if (dias <= 0) return texto('formato.hoy');
  if (dias < 60) return plural('formato.dias', dias);
  const meses = Math.round(dias / 30.44);
  if (meses < 24) return plural('formato.meses', meses);
  return texto('formato.anios', { n: conDecimales(dias / 365.25, 1) });
}

export function fmtSize(bytes) {
  if (!bytes) return '—';
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(0) + ' KB';
  if (bytes < 1024 * 1024 * 1024) return conDecimales(bytes / (1024 * 1024), 1) + ' MB';
  return conDecimales(bytes / (1024 * 1024 * 1024), 2) + ' GB';
}

// Normaliza para búsqueda: minúsculas y sin diacríticos.
const RX_DIA = /[̀-ͯ]/g;
export function norm(s) {
  return (s || '').toLowerCase().normalize('NFD').replace(RX_DIA, '');
}

export function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, c => (
    { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
  ));
}

// debounce con rAF para trabajo ligado al render (con fallback si la pestaña
// está oculta, donde rAF no corre).
export function rafDebounce(fn) {
  let scheduled = false;
  return (...args) => {
    if (scheduled) return;
    scheduled = true;
    const run = () => { scheduled = false; fn(...args); };
    if (document.hidden) setTimeout(run, 16);
    else requestAnimationFrame(run);
  };
}
