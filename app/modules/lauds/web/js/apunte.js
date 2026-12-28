// Reglas de texto puras del apunte: sin DOM ni red.

import { texto as t } from './idiomas.js';

/* El apunte puede llegar de Plex como cadena, como número o como nada; para
 * decidir si hay texto y si ha cambiado solo cuenta lo que quede tras recortar
 * por los dos extremos. Todo lo demás del módulo se construye sobre esto. */
export function limpiarApunte(texto) { return String(texto ?? '').trim(); }

export function hayApunte(texto) { return limpiarApunte(texto) !== ''; }

export function cambiaApunte(antes, despues) {
  return limpiarApunte(antes) !== limpiarApunte(despues);
}

/* La decisión de guardar, aparte del modal: solo se llama a la API si el
 * apunte recortado cambia. */
export function hayQueGuardarApunte(antes, despues) { return cambiaApunte(antes, despues); }

export function rotuloDeEditar(texto) {
  return hayApunte(texto) ? t('apunte.editar') : t('apunte.anadir');
}

export function avisoDeGuardar(texto) {
  return hayApunte(texto) ? t('apunte.guardado') : t('apunte.quitado');
}

export function rotuloDeshacer(titulo) { return t('apunte.deshacer', { titulo }); }
