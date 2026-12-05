// Funciones puras del módulo Soulseek sobre la biblioteca: qué discos de
// MusicBrainz ya se tienen, a qué carpeta debe ir uno nuevo y cómo se llamará
// su carpeta. Sin DOM ni store.js: las vistas las importan sin ciclos y las
// pruebas las cargan en Node.

import { norm } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { padreDe, nombreDe, nombrePropuesto, errorDeNombre, CARACTERES_PROHIBIDOS } from './edicion-utiles.js';
import { unir } from './rutas.js';

export const MAX_CHIPS_CARPETA = 4;
export const MAX_NOMBRES = 3;
// Fracción de los discos del artista que debe haber en la carpeta elegida, por
// encima de la cual se fía de ella sin mirar géneros.
export const UMBRAL_ALTA = 0.5;
// Margen (en proporción) por debajo del cual una sugerencia de confianza
// `media` gana «por poco»: no está claro dónde va y manda la última carpeta
// que el usuario eligió (T19).
export const MARGEN_MEDIA = 0.15;
export const ESTADOS_ACTIVOS = ['en-cola', 'conectando', 'esperando', 'descargando', 'verificando', 'moviendo', 'etiquetando', 'escaneando'];

const MAX_GENEROS = 3;
const SUBDIRECTORIO_DESCARGAS = '.lauds-descargas';
const PATRON_POR_DEFECTO = 'artista-anio-titulo';
const ORDEN_PATRONES = ['artista-anio-titulo', 'artista-titulo-anio', 'anio-titulo'];
const ORDEN_GRUPOS = ['albumes', 'eps', 'directos', 'recopilatorios', 'otros', 'colaboraciones'];
const SUBTIPOS = [
  ['Live', 'disco.directo'],
  ['Compilation', 'disco.recopilatorio'],
  ['Soundtrack', 'disco.bandaSonora'],
  ['Remix', 'disco.remezclas'],
];

export function esActivo(trabajo) {
  return ESTADOS_ACTIVOS.includes(trabajo.estado);
}

// ------------------------------------------------------------- títulos y discos

const RX_BLOQUES = /\([^)]*\)|\[[^\]]*\]/g;
const RX_NO_ALFANUMERICO = /[^\p{L}\p{N}]+/gu;
const RX_ARTICULO = /^the\s+/;

/* El título sin lo que cambia de una edición a otra: '(2011 Remaster)', el «The»
 * inicial, la puntuación y las mayúsculas. */
export function tituloComparable(titulo) {
  const sinBloques = norm(titulo).replace(RX_BLOQUES, ' ').replace(/&/g, ' and ').trim();
  return sinBloques.replace(RX_ARTICULO, '').replace(RX_NO_ALFANUMERICO, ' ').trim();
}

/* La `k` del disco de la biblioteca que casa con el de MusicBrainz; con varios,
 * el de año más cercano. */
export function claveDeDisco(discoMb, albumesArtista) {
  const titulo = tituloComparable(discoMb.titulo);
  const candidatos = albumesArtista.filter((al) => tituloComparable(al.t) === titulo);
  if (!candidatos.length) return null;
  const distancia = (al) => (discoMb.anio && al.y ? Math.abs(al.y - discoMb.anio) : Infinity);
  let mejor = candidatos[0];
  for (const al of candidatos) {
    if (distancia(al) < distancia(mejor)) mejor = al;
  }
  return mejor.k;
}

const terminadoDe = (trabajo) => trabajo.terminado || 0;

/* Qué se ve en la portada de cada disco: bajando, en cola, ya lo tengo o falló
 * la última vez. En ese orden de prioridad. */
export function estadoDeDiscos(discosMb, albumesArtista, trabajos) {
  const estados = new Map();
  for (const disco of discosMb) {
    const propios = trabajos.filter((t) => t.rgmbid === disco.rgmbid);
    const activo = propios.find(esActivo);
    const clave = claveDeDisco(disco, albumesArtista);
    const ultimo = propios.filter((t) => !esActivo(t)).sort((a, b) => terminadoDe(b) - terminadoDe(a))[0];
    let estado = null;
    if (activo) {
      estado = activo.estado === 'en-cola' && !activo.procesando
        ? { tipo: 'cola' }
        : { tipo: 'bajando', p: Math.round((activo.progreso || 0) * 100) };
    } else if (clave !== null) {
      estado = { tipo: 'tengo', clave };
    } else if (ultimo && ultimo.estado === 'fallido') {
      estado = { tipo: 'falla' };
    }
    estados.set(disco.rgmbid, estado);
  }
  return estados;
}

export function grupoDe(discoMb) {
  if (discoMb.colaboracion) return 'colaboraciones';
  const secundarios = discoMb.secundarios || [];
  if (secundarios.includes('Live')) return 'directos';
  if (secundarios.includes('Compilation')) return 'recopilatorios';
  if (discoMb.tipo === 'Album') return 'albumes';
  if (discoMb.tipo === 'EP') return 'eps';
  return 'otros';
}

export function subtipoDe(discoMb) {
  const secundarios = discoMb.secundarios || [];
  for (const [secundario, clave] of SUBTIPOS) {
    if (secundarios.includes(secundario)) return clave;
  }
  return !secundarios.length && discoMb.tipo === 'Album' ? 'disco.album' : null;
}

const porAnioYTitulo = (a, b) => {
  const anioA = a.anio || Infinity;
  const anioB = b.anio || Infinity;
  if (anioA !== anioB) return anioA < anioB ? -1 : 1;
  return a.titulo.localeCompare(b.titulo);
};

export function agruparDiscografia(discosMb, estados, { soloFaltan }) {
  const visibles = discosMb.filter((d) => !(soloFaltan && (estados.get(d.rgmbid) || {}).tipo === 'tengo'));
  return ORDEN_GRUPOS
    .map((grupo) => ({ grupo, discos: visibles.filter((d) => grupoDe(d) === grupo).sort(porAnioYTitulo) }))
    .filter((g) => g.discos.length > 0);
}

export function resumenDiscografia(discosMb, estados) {
  const tienes = discosMb.filter((d) => (estados.get(d.rgmbid) || {}).tipo === 'tengo').length;
  return { total: discosMb.length, tienes, faltan: discosMb.length - tienes };
}

// --------------------------------------------------------------------- destino

/* Carpeta → puntos, de más a menos; con empate, por orden alfabético. */
function carpetasOrdenadas(puntos) {
  return [...puntos.entries()]
    .map(([ruta, n]) => ({ ruta, n }))
    .sort((a, b) => b.n - a.n || (a.ruta < b.ruta ? -1 : a.ruta > b.ruta ? 1 : 0));
}

function contarPor(albumes, puntosDe) {
  const puntos = new Map();
  for (const al of albumes) {
    if (!al.f) continue;
    const carpeta = padreDe(al.f);
    const suma = puntosDe(al);
    if (suma > 0) puntos.set(carpeta, (puntos.get(carpeta) || 0) + suma);
  }
  return puntos;
}

function generosMasRepetidos(albumes) {
  const cuentas = new Map();
  for (const al of albumes) {
    for (const genero of al._g || []) cuentas.set(genero, (cuentas.get(genero) || 0) + 1);
  }
  return [...cuentas.entries()].sort((a, b) => b[1] - a[1]).slice(0, MAX_GENEROS).map(([genero]) => genero);
}

function resultadoDestino(ordenadas, confianza, m, generos) {
  const alternativas = ordenadas.slice(0, MAX_CHIPS_CARPETA).map((c) => ({ ruta: c.ruta, nombre: nombreDe(c.ruta), n: c.n }));
  return { carpeta: ordenadas[0].ruta, confianza, n: ordenadas[0].n, m, generos, alternativas };
}

/* ¿La sugerencia no está clara? Sí con `baja`; con `media`, cuando la primera
 * carpeta le saca tan poco a la segunda que elegir una u otra es casi lo
 * mismo. Con una sola carpeta candidata no hay empate posible. */
function pocoFiable(confianza, ordenadas) {
  if (confianza === 'baja') return true;
  if (confianza !== 'media' || ordenadas.length < 2) return false;
  return ordenadas[0].peso - ordenadas[1].peso <= MARGEN_MEDIA;
}

/* La carpeta de la última elección del usuario, si sigue existiendo: o es una
 * raíz de la biblioteca o es el padre de algún disco. */
function carpetaQueExiste(ultima, albumes, raices) {
  if (!ultima) return null;
  if ((raices || []).includes(ultima)) return ultima;
  for (const al of albumes || []) {
    if (al.f && padreDe(al.f) === ultima) return ultima;
  }
  return null;
}

/* Cambia la carpeta sugerida por la última elegida y la pone la primera en los
 * chips, sin tocar la confianza ni los géneros. */
function conUltima(resultado, ruta) {
  const alternativas = resultado.alternativas || [];
  const propia = alternativas.find((a) => a.ruta === ruta);
  const entrada = propia || { ruta, nombre: nombreDe(ruta), n: 0 };
  return {
    ...resultado,
    carpeta: ruta,
    n: entrada.n,
    alternativas: [entrada, ...alternativas.filter((a) => a.ruta !== ruta)].slice(0, MAX_CHIPS_CARPETA),
  };
}

/* Las carpetas donde algún disco casa por género, por proporción (discos que
 * casan / discos de la carpeta) de más a menos; a igual proporción, por número
 * de discos que casan y luego por orden alfabético. `n` es el recuento. */
function carpetasPorProporcion(albumes, casa) {
  const cuentas = new Map();
  for (const al of albumes || []) {
    if (!al.f) continue;
    const carpeta = padreDe(al.f);
    const cuenta = cuentas.get(carpeta) || { discos: 0, casan: 0 };
    cuenta.discos += 1;
    if (casa(al).length) cuenta.casan += 1;
    cuentas.set(carpeta, cuenta);
  }
  return [...cuentas.entries()]
    .filter(([, c]) => c.casan > 0)
    .map(([ruta, c]) => ({ ruta, n: c.casan, peso: c.casan / c.discos }))
    .sort((a, b) => b.peso - a.peso || b.n - a.n || (a.ruta < b.ruta ? -1 : a.ruta > b.ruta ? 1 : 0));
}

function baseSugerida({ albumesArtista, albumes, generos, raices }) {
  const conRuta = (albumesArtista || []).filter((al) => al.f);
  if (conRuta.length) {
    const m = conRuta.length;
    const ordenadas = carpetasOrdenadas(contarPor(conRuta, () => 1)).map((c) => ({ ...c, peso: c.n / m }));
    const alta = ordenadas[0].peso > UMBRAL_ALTA;
    const resultado = resultadoDestino(ordenadas, alta ? 'alta' : 'media', m, alta ? [] : generosMasRepetidos(conRuta));
    return { ...resultado, pocoFiable: pocoFiable(resultado.confianza, ordenadas) };
  }
  const buscados = new Set((generos || []).map(norm));
  const casan = (al) => (al._g || []).filter((g) => buscados.has(norm(g)));
  const conPuntos = carpetasPorProporcion(albumes, casan);
  if (conPuntos.length) {
    const delMejor = (albumes || []).filter((al) => al.f && padreDe(al.f) === conPuntos[0].ruta);
    const generosQueCasan = (generos || []).filter((g) => delMejor.some((al) => casan(al).some((x) => norm(x) === norm(g))));
    const resultado = resultadoDestino(conPuntos, 'media', 0, generosQueCasan.slice(0, MAX_GENEROS));
    return { ...resultado, pocoFiable: pocoFiable(resultado.confianza, conPuntos) };
  }
  const porNumero = carpetasOrdenadas(contarPor(albumes, () => 1));
  if (porNumero.length) return { ...resultadoDestino(porNumero, 'baja', 0, []), pocoFiable: true };
  const carpeta = (raices || [])[0] || '';
  const alternativas = carpeta ? [{ ruta: carpeta, nombre: nombreDe(carpeta), n: 0 }] : [];
  return { carpeta, confianza: 'baja', n: 0, m: 0, generos: [], alternativas, pocoFiable: true };
}

/* Carpeta propuesta para un disco del artista: donde ya están la mayoría de sus
 * discos; si el artista es nuevo, la carpeta de la biblioteca que más discos
 * suyos casan por género (proporción, no recuento). Cuando no está claro
 * (T19), manda la última carpeta de destino que el usuario eligió, si sigue
 * existiendo. */
export function sugerirDestino({ albumesArtista, albumes, generos, raices, ultima }) {
  const resultado = baseSugerida({ albumesArtista, albumes, generos, raices });
  if (!resultado.pocoFiable) return resultado;
  const ruta = carpetaQueExiste(ultima, albumes, raices);
  return ruta ? conUltima(resultado, ruta) : resultado;
}

// ------------------------------------------------------- nombre de la carpeta

const RX_SUFIJO_FINAL = /\s*\[[^\]]*\]$/;
const PATRONES = [
  ['artista-anio-titulo', /^.+ - \d{4} - .+$/],
  ['artista-titulo-anio', /^.+ - .+ \(\d{4}\)$/],
  ['anio-titulo', /^\d{4} - .+$/],
];

function patronDe(nombre) {
  const hallado = PATRONES.find(([, rx]) => rx.test(nombre));
  return hallado ? hallado[0] : null;
}

/* Los patrones de nombre de carpeta que usa la biblioteca, el más usado
 * primero; `sufijo` dice si la mayoría de las carpetas de ese patrón llevan un
 * bloque final « [FLAC]». */
export function patronesDeNombre(albumes) {
  const cuentas = new Map();
  for (const al of albumes) {
    if (!al.f) continue;
    const nombre = nombreDe(al.f);
    const sinSufijo = nombre.replace(RX_SUFIJO_FINAL, '');
    const patron = patronDe(sinSufijo);
    if (!patron) continue;
    const cuenta = cuentas.get(patron) || { n: 0, conSufijo: 0 };
    cuenta.n += 1;
    if (sinSufijo !== nombre) cuenta.conSufijo += 1;
    cuentas.set(patron, cuenta);
  }
  if (!cuentas.size) return [{ patron: PATRON_POR_DEFECTO, n: 0, sufijo: true }];
  return ORDEN_PATRONES
    .filter((patron) => cuentas.has(patron))
    .map((patron) => {
      const { n, conSufijo } = cuentas.get(patron);
      return { patron, n, sufijo: conSufijo * 2 > n };
    })
    .sort((a, b) => b.n - a.n);
}

const RX_PROHIBIDOS = new RegExp(`[${CARACTERES_PROHIBIDOS.replace(/[\\\]]/g, '\\$&')}]`, 'g');
const RX_CONTROL = /[\u0000-\u001f\u007f]/g;
const RX_REMATE = /[ .]+$/;

const limpiar = (valor) => String(valor ?? '').replace(RX_CONTROL, '').replace(RX_PROHIBIDOS, '-').trim();

function nombreSegunPatron(patron, { artista, anio, titulo }, bloque) {
  if (patron === 'artista-anio-titulo' || !(Number(anio) > 0)) {
    return nombrePropuesto({ artista, anio, titulo }, bloque ? `x [${bloque}]` : '');
  }
  const base = patron === 'anio-titulo'
    ? `${anio} - ${limpiar(titulo)}`
    : `${limpiar(artista)} - ${limpiar(titulo)} (${anio})`;
  return (bloque ? `${base} [${bloque}]` : base).replace(RX_REMATE, '');
}

/* Hasta MAX_NOMBRES nombres de carpeta, el primero según el patrón dominante;
 * se completan con los patrones que la biblioteca no usa. */
export function nombresPropuestos(disco, patrones, sufijo) {
  const sufijoPorDefecto = patrones.length ? patrones[0].sufijo : true;
  const lista = [...patrones];
  for (const patron of ORDEN_PATRONES) {
    if (!lista.some((p) => p.patron === patron)) lista.push({ patron, n: 0, sufijo: sufijoPorDefecto });
  }
  const nombres = [];
  for (const p of lista) {
    const nombre = nombreSegunPatron(p.patron, disco, p.sufijo ? sufijo : '');
    if (!nombres.includes(nombre)) nombres.push(nombre);
    if (nombres.length === MAX_NOMBRES) break;
  }
  return nombres;
}

export function sufijoDeFuente(fuente) {
  if (fuente.formato === 'flac') return 'FLAC';
  return fuente.formato === 'mixto' ? '' : fuente.calidad || '';
}

export function pistasEsperadas(discoMb) {
  return (discoMb.pistas || []).map((p) => ({ disco: p.disco, numero: p.numero, titulo: p.titulo, duracion: p.duracion }));
}

/* La carpeta de descargas por defecto: junto a las raíces de la biblioteca (mismo
 * volumen) y fuera de ellas. */
export function carpetaAutomatica(raices) {
  if (!raices.length) return '';
  const padre = padreDe(raices[0]);
  if (!padre || padre === '/') return `/${SUBDIRECTORIO_DESCARGAS}`;
  return unir(padre, SUBDIRECTORIO_DESCARGAS);
}

// ------------------------------------------------- Buscar (cliente lite)

export const CALIDADES_LITE = ['cualquiera', 'sinPerdida', 'mp3-320', 'mp3-256'];
export const ORDENES_LITE = ['mejor', 'velocidad', 'cola', 'tamano', 'usuario'];
export const FILTROS_LITE = { calidad: 'cualquiera', soloLibres: false, orden: 'mejor' };

// Un MP3 VBR V0 ronda los 245 kbps: no llega a 256.
const KBPS_V0 = 245;
const UMBRAL_KBPS = { 'mp3-320': 320, 'mp3-256': 256 };
const RX_SIN_PERDIDA = /^(FLAC|WAV|APE|ALAC|WV|AIFF?)\b/i;
const RX_MP3_KBPS = /^MP3\s+(\d{2,4})$/i;
const RX_MP3_V0 = /^MP3\s+V0$/i;
const RX_TRAMO_RED = /[\\/]+/;

/* Los kbps que se le suponen a una calidad de fuente («FLAC 24/96», «MP3 320»,
 * «MP3 V0»): infinito sin pérdida, 0 si no se sabe. */
export function kbpsDeCalidad(calidad) {
  const texto = String(calidad || '').trim();
  if (RX_SIN_PERDIDA.test(texto)) return Infinity;
  if (RX_MP3_V0.test(texto)) return KBPS_V0;
  const mp3 = RX_MP3_KBPS.exec(texto);
  return mp3 ? Number(mp3[1]) : 0;
}

function pasaCalidad(fuente, calidad) {
  if (calidad === 'sinPerdida') return kbpsDeCalidad(fuente.calidad) === Infinity;
  const minimo = UMBRAL_KBPS[calidad];
  return minimo === undefined || kbpsDeCalidad(fuente.calidad) >= minimo;
}

export function filtrarFuentes(fuentes, filtros = FILTROS_LITE) {
  return (fuentes || []).filter((f) => pasaCalidad(f, filtros.calidad) && !(filtros.soloLibres && !f.libre));
}

const porUsuario = (a, b) => String(a.usuario).localeCompare(String(b.usuario));
const COMPARADORES = {
  mejor: (a, b) => (b.puntos || 0) - (a.puntos || 0),
  velocidad: (a, b) => (b.velocidad || 0) - (a.velocidad || 0),
  // Hueco libre primero; después, la cola más corta y, a igualdad, el más rápido.
  cola: (a, b) => (Number(!!b.libre) - Number(!!a.libre)) || ((a.cola || 0) - (b.cola || 0)) || ((b.velocidad || 0) - (a.velocidad || 0)),
  tamano: (a, b) => (b.tamano || 0) - (a.tamano || 0),
  usuario: porUsuario,
};

/* Copia ordenada; a igualdad, por usuario y carpeta, para que el orden no baile. */
export function ordenarFuentes(fuentes, orden = FILTROS_LITE.orden) {
  const comparar = COMPARADORES[orden] || COMPARADORES.mejor;
  return [...(fuentes || [])].sort((a, b) => comparar(a, b) || porUsuario(a, b) || String(a.carpeta).localeCompare(String(b.carpeta)));
}

/* El último tramo de una ruta de red (con «\» o «/»). */
export function nombreDeCarpetaRed(ruta) {
  const tramos = String(ruta || '').split(RX_TRAMO_RED).filter(Boolean);
  return tramos.length ? tramos[tramos.length - 1] : String(ruta || '');
}

/* Una fila por carpeta de un usuario (usuario › carpeta), filtrada y ordenada. */
export function agruparResultados(fuentes, filtros = FILTROS_LITE) {
  return ordenarFuentes(filtrarFuentes(fuentes, filtros), filtros.orden).map((fuente) => ({
    id: fuente.id,
    usuario: fuente.usuario,
    nombre: nombreDeCarpetaRed(fuente.carpeta),
    ruta: fuente.carpeta,
    fuente,
  }));
}

/* «FLAC 16/44», «MP3 320» o la extensión en mayúsculas de un fichero. */
export function calidadDeFichero(fichero) {
  const extension = (/\.([A-Za-z0-9]+)$/.exec(fichero.nombre || '') || [])[1] || '';
  const ext = extension.toUpperCase();
  if (fichero.bits > 0 && fichero.muestreo > 0) return `${ext || 'FLAC'} ${fichero.bits}/${Math.round(fichero.muestreo / 1000)}`;
  if (fichero.bitrate > 0) return `${ext || 'MP3'} ${fichero.bitrate}`;
  return ext;
}

/* Marca cada fichero del contenido entero de una carpeta (lo que devuelve
 * GET /carpetas) según si casó con la búsqueda: `casadas` son los ficheros de
 * la fuente (o directamente sus rutas de red). Devuelve una copia con
 * `casada`; las que no casan se pintan más apagadas (T49). */
export function marcarFicheros(contenido, casadas) {
  const rutas = new Set((casadas || []).map((f) => (typeof f === 'string' ? f : f.ruta)));
  return (contenido || []).map((f) => ({ ...f, casada: rutas.has(f.ruta) }));
}

/* Si el estado de la sesión impide buscar: en Hit&Run se busca aunque la
 * sesión esté en reposo; solo bloquean los estados sin cuenta. En el modo de
 * siempre, solo con la conexión hecha. */
const SIN_BUSCAR_EN_HITRUN = ['apagado', 'sin-cuenta', 'credenciales'];

export function bloqueaBusqueda(estado) {
  if (!estado) return true;
  if (estado.modo === 'hitrun') return SIN_BUSCAR_EN_HITRUN.includes(estado.conexion);
  return estado.conexion !== 'conectado';
}

// ---------------------------------------------------- pestañas y Procesar

export const PESTANAS_DESCARGAS = ['buscar', 'transferencias', 'procesar'];
export const PESTANA_POR_DEFECTO = 'buscar';
// Los orígenes de carátula que traen imagen (la propuesta puede no tener
// ninguna). «propia» es la que sube el usuario en la pestaña Procesar (T65).
export const ORIGENES_CARATULA = ['carpeta', 'incrustada', 'musicbrainz', 'propia'];
// Los orígenes remotos que ofrece la búsqueda «Buscar carátula en internet»
// (T41): MusicBrainz, iTunes y Deezer.
export const ORIGENES_CARATULA_REMOTA = ['musicbrainz', 'itunes', 'deezer'];
export const AVISOS_PROCESAR = ['sin-anio', 'sin-artista', 'caratula-pequena', 'sin-caratula', 'pistas-sin-titulo', 'varios-artistas', 'faltan-discos'];
const ESTADO_POR_PROCESAR = 'por-procesar';
const RX_ANIO = /^\d{4}$/;
const RX_AUDIO_FLAC = /\.flac$/i;

export function esPorProcesar(trabajo) {
  return trabajo.estado === ESTADO_POR_PROCESAR;
}

/* La pestaña de #/descargas/<arg>: la de la ruta; sin ruta (o una desconocida),
 * la guardada; y sin guardada, la de por defecto. */
export function pestanaDeRuta(arg, guardada) {
  if (PESTANAS_DESCARGAS.includes(arg)) return arg;
  return PESTANAS_DESCARGAS.includes(guardada) ? guardada : PESTANA_POR_DEFECTO;
}

/* Los trabajos que esperan «Procesar», el más viejo arriba. */
export function pendientesProcesar(trabajos) {
  return (trabajos || []).filter(esPorProcesar).sort((a, b) => (a.creado || 0) - (b.creado || 0));
}

export function contadorProcesar(trabajos) {
  return (trabajos || []).filter(esPorProcesar).length;
}

/* «FLAC» si todas las pistas son FLAC; si no, sin sufijo. */
export function sufijoDePistas(pistas) {
  const lista = pistas || [];
  return lista.length && lista.every((p) => RX_AUDIO_FLAC.test(p.ruta || '')) ? 'FLAC' : '';
}

// ---------------------------------------- carátula de internet (T41)

/* La carátula elegida a mano que viaja en el POST de procesar, o null si no
 * hay ninguna: {origen, rgmbid} para MusicBrainz o {origen, url} para iTunes y
 * Deezer. */
export function caratulaManual(ed) {
  const c = (ed && ed.caratulaElegida) || null;
  if (!c || !ORIGENES_CARATULA_REMOTA.includes(c.origen)) return null;
  if (c.origen === 'musicbrainz') return c.rgmbid ? { origen: 'musicbrainz', rgmbid: c.rgmbid } : null;
  return c.url ? { origen: c.origen, url: c.url } : null;
}

function proponerDestino(ed, { albumesArtista, albumes, raices, ultima }) {
  const nombres = nombresPropuestos(
    { artista: ed.artista, anio: Number(ed.anio) || 0, titulo: ed.disco },
    patronesDeNombre(albumes), sufijoDePistas(ed.pistas),
  );
  const sugerencia = sugerirDestino({ albumesArtista, albumes, generos: [], raices, ultima });
  return { sugerencia, nombres };
}

/* El estado editable de una tarjeta de Procesar, a partir de la propuesta del
 * servidor. `contexto` = { albumesArtista, albumes, raices } de la biblioteca. */
export function edicionDePropuesta(propuesta, contexto) {
  const ed = {
    artista: propuesta.artista || '',
    disco: propuesta.disco || '',
    anio: propuesta.anio || '',
    rgmbid: propuesta.rgmbid || '',
    pistas: (propuesta.pistas || []).map((p) => ({ ruta: p.ruta, disco: p.disco, numero: p.numero, titulo: p.titulo || '', artista: p.artista || '' })),
    caratula: propuesta.caratula || null,
    caratulaElegida: null,
    avisos: (propuesta.avisos || []).filter((a) => AVISOS_PROCESAR.includes(a)),
    nombreEditado: false,
    destinoTocado: false,
  };
  const { sugerencia, nombres } = proponerDestino(ed, contexto);
  return { ...ed, sugerencia, nombres, destino: sugerencia.carpeta || '', nombreCarpeta: nombres[0] || '' };
}

/* Tras cambiar artista, disco o año: recalcula los nombres y la sugerencia de
 * destino, sin pisar lo que el usuario ya haya elegido a mano. */
export function reproponerEdicion(ed, contexto) {
  const { sugerencia, nombres } = proponerDestino(ed, contexto);
  return {
    ...ed,
    sugerencia,
    nombres,
    destino: ed.destinoTocado ? ed.destino : (sugerencia.carpeta || ''),
    nombreCarpeta: ed.nombreEditado ? ed.nombreCarpeta : (nombres[0] || ''),
  };
}

/* El primer defecto que impide procesar, como { clave, datos }, o null. */
export function errorProcesar(ed) {
  const falta = (clave) => ({ clave, datos: {} });
  if (!String(ed.artista).trim()) return falta('soulseek.procesar.errArtista');
  if (!String(ed.disco).trim()) return falta('soulseek.procesar.errDisco');
  const anio = String(ed.anio).trim();
  if (anio && !RX_ANIO.test(anio)) return falta('soulseek.procesar.errAnio');
  if (!ed.pistas.length) return falta('soulseek.procesar.errSinPistas');
  for (const pista of ed.pistas) {
    if (!String(pista.titulo).trim()) return falta('soulseek.procesar.errTitulo');
    if (!(Number.parseInt(pista.numero, 10) >= 1) || !(Number.parseInt(pista.disco, 10) >= 1)) return falta('soulseek.procesar.errNumero');
  }
  if (!ed.destino) return falta('soulseek.procesar.errDestino');
  return errorDeNombre(String(ed.nombreCarpeta).trim());
}

/* El cuerpo de POST /api/soulseek/trabajos/:id/procesar. */
export function cuerpoProcesar(ed) {
  const cuerpo = {
    artista: String(ed.artista).trim(),
    disco: String(ed.disco).trim(),
    anio: String(ed.anio).trim(),
    pistas: ed.pistas.map((p) => ({
      ruta: p.ruta,
      disco: Number.parseInt(p.disco, 10),
      numero: Number.parseInt(p.numero, 10),
      titulo: String(p.titulo).trim(),
      artista: String(p.artista).trim(),
    })),
    destino: ed.destino,
    nombreCarpeta: String(ed.nombreCarpeta).trim(),
  };
  if (ed.rgmbid) cuerpo.rgmbid = ed.rgmbid;
  const manual = caratulaManual(ed);
  if (manual) cuerpo.caratula = manual;
  return cuerpo;
}

// ----------------------------------------- progreso de búsqueda (T24)

/* El progreso de una búsqueda a partir de su inicio (unix s) y su duración (s),
 * que da el servidor, y del reloj del navegador. `p` es el porcentaje
 * transcurrido; `quedan` los segundos que faltan redondeados hacia arriba
 * (mínimo 1); `terminando` cuando ya pasó el tiempo y la búsqueda aún no se ha
 * cerrado. Sin inicio ni duración no hay barra determinada. */
export function progresoBusqueda(busqueda, ahoraMs = Date.now()) {
  const inicio = Number(busqueda && busqueda.inicio) || 0;
  const duracion = Number(busqueda && busqueda.duracion) || 0;
  if (!inicio || duracion <= 0) return { p: 0, quedan: 0, terminando: false };
  const transcurrido = Math.max(0, ahoraMs / 1000 - inicio);
  const p = Math.max(0, Math.min(100, Math.round((transcurrido / duracion) * 100)));
  const restante = Math.ceil(duracion - transcurrido);
  if (restante <= 0) return { p: 100, quedan: 0, terminando: true };
  return { p, quedan: Math.max(1, restante), terminando: false };
}

// ------------------------------------------- mezcla de filas (T23)

/* El orden de las filas de Buscar mientras la búsqueda sigue viva: las que ya
 * estaban conservan su puesto (aunque el servidor las reordene) y las nuevas
 * entran al final. `previas` y `nuevas` son listas de ids; las que desaparecen
 * se caen. Al terminar la búsqueda se usa el orden del servidor. */
export function mezclarFilas(previas, nuevas) {
  const nuevasSet = new Set(nuevas || []);
  const salida = (previas || []).filter((id) => nuevasSet.has(id));
  const previasSet = new Set(previas || []);
  for (const id of (nuevas || [])) if (!previasSet.has(id)) salida.push(id);
  return salida;
}

// --------------------------------- fase del botón de descarga (T21)

/* La fase del botón «Descargar carpeta» de una fila, según el estado del
 * trabajo que creó (T21). `n` es la posición en la cola, `p` el porcentaje,
 * `velocidad` los bytes por segundo (para el texto de T38) y
 * `error`/`claveDisco` lo que haga falta para el texto. Sin trabajo, reposo. */
export function faseDescarga(trabajo) {
  if (!trabajo) return { fase: 'reposo' };
  switch (trabajo.estado) {
    case 'en-cola': return trabajo.procesando ? { fase: 'comprobando' } : { fase: 'cola', n: trabajo.posicionCola };
    case 'conectando':
    case 'esperando': return { fase: 'espera', n: trabajo.posicionCola };
    case 'descargando': return { fase: 'descargando', p: Math.round((trabajo.progreso || 0) * 100), velocidad: trabajo.velocidad || 0 };
    case 'verificando':
    case 'moviendo':
    case 'etiquetando':
    case 'escaneando': return { fase: 'comprobando' };
    case 'por-procesar': return { fase: 'lista' };
    case 'listo': return { fase: 'biblioteca', claveDisco: trabajo.claveDisco };
    case 'fallido': return { fase: 'error', error: trabajo.error || '' };
    case 'cancelado': return { fase: 'cancelada' };
    default: return { fase: 'espera', n: trabajo.posicionCola };
  }
}

// ------------------------------------ progreso por fichero (T67)

// Estados del trabajo en los que la descarga ya terminó: todo fichero suyo
// está completo.
const ESTADOS_PROCESO_FICHERO = ['verificando', 'moviendo', 'etiquetando', 'escaneando', 'por-procesar', 'listo'];
// Estado del fichero (fase de descargas) → clave del motivo que sale en title.
const MAL_FICHERO = {
  cancelada: 'soulseek.lite.prog.cancelada',
  fallida: 'soulseek.lite.prog.fallida',
  rechazada: 'soulseek.lite.prog.rechazada',
  agotada: 'soulseek.lite.prog.agotada',
};
const SIN_CIFRA = '—';

const porcentajeFichero = (f) => {
  const total = Number(f.total) || 0;
  if (total <= 0) return 0;
  return Math.max(0, Math.min(100, Math.floor(((Number(f.bytes) || 0) / total) * 100)));
};

// Rango de avance de un estado de fichero para elegir entre trabajos que
// llevan el mismo fichero: cuanto más avanzado, mayor (T67).
const RANGO_FICHERO = {
  completa: 4,
  descargando: 3,
  reintentando: 3,
  'en-cola': 2,
  conectando: 2,
  cancelada: 1,
  fallida: 1,
  rechazada: 1,
  agotada: 1,
};

/* Qué de avanzado va un fichero dentro de su trabajo. Un descargando o
 * reintentando sin un byte todavía cuenta como en-cola (T67). */
function rangoFichero(trabajo, fichero) {
  if (ESTADOS_PROCESO_FICHERO.includes(trabajo.estado)) return 4;
  const base = RANGO_FICHERO[fichero.estado] || 2;
  return base === 3 && !(Number(fichero.bytes) > 0) ? 2 : base;
}

/* El fichero de un trabajo que casa con (usuario, ruta) de una fila
 * desplegada. Mira TODOS los trabajos (carpeta entera o pista suelta) y entre
 * los que lo llevan gana el de estado más avanzado; a igualdad, el más
 * reciente. Null si ese fichero no está en ninguno (T67). */
function ficheroEnTrabajos(usuario, ruta, trabajos) {
  let mejor = null;
  for (const trabajo of trabajos || []) {
    if (!trabajo.fuente || trabajo.fuente.usuario !== usuario) continue;
    const fichero = (trabajo.ficheros || []).find((f) => f.ruta === ruta);
    if (!fichero) continue;
    const rango = rangoFichero(trabajo, fichero);
    const creado = trabajo.creado || 0;
    if (!mejor || rango > mejor.rango || (rango === mejor.rango && creado >= mejor.creado)) {
      mejor = { fichero, trabajo, rango, creado };
    }
  }
  return mejor;
}

/* La celda de progreso de un fichero de una carpeta desplegada (T67):
 * {html, clase, title} según su estado, o null si no está en ningún trabajo.
 * `html` es el texto de la celda o el icono de check; `clase` el color (cero,
 * bajando, hecho, mal o aviso); `title` el motivo, ya traducido. */
export function progresoFichero(usuario, ruta, trabajos) {
  const hallado = ficheroEnTrabajos(usuario, ruta, trabajos);
  if (!hallado) return null;
  const { fichero, trabajo } = hallado;
  const estado = fichero.estado;
  const p = porcentajeFichero(fichero);
  const porcentaje = (n) => texto('soulseek.lite.prog.porcentaje', { p: n });
  if (estado === 'completa' || ESTADOS_PROCESO_FICHERO.includes(trabajo.estado)) {
    return { html: I.check, clase: 'hecho', title: texto('soulseek.lite.prog.descargado') };
  }
  if (MAL_FICHERO[estado]) {
    const html = (Number(fichero.bytes) || 0) > 0 ? porcentaje(p) : SIN_CIFRA;
    return { html, clase: 'mal', title: texto(MAL_FICHERO[estado]) };
  }
  if (estado === 'en-cola' && (Number(fichero.posicion) || 0) > 0) {
    return {
      html: texto('soulseek.lite.prog.posicion', { n: fichero.posicion }),
      clase: 'aviso',
      title: texto('soulseek.lite.prog.enCola', { n: fichero.posicion }),
    };
  }
  if (estado === 'reintentando') {
    return { html: porcentaje(p), clase: 'aviso', title: texto('soulseek.lite.prog.reintentando') };
  }
  if (estado === 'descargando' && (Number(fichero.bytes) || 0) > 0) {
    return { html: porcentaje(p), clase: 'bajando', title: '' };
  }
  return { html: porcentaje(0), clase: 'cero', title: '' };
}

/* Si el fichero ya está pedido o bajado, la clave del motivo por el que no se
 * puede volver a bajar suelto; null si se puede (no está en ningún trabajo, o
 * su última bajada falló, se rechazó o se canceló) (T74). */
export function bajadaFicheroBloqueada(progreso) {
  if (!progreso || progreso.clase === 'mal') return null;
  return progreso.clase === 'hecho' ? 'soulseek.lite.pistaYaBajada' : 'soulseek.lite.pistaYaEncargada';
}

/* La fase del botón mientras el POST de crearTrabajo está en vuelo (T38). En
 * Hit&Run sin conexión, se enseña «Conectando…» (el POST espera a que la
 * sesión arranque); con la conexión hecha (o en el modo de siempre),
 * «Encargando…». */
export function faseEnvio(estado) {
  return estado && estado.modo === 'hitrun' && estado.conexion !== 'conectado' ? 'conectando' : 'encargando';
}

/* El enlace de una fila de Buscar con el trabajo que creó su descarga (T38).
 * Mientras el trabajo no aparece en la foto el enlace aguanta: el POST acaba
 * de volver y el sondeo todavía puede no traerlo (el fallo que diagnostica la
 * tarea 38). Una vez visto, si desaparece (lo quitó «Limpiar terminadas» o se
 * canceló), se olvida y la fila vuelve a «Descargar carpeta». Devuelve el
 * enlace que toca guardar y el trabajo, si está. */
export function encargadaViva(enlace, trabajos) {
  if (!enlace) return null;
  const trabajo = (trabajos || []).find((t) => String(t.id) === String(enlace.id)) || null;
  if (trabajo) return { enlace: { id: enlace.id, visto: true }, trabajo };
  return { enlace: enlace.visto ? null : enlace, trabajo: null };
}

// Sondeos que aguanta un enlace cuyo trabajo aún no ha aparecido antes de
// darse por perdido: si el POST fue bien, el trabajo tiene que salir en la foto.
export const SONDEOS_ESPERA = 5;

/* Envejece el enlace de una fila que todavía no ha visto su trabajo (T38): suma
 * un sondeo y lo da por perdido pasados SONDEOS_ESPERA. Un enlace ya visto o
 * perdido no cambia. Devuelve el enlace que toca guardar, o null. */
export function envejecerEncargada(enlace) {
  if (!enlace || enlace.visto) return enlace;
  const esperas = (enlace.esperas || 0) + 1;
  return esperas > SONDEOS_ESPERA ? null : { ...enlace, esperas };
}

// -------------------------------------- distintivo de un trabajo (T22)

const TONOS_DISTINTIVO = 10;
const RX_LETRA = /\p{L}/u;
const RX_DIGITO = /\p{N}/u;

/* FNV-1a de 32 bits de la clave, sin signo, módulo 10: el tono del distintivo
 * de una descarga sin carátula. Función pura: la misma clave da siempre el
 * mismo tono (T22). */
export function tonoDeClave(clave) {
  const s = String(clave == null ? '' : clave);
  let hash = 0x811c9dc5;
  for (let i = 0; i < s.length; i += 1) {
    hash ^= s.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return hash % TONOS_DISTINTIVO;
}

/* La clave del distintivo: usuario + carpeta de la fuente (así un reintento de
 * la misma carpeta conserva el color); sin fuente, el id del trabajo. */
export function claveDistintivo(trabajo) {
  const fuente = (trabajo && trabajo.fuente) || {};
  if (fuente.usuario || fuente.carpeta) return `${fuente.usuario || ''}\u0000${fuente.carpeta || ''}`;
  return String((trabajo && trabajo.id) || '');
}

export function tonoDeTrabajo(trabajo) {
  return tonoDeClave(claveDistintivo(trabajo));
}

/* La inicial del distintivo: la primera letra (o, si no hay, el primer dígito)
 * de artista, disco o el último tramo de la carpeta de red; vacía si ninguno
 * tiene letra ni número. */
export function inicialDeTrabajo(trabajo) {
  const t = trabajo || {};
  const fuente = t.fuente || {};
  const tramos = String(fuente.carpeta || '').split(/[\\/]+/).filter(Boolean);
  const candidatos = [t.artista, t.disco, tramos.length ? tramos[tramos.length - 1] : ''];
  for (const candidato of candidatos) {
    const s = String(candidato || '');
    const hallada = RX_LETRA.exec(s);
    const inicial = hallada ? hallada[0] : (RX_DIGITO.exec(s) || [])[0];
    if (inicial) return inicial.toLocaleUpperCase();
  }
  return '';
}
