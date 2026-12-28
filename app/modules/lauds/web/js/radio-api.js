// Llamadas al módulo Radio del servidor. Todas devuelven una promesa y fallan
// con ApiError; la petición (con la cabecera X-GB) la pone api.js.

import { call, callBruto, construirConsulta } from './api.js';
import { rutaApi } from './direccion.js';

/* Las llamadas de cuerpo crudo —la subida de un logo (la imagen tal cual) y la
 * importación de una lista (texto plano)— van por `callBruto` de api.js, que ya
 * lleva el X-GB, traduce los errores y dispara `gb-unauthorized` en el 401. */

export const radioApi = {
  lista: () => call('/radio'),
  crear: (datos) => call('/radio/emisoras', { method: 'POST', body: datos }),
  cambiar: (id, datos) => call(`/radio/emisoras/${id}`, { method: 'PUT', body: datos }),
  quitar: (id) => call(`/radio/emisoras/${id}`, { method: 'DELETE' }),
  ordenar: (ids, carpetas) => call('/radio/orden', { method: 'PUT', body: { ids, carpetas } }),
  renombrarCarpeta: (vieja, nueva) => call('/radio/carpetas', { method: 'PUT', body: { vieja, nueva } }),
  probar: (url) => call('/radio/probar', { method: 'POST', body: { url } }),

  buscar: ({ nombre, pais, etiqueta, limite } = {}) =>
    call(`/radio/catalogo${construirConsulta({ nombre, pais, etiqueta, limite })}`),
  paises: () => call('/radio/catalogo/paises'),

  estado: (id, retraso) => call(`/radio/${id}/estado${construirConsulta({ retraso })}`),
  subirLogo: (id, fichero) =>
    callBruto(`/radio/${id}/logo`, { method: 'PUT', body: fichero, contentType: fichero.type || 'application/octet-stream' }),
  logoDesdeUrl: (id, url) => call(`/radio/${id}/logo`, { method: 'PUT', body: { url } }),
  quitarLogo: (id) => call(`/radio/${id}/logo`, { method: 'DELETE' }),
  candidatasLogo: (id) => call(`/radio/${id}/logo/candidatas`),
  logoDesdeCandidata: (id, busqueda, n) =>
    call(`/radio/${id}/logo`, { method: 'PUT', body: { candidata: n, busqueda } }),

  importar: (contenido) => callBruto('/radio/importar', { method: 'POST', body: contenido, contentType: 'text/plain;charset=utf-8' }),
  dias: () => call('/radio/historial/dias'),
  historial: (dia) => call(`/radio/historial${construirConsulta({ dia })}`),
  deseos: () => call('/radio/deseos'),
  apuntar: (datos) => call('/radio/deseos', { method: 'POST', body: datos }),
  quitarDeseo: (id) => call(`/radio/deseos/${id}`, { method: 'DELETE' }),
  tiempo: (desde, hasta) => call(`/radio/tiempo${construirConsulta({ desde, hasta })}`),
};

/* La marca `_` evita que el navegador reutilice una conexión de audio vieja. */

export function urlFlujo(id, retraso) {
  return rutaApi(`/radio/${id}/flujo?retraso=${Number(retraso).toFixed(1)}&_=${Date.now()}`);
}

export function urlPrevia(uuid) {
  return rutaApi(`/radio/previa?uuid=${encodeURIComponent(uuid)}&_=${Date.now()}`);
}

/* El logo se cachea por su versión: `logoVer` es el unix del último guardado y
 * cambia cuando la imagen cambia. Sin ese campo (listas viejas), se usa el
 * nombre del fichero como antes. */
export function urlLogo(emisora) {
  if (!emisora || !emisora.logo) return null;
  const version = emisora.logoVer || emisora.logo;
  return rutaApi(`/radio/${emisora.id}/logo?v=${encodeURIComponent(version)}`);
}

export function urlExportar(formato) {
  return rutaApi(`/radio/exportar?formato=${encodeURIComponent(formato)}`);
}
