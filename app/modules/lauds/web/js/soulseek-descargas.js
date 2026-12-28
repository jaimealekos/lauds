// Soulseek: la vista #/descargas (DOM) con sus tres pestañas: Buscar
// (soulseek-lite.js), Transferencias (esta) y Procesar (soulseek-procesar.js).
// Mitad viva del módulo soulseek-bandeja;
// Las piezas puras viven en soulseek-filas.js. Copia el estilo de
// soulseek-discografia.js: oyente de `lauds:soulseek` que se suelta al salir y
// repintado que conserva el desplazamiento y el foco.

import { soulseekApi } from './soulseek-api.js';
import { toast } from './ui.js';
import { soulseekAhora, marcarVisto, mirando, refrescarSoulseek, tomarSenalada, cancelarConConfirmacion } from './soulseek-estado.js';
import { htmlVistaDescargas, htmlPestanas, rotuloPestana, anuncio } from './soulseek-filas.js';
import { conexionOcupada, soltarSiCambio, pintarConexionOcupada, conectar as conectarSoulseek, desconectar as desconectarSoulseek } from './soulseek-conexion.js';
import { pestanaDeRuta, contadorProcesar } from './soulseek-utiles.js';
import { montarLite, soltarLite } from './soulseek-lite.js';
import { montarProcesar, soltarProcesar } from './soulseek-procesar.js';
import { state } from './store.js';
import { texto } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { alCambiar, hashActual } from './direccion.js';

const INTENTOS_RAIZ = 40;
const MS_RAIZ = 30;
const FILAS_ESQUELETO = 3;
const CLAVE_PESTANA = 'lauds.sk.pestana';

let turnoVista = 0;
let vista = null;
let montado = false;
let puntero = false;            // hay un botón del ratón pulsado en la vista (T23)
let repintarPendiente = false;
let soltarHash = null;

const entorno = () => document.getElementById('vista-in');
const raizDe = (turno) => document.querySelector(`.sk-descargas[data-sk-turno="${turno}"]`);
const raicesDe = () => (state.indexMeta && state.indexMeta.section && state.indexMeta.section.locations) || [];
const ahoraS = () => Math.floor(Date.now() / 1000);

/* La pestaña guardada; sin almacenamiento (o si falla) no hay ninguna. */
export function leerPestana() {
  try {
    return localStorage.getItem(CLAVE_PESTANA);
  } catch {
    return null;
  }
}

export function guardarPestana(pestana) {
  try {
    localStorage.setItem(CLAVE_PESTANA, pestana);
  } catch (error) {
    console.warn('soulseek-descargas: could not save the last tab', error);
  }
}

/* La vista `#/descargas[/<pestaña>]`. `pintar` es el que escribe en #vista-in
 * (main.js). Sin pestaña en la ruta abre la última usada (por defecto, Buscar). */
export async function verDescargas(pintar, arg) {
  montarEventos();
  turnoVista += 1;
  const turno = turnoVista;
  soltarPestanas();
  vista = null;
  const pestana = pestanaDeRuta(arg, leerPestana());
  guardarPestana(pestana);
  mirando('descargas');
  // Lo «sin ver» se marca visto al entrar en Transferencias (contrato
  // soulseek-barra §3.3); antes lo hacía el panel, ya retirado.
  if (pestana === 'transferencias') marcarVisto();
  pintar(esqueleto(turno, pestana));
  const raiz = await esperarRaiz(turno);
  if (!raiz) { if (turno === turnoVista) mirando(null); return; }
  if (!soulseekAhora().estado) {
    try {
      await refrescarSoulseek();
    } catch (error) {
      if (turno === turnoVista) { pintarError(raiz, error); mirando(null); }
      return;
    }
  }
  if (turno !== turnoVista) return;
  const senalada = tomarSenalada();
  vista = { turno, antes: soulseekAhora().trabajos, pestana };
  if (pestana === 'transferencias') {
    pintarCuerpo(raiz, { senalada });
    aplicarSenalada(raiz, senalada);
  } else {
    montarPestana(raiz, turno, pestana);
  }
  document.addEventListener('lauds:soulseek', alSondeo);
  soltarHash = alCambiar(alHash);
}

function esqueleto(turno, pestana) {
  const fila = '<li class="sk-trabajo sk-esqueleto" aria-hidden="true"><span class="sk-trabajo-arte"></span><div class="sk-trabajo-txt"><div class="sk-sub"></div><div class="sk-barra vacia"><i></i></div></div></li>';
  const pendientes = contadorProcesar(soulseekAhora().trabajos);
  return `<div class="sk-descargas" data-sk-turno="${turno}"><div class="vh" aria-live="polite"></div>${htmlPestanas({ activa: pestana, pendientes })}<div class="sk-descargas-cuerpo"><ul class="sk-trabajos">${fila.repeat(FILAS_ESQUELETO)}</ul></div></div>`;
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

// ---------------------------------------------------------------- pintado

/* Las pestañas que no son Transferencias pintan y se mantienen solas. */
function montarPestana(raiz, turno, pestana) {
  const sitio = cuerpoDe(raiz);
  if (!sitio) return;
  const vivo = () => !!vista && vista.turno === turno && sitio.isConnected !== false;
  if (pestana === 'buscar') montarLite(sitio, { vivo });
  else montarProcesar(sitio, { vivo });
}

function soltarPestanas() {
  soltarLite();
  soltarProcesar();
}

function cuerpoDe(raiz) {
  return raiz && raiz.querySelector ? raiz.querySelector('.sk-descargas-cuerpo') : null;
}

function pintarCuerpo(raiz, { senalada } = {}) {
  const cuerpo = cuerpoDe(raiz);
  if (!cuerpo) return;
  const foco = capturarFoco(raiz);
  const anchos = anchosDe(cuerpo);
  const foto = soulseekAhora();
  cuerpo.innerHTML = htmlVistaDescargas({
    estado: foto.estado,
    trabajos: foto.trabajos,
    raices: raicesDe(),
    ahoraS: ahoraS(),
    senalada,
  });
  restaurarAnchos(cuerpo, anchos);
  restaurarFoco(raiz, foco);
}

/* Las barras se recrean con el innerHTML; para que su transición de ancho
 * corra, el relleno nuevo arranca en el ancho anterior un fotograma y salta al
 * suyo. */
function anchosDe(cuerpo) {
  const mapa = new Map();
  if (!cuerpo.querySelectorAll) return mapa;
  for (const fila of cuerpo.querySelectorAll('.sk-trabajo')) {
    const relleno = fila.querySelector && fila.querySelector('.sk-barra i');
    if (relleno && fila.id && relleno.style && relleno.style.width) mapa.set(fila.id, relleno.style.width);
  }
  return mapa;
}

function restaurarAnchos(cuerpo, anchos) {
  if (!anchos.size || !cuerpo.querySelectorAll) return;
  for (const fila of cuerpo.querySelectorAll('.sk-trabajo')) {
    const relleno = fila.querySelector && fila.querySelector('.sk-barra i');
    const previo = anchos.get(fila.id);
    if (!relleno || !previo || !relleno.style || relleno.style.width === previo) continue;
    const destino = relleno.style.width;
    relleno.style.width = previo;
    const soltar = () => { relleno.style.width = destino; };
    if (typeof requestAnimationFrame === 'function') requestAnimationFrame(soltar);
    else soltar();
  }
}

function capturarFoco(raiz) {
  const activo = document.activeElement;
  if (!activo || !raiz || !raiz.contains) return null;
  let dentro = false;
  try { dentro = raiz.contains(activo); } catch { dentro = false; }
  if (!dentro) return null;
  const fila = activo.closest ? activo.closest('.sk-trabajo') : null;
  return {
    id: fila ? fila.id : null,
    accion: activo.dataset ? activo.dataset.sk : null,
    href: activo.getAttribute ? activo.getAttribute('href') : null,
  };
}

function restaurarFoco(raiz, foco) {
  if (!foco || !raiz.querySelector) return;
  let objetivo = null;
  if (foco.href) objetivo = raiz.querySelector(`[href="${foco.href}"]`);
  if (!objetivo && foco.accion) objetivo = raiz.querySelector(`[data-sk="${foco.accion}"]`);
  if (!objetivo && foco.id) objetivo = raiz.querySelector(`#${foco.id}`);
  if (objetivo && objetivo.focus) objetivo.focus();
}

/* La fila señalada se lleva a la vista y se suelta a los 2 s. */
function aplicarSenalada(raiz, id) {
  if (id == null || !raiz.querySelector) return;
  const fila = raiz.querySelector(`#t-${id}`);
  if (!fila) return;
  if (fila.scrollIntoView) fila.scrollIntoView({ block: 'start' });
  if (typeof setTimeout === 'function') setTimeout(() => fila.classList.remove('senalada'), 2000);
}

function pintarError(raiz, error) {
  const destino = cuerpoDe(raiz) || raiz;
  if (!destino) return;
  destino.innerHTML = `<div class="nada">${I.x}<div>${esc(texto('soulseek.vista.error', { error: error ? error.message : '' }))}</div><button class="btn" data-sk="reintentar">${I.refrescar}<span>${esc(texto('soulseek.reintentar'))}</span></button></div>`;
}

// ------------------------------------------------------------------- en vivo

function alSondeo() {
  const v = vista;
  if (!v) return;
  const raiz = raizDe(v.turno);
  if (!raiz) { salir(); return; }
  const foto = soulseekAhora();
  const textos = anuncio(v.antes, foto.trabajos);
  vista = { ...v, antes: foto.trabajos };
  soltarSiCambio(foto);
  if (v.pestana === 'transferencias') {
    if (puntero) {
      repintarPendiente = true;   // T23: no se repinta con el botón pulsado
    } else {
      pintarCuerpo(raiz, {});
      if (conexionOcupada()) pintarConexionOcupada(raiz);
    }
  }
  actualizarContador(raiz, contadorProcesar(foto.trabajos));
  anunciar(raiz, textos);
}

/* El contador de la pestaña Procesar sigue a los sondeos sin repintar la barra. */
function actualizarContador(raiz, pendientes) {
  const enlace = raiz.querySelector && raiz.querySelector('.sk-pestana[data-pestana="procesar"]');
  if (!enlace) return;
  const rotulo = rotuloPestana('procesar', pendientes);
  if (enlace.textContent !== rotulo) enlace.textContent = rotulo;
}

function anunciar(raiz, textos) {
  const region = raiz.querySelector && raiz.querySelector('.vh[aria-live="polite"]');
  if (!region || !textos.length) return;
  region.textContent = textos.join('. ');
}

function alHash() {
  if (typeof location === 'undefined') return;
  if ((hashActual().slice(2) || '').split('/')[0] !== 'descargas') salir();
}

function salir() {
  document.removeEventListener('lauds:soulseek', alSondeo);
  if (soltarHash) { soltarHash(); soltarHash = null; }
  soltarPestanas();
  vista = null;
  puntero = false;
  repintarPendiente = false;
  mirando(null);
}

// ------------------------------------------------------------------ acciones

function montarEventos() {
  if (montado) return;
  const raiz = entorno();
  if (!raiz) return;
  raiz.addEventListener('click', alClic);
  raiz.addEventListener('pointerdown', alPunteroAbajo);
  document.addEventListener('pointerup', alPunteroArriba);
  document.addEventListener('pointercancel', alPunteroArriba);
  montado = true;
}

/* T23: con un botón del ratón pulsado dentro de la vista no se repinta el
 * cuerpo; el repintado que llegue se pospone a que se suelte. */
function alPunteroAbajo(e) {
  if (!e.target || !e.target.closest || !e.target.closest('.sk-descargas-cuerpo')) return;
  puntero = true;
}

function alPunteroArriba() {
  if (!puntero) return;
  puntero = false;
  if (repintarPendiente) {
    repintarPendiente = false;
    if (vista) alSondeo();
  }
}

function buscarTrabajo(id) {
  return (soulseekAhora().trabajos || []).find((t) => String(t.id) === String(id)) || null;
}

async function alClic(e) {
  const raiz = e.target.closest && e.target.closest('.sk-descargas');
  if (!raiz) return;
  const marca = e.target.closest && e.target.closest('[data-sk]');
  if (!marca) return;
  const accion = marca.dataset.sk;
  // Buscar y Procesar atienden sus propios botones (data-sk con su prefijo).
  if (vista && vista.pestana !== 'transferencias' && accion !== 'reintentar') return;
  if (accion === 'limpiar') { await limpiar(); return; }
  if (accion === 'reintentar') { document.dispatchEvent(new CustomEvent('lauds:enrutar')); return; }
  if (accion === 'conexion') {
    const acto = marca.dataset.accion;
    if (acto === 'conectar') { await conectarSoulseek(); return; }
    if (acto === 'desconectar') { await desconectarSoulseek(); return; }
    // «Configuración» es un enlace: lo sigue el navegador.
    return;
  }
  if (accion === 'conectar') { await conectarSoulseek(); return; }
  const fila = e.target.closest('.sk-trabajo');
  const id = fila && fila.id ? fila.id.slice(2) : null;
  if (accion === 'trabajo-cancelar') { const t = buscarTrabajo(id); if (t) cancelarConConfirmacion(t); return; }
  if (accion === 'trabajo-reintentar') { await reintentar(id); return; }
  if (accion === 'trabajo-quitar') { await quitarTrabajo(id); return; }
}

async function limpiar() {
  try {
    await soulseekApi.limpiarTerminados();
  } catch (error) {
    console.warn('soulseek-descargas: could not clear finished downloads', error);
    toast(error.message, { error: true });
    return;
  }
  toast(texto('soulseek.vista.limpia'));
  refrescarSoulseek();
}

async function reintentar(id) {
  const boton = document.querySelector && document.querySelector(`#t-${id} [data-sk="trabajo-reintentar"]`);
  if (boton) {
    boton.disabled = true;
    boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.trabajo.reintentando'))}`;
  }
  try {
    await soulseekApi.reintentar(id);
  } catch (error) {
    console.warn('soulseek-descargas: could not retry the download', error);
    toast(error.message, { error: true });
  }
  refrescarSoulseek();
}

async function quitarTrabajo(id) {
  try {
    await soulseekApi.quitarTrabajo(id);
  } catch (error) {
    console.warn('soulseek-descargas: could not remove the download', error);
    toast(error.message, { error: true });
    return;
  }
  refrescarSoulseek();
}
