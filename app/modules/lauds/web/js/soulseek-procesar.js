// Soulseek: la pestaña Procesar de #/descargas (DOM). Cada carpeta bajada desde
// Buscar espera aquí: lauds propone artista, disco, año, títulos, carátula y
// destino; el usuario revisa y pulsa «Procesar» (o «Descartar»). Contrato:
// docs/modulos/soulseek-lite.md. La lógica pura (edición, validación, cuerpo
// del POST) vive en soulseek-utiles.js. Reutiliza el selector de destino de la
// ficha de un disco (abrirMover y htmlDestino).

import { soulseekApi } from './soulseek-api.js';
import { soulseekAhora, refrescarSoulseek, leerUltimaCarpeta, guardarUltimaCarpeta } from './soulseek-estado.js';
import { htmlDestino } from './soulseek-ficha-html.js';
import { distintivoHtml } from './soulseek-filas.js';
import { enBibliotecaDe } from './soulseek-discografia.js';
import {
  pendientesProcesar, ORIGENES_CARATULA, edicionDePropuesta, reproponerEdicion, errorProcesar, cuerpoProcesar,
} from './soulseek-utiles.js';
import { buscarCaratulas as buscarEnInternet, htmlPanelCaratulas } from './caratulas-internet.js';
import { abrirMover } from './edicion-mover.js';
import { toast, confirmModal } from './ui.js';
import { state, albumsOf } from './store.js';
import { texto } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { esArrastreDeImagen, necesitaEncuadre, decodificarImagen, recodificarCuadrada, abrirEncuadreDeLista } from './caratula-lista.js';
import { abrirVisor, htmlAmpliar, urlVisor, rotuloCaratula } from './soulseek-visor.js';
import { href } from './direccion.js';

const RUTA_BUSCAR = '#/descargas/buscar';

/* Lo que sobrevive a cambiar de pestaña: la propuesta de cada carpeta con lo
 * que el usuario lleva corregido. Clave = id del trabajo. */
const cargas = new Map();
const enviando = new Set();

let contexto = null;
let cargando = false;
let firma = '';
/* El id de la carpeta a la que hay que llevar el foco cuando termine el
 * siguiente pintado; lo deja «ir a una carpeta» desde la ventanita de la barra
 * (soulseek-pendientes.md §4). */
let pendienteIr = null;
/* El último tipo de puntero que tocó la miniatura: el ratón abre con doble
 * clic y el dedo o el lápiz, con un toque (contrato T98 §6.1). */
let ultimoPuntero = null;

const activo = () => !!contexto && contexto.vivo() && contexto.sitio.isConnected !== false;
const raicesDe = () => (state.indexMeta && state.indexMeta.section && state.indexMeta.section.locations) || [];
const idCampo = (id) => `proc-${id}-nombre`;
const tarjetaDe = (id) => (contexto ? contexto.sitio.querySelector(`#proc-${CSS.escape(String(id))}`) : null);

/* Lleva el foco a una carpeta de la pestaña Procesar: la trae a la vista y
 * enfoca su primer campo editable. Si la tarjeta ya no está (se procesó), solo
 * se olvida el id. El `input` de fichero de la carátula va escondido y sin id
 * `proc-<id>-…`: no cuenta como campo editable. */
function resolverIr() {
  const id = pendienteIr;
  if (id == null) return;
  pendienteIr = null;
  const tarjeta = tarjetaDe(id);
  if (!tarjeta) return;
  if (tarjeta.scrollIntoView) tarjeta.scrollIntoView({ block: 'start' });
  const prefijo = `proc-${id}-`;
  const campos = tarjeta.querySelectorAll ? [...tarjeta.querySelectorAll('input')] : [];
  const campo = campos.find((c) => typeof c.id === 'string' && c.id.startsWith(prefijo));
  if (campo && campo.focus) campo.focus();
}

/* Guarda el id pendiente. Si la pestaña ya está montada, se resuelve en el
 * acto; si no, lo hará el siguiente `pintarLista`. */
export function irACarpeta(id) {
  if (id == null) return;
  pendienteIr = String(id);
  if (activo()) resolverIr();
}

// ------------------------------------------------------------------ montaje

/* Pinta la pestaña en `sitio`. `vivo()` dice si la vista sigue abierta. */
export function montarProcesar(sitio, { vivo }) {
  soltarProcesar();
  contexto = { sitio, vivo };
  sitio.addEventListener('click', alClic);
  sitio.addEventListener('pointerdown', alPuntero);
  sitio.addEventListener('dblclick', alDobleClic);
  sitio.addEventListener('input', alEntrada);
  sitio.addEventListener('change', alCambio);
  sitio.addEventListener('change', alCambioFichero);
  sitio.addEventListener('error', alErrorImagen, true);
  sitio.addEventListener('dragenter', alEntrarArrastre);
  sitio.addEventListener('dragover', alSobreArrastre);
  sitio.addEventListener('dragleave', alSalirArrastre);
  sitio.addEventListener('drop', alSoltarArrastre);
  document.addEventListener('lauds:soulseek', alSondeo);
  pintarLista();
  cargarPendientes();
}

export function soltarProcesar() {
  contexto = null;
  document.removeEventListener('lauds:soulseek', alSondeo);
}

// -------------------------------------------------------------------- HTML

function contextoBiblioteca(artista) {
  const en = enBibliotecaDe({ nombre: artista }, state.artists);
  return { albumesArtista: en ? albumsOf(en.ak) : [], albumes: state.albums, raices: raicesDe(), ultima: leerUltimaCarpeta() };
}

/* Una carátula que no carga se cambia por el icono; la candidata, se quita. */
function alErrorImagen(e) {
  const img = e.target;
  if (img.tagName !== 'IMG') return;
  const ampliar = img.closest('.sk-proc-ampliar');
  if (ampliar) { ampliar.outerHTML = I.disco; return; }
  if (img.closest('.sk-proc-arte')) { img.outerHTML = I.disco; return; }
  const opcion = img.closest('.car-op');
  if (opcion) { const fila = opcion.closest('li'); (fila || opcion).remove(); }
}

function htmlArte(id, ed) {
  const manual = ed.caratulaElegida;
  const caratula = ed.caratula;
  let contenido;
  let pie;
  if (manual) {
    contenido = manual.miniatura ? htmlAmpliar(manual.miniatura) : I.disco;
    pie = rotuloCaratula(ed);
  } else if (caratula && ORIGENES_CARATULA.includes(caratula.origen)) {
    contenido = htmlAmpliar(urlVisor(id, ed));
    pie = rotuloCaratula(ed);
  } else {
    contenido = distintivoHtml(ed);
    pie = texto('soulseek.procesar.caratula.ausente');
  }
  const volver = manual
    ? `<button type="button" class="accion sk-proc-car-volver" data-sk="proc-caratula-volver">${I.x}<span>${esc(texto('soulseek.procesar.caratula.volver'))}</span></button>`
    : '';
  return `<div class="sk-proc-arte">${contenido}<span class="sk-proc-arte-pie">${esc(pie)}</span>
      <button type="button" class="accion sk-proc-car-buscar" data-sk="proc-caratula">${I.buscar}<span>${esc(texto('soulseek.procesar.caratula.buscar'))}</span></button>
      <button type="button" class="accion sk-proc-car-subir" data-sk="proc-caratula-subir">${I.subir}<span>${esc(texto('soulseek.procesar.caratula.subir'))}</span></button>
      <input type="file" class="sk-proc-car-file" accept="image/*" hidden>
      ${volver}
    </div>`;
}

function htmlAvisos(ed) {
  if (!ed.avisos.length) return '';
  const etiquetas = ed.avisos
    .map((a) => `<span class="sk-aviso">${I.aviso}${esc(texto(`soulseek.procesar.aviso.${a}`))}</span>`)
    .join('');
  return `<div class="sk-avisos">${etiquetas}</div>`;
}

/* Aviso persistido del trabajo (T41): la carátula elegida no bajó. */
function htmlAvisoTrabajo(trabajo) {
  const aviso = trabajo && trabajo.avisoCaratula;
  if (!aviso) return '';
  return `<div class="sk-avisos"><span class="sk-aviso">${I.aviso}${esc(aviso)}</span></div>`;
}

function htmlCampo(id, clave, valor, extra = '') {
  const etiqueta = esc(texto(`soulseek.procesar.campo.${clave}`));
  return `<div class="field sk-proc-campo ${clave}"><label for="proc-${esc(id)}-${clave}">${etiqueta}</label><input type="text" id="proc-${esc(id)}-${clave}" data-campo="${clave}" value="${esc(valor)}" spellcheck="false" autocomplete="off"${extra}></div>`;
}

function htmlPista(p, i) {
  const rotulo = (clave) => esc(`${texto(`soulseek.procesar.col.${clave}`)} ${i + 1}`);
  const numero = (clave, valor) => `<input type="number" class="num" min="1" step="1" data-pista="${i}" data-campo="${clave}" value="${esc(valor)}" aria-label="${rotulo(clave)}">`;
  const cadena = (clave, valor) => `<input type="text" data-pista="${i}" data-campo="${clave}" value="${esc(valor)}" spellcheck="false" autocomplete="off" aria-label="${rotulo(clave)}">`;
  return `<li class="sk-proc-pista">${numero('disco', p.disco)}${numero('numero', p.numero)}${cadena('titulo', p.titulo)}${cadena('artista', p.artista)}</li>`;
}

function htmlPistas(ed) {
  const cabecera = ['disco', 'numero', 'titulo', 'artista']
    .map((c) => `<span>${esc(texto(`soulseek.procesar.col.${c}`))}</span>`).join('');
  return `<div class="sk-proc-pistas"><div class="sk-proc-cols" aria-hidden="true">${cabecera}</div><ol class="sk-proc-filas">${ed.pistas.map(htmlPista).join('')}</ol></div>`;
}

function htmlDestinoTarjeta(id, ed) {
  return htmlDestino({
    destino: ed.destino, raices: raicesDe(), sugerencia: ed.sugerencia,
    nombre: ed.nombreCarpeta, nombres: ed.nombres, error: null, idCampo: idCampo(id),
  });
}

function htmlAcciones(id) {
  const ocupado = enviando.has(id);
  const procesar = ocupado
    ? `<button class="btn primary" data-sk="proc-procesar" disabled aria-busy="true"><span class="spinner"></span><span>${esc(texto('soulseek.procesar.procesando'))}</span></button>`
    : `<button class="btn primary" data-sk="proc-procesar">${I.check}<span>${esc(texto('soulseek.procesar.procesar'))}</span></button>`;
  const descartar = `<button class="btn" data-sk="proc-descartar"${ocupado ? ' disabled' : ''}>${I.papelera}<span>${esc(texto('soulseek.procesar.descartar'))}</span></button>`;
  return `<div class="sk-proc-acc">${descartar}${procesar}</div>`;
}

function htmlOrigen(trabajo) {
  const fuente = trabajo.fuente || {};
  return esc(texto('soulseek.trabajo.de', { usuario: fuente.usuario || '', carpeta: fuente.carpeta || '' }));
}

/* El interior de una tarjeta, según se esté leyendo la carpeta, haya fallado o
 * esté lista para revisar. */
function htmlCuerpoTarjeta(trabajo) {
  const id = trabajo.id;
  const carga = cargas.get(id) || { estado: 'cargando' };
  const origen = `<div class="sk-ruta" title="${esc((trabajo.fuente && trabajo.fuente.carpeta) || '')}"><bdi>${htmlOrigen(trabajo)}</bdi></div>`;
  if (carga.estado === 'cargando') {
    return `${origen}<div class="cargando"><span class="giro"></span><span>${esc(texto('soulseek.procesar.leyendo'))}</span></div>`;
  }
  if (carga.estado === 'error') {
    return `${origen}<div class="ed-error">${I.x}<span>${esc(carga.error)}</span><button class="btn" data-sk="proc-reintentar">${I.refrescar}<span>${esc(texto('soulseek.reintentar'))}</span></button></div>
      <div class="sk-proc-acc"><button class="btn" data-sk="proc-descartar">${I.papelera}<span>${esc(texto('soulseek.procesar.descartar'))}</span></button></div>`;
  }
  const ed = carga.ed;
  return `<div class="sk-proc-cab">
      ${htmlArte(id, ed)}
      <div class="sk-proc-campos">
        ${htmlCampo(id, 'artista', ed.artista)}
        ${htmlCampo(id, 'disco', ed.disco)}
        ${htmlCampo(id, 'anio', ed.anio, ' inputmode="numeric" maxlength="4"')}
        ${origen}
        ${htmlAvisos(ed)}
        ${htmlAvisoTrabajo(trabajo)}
      </div>
    </div>
    <div class="sk-proc-car-panel"${carga.caratulas ? '' : ' hidden'}>${htmlPanelCaratulas(carga.caratulas, ed.caratulaElegida)}</div>
    ${htmlPistas(ed)}
    <div class="sk-destino-sitio">${htmlDestinoTarjeta(id, ed)}</div>
    <div class="ed-error sk-proc-error" role="alert" hidden></div>
    ${htmlAcciones(id)}`;
}

function htmlTarjeta(trabajo) {
  return `<li class="sk-proc-tarjeta" id="proc-${esc(trabajo.id)}" data-id="${esc(trabajo.id)}">${htmlCuerpoTarjeta(trabajo)}</li>`;
}

function htmlVacio() {
  return `<div class="nada"><p>${esc(texto('soulseek.procesar.vacio'))}</p><p class="sk-sub">${esc(texto('soulseek.procesar.vacioAyuda'))}</p><a class="accion" href="${href(RUTA_BUSCAR)}">${I.buscar}<span>${esc(texto('soulseek.procesar.irBuscar'))}</span></a></div>`;
}

// ---------------------------------------------------------------- pintado

const pendientes = () => pendientesProcesar(soulseekAhora().trabajos);

/* Pinta la lista. Si ya hay una, solo quita las tarjetas que salieron y añade
 * las nuevas: las demás no se tocan (conservan foco, error y desplazamiento). */
function pintarLista() {
  if (!contexto) return;
  const lista = pendientes();
  firma = lista.map((t) => t.id).join(',');
  const ul = contexto.sitio.querySelector('.sk-proc-lista');
  if (!ul || !lista.length) {
    contexto.sitio.innerHTML = lista.length
      ? `<section class="sk-proc"><ul class="sk-proc-lista">${lista.map(htmlTarjeta).join('')}</ul></section>`
      : htmlVacio();
  } else {
    const nuevos = new Set(lista.map((t) => String(t.id)));
    for (const tarjeta of [...ul.children]) if (!nuevos.has(tarjeta.dataset.id)) tarjeta.remove();
    const presentes = new Set([...ul.children].map((tarjeta) => tarjeta.dataset.id));
    for (const trabajo of lista) {
      if (presentes.has(String(trabajo.id))) continue;
      ul.insertAdjacentHTML('beforeend', htmlTarjeta(trabajo));
    }
  }
  resolverIr();
}

function pintarTarjeta(id) {
  const tarjeta = tarjetaDe(id);
  const trabajo = pendientes().find((t) => t.id === id);
  if (tarjeta && trabajo) tarjeta.innerHTML = htmlCuerpoTarjeta(trabajo);
}

function pintarDestino(id) {
  const tarjeta = tarjetaDe(id);
  const carga = cargas.get(id);
  const sitio = tarjeta && tarjeta.querySelector('.sk-destino-sitio');
  if (sitio && carga && carga.ed) sitio.innerHTML = htmlDestinoTarjeta(id, carga.ed);
}

function mostrarError(tarjeta, mensaje) {
  const caja = tarjeta && tarjeta.querySelector('.sk-proc-error');
  if (!caja) return;
  caja.textContent = mensaje;
  caja.hidden = !mensaje;
}

// ------------------------------------------------------------------- carga

/* Pide la propuesta de cada carpeta pendiente que aún no la tenga, de una en
 * una: el servidor consulta MusicBrainz y no conviene lanzarlas a la vez. */
async function cargarPendientes() {
  if (cargando) return;
  cargando = true;
  try {
    while (activo()) {
      const trabajo = pendientes().find((t) => !cargas.has(t.id));
      if (!trabajo) break;
      await cargarUna(trabajo.id);
    }
  } finally {
    cargando = false;
  }
}

async function cargarUna(id) {
  cargas.set(id, { estado: 'cargando' });
  pintarTarjeta(id);
  try {
    const propuesta = await soulseekApi.propuesta(id);
    cargas.set(id, { estado: 'listo', ed: edicionDePropuesta(propuesta, contextoBiblioteca(propuesta.artista)) });
  } catch (error) {
    console.warn('soulseek-procesar: could not read the proposal', error);
    cargas.set(id, { estado: 'error', error: error.message });
  }
  if (activo()) pintarTarjeta(id);
}

/* «Buscar carátula en internet»: pide las candidatas al servidor y las deja en
 * el panel, con su estado de carga, resultado o error. */
async function buscarCaratulas(id) {
  const carga = cargas.get(id);
  if (!carga || !carga.ed) return;
  if (carga.caratulas && carga.caratulas.estado === 'cargando') return;
  carga.caratulas = { estado: 'cargando' };
  pintarTarjeta(id);
  try {
    const { candidatas, avisos } = await buscarEnInternet(carga.ed.artista, carga.ed.disco);
    carga.caratulas = candidatas.length
      ? { estado: 'listo', lista: candidatas, avisos }
      : { estado: 'vacio' };
  } catch (error) {
    console.warn('soulseek-procesar: could not search covers', error);
    carga.caratulas = { estado: 'error', error: error.message };
  }
  if (activo()) pintarTarjeta(id);
}

/* Elegir una candidata: se marca y viaja en el POST de procesar (T41). */
function elegirCaratula(id, indice) {
  const carga = cargas.get(id);
  const c = carga && carga.caratulas && carga.caratulas.lista ? carga.caratulas.lista[indice] : null;
  if (!c) return;
  carga.ed.caratulaElegida = {
    origen: c.origen, rgmbid: c.rgmbid || '', url: c.url || '',
    miniatura: c.miniatura, ancho: c.ancho, alto: c.alto, kib: c.kib,
  };
  pintarTarjeta(id);
}

/* Volver a la carátula de la carpeta (o a la propuesta). */
function quitarCaratula(id) {
  const carga = cargas.get(id);
  if (!carga || !carga.ed) return;
  carga.ed.caratulaElegida = null;
  pintarTarjeta(id);
}

// ------------------------------------------------------ portada propia (T65)

/* El botón «Subir imagen» abre el selector escondido de la caja. */
function abrirSelectorImagen(id) {
  const tarjeta = tarjetaDe(id);
  const input = tarjeta && tarjeta.querySelector('.sk-proc-car-file');
  if (input) input.click();
}

/* ¿El fichero declara ser JPEG o PNG? El servidor lo valida por los bytes; para
 * lo demás (webp, gif) se recodifica antes de subirlo. */
function esJpegOPng(fichero) {
  return /image\/(jpe?g|png)/i.test(fichero.type || '') || /\.(jpe?g|png)$/i.test(fichero.name || '');
}

/* El fichero elegido con el botón o soltado encima: se decodifica y, si no es
 * cuadrado, pasa por «Encuadre» antes de subirlo, como en las playlists. Lo que
 * no sea JPEG ni PNG (webp, gif) se recodifica aunque sea cuadrado. */
async function subirCaratulaPropia(id, fichero) {
  const carga = cargas.get(id);
  if (!carga || !carga.ed || !fichero) return;
  if (!(fichero.type || '').startsWith('image/')) {
    toast(texto('soulseek.procesar.caratula.soloImagen'), { error: true });
    return;
  }
  let media;
  try {
    media = await decodificarImagen(fichero);
  } catch (error) {
    console.warn('soulseek-procesar: could not decode the image', error);
    toast(texto('soulseek.procesar.caratula.soloImagen'), { error: true });
    return;
  }
  if (!activo()) { URL.revokeObjectURL(media.url); return; }
  if (!necesitaEncuadre(media.w, media.h)) {
    if (esJpegOPng(fichero)) {
      URL.revokeObjectURL(media.url);
      await enviarCaratulaPropia(id, fichero);
      return;
    }
    try {
      const jpeg = await recodificarCuadrada(media);
      URL.revokeObjectURL(media.url);
      await enviarCaratulaPropia(id, jpeg);
    } catch (error) {
      URL.revokeObjectURL(media.url);
      console.warn('soulseek-procesar: could not re-encode the image', error);
      toast(texto('soulseek.procesar.caratula.soloImagen'), { error: true });
    }
    return;
  }
  abrirEncuadreDeLista(media, {
    item: { title: carga.ed.disco, leafCount: carga.ed.pistas.length },
    alBlob: async (blob) => { URL.revokeObjectURL(media.url); await enviarCaratulaPropia(id, blob); },
    alCancelar: () => URL.revokeObjectURL(media.url),
  });
}

/* Sube la imagen y la deja como la carátula elegida: la propuesta pasa a
 * «propia» y, al procesar, gana al arte de la carpeta y a la búsqueda. El
 * `caratulaV` cambia la URL de la miniatura para que no se quede la vieja. */
async function enviarCaratulaPropia(id, fichero) {
  const carga = cargas.get(id);
  if (!carga || !carga.ed) return;
  try {
    carga.ed.caratula = await soulseekApi.caratulaPropia(id, fichero);
    carga.ed.caratulaElegida = null;
    carga.ed.caratulaV = Date.now();
  } catch (error) {
    console.warn('soulseek-procesar: could not upload the own cover', error);
    toast(error.message, { error: true });
    return;
  }
  if (activo()) pintarTarjeta(id);
  toast(texto('soulseek.procesar.caratula.propiaLista'));
}

function alCambioFichero(e) {
  const input = e.target.closest && e.target.closest('.sk-proc-car-file');
  const tarjeta = e.target.closest && e.target.closest('.sk-proc-tarjeta');
  if (!input || !tarjeta) return;
  const fichero = input.files && input.files[0];
  input.value = '';
  if (fichero) subirCaratulaPropia(tarjeta.dataset.id, fichero);
}

/* La caja de la portada se resalta al arrastrar una imagen encima, como la
 * carátula de una playlist (tarea 43). */
function cajaDeArrastre(e) {
  const caja = e.target.closest && e.target.closest('.sk-proc-arte');
  const imagen = esArrastreDeImagen(e.dataTransfer && e.dataTransfer.types, e.dataTransfer && e.dataTransfer.items);
  return caja && imagen ? caja : null;
}

function alEntrarArrastre(e) {
  const caja = cajaDeArrastre(e);
  if (!caja) return;
  e.preventDefault();
  caja.classList.add('soltando');
}

function alSobreArrastre(e) {
  const caja = cajaDeArrastre(e);
  if (!caja) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
  caja.classList.add('soltando', 'encima');
}

function alSalirArrastre(e) {
  const caja = e.target.closest && e.target.closest('.sk-proc-arte');
  if (!caja) return;
  if (e.relatedTarget && caja.contains(e.relatedTarget)) return;
  caja.classList.remove('soltando', 'encima');
}

function alSoltarArrastre(e) {
  const caja = cajaDeArrastre(e);
  if (!caja) return;
  e.preventDefault();
  caja.classList.remove('soltando', 'encima');
  const tarjeta = caja.closest('.sk-proc-tarjeta');
  const fichero = e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0];
  if (tarjeta && fichero) subirCaratulaPropia(tarjeta.dataset.id, fichero);
}

/* Cada sondeo: si cambió el conjunto de carpetas pendientes, se repinta la
 * lista y se leen las nuevas; si no, no se toca nada (hay formularios a medias). */
function alSondeo() {
  if (!activo()) return;
  const lista = pendientes();
  const ids = new Set(lista.map((t) => t.id));
  for (const id of [...cargas.keys()]) if (!ids.has(id)) cargas.delete(id);
  if (lista.map((t) => t.id).join(',') === firma) return;
  pintarLista();
  cargarPendientes();
}

// ------------------------------------------------------------------ edición

function edicionDe(id) {
  const carga = cargas.get(id);
  return carga && carga.estado === 'listo' ? carga.ed : null;
}

function alEntrada(e) {
  const tarjeta = e.target.closest('.sk-proc-tarjeta');
  if (!tarjeta) return;
  const id = tarjeta.dataset.id;
  const ed = edicionDe(id);
  if (!ed) return;
  mostrarError(tarjeta, '');
  if (e.target.id === idCampo(id)) {
    ed.nombreCarpeta = e.target.value;
    ed.nombreEditado = true;
    return;
  }
  const campo = e.target.dataset ? e.target.dataset.campo : null;
  if (!campo) return;
  if (e.target.dataset.pista !== undefined) ed.pistas[Number(e.target.dataset.pista)][campo] = e.target.value;
  else ed[campo] = e.target.value;
}

/* Al terminar de editar artista, disco o año se recalculan nombre y destino. */
function alCambio(e) {
  const tarjeta = e.target.closest('.sk-proc-tarjeta');
  const campo = e.target.dataset ? e.target.dataset.campo : null;
  if (!tarjeta || !['artista', 'disco', 'anio'].includes(campo) || e.target.dataset.pista !== undefined) return;
  const id = tarjeta.dataset.id;
  const carga = cargas.get(id);
  if (!carga || !carga.ed) return;
  carga.ed = reproponerEdicion(carga.ed, contextoBiblioteca(carga.ed.artista));
  pintarDestino(id);
}

// ------------------------------------------------------------------ acciones

/* Guarda con qué tocó el usuario la miniatura. El ratón no abre con un clic
 * suelto: el segundo clic del doble caería en el velo y cerraría el visor. */
function alPuntero(e) {
  const boton = e.target.closest && e.target.closest('.sk-proc-ampliar');
  if (boton) ultimoPuntero = e.pointerType || '';
}

/* Abre el visor de la tarjeta de la miniatura pulsada. */
function abrirVisorDe(tarjeta) {
  if (!tarjeta) return;
  const ed = edicionDe(tarjeta.dataset.id);
  if (ed) abrirVisor(ed, { id: tarjeta.dataset.id });
}

function alDobleClic(e) {
  const boton = e.target.closest && e.target.closest('.sk-proc-ampliar');
  if (!boton || ultimoPuntero !== 'mouse') return;
  abrirVisorDe(boton.closest('.sk-proc-tarjeta'));
}

function alClic(e) {
  const tarjeta = e.target.closest('.sk-proc-tarjeta');
  if (!tarjeta) return;
  const id = tarjeta.dataset.id;
  const candidata = e.target.closest('[data-car-idx]');
  if (candidata) { elegirCaratula(id, Number(candidata.dataset.carIdx)); return; }
  if (e.target.closest('[data-car-reintentar]')) { buscarCaratulas(id); return; }
  const marca = e.target.closest('[data-sk]');
  const accion = marca ? marca.dataset.sk : null;
  if (accion === 'proc-caratula-ampliar') {
    if (e.detail === 0 || ultimoPuntero !== 'mouse') abrirVisorDe(tarjeta);
    return;
  }
  if (accion === 'proc-procesar') { procesar(id, tarjeta); return; }
  if (accion === 'proc-descartar') { descartar(id); return; }
  if (accion === 'proc-reintentar') { cargarUna(id); return; }
  if (accion === 'proc-caratula') { buscarCaratulas(id); return; }
  if (accion === 'proc-caratula-subir') { abrirSelectorImagen(id); return; }
  if (accion === 'proc-caratula-volver') { quitarCaratula(id); return; }
  if (accion === 'elegir-destino') { elegirDestino(id); return; }
  const chip = e.target.closest('.sk-chip');
  if (chip) alChip(id, chip);
}

function alChip(id, chip) {
  const ed = edicionDe(id);
  if (!ed) return;
  if (chip.closest('.sk-nombre')) {
    ed.nombreCarpeta = chip.textContent.trim();
    ed.nombreEditado = false;
  } else {
    const grupo = chip.closest('.sk-chips');
    const botones = grupo ? [...grupo.querySelectorAll('.sk-chip')] : [];
    const alternativa = (ed.sugerencia.alternativas || [])[botones.indexOf(chip)];
    if (!alternativa) return;
    ed.destino = alternativa.ruta;
    ed.destinoTocado = true;
    guardarUltimaCarpeta(alternativa.ruta);
  }
  pintarDestino(id);
}

async function elegirDestino(id) {
  const ed = edicionDe(id);
  if (!ed) return;
  const ruta = await abrirMover([], {
    elegir: {
      titulo: texto('soulseek.destino.elegirTitulo'),
      boton: texto('soulseek.destino.elegirEsta'),
      inicial: ed.destino,
    },
  });
  if (!ruta) return;
  ed.destino = ruta;
  ed.destinoTocado = true;
  guardarUltimaCarpeta(ruta);
  if (activo()) pintarDestino(id);
}

async function procesar(id, tarjeta) {
  const ed = edicionDe(id);
  if (!ed || enviando.has(id)) return;
  const error = errorProcesar(ed);
  if (error) { mostrarError(tarjeta, texto(error.clave, error.datos)); return; }
  enviando.add(id);
  pintarTarjeta(id);
  try {
    await soulseekApi.procesar(id, cuerpoProcesar(ed));
  } catch (fallo) {
    console.warn('soulseek-procesar: could not process the folder', fallo);
    enviando.delete(id);
    if (activo()) { pintarTarjeta(id); mostrarError(tarjetaDe(id), fallo.message); }
    return;
  }
  enviando.delete(id);
  toast(texto('soulseek.procesar.enviado', { disco: ed.disco }));
  await refrescarSoulseek();
}

async function descartar(id) {
  const trabajo = pendientes().find((t) => t.id === id);
  if (!trabajo || enviando.has(id)) return;
  const confirmado = await confirmModal({
    title: texto('soulseek.procesar.descartarTitulo'),
    message: texto('soulseek.procesar.descartarTexto', { carpeta: (trabajo.fuente && trabajo.fuente.carpeta) || trabajo.disco || '' }),
    okLabel: texto('soulseek.procesar.descartarSi'),
    cancelLabel: texto('soulseek.procesar.descartarNo'),
    danger: true,
  });
  if (!confirmado) return;
  try {
    await soulseekApi.quitarTrabajo(id);
  } catch (error) {
    console.warn('soulseek-procesar: could not discard the folder', error);
    toast(error.message, { error: true });
    return;
  }
  cargas.delete(id);
  toast(texto('soulseek.procesar.descartada'));
  await refrescarSoulseek();
}
