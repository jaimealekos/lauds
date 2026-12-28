/* Página de un episodio `#/podcasts/episodio/<eid>[?t=s]` (contrato
 * podcasts-vista y podcasts-grafico.md §F): notas saneadas con marcas de tiempo
 * clicables, capítulos con salto, transcripción con buscador y seguimiento del
 * audio, «Copiar enlace en este minuto» y descargar / borrar descarga.
 *
 * Lo pinta `verEpisodio` de una vez con el `pintar` de main.js. El buscador de
 * la transcripción y el seguimiento del audio se enganchan tras pintar.
 */

import { esc, fmtDur, norm } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { toast } from './ui.js';
import { podcastApi, urlPortada } from './podcasts-api.js';
import { descripcionHtml, marcasDeTiempo, capituloEn, segmentoEn, estadoVisible, enlaceMomento, fechaEp } from './podcasts-puro.js';
import { podcast, ponerEpisodio, buscar, irACapitulo, alternar } from './engine.js';
import { on } from './store.js';
import { hashActual, href } from './direccion.js';

let ep = null;
let caps = [];
let segs = null;          // null = no hay transcripción (o aún no pedida)
let tab = 'notas';
let seguir = true;        // la transcripción sigue al audio
let hallazgos = [];
let hallazgoActual = -1;
let tPendiente = null;
let generacion = 0;
let ultimoScrollAuto = 0; // para no confundir el scroll propio con el del usuario
let ultimaCarga = null;   // { eid, t, pintar } de la última verEpisodio, para «Reintentar»

const esEpisodio = () => hashActual().startsWith('#/podcasts/episodio/');
const esElActual = () => !!(ep && podcast.activa && podcast.episodio && String(podcast.episodio.id) === String(ep.id));
const posActual = () => (esElActual() ? (podcast.pos || 0) : 0);

function rotuloEpisodio(e) {
  const base = texto('podcasts.episodioRotulo');
  if (e.temporada || e.numero) return `${base} · ${texto('podcasts.temporadaEpisodio', { t: e.temporada || 0, n: e.numero || 0 })}`;
  return base;
}

// --- pantalla --------------------------------------------------------------

function heroHtml(e) {
  const propia = /^https?:\/\//i.test(String(e.imagen || ''));
  const arte = propia
    ? `<img src="${esc(e.imagen)}" alt="" decoding="async">`
    : (e.podcast ? `<img src="${esc(urlPortada(e.podcast))}" alt="" decoding="async">` : `<span class="vacia">${I.podcast}</span>`);
  const p = e.podcastTitulo ? `<a href="${href(`#/podcasts/${esc(e.podcast || '')}`)}">${esc(e.podcastTitulo)}</a>` : '';
  const meta = [p, fechaEp(e.fecha) ? `<span>${esc(fechaEp(e.fecha))}</span>` : '', e.duracion ? `<span class="num">${esc(fmtDur(e.duracion * 1000))}</span>` : ''].filter(Boolean).join(' · ');
  const est = estadoVisible(e);
  const progreso = est.estado === 'empezado'
    ? `<div class="pod-hero-progreso"><span class="pod-progreso" role="progressbar" aria-valuenow="${est.pct}" style="--p:${est.pct}%"></span><span class="num">${esc(texto('podcasts.quedanMin', { n: Math.max(0, Math.round((e.duracion - (e.estado && e.estado.pos ? e.estado.pos : 0)) / 60)) }))}</span></div>`
    : '';
  const largo = String(e.titulo || '').length > 28 ? ' largo' : '';
  return `
  <div class="hero pod-hero-ep">
    <div class="hero-arte">${arte}</div>
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(rotuloEpisodio(e))}</span></div>
      <h1 class="hero-h1${largo}">${esc(e.titulo || '')}</h1>
      <div class="hero-meta">${meta}</div>
      ${progreso}
    </div>
  </div>`;
}

function accionesHtml(e) {
  const est = estadoVisible(e);
  const desc = e.descarga && e.descarga.estado === 'lista';
  const actual = esElActual();
  const desde = actual && posActual() > 3 ? texto('podcasts.reanudarDesde', { t: fmtDur(posActual() * 1000) }) : texto('podcasts.reproducir');
  const escuchado = est.estado === 'escuchado';
  return `
  <div class="acciones pod-acciones">
    <button class="play-grande" data-podet="play" aria-label="${esc(desde)}">${I.play}</button>
    <button class="accion" data-podet="cola">${I.cola}<span>${esc(texto('podcasts.aLaCola'))}</span></button>
    <button class="accion" data-podet="descarga">${desc ? I.papelera : I.descargar}<span>${esc(desc ? texto('podcasts.borrarDescarga') : texto('podcasts.descargar'))}</span></button>
    <button class="accion" data-podet="escuchado" aria-pressed="${escuchado}">${I.check}<span>${esc(escuchado ? texto('podcasts.marcarNoEscuchado') : texto('podcasts.marcarEscuchado'))}</span></button>
    <button class="accion" data-podet="enlace"${actual ? '' : ' disabled'} title="${esc(actual ? texto('podcasts.copiarMinuto') : texto('podcasts.copiarEnlace'))}">${I.enlace}<span>${esc(actual ? texto('podcasts.copiarMinuto') : texto('podcasts.copiarEnlace'))}</span></button>
  </div>`;
}

function tabsHtml() {
  const disponibles = [['notas', texto('podcasts.pest.notas')]];
  if (caps.length) disponibles.push(['capitulos', texto('podcasts.pest.capitulos')]);
  if (Array.isArray(segs) && segs.length) disponibles.push(['transcripcion', texto('podcasts.pest.transcripcion')]);
  return disponibles.map(([clave, rotulo], i) => {
    const activa = clave === tab;
    const punto = i ? `<span class="tab-punto" aria-hidden="true">·</span>` : '';
    return `${punto}<button class="pestana-top${activa ? '' : ' apagada'}" role="tab" aria-selected="${activa}" data-podet-tab="${clave}">${esc(rotulo)}</button>`;
  }).join('');
}

function notasHtml() {
  const notas = String(ep.notas || '').trim();
  if (!notas) return `<div class="nada">${I.podcast}<div>${esc(texto('podcasts.sinNotas'))}</div></div>`;
  return `<div class="pod-notas" data-notas>${marcasDeTiempo(descripcionHtml(notas))}</div>`;
}

function capitulosHtml() {
  const actual = capituloEn(caps, posActual());
  const filas = caps.map((c, i) => {
    const img = c.imagen ? `<img src="${esc(c.imagen)}" alt="" loading="lazy">` : '';
    // El enlace que abre la URL del capítulo va FUERA del botón de la fila: un
    // botón dentro de otro rompe el HTML. El CSS lo coloca tras el título.
    const enlace = c.url ? `<button class="icono-btn" type="button" data-cap-url="${esc(c.url)}" aria-label="${esc(texto('podcasts.abrir'))}" title="${esc(texto('podcasts.abrir'))}">${I.enlace}</button>` : '';
    // El capítulo no trae su hora de fin: la duración es el inicio del
    // siguiente y, para el último, la del episodio.
    const t = Number(c.t) || 0;
    const finSig = Number(caps[i + 1] && caps[i + 1].t);
    const fin = Number.isFinite(finSig) && finSig > t ? finSig : (Number(ep && ep.duracion) || 0);
    const dura = fin > t ? fmtDur((fin - t) * 1000) : '';
    const esActual = actual === c;
    return `<li class="pod-cap-li">
      <button class="pod-cap${esActual ? ' actual' : ''}${enlace ? ' con-url' : ''}" type="button" data-cap="${i}"${esActual ? ' aria-current="true"' : ''}>
        <span class="num">${esc(fmtDur(t * 1000))}</span>
        <span class="pod-cap-img">${img}</span>
        <span class="pod-cap-t">${esc(c.titulo || '')}</span>
        <span class="num pod-cap-dur">${esc(dura)}</span>
      </button>
      ${enlace}
    </li>`;
  }).join('');
  return `<ol class="pod-caps">${filas}</ol>`;
}

function transcripcionHtml() {
  if (!Array.isArray(segs) || !segs.length) return `<div class="nada">${I.podcast}<div>${esc(texto('podcasts.sinNotas'))}</div></div>`;
  const filas = segs.map((g, i) => `<button class="pod-seg${segmentoEn(segs, posActual()) === g ? ' actual' : ''}" type="button" data-seg="${i}">
    <span class="num">${esc(fmtDur((Number(g.t) || 0) * 1000))}</span>
    <span class="pod-seg-txt">${g.quien ? `<span class="pod-seg-quien">${esc(g.quien)}</span>` : ''}${esc(g.texto || '')}</span>
  </button>`).join('');
  return `<div class="pod-trans">
    <div class="pod-trans-cab">
      <div class="buscador">${I.buscar}<input type="search" id="pod-trans-q" aria-label="${esc(texto('podcasts.buscarTranscripcion'))}" placeholder="${esc(texto('podcasts.buscarTranscripcion'))}"></div>
      <span class="num pod-trans-cuenta" aria-live="polite" id="pod-trans-cuenta"></span>
      <button class="icono-btn" type="button" data-trans="anterior" aria-label="${esc(texto('podcasts.anterior'))}"><span class="giro-180">${I.chevD}</span></button>
      <button class="icono-btn" type="button" data-trans="siguiente" aria-label="${esc(texto('podcasts.siguiente'))}">${I.chevD}</button>
    </div>
    <div class="pod-trans-caja" id="pod-trans-caja">${filas}</div>
    <button class="accion pod-seguir" data-trans="seguir" hidden>${I.play}<span>${esc(texto('podcasts.seguirAudio'))}</span></button>
  </div>`;
}

function cuerpoTab() {
  if (tab === 'capitulos' && caps.length) return capitulosHtml();
  if (tab === 'transcripcion' && Array.isArray(segs) && segs.length) return transcripcionHtml();
  return notasHtml();
}

function vistaEpisodio() {
  return `
  ${heroHtml(ep)}
  ${accionesHtml(ep)}
  <div class="pod-pestanas" role="tablist">${tabsHtml()}</div>
  <div id="pod-cuerpo">${cuerpoTab()}</div>`;
}

// --- carga -----------------------------------------------------------------

export async function verEpisodio(eid, t, pintar) {
  const token = ++generacion;
  ultimaCarga = { eid, t, pintar };
  pintar(`<div class="cargando"><span class="giro"></span><span>${esc(texto('podcasts.cargando'))}</span></div>`);
  let datos;
  try {
    datos = await podcastApi.episodio(eid);
  } catch (err) {
    if (token !== generacion || !esEpisodio()) return;
    pintar(`<div class="nada">${I.aviso}<div>${esc(texto('podcasts.errorEpisodio', { error: err.message }))}</div><button class="btn" data-podet="reintentar">${esc(texto('podcasts.reintentar'))}</button></div>`);
    return;
  }
  if (token !== generacion || !esEpisodio()) return;
  ep = datos;
  caps = [];
  segs = null;
  hallazgos = [];
  hallazgoActual = -1;
  tab = 'notas';
  tPendiente = t > 0 ? t : null;
  // Los capítulos y la transcripción llegan aparte y no bloquean el pintado.
  podcastApi.capitulos(eid).then((c) => {
    if (token !== generacion) return;
    caps = Array.isArray(c) ? c : [];
    if (t > 0 && caps.length) tab = 'capitulos';
    repintar();
  }).catch((err) => {
    if (token !== generacion) return;
    console.warn('podcasts-episodio: could not load the chapters', err);
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  });
  podcastApi.transcripcion(eid).then((s) => {
    if (token === generacion && Array.isArray(s)) { segs = s; repintar(); }
  }).catch((err) => {
    if (token !== generacion) return;
    // 404 = el feed no trae transcripción: no es un fallo, no hay pestaña.
    if (err && err.status === 404) { segs = []; return; }
    console.warn('podcasts-episodio: could not load the transcript', err);
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  });
  pintar(vistaEpisodio());
  seguir = true;
  if (tPendiente != null) saltarA(tPendiente);
}

function repintar() {
  if (!esEpisodio() || !ep) return;
  const cuerpo = document.getElementById('pod-cuerpo');
  if (!cuerpo) return;
  // El hero y las acciones también cambian (escuchado, descarga, progreso): no
  // basta con repintar pestañas y cuerpo.
  const hero = document.querySelector('.pod-hero-ep');
  if (hero) hero.outerHTML = heroHtml(ep);
  const acciones = document.querySelector('.pod-acciones');
  if (acciones) acciones.outerHTML = accionesHtml(ep);
  const pestanas = document.querySelector('.pod-pestanas');
  if (pestanas) pestanas.innerHTML = tabsHtml();
  cuerpo.innerHTML = cuerpoTab();
  trasPintarCuerpo();
}

/* Salta al segundo `t`: si el episodio ya suena se hace en el acto; si no,
 * queda pendiente para cuando arranque. */
function saltarA(t) {
  if (esElActual()) { buscar(t); tPendiente = null; actualizarSeguimiento(); }
  else tPendiente = t;
}

// --- acciones --------------------------------------------------------------

async function reproducir() {
  if (!ep) return;
  if (esElActual()) { alternar(); return; }
  await ponerEpisodio(ep.id, { cola: [ep.id] });
  if (tPendiente != null) { buscar(tPendiente); tPendiente = null; }
}

async function aLaCola() {
  if (!ep) return;
  try {
    const cola = await podcastApi.cola();
    const actual = Array.isArray(cola && cola.cola) ? cola.cola : [];
    if (!actual.includes(ep.id)) actual.push(ep.id);
    await podcastApi.guardarCola(actual, cola && cola.sonando);
    toast(texto('podcasts.aLaCola'));
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  }
}

async function alternarDescarga() {
  if (!ep) return;
  const desc = ep.descarga && ep.descarga.estado === 'lista';
  try {
    if (desc) {
      await podcastApi.borrarDescarga(ep.id);
      ep.descarga = null;
    } else {
      await podcastApi.descargar([ep.id]);
      ep.descarga = { estado: 'cola' };
    }
    repintar();
  } catch (err) {
    toast(texto('podcasts.errorDescarga', { titulo: ep.titulo || '', error: err.message }), { error: true });
  }
}

async function alternarEscuchado() {
  if (!ep) return;
  const escuchado = estadoVisible(ep).estado === 'escuchado';
  const nuevo = escuchado ? 'nuevo' : 'escuchado';
  try {
    await podcastApi.estado([ep.id], nuevo);
    ep.estado = { ...(ep.estado || {}), estado: nuevo, pos: escuchado ? 0 : (ep.estado && ep.estado.pos) || 0 };
    repintar();
    toast(texto(escuchado ? 'podcasts.marcarNoEscuchado' : 'podcasts.marcarEscuchado'));
  } catch (err) {
    toast(texto('podcasts.errorCarga', { error: err.message }), { error: true });
  }
}

async function copiarEnlace() {
  if (!ep) return;
  // El botón solo está activo si el episodio es el que suena (si no, va
  // desactivado): el enlace lleva siempre el minuto actual.
  const t = Math.floor(posActual());
  const url = enlaceMomento(location.origin, ep.id, t);
  try {
    await navigator.clipboard.writeText(url);
    toast(texto('podcasts.copiadoMinuto', { t: fmtDur(t * 1000) }));
  } catch {
    toast(texto('podcasts.errorCopiar'), { error: true });
  }
}

// --- capítulos y transcripción ---------------------------------------------

function pulsarCapitulo(i) {
  if (!ep) return;
  if (esElActual()) { irACapitulo(i); actualizarSeguimiento(); }
  else { tPendiente = Number(caps[i] && caps[i].t) || 0; reproducir(); }
}

function pulsarSegmento(i) {
  const g = segs && segs[i];
  if (!g) return;
  if (esElActual()) { buscar(Number(g.t) || 0); actualizarSeguimiento(); }
  else { tPendiente = Number(g.t) || 0; reproducir(); }
}

function buscarEnTranscripcion(q) {
  const caja = document.getElementById('pod-trans-caja');
  const cuenta = document.getElementById('pod-trans-cuenta');
  if (!caja || !Array.isArray(segs)) return;
  for (const m of caja.querySelectorAll('mark')) m.replaceWith(m.textContent);
  caja.querySelectorAll('.pod-seg').forEach((el) => el.classList.remove('vista'));
  hallazgos = [];
  hallazgoActual = -1;
  const consulta = String(q == null ? '' : q).trim();
  const aguja = norm(consulta);
  if (aguja.length >= 2) {
    caja.querySelectorAll('.pod-seg').forEach((el, i) => {
      const g = segs[i];
      if (!g) return;
      // Se busca solo en el texto (no en el nombre de quien habla) y con la
      // consulta ya recortada; el resalte recompone el texto sin perder `quien`.
      const t = String(g.texto || '');
      const inicio = norm(t).indexOf(aguja);
      if (inicio < 0) return;
      const antes = t.slice(0, inicio);
      const medio = t.slice(inicio, inicio + consulta.length);
      const despues = t.slice(inicio + consulta.length);
      const quien = g.quien ? `<span class="pod-seg-quien">${esc(g.quien)}</span>` : '';
      el.querySelector('.pod-seg-txt').innerHTML = `${quien}${esc(antes)}<mark>${esc(medio)}</mark>${esc(despues)}`;
      hallazgos.push(i);
    });
  }
  if (cuenta) cuenta.textContent = hallazgos.length ? texto('podcasts.cuentaHallazgos', { n: 1, total: hallazgos.length }) : '';
  if (hallazgos.length) irAHallazgo(0);
}

function irAHallazgo(k) {
  const caja = document.getElementById('pod-trans-caja');
  if (!caja || !hallazgos.length) return;
  hallazgoActual = ((k % hallazgos.length) + hallazgos.length) % hallazgos.length;
  caja.querySelectorAll('mark').forEach((m) => m.classList.remove('vista'));
  const iSeg = hallazgos[hallazgoActual];
  const seg = caja.querySelector(`[data-seg="${iSeg}"]`);
  const marca = seg && seg.querySelector('mark');
  if (marca) marca.classList.add('vista');
  if (seg) seg.scrollIntoView({ block: 'center', behavior: preferidoSuave() });
  const cuenta = document.getElementById('pod-trans-cuenta');
  if (cuenta) cuenta.textContent = texto('podcasts.cuentaHallazgos', { n: hallazgoActual + 1, total: hallazgos.length });
}

const preferidoSuave = () => (matchMedia('(prefers-reduced-motion: reduce)').matches ? 'auto' : 'smooth');

/* El segmento y el capítulo que suenan: se marcan y, si toca, la transcripción
 * se desplaza sola. Si el usuario hace scroll o busca, deja de seguir. */
function actualizarSeguimiento() {
  if (!esEpisodio() || !ep) return;
  const pos = posActual();
  const actual = segmentoEn(segs, pos);
  const caja = document.getElementById('pod-trans-caja');
  if (caja && Array.isArray(segs)) {
    caja.querySelectorAll('.pod-seg.actual').forEach((el) => el.classList.remove('actual'));
    if (actual) {
      const i = segs.indexOf(actual);
      const el = caja.querySelector(`[data-seg="${i}"]`);
      if (el) {
        el.classList.add('actual');
        if (seguir) {
          ultimoScrollAuto = Date.now();
          el.scrollIntoView({ block: 'center', behavior: preferidoSuave() });
        }
      }
    }
  }
  const capActual = capituloEn(caps, pos);
  document.querySelectorAll('.pod-cap').forEach((el) => {
    const esActual = caps[Number(el.dataset.cap)] === capActual;
    el.classList.toggle('actual', esActual);
    if (esActual) el.setAttribute('aria-current', 'true'); else el.removeAttribute('aria-current');
  });
  const seguirBtn = document.querySelector('[data-trans=seguir]');
  if (seguirBtn) seguirBtn.hidden = seguir;
}

function alScrollTranscripcion() {
  // El scroll del propio seguimiento no cuenta como gesto del usuario.
  if (Date.now() - ultimoScrollAuto < 500) return;
  if (!seguir) return;
  seguir = false;
  const seguirBtn = document.querySelector('[data-trans=seguir]');
  if (seguirBtn) seguirBtn.hidden = false;
}

function trasPintarCuerpo() {
  if (tab !== 'transcripcion') return;
  const caja = document.getElementById('pod-trans-caja');
  if (caja) caja.addEventListener('scroll', alScrollTranscripcion, { passive: true });
  const q = document.getElementById('pod-trans-q');
  if (q) q.addEventListener('input', () => buscarEnTranscripcion(q.value));
  actualizarSeguimiento();
}

// --- oyentes ---------------------------------------------------------------

function alClic(e) {
  const tabBtn = e.target.closest('[data-podet-tab]');
  if (tabBtn) { tab = tabBtn.dataset.podetTab; repintar(); return; }
  // El enlace de la URL del capítulo es hermano del botón de la fila (fuera de
  // él): hay que mirarlo antes que `[data-cap]`.
  const capUrl = e.target.closest('[data-cap-url]');
  if (capUrl) {
    const u = String(capUrl.dataset.capUrl || '');
    if (/^https?:\/\//i.test(u)) window.open(u, '_blank', 'noopener');
    return;
  }
  const cap = e.target.closest('[data-cap]');
  if (cap) { pulsarCapitulo(Number(cap.dataset.cap)); return; }
  const seg = e.target.closest('[data-seg]');
  if (seg) { pulsarSegmento(Number(seg.dataset.seg)); return; }
  const t = e.target.closest('.pod-t[data-t]');
  if (t) { e.preventDefault(); const s = Number(t.dataset.t) || 0; if (esElActual()) { buscar(s); actualizarSeguimiento(); } else { tPendiente = s; reproducir(); } return; }
  const trans = e.target.closest('[data-trans]');
  if (trans) {
    const que = trans.dataset.trans;
    if (que === 'anterior') irAHallazgo(hallazgoActual - 1);
    else if (que === 'siguiente') irAHallazgo(hallazgoActual + 1);
    else if (que === 'seguir') { seguir = true; trans.hidden = true; actualizarSeguimiento(); }
    return;
  }
  const btn = e.target.closest('[data-podet]');
  if (!btn) return;
  const que = btn.dataset.podet;
  if (que === 'play') { e.preventDefault(); reproducir(); }
  else if (que === 'cola') { e.preventDefault(); aLaCola(); }
  else if (que === 'descarga') { e.preventDefault(); alternarDescarga(); }
  else if (que === 'escuchado') { e.preventDefault(); alternarEscuchado(); }
  else if (que === 'enlace') { e.preventDefault(); if (!btn.disabled) copiarEnlace(); }
  else if (que === 'reintentar') { e.preventDefault(); if (ultimaCarga) verEpisodio(ultimaCarga.eid, ultimaCarga.t, ultimaCarga.pintar); }
}

function alTecla(e) {
  if (!esEpisodio()) return;
  const q = document.getElementById('pod-trans-q');
  if (document.activeElement === q && e.key === 'Enter') {
    e.preventDefault();
    irAHallazgo(e.shiftKey ? hallazgoActual - 1 : hallazgoActual + 1);
  }
}

function engancharEpisodio() {
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('click', alClic);
  vistaIn.addEventListener('keydown', alTecla);
  on('pl-tiempo', () => {
    if (esEpisodio() && ep) {
      if (tPendiente != null && esElActual()) { buscar(tPendiente); tPendiente = null; }
      actualizarSeguimiento();
    }
  });
  on('pl-podcast', () => { if (esEpisodio() && ep) repintar(); });
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', engancharEpisodio, { once: true });
  else engancharEpisodio();
}
