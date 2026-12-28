// Edición sobre la vista `#/explorador/…` ya pintada: selección múltiple de
// carpetas, renombrar en el sitio (F2), nueva carpeta, arrastrar y soltar,
// y las tarjetas de carpetas que el índice no conoce (vacías o sin música).
// Todo cuelga de la vista por delegación y mira los ajustes antes de actuar.

import { edicionApi } from './edicion-api.js';
import { errorDeNombre, htmlTarjetaMas, nombreDe, padreDe } from './edicion-utiles.js';
import { aplicarRutas, carpetaEnOperacion, lanzarOperacion } from './edicion-operaciones.js';
import { rotuloArrastre, veredictoDestino } from './edicion-carpetas.js';
import { abrirBorrarCarpetas } from './edicion-borrar.js';
import {
  carpetaAbierta, crearCarpeta, destellarTrasRepintar, moverCarpetas, navegarPorMapa,
} from './edicion-cambios.js';
import { unir } from './rutas.js';
import { abrirMover } from './edicion-mover.js';
import { raicesBiblioteca, rutaExploradorDe } from './explorador.js';
import { clicEnSeleccion, SIN_SELECCION } from './seleccion.js';
import { ajustesAhora } from './config.js';
import { promptModal, toast } from './ui.js';
import { texto, plural } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { alCambiar, hashActual } from './direccion.js';

const UMBRAL_ARRASTRE = 6;            // px que hay que mover el puntero para que empiece un arrastre
const BORDE_AUTODESPLAZAMIENTO = 60;  // px del borde de la vista donde se desplaza sola
const PASO_AUTODESPLAZAMIENTO = 12;   // px por fotograma
const MS_VUELTA_FANTASMA = 160;
const MS_TRAGAR_CLIC = 60;            // el clic que sigue a soltar un arrastre no navega
const ANCHO_COMPACTO = 600;           // px: por debajo, la barra de selección usa el texto corto
const SELECTOR_TARJETA = '.tarjeta[data-carpeta]';
const SELECTOR_REJILLA = '#vista-in .rejilla[data-carpeta-padre]';

const activo = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);
const punteroFino = () => window.matchMedia('(pointer: fine)').matches;
const punteroGrueso = () => window.matchMedia('(pointer: coarse)').matches;
const esRaiz = (abs) => raicesBiblioteca().includes(abs);

let seleccion = SIN_SELECCION;
let modoToque = false;            // «Seleccionar» del menú en pantallas táctiles: cada toque marca
let barra = null;
let campoAbierto = null;          // { descartar() } del campo de nombre que haya en pantalla
let arrastre = null;              // estado del arrastre en curso
let pendienteDeArrastre = null;   // pulsación sobre una tarjeta que aún no ha pasado el umbral
let tragarClic = false;
let rutasMarcadas = [];           // rutas de la selección: las tarjetas cambian en cada repintado
let rutaFoco = null;              // la carpeta de la tarjeta que tuvo el foco por última vez
const vistasMontadas = new WeakSet();

// ----------------------------------------------------------------- tarjetas

const rejillaAbierta = () => document.querySelector(SELECTOR_REJILLA);

/* Las tarjetas de carpeta que se pueden seleccionar, en el orden del DOM. */
function tarjetasSeleccionables() {
  const rejilla = rejillaAbierta();
  if (!rejilla) return [];
  return [...rejilla.querySelectorAll(`:scope > ${SELECTOR_TARJETA}`)]
    .filter((t) => !t.classList.contains('ed-nueva') && !esRaiz(t.dataset.carpeta));
}

const tarjetaDe = (abs) => [...document.querySelectorAll(SELECTOR_TARJETA)].find((t) => t.dataset.carpeta === abs) || null;

/* Las rutas absolutas de las carpetas seleccionadas. */
export function seleccionadas() {
  const tarjetas = tarjetasSeleccionables();
  return seleccion.seleccion.map((i) => tarjetas[i]).filter(Boolean).map((t) => t.dataset.carpeta);
}

// ---------------------------------------------------------------- selección

function htmlBarra() {
  const n = seleccion.seleccion.length;
  const rotulo = window.matchMedia(`(max-width: ${ANCHO_COMPACTO}px)`).matches
    ? texto('edicion.seleccion.corto', { n })
    : plural('edicion.seleccion.n', n);
  const final = modoToque
    ? `<button class="btn" data-ed-sel="hecho">${esc(texto('edicion.seleccion.hecho'))}</button>`
    : `<button class="icono-btn" data-ed-sel="quitar" aria-label="${esc(texto('edicion.seleccion.quitar'))}" title="${esc(texto('edicion.seleccion.quitar'))}">${I.x}</button>`;
  const desactivado = n ? '' : ' disabled';
  return `<span class="ed-barra-n">${esc(rotulo)}</span>
    <button class="accion" data-ed-sel="mover"${desactivado}>${I.mover}<span>${esc(texto('edicion.carpeta.mover'))}</span></button>
    <button class="accion ed-peligro" data-ed-sel="borrar"${desactivado}>${I.papelera}<span>${esc(texto('edicion.carpeta.borrar'))}</span></button>
    ${final}`;
}

function quitarBarra() {
  if (barra) barra.remove();
  barra = null;
}

function alPulsarBarra(e) {
  const boton = e.target.closest('[data-ed-sel]');
  if (!boton || boton.disabled) return;
  const que = boton.dataset.edSel;
  if (que === 'mover') abrirMover(seleccionadas());
  else if (que === 'borrar') abrirBorrarCarpetas(seleccionadas());
  else vaciarSeleccion();
}

/* Pinta clases, `aria-selected` y la barra según `seleccion`. */
function pintarSeleccion() {
  const tarjetas = tarjetasSeleccionables();
  rutasMarcadas = seleccionadas();
  const marcadas = new Set(seleccion.seleccion);
  const hay = marcadas.size > 0 || modoToque;
  for (const [i, tarjeta] of tarjetas.entries()) {
    const esta = marcadas.has(i);
    tarjeta.classList.toggle('ed-sel', esta);
    if (hay) tarjeta.setAttribute('aria-selected', String(esta)); else tarjeta.removeAttribute('aria-selected');
  }
  const rejilla = rejillaAbierta();
  if (rejilla) {
    rejilla.classList.toggle('ed-seleccionando', hay);
    if (hay) rejilla.setAttribute('aria-multiselectable', 'true'); else rejilla.removeAttribute('aria-multiselectable');
  }
  if (!hay) { quitarBarra(); return; }
  if (!barra) {
    barra = document.createElement('div');
    barra.className = 'ed-barra-sel';
    barra.setAttribute('role', 'toolbar');
    barra.setAttribute('aria-label', texto('edicion.carpeta.seleccionar'));
    barra.addEventListener('click', alPulsarBarra);
    document.body.appendChild(barra);
  }
  barra.innerHTML = htmlBarra();
}

export function vaciarSeleccion() {
  seleccion = SIN_SELECCION;
  modoToque = false;
  pintarSeleccion();
}

export function seleccionarTodas() {
  const n = tarjetasSeleccionables().length;
  seleccion = { seleccion: Array.from({ length: n }, (_, i) => i), ancla: n ? 0 : -1 };
  pintarSeleccion();
}

// ------------------------------------------------- selección y foco al repintar

/* El campo de nombre está dentro de la tarjeta: al cerrarlo, el foco vuelve a ella. */
function alEnfocar(e) {
  const tarjeta = e.target.closest(SELECTOR_TARJETA);
  rutaFoco = tarjeta ? tarjeta.dataset.carpeta : null;
}

/* Un cambio de rutas se lleva con él lo seleccionado y el foco. */
function alCambiarRutas({ detail: { mapa } }) {
  const nuevas = (rutas) => aplicarRutas(rutas.map((f) => ({ f })), mapa).map((t) => t.f);
  rutasMarcadas = nuevas(rutasMarcadas);
  if (rutaFoco) [rutaFoco] = nuevas([rutaFoco]);
}

/* Marca esas rutas en las tarjetas de ahora; lo que ya no esté en esta carpeta
 * (movido a otra, otra vista) queda fuera. */
function restaurarSeleccion(rutas) {
  const tarjetas = tarjetasSeleccionables();
  const marcadas = rutas.map((ruta) => tarjetas.findIndex((t) => t.dataset.carpeta === ruta)).filter((i) => i >= 0);
  seleccion = { seleccion: marcadas, ancla: marcadas.length ? marcadas[0] : -1 };
  pintarSeleccion();
}

/* El foco no se le quita a otro elemento: si el usuario ya está en otro sitio, sigue allí. */
function restaurarFoco() {
  const activa = document.activeElement;
  if (rutaFoco && (!activa || activa === document.body)) {
    const tarjeta = tarjetaDe(rutaFoco);
    if (tarjeta) tarjeta.focus({ preventScroll: true });
  }
}

/* «Seleccionar» del menú en táctil: entra en modo selección con esa carpeta marcada. */
export function entrarModoSeleccion(abs) {
  const indice = tarjetasSeleccionables().findIndex((t) => t.dataset.carpeta === abs);
  modoToque = true;
  if (indice >= 0) seleccion = clicEnSeleccion(seleccion, indice, { ctrl: true });
  pintarSeleccion();
}

/* Clic en la rejilla: con Ctrl/⌘/Mayús (o en modo táctil) marca y no navega;
 * un clic normal vacía la selección y deja navegar. */
function alHacerClicEnRejilla(e) {
  if (!activo()) return;
  if (tragarClic) { e.preventDefault(); e.stopPropagation(); return; }
  const tarjeta = e.target.closest(SELECTOR_TARJETA);
  if (!tarjeta || !tarjeta.closest(SELECTOR_REJILLA)) return;
  if (e.target.closest('.ed-renombrar, .ed-renombrar-error') || tarjeta.classList.contains('ed-nueva')) {
    e.preventDefault();
    return;
  }
  if (e.target.closest('[data-play], [data-tarjeta-mas]')) return;
  const mods = { mayus: e.shiftKey, ctrl: e.ctrlKey || e.metaKey || modoToque };
  if (!(mods.mayus || mods.ctrl)) {
    if (seleccion.seleccion.length) vaciarSeleccion();
    return;
  }
  e.preventDefault();
  e.stopPropagation();
  const indice = tarjetasSeleccionables().indexOf(tarjeta);
  if (indice < 0) return;
  seleccion = clicEnSeleccion(seleccion, indice, mods);
  pintarSeleccion();
}

// -------------------------------------------------------- campo de nombre

/* El `input` de nombre y la burbuja de error de §G.3, puestos en la tarjeta. */
function montarCampo(tarjeta, inicial) {
  const titulo = tarjeta.querySelector('.tarjeta-t');
  const original = titulo.innerHTML;
  const entrada = document.createElement('input');
  entrada.className = 'ed-renombrar';
  entrada.value = inicial;
  entrada.spellcheck = false;
  entrada.setAttribute('aria-label', texto('edicion.carpeta.nombreNuevo'));
  const burbuja = document.createElement('div');
  burbuja.className = 'ed-renombrar-error';
  burbuja.setAttribute('role', 'alert');
  burbuja.hidden = true;
  titulo.replaceChildren(entrada);
  tarjeta.appendChild(burbuja);
  return { titulo, original, entrada, burbuja };
}

/* Marca el campo como inválido con el mensaje, o quita la marca. */
function avisosDelCampo(entrada, burbuja) {
  return {
    mostrar(mensaje) {
      entrada.setAttribute('aria-invalid', 'true');
      burbuja.textContent = mensaje;
      burbuja.hidden = false;
    },
    limpiar() {
      entrada.removeAttribute('aria-invalid');
      burbuja.hidden = true;
    },
  };
}

const textoDelError = (error) => texto(error.clave, error.datos);

/* Teclado y foco del campo: valida al vuelo, Intro guarda, Esc descarta. */
function enlazarCampo(entrada, avisos, { guardar, descartar, alPerderFoco }) {
  entrada.addEventListener('input', () => {
    const error = errorDeNombre(entrada.value);
    if (error && entrada.value !== '') avisos.mostrar(textoDelError(error)); else avisos.limpiar();
  });
  entrada.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') { e.preventDefault(); e.stopPropagation(); guardar(); }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); descartar(); }
  });
  entrada.addEventListener('blur', alPerderFoco);
}

/* El campo de nombre de §G.3, dentro del `.tarjeta-t` de `tarjeta`.
 * `alGuardar(nombre, { hecho, fallo })` hace el trabajo; `fallo(mensaje)` deja
 * el campo editable otra vez con el mensaje. `inicial` es el nombre de partida;
 * si al guardar no ha cambiado, se descarta. Perder el foco guarda solo si
 * `guardarAlPerderFoco` (renombrar sí; la carpeta nueva no). */
function abrirCampoNombre({ tarjeta, inicial, alGuardar, alDescartar, guardarAlPerderFoco = true }) {
  if (campoAbierto) campoAbierto.descartar();
  const { titulo, original, entrada, burbuja } = montarCampo(tarjeta, inicial);
  const avisos = avisosDelCampo(entrada, burbuja);
  let guardando = false;
  let cerrado = false;
  const cerrar = () => {
    cerrado = true;
    burbuja.remove();
    if (campoAbierto === campo) campoAbierto = null;
  };
  const descartar = () => {
    if (cerrado) return;
    cerrar();
    titulo.innerHTML = original;
    if (alDescartar) alDescartar();
  };
  const alFallar = (mensaje) => {
    guardando = false;
    entrada.disabled = false;
    titulo.querySelector('.ed-giro-campo')?.remove();
    avisos.mostrar(mensaje);
    entrada.focus();
  };
  const guardar = () => {
    if (guardando || cerrado) return;
    const nombre = entrada.value;
    if (nombre === inicial) { descartar(); return; }
    const error = errorDeNombre(nombre);
    if (error) { avisos.mostrar(textoDelError(error)); entrada.focus(); return; }
    guardando = true;
    entrada.disabled = true;
    titulo.insertAdjacentHTML('beforeend', '<span class="giro ed-giro-campo" aria-hidden="true"></span>');
    alGuardar(nombre, { hecho: () => { cerrar(); titulo.textContent = nombre; }, fallo: alFallar });
  };
  const alPerderFoco = () => {
    if (guardando || cerrado) return;
    if (guardarAlPerderFoco && entrada.value !== inicial && !errorDeNombre(entrada.value)) guardar(); else descartar();
  };
  enlazarCampo(entrada, avisos, { guardar, descartar, alPerderFoco });
  const campo = { descartar };
  campoAbierto = campo;
  entrada.focus();
  entrada.select();
  return campo;
}

// ----------------------------------------------------------------- renombrar

/* Pide el renombrado; `callbacks` son los de `lanzarOperacion`. */
function renombrarCarpeta(ruta, nombre, callbacks) {
  const mapa = { [ruta]: unir(padreDe(ruta), nombre) };
  return lanzarOperacion({
    verbo: 'edicion.op.verboRenombrar',
    enCurso: texto('edicion.op.renombrando'),
    pedir: () => edicionApi.renombrar(ruta, nombre),
    listo: () => texto('edicion.op.listoRenombrada', { nombre }),
    ocupar: { tipo: 'carpeta', clave: ruta },
    mapa,
    navegar: navegarPorMapa,
    alAplicar: (aplicado) => destellarTrasRepintar(Object.values(aplicado)),
    ...callbacks,
  });
}

const mensajeDeFallo = (error) => (error.status === 409 ? texto('edicion.carpeta.errExiste') : error.message);

async function renombrarConDialogo(ruta) {
  const nombre = await promptModal({
    title: texto('edicion.carpeta.renombrarTitulo'),
    label: texto('edicion.carpeta.nombre'),
    value: nombreDe(ruta),
    okLabel: texto('edicion.carpeta.renombrar'),
  });
  if (nombre === null || nombre === nombreDe(ruta)) return;
  const error = errorDeNombre(nombre);
  if (error) { toast(texto(error.clave, error.datos), { error: true }); return; }
  await renombrarCarpeta(ruta, nombre, {});
}

/* F2 / «Renombrar»: el campo en la tarjeta, o un diálogo con puntero grueso. */
export function renombrarEnSitio(ruta) {
  if (!activo() || esRaiz(ruta)) return;
  const tarjeta = tarjetaDe(ruta);
  if (!tarjeta || tarjeta.classList.contains('ed-ocupada')) return;
  if (punteroGrueso()) { renombrarConDialogo(ruta); return; }
  abrirCampoNombre({
    tarjeta,
    inicial: nombreDe(ruta),
    alGuardar: (nombre, { hecho, fallo }) => {
      renombrarCarpeta(ruta, nombre, {
        alResponder: hecho,
        alFallar: (error) => fallo(mensajeDeFallo(error)),
      }).catch((error) => console.error('edicion-explorador: the rename failed', error));
    },
  });
}

// ------------------------------------------------------------ nueva carpeta

/* La tarjeta de una carpeta que el índice no conoce (vacía o sin música). */
function tarjetaDeCarpetaVacia(abs, nombre) {
  const tarjeta = document.createElement('div');
  tarjeta.className = 'tarjeta';
  tarjeta.dataset.carpeta = abs;
  tarjeta.innerHTML = `<div class="tarjeta-arte"><span class="vacia">${I.carpeta}</span>${htmlTarjetaMas('carpeta:' + abs, nombre)}</div>
    <div class="tarjeta-t">${esc(nombre)}</div>
    <div class="tarjeta-s">${esc(texto('edicion.borrar.sinMusica'))}</div>`;
  return tarjeta;
}

/* La rejilla de la carpeta abierta; si no hay (carpeta sin subcarpetas), la crea. */
function rejillaOCrear(padre) {
  const existente = rejillaAbierta();
  if (existente) return existente;
  const vista = document.getElementById('vista-in');
  if (!vista) return null;
  const rejilla = document.createElement('div');
  rejilla.className = 'rejilla';
  rejilla.dataset.carpetaPadre = padre;
  const acciones = vista.querySelector('.acciones');
  if (acciones) acciones.after(rejilla); else vista.appendChild(rejilla);
  return rejilla;
}

function nuevaConCampo(padre) {
  const rejilla = rejillaOCrear(padre);
  if (!rejilla) return;
  const tarjeta = document.createElement('div');
  tarjeta.className = 'tarjeta ed-nueva';
  tarjeta.innerHTML = `<div class="tarjeta-arte"><span class="vacia">${I.carpeta}</span></div><div class="tarjeta-t"></div>`;
  rejilla.prepend(tarjeta);
  abrirCampoNombre({
    tarjeta,
    inicial: '',
    guardarAlPerderFoco: false,
    alDescartar: () => tarjeta.remove(),
    alGuardar: (nombre, { hecho, fallo }) => {
      crearCarpeta(padre, nombre, {
        alResponder: (respuesta) => {
          hecho();
          tarjeta.replaceWith(tarjetaDeCarpetaVacia(respuesta.ruta, nombre));
        },
        alFallar: (error) => fallo(mensajeDeFallo(error)),
      }).catch((error) => console.error('edicion-explorador: the folder creation failed', error));
    },
  });
  const campo = tarjeta.querySelector('.ed-renombrar');
  campo.value = texto('edicion.carpeta.nombrePorDefecto');
  campo.select();
  tarjeta.scrollIntoView({ block: 'nearest' });
}

async function nuevaConDialogo(padre) {
  const nombre = await promptModal({
    title: texto('edicion.carpeta.nuevaEn', { padre: nombreDe(padre) }),
    label: texto('edicion.carpeta.nombre'),
    value: texto('edicion.carpeta.nombrePorDefecto'),
    okLabel: texto('edicion.carpeta.nueva'),
  });
  if (nombre === null) return;
  const error = errorDeNombre(nombre);
  if (error) { toast(texto(error.clave, error.datos), { error: true }); return; }
  await crearCarpeta(padre, nombre);
}

/* Nueva carpeta dentro de `padre`: tarjeta provisional en la carpeta abierta
 * (puntero fino) o diálogo en cualquier otro caso. */
export function nuevaCarpeta(padre, { enDialogo }) {
  if (!activo()) return;
  const enLaAbierta = carpetaAbierta() === padre && hashActual().startsWith('#/explorador');
  if (enDialogo || punteroGrueso() || !enLaAbierta) nuevaConDialogo(padre);
  else nuevaConCampo(padre);
}

// -------------------------------------------------------- carpetas no vistas

/* Añade a la rejilla las subcarpetas que el índice no conoce (vacías o sin
 * música): sin esto, una carpeta recién creada desaparecería al repintar. Un
 * fallo de la petición no se avisa: la vista ya está bien sin ellas. */
async function anadirCarpetasVacias(padre) {
  let listado;
  try {
    listado = await edicionApi.carpetas(padre);
  } catch {
    return;
  }
  if (carpetaAbierta() !== padre) return;
  const desconocidas = (listado.carpetas || []).filter(
    (c) => !rutaExploradorDe(c.ruta) && !tarjetaDe(c.ruta) && !carpetaEnOperacion(c.ruta));
  if (!desconocidas.length) return;
  const rejilla = rejillaOCrear(padre);
  for (const carpeta of desconocidas) rejilla.appendChild(tarjetaDeCarpetaVacia(carpeta.ruta, carpeta.nombre));
}

// ------------------------------------------------------------------ arrastre

const lienzoVista = () => document.getElementById('vista');

function limpiarDestinoMarcado() {
  for (const marcada of document.querySelectorAll('.ed-destino, .ed-prohibido')) {
    marcada.classList.remove('ed-destino', 'ed-prohibido');
    marcada.removeAttribute('data-rotulo-destino');
  }
}

function crearFantasma(tarjeta, llevadas) {
  const fantasma = document.getElementById('drag-ghost');
  fantasma.innerHTML = '';
  const imagen = tarjeta.querySelector('.tarjeta-arte img');
  if (imagen && imagen.src) {
    const miniatura = document.createElement('img');
    miniatura.src = imagen.src;
    miniatura.alt = '';
    fantasma.appendChild(miniatura);
  }
  const rotulo = document.createElement('span');
  rotulo.textContent = rotuloArrastre(llevadas, null, '').texto;
  fantasma.appendChild(rotulo);
  fantasma.hidden = false;
  return fantasma;
}

/* El destino bajo el puntero: { elemento, ruta } o null. */
function destinoBajo(x, y) {
  const bajo = document.elementFromPoint(x, y);
  const elemento = bajo && bajo.closest(`${SELECTOR_TARJETA}, .miga[data-carpeta]`);
  if (!elemento || elemento.classList.contains('ed-nueva')) return null;
  return { elemento, ruta: elemento.dataset.carpeta };
}

function marcarDestino(x, y) {
  limpiarDestinoMarcado();
  const destino = destinoBajo(x, y);
  const fantasma = document.getElementById('drag-ghost');
  const rotulo = fantasma.querySelector('span');
  arrastre.destino = null;
  if (!destino) {
    const base = rotuloArrastre(arrastre.llevadas, null, '');
    rotulo.textContent = base.texto;
    fantasma.classList.remove('ed-no');
    return;
  }
  const veredicto = veredictoDestino(arrastre.llevadas, destino.ruta);
  const dato = rotuloArrastre(arrastre.llevadas, veredicto, nombreDe(destino.ruta));
  rotulo.textContent = dato.texto;
  fantasma.classList.toggle('ed-no', dato.no);
  destino.elemento.classList.add(veredicto ? 'ed-prohibido' : 'ed-destino');
  destino.elemento.dataset.rotuloDestino = veredicto
    ? texto(veredicto === 'yaEsta' ? 'edicion.mover.yaEsta' : 'edicion.mover.esLaQueMueves')
    : texto('edicion.arrastre.aqui');
  if (!veredicto) arrastre.destino = destino.ruta;
}

/* Desplaza la vista sola cuando el puntero está cerca de su borde. */
function autodesplazar() {
  if (!arrastre) return;
  const vista = lienzoVista();
  const caja = vista.getBoundingClientRect();
  const y = arrastre.y;
  if (y < caja.top + BORDE_AUTODESPLAZAMIENTO) vista.scrollTop -= PASO_AUTODESPLAZAMIENTO;
  else if (y > caja.bottom - BORDE_AUTODESPLAZAMIENTO) vista.scrollTop += PASO_AUTODESPLAZAMIENTO;
  arrastre.fotograma = requestAnimationFrame(autodesplazar);
}

function empezarArrastre(pendiente) {
  const abs = pendiente.tarjeta.dataset.carpeta;
  const elegidas = seleccionadas();
  const llevadas = elegidas.includes(abs) ? elegidas : [abs];
  arrastre = { ...pendiente, llevadas, destino: null, x: pendiente.x0, y: pendiente.y0, fotograma: 0 };
  const rejilla = rejillaAbierta();
  for (const ruta of llevadas) tarjetaDe(ruta)?.classList.add('arrastre-fuera');
  if (rejilla) rejilla.classList.add('arrastrando-fuera');
  lienzoVista().classList.add('ed-arrastrando');
  crearFantasma(pendiente.tarjeta, llevadas);
  arrastre.fotograma = requestAnimationFrame(autodesplazar);
}

function terminarArrastre({ volver }) {
  const actual = arrastre;
  arrastre = null;
  if (!actual) return;
  cancelAnimationFrame(actual.fotograma);
  limpiarDestinoMarcado();
  lienzoVista().classList.remove('ed-arrastrando');
  rejillaAbierta()?.classList.remove('arrastrando-fuera');
  for (const ruta of actual.llevadas) tarjetaDe(ruta)?.classList.remove('arrastre-fuera');
  const fantasma = document.getElementById('drag-ghost');
  const ocultar = () => {
    fantasma.hidden = true;
    fantasma.innerHTML = '';
    fantasma.classList.remove('ed-no');
    fantasma.style.transition = '';
  };
  if (volver) {
    const caja = actual.tarjeta.getBoundingClientRect();
    fantasma.style.transition = `left ${MS_VUELTA_FANTASMA}ms var(--ease-out), top ${MS_VUELTA_FANTASMA}ms var(--ease-out)`;
    fantasma.style.left = `${caja.left}px`;
    fantasma.style.top = `${caja.top}px`;
    setTimeout(ocultar, MS_VUELTA_FANTASMA);
  } else {
    ocultar();
  }
}

function quitarOyentesDeArrastre() {
  window.removeEventListener('pointermove', alMoverPuntero, true);
  window.removeEventListener('pointerup', alSoltarPuntero, true);
  window.removeEventListener('pointercancel', alCancelarPuntero, true);
  window.removeEventListener('keydown', alTeclearEnArrastre, true);
}

function alMoverPuntero(e) {
  const p = pendienteDeArrastre;
  if (!p) return;
  if (!arrastre) {
    if (Math.hypot(e.clientX - p.x0, e.clientY - p.y0) < UMBRAL_ARRASTRE) return;
    empezarArrastre(p);
  }
  e.stopPropagation();
  arrastre.x = e.clientX;
  arrastre.y = e.clientY;
  const fantasma = document.getElementById('drag-ghost');
  fantasma.style.left = `${e.clientX}px`;
  fantasma.style.top = `${e.clientY}px`;
  marcarDestino(e.clientX, e.clientY);
}

function alSoltarPuntero(e) {
  const yaEmpezado = arrastre;
  pendienteDeArrastre = null;
  quitarOyentesDeArrastre();
  if (!yaEmpezado) return;
  e.stopPropagation();
  tragarClic = true;
  setTimeout(() => { tragarClic = false; }, MS_TRAGAR_CLIC);
  const { destino, llevadas } = yaEmpezado;
  terminarArrastre({ volver: !destino });
  if (destino) moverCarpetas(llevadas, destino).catch((error) => console.error('edicion-explorador: the move failed', error));
}

/* Esc (o el sistema abortando el gesto) con el arrastre en marcha: el fantasma
 * vuelve y no se mueve nada. Con Esc el botón sigue pulsado, así que el clic que
 * llegue al soltarlo no debe navegar: `tragarClic` queda puesto hasta la
 * siguiente pulsación (`alPulsarPuntero` lo quita). */
function cancelarArrastre() {
  pendienteDeArrastre = null;
  quitarOyentesDeArrastre();
  terminarArrastre({ volver: true });
  tragarClic = true;
}

function alTeclearEnArrastre(e) {
  if (e.key !== 'Escape' || !arrastre) return;
  e.stopPropagation();
  e.preventDefault();
  cancelarArrastre();
}

function alCancelarPuntero() {
  if (arrastre) {
    cancelarArrastre();
  } else {
    pendienteDeArrastre = null;
    quitarOyentesDeArrastre();
  }
}

function alPulsarPuntero(e) {
  tragarClic = false;
  if (!activo() || e.button !== 0 || !punteroFino()) return;
  const tarjeta = e.target.closest(SELECTOR_TARJETA);
  if (!tarjeta || !tarjeta.closest(SELECTOR_REJILLA)) return;
  if (tarjeta.classList.contains('ed-nueva') || tarjeta.classList.contains('ed-ocupada')) return;
  if (esRaiz(tarjeta.dataset.carpeta) || e.target.closest('button, input, .ed-renombrar-error')) return;
  pendienteDeArrastre = { tarjeta, x0: e.clientX, y0: e.clientY };
  window.addEventListener('pointermove', alMoverPuntero, true);
  window.addEventListener('pointerup', alSoltarPuntero, true);
  window.addEventListener('pointercancel', alCancelarPuntero, true);
  window.addEventListener('keydown', alTeclearEnArrastre, true);
}

// ------------------------------------------------------------------- montaje

function alCambiarDeVista() {
  if (hashActual().startsWith('#/explorador')) return;
  vaciarSeleccion();
  if (campoAbierto) campoAbierto.descartar();
}

let oyenteDeHash = false;

/* La llama main.js tras pintar la vista del Explorador. */
export function montarExplorador(vista) {
  const rutas = rutasMarcadas;
  seleccion = SIN_SELECCION;
  rutasMarcadas = [];
  modoToque = modoToque && rutas.length > 0;
  quitarBarra();
  campoAbierto = null;
  if (!activo()) return;
  const raiz = vista || document.getElementById('vista-in');
  if (raiz && !vistasMontadas.has(raiz)) {
    vistasMontadas.add(raiz);
    raiz.addEventListener('click', alHacerClicEnRejilla, true);
    raiz.addEventListener('pointerdown', alPulsarPuntero);
    raiz.addEventListener('focusin', alEnfocar);
  }
  if (!oyenteDeHash) {
    oyenteDeHash = true;
    alCambiar(alCambiarDeVista);
    document.addEventListener('lauds:rutas-cambiadas', alCambiarRutas);
  }
  restaurarSeleccion(rutas);
  restaurarFoco();
  const padre = carpetaAbierta();
  if (!padre) return;
  // Una carpeta vacía seleccionada no tiene tarjeta hasta que llega su listado.
  const pintada = seleccion;
  anadirCarpetasVacias(padre).then(() => {
    if (seleccion !== pintada || pintada.seleccion.length === rutas.length) return;
    restaurarSeleccion(rutas);
    restaurarFoco();
  });
}

/* Apagar el módulo: fuera selección, barra, arrastre y campos abiertos. */
export function apagarExplorador() {
  pendienteDeArrastre = null;
  quitarOyentesDeArrastre();
  terminarArrastre({ volver: false });
  if (campoAbierto) campoAbierto.descartar();
  vaciarSeleccion();
}
