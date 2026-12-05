// Soulseek: el control de conexión (K.1.5), compartido por la ficha del grupo
// de la barra (soulseek-bandeja.js) y la cabecera de Transferencias
// (soulseek-descargas.js). Conectar y desconectar desde cualquiera de las dos,
// con el estado «ocupado» mientras dura la petición y confirmación si hay
// descargas en marcha. Contrato: docs/modulos/soulseek-barra.md y
// soulseek-bandeja.md §K.1.5.

import { soulseekApi } from './soulseek-api.js';
import { soulseekAhora, refrescarSoulseek } from './soulseek-estado.js';
import { esActivo } from './soulseek-utiles.js';
import { confirmModal, toast } from './ui.js';
import { texto, plural } from './idiomas.js';

// Conexión en curso: mientras dura, el control queda ocupado con el spinner
// hasta que el sondeo trae la conexión nueva.
let ocupada = null;   // 'conectar' | 'desconectar'
let antes = null;     // la conexión antes de la petición

export function conexionOcupada() {
  return ocupada;
}

function marcarConexionOcupada(accion) {
  ocupada = accion;
  antes = (soulseekAhora().estado || {}).conexion || null;
  repintarControlesOcupados();
}

function limpiarConexionOcupada() {
  ocupada = null;
  antes = null;
}

/* El control ocupado se pinta en el sitio, sin esperar al sondeo, en la
 * cabecera de Transferencias; la ficha del grupo se repinta desde
 * soulseek-bandeja.js. */
function repintarControlesOcupados() {
  if (typeof document === 'undefined' || !document.querySelectorAll) return;
  for (const control of document.querySelectorAll('.sk-conexion')) {
    if (control.parentElement) pintarConexionOcupada(control.parentElement);
  }
}

/* Si la conexión cambió desde que se marcó ocupada, se suelta. */
export function soltarSiCambio(foto) {
  if (ocupada && foto && foto.estado && foto.estado.conexion !== antes) limpiarConexionOcupada();
}

/* El control ocupado (K.1.5): spinner en lugar del punto, el texto de la
 * conexión en curso y sin verbo. Se repinta entero en el siguiente sondeo. */
export function pintarConexionOcupada(contenedor) {
  if (!contenedor || !contenedor.querySelector) return;
  const control = contenedor.querySelector('.sk-conexion');
  if (!control) return;
  control.setAttribute('aria-disabled', 'true');
  control.setAttribute('aria-busy', 'true');
  const punto = control.querySelector && control.querySelector('.sk-punto');
  if (punto && punto.parentNode && punto.parentNode.insertBefore && typeof document !== 'undefined') {
    const girador = document.createElement('span');
    girador.className = 'spinner';
    girador.setAttribute('aria-hidden', 'true');
    punto.parentNode.insertBefore(girador, punto);
    punto.hidden = true;
  }
  const estado = control.querySelector && control.querySelector('.sk-conexion-estado');
  if (estado) estado.textContent = texto(ocupada === 'desconectar' ? 'soulseek.conexion.desconectando' : 'soulseek.conexion.conectando');
  const verbo = control.querySelector && control.querySelector('.sk-conexion-verbo');
  if (verbo && verbo.remove) verbo.remove();
}

export async function conectar() {
  if (ocupada) return false;   // ya hay una petición de conexión en curso
  marcarConexionOcupada('conectar');
  try {
    await soulseekApi.conectar();
  } catch (error) {
    console.warn('soulseek-conexion: could not connect to Soulseek', error);
    limpiarConexionOcupada();
    toast(texto('soulseek.conexion.error', { error: error.message }), { error: true });
    return false;
  }
  refrescarSoulseek();
  return true;
}

/* Con descargas en marcha pide confirmación (K.1.5); sin ellas, desconecta sin
 * preguntar. `alConfirmar` cierra lo que haya que cerrar antes del diálogo y
 * `alTerminar` repinta o devuelve el foco. */
export async function desconectar({ alConfirmar, alTerminar } = {}) {
  if (ocupada) return false;   // ya hay una petición de conexión en curso
  const activos = (soulseekAhora().trabajos || []).filter(esActivo).length;
  if (activos) {
    if (alConfirmar) alConfirmar();
    const confirmado = await confirmModal({
      title: texto('soulseek.desconectar.titulo'),
      message: plural('soulseek.desconectar.texto', activos),
      okLabel: texto('soulseek.desconectar.si'),
      cancelLabel: texto('soulseek.desconectar.seguir'),
      danger: true,
    });
    if (alTerminar) alTerminar();
    if (!confirmado) return false;
  }
  marcarConexionOcupada('desconectar');
  try {
    await soulseekApi.desconectar();
  } catch (error) {
    console.warn('soulseek-conexion: could not disconnect from Soulseek', error);
    limpiarConexionOcupada();
    toast(texto('soulseek.conexion.error', { error: error.message }), { error: true });
    return false;
  }
  // El servidor desconecta antes de responder: no hay nada que esperar del sondeo.
  limpiarConexionOcupada();
  refrescarSoulseek();
  return true;
}
