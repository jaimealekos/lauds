/* Las páginas. Todas devuelven HTML de una tacada y se enganchan los eventos
 * por delegación desde main.js: con 36.000 pistas ya en memoria no hace falta
 * ni framework ni peticiones, así que pintar una página es construir una
 * cadena de texto y soltarla. Es lo que hace que cambiar de vista no tenga
 * espera perceptible.
 *
 * Las listas largas (un álbum de 30 pistas, una playlist de 300) se pintan
 * enteras: el DOM aguanta de sobra ese tamaño y virtualizarlas complicaría el
 * arrastre y el teclado sin ganar nada. Donde sí hay miles de elementos —los
 * 2.500 álbumes, los 620 artistas— se pinta por tandas al hacer scroll.
 */

import { state, artistLabel, albumsOf, tracksOf, topTracksOf, favTracksOf, coloresDe, collator,
         artistasConFavoritas, formatoDetalle, bitrateOf, compararPorAnio } from './store.js';
import { imgUrl, api } from './api.js';
import { I } from './icons.js';
import { esc, fmtDur, fmtDurLong, fmtNum, fmtFechaCorta, fmtDesde, norm } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { paletaDe, bandaDePlaca } from './color.js';
import { elFondoDelArmario } from './olvido.js';
import { player, actual } from './engine.js';
import { enlaceWikipedia } from './ui.js';
import { bloqueApunte } from './apuntes.js';
import { ajustesAhora } from './config.js';
import { ordenCompleto } from './inicio-orden.js';
import { htmlAccionesDisco, htmlTarjetaMas } from './edicion-utiles.js';
import { ocupado } from './edicion-operaciones.js';
import { marcadoMapa } from './mapa-vista.js';
import { botonDiscografia, botonAnadirArtista } from './soulseek-discografia.js';
import { colaboracionesDe } from './colaboraciones.js';

/* El módulo Edición, encendido en los ajustes. */
const edicionActiva = () => !!(ajustesAhora() && ajustesAhora().edicionActivo);

/* El módulo Soulseek, encendido en los ajustes. */
const soulseekActivo = () => !!(ajustesAhora() && ajustesAhora().soulseekActivo);

export { laudstatsDisponible } from './store.js';

/* Las capacidades las decide el servidor (`state.meta.capacidades`). Por
 * defecto todo está disponible: un servidor viejo no manda el bloque. */
export function fechasAltaDisponibles(meta) {
  return !(meta && meta.capacidades && meta.capacidades.fechasAlta === false);
}

// ---------------------------------------------------------------- utilidades

/* El `onload` inline se quitó: la miniatura nace a opacity:0 y solo la enciende
 * la clase `ok`, y colgar eso de un atributo por imagen es tener el mecanismo
 * repetido en cada etiqueta que se escriba. Ahora revela un escuchador delegado
 * en #vista-in, montado una sola vez en montarEventos() de main.js —ver ahí el
 * porqué del `capture:true`—, más un repaso tras pintar que marca como `ok` lo
 * que ya esté cargado y pide de verdad lo que se está viendo. */
export function arte(url, tam, clase = '', alt = '', icono = I.disco) {
  if (!url) return `<div class="vacia">${icono}</div>`;
  return `<img class="${clase}" loading="lazy" decoding="async" alt="${esc(alt)}"
    src="${imgUrl(url, tam)}">`;
}

/* `quitar` solo lo pasa la ficha de una colección, y solo para poner ahí el
 * botón: quién lo enseña y quién lo esconde es el modo borrado, en CSS. La
 * papelera se pinta SIEMPRE que se pida, aunque el modo esté apagado, porque
 * encenderlo tiene que ser instantáneo: repintar la retícula entera de 45
 * discos para revelar un botón sería una espera donde no la había.
 *
 * `album` es la clave del álbum que representa la tarjeta, y SOLO se pasa
 * cuando de verdad lo es -lo usan también artistas, playlists y colecciones,
 * que no tienen ninguno-. De aquí sale `data-album`, que es lo que arrastre.js
 * mira para reconocer la tarjeta como origen del arrastre hacia una colección,
 * y `draggable="false"`, que apaga el arrastre nativo del enlace -si no, el
 * navegador arma el suyo propio, con su propio fantasma, y pisa al nuestro-.
 * Antes lo ponía `tarjetaAlbum` a mano con un `datos` genérico, y la ficha de
 * una colección pintaba sus álbumes con esta misma función pero SIN pasarlo
 * -para poder colgarles la papelera del modo borrado-, así que esas tarjetas
 * se quedaban sin arrastre. Poniéndolo aquí, con un parámetro que dice lo que
 * es, los dos caminos lo llevan sin copiarlo en dos sitios. */
export function tarjeta({ href, img, tam, titulo, sub, artista, redonda, play, quitar, icono, album, placa, estado, mas, carpeta }) {
  const datos = (album != null ? ` data-album="${album}" draggable="false"` : '')
    + (carpeta ? ` data-carpeta="${esc(carpeta)}"` : '');
  /* Sin imagen hay dos respaldos, y en este orden: la placa de dos tintas, si
   * quien llama la ha compuesto, y el icono gris de siempre. La placa no es
   * siempre mejor -en una carpeta vacía no dice nada-, por eso se pide y no se
   * pone sola. */
  const cuadro = (!img && placa) ? placaHtml({ ...placa, redonda }) : arte(img, tam, '', titulo, icono);
  return `<a class="tarjeta${redonda ? ' redonda' : ''}" href="${href}"${datos}>
    <div class="tarjeta-arte">${cuadro}
      ${play ? `<button class="tarjeta-play" data-play="${play}" title="${texto('vista.reproducir')}">${I.play}</button>` : ''}
      ${quitar ? `<button class="tarjeta-quitar" data-quitar="${quitar}" title="${texto('vista.quitarColeccion')}">${I.papelera}</button>` : ''}
      ${mas || ''}
    </div>
    <div class="tarjeta-t">${esc(titulo)}</div>
    ${artista ? lineaArtista(artista) : ''}
    ${sub ? `<div class="tarjeta-s">${esc(sub)}</div>` : ''}
    ${estado ? `<div class="tarjeta-estado">${esc(estado)}</div>` : ''}
  </a>`;
}

/* El artista de un disco, bajo el título de la tarjeta y llevando a su ficha.
 *
 * NO puede ser un `<a>`: la tarjeta entera ya es uno, y el navegador desanida
 * los enlaces anidados —parte el marcado y se lleva por delante el
 * `draggable="false"` y el `data-album` de los que cuelga el arrastre—. Va como
 * un `span` con `data-artista`, y de ahí lo recoge el clic delegado de main.js,
 * que además tiene que tragarse el clic para que no navegue TAMBIÉN al álbum.
 *
 * `role="link"` y `tabindex="0"` no son adorno: sin ellos un `span` no existe
 * para el teclado ni para un lector de pantalla, y esto es un enlace de verdad.
 * Enter lo atiende main.js, porque un `span` no convierte Enter en clic solo. */
function lineaArtista({ ak, nombre }) {
  if (!nombre) return '';
  const dentro = ak
    ? `<span role="link" tabindex="0" data-artista="${ak}">${esc(nombre)}</span>`
    : esc(nombre);
  return `<div class="tarjeta-a">${dentro}</div>`;
}

/* Una placa de dos tintas para lo que no tiene imagen: la inicial gigante
 * asomando por el margen, el nombre abajo y un pie. `colores` es la paleta de
 * `color.js`, y de ella salen el degradado y -esto es lo importante- la tinta,
 * que no se elige por gusto sino por contraste contra los DOS extremos.
 *
 * Los tres colores van en el atributo `style` sin escapar, y se puede: los
 * fabrica `bandaDePlaca` y siempre son '#rrggbb'. El dato que viene de fuera es
 * `bl`, y quien lo valida es `paletaDe`, que ante cualquier cosa rara devuelve
 * la penumbra neutra. */
export function placaHtml({ titulo, sub, colores, redonda }) {
  const { fondo, acento, tinta } = bandaDePlaca(colores || paletaDe(''));
  // Por caracteres y no por bytes: `charAt(0)` parte en dos una inicial que
  // sea un emoji o que esté fuera del plano básico.
  const inicial = [...(titulo || '').trim()][0] || '?';
  return `<div class="placa${redonda ? ' redonda' : ''}"
    style="--placa-fondo:${fondo};--placa-acento:${acento};--placa-tinta:${tinta}">
    <span class="ini" aria-hidden="true">${esc(inicial.toUpperCase())}</span>
    <span class="nom">${esc(titulo)}</span>
    ${sub ? `<span class="sub">${esc(sub)}</span>` : ''}
  </div>`;
}

/* El segundo parámetro viaja en un objeto, y no es capricho: `tarjetaAlbum` se
 * pasa como referencia a `.map()` en media docena de sitios, y `map` entrega el
 * ÍNDICE como segundo argumento. Con `estado` suelto ahí llegaría un número y
 * las tarjetas saldrían rotuladas «0», «1», «2»; desestructurar un número da
 * `undefined` y la tarjeta sale como siempre. El fallo no puede darse, en vez
 * de depender de que nadie olvide envolver una de las seis llamadas.
 *
 * `sinArtista` lo pide la discografía de un artista, y solo ella: ahí el nombre
 * se presupone y repetirlo veinte veces no dice nada nuevo. Como esa llamada va
 * por `.map()`, tiene que envolverse en una flecha para que el número del
 * índice no ocupe el sitio del objeto — y si algún día se olvida, lo que pasa
 * es que sale el artista de más, no que salga roto.
 *
 * Debajo del título van DOS líneas, nunca tres. El artista se ha bajado a la
 * suya para poder llevar enlace —juntos en un renglón («1992 · Aphex Twin») el
 * nombre no podía llevar a ninguna parte—, y en la segunda va el año… salvo
 * donde hay motivo, que es el fondo del armario: allí la línea en oro dice por
 * qué está ese disco ahí, que es el dato de esa estantería, y el año pasaría a
 * ser una cuarta línea bajo una carátula que a 112 px mide poco más de un dedo.
 * Así la tarjeta mide lo mismo en todas partes. */
export function tarjetaAlbum(a, { estado, sinArtista, carpeta, mas } = {}) {
  return tarjeta({
    mas: mas ?? (edicionActiva() ? htmlTarjetaMas('disco:' + a.k, a.t) : ''), carpeta,
    href: `#/album/${a.k}`, img: a.th, tam: 300, titulo: a.t,
    artista: sinArtista ? null : { ak: a.ak, nombre: artistLabel(a) },
    sub: (!estado && a.y) ? String(a.y) : '',
    play: `album:${a.k}`, album: a.k, estado,
  });
}

/* Los doce artistas sin retrato salían con un cuadro vacío. Ahora llevan placa,
 * teñida con sus propios colores si Plex se los calculó y, si no, con los del
 * primer disco suyo que los traiga: un artista sin retrato casi nunca tiene
 * `bl`, pero sus discos sí. */
export function tarjetaArtista(ar) {
  const sub = `${fmtNum(ar._na)} ${plural('vista.albumes', ar._na)}`;
  const nombre = ar.t || texto('vista.artistaDesconocido');
  return tarjeta({
    href: `#/artista/${ar.k}`, img: ar.th, tam: 300, titulo: nombre,
    sub, redonda: true, play: `artista:${ar.k}`,
    placa: { titulo: nombre, sub, colores: coloresDeArtista(ar) },
  });
}

function coloresDeArtista(ar) {
  if (ar.bl) return paletaDe(ar.bl);
  const conColor = albumsOf(ar.k).find(al => al.bl);
  return paletaDe(conColor ? conColor.bl : '');
}

export function tarjetaLista(p, tipo) {
  return tarjeta({
    href: `#/${tipo}/${p.key}`, img: p.thumb, tam: 300, titulo: p.title,
    sub: tipo === 'coleccion'
      ? `${fmtNum(p.leafCount)} ${plural('vista.albumes', p.leafCount)}`
      : `${fmtNum(p.leafCount)} ${plural('vista.pistas', p.leafCount)}`,
    play: `${tipo}:${p.key}`,
  });
}

// Cabecera común de las páginas con carátula grande.
function hero({ tipo, titulo, img, tam, redonda, meta, alt, v, subiendo, soltar, anadirCaratula }) {
  const largo = (titulo || '').length > 26;
  const clase = 'hero-arte' + (redonda ? ' redonda' : '') + (subiendo ? ' subiendo' : '');
  const arte = (img || subiendo)
    ? `<img class="${clase}" src="${subiendo || imgUrl(img, tam, tam, v)}" alt="${esc(alt || titulo)}">`
    : anadirCaratula
      /* Disco sin carátula y Edición activa: el hueco abre «Cambiar carátula»
       * (tarea 103); lo atiende `edicion-acciones.js`. */
      ? `<button type="button" class="hero-arte-caja hero-arte-anadir" data-caratula-album="${esc(anadirCaratula)}" aria-label="${texto('edicion.accion.anadirCaratula')}" title="${texto('edicion.accion.anadirCaratula')}">${I.disco}</button>`
      : `<div class="hero-arte-caja${redonda ? ' redonda' : ''}">${I.disco}</div>`;
  /* En una playlist la carátula es zona de soltar de ficheros (tarea 43): se
   * envuelve para poder pintar el velo del aviso encima. Una colección no la
   * suelta aquí, así que va sin envoltura. */
  const portada = soltar
    ? `<span class="hero-arte-soltar">${arte}<span class="hero-arte-velo" aria-hidden="true">${I.subir}<span>${texto('vista.soltarCaratula')}</span></span></span>`
    : arte;
  return `<div class="hero">
    ${portada}
    <div class="hero-txt">
      <div class="hero-tipo"><span class="rotulo">${esc(tipo)}</span></div>
      <h1 class="hero-h1${largo ? ' largo' : ''}">${esc(titulo)}</h1>
      <div class="hero-meta">${meta}</div>
    </div>
  </div>`;
}

const sep = '<span class="punto"></span>';

/* Fila de pista. `cols` define la retícula; se pasa desde cada vista para que
 * un álbum (sin columna de álbum) y una playlist (con ella) encajen igual.
 *
 * `.pista-nota` sale VACÍA, con la nota en una variable de CSS: en reposo la
 * marca la pinta la máscara del propio hueco, y las cinco estrellas de verdad
 * las monta main.js solo en la fila señalada. Cinco botones por renglón serían
 * 2 KB por fila, que en una lista de 852 son 1,7 MB de HTML. */
export function filaPista(t, i, { conArte, conAlbum, conFecha, fecha, conRepro = mostrarRepro(), subAlbum, ctx, num } = {}) {
  const suena = actual() && actual().k === t.k;
  /* Con carátula el play se enciende DENTRO de ella y el número se queda a la
   * vista; sin carátula —la ficha de álbum, donde la portada ya preside la
   * página— no hay dónde ponerlo y sigue tapando el número, como antes. */
  const clases = 'pista' + (conArte ? ' con-arte' : '')
    + (suena ? ' suena' : '') + (suena && !player.sonando ? ' pausada' : '');
  return `<div class="${clases}" data-pista="${t.k}" data-i="${i}" data-ctx="${ctx || ''}">
    <div class="pista-n">
      <span class="n">${num != null ? num : i + 1}</span>
      <span class="barras"><i></i><i></i><i></i></span>
      <span class="go">${I.play}</span>
    </div>
    <div class="pista-obra">
      ${conArte ? `<span class="pista-arte">
          ${t.th
            ? `<img class="pista-mini" loading="lazy" decoding="async" alt=""
                src="${imgUrl(t.th, 80)}">`
            /* Sin carátula, `imgUrl` devolvería '' y un src="" pide la propia
             * página como si fuera una imagen: se queda rota para siempre. El
             * mismo relleno que ya usa `arte()` en toda la casa, pero en
             * `<span>`: esto va dentro de otro `<span>` y un `<div>` ahí es
             * HTML inválido —contenido de flujo dentro de contenido de frase—.
             * Los navegadores no lo reparentan y se ve igual, pero el CSS ya lo
             * pone en `display:flex`, así que no cuesta nada tenerlo bien. */
            : `<span class="vacia">${I.disco}</span>`}
          <span class="go">${I.play}</span>
        </span>` : ''}
      <div class="pista-txt">
        <div class="pista-tl"><div class="pista-t">${esc(t.t)}</div>${t.ap
          ? `<span class="pista-apunte" title="${esc(t.ap)}" aria-label="${texto('vista.tieneApunte')}">${I.lapiz}</span>`
          : ''}</div>
        <div class="pista-a">${subAlbum
          /* En la ficha del propio artista repetir su nombre no dice nada
           * nuevo: aquí ese hueco lo ocupa el álbum, que sí es dato y además
           * lleva a su ficha. En un recopilatorio el álbum sigue siendo el
           * de esta pista aunque `t.b` venga de otro intérprete real (`oa`);
           * ese nombre se pierde de esta línea, y queda dicho en el informe. */
          ? (t.bk ? `<a href="#/album/${t.bk}" draggable="false">${esc(t.b || artistLabel(t))}</a>` : esc(t.b || artistLabel(t)))
          : (t.ak ? `<a href="#/artista/${t.ak}" draggable="false">${esc(artistLabel(t))}</a>` : esc(artistLabel(t)))}</div>
      </div>
    </div>
    ${conAlbum ? `<div class="pista-al">${t.bk ? `<a href="#/album/${t.bk}" draggable="false">${esc(t.b)}</a>` : esc(t.b || '')}</div>` : ''}
    ${conFecha ? `<div class="pista-fecha num">${fmtFechaCorta(fecha)}</div>` : ''}
    ${conRepro ? `<div class="pista-repro num">${t.vc ? fmtNum(t.vc) : ''}</div>` : ''}
    <div class="pista-nota" style="--n:${Math.round((t.r || 0) / 2)}"></div>
    <div class="pista-d num">${fmtDur(t.d)}</div>
    <div class="pista-acc">
      <button data-mas="${t.k}" title="${texto('vista.masOpciones')}">${I.puntos}</button>
    </div>
  </div>`;
}

/* Las retículas de las listas de pistas. Están AQUÍ y exportadas —Favoritos
 * tenía su propia copia— porque una columna que se añade tiene que aparecer en
 * todas a la vez: con copias sueltas, la lista que se olvide desalinea la
 * cabecera de las celdas sin dar ningún error.
 *
 * `NOTA` es la columna de las estrellas. Mide lo que miden cinco a 16 px, ni
 * un píxel más: la nota es una marca al margen, no una columna de datos. */
const NOTA = '84px';
/* La fecha de incorporación mide lo que mide «12 mar 2025» en la tipografía
 * mono, más un respiro. Va donde la pone Spotify, entre el álbum y el final. */
const FECHA = '96px';
/* Las veces que se ha escuchado una pista: la llevan «Más escuchadas» del
 * artista y, con la opción de config activa, todas las tablas de pistas.
 * Son números pequeños —de una a tres cifras— así que con el ancho de la
 * columna de duración de sobra; no comparte esa constante porque una lleva
 * segundos y la otra un contador, y que cambie una no tiene por qué mover
 * la otra. */
const REPRO = '60px';

/* La opción «Mostrar reproducciones de cada pista» (config), apagada por
 * defecto: con ella toda tabla de pistas lleva la columna de reproducciones. */
const mostrarRepro = () => !!(ajustesAhora() && ajustesAhora().mostrarReproducciones);

/* La retícula de una tabla de pistas: con o sin álbum, con o sin fecha, y con
 * la columna de reproducciones —antes de la nota— si la opción está activa. */
export function columnasPistas({ conAlbum = false, conFecha = false } = {}) {
  return ['30px', conAlbum ? 'minmax(0,2.1fr) minmax(0,1.4fr)' : '1fr',
    conFecha ? FECHA : '', mostrarRepro() ? REPRO : '', NOTA, '62px', '40px']
    .filter(Boolean).join(' ');
}

/* La celda de cabecera de reproducciones, gemela de la de las filas: vacía
 * cuando la opción está apagada para que la cabecera no cambie de HTML. */
export function cabRepro() {
  return mostrarRepro() ? `<span class="cab-repro der">${texto('vista.oidas')}</span>` : '';
}

/* «Más escuchadas / Favoritas» del artista: sin columna de álbum —va como
 * subtítulo bajo el título, ver `filaPista({ subAlbum })`— pero con la de
 * reproducciones, que lleva siempre, con la opción o sin ella. */
export const COLS_TOP_ARTISTA = `30px 1fr ${REPRO} ${NOTA} 62px 40px`;

// ---------------------------------------------------------------------- home

/* La docena de referencia de cada estantería del Inicio: la que se ronda con
 * las filas completas y la que se queda si main.js no llega a medir cuántas
 * columnas ha creado de verdad el `auto-fill`. */
export const DISCOS_ESTANTE = 12;

/* Cuántos discos pinta cada estantería del Inicio con `columnas` columnas: el
 * múltiplo de columnas que ronda la docena, pero nunca por debajo de DOS filas.
 * Con 8 columnas salen 16, con 5 salen 10 y con 17 salen 34. La fila manda: no
 * hay tope que la parta —las carátulas van `loading="lazy"`— y una ventana
 * ancha crece en discos en vez de quedarse en una sola fila.
 *
 * El número no siempre sube al ensanchar: por debajo de siete columnas puede
 * bajar (4 → 12, 5 → 10), porque la docena no es múltiplo de cinco; las filas
 * salen completas igual. De siete en adelante —el caso real de una ventana de
 * ordenador— son siempre dos filas que crecen con el ancho.
 *
 * Es lógica pura, y por eso vive aquí y no junto a la medida del DOM que la
 * alimenta. */
export function discosPorEstante(columnas) {
  if (!columnas || columnas < 1) return DISCOS_ESTANTE;
  const filas = Math.max(2, Math.round(DISCOS_ESTANTE / columnas));
  return columnas * filas;
}

export function vistaInicio() {
  const hora = new Date().getHours();
  const saludo = hora < 6 ? texto('vista.saludoNoche') : hora < 13 ? texto('vista.saludoDia')
    : hora < 21 ? texto('vista.saludoTarde') : texto('vista.saludoNoche');
  const arrastrar = texto('inicio.arrastrar');
  const grupos = {
    podcasts: `<div id="pod-seguir-escuchando" class="grupo-inicio" data-grupo="podcasts"></div>`,
    recientes: `<div class="grupo-inicio" data-grupo="recientes">
      ${seccion(texto('vista.anadidoHacePoco'), '#/albumes',
        `<div class="rejilla" id="recientes" data-n="${DISCOS_ESTANTE}">${rejillaDeRecientes()}</div>`,
        '', arrastrar)}
    </div>`,
    radio: `<div id="radio-estante-hueco" class="grupo-inicio" data-grupo="radio"></div>`,
    armario: `<div class="grupo-inicio" data-grupo="armario">
      ${seccion(texto('vista.fondoArmario'), null,
        `<div class="rejilla" id="armario" data-n="${DISCOS_ESTANTE}">${rejillaDelArmario()}</div>`,
        `<button class="ver-todo" data-otra-tirada title="${texto('vista.otrosDiscosFondo')}">${texto('vista.otraTirada')}</button>`,
        arrastrar)}
    </div>`,
  };
  const orden = ordenCompleto(ajustesAhora()?.ordenInicio);

  return `
    <div class="hero" style="padding:44px 0 18px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${esc(state.indexMeta?.section?.title || texto('vista.biblioteca'))}</span></div>
        <h1 class="hero-h1">${saludo}</h1>
        <div class="hero-meta">
          <span class="num">${fmtNum(state.tracks.length)}</span> ${plural('vista.pistas', state.tracks.length)} ${sep}
          <span class="num">${fmtNum(state.albums.length)}</span> ${plural('vista.albumes', state.albums.length)} ${sep}
          <span class="num">${fmtNum(state.artists.length)}</span> ${plural('vista.artistas', state.artists.length)}
        </div>
      </div>
    </div>

    <div id="inicio-grupos">${orden.map((id) => grupos[id]).join('')}</div>
  `;
}

/* `accion` es HTML que se cuelga a la derecha de la cabecera, donde va el «Ver
 * todo». Los dos caben: el «Ver todo» empuja con `margin-left:auto` y lo que
 * venga detrás se le pone al lado. `tituloAyuda` va al `title` del h2. */
export function seccion(titulo, verTodo, cuerpo, accion = '', tituloAyuda = '') {
  return `<section class="seccion">
    <div class="seccion-cab">
      <h2 class="seccion-h2"${tituloAyuda ? ` title="${esc(tituloAyuda)}"` : ''}>${esc(titulo)}</h2>
      ${verTodo ? `<a class="ver-todo" href="${verTodo}">${texto('vista.verTodo')}</a>` : ''}
      ${accion}
    </div>
    ${cuerpo}
  </section>`;
}

/* La tirada que se está enseñando. En 0 manda la semilla del día, que es la
 * que hace que el Inicio sea el mismo toda la jornada; el botón de «Otra
 * tirada» la cambia por una cualquiera. NO se recuerda al recargar, y es a
 * propósito: la del día es el estado en reposo de esta estantería, y el botón
 * sirve para «enséñame otros AHORA», no para elegir otra portada fija. */
let semillaArmario = 0;

export function otraTiradaDelArmario() {
  semillaArmario = Math.floor(Math.random() * 1e9) + 1;
}

/* Las dos estanterías del Inicio devuelven SOLO las tarjetas, sin la sección:
 * así se repintan EN EL SITIO —al pedir «Otra tirada», y al cambiar el número
 * de columnas— sin volver a enrutar, que pasaría por la transición entre vistas
 * y mandaría el scroll arriba (sección 7 de la bitácora). */
export function rejillaDeRecientes(n = DISCOS_ESTANTE) {
  return [...state.albums].sort((a, b) => b.ad - a.ad).slice(0, n).map(tarjetaAlbum).join('');
}

export function rejillaDelArmario(n = DISCOS_ESTANTE) {
  return elFondoDelArmario(n, semillaArmario || undefined)
    .map(({ album, estado }) => tarjetaAlbum(album, { estado: rotuloDeOlvido(album, estado) }))
    .join('');
}

/* El motivo por el que ese disco está ahí, en una línea que cabe bajo la
 * carátula. Lo pone la vista y no `olvido.js`: el módulo dice QUÉ está
 * olvidado y desde cuándo, y cómo se cuenta es cosa de quien lo enseña. */
function rotuloDeOlvido(al, estado) {
  return estado === 'virgen'
    ? texto('vista.nuncaSono', { desde: fmtDesde(al.ad) })
    : texto('vista.callado', { desde: fmtDesde(al.lv) });
}

// ------------------------------------------------------------------ artistas

export function vistaArtistas(orden = 'az') {
  const lista = ordenarArtistas(orden);
  return `
    <div class="hero" style="padding:38px 0 14px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.biblioteca')}</span></div>
        <h1 class="hero-h1">${texto('vista.tituloArtistas')}</h1>
        <div class="hero-meta"><span class="num">${fmtNum(lista.length)}</span> ${texto('vista.enTotal')}</div>
      </div>
      ${soulseekActivo() ? botonAnadirArtista() : ''}
    </div>
    ${barraOrden(orden, [['az', texto('vista.ordenAZ')], ['pistas', texto('vista.ordenMasPistas')], ['albumes', texto('vista.ordenMasAlbumes')], ['nuevo', texto('vista.ordenNovedades')], ['fav', texto('vista.ordenConFavoritos')]])}
    <div class="rejilla ancha" id="rejilla-inf" data-total="${lista.length}">
      ${lista.slice(0, 60).map(tarjetaArtista).join('')}
    </div>`;
}

export function ordenarArtistas(orden) {
  const l = [...state.artists];
  if (orden === 'pistas') l.sort((a, b) => b._nt - a._nt);
  else if (orden === 'albumes') l.sort((a, b) => b._na - a._na || b._nt - a._nt);
  else if (orden === 'nuevo') l.sort((a, b) => b.ad - a.ad);
  else if (orden === 'fav') {
    const favs = artistasConFavoritas();
    return l.filter(a => favs.has(a.k)).sort((a, b) => collator.compare(a._st, b._st));
  }
  else l.sort((a, b) => collator.compare(a._st, b._st));
  return l;
}

// ------------------------------------------------------------------- álbumes

export function vistaAlbumes(orden = 'nuevo', { mapa = true } = {}) {
  const lista = ordenarAlbumes(orden);
  return `
    <div class="hero" style="padding:38px 0 14px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.biblioteca')}</span></div>
        <h1 class="hero-h1">${texto('vista.tituloAlbumes')}</h1>
        <div class="hero-meta"><span class="num">${fmtNum(lista.length)}</span> ${texto('vista.enTotal')}</div>
      </div>
    </div>
    ${barraOrden(orden, [['nuevo', texto('vista.ordenNovedades')], ['az', texto('vista.ordenAZ')], ['artista', texto('vista.artista')], ['anio', texto('vista.ordenAnio')], ['largo', texto('vista.ordenDuracion')]])}
    ${mapa ? marcadoMapa(lista) : ''}
    <div class="rejilla" id="rejilla-inf" data-total="${lista.length}">
      ${lista.slice(0, 60).map(tarjetaAlbum).join('')}
    </div>`;
}

export function ordenarAlbumes(orden) {
  const l = [...state.albums];
  if (orden === 'az') l.sort((a, b) => collator.compare(a._st, b._st));
  else if (orden === 'artista') l.sort((a, b) => collator.compare(a._sa, b._sa) || (a.y || 0) - (b.y || 0));
  else if (orden === 'anio') l.sort(compararPorAnio);
  else if (orden === 'largo') l.sort((a, b) => b.d - a.d);
  else l.sort((a, b) => b.ad - a.ad);
  return l;
}

function barraOrden(activo, opciones) {
  return `<div class="acciones" style="padding-bottom:18px">
    <div class="rail-tabs" id="orden">
      ${opciones.map(([v, t]) => `<button data-orden="${v}" class="${v === activo ? 'on' : ''}">${esc(t)}</button>`).join('')}
    </div>
  </div>`;
}

// -------------------------------------------------------------- ficha artista

export function vistaArtista(ak, { pestana = 'top', tope = 5 } = {}) {
  const ar = state.artistByKey.get(ak);
  if (!ar) return vistaNada(texto('vista.artistaNoExiste'));
  const discos = albumsOf(ak);
  const anios = discos.filter(d => d.y).map(d => d.y);
  const meta = [
    `<span class="num">${fmtNum(ar._na)}</span> ${plural('vista.albumes', ar._na)}`,
    `<span class="num">${fmtNum(ar._nt)}</span> ${plural('vista.pistas', ar._nt)}`,
    fmtDurLong(ar.d),
    anios.length ? `${Math.min(...anios)}–${Math.max(...anios)}` : '',
    ar.g.slice(0, 2).map((g) => esc(g)).join(', '),
  ].filter(Boolean).join(sep);

  return `
    ${hero({ tipo: texto('vista.artista'), titulo: ar.t || texto('vista.artistaDesconocido'), img: ar.th, tam: 500, redonda: true, meta })}
    ${bloqueApunte({ tipo: 'artista', key: ak, texto: ar.ap || '' })}
    <div class="acciones">
      <button class="play-grande" data-play="artista:${ak}" title="${texto('vista.reproducir')}">${I.play}</button>
      <button class="accion" data-shuffle="artista:${ak}" title="${texto('atajo.aleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-cola="artista:${ak}" title="${texto('vista.anadirCola')}">${I.cola}</button>
      ${enlaceWikipedia(ar.t)}
      ${soulseekActivo() ? botonDiscografia(ak) : ''}
    </div>

    ${seccionTopArtista(ak, { pestana, tope })}

    <section class="seccion">
      <div class="seccion-cab"><h2 class="seccion-h2">${texto('vista.discografia')}</h2></div>
      <div class="rejilla">${discos.map(a => tarjetaAlbum(a, { sinArtista: true })).join('')}</div>
    </section>
    ${seccionColaboraciones(ar)}`;
}

/* El anexo tras los discos en solitario: los de otros artistas que lo nombran
 * junto a alguien más. Con el artista visible en la tarjeta, que aquí no es el
 * de la ficha. Sin ninguno no hay sección. */
function seccionColaboraciones(ar) {
  const colabora = colaboracionesDe(ar, state.albums, artistLabel);
  if (!colabora.length) return '';
  return `<section class="seccion">
      <div class="seccion-cab"><h2 class="seccion-h2">${texto('vista.colaboraciones')}</h2></div>
      <div class="rejilla">${colabora.map(a => tarjetaAlbum(a)).join('')}</div>
    </section>`;
}

/* La sección «Más escuchadas / Favoritas» de la ficha de un artista, aparte y
 * exportada porque al pulsar una pestaña o el «ver más» se repinta ELLA SOLA,
 * en el sitio (ver `repintarSeccionTop` en main.js) — volver a enrutar para
 * refrescarla es la trampa de la sección 7 de la bitácora: pasa por la
 * transición entre vistas, deja la lista un instante en «Cargando…» y manda
 * el scroll arriba, justo perder de vista lo que se acaba de desplegar.
 *
 * `pestana` y `tope` no viven en el hash —el estado es de la vista, no de la
 * dirección— sino en dos variables de main.js que se reinician cada vez que
 * se entra de nuevo en la ficha del artista: por eso Más escuchadas es
 * siempre lo primero que se ve.
 *
 * El `data-ctx` de cada fila lleva la pestaña y el tope, no solo la clave del
 * artista: es lo que necesita `sonarDesdeFila` para reconstruir EXACTAMENTE
 * la lista pintada. Con un `5` fijo, como estaba antes, en cuanto la lista
 * pudiera tener 10, 20 o ser la de favoritas, pulsar una fila habría sonado
 * otra cosa distinta de la que se estaba viendo. */

export function seccionTopArtista(ak, { pestana = 'top', tope = 5 } = {}) {
  const ar = state.artistByKey.get(ak);
  if (!ar) return '';
  const favs = favTracksOf(ak);
  // Sin favoritas no hay nada que ofrecer en esa pestaña: si por lo que sea
  // `pestana` llegara en 'fav' de todos modos, se cae a Más escuchadas en vez
  // de enseñar una lista vacía.
  const enFav = pestana === 'fav' && favs.length > 0;
  const lista = enFav ? favs : topTracksOf(ak, tope);
  if (!lista.length) return '';

  const ctx = enFav ? `artista-top:${ak}:fav:0` : `artista-top:${ak}:top:${tope}`;

  // El despliegue por tramos —5, 10, 20— es solo de Más escuchadas: Favoritas
  // enseña siempre todas. Se acaba en 20 aposta: con veinte filas la lista
  // sigue siendo corta y no hace falta lista virtual, y así el botón tiene un
  // final en vez de quedarse ofreciendo «ver más» para siempre.
  const hayTramoSiguiente = tope === 5 || tope === 10;
  const hayMas = !enFav && hayTramoSiguiente && (ar._nt || 0) > tope;

  // El <h2> envuelve a las dos pestañas en vez de desaparecer: son dos
  // maneras de entrar a la misma sección, y su encabezado sigue siendo
  // uno. Sin él, esta sería la única sección de la casa sin título en el
  // esquema del documento.
  return `<section class="seccion" id="seccion-top-artista" data-artista="${ak}" style="margin-top:14px">
    <div class="seccion-cab">
      ${pestanasTopArtista({ enFav, hayFavs: favs.length > 0 })}
    </div>
    <div class="pistas" style="--cols:${COLS_TOP_ARTISTA}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span><span class="cab-repro der">${texto('vista.oidas')}</span><span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${lista.map((t, i) => filaPista(t, i, { conArte: true, subAlbum: true, conRepro: true, ctx })).join('')}
    </div>
    ${hayMas ? `<button class="pistas-vermas" data-ver-mas-top="${ak}">${texto('vista.verMas')}</button>` : ''}
  </section>`;
}

/* El encabezado de la sección «Más escuchadas / Favoritas», aparte y exportado
 * para que main.js pueda repintar SOLO él —sin tocar las filas, que saltarían
 * bajo el ratón— cuando `seguirFavoritasDelArtista` ve nacer o morir la primera
 * favorita. */
export function pestanasTopArtista({ enFav, hayFavs }) {
  return `<h2 class="seccion-h2 pestanas-top">
        <button class="pestana-top${enFav ? ' apagada' : ''}" data-pestana-top="top">${texto('vista.masEscuchadas')}</button>
        ${hayFavs ? `<span class="tab-punto">·</span>
        <button class="pestana-top${enFav ? '' : ' apagada'}" data-pestana-top="fav">${texto('vista.favoritas')}</button>` : ''}
      </h2>`;
}

// ---------------------------------------------------------------- ficha álbum

export function vistaAlbum(bk) {
  const al = state.albumByKey.get(bk);
  if (!al) return vistaNada(texto('vista.albumNoExiste'));
  const pistas = tracksOf(bk);
  const discos = new Set(pistas.map(t => t.dn || 1));
  const meta = [
    al.ak ? `<a href="#/artista/${al.ak}">${esc(artistLabel(al))}</a>` : esc(artistLabel(al)),
    al.y || '',
    `<span class="num">${pistas.length}</span> ${plural('vista.pistas', pistas.length)}`,
    fmtDurLong(al.d),
    `<span class="formato">${esc(formatoDetalle(al))}</span>`,
  ].filter(Boolean).join(sep);

  let cuerpo = '';
  if (discos.size > 1) {
    for (const d of [...discos].sort((a, b) => a - b)) {
      const delDisco = pistas.filter(t => (t.dn || 1) === d);
      cuerpo += `<div class="disco-sep"><span class="rotulo">${texto('vista.disco', { n: d })}</span></div>
        ${delDisco.map((t) => filaPista(t, pistas.indexOf(t), { ctx: `album:${bk}`, num: t.n || '' })).join('')}`;
    }
  } else {
    cuerpo = pistas.map((t, i) => filaPista(t, i, { ctx: `album:${bk}`, num: t.n || i + 1 })).join('');
  }

  return `
    ${hero({ tipo: texto('vista.album'), titulo: al.t, img: al.th, tam: 500, meta, anadirCaratula: edicionActiva() ? bk : '' })}
    ${bloqueApunte({ tipo: 'album', key: bk, texto: al.ap || '' })}
    <div class="acciones">
      <button class="play-grande" data-play="album:${bk}" title="${texto('vista.reproducir')}">${I.play}</button>
      <button class="accion" data-shuffle="album:${bk}" title="${texto('atajo.aleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-coleccion-album="${bk}" title="${texto('vista.anadirColeccion')}">${I.enColeccion}</button>
      <button class="accion icono" data-luego="album:${bk}" title="${texto('vista.sonarContinuacion')}">${I.sonarLuego}</button>
      <button class="accion icono" data-cola="album:${bk}" title="${texto('vista.anadirCola')}">${I.cola}</button>
      <button class="accion icono" data-copiar-album="${bk}" title="${texto('vista.copiarRuta')}">${I.copiar}</button>
      <button class="accion icono" data-refrescar-album="${bk}" title="${texto('vista.refrescarMetadatos')}">${I.refrescar}</button>
      ${edicionActiva() ? htmlAccionesDisco(bk, { ocupado: ocupado('disco', bk) }) : ''}
    </div>
    <div class="pistas" style="--cols:${columnasPistas()}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span>${cabRepro()}<span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${cuerpo}
    </div>
    ${al.st ? `<div class="rotulo" style="padding:22px 12px 0">${esc(al.st)}${al.y ? ' · ' + al.y : ''}</div>` : ''}
    ${al.f ? `<div class="rotulo" style="padding:8px 12px 0;text-transform:none;letter-spacing:0;font-family:var(--mono);font-size:10.5px;color:var(--paper-4)">${esc(al.f)}</div>` : ''}`;
}

// ------------------------------------------------------------- playlists etc.

export function vistaPlaylists() {
  const l = state.playlists;
  return `
    <div class="hero" style="padding:38px 0 14px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.tuMusica')}</span></div>
        <h1 class="hero-h1">${texto('shell.playlists')}</h1>
        <div class="hero-meta"><span class="num">${fmtNum(l.length)}</span> ${plural('vista.listas', l.length)}</div>
      </div>
    </div>
    ${l.length ? `<div class="rejilla">${l.map(p => tarjetaLista(p, 'playlist')).join('')}</div>`
      : vistaNada(texto('vista.sinPlaylists'))}`;
}

export function vistaColecciones() {
  const l = state.collections;
  return `
    <div class="hero" style="padding:38px 0 14px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.tuMusica')}</span></div>
        <h1 class="hero-h1">${texto('shell.colecciones')}</h1>
        <div class="hero-meta"><span class="num">${fmtNum(l.length)}</span> ${plural('vista.coleccionesAlbumes', l.length)}</div>
      </div>
    </div>
    ${l.length ? `<div class="rejilla">${l.map(c => tarjetaLista(c, 'coleccion')).join('')}</div>`
      : vistaNada(texto('vista.sinColecciones'))}`;
}

export function vistaPlaylist(p, datos) {
  if (!p) return vistaNada(texto('vista.playlistNoExiste'));
  if (!datos) return cargando();
  const { pistas, filas } = datos;
  const conFecha = fechasAltaDisponibles(state.meta);
  const dur = pistas.reduce((s, t) => s + (t.d || 0), 0);
  const meta = [
    `<span class="num">${fmtNum(pistas.length)}</span> ${plural('vista.pistas', pistas.length)}`,
    fmtDurLong(dur),
    p.smart ? texto('vista.inteligente') : '',
  ].filter(Boolean).join(sep);

  return `
    ${hero({ tipo: texto('vista.playlist'), titulo: p.title, img: p.thumb, tam: 500, v: p.artV, subiendo: p.subiendo, meta, soltar: true })}
    ${bloqueApunte({ tipo: 'playlist', key: p.key, texto: p.summary || '' })}
    <div class="acciones">
      <button class="play-grande" data-play="playlist:${p.key}" title="${texto('vista.reproducir')}">${I.play}</button>
      <button class="accion" data-shuffle="playlist:${p.key}" title="${texto('atajo.aleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-editar-playlist="${p.key}" title="${texto('vista.editarNombreCaratula')}">${I.lapiz}</button>
      <button class="accion icono" data-luego="playlist:${p.key}" title="${texto('vista.sonarContinuacion')}">${I.sonarLuego}</button>
      <button class="accion icono" data-cola="playlist:${p.key}" title="${texto('vista.anadirCola')}">${I.cola}</button>
      <button class="accion icono" data-texto-playlist="${p.key}" title="${texto('vista.copiarListaPortapapeles')}">${I.copiarTexto}</button>
      <button class="accion" data-exportar-playlist="${p.key}" title="${texto('vista.exportarPlaylistZip')}">${I.descargar}<span>${texto('vista.exportar')}</span></button>
    </div>
    <div class="pistas" style="--cols:${columnasPistas({ conAlbum: true, conFecha })}">
      <div class="pista-cab"><span class="der">#</span><span>${texto('vista.titulo')}</span><span>${texto('vista.album')}</span>${conFecha ? `<span class="cab-fecha">${texto('vista.anadida')}</span>` : ''}${cabRepro()}<span class="cab-nota"></span><span class="der">${I.reloj}</span><span class="cab-acc"></span></div>
      ${pistas.length
        ? pistas.map((t, i) => filaPista(t, i, {
            conArte: true, conAlbum: true, conFecha,
            fecha: filas[i] && filas[i].pa, ctx: `playlist:${p.key}`,
          })).join('')
        : `<div class="nada">${I.musica}<div>${texto('vista.playlistVacia')}</div></div>`}
    </div>`;
}

export function vistaColeccion(c, albumes) {
  if (!c) return vistaNada(texto('vista.coleccionNoExiste'));
  if (!albumes) return cargando();
  const anios = albumes.filter(a => a.y).map(a => a.y);
  const meta = [
    `<span class="num">${fmtNum(albumes.length)}</span> ${plural('vista.albumes', albumes.length)}`,
    anios.length ? `${Math.min(...anios)}–${Math.max(...anios)}` : '',
  ].filter(Boolean).join(sep);

  return `
    ${hero({ tipo: texto('vista.coleccion'), titulo: c.title, img: c.thumb, tam: 500, v: c.artV, subiendo: c.subiendo, meta })}
    ${bloqueApunte({ tipo: 'coleccion', key: c.key, texto: c.summary || '' })}
    <div class="acciones">
      <button class="play-grande" data-play="coleccion:${c.key}" title="${texto('vista.reproducir')}">${I.play}</button>
      <button class="accion" data-shuffle="coleccion:${c.key}" title="${texto('atajo.aleatorio')}">${I.shuffle}<span>${texto('atajo.aleatorio')}</span></button>
      <button class="accion icono" data-editar-coleccion="${c.key}" title="${texto('vista.editarNombreCaratula')}">${I.lapiz}</button>
      <button class="accion icono" data-modo-borrado="${c.key}" title="${texto('vista.quitarDiscosColeccion')}">${I.papelera}</button>
      <button class="accion icono" data-luego="coleccion:${c.key}" title="${texto('vista.sonarContinuacion')}">${I.sonarLuego}</button>
      <button class="accion icono" data-cola="coleccion:${c.key}" title="${texto('vista.anadirCola')}">${I.cola}</button>
      <button class="accion icono" data-texto-coleccion="${c.key}" title="${texto('vista.copiarColeccionPortapapeles')}">${I.copiarTexto}</button>
    </div>
    ${albumes.length
      ? `<div class="rejilla" id="rejilla-coleccion" data-coleccion="${c.key}">${albumes.map(a => {
          const local = state.albumByKey.get(a.k);
          const base = local ? {
            href: `#/album/${local.k}`, img: local.th, tam: 300, titulo: local.t,
            artista: { ak: local.ak, nombre: artistLabel(local) },
            sub: local.y ? String(local.y) : '', play: `album:${local.k}`,
          } : {
            /* El disco de la colección que no está en el índice local: viene de
             * Plex y trae el nombre del artista pero no su clave, así que la
             * línea sale sin enlace en vez de llevar a una ficha inventada. */
            href: `#/album/${a.k}`, img: a.th, tam: 300, titulo: a.t,
            artista: { ak: 0, nombre: a.a || '' },
            sub: a.y ? String(a.y) : '', play: `album:${a.k}`,
          };
          return tarjeta({ ...base, quitar: a.k, album: a.k });
        }).join('')}</div>`
      : `<div class="nada">${I.disco}<div>${texto('vista.coleccionVacia')}</div></div>`}`;
}

// ------------------------------------------------------------------ búsqueda

/* Búsqueda. Dos cosas importan aquí y tiran en direcciones opuestas: que sea
 * instantánea al teclear y que lo primero que salga sea lo que buscabas.
 *
 * Para lo primero, el recorrido de las 36.000 pistas se corta al juntar 400
 * candidatas: pasar de ahí es trabajo tirado, porque solo se enseñan 40 y quien
 * escribe una palabra tan común va a afinar de todas formas. Eso acota el coste
 * del caso peor sin tocar el de los normales, que terminan el barrido entero.
 *
 * Para lo segundo, las candidatas se puntúan: pesa más que la palabra empiece
 * el título que que aparezca perdida en la ruta del fichero. Sin esto, buscar
 * «love» sacaba primero lo que Plex tuviera indexado antes, que no es criterio. */
function puntuar(x, q, tokens) {
  const t = x._st || '';
  if (t === q) return 100;
  if (t.startsWith(q)) return 80;
  if ((' ' + t).includes(' ' + q)) return 60;      // empieza una palabra
  if (t.includes(q)) return 40;
  if ((x._sa || '').startsWith(q)) return 30;      // el artista casa
  let n = 0;
  for (const tok of tokens) if (t.includes(tok)) n++;
  return 10 + n;
}

function buscarEn(fuente, tokens, q, tope, techo) {
  const out = [];
  for (let i = 0; i < fuente.length; i++) {
    const x = fuente[i];
    let vale = true;
    for (const tok of tokens) if (!x._q.includes(tok)) { vale = false; break; }
    if (!vale) continue;
    out.push(x);
    if (out.length >= techo) break;
  }
  out.sort((a, b) => puntuar(b, q, tokens) - puntuar(a, q, tokens));
  return out.slice(0, tope);
}

export function vistaBusqueda(q) {
  const limpia = norm(q);
  const consulta = limpia.split(/\s+/).filter(Boolean);
  if (!consulta.length) return '';

  const artistas = buscarEn(state.artists, consulta, limpia, 12, 200);
  const albumes = buscarEn(state.albums, consulta, limpia, 12, 400);
  const pistas = buscarEn(state.tracks, consulta, limpia, 40, 400);
  const listas = [
    ...state.playlists.filter(p => norm(p.title).includes(limpia)).map(p => ['playlist', p]),
    ...state.collections.filter(c => norm(c.title).includes(limpia)).map(c => ['coleccion', c]),
  ].slice(0, 12);

  if (!artistas.length && !albumes.length && !pistas.length && !listas.length) {
    return vistaNada(texto('vista.busquedaSinResultados', { q }));
  }

  return `
    <div class="hero" style="padding:34px 0 10px">
      <div class="hero-txt">
        <div class="hero-tipo"><span class="rotulo">${texto('vista.busqueda')}</span></div>
        <h1 class="hero-h1 largo">${esc(q)}</h1>
      </div>
    </div>
    ${listas.length ? seccion(texto('vista.tusListas'), null,
      `<div class="rejilla">${listas.map(([t, p]) => tarjetaLista(p, t)).join('')}</div>`) : ''}
    ${artistas.length ? seccion(texto('vista.tituloArtistas'), null,
      `<div class="rejilla ancha">${artistas.map(tarjetaArtista).join('')}</div>`) : ''}
    ${albumes.length ? seccion(texto('vista.tituloAlbumes'), null,
      `<div class="rejilla">${albumes.map(tarjetaAlbum).join('')}</div>`) : ''}
    ${pistas.length ? seccion(texto('vista.canciones'), null,
      `<div class="pistas" style="--cols:${columnasPistas({ conAlbum: true })}">
        ${pistas.map((t, i) => filaPista(t, i, { conArte: true, conAlbum: true, ctx: `busqueda` })).join('')}
      </div>`) : ''}`;
}

/* La cabecera del álbum sale al instante con el dato calculado y, un momento
 * después, se sustituye por el real de Plex (bitrate, bits y frecuencia). Una
 * sola petición por álbum abierto: no se puede meter en el índice porque Plex
 * solo da estos datos pista a pista. */
export async function detallarFormato(bk) {
  const al = state.albumByKey.get(bk);
  if (!al) return;
  const primera = tracksOf(bk)[0];
  if (!primera) return;
  let tec;
  try { tec = await api.tec(primera.k); } catch { return; }
  if (!tec || !tec.br) return;
  const ruta = location.hash.match(/^#\/album\/(\d+)/);
  if (!ruta || +ruta[1] !== bk) return;          // se cambió de página
  const el = document.querySelector('.hero-meta .formato');
  if (el) el.textContent = formatoDetalle(al, tec);
}

// ------------------------------------------------------------------- varios

export function vistaNada(msg) {
  return `<div class="nada">${I.buscar}<div>${esc(msg)}</div></div>`;
}

export function cargando() {
  return `<div class="cargando"><span class="giro"></span><span>${texto('shell.cargando')}</span></div>`;
}

/* Tinta el fondo con los colores que Plex calculó para esa carátula. Si no los
 * hay, se vuelve a la penumbra neutra: mejor sin color que con uno inventado. */
export function pintarAmbiente(x) {
  const raiz = document.documentElement;
  const c = coloresDe(x);
  const el = document.getElementById('ambiente');
  if (!c) {
    raiz.style.removeProperty('--art-1'); raiz.style.removeProperty('--art-2');
    raiz.style.removeProperty('--art-3'); raiz.style.removeProperty('--art-4');
    if (el) el.style.opacity = '.35';
    return;
  }
  raiz.style.setProperty('--art-1', c[0]);
  raiz.style.setProperty('--art-2', c[1]);
  raiz.style.setProperty('--art-3', c[2]);
  raiz.style.setProperty('--art-4', c[3]);
  if (el) el.style.opacity = '.9';
}
