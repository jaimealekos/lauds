/* La vista del módulo Podcasts (docs/modulos/podcasts-navegador.md §podcasts-vista
 * y podcasts-grafico.md §A–D): las rutas por hash `#/podcasts` (pestañas
 * Suscripciones / Novedades / Seguir escuchando / Descargados), la fila
 * «Podcasts» del menú con su contador de Novedades y las piezas compartidas de
 * las filas de episodio. La
 * ficha `#/podcasts/<id>` y la página del episodio `#/podcasts/episodio/<eid>`
 * viven en podcasts-ficha.js y podcasts-episodio.js, y el diálogo «Añadir» en
 * podcasts-anadir.js: se cargan aquí con `import()` para no encadenar ciclos.
 *
 * Pinta todo el HTML de una vez con el `pintar` de main.js (como `verRadio`) y
 * deja los oyentes delegados en `#vista-in`, que no se repinta. La lógica pura
 * (ruta, fila del menú, estado de descarga) sale de podcasts-puro.js.
 */

import { esc, fmtDur, fmtSize, fmtDesde, PASO_ARIA } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { I } from './icons.js';
import { toast, openMenu, confirmModal } from './ui.js';
import * as deshacer from './deshacer.js';
import { podcastApi, urlPortada } from './podcasts-api.js';
import {
  rutaPodcasts, filaNavPodcasts, estadoDescarga, estadoBotonDescarga, textosBotonDescarga,
  recorteDescarga, estadoVisible, ordenarDescargas, enlaceMomento, fechaEp,
} from './podcasts-puro.js';
import { podcast, ponerEpisodio } from './engine.js';
import { on } from './store.js';
import { clicEnSeleccion, SIN_SELECCION } from './seleccion.js';

export { rutaPodcasts, filaNavPodcasts, estadoDescarga, ordenarDescargas } from './podcasts-puro.js';

// --- estado del módulo -----------------------------------------------------

let podcasts = [];          // la lista tal cual la manda el servidor
let cargada = false;        // ¿vino del servidor en esta sesión?
let nuevos = 0;             // contador de Novedades para el menú
let descargadosN = -1;      // descargados conocidos (-1 = todavía no)
let ordenDescargas = 'descarga';
let generacion = 0;         // una respuesta vieja no pinta sobre una nueva
let ultimoPintar = null;    // el `pintar` de la última entrada, para «Reintentar»

// Selección múltiple de la lista que esté delante (una sola, como la casa).
let sel = SIN_SELECCION;
let barra = null;
let accionesBarra = null;

// --- formato ---------------------------------------------------------------

const elQueSuena = () => (podcast.activa && podcast.episodio ? String(podcast.episodio.id) : '');

function restante(ep) {
  const dur = Number(ep.duracion) || 0;
  const pos = Number(ep.estado && ep.estado.pos) || 0;
  return '−' + fmtDur(Math.max(0, dur - pos) * 1000);
}

function progresoHtml(pct, ep) {
  const dur = Number(ep.duracion) || 0;
  const pos = Number(ep.estado && ep.estado.pos) || 0;
  const queda = fmtDur(Math.max(0, dur - pos) * 1000);
  return `<span class="pod-progreso" role="progressbar" aria-valuenow="${Math.round(pct)}" aria-valuetext="${esc(texto('podcasts.quedanAria', { t: queda }))}" style="--p:${Math.round(pct)}%"></span>`;
}

/* La imagen propia del episodio va directa y sin `Referer`: hay servidores que
 * cortan los enlaces desde otra web (tarea 99). Si aun así falla, `alErrorArte`
 * cae a la portada del podcast (`data-respaldo`) antes que al icono vacío. */
export function arteEpisodio(ep) {
  const propia = String((ep && ep.imagen) || '');
  const pid = String((ep && ep.podcast) || '');
  if (/^https?:\/\//i.test(propia)) {
    const respaldo = pid ? ` data-respaldo="${esc(urlPortada(pid))}"` : '';
    return `<img class="pista-mini" src="${esc(propia)}"${respaldo} alt="" loading="lazy" decoding="async" referrerpolicy="no-referrer">`;
  }
  return pid
    ? `<img class="pista-mini" src="${esc(urlPortada(pid))}" alt="" loading="lazy" decoding="async">`
    : `<span class="vacia">${I.podcast}</span>`;
}

/* §3 y §5: los estados en vuelo siguen enfocables (nunca `disabled`), pero se
 * anuncian sin acción; `aria-busy` solo mientras hay una petición en vuelo
 * (pidiendo, borrando). Devuelve null para el atributo que no corresponda. Pura. */
function ariaEstadoDescarga(estado) {
  const sinAccion = estado === 'pidiendo' || estado === 'cola'
    || estado === 'bajando' || estado === 'borrando';
  const ocupado = estado === 'pidiendo' || estado === 'borrando';
  return { 'aria-disabled': sinAccion ? 'true' : null, 'aria-busy': ocupado ? 'true' : null };
}

/* HTML del botón de la columna 5 (contrato podcasts-boton-descarga §1): la
 * flecha base, la copia verde que se recorta con `--recorte` y la X del
 * borrado. Los atributos aria salen de `ariaEstadoDescarga` para que una fila
 * pintada ya en cola o bajando nazca con `aria-disabled`. Se pinta una vez;
 * luego se actualiza en el sitio. Pura. */
function botonDescHtml(eid, b, titulo) {
  const pct = Math.round(Number.isFinite(b.pct) ? b.pct : 0);
  const keys = textosBotonDescarga(b.estado);
  const datos = { titulo: titulo || '', pct, error: b.error || texto('podcasts.falloDescarga') };
  const base = b.estado === 'fallo' ? I.aviso : I.descarga;
  const aria = Object.entries(ariaEstadoDescarga(b.estado))
    .filter(([, v]) => v !== null).map(([n, v]) => ` ${n}="${v}"`).join('');
  return `<button class="pod-desc" type="button" data-pod-desc="${esc(eid)}" data-estado="${b.estado}" style="--recorte:${recorteDescarga(pct)}"${aria} aria-label="${esc(texto(keys.aria, datos))}" title="${esc(texto(keys.title, datos))}"><span class="pod-desc-base">${base}</span><span class="pod-desc-lleno" aria-hidden="true">${I.descarga}</span><span class="pod-desc-x" aria-hidden="true">${I.x}</span></button>`;
}

/* HTML de una fila de episodio, compartido por la ficha, Novedades, Descargados
 * y la cola. `conArte` pinta la carátula a la izquierda (listas); `desc` cambia
 * el tamaño por los bytes de la descarga y el progreso por el del episodio
 * (Descargados). La quinta columna es el botón de descarga. Pura respecto al DOM. */
export function episodioHtml(ep, { conArte = false, desc = false, mostrarPodcast = false } = {}) {
  const e = ep || {};
  const eid = String(e.id == null ? '' : e.id);
  const est = estadoVisible(e);
  const d = estadoDescarga(e);
  const clases = ['pista', 'pod-ep'];
  if (conArte) clases.push('con-arte');
  if (desc) clases.push('descargados');
  if (est.estado === 'nuevo') clases.push('nuevo');
  if (est.estado === 'escuchado') clases.push('escuchado');
  if (elQueSuena() === eid) clases.push('suena');

  const barras = `<span class="barras" aria-hidden="true"><i></i><i></i><i></i></span>`;
  const go = `<button class="go" type="button" data-pod-play="${esc(eid)}" tabindex="-1" aria-label="${esc(texto('podcasts.reproducir'))}">${I.play}</button>`;
  let primera;
  if (conArte) {
    primera = `<span class="pista-arte" data-pod-play="${esc(eid)}">${arteEpisodio(e)}${go}</span>`;
  } else {
    const marca = est.estado === 'escuchado' ? `<span class="pista-n-ico">${I.check}</span>` : '';
    primera = `<span class="pista-n">${marca}${go}${barras}</span>`;
  }

  // Como la pista de un álbum: el título no es enlace (clic marca, doble clic
  // suena); la página del episodio se abre desde el menú «Ver detalles».
  const titulo = `<span class="pod-ep-t">${esc(e.titulo || '')}</span>`;
  const linea2 = [];
  if (!conArte && (e.temporada || e.numero)) {
    linea2.push(`<span class="num">${esc(texto('podcasts.temporadaEpisodio', { t: e.temporada || 0, n: e.numero || 0 }))}</span>`);
  }
  if (mostrarPodcast) {
    linea2.push(`<a class="pod-ep-pod" href="#/podcasts/${esc(e.podcast || '')}">${esc(e.podcastTitulo || '')}</a>`);
  }
  if (est.estado === 'empezado' && !desc) {
    linea2.push(progresoHtml(est.pct, e));
    linea2.push(`<span class="num pod-restante">${esc(restante(e))}</span>`);
  }
  const segunda = `<span class="pista-txt"><span class="pista-tl">${titulo}</span><span class="pod-ep-s">${linea2.join('')}</span></span>`;

  const tercera = `<span class="num pod-ep-fecha">${esc(fechaEp(e.fecha))}</span>`;
  const cuarta = desc
    ? `<span class="num pod-ep-dur">${esc(fmtSize(e.descarga && e.descarga.bytes))}</span>`
    : `<span class="num pod-ep-dur">${esc(fmtDur((Number(e.duracion) || 0) * 1000))}</span>`;
  const quinta = (!e.audio && d.estado === 'nada')
    ? `<span class="pod-desc"></span>`
    : botonDescHtml(eid, estadoBotonDescarga(e), e.titulo || '');
  const sexta = `<button class="icono-btn pod-ep-mas" type="button" data-pod-menu="${esc(eid)}" aria-haspopup="menu" aria-expanded="false" aria-label="${esc(texto('podcasts.masOpciones', { titulo: e.titulo || '' }))}">${I.puntos}</button>`;

  return `<div class="${clases.join(' ')}" data-eid="${esc(eid)}" data-podcast="${esc(e.podcast || '')}">${primera}${segunda}${tercera}${cuarta}${quinta}${sexta}</div>`;
}

// --- cabecera de lista -----------------------------------------------------

function tabHtml(tab) {
  const tabs = [
    ['suscripciones', '#/podcasts', 'podcasts.pest.suscripciones'],
    ['novedades', '#/podcasts/novedades', 'podcasts.pest.novedades'],
    ['seguir', '#/podcasts/seguir', 'podcasts.seguirEscuchando'],
    ['descargados', '#/podcasts/descargados', 'podcasts.pest.descargados'],
  ];
  return tabs.map(([clave, href, rotulo], i) => {
    const activa = clave === tab;
    const cuenta = clave === 'novedades' && nuevos > 0
      ? `<span class="pod-cuenta" aria-hidden="true">${esc(nuevos > 99 ? '99+' : String(nuevos))}</span>`
      : '';
    const punto = i ? `<span class="tab-punto" aria-hidden="true">·</span>` : '';
    return `${punto}<a class="pestana-top${activa ? '' : ' apagada'}" role="tab" aria-selected="${activa}" href="${href}" data-pod-tab="${clave}">${esc(texto(rotulo))}${cuenta}</a>`;
  }).join('');
}

function resumenHtml() {
  const partes = [plural('podcasts.suscripcion', podcasts.length)];
  if (nuevos > 0) partes.push(plural('podcasts.nuevos', nuevos));
  if (descargadosN >= 0) partes.push(plural('podcasts.cuentaDescargados', descargadosN));
  return partes.join(' · ');
}

/* La tarjeta de un podcast de la rejilla de Suscripciones. Exportada para que
 * la búsqueda general (#q) la reutilice en vez de duplicar el marcado. Pura. */
export function tarjetaPodcastHtml(p) {
  const id = String(p.id == null ? '' : p.id);
  const cuenta = Number(p.nuevos) || 0;
  const corazon = p.ajustes && p.ajustes.favorito ? `<span class="pod-fav" aria-hidden="true">${I.corazonLleno}</span>` : '';
  const arte = p.portada
    ? `<img src="${esc(urlPortada(id))}" alt="" loading="lazy" decoding="async">`
    : `<span class="vacia">${I.podcast}</span>`;
  const cuentaHtml = cuenta > 0 ? `<span class="pod-cuenta" aria-hidden="true">${esc(cuenta > 99 ? '99+' : String(cuenta))}</span>` : '';
  const ultimo = p.ultimo ? texto('podcasts.ultimo', { fecha: fmtDesde(p.ultimo) }) : '';
  const aria = [p.titulo || '', p.autor || '', cuenta > 0 ? texto('podcasts.cuentaAria', { n: cuenta }) : ''].filter(Boolean).join(', ');
  return `<button class="tarjeta pod-tarjeta" type="button" data-pod-id="${esc(id)}" aria-label="${esc(aria)}">
    <div class="tarjeta-arte">${arte}${cuentaHtml}</div>
    <div class="tarjeta-t pod-tarjeta-t">${esc(p.titulo || '')}${corazon}</div>
    <div class="tarjeta-a">${esc(p.autor || '')}</div>
    <div class="tarjeta-s">${esc(ultimo)}</div>
  </button>`;
}

function cuerpoSuscripciones() {
  if (!podcasts.length) {
    return `<div class="nada">${I.podcast}<div>${esc(texto('podcasts.sinSuscripciones'))}</div><button class="btn primary" data-pod="anadir">${esc(texto('podcasts.anadirPodcast'))}</button></div>`;
  }
  return `<div class="rejilla pod-rejilla" role="list">${podcasts.map((p) => tarjetaPodcastHtml(p)).join('')}</div>`;
}

/* Las rutas de Novedades y Descargados no traen el título del podcast (solo su
 * id): se rellena con la lista de suscripciones para que la fila lo enseñe. */
function conTituloPodcast(lista) {
  const porId = new Map(podcasts.map((p) => [String(p.id), p.titulo || '']));
  return lista.map((e) => (e.podcastTitulo ? e : { ...e, podcastTitulo: porId.get(String(e.podcast)) || '' }));
}

function cuerpoEpisodios(lista, { desc = false, vacio = '' } = {}) {
  lista = conTituloPodcast(Array.isArray(lista) ? lista : []);
  if (!lista.length) {
    const clave = vacio || (desc ? 'podcasts.descargadosVacios' : 'podcasts.novedadesVacias');
    return `<div class="nada">${desc ? I.descarga : I.check}<div>${esc(texto(clave))}</div></div>`;
  }
  if (desc) {
    const filas = lista.map((e) => episodioHtml(e, { conArte: true, desc: true, mostrarPodcast: true })).join('');
    return `<div class="pistas pod-eps con-arte descargados" role="list">${filas}</div>`;
  }
  const filas = lista.map((e) => episodioHtml(e, { conArte: true, mostrarPodcast: true })).join('');
  return `<div class="pistas pod-eps con-arte" role="list">${filas}</div>`;
}

function ordenHtml() {
  const opciones = [
    ['descarga', texto('podcasts.orden.descarga')],
    ['fecha', texto('podcasts.orden.fecha')],
    ['podcast', texto('podcasts.orden.podcast')],
    ['duracion', texto('podcasts.orden.duracion')],
    ['escuchado', texto('podcasts.orden.escuchado')],
  ];
  return opciones.map(([v, t]) => `<option value="${v}"${v === ordenDescargas ? ' selected' : ''}>${esc(t)}</option>`).join('');
}

function cuerpo(tab, datos) {
  if (datos === null) return `<div class="cargando"><span class="giro"></span><span>${esc(texto('podcasts.cargandoVista'))}</span></div>`;
  if (datos && datos.error) {
    return `<div class="nada">${I.aviso}<div>${esc(texto('podcasts.errorCarga', { error: datos.error.message }))}</div><button class="btn" data-pod="reintentar">${esc(texto('podcasts.reintentar'))}</button></div>`;
  }
  if (tab === 'descargados') {
    const total = datos.eps.length;
    const bytes = datos.eps.reduce((n, e) => n + (Number(e.descarga && e.descarga.bytes) || 0), 0);
    const resumen = total ? [plural('podcasts.numEpisodios', total), fmtSize(bytes)].join(' · ') : '';
    return `<div class="pod-pestanas"><div class="pod-orden"><label class="rotulo" for="pod-orden">${esc(texto('podcasts.ordenar'))}</label><select class="campo-select" id="pod-orden">${ordenHtml()}</select><span class="num pod-resumen">${esc(resumen)}</span></div></div>${cuerpoEpisodios(datos.eps, { desc: true })}`;
  }
  if (tab === 'novedades') return cuerpoEpisodios(datos.eps);
  if (tab === 'seguir') return cuerpoEpisodios(datos.eps, { vacio: 'podcasts.seguirVacio' });
  return cuerpoSuscripciones();
}

function vistaPodcasts(tab, datos) {
  const meta = cargada ? resumenHtml() : '';
  return `
  <div class="hero pod-hero">
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(texto('podcasts.rotulo'))}</span></div>
      <h1 class="hero-h1">${esc(texto('podcasts.titulo'))}</h1>
      <div class="hero-meta" id="pod-meta">${esc(meta)}</div>
    </div>
  </div>
  <div class="acciones pod-acciones">
    <button class="accion" data-pod="anadir" aria-label="${esc(texto('podcasts.anadir'))}">${I.mas}<span>${esc(texto('podcasts.anadir'))}</span></button>
    <button class="accion" data-pod="refrescar" aria-label="${esc(texto('podcasts.refrescarTodo'))}">${I.refrescar}<span>${esc(texto('podcasts.refrescarTodo'))}</span></button>
  </div>
  <div class="pod-pestanas" role="tablist" aria-label="${esc(texto('podcasts.titulo'))}">${tabHtml(tab)}</div>
  <div id="pod-cuerpo">${cuerpo(tab, datos)}</div>`;
}

// --- carga y aplicación de la lista ----------------------------------------

function aplicarLista(datos) {
  podcasts = Array.isArray(datos && datos.podcasts) ? datos.podcasts : (Array.isArray(datos) ? datos : []);
  nuevos = podcasts.reduce((n, p) => n + (Number(p && p.nuevos) || 0), 0);
  cargada = true;
  avisarNav();
}

/* El contador del menú vive en main.js: este aviso le dice que vuelva a pintar
 * la fila al saberse (o cambiarse) los nuevos. */
function avisarNav() {
  if (typeof document !== 'undefined' && document.dispatchEvent) {
    document.dispatchEvent(new CustomEvent('lauds:podcasts'));
  }
}

export function nuevosPodcasts() { return nuevos; }

function esLista() { return rutaPodcasts(location.hash).clase === 'lista'; }

async function verLista(tab, pintar, token) {
  pintar(vistaPodcasts(tab, null));
  let datos;
  try {
    // La lista de suscripciones se pide siempre, aunque la pestaña sea otra:
    // de ella sale el contador de Novedades del menú.
    const lista = await podcastApi.lista();
    if (token !== generacion) return;
    aplicarLista(lista);
    if (tab === 'novedades') datos = { eps: await podcastApi.novedades() };
    else if (tab === 'seguir') datos = { eps: await podcastApi.empezados() };
    else if (tab === 'descargados') {
      datos = { eps: await podcastApi.descargas(ordenDescargas) };
      descargadosN = datos.eps.length;
    } else datos = {};
  } catch (err) {
    if (token !== generacion || !esLista()) return;
    pintar(vistaPodcasts(tab, { error: err }));
    return;
  }
  if (token !== generacion || !esLista()) return;
  pintar(vistaPodcasts(tab, datos));
  quitarBarra();
  sel = SIN_SELECCION;
  pintarBarraSeleccion(accionLote);
}

/* Repinta solo el cuerpo de Descargados tras cambiar el orden, sin tocar la
 * cabecera ni las pestañas. */
async function refrescarDescargados() {
  const cuerpoEl = document.getElementById('pod-cuerpo');
  if (!cuerpoEl) return;
  let eps;
  try {
    eps = await podcastApi.descargas(ordenDescargas);
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
    return;
  }
  descargadosN = eps.length;
  cuerpoEl.innerHTML = cuerpo('descargados', { eps });
  limpiarSeleccion();
}

// --- selección múltiple ----------------------------------------------------

function filasSeleccionables() {
  const cont = document.getElementById('pod-cuerpo');
  return cont ? [...cont.querySelectorAll('.pista.pod-ep[data-eid]')] : [];
}

function idsSeleccionados() {
  const filas = filasSeleccionables();
  return sel.seleccion.map((i) => filas[i] && filas[i].dataset.eid).filter(Boolean);
}

function barraHtml() {
  const n = sel.seleccion.length;
  const activo = n ? '' : ' disabled';
  return `<span class="ed-barra-n">${esc(plural('podcasts.seleccionado', n))}</span>
    <button class="accion" data-pod-lote="escuchado"${activo}>${I.check}<span>${esc(texto('podcasts.marcarEscuchado'))}</span></button>
    <button class="accion" data-pod-lote="noEscuchado"${activo}>${I.x}<span>${esc(texto('podcasts.marcarNoEscuchado'))}</span></button>
    <button class="accion" data-pod-lote="descargar"${activo}>${I.descargar}<span>${esc(texto('podcasts.descargar'))}</span></button>
    <button class="accion" data-pod-lote="cola"${activo}>${I.cola}<span>${esc(texto('podcasts.aLaCola'))}</span></button>
    <button class="icono-btn" data-pod-lote="quitar" aria-label="${esc(texto('podcasts.quitarSeleccion'))}" title="${esc(texto('podcasts.quitarSeleccion'))}">${I.x}</button>`;
}

/* La barra flotante de la selección. `acciones(que, ids)` recibe el botón
 * pulsado ('escuchado' | 'noEscuchado' | 'descargar' | 'cola' | 'quitar') y los
 * ids marcados. La comparten la lista de podcasts y la ficha. */
export function pintarBarraSeleccion(acciones) {
  accionesBarra = acciones;
  const n = sel.seleccion.length;
  const filas = filasSeleccionables();
  const marcadas = new Set(sel.seleccion);
  filas.forEach((f, i) => {
    const esta = marcadas.has(i);
    f.classList.toggle('sel', esta);
    f.setAttribute('aria-selected', String(esta));
  });
  if (!n) { quitarBarra(); return; }
  if (!barra) {
    barra = document.createElement('div');
    barra.className = 'ed-barra-sel';
    barra.setAttribute('role', 'toolbar');
    barra.setAttribute('aria-label', texto('podcasts.seleccionarLote'));
    barra.addEventListener('click', alPulsarBarra);
    document.body.appendChild(barra);
  }
  barra.innerHTML = barraHtml();
}

function alPulsarBarra(e) {
  const b = e.target.closest('[data-pod-lote]');
  if (!b || b.disabled) return;
  if (accionesBarra) accionesBarra(b.dataset.podLote, idsSeleccionados());
}

function quitarBarra() {
  if (barra) barra.remove();
  barra = null;
}

export function limpiarSeleccion() {
  sel = SIN_SELECCION;
  filasSeleccionables().forEach((f) => { f.classList.remove('sel'); f.removeAttribute('aria-selected'); });
  quitarBarra();
}

function alClicFila(e) {
  const fila = e.target.closest('.pista.pod-ep[data-eid]');
  if (!fila) return false;
  if (e.target.closest('a, button')) return false;   // enlaces y botones hacen lo suyo
  const filas = filasSeleccionables();
  const i = filas.indexOf(fila);
  if (i < 0) return false;
  const antes = sel.ancla;
  const tenia = sel.seleccion.includes(i);
  const sinMods = !e.ctrlKey && !e.metaKey && !e.shiftKey;
  sel = clicEnSeleccion(sel, i, { ctrl: e.ctrlKey || e.metaKey, mayus: e.shiftKey });
  // Un clic limpio sobre la única fila marcada la desmarca (comodidad de la casa).
  if (sinMods && antes === i && tenia && sel.seleccion.length === 1) sel = SIN_SELECCION;
  pintarBarraSeleccion(accionesBarra);
  return true;
}

/* Como en un álbum: suena el episodio de la fila y la cola es la lista que se
 * ve, en su orden. */
function sonarFila(fila) {
  const eid = fila.dataset.eid;
  const cola = filasSeleccionables().map((f) => f.dataset.eid);
  ponerEpisodio(eid, { cola: cola.includes(eid) ? cola : [eid] });
}

/* Doble clic en una fila; con modificadores es selección, no play. */
function alDobleClicFila(e) {
  if (e.shiftKey || e.ctrlKey || e.metaKey) return;
  const fila = e.target.closest('.pista.pod-ep[data-eid]');
  if (fila && !e.target.closest('a, button')) sonarFila(fila);
}

function alTeclaSeleccion(e) {
  if (e.key === 'Escape' && sel.seleccion.length) { limpiarSeleccion(); return; }
  if (e.key !== 'Enter') return;
  const fila = e.target.closest && e.target.closest('.pista.pod-ep[data-eid]');
  if (fila && !e.target.closest('a, button')) { e.preventDefault(); sonarFila(fila); }
}

// --- acciones --------------------------------------------------------------

function reproducirEpisodio(eid) {
  // La cola del modo podcast es propia y vive en el servidor: al poner el
  // episodio, su id encabeza la cola de reproducción.
  ponerEpisodio(eid, { cola: [eid] });
}

async function marcarEstado(ids, estado, etiqueta) {
  try {
    await podcastApi.estado(ids, estado);
    toast(texto(etiqueta, { n: ids.length }));
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  }
}

function menuEpisodio(mas) {
  const fila = mas.closest('.pista.pod-ep');
  if (!fila) return;
  const e = { id: fila.dataset.eid, podcast: fila.dataset.podcast };
  const esEscuchado = fila.classList.contains('escuchado');
  // En Descargados la fila siempre tiene descarga; en las demás, si el botón
  // de la columna 5 está en «lista».
  const tieneDescarga = fila.classList.contains('descargados') || !!fila.querySelector('[data-pod-desc][data-estado="lista"]');
  const r = mas.getBoundingClientRect();
  openMenu([
    { label: texto('podcasts.verDetalles'), icon: 'lista', action: () => { location.hash = `#/podcasts/episodio/${e.id}`; } },
    { label: texto('podcasts.reproducir'), icon: 'play', action: () => reproducirEpisodio(e.id) },
    { label: texto('podcasts.anadirACola'), icon: 'cola', action: () => anadirACola([e.id]) },
    { sep: true },
    {
      label: esEscuchado ? texto('podcasts.marcarNoEscuchado') : texto('podcasts.marcarEscuchado'),
      icon: 'check',
      action: () => marcarEstado([e.id], esEscuchado ? 'nuevo' : 'escuchado', esEscuchado ? 'podcasts.marcarNoEscuchado' : 'podcasts.marcarEscuchado'),
    },
    {
      label: tieneDescarga ? texto('podcasts.borrarDescarga') : texto('podcasts.descargar'),
      icon: tieneDescarga ? 'papelera' : 'descargar',
      action: () => (tieneDescarga ? borrarDescarga(e.id) : descargar([e.id])),
    },
    { sep: true },
    { label: texto('podcasts.copiarEnlace'), icon: 'enlace', action: () => copiarEnlace(e.id) },
    { label: texto('podcasts.irAlPodcast'), icon: 'podcast', action: () => { location.hash = `#/podcasts/${e.podcast}`; } },
  ], r.left, r.bottom + 4);
}

async function copiarEnlace(eid) {
  // Sin minuto: el enlace al episodio, compuesto con enlaceMomento (aquí t=0,
  // que el enrutador trata como «sin salto»).
  const url = enlaceMomento(location.origin, eid, 0);
  try {
    await navigator.clipboard.writeText(url);
    toast(texto('podcasts.copiado'));
  } catch {
    toast(texto('podcasts.errorCopiar'), { error: true });
  }
}

async function descargar(ids) {
  try {
    await podcastApi.descargar(ids);
    toast(plural('podcasts.numEpisodios', ids.length));
    await refrescarTodoODescargados();
  } catch (err) {
    toast(texto('podcasts.errorDescarga', { titulo: '', error: err.message }), { error: true });
  }
}

/* Borra la descarga CON confirmación (menú ⋯ y página del episodio). El botón
 * de la fila no pregunta, ofrece deshacer: ver `borrarUnoDirecto`. */
async function borrarDescarga(eid) {
  const ok = await confirmModal({
    title: texto('podcasts.borrarDescarga'),
    message: texto('podcasts.borrarDescarga'),
    okLabel: texto('podcasts.borrarDescarga'),
    danger: true,
  });
  if (!ok) return;
  const fila = document.querySelector(`.pista.pod-ep[data-eid="${CSS.escape(eid)}"]`);
  const boton = fila && fila.querySelector('[data-pod-desc]');
  if (boton) pintarBotonDescarga(boton, estadoBotonDescarga(null, 'borrando'));
  try {
    await podcastApi.borrarDescarga(eid);
    if (!fila) return;
    // P14: un episodio nunca se oculta. Solo en Descargados desaparece la fila;
    // en las demás vistas se repinta el estado de descarga sin sacarla de la lista.
    if (rutaPodcasts(location.hash).tab === 'descargados') { fila.remove(); return; }
    if (boton) pintarBotonDescarga(boton, estadoBotonDescarga(null));
  } catch (err) {
    if (boton) pintarBotonDescarga(boton, ESTADO_LISTA);
    toast(texto('podcasts.errorBorrarDescarga', { titulo: boton ? tituloDeBoton(boton) : '', error: err.message }), { error: true });
  }
}

// --- botón de descarga de la fila (contrato podcasts-boton-descarga) --------

/* Sondeo del avance (§9): cada 2 s se pregunta por las filas en cola o bajando
 * de la vista abierta. Para al no quedar ninguna o con la pestaña oculta. */
const MS_SONDEO_DESCARGA = 2000;
const MS_TOCA_PARA_BORRAR = 3000;
// El botón de un episodio ya descargado: vuelven a él el borrado fallido y el
// desarme táctil (§3). Una constante en vez de repetir el literal tres veces.
const ESTADO_LISTA = estadoBotonDescarga({ descarga: { estado: 'lista' } });
let sondeo = null;
let sondeoEnVuelo = false;
let armadaTimer = null;
// El último tipo de puntero visto: en táctil no se aplica la guarda `.recien`
// (§3.2 y §6), porque allí `:hover` se queda pegado y sobra.
let ultimoPuntero = '';
// El último porcentaje pintado en cada botón, para detectar una bajada del
// relleno (reintento del servidor) y saltarla sin animación.
const ultimoPct = new WeakMap();

function tituloDeBoton(boton) {
  const el = boton.closest('.pista.pod-ep');
  const a = el && el.querySelector('.pod-ep-t');
  return a ? a.textContent : '';
}

/* Actualiza el botón en el sitio: estado, relleno, textos, aria e icono de
 * fallo. */
function pintarBotonDescarga(boton, b) {
  const antes = boton.dataset.estado;
  const pct = Math.round(Number.isFinite(b.pct) ? b.pct : 0);
  boton.dataset.estado = b.estado;
  // Si el porcentaje baja (reintento del servidor), el relleno salta a su valor
  // sin recortarse hacia atrás animado: un fotograma sin transición, como
  // `pintarAnillo`.
  const lleno = boton.querySelector('.pod-desc-lleno');
  const anteriorPct = ultimoPct.get(boton);
  if (lleno && lleno.style && anteriorPct != null && pct < anteriorPct) {
    lleno.style.transition = 'none';
    const restaurar = () => { lleno.style.transition = ''; };
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(restaurar);
    else restaurar();
  }
  ultimoPct.set(boton, pct);
  boton.style.setProperty('--recorte', recorteDescarga(pct));
  const keys = textosBotonDescarga(b.estado);
  const datos = { titulo: tituloDeBoton(boton), pct, error: b.error || texto('podcasts.falloDescarga') };
  const paso = Math.floor(pct / PASO_ARIA) * PASO_ARIA;
  if (antes !== b.estado || boton.dataset.aria !== String(paso)) {
    boton.setAttribute('aria-label', texto(keys.aria, datos));
    boton.dataset.aria = String(paso);
  }
  boton.setAttribute('title', texto(keys.title, datos));
  // §3 y §5: en los estados en vuelo sigue enfocable, pero se anuncia ocupado y
  // sin acción (aria-disabled/aria-busy, nunca `disabled`). Los atributos salen
  // de `ariaEstadoDescarga`, los mismos que usa el HTML inicial.
  for (const [nombre, valor] of Object.entries(ariaEstadoDescarga(b.estado))) {
    if (valor === null) boton.removeAttribute(nombre);
    else boton.setAttribute(nombre, valor);
  }
  const base = boton.querySelector('.pod-desc-base');
  if (base) base.innerHTML = b.estado === 'fallo' ? I.aviso : I.descarga;
  if (b.estado !== 'lista') boton.classList.remove('recien', 'armada');
  else if (antes !== 'lista' && ultimoPuntero !== 'touch' && boton.matches(':hover')) boton.classList.add('recien');
}

function botonesPendientes() {
  return [...document.querySelectorAll('[data-pod-desc]')].filter((b) => {
    const e = b.dataset.estado;
    return e === 'pidiendo' || e === 'cola' || e === 'bajando';
  });
}

function asegurarSondeo() {
  if (sondeo || typeof document === 'undefined' || document.hidden) return;
  if (!botonesPendientes().length) return;
  sondeo = setInterval(tickSondeo, MS_SONDEO_DESCARGA);
}

function pararSondeo() {
  if (sondeo) { clearInterval(sondeo); sondeo = null; }
}

async function tickSondeo() {
  if (sondeoEnVuelo) return;
  // 'pidiendo' ya lo resuelve la propia petición: no se sondea.
  const aMirar = botonesPendientes().filter((b) => b.dataset.estado !== 'pidiendo');
  if (!aMirar.length) { pararSondeo(); return; }
  sondeoEnVuelo = true;
  try {
    // Una sola consulta por tick (§9): la lista de descargas trae el estado y el
    // avance (`pct`) de cada episodio, en vez de un GET por episodio.
    const lista = await podcastApi.descargas();
    const porId = new Map((Array.isArray(lista) ? lista : []).map((ep) => [String(ep.id), ep]));
    for (const b of aMirar) {
      const ep = porId.get(String(b.dataset.podDesc));
      // Si el episodio ya no trae descarga, la fila vuelve a «nada»: así deja de
      // contar como pendiente y el sondeo puede parar.
      pintarBotonDescarga(b, estadoBotonDescarga(ep || null));
    }
  } catch (err) {
    console.warn('podcasts-vista: could not poll the download progress', err);
  } finally {
    sondeoEnVuelo = false;
  }
  if (!botonesPendientes().length) pararSondeo();
}

async function descargarUno(boton) {
  const eid = boton.dataset.podDesc;
  pintarBotonDescarga(boton, estadoBotonDescarga(null, 'pidiendo'));
  try {
    const res = await podcastApi.descargar([eid]);
    const descarga = res && typeof res === 'object' ? res[eid] : null;
    pintarBotonDescarga(boton, estadoBotonDescarga(descarga ? { descarga } : null));
    asegurarSondeo();
  } catch (err) {
    pintarBotonDescarga(boton, { estado: 'fallo', pct: 0, error: err.message });
    toast(texto('podcasts.errorDescarga', { titulo: tituloDeBoton(boton), error: err.message }), { error: true });
  }
}

/* Deshacer el borrado es volver a bajar el episodio, con su botón al día; en
 * Descargados ya no hay fila, así que se repinta la lista. */
async function volverADescargar(eid) {
  const res = await podcastApi.descargar([eid]);
  const boton = document.querySelector(`[data-pod-desc="${CSS.escape(eid)}"]`);
  if (boton) pintarBotonDescarga(boton, estadoBotonDescarga(res && res[eid] ? { descarga: res[eid] } : null));
  else await recargarVista();
  asegurarSondeo();
}

/* El aviso del borrado con su botón de deshacer, y el mismo paso para Ctrl+Z. */
function ofrecerDeshacerBorrado(eid, titulo) {
  const volver = () => volverADescargar(eid);
  deshacer.apuntar(texto('podcasts.deshacerBorrarDescarga', { titulo }), volver);
  toast(texto('podcasts.descargaBorrada', { titulo }), {
    actionLabel: texto('radio.avisoDeshacer'),
    onAction: () => {
      deshacer.quitar(volver);
      volver().catch((err) => {
        toast(texto('podcasts.errorDescarga', { titulo, error: err.message }), { error: true });
      });
    },
  });
}

/* Borra sin confirmación desde el botón de la fila, con deshacer. En Descargados
 * quita la fila; en las demás, el botón vuelve a «nada» y conserva el foco. */
async function borrarUnoDirecto(boton) {
  const eid = boton.dataset.podDesc;
  pintarBotonDescarga(boton, estadoBotonDescarga(null, 'borrando'));
  try {
    await podcastApi.borrarDescarga(eid);
    ofrecerDeshacerBorrado(eid, tituloDeBoton(boton));
    const fila = boton.closest('.pista.pod-ep');
    if (rutaPodcasts(location.hash).tab === 'descargados') { if (fila) fila.remove(); return; }
    pintarBotonDescarga(boton, estadoBotonDescarga(null));
    boton.focus();
  } catch (err) {
    pintarBotonDescarga(boton, ESTADO_LISTA);
    toast(texto('podcasts.errorBorrarDescarga', { titulo: tituloDeBoton(boton), error: err.message }), { error: true });
  }
}

function alPulsarDescarga(boton) {
  const estado = boton.dataset.estado;
  if (estado === 'nada' || estado === 'fallo') { descargarUno(boton); return; }
  if (estado !== 'lista') return;   // pidiendo, cola, bajando y borrando no hacen nada
  if (boton.classList.contains('armada') || boton.classList.contains('recien')) return;
  borrarUnoDirecto(boton);
}

/* Táctil (§6): el primer toque arma (X roja), el segundo antes de 3 s borra. */
function desarmarDescargas() {
  if (armadaTimer) { clearTimeout(armadaTimer); armadaTimer = null; }
  for (const b of document.querySelectorAll('.pod-desc.armada')) {
    b.classList.remove('armada');
    delete b.dataset.aria;   // que `pintar` reescriba el aria-label que puso «armada»
    pintarBotonDescarga(b, ESTADO_LISTA);
  }
}

function alPunteroDescarga(e) {
  ultimoPuntero = e.pointerType || ultimoPuntero;
  if (e.pointerType !== 'touch') return;
  const b = e.target.closest && e.target.closest('[data-pod-desc]');
  if (!b) { desarmarDescargas(); return; }
  if (b.dataset.estado !== 'lista' || b.classList.contains('recien')) return;
  if (b.classList.contains('armada')) { desarmarDescargas(); borrarUnoDirecto(b); return; }
  desarmarDescargas();
  b.classList.add('armada');
  b.setAttribute('aria-label', texto('podcasts.tocaParaBorrar'));
  armadaTimer = setTimeout(desarmarDescargas, MS_TOCA_PARA_BORRAR);
}

function alPunteroFueraDocumento(e) {
  if (!(e.target.closest && e.target.closest('[data-pod-desc]'))) desarmarDescargas();
}

/* Al entrar en `fallo` (hover o foco) la base pasa a ser la flecha de
 * reintentar; al salir, vuelve al aviso (§2, §3). */
function alEntrarBoton(e) {
  const b = e.target.closest && e.target.closest('[data-pod-desc][data-estado="fallo"]');
  if (!b || (e.relatedTarget && b.contains(e.relatedTarget))) return;
  const base = b.querySelector('.pod-desc-base');
  if (base) base.innerHTML = I.descarga;
}

function alSalirBoton(e) {
  const b = e.target.closest && e.target.closest('[data-pod-desc]');
  if (!b || (e.relatedTarget && b.contains(e.relatedTarget))) return;
  b.classList.remove('recien');   // §3.2: la guarda dura lo que dura el puntero
  if (b.dataset.estado === 'fallo') {
    const base = b.querySelector('.pod-desc-base');
    if (base) base.innerHTML = I.aviso;
  }
}

function alVisibilidadSondeo() {
  if (document.hidden) pararSondeo();
  else asegurarSondeo();
}

async function anadirACola(ids) {
  try {
    const cola = await podcastApi.cola();
    const actual = Array.isArray(cola && cola.cola) ? cola.cola : [];
    const nueva = actual.slice();
    for (const id of ids) if (!nueva.includes(id)) nueva.push(id);
    await podcastApi.guardarCola(nueva, cola && cola.sonando);
    toast(texto('podcasts.aLaCola'));
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  }
}

async function refrescarTodoODescargados() {
  if (rutaPodcasts(location.hash).tab === 'descargados') await refrescarDescargados();
}

async function refrescarTodo(boton) {
  if (!podcasts.length) return;
  if (boton) { boton.disabled = true; boton.setAttribute('aria-busy', 'true'); }
  let fallos = [];
  try {
    // Cada feed se refresca por su cuenta: uno caído no tumba los demás, pero
    // su error no se calla.
    fallos = (await Promise.all(podcasts.map((p) => podcastApi.refrescar(p.id).then(() => null).catch((err) => err)))).filter(Boolean);
  } finally {
    if (boton) { boton.disabled = false; boton.removeAttribute('aria-busy'); }
    if (fallos.length) {
      toast(texto('podcasts.errorRefrescar', { error: fallos[0].message }), { error: true });
      console.warn('podcasts-vista: could not refresh every feed', fallos);
    } else {
      toast(texto('podcasts.refrescarTodo'));
    }
    let lista;
    try { lista = await podcastApi.lista(); }
    catch (err) { console.warn('podcasts-vista: could not reload the list after refreshing', err); }
    if (lista) { aplicarLista(lista); const meta = document.getElementById('pod-meta'); if (meta) meta.textContent = resumenHtml(); }
  }
}

async function accionLote(que, ids) {
  if (que === 'quitar') { limpiarSeleccion(); return; }
  if (!ids.length) return;
  await aplicarLote(que, ids);
  limpiarSeleccion();
  recargarVista();
}

/* Las cuatro acciones en lote, sin repintar: las comparten la lista y la ficha.
 * `que` es 'escuchado' | 'noEscuchado' | 'descargar' | 'cola'. */
export async function aplicarLote(que, ids) {
  if (que === 'escuchado') return marcarEstado(ids, 'escuchado', 'podcasts.loteEscuchado');
  if (que === 'noEscuchado') return marcarEstado(ids, 'nuevo', 'podcasts.loteNoEscuchado');
  if (que === 'descargar') return descargar(ids);
  if (que === 'cola') return anadirACola(ids);
}

/* Vuelve a pedir la lista de la pestaña que esté delante para reflejar los
 * cambios (estados, descargas). No usa `enrutar`: la vista se repinta sola. */
async function recargarVista() {
  const r = rutaPodcasts(location.hash);
  if (r.clase !== 'lista') return;
  const cuerpoEl = document.getElementById('pod-cuerpo');
  if (!cuerpoEl) return;
  try {
    if (r.tab === 'novedades') cuerpoEl.innerHTML = cuerpo('novedades', { eps: await podcastApi.novedades() });
    else if (r.tab === 'seguir') cuerpoEl.innerHTML = cuerpo('seguir', { eps: await podcastApi.empezados() });
    else if (r.tab === 'descargados') cuerpoEl.innerHTML = cuerpo('descargados', { eps: await podcastApi.descargas(ordenDescargas) });
    else {
      aplicarLista(await podcastApi.lista());
      cuerpoEl.innerHTML = cuerpo('suscripciones', {});
      const meta = document.getElementById('pod-meta');
      if (meta) meta.textContent = resumenHtml();
    }
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
    console.warn('podcasts-vista: could not reload the list', err);
  }
}

// --- oyentes delegados -----------------------------------------------------

function alClic(e) {
  const tab = e.target.closest('[data-pod-tab]');
  if (tab) return;                                   // el enlace navega solo
  if (e.target.closest('[data-pod]')) {
    const accion = e.target.closest('[data-pod]').dataset.pod;
    e.preventDefault();
    if (accion === 'anadir') {
      import('./podcasts-anadir.js').then((M) => M.abrirAnadir({ alSuscribir: recargarVista })).catch((err) => {
        console.warn('podcasts-vista: could not open the add dialog', err);
        toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
      });
    } else if (accion === 'refrescar') refrescarTodo(e.target.closest('[data-pod="refrescar"]'));
    else if (accion === 'reintentar') {
      // El reintento vuelve a pedir la lista entera (con su giro y su error).
      const r = rutaPodcasts(location.hash);
      if (ultimoPintar && r.clase === 'lista') verLista(r.tab || 'suscripciones', ultimoPintar, ++generacion);
    }
    return;
  }
  const menu = e.target.closest('[data-pod-menu]');
  if (menu) { e.preventDefault(); menuEpisodio(menu); return; }
  const descBoton = e.target.closest('[data-pod-desc]');
  if (descBoton) { e.preventDefault(); alPulsarDescarga(descBoton); return; }
  const play = e.target.closest('[data-pod-play]');
  if (play) {
    e.preventDefault();
    const fila = play.closest('.pista.pod-ep');
    reproducirEpisodio(play.dataset.podPlay, fila && fila.dataset.podcast);
    return;
  }
  const tarjeta = e.target.closest('[data-pod-id]');
  if (tarjeta) { location.hash = `#/podcasts/${tarjeta.dataset.podId}`; return; }
  alClicFila(e);
}

function alTecla(e) {
  const tab = e.target.closest && e.target.closest('[data-pod-tab]');
  if (tab && (e.key === 'ArrowRight' || e.key === 'ArrowLeft')) {
    const tabs = [...document.querySelectorAll('[data-pod-tab]')];
    const i = tabs.indexOf(tab);
    const j = e.key === 'ArrowRight' ? (i + 1) % tabs.length : (i - 1 + tabs.length) % tabs.length;
    e.preventDefault();
    tabs[j].focus();
    return;
  }
  alTeclaSeleccion(e);
}

function alCambio(e) {
  if (e.target && e.target.id === 'pod-orden') { ordenDescargas = e.target.value; refrescarDescargados(); }
}

/* Si la carátula de una tarjeta no carga, se prueba su respaldo (la portada del
 * podcast) y, si tampoco, se cambia por el icono del módulo. Va en captura
 * porque los `error` de una imagen no burbujean. */
export function alErrorArte(e) {
  const img = e.target;
  if (!img || img.tagName !== 'IMG') return;
  const respaldo = img.dataset.respaldo;
  if (respaldo) {
    delete img.dataset.respaldo;
    img.src = respaldo;
    return;
  }
  const caja = img.closest('.tarjeta-arte, .pista-arte');
  if (!caja || caja.querySelector('.vacia')) return;
  img.remove();
  caja.insertAdjacentHTML('afterbegin', `<span class="vacia">${I.podcast}</span>`);
}

function actualizarFilasPodcast() {
  const id = elQueSuena();
  for (const fila of document.querySelectorAll('.pista.pod-ep[data-eid]')) {
    fila.classList.toggle('suena', id !== '' && fila.dataset.eid === id);
  }
}

export function engancharVistaPodcasts() {
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('click', alClic);
  vistaIn.addEventListener('dblclick', alDobleClicFila);
  vistaIn.addEventListener('keydown', alTecla);
  vistaIn.addEventListener('change', alCambio);
  vistaIn.addEventListener('error', alErrorArte, true);
  // Botón de descarga: táctil, foco/hover y guarda contra el clic destructivo.
  vistaIn.addEventListener('pointerdown', alPunteroDescarga);
  vistaIn.addEventListener('pointercancel', desarmarDescargas);
  vistaIn.addEventListener('pointerover', alEntrarBoton);
  vistaIn.addEventListener('pointerout', alSalirBoton);
  vistaIn.addEventListener('focusin', alEntrarBoton);
  vistaIn.addEventListener('focusout', alSalirBoton);
  document.addEventListener('pointerdown', alPunteroFueraDocumento);
  document.addEventListener('visibilitychange', alVisibilidadSondeo);
  // Cada repintado de la vista puede traer filas en cola o bajando: se busca el
  // sondeo sin que cada pintado tenga que avisar.
  if (typeof MutationObserver !== 'undefined') {
    new MutationObserver(asegurarSondeo).observe(vistaIn, { childList: true, subtree: true });
  }
  on('pl-podcast', actualizarFilasPodcast);
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', engancharVistaPodcasts, { once: true });
  else engancharVistaPodcasts();
}

// --- entrada ---------------------------------------------------------------

/* Entra en `#/podcasts` y sus rutas. Para la ficha y el episodio carga su
 * módulo con `import()`: así las piezas se reparten sin ciclos de importación. */
export async function verPodcasts(pintar) {
  ultimoPintar = pintar;
  const token = ++generacion;
  const r = rutaPodcasts(location.hash);
  if (r.clase === 'ficha') {
    const M = await import('./podcasts-ficha.js');
    if (token !== generacion) return;
    limpiarSeleccion();
    await M.verFicha(r.id, pintar);
    return;
  }
  if (r.clase === 'episodio') {
    const M = await import('./podcasts-episodio.js');
    if (token !== generacion) return;
    limpiarSeleccion();
    await M.verEpisodio(r.eid, r.t, pintar);
    return;
  }
  await verLista(r.tab || 'suscripciones', pintar, token);
}
