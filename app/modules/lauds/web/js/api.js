// Cliente de la API del backend. Todas las mutaciones llevan X-GB (anti-CSRF).

import { texto } from './idiomas.js';
import { traducirError } from './errores-servidor.js';
import { rutaApi } from './direccion.js';

export class ApiError extends Error {
  constructor(status, message, needs2fa) {
    super(message);
    this.status = status;
    this.needs2fa = !!needs2fa;
  }
}

export async function call(path, { method = 'GET', body, timeoutMs = 60000 } = {}) {
  return peticion(path, {
    method,
    timeoutMs,
    body: body !== undefined ? JSON.stringify(body) : undefined,
    contentType: body !== undefined ? 'application/json' : undefined,
  });
}

/* Como `call`, pero con el cuerpo tal cual (una imagen o un texto): lo usan las
 * llamadas de radio que no mandan JSON. Lleva el mismo X-GB, traduce los
 * errores igual y dispara `gb-unauthorized` con el mismo 401. */
export async function callBruto(path, { method = 'GET', body, contentType, timeoutMs = 60000 } = {}) {
  return peticion(path, { method, timeoutMs, body, contentType });
}

/* El tronco común de las dos: arma la petición con X-GB, su Content-Type si lo
 * hay, el plazo de espera, y traduce el error del servidor. */
async function peticion(path, { method, body, contentType, timeoutMs }) {
  const ctl = new AbortController();
  const timer = setTimeout(() => ctl.abort(), timeoutMs);
  let res, text;
  try {
    res = await fetch(rutaApi(path), {
      method,
      headers: { 'X-GB': '1', ...(contentType ? { 'Content-Type': contentType } : {}) },
      body,
      signal: ctl.signal,
    });
    // El plazo cubre también el cuerpo: las cabeceras pueden llegar y el resto no.
    text = await res.text();
  } catch (err) {
    throw new ApiError(0, err.name === 'AbortError' ? texto('api.tiempo') : texto('api.sinConexion'));
  } finally {
    clearTimeout(timer);
  }
  let data = null;
  if (text) { try { data = JSON.parse(text); } catch { } }
  if (!res.ok) {
    // Sesión caducada o servidor desvinculado: volver al asistente en vez de
    // dejar al usuario dando clics contra errores. (En /auth/ el 401 es normal:
    // credenciales incorrectas o 2FA pendiente.)
    if (res.status === 401 && !path.startsWith('/auth/')) {
      window.dispatchEvent(new CustomEvent('gb-unauthorized'));
    }
    throw new ApiError(res.status, traducirError((data && data.error) || texto('api.error', { codigo: res.status })), data && data.needs2fa);
  }
  return data;
}

/* El sync de laudstats recorre el histórico entero de Plex y escribe la base
 * de escuchas: la primera vez tarda minutos, así que no vale el minuto de
 * espera de una llamada normal: diez minutos, los mismos que la edición de
 * metadatos en lote, que es la otra llamada larga de la casa. */
const ESPERA_SYNC = 10 * 60 * 1000;

/* '?a=b&c=d' a partir de un objeto, saltando lo vacío: los filtros de
 * laudstats viajan así y un `seccion=` en blanco no significa lo mismo que no
 * mandar `seccion`. Se queda privada (la costura de laudstats la comprueba);
 * radio-api.js usa el alias `construirConsulta` de abajo. */
function consulta(params = {}) {
  const q = new URLSearchParams();
  for (const [clave, valor] of Object.entries(params)) {
    if (valor === '' || valor === null || valor === undefined) continue;
    q.set(clave, String(valor));
  }
  const cadena = q.toString();
  return cadena ? `?${cadena}` : '';
}

/* La misma construcción de query, con nombre exportable, para quien la necesita
 * fuera de este módulo. Radio-api la compartía copiada. */
export const construirConsulta = consulta;

export const api = {
  meta: () => call('/meta'),
  ajustes: () => call('/ajustes'),
  guardarAjustes: (campos) => call('/ajustes', { method: 'PUT', body: campos }),
  oidas: () => call('/oidas'),
  guardarOidas: (key, ajuste) => call(`/oidas/${encodeURIComponent(key)}`, { method: 'PUT', body: { ajuste } }),
  signin: (login, password, code) => call('/auth/signin', { method: 'POST', body: { login, password, code }, timeoutMs: 30000 }),
  pinCrear: () => call('/auth/pin', { method: 'POST' }),
  pinConsultar: () => call('/auth/pin'),
  pickServer: (body) => call('/auth/server', { method: 'POST', body, timeoutMs: 30000 }),
  signout: () => call('/auth/signout', { method: 'POST' }),

  /* `_pedidoEn` dice si el índice es posterior a un cambio de rutas (ver la pila
   * de edicion-operaciones.js): con el reloj de aquí, no el `builtAt` del servidor. */
  libraryIndex: async (section, refresh) => {
    const pedidoEn = Date.now();
    const indice = await call(`/library/index?section=${section}${refresh ? '&refresh=1' : ''}`, { timeoutMs: 10 * 60 * 1000 });
    if (indice) indice._pedidoEn = pedidoEn;
    return indice;
  },
  libraryStatus: (section) => call(`/library/status?section=${section}`, { timeoutMs: 10000 }),
  libraryVersion: (section) => call(`/library/version?section=${section}`, { timeoutMs: 10000 }),
  scanLibrary: (section) => call(`/library/scan?section=${section}`, { method: 'POST', timeoutMs: 10000 }),
  scanStatus: (section) => call(`/library/scan?section=${section}`, { timeoutMs: 10000 }),

  playlists: () => call('/playlists'),
  playlistItems: (key) => call(`/playlists/${key}/items`, { timeoutMs: 120000 }),
  createPlaylist: (title, keys) => call('/playlists', { method: 'POST', body: { title, keys } }),
  updatePlaylist: (key, fields) => call(`/playlists/${key}`, { method: 'PUT', body: fields }),
  deletePlaylist: (key) => call(`/playlists/${key}`, { method: 'DELETE' }),
  addItems: (key, keys) => call(`/playlists/${key}/items`, { method: 'PUT', body: { keys } }),
  removeItem: (key, itemId) => call(`/playlists/${key}/items/${itemId}`, { method: 'DELETE' }),
  moveItem: (key, itemId, after) => call(`/playlists/${key}/items/${itemId}/move`, { method: 'PUT', body: { after } }),
  posterUrl: (key, url) => call(`/playlists/${key}/poster?url=${encodeURIComponent(url)}`, { method: 'POST' }),
  collections: (section) => call(`/collections?section=${section}`),
  collectionItems: (key) => call(`/collections/${key}/items`, { timeoutMs: 120000 }),
  createCollection: (title, section, keys) => call('/collections', { method: 'POST', body: { title, section, keys } }),
  updateCollection: (key, fields) => call(`/collections/${key}`, { method: 'PUT', body: fields }),
  deleteCollection: (key) => call(`/collections/${key}`, { method: 'DELETE' }),
  addAlbums: (key, keys) => call(`/collections/${key}/items`, { method: 'PUT', body: { keys } }),
  removeAlbum: (key, itemId) => call(`/collections/${key}/items/${itemId}`, { method: 'DELETE' }),
  moveAlbum: (key, itemId, after) => call(`/collections/${key}/items/${itemId}/move`, { method: 'PUT', body: { after } }),
  collectionPosterUrl: (key, url) => call(`/collections/${key}/poster?url=${encodeURIComponent(url)}`, { method: 'POST' }),

  editMeta: (key, fields, section) => call(`/meta/${key}`, { method: 'PUT', body: { fields, section } }),
  editMetaBatch: (section, edits) => call('/meta/batch', { method: 'POST', body: { section, edits }, timeoutMs: 10 * 60 * 1000 }),
  refrescarMetadatos: (key) => call(`/meta/${key}/refresh`, { method: 'POST', timeoutMs: 3 * 60 * 1000 }),
  apunte: (key, texto, section) => call(`/apuntes/${key}`, { method: 'PUT', body: { texto, section } }),

  rate: (key, rating) => call(`/rate/${key}`, { method: 'PUT', body: { rating } }),
  track: (key) => call(`/track/${key}`),
  lyrics: (key) => call(`/lyrics/${key}`, { timeoutMs: 20000 }),
  traducirLetra: (lineas, destino) => call('/traduccion', { method: 'POST', body: { lineas, destino }, timeoutMs: 30000 }),
  tec: (key) => call(`/tec/${key}`, { timeoutMs: 15000 }),

  laudstats: (punto, params) => call(`/laudstats/${punto}${consulta(params)}`),
  laudstatsSync: () => call('/laudstats/sync', { method: 'POST', timeoutMs: ESPERA_SYNC }),
};

export async function uploadPoster(key, file, kind = 'playlist') {
  const base = kind === 'collection' ? 'collections' : 'playlists';
  const res = await fetch(rutaApi(`/${base}/${key}/poster`), {
    method: 'POST',
    headers: { 'X-GB': '1', 'Content-Type': file.type || 'image/jpeg' },
    body: file,
  });
  if (!res.ok) {
    let msg = texto('api.error', { codigo: res.status });
    try { msg = traducirError((await res.json()).error) || msg; } catch { }
    throw new ApiError(res.status, msg);
  }
  return res.json();
}

/* La URL de una imagen servida por /api/img. `v` es la versión de la carátula
 * (tarea 30): /api/img se sirve con caché inmutable de una semana, así que si
 * Plex no cambia la ruta del thumb —y casi nunca la cambia— el navegador
 * seguiría enseñando la carátula vieja. Basta con que cambie el número para
 * que sea otra URL y se pida de nuevo. */
export function imgUrl(plexPath, w = 160, h = w, v) {
  if (!plexPath) return '';
  const version = v ? `&v=${encodeURIComponent(v)}` : '';
  return rutaApi(`/img?p=${encodeURIComponent(plexPath)}&w=${w}&h=${h}${version}`);
}

export function audioUrl(partKey) {
  return rutaApi(`/audio?p=${encodeURIComponent(partKey)}`);
}

/* Avisa al servidor de una escucha. keepalive para que la petición sobreviva
 * al cierre de la pestaña. No lanza: devuelve si la respuesta llegó bien, que
 * un fallo no interrumpa la reproducción. */
export function avisarEscucha(key, id) {
  return fetch(rutaApi('/escucha'), {
    method: 'POST',
    headers: { 'X-GB': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify({ key, id }),
    keepalive: true,
  }).then((res) => res.ok, () => false);
}

/* Avisa de los segundos de música oídos en lauds, que Plex no apunta. Como
 * avisarEscucha, keepalive para que la petición sobreviva al cierre y sin
 * lanzar: un fallo no interrumpe la reproducción. */
export function avisarTiempoEscucha(segundos) {
  return fetch(rutaApi('/escucha/tiempo'), {
    method: 'POST',
    headers: { 'X-GB': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify({ segundos }),
    keepalive: true,
  }).then((res) => res.ok, () => false);
}
