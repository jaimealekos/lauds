/* La letra.
 *
 * Vive dentro del escenario como un modo más, no como pantalla aparte: hereda
 * el fondo teñido por el disco, el transporte y la gestión de Esc.
 *
 * El coste por fotograma es lo único que importa aquí, porque esto corre a la
 * vez que suena la música: cada latido del reloj hace UNA comparación —¿ya toca
 * la línea siguiente?— y solo cuando toca se tocan dos nodos, el que sale y el
 * que entra. Nada de recorrer la letra entera sesenta veces por segundo. La
 * primera línea al abrir o tras un salto sí se busca, pero por bisección.
 *
 * El desplazamiento lo conduce este módulo y no `scroll-behavior: smooth`,
 * porque hace falta mandar sobre la curva y poder saltar en seco cuando el
 * salto es largo: perseguir media canción con scroll suave marea.
 */

import { api, imgUrl } from './api.js';
import { player, actual, buscar } from './engine.js';
import { state, on, artistLabel } from './store.js';
import { I } from './icons.js';
import { esc } from './fmt.js';
import { texto, idiomaActual } from './idiomas.js';
import {
  idiomasDestino, nombreIdioma, mismoIdioma, destinoGuardado, guardarDestino, lineasDeLetra,
} from './letra-traduccion.js';

const ANCLA = 0.38;          // dónde se fija la línea activa dentro del visor
const ANCLA_MOVIL = 0.34;
const HUECO_MIN = 7;         // segundos de silencio que ya son un interludio
const REANUDAR = 4000;       // tras tocar el scroll a mano

let $caja = null;            // el contenedor .letra
let datos = null;            // respuesta de la API para la pista actual
let claveDatos = null;       // ratingKey de esos datos
let filas = [];              // nodos de línea, en orden
let idxActivo = -1;
let siguienteT = Infinity;   // cuándo toca cambiar de línea: la única cuenta por frame
let siguiendo = true;        // ¿el scroll persigue a la línea activa?
let temporizadorReanudar = 0;
let animScroll = 0;
let despierto = null;        // wakeLock
const cache = new Map();     // ratingKey -> respuesta
const cacheTrad = new Map(); // ratingKey|destino -> respuesta de /traduccion
let trad = null;             // estado de la traducción de la letra pintada
let traduccionApagada = false; // 403: no se vuelve a pedir hasta recargar

const menosMovimiento = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const esMovil = () => innerWidth <= 900;

// ------------------------------------------------------------------ datos

/* Se pide al empezar cada pista, aunque la letra no esté abierta: así el botón
 * sabe si hay o no antes de que a nadie se le ocurra pulsarlo, y abrirla es
 * instantáneo. El servidor cachea, así que repetir no cuesta. */
export async function precargar(k) {
  if (!k || cache.has(k)) return cache.get(k);
  try {
    const d = await api.lyrics(k);
    cache.set(k, d);
    emitirDisponible();
    return d;
  } catch {
    return null;                    // un fallo de red no marca "no hay letra"
  }
}

export function hayLetra(k) {
  const d = cache.get(k);
  return d ? !!d.hay : null;        // null = todavía no se sabe
}

function emitirDisponible() {
  window.dispatchEvent(new CustomEvent('gb-letra-estado'));
}

// ------------------------------------------------------------------ pintado

export function montar(caja) {
  $caja = caja;
  $caja.addEventListener('click', alPulsar);
  $caja.addEventListener('wheel', aMano, { passive: true });
  $caja.addEventListener('touchmove', aMano, { passive: true });
}

export async function abrir(k) {
  if (!$caja) return;
  const pista = actual();
  const clave = k || (pista && pista.k);
  if (!clave) { pintarNada(); return; }

  if (claveDatos !== clave) {
    claveDatos = clave;
    datos = cache.get(clave) || null;
    if (!datos) {
      pintarCargando();
      datos = await precargar(clave);
      if (claveDatos !== clave) return;      // cambió de pista mientras tanto
      if (!datos) { pintarError(clave); return; }
    }
  }
  pintar();
  pedirPantallaDespierta();
}

export function cerrar() {
  soltarPantalla();
  cancelAnimationFrame(animScroll);
  trad = null;
}

/* Al cambiar de pista, la letra vieja se va aunque la nueva aún no haya
 * llegado: no se puede estar leyendo la anterior con la música nueva. */
export function alCambiarPista() {
  claveDatos = null; datos = null; filas = []; idxActivo = -1; siguienteT = Infinity;
  siguiendo = true;
  trad = null;
  if (!$caja || !visible()) return;
  $caja.classList.add('saliendo');
  setTimeout(() => { $caja.classList.remove('saliendo'); abrir(); }, menosMovimiento() ? 0 : 160);
}

function visible() {
  return $caja && $caja.offsetParent !== null;
}

function pintarCargando() {
  // El spinner solo si de verdad tarda: por debajo de 300 ms sería un parpadeo.
  $caja.className = 'letra';
  $caja.innerHTML = `<div class="nada" style="opacity:0"><span class="giro"></span><div>${texto('letra.buscando')}</div></div>`;
  const n = $caja.firstElementChild;
  setTimeout(() => { if (n.isConnected) n.style.opacity = '1'; }, 300);
}

function pintarNada() {
  $caja.className = 'letra';
  $caja.innerHTML = `<div class="nada">${I.letra}
    <div><b>${texto('letra.sinLetra')}</b>${texto('letra.sinLetraDetalle')}</div>
    <div class="pista-menor">${texto('letra.sinLetraAyuda')}</div></div>`;
}

function pintarError(clave) {
  $caja.className = 'letra';
  $caja.innerHTML = `<div class="nada">${I.letra}
    <div>${texto('letra.errorCarga')}</div>
    <button class="accion" data-reintentar="1">${texto('boot.reintentar')}</button></div>`;
  $caja.querySelector('[data-reintentar]').addEventListener('click', () => {
    cache.delete(clave); claveDatos = null; abrir(clave);
  });
}

function pintar() {
  if (!datos || !datos.hay) { pintarNada(); return; }
  if (traduccionApagada) { pintarSinTraduccion(); return; }
  pintarConTraduccion();
}

/* La letra de siempre: una columna, sin cabecera ni rollo. Es lo que queda
 * cuando el servidor apaga la traducción (403): exactamente el marcado de
 * antes de esta tarea. */
function pintarSinTraduccion() {
  trad = null;
  const t = actual();
  const cab = esMovil() && t ? `<div class="letra-cab">
      <img src="${imgUrl(t.th, 120)}" alt="">
      <div style="min-width:0">
        <div class="t">${esc(t.t)}</div>
        <div class="a">${esc(artistLabel(t))}</div>
      </div>
    </div>` : '';

  if (!datos.sincronizada) {
    $caja.className = 'letra plana';
    $caja.innerHTML = cab + `<div class="letra-in">
      <span class="letra-chip">${texto('letra.sinSincronizar')}</span>
      ${datos.lineas.map(l => l.x
        ? `<div class="letra-p">${esc(l.x)}</div>`
        : `<div class="letra-p blanco"></div>`).join('')}
      ${credito()}
    </div>`;
    filas = []; idxActivo = -1; siguienteT = Infinity;
    return;
  }

  $caja.className = 'letra';
  const trozos = [];
  const ls = datos.lineas;
  for (let i = 0; i < ls.length; i++) {
    const l = ls[i];
    // Un silencio largo antes de esta línea se dibuja como interludio.
    if (i === 0 ? l.t >= HUECO_MIN : (l.t - ls[i - 1].t) >= HUECO_MIN && ls[i - 1].x) {
      trozos.push(`<div class="letra-hueco" data-hueco="${i}"><i></i><i></i><i></i></div>`);
    }
    trozos.push(`<div class="letra-l" data-i="${i}" data-t="${l.t}">${esc(l.x)}</div>`);
  }
  const corta = ls.length <= 6;
  $caja.innerHTML = cab + `<div class="letra-in${corta ? ' corta' : ''}">${trozos.join('')}${credito()}</div>`;
  filas = [...$caja.querySelectorAll('.letra-l')];
  idxActivo = -1; siguienteT = -1;
  siguiendo = true;
  sincronizar(true);
}

/* La caja con traducción disponible: cabecera fija arriba y, debajo, el rollo
 * que se desplaza. La estructura se pinta una vez por letra; los estados solo
 * cambian texto, atributos y opciones. */
function pintarConTraduccion() {
  const t = actual();
  const cab = esMovil() && t ? `<div class="letra-cab">
      <img src="${imgUrl(t.th, 120)}" alt="">
      <div style="min-width:0">
        <div class="t">${esc(t.t)}</div>
        <div class="a">${esc(artistLabel(t))}</div>
      </div>
    </div>` : '';

  const cuerpo = datos.sincronizada ? cuerpoSincronizado() : cuerpoPlano();
  $caja.className = 'letra con-trad' + (datos.sincronizada ? '' : ' plana');
  $caja.innerHTML = cabeceraTraduccion()
    + `<div class="letra-rollo">${cab}<div class="letra-in${datos.sincronizada && datos.lineas.length <= 6 ? ' corta' : ''}">${cuerpo}</div></div>`;

  const select = nodoTrad('.letra-trad-destino');
  select.addEventListener('change', alElegirDestino);
  nodoTrad('.letra-trad-reintentar').addEventListener('click', alReintentar);

  trad = {
    clave: claveDatos,
    origen: null,
    destino: '',
    guardado: leerDestino(),
    pedido: null,
  };

  ponerOrigen(texto('letra.detectando'), true);
  ponerEstado('', '');
  ponerReintentar(false);
  rellenarOpciones(select, idiomasDestino(''), '', false);
  select.disabled = true;

  filas = datos.sincronizada ? [...$caja.querySelectorAll('.letra-l')] : [];
  idxActivo = -1; siguienteT = datos.sincronizada ? -1 : Infinity;
  if (datos.sincronizada) {
    siguiendo = true;
    sincronizar(true);
  }

  const detectada = cacheTrad.get(claveDatos + '|');
  if (detectada) aplicarOrigen(detectada.origen);
  else pedirTraduccion('');
}

function cuerpoSincronizado() {
  const trozos = [];
  const ls = datos.lineas;
  for (let i = 0; i < ls.length; i++) {
    const l = ls[i];
    if (i === 0 ? l.t >= HUECO_MIN : (l.t - ls[i - 1].t) >= HUECO_MIN && ls[i - 1].x) {
      trozos.push(`<div class="letra-hueco" data-hueco="${i}"><i></i><i></i><i></i></div>`);
    }
    trozos.push(`<div class="letra-l" data-i="${i}" data-t="${l.t}"><span class="letra-o">${esc(l.x)}</span><span class="letra-t"></span></div>`);
  }
  return trozos.join('') + credito();
}

function cuerpoPlano() {
  const filasHtml = datos.lineas.map((l, i) => l.x
    ? `<div class="letra-p" data-i="${i}"><span class="letra-o">${esc(l.x)}</span><span class="letra-t"></span></div>`
    : `<div class="letra-p blanco"></div>`).join('');
  return `<span class="letra-chip">${texto('letra.sinSincronizar')}</span>${filasHtml}${credito()}`;
}

function cabeceraTraduccion() {
  return `<div class="letra-trad-cab">
    <div class="letra-trad-info">
      <p class="letra-trad-origen" aria-live="polite"></p>
      <p class="letra-trad-estado" data-estado="">
        <span class="letra-trad-msg" role="status"></span>
        <button type="button" class="letra-trad-reintentar" hidden>${texto('boot.reintentar')}</button>
      </p>
    </div>
    <div class="letra-trad-mandos">
      <select class="campo-select letra-trad-destino" aria-label="${esc(texto('letra.traducirA'))}"></select>
    </div>
  </div>`;
}

function nodoTrad(selector) {
  return $caja ? $caja.querySelector(selector) : null;
}

function leerDestino() {
  try { return destinoGuardado(localStorage); } catch { return ''; }
}

function ponerOrigen(valor, dudoso) {
  const el = nodoTrad('.letra-trad-origen');
  if (!el) return;
  el.textContent = valor;
  el.title = valor;
  el.classList.toggle('dudoso', !!dudoso);
}

function ponerEstado(estado, mensaje) {
  const el = nodoTrad('.letra-trad-estado');
  if (!el) return;
  el.dataset.estado = estado;
  const msg = el.querySelector('.letra-trad-msg');
  if (msg) msg.textContent = mensaje || '';
}

function ponerReintentar(si) {
  const boton = nodoTrad('.letra-trad-reintentar');
  if (boton) boton.hidden = !si;
}

function rellenarOpciones(select, idiomas, valor, sinTraduccion) {
  if (!select) return;
  const primera = sinTraduccion ? texto('letra.sinTraduccion') : texto('letra.traducirA');
  const opciones = [`<option value="">${esc(primera)}</option>`];
  for (const codigo of idiomas) {
    opciones.push(`<option value="${esc(codigo)}">${esc(nombreIdioma(codigo, idiomaActual()))}</option>`);
  }
  select.innerHTML = opciones.join('');
  select.value = valor || '';
}

function actualizarLangsOrigen() {
  const origen = trad && trad.origen;
  for (const celda of $caja.querySelectorAll('.letra-o')) {
    if (origen) celda.lang = origen;
    else celda.removeAttribute('lang');
  }
}

function recolocar() {
  if (siguiendo && idxActivo >= 0 && filas[idxActivo]) llevarA(filas[idxActivo], true);
}

function ponerBilingue(si) {
  const inEl = nodoTrad('.letra-in');
  $caja.classList.toggle('bilingue', !!si);
  if (inEl) inEl.removeAttribute('aria-busy');
  recolocar();
}

function escribirCeldas(lineas, destino) {
  for (const fila of $caja.querySelectorAll('[data-i]')) {
    const celda = fila.querySelector('.letra-t');
    if (!celda) continue;
    celda.textContent = lineas[+fila.dataset.i] || '';
    celda.lang = destino;
  }
}

function vaciarCeldas() {
  for (const celda of $caja.querySelectorAll('.letra-t')) {
    celda.textContent = '';
    celda.removeAttribute('lang');
  }
  ponerBilingue(false);
}

function aplicarOrigen(origen) {
  const t = trad;
  if (!t) return;
  t.origen = typeof origen === 'string' ? origen : '';
  t.pedido = null;
  actualizarLangsOrigen();

  const select = nodoTrad('.letra-trad-destino');
  if (!select) return;

  if (t.origen) ponerOrigen(texto('letra.original', { idioma: nombreIdioma(t.origen, idiomaActual()) }), false);
  else ponerOrigen(texto('letra.idiomaDesconocido'), true);
  ponerEstado('', '');
  ponerReintentar(false);
  select.disabled = false;
  rellenarOpciones(select, idiomasDestino(t.origen), '', false);

  const guardado = t.guardado;
  if (!guardado) return;
  if (t.origen && mismoIdioma(t.origen, guardado)) {
    ponerEstado('mismo', texto('letra.mismoIdioma', { idioma: nombreIdioma(t.origen, idiomaActual()) }));
    return;
  }
  const cache = cacheTrad.get(t.clave + '|' + guardado);
  if (cache) { aplicarTraduccion(cache, guardado); return; }
  t.destino = guardado;
  pedirTraduccion(guardado);
}

function aplicarTraduccion(respuesta, destino) {
  const t = trad;
  if (!t) return;
  const origen = respuesta && typeof respuesta.origen === 'string' ? respuesta.origen : t.origen;

  if (origen && mismoIdioma(origen, destino)) {
    t.origen = origen;
    t.destino = destino;
    t.pedido = null;
    actualizarLangsOrigen();
    ponerOrigen(texto('letra.original', { idioma: nombreIdioma(origen, idiomaActual()) }), false);
    ponerEstado('mismo', texto('letra.mismoIdioma', { idioma: nombreIdioma(origen, idiomaActual()) }));
    ponerReintentar(false);
    rellenarOpciones(nodoTrad('.letra-trad-destino'), idiomasDestino(origen), '', false);
    vaciarCeldas();
    return;
  }

  const lineas = Array.isArray(respuesta && respuesta.lineas) ? respuesta.lineas : [];
  t.origen = origen || '';
  t.destino = destino;
  t.pedido = null;
  actualizarLangsOrigen();
  if (t.origen) ponerOrigen(texto('letra.original', { idioma: nombreIdioma(t.origen, idiomaActual()) }), false);
  escribirCeldas(lineas, destino);
  rellenarOpciones(nodoTrad('.letra-trad-destino'), idiomasDestino(t.origen), destino, true);
  ponerEstado('', '');
  ponerReintentar(false);
  ponerBilingue(true);
}

function marcarPidiendo(destino) {
  const t = trad;
  const select = nodoTrad('.letra-trad-destino');
  const inEl = nodoTrad('.letra-in');
  if (destino === '') {
    ponerOrigen(texto('letra.detectando'), true);
    ponerEstado('', '');
    ponerReintentar(false);
    if (select) {
      select.disabled = true;
      rellenarOpciones(select, idiomasDestino(''), '', false);
    }
    if (inEl) inEl.removeAttribute('aria-busy');
    return;
  }
  if (t && t.origen) ponerOrigen(texto('letra.original', { idioma: nombreIdioma(t.origen, idiomaActual()) }), false);
  else ponerOrigen(texto('letra.idiomaDesconocido'), true);
  ponerEstado('traduciendo', texto('letra.traduciendo'));
  ponerReintentar(false);
  if (select) {
    select.disabled = false;
    rellenarOpciones(select, idiomasDestino(t ? t.origen : ''), destino, true);
  }
  if (inEl) {
    if ($caja.classList.contains('bilingue')) inEl.setAttribute('aria-busy', 'true');
    else inEl.removeAttribute('aria-busy');
  }
}

function mostrarError(destino) {
  const t = trad;
  const select = nodoTrad('.letra-trad-destino');
  if (destino === '') {
    ponerOrigen(texto('letra.idiomaDesconocido'), true);
    if (select) {
      select.disabled = false;
      rellenarOpciones(select, idiomasDestino(''), '', false);
    }
  } else {
    if (t && t.origen) ponerOrigen(texto('letra.original', { idioma: nombreIdioma(t.origen, idiomaActual()) }), false);
    else ponerOrigen(texto('letra.idiomaDesconocido'), true);
    if (select) {
      select.disabled = false;
      rellenarOpciones(select, idiomasDestino(t ? t.origen : ''), destino, true);
    }
  }
  ponerEstado('error', texto('letra.errorTraduccion'));
  ponerReintentar(true);
  vaciarCeldas();
}

async function pedirTraduccion(destino) {
  const t = trad;
  if (!t || claveDatos !== t.clave) return;
  const clave = t.clave;
  t.pedido = destino;
  t.destino = destino;
  marcarPidiendo(destino);
  let respuesta;
  try {
    respuesta = await api.traducirLetra(lineasDeLetra(datos), destino);
  } catch (err) {
    if (trad !== t || claveDatos !== clave) return;
    if (err && err.status === 403) {
      traduccionApagada = true;
      trad = null;
      pintar();
      return;
    }
    // Un error de un destino que ya no es el elegido llega tarde: se descarta
    // igual que su traducción, para no pisar el estado del destino actual.
    if (destino !== '' && t.destino !== destino) return;
    t.pedido = destino;
    mostrarError(destino);
    return;
  }
  if (trad !== t || claveDatos !== clave) return;
  cacheTrad.set(clave + '|' + destino, respuesta);
  if (destino === '') { aplicarOrigen(respuesta && respuesta.origen); return; }
  if (t.destino !== destino) return;
  aplicarTraduccion(respuesta, destino);
}

function alElegirDestino(e) {
  const t = trad;
  if (!t) return;
  const destino = e.target.value;
  t.destino = destino;
  t.guardado = destino;
  t.pedido = null;
  // Sin almacén (ventana privada, datos del sitio bloqueados) se pierde el
  // recuerdo, pero la traducción de esta sesión sigue funcionando.
  try { guardarDestino(localStorage, destino); } catch { }
  if (!destino) {
    ponerEstado('', '');
    ponerReintentar(false);
    rellenarOpciones(e.target, idiomasDestino(t.origen || ''), '', false);
    vaciarCeldas();
    return;
  }
  if (t.origen && mismoIdioma(t.origen, destino)) {
    ponerEstado('mismo', texto('letra.mismoIdioma', { idioma: nombreIdioma(t.origen, idiomaActual()) }));
    ponerReintentar(false);
    rellenarOpciones(e.target, idiomasDestino(t.origen), '', false);
    vaciarCeldas();
    return;
  }
  const cache = cacheTrad.get(t.clave + '|' + destino);
  if (cache) { aplicarTraduccion(cache, destino); return; }
  pedirTraduccion(destino);
}

function alReintentar() {
  const t = trad;
  const select = nodoTrad('.letra-trad-destino');
  if (select) select.focus();
  const boton = nodoTrad('.letra-trad-reintentar');
  if (boton) boton.hidden = true;
  if (!t) return;
  pedirTraduccion(t.pedido == null ? '' : t.pedido);
}

function credito() {
  if (!datos || datos.fuente !== 'lrclib') return '';
  return `<div class="letra-fuente">${texto('letra.fuente')}</div>`;
}

// ------------------------------------------------------------- seguimiento

/* Se llama en cada latido del reloj del reproductor. Caso normal: una resta y
 * una comparación. Solo cuando el tiempo cruza la marca siguiente se busca la
 * línea (por bisección) y se repintan dos nodos. */
export function alLatir() {
  if (!filas.length || !visible()) return;
  const t = player.t;
  if (t >= siguienteT || t < (idxActivo >= 0 ? +filas[idxActivo].dataset.t : 0)) {
    sincronizar(false);
  }
  pintarHuecoActivo(t);
}

function buscarIdx(t) {
  const ls = datos.lineas;
  let lo = 0, hi = ls.length - 1, r = -1;
  while (lo <= hi) {
    const m = (lo + hi) >> 1;
    if (ls[m].t <= t) { r = m; lo = m + 1; } else { hi = m - 1; }
  }
  return r;
}

function sincronizar(instantaneo) {
  const i = buscarIdx(player.t);
  siguienteT = datos.lineas[i + 1] ? datos.lineas[i + 1].t : Infinity;
  if (i === idxActivo) return;

  if (idxActivo >= 0 && filas[idxActivo]) {
    filas[idxActivo].classList.remove('activa');
    filas[idxActivo].classList.add('pasada');
  }
  // Al retroceder, lo que ya no ha sonado deja de estar "pasado".
  if (i < idxActivo) {
    for (let j = Math.max(0, i + 1); j <= idxActivo && j < filas.length; j++) {
      filas[j].classList.remove('pasada');
    }
  }
  idxActivo = i;
  if (i >= 0 && filas[i]) {
    filas[i].classList.remove('pasada');
    filas[i].classList.add('activa');
    if (siguiendo) llevarA(filas[i], instantaneo);
  }
}

function llevarA(fila, instantaneo) {
  const visor = $caja.querySelector('.letra-rollo') || $caja;
  const alto = visor.clientHeight;
  const ancla = (esMovil() ? ANCLA_MOVIL : ANCLA) * alto;
  const destino = Math.max(0, fila.offsetTop - ancla + fila.offsetHeight / 2);
  const desde = visor.scrollTop;
  const salto = Math.abs(destino - desde);
  cancelAnimationFrame(animScroll);

  // Salto largo o sin animaciones: en seco. Perseguir media canción marea.
  if (instantaneo || menosMovimiento() || salto > alto * 1.5 || $caja.classList.contains('buscando')) {
    visor.scrollTop = destino;
    return;
  }
  const t0 = performance.now();
  const dur = 420;
  const curva = (x) => 1 - Math.pow(1 - x, 3);      // aproxima el ease-out de la casa
  const paso = (ahora) => {
    const p = Math.min(1, (ahora - t0) / dur);
    visor.scrollTop = desde + (destino - desde) * curva(p);
    if (p < 1) animScroll = requestAnimationFrame(paso);
  };
  animScroll = requestAnimationFrame(paso);
}

// Los tres puntos del interludio se van llenando con la espera.
function pintarHuecoActivo(t) {
  const huecos = $caja.querySelectorAll('.letra-hueco');
  if (!huecos.length) return;
  for (const h of huecos) {
    const i = +h.dataset.hueco;
    const desde = i === 0 ? 0 : datos.lineas[i - 1].t;
    const hasta = datos.lineas[i].t;
    const dentro = t >= desde && t < hasta;
    h.classList.toggle('activa', dentro);
    const puntos = h.children;
    if (!dentro) {
      for (const p of puntos) p.className = '';
      continue;
    }
    const p = (t - desde) / Math.max(0.001, hasta - desde);
    for (let j = 0; j < puntos.length; j++) {
      const umbral = (j + 1) / puntos.length;
      puntos[j].className = p >= umbral ? 'lleno' : (p >= umbral - 1 / puntos.length ? 'ahora' : '');
    }
  }
}

// ------------------------------------------------------------- interacción

function alPulsar(e) {
  const fila = e.target.closest('.letra-l');
  if (!fila) return;
  // Si estaba seleccionando texto para copiarlo, no se salta.
  const sel = window.getSelection();
  if (sel && String(sel).length > 1) return;
  const t = +fila.dataset.t;
  if (!isFinite(t)) return;
  buscar(t);
  siguiendo = true;
  quitarVolver();
  sincronizar(false);
}

/* Tocar el scroll a mano suspende el seguimiento: si estás mirando el final de
 * la letra, que no te lo arranque de las manos. Vuelve solo a los cuatro
 * segundos, o antes si se pulsa el chip. */
function aMano() {
  if (!filas.length) return;
  siguiendo = false;
  cancelAnimationFrame(animScroll);
  mostrarVolver();
  clearTimeout(temporizadorReanudar);
  temporizadorReanudar = setTimeout(() => {
    siguiendo = true;
    quitarVolver();
    if (idxActivo >= 0 && filas[idxActivo]) llevarA(filas[idxActivo], false);
  }, REANUDAR);
}

function mostrarVolver() {
  if ($caja.querySelector('.letra-volver')) return;
  const b = document.createElement('button');
  b.className = 'letra-volver';
  b.textContent = texto('letra.irLineaActual');
  b.addEventListener('click', () => {
    siguiendo = true;
    quitarVolver();
    clearTimeout(temporizadorReanudar);
    if (idxActivo >= 0 && filas[idxActivo]) llevarA(filas[idxActivo], false);
  });
  $caja.appendChild(b);
}

function quitarVolver() {
  const b = $caja && $caja.querySelector('.letra-volver');
  if (b) b.remove();
}

// Mientras se arrastra la barra de tiempo, la letra sigue al dedo sin suavizar.
export function marcarBuscando(si) {
  if ($caja) $caja.classList.toggle('buscando', !!si);
}

/* Si estás cantando, la pantalla del móvil no debe apagarse en mitad del
 * estribillo. Se pide solo mientras la letra está abierta y se suelta al salir. */
async function pedirPantallaDespierta() {
  if (!('wakeLock' in navigator) || despierto) return;
  try { despierto = await navigator.wakeLock.request('screen'); }
  catch { despierto = null; }
}
function soltarPantalla() {
  if (despierto) { try { despierto.release(); } catch { } despierto = null; }
}

// Al volver de segundo plano, la letra puede estar muy atrasada: se recoloca
// en seco, sin animar medio tema.
document.addEventListener('visibilitychange', () => {
  if (!document.hidden && filas.length && visible()) sincronizar(true);
});

on('pl-pista', () => { alCambiarPista(); });
