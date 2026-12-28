/* La vista `#/radio`: las emisoras en tarjetas agrupadas por carpeta, el orden por
 * arrastre y con Alt+flechas, el menú ⋯ de cada emisora, la cabecera de
 * acciones, el vacío y la estantería «Tus radios» del Inicio.
 *
 * `verRadio(pintar)` recibe el pintor de main.js y pinta SIEMPRE el HTML
 * completo con los datos dentro —como `verPlaylist`—, así que nunca espera al
 * DOM de la transición. La lista se guarda en el estado del módulo y en una
 * copia del dispositivo para pintarla al momento la próxima vez; el motor la
 * recibe por `radio.lista` para siguiente/anterior y las teclas 1–9.
 *
 * Los diálogos (Buscar, Añadir/Editar, Importar) no viven aquí: se llaman por
 * los puntos de radio-dialogos.js, que implementa la pieza 2.
 *
 * El arrastre es propio, no el de arrastre.js: aquel reordena filas verticales
 * de `.pista` y saca tarjetas a una barra lateral, y una rejilla de radio se
 * ordena en dos ejes y cambia de carpeta al soltar sobre su cabecera.
 */

import { esc, fmtNum } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { toast, openMenu, confirmModal, promptModal } from './ui.js';
import { radioApi, urlLogo, urlExportar } from './radio-api.js';
import { monogramaHtml } from './radio-monograma.js';
import { radio, ponerEmisora, alternar, salirDeRadio } from './engine.js';
import { on } from './store.js';
import { ajustesAhora } from './config.js';
import { contarColumnas } from './maquetacion.js';
import { abrirBuscar, abrirEditar, importar as abrirImportar } from './radio-dialogos.js';
import { menuLogo } from './radio-logo.js';
import { hashActual, href } from './direccion.js';

// Plegado de carpetas, en el almacén del dispositivo. El nombre de una carpeta
// sin carpeta es la cadena vacía.
const PLEGADAS = 'gb-radio-plegadas';

// Copia de la última lista, para pintarla al momento al volver a la vista.
const CACHE_LISTA = 'gb-radio-lista';

// Una URL renovada deja de anunciarse a los 7 días.
const DIAS_RENOVADA = 7;
const MS_DIA = 24 * 60 * 60 * 1000;

// --- estado del módulo -----------------------------------------------------

let emisoras = [];       // lista plana tal cual la manda el servidor
let carpetas = [];       // orden de las carpetas
let cargada = false;     // ¿la lista vino del servidor en esta sesión?
let plegadas = leerPlegadas();

// Cada entrada a `#/radio` sube la generación; una respuesta vieja nunca pinta
// sobre una nueva (entrar, salir y volver rápido).
let generacion = 0;

// --- funciones puras (se prueban en herramientas/pruebas.js) ----------------

/* `paisPorDefecto` se define en radio-monograma (módulo puro) y se reexporta
 * aquí por compatibilidad: la usaba la vista y ahora también el diálogo, sin
 * que este tenga que importar la vista. */
export { paisPorDefecto } from './radio-monograma.js';

/* Agrupa las emisoras por carpeta: carpetas en el orden de `carpetas`, cada
 * una con sus emisoras en el orden de la lista, y «Sin carpeta» al final (con
 * `nombre` null). Las carpetas vacías no salen. */
export function agruparPorCarpetas(lista, nombres = []) {
  const todas = Array.isArray(lista) ? lista : [];
  const declaradas = new Set(Array.isArray(nombres) ? nombres : []);
  const grupos = [];
  for (const nombre of declaradas) {
    const enCarpeta = todas.filter((e) => (e.carpeta || '') === nombre);
    if (enCarpeta.length) grupos.push({ nombre, emisoras: enCarpeta });
  }
  const sueltas = todas.filter((e) => !e.carpeta || !declaradas.has(e.carpeta));
  if (sueltas.length) grupos.push({ nombre: null, emisoras: sueltas });
  return grupos;
}

/* Lista nueva tras soltar `id` en `carpetaDestino`, delante de `antesDe` (id)
 * o al final de esa carpeta si `antesDe` es null. No muta la original. */
export function ordenTrasSoltar(lista, id, carpetaDestino, antesDe = null) {
  const nueva = (Array.isArray(lista) ? lista : []).map((e) => ({ ...e }));
  const i = nueva.findIndex((e) => String(e.id) === String(id));
  if (i === -1) return nueva;
  const [movida] = nueva.splice(i, 1);
  const destino = carpetaDestino || '';
  movida.carpeta = destino;
  if (antesDe != null) {
    const j = nueva.findIndex((e) => String(e.id) === String(antesDe));
    if (j !== -1) { nueva.splice(j, 0, movida); return nueva; }
  }
  let ultimo = -1;
  nueva.forEach((e, k) => { if ((e.carpeta || '') === destino) ultimo = k; });
  nueva.splice(ultimo === -1 ? nueva.length : ultimo + 1, 0, movida);
  return nueva;
}

/* ¿La URL de la emisora se renovó hace menos de 7 días? El servidor manda
 * `renovada` en segundos Unix (emisoras.Emisora: «unix s en que se renovó sola
 * la URL»), así que se pasa a milisegundos antes de comparar. */
export function esRenovada(emisora, ahora = Date.now()) {
  const t = Number(emisora && emisora.renovada) || 0;
  return t > 0 && ahora - t * 1000 < DIAS_RENOVADA * MS_DIA;
}

/* ¿Son la misma lista? Se comparan por su JSON: decide si hace falta repintar
 * cuando el servidor devuelve lo mismo que ya estaba en pantalla. */
function mismaLista(a, b) {
  return JSON.stringify([a && a.emisoras, a && a.carpetas])
    === JSON.stringify([b && b.emisoras, b && b.carpetas]);
}

/* Decide qué pintar al entrar y al recibir la respuesta o un fallo. `cache` es
 * la última lista conocida (el estado del módulo o la copia del dispositivo).
 *
 * Devuelve `pintar` ('lista', 'cargando' o 'error'), las `emisoras`/`carpetas`
 * que tocan, `repintar` (solo si lo nuevo difiere de lo ya pintado) y
 * `avisoError` (había caché y falló la red: se conserva la lista y se avisa). */
export function decidirLista({ cache = null, respuesta = null, error = null } = {}) {
  if (respuesta) {
    const nuevas = {
      emisoras: Array.isArray(respuesta.emisoras) ? respuesta.emisoras : [],
      carpetas: Array.isArray(respuesta.carpetas) ? respuesta.carpetas : [],
    };
    return {
      pintar: 'lista',
      ...nuevas,
      repintar: !cache || !mismaLista(cache, nuevas),
      avisoError: false,
    };
  }
  if (error) {
    if (cache) {
      return {
        pintar: 'lista',
        emisoras: cache.emisoras,
        carpetas: cache.carpetas,
        repintar: false,
        avisoError: true,
      };
    }
    return { pintar: 'error', emisoras: [], carpetas: [], repintar: true, avisoError: false };
  }
  if (cache) {
    return {
      pintar: 'lista',
      emisoras: cache.emisoras,
      carpetas: cache.carpetas,
      repintar: true,
      avisoError: false,
    };
  }
  return { pintar: 'cargando', emisoras: [], carpetas: [], repintar: false, avisoError: false };
}

/* El subtítulo de la tarjeta: país, códec (en mayúsculas, como el diseño) y
 * bitrate, saltando lo que falte. */
function subtitulo(e) {
  return [e.pais, e.codec ? String(e.codec).toUpperCase() : '', e.bitrate ? String(e.bitrate) : ''].filter(Boolean).join(' · ');
}

/* Las barras de la tarjeta que suena, con el estado de pausa. Se reutilizan al
 * pintar una tarjeta y al marcar/desmarcar la que suena sin reconstruirla. */
function barrasHtml(pausada) {
  return `<span class="tarjeta-barras${pausada ? ' pausada' : ''}" aria-hidden="true"><i></i><i></i><i></i></span>`;
}

/* HTML de una tarjeta de emisora. `tecla` (1–9) sale solo en las nueve
 * primeras; `sonando` pinta las barras y el icono de pausa; `enEstante` deja la
 * tarjeta sin el pie del menú ni la insignia de URL renovada. */
export function tarjetaHtml(emisora, {
  tecla = null, sonando = false, pausada = false, ahora = Date.now(), enEstante = false,
} = {}) {
  const e = emisora || {};
  const nombre = e.nombre || '';
  const id = String(e.id ?? '');
  const url = urlLogo(e);
  const arte = url
    ? `<img class="radio-logo" data-nombre="${esc(nombre)}" src="${esc(url)}" alt="" loading="lazy" decoding="async">`
    : monogramaHtml(nombre);
  const barras = sonando ? barrasHtml(pausada) : '';
  const teclaHtml = tecla ? `<span class="radio-tecla" aria-hidden="true">${esc(tecla)}</span>` : '';
  const insignias = [];
  if (e.caida) insignias.push(`<span class="radio-insignia caida">${esc(texto('radio.insigniaCaida'))}</span>`);
  if (!enEstante && esRenovada(e, ahora)) {
    insignias.push(`<span class="radio-insignia renovada" title="${esc(e.urlAnterior || '')}">${esc(texto('radio.insigniaRenovada'))}</span>`);
  }
  const insigniasHtml = insignias.length ? `<span class="radio-insignias">${insignias.join('')}</span>` : '';
  const descrito = !enEstante && id ? ` aria-describedby="rt-s-${esc(id)}"` : '';
  const tocar = `<button class="radio-tocar" type="button"${tecla ? ` aria-keyshortcuts="${esc(tecla)}"` : ''} aria-label="${esc(texto('radio.escuchar', { nombre }))}"${descrito}><div class="tarjeta-arte">${arte}${barras}${teclaHtml}${insigniasHtml}<span class="tarjeta-play" aria-hidden="true">${sonando ? I.pause : I.play}</span></div></button>`;
  const pie = enEstante
    ? `<div class="radio-pie"><div class="radio-pie-txt"><div class="tarjeta-t">${esc(nombre)}</div></div></div>`
    : `<div class="radio-pie"><div class="radio-pie-txt"><div class="tarjeta-t">${esc(nombre)}</div><div class="tarjeta-s num" id="rt-s-${esc(id)}">${esc(subtitulo(e))}</div></div><button class="radio-mas" type="button" aria-haspopup="menu" aria-label="${esc(texto('radio.masOpciones', { nombre }))}" data-radio-mas="${esc(id)}">${I.puntos}</button></div>`;
  const clases = ['tarjeta', 'radio-tarjeta'];
  if (sonando) clases.push('suena');
  if (e.caida) clases.push('caida');
  return `<div class="${clases.join(' ')}" role="listitem" data-id="${esc(id)}">${tocar}${pie}</div>`;
}

// --- plegado de carpetas ----------------------------------------------------

function leerPlegadas() {
  try {
    const bruto = localStorage.getItem(PLEGADAS);
    const lista = bruto ? JSON.parse(bruto) : [];
    return new Set(Array.isArray(lista) ? lista.map(String) : []);
  } catch { return new Set(); }
}

function guardarPlegadas() {
  try { localStorage.setItem(PLEGADAS, JSON.stringify([...plegadas])); } catch { }
}

/* La copia del dispositivo, para pintar al momento y para que otras vistas del
 * módulo (radio-memoria) resuelvan el logo de una emisora sin la lista del
 * servidor. Se exporta. */
export function leerCacheRadio() {
  try {
    const bruto = localStorage.getItem(CACHE_LISTA);
    if (!bruto) return null;
    const datos = JSON.parse(bruto);
    return {
      emisoras: Array.isArray(datos && datos.emisoras) ? datos.emisoras : [],
      carpetas: Array.isArray(datos && datos.carpetas) ? datos.carpetas : [],
    };
  } catch { return null; }
}

function guardarCacheRadio(datos) {
  try {
    localStorage.setItem(CACHE_LISTA, JSON.stringify({ emisoras: datos.emisoras, carpetas: datos.carpetas }));
  } catch { }
}

// --- pintado ----------------------------------------------------------------

function cargandoRadio() {
  return `<div class="cargando"><span class="giro"></span><span>${esc(texto('radio.cargando'))}</span></div>`;
}

function vacioRadio() {
  return `<div class="nada">${I.radio}<div>${esc(texto('radio.vacio'))}</div>`
    + `<p>${esc(texto('radio.vacioAyuda'))}</p>`
    + `<div class="radio-vacio-acciones"><button class="btn primary" data-radio="buscar">${esc(texto('radio.buscar'))}</button>`
    + ` <button class="btn" data-radio="url">${esc(texto('radio.anadirUrl'))}</button></div></div>`;
}

function errorRadio(err) {
  return `<div class="nada">${I.radio}<div>${esc(texto('radio.errorCarga', { error: err.message }))}</div>`
    + `<button class="btn" data-radio="reintentar">${esc(texto('radio.reintentar'))}</button></div>`;
}

function esLaQueSuena(e) {
  return !!(radio.activa && radio.emisora && String(radio.emisora.id) === String(e.id));
}

function porId(id) {
  return emisoras.find((e) => String(e.id) === String(id)) || null;
}

function metaTexto(lista, nombres) {
  const nCarpetas = agruparPorCarpetas(lista, nombres).filter((g) => g.nombre != null).length;
  return texto('radio.resumen', { emisoras: fmtNum(lista.length), carpetas: fmtNum(nCarpetas) });
}

function pintarMeta() {
  const meta = document.getElementById('radio-meta');
  if (!meta) return;
  meta.textContent = metaTexto(emisoras, carpetas);
}

/* Las teclas 1–9, por el mismo orden que la lista global que usa `tocarTecla`:
 * así la insignia de una tarjeta dice la tecla que de verdad la pone. Devuelve
 * un Map id → tecla. */
function teclasDe(lista) {
  const teclas = new Map();
  lista.slice(0, 9).forEach((e, i) => teclas.set(String(e.id), i + 1));
  return teclas;
}

function grupoHtml(g, teclas, soloSueltas) {
  const clave = g.nombre == null ? '' : g.nombre;
  const abierta = !plegadas.has(clave);
  const tarjetas = g.emisoras.map((e) => tarjetaHtml(e, {
    tecla: teclas.get(String(e.id)) || null,
    sonando: esLaQueSuena(e),
    pausada: radio.activa && !radio.sonando,
  })).join('');
  const rejilla = `<div class="rejilla radio-rejilla" role="list" data-carpeta="${esc(clave)}">${tarjetas}</div>`;
  if (soloSueltas) return rejilla;
  const etiqueta = g.nombre == null ? texto('radio.sinCarpeta') : g.nombre;
  const mas = g.nombre == null ? ''
    : `<button class="radio-carpeta-mas" type="button" data-radio-renombrar="${esc(g.nombre)}" aria-label="${esc(texto('radio.renombrarCarpeta'))}">${I.puntos}</button>`;
  return `<details class="radio-carpeta"${abierta ? ' open' : ''} data-carpeta="${esc(clave)}">
  <summary class="radio-carpeta-cab">
    <span class="radio-carpeta-flecha">${I.chevD}</span>
    <h2 class="seccion-h2">${esc(etiqueta)}</h2>
    <span class="num radio-carpeta-n">${fmtNum(g.emisoras.length)}</span>
    ${mas}
  </summary>
  ${rejilla}
</details>`;
}

/* El cuerpo de la vista (lo que va dentro de `#radio-cuerpo`) según un estado:
 * `null` → cargando, `{error}` → error con reintento, `{emisoras,carpetas}` →
 * la lista. Es puro respecto al DOM y lo usan tanto el pintado inicial de
 * `verRadio` como los repintados internos. */
function cuerpoRadio(estado) {
  if (!estado) return cargandoRadio();
  if (estado.error) return errorRadio(estado.error);
  const lista = Array.isArray(estado.emisoras) ? estado.emisoras : [];
  if (!lista.length) return vacioRadio();
  const nombres = Array.isArray(estado.carpetas) ? estado.carpetas : [];
  const grupos = agruparPorCarpetas(lista, nombres);
  const soloSueltas = grupos.length === 1 && grupos[0].nombre == null;
  const teclas = teclasDe(lista);
  return grupos.map((g) => grupoHtml(g, teclas, soloSueltas)).join('');
}

// Repintado interno (mover, quitar, recargar): escribe en el `#radio-cuerpo`
// que ya está en el documento, porque estas acciones son posteriores al pintado.
function pintarLista() {
  const cuerpo = document.getElementById('radio-cuerpo');
  if (!cuerpo) return;
  pintarMeta();
  cuerpo.innerHTML = cuerpoRadio({ emisoras, carpetas });
}

// --- carga ------------------------------------------------------------------

async function pedirLista() {
  const datos = await radioApi.lista();
  return {
    emisoras: Array.isArray(datos && datos.emisoras) ? datos.emisoras : (Array.isArray(datos) ? datos : []),
    carpetas: Array.isArray(datos && datos.carpetas) ? datos.carpetas : [],
  };
}

/* Aplica una lista al estado del módulo. Mantiene SIEMPRE sincronizados
 * `radio.lista` (motor) y la copia del dispositivo; `cargada` solo se pone
 * cuando la lista viene del servidor —una caché no confirma nada—. */
function aplicarLista(datos, { servidor = false } = {}) {
  emisoras = Array.isArray(datos && datos.emisoras) ? datos.emisoras : [];
  carpetas = Array.isArray(datos && datos.carpetas) ? datos.carpetas : [];
  radio.lista = emisoras;                // para siguiente/anterior y las teclas 1–9
  guardarCacheRadio({ emisoras, carpetas });
  if (servidor) cargada = true;
}

async function cargarLista() {
  const datos = await pedirLista();
  aplicarLista(datos, { servidor: true });
  return datos;
}

/* La caché que se pinta al entrar: el estado del módulo si ya se cargó del
 * servidor en esta sesión y, si no, la copia del dispositivo. */
function cacheDeRadio() {
  if (cargada) return { emisoras, carpetas };
  return leerCacheRadio();
}

/* Entra en `#/radio`. Recibe el pintor de main.js y pinta siempre el HTML
 * entero (como `verPlaylist`): primero con la caché si la hay, y cuando llega
 * la respuesta del servidor repinta SOLO si cambió. Una respuesta que llegue
 * cuando ya se ha salido —o cuando otra entrada ha subido la generación— no
 * pinta nada. */
export async function verRadio(pintar) {
  const token = ++generacion;
  const cache = cacheDeRadio();
  const inicial = decidirLista({ cache });
  if (inicial.pintar === 'cargando') {
    pintar(vistaRadio(null));
  } else {
    /* Con caché se pinta ya, y se deja también en el estado del módulo: si la
     * red falla, las tarjetas siguen respondiendo (el motor y `porId` la usan). */
    aplicarLista({ emisoras: inicial.emisoras, carpetas: inicial.carpetas });
    pintar(vistaRadio({ emisoras: inicial.emisoras, carpetas: inicial.carpetas }));
  }

  let respuesta = null;
  let error = null;
  try { respuesta = await pedirLista(); } catch (err) { error = err; }
  if (token !== generacion || !enRadio()) return;

  const plan = decidirLista({ cache, respuesta, error });
  if (plan.avisoError) toast(texto('radio.avisoRefresco'), { error: true });
  if (respuesta) aplicarLista(plan, { servidor: true });
  if (plan.pintar === 'error') { pintar(vistaRadio({ error })); return; }
  if (plan.repintar) pintar(vistaRadio({ emisoras, carpetas }));
}

/* Vuelve a pedir la lista al servidor y repinta. La exporta para que los
 * diálogos de radio-dialogos.js la llamen tras cada cambio. Si falla, avisa con
 * un toast (salvo que quien la llama ya haya avisado: `silencioso`). */
export async function recargarYPintar({ silencioso = false } = {}) {
  try {
    await cargarLista();
  } catch (err) {
    if (!silencioso) toast(texto('radio.errorCarga', { error: err.message }), { error: true });
    return;
  }
  pintarLista();
}

/* Tras cambiar el logo: recarga la lista, repinta Radio si está delante y
 * vuelve a pintar entero el estante «Tus radios» si está en el documento.
 * Desde el Inicio no hay `#radio-cuerpo`, y desde Radio no hay estante; cada
 * guarda deja el otro intacto. El foco no se pierde al rehacer las tarjetas:
 * `devolverFoco` de radio-logo.js busca la tarjeta después de `await
 * alCambiar`. */
async function recargarLogoYEstante() {
  await recargarYPintar();
  if (document.getElementById('radio-estante-seccion')) montarEstanteriaRadio();
}

/* El botón «Reintentar» del estado de error: vuelve a pedir la lista y, si va,
 * repinta el `#radio-cuerpo` que ya está en el documento; si vuelve a fallar,
 * deja el error. */
async function reintentarRadio() {
  try {
    await cargarLista();
    pintarLista();
  } catch (err) {
    const cuerpo = document.getElementById('radio-cuerpo');
    if (cuerpo) cuerpo.innerHTML = errorRadio(err);
  }
}

// --- acciones ---------------------------------------------------------------

function tocarEmisora(em) {
  if (radio.activa && radio.emisora && String(radio.emisora.id) === String(em.id)) { alternar(); return; }
  ponerEmisora(em, emisoras);
}

/* Una carpeta sin emisoras no se pinta ni tiene sentido guardarla: se quita de
 * la lista de carpetas al ordenar. */
function podarCarpetas() {
  const usadas = new Set(emisoras.map((e) => e.carpeta || '').filter(Boolean));
  carpetas = carpetas.filter((c) => usadas.has(c));
}

async function mover(em, destino, antesDe) {
  const cambiaCarpeta = (em.carpeta || '') !== (destino || '');
  emisoras = ordenTrasSoltar(emisoras, em.id, destino, antesDe);
  if (destino && !carpetas.includes(destino)) carpetas = [...carpetas, destino];
  podarCarpetas();
  aplicarLista({ emisoras, carpetas });     // caché y motor al día con el cambio optimista
  pintarLista();
  try {
    // `ordenar` solo guarda la lista y las carpetas: cambiar de carpeta una
    // emisora hay que mandarlo aparte, con `cambiar`.
    if (cambiaCarpeta) await radioApi.cambiar(em.id, { carpeta: destino || '' });
    await radioApi.ordenar(emisoras.map((x) => x.id), carpetas);
  } catch (err) {
    toast(texto('radio.errorOrdenar', { error: err.message }), { error: true });
    await recargarYPintar({ silencioso: true });
  }
}

async function quitarEmisora(em) {
  const ok = await confirmModal({
    title: texto('radio.quitar'),
    message: texto('radio.confirmarQuitar', { nombre: em.nombre || '' }),
    okLabel: texto('radio.quitar'),
    danger: true,
  });
  if (!ok) return;
  try {
    await radioApi.quitar(em.id);
    if (radio.activa && radio.emisora && String(radio.emisora.id) === String(em.id)) salirDeRadio();
    toast(texto('radio.avisoQuitada', { nombre: em.nombre || '' }));
    await recargarYPintar();
  } catch (err) {
    toast(texto('radio.errorQuitar', { error: err.message }), { error: true });
  }
}

async function renombrarCarpeta(vieja) {
  const nueva = await promptModal({
    title: texto('radio.renombrarCarpeta'),
    label: texto('radio.campoCarpeta'),
    value: vieja,
  });
  const destino = (nueva || '').trim();
  if (!destino || destino === vieja) return;
  try {
    await radioApi.renombrarCarpeta(vieja, destino);
    // El plegado guarda el nombre de la carpeta: al renombrarla, la clave migra
    // (y solo se reescribe el almacén si de verdad cambió).
    if (plegadas.has(vieja)) {
      plegadas.delete(vieja);
      plegadas.add(destino);
      guardarPlegadas();
    }
    await recargarYPintar();
  } catch (err) {
    toast(texto('radio.errorCarpeta', { error: err.message }), { error: true });
  }
}

async function nuevaCarpeta(em) {
  const nombre = await promptModal({ title: texto('radio.nuevaCarpeta'), label: texto('radio.campoCarpeta') });
  const destino = (nombre || '').trim();
  if (!destino) return;
  if (!carpetas.includes(destino)) carpetas = [...carpetas, destino];
  mover(em, destino, null);
}

/* Descarga el fichero exportado. No vale un `<a href>`: si el servidor responde
 * con error, el navegador guardaría igualmente la página de error. Se pide por
 * fetch, se comprueba la respuesta y solo entonces se descarga el blob. */
async function descargar(formato) {
  let res;
  try {
    res = await fetch(urlExportar(formato), { headers: { 'X-GB': '1' } });
  } catch (err) {
    toast(texto('radio.errorExportar', { error: err.message }), { error: true });
    return;
  }
  if (!res.ok) {
    toast(texto('radio.errorExportar', { error: texto('api.error', { codigo: res.status }) }), { error: true });
    return;
  }
  const blob = await res.blob();
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `lauds-radio.${formato}`;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

function menuExportar(btn) {
  const r = btn.getBoundingClientRect();
  openMenu([
    { label: texto('radio.exportarM3u'), icon: 'descargar', action: () => descargar('m3u') },
    { label: texto('radio.exportarPls'), icon: 'descargar', action: () => descargar('pls') },
    { label: texto('radio.exportarOpml'), icon: 'descargar', action: () => descargar('opml') },
  ], r.left, r.bottom + 6);
}

function menuCarpetas(em, r) {
  const actual = em.carpeta || '';
  const items = carpetas.map((c) => ({
    label: c + (c === actual ? ' ✓' : ''),
    icon: 'carpeta',
    action: () => mover(em, c, null),
  }));
  items.push({ label: texto('radio.sinCarpeta'), icon: 'carpeta', action: () => mover(em, '', null) });
  items.push({ sep: true });
  items.push({ label: texto('radio.nuevaCarpeta'), icon: 'carpeta', action: () => nuevaCarpeta(em) });
  openMenu(items, r.left, r.bottom + 4);
}

function menuEmisora(mas) {
  const em = porId(mas.dataset.radioMas);
  if (!em) return;
  const r = mas.getBoundingClientRect();
  openMenu([
    { label: texto('radio.editar'), icon: 'lapiz', action: () => abrirEditar(em, { carpetas, alRecargar: recargarYPintar }) },
    { label: texto('radio.moverCarpeta'), icon: 'carpeta', action: () => menuCarpetas(em, r) },
    // El móvil no tiene clic derecho: el mismo menú del logo, desde el ⋯.
    {
      label: texto('radio.cambiarLogo'),
      icon: 'imagen',
      action: () => {
        menuLogo(em, r.left, r.bottom + 4, { alCambiar: recargarLogoYEstante });
        enfocarPrimerMenu();
      },
    },
    { sep: true },
    { label: texto('radio.quitar'), icon: 'papelera', danger: true, action: () => quitarEmisora(em) },
  ], r.left, r.bottom + 4);
}

function manejarAccion(accion, btn) {
  // Los diálogos reciben el repintado de aquí y la lista de carpetas: así
  // radio-dialogos no necesita importar radio-vista (era un ciclo).
  if (accion === 'buscar') abrirBuscar({ alRecargar: recargarYPintar });
  else if (accion === 'url') abrirEditar(null, { carpetas, alRecargar: recargarYPintar });
  else if (accion === 'importar') abrirImportar({ alRecargar: recargarYPintar });
  else if (accion === 'exportar') menuExportar(btn);
  else if (accion === 'reintentar') reintentarRadio();
}

function alClic(e) {
  const accion = e.target.closest('[data-radio]');
  if (accion) { manejarAccion(accion.dataset.radio, accion); return; }
  const mas = e.target.closest('[data-radio-mas]');
  if (mas) { e.preventDefault(); menuEmisora(mas); return; }
  const renombrar = e.target.closest('[data-radio-renombrar]');
  if (renombrar) { e.preventDefault(); e.stopPropagation(); renombrarCarpeta(renombrar.dataset.radioRenombrar); return; }
  const tocar = e.target.closest('.radio-tocar');
  if (tocar) {
    const tarjeta = tocar.closest('.radio-tarjeta');
    const em = porId(tarjeta && tarjeta.dataset.id);
    if (em) tocarEmisora(em);
  }
}

// --- Alt+↑/↓: mover la emisora de carpeta con el teclado --------------------

function anunciar(em, grupo, pos) {
  const el = document.getElementById('radio-anuncio');
  if (!el) return;
  el.textContent = texto('radio.anuncioOrden', {
    nombre: em.nombre || '',
    pos: pos + 1,
    total: grupo.emisoras.length,
    carpeta: grupo.nombre == null ? texto('radio.sinCarpeta') : grupo.nombre,
  });
}

/* Alt+↑ / Alt+↓ cambian la emisora de carpeta (la anterior o la siguiente en
 * el orden de grupos). El orden dentro de la carpeta se cambia con el arrastre.
 * Alt+← / Alt+→ no se tocan: son el atrás/adelante del navegador. */
function moverConTeclado(em, dir) {
  const grupos = agruparPorCarpetas(emisoras, carpetas);
  const gi = grupos.findIndex((g) => g.emisoras.some((x) => String(x.id) === String(em.id)));
  if (gi === -1) return;
  const jg = dir === 'arriba' ? gi - 1 : gi + 1;
  if (jg < 0 || jg >= grupos.length) return;
  const destino = grupos[jg].nombre || '';
  // La posición que se anuncia es la real: al final de la carpeta de destino,
  // calculada sobre la lista ya movida.
  const nuevos = agruparPorCarpetas(ordenTrasSoltar(emisoras, em.id, destino, null), carpetas);
  const grupo = nuevos.find((g) => (g.nombre || '') === destino) || grupos[jg];
  const pos = grupo.emisoras.findIndex((x) => String(x.id) === String(em.id));
  anunciar(em, grupo, pos < 0 ? grupo.emisoras.length - 1 : pos);
  mover(em, destino, null);
}

/* ¿Qué emisora abre el menú del logo? La decisión es pura —la vista le pasa
 * lo que ha encontrado—: tiene que ser una emisora propia dentro de Radio o
 * del estante «Tus radios», no valer con el dedo y, si viene de teclado, ser
 * la tecla Menú (o Mayús+F10). */
export function emisoraMenuLogo({ emisora, enRadio = false, enEstante = false, pointerType, tecla = null } = {}) {
  if (!emisora || (!enRadio && !enEstante)) return null;
  if (tecla !== null && tecla !== 'menu') return null;
  if (pointerType === 'touch') return null;
  return emisora;
}

/* `openMenu` quita `visibility: hidden` en su propio rAF; este va después. */
function enfocarPrimerMenu() {
  requestAnimationFrame(() => {
    const primero = document.querySelector('#ctx-root .menu-item');
    if (primero) primero.focus();
  });
}

/* El clic derecho sobre la imagen de una emisora propia abre el menú del logo,
 * tanto en `#radio-cuerpo` como en el estante «Tus radios» del Inicio. Con el
 * dedo no se abre (el menú largo del móvil es otra cosa). */
function alMenuContextual(e) {
  const arte = e.target.closest && e.target.closest('.radio-tarjeta .tarjeta-arte');
  const tarjeta = arte && arte.closest('.radio-tarjeta');
  const em = emisoraMenuLogo({
    emisora: porId(tarjeta && tarjeta.dataset.id),
    enRadio: !!arte && !!arte.closest('#radio-cuerpo'),
    enEstante: !!arte && !!arte.closest('#radio-estante-seccion'),
    pointerType: e.pointerType,
  });
  if (!em) return;
  e.preventDefault();
  menuLogo(em, e.clientX, e.clientY, { alCambiar: recargarLogoYEstante });
}

function alTecla(e) {
  /* La tecla Menú (o Mayús+F10) sobre el botón de una tarjeta abre el mismo
   * menú, en la esquina inferior izquierda de la imagen. */
  if (e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10')) {
    const tocar = e.target.closest && e.target.closest('.radio-tocar');
    const tarjeta = tocar && tocar.closest('.radio-tarjeta');
    const em = emisoraMenuLogo({
      emisora: porId(tarjeta && tarjeta.dataset.id),
      enRadio: !!tocar && !!tocar.closest('#radio-cuerpo'),
      enEstante: !!tocar && !!tocar.closest('#radio-estante-seccion'),
      pointerType: e.pointerType,
      tecla: 'menu',
    });
    if (!em) return;
    e.preventDefault();
    const arte = tocar.querySelector('.tarjeta-arte');
    const r = (arte || tocar).getBoundingClientRect();
    menuLogo(em, r.left, r.bottom + 4, { alCambiar: recargarLogoYEstante });
    enfocarPrimerMenu();
    return;
  }
  if (!e.altKey || !hashActual().startsWith('#/radio')) return;
  const dir = { ArrowUp: 'arriba', ArrowDown: 'abajo' }[e.key];
  if (!dir) return;
  const tarjeta = e.target.closest && e.target.closest('.radio-tarjeta');
  if (!tarjeta) return;
  const em = porId(tarjeta.dataset.id);
  if (!em) return;
  e.preventDefault();
  moverConTeclado(em, dir);
}

// --- Arrastre de tarjetas para ordenar (y cambiar de carpeta) ---------------

/* Arrastrar con el ratón una tarjeta de `#radio-cuerpo` para reordenarla dentro
 * de su carpeta o llevarla a otra. Es propio, no el de arrastre.js: aquel
 * reordena filas verticales de `.pista`, y una rejilla de radio se ordena en
 * dos ejes y cambia de carpeta al soltar sobre otra. Se arranca desde toda la
 * tarjeta salvo su menú ⋯; el clic que no llega a arrastre sigue funcionando.
 * Mientras dura, la tarjeta de origen se atenúa, el `.drag-ghost` de la casa
 * sigue al puntero y un `.radio-hueco` marca el sitio donde caería. */
const UMBRAL_ARRASTRE = 5;
let arr = null;   // { em, tarjeta, x0, y0, puntero, activo, hueco, rejilla }

function alPunteroAbajo(e) {
  if (e.button !== 0 || e.pointerType === 'touch') return;
  if (!hashActual().startsWith('#/radio')) return;
  const tarjeta = e.target.closest('.radio-tarjeta[data-id]');
  if (!tarjeta || !tarjeta.closest('#radio-cuerpo')) return;
  if (e.target.closest('.radio-mas')) return;          // el menú tiene su gesto
  const em = porId(tarjeta.dataset.id);
  if (!em) return;
  arr = { em, tarjeta, x0: e.clientX, y0: e.clientY, puntero: e.pointerId, activo: false, hueco: null, rejilla: null };
}

function alPunteroMueve(e) {
  if (!arr || e.pointerId !== arr.puntero) return;
  if (!arr.activo && e.buttons === 0) { arr = null; return; }
  const dx = e.clientX - arr.x0;
  const dy = e.clientY - arr.y0;
  if (!arr.activo) {
    if (Math.hypot(dx, dy) < UMBRAL_ARRASTRE) return;
    arr.activo = true;
    arr.tarjeta.classList.add('arrastre-fuera');
    const fuente = arr.tarjeta.closest('.radio-rejilla');
    if (fuente) fuente.classList.add('ordenando');
    arr.hueco = document.createElement('div');
    arr.hueco.className = 'radio-hueco';
    pintarFantasma(arr.tarjeta, arr.em);
    try { arr.tarjeta.setPointerCapture(e.pointerId); } catch { }
  }
  moverFantasma(e);
  const rejilla = rejillaBajo(e.clientX, e.clientY) || arr.tarjeta.closest('.radio-rejilla');
  if (rejilla) colocarHueco(rejilla, e.clientX, e.clientY);
}

function alPunteroArriba(e) {
  if (!arr) return;
  if (e && e.pointerId != null && e.pointerId !== arr.puntero) return;
  const a = arr;
  arr = null;
  if (!a.activo) return;
  let destino = null;
  let antesDe = null;
  if (a.rejilla && a.hueco.parentElement === a.rejilla) {
    destino = a.rejilla.dataset.carpeta || '';
    const sig = a.hueco.nextElementSibling;
    antesDe = sig && sig.classList.contains('radio-tarjeta') ? sig.dataset.id : null;
  }
  limpiarArrastre(a);
  if (destino == null) return;
  // El hueco justo delante de la propia tarjeta quiere decir «donde ya estaba».
  if (antesDe != null && String(antesDe) === String(a.em.id)) return;
  mover(a.em, destino, antesDe);
}

function alArrastreTecla(e) {
  if (e.key !== 'Escape' || !arr || !arr.activo) return;
  const a = arr;
  arr = null;
  limpiarArrastre(a);
}

// La rejilla (`.radio-rejilla`) que hay bajo el puntero; también vale soltar
// sobre la cabecera de una carpeta plegada, que resuelve a su rejilla.
function rejillaBajo(x, y) {
  const el = document.elementFromPoint(x, y);
  if (!el) return null;
  const rej = el.closest('.radio-rejilla');
  if (rej && rej.closest('#radio-cuerpo')) return rej;
  const det = el.closest('.radio-carpeta');
  return (det && det.querySelector('.radio-rejilla')) || null;
}

// Coloca el hueco junto a la tarjeta más cercana (sin contar la de origen) y
// decide si va antes o después según el lado del puntero.
function colocarHueco(rejilla, x, y) {
  const tarjetas = [...rejilla.querySelectorAll('.radio-tarjeta')].filter((t) => t !== arr.tarjeta);
  let ref = null;
  let antes = true;
  let mejor = Infinity;
  for (const t of tarjetas) {
    const r = t.getBoundingClientRect();
    const cx = r.left + r.width / 2;
    const cy = r.top + r.height / 2;
    const d = (x - cx) ** 2 + (y - cy) ** 2;
    if (d < mejor) {
      mejor = d;
      ref = t;
      antes = (y < r.top + r.height / 2) || (Math.abs(y - cy) <= r.height / 2 && x < cx);
    }
  }
  if (ref) { if (antes) ref.before(arr.hueco); else ref.after(arr.hueco); }
  else rejilla.appendChild(arr.hueco);
  arr.rejilla = rejilla;
  marcarCarpetaDestino(rejilla);
}

function marcarCarpetaDestino(rejilla) {
  document.querySelectorAll('.radio-carpeta-cab.destino-arrastre')
    .forEach((el) => el.classList.remove('destino-arrastre'));
  const det = rejilla.closest('.radio-carpeta');
  if (det && (det.dataset.carpeta || '') !== (arr.em.carpeta || '')) {
    const cab = det.querySelector('.radio-carpeta-cab');
    if (cab) cab.classList.add('destino-arrastre');
  }
}

function limpiarArrastre(a) {
  a.tarjeta.classList.remove('arrastre-fuera');
  document.querySelectorAll('.radio-rejilla.ordenando').forEach((r) => r.classList.remove('ordenando'));
  document.querySelectorAll('.radio-carpeta-cab.destino-arrastre')
    .forEach((el) => el.classList.remove('destino-arrastre'));
  if (a.hueco) a.hueco.remove();
  ocultarFantasma();
  if (a.tarjeta.hasPointerCapture && a.tarjeta.hasPointerCapture(a.puntero)) {
    try { a.tarjeta.releasePointerCapture(a.puntero); } catch { }
  }
  // Sin esto, el clic que sigue al soltar pondría a sonar la emisora.
  const cont = document.getElementById('radio-cuerpo');
  if (cont) tragarClic(cont);
}

function tragarClic(cont) {
  const fn = (ev) => { ev.stopPropagation(); ev.preventDefault(); };
  cont.addEventListener('click', fn, { capture: true, once: true });
  setTimeout(() => cont.removeEventListener('click', fn, { capture: true }), 0);
}

function pintarFantasma(tarjeta, em) {
  const g = document.getElementById('drag-ghost');
  if (!g) return;
  g.innerHTML = '';
  const img = tarjeta.querySelector('.tarjeta-arte img.radio-logo');
  if (img && img.currentSrc) {
    const im = document.createElement('img');
    im.src = img.currentSrc;
    im.alt = '';
    g.appendChild(im);
  }
  const span = document.createElement('span');
  span.textContent = em.nombre || '';
  g.appendChild(span);
  g.hidden = false;
}

function moverFantasma(e) {
  const g = document.getElementById('drag-ghost');
  if (!g || g.hidden) return;
  g.style.left = e.clientX + 'px';
  g.style.top = e.clientY + 'px';
}

function ocultarFantasma() {
  const g = document.getElementById('drag-ghost');
  if (!g) return;
  g.hidden = true;
  g.innerHTML = '';
}

// --- montaje ----------------------------------------------------------------

function alPlegar(e) {
  const d = e.target;
  if (!d || !d.classList || !d.classList.contains('radio-carpeta')) return;
  const clave = d.dataset.carpeta || '';
  const estaba = plegadas.has(clave);
  const esta = !d.open;
  if (estaba === esta) return;             // nada cambió: no se reescribe el almacén
  if (esta) plegadas.add(clave); else plegadas.delete(clave);
  guardarPlegadas();
}

/* Si el logo de una tarjeta no carga, se cambia por el monograma en el sitio.
 * Va en captura porque los eventos `error` de una imagen no burbujean. Solo
 * actúa sobre las imágenes que traen `data-nombre` (las tarjetas de radio). */
function alErrorLogo(e) {
  const img = e.target;
  if (!img || img.tagName !== 'IMG' || !img.classList.contains('radio-logo')
    || !img.dataset || img.dataset.nombre === undefined) return;
  img.insertAdjacentHTML('beforebegin', monogramaHtml(img.dataset.nombre));
  img.remove();
}

/* Los oyentes van delegados en `#vista-in`, que no se repinta, y se enganchan
 * UNA vez al importar el módulo: así la estantería «Tus radios» del Inicio
 * responde sin haber entrado antes en Radio. Cada manejador comprueba dentro
 * que el evento trae un elemento de la radio o de la estantería. */
function engancharVista() {
  const vistaIn = document.getElementById('vista-in');
  if (!vistaIn) return;
  vistaIn.addEventListener('click', alClic);
  vistaIn.addEventListener('contextmenu', alMenuContextual);
  vistaIn.addEventListener('keydown', alTecla);
  vistaIn.addEventListener('toggle', alPlegar, true);
  vistaIn.addEventListener('error', alErrorLogo, true);
  vistaIn.addEventListener('pointerdown', alPunteroAbajo);
  // El final del arrastre se escucha en `document`: entre el `pointerdown` y el
  // umbral no hay captura de puntero, y soltar fuera de `#vista-in` no llegaría.
  document.addEventListener('pointermove', alPunteroMueve);
  document.addEventListener('pointerup', alPunteroArriba);
  document.addEventListener('pointercancel', alPunteroArriba);
  document.addEventListener('keydown', alArrastreTecla);
  on('pl-radio', actualizarTarjetasRadio);
}

/* La tarjeta que suena lleva barras y el estado de pausa: al cambiar el estado
 * de la radio se marcan SOLO las tarjetas afectadas, en la lista de Radio y en
 * la estantería del Inicio, sin reconstruirlas. */
function actualizarTarjetasRadio() {
  const idActiva = radio.activa && radio.emisora ? String(radio.emisora.id) : '';
  const pausada = !!(radio.activa && !radio.sonando);
  const contenedores = [
    document.getElementById('radio-cuerpo'),
    document.querySelector('.radio-estante'),
  ];
  for (const cont of contenedores) {
    if (!cont) continue;
    for (const tarjeta of cont.querySelectorAll('.radio-tarjeta[data-id]')) {
      const suya = !!idActiva && tarjeta.dataset.id === idActiva;
      tarjeta.classList.toggle('suena', suya);
      const arte = tarjeta.querySelector('.tarjeta-arte');
      if (!arte) continue;
      const play = arte.querySelector('.tarjeta-play');
      let barras = arte.querySelector('.tarjeta-barras');
      if (suya && !barras && play) {
        play.insertAdjacentHTML('beforebegin', barrasHtml(pausada));
        barras = arte.querySelector('.tarjeta-barras');
      } else if (!suya && barras) {
        barras.remove();
        barras = null;
      }
      if (barras) barras.classList.toggle('pausada', pausada);
      if (play) play.innerHTML = suya ? I.pause : I.play;
    }
  }
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', engancharVista, { once: true });
  } else {
    engancharVista();
  }
}

/* La vista entera según el estado: `null` → cargando, `{error}` → error con
 * reintento, `{emisoras,carpetas}` → la lista. main.js la pinta con `pintar`. */
export function vistaRadio(estado = null) {
  const accion = (dato, icono, clave) => `<button class="accion" data-radio="${dato}" title="${esc(texto(clave))}" aria-label="${esc(texto(clave))}">${icono}<span>${esc(texto(clave))}</span></button>`;
  const meta = estado && !estado.error && Array.isArray(estado.emisoras)
    ? metaTexto(estado.emisoras, estado.carpetas)
    : '';
  return `
  <div class="hero radio-hero">
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(texto('radio.rotulo'))}</span></div>
      <h1 class="hero-h1">${esc(texto('radio.titulo'))}</h1>
      <div class="hero-meta" id="radio-meta">${esc(meta)}</div>
    </div>
  </div>
  <div class="acciones radio-acciones">
    ${accion('buscar', I.buscar, 'radio.buscar')}
    ${accion('url', I.enlace, 'radio.anadirUrl')}
    ${accion('importar', I.subir, 'radio.importar')}
    <button class="accion" data-radio="exportar" title="${esc(texto('radio.exportar'))}" aria-label="${esc(texto('radio.exportar'))}" aria-haspopup="menu" aria-expanded="false">${I.descargar}<span>${esc(texto('radio.exportar'))}</span></button>
    <a class="accion" href="${href('#/radio/historial')}" title="${esc(texto('radio.historial'))}" aria-label="${esc(texto('radio.historial'))}">${I.reloj}<span>${esc(texto('radio.historial'))}</span></a>
    <a class="accion" href="${href('#/radio/deseos')}" title="${esc(texto('radio.deseos'))}" aria-label="${esc(texto('radio.deseos'))}">${I.marcador}<span>${esc(texto('radio.deseos'))}</span></a>
  </div>
  <div id="radio-cuerpo">${cuerpoRadio(estado)}</div>
  <div class="tecla-nombre" id="radio-anuncio" aria-live="polite"></div>`;
}

/* ¿Seguimos en la ruta `#/radio` (sin subruta)? Una respuesta que llegue tarde
 * solo pinta si esta vista sigue delante. */
function enRadio() {
  return hashActual() === '#/radio' || hashActual() === '#/radio/';
}

/* Tecla 1–9: pone la emisora n de la lista global. Si aún no hay lista —no se
 * ha entrado a `#/radio` en esta sesión—, se pide antes. */
export async function tocarTecla(n) {
  const i = Number(n) - 1;
  if (!(i >= 0 && i <= 8)) return;
  if (!emisoras.length) {
    try {
      await cargarLista();
    } catch (err) {
      toast(texto('radio.errorCarga', { error: err.message }), { error: true });
      return;
    }
  }
  const em = emisoras[i];
  if (em) ponerEmisora(em, emisoras);
}

// --- estantería «Tus radios» del Inicio -------------------------------------

/* Frames de reintento mientras la rejilla del Inicio no está: `pintar` la
 * escribe dentro de `startViewTransition`, que tarda varios fotogramas, y sin
 * este reintento el ancla `#armario` no existía al llegar. */
const REINTENTOS_ESTANTE = 60;

// Columnas que caben de verdad, o 0 si la rejilla todavía no se puede medir.
function columnasEstante() {
  const rej = document.getElementById('recientes') || document.getElementById('armario');
  if (!rej) return 0;
  return contarColumnas(getComputedStyle(rej).gridTemplateColumns);
}

function insertarEstante(hueco, n) {
  hueco.innerHTML = '';
  if (!emisoras.length) return;
  const columnas = n > 0 ? n : 6;
  const tarjetas = emisoras.slice(0, columnas).map((e, i) => tarjetaHtml(e, {
    tecla: i < 9 ? i + 1 : null,
    sonando: esLaQueSuena(e),
    pausada: radio.activa && !radio.sonando,
    enEstante: true,
  })).join('');
  hueco.innerHTML = `<section class="seccion" id="radio-estante-seccion">
    <div class="seccion-cab">
      <h2 class="seccion-h2" title="${esc(texto('inicio.arrastrar'))}">${esc(texto('radio.estanteria'))}</h2>
      <a class="ver-todo" href="${href('#/radio')}">${texto('vista.verTodo')}</a>
    </div>
    <div class="rejilla radio-estante" role="list" data-n="${columnas}">${tarjetas}</div>
  </section>`;
}

/* Pinta la estantería en el Inicio solo con el módulo encendido, la opción
 * «Tus radios en Inicio» puesta y al menos una emisora. Reintenta por frames
 * —como `pedirEstanterias`— hasta que el ancla y la rejilla existan y se puedan
 * medir; si la lista no está, pinta ya la caché y la completa con el servidor.
 * Un fallo de red no pinta nada (Inicio no enseña errores de un módulo). */
export function montarEstanteriaRadio(intentos = REINTENTOS_ESTANTE) {
  const hueco = document.getElementById('radio-estante-hueco');
  if (!hueco) return;
  const a = ajustesAhora();
  if (!a || !a.radioActivo || !a.radioEnInicio) { hueco.innerHTML = ''; return; }
  const armario = document.getElementById('armario');
  const n = columnasEstante();
  if (!armario || !n) {
    if (intentos > 0) requestAnimationFrame(() => montarEstanteriaRadio(intentos - 1));
    return;
  }
  if (emisoras.length) { insertarEstante(hueco, n); return; }
  const cache = leerCacheRadio();
  if (cache && cache.emisoras.length) {
    aplicarLista(cache);
    insertarEstante(hueco, n);
  }
  cargarLista()
    .then(() => { if (document.body.contains(hueco)) insertarEstante(hueco, columnasEstante() || n); })
    .catch(() => { });
}
