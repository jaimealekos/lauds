// Funciones puras del Explorador de Edición: carpetas conocidas por el índice,
// búsqueda, veredictos de destino, entradas de los menús y textos de borrar.
// Sin DOM ni store.js (llegan por parámetro): las pruebas las cargan en Node.

import { dentroDe, padreDe, nombreDe, partesRelativas } from './edicion-utiles.js';
import { sinBarraFinal } from './rutas.js';
import { texto, plural } from './idiomas.js';
import { esc, fmtNum, fmtSize, norm } from './fmt.js';

export const MAX_BUSQUEDA = 50;      // resultados que enseña el buscador de «Mover a…»
export const MAX_LISTA_BORRAR = 5;   // carpetas que nombra el diálogo de borrar antes de «y {n} más»
const SEPARADOR_RUTA = ' › ';

const comparador = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });
const porNombre = (a, b) => comparador.compare(a.nombre, b.nombre);

// ------------------------------------------------------------------ carpetas

/* La raíz más larga que contiene (o es) la ruta, o null si cae fuera de todas. */
function raizDe(ruta, raices) {
  let mejor = null;
  for (const raiz of raices) {
    if ((ruta === raiz || dentroDe(ruta, raiz)) && (mejor === null || raiz.length > mejor.length)) mejor = raiz;
  }
  return mejor;
}

/* Las carpetas que el navegador conoce sin preguntar al servidor: la carpeta
 * `al.f` de cada disco y todos sus padres hasta la raíz (incluida), sin
 * repetir. `sub` es la ruta del padre bajo su raíz, para distinguir dos
 * carpetas con el mismo nombre en los resultados de la búsqueda. */
export function carpetasConocidas(albumes, raices) {
  const limpias = raices.map(sinBarraFinal);
  const conocidas = new Map();
  for (const album of albumes) {
    if (!album.f) continue;
    const raiz = raizDe(album.f, limpias);
    let ruta = sinBarraFinal(album.f);
    while (!conocidas.has(ruta)) {
      const esRaiz = limpias.includes(ruta);
      conocidas.set(ruta, {
        ruta,
        nombre: nombreDe(ruta),
        sub: esRaiz ? '' : partesRelativas(padreDe(ruta), limpias).join(SEPARADOR_RUTA),
      });
      if (raiz === null || esRaiz) break;
      ruta = padreDe(ruta);
    }
  }
  return [...conocidas.values()];
}

/* Las que tienen la consulta en el nombre, sin mayúsculas ni acentos, por
 * nombre y como mucho `max`. */
export function buscarCarpetas(consulta, conocidas, max = MAX_BUSQUEDA) {
  const buscada = norm(consulta).trim();
  if (!buscada) return [];
  return conocidas
    .filter((carpeta) => norm(carpeta.nombre).includes(buscada))
    .sort(porNombre)
    .slice(0, max);
}

/* Las hijas directas de `ruta` entre las conocidas; sin `ruta`, las raíces
 * (las que no cuelgan de ninguna otra conocida). */
export function hijasConocidas(ruta, conocidas) {
  const rutas = new Set(conocidas.map((carpeta) => carpeta.ruta));
  const padre = ruta ? sinBarraFinal(ruta) : '';
  return conocidas
    .filter((carpeta) => (padre ? padreDe(carpeta.ruta) === padre : !rutas.has(padreDe(carpeta.ruta))))
    .sort(porNombre)
    .map(({ ruta: rutaHija, nombre }) => ({ ruta: rutaHija, nombre }));
}

// ------------------------------------------------------------------ destinos

/* null si `destino` vale para mover `movidas`; 'esLaQueMueves' si es una de
 * ellas o cuelga de una; 'yaEsta' si todas están ya directamente en él. */
export function veredictoDestino(movidas, destino) {
  const meta = sinBarraFinal(destino);
  if (movidas.some((ruta) => meta === sinBarraFinal(ruta) || dentroDe(meta, ruta))) return 'esLaQueMueves';
  if (movidas.length && movidas.every((ruta) => padreDe(ruta) === meta)) return 'yaEsta';
  return null;
}

/* Lo que dice el fantasma del arrastre: el destino, el porqué de un no, o
 * lo que se lleva. */
export function rotuloArrastre(movidas, veredicto, nombreDestino) {
  if (veredicto === 'esLaQueMueves') return { texto: texto('edicion.mover.esLaQueMueves'), no: true };
  if (veredicto === 'yaEsta') return { texto: texto('edicion.mover.yaEsta'), no: true };
  if (nombreDestino) return { texto: texto('edicion.arrastre.moverA', { destino: nombreDestino }), no: false };
  const llevado = movidas.length > 1
    ? texto('edicion.arrastre.n', { n: movidas.length })
    : nombreDe(movidas[0] || '');
  return { texto: llevado, no: false };
}

// -------------------------------------------------------------------- menús

const SEPARADOR = { separador: true };

export const SEPARACION_MENU = 4;    // px entre el botón y su menú

/* El ancla de un menú contextual: la esquina inferior izquierda del botón que
 * lo abre, o el punto del clic derecho si no hay botón (`caja` = null). */
export function anclaMenu(caja, x, y) {
  return caja ? { x: caja.left, y: caja.bottom + SEPARACION_MENU } : { x, y };
}

/* Las entradas del «⋯» de un disco. `estrecho` (≤900 px) pasa «copiar ruta» y
 * «refrescar» de la fila de acciones al principio del menú. */
export function entradasMenuDisco({ enPagina = false, estrecho = false } = {}) {
  const entradas = [];
  /* En las tarjetas de Inicio no hay botón de la página del álbum, así que
   * «Añadir a colección» vive aquí; en la página ya está el suyo y no se
   * repite. */
  if (!enPagina) entradas.push({ id: 'coleccion', icono: 'enColeccion', clave: 'vista.anadirColeccion' }, SEPARADOR);
  if (estrecho) {
    entradas.push(
      { id: 'copiarRuta', icono: 'copiar', clave: 'vista.copiarRuta' },
      { id: 'refrescar', icono: 'refrescar', clave: 'vista.refrescarMetadatos' },
      SEPARADOR,
    );
  }
  entradas.push({ id: 'editar', icono: 'lapiz', clave: 'edicion.accion.editarMenu', ...(enPagina ? { sub: 'E' } : {}) });
  if (enPagina) entradas.push({ id: 'caratula', icono: 'imagen', clave: 'edicion.accion.caratula' });
  entradas.push(SEPARADOR, { id: 'borrar', icono: 'papelera', clave: 'edicion.accion.borrarDisco', peligro: true });
  return entradas;
}

/* Las entradas del «⋯» y del clic derecho de una tarjeta de carpeta. `n` son
 * las seleccionadas; con varias y esta entre ellas, renombrar y crear dentro
 * se desactivan y mover y borrar hablan de todas. */
export function entradasMenuCarpeta({ n = 1, esSeleccionada = false, esRaiz = false, tactil = false, esDisco = false } = {}) {
  if (esRaiz) return [{ id: 'nuevaDentro', icono: 'carpetaMas', clave: 'edicion.carpeta.nuevaDentro' }];
  const varias = esSeleccionada && n > 1;
  const entradas = [];
  if (esDisco) {
    entradas.push({ id: 'editar', icono: 'lapiz', clave: 'edicion.accion.editarMenu' }, SEPARADOR);
  }
  entradas.push(
    { id: 'renombrar', icono: 'lapiz', clave: 'edicion.carpeta.renombrar', sub: 'F2', desactivado: varias },
    { id: 'mover', icono: 'mover', clave: varias ? 'edicion.carpeta.moverN' : 'edicion.carpeta.mover', datos: { n } },
    { id: 'nuevaDentro', icono: 'carpetaMas', clave: 'edicion.carpeta.nuevaDentro', desactivado: varias },
  );
  if (tactil) entradas.push({ id: 'seleccionar', icono: 'check', clave: 'edicion.carpeta.seleccionar' });
  entradas.push(SEPARADOR, {
    id: 'borrar', icono: 'papelera', clave: varias ? 'edicion.carpeta.borrarN' : 'edicion.carpeta.borrar',
    datos: { n }, sub: 'Supr', peligro: true,
  });
  return entradas;
}

// -------------------------------------------------------------------- borrar

const esVarias = ({ tipo, n }) => tipo !== 'disco' && n > 1;

export function tituloBorrar({ tipo, titulo, n }) {
  if (tipo === 'pista') {
    return n > 1
      ? texto('edicion.borrar.tituloPistasN', { n })
      : texto('edicion.borrar.tituloPistaUno', { nombre: titulo });
  }
  return esVarias({ tipo, n })
    ? texto('edicion.borrar.tituloN', { n })
    : texto('edicion.borrar.tituloUno', { nombre: titulo });
}

export function botonBorrar({ tipo, n }) {
  if (tipo === 'disco') return texto('edicion.borrar.botonDisco');
  if (tipo === 'pista') return n > 1 ? texto('edicion.borrar.botonPistas', { n }) : texto('edicion.borrar.botonPista');
  return n > 1 ? texto('edicion.borrar.botonN', { n }) : texto('edicion.borrar.botonCarpeta');
}

/* Las cifras de lo que se pierde, con el tamaño en el formato de la casa. Las
 * cuentas a cero no se pintan: borrar pistas sueltas no habla de discos. */
export function htmlPerdida({ discos, pistas, bytes }) {
  if (!discos && !pistas) return `<p class="ed-perdida">${esc(texto('edicion.borrar.sinMusica'))}</p>`;
  const cifra = (valor, clave) => (valor
    ? `<span><b class="num">${esc(fmtNum(valor))}</b> ${esc(plural(clave, valor))}</span>`
    : '');
  return `<p class="ed-perdida">${cifra(discos, 'edicion.borrar.discos')}${cifra(pistas, 'edicion.borrar.pistas')}`
    + `<span><b class="num">${esc(fmtSize(bytes))}</b></span></p>`;
}

/* Borrar un disco borra su carpeta entera, salvo que en ella (o debajo) haya
 * otros discos del índice: entonces solo se borran los ficheros de este. */
export function alcanceDisco(albumes, bk) {
  const disco = albumes.find((album) => album.k === bk);
  const hayOtros = !!disco && !!disco.f && albumes.some((album) =>
    album.k !== bk && album.f && (album.f === disco.f || dentroDe(album.f, disco.f)));
  return hayOtros ? 'edicion.borrar.alcanceFicheros' : 'edicion.borrar.alcanceCarpeta';
}

/* Las migas de «Mover a…» para la carpeta `actual` (vacía = las raíces): de la
 * biblioteca a ella, cada una con su ruta absoluta (la de la biblioteca,
 * vacía si hay varias raíces). Con una sola raíz, la raíz misma es la
 * biblioteca. */
export function migasDeMover(actual, raices, nombreBiblioteca) {
  if (!actual) return [{ ruta: '', nombre: nombreBiblioteca }];
  const limpias = raices.map(sinBarraFinal);
  const cadena = [];
  let ruta = sinBarraFinal(actual);
  while (ruta !== '/' && ruta !== '') {
    cadena.unshift({ ruta, nombre: nombreDe(ruta) });
    if (limpias.includes(ruta)) break;
    ruta = padreDe(ruta);
  }
  if (limpias.length === 1 && cadena.length && cadena[0].ruta === limpias[0]) {
    cadena[0] = { ruta: cadena[0].ruta, nombre: nombreBiblioteca };
    return cadena;
  }
  return [{ ruta: '', nombre: nombreBiblioteca }, ...cadena];
}

// ---------------------------------------------------------------- navegación

/* A dónde va una vista que tenía abierta la carpeta `actual` cuando las `antes`
 * cambian de sitio (`despues`, en el mismo orden) o se borran (`despues` vacío).
 * null si `actual` no es ninguna de ellas ni cuelga de una: la vista no se
 * toca. Movida o renombrada: la misma carpeta con el prefijo cambiado; borrada:
 * el padre de la que cae. */
export function rutaTrasCambio(actual, antes, despues = []) {
  for (let i = 0; i < antes.length; i++) {
    if (actual !== antes[i] && !dentroDe(actual, antes[i])) continue;
    return despues[i] === undefined ? padreDe(antes[i]) : despues[i] + actual.slice(antes[i].length);
  }
  return null;
}

// ------------------------------------------------------------------ teclado

const HASH_ALBUM = '#/album/';
const HASH_EXPLORADOR = '#/explorador';

/* Qué hace una tecla de Edición (ids de `ATAJOS_EDICION`) en la vista `hash`, o
 * null si no tiene nada que hacer y la tecla sigue su camino. `elegidas` son las
 * carpetas seleccionadas; `rutaTarjeta`, la de la tarjeta con foco o señalada
 * por el puntero; `raices`, las carpetas raíz de la biblioteca, que ni se
 * renombran ni se borran. */
export function accionDeTecla({ accion, hash, elegidas = [], rutaTarjeta = null, raices = [] }) {
  if (accion === 'editar') {
    return hash.startsWith(HASH_ALBUM)
      ? { hace: 'editar', bk: decodeURIComponent(hash.slice(HASH_ALBUM.length)) }
      : null;
  }
  if (!hash.startsWith(HASH_EXPLORADOR)) return null;
  if (accion === 'quitarSel') return elegidas.length ? { hace: 'quitarSel' } : null;
  if (accion === 'todas') return { hace: 'todas' };
  if (accion === 'renombrar') {
    const unica = rutaTarjeta ?? (elegidas.length === 1 ? elegidas[0] : null);
    return unica && !raices.includes(unica) ? { hace: 'renombrar', ruta: unica } : null;
  }
  if (accion === 'borrar') {
    const rutas = elegidas.length ? elegidas : (rutaTarjeta ? [rutaTarjeta] : []);
    return rutas.length && !rutas.some((ruta) => raices.includes(ruta)) ? { hace: 'borrar', rutas } : null;
  }
  return null;
}
