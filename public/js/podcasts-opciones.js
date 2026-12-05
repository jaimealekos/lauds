/* Tarjeta «Podcasts» de la sección «Módulos» de #/config
 * (docs/modulos/podcasts-navegador.md §podcasts-integracion). El HTML y las
 * listas de valores son puros; el guardado lo lleva el `change` delegado de
 * config.js, con los ids que se registran allí. Imita la tarjeta de Radio:
 * apagada no pinta sus opciones, no las oculta.
 *
 * Los minutos de refresco son un desplegable como los de radio, pero el
 * servidor acepta cualquier entero entre 15 y 1440 (`ajustes.go`), así que la
 * lista lleva los valores redondos y, si el ajuste trae uno fuera de ella, se
 * añade para no perderlo al pintar.
 */

import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { interruptor } from './ui.js';
import { laudstatsDisponible } from './store.js';

// Los valores redondos del refresco, en minutos (15–1440, como el servidor).
export const REFRESCO = [15, 30, 60, 120, 240, 480, 720, 1440];

const REFRESCO_POR_DEFECTO = 60;

/* Los ids de la tarjeta y su clave de ajuste. config.js los mezcla con los
 * suyos en el mismo `change` delegado; viven aquí para no repartir el cableado
 * del módulo por dos ficheros. La carpeta es un campo de texto y no un
 * desplegable, así que tiene su propio mapa. */
export const CAMPOS_PODCASTS = { 'cfg-podcasts-carpeta': 'podcastsCarpetaDescargas' };

/* La lista de minutos que se ofrece, con el ajuste dentro aunque no sea uno de
 * los valores redondos. Pura. */
export function listaRefresco(elegido) {
  const n = Number(elegido);
  const base = REFRESCO.slice();
  if (Number.isFinite(n) && n >= 15 && n <= 1440 && !base.includes(n)) base.push(n);
  base.sort((a, b) => a - b);
  return base;
}

/* Las opciones del desplegable, con la elegida marcada. Pura. */
export function opcionesRefresco(elegido) {
  const n = Number(elegido) || REFRESCO_POR_DEFECTO;
  return listaRefresco(n).map((v) =>
    `<option value="${v}"${v === n ? ' selected' : ''}>${esc(texto('cfg.podcasts.minutos', { n: v }))}</option>`).join('');
}

// Una fila de opción: rótulo, ayuda y control a la derecha.
function filaOpcion(claveEtiqueta, claveAyuda, control) {
  return `
      <div class="modulo-opcion">
        <div class="config-texto">
          <div class="config-etiqueta">${esc(texto(claveEtiqueta))}</div>
          <div class="config-ayuda">${esc(texto(claveAyuda))}</div>
        </div>
        ${control}
      </div>`;
}

/* Las opciones, solo con el módulo encendido. Pura. */
export function opcionesPodcasts(ajustes) {
  const a = ajustes || {};
  const hayLaudstats = laudstatsDisponible();
  const minutos = `<select class="campo-select" id="cfg-podcasts-minutos" aria-label="${esc(texto('cfg.podcasts.refresco'))}">${opcionesRefresco(a.podcastsMinutosRefresco)}</select>`;
  const carpeta = `<input type="text" class="pod-cfg-campo num" id="cfg-podcasts-carpeta" value="${esc(a.podcastsCarpetaDescargas || '')}" spellcheck="false" autocomplete="off" aria-label="${esc(texto('cfg.podcasts.carpeta'))}">`;
  return `<div class="modulo-opciones-in">
    ${filaOpcion('cfg.podcasts.refresco', 'cfg.podcasts.refrescoAyuda', minutos)}
    ${filaOpcion('cfg.podcasts.carpeta', 'cfg.podcasts.carpetaAyuda', carpeta)}
    ${filaOpcion('cfg.podcasts.inicio', 'cfg.podcasts.inicioAyuda', interruptor('cfg-podcasts-inicio', { activo: !!a.podcastsEnInicio, etiqueta: texto('cfg.podcasts.inicio') }))}
    ${filaOpcion('cfg.podcasts.cuentaMenu', 'cfg.podcasts.cuentaMenuAyuda', interruptor('cfg-podcasts-cuenta-menu', { activo: a.podcastsCuentaEnMenu !== false, etiqueta: texto('cfg.podcasts.cuentaMenu') }))}
    ${hayLaudstats ? filaOpcion('cfg.podcasts.laudstats', 'cfg.podcasts.laudstatsAyuda', interruptor('cfg-podcasts-laudstats', { activo: !!a.podcastsTiempoEnLaudstats, etiqueta: texto('cfg.podcasts.laudstats') })) : ''}
  </div>`;
}

/* La tarjeta entera. Apagada, sin opciones (no se ocultan, no se pintan). Pura. */
export function tarjetaPodcasts(ajustes) {
  const a = ajustes || {};
  const activo = !!a.podcastsActivo;
  return `<div class="modulo${activo ? ' activo' : ''}" id="modulo-podcasts">
      <div class="config-fila modulo-cab">
        <span class="modulo-icono">${I.podcast}</span>
        <div class="config-texto">
          <div class="config-etiqueta">${esc(texto('podcasts.titulo'))}</div>
          <div class="config-ayuda">${esc(texto(activo ? 'cfg.modulos.podcastsAyuda' : 'cfg.modulos.podcastsApagadaAyuda'))}</div>
        </div>
        ${interruptor('cfg-podcasts-activo', { activo, etiqueta: texto('podcasts.titulo') })}
      </div>
      <div class="modulo-opciones" id="modulo-podcasts-opciones">${activo ? opcionesPodcasts(a) : ''}
      </div>
    </div>`;
}
