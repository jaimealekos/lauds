// Soulseek: la vista de la ficha de un disco (#/descargar/disco/<rgmbid>).
// Carga del disco, sondeo de la búsqueda en vivo, oyentes delegados, FLIP y
// envío del trabajo. El HTML puro vive en soulseek-ficha-html.js.
// Aspecto: soulseek-grafico.md §F.

import { soulseekApi } from './soulseek-api.js';
import { mbApi } from './edicion-api.js';
import { errorDeNombre, partesRelativas } from './edicion-utiles.js';
import { abrirMover } from './edicion-mover.js';
import { rutaExploradorDe } from './explorador.js';
import { htmlContenido, refrescarProgreso, cargarCarpeta as cargarCarpetaPar, bajarPistaSuelta } from './soulseek-carpeta.js';
import { openPopover, toast } from './ui.js';
import { state, albumsOf } from './store.js';
import { soulseekAhora, refrescarSoulseek, buscarSinColgarse, mirando, cancelarConConfirmacion, leerUltimaCarpeta, guardarUltimaCarpeta } from './soulseek-estado.js';
import { barraDe, lineaEstado } from './soulseek-formato.js';
import {
  sugerirDestino, patronesDeNombre, nombresPropuestos, sufijoDeFuente,
  claveDeDisco, subtipoDe, esActivo, bloqueaBusqueda,
} from './soulseek-utiles.js';
import { enBibliotecaDe } from './soulseek-discografia.js';
import { texto } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import * as H from './soulseek-ficha-html.js';
import { href, hashActual } from './direccion.js';

const MS_SONDEO = H.MS_SONDEO_BUSQUEDA;
const MS_ORDEN = H.MS_ENTRE_ORDENES;
const MS_FLIP = 220;
const INTENTOS_RAIZ = 40;
const MS_RAIZ = 30;
const CLAVE_CONTEXTO = 'lauds.sk.de.';
const ANCHO_FICHA = '(max-width: 1180px)';
const MOV_REDUCIDO = '(prefers-reduced-motion: reduce)';

const PREFIJO_RUTA_FICHA = '#/descargar/disco/';
let turnoVista = 0;
let turnoSondeo = 0;
let vista = null;
let temporizadorSondeo = null;
let montado = false;

const entorno = () => document.getElementById('vista-in');
const raizDe = (turno) => document.querySelector(`.sk-ficha[data-sk-turno="${turno}"]`);
// La raíz capturada por un manejador puede haber quedado desconectada (otro
// pintado la sustituyó): se vuelve a pedir la viva por el turno de la vista.
const raizViva = (v) => {
  const raiz = raizDe(v.turno);
  return raiz && raiz.isConnected !== false ? raiz : null;
};
const raicesDe = () => (state.indexMeta && state.indexMeta.section && state.indexMeta.section.locations) || [];
const sinMovimiento = () => typeof matchMedia === 'function' && matchMedia(MOV_REDUCIDO).matches;
const pistasPlegadas = () => typeof matchMedia === 'function' && matchMedia(ANCHO_FICHA).matches;
const rutaRelativa = (ruta, raices) => partesRelativas(ruta || '', raices || []).join(' › ');
const selId = (id) => (typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(String(id)) : String(id).replace(/["\\]/g, '\\$&'));
const botonesDescargar = (raiz) => [...raiz.querySelectorAll('.sk-descargar, .sk-bajar')];

const TERMINALES = ['cancelado', 'fallido'];
const esTerminal = (t) => !!t && TERMINALES.includes(t.estado);

/* El trabajo del disco que se enseña en la ficha: el activo; si no hay, el
 * último cancelado o fallido, para que al reabrir la ficha salga su tarjeta con
 * «Reintentar» y las alternativas, marcada la que falló (T72). */
function trabajoDeDisco(rgmbid) {
  const propios = soulseekAhora().trabajos.filter((t) => t.rgmbid === rgmbid);
  const activo = propios.find(esActivo);
  if (activo) return activo;
  // Si alguna vez se bajó bien, no se enseña un fallo viejo: la ficha va a su
  // búsqueda normal (y «Ya tienes este disco» sale por claveDeDisco).
  if (propios.some((t) => t.estado === 'listo')) return null;
  return propios
    .filter((t) => TERMINALES.includes(t.estado))
    .sort((a, b) => (b.terminado || 0) - (a.terminado || 0))[0] || null;
}

function contextoDe(rgmbid) {
  try {
    const json = sessionStorage.getItem(CLAVE_CONTEXTO + rgmbid);
    return json ? H.contextoDe(json) : null;
  } catch (error) {
    console.warn('soulseek-ficha: could not read the context', error);
    return null;
  }
}

function akDe(disco) {
  const en = enBibliotecaDe({ nombre: disco.artista }, state.artists);
  return en ? en.ak : null;
}

// ------------------------------------------------------------------ entrada

export async function verFicha(rgmbid, pintar) {
  montarEventos();
  turnoVista += 1;
  const turno = turnoVista;
  if (vista) {
    pararSondeo();
    if (vista.busquedaId != null && !vista.encargado) olvidar(vista.busquedaId);
  }
  vista = null;
  mirando(rgmbid);
  pintar(esqueletoFicha(turno, rgmbid));

  let disco;
  try {
    disco = await mbApi.disco(rgmbid);
  } catch (error) {
    if (!turnoVigente(turno)) return;
    mirando(null);
    pintar(`<div class="nada">${I.x}<div>${esc(error.message)}</div><button class="btn" data-sk="reintentar-carga">${I.refrescar}<span>${esc(texto('soulseek.reintentar'))}</span></button></div>`);
    return;
  }
  if (!turnoVigente(turno)) return;

  const ctx = contextoDe(rgmbid);
  const ak = ctx && ctx.ak != null ? ctx.ak : akDe(disco);
  let generos = ctx && ctx.generos ? ctx.generos : [];
  if (!ctx) {
    try {
      generos = (await mbApi.artista(disco.mbidArtistaDisco)).generos || [];
    } catch (error) {
      console.warn('soulseek-ficha: could not read the artist genres', error);
      generos = [];
    }
  }
  if (!turnoVigente(turno)) return;

  const v = crearVista(turno, rgmbid, disco, ak, generos);
  vista = v;
  pintar(cuerpoFicha(v));
  const raiz = await esperarRaiz(turno);
  if (!raiz) { if (turno === turnoVista) mirando(null); return; }
  colocarFoco(raiz, v);
  await arrancar(raiz, v);
}

/* ¿Sigue valiendo lo que acaba de llegar? El turno solo cambia al abrir otra
 * ficha: si se ha ido a otra vista, hay que mirar la ruta, o la respuesta tardía
 * pintaría sobre ella. */
function turnoVigente(turno) {
  if (turno !== turnoVista) return false;
  if (hashActual().startsWith(PREFIJO_RUTA_FICHA)) return true;
  mirando(null);
  return false;
}

function esqueletoFicha(turno, rgmbid) {
  return `<div class="sk-ficha" data-rgmbid="${esc(rgmbid)}" data-sk-esqueleto="${turno}">
    <div class="cargando"><span class="giro"></span><span class="sk-cargando-t"><span>${esc(texto('soulseek.disco.cargando'))}</span></span></div>
  </div>`;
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

// ------------------------------------------------------------------- vista

function crearVista(turno, rgmbid, disco, ak, generos) {
  const raices = raicesDe();
  const albumesArtista = ak ? albumsOf(ak) : [];
  const sugerencia = sugerirDestino({ albumesArtista, albumes: state.albums, generos, raices, ultima: leerUltimaCarpeta() });
  const trabajo = trabajoDeDisco(rgmbid);
  const v = {
    turno, rgmbid, disco, ak, generos, raices,
    busquedaId: null, busqueda: null,
    mostrada: null, tocada: false, ficherosAbiertos: false, senalada: null,
    destino: sugerencia.carpeta || '', sugerencia, nombres: [], nombre: '',
    nombreEditado: false, errorNombre: null,
    trabajo, trabajoVisto: !!trabajo,
    fuentesGuardadas: null, abiertasOtras: new Set(), carpetas: new Map(),
    nueva: new Set(), previo: [], congelada: false, focoFuentes: false,
    plegada: pistasPlegadas(),
    encargado: false, enviando: false,
    conectando: false,
    firmaMejor: '', firmaEstado: '', firmaOtras: '', ultimoOrden: 0, temporizadorOrden: null,
  };
  recalcularNombres(v);
  return v;
}

function recalcularNombres(v) {
  const fuente = fuenteDe(v, v.mostrada);
  const sufijo = (fuente && sufijoDeFuente(fuente)) || 'FLAC';
  v.nombres = nombresPropuestos(
    { artista: v.disco.artista, anio: v.disco.anio, titulo: v.disco.titulo },
    patronesDeNombre(state.albums), sufijo,
  );
  if (!v.nombreEditado) v.nombre = v.nombres[0] || '';
}

function fuenteDe(v, id) {
  return fuentesDe(v).find((f) => f.id === id) || null;
}

/* Las fuentes que se pueden desplegar: las que se guardaron al encargar o, si
 * no, las de la búsqueda viva (T72). */
function fuentesDe(v) {
  return v.fuentesGuardadas || ((v.busqueda && v.busqueda.fuentes) || []);
}

/* El id de la fuente que falló: el trabajo guarda usuario y carpeta, no el id
 * de esta búsqueda, así que se casa por los dos (T72). */
function idFuenteFallida(v, fuentes) {
  const f = v.trabajo && v.trabajo.fuente;
  if (!f) return null;
  const hallada = (fuentes || []).find((x) => x.usuario === f.usuario && x.carpeta === f.carpeta);
  return hallada ? hallada.id : null;
}

/* La marca ({id, estado}) de la fuente que falló o se canceló, o null (T72). */
function marcadaDe(v, fuentes) {
  if (!esTerminal(v.trabajo)) return null;
  const id = idFuenteFallida(v, fuentes);
  return id == null ? null : { id, estado: v.trabajo.estado };
}

function cuerpoFicha(v) {
  const rotuloTipo = texto(`soulseek.${subtipoDe(v.disco) || 'disco.album'}`);
  return `${H.heroFicha(v.disco, { ak: v.ak, rotuloTipo })}${htmlFicha(v)}`;
}

function htmlFicha(v) {
  return `<div class="sk-ficha" data-rgmbid="${esc(v.rgmbid)}" data-sk-turno="${v.turno}">
    <div class="sk-ficha-main">
      ${htmlYaTienes(v)}
      <div class="sk-busca-sitio">${htmlBusqueda(v)}</div>
      <div class="sk-mejor-sitio">${htmlMejorSitio(v)}</div>
      <div class="sk-destino-sitio">${htmlDestinoSitio(v)}</div>
      <div class="sk-otras-sitio">${htmlOtrasSitio(v)}</div>
    </div>
    <div class="sk-pistas-sitio">${H.htmlPistas(v.disco.pistas, new Set(), { plegada: v.plegada })}</div>
  </div>`;
}

function htmlYaTienes(v) {
  if (!v.ak) return '';
  const clave = claveDeDisco(v.disco, albumsOf(v.ak));
  if (clave === null) return '';
  return `<div class="ed-aviso">${I.check}<span>${esc(texto('soulseek.ficha.yaTienes'))}</span><a class="ed-enlace" href="${href(`#/album/${esc(clave)}`)}">${esc(texto('soulseek.ficha.irDisco'))}</a></div>`;
}

function htmlBusqueda(v) {
  if (v.trabajo && esActivo(v.trabajo)) return '';
  if (!v.busqueda) {
    const estado = soulseekAhora().estado;
    if (bloqueaBusqueda(estado)) return H.htmlSinConexion(estado);
    return H.htmlEstadoBusqueda({ estado: 'buscando', respuestas: 0, fuentes: [] });
  }
  let html = H.htmlEstadoBusqueda(v.busqueda, { conectando: v.conectando });
  if (v.busqueda.estado !== 'buscando') {
    html += `<button class="ed-enlace" data-sk="otra-vez">${I.refrescar}${esc(texto('soulseek.sin.otraVez'))}</button>`;
  }
  return html;
}

function htmlMejorSitio(v) {
  if (v.trabajo) return H.htmlEnMarcha(v.trabajo, { raices: v.raices });
  const b = v.busqueda;
  const buscando = !b || b.estado === 'buscando';
  const fuentes = (b && b.fuentes) || [];
  if (b && b.estado === 'terminada' && !fuentes.length) {
    return H.htmlSinFuentes();
  }
  if (!fuenteDe(v, v.mostrada)) {
    if (fuentes.length) return H.htmlNinguna();
    return buscando ? H.htmlMejor(null, { buscando: true }) : '';
  }
  return H.htmlMejor(fuenteDe(v, v.mostrada), { buscando, ficherosAbiertos: v.ficherosAbiertos });
}

function htmlDestinoSitio(v) {
  return H.htmlDestino({
    destino: v.destino, raices: v.raices, sugerencia: v.sugerencia,
    nombre: v.nombre, nombres: v.nombres, error: v.errorNombre,
  });
}

function htmlOtrasSitio(v) {
  if (v.trabajo && !esTerminal(v.trabajo)) return '';
  const fuentes = fuentesDe(v);
  if (!fuentes.length) return '';
  const mapa = new Map(fuentes.map((f) => [f.id, f]));
  const ids = H.ordenFuentes(v.previo, fuentes, v.congelada);
  const ordenadas = ids.map((id) => mapa.get(id)).filter(Boolean);
  const otras = H.alternativasFuentes(ordenadas, v.mostrada, idFuenteFallida(v, fuentes));
  if (!otras.length) return '';
  const abierta = !fuentes.some((f) => f.recomendada) || esTerminal(v.trabajo);
  return H.htmlOtras(otras, {
    abierta, abiertas: v.abiertasOtras, carpetas: v.carpetas,
    trabajos: soulseekAhora().trabajos, marcada: marcadaDe(v, fuentes),
  });
}

function colocarFoco(raiz, v) {
  const activo = document.activeElement;
  if (activo && activo !== document.body) return;
  const objetivo = (v.sugerencia && v.sugerencia.confianza === 'baja')
    ? raiz.querySelector('.sk-destino [data-sk="elegir-destino"]')
    : raiz.querySelector('.sk-descargar');
  if (objetivo && objetivo.focus) objetivo.focus();
}

// -------------------------------------------------------------- búsqueda

async function arrancar(raiz, v) {
  if (v.trabajo && esActivo(v.trabajo)) return;
  if (bloqueaBusqueda(soulseekAhora().estado)) return;
  await buscar(raiz, v);
}

async function buscar(raiz, v) {
  if (v.busquedaId != null && !v.encargado) olvidar(v.busquedaId);
  const mio = ++turnoSondeo;
  const estado = soulseekAhora().estado;
  v.conectando = !(estado && estado.conexion === 'conectado');
  v.busqueda = { estado: 'buscando', respuestas: 0, fuentes: [] };
  // Una búsqueda nueva manda: se sueltan las fuentes guardadas al encargar.
  v.fuentesGuardadas = null;
  v.mostrada = null;
  v.tocada = false;
  v.previo = [];
  v.firmaMejor = '';
  v.firmaEstado = '';
  aplicarBusqueda(raiz, v);
  let id;
  try {
    ({ id } = await buscarSinColgarse(H.peticionBusqueda(v.disco), () => mio === turnoSondeo && vista === v));
  } catch (error) {
    if (mio !== turnoSondeo || vista !== v) return;
    console.warn('soulseek-ficha: could not start the search', error);
    v.conectando = false;
    // T57: sin conexión (estado desfasado): bloque «Sin conexión» con «Conectar», no «Buscando».
    if (bloqueaBusqueda(soulseekAhora().estado)) {
      v.busqueda = null;
      aplicarBusqueda(raiz, v);
      return;
    }
    pintarErrorBusqueda(raiz, error, 'reintentar-busqueda');
    return;
  }
  if (mio !== turnoSondeo || vista !== v) { if (id != null) olvidar(id); return; }
  if (!raizViva(v)) { olvidar(id); return; }
  v.busquedaId = id;
  // El POST ya conectó: la zona de búsqueda deja «Conectando…» y vuelve a su texto.
  if (v.conectando) {
    v.conectando = false;
    aplicarBusqueda(raizViva(v) || raiz, v);
  }
  programarSondeo(v, mio);
}

function programarSondeo(v, mio) {
  clearTimeout(temporizadorSondeo);
  temporizadorSondeo = setTimeout(() => tickSondeo(v, mio), MS_SONDEO);
}

function pararSondeo() {
  clearTimeout(temporizadorSondeo);
  temporizadorSondeo = null;
}

async function tickSondeo(v, mio) {
  temporizadorSondeo = null;
  if (mio !== turnoSondeo || vista !== v) return;
  if (!raizViva(v)) { alSalir(); return; }
  let b;
  try {
    b = await soulseekApi.busqueda(v.busquedaId);
  } catch (error) {
    if (mio !== turnoSondeo || vista !== v) return;
    console.warn('soulseek-ficha: the search poll failed', error);
    if (error && error.status === 404) {
      // El servidor ya no conoce la búsqueda (se reinició, p. ej. al desplegar):
      // se relanza una vez; si vuelve a perderse, se dice en vez de sondear sin fin.
      const raiz = raizViva(v);
      if (!raiz) { alSalir(); return; }
      v.busquedaId = null;
      if (v.relanzada) { pintarErrorBusqueda(raiz, error, 'reintentar-busqueda'); return; }
      v.relanzada = true;
      await buscar(raiz, v);
      return;
    }
    programarSondeo(v, mio);
    return;
  }
  // Respuesta vieja (de una búsqueda que ya no es la actual): se descarta.
  if (mio !== turnoSondeo || vista !== v) return;
  const raiz = raizViva(v);
  if (!raiz) { alSalir(); return; }
  v.relanzada = false;
  v.busqueda = b;
  aplicarBusqueda(raiz, v);
  if (b.estado === 'buscando') programarSondeo(v, mio);
}

function olvidar(id) {
  Promise.resolve()
    .then(() => soulseekApi.olvidarBusqueda(id))
    .catch((error) => {
      console.warn('soulseek-ficha: could not forget the search', error);
    });
}

function alSalir() {
  pararSondeo();
  const v = vista;
  mirando(null);
  if (!v) return;
  if (v.busquedaId != null && !v.encargado) olvidar(v.busquedaId);
  vista = null;
}

// ----------------------------------------------------------- pintado vivo

function firmaDeBusqueda(v) {
  const b = v.busqueda || {};
  return [b.estado, b.respuestas, (b.fuentes || []).length, b.ocultas, b.consulta, v.conectando ? 1 : 0].join('|');
}

function aplicarBusqueda(raiz, v) {
  // Si la raíz capturada quedó desconectada, se repinta sobre la viva.
  raiz = raizViva(v) || raiz;
  const b = v.busqueda || {};
  const sitio = raiz.querySelector('.sk-busca-sitio');
  const firmaEstado = firmaDeBusqueda(v);
  if (b.estado === 'buscando' && !v.conectando) {
    // Cada respuesta pone al día la misma línea (barra, quedan, respuestas) sin
    // rehacer el punto; si no hay línea viva, se pinta entera como antes.
    if (sitio && !H.actualizarEstadoBusqueda(sitio, b)) sitio.innerHTML = htmlBusqueda(v);
    v.firmaEstado = firmaEstado;
  } else if (firmaEstado !== v.firmaEstado) {
    v.firmaEstado = firmaEstado;
    if (sitio) sitio.innerHTML = htmlBusqueda(v);
  }

  const idAnterior = v.mostrada;
  const elegida = H.elegirMostrada({ mostrada: v.mostrada, busqueda: v.busqueda, tocada: v.tocada });
  const fuente = fuenteDe(v, elegida.id);
  const firmaMejor = `${elegida.id}|${b.estado || ''}|${fuente ? JSON.stringify(fuente) : ''}`;
  const cambioTarjeta = elegida.id !== idAnterior || firmaMejor !== v.firmaMejor;
  v.mostrada = elegida.id;
  if (cambioTarjeta) {
    v.firmaMejor = firmaMejor;
    const sitio = raiz.querySelector('.sk-mejor-sitio');
    if (sitio) sitio.innerHTML = htmlMejorSitio(v);
    pintarPistas(raiz, v);
  }
  // El aviso de «ha aparecido una opción mejor» se pone al día en cada respuesta,
  // aunque la tarjeta no cambie.
  const sitioMejor = raiz.querySelector('.sk-mejor-sitio');
  const aviso = sitioMejor && sitioMejor.querySelector('.sk-mejor-cambio');
  if (aviso) aviso.hidden = !elegida.cambio;
  // Los nombres se recalculan solo si cambia la fuente mostrada y no se han
  // escrito a mano.
  if (elegida.id !== idAnterior && !v.nombreEditado) {
    recalcularNombres(v);
    pintarDestino(raiz, v);
  }
  pintarOtras(raiz, v);
}

function pintarDestino(raiz, v) {
  const sitio = raiz.querySelector('.sk-destino-sitio');
  if (sitio) sitio.innerHTML = htmlDestinoSitio(v);
}

function pintarOtras(raiz, v) {
  const sitio = raiz.querySelector('.sk-otras-sitio');
  if (!sitio) return;
  if (v.trabajo && !esTerminal(v.trabajo)) {
    sitio.innerHTML = '';
    v.previo = [];
    return;
  }
  const fuentes = fuentesDe(v);
  if (!fuentes.length) { sitio.innerHTML = ''; v.previo = []; return; }
  const mapa = new Map(fuentes.map((f) => [f.id, f]));
  const idsServidor = H.ordenFuentes(v.previo, fuentes, false);
  const cambioOrden = v.previo.length > 0 && idsServidor.join('|') !== v.previo.join('|');
  let ids;
  if (!v.congelada && cambioOrden && Date.now() - (v.ultimoOrden || 0) < MS_ORDEN) {
    // Como mucho una reordenación cada MS_ENTRE_ORDENES: hasta entonces se
    // mantiene el orden previo y las nuevas entran al final.
    ids = H.ordenFuentes(v.previo, fuentes, true);
    clearTimeout(v.temporizadorOrden);
    v.temporizadorOrden = setTimeout(() => {
      if (vista === v) { const r = raizDe(v.turno); if (r) pintarOtras(r, v); }
    }, MS_ORDEN);
  } else {
    ids = H.ordenFuentes(v.previo, fuentes, v.congelada);
    if (!v.congelada && cambioOrden) v.ultimoOrden = Date.now();
  }
  const nuevas = v.previo.length ? ids.filter((id) => !v.previo.includes(id)) : [];
  const antes = sinMovimiento() ? null : rectsDe(sitio);
  const abierto = !!(sitio.querySelector('details.sk-otras') || {}).open;
  const ordenadas = ids.map((id) => mapa.get(id)).filter(Boolean);
  const otras = H.alternativasFuentes(ordenadas, v.mostrada, idFuenteFallida(v, fuentes));
  if (!otras.length) { sitio.innerHTML = ''; v.previo = ids; return; }
  const abierta = !fuentes.some((f) => f.recomendada) || esTerminal(v.trabajo);
  sitio.innerHTML = H.htmlOtras(otras, {
    abierta, abiertas: v.abiertasOtras, carpetas: v.carpetas,
    trabajos: soulseekAhora().trabajos, marcada: marcadaDe(v, fuentes),
  });
  const detalles = sitio.querySelector('details.sk-otras');
  if (detalles && abierto) detalles.open = true;
  if (!sinMovimiento()) {
    for (const id of nuevas) {
      const fila = sitio.querySelector(`li.sk-fuente[data-id="${selId(id)}"]`);
      if (fila) fila.classList.add('llega');
    }
    aplicarFlip(sitio, antes);
  }
  v.previo = ids;
}

function rectsDe(sitio) {
  const tops = new Map();
  for (const fila of sitio.querySelectorAll('.sk-fuente')) {
    if (typeof fila.getBoundingClientRect === 'function') tops.set(fila.dataset.id, fila.getBoundingClientRect().top);
  }
  return tops;
}

function aplicarFlip(sitio, antes) {
  if (!antes || !antes.size) return;
  const mover = [];
  for (const fila of sitio.querySelectorAll('.sk-fuente')) {
    const y = antes.get(fila.dataset.id);
    if (y == null || typeof fila.getBoundingClientRect !== 'function') continue;
    const dy = Math.round(y - fila.getBoundingClientRect().top);
    if (dy !== 0) mover.push([fila, dy]);
  }
  if (!mover.length) return;
  for (const [fila, dy] of mover) {
    fila.style.transform = `translateY(${dy}px)`;
    fila.classList.add('reordenando');
  }
  const soltar = () => {
    for (const [fila] of mover) fila.style.transform = '';
  };
  if (typeof requestAnimationFrame === 'function') requestAnimationFrame(soltar);
  else soltar();
  setTimeout(() => { for (const [fila] of mover) fila.classList.remove('reordenando'); }, MS_FLIP);
}

function pintarPistas(raiz, v) {
  const sitio = raiz.querySelector('.sk-pistas-sitio') || raiz.querySelector('.sk-ficha-aparte');
  if (!sitio) return;
  const fuente = v.senalada != null ? fuenteDe(v, v.senalada) : fuenteDe(v, v.mostrada);
  const marcas = fuente ? H.marcasFalta(v.disco.pistas, fuente) : new Set();
  sitio.innerHTML = H.htmlPistas(v.disco.pistas, marcas, { plegada: v.plegada });
}

// ------------------------------------------------ carpeta de una fuente (T68)

/* Despliega o pliega la carpeta de una fuente de «otras» (T68). La primera vez
 * se pide al par el contenido entero. */
function alternarCarpeta(raiz, v, id) {
  if (v.abiertasOtras.has(id)) {
    v.abiertasOtras.delete(id);
    pintarOtraFila(raiz, v, id);
    return;
  }
  v.abiertasOtras.add(id);
  if (!v.carpetas.has(id)) { cargarCarpeta(raiz, v, id); return; }
  pintarOtraFila(raiz, v, id);
}

/* Pide al par la carpeta entera y la guarda para pintarla (T68). Mientras
 * llega, «cargando»; si falla, las casadas de siempre y un aviso. */
async function cargarCarpeta(raiz, v, id) {
  const fuente = fuenteDe(v, id);
  if (!fuente) return;
  await cargarCarpetaPar(id, {
    usuario: fuente.usuario, ruta: fuente.carpeta, contenidos: v.carpetas,
    repintar: (id2) => { const r = raizViva(v) || raiz; if (r) pintarOtraFila(r, v, id2); },
    vivo: () => vista === v, origen: 'soulseek-ficha',
  });
}

/* Reemplaza en el sitio la fila de una fuente de «otras», devolviendo el foco a
 * su chevron (T68). */
function pintarOtraFila(raiz, v, id) {
  const sitio = raiz.querySelector('.sk-otras-sitio');
  const li = sitio && sitio.querySelector(`li.sk-fuente[data-id="${selId(id)}"]`);
  const fuente = fuenteDe(v, id);
  if (!li || !fuente) return;
  const indice = Number(li.dataset.indice) || 0;
  const abierta = v.abiertasOtras.has(id);
  const contenido = abierta
    ? htmlContenido(v.carpetas.get(id), { usuario: fuente.usuario, casadas: fuente.ficheros, trabajos: soulseekAhora().trabajos })
    : '';
  const fuentes = fuentesDe(v);
  const marcada = marcadaDe(v, fuentes);
  const mal = marcada && marcada.id === id ? marcada.estado : null;
  li.outerHTML = H.htmlFuente(fuente, { indice, abierta, contenido, mal });
  const nuevo = sitio.querySelector(`li.sk-fuente[data-id="${selId(id)}"] [data-sk="ficha-abrir"]`);
  if (nuevo && nuevo.focus) nuevo.focus();
}

/* Baja una sola pista de una fuente de la ficha (T68); el POST y el spinner
 * viven en soulseek-carpeta.js. */
async function bajarPista(v, marca) {
  const fila = marca.closest('.sk-fuente');
  const fuente = fila && fuenteDe(v, fila.dataset.id);
  if (!fuente) return;
  await bajarPistaSuelta(marca, v.busquedaId, fuente.id, 'soulseek-ficha');
}

// ------------------------------------------------------------- en marcha

async function alSoulseek() {
  const v = vista;
  if (!v) return;
  const raiz = raizViva(v);
  if (!raiz) { alSalir(); return; }
  // El progreso por fichero de las carpetas desplegadas se pone al día en cada
  // sondeo, aunque no haya trabajo encargado (pistas sueltas, T67/T68).
  refrescarProgreso(raiz, soulseekAhora().trabajos);
  if (!v.trabajo) return;
  const siguiente = soulseekAhora().trabajos.find((t) => t.id === v.trabajo.id);
  if (!siguiente) {
    // Un sondeo anterior al POST puede llegar sin el trabajo: solo es cancelado
    // si ya se había visto en la foto. Si nunca se vio, aún no se toca (T72).
    // Y un disco que ya se dio por bueno no se convierte en cancelado al
    // limpiarlo: la tarjeta se queda como está.
    if (!v.trabajoVisto || esTerminal(v.trabajo) || v.trabajo.estado === 'listo') return;
    // La foto ya no lo trae (lo quitó «Limpiar terminadas»): se trata como
    // cancelado y vuelven las alternativas (T72).
    v.trabajo = { ...v.trabajo, estado: 'cancelado' };
    // Como al cambiar de estado, la línea vuelve «terminada» con «Buscar otra vez».
    if (v.busqueda) {
      const busca = raiz.querySelector('.sk-busca-sitio');
      if (busca) busca.innerHTML = htmlBusqueda(v);
      v.firmaEstado = firmaDeBusqueda(v);
    }
    const sitio = raiz.querySelector('.sk-mejor-sitio');
    if (sitio) sitio.innerHTML = htmlMejorSitio(v);
    pintarOtras(raiz, v);
    // Si la ficha se abrió con el trabajo ya encargado no hay fuentes: hay que
    // buscar para que reaparezcan las alternativas (T72).
    if (!fuentesDe(v).length) await arrancar(raiz, v);
    return;
  }
  v.trabajoVisto = true;
  const igual = siguiente.estado === v.trabajo.estado
    && siguiente.progreso === v.trabajo.progreso
    && siguiente.bytes === v.trabajo.bytes;
  if (igual) return;
  const estadoCambia = siguiente.estado !== v.trabajo.estado;
  const eraTerminal = esTerminal(v.trabajo);
  v.trabajo = siguiente;
  // Al cambiar el trabajo de estado, la línea de búsqueda se repinta: si queda
  // cancelado o fallido, vuelve «terminada» con «Buscar otra vez».
  if (estadoCambia && v.busqueda) {
    const busca = raiz.querySelector('.sk-busca-sitio');
    if (busca) busca.innerHTML = htmlBusqueda(v);
    v.firmaEstado = firmaDeBusqueda(v);
  }
  const sitio = raiz.querySelector('.sk-mejor-sitio');
  if (sitio) {
    // Con el mismo estado solo se pone al día la barra y la línea: repintar la
    // tarjeta entera robaría el foco a «Cancelar» en cada progreso.
    if (estadoCambia) sitio.innerHTML = htmlMejorSitio(v);
    else actualizarMarcha(sitio, v);
  }
  pintarOtras(raiz, v);
  // Al quedar cancelado o fallido sin fuentes guardadas, se busca para que
  // reaparezcan las alternativas (T72).
  if (estadoCambia && !eraTerminal && esTerminal(siguiente) && !fuentesDe(v).length) {
    await arrancar(raiz, v);
  }
}

function actualizarMarcha(sitio, v) {
  const linea = sitio.querySelector('.sk-trabajo-estado');
  if (linea) linea.innerHTML = lineaEstado(v.trabajo, { raices: v.raices }).html;
  const barra = barraDe(v.trabajo);
  if (barra.tipo !== 'progreso') return;
  const caja = sitio.querySelector('.sk-barra[role="progressbar"]');
  if (!caja) return;
  caja.setAttribute('aria-valuenow', String(barra.p));
  const relleno = caja.querySelector('i');
  if (relleno) relleno.style.width = `${barra.p}%`;
}

// ------------------------------------------------------------------ envío

async function encargar(e, raiz, v) {
  const boton = e.target.closest('.sk-descargar, .sk-bajar');
  if (!boton || boton.disabled || v.errorNombre || v.enviando) return;
  if ((v.trabajo && esActivo(v.trabajo)) || v.busquedaId == null) return;
  const fila = boton.closest('.sk-fuente');
  const fuente = fila ? fuenteDe(v, fila.dataset.id) : fuenteDe(v, v.mostrada);
  if (!fuente) return;
  v.enviando = true;
  const original = boton.innerHTML;
  boton.disabled = true;
  boton.setAttribute('aria-busy', 'true');
  boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.encargando'))}`;
  let trabajo;
  try {
    trabajo = await soulseekApi.crearTrabajo(H.peticionTrabajo({
      busquedaId: v.busquedaId, fuente, disco: v.disco, destino: v.destino, nombreCarpeta: v.nombre,
    }));
  } catch (error) {
    v.enviando = false;
    if (vista !== v) return;
    boton.innerHTML = original;
    boton.disabled = false;
    boton.removeAttribute('aria-busy');
    mostrarErrorEncargo(raiz, v, error);
    return;
  }
  v.enviando = false;
  if (vista !== v) return;
  aplicarTrabajo(raiz, v, trabajo);
}

/* Lo que pasa cuando el POST de un trabajo ya volvió: se para la búsqueda, se
 * guardan las fuentes (T72) y la tarjeta pasa a «En marcha». */
function aplicarTrabajo(raiz, v, trabajo) {
  v.encargado = true;
  turnoSondeo += 1; // cualquier sondeo en vuelo queda descartado
  pararSondeo();
  v.fuentesGuardadas = fuentesDe(v);
  v.trabajo = trabajo;
  v.trabajoVisto = false; // el sondeo aún no lo ha visto en la foto
  // La búsqueda a medias se da por terminada y su línea se repinta: si el
  // trabajo acaba cancelado o fallido, no vuelve a salir «Buscando…» congelado.
  if (v.busqueda && v.busqueda.estado === 'buscando') v.busqueda = H.terminarBusqueda(v.busqueda);
  const busca = raiz.querySelector('.sk-busca-sitio');
  if (busca) busca.innerHTML = htmlBusqueda(v);
  v.firmaEstado = firmaDeBusqueda(v);
  const sitio = raiz.querySelector('.sk-mejor-sitio');
  if (sitio) sitio.innerHTML = H.htmlEnMarcha(trabajo, { raices: v.raices });
  const otras = raiz.querySelector('.sk-otras-sitio');
  if (otras) otras.innerHTML = '';
  refrescarSoulseek();
}

/* Vuelve a encargar una fuente concreta sin pasar por el botón: lo usa el
 * «Reintentar» cuando el trabajo ya no existe en el servidor (T72). */
async function encargarFuente(raiz, v, fuente) {
  const trabajo = await soulseekApi.crearTrabajo(H.peticionTrabajo({
    busquedaId: v.busquedaId, fuente, disco: v.disco, destino: v.destino, nombreCarpeta: v.nombre,
  }));
  if (vista !== v) return;
  aplicarTrabajo(raiz, v, trabajo);
}

function mostrarErrorEncargo(raiz, v, error) {
  const existe = error.status === 409 && v.nombre && String(error.message).includes(v.nombre);
  if (existe) {
    v.errorNombre = { clave: 'soulseek.destino.existe', datos: { nombre: v.nombre, destino: rutaRelativa(v.destino, v.raices) } };
    const campo = raiz.querySelector('.sk-nombre');
    if (campo) campo.classList.add('error');
    const aviso = raiz.querySelector('.sk-nombre .campo-error');
    if (aviso) {
      const enlace = rutaExploradorDe(v.destino);
      aviso.innerHTML = esc(texto('soulseek.destino.existe', v.errorNombre.datos))
        + (enlace ? ` <a class="ed-enlace" href="${esc(enlace)}">${esc(texto('soulseek.destino.abrir'))}</a>` : '');
      aviso.hidden = false;
    }
    for (const b of botonesDescargar(raiz)) b.disabled = true;
    return;
  }
  const sitio = raiz.querySelector('.sk-mejor-sitio');
  if (sitio) sitio.innerHTML = `<div class="ed-error">${esc(error.message)}</div>${htmlMejorSitio(v)}`;
}

// --------------------------------------------------------------- oyentes

function montarEventos() {
  if (montado) return;
  const raiz = entorno();
  raiz.addEventListener('click', alPulsar);
  raiz.addEventListener('input', alEntrada);
  raiz.addEventListener('focusin', alFoco);
  raiz.addEventListener('focusout', alFocoFuera);
  raiz.addEventListener('pointerover', alPuntero);
  raiz.addEventListener('pointerout', alPunteroFuera);
  document.addEventListener('lauds:soulseek', alSoulseek);
  montado = true;
}

function alPulsar(e) {
  const marca = e.target.closest('[data-sk]');
  if (marca && marca.dataset.sk === 'reintentar-carga') {
    document.dispatchEvent(new CustomEvent('lauds:enrutar'));
    return;
  }
  const raiz = e.target.closest('.sk-ficha');
  if (!raiz || !vista) return;
  const v = vista;
  if (marca && marca.dataset.sk) { atenderAccion(raiz, v, marca); return; }

  const ficheros = e.target.closest('[aria-controls="sk-ficheros"]');
  if (ficheros) {
    v.ficherosAbiertos = !v.ficherosAbiertos;
    v.tocada = true;
    const sitio = raiz.querySelector('.sk-mejor-sitio');
    if (sitio) sitio.innerHTML = htmlMejorSitio(v);
    return;
  }
  if (e.target.closest('.sk-chip')) { alChip(e, raiz, v); return; }
  if (e.target.closest('.sk-faltan')) { alFaltan(e, v); return; }
  if (e.target.closest('.sk-descargar, .sk-bajar')) encargar(e, raiz, v);
}

async function atenderAccion(raiz, v, marca) {
  const accion = marca.dataset.sk;
  if (accion === 'conectar') { await conectar(raiz, v); return; }
  if (accion === 'reintentar-conectar') { await conectar(raiz, v); return; }
  if (accion === 'reintentar-busqueda') { await buscar(raiz, v); return; }
  if (accion === 'otra-vez') { await buscar(raiz, v); return; }
  if (accion === 'verla') { v.tocada = false; aplicarBusqueda(raiz, v); return; }
  if (accion === 'elegir-destino') { await elegirDestino(raiz, v); return; }
  if (accion === 'ficha-abrir') {
    const fila = marca.closest('.sk-fuente');
    if (fila) alternarCarpeta(raiz, v, fila.dataset.id);
    return;
  }
  if (accion === 'lite-bajar-uno') { await bajarPista(v, marca); return; }
  if (accion === 'lite-reintentar') {
    const fila = marca.closest('.sk-fuente');
    if (fila) { v.carpetas.delete(fila.dataset.id); cargarCarpeta(raiz, v, fila.dataset.id); }
    return;
  }
  if (accion === 'descarga-cancelar' && v.trabajo) { await cancelarConConfirmacion(v.trabajo); return; }
  if (accion === 'reintentar' && v.trabajo) { await reintentarTrabajo(raiz, v); return; }
}

/* Reintenta el trabajo de la ficha. Si el servidor ya no lo tiene (lo quitó
 * «Limpiar terminadas», 404), se vuelve a encargar la misma fuente; otro error
 * sale en un aviso visible (T72). */
async function reintentarTrabajo(raiz, v) {
  try {
    await soulseekApi.reintentar(v.trabajo.id);
  } catch (error) {
    if (error && error.status === 404) {
      const fuentes = fuentesDe(v);
      const id = idFuenteFallida(v, fuentes);
      const fuente = id != null ? fuentes.find((f) => f.id === id) : null;
      if (fuente && v.busquedaId != null) {
        try {
          await encargarFuente(raiz, v, fuente);
        } catch (fallo) {
          toast(fallo.message, { error: true });
        }
        return;
      }
    }
    console.warn('soulseek-ficha: could not retry the download', error);
    toast(error.message, { error: true });
    return;
  }
  refrescarSoulseek();
}

function pintarErrorBusqueda(raiz, error, accion) {
  const sitio = raiz.querySelector('.sk-busca-sitio');
  if (sitio) {
    sitio.innerHTML = `<div class="ed-error">${I.x}<span>${esc(error.message)}</span><button class="btn" data-sk="${accion}">${esc(texto('soulseek.reintentar'))}</button></div>`;
  }
}

async function conectar(raiz, v) {
  const boton = raiz.querySelector('[data-sk="conectar"]');
  if (boton) boton.disabled = true;
  try {
    await soulseekApi.conectar();
  } catch (error) {
    if (vista !== v) return;
    console.warn('soulseek-ficha: could not connect to Soulseek', error);
    pintarErrorBusqueda(raiz, error, 'reintentar-conectar');
    return;
  }
  if (vista !== v) return;
  await refrescarSoulseek();
  const sitio = raiz.querySelector('.sk-busca-sitio');
  if (sitio) sitio.innerHTML = htmlBusqueda(v);
  // «Conectar» responde antes de que entre la sesión (tarea 37): la búsqueda
  // espera a la conexión ella sola (tarea 58).
  await buscar(raiz, v);
}

async function elegirDestino(raiz, v) {
  const ruta = await abrirMover([], {
    elegir: {
      titulo: texto('soulseek.destino.elegirTitulo'),
      boton: texto('soulseek.destino.elegirEsta'),
      inicial: v.destino,
    },
  });
  if (!ruta || vista !== v) return;
  aplicarDestino(raiz, v, ruta);
}

/* Cambiar de carpeta de destino limpia el error de nombre (un 409 o un nombre
 * inválido dejan de aplicar) y reevalúa los «Descargar». */
function aplicarDestino(raiz, v, ruta) {
  v.destino = ruta;
  v.tocada = true;
  guardarUltimaCarpeta(ruta);
  limpiarErrorNombre(raiz, v);
  pintarDestino(raiz, v);
}

function limpiarErrorNombre(raiz, v) {
  v.errorNombre = null;
  const campo = raiz.querySelector('.sk-nombre');
  if (campo) campo.classList.remove('error');
  const aviso = raiz.querySelector('.sk-nombre .campo-error');
  if (aviso) { aviso.innerHTML = ''; aviso.hidden = true; }
  for (const boton of botonesDescargar(raiz)) boton.disabled = false;
}

function alChip(e, raiz, v) {
  const chip = e.target.closest('.sk-chip');
  if (!chip) return;
  if (chip.closest('.sk-nombre')) {
    v.nombre = chip.textContent.trim();
    v.nombreEditado = false;
    v.errorNombre = null;
    pintarDestino(raiz, v);
    return;
  }
  const grupo = chip.closest('.sk-chips');
  const botones = grupo ? [...grupo.querySelectorAll('.sk-chip')] : [];
  const alternativa = (v.sugerencia.alternativas || [])[botones.indexOf(chip)];
  if (!alternativa) return;
  aplicarDestino(raiz, v, alternativa.ruta);
}

function alFaltan(e, v) {
  const span = e.target.closest('.sk-faltan');
  const fila = e.target.closest('.sk-fuente');
  if (!span || !fila) return;
  const fuente = fuenteDe(v, fila.dataset.id);
  if (!fuente) return;
  const items = (fuente.faltan || []).map((t) => `<li>${esc(t)}</li>`).join('');
  openPopover(span, (pop) => { pop.innerHTML = `<ul class="sk-faltan-lista">${items}</ul>`; });
}

function alEntrada(e) {
  if (!vista || e.target.id !== 'sk-nombre') return;
  const v = vista;
  v.nombre = e.target.value;
  v.nombreEditado = true;
  v.tocada = true;
  v.errorNombre = errorDeNombre(v.nombre);
  const raiz = e.target.closest('.sk-ficha') || raizDe(v.turno);
  const campo = raiz.querySelector('.sk-nombre');
  if (campo) campo.classList.toggle('error', !!v.errorNombre);
  const aviso = raiz.querySelector('.sk-nombre .campo-error');
  if (aviso) {
    aviso.textContent = v.errorNombre ? texto(v.errorNombre.clave, v.errorNombre.datos) : '';
    aviso.hidden = !v.errorNombre;
  }
  for (const chip of raiz.querySelectorAll('.sk-nombre .sk-chip')) chip.setAttribute('aria-pressed', 'false');
  for (const boton of botonesDescargar(raiz)) boton.disabled = !!v.errorNombre;
}

function alFoco(e) {
  const v = vista;
  if (!v || !e.target.closest('.sk-ficha')) return;
  const fila = e.target.closest('.sk-fuente');
  if (fila) { v.senalada = fila.dataset.id; v.congelada = true; v.focoFuentes = true; pintarPistas(e.target.closest('.sk-ficha'), v); return; }
  if (e.target.closest('.sk-mejor')) v.tocada = true;
}

function alFocoFuera(e) {
  const v = vista;
  if (!v || !e.target.closest('.sk-ficha')) return;
  if (e.target.closest('.sk-fuente')) { v.senalada = null; v.congelada = false; v.focoFuentes = false; }
}

function alPuntero(e) {
  const v = vista;
  if (!v || !e.target.closest('.sk-ficha')) return;
  if (e.target.closest('.sk-mejor')) v.tocada = true;
  if (e.target.closest('.sk-fuentes')) v.congelada = true;
  const fila = e.target.closest('.sk-fuente');
  if (fila) v.senalada = fila.dataset.id;
}

function alPunteroFuera(e) {
  const v = vista;
  if (!v || !e.target.closest('.sk-ficha')) return;
  // Mover el puntero entre hijos de la lista no es «salir»: solo al salir de
  // la lista entera (o al ir a un elemento de fuera).
  if (e.relatedTarget && e.relatedTarget.closest && e.relatedTarget.closest('.sk-fuentes')) return;
  if (!e.target.closest('.sk-ficha .sk-fuentes')) return;
  if (v.focoFuentes) return;
  v.congelada = false;
  v.senalada = null;
  const raiz = raizDe(v.turno);
  if (raiz) { pintarOtras(raiz, v); pintarPistas(raiz, v); }
}
