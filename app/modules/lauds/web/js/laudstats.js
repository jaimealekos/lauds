/* laudstats — la pantalla de estadísticas de escucha, una vista más de lauds.
 *
 * Porta la SPA de starsmusic (`web/app.js` 1-880 y `web/index.html`) sin
 * iframe: aquí están el armazón de las nueve secciones —cadenas de HTML, como
 * views.js—, el estado de los filtros y los pintores, que piden a la API y
 * sueltan el marcado que fabrica laudstats-graficas.js. Lo que no se trae:
 * `/login`, `/logout`, `/setup`, el canvas de estrellas, los ajustes propios
 * (usuario, contraseña y puerto) y el enrutado por `#seccion`, que ahora es
 * `#/laudstats/<seccion>` y lo lleva main.js.
 *
 * Los eventos van por delegación sobre #vista, que no se repinta nunca (como
 * config.js): la vista entera se reescribe en cada navegación y un escuchador
 * colgado de un botón concreto se perdería en el primer repintado. Todos los
 * manejadores empiezan comprobando que el clic cae dentro de `.ls`, porque ese
 * mismo #vista lo comparten las demás pantallas.
 *
 * Nada de `Intl` ni de locales fijos —el `es-ES` clavado de la versión anterior
 * desaparece—: las fechas y los números salen de fmt.js, que escribe los
 * separadores del idioma en curso, y todo texto visible sale de `texto()` o
 * `plural()` con las claves `stats.` de textos.js.
 */

import { api } from './api.js';
import { esc, fmtDate, fmtNum, fmtDur, conDecimales } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { toast, openModal } from './ui.js';
import * as G from './laudstats-graficas.js';
import { ajustesAhora } from './config.js';
import { radioApi, urlLogo } from './radio-api.js';
import { monogramaHtml } from './radio-monograma.js';
import { agregar, formatoHoras, rangoPeriodo } from './radio-tiempo.js';
import { podcastApi, urlPortada } from './podcasts-api.js';
import { agregarPodcasts } from './podcasts-integracion.js';
import { href } from './direccion.js';

/** Las nueve secciones, en el orden de la barra lateral. */
export const SECCIONES = ['resumen', 'detalle', 'tops', 'ritmos', 'sesiones',
                          'hallazgos', 'biblioteca', 'inspiracion', 'anyo'];

/* La sección «Radio» va aparte de SECCIONES: solo entra en la barra lateral
 * con el ajuste `radioTiempoEnLaudstats` puesto (aunque el módulo esté
 * apagado, si hay datos). */
export const SECCION_RADIO = 'radio';

/* Y la de «Podcasts», con la misma regla y su ajuste propio. */
export const SECCION_PODCASTS = 'podcasts';

// El rótulo de cada sección en la barra lateral.
const CLAVE_SECCION = {
  resumen: 'stats.seccionResumen',
  detalle: 'stats.seccionDetalle',
  tops: 'stats.seccionTops',
  ritmos: 'stats.seccionRitmos',
  sesiones: 'stats.seccionSesiones',
  hallazgos: 'stats.seccionHallazgos',
  biblioteca: 'stats.seccionBiblioteca',
  inspiracion: 'stats.seccionInspiracion',
  anyo: 'stats.seccionAnyo',
  [SECCION_RADIO]: 'radio.statsSeccion',
  [SECCION_PODCASTS]: 'podcasts.titulo',
};

// Los seis periodos de la barra de filtros y los seis modos de «en detalle».
const PERIODOS = [
  ['7d', 'stats.periodo7d'], ['30d', 'stats.periodo30d'],
  ['90d', 'stats.periodo90d'], ['365d', 'stats.periodo365d'],
  ['all', 'stats.periodoAll'],
];
const MODOS = [
  ['semana_curso', 'stats.semanaCurso'], ['semana_natural', 'stats.semanaNatural'],
  ['mes_curso', 'stats.mesCurso'], ['mes_natural', 'stats.mesNatural'],
  ['anyo_curso', 'stats.anyoCurso'], ['anyo_natural', 'stats.anyoNatural'],
];
const DIMS = [
  ['artistas', 'stats.dimArtistas'], ['albumes', 'stats.dimAlbumes'],
  ['temas', 'stats.dimTemas'], ['generos', 'stats.dimGeneros'],
  ['estilos', 'stats.dimEstilos'], ['moods', 'stats.dimMoods'],
  ['sellos', 'stats.dimSellos'], ['paises', 'stats.dimPaises'],
  ['decadas', 'stats.dimDecadas'],
];

// «tu año» llega hasta 2023, que es donde empieza el histórico de Plex.
const ANYO_PRIMERO = 2023;

// Filas por tanda en las listas de inspiración y en la tabla de escuchas.
const TANDA_INSPIRACION = 24;
const TANDA_ESCUCHAS = 200;

// Hasta dónde se recortan las listas que el original ya recortaba (app.js:344,
// 620 y 731): más abajo la barra es un hilo y la tarjeta se desborda.
const TOPE_DISPOSITIVOS = 10;
const TOPE_LOVED = 12;
const TOPE_TEMAS_ARTISTA = 8;
const TOPE_LLEGADOS = 8;

// Secciones que no obedecen a la barra de filtros: «en detalle» manda con su
// propio periodo y «tu año» con su año (app.js:82-86).
const SIN_PERIODO = new Set(['detalle']);
const SIN_FILTROS = new Set(['anyo']);

/* El estado local de la pantalla. `seccionPlex` es la sección de Plex (el
 * filtro de la barra), NO la sección de la pantalla: esa llega como argumento
 * a pintarLaudstats y no vive aquí. */
const estado = {
  periodo: '365d',
  seccionPlex: '',
  cuenta: '',
  // detalle.off: filas de escuchas ya pintadas en la tabla («cargar más»).
  detalle: { modo: 'mes_curso', atras: 0, off: 0 },
  dimTop: 'artistas',
  anyo: new Date().getFullYear(),
};

// Con qué clave de filtros se pintó cada sección, para no repetir peticiones
// (cacheVistas de app.js:104-116).
const cacheVistas = new Map();

// Lo último que devolvió cada gráfica, para que el botón ⊞ pueda alternar
// entre el dibujo y su tabla sin volver a pedir nada.
const vistasTabla = new Map();

// Las listas de inspiración pendientes de pintar, por tarjeta.
const tandas = new Map();

let seccionActual = 'resumen';
let ultimoDiaEscuchas = '';

// ------------------------------------------------------------------- puro

/** Devuelve una de SECCIONES —o `radio`/`podcasts` con su ajuste—; lo demás, 'resumen'. */
export function normalizarSeccion(s) {
  if (s === SECCION_RADIO && radioVisible()) return SECCION_RADIO;
  if (s === SECCION_PODCASTS && podcastsVisible()) return SECCION_PODCASTS;
  return SECCIONES.includes(s) ? s : 'resumen';
}

/* Si toca enseñar la sección «Radio»: el ajuste `radioTiempoEnLaudstats` de la
 * caché de config.js. No exige que el módulo Radio esté encendido. */
export function radioVisible() {
  const a = ajustesAhora();
  return !!(a && a.radioTiempoEnLaudstats);
}

/* Y la de «Podcasts»: el módulo activo y su ajuste, `podcastsTiempoEnLaudstats`. */
export function podcastsVisible() {
  const a = ajustesAhora();
  return !!(a && a.podcastsActivo && a.podcastsTiempoEnLaudstats);
}

/** Clave de filtros para la caché de secciones: '365d|18|1'. Puro. */
export function claveFiltros(estadoActual) {
  return [estadoActual.periodo, estadoActual.seccionPlex, estadoActual.cuenta].join('|');
}

/**
 * Query de la API para una sección, sin claves vacías. Puro. El filtro de la
 * sección de Plex viaja con el nombre que espera el servidor (`seccion`), que
 * no es el de la pantalla.
 */
export function consultaDe(estadoActual, extra = {}) {
  const q = {};
  const base = {
    periodo: estadoActual.periodo,
    seccion: estadoActual.seccionPlex,
    cuenta: estadoActual.cuenta,
  };
  for (const [clave, valor] of [...Object.entries(base), ...Object.entries(extra)]) {
    if (valor === '' || valor === null || valor === undefined) continue;
    q[clave] = valor;
  }
  return q;
}

/* La hora del reloj, «14:07», escrita a mano. Mismo motivo que las fechas de
 * fmt.js: `Intl` depende de los datos de idioma que traiga cada sistema, y dos
 * cifras con dos puntos se leen igual en las dos lenguas. Pura. */
export function hhmm(segundosEpoca) {
  const d = new Date(segundosEpoca * 1000);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}

/** La etiqueta de un periodo mensual: '2025-03' queda en '25·03' (app.js:217). Pura. */
export function corto(periodo) {
  return String(periodo).replace(/^\d\d(\d\d)-/, '$1·');
}

/**
 * El tramo que toca pintar de una lista por tandas: de `pintadas` a `hasta`,
 * y cuántas quedarán después. Pura, que es donde se equivoca uno solo.
 */
export function tramoTanda(pintadas, total, tamano = TANDA_INSPIRACION) {
  const hasta = Math.min(pintadas + tamano, total);
  return { hasta, quedan: Math.max(0, total - hasta) };
}

/** Las filas de «desde dónde»: el aparato y su plataforma, recortadas. Pura. */
export function filasDispositivos(lista) {
  return (lista || []).slice(0, TOPE_DISPOSITIVOS).map((f) => ({
    nombre: f.plataforma ? `${f.nombre} · ${f.plataforma}` : f.nombre,
    valor: f.plays,
    extra: `${f.horas} h`,
  }));
}

/** Las filas de «tus amados»: tema, artista y cuándo sonó por última vez. Pura. */
export function filasLoved(lista) {
  return (lista || []).slice(0, TOPE_LOVED).map((f) => ({
    nombre: `${f.artista} — ${f.titulo}`,
    valor: f.plays,
    extra: texto('stats.ultimaEl', { fecha: fmtDate(f.ultima) }),
  }));
}

/** Las filas de «sus temas» del panel de artista. Pura. */
export function filasTemasArtista(lista) {
  return (lista || []).slice(0, TOPE_TEMAS_ARTISTA)
    .map((f) => ({ nombre: f.titulo, valor: f.plays }));
}

/** Las filas de «lo que llegó y se quedó» de «tu año». Pura. */
export function filasLlegados(lista) {
  return (lista || []).slice(0, TOPE_LLEGADOS)
    .map((f) => ({ nombre: f.artista, valor: f.plays }));
}

/**
 * El porcentaje redondo de una parte sobre un total, en entero. Sin total no
 * hay cobertura que enseñar —ni división por cero—: 0. Pura.
 */
export function pctCobertura(parte, total) {
  if (!total) return 0;
  return Math.round((100 * parte) / total);
}

/** Los minutos de una fila, en horas enteras. Pura. */
export function horasDeMinutos(minutos) {
  return Math.round((Number(minutos) || 0) / 60);
}

/** El renglón de cada puesto del ranking: horas, primera y última. Pura. */
export function extraTop(fila) {
  return texto('stats.topExtra', {
    h: horasDeMinutos(fila.minutos),
    primera: fmtDate(fila.primera),
    ultima: fmtDate(fila.ultima),
  });
}

/** Las filas de los tres tops de «en detalle», con sus minutos. Pura. */
export function filasTopDetalle(lista) {
  return (lista || []).map((f) => ({
    nombre: f.clave, valor: f.plays, extra: `${Math.round(Number(f.minutos) || 0)} min`,
  }));
}

/** La etiqueta del eje día a día: '2025-03-09' se queda en '03-09'. Pura. */
export function etiquetaDia(dia) {
  return String(dia).slice(5);
}

/**
 * El delta del resumen contra el periodo anterior (app.js:193-200): la clave
 * que toca y el porcentaje, o null si no hay con qué comparar. Pura.
 */
export function deltaResumen(plays, previo) {
  if (!previo) return null;
  const pct = Math.round((100 * (plays - previo)) / previo);
  return { pct, sube: pct >= 0, clave: pct >= 0 ? 'stats.deltaSube' : 'stats.deltaBaja' };
}

/** Las filas de «sus discos»: cuánto del disco has oído, en porcentaje. Pura. */
export function filasAlbumesArtista(lista) {
  return (lista || []).map((f) => ({
    nombre: f.anyo ? `${f.anyo} · ${f.titulo}` : f.titulo,
    valor: pctCobertura(f.oidas, f.pistas),
    extra: texto('stats.pistasOidas', { oidas: f.oidas, total: f.pistas }),
  }));
}

/** El rótulo de una cuenta en el filtro: su nombre (o su id) y sus escuchas. Pura. */
export function rotuloCuenta(cuenta) {
  const nombre = cuenta.nombre || texto('stats.cuentaSinNombre', { id: cuenta.id });
  return `${nombre} · ${G.fnum(cuenta.plays)}`;
}

/** Las horas reales, en días con los cascos puestos (app.js:178). Pura. */
export function diasConCascos(horasReales) {
  return Math.round((Number(horasReales) || 0) / 24);
}

/**
 * Con qué grano se pide el pulso: en los periodos cortos, un punto por día;
 * en los largos, uno por mes, que si no la línea es una empalizada. Pura.
 */
export function granularidadPulso(periodo) {
  return periodo === '7d' || periodo === '30d' ? 'dia' : 'mes';
}

/** Las filas de los maratones: cuándo, con quién, cuántos minutos. Pura. */
export function filasMaratones(lista) {
  return (lista || []).map((m) => ({
    nombre: `${fmtDate(m.inicio)} — ${m.artista_top}`,
    valor: Math.round(Number(m.minutos) || 0),
    extra: m.album
      ? plural('stats.temasAlbumEntero', m.temas)
      : plural('stats.temas', m.temas),
  }));
}

/** Las opciones del filtro de secciones de Plex, con la de «todas» delante. Pura. */
export function opcionesSeccion(secciones) {
  return `<option value="">${texto('stats.filtroSeccionTodas')}</option>`
    + (secciones || []).map((s) => (
      `<option value="${esc(s.id)}">${esc((s.nombre || '').toLowerCase())}</option>`
    )).join('');
}

/** Y las del filtro de cuentas, igual. Pura. */
export function opcionesCuenta(cuentas) {
  return `<option value="">${texto('stats.filtroCuentaTodas')}</option>`
    + (cuentas || []).map((c) => (
      `<option value="${esc(c.id)}">${esc(rotuloCuenta(c))}</option>`
    )).join('');
}

// --------------------------------------------------------------- la vista

function chips(nombre, opciones, activa) {
  const botones = opciones.map(([valor, clave]) => {
    const marca = String(valor) === String(activa) ? ' activa' : '';
    return `<button class="ls-chip${marca}" data-${nombre}="${esc(valor)}">${texto(clave)}</button>`;
  }).join('');
  return `<div class="ls-grupo">${botones}</div>`;
}

function tarjetaViz(clase, clave, id) {
  return `<div class="ls-tarjeta ${clase}">
    <h3>${texto(clave)}<button class="ls-btn-tabla" data-viz="${id}">⊞ ${texto('stats.verTabla')}</button></h3>
    <div class="ls-viz" id="${id}"></div>
  </div>`;
}

function tarjetaKpi(id, clave, { clase = 't4', delta = false } = {}) {
  return `<div class="ls-tarjeta ${clase} ls-kpi" id="${id}">
    <div class="ls-cifra">0</div>
    <div class="ls-rotulo">${texto(clave)}</div>
    ${delta ? '<div class="ls-delta"></div>' : ''}
  </div>`;
}

function tarjetaTexto(clase, clave, claveTexto) {
  return `<div class="ls-tarjeta ${clase}">
    <h3>${texto(clave)}</h3>
    <p class="ls-parrafo">${texto(claveTexto)}</p>
  </div>`;
}

function barraFiltros(seccion) {
  if (SIN_FILTROS.has(seccion)) return '';
  const periodos = SIN_PERIODO.has(seccion) ? '' : chips('periodo', PERIODOS, estado.periodo);
  return `<div class="ls-filtros">
    ${periodos}
    <div class="ls-grupo"><select id="ls-f-seccion"><option value="">${texto('stats.filtroSeccionTodas')}</option></select></div>
    <div class="ls-grupo"><select id="ls-f-cuenta"><option value="">${texto('stats.filtroCuentaTodas')}</option></select></div>
    <div class="ls-sync">
      <span class="ls-ultimo" id="ls-ultimo-sync"></span>
      <button class="ls-boton" id="ls-sync">${texto('stats.sincronizar')}</button>
    </div>
  </div>`;
}

function lateral(seccion) {
  const extras = [];
  if (radioVisible()) extras.push(SECCION_RADIO);
  if (podcastsVisible()) extras.push(SECCION_PODCASTS);
  const lista = [...SECCIONES, ...extras];
  const enlaces = lista.map((s) => {
    const marca = s === seccion ? ' activa' : '';
    return `<a class="ls-enlace${marca}" href="${href(`#/laudstats/${s}`)}">${texto(CLAVE_SECCION[s])}</a>`;
  }).join('');
  return `<nav class="ls-lat">${enlaces}</nav>`;
}

const CUERPOS = {};

CUERPOS.resumen = () => `<div class="ls-malla">
  <div class="ls-tarjeta ls-hero">
    <div class="ls-gran" id="ls-h-horas">0</div>
    <div class="ls-unidad">${texto('stats.horasReales')}</div>
    <div class="ls-contexto" id="ls-h-contexto"></div>
  </div>
  ${tarjetaKpi('ls-k-plays', 'stats.kpiEscuchas', { delta: true })}
  ${tarjetaKpi('ls-k-artistas', 'stats.kpiArtistas')}
  ${tarjetaKpi('ls-k-albumes', 'stats.kpiAlbumes')}
  ${tarjetaKpi('ls-k-temas', 'stats.kpiTemas')}
  ${tarjetaKpi('ls-k-dias', 'stats.kpiDias')}
  ${tarjetaKpi('ls-k-racha', 'stats.kpiRacha')}
  ${tarjetaViz('t8', 'stats.elPulso', 'ls-viz-linea')}
  <div class="ls-tarjeta t4">
    <h3>${texto('stats.ahoraYSiempre')}</h3>
    <p class="ls-rotulo">${texto('stats.ultimaEscucha')}</p>
    <p class="ls-dato-grande" id="ls-r-ultima">—</p>
    <p class="ls-rotulo">${texto('stats.diaRecord')}</p>
    <p class="ls-dato-grande" id="ls-r-pico">—</p>
  </div>
</div>`;

CUERPOS.detalle = () => `<h2 class="ls-titulo">${texto('stats.seccionDetalle')}</h2>
<div class="ls-det-barra">
  ${chips('modo', MODOS, estado.detalle.modo)}
  <div class="ls-nav">
    <button class="ls-boton" id="ls-det-atras" title="${texto('stats.periodoAnterior')}">‹</button>
    <span class="ls-etiqueta" id="ls-det-etiqueta">—</span>
    <button class="ls-boton" id="ls-det-adelante" title="${texto('stats.periodoSiguiente')}">›</button>
  </div>
</div>
<div class="ls-malla">
  ${tarjetaKpi('ls-dt-plays', 'stats.kpiEscuchas', { clase: 't3' })}
  ${tarjetaKpi('ls-dt-horas', 'stats.kpiHoras', { clase: 't3', delta: true })}
  ${tarjetaKpi('ls-dt-temas', 'stats.kpiTemas', { clase: 't3' })}
  ${tarjetaKpi('ls-dt-artistas', 'stats.kpiArtistas', { clase: 't3' })}
  ${tarjetaViz('t8', 'stats.diaADia', 'ls-viz-det-dias')}
  ${tarjetaViz('t4', 'stats.aQueHoras', 'ls-viz-det-reloj')}
  ${tarjetaViz('t4', 'stats.artistasDelPeriodo', 'ls-viz-det-artistas')}
  ${tarjetaViz('t4', 'stats.albumesDelPeriodo', 'ls-viz-det-albumes')}
  ${tarjetaViz('t4', 'stats.temasDelPeriodo', 'ls-viz-det-temas')}
  ${tarjetaViz('t6', 'stats.loQueRepetiste', 'ls-viz-det-repes')}
  ${tarjetaViz('t6', 'stats.desdeDonde', 'ls-viz-det-donde')}
  <div class="ls-tarjeta ancha">
    <h3>${texto('stats.todasLasEscuchas')}<span class="ls-apunte" id="ls-det-cuenta"></span></h3>
    <div class="ls-escuchas" id="ls-det-escuchas"></div>
    <button class="ls-mas" id="ls-det-mas" hidden>${texto('stats.cargarMas')}</button>
  </div>
</div>`;

CUERPOS.tops = () => `<h2 class="ls-titulo">${texto('stats.losQueMandan')}</h2>
<div class="ls-det-barra">${chips('dim', DIMS, estado.dimTop)}</div>
<div class="ls-malla">
  ${tarjetaViz('t8', 'stats.ranking', 'ls-viz-tops')}
  ${tarjetaTexto('t4', 'stats.comoLeerlo', 'stats.comoLeerloTexto')}
</div>`;

CUERPOS.ritmos = () => `<h2 class="ls-titulo">${texto('stats.cuandoSuena')}</h2>
<div class="ls-malla">
  ${tarjetaViz('t4', 'stats.tuReloj', 'ls-viz-reloj')}
  ${tarjetaViz('t8', 'stats.mapaDelCielo', 'ls-viz-calor')}
  ${tarjetaViz('t6', 'stats.desdeDonde', 'ls-viz-dispositivos')}
</div>`;

CUERPOS.sesiones = () => `<h2 class="ls-titulo">${texto('stats.comoEscuchas')}</h2>
<div class="ls-malla">
  ${tarjetaKpi('ls-s-n', 'stats.kpiSesiones', { clase: 't3' })}
  ${tarjetaKpi('ls-s-temas', 'stats.kpiTemasSesion', { clase: 't3' })}
  ${tarjetaKpi('ls-s-min', 'stats.kpiMinutosSesion', { clase: 't3' })}
  ${tarjetaKpi('ls-s-album', 'stats.kpiAlbumEntero', { clase: 't3' })}
  ${tarjetaViz('t8', 'stats.maratones', 'ls-viz-maratones')}
  ${tarjetaTexto('t4', 'stats.queEsUnaSesion', 'stats.queEsUnaSesionTexto')}
</div>`;

CUERPOS.hallazgos = () => `<h2 class="ls-titulo">${texto('stats.loNuevoYLoEterno')}</h2>
<div class="ls-malla">
  ${tarjetaKpi('ls-d-nuevos', 'stats.kpiNuevos')}
  ${tarjetaViz('t8', 'stats.descubrimientosPorMes', 'ls-viz-nuevos')}
  ${tarjetaViz('t6', 'stats.deQueDecada', 'ls-viz-decadas')}
  ${tarjetaViz('t6', 'stats.llegaronYSeQuedaron', 'ls-viz-llegados')}
</div>`;

CUERPOS.biblioteca = () => `<h2 class="ls-titulo">${texto('stats.tuUniverso')}</h2>
<div class="ls-malla">
  <div class="ls-tarjeta t4"><h3>${texto('stats.dimPistas')}</h3><div class="ls-viz" id="ls-viz-cob-pistas"></div></div>
  <div class="ls-tarjeta t4"><h3>${texto('stats.dimAlbumes')}</h3><div class="ls-viz" id="ls-viz-cob-albumes"></div></div>
  <div class="ls-tarjeta t4"><h3>${texto('stats.dimArtistas')}</h3><div class="ls-viz" id="ls-viz-cob-artistas"></div></div>
  ${tarjetaViz('t6', 'stats.nuncaHanSonado', 'ls-viz-frios')}
  ${tarjetaViz('t6', 'stats.tusAmados', 'ls-viz-loved')}
  ${tarjetaViz('t6', 'stats.losQueSaltas', 'ls-viz-saltadas')}
</div>`;

CUERPOS.inspiracion = () => `<h2 class="ls-titulo">${texto('stats.constelaciones')}</h2>
<div class="ls-inspiracion" id="ls-inspiracion"></div>`;

CUERPOS.anyo = () => {
  const anyos = [];
  for (let a = new Date().getFullYear(); a >= ANYO_PRIMERO; a--) anyos.push([a, String(a)]);
  const botones = anyos.map(([a, rotulo]) => {
    const marca = a === estado.anyo ? ' activa' : '';
    return `<button class="ls-chip${marca}" data-anyo="${a}">${rotulo}</button>`;
  }).join('');
  return `<div class="ls-portada">
    <div class="ls-anyo" id="ls-anyo">${estado.anyo}</div>
    <p>${texto('stats.tuAnyoEnMusica')}</p>
    <div class="ls-grupo">${botones}</div>
  </div>
  <div class="ls-malla">
    ${tarjetaKpi('ls-w-plays', 'stats.kpiEscuchas', { clase: 't3' })}
    ${tarjetaKpi('ls-w-horas', 'stats.horasReales', { clase: 't3' })}
    ${tarjetaKpi('ls-w-artistas', 'stats.kpiArtistas', { clase: 't3' })}
    ${tarjetaKpi('ls-w-dias', 'stats.kpiDias', { clase: 't3' })}
    ${tarjetaViz('t6', 'stats.artistasDelAnyo', 'ls-viz-w-artistas')}
    ${tarjetaViz('t6', 'stats.albumesDelAnyo', 'ls-viz-w-albumes')}
    ${tarjetaViz('t6', 'stats.temasDelAnyo', 'ls-viz-w-temas')}
    ${tarjetaViz('t6', 'stats.estilosDelAnyo', 'ls-viz-w-estilos')}
    ${tarjetaViz('t6', 'stats.tuRelojDelAnyo', 'ls-viz-w-reloj')}
    ${tarjetaViz('t6', 'stats.llegaronYSeQuedaron', 'ls-viz-w-llegados')}
  </div>`;
};

/* La sección «Radio» (radio-grafico §K): las horas por emisora y por día del
 * periodo elegido. Solo se pinta con el ajuste puesto (normalizarSeccion). */
CUERPOS[SECCION_RADIO] = () => `<h2 class="ls-titulo">${texto('radio.statsSeccion')}</h2>
<div class="ls-malla">
  ${tarjetaKpi('ls-r-horas', 'radio.statsHoras')}
  ${tarjetaKpi('ls-r-emisoras', 'radio.statsEmisoras')}
  ${tarjetaKpi('ls-r-apuntadas', 'radio.statsApuntadas')}
  ${tarjetaViz('t6', 'radio.statsPorEmisora', 'ls-r-viz-emisoras')}
  ${tarjetaViz('t6', 'radio.statsPorDia', 'ls-r-viz-dias')}
</div>`;

/* La sección «Podcasts» (podcasts-grafico §J): las horas por podcast y por mes
 * del periodo elegido, aparte de la música. Solo con su ajuste puesto. */
CUERPOS[SECCION_PODCASTS] = () => `<h2 class="ls-titulo">${texto('podcasts.titulo')}</h2>
<div class="ls-malla">
  ${tarjetaKpi('ls-p-horas', 'podcasts.statsHoras', { delta: true })}
  ${tarjetaKpi('ls-p-n', 'podcasts.statsPodcasts')}
  ${tarjetaKpi('ls-p-media', 'podcasts.statsMediaDiaria')}
  ${tarjetaViz('t6', 'podcasts.statsPorPodcast', 'ls-p-viz-podcasts')}
  ${tarjetaViz('t6', 'podcasts.statsPorMes', 'ls-p-viz-meses')}
</div>`;

/** HTML completo de la sección (el armazón y las tarjetas vacías). */
export function vistaLaudstats(seccion) {
  const sec = normalizarSeccion(seccion);
  return `<div class="ls" data-seccion="${sec}">
  ${lateral(sec)}
  <div class="ls-cuerpo">
    ${barraFiltros(sec)}
    ${CUERPOS[sec]()}
  </div>
</div>`;
}

// ------------------------------------------------------- estados y datos

const $id = (id) => document.getElementById(id);

function cargandoEn(ids) {
  for (const id of ids) {
    const n = $id(id);
    if (n) n.innerHTML = `<p class="ls-cargando">${texto('stats.cargando')}</p>`;
  }
}

function vacio(id, mensaje) {
  const n = $id(id);
  if (!n) return;
  vistasTabla.delete(id);
  n.innerHTML = `<p class="ls-vacio">${esc(mensaje ?? texto('stats.sinDatos'))}</p>`;
}

/* Cada repintado abre un turno: lo que llegue de uno anterior traía otros
 * filtros y no se pinta. Se queda sin resolver, y no en null, porque null es
 * «no hay datos»: los pintores vaciarían las tarjetas que ya está pintando el
 * turno nuevo. */
let turnoDatos = 0;
const SIN_RESPUESTA = new Promise(() => { });

export function abrirTurnoDatos() {
  turnoDatos += 1;
}

/* Pide un punto de la API con los filtros en curso. Si falla, deja las
 * tarjetas de `ids` en su estado vacío y devuelve null; un 404 —«endpoint
 * desconocido» o «periodo desconocido»— no se avisa, porque no es un fallo de
 * quien mira: esa sección simplemente no tiene nada que enseñar. El 401 lo
 * lleva api.js a la pantalla de entrada. */
export async function conDatos(punto, extra, ids) {
  const turno = turnoDatos;
  try {
    const datos = await api.laudstats(punto, consultaDe(estado, extra));
    return turno === turnoDatos ? datos : SIN_RESPUESTA;
  } catch (err) {
    if (turno !== turnoDatos) return SIN_RESPUESTA;
    if (err.status !== 404) {
      toast(texto('stats.errorCarga', { error: err.message }), { error: true });
    }
    for (const id of ids) vacio(id);
    return null;
  }
}

function poner(id, grafica, { artistas = false, vacia } = {}) {
  const n = $id(id);
  if (!n) return;
  if (!grafica.dibujo) { vacio(id, vacia); return; }
  vistasTabla.set(id, grafica);
  n.dataset.tabla = '';
  if (artistas) n.dataset.artistas = '1';
  n.innerHTML = grafica.dibujo;
}

function alternarTabla(id) {
  const n = $id(id);
  const g = vistasTabla.get(id);
  if (!n || !g) return;
  const enTabla = n.dataset.tabla === '1';
  n.dataset.tabla = enTabla ? '' : '1';
  n.innerHTML = enTabla ? g.dibujo : G.tablaHtml(g.tabla);
}

function ponerKpi(id, valor, decimales = 0, sufijo = '') {
  const n = document.querySelector(`#${id} .ls-cifra`);
  if (n) n.textContent = `${conDecimales(Number(valor) || 0, decimales)}${sufijo}`;
}

function ponerTexto(id, valor) {
  const n = $id(id);
  if (n) n.textContent = valor;
}

// --------------------------------------------------------------- pintores

const PINTORES = {};

PINTORES.resumen = () => {
  cargandoEn(['ls-viz-linea']);
  pintarResumen();
  pintarPulso();
};

async function pintarResumen() {
  const r = await conDatos('resumen', {}, []);
  if (!r) return;
  // La cifra grande no es una tarjeta KPI (no tiene .ls-cifra): va directa.
  ponerTexto('ls-h-horas', conDecimales(Number(r.horas_reales) || 0, 0));
  ponerTexto('ls-h-contexto', r.horas_estimadas
    ? plural('stats.diasConCascos', diasConCascos(r.horas_reales)) : '');
  ponerKpi('ls-k-plays', r.plays);
  ponerKpi('ls-k-artistas', r.artistas);
  ponerKpi('ls-k-albumes', r.albumes);
  ponerKpi('ls-k-temas', r.temas);
  ponerKpi('ls-k-dias', r.dias_con_musica);
  ponerKpi('ls-k-racha', r.racha_mejor);
  pintarDelta(r);
  const ultima = $id('ls-r-ultima');
  if (ultima) {
    ultima.textContent = r.ultima ? `${r.ultima.artista} — ${r.ultima.titulo}` : '—';
    ultima.title = r.ultima ? fmtDate(r.ultima.escuchado_en) : '';
  }
  const pico = r.dia_pico
    ? `${fmtDate(Date.parse(r.dia_pico.dia) / 1000)} · ${plural('stats.escuchas', r.dia_pico.n)}`
    : '—';
  ponerTexto('ls-r-pico', pico);
}

/* El «▲ +12% vs periodo anterior» del original (app.js:193-200): dos claves
 * enteras, una por sentido, porque la flecha, el signo y la frase cambian de
 * sitio según la lengua. */
function pintarDelta(r) {
  const n = document.querySelector('#ls-k-plays .ls-delta');
  if (!n) return;
  const delta = deltaResumen(r.plays, r.plays_periodo_anterior);
  if (!delta) { n.textContent = ''; n.className = 'ls-delta'; return; }
  n.textContent = texto(delta.clave, { pct: delta.pct });
  n.className = `ls-delta ${delta.sube ? 'sube' : 'baja'}`;
}

async function pintarPulso() {
  const gran = granularidadPulso(estado.periodo);
  const filas = await conDatos('linea', { gran }, ['ls-viz-linea']);
  if (!filas || !filas.length) { vacio('ls-viz-linea'); return; }
  poner('ls-viz-linea', G.linea(
    filas.map((f) => corto(f.periodo)),
    [{ nombre: texto('stats.kpiEscuchas'), valores: filas.map((f) => f.plays), color: G.ACENTO }],
  ));
}

PINTORES.tops = async () => {
  cargandoEn(['ls-viz-tops']);
  const filas = await conDatos('tops', { dim: estado.dimTop, n: 25 }, ['ls-viz-tops']);
  if (!filas || !filas.length) { vacio('ls-viz-tops'); return; }
  const titulo = texto(DIMS.find(([d]) => d === estado.dimTop)[1]);
  poner('ls-viz-tops', G.barras(filas.map((f) => ({
    nombre: f.clave, valor: f.plays, extra: extraTop(f),
  })), { titulo }), { artistas: estado.dimTop === 'artistas' });
};

PINTORES.ritmos = () => {
  cargandoEn(['ls-viz-reloj', 'ls-viz-calor', 'ls-viz-dispositivos']);
  pintarReloj('ls-viz-reloj', 'reloj', {});
  pintarCalor();
  pintarDispositivos('ls-viz-dispositivos', 'dispositivos', {});
};

async function pintarReloj(id, punto, extra) {
  const horas = await conDatos(punto, extra, [id]);
  if (!horas || !horas.some((v) => v)) { vacio(id); return; }
  poner(id, G.reloj(horas));
}

async function pintarCalor() {
  const m = await conDatos('calor', {}, ['ls-viz-calor']);
  if (!m || !m.length) { vacio('ls-viz-calor'); return; }
  poner('ls-viz-calor', G.calor(m));
}

async function pintarDispositivos(id, punto, extra) {
  const filas = await conDatos(punto, extra, [id]);
  if (!filas || !filas.length) { vacio(id); return; }
  poner(id, G.barras(filasDispositivos(filas), {}));
}

PINTORES.sesiones = async () => {
  cargandoEn(['ls-viz-maratones']);
  const s = await conDatos('sesiones', {}, ['ls-viz-maratones']);
  if (!s || !s.n) { vacio('ls-viz-maratones'); return; }
  ponerKpi('ls-s-n', s.n);
  ponerKpi('ls-s-temas', s.temas_mediana);
  ponerKpi('ls-s-min', s.minutos_mediana);
  ponerKpi('ls-s-album', s.pct_album_completo, 1, '%');
  poner('ls-viz-maratones', G.barras(filasMaratones(s.maratones), { unidad: 'min' }));
};

PINTORES.hallazgos = async () => {
  const ids = ['ls-viz-nuevos', 'ls-viz-decadas', 'ls-viz-llegados'];
  cargandoEn(ids);
  const d = await conDatos('descubrimiento', {}, ids);
  if (!d) return;
  ponerKpi('ls-d-nuevos', d.pct_plays_de_nuevos, 1, '%');
  if (d.por_mes && d.por_mes.length) {
    poner('ls-viz-nuevos', G.linea(d.por_mes.map((f) => corto(f.mes)), [
      { nombre: texto('stats.artistasNuevos'), valores: d.por_mes.map((f) => f.artistas) },
      { nombre: texto('stats.albumesNuevos'), valores: d.por_mes.map((f) => f.albumes) },
    ]));
  } else vacio('ls-viz-nuevos');
  if (d.decadas && d.decadas.length) {
    poner('ls-viz-decadas', G.barras(d.decadas.map((f) => ({ nombre: f.decada, valor: f.plays })), {}));
  } else vacio('ls-viz-decadas');
  if (d.descubrimientos && d.descubrimientos.length) {
    poner('ls-viz-llegados', G.barras(d.descubrimientos.map((f) => ({
      nombre: f.artista, valor: f.plays, extra: texto('stats.llegoEl', { fecha: fmtDate(f.primera) }),
    })), {}), { artistas: true });
  } else vacio('ls-viz-llegados', texto('stats.sinDescubrimientos'));
};

PINTORES.biblioteca = async () => {
  const ids = ['ls-viz-cob-pistas', 'ls-viz-cob-albumes', 'ls-viz-cob-artistas',
               'ls-viz-frios', 'ls-viz-loved', 'ls-viz-saltadas'];
  cargandoEn(ids);
  const b = await conDatos('biblioteca', {}, ids);
  if (!b || !b.cobertura) { for (const id of ids) vacio(id); return; }
  const c = b.cobertura;
  const cobertura = [
    ['ls-viz-cob-pistas', c.pistas.oidas, c.pistas.total, texto('stats.dimPistas')],
    ['ls-viz-cob-albumes', c.albumes.oidos, c.albumes.total, texto('stats.dimAlbumes')],
    ['ls-viz-cob-artistas', c.artistas.oidos, c.artistas.total, texto('stats.dimArtistas')],
  ];
  for (const [id, oidas, total, rotulo] of cobertura) {
    poner(id, G.donut([
      { nombre: texto('stats.donutEscuchado'), valor: oidas, color: G.ACENTO },
      { nombre: texto('stats.donutFrio'), valor: Math.max(0, total - oidas), color: G.FRIO },
    ], { centro: `${pctCobertura(oidas, total)}%`, subcentro: rotulo }));
  }
  const frios = b.artistas_frios || [];
  if (frios.length) {
    poner('ls-viz-frios', G.barras(frios.map((f) => ({ nombre: f.artista, valor: f.pistas })),
      { unidad: texto('stats.dimPistas') }));
  } else vacio('ls-viz-frios', texto('stats.nadieSinEstrenar'));
  const loved = b.loved || [];
  if (loved.length) {
    poner('ls-viz-loved', G.barras(filasLoved(loved), {}));
  } else vacio('ls-viz-loved', texto('stats.sinNotas'));
  const saltadas = b.saltadas || [];
  if (saltadas.length) {
    poner('ls-viz-saltadas', G.barras(saltadas.map((f) => ({
      nombre: f.artista ? `${f.artista} — ${f.titulo}` : f.titulo, valor: f.saltos,
    })), { unidad: texto('stats.unidadSaltos') }));
  } else vacio('ls-viz-saltadas', texto('stats.pacienciaDeMonje'));
};

PINTORES.anyo = async () => {
  const ids = ['ls-viz-w-artistas', 'ls-viz-w-albumes', 'ls-viz-w-temas',
               'ls-viz-w-estilos', 'ls-viz-w-reloj', 'ls-viz-w-llegados'];
  cargandoEn(ids);
  ponerTexto('ls-anyo', String(estado.anyo));
  const w = await conDatos('wrapped', { anyo: estado.anyo, periodo: 'all' }, ids);
  if (!w) return;
  const r = w.resumen || {};
  if (!r.plays) { for (const id of ids) vacio(id, texto('stats.anyoSinHistoria')); return; }
  ponerKpi('ls-w-plays', r.plays);
  ponerKpi('ls-w-horas', r.horas_reales);
  ponerKpi('ls-w-artistas', r.artistas);
  ponerKpi('ls-w-dias', r.dias_con_musica);
  const tops = [
    ['ls-viz-w-artistas', w.top_artistas, true],
    ['ls-viz-w-albumes', w.top_albumes, false],
    ['ls-viz-w-temas', w.top_temas, false],
    ['ls-viz-w-estilos', w.top_estilos, false],
  ];
  for (const [id, filas, artistas] of tops) {
    if (!filas || !filas.length) { vacio(id); continue; }
    poner(id, G.barras(filas.map((f) => ({ nombre: f.clave, valor: f.plays })), {}), { artistas });
  }
  const horas = w.reloj || [];
  if (horas.some((v) => v)) poner('ls-viz-w-reloj', G.reloj(horas));
  else vacio('ls-viz-w-reloj');
  const llegados = (w.descubrimiento || {}).descubrimientos || [];
  if (llegados.length) {
    poner('ls-viz-w-llegados', G.barras(filasLlegados(llegados), {}), { artistas: true });
  } else vacio('ls-viz-w-llegados');
};

// ------------------------------------------------------------------- radio

const IDS_RADIO = ['ls-r-viz-emisoras', 'ls-r-viz-dias'];

PINTORES[SECCION_RADIO] = () => {
  cargandoEn(IDS_RADIO);
  pintarRadio();
};

async function pintarRadio() {
  const { desde, hasta } = rangoPeriodo(estado.periodo);
  let filas;
  try {
    filas = await radioApi.tiempo(desde, hasta);
  } catch (err) {
    for (const id of IDS_RADIO) vacio(id, texto('stats.errorCarga', { error: err.message }));
    return;
  }
  const [lista, apuntadas] = await Promise.all([listaDeRadio(), contarDeseos()]);
  const agg = agregar(filas);
  ponerKpi('ls-r-horas', agg.total / 3600, 1);
  ponerKpi('ls-r-emisoras', agg.porEmisora.length);
  ponerKpi('ls-r-apuntadas', apuntadas);
  if (!agg.total) {
    for (const id of IDS_RADIO) vacio(id, texto('radio.statsVacio'));
    return;
  }
  poner('ls-r-viz-emisoras', G.barras(agg.porEmisora.map((e) => {
    const actual = lista.find((x) => String(x.id) === e.emisora);
    const nombre = (actual && actual.nombre) || e.nombre;
    return {
      nombre,
      valor: e.segundos / 3600,
      icono: iconoDeEmisora(actual, nombre),
      extra: formatoHoras(e.segundos),
    };
  }), { unidad: 'h' }));
  poner('ls-r-viz-dias', G.linea(agg.porDia.map((d) => etiquetaDia(d.dia)), [
    { nombre: texto('radio.statsSeccion'), color: G.ACENTO, valores: agg.porDia.map((d) => d.segundos / 3600) },
  ]));
}

/* La lista de emisoras actual, para el nombre al día y el logo. Si falla —el
 * módulo puede estar apagado— la sección se pinta sin logos. */
async function listaDeRadio() {
  try {
    const datos = await radioApi.lista();
    return Array.isArray(datos && datos.emisoras) ? datos.emisoras : (Array.isArray(datos) ? datos : []);
  } catch { return []; }
}

/* Las canciones apuntadas de la lista de deseos. Si falla, 0. */
async function contarDeseos() {
  try {
    const d = await radioApi.deseos();
    return Array.isArray(d) ? d.length : 0;
  } catch { return 0; }
}

/* El hueco del logo de 20 px: el logo si la emisora sigue en la lista, si no su
 * monograma. Sin nombre no hay nada que pintar. */
function iconoDeEmisora(emisora, nombre) {
  const url = emisora ? urlLogo(emisora) : null;
  const dentro = url
    ? `<img class="radio-logo" src="${esc(url)}" alt="" loading="lazy" decoding="async">`
    : monogramaHtml(nombre, 'mini');
  return dentro ? `<span class="ls-logo">${dentro}</span>` : '';
}

// ------------------------------------------------------------------ podcasts

const IDS_PODCASTS = ['ls-p-viz-podcasts', 'ls-p-viz-meses'];

PINTORES[SECCION_PODCASTS] = () => {
  cargandoEn(IDS_PODCASTS);
  pintarPodcasts();
};

async function pintarPodcasts() {
  const { desde, hasta } = rangoPeriodo(estado.periodo);
  let filas;
  try {
    filas = await podcastApi.tiempo(desde, hasta);
  } catch (err) {
    for (const id of IDS_PODCASTS) vacio(id, texto('stats.errorCarga', { error: err.message }));
    return;
  }
  const agg = agregarPodcasts(filas);
  ponerKpi('ls-p-horas', agg.total / 3600, 1);
  ponerKpi('ls-p-n', agg.podcasts);
  ponerKpi('ls-p-media', agg.mediaDiariaMin, 1);
  if (!agg.total) {
    for (const id of IDS_PODCASTS) vacio(id, texto('podcasts.statsVacio'));
    return;
  }
  poner('ls-p-viz-podcasts', G.barras(agg.porPodcast.map((p) => ({
    nombre: p.titulo || p.podcast,
    valor: p.segundos / 3600,
    icono: iconoDePodcast(p),
    extra: formatoHoras(p.segundos),
  })), { unidad: 'h' }));
  poner('ls-p-viz-meses', G.linea(agg.porMes.map((m) => corto(m.mes)), [
    { nombre: texto('podcasts.titulo'), color: G.ACENTO, valores: agg.porMes.map((m) => m.segundos / 3600) },
  ]));
}

/* La portada de 20 px del podcast en las barras, con el mismo hueco `.ls-logo`
 * que la radio. */
function iconoDePodcast(p) {
  if (!p || !p.podcast) return '';
  return `<span class="ls-logo"><img class="pod-logo" src="${esc(urlPortada(p.podcast))}" alt="" loading="lazy" decoding="async"></span>`;
}

// ------------------------------------------------------------ en detalle

PINTORES.detalle = () => {
  const ids = ['ls-viz-det-dias', 'ls-viz-det-reloj', 'ls-viz-det-artistas',
               'ls-viz-det-albumes', 'ls-viz-det-temas', 'ls-viz-det-repes',
               'ls-viz-det-donde'];
  cargandoEn(ids);
  const adelante = $id('ls-det-adelante');
  if (adelante) adelante.disabled = estado.detalle.atras === 0;
  pintarDetalle(ids);
  cargarEscuchas(false);
};

async function pintarDetalle(ids) {
  const { modo, atras } = estado.detalle;
  const d = await conDatos('detalle', { modo, atras }, ids);
  if (!d || d.error) { for (const id of ids) vacio(id); return; }
  ponerTexto('ls-det-etiqueta', d.etiqueta || '—');
  ponerKpi('ls-dt-plays', d.plays);
  ponerKpi('ls-dt-horas', d.horas, 1);
  ponerKpi('ls-dt-temas', d.temas);
  ponerKpi('ls-dt-artistas', d.artistas);
  const delta = document.querySelector('#ls-dt-horas .ls-delta');
  if (delta) {
    delta.textContent = d.dias_con_musica
      ? texto('stats.hPorDia', { n: conDecimales(d.horas_por_dia || 0, 1) })
      : '';
  }
  pintarDiaADia(d.por_dia || []);
  if (d.reloj && d.reloj.some((v) => v)) poner('ls-viz-det-reloj', G.reloj(d.reloj));
  else vacio('ls-viz-det-reloj');
  const tops = [
    ['ls-viz-det-artistas', d.top_artistas, true],
    ['ls-viz-det-albumes', d.top_albumes, false],
    ['ls-viz-det-temas', d.top_temas, false],
  ];
  for (const [id, filas, artistas] of tops) {
    if (!filas || !filas.length) { vacio(id); continue; }
    poner(id, G.barras(filasTopDetalle(filas), {}), { artistas });
  }
  if (d.repetidos && d.repetidos.length) {
    poner('ls-viz-det-repes', G.barras(d.repetidos.map((x) => ({
      nombre: `${x.artista} — ${x.titulo}`, valor: x.plays,
    })), {}));
  } else vacio('ls-viz-det-repes', texto('stats.sinRepetidos'));
  if (d.dispositivos && d.dispositivos.length) {
    poner('ls-viz-det-donde', G.barras(filasDispositivos(d.dispositivos), {}));
  } else vacio('ls-viz-det-donde');
}

/* Un solo día no es una línea: con un punto se pinta una barra (app.js:699). */
function pintarDiaADia(porDia) {
  if (porDia.length > 1) {
    poner('ls-viz-det-dias', G.linea(porDia.map((x) => etiquetaDia(x.dia)), [
      { nombre: texto('stats.kpiEscuchas'), color: G.ACENTO, valores: porDia.map((x) => x.plays) },
    ], { alto: 200 }));
  } else if (porDia.length === 1) {
    poner('ls-viz-det-dias', G.barras(porDia.map((x) => ({
      nombre: x.dia, valor: x.plays, extra: `${x.horas} h`,
    })), {}));
  } else vacio('ls-viz-det-dias');
}

/** La cabecera de la tabla de escuchas, con sus seis columnas. Pura. */
export function cabeceraEscuchas() {
  return `<thead><tr>
  <th>${texto('stats.hora')}</th><th>${texto('stats.colTema')}</th>
  <th>${texto('stats.colArtista')}</th><th>${texto('stats.colAlbum')}</th>
  <th>${texto('stats.colDonde')}</th><th>${texto('stats.colDuracion')}</th>
</tr></thead><tbody></tbody>`;
}

/**
 * Las filas de la tabla de escuchas, con una fila de separación cada vez que
 * cambia el día. `diaPrevio` es el último día ya pintado —las tandas se pegan
 * al final de la tabla— y vuelve con el último de esta tanda. Pura.
 */
export function filasEscuchas(filas, diaPrevio = '') {
  let html = '';
  let ultimoDia = diaPrevio;
  for (const f of filas) {
    const dia = fmtDate(f.escuchado_en);
    if (dia !== ultimoDia) {
      ultimoDia = dia;
      html += `<tr class="ls-dia-sep"><td colspan="6">${esc(dia)}</td></tr>`;
    }
    const album = f.anyo ? `${f.album || ''} · ${f.anyo}` : (f.album || '');
    const donde = f.plataforma ? `${f.dispositivo} · ${f.plataforma}` : (f.dispositivo || '');
    html += `<tr>
      <td class="ls-cuando">${esc(hhmm(f.escuchado_en))}</td>
      <td>${esc(f.titulo || '—')}</td>
      <td>${esc(f.artista || '—')}</td>
      <td>${esc(album)}</td>
      <td>${esc(donde)}</td>
      <td class="ls-dur">${esc(fmtDur(f.duracion_ms))}</td>
    </tr>`;
  }
  return { html, ultimoDia };
}

async function cargarEscuchas(anyadir) {
  const caja = $id('ls-det-escuchas');
  if (!caja) return;
  const boton = $id('ls-det-mas');
  if (!anyadir) {
    estado.detalle.off = 0;
    ultimoDiaEscuchas = '';
    cargandoEn(['ls-det-escuchas']);
  }
  // Un «más» en camino que caducó con el repintado no volverá a activar el botón.
  if (boton) boton.disabled = anyadir;
  const { modo, atras } = estado.detalle;
  // La tanda solo cuenta como pintada al llegar: si falla, el siguiente «más»
  // la vuelve a pedir, y lo ya pintado se queda.
  const off = anyadir ? estado.detalle.off + TANDA_ESCUCHAS : 0;
  const r = await conDatos('escuchas', { modo, atras, n: TANDA_ESCUCHAS, off }, anyadir ? [] : ['ls-det-escuchas']);
  if (boton) boton.disabled = false;
  if (!r) return;
  estado.detalle.off = off;
  ponerTexto('ls-det-cuenta', r.total ? plural('stats.escuchasTotal', r.total, { total: fmtNum(r.total) }) : '');
  if (!r.total) {
    vacio('ls-det-escuchas', texto('stats.niUnaNota'));
    if (boton) boton.hidden = true;
    return;
  }
  let cuerpo = caja.querySelector('tbody');
  if (!anyadir || !cuerpo) {
    caja.innerHTML = `<table class="ls-escuchas-tabla">${cabeceraEscuchas()}</table>`;
    cuerpo = caja.querySelector('tbody');
  }
  const tanda = filasEscuchas(r.filas || [], ultimoDiaEscuchas);
  ultimoDiaEscuchas = tanda.ultimoDia;
  cuerpo.insertAdjacentHTML('beforeend', tanda.html);
  const pintadas = off + (r.filas || []).length;
  if (!boton) return;
  boton.hidden = pintadas >= r.total;
  boton.textContent = texto('stats.cargarMasConteo', {
    pintadas: fmtNum(pintadas), total: fmtNum(r.total),
  });
}

// ---------------------------------------------------------- inspiración

/* Una fila sin artista no dice nada y encima sale fea. El servidor ya las
 * filtra; esto es el cinturón del tirante (app.js:359-370). */
const CAJONES = ['various artists', 'various', 'varios artistas', 'va',
                 'soundtrack', 'original soundtrack', 'unknown artist',
                 '[unknown artist]'];

export function util(fila) {
  if (!fila || typeof fila !== 'object') return false;
  if (!('artista' in fila)) return true;
  const n = (fila.artista || '').trim().toLowerCase();
  return n !== '' && !CAJONES.includes(n);
}

/** Lo que va a la derecha de cada fila, según el tipo de tarjeta. Pura. */
export function datoInspiracion(tipo, fila) {
  if (tipo === 'redescubre') {
    return plural('stats.redescubreExtra', fila.meses_sin, { plays: fmtNum(fila.plays) });
  }
  if (tipo === 'profundiza') return plural('stats.discosVirgenes', fila.sin_oir);
  if (tipo === 'puentes') return plural('stats.puentes', fila.puentes);
  if (tipo === 'loved_olvidados') return texto('stats.desdeFecha', { fecha: fmtDate(fila.ultima) });
  if (tipo === 'sobran') return plural('stats.sobranExtra', fila.saltos, { plays: fmtNum(fila.plays) });
  if (tipo === 'franjas') return G.fnum(fila.plays);
  if (tipo === 'one_hit') return `${fila.maximo}/${fila.total}`;
  if (tipo === 'apertura') return plural('stats.aperturaExtra', fila.artistas, { bits: fila.bits });
  if (tipo === 'raices') return '';
  if (tipo === 'estacional') return texto('stats.haceUnAnyo');
  return plural('stats.escuchas', fila.plays || 0);
}

/** Y lo que va a la izquierda: solo datos y separadores, nada que traducir. Pura. */
export function nombreInspiracion(tipo, fila) {
  if (tipo === 'profundiza') {
    const ejemplo = fila.ejemplos && fila.ejemplos.length ? ` → ${fila.ejemplos[0]}` : '';
    return `${fila.artista}${ejemplo}`;
  }
  if (tipo === 'puentes') return `${fila.artista} ← ${(fila.desde || []).join(', ')}`;
  if (tipo === 'franjas') {
    const estilo = fila.estilos && fila.estilos[0] ? ` · ${fila.estilos[0].genero}` : '';
    return `${fila.franja}${estilo}`;
  }
  if (tipo === 'one_hit') return `${fila.artista} = ${fila.titulo}`;
  if (tipo === 'fidelidad') return `${fila.artista} — ${fila.album}`;
  if (tipo === 'apertura') return String(fila.mes);
  if (tipo === 'raices') {
    return `${fila.clase || ''}: ${(fila.top || []).map((x) => x.clave).join(', ')}`;
  }
  if (tipo === 'estacional') {
    return (fila.hace_un_anyo || []).map((x) => x.artista).slice(0, 3).join(', ');
  }
  if (fila.titulo) return fila.artista ? `${fila.artista} — ${fila.titulo}` : fila.titulo;
  return String(fila.artista || '');
}

PINTORES.inspiracion = async () => {
  cargandoEn(['ls-inspiracion']);
  const cont = $id('ls-inspiracion');
  const tarjetas = await conDatos('inspiracion', {}, ['ls-inspiracion']);
  if (!cont) return;
  if (!tarjetas || !tarjetas.length) { vacio('ls-inspiracion'); return; }
  tandas.clear();
  const vivas = tarjetas.filter((t) => t.tipo !== 'error');
  cont.innerHTML = vivas.map((t, i) => {
    tandas.set(String(i), { tipo: t.tipo, todas: (t.datos || []).filter(util), pintadas: 0 });
    return `<article class="ls-insp" data-insp="${i}">
      <h4>${esc(t.titulo || '')}</h4>
      <p class="ls-parrafo">${esc(t.texto || '')}</p>
      <div class="ls-lista-caja"><ul class="ls-lista" id="ls-insp-${i}"></ul></div>
      <button class="ls-mas" data-insp-mas="${i}" hidden></button>
    </article>`;
  }).join('');
  for (const clave of tandas.keys()) tandaInspiracion(clave);
};

function tandaInspiracion(clave) {
  const t = tandas.get(clave);
  const lista = $id(`ls-insp-${clave}`);
  const boton = document.querySelector(`[data-insp-mas="${clave}"]`);
  if (!t || !lista) return;
  const { hasta, quedan } = tramoTanda(t.pintadas, t.todas.length);
  const filas = t.todas.slice(t.pintadas, hasta).map((fila) => (
    `<li><span>${esc(nombreInspiracion(t.tipo, fila))}</span>`
    + `<span class="ls-dato">${esc(datoInspiracion(t.tipo, fila))}</span></li>`
  )).join('');
  lista.insertAdjacentHTML('beforeend', filas);
  t.pintadas = hasta;
  if (!boton) return;
  boton.hidden = quedan === 0;
  boton.textContent = texto('stats.mostrarMas', {
    n: Math.min(TANDA_INSPIRACION, quedan),
    pintadas: fmtNum(t.pintadas), total: fmtNum(t.todas.length),
  });
}

// ------------------------------------------------------- panel de artista

/** La ficha de un artista: rótulos y huecos, que luego llena pintarArtista. Pura. */
export function cuerpoArtista(a) {
  const generos = (a.generos || []).join(' · ');
  return `<h3>${esc(a.nombre || '')}</h3>
  <p class="ls-generos">${esc(generos)}</p>
  <p class="ls-generos">${texto('stats.primeraEscucha', { fecha: fmtDate(a.primera) })}</p>
  <div class="ls-malla">
    ${tarjetaKpi('ls-a-plays', 'stats.kpiEscuchas', { clase: 't6' })}
    ${tarjetaKpi('ls-a-horas', 'stats.kpiHoras', { clase: 't6' })}
  </div>
  <h5>${texto('stats.porMeses')}</h5><div class="ls-viz" id="ls-a-meses"></div>
  <h5>${texto('stats.susTemas')}</h5><div class="ls-viz" id="ls-a-temas"></div>
  <h5>${texto('stats.susDiscos')}</h5><div class="ls-viz" id="ls-a-albumes"></div>
  <h5>${texto('stats.emparentados')}</h5>
  <p class="ls-generos">${esc((a.similares || []).join(' · ') || '—')}</p>`;
}

function pintarArtista(a) {
  ponerKpi('ls-a-plays', a.plays);
  ponerKpi('ls-a-horas', a.horas);
  if (a.por_mes && a.por_mes.length) {
    poner('ls-a-meses', G.linea(a.por_mes.map((f) => corto(f.mes)), [
      { nombre: texto('stats.kpiEscuchas'), color: G.ACENTO, valores: a.por_mes.map((f) => f.plays) },
    ], { alto: 150, id: 'ls-deg-artista' }));
  } else vacio('ls-a-meses');
  const temas = a.temas || [];
  if (temas.length) {
    poner('ls-a-temas', G.barras(filasTemasArtista(temas), {}));
  } else vacio('ls-a-temas');
  const albumes = a.albumes || [];
  if (albumes.length) {
    poner('ls-a-albumes', G.barras(filasAlbumesArtista(albumes), { unidad: '%' }));
  } else vacio('ls-a-albumes');
}

/* La ficha de un artista, en el modal de ui.js: Esc y el clic fuera ya los
 * resuelve openModal, y el botón de cerrar se engancha a su `close`. Los datos
 * llegan después de abrir, así que antes de escribirlos se comprueba que el
 * modal sigue ahí: puede haberse cerrado mientras volaba la petición. */
async function abrirArtista(nombre) {
  openModal(`<div class="ls-ficha" id="ls-ficha"><p class="ls-cargando">${texto('stats.cargando')}</p></div>
    <div class="modal-actions"><button class="btn" data-act="cerrar">${texto('stats.cerrar')}</button></div>`, {
    onOpen: (modal, close) => {
      modal.querySelector('[data-act=cerrar]').addEventListener('click', close);
    },
  });
  let a = null;
  try {
    a = await api.laudstats('artista', { nombre, periodo: 'all' });
  } catch (err) {
    if (err.status !== 404) toast(texto('stats.errorCarga', { error: err.message }), { error: true });
  }
  const caja = $id('ls-ficha');
  if (!caja) return;
  if (!a || a.error) {
    caja.innerHTML = `<p class="ls-vacio">${texto('stats.sinDatos')}</p>`;
    return;
  }
  caja.innerHTML = cuerpoArtista(a);
  pintarArtista(a);
}

// ------------------------------------------------------------- la barra

async function cargarEstadoBarra() {
  const selSeccion = $id('ls-f-seccion');
  if (!selSeccion) return;
  const e = await conDatos('estado', {}, []);
  if (!e) return;
  selSeccion.innerHTML = opcionesSeccion(e.secciones);
  selSeccion.value = estado.seccionPlex;
  const selCuenta = $id('ls-f-cuenta');
  if (selCuenta) {
    selCuenta.innerHTML = opcionesCuenta(e.cuentas);
    selCuenta.value = estado.cuenta;
  }
  const sync = (e.meta || {}).ultimo_sync;
  ponerTexto('ls-ultimo-sync', sync ? texto('stats.ultimoSync', { hora: hhmm(sync) }) : texto('stats.sinSincronizar'));
}

async function sincronizar(boton) {
  boton.disabled = true;
  boton.textContent = texto('stats.sincronizando');
  try {
    await api.laudstatsSync();
    cacheVistas.clear();
    await cargarEstadoBarra();
    pintarLaudstats(seccionActual, { forzar: true });
  } catch (err) {
    toast(texto('stats.errorSync', { error: err.message }), { error: true });
  } finally {
    boton.disabled = false;
    boton.textContent = texto('stats.sincronizar');
  }
}

// ------------------------------------------------------------- eventos

function marcarActiva(boton) {
  const grupo = boton.parentElement;
  if (!grupo) return;
  for (const b of grupo.children) b.classList.toggle('activa', b === boton);
}

function repintar() {
  pintarLaudstats(seccionActual, { forzar: true });
}

function alClic(e) {
  if (!e.target.closest || !e.target.closest('.ls')) return;
  const tabla = e.target.closest('.ls-btn-tabla');
  if (tabla) { alternarTabla(tabla.dataset.viz); return; }
  const periodo = e.target.closest('[data-periodo]');
  if (periodo) { estado.periodo = periodo.dataset.periodo; marcarActiva(periodo); repintar(); return; }
  const dim = e.target.closest('[data-dim]');
  if (dim) { estado.dimTop = dim.dataset.dim; marcarActiva(dim); repintar(); return; }
  const modo = e.target.closest('[data-modo]');
  if (modo) {
    estado.detalle.modo = modo.dataset.modo;
    estado.detalle.atras = 0;
    marcarActiva(modo);
    repintar();
    return;
  }
  const anyo = e.target.closest('[data-anyo]');
  if (anyo) { estado.anyo = Number(anyo.dataset.anyo); marcarActiva(anyo); repintar(); return; }
  const mas = e.target.closest('[data-insp-mas]');
  if (mas) { tandaInspiracion(mas.dataset.inspMas); return; }
  if (e.target.closest('#ls-sync')) { sincronizar(e.target.closest('#ls-sync')); return; }
  if (e.target.closest('#ls-det-atras')) { estado.detalle.atras += 1; repintar(); return; }
  if (e.target.closest('#ls-det-adelante')) {
    if (estado.detalle.atras > 0) { estado.detalle.atras -= 1; repintar(); }
    return;
  }
  if (e.target.closest('#ls-det-mas')) {
    cargarEscuchas(true);
    return;
  }
  // Las filas de un ranking de artistas abren su ficha. El nombre se lee del
  // propio texto de la fila: es el que puso G.barras, ya sin escapar.
  const fila = e.target.closest('.ls-viz[data-artistas="1"] .ls-ranking li');
  if (fila) {
    const nombre = fila.querySelector('.ls-nombre');
    if (nombre) abrirArtista(nombre.textContent);
  }
}

function alCambio(e) {
  if (!e.target.closest || !e.target.closest('.ls')) return;
  if (e.target.id === 'ls-f-seccion') { estado.seccionPlex = e.target.value; repintar(); return; }
  if (e.target.id === 'ls-f-cuenta') { estado.cuenta = e.target.value; repintar(); }
}

let enganchado = false;

/** Crea el estado local una vez y engancha los eventos (idempotente). */
export function montarLaudstats() {
  if (enganchado) return;
  enganchado = true;
  const raiz = document.getElementById('vista');
  if (!raiz) return;
  raiz.addEventListener('click', alClic);
  raiz.addEventListener('change', alCambio);
}

/* El armazón lo escribe main.js, y puede hacerlo dentro de
 * `startViewTransition`, que aplaza la escritura a otro turno. Por eso los
 * pintores no se lanzan hasta que el armazón de la sección está en el DOM: se
 * mira ahora y, si no está, en los tres fotogramas siguientes. */
function conArmazon(seccion, seguir, intentos = 3) {
  if (document.querySelector(`.ls[data-seccion="${seccion}"]`)) { seguir(); return; }
  if (intentos <= 0) return;
  requestAnimationFrame(() => conArmazon(seccion, seguir, intentos - 1));
}

/** Pinta la sección pedida con los filtros actuales. */
export function pintarLaudstats(seccion, { forzar = false } = {}) {
  const sec = normalizarSeccion(seccion);
  seccionActual = sec;
  const clave = claveFiltros(estado);
  conArmazon(sec, () => {
    const armazon = document.querySelector(`.ls[data-seccion="${sec}"]`);
    // La caché evita repetir peticiones al volver sobre la misma sección con
    // los mismos filtros; si el armazón es OTRO —cada navegación reescribe la
    // vista entera— hay que pintar aunque la clave coincida, o las tarjetas se
    // quedarían vacías.
    const yaPintada = armazon && armazon.dataset.pintada === '1';
    if (!forzar && yaPintada && cacheVistas.get(sec) === clave) return;
    cacheVistas.set(sec, clave);
    if (armazon) armazon.dataset.pintada = '1';
    abrirTurnoDatos();
    cargarEstadoBarra();
    PINTORES[sec]();
  });
}
