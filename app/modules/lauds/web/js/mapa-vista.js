/* La vista del mapa de la biblioteca de «Álbumes»: su marcado y todo lo que
 * pasa en pantalla (montaje, fotogramas, enlace con la retícula, gestos de
 * ratón, dedo y teclado, zoom, bocadillo, destello, portadas y animaciones).
 *
 * No decide nada que se pueda decidir sin DOM: eso lo hace `mapa.js`, y el
 * pintado del lienzo, `mapa-lienzo.js`. No toca `document` ni `window` al
 * cargar: `views.js` lo importa y `herramientas/pruebas.js` lo carga en Node.
 *
 */

import { EVENTO_APARIENCIA } from '/js/apariencia.js';
import * as Mapa from './mapa.js';
import { leerMedidas, leerPaleta, prepararLienzo, dibujarFotograma } from './mapa-lienzo.js';
import { resolverMapa } from './atajos.js';
import { imgUrl } from './api.js';
import { esc, fmtNum } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { toast } from './ui.js';
import { I } from './icons.js';

// --- configuración ---------------------------------------------------------

// Píxeles que tiene que moverse el puntero para que un clic pase a arrastre.
const UMBRAL_ARRASTRE = 4;
// Milisegundos que sigue el bocadillo tras soltar el dedo.
const TIEMPO_BOCADILLO_DEDO = 1200;
// Milisegundos de la clase `.destello` en la tarjeta (`mapa-grafico` §7).
const DURACION_DESTELLO = 1200;
// Píxeles que tienen que sobrar encima de la banda para abrir el bocadillo
// hacia arriba.
const AIRE_BOCADILLO = 12;
// Píxeles de holgura al decidir si la banda está pegada.
const TOLERANCIA_PEGADA = 0.5;
// Lado que se pide a la API de imágenes: el de `tarjetaAlbum`, para que lo que ya
// cargó la retícula salga de la caché del navegador.
const TAM_PORTADA = 300;
// Portadas que guarda el lienzo en memoria; al pasar, fuera la más antigua.
const MAX_PORTADAS = 400;
// El corte de las `@media` de `app.css`: a un lado y a otro cambian los
// tokens `--mapa-*` y la letra del eje.
const CONSULTA_MOVIL = '(max-width: 900px)';
// «Reducir movimiento» del sistema: con ella, las animaciones del lienzo
// saltan al estado final y el salto a un disco no es suave.
const CONSULTA_REDUCIR = '(prefers-reduced-motion: reduce)';

// --- estado del módulo -----------------------------------------------------

// El mapa vivo: la banda y todo su estado. Uno como mucho.
let actual = null;
// `{ orden, claves }` del último mapa montado, para animar un cambio de orden.
let anterior = null;
// El modo de esta sesión (ver `modoActual`).
let modoDeSesion = null;
// El aviso de que el modo no se pudo guardar sale una vez por sesión.
let avisoDeGuardadoDado = false;
// `th` → `Image`, compartida entre montajes; el orden de inserción da la
// más antigua.
const portadas = new Map();
// Lienzo aparte para medir etiquetas del eje con `measureText`.
let lienzoMedidor = null;

const clamp = (v, min, max) => Math.min(max, Math.max(min, v));
const reducirMovimiento = () => matchMedia(CONSULTA_REDUCIR).matches;

function modoActual() {
  if (!modoDeSesion) modoDeSesion = Mapa.leerPreferencias().modo;
  return modoDeSesion;
}

// --- marcado ---------------------------------------------------------------

export function leyendaHtml(lista, modo) {
  if (modo === 'color') return esc(texto('mapa.leyendaColor'));
  const { sinSonar, sonados, porcentaje } = Mapa.cuentaSinSonar(lista);
  const nunca = `${esc(texto('mapa.sinSonarNunca'))} ${esc(texto('mapa.porcentaje', { n: porcentaje }))}`;
  const ya = esc(plural('mapa.sonados', sonados));
  const tramoNunca = `<span class="mapa-muestra sin-sonar" aria-hidden="true"></span><span class="num">${fmtNum(sinSonar)}</span> ${nunca}`;
  const tramoYa = `<span class="mapa-muestra sonado" aria-hidden="true"></span><span class="num">${fmtNum(sonados)}</span> ${ya}`;
  return `${tramoNunca} · ${tramoYa}`;
}

export function resumenHtml(resumen) {
  if (!resumen) return '';
  const num = (n) => `<span class="num">${fmtNum(n)}</span>`;
  const rango = texto('mapa.resumen', { desde: num(resumen.desde), hasta: num(resumen.hasta), total: num(resumen.total) });
  if (!resumen.anios) return rango;
  const [a, b] = resumen.anios;
  return `${rango} · <span class="num">${a === b ? a : `${a}–${b}`}</span>`;
}

export function lineaDatosHtml({ datos, escuchas }) {
  const partes = datos.map((d) => esc(d));
  partes.push(escuchas === null
    ? `<span class="mapa-bocadillo-nunca">${esc(texto('mapa.sinSonarNunca'))}</span>`
    : esc(escuchas));
  return partes.join(' · ');
}

function botonDeModo(modo, modoElegido, rotulo) {
  return `<button type="button" data-mapa-modo="${modo}" aria-pressed="${modo === modoElegido}">${esc(rotulo)}</button>`;
}

function botonDeZoom(accion, nombre, contenido, { icono, deshabilitado }) {
  const clase = icono ? ' class="icono"' : '';
  const apagado = deshabilitado ? ' disabled' : '';
  return `<button type="button"${clase} data-mapa-zoom="${accion}" aria-label="${esc(nombre)}" title="${esc(nombre)}"${apagado}>${contenido}</button>`;
}

export function marcadoMapa(lista, modo = modoActual()) {
  if (!lista.length) return '';
  const titulo = esc(texto('mapa.titulo'));
  const larga = modo === 'color' ? ' larga' : '';
  const alejar = botonDeZoom('alejar', texto('atajo.mapa.alejar'), I.menos, { icono: true, deshabilitado: true });
  const acercar = botonDeZoom('acercar', texto('atajo.mapa.acercar'), I.mas, { icono: true, deshabilitado: false });
  const todo = botonDeZoom('todo', texto('atajo.mapa.todo'), esc(texto('mapa.todo')), { icono: false, deshabilitado: true });
  return `<div class="mapa-cabecera" id="mapa-cabecera">
  <div class="mapa-titulo">
    <span class="rotulo mapa-rotulo">${titulo}</span>
    <p class="mapa-leyenda${larga}" id="mapa-leyenda">${leyendaHtml(lista, modo)}</p>
  </div>
  <div class="mapa-rango" id="mapa-rango"></div>
  <div class="mapa-grupo mapa-modos" role="group" aria-label="${esc(texto('mapa.modos'))}">
    ${botonDeModo('color', modo, texto('app.mapaModoColor'))}
    ${botonDeModo('olvido', modo, texto('app.mapaModoSinSonar'))}
  </div>
  <div class="mapa-grupo mapa-zoom" role="group" aria-label="${esc(texto('mapa.zoom'))}">
    ${alejar}
    ${acercar}
    ${todo}
  </div>
</div>
<div class="mapa-banda" id="mapa-albumes" role="slider" tabindex="0"
     aria-label="${titulo}" aria-describedby="mapa-leyenda"
     aria-valuemin="1" aria-valuemax="${lista.length}" aria-valuenow="1" aria-valuetext="${esc(Mapa.valorAria(lista[0]))}">
  <canvas class="mapa-lienzo" aria-hidden="true"></canvas>
  <div class="mapa-eje" aria-hidden="true"></div>
  <div class="mapa-zoom-pista" aria-hidden="true"><div class="mapa-zoom-tirador"></div></div>
  <div class="mapa-bocadillo" aria-hidden="true">
    <img class="mapa-bocadillo-arte" alt="" decoding="async">
    <div><div class="mapa-bocadillo-t"></div><div class="mapa-bocadillo-a"></div><div class="mapa-bocadillo-d"></div></div>
    <div class="mapa-bocadillo-ayuda"></div>
  </div>
</div>`;
}

/* Un lienzo sin ancho es un estado de paso (vista oculta, transición a
 * medias), no una razón para esconder el mapa: solo lo esconde un navegador
 * sin contexto 2D. */
export function ocultarSinLienzo({ lienzo, banda, cabecera }) {
  if (lienzo.getContext('2d')) return false;
  for (const el of [banda, cabecera]) el.hidden = true;
  return true;
}

// --- montaje ---------------------------------------------------------------

export function montarMapa(opciones) {
  const banda = document.getElementById('mapa-albumes');
  if (!banda) {
    desmontar();
    return;
  }
  if (actual && actual.banda === banda) {
    marcarSucio(actual);
    return;
  }
  const cabecera = document.getElementById('mapa-cabecera');
  try {
    desmontar();
    const lienzo = banda.querySelector('.mapa-lienzo');
    if (ocultarSinLienzo({ lienzo, banda, cabecera })) return;
    const m = crearEstado(banda, cabecera, lienzo, opciones);
    actual = m;
    engancharEscuchadores(m);
    fotograma(m);
  } catch (error) {
    // El mapa no puede tumbar la vista de Álbumes: se esconde y queda en la
    // consola, con el mensaje de `mapa.js` o `mapa-lienzo.js` o con su pila.
    desmontar();
    for (const el of [cabecera, banda]) if (el) el.hidden = true;
    console.error(error);
  }
}

function crearEstado(banda, cabecera, lienzo, { listar, orden, scroller, asegurarPintadas }) {
  const lista = listar();
  const estilo = getComputedStyle(document.documentElement);
  const paleta = leerPaleta(estilo);
  const modo = modoActual();
  const claves = lista.map((disco) => disco.k);
  const m = {
    banda, cabecera, lienzo, scroller, asegurarPintadas, lista, orden, modo, paleta,
    total: lista.length,
    // `data-album` llega como cadena: las claves se guardan igual.
    claves: new Map(claves.map((k, i) => [String(k), i])),
    medidas: leerMedidas(estilo),
    columnas: Mapa.columnas(lista, modo, paleta),
    rejilla: document.getElementById('rejilla-inf'),
    eje: banda.querySelector('.mapa-eje'),
    pista: banda.querySelector('.mapa-zoom-pista'),
    tirador: banda.querySelector('.mapa-zoom-tirador'),
    bocadillo: banda.querySelector('.mapa-bocadillo'),
    ventana: Mapa.ventanaCompleta(lista.length),
    rango: { desde: 0, hasta: 0 },
    ancho: 0,
    cursor: -1,
    marcador: -1,
    origenCursor: 'puntero',
    ultimoPuntero: '',
    pegada: false,
    rangoSucio: true,
    animaciones: { reorden: null, modo: null, zoom: null },
    posiciones: null,
    columnasFundido: null,
    inicios: [],
    medidor: new Map(),
    letras: {},
    versionMedidor: 0,
    escrito: {},
    punteros: new Map(),
    arrastre: false,
    gestoAnulado: false,
    ultimoIr: -1,
    pellizco: null,
    tirando: null,
    destellada: null,
    tiempoDestello: 0,
    tiempoDedo: 0,
    fotogramaPendiente: 0,
    abortar: new AbortController(),
    observador: null,
  };
  if (anterior && anterior.orden !== orden) arrancarReorden(m, Mapa.planReorden(anterior.claves, lista));
  anterior = { orden, claves };
  return m;
}

function engancharEscuchadores(m) {
  const { signal } = m.abortar;
  m.scroller.addEventListener('scroll', () => marcarSucio(m), { passive: true, signal });
  window.addEventListener(EVENTO_APARIENCIA, () => cambioDeApariencia(m), { signal });
  matchMedia(CONSULTA_MOVIL).addEventListener('change', () => cambioDeCorte(m), { signal });
  m.observador = new ResizeObserver(() => marcarSucio(m));
  m.observador.observe(m.banda);
  if (m.rejilla) m.observador.observe(m.rejilla);
  document.fonts.ready.then(() => {
    if (!vivo(m)) return;
    vaciarMedidor(m);
    pedirFotograma(m);
  });
  engancharBanda(m);
  engancharPista(m);
  engancharCabecera(m);
  engancharReticula(m);
}

function desmontar() {
  const m = actual;
  if (!m) return;
  actual = null;
  m.abortar.abort();
  if (m.observador) m.observador.disconnect();
  clearTimeout(m.tiempoDestello);
  clearTimeout(m.tiempoDedo);
  if (m.fotogramaPendiente) cancelAnimationFrame(m.fotogramaPendiente);
}

// Un fotograma o evento que encuentra la banda fuera del documento desmonta.
function vivo(m) {
  if (m.banda.isConnected) return actual === m;
  if (actual === m) desmontar();
  return false;
}

function marcarSucio(m) {
  if (!vivo(m)) return;
  m.rangoSucio = true;
  pedirFotograma(m);
}

// Al cruzar los 900 px cambian `--mapa-alto`, `--mapa-franja` y la letra del
// eje, y con ellos lo que tapa la banda pegada.
function cambioDeCorte(m) {
  if (!vivo(m)) return;
  const estilo = getComputedStyle(document.documentElement);
  m.medidas = leerMedidas(estilo);
  m.paleta = leerPaleta(estilo);
  vaciarMedidor(m);
  marcarSucio(m);
}

// Las barras llevan su color dentro: al cambiar de día a noche se rehacen.
function cambioDeApariencia(m) {
  if (!vivo(m)) return;
  m.paleta = leerPaleta(getComputedStyle(document.documentElement));
  m.columnas = Mapa.columnas(m.lista, m.modo, m.paleta);
  m.columnasFundido = null;
  marcarSucio(m);
}

// --- fotograma -------------------------------------------------------------

function pedirFotograma(m) {
  if (m.fotogramaPendiente) return;
  m.fotogramaPendiente = requestAnimationFrame(() => {
    m.fotogramaPendiente = 0;
    if (vivo(m)) fotograma(m);
  });
}

function fotograma(m) {
  const vivas = avanzarAnimaciones(m, performance.now());
  if (m.rangoSucio) medirReticula(m);
  const preparado = prepararLienzo(m.lienzo, window.devicePixelRatio || 1);
  // Sin ancho: el `ResizeObserver` avisará cuando lo tenga.
  if (!preparado) return;
  if (preparado.ancho !== m.ancho) {
    m.ancho = preparado.ancho;
    m.ventana = Mapa.limitarVentana(m.ventana, m.total, m.ancho);
  }
  dibujarFotograma(preparado, {
    columnas: m.columnasFundido || m.columnas,
    posiciones: m.posiciones,
    ventana: m.ventana,
    rango: m.rango,
    cursor: m.cursor,
    marcador: m.marcador,
    pegada: m.pegada,
    portada: (i) => portadaDe(m.lista[i]?.th),
    medidas: m.medidas,
    paleta: m.paleta,
  });
  pintarEje(m);
  pintarZoom(m);
  pintarBocadillo(m);
  pintarAria(m);
  if (vivas) pedirFotograma(m);
}

// Escribe en el DOM solo si el valor cambió desde la última vez.
function escribir(m, clave, valor, aplicar) {
  if (m.escrito[clave] === valor) return;
  m.escrito[clave] = valor;
  aplicar(valor);
}

// --- animaciones -----------------------------------------------------------

function arrancarReorden(m, origen) {
  if (reducirMovimiento()) return;
  m.animaciones.reorden = { inicio: performance.now(), origen };
}

function arrancarFundido(m, de) {
  m.animaciones.modo = reducirMovimiento() ? null : { inicio: performance.now(), de };
  m.columnasFundido = null;
}

// La ventana de ahora (la intermedia, si ya se estaba animando) hacia `destino`.
function animarVentana(m, destino) {
  if (reducirMovimiento()) {
    m.animaciones.zoom = null;
    m.ventana = destino;
  } else {
    m.animaciones.zoom = { inicio: performance.now(), a: m.ventana, b: destino };
  }
  pedirFotograma(m);
}

function pararZoom(m) {
  m.animaciones.zoom = null;
}

function avanzarAnimaciones(m, ahora) {
  const { reorden, modo, zoom } = m.animaciones;
  if (reorden) {
    const ms = ahora - reorden.inicio;
    if (ms >= Mapa.DURACION_REORDEN + Mapa.ESCALONADO_REORDEN) {
      m.animaciones.reorden = null;
      m.posiciones = null;
    } else {
      m.posiciones = Float64Array.from(reorden.origen, (_, j) => Mapa.posicionEnReorden(reorden.origen, j, m.total, ms));
    }
  }
  if (modo) {
    const t = (ahora - modo.inicio) / Mapa.DURACION_MODO;
    if (t >= 1) {
      m.animaciones.modo = null;
      m.columnasFundido = null;
    } else {
      const f = Mapa.curvaModo(t);
      m.columnasFundido = m.columnas.map((c, i) => ({ ...c, color: Mapa.mezclarColor(modo.de[i], c.color, f) }));
    }
  }
  if (zoom) {
    const t = (ahora - zoom.inicio) / Mapa.DURACION_ZOOM;
    m.ventana = t >= 1 ? zoom.b : Mapa.interpolarVentana(zoom.a, zoom.b, Mapa.curvaZoom(t));
    if (t >= 1) m.animaciones.zoom = null;
  }
  const a = m.animaciones;
  return !!(a.reorden || a.modo || a.zoom);
}

// --- retícula --------------------------------------------------------------

// La cuenta del `top` de la banda en el CSS.
const topePegada = (m) => m.medidas.franja - m.medidas.alto - m.medidas.relleno;
const gestoEnCurso = (m) => m.arrastre || !!m.pellizco || !!m.tirando;

function medirReticula(m) {
  const { scroller, banda, rejilla } = m;
  const vista = scroller.getBoundingClientRect();
  const caja = banda.getBoundingClientRect();
  const pegada = caja.top - vista.top <= topePegada(m) + TOLERANCIA_PEGADA;
  if (pegada !== m.pegada) {
    m.pegada = pegada;
    banda.classList.toggle('pegada', pegada);
  }
  const tapado = Math.max(0, caja.bottom - vista.top);
  const tarjetas = rejilla ? rejilla.children : [];
  m.rango = Mapa.rangoVisible({
    arriba: scroller.scrollTop + tapado,
    abajo: scroller.scrollTop + scroller.clientHeight,
    pintadas: tarjetas.length,
    topDe: (i) => topEnScroller(m, tarjetas[i]),
    altoDe: (i) => tarjetas[i].getBoundingClientRect().height,
  });
  m.rangoSucio = false;
  if (!gestoEnCurso(m) && !m.animaciones.zoom) m.ventana = Mapa.seguir(m.ventana, m.rango, m.total);
}

function topEnScroller(m, el) {
  return el.getBoundingClientRect().top - m.scroller.getBoundingClientRect().top + m.scroller.scrollTop;
}

function irAlDisco(m, i, { suave = false, destello = false } = {}) {
  if (!(i >= 0)) return;
  m.asegurarPintadas(i);
  const tarjeta = m.rejilla && m.rejilla.children[i];
  if (!tarjeta) return;
  const top = Mapa.desplazamientoPara({
    yTarjeta: topEnScroller(m, tarjeta),
    altoTarjeta: tarjeta.getBoundingClientRect().height,
    altoVista: m.scroller.clientHeight,
    // Lo que tapa PEGADA: tras el salto la banda casi siempre lo está.
    tapado: m.banda.offsetHeight + topePegada(m),
  });
  m.scroller.scrollTo({ top, behavior: suave && !reducirMovimiento() ? 'smooth' : 'auto' });
  if (destello) destellar(m, tarjeta);
}

function destellar(m, tarjeta) {
  if (m.destellada && m.destellada !== tarjeta) m.destellada.classList.remove('destello');
  tarjeta.classList.remove('destello');
  void tarjeta.offsetWidth;
  tarjeta.classList.add('destello');
  m.destellada = tarjeta;
  clearTimeout(m.tiempoDestello);
  m.tiempoDestello = setTimeout(() => tarjeta.classList.remove('destello'), DURACION_DESTELLO);
}

function engancharReticula(m) {
  if (!m.rejilla) return;
  m.rejilla.addEventListener('pointerover', (e) => {
    if (!vivo(m)) return;
    const tarjeta = e.target.closest('.tarjeta[data-album]');
    const i = tarjeta ? m.claves.get(tarjeta.dataset.album) ?? -1 : -1;
    ponerMarcador(m, i);
  });
  m.rejilla.addEventListener('pointerleave', () => {
    if (vivo(m)) ponerMarcador(m, -1);
  });
}

function ponerMarcador(m, i) {
  if (i === m.marcador) return;
  m.marcador = i;
  pedirFotograma(m);
}

// --- eje -------------------------------------------------------------------

function pintarEje(m) {
  const clave = `${m.ancho}|${m.ventana.inicio}|${m.ventana.fin}|${m.orden}|${m.versionMedidor}`;
  if (m.escrito.eje === clave) return;
  m.escrito.eje = clave;
  const nombres = Mapa.esOrdenDeNombres(m.orden);
  const { etiquetas, marcas, inicios } = Mapa.colocarEje({
    lista: m.lista, orden: m.orden, ventana: m.ventana, ancho: m.ancho,
    medir: (t) => medirEtiqueta(m, t, nombres),
  });
  m.inicios = inicios;
  const clase = nombres ? 'mapa-etiqueta nombre' : 'mapa-etiqueta';
  const tics = marcas.map((c) => `<span class="mapa-tic${c.menor ? ' menor' : ''}" style="left:${c.x}px"></span>`);
  const textos = etiquetas.map((e) => `<span class="${clase}" style="left:${e.x}px">${esc(e.texto)}</span>`);
  m.eje.innerHTML = `${tics.join('')}${textos.join('')}`;
}

// La letra de las etiquetas, leída de una sonda que se añade un instante al eje.
function letraDe(m, nombres) {
  const clave = nombres ? 'nombre' : 'numero';
  if (m.letras[clave]) return m.letras[clave];
  const sonda = document.createElement('span');
  sonda.className = nombres ? 'mapa-etiqueta nombre' : 'mapa-etiqueta';
  sonda.style.visibility = 'hidden';
  m.eje.append(sonda);
  const e = getComputedStyle(sonda);
  // `normal` da NaN, que cuenta 0.
  const letra = { font: `${e.fontStyle} ${e.fontWeight} ${e.fontSize} ${e.fontFamily}`, espaciado: parseFloat(e.letterSpacing) || 0 };
  sonda.remove();
  m.letras[clave] = letra;
  return letra;
}

function medirEtiqueta(m, t, nombres) {
  const letra = letraDe(m, nombres);
  const clave = `${letra.font}|${t}`;
  if (!m.medidor.has(clave)) {
    if (!lienzoMedidor) lienzoMedidor = document.createElement('canvas').getContext('2d');
    lienzoMedidor.font = letra.font;
    m.medidor.set(clave, lienzoMedidor.measureText(t).width + letra.espaciado * t.length);
  }
  return m.medidor.get(clave);
}

function vaciarMedidor(m) {
  m.medidor.clear();
  m.letras = {};
  m.versionMedidor += 1;
}

// --- zoom ------------------------------------------------------------------

function pintarZoom(m) {
  const posible = Mapa.zoomPosible(m.ventana, m.total, m.ancho);
  const boton = (accion) => m.cabecera.querySelector(`[data-mapa-zoom="${accion}"]`);
  escribir(m, 'conZoom', posible.alejar, (v) => m.banda.classList.toggle('con-zoom', v));
  escribir(m, 'alejar', posible.alejar, (v) => { boton('alejar').disabled = !v; });
  escribir(m, 'todo', posible.alejar, (v) => { boton('todo').disabled = !v; });
  escribir(m, 'acercar', posible.acercar, (v) => { boton('acercar').disabled = !v; });
  const { left, width } = Mapa.tirador(m.ventana, m.total, m.pista.clientWidth);
  escribir(m, 'tirador', `${left}|${width}`, () => {
    m.tirador.style.left = `${left}px`;
    m.tirador.style.width = `${width}px`;
  });
  const rango = resumenHtml(Mapa.resumenVentana(m.lista, m.orden, m.ventana));
  escribir(m, 'rango', rango, (html) => { m.cabecera.querySelector('.mapa-rango').innerHTML = html; });
}

// --- bocadillo y accesibilidad ---------------------------------------------

function pintarBocadillo(m) {
  const { bocadillo } = m;
  const visible = m.cursor >= 0;
  escribir(m, 'visible', visible, (v) => bocadillo.classList.toggle('visible', v));
  if (!visible) return;
  escribir(m, 'disco', m.lista[m.cursor], (disco) => rellenarBocadillo(bocadillo, disco));
  const conZoom = Mapa.zoomPosible(m.ventana, m.total, m.ancho).alejar;
  escribir(m, 'ayuda', conZoom, (z) => {
    bocadillo.querySelector('.mapa-bocadillo-ayuda').textContent = z ? texto('mapa.ayudaZoom') : texto('mapa.ayuda');
  });

  const arriba = m.banda.getBoundingClientRect().top - m.scroller.getBoundingClientRect().top;
  const abajo = m.pegada || arriba < bocadillo.offsetHeight + AIRE_BOCADILLO;
  const { left, flechaX } = Mapa.posicionBocadillo({
    xColumna: m.medidas.sangria + Mapa.xDeDisco(m.cursor + 0.5, m.ventana, m.ancho),
    anchoBocadillo: bocadillo.offsetWidth,
    anchoBanda: m.banda.clientWidth,
    abajo,
    dedo: m.origenCursor === 'puntero' && m.ultimoPuntero === 'touch',
  });
  bocadillo.style.left = `${left}px`;
  bocadillo.classList.toggle('abajo', abajo);
  bocadillo.classList.toggle('sin-flecha', flechaX === null);
  if (flechaX !== null) bocadillo.style.setProperty('--mapa-flecha-x', `${flechaX}px`);
}

function rellenarBocadillo(bocadillo, disco) {
  const datos = Mapa.datosBocadillo(disco);
  bocadillo.querySelector('.mapa-bocadillo-t').textContent = datos.titulo;
  bocadillo.querySelector('.mapa-bocadillo-a').textContent = datos.artista;
  bocadillo.querySelector('.mapa-bocadillo-d').innerHTML = lineaDatosHtml(datos);
  const arte = bocadillo.querySelector('.mapa-bocadillo-arte');
  // Sin `src` primero: mientras carga la nueva se ve el cuadrado vacío, no la
  // portada del disco anterior.
  arte.removeAttribute('src');
  if (datos.portada) arte.src = imgUrl(datos.portada, TAM_PORTADA);
}

// Un lector de pantalla lee cada cambio: solo se escribe si cambia el disco.
function pintarAria(m) {
  const i = clamp(m.cursor >= 0 ? m.cursor : m.rango.desde, 0, m.total - 1);
  escribir(m, 'aria', i, () => {
    m.banda.setAttribute('aria-valuenow', String(i + 1));
    m.banda.setAttribute('aria-valuetext', Mapa.valorAria(m.lista[i]));
  });
}

// --- portadas del lienzo ---------------------------------------------------

// Una portada rota se queda en cuadrado vacío, igual que en la retícula.
function portadaDe(th) {
  if (!th) return null;
  let imagen = portadas.get(th);
  if (!imagen) {
    imagen = new Image();
    imagen.decoding = 'async';
    imagen.onload = () => { if (actual) pedirFotograma(actual); };
    imagen.src = imgUrl(th, TAM_PORTADA);
    portadas.set(th, imagen);
    if (portadas.size > MAX_PORTADAS) portadas.delete(portadas.keys().next().value);
  }
  return imagen.complete && imagen.naturalWidth > 0 ? imagen : null;
}

// --- gestos ----------------------------------------------------------------

function ponerCursor(m, i, origen) {
  if (i === m.cursor && origen === m.origenCursor) return;
  m.origenCursor = origen;
  m.cursor = i;
  pedirFotograma(m);
}

function xEnLienzo(m, e) {
  return clamp(e.clientX - m.lienzo.getBoundingClientRect().left, 0, m.ancho);
}

const discoBajo = (m, e) => Mapa.discoEnX(xEnLienzo(m, e), m.ventana, m.ancho, m.total);

function puntoYDistancia(m) {
  const [p, q] = [...m.punteros.values()];
  const x0 = m.lienzo.getBoundingClientRect().left;
  return { x: (p.x + q.x) / 2 - x0, d: Math.hypot(p.x - q.x, p.y - q.y) };
}

function engancharBanda(m) {
  const { banda } = m;
  banda.addEventListener('pointerdown', (e) => { if (vivo(m)) alPulsar(m, e); });
  banda.addEventListener('pointermove', (e) => { if (vivo(m)) alMover(m, e); });
  banda.addEventListener('pointerup', (e) => { if (vivo(m)) alSoltar(m, e, true); });
  banda.addEventListener('pointercancel', (e) => { if (vivo(m)) alSoltar(m, e, false); });
  // Captura perdida sin `pointerup` (otra ventana, el sistema): como un cancel.
  // Tras un `pointerup` llega también, pero el puntero ya no está apuntado.
  banda.addEventListener('lostpointercapture', (e) => { if (vivo(m)) alSoltar(m, e, false); });
  banda.addEventListener('pointerleave', (e) => {
    if (!vivo(m) || e.pointerType === 'touch' || m.punteros.size) return;
    if (m.origenCursor === 'puntero') ponerCursor(m, -1, 'puntero');
  });
  banda.addEventListener('wheel', (e) => { if (vivo(m)) alRodar(m, e); }, { passive: false });
  banda.addEventListener('keydown', (e) => {
    if (!vivo(m)) return;
    const atajo = resolverMapa(e);
    if (!atajo) return;
    e.preventDefault();
    // Si no, el manejador global de main.js cambiaría de canción con →.
    e.stopPropagation();
    alTeclear(m, atajo.accion);
  });
  banda.addEventListener('focus', () => {
    if (!vivo(m) || m.cursor >= 0 || !banda.matches(':focus-visible')) return;
    ponerCursor(m, clamp(m.rango.desde, 0, m.total - 1), 'teclado');
  });
  banda.addEventListener('blur', () => {
    if (vivo(m) && m.origenCursor === 'teclado') ponerCursor(m, -1, 'teclado');
  });
}

function alPulsar(m, e) {
  m.ultimoPuntero = e.pointerType;
  if (e.pointerType !== 'touch' && e.button !== 0) return;
  m.banda.setPointerCapture(e.pointerId);
  m.punteros.set(e.pointerId, { x0: e.clientX, y0: e.clientY, x: e.clientX, y: e.clientY });
  clearTimeout(m.tiempoDedo);
  if (m.punteros.size === 2) {
    m.arrastre = false;
    m.banda.classList.remove('arrastrando');
    pararZoom(m);
    const { x, d } = puntoYDistancia(m);
    m.pellizco = { ventana: m.ventana, x0: x, d0: d };
    return;
  }
  if (m.punteros.size !== 1) return;
  m.arrastre = false;
  m.gestoAnulado = false;
  m.ultimoIr = -1;
  if (e.pointerType === 'touch') ponerCursor(m, discoBajo(m, e), 'puntero');
}

function alMover(m, e) {
  m.ultimoPuntero = e.pointerType;
  const p = m.punteros.get(e.pointerId);
  if (!p) {
    ponerCursor(m, discoBajo(m, e), 'puntero');
    return;
  }
  p.x = e.clientX;
  p.y = e.clientY;
  if (m.pellizco) {
    if (m.punteros.size !== 2) return;
    const { x, d } = puntoYDistancia(m);
    m.ventana = Mapa.pellizco({ ventana: m.pellizco.ventana, total: m.total, ancho: m.ancho, x0: m.pellizco.x0, x1: x, d0: m.pellizco.d0, d1: d });
    pedirFotograma(m);
    return;
  }
  if (m.gestoAnulado) return;
  const i = discoBajo(m, e);
  ponerCursor(m, i, 'puntero');
  if (!m.arrastre && Math.hypot(p.x - p.x0, p.y - p.y0) > UMBRAL_ARRASTRE) {
    m.arrastre = true;
    m.banda.classList.add('arrastrando');
  }
  if (m.arrastre && i !== m.ultimoIr) {
    m.ultimoIr = i;
    irAlDisco(m, i, { suave: false });
  }
}

// `clic` es falso con `pointercancel`: el navegador se quedó el gesto.
function alSoltar(m, e, clic) {
  if (!m.punteros.delete(e.pointerId)) return;
  if (m.pellizco) {
    // Al levantar uno de los dos termina, y el que queda no arrastra.
    m.pellizco = null;
    m.gestoAnulado = true;
  }
  if (m.punteros.size) return;
  if (clic && !m.gestoAnulado) {
    if (!m.arrastre) irAlDisco(m, m.cursor, { suave: true, destello: true });
    else if (m.rejilla && m.rejilla.children[m.ultimoIr]) destellar(m, m.rejilla.children[m.ultimoIr]);
  }
  m.arrastre = false;
  m.gestoAnulado = false;
  m.banda.classList.remove('arrastrando');
  if (e.pointerType === 'touch') {
    clearTimeout(m.tiempoDedo);
    m.tiempoDedo = setTimeout(() => {
      if (vivo(m) && m.origenCursor === 'puntero') ponerCursor(m, -1, 'puntero');
    }, TIEMPO_BOCADILLO_DEDO);
  }
  pedirFotograma(m);
}

// La rueda no anima y corta una animación de zoom que estuviera en marcha;
// la rueda sola es el scroll de la página.
function alRodar(m, e) {
  if (e.ctrlKey) {
    e.preventDefault();
    pararZoom(m);
    const ancla = Mapa.posicionEnX(xEnLienzo(m, e), m.ventana, m.ancho);
    m.ventana = Mapa.acercar(m.ventana, Mapa.factorDeRueda(e.deltaY, e.deltaMode, m.ancho), ancla, m.total, m.ancho);
    pedirFotograma(m);
    return;
  }
  // Sin Mayús, solo un gesto sobre todo horizontal mueve el mapa: el
  // trackpad mezcla algo de deltaX en el scroll vertical de la página.
  const horizontal = Math.abs(e.deltaX) > Math.abs(e.deltaY) ? e.deltaX : 0;
  const h = e.shiftKey ? (e.deltaX || e.deltaY) : horizontal;
  if (!h || !Mapa.zoomPosible(m.ventana, m.total, m.ancho).alejar) return;
  e.preventDefault();
  pararZoom(m);
  m.ventana = Mapa.desplazar(m.ventana, Mapa.desplazamientoDeRueda(h, e.deltaMode, m.ventana, m.ancho), m.total);
  pedirFotograma(m);
}

function alTeclear(m, accion) {
  const r = Mapa.aplicarAccion(accion, {
    cursor: m.cursor, ventana: m.ventana, rango: m.rango, total: m.total, ancho: m.ancho, inicios: m.inicios,
  });
  ponerCursor(m, r.cursor, 'teclado');
  if (r.animar) animarVentana(m, r.ventana);
  else if (r.ventana !== m.ventana) {
    pararZoom(m);
    m.ventana = r.ventana;
  }
  if (r.ir) irAlDisco(m, r.cursor, { suave: true, destello: true });
  pedirFotograma(m);
}

// Lo que pasa en la pista de zoom no llega a la banda.
function engancharPista(m) {
  const { pista, banda } = m;
  pista.addEventListener('pointerdown', (e) => {
    e.stopPropagation();
    if (!vivo(m) || (e.pointerType !== 'touch' && e.button !== 0)) return;
    if (e.target.closest('.mapa-zoom-tirador')) {
      pararZoom(m);
      pista.setPointerCapture(e.pointerId);
      banda.classList.add('moviendo-zoom');
      m.tirando = { id: e.pointerId, x0: e.clientX, left0: Mapa.tirador(m.ventana, m.total, pista.clientWidth).left };
      return;
    }
    const x = e.clientX - pista.getBoundingClientRect().left;
    animarVentana(m, Mapa.centrarEn(m.ventana, (x / pista.clientWidth) * m.total, m.total));
  });
  pista.addEventListener('pointermove', (e) => {
    e.stopPropagation();
    if (!vivo(m) || !m.tirando || m.tirando.id !== e.pointerId) return;
    const left = m.tirando.left0 + e.clientX - m.tirando.x0;
    m.ventana = Mapa.ventanaDesdeTirador(left, pista.clientWidth, m.ventana, m.total);
    pedirFotograma(m);
  });
  const soltar = (e) => {
    e.stopPropagation();
    if (!m.tirando || m.tirando.id !== e.pointerId) return;
    m.tirando = null;
    banda.classList.remove('moviendo-zoom');
  };
  pista.addEventListener('pointerup', soltar);
  pista.addEventListener('pointercancel', soltar);
}

function engancharCabecera(m) {
  m.cabecera.addEventListener('click', (e) => {
    if (!vivo(m)) return;
    const botonModo = e.target.closest('[data-mapa-modo]');
    if (botonModo) {
      if (botonModo.dataset.mapaModo !== m.modo) cambiarModo(m, botonModo.dataset.mapaModo);
      return;
    }
    const botonZoom = e.target.closest('[data-mapa-zoom]');
    if (!botonZoom) return;
    const accion = botonZoom.dataset.mapaZoom;
    if (accion === 'todo') {
      animarVentana(m, Mapa.ventanaCompleta(m.total));
      return;
    }
    const factor = accion === 'acercar' ? Mapa.FACTOR_BOTON : 1 / Mapa.FACTOR_BOTON;
    animarVentana(m, Mapa.acercar(m.ventana, factor, Mapa.anclaDeBotones(m.ventana, m.rango), m.total, m.ancho));
  });
}

// --- cambio de modo --------------------------------------------------------

function cambiarModo(m, modo) {
  modoDeSesion = modo;
  if (!Mapa.guardarPreferencia('modo', modo) && !avisoDeGuardadoDado) {
    avisoDeGuardadoDado = true;
    toast(texto('config.errorGuardarMapa'), { error: true });
  }
  const de = (m.columnasFundido || m.columnas).map((c) => c.color);
  m.modo = modo;
  m.columnas = Mapa.columnas(m.lista, modo, m.paleta);
  arrancarFundido(m, de);
  for (const boton of m.cabecera.querySelectorAll('[data-mapa-modo]')) {
    boton.setAttribute('aria-pressed', String(boton.dataset.mapaModo === modo));
  }
  const leyenda = m.cabecera.querySelector('.mapa-leyenda');
  leyenda.innerHTML = leyendaHtml(m.lista, modo);
  leyenda.classList.toggle('larga', modo === 'color');
  pedirFotograma(m);
}
