/* Explorador — la biblioteca carpeta a carpeta, tal como está en el disco.
 *
 * Álbumes y artistas se arman en `store.js` a partir de los metadatos que trae
 * Plex, y ahí es donde un disco mal etiquetado se pierde: sale desperdigado o
 * ni sale. El Explorador no mira esos metadatos, mira la RUTA de cada pista
 * (`t.f`, que ya viaja en el índice), así que enseña la biblioteca como está
 * de verdad guardada. Es, a propósito, el sitio donde se ven los estropicios.
 *
 * El módulo se divide en dos mitades, como favoritos.js:
 *
 *  - La construcción del árbol es lógica pura sobre una lista de pistas y una
 *    lista de raíces: no toca `document` ni en la carga ni en ningún sitio, y
 *    por eso `herramientas/pruebas.js` puede cargarlo y probarlo sin navegador.
 *  - El resto —la caché, la vista, el puente con el motor de audio— sí mira
 *    `state`, pero solo DENTRO de las funciones, nunca al importarse.
 */

import { state, collator } from './store.js';
import { I } from './icons.js';
import { esc, fmtNum } from './fmt.js';
import { filaPista, tarjeta, tarjetaAlbum, arte, vistaNada, columnasPistas, cabRepro } from './views.js';
import { texto, plural } from './idiomas.js';
import { ajustesAhora } from './config.js';
import { htmlTarjetaMas } from './edicion-utiles.js';
import { baseDe, dentroDe, padreDe } from './rutas.js';
import { href } from './direccion.js';

const sep = '<span class="punto"></span>';

/* El módulo Edición, encendido en los ajustes. */
const edicionActiva = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);

/* El prefijo que se le pone a `origen`/`ctx` para que main.js sepa que esa
 * cadena es una ruta de carpeta y no la clave numérica de un álbum o una
 * playlist. Iguales las dos veces a propósito: `pistasDeOrigen` (el puente con
 * el motor) y `vistaExplorador`/`tarjetaCarpeta` (lo que pinta las filas y las
 * tarjetas) tienen que fabricar y leer exactamente el mismo prefijo. */
export const ORIGEN_PFX = 'explorador:';

/* El prefijo hermano, para la lista de favoritas de UNA carpeta. Un `split(':')`
 * da `explorador-fav` de tipo, no `explorador`: main.js lo resuelve aparte
 * —con `pistasFavoritasDeOrigen`— sin confundirlo con reproducir la carpeta
 * entera. */
export const ORIGEN_FAV_PFX = 'explorador-fav:';

/* Cómo se escribe el contexto de las favoritas de una carpeta —el que llevan
 * sus filas en `data-ctx` y el que `pistasFavoritasDeOrigen` vuelve a leer—, en
 * un solo sitio: lo usan la vista y el repintado en vivo de main.js, y son dos
 * sitios que se separarían en cuanto uno codificara a su manera. */
export function ctxFavDeRuta(rutaCod) {
  return ORIGEN_FAV_PFX + encodeURIComponent(rutaDecodificada(rutaCod));
}

/* Las pistas sin ruta, o con una ruta que no cae bajo ninguna raíz declarada
 * (`section.locations`), no pueden desaparecer en silencio: se agrupan en esta
 * carpeta de mentira, colgada del primer nivel. En esta biblioteca no se ha
 * dado nunca el caso —las 35.964 pistas reales casan todas—, pero un montaje
 * distinto de Plex, con más de una raíz mal declarada, sí podría darlo, y
 * entonces mejor un cajón visible que un recuento que no cuadra. */
export const SIN_RAIZ = '(fuera de la biblioteca)';

/* La ruta viaja codificada por el hash y vuelve por aquí. `decodeURIComponent`
 * lanza con un `%` suelto, y el hash lo puede escribir cualquiera a mano o
 * llegar de un enlace roto: sin recogerlo, una dirección mal tecleada tumbaría
 * `enrutar()` y dejaría la aplicación en blanco, en vez de decir con todas las
 * letras que esa carpeta no existe. */
export function rutaDecodificada(cod) {
  if (!cod) return '';
  try { return decodeURIComponent(cod); } catch { return cod; }
}

// ------------------------------------------------------------- lógica pura

/* Qué enlace le toca al Explorador en el menú de la izquierda. Fuera de él
 * lleva a la última posición visitada —la raíz si no hay ninguna—, para volver
 * justo a donde se estaba; dentro lleva a la raíz, que es el camino corto para
 * subir del todo. Pura y sin `document` a propósito: el hash actual y el
 * recordado bastan, y así se prueba igual que el resto del árbol. */
export function hrefDelMenu(hashActual, recordado) {
  const base = (hashActual || '').slice(2).split('/')[0];
  return base === 'explorador' ? href('#/explorador') : href(recordado || '#/explorador');
}

function directorioDe(ruta) {
  // Sin padre (una raíz o un nombre suelto) se devuelve tal cual.
  return padreDe(ruta) || ruta;
}

function nombreArchivo(ruta) {
  return baseDe(ruta) || ruta;
}

// La raíz de `section.locations` bajo la que cae un fichero, o null si no casa
// con ninguna. Misma idea que `folderOf` de store.js, pero devolviendo la raíz
// entera en vez de solo el primer tramo de debajo.
function raizDe(archivo, locations) {
  for (const loc of locations) {
    if (archivo === loc || dentroDe(archivo, loc)) return loc;
  }
  return null;
}

function nuevoNodo(ruta, abs, nombre, padre) {
  return { ruta, abs, nombre, padre, carpetas: new Map(), pistas: [], nTotal: 0 };
}

/* Con una sola raíz —el caso real de esta biblioteca, 1 location— el árbol
 * cuelga directamente de ella: los nombres de primer nivel son ya carpetas de
 * verdad («ROCK», «JAZZ»…) y sus `ruta` no llevan nada delante.
 *
 * Con varias, colgar todas del mismo nivel las haría pisarse si dos comparten
 * un nombre de carpeta —dos «Compilations», por ejemplo—, así que cada raíz se
 * cuelga de un nodo sintético propio, etiquetado con el último tramo de su
 * ruta absoluta («MUSICA»). Si dos raíces distintas compartieran ESE
 * mismo último tramo, la etiqueta corta volvería a pisarse entre ellas, así
 * que en ese caso —solo en ese— se usa la ruta absoluta completa como
 * etiqueta de TODAS las raíces, no solo de las que chocan: mezclar el criterio
 * dentro del mismo árbol confundiría más de lo que aclara. */
function etiquetasDeRaices(locations) {
  const base = locations.map((l) => baseDe(l));
  const choque = base.some((b, i) => base.indexOf(b) !== i);
  return new Map(locations.map((l, i) => [l, choque ? l : base[i]]));
}

/* Construye el árbol entero en una pasada sobre las pistas. Es lo mismo que
 * hace `buildAlbums`/`buildArtists` en store.js con los álbumes y los
 * artistas: una sola vuelta a las ~36.000 pistas, todo en memoria.
 *
 * Devuelve `{ raiz, nodos }`. `nodos` es un mapa ruta → nodo (la ruta YA sin el
 * prefijo de la raíz, lista para enseñarse y para ir en el hash) que sirve
 * para resolver `#/explorador/<ruta>` en O(1) sin recorrer el árbol cada vez
 * que se pinta una página. La raíz vive en `nodos.get('')`.
 *
 * Cada nodo lleva además `abs`, la ruta ABSOLUTA de esa carpeta en el disco.
 * No se enseña nunca —para eso está `ruta`, la relativa— pero hace falta para
 * saber si una carpeta ES un álbum: `album.f` (calculado en `buildAlbums`) es
 * también una ruta absoluta, y comparar las dos es más simple y más fiel que
 * reconstruir un absoluto a partir del relativo. */
export function construirArbol(tracks, locations = []) {
  const multi = locations.length > 1;
  const etiquetas = multi ? etiquetasDeRaices(locations) : null;

  const raiz = nuevoNodo('', locations.length === 1 ? locations[0] : null, '', null);
  const nodos = new Map([['', raiz]]);
  const porAbs = new Map();       // memo de construcción: abs -> nodo, no se expone
  const huerfanas = [];

  function nodoDeRaiz(loc) {
    let n = porAbs.get(loc);
    if (n) return n;
    const nombre = etiquetas.get(loc);
    n = nuevoNodo(nombre, loc, nombre, raiz);
    porAbs.set(loc, n);
    nodos.set(nombre, n);
    raiz.carpetas.set(nombre, n);
    return n;
  }

  function nodoDeCarpeta(dirAbs, loc) {
    if (dirAbs === loc) return multi ? nodoDeRaiz(loc) : raiz;
    const existe = porAbs.get(dirAbs);
    if (existe) return existe;
    const padreAbs = directorioDe(dirAbs);
    const padre = nodoDeCarpeta(padreAbs, loc);
    const nombre = dirAbs.slice(padreAbs.length + 1);
    const ruta = padre.ruta ? `${padre.ruta}/${nombre}` : nombre;
    const n = nuevoNodo(ruta, dirAbs, nombre, padre);
    porAbs.set(dirAbs, n);
    nodos.set(ruta, n);
    padre.carpetas.set(nombre, n);
    return n;
  }

  for (const t of tracks) {
    const f = t.f;
    const loc = f ? raizDe(f, locations) : null;
    if (!loc) { huerfanas.push(t); continue; }
    const dir = directorioDe(f);
    const nodo = nodoDeCarpeta(dir, loc);
    nodo.pistas.push(t);
  }

  if (huerfanas.length) {
    const etiqueta = texto('explorador.fueraDeLaBiblioteca');
    const n = nuevoNodo(SIN_RAIZ, null, etiqueta, raiz);
    n.pistas = huerfanas;
    nodos.set(SIN_RAIZ, n);
    raiz.carpetas.set(etiqueta, n);
  }

  // Total recursivo (pistas propias + las de cada subcarpeta), de las hojas
  // hacia la raíz: cada nodo solo conoce a sus hijos directos, así que sumar
  // de una vez al terminar es más barato que recorrer hacia abajo en cada
  // pintado, que es justo lo que se quiere evitar al cachear el árbol entero.
  (function total(n) {
    let suma = n.pistas.length;
    for (const h of n.carpetas.values()) suma += total(h);
    n.nTotal = suma;
    return suma;
  })(raiz);

  return { raiz, nodos };
}

// Subcarpetas de un nodo, en orden natural (el `collator` de store.js: «2»
// antes que «10», que es como se espera ver un disco por su carpeta).
export function ordenarCarpetas(nodo) {
  return [...nodo.carpetas.values()].sort((a, b) => collator.compare(a.nombre, b.nombre));
}

/* Todo lo que cuelga de una carpeta: primero LO DE AQUÍ y después lo de
 * dentro, recursivamente. Las pistas sueltas se ordenan por nombre de fichero,
 * que en un disco normal ya es el orden de pista («01 - …», «02 - …») gracias
 * al mismo `collator` numérico.
 *
 * Lo de aquí primero, aunque la vista pinte las subcarpetas arriba y las
 * pistas sueltas debajo, y la diferencia no es un descuido: al pulsar la
 * primera canción suelta de una carpeta mixta, con las subcarpetas por delante
 * quedaban miles de pistas ANTES de ella y casi nada detrás, o sea que darle a
 * una canción dejaba la cola prácticamente vacía. Lo que uno espera al pulsar
 * algo en una carpeta es que siga sonando lo que hay ahí, y después lo que
 * cuelga. Qué suena no cambia —es el mismo conjunto que se ve—; cambia el
 * orden, que es lo que hace utilizable el caso mixto. */
export function pistasDeCarpeta(nodo) {
  const out = [...nodo.pistas]
    .sort((a, b) => collator.compare(nombreArchivo(a.f || ''), nombreArchivo(b.f || '')));
  for (const h of ordenarCarpetas(nodo)) out.push(...pistasDeCarpeta(h));
  return out;
}

/* Las de cinco estrellas de una carpeta y de lo que cuelga de ella. El corte es
 * el mismo que usan `favoritos.js` (su constante `NOTA_FAV`) y `store.js`, y
 * por la misma razón se repite aquí el número en vez de importarlo: la
 * importación al revés sería un ciclo.
 *
 * El orden es el de `pistasDeCarpeta` —el mismo en que suenan al pulsar el play
 * de la carpeta, de forma que pulsar una fila de la lista (`sonarDesdeFila`, en
 * main.js) deja sonando exactamente lo que se ve—, pero el recorrido se repite
 * aquí en lugar de filtrar lo que devuelve aquélla: así se ordenan las pocas
 * pistas puntuadas y no las 36.000 de la biblioteca, que es lo que costaría en
 * la raíz del Explorador, donde esto se calcula en cada pintado. */
function pistasFavoritasDe(nodo) {
  const out = nodo.pistas.filter(t => (t.r || 0) >= 10)
    .sort((a, b) => collator.compare(nombreArchivo(a.f || ''), nombreArchivo(b.f || '')));
  for (const h of ordenarCarpetas(nodo)) out.push(...pistasFavoritasDe(h));
  return out;
}

// -------------------------------------------------------- caché del árbol

/* El árbol se construye una vez y se guarda: sobre 36.000 pistas la pasada
 * completa no es gratis, y repetirla en cada pintado —cada vez que se sube o
 * se baja un nivel— sería tirar trabajo.
 *
 * La invalidación cuelga de la propia referencia de `state.tracks`, sin tocar
 * store.js ni suscribirse a ningún evento: tanto `setIndex` (reindexar, o
 * cambiar de sección) como `resetForSection` (el paso previo, al cambiar de
 * sección) le asignan a `state.tracks` un array NUEVO cada vez, nunca mutan el
 * de antes. Comparar la referencia es entonces suficiente para saber si el
 * árbol cacheado sigue siendo el de la biblioteca actual, y es automático:
 * nadie tiene que acordarse de invalidar nada a mano cuando cambie el índice. */
let cache = null;

function datosArbol() {
  if (!cache || cache.tracksRef !== state.tracks) {
    const locations = (state.indexMeta && state.indexMeta.section && state.indexMeta.section.locations) || [];
    const { raiz, nodos } = construirArbol(state.tracks, locations);
    cache = { tracksRef: state.tracks, raiz, nodos };
  }
  return cache;
}

// El nodo de una ruta ya decodificada, o la raíz si viene vacía.
function nodoDe(ruta) {
  const { raiz, nodos } = datosArbol();
  return ruta ? (nodos.get(ruta) || null) : raiz;
}

/* Los álbumes de la biblioteca, indexados por su carpeta ABSOLUTA (`album.f`,
 * calculado en `buildAlbums` de store.js). No se cachea aparte del árbol: son
 * a lo sumo unos 2.500, recorrerlos una vez por pintado es barato, y así no
 * hace falta una segunda invalidación que vigilar — la del árbol ya basta
 * para lo que de verdad cuesta (las 36.000 pistas). */
export function albumesPorCarpeta() {
  const m = new Map();
  for (const a of state.albums) if (a.f) m.set(a.f, a);
  return m;
}

/* Las carpetas raíz de la biblioteca (rutas absolutas), tal como las da el
 * índice; vacío si aún no ha llegado. */
export function raicesBiblioteca() {
  return (state.indexMeta && state.indexMeta.section && state.indexMeta.section.locations) || [];
}

/* El hash del Explorador para la carpeta con esa ruta absoluta, o null si el
 * árbol no la conoce (vacía, sin música o recién borrada). */
export function rutaExploradorDe(abs) {
  for (const nodo of datosArbol().nodos.values()) {
    if (nodo.abs === abs) return '#/explorador/' + encodeURIComponent(nodo.ruta);
  }
  return null;
}

/* La carpeta ABSOLUTA que enseña una ruta codificada del Explorador, o null si
 * el árbol no la conoce. La usa el enrutado para no abrir la carpeta de un disco
 * que se está borrando. */
export function absDeRuta(rutaCod) {
  const nodo = nodoDe(rutaDecodificada(rutaCod));
  return (nodo && nodo.abs) || null;
}

function nombreBiblioteca() {
  return (state.indexMeta && state.indexMeta.section && state.indexMeta.section.title) || texto('vista.biblioteca');
}

// -------------------------------------------------------------------- vista

// Migas de pan: de la raíz al nodo actual, cada tramo pulsable menos el
// último. En la raíz, el nombre de la biblioteca — no hay ruta que enseñar.
function migasHtml(nodo) {
  const cadena = [];
  for (let n = nodo; n; n = n.padre) cadena.unshift(n);
  return `<nav class="migas">${cadena.map((n, i) => {
    const esUltimo = i === cadena.length - 1;
    const nombre = esc(i === 0 ? nombreBiblioteca() : n.nombre);
    const previo = i > 0 ? `<span class="miga-sep">${I.chevR}</span>` : '';
    const carpeta = n.abs ? ` data-carpeta="${esc(n.abs)}"` : '';
    if (esUltimo) return `${previo}<span class="miga actual"${carpeta}>${nombre}</span>`;
    const destino = href(`#/explorador${n.ruta ? '/' + encodeURIComponent(n.ruta) : ''}`);
    return `${previo}<a class="miga" href="${destino}"${carpeta}>${nombre}</a>`;
  }).join('')}</nav>`;
}

/* La tarjeta de una subcarpeta. Si su ruta absoluta coincide con la de un
 * álbum de la biblioteca, ES ese álbum: se pinta con `tarjetaAlbum` tal cual
 * —misma carátula, mismo enlace a su ficha— en vez de un icono de carpeta
 * genérico. Es lo que hace de esta vista el sitio donde se ven los discos mal
 * etiquetados: si esperabas ver aquí la carátula de un disco y sale una
 * carpeta pelada, esa carpeta no está bien reconocida como álbum.
 *
 * PERO solo si en esa carpeta no hay NADA MÁS que ese álbum: la tarjeta de
 * álbum lleva a `#/album/<clave>` y no a la carpeta, así que sustituirla a
 * ciegas escondía para siempre lo que hubiera dentro y no fuera del disco
 * —un `CD2`, una carpeta `Scans`, un fichero de otro álbum traspapelado—, sin
 * ninguna otra manera de llegar hasta ahí. Y esconder justo eso, en la vista
 * que existe para enseñar cómo está guardada la biblioteca de verdad, es lo
 * contrario de para lo que se hizo: un disco doble guardado como `CD1`/`CD2`
 * se queda con `album.f` apuntando a `CD1`, que es el caso más común de todos. */
/* Hasta cuatro carátulas de lo que cuelga de una carpeta, para componer su
 * cartel. Se reparten: UNA POR SUBCARPETA, en orden, y solo si no llegan a
 * cuatro se completa con las pistas sueltas de la propia carpeta. Cuatro discos
 * del mismo grupo no cuentan qué hay dentro; uno de cada sí.
 *
 * Memoizado en el propio nodo porque el árbol ya se cachea entero en
 * `datosArbol()` y hay carpetas con 638 subcarpetas: recorrerlas otra vez en
 * cada repintado de la retícula se nota al desplazar. */
export function mosaicoDe(nodo) {
  if (nodo._mosaico) return nodo._mosaico;
  const albumes = albumesPorCarpeta();
  const portadas = [];

  const laDe = (n) => {
    const al = n.abs && albumes.get(n.abs);
    if (al && al.th) return al.th;
    const conArte = n.pistas.find(t => t.th);
    return conArte ? conArte.th : '';
  };

  for (const hija of ordenarCarpetas(nodo)) {
    if (portadas.length >= 4) break;
    // Una carpeta intermedia puede no tener carátula propia: se baja a por la
    // primera de las suyas, que sigue siendo «una de esta rama».
    const th = laDe(hija) || primeraCaratula(hija, albumes);
    if (th && !portadas.includes(th)) portadas.push(th);
  }
  for (const t of nodo.pistas) {
    if (portadas.length >= 4) break;
    if (t.th && !portadas.includes(t.th)) portadas.push(t.th);
  }

  nodo._mosaico = portadas;
  return portadas;
}

// La primera carátula que aparezca bajando por una rama, en profundidad.
function primeraCaratula(nodo, albumes) {
  const al = nodo.abs && albumes.get(nodo.abs);
  if (al && al.th) return al.th;
  const conArte = nodo.pistas.find(t => t.th);
  if (conArte) return conArte.th;
  for (const hija of ordenarCarpetas(nodo)) {
    const th = primeraCaratula(hija, albumes);
    if (th) return th;
  }
  return '';
}

export function tarjetaCarpeta(nodo, albumes = albumesPorCarpeta()) {
  const al = nodo.abs && albumes.get(nodo.abs);
  const soloEseAlbum = al && !nodo.carpetas.size && nodo.pistas.every(t => t.bk === al.k);
  const mas = edicionActiva() && nodo.abs ? htmlTarjetaMas('carpeta:' + nodo.abs, nodo.nombre) : '';
  // Aquí el disco es también su carpeta: su «⋯» es el de carpeta (renombrar, mover…).
  if (soloEseAlbum) return tarjetaAlbum(al, { carpeta: nodo.abs, mas });
  const sub = nodo.carpetas.size;
  const partes = [`${fmtNum(nodo.nTotal)} ${plural('vista.pistas', nodo.nTotal)}`];
  if (sub) partes.push(`${fmtNum(sub)} ${plural('explorador.carpetas', sub)}`);
  const destino = href(`#/explorador/${encodeURIComponent(nodo.ruta)}`);
  const play = `${ORIGEN_PFX}${encodeURIComponent(nodo.ruta)}`;
  const carpeta = nodo.abs || '';

  /* Si la carpeta es la de un álbum pero guarda algo más, se queda con la
   * CARÁTULA del álbum —que es la señal útil de un vistazo— y con el enlace
   * a la CARPETA, que es lo único que deja seguir bajando. */
  if (al && al.th) {
    return tarjeta({
      href: destino, img: al.th, tam: 300, icono: I.carpeta,
      titulo: nodo.nombre, sub: partes.join(' · '), play, mas, carpeta,
    });
  }

  /* Y si no hay álbum propio, el cartel: cuatro carátulas de dentro, o una a
   * tamaño completo si no llegan a cuatro. El nombre va DENTRO del cuadro y no
   * debajo porque, con mosaico, el cuadro ya no es una carátula: es un cartel,
   * y sin el nombre encima no se sabría de qué carpeta es. Sin ninguna
   * carátula, el icono de carpeta de siempre. */
  const portadas = mosaicoDe(nodo);
  if (!portadas.length) {
    return tarjeta({
      href: destino, img: '', tam: 300, icono: I.carpeta,
      titulo: nodo.nombre, sub: partes.join(' · '), play, mas, carpeta,
    });
  }
  const cuantas = portadas.length >= 4 ? 4 : 1;
  const cuadro = `<div class="carpeta-mosaico${cuantas === 1 ? ' una' : ''}">
      ${portadas.slice(0, cuantas).map(th => arte(th, cuantas === 1 ? 300 : 160, '', '')).join('')}
      <span class="carpeta-velo"></span>
      <span class="carpeta-nombre">${esc(nodo.nombre)}</span>
    </div>`;
  const datoCarpeta = carpeta ? ` data-carpeta="${esc(carpeta)}"` : '';
  return `<a class="tarjeta" href="${destino}"${datoCarpeta}>
    <div class="tarjeta-arte">${cuadro}
      <button class="tarjeta-play" data-play="${play}" title="${texto('vista.reproducir')}">${I.play}</button>
      ${mas}
    </div>
    <div class="tarjeta-t">${esc(nodo.nombre)}</div>
    <div class="tarjeta-s">${esc(partes.join(' · '))}</div>
  </a>`;
}

// Las subcarpetas de la ruta codificada que viaja en el hash, ya ordenadas.
// La usa `cargarMasSiHaceFalta` de main.js para pintar por tandas cuando hay
// muchas —ver el porqué del número 60 y de por qué hace falta, más abajo.
export function subcarpetasCodificadas(rutaCod) {
  const nodo = nodoDe(rutaDecodificada(rutaCod));
  return nodo ? ordenarCarpetas(nodo) : [];
}

/* El botón «Favoritos» de una carpeta y el bloque de su lista, aparte y
 * exportados para que `vistaExplorador` y el repintado en vivo de main.js
 * —`seguirFavoritasDeCarpeta`— usen EXACTAMENTE el mismo HTML: el día que uno
 * cambie de forma el otro no puede quedarse atrás.
 *
 * La lista nace plegada con `hidden` —quien la despliega es el clic, y el
 * repintado en vivo conserva ese estado— y sus filas llevan `ctxFav`, el mismo
 * contexto que resuelve `pistasFavoritasDeOrigen` al reproducir. Sin ninguna
 * favorita no hay ni botón ni lista: la cadena vacía. */
export function htmlFavoritasDeCarpeta(favoritas, ctxFav) {
  if (!favoritas.length) return '';
  return `<div class="pistas pistas-favoritas" hidden style="--cols:${columnasPistas({ conAlbum: true })}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span><span>${texto('vista.album')}</span>${cabRepro()}<span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${favoritas.map((t, i) => filaPista(t, i, { conArte: true, conAlbum: true, ctx: ctxFav, num: i + 1 })).join('')}
    </div>`;
}

export function botonFavoritosDeCarpeta(favoritas) {
  if (!favoritas.length) return '';
  return `<button class="accion" data-favs title="${texto('explorador.favoritosTitulo')}">${I.estrella}<span>${texto('favoritos.tituloPagina')}</span></button>`;
}

/* La ficha de una carpeta: migas, qué se puede hacer con ella, sus
 * subcarpetas y sus pistas sueltas.
 *
 * Dos decisiones de tamaño, medidas contra el índice real de esta biblioteca
 * (35.964 pistas, una sola raíz) y no supuestas:
 *
 *  - Las SUBCARPETAS se pintan por tandas de 60, reutilizando el mismo
 *    `#rejilla-inf` + `cargarMasSiHaceFalta` que ya usan Álbumes y Artistas.
 *    Hace falta: la carpeta ELECTRONIC tiene 639 subcarpetas directas, más
 *    que de sobra para notar el coste de montarlas todas de golpe.
 *  - Las PISTAS SUELTAS de una carpeta se pintan enteras, sin lista virtual.
 *    La carpeta más poblada de la biblioteca —un archivo de directos metido
 *    entero en una sola carpeta— tiene 1.251 pistas: del mismo orden que las
 *    852 canciones que Favoritos ya pinta de una tacada en su capítulo «El
 *    diario completo» (bitácora, sección 7), y muy lejos de las 36.000 filas
 *    para las que existe `vtable.js`. No compensa la complejidad de
 *    virtualizar por un caso que ya se resuelve pintando sin más. */
/* El botón «Nueva carpeta» de la cabecera de una carpeta (edicion-grafico G.1). */
function botonNuevaCarpeta(abs) {
  const etiqueta = esc(texto('edicion.carpeta.nueva'));
  return `<button class="accion icono" data-nueva-carpeta="${esc(abs)}" aria-label="${etiqueta}" title="${etiqueta}">${I.carpetaMas}</button>`;
}

export function vistaExplorador(rutaCod) {
  const ruta = rutaDecodificada(rutaCod);
  const nodo = nodoDe(ruta);
  if (!nodo) return vistaNada(texto('explorador.carpetaNoExiste'));

  const { raiz } = datosArbol();
  const albumes = albumesPorCarpeta();
  const subcarpetas = ordenarCarpetas(nodo);
  const sueltas = [...nodo.pistas]
    .sort((a, b) => collator.compare(nombreArchivo(a.f || ''), nombreArchivo(b.f || '')));
  const ctx = `${ORIGEN_PFX}${encodeURIComponent(nodo.ruta)}`;
  const ctxFav = ctxFavDeRuta(rutaCod);
  const titulo = nodo === raiz ? texto('explorador.tituloPagina') : nodo.nombre;
  const datoPadre = edicionActiva() && nodo.abs ? ` data-carpeta-padre="${esc(nodo.abs)}"` : '';

  /* Las favoritas se sacan siempre, aunque el botón solo salga si hay alguna:
   * una carpeta sin canciones de cinco estrellas no enseña acción ninguna. El
   * botón y su lista salen de las mismas piezas que usa main.js para
   * mantenerlos vivos —`botonFavoritosDeCarpeta` y `htmlFavoritasDeCarpeta`—,
   * así que puntuar una estrella con la carpeta abierta mete o saca la fila al
   * momento, o hace nacer y morir el botón, sin repintar la vista entera: la
   * lista es de cuando se pintó solo hasta que la cambia `seguirFavoritasDeCarpeta`.
   * Compartir el HTML es lo que impide que las dos versiones se separen. */
  const favoritas = pistasFavoritasDe(nodo);

  const meta = [
    `<span class="num">${fmtNum(nodo.nTotal)}</span> ${plural('vista.pistas', nodo.nTotal)}`,
    subcarpetas.length ? `<span class="num">${fmtNum(subcarpetas.length)}</span> ${plural('explorador.carpetas', subcarpetas.length)}` : '',
  ].filter(Boolean).join(sep);

  return `
    <div class="hero" style="padding:30px 0 14px">
      <div class="hero-txt">
        ${migasHtml(nodo)}
        <h1 class="hero-h1">${esc(titulo)}</h1>
        <div class="hero-meta">${meta}</div>
      </div>
    </div>
    ${(nodo.nTotal || (edicionActiva() && nodo.abs)) ? `<div class="acciones">
      ${nodo.nTotal ? `<button class="play-grande" data-play="${ctx}" title="${texto('vista.reproducir')}">${I.play}</button>
      ${botonFavoritosDeCarpeta(favoritas)}
      <button class="accion" data-shuffle="${ctx}" title="${texto('atajo.aleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-luego="${ctx}" title="${texto('vista.sonarContinuacion')}">${I.sonarLuego}</button>
      <button class="accion icono" data-cola="${ctx}" title="${texto('vista.anadirCola')}">${I.cola}</button>` : ''}
      ${edicionActiva() && nodo.abs ? botonNuevaCarpeta(nodo.abs) : ''}
    </div>` : ''}
    ${htmlFavoritasDeCarpeta(favoritas, ctxFav)}
    ${subcarpetas.length ? (sueltas.length
      /* Con pistas sueltas DEBAJO, las subcarpetas se pintan todas de una vez.
       * Pintarlas por tandas metería tarjetas nuevas ENCIMA de la lista de
       * pistas cada vez que se baja a leerla, empujándola hacia abajo una y
       * otra vez mientras se intenta mirar. Y las dos cosas no se dan juntas en
       * la práctica: la carpeta con más subcarpetas (639) no tiene ni una pista
       * suelta, y las carpetas de disco, que sí las tienen, no llegan a diez
       * subcarpetas. */
      ? `<div class="rejilla"${datoPadre}>${subcarpetas.map((n) => tarjetaCarpeta(n, albumes)).join('')}</div>`
      : `<div class="rejilla" id="rejilla-inf"${datoPadre} data-total="${subcarpetas.length}">
      ${subcarpetas.slice(0, 60).map((n) => tarjetaCarpeta(n, albumes)).join('')}
    </div>`) : ''}
    ${sueltas.length ? `<div class="pistas" style="--cols:${columnasPistas({ conAlbum: true })};margin-top:${subcarpetas.length ? '30px' : '4px'}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span><span>${texto('vista.album')}</span>${cabRepro()}<span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${sueltas.map((t, i) => filaPista(t, i, { conArte: true, conAlbum: true, ctx, num: i + 1 })).join('')}
    </div>` : ''}
    ${(!subcarpetas.length && !sueltas.length) ? vistaNada(texto('explorador.carpetaVacia')) : ''}
  `;
}

/* Las favoritas de una carpeta del hash resueltas a pistas enteras: es lo que
 * compara el repintado en vivo (`seguirFavoritasDeCarpeta`, en main.js) contra
 * lo que hay pintado. `rutaCod` es la ruta codificada tal como viaja en
 * `#/explorador/<rutaCod>`, la misma que recibe `pistasFavoritasDeOrigen`; una
 * ruta que no existe no revienta, no hay carpeta y la lista sale vacía. */
export function favoritasDeRuta(rutaCod) {
  const nodo = nodoDe(rutaDecodificada(rutaCod));
  return nodo ? pistasFavoritasDe(nodo) : [];
}

/* El puente con el motor de audio, hermano de `pistasDeFav` en favoritos.js:
 * la misma lista que se ve es la que suena. `rutaCod` llega tal como viaja en
 * `data-play`/`data-cola`/etc. (el trozo de después de `explorador:`), así que
 * el decodificado es cosa de aquí, no de quien llama. */
export function pistasDeOrigen(rutaCod) {
  const ruta = rutaDecodificada(rutaCod);
  const nodo = nodoDe(ruta);
  if (!nodo) return { pistas: [], titulo: '' };
  const { raiz } = datosArbol();
  return { pistas: pistasDeCarpeta(nodo), titulo: nodo === raiz ? nombreBiblioteca() : nodo.nombre };
}

/* Hermana de `pistasDeOrigen`, pero con solo las de cinco estrellas. El título
 * lo dice para que el reproductor y la cola sepan qué se está oyendo: «Favoritas
 * de <carpeta>», con el nombre de la biblioteca en la raíz, igual que allí. */
export function pistasFavoritasDeOrigen(rutaCod) {
  const ruta = rutaDecodificada(rutaCod);
  const nodo = nodoDe(ruta);
  if (!nodo) return { pistas: [], titulo: '' };
  const { raiz } = datosArbol();
  const nombre = nodo === raiz ? nombreBiblioteca() : nodo.nombre;
  return { pistas: pistasFavoritasDe(nodo), titulo: texto('explorador.favoritasDe', { nombre }) };
}
