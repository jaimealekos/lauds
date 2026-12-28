// Estado central + índice de biblioteca con filtrado/ordenación en memoria.
// Con ~36k pistas todo se hace en el cliente: filtrar es un bucle de milisegundos.

import { norm, fmtNum, conDecimales } from './fmt.js';
import { idiomaActual, texto } from './idiomas.js';
import { dentroDe, padreDe, partes } from './rutas.js';

// Un collator por idioma: el orden alfabético no se puede escribir a mano.
const COLADORES = {
  es: new Intl.Collator('es', { sensitivity: 'base', numeric: true }),
  en: new Intl.Collator('en', { sensitivity: 'base', numeric: true }),
};
export const collator = { compare: (a, b) => COLADORES[idiomaActual()].compare(a, b) };

/* Las capacidades las decide el servidor. Por defecto todo está disponible: un
 * servidor viejo no manda el bloque. */
export function laudstatsDisponible(meta = state.meta) {
  if (!meta || !meta.capacidades) return true;
  return !!meta.capacidades.laudstats;
}

export const state = {
  meta: null,            // /api/meta
  sectionId: null,
  tracks: [],            // índice slim (ver server.js slimTrack) + campos derivados _*
  byKey: new Map(),      // ratingKey -> track
  filtered: [],          // vista actual (array de tracks)
  view: {
    q: '',
    genres: new Set(),
    artists: new Set(),   // ak
    albums: new Set(),    // bk
    folders: new Set(),
    codecs: new Set(),
    decades: new Set(),
    yearMin: null, yearMax: null,
    addedDays: null,
    ratingMin: null,
    sort: { col: 'artist', dir: 1 },
  },
  playlists: [],
  collections: [],       // colecciones de álbumes de la sección actual
  mode: 'tracks',        // 'tracks' = playlists/pistas · 'albums' = colecciones
  albums: [],            // índice de álbumes derivado de las pistas
  albumByKey: new Map(),
  artists: [],           // índice de artistas (para el navegador de artistas)
  artistByKey: new Map(),
  current: null,         // {kind,key,title,items:[],...} lo abierto en el editor
  playing: null,         // track en pre-escucha
  indexVersion: 0,       // sube con cada setIndex; las cachés de vista lo miran
};

/* La fuente de la tabla depende del modo: en 'albums' el navegador lista
 * álbumes, no pistas. Los objetos álbum llevan a propósito los MISMOS nombres
 * de campo que las pistas (k, t, a, ak, b, bk, y, d, z, c, f, ad, _g…), así que
 * filtros, ordenación y facetas funcionan sobre los dos sin duplicar nada. */
export function activeSource() {
  return state.mode === 'albums' ? state.albums : state.tracks;
}

export function setMode(mode) {
  if (state.mode === mode) return;
  state.mode = mode;
  // Los filtros por álbum concreto no tienen sentido al listar álbumes, y al
  // revés tampoco molestan; el resto (género, artista, carpeta…) sí se conserva.
  state.view.albums.clear();
  applyView();
  emit('mode');
}

// ------------------------------------------------------------------ pub/sub

const listeners = new Map();
export function on(event, fn) {
  if (!listeners.has(event)) listeners.set(event, new Set());
  listeners.get(event).add(fn);
}
export function emit(event, data) {
  const set = listeners.get(event);
  if (set) for (const fn of set) fn(data);
}

// ------------------------------------------------------------- índice library

// Década de un año (1979 → 1970); 0 si no hay año.
export function decadaDe(anio) {
  return anio ? anio - (anio % 10) : 0;
}

/* Las vistas y cachés que dependen del índice se suscriben aquí: cada setIndex
 * las avisa aunque no se estén viendo, para que la próxima vez que se miren
 * recalculen en vez de enseñar lo de antes (Inicio y su «Añadido hace poco»
 * incluidos; ver main.js). Devuelve la baja. */
const oyentesIndice = new Set();

export function alCambiarIndice(fn) {
  oyentesIndice.add(fn);
  return () => oyentesIndice.delete(fn);
}

/* El último índice tal como lo mandó el servidor. Lo visible sale siempre de él
 * pasando por `pistasVisibles`: Edición lo usa para que sus cambios de ruta aún
 * sin asentar se vean y sobrevivan a un índice anterior a ellos. */
let indiceServidor = null;
let pistasVisibles = (payload) => payload.tracks || [];

export function fijarPistasVisibles(fn) {
  pistasVisibles = fn;
}

export function indiceDelServidor() {
  return indiceServidor;
}

/* Ajustes de oídas («cheat codes»): diferencia que se suma al número que dice
 * Plex. Se indexan por la clave de pista en texto, como los manda el servidor. */
let ajustesOidas = Object.create(null);

export function ponerAjustesOidas(mapa) {
  const nuevos = Object.create(null);
  if (mapa && typeof mapa === 'object') {
    for (const [clave, valor] of Object.entries(mapa)) {
      const ajuste = Number(valor);
      if (Number.isFinite(ajuste) && ajuste !== 0) nuevos[String(clave)] = Math.trunc(ajuste);
    }
  }
  ajustesOidas = nuevos;
}

function ajusteDeOidas(clave) {
  return ajustesOidas[String(clave)] || 0;
}

/* Cada pista guarda en `_vp` el número de Plex y en `vc` el visible, que es
 * `max(0, _vp + ajuste)`. Si ya viene derivada de un setIndex anterior, no se
 * vuelve a leer `vc` como si fuera la cifra de Plex. */
function aplicarAjusteOidas(t) {
  if (t._vp == null) t._vp = t.vc || 0;
  t.vc = Math.max(0, t._vp + ajusteDeOidas(t.k));
}

/* Para una pista que no está en el índice (una playlist con música de otra
 * biblioteca): la devuelve con su número ya ajustado. */
export function conAjusteOidas(t) {
  aplicarAjusteOidas(t);
  return t;
}

/* Pone el ajuste de la pista k y rehace su número y el de su álbum. Devuelve el
 * ajuste que había, o null si la pista no está en el índice. */
export function fijarAjusteOidas(k, ajuste) {
  const t = state.byKey.get(Number(k));
  if (!t) return null;
  const previo = ajusteDeOidas(t.k);
  const anterior = t.vc || 0;
  if (ajuste === 0) delete ajustesOidas[String(t.k)];
  else ajustesOidas[String(t.k)] = ajuste;
  aplicarAjusteOidas(t);
  const al = state.albumByKey.get(t.bk);
  if (al) al.vc = Math.max(0, (al.vc || 0) + (t.vc - anterior));
  return previo;
}

/* El ajuste con el que la pista k enseña `total` oídas; null si no está en el
 * índice. */
export function ajusteParaOidas(k, total) {
  const t = state.byKey.get(Number(k));
  if (!t) return null;
  return Math.max(0, Math.trunc(Number(total) || 0)) - (t._vp ?? t.vc ?? 0);
}

/* Se deriva la base y no solo lo visible: las copias que hace la pila salen de
 * ella, y los cambios al vuelo de editar también la tocan. */
export function setIndex(payload) {
  indiceServidor = payload;
  for (const t of payload.tracks || []) aplicarAjusteOidas(t);
  derivarPistas(payload.tracks || [], payload, false);
  publicarIndice(payload, pistasVisibles(payload, true), false);
}

/* Recalcula lo visible con el mismo índice del servidor: es lo que cuesta cada
 * clic de renombrar o mover, así que solo se derivan las pistas que cambiaron. */
export function republicarIndice() {
  if (!indiceServidor || esDeOtraSeccion(indiceServidor)) return;
  anotarEnLaBase();
  publicarIndice(indiceServidor, pistasVisibles(indiceServidor, false), true);
}

/* Mientras carga otra sección, el índice guardado aún es el de la anterior. */
function esDeOtraSeccion(payload) {
  return state.sectionId != null && !!payload.section && String(payload.section.id) !== String(state.sectionId);
}

/* Lo que el usuario cambia sobre una fila visible (nota, escuchas) puede estar en
 * una copia de la pila; pasa a la base para que no se pierda al recalcularla. */
const CAMPOS_ANOTADOS = ['r', 'vc', 'lv', '_vp'];

function anotarEnLaBase() {
  for (const base of indiceServidor.tracks || []) {
    const visible = state.byKey.get(base.k);
    if (!visible || visible === base) continue;
    for (const campo of CAMPOS_ANOTADOS) {
      if (campo === '_vp' && visible._vp == null) continue;
      base[campo] = visible[campo];
    }
  }
}

/* Un cambio de rutas no altera lo que la vista filtra ni su orden, salvo que mire
 * la ruta (búsqueda, carpeta, columna de ruta): entonces basta cambiar cada fila
 * por su copia nueva. Reordenar 37 918 pistas se comía 40 ms del clic. */
function refrescarVistaTrasRutas() {
  const v = state.view;
  if (v.q || v.folders.size || v.sort.col === 'path') {
    applyView();
    return;
  }
  const porClave = state.mode === 'albums' ? state.albumByKey : state.byKey;
  state.filtered = state.filtered.map((fila) => porClave.get(fila.k)).filter(Boolean);
  emit('filtered');
}

/* Rellena los campos derivados de cada pista. Con `conservarDerivados`, solo los
 * de las pistas cuya ruta cambió desde la última vez. */
function derivarPistas(tracks, payload, conservarDerivados) {
  const albums = payload.albums || {};
  const artists = payload.artists || {};
  const locations = (payload.section && payload.section.locations) || [];
  for (const t of tracks) {
    const al = albums[t.bk];
    const ar = artists[t.ak];
    if (!t.a && ar) t.a = ar.t;
    if (conservarDerivados && t._fDerivada === t.f) continue;
    t._fDerivada = t.f;
    t._g = (al && al.g && al.g.length) ? al.g : ((ar && ar.g) || []);
    if (!t.y && al && al.y) t.y = al.y;
    /* Y la carátula, por lo mismo que el año: Plex manda algunas pistas con
     * `thumb` y `parentThumb` vacíos aunque SU ÁLBUM sí tenga portada, y esa
     * portada ya viaja en este mismo índice. Sin esta línea, la fila se queda
     * con el hueco mientras la tarjeta del disco —que mira el álbum— la
     * enseña. Son 138 pistas de 7 álbumes, y no cuesta una petición. Lo que la
     * pista trae no se pisa nunca: en un recopilatorio cada tema puede tener
     * la suya. */
    if (!t.th && al && al.th) t.th = al.th;
    t._dec = decadaDe(t.y);
    t._folder = folderOf(t.f, locations);
    t._q = norm(`${t.t}\n${artistLabel(t)}\n${t.b}\n${t.f}\n${t._g.join('\n')}`);
    t._st = norm(t.t);
    t._sa = norm(artistLabel(t));
    t._sb = norm(t.b);
  }
}

function publicarIndice(payload, tracks, soloRutas) {
  const albums = payload.albums || {};
  const artists = payload.artists || {};
  derivarPistas(tracks, payload, true);
  // Nombres por id, en una pasada. Sin esto, cada etiqueta del popover de
  // facetas costaba un find() sobre 36k pistas (620 artistas = 22M pasos).
  const artistNames = new Map();
  const albumNames = new Map();
  for (const t of tracks) {
    if (t.ak && !artistNames.has(t.ak)) artistNames.set(t.ak, t.a || '');
    if (t.bk && !albumNames.has(t.bk)) albumNames.set(t.bk, t.b || String(t.bk));
  }
  state.tracks = tracks;
  state.byKey = new Map(tracks.map(t => [t.k, t]));
  state.artistMeta = artists;
  state.albumMeta = albums;
  buildAlbums(tracks);
  buildArtists(tracks, artists);
  state.artistNames = artistNames;
  state.albumNames = albumNames;
  state.indexMeta = { builtAt: payload.builtAt, section: payload.section, server: payload.server };
  if (soloRutas) refrescarVistaTrasRutas(); else applyView();
  // El índice ha cambiado: avisa a quien tenga cachés colgadas de él.
  state.indexVersion++;
  for (const fn of oyentesIndice) fn();
}

/* Agrupa las pistas ya indexadas en álbumes. Una sola pasada sobre las 36k
 * pistas: no hace falta pedirle nada más a Plex para tener el navegador de
 * álbumes completo, con su duración, tamaño, formato y carpeta en disco. */
function buildAlbums(tracks) {
  const map = new Map();
  for (const t of tracks) {
    if (!t.bk) continue;
    let al = map.get(t.bk);
    if (!al) {
      al = {
        k: t.bk, t: t.b || texto('store.sinAlbum'), b: t.b || '', bk: t.bk,
        a: t.a || '', ak: t.ak || 0,
        y: t.y || 0, d: 0, z: 0, ad: 0, th: t.th || '',
        f: dirOf(t.f), c: '', _g: t._g, _folder: t._folder,
        n: 0, dn: 1, _nt: 0, r: 0, vc: 0,
        // La última vez que sonó ALGUNA de sus pistas: es de donde sale cuánto
        // lleva callado un disco, que no se deduce ni de `vc` ni de `ad`.
        lv: 0,
        _codecs: new Map(),
      };
      map.set(t.bk, al);
    }
    al._nt++;
    al.d += t.d || 0;
    al.z += t.z || 0;
    if ((t.ad || 0) > al.ad) al.ad = t.ad || 0;
    if ((t.lv || 0) > al.lv) al.lv = t.lv || 0;
    if (!al.y && t.y) al.y = t.y;
    if (!al.th && t.th) al.th = t.th;
    if (!al.f) al.f = dirOf(t.f);
    if ((t.r || 0) > al.r) al.r = t.r || 0;
    al.vc += t.vc || 0;
    if (t.c) {
      const e = al._codecs.get(t.c) || { n: 0, z: 0, d: 0 };
      e.n++; e.z += t.z || 0; e.d += t.d || 0;
      al._codecs.set(t.c, e);
    }
    if (!al._g.length && t._g.length) al._g = t._g;
  }
  const meta = state.albumMeta || {};
  const albums = [];
  for (const al of map.values()) {
    // (el bitrate se calcula más abajo, con el formato ya decidido)
    const m = meta[al.k];
    if (m) {
      if (m.th) al.th = m.th;
      if (m.bl) al.bl = m.bl;
      if (m.st) al.st = m.st;
      if (m.y && !al.y) al.y = m.y;
      if (m.ap) al.ap = m.ap;
    }
    // Formato dominante del disco: hay 10 álbumes en la biblioteca que mezclan.
    let best = '', mejor = null;
    for (const [c, e] of al._codecs) if (!mejor || e.n > mejor.n) { best = c; mejor = e; }
    al.c = best;
    /* El bitrate se saca SOLO de las pistas de ese formato. Sumando todo, un
     * disco de MP3 con un par de FLAC sueltos salía a «MP3 · 486 kbps», que es
     * imposible —el MP3 no pasa de 320— y parece un error del programa. */
    al._br = (mejor && mejor.z && mejor.d) ? Math.round((mejor.z * 8) / mejor.d) : 0;
    al._mezcla = al._codecs.size > 1;
    delete al._codecs;
    al._dec = decadaDe(al.y);
    al._st = norm(al.t);
    al._sa = norm(artistLabel(al));
    al._sb = norm(al.t);
    al._q = norm(`${al.t}\n${artistLabel(al)}\n${al.f}\n${al._g.join('\n')}`);
    albums.push(al);
  }
  state.albums = albums;
  state.albumByKey = new Map(albums.map(a => [a.k, a]));
}

/* Índice de artistas: se cuenta lo que cada uno tiene a partir de las pistas y
 * se le pega la carátula y los colores que Plex ya calculó. Es lo que alimenta
 * la vista de artistas sin una sola petición extra. */
function buildArtists(tracks, meta) {
  const map = new Map();
  for (const t of tracks) {
    if (!t.ak) continue;
    let ar = map.get(t.ak);
    if (!ar) {
      const m = meta[t.ak] || {};
      ar = {
        k: t.ak, t: m.t || t.a || '', th: m.th || '', ar: m.ar || '', bl: m.bl || '',
        g: m.g || [], _nt: 0, _na: 0, d: 0, ad: 0, _albums: new Set(),
      };
      if (m.ap) ar.ap = m.ap;
      map.set(t.ak, ar);
    }
    ar._nt++;
    ar.d += t.d || 0;
    if ((t.ad || 0) > ar.ad) ar.ad = t.ad || 0;
    if (t.bk) ar._albums.add(t.bk);
    if (!ar.g.length && t._g.length) ar.g = t._g;
  }
  const out = [];
  for (const ar of map.values()) {
    ar._na = ar._albums.size;
    delete ar._albums;
    ar.a = ar.t;                       // para reutilizar los mismos ordenadores
    ar._st = norm(ar.t);
    ar._sa = ar._st;
    ar._sb = ar._st;
    ar._q = norm(`${ar.t}\n${ar.g.join('\n')}`);
    ar._dec = 0;
    ar._folder = '';
    ar.n = 0; ar.dn = 1; ar.y = 0; ar.z = 0; ar.c = '';
    out.push(ar);
  }
  out.sort((a, b) => collator.compare(a._st, b._st));
  state.artists = out;
  state.artistByKey = new Map(out.map(a => [a.k, a]));
}

/* Una pista que acaba de contar como escuchada se anota también en el índice
 * que el navegador tiene en memoria: si no, hasta la siguiente reconstrucción
 * su disco seguiría saliendo como «nunca sonó» o «callado» en «Del fondo del
 * armario». Sube `vc` y pone `lv` al momento dado, tanto en la pista como en su
 * disco. Es lógica pura sobre `state`: no emite eventos ni toca el DOM. */
export function anotarEscuchaEnIndice(k, enS) {
  const t = state.tracks.find((x) => x.k === k);
  if (!t) return null;
  if (t._vp == null) t._vp = t.vc || 0;
  const anterior = t.vc || 0;
  t._vp += 1;
  t.vc = Math.max(0, t._vp + ajusteDeOidas(t.k));
  t.lv = Math.max(t.lv || 0, enS);
  const al = state.albumByKey.get(t.bk);
  if (al) {
    al.vc = Math.max(0, (al.vc || 0) + (t.vc - anterior));
    al.lv = Math.max(al.lv, enS);
  }
  return t;
}

/* Comparador del orden «Año», para `sort`: del más viejo al más nuevo y los
 * discos sin año al final. `sort` es estable, así que a igual año (o sin año
 * ninguno de los dos) se conserva el orden en que llegan. */
export function compararPorAnio(a, b) {
  if (a.y && b.y) return a.y - b.y;
  if (a.y) return -1;
  if (b.y) return 1;
  return 0;
}

// Orden de los discos de un artista: del más nuevo al más viejo y, a igual año, por título.
export function compararRecientesPrimero(a, b) {
  return (b.y || 0) - (a.y || 0) || collator.compare(a._st, b._st);
}

// Todos los álbumes de un artista, del más nuevo al más viejo.
export function albumsOf(ak) {
  return state.albums.filter(a => a.ak === ak).sort(compararRecientesPrimero);
}

// Pistas de un álbum, en orden de disco y pista.
export function tracksOf(bk) {
  return state.tracks.filter(t => t.bk === bk)
    .sort((a, b) => (a.dn || 1) - (b.dn || 1) || (a.n || 0) - (b.n || 0));
}

// Las mejores pistas de un artista (más escuchadas primero).
export function topTracksOf(ak, n = 5) {
  return state.tracks.filter(t => t.ak === ak)
    .sort((a, b) => (b.vc || 0) - (a.vc || 0) || (b.r || 0) - (a.r || 0) ||
      collator.compare(a._st, b._st))
    .slice(0, n);
}

/* Las favoritas de un artista: nota máxima —`r >= 10`, que en la escala de
 * Plex es «10 de 10», no «10 de 5»—, de más escuchada a menos. Es el mismo
 * corte que usa favoritos.js para la antología global (su constante
 * `NOTA_FAV`); se repite el número en vez de importarlo de allí porque
 * favoritos.js ya importa de store.js, y la importación al revés sería un
 * ciclo. */
export function favTracksOf(ak) {
  return state.tracks.filter(t => t.ak === ak && (t.r || 0) >= 10)
    .sort((a, b) => (b.vc || 0) - (a.vc || 0) || collator.compare(a._st, b._st));
}

/* Las `ak` de los artistas con alguna favorita, para la opción «Con favoritos»
 * del navegador de artistas. El corte es el mismo `r >= 10` de favTracksOf, y
 * igual que allí el número se repite en vez de importar `NOTA_FAV` de
 * favoritos.js: ese módulo ya importa de store.js y la importación al revés
 * sería un ciclo. Se recorre `state.tracks` UNA vez y se van apuntando las `ak`
 * en el Set, en vez de una pasada por artista (serían cientos de filtrados por
 * pintado); es una consulta viva, no cacheada, así que sigue a las notas que se
 * ponen durante la sesión. */
export function artistasConFavoritas() {
  const favs = new Set();
  for (const t of state.tracks) if (t.ak && (t.r || 0) >= 10) favs.add(t.ak);
  return favs;
}

// Directorio que contiene el fichero (la carpeta del álbum en el disco).
function dirOf(file) {
  if (!file) return '';
  /* Sin padre (un nombre suelto) se devuelve tal cual, como antes: un álbum
   * sin carpeta no se queda con la ruta vacía. */
  return padreDe(file) || file;
}

/* Al cambiar de sección, los ids de artista/álbum/carpeta de los filtros son de
 * otra biblioteca: dejarlos puestos daría una lista vacía con chips ilegibles. */
export function resetForSection() {
  const v = state.view;
  v.q = '';
  v.genres.clear(); v.artists.clear(); v.albums.clear(); v.folders.clear();
  v.codecs.clear(); v.decades.clear();
  v.yearMin = v.yearMax = v.addedDays = v.ratingMin = null;
  state.tracks = [];
  state.filtered = [];
  state.byKey = new Map();
  state.albums = [];
  state.albumByKey = new Map();
  state.artists = [];
  state.artistByKey = new Map();
  state.collections = [];
  state.artistNames = new Map();
  state.albumNames = new Map();
  const search = document.getElementById('search');
  if (search) search.value = '';
  emit('filtered');
}

function folderOf(file, locations) {
  if (!file) return '';
  for (const loc of locations) {
    if (dentroDe(file, loc)) {
      const bajo = partes(file).slice(partes(loc).length);
      return bajo.length > 1 ? bajo[0] : '';
    }
  }
  // fallback: penúltimo directorio
  const piezas = partes(file);
  return piezas.length > 2 ? piezas[piezas.length - 3] : '';
}

// -------------------------------------------------------------------- filtros

export function hasActiveFilters() {
  const v = state.view;
  return !!(v.q || v.genres.size || v.artists.size || v.albums.size || v.folders.size ||
    v.codecs.size || v.decades.size || v.yearMin != null || v.yearMax != null ||
    v.addedDays != null || v.ratingMin != null);
}

export function clearFilters() {
  const v = state.view;
  v.q = '';
  v.genres.clear(); v.artists.clear(); v.albums.clear(); v.folders.clear();
  v.codecs.clear(); v.decades.clear();
  v.yearMin = v.yearMax = v.addedDays = v.ratingMin = null;
  applyView();
}

function predicate(v, now) {
  const qTokens = v.q ? norm(v.q).split(/\s+/).filter(Boolean) : null;
  const addedCut = v.addedDays != null ? now - v.addedDays * 86400 : null;
  return (t) => {
    if (qTokens) {
      for (const tok of qTokens) if (!t._q.includes(tok)) return false;
    }
    if (v.artists.size && !v.artists.has(t.ak)) return false;
    if (v.albums.size && !v.albums.has(t.bk)) return false;
    if (v.folders.size && !v.folders.has(t._folder)) return false;
    if (v.codecs.size && !v.codecs.has(t.c)) return false;
    if (v.decades.size && !v.decades.has(t._dec)) return false;
    if (v.genres.size) {
      let hit = false;
      for (const g of t._g) if (v.genres.has(g)) { hit = true; break; }
      if (!hit) return false;
    }
    if (v.yearMin != null && (!t.y || t.y < v.yearMin)) return false;
    if (v.yearMax != null && (!t.y || t.y > v.yearMax)) return false;
    if (addedCut != null && t.ad < addedCut) return false;
    if (v.ratingMin != null && (t.r || 0) < v.ratingMin) return false;
    return true;
  };
}

// ---------------------------------------------------------------- ordenación

const byArtist = (a, b) =>
  collator.compare(a._sa, b._sa) || collator.compare(a._sb, b._sb) ||
  (a.dn || 1) - (b.dn || 1) || a.n - b.n;

const byAlbum = (a, b) =>
  collator.compare(a._sb, b._sb) || collator.compare(a._sa, b._sa) ||
  (a.dn || 1) - (b.dn || 1) || a.n - b.n;

const SORTERS = {
  title: (a, b) => collator.compare(a._st, b._st) || byArtist(a, b),
  artist: byArtist,
  album: byAlbum,
  year: (a, b) => (a.y || 0) - (b.y || 0) || byArtist(a, b),
  dur: (a, b) => a.d - b.d,
  added: (a, b) => a.ad - b.ad || byArtist(a, b),
  plays: (a, b) => (a.vc || 0) - (b.vc || 0) || byArtist(a, b),
  rating: (a, b) => (a.r || 0) - (b.r || 0) || byArtist(a, b),
  path: (a, b) => (a.f < b.f ? -1 : a.f > b.f ? 1 : 0),
  size: (a, b) => (a.z || 0) - (b.z || 0),
  br: (a, b) => (bitrateOf(a)) - (bitrateOf(b)),
  genre: (a, b) => collator.compare(a._g[0] || '￿', b._g[0] || '￿') || byArtist(a, b),
  codec: (a, b) => collator.compare(a.c, b.c) || byArtist(a, b),
  ntracks: (a, b) => (a._nt || 0) - (b._nt || 0) || byArtist(a, b),
};

/* Bitrate real de una pista, en kbps.
 *
 * Se calcula de tamaño y duración en vez de fiarlo al dato de Plex, y no por
 * capricho: el listado masivo del que sale el índice NO trae el bitrate —hay
 * que pedir pista por pista para que aparezca—, y encima el cálculo da lo
 * mismo. Comprobado contra tres pistas: 822, 975 y 787 kbps, cero de
 * diferencia. En un FLAC además es el único número honesto, porque comprime
 * distinto en cada tema; y en un MP3 de tasa variable dice lo que de verdad
 * ocupa, no la etiqueta nominal. */
export function bitrateOf(t) {
  if (t.z && t.d) return Math.round((t.z * 8) / t.d); // z bytes, d milisegundos
  return t.br || 0;
}

/* «FLAC · 822 kbps · 16 bits · 44,1 kHz». El formato a secas no dice nada:
 * entre un MP3 de 128 y uno de 320 hay un abismo, y dos FLAC del mismo disco
 * se llevan trescientos kbps.
 *
 * Si se ha traído la ficha técnica de Plex (`tec`), manda esa, que es el
 * bitrate real del audio. Si no, se calcula de tamaño÷duración: exacto en un
 * FLAC normal, pero se calla el número cuando sale imposible para el formato
 * —carátula incrustada, o disco entero en un solo fichero con CUE—, porque
 * más vale decir «MP3» a secas que soltar un «MP3 · 432 kbps» que no existe. */
const TECHO = { mp3: 320, aac: 512, ogg: 500, opus: 510, wma: 385, vorbis: 500 };

export function formatoDetalle(x, tec) {
  const fmt = ((tec && tec.codec) || x.c || '').toUpperCase();
  const partes = [];
  let br = tec && tec.br ? tec.br : 0;
  if (!br) {
    const calc = x._br || bitrateOf(x);
    const techo = TECHO[(x.c || '').toLowerCase()];
    if (calc && (!techo || calc <= techo * 1.02)) br = calc;
  }
  if (fmt) partes.push(fmt);
  if (br) partes.push(`${fmtNum(br)} kbps`);
  if (tec && tec.bd) partes.push(`${tec.bd} bits`);
  if (tec && tec.hz) partes.push(`${conDecimales(tec.hz / 1000, 1)} kHz`);
  if (tec && tec.ch === 1) partes.push('mono');
  if (x._mezcla) partes.push(texto('store.mezclaFormatos'));
  return partes.join(' · ');
}

export function applyView() {
  const v = state.view;
  const t0 = performance.now();
  const pred = predicate(v, Math.floor(Date.now() / 1000));
  const out = [];
  const src = activeSource();
  for (let i = 0; i < src.length; i++) {
    const t = src[i];
    if (pred(t)) out.push(t);
  }
  const sorter = SORTERS[v.sort.col] || byArtist;
  out.sort(v.sort.dir === 1 ? sorter : (a, b) => -sorter(a, b));
  state.filtered = out;
  state.filterMs = performance.now() - t0;
  emit('filtered');
}

export function setSort(col) {
  const s = state.view.sort;
  if (s.col === col) s.dir = -s.dir;
  else {
    s.col = col;
    s.dir = (col === 'added' || col === 'plays' || col === 'rating' || col === 'size' || col === 'br') ? -1 : 1;
  }
  applyView();
}

// --------------------------------------------------------------------- facets

export function facetCounts(field) {
  // Cuenta sobre el resultado de aplicar todos los filtros MENOS el propio.
  const v = state.view;
  const saved = { genres: v.genres, artists: v.artists, albums: v.albums, folders: v.folders, codecs: v.codecs, decades: v.decades };
  const emptySet = new Set();
  const masked = { ...saved };
  masked[field] = emptySet;
  Object.assign(v, masked);
  const pred = predicate(v, Math.floor(Date.now() / 1000));
  const counts = new Map();
  for (const t of activeSource()) {
    if (!pred(t)) continue;
    if (field === 'genres') {
      for (const g of t._g) counts.set(g, (counts.get(g) || 0) + 1);
    } else if (field === 'artists') {
      if (t.ak) counts.set(t.ak, (counts.get(t.ak) || 0) + 1);
    } else if (field === 'albums') {
      if (t.bk) counts.set(t.bk, (counts.get(t.bk) || 0) + 1);
    } else if (field === 'folders') {
      if (t._folder) counts.set(t._folder, (counts.get(t._folder) || 0) + 1);
    } else if (field === 'codecs') {
      if (t.c) counts.set(t.c, (counts.get(t.c) || 0) + 1);
    } else if (field === 'decades') {
      if (t._dec) counts.set(t._dec, (counts.get(t._dec) || 0) + 1);
    }
  }
  Object.assign(v, saved);
  return counts;
}

/* Plex deja el nombre vacío en los artistas que no ha llegado a identificar.
 * Se dice tal cual en vez de inventarse uno: esos álbumes siguen encontrándose
 * por su ruta en disco, que sí lleva el nombre real y entra en la búsqueda.
 *
 * Esta constante es el marcador interno que compara `doctor.js` (fuera del
 * alcance de idiomas-biblioteca, aún sin traducir): no es el texto que ven las
 * pantallas traducidas, que sale de `texto('vista.artistaDesconocido')` en
 * `artistLabel`/`artistName`. */
export const SIN_ARTISTA = 'Artista desconocido';

// Nombre a mostrar de una pista o álbum (originalTitle manda en recopilatorios).
export function artistLabel(t) {
  return (t && (t.oa || t.a)) || texto('vista.artistaDesconocido');
}

// Nombres de artistas/álbumes para los popovers (id -> etiqueta), desde los
// mapas construidos en setIndex: O(1) por etiqueta.
export function artistName(ak) {
  if (!state.artistNames || !state.artistNames.has(ak)) return String(ak);
  return state.artistNames.get(ak) || texto('vista.artistaDesconocido');
}
export function albumName(bk) {
  return (state.albumNames && state.albumNames.get(bk)) || String(bk);
}
