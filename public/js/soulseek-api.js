// Llamadas al módulo Soulseek del servidor. Todas devuelven una promesa y
// fallan con ApiError (ya traducido por api.js); la cabecera X-GB de las que no
// son GET la pone api.js.

import { call, callBruto } from './api.js';

const seg = (valor) => encodeURIComponent(valor);

/* Lo vacío no se manda: el servidor entiende «sin contraseña» como «conserva la
 * guardada» (y rechaza una contraseña presente y vacía). */
const sinVacios = (datos) => {
  const salida = {};
  for (const [clave, valor] of Object.entries(datos)) {
    if (valor !== undefined && valor !== '') salida[clave] = valor;
  }
  return salida;
};

export const soulseekApi = {
  estado: () => call('/soulseek/estado'),
  cuenta: () => call('/soulseek/cuenta'),
  guardarCuenta: (usuario, contrasena) =>
    call('/soulseek/cuenta', { method: 'PUT', body: sinVacios({ usuario, contrasena }) }),
  probar: (usuario, contrasena) =>
    call('/soulseek/probar', { method: 'POST', body: sinVacios({ usuario, contrasena }) }),
  comprobarPuerto: () => call('/soulseek/puerto/comprobar', { method: 'POST' }),
  conectar: () => call('/soulseek/conectar', { method: 'POST' }),
  desconectar: () => call('/soulseek/desconectar', { method: 'POST' }),

  buscar: (peticion) => call('/soulseek/busquedas', { method: 'POST', body: peticion }),
  busqueda: (id) => call(`/soulseek/busquedas/${seg(id)}`),
  olvidarBusqueda: (id) => call(`/soulseek/busquedas/${seg(id)}`, { method: 'DELETE' }),
  carpeta: (usuario, carpeta) => call(`/soulseek/carpetas?usuario=${seg(usuario)}&carpeta=${seg(carpeta)}`),

  trabajos: () => call('/soulseek/trabajos'),
  crearTrabajo: (peticion) => call('/soulseek/trabajos', { method: 'POST', body: peticion }),
  reintentar: (id) => call(`/soulseek/trabajos/${seg(id)}/reintentar`, { method: 'POST' }),
  quitarTrabajo: (id) => call(`/soulseek/trabajos/${seg(id)}`, { method: 'DELETE' }),
  limpiarTerminados: () => call('/soulseek/trabajos?terminados=1', { method: 'DELETE' }),
  propuesta: (id) => call(`/soulseek/trabajos/${seg(id)}/propuesta`),
  procesar: (id, cuerpo) => call(`/soulseek/trabajos/${seg(id)}/procesar`, { method: 'POST', body: cuerpo }),
  /* La portada que sube el usuario en Procesar (T65): la imagen cruda, no JSON. */
  caratulaPropia: (id, imagen) => callBruto(`/soulseek/trabajos/${seg(id)}/caratula-propia`, {
    method: 'POST', body: imagen, contentType: imagen.type || 'image/jpeg',
  }),
};
