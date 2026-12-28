/* Direcciones del módulo de música dentro del armazón y su API.
 *
 * El formato interno de ruta de lauds sigue siendo el de siempre (`#/album/7`);
 * aquí se traduce a la dirección real (`/lauds/album/7`) y a la inversa. Así
 * el resto del código (que compara, corta y parsea esas cadenas) no cambia.
 * Sin DOM y sin importar nada de lauds: se prueba aislado. */

export const PREFIJO = '/lauds';
export const BASE_API = '/api/lauds';

const esRutaDeLauds = (pathname) => pathname === PREFIJO || pathname.startsWith(`${PREFIJO}/`);

/* '/img?p=1' → '/api/lauds/img?p=1'. Lanza si no empieza por '/'. */
export function rutaApi(p) {
  if (typeof p !== 'string' || !p.startsWith('/')) {
    throw new Error(`direccion: ruta de API no válida: ${p}`);
  }
  return BASE_API + p;
}

/* Dirección → ruta interna. null si no es de lauds. Conserva tal cual los %XX. */
export function aHash(pathname, search) {
  if (typeof pathname !== 'string' || !esRutaDeLauds(pathname)) return null;
  const resto = pathname.slice(PREFIJO.length).replace(/^\//, '');
  return `#/${resto}${search || ''}`;
}

/* Ruta interna → dirección. */
export function aDireccion(hash) {
  if (typeof hash === 'string' && hash.startsWith(PREFIJO)) return hash;
  if (hash === '' || hash === '#') return `${PREFIJO}/`;
  if (typeof hash === 'string' && hash.startsWith('#/')) {
    const resto = hash.slice(2);
    return resto ? `${PREFIJO}/${resto}` : `${PREFIJO}/`;
  }
  throw new Error(`direccion: ruta de lauds no válida: ${hash}`);
}

/* Igual que aDireccion, para plantillas: href="${href('#/album/7')}". */
export function href(hash) {
  return aDireccion(hash);
}

/* La ruta interna de la dirección actual del navegador, o '' fuera de lauds. */
export function hashActual() {
  const loc = globalThis.location;
  if (!loc) return '';
  return aHash(loc.pathname, loc.search) || '';
}

let navegador = null;

/* La función que navega la pondrá modulo.js con ctx.navegar. */
export function fijarNavegador(fn) {
  navegador = fn;
}

/* Navega a la ruta interna. */
export function ir(hash, { reemplazar = false } = {}) {
  if (!navegador) throw new Error('direccion: falta el navegador (fijarNavegador)');
  navegador(aDireccion(hash), { reemplazar });
}

export function atras() {
  globalThis.history.back();
}

export function adelante() {
  globalThis.history.forward();
}

const oyentes = new Set();

/* Suscripción a cambios de ruta de lauds; devuelve la baja. */
export function alCambiar(fn) {
  oyentes.add(fn);
  return () => oyentes.delete(fn);
}

/* Avisa a todas las suscripciones con la ruta actual. */
export function avisar() {
  const actual = hashActual();
  for (const fn of [...oyentes]) fn(actual);
}

/* Enlace antiguo con almohadilla: '/lauds/#/album/7' → '/lauds/album/7'. */
export function traducirAlmohadilla(pathname, hash) {
  if (typeof pathname !== 'string' || !esRutaDeLauds(pathname)) return null;
  if (typeof hash !== 'string' || !hash.startsWith('#/')) return null;
  return aDireccion(hash);
}
