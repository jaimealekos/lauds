// El panel «Carpeta» del menú de una pista: enseña la carpeta de disco que la
// contiene (el padre de su fichero) y deja moverla a un destino cercano, con un
// selector navegable que empieza en la carpeta de arriba (sus hermanas a un
// clic; entrar y subir por las migas). Reutiliza el listado y el mover de
// carpetas ya existentes: aquí solo hay la interfaz y las funciones puras del
// nivel inicial y la ruta que se enseña.
//
// Sin el módulo de edición activo el menú ni siquiera llama a `abrirMoverPista`:
// quien decide entre «Carpeta» y «Copiar ruta» es `menuPista` de main.js.

import { edicionApi } from './edicion-api.js';
import { nombreDe, padreDe, partesRelativas, dentroDe, discoPorClave } from './edicion-utiles.js';
import { buscarCarpetas, carpetasConocidas, hijasConocidas, migasDeMover, veredictoDestino } from './edicion-carpetas.js';
import { moverCarpetas } from './edicion-cambios.js';
import { raicesBiblioteca } from './explorador.js';
import { ajustesAhora } from './config.js';
import { state } from './store.js';
import { openModal, toast } from './ui.js';
import { texto } from './idiomas.js';
import { esc, norm } from './fmt.js';
import { I } from './icons.js';

export const SEPARADOR_RUTA = ' › ';
const MS_GIRO = 300;
const NOMBRES_OCULTOS = ['@eaDir'];

const activo = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);

const visible = (nombre) => !nombre.startsWith('.') && !NOMBRES_OCULTOS.includes(nombre);

// -------------------------------------------------------------------- puro

/* La carpeta de disco de una pista: la del álbum (`album.f`, la misma que mueve
 * el Explorador; en un disco multi-CD es la del álbum, no la de `CD1`). Sin
 * álbum con ruta, el padre del fichero de la pista. null si no hay ruta. Pura. */
export function carpetaDeDisco(t, album) {
  if (album && album.f) return album.f;
  return t && t.f ? padreDe(t.f) : null;
}

/* La ruta de `abs` tal como la enseña el Explorador: relativa a su raíz de la
 * biblioteca, por tramos. Fuera de toda raíz cae al último nombre. Pura. */
export function rutaDeDisco(abs, raices) {
  if (!abs) return '';
  return partesRelativas(abs, raices || []).join(SEPARADOR_RUTA);
}

/* El nivel donde empieza el selector: el padre de `carpeta`, para tener sus
 * hermanas a un clic y poder subir desde ahí. null si `carpeta` no cuelga de
 * ninguna raíz o ES una raíz (la raíz de la biblioteca no se mueve). Pura. */
export function nivelInicial(carpeta, raices) {
  if (!carpeta) return null;
  const lista = raices || [];
  return lista.some((raiz) => dentroDe(carpeta, raiz)) ? padreDe(carpeta) : null;
}

/* El nivel de arriba de `nivel` (el padre), o null si ya es una raíz o no hay
 * nivel. Pura. */
export function subirDe(nivel, raices) {
  if (!nivel || (raices || []).includes(nivel)) return null;
  return padreDe(nivel);
}

/* Decora una lista de carpetas `{ruta, nombre}` con el motivo por el que no
 * valen como destino de `carpeta` (o '' si valen). Pura. */
export function opcionesDeLista(carpeta, carpetas) {
  return (carpetas || []).map(({ ruta, nombre, sub }) => ({
    ruta,
    nombre,
    sub,
    motivo: veredictoDestino([carpeta], ruta) === 'esLaQueMueves' ? 'edicion.mover.esLaQueMueves' : '',
  }));
}

/* Las subcarpetas del nivel `nivel` que pueden ser destino, con el motivo por
 * el que no vale la que se mueve (o la que cuelga de ella). `carpetas` son las
 * conocidas por el índice o el listado del servidor. Pura. */
export function opcionesDeNivel(carpeta, nivel, carpetas) {
  return opcionesDeLista(carpeta, hijasConocidas(nivel, carpetas || []));
}

/* ¿Vale «Mover aquí» con ese destino? Falso si es la carpeta que se mueve, una
 * de dentro, o su mismo padre (ya está ahí). Pura. */
export function puedeMover(carpeta, nivel) {
  return !!nivel && veredictoDestino([carpeta], nivel) === null;
}

// ------------------------------------------------------------------- panel

/* Abre el panel «Carpeta» de la pista `k`. Solo con el módulo activo; sin él no
 * se llama (lo decide el menú). */
export function abrirMoverPista(k) {
  const t = state.byKey.get(k);
  if (!t || !t.f) return;
  const raices = raicesBiblioteca();
  const carpeta = carpetaDeDisco(t, discoPorClave(state.albumByKey, t.bk));
  const nivel = nivelInicial(carpeta, raices);
  if (nivel === null) {
    toast(texto('edicion.moverPista.sinRaiz'), { error: true });
    return;
  }
  const dialogo = {
    k, t, carpeta, raices,
    actual: nivel,
    filas: [],
    activa: -1,
    busqueda: false,
    conocidas: null,
    carga: 0,
    temporizadorGiro: 0,
    moviendo: false,
  };
  openModal(htmlDialogo(dialogo), {
    onCancel: () => limpiarEscucha(dialogo),
    onOpen: (modal, cerrar) => montar(dialogo, modal, cerrar),
  });
}

function htmlDialogo(dialogo) {
  const absoluta = esc(dialogo.carpeta);
  const relativa = esc(rutaDeDisco(dialogo.carpeta, dialogo.raices));
  return `<h3>${esc(texto('edicion.moverPista.titulo', { nombre: dialogo.t.t }))}</h3>
    <div class="ed-error" role="alert" hidden></div>
    <p class="ed-mp-ruta">${esc(texto('edicion.moverPista.enDisco'))}
      <bdi class="ed-ruta" title="${absoluta}">${relativa}</bdi>
      <button class="accion icono" data-ed-mp="copiar" aria-label="${esc(texto('edicion.moverPista.copiar'))}" title="${esc(texto('edicion.moverPista.copiar'))}">${I.copiar}</button>
    </p>
    <div class="ed-mover-busca">${I.buscar}<input type="search" id="ed-mp-q" placeholder="${esc(texto('edicion.mover.buscar'))}" aria-label="${esc(texto('edicion.mover.buscar'))}" autocomplete="off"></div>
    <div class="ed-mover-barra">
      <nav class="migas ed-mover-migas" aria-label="${esc(texto('edicion.mover.migas'))}"></nav>
    </div>
    <div class="ed-mover-lista" role="listbox" aria-label="${esc(texto('edicion.mover.lista'))}" tabindex="0"></div>
    <div class="ed-mover-pie">
      <p class="ed-mover-destino">${esc(texto('edicion.mover.destino'))} <bdi class="ed-ruta"></bdi></p>
      <div class="modal-actions">
        <button class="btn" data-ed-mp="cancelar">${esc(texto('ui.cancelar'))}</button>
        <button class="btn primary" data-ed-mp="mover">${esc(texto('edicion.mover.aqui'))}</button>
      </div>
    </div>`;
}

function htmlFila(fila, indice, activa) {
  const prohibida = !!fila.motivo;
  const final = prohibida ? '<span></span>' : `<span class="ed-fila-ir">${I.chevR}</span>`;
  const sub = prohibida ? texto(fila.motivo) : (fila.sub || '');
  return `<div class="ed-fila${activa ? ' activa' : ''}" role="option" id="ed-mp-f-${indice}" data-i="${indice}" aria-selected="${activa}"${prohibida ? ' aria-disabled="true"' : ''}>`
    + `${I.carpeta}<span class="ed-fila-n">${esc(fila.nombre)}</span><span class="ed-fila-sub">${esc(sub)}</span>${final}</div>`;
}

// --------------------------------------------------------------- montaje

function montar(dialogo, modal, cerrar) {
  modal.classList.add('ed-mover', 'ed-mp');
  const ref = {
    modal,
    busca: modal.querySelector('#ed-mp-q'),
    migas: modal.querySelector('.ed-mover-migas'),
    lista: modal.querySelector('.ed-mover-lista'),
    ruta: modal.querySelector('.ed-mover-destino .ed-ruta'),
    error: modal.querySelector('.ed-error'),
    copiar: modal.querySelector('[data-ed-mp="copiar"]'),
    mover: modal.querySelector('[data-ed-mp="mover"]'),
    cancelar: modal.querySelector('[data-ed-mp="cancelar"]'),
  };
  dialogo.ref = ref;
  dialogo.cerrar = () => { limpiarEscucha(dialogo); cerrar(); };

  ref.cancelar.addEventListener('click', () => dialogo.cerrar());
  ref.copiar.addEventListener('click', () => copiarRuta(dialogo.carpeta));
  ref.mover.addEventListener('click', () => confirmar(dialogo));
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

async function copiarRuta(abs) {
  try { await navigator.clipboard.writeText(abs || ''); toast(texto('app.rutaCopiada')); }
  catch { toast(texto('app.errorCopiar'), { error: true }); }
}

/* El destino actual, en migas sin la raíz repetida. */
function rutaLegible(dialogo) {
  return migasDeMover(dialogo.actual, dialogo.raices, nombreBiblioteca()).map((m) => m.nombre).join(SEPARADOR_RUTA);
}

const nombreBiblioteca = () =>
  (state.indexMeta && state.indexMeta.section && state.indexMeta.section.title) || texto('vista.biblioteca');

function pintarMigas(dialogo) {
  const migas = migasDeMover(dialogo.actual, dialogo.raices, nombreBiblioteca());
  const sep = `<span class="miga-sep">${I.chevR}</span>`;
  dialogo.ref.migas.innerHTML = migas.map((miga, i) => (i === migas.length - 1
    ? `<span class="miga actual" aria-current="location">${esc(miga.nombre)}</span>`
    : `<button class="miga" data-ruta="${esc(miga.ruta)}">${esc(miga.nombre)}</button>`)).join(sep);
}

function pintarPie(dialogo) {
  const { ref } = dialogo;
  ref.ruta.textContent = rutaLegible(dialogo);
  const vale = puedeMover(dialogo.carpeta, dialogo.actual);
  ref.mover.disabled = dialogo.moviendo || !vale;
  const veredicto = veredictoDestino([dialogo.carpeta], dialogo.actual);
  if (veredicto) ref.mover.title = texto(veredicto === 'yaEsta' ? 'edicion.mover.yaEsta' : 'edicion.mover.esLaQueMueves');
  else ref.mover.removeAttribute('title');
}

function pintarLista(dialogo) {
  const { ref } = dialogo;
  ref.lista.innerHTML = dialogo.filas.map((f, i) => htmlFila(f, i, i === dialogo.activa)).join('');
  if (dialogo.activa >= 0) ref.lista.setAttribute('aria-activedescendant', `ed-mp-f-${dialogo.activa}`);
  else ref.lista.removeAttribute('aria-activedescendant');
  fijarActiva(dialogo, dialogo.activa);
}

function fijarActiva(dialogo, indice) {
  const { lista } = dialogo.ref;
  dialogo.activa = indice;
  for (const fila of lista.querySelectorAll('.ed-fila')) {
    const esta = Number(fila.dataset.i) === indice;
    fila.classList.toggle('activa', esta);
    fila.setAttribute('aria-selected', String(esta));
    if (esta) fila.scrollIntoView({ block: 'nearest' });
  }
  if (indice >= 0) lista.setAttribute('aria-activedescendant', `ed-mp-f-${indice}`);
}

function mostrarEstado(dialogo, html) {
  dialogo.ref.lista.innerHTML = html;
  dialogo.ref.lista.removeAttribute('aria-activedescendant');
}

// ------------------------------------------------------------ navegación

function ir(dialogo, ruta) {
  dialogo.actual = ruta;
  dialogo.ref.busca.value = '';
  dialogo.busqueda = false;
  cargarNivel(dialogo);
}

function entrar(dialogo, indice) {
  const fila = dialogo.filas[indice];
  if (!fila || fila.motivo) return;
  ir(dialogo, fila.ruta);
}

function subir(dialogo) {
  const arriba = subirDe(dialogo.actual, dialogo.raices);
  if (arriba !== null) ir(dialogo, arriba);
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
      carpetas = conocidas(dialogo);
    }
  } catch (error) {
    if (token !== dialogo.carga) return;
    clearTimeout(dialogo.temporizadorGiro);
    dialogo.filas = [];
    mostrarEstado(dialogo, `<div class="nada">${I.buscar}<div>${esc(texto('edicion.mover.errorLeer', { error: error.message }))}</div>`
      + `<button class="btn" data-ed-mp="reintentar">${esc(texto('edicion.mover.reintentar'))}</button></div>`);
    dialogo.ref.lista.querySelector('[data-ed-mp="reintentar"]').addEventListener('click', () => cargarNivel(dialogo));
    return;
  }
  if (token !== dialogo.carga) return;
  clearTimeout(dialogo.temporizadorGiro);
  dialogo.filas = opcionesDeNivel(dialogo.carpeta, dialogo.actual, carpetas);
  if (!dialogo.filas.length) {
    mostrarEstado(dialogo, `<div class="nada">${I.carpeta}<div>${esc(texto('edicion.mover.vacia'))}</div></div>`);
    return;
  }
  dialogo.activa = dialogo.filas.findIndex((f) => !f.motivo);
  pintarLista(dialogo);
}

// ---------------------------------------------------------------- buscar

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
  dialogo.filas = opcionesDeLista(dialogo.carpeta, encontradas);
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

// --------------------------------------------------------------- teclado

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

// ---------------------------------------------------------------- mover

function mostrarErrorDeMover(dialogo, error) {
  const existe = error.status === 409
    ? texto('edicion.mover.errorExiste', { destino: nombreDe(dialogo.actual), nombre: nombreDe(dialogo.carpeta) })
    : error.message;
  dialogo.ref.error.innerHTML = `${I.x}<div>${esc(existe)}</div>`;
  dialogo.ref.error.hidden = false;
}

function confirmar(dialogo) {
  const { ref } = dialogo;
  if (ref.mover.disabled || dialogo.moviendo || !puedeMover(dialogo.carpeta, dialogo.actual)) return;
  dialogo.moviendo = true;
  ref.error.hidden = true;
  ref.mover.setAttribute('aria-busy', 'true');
  ref.mover.textContent = texto('edicion.mover.moviendo');
  pintarPie(dialogo);
  moverCarpetas([dialogo.carpeta], dialogo.actual, {
    alResponder: () => dialogo.cerrar(),
    alFallar: (error) => {
      dialogo.moviendo = false;
      ref.mover.removeAttribute('aria-busy');
      ref.mover.textContent = texto('edicion.mover.aqui');
      pintarPie(dialogo);
      mostrarErrorDeMover(dialogo, error);
    },
  }).catch((error) => console.error('edicion-mover-pista: the move failed', error));
}
