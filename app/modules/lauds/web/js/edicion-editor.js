// Editor de disco de Edición: el diálogo `.modal.ed-editor` con sus tres pasos
// (editar, «Rellenar desde MusicBrainz» y «Revisar cambios»), la tabla de
// pistas tipo hoja, la carátula por arrastre y el guardado. El modelo y sus
// transformaciones viven en edicion-hoja.js (puro); aquí solo hay DOM.
//
// Solo hay un editor abierto como mucho. Esc y el clic en el fondo los atiende
// este módulo antes que `openModal` (con guardas puestas en la fase de captura
// y registradas ANTES de abrirlo), porque `openModal` cierra siempre y aquí
// hay que preguntar por los cambios o esperar al guardado.

import { edicionApi, mbApi, urlCaratulaMb } from './edicion-api.js';
import { discoPorClave, errorDeImagen, partesRelativas } from './edicion-utiles.js';
import { abrirBorrarDisco, abrirBorrarPistas } from './edicion-borrar.js';
import { lanzarOperacion, MS_HECHO } from './edicion-operaciones.js';
import * as H from './edicion-hoja.js';
import { openModal, openMenu, closeCtx, toast } from './ui.js';
import { state, tracksOf } from './store.js';
import { imgUrl } from './api.js';
import { texto, plural } from './idiomas.js';
import { esc, fmtNum } from './fmt.js';
import { I } from './icons.js';
import { hashActual, ir } from './direccion.js';

const MS_DESPACIO = 4000;     // MusicBrainz tarda: se avisa a los 4 s
const MS_EN_COLA = 2000;      // guardando sin respuesta a los 2 s: hay otra operación delante
const TAMANO_PORTADA_LISTA = 250;
const TAMANO_PORTADA_CABECERA = 500;
const SEPARADOR_RUTA = ' › ';
const PREFIJO_DISCO = 'disco.';
// Clave de texto del verbo para `lanzarOperacion`; no es un texto visible.
const VERBO_GUARDAR = 'edicion.op.verboGuardar';
const PREFIJO_ALBUM = '#/album/';
const ANCHO_MINIMO_MENU = 220;   // px
const SEPARACION_MENU = 4;       // px entre el botón y su menú

const ETIQUETA_COLUMNA = {
  disco: 'edicion.editor.disco',
  numero: 'edicion.editor.numero',
  titulo: 'edicion.editor.titulo',
  artista: 'edicion.editor.artista',
};
const ETIQUETA_CAMPO = {
  titulo: 'edicion.editor.titulo',
  artista: 'edicion.editor.artistaAlbum',
  anio: 'edicion.editor.anio',
  genero: 'edicion.editor.genero',
};

let abierto = null;

const tx = (clave, datos) => esc(texto(clave, datos));

// ------------------------------------------------------------ vida del editor

function vivo(ed) {
  if (!ed.modal) return true;
  if (ed.modal.isConnected) return true;
  liberar(ed);
  return false;
}

export function editorAbierto() {
  return abierto && vivo(abierto) ? abierto.bk : null;
}

function liberar(ed) {
  ed.quitarGuardas();
  if (ed.urlLocal) URL.revokeObjectURL(ed.urlLocal);
  ed.urlLocal = null;
  clearTimeout(ed.temporizadorHecho);
  clearTimeout(ed.temporizadorCola);
  if (abierto === ed) abierto = null;
}

function cerrarEditor(ed) {
  const enPantalla = !!ed.modal && ed.modal.isConnected;
  liberar(ed);
  if (enPantalla) ed.cerrarModal();
}

export function cerrarSiApagado() {
  if (!abierto) return;
  const ed = abierto;
  const enPantalla = vivo(ed);
  if (!enPantalla) return;
  cerrarEditor(ed);
  toast(texto('edicion.modulo.apagadoEditor'));
}

function intentarCerrar(ed) {
  if (ed.guardando || ed.descartando) return;
  if (ed.hoja && H.contarCambios(ed.hoja) > 0) mostrarDescartar(ed);
  else cerrarEditor(ed);
}

// ------------------------------------------------------------------ apertura

const albumDe = (bk) => discoPorClave(state.albumByKey, bk);

const raicesDeLaBiblioteca = () => {
  const seccion = state.indexMeta && state.indexMeta.section;
  return (seccion && seccion.locations) || [];
};

const rutaRelativa = (absoluta) => (absoluta ? partesRelativas(absoluta, raicesDeLaBiblioteca()).join(SEPARADOR_RUTA) : '');

export function abrirEditor(bk, { paso } = {}) {
  if (editorAbierto() !== null) return;
  const album = albumDe(bk);
  const ed = {
    bk, album, titulo: album ? album.t : '',
    miniatura: album && album.th ? imgUrl(album.th, 300) : '',
    pasoInicial: paso, paso: 'editar',
    hoja: null, disco: null, modal: null, cerrarModal: null,
    guardando: false, descartando: false, porRaton: false,
    urlLocal: null, ficheroLocal: null,
    cuerpo: null, pie: null, cuerpoPaso: null, piePaso: null,
    celdas: [], filas: [], camposDisco: [],
    ultimaCelda: null, valorEntrada: '', mb: null,
    temporizadorHecho: null, temporizadorCola: null,
  };
  abierto = ed;
  instalarGuardas(ed);
  openModal(htmlEsqueleto(ed), {
    onOpen(modal, cerrar) {
      ed.modal = modal;
      ed.cerrarModal = cerrar;
      ed.cuerpo = modal.querySelector('.ed-cuerpo');
      modal.classList.add('ed-editor');
      modal.dataset.paso = 'editar';
      modal.setAttribute('role', 'dialog');
      modal.setAttribute('aria-modal', 'true');
      modal.setAttribute('aria-labelledby', 'ed-titulo');
      vincular(ed);
      cargarDisco(ed);
    },
  });
}

/* Esc y fondo: se atienden antes que openModal y se le quita la palabra. */
function instalarGuardas(ed) {
  const raiz = document.getElementById('modal-root');
  const alTeclear = (e) => {
    if (!vivo(ed)) return;
    if (conControl(e) && e.key.toLowerCase() === 'z') {
      // Con el editor vivo, el Ctrl+Z no llega a la pila de deshacer.js; el
      // deshacer nativo del campo sigue funcionando (no se anula la tecla).
      e.stopImmediatePropagation();
      return;
    }
    if (e.key !== 'Escape') return;
    e.stopImmediatePropagation();
    e.preventDefault();
    escapar(ed);
  };
  const alPulsarFondo = (e) => {
    if (e.target !== raiz || !vivo(ed)) return;
    e.stopImmediatePropagation();
    intentarCerrar(ed);
  };
  document.addEventListener('keydown', alTeclear, true);
  raiz.addEventListener('pointerdown', alPulsarFondo);
  ed.quitarGuardas = () => {
    document.removeEventListener('keydown', alTeclear, true);
    raiz.removeEventListener('pointerdown', alPulsarFondo);
  };
}

function escapar(ed) {
  const menus = document.getElementById('ctx-root');
  if (menus && menus.childElementCount > 0) { closeCtx(); return; }
  if (ed.guardando) return;
  if (ed.descartando) { cancelarDescarte(ed); return; }
  const activo = document.activeElement;
  if (activo && ed.modal && ed.modal.contains(activo) && activo.classList.contains('ed-celda')
    && activo.value !== ed.valorEntrada) {
    activo.value = ed.valorEntrada;
    activo.dispatchEvent(new Event('input', { bubbles: true }));
    return;
  }
  intentarCerrar(ed);
}

function htmlEsqueleto(ed) {
  const absoluta = ed.album ? ed.album.f || '' : '';
  const imagen = ed.miniatura ? `<img src="${esc(ed.miniatura)}" alt="">` : `<span class="vacia">${I.disco}</span>`;
  const pistas = ed.album ? tracksOf(ed.bk).length : 0;
  return `<header class="ed-cab">
      <button class="ed-caratula" type="button" data-ed="cover" aria-haspopup="menu" aria-expanded="false" aria-label="${tx('edicion.editor.cambiarCaratula')}">
        ${imagen}<span class="ed-insignia nueva" hidden>${tx('edicion.caratula.nueva')}</span>
        <span class="ed-caratula-velo" aria-hidden="true">${I.imagen}<span>${tx('edicion.editor.cambiar')}</span></span>
      </button>
      <div class="ed-cab-txt">
        <div class="rotulo">${tx('edicion.editor.rotulo')}</div>
        <h3 class="ed-cab-titulo" id="ed-titulo">${esc(ed.titulo)}</h3>
        <div class="ed-ruta" title="${esc(absoluta)}"><bdi>${esc(rutaRelativa(absoluta))}</bdi></div>
      </div>
      <button class="icono-btn ed-cerrar" type="button" data-ed="close" aria-label="${tx('edicion.editor.cerrar')}" title="${tx('edicion.editor.cerrar')} (Esc)">${I.x}</button>
    </header>
    <div class="ed-cuerpo"><div class="cargando"><span class="giro"></span><span>${tx('edicion.cargando.etiquetas', { n: fmtNum(pistas) })}</span></div></div>
    <div class="ed-soltar" hidden role="presentation">
      <div class="ed-soltar-in">${I.imagen}<strong>${tx('edicion.caratula.soltar')}</strong><span>${tx('edicion.caratula.soltarPie')}</span></div>
    </div>`;
}

async function cargarDisco(ed) {
  let disco;
  try {
    disco = await edicionApi.disco(ed.bk);
  } catch (error) {
    if (vivo(ed)) pintarErrorDeCarga(ed, error);
    return;
  }
  if (!vivo(ed)) return;
  ed.disco = disco;
  ed.hoja = H.hojaDe(disco);
  const ruta = ed.modal.querySelector('.ed-ruta');
  ruta.title = disco.carpeta;
  ruta.querySelector('bdi').textContent = rutaRelativa(disco.carpeta);
  pintarEditar(ed);
  if (ed.pasoInicial === 'mb') pasarMb(ed, { caratula: true });
  else document.getElementById('ed-titulo-disco').focus();
}

function pintarErrorDeCarga(ed, error) {
  ed.cuerpo.innerHTML = `<div class="nada">${I.x}<div>${tx('edicion.error.leer', { error: error.message })}</div>
    <div class="modal-actions"><button class="btn" type="button" data-ed="retry-load">${tx('edicion.mb.reintentar')}</button>
    <button class="btn" type="button" data-ed="close">${tx('edicion.editor.cerrar')}</button></div></div>`;
  ed.cuerpo.querySelector('[data-ed="close"]').focus();
}

// ---------------------------------------------------------------- paso editar

function htmlCampoDisco(ed, campo, id, extra = '') {
  const varios = (ed.hoja.original.variosValores || []).includes(campo);
  const marca = varios
    ? ` placeholder="${tx('edicion.editor.varios')}" title="${tx('edicion.editor.variosTitulo')}"`
    : '';
  const lista = campo === 'genero' ? ' list="ed-generos"' : '';
  const clase = campo === 'anio' ? ' class="num"' : '';
  return `<div class="field">
      <label for="${id}">${tx(ETIQUETA_CAMPO[campo])}<span class="ed-cambio-punto" hidden></span><span class="vh" hidden> ${tx('edicion.editor.cambiado')}</span></label>
      <input type="text" id="${id}" data-campo="${campo}" value="${esc(ed.hoja.disco[campo])}"${marca}${lista}${clase}${extra}>
    </div>`;
}

function generosDeLaBiblioteca() {
  const generos = new Set();
  for (const album of state.albums) for (const genero of album._g || []) generos.add(genero);
  return [...generos].sort();
}

function htmlAvisoNoEditables(ed) {
  const aviso = H.avisoNoEditables(ed.hoja.pistas);
  if (!aviso) return '';
  const datos = { formato: aviso.formato };
  const frase = aviso.clave === 'edicion.plex.todo' ? texto(aviso.clave, datos) : plural(aviso.clave, aviso.n, datos);
  return `<p class="ed-aviso">${I.candado}<span>${esc(frase)}</span></p>`;
}

function htmlFilaPista(ed, pista, i) {
  const celda = (columna) => {
    const numerica = columna === 'disco' || columna === 'numero';
    const etiqueta = texto('edicion.editor.celda', { columna: texto(ETIQUETA_COLUMNA[columna]), n: i + 1 });
    return `<td data-rotulo="${tx(ETIQUETA_COLUMNA[columna])}"><input type="text" class="ed-celda${numerica ? ' num' : ''}" data-fila="${i}" data-col="${columna}"${numerica ? ' inputmode="numeric"' : ''} enterkeyhint="next" aria-label="${esc(etiqueta)}" value="${esc(pista[columna])}"></td>`;
  };
  const candado = pista.editable ? '' : `<span class="ed-candado" title="${tx('edicion.plex.fila', { formato: pista.formato })}">${I.candado}</span>`;
  const borrar = `<button class="ed-borrar-pista" type="button" data-ed="borrar-pista" data-clave="${esc(pista.clave)}" aria-label="${tx('edicion.editor.borrarPista')}" title="${tx('edicion.editor.borrarPista')}">${I.papelera}</button>`;
  return `<tr class="ed-pista${pista.editable ? '' : ' no-editable'}" data-clave="${esc(pista.clave)}" title="${esc(pista.fichero)}">
      <td class="ed-marca"><span class="ed-punto" hidden></span>${candado}</td>
      ${H.COLUMNAS.map(celda).join('')}
      <td class="ed-fichero c-fichero"><bdi>${esc(pista.fichero)}</bdi></td>
      <td class="ed-borrar">${borrar}</td>
    </tr>`;
}

function htmlTabla(ed) {
  const { pistas } = ed.hoja;
  const variosDiscos = new Set(pistas.map((pista) => Number(pista.disco))).size > 1;
  let discoActual = null;
  const filas = pistas.map((pista, i) => {
    const separador = variosDiscos && Number(pista.disco) !== discoActual
      ? `<tr class="ed-sep-disco"><td colspan="7">${tx('edicion.editor.discoN', { n: Number(pista.disco) })}</td></tr>`
      : '';
    discoActual = Number(pista.disco);
    return separador + htmlFilaPista(ed, pista, i);
  });
  return `<table class="ed-tabla" aria-label="${tx('edicion.previa.grupoPistas')}" aria-describedby="ed-teclas">
      <colgroup><col class="c-estado"><col class="c-num"><col class="c-num"><col class="c-titulo"><col class="c-artista"><col class="c-fichero"><col class="c-borrar"></colgroup>
      <thead><tr>
        <th scope="col"><span class="vh">${tx('edicion.editor.estado')}</span></th>
        <th scope="col" class="der">${tx('edicion.editor.disco')}</th><th scope="col" class="der">${tx('edicion.editor.numero')}</th>
        <th scope="col">${tx('edicion.editor.titulo')}</th>
        <th scope="col">${tx('edicion.editor.artista')} <button class="ed-igualar" type="button" data-ed="igualar" title="${tx('edicion.herr.igualarTitulo')}">${tx('edicion.herr.igualar')}</button></th>
        <th scope="col" class="c-fichero">${tx('edicion.editor.fichero')}</th>
        <th scope="col"><span class="vh">${tx('edicion.editor.borrarPista')}</span></th>
      </tr></thead>
      <tbody>${filas.join('')}</tbody>
    </table>`;
}

function htmlHerramientas() {
  const boton = (accion, icono, largo, corto, extra = '') => `<button class="accion" type="button" data-ed="${accion}"${extra}>${I[icono]}<span class="largo">${tx(largo)}</span><span class="corto">${tx(corto)}</span></button>`;
  return `<div class="ed-herr" role="toolbar" aria-label="${tx('edicion.herr.toolbar')}">
      ${boton('mb', 'varita', 'edicion.herr.mb', 'edicion.herr.mbCorto')}
      ${boton('capitalizar', 'mayusculas', 'edicion.herr.capitalizar', 'edicion.herr.capitalizarCorto', ' aria-haspopup="menu" aria-expanded="false"')}
      ${boton('renumerar', 'numeros', 'edicion.herr.renumerar', 'edicion.herr.renumerarCorto')}
      <div class="ed-estado" aria-live="polite">
        <span class="ed-hecho"></span>
        <span class="ed-contador"></span>
        <button class="ed-enlace" type="button" data-ed="descartar-todo" hidden>${tx('edicion.herr.descartarTodo')}</button>
      </div>
    </div>`;
}

function htmlCuerpoEditar(ed) {
  const generos = generosDeLaBiblioteca().map((genero) => `<option value="${esc(genero)}">`).join('');
  return `<fieldset class="ed-campos">
      <div class="ed-disco">
        ${htmlCampoDisco(ed, 'titulo', 'ed-titulo-disco')}
        ${htmlCampoDisco(ed, 'artista', 'ed-artista-disco')}
        ${htmlCampoDisco(ed, 'anio', 'ed-anio', ' inputmode="numeric" maxlength="4"')}
        ${htmlCampoDisco(ed, 'genero', 'ed-genero')}
      </div>
      <datalist id="ed-generos">${generos}</datalist>
      <div class="campo-error" id="ed-anio-error" hidden></div>
      ${htmlHerramientas()}
      <div id="ed-mb-aviso"></div>
      ${htmlAvisoNoEditables(ed)}
      ${htmlTabla(ed)}
      <div class="campo-error" id="ed-celdas-error" hidden></div>
    </fieldset>
    <p class="vh" id="ed-teclas">${tx('edicion.teclas.ayuda')}</p>`;
}

function htmlPieEditar() {
  return `<button class="btn danger ed-borrar-disco" type="button" data-ed="borrar-disco">${I.papelera}<span>${tx('edicion.editor.borrarDisco')}</span></button>
    <div class="ed-carpeta" hidden>
      <label class="casilla"><input type="checkbox" id="ed-renombrar"><span class="casilla-caja" aria-hidden="true"></span><span class="casilla-txt">${tx('edicion.carpeta.casilla')}</span></label>
      <input type="text" class="ed-carpeta-nombre" id="ed-carpeta-nombre" aria-label="${tx('edicion.previa.grupoCarpeta')}: ${tx('edicion.previa.nombre')}" spellcheck="false">
      <button class="ed-enlace" type="button" data-ed="propuesta" hidden>${tx('edicion.carpeta.propuesta')}</button>
      <div class="campo-error" id="ed-carpeta-error" hidden></div>
    </div>
    <div class="ed-pie-botones">
      <button class="btn" type="button" data-ed="cancel">${tx('edicion.pie.cancelar')}</button>
      <button class="btn primary" type="button" data-ed="revisar" aria-keyshortcuts="Control+Enter"></button>
    </div>`;
}

function crearElemento(etiqueta, clase, html) {
  const elemento = document.createElement(etiqueta);
  elemento.className = clase;
  elemento.innerHTML = html;
  return elemento;
}

function pintarEditar(ed) {
  ed.cuerpo.innerHTML = htmlCuerpoEditar(ed);
  if (!ed.pie) {
    ed.pie = crearElemento('footer', 'ed-pie', '');
    ed.modal.querySelector('.ed-soltar').before(ed.pie);
  }
  ed.pie.innerHTML = htmlPieEditar();
  ed.camposDisco = [...ed.cuerpo.querySelectorAll('[data-campo]')];
  ed.filas = [...ed.cuerpo.querySelectorAll('tr.ed-pista')];
  ed.celdas = ed.filas.map((fila) => Object.fromEntries(
    H.COLUMNAS.map((columna) => [columna, fila.querySelector(`[data-col="${columna}"]`)])));
  pintarCaratula(ed);
  refrescar(ed);
}

/* Pone al día lo que depende de la hoja, tocando solo clases, atributos y los
 * textos de contadores: nunca repinta la tabla. */
function refrescar(ed) {
  if (!ed.hoja || !ed.pie || ed.camposDisco.length === 0) return;
  const { hoja } = ed;
  const cambiado = H.cambios(hoja);
  const errores = H.erroresDe(hoja);
  const n = H.contarCambios(hoja);
  refrescarCamposDisco(ed, cambiado, errores);
  refrescarTabla(ed, cambiado, errores);

  ed.modal.querySelector('.ed-contador').textContent = n > 0 ? plural('edicion.herr.contador', n) : '';
  ed.modal.querySelector('[data-ed="descartar-todo"]').hidden = n === 0;
  ed.modal.querySelector('[data-ed="igualar"]').disabled = hoja.disco.artista.trim() === '';
  refrescarPie(ed, n, errores);
}

function refrescarCamposDisco(ed, cambiado, errores) {
  const errorAnio = errores.find((error) => error.donde === 'anio');
  for (const entrada of ed.camposDisco) {
    const esCambio = entrada.dataset.campo in cambiado.disco;
    entrada.classList.toggle('cambiada', esCambio);
    const etiqueta = ed.modal.querySelector(`label[for="${entrada.id}"]`);
    for (const marca of etiqueta.querySelectorAll('[hidden], .ed-cambio-punto, .vh')) marca.hidden = !esCambio;
  }
  const entradaAnio = document.getElementById('ed-anio');
  const aviso = document.getElementById('ed-anio-error');
  entradaAnio.setAttribute('aria-invalid', errorAnio ? 'true' : 'false');
  if (errorAnio) entradaAnio.setAttribute('aria-describedby', 'ed-anio-error');
  else entradaAnio.removeAttribute('aria-describedby');
  aviso.hidden = !errorAnio;
  aviso.textContent = errorAnio ? texto(errorAnio.clave) : '';
}

function refrescarTabla(ed, cambiado, errores) {
  const porClave = new Map(cambiado.pistas.map((pista) => [String(pista.clave), pista]));
  const invalidas = new Set(errores.filter((error) => error.donde.startsWith('celda:')).map((error) => error.donde));
  ed.hoja.pistas.forEach((pista, i) => {
    const cambio = porClave.get(String(pista.clave));
    ed.filas[i].querySelector('.ed-punto').hidden = !cambio;
    for (const columna of H.COLUMNAS) {
      const celda = ed.celdas[i][columna];
      const invalida = invalidas.has(`celda:${pista.clave}:${columna}`);
      celda.classList.toggle('cambiada', !!cambio && columna in cambio);
      celda.setAttribute('aria-invalid', invalida ? 'true' : 'false');
      if (invalida) celda.setAttribute('aria-describedby', 'ed-celdas-error');
      else celda.removeAttribute('aria-describedby');
    }
  });
  const aviso = document.getElementById('ed-celdas-error');
  aviso.hidden = invalidas.size === 0;
  aviso.textContent = invalidas.size > 0 ? texto('edicion.editor.errorNumero') : '';
}

function refrescarPie(ed, n, errores) {
  const { hoja } = ed;
  const bloque = ed.pie.querySelector('.ed-carpeta');
  const mostrar = H.mostrarCarpeta(hoja);
  bloque.hidden = !mostrar;
  const casilla = document.getElementById('ed-renombrar');
  const nombre = document.getElementById('ed-carpeta-nombre');
  casilla.checked = hoja.carpeta.renombrar;
  nombre.disabled = !hoja.carpeta.renombrar;
  if (nombre.value !== hoja.carpeta.nombre) nombre.value = hoja.carpeta.nombre;
  ed.pie.querySelector('[data-ed="propuesta"]').hidden = !hoja.carpeta.aMano;
  const errorCarpeta = errores.find((error) => error.donde === 'carpeta');
  const aviso = document.getElementById('ed-carpeta-error');
  aviso.hidden = !errorCarpeta;
  aviso.textContent = errorCarpeta ? texto(errorCarpeta.clave, errorCarpeta.datos) : '';
  nombre.setAttribute('aria-invalid', errorCarpeta ? 'true' : 'false');
  if (errorCarpeta) nombre.setAttribute('aria-describedby', 'ed-carpeta-error');
  else nombre.removeAttribute('aria-describedby');

  const revisar = ed.pie.querySelector('[data-ed="revisar"]');
  revisar.innerHTML = `${tx('edicion.pie.revisar')}${n > 0 ? ` <span class="num">(${n})</span>` : ''}`;
  revisar.disabled = n === 0 || errores.length > 0;
  if (n === 0) revisar.title = texto('edicion.pie.sinCambios');
  else revisar.removeAttribute('title');
}

// ----------------------------------------------------------- cambios de la hoja

function cambiarHoja(ed, transformar) {
  ed.hoja = H.conPropuesta(transformar(ed.hoja));
  refrescar(ed);
}

const conCampo = (campo, valor) => (hoja) => ({ ...hoja, disco: { ...hoja.disco, [campo]: valor } });
const conCelda = (fila, columna, valor) => (hoja) => ({
  ...hoja, pistas: hoja.pistas.map((pista, i) => (i === fila ? { ...pista, [columna]: valor } : pista)),
});
const conNombreAMano = (valor) => (hoja) => ({ ...hoja, carpeta: { ...hoja.carpeta, nombre: valor, aMano: true } });
const conRenombrar = (valor) => (hoja) => ({ ...hoja, carpeta: { ...hoja.carpeta, renombrar: valor } });
const conPropuestaLibre = (hoja) => ({ ...hoja, carpeta: { ...hoja.carpeta, aMano: false } });

/* Vuelca a los campos los valores de la hoja para las refs que cambió una herramienta. */
function sincronizar(ed, refs) {
  for (const ref of refs) {
    if (ref.startsWith(PREFIJO_DISCO)) {
      const campo = ref.slice(PREFIJO_DISCO.length);
      const entrada = ed.camposDisco.find((candidata) => candidata.dataset.campo === campo);
      entrada.value = ed.hoja.disco[campo];
      continue;
    }
    const corte = ref.lastIndexOf(':');
    const clave = ref.slice(0, corte);
    const columna = ref.slice(corte + 1);
    const fila = ed.hoja.pistas.findIndex((pista) => String(pista.clave) === clave);
    ed.celdas[fila][columna].value = ed.hoja.pistas[fila][columna];
  }
}

function sincronizarTodo(ed) {
  sincronizar(ed, ed.camposDisco.map((entrada) => `${PREFIJO_DISCO}${entrada.dataset.campo}`));
  sincronizar(ed, ed.hoja.pistas.flatMap((pista) => H.COLUMNAS.map((columna) => `${pista.clave}:${columna}`)));
}

// ------------------------------------------------------------- «hecho» y deshacer

function limpiarHecho(ed) {
  clearTimeout(ed.temporizadorHecho);
  const hecho = ed.modal.querySelector('.ed-hecho');
  if (hecho) hecho.textContent = '';
}

function mostrarHecho(ed, mensaje, alDeshacer) {
  limpiarHecho(ed);
  const hecho = ed.modal.querySelector('.ed-hecho');
  hecho.textContent = mensaje;
  if (alDeshacer) {
    const boton = document.createElement('button');
    boton.type = 'button';
    boton.className = 'ed-enlace';
    boton.textContent = texto('edicion.herr.deshacer');
    boton.addEventListener('click', () => { limpiarHecho(ed); alDeshacer(); });
    hecho.append(' · ', boton);
  }
  ed.temporizadorHecho = setTimeout(() => limpiarHecho(ed), MS_HECHO);
}

/* Cierra una herramienta: pinta las celdas que tocó y deja su «Deshacer». */
function terminarHerramienta(ed, antes, resultado, { hecho, nada }) {
  if (resultado.n === 0 && nada) {
    mostrarHecho(ed, nada, null);
    return;
  }
  ed.hoja = H.conPropuesta(resultado.hoja);
  sincronizar(ed, resultado.tocadas);
  refrescar(ed);
  mostrarHecho(ed, hecho(resultado.n), () => {
    ed.hoja = H.conPropuesta(H.deshacerHerramienta(ed.hoja, antes, resultado.tocadas));
    sincronizar(ed, resultado.tocadas);
    refrescar(ed);
  });
}

function capitalizar(ed, modo) {
  const antes = ed.hoja;
  terminarHerramienta(ed, antes, H.aplicarCapitalizar(antes, modo), {
    hecho: (n) => plural('edicion.herr.capHecho', n),
    nada: texto('edicion.herr.capNada'),
  });
}

function renumerar(ed) {
  const antes = ed.hoja;
  terminarHerramienta(ed, antes, H.aplicarRenumerar(antes), {
    hecho: () => texto('edicion.herr.renHecho'),
    nada: texto('edicion.herr.renNada'),
  });
}

function igualarArtista(ed) {
  const antes = ed.hoja;
  terminarHerramienta(ed, antes, H.aplicarIgualarArtista(antes), {
    hecho: () => texto('edicion.herr.igualHecho'),
    nada: texto('edicion.herr.igualHecho'),
  });
}

/* Abre un menú bajo su botón y mantiene `aria-expanded` mientras esté abierto. */
function abrirMenuDe(boton, opciones, caja) {
  openMenu(opciones, caja.left, caja.bottom + SEPARACION_MENU, { minWidth: ANCHO_MINIMO_MENU });
  boton.setAttribute('aria-expanded', 'true');
  const raiz = document.getElementById('ctx-root');
  const vigilante = new MutationObserver(() => {
    if (raiz.childElementCount > 0) return;
    boton.setAttribute('aria-expanded', 'false');
    vigilante.disconnect();
  });
  vigilante.observe(raiz, { childList: true });
}

function menuCapitalizar(ed, boton) {
  const caja = boton.getBoundingClientRect();
  abrirMenuDe(boton, [
    { label: texto('edicion.herr.capPalabras'), action: () => capitalizar(ed, 'palabras') },
    { label: texto('edicion.herr.capFrase'), action: () => capitalizar(ed, 'primera') },
  ], caja);
}

function descartarTodo(ed) {
  const antes = ed.hoja;
  ed.hoja = H.hojaDe(ed.disco);
  pintarEditar(ed);
  mostrarHecho(ed, texto('edicion.herr.descartarTodo'), () => {
    ed.hoja = antes;
    pintarEditar(ed);
  });
}

// ------------------------------------------------------------------- teclado

const esCelda = (elemento) => !!elemento && elemento.classList && elemento.classList.contains('ed-celda');
const conControl = (e) => e.ctrlKey || e.metaKey;

function enfocarCelda(ed, fila, columna) {
  const celda = ed.celdas[fila][columna];
  celda.focus();
  celda.scrollIntoView({ block: 'nearest' });
}

function copiarArriba(ed, fila, columna) {
  const resultado = H.aplicarCopiarArriba(ed.hoja, fila, columna);
  if (resultado.n === 0) return;
  ed.hoja = H.conPropuesta(resultado.hoja);
  sincronizar(ed, resultado.tocadas);
  refrescar(ed);
}

function teclaDeCelda(ed, e) {
  const celda = e.target;
  const fila = Number(celda.dataset.fila);
  const columna = celda.dataset.col;
  const posicion = H.COLUMNAS.indexOf(columna);
  const ultima = ed.hoja.pistas.length - 1;
  const ir = (nuevaFila, nuevaColumna = columna) => {
    e.preventDefault();
    enfocarCelda(ed, nuevaFila, nuevaColumna);
  };
  const sinSeleccion = celda.selectionStart === celda.selectionEnd;

  if (conControl(e) && e.key.toLowerCase() === 'd') {
    e.preventDefault();
    copiarArriba(ed, fila, columna);
  } else if (e.key === 'Enter') {
    const destino = fila + (e.shiftKey ? -1 : 1);
    if (destino >= 0 && destino <= ultima) ir(destino);
    else if (!e.shiftKey) {
      e.preventDefault();
      ed.pie.querySelector('[data-ed="revisar"]').focus();
    }
  } else if (e.key === 'ArrowDown') {
    ir(conControl(e) ? ultima : Math.min(fila + 1, ultima));
  } else if (e.key === 'ArrowUp') {
    ir(conControl(e) ? 0 : Math.max(fila - 1, 0));
  } else if (e.key === 'ArrowLeft' && sinSeleccion && celda.selectionStart === 0 && posicion > 0) {
    ir(fila, H.COLUMNAS[posicion - 1]);
  } else if (e.key === 'ArrowRight' && sinSeleccion && celda.selectionEnd === celda.value.length
    && posicion < H.COLUMNAS.length - 1) {
    ir(fila, H.COLUMNAS[posicion + 1]);
  }
}

function pegarEnCelda(ed, e) {
  const pegado = e.clipboardData ? e.clipboardData.getData('text') : '';
  const lineas = pegado.split(/\r?\n/).filter((linea) => linea.trim() !== '');
  if (lineas.length < 2) return;
  e.preventDefault();
  const antes = ed.hoja;
  const resultado = H.aplicarPegado(antes, Number(e.target.dataset.fila), e.target.dataset.col, pegado);
  terminarHerramienta(ed, antes, resultado, { hecho: (n) => texto('edicion.herr.pegadas', { n }) });
}

function alTeclear(ed, e) {
  ed.porRaton = false;
  if (conControl(e) && e.key === 'Enter') {
    e.preventDefault();
    e.stopPropagation();
    accionPrincipal(ed);
    return;
  }
  if (esCelda(e.target)) teclaDeCelda(ed, e);
  else if (e.target.classList.contains('ed-mb')) teclaDeEdicionMb(ed, e);
}

function accionPrincipal(ed) {
  if (ed.guardando || ed.descartando) return;
  const boton = ed.modal.querySelector(ed.paso === 'previa' ? '[data-ed="save"]' : ed.paso === 'mb' ? '[data-ed="use"]' : '[data-ed="revisar"]');
  if (boton && !boton.disabled) boton.click();
}

// ------------------------------------------------------------------- carátula

function ponerImagenDeCabecera(ed, url) {
  const boton = ed.modal.querySelector('.ed-caratula');
  const actual = boton.querySelector('img, .vacia');
  if (actual) actual.remove();
  boton.insertAdjacentHTML('afterbegin', url ? `<img src="${esc(url)}" alt="">` : `<span class="vacia">${I.disco}</span>`);
}

function pintarCaratula(ed) {
  const caratula = ed.hoja.caratula;
  const esFichero = !!caratula && caratula.tipo === 'fichero';
  if (ed.urlLocal && !(esFichero && ed.ficheroLocal === caratula.fichero)) {
    URL.revokeObjectURL(ed.urlLocal);
    ed.urlLocal = null;
    ed.ficheroLocal = null;
  }
  let url = ed.miniatura;
  if (esFichero) {
    if (!ed.urlLocal) {
      ed.urlLocal = URL.createObjectURL(caratula.fichero);
      ed.ficheroLocal = caratula.fichero;
    }
    url = ed.urlLocal;
  } else if (caratula) {
    url = urlCaratulaMb(caratula.rgmbid, TAMANO_PORTADA_CABECERA);
  }
  ponerImagenDeCabecera(ed, url);
  ed.modal.querySelector('.ed-caratula .ed-insignia').hidden = !caratula;
}

function ponerCaratulaDeFichero(ed, fichero) {
  const error = errorDeImagen(fichero);
  if (error) {
    toast(texto(error.clave, error.datos), { error: true });
    return;
  }
  ed.hoja = { ...ed.hoja, caratula: { tipo: 'fichero', fichero } };
  pintarCaratula(ed);
  refrescar(ed);
}

function elegirFichero(ed) {
  const entrada = document.createElement('input');
  entrada.type = 'file';
  entrada.accept = 'image/jpeg,image/png';
  entrada.addEventListener('change', () => {
    if (entrada.files && entrada.files[0] && vivo(ed)) ponerCaratulaDeFichero(ed, entrada.files[0]);
  });
  entrada.click();
}

function menuDeCaratula(ed, boton) {
  const caja = boton.getBoundingClientRect();
  const opciones = [
    { label: texto('edicion.caratula.menuElegir'), icon: 'subir', action: () => elegirFichero(ed) },
    { label: texto('edicion.caratula.menuMb'), icon: 'varita', action: () => pasarMb(ed, { caratula: true }) },
  ];
  if (ed.hoja.caratula) {
    opciones.push({
      label: texto('edicion.caratula.menuActual'),
      icon: 'deshacer',
      action: () => {
        ed.hoja = { ...ed.hoja, caratula: null };
        pintarCaratula(ed);
        refrescar(ed);
      },
    });
  }
  abrirMenuDe(boton, opciones, caja);
}

const arrastraFicheros = (e) => !!e.dataTransfer && [...(e.dataTransfer.types || [])].includes('Files');

function alArrastrar(ed, e) {
  if (!arrastraFicheros(e)) return;
  e.preventDefault();
  if (ed.paso !== 'editar' || ed.guardando) return;
  const capa = ed.modal.querySelector('.ed-soltar');
  const primero = e.dataTransfer.items && e.dataTransfer.items[0];
  capa.classList.toggle('no', !!primero && !primero.type.startsWith('image/'));
  const titulo = capa.querySelector('strong');
  const pie = capa.querySelector('.ed-soltar-in span');
  titulo.textContent = texto(capa.classList.contains('no') ? 'edicion.caratula.noImagen' : 'edicion.caratula.soltar');
  pie.textContent = texto(capa.classList.contains('no') ? 'edicion.caratula.soloJpgPng' : 'edicion.caratula.soltarPie');
  capa.hidden = false;
}

function alSalirDelArrastre(ed, e) {
  if (!e.relatedTarget || !ed.modal.contains(e.relatedTarget)) ed.modal.querySelector('.ed-soltar').hidden = true;
}

function alSoltar(ed, e) {
  if (!arrastraFicheros(e)) return;
  e.preventDefault();
  ed.modal.querySelector('.ed-soltar').hidden = true;
  if (ed.paso !== 'editar' || ed.guardando) return;
  const fichero = e.dataTransfer.files && e.dataTransfer.files[0];
  if (fichero) ponerCaratulaDeFichero(ed, fichero);
}

// ----------------------------------------------------------- pasos y descartar

const pieVisible = (ed) => ed.piePaso || ed.pie;

function salirDelPaso(ed) {
  if (ed.cuerpoPaso) ed.cuerpoPaso.remove();
  if (ed.piePaso) ed.piePaso.remove();
  ed.cuerpoPaso = null;
  ed.piePaso = null;
  ed.mb = null;
}

function entrarEnPaso(ed, paso, htmlCuerpo, htmlPie) {
  salirDelPaso(ed);
  ed.paso = paso;
  ed.modal.dataset.paso = paso;
  ed.cuerpo.hidden = true;
  ed.pie.hidden = true;
  const referencia = ed.modal.querySelector('.ed-soltar');
  ed.cuerpoPaso = crearElemento('div', 'ed-cuerpo', htmlCuerpo);
  ed.piePaso = crearElemento('footer', 'ed-pie', htmlPie);
  referencia.before(ed.cuerpoPaso, ed.piePaso);
  const titulo = ed.cuerpoPaso.querySelector('.ed-paso-titulo');
  titulo.tabIndex = -1;
  titulo.focus();
}

function volverAEditar(ed) {
  salirDelPaso(ed);
  ed.paso = 'editar';
  ed.modal.dataset.paso = 'editar';
  ed.cuerpo.hidden = false;
  ed.pie.hidden = false;
  const destino = ed.ultimaCelda && ed.ultimaCelda.isConnected ? ed.ultimaCelda : document.getElementById('ed-titulo-disco');
  destino.focus();
}

function mostrarDescartar(ed) {
  const n = H.contarCambios(ed.hoja);
  ed.descartando = true;
  pieVisible(ed).hidden = true;
  ed.barraDescartar = crearElemento('footer', 'ed-pie descartar', `<p id="ed-descartar-t">${esc(plural('edicion.descartar.pregunta', n))}</p>
    <div class="ed-pie-botones"><button class="btn" type="button" data-ed="keep">${tx('edicion.descartar.seguir')}</button>
    <button class="btn danger" type="button" data-ed="discard">${tx('edicion.descartar.si')}</button></div>`);
  ed.barraDescartar.setAttribute('role', 'alertdialog');
  ed.barraDescartar.setAttribute('aria-labelledby', 'ed-descartar-t');
  ed.modal.querySelector('.ed-soltar').before(ed.barraDescartar);
  ed.barraDescartar.querySelector('[data-ed="keep"]').focus();
}

function cancelarDescarte(ed) {
  ed.barraDescartar.remove();
  ed.barraDescartar = null;
  ed.descartando = false;
  pieVisible(ed).hidden = false;
  const destino = ed.paso === 'editar' && ed.ultimaCelda && ed.ultimaCelda.isConnected
    ? ed.ultimaCelda : pieVisible(ed).querySelector('button.primary');
  if (destino) destino.focus();
}

// ------------------------------------------------------------------ MusicBrainz

function htmlCuerpoMb(ed) {
  return `<div class="ed-paso-cab">
      <button class="btn ed-volver" type="button" data-ed="back">${I.izquierda}<span>${tx('edicion.pie.volver')}</span></button>
      <h4 class="ed-paso-titulo">${tx('edicion.mb.titulo')}</h4>
    </div>
    <form class="ed-mb-busca" role="search">
      <input type="text" id="ed-mb-q" aria-label="${tx('edicion.mb.buscarEn')}" value="${esc(H.consultaMb(ed.hoja))}">
      <button class="btn" type="submit">${I.buscar}<span>${tx('edicion.mb.buscar')}</span></button>
    </form>
    <div class="ed-mb-lista" role="radiogroup" aria-label="${tx('edicion.mb.lista')}" aria-busy="false"></div>
    <div class="ed-mb-mas"></div>`;
}

function htmlPieMb(usarCaratula) {
  return `<label class="casilla"><input type="checkbox" id="ed-mb-caratula"${usarCaratula ? ' checked' : ''}><span class="casilla-caja" aria-hidden="true"></span><span class="casilla-txt">${tx('edicion.mb.usarCaratula')}</span></label>
    <div class="ed-pie-botones"><button class="btn" type="button" data-ed="back">${tx('edicion.pie.cancelar')}</button>
    <button class="btn primary" type="button" data-ed="use" disabled>${tx('edicion.mb.usar')}</button></div>`;
}

function pasarMb(ed, { caratula }) {
  if (ed.guardando) return;
  if (ed.paso !== 'editar') volverAEditar(ed);
  entrarEnPaso(ed, 'mb', htmlCuerpoMb(ed), htmlPieMb(caratula || !ed.disco.caratula));
  ed.mb = {
    token: 0, lista: [], visibles: [], elegida: null, todas: false, ultima: null,
    consulta: H.consultaMb(ed.hoja), sinPortada: new Set(), quiereCaratula: caratula || !ed.disco.caratula,
    temporizadorDespacio: null,
  };
  const lista = ed.cuerpoPaso.querySelector('.ed-mb-lista');
  lista.addEventListener('error', (e) => alFallarPortada(ed, e), true);
  buscarMb(ed, { artista: ed.hoja.disco.artista.trim(), titulo: ed.hoja.disco.titulo.trim() });
}

async function buscarMb(ed, consulta) {
  const mb = ed.mb;
  mb.ultima = consulta;
  const token = ++mb.token;
  const lista = ed.cuerpoPaso.querySelector('.ed-mb-lista');
  lista.setAttribute('aria-busy', 'true');
  lista.innerHTML = `<div class="cargando"><span class="giro"></span><span>${tx('edicion.mb.buscando')}</span></div>`;
  ed.cuerpoPaso.querySelector('.ed-mb-mas').innerHTML = '';
  clearTimeout(mb.temporizadorDespacio);
  mb.temporizadorDespacio = setTimeout(() => {
    if (token !== mb.token || !lista.isConnected) return;
    lista.querySelector('.cargando').insertAdjacentHTML('beforeend', `<span class="ed-mb-despacio">${tx('edicion.mb.despacio')}</span>`);
  }, MS_DESPACIO);
  let resultado;
  try {
    resultado = await mbApi.ediciones(consulta.artista, consulta.titulo);
  } catch (error) {
    if (token !== mb.token || !lista.isConnected) return;
    clearTimeout(mb.temporizadorDespacio);
    lista.setAttribute('aria-busy', 'false');
    lista.innerHTML = `<div class="nada">${I.x}<div>${tx('edicion.mb.error', { error: error.message })}</div>
      <button class="btn" type="button" data-ed="mb-retry">${tx('edicion.mb.reintentar')}</button></div>`;
    return;
  }
  if (token !== mb.token || !lista.isConnected) return;
  clearTimeout(mb.temporizadorDespacio);
  lista.setAttribute('aria-busy', 'false');
  mb.lista = resultado;
  mb.elegida = null;
  mb.todas = false;
  pintarListaMb(ed);
}

function detalleDeEdicion(edicion) {
  const anio = (edicion.fecha || '').slice(0, 4);
  const partes = [edicion.pais, edicion.formato, edicion.estado].filter(Boolean).map(esc);
  const cifras = anio ? `<span class="num">${esc(anio)}</span>` : '';
  return [cifras, ...partes, esc(plural('edicion.mb.pistas', edicion.pistas))].filter(Boolean).join(' · ');
}

function htmlPortadaMb(edicion) {
  if (!edicion.rgmbid) return `<span class="ed-mb-arte vacia">${I.disco}</span>`;
  return `<img class="ed-mb-arte" src="${esc(urlCaratulaMb(edicion.rgmbid, TAMANO_PORTADA_LISTA))}" alt="" loading="lazy">`;
}

function htmlEdicionMb(ed, edicion, i) {
  const casa = edicion.pistas === ed.hoja.pistas.length;
  const insignia = casa
    ? `<span class="ed-insignia casa">${I.check}${tx('edicion.mb.casa', { n: edicion.pistas })}</span>`
    : `<span class="ed-insignia difiere">${esc(plural('edicion.mb.pistas', edicion.pistas))}</span>`;
  const artista = edicion.artista ? `<span class="ed-mb-desamb">${esc(edicion.artista)}</span>` : '';
  return `<div class="ed-mb" role="radio" aria-checked="false" tabindex="${i === 0 ? 0 : -1}" data-i="${i}" data-mbid="${esc(edicion.mbid)}">
      ${htmlPortadaMb(edicion)}
      <div class="ed-mb-txt"><div class="ed-mb-t">${esc(edicion.titulo)}${artista}</div><div class="ed-mb-s">${detalleDeEdicion(edicion)}</div></div>
      ${insignia}
    </div>`;
}

function pintarListaMb(ed) {
  const mb = ed.mb;
  const lista = ed.cuerpoPaso.querySelector('.ed-mb-lista');
  const total = ed.hoja.pistas.length;
  mb.visibles = H.ordenarEdiciones(mb.lista, total, mb.todas ? Infinity : H.MAX_EDICIONES);
  if (mb.visibles.length === 0) {
    const consulta = ed.cuerpoPaso.querySelector('#ed-mb-q').value.trim();
    lista.innerHTML = `<div class="nada">${I.buscar}<div>${tx('edicion.mb.vacio', { q: consulta })}<br>${tx('edicion.mb.vacioAyuda')}</div></div>`;
    return;
  }
  lista.innerHTML = mb.visibles.map((edicion, i) => htmlEdicionMb(ed, edicion, i)).join('');
  const hayMas = !mb.todas && mb.lista.length > H.MAX_EDICIONES;
  ed.cuerpoPaso.querySelector('.ed-mb-mas').innerHTML = hayMas
    ? `<button class="ed-enlace" type="button" data-ed="mb-more">${tx('edicion.mb.verMas')}</button>` : '';
  const primera = Math.max(0, mb.visibles.findIndex((edicion) => edicion.pistas === total));
  const activo = document.activeElement;
  if (!activo || activo.id !== 'ed-mb-q') lista.children[primera].focus();
}

function elegirEdicionMb(ed, i) {
  const mb = ed.mb;
  mb.elegida = mb.visibles[i];
  const filas = [...ed.cuerpoPaso.querySelectorAll('.ed-mb')];
  filas.forEach((fila, j) => {
    fila.setAttribute('aria-checked', j === i ? 'true' : 'false');
    fila.tabIndex = j === i ? 0 : -1;
  });
  ed.piePaso.querySelector('[data-ed="use"]').disabled = false;
  actualizarCasillaMb(ed);
}

function actualizarCasillaMb(ed) {
  const mb = ed.mb;
  const casilla = ed.piePaso.querySelector('#ed-mb-caratula');
  const rotulo = ed.piePaso.querySelector('.casilla-txt');
  const sinPortada = !!mb.elegida && (!mb.elegida.rgmbid || mb.sinPortada.has(mb.elegida.mbid));
  casilla.disabled = sinPortada;
  casilla.checked = !sinPortada && mb.quiereCaratula;
  rotulo.textContent = texto(sinPortada ? 'edicion.mb.sinCaratula' : 'edicion.mb.usarCaratula');
}

function alFallarPortada(ed, e) {
  const imagen = e.target;
  if (imagen.tagName !== 'IMG' || !imagen.classList.contains('ed-mb-arte')) return;
  const fila = imagen.closest('.ed-mb');
  ed.mb.sinPortada.add(fila.dataset.mbid);
  imagen.replaceWith(Object.assign(document.createElement('span'), { className: 'ed-mb-arte vacia', innerHTML: I.disco }));
  actualizarCasillaMb(ed);
}

function teclaDeEdicionMb(ed, e) {
  const i = Number(e.target.dataset.i);
  const filas = [...ed.cuerpoPaso.querySelectorAll('.ed-mb')];
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    const destino = Math.max(0, Math.min(filas.length - 1, i + (e.key === 'ArrowDown' ? 1 : -1)));
    e.preventDefault();
    filas[destino].focus();
  } else if (e.key === ' ') {
    e.preventDefault();
    elegirEdicionMb(ed, i);
  } else if (e.key === 'Enter') {
    e.preventDefault();
    elegirEdicionMb(ed, i);
    usarEdicionMb(ed);
  }
}

async function usarEdicionMb(ed) {
  const edicion = ed.mb && ed.mb.elegida;
  if (!edicion) return;
  const boton = ed.piePaso.querySelector('[data-ed="use"]');
  const casilla = ed.piePaso.querySelector('#ed-mb-caratula');
  const conCaratula = casilla.checked && !casilla.disabled && !!edicion.rgmbid;
  boton.disabled = true;
  let discoMb;
  try {
    discoMb = await mbApi.edicion(edicion.mbid);
  } catch (error) {
    toast(error.message, { error: true });
    if (vivo(ed) && boton.isConnected) boton.disabled = false;
    return;
  }
  if (!vivo(ed) || ed.paso !== 'mb') return;
  const antes = ed.hoja;
  const resultado = H.aplicarEdicionMb(antes, discoMb);
  const hoja = conCaratula ? { ...resultado.hoja, caratula: { tipo: 'mb', rgmbid: edicion.rgmbid } } : resultado.hoja;
  ed.hoja = H.conPropuesta(hoja);
  volverAEditar(ed);
  sincronizar(ed, resultado.tocadas);
  pintarCaratula(ed);
  refrescar(ed);
  pintarDescuadre(ed, resultado.descuadre);
  mostrarHecho(ed, texto('edicion.herr.mbHecho'), () => {
    const deshecha = H.deshacerHerramienta(ed.hoja, antes, resultado.tocadas);
    ed.hoja = H.conPropuesta({ ...deshecha, caratula: antes.caratula });
    sincronizar(ed, resultado.tocadas);
    pintarCaratula(ed);
    pintarDescuadre(ed, null);
    refrescar(ed);
  });
}

function pintarDescuadre(ed, descuadre) {
  document.getElementById('ed-mb-aviso').innerHTML = descuadre
    ? `<p class="ed-aviso oro">${I.varita}<span>${tx('edicion.mb.descuadre', descuadre)}</span></p>` : '';
}

// --------------------------------------------------------------- revisar cambios

function htmlFilaDiferencia(campo, antes, despues) {
  const dentro = (clave, valor) => (valor === '' ? '' : `<span class="vh">${tx(clave)} </span>${esc(valor)}`);
  return `<div class="ed-dif"><span class="ed-dif-campo">${campo}</span>
      <del data-vacio="${tx('edicion.previa.vacio')}">${dentro('edicion.previa.antes', antes)}</del>
      <span class="ed-dif-flecha" aria-hidden="true">→</span>
      <ins data-vacio="${tx('edicion.previa.vacio')}">${dentro('edicion.previa.despues', despues)}</ins></div>`;
}

function htmlFilasDePistas(pistas) {
  return pistas.map((fila) => htmlFilaDiferencia(
    `<span class="num">${esc(fila.etiqueta)}</span> · ${tx(ETIQUETA_COLUMNA[fila.campo])}`, fila.antes, fila.despues)).join('');
}

function htmlSeccionesDePrevia(diferencias) {
  let html = '';
  if (diferencias.disco.length > 0) {
    html += `<h5 class="rotulo">${tx('edicion.previa.grupoDisco')}</h5>`
      + diferencias.disco.map((fila) => htmlFilaDiferencia(tx(ETIQUETA_CAMPO[fila.campo]), fila.antes, fila.despues)).join('');
  }
  if (diferencias.pistas.length > 0) {
    const visibles = diferencias.pistas.slice(0, H.MAX_FILAS_PREVIA);
    const resto = diferencias.pistas.slice(H.MAX_FILAS_PREVIA);
    html += `<h5 class="rotulo">${tx('edicion.previa.grupoPistas')}</h5>${htmlFilasDePistas(visibles)}`;
    if (resto.length > 0) {
      html += `<div class="ed-previa-resto" hidden>${htmlFilasDePistas(resto)}</div>`
        + `<button class="ed-enlace" type="button" data-ed="rest">${tx('edicion.previa.verResto', { n: fmtNum(resto.length) })}</button>`;
    }
  }
  if (diferencias.carpeta) {
    html += `<h5 class="rotulo">${tx('edicion.previa.grupoCarpeta')}</h5>`
      + htmlFilaDiferencia(tx('edicion.previa.nombre'), diferencias.carpeta.antes, diferencias.carpeta.despues);
  }
  return html;
}

function htmlCuerpoPrevia(ed) {
  const diferencias = H.diferencias(ed.hoja);
  const resumen = H.resumenPrevia(ed.hoja);
  const editables = ed.hoja.pistas.filter((pista) => pista.editable).length;
  const cambiosEnFicheros = resumen.f > 0
    ? texto('edicion.previa.resumen', { c: resumen.c, f: resumen.f })
    : plural('edicion.herr.contador', resumen.c);
  const resumenHtml = esc(cambiosEnFicheros + (resumen.carpeta ? ` · ${texto('edicion.previa.carpeta')}` : ''));
  const caratula = resumen.caratula
    ? `<p class="ed-aviso peligro">${I.imagen}<span>${tx('edicion.previa.caratula', { n: editables })}</span></p>` : '';
  const plex = resumen.soloPlex.n > 0
    ? `<p class="ed-aviso">${I.candado}<span>${esc(plural('edicion.previa.plex', resumen.soloPlex.n, { formato: resumen.soloPlex.formato }))}</span></p>` : '';
  return `<div class="ed-paso-cab">
      <button class="btn ed-volver" type="button" data-ed="back">${I.izquierda}<span>${tx('edicion.pie.volverEditar')}</span></button>
      <h4 class="ed-paso-titulo">${tx('edicion.previa.titulo')}</h4>
    </div>
    <div class="ed-error" role="alert" hidden></div>
    ${caratula}<p class="ed-resumen">${resumenHtml}</p>${plex}
    <section class="ed-previa">${htmlSeccionesDePrevia(diferencias)}</section>`;
}

function htmlPiePrevia() {
  return `<button class="btn" type="button" data-ed="back">${tx('edicion.pie.volverEditar')}</button>
    <div class="ed-pie-botones"><button class="btn primary" type="button" data-ed="save" aria-keyshortcuts="Control+Enter">${tx('edicion.pie.guardar')}</button></div>`;
}

function pasarPrevia(ed) {
  entrarEnPaso(ed, 'previa', htmlCuerpoPrevia(ed), htmlPiePrevia());
  ed.piePaso.querySelector('[data-ed="save"]').focus();
}

// ---------------------------------------------------------------------- guardar

const botonesDelPaso = (ed) => [...ed.modal.querySelectorAll('.ed-cab button, .ed-cuerpo:not([hidden]) button, .ed-pie:not([hidden]) button')];

function empezarGuardado(ed) {
  ed.guardando = true;
  ed.cuerpoPaso.querySelector('.ed-error').hidden = true;
  for (const boton of botonesDelPaso(ed)) boton.disabled = true;
  ed.modal.querySelector('[data-ed="close"]').title = texto('edicion.pie.espera');
  const guardar = ed.piePaso.querySelector('[data-ed="save"]');
  guardar.setAttribute('aria-busy', 'true');
  guardar.innerHTML = `<span class="spinner"></span>${tx('edicion.pie.guardando')}`;
  ed.temporizadorCola = setTimeout(() => {
    if (ed.guardando) guardar.innerHTML = `<span class="spinner"></span>${tx('edicion.pie.enCola')}`;
  }, MS_EN_COLA);
}

function terminarGuardado(ed) {
  ed.guardando = false;
  clearTimeout(ed.temporizadorCola);
  for (const boton of botonesDelPaso(ed)) boton.disabled = false;
  ed.modal.querySelector('[data-ed="close"]').title = `${texto('edicion.editor.cerrar')} (Esc)`;
  const guardar = ed.piePaso.querySelector('[data-ed="save"]');
  guardar.removeAttribute('aria-busy');
  guardar.textContent = texto('edicion.pie.guardar');
}

function fallarGuardado(ed, error, cuerpo) {
  if (!vivo(ed)) return;
  terminarGuardado(ed);
  const existe = error.status === 409 && cuerpo && cuerpo.nombreCarpeta;
  const mensaje = existe ? texto('edicion.error.carpetaExiste', { nombre: cuerpo.nombreCarpeta }) : error.message;
  const bloque = ed.cuerpoPaso.querySelector('.ed-error');
  bloque.innerHTML = `${I.x}<div><strong>${tx('edicion.error.guardar')}</strong> ${esc(mensaje)}<br>${tx('edicion.error.nadaCambiado')}</div>
    <button class="btn" type="button" data-ed="save">${tx('edicion.mb.reintentar')}</button>`;
  bloque.hidden = false;
  bloque.querySelector('button').focus();
}

function lanzar(opciones) {
  lanzarOperacion(opciones).catch((error) => console.error('edicion-editor: the operation failed', error));
}

function lanzarCaratula(bk, caratula, extras = {}) {
  lanzar({
    enCurso: texto('edicion.op.caratula'),
    verbo: VERBO_GUARDAR,
    pedir: () => (caratula.tipo === 'fichero'
      ? edicionApi.caratulaFichero(bk, caratula.fichero)
      : edicionApi.caratulaMb(bk, caratula.rgmbid)),
    listo: () => texto('edicion.op.listoCaratula'),
    ocupar: { tipo: 'disco', clave: bk },
    ...extras,
  });
}

/* Tras reindexar, si la vista es este disco y su clave ha cambiado, se sigue al nuevo. */
function seguirAlDisco(bk, respuesta) {
  const hash = hashActual();
  if (hash !== PREFIJO_ALBUM + bk && hash !== PREFIJO_ALBUM + encodeURIComponent(bk)) return;
  const nuevo = state.albums.find((album) => album.f === respuesta.carpeta);
  if (nuevo && String(nuevo.k) !== String(bk)) ir(PREFIJO_ALBUM + nuevo.k);
}

function guardar(ed) {
  if (ed.guardando || ed.paso !== 'previa') return;
  const { bk, hoja } = ed;
  const cuerpo = H.cuerpoGuardar(hoja);
  if (!cuerpo && !hoja.caratula) return;
  empezarGuardado(ed);
  const alFallar = (error) => fallarGuardado(ed, error, cuerpo);
  if (!cuerpo) {
    lanzarCaratula(bk, hoja.caratula, {
      alResponder: () => { terminarGuardado(ed); cerrarEditor(ed); },
      alFallar,
    });
    return;
  }
  lanzar({
    enCurso: texto('edicion.op.guardando', { disco: ed.titulo }),
    verbo: VERBO_GUARDAR,
    pedir: () => edicionApi.guardarDisco(bk, cuerpo),
    listo: () => texto('edicion.op.listoDisco'),
    ocupar: { tipo: 'disco', clave: bk },
    cambiosIndice: { bk, cuerpo },
    alResponder: () => {
      terminarGuardado(ed);
      cerrarEditor(ed);
      if (hoja.caratula) lanzarCaratula(bk, hoja.caratula);
    },
    alTerminar: (respuesta) => seguirAlDisco(bk, respuesta),
    alFallar,
  });
}

// ------------------------------------------------------------------- borrar

/* Cierra el editor y abre la confirmación de borrado de esa pista (solo hay un
 * diálogo a la vez; el editor no se pone encima). */
function borrarPistasDelEditor(ed, clave) {
  const k = ed.album ? ed.album.k : ed.bk;
  const pista = tracksOf(k).find((t) => String(t.k) === String(clave));
  if (!pista) return;
  const bk = ed.bk;
  cerrarEditor(ed);
  abrirBorrarPistas(bk, [pista]);
}

/* Lo mismo para el disco entero. */
function borrarDiscoDelEditor(ed) {
  const bk = ed.bk;
  cerrarEditor(ed);
  abrirBorrarDisco(bk);
}

// ---------------------------------------------------------------- eventos

function alPulsar(ed, e) {
  const objetivo = e.target.closest('[data-ed]');
  if (!objetivo || objetivo.disabled || !ed.modal.contains(objetivo)) return;
  const acciones = {
    close: () => intentarCerrar(ed),
    cancel: () => intentarCerrar(ed),
    cover: () => menuDeCaratula(ed, objetivo),
    mb: () => pasarMb(ed, { caratula: false }),
    capitalizar: () => menuCapitalizar(ed, objetivo),
    renumerar: () => renumerar(ed),
    igualar: () => igualarArtista(ed),
    'descartar-todo': () => descartarTodo(ed),
    'borrar-pista': () => borrarPistasDelEditor(ed, objetivo.dataset.clave),
    'borrar-disco': () => borrarDiscoDelEditor(ed),
    propuesta: () => cambiarHoja(ed, conPropuestaLibre),
    revisar: () => pasarPrevia(ed),
    back: () => volverAEditar(ed),
    use: () => usarEdicionMb(ed),
    'mb-more': () => { ed.mb.todas = true; pintarListaMb(ed); },
    'mb-retry': () => buscarMb(ed, ed.mb.ultima),
    rest: () => { ed.cuerpoPaso.querySelector('.ed-previa-resto').hidden = false; objetivo.remove(); },
    save: () => guardar(ed),
    keep: () => cancelarDescarte(ed),
    discard: () => cerrarEditor(ed),
    'retry-load': () => { pintarCargando(ed); cargarDisco(ed); },
  };
  if (acciones[objetivo.dataset.ed]) acciones[objetivo.dataset.ed]();
}

function pintarCargando(ed) {
  const pistas = ed.album ? tracksOf(ed.bk).length : 0;
  ed.cuerpo.innerHTML = `<div class="cargando"><span class="giro"></span><span>${tx('edicion.cargando.etiquetas', { n: fmtNum(pistas) })}</span></div>`;
}

function alEscribir(ed, e) {
  const entrada = e.target;
  if (entrada.dataset.campo !== undefined) {
    cambiarHoja(ed, conCampo(entrada.dataset.campo, entrada.value));
  } else if (esCelda(entrada)) {
    cambiarHoja(ed, conCelda(Number(entrada.dataset.fila), entrada.dataset.col, entrada.value));
  } else if (entrada.id === 'ed-carpeta-nombre') {
    cambiarHoja(ed, conNombreAMano(entrada.value));
  }
}

function alCambiar(ed, e) {
  if (e.target.id === 'ed-renombrar') cambiarHoja(ed, conRenombrar(e.target.checked));
  else if (e.target.id === 'ed-mb-caratula') ed.mb.quiereCaratula = e.target.checked;
}

function alEnfocar(ed, e) {
  if (!esCelda(e.target)) return;
  ed.ultimaCelda = e.target;
  ed.valorEntrada = e.target.value;
  if (!ed.porRaton) e.target.select();
  e.target.scrollIntoView({ block: 'nearest' });
}

function alEnviar(ed, e) {
  if (!e.target.classList.contains('ed-mb-busca')) return;
  e.preventDefault();
  const consulta = ed.cuerpoPaso.querySelector('#ed-mb-q').value.trim();
  buscarMb(ed, consulta === ed.mb.consulta
    ? { artista: ed.hoja.disco.artista.trim(), titulo: ed.hoja.disco.titulo.trim() }
    : { artista: '', titulo: consulta });
}

function vincular(ed) {
  const { modal } = ed;
  modal.addEventListener('click', (e) => {
    const fila = e.target.closest('.ed-mb');
    if (fila && ed.mb) elegirEdicionMb(ed, Number(fila.dataset.i));
    alPulsar(ed, e);
  });
  modal.addEventListener('dblclick', (e) => {
    const fila = e.target.closest('.ed-mb');
    if (!fila || !ed.mb) return;
    elegirEdicionMb(ed, Number(fila.dataset.i));
    usarEdicionMb(ed);
  });
  modal.addEventListener('input', (e) => alEscribir(ed, e));
  modal.addEventListener('change', (e) => alCambiar(ed, e));
  modal.addEventListener('submit', (e) => alEnviar(ed, e));
  modal.addEventListener('keydown', (e) => alTeclear(ed, e));
  modal.addEventListener('paste', (e) => { if (esCelda(e.target)) pegarEnCelda(ed, e); });
  modal.addEventListener('focusin', (e) => alEnfocar(ed, e));
  modal.addEventListener('pointerdown', () => { ed.porRaton = true; });
  modal.addEventListener('dragenter', (e) => alArrastrar(ed, e));
  modal.addEventListener('dragover', (e) => alArrastrar(ed, e));
  modal.addEventListener('dragleave', (e) => alSalirDelArrastre(ed, e));
  modal.addEventListener('drop', (e) => alSoltar(ed, e));
}
