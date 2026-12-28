/* El idioma de la interfaz: cargarlo del núcleo, interpolar valores, elegir
 * plural y aplicar las traducciones al DOM marcado con data-i18n. Sin
 * dependencias.
 *
 * El idioma se fija UNA vez, antes de pintar (contrato lauds-web, L1); ningún
 * otro módulo lo cambia. El módulo es puro salvo cargarIdioma() (lee el
 * catálogo del núcleo) y aplicarTraducciones(), que toca el DOM.
 */

/** Los códigos de idioma que da el núcleo; se rellenan al cargar el idioma. */
export let IDIOMAS = [];

/** El idioma al que se cae cuando nada dice otra cosa. */
export const IDIOMA_POR_DEFECTO = 'en';

// El idioma en curso y los catálogos ya cargados, en memoria.
let idioma = IDIOMA_POR_DEFECTO;
const textosPorIdioma = new Map();
let textosActual = {};
let textosIngles = {};

// Etiqueta BCP 47 razonable: dos o más segmentos alfanuméricos de 1 a 8
// caracteres, el primero solo letras, separados por guiones.
const RX_ETIQUETA = /^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$/;

function baseDe(codigo) {
  const corte = codigo.indexOf('-');
  return corte < 0 ? codigo : codigo.slice(0, corte);
}

// Busca una etiqueta entre los códigos del núcleo: primero la etiqueta
// completa y, si no, su idioma base. Devuelve el código del núcleo o null.
function coincidirEtiqueta(etiqueta, codigos) {
  if (typeof etiqueta !== 'string') return null;
  const limpia = etiqueta.trim();
  if (!RX_ETIQUETA.test(limpia)) return null;
  const minuscula = limpia.toLowerCase();
  const exacta = codigos.find((codigo) => codigo.toLowerCase() === minuscula);
  if (exacta) return exacta;
  const base = baseDe(minuscula);
  return codigos.find((codigo) => baseDe(codigo).toLowerCase() === base) || null;
}

/** El idioma de una lista de etiquetas BCP 47 (navigator.languages),
 *  comparando con los códigos del núcleo. Sin coincidencia: el de defecto. */
export function idiomaDeEtiquetas(etiquetas, codigos = IDIOMAS) {
  if (!Array.isArray(etiquetas)) return IDIOMA_POR_DEFECTO;
  for (const etiqueta of etiquetas) {
    const codigo = coincidirEtiqueta(etiqueta, codigos);
    if (codigo) return codigo;
  }
  return IDIOMA_POR_DEFECTO;
}

/** El idioma del parámetro de la carcasa comparado con los códigos del núcleo,
 *  o null si no vale o no está entre ellos. */
export function idiomaDeParametro(valor, codigos = IDIOMAS) {
  if (typeof valor !== 'string') return null;
  const recortado = valor.trim();
  if (!RX_ETIQUETA.test(recortado)) return null;
  return coincidirEtiqueta(recortado, codigos);
}

async function pedir(ruta) {
  let res;
  try {
    res = await fetch(ruta, { headers: { Accept: 'application/json' } });
  } catch (err) {
    throw new Error(`No se pudo conectar con el servidor: ${err.message}`);
  }
  if (!res || !res.ok) {
    const estado = res ? `${res.status}${res.statusText ? ` ${res.statusText}` : ''}` : 'sin respuesta';
    throw new Error(`No se pudo conectar con el servidor: ${ruta} respondió ${estado}`);
  }
  try {
    return await res.json();
  } catch (err) {
    throw new Error(`No se pudo leer la respuesta de ${ruta}: ${err.message}`);
  }
}

/** Carga el idioma y los textos de lauds desde el núcleo. Lanza si alguna
 *  petición falla; en ese caso el estado anterior queda intacto. */
export async function cargarIdioma() {
  const ajustes = await pedir('/api/core/settings');
  const lista = await pedir('/api/core/i18n');
  const codigos = [];
  for (const entrada of (Array.isArray(lista) ? lista : [])) {
    if (!entrada || typeof entrada.code !== 'string' || entrada.code === '') continue;
    if (!codigos.includes(entrada.code)) codigos.push(entrada.code);
  }
  IDIOMAS = codigos;

  const guardado = ajustes && typeof ajustes.language === 'string'
    ? ajustes.language.trim()
    : '';
  let elegido = guardado !== '' && codigos.includes(guardado) ? guardado : null;
  if (!elegido) {
    const enCarcasa = typeof window !== 'undefined' && window.laudsCarcasa === true;
    if (enCarcasa) {
      const busqueda = typeof location !== 'undefined' && typeof location.search === 'string'
        ? location.search
        : '';
      elegido = idiomaDeParametro(new URLSearchParams(busqueda).get('idioma'), codigos);
    }
    if (!elegido) {
      const lenguas = typeof navigator !== 'undefined' && navigator
        ? navigator.languages
        : undefined;
      elegido = idiomaDeEtiquetas(lenguas, codigos);
    }
  }
  if (!elegido) elegido = IDIOMA_POR_DEFECTO;

  const textos = await pedir(`/api/core/i18n/${encodeURIComponent(elegido)}/lauds`);
  const ingles = elegido === IDIOMA_POR_DEFECTO
    ? textos
    : await pedir(`/api/core/i18n/${IDIOMA_POR_DEFECTO}/lauds`);

  textosPorIdioma.set(elegido, textos);
  textosPorIdioma.set(IDIOMA_POR_DEFECTO, ingles);
  idioma = elegido;
  textosActual = textos;
  textosIngles = ingles;
}

/** Cambia el idioma en curso entre los catálogos ya cargados. */
export function fijarIdioma(nuevo) {
  if (!IDIOMAS.includes(nuevo)) {
    throw new Error(`Idioma desconocido «${nuevo}»: los válidos son ${IDIOMAS.join(', ')}`);
  }
  idioma = nuevo;
  textosActual = textosPorIdioma.get(nuevo) || {};
  textosIngles = textosPorIdioma.get(IDIOMA_POR_DEFECTO) || {};
}

/** El idioma en curso; al cargar el módulo, IDIOMA_POR_DEFECTO. */
export function idiomaActual() {
  return idioma;
}

// Sustituye los marcadores {nombre} de un texto por datos[nombre]; el
// marcador que no está en datos se deja tal cual.
const RX_MARCADOR = /\{(\w+)\}/g;
function interpolar(cadena, datos) {
  if (!datos) return cadena;
  return cadena.replace(RX_MARCADOR, (marcador, nombre) => (
    Object.prototype.hasOwnProperty.call(datos, nombre) ? String(datos[nombre]) : marcador
  ));
}

function buscarExacto(clave) {
  const completa = `lauds.${clave}`;
  for (const mapa of [textosActual, textosIngles]) {
    if (mapa && Object.prototype.hasOwnProperty.call(mapa, completa)) return mapa[completa];
  }
  return undefined;
}

function buscarValor(clave) {
  const directo = buscarExacto(clave);
  if (directo !== undefined) return directo;
  // Las vistas que piden la forma antigua .uno/.otros directamente a texto()
  // siguen encontrando la forma correspondiente del objeto de plural.
  const partes = /^(.*)\.(uno|otros)$/.exec(clave);
  if (!partes) return undefined;
  const base = buscarExacto(partes[1]);
  if (!base || typeof base !== 'object') return undefined;
  if (partes[2] === 'uno') return typeof base.one === 'string' ? base.one : base.other;
  return typeof base.other === 'string' ? base.other : undefined;
}

function elegirForma(valor, n) {
  let forma = 'other';
  try {
    forma = new Intl.PluralRules(idioma).select(n);
  } catch {
    forma = 'other';
  }
  if (typeof valor[forma] === 'string') return valor[forma];
  return typeof valor.other === 'string' ? valor.other : undefined;
}

/** Traduce una clave. `datos` sustituye los marcadores `{nombre}`. Clave que no
 *  está en el idioma se busca en inglés y, si tampoco, devuelve la clave. */
export function texto(clave, datos) {
  const valor = buscarValor(clave);
  if (typeof valor === 'string') return interpolar(valor, datos);
  if (valor && typeof valor === 'object') {
    const cadena = typeof datos?.n === 'number'
      ? elegirForma(valor, datos.n)
      : (typeof valor.other === 'string' ? valor.other : undefined);
    if (cadena !== undefined) return interpolar(cadena, datos);
  }
  return clave;
}

/** Traduce una clave con plural: elige la forma con Intl.PluralRules y, si
 *  falta, usa «other»; añade n a los datos. */
export function plural(clave, n, datos) {
  const valor = buscarValor(clave);
  if (typeof valor === 'string') return interpolar(valor, { ...datos, n });
  if (!valor || typeof valor !== 'object') return clave;
  const cadena = elegirForma(valor, n);
  if (cadena === undefined) return clave;
  return interpolar(cadena, { ...datos, n });
}

/** Aplica la tabla al DOM: `[data-i18n]` pone el textContent y cada
 *  `data-i18n-<attr>` pone ese atributo. `raiz` es un Element o Document. */
export function aplicarTraducciones(raiz) {
  // querySelectorAll no incluye el propio nodo raíz: si es un Element (tiene
  // getAttribute, a diferencia de Document) y lleva la marca, se añade a mano.
  const esElemento = typeof raiz.getAttribute === 'function';

  const conTexto = [...raiz.querySelectorAll('[data-i18n]')];
  if (esElemento && raiz.getAttribute('data-i18n') !== null) conTexto.unshift(raiz);
  for (const el of conTexto) {
    el.textContent = texto(el.getAttribute('data-i18n'));
  }

  const todos = [...raiz.querySelectorAll('*')];
  if (esElemento) todos.unshift(raiz);
  for (const el of todos) {
    // Copia de los atributos: en el DOM real, `attributes` es una lista viva
    // y añadir uno nuevo mientras se recorre podría saltarse otro.
    for (const atributo of [...el.attributes]) {
      if (atributo.name.startsWith('data-i18n-')) {
        const destino = atributo.name.slice('data-i18n-'.length);
        el.setAttribute(destino, texto(atributo.value));
      }
    }
  }
}
