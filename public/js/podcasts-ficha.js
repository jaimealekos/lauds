/* Ficha de un podcast `#/podcasts/<id>` (docs/modulos/podcasts-navegador.md y
 * podcasts-grafico.md §E): portada, descripción, ajustes del podcast, acciones
 * (reanudar, refrescar, desuscribirse) y la lista de episodios con su estado,
 * su progreso y la selección múltiple de la casa.
 *
 * Lo pinta `verFicha` de una vez con el `pintar` de main.js. Las filas de
 * episodio y la barra de selección son las compartidas de podcasts-vista.js;
 * los oyentes van delegados en `#vista-in`.
 */

import { esc, fmtDesde } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { I } from './icons.js';
import { toast, openMenu, openModal } from './ui.js';
import { podcastApi, urlPortada } from './podcasts-api.js';
import { estadoVisible, ordenarEpisodios, descripcionHtml, rutaPodcasts } from './podcasts-puro.js';
import { ponerEpisodio } from './engine.js';
import { episodioHtml, pintarBarraSeleccion, limpiarSeleccion, aplicarLote } from './podcasts-vista.js';

const VELOCIDADES = [0.8, 1, 1.1, 1.25, 1.5, 1.75, 2];
const AUTO = [0, 1, 3, 5, 10];

let pod = null;           // el podcast que se está mirando
let eps = [];             // sus episodios, en el orden del ajuste
let generacion = 0;
let ultimaCarga = null;   // { id, pintar } de la última verFicha, para «Reintentar»

const velocidadTexto = (v) => texto('podcasts.velocidadValor', { v: String(Number(v) || 1).replace('.', ',') });

const esFicha = () => rutaPodcasts(location.hash).clase === 'ficha';

// --- pintado ---------------------------------------------------------------

function heroHtml(p) {
  const id = String(p.id == null ? '' : p.id);
  const arte = p.portada
    ? `<img src="${esc(urlPortada(id))}" alt="" decoding="async">`
    : `<span class="vacia">${I.podcast}</span>`;
  const n = eps.length;
  const meta = [p.autor || '', n ? plural('podcasts.numEpisodios', n) : '', p.ultimo ? texto('podcasts.actualizado', { fecha: fmtDesde(p.ultimo) }) : '']
    .filter(Boolean).join(' · ');
  const largo = String(p.titulo || '').length > 28 ? ' largo' : '';
  return `
  <div class="hero pod-hero-ficha">
    <div class="hero-arte">${arte}</div>
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(texto('podcasts.podcastRotulo'))}</span></div>
      <h1 class="hero-h1${largo}">${esc(p.titulo || '')}</h1>
      <div class="hero-meta">${esc(meta)}</div>
    </div>
  </div>`;
}

// El bloque de la descripción: el texto del feed ya maquetado en HTML (con el
// clamp de tres líneas y el botón de ver más).
function bloqueDescripcion(p) {
  const txt = String(p.descripcion || '').trim();
  if (!txt) return '';
  return `<div class="pod-desc-txt" id="pod-descripcion">${descripcionHtml(txt)}</div>
    <button class="ver-todo" id="pod-ver-mas" data-podf="verMas" aria-expanded="false" aria-controls="pod-descripcion">${esc(texto('podcasts.mas'))}</button>`;
}

function ajustesHtml(p) {
  const a = (p.ajustes) || {};
  const velocidad = VELOCIDADES.map((v) => `<option value="${v}"${Number(a.velocidad) === v ? ' selected' : ''}>${esc(velocidadTexto(v))}</option>`).join('');
  const autos = AUTO.map((n) => `<option value="${n}"${Number(a.autoDescargar) === n ? ' selected' : ''}>${esc(n === 0 ? texto('podcasts.autoNunca') : n === 1 ? texto('podcasts.autoUltimo') : texto('podcasts.autoN', { n }))}</option>`).join('');
  const orden = a.orden === 'antiguos';
  return `<div class="pod-ajustes" id="pod-ajustes" hidden>
    <div class="config-fila">
      <div class="config-texto"><div class="config-etiqueta">${esc(texto('podcasts.velocidad'))}</div><div class="config-ayuda">${esc(texto('podcasts.velocidadAyuda'))}</div></div>
      <select class="campo-select" data-podf-ajuste="velocidad">${velocidad}</select>
    </div>
    <div class="config-fila">
      <div class="config-texto"><div class="config-etiqueta">${esc(texto('podcasts.orden'))}</div></div>
      <div class="segmento" role="radiogroup" aria-label="${esc(texto('podcasts.orden'))}">
        <button type="button" role="radio" data-podf-orden="nuevos" aria-checked="${orden ? 'false' : 'true'}">${esc(texto('podcasts.masNuevos'))}</button>
        <button type="button" role="radio" data-podf-orden="antiguos" aria-checked="${orden ? 'true' : 'false'}">${esc(texto('podcasts.masAntiguos'))}</button>
      </div>
    </div>
    <div class="config-fila">
      <div class="config-texto"><div class="config-etiqueta">${esc(texto('podcasts.realce'))}</div><div class="config-ayuda">${esc(texto('podcasts.realceAyuda'))}</div></div>
      <label class="interruptor"><input type="checkbox" data-podf-ajuste="realce"${a.realce ? ' checked' : ''} aria-label="${esc(texto('podcasts.realce'))}"><span class="interruptor-caja"></span></label>
    </div>
    <div class="config-fila">
      <div class="config-texto"><div class="config-etiqueta">${esc(texto('podcasts.avisarNuevos'))}</div><div class="config-ayuda">${esc(texto('podcasts.avisarAyuda'))}</div></div>
      <label class="interruptor"><input type="checkbox" data-podf-ajuste="favorito"${a.favorito ? ' checked' : ''} aria-label="${esc(texto('podcasts.avisarNuevos'))}"><span class="interruptor-caja"></span></label>
    </div>
    <div class="config-fila">
      <div class="config-texto"><div class="config-etiqueta">${esc(texto('podcasts.autoDescargar'))}</div><div class="config-ayuda">${esc(texto('podcasts.autoAyuda'))}</div></div>
      <select class="campo-select" data-podf-ajuste="autoDescargar">${autos}</select>
    </div>
  </div>`;
}

function listaEpisodiosHtml() {
  if (!eps.length) return `<div class="nada">${I.podcast}<div>${esc(texto('podcasts.feedVacio'))}</div></div>`;
  const filas = eps.map((e) => episodioHtml(e, { conArte: false })).join('');
  const cab = `<div class="pista-cab pod-eps"><span></span><span class="der">${esc(texto('podcasts.colTitulo'))}</span><span class="der">${esc(texto('podcasts.colFecha'))}</span><span class="der">${I.reloj}</span><span></span><span></span></div>`;
  return `${cab}<div class="pistas pod-eps" role="list">${filas}</div>`;
}

function vistaFicha() {
  const p = pod;
  const id = String(p.id == null ? '' : p.id);
  const objetivo = episodioObjetivo();
  const rotuloPlay = objetivo && objetivo.estado === 'empezado' ? texto('podcasts.reanudar') : texto('podcasts.reproducir');
  return `
  ${heroHtml(p)}
  ${bloqueDescripcion(p)}
  <div class="acciones pod-acciones">
    <button class="play-grande" data-podf="play" aria-label="${esc(rotuloPlay)}">${I.play}</button>
    <button class="accion" data-podf="ajustes" aria-expanded="false" aria-controls="pod-ajustes">${I.engranaje}<span>${esc(texto('podcasts.ajustes'))}</span></button>
    <button class="accion icono" data-podf="refrescar" aria-label="${esc(texto('podcasts.buscarNuevos'))}" title="${esc(texto('podcasts.buscarNuevos'))}">${I.refrescar}</button>
    <button class="accion icono" data-podf="menu" aria-haspopup="menu" aria-expanded="false" aria-label="${esc(texto('podcasts.mas'))}">${I.puntos}</button>
  </div>
  ${ajustesHtml(p)}
  <div id="pod-cuerpo">${listaEpisodiosHtml()}</div>`;
}

function episodioObjetivo() {
  const empezado = eps.find((e) => estadoVisible(e).estado === 'empezado');
  if (empezado) return empezado;
  const nuevo = eps.find((e) => estadoVisible(e).estado === 'nuevo');
  return nuevo || eps[0] || null;
}

// --- carga -----------------------------------------------------------------

export async function verFicha(id, pintar) {
  const token = ++generacion;
  ultimaCarga = { id, pintar };
  pintar(`<div class="cargando"><span class="giro"></span><span>${esc(texto('podcasts.cargandoVista'))}</span></div>`);
  let p, lista, nuevos;
  try {
    lista = await podcastApi.lista();
    p = (Array.isArray(lista && lista.podcasts) ? lista.podcasts : []).find((x) => String(x.id) === String(id));
    if (!p) throw new Error(texto('podcasts.sinSuscripciones'));
    nuevos = await podcastApi.episodios(id);
  } catch (err) {
    if (token !== generacion || !esFicha()) return;
    pintar(`<div class="nada">${I.aviso}<div>${esc(texto('podcasts.errorCarga', { error: err.message }))}</div><button class="btn" data-podf="reintentar">${esc(texto('podcasts.reintentar'))}</button></div>`);
    return;
  }
  if (token !== generacion || !esFicha()) return;
  pod = p;
  eps = ordenarEpisodios(nuevos, (p.ajustes && p.ajustes.orden) || 'nuevos');
  pintar(vistaFicha());
  selPreparada();
}

/* Deja la barra de selección apuntando a las acciones de la ficha. */
function selPreparada() {
  pintarBarraSeleccion(async (que, ids) => {
    await aplicarLote(que, ids);
    limpiarSeleccion();
    await recargarEpisodios();
  });
}

async function recargarEpisodios() {
  if (!pod) return;
  try {
    eps = ordenarEpisodios(await podcastApi.episodios(pod.id), (pod.ajustes && pod.ajustes.orden) || 'nuevos');
    const cuerpo = document.getElementById('pod-cuerpo');
    if (cuerpo && esFicha()) cuerpo.innerHTML = listaEpisodiosHtml();
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
    console.warn('podcasts-ficha: could not reload the episodes', err);
  }
}

// --- ajustes ---------------------------------------------------------------

async function guardarAjuste(campo, valor, control, fila) {
  if (!pod) return;
  const giro = document.createElement('span');
  giro.className = 'giro';
  if (control) { control.disabled = true; control.after(giro); }
  const antes = pod.ajustes ? { ...pod.ajustes } : {};
  try {
    const actualizado = await podcastApi.ajustes(pod.id, { [campo]: valor });
    if (actualizado) pod.ajustes = actualizado.ajustes || { ...antes, [campo]: valor };
    eps = ordenarEpisodios(eps, (pod.ajustes && pod.ajustes.orden) || 'nuevos');
    if (campo === 'orden') {
      const cuerpo = document.getElementById('pod-cuerpo');
      if (cuerpo) cuerpo.innerHTML = listaEpisodiosHtml();
    }
  } catch (err) {
    if (pod.ajustes) pod.ajustes = antes;
    if (fila) fila.insertAdjacentHTML('beforeend', `<div class="campo-error">${esc(texto('podcasts.noGuardado', { error: err.message }))}</div>`);
    else toast(texto('podcasts.noGuardado', { error: err.message }), { error: true });
    throw err;
  } finally {
    giro.remove();
    if (control) control.disabled = false;
  }
}

// --- acciones --------------------------------------------------------------

function reproducir(objetivo) {
  if (!objetivo) return;
  ponerEpisodio(objetivo.id, { cola: eps.map((e) => e.id) });
}

async function refrescar() {
  if (!pod) return;
  try {
    const r = await podcastApi.refrescar(pod.id);
    toast(plural('podcasts.nuevos', (r && r.nuevos) || 0));
    await recargarEpisodios();
  } catch (err) {
    toast(texto('podcasts.errorRefrescar', { error: err.message }), { error: true });
  }
}

function menuPod(btn) {
  if (!pod) return;
  const r = btn.getBoundingClientRect();
  openMenu([
    { label: texto('podcasts.abrirWeb'), icon: 'enlace', action: () => { const u = String(pod.web || ''); if (/^https?:\/\//i.test(u)) window.open(u, '_blank', 'noopener'); } },
    { label: texto('podcasts.copiarUrlFeed'), icon: 'enlace', action: () => copiarFeed() },
    { sep: true },
    { label: texto('podcasts.desuscribir'), icon: 'papelera', danger: true, action: () => desuscribir() },
  ], r.left, r.bottom + 4);
}

async function copiarFeed() {
  try { await navigator.clipboard.writeText(pod.feed || ''); toast(texto('podcasts.copiado')); }
  catch { toast(texto('podcasts.errorCopiar'), { error: true }); }
}

async function desuscribir() {
  if (!pod) return;
  const descargados = eps.filter((e) => e.descarga && e.descarga.estado === 'lista').length;
  const casilla = descargados
    ? `<label class="pod-casilla"><input type="checkbox" id="pod-borrar-desc"> ${esc(texto('podcasts.borrarDescargasAlSalir', { n: descargados }))}</label>`
    : '';
  const borrar = await new Promise((resolve) => {
    openModal(`
      <h3>${esc(texto('podcasts.desuscribir'))}</h3>
      <p>${esc(texto('podcasts.confirmarDesuscribir', { titulo: pod.titulo || '' }))}</p>
      ${casilla}
      <div class="modal-actions">
        <button class="btn" data-act="cancel">${esc(texto('ui.cancelar'))}</button>
        <button class="btn danger" data-act="ok">${esc(texto('podcasts.desuscribir'))}</button>
      </div>
    `, {
      onOpen(modal, close) {
        modal.querySelector('[data-act=cancel]').addEventListener('click', () => { close(); resolve(null); });
        modal.querySelector('[data-act=ok]').addEventListener('click', () => {
          const con = modal.querySelector('#pod-borrar-desc');
          close();
          resolve(!!(con && con.checked));
        });
      },
      onCancel: () => resolve(null),
    });
  });
  if (borrar === null) return;
  try {
    await podcastApi.quitar(pod.id, borrar);
    toast(texto('podcasts.desuscritoAviso', { titulo: pod.titulo || '' }));
    location.hash = '#/podcasts';
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  }
}

// --- oyentes ---------------------------------------------------------------

function alternarAjustes(boton) {
  const panel = document.getElementById('pod-ajustes');
  if (!panel) return;
  const abierto = panel.hidden;
  panel.hidden = !abierto;
  if (boton) boton.setAttribute('aria-expanded', String(abierto));
}

function alClic(e) {
  const ordenBtn = e.target.closest('[data-podf-orden]');
  if (ordenBtn) { e.preventDefault(); cambiarOrden(ordenBtn.dataset.podfOrden); return; }
  const btn = e.target.closest('[data-podf]');
  if (!btn) return;
  const que = btn.dataset.podf;
  if (que === 'play') { e.preventDefault(); reproducir(episodioObjetivo()); }
  else if (que === 'ajustes') { e.preventDefault(); alternarAjustes(btn); }
  else if (que === 'refrescar') { e.preventDefault(); refrescar(); }
  else if (que === 'menu') { e.preventDefault(); menuPod(btn); }
  else if (que === 'reintentar') { e.preventDefault(); if (ultimaCarga) verFicha(ultimaCarga.id, ultimaCarga.pintar); }
  else if (que === 'verMas') {
    e.preventDefault();
    const txt = document.getElementById('pod-descripcion');
    if (!txt) return;
    const abierto = txt.classList.toggle('abierta');
    btn.setAttribute('aria-expanded', String(abierto));
    btn.textContent = abierto ? texto('podcasts.menos') : texto('podcasts.mas');
  }
}

async function cambiarOrden(valor) {
  const segmento = document.querySelector('.pod-ajustes [data-podf-orden]');
  const fila = segmento && segmento.closest('.config-fila');
  try {
    await guardarAjuste('orden', valor, null, fila);
    document.querySelectorAll('[data-podf-orden]').forEach((b) => b.setAttribute('aria-checked', String(b.dataset.podfOrden === valor)));
  } catch { /* el error ya se avisó */ }
}

function alCambio(e) {
  const control = e.target.closest('[data-podf-ajuste]');
  if (!control) return;
  const campo = control.dataset.podfAjuste;
  const valor = control.type === 'checkbox' ? control.checked : Number(control.value);
  guardarAjuste(campo, valor, control, control.closest('.config-fila')).catch(() => { });
}

function engancharFicha() {
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('click', alClic);
  vistaIn.addEventListener('change', alCambio);
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', engancharFicha, { once: true });
  else engancharFicha();
}
