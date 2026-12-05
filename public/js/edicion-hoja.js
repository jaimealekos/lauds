// Modelo del editor de disco: la «hoja» (estado en edición) y todas sus
// transformaciones. Puro: sin DOM ni store.js, para probarlo en Node. Toda
// función devuelve una hoja nueva y no muta la recibida.
//
// Hoja = { original: Disco del servidor,
//          disco: { titulo, artista, anio, genero }          (texto en edición),
//          pistas: [{ clave, disco, numero, titulo, artista, editable, formato, fichero }],
//          caratula: null | { tipo: 'fichero', fichero } | { tipo: 'mb', rgmbid },
//          carpeta: { renombrar, nombre, aMano } }
//
// Una «ref» de celda es 'disco.<campo>' o '<clave de pista>:<columna>'.

import { capitalizar, errorDeNombre, nombrePropuesto, sigueElPatron } from './edicion-utiles.js';

export const COLUMNAS = ['disco', 'numero', 'titulo', 'artista'];
export const MAX_FILAS_PREVIA = 40;
export const MAX_EDICIONES = 25;

const CAMPOS_DISCO = ['titulo', 'artista', 'anio', 'genero'];
const COLUMNAS_NUMERICAS = ['disco', 'numero'];
const MAX_ANIO = 9999;
const CIFRAS_NUMERO = 2;
const PREFIJO_DISCO = 'disco.';
const SEPARADOR_ETIQUETA = '·';
const RX_ENTERO = /^\d+$/;
const RX_LINEAS = /\r?\n/;

const recortar = (valor) => String(valor ?? '').trim();
const textoDe = (valor) => String(valor ?? '');
const esNumerica = (columna) => COLUMNAS_NUMERICAS.includes(columna);
const textoAnio = (anio) => (anio ? String(anio) : '');

// ----------------------------------------------------------------- construcción

function copiar(hoja) {
  return {
    ...hoja,
    disco: { ...hoja.disco },
    pistas: hoja.pistas.map((pista) => ({ ...pista })),
    carpeta: { ...hoja.carpeta },
  };
}

/* Valor de un campo de disco tal como lo enseña un campo de texto. */
const textoDeCampo = (campo, valor) => (campo === 'anio' ? textoAnio(valor) : textoDe(valor));

export function hojaDe(disco) {
  const varios = new Set(disco.variosValores || []);
  const valores = {};
  for (const campo of CAMPOS_DISCO) {
    valores[campo] = varios.has(campo) ? '' : textoDeCampo(campo, disco.disco[campo]);
  }
  const pistas = disco.pistas.map((pista) => ({
    clave: pista.clave,
    disco: textoDe(pista.disco),
    numero: textoDe(pista.numero),
    titulo: textoDe(pista.titulo),
    artista: textoDe(pista.artista),
    editable: !!pista.editable,
    formato: pista.formato,
    fichero: pista.fichero,
  }));
  const originales = { artista: disco.disco.artista, anio: disco.disco.anio, titulo: disco.disco.titulo };
  const hoja = {
    original: disco,
    disco: valores,
    pistas,
    caratula: null,
    carpeta: { renombrar: sigueElPatron(disco.nombreCarpeta, originales), nombre: '', aMano: false },
  };
  hoja.carpeta.nombre = propuestaCarpeta(hoja);
  return hoja;
}

// ------------------------------------------------------------------ validación

export function errorDeAnio(entrada) {
  const valor = recortar(entrada);
  if (valor === '') return null;
  if (RX_ENTERO.test(valor) && Number(valor) <= MAX_ANIO) return null;
  return 'edicion.editor.errorAnio';
}

export function errorDeNumero(entrada) {
  return RX_ENTERO.test(recortar(entrada)) ? null : 'edicion.editor.errorNumero';
}

export function erroresDe(hoja) {
  const errores = [];
  const claveAnio = errorDeAnio(hoja.disco.anio);
  if (claveAnio) errores.push({ donde: 'anio', clave: claveAnio, datos: {} });
  for (const pista of hoja.pistas) {
    for (const columna of COLUMNAS_NUMERICAS) {
      const clave = errorDeNumero(pista[columna]);
      if (clave) errores.push({ donde: `celda:${pista.clave}:${columna}`, clave, datos: {} });
    }
  }
  if (hoja.carpeta.renombrar && mostrarCarpeta(hoja)) {
    const error = errorDeNombre(hoja.carpeta.nombre);
    if (error) errores.push({ donde: 'carpeta', clave: error.clave, datos: error.datos });
  }
  return errores;
}

// -------------------------------------------------------------------- cambios

const originalesPorClave = (hoja) => new Map(hoja.original.pistas.map((pista) => [String(pista.clave), pista]));

function campoCambiado(hoja, campo) {
  const actual = recortar(hoja.disco[campo]);
  const variosValores = (hoja.original.variosValores || []).includes(campo);
  if (variosValores && actual === '') return false;
  const original = recortar(textoDeCampo(campo, hoja.original.disco[campo]));
  if (campo === 'anio' && RX_ENTERO.test(actual)) return Number(actual) !== Number(original || 0);
  return actual !== original;
}

function valorDeCampo(campo, entrada) {
  const valor = recortar(entrada);
  if (campo !== 'anio') return valor;
  if (valor === '') return 0;
  return RX_ENTERO.test(valor) ? Number(valor) : valor;
}

function celdaCambiada(pista, original, columna) {
  const actual = recortar(pista[columna]);
  if (esNumerica(columna)) {
    return !RX_ENTERO.test(actual) || Number(actual) !== Number(original[columna]);
  }
  return actual !== recortar(original[columna]);
}

function valorDeCelda(columna, entrada) {
  const valor = recortar(entrada);
  return esNumerica(columna) && RX_ENTERO.test(valor) ? Number(valor) : valor;
}

/* Celdas de pista que difieren del servidor, en el orden de las filas. */
function celdasCambiadas(hoja) {
  const originales = originalesPorClave(hoja);
  const cambiadas = [];
  for (const pista of hoja.pistas) {
    const original = originales.get(String(pista.clave));
    if (!original) continue;
    for (const columna of COLUMNAS) {
      if (celdaCambiada(pista, original, columna)) cambiadas.push({ pista, columna, original });
    }
  }
  return cambiadas;
}

function carpetaCambiada(hoja) {
  const { renombrar, nombre } = hoja.carpeta;
  if (!renombrar || !mostrarCarpeta(hoja) || nombre === hoja.original.nombreCarpeta) return null;
  return nombre;
}

/* Solo lo que difiere. `carpeta` es null o el nombre nuevo (puede ser '' si se
 * ha vaciado el campo: es un cambio con error, no la ausencia de cambio). */
export function cambios(hoja) {
  const disco = {};
  for (const campo of CAMPOS_DISCO) {
    if (campoCambiado(hoja, campo)) disco[campo] = valorDeCampo(campo, hoja.disco[campo]);
  }
  const porClave = new Map();
  for (const { pista, columna } of celdasCambiadas(hoja)) {
    const entrada = porClave.get(pista.clave) || { clave: pista.clave };
    entrada[columna] = valorDeCelda(columna, pista[columna]);
    porClave.set(pista.clave, entrada);
  }
  return { disco, pistas: [...porClave.values()], caratula: hoja.caratula, carpeta: carpetaCambiada(hoja) };
}

export function contarCambios(hoja) {
  const camposDeDisco = CAMPOS_DISCO.filter((campo) => campoCambiado(hoja, campo)).length;
  return camposDeDisco + celdasCambiadas(hoja).length
    + (hoja.caratula ? 1 : 0) + (carpetaCambiada(hoja) !== null ? 1 : 0);
}

// -------------------------------------------------------------------- carpeta

export function propuestaCarpeta(hoja) {
  const anio = recortar(hoja.disco.anio);
  return nombrePropuesto({
    artista: recortar(hoja.disco.artista),
    anio: RX_ENTERO.test(anio) ? Number(anio) : 0,
    titulo: recortar(hoja.disco.titulo),
  }, hoja.original.nombreCarpeta);
}

export function conPropuesta(hoja) {
  if (hoja.carpeta.aMano) return hoja;
  const nueva = copiar(hoja);
  nueva.carpeta.nombre = propuestaCarpeta(hoja);
  return nueva;
}

export function mostrarCarpeta(hoja) {
  return propuestaCarpeta(hoja) !== hoja.original.nombreCarpeta;
}

// ----------------------------------------------------------- lectura y escritura

const esRefDisco = (ref) => ref.startsWith(PREFIJO_DISCO);

function partirRef(ref) {
  const corte = ref.lastIndexOf(':');
  return { clave: ref.slice(0, corte), columna: ref.slice(corte + 1) };
}

const buscarPista = (hoja, clave) => hoja.pistas.find((pista) => String(pista.clave) === clave);

function leerRef(hoja, ref) {
  if (esRefDisco(ref)) return textoDe(hoja.disco[ref.slice(PREFIJO_DISCO.length)]);
  const { clave, columna } = partirRef(ref);
  return textoDe(buscarPista(hoja, clave)[columna]);
}

/* Escribe sobre una hoja que ya es copia. */
function escribirRef(hoja, ref, valor) {
  if (esRefDisco(ref)) {
    hoja.disco[ref.slice(PREFIJO_DISCO.length)] = valor;
    return;
  }
  const { clave, columna } = partirRef(ref);
  buscarPista(hoja, clave)[columna] = valor;
}

/* Aplica [[ref, valor], …] y deja como `tocadas` solo las que cambian. */
function aplicarValores(hoja, propuestas) {
  const nueva = copiar(hoja);
  const tocadas = [];
  for (const [ref, valor] of propuestas) {
    if (leerRef(nueva, ref) === textoDe(valor)) continue;
    escribirRef(nueva, ref, textoDe(valor));
    tocadas.push(ref);
  }
  return { hoja: nueva, tocadas, n: tocadas.length };
}

// ----------------------------------------------------------------- herramientas

export function aplicarCapitalizar(hoja, modo) {
  const propuestas = [[`${PREFIJO_DISCO}titulo`, capitalizar(textoDe(hoja.disco.titulo), modo)]];
  for (const pista of hoja.pistas) propuestas.push([`${pista.clave}:titulo`, capitalizar(textoDe(pista.titulo), modo)]);
  return aplicarValores(hoja, propuestas);
}

export function aplicarRenumerar(hoja) {
  const propuestas = [];
  let discoActual = null;
  let numero = 0;
  for (const pista of hoja.pistas) {
    const disco = recortar(pista.disco);
    if (disco !== discoActual) {
      discoActual = disco;
      numero = 0;
    }
    numero++;
    propuestas.push([`${pista.clave}:numero`, String(numero)]);
  }
  return aplicarValores(hoja, propuestas);
}

export function aplicarIgualarArtista(hoja) {
  const artista = textoDe(hoja.disco.artista);
  if (recortar(artista) === '') return { hoja: copiar(hoja), tocadas: [], n: 0 };
  return aplicarValores(hoja, hoja.pistas.map((pista) => [`${pista.clave}:artista`, artista]));
}

/* Una línea por fila desde `fila`, en `columna`. Las líneas vacías se saltan y
 * lo que sobra se descarta. `n` cuenta las líneas puestas, cambien o no la celda. */
export function aplicarPegado(hoja, fila, columna, entrada) {
  const lineas = entrada.split(RX_LINEAS).filter((linea) => linea.trim() !== '');
  const propuestas = [];
  lineas.forEach((linea, i) => {
    const pista = hoja.pistas[fila + i];
    if (pista) propuestas.push([`${pista.clave}:${columna}`, linea.trim()]);
  });
  const resultado = aplicarValores(hoja, propuestas);
  return { ...resultado, n: propuestas.length };
}

/* Ctrl+D: copia a la celda el valor de la de arriba. */
export function aplicarCopiarArriba(hoja, fila, columna) {
  const arriba = hoja.pistas[fila - 1];
  const pista = hoja.pistas[fila];
  if (!arriba || !pista) return { hoja: copiar(hoja), tocadas: [], n: 0 };
  return aplicarValores(hoja, [[`${pista.clave}:${columna}`, arriba[columna]]]);
}

/* Las pistas de MusicBrainz se casan por posición (fila i con pistas[i]). */
export function aplicarEdicionMb(hoja, discoMb) {
  const propuestas = [
    [`${PREFIJO_DISCO}titulo`, discoMb.titulo],
    [`${PREFIJO_DISCO}artista`, discoMb.artista],
  ];
  if (discoMb.anio > 0) propuestas.push([`${PREFIJO_DISCO}anio`, String(discoMb.anio)]);
  const pistasMb = discoMb.pistas || [];
  const minimo = Math.min(pistasMb.length, hoja.pistas.length);
  for (let i = 0; i < minimo; i++) {
    for (const columna of COLUMNAS) propuestas.push([`${hoja.pistas[i].clave}:${columna}`, pistasMb[i][columna]]);
  }
  const resultado = aplicarValores(hoja, propuestas);
  const descuadre = pistasMb.length === hoja.pistas.length
    ? null
    : { m: pistasMb.length, n: hoja.pistas.length, min: minimo };
  return { ...resultado, descuadre };
}

export function deshacerHerramienta(hoja, antes, tocadas) {
  const nueva = copiar(hoja);
  for (const ref of tocadas) escribirRef(nueva, ref, leerRef(antes, ref));
  return nueva;
}

// -------------------------------------------------------------------- MusicBrainz

/* Fecha ascendente con las vacías al final. */
const compararFechas = (a, b) => {
  const fechaA = a || '';
  const fechaB = b || '';
  if (fechaA === fechaB) return 0;
  if (fechaA === '') return 1;
  if (fechaB === '') return -1;
  return fechaA < fechaB ? -1 : 1;
};

/* Primero las ediciones con tantas pistas como filas, luego el resto; dentro,
 * de la más antigua a la más nueva. Corta a `max`. */
export function ordenarEdiciones(ediciones, nPistas, max = MAX_EDICIONES) {
  const rango = (edicion) => (edicion.pistas === nPistas ? 0 : 1);
  return [...ediciones]
    .sort((a, b) => rango(a) - rango(b) || compararFechas(a.fecha, b.fecha))
    .slice(0, max);
}

export function consultaMb(hoja) {
  return `${hoja.disco.artista} ${hoja.disco.titulo}`.trim();
}

// ---------------------------------------------------------------- vista previa

const numeroDeDos = (valor) => {
  const entrada = recortar(valor);
  return RX_ENTERO.test(entrada) ? String(Number(entrada)).padStart(CIFRAS_NUMERO, '0') : entrada;
};

const textoNumerico = (valor) => {
  const entrada = recortar(valor);
  return RX_ENTERO.test(entrada) ? String(Number(entrada)) : entrada;
};

const textoDeCelda = (columna, valor) => (esNumerica(columna) ? textoNumerico(valor) : recortar(valor));

export function diferencias(hoja) {
  const cambiado = cambios(hoja);
  const disco = CAMPOS_DISCO.filter((campo) => campo in cambiado.disco).map((campo) => ({
    campo,
    antes: recortar(textoDeCampo(campo, hoja.original.disco[campo])),
    despues: String(cambiado.disco[campo]),
  }));

  const variosDiscos = new Set(hoja.pistas.map((pista) => textoNumerico(pista.disco))).size > 1;
  const orden = (valor) => (RX_ENTERO.test(recortar(valor)) ? Number(recortar(valor)) : 0);
  const filas = celdasCambiadas(hoja).map((celda, posicion) => ({ ...celda, posicion }));
  filas.sort((a, b) => orden(a.pista.disco) - orden(b.pista.disco)
    || orden(a.pista.numero) - orden(b.pista.numero) || a.posicion - b.posicion);
  const pistas = filas.map(({ pista, columna, original }) => ({
    etiqueta: variosDiscos
      ? `${textoNumerico(pista.disco)}${SEPARADOR_ETIQUETA}${numeroDeDos(pista.numero)}`
      : numeroDeDos(pista.numero),
    campo: columna,
    antes: textoDeCelda(columna, original[columna]),
    despues: textoDeCelda(columna, pista[columna]),
  }));

  const carpeta = cambiado.carpeta === null
    ? null
    : { antes: hoja.original.nombreCarpeta, despues: cambiado.carpeta };
  return { disco, pistas, carpeta };
}

export function resumenPrevia(hoja) {
  const cambiado = cambios(hoja);
  const tocaDisco = Object.keys(cambiado.disco).length > 0;
  const conCelda = new Set(celdasCambiadas(hoja).map(({ pista }) => pista.clave));
  const recibeTexto = (pista) => tocaDisco || conCelda.has(pista.clave);
  const soloPlex = hoja.pistas.filter((pista) => !pista.editable && recibeTexto(pista));
  const formatos = [...new Set(soloPlex.map((pista) => pista.formato))];
  const ficheros = hoja.pistas.filter((pista) => pista.editable && (hoja.caratula || recibeTexto(pista))).length;
  return {
    c: contarCambios(hoja),
    f: ficheros,
    carpeta: cambiado.carpeta !== null,
    caratula: !!hoja.caratula,
    soloPlex: { n: soloPlex.length, formato: formatos.join(', ') },
  };
}

// ------------------------------------------------------------------- guardado

export function cuerpoGuardar(hoja) {
  const cambiado = cambios(hoja);
  const cuerpo = {};
  if (Object.keys(cambiado.disco).length > 0) cuerpo.disco = cambiado.disco;
  if (cambiado.pistas.length > 0) cuerpo.pistas = cambiado.pistas;
  if (cambiado.carpeta !== null) cuerpo.nombreCarpeta = cambiado.carpeta;
  return Object.keys(cuerpo).length > 0 ? cuerpo : null;
}

export function avisoNoEditables(pistas) {
  const noEditables = pistas.filter((pista) => !pista.editable);
  if (noEditables.length === 0) return null;
  const formato = [...new Set(noEditables.map((pista) => pista.formato))].join(', ');
  const clave = noEditables.length === pistas.length ? 'edicion.plex.todo' : 'edicion.plex.aviso';
  return { clave, n: noEditables.length, formato };
}
