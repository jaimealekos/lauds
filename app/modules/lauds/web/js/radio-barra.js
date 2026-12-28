/* Piezas puras de la barra y el escenario en modo radio: formateo del retraso,
 * el tiempo escuchado y la cuenta del temporizador; la geometría de la barra de
 * directo con sus atributos ARIA; el estado de conexión; la portada (logo o
 * monograma); las dos líneas de título; la insignia «La tengo», el botón
 * «Apuntar» y el menú del temporizador. Todo devuelve HTML o texto y no toca el
 * DOM: las llama playerbar.js (pieza 2).
 *
 * Firmas para la pieza 2:
 *   fmtRetraso(seg)                              «−3:12» (signo U+2212)
 *   fmtEscuchado(ms)                             «4:12» / «1:02:05»
 *   retrasoLegible(seg)                          «En directo» o fmtRetraso(seg)
 *   retrasoHablado(seg)                          aria-valuetext del slider
 *   textoCuenta(ms)                              «23:41» del temporizador
 *   posicionesBarraDirecto({minutos,disponible,retraso})
 *                                                {disponible, inicio, marcador, relleno, total}
 *   barraDirectoHtml({minutos,disponible,retraso,agarrando,clase,prefijo})
 *   estadoConexionHtml({conexion,retraso,prefijo,pausada})
 *                                                interior de .directo-estado
 *   portadaHtml({url,nombre,clase,claseMono,id,idMono,oscuro,mini})
 *   lineasTitulo({titulo,nombre})                {t, a}
 *   laTengoHtml({album,artista,claveAlbum,id})   enlace o '' (id: «b-tengo»)
 *   botonApuntarHtml({apuntado,hayTitulo})
 *   menuTemporizadorHtml({minutos,modo,fin,ahora})
 *
 * `modo` del temporizador: 'minutos', 'fin' o null (apagado), como en
 * radio-motor.js. `minutos` es el tramo elegido (15, 30, 45, 60 o 90) para
 * marcar la fila activa; `fin` es el Date.now() del apagado.
 */

import { esc, fmtReloj } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { UMBRAL_DIRECTO } from './radio-motor.js';
import { monogramaHtml } from './radio-monograma.js';
import { href } from './direccion.js';

// Los tramos del menú del temporizador, los mismos en música y en radio.
export const MINUTOS_DORMIR = [15, 30, 45, 60, 90];

// La barra de directo se mide en minutos del ajuste; el mínimo, un minuto, evita
// dividir por cero.
function totalDe(minutos) {
  return Math.max(1, (Number(minutos) || 0) * 60);
}

/* Retraso con signo menos U+2212 y formato m:ss por debajo de una hora y
 * h:mm:ss desde una hora (el mismo fmtReloj). */
export function fmtRetraso(seg) {
  const s = Math.max(0, Math.floor(Number(seg) || 0));
  return '−' + fmtReloj(s * 1000);
}

// Tiempo escuchado, m:ss o h:mm:ss.
export function fmtEscuchado(ms) {
  return fmtReloj(Math.max(0, Number(ms) || 0));
}

// El retraso tal cual: el texto de directo por debajo del umbral, si no la cifra.
export function retrasoLegible(seg) {
  return Number(seg) < UMBRAL_DIRECTO ? texto('radio.enDirecto') : fmtRetraso(seg);
}

/* Lo que dice el aria-valuetext del slider: «En directo» o los minutos y
 * segundos de retraso en palabras (radio.retrasoTexto). */
export function retrasoHablado(seg) {
  const s = Math.max(0, Math.floor(Number(seg) || 0));
  if (s < UMBRAL_DIRECTO) return texto('radio.enDirecto');
  return texto('radio.retrasoTexto', { min: Math.floor(s / 60), seg: s % 60 });
}

// Cuenta atrás del temporizador activo, en «m:ss». Vacío sin cuenta.
export function textoCuenta(ms) {
  const s = Math.max(0, Math.ceil((Number(ms) || 0) / 1000));
  if (!s) return '';
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}

/* Geometría de la barra de directo, en porcentajes sobre el ancho entero (el
 * ajuste de N minutos). La zona disponible crece desde el borde derecho (el
 * directo) hacia la izquierda; el marcador se coloca a `1 − retraso/total`, y el
 * relleno va del principio de lo disponible hasta el marcador. */
export function posicionesBarraDirecto({ minutos, disponible, retraso } = {}) {
  const total = totalDe(minutos);
  const disp = Math.min(Math.max(0, Number(disponible) || 0), total);
  const ret = Math.min(Math.max(0, Number(retraso) || 0), disp);
  const anchoDisponible = (disp / total) * 100;
  const inicio = 100 - anchoDisponible;
  const marcador = (1 - ret / total) * 100;
  return {
    total,
    disponible: anchoDisponible,
    inicio,
    marcador,
    relleno: { left: inicio, width: marcador - inicio },
  };
}

// Un porcentaje para un `style`, con tres decimales y sin notación científica.
const pct = (x) => `${Number(x).toFixed(3)}%`;

/* HTML del slider de la barra de directo: role, teclado y aria-* del contrato,
 * la zona disponible, el relleno, el marcador y su burbuja. `prefijo` nombra los
 * ids (b-disp, b-fill, b-knob, b-burbuja); `clase` distingue la barra
 * («pista-barra») del escenario. */
export function barraDirectoHtml({
  minutos, disponible, retraso, agarrando = false, clase = 'pista-barra', prefijo = 'b',
} = {}) {
  const p = posicionesBarraDirecto({ minutos, disponible, retraso });
  const seg = Math.max(0, Math.round(Number(retraso) || 0));
  const min = Math.max(0, Math.round((Number(minutos) || 0) * 60));
  // `-seg` en número, no en plantilla «-${seg}»: así el directo es «0» y no
  // «-0» (el número negativo cero se escribe sin signo).
  return `<div class="${esc(clase)}${agarrando ? ' agarrando' : ''}" id="${esc(prefijo)}-seek" role="slider" tabindex="0" aria-label="${esc(texto('radio.posicion'))}" aria-valuemin="-${min}" aria-valuemax="0" aria-valuenow="${-seg}" aria-valuetext="${esc(retrasoHablado(seg))}">
  <div class="riel">
    <div class="disponible" id="${esc(prefijo)}-disp" style="left: ${pct(p.inicio)}"></div>
    <div class="relleno" id="${esc(prefijo)}-fill" style="left: ${pct(p.relleno.left)}; width: ${pct(p.relleno.width)}"></div>
    <div class="tirador" id="${esc(prefijo)}-knob" style="left: ${pct(p.marcador)}"><span class="directo-burbuja num" id="${esc(prefijo)}-burbuja">${fmtRetraso(seg)}</span></div>
  </div>
</div>`;
}

/* El interior de `.directo-estado` según el estado de la conexión: el giro al
 * conectar y reconectar, «Emisora caída» con su reintento, y en directo el
 * texto o el retraso con «Ir al directo».
 *
 * `prefijo` separa los ids de la barra (b-) de los del escenario (e-), que
 * pueden estar a la vez en el documento. Solo la barra marca el estado con
 * `aria-live`: el escenario rehace este HTML en cada latido y ahí no debe
 * anunciarse; el retraso, que cambia a menudo, nunca va en la región viva.
 *
 * Con `pausada` no se dice «EN DIRECTO» aunque el retraso aún sea pequeño: en
 * pausa el flujo sigue corriendo por detrás, así que se enseña la cifra que
 * crece y el botón de ir al directo. */
export function estadoConexionHtml({ conexion, retraso, prefijo = 'b', pausada = false } = {}) {
  const seg = Math.max(0, Number(retraso) || 0);
  const vivo = (html) => (prefijo === 'b' ? `<span aria-live="polite">${html}</span>` : html);
  if (conexion === 'conectando') {
    return vivo(`<span class="radio-conexion"><span class="giro"></span>${esc(texto('radio.conectando'))}</span>`);
  }
  if (conexion === 'reconectando') {
    return vivo(`<span class="radio-conexion reconectando"><span class="giro"></span>${esc(texto('radio.reconectando'))}</span>`);
  }
  if (conexion === 'caida') {
    return vivo(`<span class="radio-conexion caida">${esc(texto('radio.caida'))}</span>`)
      + `<button class="ir-directo" id="${esc(prefijo)}-reintentar" title="${esc(texto('radio.reintentar'))}">${I.refrescar}<span>${esc(texto('radio.reintentar'))}</span></button>`;
  }
  if (seg < UMBRAL_DIRECTO && !pausada) {
    return vivo(`<span class="en-directo">${esc(texto('radio.enDirecto'))}</span>`);
  }
  return `<span class="num directo-retraso">${fmtRetraso(seg)}</span>`
    + `<button class="ir-directo" id="${esc(prefijo)}-ir-directo" title="${esc(texto('radio.irDirecto'))}">${I.alDirecto}<span>${esc(texto('radio.irDirecto'))}</span></button>`;
}

/* Portada de la emisora: la imagen del logo si `url` viene, o el monograma. Las
 * clases e ids se separan porque en la barra el logo es `<img class="barra-arte"
 * id="b-arte">` y el monograma `<div class="barra-mono" id="b-mono">`. */
export function portadaHtml({
  url = '', nombre = '', clase = 'barra-arte', claseMono = 'barra-mono',
  id = 'b-arte', idMono = 'b-mono', oscuro = false, mini = false,
} = {}) {
  if (url) {
    return `<img class="${esc(clase)}${oscuro ? ' oscuro' : ''}" id="${esc(id)}" src="${esc(url)}" alt="" loading="lazy" decoding="async">`;
  }
  const mono = monogramaHtml(nombre, mini ? 'mini' : '');
  if (!mono) return '';
  return `<div class="${esc(claseMono)}" id="${esc(idMono)}">${mono}</div>`;
}

/* Las dos líneas de título de la barra en radio: la de arriba (título ICY o
 * nombre de la emisora) y la de abajo, que es el enlace a `#/radio`. Devuelve
 * las dos ya escapadas. */
export function lineasTitulo({ titulo = '', nombre = '' } = {}) {
  const principal = String(titulo || nombre || '').trim();
  const emisora = String(nombre || '').trim();
  return {
    t: esc(principal),
    a: emisora ? `<a href="${href('#/radio')}">${esc(emisora)}</a>` : '',
  };
}

/* «La tengo»: el enlace al disco de la pista que coincide. Sin disco (sin
 * coincidencia) devuelve ''. `id` distingue el de la barra del del escenario,
 * que pueden estar en el documento a la vez; por defecto, el de la barra. */
export function laTengoHtml({ album = '', artista = '', claveAlbum = '', id = 'b-tengo' } = {}) {
  if (!claveAlbum) return '';
  const rotulo = texto('radio.laTengoTitulo', { album, artista });
  return `<a class="radio-tengo" id="${esc(id)}" href="${href(`#/album/${encodeURIComponent(claveAlbum)}`)}" title="${esc(rotulo)}" aria-label="${esc(rotulo)}">${I.check}${esc(texto('radio.laTengo'))}</a>`;
}

/* El botón «Apuntar» de la barra. Sin título ICY no hay canción que apuntar, así
 * que sale desactivado. */
export function botonApuntarHtml({ apuntado = false, hayTitulo = true } = {}) {
  const icono = apuntado ? I.marcadorLleno : I.marcador;
  return `<button class="icono-btn" id="b-apuntar" aria-pressed="${apuntado ? 'true' : 'false'}" title="${esc(texto('radio.apuntar'))}"${hayTitulo ? '' : ' disabled'}>${icono}</button>`;
}

/* El menú del temporizador: los tramos de MINUTOS_DORMIR, «Fin de la canción» y,
 * solo con uno puesto, «Cancelar». La fila activa lleva lo que queda en `.mi-sub`
 * y la marca. Cada botón sale con `data-dormir` (el número, 'fin' o 'cancelar')
 * para que la pieza 2 lo cablee. */
export function menuTemporizadorHtml({
  minutos = null, modo = null, fin = 0, ahora = Date.now(), finClave = 'player.dormirFin',
} = {}) {
  const activo = modo === 'minutos' || modo === 'fin';
  const restante = modo === 'minutos' ? Math.max(0, Number(fin) - Number(ahora)) : 0;
  const filas = MINUTOS_DORMIR.map((n) => {
    const puesto = modo === 'minutos' && Number(minutos) === n;
    return `<button class="menu-item" data-dormir="${n}"><span>${esc(texto('player.dormirMin', { n }))}</span>`
      + (puesto ? `<span class="mi-sub num">${esc(textoCuenta(restante))}</span>${I.check}` : '')
      + `</button>`;
  });
  const finPuesto = modo === 'fin';
  filas.push(`<button class="menu-item" data-dormir="fin"><span>${esc(texto(finClave))}</span>${finPuesto ? I.check : ''}</button>`);
  const cola = activo
    ? `<div class="menu-sep"></div><button class="menu-item" data-dormir="cancelar"><span>${esc(texto('player.dormirCancelar'))}</span></button>`
    : '';
  return `<div class="menu"><div class="menu-label">${esc(texto('player.dormirApagarEn'))}</div>${filas.join('')}${cola}</div>`;
}
