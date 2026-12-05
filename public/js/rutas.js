// Funciones puras de ruta para la web: entiende tanto las de Windows
// ('Z:\musica\a') como las de siempre ('/datos/musica/a') sin normalizar
// nada: la ruta que se envía al servidor es la que llegó. Sin DOM ni store.js.

/* El separador que usa la ruta: barra invertida solo si lleva \ y ninguna /;
 * si hay mezcla (o ninguna), manda la barra normal. */
export function separadorDe(ruta) {
  const s = String(ruta ?? '');
  return s.includes('\\') && !s.includes('/') ? '\\' : '/';
}

const RX_BARRAS_FINALES = /[\\/]+$/;

/* Quita las barras finales sobrantes, salvo en la raíz: '/', '//', 'Z:\' y
 * 'Z:/' se quedan como están. */
export function sinBarraFinal(ruta) {
  const s = String(ruta ?? '');
  if (!s) return s;
  const limpia = s.replace(RX_BARRAS_FINALES, '');
  if (limpia === '') {
    if (s.startsWith('//') || s.startsWith('\\\\')) return s.slice(0, 2);
    return s[0] === '\\' ? '\\' : '/';
  }
  if (/^[A-Za-z]:$/.test(limpia)) {
    return s.length > limpia.length ? limpia + separadorDe(s) : limpia;
  }
  return limpia;
}

/* Componentes de la ruta, sin vacíos. Da igual que separen \ o /. */
export function partes(ruta) {
  return String(ruta ?? '').split(/[\\/]+/).filter(Boolean);
}

const esRaizDeRuta = (ruta) =>
  ruta === '/' || ruta === '//' || ruta === '\\' || ruta === '\\\\'
  || /^[A-Za-z]:[\\/]$/.test(ruta);

/* El padre de la ruta, o '' si no tiene (una raíz o un nombre suelto). */
export function padreDe(ruta) {
  const limpia = sinBarraFinal(ruta);
  if (!limpia || esRaizDeRuta(limpia)) return '';
  const corte = limpia.search(/[\\/][^\\/]*$/);
  if (corte < 0) return '';
  /* La raíz conserva su clase: el padre de '\\srv' es '\\' (UNC), no un
   * separador suelto; el de '//srv' es '//'; y el de '/a' es '/'. */
  if (corte === 0) return limpia.startsWith('\\\\') ? limpia.slice(0, 2) : limpia[0];
  if (corte === 1 && (limpia.startsWith('//') || limpia.startsWith('\\\\'))) return limpia.slice(0, 2);
  if (corte === 2 && /^[A-Za-z]:[\\/]/.test(limpia)) return limpia.slice(0, 3);
  return limpia.slice(0, corte);
}

/* El último componente de la ruta; '' en una raíz. */
export function baseDe(ruta) {
  const limpia = sinBarraFinal(ruta);
  if (!limpia || esRaizDeRuta(limpia)) return '';
  const corte = limpia.search(/[\\/][^\\/]*$/);
  return corte < 0 ? limpia : limpia.slice(corte + 1);
}

/* Pega `nombre` a `carpeta` con el separador que ya usa la carpeta. */
export function unir(carpeta, nombre) {
  const base = String(carpeta ?? '');
  const hijo = String(nombre ?? '');
  if (!base) return hijo;
  if (!hijo) return base;
  const limpia = sinBarraFinal(base);
  if (esRaizDeRuta(limpia)) return limpia + hijo;
  return `${limpia}${separadorDe(base)}${hijo}`;
}

/* La carpeta de Windows no distingue mayúsculas; la de siempre, sí. Es la
 * misma regla que `ignoraMayusculas` de `carpetas.ALocal` en el servidor. */
export function ignoraMayusculas(carpeta) {
  const s = String(carpeta ?? '');
  return /^[A-Za-z]:/.test(s) || s.startsWith('\\\\') || s.startsWith('//');
}

const igualComponente = (a, b, ignora) =>
  (ignora ? a.toLowerCase() === b.toLowerCase() : a === b);

/* Clase de raíz y componentes ya limpios: `..` se resuelve como carpetas.ALocal
 * (no se puede salir de la raíz) y dos rutas de clases distintas —unidad, UNC,
 * raíz '/' o relativa— nunca se comparan entre sí. */
function analizar(ruta) {
  const s = String(ruta ?? '').replace(/\\/g, '/');
  let clase = 'relativa';
  let resto = s;
  if (s.startsWith('//')) {
    clase = 'unc';
    resto = s.replace(/^\/+/, '');
  } else if (/^[A-Za-z]:\//.test(s)) {
    clase = 'unidad';
    resto = s.slice(2);
  } else if (s.startsWith('/')) {
    clase = 'raiz';
    resto = s.slice(1);
  }
  const piezas = [];
  for (const pieza of resto.split('/')) {
    if (!pieza || pieza === '.') continue;
    if (pieza === '..') {
      if (piezas.length && piezas[piezas.length - 1] !== '..') piezas.pop();
      else if (clase === 'relativa') piezas.push('..');
      continue;
    }
    piezas.push(pieza);
  }
  if (clase === 'unidad') piezas.unshift(s.slice(0, 2));
  return { clase, piezas };
}

/* Por componentes y estrictamente por debajo (una ruta no está dentro de sí
 * misma; `partesRelativas` y `nivelInicial` lo necesitan así). No distingue
 * mayúsculas cuando la carpeta es de unidad o UNC, igual que `carpetas.ALocal`
 * en el servidor, y no mezcla clases de raíz. */
export function dentroDe(ruta, carpeta) {
  const r = analizar(ruta);
  const c = analizar(carpeta);
  if (r.clase !== c.clase) return false;
  if (r.piezas.length <= c.piezas.length) return false;
  const ignora = ignoraMayusculas(carpeta);
  return c.piezas.every((pieza, i) => igualComponente(r.piezas[i], pieza, ignora));
}
