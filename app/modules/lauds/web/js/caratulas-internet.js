// Piezas comunes de la búsqueda de carátulas por internet (tarea 102): las
// comparten la pestaña Procesar de Soulseek y el diálogo «Cambiar carátula» de
// Edición. Sin DOM, sin store y sin nada propio de ninguno de los dos módulos.

import { call, construirConsulta } from './api.js';
import { texto } from './idiomas.js';
import { traducirError } from './errores-servidor.js';
import { esc } from './fmt.js';
import { I } from './icons.js';

/* Pide las candidatas de MusicBrainz, iTunes y Deezer al servidor. Devuelve
 * siempre las dos listas, aunque la respuesta venga vacía. */
export async function buscarCaratulas(artista, disco) {
  const respuesta = await call(`/caratulas${construirConsulta({ artista, disco })}`);
  return {
    candidatas: (respuesta && respuesta.candidatas) || [],
    avisos: (respuesta && respuesta.avisos) || [],
  };
}

/* Traduce un aviso del servidor «fuente: motivo» (o varios unidos por «; »). */
function traducirAvisos(aviso) {
  return String(aviso || '').split('; ').map((parte) => traducirError(parte)).join('; ');
}

/* Las claves del panel de carátulas. Quien reutiliza el panel (el logo de una
 * emisora, radio-logo.js) pasa las suyas en el tercer parámetro. */
const CLAVES_CARATULAS = { buscando: 'caratulas.buscando', vacio: 'caratulas.vacio', error: 'caratulas.error' };

/* El panel de candidatas según el estado de la búsqueda y la candidata
 * marcada. Un fallo no deja un «no se encontró ninguna»: sale el error con
 * «Reintentar». */
export function htmlPanelCaratulas(estado, elegida, claves = CLAVES_CARATULAS) {
  if (!estado) return '';
  const cl = { ...CLAVES_CARATULAS, ...(claves || {}) };
  if (estado.estado === 'cargando') {
    return `<div class="cargando"><span class="giro"></span><span>${esc(texto(cl.buscando))}</span></div>`;
  }
  if (estado.estado === 'error') {
    return `<div class="ed-error">${I.x}<span>${esc(texto(cl.error, { error: traducirAvisos(estado.error) }))}</span><button type="button" class="btn" data-car-reintentar>${I.refrescar}<span>${esc(texto('caratulas.reintentar'))}</span></button></div>`;
  }
  if (estado.estado === 'vacio') {
    return `<div class="nada"><p>${esc(texto(cl.vacio))}</p></div>`;
  }
  const lista = `<ul class="car-lista">${estado.lista.map((c, i) => htmlCandidata(c, i, elegida)).join('')}</ul>`;
  const avisos = (estado.avisos || []).length
    ? `<div class="sk-avisos">${estado.avisos.map((a) => `<span class="sk-aviso">${I.aviso}${esc(traducirAvisos(a))}</span>`).join('')}</div>`
    : '';
  return lista + avisos;
}

function htmlCandidata(c, i, elegida) {
  const marcada = mismaCandidata(elegida, c);
  const medida = medidaCandidata(c);
  const origen = texto(`caratulas.origen.${c.origen}`);
  return `<li><button type="button" class="car-op" data-car-idx="${i}" aria-pressed="${marcada ? 'true' : 'false'}">
      <img alt="" src="${esc(c.miniatura)}" loading="lazy"><span>${esc([medida, origen].filter(Boolean).join(' · '))}</span>
    </button></li>`;
}

/* ¿Dos candidatas son la misma? Por rgmbid (MusicBrainz) o por URL (iTunes y
 * Deezer). */
export function mismaCandidata(a, b) {
  if (!a || !b || a.origen !== b.origen) return false;
  return a.origen === 'musicbrainz' ? a.rgmbid === b.rgmbid : a.url === b.url;
}

/* El tamaño de una candidata para la lista: «1200×1200 · 350 KiB». */
export function medidaCandidata(c) {
  const ancho = Number(c.ancho);
  const alto = Number(c.alto);
  const medidas = ancho > 0 && alto > 0 ? `${ancho}×${alto}` : '';
  const kib = Number(c.kib);
  const peso = kib > 0 ? `${kib} KiB` : '';
  return [medidas, peso].filter(Boolean).join(' · ');
}
