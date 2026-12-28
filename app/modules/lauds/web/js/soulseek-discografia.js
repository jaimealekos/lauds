// Soulseek: buscar un artista nuevo en MusicBrainz (#/descargar/nuevo) y ver su
// discografía con lo que ya tienes marcado (#/descargar/artista/<plexKey> y
// #/descargar/mb/<mbid>). Las funciones puras devuelven HTML y se prueban en
// Node; la parte DOM (búsqueda al teclear, filtro, teclado, insignias en vivo)
// cuelga de #vista-in con oyentes delegados, montados una sola vez.
// Aspecto: soulseek-grafico.md.

import { mbApi, urlCaratulaMb } from './edicion-api.js';
import { estadoDeDiscos, agruparDiscografia, resumenDiscografia, subtipoDe } from './soulseek-utiles.js';
import { insigniaHtml } from './soulseek-formato.js';
import { soulseekAhora } from './soulseek-estado.js';
import { iniciales, matiz } from './radio-monograma.js';
import { placaHtml } from './views.js';
import { state, albumsOf } from './store.js';
import { imgUrl } from './api.js';
import { texto, plural } from './idiomas.js';
import { esc, fmtNum, norm } from './fmt.js';
import { I } from './icons.js';
import { hashActual, href } from './direccion.js';

export const ESPERA_TECLEO = 400;         // ms tras la última tecla
export const MIN_LETRAS = 2;
export const PUNTOS_PROBABLE = 60;        // por debajo, plegados en «menos probables»
export const MS_LENTO = 4000;
export const N_ESQUELETO = 12;

const MAX_SIN_PROBABLES = 5;              // si ninguno llega a PUNTOS_PROBABLE, los primeros salen igual
const INTENTOS_RAIZ = 40;                 // esperas a que la vista nueva llegue al DOM
const MS_RAIZ = 30;
const CLAVE_CONSULTA = 'lauds.sk.q';
const CLAVE_FILTRO = 'lauds.sk.soloFaltan';
const PREFIJO_MBID = 'lauds.sk.mbid.';
const PREFIJO_ORIGEN = 'lauds.sk.de.';
const LARGO_TITULO = 26;
const SEPARADOR = ' · ';
const PUNTO = '<span class="punto"></span>';
const TIPOS_ARTISTA = {
  Person: 'persona', Group: 'grupo', Orchestra: 'orquesta', Choir: 'coro', Character: 'personaje',
};
const RX_RUTA = /^(artista|mb|disco)\/([^/]+)$/;

// ------------------------------------------------------------------ rutas

/* 'nuevo' → {tipo:'nuevo'}; 'artista/12' → {tipo:'artista', id:'12'}; igual con
 * 'mb/<mbid>' y 'disco/<rgmbid>'; cualquier otra cosa → null. */
export function rutaDescargar(resto) {
  if (resto === 'nuevo') return { tipo: 'nuevo' };
  const m = RX_RUTA.exec(resto || '');
  if (!m) return null;
  try {
    return { tipo: m[1], id: decodeURIComponent(m[2]) };
  } catch {
    return null;
  }
}

// ---------------------------------------------------------------- botones

export function botonDiscografia(ak) {
  return `<a class="accion" href="${href(`#/descargar/artista/${esc(ak)}`)}" data-discografia>${I.discos}<span>${texto('soulseek.entrar.discografia')}</span></a>`;
}

export function botonAnadirArtista() {
  return `<a class="accion sk-hero-accion" href="${href('#/descargar/nuevo')}">${I.mas}<span>${texto('soulseek.entrar.anadirArtista')}</span></a>`;
}

// ------------------------------------------------------ artistas de MusicBrainz

/* «Grupo · GB · 1965–2014»: tipo, país y años; lo que falta se omite sin dejar
 * separadores sueltos. */
export function lineaArtistaMb(a) {
  const partes = [];
  if (a.tipo) partes.push(texto(`soulseek.nuevo.${TIPOS_ARTISTA[a.tipo] || 'otro'}`));
  if (a.pais) partes.push(a.pais);
  const desde = String(a.inicio || '').slice(0, 4);
  const hasta = String(a.fin || '').slice(0, 4);
  if (desde) partes.push(texto(hasta ? 'soulseek.nuevo.anios' : 'soulseek.nuevo.desde', { desde, hasta }));
  return partes.join(SEPARADOR);
}

/* El artista del índice con el mismo nombre normalizado, o null. */
export function enBibliotecaDe(a, artistas) {
  const nombre = norm(a.nombre);
  const hallado = nombre && artistas.find((ar) => norm(ar.t) === nombre);
  return hallado ? { ak: hallado.k } : null;
}

function insigniaYaTengo() {
  const completo = texto('soulseek.insignia.yaTengo');
  return `<span class="sk-insignia tengo" aria-label="${esc(completo)}">${I.check}<span class="largo">${esc(completo)}</span></span>`;
}

export function filaArtista(a, enBiblioteca) {
  const destino = enBiblioteca ? href(`#/descargar/artista/${esc(enBiblioteca.ak)}`) : href(`#/descargar/mb/${esc(encodeURIComponent(a.mbid))}`);
  const desamb = a.desambiguacion ? `<span class="sk-artista-desamb">${esc(a.desambiguacion)}</span>` : '';
  const linea = lineaArtistaMb(a);
  return `<li><a class="sk-artista" href="${destino}" data-sk-mbid="${esc(a.mbid)}">
    <span class="sk-artista-ini" style="--mono-h: ${matiz(a.nombre)}" aria-hidden="true">${esc(iniciales(a.nombre))}</span>
    <span class="sk-artista-txt">
      <span class="sk-artista-n">${esc(a.nombre)}${desamb}</span>
      ${linea ? `<span class="sk-artista-s">${esc(linea)}</span>` : ''}
    </span>
    ${enBiblioteca ? insigniaYaTengo() : '<span></span>'}
    <span class="sk-artista-ir">${I.chevR}</span>
  </a></li>`;
}

function listaDeFilas(artistas, buscarEnBiblioteca, conEtiqueta) {
  const etiqueta = conEtiqueta ? ` aria-label="${esc(texto('soulseek.nuevo.lista'))}"` : '';
  return `<ul class="sk-artistas"${etiqueta}>${artistas.map((a) => filaArtista(a, buscarEnBiblioteca(a))).join('')}</ul>`;
}

/* Los probables a la vista y el resto en un <details>; si ninguno llega al
 * umbral, los primeros salen igual fuera para no dejar la lista vacía. */
export function listaArtistas(artistas, buscarEnBiblioteca) {
  let probables = artistas.filter((a) => a.puntos >= PUNTOS_PROBABLE);
  let menos = artistas.filter((a) => a.puntos < PUNTOS_PROBABLE);
  if (!probables.length) {
    probables = menos.slice(0, MAX_SIN_PROBABLES);
    menos = menos.slice(MAX_SIN_PROBABLES);
  }
  const plegados = menos.length
    ? `<details class="sk-artistas-mas"><summary>${esc(plural('soulseek.nuevo.menos', menos.length))}</summary>${listaDeFilas(menos, buscarEnBiblioteca, false)}</details>`
    : '';
  return listaDeFilas(probables, buscarEnBiblioteca, true) + plegados;
}

// -------------------------------------------------------------- discografía

/* Los discos cuyo título o año contienen lo tecleado, sin distinguir
 * mayúsculas ni tildes (`norm`). Sin consulta (o solo espacios) devuelve la
 * misma lista. El año 0 es «no se sabe» y no casa con nada. */
export function filtrarDiscos(discos, consulta) {
  const q = norm(consulta).trim();
  if (!q) return discos;
  return discos.filter((d) => norm(d.titulo).includes(q) || (d.anio > 0 && String(d.anio).includes(q)));
}

function subtituloDisco(disco) {
  const partes = [];
  if (disco.anio > 0) partes.push(`<span class="num">${esc(disco.anio)}</span>`);
  const subtipo = subtipoDe(disco);
  if (subtipo) partes.push(esc(texto(`soulseek.${subtipo}`)));
  return partes.join(SEPARADOR);
}

/* La tarjeta de un disco de MusicBrainz; `estado` es el de estadoDeDiscos. */
export function tarjetaDiscoMb(disco, estado) {
  const tengo = !!estado && estado.tipo === 'tengo';
  const destino = tengo ? href(`#/album/${esc(estado.clave)}`) : href(`#/descargar/disco/${esc(encodeURIComponent(disco.rgmbid))}`);
  const sub = subtituloDisco(disco);
  return `<a class="tarjeta sk-disco${tengo ? ' tengo' : ''}" href="${destino}" data-rgmbid="${esc(disco.rgmbid)}">
    <div class="tarjeta-arte">
      <img loading="lazy" decoding="async" alt="" src="${esc(urlCaratulaMb(disco.rgmbid, 500))}">
      ${insigniaHtml(estado)}
    </div>
    <div class="tarjeta-t">${esc(disco.titulo)}</div>
    ${sub ? `<div class="tarjeta-s">${sub}</div>` : ''}
  </a>`;
}

function metaDiscografia(resumen) {
  if (!resumen) return '';
  const partes = [
    `<span class="num">${fmtNum(resumen.total)}</span> ${plural('soulseek.disco.enMb', resumen.total)}`,
    `<span class="num">${fmtNum(resumen.tienes)}</span> ${texto('soulseek.disco.tienes')}`,
  ];
  if (resumen.faltan > 0) {
    partes.push(`<b class="sk-faltan-n"><span class="num">${fmtNum(resumen.faltan)}</span> ${plural('soulseek.disco.faltan', resumen.faltan)}</b>`);
  }
  return partes.join(PUNTO);
}

/* Cabecera del artista; `img` es la URL ya compuesta ('' si no hay) y, sin ella,
 * salen las iniciales. `resumen` es null mientras se carga. */
export function heroDiscografia({ nombre, img, iniciales: letras, matiz: tono, resumen }) {
  const arte = img
    ? `<img class="hero-arte redonda" src="${esc(img)}" alt="">`
    : `<div class="hero-arte redonda"><span class="sk-artista-ini" style="--mono-h: ${esc(tono)}" aria-hidden="true">${esc(letras)}</span></div>`;
  const largo = (nombre || '').length > LARGO_TITULO;
  return `<div class="hero">
    ${arte}
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${texto('soulseek.disco.rotulo')}</span></div>
      <h1 class="hero-h1${largo ? ' largo' : ''}">${esc(nombre)}</h1>
      <div class="hero-meta">${metaDiscografia(resumen)}</div>
    </div>
  </div>`;
}

function nadaHtml(icono, mensaje, extra = '', clase = '') {
  return `<div class="nada${clase ? ` ${clase}` : ''}">${icono}<div>${esc(mensaje)}</div>${extra}</div>`;
}

function seccionGrupo({ grupo, discos }, estados) {
  return `<section class="seccion sk-grupo">
    <div class="seccion-cab"><h2 class="seccion-h2">${texto(`soulseek.disco.${grupo}`)}</h2><span class="sk-grupo-n num">${fmtNum(discos.length)}</span></div>
    <div class="rejilla">${discos.map((d) => tarjetaDiscoMb(d, estados.get(d.rgmbid) || null)).join('')}</div>
  </section>`;
}

/* Las secciones por tipo. Sin grupos hay dos casos: con el filtro puesto lo
 * tienes todo (quien llama apaga el filtro si MusicBrainz no tiene discos) y
 * sin él no hay discos. `estados` es el Map de estadoDeDiscos. */
export function cuerpoDiscografia(grupos, { soloFaltan, nombre, estados = new Map() }) {
  if (grupos.length) return grupos.map((g) => seccionGrupo(g, estados)).join('');
  if (!soloFaltan) return nadaHtml(I.discos, texto('soulseek.disco.vacio', { artista: nombre }));
  const boton = `<button class="accion" data-sk="ver-todos">${esc(texto('soulseek.disco.verTodos'))}</button>`;
  return nadaHtml(I.check, texto('soulseek.disco.completo', { artista: nombre }), boton, 'completo');
}

// ------------------------------------------------------------ piezas de vista

function barraHtml({ ctx, soloFaltan }) {
  const verArtista = ctx.ak
    ? `<a class="accion" href="${href(`#/artista/${esc(ctx.ak)}`)}">${I.usuario}<span>${texto('soulseek.disco.verArtista')}</span></a>`
    : '';
  const mb = esc(texto('soulseek.disco.verMb'));
  return `<div class="acciones sk-disco-barra">
    <button class="accion${soloFaltan ? ' on' : ''}" data-sk="faltan" aria-pressed="${soloFaltan}" title="${esc(texto('soulseek.disco.soloFaltanTitulo'))}">${I.filtro}<span>${texto('soulseek.disco.soloFaltan')}</span></button>
    ${verArtista}
    <a class="accion icono" href="https://musicbrainz.org/artist/${esc(ctx.mbid)}" target="_blank" rel="noopener noreferrer" aria-label="${mb}" title="${mb}">${I.enlace}</a>
  </div>`;
}

/* La caja de filtro, pegajosa arriba de la lista. No se vuelve a pintar al
 * teclear (solo el cuerpo y el contador), para no perder el foco. */
function cajaFiltroHtml(consulta) {
  const etiqueta = esc(texto('soulseek.disco.filtro'));
  return `<div class="sk-buscar sk-filtro" role="search">
    ${I.buscar}
    <input type="search" id="sk-disco-q" placeholder="${etiqueta}" aria-label="${etiqueta}" autocomplete="off" spellcheck="false" value="${esc(consulta)}">
  </div>
  <div class="sk-filtro-cuenta" aria-live="polite"></div>`;
}

function botonLimpiar() {
  return `<button class="accion" data-sk="limpiar">${esc(texto('soulseek.disco.limpiar'))}</button>`;
}

function esqueletoHtml() {
  const tarjeta = '<div class="tarjeta sk-esqueleto" aria-hidden="true"><div class="tarjeta-arte"></div><div class="tarjeta-t"></div><div class="tarjeta-s"></div></div>';
  return `<div class="cargando sk-cargando"><span class="giro"></span><span class="sk-cargando-t"><span>${texto('soulseek.disco.cargando')}</span><span class="sk-lento" hidden>${texto('soulseek.disco.lento')}</span></span></div>
    <div class="rejilla">${tarjeta.repeat(N_ESQUELETO)}</div>`;
}

function botonReintentar(marca) {
  return `<button class="btn" data-sk="${marca}">${I.refrescar}<span>${texto('soulseek.reintentar')}</span></button>`;
}

function cualHtml(nombre, candidatos, ak) {
  return `<h2 class="seccion-h2">${esc(texto('soulseek.disco.cual', { artista: nombre }))}</h2>${listaDeFilas(candidatos, () => ({ ak }), false)}`;
}

// ------------------------------------------------------------------ DOM: base

let turnoVista = 0;       // cambia en cada entrada a una vista de #/descargar
let turnoBusqueda = 0;    // solo cuenta la respuesta de la última consulta
let esperaTecla = null;
let temporizadorLento = null;
let vista = null;         // la discografía abierta: { turno, ctx, discos, estados, soloFaltan, firma }
let montado = false;

const entorno = () => document.getElementById('vista-in');
const raizDe = (turno) => document.querySelector(`.sk-vista[data-sk-turno="${turno}"]`);

function leer(almacen, clave) {
  try {
    return almacen.getItem(clave);
  } catch {
    return null;
  }
}

function guardar(almacen, clave, valor) {
  try {
    almacen.setItem(clave, valor);
  } catch (error) {
    console.warn(error);
  }
}

async function esperarRaiz(turno) {
  for (let i = 0; i < INTENTOS_RAIZ; i += 1) {
    const raiz = raizDe(turno);
    if (raiz) return raiz;
    if (turno !== turnoVista) return null;
    await new Promise((resolver) => setTimeout(resolver, MS_RAIZ));
  }
  return null;
}

export async function verDescargar(ruta, pintar) {
  montarEventos();
  turnoVista += 1;
  vista = null;
  clearTimeout(esperaTecla);
  clearTimeout(temporizadorLento);
  if (ruta.tipo === 'nuevo') await verNuevo(turnoVista, pintar);
  else await verDiscografia(ruta, turnoVista, pintar);
}

// ------------------------------------------------------------ DOM: artista nuevo

function nuevoHtml(turno, consulta) {
  return `<div class="sk-vista" data-sk-turno="${turno}">
    <div class="hero sk-nuevo-hero">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('soulseek.nuevo.tipo')}</span></div>
        <h1 class="hero-h1">${texto('soulseek.nuevo.titulo')}</h1>
        <div class="hero-meta">${texto('soulseek.nuevo.meta')}</div>
      </div>
    </div>
    <form class="sk-buscar" role="search">${I.buscar}<input type="search" id="sk-artista-q" placeholder="${esc(texto('soulseek.nuevo.placeholder'))}" aria-label="${esc(texto('soulseek.nuevo.placeholder'))}" autocomplete="off" spellcheck="false" enterkeyhint="search" value="${esc(consulta)}"><span class="giro" hidden></span></form>
    <div id="sk-resultados" aria-live="polite" aria-busy="false">${reposoHtml()}</div>
  </div>`;
}

const reposoHtml = () => nadaHtml(I.discos, texto('soulseek.nuevo.reposo'), '', 'sk-chica');

function errorBusquedaHtml(error) {
  return nadaHtml(I.x, texto('soulseek.nuevo.error', { error: error.message }), botonReintentar('reintentar-busqueda'));
}

function vacioBusquedaHtml(q) {
  const ayuda = `<div>${esc(texto('soulseek.nuevo.vacioAyuda'))}</div>`;
  return nadaHtml(I.buscar, texto('soulseek.nuevo.vacio', { q }), ayuda);
}

function marcarCargando(raiz, cargando) {
  raiz.querySelector('.sk-buscar .giro').hidden = !cargando;
  raiz.querySelector('#sk-resultados').setAttribute('aria-busy', String(cargando));
}

async function buscarArtistas(raiz, consulta) {
  const q = consulta.trim();
  const resultados = raiz.querySelector('#sk-resultados');
  guardar(sessionStorage, CLAVE_CONSULTA, consulta);
  const mio = ++turnoBusqueda;
  if ([...q].length < MIN_LETRAS) {
    marcarCargando(raiz, false);
    resultados.innerHTML = reposoHtml();
    return;
  }
  marcarCargando(raiz, true);
  let html;
  try {
    const artistas = await mbApi.artistas(q);
    html = artistas.length ? listaArtistas(artistas, (a) => enBibliotecaDe(a, state.artists)) : vacioBusquedaHtml(q);
  } catch (error) {
    html = errorBusquedaHtml(error);
  }
  if (mio !== turnoBusqueda || !raiz.isConnected) return;
  marcarCargando(raiz, false);
  resultados.innerHTML = html;
}

async function verNuevo(turno, pintar) {
  const consulta = leer(sessionStorage, CLAVE_CONSULTA) || '';
  pintar(nuevoHtml(turno, consulta));
  const raiz = await esperarRaiz(turno);
  if (!raiz) return;
  raiz.querySelector('#sk-artista-q').focus();
  if (consulta.trim()) await buscarArtistas(raiz, consulta);
}

function alTeclear(campo) {
  const raiz = campo.closest('.sk-vista');
  clearTimeout(esperaTecla);
  esperaTecla = setTimeout(() => {
    if (raiz.isConnected) buscarArtistas(raiz, campo.value);
  }, ESPERA_TECLEO);
}

/* El filtro de la discografía es local: no hay espera ni petición, cada tecla
 * vuelve a pintar el cuerpo y el contador. */
function alTeclearFiltro(campo) {
  const raiz = campo.closest('.sk-vista');
  if (!raiz || !vista) return;
  vista = { ...vista, consulta: campo.value };
  pintarCuerpo(raiz);
}

function filasVisibles(raiz) {
  return [...raiz.querySelectorAll('.sk-artista')].filter((fila) => !fila.closest('details:not([open])'));
}

function alPulsarTecla(e) {
  const raiz = e.target.closest('.sk-vista');
  if (!raiz) return;
  if (e.target.id === 'sk-artista-q') {
    if (e.key === 'Escape' && e.target.value) {
      e.target.value = '';
      clearTimeout(esperaTecla);
      buscarArtistas(raiz, '');
    } else if (e.key === 'ArrowDown') {
      const primera = filasVisibles(raiz)[0];
      if (primera) { e.preventDefault(); primera.focus(); }
    }
    return;
  }
  if (e.target.id === 'sk-disco-q') {
    /* Escape vacía la caja; si ya está vacía no hace nada (y el Escape
     * general sigue cerrando lo que toque). */
    if (e.key === 'Escape' && e.target.value) {
      limpiarFiltro(raiz);
      e.preventDefault();
      e.stopPropagation();
    }
    return;
  }
  const fila = e.target.closest('.sk-artista');
  if (!fila || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return;
  const filas = filasVisibles(raiz);
  const destino = filas[filas.indexOf(fila) + (e.key === 'ArrowDown' ? 1 : -1)];
  e.preventDefault();
  if (destino) destino.focus();
  else if (e.key === 'ArrowUp') raiz.querySelector('#sk-artista-q')?.focus();
}

// ------------------------------------------------------- DOM: discografía

const albumesDe = (ak) => (ak ? albumsOf(ak) : []);

function calcularEstados(discos, ak) {
  const { trabajos } = soulseekAhora();
  return estadoDeDiscos(discos, albumesDe(ak), trabajos);
}

/* Huella de los estados: si no cambia, no hay nada que repintar. */
function firmaDe(estados) {
  return [...estados].map(([id, e]) => `${id}:${e ? `${e.tipo}${e.p ?? ''}${e.clave ?? ''}` : ''}`).join('|');
}

function heroDeContexto(ctx, resumen) {
  const img = ctx.img ? imgUrl(ctx.img, 500) : '';
  return heroDiscografia({ nombre: ctx.nombre, img, iniciales: iniciales(ctx.nombre), matiz: matiz(ctx.nombre), resumen });
}

function pintarCuerpo(raiz) {
  const { discos, estados, soloFaltan, ctx, consulta } = vista;
  const filtrados = filtrarDiscos(discos, consulta);
  const grupos = agruparDiscografia(filtrados, estados, { soloFaltan });
  const visible = grupos.reduce((n, g) => n + g.discos.length, 0);
  const cuerpo = (!filtrados.length && norm(consulta).trim())
    ? nadaHtml(I.buscar, texto('soulseek.disco.sinResultados', { q: consulta.trim() }), botonLimpiar())
    : cuerpoDiscografia(grupos, { soloFaltan: soloFaltan && discos.length > 0, nombre: ctx.nombre, estados });
  raiz.querySelector('.sk-cuerpo').innerHTML = cuerpo;
  const cuenta = raiz.querySelector('.sk-filtro-cuenta');
  if (cuenta) cuenta.textContent = texto('soulseek.disco.cuenta', { n: visible, m: discos.length });
}

function pintarDiscografia(raiz) {
  const { ctx, discos, estados, soloFaltan, consulta } = vista;
  raiz.querySelector('.sk-hero-sitio').innerHTML = heroDeContexto(ctx, resumenDiscografia(discos, estados));
  raiz.querySelector('.sk-barra-sitio').innerHTML = barraHtml({ ctx, soloFaltan });
  raiz.querySelector('.sk-filtro-sitio').innerHTML = cajaFiltroHtml(consulta);
  pintarCuerpo(raiz);
}

function esqueletoDeVista(turno, ctx) {
  const hero = ctx.nombre ? heroDeContexto(ctx, null) : '';
  return `<div class="sk-vista" data-sk-turno="${turno}">
    <div class="sk-hero-sitio">${hero}</div>
    <div class="sk-barra-sitio"></div>
    <div class="sk-filtro-sitio"></div>
    <div class="sk-cuerpo">${esqueletoHtml()}</div>
  </div>`;
}

function contextoDe(ruta) {
  if (ruta.tipo === 'mb') return { ak: null, mbid: ruta.id, nombre: '', img: '', generos: [] };
  const ar = state.artistByKey.get(Number(ruta.id));
  if (!ar) return null;
  return { ak: ar.k, mbid: null, nombre: ar.t, img: ar.th, generos: [] };
}

/* Rellena `ctx.mbid` (y el nombre en `mb/`). Devuelve los candidatos si Plex no
 * sabe cuál de varios artistas es; null si ya hay MBID. */
async function resolverArtista(ctx, ruta) {
  if (ruta.tipo === 'mb') {
    const artista = await mbApi.artista(ruta.id);
    const casa = enBibliotecaDe(artista, state.artists);
    const propio = casa && state.artistByKey.get(casa.ak);
    Object.assign(ctx, { nombre: artista.nombre, generos: artista.generos || [] });
    if (propio) Object.assign(ctx, { ak: propio.k, img: propio.th });
    return null;
  }
  const guardado = leer(localStorage, PREFIJO_MBID + ctx.ak);
  if (guardado) { ctx.mbid = guardado; return null; }
  const respuesta = await mbApi.artistaDePlex(ctx.ak);
  if (respuesta.mbid) { ctx.mbid = respuesta.mbid; return null; }
  return respuesta.candidatos || [];
}

function avisoLento(turno) {
  clearTimeout(temporizadorLento);
  temporizadorLento = setTimeout(() => {
    const lento = raizDe(turno) && raizDe(turno).querySelector('.sk-lento');
    if (lento) lento.hidden = false;
  }, MS_LENTO);
}

function errorDiscografia(raiz, error) {
  raiz.querySelector('.sk-cuerpo').innerHTML = nadaHtml(I.x, texto('soulseek.disco.error', { error: error.message }), botonReintentar('reintentar'));
}

async function cargarDiscografia(raiz, ctx, ruta, turno) {
  const candidatos = await resolverArtista(ctx, ruta);
  if (turno !== turnoVista) return;
  if (candidatos) {
    raiz.querySelector('.sk-cuerpo').innerHTML = candidatos.length
      ? cualHtml(ctx.nombre, candidatos, ctx.ak)
      : nadaHtml(I.discos, texto('soulseek.disco.vacio', { artista: ctx.nombre }));
    return;
  }
  if (!raiz.querySelector('.sk-hero-sitio .hero')) raiz.querySelector('.sk-hero-sitio').innerHTML = heroDeContexto(ctx, null);
  const discos = await mbApi.discosDeArtista(ctx.mbid);
  if (turno !== turnoVista) return;
  const estados = calcularEstados(discos, ctx.ak);
  vista = { turno, ctx, discos, estados, soloFaltan: leer(sessionStorage, CLAVE_FILTRO) !== '0', consulta: '', firma: firmaDe(estados) };
  pintarDiscografia(raiz);
  document.addEventListener('lauds:soulseek', alSondeo);
}

async function verDiscografia(ruta, turno, pintar) {
  const ctx = contextoDe(ruta);
  if (!ctx) {
    pintar(nadaHtml(I.buscar, texto('vista.artistaNoExiste')));
    return;
  }
  pintar(esqueletoDeVista(turno, ctx));
  const raiz = await esperarRaiz(turno);
  if (!raiz) return;
  avisoLento(turno);
  try {
    await cargarDiscografia(raiz, ctx, ruta, turno);
  } catch (error) {
    if (turno === turnoVista) errorDiscografia(raiz, error);
  } finally {
    if (turno === turnoVista) clearTimeout(temporizadorLento);
  }
}

/* Cada sondeo de Soulseek: si cambia el estado de algún disco, se repintan solo
 * las secciones. Sale a escuchar de otra vista al comprobar que ya no está. */
function alSondeo() {
  const raiz = vista && document.querySelector('#vista .sk-disco-barra') && raizDe(vista.turno);
  if (!raiz) {
    document.removeEventListener('lauds:soulseek', alSondeo);
    return;
  }
  const estados = calcularEstados(vista.discos, vista.ctx.ak);
  const firma = firmaDe(estados);
  if (firma === vista.firma) return;
  const desplazamiento = window.scrollY;
  vista = { ...vista, estados, firma };
  raiz.querySelector('.hero-meta').innerHTML = metaDiscografia(resumenDiscografia(vista.discos, estados));
  pintarCuerpo(raiz);
  window.scrollTo(0, desplazamiento);
}

function cambiarFiltro(raiz, soloFaltan) {
  vista = { ...vista, soloFaltan };
  guardar(sessionStorage, CLAVE_FILTRO, soloFaltan ? '1' : '0');
  const boton = raiz.querySelector('[data-sk="faltan"]');
  boton.classList.toggle('on', soloFaltan);
  boton.setAttribute('aria-pressed', String(soloFaltan));
  pintarCuerpo(raiz);
}

/* Vaciar la caja (Escape o el botón de «sin resultados») y repintar. */
function limpiarFiltro(raiz) {
  const campo = raiz.querySelector('#sk-disco-q');
  if (campo) campo.value = '';
  vista = { ...vista, consulta: '' };
  pintarCuerpo(raiz);
}

/* De dónde se viene, para que la ficha del disco ponga la miga y el destino. */
function recordarOrigen(tarjeta) {
  if (!vista) return;
  const { ctx } = vista;
  const origen = { ak: ctx.ak || null, mbid: ctx.mbid, nombre: ctx.nombre, generos: ctx.generos };
  guardar(sessionStorage, PREFIJO_ORIGEN + tarjeta.dataset.rgmbid, JSON.stringify(origen));
}

function alPulsar(e) {
  const raiz = e.target.closest('.sk-vista');
  if (!raiz) return;
  const marca = e.target.closest('[data-sk]');
  const accion = marca && marca.dataset.sk;
  if (accion === 'faltan' && vista) cambiarFiltro(raiz, !vista.soloFaltan);
  else if (accion === 'ver-todos' && vista) cambiarFiltro(raiz, false);
  else if (accion === 'limpiar' && vista) limpiarFiltro(raiz);
  else if (accion === 'reintentar') document.dispatchEvent(new CustomEvent('lauds:enrutar'));
  else if (accion === 'reintentar-busqueda') buscarArtistas(raiz, raiz.querySelector('#sk-artista-q').value);
  const tarjeta = e.target.closest('.tarjeta.sk-disco:not(.tengo)');
  if (tarjeta) recordarOrigen(tarjeta);
  const fila = e.target.closest('[data-sk-mbid]');
  if (fila) elegirCandidato(fila);
}

/* Elegir un artista que ya está en la biblioteca recuerda su MBID; si la vista
 * ya estaba en esa misma ruta (modo «¿Cuál?»), se repinta. */
function elegirCandidato(fila) {
  const m = /^\/lauds\/descargar\/artista\/(\d+)$/.exec(fila.getAttribute('href'));
  if (!m) return;
  guardar(localStorage, PREFIJO_MBID + m[1], fila.dataset.skMbid);
  if (href(hashActual()) === fila.getAttribute('href')) document.dispatchEvent(new CustomEvent('lauds:enrutar'));
}

/* La portada que no carga se cambia por la placa de la casa. */
function alFallarImagen(e) {
  const img = e.target;
  if (img.tagName !== 'IMG' || !img.closest('.sk-disco .tarjeta-arte')) return;
  const titulo = img.closest('.sk-disco').querySelector('.tarjeta-t').textContent;
  img.outerHTML = placaHtml({ titulo, sub: '' });
}

/* «/» o Ctrl+F llevan el foco a la caja de filtro con la discografía abierta.
 * Va en captura para adelantarse al «/» de atajos.js (que enfoca el buscador
 * de arriba) y a la búsqueda del navegador. El oyente se monta una vez y queda
 * puesto: la guarda de la vista lo deja mudo fuera de la discografía. */
function alAtajoFiltro(e) {
  const barra = e.key === '/' && !e.ctrlKey && !e.metaKey && !e.altKey;
  const buscar = (e.ctrlKey || e.metaKey) && !e.altKey && (e.key === 'f' || e.key === 'F');
  if (!barra && !buscar) return;
  if (!vista || !document.querySelector('#vista .sk-filtro-sitio')) return;
  const el = document.activeElement;
  if (barra && el && (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable)) return;
  const campo = document.querySelector('#sk-disco-q');
  if (!campo) return;
  e.preventDefault();
  e.stopPropagation();
  campo.focus();
}

function montarEventos() {
  if (montado) return;
  const raiz = entorno();
  raiz.addEventListener('input', (e) => {
    if (e.target.id === 'sk-artista-q') alTeclear(e.target);
    else if (e.target.id === 'sk-disco-q') alTeclearFiltro(e.target);
  });
  raiz.addEventListener('submit', (e) => {
    const formulario = e.target.closest('.sk-vista .sk-buscar');
    if (!formulario) return;
    e.preventDefault();
    clearTimeout(esperaTecla);
    buscarArtistas(formulario.closest('.sk-vista'), formulario.querySelector('#sk-artista-q').value);
  });
  raiz.addEventListener('keydown', alPulsarTecla);
  raiz.addEventListener('click', alPulsar);
  raiz.addEventListener('error', alFallarImagen, true);
  document.addEventListener('keydown', alAtajoFiltro, true);
  montado = true;
}
