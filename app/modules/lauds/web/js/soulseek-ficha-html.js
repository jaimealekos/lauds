// Soulseek: las piezas puras de la ficha de un disco (#/descargar/disco/<rgmbid>).
// Todo el HTML de §F y la lógica de orden, elección y marcas; sin DOM ni store.js.
// Aspecto: soulseek-grafico.md §F, §5.4.

import { texto, plural } from './idiomas.js';
import { esc, fmtNum, fmtSize, fmtDur } from './fmt.js';
import { I } from './icons.js';
import { datosFuente, porqueMejor, textoConexion, lineaEstado, barraDe } from './soulseek-formato.js';
import { pistasEsperadas, tituloComparable, progresoBusqueda } from './soulseek-utiles.js';
import { htmlContenido } from './soulseek-carpeta.js';
import { partesRelativas } from './edicion-utiles.js';
import { unir } from './rutas.js';
import { href, rutaApi } from './direccion.js';

export const MS_SONDEO_BUSQUEDA = 700;
export const MS_ENTRE_ORDENES = 700;
export const VELOCIDAD_RAPIDA = 1024 * 1024;

const SEPARADOR = ' · ';
const PUNTO = '<span class="punto"></span>';
const INICIO_CIFRA = '\u0001';
const FIN_CIFRA = '\u0002';
const RX_CIFRA = /\u0001([^\u0002]*)\u0002/g;
const cifra = (valor) => `${INICIO_CIFRA}${valor}${FIN_CIFRA}`;
const htmlConCifras = (marcado) => esc(marcado).replace(RX_CIFRA, '<span class="num">$1</span>');

// ---------------------------------------------------------------- contexto

/* El JSON que la discografía guarda en sessionStorage: `{ak, mbid, nombre,
 * generos}`. Nunca lanza: lo ilegible es «no hay contexto». */
export function contextoDe(json) {
  try {
    const dato = JSON.parse(json);
    return dato && typeof dato === 'object' ? dato : null;
  } catch {
    return null;
  }
}

/* La duración total del tracklist en ms; 0 si a alguna pista le falta. */
export function duracionTotal(pistas) {
  const lista = pistas || [];
  if (lista.some((p) => !p.duracion)) return 0;
  return lista.reduce((suma, p) => suma + p.duracion, 0);
}

// ------------------------------------------------------------------- héroe

function hrefArtista(disco, ak) {
  return ak != null
    ? href(`#/descargar/artista/${esc(ak)}`)
    : href(`#/descargar/mb/${esc(encodeURIComponent(disco.mbidArtistaDisco || ''))}`);
}

/* §F.1: las migas y el hero de disco. `rotuloTipo` ya viene traducido. */
export function heroFicha(disco, { ak, rotuloTipo } = {}) {
  const href = hrefArtista(disco, ak);
  const n = (disco.pistas || []).length;
  const total = duracionTotal(disco.pistas);
  const meta = [
    `<a href="${href}">${esc(disco.artista)}</a>`,
    disco.anio > 0 ? `<span class="num">${esc(disco.anio)}</span>` : '',
    `<span class="num">${fmtNum(n)}</span> ${plural('soulseek.ficha.pistas', n)}`,
    total > 0 ? `<span class="num">${esc(fmtDur(total))}</span>` : '',
  ].filter(Boolean).join(PUNTO);
  return `<nav class="migas"><a class="miga" href="${href}">${esc(texto('soulseek.ficha.migaDisco', { artista: disco.artista }))}</a><span class="miga-sep">${I.chevR}</span><span class="miga actual">${esc(disco.titulo)}</span></nav>
  <div class="hero sk-ficha-hero">
    <img class="hero-arte" src="${rutaApi(`/musicbrainz/caratula/${esc(disco.rgmbid)}?t=500`)}" alt="">
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(texto('soulseek.ficha.tipo', { tipo: rotuloTipo || texto('soulseek.disco.album') }))}</span></div>
      <h1 class="hero-h1">${esc(disco.titulo)}</h1>
      <div class="hero-meta">${meta}</div>
    </div>
  </div>`;
}

// ---------------------------------------------------------- estado de búsqueda

function ocultasHtml(n) {
  const clave = n === 1 ? 'soulseek.busca.ocultas.uno' : 'soulseek.busca.ocultas.otros';
  const marcado = texto(clave, { n: cifra(fmtNum(n)) });
  return `<a class="ed-enlace" href="${href('#/config/modulos')}" title="${esc(texto('soulseek.busca.ocultasTitulo'))}">${htmlConCifras(marcado)}</a>`;
}

/* Las cifras de una búsqueda en curso: las comparten el HTML y la actualización
 * en el sitio, para que pinten exactamente lo mismo. `marcado` lleva las
 * marcas de cifra que `htmlConCifras` convierte en `.num`. */
export function cifrasEstadoBusqueda(busqueda, ahoraMs = Date.now()) {
  const respuestas = (busqueda && busqueda.respuestas) || 0;
  const clave = respuestas === 1 ? 'soulseek.busca.buscando.uno' : 'soulseek.busca.buscando.otros';
  const prog = progresoBusqueda(busqueda, ahoraMs);
  return {
    marcado: texto(clave, { n: cifra(fmtNum(respuestas)) }),
    quedan: prog.terminando ? texto('soulseek.busca.terminando') : texto('soulseek.busca.quedan', { s: fmtNum(prog.quedan) }),
    valuetext: prog.terminando ? texto('soulseek.busca.terminando') : plural('soulseek.busca.quedanLargo', prog.quedan, { s: fmtNum(prog.quedan) }),
    p: prog.p,
    ahora: Math.floor(prog.p / 10) * 10, // aria-valuenow de 10 en 10
  };
}

/* Una búsqueda en curso que se corta porque ya se encargó el trabajo: la copia
 * queda 'terminada' y conserva respuestas y fuentes. */
export function terminarBusqueda(busqueda) {
  if (!busqueda || busqueda.estado !== 'buscando') return busqueda;
  return { ...busqueda, estado: 'terminada' };
}

/* Pone al día, sin rehacer el punto ni la barra, la línea de una búsqueda que
 * sigue viva. Devuelve false si la línea no es la esperada (otro estado, aún
 * conectando o sin estructura), para que el llamador pinte con innerHTML. */
export function actualizarEstadoBusqueda(contenedor, busqueda, ahoraMs = Date.now()) {
  if (!contenedor || !busqueda || busqueda.estado !== 'buscando') return false;
  const linea = contenedor.querySelector('.sk-busca-estado.buscando');
  if (!linea) return false;
  const respuestas = linea.querySelector('.sk-busca-respuestas');
  const quedan = linea.querySelector('.sk-busca-quedan');
  const barra = linea.querySelector('.sk-barra');
  const relleno = barra && barra.querySelector('i');
  if (!respuestas || !quedan || !barra || !relleno) return false;
  const cifras = cifrasEstadoBusqueda(busqueda, ahoraMs);
  respuestas.innerHTML = htmlConCifras(cifras.marcado);
  quedan.textContent = cifras.quedan;
  barra.setAttribute('aria-valuenow', String(cifras.ahora));
  barra.setAttribute('aria-valuetext', cifras.valuetext);
  relleno.style.width = `${cifras.p}%`;
  if (busqueda.consulta) linea.setAttribute('title', texto('soulseek.busca.consulta', { q: busqueda.consulta }));
  else linea.removeAttribute('title');
  return true;
}

/* §K.3.1: la línea de estado de la búsqueda, con barra determinada (el
 * porcentaje del tiempo transcurrido, que da el servidor con `inicio` y
 * `duracion`). Con `conectando`, el POST aún está levantando la conexión. */
export function htmlEstadoBusqueda(busqueda, { conectando = false, ahoraMs = Date.now() } = {}) {
  const respuestas = (busqueda && busqueda.respuestas) || 0;
  const consulta = busqueda && busqueda.consulta
    ? ` title="${esc(texto('soulseek.busca.consulta', { q: busqueda.consulta }))}"`
    : '';
  if (busqueda && busqueda.estado === 'buscando') {
    if (conectando) {
      return `<div class="sk-busca-estado buscando"${consulta}><span class="sk-punto va" aria-hidden="true"></span><span>${esc(texto('soulseek.busca.conectando'))}</span><span class="sk-barra" role="progressbar" aria-label="${esc(texto('soulseek.busca.tiempo'))}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0"><i style="width:0%"></i></span></div>`;
    }
    const cifras = cifrasEstadoBusqueda(busqueda, ahoraMs);
    return `<div class="sk-busca-estado buscando"${consulta}><span class="sk-punto va" aria-hidden="true"></span><span class="sk-busca-respuestas">${htmlConCifras(cifras.marcado)}</span><span class="sk-busca-quedan num" aria-hidden="true">${esc(cifras.quedan)}</span><span class="sk-barra" role="progressbar" aria-label="${esc(texto('soulseek.busca.tiempo'))}" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${cifras.ahora}" aria-valuetext="${esc(cifras.valuetext)}"><i style="width:${cifras.p}%"></i></span></div>`;
  }
  const fuentes = (busqueda && busqueda.fuentes) || [];
  const marcado = texto('soulseek.busca.terminada', { r: cifra(fmtNum(respuestas)), f: cifra(fmtNum(fuentes.length)) });
  const ocultas = (busqueda && busqueda.ocultas) || 0;
  return `<div class="sk-busca-estado completa"${consulta}><span>${htmlConCifras(marcado)}${ocultas > 0 ? `${SEPARADOR}${ocultasHtml(ocultas)}` : ''}</span><span class="sk-barra hecha" aria-hidden="true"><i></i></span></div>`;
}

/* §F.2: sin conexión, en lugar de la línea. */
export function htmlSinConexion(estado) {
  const conexion = textoConexion(estado);
  const mensaje = esc(texto('soulseek.busca.sinConexion', { estado: conexion.texto }));
  const accion = conexion.conectar
    ? `<button class="btn" data-sk="conectar">${esc(texto('soulseek.conexion.conectar'))}</button>`
    : `<a class="ed-enlace" href="${href('#/config/modulos')}">${esc(texto('soulseek.busca.configuracion'))}</a>`;
  return `<div class="ed-error"><span>${mensaje}</span>${accion}</div>`;
}

// ------------------------------------------------------------------ fuentes

function avisosHtml(avisos) {
  return (avisos || [])
    .map((a) => `<span class="sk-aviso${a.mal ? ' mal' : ''}">${I.aviso}${esc(a.texto)}</span>`)
    .join('');
}

/* La etiqueta de «esta fuente falló o se canceló» (T72), discreta y en rojo. */
function estadoMala(mal) {
  if (mal === 'cancelado') return `<span class="sk-fuente-mal">${esc(texto('soulseek.fuente.cancelada'))}</span>`;
  if (mal === 'fallido') return `<span class="sk-fuente-mal">${esc(texto('soulseek.fuente.fallo'))}</span>`;
  return '';
}

/* §5.4: la fila de una fuente. `indice` es su puesto en la lista. Con `abierta`
 * va desplegada —`contenido` es su carpeta, ya armada— y con `mal`
 * ('cancelado'|'fallido') se marca la fuente que falló (T68, T72). */
export function htmlFuente(fuente, { indice, abierta = false, contenido = '', mal = null } = {}) {
  const d = datosFuente(fuente);
  const clasePistas = d.faltan ? 'incompleta' : (d.completa ? 'completa' : '');
  const pistas = d.faltan
    ? `<span class="sk-pistas incompleta" title="${esc(d.titulo)}"><b class="num">${esc(d.pistas)}</b><span class="sk-faltan" title="${esc(d.titulo)}">${esc(d.faltan)}</span></span>`
    : `<span class="sk-pistas${clasePistas ? ` ${clasePistas}` : ''}" title="${esc(d.titulo)}"><b class="num">${esc(d.pistas)}</b></span>`;
  const cola = d.libre
    ? `<span class="sk-libre">${I.rayo}${esc(d.cola)}</span>`
    : `<span class="sk-cola">${esc(d.cola)}</span>`;
  const pos = indice == null ? '' : ` data-indice="${esc(indice)}"`;
  const clases = `sk-fuente${mal ? ' mal' : ''}${abierta ? ' abierta' : ''}`;
  return `<li class="${clases}" data-id="${esc(fuente.id)}"${pos} aria-label="${esc(d.etiqueta)}" title="${esc(texto('soulseek.fuente.puntos', { n: fuente.puntos }))}">
    <button class="sk-fuente-chev" type="button" data-sk="ficha-abrir" aria-expanded="${abierta}" aria-label="${esc(texto('soulseek.fuente.verCarpeta', { usuario: fuente.usuario }))}">${I.chevR}</button>
    <span class="sk-calidad${d.flac ? ' flac' : ''}">${esc(d.calidad)}</span>
    ${pistas}
    <div class="sk-fuente-txt">
      <div class="sk-fuente-quien">${I.usuario}<span>${esc(fuente.usuario)}</span>${avisosHtml(d.avisos)}${estadoMala(mal)}</div>
      <div class="sk-ruta" title="${esc(fuente.carpeta)}"><bdi>${esc(fuente.carpeta)}</bdi></div>
    </div>
    <span class="sk-tam num">${esc(d.tamano)}</span>
    <span class="sk-vel"><span class="num">${esc(d.velocidad)}</span>${cola}</span>
    <button class="btn sk-bajar" aria-label="${esc(texto('soulseek.descargarDe', { usuario: fuente.usuario }))}">${I.descargar}<span>${esc(texto('soulseek.descargar'))}</span></button>
    ${abierta ? contenido : ''}
  </li>`;
}

// -------------------------------------------------------------- mejor opción

function filaFichero(f) {
  return `<li><span>${esc(f.nombre)}</span><span class="num">${esc(fmtSize(f.tamano))}</span><span class="num">${f.duracion ? esc(fmtDur(f.duracion)) : ''}</span></li>`;
}

function etiquetaFicheros(abiertos, n) {
  if (abiertos) return esc(texto('soulseek.mejor.ocultarFicheros'));
  if (n === 1) return esc(texto('soulseek.mejor.verFicheros.uno'));
  return htmlConCifras(texto('soulseek.mejor.verFicheros.otros', { n: cifra(fmtNum(n)) }));
}

/* §F.3: la tarjeta «Mejor opción». Sin fuente y buscando, esqueleto. */
export function htmlMejor(fuente, { buscando = false, ficherosAbiertos = false } = {}) {
  if (!fuente) {
    if (!buscando) return '';
    return `<section class="sk-mejor" aria-labelledby="sk-mejor-t">
      <header class="sk-mejor-cab"><h2 class="rotulo sk-mejor-rotulo" id="sk-mejor-t">${I.check}${esc(texto('soulseek.mejor.rotuloBuscando'))}</h2></header>
      <div class="sk-mejor-esqueleto" aria-hidden="true"><span></span><span></span><span></span></div>
      <p class="sk-mejor-buscando">${esc(texto('soulseek.mejor.buscandoCopia'))}</p>
      <div class="sk-mejor-pie"><button class="btn primary sk-descargar" disabled>${I.descargar}<span>${esc(texto('soulseek.descargar'))}</span></button></div>
    </section>`;
  }
  const d = datosFuente(fuente);
  const n = (fuente.ficheros || []).length;
  const cola = d.libre
    ? `<b class="sk-libre">${I.rayo}${esc(d.cola)}</b>`
    : `<b>${esc(d.cola)}</b>`;
  return `<section class="sk-mejor" aria-labelledby="sk-mejor-t">
    <header class="sk-mejor-cab">
      <h2 class="rotulo sk-mejor-rotulo" id="sk-mejor-t">${I.check}${esc(texto(buscando ? 'soulseek.mejor.rotuloBuscando' : 'soulseek.mejor.rotulo'))}</h2>
      <span class="sk-mejor-porque">${esc(porqueMejor(fuente))}</span>
    </header>
    <div class="sk-mejor-datos">
      <span class="sk-calidad${d.flac ? ' flac' : ''}">${esc(d.calidad)}</span>
      <span class="sk-dato"><b class="num">${esc(d.pistas)}</b><span>${esc(texto('soulseek.mejor.datoPistas'))}</span></span>
      <span class="sk-dato"><b class="num">${esc(d.tamano)}</b><span>${esc(texto('soulseek.mejor.datoTamano'))}</span></span>
      <span class="sk-dato"><b class="num">${esc(d.velocidad)}</b><span>${esc(texto('soulseek.mejor.datoVelocidad'))}</span></span>
      <span class="sk-dato">${cola}<span>${esc(texto('soulseek.mejor.datoCola'))}</span></span>
    </div>
    <div class="sk-mejor-quien">${I.usuario}<span>${esc(fuente.usuario)}</span><span class="sk-ruta"><bdi>${esc(fuente.carpeta)}</bdi></span></div>
    <div class="sk-avisos">${avisosHtml(d.avisos)}</div>
    <div class="sk-mejor-pie">
      <button class="btn primary sk-descargar">${I.descargar}<span>${esc(texto('soulseek.descargar'))}</span></button>
      <button class="ed-enlace" aria-expanded="${ficherosAbiertos}" aria-controls="sk-ficheros">${etiquetaFicheros(ficherosAbiertos, n)}</button>
    </div>
    <ul class="sk-ficheros" id="sk-ficheros"${ficherosAbiertos ? '' : ' hidden'}>${(fuente.ficheros || []).map(filaFichero).join('')}</ul>
    <p class="sk-mejor-cambio" hidden>${esc(texto('soulseek.mejor.cambio'))} · <button class="ed-enlace" data-sk="verla">${esc(texto('soulseek.mejor.verla'))}</button></p>
  </section>`;
}

/* §F.3: hay fuentes, pero ninguna pasa el umbral de recomendada. */
export function htmlNinguna() {
  return `<div class="ed-aviso oro">${I.aviso}<span>${esc(texto('soulseek.mejor.ninguna'))}</span></div>`;
}

// ---------------------------------------------------------- otras fuentes

function resumenOtras(n) {
  if (n === 1) return esc(texto('soulseek.otras.uno'));
  return htmlConCifras(texto('soulseek.otras.otros', { n: cifra(fmtNum(n)) }));
}

/* §F.5 (T72): las alternativas que se pintan, todas menos la mostrada, pero con
 * la fuente que falló incluida —aunque sea la mostrada— y al final, para no
 * repetirla sin saber cuál fue. */
export function alternativasFuentes(fuentes, mostrada, fallidaId = null) {
  const lista = fuentes || [];
  const otras = lista.filter((f) => f.id !== mostrada);
  if (fallidaId == null) return otras;
  const fallida = lista.find((f) => f.id === fallidaId);
  if (!fallida) return otras;
  return [...otras.filter((f) => f.id !== fallidaId), fallida];
}

/* §F.5: las demás fuentes, plegadas salvo que no haya «Mejor opción». Con
 * `abiertas`/`carpetas` cada fila puede ir desplegada —su carpeta entera, la
 * misma lista que la pestaña Buscar (T68)— y con `marcada` ({id, estado}) la
 * que falló o se canceló sale en rojo (T72). */
export function htmlOtras(fuentes, { abierta = false, abiertas = new Set(), carpetas = new Map(), trabajos = [], marcada = null } = {}) {
  if (!fuentes || !fuentes.length) return '';
  const filas = fuentes.map((f, i) => {
    const abiertaFila = abiertas.has(f.id);
    const contenido = abiertaFila
      ? htmlContenido(carpetas.get(f.id), { usuario: f.usuario, casadas: f.ficheros, trabajos })
      : '';
    const mal = marcada && marcada.id === f.id ? marcada.estado : null;
    return htmlFuente(f, { indice: i, abierta: abiertaFila, contenido, mal });
  }).join('');
  return `<details class="sk-otras"${abierta ? ' open' : ''}><summary><span>${resumenOtras(fuentes.length)}</span>${I.chevD}</summary><ol class="sk-fuentes">${filas}</ol></details>`;
}

// ----------------------------------------------------------- destino y nombre

function confianzaHtml(sugerencia) {
  const clase = (sugerencia && sugerencia.confianza) || 'baja';
  if (clase === 'alta') {
    return `<p class="sk-confianza alta">${I.check}${esc(texto('soulseek.destino.alta', { n: fmtNum(sugerencia.n), m: fmtNum(sugerencia.m) }))}</p>`;
  }
  if (clase === 'media') {
    const generos = (sugerencia.generos || []).join(', ');
    return `<p class="sk-confianza media">${I.aviso}${esc(texto('soulseek.destino.media', { generos }))}</p>`;
  }
  return `<p class="sk-confianza baja">${I.aviso}${esc(texto('soulseek.destino.baja'))}</p>`;
}

function chipsCarpeta(alternativas, destino) {
  const items = (alternativas || []).map((c) =>
    `<button class="sk-chip" aria-pressed="${c.ruta === destino}"><span>${esc(c.nombre)}</span><span class="num">${esc(fmtNum(c.n))}</span></button>`).join('');
  return `<div class="sk-chips" role="group" aria-label="${esc(texto('soulseek.destino.otrasCarpetas'))}">${items}</div>`;
}

function chipsNombre(nombres, nombre) {
  const items = (nombres || []).map((n) =>
    `<button class="sk-chip mono" aria-pressed="${n === nombre}"><span>${esc(n)}</span></button>`).join('');
  return `<div class="sk-chips" role="group" aria-label="${esc(texto('soulseek.destino.otrosNombres'))}">${items}</div>`;
}

/* §F.4: destino, confianza, chips y nombre editable. `error` es `{clave, datos}`.
 * `idCampo` distingue el campo de nombre cuando hay varios en la pantalla. */
export function htmlDestino({ destino, raices, sugerencia, nombre, nombres, error, idCampo = 'sk-nombre' } = {}) {
  const ruta = partesRelativas(destino || '', raices || []).join(' › ');
  const errorHtml = error
    ? `<div class="campo-error">${esc(texto(error.clave, error.datos))}</div>`
    : '<div class="campo-error" hidden></div>';
  return `<div class="sk-destino">
    <div class="sk-destino-fila">
      <span class="sk-destino-rot">${esc(texto('soulseek.destino.rotulo'))}</span>
      <span class="sk-destino-ruta">${I.carpeta}<bdi>${esc(ruta)}</bdi></span>
      <button class="ed-enlace" data-sk="elegir-destino">${esc(texto('soulseek.destino.cambiar'))}</button>
    </div>
    ${confianzaHtml(sugerencia)}
    ${chipsCarpeta(sugerencia && sugerencia.alternativas, destino)}
    <div class="field sk-nombre${error ? ' error' : ''}">
      <label for="${esc(idCampo)}">${esc(texto('soulseek.destino.nombre'))}</label>
      <input type="text" id="${esc(idCampo)}" spellcheck="false" value="${esc(nombre)}">
      ${chipsNombre(nombres, nombre)}
      ${errorHtml}
    </div>
  </div>`;
}

// -------------------------------------------------------------- lista pistas

/* §F.6: la lista de pistas aparte. `marcadas` es el Set de índices que faltan. */
export function htmlPistas(pistas, marcadas = new Set(), { plegada = false } = {}) {
  const lista = pistas || [];
  const etiqueta = esc(texto('soulseek.pistas.titulo'));
  if (!lista.length) {
    return `<aside class="sk-ficha-aparte" aria-label="${etiqueta}"><div class="nada sk-chica">${esc(texto('soulseek.pistas.sinTracklist'))}</div></aside>`;
  }
  const varios = new Set(lista.map((p) => p.disco)).size > 1;
  let cuerpo = `<h2 class="rotulo">${etiqueta}</h2>`;
  let abierta = false;
  let disco = null;
  for (const [i, p] of lista.entries()) {
    if (!abierta || (varios && p.disco !== disco)) {
      if (abierta) cuerpo += '</ol>';
      disco = p.disco;
      if (varios) cuerpo += `<div class="sk-pistas-disco rotulo">${esc(texto('soulseek.pistas.disco', { n: disco || 1 }))}</div>`;
      cuerpo += '<ol class="sk-pistas-lista">';
      abierta = true;
    }
    const falta = marcadas.has(i);
    const dur = p.duracion ? `<span class="d num">${esc(fmtDur(p.duracion))}</span>` : '';
    cuerpo += `<li${falta ? ' class="falta"' : ''}><span class="n num">${esc(p.numero)}</span><span class="t">${esc(p.titulo)}</span>${falta ? `<span class="sk-falta">${esc(texto('soulseek.pistas.falta'))}</span>` : ''}${dur}</li>`;
  }
  cuerpo += '</ol>';
  const contenido = plegada
    ? `<details><summary>${htmlConCifras(texto('soulseek.pistas.lista', { n: cifra(fmtNum(lista.length)) }))}</summary>${cuerpo}</details>`
    : cuerpo;
  return `<aside class="sk-ficha-aparte" aria-label="${etiqueta}">${contenido}</aside>`;
}

// ----------------------------------------------------------------- en marcha

function barraHtml(trabajo) {
  const b = barraDe(trabajo);
  const etiqueta = esc(trabajo.disco || '');
  if (b.tipo === 'progreso') {
    return `<div class="sk-barra" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${b.p}" aria-label="${etiqueta}"><i style="width:${b.p}%"></i></div>`;
  }
  if (b.tipo === 'llena') {
    return `<div class="sk-barra hecha" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="100" aria-label="${etiqueta}"><i style="width:100%"></i></div>`;
  }
  if (b.tipo === 'indeterminada') {
    return `<div class="sk-barra indeterminada" role="progressbar" aria-label="${etiqueta}"><i></i></div>`;
  }
  return `<div class="sk-barra vacia" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0" aria-label="${etiqueta}"><i></i></div>`;
}

/* §F.7: la tarjeta de §F.3 en su estado de progreso; activo, listo o fallido. */
export function htmlEnMarcha(trabajo, { raices = [], corto = false } = {}) {
  const estado = lineaEstado(trabajo, { raices, corto });
  const usuario = (trabajo.fuente && trabajo.fuente.usuario) || '';
  const desde = usuario ? `<span class="sk-mejor-porque">${esc(texto('soulseek.marcha.desde', { usuario }))}</span>` : '';
  if (trabajo.estado === 'listo') {
    const clave = trabajo.claveDisco;
    const reproducir = clave
      ? `<button class="btn primary" data-play="album:${esc(clave)}">${I.play}<span>${esc(texto('soulseek.trabajo.reproducir'))}</span></button>`
      : `<button class="btn primary" disabled title="${esc(texto('soulseek.trabajo.sinPlex'))}">${I.play}<span>${esc(texto('soulseek.trabajo.reproducir'))}</span></button>`;
    const ruta = trabajo.rutaFinal || unir(trabajo.destino || '/', trabajo.nombreCarpeta);
    const ir = clave ? `<a class="btn" href="${href(`#/album/${esc(clave)}`)}">${esc(texto('soulseek.ficha.irDisco'))}</a>` : '';
    return `<section class="sk-mejor en-marcha listo">
      <header class="sk-mejor-cab"><h2 class="rotulo sk-mejor-rotulo">${I.check}${esc(texto('soulseek.marcha.listo'))}</h2>${desde}</header>
      <p class="sk-trabajo-estado">${esc(texto('soulseek.marcha.en', { ruta: partesRelativas(ruta, raices).join(' › ') }))}</p>
      <div class="sk-mejor-pie">${reproducir}${ir}</div>
    </section>`;
  }
  if (trabajo.estado === 'fallido') {
    return `<section class="sk-mejor en-marcha fallido">
      <header class="sk-mejor-cab"><h2 class="rotulo sk-mejor-rotulo">${I.x}${esc(texto('soulseek.marcha.fallo'))}</h2>${desde}</header>
      <p class="sk-trabajo-estado">${esc(trabajo.error || '')}</p>
      <div class="sk-mejor-pie"><button class="btn" data-sk="reintentar">${I.refrescar}<span>${esc(texto('soulseek.trabajo.reintentar'))}</span></button></div>
    </section>`;
  }
  if (trabajo.estado === 'cancelado') {
    return `<section class="sk-mejor en-marcha cancelado">
      <header class="sk-mejor-cab"><h2 class="rotulo sk-mejor-rotulo">${I.x}${esc(texto('soulseek.marcha.cancelada'))}</h2>${desde}</header>
      <div class="sk-mejor-pie"><button class="btn" data-sk="reintentar">${I.refrescar}<span>${esc(texto('soulseek.trabajo.reintentar'))}</span></button></div>
    </section>`;
  }
  return `<section class="sk-mejor en-marcha">
    <header class="sk-mejor-cab"><h2 class="rotulo sk-mejor-rotulo">${I.descargar}${esc(texto('soulseek.marcha.rotulo'))}</h2>${desde}</header>
    <p class="sk-trabajo-estado">${estado.html}</p>
    ${barraHtml(trabajo)}
    <div class="sk-mejor-pie"><a class="btn" href="${href('#/descargas/transferencias')}">${esc(texto('soulseek.marcha.verDescargas'))}</a><button class="ed-enlace" data-sk="descarga-cancelar">${esc(texto('soulseek.marcha.cancelar'))}</button></div>
  </section>`;
}

// ----------------------------------------------------------- sin resultados

/* §F.8: búsqueda terminada sin fuentes: no hay tarjeta; el hueco de la mejor
 * opción enseña este aviso. */
export function htmlSinFuentes() {
  return `<div class="nada"><p>${esc(texto('soulseek.sin.sinFuentes'))}</p></div>`;
}

// ------------------------------------------------- orden, elección y marcas

/* Los índices de `pistas` cuyo título casa con lo que le falta a la fuente. */
export function marcasFalta(pistas, fuente) {
  const faltan = new Set(((fuente && fuente.faltan) || []).map(tituloComparable));
  const marcas = new Set();
  (pistas || []).forEach((p, i) => {
    if (faltan.has(tituloComparable(p.titulo))) marcas.add(i);
  });
  return marcas;
}

/* El orden en que pintar las fuentes: sin congelar, el del servidor; congelada,
 * las que ya estaban en su sitio y las nuevas al final. */
export function ordenFuentes(previo, fuentes, congelada) {
  const ids = (fuentes || []).map((f) => f.id);
  if (!congelada) return ids;
  const presentes = new Set(ids);
  const orden = (previo || []).filter((id) => presentes.has(id));
  const conocidos = new Set(orden);
  for (const id of ids) {
    if (!conocidos.has(id)) {
      orden.push(id);
      conocidos.add(id);
    }
  }
  return orden;
}

/* La fuente que se enseña: sin tocar, la recomendada; tocada, se respeta la que
 * había y se avisa con `cambio` si aparece otra mejor. */
export function elegirMostrada({ mostrada, busqueda, tocada }) {
  const fuentes = (busqueda && busqueda.fuentes) || [];
  const recomendada = fuentes.find((f) => f.recomendada);
  if (tocada) {
    return {
      id: mostrada != null ? mostrada : (recomendada ? recomendada.id : null),
      cambio: !!recomendada && recomendada.id !== mostrada,
    };
  }
  return { id: recomendada ? recomendada.id : null, cambio: false };
}

// --------------------------------------------------------------- peticiones

export function peticionBusqueda(disco) {
  const peticion = {
    artista: disco.artista,
    disco: disco.titulo,
    rgmbid: disco.rgmbid,
    pistas: pistasEsperadas(disco),
  };
  if (disco.anio > 0) peticion.anio = disco.anio;
  return peticion;
}

function caratulaDe(disco) {
  return disco && disco.rgmbid ? rutaApi(`/musicbrainz/caratula/${encodeURIComponent(disco.rgmbid)}`) : '';
}

export function peticionTrabajo({ busquedaId, fuente, disco, destino, nombreCarpeta }) {
  return {
    busqueda: busquedaId,
    fuente: fuente.id,
    artista: disco.artista,
    disco: disco.titulo,
    anio: disco.anio,
    rgmbid: disco.rgmbid,
    caratula: caratulaDe(disco),
    destino,
    nombreCarpeta,
  };
}
