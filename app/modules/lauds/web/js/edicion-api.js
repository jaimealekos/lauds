// Llamadas al módulo Edición y a MusicBrainz del servidor. Todas devuelven una
// promesa y fallan con ApiError; la petición (con la cabecera X-GB) la pone api.js.

import { call, callBruto, construirConsulta } from './api.js';
import { rutaApi } from './direccion.js';

/* El trabajo de disco va dentro de la petición y puede esperar turno en la cola
 * de operaciones: las escrituras pesadas aguantan diez minutos en vez del
 * minuto de una llamada normal. */
const ESPERA_ESCRITURA = 10 * 60 * 1000;

const seg = (valor) => encodeURIComponent(valor);

export const edicionApi = {
  disco: (id) => call(`/edicion/disco/${seg(id)}`),
  carpetas: (ruta) => call(`/edicion/carpetas${construirConsulta({ ruta })}`),
  operacion: (id) => call(`/edicion/operaciones/${seg(id)}`),
  operaciones: () => call('/edicion/operaciones'),

  guardarDisco: (id, cambios) =>
    call(`/edicion/disco/${seg(id)}`, { method: 'PUT', body: cambios, timeoutMs: ESPERA_ESCRITURA }),
  caratulaFichero: (id, fichero) =>
    callBruto(`/edicion/disco/${seg(id)}/caratula`, {
      method: 'PUT', body: fichero, contentType: fichero.type || 'application/octet-stream', timeoutMs: ESPERA_ESCRITURA,
    }),
  caratulaMb: (id, rgmbid) =>
    call(`/edicion/disco/${seg(id)}/caratula`, { method: 'PUT', body: { rgmbid }, timeoutMs: ESPERA_ESCRITURA }),
  caratulaInternet: (id, { origen, rgmbid, url }) =>
    call(`/edicion/disco/${seg(id)}/caratula`, {
      method: 'PUT',
      body: { origen, ...(rgmbid ? { rgmbid } : {}), ...(url ? { url } : {}) },
      timeoutMs: ESPERA_ESCRITURA,
    }),
  borrarDisco: (id) =>
    call(`/edicion/disco/${seg(id)}`, { method: 'DELETE', timeoutMs: ESPERA_ESCRITURA }),
  borrarPistas: (id, claves) =>
    call(`/edicion/disco/${seg(id)}/borrar-pistas`, { method: 'POST', body: { pistas: claves }, timeoutMs: ESPERA_ESCRITURA }),

  crearCarpeta: (padre, nombre) => call('/edicion/carpetas', { method: 'POST', body: { padre, nombre } }),
  renombrar: (ruta, nombre) => call('/edicion/carpetas/renombrar', { method: 'PUT', body: { ruta, nombre } }),
  mover: (rutas, destino) =>
    call('/edicion/carpetas/mover', { method: 'PUT', body: { rutas, destino }, timeoutMs: ESPERA_ESCRITURA }),
  borrarCarpetas: (rutas) =>
    call('/edicion/carpetas/borrar', { method: 'POST', body: { rutas }, timeoutMs: ESPERA_ESCRITURA }),

  deshacer: (id) => call(`/edicion/operaciones/${seg(id)}/deshacer`, { method: 'POST' }),
  descartar: (id) => call(`/edicion/operaciones/${seg(id)}/descartar`, { method: 'POST' }),
};

/* MusicBrainz lo usan Edición y Soulseek. Una búsqueda de artistas vacía no
 * molesta al servidor (ni a MusicBrainz, que limita a una por segundo). */
export const mbApi = {
  artistas: async (q) => (q ? call(`/musicbrainz/artistas${construirConsulta({ q })}`) : []),
  artista: (mbid) => call(`/musicbrainz/artista/${seg(mbid)}`),
  discosDeArtista: (mbid) => call(`/musicbrainz/artista/${seg(mbid)}/discos`),
  disco: (rgmbid) => call(`/musicbrainz/disco/${seg(rgmbid)}`),
  ediciones: (artista, titulo) => call(`/musicbrainz/ediciones${construirConsulta({ artista, titulo })}`),
  edicion: (mbid) => call(`/musicbrainz/edicion/${seg(mbid)}`),
  artistaDePlex: (id) => call(`/musicbrainz/plex-artista/${seg(id)}`),
};

/* Los tamaños que acepta el servidor son 250, 500 y 1200 px; 500 si falta. */
export function urlCaratulaMb(rgmbid, tamano = 500) {
  return rutaApi(`/musicbrainz/caratula/${seg(rgmbid)}?t=${tamano}`);
}
