/* Las vistas `#/radio/historial` y `#/radio/deseos` del módulo Radio
 * (docs/modulos/radio-memoria.md, pantallas F y G del documento gráfico):
 * lo que ha sonado por días con filtro por emisora, y la lista de deseos con
 * «La tengo», quitar con deshacer y exportar a CSV o texto.
 *
 * Las piezas puras (etiqueta de día, filtro, CSV y texto) no tocan el DOM y se
 * prueban en herramientas/pruebas.js; el resto se monta al entrar en la vista y
 * habla con la API por radio-api.js. Sin dependencias.
 */

import { esc, fmtNum } from './fmt.js';
import { texto, idiomaActual } from './idiomas.js';
import { I } from './icons.js';
import { toast, openMenu } from './ui.js';
import { radioApi, urlLogo } from './radio-api.js';
import { crearBuscador, partirTitulo } from './radio-coincidencia.js';
import { monogramaHtml } from './radio-monograma.js';
import { laTengoHtml } from './radio-barra.js';
import { radio, reproducir } from './engine.js';
import { state } from './store.js';
import { ajustesAhora } from './config.js';
import { leerCacheRadio } from './radio-vista.js';

// --- funciones puras (se prueban en herramientas/pruebas.js) ----------------

const MESES_LARGOS = {
  es: ['enero', 'febrero', 'marzo', 'abril', 'mayo', 'junio', 'julio',
    'agosto', 'septiembre', 'octubre', 'noviembre', 'diciembre'],
  en: ['January', 'February', 'March', 'April', 'May', 'June', 'July',
    'August', 'September', 'October', 'November', 'December'],
};

// 'AAAA-MM-DD' a una fecha local (no UTC: el día del contrato es el local).
function fechaDeDia(dia) {
  const m = String(dia || '').match(/^(\d{4})-(\d{2})-(\d{2})/);
  if (!m) return new Date(NaN);
  return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
}

function mismoDia(a, b) {
  const x = a instanceof Date ? a : new Date(a);
  const y = b instanceof Date ? b : new Date(b);
  return x.getFullYear() === y.getFullYear()
    && x.getMonth() === y.getMonth() && x.getDate() === y.getDate();
}

/* Fecha larga del idioma («6 de octubre» / «6 October»). */
export function fechaLarga(dia) {
  const d = fechaDeDia(dia);
  const meses = MESES_LARGOS[idiomaActual()] || MESES_LARGOS.es;
  return texto('radio.fechaLarga', { dia: d.getDate(), mes: meses[d.getMonth()] });
}

/* Etiqueta de la cabecera de un día: «Hoy», «Ayer» o la fecha larga. El reloj
 * se inyecta (`ahora`, en ms) para poder probarla sin depender de la máquina. */
export function etiquetaDia(dia, ahora = Date.now()) {
  const d = fechaDeDia(dia);
  const hoy = new Date(ahora);
  if (mismoDia(d, hoy)) return { titulo: texto('radio.hoy'), fecha: fechaLarga(dia) };
  const ayer = new Date(hoy.getFullYear(), hoy.getMonth(), hoy.getDate() - 1);
  if (mismoDia(d, ayer)) return { titulo: texto('radio.ayer'), fecha: fechaLarga(dia) };
  return { titulo: fechaLarga(dia), fecha: fechaLarga(dia) };
}

/* Las emisoras que aparecen en lo cargado, por orden de primera aparición.
 * Cada una con su id (`e`) y su nombre (`n`), que es lo que necesitan los
 * chips (logo + nombre). */
export function emisorasDe(filas) {
  const vistas = new Map();
  for (const f of filas || []) {
    const id = String(f.e);
    if (!vistas.has(id)) vistas.set(id, { e: id, n: f.n || '' });
  }
  return [...vistas.values()];
}

/* Filtra en local: sin elección salen todas; con elección, solo las emisoras
 * elegidas (varias a la vez). La selección es un array de ids o un Set. */
export function filtrarPorEmisoras(filas, seleccion) {
  const set = seleccion instanceof Set ? seleccion : new Set(seleccion || []);
  const todas = (filas || []).slice();
  if (!set.size) return todas;
  return todas.filter((f) => set.has(String(f.e)));
}

// Los campos del deseo, con el nombre que traiga el servidor («n»/«t», como el
// historial) y el alternativo por si algún día cambia.
function nombreDeseo(d) { return (d && (d.n || d.nombre)) || ''; }
function tituloDeseo(d) { return (d && (d.t || d.titulo)) || ''; }

// 'DD/MM · HH:MM' en local, como la fila del diseño.
export function fechaDeseo(h) {
  const d = new Date((Number(h) || 0) * 1000);
  const dd = String(d.getDate()).padStart(2, '0');
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${dd}/${mm} · ${hh}:${mi}`;
}

const APOSTROFO = String.fromCharCode(39);

// Un campo CSV: entre comillas dobles (y las de dentro dobladas) solo si lleva
// coma, comilla o salto; si no, tal cual. Se evita la expresión regular con
// comillas dentro para no confundir al analizador de literales de las pruebas.
// Un texto de la emisora que empiece como una fórmula lleva un apóstrofo delante:
// la hoja de cálculo lo ejecutaría al abrir el fichero.
function campoCsv(valor) {
  const crudo = String(valor ?? '');
  const s = /^[=+\-@\t\r]/.test(crudo) ? APOSTROFO + crudo : crudo;
  const lleva = s.includes(',') || s.includes('"') || s.includes('\n') || s.includes('\r');
  return lleva ? '"' + s.split('"').join('""') + '"' : s;
}

/* Exporta los deseos a CSV con BOM UTF-8: cabecera
 * `fecha,emisora,artista,cancion,titulo` y una fila por deseo. El título se
 * parte en artista y canción por el primer guion; sin separador, artista y
 * canción quedan vacíos y el título entero va en su columna. */
export function csvDeseos(deseos) {
  const filas = [['fecha', 'emisora', 'artista', 'cancion', 'titulo']];
  for (const d of deseos || []) {
    const titulo = tituloDeseo(d);
    const partes = partirTitulo(titulo);
    filas.push([
      fechaDeseo(d.h),
      nombreDeseo(d),
      partes ? partes.artista : '',
      partes ? partes.cancion : '',
      titulo,
    ]);
  }
  return '\ufeff' + filas.map((f) => f.map(campoCsv).join(',')).join('\r\n') + '\r\n';
}

/* Exporta los deseos a texto plano: «Artista - Canción» por línea; si el título
 * no lleva separador, se escribe tal cual. */
export function textoDeseos(deseos) {
  return (deseos || []).map((d) => {
    const titulo = tituloDeseo(d);
    const partes = partirTitulo(titulo);
    return partes ? `${partes.artista} - ${partes.cancion}` : titulo;
  }).join('\n');
}

// --- estado del módulo ------------------------------------------------------

const HIST = {
  dias: [], porDia: new Map(), orden: [], flat: [], sel: new Set(),
  deseos: new Map(), obs: null, cargando: false, token: 0,
};

const DES = { lista: [] };

// El pintor que pasa main.js, guardado para los botones «Reintentar».
let pintarMemoria = null;

// Buscador de la biblioteca perezoso, rehecho si el índice cambia.
let buscador = null;
let buscadorN = -1;
function pistaDe(titulo) {
  if (buscadorN !== state.tracks.length) {
    buscador = crearBuscador(state.tracks);
    buscadorN = state.tracks.length;
  }
  return buscador.buscar(titulo);
}

// --- piezas de HTML ---------------------------------------------------------

function cargandoHtml(clave) {
  return `<div class="cargando"><span class="giro"></span><span>${esc(texto(clave))}</span></div>`;
}

// Lista de emisoras para el logo: la del motor si está, y si no la copia del
// dispositivo (gb-radio-lista), que radio-vista mantiene al día.
let cacheEmisoras = null;
function listaEmisoras() {
  if (radio.lista && radio.lista.length) return radio.lista;
  if (!cacheEmisoras) cacheEmisoras = leerCacheRadio();
  return (cacheEmisoras && cacheEmisoras.emisoras) || [];
}

function emisoraDe(id) {
  return listaEmisoras().find((e) => String(e.id) === String(id)) || null;
}

// Logo de una emisora en un hueco pequeño: imagen si la hay, si no monograma.
function logoMini(id, nombre) {
  const em = emisoraDe(id);
  const url = em ? urlLogo(em) : null;
  if (url) return `<img class="radio-logo" src="${esc(url)}" alt="" loading="lazy" decoding="async">`;
  return monogramaHtml(nombre, 'mini');
}

// Título de una canción partido en artista y canción, o tal cual.
function tituloHtml(titulo) {
  const partes = partirTitulo(titulo);
  if (!partes) return `<span class="radio-hist-t">${esc(titulo)}</span>`;
  return `<span class="radio-hist-a">${esc(partes.artista)}</span> — `
    + `<span class="radio-hist-t">${esc(partes.cancion)}</span>`;
}

// «La tengo» (enlace al disco) y el botón de reproducir la pista, si coincide.
function tengoYReproducir(titulo, sufijo) {
  const p = pistaDe(titulo);
  if (!p) return '';
  const etiqueta = texto('radio.reproducirPista', { titulo });
  const enlace = laTengoHtml({
    album: p.b || '', artista: p.a || '', claveAlbum: p.bk,
    id: `m-tengo-${sufijo}`,
  });
  return `<span class="radio-hist-tengo">${enlace}<button class="icono-btn" data-hist-reproducir="${esc(p.k)}" title="${esc(etiqueta)}" aria-label="${esc(etiqueta)}">${I.play}</button></span>`;
}

// --- historial --------------------------------------------------------------

function chipsHtml(emisoras) {
  if (!emisoras.length) return '';
  const todas = `<button class="radio-chip" data-hist-chip="*" aria-pressed="${HIST.sel.size ? 'false' : 'true'}">${esc(texto('radio.todas'))}</button>`;
  const chips = emisoras.map((x) => `<button class="radio-chip" data-hist-chip="${esc(x.e)}" aria-pressed="${HIST.sel.has(x.e) ? 'true' : 'false'}"><span class="radio-chip-logo" aria-hidden="true">${logoMini(x.e, x.n)}</span>${esc(x.n)}</button>`);
  return `<div class="radio-chips" role="toolbar" aria-label="${esc(texto('radio.filtroEmisora'))}">${todas}${chips.join('')}</div>`;
}

function filaHistHtml(f) {
  const apuntado = HIST.deseos.has(f.t);
  const etiquetaApuntar = apuntado ? texto('radio.desapuntar') : texto('radio.apuntarHistorial');
  const apuntar = `<button class="icono-btn radio-apuntar" data-hist-apuntar="${f._i}" aria-pressed="${apuntado ? 'true' : 'false'}" title="${esc(etiquetaApuntar)}" aria-label="${esc(etiquetaApuntar)}">${apuntado ? I.marcadorLleno : I.marcador}</button>`;
  return `<li class="radio-hist-fila" title="${esc(f.n)}">
    <span class="num radio-hist-hora">${horaDe(f.h)}<span class="tecla-nombre">, ${esc(f.n)}</span></span>
    <span class="radio-hist-logo" aria-hidden="true">${logoMini(f.e, f.n)}</span>
    <span class="radio-hist-txt">${tituloHtml(f.t)}</span>
    ${tengoYReproducir(f.t, `${f.h}-${f.e}`)}
    ${apuntar}
  </li>`;
}

function horaDe(h) {
  const d = new Date((Number(h) || 0) * 1000);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

function diasHtml(filas) {
  const porDia = new Map();
  for (const f of filas) {
    if (!porDia.has(f.dia)) porDia.set(f.dia, []);
    porDia.get(f.dia).push(f);
  }
  const ahora = Date.now();
  let html = '';
  for (const dia of HIST.orden) {
    const suyas = porDia.get(dia);
    if (!suyas || !suyas.length) continue;
    const et = etiquetaDia(dia, ahora);
    const fecha = et.titulo === et.fecha ? '' : `<span class="num">${esc(et.fecha)}</span>`;
    html += `<section class="radio-dia"><h2 class="radio-dia-cab"><span>${esc(et.titulo)}</span>${fecha}</h2><ol class="radio-hist">${suyas.map(filaHistHtml).join('')}</ol></section>`;
  }
  return html;
}

function vacioHist() {
  return `<div class="nada">${I.reloj}<div>${esc(texto('radio.historialVacio'))}</div></div>`;
}

function vacioFiltro() {
  return `<div class="nada">${I.reloj}<div>${esc(texto('radio.historialVacioFiltro'))}</div>`
    + `<button class="btn" data-hist-todas="*">${esc(texto('radio.verTodas'))}</button></div>`;
}

function errorHist(err) {
  return `<div class="nada">${I.radio}<div>${esc(texto('radio.errorHistorial', { error: err.message }))}</div>`
    + `<button class="btn" data-hist-reintentar="1">${esc(texto('radio.reintentar'))}</button></div>`;
}

function masHtml() {
  if (HIST.orden.length >= HIST.dias.length) return '';
  return `<div id="hist-sentinel"><button class="pistas-vermas" data-hist-mas="1">${esc(texto('radio.verMasDias'))}</button></div>`;
}

function metaHistTexto() {
  const a = ajustesAhora();
  const n = (a && a.radioDiasHistorial) || HIST.dias.length || 14;
  return texto('radio.historialMeta', { n: fmtNum(n) });
}

// El cuerpo de la vista (lo que va dentro de `#radio-memoria-cuerpo`) según lo
// cargado hasta ahora. Puro respecto al DOM; lo usan el pintado inicial de
// `verHistorial` y los repintados internos (chips, más días, apuntar).
function cuerpoHistHtml() {
  const flat = [];
  for (const dia of HIST.orden) {
    for (const f of HIST.porDia.get(dia) || []) {
      flat.push({ ...f, dia, _i: flat.length });
    }
  }
  HIST.flat = flat;
  const emisoras = emisorasDe(flat);
  const filtradas = filtrarPorEmisoras(flat, HIST.sel);
  let html = chipsHtml(emisoras);
  if (!flat.length) {
    html += HIST.orden.length >= HIST.dias.length ? vacioHist() : '';
  } else if (!filtradas.length) {
    html += vacioFiltro();
  } else {
    html += diasHtml(filtradas);
  }
  return html + masHtml();
}

// Repintado interno: busca el cuerpo del documento (ya escrito por `pintar`).
function pintarHist() {
  const cuerpo = document.getElementById('radio-memoria-cuerpo');
  if (!cuerpo) return;
  cuerpo.innerHTML = cuerpoHistHtml();
  observarHist(cuerpo);
}

function observarHist(cuerpo) {
  if (HIST.obs) { HIST.obs.disconnect(); HIST.obs = null; }
  if (HIST.orden.length >= HIST.dias.length || typeof IntersectionObserver === 'undefined') return;
  const centinela = cuerpo.querySelector('#hist-sentinel');
  if (!centinela) return;
  HIST.obs = new IntersectionObserver((entradas) => {
    if (entradas.some((e) => e.isIntersecting)) cargarSiguienteDia();
  }, { rootMargin: '400px' });
  HIST.obs.observe(centinela);
}

async function cargarDia(i, token) {
  const dia = HIST.dias[i];
  if (!dia || HIST.porDia.has(dia)) return;
  const filas = await radioApi.historial(dia);
  if (token !== HIST.token) return;
  HIST.porDia.set(dia, Array.isArray(filas) ? filas : []);
  HIST.orden.push(dia);
}

async function cargarSiguienteDia() {
  if (HIST.cargando || HIST.orden.length >= HIST.dias.length) return;
  HIST.cargando = true;
  const token = HIST.token;
  try {
    await cargarDia(HIST.orden.length, token);
  } catch (err) {
    if (token === HIST.token) toast(texto('radio.errorHistorial', { error: err.message }), { error: true });
  }
  HIST.cargando = false;
  if (token !== HIST.token) return;
  pintarHist();
}

/* Entra en `#/radio/historial`: pinta con el pintor de main.js el armazón con
 * el «Cargando» y, cuando llegan los días, el HTML completo con el primero ya
 * dentro. Sin rAF ni espera al DOM. */
export async function verHistorial(pintar) {
  const token = ++HIST.token;
  pintarMemoria = pintar;
  HIST.dias = [];
  HIST.porDia = new Map();
  HIST.orden = [];
  HIST.sel = new Set();
  HIST.deseos = new Map();
  HIST.flat = [];
  pintar(vistaHistorial(cargandoHtml('radio.historialCargando')));

  let dias;
  try { dias = await radioApi.dias(); }
  catch (err) {
    if (token !== HIST.token || !enHistorial()) return;
    pintar(vistaHistorial(errorHist(err)));
    return;
  }
  if (token !== HIST.token || !enHistorial()) return;
  HIST.dias = Array.isArray(dias) ? dias : [];
  if (!HIST.dias.length) {
    pintar(vistaHistorial(vacioHist(), metaHistTexto()));
    return;
  }
  try { await cargarDia(0, token); }
  catch (err) {
    if (token !== HIST.token) return;
    pintar(vistaHistorial(errorHist(err), metaHistTexto()));
    return;
  }
  if (token !== HIST.token || !enHistorial()) return;
  pintar(vistaHistorial(cuerpoHistHtml(), metaHistTexto()));
  cargarDeseosDelHistorial();
}

async function cargarDeseosDelHistorial() {
  const token = HIST.token;
  try {
    const deseos = await radioApi.deseos();
    if (token !== HIST.token) return;
    HIST.deseos = new Map();
    for (const d of deseos || []) HIST.deseos.set(tituloDeseo(d), d);
    pintarHist();
  } catch { /* el historial funciona sin saber qué está apuntado */ }
}

// --- deseos -----------------------------------------------------------------

function filaDeseoHtml(d, i) {
  const titulo = tituloDeseo(d);
  const etiquetaQuitar = texto('radio.deseosQuitar', { titulo });
  return `<li class="radio-deseo" data-deseo-id="${esc(d.id)}">
    <span class="num radio-deseo-fecha">${fechaDeseo(d.h)}</span>
    <span class="radio-deseo-emisora"><span class="radio-hist-logo" aria-hidden="true">${logoMini(d.e, nombreDeseo(d))}</span><span>${esc(nombreDeseo(d))}</span></span>
    <span class="radio-hist-txt">${tituloHtml(titulo)}</span>
    ${tengoYReproducir(titulo, `d-${i}`)}
    <button class="icono-btn radio-deseo-x" data-deseos-quitar="${esc(d.id)}" title="${esc(etiquetaQuitar)}" aria-label="${esc(etiquetaQuitar)}">${I.x}</button>
  </li>`;
}

function tablaDeseos() {
  const cab = `<div class="radio-deseos-cab pista-cab" aria-hidden="true">
    <span>${esc(texto('radio.deseosFecha'))}</span><span>${esc(texto('radio.deseosEmisora'))}</span><span>${esc(texto('radio.deseosCancion'))}</span><span></span><span></span>
  </div>`;
  return cab + `<ol class="radio-deseos">${DES.lista.map(filaDeseoHtml).join('')}</ol>`;
}

function vacioDeseos() {
  return `<div class="nada">${I.marcador}<div>${esc(texto('radio.deseosVacio'))}</div></div>`;
}

function errorDeseos(err) {
  return `<div class="nada">${I.marcador}<div>${esc(texto('radio.errorDeseos', { error: err.message }))}</div>`
    + `<button class="btn" data-deseos-reintentar="1">${esc(texto('radio.reintentar'))}</button></div>`;
}

function metaDeseosTexto() {
  const tengo = DES.lista.filter((d) => pistaDe(tituloDeseo(d))).length;
  return texto('radio.deseosMeta', { n: fmtNum(DES.lista.length), tengo: fmtNum(tengo) });
}

// Repintado interno de los deseos: busca el cuerpo del documento.
function pintarDeseos() {
  const cuerpo = document.getElementById('radio-memoria-cuerpo');
  if (!cuerpo) return;
  cuerpo.innerHTML = DES.lista.length ? tablaDeseos() : vacioDeseos();
  const meta = document.getElementById('radio-memoria-meta');
  if (meta) meta.textContent = metaDeseosTexto();
  const exp = document.querySelector('[data-deseos-exportar]');
  if (exp) exp.disabled = !DES.lista.length;
}

/* Entra en `#/radio/deseos`: pinta el armazón con el pintor de main.js y,
 * cuando llegan los deseos, el HTML completo. Sin rAF ni espera al DOM. */
export async function verDeseos(pintar) {
  pintarMemoria = pintar;
  DES.lista = [];
  pintar(vistaDeseos(cargandoHtml('shell.cargando')));
  let deseos;
  try { deseos = await radioApi.deseos(); }
  catch (err) {
    if (!enDeseos()) return;
    pintar(vistaDeseos(errorDeseos(err)));
    return;
  }
  if (!enDeseos()) return;
  DES.lista = Array.isArray(deseos) ? deseos : [];
  pintar(vistaDeseos(DES.lista.length ? tablaDeseos() : vacioDeseos(), metaDeseosTexto()));
}

async function recargarDeseos() {
  try {
    const deseos = await radioApi.deseos();
    DES.lista = Array.isArray(deseos) ? deseos : [];
    pintarDeseos();
  } catch { /* se queda lo que ya había */ }
}

function descargarDeseos(formato) {
  const esCsv = formato === 'csv';
  const contenido = esCsv ? csvDeseos(DES.lista) : textoDeseos(DES.lista);
  const blob = new Blob([contenido], { type: `${esCsv ? 'text/csv' : 'text/plain'};charset=utf-8` });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = esCsv ? 'lauds-deseos.csv' : 'lauds-deseos.txt';
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

function menuExportar(btn) {
  const r = btn.getBoundingClientRect();
  openMenu([
    { label: texto('radio.deseosCsv'), icon: 'descargar', action: () => descargarDeseos('csv') },
    { label: texto('radio.deseosTexto'), icon: 'descargar', action: () => descargarDeseos('texto') },
  ], r.left, r.bottom + 6);
}

// --- acciones ---------------------------------------------------------------

async function apuntarFila(f) {
  try {
    await radioApi.apuntar({ emisora: f.e, nombre: f.n, titulo: f.t });
    await cargarDeseosDelHistorial();
    toast(texto('radio.avisoApuntada'), {
      actionLabel: texto('radio.avisoVerLista'),
      onAction: () => { location.hash = '#/radio/deseos'; },
    });
  } catch (err) {
    toast(texto('radio.errorDeseos', { error: err.message }), { error: true });
  }
}

async function desapuntarFila(f) {
  const d = HIST.deseos.get(f.t);
  if (!d) return;
  // Solo si de verdad se quitó en el servidor se tacha de la lista local; si
  // falló, la fila sigue apuntada y el toast ya avisó.
  if (!(await quitarDeseo(d, false))) return;
  HIST.deseos.delete(f.t);
  pintarHist();
}

async function quitarDeseo(d, desdeHistorial = true) {
  try {
    await radioApi.quitarDeseo(d.id);
  } catch (err) {
    toast(texto('radio.errorDeseos', { error: err.message }), { error: true });
    return false;
  }
  DES.lista = DES.lista.filter((x) => String(x.id) !== String(d.id));
  const contenedor = document.getElementById('radio-memoria-cuerpo');
  const li = contenedor
    ? contenedor.querySelector(`[data-deseo-id="${CSS.escape(String(d.id))}"]`)
    : null;
  if (li) { li.classList.add('saliendo'); setTimeout(pintarDeseos, 190); }
  else pintarDeseos();
  toast(texto('radio.deseosQuitada'), {
    actionLabel: texto('radio.avisoDeshacer'),
    onAction: async () => {
      try {
        await radioApi.apuntar({ emisora: d.e, nombre: nombreDeseo(d), titulo: tituloDeseo(d) });
        if (!desdeHistorial) HIST.deseos.set(tituloDeseo(d), d);
        await recargarDeseos();
      } catch (err) {
        toast(texto('radio.errorDeseos', { error: err.message }), { error: true });
      }
    },
  });
  return true;
}

// --- montaje ----------------------------------------------------------------

async function alClic(e) {
  const chip = e.target.closest('[data-hist-chip]');
  if (chip) { alternarChip(chip.dataset.histChip); return; }
  const todas = e.target.closest('[data-hist-todas]');
  if (todas) { HIST.sel.clear(); pintarHist(); return; }
  const apuntarBtn = e.target.closest('[data-hist-apuntar]');
  if (apuntarBtn) { alternarApuntado(HIST.flat[+apuntarBtn.dataset.histApuntar]); return; }
  const reproducirBtn = e.target.closest('[data-hist-reproducir]');
  if (reproducirBtn) { reproducirPista(reproducirBtn.dataset.histReproducir); return; }
  const mas = e.target.closest('[data-hist-mas]');
  if (mas) { cargarSiguienteDia(); return; }
  const reintentar = e.target.closest('[data-hist-reintentar]');
  if (reintentar) { if (pintarMemoria) verHistorial(pintarMemoria); return; }
  const exportar = e.target.closest('[data-deseos-exportar]');
  if (exportar) { menuExportar(exportar); return; }
  const quitar = e.target.closest('[data-deseos-quitar]');
  if (quitar) {
    const d = DES.lista.find((x) => String(x.id) === String(quitar.dataset.deseosQuitar));
    if (d) quitarDeseo(d);
    return;
  }
  const reintentarDes = e.target.closest('[data-deseos-reintentar]');
  if (reintentarDes) { if (pintarMemoria) verDeseos(pintarMemoria); return; }
}

/* Los oyentes se enganchan UNA vez al importar el módulo, sobre `#vista-in`,
 * que no se repinta. Cada manejador solo actúa sobre elementos de estas vistas
 * (data-hist-*, data-deseos-*). */
function engancharMemoria() {
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('click', alClic);
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', engancharMemoria, { once: true });
  } else {
    engancharMemoria();
  }
}

function alternarChip(id) {
  if (id === '*') HIST.sel.clear();
  else if (HIST.sel.has(id)) HIST.sel.delete(id);
  else HIST.sel.add(id);
  pintarHist();
}

function alternarApuntado(f) {
  if (!f) return;
  if (HIST.deseos.has(f.t)) desapuntarFila(f);
  else apuntarFila(f);
}

function reproducirPista(clave) {
  const p = state.byKey.get(+clave) || state.tracks.find((t) => String(t.k) === String(clave));
  if (p) reproducir([p], 0);
}

function migas(actual) {
  return `<nav class="migas"><a class="miga" href="#/radio">${esc(texto('radio.titulo'))}</a>`
    + `<span class="miga-sep">${I.chevR}</span><span class="miga actual">${esc(actual)}</span></nav>`;
}

// ¿Seguimos en la subruta? Una respuesta que llegue tarde no pinta.
function enHistorial() { return location.hash === '#/radio/historial'; }
function enDeseos() { return location.hash === '#/radio/deseos'; }

// La vista entera: `cuerpo` es el HTML del `#radio-memoria-cuerpo` (cargando,
// error, vacío o datos) y `meta` el texto del resumen de la cabecera.
export function vistaHistorial(cuerpo, meta = '') {
  return `
  <div class="hero radio-hero"><div class="hero-txt">
    ${migas(texto('radio.historial'))}
    <h1 class="hero-h1">${esc(texto('radio.historial'))}</h1>
    <div class="hero-meta" id="radio-memoria-meta">${esc(meta)}</div>
  </div></div>
  <div id="radio-memoria-cuerpo">${cuerpo}</div>`;
}

export function vistaDeseos(cuerpo, meta = '') {
  return `
  <div class="hero radio-hero"><div class="hero-txt">
    ${migas(texto('radio.deseos'))}
    <h1 class="hero-h1">${esc(texto('radio.deseos'))}</h1>
    <div class="hero-meta" id="radio-memoria-meta">${esc(meta)}</div>
  </div></div>
  <div class="acciones">
    <button class="accion" data-deseos-exportar="1" aria-haspopup="menu" aria-expanded="false" title="${esc(texto('radio.exportar'))}" aria-label="${esc(texto('radio.exportar'))}"${DES.lista.length ? '' : ' disabled'}>${I.descargar}<span>${esc(texto('radio.exportar'))}</span></button>
  </div>
  <div id="radio-memoria-cuerpo">${cuerpo}</div>`;
}
