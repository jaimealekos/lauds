// Iconos en línea, trazo de 24×24 sobre currentColor. Los de transporte van
// macizos (play, pausa) y el resto a trazo: es la convención de cualquier
// equipo de sonido y hace que los mandos se lean de un golpe de vista.

const S = (inner, vb = '0 0 24 24') => `<svg viewBox="${vb}" fill="none" aria-hidden="true">${inner}</svg>`;
const st = 'stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"';
const st2 = 'stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"';

export const I = {
  play: S(`<path d="M8 5.2v13.6L19 12z" fill="currentColor" stroke="none"/>`),
  pause: S(`<rect x="7" y="5" width="3.6" height="14" rx="1.2" fill="currentColor"/><rect x="13.4" y="5" width="3.6" height="14" rx="1.2" fill="currentColor"/>`),
  prev: S(`<path d="M18 6v12L9 12z" fill="currentColor" stroke="none"/><rect x="5.4" y="6" width="2.3" height="12" rx="1.1" fill="currentColor"/>`),
  next: S(`<path d="M6 6v12l9-6z" fill="currentColor" stroke="none"/><rect x="16.3" y="6" width="2.3" height="12" rx="1.1" fill="currentColor"/>`),
  shuffle: S(`<path d="M3 6h3.6l3 4.2M21 6h-4l-8.6 12H3" ${st}/><path d="M15.2 18H21" ${st}/><path d="M18.4 3.2 21 6l-2.6 2.8M18.4 15.2 21 18l-2.6 2.8" ${st}/>`),
  repeat: S(`<path d="M17 2.5 20.5 6 17 9.5" ${st}/><path d="M20.5 6H7a3.5 3.5 0 0 0-3.5 3.5V11" ${st}/><path d="M7 21.5 3.5 18 7 14.5" ${st}/><path d="M3.5 18H17a3.5 3.5 0 0 0 3.5-3.5V13" ${st}/>`),
  repeat1: S(`<path d="M17 2.5 20.5 6 17 9.5" ${st}/><path d="M20.5 6H7a3.5 3.5 0 0 0-3.5 3.5V11" ${st}/><path d="M7 21.5 3.5 18 7 14.5" ${st}/><path d="M3.5 18H17a3.5 3.5 0 0 0 3.5-3.5V13" ${st}/><path d="M11 10.6l1.6-.9V15" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/>`),
  vol: S(`<path d="M4 9.4h3.3L12 5.5v13l-4.7-3.9H4z" ${st}/><path d="M16 9.2a4 4 0 0 1 0 5.6" ${st}/><path d="M18.8 6.4a7.7 7.7 0 0 1 0 11.2" ${st}/>`),
  volLow: S(`<path d="M4 9.4h3.3L12 5.5v13l-4.7-3.9H4z" ${st}/><path d="M16 9.2a4 4 0 0 1 0 5.6" ${st}/>`),
  volMute: S(`<path d="M4 9.4h3.3L12 5.5v13l-4.7-3.9H4z" ${st}/><path d="M16.5 9.5l5 5M21.5 9.5l-5 5" ${st}/>`),
  cola: S(`<path d="M4 6h11M4 11h11M4 16h7" ${st}/><path d="M16.5 13.5v6.2" ${st}/><circle cx="14.6" cy="19.7" r="1.9" ${st}/><path d="M16.5 13.5l4-1.1v5.9" ${st}/>`),
  expand: S(`<path d="M4.5 9V4.5H9M15 4.5h4.5V9M19.5 15v4.5H15M9 19.5H4.5V15" ${st}/>`),
  /* La W de la Wikipedia, dibujada a trazo como el resto: las dos uves con
   * el vértice de en medio más corto, que es lo que la distingue de una M
   * del revés. Sin serifas, porque a 17 px y con un trazo de 1,9 no se ven
   * y solo ensucian. Como icono no dice que el enlace se va fuera -eso lo
   * decía la flecha que había antes-, así que el `title` del botón tiene que
   * seguir diciendo adónde lleva. */
  wikipedia: S(`<path d="M2.6 6.4h4.6M16.8 6.4h4.6M9.6 6.4h4" ${st}/><path d="M4.9 6.4 9.3 18 12 10.4 14.7 18 19.1 6.4" ${st}/>`),
  colapsar: S(`<path d="M9 4.5V9H4.5M19.5 9H15V4.5M15 19.5V15h4.5M4.5 15H9v4.5" ${st}/>`),
  casa: S(`<path d="M3.5 11.4 12 4l8.5 7.4" ${st}/><path d="M5.6 10v9.5h4.2v-5.6h4.4v5.6h4.2V10" ${st}/>`),
  micro: S(`<circle cx="12" cy="8" r="4.2" ${st}/><path d="M4.6 20.2c.7-3.9 3.8-6 7.4-6s6.7 2.1 7.4 6" ${st}/>`),
  disco: S(`<circle cx="12" cy="12" r="8.6" ${st}/><circle cx="12" cy="12" r="2.4" ${st}/>`),
  lista: S(`<path d="M4 6h11M4 11h11M4 16h8" ${st}/><path d="M18.6 5.4v9.1" ${st}/><circle cx="16.7" cy="14.5" r="1.9" ${st}/>`),
  /* Apuntes (playlists de trabajo): cuaderno de anillas con dos renglones. */
  cuaderno: S(`<rect x="6" y="3.5" width="13" height="17" rx="2" ${st}/><path d="M3.8 8h4M3.8 12h4M3.8 16h4" ${st}/><path d="M11 9h5M11 12.5h5" ${st}/>`),
  cajas: S(`<rect x="3.4" y="3.4" width="7.3" height="7.3" rx="1.5" ${st}/><rect x="13.3" y="3.4" width="7.3" height="7.3" rx="1.5" ${st}/><rect x="3.4" y="13.3" width="7.3" height="7.3" rx="1.5" ${st}/><rect x="13.3" y="13.3" width="7.3" height="7.3" rx="1.5" ${st}/>`),
  /* Las mismas cajas de `cajas` —que es lo que marca «Colecciones» en la barra
   * lateral— con la cuarta cambiada por un más: añadir un disco al montón. */
  enColeccion: S(`<rect x="3.4" y="3.4" width="7.3" height="7.3" rx="1.5" ${st}/><rect x="13.3" y="3.4" width="7.3" height="7.3" rx="1.5" ${st}/><rect x="3.4" y="13.3" width="7.3" height="7.3" rx="1.5" ${st}/><path d="M16.95 13.9v6.1M13.9 16.95h6.1" ${st}/>`),
  /* Hermano de `cola`, y se distinguen donde importa: la cola cuelga su nota
   * DEBAJO del último renglón, y esta pone el play ARRIBA, a la altura del
   * primero. Uno añade al final; el otro se cuela en el sitio siguiente. */
  sonarLuego: S(`<path d="M3.6 7h9.8M3.6 12h9.8M3.6 17h6.4" ${st}/><path d="M16.4 3.9v6.5l5.2-3.25z" ${st}/>`),
  buscar: S(`<circle cx="11" cy="11" r="7" ${st}/><path d="M16.5 16.5 21 21" ${st}/>`),
  mas: S(`<path d="M12 5v14M5 12h14" ${st2}/>`),
  menos: S(`<path d="M5 12h14" ${st2}/>`),
  x: S(`<path d="M6 6l12 12M18 6L6 18" ${st}/>`),
  /* Los tres controles de la barra de ventana de la app de Windows. Mismo
   * trazo y misma caja que `cajas`/`expand`: cuadrados de esquina redonda, no
   * adornos. `restaurar` es el cuadrado de delante con el de detrás asomando
   * por arriba a la derecha. */
  minimizar: S(`<path d="M5 12h14" ${st}/>`),
  /* La chincheta de fijar la ventana (resiste Win+M). `fijar` es el contorno;
   * `fijada` rellena la cabeza para distinguir de un golpe de vista que está
   * puesta. Se pintan en el mismo sitio y con el mismo trazo que minimizar. */
  fijar: S(`<path d="M8.8 3.8h6.4" ${st}/><path d="M10 3.8v5.9L6.6 13v2h10.8v-2L14 9.7V3.8" ${st}/><path d="M12 15v5.4" ${st}/>`),
  fijada: S(`<path d="M8.8 3.8h6.4" ${st}/><path d="M10 3.8h4v5.9l3.4 3.3v2H6.6v-2L10 9.7z" fill="currentColor" ${st}/><path d="M12 15v5.4" ${st}/>`),
  maximizar: S(`<rect x="5" y="5" width="14" height="14" rx="1.6" ${st}/>`),
  restaurar: S(`<rect x="4.5" y="8.5" width="11" height="11" rx="1.6" ${st}/><path d="M8.5 8.5V6.1A1.6 1.6 0 0 1 10.1 4.5H17.9A1.6 1.6 0 0 1 19.5 6.1V13.9A1.6 1.6 0 0 1 17.9 15.5H15.5" ${st}/>`),
  check: S(`<path d="M4.5 12.5l5 5L20 6.5" ${st2}/>`),
  puntos: S(`<circle cx="5" cy="12" r="1.7" fill="currentColor"/><circle cx="12" cy="12" r="1.7" fill="currentColor"/><circle cx="19" cy="12" r="1.7" fill="currentColor"/>`),
  corazon: S(`<path d="M12 20.2s-7.6-4.6-7.6-9.5A4.3 4.3 0 0 1 12 8a4.3 4.3 0 0 1 7.6 2.7c0 4.9-7.6 9.5-7.6 9.5z" ${st}/>`),
  corazonLleno: S(`<path d="M12 20.2s-7.6-4.6-7.6-9.5A4.3 4.3 0 0 1 12 8a4.3 4.3 0 0 1 7.6 2.7c0 4.9-7.6 9.5-7.6 9.5z" fill="currentColor" stroke="none"/>`),
  estrellas: S(`<path d="M12 2.6l2.3 5.9 5.9 2.3-5.9 2.3L12 19l-2.3-5.9L3.8 10.8l5.9-2.3z" ${st}/><path d="M19 17.4l.9 2.2 2.2.9-2.2.9-.9 2.2-.9-2.2-2.2-.9 2.2-.9z" ${st}/>`),
  /* La de puntuar, distinta de `estrellas` —que son las chispas del botón de
   * laudstats—. Va sin `st` porque necesita rellenarse: el relleno lo pone el
   * CSS con `fill: currentColor` cuando la estrella está dada. */
  estrella: S(`<path d="M12 3.8 14.4 8.9 20 9.5 15.8 13.3 17 18.8 12 16 7 18.8 8.2 13.3 4 9.5 9.6 8.9Z" stroke="currentColor" stroke-width="1.6" stroke-linejoin="round"/>`),
  llave: S(`<path d="M14.7 6.3a4 4 0 0 0 5 5.2l-8 8a2.4 2.4 0 0 1-3.4-3.4l8-8a4 4 0 0 0-1.6-1.8z" ${st}/><path d="M14.7 6.3 18 3" ${st}/>`),
  refrescar: S(`<path d="M20 11a8 8 0 1 0-2.3 6.3M20 5v6h-6" ${st}/>`),
  salir: S(`<path d="M15 4.5h3.5A1.5 1.5 0 0 1 20 6v12a1.5 1.5 0 0 1-1.5 1.5H15" ${st}/><path d="M10 8l-4 4 4 4M6 12h9" ${st}/>`),
  usuario: S(`<circle cx="12" cy="8.4" r="3.8" ${st}/><path d="M5 20c.6-3.6 3.5-5.6 7-5.6s6.4 2 7 5.6" ${st}/>`),
  servidor: S(`<rect x="3.4" y="4.4" width="17.2" height="6" rx="1.6" ${st}/><rect x="3.4" y="13.6" width="17.2" height="6" rx="1.6" ${st}/><path d="M7 7.4h.01M7 16.6h.01" ${st}/>`),
  reloj: S(`<circle cx="12" cy="12" r="8.6" ${st}/><path d="M12 7.2V12l3.2 2" ${st}/>`),
  descarga: S(`<path d="M12 4v11M7.5 10.5 12 15l4.5-4.5" ${st}/><path d="M5 19.5h14" ${st}/>`),
  /* Exportar la playlist: la flecha hacia abajo que baja los ficheros a la
   * bandeja. Distinto de `descarga`, que es el icono de descargar el índice en
   * Configuración y va con la línea de suelo en vez de con la bandeja. */
  descargar: S(`<path d="M12 4.5v9.5M8.5 10.5 12 14l3.5-3.5" ${st}/><path d="M5 15.5v2.2a1.8 1.8 0 0 0 1.8 1.8h10.4a1.8 1.8 0 0 0 1.8-1.8v-2.2" ${st}/>`),
  imagen: S(`<rect x="3.4" y="4.6" width="17.2" height="14.8" rx="2.2" ${st}/><circle cx="9" cy="10" r="1.7" fill="currentColor"/><path d="M4.4 17.6l4.8-4.8 3 3 3.8-3.8 4.2 4.2" ${st}/>`),
  lapiz: S(`<path d="M4 20h4L19.5 8.5a2.1 2.1 0 0 0-3-3L5 17z" ${st}/><path d="M13.5 6.5l3 3" ${st}/>`),
  papelera: S(`<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3" ${st}/>`),
  /* La escoba de «Limpiar» transferencias: barrer lo terminado, que no es
   * borrar ni mandar a la papelera. */
  escoba: S(`<path d="M12 2v8" ${st}/><path d="M7.5 10h9l1.5 3.5h-12z" ${st}/><path d="M6 13.5 4.5 22h15L18 13.5" ${st}/><path d="M9.2 17l-.5 5M12 17v5M14.8 17l.5 5" ${st}/>`),
  arriba: S(`<path d="M12 19V5M6 11l6-6 6 6" ${st}/>`),
  abajo: S(`<path d="M12 5v14M18 13l-6 6-6-6" ${st}/>`),
  izquierda: S(`<path d="M19 12H5M11 6l-6 6 6 6" ${st}/>`),
  derecha: S(`<path d="M5 12h14M13 6l6 6-6 6" ${st}/>`),
  retroceso: S(`<path d="M9 5.5h10.5a1.5 1.5 0 0 1 1.5 1.5v10a1.5 1.5 0 0 1-1.5 1.5H9L3 12z" ${st}/><path d="M11.5 9.5l5 5M16.5 9.5l-5 5" ${st}/>`),
  parar: S(`<rect x="6.5" y="6.5" width="11" height="11" rx="1.8" fill="currentColor"/>`),
  chevD: S(`<path d="M6 9l6 6 6-6" ${st}/>`),
  chevR: S(`<path d="M9 6l6 6-6 6" ${st}/>`),
  filtro: S(`<path d="M4 6h16M7 12h10M10 18h4" ${st}/>`),
  /* Copiar la LISTA como texto, que no es lo mismo que copiar una ruta: las
   * dos hojas de `copiar` con renglones escritos dentro. En la ficha de un
   * álbum el icono de al lado copia una carpeta, y si los dos fueran dos hojas
   * en blanco nadie sabría cuál hace qué. */
  copiarTexto: S(`<rect x="8.4" y="8.4" width="11.2" height="11.2" rx="2" ${st}/><path d="M15.6 8.4V6.2a1.8 1.8 0 0 0-1.8-1.8H6.2a1.8 1.8 0 0 0-1.8 1.8v7.6a1.8 1.8 0 0 0 1.8 1.8h2.2" ${st}/><path d="M11.2 12.4h5.6M11.2 15.6h5.6" ${st}/>`),
  copiar: S(`<rect x="8.4" y="8.4" width="11.2" height="11.2" rx="2" ${st}/><path d="M15.6 8.4V6.2a1.8 1.8 0 0 0-1.8-1.8H6.2a1.8 1.8 0 0 0-1.8 1.8v7.6a1.8 1.8 0 0 0 1.8 1.8h2.2" ${st}/>`),
  subir: S(`<path d="M12 19V5.5M7 10.5 12 5.5l5 5" ${st}/><path d="M5 19.5h14" ${st}/>`),
  marca: S(`<rect x="13" y="26" width="102" height="76" rx="7" stroke="currentColor" stroke-width="5" fill="none"/><path d="M25 40h78M25 48.5h52" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"/><rect x="26" y="56" width="76" height="29" rx="4" stroke="currentColor" stroke-width="2.6" fill="none"/><circle cx="46" cy="70.5" r="10.6" stroke="currentColor" stroke-width="2.2" fill="none"/><circle cx="82" cy="70.5" r="7.4" stroke="currentColor" stroke-width="2.2" fill="none"/><circle cx="46" cy="70.5" r="3.6" stroke="currentColor" stroke-width="2.2" fill="none"/><circle cx="82" cy="70.5" r="3.6" stroke="currentColor" stroke-width="2.2" fill="none"/><path d="M56.5 69.2 74.6 66.5" stroke="currentColor" stroke-width="2" stroke-linecap="round"/><rect x="37" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/><rect x="55" y="91" width="18" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/><rect x="80" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/>`, '0 0 128 128'),
  letra: S(`<path d="M5.5 7.5q3.4 0 3.4 3.2 0 3.6-4.4 5.8" ${st}/><path d="M13.5 7.5q3.4 0 3.4 3.2 0 3.6-4.4 5.8" ${st}/>`),
  musica: S(`<path d="M9 18.2V6.4l10-2v11.4" ${st}/><circle cx="6.6" cy="18.2" r="2.6" ${st}/><circle cx="16.6" cy="15.8" r="2.6" ${st}/>`),
  /* La carpeta del Explorador. Un solo trazo cerrado —pestaña arriba, cuerpo
   * debajo— en vez de rect+path como `enColeccion`: con `stroke-linejoin`
   * a redondo (la `st` de siempre) las esquinas salen suaves sin necesidad de
   * calcular ningún arco a mano. */
  carpeta: S(`<path d="M4 7.4H9.6L11.7 9.7H20V19.2H4Z" ${st}/>`),
  /* El engranaje de Configuración. Va aparte del `llave` de «Revisar
   * metadatos» —que ya sale en ese mismo menú—: dos opciones con el mismo
   * icono se confunden. Mismo trazo (`st`) y misma caja de 24×24 que el resto. */
  engranaje: S(`<circle cx="12" cy="12" r="3" ${st}/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1 0 2.83 2 2 0 0 1-2.83 0l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-2 2 2 2 0 0 1-2-2v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83 0 2 2 0 0 1 0-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1-2-2 2 2 0 0 1 2-2h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 0-2.83 2 2 0 0 1 2.83 0l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 2-2 2 2 0 0 1 2 2v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 0 2 2 0 0 1 0 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 2 2 2 2 0 0 1-2 2h-.09a1.65 1.65 0 0 0-1.51 1z" ${st}/>`),
  /* radio: receptor con antena, altavoz y dial (módulo Radio). */
  radio: S(`<rect x="3.4" y="8.6" width="17.2" height="11.4" rx="2.2" ${st}/><path d="M7.4 8.6 16.6 3.8" ${st}/><circle cx="15.6" cy="14.3" r="2.8" ${st}/><path d="M6.8 12.6h3.4M6.8 16h3.4" ${st}/>`),
  /* marcador: libro/apuntar en la lista de deseos; lleno, ya apuntada. */
  marcador: S(`<path d="M6.6 4.4h10.8v15.4L12 15.9l-5.4 3.9z" ${st}/>`),
  marcadorLleno: S(`<path d="M6.6 4.4h10.8v15.4L12 15.9l-5.4 3.9z" fill="currentColor" ${st}/>`),
  /* luna: temporizador de apagado. */
  luna: S(`<path d="M20.4 13.2A8.4 8.4 0 1 1 10.8 3.6a7 7 0 0 0 9.6 9.6z" ${st}/>`),
  /* alDirecto: dos chevrones para saltar al final, al directo. */
  alDirecto: S(`<path d="M5.5 6.5 11 12l-5.5 5.5M12.5 6.5 18 12l-5.5 5.5" ${st}/>`),
  /* enlace: añadir por URL, dos eslabones de cadena. */
  enlace: S(`<path d="M10.2 13.8a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.1 1.1" ${st}/><path d="M13.8 10.2a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.1-1.1" ${st}/>`),
  /* Solo en Plex: el fichero no tiene escritor (m4a, ogg, wav…). */
  candado: S(`<rect x="5" y="10.5" width="14" height="9.5" rx="2" ${st}/><path d="M8.2 10.5V7.8a3.8 3.8 0 0 1 7.6 0v2.7" ${st}/>`),
  /* Rellenar desde MusicBrainz: varita con dos destellos. */
  varita: S(`<path d="M4.5 19.5 14.6 9.4" ${st}/><path d="M12.9 7.7l3.4 3.4" ${st}/><path d="M18.2 3.6v3.2M16.6 5.2h3.2M19.8 12.4v2.2M18.7 13.5h2.2" ${st}/>`),
  /* Capitalizar títulos: «Aa». */
  mayusculas: S(`<path d="M3.5 18 8 6l4.5 12M5.2 13.6h5.6" ${st}/><circle cx="17.3" cy="15" r="3" ${st}/><path d="M20.3 12v6" ${st}/>`),
  /* Renumerar pistas: lista con 1 y 2. */
  numeros: S(`<path d="M10.5 7h9.5M10.5 12h9.5M10.5 17h9.5" ${st}/><path d="M4.6 5.6 6 5v4.4" ${st}/><path d="M4.5 14.9a1.2 1.2 0 1 1 1.9 1l-1.9 2.1h2.4" ${st}/>`),
  /* Nueva carpeta: la `carpeta` de la casa con un más. */
  carpetaMas: S(`<path d="M4 7.4H9.6L11.7 9.7H20V19.2H4Z" ${st}/><path d="M12 12.1v4.8M9.6 14.5h4.8" ${st}/>`),
  /* Mover a…: carpeta con flecha. */
  mover: S(`<path d="M4 7.4H9.6L11.7 9.7H20V19.2H4Z" ${st}/><path d="M8.6 14.5h6.6M13 12.2l2.3 2.3-2.3 2.3" ${st}/>`),
  /* Deshacer: flecha que vuelve. */
  deshacer: S(`<path d="M9 14 4.5 9.5 9 5" ${st}/><path d="M4.5 9.5H14a5.5 5.5 0 0 1 0 11h-3" ${st}/>`),
  /* Aviso de calidad de una fuente de Soulseek: triángulo con exclamación. */
  aviso: S(`<path d="M12 4.2 21 19.6H3z" ${st}/><path d="M12 10v4.3" ${st}/><circle cx="12" cy="17" r="1" fill="currentColor"/>`),
  /* Discografía: dos discos superpuestos. */
  discos: S(`<circle cx="10" cy="12" r="6.6" ${st}/><circle cx="10" cy="12" r="1.7" ${st}/><path d="M14.4 5.4a6.6 6.6 0 0 1 0 13.2" ${st}/><path d="M17.8 6.2a6.6 6.6 0 0 1 0 11.6" ${st}/>`),
  /* Velocidad / usuario libre: rayo. */
  rayo: S(`<path d="M13.2 3.5 5.8 13.2h5.6l-.8 7.3 7.6-9.9h-5.7z" ${st}/>`),
  /* La casete de la marca, a tamaño de menú: carcasa, dos rollos, la cinta y el trapecio del canto. */
  casete: S(`<rect x="2.6" y="5.4" width="18.8" height="13.2" rx="1.8" ${st}/><circle cx="8.4" cy="11.2" r="2" ${st}/><circle cx="15.6" cy="11.2" r="2" ${st}/><path d="M10.4 11.2h3.2M7.2 18.6l1.3-2.8h7l1.3 2.8" ${st}/>`),
  /* Repositorio: una rama de git (genérico, sin logotipos de marca). */
  rama: S(`<circle cx="6.5" cy="5.5" r="2.2" ${st}/><circle cx="6.5" cy="18.5" r="2.2" ${st}/><circle cx="17.5" cy="7.5" r="2.2" ${st}/><path d="M6.5 7.7v8.6M17.5 9.7c0 4.6-11 3.4-11 6.6" ${st}/>`),
  /* Enlace que sale de lauds: flecha en diagonal. */
  fuera: S(`<path d="M9 5h10v10M19 5 6 18" ${st}/>`),
  /* Micrófono de estudio: el de Podcasts en el menú. */
  podcast: S(`<rect x="9.2" y="3.4" width="5.6" height="10" rx="2.8" ${st}/><path d="M6 11a6 6 0 0 0 12 0M12 17v3.6M8.8 20.6h6.4" ${st}/>`),
  /* Retroceder 15 s: flecha antihoraria con la cifra dentro. */
  atras15: S(`<path d="M5.2 9.2A7.6 7.6 0 1 1 4.6 13" ${st}/><path d="M4.6 4.8v4.6h4.6" ${st}/><text x="12.4" y="15.6" text-anchor="middle" fill="currentColor" stroke="none" style="font: 650 7.2px var(--mono)">15</text>`),
  /* Avanzar 30 s: la misma, en espejo. */
  adelante30: S(`<path d="M18.8 9.2A7.6 7.6 0 1 0 19.4 13" ${st}/><path d="M19.4 4.8v4.6h-4.6" ${st}/><text x="11.6" y="15.6" text-anchor="middle" fill="currentColor" stroke="none" style="font: 650 7.2px var(--mono)">30</text>`),
  /* Realce de voz: cinco barras de forma de onda. */
  voz: S(`<path d="M4 10v4M8 7v10M12 4.5v15M16 7v10M20 10v4" ${st}/>`),
};

/* La estrella otra vez, pero como máscara de CSS.
 *
 * Sale de `I.estrella` —de la MISMA cadena, no de una copia a mano— porque el
 * icono de la aplicación ya enseñó lo que cuesta tener una geometría en dos
 * sitios. Aquí no hay dos: hay una, y esto la envuelve.
 *
 * Para qué: en una lista larga las estrellas en reposo no pueden ser cinco
 * botones con su SVG cada uno. Medido, eso son 2 KB por fila —1,7 MB en el
 * capítulo del diario de Favoritos, con sus 854 canciones: casi tanto como el
 * índice comprimido de la biblioteca entera—. Como máscara repetida, la marca
 * de una fila cuesta un atributo de estilo y ni un solo nodo. Las estrellas de
 * verdad, las que se pueden pulsar, solo se montan en la fila señalada.
 *
 * Tres cosas hay que cambiarle al icono, y las tres tienen su motivo:
 *
 * RELLENO. En una máscara, lo blanco es lo que se ve: si solo se pinta de
 * blanco el `stroke`, la máscara es el contorno y las estrellas salen HUECAS,
 * que es justo lo contrario de lo que quiere decir una nota puesta. El icono
 * lleva `fill="none"` en el `<svg>` porque el relleno se lo pone el CSS cuando
 * la estrella está dada; aquí ese papel lo hace este relleno blanco.
 *
 * ENCUADRE. La máscara se repite en baldosas del ancho de una estrella para
 * que salgan --n seguidas, y esa baldosa mide lo que ocupa cada botón (17 px
 * con su hueco), no lo que ocupa el dibujo (12 px). Si se dejara el `viewBox`
 * de 24×24, el dibujo se estiraría a la baldosa entera y la marca en reposo
 * saldría MÁS GRANDE que las estrellas pulsables: al pasar el ratón, encogían.
 * Con el `viewBox` ensanchado a 34×32 —los mismos 24×24 con el aire que le
 * sobra alrededor— el dibujo cae a la misma escala que un SVG de 12 px.
 *
 * Y el aire NO va repartido a partes iguales: 4 unidades a la izquierda y 6 a
 * la derecha. El botón mide 16 px y el hueco 1, así que su estrella queda
 * centrada en el píxel 8 de un paso de 17, no en el 8,5. Con el reparto
 * simétrico la marca salía un píxel a la derecha de las estrellas pulsables, y
 * las cinco daban un saltito al señalar la fila.
 *
 * XMLNS. Un `data:` URI se carga como documento suelto, no como trozo de la
 * página, así que necesita declarar su espacio de nombres o no se dibuja. */
const CAJA_MARCA = 'viewBox="-4 -4 34 32"';

export const MARCA_ESTRELLA = `url("data:image/svg+xml,${
  encodeURIComponent(
    I.estrella
      .replace('<svg ', '<svg xmlns="http://www.w3.org/2000/svg" ')
      .replace('viewBox="0 0 24 24"', CAJA_MARCA)
      .replace('fill="none"', 'fill="#fff"')
      .replace(/currentColor/g, '#fff'))
    .replace(/'/g, '%27').replace(/"/g, '%22')}")`;
