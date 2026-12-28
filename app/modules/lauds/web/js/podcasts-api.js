/* Llamadas al módulo Podcasts del servidor (contrato podcasts-cliente). Una
 * función por ruta de la arquitectura, sobre `call` de api.js: misma sesión,
 * misma cabecera X-GB y mismos plazos. Todas devuelven una promesa y fallan con
 * ApiError. Las URLs de portada y de audio se sirven en <img> y <audio>, así que
 * van aparte. */

import { call, construirConsulta } from './api.js';
import { texto } from './idiomas.js';
import { rutaApi } from './direccion.js';

export const podcastApi = {
  lista: () => call('/podcasts'),
  buscar: (q, limite) => call(`/podcasts/buscar${construirConsulta({ q, limite })}`),
  suscribirFeed: (feed) => call('/podcasts', { method: 'POST', body: { feed } }),
  /* El `appleId` de Apple es un entero: el atributo `data-` de la fila lo trae
   * como texto y el servidor rechaza el JSON si va en comillas. Se convierte
   * aquí y un valor que no sea entero positivo no llega a la red. */
  suscribirApple: async (appleId) => {
    const limpio = String(appleId).trim();
    const id = Number(limpio);
    if (!/^\d+$/.test(limpio) || !Number.isSafeInteger(id) || id <= 0) {
      throw new Error(texto('podcasts.appleIdInvalido'));
    }
    return call('/podcasts', { method: 'POST', body: { appleId: id } });
  },
  ajustes: (id, ajustes) => call(`/podcasts/${id}`, { method: 'PUT', body: { ajustes } }),
  quitar: (id, descargas = false) =>
    call(`/podcasts/${id}${construirConsulta({ descargas: descargas ? 1 : '' })}`, { method: 'DELETE' }),
  refrescar: (id) => call(`/podcasts/${id}/refrescar`, { method: 'POST' }),
  episodios: (id) => call(`/podcasts/${id}/episodios`),
  novedades: () => call('/podcasts/novedades'),
  seguir: () => call('/podcasts/seguir'),
  empezados: () => call('/podcasts/empezados'),
  episodio: (eid) => call(`/podcasts/episodio/${encodeURIComponent(eid)}`),
  capitulos: (eid) => call(`/podcasts/episodio/${encodeURIComponent(eid)}/capitulos`),
  transcripcion: (eid) => call(`/podcasts/episodio/${encodeURIComponent(eid)}/transcripcion`),

  /* `/estado` es en lote y `pos` solo viaja con un id (contrato de la
   * arquitectura): por eso `pos` se añade solo cuando viene. */
  estado: (ids, estado, pos) => call('/podcasts/estado', {
    method: 'PUT',
    body: { ids, ...(estado ? { estado } : {}), ...(pos != null ? { pos: Math.floor(pos) } : {}) },
  }),

  cola: () => call('/podcasts/cola'),
  guardarCola: (cola, sonando) => call('/podcasts/cola', {
    method: 'PUT',
    body: { cola, ...(sonando != null ? { sonando } : {}) },
  }),

  descargas: (orden) => call(`/podcasts/descargas${construirConsulta({ orden })}`),
  descargar: (ids) => call('/podcasts/descargas', { method: 'POST', body: { ids } }),
  borrarDescarga: (eid) => call(`/podcasts/descargas/${encodeURIComponent(eid)}`, { method: 'DELETE' }),

  avisos: (desde) => call(`/podcasts/avisos${construirConsulta({ desde })}`),
  sumarTiempo: (podcast, segundos) => call('/podcasts/tiempo', { method: 'POST', body: { podcast, segundos } }),
  tiempo: (desde, hasta) => call(`/podcasts/tiempo${construirConsulta({ desde, hasta })}`),
};

// La fuente del episodio, servida por el proxy de audio del servidor con Range.
export function urlAudioEpisodio(eid) {
  return rutaApi(`/podcasts/episodio/${encodeURIComponent(eid)}/audio`);
}

// La portada cacheada del podcast (caché larga solo en 200).
export function urlPortada(id) {
  return rutaApi(`/podcasts/${encodeURIComponent(id)}/portada`);
}
