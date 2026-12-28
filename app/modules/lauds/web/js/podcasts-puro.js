/* Funciones puras del módulo Podcasts (contrato podcasts-cliente): orden y
 * estado de los episodios, marcas de tiempo clicables, saneado de las notas del
 * feed y la búsqueda del capítulo o segmento que suena. Sin DOM y sin red: las
 * llama la vista y las comprueba herramientas/pruebas.js.
 *
 * Decisiones que el contrato dejaba abiertas y que aquí quedan fijadas:
 *  - `estadoVisible(ep)` devuelve `{estado, pct}` con `estado` en
 *    'nuevo' | 'empezado' | 'escuchado' | 'visto'. 'empezado' lleva `pct` (0–99)
 *    y los demás 0 o 100. Un episodio sin entrada de estado y sin ser de los
 *    nuevos del alta queda 'visto' (sin marca visible), que es el valor que el
 *    servidor ya calcula.
 *  - `enlaceMomento(base, eid, t)` antepone `base` (por ejemplo el origen) al
 *    dirección, para poder copiarlo a otro aparato; con base vacía devuelve solo
 *    `/lauds/podcasts/…`.
 */

import { esc, fmtFechaCorta } from './fmt.js';
import { texto } from './idiomas.js';
import { href } from './direccion.js';

/* Desde este tanto por uno se considera escuchado, aunque el servidor aún no lo
 * haya marcado: ≥ 95 %, como la arquitectura. */
import { UMBRAL_ESCUCHADO } from './podcasts-motor.js';
export { UMBRAL_ESCUCHADO };

/* Ordena los episodios por fecha sin tocar la lista de entrada. `orden` es
 * 'nuevos' (del más reciente al más viejo, por defecto) o 'antiguos'. */
export function ordenarEpisodios(eps, orden = 'nuevos') {
  const lista = Array.isArray(eps) ? eps.slice() : [];
  const signo = orden === 'antiguos' ? 1 : -1;
  lista.sort((a, b) => signo * ((Number(a && a.fecha) || 0) - (Number(b && b.fecha) || 0)));
  return lista;
}

/* La fecha de un episodio para la columna de la fila (y para el hero de la
 * página): sin el año cuando cae en el año en curso —como las demás listas de
 * la casa— y con él cuando es de otro. `ahora` (segundos de época) se pasa para
 * poder probarla sin depender del reloj. Pura. */
export function fechaEp(unix, ahora = Date.now() / 1000) {
  if (!unix) return '';
  const s = fmtFechaCorta(unix);
  return new Date(unix * 1000).getFullYear() === new Date(ahora * 1000).getFullYear()
    ? s.replace(/ \d{4}$/, '')
    : s;
}

/* El estado visible de un episodio: 'escuchado' (a mano o ≥ 95 %), 'empezado'
 * con su tanto por ciento, 'nuevo' o 'visto'. `ep` trae `duracion` y, si la hay,
 * `estado = {pos, estado}`. */
export function estadoVisible(ep) {
  const duracion = Number(ep && ep.duracion) || 0;
  const est = (ep && ep.estado) || null;
  const pos = Number(est && est.pos) || 0;
  if (est && est.estado === 'escuchado') return { estado: 'escuchado', pct: 100 };
  if (pos > 0 && duracion > 0) {
    const pct = (pos / duracion) * 100;
    if (pct >= UMBRAL_ESCUCHADO * 100) return { estado: 'escuchado', pct: 100 };
    return { estado: 'empezado', pct: Math.min(99, Math.round(pct)) };
  }
  if (est && est.estado === 'empezado') return { estado: 'empezado', pct: 0 };
  if (est && est.estado === 'nuevo') return { estado: 'nuevo', pct: 0 };
  return { estado: 'visto', pct: 0 };
}

// Una etiqueta HTML: `<nombre …>`, `</nombre>` o `<nombre/>`. Las comillas de
// los atributos se respetan, así que un `>` dentro de comillas no la cierra.
// Las notas vienen de un feed ajeno: la última alternativa excluye las dos
// comillas para que cada texto solo se pueda leer de una manera (si no, el
// retroceso es exponencial y cuelga la pestaña) y también `<`, que no cabe sin
// comillas en una etiqueta: así cada `<` que no llega a cerrar se para en el
// siguiente en vez de recorrer el tope entero (texto hostil con miles de `<a`).
// El tope acota lo que queda: un `<` seguido de texto largo sin `<` ni `>`.
const TOPE_TRAMOS_ETIQUETA = 1024;
const RX_ETIQUETA = new RegExp(`<\\/?\\s*([a-zA-Z][a-zA-Z0-9]*)((?:"[^"]*"|'[^']*'|[^<>"']){0,${TOPE_TRAMOS_ETIQUETA}}?)\\/?>`);

// ¿Es la apertura (`<a …>`) o el cierre (`</a>`) de un enlace?
const esAperturaAncla = (tag) => /^<a[\s/>]/i.test(tag);
const esCierreAncla = (tag) => /^<\/a\s*>/i.test(tag);

// Una hora, minuto y segundo de un texto: `h:mm:ss` o `mm:ss`, sin confundir
// dígitos pegados a dos puntos por los dos lados.
const RX_TIEMPO = /(?<![\d:])(?:(\d{1,2}):)?(\d{1,2}):(\d{2})(?![\d:])/g;

// Cada `h:mm:ss` o `mm:ss` de un tramo de texto, envuelto en el botón que lleva
// a ese minuto: `data-t` son los segundos totales y el aria-label lo dice.
function envolverTiempos(txt) {
  return txt.replace(RX_TIEMPO, (todo, h, m, s) => {
    const seg = (h ? Number(h) * 3600 : 0) + Number(m) * 60 + Number(s);
    return `<button class="pod-t" data-t="${seg}" aria-label="${esc(texto('podcasts.irA', { t: todo }))}">${todo}</button>`;
  });
}

/* Envuelve en `<button class="pod-t" data-t="s">` cada `h:mm:ss` o `mm:ss` del
 * texto, sin tocar las etiquetas ni los atributos. El texto que cae dentro de
 * un `<a>` se deja igual: un botón dentro de un enlace rompe el HTML. Recibe
 * las notas ya saneadas. */
export function marcasDeTiempo(htmlSaneado) {
  const src = String(htmlSaneado == null ? '' : htmlSaneado);
  let out = '';
  let last = 0;
  let enAncla = false;
  let m;
  const rx = new RegExp(RX_ETIQUETA, 'g');
  while ((m = rx.exec(src))) {
    const txt = src.slice(last, m.index);
    out += (enAncla ? txt : envolverTiempos(txt)) + m[0];
    if (esAperturaAncla(m[0])) enAncla = true;
    else if (esCierreAncla(m[0])) enAncla = false;
    last = rx.lastIndex;
  }
  const txt = src.slice(last);
  return out + (enAncla ? txt : envolverTiempos(txt));
}

// Lista blanca de etiquetas de las notas; todo lo demás se queda en su texto.
const ETIQUETAS = new Set(['p', 'br', 'a', 'b', 'strong', 'i', 'em', 'ul', 'ol', 'li', 'blockquote', 'h3', 'h4']);

// Atributos permitidos en un `<a>`: solo `href` http/https; siempre abre fuera
// con `noopener noreferrer`.
function atributosAncla(resto) {
  let href = '';
  const m = /(?:^|\s)href\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))/i.exec(resto || '');
  const url = m ? (m[1] != null ? m[1] : m[2] != null ? m[2] : m[3]) : '';
  // `escaparAtributo` y no `esc`: un `&amp;` que ya venía del feed se respeta.
  if (/^https?:\/\/\S+$/i.test(url)) href = ` href="${escaparAtributo(url)}"`;
  return `${href} target="_blank" rel="noopener noreferrer"`;
}

/* Sanea las notas HTML del feed: deja la lista blanca (con `a` solo a
 * http/https y `br` sin cierre) y a todo lo demás le quita la etiqueta,
 * conservando su texto. Sin DOM: recorre las etiquetas con una expresión. */
export function sanearNotas(html) {
  const src = String(html == null ? '' : html).replace(/<!--[\s\S]*?-->/g, '');
  let out = '';
  let last = 0;
  let m;
  const rx = new RegExp(RX_ETIQUETA, 'g');
  while ((m = rx.exec(src))) {
    out += escaparTexto(src.slice(last, m.index));
    last = rx.lastIndex;
    const nombre = m[1].toLowerCase();
    // El contenido de `<style>` y `<script>` no se pinta nunca: se descarta
    // entero hasta la etiqueta de cierre (o hasta el final si no la hay).
    if (nombre === 'script' || nombre === 'style') {
      const fin = new RegExp(`<\\/\\s*${nombre}\\s*>`, 'i').exec(src.slice(last));
      last = fin ? last + fin.index + fin[0].length : src.length;
      rx.lastIndex = last;
      continue;
    }
    if (!ETIQUETAS.has(nombre)) continue;
    if (nombre === 'br') { out += '<br>'; continue; }
    if (/^<\//.test(m[0])) { out += `</${nombre}>`; continue; }
    out += nombre === 'a' ? `<a${atributosAncla(m[2])}>` : `<${nombre}>`;
  }
  return out + escaparTexto(src.slice(last));
}

/* Texto fuera de etiquetas: un `<` o `>` suelto (etiqueta sin cerrar) no
 * puede llegar crudo al HTML. Las entidades ya escritas se respetan. */
function escaparTexto(t) {
  return t.replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

// --- maquetación de la descripción y las notas (tarea 82) -----------------
//
// El feed llega con etiquetas sueltas, saltos de línea y URLs desnudas; esto
// lo convierte en el HTML que se pinta, reutilizando la lista blanca de
// sanearNotas. El separador elegido para una línea de guiones es un `<hr>`.

// Una línea hecha solo de tres o más guiones, guiones bajos, iguales o
// asteriscos (con espacios alrededor) es un separador, no texto.
const RX_SEPARADOR = /^\s*[-_=*]{3,}\s*$/;

// Una URL suelta, sin espacios ni comillas; la puntuación final se separa.
const RX_URL_SUELTA = /https?:\/\/[^\s<>"']+/gi;

/* El `&` de un atributo se escapa una sola vez: el que ya forma entidad
 * (`&amp;`) se respeta, para no escapar dos veces lo que ya venía escapado. */
function escaparAtributo(t) {
  return String(t)
    .replace(/&(?!(?:[a-zA-Z][a-zA-Z0-9]*|#\d+|#x[0-9a-fA-F]+);)/g, '&amp;')
    .replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

// Una entidad HTML al final de la URL (`&amp;`, `&#39;`, `&#x27;`…).
const RX_ENTIDAD_FINAL = /&(?:[a-zA-Z][a-zA-Z0-9]*|#\d+|#x[0-9a-fA-F]+);$/;

// Enlaza cada URL suelta de un tramo de texto (solo http/https, siempre a
// pestaña nueva sin opener), dejando fuera la puntuación que la cierra.
function enlazarSueltas(linea) {
  return String(linea).replace(RX_URL_SUELTA, (url) => {
    const cola = /[.,;:!?)\]]+$/.exec(url);
    let limpia = url;
    let resto = '';
    // El `;` que cierra una entidad (`&…;`) no es puntuación: se queda en la URL.
    if (cola && !(url.endsWith(';') && RX_ENTIDAD_FINAL.test(url))) {
      limpia = url.slice(0, url.length - cola[0].length);
      resto = cola[0];
    }
    if (!/^https?:\/\/\S+$/i.test(limpia)) return url;
    return `<a href="${escaparAtributo(limpia)}" target="_blank" rel="noopener noreferrer">${limpia}</a>${resto}`;
  });
}

/* Da formato a un tramo de texto: quita los espacios finales de las líneas
 * que acaban en salto (los de la última se dejan, que pueden separar de una
 * etiqueta), un salto es un `<br>` y dos o más el hueco de un párrafo (dos
 * `<br>`), una línea de separador pasa a `<hr>` y las URLs sueltas se enlazan.
 * Dentro de un `<a>` no se enlaza ni se buscan separadores, y dentro de una
 * etiqueta de bloque tampoco se ponen separadores (un `<hr>` dentro de un `<p>`
 * no es válido). */
function darFormatoTexto(txt, enAncla, enBloque) {
  const lineas = String(txt).split('\n');
  const ultima = lineas.length - 1;
  const salida = lineas.map((linea, i) => {
    const l = i < ultima ? linea.replace(/[ \t]+$/, '') : linea;
    if (!enAncla && !enBloque && RX_SEPARADOR.test(l)) return '<hr>';
    return enAncla ? l : enlazarSueltas(l);
  });
  return salida.join('<br>');
}

// Etiquetas de bloque de la lista blanca: meter un `<br>` o un `<hr>` en su
// interior rompería el párrafo o la lista.
const BLOQUES = new Set(['p', 'ul', 'ol', 'li', 'blockquote', 'h3', 'h4']);

// ¿La etiqueta `tag` es una de bloque (de apertura o de cierre)?
const esBloqueDe = (tag) => {
  const m = /^<\/?\s*([a-zA-Z][a-zA-Z0-9]*)/.exec(tag);
  return !!m && BLOQUES.has(m[1].toLowerCase());
};

// ¿El tramo entre dos etiquetas es solo espacios, con al menos un salto?
const soloEspacios = (t) => /^[ \t\r\n]*$/.test(t) && /[\r\n]/.test(t);

// Recorre el HTML saneado y aplica el formato a los tramos de texto, llevando
// la cuenta de si van dentro de un `<a>` (donde no se toca nada más) y de si
// van dentro de una etiqueta de bloque.
function formatearTexto(html) {
  const src = String(html == null ? '' : html);
  let out = '';
  let last = 0;
  let enAncla = false;
  let enBloque = 0;
  let previo = '';
  let m;
  const rx = new RegExp(RX_ETIQUETA, 'g');
  while ((m = rx.exec(src))) {
    const txt = src.slice(last, m.index);
    // El hueco entre dos etiquetas de bloque (p, li, …) no es un `<br>`.
    out += (soloEspacios(txt) && (esBloqueDe(previo) || esBloqueDe(m[0])))
      ? ''
      : darFormatoTexto(txt, enAncla, enBloque > 0);
    out += m[0];
    if (esAperturaAncla(m[0])) enAncla = true;
    else if (esCierreAncla(m[0])) enAncla = false;
    if (esBloqueDe(m[0])) {
      if (/^<\//.test(m[0])) enBloque = Math.max(0, enBloque - 1);
      else enBloque++;
    }
    previo = m[0];
    last = rx.lastIndex;
  }
  const txt = src.slice(last);
  out += (soloEspacios(txt) && esBloqueDe(previo)) ? '' : darFormatoTexto(txt, enAncla, enBloque > 0);
  return out;
}

/* Maqueta la descripción de un podcast (y las notas de un episodio): sanea con
 * la lista blanca de las notas y reparte en párrafos, separadores y enlaces lo
 * que el feed traía en texto plano. Pura; la usan la ficha y el episodio. */
export function descripcionHtml(html) {
  let out = formatearTexto(sanearNotas(String(html == null ? '' : html).trim()));
  out = out.replace(/[ \t]+<br>/g, '<br>');
  out = out.replace(/(?:<br>){3,}/g, '<br><br>');
  out = out.replace(/(?:<br>)*(<hr>)(?:<br>)*/g, '$1');
  out = out.replace(/^(?:<br>)+/, '').replace(/(?:<br>)+$/, '');
  return out.trim();
}

/* El capítulo que contiene `t`: el de tiempo de inicio mayor que no pase de
 * `t`. Sin capítulos, o si `t` va antes del primero, null. */
export function capituloEn(caps, t) {
  if (!Array.isArray(caps) || !caps.length) return null;
  const s = Number(t) || 0;
  let enc = null;
  let mejor = -Infinity;
  for (const c of caps) {
    const ini = Number(c && c.t);
    if (Number.isFinite(ini) && ini <= s && ini > mejor) { mejor = ini; enc = c; }
  }
  return enc;
}

/* El segmento de transcripción en el que cae `t`: el que lo contiene por su
 * intervalo [t, fin). Si `t` va después del final, el último; si va antes del
 * primero, null. Sin segmentos, null. */
export function segmentoEn(segs, t) {
  if (!Array.isArray(segs) || !segs.length) return null;
  const s = Number(t) || 0;
  let ultimo = null;
  for (const g of segs) {
    if (!g) continue;
    const ini = Number(g.t) || 0;
    const fin = g.fin == null ? Infinity : Number(g.fin);
    if (s >= ini && s < fin) return g;
    if (ini <= s) ultimo = g;
  }
  return ultimo;
}

/* El enlace compartible de un momento: el hash del episodio con el segundo;
 * `base` (el origen) se antepone para copiarlo a otro aparato. */
export function enlaceMomento(base, eid, t) {
  const b = String(base == null ? '' : base).replace(/\/$/, '');
  const seg = Math.max(0, Math.floor(Number(t) || 0));
  return `${b}${href(`#/podcasts/episodio/${encodeURIComponent(String(eid == null ? '' : eid))}?t=${seg}`)}`;
}

/* Interpreta la ruta de podcasts (contrato podcasts-vista, tanda C2). Devuelve
 * un descriptor según el hash completo: `{clase:'lista', tab}` (tab
 * 'suscripciones' | 'novedades' | 'descargados'), `{clase:'ficha', id}`,
 * `{clase:'episodio', eid, t}` (con el segundo de `?t=`, 0 si no lo trae) o
 * `{clase:'otra'}`. Los ids de podcast son 16 hex, así que 'novedades',
 * 'descargados', 'seguir' y 'episodio' no chocan con ninguno. Pura. */
export function rutaPodcasts(hash) {
  const h = String(hash == null ? '' : hash);
  const iQ = h.indexOf('?');
  const camino = (iQ >= 0 ? h.slice(0, iQ) : h).replace(/^#?\/?/, '');
  const partes = camino.split('/').filter(Boolean);
  if (partes[0] !== 'podcasts') return { clase: 'otra' };
  const seg = partes[1] || '';
  if (seg === 'episodio') {
    const bruto = iQ >= 0 ? new URLSearchParams(h.slice(iQ + 1)).get('t') : null;
    const t = Number(bruto);
    return { clase: 'episodio', eid: partes[2] || '', t: Number.isFinite(t) && t > 0 ? Math.floor(t) : 0 };
  }
  if (seg === 'novedades' || seg === 'descargados' || seg === 'seguir') return { clase: 'lista', tab: seg };
  if (seg) return { clase: 'ficha', id: seg };
  return { clase: 'lista', tab: 'suscripciones' };
}

/* La fila «Podcasts» del menú, justo DETRÁS de «Radio» (o de «Explorador» si
 * la radio no está), y solo con el módulo encendido. El cuarto elemento de la
 * tupla es el contador de Novedades (0 no se pinta); el ajuste
 * `podcastsCuentaEnMenu` lo apaga solo con `false`, así que si falta se enseña.
 * Pura y exportada, como `filaRadioNav` de config.js. */
export function filaNavPodcasts(entradas, ajustes, nuevos) {
  if (!ajustes || !ajustes.podcastsActivo) return entradas;
  const lista = Array.isArray(entradas) ? entradas : [];
  const n = ajustes.podcastsCuentaEnMenu === false ? 0 : Math.max(0, Number(nuevos) || 0);
  const fila = ['podcasts', texto('podcasts.titulo'), 'podcast', n];
  let i = lista.findIndex(([ruta]) => ruta === 'radio');
  if (i === -1) i = lista.findIndex(([ruta]) => ruta === 'explorador');
  if (i === -1) return [...lista, fila];
  return [...lista.slice(0, i + 1), fila, ...lista.slice(i + 1)];
}

/* El estado de la descarga de un episodio, ya resumido para pintarlo: 'nada'
 * (sin descarga o desconocido), 'cola', 'bajando' (con `pct`), 'lista' o
 * 'fallo' (con `error`). Pura. */
export function estadoDescarga(ep) {
  const d = ep && ep.descarga;
  if (!d || typeof d !== 'object') return { estado: 'nada' };
  const estado = String(d.estado || '');
  if (estado === 'bajando') {
    const pct = Number(d.pct);
    return { estado: 'bajando', pct: Number.isFinite(pct) && pct > 0 ? Math.min(99, Math.round(pct)) : 0 };
  }
  if (estado === 'cola') return { estado: 'cola' };
  if (estado === 'lista') return { estado: 'lista' };
  if (estado === 'fallo') return { estado: 'fallo', error: String(d.error || '') };
  return { estado: 'nada' };
}

/* El estado del botón de la columna 5 (contrato podcasts-boton-descarga §1 y
 * §3): el de la descarga o el pasajero que solo conoce el navegador mientras
 * espera al servidor ('pidiendo' al POST, 'borrando' al DELETE). `pct` va
 * 0-100 y solo cuenta en 'bajando'. Pura. */
export function estadoBotonDescarga(ep, pendiente = '') {
  if (pendiente === 'pidiendo' || pendiente === 'borrando') return { estado: pendiente, pct: 0 };
  const e = estadoDescarga(ep);
  if (e.estado === 'bajando') return { estado: 'bajando', pct: e.pct };
  if (e.estado === 'fallo') return { estado: 'fallo', pct: 0, error: e.error };
  if (e.estado === 'lista') return { estado: 'lista', pct: 100 };
  return { estado: e.estado, pct: 0 };
}

// Las claves de texto del botón por estado (contrato §4): el aria-label y el
// title.
const BOTON_DESCARGA_TEXTOS = {
  nada: { aria: 'podcasts.descargarEp', title: 'podcasts.descargar' },
  pidiendo: { aria: 'podcasts.enColaEp', title: 'podcasts.enCola' },
  cola: { aria: 'podcasts.enColaEp', title: 'podcasts.enCola' },
  bajando: { aria: 'podcasts.descargandoEp', title: 'podcasts.descargando' },
  lista: { aria: 'podcasts.borrarDescargaEp', title: 'podcasts.borrarDescarga' },
  borrando: { aria: 'podcasts.borrandoDescarga', title: 'podcasts.borrarDescarga' },
  fallo: { aria: 'podcasts.reintentarDescarga', title: 'podcasts.falloDescarga' },
};

/* Las claves de texto (`aria-label` y `title`) de cada estado del botón. Pura. */
export function textosBotonDescarga(estado) {
  return BOTON_DESCARGA_TEXTOS[estado] || BOTON_DESCARGA_TEXTOS.nada;
}

/* El recorte del relleno verde (`clip-path`, contrato §2) para un tanto por
 * ciento 0-100: el trazo del icono empieza al 12,7 % del alto y ocupa el
 * 72,5 %, así que el verde arranca con el primer punto y acaba justo en el
 * suelo al 100 %. Devuelve un `inset` de arriba abajo. Pura. */
export function recorteDescarga(pct) {
  const p = Math.max(0, Math.min(100, Number(pct) || 0));
  return `inset(0 0 ${(87.3 - p * 0.725).toFixed(2)}% 0)`;
}

/* Ordena la lista de descargas según el criterio de la arquitectura:
 * 'descarga' (fecha de descarga, la más nueva primero), 'fecha' (fecha del
 * episodio, la más nueva primero), 'podcast' (por título), 'duracion' (la más
 * larga primero) o 'escuchado' (los sin escuchar primero). */
export function ordenarDescargas(lista, criterio = 'descarga') {
  const l = Array.isArray(lista) ? lista.slice() : [];
  const fechaDescarga = (x) => Number(x && x.descarga && x.descarga.fecha) || 0;
  const fechaDe = (x) => Number(x && x.fecha) || 0;
  const tituloPodcast = (x) => String((x && (x.podcastTitulo || x.podcast)) || '').toLowerCase();
  const duracion = (x) => Number(x && x.duracion) || 0;
  const escuchado = (x) => ((x && x.estado && x.estado.estado === 'escuchado') ? 1 : 0);
  const comparadores = {
    descarga: (a, b) => fechaDescarga(b) - fechaDescarga(a),
    fecha: (a, b) => fechaDe(b) - fechaDe(a),
    podcast: (a, b) => (tituloPodcast(a) < tituloPodcast(b) ? -1 : tituloPodcast(a) > tituloPodcast(b) ? 1 : 0),
    duracion: (a, b) => duracion(b) - duracion(a),
    escuchado: (a, b) => escuchado(a) - escuchado(b),
  };
  l.sort(comparadores[criterio] || comparadores.descarga);
  return l;
}
