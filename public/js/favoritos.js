/* Favoritos — la antología.
 *
 * Ochocientas y pico canciones marcadas a lo largo de años no son una playlist:
 * son una antología. Y se nota en los números de esta biblioteca —489 álbumes
 * distintos y solo tres enteros—, que dicen que aquí se coleccionan canciones,
 * no discos. Una lista plana de 852 filas no responde a ninguna de las cuatro
 * preguntas que se hace su dueño: ponme algo con lógica, qué he olvidado, qué
 * me gustaba entonces, y quién soy según esto.
 *
 * Por eso esta vista no enseña una tabla: monta escuchas. La pieza central es
 * la sesión del día —una cara de poco más de una hora, con arco— y alrededor
 * van las cintas fijas, los artistas fieles y los dos espectros del gusto.
 *
 * Todo se calcula aquí, en memoria y en cada pintado: sobre ~850 pistas nada
 * llega al milisegundo, y no cachear ahorra tener que invalidar cuando se
 * puntúa o se despuntúa algo.
 *
 * La única semilla es la fecha. La sesión de hoy es la misma a las nueve de la
 * mañana que a las once de la noche —se puede parar y retomar— y mañana es
 * otra. Con Math.random no se podría prometer eso.
 */

import { state, artistLabel } from './store.js';
import { imgUrl } from './api.js';
import { I } from './icons.js';
import { esc, fmtDurLong, fmtNum, norm } from './fmt.js';
import { idiomaActual, texto, plural } from './idiomas.js';
import { filaPista, pintarAmbiente, vistaNada, tarjeta, seccion, arte, columnasPistas, cabRepro } from './views.js';
import { mulberry32, semillaHoy, barajada } from './olvido.js';

/* Favorito = cinco estrellas. En esta biblioteca la nota es binaria —todo lo
 * puntuado está a cinco y no hay nada con una, dos, tres ni cuatro—, así que
 * las estrellas funcionan como un «me gusta» y este es el corte honesto. */
const NOTA_FAV = 10;

export function favoritas() {
  return state.tracks.filter(t => (t.r || 0) >= NOTA_FAV);
}

const MIN = 60000;
const sep = '<span class="punto"></span>';

// ------------------------------------------------------------------ utilidades

function generoDe(t) { return (t._g && t._g[0]) || texto('favoritos.sinGenero'); }

/* Los géneros vienen de Plex en inglés y así se quedan en los datos (t._g);
 * pero el lema y los títulos son prosa, y esa prosa sí es texto de interfaz:
 * TRAD no guarda la etiqueta traducida, guarda la CLAVE de texto() con la que
 * generoProsa arma la frase en el idioma en curso. Si la etiqueta de Plex no
 * está en la tabla (géneros minoritarios), se enseña tal cual llega. */
const TRAD = {
  'electronic': 'favoritos.genero.electronic',
  'pop/rock': 'favoritos.genero.popRock',
  'rap': 'favoritos.genero.rap',
  'jazz': 'favoritos.genero.jazz',
  'classical': 'favoritos.genero.classical',
  'latin': 'favoritos.genero.latin',
  'stage & screen': 'favoritos.genero.stageScreen',
  'r&b': 'favoritos.genero.rb',
  'folk': 'favoritos.genero.folk',
  'blues': 'favoritos.genero.blues',
  'country': 'favoritos.genero.country',
  'reggae': 'favoritos.genero.reggae',
  'vocal': 'favoritos.genero.vocal',
  'new age': 'favoritos.genero.newAge',
  'international': 'favoritos.genero.international',
  'avant-garde': 'favoritos.genero.avantGarde',
  'easy listening': 'favoritos.genero.easyListening',
};
function generoProsa(g) {
  const clave = TRAD[norm(g)];
  return clave ? texto(clave) : g;
}

// «los 90», «los 2000»
function nombreDecada(d) { return d >= 2000 ? String(d) : String(d % 100); }

/* Se agrupa por la firma que se enseña, no por el id de artista, y es a
 * propósito: en los recopilatorios `artistLabel` ya devuelve el intérprete de
 * verdad, así que «Various Artists» se disuelve en quienes tocan en vez de
 * coronarse como el artista más fiel de la casa. */
function porFirma(favs) {
  const m = new Map();
  for (const t of favs) {
    const et = artistLabel(t);
    let g = m.get(et);
    if (!g) m.set(et, g = []);
    g.push(t);
  }
  return m;
}
/* Los cajones de sastre y los nombres que son solo un número —restos de
 * metadatos rotos, que para eso está el panel de revisión— no son firmas. */
const RX_CAJON = /^(various artists|varios(?: artistas)?|va|v\.a\.)$/;
function esFirmaReal(et) { return !RX_CAJON.test(norm(et)) && !/^\d+$/.test(et); }

// --------------------------------------------------------------- la sesión

/* La sesión del día: una cara de poco más de una hora, con tres reglas.
 *
 *  1. Un género ancla cada día, elegido con peso RAÍZ del tamaño. La
 *     electrónica es la mitad de los favoritos, pero con peso lineal saldría
 *     casi siempre; con la raíz sigue mandando sin monopolizar.
 *  2. Presupuesto: unos 48 minutos del ancla, unos 12 de fuera, y tres
 *     rescates —dos calladas de entre las más hundidas y una que no ha sonado
 *     nunca—. Así la marea sube sola: cada día reflota algo sin que haya que
 *     ir a buscarlo.
 *  3. Arco: abre y cierra en terreno conocido —lo más escuchado del lote— y el
 *     cuerpo va ordenado por décadas, para que las vecinas de época queden
 *     juntas y el salto entre canciones sea un paso y no un tajo.
 */
export function sesionDelDia(favs) {
  const rnd = mulberry32(semillaHoy());

  const porG = new Map();
  for (const t of favs) {
    const g = generoDe(t);
    let l = porG.get(g);
    if (!l) porG.set(g, l = []);
    l.push(t);
  }
  let grandes = [...porG.entries()].filter(([, l]) => l.length >= 25);
  if (!grandes.length) grandes = [...porG.entries()];
  const pesos = grandes.map(([, l]) => Math.sqrt(l.length));
  let r = rnd() * pesos.reduce((s, x) => s + x, 0);
  let ancla = grandes[grandes.length - 1];
  for (let i = 0; i < grandes.length; i++) {
    r -= pesos[i];
    if (r <= 0) { ancla = grandes[i]; break; }
  }
  const [genero, nucleo] = ancla;

  const ya = new Set();
  const elegir = (fuente, presupuesto) => {
    const out = [];
    let queda = presupuesto;
    for (const t of barajada(fuente, rnd)) {
      if (ya.has(t.k) || (t.d || 0) > queda) continue;
      out.push(t); ya.add(t.k); queda -= t.d || 0;
      if (queda < 2 * MIN) break;
    }
    return out;
  };
  const deCasa = elegir(nucleo, 48 * MIN);
  const deFuera = elegir(favs.filter(t => generoDe(t) !== genero), 12 * MIN);

  const rescates = [];
  const calladas = favs.filter(t => !ya.has(t.k) && t.vc > 0 && t.lv)
    .sort((a, b) => a.lv - b.lv).slice(0, 12);
  for (let i = 0; i < 2 && calladas.length; i++) {
    const t = calladas.splice(Math.floor(rnd() * calladas.length), 1)[0];
    rescates.push(t); ya.add(t.k);
  }
  const virgenes = favs.filter(t => !ya.has(t.k) && !(t.vc > 0));
  let estrenada = null;
  if (virgenes.length) {
    estrenada = virgenes[Math.floor(rnd() * virgenes.length)];
    rescates.push(estrenada); ya.add(estrenada.k);
  }

  const cuerpo = [...deCasa, ...deFuera, ...rescates];
  cuerpo.sort((a, b) => (b.vc || 0) - (a.vc || 0));
  const abre = cuerpo.shift();
  const cierra = cuerpo.length > 6 ? cuerpo.shift() : null;
  const sentido = rnd() < .5 ? 1 : -1;
  cuerpo.sort((a, b) =>
    sentido * ((a._dec || 0) - (b._dec || 0)) || (a.y || 0) - (b.y || 0));
  const pistas = [abre, ...cuerpo, ...(cierra ? [cierra] : [])].filter(Boolean);

  const dur = pistas.reduce((s, t) => s + (t.d || 0), 0);
  const decCount = new Map();
  for (const t of pistas) if (t._dec) decCount.set(t._dec, (decCount.get(t._dec) || 0) + 1);
  let decadaModal = 0, m = 0;
  for (const [d, n] of decCount) if (n > m) { m = n; decadaModal = d; }

  return {
    pistas, genero, decadaModal, dur,
    nCalladas: rescates.length - (estrenada ? 1 : 0),
    conEstrenada: !!estrenada,
  };
}

function tituloSesion(s) {
  const g = generoProsa(s.genero);
  const gCap = g.charAt(0).toUpperCase() + g.slice(1);
  return s.decadaModal
    ? texto('favoritos.tituloSesionDecada', { genero: gCap, decada: nombreDecada(s.decadaModal) })
    : gCap;
}

function recetaSesion(s) {
  const partes = [`<span class="num">${s.pistas.length}</span> ${plural('favoritos.canciones', s.pistas.length)}`, fmtDurLong(s.dur)];
  const piezas = [];
  if (s.nCalladas === 2) piezas.push(texto('favoritos.recetaDosCalladas'));
  else if (s.nCalladas === 1) piezas.push(texto('favoritos.recetaUnaCallada'));
  if (s.conEstrenada) piezas.push(texto('favoritos.recetaUnaEstrenada'));
  if (piezas.length === 2) partes.push(texto('favoritos.recetaY', { a: piezas[0], b: piezas[1] }));
  else if (piezas.length === 1) partes.push(piezas[0]);
  return partes.join(` ${sep} `);
}

// -------------------------------------------------------------- los capítulos

/* Los capítulos de título fijo: el id (dato, va en la URL y no cambia) más
 * las claves de traducción de su título y, si es fijo, su subtítulo. Los de
 * id calculado (marca-, decada-, artista-) no van aquí: llevan datos y se
 * arman con marcadores en el propio `capitulo()`. */
export const CAPITULOS = {
  hoy: { tituloClave: 'favoritos.tituloHoy' },
  unicas: { tituloClave: 'favoritos.tituloUnicas' },
  fondo: { tituloClave: 'favoritos.tituloFondo', subClave: 'favoritos.subFondo' },
  siempre: { tituloClave: 'favoritos.tituloSiempre', subClave: 'favoritos.subSiempre' },
  todas: { tituloClave: 'favoritos.tituloTodas' },
};

function elFondo(favs) {
  // Las nunca escuchadas, las más nuevas primero: son promesas, no ruinas.
  const virgenes = favs.filter(t => !(t.vc > 0)).sort((a, b) => (b.ad || 0) - (a.ad || 0));
  const calladas = favs.filter(t => t.vc > 0 && t.lv)
    .sort((a, b) => a.lv - b.lv).slice(0, 60);
  return { virgenes, calladas };
}

/* ¿Se puede fiar uno de la fecha de marcado? Hace falta que la traiga la mayor
 * parte de las pistas; si no, el eje cronológico miente por omisión. */
function hayDiario(favs) {
  return favs.filter(t => t.rt).length >= favs.length * .6;
}

// Agrupa una lista ya ordenada en tramos por año, para los rótulos.
function gruposPorAño(lista, fechaDe, etiqueta) {
  const grupos = [];
  let año = null, cuenta = 0;
  for (const t of lista) {
    const f = fechaDe(t);
    const y = f ? new Date(f * 1000).getFullYear() : 0;
    if (y !== año) {
      if (grupos.length) grupos[grupos.length - 1].n = cuenta;
      grupos.push({ rotulo: etiqueta(y), n: 0 });
      año = y; cuenta = 0;
    }
    cuenta++;
  }
  if (grupos.length) grupos[grupos.length - 1].n = cuenta;
  return grupos;
}

/* Un capítulo es una lista reproducible con título y, si los pide, rótulos de
 * grupo intercalados. El mismo resolutor alimenta la vista y el motor: pinchar
 * una fila reproduce el capítulo desde ahí, no la canción suelta. */
export function capitulo(id) {
  const favs = favoritas();
  if (!favs.length) return null;

  if (id === 'hoy') {
    const s = sesionDelDia(favs);
    return { titulo: texto(CAPITULOS.hoy.tituloClave), sub: esc(tituloSesion(s)), pistas: s.pistas };
  }

  if (id === 'unicas') {
    const l = [];
    for (const [et, g] of porFirma(favs)) if (g.length === 1 && esFirmaReal(et)) l.push(g[0]);
    return {
      titulo: texto(CAPITULOS.unicas.tituloClave),
      sub: `${fmtNum(l.length)} ${plural('vista.artistas', l.length)}, ${texto('favoritos.unaCancionCadaUno')}`,
      pistas: barajada(l, mulberry32(semillaHoy() ^ 0x51ca)),
    };
  }

  if (id === 'fondo') {
    const { virgenes, calladas } = elFondo(favs);
    const pistas = [...virgenes, ...calladas];
    const grupos = [];
    if (virgenes.length) grupos.push({ rotulo: texto('favoritos.grupoNuncaSonaron', { n: virgenes.length }), n: virgenes.length });
    grupos.push(...gruposPorAño(calladas, t => t.lv, y => texto('favoritos.grupoSinSonarDesde', { anio: y })));
    return { titulo: texto(CAPITULOS.fondo.tituloClave), sub: texto(CAPITULOS.fondo.subClave), pistas, grupos };
  }

  if (id === 'siempre') {
    const l = [...favs].sort((a, b) => (b.vc || 0) - (a.vc || 0)).slice(0, 50);
    return { titulo: texto(CAPITULOS.siempre.tituloClave), sub: texto(CAPITULOS.siempre.subClave), pistas: l };
  }

  if (id === 'todas') {
    const conRt = hayDiario(favs);
    const fecha = conRt ? (t => t.rt || 0) : (t => t.ad || 0);
    const l = [...favs].sort((a, b) => fecha(b) - fecha(a));
    return {
      titulo: texto(CAPITULOS.todas.tituloClave),
      sub: conRt ? texto('favoritos.subTodasConFecha') : texto('favoritos.subTodasSinFecha'),
      pistas: l,
      grupos: gruposPorAño(l, fecha, y => y ? String(y) : texto('favoritos.sinFecha')),
      /* La columna de fechas SOLO cuando la fecha es la buena. Sin `rt` lo que
       * hay es la fecha de entrada en la biblioteca, que no es cuándo la
       * marcaste: se sigue usando para ordenar —algo hay que hacer— y se dice
       * en el subtítulo, pero ponerla en una columna que dice «Marcada» sería
       * la misma mentira que se evitó en las playlists. */
      fechaDe: conRt ? fecha : null,
    };
  }

  if (id.startsWith('marca-')) {
    const y = +id.slice(6);
    const l = favs.filter(t => t.rt && new Date(t.rt * 1000).getFullYear() === y)
      .sort((a, b) => a.rt - b.rt);
    if (!l.length) return null;
    return { titulo: texto('favoritos.tituloMarca', { anio: y }), sub: texto('favoritos.subMarca'), pistas: l };
  }

  if (id.startsWith('decada-')) {
    const d = +id.slice(7);
    const l = favs.filter(t => t._dec === d)
      .sort((a, b) => (a.y || 0) - (b.y || 0) || (a._sa < b._sa ? -1 : 1));
    if (!l.length) return null;
    return { titulo: texto('favoritos.tituloDecada', { decada: nombreDecada(d) }), sub: texto('favoritos.subDecada'), pistas: l };
  }

  if (id.startsWith('artista-')) {
    const et = decodeURIComponent(id.slice(8));
    const l = favs.filter(t => artistLabel(t) === et)
      .sort((a, b) => (a.y || 0) - (b.y || 0) || (a.bk || 0) - (b.bk || 0) || (a.n || 0) - (b.n || 0));
    if (!l.length) return null;
    return { titulo: et, sub: plural('favoritos.subArtista', l.length, { n: l.length }), pistas: l };
  }

  return null;
}

// El puente con el motor: la misma lista para sonar que para pintar.
export function pistasDeFav(id) {
  const c = capitulo(id);
  return { pistas: c ? c.pistas : [], titulo: c ? c.titulo : texto('favoritos.tituloPagina') };
}

/* El ambiente lo pone el disco que abre la sesión de hoy: la página cambia de
 * temperatura cada día, como el resto de la casa, sin inventar un color. */
export function ambientar(id) {
  const { pistas } = pistasDeFav(id || 'hoy');
  const t = pistas[0];
  pintarAmbiente((t && state.albumByKey.get(t.bk)) || null);
}

// ------------------------------------------------------------------ el lema

/* Dos frases calculadas: quién eres según estos números, sin ningún adjetivo
 * que los datos no sostengan. */
function lema(favs) {
  const total = favs.length;
  const porG = new Map();
  for (const t of favs) porG.set(generoDe(t), (porG.get(generoDe(t)) || 0) + 1);
  let gTop = '', nTop = 0;
  for (const [g, n] of porG) if (n > nTop) { nTop = n; gTop = g; }
  const deDiez = Math.round((nTop / total) * 10);

  const porD = new Map();
  for (const t of favs) if (t._dec) porD.set(t._dec, (porD.get(t._dec) || 0) + 1);
  let dTop = 0, nD = 0;
  for (const [d, n] of porD) if (n > nD) { nD = n; dTop = d; }

  const porB = new Map();
  for (const t of favs) if (t.bk) porB.set(t.bk, (porB.get(t.bk) || 0) + 1);
  let sueltas = 0, enteros = 0;
  for (const [bk, n] of porB) {
    if (n <= 2) sueltas++;
    const al = state.albumByKey.get(bk);
    if (al && al._nt >= 4 && n === al._nt) enteros++;
  }

  const badgeDeDiez = `<span class="num">${deDiez}</span>`;
  const f1 = dTop
    ? texto('favoritos.lemaGeneroConDecada', { n: badgeDeDiez, genero: esc(generoProsa(gTop)), decada: nombreDecada(dTop) })
    : texto('favoritos.lemaGeneroSinDecada', { n: badgeDeDiez, genero: esc(generoProsa(gTop)) });
  const badgeSueltas = `<span class="num">${fmtNum(sueltas)}</span>`;
  const f2 = enteros === 1
    ? texto('favoritos.lemaAlbumesUno', { n: badgeSueltas })
    : texto('favoritos.lemaAlbumesVarios', { n: badgeSueltas, m: `<span class="num">${enteros}</span>` });
  return `${f1} ${f2}`;
}

// ------------------------------------------------------------------ plantillas

// Hasta n carátulas distintas de una lista de pistas.
function caratulas(pistas, n) {
  const ths = [], vistos = new Set();
  for (const t of pistas) {
    if (!t.bk || vistos.has(t.bk)) continue;
    vistos.add(t.bk);
    ths.push(t.th || '');
    if (ths.length >= n) break;
  }
  return ths;
}

/* El cartel de la sesión: las carátulas en abanico, el porqué del día y el
 * play. Van en orden inverso en el DOM para que la primera del lote quede
 * encima del mazo, que es la que de verdad abre. */
const DF_SESION = {
  es: new Intl.DateTimeFormat('es-ES', { weekday: 'long', day: 'numeric', month: 'long' }),
  en: new Intl.DateTimeFormat('en-US', { weekday: 'long', day: 'numeric', month: 'long' }),
};

function cartelSesion(s) {
  const pilas = caratulas(s.pistas, 5)
    .map(th => `<div class="pila">${arte(th, 160)}</div>`).reverse().join('');
  return `<a class="sesion" href="#/favoritos/hoy">
    <div class="sesion-pilas">${pilas}</div>
    <div class="sesion-txt">
      <div class="rotulo">${texto(CAPITULOS.hoy.tituloClave)} ${sep} ${DF_SESION[idiomaActual()].format(new Date())}</div>
      <div class="sesion-h">${esc(tituloSesion(s))}</div>
      <div class="sesion-rec">${recetaSesion(s)}</div>
    </div>
    <button class="play-grande" data-play="fav:hoy" title="${texto('favoritos.reproducirSesion')}">${I.play}</button>
  </a>`;
}

function tarjetaCinta(id, titulo, sub, pistas) {
  const mosaico = caratulas(pistas, 4).map(th => arte(th, 120)).join('');
  return `<a class="cinta" href="#/favoritos/${id}">
    <div class="cinta-mosaico">${mosaico}</div>
    <div class="cinta-txt">
      <div class="cinta-t">${esc(titulo)}</div>
      <div class="cinta-s">${sub}</div>
    </div>
    <button class="cinta-play" data-play="fav:${id}" title="${texto('vista.reproducir')}">${I.play}</button>
  </a>`;
}

function espectro(rotulo, columnas) {
  const cols = columnas.map(c => {
    const dentro = `<span class="esp-n num">${c.n || ''}</span>
      <span class="esp-b"><i style="--h:${Math.round(c.frac * 100)}%"></i></span>
      <span class="esp-a num">${esc(c.etiqueta)}</span>`;
    return c.href && c.n
      ? `<a class="esp-col" href="${c.href}">${dentro}</a>`
      : `<span class="esp-col muda">${dentro}</span>`;
  }).join('');
  return `<div class="espectro">
    <div class="rotulo espectro-cab">${esc(rotulo)}</div>
    <div class="esp-rejilla">${cols}</div>
  </div>`;
}

function espectroDecadas(favs) {
  const m = new Map();
  for (const t of favs) if (t._dec) m.set(t._dec, (m.get(t._dec) || 0) + 1);
  if (m.size < 2) return '';
  const decs = [...m.keys()];
  const min = Math.min(...decs), max = Math.max(...decs);
  const tope = Math.max(...m.values());
  const cols = [];
  for (let d = min; d <= max; d += 10) {
    const n = m.get(d) || 0;
    cols.push({ href: `#/favoritos/decada-${d}`, etiqueta: nombreDecada(d), n, frac: n / tope });
  }
  return espectro(texto('favoritos.espectroDecadasTitulo'), cols);
}

/* El diario: cuándo fuiste marcando. Necesita `rt` en el índice. Si falta en
 * muchas, o si casi todo cayó el mismo año —eso es una importación en bloque,
 * no una biografía—, no cuenta nada y no se enseña. Callarse es mejor que
 * enseñar una barra sola y hacerla pasar por un relato. */
function espectroDiario(favs) {
  const conRt = favs.filter(t => t.rt);
  if (conRt.length < favs.length * .6) return '';
  const m = new Map();
  for (const t of conRt) {
    const y = new Date(t.rt * 1000).getFullYear();
    m.set(y, (m.get(y) || 0) + 1);
  }
  const tope = Math.max(...m.values());
  if (m.size < 3 || tope / conRt.length > .8) return '';
  const años = [...m.keys()];
  const min = Math.min(...años), max = Math.max(...años);
  const cols = [];
  for (let y = min; y <= max; y++) {
    const n = m.get(y) || 0;
    cols.push({ href: `#/favoritos/marca-${y}`, etiqueta: String(y % 100).padStart(2, '0'), n, frac: n / tope });
  }
  return espectro(texto('favoritos.espectroDiarioTitulo'), cols);
}

// ------------------------------------------------------------------- portada

export function vistaFavoritos() {
  const favs = favoritas();
  if (!favs.length) {
    return vistaNada(texto('favoritos.vacio'));
  }

  const dur = favs.reduce((s, t) => s + (t.d || 0), 0);
  const firmas = porFirma(favs);
  const albumes = new Set(favs.map(t => t.bk).filter(Boolean));
  const s = sesionDelDia(favs);

  const unicas = capitulo('unicas');
  const { virgenes, calladas } = elFondo(favs);
  const siempre = capitulo('siempre');
  const añosCallada = calladas.length
    ? Math.max(1, Math.floor((Date.now() / 1000 - calladas[0].lv) / 31557600)) : 0;

  // Retratos de artista, para las tarjetas de los fieles.
  const retratos = new Map();
  for (const ar of state.artists) retratos.set(norm(ar.t), ar);
  const fieles = [...firmas.entries()]
    .filter(([et, g]) => g.length >= 8 && esFirmaReal(et))
    .sort((a, b) => b[1].length - a[1].length)
    .slice(0, 12);

  const espectros = [espectroDecadas(favs), espectroDiario(favs)].filter(Boolean);

  const cintas = [
    unicas && unicas.pistas.length ? tarjetaCinta('unicas', texto(CAPITULOS.unicas.tituloClave),
      `<span class="num">${fmtNum(unicas.pistas.length)}</span> ${plural('vista.artistas', unicas.pistas.length)} ${sep} ${texto('favoritos.unaCancionCadaUno')}`,
      unicas.pistas) : '',
    (virgenes.length || calladas.length) ? tarjetaCinta('fondo', texto(CAPITULOS.fondo.tituloClave),
      [virgenes.length ? plural('favoritos.fondoNuncaSonaron', virgenes.length, { n: `<span class="num">${virgenes.length}</span>` }) : '',
       calladas.length ? plural('favoritos.fondoCalladas', calladas.length, {
         n: `<span class="num">${calladas.length}</span>`, anios: texto('formato.anios', { n: añosCallada }),
       }) : '']
        .filter(Boolean).join(` ${sep} `), [...virgenes, ...calladas]) : '',
    siempre ? tarjetaCinta('siempre', texto(CAPITULOS.siempre.tituloClave),
      texto('favoritos.masEscuchadasConN', { n: `<span class="num">${siempre.pistas.length}</span>` }), siempre.pistas) : '',
  ].filter(Boolean).join('');

  return `
    <div class="hero fav-hero">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.tuMusica')}</span></div>
        <h1 class="hero-h1">${texto('favoritos.tituloPagina')}</h1>
        <div class="hero-meta">
          <span class="num">${fmtNum(favs.length)}</span> ${plural('favoritos.canciones', favs.length)} ${sep}
          ${fmtDurLong(dur)} ${sep}
          <span class="num">${fmtNum(firmas.size)}</span> ${plural('vista.artistas', firmas.size)} ${sep}
          <span class="num">${fmtNum(albumes.size)}</span> ${plural('vista.albumes', albumes.size)}
        </div>
        <p class="fav-lema">${lema(favs)}</p>
      </div>
    </div>

    ${cartelSesion(s)}

    ${cintas ? seccion(texto('favoritos.seccionCintas'), null, `<div class="cintas">${cintas}</div>`) : ''}

    ${fieles.length ? seccion(texto('favoritos.seccionFieles'), null,
      `<div class="rejilla ancha">${fieles.map(([et, g]) => {
        const ar = retratos.get(norm(et));
        const th = (ar && ar.th) || [...g].sort((a, b) => (b.vc || 0) - (a.vc || 0))[0].th || '';
        return tarjeta({
          href: `#/favoritos/artista-${encodeURIComponent(et)}`, img: th, tam: 300,
          titulo: et, sub: plural('favoritos.favoritasCount', g.length, { n: g.length }), redonda: true,
          play: `fav:artista-${encodeURIComponent(et)}`,
        });
      }).join('')}</div>`) : ''}

    ${espectros.length ? seccion(texto('favoritos.seccionMapaGusto'), null,
      `<div class="espectros">${espectros.join('')}</div>`) : ''}

    <div class="acciones fav-pie">
      <a class="fav-todas" href="#/favoritos/todas">${texto('favoritos.diarioCompletoLink', { n: fmtNum(favs.length) })} ${I.chevR}</a>
      <button class="accion" data-shuffle="fav:todas" title="${texto('favoritos.todasAleatorio')}">${I.shuffle}<span>${texto('favoritos.todasAleatorio')}</span></button>
    </div>
  `;
}

// ------------------------------------------------------------------ capítulo

export function vistaCapitulo(id) {
  const c = capitulo(id);
  if (!c) return vistaNada(texto('favoritos.capituloNoExiste'));
  const dur = c.pistas.reduce((s, t) => s + (t.d || 0), 0);
  const mosaico = caratulas(c.pistas, 4).map(th => arte(th, 300)).join('');

  const conFecha = !!c.fechaDe;
  const comun = (t) => ({
    conArte: true, conAlbum: true, ctx: `fav:${id}`,
    conFecha, fecha: conFecha ? c.fechaDe(t) : 0,
  });

  let cuerpo = '';
  if (c.grupos && c.grupos.length) {
    let i = 0;
    for (const g of c.grupos) {
      cuerpo += `<div class="disco-sep"><span class="rotulo">${esc(g.rotulo)}</span></div>`;
      for (let j = 0; j < g.n; j++, i++) {
        cuerpo += filaPista(c.pistas[i], i, comun(c.pistas[i]));
      }
    }
  } else {
    cuerpo = c.pistas.map((t, i) => filaPista(t, i, comun(t))).join('');
  }

  return `
    <div class="hero">
      <div class="hero-mosaico">${mosaico}</div>
      <div class="hero-txt">
        <div class="hero-tipo">
          <a class="rotulo fav-volver" href="#/favoritos">${texto('favoritos.tituloPagina')}</a>
          <span class="rotulo fav-tipo">${sep} ${texto('favoritos.capituloRotulo')}</span>
        </div>
        <h1 class="hero-h1">${esc(c.titulo)}</h1>
        <div class="hero-meta">
          <span class="num">${fmtNum(c.pistas.length)}</span> ${plural('favoritos.canciones', c.pistas.length)} ${sep}
          ${fmtDurLong(dur)}${c.sub ? ` ${sep} ${c.sub}` : ''}
        </div>
      </div>
    </div>
    <div class="acciones">
      <button class="play-grande" data-play="fav:${id}" title="${texto('vista.reproducir')}">${I.play}</button>
      <button class="accion" data-shuffle="fav:${id}" title="${texto('favoritos.todasAleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-cola="fav:${id}" title="${texto('vista.anadirCola')}">${I.cola}</button>
    </div>
    <div class="pistas" style="--cols:${columnasPistas({ conAlbum: true, conFecha })}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span><span>${texto('vista.album')}</span>${
        conFecha ? `<span class="cab-fecha">${texto('favoritos.colMarcada')}</span>` : ''
      }${cabRepro()}<span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${cuerpo}
    </div>`;
}
