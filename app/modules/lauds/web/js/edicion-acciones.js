// Las acciones de Edición fuera del editor: el «⋯» y el clic derecho de discos
// y carpetas, la tecla E, el teclado del Explorador, el diálogo «Borrar», las
// marcas de ocupado y la navegación tras cada operación. Los oyentes cuelgan
// del documento y miran los ajustes antes de actuar: con el módulo apagado no
// hacen nada.

import { accionDeTecla, anclaMenu, entradasMenuCarpeta, entradasMenuDisco } from './edicion-carpetas.js';
import { abrirBorrarCarpetas, abrirBorrarDisco } from './edicion-borrar.js';
import { abrirEditor } from './edicion-editor.js';
import { abrirCaratula } from './edicion-caratula.js';
import {
  nuevaCarpeta, renombrarEnSitio, seleccionadas, seleccionarTodas, vaciarSeleccion, entrarModoSeleccion,
} from './edicion-explorador.js';
import { abrirMover } from './edicion-mover.js';
import { raicesBiblioteca } from './explorador.js';
import { resolverEdicion } from './atajos.js';
import { ajustesAhora } from './config.js';
import { openMenu } from './ui.js';
import { texto } from './idiomas.js';
import { hashActual } from './direccion.js';

export { abrirBorrarCarpetas, abrirBorrarDisco } from './edicion-borrar.js';
export { navegarTras } from './edicion-cambios.js';

const ANCHO_ESTRECHO = 900;          // px: por debajo, «copiar ruta» y «refrescar» pasan al menú
const ANCHO_MENU = 220;              // px mínimos del menú de la página de disco
const PREFIJO_EXPLORADOR = '#/explorador/';
const SELECTOR_TARJETA = '.tarjeta[data-album], .tarjeta[data-carpeta]';
const SELECTOR_CAMPO = 'input, textarea, select, [contenteditable]:not([contenteditable="false"])';

const activo = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);
const hayDialogo = () => !!document.getElementById('modal-root')?.childElementCount;
const estrecho = () => window.matchMedia(`(max-width: ${ANCHO_ESTRECHO}px)`).matches;
const punteroFino = () => window.matchMedia('(pointer: fine)').matches;

// ------------------------------------------------------------------- menús

/* Las entradas puras, en items de `openMenu`. */
function aItemsMenu(entradas, ejecutar) {
  return entradas.map((entrada) => {
    if (entrada.separador) return { sep: true };
    return {
      id: entrada.id,
      icon: entrada.icono,
      label: texto(entrada.clave, entrada.datos),
      sub: entrada.sub,
      danger: entrada.peligro,
      disabled: entrada.desactivado,
      action: () => ejecutar(entrada.id),
    };
  });
}

function abrirMenuEn(items, boton, x, y, opciones) {
  if (boton) {
    const ancla = anclaMenu(boton.getBoundingClientRect(), x, y);
    x = ancla.x;
    y = ancla.y;
    boton.setAttribute('aria-expanded', 'true');
  }
  openMenu(items, x, y, opciones);
}

/* Devuelve a falso el `aria-expanded` de los botones cuando el menú se cierra. */
function vigilarCierreDeMenus() {
  const raiz = document.getElementById('ctx-root');
  if (!raiz) return;
  new MutationObserver(() => {
    if (raiz.childElementCount) return;
    for (const boton of document.querySelectorAll('[data-album-mas][aria-expanded="true"], [data-tarjeta-mas][aria-expanded="true"]')) {
      boton.setAttribute('aria-expanded', 'false');
    }
  }).observe(raiz, { childList: true });
}

function menuDisco(bk, boton, x, y, { enPagina }) {
  const ejecutar = (id) => {
    if (id === 'coleccion') {
      const ancla = anclaMenu(boton && boton.getBoundingClientRect(), x, y);
      anadirAColeccion(Number(bk), ancla.x, ancla.y);
    } else if (id === 'editar') abrirEditor(bk);
    else if (id === 'caratula') abrirCaratula(bk);
    else if (id === 'borrar') abrirBorrarDisco(bk);
    else if (id === 'copiarRuta') document.querySelector('[data-copiar-album]')?.click();
    else if (id === 'refrescar') document.querySelector('[data-refrescar-album]')?.click();
  };
  const items = aItemsMenu(entradasMenuDisco({ enPagina, estrecho: enPagina && estrecho() }), ejecutar);
  abrirMenuEn(items, boton, x, y, enPagina ? { minWidth: ANCHO_MENU } : undefined);
}

function menuCarpeta(abs, boton, x, y) {
  const elegidas = seleccionadas();
  const esSeleccionada = elegidas.includes(abs);
  const tarjeta = [...document.querySelectorAll('.tarjeta[data-carpeta]')].find((t) => t.dataset.carpeta === abs);
  const entradas = entradasMenuCarpeta({
    n: esSeleccionada ? elegidas.length : 1,
    esSeleccionada,
    esRaiz: raicesBiblioteca().includes(abs),
    tactil: !window.matchMedia('(hover: hover)').matches,
    esDisco: !!tarjeta && tarjeta.dataset.album !== undefined,
  });
  const objetivo = esSeleccionada ? elegidas : [abs];
  const ejecutar = (id) => {
    if (id === 'editar') abrirEditor(tarjeta.dataset.album);
    else if (id === 'renombrar') renombrarEnSitio(abs);
    else if (id === 'mover') abrirMover(objetivo);
    else if (id === 'nuevaDentro') nuevaCarpeta(abs, { enDialogo: true });
    else if (id === 'seleccionar') entrarModoSeleccion(abs);
    else if (id === 'borrar') abrirBorrarCarpetas(objetivo);
  };
  abrirMenuEn(aItemsMenu(entradas, ejecutar), boton, x, y);
}

/* `objetivo` de un «⋯» de tarjeta: 'disco:<k>' o 'carpeta:<abs>'. */
function menuDeObjetivo(objetivo, boton, x, y) {
  const separador = objetivo.indexOf(':');
  const tipo = objetivo.slice(0, separador);
  const clave = objetivo.slice(separador + 1);
  if (tipo === 'disco') menuDisco(clave, boton, x, y, { enPagina: false });
  else menuCarpeta(clave, boton, x, y);
}

// ------------------------------------------------------------------ oyentes

function alHacerClic(e) {
  if (!activo()) return;
  const objetivo = e.target.closest('[data-editar-album], [data-album-mas], [data-tarjeta-mas], [data-nueva-carpeta], [data-caratula-album]');
  if (!objetivo || objetivo.disabled) return;
  e.preventDefault();
  e.stopPropagation();
  if (objetivo.dataset.editarAlbum !== undefined) abrirEditor(objetivo.dataset.editarAlbum);
  else if (objetivo.dataset.caratulaAlbum !== undefined) abrirCaratula(objetivo.dataset.caratulaAlbum);
  else if (objetivo.dataset.albumMas !== undefined) menuDisco(objetivo.dataset.albumMas, objetivo, 0, 0, { enPagina: true });
  else if (objetivo.dataset.tarjetaMas !== undefined) menuDeObjetivo(objetivo.dataset.tarjetaMas, objetivo, 0, 0);
  else nuevaCarpeta(objetivo.dataset.nuevaCarpeta, { enDialogo: false });
}

/* El clic derecho sobre una tarjeta: el mismo menú, en el sitio del puntero. */
function alPedirMenuContextual(e) {
  if (!activo() || !punteroFino()) return;
  const tarjeta = e.target.closest(SELECTOR_TARJETA);
  if (!tarjeta || tarjeta.classList.contains('ed-ocupada') || e.target.closest(SELECTOR_CAMPO)) return;
  const abs = tarjeta.dataset.carpeta;
  if (abs && hashActual().startsWith(PREFIJO_EXPLORADOR)) menuCarpeta(abs, null, e.clientX, e.clientY);
  else if (tarjeta.dataset.album !== undefined) menuDisco(tarjeta.dataset.album, null, e.clientX, e.clientY, { enPagina: false });
  else return;
  e.preventDefault();
}

/* La tarjeta de carpeta a la que apunta F2 o Supr: la que tiene el foco, si
 * no la señalada por el puntero. */
function tarjetaObjetivo() {
  const enfocada = document.activeElement && document.activeElement.closest?.('.tarjeta[data-carpeta]');
  if (enfocada) return enfocada;
  return [...document.querySelectorAll('.tarjeta[data-carpeta]:hover')].pop() || null;
}

/* Aplica la tecla de Edición; false si no tiene nada que hacer (la decide
 * `accionDeTecla`) y la tecla debe seguir su camino. */
function accionDeTeclado(accion) {
  const tarjeta = tarjetaObjetivo();
  const que = accionDeTecla({
    accion,
    hash: hashActual(),
    elegidas: seleccionadas(),
    rutaTarjeta: tarjeta ? tarjeta.dataset.carpeta : null,
    raices: raicesBiblioteca(),
  });
  if (!que) return false;
  if (que.hace === 'editar') abrirEditor(que.bk);
  else if (que.hace === 'quitarSel') vaciarSeleccion();
  else if (que.hace === 'todas') seleccionarTodas();
  else if (que.hace === 'renombrar') renombrarEnSitio(que.ruta);
  else abrirBorrarCarpetas(que.rutas);
  return true;
}

/* Capturando, para adelantarse al teclado de main.js. Las teclas de edición
 * (E, F2, Supr, Ctrl+A) no valen dentro de un campo; Esc para quitar la
 * selección tampoco, porque ahí Esc cierra el campo. */
function alPulsarTecla(e) {
  if (!activo() || hayDialogo()) return;
  const atajo = resolverEdicion(e);
  if (!atajo) return;
  if (e.target.closest && e.target.closest(SELECTOR_CAMPO)) return;
  if (accionDeTeclado(atajo.accion)) {
    e.preventDefault();
    e.stopPropagation();
  }
}

// ----------------------------------------------------------------- ocupado

/* Marca o desmarca las tarjetas y botones del objetivo de una operación. */
function marcarOcupado({ ocupar, estado }) {
  if (!ocupar) return;
  const ocupada = estado === 'empieza';
  const clave = String(ocupar.clave);
  const tarjetas = [...document.querySelectorAll('.tarjeta')].filter((t) => (
    ocupar.tipo === 'disco' ? t.dataset.album === clave : t.dataset.carpeta === clave));
  for (const tarjeta of tarjetas) {
    tarjeta.classList.toggle('ed-ocupada', ocupada);
    const arte = tarjeta.querySelector('.tarjeta-arte');
    const giro = arte && arte.querySelector(':scope > .giro');
    if (ocupada && arte && !giro) arte.insertAdjacentHTML('beforeend', '<span class="giro" aria-hidden="true"></span>');
    else if (!ocupada && giro) giro.remove();
  }
  if (ocupar.tipo !== 'disco') return;
  for (const boton of document.querySelectorAll('[data-editar-album], [data-album-mas], [data-caratula-album]')) {
    if ((boton.dataset.editarAlbum ?? boton.dataset.albumMas ?? boton.dataset.caratulaAlbum) !== clave) continue;
    boton.disabled = ocupada;
    if (ocupada) boton.title = texto('edicion.accion.ocupado'); else boton.removeAttribute('title');
  }
}

// ------------------------------------------------------------------- montaje

let montado = false;
/* «Añadir a colección» del menú del disco: la pone `main.js` al montar, que es
 * quien conoce el menú de colecciones; así este módulo no lo importa (sería
 * circular). */
let anadirAColeccion = null;

/* Engancha los oyentes del módulo. Una segunda llamada no los duplica, pero sí
 * actualiza «Añadir a colección» si se pasa otra vez. */
export function montarEdicion({ anadirAColeccion: anadir } = {}) {
  if (anadir) anadirAColeccion = anadir;
  if (montado) return;
  montado = true;
  document.addEventListener('click', alHacerClic, true);
  document.addEventListener('contextmenu', alPedirMenuContextual);
  document.addEventListener('keydown', alPulsarTecla, true);
  document.addEventListener('lauds:edicion-op', (e) => marcarOcupado(e.detail || {}));
  vigilarCierreDeMenus();
}
