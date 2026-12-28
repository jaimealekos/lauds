// El diálogo «Mover a…»: elegir una carpeta de destino entre las del disco y
// moverle las seleccionadas. Con `elegir` es solo un selector de carpeta (lo
// usa Soulseek para su destino) y resuelve con la ruta elegida.

import { edicionApi } from './edicion-api.js';
import { errorDeNombre, nombreDe, padreDe } from './edicion-utiles.js';
import {
  buscarCarpetas, carpetasConocidas, hijasConocidas, migasDeMover, veredictoDestino,
} from './edicion-carpetas.js';
import { crearCarpeta, moverCarpetas } from './edicion-cambios.js';
import { raicesBiblioteca } from './explorador.js';
import { ajustesAhora } from './config.js';
import { state } from './store.js';
import { openModal } from './ui.js';
import { texto } from './idiomas.js';
import { esc, norm } from './fmt.js';
import { I } from './icons.js';

const MS_GIRO = 300;                  // el giro de carga no sale antes de esto
const SEPARADOR_RUTA = ' › ';
const NOMBRES_OCULTOS = ['@eaDir'];

const activo = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);
const nombreBiblioteca = () =>
  (state.indexMeta && state.indexMeta.section && state.indexMeta.section.title) || texto('vista.biblioteca');

let ultimoDestino = null;             // el destino de la última vez que se movió algo, en esta sesión

const visible = (nombre) => !nombre.startsWith('.') && !NOMBRES_OCULTOS.includes(nombre);

/* Mover a… o, con `elegir = { titulo, boton, inicial }`, elegir una carpeta.
 * Sin `elegir` resuelve al cerrarse; con él, con la ruta elegida o null. */
export function abrirMover(rutas, { elegir } = {}) {
  return new Promise((resolver) => {
    const dialogo = {
      rutas,
      elegir,
      raices: raicesBiblioteca(),
      actual: '',
      filas: [],
      activa: -1,
      busqueda: false,
      conocidas: null,
      carga: 0,
      temporizadorGiro: 0,
      moviendo: false,
      resolver,
    };
    dialogo.actual = elegir
      ? (elegir.inicial || '')
      : (ultimoDestino ?? (rutas.length ? padreDe(rutas[0]) : ''));
    const titulo = elegir
      ? elegir.titulo
      : (rutas.length === 1
        ? texto('edicion.mover.tituloUno', { nombre: nombreDe(rutas[0]) })
        : texto('edicion.mover.tituloN', { n: rutas.length }));
    openModal(htmlDialogo(dialogo, titulo), {
      onCancel: () => { limpiarEscucha(dialogo); resolver(elegir ? null : undefined); },
      onOpen: (modal, cerrar) => montar(dialogo, modal, cerrar),
    });
  });
}

/* El selector de carpeta de Soulseek: resuelve con la ruta absoluta o null. */
export function elegirCarpeta({ inicial }) {
  return abrirMover([], {
    elegir: {
      titulo: texto('soulseek.destino.elegirTitulo'),
      boton: texto('soulseek.destino.elegirEsta'),
      inicial,
    },
  });
}

// ------------------------------------------------------------------- HTML

function htmlDialogo(dialogo, titulo) {
  const permiteNueva = !dialogo.elegir || activo();
  const rotuloBoton = dialogo.elegir ? dialogo.elegir.boton : texto('edicion.mover.aqui');
  const nueva = permiteNueva
    ? `<button class="accion icono" data-ed-mover="nueva" aria-label="${esc(texto('edicion.carpeta.nuevaAqui'))}" title="${esc(texto('edicion.carpeta.nuevaAqui'))}">${I.carpetaMas}</button>`
    : '';
  return `<h3>${esc(titulo)}</h3>
    <div class="ed-error" role="alert" hidden></div>
    <div class="ed-mover-busca">${I.buscar}<input type="search" id="ed-mover-q" placeholder="${esc(texto('edicion.mover.buscar'))}" aria-label="${esc(texto('edicion.mover.buscar'))}" autocomplete="off"></div>
    <div class="ed-mover-barra">
      <nav class="migas ed-mover-migas" aria-label="${esc(texto('edicion.mover.migas'))}"></nav>${nueva}
    </div>
    <div class="ed-mover-lista" role="listbox" aria-label="${esc(texto('edicion.mover.lista'))}" tabindex="0"></div>
    <div class="ed-mover-pie">
      <p class="ed-mover-destino">${esc(texto('edicion.mover.destino'))} <bdi class="ed-ruta"></bdi></p>
      <div class="modal-actions">
        <button class="btn" data-ed-mover="cancelar">${esc(texto('ui.cancelar'))}</button>
        <button class="btn primary" data-ed-mover="mover">${esc(rotuloBoton)}</button>
      </div>
    </div>`;
}

function htmlFila(fila, indice, activa) {
  const prohibida = !!fila.motivo;
  const final = prohibida ? '<span></span>' : `<span class="ed-fila-ir">${I.chevR}</span>`;
  const sub = prohibida ? fila.motivo : (fila.sub || '');
  return `<div class="ed-fila${activa ? ' activa' : ''}" role="option" id="ed-f-${indice}" data-i="${indice}" aria-selected="${activa}"${prohibida ? ' aria-disabled="true"' : ''}>`
    + `${I.carpeta}<span class="ed-fila-n">${esc(fila.nombre)}</span><span class="ed-fila-sub">${esc(sub)}</span>${final}</div>`;
}

// ------------------------------------------------------------- el diálogo

function montar(dialogo, modal, cerrar) {
  modal.classList.add('ed-mover');
  const ref = {
    modal,
    busca: modal.querySelector('#ed-mover-q'),
    migas: modal.querySelector('.ed-mover-migas'),
    lista: modal.querySelector('.ed-mover-lista'),
    ruta: modal.querySelector('.ed-ruta'),
    error: modal.querySelector('.ed-error'),
    nueva: modal.querySelector('[data-ed-mover="nueva"]'),
    mover: modal.querySelector('[data-ed-mover="mover"]'),
    cancelar: modal.querySelector('[data-ed-mover="cancelar"]'),
  };
  dialogo.ref = ref;
  dialogo.cerrar = () => { limpiarEscucha(dialogo); cerrar(); };

  ref.cancelar.addEventListener('click', () => {
    dialogo.cerrar();
    dialogo.resolver(dialogo.elegir ? null : undefined);
  });
  ref.mover.addEventListener('click', () => confirmar(dialogo));
  if (ref.nueva) ref.nueva.addEventListener('click', () => filaNueva(dialogo));
  ref.migas.addEventListener('click', (e) => {
    const miga = e.target.closest('button.miga');
    if (miga) ir(dialogo, miga.dataset.ruta);
  });
  ref.lista.addEventListener('click', (e) => {
    const fila = e.target.closest('.ed-fila[data-i]');
    if (fila) entrar(dialogo, Number(fila.dataset.i));
  });
  ref.lista.addEventListener('keydown', (e) => alTeclearEnLista(dialogo, e));
  ref.busca.addEventListener('input', () => buscar(dialogo));
  ref.busca.addEventListener('keydown', (e) => alTeclearEnBuscador(dialogo, e));
  modal.addEventListener('keydown', (e) => {
    if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) { e.preventDefault(); confirmar(dialogo); }
  });
  dialogo.escucha = (e) => {
    if (e.key === 'Escape' && ref.busca.value) { e.stopPropagation(); ref.busca.value = ''; buscar(dialogo); }
  };
  window.addEventListener('keydown', dialogo.escucha, true);
  cargarNivel(dialogo);
}

function limpiarEscucha(dialogo) {
  if (dialogo.escucha) window.removeEventListener('keydown', dialogo.escucha, true);
  dialogo.escucha = null;
}

/* El texto de la carpeta de destino: sus migas, sin la raíz repetida. */
function rutaLegible(dialogo) {
  return migasDeMover(dialogo.actual, dialogo.raices, nombreBiblioteca()).map((m) => m.nombre).join(SEPARADOR_RUTA);
}

function pintarMigas(dialogo) {
  const migas = migasDeMover(dialogo.actual, dialogo.raices, nombreBiblioteca());
  const sep = `<span class="miga-sep">${I.chevR}</span>`;
  dialogo.ref.migas.innerHTML = migas.map((miga, i) => (i === migas.length - 1
    ? `<span class="miga actual" aria-current="location">${esc(miga.nombre)}</span>`
    : `<button class="miga" data-ruta="${esc(miga.ruta)}">${esc(miga.nombre)}</button>`)).join(sep);
}

/* Motivo por el que «Mover aquí» no vale, o null. En modo elegir siempre vale. */
function veredictoActual(dialogo) {
  if (dialogo.elegir) return null;
  return veredictoDestino(dialogo.rutas, dialogo.actual);
}

function pintarPie(dialogo) {
  const { ref } = dialogo;
  ref.ruta.textContent = rutaLegible(dialogo);
  const veredicto = veredictoActual(dialogo);
  const sinCarpeta = !dialogo.actual;
  ref.mover.disabled = dialogo.moviendo || sinCarpeta || !!veredicto;
  const motivo = veredicto ? texto(veredicto === 'yaEsta' ? 'edicion.mover.yaEsta' : 'edicion.mover.esLaQueMueves') : '';
  if (motivo) ref.mover.title = motivo; else ref.mover.removeAttribute('title');
  if (ref.nueva) ref.nueva.disabled = sinCarpeta || dialogo.moviendo;
}

function pintarLista(dialogo) {
  const { ref } = dialogo;
  ref.lista.innerHTML = dialogo.filas.map((f, i) => htmlFila(f, i, i === dialogo.activa)).join('');
  if (dialogo.activa >= 0) ref.lista.setAttribute('aria-activedescendant', `ed-f-${dialogo.activa}`);
  else ref.lista.removeAttribute('aria-activedescendant');
  fijarActiva(dialogo, dialogo.activa);
}

/* Marca la fila activa y la deja a la vista. */
function fijarActiva(dialogo, indice) {
  const { lista } = dialogo.ref;
  dialogo.activa = indice;
  for (const fila of lista.querySelectorAll('.ed-fila')) {
    const esta = Number(fila.dataset.i) === indice;
    fila.classList.toggle('activa', esta);
    fila.setAttribute('aria-selected', String(esta));
    if (esta) fila.scrollIntoView({ block: 'nearest' });
  }
  if (indice >= 0) lista.setAttribute('aria-activedescendant', `ed-f-${indice}`);
}

function mostrarEstado(dialogo, html) {
  dialogo.ref.lista.innerHTML = html;
  dialogo.ref.lista.removeAttribute('aria-activedescendant');
}

// ------------------------------------------------------------- navegación

function ir(dialogo, ruta) {
  dialogo.actual = ruta;
  dialogo.ref.busca.value = '';
  dialogo.busqueda = false;
  cargarNivel(dialogo);
}

/* Entra en la fila `indice` (si no está prohibida). */
function entrar(dialogo, indice) {
  const fila = dialogo.filas[indice];
  if (!fila || fila.motivo) return;
  ir(dialogo, fila.ruta);
}

function subir(dialogo) {
  if (!dialogo.actual) return;
  const migas = migasDeMover(dialogo.actual, dialogo.raices, nombreBiblioteca());
  if (migas.length > 1) ir(dialogo, migas[migas.length - 2].ruta);
}

function filasDeNivel(dialogo, carpetas) {
  return carpetas.map(({ ruta, nombre }) => {
    const prohibida = !dialogo.elegir && veredictoDestino(dialogo.rutas, ruta) === 'esLaQueMueves';
    return { ruta, nombre, motivo: prohibida ? texto('edicion.mover.esLaQueMueves') : '' };
  });
}

function conocidas(dialogo) {
  if (!dialogo.conocidas) dialogo.conocidas = carpetasConocidas(state.albums, dialogo.raices);
  return dialogo.conocidas;
}

/* Lee el nivel actual: del servidor con Edición encendida, del índice si no. */
async function cargarNivel(dialogo) {
  const token = ++dialogo.carga;
  dialogo.ref.error.hidden = true;
  pintarMigas(dialogo);
  pintarPie(dialogo);
  clearTimeout(dialogo.temporizadorGiro);
  dialogo.temporizadorGiro = setTimeout(() => {
    if (token === dialogo.carga) mostrarEstado(dialogo, `<div class="cargando"><span class="giro"></span></div>`);
  }, MS_GIRO);
  let carpetas;
  try {
    if (activo()) {
      const listado = await edicionApi.carpetas(dialogo.actual || undefined);
      carpetas = (listado.carpetas || []).filter((c) => visible(c.nombre));
    } else {
      carpetas = hijasConocidas(dialogo.actual, conocidas(dialogo));
    }
  } catch (error) {
    if (token !== dialogo.carga) return;
    clearTimeout(dialogo.temporizadorGiro);
    dialogo.filas = [];
    mostrarEstado(dialogo, `<div class="nada">${I.buscar}<div>${esc(texto('edicion.mover.errorLeer', { error: error.message }))}</div>`
      + `<button class="btn" data-ed-mover="reintentar">${esc(texto('edicion.mover.reintentar'))}</button></div>`);
    dialogo.ref.lista.querySelector('[data-ed-mover="reintentar"]').addEventListener('click', () => cargarNivel(dialogo));
    return;
  }
  if (token !== dialogo.carga) return;
  clearTimeout(dialogo.temporizadorGiro);
  dialogo.filas = filasDeNivel(dialogo, carpetas);
  if (!dialogo.filas.length) {
    mostrarEstado(dialogo, `<div class="nada">${I.carpeta}<div>${esc(texto('edicion.mover.vacia'))}</div></div>`);
    return;
  }
  dialogo.activa = dialogo.filas.findIndex((f) => !f.motivo);
  pintarLista(dialogo);
}

// ----------------------------------------------------------------- buscar

function buscar(dialogo) {
  const consulta = dialogo.ref.busca.value;
  if (!norm(consulta).trim()) {
    dialogo.busqueda = false;
    cargarNivel(dialogo);
    return;
  }
  dialogo.busqueda = true;
  dialogo.carga++;
  clearTimeout(dialogo.temporizadorGiro);
  const encontradas = buscarCarpetas(consulta, conocidas(dialogo));
  dialogo.filas = filasDeNivel(dialogo, encontradas).map((fila, i) => ({ ...fila, sub: encontradas[i].sub }));
  if (!dialogo.filas.length) {
    mostrarEstado(dialogo, `<div class="nada">${I.buscar}<div>${esc(texto('edicion.mover.sinResultados'))}</div></div>`);
    return;
  }
  dialogo.activa = dialogo.filas.findIndex((f) => !f.motivo);
  pintarLista(dialogo);
}

function alTeclearEnBuscador(dialogo, e) {
  if (!dialogo.busqueda || !dialogo.filas.length) return;
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const paso = e.key === 'ArrowDown' ? 1 : -1;
    fijarActiva(dialogo, Math.min(dialogo.filas.length - 1, Math.max(0, dialogo.activa + paso)));
  } else if (e.key === 'Enter' && !(e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    entrar(dialogo, dialogo.activa);
  }
}

// ----------------------------------------------------------------- teclado

function alTeclearEnLista(dialogo, e) {
  const { filas } = dialogo;
  if (!filas.length) return;
  const mover = (indice) => fijarActiva(dialogo, Math.min(filas.length - 1, Math.max(0, indice)));
  if (e.key === 'ArrowDown') mover(dialogo.activa + 1);
  else if (e.key === 'ArrowUp') mover(dialogo.activa - 1);
  else if (e.key === 'Home') mover(0);
  else if (e.key === 'End') mover(filas.length - 1);
  else if ((e.key === 'ArrowRight' || (e.key === 'Enter' && !(e.ctrlKey || e.metaKey))) && dialogo.activa >= 0) entrar(dialogo, dialogo.activa);
  else if (e.key === 'ArrowLeft' || e.key === 'Backspace') subir(dialogo);
  else if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey && e.key.trim()) {
    const letra = norm(e.key);
    const desde = dialogo.activa + 1;
    const orden = [...filas.keys()].map((i) => (i + desde) % filas.length);
    const salto = orden.find((i) => norm(filas[i].nombre).startsWith(letra));
    if (salto === undefined) return;
    mover(salto);
  } else return;
  e.preventDefault();
}

// ----------------------------------------------------------- nueva carpeta

/* La fila provisional con el campo de nombre: Intro crea la carpeta y entra en ella. */
function filaNueva(dialogo) {
  const { lista } = dialogo.ref;
  if (!dialogo.actual || lista.querySelector('.ed-fila-nueva')) return;
  const nada = lista.querySelector('.nada, .cargando');
  if (nada) lista.innerHTML = '';
  const fila = document.createElement('div');
  fila.className = 'ed-fila ed-fila-nueva';
  fila.innerHTML = `${I.carpeta}<input class="ed-renombrar" spellcheck="false" aria-label="${esc(texto('edicion.carpeta.nombreNuevo'))}"><span class="ed-fila-sub"></span><span></span>`;
  lista.prepend(fila);
  const campo = fila.querySelector('input');
  const aviso = fila.querySelector('.ed-fila-sub');
  campo.value = texto('edicion.carpeta.nombrePorDefecto');
  let creando = false;
  const quitar = () => { if (!creando) { fila.remove(); if (!lista.children.length) cargarNivel(dialogo); } };
  campo.addEventListener('keydown', (e) => {
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); quitar(); return; }
    if (e.key !== 'Enter') return;
    e.preventDefault();
    const error = errorDeNombre(campo.value);
    if (!campo.value) { quitar(); return; }
    if (error) {
      campo.setAttribute('aria-invalid', 'true');
      aviso.textContent = texto(error.clave, error.datos);
      return;
    }
    creando = true;
    campo.disabled = true;
    crearCarpeta(dialogo.actual, campo.value, {
      alResponder: (respuesta) => ir(dialogo, respuesta.ruta),
      alFallar: (fallo) => {
        creando = false;
        campo.disabled = false;
        campo.setAttribute('aria-invalid', 'true');
        aviso.textContent = fallo.status === 409 ? texto('edicion.carpeta.errExiste') : fallo.message;
        campo.focus();
      },
    }).catch((fallo) => console.error('edicion-mover: the folder creation failed', fallo));
  });
  campo.addEventListener('blur', quitar);
  campo.focus();
  campo.select();
}

// ------------------------------------------------------------------ mover

function mostrarErrorDeMover(dialogo, error) {
  const bloque = dialogo.ref.error;
  const existe = error.status === 409
    ? texto('edicion.mover.errorExiste', { destino: nombreDe(dialogo.actual), nombre: nombreDe(dialogo.rutas[0]) })
    : error.message;
  bloque.innerHTML = `${I.x}<div>${esc(existe)}</div>`;
  bloque.hidden = false;
}

function confirmar(dialogo) {
  const { ref } = dialogo;
  if (ref.mover.disabled || dialogo.moviendo || !dialogo.actual) return;
  if (dialogo.elegir) {
    dialogo.cerrar();
    dialogo.resolver(dialogo.actual);
    return;
  }
  const destino = dialogo.actual;
  dialogo.moviendo = true;
  ref.error.hidden = true;
  ref.mover.setAttribute('aria-busy', 'true');
  ref.mover.innerHTML = `<span class="spinner"></span>${esc(texto('edicion.mover.moviendo'))}`;
  pintarPie(dialogo);
  moverCarpetas(dialogo.rutas, destino, {
    alResponder: () => {
      ultimoDestino = destino;
      dialogo.cerrar();
      dialogo.resolver(undefined);
    },
    alFallar: (error) => {
      dialogo.moviendo = false;
      ref.mover.removeAttribute('aria-busy');
      ref.mover.textContent = texto('edicion.mover.aqui');
      pintarPie(dialogo);
      mostrarErrorDeMover(dialogo, error);
    },
  }).catch((error) => console.error('edicion-mover: the move failed', error));
}
