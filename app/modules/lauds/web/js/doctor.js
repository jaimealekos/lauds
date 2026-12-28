/* Revisión de metadatos: encuentra nombres vacíos, con basura, mal codificados
 * o duplicados, y deja corregirlos por lotes.
 *
 * Todo el análisis es local, sobre el índice que ya está en memoria: 36k pistas
 * se recorren en milisegundos y no hace falta pedirle nada a Plex para saber
 * qué está mal. A Plex solo se le habla al aplicar.
 *
 * Norma de la casa: aquí NO se corrige nada solo. Cada problema trae una
 * propuesta, se ve el antes y el después, y no se escribe hasta que se pulsa
 * aplicar. Cambiar metadatos ajenos sin enseñarlos antes sería peor que el
 * problema que arregla.
 */

import { state, artistLabel, applyView } from './store.js';
import { api } from './api.js';
import { I } from './icons.js';
import { esc, norm, fmtNum } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { toast, promptModal, confirmModal } from './ui.js';
import { VList } from './vtable.js';
import { baseDe, padreDe } from './rutas.js';

const ROW_H = 46;

let $panel = null;
let $contenedor = null;
let vlist = null;
let grupos = [];          // [{tipo, titulo, ayuda, filas:[]}]
let tipoActivo = null;
let filas = [];           // filas visibles del tipo activo (con cabeceras de álbum)
let marcadas = new Set(); // claves marcadas dentro del tipo activo

// ---------------------------------------------------------------- utilidades

/* Un número al principio del título es ambiguo: «01 - Tema» es numeración,
 * pero «21 Questions», «5 Deadly Venomz» o «2 Of Amerikaz Most Wanted» son el
 * título de verdad. Solo se da por numeración cuando hay separador explícito
 * («01 - », «00. ») o cero delante («07 Tema»); el resto se decide mirando el
 * álbum entero, más abajo, porque la numeración sistemática se ve en conjunto
 * y en una canción suelta no. */
const RE_NUM_INEQUIVOCO = /^\s*\d{1,3}\s*[-._)\]]\s*(?=\S)|^\s*0\d\s+(?=\S)/;
const RE_PISTA_DISCO = /^\s*\d{1,2}\s*[-.]\s*\d{1,3}\s*(?:[-._)\]]\s*|\s+)(?=\S)/;
const RE_NUM_CUALQUIERA = /^\s*(\d{1,3})\s*[-._)\]]?\s+(?=\S)/;
const RE_EXTENSION = /\.(mp3|flac|wav|m4a|aac|ogg|opus|wma|aiff?)\s*$/i;
/* Etiquetas de calidad: el paréntesis entero tiene que SER la etiqueta. Si se
 * permite texto libre detrás, «Gatewick (Vinyl Airport Delay)» pierde su
 * subtítulo por empezar por «Vinyl». */
const RE_ETIQUETAS = /\s*[\[(]\s*(?:flac|mp3|wav|web|vinyl|cd|lossless|explicit|clean|hq|hd|24\s*bits?|16\s*bits?|\d{2,4}\s*kbps|v0|v2|remaster(?:ed)?(?:\s+(?:19|20)\d{2})?)\s*[\])]/gi;
const RE_MOJIBAKE = /[ÃÂ]{1}[-¿]|â€|Ã±|Ã³|Ã©|Ã¡|Ãº|Ã­|ï¿½|�/;
const RE_ESPACIOS = /^\s|\s$|\s{2,}/;

// Palabras que se quedan en minúscula al recomponer un título en mayúsculas.
const MINUSCULAS = new Set(['de', 'del', 'la', 'el', 'los', 'las', 'y', 'a', 'en', 'con', 'por',
  'para', 'un', 'una', 'the', 'of', 'in', 'on', 'at', 'to', 'for', 'and', 'or', 'is', 'it',
  'from', 'by', 'vs', 'feat', 'ft']);

function limpiarEspacios(s) {
  return s.replace(/\s+/g, ' ').trim();
}

function quitarPrefijoNumero(s) {
  let out = s.replace(RE_PISTA_DISCO, '');
  if (out === s) out = s.replace(RE_NUM_INEQUIVOCO, '');
  if (out === s) out = s.replace(RE_NUM_CUALQUIERA, '');
  return limpiarEspacios(out) || s;
}

function quitarEtiquetas(s) {
  return limpiarEspacios(s.replace(RE_ETIQUETAS, '').replace(RE_EXTENSION, ''));
}

function tituloBonito(s) {
  const partes = limpiarEspacios(s.toLowerCase()).split(' ');
  return partes.map((p, i) => {
    if (i > 0 && MINUSCULAS.has(p.replace(/[^a-záéíóúñ]/gi, ''))) return p;
    return p.replace(/^([\wáéíóúüñ])/i, c => c.toUpperCase());
  }).join(' ');
}

/* Reparación de texto mal decodificado: los bytes UTF-8 se leyeron como
 * latin-1 ("Ã©" donde debía ir "é"). Se deshace el camino, y solo se acepta el
 * resultado si deja de tener pinta de roto: si no, se devuelve el original. */
function repararMojibake(s) {
  try {
    const bytes = Uint8Array.from([...s].map(c => c.charCodeAt(0) & 0xff));
    const arreglado = new TextDecoder('utf-8', { fatal: true }).decode(bytes);
    if (arreglado && !RE_MOJIBAKE.test(arreglado)) return arreglado;
  } catch { }
  return s;
}

// Nombre de artista deducido de la carpeta "Artista - Año - Álbum [FLAC]".
function artistaDeCarpeta(ruta) {
  if (!ruta) return '';
  const carpeta = baseDe(ruta);
  const m = carpeta.match(/^(.{2,80}?)\s+-\s+(?:19|20)\d{2}\s+-\s+/);
  if (!m) return '';
  const nombre = limpiarEspacios(m[1]);
  return nombre.length >= 2 ? nombre : '';
}

/* El año que lleva escrito la carpeta del disco, para los álbumes a los que
 * Plex no les ha leído ninguno. Se mira SOLO el último tramo de la ruta: por
 * encima hay años que no son del disco —una carpeta «2019 rips», una
 * recopilación por décadas— y proponer uno de esos sería peor que no proponer
 * nada, porque al aplicarlo Plex deja el campo bloqueado.
 *
 * Con dos formas, y en este orden. Primero la de la casa, «Artista - 2019 -
 * Título», que es la única en la que se sabe CUÁL de los años es el del disco:
 * «The 1975 - 2013 - The 1975» tiene dos y solo uno vale. Si no encaja, vale un
 * año suelto y solo si es el único: en «Live 1977 (2003)» cualquiera de los dos
 * puede ser el bueno, y quien lo sepa lo escribe a mano.
 *
 * Además se descarta el año si va por delante del que viene —el actual más
 * uno—, porque un número así casi nunca es un año de música. Es EL MISMO
 * criterio que `AnioDeRuta` en servidor/modelo/anio.go, que ya lo aplicaba; aquí
 * se repite porque el servidor es otro lenguaje y no hay forma de compartir la
 * función con este del navegador. Devuelve la cadena ('2019') o la vacía. */
export function anioDeCarpeta(ruta) {
  const carpeta = baseDe(ruta || '');
  const enMedio = carpeta.match(/\s+-\s+((?:19|20)\d{2})\s+-\s+/);
  let anio;
  if (enMedio) {
    anio = enMedio[1];
  } else {
    const anios = carpeta.match(/(?<!\d)(?:19|20)\d{2}(?!\d)/g) || [];
    if (anios.length !== 1) return '';
    anio = anios[0];
  }
  // El tope por arriba, igual que en servidor/modelo/anio.go: se descarta si es
  // mayor que el actual más uno. Nunca se devuelve un número, sino la cadena.
  return +anio <= new Date().getFullYear() + 1 ? anio : '';
}

// La carpeta del álbum a partir del fichero de una pista.
function carpetaDe(t) {
  return padreDe(t.f || '');
}

// ------------------------------------------------------------- detección

/* Cada detector devuelve filas {k, tipoPlex, actual, propuesto, campo, ctx}.
 * `campo` es el de Plex que se escribirá; `propuesto` puede venir vacío cuando
 * no hay forma honesta de adivinarlo (entonces se escribe a mano). */
export function analizar() {
  const t0 = performance.now();
  const tracks = state.tracks;
  const albums = state.albums;
  const res = [];

  const ctxPista = (t) => `${artistLabel(t)} — ${t.b || texto('store.sinAlbum')}`;
  const filaPista = (t, propuesto, campo = 'title', actual = null) => ({
    k: t.k, tipoPlex: 'track', campo,
    actual: actual != null ? actual : t.t,
    propuesto,
    ctx: ctxPista(t), bk: t.bk, orden: t.n || 0, ref: t,
  });

  // --- pistas ---------------------------------------------------------
  const vacios = [], numeros = [], etiquetas = [], mojis = [], espacios = [], mayus = [], subray = [];
  for (const t of tracks) {
    const s = t.t || '';
    if (!s.trim()) { vacios.push(filaPista(t, '')); continue; }
    if (RE_MOJIBAKE.test(s)) {
      const r = repararMojibake(s);
      if (r !== s) mojis.push(filaPista(t, r));
    }
    if (RE_PISTA_DISCO.test(s) || RE_NUM_INEQUIVOCO.test(s)) {
      const r = quitarPrefijoNumero(s);
      if (r !== s) numeros.push(filaPista(t, r));
    }
    if (RE_ETIQUETAS.test(s) || RE_EXTENSION.test(s)) {
      RE_ETIQUETAS.lastIndex = 0;
      const r = quitarEtiquetas(s);
      if (r && r !== s) etiquetas.push(filaPista(t, r));
    }
    RE_ETIQUETAS.lastIndex = 0;
    if (s.includes('_') && !s.includes(' ')) {
      subray.push(filaPista(t, limpiarEspacios(s.replace(/_+/g, ' '))));
    }
    if (RE_ESPACIOS.test(s)) {
      const r = limpiarEspacios(s);
      if (r !== s) espacios.push(filaPista(t, r));
    }
    if (s.length > 4 && s === s.toUpperCase() && /[A-ZÁÉÍÓÚÑ]{3}/.test(s)) {
      mayus.push(filaPista(t, tituloBonito(s)));
    }
  }

  /* «Aaron Baliti & DJ Volo - El Momento y el Lugar» dentro de un disco de
   * Aaron Baliti: el artista está de más en el título. Solo se señala si el
   * prefijo coincide con el artista que Plex ya tiene, para no comerse los
   * títulos que llevan un nombre propio delante por derecho. */
  const artistaEnTitulo = [];
  for (const t of tracks) {
    const s2 = t.t || '';
    const i = s2.indexOf(' - ');
    if (i < 2) continue;
    const prefijo = norm(s2.slice(0, i));
    const suyo = norm(artistLabel(t));
    if (!suyo || suyo === norm(texto('vista.artistaDesconocido'))) continue;
    if (prefijo !== suyo) continue;
    const resto = limpiarEspacios(s2.slice(i + 3));
    if (resto.length < 2) continue;
    artistaEnTitulo.push(filaPista(t, resto));
  }

  // pistas sin artista, con propuesta sacada de la carpeta
  const sinArtista = [];
  for (const t of tracks) {
    if (t.a || t.oa) continue;
    sinArtista.push({
      k: t.k, tipoPlex: 'track', campo: 'originalTitle',
      actual: '', propuesto: artistaDeCarpeta(carpetaDe(t)),
      ctx: `${t.b || texto('store.sinAlbum')} — ${t.t}`, bk: t.bk, orden: t.n || 0, ref: t,
    });
  }

  // Pistas de cada álbum, para los análisis que solo tienen sentido en conjunto.
  const porAlbum = new Map();
  for (const t of tracks) {
    if (!t.bk) continue;
    let l = porAlbum.get(t.bk);
    if (!l) porAlbum.set(t.bk, l = []);
    l.push(t);
  }

  /* Numeración sistemática en los títulos: si en un álbum la mayoría de las
   * pistas empiezan por su propio número, es una tanda mal etiquetada y se
   * puede limpiar entera. Una canción suelta que empiece por un número no. */
  const yaListadas = new Set(numeros.map(f => f.k));
  for (const lista of porAlbum.values()) {
    if (lista.length < 3) continue;
    const coinciden = lista.filter(t => {
      const m = (t.t || '').match(RE_NUM_CUALQUIERA);
      return m && t.n && +m[1] === t.n;
    });
    if (coinciden.length < 3 || coinciden.length / lista.length < 0.6) continue;
    for (const t of coinciden) {
      if (yaListadas.has(t.k)) continue;
      const r = quitarPrefijoNumero(t.t);
      if (r !== t.t) { yaListadas.add(t.k); numeros.push(filaPista(t, r)); }
    }
  }

  /* Duplicados de verdad: mismo título Y misma duración (±3 s) dentro del
   * álbum. Solo por título saltaban las reediciones y los discos dobles, que
   * repiten título a propósito. */
  const dups = [];
  for (const lista of porAlbum.values()) {
    const porTitulo = new Map();
    for (const t of lista) {
      const clave = norm(t.t || '');
      if (!clave) continue;
      let l = porTitulo.get(clave);
      if (!l) porTitulo.set(clave, l = []);
      l.push(t);
    }
    for (const iguales of porTitulo.values()) {
      if (iguales.length < 2) continue;
      const grupos2 = [];
      for (const t of iguales) {
        const g = grupos2.find(x => Math.abs((x[0].d || 0) - (t.d || 0)) <= 3000);
        if (g) g.push(t); else grupos2.push([t]);
      }
      for (const g of grupos2) {
        if (g.length < 2) continue;
        for (const t of g) {
          dups.push({
            k: t.k, tipoPlex: 'track', campo: 'title', actual: t.t, propuesto: t.t,
            ctx: `${ctxPista(t)} · ${g.length} ${plural('doctor.copias', g.length)} · ${(t.z / 1048576).toFixed(1)} MB · ${baseDe(t.f)}`,
            bk: t.bk, orden: t.n || 0, ref: t, soloLectura: true,
          });
        }
      }
    }
  }

  /* Numeración: se mira disco a disco, porque en un doble el 1 se repite en
   * cada disco y eso no es un fallo. Solo se señala si falta el número o si
   * dos pistas del MISMO disco comparten el suyo. */
  const numeracion = [];
  for (const [bk, lista] of porAlbum) {
    const porDisco = new Map();
    for (const t of lista) {
      const d = t.dn || 1;
      let l = porDisco.get(d);
      if (!l) porDisco.set(d, l = []);
      l.push(t);
    }
    for (const [disco, pistas] of porDisco) {
      const vistos = new Set();
      const malo = pistas.some(t => !t.n || (vistos.has(t.n) ? true : (vistos.add(t.n), false)));
      if (!malo) continue;
      pistas.sort((a, b) => (a.n || 0) - (b.n || 0) || (a.f < b.f ? -1 : 1));
      pistas.forEach((t, i) => {
        const discoParte = porDisco.size > 1 ? ` · ${texto('doctor.discoN', { n: disco })}` : '';
        numeracion.push({
          k: t.k, tipoPlex: 'track', campo: 'index',
          actual: String(t.n || ''), propuesto: String(i + 1),
          ctx: `${ctxPista(t)}${discoParte} · ${t.t}`,
          bk, orden: i, ref: t,
        });
      });
    }
  }

  // --- álbumes --------------------------------------------------------
  const albVacios = [], albEtiquetas = [], albMoji = [], albSinAnio = [], albMayus = [];
  for (const a of albums) {
    const s = a.t || '';
    const ctx = `${artistLabel(a)} · ${fmtNum(a._nt)} ${plural('vista.pistas', a._nt)}`;
    const fila = (propuesto, campo = 'title', actual = null) => ({
      k: a.k, tipoPlex: 'album', campo,
      actual: actual != null ? actual : s, propuesto, ctx, bk: a.k, orden: 0, ref: a,
    });
    if (!s.trim() || s === texto('store.sinAlbum')) { albVacios.push(fila('')); continue; }
    if (RE_MOJIBAKE.test(s)) {
      const r = repararMojibake(s);
      if (r !== s) albMoji.push(fila(r));
    }
    RE_ETIQUETAS.lastIndex = 0;
    if (RE_ETIQUETAS.test(s) || RE_EXTENSION.test(s)) {
      RE_ETIQUETAS.lastIndex = 0;
      const r = quitarEtiquetas(s);
      if (r && r !== s) albEtiquetas.push(fila(r));
    }
    RE_ETIQUETAS.lastIndex = 0;
    if (s.length > 4 && s === s.toUpperCase() && /[A-ZÁÉÍÓÚÑ]{3}/.test(s)) {
      albMayus.push(fila(tituloBonito(s)));
    }
    if (!a.y) albSinAnio.push(fila(anioDeCarpeta(a.f), 'year', ''));
  }

  // álbumes duplicados: mismo artista y mismo título en dos entradas
  const porNombre = new Map();
  for (const a of albums) {
    const clave = norm(artistLabel(a)) + ' ' + norm(a.t || '');
    let l = porNombre.get(clave);
    if (!l) porNombre.set(clave, l = []);
    l.push(a);
  }
  const albDup = [];
  for (const lista of porNombre.values()) {
    if (lista.length < 2) continue;
    for (const a of lista) {
      albDup.push({
        k: a.k, tipoPlex: 'album', campo: 'title', actual: a.t, propuesto: a.t,
        ctx: `${artistLabel(a)} · ${fmtNum(a._nt)} ${plural('vista.pistas', a._nt)} · ${baseDe(a.f)}`,
        bk: a.k, orden: 0, ref: a, soloLectura: true,
      });
    }
  }

  // --- artistas -------------------------------------------------------
  const artSin = [];
  const artistasVistos = new Set();
  for (const a of albums) {
    if (a.a || !a.ak || artistasVistos.has(a.ak)) continue;
    artistasVistos.add(a.ak);
    const nAlbumes = albums.filter(x => x.ak === a.ak).length;
    artSin.push({
      k: a.ak, tipoPlex: 'artist', campo: 'title',
      actual: '', propuesto: '',
      ctx: `${texto('vista.artistaDesconocido')} · ${nAlbumes} ${plural('vista.albumes', nAlbumes)}`,
      bk: 0, orden: 0, ref: a,
    });
  }

  const def = [
    ['pistaVacia', texto('doctor.pistaVaciaTitulo'), texto('doctor.pistaVaciaAyuda'), vacios],
    ['pistaNumero', texto('doctor.pistaNumeroTitulo'), texto('doctor.pistaNumeroAyuda'), numeros],
    ['pistaEtiquetas', texto('doctor.pistaEtiquetasTitulo'), texto('doctor.pistaEtiquetasAyuda'), etiquetas],
    ['pistaMoji', texto('doctor.pistaMojiTitulo'), texto('doctor.pistaMojiAyuda'), mojis],
    ['pistaSubrayado', texto('doctor.pistaSubrayadoTitulo'), texto('doctor.pistaSubrayadoAyuda'), subray],
    ['pistaMayus', texto('doctor.pistaMayusTitulo'), texto('doctor.todoMayusculas'), mayus],
    ['pistaEspacios', texto('doctor.pistaEspaciosTitulo'), texto('doctor.pistaEspaciosAyuda'), espacios],
    ['pistaArtistaEnTitulo', texto('doctor.pistaArtistaEnTituloTitulo'), texto('doctor.pistaArtistaEnTituloAyuda'), artistaEnTitulo],
    ['pistaSinArtista', texto('doctor.pistaSinArtistaTitulo'), texto('doctor.pistaSinArtistaAyuda'), sinArtista],
    ['pistaNumeracion', texto('doctor.pistaNumeracionTitulo'), texto('doctor.pistaNumeracionAyuda'), numeracion],
    ['pistaDup', texto('doctor.pistaDupTitulo'), texto('doctor.pistaDupAyuda'), dups],
    ['albVacio', texto('doctor.albVacioTitulo'), texto('doctor.albVacioAyuda'), albVacios],
    ['albEtiquetas', texto('doctor.albEtiquetasTitulo'), texto('doctor.albEtiquetasAyuda'), albEtiquetas],
    ['albMoji', texto('doctor.albMojiTitulo'), texto('doctor.albMojiAyuda'), albMoji],
    ['albMayus', texto('doctor.albMayusTitulo'), texto('doctor.todoMayusculas'), albMayus],
    ['albSinAnio', texto('doctor.albSinAnioTitulo'), texto('doctor.albSinAnioAyuda'), albSinAnio],
    ['albDup', texto('doctor.albDupTitulo'), texto('doctor.albDupAyuda'), albDup],
    ['artSin', texto('doctor.artSinTitulo'), texto('doctor.artSinAyuda'), artSin],
  ];

  for (const [tipo, titulo, ayuda, lista] of def) {
    if (lista.length) res.push({ tipo, titulo, ayuda, filas: lista });
  }
  grupos = res;
  state.doctorMs = performance.now() - t0;
  return res;
}

// ------------------------------------------------------------------ panel

export function montar(contenedor) {
  desmontar();
  if (!contenedor) return;
  $contenedor = contenedor;
  if (contenedor.classList) contenedor.classList.add('doc-anfitrion');
  if (!state.tracks.length) {
    $panel = document.createElement('div');
    $panel.className = 'doc-panel';
    $panel.innerHTML = `<div class="doc-vacio">${I.llave}<div>${esc(texto('doctor.primeroCargarBiblioteca'))}</div></div>`;
    contenedor.appendChild($panel);
    return;
  }
  analizar();
  render();
}

export function desmontar() {
  if (vlist) { vlist.destroy(); vlist = null; }
  if ($panel) { $panel.remove(); $panel = null; }
  if ($contenedor) {
    if ($contenedor.classList) $contenedor.classList.remove('doc-anfitrion');
    $contenedor = null;
  }
  filas = []; marcadas.clear(); tipoActivo = null;
}

function render() {
  if (vlist) { vlist.destroy(); vlist = null; }
  if ($panel) $panel.remove();
  $panel = document.createElement('div');
  $panel.className = 'doc-panel';
  const total = grupos.reduce((s, g) => s + g.filas.length, 0);
  const resumen = total
    ? texto('doctor.cosasQueRevisar', { n: fmtNum(total), pistas: fmtNum(state.tracks.length) })
    : texto('doctor.nadaQueCorregir');
  $panel.innerHTML = `
    <div class="doc-head">
      <div class="doc-title">${I.llave}<span>${texto('doctor.tituloPanel')}</span></div>
      <div class="doc-sub">${resumen} · ${texto('doctor.analizadoEnMs', { ms: Math.round(state.doctorMs) })}</div>
    </div>
    <div class="doc-body">
      <div class="doc-side" id="doc-side"></div>
      <div class="doc-main">
        <div class="doc-toolbar" id="doc-toolbar"></div>
        <div class="doc-list" id="doc-list" tabindex="0"></div>
        <div class="doc-foot" id="doc-foot"></div>
      </div>
    </div>`;
  const raiz = $contenedor || document.getElementById('vista-in') || document.body;
  raiz.appendChild($panel);
  renderLados();
  if (grupos.length) elegirTipo(grupos[0].tipo);
  else {
    document.getElementById('doc-list').innerHTML =
      `<div class="doc-vacio">${I.check}<div>${texto('doctor.bibliotecaLimpia')}</div></div>`;
    document.getElementById('doc-toolbar').innerHTML = '';
    document.getElementById('doc-foot').innerHTML = '';
  }
}

function renderLados() {
  const $side = document.getElementById('doc-side');
  $side.innerHTML = '';
  for (const g of grupos) {
    const b = document.createElement('button');
    b.className = 'doc-cat' + (g.tipo === tipoActivo ? ' on' : '');
    b.innerHTML = `<span class="doc-cat-t"></span><span class="doc-cat-n">${fmtNum(g.filas.length)}</span>`;
    b.querySelector('.doc-cat-t').textContent = g.titulo;
    b.addEventListener('click', () => elegirTipo(g.tipo));
    $side.appendChild(b);
  }
}

function grupoActivo() { return grupos.find(g => g.tipo === tipoActivo); }

function elegirTipo(tipo) {
  tipoActivo = tipo;
  marcadas.clear();
  const g = grupoActivo();
  // Las filas se agrupan por álbum: es como se corrige de verdad, un disco
  // entero de una vez, y así la cabecera sirve de interruptor del lote.
  const porBk = new Map();
  for (const f of g.filas) {
    if (!porBk.has(f.bk)) porBk.set(f.bk, []);
    porBk.get(f.bk).push(f);
  }
  filas = [];
  for (const [bk, lista] of porBk) {
    lista.sort((a, b) => a.orden - b.orden);
    if (porBk.size > 1 || lista.length > 1) {
      filas.push({ cabecera: true, bk, ctx: lista[0].ctx, n: lista.length, hijas: lista });
    }
    for (const f of lista) { f.marcada = true; marcadas.add(f.k + ':' + f.campo); filas.push(f); }
  }
  renderLados();
  renderToolbar();
  renderLista();
  renderFoot();
}

function renderToolbar() {
  const g = grupoActivo();
  const $t = document.getElementById('doc-toolbar');
  const soloLectura = g.filas.every(f => f.soloLectura);
  const acciones = soloLectura ? [] : [
    { l: texto('doctor.quitarNumero'), f: v => quitarPrefijoNumero(v) },
    { l: texto('doctor.quitarEtiquetas'), f: v => quitarEtiquetas(v) },
    { l: texto('doctor.arreglarAcentos'), f: v => repararMojibake(v) },
    { l: texto('doctor.mayusculasCorrectas'), f: v => tituloBonito(v) },
    { l: texto('doctor.limpiarEspaciosAccion'), f: v => limpiarEspacios(v) },
  ];
  $t.innerHTML = `
    <div class="doc-ayuda">${esc(g.ayuda)}</div>
    <div class="doc-acciones">
      <button class="chip" data-act="todas">${texto('doctor.marcarTodas')}</button>
      <button class="chip" data-act="ninguna">${texto('doctor.ninguna')}</button>
      ${soloLectura ? '' : `
        <span class="toolbar-sep"></span>
        ${acciones.map((a, i) => `<button class="chip" data-op="${i}">${esc(a.l)}</button>`).join('')}
        <button class="chip" data-act="reemplazar">${texto('doctor.buscarYReemplazarChip')}</button>
        <button class="chip" data-act="fijar">${texto('doctor.ponerMismoValor')}</button>
        <button class="chip" data-act="reset">${texto('doctor.deshacerPropuestas')}</button>`}
    </div>`;
  $t.querySelector('[data-act=todas]').addEventListener('click', () => marcarTodas(true));
  $t.querySelector('[data-act=ninguna]').addEventListener('click', () => marcarTodas(false));
  for (const btn of $t.querySelectorAll('[data-op]')) {
    btn.addEventListener('click', () => aplicarOp(acciones[+btn.dataset.op].f));
  }
  const rep = $t.querySelector('[data-act=reemplazar]');
  if (rep) rep.addEventListener('click', buscarYReemplazar);
  const fij = $t.querySelector('[data-act=fijar]');
  if (fij) fij.addEventListener('click', fijarValor);
  const res = $t.querySelector('[data-act=reset]');
  if (res) res.addEventListener('click', () => {
    for (const f of grupoActivo().filas) f.propuesto = f.propuestoOrig != null ? f.propuestoOrig : f.propuesto;
    renderLista(); renderFoot();
  });
}

function marcarTodas(v) {
  for (const f of grupoActivo().filas) {
    f.marcada = v;
    const id = f.k + ':' + f.campo;
    if (v) marcadas.add(id); else marcadas.delete(id);
  }
  renderLista(); renderFoot();
}

function aplicarOp(fn) {
  let n = 0;
  for (const f of grupoActivo().filas) {
    if (!f.marcada || f.soloLectura) continue;
    if (f.propuestoOrig == null) f.propuestoOrig = f.propuesto;
    const base = f.propuesto || f.actual;
    const nuevo = fn(base);
    if (nuevo !== f.propuesto) { f.propuesto = nuevo; n++; }
  }
  renderLista(); renderFoot();
  if (!n) toast(texto('doctor.nadaQueCambiar'));
}

async function buscarYReemplazar() {
  const buscar = await promptModal({
    title: texto('doctor.buscarYReemplazarTitulo'), label: texto('doctor.buscarLabel'),
    placeholder: texto('doctor.textoABuscarPlaceholder'),
  });
  if (buscar == null || buscar === '') return;
  const porQue = await promptModal({
    title: texto('doctor.buscarYReemplazarTitulo'), label: texto('doctor.reemplazarPor', { buscar }),
    placeholder: texto('doctor.vacioParaQuitarlo'), permitirVacio: true,
  });
  if (porQue == null) return;
  aplicarOp(v => limpiarEspacios(v.split(buscar).join(porQue)));
}

async function fijarValor() {
  const g = grupoActivo();
  const campo = g.filas[0].campo;
  const etiqueta = campo === 'year' ? texto('doctor.anio') : campo === 'index' ? texto('doctor.numeroDePista') :
    campo === 'originalTitle' ? texto('vista.artista') : texto('vista.titulo');
  const v = await promptModal({ title: texto('doctor.ponerElMismo', { etiqueta: etiqueta.toLowerCase() }), label: etiqueta });
  if (!v) return;
  aplicarOp(() => v);
}

function renderLista() {
  const $l = document.getElementById('doc-list');
  if (vlist) { vlist.destroy(); vlist = null; }
  $l.innerHTML = '';
  if (!filas.length) {
    $l.innerHTML = `<div class="doc-vacio">${I.check}<div>${texto('doctor.nadaAqui')}</div></div>`;
    return;
  }
  vlist = new VList($l, { rowHeight: ROW_H, makeRow: hacerFila, renderRow: pintarFila });
  vlist.setCount(filas.length);
}

function hacerFila() {
  const row = document.createElement('div');
  row.className = 'doc-row';
  row.innerHTML = `
    <label class="doc-chk"><input type="checkbox"></label>
    <div class="doc-cel">
      <div class="doc-ctx"></div>
      <div class="doc-cambio">
        <span class="doc-antes"></span>
        <span class="doc-flecha">→</span>
        <input class="doc-nuevo" spellcheck="false">
      </div>
    </div>`;
  const chk = row.querySelector('input[type=checkbox]');
  chk.addEventListener('change', () => {
    const f = filas[row._idx];
    if (!f) return;
    if (f.cabecera) {
      for (const h of f.hijas) {
        h.marcada = chk.checked;
        const id = h.k + ':' + h.campo;
        if (chk.checked) marcadas.add(id); else marcadas.delete(id);
      }
      vlist.refresh();
    } else {
      f.marcada = chk.checked;
      const id = f.k + ':' + f.campo;
      if (chk.checked) marcadas.add(id); else marcadas.delete(id);
    }
    renderFoot();
  });
  const inp = row.querySelector('.doc-nuevo');
  inp.addEventListener('input', () => {
    const f = filas[row._idx];
    if (!f || f.cabecera) return;
    if (f.propuestoOrig == null) f.propuestoOrig = f.propuesto;
    f.propuesto = inp.value;
    renderFoot();
  });
  inp.addEventListener('keydown', (e) => { if (e.key === 'Enter') inp.blur(); });
  return row;
}

function pintarFila(row, idx) {
  const f = filas[idx];
  if (!f) { row.hidden = true; return; }
  row.classList.toggle('doc-grupo', !!f.cabecera);
  const chk = row.querySelector('input[type=checkbox]');
  const ctx = row.querySelector('.doc-ctx');
  const antes = row.querySelector('.doc-antes');
  const flecha = row.querySelector('.doc-flecha');
  const inp = row.querySelector('.doc-nuevo');

  if (f.cabecera) {
    const todas = f.hijas.every(h => h.marcada);
    chk.checked = todas;
    chk.indeterminate = !todas && f.hijas.some(h => h.marcada);
    ctx.textContent = `${f.ctx}  ·  ${plural('doctor.elementos', f.n)}`;
    antes.textContent = '';
    flecha.hidden = true;
    inp.hidden = true;
    return;
  }
  chk.checked = !!f.marcada;
  chk.indeterminate = false;
  ctx.textContent = f.ctx;
  antes.textContent = f.actual || texto('doctor.vacioParentesis');
  antes.classList.toggle('doc-sin-valor', !f.actual);
  flecha.hidden = !!f.soloLectura;
  inp.hidden = !!f.soloLectura;
  if (!f.soloLectura) {
    if (document.activeElement !== inp) inp.value = f.propuesto || '';
    inp.placeholder = f.campo === 'year' ? texto('doctor.placeholderAnio') :
      f.campo === 'index' ? texto('doctor.placeholderNumero') : texto('doctor.placeholderValor');
    inp.classList.toggle('igual', (f.propuesto || '') === (f.actual || ''));
  }
}

function cambiosPendientes() {
  const g = grupoActivo();
  if (!g) return [];
  return g.filas.filter(f => f.marcada && !f.soloLectura &&
    (f.propuesto || '') !== '' && (f.propuesto || '') !== (f.actual || ''));
}

function renderFoot() {
  const $f = document.getElementById('doc-foot');
  const g = grupoActivo();
  if (!g) { $f.innerHTML = ''; return; }
  const cambios = cambiosPendientes();
  const marcadasN = g.filas.filter(f => f.marcada).length;
  const textoBoton = cambios.length
    ? plural('doctor.aplicarCambios', cambios.length, { n: fmtNum(cambios.length) })
    : texto('doctor.aplicarSinCambios');
  $f.innerHTML = `
    <div class="doc-foot-info">${texto('doctor.marcadasConCambio', { marcadas: fmtNum(marcadasN), cambios: fmtNum(cambios.length) })}</div>
    <button class="btn primary" id="doc-aplicar" ${cambios.length ? '' : 'disabled'}>
      ${textoBoton}
    </button>`;
  const btn = $f.querySelector('#doc-aplicar');
  if (btn && cambios.length) btn.addEventListener('click', () => aplicar(cambios));
}

// ----------------------------------------------------------------- aplicar

async function aplicar(cambios) {
  const ok = await confirmModal({
    title: plural('doctor.aplicarCambios', cambios.length),
    message: texto('doctor.aplicarMensaje'),
    okLabel: texto('doctor.aplicar'),
  });
  if (!ok) return;

  const $f = document.getElementById('doc-foot');
  $f.innerHTML = `<div class="doc-foot-info"><span class="spinner" style="width:13px;height:13px"></span> ${texto('doctor.aplicando')}</div>`;

  const edits = cambios.map(f => ({
    key: f.k,
    fields: { [f.campo]: f.campo === 'index' || f.campo === 'year' ? +f.propuesto : f.propuesto },
  }));

  let res;
  try {
    res = await api.editMetaBatch(state.sectionId, edits);
  } catch (err) {
    toast(texto('doctor.errorAplicar', { error: err.message }), { error: true });
    renderFoot();
    return;
  }

  // Reflejar los cambios en el índice local para no tener que reindexar ahora.
  const fallidas = new Set((res.errores || []).map(e => String(e.key)));
  for (const f of cambios) {
    if (fallidas.has(String(f.k))) continue;
    aplicarEnMemoria(f);
  }
  applyView();

  const n = res.hechos || 0;
  if (res.errores && res.errores.length) {
    toast(texto('doctor.aplicadosConFallos', { n, fallos: res.errores.length }), { error: true });
  } else {
    toast(plural('doctor.cambiosAplicados', n));
  }
  analizar();
  render();
}

/* El índice vive en el cliente; tras escribir en Plex se actualiza aquí mismo
 * para que la biblioteca refleje el cambio al instante. El servidor reconstruye
 * el suyo por su cuenta unos segundos después de la última corrección. */
function aplicarEnMemoria(f) {
  const v = f.propuesto;
  if (f.tipoPlex === 'track') {
    const t = state.byKey.get(f.k);
    if (!t) return;
    if (f.campo === 'title') t.t = v;
    else if (f.campo === 'originalTitle') t.oa = v;
    else if (f.campo === 'index') t.n = +v;
    reindexarPista(t);
  } else if (f.tipoPlex === 'album') {
    const a = state.albumByKey.get(f.k);
    if (f.campo === 'title') {
      if (a) a.t = a.b = v;
      for (const t of state.tracks) if (t.bk === f.k) { t.b = v; reindexarPista(t); }
    } else if (f.campo === 'year') {
      // La década es campo derivado del año, y de ella cuelgan la faceta de
      // décadas y el eje del mapa: sin rehacerla, el disco recién fechado
      // seguiría cayendo en el cajón del «sin año» hasta el próximo reindexado.
      const dec = (anio) => (anio ? anio - (anio % 10) : 0);
      if (a) { a.y = +v; a._dec = dec(a.y); }
      for (const t of state.tracks) if (t.bk === f.k) { t.y = +v; t._dec = dec(t.y); }
    }
  } else if (f.tipoPlex === 'artist') {
    if (state.artistNames) state.artistNames.set(f.k, v);
    for (const t of state.tracks) if (t.ak === f.k) { t.a = v; reindexarPista(t); }
    for (const a of state.albums) if (a.ak === f.k) a.a = v;
  }
}

// Rehace los campos derivados de búsqueda/orden de una pista.
function reindexarPista(t) {
  t._q = norm(`${t.t}\n${artistLabel(t)}\n${t.b}\n${t.f}\n${t._g.join('\n')}`);
  t._st = norm(t.t);
  t._sa = norm(artistLabel(t));
  t._sb = norm(t.b);
}
