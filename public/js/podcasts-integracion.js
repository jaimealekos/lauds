/* Integración del módulo Podcasts en el resto de lauds
 * (docs/modulos/podcasts-navegador.md §podcasts-integracion): la fila «Seguir
 * escuchando» del Inicio, la sección «Podcasts» de la búsqueda general `#q`,
 * la sección «Podcasts» de laudstats (la agregación pura) y los avisos P20.
 *
 * Lo que se puede probar sin navegador vive aquí arriba, exportado y sin DOM:
 * la lectura de `desde` en localStorage, el agrupado de avisos, la búsqueda en
 * el catálogo cargado y la agregación del tiempo. Lo que toca el DOM (montar la
 * estantería del Inicio, colgar la sección de la búsqueda, pedir los avisos)
 * va después.
 *
 * Decisión que el contrato dejaba abierta: el catálogo de la búsqueda (los
 * podcasts suscritos y sus episodios ya cargados) se pide UNA vez por sesión,
 * la primera vez que hace falta, y se olvida cuando la lista de suscripciones
 * cambia (`lauds:podcasts`). No se piden feeds en cada tecla.
 */

import { esc, norm, fmtFechaCorta } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { toast } from './ui.js';
import { podcastApi, urlPortada } from './podcasts-api.js';
import { estadoVisible } from './podcasts-puro.js';
import { ajustesAhora } from './config.js';
import { tarjetaPodcastHtml, episodioHtml } from './podcasts-vista.js';
import { contarColumnas } from './maquetacion.js';

/* Clave del «desde» de los avisos en localStorage. Se guarda solo el segundo
 * unix; sin dato se empieza en «ahora» para no soltar de golpe el histórico de
 * un favorito recién marcado. */
const CLAVE_DESDE = 'gb-podcasts-avisos';

/* Los minutos redondos por defecto del refresco, y el tope del servidor. */
const REFRESCO_POR_DEFECTO = 60;

/* El catálogo de la búsqueda: los podcasts suscritos y todos sus episodios.
 * Vive en memoria y se rellena una sola vez por sesión. */
let promesaBase = null;
let promesaCatalogo = null;

/* ------------------------------------------------------------------ puro */

/* El «desde» guardado, en segundos unix. Sin almacén, con basura o con un
 * valor no positivo, 0 (que quien llama traduce a «ahora»). Nunca lanza. */
export function leerDesde(almacen) {
  if (!almacen) return 0;
  let bruto;
  try { bruto = almacen.getItem(CLAVE_DESDE); } catch { return 0; }
  const n = Number(bruto);
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 0;
}

/* Guarda el «desde». Si `setItem` falla (cuota o ventana privada) se traga el
 * error: los avisos seguirán saliendo, solo que repetirán en la próxima
 * apertura. */
export function guardarDesde(almacen, segundos) {
  if (!almacen) return;
  try { almacen.setItem(CLAVE_DESDE, String(Math.max(0, Math.floor(Number(segundos) || 0)))); }
  catch { /* sin persistencia: no se rompe nada */ }
}

/* Agrupa los avisos de `/avisos` por podcast, resolviendo el nombre con la
 * lista de suscripciones (la respuesta solo trae el id). De cada grupo guarda
 * cuántos son y el más reciente, que es lo que se enseña. Pura. */
export function agruparAvisos(avisos, podcasts) {
  const titulos = new Map();
  for (const p of Array.isArray(podcasts) ? podcasts : []) {
    if (p) titulos.set(String(p.id), p);
  }
  const porPodcast = new Map();
  for (const a of Array.isArray(avisos) ? avisos : []) {
    if (!a) continue;
    const id = String(a.podcast == null ? '' : a.podcast);
    const p = titulos.get(id);
    const g = porPodcast.get(id) || {
      podcast: id, nombre: (p && p.titulo) || '', n: 0, episodio: '', titulo: '', fecha: 0, portada: p ? p.portada : '',
    };
    g.n += 1;
    if ((Number(a.fecha) || 0) >= g.fecha) {
      g.fecha = Number(a.fecha) || 0;
      g.episodio = String(a.episodio == null ? '' : a.episodio);
      g.titulo = String(a.titulo == null ? '' : a.titulo);
    }
    porPodcast.set(id, g);
  }
  return [...porPodcast.values()];
}

/* La sección «Podcasts» de la búsqueda: los podcasts suscritos y los episodios
 * ya cargados que casan con la consulta, comparando con la `norm` de la casa.
 * Sin consulta o sin nada que enseñar, `[]…`: no se pinta sección. Pura. */
export function buscarPodcasts(q, catalogo) {
  const limpia = norm(String(q == null ? '' : q)).trim();
  if (!limpia) return { podcasts: [], episodios: [] };
  const tokens = limpia.split(/\s+/).filter(Boolean);
  const casa = (valor) => {
    const n = norm(String(valor == null ? '' : valor));
    return tokens.every((t) => n.includes(t));
  };
  const c = catalogo || {};
  const podcasts = (Array.isArray(c.podcasts) ? c.podcasts : [])
    .filter((p) => p && (casa(p.titulo) || casa(p.autor))).slice(0, 12);
  const episodios = (Array.isArray(c.episodios) ? c.episodios : [])
    .filter((e) => e && (casa(e.titulo) || casa(e.podcastTitulo))).slice(0, 20);
  return { podcasts, episodios };
}

/* Agrega las filas de `GET /tiempo` para la sección «Podcasts» de laudstats:
 * por podcast (de mayor a menor), por mes (ascendente) y la media diaria en
 * minutos sobre los DÍAS CON DATOS del periodo. Pura. */
export function agregarPodcasts(filas) {
  const porPodcast = new Map();
  const porMes = new Map();
  const dias = new Set();
  let total = 0;
  for (const f of Array.isArray(filas) ? filas : []) {
    if (!f || typeof f !== 'object') continue;
    const seg = Number(f.segundos);
    if (!Number.isFinite(seg) || seg <= 0) continue;
    total += seg;
    const id = String(f.podcast == null ? '' : f.podcast);
    const titulo = String(f.titulo == null ? '' : f.titulo);
    const p = porPodcast.get(id);
    if (p) { p.segundos += seg; if (titulo) p.titulo = titulo; }
    else porPodcast.set(id, { podcast: id, titulo, segundos: seg });
    const dia = String(f.dia == null ? '' : f.dia);
    if (/^\d{4}-\d{2}-\d{2}$/.test(dia)) {
      dias.add(dia);
      const mes = dia.slice(0, 7);
      porMes.set(mes, (porMes.get(mes) || 0) + seg);
    }
  }
  const lista = [...porPodcast.values()].sort((a, b) => b.segundos - a.segundos);
  const meses = [...porMes.entries()].sort((a, b) => (a[0] < b[0] ? -1 : a[0] > b[0] ? 1 : 0))
    .map(([mes, segundos]) => ({ mes, segundos }));
  return {
    total,
    porPodcast: lista,
    porMes: meses,
    podcasts: lista.length,
    mediaDiariaMin: dias.size ? (total / 60) / dias.size : 0,
  };
}

/* Los minutos que quedan de un episodio, redondeados. Pura. */
export function minutosRestantes(ep) {
  const dur = Number(ep && ep.duracion) || 0;
  const pos = Number(ep && ep.estado && ep.estado.pos) || 0;
  return Math.max(0, Math.round((dur - pos) / 60));
}

// La carátula de una tarjeta: la imagen propia si es http(s), si no la portada
// del podcast; sin ninguna, el hueco con el icono del módulo.
function arteTarjeta(ep) {
  const propia = String((ep && ep.imagen) || '');
  if (/^https?:\/\//i.test(propia)) return `<img src="${esc(propia)}" alt="" loading="lazy" decoding="async">`;
  const pid = String((ep && ep.podcast) || '');
  return pid
    ? `<img src="${esc(urlPortada(pid))}" alt="" loading="lazy" decoding="async">`
    : `<span class="vacia">${I.podcast}</span>`;
}

// El nombre del podcast de un episodio, buscándolo en la lista de suscripciones.
function nombrePodcast(ep, podcasts) {
  const id = String((ep && ep.podcast) || '');
  const p = (podcasts || []).find((x) => String(x && x.id) === id);
  return (p && p.titulo) || '';
}

/* Una tarjeta de «Seguir escuchando» (podcasts-grafico §I). Pura. */
export function tarjetaSeguirHtml(ep, { podcasts = [] } = {}) {
  const e = ep || {};
  const eid = String(e.id == null ? '' : e.id);
  const est = estadoVisible(e);
  const empezado = est.estado === 'empezado';
  const progreso = empezado
    ? `<span class="pod-progreso" role="progressbar" aria-valuenow="${est.pct}" aria-valuetext="${esc(texto('podcasts.quedanMin', { n: minutosRestantes(e) }))}" style="--p:${est.pct}%"></span>`
    : '';
  const sub = empezado
    ? texto('podcasts.quedanMin', { n: minutosRestantes(e) })
    : `${texto('podcasts.nuevo')} · ${fmtFechaCorta(Number(e.fecha) || 0)}`;
  return `<a class="tarjeta pod-tarjeta-seguir" href="#/podcasts/episodio/${esc(eid)}" data-pod-seguir="${esc(eid)}">
    <div class="tarjeta-arte">${arteTarjeta(e)}${progreso}
      <button class="tarjeta-play" type="button" data-pod-play="${esc(eid)}" title="${esc(texto('podcasts.reproducir'))}">${I.play}</button>
    </div>
    <div class="tarjeta-t">${esc(e.titulo || '')}</div>
    <div class="tarjeta-a">${esc(nombrePodcast(e, podcasts))}</div>
    <div class="tarjeta-s">${esc(sub)}</div>
  </a>`;
}

/* La sección «Seguir escuchando» entera: primero los empezados, luego los
 * nuevos, tantas tarjetas como columnas. Sin nada, cadena vacía. Pura. */
export function seccionSeguirHtml(datos, columnas = 6, podcasts = []) {
  const d = datos || {};
  const empezados = Array.isArray(d.empezados) ? d.empezados : [];
  const novedades = Array.isArray(d.novedades) ? d.novedades : [];
  const lista = [...empezados, ...novedades];
  const n = Math.max(1, Number(columnas) || 6);
  const elegidas = lista.slice(0, n);
  if (!elegidas.length) return '';
  const tarjetas = elegidas.map((e) => tarjetaSeguirHtml(e, { podcasts })).join('');
  return seccionHtml(texto('podcasts.seguirEscuchando'), '#/podcasts/seguir',
    `<div class="rejilla pod-rejilla" role="list">${tarjetas}</div>`);
}

/* La sección «Podcasts» de la búsqueda general. Sin coincidencias, cadena
 * vacía. Pura salvo por el escapado de texto. */
export function seccionBusquedaHtml(q, catalogo) {
  const r = buscarPodcasts(q, catalogo);
  if (!r.podcasts.length && !r.episodios.length) return '';
  const tarjetas = r.podcasts.map((p) => tarjetaPodcastHtml(p)).join('');
  const filas = r.episodios.map((e) => episodioHtml(e, { conArte: true, mostrarPodcast: true })).join('');
  return `<section class="seccion" id="pod-busqueda">
    <div class="seccion-cab"><h2 class="seccion-h2">${esc(texto('podcasts.titulo'))}</h2><a class="ver-todo" href="#/podcasts">${texto('vista.verTodo')}</a></div>
    ${tarjetas ? `<div class="rejilla pod-rejilla" role="list">${tarjetas}</div>` : ''}
    ${filas ? `<div class="pistas pod-eps con-arte" role="list">${filas}</div>` : ''}
  </section>`;
}

// La cabecera de sección de la casa, para las dos secciones nuevas.
function seccionHtml(titulo, verTodo, cuerpo) {
  return `<section class="seccion">
    <div class="seccion-cab">
      <h2 class="seccion-h2" title="${esc(texto('inicio.arrastrar'))}">${esc(titulo)}</h2>
      <a class="ver-todo" href="${verTodo}">${texto('vista.verTodo')}</a>
    </div>
    ${cuerpo}
  </section>`;
}

/* --------------------------------------------------------------- catálogo */

// La lista de suscripciones, cacheada por sesión.
export function baseListo() {
  if (!promesaBase) promesaBase = podcastApi.lista().then((l) => (
    { podcasts: Array.isArray(l && l.podcasts) ? l.podcasts : [] }
  )).catch((err) => {
    // Un fallo no se cachea: la siguiente vez se vuelve a pedir.
    promesaBase = null;
    throw err;
  });
  return promesaBase;
}

// El catálogo con los episodios de cada podcast, aplanados y con el título del
// podcast. Una petición por suscripción, solo la primera vez.
export function catalogoListo() {
  if (!promesaCatalogo) {
    promesaCatalogo = cargarCatalogo().catch((err) => {
      promesaCatalogo = null;
      throw err;
    });
  }
  return promesaCatalogo;
}

async function cargarCatalogo() {
  const base = await baseListo();
  const episodios = [];
  await Promise.all(base.podcasts.map(async (p) => {
    try {
      const eps = await podcastApi.episodios(p.id);
      for (const e of Array.isArray(eps) ? eps : []) {
        episodios.push({ ...e, podcastTitulo: p.titulo, podcastId: p.id });
      }
    } catch (error) {
      // Un feed caído no tumba la búsqueda entera.
      console.warn('podcasts-integracion: could not read the episodes of', p.id, error);
    }
  }));
  return { podcasts: base.podcasts, episodios };
}

/* Tira lo cacheado para que la próxima búsqueda o aviso lo vuelva a pedir: se
 * llama cuando cambia la lista de suscripciones. */
export function olvidarCatalogo() {
  promesaBase = null;
  promesaCatalogo = null;
}

/* --------------------------------------------------------------- Inicio */

let generacionSeguir = 0;

/* Pinta «Seguir escuchando» en su hueco del Inicio (#pod-seguir-escuchando).
 * Solo con el módulo encendido y `podcastsEnInicio`; si `/seguir` no trae nada
 * o falla, el hueco se queda vacío (el Inicio no enseña errores de un módulo). */
export async function montarSeguirEscuchando() {
  const caja = document.getElementById('pod-seguir-escuchando');
  if (!caja) return;
  const a = ajustesAhora();
  if (!a || !a.podcastsActivo || !a.podcastsEnInicio) { caja.innerHTML = ''; return; }
  const token = ++generacionSeguir;
  let datos, base;
  try {
    [datos, base] = await Promise.all([podcastApi.seguir(), baseListo().catch(() => ({ podcasts: [] }))]);
  } catch {
    if (token === generacionSeguir) caja.innerHTML = '';
    return;
  }
  if (token !== generacionSeguir || !document.body.contains(caja)) return;
  const recientes = document.getElementById('recientes');
  let columnas = 0;
  if (recientes) columnas = contarColumnas(getComputedStyle(recientes).gridTemplateColumns);
  caja.innerHTML = seccionSeguirHtml(datos, columnas || 6, base.podcasts);
}

/* ------------------------------------------------------------- búsqueda */

let generacionBusqueda = 0;

/* Cuelga la sección «Podcasts» de la búsqueda general al final de #vista-in.
 * Se llama desde main.js con el mismo `q` del hash, después de escribir la
 * vista. Espera al catálogo; si la vista cambió de consulta entre tanto, no
 * pinta nada. */
export async function montarBusquedaPodcasts(q) {
  const cont = document.getElementById('vista-in');
  if (!cont) return;
  const token = ++generacionBusqueda;
  const previa = document.getElementById('pod-busqueda');
  if (previa) previa.remove();
  if (!String(q == null ? '' : q).trim()) return;
  const ajustes = ajustesAhora();
  if (!(ajustes && ajustes.podcastsActivo)) return;
  let catalogo;
  try {
    catalogo = await catalogoListo();
  } catch (error) {
    console.warn('podcasts-integracion: could not load the catalog for the search', error);
    return;
  }
  if (token !== generacionBusqueda || !document.body.contains(cont)) return;
  const html = seccionBusquedaHtml(q, catalogo);
  if (html) cont.insertAdjacentHTML('beforeend', html);
}

/* --------------------------------------------------------------- avisos */

let almacen = null;
try { almacen = typeof localStorage !== 'undefined' ? localStorage : null; } catch { almacen = null; }

let temporizador = null;
// Minutos de refresco con los que corre el sondeo (null: parado).
let minutosEnMarcha = null;
// Marca en localStorage: el permiso de avisos ya se pidió una vez (P20).
const CLAVE_PERMISO_PEDIDO = 'lauds.podcasts.permisoPedido';
// Tope del refresco de avisos: un día.
const MAX_MINUTOS_REFRESCO = 1440;
const MS_MINUTO = 60000;

/* El permiso de notificaciones del sistema, pedido SOLO al marcar el primer
 * favorito (podcasts-ficha emite el `change`). Si el navegador no las trae o
 * ya se decidió, no hace nada. */
export function pedirPermisoAvisos() {
  if (typeof Notification === 'undefined') return;
  if (Notification.permission !== 'default') return;
  try {
    if (almacen && almacen.getItem(CLAVE_PERMISO_PEDIDO)) return;
    if (almacen) almacen.setItem(CLAVE_PERMISO_PEDIDO, '1');
  } catch (error) {
    console.warn('podcasts-integracion: could not read or save the permission mark', error);
  }
  Promise.resolve(Notification.requestPermission())
    .catch((error) => console.warn('podcasts-integracion: the notification permission failed', error));
}

// ¿Hay permiso concedido para la notificación del sistema?
export function permisoConcedido() {
  return typeof Notification !== 'undefined' && Notification.permission === 'granted';
}

/* Arranca el sondeo de avisos: uno inmediato y luego cada
 * `podcastsMinutosRefresco` minutos. Idempotente: para y vuelve a empezar. */
export function ajustarAvisos(ajustes) {
  if (!ajustes || !ajustes.podcastsActivo) { pararAvisos(); return; }
  const minutos = Math.min(MAX_MINUTOS_REFRESCO, Math.max(1, Number(ajustes.podcastsMinutosRefresco) || REFRESCO_POR_DEFECTO));
  // Cualquier otro ajuste que cambie no reinicia el sondeo.
  if (temporizador && minutos === minutosEnMarcha) return;
  pararAvisos();
  minutosEnMarcha = minutos;
  void comprobarAvisos();
  temporizador = setInterval(() => { void comprobarAvisos(); }, minutos * MS_MINUTO);
}

export function pararAvisos() {
  if (temporizador) { clearInterval(temporizador); temporizador = null; }
  minutosEnMarcha = null;
}

async function comprobarAvisos() {
  const ahora = Math.floor(Date.now() / 1000);
  const desde = leerDesde(almacen) || ahora;
  let avisos;
  try {
    avisos = await podcastApi.avisos(desde);
  } catch (error) {
    console.warn('podcasts-integracion: could not read the new-episode alerts', error);
    return;
  }
  if (!Array.isArray(avisos) || !avisos.length) { guardarDesde(almacen, ahora); return; }
  let base = { podcasts: [] };
  try { base = await baseListo(); } catch { /* sin títulos, el id */ }
  mostrarAvisos(agruparAvisos(avisos, base.podcasts));
  const ultimo = avisos.reduce((m, a) => Math.max(m, Number(a && a.fecha) || 0), desde);
  guardarDesde(almacen, Math.max(desde, ultimo));
}

/* Un toast por podcast y, con permiso, la notificación del sistema. */
function mostrarAvisos(grupos) {
  for (const g of grupos) {
    const uno = g.n === 1;
    const mensaje = uno
      ? texto('podcasts.avisoNuevo', { podcast: g.nombre, titulo: g.titulo })
      : texto('podcasts.avisoVarios', { n: g.n, podcast: g.nombre });
    toast(mensaje, {
      ms: 6000,
      actionLabel: uno ? texto('podcasts.escuchar') : texto('podcasts.verAvisos'),
      onAction: () => {
        location.hash = uno
          ? `#/podcasts/episodio/${encodeURIComponent(g.episodio)}`
          : '#/podcasts/novedades';
      },
    });
    if (permisoConcedido()) {
      try {
        const opciones = { body: uno ? g.titulo : texto('podcasts.avisoVarios', { n: g.n, podcast: g.nombre }) };
        if (g.portada) opciones.icon = urlPortada(g.podcast);
        new Notification(g.nombre, opciones);
      } catch { /* notificación bloqueada por el sistema */ }
    }
  }
}

/* --------------------------------------------------------------- enganche */

let enganchado = false;

/* Oyentes que viven en #vista-in (que no se repinta): el `change` del
 * interruptor de favoritos pide el permiso de notificaciones la primera vez, y
 * `lauds:podcasts` invalida el catálogo. Idempotente. */
export function engancharIntegracion() {
  if (enganchado) return;
  enganchado = true;
  document.addEventListener('lauds:podcasts', olvidarCatalogo);
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('change', (e) => {
    const c = e.target && e.target.closest && e.target.closest('[data-podf-ajuste="favorito"]');
    if (c && c.checked) pedirPermisoAvisos();
  });
}
