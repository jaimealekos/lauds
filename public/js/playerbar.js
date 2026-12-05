/* La barra de abajo, el panel de la cola y la vista grande.
 *
 * La barra se pinta ENTERA una sola vez y a partir de ahí solo se tocan los
 * nodos que cambian. Parece un detalle, pero la aguja del tiempo se mueve a 60
 * por segundo: si cada latido rehiciera el HTML, la barra pelearía con el
 * scroll de la biblioteca y se notaría. Por eso hay dos funciones separadas —
 * `refrescarPista` (cuando cambia la canción) y `refrescarTiempo` (cada
 * fotograma) — y la segunda solo escribe dos anchuras y dos textos.
 */

import { player, actual, alternar, siguiente, anterior, buscar, ponerVolumen,
         alternarSilencio, alternarAleatorio, ciclarRepetir, porSonar,
         reproducirDesdeCola, quitarDeCola,
         radio, podcast, temporizador, ponerEmisora, moverRetraso, irAlDirecto,
         ponerTemporizador, retrasoEfectivo, tiempoEscuchado,
         saltar, ponerVelocidad, alternarRealce, irACapitulo, ponerEpisodio } from './engine.js';
import { state, on, artistLabel, coloresDe, formatoDetalle } from './store.js';
import { imgUrl, api } from './api.js';
import { I } from './icons.js';
import { esc, fmtDur, fmtReloj } from './fmt.js';
import { texto } from './idiomas.js';
/* `enlaceWikipedia` sale de ui.js, no de views.js: ui.js es el módulo común que
 * los dos pueden importar, y views.js arrastraría media aplicación a la barra. */
import { starsHtml, valorar, enlaceWikipedia, toast, closeCtx } from './ui.js';
import { ajustesAhora } from './config.js';
import { radioApi, urlLogo } from './radio-api.js';
import { crearBuscador } from './radio-coincidencia.js';
import { matiz, monogramaHtml } from './radio-monograma.js';
import { UMBRAL_DIRECTO, volumenEmisora as volumenDeEmisora } from './radio-motor.js';
import { SALTO_ATRAS, SALTO_ADELANTE, VELOCIDADES } from './podcasts-motor.js';
import { urlPortada, podcastApi } from './podcasts-api.js';
import { PASO_RETRASO } from './atajos.js';
import {
  fmtRetraso, fmtEscuchado, posicionesBarraDirecto, retrasoHablado,
  textoCuenta, estadoConexionHtml, lineasTitulo, laTengoHtml,
  botonApuntarHtml, menuTemporizadorHtml,
} from './radio-barra.js';
import * as letra from './lyrics.js';

let $barra, $panel, $escenario;
let n = {};              // nodos que se refrescan a menudo
let colaAbierta = false;
let escenarioAbierto = false;
let modoLetra = false;      // el escenario recuerda el modo dentro de la sesión
let buscadorRadio = null;   // caché de crearBuscador sobre el índice en memoria
let buscadorRadioDe = null; // el state.tracks con el que se hizo esa caché
let apuntadoTitulo = '';    // título ya apuntado, para el estado del botón
let dormirMin = null;       // tramo elegido, para marcar la fila del menú
let relojDormir = 0;        // setInterval de la cuenta atrás del temporizador
let arrastrandoDirecto = false; // hay una barra de directo bajo el dedo

export function init() {
  $barra = document.getElementById('barra');
  $panel = document.getElementById('panel');
  $escenario = document.getElementById('escenario');

  pintarBarra();
  pintarEscenario();

  on('pl-pista', () => {
    refrescarPista(); pintarCola();
    const t = actual();
    if (t) letra.precargar(t.k).then(() => {
      /* Si la pista nueva no tiene letra, el escenario vuelve a la portada en
       * vez de quedarse enseñando un «Sin letra»: la ausencia de letra no tiene
       * por qué estropear una pantalla que ya era bonita. */
      if (modoLetra && escenarioAbierto && letra.hayLetra(t.k) === false) ponerModoLetra(false);
      refrescarBotonLetra();
    });
    refrescarBotonLetra();
  });
  window.addEventListener('gb-letra-estado', refrescarBotonLetra);
  on('pl-estado', refrescarEstado);
  on('pl-tiempo', refrescarTiempo);
  on('pl-cola', () => { pintarCola(); refrescarEstado(); });
  /* La nota puede cambiar desde una fila de la lista, no solo desde aquí: si
   * la que cambia es la que suena, la barra y el escenario se ponen al día. */
  on('nota', (t) => { const a = actual(); if (a && t && a.k === t.k) pintarEstrellas(a); });
  on('pl-radio', refrescarRadio);
  on('pl-podcast', refrescarPodcast);
  on('pl-temporizador', () => {
    if (temporizador.modo !== 'minutos') dormirMin = null;
    refrescarDormir();
    reiniciarRelojDormir();
  });

  refrescarPista();
  refrescarEstado();
  refrescarDormir();
}

// -------------------------------------------------------------------- barra

function pintarBarra() {
  $barra.innerHTML = `
    <div class="barra-izq">
      <img class="barra-arte" id="b-arte" alt="" title="${texto('player.verPantallaCompleta')}">
      <div class="barra-mono" id="b-mono" hidden></div>
      <div class="barra-info">
        <div class="barra-t" id="b-t">—</div>
        <div class="barra-a" id="b-a"></div>
        <div class="barra-estrellas" id="b-stars"></div>
      </div>
      <span id="b-tengo-sitio"></span>
      <button class="icono-btn" id="b-expand" title="${texto('carcasa.pantalla')}" style="width:28px;height:28px">${I.expand}</button>
    </div>

    <div class="barra-centro">
      <div class="mandos">
        <button class="mando" id="b-shuffle" title="${texto('atajo.aleatorio')}">${I.shuffle}</button>
        <button class="mando" id="b-prev" title="${texto('medios.nombre.anterior')}">${I.prev}</button>
        <button class="mando" id="b-atras" aria-label="${texto('podcasts.retroceder15')}" title="${texto('podcasts.retroceder15Corto')}">${I.atras15}</button>
        <button class="mando mando-play" id="b-play" title="${texto('vista.reproducir')}">${I.play}</button>
        <button class="mando" id="b-adelante" aria-label="${texto('podcasts.avanzar30')}" title="${texto('podcasts.avanzar30Corto')}">${I.adelante30}</button>
        <button class="mando" id="b-next" title="${texto('medios.nombre.siguiente')}">${I.next}</button>
        <button class="mando" id="b-repeat" title="${texto('player.repetir')}">${I.repeat}</button>
      </div>
      <div class="tiempo">
        <span class="num" id="b-t1">0:00</span>
        <div class="pista-barra" id="b-seek">
          <div class="riel">
            <div class="disponible" id="b-disp"></div>
            <div class="buffer" id="b-buf"></div>
            <div class="relleno" id="b-fill"></div>
            <div class="pod-marcas" id="b-marcas" aria-hidden="true"></div>
            <div class="tirador" id="b-knob"><span class="directo-burbuja num" id="b-burbuja"></span></div>
          </div>
        </div>
        <span class="num der" id="b-t2">0:00</span>
        <div class="directo-estado" id="b-directo"></div>
      </div>
    </div>

    <div class="barra-progreso" id="b-prog"></div>

    <div class="barra-der">
      <button class="icono-btn" id="b-letra" title="${texto('player.letraAtajo')}">${I.letra}</button>
      <div class="barra-movil">
        <button class="mando" id="b-prev-m" title="${texto('medios.nombre.anterior')}">${I.prev}</button>
        <button class="mando" id="b-atras-m" aria-label="${texto('podcasts.retroceder15')}" title="${texto('podcasts.retroceder15Corto')}">${I.atras15}</button>
        <button class="mando mando-play" id="b-play-m" title="${texto('vista.reproducir')}">${I.play}</button>
        <button class="mando" id="b-adelante-m" aria-label="${texto('podcasts.avanzar30')}" title="${texto('podcasts.avanzar30Corto')}">${I.adelante30}</button>
        <button class="mando" id="b-next-m" title="${texto('medios.nombre.siguiente')}">${I.next}</button>
      </div>
      <span id="b-apuntar-sitio"></span>
      <button class="pod-vel" id="b-vel" aria-haspopup="menu" aria-label="${texto('podcasts.velocidad')}">1×</button>
      <button class="icono-btn" id="b-realce" aria-pressed="false" aria-label="${texto('podcasts.realce')}" title="${texto('podcasts.realce')}">${I.voz}</button>
      <button class="icono-btn dormir" id="b-dormir" aria-haspopup="menu" title="${texto('player.dormir')}">${I.luna}<span class="num dormir-cuenta"></span></button>
      <button class="icono-btn" id="b-cola" title="${texto('player.colaTitulo')}">${I.cola}</button>
      <div class="volumen">
        <button class="icono-btn" id="b-vol" title="${texto('player.silenciarAtajo')}" style="width:28px;height:28px">${I.vol}</button>
        <div class="vol-barra" id="b-volbar">
          <div class="riel"><div class="relleno" id="b-volfill"></div><div class="tirador" id="b-volknob"></div></div>
        </div>
      </div>
    </div>`;

  n = {
    arte: id('b-arte'), mono: id('b-mono'), t: id('b-t'), a: id('b-a'),
    play: id('b-play'), prev: id('b-prev'), next: id('b-next'),
    shuffle: id('b-shuffle'), repeat: id('b-repeat'),
    t1: id('b-t1'), t2: id('b-t2'), fill: id('b-fill'), buf: id('b-buf'), knob: id('b-knob'),
    disp: id('b-disp'), burbuja: id('b-burbuja'), directo: id('b-directo'),
    seek: id('b-seek'), vol: id('b-vol'), volfill: id('b-volfill'), volknob: id('b-volknob'),
    volbar: id('b-volbar'), cola: id('b-cola'), prog: id('b-prog'), letra: id('b-letra'),
    playM: id('b-play-m'), prevM: id('b-prev-m'), nextM: id('b-next-m'),
    stars: id('b-stars'), tengo: id('b-tengo-sitio'), apuntar: id('b-apuntar-sitio'),
    dormir: id('b-dormir'),
    atras: id('b-atras'), adelante: id('b-adelante'),
    atrasM: id('b-atras-m'), adelanteM: id('b-adelante-m'),
    vel: id('b-vel'), realce: id('b-realce'), marcas: id('b-marcas'),
  };

  n.stars.addEventListener('click', (e) => {
    const b = e.target.closest('[data-star]');
    if (b) valorar(actual(), +b.dataset.star);
  });

  cablearMando(n.play, accionPlay);
  cablearMando(n.prev, anterior);
  cablearMando(n.next, () => siguiente());
  cablearMando(n.playM, accionPlay);
  cablearMando(n.prevM, anterior);
  cablearMando(n.nextM, () => siguiente());
  cablearMando(n.atras, () => saltar(-SALTO_ATRAS));
  cablearMando(n.adelante, () => saltar(SALTO_ADELANTE));
  cablearMando(n.atrasM, () => saltar(-SALTO_ATRAS));
  cablearMando(n.adelanteM, () => saltar(SALTO_ADELANTE));
  n.vel.addEventListener('click', () => abrirMenuVelocidad(n.vel));
  n.realce.addEventListener('click', alternarRealce);
  // En el móvil no hay barra de tiempo abajo: se toca la carátula o el título
  // y se abre la pantalla completa, que es donde están todos los mandos.
  n.t.addEventListener('click', abrirEscenario);
  cablearMando(n.shuffle, alternarAleatorio);
  cablearMando(n.repeat, ciclarRepetir);
  n.vol.addEventListener('click', alternarSilencio);
  n.cola.addEventListener('click', () => { if (podcast.activa) alternarColaPodcast(); else alternarCola(); });
  n.letra.addEventListener('click', alternarLetra);
  id('b-expand').addEventListener('click', abrirEscenario);
  n.arte.addEventListener('click', abrirEscenario);
  n.mono.addEventListener('click', abrirEscenario);

  /* La barra de música y la de directo viven en el mismo nodo: la de música no
   * hace nada en radio (su tope es 0 y `maximo` lo dice), y la de directo se
   * monta aparte. `montarDirecto` engancha puntero y teclado. */
  arrastrable(n.seek, (frac) => buscar(frac * (podcast.activa ? podcast.dur : player.dur || 0)),
    () => (radio.activa ? 0 : (podcast.activa ? podcast.dur : player.dur)));
  arrastrable(n.volbar, (frac) => ponerVolumen(frac), () => 1);
  montarDirecto(n.seek);
  n.directo.addEventListener('click', (e) => {
    if (e.target.closest('#b-ir-directo')) irAlDirecto();
    else if (e.target.closest('#b-reintentar')) ponerEmisora(radio.emisora, radio.lista);
  });
  n.apuntar.addEventListener('click', (e) => { if (e.target.closest('#b-apuntar')) apuntarCancion(); });
  n.dormir.addEventListener('click', () => abrirMenuDormir(n.dormir));
}

const id = (x) => document.getElementById(x);

/* Escribe el HTML de un nodo solo si cambia. Rehacerlo con el mismo contenido
 * en cada latido se lleva por delante el foco y el clic que el usuario acaba de
 * empezar (el botón de ir al directo, el de apuntar, los del retraso). */
function escribirSiCambia(el, html) {
  if (el && el.innerHTML !== html) el.innerHTML = html;
}

/* Ayudante para los mandos del transporte (play, anterior, siguiente,
 * aleatorio, repetir, en la barra, su gemelo del móvil y el escenario):
 * ejecuta la acción y, si el clic viene de un puntero, quita el foco del
 * botón nada más soltarlo.
 *
 * El problema es el anillo de `:focus-visible` (app.css): a varios clics
 * seguidos con el ratón, el botón se queda enfocado y el anillo ámbar se
 * queda pintado un buen rato. Quitar el anillo en CSS no vale — la aplicación
 * se maneja también con teclado (montarTeclado, en main.js) y ahí el anillo
 * es la única pista de dónde está el foco.
 *
 * Lo que distingue un clic de ratón de uno de teclado no es `pointerType`
 * (que en el evento `click` no dice nada: un Enter sobre el botón enfocado
 * dispara un `click` sin puntero detrás, así que esa comprobación no vería
 * diferencia ninguna), sino `e.detail`: en un `click` cuenta cuántos clics
 * seguidos lo han producido y en el de ratón vale 1 o más; el que dispara el
 * navegador al pulsar Enter o Espacio sobre el elemento enfocado siempre trae
 * `detail === 0`. Así quien teclea conserva el foco y su anillo, y quien
 * pulsa con el ratón (o el dedo) se queda sin el cerco. */
function cablearMando(el, accion) {
  if (!el) return;
  el.addEventListener('click', (e) => {
    accion(e);
    if (e.detail > 0) el.blur();
  });
}

/* Un solo gestor para las dos barras: pulsar coloca, arrastrar sigue al dedo
 * aunque salga del elemento, y soltar fija. Con captura de puntero para que no
 * se pierda el gesto al pasar por encima de otra cosa. */
function arrastrable(el, alSoltar, maximo) {
  let arrastrando = false;
  const frac = (e) => {
    const r = el.getBoundingClientRect();
    return Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
  };
  el.addEventListener('pointerdown', (e) => {
    if (!maximo()) return;
    arrastrando = true;
    letra.marcarBuscando(true);
    el.classList.add('agarrando');
    el.setPointerCapture(e.pointerId);
    alSoltar(frac(e));
  });
  el.addEventListener('pointermove', (e) => { if (arrastrando) alSoltar(frac(e)); });
  const fin = (e) => {
    if (!arrastrando) return;
    arrastrando = false;
    letra.marcarBuscando(false);
    el.classList.remove('agarrando');
    try { el.releasePointerCapture(e.pointerId); } catch { }
  };
  el.addEventListener('pointerup', fin);
  el.addEventListener('pointercancel', fin);
}

function refrescarPista() {
  if (radio.activa) { refrescarRadioBarra(); return; }
  if (podcast.activa) { refrescarPodcastBarra(); return; }
  const t = actual();
  $barra.classList.toggle('vacia', !t);
  if (!t) {
    n.t.textContent = '—'; n.a.innerHTML = ''; n.stars.innerHTML = '';
    n.arte.removeAttribute('src'); n.arte.removeAttribute('data-u');
    document.title = 'lauds';
    /* Sin pista de música hay que limpiar también el escenario: al salir de la
     * radio se quedaba con su portada, su título y sus últimos. */
    refrescarEscenario();
    return;
  }
  n.t.textContent = t.t;
  const artista = t.ak
    ? `<a href="#/artista/${t.ak}">${esc(artistLabel(t))}</a>`
    : esc(artistLabel(t));
  const album = t.b
    ? (t.bk ? `<a href="#/album/${t.bk}">${esc(t.b)}</a>` : esc(t.b))
    : '';
  n.a.innerHTML = album ? `${artista} · ${album}` : artista;
  pintarEstrellas(t);
  const url = t.th ? imgUrl(t.th, 160) : '';
  if (url && n.arte.dataset.u !== url) { n.arte.dataset.u = url; n.arte.src = url; }
  else if (!url) { n.arte.removeAttribute('src'); n.arte.removeAttribute('data-u'); }
  n.t2.textContent = fmtReloj(t.d);
  document.title = `${t.t} · ${artistLabel(t)}`;
  refrescarEscenario();
}

// ---------------------------------------------------------------- estrellas
//
// La puntuación de Plex va de 0 a 10 y aquí se enseña en cinco estrellas, así
// que cada estrella vale dos puntos. Poner la nota es cosa de `ui.valorar`,
// que es el único sitio donde se toca: aquí solo se pinta.

/* Se pintan en los dos sitios de una vez —la barra y la pantalla completa—
 * porque son la misma nota: valorar en uno y que el otro siga enseñando lo de
 * antes sería un fallo visible en cuanto se abre la pantalla grande. */
function pintarEstrellas(t) {
  const html = starsHtml(t ? t.r : 0, { editable: true });
  n.stars.innerHTML = html;
  const enEscenario = id('e-estrellas');
  if (enEscenario) enEscenario.innerHTML = html;
}


function refrescarEstado() {
  if (radio.activa) { refrescarRadioEstado(); return; }
  if (podcast.activa) { refrescarPodcastEstado(); return; }
  refrescarDormir();
  const sonando = player.sonando;
  n.play.innerHTML = sonando ? I.pause : `<span class="ico-play">${I.play}</span>`;
  n.play.title = sonando ? texto('player.pausa') : texto('vista.reproducir');
  n.shuffle.classList.toggle('on', player.aleatorio);
  n.repeat.classList.toggle('on', player.repetir !== 'no');
  n.repeat.innerHTML = player.repetir === 'una' ? I.repeat1 : I.repeat;
  n.repeat.title = player.repetir === 'no' ? texto('player.repetir') : player.repetir === 'todo' ? texto('player.repetirTodo') : texto('player.repetirUna');
  n.play.innerHTML = sonando ? I.pause : `<span class="ico-play">${I.play}</span>`;
  n.playM.innerHTML = sonando ? I.pause : `<span class="ico-play">${I.play}</span>`;
  n.prev.disabled = !player.cola.length;
  n.next.disabled = !player.cola.length;
  n.prevM.disabled = !player.cola.length;
  n.nextM.disabled = !player.cola.length;
  /* La radio les puso «Emisora anterior/siguiente»: al volver a música hay que
   * devolverles su rótulo, que no es lo mismo. */
  n.prev.title = texto('medios.nombre.anterior'); n.prevM.title = n.prev.title;
  n.next.title = texto('medios.nombre.siguiente'); n.nextM.title = n.next.title;

  const v = player.silencio ? 0 : player.volumen;
  n.vol.innerHTML = v === 0 ? I.volMute : v < 0.5 ? I.volLow : I.vol;
  n.volfill.style.width = (v * 100) + '%';
  n.volknob.style.left = (v * 100) + '%';
  n.cola.classList.toggle('on', colaAbierta);
  refrescarBotonLetra();

  /* El ecualizador se para con la pausa, esté donde esté: en la fila de una
   * lista y en la tarjeta del disco, que hablan el mismo idioma. Una animación
   * que sigue corriendo con la música parada miente. */
  for (const el of document.querySelectorAll('.pista.suena, .tarjeta.suena')) {
    el.classList.toggle('pausada', !sonando);
  }
  refrescarEscenario();
}

/* El botón dice si hay letra ANTES de pulsarlo: atenuado cuando no la hay.
 * Atenuado y no escondido, a propósito — si desapareciera, la barra se
 * reordenaría con cada canción y los demás botones bailarían bajo el ratón. */
function refrescarBotonLetra() {
  const t = actual();
  const hay = t ? letra.hayLetra(t.k) : false;
  n.letra.disabled = hay === false;
  n.letra.style.opacity = hay === false ? '.28' : '';
  n.letra.title = hay === false ? texto('player.sinLetra') : (modoLetra ? texto('player.ocultarLetra') : texto('player.letraAtajo'));
  n.letra.classList.toggle('on', modoLetra && escenarioAbierto && hay !== false);
  const alt = id('e-letra');
  if (alt) {
    alt.disabled = hay === false;
    alt.classList.toggle('on', modoLetra);
    alt.title = hay === false ? texto('player.sinLetra') : (modoLetra ? texto('player.ocultarLetra') : texto('player.letra'));
  }
}

export function alternarLetra() {
  if (!actual()) return;
  if (!escenarioAbierto) { modoLetra = true; abrirEscenario(); return; }
  ponerModoLetra(!modoLetra);
}

function ponerModoLetra(si) {
  modoLetra = !!si;
  $escenario.classList.toggle('modo-letra', modoLetra);
  const caja = id('e-letra-caja');
  if (caja) caja.hidden = !modoLetra;
  const arte = id('e-arte');
  if (arte) arte.hidden = false;
  if (modoLetra) letra.abrir(); else letra.cerrar();
  refrescarBotonLetra();
}

function refrescarTiempo() {
  if (radio.activa) { refrescarRadioTiempo(); return; }
  if (podcast.activa) { refrescarPodcastTiempo(); return; }
  const d = player.dur || 0;
  const p = d ? Math.min(1, player.t / d) : 0;
  n.fill.style.width = (p * 100) + '%';
  n.knob.style.left = (p * 100) + '%';
  n.prog.style.width = (p * 100) + '%';
  n.t1.textContent = fmtReloj(player.t * 1000);
  if (d) n.t2.textContent = fmtReloj(d * 1000);
  if (modoLetra && escenarioAbierto) letra.alLatir();
  if (escenarioAbierto) {
    const e1 = id('e-t1'), ef = id('e-fill');
    if (e1) e1.textContent = fmtReloj(player.t * 1000);
    if (ef) ef.style.width = (p * 100) + '%';
  }
}

// ---------------------------------------------------------------- cola

export function alternarCola() {
  colaAbierta = !colaAbierta;
  $panel.classList.toggle('abierto', colaAbierta);
  n.cola.classList.toggle('on', colaAbierta);
  if (colaAbierta) pintarCola();
}

function pintarCola() {
  if (!colaAbierta) return;
  const t = actual();
  const siguientes = porSonar();
  $panel.innerHTML = `
    <div class="panel-cab">
      <div class="panel-h">${texto('player.colaLabel')}</div>
      <button class="icono-btn" id="p-cerrar" title="${texto('player.cerrar')}">${I.x}</button>
    </div>
    <div class="panel-cuerpo">
      ${t ? `<div class="panel-grupo"><span class="rotulo">${texto('player.sonando')}</span></div>
        ${filaCola(t, player.pos, true)}` : ''}
      ${player.origen ? `<div class="panel-grupo"><span class="rotulo">${texto('player.de', { titulo: esc(player.origen.titulo) })}</span></div>` : ''}
      ${siguientes.length
        ? siguientes.map((x, i) => filaCola(x, player.pos + 1 + i, false)).join('')
        : `<div class="nada" style="padding:34px 20px">${I.cola}<div>${texto('player.colaVacia')}</div></div>`}
    </div>`;
  id('p-cerrar').addEventListener('click', alternarCola);
  $panel.querySelectorAll('[data-ir]').forEach(el => {
    el.addEventListener('click', (e) => {
      if (e.target.closest('[data-quitar]')) return;
      reproducirDesdeCola(+el.dataset.ir);
    });
  });
  $panel.querySelectorAll('[data-quitar]').forEach(el => {
    el.addEventListener('click', (e) => { e.stopPropagation(); quitarDeCola(+el.dataset.quitar); });
  });
}

function filaCola(t, pos, suena) {
  return `<div class="cola-fila${suena ? ' suena' : ''}" data-ir="${pos}">
    <img class="cola-arte" loading="lazy" alt="" src="${imgUrl(t.th, 90)}">
    <div class="cola-txt">
      <div class="cola-t">${esc(t.t)}</div>
      <div class="cola-a">${esc(artistLabel(t))}</div>
    </div>
    ${suena ? '' : `<button class="cola-x" data-quitar="${pos}" title="${texto('player.quitarCola')}">${I.x}</button>`}
  </div>`;
}

// ------------------------------------------------------------- pantalla grande

/* El escenario es un cartel: cabecera de servicio arriba, portada y título
 * apoyados en la repisa —que es la propia línea de tiempo, de borde a borde—,
 * y debajo los créditos y el transporte. La maquetación está toda en el CSS;
 * aquí solo va la estructura y el cableado.
 *
 * El tirador vive DENTRO de `e-fill`, anclado a su borde derecho: así viaja
 * con el relleno sin que `refrescarTiempo` tenga que moverlo aparte. */
function pintarEscenario() {
  $escenario.innerHTML = `
    <div class="escenario-fondo" id="e-fondo"></div>

    <header class="escenario-cab">
      <div class="escenario-kicker" id="e-kicker">${texto('player.sonandoAhora')}</div>
      <button class="icono-btn dormir" id="e-dormir" aria-haspopup="menu" title="${texto('player.dormir')}">${I.luna}<span class="num dormir-cuenta"></span></button>
      <button class="escenario-letra" id="e-letra" title="${texto('player.letra')}">${I.letra}<span>${texto('player.letra')}</span></button>
      <button class="icono-btn escenario-cerrar" id="e-cerrar" title="${texto('player.cerrarEsc')}">${I.colapsar}</button>
    </header>

    <div class="escenario-cuerpo">
      <div class="escenario-ficha">
        <img class="escenario-arte" id="e-arte" alt="">
        <div class="escenario-arte radio-mono-esc" id="e-mono" hidden></div>
        <div class="escenario-txt">
          <div class="escenario-firma">
            <div class="escenario-a" id="e-a"></div>
            <span class="firma-filete" aria-hidden="true"></span>
            <div id="e-estrellas"></div>
          </div>
          <h1 class="escenario-h1" id="e-t">—</h1>
          <ol class="radio-ultimos" id="e-ultimos" hidden></ol>
        </div>
      </div>
      <div class="letra" id="e-letra-caja" hidden></div>
    </div>

    <div class="escenario-consola">
      <div class="consola-tiempos">
        <span class="num" id="e-t1">0:00</span>
        <span class="num" id="e-t2">0:00</span>
      </div>
      <div class="escenario-seek" id="e-seek">
        <div class="riel">
          <div class="disponible" id="e-disp"></div>
          <div class="relleno" id="e-fill"><div class="tirador"><span class="directo-burbuja num" id="e-burbuja"></span></div></div>
        </div>
      </div>
      <div class="consola-pie">
        <div class="consola-obra">
          <div class="escenario-al" id="e-al"></div>
          <div class="escenario-tec num" id="e-tec"></div>
        </div>
        <div class="escenario-mandos">
          <button class="mando" id="e-apuntar" hidden aria-pressed="false" title="${texto('radio.apuntar')}">${I.marcador}</button>
          <button class="mando" id="e-shuffle" title="${texto('atajo.aleatorio')}">${I.shuffle}</button>
          <button class="mando" id="e-prev" title="${texto('medios.nombre.anterior')}">${I.prev}</button>
          <button class="mando mando-play" id="e-play" title="${texto('vista.reproducir')}">${I.play}</button>
          <button class="mando" id="e-next" title="${texto('medios.nombre.siguiente')}">${I.next}</button>
          <button class="mando" id="e-repeat" title="${texto('player.repetir')}">${I.repeat}</button>
        </div>
      </div>
    </div>`;
  id('e-cerrar').addEventListener('click', cerrarEscenario);
  cablearMando(id('e-play'), accionPlay);
  cablearMando(id('e-prev'), anterior);
  cablearMando(id('e-next'), () => siguiente());
  cablearMando(id('e-shuffle'), alternarAleatorio);
  cablearMando(id('e-repeat'), ciclarRepetir);
  cablearMando(id('e-apuntar'), apuntarCancion);
  id('e-dormir').addEventListener('click', () => abrirMenuDormir(id('e-dormir')));
  arrastrable(id('e-seek'), (f) => buscar(f * (player.dur || 0)), () => (radio.activa ? 0 : player.dur));
  montarDirecto(id('e-seek'));
  id('e-letra').addEventListener('click', () => ponerModoLetra(!modoLetra));
  id('e-estrellas').addEventListener('click', (e) => {
    const b = e.target.closest('[data-star]');
    if (b) valorar(actual(), +b.dataset.star);
  });
  /* Un solo listener delegado para el escenario entero, puesto aquí y no en
   * `refrescarEscenario`: esa rehace el innerHTML de `#e-a` y `#e-al`, y un
   * listener colgado de esos nodos se perdería. El selector solo mira los
   * enlaces internos («#/»), de modo que el enlace externo de la Wikipedia
   * —que no empieza por «#/»— abre su pestaña sin cerrar el escenario. Y sin
   * `preventDefault`: la navegación por hash la hace el navegador. */
  $escenario.addEventListener('click', (e) => {
    if (e.target.closest('a[href^="#/"]')) { cerrarEscenario(); return; }
    /* La barra de directo del escenario comparte los botones con la de abajo
     * (mismo HTML puro, con prefijo e- para no duplicar ids): aquí se atienden
     * si el clic viene de este escenario. */
    if (e.target.closest('#e-ir-directo')) { irAlDirecto(); return; }
    if (e.target.closest('#e-reintentar')) ponerEmisora(radio.emisora, radio.lista);
  });
  letra.montar(id('e-letra-caja'));
}

export function abrirEscenario() {
  if (!actual() && !radio.activa) return;
  escenarioAbierto = true;
  $escenario.classList.add('abierto');
  // La barra de abajo sobra mientras esto está abierto: sus mandos están todos
  // aquí y más grandes. La clase pone --bar a 0 y la fila se colapsa sola.
  document.getElementById('app').classList.add('con-escenario');
  // Si la pista de ahora no tiene letra, se cae a portada: nunca se abre en un
  // "Sin letra" que no aporta nada.
  const t = actual();
  if (radio.activa) modoLetra = false;
  else if (modoLetra && t && letra.hayLetra(t.k) === false) modoLetra = false;
  ponerModoLetra(modoLetra);
  refrescarEscenario();
}

export function cerrarEscenario() {
  escenarioAbierto = false;
  $escenario.classList.remove('abierto');
  document.getElementById('app').classList.remove('con-escenario');
  letra.cerrar();
  refrescarBotonLetra();
  // Al salir, el ambiente vuelve a ser el de la página que hay debajo.
  window.dispatchEvent(new CustomEvent('gb-reambientar'));
}

export function escenarioEstaAbierto() { return escenarioAbierto; }

/* Puntero y teclado de la barra de directo. Pulsar o arrastrar enseña el
 * retraso bajo el dedo sin pedir red; soltar es lo que llama a `moverRetraso`.
 * Mientras `arrastrandoDirecto` esté en true, `refrescarRadioTiempo` no repinta
 * la posición: si no, el latido del motor devolvería el tirador al valor viejo
 * en mitad del gesto. `pointercancel` (una llamada, el gesto que se lleva el
 * sistema) deshace sin fijar retraso. Las flechas mueven 10 s, Inicio va a lo
 * más atrás disponible y Fin al directo. `stopPropagation` evita que el atajo
 * global de ←/→ mueva el retraso dos veces. */
function montarDirecto(el) {
  let arrastrando = false;
  const frac = (e) => {
    const r = el.getBoundingClientRect();
    return r.width ? Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) : 0;
  };
  const retrasoDe = (e) => Math.max(0, Math.min(radio.disponible || 0, (1 - frac(e)) * minutosDirecto() * 60));
  el.addEventListener('pointerdown', (e) => {
    if (!radio.activa) return;
    e.preventDefault();
    arrastrando = true;
    arrastrandoDirecto = true;
    el.classList.add('agarrando');
    try { el.setPointerCapture(e.pointerId); } catch { }
    pintarDirecto(retrasoDe(e));
  });
  el.addEventListener('pointermove', (e) => { if (arrastrando) pintarDirecto(retrasoDe(e)); });
  const soltar = (e) => {
    if (!arrastrando) return;
    arrastrando = false;
    arrastrandoDirecto = false;
    el.classList.remove('agarrando');
    try { el.releasePointerCapture(e.pointerId); } catch { }
  };
  el.addEventListener('pointerup', (e) => {
    if (!arrastrando) return;
    const destino = retrasoDe(e);
    soltar(e);
    moverRetraso(destino);
  });
  el.addEventListener('pointercancel', (e) => {
    if (!arrastrando) return;
    soltar(e);
    refrescarRadioTiempo();   // deshace: vuelve a pintar el retraso de verdad
  });
  el.addEventListener('keydown', (e) => {
    if (!radio.activa) return;
    let destino = null;
    if (e.key === 'ArrowLeft') destino = radio.retraso + PASO_RETRASO;
    else if (e.key === 'ArrowRight') destino = radio.retraso - PASO_RETRASO;
    else if (e.key === 'Home') destino = radio.disponible;
    else if (e.key === 'End') destino = 0;
    if (destino == null) return;
    e.preventDefault();
    e.stopPropagation();
    moverRetraso(destino);
  });
}

/* Menú emergente de la casa con el HTML del temporizador. Se coloca encima del
 * botón y se cierra al pulsar fuera o con Esc; los dos escuchadores se quitan
 * al cerrar para no dejarse nada colgado. */
function abrirMenuHtml(ancla, html, alPulsar) {
  const root = id('ctx-root');
  root.innerHTML = html;
  const menu = root.firstElementChild;
  if (!menu) return;
  const r = ancla.getBoundingClientRect();
  const m = menu.getBoundingClientRect();
  const vw = window.innerWidth, vh = window.innerHeight;
  const left = Math.min(Math.max(10, r.left), Math.max(10, vw - m.width - 10));
  let top = r.top - m.height - 8;
  if (top < 10) top = Math.min(r.bottom + 8, vh - m.height - 10);
  menu.style.left = left + 'px';
  menu.style.top = top + 'px';
  const fuera = (e) => {
    if (!menu.isConnected) { quitarEscuchas(); return; }
    if (!menu.contains(e.target)) cerrar();
  };
  const tecla = (e) => { if (e.key === 'Escape') { e.stopPropagation(); cerrar(); } };
  const pulsado = (e) => { if (e.target.closest('.menu-item')) { alPulsar(e); cerrar(); } };
  function quitarEscuchas() {
    document.removeEventListener('pointerdown', fuera, true);
    document.removeEventListener('keydown', tecla, true);
    menu.removeEventListener('click', pulsado);
  }
  function cerrar() { quitarEscuchas(); closeCtx(); }
  menu.addEventListener('click', pulsado);
  setTimeout(() => {
    document.addEventListener('pointerdown', fuera, true);
    document.addEventListener('keydown', tecla, true);
  }, 0);
}

// ------------------------------------------------------------------ podcast

/* El modo podcast comparte la barra con la música y la radio: `pl-podcast` pone
 * o quita `.modo-podcast` y repinta lo que cambia. La barra se pinta una sola
 * vez; aquí solo se tocan los nodos que existen siempre (el CSS enseña u oculta
 * cada uno). El escenario de pantalla completa no se toca en esta tanda. */
function refrescarPodcast() {
  const enPodcast = podcast.activa;
  $barra.classList.toggle('modo-podcast', enPodcast);
  if (enPodcast) {
    $barra.classList.remove('modo-radio');
    $barra.classList.remove('vacia');
    refrescarPodcastBarra();
    refrescarPodcastEstado();
    refrescarPodcastTiempo();
    if (temporizador.modo) reiniciarRelojDormir();
    return;
  }
  limpiarPodcastBarra();
  refrescarDormir();
  refrescarPista();
  refrescarEstado();
  refrescarTiempo();
  if (!escenarioAbierto) window.dispatchEvent(new CustomEvent('gb-reambientar'));
}

// La velocidad con coma y el signo ×: «1», «1,25×».
function fmtVelocidad(v) {
  return String(Number(v) || 1).replace('.', ',') + '×';
}

// El capítulo que suena ahora, como texto «Cap. 3: El fichaje», o ''.
function capituloActualTexto() {
  const caps = podcast.capitulos || [];
  if (!caps.length) return '';
  let idx = -1;
  caps.forEach((c, i) => { if ((Number(c.t) || 0) <= podcast.pos) idx = i; });
  if (idx < 0) return '';
  return texto('podcasts.capBarra', { n: idx + 1, titulo: caps[idx].titulo || '' });
}

// El título de anterior/siguiente: capítulo si lo hay, si no episodio de la cola.
function tituloVecinoPodcast(paso) {
  const caps = podcast.capitulos || [];
  let idx = -1;
  caps.forEach((c, i) => { if ((Number(c.t) || 0) <= podcast.pos) idx = i; });
  if (caps.length) {
    if (paso > 0 && idx + 1 < caps.length) return texto('podcasts.siguienteCapitulo');
    if (paso < 0 && idx > 0) return texto('podcasts.anteriorCapitulo');
  }
  return texto(paso > 0 ? 'podcasts.siguienteEpisodio' : 'podcasts.anteriorEpisodio');
}

function pintarMarcasCapitulos() {
  if (!n.marcas) return;
  const caps = podcast.capitulos || [];
  const dur = podcast.dur || 0;
  if (!caps.length || !dur) { n.marcas.innerHTML = ''; return; }
  n.marcas.innerHTML = caps
    .filter((c) => Number(c.t) > 0 && Number(c.t) < dur)
    .map((c) => `<i class="pod-marca" style="left: ${((Number(c.t) / dur) * 100).toFixed(3)}%"></i>`)
    .join('');
}

function refrescarPodcastBarra() {
  const ep = podcast.episodio;
  if (!ep) return;
  $barra.classList.remove('vacia');
  const url = ep.imagen || (podcast.podcastId ? urlPortada(podcast.podcastId) : '');
  if (url) {
    n.arte.hidden = false;
    n.arte.classList.remove('oscuro');
    if (n.arte.dataset.u !== url) { n.arte.dataset.u = url; n.arte.src = url; }
  } else {
    n.arte.hidden = true;
    n.arte.removeAttribute('src'); n.arte.removeAttribute('data-u');
  }
  n.mono.hidden = true; n.mono.innerHTML = '';
  n.t.innerHTML = `<a href="#/podcasts/episodio/${encodeURIComponent(ep.id)}">${esc(ep.titulo || '')}</a>`;
  const pod = podcast.podcastTitulo
    ? `<a href="#/podcasts/${encodeURIComponent(podcast.podcastId)}">${esc(podcast.podcastTitulo)}</a>` : '';
  const cap = capituloActualTexto();
  n.a.innerHTML = pod + (cap ? `<span class="pod-cap-barra"> · ${esc(cap)}</span>` : '');
  n.prev.title = tituloVecinoPodcast(-1); n.prevM.title = n.prev.title;
  n.next.title = tituloVecinoPodcast(1); n.nextM.title = n.next.title;
  n.vel.textContent = fmtVelocidad(podcast.velocidad);
  n.vel.classList.toggle('on', Number(podcast.velocidad) !== 1);
  n.vel.setAttribute('aria-label', texto('podcasts.velocidadAria', { v: fmtVelocidad(podcast.velocidad) }));
  n.realce.setAttribute('aria-pressed', podcast.realce ? 'true' : 'false');
  pintarMarcasCapitulos();
  document.title = ep.titulo || 'lauds';
}

function refrescarPodcastEstado() {
  const sonando = podcast.sonando;
  const html = sonando ? I.pause : `<span class="ico-play">${I.play}</span>`;
  n.play.innerHTML = html;
  n.play.title = sonando ? texto('player.pausa') : texto('vista.reproducir');
  n.playM.innerHTML = html;
  n.playM.title = n.play.title;
  n.prev.disabled = false; n.next.disabled = false;
  n.prevM.disabled = false; n.nextM.disabled = false;
  const v = player.silencio ? 0 : player.volumen;
  n.vol.innerHTML = v === 0 ? I.volMute : v < 0.5 ? I.volLow : I.vol;
  n.volfill.style.width = (v * 100) + '%';
  n.volknob.style.left = (v * 100) + '%';
  n.cola.classList.remove('on');
  refrescarDormir();
}

function refrescarPodcastTiempo() {
  const d = podcast.dur || 0;
  const t = podcast.pos || 0;
  const p = d ? Math.min(1, t / d) : 0;
  n.fill.style.width = (p * 100) + '%';
  n.knob.style.left = (p * 100) + '%';
  n.prog.style.width = (p * 100) + '%';
  n.t1.textContent = fmtReloj(t * 1000);
  n.t2.textContent = '−' + fmtReloj(Math.max(0, d - t) * 1000);
  n.seek.setAttribute('role', 'slider');
  n.seek.setAttribute('tabindex', '0');
  n.seek.setAttribute('aria-label', texto('podcasts.posicionEpisodio'));
  n.seek.setAttribute('aria-valuemin', '0');
  n.seek.setAttribute('aria-valuemax', String(Math.round(d)));
  n.seek.setAttribute('aria-valuenow', String(Math.round(t)));
  n.seek.setAttribute('aria-valuetext', texto('podcasts.posicionTexto', {
    actual: fmtReloj(t * 1000), total: d ? fmtReloj(d * 1000) : '0:00',
  }));
  pintarMarcasCapitulos();
}

function limpiarPodcastBarra() {
  if (n.marcas) n.marcas.innerHTML = '';
  n.vel.classList.remove('on');
  n.realce.setAttribute('aria-pressed', 'false');
  n.disp.style.left = '';
  n.fill.style.left = ''; n.fill.style.width = '';
  n.knob.style.left = '';
  n.burbuja.textContent = '';
  n.seek.classList.remove('agarrando');
  for (const a of ['role', 'tabindex', 'aria-label', 'aria-valuemin', 'aria-valuemax', 'aria-valuenow', 'aria-valuetext']) {
    n.seek.removeAttribute(a);
  }
}

// El menú de velocidad: los siete valores, con marca en el actual.
function menuVelocidadHtml() {
  const actual = Number(podcast.velocidad) || 1;
  const filas = VELOCIDADES.map((v) => {
    const puesto = Math.abs(v - actual) < 0.001;
    return `<button class="menu-item" data-vel="${v}"><span>${fmtVelocidad(v)}</span>${puesto ? I.check : ''}</button>`;
  });
  return `<div class="menu"><div class="menu-label">${esc(texto('podcasts.velocidadMenu'))}</div>${filas.join('')}<div class="mi-sub">${esc(texto('podcasts.velocidadParaPodcast'))}</div></div>`;
}

function abrirMenuVelocidad(ancla) {
  abrirMenuHtml(ancla, menuVelocidadHtml(), (e) => {
    const b = e.target.closest('[data-vel]');
    if (b) ponerVelocidad(Number(b.dataset.vel));
  });
}

/* La cola del podcast en el panel: el episodio en curso y los siguientes de la
 * cola del servidor, con la ficha de su podcast para los títulos. */
async function alternarColaPodcast() {
  colaAbierta = !colaAbierta;
  $panel.classList.toggle('abierto', colaAbierta);
  n.cola.classList.toggle('on', colaAbierta);
  if (!colaAbierta) return;
  pintarColaPodcast();
}

async function pintarColaPodcast() {
  const cola = podcast.cola || [];
  const pod = podcast.podcastId;
  $panel.innerHTML = `
    <div class="panel-cab">
      <div class="panel-h">${texto('podcasts.colaLabel')}</div>
      <button class="icono-btn" id="p-cerrar" title="${texto('player.cerrar')}">${I.x}</button>
    </div>
    <div class="panel-cuerpo" id="p-cuerpo">
      <div class="nada" style="padding:34px 20px">${I.cola}<div>${texto('podcasts.cargando')}</div></div>
    </div>`;
  id('p-cerrar').addEventListener('click', alternarColaPodcast);
  if (!pod || !cola.length) return;
  let eps;
  try { eps = await podcastApi.episodios(pod); } catch { return; }
  if (!colaAbierta || !podcast.activa) return;
  const porId = new Map((Array.isArray(eps) ? eps : []).map((e) => [e.id, e]));
  const actual = podcast.episodio;
  if (actual) porId.set(actual.id, actual);
  const cuerpo = id('p-cuerpo');
  if (!cuerpo) return;
  cuerpo.innerHTML = cola.map((eid) => {
    const e = porId.get(eid);
    if (!e) return '';
    const suena = actual && actual.id === eid;
    const arte = e.imagen || (pod ? urlPortada(pod) : '');
    return `<div class="pista pod-ep con-arte${suena ? ' suena' : ''}" data-eid="${esc(eid)}">
      <span class="pista-arte">${arte ? `<img src="${esc(arte)}" alt="" loading="lazy">` : ''}</span>
      <span class="pod-ep-t">${esc(e.titulo || '')}</span>
    </div>`;
  }).join('') || `<div class="nada" style="padding:34px 20px">${I.cola}<div>${texto('podcasts.colaVacia')}</div></div>`;
  cuerpo.querySelectorAll('[data-eid]').forEach((el) => el.addEventListener('click', () => {
    if (!podcast.activa) return;
    if (podcast.episodio && podcast.episodio.id === el.dataset.eid) return;
    ponerEpisodio(el.dataset.eid, { cola: podcast.cola });
  }));
}

function refrescarEscenario() {
  if (!escenarioAbierto) return;
  if (radio.activa) { refrescarRadioEscenario(); return; }
  const t = actual();
  if (!t) { limpiarEscenarioMusica(); return; }
  const arte = id('e-arte');
  const url = t.th ? imgUrl(t.th, 900) : '';
  if (url && arte.dataset.u !== url) { arte.dataset.u = url; arte.src = url; }
  else if (!url) { arte.removeAttribute('src'); arte.removeAttribute('data-u'); }
  id('e-t').textContent = t.t;
  const nomArt = artistLabel(t);
  const enlArt = t.ak ? `<a href="#/artista/${t.ak}">${esc(nomArt)}</a>` : esc(nomArt);
  id('e-a').innerHTML = `<span class="escenario-a-nombre">${enlArt}</span>${enlaceWikipedia(nomArt)}`;
  id('e-al').innerHTML = t.bk
    ? `<a href="#/album/${t.bk}">${esc(t.b || '')}</a>${t.y ? ` — <span class="num">${t.y}</span>` : ''}`
    : esc(t.b || '');
  pintarEstrellas(t);
  id('e-t2').textContent = fmtReloj(t.d);
  id('e-tec').textContent = formatoDetalle(t);
  // y en cuanto llegue el dato real de Plex, se afina
  api.tec(t.k).then(tec => {
    const a = actual();
    if (tec && a && a.k === t.k && id('e-tec')) id('e-tec').textContent = formatoDetalle(t, tec);
  }).catch(() => { });
  id('e-play').innerHTML = player.sonando ? I.pause : `<span class="ico-play">${I.play}</span>`;
  id('e-play').title = player.sonando ? texto('player.pausa') : texto('vista.reproducir');
  id('e-shuffle').classList.toggle('on', player.aleatorio);
  id('e-repeat').classList.toggle('on', player.repetir !== 'no');
  id('e-repeat').innerHTML = player.repetir === 'una' ? I.repeat1 : I.repeat;

  // El fondo del escenario lo tiñe el disco que suena.
  const al = state.albumByKey.get(t.bk);
  const c = coloresDe(al) || coloresDe(state.artistByKey.get(t.ak));
  const raiz = document.documentElement;
  if (c) {
    raiz.style.setProperty('--art-1', c[0]); raiz.style.setProperty('--art-2', c[1]);
    raiz.style.setProperty('--art-3', c[2]); raiz.style.setProperty('--art-4', c[3]);
  }
}

// -------------------------------------------------------------------- radio

/* El modo radio comparte la barra y el escenario de la música: `pl-radio` pone
 * o quita `.modo-radio` en los dos y repinta lo que cambia. La barra se sigue
 * pintando una vez; aquí solo se tocan los nodos que existen siempre (el CSS se
 * encarga de enseñar u ocultar cada uno). */
const MINUTOS_DIRECTO_DEFECTO = 30;

// Los minutos de pausa en directo del ajuste (30 si todavía no se han leído).
function minutosDirecto() {
  const a = ajustesAhora();
  const min = a && a.radioMinutosDirecto != null ? Number(a.radioMinutosDirecto) : MINUTOS_DIRECTO_DEFECTO;
  return min > 0 ? min : MINUTOS_DIRECTO_DEFECTO;
}

function refrescarRadio() {
  const enRadio = radio.activa;
  $barra.classList.toggle('modo-radio', enRadio);
  $escenario.classList.toggle('modo-radio', enRadio);
  if (enRadio) {
    refrescarRadioBarra();
    refrescarRadioEstado();
    if (escenarioAbierto) refrescarRadioEscenario();
    return;
  }
  limpiarRadioBarra();
  limpiarRadioEscenario();
  refrescarDormir();
  refrescarPista();
  refrescarEstado();
  refrescarTiempo();
  /* El tinte del escenario era de la emisora. Con el escenario abierto, el
   * disco que suena acaba de teñirlo y `gb-reambientar` (que tiñe según la ruta
   * que hay debajo) lo pisaría: se deja para cuando se cierre. */
  if (!escenarioAbierto) window.dispatchEvent(new CustomEvent('gb-reambientar'));
}

function limpiarRadioBarra() {
  $barra.classList.remove('caida');
  n.arte.hidden = false;
  n.arte.classList.remove('oscuro');
  n.arte.removeAttribute('data-u');
  n.mono.hidden = true; n.mono.innerHTML = '';
  n.tengo.innerHTML = '';
  n.apuntar.innerHTML = '';
  n.directo.innerHTML = '';
  /* La barra de directo movió el relleno y el tirador: sin devolverlos, la
   * música pintaba su avance a partir del `left` de la radio y se salía. */
  n.disp.style.left = '';
  n.fill.style.left = ''; n.fill.style.width = '';
  n.knob.style.left = '';
  n.burbuja.textContent = '';
  n.seek.classList.remove('agarrando');
  for (const a of ['role', 'tabindex', 'aria-label', 'aria-valuemin', 'aria-valuemax', 'aria-valuenow', 'aria-valuetext']) {
    n.seek.removeAttribute(a);
  }
}

function limpiarRadioEscenario() {
  const k = id('e-kicker'); if (k) k.textContent = texto('player.sonandoAhora');
  const arte = id('e-arte'); if (arte) { arte.hidden = false; arte.classList.remove('oscuro'); }
  const mono = id('e-mono'); if (mono) { mono.hidden = true; mono.innerHTML = ''; }
  const u = id('e-ultimos'); if (u) { u.innerHTML = ''; u.hidden = true; }
  const ap = id('e-apuntar'); if (ap) { ap.hidden = true; ap.setAttribute('aria-pressed', 'false'); ap.innerHTML = I.marcador; }
  const sh = id('e-shuffle'); if (sh) sh.hidden = false;
  const rp = id('e-repeat'); if (rp) rp.hidden = false;
  const disp = id('e-disp'); if (disp) disp.style.left = '';
  const fill = id('e-fill'); if (fill) { fill.style.left = ''; fill.style.width = ''; }
  const bur = id('e-burbuja'); if (bur) bur.textContent = '';
  const seek = id('e-seek');
  if (seek) {
    for (const a of ['role', 'tabindex', 'aria-label', 'aria-valuemin', 'aria-valuemax', 'aria-valuenow', 'aria-valuetext']) seek.removeAttribute(a);
  }
}

/* El escenario al volver a música cuando NO hay pista que enseñar: además de
 * deshacer lo de la radio (clases, estilos, aria, títulos y controles), se
 * vacían la ficha y los créditos para que no quede la emisora de recuerdo. */
function limpiarEscenarioMusica() {
  limpiarRadioEscenario();
  const t = id('e-t'); if (t) t.textContent = '—';
  const a = id('e-a'); if (a) a.innerHTML = '';
  const al = id('e-al'); if (al) al.innerHTML = '';
  const tec = id('e-tec'); if (tec) tec.textContent = '';
  const est = id('e-estrellas'); if (est) est.innerHTML = '';
  const t1 = id('e-t1'); if (t1) t1.textContent = '0:00';
  const t2 = id('e-t2'); if (t2) t2.textContent = '0:00';
  const play = id('e-play');
  if (play) { escribirSiCambia(play, `<span class="ico-play">${I.play}</span>`); play.title = texto('vista.reproducir'); }
  const arte = id('e-arte');
  if (arte) { arte.hidden = true; arte.removeAttribute('src'); arte.removeAttribute('data-u'); }
}

// La línea 2 de la barra en radio: estado de conexión y, si toca, el temporizador.
function vivoHtml(segundos = retrasoEfectivo()) {
  let contenido = '';
  let clase = 'radio-vivo';
  const retraso = Math.max(0, Number(segundos) || 0);
  const pausada = !radio.sonando && radio.conexion === 'parada';
  if (radio.conexion === 'conectando') contenido = esc(texto('radio.conectando'));
  else if (radio.conexion === 'reconectando') contenido = esc(texto('radio.reconectando'));
  else if (radio.conexion === 'caida') contenido = esc(texto('radio.caida'));
  else if (!pausada && retraso < UMBRAL_DIRECTO) clase += ' en-directo-mini';
  else contenido = esc(fmtRetraso(retraso));
  if (temporizador.modo) {
    const resto = temporizador.modo === 'fin' ? texto('player.dormirFinCorto') : textoCuenta(temporizador.fin - Date.now());
    contenido += `${contenido ? ' · ' : ''}${I.luna}<span class="num">${esc(resto)}</span>`;
  }
  return `<span class="${clase}">${contenido}</span>`;
}

/* El estado del directo y la línea 2 de la barra. No basta con repintarlos en
 * `pl-radio`: en pausa la cifra crece cada segundo y `pl-tiempo` llega a menudo,
 * así que esto se llama también desde `refrescarRadioTiempo`. El HTML solo se
 * pisa si cambia (no perder foco ni clics). */
function refrescarDirectoBarra(retraso, l) {
  const pausada = !radio.sonando && radio.conexion === 'parada';
  escribirSiCambia(n.directo, estadoConexionHtml({ conexion: radio.conexion, retraso, pausada }));
  const em = radio.emisora;
  const lineas = l || lineasTitulo({ titulo: radio.titulo, nombre: em ? em.nombre || '' : '' });
  const nuevo = vivoHtml(retraso) + lineas.a;
  if (n.a.innerHTML !== nuevo) n.a.innerHTML = nuevo;
}

function estaApuntado() {
  return apuntadoTitulo !== '' && apuntadoTitulo === radio.titulo;
}

function refrescarRadioBarra() {
  const em = radio.emisora;
  if (!em) return;
  $barra.classList.remove('vacia');
  const url = urlLogo(em);
  if (url) {
    n.arte.hidden = false;
    n.arte.classList.remove('oscuro');
    if (n.arte.dataset.u !== url) { n.arte.dataset.u = url; n.arte.src = url; }
    n.mono.hidden = true; n.mono.innerHTML = '';
  } else {
    n.arte.hidden = true;
    n.arte.removeAttribute('src'); n.arte.removeAttribute('data-u');
    n.mono.hidden = false;
    n.mono.innerHTML = monogramaHtml(em.nombre || '');
  }
  $barra.classList.toggle('caida', radio.conexion === 'caida');
  const l = lineasTitulo({ titulo: radio.titulo, nombre: em.nombre || '' });
  n.t.innerHTML = l.t;
  const retraso = retrasoEfectivo();
  refrescarDirectoBarra(retraso, l);
  const pista = pistaRadioActual();
  n.tengo.innerHTML = pista
    ? laTengoHtml({ album: pista.b || '', artista: artistLabel(pista), claveAlbum: pista.bk || '' })
    : '';
  /* Apuntar se reescribe solo si cambia: `pl-radio` llega cada pocos segundos y
   * recrear el botón le quita el foco al que lo tenía o se come un clic. */
  escribirSiCambia(n.apuntar, botonApuntarHtml({ apuntado: estaApuntado(), hayTitulo: !!radio.titulo }));
  if (!arrastrandoDirecto) refrescarBarraDirecto(retraso);
  refrescarDormir();
  document.title = radio.titulo || em.nombre || 'lauds';
}

function refrescarBarraDirecto(segundos) {
  const p = posicionesBarraDirecto({ minutos: minutosDirecto(), disponible: radio.disponible, retraso: segundos });
  const pct = (x) => Number(x).toFixed(3) + '%';
  n.disp.style.left = pct(p.inicio);
  n.fill.style.left = pct(p.relleno.left);
  n.fill.style.width = pct(p.relleno.width);
  n.knob.style.left = pct(p.marcador);
  n.burbuja.textContent = fmtRetraso(segundos);
  const min = Math.round(minutosDirecto() * 60);
  const seg = Math.max(0, Math.round(Number(segundos) || 0));
  n.seek.setAttribute('role', 'slider');
  n.seek.setAttribute('tabindex', '0');
  n.seek.setAttribute('aria-label', texto('radio.posicion'));
  n.seek.setAttribute('aria-valuemin', `-${min}`);
  n.seek.setAttribute('aria-valuemax', '0');
  n.seek.setAttribute('aria-valuenow', String(-seg));
  n.seek.setAttribute('aria-valuetext', retrasoHablado(seg));
}

/* Barra de directo del escenario: mismo cálculo, pero sobre sus nodos. El
 * tirador viaja dentro de `#e-fill`, así que basta con mover el relleno. */
function refrescarEscenarioDirecto(segundos) {
  if (!escenarioAbierto) return;
  const p = posicionesBarraDirecto({ minutos: minutosDirecto(), disponible: radio.disponible, retraso: segundos });
  const pct = (x) => Number(x).toFixed(3) + '%';
  const disp = id('e-disp'); if (disp) disp.style.left = pct(p.inicio);
  const fill = id('e-fill'); if (fill) { fill.style.left = pct(p.relleno.left); fill.style.width = pct(p.relleno.width); }
  const bur = id('e-burbuja'); if (bur) bur.textContent = fmtRetraso(segundos);
  const t1 = id('e-t1'); if (t1) t1.textContent = fmtRetraso(radio.disponible);
  const t2 = id('e-t2');
  if (t2) {
    const pausada = !radio.sonando && radio.conexion === 'parada';
    escribirSiCambia(t2, estadoConexionHtml({ conexion: radio.conexion, retraso: segundos, prefijo: 'e', pausada }));
  }
  const seek = id('e-seek');
  if (seek) {
    const min = Math.round(minutosDirecto() * 60);
    const seg = Math.max(0, Math.round(Number(segundos) || 0));
    seek.setAttribute('role', 'slider');
    seek.setAttribute('tabindex', '0');
    seek.setAttribute('aria-label', texto('radio.posicion'));
    seek.setAttribute('aria-valuemin', `-${min}`);
    seek.setAttribute('aria-valuemax', '0');
    seek.setAttribute('aria-valuenow', String(-seg));
    seek.setAttribute('aria-valuetext', retrasoHablado(seg));
  }
}

// Mientras se arrastra, las dos barras enseñan el retraso que se pediría.
function pintarDirecto(segundos) {
  refrescarBarraDirecto(segundos);
  refrescarEscenarioDirecto(segundos);
}

function volumenEmisora() {
  return volumenDeEmisora(radio.emisora);
}

function accionPlay() {
  // Con la emisora caída, el play reintenta en vez de pausar.
  if (radio.activa && radio.conexion === 'caida') { ponerEmisora(radio.emisora, radio.lista); return; }
  alternar();
}

/* El play de radio, en un solo sitio: la barra (b-play, b-play-m) y el
 * escenario (e-play) llevan el mismo HTML y el mismo título. Al conectar, el
 * anillo de giro; caída, el reintento; si no, pausa o reproducir. */
function htmlPlayRadio() {
  if (radio.conexion === 'caida') return { html: I.refrescar, titulo: texto('radio.reintentar') };
  if (radio.conexion === 'conectando' || radio.conexion === 'reconectando') {
    return {
      html: '<span class="giro"></span>',
      titulo: texto(radio.conexion === 'reconectando' ? 'radio.reconectando' : 'radio.conectando'),
    };
  }
  return {
    html: radio.sonando ? I.pause : `<span class="ico-play">${I.play}</span>`,
    titulo: radio.sonando ? texto('player.pausa') : texto('vista.reproducir'),
  };
}

function refrescarRadioEstado() {
  const { html, titulo } = htmlPlayRadio();
  escribirSiCambia(n.play, html); n.play.title = titulo;
  escribirSiCambia(n.playM, html); n.playM.title = titulo;
  /* El play del escenario solo se pintaba en la rama de música: en radio se
   * quedaba con el icono viejo, sin giro y sin «reintentar». */
  const ePlay = id('e-play');
  if (ePlay) { escribirSiCambia(ePlay, html); ePlay.title = titulo; }
  const hayLista = !!(radio.lista && radio.lista.length);
  n.prev.disabled = !hayLista; n.next.disabled = !hayLista;
  n.prevM.disabled = !hayLista; n.nextM.disabled = !hayLista;
  n.prev.title = texto('radio.emisoraAnterior'); n.prevM.title = n.prev.title;
  n.next.title = texto('radio.emisoraSiguiente'); n.nextM.title = n.next.title;
  const v = player.silencio ? 0 : volumenEmisora();
  n.vol.innerHTML = v === 0 ? I.volMute : v < 0.5 ? I.volLow : I.vol;
  n.volfill.style.width = (v * 100) + '%';
  n.volknob.style.left = (v * 100) + '%';
  n.cola.classList.remove('on');
  refrescarDormir();
  if (escenarioAbierto) refrescarRadioEscenario();
}

function refrescarRadioTiempo() {
  /* Mientras el dedo arrastra la barra de directo, el latido del motor no
   * repinta la posición: pisaría lo que se está pidiendo. */
  if (arrastrandoDirecto) return;
  const retraso = retrasoEfectivo();
  refrescarBarraDirecto(retraso);
  n.t1.textContent = fmtEscuchado(tiempoEscuchado());
  refrescarEscenarioDirecto(retraso);
  refrescarDirectoBarra(retraso);
}

function refrescarRadioEscenario() {
  const em = radio.emisora;
  if (!escenarioAbierto || !em) return;
  const k = id('e-kicker'); if (k) k.textContent = texto('nav.radio');
  const arte = id('e-arte');
  const mono = id('e-mono');
  const url = urlLogo(em);
  if (arte && mono) {
    if (url) {
      arte.hidden = false; arte.classList.remove('oscuro');
      if (arte.dataset.u !== url) { arte.dataset.u = url; arte.src = url; }
      mono.hidden = true; mono.innerHTML = '';
    } else {
      arte.hidden = true; arte.removeAttribute('src'); arte.removeAttribute('data-u');
      mono.hidden = false; mono.innerHTML = monogramaHtml(em.nombre || '');
    }
  }
  id('e-t').textContent = radio.titulo || em.nombre || '';
  const pista = pistaRadioActual();
  const enlace = `<span class="escenario-a-nombre"><a href="#/radio">${esc(em.nombre || '')}</a></span>`;
  id('e-a').innerHTML = enlace + (pista
    ? laTengoHtml({ album: pista.b || '', artista: artistLabel(pista), claveAlbum: pista.bk || '', id: 'e-tengo' })
    : '');
  id('e-estrellas').innerHTML = '';
  id('e-al').textContent = [em.nombre, em.pais].filter(Boolean).join(' · ');
  const kbps = radio.bitrate || em.bitrate;
  id('e-tec').textContent = [radio.codec || em.codec, kbps ? `${kbps} kbps` : '', em.hls ? 'HLS' : ''].filter(Boolean).join(' · ');
  pintarUltimos();
  const ap = id('e-apuntar');
  if (ap) {
    ap.hidden = false;
    ap.setAttribute('aria-pressed', estaApuntado() ? 'true' : 'false');
    ap.innerHTML = estaApuntado() ? I.marcadorLleno : I.marcador;
  }
  const sh = id('e-shuffle'); if (sh) sh.hidden = true;
  const rp = id('e-repeat'); if (rp) rp.hidden = true;
  const { html, titulo } = htmlPlayRadio();
  const ePlay = id('e-play');
  if (ePlay) { escribirSiCambia(ePlay, html); ePlay.title = titulo; }
  pintarAmbienteRadio(em);
  if (!arrastrandoDirecto) refrescarEscenarioDirecto(retrasoEfectivo());
}

function pintarUltimos() {
  const u = id('e-ultimos');
  if (!u) return;
  const lista = (radio.ultimos || []).slice(0, 5);
  u.innerHTML = lista.map((x) => `<li><span class="num">${esc(horaDe(x.h))}</span><span>${esc(x.t || '')}</span></li>`).join('');
  u.hidden = !u.innerHTML;
}

function horaDe(unixSegundos) {
  const d = new Date((Number(unixSegundos) || 0) * 1000);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/* Tinte del escenario en radio: con logo, el color dominante que calculó el
 * servidor; sin él, el matiz del monograma. Se escribe en `--art-1..4`, el
 * mismo mecanismo con el que se tiñe con el disco. */
function pintarAmbienteRadio(em) {
  const raiz = document.documentElement;
  const pal = paletaRadio(em);
  raiz.style.setProperty('--art-1', pal[0]);
  raiz.style.setProperty('--art-2', pal[1]);
  raiz.style.setProperty('--art-3', pal[2]);
  raiz.style.setProperty('--art-4', pal[3]);
}

function paletaRadio(em) {
  const c = em && em.color;
  if (c && /^#[0-9a-fA-F]{6}$/.test(c)) {
    return [c, mezcla(c, '#2c2836', 0.3), mezcla(c, '#1e2433', 0.5), mezcla(c, '#332c3a', 0.6)];
  }
  const h = matiz(em ? em.nombre : '');
  return [`hsl(${h} 38% 34%)`, `hsl(${h + 24} 32% 28%)`, `hsl(${h - 24} 30% 24%)`, `hsl(${h} 26% 30%)`];
}

function mezcla(a, b, t) {
  const pa = hexARgb(a), pb = hexARgb(b);
  const m = pa.map((x, i) => Math.round(x + (pb[i] - x) * t));
  return '#' + m.map((x) => x.toString(16).padStart(2, '0')).join('');
}

function hexARgb(hex) {
  const h = hex.replace('#', '');
  return [parseInt(h.slice(0, 2), 16), parseInt(h.slice(2, 4), 16), parseInt(h.slice(4, 6), 16)];
}

function pistaRadioActual() {
  if (!radio.titulo) return null;
  if (buscadorRadioDe !== state.tracks) {
    buscadorRadio = crearBuscador(state.tracks);
    buscadorRadioDe = state.tracks;
  }
  return buscadorRadio ? buscadorRadio.buscar(radio.titulo) : null;
}

async function apuntarCancion() {
  const em = radio.emisora;
  if (!em || !radio.titulo) return;
  let r;
  try { r = await radioApi.apuntar({ emisora: em.id, nombre: em.nombre || '', titulo: radio.titulo }); }
  catch (err) { toast(err.message, { error: true }); return; }
  apuntadoTitulo = radio.titulo;
  refrescarRadioBarra();
  if (escenarioAbierto) refrescarRadioEscenario();
  if (r && r.repetido) toast(texto('radio.avisoYaApuntada'));
  else toast(texto('radio.avisoApuntada'), {
    actionLabel: texto('radio.avisoVerLista'),
    onAction: () => { location.hash = '#/radio/deseos'; },
  });
}

function abrirMenuDormir(ancla) {
  const html = menuTemporizadorHtml({
    minutos: temporizador.modo === 'minutos' ? dormirMin : null,
    modo: temporizador.modo,
    fin: temporizador.fin,
    ahora: Date.now(),
    finClave: podcast.activa ? 'podcasts.dormirFin' : 'player.dormirFin',
  });
  abrirMenuHtml(ancla, html, (e) => {
    const b = e.target.closest('[data-dormir]');
    if (!b) return;
    const v = b.dataset.dormir;
    if (Number(v) > 0) { ponerTemporizador(Number(v)); dormirMin = Number(v); }
    else if (v === 'fin') { ponerTemporizador('fin'); dormirMin = null; }
    else { ponerTemporizador(null); dormirMin = null; }
  });
}

function refrescarDormir() {
  const activo = !!temporizador.modo;
  const cuenta = temporizador.modo === 'fin'
    ? texto('player.dormirFinCorto')
    : temporizador.modo === 'minutos' ? textoCuenta(temporizador.fin - Date.now()) : '';
  const rotulo = temporizador.modo === 'minutos'
    ? texto('player.dormirQueda', { min: Math.max(0, Math.ceil((temporizador.fin - Date.now()) / 60000)) })
    : texto('player.dormir');
  for (const el of [n.dormir, id('e-dormir')]) {
    if (!el) continue;
    el.classList.toggle('on', activo);
    const c = el.querySelector('.dormir-cuenta');
    if (c) c.textContent = cuenta;
    el.title = rotulo;
    el.setAttribute('aria-label', rotulo);
  }
}

function reiniciarRelojDormir() {
  clearInterval(relojDormir); relojDormir = 0;
  if (temporizador.modo) relojDormir = setInterval(refrescarDormir, 1000);
}
