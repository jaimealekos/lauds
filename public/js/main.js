/* Arranque y enrutado.
 *
 * El enrutado va por hash (#/album/123). No es nostalgia: así el botón de atrás
 * del navegador funciona solo, se puede recargar en cualquier sitio, y sobre
 * todo NO se recarga la página nunca — que es la condición para que la música
 * no se corte al navegar. Ese es el motivo de fondo de casi todo lo que hay
 * aquí: la reproducción manda, y la interfaz se mueve por debajo.
 *
 * Los eventos van por delegación desde tres contenedores. Con retículas de
 * 2.500 álbumes, poner un escuchador por tarjeta sería tirar memoria y tiempo
 * de montaje a la basura.
 */

import { api } from './api.js';
import { state, setIndex, on, emit, resetForSection, artistLabel,
         albumsOf, tracksOf, topTracksOf, favTracksOf, coloresDe,
         alCambiarIndice } from './store.js';
import * as setup from './setup.js';
import * as engine from './engine.js';
import * as bar from './playerbar.js';
import * as V from './views.js';
import * as fav from './favoritos.js';
import * as Ex from './explorador.js';
import * as Busq from './busquedas.js';
import * as Version from './indice-remoto.js';
import { cerrarSiApagado } from './edicion-editor.js';
import { montarEdicion } from './edicion-acciones.js';
import { estaBorrandoDisco, estaBorrandoPista, carpetaEnBorrado, recuperarOperaciones } from './edicion-operaciones.js';
import { recordarPantalla, carpetaAbierta, navegarPorMapa } from './edicion-cambios.js';
import { montarExplorador, apagarExplorador } from './edicion-explorador.js';
import { abrirMoverPista } from './edicion-mover-pista.js';
import { rellenarSoulseek } from './soulseek-opciones.js';
import { I, MARCA_ESTRELLA } from './icons.js';
import { esc, fmtNum, fmtDur, norm } from './fmt.js';
import { toast, openMenu, apagarItemMenu, confirmModal, promptModal, starsHtml, valorar } from './ui.js';
import * as deshacer from './deshacer.js';
import { abrirEditor } from './editor.js';
import { esArrastreDeImagen, cambiarCaratulaDeLista } from './caratula-lista.js';
import { montarReintentos } from './caratulas.js';
import * as P from './playlists.js';
import { abrirApunte } from './apuntes.js';
import { montarArrastre, renumerar, reordenarFilas } from './arrastre.js';
import { montarOrdenInicio } from './inicio-arrastre.js';
import { clicEnSeleccion, SIN_SELECCION } from './seleccion.js';
import { reordenarBloque, movimientosDeOrdenar } from './reordenar.js';
import * as Mapa from './mapa.js';
import * as MapaVista from './mapa-vista.js';
import * as Cfg from './config.js';
import { arrancarSoulseek, esVistaDeBiblioteca } from './soulseek-estado.js';
import * as RV from './radio-vista.js';
import * as RMEM from './radio-memoria.js';
import * as PV from './podcasts-vista.js';
import * as PInt from './podcasts-integracion.js';
import * as SkD from './soulseek-discografia.js';
import * as SkB from './soulseek-bandeja.js';
import * as SkV from './soulseek-descargas.js';
import * as L from './laudstats.js';
import * as Atajos from './atajos.js';
import { VELOCIDADES, SALTO_ATRAS, SALTO_ADELANTE } from './podcasts-motor.js';
import * as Ayuda from './ayuda.js';
import * as Maq from './maquetacion.js';
import * as Ventana from './ventana.js';
import { fijarIdioma, idiomaActual, idiomaDeEtiquetas, idiomaDeParametro,
         aplicarTraducciones, texto, plural } from './idiomas.js';

window.gb = { state, engine };

const $boot = document.getElementById('boot');
const $bootMsg = document.getElementById('boot-msg');
const $bootBar = document.getElementById('boot-bar');
const $bootFill = document.getElementById('boot-bar-fill');
const $app = document.getElementById('app');
const $vista = document.getElementById('vista');
const $in = document.getElementById('vista-in');

let listaRail = 'playlists';
let ordenArtistas = 'az';
let ordenAlbumes = 'nuevo';
let rutaActual = '';
/* Vistas que pintan «Editar» o «⋯» con el módulo Edición encendido: al apagarlo
 * se repintan. */
const VISTAS_CON_EDICION = new Set(['album', 'artista', 'explorador', 'albumes', 'artistas',
  'colecciones', 'coleccion', 'favoritos', 'buscar', 'inicio']);

/* La memoria del Explorador (contrato explorador-memoria): el último hash
 * `#/explorador…` visitado y el scroll con que se salió de su vista. Vive solo
 * en variables de módulo —al recargar se empieza por la raíz—, sin
 * `localStorage`; y `volverPorMenuExplorador` marca la ÚNICA vuelta que
 * restaura el scroll, la del enlace del menú (las migas y las tarjetas abren
 * arriba, como siempre). */
let posicionExplorador = '';
let scrollExplorador = 0;
let volverPorMenuExplorador = false;

/* Las búsquedas recientes (contrato busquedas-recientes). El almacén se lee al
 * arrancar y, si `localStorage` no deja ni mirarlo (ventana privada), la lista
 * vive solo en memoria. `busquedaEnCurso` es el texto de la búsqueda viva, para
 * anotarlo al abrir un resultado; `abandonarBusqueda` marca salir de `#/buscar`
 * por Esc, por la cruz o vaciando la caja, que es abandonar y no buscar. */
let almacenRecientes = null;
try { almacenRecientes = localStorage; } catch { almacenRecientes = null; }
let busquedasRecientes = almacenRecientes ? Busq.leer(almacenRecientes) : [];
let busquedaEnCurso = '';
let abandonarBusqueda = false;
let $recientes = null;
let $recientesLista = null;
let recientesVisibles = [];
let marcadaReciente = -1;

/* Pestaña y tope de «Más escuchadas / Favoritas», en la ficha de un artista.
 * Viven aquí y no en el hash a propósito —el estado es de la vista, no de la
 * dirección— y se reinician cada vez que se entra de nuevo en un artista (ver
 * `enrutar`), para que Más escuchadas sea siempre lo primero que se ve. */
let pestanaTop = 'top';
let topeTop = 5;

/* La máscara de la estrella baja a CSS desde icons.js, que es donde vive la
 * geometría: la marca de nota de cada fila la pinta el CSS con ella, y así no
 * hay una segunda copia del dibujo esperando a que las dos se separen. */
document.documentElement.style.setProperty('--marca-estrella', MARCA_ESTRELLA);

// El idioma se fija en cuanto corre el módulo, antes de pintar. Solo dentro
// del .exe manda el parámetro «idioma» que pone la carcasa; en el navegador,
// navigator.languages.
const deCarcasa = window.laudsCarcasa === true
  ? idiomaDeParametro(new URLSearchParams(location.search).get('idioma'))
  : null;
fijarIdioma(deCarcasa || idiomaDeEtiquetas(navigator.languages));
document.documentElement.lang = idiomaActual();
aplicarTraducciones(document);

boot();

async function boot() {
  let meta;
  try { meta = await api.meta(); }
  catch (err) { errorArranque(texto('boot.sinServidor', { error: err.message }), boot); return; }

  state.meta = meta;
  if (!meta.signedIn) {
    $boot.classList.add('fuera');
    setup.show(() => { $boot.classList.remove('fuera'); boot(); });
    return;
  }
  document.getElementById('setup').hidden = true;

  const secciones = meta.sections || [];
  if (!secciones.length) {
    errorArranque(meta.sectionsError
      ? texto('boot.errorSecciones', { error: meta.sectionsError })
      : texto('boot.sinBibliotecas'), boot, volverAlAsistente);
    return;
  }
  const guardada = parseInt(localStorage.getItem('gb-section'), 10);
  state.sectionId = secciones.some(s => s.id === guardada) ? guardada : secciones[0].id;

  try { await cargarBiblioteca(state.sectionId); }
  catch (err) { errorArranque(texto('app.errorCargarBiblioteca', { error: err.message }), boot); return; }

  try { await refrescarListas(); } catch { /* la biblioteca ya vale sin ellas */ }

  $app.hidden = false;
  Ventana.montarBarraVentana();
  engine.init();
  bar.init();
  /* Abrir no es empezar de cero: se rehace la última reproducción, cargada y
   * en el segundo en que se quedó, pero en pausa. Va después de `bar.init()`
   * para que la barra ya esté escuchando los eventos que dispara. */
  engine.restaurar();
  pintarNav();
  pintarSecciones(secciones);
  pintarUsuario();
  /* Sin `await`: si tarda no puede retrasar la interfaz. Solo hace algo en la
   * carcasa, y deja los ajustes en la caché del módulo. Cuando resuelve, la
   * decisión pura `debeBuscarAlArrancar` dice si toca buscar música nueva;
   * `buscarMusicaNueva` es local para no crear un import circular entre
   * main.js y config.js. */
  Cfg.arrancarAjustes().then((ajustes) => {
    arrancarSoulseek();
    /* Avisos de podcasts (P20): uno al arrancar y luego cada
     * `podcastsMinutosRefresco`. Con el módulo apagado no arranca. */
    PInt.ajustarAvisos(ajustes);
    /* El grupo de Soulseek de la barra, una sola vez y después de arrancar el
     * sondeo (el módulo puede estar apagado: nace `hidden`). */
    SkB.montarBandeja();
    /* La búsqueda del arranque se calla si no ha entrado nada: avisar de eso en
     * cada apertura es ruido. Pulsando el botón a mano el aviso sí sale. */
    if (Cfg.debeBuscarAlArrancar(ajustes, window.laudsCarcasa === true)) {
      buscarMusicaNueva({ silenciosoSinNovedad: true });
    }
  });
  ponerTamTarjeta(tamGuardado());
  montarEventos();
  enrutar();
  vigilarVersionDelIndice();

  $boot.classList.add('fuera');
  setTimeout(() => { $boot.hidden = true; }, 380);
}

let seqCarga = 0;
async function cargarBiblioteca(sectionId) {
  const seq = ++seqCarga;
  $bootMsg.textContent = texto('boot.cargandoBiblioteca');
  const timer = setInterval(async () => {
    try {
      const st = await api.libraryStatus(sectionId);
      if (seq !== seqCarga) return;
      if (st.building && st.progress && st.progress.total) {
        $bootBar.hidden = false;
        $bootFill.style.width = Math.round((st.progress.done / st.progress.total) * 100) + '%';
        $bootMsg.textContent = st.progress.phase === 'tracks'
          ? texto('boot.indexando', { hecho: fmtNum(st.progress.done), total: fmtNum(st.progress.total) })
          : texto('boot.indexandoAlbumes');
      }
    } catch { }
  }, 700);
  try {
    const payload = await api.libraryIndex(sectionId);
    if (seq !== seqCarga) return false;
    setIndex(payload);
    if (Cfg.ajustesAhora()?.edicionActivo) recuperarOperaciones({ navegar: navegarPorMapa });
    return true;
  } finally { clearInterval(timer); $bootBar.hidden = true; }
}

function errorArranque(msg, reintentar, alAsistente) {
  $boot.hidden = false; $boot.classList.remove('fuera');
  $bootBar.hidden = true; $bootMsg.textContent = msg;
  quitarBotonesArranque();
  const b = document.createElement('button');
  b.id = 'boot-retry'; b.className = 'btn'; b.textContent = texto('boot.reintentar');
  b.addEventListener('click', () => { quitarBotonesArranque(); $bootMsg.textContent = texto('shell.cargando'); reintentar(); });
  $bootMsg.after(b);
  if (!alAsistente) return;
  const v = document.createElement('button');
  v.id = 'boot-asistente'; v.className = 'btn'; v.textContent = texto('boot.volverAsistente');
  v.addEventListener('click', () => { quitarBotonesArranque(); alAsistente(); });
  b.after(v);
}

function quitarBotonesArranque() {
  for (const id of ['boot-retry', 'boot-asistente']) document.getElementById(id)?.remove();
}

/* Un servidor sin bibliotecas de música no se arregla reintentando: desde el
 * asistente se puede entrar con otra cuenta o elegir otro servidor. */
function volverAlAsistente() {
  $boot.classList.add('fuera');
  setup.show(() => { $boot.classList.remove('fuera'); $bootMsg.textContent = texto('shell.cargando'); boot(); });
}

async function refrescarListas() {
  const [pl, col] = await Promise.allSettled([
    /* La versión de la carátula sale del `updatedAt` de Plex y se estampa aquí;
     * así, al recargar, la URL versionada sigue siendo la misma y no la de la
     * caché inmutable (tarea 30). */
    api.playlists().then(d => {
      state.playlists = (d.playlists || []).map((p) => ({ ...p, artV: P.versionCaratula(p) }));
      return state.playlists;
    }),
    api.collections(state.sectionId).then(d => {
      state.collections = (d.collections || []).map((c) => ({ ...c, artV: P.versionCaratula(c) }));
    }),
  ]);
  /* Una marca de una playlist que ya no existe en Plex se ignora al pintar y
   * se purga aquí, en cuanto se sabe qué hay de verdad. La purga solo corre si
   * la petición fue bien y la lista NO viene vacía: con la petición fallida o
   * con una lista vacía por error, borraría TODAS las marcas. */
  if (pl.status === 'fulfilled' && pl.value.length) {
    const claves = clavesApuntes();
    const vivas = P.purgarApuntes(claves, state.playlists);
    if (vivas.length !== claves.length) {
      Cfg.guardarAjustes({ apuntesClaves: vivas })
        .catch((err) => console.warn(`No se pudieron purgar los apuntes: ${err.message}`));
    }
  }
  pintarRail();
  if (pl.status === 'rejected') throw pl.reason;
}

// ------------------------------------------------------------------- barra izq

function nav() {
  const ajustes = Cfg.ajustesAhora();
  const entradas = Cfg.filaRadioNav([
    ['inicio', texto('app.navInicio'), 'casa'],
    ['artistas', texto('vista.tituloArtistas'), 'micro'],
    ['albumes', texto('vista.tituloAlbumes'), 'disco'],
    ['playlists', texto('shell.playlists'), 'lista'],
    ['colecciones', texto('shell.colecciones'), 'cajas'],
    ['favoritos', texto('favoritos.tituloPagina'), 'estrella'],
    ['explorador', texto('explorador.tituloPagina'), 'carpeta'],
  ], ajustes);
  // La fila «Podcasts» va tras «Radio», con el contador de Novedades; el
  // ajuste que lo apaga lo decide `filaNavPodcasts` (puro y probado).
  return PV.filaNavPodcasts(entradas, ajustes, PV.nuevosPodcasts());
}

function pintarNav() {
  document.getElementById('nav').innerHTML = nav().map(([r, t, ic, cuenta]) =>
    `<a class="nav-item" data-ruta="${r}" href="#/${r}">${I[ic]}<span>${t}</span>${cuenta ? `<span class="pod-cuenta" aria-hidden="true">${esc(cuenta > 99 ? '99+' : String(cuenta))}</span>` : ''}</a>`).join('');
}

function marcarNav() {
  const base = (location.hash.slice(2).split('/')[0]) || 'inicio';
  for (const el of document.querySelectorAll('.nav-item')) {
    el.classList.toggle('on', el.dataset.ruta === base);
  }
  /* El enlace del Explorador apunta a donde se estaba —o a la raíz, ya dentro—
   * para que el menú sea siempre el camino corto: ver `hrefDelMenu`. */
  const $explorador = document.querySelector('.nav-item[data-ruta="explorador"]');
  if ($explorador) $explorador.href = Ex.hrefDelMenu(location.hash, posicionExplorador);
}

function pintarRail() {
  const $l = document.getElementById('rail-lista');
  const lista = listaRail === 'playlists' ? state.playlists : state.collections;
  for (const b of document.querySelectorAll('#rail-tabs button')) {
    b.classList.toggle('on', b.dataset.lista === listaRail);
  }
  document.getElementById('rail-nuevo').title =
    listaRail === 'playlists' ? texto('shell.nuevaPlaylist') : texto('app.railTituloNuevaColeccion');
  const tipo = listaRail === 'playlists' ? 'playlist' : 'coleccion';

  /* Con el módulo «Apuntes» encendido y al menos una playlist marcada, las de
   * trabajo salen al final tras una línea, en su sección plegable. Sin marcas o
   * con el módulo apagado, todo como siempre. */
  if (listaRail === 'playlists' && apuntesActivo()) {
    const { normales, apuntes } = P.partirPlaylists(lista, clavesApuntes());
    if (apuntes.length) {
      const cabecera = normales.length
        ? normales.map((p) => fichaRail(p, tipo, false)).join('')
        : `<div class="rail-vacio">${texto('app.railSinPlaylists')}</div>`;
      $l.innerHTML = cabecera + seccionApuntes(apuntes);
      marcarRail();
      return;
    }
  }

  if (!lista.length) {
    $l.innerHTML = `<div class="rail-vacio">${listaRail === 'playlists'
      ? texto('app.railSinPlaylists') : texto('app.railSinColecciones')}</div>`;
    return;
  }
  $l.innerHTML = lista.map((p) => fichaRail(p, tipo, false)).join('');
  marcarRail();
}

/* Los ajustes de ahora, o null si todavía no se han leído. El módulo Apuntes y
 * sus claves salen de aquí. */
function ajustesApuntes() { return Cfg.ajustesAhora(); }
function apuntesActivo() { const a = ajustesApuntes(); return !!(a && a.apuntesActivo); }
function clavesApuntes() { return P.clavesDeApuntes(ajustesApuntes()); }

/* Una fila del carril. `apunte` es una playlist de trabajo: miniatura más
 * pequeña y fila más baja. Todas las filas llevan la cifra a la derecha. */
function fichaRail(p, tipo, apunte) {
  const cover = p.subiendo
    ? `<img class="rail-cover" alt="" src="${p.subiendo}">`
    : p.thumb
      ? `<img class="rail-cover" loading="lazy" alt="" src="${P.urlCaratulaLista(p, 70, 70)}">`
      : `<span class="rail-cover">${tipo === 'coleccion' ? I.disco : I.musica}</span>`;
  const nombre = `<span class="rail-fila-t">${esc(p.title)}</span>`;
  const unidad = tipo === 'coleccion' ? plural('vista.albumes', p.leafCount) : plural('vista.pistas', p.leafCount);
  /* La cifra va dentro del bloque del nombre para alinearse con él por la
   * línea base: centrada aparte, la letra pequeña queda más alta. */
  const cifra = `<span class="rail-fila-num num">${fmtNum(p.leafCount)}<span class="vh"> ${unidad}</span></span>`;
  const bloqueNombre = `<span class="rail-fila-n">${nombre}${cifra}</span>`;
  return `<a class="rail-fila${apunte ? ' apunte' : ''}${p.subiendo ? ' subiendo' : ''}" href="#/${tipo}/${p.key}" data-lista-key="${p.key}">${cover}${bloqueNombre}</a>`;
}

/* La sección plegable «Apuntes», con su estado recordado por aparato. Si la
 * playlist abierta está dentro, la cabecera lleva `contiene-on`. */
function seccionApuntes(apuntes) {
  const abierto = leerApuntesAbierto();
  const n = apuntes.length;
  const abiertaDentro = location.hash.startsWith('#/playlist/')
    && apuntes.some((p) => p.key === +location.hash.slice(11).split('/')[0]);
  return `<div class="rail-apuntes" data-abierto="${abierto ? 'true' : 'false'}">
    <div class="rail-apuntes-sep" role="separator"></div>
    <button type="button" class="rail-apuntes-cab${abiertaDentro ? ' contiene-on' : ''}" id="rail-apuntes-cab" aria-expanded="${abierto ? 'true' : 'false'}" aria-controls="rail-apuntes-lista">
      ${I.chevR}<span class="rail-apuntes-t">${texto('apuntesPl.nombre')}</span>
      <span class="rail-apuntes-n num">${fmtNum(n)}<span class="vh"> ${plural('apuntesPl.num', n)}</span></span>${abiertaDentro ? `<span class="vh">${texto('apuntesPl.contieneAbierta')}</span>` : ''}
    </button>
    <div class="rail-apuntes-caja"><div class="rail-apuntes-lista" id="rail-apuntes-lista" role="group" aria-labelledby="rail-apuntes-cab">
      ${apuntes.map((p) => fichaRail(p, 'playlist', true)).join('')}
    </div></div>
  </div>`;
}

function leerApuntesAbierto() {
  try { return localStorage.getItem('gb-apuntes-abierto') === '1'; } catch { return false; }
}
function guardarApuntesAbierto(abierto) {
  try { localStorage.setItem('gb-apuntes-abierto', abierto ? '1' : '0'); } catch { /* ventana privada */ }
}

/* Abre o cierra la sección «Apuntes» y recuerda el estado. */
function alternarApuntes() {
  const caja = document.querySelector('.rail-apuntes');
  if (!caja) return;
  const abierto = caja.dataset.abierto !== 'true';
  caja.dataset.abierto = abierto ? 'true' : 'false';
  const cab = caja.querySelector('.rail-apuntes-cab');
  if (cab) cab.setAttribute('aria-expanded', abierto ? 'true' : 'false');
  guardarApuntesAbierto(abierto);
  if (abierto) {
    setTimeout(() => {
      const filas = caja.querySelectorAll('.rail-fila.apunte');
      const ultima = filas[filas.length - 1];
      if (ultima) ultima.scrollIntoView({ block: 'nearest', behavior: movimientoReducido() ? 'auto' : 'smooth' });
    }, 240);
  }
}

function movimientoReducido() {
  return typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
}

function marcarRail() {
  const m = location.hash.match(/^#\/(playlist|coleccion)\/(\d+)/);
  for (const el of document.querySelectorAll('[data-lista-key]')) {
    el.classList.toggle('on', !!m && el.dataset.listaKey === m[2]);
  }
}

/* ------------------------------------------------ ancho del carril (tarea 47)
 *
 * El borde que separa el carril del contenido es un tirador: arrastrarlo cambia
 * `--rail`, que es la columna del armazón, así que el contenido gana o cede
 * exactamente lo mismo. Lo puro —la horquilla y las flechas— vive en
 * maquetacion.js; aquí solo se mide el puntero, se aplica la variable y se
 * recuerda el ancho por aparato en `localStorage`. */

/* El ancho del carril solo lo elige el usuario por encima de 1.180 px; por
 * debajo mandan los anchos de serie del CSS (210 px, y el cajón del móvil), así
 * que el valor en línea se quita al cruzar ese corte. */
const CONSULTA_RAIL_LIBRE = '(min-width: 1181px)';
const CONSULTA_MOVIL = '(max-width: 900px)';
let anchoRailUsuario = null;

/* El ancho guardado, o `null` si no hay ninguno válido: así un valor ausente o
 * de fuera de la horquilla no pisa los anchos de serie del CSS. En ventana
 * privada `localStorage` lanza y se contesta que no hay nada guardado. */
function anchoRailGuardado() {
  try {
    const px = parseInt(localStorage.getItem('gb-ancho-rail'), 10);
    return Number.isFinite(px) && px >= Maq.ANCHO_RAIL_MIN && px <= Maq.ANCHO_RAIL_MAX ? px : null;
  } catch { return null; }
}

function guardarAnchoRail() {
  if (anchoRailUsuario == null) return;
  try { localStorage.setItem('gb-ancho-rail', String(anchoRailUsuario)); } catch (err) {
    console.warn(`No se pudo guardar el ancho del carril: ${err.message}`);
  }
}

/* Pone en la página el ancho elegido si el corte lo permite, o deja mandar al
 * CSS si no. */
function pintarAnchoRail() {
  const raiz = document.documentElement.style;
  if (anchoRailUsuario != null && matchMedia(CONSULTA_RAIL_LIBRE).matches) raiz.setProperty('--rail', anchoRailUsuario + 'px');
  else raiz.removeProperty('--rail');
  const t = document.getElementById('rail-tirador');
  const rail = document.getElementById('rail');
  if (t && rail) t.setAttribute('aria-valuenow', String(Maq.limitarAnchoRail(rail.getBoundingClientRect().width)));
}

/* Aplica un ancho y lo deja apuntado en el tirador. Devuelve el que quedó. */
function aplicarAnchoRail(px) {
  anchoRailUsuario = Maq.limitarAnchoRail(px);
  pintarAnchoRail();
  return anchoRailUsuario;
}

function recolocarTrasAncho() {
  cargarMasSiHaceFalta();
  ajustarEstanterias();
}

function montarTiradorCarril() {
  const t = document.getElementById('rail-tirador');
  const rail = document.getElementById('rail');
  if (!t || !rail) return;
  t.setAttribute('aria-valuemin', String(Maq.ANCHO_RAIL_MIN));
  t.setAttribute('aria-valuemax', String(Maq.ANCHO_RAIL_MAX));
  anchoRailUsuario = anchoRailGuardado();
  pintarAnchoRail();
  matchMedia(CONSULTA_RAIL_LIBRE).addEventListener('change', pintarAnchoRail);
  const libre = () => matchMedia(CONSULTA_RAIL_LIBRE).matches;

  let arrastrando = false;
  let inicioX = 0;
  let anchoInicio = 0;
  t.addEventListener('pointerdown', (e) => {
    /* En el móvil el carril es un cajón (el CSS oculta el tirador) y entre
     * 901 y 1.180 px su ancho es fijo. */
    if (e.button !== 0 || !libre() || matchMedia(CONSULTA_MOVIL).matches) return;
    arrastrando = true;
    inicioX = e.clientX;
    anchoInicio = rail.getBoundingClientRect().width;
    t.setPointerCapture(e.pointerId);
    t.classList.add('arrastrando');
    e.preventDefault();
  });
  t.addEventListener('pointermove', (e) => {
    if (!arrastrando) return;
    aplicarAnchoRail(anchoInicio + (e.clientX - inicioX));
  });
  const soltar = (e) => {
    if (!arrastrando) return;
    arrastrando = false;
    t.classList.remove('arrastrando');
    try { t.releasePointerCapture(e.pointerId); } catch { }
    /* El ancho cambia cuántas columnas caben: se recalculan y se guarda al
     * soltar, no en cada píxel del arrastre. */
    guardarAnchoRail();
    recolocarTrasAncho();
  };
  t.addEventListener('pointerup', soltar);
  t.addEventListener('pointercancel', soltar);
  t.addEventListener('dblclick', () => {
    if (!libre()) return;
    aplicarAnchoRail(Maq.ANCHO_RAIL_DEF);
    guardarAnchoRail();
    recolocarTrasAncho();
  });
  t.addEventListener('keydown', (e) => {
    const actual = parseInt(t.getAttribute('aria-valuenow'), 10);
    const nuevo = Maq.anchoRailConTecla(actual, e.key);
    if (nuevo == null) return;
    /* Las flechas del tirador no deben llegar al atajo global de avanzar o
     * retroceder la pista. */
    e.preventDefault();
    e.stopPropagation();
    if (!libre()) return;
    aplicarAnchoRail(nuevo);
    guardarAnchoRail();
    recolocarTrasAncho();
  });
}

let oyenteSecciones = false;

function pintarSecciones(secciones) {
  const $s = document.getElementById('section-switch');
  if (secciones.length < 2) { $s.hidden = true; return; }
  $s.innerHTML = secciones.map(s =>
    `<button data-sec="${s.id}" class="${s.id === state.sectionId ? 'on' : ''}">${esc(s.title)}</button>`).join('');
  // Un solo oyente para todos los repintados: delega, así que sirve para los
  // botones nuevos, y un clic que no cambia de sección no lo gasta.
  if (oyenteSecciones) return;
  oyenteSecciones = true;
  $s.addEventListener('click', async (e) => {
    const b = e.target.closest('[data-sec]');
    if (!b) return;
    const id = +b.dataset.sec;
    if (id === state.sectionId) return;
    state.sectionId = id;
    localStorage.setItem('gb-section', id);
    resetForSection();
    $boot.hidden = false; $boot.classList.remove('fuera');
    try { await cargarBiblioteca(id); } catch (err) { errorArranque(err.message, () => location.reload()); return; }
    await refrescarListas().catch(() => { });
    pintarSecciones(state.meta.sections || []);
    location.hash = '#/inicio';
    enrutar(true);
    $boot.classList.add('fuera');
    setTimeout(() => { $boot.hidden = true; }, 380);
  });
}

function pintarUsuario() {
  const u = state.meta.user;
  const nombre = (u && u.username) || texto('shell.cuenta');
  const $b = document.getElementById('btn-user');
  $b.innerHTML = `<span class="usuario-av">${esc(nombre.slice(0, 1))}</span><span>${esc(nombre)}</span>`;
  $b.addEventListener('click', () => {
    const r = $b.getBoundingClientRect();
    openMenu([
      { label: state.meta.server ? texto('app.menuServidor', { nombre: state.meta.server.name }) : '', header: true },
      { label: texto('app.menuConfiguracion'), icon: 'engranaje', action: () => { location.hash = '#/config'; } },
      { label: texto('app.menuRevisarMetadatos'), icon: 'llave', action: async () => (await import('./doctor.js')).abrir() },
      // Envuelta en flecha: el menú le pasa el evento como primer argumento y
      // no puede colarse como opciones de la búsqueda.
      { label: texto('app.menuBuscarMusicaNueva'), icon: 'buscar', action: () => buscarMusicaNueva() },
      { label: texto('app.menuReindexar'), icon: 'refrescar', action: reindexar },
      { sep: true },
      { label: texto('app.menuAcercaDe'), icon: 'casete', action: async () => (await import('./acerca.js')).abrirAcerca() },
      { sep: true },
      { label: texto('app.cerrarSesion'), icon: 'salir', danger: true, action: cerrarSesion },
    ], r.right - 230, r.bottom + 8, { minWidth: 230 });
  });

  const $st = document.getElementById('btn-stars');
  if (!V.laudstatsDisponible(state.meta)) {
    // Sin base de Plex no hay laudstats: el hueco de la barra se cierra solo.
    $st.hidden = true;
  } else {
    $st.hidden = false;
    $st.innerHTML = I.estrellas;
    $st.addEventListener('click', () => { location.hash = '#/laudstats'; });
  }
}

/* Lo que se espera entre pregunta y pregunta mientras Plex trabaja. Tres
 * segundos es lo que hacía falta para que la bandera `refreshing` llegue a
 * levantarse (ver abajo) y es un sondeo barato para lo que dura un escaneo. */
const ESPERA_SONDEO_MS = 3000;

/* Y el tope de la SEGUNDA espera, la que aguarda a que el recuento de pistas
 * deje de subir. Corto a propósito: si a los noventa segundos Plex sigue
 * metiendo, se reindexa igual con lo que haya —lo que falte entra en el
 * siguiente reindexado— antes que dejar el botón colgado. */
const TOPE_ASENTARSE_MS = 90 * 1000;

/* La bandera `refreshing` se baja cuando Plex termina de RECORRER las carpetas,
 * no cuando termina de meterlo todo: el análisis de los ficheros encontrados
 * sigue después, y el recuento de pistas sube un rato más. Reindexar en ese
 * hueco trae un índice SIN la música nueva, y ahí se queda hasta que caduque:
 * es lo que obligaba a un Ctrl+F5 varios minutos más tarde para verla.
 *
 * Así que después de la bandera se espera a otra cosa: a que el total de pistas
 * de Plex dé dos lecturas seguidas iguales. Si Plex no devuelve el recuento
 * —`pistas` nula—, esto no espera nada y el botón se comporta como antes. */
async function esperarAQuePlexSeAsiente(sectionId) {
  let previo = null;
  const hasta = Date.now() + TOPE_ASENTARSE_MS;
  while (Date.now() < hasta) {
    let estado;
    try { estado = await api.scanStatus(sectionId); } catch { return; }
    if (estado.pistas == null) return;
    if (estado.pistas === previo) return;
    previo = estado.pistas;
    await new Promise(r => setTimeout(r, ESPERA_SONDEO_MS));
  }
}

async function buscarMusicaNueva({ silenciosoSinNovedad = false } = {}) {
  /* Busca música nueva en la biblioteca de Plex. Primero dispara el escaneo
   * (que detecta archivos nuevos), espera a que termine, y entonces reindexa.
   * Reindexar sin escanear primero no sirve con música recién copiada: Plex
   * no la ha visto todavía. Son dos operaciones distintas, en este orden. */
  toast(texto('app.buscandoMusicaNueva'));
  const albumesAntes = state.albums.length;
  const pistasAntes = state.tracks.length;
  try {
    // Mira primero el estado: si Plex ya está escaneando, no dispara otro.
    let status = await api.scanStatus(state.sectionId);
    if (!status.escaneando) {
      await api.scanLibrary(state.sectionId);
    }

    // Sondea el estado cada 3 segundos hasta que termine, con tope de 10 min.
    const topeMs = 10 * 60 * 1000;
    const inicioMs = Date.now();
    while (Date.now() - inicioMs < topeMs) {
      /* Se espera ANTES de preguntar, no después. Plex contesta 200 al refresh
       * en el acto, pero tarda un momento en levantar su bandera `refreshing`:
       * preguntar sin esperar puede leer un «no está escaneando» que en realidad
       * es «todavía no ha empezado», y entonces se reindexaría sin la música
       * nueva, que es justo el fallo que este botón viene a arreglar. */
      await new Promise(r => setTimeout(r, ESPERA_SONDEO_MS));
      status = await api.scanStatus(state.sectionId);
      if (!status.escaneando) break;
    }

    if (status.escaneando) {
      // Se agotó el tope de espera, pero no es un error: la biblioteca es grande.
      toast(texto('app.plexSigueBuscando'), { error: false });
      return;
    }

    // Bajada la bandera, Plex todavía puede estar metiendo lo que ha encontrado.
    await esperarAQuePlexSeAsiente(state.sectionId);

    // El escaneo terminó: reindexa como lo hace el botón de reindexar.
    const payload = await api.libraryIndex(state.sectionId, true);
    setIndex(payload);
    await enrutar(true);
    /* Y se dice lo que ha entrado de verdad, no un «actualizada» que vale igual
     * para todo. Además de ser lo que uno quiere saber, es el diagnóstico: si
     * el disco que se acaba de copiar no aparece y aquí pone que no ha entrado
     * nada, el índice llegó sin él; si pone que sí y no se ve, el fallo está en
     * el pintado. Sin esto no se distingue una cosa de la otra. */
    const discos = state.albums.length - albumesAntes;
    const pistas = state.tracks.length - pistasAntes;
    /* Quien decide el texto es config.js; si devuelve null —búsqueda del
     * arranque sin novedad— no se avisa de nada. */
    const aviso = Cfg.avisoDeBusqueda({ pistas, discos, silenciosoSinNovedad });
    if (aviso !== null) toast(aviso);
  } catch (err) { toast(texto('app.errorGenerico', { error: err.message }), { error: true }); }
}

async function reindexar() {
  try {
    const aplicado = await Version.conIndiceEnCamino(async () => {
      toast(texto('app.reindexandoSegundoPlano'));
      const payload = await api.libraryIndex(state.sectionId, true);
      setIndex(payload);
      await enrutar(true);
      toast(texto('app.bibliotecaActualizada'));
      return true;
    });
    if (!aplicado) return;
  } catch (err) { toast(texto('app.errorReindexar', { error: err.message }), { error: true }); }
}

/* El índice del servidor cambia también sin que esta pestaña lo pida: Plex
 * incorpora una descarga, otra pestaña reindexa, una edición publica. Antes
 * solo se refrescaba al terminar un trabajo de Soulseek, y aun así solo si la
 * vista era de biblioteca. Ahora se pregunta cada minuto —con la página
 * visible— y al volver a ella una versión barata; si la marca de la última
 * reconstrucción cambió, se pide el índice, se aplica y, solo si la vista lo
 * usa, se repinta sin mover el scroll ni perder la selección. Si no era de
 * biblioteca, el índice nuevo se queda cargado para cuando se entre. */
let comprobandoVersionIndice = false;

function vigilarVersionDelIndice() {
  setInterval(comprobarVersionDelIndice, Version.INTERVALO_VERSION_MS);
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) comprobarVersionDelIndice();
  });
}

async function comprobarVersionDelIndice() {
  if (document.hidden || comprobandoVersionIndice) return;
  comprobandoVersionIndice = true;
  try {
    // Se puede cambiar de sección a mitad: lo que llegue de la anterior no vale.
    const seccion = state.sectionId;
    const remota = Version.builtAtDe(await api.libraryVersion(seccion));
    if (state.sectionId !== seccion) return;
    if (!Version.esVersionNueva(remota, Version.builtAtDe(state.indexMeta))) return;
    await Version.conIndiceEnCamino(async () => {
      const seleccion = seleccionActual();
      const payload = await api.libraryIndex(seccion);
      if (state.sectionId !== seccion) return false;
      setIndex(payload);
      if (esVistaDeBiblioteca(location.hash)) {
        document.dispatchEvent(new CustomEvent('lauds:enrutar'));
        restaurarSeleccion(seleccion);
      }
      return true;
    });
  } catch (error) {
    console.warn('gb-indice: version check failed', error);
  } finally {
    comprobandoVersionIndice = false;
  }
}

/* Fotos de la selección antes de repintar. Se guardan la clave y el contexto
 * de cada fila —los mismos datos con los que se pinta— y además los nodos que
 * había en ese momento: durante la transición siguen en el DOM y no valen como
 * destino de la selección nueva. */
function seleccionActual() {
  podarSeleccion();
  const describir = (fila) => (fila
    ? { clave: fila.dataset.pista || '', ctx: fila.dataset.ctx || '' }
    : null);
  return {
    filas: seleccionadas.map(describir),
    ancla: describir(filaAncla),
    antiguas: new Set($in.querySelectorAll('.pista[data-pista]')),
  };
}

/* La vista se escribe dentro de `startViewTransition`, que puede tardar varios
 * fotogramas, y una playlist vuelve a pedir sus pistas en cuanto se vacían las
 * cachés: se busca la fila nueva hasta encontrarla y, si la lista cambió tanto
 * que ya no está —o el usuario se fue a otra vista—, la selección se queda
 * vacía como antes. */
const REINTENTOS_SELECCION = 180;

function restaurarSeleccion(estado) {
  if (!estado || !estado.filas.length) return;
  const ruta = location.hash;
  const buscar = (buscada) => [...$in.querySelectorAll('.pista[data-pista]')]
    .find((fila) => !estado.antiguas.has(fila) &&
      fila.dataset.pista === buscada.clave &&
      (fila.dataset.ctx || '') === buscada.ctx);
  const intentar = (intentos) => {
    if (location.hash !== ruta) return;
    const filas = estado.filas.map(buscar).filter(Boolean);
    if (filas.length) {
      aplicarSeleccion(filas, (estado.ancla && buscar(estado.ancla)) || filas[0]);
      return;
    }
    if (intentos > 0) requestAnimationFrame(() => intentar(intentos - 1));
  };
  requestAnimationFrame(() => intentar(REINTENTOS_SELECCION));
}

/* Un refresco de metadatos a la vez: Plex tarda y el botón se quedaría
 * encolando peticiones. La bandera es de módulo; el botón pulsado queda
 * deshabilitado mientras dura. */
let refrescoMetadatosEnMarcha = false;

/* El botón de refresco del disco tal como esté pintado ahora mismo. Tras
 * repintar, el botón es otro elemento, así que se vuelve a buscar. */
function botonRefresco(bk) {
  return document.querySelector(`[data-refrescar-album="${bk}"]`);
}

async function refrescarMetadatosDeDisco(bk, boton) {
  if (refrescoMetadatosEnMarcha) return;
  refrescoMetadatosEnMarcha = true;
  if (boton) boton.disabled = true;
  toast(texto('app.refrescandoMetadatos'));
  try {
    await api.refrescarMetadatos(bk);
    const payload = await api.libraryIndex(state.sectionId, true);
    setIndex(payload);
    await enrutar(true);
    toast(texto('app.metadatosRefrescados'));
  } catch (err) {
    toast(texto('app.errorRefrescarMetadatos', { error: err.message }), { error: true });
  } finally {
    refrescoMetadatosEnMarcha = false;
    if (boton) boton.disabled = false;
    const actual = botonRefresco(bk);
    if (actual) actual.disabled = false;
  }
}

/* Refresco suave (F5 dentro del .exe): vuelve a pedir el índice ya construido
 * —sin `refresh: 1`, que reharía el índice en el servidor—, lo aplica y
 * repinta. No recarga la página: la música vive en ella y una recarga la
 * cortaría. */
async function refrescarSinCortar() {
  try {
    const payload = await api.libraryIndex(state.sectionId);
    setIndex(payload);
    enrutar(true);
  } catch (err) { toast(texto('app.errorRefrescar', { error: err.message }), { error: true }); }
}

async function cerrarSesion() {
  const ok = await confirmModal({
    title: texto('app.cerrarSesion'),
    message: texto('app.cerrarSesionMensaje'),
    okLabel: texto('app.cerrarSesion'), danger: true,
  });
  if (!ok) return;
  await api.signout();
  location.reload();
}

// ---------------------------------------------------------------- enrutado

window.addEventListener('hashchange', () => enrutar());
/* Las operaciones de Edición piden repintar la vista tras reindexar sin
 * importar `enrutar` (edicion-operaciones.js no puede importar main.js). */
/* Antes de repintar: lo seleccionado no se pierde con las filas viejas. */
document.addEventListener('lauds:enrutar', () => restaurarSeleccion(seleccionActual()));
document.addEventListener('lauds:enrutar', () => enrutar(true));
/* Soulseek pide reproducir un disco recién llegado: el mismo camino que `[data-play]`. */
document.addEventListener('lauds:reproducir', (e) => lanzar(e.detail, false));
window.addEventListener('gb-reambientar', () => ambientarRuta());

async function enrutar(forzar = false) {
  const ruta = location.hash.slice(2) || 'inicio';
  const desdeMenuExplorador = volverPorMenuExplorador;
  volverPorMenuExplorador = false;
  if (ruta === rutaActual && !forzar) return;
  /* Repintar la MISMA vista no manda el scroll arriba. Solo se llega aquí con
   * la misma ruta cuando alguien fuerza el repintado —reindexar, buscar música
   * nueva, cambiar el orden de una retícula—, y en esos tres casos subir de
   * golpe es perder de vista justo lo que se estaba mirando. Al cambiar de
   * vista sí, que es lo que se espera de una página nueva. */
  const mismaRuta = ruta === rutaActual;
  const baseAnterior = rutaActual.split('/')[0];
  if (!mismaRuta) {
    // Si se sale del Explorador, se guarda la carpeta que enseñaba (absoluta):
    // es lo que deja saber después si colgaba del disco que se borra.
    recordarPantalla(rutaActual ? '#/' + rutaActual : '', baseAnterior === 'explorador' ? carpetaAbierta() : null);
  }
  rutaActual = ruta;
  const [base, arg] = ruta.split('/');

  /* Un disco que se está borrando ya no existe: cualquier enlace que lo pida
   * (recientes, una URL pegada) avisa y se va a Inicio en vez de pintarlo. Lo
   * mismo con su carpeta en el Explorador. */
  if (base === 'album' && estaBorrandoDisco(arg)) {
    toast(texto('edicion.borrar.enBorrado'), { error: true });
    location.hash = '#/';
    return;
  }
  if (base === 'explorador' && arg) {
    const abs = Ex.absDeRuta(arg);
    if (abs && carpetaEnBorrado(abs)) {
      toast(texto('edicion.borrar.enBorrado'), { error: true });
      location.hash = '#/explorador';
      return;
    }
  }

  /* Se sale de `#/buscar` hacia otra ruta que no es `#/buscar`: se abrió un
   * resultado, así que la búsqueda se da por hecha y se anota. Volver atrás con
   * Esc, con la cruz o vaciando la caja lo marca `montarBuscador` y no cuenta.
   * Al pasar por `buscar` se guarda el texto vivo, que es el que se anota. */
  if (baseAnterior === 'buscar' && base !== 'buscar' && !abandonarBusqueda && busquedaEnCurso) {
    anotarBusqueda(busquedaEnCurso);
  }
  abandonarBusqueda = false;
  if (base === 'buscar') busquedaEnCurso = decodeURIComponent(arg || '');

  /* Dentro del Explorador se apunta a la posición que usará su enlace del menú
   * al salir; al salir de él se guarda el scroll que se estaba mirando. Ese
   * scroll solo se restaura si la vuelta es la del menú, y nunca desde otra
   * ruta del propio Explorador. */
  let scrollPendiente = -1;
  if (base === 'explorador') {
    posicionExplorador = location.hash;
    if (desdeMenuExplorador && baseAnterior !== 'explorador') scrollPendiente = scrollExplorador;
  } else if (baseAnterior === 'explorador') {
    scrollExplorador = $vista.scrollTop;
  }

  cerrarCajon();
  marcarNav(); marcarRail();
  actualizarHistorial();

  const pintar = (html) => {
    // Una respuesta tardía de una ruta ya abandonada no tapa la vista nueva.
    if (ruta !== rutaActual) return;
    /* El repaso de imágenes NO se hace dentro de la transición. Ahí la primera
     * medida fuerza la maquetación entera del árbol recién escrito —854 filas
     * en un capítulo de Favoritos— en el momento más sensible del pintado, y
     * encima para nada: con el pintado suspendido, las filas todavía no están
     * en su sitio definitivo y hay que repetirlo al terminar de todas formas.
     * Sin transición sí se repasa aquí mismo, que es cuando toca. */
    const escribir = (repasar) => {
      $in.innerHTML = html;
      /* Si se repinta la vista del disco mientras hay un refresco en marcha,
       * el botón recién pintado nace habilitado: se vuelve a deshabilitar
       * aquí, que es el único sitio por el que pasa todo pintado. */
      if (refrescoMetadatosEnMarcha && base === 'album') {
        const b = botonRefresco(+arg);
        if (b) b.disabled = true;
      }
      if (!mismaRuta) $vista.scrollTop = 0;
      /* Volver al Explorador por el menú deja la vista donde se estaba: se
       * restaura el scroll con el HTML nuevo ya escrito, que es cuando la
       * carpeta recordada existe en el documento. */
      if (scrollPendiente >= 0) restaurarScrollExplorador(scrollPendiente);
      /* Con fundido, esto corre DENTRO de la transición: el mapa se dibuja
       * con el HTML nuevo ya escrito y la captura de la vista nueva lo lleva
       * pintado, sin franja en blanco mientras dura. Fuera de Álbumes no
       * encuentra la banda y vuelve sin tocar nada. */
      montarMapaAlbumes();
      /* Edición sobre el Explorador (selección, F2, arrastre): también con el
       * HTML nuevo ya escrito, que es cuando existe la rejilla. */
      if (base === 'explorador') montarExplorador($in);
      if (base === 'config') { rellenarSoulseek(); Cfg.rellenarArranqueWindows(); }
      /* Las estanterías del Inicio van aquí, con el HTML nuevo ya escrito: en la
       * rama de `enrutar` el `#recientes`/`#armario` que se encuentran son los
       * VIEJOS —`pintar` escribe dentro de `startViewTransition`—, y «Tus radios»
       * y las filas se perderían. `#recientes` es lo que marca que es el Inicio. */
      if ($in.querySelector('#recientes')) { pedirEstanterias(); RV.montarEstanteriaRadio(); PInt.montarSeguirEscuchando(); }
      /* La sección «Podcasts» de la búsqueda general (#q) se cuelga al final de
       * la vista, ya escrita: el catálogo se pide y se filtra en el navegador
       * con la `norm` de la casa. */
      if (base === 'buscar') PInt.montarBusquedaPodcasts(decodeURIComponent(arg || ''));
      if (repasar) trasPintar();
    };
    /* La transición cruzada es un adorno: si el navegador no puede hacerla
     * —pestaña oculta, o llega otra navegación antes de que termine la
     * anterior— aborta y rechaza sus promesas. Se recogen y se pinta igual;
     * lo que no puede pasar es que un adorno rompa el navegar. */
    if (!document.startViewTransition || document.hidden ||
        matchMedia('(prefers-reduced-motion: reduce)').matches) {
      escribir(true);
      return;
    }
    try {
      /* Mientras dura la transición el pintado está suspendido, así que la
       * comprobación del navegador de qué imágenes perezosas pedir puede
       * dejar filas aplazadas. El repaso va al TERMINAR, que es cuando las
       * filas ya están en su sitio y medirlas dice la verdad. */
      const vt = document.startViewTransition(() => escribir(false));
      vt.ready?.catch(() => { });
      vt.finished?.then(trasPintar).catch(() => { });
      vt.updateCallbackDone?.catch(() => { });
    } catch { escribir(true); }
  };

  if (base === 'buscar') {
    pintar(V.vistaBusqueda(decodeURIComponent(arg || '')));
    V.pintarAmbiente(null);
  } else if (base === 'artistas') {
    pintar(V.vistaArtistas(ordenArtistas)); V.pintarAmbiente(null);
  } else if (base === 'albumes') {
    // El mapa lo montan `escribir` y `trasPintar`, con el HTML nuevo ya puesto.
    pintar(V.vistaAlbumes(ordenAlbumes, { mapa: Mapa.leerPreferencias().visible })); V.pintarAmbiente(null);
  } else if (base === 'playlists') {
    pintar(V.vistaPlaylists()); V.pintarAmbiente(null);
  } else if (base === 'colecciones') {
    pintar(V.vistaColecciones()); V.pintarAmbiente(null);
  } else if (base === 'favoritos') {
    /* `arg` viaja tal cual: puede llevar %XX si es un capítulo de artista, y
     * lo descodifica capitulo(). */
    pintar(arg ? fav.vistaCapitulo(arg) : fav.vistaFavoritos());
    fav.ambientar(arg || null);
  } else if (base === 'explorador') {
    // `arg` es la ruta de la carpeta, codificada entera (ver explorador.js):
    // la descodifica la propia vista, igual que Favoritos con sus capítulos.
    pintar(Ex.vistaExplorador(arg || ''));
    V.pintarAmbiente(null);
  } else if (base === 'radio') {
    /* #/radio y sus subrutas: la lista de emisoras, el historial y los deseos
     * son tres vistas del mismo módulo. Cada una pinta su HTML completo con
     * `pintar` —nunca espera al DOM de la transición—. */
    if (arg === 'historial') {
      await RMEM.verHistorial(pintar);
    } else if (arg === 'deseos') {
      await RMEM.verDeseos(pintar);
    } else {
      await RV.verRadio(pintar);
    }
    V.pintarAmbiente(null);
  } else if (base === 'podcasts') {
    /* #/podcasts y sus rutas: la lista con pestañas, la ficha y el episodio. Con
     * el módulo apagado, a Inicio; en una carga directa los ajustes pueden no
     * haber llegado —el oyente de `lauds:ajustes` vuelve a enrutar—. */
    const aj = Cfg.ajustesAhora();
    if (aj && !aj.podcastsActivo) { location.hash = '#/'; return; }
    await PV.verPodcasts(pintar);
    V.pintarAmbiente(null);
  } else if (base === 'descargar') {
    /* #/descargar/nuevo, /artista/<plexKey>, /mb/<mbid> y /disco/<rgmbid>: con
     * Soulseek apagado, o con una ruta que no existe, se vuelve a Inicio. La
     * ficha de un disco se carga al entrar, para que esta vista no dependa de
     * ella. */
    const r = SkD.rutaDescargar(ruta.slice('descargar/'.length));
    const ajustes = Cfg.ajustesAhora();
    if (!r) { location.hash = '#/'; return; }
    /* En una carga directa o con F5 los ajustes aún no han llegado: no se manda
     * a Inicio. El oyente de `lauds:ajustes` vuelve a enrutar cuando se sabe. */
    if (!ajustes) return;
    if (!ajustes.soulseekActivo) { location.hash = '#/'; return; }
    if (r.tipo === 'disco') {
      try {
        const SkF = await import('./soulseek-ficha.js');
        await SkF.verFicha(r.id, pintar);
      } catch (error) {
        if (ruta !== rutaActual) return;
        pintar(`<div class="nada">${I.x}<div>${esc(texto('app.errorAbrir', { error: error.message }))}</div><button class="btn" id="sk-ficha-reintentar">${esc(texto('soulseek.reintentar'))}</button></div>`);
        document.getElementById('sk-ficha-reintentar')?.addEventListener('click', () => enrutar(true));
        rutaActual = '';
      }
    } else await SkD.verDescargar(r, pintar);
    V.pintarAmbiente(null);
  } else if (base === 'descargas') {
    /* #/descargas: con Soulseek apagado, a Inicio. En una carga directa o con
     * F5 los ajustes aún no han llegado: no se manda a Inicio; el oyente de
     * `lauds:ajustes` vuelve a enrutar cuando se sabe (igual que `descargar`). */
    const ajustes = Cfg.ajustesAhora();
    if (!ajustes) return;
    if (!ajustes.soulseekActivo) { location.hash = '#/'; return; }
    await SkV.verDescargas(pintar, arg);
    V.pintarAmbiente(null);
  } else if (base === 'artista') {
    const ar = state.artistByKey.get(+arg);
    pestanaTop = 'top'; topeTop = 5;
    pintar(V.vistaArtista(+arg, { pestana: pestanaTop, tope: topeTop })); V.pintarAmbiente(ar);
  } else if (base === 'album') {
    const al = state.albumByKey.get(+arg);
    pintar(V.vistaAlbum(+arg));
    V.pintarAmbiente(al || state.artistByKey.get(al ? al.ak : 0));
    V.detallarFormato(+arg);
  } else if (base === 'playlist') {
    await verPlaylist(+arg, pintar);
  } else if (base === 'coleccion') {
    await verColeccion(+arg, pintar);
  } else if (base === 'config') {
    /* Los ajustes se piden aquí (una vez) y `vistaConfig` decide qué se ve
     * según haya carcasa o no. Si la lectura falla, la pantalla sale igual
     * —con el aviso o con el valor por defecto— y el error se avisa. */
    try { await Cfg.leerAjustes(); }
    catch (err) { toast(texto('app.errorLeerAjustesConfig', { error: err.message }), { error: true }); }
    pintar(Cfg.vistaConfig());
    V.pintarAmbiente(null);
  } else if (base === 'laudstats') {
    /* Sin base de Plex no hay estadísticas: la ruta vuelve a Inicio en vez de
     * dejar una pantalla vacía. */
    if (!V.laudstatsDisponible(state.meta)) { location.hash = '#/'; return; }
    /* La pantalla de estadísticas: el armazón de la sección sale de una
     * cadena, como el resto de vistas, y los datos llegan después. */
    L.montarLaudstats();
    pintar(L.vistaLaudstats(arg));
    L.pintarLaudstats(L.normalizarSeccion(arg));
    V.pintarAmbiente(null);
  } else {
    pintar(V.vistaInicio()); V.pintarAmbiente(null);
  }
}

function ambientarRuta() {
  const [base, arg] = (location.hash.slice(2) || 'inicio').split('/');
  if (base === 'album') {
    const al = state.albumByKey.get(+arg);
    V.pintarAmbiente(al || state.artistByKey.get(al ? al.ak : 0));
  } else if (base === 'artista') V.pintarAmbiente(state.artistByKey.get(+arg));
  else V.pintarAmbiente(null);
}

// Cachés de lo que sí hay que pedirle a Plex.
const cachePl = new Map();
const cacheCol = new Map();

/* Qué claves lleva dentro cada lista, SOLO para poder apagar las opciones de
 * «Añadir a…». Es un mapa aparte de `cachePl`/`cacheCol` por una razón que no
 * se ve a la primera: la ficha de una playlist se sirve de `cachePl` sin
 * volver a pedir nada, así que rellenar esa caché para las diez listas al
 * abrir el desplegable congelaría el contenido de TODAS para el resto de la
 * sesión —y la ficha de una playlist se recarga al entrar justamente para no
 * enseñar algo viejo—. Aquí se guarda solo el juego de claves, que es lo único
 * que hace falta para saber si algo ya está dentro, y se olvida en cuanto esa
 * lista cambia. */
const clavesPl = new Map();
const clavesCol = new Map();

function olvidarPlaylist(key) { cachePl.delete(key); clavesPl.delete(key); }

/* Pistas borradas desde Edición: fuera de la cola, y las playlists se vuelven a
 * pedir (Plex ya las ha quitado de ellas) en cuanto se abran. Si estaba sonando
 * una de las borradas, se pasa a la siguiente que quede (o se para). */
document.addEventListener('lauds:pistas-borradas', (e) => {
  engine.quitarPistasDeCola(e.detail.claves);
  engine.saltarPistasBorradas(e.detail.claves);
  cachePl.clear();
  clavesPl.clear();
  if (location.hash.startsWith('#/playlist/')) enrutar(true);
});

/* Un movimiento (o cualquier edición) que cambia claves deja las playlists y
 * colecciones para volver a pedir: Plex vuelve a meter la pista en la playlist
 * con otro identificador de fila (`ii`), así que remapear solo las claves dejaría
 * filas muertas al quitar o mover. La playlist abierta se repinta al momento.
 * El resolver lo usa la cola en el motor; aquí basta con olvidar. */
document.addEventListener('lauds:claves-remapeadas', () => {
  cachePl.clear();
  clavesPl.clear();
  cacheCol.clear();
  clavesCol.clear();
  if (location.hash.startsWith('#/playlist/')) enrutar(true);
});
function olvidarColeccion(key) { cacheCol.delete(key); clavesCol.delete(key); }

/* Las claves de una lista, de donde se puedan sacar más barato: de la ficha
 * que ya esté abierta, del memo de antes, y si no, pidiéndolas. La respuesta
 * de la red se queda en el memo, nunca en la caché de las fichas. */
async function clavesDePlaylist(key) {
  const datos = cachePl.get(key);
  if (datos) return new Set(datos.pistas.map(t => t.k));
  if (clavesPl.has(key)) return clavesPl.get(key);
  const d = await api.playlistItems(key);
  const claves = new Set(d.items.map(t => t.k));
  clavesPl.set(key, claves);
  return claves;
}

async function clavesDeColeccion(key) {
  const items = cacheCol.get(key);
  if (items) return new Set(items.map(a => a.k));
  if (clavesCol.has(key)) return clavesCol.get(key);
  const d = await api.collectionItems(key);
  const claves = new Set(d.items.map(a => a.k));
  clavesCol.set(key, claves);
  return claves;
}

/* Lo mismo pero sin esperar a nadie, para el arrastre: contesta `true`, `false`
 * o `null` cuando no se sabe todavía. `null` no es «no está»: quien pregunta
 * decide, y en el arrastre se decide dejar añadir, que es el lado bueno por el
 * que fallar. Con varias claves, hace falta que TODAS estén ya dentro para
 * que devuelva `true`, porque si falta alguna, soltar ahí seguiría añadiendo
 * lo que falta y no sería solo un duplicado (ver `menuPlaylists`). */
function yaEstanEnPlaylist(key, ks) {
  const datos = cachePl.get(key);
  if (datos) return ks.every(k => datos.pistas.some(t => t.k === k));
  const claves = clavesPl.get(key);
  return claves ? ks.every(k => claves.has(k)) : null;
}

// Hermana de `yaEstanEnPlaylist`, para el arrastre de un álbum a una colección.
function yaEstaEnColeccion(key, bk) {
  const items = cacheCol.get(key);
  if (items) return items.some(a => a.k === bk);
  const claves = clavesCol.get(key);
  return claves ? claves.has(bk) : null;
}

/* Las canciones de un álbum, en el orden del disco, memorizadas mientras dure
 * un mismo gesto. `tracksOf` recorre y ordena las 36.000 pistas del índice, y
 * esto se pregunta una vez POR CADA FILA de la barra al armar el arrastre y
 * otra vez en CADA `pointermove`: sin el memo son decenas de pasadas por
 * segundo sobre el índice entero mientras se mueve el ratón.
 *
 * La comparación es por elemento (`===`), no por clave del álbum, para que
 * valga aunque nadie haya llamado a `marcarDestinosYaEstan`; y se suelta en
 * `olvidarDestinosYaEstan`, al terminar el gesto, para no quedarse con una
 * lista de claves vieja si entretanto se reconstruye el índice. */
let cancionesArrastradas = null;

function cancionesDelAlbumArrastrado(origen, bk) {
  if (!cancionesArrastradas || cancionesArrastradas.origen !== origen) {
    cancionesArrastradas = { origen, claves: tracksOf(bk).map(t => t.k) };
  }
  return cancionesArrastradas.claves;
}

/* Las claves (`data-pista`) que lleva un arrastre. Si el origen es una de las
 * seleccionadas, van TODAS en el orden actual de la pantalla; si no, solo la
 * del origen. Se leen las filas del DOM y no `seleccionadas` a propósito: al
 * reordenar una playlist sin repintar, la lista guardada se queda vieja y el
 * lote viajaría en otro orden que el de la lista. Sin repetidos: una playlist
 * puede traer dos veces la misma pista y el lote no tiene por qué viajar con el
 * duplicado. */
function pistasArrastradas(origen) {
  const sel = podarSeleccion();
  const cont = origen.closest('.pistas');
  const fuente = sel.includes(origen) && cont
    ? [...cont.querySelectorAll('.pista')].filter((f) => sel.includes(f))
    : [origen];
  const claves = [];
  for (const f of fuente) {
    const k = +f.dataset.pista;
    if (!claves.includes(k)) claves.push(k);
  }
  return claves;
}

/* Las filas que viajan juntas al REORDENAR dentro de una playlist: la selección
 * entera —en el orden de la lista— si la fila cogida está en ella, o solo esa
 * fila si no lo está. Es la versión en ELEMENTOS de `pistasArrastradas`, que es
 * lo que necesita arrastre.js para mover el DOM de una vez. */
function filasDeBloque(cont, fila) {
  const sel = podarSeleccion();
  if (!sel.includes(fila)) return [fila];
  return [...cont.querySelectorAll('.pista')].filter((f) => sel.includes(f));
}

/* El rótulo del fantasma cuando se arrastra más de una pista: «8 canciones».
 * Con una sola —o con un álbum— devuelve null y el fantasma pone el título. */
function rotuloFuera(origen) {
  if (origen.dataset.album != null) return null;
  const ks = pistasArrastradas(origen);
  return ks.length > 1 ? `${ks.length} canciones` : null;
}

/* Decide qué listas de la barra valen como destino del arrastre y qué se llevaría
 * cada una. Devuelve `null` si esa lista no vale como destino (ni aunque estuviera
 * vacía); si vale, devuelve un objeto con la lista en sí, las claves que se
 * compararían, el `sabido` de tres valores, y la función para traerlas de Plex.
 *
 * Tres combinaciones válidas:
 * - una PISTA se suelta en una PLAYLIST no inteligente (añade esa pista)
 * - un ÁLBUM se suelta en una COLECCIÓN no inteligente (añade ese álbum)
 * - un ÁLBUM se suelta en una PLAYLIST no inteligente (añade todas sus canciones)
 */
function destinoDeArrastre(origen, key) {
  const bk = origen.dataset.album != null ? +origen.dataset.album : null;

  if (listaRail === 'colecciones') {
    if (bk === null) return null;            // una colección guarda álbumes, no pistas
    const c = state.collections.find(x => x.key === key);
    if (!c || c.smart) return null;
    return {
      lista: c, claves: [bk],
      sabido: yaEstaEnColeccion(key, bk),
      traer: () => clavesDeColeccion(key),
    };
  }

  if (listaRail !== 'playlists') return null;
  const p = state.playlists.find(x => x.key === key);
  if (!p || p.smart) return null;
  const claves = bk === null
    ? pistasArrastradas(origen)
    : cancionesDelAlbumArrastrado(origen, bk);
  if (!claves.length) return null;           // un álbum sin pistas no añade nada
  return {
    lista: p, claves,
    sabido: yaEstanEnPlaylist(key, claves),
    traer: () => clavesDePlaylist(key),
  };
}

/* Un contador de un solo uso, igual que `tokenMenuAñadir` de «Añadir a…» y por
 * el mismo motivo: una respuesta de red que llega después de que el gesto ya
 * ha terminado -soltado, cancelado, o el usuario ya está arrastrando otra
 * cosa- no tiene que poder apagar nada. Se sube al armar el gesto (se guarda
 * ESE número) y también al terminarlo, así que cualquier `.then` que
 * responda comparando su copia contra el valor de arriba se sabe caducado. */
let tokenArrastreFuera = 0;

/* Se llama UNA vez, al armar el arrastre hacia la izquierda (`alArmarFuera`
 * en arrastre.js), y no en cada `pointermove`. Con un ÁLBUM, la fila de la
 * barra donde el origen ya está tiene que apagarse desde el primer instante, se
 * haya pasado el puntero por encima o no: mismo patrón que el desplegable
 * «Añadir a…» (`menuPlaylists`/`menuColecciones`, más abajo), sale con todo
 * activo -las que ya se saben, `sabido === true`, se apagan al momento- y pide
 * en segundo plano las que falten, apagando cada una según contesta.
 * `objetivoFuera` es quien de verdad prohíbe soltar ahí; esto es solo lo que
 * se ve mientras tanto.
 *
 * Con una PISTA no se apaga nada: `.ya-esta` lleva `pointer-events: none`
 * (`app.css`) y la fila dejaría de aceptar el gesto, justo cuando el duplicado
 * se pregunta al soltar. Solo se adelanta la consulta en segundo plano, para
 * que la pregunta no espere a la red. */
function marcarDestinosYaEstan(origen) {
  const token = ++tokenArrastreFuera;
  const esPista = origen.dataset.album == null;

  for (const filaRail of document.querySelectorAll('.rail-fila[data-lista-key]')) {
    const d = destinoDeArrastre(origen, +filaRail.dataset.listaKey);
    if (!d) continue;

    if (esPista) {
      if (d.sabido === null) {
        d.traer().catch((err) => console.warn(
          'No se pudieron traer las claves de una playlist para el arrastre: ' + err.message));
      }
      continue;
    }

    if (d.sabido === true) { filaRail.classList.add('ya-esta'); continue; }
    if (d.sabido !== null) continue;

    d.traer().then((claves) => {
      if (token !== tokenArrastreFuera) return;   // el gesto ya no es este
      if (!d.claves.every(k => claves.has(k))) return;
      filaRail.classList.add('ya-esta');
      /* Y si esa fila era justo el destino que el puntero tenía debajo cuando
       * llegó la respuesta, se le quita también el realce: apagada y a la vez
       * marcada como «suelta aquí» sería decir dos cosas contrarias. Soltar ahí
       * ya no añade nada -quien añade lo ve en la caché y avisa con la
       * tostada-, pero lo que se ve tiene que decirlo antes de soltar. */
      filaRail.classList.remove('destino-arrastre');
    }).catch(() => { });
  }
}

// Cierre de `marcarDestinosYaEstan`: se llama al terminar el gesto, pase lo
// que pase (`alTerminarFuera` en arrastre.js), para quitar el apagado y para
// que ninguna respuesta que llegue después vuelva a tocar nada.
function olvidarDestinosYaEstan() {
  tokenArrastreFuera++;
  cancionesArrastradas = null;
  for (const filaRail of document.querySelectorAll('.rail-fila.ya-esta')) {
    filaRail.classList.remove('ya-esta');
  }
}

/* Un número que sube cada vez que se abre uno de los desplegables de añadir
 * (`menuPlaylists`, `menuColecciones`): forma parte del identificador que se le
 * pone a cada opción, y es lo que impide que una respuesta que llega tarde
 * apague una opción de un menú que ya no es aquel para el que se pidió. Ver el
 * comentario de `apagarItemMenu`, en ui.js, que es donde se usa. */
let tokenMenuAñadir = 0;

/* Lo que se guarda de una playlist son DOS listas que van en paralelo, y no una:
 *
 *  `pistas` son los objetos del índice local, para que traigan los mismos
 *  campos derivados que el resto de la aplicación y para que la nota que se
 *  cambia aquí sea la misma que ve la barra. El reproductor no distingue de
 *  dónde vienen.
 *
 *  `filas` es lo que la pista tiene SOLO por estar en esta lista: cuándo se
 *  añadió (`pa`) y su identidad dentro de ella (`ii`), que es lo que hace falta
 *  para quitarla o moverla. Eso no puede vivir en el objeto de la pista, porque
 *  la misma canción puede estar en cinco playlists con cinco fechas distintas
 *  —y hasta dos veces en la misma—, y el objeto del índice es uno solo.
 *
 * Van por posición, no por clave, justo por ese último caso: los duplicados. */
async function traerPlaylist(key) {
  const d = await api.playlistItems(key);
  const datos = {
    pistas: d.items.map(t => state.byKey.get(t.k) || t),
    filas: d.items.map(t => ({ pa: t.pa || 0, ii: t.ii })),
  };
  cachePl.set(key, datos);
  clavesPl.delete(key);     // lo recién traído manda sobre el memo del «ya está»
  return datos;
}

/* Repintar la ficha de una playlist EN EL SITIO, sin volver a enrutar.
 *
 * Volver a enrutar para refrescar era el camino corto y es un mal camino: pasa
 * por la transición entre vistas, deja la lista un momento en «Cargando…» y, si
 * algo se cruza, ahí se queda; y de propina manda el scroll arriba, que después
 * de deshacer algo es justo perder de vista lo que se acaba de recuperar.
 * Aquí se sabe qué hay que pintar, así que se pinta. */
function repintarPlaylist(p, datos) {
  if (location.hash !== `#/playlist/${p.key}`) return;
  const alto = $vista.scrollTop;
  $in.innerHTML = V.vistaPlaylist(p, datos);
  $vista.scrollTop = alto;
  trasPintar();
}

/* El repaso que hace falta tras cualquier pintado de #vista-in, por las dos
 * mitades del mismo problema:
 *
 * Por si el escuchador delegado de `load` (en montarEventos) llegó tarde o no
 * llegó: una imagen que entra ya COMPLETA se marca aquí a mano, mirando
 * `naturalWidth` porque `complete` también es verdad para un src roto.
 *
 * Y por el `loading="lazy"` de las filas: no se le quita —Favoritos pinta 854
 * de una tacada, y pedir 854 imágenes de golpe sí sería un problema—, pero la
 * comprobación del navegador de qué diferir puede fallar mientras el pintado
 * está suspendido dentro de `startViewTransition`, dejando filas VISIBLES sin
 * pedir hasta que cualquier cambio de aspecto las suelta de golpe. Aquí se
 * adelanta a mano lo que cae dentro del viewport, con un margen de una
 * pantalla de sobra para lo que está a punto de entrar con el scroll. */
function repasarImagenes() {
  const alto = window.innerHeight || 800;
  const arriba = -alto, abajo = alto * 2;   // una pantalla de margen a cada lado
  /* Primero se LEE y después se ESCRIBE, en dos vueltas. Hoy da igual —lo que
   * se escribe es una clase que solo cambia la opacidad y un atributo que no
   * entra en ningún selector, así que ninguna de las dos ensucia la
   * maquetación—, pero eso es una coincidencia que se pierde el día que
   * `.ok` cambie de tamaño o alguien escriba un selector con `[loading]`, y
   * entonces cada medida de la vuelta siguiente forzaría una maquetación
   * nueva: en un capítulo de Favoritos son 854 filas. Cuesta cuatro líneas
   * dejar de depender de esa coincidencia. */
  const todas = $in.querySelectorAll('img');
  const cargadas = [], despertar = [];
  for (const img of todas) {
    if (img.complete) { if (img.naturalWidth > 0) cargadas.push(img); continue; }
    if (img.loading !== 'lazy') continue;
    const r = img.getBoundingClientRect();
    if (r.bottom >= arriba && r.top <= abajo) despertar.push(img);
  }
  for (const img of cargadas) img.classList.add('ok');
  for (const img of despertar) img.loading = 'eager';
}

/* Lo que hay que hacer DESPUÉS de escribir HTML dentro de `#vista-in`, sea la
 * vista entera o un trozo. Están juntas en una función y no sueltas en cada
 * sitio porque las dos son lo mismo —poner al día lo que no viaja en el HTML
 * recién escrito— y separarlas es garantizar que un pintado nuevo se acuerde de
 * una y se olvide de la otra. */
function trasPintar() {
  /* Primero, si la vista es una retícula grande y con este ancho la primera
   * tanda no llena la ventana, las siguientes: así el repaso de imágenes y la
   * marca del disco que suena cubren también lo que se acaba de añadir. Fuera
   * de esas vistas no hay `#rejilla-inf` y no cuesta nada. */
  cargarMasSiHaceFalta();
  repasarImagenes();
  marcarTarjetas();
  /* El mapa de Álbumes también, y AQUÍ (y en `escribir`) y no en la rama de
   * `enrutar`. Esa rama llama a `pintar` ANTES de que exista el HTML nuevo:
   * `pintar` escribe dentro de `startViewTransition`, así que durante un rato
   * el `#mapa-albumes` que se encuentra es el de la vista VIEJA, todavía en el
   * documento, y se montaría en ese para perderlo acto seguido. `escribir` y
   * esto corren ya con el documento nuevo. Aquí cubre los repintados que no
   * pasan por `enrutar` y las tandas nuevas de la retícula: con la misma
   * banda, `montarMapa` solo marca el rango como sucio. Fuera de Álbumes no
   * cuesta nada: no encuentra la banda y se vuelve. */
  montarMapaAlbumes();
}

/* La tarjeta del disco que está sonando lo dice con el MISMO ecualizador que la
 * fila de una lista: tres barras que se paran en pausa. Hablar el idioma que ya
 * existe en la casa vale más que inventar otra marca.
 *
 * El ecualizador NO se pinta en todas las tarjetas para esconderlo con CSS: se
 * le mete SOLO a la que suena. La retícula de Álbumes llega a 2.468 tarjetas, y
 * tres nodos por tarjeta para enseñar tres en UNA es exactamente el error que
 * costó 1,7 MB de HTML en Favoritos (sección 7 de la bitácora). Es el mismo
 * trato que reciben las cinco estrellas de una fila.
 *
 * Se llama tras cada pintado —por `trasPintar`— y no solo al cambiar de pista,
 * porque una vista que se pinta con algo ya sonando nace sin marca; y también
 * desde `pintarTanda`, por lo mismo con las tarjetas que llegan al bajar. */
const BARRAS_TARJETA = '<span class="tarjeta-barras" aria-hidden="true"><i></i><i></i><i></i></span>';

function marcarTarjetas() {
  /* En radio la cola de música sigue en memoria pero no suena: ninguna tarjeta
   * debe llevar el ecualizador animado mientras la emisora está puesta. */
  const t = engine.radio.activa ? null : engine.actual();
  const bk = t && t.bk ? String(t.bk) : '';
  for (const el of $in.querySelectorAll('.tarjeta[data-album]')) {
    const suya = !!bk && el.dataset.album === bk;
    /* El caso normal, y con la retícula de Álbumes entera son 2.467 de 2.468:
     * ni es la que suena ni lo era. Se sale antes de mirar dentro, porque un
     * `querySelector` por tarjeta en cada cambio de pista sí se nota. */
    if (!suya && !el.classList.contains('suena')) continue;
    el.classList.toggle('suena', suya);
    el.classList.toggle('pausada', suya && !engine.player.sonando);
    const arte = el.querySelector('.tarjeta-arte');
    if (!arte) continue;
    const barras = arte.querySelector('.tarjeta-barras');
    if (suya && !barras) arte.insertAdjacentHTML('beforeend', BARRAS_TARJETA);
    else if (!suya && barras) barras.remove();
  }
}

/* La marca de la fila que suena, separada de `marcarTarjetas` porque la
 * comparten dos sitios: el cambio de pista y el repintado de la lista de
 * favoritas de una carpeta, cuyas filas nuevas nacen sin la marca de lo que ya
 * está sonando. */
function marcarPistas() {
  // En radio ninguna fila de música muestra «suena»: la cola está en pausa.
  const t = engine.radio.activa ? null : engine.actual();
  for (const el of document.querySelectorAll('.pista')) {
    const suya = t && +el.dataset.pista === t.k;
    el.classList.toggle('suena', !!suya);
  }
}

async function verPlaylist(key, pintar) {
  const p = state.playlists.find(x => x.key === key);
  if (cachePl.has(key)) {
    pintar(V.vistaPlaylist(p, cachePl.get(key)));
    V.pintarAmbiente(null);
    return;
  }
  pintar(V.vistaPlaylist(p, null));
  try {
    const datos = await traerPlaylist(key);
    if (location.hash === `#/playlist/${key}`) {
      pintar(V.vistaPlaylist(p, datos));
      ambientarPorPrimera(datos.pistas);
    }
  } catch (err) {
    if (location.hash === `#/playlist/${key}`) $in.innerHTML = V.vistaNada(texto('app.errorAbrir', { error: err.message }));
  }
}

async function verColeccion(key, pintar) {
  const c = state.collections.find(x => x.key === key);
  if (cacheCol.has(key)) { pintar(V.vistaColeccion(c, cacheCol.get(key))); V.pintarAmbiente(null); return; }
  pintar(V.vistaColeccion(c, null));
  try {
    const d = await api.collectionItems(key);
    cacheCol.set(key, d.items);
    if (location.hash === `#/coleccion/${key}`) {
      pintar(V.vistaColeccion(c, d.items));
      const primero = d.items[0] && state.albumByKey.get(d.items[0].k);
      V.pintarAmbiente(primero || null);
    }
  } catch (err) {
    if (location.hash === `#/coleccion/${key}`) $in.innerHTML = V.vistaNada(texto('app.errorAbrir', { error: err.message }));
  }
}

function ambientarPorPrimera(pistas) {
  const t = pistas[0];
  if (!t) { V.pintarAmbiente(null); return; }
  V.pintarAmbiente(state.albumByKey.get(t.bk) || state.artistByKey.get(t.ak));
}

function actualizarHistorial() {
  document.getElementById('atras').disabled = history.length <= 1;
}

// ------------------------------------------------------------------- eventos

function montarEventos() {
  document.getElementById('atras').addEventListener('click', () => history.back());
  document.getElementById('adelante').addEventListener('click', () => history.forward());

  // El interruptor de Configuración, delegado en #vista una sola vez.
  Cfg.engancharConfig();
  // Los oyentes de la integración de podcasts (permiso de avisos, catálogo).
  PInt.engancharIntegracion();

  /* Los ajustes cambian: el menú gana o pierde la fila «Radio» según el
   * módulo, y si se apaga estando dentro, se sale a Inicio (la vista de radio
   * no tiene sentido con el módulo apagado). */
  document.addEventListener('lauds:ajustes', (e) => {
    arrancarSoulseek();
    pintarNav();
    marcarNav();
    /* Si los ajustes llegan con el Inicio ya pintado, la estantería «Tus
     * radios» se cuelga ahora; fuera del Inicio no encuentra el anclaje. */
    RV.montarEstanteriaRadio();
    PInt.montarSeguirEscuchando();
    PInt.ajustarAvisos(e.detail);
    const ajustes = e.detail;
    if ((!ajustes || !ajustes.radioActivo) && location.hash.startsWith('#/radio')) {
      location.hash = '#/';
    }
    /* Apagar Podcasts estando dentro: a Inicio, como la radio. */
    if ((!ajustes || !ajustes.podcastsActivo) && location.hash.startsWith('#/podcasts')) {
      location.hash = '#/';
    }
    /* Una ruta #/podcasts que se quedó esperando ajustes (F5 o enlace directo)
     * ya se puede enrutar. */
    if (ajustes && ajustes.podcastsActivo && rutaActual.split('/')[0] === 'podcasts') enrutar(true);
    /* El módulo Apuntes y su lista viven en los ajustes: al cambiar, el carril
     * cambia de forma. */
    pintarRail();
    /* Apagar Soulseek estando en sus vistas (#/descargar…, #/descargas): a Inicio. */
    if ((!ajustes || !ajustes.soulseekActivo) && location.hash.startsWith('#/descarga')) {
      location.hash = '#/';
    }
    /* Una ruta #/descargar/… que se quedó esperando ajustes (F5 o enlace
     * directo) ya se puede enrutar. */
    if (ajustes && ajustes.soulseekActivo && ['descargar', 'descargas'].includes(rutaActual.split('/')[0])) enrutar(true);
    /* Apagar el módulo tiene que devolver la música: el motor no ve el ajuste. */
    if ((!ajustes || !ajustes.radioActivo) && engine.radio.activa) engine.salirDeRadio();
    /* Apagar Edición: se cierra el editor, se deshace lo del Explorador
     * (selección, barra, arrastre, campos) y las vistas con «Editar» y «⋯» se
     * repintan sin ellos. */
    if (!ajustes || !ajustes.edicionActivo) { cerrarSiApagado(); apagarExplorador(); }
    if ((!ajustes || !ajustes.edicionActivo) && VISTAS_CON_EDICION.has(rutaActual.split('/')[0])) {
      enrutar(true);
    }
  });

  /* El contador de Novedades de Podcasts cambia al cargarse la lista: el menú
   * se vuelve a pintar para refrescar la fila. */
  document.addEventListener('lauds:podcasts', pintarNav);

  document.getElementById('rail-tabs').addEventListener('click', (e) => {
    const b = e.target.closest('[data-lista]');
    if (!b) return;
    listaRail = b.dataset.lista;
    pintarRail();
  });
  /* El contenedor del carril no se repinta (solo cambia su HTML), así que el
   * escuchador de la sección «Apuntes» aguanta. */
  document.getElementById('rail-lista').addEventListener('click', (e) => {
    if (e.target.closest('#rail-apuntes-cab')) alternarApuntes();
  });
  document.getElementById('rail-nuevo').addEventListener('click', nuevaPlaylist);
  montarTiradorCarril();
  montarCajon();
  montarEdicion({ anadirAColeccion: menuColecciones });

  /* Pulsar «Explorador» en el menú es la única vuelta que restaura el scroll de
   * su vista; migas y tarjetas abren arriba. Se marca aquí y lo consume
   * `enrutar`. Delegado en #nav, que se pinta una sola vez.
   *
   * Solo cuenta el clic izquierdo limpio —Ctrl/Cmd/Mayús/Alt+clic o el botón
   * central no navegan y, sin hashchange, la bandera se quedaría puesta— y solo
   * si el enlace lleva a otro sitio que el hash actual: pulsar «Explorador»
   * estando ya en la raíz tampoco navega. */
  document.getElementById('nav').addEventListener('click', (e) => {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    const enlace = e.target.closest('.nav-item[data-ruta="explorador"]');
    if (enlace && enlace.getAttribute('href') !== location.hash) volverPorMenuExplorador = true;
  });

  // scroll: el filete de la cabecera aparece al despegar
  $vista.addEventListener('scroll', () => {
    document.getElementById('top').classList.toggle('pegado', $vista.scrollTop > 6);
    cargarMasSiHaceFalta();
  }, { passive: true });

  /* Las estrellas de verdad solo existen en la fila señalada. Ver el porqué en
   * `armarNota`; aquí solo se vigila por dónde anda el puntero. Va en
   * `pointerover`, que también dispara al tocar, así que en una tableta el
   * primer toque pone las estrellas y el segundo puntúa. */
  $in.addEventListener('pointerover', (e) => armarNota(e.target.closest('.pista')));
  $in.addEventListener('pointerleave', () => armarNota(null));

  /* Soltar un fichero de imagen sobre la carátula de una playlist para
   * cambiarla sin abrir el editor (tarea 43). Delegado UNA vez en `$in`, que
   * no se repinta; solo reacciona a arrastres de FICHEROS, así que el arrastre
   * de pistas de dentro de la lista (que va por punteros) no entra aquí. */
  $in.addEventListener('dragenter', (e) => alEntrarFichero(e));
  $in.addEventListener('dragover', (e) => alSobreFichero(e));
  $in.addEventListener('dragleave', (e) => alSalirFichero(e));
  $in.addEventListener('drop', (e) => alSoltarFichero(e));
  document.addEventListener('keydown', (e) => { if (e.key === 'Escape') quitarMarcaSoltar(); });

  /* Revelar las miniaturas (arte() y .pista-mini) sin depender de un `onload`
   * inline por <img>: si la imagen entra ya COMPLETA (viene de la caché), ese
   * evento puede no llegar a disparar y la portada se queda a opacity:0 para
   * siempre. Se delega UNA vez sobre #vista-in, que no se repinta —solo
   * cambia lo que lleva dentro— y con `capture:true` porque el `load` de una
   * imagen no burbujea: sin captura la delegación no ve nada. */
  $in.addEventListener('load', (e) => {
    if (e.target.tagName === 'IMG') e.target.classList.add('ok');
  }, true);

  /* Y si una carátula FALLA —Plex no tiene la portada aún, el servidor no
   * responde un momento—, el reintento con espera creciente y, si se agota, el
   * icono de disco: un solo sitio común para todas las carátulas. */
  montarReintentos(document);

  /* El índice ha cambiado (una descarga acabó, una edición, un reindexado):
   * fuera las listas cacheadas, que llevan pistas que pueden haber cambiado.
   * Las vistas que dependen del índice —Inicio y su «Añadido hace poco»
   * incluidas— se recalculan solas al mirarse, estén viéndose o no. */
  alCambiarIndice(() => {
    cachePl.clear();
    cacheCol.clear();
    clavesPl.clear();
    clavesCol.clear();
  });

  /* Reordenar arrastrando, y sacar una pista —o la tarjeta de un álbum— hacia
   * la izquierda para soltarla en una playlist o una colección de la barra
   * —los gestos, explicados juntos en arrastre.js—. Se monta UNA VEZ y sobre
   * `$in`, que no se repinta nunca
   * —solo cambia lo que lleva dentro—. Enganchar a la lista recién pintada no
   * vale: `pintar` escribe el HTML dentro de `startViewTransition`, que es
   * asíncrono, así que «justo después de pintar» es antes de que exista la
   * lista nueva. Y encima falla de forma traicionera, porque con la pestaña
   * oculta esa escritura sí es inmediata: funciona al probarlo y no al usarlo. */
  montarOrdenInicio($in);
  montarArrastre($in, {
    // Las inteligentes de Plex no se reordenan: su orden lo decide una consulta.
    seArrastra: (cont, fila) => {
      const p = playlistDeFila(fila);
      return !!p && !p.smart;
    },
    filasDeBloque,
    /* Al reordenar, `bloque` son los índices de las filas que viajan juntas y
     * `hueco` el de inserción. Con una sola fila es el camino de siempre, que
     * mueve una y apunta un deshacer de una; con varias, `moverBloqueEnPlaylist`
     * encadena los movimientos y apunta un único paso para el bloque. */
    alSoltar: (cont, bloque, hueco) => {
      const p = playlistDeFila(cont.querySelector('.pista'));
      if (!p) return;
      if (bloque.length > 1) { moverBloqueEnPlaylist(p, bloque, hueco); return; }
      const i = bloque[0];
      moverEnPlaylist(p, i, hueco > i ? hueco - 1 : hueco);
    },
    /* Qué vale como destino lo decide `destinoDeArrastre`: una pista en una
     * PLAYLIST, un ÁLBUM en una COLECCIÓN, o un ÁLBUM en una PLAYLIST. Las
     * listas inteligentes nunca valen. Un ÁLBUM que ya está entero se rechaza
     * (`sabido === true`); una PISTA vale aunque ya esté, porque el duplicado
     * se pregunta al soltar. */
    objetivoFuera: (el, origen) => {
      const filaRail = el && el.closest ? el.closest('.rail-fila[data-lista-key]') : null;
      if (!filaRail) return null;
      const d = destinoDeArrastre(origen, +filaRail.dataset.listaKey);
      if (!d) return null;
      return origen.dataset.album != null && d.sabido === true ? null : filaRail;
    },
    alSoltarFuera: (origen, filaDestino) => {
      if (origen.dataset.album == null) return añadirArrastrando(origen, filaDestino);
      return listaRail === 'playlists'
        ? añadirAlbumAPlaylistArrastrando(origen, filaDestino)
        : añadirAlbumArrastrando(origen, filaDestino);
    },
    alArmarFuera: marcarDestinosYaEstan,
    alTerminarFuera: olvidarDestinosYaEstan,
    rotuloFuera,
  });

  /* El control de densidad vive en la cabecera, que se pinta una vez y no se
   * vuelve a tocar, así que aquí sí se puede enganchar directamente. Escucha
   * `input` y no `change` para que las retículas sigan al dedo mientras se
   * arrastra: es lo que deja elegir mirando y no a ciegas. */
  document.getElementById('tam-tarjeta').addEventListener('input', (e) => {
    ponerTamTarjeta(+e.target.value);
  });

  /* El artista de una tarjeta es un `span` con `role="link"`, y el navegador
   * solo convierte Enter en clic sobre los controles de verdad: sin esto, el
   * enlace existiría para el ratón y no para el teclado, que es peor que no
   * tenerlo. Delegado en `$in` como todo lo demás, y solo Enter —la barra
   * espaciadora es el play/pausa de la casa y no se le quita. El selector se
   * ciñe al `[role="link"]` porque la sección del top de artista también lleva
   * `data-artista`, y si no se tragaría el Enter de sus pestañas y de «Ver más». */
  $in.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter') return;
    const art = e.target.closest && e.target.closest('[role="link"][data-artista]');
    if (!art) return;
    e.preventDefault();
    location.hash = `#/artista/${art.dataset.artista}`;
  });

  // clics del contenido, todos por delegación
  $in.addEventListener('click', onClicContenido);
  $in.addEventListener('dblclick', (e) => {
    if (e.target.closest('[data-star]')) return;   // dos clics seguidos en una estrella no son un play
    /* Dos Ctrl+clic seguidos en la misma fila no pueden ponerla a sonar: el
     * segundo clic del par no es un doble clic de reproducción. */
    if (e.shiftKey || e.ctrlKey || e.metaKey) return;
    const fila = e.target.closest('[data-pista]');
    if (fila) sonarDesdeFila(fila);
  });

  /* El botón derecho abre hoy el menú del sistema, y no hay ninguno propio
   * todavía. Se apaga aquí, delegado UNA sola vez en `document` —lo que se
   * engancha a una vista recién pintada no se engancha a nada, ver la sección
   * 7 de la bitácora—, para que el día que haya un menú contextual propio se
   * cuelgue de este mismo sitio y no de un parche suelto.
   *
   * Se deja fuera de los campos de texto y de lo editable (`input`,
   * `textarea`, `[contenteditable]`): sin el menú del navegador ahí no hay
   * cortar, pegar ni corregir, y el buscador y el nombre de una playlist se
   * editan justo ahí. Y se deja fuera del móvil, donde el menú largo del dedo
   * es otra cosa y no se toca: se mira `ultimoPuntero` —el dedo que ha tocado
   * de verdad, no el aparato, ver su declaración más abajo—. */
  document.addEventListener('contextmenu', (e) => {
    if (ultimoPuntero === 'touch') return;
    const dentro = e.target.closest
      && e.target.closest('input, textarea, [contenteditable]:not([contenteditable="false"])');
    if (dentro) return;
    e.preventDefault();
    /* Una fila del carril abre su menú SIEMPRE (tarea 55): playlists y
     * colecciones, con «Renombrar» primero y, en playlists con Apuntes
     * encendido, la entrada de Apuntes la última. */
    const fila = e.target.closest && e.target.closest('.rail-fila[data-lista-key]');
    if (fila) {
      menuCarril(+fila.dataset.listaKey, listaRail === 'colecciones' ? 'coleccion' : 'playlist', e.clientX, e.clientY);
    }
  });

  /* La tecla de menú (o Mayús+F10) con una fila del carril enfocada abre el
   * mismo menú bajo la fila, y F2 renombra directamente (tarea 55). */
  document.getElementById('rail-lista').addEventListener('keydown', (e) => {
    const fila = e.target.closest && e.target.closest('.rail-fila[data-lista-key]');
    if (!fila) return;
    const tipo = listaRail === 'colecciones' ? 'coleccion' : 'playlist';
    if (e.key === 'F2') {
      e.preventDefault();
      empezarRenombrar(tipo, +fila.dataset.listaKey);
      return;
    }
    if (e.key !== 'ContextMenu' && !(e.shiftKey && e.key === 'F10')) return;
    e.preventDefault();
    const r = fila.getBoundingClientRect();
    menuCarril(+fila.dataset.listaKey, tipo, r.left + 24, r.bottom);
  });

  montarBuscador();
  montarTeclado();
}

/* La nota de una fila tiene dos caras. En reposo es una marca: un hueco de
 * ancho proporcional pintado con la máscara de la estrella, sin un solo nodo.
 * Al señalar la fila con el puntero, ese hueco se cambia por las cinco
 * estrellas de verdad —las mismas de la barra—, que ya son pulsables.
 *
 * Se hace así por una razón medida: las cinco estrellas editables ocupan 2 KB
 * de HTML por fila. En el capítulo del diario de Favoritos, que pinta sus 852
 * canciones de una tacada, eso serían 1,7 MB de más, casi tanto como el índice
 * comprimido de la biblioteca entera. Con una sola fila armada a la vez, el
 * coste es siempre el de una.
 *
 * `armada` guarda la celda, no la fila: es lo que hay que devolver a su sitio,
 * y así desarmar no cuesta una búsqueda por el documento. */
let armada = null;

function armarNota(fila) {
  const celda = fila ? fila.querySelector('.pista-nota') : null;
  if (celda === armada) return;
  if (armada) armada.innerHTML = '';
  armada = celda;
  if (!celda) return;
  const t = state.byKey.get(+fila.dataset.pista);
  celda.innerHTML = starsHtml(t ? t.r : 0, { editable: true });
}

function onClicContenido(e) {
  /* La nota, lo primero: la estrella vive dentro de la fila y esta responde al
   * clic haciendo sonar la pista. Puntuar no es pedir que suene. */
  const estrella = e.target.closest('[data-star]');
  if (estrella) {
    e.preventDefault(); e.stopPropagation();
    const fila = estrella.closest('[data-pista]');
    if (fila) valorar(state.byKey.get(+fila.dataset.pista), +estrella.dataset.star);
    return;
  }

  /* Con Mayús, Ctrl o Cmd —y ratón— en cualquier parte de una fila: solo
   * selecciona. Va antes que todo lo demás para que un Ctrl+clic sobre el
   * número, la carátula, el título o un enlace de artista no suene, no navegue
   * y no abra pestaña. El botón «⋯» queda fuera: sigue abriendo su menú. */
  const filaMod = e.target.closest('[data-pista]');
  if (filaMod && ultimoPuntero !== 'touch' && (e.shiftKey || e.ctrlKey || e.metaKey)
      && !e.target.closest('[data-mas]')) {
    e.preventDefault(); e.stopPropagation();
    clicEnFila(filaMod, e);
    return;
  }

  const play = e.target.closest('[data-play]');
  if (play) { e.preventDefault(); e.stopPropagation(); lanzar(play.dataset.play, false); return; }

  /* El botón «Favoritos» de una carpeta del Explorador: no repinta nada, solo
   * alterna el `hidden` de la lista que `vistaExplorador` ya dejó pintada (ver
   * el porqué en explorador.js). La lista se busca por su clase y no por el
   * orden del marcado: botón y lista se pintan siempre juntos, así que si algún
   * día deja de encontrarse es que la vista ha cambiado, y el fallo tiene que
   * verse en la consola en vez de quedarse en un clic que no hace nada. */
  const favs = e.target.closest('[data-favs]');
  if (favs) {
    const lista = favs.closest('.acciones').parentElement.querySelector('.pistas-favoritas');
    lista.hidden = !lista.hidden;
    favs.classList.toggle('on', !lista.hidden);
    return;
  }

  const shuffle = e.target.closest('[data-shuffle]');
  if (shuffle) { lanzar(shuffle.dataset.shuffle, true); return; }

  const cola = e.target.closest('[data-cola]');
  if (cola) { encolarOrigen(cola.dataset.cola); return; }

  const luego = e.target.closest('[data-luego]');
  if (luego) { encolarOrigen(luego.dataset.luego, true); return; }

  const colAlbum = e.target.closest('[data-coleccion-album]');
  if (colAlbum) { menuColecciones(+colAlbum.dataset.coleccionAlbum, e.clientX, e.clientY); return; }

  const copiarAlbum = e.target.closest('[data-copiar-album]');
  if (copiarAlbum) {
    const al = state.albumByKey.get(+copiarAlbum.dataset.copiarAlbum);
    copiar(al && al.f);
    return;
  }

  const refrescarAlbum = e.target.closest('[data-refrescar-album]');
  if (refrescarAlbum) { refrescarMetadatosDeDisco(+refrescarAlbum.dataset.refrescarAlbum, refrescarAlbum); return; }

  const mas = e.target.closest('[data-mas]');
  if (mas) { menuPista(+mas.dataset.mas, e); return; }

  const apunte = e.target.closest('[data-apunte-editar]');
  if (apunte) { e.preventDefault(); e.stopPropagation(); editarApunte(apunte.dataset.apunteEditar); return; }

  const editPl = e.target.closest('[data-editar-playlist]');
  if (editPl) { editarPlaylist(+editPl.dataset.editarPlaylist); return; }

  const txtPl = e.target.closest('[data-texto-playlist]');
  if (txtPl) { copiarPlaylistComoTexto(+txtPl.dataset.textoPlaylist); return; }

  const exportar = e.target.closest('[data-exportar-playlist]');
  if (exportar) { exportarPlaylist(+exportar.dataset.exportarPlaylist); return; }

  const editCol = e.target.closest('[data-editar-coleccion]');
  if (editCol) { editarColeccion(+editCol.dataset.editarColeccion); return; }

  const txtCol = e.target.closest('[data-texto-coleccion]');
  if (txtCol) { copiarColeccionComoTexto(+txtCol.dataset.textoColeccion); return; }

  const modoBorr = e.target.closest('[data-modo-borrado]');
  if (modoBorr) { alternarModoBorrado(modoBorr); return; }

  /* La papelera vive dentro del enlace de la tarjeta, así que hay que pararle
   * el clic o el navegador se va al álbum que se está quitando. */
  const quitar = e.target.closest('[data-quitar]');
  if (quitar) {
    e.preventDefault(); e.stopPropagation();
    quitarDeColeccion(quitar);
    return;
  }

  /* El artista de una tarjeta. Vive DENTRO del enlace del álbum —un `<a>` no
   * puede anidarse en otro, así que es un `span` con `role="link"`—, y el
   * selector se ciñe a él: la sección del top de artista también lleva
   * `data-artista` (views.js, `seccionTopArtista`) y un selector más ancho se
   * tragaría los clics de sus pestañas y de «Ver más». Hay que pararle el clic
   * o el navegador se iría también al disco. */
  const artistaTarjeta = e.target.closest('[role="link"][data-artista]');
  if (artistaTarjeta) {
    e.preventDefault(); e.stopPropagation();
    location.hash = `#/artista/${artistaTarjeta.dataset.artista}`;
    return;
  }

  const pestanaTopBtn = e.target.closest('[data-pestana-top]');
  if (pestanaTopBtn) { cambiarPestanaTop(pestanaTopBtn.dataset.pestanaTop); return; }

  const verMasTop = e.target.closest('[data-ver-mas-top]');
  if (verMasTop) { ampliarTop(); return; }

  const orden = e.target.closest('[data-orden]');
  if (orden) {
    const base = location.hash.slice(2).split('/')[0];
    if (base === 'artistas') ordenArtistas = orden.dataset.orden;
    else ordenAlbumes = orden.dataset.orden;
    enrutar(true);
    return;
  }

  /* «Otra tirada» reparte otros doce del fondo del armario. Repinta SOLO esa
   * retícula, sin volver a enrutar: enrutar pasaría por la transición entre
   * vistas y mandaría el scroll arriba, que es perder de vista justo lo que se
   * acaba de pedir. Y hay que repasar las imágenes a mano, porque el que lo
   * hace solo cuelga de pintar una vista entera. */
  if (e.target.closest('[data-otra-tirada]')) {
    const rej = document.getElementById('armario');
    if (rej) { V.otraTiradaDelArmario(); rej.innerHTML = V.rejillaDelArmario(+rej.dataset.n || V.DISCOS_ESTANTE); trasPintar(); }
    return;
  }

  const fila = e.target.closest('[data-pista]');
  if (fila && e.target.closest('.pista-n, .pista-arte')) { sonarDesdeFila(fila); return; }

  /* El resto de la fila SELECCIONA, en cualquier lista de pistas —álbum, top
   * de artista, búsqueda, capítulo de Favoritos, playlist— y solo con ratón:
   * con el dedo no hay SUPR al que llegar, así que una marca ahí no haría
   * nada. Una regla sola sobre la fila, no una lista de vistas que haya que
   * recordar cada vez que se añade una: lo que decide si SUPR hace algo de
   * verdad es `quitarSeleccionada`, mirando si esa fila es de una playlist.
   *
   * Se mira con qué se ha tocado, no qué aparato es: ver `ultimoPuntero`. */
  if (fila && ultimoPuntero !== 'touch') { clicEnFila(fila, e); return; }

  // Un clic en el vacío deshace la selección, como en cualquier lista.
  seleccionar(null);
}

/* Cambiar de pestaña o desplegar un tramo más en «Más escuchadas / Favoritas»
 * de un artista. Las dos tocan la MISMA sección y se repintan igual: se
 * sustituye solo su `<section>` por la que sale de `V.seccionTopArtista` con
 * el estado nuevo. Volver a enrutar para esto sería la trampa de la sección 7
 * de la bitácora: pasa por la transición entre vistas, deja la lista un
 * instante en «Cargando…» y manda el scroll arriba, justo perder de vista lo
 * que se acaba de desplegar. */
function cambiarPestanaTop(nueva) {
  if (pestanaTop === nueva) return;
  pestanaTop = nueva;
  if (nueva === 'top') topeTop = 5;   // Favoritas no tiene tramos: se vuelve a empezar de cero
  repintarSeccionTop();
}

function ampliarTop() {
  topeTop = topeTop === 5 ? 10 : 20;
  repintarSeccionTop();
}

function repintarSeccionTop() {
  const sec = document.getElementById('seccion-top-artista');
  if (!sec) return;
  const ak = +sec.dataset.artista;
  /* Las filas de esta sección se van del documento con el `outerHTML`, así que
   * lo que apuntaba a una de ellas se queda señalando a un nodo desconectado:
   * la selección (la marca de fila y el ancla) y la celda de la nota armada. No
   * revienta —las dos cosas se guardan de eso— pero deja la marca puesta en una
   * fila que ya no existe y a la que nadie va a poder quitársela. Se sueltan
   * antes; si hay alguna seleccionada dentro, se vacía la selección entera. */
  if (seleccionadas.some((f) => sec.contains(f))) seleccionar(null);
  if (armada && sec.contains(armada)) armada = null;
  sec.outerHTML = V.seccionTopArtista(ak, { pestana: pestanaTop, tope: topeTop });
  trasPintar();
}

/* La primera favorita hace nacer la pestaña «Favoritas» al instante y desmarcar
 * la última la quita, sin repintar la sección entera: la fila que se está
 * puntuando está bajo el ratón y saltaría. El evento 'nota' también salta al
 * deshacer un fallo de la API (ui.js, valorar), y esto es idempotente, así que
 * no pasa nada. */
function seguirFavoritasDelArtista(t) {
  const sec = document.getElementById('seccion-top-artista');
  if (!sec || +sec.dataset.artista !== t.ak) return;
  const hayFavs = favTracksOf(t.ak).length > 0;
  const tenia = !!sec.querySelector('[data-pestana-top="fav"]');
  if (hayFavs === tenia) return;
  if (!hayFavs && pestanaTop === 'fav') {
    pestanaTop = 'top'; topeTop = 5;
    repintarSeccionTop();
    return;
  }
  sec.querySelector('.pestanas-top').outerHTML =
    V.pestanasTopArtista({ enFav: pestanaTop === 'fav', hayFavs });
}

/* La lista de favoritas de una carpeta abierta, hermana de la pestaña del
 * artista: puntuar una estrella mete o saca la fila al momento, y la primera
 * hace nacer el botón —y la lista— sin repintar la vista entera. Se toca solo
 * ese bloque, que es lo que saltaría bajo el ratón si se rehiciera la página.
 *
 * El atajo para no hacer nada es comparar CONJUNTOS de claves: puntuar una
 * canción que ni entra ni sale de la lista deja el conjunto igual, así que
 * repintarla sería mover bajo los pies justo la fila que se está puntuando. Lo
 * que sí cambia se mide antes de tocar y se corrige el scroll por si quedaba
 * por encima de lo visible (ver `ajusteDeScroll`, en maquetacion.js).
 *
 * La RAÍZ del Explorador (`#/explorador`, sin la barra final) se queda fuera a
 * propósito: su lista de favoritas es la antología entera de la biblioteca, y
 * repintarla a cada estrella no compensa. Solo se sigue una carpeta concreta,
 * que es donde la lista es un subconjunto corto y de verdad cambia. */
/* «El diario completo» abierto: una favorita nueva entra arriba al momento y
 * la que deja de serlo sale. Solo se repinta si cambia el CONJUNTO de pistas,
 * como en la carpeta; volver a puntuar una que ya estaba no mueve nada. El
 * repintado forzado de la misma ruta conserva el scroll (ver enrutar). */
function seguirDiarioCompleto() {
  if (location.hash !== '#/favoritos/todas') return;
  const pintadas = new Set([...$in.querySelectorAll('.pista[data-pista]')].map((f) => f.dataset.pista));
  const favs = fav.favoritas();
  if (favs.length === pintadas.size && favs.every((p) => pintadas.has(String(p.k)))) return;
  enrutar(true);
}

function seguirFavoritasDeCarpeta(t) {
  if (!t || !location.hash.startsWith('#/explorador/')) return;
  const rutaCod = location.hash.slice('#/explorador/'.length);
  const pintadas = new Set([...$in.querySelectorAll('.pistas-favoritas .pista[data-pista]')]
    .map((f) => f.dataset.pista));
  const favoritas = Ex.favoritasDeRuta(rutaCod);
  if (favoritas.length === pintadas.size && favoritas.every((p) => pintadas.has(String(p.k)))) return;

  /* Se apunta ANTES de tocar: el bloque de favoritas es la región que cambia
   * de alto, y su tope dice si lo que se está mirando cae por debajo de ella. */
  const bloque = $in.querySelector('.pistas-favoritas');
  const scrollTop = $vista.scrollTop;
  const topeRegion = bloque ? bloque.offsetTop : 0;
  const altoAntes = bloque ? bloque.offsetHeight : 0;
  const desplegado = bloque ? !bloque.hidden : false;

  const acciones = $in.querySelector('.acciones');
  const boton = $in.querySelector('[data-favs]');
  const htmlBoton = Ex.botonFavoritosDeCarpeta(favoritas);
  if (!htmlBoton) {
    if (boton) boton.remove();
  } else if (boton) {
    boton.outerHTML = htmlBoton;
  } else {
    // De 0 a 1: el botón nace detrás del play grande, como en la vista.
    const play = acciones && acciones.querySelector('.play-grande');
    if (play) play.insertAdjacentHTML('afterend', htmlBoton);
  }

  const htmlBloque = Ex.htmlFavoritasDeCarpeta(favoritas, Ex.ctxFavDeRuta(rutaCod));
  if (!htmlBloque) {
    if (bloque) bloque.remove();
  } else if (bloque) {
    bloque.outerHTML = htmlBloque;
    $in.querySelector('.pistas-favoritas').hidden = !desplegado;
  } else if (acciones) {
    // De 0 a 1: la lista nace justo después de la fila de acciones.
    acciones.insertAdjacentHTML('afterend', htmlBloque);
  }
  const botonFinal = $in.querySelector('[data-favs]');
  if (botonFinal) botonFinal.classList.toggle('on', desplegado);

  const finBloque = $in.querySelector('.pistas-favoritas');
  $vista.scrollTop += Maq.ajusteDeScroll(scrollTop, topeRegion,
    (finBloque ? finBloque.offsetHeight : 0) - altoAntes);
  /* Solo lo que hace falta tras meter filas aquí dentro: las carátulas nuevas
   * nacen con `loading="lazy"` sin repasar, y la fila que suena no sale marcada
   * por venir de `filaPista` si el motor cambió después. `trasPintar` pintaría
   * tandas y redibujaría el mapa —trabajo que no es de este sitio y que además
   * movería la página DESPUÉS de haber corregido el scroll—. */
  repasarImagenes();
  marcarPistas();
}

/* De qué playlist es una fila, si es que lo es. El contexto viaja en la propia
 * fila (`data-ctx`), así que no hace falta que nadie recuerde qué vista está
 * pintada: se lee de lo que hay debajo del puntero. */
function playlistDeFila(fila) {
  const ctx = (fila && fila.dataset.ctx) || '';
  if (!ctx.startsWith('playlist:')) return null;
  return state.playlists.find(x => x.key === +ctx.slice(9)) || null;
}

/* Con qué se ha tocado lo último: 'mouse', 'touch' o 'pen'.
 *
 * Hace falta porque un `click` no dice de dónde viene, y la consulta de CSS
 * `(pointer: coarse)` —que fue el primer intento— tampoco sirve: describe el
 * puntero PRINCIPAL del aparato y no el que se está usando. Un portátil con
 * pantalla táctil contesta que sí aunque estés con el ratón, y con eso se
 * apagaban en silencio la selección de fila y el arrastre. */
let ultimoPuntero = 'mouse';
document.addEventListener('pointerdown', (e) => { ultimoPuntero = e.pointerType || 'mouse'; }, true);

/* Las filas seleccionadas para SUPR y para arrastrar en bloque, en el orden de
 * la lista, y `filaAncla`, el elemento de la última fila pulsada —o null—, que
 * es el origen del tramo de Mayús. Se guardan elementos, no índices: al mover o
 * quitar filas los índices cambian bajo los pies y el elemento no. Todas las
 * seleccionadas son de la misma `.pistas`. */
let seleccionadas = [];
let filaAncla = null;

/* Deja solo las filas que siguen en el documento; si no queda ninguna, la
 * selección está vacía y el ancla pasa a null. Se llama antes de usar la
 * selección, porque repintar una lista deja elementos colgando. */
function podarSeleccion() {
  if (!seleccionadas.length) return seleccionadas;
  const vivas = seleccionadas.filter((f) => document.contains(f));
  if (vivas.length !== seleccionadas.length) {
    seleccionadas = vivas;
    if (!vivas.length) filaAncla = null;
  }
  return seleccionadas;
}

/* Pone la selección a un juego concreto de filas, con su ancla, y enciende o
 * apaga `.sel` en el sitio. Es el único camino que toca la marca en el DOM. */
function aplicarSeleccion(filas, ancla) {
  const nuevo = new Set(filas);
  for (const f of podarSeleccion()) if (!nuevo.has(f)) f.classList.remove('sel');
  for (const f of filas) f.classList.add('sel');
  seleccionadas = filas;
  filaAncla = ancla || null;
}

/* Una fila sola seleccionada (y de ancla), o ninguna con `null`. Es lo que
 * usan SUPR, Esc y el clic fuera de las filas. */
function seleccionar(fila) {
  if (fila) {
    if (seleccionadas.length === 1 && seleccionadas[0] === fila && filaAncla === fila) return;
    aplicarSeleccion([fila], fila);
  } else {
    if (!seleccionadas.length && !filaAncla) return;
    aplicarSeleccion([], null);
  }
}

/* El clic en una fila, con o sin modificadores. Traduce la selección a índices
 * dentro de SU lista —o `SIN_SELECCION` si no hay ninguna o es de otra—, deja
 * que `clicEnSeleccion` (seleccion.js) decida, y traduce el estado nuevo otra
 * vez a elementos. */
function clicEnFila(fila, e) {
  const cont = fila.closest('.pistas');
  if (!cont) return;
  const filas = [...cont.querySelectorAll('.pista')];
  const propias = podarSeleccion();
  const enEstaLista = propias.length > 0 && filas.includes(propias[0]);
  const estado = enEstaLista
    ? {
        seleccion: propias.filter((f) => filas.includes(f)).map((f) => filas.indexOf(f)),
        ancla: filaAncla ? filas.indexOf(filaAncla) : -1,
      }
    : SIN_SELECCION;
  const nuevo = clicEnSeleccion(estado, filas.indexOf(fila),
    { mayus: e.shiftKey, ctrl: e.ctrlKey || e.metaKey });
  aplicarSeleccion(nuevo.seleccion.map((i) => filas[i]), filas[nuevo.ancla] || null);
}

/* Quitar la pista seleccionada, SIN PREGUNTAR. Es lo que hace que la lista se
 * pueda limpiar de un tirón en vez de a base de confirmaciones, y solo se
 * sostiene porque Ctrl+Z la devuelve a su sitio exacto: por eso lo primero que
 * se guarda es de dónde salía. */
async function quitarSeleccionada() {
  podarSeleccion();
  /* Quitar de varias a la vez tiene su propia vuelta atrás por pista, y
   * encadenarlas sin que el usuario lo vea es pedirle que se fíe. Se avisa y no
   * se toca nada: deja una sola seleccionada y que repita. */
  if (seleccionadas.length > 1) {
    toast(texto('app.suprUnaAUna'));
    return;
  }
  const filaSel = seleccionadas[0];
  if (!filaSel || !document.contains(filaSel)) { seleccionar(null); return; }
  const ctx = filaSel.dataset.ctx || '';
  /* La marca ya existe en cualquier lista (ver `onClicContenido`), pero SUPR
   * solo tiene algo que hacer en una playlist: de un álbum o de un top no hay
   * nada que quitar. Sin este aviso, pulsar SUPR ahí no hacía nada y en
   * silencio parecía que el teclado se había quedado sordo. */
  if (!ctx.startsWith('playlist:')) {
    toast(texto('app.suprSoloPlaylist'));
    return;
  }
  const key = +ctx.slice(9);
  const p = state.playlists.find(x => x.key === key);
  const datos = cachePl.get(key);
  if (!p || !datos) return;

  const cont = filaSel.closest('.pistas');
  const indice = [...cont.querySelectorAll('.pista')].indexOf(filaSel);
  const pista = datos.pistas[indice];
  const fila = datos.filas[indice];
  if (!pista || !fila) return;
  const anterior = indice === 0 ? 0 : datos.filas[indice - 1].ii;

  // Se quita de la pantalla antes de que conteste Plex: el gesto es de paso.
  const elemento = filaSel;
  const siguiente = elemento.nextElementSibling;
  seleccionar(siguiente && siguiente.classList.contains('pista') ? siguiente : null);
  elemento.remove();
  renumerar(cont);
  datos.pistas.splice(indice, 1);
  datos.filas.splice(indice, 1);
  clavesPl.delete(key);     // esta lista ya no tiene lo que tenía
  p.leafCount = Math.max(0, p.leafCount - 1);
  pintarRail();

  try {
    await api.removeItem(key, fila.ii);
    deshacer.apuntar(texto('app.deshacerQuitarDePlaylist', { titulo: pista.t, playlist: p.title }),
      () => devolverAPlaylist(p, pista.k, anterior));
    toast(texto('app.fueraDePlaylist', { titulo: pista.t, playlist: p.title }));
  } catch (err) {
    toast(texto('app.errorQuitar', { error: err.message }), { error: true });
    await rehacerPlaylist(p);
  }
}

/* La lista tras un fallo de Plex, otra vez desde el servidor. El aviso del fallo
 * ya se ha dado; si esto también falla, la vista se queda como está. */
async function rehacerPlaylist(p) {
  try {
    repintarPlaylist(p, await traerPlaylist(p.key));
  } catch (err) {
    console.warn('main: could not reload the playlist', err);
  }
}

/* Devolver una pista a su sitio exacto. Plex solo sabe AÑADIR AL FINAL, así que
 * son dos pasos: se añade y después se mueve detrás de la que iba delante. Y
 * hace falta volver a pedir la lista en medio porque la pista devuelta es un
 * elemento NUEVO, con una identidad nueva que solo el servidor conoce. */
async function devolverAPlaylist(p, claveDePista, anterior) {
  await api.addItems(p.key, [claveDePista]);
  const d = await api.playlistItems(p.key);
  const nuevo = d.items[d.items.length - 1];
  if (nuevo) await api.moveItem(p.key, nuevo.ii, anterior);
  const datos = await traerPlaylist(p.key);
  p.leafCount = datos.pistas.length;
  pintarRail();
  repintarPlaylist(p, datos);
}

// Qué suena al pulsar play en cada sitio.
async function pistasDe(origen) {
  const [tipo, key] = origen.split(':');
  if (tipo === 'fav') return fav.pistasDeFav(origen.slice(4));
  /* La clave de una carpeta es una ruta —con barras, espacios y lo que haga
   * falta—, no el número que `+key` daría por hecho. Se resuelve aparte, igual
   * que Favoritos con la suya, antes de que el resto de la función llegue a
   * tocar `key`. */
  if (tipo === 'explorador') return Ex.pistasDeOrigen(origen.slice(Ex.ORIGEN_PFX.length));
  if (tipo === 'explorador-fav') return Ex.pistasFavoritasDeOrigen(origen.slice(Ex.ORIGEN_FAV_PFX.length));
  const k = +key;
  if (tipo === 'album') return { pistas: tracksOf(k), titulo: (state.albumByKey.get(k) || {}).t || texto('vista.album') };
  if (tipo === 'artista') {
    const discos = albumsOf(k);
    const pistas = [];
    for (const d of discos) pistas.push(...tracksOf(d.k));
    return { pistas, titulo: (state.artistByKey.get(k) || {}).t || texto('vista.artista') };
  }
  if (tipo === 'playlist') {
    const datos = cachePl.get(k) || await traerPlaylist(k);
    const pistas = datos.pistas;
    const p = state.playlists.find(x => x.key === k);
    return { pistas, titulo: p ? p.title : texto('vista.playlist') };
  }
  if (tipo === 'coleccion') {
    let albums = cacheCol.get(k);
    if (!albums) { const d = await api.collectionItems(k); albums = d.items; cacheCol.set(k, albums); }
    const pistas = [];
    for (const a of albums) pistas.push(...tracksOf(a.k));
    const c = state.collections.find(x => x.key === k);
    return { pistas, titulo: c ? c.title : texto('vista.coleccion') };
  }
  return { pistas: [], titulo: '' };
}

/* El turno de la última pulsación que pide sonar algo: la respuesta tardía de
 * una anterior no debe pisar lo que se pulsó después. */
let turnoPistas = 0;

/* `pistasDe` con aviso si falla; null si falla o si ya hay un turno más nuevo. */
async function pistasDelTurno(origen) {
  turnoPistas += 1;
  const turno = turnoPistas;
  try {
    const datos = await pistasDe(origen);
    return turno === turnoPistas ? datos : null;
  } catch (err) {
    if (turno === turnoPistas) toast(texto('app.errorAbrir', { error: err.message }), { error: true });
    return null;
  }
}

async function lanzar(origen, aleatorio) {
  const datos = await pistasDelTurno(origen);
  if (!datos) return;
  const { pistas, titulo } = datos;
  /* Las pistas de un disco que se está borrando no se pueden pedir: si quedan
   * referencias (cola, una playlist sin refrescar), el intento avisa en vez de
   * sonar un fichero que puede estar desapareciendo. */
  const libres = pistas.filter((t) => !estaBorrandoPista(t));
  if (!libres.length) {
    toast(texto(pistas.length ? 'edicion.borrar.enBorrado' : 'app.nadaQueReproducir'), { error: true });
    return;
  }
  if (aleatorio && !engine.player.aleatorio) engine.player.aleatorio = true;
  const [tipo] = origen.split(':');
  // En Favoritos la clave es el nombre del capítulo y en el Explorador la ruta
  // de la carpeta, ninguna de las dos un id numérico.
  const key = tipo === 'fav' ? origen.slice(4)
    : tipo === 'explorador' ? Ex.rutaDecodificada(origen.slice(Ex.ORIGEN_PFX.length))
    : tipo === 'explorador-fav' ? Ex.rutaDecodificada(origen.slice(Ex.ORIGEN_FAV_PFX.length))
    : +origen.split(':')[1];
  // El botón Aleatorio tiene que barajar ANTES de sonar: si no, la primera
  // pista siempre sería la primera del álbum o playlist, y solo el resto
  // saldría barajado. `barajarDeCero` le dice al motor que sortee también esa
  // primera pista en vez de tomar la que se le pide (aquí, la posición 0).
  engine.reproducir(libres, 0, { tipo, key, titulo }, { barajarDeCero: aleatorio });
}

/* Encolar no lleva turno: dos «añadir a la cola» seguidos valen los dos. */
async function encolarOrigen(origen, siguiente = false) {
  let pistas;
  try {
    ({ pistas } = await pistasDe(origen));
  } catch (err) {
    toast(texto('app.errorAbrir', { error: err.message }), { error: true });
    return;
  }
  if (!pistas.length) return;
  engine.encolar(pistas, siguiente);
}

/* Qué posición de la lista es la fila que se ha pulsado. Primero se prueba el
 * índice que la propia fila trae (`data-i`) y solo se busca por clave si ese no
 * casa —porque la lista se haya reordenado o pintado en otro orden—. Al revés
 * está mal: en una playlist la misma canción puede estar dos veces, y buscar
 * por clave devuelve siempre la primera, así que pulsar la segunda hacía sonar
 * la de más arriba. */
function posicionDeFila(pistas, k, i) {
  if (pistas[i] && pistas[i].k === k) return i;
  const idx = pistas.findIndex(t => t.k === k);
  if (idx >= 0) return idx;
  return Math.max(0, Math.min(i || 0, pistas.length - 1));
}

async function sonarDesdeFila(fila) {
  const ctx = fila.dataset.ctx || '';
  const k = +fila.dataset.pista;
  const i = +fila.dataset.i;
  // También las ramas sin espera: lo pedido antes y aún en camino ya no vale.
  turnoPistas += 1;
  if (ctx.startsWith('album:') || ctx.startsWith('playlist:') || ctx.startsWith('coleccion:')) {
    const datos = await pistasDelTurno(ctx);
    if (!datos) return;
    const { pistas, titulo } = datos;
    const [tipo, key] = ctx.split(':');
    engine.reproducir(pistas, posicionDeFila(pistas, k, i), { tipo, key: +key, titulo });
    return;
  }
  if (ctx.startsWith('fav:')) {
    const id = ctx.slice(4);
    const { pistas, titulo } = fav.pistasDeFav(id);
    engine.reproducir(pistas, posicionDeFila(pistas, k, i), { tipo: 'fav', key: id, titulo });
    return;
  }
  /* Las favoritas de una carpeta van ANTES de la carpeta entera: aunque los dos
   * prefijos no se solapan —`explorador-fav:` no empieza por `explorador:`—, el
   * orden deja claro que pulsar una fila de la lista de favoritas suena DENTRO
   * de las favoritas, no dentro de la carpeta entera. */
  if (ctx.startsWith(Ex.ORIGEN_FAV_PFX)) {
    const rutaCod = ctx.slice(Ex.ORIGEN_FAV_PFX.length);
    const { pistas, titulo } = Ex.pistasFavoritasDeOrigen(rutaCod);
    engine.reproducir(pistas, posicionDeFila(pistas, k, i),
      { tipo: 'explorador-fav', key: Ex.rutaDecodificada(rutaCod), titulo });
    return;
  }
  if (ctx.startsWith(Ex.ORIGEN_PFX)) {
    // Misma idea que Favoritos justo arriba: la clave es la ruta de la
    // carpeta, así que se saca aparte en vez de fiarla a `ctx.split(':')`.
    const rutaCod = ctx.slice(Ex.ORIGEN_PFX.length);
    const { pistas, titulo } = Ex.pistasDeOrigen(rutaCod);
    engine.reproducir(pistas, posicionDeFila(pistas, k, i),
      { tipo: 'explorador', key: Ex.rutaDecodificada(rutaCod), titulo });
    return;
  }
  if (ctx.startsWith('artista-top:')) {
    /* `ctx` lleva la pestaña y el tope, no solo la clave del artista: es lo
     * que hace falta para reconstruir EXACTAMENTE la lista que se está
     * viendo. Con un 5 fijo, como estaba antes, pulsar la fila 12 de una
     * lista de 20 habría sonado la 12 de un top de 5, que ni existe. */
    const [, akStr, pestana, topeStr] = ctx.split(':');
    const ak = +akStr;
    const lista = pestana === 'fav' ? favTracksOf(ak) : topTracksOf(ak, +topeStr || 5);
    engine.reproducir(lista, posicionDeFila(lista, k, i),
      { tipo: 'artista', key: ak, titulo: (state.artistByKey.get(ak) || {}).t || '' });
    return;
  }
  /* Búsqueda u otro contexto suelto: suena esa sola, y es a propósito. Los
   * resultados de una búsqueda no son una lista que nadie haya pedido oír
   * seguida —son lo que ha casado con unas letras—, así que encolarlos enteros
   * pondría a sonar detrás cosas que no vienen a cuento. */
  const t = state.byKey.get(k);
  if (t) engine.reproducir([t], 0, null);
}

function menuPista(k, e) {
  const t = state.byKey.get(k);
  if (!t) return;
  /* Con Edición activa, «Copiar ruta» deja su sitio a «Carpeta» (mover la
   * carpeta de la pista a un destino cercano); sin ella se queda como estaba. */
  const ajustesEdicion = Cfg.ajustesAhora();
  const conCarpeta = !!(ajustesEdicion && ajustesEdicion.edicionActivo) && !!t.f;
  const items = [
    { label: texto('app.reproducirAhora'), icon: 'play', action: () => engine.reproducir([t], 0, null) },
    { label: texto('vista.sonarContinuacion'), icon: 'chevR', action: () => engine.encolar([t], true) },
    { label: texto('vista.anadirCola'), icon: 'cola', action: () => engine.encolar([t]) },
    { sep: true },
    ...(t.ak ? [{ label: texto('app.irAlArtista'), icon: 'micro', action: () => { location.hash = `#/artista/${t.ak}`; } }] : []),
    ...(t.bk ? [{ label: texto('app.irAlAlbum'), icon: 'disco', action: () => { location.hash = `#/album/${t.bk}`; } }] : []),
    { sep: true },
    { label: texto('app.anadirAPlaylist'), icon: 'lista', action: () => menuPlaylists([k], e.clientX, e.clientY) },
    { label: t.ap ? texto('apunte.editar') : texto('apunte.anadir'), icon: 'lapiz', action: () => editarApunte(`pista:${k}`) },
    conCarpeta
      ? { label: texto('edicion.moverPista.accion'), icon: 'carpeta', action: () => abrirMoverPista(k) }
      : { label: texto('vista.copiarRuta'), icon: 'copiar', action: () => copiar(t.f) },
  ];
  openMenu(items, e.clientX, e.clientY, { minWidth: 216 });
}

/* Los datos que necesita el modal de un apunte, por tipo. null si el elemento
 * ya no está en memoria. */
function datosDeApunte(tipo, key) {
  if (tipo === 'album') {
    const a = state.albumByKey.get(key);
    return a ? { titulo: a.t, texto: a.ap || '', section: state.sectionId } : null;
  }
  if (tipo === 'artista') {
    const a = state.artistByKey.get(key);
    return a ? { titulo: a.t, texto: a.ap || '', section: state.sectionId } : null;
  }
  if (tipo === 'pista') {
    const t = state.byKey.get(key);
    return t ? { titulo: t.t, texto: t.ap || '', section: state.sectionId } : null;
  }
  if (tipo === 'playlist') {
    const p = state.playlists.find(x => x.key === key);
    return p ? { titulo: p.title, texto: p.summary || '', section: 0 } : null;
  }
  if (tipo === 'coleccion') {
    const c = state.collections.find(x => x.key === key);
    return c ? { titulo: c.title, texto: c.summary || '', section: state.sectionId } : null;
  }
  return null;
}

/* Abre el modal del apunte de `<tipo>:<key>`. */
function editarApunte(ident) {
  const [tipo, clave] = ident.split(':');
  const key = +clave;
  const d = datosDeApunte(tipo, key);
  if (!d) return;
  abrirApunte({
    tipo, key, titulo: d.titulo, texto: d.texto, section: d.section,
    alGuardar: (texto) => aplicarApunte(tipo, key, texto),
  });
}

/* Deja el apunte nuevo en memoria y repinta lo que lo enseña. En álbum y
 * artista hay que tocar ADEMÁS el mapa del meta (state.albumMeta /
 * state.artistMeta): buildAlbums y buildArtists rehacen sus objetos desde ahí
 * en el siguiente setIndex (el que pide el parche de notas al calificar), y si
 * no se actualiza, el apunte se perdería. */
function aplicarApunte(tipo, key, texto) {
  if (tipo === 'album') {
    const a = state.albumByKey.get(key);
    if (a) a.ap = texto;
    const m = state.albumMeta[key] || (state.albumMeta[key] = {});
    if (texto) m.ap = texto; else delete m.ap;
  } else if (tipo === 'artista') {
    const a = state.artistByKey.get(key);
    if (a) a.ap = texto;
    const m = state.artistMeta[key] || (state.artistMeta[key] = {});
    if (texto) m.ap = texto; else delete m.ap;
  } else if (tipo === 'pista') {
    const t = state.byKey.get(key);
    if (t) t.ap = texto;
  } else if (tipo === 'playlist') {
    const p = state.playlists.find(x => x.key === key);
    if (p) p.summary = texto;
  } else if (tipo === 'coleccion') {
    const c = state.collections.find(x => x.key === key);
    if (c) c.summary = texto;
  }
  enrutar(true);
}

/* Mover una pista de sitio. El DOM ya lo ha cambiado el arrastre —por eso esto
 * no repinta—; aquí se ponen de acuerdo las listas en memoria y Plex.
 *
 * `after` es la identidad de la pista que queda DELANTE en el orden nuevo, o 0
 * si va la primera. Es lo que entiende Plex y por eso se calcula después de
 * mover, no antes. */
async function moverEnPlaylist(p, desde, hasta, { apuntable = true } = {}) {
  const datos = cachePl.get(p.key);
  if (!datos || desde === hasta) return;

  const [pista] = datos.pistas.splice(desde, 1);
  const [fila] = datos.filas.splice(desde, 1);
  datos.pistas.splice(hasta, 0, pista);
  datos.filas.splice(hasta, 0, fila);

  const after = hasta === 0 ? 0 : datos.filas[hasta - 1].ii;
  try {
    await api.moveItem(p.key, fila.ii, after);
    if (apuntable) {
      deshacer.apuntar(texto('app.deshacerMover', { titulo: pista.t }), () => volverAMover(p, hasta, desde));
    }
  } catch (err) {
    /* Si Plex no lo acepta, la lista en memoria se queda mintiendo respecto a
     * lo que hay en el servidor, así que se rehace desde cero. */
    toast(texto('app.errorMover', { error: err.message }), { error: true });
    await rehacerPlaylist(p);
  }
}

/* Deshacer un movimiento. Además de las listas y de Plex hay que mover la fila
 * en la pantalla, si se sigue mirando esa playlist: el arrastre la dejó donde
 * estaba y nadie más la va a devolver. */
async function volverAMover(p, desde, hasta) {
  await moverEnPlaylist(p, desde, hasta, { apuntable: false });
  const cont = document.querySelector('#vista-in .pistas');
  if (!cont || location.hash !== `#/playlist/${p.key}`) return;
  const filas = [...cont.querySelectorAll('.pista')];
  const f = filas[desde];
  const objetivo = filas[hasta];
  if (!f || !objetivo) return;
  if (hasta > desde) objetivo.after(f); else objetivo.before(f);
  renumerar(cont);
}

/* Mover VARIAS pistas de sitio, como bloque. El DOM ya lo ha reordenado el
 * arrastre de una vez —por eso esto no repinta—; aquí se ponen de acuerdo las
 * listas en memoria y Plex. El servidor solo sabe mover una pista detrás de
 * otra, así que se ENCADENAN los movimientos que calcula `reordenarBloque`, y
 * el bloque entero apunta UN solo paso de deshacer. */
async function moverBloqueEnPlaylist(p, bloque, hueco) {
  const datos = cachePl.get(p.key);
  /* El DOM ya está reordenado por el arrastre: sin la lista en memoria no se
   * puede seguir, así que se rehace desde Plex para no dejar la pantalla
   * mintiendo, igual que si fallara un movimiento. */
  if (!datos) { repintarPlaylist(p, await traerPlaylist(p.key)); return; }

  const orden = datos.filas.map((f) => f.ii);
  const ids = bloque.map((i) => datos.filas[i].ii);
  const paso = reordenarBloque(orden, ids, hueco);
  if (!paso.movimientos.length) return;

  aplicarOrdenDePlaylist(datos, paso.orden);

  try {
    for (const m of paso.movimientos) await api.moveItem(p.key, m.item, m.after);
    deshacer.apuntar(texto('app.deshacerMoverVarias', { n: ids.length }),
      () => volverAOrdenar(p, orden));
  } catch (err) {
    /* Si Plex falla a mitad, el DOM y la memoria quedan mintiendo: se rehace
     * desde cero, como en el movimiento de una sola pista. */
    toast(texto('app.errorMover', { error: err.message }), { error: true });
    await rehacerPlaylist(p);
  }
}

/* Deshacer el movimiento de un bloque: deja la playlist en el orden que tenía.
 * No siempre es otro movimiento de bloque —si las filas se habían seleccionado
 * sueltas, estaban separadas—, así que se recolocan las que hagan falta con
 * `movimientosDeOrdenar`, dentro del único paso de deshacer que ve el usuario. */
async function volverAOrdenar(p, objetivo) {
  const datos = cachePl.get(p.key);
  if (!datos) return;
  const actual = datos.filas.map((f) => f.ii);
  const movimientos = movimientosDeOrdenar(actual, objetivo);
  if (!movimientos.length) return;

  const cont = location.hash === `#/playlist/${p.key}` ? document.querySelector('#vista-in .pistas') : null;
  const filas = cont ? [...cont.querySelectorAll('.pista')] : [];
  const porId = filas.length === actual.length
    ? new Map(actual.map((ii, i) => [ii, filas[i]]))
    : null;

  aplicarOrdenDePlaylist(datos, objetivo);
  if (porId) {
    const ordenadas = objetivo.map((ii) => porId.get(ii)).filter(Boolean);
    if (ordenadas.length === objetivo.length) { reordenarFilas(cont, ordenadas); renumerar(cont); }
  }

  try {
    for (const m of movimientos) await api.moveItem(p.key, m.item, m.after);
  } catch (err) {
    toast(texto('app.errorMover', { error: err.message }), { error: true });
    await rehacerPlaylist(p);
  }
}

/* Reordena las dos listas paralelas de `datos` (pistas y filas) al orden de
 * identidades que se le pasa, sin tocar Plex. */
function aplicarOrdenDePlaylist(datos, orden) {
  const porId = new Map(datos.filas.map((fila, i) => [fila.ii, { pista: datos.pistas[i], fila }]));
  datos.pistas = orden.map((ii) => porId.get(ii).pista);
  datos.filas = orden.map((ii) => porId.get(ii).fila);
}

/* --- soltar una imagen sobre la carátula (tarea 43) ----------------------- */

/* La playlist que se está viendo, si es de las que el editor deja cambiar la
 * carátula: las inteligentes de Plex no. */
function playlistEditableDeLaVista() {
  const m = /^#\/playlist\/(\d+)/.exec(location.hash);
  if (!m) return null;
  const p = state.playlists.find((x) => x.key === +m[1]);
  return p && !p.smart ? p : null;
}

function marcarSoltar(encima) {
  const caja = $in.querySelector('.hero-arte-soltar');
  if (!caja) return;
  caja.classList.add('soltando');
  caja.classList.toggle('encima', !!encima);
}

function quitarMarcaSoltar() {
  const caja = $in.querySelector('.hero-arte-soltar');
  if (caja) caja.classList.remove('soltando', 'encima');
}

/* Los tres manejadores comprueban lo mismo —playlist editable y arrastre de
 * imagen— porque un dragenter sin el preventDefault del dragover no habilita el
 * soltado, y el navegador abriría la imagen en una pestaña. */
function alEntrarFichero(e) {
  if (!playlistEditableDeLaVista()) return;
  if (!esArrastreDeImagen(e.dataTransfer && e.dataTransfer.types, e.dataTransfer && e.dataTransfer.items)) return;
  e.preventDefault();
  marcarSoltar(false);
}

function alSobreFichero(e) {
  if (!playlistEditableDeLaVista()) return;
  if (!esArrastreDeImagen(e.dataTransfer && e.dataTransfer.types, e.dataTransfer && e.dataTransfer.items)) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  marcarSoltar(!!(e.target.closest && e.target.closest('.hero-arte-soltar')));
}

function alSalirFichero(e) {
  if (e.relatedTarget && $in.contains(e.relatedTarget)) return;
  quitarMarcaSoltar();
}

function alSoltarFichero(e) {
  const p = playlistEditableDeLaVista();
  if (!p) return;
  if (!esArrastreDeImagen(e.dataTransfer && e.dataTransfer.types, e.dataTransfer && e.dataTransfer.items)) return;
  e.preventDefault();
  quitarMarcaSoltar();
  const fichero = e.dataTransfer.files && e.dataTransfer.files[0];
  if (fichero) cambiarCaratulaDeLista(fichero, { item: p, alCambiar: () => { pintarRail(); enrutar(true); } });
}

/* El nombre y la carátula, en la pantalla compartida con las colecciones. De
 * ahí cuelga también eliminar la playlist, que es donde se busca y donde no se
 * pulsa sin querer. Las inteligentes de Plex no se editan aquí: su contenido lo
 * decide una consulta y el nombre se lo pone ella. */
function editarPlaylist(key) {
  const p = state.playlists.find(x => x.key === key);
  if (!p) return;
  if (p.smart) { toast(texto('app.playlistInteligente')); return; }
  abrirEditor({
    tipo: 'playlist',
    item: p,
    alCambiar: () => { pintarRail(); enrutar(true); },
    alBorrar: () => borrarPlaylist(p),
    apuntes: {
      activo: apuntesActivo(),
      marcada: apuntesActivo() && P.esApunte(clavesApuntes(), key),
      guardar: (marcada) => marcarApunte(p, marcada, { avisar: false }),
    },
  });
}

/* El menú del botón derecho de una fila del carril (tarea 55): «Renombrar»
 * siempre, y en una playlist con el módulo Apuntes encendido, la entrada de
 * Apuntes la última tras un separador. Las listas inteligentes no se renombran
 * desde aquí: la opción sale deshabilitada con el motivo. */
function menuCarril(key, tipo, x, y) {
  const esPlaylist = tipo === 'playlist';
  const p = (esPlaylist ? state.playlists : state.collections).find((x2) => x2.key === key);
  if (!p) return;
  const apunte = esPlaylist && P.esApunte(clavesApuntes(), key);
  const items = [];
  for (const que of P.ordenMenuCarril({ tipo, apuntesActivo: apuntesActivo() })) {
    if (que === 'renombrar') {
      items.push({
        label: texto('carril.renombrar'), icon: 'lapiz', disabled: !!p.smart,
        sub: p.smart ? texto('carril.soloPlex') : '',
        action: () => empezarRenombrar(tipo, key),
      });
    } else if (que === 'sep') {
      items.push({ sep: true });
    } else if (que === 'apuntes') {
      items.push({
        label: apunte ? texto('apuntesPl.sacar') : texto('apuntesPl.mover'),
        icon: apunte ? 'lista' : 'cuaderno',
        action: () => marcarApunte(p, !apunte, { avisar: true }),
      });
    }
  }
  openMenu(items, x, y);
}

/* El nombre, por la ruta que toque. La colección necesita además su sección
 * —Plex edita los metadatos de una colección a través de la biblioteca a la que
 * pertenece— y la playlist no. Mismo camino que el editor de playlists. */
/* Renombra por clave y busca la lista en el estado al terminar: el deshacer
 * puede llegar después de que el estado se haya recargado con otros objetos. */
async function renombrarLista(tipo, key, nombre, section) {
  if (tipo === 'playlist') await api.updatePlaylist(key, { title: nombre });
  else await api.updateCollection(key, { title: nombre, section });
  const item = (tipo === 'playlist' ? state.playlists : state.collections).find((x) => x.key === key);
  if (item) item.title = nombre;
}

/* Tras renombrar: el carril y, si la lista o la búsqueda están abiertas, su
 * vista. Fuera de ahí el estado ya lleva el nombre nuevo y no hay que repintar
 * nada. */
function refrescarTrasRenombrar(tipo, key) {
  pintarRail();
  const [base, arg] = location.hash.slice(2).split('/');
  if ((base === tipo && +arg === key) || base === 'buscar') enrutar(true);
}

/* Convierte el nombre de una fila del carril en un campo editable en el sitio:
 * Enter guarda, Escape cancela y perder el foco con cambios guarda (sin
 * cambios, cancela). Un nombre vacío no vale: no se guarda. Entra en la pila de
 * deshacer como el resto de cambios de playlists. */
function empezarRenombrar(tipo, key) {
  const fila = document.querySelector(`#rail-lista .rail-fila[data-lista-key="${key}"]`);
  if (!fila || fila.querySelector('.rail-fila-edit')) return;
  const span = fila.querySelector('.rail-fila-t');
  const item = (tipo === 'playlist' ? state.playlists : state.collections).find((x) => x.key === key);
  if (!span || !item || item.smart) return;
  const original = item.title;

  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'rail-fila-edit';
  input.value = original;
  input.setAttribute('aria-label', texto('editor.nombre'));
  span.replaceWith(input);
  fila.classList.add('editando');
  input.focus();
  input.select();

  let terminado = false;
  const cancelar = () => {
    if (terminado) return;
    terminado = true;
    input.replaceWith(span);
    fila.classList.remove('editando');
  };
  const guardar = async () => {
    if (terminado) return;
    const nuevo = P.nombreRenombrado(original, input.value);
    if (nuevo == null) { cancelar(); return; }
    terminado = true;
    input.replaceWith(span);
    fila.classList.remove('editando');
    const section = tipo === 'coleccion' ? state.sectionId : undefined;
    try {
      await renombrarLista(tipo, key, nuevo, section);
      deshacer.apuntar(texto('editor.cambioDeNombre', { nombre: nuevo }),
        () => renombrarLista(tipo, key, original, section).then(() => refrescarTrasRenombrar(tipo, key)));
      refrescarTrasRenombrar(tipo, key);
      toast(texto('editor.avisoNombre'));
    } catch (err) {
      refrescarTrasRenombrar(tipo, key);
      toast(texto('carril.errorRenombrar', { error: err.message }), { error: true, ms: 8000 });
    }
  };

  input.addEventListener('keydown', (e) => {
    e.stopPropagation();
    if (e.key === 'Enter') { e.preventDefault(); guardar(); }
    else if (e.key === 'Escape') { e.preventDefault(); cancelar(); }
  });
  input.addEventListener('blur', () => { guardar(); });
  /* Mientras se edita, la fila es un enlace: el clic no navega y ningún gesto
   * llega a la fila (ni arrastra ni selecciona), pero el ratón sigue colocando
   * el cursor y seleccionando dentro del campo. */
  input.addEventListener('click', (e) => { e.preventDefault(); e.stopPropagation(); });
  for (const gesto of ['pointerdown', 'mousedown', 'dblclick', 'dragstart']) {
    input.addEventListener(gesto, (e) => e.stopPropagation());
  }
}

/* Marca o desmarca una playlist como apunte, guarda en ajustes y (según el
 * caso) avisa con deshacer. La casilla del editor llama con `avisar:false`
 * porque ahí ya hay el aviso del guardado. Devuelve `true` si el ajuste quedó
 * guardado (o no había nada que cambiar) y `false` si falló, para que el editor
 * no registre un deshacer de un cambio que no ha pasado. */
async function marcarApunte(p, marcar, { avisar }) {
  const antes = clavesApuntes();
  const despues = marcar
    ? [...antes.filter((k) => k !== p.key), p.key]
    : antes.filter((k) => k !== p.key);
  if (despues.length === antes.length && antes.includes(p.key) === marcar) return true;

  try {
    await Cfg.guardarAjustes({ apuntesClaves: despues });
    pintarRail();
    destelloApuntes(p.key);
    if (avisar) {
      const volver = () => restaurarApuntes(antes);
      toast(marcar ? texto('apuntesPl.movida', { nombre: p.title })
        : texto('apuntesPl.sacada', { nombre: p.title }), {
        actionLabel: texto('apuntesPl.deshacer'), onAction: volver, ms: 5000,
      });
      deshacer.apuntar(texto(marcar ? 'apuntesPl.deshacerMover' : 'apuntesPl.deshacerSacar', { nombre: p.title }), volver);
    }
    return true;
  } catch (err) {
    toast(texto('ui.errorGuardar', { error: err.message }), { error: true });
    return false;
  }
}

async function restaurarApuntes(claves) {
  try { await Cfg.guardarAjustes({ apuntesClaves: claves }); pintarRail(); destelloApuntes(); }
  catch (err) { toast(texto('ui.errorGuardar', { error: err.message }), { error: true }); }
}

/* El destello de la cabecera de «Apuntes» al mover algo, y `.recien` en la
 * fila si la sección está desplegada. */
function destelloApuntes(key) {
  const cab = document.querySelector('.rail-apuntes-cab');
  if (cab) {
    cab.classList.remove('destello');
    void cab.offsetWidth;   // reinicia la animación
    cab.classList.add('destello');
    setTimeout(() => cab.classList.remove('destello'), 1300);
  }
  if (key == null) return;
  const fila = document.querySelector(`#rail-lista .rail-fila[data-lista-key="${key}"]`);
  if (fila && document.querySelector('.rail-apuntes[data-abierto="true"]')) {
    fila.classList.add('recien');
    setTimeout(() => fila.classList.remove('recien'), 1300);
  }
}

function editarColeccion(key) {
  const c = state.collections.find(x => x.key === key);
  if (!c) return;
  if (c.smart) { toast(texto('app.coleccionInteligente')); return; }
  abrirEditor({
    tipo: 'coleccion', item: c, section: state.sectionId,
    alCambiar: () => { pintarRail(); enrutar(true); },
    alBorrar: () => borrarColeccion(c),
  });
}

/* Eliminar una colección entera. Pregunta, y por la misma razón que la
 * playlist: no entra en el deshacer porque recrearla no devolvería la misma
 * —perdería la carátula y la fecha—, y la regla de la casa es que solo pregunta
 * lo que no tiene vuelta atrás.
 *
 * Se dice que los discos no se tocan, porque es lo primero que uno teme al ver
 * un botón rojo en una pantalla llena de portadas. */
async function borrarColeccion(c) {
  const ok = await confirmModal({
    title: texto('app.eliminarColeccionTitulo'),
    message: texto('app.eliminarColeccionMensaje', {
      titulo: c.title, n: fmtNum(c.leafCount), albumes: plural('vista.albumes', c.leafCount),
    }),
    okLabel: texto('app.eliminar'), danger: true,
  });
  if (!ok) return;
  try {
    await api.deleteCollection(c.key);
    olvidarColeccion(c.key);
    await refrescarListas();
    location.hash = '#/colecciones';
    toast(texto('app.coleccionEliminada', { titulo: c.title }));
  } catch (err) { toast(texto('app.errorEliminar', { error: err.message }), { error: true }); }
}

async function copiarColeccionComoTexto(key) {
  const c = state.collections.find(x => x.key === key);
  const albumes = cacheCol.get(key);
  if (!c || !albumes) return;
  const cuerpo = comoTexto(c.title, albumes.map(a => {
    const l = state.albumByKey.get(a.k) || a;
    const artista = l.ak ? artistLabel(l) : (a.a || '');
    return `${artista} - ${l.t || a.t}${l.y ? ` [${l.y}]` : ''}`;
  }));
  await copiar(cuerpo, texto('app.coleccionCopiada', {
    titulo: c.title, n: albumes.length, albumes: plural('vista.albumes', albumes.length),
  }));
}

/* EL MODO BORRADO de una colección. Es un interruptor y no un botón de acción
 * a propósito: quitar discos de una colección se hace de varios en varios —se
 * entra a limpiar—, y obligar a encender el modo una vez es más barato que
 * poner una papelera permanente en cada portada, que sería un accidente
 * esperando. Mientras está encendido, la papelera SUSTITUYE al play. */
function alternarModoBorrado(boton) {
  const rejilla = document.getElementById('rejilla-coleccion');
  if (!rejilla) { toast(texto('app.coleccionSinDiscos')); return; }
  const encendido = rejilla.classList.toggle('modo-borrado');
  boton.classList.toggle('borrando', encendido);
  boton.title = encendido ? texto('app.salirModoBorrado') : texto('vista.quitarDiscosColeccion');
  if (encendido) toast(texto('app.modoBorradoActivado'));
}

async function quitarDeColeccion(boton) {
  const rejilla = document.getElementById('rejilla-coleccion');
  const clave = +rejilla.dataset.coleccion;
  const bk = +boton.dataset.quitar;
  const c = state.collections.find(x => x.key === clave);
  const al = state.albumByKey.get(bk);
  const titulo = (al && al.t) || texto('app.eseDisco');

  try {
    await api.removeAlbum(clave, bk);
    olvidarColeccion(clave);
    if (c) c.leafCount = Math.max(0, c.leafCount - 1);
    pintarRail();
    /* La tarjeta se va sola, sin repintar la colección entera: repintar
     * apagaría el modo borrado justo cuando se está usando para quitar varios. */
    const tarjeta = boton.closest('.tarjeta');
    if (tarjeta) tarjeta.remove();
    deshacer.apuntar(texto('app.deshacerQuitarDeColeccion', { titulo, coleccion: c ? c.title : texto('app.laColeccion') }), async () => {
      await api.addAlbums(clave, [bk]);
      const items = (await api.collectionItems(clave)).items;
      cacheCol.set(clave, items);
      if (c) c.leafCount = items.length;
      pintarRail();
      /* Se repinta en el sitio, no re-enrutando: pasar otra vez por el enrutado
       * deja la ficha en «Cargando…» mientras llega y manda el scroll arriba. */
      if (location.hash === `#/coleccion/${clave}`) {
        const alto = $vista.scrollTop;
        $in.innerHTML = V.vistaColeccion(c, items);
        $vista.scrollTop = alto;
      }
    });
    toast(texto('app.fueraDeColeccion', { titulo }));
  } catch (err) { toast(texto('app.errorQuitar', { error: err.message }), { error: true }); }
}

/* La playlist entera en texto plano, para pegarla en cualquier sitio: un
 * mensaje, una nota, un correo. Es el formato que uno escribiría a mano si
 * tuviera que contarle a alguien qué hay en la lista. */
async function copiarPlaylistComoTexto(key) {
  const p = state.playlists.find(x => x.key === key);
  const datos = cachePl.get(key);
  if (!p || !datos) return;
  const cuerpo = comoTexto(p.title, datos.pistas.map(pistaEnTexto));
  await copiar(cuerpo, texto('app.playlistCopiada', {
    titulo: p.title, n: datos.pistas.length, canciones: plural('favoritos.canciones', datos.pistas.length),
  }));
}

/* El zip de una playlist lo descarga el navegador, no `fetch`: un `fetch`
 * tendría el zip entero en la memoria del navegador, y la cookie de sesión y el
 * nombre que pone el servidor viajan solos en un `<a download>` sintético. Si
 * la ficha ya está abierta y se sabe que no trae pistas, ni se pide: la tostada
 * lo dice y evita una descarga fallida. */
function exportarPlaylist(key) {
  const p = state.playlists.find(x => x.key === key);
  const datos = cachePl.get(key);
  if (datos && !datos.pistas.length) {
    toast(texto('app.playlistVaciaExportar'));
    return;
  }
  const a = document.createElement('a');
  a.href = `/api/playlists/${key}/zip`;
  a.setAttribute('download', '');
  document.body.appendChild(a);
  a.click();
  a.remove();
  toast(texto('app.exportando', { titulo: p ? p.title : key }));
}

/* Una pista en un renglón, tal y como se le contaría a alguien por escrito:
 * quién, qué, cuánto dura y de qué disco sale. El álbum y el año van juntos
 * entre corchetes porque son la misma cosa —de dónde viene— y separarlos
 * obligaría a leer dos veces. */
function pistaEnTexto(t) {
  const disco = [t.b, t.y].filter(Boolean).join('/');
  return `${artistLabel(t)} - ${t.t} - ${fmtDur(t.d)}${disco ? ` [${disco}]` : ''}`;
}

/* El título, una línea en blanco y la lista numerada. Sirve igual para una
 * playlist y para una colección; lo que cambia es qué hay en cada renglón. */
function comoTexto(titulo, renglones) {
  const cuerpo = renglones.map((r, i) => `${i + 1}. ${r}`).join('\n');
  return `${titulo}\n\n${cuerpo}`;
}

async function borrarPlaylist(p) {
  const ok = await confirmModal({
    title: texto('app.eliminarPlaylistTitulo'),
    message: texto('app.eliminarPlaylistMensaje', {
      titulo: p.title, n: fmtNum(p.leafCount), pistas: plural('vista.pistas', p.leafCount),
    }),
    okLabel: texto('app.eliminar'), danger: true,
  });
  if (!ok) return;
  try {
    await api.deletePlaylist(p.key);
    olvidarPlaylist(p.key);
    await refrescarListas();
    location.hash = '#/playlists';
    toast(texto('app.playlistEliminada', { titulo: p.title }));
  } catch (err) { toast(texto('app.errorEliminar', { error: err.message }), { error: true }); }
}

/* Los títulos entre comillas, separados con comas y «y» antes del último. Con
 * más de tres se cortan a tres y se dice cuántos van por detrás: la pregunta
 * cabe en la pantalla y sigue diciendo la verdad. */
function listaDeTitulos(titulos) {
  const partes = titulos.slice(0, 3).map(t => texto('app.tituloEntreComillas', { titulo: t }));
  if (titulos.length > 3) partes.push(texto('app.masTitulos', { n: titulos.length - 3 }));
  if (partes.length === 1) return partes[0];
  return texto('app.listaYUltimo', { lista: partes.slice(0, -1).join(', '), ultimo: partes[partes.length - 1] });
}

/* Añadir al final de una playlist arrastrando una o varias pistas hasta su
 * fila en la barra lateral (`arrastre.js`, `alSoltarFuera`). Mismo camino que
 * «Añadir a playlist…» del menú de una fila (`menuPlaylists`, aquí abajo): se
 * invalida la caché de la playlist, sube su contador, se repinta la barra y se
 * avisa con una tostada.
 *
 * Plex admite duplicados, pero en esta casa la regla es preguntar antes de
 * repetir. A diferencia del menú, que no puede esperar a la red mientras el
 * puntero aguanta, aquí sí se espera a saber qué trae la playlist: si alguna de
 * las que se arrastran ya está, se pregunta si se añaden otra vez, y si no, se
 * añaden las que falten. Si la consulta falla, se añaden todas sin preguntar:
 * fallar hacia dejar añadir es mejor que bloquear por un dato que no se tiene. */
async function añadirArrastrando(filaPista, filaDestino) {
  const ks = pistasArrastradas(filaPista);
  const key = +filaDestino.dataset.listaKey;
  const p = state.playlists.find(x => x.key === key);
  if (!p) return;

  let dentro = null;
  try { dentro = await clavesDePlaylist(key); }
  catch (err) {
    console.warn(`No se pudo comprobar qué trae la playlist; se añaden todas: ${err.message}`);
  }

  const ya = dentro ? ks.filter(k => dentro.has(k)) : [];
  const faltan = dentro ? ks.filter(k => !dentro.has(k)) : ks;

  let lista = ks;
  if (ya.length) {
    const titulo = (k) => { const t = state.byKey.get(k); return (t && t.t) || texto('app.pistaGenerica'); };
    const nombres = listaDeTitulos(ya.map(titulo));
    const message = ks.length === 1
      ? texto('app.playlistDuplicadaUna', { titulo: titulo(ks[0]) })
      : plural('app.playlistDuplicadaVarias', ya.length, { ya: ya.length, total: ks.length, nombres });
    const ok = await confirmModal({
      title: plural('app.yaEstaEnPlaylist', ya.length, { playlist: p.title }),
      message,
      okLabel: texto('app.anadirOtraVez'),
      cancelLabel: faltan.length ? texto('app.soloLasQueFaltan') : texto('app.noAnadir'),
    });
    lista = ok ? ks : faltan;
    if (!lista.length) return;
  }

  const n = lista.length;
  try {
    await api.addItems(p.key, lista);
    olvidarPlaylist(p.key);
    p.leafCount += n;
    pintarRail();
    const t = state.byKey.get(lista[0]);
    toast(n === 1
      ? texto('app.pistaAnadidaAPlaylist', { titulo: (t && t.t) || texto('app.pistaGenerica'), playlist: p.title })
      : texto('app.pistasAnadidasAPlaylist', { n, playlist: p.title }));
  } catch (err) { toast(texto('app.errorAnadir', { error: err.message }), { error: true }); }
}

/* Hermana de `añadirArrastrando`: sacar la tarjeta de un álbum y soltarla en
 * una colección de la barra (`arrastre.js`, `alSoltarFuera`). Mismo camino que
 * «Añadir a colección» del menú de la ficha de un álbum (`menuColecciones`,
 * más abajo) —`api.addAlbums`, se invalida la caché de la colección, sube su
 * contador, se repinta la barra y se avisa con la misma tostada—, y el mismo
 * criterio que `añadirArrastrando` para el duplicado: si ya se sabe que el
 * álbum está dentro, ni se llama a la API. */
function añadirAlbumArrastrando(filaAlbum, filaDestino) {
  const bk = +filaAlbum.dataset.album;
  const key = +filaDestino.dataset.listaKey;
  const c = state.collections.find(x => x.key === key);
  if (!c) return;

  if (yaEstaEnColeccion(key, bk) === true) {
    toast(texto('app.albumYaEstabaEnColeccion', { coleccion: c.title }));
    return;
  }

  const al = state.albumByKey.get(bk);
  api.addAlbums(c.key, [bk]).then(() => {
    olvidarColeccion(c.key);
    c.leafCount += 1;
    pintarRail();
    toast(texto('app.albumEnColeccion', { titulo: al ? al.t : texto('vista.album'), coleccion: c.title }));
  }).catch((err) => toast(texto('app.errorAnadir', { error: err.message }), { error: true }));
}

/* Tercera hermana: sacar la tarjeta de un álbum y soltarla en una playlist de
 * la barra. Se lleva sus canciones al final, en el orden del disco (el que da
 * `tracksOf(bk)`), pero SOLO LAS QUE FALTEN: si la playlist ya trae siete de
 * las doce, entran cinco y no doce. Es lo contrario que hace el desplegable
 * «Añadir a playlist», que manda el lote entero, y es a propósito: aquí no hay
 * una lista de opciones donde ver de antemano lo que va a pasar, solo una fila
 * de la barra bajo el puntero.
 *
 * Por eso esto SÍ espera a saber qué hay dentro, al revés que sus dos hermanas
 * -que no pueden permitírselo porque deciden mientras el puntero se mueve-. La
 * espera casi nunca cuesta una petición: al armar el gesto,
 * `marcarDestinosYaEstan` ya pidió las listas que faltaban por cachear, y
 * `clavesDePlaylist` devuelve lo memorizado. Y si esa consulta falla, se manda
 * el disco entero y la tostada lo dice: quedarse sin añadir nada por un fallo
 * de red es peor que colar un duplicado, que es el mismo criterio que sigue
 * `menuPlaylists`. */
async function añadirAlbumAPlaylistArrastrando(filaAlbum, filaDestino) {
  const bk = +filaAlbum.dataset.album;
  const key = +filaDestino.dataset.listaKey;
  const p = state.playlists.find(x => x.key === key);
  if (!p) return;

  const al = state.albumByKey.get(bk);
  const titulo = al ? al.t : texto('vista.album');
  const todas = tracksOf(bk).map(t => t.k);
  if (!todas.length) {
    toast(texto('app.albumSinCancionesIndice', { titulo }), { error: true });
    return;
  }

  let faltan = todas;
  let comprobado = true;
  try {
    const dentro = await clavesDePlaylist(key);
    faltan = todas.filter(k => !dentro.has(k));
  } catch {
    comprobado = false;   // sin saber qué hay dentro, va el disco entero y se dice
  }

  if (comprobado && !faltan.length) {
    toast(texto('app.albumYaEnteroEnPlaylist', { titulo, playlist: p.title }));
    return;
  }

  const n = faltan.length;
  const yaEstaban = todas.length - n;
  const aviso = !comprobado
    ? texto('app.cancionesAnadidasSinComprobar', { n, canciones: plural('favoritos.canciones', n), titulo, playlist: p.title })
    : yaEstaban
      ? texto('app.cancionesAnadidasConRepetidas', {
        n, canciones: plural('favoritos.canciones', n), titulo, playlist: p.title,
        yaEstaban, estabaEstaban: plural('app.estabaEstaban', yaEstaban),
      })
      : texto('app.cancionesDeAlbumEnPlaylist', { n, canciones: plural('favoritos.canciones', n), titulo, playlist: p.title });

  api.addItems(p.key, faltan).then(() => {
    olvidarPlaylist(p.key);
    p.leafCount += n;
    pintarRail();
    toast(aviso);
  }).catch((err) => toast(texto('app.errorAnadir', { error: err.message }), { error: true }));
}

/* Plex admite duplicados: sin esto se podía meter dos veces la misma canción en
 * una playlist sin que nadie avisara. El menú no puede esperar a la red para
 * salir bajo el puntero -eso sí que se notaría-, así que sale con todo activo y
 * lo que tarda en saberse llega después: por cada playlist se apaga su opción
 * en cuanto se sabe que ya trae dentro lo que se le quiere meter, y el número
 * de la derecha pasa a decir «ya está» en vez del recuento. Lo que ya se sabe
 * -una ficha abierta antes en esta sesión, o el memo de `clavesDePlaylist`- no
 * cuesta ninguna petición; lo demás se pide en paralelo, una por playlist, y
 * cada una apaga la suya cuando contesta. Si una falla, esa opción se queda
 * como estaba: mejor un duplicado que no poder añadir nada por un fallo de red.
 *
 * `keys` es un array -hoy siempre de una sola clave, la fila desde la que se
 * abre el menú- y con varias se decide así: hace falta que TODAS estén ya
 * dentro para apagar la opción, porque si falta alguna, pulsarla seguiría
 * añadiendo lo que falta y no sería solo un duplicado. */
function menuPlaylists(keys, x, y) {
  const pls = state.playlists.filter(p => !p.smart);
  const conApuntes = apuntesActivo();
  const { normales, apuntes } = conApuntes
    ? P.partirPlaylists(pls, clavesApuntes())
    : { normales: pls, apuntes: [] };
  const token = ++tokenMenuAñadir;
  const opcion = (p, clase) => ({
    id: `mp${token}:${p.key}`, label: p.title, icon: clase ? 'cuaderno' : 'lista', sub: String(p.leafCount), clase,
    action: async () => {
      try { await api.addItems(p.key, keys); olvidarPlaylist(p.key); p.leafCount += keys.length; pintarRail(); toast(texto('app.anadidaAPlaylist', { playlist: p.title })); }
      catch (err) { toast(texto('app.errorAnadir', { error: err.message }), { error: true }); }
    },
  });
  openMenu([
    { label: texto('shell.playlists'), header: true },
    ...normales.map(p => opcion(p)),
    ...(apuntes.length
      ? [{ sep: true }, { label: texto('apuntesPl.nombre'), header: true }, ...apuntes.map(p => opcion(p, 'apunte'))]
      : []),
    ...(pls.length ? [{ sep: true }] : []),
    { label: texto('app.nuevaPlaylistMenu'), icon: 'mas', action: () => nuevaPlaylist(keys) },
  ], x, y, { minWidth: 230 });

  for (const p of pls) {
    clavesDePlaylist(p.key).then((claves) => {
      if (keys.every(k => claves.has(k))) apagarItemMenu(`mp${token}:${p.key}`, texto('app.yaEstaCorto'));
    }).catch(() => { });
  }
}

/* Hermano de `menuPlaylists`, pero para álbumes, y con la misma forma a
 * propósito: la lista, un separador y el «Nueva…» al final. Una diferencia que
 * viene de Plex y no de aquí: una colección de discos guarda ÁLBUMES, no
 * pistas, así que lo que se manda es la clave del álbum. Las inteligentes se
 * quedan fuera: su contenido lo decide una consulta, y meterle algo a mano no
 * serviría de nada.
 *
 * Sin ninguna colección el menú se abre igual, con el «Nueva…» solo: decirle a
 * alguien «no hay» y cerrarle la puerta es dejarlo donde estaba.
 *
 * Lo de apagar la opción cuando el álbum ya está dentro es igual que en
 * `menuPlaylists`: sale con todo activo, se piden en paralelo las colecciones
 * que no estén en `cacheCol`, y según van contestando se apaga la que
 * corresponda; una que falla se deja como estaba. Aquí no hace falta decidir
 * qué significa «ya está» con varias claves porque una colección se ofrece
 * siempre para UN álbum. */
function menuColecciones(bk, x, y) {
  const al = state.albumByKey.get(bk);
  if (!al) return;
  const cols = state.collections.filter(c => !c.smart);
  const token = ++tokenMenuAñadir;
  openMenu([
    { label: texto('vista.anadirColeccion'), header: true },
    ...cols.map(c => ({
      id: `mc${token}:${c.key}`, label: c.title, icon: 'disco', sub: String(c.leafCount),
      action: async () => {
        try {
          await api.addAlbums(c.key, [bk]);
          olvidarColeccion(c.key);
          c.leafCount += 1;
          pintarRail();
          toast(texto('app.albumEnColeccion', { titulo: al.t, coleccion: c.title }));
        } catch (err) { toast(texto('app.errorAnadir', { error: err.message }), { error: true }); }
      },
    })),
    ...(cols.length ? [{ sep: true }] : []),
    { label: texto('app.nuevaColeccionMenu'), icon: 'mas', action: () => nuevaColeccion(bk) },
  ], x, y, { minWidth: 230 });

  for (const c of cols) {
    clavesDeColeccion(c.key).then((claves) => {
      if (claves.has(bk)) apagarItemMenu(`mc${token}:${c.key}`, texto('app.yaEstaCorto'));
    }).catch(() => { });
  }
}

/* Igual que `nuevaPlaylist`, con una salvedad que impone Plex: una colección no
 * puede nacer vacía —el servidor la rechaza sin al menos un álbum—, y por eso
 * esto solo se ofrece desde la ficha de un disco, que es la que lo trae puesto.
 * Es también el motivo de que el «+» de la barra lateral no las cree. */
async function nuevaColeccion(bk) {
  const nombre = await promptModal({
    title: texto('app.nuevaColeccionTitulo'), label: texto('editor.nombre'), placeholder: texto('app.miColeccion'),
  });
  if (!nombre) return;
  try {
    const d = await api.createCollection(nombre, state.sectionId, [bk]);
    await refrescarListas();
    if (d.collection) location.hash = `#/coleccion/${d.collection.key}`;
    toast(texto('app.coleccionCreada', { nombre }));
  } catch (err) { toast(texto('app.errorCrear', { error: err.message }), { error: true }); }
}

async function nuevaPlaylist(keys) {
  if (listaRail === 'colecciones' && !Array.isArray(keys)) {
    toast(texto('app.avisoColeccionVacia'));
    return;
  }
  const nombre = await promptModal({
    title: texto('shell.nuevaPlaylist'), label: texto('editor.nombre'), placeholder: texto('app.miPlaylist'),
  });
  if (!nombre) return;
  try {
    const d = await api.createPlaylist(nombre, Array.isArray(keys) ? keys : []);
    await refrescarListas();
    if (d.playlist) location.hash = `#/playlist/${d.playlist.key}`;
    toast(texto('app.playlistCreada', { nombre }));
  } catch (err) { toast(texto('app.errorCrear', { error: err.message }), { error: true }); }
}

async function copiar(txt, aviso = texto('app.rutaCopiada')) {
  try { await navigator.clipboard.writeText(txt || ''); toast(aviso); }
  catch { toast(texto('app.errorCopiar'), { error: true }); }
}

// ----------------------------------------------------------- carga por tandas

/* Las retículas grandes se pintan de 60 en 60 según se baja. Meter 2.500
 * tarjetas de golpe cuesta medio segundo de montaje y otro tanto de memoria;
 * así el primer pintado es instantáneo y el resto llega sin que se note. */

/* ---------------------------------------------------- densidad de la retícula
 *
 * El tamaño de las tarjetas es una variable de `:root` que mueve el control de
 * la barra de orden. Se escribe en el documento, igual que `pintarAmbiente`
 * escribe los colores de la obra, y no repintando la retícula: cambiar la
 * variable basta para que el `grid` recoloque lo que ya está puesto. */

const TAM_TARJETA_DEF = 158;

function tamGuardado() {
  try {
    const px = parseInt(localStorage.getItem('gb-tam-tarjeta'), 10);
    // Un valor de fuera de la horquilla del control no se respeta: puede venir
    // de una versión anterior, o de alguien que lo ha escrito a mano.
    return px >= 112 && px <= 240 ? px : TAM_TARJETA_DEF;
  } catch { return TAM_TARJETA_DEF; }
}

function ponerTamTarjeta(px) {
  document.documentElement.style.setProperty('--tam-tarjeta', px + 'px');
  // El control marca lo que de verdad mide la retícula. Importa al arrancar,
  // cuando el valor viene de `localStorage` y no de haber movido el tirador.
  const $tam = document.getElementById('tam-tarjeta');
  if ($tam && +$tam.value !== px) $tam.value = String(px);
  document.documentElement.classList.toggle('tarjetas-compactas', px < 124);
  // En navegación privada `localStorage` lanza, y esto no vale un cuelgue.
  try { localStorage.setItem('gb-tam-tarjeta', String(px)); } catch { }
  // Con las tarjetas más pequeñas caben más, y puede que ya no quede nada
  // debajo que dispare el scroll: hay que pedir la tanda siguiente a mano.
  cargarMasSiHaceFalta();
  // Y cambian las columnas que caben, o sea cuántos discos son una fila entera.
  ajustarEstanterias();
}

/* -------------------------------------------------- estanterías del Inicio
 *
 * Las dos retículas del Inicio pintaban doce discos fijos, y doce solo cuadra
 * si el número de columnas que caben divide a doce: con las tarjetas al mínimo
 * y una vista de unos 1.020 px caben ocho por fila, o sea ocho arriba y cuatro
 * abajo con cuatro huecos. NO lo trajo el control de tamaño —con los 158 px de
 * siempre y una vista de 1.400 px ya salían cuatro huecos—, solo lo hizo fácil
 * de ver.
 *
 * Aquí se MIDEN las columnas que `auto-fill` ha creado de verdad; la cuenta de
 * cuántos discos son filas completas la hace `discosPorEstante` en views.js,
 * que es lógica pura y se puede probar sin navegador.
 *
 * Se repinta EN EL SITIO, sin volver a enrutar (sección 7 de la bitácora). El
 * coste lo mandan las columnas: en ultrapanorámica con las tarjetas al mínimo
 * son unas 34 por fila × 2 filas × 2 estanterías, más de 130 tarjetas por
 * repintado, y lo sostiene el `loading="lazy"` de las carátulas. */

/* Frames de reintento mientras la rejilla no está: `pintar()` la escribe dentro
 * de `startViewTransition`, que tarda varios fotogramas. */
const REINTENTOS_ESTANTE = 60;

/* El `gridTemplateColumns` ya resuelto trae una medida por columna creada, así
 * que contarlas es contar las que caben de verdad. La cuenta —y el 0 de
 * «todavía no se sabe», que hace reintentar a quien llama— es de
 * maquetacion.js, que se prueba sin navegador. */
function columnasDe(rej) {
  return Maq.contarColumnas(getComputedStyle(rej).gridTemplateColumns);
}

function ajustarEstanterias() {
  const rec = document.getElementById('recientes');
  const arm = document.getElementById('armario');
  if (!rec || !arm) return false;             // todavía no hay rejilla que medir
  const columnas = columnasDe(rec);
  if (!columnas) return false;
  const n = V.discosPorEstante(columnas);
  if (+rec.dataset.n === n && +arm.dataset.n === n) return true;
  rec.dataset.n = n;
  arm.dataset.n = n;
  rec.innerHTML = V.rejillaDeRecientes(n);
  arm.innerHTML = V.rejillaDelArmario(n);
  trasPintar();
  /* La estantería «Tus radios» se rehace con las columnas nuevas, como las
   * demás (data-n); fuera del Inicio no encuentra el anclaje y no hace nada. */
  RV.montarEstanteriaRadio();
  return true;
}

/* Igual que el mapa: la vista se escribe DENTRO de `startViewTransition`, que
 * es asíncrono, así que «justo después de pintar» todavía no hay rejilla que
 * medir. Se pide por frames y se reintenta mientras no la haya —`#recientes` y
 * `#armario` ausentes cuentan como «aún no», no como «no estamos en el Inicio»—,
 * con `REINTENTOS_ESTANTE` frames de reintento para no quedarse dando vueltas
 * si la vista ha cambiado entretanto. */
function pedirEstanterias(intentos = REINTENTOS_ESTANTE) {
  requestAnimationFrame(() => {
    if (!ajustarEstanterias() && intentos > 0) pedirEstanterias(intentos - 1);
  });
}

/* Y al cambiar de tamaño la ventana —a mano, al maximizar o con F11— cambian
 * las columnas que caben: las estanterías del Inicio se rehacen con las filas
 * completas, y una retícula grande que con más columnas ya no llena la ventana
 * pide más tandas.
 *
 * Las estanterías siguen esperando 150 ms a que pare el arrastre: rehacerlas en
 * cada píxel del borde no lo aguanta nadie. El relleno de tandas NO puede
 * esperar: ensanchar deja filas a medio llenar y el hueco se ve. Por eso va en
 * su propio `requestAnimationFrame`, coalescido —se cancela el apuntado
 * pendiente antes de pedir otro, así decenas de eventos seguidos dejan UNA
 * pasada—, y el hueco se rellena en el mismo fotograma. */
let temporizadorMaqueta = 0;
let rafMaqueta = 0;
window.addEventListener('resize', () => {
  cancelAnimationFrame(rafMaqueta);
  rafMaqueta = requestAnimationFrame(cargarMasSiHaceFalta);
  clearTimeout(temporizadorMaqueta);
  temporizadorMaqueta = setTimeout(ajustarEstanterias, 150);
});

/* Pinta tandas hasta que quede una pantalla de reserva por debajo de lo
 * visible, o hasta que no haya más. Es un bucle y no una tanda suelta por las
 * pantallas anchas: con dieciocho columnas, sesenta discos son tres filas, no
 * llenan ni la ventana, y sin barra de scroll no habría con qué pedir los
 * siguientes. Cada vuelta vuelve a medir con la tanda anterior ya puesta; el
 * margen es una pantalla entera —`margenDeReserva`— y la regla es
 * `faltaPorLlenar`, en maquetacion.js. */
function cargarMasSiHaceFalta() {
  const margen = Maq.margenDeReserva($vista.clientHeight);
  while (Maq.faltaPorLlenar({ scrollTop: $vista.scrollTop, alto: $vista.clientHeight, altoTotal: $vista.scrollHeight }, margen)) {
    if (!pintarTanda()) return;
  }
}

/* Pintar UNA tanda más, sin preguntarse por qué. Lo comparten los dos que lo
 * piden: `cargarMasSiHaceFalta`, porque falta por llenar la ventana, y
 * `asegurarPintadas`, porque ha pulsado en el mapa y quiere ir a un disco que
 * todavía no está puesto. Devuelve si ha pintado algo, que es lo que deja al
 * segundo saber cuándo parar. */
function pintarTanda() {
  const rej = document.getElementById('rejilla-inf');
  if (!rej) return false;
  const total = +rej.dataset.total || 0;
  const puestas = rej.children.length;
  if (puestas >= total) return false;

  const [base, arg] = location.hash.slice(2).split('/');
  if (base === 'explorador') {
    // Un solo mapa de álbumes para toda la tanda: `tarjetaCarpeta` lo
    // recorrería una vez POR TARJETA si se dejara a su valor por defecto.
    const albumes = Ex.albumesPorCarpeta();
    const trozo = Ex.subcarpetasCodificadas(arg).slice(puestas, puestas + 60);
    rej.insertAdjacentHTML('beforeend', trozo.map((n) => Ex.tarjetaCarpeta(n, albumes)).join(''));
    marcarTarjetas();
    return trozo.length > 0;
  }
  const lista = base === 'artistas' ? V.ordenarArtistas(ordenArtistas) : V.ordenarAlbumes(ordenAlbumes);
  const trozo = lista.slice(puestas, puestas + 60);
  rej.insertAdjacentHTML('beforeend',
    trozo.map(base === 'artistas' ? V.tarjetaArtista : V.tarjetaAlbum).join(''));
  // Las tarjetas de una tanda nueva nacen sin la marca del disco que suena.
  marcarTarjetas();
  return trozo.length > 0;
}

/* Volver al Explorador por el menú deja la vista donde se estaba mirando. Si
 * la carpeta pinta por tandas, lo pintado puede no llegar todavía a esa altura:
 * se piden tandas —`pintarTanda`, la misma pieza de `cargarMasSiHaceFalta`—
 * hasta cubrir el scroll recordado o hasta agotarlas; si no cabe limpio, se
 * para en lo último pintado. */
function restaurarScrollExplorador(destino) {
  if (destino <= 0) return;
  let alto = $vista.scrollHeight - $vista.clientHeight;
  while (alto < destino && pintarTanda()) {
    alto = $vista.scrollHeight - $vista.clientHeight;
  }
  $vista.scrollTop = Math.max(0, Math.min(destino, alto));
}

/* ------------------------------------------------------------------- el mapa
 *
 * La franja de columnas que va bajo la barra de orden de Álbumes: una por
 * disco. Lo hace todo `mapa-vista.js`; aquí solo está el puente con la
 * retícula. `listar` va como función y no como lista para no ordenar 2.468
 * discos en cada pintado de las demás vistas: `montarMapa` solo la llama si
 * encuentra el mapa. */
function montarMapaAlbumes() {
  MapaVista.montarMapa({ listar: () => V.ordenarAlbumes(ordenAlbumes), orden: ordenAlbumes, scroller: $vista, asegurarPintadas });
}

/* Pulsar en el mapa lleva a un disco, pero la retícula pinta de 60 en 60: la
 * tarjeta 1.800 todavía no existe y hay que pintar tandas hasta que exista. */
function asegurarPintadas(i) {
  const rej = document.getElementById('rejilla-inf');
  if (!rej) return;
  while (rej.children.length <= i && pintarTanda()) { /* hasta que exista */ }
}


/* El cajón de la barra lateral en el móvil. Se cierra al elegir cualquier cosa
 * —si no, tapa justo lo que acabas de abrir— y también con el velo o con Esc. */
function montarCajon() {
  const $rail = document.getElementById('rail');
  const $velo = document.getElementById('velo');
  const abrir = () => { $rail.classList.add('abierto'); $velo.classList.add('on'); };
  cerrarCajon = () => { $rail.classList.remove('abierto'); $velo.classList.remove('on'); };
  document.getElementById('menu-movil').addEventListener('click', () => {
    $rail.classList.contains('abierto') ? cerrarCajon() : abrir();
  });
  $velo.addEventListener('click', cerrarCajon);
  $rail.addEventListener('click', (e) => { if (e.target.closest('a')) cerrarCajon(); });
}
let cerrarCajon = () => { };

// -------------------------------------------------------------------- buscar

/* Pinta la lista con las entradas guardadas que casan con lo escrito: cada
 * una con su reloj, su texto (con `textContent`, que es lo que tecleó quien
 * busca) y su cruz. Los dos SVG son los de icons.js, no copias. El valor viaja
 * en `dataset.valor` para que el clic no dependa de una posición que el filtro
 * cambia. */
function pintarRecientes() {
  if (!$recientesLista) return;
  const $q = document.getElementById('q');
  recientesVisibles = Busq.filtrar(busquedasRecientes, $q ? $q.value : '');
  $recientesLista.replaceChildren();
  recientesVisibles.forEach((valor, i) => {
    const li = document.createElement('li');
    li.className = 'reciente';
    li.id = `q-reciente-${i}`;
    li.dataset.valor = valor;
    li.setAttribute('role', 'option');
    li.setAttribute('aria-selected', 'false');
    li.innerHTML = `${I.reloj}<span class="reciente-t"></span><button class="reciente-x" type="button" tabindex="-1" aria-label="${esc(texto('shell.buscar.quitarReciente'))}">${I.x}</button>`;
    li.querySelector('.reciente-t').textContent = valor;
    $recientesLista.appendChild(li);
  });
  if (marcadaReciente >= recientesVisibles.length) marcadaReciente = -1;
  marcarReciente();
}

// Deja `aria-selected` solo en la marcada —el CSS pinta la marca por ahí— y
// apunta a ella en `#q`.
function marcarReciente() {
  if (!$recientesLista) return;
  const $q = document.getElementById('q');
  [...$recientesLista.children].forEach((li, i) => {
    li.setAttribute('aria-selected', i === marcadaReciente ? 'true' : 'false');
  });
  const activa = marcadaReciente >= 0 ? $recientesLista.children[marcadaReciente] : null;
  if (activa) {
    $q.setAttribute('aria-activedescendant', activa.id);
    activa.scrollIntoView({ block: 'nearest' });
  } else {
    $q.removeAttribute('aria-activedescendant');
  }
}

function listaRecientesAbierta() {
  return !!$recientes && !$recientes.hidden && !$recientes.classList.contains('fuera');
}

function abrirRecientes() {
  if (!$recientes) return;
  const $q = document.getElementById('q');
  if (!Busq.filtrar(busquedasRecientes, $q ? $q.value : '').length) {
    cerrarRecientes();
    return;
  }
  marcadaReciente = -1;
  $recientes.classList.remove('fuera');
  $recientes.hidden = false;
  if ($q) $q.setAttribute('aria-expanded', 'true');
  pintarRecientes();
}

/* Cierra con la clase `.fuera`; quien esconde de verdad el contenedor es
 * `animationend`, porque `[hidden]` lleva `display: none !important` y no se
 * puede animar. Si se reabre antes de que acabe, `abrirRecientes` quita la
 * clase y el `animationend` ya no lo esconde. */
function cerrarRecientes() {
  if (!listaRecientesAbierta()) return;
  marcadaReciente = -1;
  // Se limpia la marca antes del fundido: `aria-activedescendant` fuera y
  // ninguna opción con `aria-selected`, que es lo que pinta el CSS.
  marcarReciente();
  recientesVisibles = [];
  $recientes.classList.add('fuera');
  document.getElementById('q').setAttribute('aria-expanded', 'false');
}

// ↓/↑ mueven la marca con vuelta; desde ninguna, ↓ va a la primera y ↑ a la
// última.
function moverReciente(paso) {
  if (!recientesVisibles.length) return;
  if (marcadaReciente < 0) marcadaReciente = paso > 0 ? 0 : recientesVisibles.length - 1;
  else marcadaReciente = (marcadaReciente + paso + recientesVisibles.length) % recientesVisibles.length;
  marcarReciente();
}

/* Anota una búsqueda dada por hecha: sube arriba, se guarda y, si la lista está
 * abierta (elegir una entrada), se repinta. La llaman el buscador y `enrutar`
 * al salir de `#/buscar` hacia un resultado. */
function anotarBusqueda(valor) {
  busquedasRecientes = Busq.anotar(busquedasRecientes, valor);
  if (almacenRecientes) Busq.guardar(almacenRecientes, busquedasRecientes);
  if (listaRecientesAbierta()) abrirRecientes();
}

// Quita una entrada; si era la última —o ninguna casa ya con lo escrito—, la
// lista se cierra.
function quitarReciente(valor) {
  busquedasRecientes = Busq.quitar(busquedasRecientes, valor);
  if (almacenRecientes) Busq.guardar(almacenRecientes, busquedasRecientes);
  if (!busquedasRecientes.length) { cerrarRecientes(); return; }
  if (!listaRecientesAbierta()) return;
  const $q = document.getElementById('q');
  if (!Busq.filtrar(busquedasRecientes, $q ? $q.value : '').length) { cerrarRecientes(); return; }
  // Se repinta sin reiniciar la marca: si la entrada borrada estaba marcada,
  // la marca pasa a la siguiente, como antes.
  pintarRecientes();
}

function montarBuscador() {
  const $q = document.getElementById('q');
  const $esc = document.getElementById('q-esc');
  $recientes = document.getElementById('q-recientes');
  $recientesLista = document.getElementById('q-recientes-lista');
  let raf = 0;

  $q.setAttribute('role', 'combobox');
  $q.setAttribute('aria-expanded', 'false');
  $q.setAttribute('aria-controls', 'q-recientes-lista');

  // Pone el texto, lanza la búsqueda por el mismo camino que teclear y anota.
  const elegir = (valor) => {
    if (!valor) return;
    anotarBusqueda(valor);
    $q.value = valor;
    $q.dispatchEvent(new Event('input'));
    // Elegir una entrada da la búsqueda por hecha: la lista se aparta, como
    // antes, aunque el `input` la haya vuelto a abrir para filtrarse.
    cerrarRecientes();
    $q.focus();
  };

  $q.addEventListener('input', () => {
    $esc.hidden = !$q.value;
    /* La lista sigue desplegada mientras se teclea y se filtra por lo escrito;
     * si ninguna entrada casa, se cierra. Los resultados en vivo siguen debajo
     * y el teclado de la lista —flechas, Intro con marca, Supr— no cambia. */
    if (busquedasRecientes.length) abrirRecientes();
    else cerrarRecientes();
    cancelAnimationFrame(raf);
    raf = requestAnimationFrame(() => {
      const v = $q.value.trim();
      if (!v) { if (location.hash.startsWith('#/buscar')) { abandonarBusqueda = true; history.back(); } return; }
      const nueva = `#/buscar/${encodeURIComponent(v)}`;
      // replace mientras se teclea: no se llena el historial de letras sueltas
      if (location.hash.startsWith('#/buscar')) history.replaceState(null, '', nueva);
      else location.hash = nueva;
      enrutar(true);
    });
  });

  $q.addEventListener('keydown', (e) => {
    if (listaRecientesAbierta()) {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); cerrarRecientes(); return; }
      if (e.key === 'ArrowDown') { e.preventDefault(); moverReciente(1); return; }
      if (e.key === 'ArrowUp') { e.preventDefault(); moverReciente(-1); return; }
      if (e.key === 'Enter' && marcadaReciente >= 0) {
        e.preventDefault(); elegir(recientesVisibles[marcadaReciente]); return;
      }
      if (e.key === 'Delete' && marcadaReciente >= 0) {
        e.preventDefault(); quitarReciente(recientesVisibles[marcadaReciente]); return;
      }
    }
    // Intro en la caja con texto: la búsqueda se da por hecha y se anota.
    // La lista se aparta, como cuando se tecleaba con ella cerrada.
    if (e.key === 'Enter') {
      const v = $q.value.trim();
      if (v) anotarBusqueda(v);
      cerrarRecientes();
      return;
    }
    if (e.key === 'Escape') {
      $q.value = ''; $esc.hidden = true; $q.blur();
      if (location.hash.startsWith('#/buscar')) { abandonarBusqueda = true; history.back(); }
    }
  });

  $q.addEventListener('focus', () => abrirRecientes());
  $q.addEventListener('click', () => { if (!listaRecientesAbierta()) abrirRecientes(); });
  $q.addEventListener('blur', () => cerrarRecientes());
  document.addEventListener('pointerdown', (e) => {
    if (listaRecientesAbierta() && !(e.target.closest && e.target.closest('.buscador'))) cerrarRecientes();
  });

  // El `mousedown` no roba el foco a la caja: la cruz se pulsa sin perderlo.
  $recientes.addEventListener('mousedown', (e) => e.preventDefault());
  $recientes.addEventListener('click', (e) => {
    const li = e.target.closest('.reciente');
    if (!li) return;
    const valor = li.dataset.valor;
    if (e.target.closest('.reciente-x')) quitarReciente(valor);
    else elegir(valor);
  });
  $recientes.addEventListener('animationend', (e) => {
    if (e.target !== $recientes) return;
    if ($recientes.classList.contains('fuera')) {
      $recientes.hidden = true;
      $recientes.classList.remove('fuera');
    }
  });

  $esc.addEventListener('click', () => {
    $q.value = ''; $esc.hidden = true;
    if (location.hash.startsWith('#/buscar')) { abandonarBusqueda = true; history.back(); }
  });
}

// ------------------------------------------------------------------- teclado

/* Cada keydown pasa por `resolver` (atajos.js), que dice qué entrada de la
 * tabla toca; aquí solo está lo que cada acción hace. Ninguna tecla se
 * compara en este fichero: si un atajo no está en la tabla, no existe. */
function montarTeclado() {
  /* En radio el volumen que se sube o baja es el de la emisora, no el global. */
  const volumenBase = () => (engine.radio.activa && engine.radio.emisora
    ? engine.radio.emisora.volumen
    : engine.player.volumen);
  const acciones = {
    /* De fuera hacia dentro: primero lo que tapa la pantalla y luego la
     * marca de una fila, que es lo más pequeño que hay abierto. */
    cerrar: () => {
      if (bar.escenarioEstaAbierto()) { bar.cerrarEscenario(); return; }
      if (document.getElementById('rail').classList.contains('abierto')) { cerrarCajon(); return; }
      if (seleccionadas.length) seleccionar(null);
    },
    alternar: () => engine.alternar(),
    buscar: () => document.getElementById('q').focus(),
    siguiente: () => engine.siguiente(),
    anterior: () => engine.anterior(),
    /* En modo radio las flechas mueven el retraso, no el segundo de la pista:
     * ← atrás en el tiempo (+retraso) y → hacia el directo (−retraso). Se parte
     * del retraso efectivo, que en pausa crece con el reloj. */
    avanzar: () => (engine.radio.activa
      ? engine.moverRetraso(engine.retrasoEfectivo() - Atajos.PASO_RETRASO)
      : engine.buscar(engine.player.t + Atajos.SALTO_SEGUNDOS)),
    retroceder: () => (engine.radio.activa
      ? engine.moverRetraso(engine.retrasoEfectivo() + Atajos.PASO_RETRASO)
      : engine.buscar(engine.player.t - Atajos.SALTO_SEGUNDOS)),
    subirVolumen: () => engine.ponerVolumen(volumenBase() + Atajos.PASO_VOLUMEN),
    bajarVolumen: () => engine.ponerVolumen(volumenBase() - Atajos.PASO_VOLUMEN),
    silencio: () => engine.alternarSilencio(),
    aleatorio: () => engine.alternarAleatorio(),
    repetir: () => engine.ciclarRepetir(),
    /* La cola y la letra son de la música: en radio no hacen nada. */
    cola: () => { if (!engine.radio.activa && !engine.podcast.activa) bar.alternarCola(); },
    letra: () => { if (!engine.radio.activa) bar.alternarLetra(); },
    /* Podcasts (grupo Podcasts): −15 s, +30 s y velocidad, solo en modo podcast. */
    saltarAtras: () => engine.saltar(-SALTO_ATRAS),
    saltarAdelante: () => engine.saltar(SALTO_ADELANTE),
    velocidadBaja: () => engine.ponerVelocidad(velocidadPasoPodcast(-1)),
    velocidadSube: () => engine.ponerVelocidad(velocidadPasoPodcast(1)),
    /* Las dos del grupo Ventana, que solo existen dentro del .exe. */
    refrescar: () => refrescarSinCortar(),
    siempreEncima: () => Cfg.alternarSiempreEncima(),
    /* SUPR y Retroceso quitan la pista marcada, pero Retroceso es además el
     * «atrás» del navegador: la tabla solo lo deja pasar dentro de una
     * playlist, donde hay algo que quitar, y fuera sigue con su otro oficio. */
    quitar: () => quitarSeleccionada(),
    deshacer: () => deshacerUno(),
    /* Las teclas 1–9 (una emisora de la lista global). La entrada de la tabla
     * solo describe el atajo para la Ayuda; los dígitos se atienden aparte,
     * abajo, porque `resolver` no casa rangos. */
    escucharNumero: (n) => RV.tocarTecla(n),
  };
  for (const atajo of Atajos.ATAJOS) {
    if (typeof acciones[atajo.accion] !== 'function') {
      throw new Error(`El atajo «${Atajos.claveDe(atajo)}» declara la acción «${atajo.accion}», que no está en montarTeclado(): añádela a \`acciones\` o corrige atajos.js`);
    }
  }
  document.addEventListener('keydown', (e) => {
    const tag = document.activeElement && document.activeElement.tagName;
    const sel = podarSeleccion();
    const modal = document.getElementById('modal-root');
    const hayModal = !!(modal && modal.childElementCount);
    const atajo = Atajos.resolver(e, {
      hayDialogo: hayModal,
      escribiendo: tag === 'INPUT' || tag === 'TEXTAREA',
      filaMarcada: sel.length > 0,
      enPlaylist: sel.length > 0 && (sel[0].dataset.ctx || '').startsWith('playlist:'),
      carcasa: window.laudsCarcasa === true,
      podcast: engine.podcast.activa,
    });
    if (!atajo) {
      /* Las teclas 1–9 no son una entrada de ATAJOS (el rango no cabe):
       * `emisoraDe` dice qué número es, y solo con el módulo encendido, sin
       * el cursor en un campo y sin un diálogo abierto, se pone esa emisora. */
      const ajustes = Cfg.ajustesAhora();
      const n = Atajos.emisoraDe(e);
      const el = document.activeElement;
      const enCampo = !!el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA'
        || el.tagName === 'SELECT' || el.isContentEditable);
      /* Los atajos de podcast (J, L, [ y ]) viven en su propia tabla: solo
       * cuando suena un podcast y sin el cursor en un campo ni un diálogo. */
      if (engine.podcast.activa && !enCampo && !hayModal) {
        const p = Atajos.resolverPodcast(e);
        if (p) { e.preventDefault(); acciones[p.accion](); Ayuda.iluminar(p); return; }
      }
      if (ajustes && ajustes.radioActivo && n && !enCampo && !hayModal) {
        e.preventDefault();
        acciones.escucharNumero(n);
      }
      return;
    }
    e.preventDefault();
    acciones[atajo.accion]();
    Ayuda.iluminar(atajo);
  });
}

/* La velocidad vecina en el menú del podcast, para [ y ]; si la actual no está
 * en la lista se parte de 1×. */
function velocidadPasoPodcast(paso) {
  const actual = VELOCIDADES.indexOf(Number(engine.podcast.velocidad) || 1);
  const i = actual < 0 ? VELOCIDADES.indexOf(1) : actual;
  return VELOCIDADES[Math.max(0, Math.min(VELOCIDADES.length - 1, i + paso))];
}

/* El deshacer no avisa por su cuenta —ver el comentario de `deshacer.js`—, así
 * que traducir a palabras lo que ha pasado es cosa de aquí. */
async function deshacerUno() {
  const r = await deshacer.deshacer();
  if (r.vacia) toast(texto('app.nadaQueDeshacer'));
  else if (r.error) toast(texto('app.errorDeshacer', { error: r.error }), { error: true });
  else toast(texto('app.deshecho', { rotulo: r.rotulo }));
}

// La sesión dejó de valer: se vuelve al asistente en vez de dar errores sueltos.
let reautenticando = false;
window.addEventListener('gb-unauthorized', () => {
  if (reautenticando) return;
  reautenticando = true;
  toast(texto('app.sesionCaducada'), { error: true });
  setTimeout(() => location.reload(), 1600);
});

// Cuando cambia la pista, la fila y la tarjeta que suenan se marcan sin
// repintar la vista.
on('pl-pista', () => {
  marcarPistas();
  marcarTarjetas();
  marcarRail();
});
// Al entrar o salir de la radio la marca de la música se apaga o vuelve al
// momento, sin esperar a un cambio de pista.
let radioAntes = false;
on('pl-radio', () => {
  if (engine.radio.activa === radioAntes) return;
  radioAntes = engine.radio.activa;
  marcarPistas();
  marcarTarjetas();
});

/* Y cuando cambia una nota, se repintan sus estrellas allí donde salga: la
 * misma pista puede estar a la vez en la lista, en el panel de la cola y
 * sonando. Se toca solo la celda, no la vista entera: repintar la página
 * debajo del ratón haría saltar la fila justo cuando se está puntuando. */
on('nota', (t) => {
  if (!t) return;
  const n = Math.round((t.r || 0) / 2);
  for (const el of document.querySelectorAll(`.pista[data-pista="${t.k}"] .pista-nota`)) {
    el.style.setProperty('--n', n);            // la marca de reposo, siempre
    if (el.firstChild) el.innerHTML = starsHtml(t.r, { editable: true });  // y las de verdad, si están
  }
  seguirFavoritasDelArtista(t);
  seguirFavoritasDeCarpeta(t);
  seguirDiarioCompleto();
});

/* Cuando una pista cuenta como escuchada, su disco deja de estar entre los
 * olvidados al momento. Si el Inicio está en pantalla, se repinta solo su
 * retícula EN EL SITIO, sin enrutar (enrutar pasaría por la transición entre
 * vistas y mandaría el scroll arriba) y sin cambiar la tirada del día. En
 * cualquier otra vista no hay nada que hacer: el Inicio y Favoritos se calculan
 * desde `state` al pintarse. */
on('escucha', () => {
  const rej = document.getElementById('armario');
  if (!rej) return;
  rej.innerHTML = V.rejillaDelArmario(+rej.dataset.n || V.DISCOS_ESTANTE);
  trasPintar();
});
