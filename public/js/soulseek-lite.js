// Soulseek: la pestaña Buscar de #/descargas (DOM), el cliente lite. Búsqueda
// libre de texto, resultados por carpeta (usuario › carpeta) con filtros y
// «Descargar carpeta», que crea un trabajo suelto. Contrato:
// docs/modulos/soulseek-lite.md. La lógica pura (filtros, orden, agrupar) vive
// en soulseek-utiles.js. Copia el estilo de soulseek-ficha.js: sondeo de 700 ms,
// descarte de respuestas viejas y limpieza al salir.

import { soulseekApi } from './soulseek-api.js';
import { soulseekAhora, refrescarSoulseek, buscarSinColgarse, cancelarConConfirmacion } from './soulseek-estado.js';
import { datosFuente, textoDescarga } from './soulseek-formato.js';
import { htmlEstadoBusqueda, htmlSinConexion, actualizarEstadoBusqueda, MS_SONDEO_BUSQUEDA } from './soulseek-ficha-html.js';
import {
  agruparResultados, bloqueaBusqueda, mezclarFilas, faseDescarga, faseEnvio, encargadaViva, envejecerEncargada,
  CALIDADES_LITE, ORDENES_LITE, FILTROS_LITE,
} from './soulseek-utiles.js';
import { htmlContenido, refrescarProgreso, cargarCarpeta as cargarCarpetaPar, bajarPistaSuelta } from './soulseek-carpeta.js';
import { toast } from './ui.js';
import { conectar } from './soulseek-conexion.js';
import { texto, plural } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';

const RUTA_TRANSFERENCIAS = '#/descargas/transferencias';
const RUTA_PROCESAR = '#/descargas/procesar';

/* Lo que sobrevive a cambiar de pestaña: la búsqueda en curso, los filtros y
 * lo que ya se ha encargado. Se vuelve a pintar entero al regresar. */
const S = {
  consulta: '',
  generacion: 0,
  busquedaId: null,
  busqueda: null,
  error: '',
  sinConexion: false,
  filtros: { ...FILTROS_LITE },
  abiertas: new Set(),
  contenidos: new Map(),     // fila -> {cargando} | {ficheros} | {error} (T49)
  encargadas: new Map(),
  enviando: new Map(),       // fila -> «conectando» o «encargando» (POST en vuelo)
  quitando: new Set(),       // filas con un DELETE del compañero en vuelo (T38)
  filas: [],                 // el orden de las filas pintadas (T23)
  puntero: false,            // hay un botón del ratón pulsado dentro de la lista (T23)
  sobreLista: false,         // el puntero está sobre la lista de resultados (T84)
  repintarPendiente: false,
  sondeoPendiente: false,    // el repintado aplazado lo pidió el sondeo global (T75)
  resultadosPendientes: false, // hay resultados esperando a salir el puntero (T84)
  repintarFilas: new Set(),  // filas cuya sustitución espera a soltar el botón (T84)
  relanzada: false,          // la búsqueda ya se relanzó una vez tras perderla el servidor
};

let contexto = null;
let turno = 0;
let temporizador = null;

const activo = () => !!contexto && contexto.vivo() && contexto.sitio.isConnected !== false;
const zona = (clase) => (contexto ? contexto.sitio.querySelector(clase) : null);

// ------------------------------------------------------------------ montaje

/* Pinta la pestaña en `sitio`. `vivo()` dice si la vista sigue abierta. */
export function montarLite(sitio, { vivo }) {
  soltarLite();
  turno += 1;
  contexto = { sitio, vivo };
  sitio.innerHTML = htmlLite();
  S.filas = filasActuales().map((f) => String(f.id));
  sitio.addEventListener('click', alClic);
  sitio.addEventListener('change', alCambio);
  sitio.addEventListener('submit', alEnviar);
  sitio.addEventListener('pointerdown', alPunteroAbajo);
  sitio.addEventListener('pointerover', alPunteroEntraLista);
  sitio.addEventListener('pointerout', alPunteroSaleLista);
  document.addEventListener('pointerup', alPunteroArriba);
  document.addEventListener('pointercancel', alPunteroArriba);
  document.addEventListener('lauds:soulseek', alSoulseek);
  document.addEventListener('visibilitychange', soltarCongelacion);
  window.addEventListener('blur', soltarCongelacion);
  const caja = sitio.querySelector('#sk-lite-q');
  if (caja && !S.busqueda && document.activeElement === document.body) caja.focus();
  if (S.busqueda && S.busqueda.estado === 'buscando' && S.busquedaId != null) programarSondeo();
}

export function soltarLite() {
  turno += 1;
  contexto = null;
  clearTimeout(temporizador);
  temporizador = null;
  document.removeEventListener('pointerup', alPunteroArriba);
  document.removeEventListener('pointercancel', alPunteroArriba);
  document.removeEventListener('lauds:soulseek', alSoulseek);
  document.removeEventListener('visibilitychange', soltarCongelacion);
  window.removeEventListener('blur', soltarCongelacion);
  S.puntero = false;
  S.sobreLista = false;
  S.repintarPendiente = false;
  S.sondeoPendiente = false;
  S.resultadosPendientes = false;
  S.repintarFilas.clear();
}

// -------------------------------------------------------------------- HTML

function opciones(lista, clavePrefijo, actual) {
  return lista
    .map((valor) => `<option value="${esc(valor)}"${valor === actual ? ' selected' : ''}>${esc(texto(`${clavePrefijo}.${valor}`))}</option>`)
    .join('');
}

function htmlFiltros() {
  const f = S.filtros;
  return `<div class="sk-lite-filtros">
    <label class="sk-lite-filtro"><span>${esc(texto('soulseek.lite.calidad'))}</span><select data-filtro="calidad">${opciones(CALIDADES_LITE, 'soulseek.lite.calidades', f.calidad)}</select></label>
    <label class="sk-lite-filtro sk-lite-libres"><input type="checkbox" data-filtro="soloLibres"${f.soloLibres ? ' checked' : ''}><span>${esc(texto('soulseek.lite.soloLibres'))}</span></label>
    <label class="sk-lite-filtro"><span>${esc(texto('soulseek.lite.orden'))}</span><select data-filtro="orden">${opciones(ORDENES_LITE, 'soulseek.lite.ordenes', f.orden)}</select></label>
  </div>`;
}

function htmlLite() {
  return `<section class="sk-lite">
    <form class="sk-buscar sk-lite-form" role="search">${I.buscar}<input type="search" id="sk-lite-q" value="${esc(S.consulta)}" placeholder="${esc(texto('soulseek.lite.placeholder'))}" aria-label="${esc(texto('soulseek.lite.placeholder'))}" autocomplete="off" enterkeyhint="search"></form>
    ${htmlFiltros()}
    <div class="sk-lite-estado">${htmlEstado()}</div>
    <p class="vh" data-sk-anuncio aria-live="polite"></p>
    <div class="sk-lite-res">${htmlResultados()}</div>
  </section>`;
}

function htmlEstado() {
  if (S.error) return `<div class="ed-error">${I.x}<span>${esc(S.error)}</span></div>`;
  const estado = soulseekAhora().estado;
  if (S.sinConexion && bloqueaBusqueda(estado)) return htmlSinConexion(estado);
  if (!S.busqueda) {
    if (bloqueaBusqueda(estado)) return htmlSinConexion(estado);
    return `<p class="sk-busca-estado">${esc(texto('soulseek.lite.ayuda'))}</p>`;
  }
  return htmlEstadoBusqueda(S.busqueda);
}

/* El contenido de una fila desplegada, con la lista compartida (T68): la misma
 * carpeta entera que despliegan las otras fuentes de la ficha. */
function htmlFicheros(fila) {
  return htmlContenido(S.contenidos.get(fila.id), {
    usuario: fila.usuario,
    casadas: fila.fuente.ficheros,
    trabajos: soulseekAhora().trabajos,
  });
}

const cssEscape = (valor) => (typeof CSS !== 'undefined' && CSS.escape ? CSS.escape(valor) : valor);

/* El trabajo que creó la descarga de una fila, si ya se conoce. Mientras el
 * trabajo no aparece en la foto el enlace aguanta (T38: el POST acaba de volver
 * y el sondeo puede tardar); una vez visto, si desaparece (lo quitó «Limpiar
 * terminadas» o lo cancelaron), se olvida y el botón vuelve a «Descargar
 * carpeta». */
function trabajoDe(id) {
  const enlace = S.encargadas.get(id);
  if (!enlace) return null;
  const resultado = encargadaViva(enlace, soulseekAhora().trabajos);
  if (resultado.enlace) S.encargadas.set(id, resultado.enlace);
  else S.encargadas.delete(id);
  return resultado.trabajo;
}

const enlacePendiente = (id) => {
  const enlace = S.encargadas.get(id);
  return !!enlace && !enlace.visto;
};

/* Poda de los enlaces que nunca ven su trabajo (T38): en cada sondeo envejece
 * los que siguen pendientes y olvida los que pasaron de SONDEOS_ESPERA, para
 * que un botón no se quede en «Conectando/Encargando» para siempre. */
function podarEncargadas() {
  for (const [id, enlace] of S.encargadas) {
    const podado = envejecerEncargada(enlace);
    if (podado) S.encargadas.set(id, podado);
    else S.encargadas.delete(id);
  }
}

/* El estado de conexión con el que arranca el POST: «conectando» en Hit&Run sin
 * sesión (el POST espera a que arranque), «encargando» si ya hay conexión. */
const conectandoAhora = () => faseEnvio(soulseekAhora().estado) === 'conectando';

const ICONO_FASE = {
  reposo: I.descargar,
  cola: I.cola,
  espera: I.cola,
  descargando: I.descargar,
  lista: I.check,
  biblioteca: I.check,
};

// El aria-label del botón que descarga redondea el porcentaje a decenas: no
// cambia cada dos segundos y no hace parlanchín al lector de pantalla (T38).
const PASO_ANUNCIO = 10;

/* El texto y el aria-label de cada fase del botón (K.3.2). */
function textoFase(fase, datos) {
  const ver = texto('soulseek.lite.verTransferencias');
  switch (fase) {
    case 'conectando':
      return { texto: esc(texto('soulseek.lite.fase.conectando')), aria: texto('soulseek.lite.aria.conectando', datos) };
    case 'encargando':
      return { texto: esc(texto('soulseek.encargando')), aria: texto('soulseek.lite.aria.encargando', datos) };
    case 'cola':
      return datos.n != null
        ? { texto: esc(texto('soulseek.lite.fase.cola', { n: datos.n })), aria: texto('soulseek.lite.aria.cola', datos), title: ver }
        : { texto: esc(texto('soulseek.lite.fase.colaSin')), aria: texto('soulseek.lite.fase.colaSin'), title: ver };
    case 'espera':
      return {
        texto: esc(datos.n != null ? texto('soulseek.lite.fase.esperaPuesto', { n: datos.n }) : texto('soulseek.lite.fase.espera')),
        aria: texto('soulseek.lite.aria.espera', datos),
        title: texto('soulseek.lite.tituloEspera', datos),
      };
    case 'descargando': {
      const t = textoDescarga(datos.p, datos.velocidad);
      return { texto: t.html, aria: texto('soulseek.lite.aria.descargando', { ...datos, p: Math.floor(datos.p / PASO_ANUNCIO) * PASO_ANUNCIO }), title: ver };
    }
    case 'comprobando':
      return { texto: esc(texto('soulseek.lite.fase.comprobando')), aria: texto('soulseek.lite.aria.comprobando', datos), title: ver };
    case 'lista':
      return { texto: esc(texto('soulseek.lite.fase.lista')), aria: texto('soulseek.lite.aria.lista', datos), title: texto('soulseek.lite.irProcesar') };
    case 'biblioteca':
      return {
        texto: esc(texto('soulseek.lite.fase.biblioteca')),
        aria: texto('soulseek.lite.aria.biblioteca', datos),
        title: datos.claveDisco ? texto('soulseek.lite.abrirDisco') : ver,
      };
    case 'error':
      return { texto: esc(texto('soulseek.lite.fase.error')), aria: texto('soulseek.lite.aria.error', datos), title: texto('soulseek.lite.tituloError', datos) };
    case 'cancelada':
      return { texto: esc(texto('soulseek.lite.fase.canceladaReintentar')), aria: texto('soulseek.lite.aria.cancelada', datos), title: texto('soulseek.lite.fase.cancelada') };
    default:
      return { texto: esc(texto('soulseek.lite.descargarCarpeta')), aria: texto('soulseek.lite.descargarDe', datos) };
  }
}

/* El único botón de una fila (K.3.2): se actualiza en el sitio, nunca con
 * innerHTML de la fila entera. `--p` es el relleno de las fases con progreso.
 * Exportada para las pruebas de la interfaz del botón. */
export function botonFase(fase, datos) {
  const t = textoFase(fase, datos);
  const ocupado = fase === 'encargando' || fase === 'conectando';
  const conRelleno = fase === 'descargando' || fase === 'comprobando';
  const atributos = [
    'class="btn sk-bajar sk-lite-bajar"', 'type="button"', 'data-sk="lite-descargar"', `data-fase="${fase}"`,
    conRelleno ? `style="--p:${fase === 'comprobando' ? 100 : datos.p}%"` : '',
    fase === 'biblioteca' && datos.claveDisco ? `data-clave="${esc(datos.claveDisco)}"` : '',
    `aria-label="${esc(t.aria)}"`,
    t.title ? `title="${esc(t.title)}"` : '',
    ocupado ? 'aria-disabled="true" aria-busy="true"' : '',
  ].filter(Boolean).join(' ');
  const icono = ocupado ? '<span class="spinner" aria-hidden="true"></span>' : (ICONO_FASE[fase] || '');
  return `<button ${atributos}>${icono}<span class="sk-lite-bajar-t">${t.texto}</span></button>`;
}

const FASES_CANCELAR = ['cola', 'espera', 'descargando'];
const FASES_QUITAR = ['error', 'cancelada'];

/* El compañero de una fila (K.3.2): la X que cancela y borra la descarga en
 * marcha, o la que quita el trabajo ya fallido o cancelado. En el resto de las
 * fases no hay acción, pero la columna de su ancho se reserva igual. Con
 * `ocupado` (un DELETE del compañero en vuelo) se pinta el spinner en lugar de
 * la X. Exportada para las pruebas de la interfaz del botón. */
export function htmlCompanero(fase, datos, ocupado = false) {
  const accion = FASES_CANCELAR.includes(fase) ? 'cancelar' : FASES_QUITAR.includes(fase) ? 'quitar' : '';
  if (!accion) return '';
  const etiqueta = texto(accion === 'cancelar' ? 'soulseek.lite.cancelarDe' : 'soulseek.lite.quitarDe', datos);
  const contenido = ocupado
    ? '<span class="spinner" aria-hidden="true"></span>'
    : I.x;
  const estado = ocupado ? ' aria-busy="true" aria-disabled="true"' : '';
  return `<button class="btn sk-lite-quitar" type="button" data-sk="lite-quitar" data-accion="${accion}"${estado} aria-label="${esc(etiqueta)}" title="${esc(etiqueta)}">${contenido}</button>`;
}

/* Las acciones de una fila (K.3.2): el botón principal y, a su derecha, el
 * compañero si lo hay. Se repinta entero en el sitio, nunca la fila. */
function htmlAccion(fila) {
  const datos = { carpeta: fila.nombre, usuario: fila.usuario };
  let fase = S.enviando.get(fila.id) || null;
  if (!fase) {
    const trabajo = trabajoDe(fila.id);
    if (trabajo) {
      const f = faseDescarga(trabajo);
      Object.assign(datos, f);
      fase = f.fase;
    } else {
      fase = enlacePendiente(fila.id) ? 'encargando' : 'reposo';
    }
  }
  return `<div class="sk-lite-acc">${botonFase(fase, datos)}${htmlCompanero(fase, datos, S.quitando.has(fila.id))}</div>`;
}

/* El HTML del bloque de acciones escrito por última vez en cada nodo. No vale
 * comparar con `acc.outerHTML`: el navegador serializa los huecos de los SVG
 * (`<path …></path>`) y el HTML generado no, así que siempre serían distintos. */
const htmlAccionEscrito = new WeakMap();

/* Escribe el bloque de acciones de una fila solo si su HTML cambia (T75): el
 * sondeo que llega mientras hay un botón pulsado no debe destruirlo. Si el nodo
 * no está en el mapa (lo pintó htmlFila), se sustituye y se registra el nuevo. */
function escribirAccion(li, fila) {
  const acc = li.querySelector('.sk-lite-acc');
  if (!acc) return;
  const html = htmlAccion(fila);
  if (htmlAccionEscrito.get(acc) === html) return;
  acc.outerHTML = html;
  const nuevo = li.querySelector('.sk-lite-acc');
  if (nuevo) htmlAccionEscrito.set(nuevo, html);
}

/* La fila de una carpeta de resultados; `fila` sale de agruparResultados. */
export function htmlFila(fila) {
  const d = datosFuente(fila.fuente);
  const abierta = S.abiertas.has(fila.id);
  const cola = d.libre
    ? `<span class="sk-libre">${I.rayo}${esc(d.cola)}</span>`
    : `<span class="sk-cola">${esc(d.cola)}</span>`;
  return `<li class="sk-lite-fila${abierta ? ' abierta' : ''}" data-id="${esc(fila.id)}">
    <button class="sk-lite-cab" data-sk="lite-abrir" aria-expanded="${abierta}">
      <span class="sk-lite-chev">${I.chevR}</span>
      <span class="sk-lite-txt"><span class="sk-lite-nombre" title="${esc(fila.ruta)}"><bdi>${esc(fila.nombre)}</bdi></span><span class="sk-lite-quien">${I.usuario}<span>${esc(fila.usuario)}</span></span></span>
      <span class="sk-calidad${d.flac ? ' flac' : ''}">${esc(d.calidad)}</span>
      <span class="sk-lite-datos">
        <span class="sk-lite-pistas num">${esc(d.pistas)}</span>
        <span class="sk-tam num">${esc(d.tamano)}</span>
        <span class="sk-vel"><span class="num">${esc(d.velocidad)}</span>${cola}</span>
      </span>
    </button>
    ${htmlAccion(fila)}
    ${abierta ? htmlFicheros(fila) : ''}
  </li>`;
}

function htmlResultados() {
  const b = S.busqueda;
  if (!b) return '';
  const fuentes = b.fuentes || [];
  const filas = agruparResultados(fuentes, S.filtros);
  if (filas.length) return `<ul class="sk-lite-lista">${filas.map(htmlFila).join('')}</ul>`;
  if (b.estado === 'buscando') return '';
  const clave = fuentes.length ? 'soulseek.lite.sinFiltrados' : 'soulseek.lite.nadie';
  return `<p class="sk-lite-vacio">${esc(texto(clave))}</p>`;
}

/* Los ids de `filas` que aún no están pintados (`pintadas`): los resultados
 * nuevos que esperan a que el puntero salga de la lista (T84). Se comparan
 * como texto porque S.filas guarda ids en texto. */
export function resultadosNuevos(pintadas, filas) {
  const vistas = new Set((pintadas || []).map(String));
  return (filas || []).map((f) => String(f.id)).filter((id) => !vistas.has(id));
}

/* El aviso «N resultados nuevos» de la cabecera de resultados (T84): los que
 * esperan a que el puntero salga de la lista; al pulsarlo se aplican. En
 * singular y plural, como el resto de contadores del repo (plural). */
function htmlAvisoNuevos(n) {
  return `<button class="sk-lite-nuevos" type="button" data-sk="lite-nuevos">${esc(plural('soulseek.lite.nuevos', n))}</button>`;
}

/* Pone, actualiza o quita el aviso de resultados nuevos encima de la lista. */
function pintarAvisoNuevos(sitio, n) {
  const aviso = sitio.querySelector('.sk-lite-nuevos');
  if (!n) { if (aviso) aviso.remove(); return; }
  const html = htmlAvisoNuevos(n);
  if (aviso) { if (aviso.outerHTML !== html) aviso.outerHTML = html; return; }
  sitio.insertAdjacentHTML('afterbegin', html);
}

function quitarAvisoNuevos(sitio) {
  const aviso = sitio.querySelector('.sk-lite-nuevos');
  if (aviso) aviso.remove();
}

// ---------------------------------------------------------------- pintado

function capturarFoco(sitio) {
  const activoEl = document.activeElement;
  if (!activoEl || !sitio.contains(activoEl)) return null;
  const fila = activoEl.closest('.sk-lite-fila');
  return { id: fila ? fila.dataset.id : null, accion: activoEl.dataset ? activoEl.dataset.sk : null };
}

function restaurarFoco(sitio, foco) {
  if (!foco || !foco.id || !foco.accion) return;
  for (const fila of sitio.querySelectorAll('.sk-lite-fila')) {
    if (fila.dataset.id !== foco.id) continue;
    // Si el compañero desapareció (se canceló o quitó), el foco cae al principal.
    const objetivo = fila.querySelector(`[data-sk="${foco.accion}"]`)
      || fila.querySelector('[data-sk="lite-descargar"]');
    if (objetivo && !objetivo.disabled) objetivo.focus();
  }
}

function filasActuales() {
  const b = S.busqueda;
  if (!b) return [];
  return agruparResultados(b.fuentes || [], S.filtros);
}

function pintarEstado() {
  const sitio = zona('.sk-lite-estado');
  if (!sitio) return;
  const enVivo = S.busqueda && S.busqueda.estado === 'buscando' && !S.error
    && !(S.sinConexion && bloqueaBusqueda(soulseekAhora().estado));
  // Misma línea viva: se pone al día en el sitio para no reiniciar el punto.
  if (enVivo && actualizarEstadoBusqueda(sitio, S.busqueda)) return;
  sitio.innerHTML = htmlEstado();
}

/* ¿El puntero sigue de verdad sobre la lista o el aviso? El navegador no manda
 * pointerout si el DOM se rehace bajo el ratón (búsqueda o filtro por teclado,
 * cambio de ventana), así que la congelación se comprueba con :hover y, si ya
 * no está encima, se suelta (T84). */
const punteroEnLista = (sitio) => !!(sitio && sitio.querySelector && sitio.querySelector('.sk-lite-lista:hover, .sk-lite-nuevos:hover'));

/* Repinta los resultados. Mientras la búsqueda sigue viva se fusionan en el
 * sitio (T23): las filas que ya estaban conservan su nodo y su puesto y las
 * nuevas entran al final; solo al terminar (o con `forzar`) se reordena todo.
 * Con un botón del ratón pulsado dentro de la lista no se toca el DOM, esté la
 * búsqueda viva o no (T75), salvo con `forzar`. Con el puntero encima de la
 * lista (sin pulsar) tampoco se mueven ni se sustituyen filas: los resultados
 * nuevos esperan y se aplican al salir (T84), salvo con `forzar`. */
function pintarResultados({ forzar = false } = {}) {
  const sitio = zona('.sk-lite-res');
  if (!sitio) return;
  if (S.puntero && !forzar) { S.repintarPendiente = true; return; }
  if (S.sobreLista && !forzar) {
    if (punteroEnLista(sitio)) { refrescarConPunteroEncima(sitio); return; }
    S.sobreLista = false;
  }
  const viva = !forzar && S.busqueda && S.busqueda.estado === 'buscando';
  const foco = capturarFoco(contexto.sitio);
  if (viva) {
    fusionarResultados(sitio);
  } else {
    sitio.innerHTML = htmlResultados();
    S.filas = filasActuales().map((f) => String(f.id));
  }
  quitarAvisoNuevos(sitio);
  S.resultadosPendientes = false;
  restaurarFoco(contexto.sitio, foco);
}

/* Actualiza las filas ya pintadas: quita las que se fueron, añade las nuevas al
 * final y refresca el botón de cada una, sin reordenar. */
function fusionarResultados(sitio) {
  const filas = filasActuales();
  const ul = sitio.querySelector('.sk-lite-lista');
  if (!ul) {
    sitio.innerHTML = htmlResultados();
    S.filas = filas.map((f) => String(f.id));
    return;
  }
  const porId = new Map(filas.map((f) => [String(f.id), f]));
  for (const li of [...ul.children]) if (!porId.has(li.dataset.id)) li.remove();
  const presentes = new Set([...ul.children].map((li) => li.dataset.id));
  for (const fila of filas) if (!presentes.has(String(fila.id))) ul.insertAdjacentHTML('beforeend', htmlFila(fila));
  for (const li of ul.children) {
    const fila = porId.get(li.dataset.id);
    if (!fila) continue;
    escribirAccion(li, fila);
  }
  S.filas = mezclarFilas(S.filas, filas.map((f) => String(f.id)));
}

/* Refresca en el sitio el botón de cada fila ya pintada (el progreso de las
 * encargadas), sin añadir, quitar ni reordenar filas (T84). */
function refrescarAcciones(sitio) {
  const ul = sitio.querySelector('.sk-lite-lista');
  if (!ul) return;
  const porId = new Map(filasActuales().map((f) => [String(f.id), f]));
  for (const li of ul.children) {
    const fila = porId.get(li.dataset.id);
    if (fila) escribirAccion(li, fila);
  }
}

/* Con el puntero encima de la lista no se mueven ni se sustituyen las filas
 * (T84): se refresca en el sitio el progreso de las encargadas y, si hay
 * resultados nuevos, se deja el aviso de la cabecera. Lo pendiente se aplica
 * al salir el puntero (o al pulsar el aviso). `podar` solo lo pide el sondeo
 * global: el de búsqueda no debe envejecer los enlaces al pasar por aquí. */
function refrescarConPunteroEncima(sitio, { podar = false } = {}) {
  S.resultadosPendientes = true;
  refrescarAcciones(sitio);
  refrescarProgreso(sitio, soulseekAhora().trabajos);
  if (podar) podarEncargadas();
  pintarAvisoNuevos(sitio, resultadosNuevos(S.filas, filasActuales()).length);
}

/* Con cada sondeo global se refresca el estado y el botón de las filas ya
 * pintadas (T21), sin reordenar ni tocar el resto de la fila. Así Conectar y
 * Desconectar (soulseek-conexion.js) ven el estado nuevo sin copia local. */
function alSoulseek() {
  if (!activo()) return;
  pintarEstado();
  if (!S.busqueda) return;
  // El POST en vuelo pasó de «conectando» a «encargando» si la sesión ya arrancó.
  if (S.enviando.size && !conectandoAhora()) {
    for (const [id, fase] of S.enviando) if (fase === 'conectando') S.enviando.set(id, 'encargando');
  }
  const sitio = zona('.sk-lite-res');
  const ul = sitio && sitio.querySelector('.sk-lite-lista');
  if (!ul) return;
  if (S.puntero) { S.repintarPendiente = true; S.sondeoPendiente = true; return; }
  if (S.sobreLista) {
    if (punteroEnLista(sitio)) { refrescarConPunteroEncima(sitio, { podar: true }); return; }
    S.sobreLista = false;
  }
  const foco = capturarFoco(contexto.sitio);
  fusionarResultados(sitio);
  refrescarEncargadas(sitio);
  restaurarFoco(contexto.sitio, foco);
}

/* Refresca el progreso de las filas encargadas y poda los enlaces viejos. Lo
 * hacen alSoulseek y el repintado que quedó pendiente al soltar el puntero: si
 * no, ese repintado perdería el refresco de progreso (T75). */
function refrescarEncargadas(sitio) {
  refrescarProgreso(sitio, soulseekAhora().trabajos);
  podarEncargadas();
}

function alPunteroAbajo(e) {
  if (!contexto || !e.target.closest || !e.target.closest('.sk-lite-res')) return;
  S.puntero = true;
}

/* Qué hacer al salir el puntero de la lista (T84): si hay resultados esperando
 * al puntero, se repintan. Pura: se prueba con estado simulado, no con regex
 * sobre el fuente. */
export function planAlSalirLista({ resultadosPendientes }) {
  return { pintar: !!resultadosPendientes };
}

/* Qué hacer al soltar el puntero (T84): si un repintado quedó aplazado y nadie
 * volvió a pulsar, `filas` son las filas cuya sustitución esperó y `conSondeo`
 * si hay que refrescar las encargadas (solo lo pide el sondeo global). Null si
 * no hay nada aplazado. Pura. */
export function planAlSoltarPuntero({ repintarPendiente, puntero, sondeoPendiente, repintarFilas }) {
  if (!repintarPendiente || puntero) return null;
  return { filas: [...(repintarFilas || [])], conSondeo: !!sondeoPendiente };
}

/* El puntero entra o sale de la lista de resultados (T84). Se delega en el
 * sitio porque la lista se rehace; `relatedTarget` dice de dónde viene o a
 * dónde va, que es lo que distingue entrar o salir de moverse por dentro. El
 * aviso de resultados nuevos cuenta como parte de la lista, para poder moverse
 * a él y pulsarlo sin que al salir de las filas se apliquen ya. */
const enLista = (nodo) => !!(nodo && nodo.closest && nodo.closest('.sk-lite-lista, .sk-lite-nuevos'));

function alPunteroEntraLista(e) {
  if (!contexto) return;
  // Basta con que el puntero esté dentro: tras soltar la congelación por foco
  // de ventana, moverse por dentro de la lista tiene que reactivarla (T84).
  if (enLista(e.target)) S.sobreLista = true;
}

function alPunteroSaleLista(e) {
  if (!contexto || !S.sobreLista) return;
  if (enLista(e.target) && !enLista(e.relatedTarget)) salirLista();
}

/* Al salir el puntero se aplican los resultados que esperaban (T84): la
 * decisión vive en la función pura `planAlSalirLista`. */
function salirLista() {
  S.sobreLista = false;
  if (planAlSalirLista(S).pintar && activo()) pintarResultados();
}

/* Suelta la congelación cuando el navegador puede no mandar pointerout: el DOM
 * se rehace bajo el ratón por teclado o la ventana pierde el foco (T84). */
function soltarCongelacion() {
  S.sobreLista = false;
  S.puntero = false;
  if (S.repintarPendiente) { repintarAlSoltar(); return; }
  if (S.resultadosPendientes && activo()) pintarResultados();
}

function alPunteroArriba() {
  if (!S.puntero) return;
  S.puntero = false;
  if (!S.repintarPendiente) return;
  // `pointerup` llega antes que `click`: si se repintara aquí, el botón pulsado
  // se sustituiría antes de que el click lo alcance. Se aplaza al siguiente
  // turno y se vuelve a comprobar que la vista siga abierta y que nadie haya
  // vuelto a pulsar (T75).
  setTimeout(repintarAlSoltar, 0);
}

/* Hace efectivo el repintado que se aplazó con el puntero pulsado. La decisión
 * vive en la función pura `planAlSoltarPuntero`. El refresco de encargadas
 * (podar enlaces) solo va si lo pidió el sondeo global: si lo aplazó el sondeo
 * de búsqueda, envejecer aquí los enlaces los podaría de más. */
function repintarAlSoltar() {
  const plan = planAlSoltarPuntero(S);
  if (!plan || !activo()) return;
  S.repintarPendiente = false;
  S.sondeoPendiente = false;
  S.repintarFilas.clear();
  const sitio = zona('.sk-lite-res');
  if (!sitio) return;
  pintarResultados();
  // Las filas que esperaron a que se soltara el botón (carpeta desplegada) se
  // sustituyen ahora, una vez que el click ya no puede perderse (T84).
  for (const id of plan.filas) repintarFila(id);
  if (plan.conSondeo) refrescarEncargadas(sitio);
}

// ----------------------------------------------------------------- búsqueda

function programarSondeo() {
  clearTimeout(temporizador);
  const mio = turno;
  const generacion = S.generacion;
  temporizador = setTimeout(() => tickSondeo(mio, generacion), MS_SONDEO_BUSQUEDA);
}

const vigente = (mio, generacion) => mio === turno && generacion === S.generacion && activo();

async function tickSondeo(mio, generacion) {
  temporizador = null;
  if (!vigente(mio, generacion)) return;
  let respuesta;
  try {
    respuesta = await soulseekApi.busqueda(S.busquedaId);
  } catch (error) {
    if (!vigente(mio, generacion)) return;
    console.warn('soulseek-lite: the search poll failed', error);
    if (error.status === 404) {
      // El servidor ya no conoce la búsqueda (se reinició, p. ej. al desplegar):
      // se vuelve a lanzar una vez en vez de darla por terminada sin respuestas.
      if (!S.relanzada && S.busqueda && S.busqueda.estado === 'buscando') {
        S.relanzada = true;
        S.busquedaId = null;
        buscar(S.consulta);
        return;
      }
      S.error = error.message;
      S.busqueda = { ...S.busqueda, estado: 'terminada' };
      pintarEstado();
      pintarResultados();
      anunciarFin(S.busqueda);
      return;
    }
    programarSondeo();
    return;
  }
  // Respuesta vieja (de una búsqueda que ya no es la actual): se descarta.
  if (!vigente(mio, generacion)) return;
  S.relanzada = false;
  const estabaBuscando = S.busqueda && S.busqueda.estado === 'buscando';
  S.busqueda = respuesta;
  pintarEstado();
  pintarResultados();
  if (estabaBuscando && respuesta.estado !== 'buscando') anunciarFin(respuesta);
  if (respuesta.estado === 'buscando') programarSondeo();
}

/* La región viva anuncia solo el arranque y la línea final (K.3.1). */
function anunciarEstado(mensaje) {
  const region = zona('[data-sk-anuncio]');
  if (region) region.textContent = mensaje;
}

function anunciarFin(busqueda) {
  anunciarEstado(texto('soulseek.busca.terminada', { r: (busqueda && busqueda.respuestas) || 0, f: ((busqueda && busqueda.fuentes) || []).length }));
}

function olvidar(id) {
  Promise.resolve()
    .then(() => soulseekApi.olvidarBusqueda(id))
    .catch((error) => {
      console.warn('soulseek-lite: could not forget the search', error);
    });
}

async function buscar(consulta) {
  const q = consulta.trim();
  if (!q) return;
  S.sinConexion = bloqueaBusqueda(soulseekAhora().estado);
  if (S.sinConexion) {
    pintarEstado();
    return;
  }
  clearTimeout(temporizador);
  temporizador = null;
  if (S.busquedaId != null) olvidar(S.busquedaId);
  S.generacion += 1;
  const generacion = S.generacion;
  Object.assign(S, { consulta: q, busquedaId: null, error: '', busqueda: { estado: 'buscando', respuestas: 0, fuentes: [] } });
  S.abiertas.clear();
  S.contenidos.clear();
  S.encargadas.clear();
  S.enviando.clear();
  S.quitando.clear();
  S.filas = [];
  // Una búsqueda nueva rehace la lista: la congelación del puntero no vale (T84).
  S.sobreLista = false;
  pintarEstado();
  pintarResultados({ forzar: true });
  anunciarEstado(texto('soulseek.busca.empieza'));
  let id;
  try {
    ({ id } = await buscarSinColgarse({ consulta: q }, () => generacion === S.generacion));
  } catch (error) {
    if (generacion !== S.generacion) return;
    console.warn('soulseek-lite: could not start the search', error);
    // T57: el servidor dice que no hay conexión (estado desfasado): bloque «Sin conexión» con «Conectar».
    S.sinConexion = bloqueaBusqueda(soulseekAhora().estado);
    Object.assign(S, { busqueda: null, error: S.sinConexion ? '' : error.message });
    if (activo()) pintarEstado();
    return;
  }
  if (generacion !== S.generacion) { if (id != null) olvidar(id); return; }
  S.busquedaId = id;
  // Si se salió de la pestaña mientras tanto, el sondeo se reanuda al volver.
  if (activo()) programarSondeo();
}

// ------------------------------------------------------------------ acciones

function alEnviar(e) {
  if (!e.target.closest || !e.target.closest('.sk-lite-form')) return;
  e.preventDefault();
  const caja = contexto.sitio.querySelector('#sk-lite-q');
  if (caja) buscar(caja.value);
}

function alCambio(e) {
  const filtro = e.target.dataset ? e.target.dataset.filtro : null;
  if (!filtro) return;
  S.filtros = { ...S.filtros, [filtro]: e.target.type === 'checkbox' ? e.target.checked : e.target.value };
  // Cambiar un filtro rehace la lista: la congelación del puntero no vale (T84).
  S.sobreLista = false;
  pintarResultados({ forzar: true });
}

function alClic(e) {
  const marca = e.target.closest('[data-sk]');
  if (!marca) return;
  if (marca.dataset.sk === 'lite-nuevos') { aplicarResultadosPendientes(); return; }
  const fila = marca.closest('.sk-lite-fila');
  const id = fila ? fila.dataset.id : null;
  if (marca.dataset.sk === 'lite-abrir' && id) { alternarFicheros(id); return; }
  if (marca.dataset.sk === 'lite-descargar' && id) { alBotonDescarga(marca, id); return; }
  if (marca.dataset.sk === 'lite-quitar' && id) { alBotonQuitar(marca, id); return; }
  if (marca.dataset.sk === 'lite-bajar-uno' && id) { bajarPista(marca, id); return; }
  if (marca.dataset.sk === 'lite-reintentar' && id) { S.contenidos.delete(id); cargarCarpeta(id); return; }
  if (marca.dataset.sk === 'conectar') conectar();
}

/* Qué hace el botón de una fila al pulsarlo, según su fase (K.3.2). */
function alBotonDescarga(marca, id) {
  const fase = marca.dataset.fase;
  if (fase === 'conectando' || fase === 'encargando') {
    // El botón ya se ve ocupado (spinner y «Conectando/Encargando»); el clic no
    // se pierde en silencio (T84).
    console.debug('soulseek-lite: download ignored, the request is already on its way');
    return;
  }
  if (fase === 'error' || fase === 'cancelada') { reintentarDescarga(id); return; }
  if (fase === 'biblioteca' && marca.dataset.clave) { irA(`#/album/${marca.dataset.clave}`); return; }
  if (fase === 'reposo') { descargar(id); return; }
  if (fase === 'lista') { irA(RUTA_PROCESAR); return; }
  irA(RUTA_TRANSFERENCIAS);
}

/* Aplica ya los resultados que esperaban a que el puntero saliera de la lista
 * (T84): el usuario pulsó el aviso, así que se fuerzan y el aviso se va. El
 * aviso está fuera de la lista (encima), así que el puntero ya no la pisa. */
function aplicarResultadosPendientes() {
  console.debug('soulseek-lite: applied the pending search results');
  S.resultadosPendientes = false;
  S.sobreLista = false;
  pintarResultados({ forzar: true });
}

function irA(hash) {
  if (typeof location !== 'undefined') location.hash = hash;
}

/* Reemplaza las acciones de una fila en el sitio, sin tocar el resto y
 * devolviendo el foco al botón que lo tenía. */
function actualizarAccion(id) {
  const sitio = zona('.sk-lite-res');
  const li = sitio && sitio.querySelector(`.sk-lite-fila[data-id="${cssEscape(String(id))}"]`);
  const fila = filasActuales().find((f) => String(f.id) === String(id));
  if (!li || !fila) return;
  const foco = capturarFoco(contexto.sitio);
  escribirAccion(li, fila);
  restaurarFoco(contexto.sitio, foco);
}

/* Lleva el foco al compañero de una fila (tras un diálogo sin confirmar o un
 * DELETE fallido); si un sondeo repintó la fila mientras tanto, busca el botón
 * nuevo, que es el que ya no está ocupado. */
function enfocarQuitar(id, marca) {
  const sitio = zona('.sk-lite-res');
  const li = sitio && sitio.querySelector(`.sk-lite-fila[data-id="${cssEscape(String(id))}"]`);
  const boton = (li && li.querySelector('[data-sk="lite-quitar"]')) || marca;
  if (boton && boton.focus) boton.focus();
}

/* Lleva el foco al botón principal de una fila (tras cancelar o quitar). */
function enfocarPrincipal(id) {
  const sitio = zona('.sk-lite-res');
  const li = sitio && sitio.querySelector(`.sk-lite-fila[data-id="${cssEscape(String(id))}"]`);
  const boton = li && li.querySelector('[data-sk="lite-descargar"]');
  if (boton) boton.focus();
}

/* Reemplaza una fila entera en el sitio (al desplegar o al llegar el contenido
 * de la carpeta), devolviendo el foco al botón que lo tenía. Con un botón del
 * ratón pulsado no se sustituye: el contenido que llega espera a que se suelte,
 * no sea que se lleve por delante el clic (T84). */
function repintarFila(id) {
  if (S.puntero) { S.repintarFilas.add(id); S.repintarPendiente = true; return; }
  const sitio = zona('.sk-lite-res');
  const li = sitio && sitio.querySelector(`.sk-lite-fila[data-id="${cssEscape(String(id))}"]`);
  const fila = filasActuales().find((f) => String(f.id) === String(id));
  if (li && fila) {
    const foco = capturarFoco(contexto.sitio);
    li.outerHTML = htmlFila(fila);
    restaurarFoco(contexto.sitio, foco);
  } else {
    // Sin la fila no hay sustitución puntual: con el puntero encima de la lista
    // el repintado se aplaza (sin `forzar`) para no mover filas (T84).
    pintarResultados({ forzar: !S.sobreLista });
  }
}

function alternarFicheros(id) {
  if (S.abiertas.has(id)) {
    S.abiertas.delete(id);
    repintarFila(id);
    return;
  }
  S.abiertas.add(id);
  // La primera vez se pide al par el contenido entero de la carpeta (T49).
  if (!S.contenidos.has(id)) { cargarCarpeta(id); return; }
  repintarFila(id);
}

/* Pide al par la carpeta entera y la guarda para pintarla. Mientras llega,
 * estado «cargando»; si falla, las casadas de siempre y un aviso con
 * «Reintentar». La petición vive en soulseek-carpeta.js (T68). */
async function cargarCarpeta(id) {
  const fila = filasActuales().find((f) => String(f.id) === String(id));
  if (!fila) return;
  await cargarCarpetaPar(id, {
    usuario: fila.usuario, ruta: fila.ruta, contenidos: S.contenidos,
    repintar: repintarFila, vivo: activo, origen: 'soulseek-lite',
  });
}

/* Baja una sola pista de la carpeta (T49); el POST y el spinner viven en
 * soulseek-carpeta.js (T68). */
async function bajarPista(marca, id) {
  await bajarPistaSuelta(marca, S.busquedaId, id, 'soulseek-lite');
}

/* Por qué un clic en «Descargar carpeta» no arranca el POST (T84): sin búsqueda
 * activa, con uno ya en vuelo o con la carpeta ya encargada. Null si sigue. */
export function motivoDescargaDescartada({ busqueda, enviando, encargadas, id }) {
  if (busqueda == null) return 'sinBusqueda';
  if (enviando && enviando.has(id)) return 'enviando';
  if (encargadas && encargadas.has(id)) return 'encargada';
  return null;
}

const MOTIVO_DESCARGA = {
  sinBusqueda: 'no active search',
  enviando: 'the download is already on its way',
  encargada: 'the folder is already queued',
};

async function descargar(id) {
  const busqueda = S.busquedaId;
  const motivo = motivoDescargaDescartada({ busqueda, enviando: S.enviando, encargadas: S.encargadas, id });
  if (motivo) {
    // Si no hay búsqueda viva el botón no lo delata: se avisa además de dejarlo
    // en consola. Con el POST en vuelo o la carpeta encargada ya se ve ocupado.
    console.debug('soulseek-lite: download ignored, ' + MOTIVO_DESCARGA[motivo]);
    if (motivo === 'sinBusqueda') toast(texto('soulseek.lite.sinBusqueda'), { error: true });
    return;
  }
  S.enviando.set(id, faseEnvio(soulseekAhora().estado));
  actualizarAccion(id);
  try {
    const trabajo = await soulseekApi.crearTrabajo({ busqueda, fuente: id, suelto: true });
    if (busqueda === S.busquedaId) S.encargadas.set(id, { id: trabajo.id, visto: false });
    toast(texto('soulseek.lite.anadido'));
  } catch (error) {
    console.warn('soulseek-lite: could not queue the folder', error);
    toast(error.message, { error: true });
  }
  S.enviando.delete(id);
  if (activo()) actualizarAccion(id);
  refrescarSoulseek();
}

/* Reintenta el trabajo de una fila fallida o cancelada (K.3.2). */
async function reintentarDescarga(id) {
  const trabajo = trabajoDe(id);
  if (!trabajo) {
    console.debug('soulseek-lite: retry ignored, the download is no longer known');
    return;
  }
  if (S.enviando.has(id)) {
    console.debug('soulseek-lite: retry ignored, the request is already on its way');
    return;
  }
  S.enviando.set(id, faseEnvio(soulseekAhora().estado));
  actualizarAccion(id);
  try {
    await soulseekApi.reintentar(trabajo.id);
  } catch (error) {
    console.warn('soulseek-lite: could not retry the folder', error);
    toast(error.message, { error: true });
  }
  // Refresca antes de soltar «enviando»: así el botón no parpadea «Falló» con
  // la foto vieja entre el reintento y el sondeo.
  await refrescarSoulseek();
  S.enviando.delete(id);
  if (activo()) actualizarAccion(id);
}

/* El compañero: cancela y borra una descarga en marcha, con confirmación porque
 * tira lo ya bajado, o quita un trabajo fallido o cancelado sin preguntar (como
 * «Quitar de la lista» del panel). En las dos ramas pinta el spinner
 * (S.quitando) y, si no se hace, devuelve el foco a la X. Al salir bien se olvida
 * el enlace de la fila y el foco pasa al botón principal. */
async function alBotonQuitar(marca, id) {
  const trabajo = trabajoDe(id);
  if (!trabajo) { if (activo()) actualizarAccion(id); return; }
  if (S.quitando.has(id)) {
    // El compañero ya se ve ocupado (spinner); el clic no se pierde en silencio.
    console.debug('soulseek-lite: removal ignored, the request is already on its way');
    return;
  }
  const cancelar = marca.dataset.accion === 'cancelar';
  S.quitando.add(id);
  actualizarAccion(id);
  if (cancelar) {
    const cancelado = await cancelarConConfirmacion(trabajo);
    S.quitando.delete(id);
    if (!cancelado) {
      if (activo()) actualizarAccion(id);
      enfocarQuitar(id, marca);
      return;
    }
    S.encargadas.delete(id);
    if (!activo()) return;
    actualizarAccion(id);
    enfocarPrincipal(id);
    return;
  }
  try {
    await soulseekApi.quitarTrabajo(trabajo.id);
  } catch (error) {
    console.warn('soulseek-lite: could not remove the download', error);
    toast(error.message, { error: true });
    S.quitando.delete(id);
    if (activo()) actualizarAccion(id);
    enfocarQuitar(id, marca);
    return;
  }
  S.quitando.delete(id);
  S.encargadas.delete(id);
  if (!activo()) return;
  actualizarAccion(id);
  enfocarPrincipal(id);
}
