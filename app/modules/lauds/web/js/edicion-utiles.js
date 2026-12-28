// Funciones puras del módulo Edición: validar nombres, rutas, el nombre de
// carpeta que sigue el patrón de la biblioteca, mayúsculas de títulos, lo que
// se pierde al borrar y el HTML de los botones de las vistas. Sin DOM ni
// store.js: las vistas las importan sin ciclos y las pruebas las cargan en Node.

import { conDecimales, esc } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { baseDe, dentroDe, ignoraMayusculas, padreDe, partes } from './rutas.js';

export { dentroDe, padreDe };

export const MAX_BYTES_NOMBRE = 200;
export const CARACTERES_PROHIBIDOS = '/\\:*?"<>|';
export const MAX_BYTES_CARATULA = 10 * 1024 * 1024;

const BYTES_POR_MB = 1024 * 1024;
const TIPOS_CARATULA = ['image/jpeg', 'image/png'];
const NOMBRE_SISTEMA = '@eaDir';

// --------------------------------------------------------------------- nombres

const esControl = (caracter) => {
  const codigo = caracter.codePointAt(0);
  return codigo < 0x20 || codigo === 0x7f;
};

const escrituraUnicode = (caracter) =>
  `\\u${caracter.codePointAt(0).toString(16).toUpperCase().padStart(4, '0')}`;

/* Mismas reglas que el servidor. No recorta nada: lo que se escribe es lo que
 * vale. Devuelve null si el nombre sirve, o { clave, datos } del error. */
export function errorDeNombre(nombre) {
  const error = (clave, datos = {}) => ({ clave, datos });
  if (!nombre) return error('edicion.carpeta.errVacio');
  for (const caracter of nombre) {
    if (CARACTERES_PROHIBIDOS.includes(caracter)) return error('edicion.carpeta.errCaracter', { c: caracter });
    if (esControl(caracter)) return error('edicion.carpeta.errCaracter', { c: escrituraUnicode(caracter) });
  }
  if (nombre === NOMBRE_SISTEMA) return error('edicion.carpeta.errCaracter', { c: NOMBRE_SISTEMA });
  if (nombre.startsWith('.')) return error('edicion.carpeta.errCaracter', { c: '.' });
  if (nombre.endsWith('.') || nombre.endsWith(' ')) return error('edicion.carpeta.errFinal');
  if (new TextEncoder().encode(nombre).length > MAX_BYTES_NOMBRE) return error('edicion.carpeta.errLargo');
  return null;
}

// ---------------------------------------------------------------------- rutas

/* Por componentes: true si `ruta` es `padre` o cuelga de él. Al revés que
 * `dentroDe`, que exige estar estrictamente por debajo. */
export function enMismaRama(ruta, padre) {
  const piezasRuta = partes(ruta);
  const piezasPadre = partes(padre);
  const ignora = ignoraMayusculas(padre);
  const misma = piezasRuta.length === piezasPadre.length
    && piezasPadre.every((pieza, i) => (ignora ? pieza.toLowerCase() === piezasRuta[i].toLowerCase() : pieza === piezasRuta[i]));
  return misma || dentroDe(ruta, padre);
}

export function nombreDe(ruta) {
  return baseDe(ruta);
}

/* Las partes de una ruta por debajo de su raíz ('ROCK', 'Artista - 1979 - X').
 * Si no cae en ninguna raíz, solo su último nombre. Con raíces anidadas manda
 * la más larga. */
export function partesRelativas(abs, raices) {
  let raiz = null;
  for (const candidata of raices) {
    if (dentroDe(abs, candidata) && (raiz === null || candidata.length > raiz.length)) raiz = candidata;
  }
  if (raiz === null) return [baseDe(abs)];
  return partes(abs).slice(partes(raiz).length);
}

// ---------------------------------------------------------- búsqueda de disco

/* El álbum de una clave, tolerando que llegue como número o como texto: el
 * índice lo guarda por número y el DOM lo pasa como texto. `albumByKey` =
 * state.albumByKey; llega por parámetro para no importar store.js. */
export function discoPorClave(albumByKey, bk) {
  return albumByKey.get(bk) || albumByKey.get(String(bk)) || albumByKey.get(Number(bk));
}

// ------------------------------------------------------- nombre de la carpeta

const RX_PROHIBIDOS = new RegExp(`[${CARACTERES_PROHIBIDOS.replace(/[\\\]]/g, '\\$&')}]`, 'g');
const RX_CONTROL = /[\u0000-\u001f\u007f]/g;
const RX_SUFIJO = / \[[^[\]]*\]$/;
const RX_REMATE = /[ .]+$/;

const limpiarParte = (valor) =>
  String(valor ?? '').replace(RX_CONTROL, '').replace(RX_PROHIBIDOS, '-').trim();

/* «{artista} - {anio} - {titulo}{sufijo}»; sin año, «{artista} - {titulo}».
 * El sufijo es el último « [ … ]» del nombre actual (' [FLAC]'). */
export function nombrePropuesto({ artista, anio, titulo }, nombreActual) {
  const sufijo = (String(nombreActual ?? '').match(RX_SUFIJO) || [''])[0];
  const partes = [limpiarParte(artista)];
  if (Number(anio) > 0) partes.push(String(anio));
  partes.push(limpiarParte(titulo));
  return (partes.join(' - ') + sufijo).replace(RX_REMATE, '');
}

export function sigueElPatron(nombre, valores) {
  return nombre === nombrePropuesto(valores, nombre);
}

// ------------------------------------------------------------- capitalización

const PALABRAS_MENORES = new Set(
  ['a', 'an', 'and', 'as', 'at', 'but', 'by', 'for', 'from', 'in', 'nor', 'of', 'on', 'or', 'the', 'to', 'vs', 'via']);
// Tras estos caracteres una palabra menor vuelve a llevar mayúscula.
const TRAS_PAUSA = ':(-—';
const RX_INICIOS = /([(["«\-/])/;
const RX_BORDES = /^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu;
const RX_SIGLA_CORTA = /^\p{Lu}{2,4}$/u;
const RX_SIGLA_UNIDA = /^\p{Lu}+(?:[/.&]\p{Lu}+)+$/u;

const nucleo = (palabra) => palabra.replace(RX_BORDES, '');

const esSigla = (palabra) => {
  const base = nucleo(palabra);
  return RX_SIGLA_CORTA.test(base) || RX_SIGLA_UNIDA.test(base);
};

const conInicial = (palabra) => palabra.charAt(0).toUpperCase() + palabra.slice(1).toLowerCase();

/* Recorre el texto palabra a palabra y pide a `decidir` cómo queda cada una.
 * Una sigla pasa sin tocar, entera o dentro de una palabra compuesta
 * ('Live/DVD'). `decidir(palabra, { esPrimera, tras })`: `tras` es el carácter
 * no blanco que la precede. */
function transformarPalabras(entrada, decidir) {
  let hayPrimera = false;
  let tras = '';
  return entrada.split(/(\s+)/).map((trozo) => {
    if (!trozo || /^\s/.test(trozo)) return trozo;
    if (esSigla(trozo)) {
      hayPrimera = true;
      tras = trozo.slice(-1);
      return trozo;
    }
    const salida = trozo.split(RX_INICIOS).map((pieza, i) => {
      if (i % 2 === 1 || pieza === '') {
        if (pieza) tras = pieza;
        return pieza;
      }
      const resultado = esSigla(pieza) ? pieza : decidir(pieza, { esPrimera: !hayPrimera, tras });
      hayPrimera = true;
      tras = pieza.slice(-1);
      return resultado;
    });
    return salida.join('');
  }).join('');
}

/* modo 'palabras': cada palabra con inicial mayúscula, menos las palabras
 * menores inglesas (salvo la primera o tras ':', '(', '-', '—'). Modo
 * 'primera': solo la primera palabra del texto lleva mayúscula. */
export function capitalizar(entrada, modo) {
  if (modo === 'primera') {
    return transformarPalabras(entrada, (palabra, { esPrimera }) =>
      (esPrimera ? conInicial(palabra) : palabra.toLowerCase()));
  }
  return transformarPalabras(entrada, (palabra, { esPrimera, tras }) => {
    const menor = PALABRAS_MENORES.has(nucleo(palabra).toLowerCase());
    if (menor && !esPrimera && !TRAS_PAUSA.includes(tras)) return palabra.toLowerCase();
    return conInicial(palabra);
  });
}

// ---------------------------------------------------------- lo que se pierde

/* Discos, pistas y bytes bajo las rutas. `albumes` = state.albums y
 * `pistasDe(bk)` = tracksOf; llegan por parámetro para no importar store.js. */
export function perdidaDe(rutas, albumes, pistasDe) {
  const perdida = { discos: 0, pistas: 0, bytes: 0 };
  for (const album of albumes) {
    if (!rutas.some((ruta) => album.f === ruta || dentroDe(album.f || '', ruta))) continue;
    perdida.discos++;
    for (const pista of pistasDe(album.bk)) {
      perdida.pistas++;
      perdida.bytes += pista.z || 0;
    }
  }
  return perdida;
}

// -------------------------------------------------------------------- carátula

export function errorDeImagen(fichero) {
  const tipo = fichero.type || '';
  if (!tipo.startsWith('image/')) return { clave: 'edicion.caratula.noImagen', datos: {} };
  if (!TIPOS_CARATULA.includes(tipo)) return { clave: 'edicion.caratula.soloJpgPng', datos: {} };
  if (fichero.size > MAX_BYTES_CARATULA) {
    return { clave: 'edicion.caratula.pesada', datos: { n: conDecimales(fichero.size / BYTES_POR_MB, 1) } };
  }
  return null;
}

// ------------------------------------------------------------ HTML de botones

/* Los botones «Editar» y «⋯» de la página de disco. Ocupado: desactivados, con
 * el motivo en el title. */
export function htmlAccionesDisco(clave, { ocupado }) {
  const k = esc(clave);
  const bloqueo = ocupado ? ` disabled title="${esc(texto('edicion.accion.ocupado'))}"` : '';
  const tituloEditar = ocupado ? '' : ` title="${esc(texto('edicion.accion.editarTitulo'))}"`;
  const tituloMas = ocupado ? '' : ` title="${esc(texto('edicion.accion.mas'))}"`;
  return `<button class="accion" data-editar-album="${k}" aria-keyshortcuts="E"${tituloEditar}${bloqueo}>${I.lapiz}<span>${esc(texto('edicion.accion.editar'))}</span></button>`
    + `<button class="accion icono" data-album-mas="${k}" aria-haspopup="menu" aria-expanded="false" aria-label="${esc(texto('edicion.accion.mas'))}"${tituloMas}${bloqueo}>${I.puntos}</button>`;
}

/* El «⋯» de una tarjeta. `objetivo`: 'disco:<k>' o 'carpeta:<abs>'. */
export function htmlTarjetaMas(objetivo, titulo) {
  const etiqueta = esc(texto('edicion.accion.masDe', { titulo }));
  return `<button class="tarjeta-mas" data-tarjeta-mas="${esc(objetivo)}" aria-haspopup="menu" aria-expanded="false" aria-label="${etiqueta}" title="${etiqueta}">${I.puntos}</button>`;
}
