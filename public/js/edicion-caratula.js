// Diálogo «Cambiar carátula» de Edición (docs/modulos/edicion-grafico.md §E):
// la carátula de ahora y la nueva lado a lado, que hacen de confirmación porque
// sustituirla no se deshace. La nueva sale de un fichero (elegido o soltado) o
// de la búsqueda de carátulas por internet.

import { edicionApi } from './edicion-api.js';
import { buscarCaratulas, htmlPanelCaratulas } from './caratulas-internet.js';
import { errorDeImagen } from './edicion-utiles.js';
import { lanzarOperacion } from './edicion-operaciones.js';
import { openModal, toast } from './ui.js';
import { state, artistLabel } from './store.js';
import { imgUrl } from './api.js';
import { texto } from './idiomas.js';
import { esc, fmtSize } from './fmt.js';
import { I } from './icons.js';

const TAMANO_ACTUAL = 500;
const FICHERO_CARATULA = 'cover.jpg';
// Clave de texto del verbo para `lanzarOperacion` (`edicion.op.verboGuardar`),
// no un texto visible.
const VERBO_GUARDAR = 'edicion.op.verboGuardar';

const tx = (clave, datos) => esc(texto(clave, datos));

function htmlDialogo(actual) {
  const imagen = actual
    ? `<img src="${esc(actual)}" alt="${tx('edicion.caratula.actualAlt')}">`
    : `<span class="ed-car-vacia">${I.disco}</span>`;
  return `<h3>${tx('edicion.caratula.dlgTitulo')}</h3>
    <div class="ed-error" role="alert" hidden></div>
    <div class="ed-car-par">
      <figure class="ed-car"><div class="ed-car-img">${imagen}</div>
        <figcaption>${tx('edicion.caratula.ahora')}${actual ? '' : ` · ${tx('edicion.caratula.sin')}`}</figcaption></figure>
      <span class="ed-car-flecha" aria-hidden="true">→</span>
      <figure class="ed-car nueva">
        <div class="ed-car-img ed-car-zona" tabindex="0" role="button" aria-label="${tx('edicion.caratula.zonaAria')}">
          ${I.imagen}<span>${tx('edicion.caratula.zona')}</span></div>
        <figcaption>${tx('edicion.caratula.nueva')} <span class="num ed-car-dim"></span></figcaption>
      </figure>
    </div>
    <div class="ed-car-origen">
      <button class="accion" type="button" data-car="elegir">${I.subir}<span>${tx('edicion.caratula.menuElegir')}</span></button>
      <button class="accion" type="button" data-car="internet">${I.buscar}<span>${tx('edicion.caratula.menuInternet')}</span></button>
    </div>
    <div class="ed-car-internet" hidden></div>
    <p class="ed-aviso peligro" data-aviso></p>
    <div class="modal-actions">
      <button class="btn" type="button" data-car="cancelar">${tx('edicion.pie.cancelar')}</button>
      <button class="btn primary" type="button" data-car="sustituir" disabled>${tx('edicion.caratula.sustituir')}</button>
    </div>`;
}

function textoDeAviso(hayActual, ficheros) {
  const datos = { n: ficheros, fichero: FICHERO_CARATULA };
  return hayActual ? texto('edicion.caratula.aviso', datos) : texto('edicion.caratula.avisoSin', datos);
}

export function abrirCaratula(bk) {
  if (document.querySelector('.modal.ed-caratula-dlg')) return;
  const album = state.albumByKey.get(bk) || state.albumByKey.get(String(bk)) || state.albumByKey.get(Number(bk));
  const miniatura = album && album.th ? imgUrl(album.th, TAMANO_ACTUAL) : '';
  const estado = { eleccion: null, urlLocal: null, ocupado: false, ficheros: 0, hayActual: !!miniatura, album, busqueda: null };
  openModal(htmlDialogo(miniatura), {
    onOpen(modal, cerrar) {
      modal.classList.add('ed-caratula-dlg');
      const cerrarTodo = () => {
        if (estado.urlLocal) URL.revokeObjectURL(estado.urlLocal);
        cerrar();
      };
      vincular(modal, bk, estado, cerrarTodo);
      cargarDatos(modal, bk, estado);
    },
    onCancel() {
      if (estado.urlLocal) URL.revokeObjectURL(estado.urlLocal);
    },
  });
}

async function cargarDatos(modal, bk, estado) {
  const aviso = modal.querySelector('[data-aviso]');
  aviso.innerHTML = `${I.imagen}<span>${esc(textoDeAviso(estado.hayActual, '…'))}</span>`;
  try {
    const disco = await edicionApi.disco(bk);
    estado.ficheros = disco.pistas.filter((pista) => pista.editable).length;
    estado.hayActual = estado.hayActual || !!disco.caratula;
  } catch (error) {
    if (modal.isConnected) mostrarError(modal, texto('edicion.error.leer', { error: error.message }));
    return;
  }
  if (!modal.isConnected) return;
  aviso.classList.toggle('peligro', estado.hayActual);
  aviso.innerHTML = `${I.imagen}<span>${esc(textoDeAviso(estado.hayActual, estado.ficheros))}</span>`;
}

function mostrarError(modal, mensaje) {
  const bloque = modal.querySelector('.ed-error');
  bloque.innerHTML = `${I.x}<div>${esc(mensaje)}</div>`;
  bloque.hidden = false;
}

/* Deja la nueva elegida en su cuadro, con sus píxeles y su peso si es fichero. */
function mostrarNueva(modal, url, peso) {
  const zona = modal.querySelector('.ed-car-zona');
  zona.classList.remove('no');
  zona.innerHTML = `<img src="${esc(url)}" alt="${tx('edicion.caratula.nuevaAlt')}">`;
  const dimension = modal.querySelector('.ed-car-dim');
  dimension.textContent = '';
  zona.querySelector('img').addEventListener('load', (e) => {
    const medidas = `${e.target.naturalWidth} × ${e.target.naturalHeight}`;
    dimension.textContent = peso ? `${medidas} · ${fmtSize(peso)}` : medidas;
  });
  modal.querySelector('[data-car="sustituir"]').disabled = false;
}

function elegirFichero(modal, estado, fichero) {
  const error = errorDeImagen(fichero);
  if (error) {
    modal.querySelector('.ed-car-zona').classList.add('no');
    toast(texto(error.clave, error.datos), { error: true });
    return;
  }
  if (estado.urlLocal) URL.revokeObjectURL(estado.urlLocal);
  estado.urlLocal = URL.createObjectURL(fichero);
  estado.eleccion = { tipo: 'fichero', fichero };
  mostrarNueva(modal, estado.urlLocal, fichero.size);
  quitarMarca(modal);
}

function quitarMarca(modal) {
  for (const boton of modal.querySelectorAll('.car-op')) boton.setAttribute('aria-pressed', 'false');
}

function abrirSelector(modal, estado) {
  const entrada = document.createElement('input');
  entrada.type = 'file';
  entrada.accept = 'image/jpeg,image/png';
  entrada.addEventListener('change', () => {
    if (entrada.files && entrada.files[0] && modal.isConnected) elegirFichero(modal, estado, entrada.files[0]);
  });
  entrada.click();
}

// ------------------------------------------------------------------ internet

/* La candidata que está marcada, para que el panel la pinte con aria-pressed. */
function elegidaDe(estado) {
  return estado.eleccion && estado.eleccion.tipo === 'internet' ? estado.eleccion.candidata : null;
}

function pintarPanel(modal, estado) {
  const rejilla = modal.querySelector('.ed-car-internet');
  if (!rejilla) return;
  rejilla.innerHTML = htmlPanelCaratulas(estado.busqueda, elegidaDe(estado));
  // Una miniatura que no carga se quita, como hacía la rejilla de MusicBrainz.
  for (const imagen of rejilla.querySelectorAll('.car-op img')) {
    imagen.addEventListener('error', () => imagen.closest('li').remove());
  }
}

/* Busca en MusicBrainz, iTunes y Deezer con el artista y el título del disco y
 * deja el panel con su estado de carga, resultado o error. */
async function buscarInternet(modal, estado) {
  const rejilla = modal.querySelector('.ed-car-internet');
  rejilla.hidden = false;
  estado.busqueda = { estado: 'cargando' };
  pintarPanel(modal, estado);
  const album = estado.album;
  try {
    const { candidatas, avisos } = await buscarCaratulas(album ? artistLabel(album) : '', album ? album.t : '');
    estado.busqueda = candidatas.length
      ? { estado: 'listo', lista: candidatas, avisos }
      : { estado: 'vacio' };
  } catch (error) {
    console.warn('edicion-caratula: could not search covers', error);
    estado.busqueda = { estado: 'error', error: error.message };
  }
  if (modal.isConnected) pintarPanel(modal, estado);
}

/* Elegir una candidata la marca y la pinta en «Nueva»; las medidas salen
 * solas al cargar la miniatura. */
function elegirCandidata(modal, estado, indice) {
  const lista = estado.busqueda && estado.busqueda.lista;
  const candidata = lista && lista[indice];
  if (!candidata) return;
  if (estado.urlLocal) URL.revokeObjectURL(estado.urlLocal);
  estado.urlLocal = null;
  estado.eleccion = { tipo: 'internet', candidata };
  pintarPanel(modal, estado);
  mostrarNueva(modal, candidata.miniatura, 0);
}

// -------------------------------------------------------------------- sustituir

function sustituir(modal, bk, estado, cerrarTodo) {
  const { eleccion } = estado;
  if (!eleccion || estado.ocupado) return;
  estado.ocupado = true;
  const boton = modal.querySelector('[data-car="sustituir"]');
  modal.querySelector('.ed-error').hidden = true;
  boton.disabled = true;
  boton.innerHTML = `<span class="spinner"></span>${tx('edicion.caratula.sustituyendo')}`;
  lanzarOperacion({
    enCurso: texto('edicion.op.caratula'),
    verbo: VERBO_GUARDAR,
    pedir: () => {
      if (eleccion.tipo === 'fichero') return edicionApi.caratulaFichero(bk, eleccion.fichero);
      const c = eleccion.candidata;
      return edicionApi.caratulaInternet(bk, { origen: c.origen, rgmbid: c.rgmbid, url: c.url });
    },
    listo: () => texto('edicion.op.listoCaratula'),
    ocupar: { tipo: 'disco', clave: bk },
    alResponder: () => { estado.ocupado = false; cerrarTodo(); },
    alFallar: (error) => {
      estado.ocupado = false;
      if (!modal.isConnected) return;
      boton.disabled = false;
      boton.textContent = texto('edicion.caratula.sustituir');
      mostrarError(modal, error.message);
    },
  }).catch((error) => console.error('edicion-caratula: the operation failed', error));
}

// ----------------------------------------------------------------------- eventos

const arrastraFicheros = (e) => !!e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');

function vincular(modal, bk, estado, cerrarTodo) {
  const zona = modal.querySelector('.ed-car-zona');
  const acciones = {
    elegir: () => abrirSelector(modal, estado),
    internet: () => buscarInternet(modal, estado),
    cancelar: () => { if (!estado.ocupado) cerrarTodo(); },
    sustituir: () => sustituir(modal, bk, estado, cerrarTodo),
  };
  modal.addEventListener('click', (e) => {
    const candidata = e.target.closest('[data-car-idx]');
    if (candidata) { elegirCandidata(modal, estado, Number(candidata.dataset.carIdx)); return; }
    if (e.target.closest('[data-car-reintentar]')) { buscarInternet(modal, estado); return; }
    if (e.target.closest('.ed-car-zona')) { abrirSelector(modal, estado); return; }
    const boton = e.target.closest('[data-car]');
    if (boton && !boton.disabled) acciones[boton.dataset.car]();
  });
  zona.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); abrirSelector(modal, estado); }
  });
  // En todo el diálogo: soltar una imagen fuera de la zona no debe abrirla en la pestaña.
  modal.addEventListener('dragover', (e) => {
    if (!arrastraFicheros(e)) return;
    e.preventDefault();
    zona.classList.toggle('encima', !!e.target.closest('.ed-car-zona'));
  });
  modal.addEventListener('dragleave', (e) => {
    if (!e.relatedTarget || !zona.contains(e.relatedTarget)) zona.classList.remove('encima');
  });
  modal.addEventListener('drop', (e) => {
    if (!arrastraFicheros(e)) return;
    e.preventDefault();
    zona.classList.remove('encima');
    const fichero = e.dataTransfer.files[0];
    if (fichero && e.target.closest('.ed-car-zona') && !estado.ocupado) elegirFichero(modal, estado, fichero);
  });
}
