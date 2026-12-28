// Sondeo de Soulseek: estado y trabajos del servidor, con la última foto
// a mano para la bandeja y las vistas, y los avisos de lo que termina. Un solo
// sondeo para toda la aplicación; con el módulo apagado no llama a nadie.

import { api } from './api.js';
import { soulseekApi } from './soulseek-api.js';
import { ajustesAhora } from './config.js';
import { state, setIndex } from './store.js';
import { toast, confirmModal } from './ui.js';
import { texto } from './idiomas.js';
import { fmtSize } from './fmt.js';
import { novedades } from './soulseek-formato.js';
import { conIndiceEnCamino } from './indice-remoto.js';
import { hashActual, ir } from './direccion.js';

export const INTERVALO_ACTIVO = 2000;
export const INTERVALO_REPOSO = 30000;
export const MS_AVISO = 8000;
// Búsqueda con la conexión a medias (tarea 58): cada cuánto se reintenta y
// hasta cuándo, antes de dar el error.
export const MS_REINTENTO_CONEXION = 3000;
export const MS_TOPE_CONEXION = 90000;
const CONEXIONES_EN_CURSO = ['conectando', 'reintentando'];

const CLAVE_VISTO = 'lauds.sk.visto';
const CLAVE_ULTIMA_CARPETA = 'lauds.sk.ultimaCarpeta';
const RUTA_DESCARGAS = '#/descargas/transferencias';
const MIRANDO_DESCARGAS = 'descargas';
// Las vistas que enseñan la biblioteca y se repintan al llegar un disco nuevo.
const VISTAS_DE_BIBLIOTECA = ['inicio', 'artistas', 'albumes', 'artista', 'album', 'playlists', 'colecciones'];

const fotoVacia = () => ({ estado: null, trabajos: [], vistoHasta: leerVisto() });

let foto = fotoVacia();
let temporizador = null;
let activo = false;
let enVuelo = null;
let enPantalla = null;
let senalada = null;
const avisosPendientes = [];
let escuchandoVisibilidad = false;

// -------------------------------------------------------------------- visto

function leerVisto() {
  try {
    return Number(localStorage.getItem(CLAVE_VISTO)) || 0;
  } catch {
    return 0;
  }
}

function guardarVisto(valor) {
  try {
    localStorage.setItem(CLAVE_VISTO, String(valor));
  } catch (error) {
    console.warn('lauds: no se pudo guardar la marca de lo visto de Soulseek', error);
  }
}

/* La última carpeta de destino elegida a mano (T19): con poca confianza, la
 * sugerencia la prefiere. Sin almacenamiento (o si falla) no hay ninguna. */
export function leerUltimaCarpeta() {
  try {
    return localStorage.getItem(CLAVE_ULTIMA_CARPETA) || null;
  } catch {
    return null;
  }
}

export function guardarUltimaCarpeta(ruta) {
  if (!ruta) return;
  try {
    localStorage.setItem(CLAVE_ULTIMA_CARPETA, ruta);
  } catch (error) {
    console.warn('lauds: no se pudo guardar la última carpeta de destino de Soulseek', error);
  }
}

const ultimoTerminado = (trabajos) => trabajos.reduce((mayor, t) => Math.max(mayor, t.terminado || 0), 0);

/* Lo terminado hasta ahora queda visto. */
export function marcarVisto() {
  foto = { ...foto, vistoHasta: Math.max(foto.vistoHasta, ultimoTerminado(foto.trabajos)) };
  guardarVisto(foto.vistoHasta);
  emitir();
}

// ------------------------------------------------------------------ lectura

export function soulseekAhora() {
  return foto;
}

/* La vista llama al entrar y al salir: el `rgmbid` de la ficha que se mira,
 * 'descargas' o null. De eso no se avisa. */
export function mirando(rgmbid) {
  enPantalla = rgmbid || null;
}

/* Suelta lo que se estaba mirando solo si es quien lo pide: así una vista que
 * llega después y ya fijó lo suyo no queda pisada por la que se va. */
export function soltarMirando(quien) {
  if (enPantalla === (quien || null)) enPantalla = null;
}

export function tomarSenalada() {
  const id = senalada;
  senalada = null;
  return id;
}

function emitir() {
  document.dispatchEvent(new CustomEvent('lauds:soulseek', { detail: foto }));
}

// ------------------------------------------------------------------- sondeo

function programar(ms) {
  clearTimeout(temporizador);
  temporizador = activo ? setTimeout(sondear, ms) : null;
}

function sondear() {
  if (!enVuelo) enVuelo = hacerSondeo().finally(() => { enVuelo = null; });
  return enVuelo;
}

async function hacerSondeo() {
  let intervalo = INTERVALO_REPOSO;
  try {
    const [estado, trabajos] = await Promise.all([soulseekApi.estado(), soulseekApi.trabajos()]);
    if (!activo) return;
    const antes = foto;
    const primera = antes.estado === null;
    const visto = primera && !leerVisto() ? ultimoTerminado(trabajos) : antes.vistoHasta;
    if (primera && visto !== antes.vistoHasta) guardarVisto(visto);
    foto = { estado, trabajos, vistoHasta: visto };
    emitir();
    avisarDeNovedades(antes, foto);
    if ((estado.activos > 0 || enPantalla) && !document.hidden) intervalo = INTERVALO_ACTIVO;
  } catch (error) {
    console.warn('lauds: falló el sondeo de Soulseek', error);
  }
  programar(intervalo);
}

/* Sondea ya (tras crear, cancelar o reintentar un trabajo). */
export function refrescarSoulseek() {
  if (!activo) return Promise.resolve();
  clearTimeout(temporizador);
  return enVuelo ? enVuelo.then(() => (activo ? sondear() : undefined)) : sondear();
}

function parar() {
  activo = false;
  clearTimeout(temporizador);
  temporizador = null;
  avisosPendientes.length = 0;
  foto = fotoVacia();
  emitir();
}

/* Idempotente: con el módulo encendido empieza a sondear; apagado, para y
 * vacía la foto. */
/* Lanza una búsqueda sin colgarse por una conexión a medias (tarea 58): si el
 * servidor contesta 503 y la sesión sigue conectando, reintenta cada
 * MS_REINTENTO_CONEXION hasta MS_TOPE_CONEXION. Cualquier otro error, o el
 * tope, se lanza tal cual. `sigue()` dice si la vista aún quiere el resultado:
 * si no, se deja de reintentar y se lanza el último error. */
export async function buscarSinColgarse(peticion, sigue) {
  const fin = Date.now() + MS_TOPE_CONEXION;
  for (;;) {
    try {
      return await soulseekApi.buscar(peticion);
    } catch (error) {
      if (error.status !== 503 || Date.now() >= fin || !sigue()) throw error;
      await refrescarSoulseek();
      const estado = soulseekAhora().estado;
      if (!estado || !CONEXIONES_EN_CURSO.includes(estado.conexion)) throw error;
      await new Promise((listo) => setTimeout(listo, MS_REINTENTO_CONEXION));
      if (!sigue()) throw error;
    }
  }
}

export function arrancarSoulseek() {
  const ajustes = ajustesAhora();
  if (!(ajustes && ajustes.soulseekActivo)) {
    parar();
    return;
  }
  if (activo) return;
  activo = true;
  sondear();
}

// ------------------------------------------------------------------- avisos

export function esVistaDeBiblioteca(hash) {
  const base = (hash || '').replace(/^#\/?/, '').split('/')[0] || 'inicio';
  return VISTAS_DE_BIBLIOTECA.includes(base);
}

async function reindexar() {
  try {
    await conIndiceEnCamino(async () => {
      setIndex(await api.libraryIndex(state.sectionId, true));
      if (esVistaDeBiblioteca(hashActual())) document.dispatchEvent(new CustomEvent('lauds:enrutar'));
    });
  } catch (error) {
    toast(error.message, { error: true });
  }
}

function irADescargas() {
  ir(RUTA_DESCARGAS);
}

function reproducir(claveDisco) {
  document.dispatchEvent(new CustomEvent('lauds:reproducir', { detail: `album:${claveDisco}` }));
}

function avisoDeListos(listos) {
  if (listos.length > 1) {
    toast(texto('soulseek.aviso.listos', { n: listos.length }), {
      ms: MS_AVISO, actionLabel: texto('soulseek.aviso.ver'), onAction: irADescargas,
    });
    return;
  }
  const [trabajo] = listos;
  const conClave = !!trabajo.claveDisco;
  toast(texto('soulseek.aviso.listo', { disco: trabajo.disco }), {
    ms: MS_AVISO,
    actionLabel: texto(conClave ? 'soulseek.trabajo.reproducir' : 'soulseek.aviso.ver'),
    onAction: conClave ? () => reproducir(trabajo.claveDisco) : irADescargas,
  });
}

function avisoDeFallido(trabajo) {
  toast(texto('soulseek.aviso.fallo', { disco: trabajo.disco }), {
    ms: MS_AVISO,
    error: true,
    actionLabel: texto('soulseek.aviso.ver'),
    onAction: () => { senalada = trabajo.id; irADescargas(); },
  });
}

/* Con la pestaña oculta los avisos esperan a que vuelva a verse, para no
 * caducar sin que nadie los lea. */
function cuandoSeVea(aviso) {
  if (!document.hidden) { aviso(); return; }
  avisosPendientes.push(aviso);
  if (escuchandoVisibilidad) return;
  escuchandoVisibilidad = true;
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) return;
    avisosPendientes.splice(0).forEach((pendiente) => pendiente());
  });
}

const sinMirar = (trabajo) => enPantalla !== trabajo.rgmbid && enPantalla !== MIRANDO_DESCARGAS;

function avisarDeNovedades(antes, ahora) {
  const { listos, fallidos } = novedades(antes.trabajos, ahora.trabajos);
  if (listos.length) reindexar();
  const avisables = listos.filter(sinMirar);
  if (avisables.length) cuandoSeVea(() => avisoDeListos(avisables));
  for (const trabajo of fallidos.filter(sinMirar)) cuandoSeVea(() => avisoDeFallido(trabajo));
}

// ----------------------------------------------------------------- cancelar

/* Pide confirmación (§H.4) y cancela. Devuelve true si se canceló. */
export async function cancelarConConfirmacion(trabajo) {
  const enCola = trabajo.estado === 'en-cola' && !trabajo.procesando;
  const message = enCola
    ? texto('soulseek.cancelar.textoCola')
    : texto('soulseek.cancelar.texto', { disco: trabajo.disco, bytes: fmtSize(trabajo.bytes) });
  const confirmado = await confirmModal({
    title: texto('soulseek.cancelar.titulo'),
    message,
    okLabel: texto('soulseek.cancelar.si'),
    cancelLabel: texto('soulseek.cancelar.seguir'),
    danger: true,
  });
  if (!confirmado) return false;
  try {
    await soulseekApi.quitarTrabajo(trabajo.id);
  } catch (error) {
    toast(error.message, { error: true });
    return false;
  }
  toast(texto('soulseek.cancelar.hecho'));
  refrescarSoulseek();
  return true;
}
