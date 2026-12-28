/* Motor de reproducción.
 *
 * Dos <audio> que se turnan («ping-pong»): mientras uno suena, el otro ya tiene
 * cargada la pista siguiente. Al terminar, se intercambian los papeles y no hay
 * hueco entre canciones — que es el fallo que se nota de inmediato en un
 * reproductor y el que más cuesta arreglar a posteriori.
 *
 * Se sirve el fichero original por el proxy del backend. Chrome reproduce FLAC
 * nativo, así que no hay transcodificación: ni CPU en el NAS, ni latencia de
 * arranque, ni pérdida de calidad. Si algún día entra un formato que el
 * navegador no sepa, saltará el 'error' del elemento y se avisa.
 *
 * La cola guarda el orden original y, aparte, un recorrido barajado. Barajar no
 * reordena la cola: cambia por dónde se pasa. Así al quitar el aleatorio se
 * vuelve al orden del disco sin haberlo perdido.
 */

import { state, emit, artistLabel, anotarEscuchaEnIndice } from './store.js';
import { audioUrl, imgUrl, avisarEscucha, avisarTiempoEscucha } from './api.js';
import { toast } from './ui.js';
import { texto, plural } from './idiomas.js';
import {
  radio, temporizador, retrasoAlReanudar, vecina, leer as leerRadio,
  guardar as persistirRadio, calcularFinTemporizador,
  segundosDeMinutos, planDeReintento, revisionDeTemporizador,
  retrasoEfectivo as retrasoEfectivoPuro, acumularEscucha,
  volumenEmisora, MINUTOS_DIRECTO_DEFECTO,
} from './radio-motor.js';
import { radioApi, urlFlujo, urlLogo } from './radio-api.js';
import {
  podcast, esEscuchado, siguienteDeCola, calcularSalto,
  SALTO_ATRAS, SALTO_ADELANTE, INTERVALO_POSICION_MS, INTERVALO_TIEMPO_MS,
  ESPERA_GUARDAR_SALTO_MS,
} from './podcasts-motor.js';
import { podcastApi, urlAudioEpisodio, urlPortada } from './podcasts-api.js';
import { PASO_RETRASO } from './atajos.js';
import { ajustesAhora } from './config.js';

// El estado de radio, podcast y del temporizador vive en sus motores; se
// reexporta para que la barra y las vistas los lean desde el motor, como
// `player`.
export { radio, temporizador, podcast };

/* Lo que sobrevive a cerrar la pestaña se guarda en dos sitios a propósito.
 *
 * `gb-player` es pequeño —mandos, posición y segundo— y se escribe a menudo:
 * cada pocos segundos mientras suena. `gb-cola` es la cola entera y solo se
 * escribe cuando la cola cambia, que es raro. Si estuvieran juntos habría que
 * serializar miles de claves cada vez que avanza el reloj, y eso se nota. */
const GUARDA = 'gb-player';
const GUARDA_COLA = 'gb-cola';

/* Cadencia del sondeo de estado de la emisora mientras suena (radio-motor). */
const SONDO_MS = 5000;
/* Margen desde el último cambio antes de guardar el volumen en el servidor. */
const GUARDA_VOLUMEN_MS = 1000;
/* Tope del temporizador 'fin' en radio si el título no cambia. */
const FIN_RADIO_MS = 10 * 60000;
/* Cada cuánto se avisa al servidor de los segundos de música oídos en lauds. */
const INTERVALO_TIEMPO_MUSICA_MS = 60000;
/* Tope de lo pendiente si el servidor no lo acepta: el mismo máximo por aviso que
 * admite POST /api/escucha/tiempo, para que el reenvío no crezca sin fin. */
const TOPE_TIEMPO_MUSICA_S = 3600;

export const player = {
  cola: [],            // pistas en su orden natural
  orden: [],           // índices por los que se pasa (barajado o no)
  pos: -1,             // posición dentro de `orden`
  origen: null,        // {tipo:'album'|'playlist'|…, key, titulo} de dónde salió
  sonando: false,
  aleatorio: false,
  repetir: 'no',       // 'no' | 'todo' | 'una'
  volumen: 1,
  silencio: false,
  t: 0,                // segundo actual
  dur: 0,
};

/* --- detector de escuchas ---
 *
 * Cuándo una pista cuenta como escuchada. Es una fábrica pura —sin DOM y sin
 * red— para poder probarla sin navegador; engine.js solo la alimenta con los
 * eventos del <audio> y avisa al servidor a través de api.js. */
export const ESCUCHA = {
  proporcion: 0.9,     // 90 % de la duración
  segundosLarga: 240,  // 4 min: tope para las pistas largas
  saltoMax: 3,         // s: un avance mayor no cuenta como escucha
};

/* nuevoIdPasada son 16 bytes de azar en 32 cifras hexadecimales; si el
 * navegador no trae crypto, fecha y azar en base 36. crypto.randomUUID NO se
 * usa: exige contexto seguro y lauds va por http en la red local. Todo el
 * identificador cumple [A-Za-z0-9_-], que es lo que valida el servidor. */
function nuevoIdPasada() {
  const c = globalThis.crypto;
  if (c && typeof c.getRandomValues === 'function') {
    const bytes = new Uint8Array(16);
    c.getRandomValues(bytes);
    let hex = '';
    for (const b of bytes) hex += b.toString(16).padStart(2, '0');
    return hex;
  }
  return Date.now().toString(36) + '-' + Math.random().toString(36).slice(2, 14);
}

/* crearRegistroDeEscuchas devuelve el detector. `alContar(key, id)` se invoca
 * una sola vez por pasada que cumple el umbral. */
export function crearRegistroDeEscuchas(alContar) {
  let activa = false;
  let terminada = false;
  let clave = null;
  let id = null;
  let durS = 0;
  let oidoS = 0;
  let ultimo = 0;
  let avisada = false;

  // comprobar dispara alContar al cruzar el umbral, una sola vez por pasada.
  function comprobar() {
    if (!activa || avisada || !(durS > 0) || !isFinite(durS)) return;
    if (oidoS >= Math.min(ESCUCHA.proporcion * durS, ESCUCHA.segundosLarga)) {
      avisada = true;
      alContar(clave, id);
    }
  }

  return {
    /* empezar abre una pasada para `pista` (usa pista.k). Si ya hay una de la
     * misma pista sin terminar —seguir tras una pausa—, no la toca; si es otra
     * o la anterior terminó, abre una nueva con un id nuevo. */
    empezar(pista, durS0) {
      if (!pista) return;
      const k = pista.k;
      if (activa && !terminada && clave === k) return;
      const dur = (typeof durS0 === 'number' && isFinite(durS0) && durS0 > 0)
        ? durS0
        : (pista.d ? pista.d / 1000 : 0);
      activa = true;
      terminada = false;
      clave = k;
      id = nuevoIdPasada();
      durS = dur;
      oidoS = 0;
      ultimo = 0;
      avisada = false;
      comprobar();
    },

    // duracion fija o corrige la duración de la pasada (loadedmetadata).
    duracion(dur) {
      if (typeof dur === 'number' && isFinite(dur) && dur > 0) {
        durS = dur;
        comprobar();
      }
    },

    // avanzar integra el tiempo oído desde el último timeupdate.
    avanzar(tS) {
      if (!activa) return;
      const delta = tS - ultimo;
      if (delta > 0 && delta <= ESCUCHA.saltoMax) oidoS += delta;
      ultimo = tS;
      comprobar();
    },

    // terminar cierra la pasada al acabarse la pista y cuenta si no lo hizo.
    terminar() {
      if (!activa) return;
      terminada = true;
      if (!avisada) {
        avisada = true;
        alContar(clave, id);
      }
    },

    // descartar olvida la pasada sin contar (parada o pista quitada).
    descartar() {
      activa = false;
      terminada = true;
    },
  };
}

let a = null, b = null;      // los dos elementos
let activo = null;           // el que suena
let precargado = -1;         // índice de `orden` que tiene cargado el inactivo
let tickRaf = 0;
let ultimoGuardado = 0;      // para no escribir el segundo en cada latido
let registro = null;         // detector de escuchas, creado en init()
let ultimaEscucha = null;    // última pasada enviada: {key, id, terminada}

// --- estado de ejecución de la radio ---
let sondeo = 0;              // setInterval del sondeo de estado
let reintento = 0;           // fallos seguidos del flujo de radio
let reintentoTimer = 0;      // setTimeout de la reconexión
let volumenTimer = 0;        // guardado diferido del volumen de la emisora
let temporizadorTimer = 0;   // setInterval de revisión del temporizador
let pausaReloj = 0;          // `disponible` creciendo en pausa, sin red
let finRadioTimer = 0;       // tope de 10 min del temporizador 'fin' en radio
let escuchadoAcumulado = 0;  // ms de radio oídos antes del tramo en curso
let situarPendiente = null;  // {el, fn} del currentTime pendiente tras cargar
let radioSegundoEmitido = -1; // segundo entero de tiempoEscuchado() ya emitido en pl-tiempo

// --- estado de ejecución del podcast ---
let podcastGuardarTimer = 0; // guardado temporizado tras saltos seguidos
let podcastPosTimer = 0;     // setInterval del guardado de posición
let podcastTiempoTimer = 0;  // setInterval del POST de tiempo escuchado
let podcastSeq = 0;          // descarta episodios que se pidieron y ya no tocan
let podcastUltimoT = 0;      // segundo del último timeupdate, para el tiempo oído
let podcastSegundosPendientes = 0;  // segundos aún sin mandar a /tiempo
let musicaUltimoT = 0;              // segundo del último timeupdate de música
let musicaSegundosPendientes = 0;   // segundos de música oídos aún sin mandar
let musicaUltimoEnvio = 0;          // Date.now() del último aviso de tiempo
let ctxAudio = null;         // AudioContext del realce, creado al activarlo
let nodoFuente = null;       // MediaElementSource del <audio> en modo podcast
let nodoRealce = null;       // {pasoAlto, pico, compresor} de la cadena

// ------------------------------------------------------------------ arranque

export function init() {
  registro = crearRegistroDeEscuchas(anotarEscucha);
  a = crearAudio();
  b = crearAudio();
  activo = a;
  const g = leerGuardado();
  player.volumen = g.volumen != null ? g.volumen : 1;
  player.aleatorio = !!g.aleatorio;
  player.repetir = g.repetir || 'no';
  aplicarVolumen();
  registrarSistema();
  // Al volver a la pestaña se retoma el pintado fino; al irse, se apaga.
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) { cancelAnimationFrame(tickRaf); guardar(); enviarTiempoMusica(); }
    else if (player.sonando) latir();
  });
  /* Al cerrar hay que dejar apuntado el segundo exacto. `pagehide` es el
   * único que dispara de verdad en Safari de iOS, donde la pestaña no se
   * cierra: se congela. */
  window.addEventListener('pagehide', () => {
    guardar(); reenviarEscucha(); enviarTiempoMusica();
    if (podcast.activa) { guardarPosicionPodcast(); enviarTiempoPodcast(); }
  });
}

function crearAudio() {
  const el = new Audio();
  el.preload = 'auto';
  el.crossOrigin = 'use-credentials';
  el.addEventListener('ended', alTerminar);
  el.addEventListener('error', alFallar);
  /* timeupdate es la fuente de verdad del tiempo, no el rAF: el navegador
   * congela rAF en las pestañas de fondo y entonces ni avanzaría la barra ni
   * —lo importante— se precargaría la pista siguiente, que es justo cuando más
   * falta hace porque el usuario está en otra pestaña. Dispara unas 4 veces por
   * segundo incluso de fondo. El rAF solo se usa para pintar más fino cuando
   * la pestaña está a la vista. */
  el.addEventListener('timeupdate', () => { if (el === activo) refrescarTiempo(); });
  el.addEventListener('play', () => {
    if (el !== activo) return;
    if (radio.activa) {
      radio.sonando = true;
      estadoSistema('playing');
      emit('pl-estado'); return;
    }
    if (podcast.activa) {
      podcast.sonando = true;
      podcast.conexion = 'sonando';
      if (!podcast.desde) podcast.desde = Date.now();
      if (ctxAudio && ctxAudio.state === 'suspended') ctxAudio.resume().catch(() => { });
      estadoSistema('playing');
      emit('pl-podcast');
      emit('pl-estado');
      return;
    }
    marcar(true);
    registro.empezar(actual(), player.dur);
  });
  el.addEventListener('pause', () => {
    if (el !== activo) return;
    if (radio.activa) {
      radio.sonando = false;
      estadoSistema('paused');
      emit('pl-estado'); return;
    }
    if (podcast.activa) {
      podcast.sonando = false;
      estadoSistema('paused');
      guardarPosicionPodcast();
      emit('pl-podcast');
      emit('pl-estado');
      return;
    }
    enviarTiempoMusica();
    marcar(false);
  });
  /* La reconexión de la radio: `waiting` avisa de que se quedó sin datos y
   * `playing` de que volvió; `playing` reinicia el contador de reintentos. */
  el.addEventListener('waiting', () => {
    if (el !== activo || !radio.activa) return;
    radio.conexion = 'reconectando';
    emit('pl-radio');
  });
  el.addEventListener('playing', () => {
    if (el === activo) { fallosSeguidos = 0; colaRestaurada = false; }
    if (el !== activo || !radio.activa) return;
    reintento = 0;
    radio.conexion = 'sonando';
    emit('pl-radio');
  });
  el.addEventListener('loadedmetadata', () => {
    if (el !== activo) return;
    if (radio.activa) { emit('pl-tiempo'); return; }
    if (podcast.activa) {
      if (el.duration && isFinite(el.duration)) podcast.dur = el.duration;
      emit('pl-tiempo');
      emit('pl-podcast');
      return;
    }
    player.dur = el.duration || (actual() ? actual().d / 1000 : 0);
    registro.duracion(player.dur);
    emit('pl-tiempo');
  });
  return el;
}

/* Vacía un `<audio>` de verdad: pausa, quita el src y —lo que se olvidaba—
 * borra `dataset.url`, que es lo que usa la precarga para saber qué tiene
 * cargado. Sin ese borrado, tras vaciar, `precargarSiguiente` creía que el
 * elemento seguía con la pista y no volvía a pedirla: silencio al terminar. */
function vaciar(el) {
  if (!el) return;
  el.pause();
  el.removeAttribute('src');
  delete el.dataset.url;
  el.load();
}

/* Deja puesto el segundo de la pista cuando el elemento sepa cuánto dura.
 * `{once:true}` no basta: el listener se guarda para poder quitarlo si antes
 * se entra en radio, porque si no el `loadedmetadata` del flujo haría
 * `currentTime = player.t` sobre la emisora. */
function situarAlCargar(el, segundo) {
  quitarSituar();
  const fn = () => { try { el.currentTime = segundo; } catch { } };
  situarPendiente = { el, fn };
  el.addEventListener('loadedmetadata', fn, { once: true });
}
function quitarSituar() {
  if (!situarPendiente) return;
  situarPendiente.el.removeEventListener('loadedmetadata', situarPendiente.fn);
  situarPendiente = null;
}

// Limpia la ficha del centro multimedia al no haber ya música que anunciar.
function limpiarFichaSistema() {
  if (!('mediaSession' in navigator)) return;
  try { navigator.mediaSession.metadata = null; } catch { }
}

// Suma al tiempo oído el tramo en curso y lo cierra (pausa, corte o relevo).
function cerrarTramoEscucha() {
  escuchadoAcumulado = acumularEscucha(escuchadoAcumulado, radio.desde, Date.now());
  radio.desde = 0;
}

/* Milisegundos de radio oídos de la emisora actual: lo acumulado entre seeks,
 * reanudaciones y reconexiones más el tramo en curso. En pausa no crece. */
export function tiempoEscuchado() {
  return acumularEscucha(escuchadoAcumulado, radio.desde, Date.now());
}

/* El retraso efectivo ahora mismo: el pedido si suena, el de reanudar si está
 * en pausa. Lo usa la barra de directo para no quedarse con el valor congelado. */
export function retrasoEfectivo() {
  return retrasoEfectivoPuro(
    radio.sonando, radio.retraso, radio.pausadaEn, Date.now(), disponibleMax());
}

function leerGuardado() {
  try { return JSON.parse(localStorage.getItem(GUARDA)) || {}; } catch { return {}; }
}
function guardar() {
  try {
    localStorage.setItem(GUARDA, JSON.stringify({
      volumen: player.volumen, aleatorio: player.aleatorio, repetir: player.repetir,
      pos: player.pos, t: player.t, origen: player.origen,
    }));
  } catch { }
  ultimoGuardado = Date.now();
}

/* Avisa al servidor y recuerda la última pasada para poder reenviarla en
 * pagehide si su petición no llegó bien. El índice en memoria se pone al día en
 * el acto. Primero la llamada al servidor y luego el aviso a la interfaz, como
 * en `valorar`: al revés, un escuchador de `escucha` que lance impediría que la
 * escucha llegara a Plex. */
function anotarEscucha(key, id) {
  const t = anotarEscuchaEnIndice(key, Math.floor(Date.now() / 1000));
  const pendiente = { key, id, terminada: false };
  ultimaEscucha = pendiente;
  avisarEscucha(key, id).then((bien) => { pendiente.terminada = bien; });
  if (t) emit('escucha', t);
}

function reenviarEscucha() {
  if (ultimaEscucha && !ultimaEscucha.terminada) {
    avisarEscucha(ultimaEscucha.key, ultimaEscucha.id);
  }
}

/* La cola se guarda por claves, no por objetos: las pistas ya están en el
 * índice que el navegador tiene en memoria, así que repetirlas aquí serían
 * megabytes para nada. Si no cabe —una cola de 36.000 pistas son medio mega de
 * texto— se guarda solo la que suena, que es lo que de verdad se echa en falta
 * al volver. */
function guardarCola() {
  const claves = player.cola.map(t => t.k);
  const paquete = { claves, orden: player.orden };
  try {
    localStorage.setItem(GUARDA_COLA, JSON.stringify(paquete));
  } catch {
    try {
      const t = actual();
      if (t) localStorage.setItem(GUARDA_COLA, JSON.stringify({ claves: [t.k], orden: [0], recortada: true }));
      else localStorage.removeItem(GUARDA_COLA);
    } catch { }
  }
  guardar();
}

/* Rehace la última reproducción al abrir. Deja la pista cargada y en el
 * segundo en que se quedó, pero EN PAUSA: los navegadores no dejan sonar sin
 * un gesto previo, y aunque dejaran, abrir una pestaña no es pedir música.
 *
 * Se llama desde main.js cuando el índice ya está en memoria, porque la cola
 * está guardada por claves y hasta entonces no hay con qué resolverlas. */
export function restaurar() {
  const guardada = leerRadio(localStorage);
  const ajustes = ajustesAhora();
  /* El módulo apagado manda: si `radioActivo` está apagado no se rehace la
   * radio aunque quede en `gb-radio`. Con los ajustes aún sin leer (null) se
   * rehace y, si llegan apagados, el escuchador de `lauds:ajustes` sale. */
  const rehacerRadio = !!(guardada && guardada.emisora && !(ajustes && !ajustes.radioActivo));

  /* Primero la cola de música: tiene que quedar aunque se entre en radio, para
   * que al salir de ella el play encuentre algo que poner. */
  const colaHecha = player.cola.length ? false : restaurarCola();
  if (rehacerRadio) { restaurarRadio(guardada); return true; }
  /* El podcast se rehace en pausa y sin gesto, como la radio; va después de la
   * música para que su cola ya esté. */
  restaurarPodcast();
  return colaHecha;
}

/* Rehace la cola de música si no hay ninguna (radio-motor). */
function restaurarCola() {
  if (player.cola.length) return false;         // ya hay algo sonando
  let g, c;
  try {
    g = JSON.parse(localStorage.getItem(GUARDA)) || {};
    c = JSON.parse(localStorage.getItem(GUARDA_COLA)) || {};
  } catch { return false; }
  if (!Array.isArray(c.claves) || !c.claves.length) return false;

  /* Las pistas que ya no estén en la biblioteca se caen, y con ellas sus
   * huecos en el recorrido: si no, `orden` apuntaría a posiciones movidas. */
  const cola = [], viejoANuevo = new Map();
  c.claves.forEach((k, i) => {
    const t = state.byKey.get(k);
    if (t && t.p) { viejoANuevo.set(i, cola.length); cola.push(t); }
  });
  if (!cola.length) return false;

  /* La posición guardada indexa el recorrido VIEJO. Al caerse pistas, el
   * recorrido se acorta y esa posición dejaría de señalar la misma canción,
   * así que se recuenta: cuántas de las anteriores han sobrevivido. Si la que
   * sonaba es de las que faltan, cae en la siguiente que quede, que es lo
   * razonable. */
  const ordenViejo = Array.isArray(c.orden) ? c.orden : c.claves.map((_, i) => i);
  const posVieja = Math.max(0, g.pos | 0);
  const orden = [];
  let pos = 0;
  ordenViejo.forEach((i, j) => {
    const nuevo = viejoANuevo.get(i);
    if (nuevo == null) return;
    if (j < posVieja) pos++;
    orden.push(nuevo);
  });
  if (!orden.length) return false;

  player.cola = cola;
  player.orden = orden;
  player.pos = Math.min(pos, orden.length - 1);
  player.origen = g.origen || null;

  const t = actual();
  if (!t) { player.cola = []; player.orden = []; player.pos = -1; return false; }

  const url = audioUrl(t.p);
  activo.src = url;
  activo.dataset.url = url;   // relativa, igual que en cargarYSonar
  aplicarVolumen();
  player.dur = t.d ? t.d / 1000 : 0;
  player.t = Math.max(0, Math.min(+g.t || 0, player.dur ? player.dur - 1 : 0));
  player.sonando = false;
  colaRestaurada = true;
  /* El segundo no se puede poner hasta que el elemento sepa cuánto dura; con
   * `preload='auto'` los metadatos llegan solos, sin que nadie pulse nada. */
  if (activo.readyState >= 1) { try { activo.currentTime = player.t; } catch { } }
  else situarAlCargar(activo, player.t);

  state.playing = t;
  emit('pl-pista');
  emit('pl-cola');
  emit('pl-estado');
  emit('pl-tiempo');
  ponerFicha(t);
  return true;
}

// ------------------------------------------------------------------- consulta

export function actual() {
  const i = player.orden[player.pos];
  return i == null ? null : player.cola[i];
}

export function siguienteIdx() {
  if (!player.cola.length) return -1;
  if (player.repetir === 'una') return player.pos;
  if (player.pos + 1 < player.orden.length) return player.pos + 1;
  return player.repetir === 'todo' ? 0 : -1;
}

export function haySiguiente() { return siguienteIdx() >= 0; }
export function hayAnterior() { return player.pos > 0 || player.t > 3; }

// Pistas de la cola en el orden en que van a sonar, desde la actual.
export function porSonar() {
  const out = [];
  for (let i = player.pos + 1; i < player.orden.length; i++) out.push(player.cola[player.orden[i]]);
  return out;
}

// -------------------------------------------------------------------- mandos

/* Qué posición ocupa `pistas[desde]` una vez quitadas las pistas sin fichero.
 * Se cuenta en vez de buscarla: una playlist puede repetir una canción, y buscar
 * el objeto devolvería siempre la primera aparición. */
export function posicionEntreValidas(pistas, desde) {
  const pedida = pistas[desde];
  if (!pedida || !pedida.p) return 0;
  return pistas.slice(0, desde).filter(t => t && t.p).length;
}

/* Poner a sonar una lista. `desde` es el índice dentro de la lista, no del
 * recorrido: si está el aleatorio puesto, esa pista suena la primera igualmente
 * y el resto se baraja detrás. Es lo que se espera al pulsar una canción.
 *
 * `barajarDeCero` es el caso distinto: el botón Aleatorio de una ficha, que no
 * pide una pista concreta sino "empieza a barajar desde el principio". Ahí
 * `desde` deja de mandar y la primera en sonar sale del sorteo junto con el
 * resto — ver el porqué dentro de la función. */
export function reproducir(pistas, desde = 0, origen = null, { barajarDeCero = false } = {}) {
  if (radio.activa) salirDeRadio({ recargar: false });
  if (podcast.activa) salirDePodcast({ recargar: false });
  const validas = pistas.filter(t => t && t.p);
  if (!validas.length) { toast(texto('motor.sinFichero'), { error: true }); return; }
  let inicio;
  if (barajarDeCero && player.aleatorio && validas.length > 1) {
    /* Empezar de cero con el aleatorio puesto: la primera en sonar tiene que
     * salir del sorteo, no ser la pedida. Si se dejara la pedida delante —que
     * es lo correcto en `alternarAleatorio`, donde ya suena algo y no se puede
     * cortar lo que se está oyendo— el botón Aleatorio de una ficha empezaría
     * siempre por la primera pista de la lista y solo barajaría el resto. */
    inicio = Math.floor(Math.random() * validas.length);
  } else {
    inicio = posicionEntreValidas(pistas, desde);
  }
  player.cola = validas;
  player.origen = origen;
  rehacerOrden(inicio);
  cargarYSonar();
  guardarCola();
  emit('pl-cola');
}

export function reproducirDesdeCola(posEnOrden) {
  if (radio.activa) salirDeRadio({ recargar: false });
  if (podcast.activa) salirDePodcast({ recargar: false });
  if (posEnOrden < 0 || posEnOrden >= player.orden.length) return;
  player.pos = posEnOrden;
  cargarYSonar();
}

export function encolar(pistas, siguiente = false) {
  const validas = pistas.filter(t => t && t.p);
  if (!validas.length) return;
  if (!player.cola.length) return reproducir(validas, 0, null);
  const base = player.cola.length;
  player.cola.push(...validas);
  const nuevos = validas.map((_, i) => base + i);
  if (siguiente) player.orden.splice(player.pos + 1, 0, ...nuevos);
  else player.orden.push(...nuevos);
  precargado = -1;
  guardarCola();
  emit('pl-cola');
  toast(siguiente
    ? plural('motor.pistasContinuacion', validas.length)
    : plural('motor.pistasCola', validas.length));
}

export function quitarDeCola(posEnOrden) {
  if (posEnOrden <= player.pos || posEnOrden >= player.orden.length) return;
  player.orden.splice(posEnOrden, 1);
  precargado = -1;
  guardarCola();
  emit('pl-cola');
}

/* Quita de lo que queda por sonar las pistas cuyas claves se han borrado del
 * disco. La que suena y las ya sonadas se quedan: no se pueden volver a pedir,
 * pero tampoco estorban. */
export function quitarPistasDeCola(claves) {
  const borradas = new Set([...claves].map(String));
  const antes = player.orden.length;
  player.orden = player.orden.filter((idx, pos) => pos <= player.pos || !borradas.has(String(player.cola[idx]?.k)));
  if (player.orden.length === antes) return;
  precargado = -1;
  guardarCola();
  emit('pl-cola');
}

/* Si está sonando (cola de música, no radio ni podcast) una pista de las claves
 * borradas, pasa a la siguiente que quede sin estar borrada, o para. Ignora a
 * propósito el repetir «una»/«todo»: repetir una pista que ya no existe no
 * tiene sentido. Devuelve true si actuó. */
export function saltarPistasBorradas(claves) {
  if (radio.activa || podcast.activa) return false;
  const borradas = new Set([...claves].map(String));
  const t = actual();
  if (!t || !borradas.has(String(t.k))) return false;
  for (let i = player.pos + 1; i < player.orden.length; i++) {
    const candidata = player.cola[player.orden[i]];
    if (candidata && !borradas.has(String(candidata.k))) {
      player.pos = i;
      cargarYSonar();
      return true;
    }
  }
  parar();
  return true;
}

/* Remapea la cola tras una operación de edición: cambia cada pista vieja por
 * la nueva que devuelve `nuevoDe` (vieja → pista nueva o null). El audio no se
 * corta si el fichero no cambió; si cambió, recarga la ruta nueva y —si estaba
 * sonando— reanuda en la misma posición. La usa edicion-remapeo.js. Devuelve
 * cuántas cambió. */
export function remapearCola(nuevoDe) {
  let cambios = 0;
  for (let i = 0; i < player.cola.length; i++) {
    const vieja = player.cola[i];
    const nueva = vieja && nuevoDe(vieja);
    if (!nueva || nueva === vieja || String(nueva.k) === String(vieja.k)) continue;
    player.cola[i] = nueva;
    cambios++;
  }
  if (!cambios) return 0;
  precargado = -1;
  const t = actual();
  state.playing = t;
  if (t && activo) {
    const url = audioUrl(t.p);
    if (activo.dataset.url !== url) {
      // Cambiar el `src` deja el elemento cargando y en pausa; si estaba
      // sonando, se reanuda en el segundo en que estaba (mismo manejo de
      // bloqueo que `cargarYSonar`). Si el fichero no cambió no se toca: el
      // audio sigue tal cual.
      const sonaba = !activo.paused;
      const segundo = player.t;
      activo.src = url;
      activo.dataset.url = url;
      aplicarVolumen();
      player.dur = t.d ? t.d / 1000 : 0;
      if (activo.readyState >= 1) { try { activo.currentTime = segundo; } catch { } }
      else situarAlCargar(activo, segundo);
      if (sonaba) activo.play().catch(avisarBloqueo);
    }
  }
  guardarCola();
  if (t) ponerFicha(t);
  emit('pl-pista');
  emit('pl-cola');
  precargarSiguiente();
  return cambios;
}

export function alternar() {
  if (radio.activa) { alternarRadio(); return; }
  if (podcast.activa) { alternarPodcast(); return; }
  if (!actual()) return;
  // Con el elemento en error, play() rechaza sin más: hay que volver a cargarlo.
  if (activo.paused && activo.error) { cargarYSonar(); return; }
  if (activo.paused) activo.play().catch(avisarBloqueo);
  else activo.pause();
}

export function siguiente(porUsuario = true) {
  if (radio.activa) { emisoraVecina(1); return; }
  if (podcast.activa) { siguientePodcast(); return; }
  const i = siguienteIdx();
  if (i < 0) { parar(); return; }
  // Repetir una, si lo pide el usuario, se entiende como «pasa de verdad».
  if (porUsuario && player.repetir === 'una' && player.pos + 1 < player.orden.length) {
    player.pos++;
  } else {
    player.pos = i;
  }
  cargarYSonar();
}

export function anterior() {
  if (radio.activa) { emisoraVecina(-1); return; }
  if (podcast.activa) { anteriorPodcast(); return; }
  // Como en cualquier reproductor: si ya sonó un rato, vuelve al principio.
  if (player.t > 3 || player.pos === 0) { buscar(0); return; }
  player.pos--;
  cargarYSonar();
}

export function buscar(segundos) {
  if (radio.activa) { moverRetraso(segundos); return; }
  if (!activo) return;
  if (podcast.activa) {
    const dur = podcast.dur || (isFinite(activo.duration) ? activo.duration : 0);
    activo.currentTime = Math.max(0, dur > 0 ? Math.min(segundos, dur) : segundos);
    podcast.pos = activo.currentTime;
    posicionSistema();
    emit('pl-tiempo');
    return;
  }
  if (!isFinite(activo.duration)) return;
  activo.currentTime = Math.max(0, Math.min(segundos, activo.duration));
  player.t = activo.currentTime;
  emit('pl-tiempo');
}

export function ponerVolumen(v) {
  if (radio.activa && radio.emisora) {
    // El servidor exige un volumen de emisora entre 0.05 y 1.
    radio.emisora.volumen = Math.max(0.05, Math.min(1, v));
    // Subir el volumen en radio también quita el silencio, como en música.
    player.silencio = false;
    aplicarVolumen();
    guardarVolumenDiferido();
    emit('pl-estado');
    return;
  }
  player.volumen = Math.max(0, Math.min(1, v));
  player.silencio = player.volumen === 0;
  aplicarVolumen(); guardar(); emit('pl-estado');
}

export function alternarSilencio() {
  player.silencio = !player.silencio;
  if (!player.silencio && player.volumen === 0) player.volumen = 0.6;
  aplicarVolumen(); guardar(); emit('pl-estado');
}

export function alternarAleatorio() {
  if (radio.activa) return;
  player.aleatorio = !player.aleatorio;
  const act = player.orden[player.pos];
  rehacerOrden(act != null ? act : 0);
  precargado = -1;
  guardarCola(); emit('pl-cola'); emit('pl-estado');
}

export function ciclarRepetir() {
  if (radio.activa) return;
  player.repetir = player.repetir === 'no' ? 'todo' : player.repetir === 'todo' ? 'una' : 'no';
  precargado = -1;
  guardar(); emit('pl-estado');
}

/* Parar tiene dos sentidos muy distintos y confundirlos costaba la memoria de
 * la reproducción.
 *
 * Cuando se acaba la cola —o falla la última pista— no hay que vaciar nada: el
 * disco sigue puesto, simplemente ha terminado. Se rebobina al principio y se
 * queda esperando, que es lo que hace cualquier reproductor y lo que permite
 * que al volver mañana siga ahí lo último que escuchaste. Vaciar aquí era el
 * fallo: escuchar un disco entero —la forma más normal de acabar— borraba justo
 * lo que había que recordar.
 *
 * Cuando para el usuario a propósito (el botón de stop del centro multimedia),
 * eso sí es «quita esto»: se vacía la cola y se olvida lo guardado. */
export function parar(porUsuario = false) {
  if (radio.activa) { salirDeRadio(); return; }
  if (podcast.activa) { pararPodcast(); return; }
  if (a) a.pause();
  if (b) b.pause();
  player.sonando = false;
  if (porUsuario) registro.descartar();

  if (!porUsuario && player.cola.length) {
    player.t = 0;
    if (activo) { try { activo.currentTime = 0; } catch { } }
    guardar();
    emit('pl-tiempo'); emit('pl-estado');
    return;
  }

  vaciar(a);
  vaciar(b);
  player.cola = []; player.orden = []; player.pos = -1;
  player.t = 0; player.dur = 0;
  precargado = -1;
  try { localStorage.removeItem(GUARDA_COLA); } catch { }
  guardar();
  emit('pl-cola'); emit('pl-estado');
}

// -------------------------------------------------------------------- radio

/* Segundos de pausa en directo que se guardan, del ajuste del servidor. */
function disponibleMax() {
  const a = ajustesAhora();
  const min = a && a.radioMinutosDirecto != null
    ? Number(a.radioMinutosDirecto) : MINUTOS_DIRECTO_DEFECTO;
  return segundosDeMinutos(min);
}

/* La emisora activa en `gb-radio`, para rehacerla al volver a la pestaña. */
function guardarRadio() {
  if (!radio.activa || !radio.emisora) return;
  persistirRadio(localStorage, {
    id: radio.emisora.id, emisora: radio.emisora, retraso: radio.retraso,
  });
}

/* El volumen se guarda en local al momento y en el servidor 1 s después del
 * último cambio, para no lanzar un PUT por cada paso del mando. */
function guardarVolumenDiferido() {
  const em = radio.emisora;
  if (!em) return;
  guardarRadio();
  clearTimeout(volumenTimer);
  volumenTimer = setTimeout(() => {
    radioApi.cambiar(em.id, { volumen: em.volumen })
      .catch((err) => toast(texto('ui.errorGuardar', { error: err.message }), { error: true }));
  }, GUARDA_VOLUMEN_MS);
}

/* Poner el flujo de la emisora con el retraso pedido, en el activo. Cualquier
 * reconexión pendiente se cancela: este flujo es el que vale. */
function ponerFlujoRadio() {
  const em = radio.emisora;
  if (!em || !activo) return;
  clearTimeout(reintentoTimer); reintentoTimer = 0;
  const src = urlFlujo(em.id, radio.retraso);
  activo.src = src;
  activo.dataset.url = src;
  aplicarVolumen();
  radio.sonando = true;
  // El tramo anterior se cierra y este empieza: el tiempo oído se acumula.
  cerrarTramoEscucha();
  radio.desde = Date.now();
  radio.conexion = 'conectando';
  activo.play().catch(avisarBloqueo);
}

function arrancarSondeo() {
  pararSondeo();
  if (!radio.activa || !radio.sonando || !radio.emisora) return;
  sondear();
  sondeo = setInterval(sondear, SONDO_MS);
}
function pararSondeo() {
  if (sondeo) { clearInterval(sondeo); sondeo = 0; }
}

/* Estado de la emisora cada SONDO_MS y al poner o mover. La conexión del
 * servidor no pisa una caída local del <audio>. */
async function sondear() {
  if (!radio.activa || !radio.sonando || !radio.emisora) return;
  const id = radio.emisora.id;
  let estado;
  try { estado = await radioApi.estado(id, radio.retraso); } catch { return; }
  if (!radio.activa || !radio.emisora || radio.emisora.id !== id) return;
  const tituloAntes = radio.titulo;
  if (estado) {
    if (estado.titulo != null) radio.titulo = estado.titulo;
    if (estado.disponible != null) radio.disponible = estado.disponible;
    if (estado.codec != null) radio.codec = estado.codec;
    if (estado.bitrate != null) radio.bitrate = estado.bitrate;
    if (Array.isArray(estado.ultimos)) radio.ultimos = estado.ultimos;
    // Solo se adopta la conexión del servidor si el <audio> está sonando de
    // verdad: si no, pisaría el 'conectando'/'reconectando' que lleva el cliente.
    if (activo && !activo.paused && !activo.error && estado.conexion) {
      radio.conexion = estado.conexion;
    }
  }
  if (radio.titulo !== tituloAntes) {
    ponerFichaRadio();
    emit('pl-pista');
    // El primer título tras sintonizar (antes había '') no es fin de canción.
    if (tituloAntes !== '' && temporizador.modo === 'fin') apagarTemporizador();
  }
  emit('pl-tiempo');
  emit('pl-radio');
}

/* En pausa el búfer sigue creciendo, pero sin red: `disponible` sube con el
 * reloj hasta el máximo del ajuste. */
function arrancarPausaReloj() {
  pararPausaReloj();
  pausaReloj = setInterval(() => {
    if (!radio.activa || radio.sonando) return;
    const max = disponibleMax();
    if (radio.disponible < max) {
      radio.disponible = Math.min(max, radio.disponible + 1);
      emit('pl-tiempo');
    }
  }, 1000);
}
function pararPausaReloj() {
  if (pausaReloj) { clearInterval(pausaReloj); pausaReloj = 0; }
}

/* Entra en modo radio: un solo <audio> y el otro vacío, sin precarga. La cola
 * de música no se toca; solo deja de sonar. */
export function ponerEmisora(emisora, lista) {
  if (!emisora || !a) return;
  if (podcast.activa) salirDePodcast({ recargar: false });
  vaciar(a); vaciar(b);
  quitarSituar();
  activo = a;
  precargado = -1;
  radio.activa = true;
  radio.emisora = emisora;
  radio.lista = Array.isArray(lista) ? lista : radio.lista;
  radio.sonando = true;
  radio.retraso = 0;
  radio.pausadaEn = 0;
  radio.conexion = 'conectando';
  radio.titulo = '';
  radio.disponible = 0;
  radio.codec = '';
  radio.bitrate = 0;
  radio.ultimos = [];
  radio.desde = 0;
  escuchadoAcumulado = 0; radioSegundoEmitido = -1;
  player.sonando = false;
  state.playing = null;
  reintento = 0;
  pararPausaReloj();
  ponerFlujoRadio();
  ponerFichaRadio();
  limpiarPosicionSistema();
  guardarRadio();
  arrancarSondeo();
  /* El temporizador 'fin' cuenta desde el cambio de título; al entrar en otra
   * emisora se rearma el tope de 10 min por si no llega ninguno. */
  if (temporizador.modo === 'fin') {
    clearTimeout(finRadioTimer);
    finRadioTimer = setTimeout(apagarTemporizador, FIN_RADIO_MS);
  }
  emit('pl-radio');
  emit('pl-estado');
  emit('pl-tiempo');
}

/* Vuelve a la música, en pausa y sin tocar la cola. `recargar:false` lo usan
 * `reproducir`/`reproducirDesdeCola`, que van a cargar una pista nueva justo
 * después: recargar aquí la vieja sería una petición inútil y un `pl-pista`
 * falso. */
export function salirDeRadio({ recargar = true } = {}) {
  if (!radio.activa) return;
  pararSondeo();
  pararPausaReloj();
  clearTimeout(reintentoTimer);
  clearTimeout(finRadioTimer);
  vaciar(activo);
  quitarSituar();
  radio.activa = false;
  radio.sonando = false;
  radio.emisora = null;
  radio.titulo = '';
  radio.retraso = 0;
  radio.pausadaEn = 0;
  radio.codec = '';
  radio.bitrate = 0;
  radio.ultimos = [];
  radio.desde = 0;
  escuchadoAcumulado = 0; radioSegundoEmitido = -1;
  radio.conexion = 'parada';
  persistirRadio(localStorage, null);
  player.sonando = false;
  state.playing = null;

  /* La pista de música que quedó en la cola se recarga en pausa, como en
   * `restaurar`: sin esto el play no tenía src ni ficha. El segundo no se pone
   * hasta que el elemento sepa cuánto dura. */
  const t = actual();
  if (t && activo) {
    if (recargar) {
      const url = audioUrl(t.p);
      activo.src = url;
      activo.dataset.url = url;
      aplicarVolumen();
      player.dur = t.d ? t.d / 1000 : 0;
      if (activo.readyState >= 1) { try { activo.currentTime = player.t; } catch { } }
      else situarAlCargar(activo, player.t);
      state.playing = t;
      emit('pl-pista');
      ponerFicha(t);
    } else {
      // Lo cargará quien llama en el acto; al menos no queda la ficha de radio.
      limpiarFichaSistema();
    }
  } else {
    // Sin pista de música no hay nada que anunciar: se retira la ficha.
    state.playing = null;
    limpiarFichaSistema();
  }
  emit('pl-radio');
  emit('pl-estado');
  emit('pl-tiempo');
}

/* Fija el retraso, recortado al búfer disponible, y vuelve a pedir el flujo. En
 * pausa solo se mueve el punto de reanudación: no se pide flujo ni se reanuda. */
export function moverRetraso(segundos) {
  if (!radio.activa || !radio.emisora) return;
  const max = disponibleMax();
  radio.retraso = Math.max(0, Math.min(Number(segundos) || 0, max));
  if (!radio.sonando) {
    radio.pausadaEn = Date.now();
    arrancarPausaReloj();
    guardarRadio();
    emit('pl-radio');
    emit('pl-tiempo');
    return;
  }
  radio.pausadaEn = 0;
  pararPausaReloj();
  ponerFlujoRadio();
  arrancarSondeo();
  guardarRadio();
  emit('pl-radio');
  emit('pl-tiempo');
}

export function irAlDirecto() { moverRetraso(0); }

/* La emisora anterior o siguiente de la lista, con vuelta por los extremos. */
export function emisoraVecina(paso) {
  if (!radio.activa) return;
  const actual = radio.emisora ? radio.emisora.id : null;
  const v = vecina(radio.lista, actual, paso);
  if (v) ponerEmisora(v, radio.lista);
}

function pausarRadio() {
  vaciar(activo);
  cerrarTramoEscucha();
  radio.sonando = false;
  radio.pausadaEn = Date.now();
  radio.conexion = 'parada';
  // Al pausar a mano no debe reanudar la reconexión pendiente por su cuenta.
  clearTimeout(reintentoTimer);
  pararSondeo();
  arrancarPausaReloj();
  emit('pl-radio');
}

function alternarRadio() {
  if (!radio.activa || !radio.emisora) return;
  // Con la emisora caída, el play reintenta la misma en vez de pausar.
  if (radio.conexion === 'caida') { ponerEmisora(radio.emisora, radio.lista); return; }
  if (radio.sonando) { pausarRadio(); return; }
  reintento = 0;
  radio.retraso = retrasoAlReanudar(
    radio.retraso, radio.pausadaEn || Date.now(), Date.now(), disponibleMax());
  radio.pausadaEn = 0;
  pararPausaReloj();
  ponerFlujoRadio();
  arrancarSondeo();
  guardarRadio();
  emit('pl-radio');
  emit('pl-estado');
}

/* Rehace la radio guardada, en pausa y sin pedir flujo (no hay gesto aún). */
function restaurarRadio(datos) {
  vaciar(a); vaciar(b);
  quitarSituar();
  activo = a;
  radio.activa = true;
  radio.emisora = datos.emisora;
  radio.lista = [];
  radio.sonando = false;
  radio.retraso = 0;
  /* Sin `pausadaEn` a propósito: el primer play tras recargar va al directo,
   * no a la hora a la que se cerró la pestaña. */
  radio.pausadaEn = 0;
  radio.conexion = 'parada';
  radio.titulo = '';
  radio.disponible = 0;
  radio.codec = '';
  radio.bitrate = 0;
  radio.ultimos = [];
  radio.desde = 0;
  escuchadoAcumulado = 0; radioSegundoEmitido = -1;
  player.sonando = false;
  state.playing = null;
  ponerFichaRadio();
  limpiarPosicionSistema();
  arrancarPausaReloj();
  emit('pl-radio');
  emit('pl-estado');
  emit('pl-tiempo');

  /* La lista para anterior/siguiente y las teclas 1–9: se pide al servidor y,
   * si falla, se avisa sin romper la emisora ya restaurada. */
  const id = datos.emisora.id;
  radioApi.lista()
    .then((lista) => {
      if (!radio.activa || !radio.emisora || radio.emisora.id !== id) return;
      radio.lista = Array.isArray(lista && lista.emisoras) ? lista.emisoras
        : (Array.isArray(lista) ? lista : []);
    })
    .catch((err) => toast(texto('radio.errorCarga', { error: err.message }), { error: true }));
}

/* Reintentos a 1, 2 y 4 s con el mismo retraso; al cuarto, caída y aviso. */
function reconectarRadio() {
  if (!radio.activa || !radio.emisora) return;
  const plan = planDeReintento(reintento);
  if (plan.caida) {
    radio.conexion = 'caida';
    emit('pl-radio');
    const em = radio.emisora;
    toast(texto('radio.avisoCaida', { nombre: em.nombre || '' }), { error: true });
    return;
  }
  reintento++;
  radio.conexion = 'reconectando';
  emit('pl-radio');
  clearTimeout(reintentoTimer);
  reintentoTimer = setTimeout(() => {
    if (radio.activa) ponerFlujoRadio();
  }, plan.espera);
}

// ------------------------------------------------------------------ podcast

/* Entra en modo podcast con un episodio. Como `ponerEmisora`, es un solo
 * <audio> y el otro vacío; la cola de música no se toca y vuelve al salir.
 * Pide el episodio y sus capítulos al servidor antes de entrar. */
export async function ponerEpisodio(eid, { cola } = {}) {
  if (!eid || !a) return;
  const seq = ++podcastSeq;
  let ep, caps;
  try {
    ep = await podcastApi.episodio(eid);
    caps = await podcastApi.capitulos(eid).catch(() => []);
  } catch (err) {
    if (seq === podcastSeq) toast(texto('podcasts.errorEpisodio', { error: err.message }), { error: true });
    return;
  }
  if (seq !== podcastSeq) return;
  if (ep && Array.isArray(caps)) ep.capitulos = caps;
  entrarPodcast(ep, cola);
}

/* Monta el modo podcast con los datos ya en la mano. `pausa` lo usa el
 * restaurado del arranque: deja el episodio cargado en su segundo sin sonar. */
function entrarPodcast(ep, cola, { pausa = false } = {}) {
  if (!a || !ep) return;
  // El episodio que sonaba deja apuntados su segundo y su tiempo escuchado.
  if (podcast.activa && podcast.episodio) {
    clearTimeout(podcastGuardarTimer);
    guardarPosicionPodcast();
    enviarTiempoPodcast();
  }
  if (radio.activa) salirDeRadio({ recargar: false });
  pararSondeo(); pararPausaReloj();
  clearTimeout(reintentoTimer); clearTimeout(finRadioTimer);
  vaciar(a); vaciar(b); quitarSituar();
  activo = a;
  podcast.activa = true;
  podcast.episodio = ep;
  podcast.podcastTitulo = ep.podcastTitulo || '';
  podcast.podcastId = ep.podcast || '';
  podcast.cola = Array.isArray(cola) && cola.length ? cola.slice() : [ep.id];
  podcast.capitulos = Array.isArray(ep.capitulos) ? ep.capitulos : [];
  podcast.sonando = !pausa;
  podcast.conexion = pausa ? 'parada' : 'conectando';
  podcast.pos = Number(ep.estado && ep.estado.pos) || 0;
  podcast.dur = Number(ep.duracion) || 0;
  podcast.desde = pausa ? 0 : Date.now();
  podcast.escuchadoEnviado = !!(ep.estado && ep.estado.estado === 'escuchado');
  podcastUltimoT = podcast.pos;
  podcastSegundosPendientes = 0;
  player.sonando = false;
  state.playing = null;
  const src = urlAudioEpisodio(ep.id);
  activo.src = src;
  activo.dataset.url = src;
  aplicarVolumen();
  aplicarVelocidad();
  if (podcast.realce) aplicarRealce();
  if (podcast.pos > 0) {
    if (activo.readyState >= 1) { try { activo.currentTime = podcast.pos; } catch { } }
    else situarAlCargar(activo, podcast.pos);
  }
  if (pausa) activo.load();
  else activo.play().catch(avisarBloqueo);
  ponerFichaPodcast();
  limpiarPosicionSistema();
  posicionSistema();
  arrancarRelojesPodcast();
  podcastApi.guardarCola(podcast.cola, ep.id).catch(avisarFalloPodcast);
  emit('pl-podcast');
  emit('pl-estado');
  emit('pl-tiempo');
}

/* Rehace el podcast guardado al arrancar: si el servidor dice que había un
 * episodio sonando, lo deja en pausa en su posición, como la música. */
async function restaurarPodcast() {
  const ajustes = ajustesAhora();
  if (ajustes && ajustes.podcastsActivo === false) return;
  let datos;
  try { datos = await podcastApi.cola(); } catch { return; }
  if (!datos || !datos.sonando) return;
  if (radio.activa || podcast.activa || player.sonando) return;
  let ep, caps;
  try {
    ep = await podcastApi.episodio(datos.sonando);
    caps = await podcastApi.capitulos(datos.sonando).catch(() => []);
  } catch { return; }
  if (radio.activa || podcast.activa || player.sonando) return;
  if (ep && Array.isArray(caps)) ep.capitulos = caps;
  entrarPodcast(ep, datos.cola, { pausa: true });
}

/* Sale del modo podcast y devuelve la música a su pausa, sin tocar la cola.
 * `recargar:false` lo usan `reproducir`/`ponerEmisora`, que van a cargar otra
 * cosa justo después. */
export function salirDePodcast({ recargar = true } = {}) {
  if (!podcast.activa) return;
  clearTimeout(podcastGuardarTimer);
  guardarPosicionPodcast();
  enviarTiempoPodcast();
  // Sin esto, al recargar se restauraría el episodio encima de la música.
  podcastApi.guardarCola(podcast.cola, '').catch(avisarFalloPodcast);
  pararRelojesPodcast();
  podcastSeq++;                 // invalida cualquier episodio aún en vuelo
  vaciar(activo);
  quitarSituar();
  desmontarRealce();
  if (activo) { try { activo.defaultPlaybackRate = 1; activo.playbackRate = 1; } catch { } }
  podcast.activa = false;
  podcast.sonando = false;
  podcast.episodio = null;
  podcast.podcastTitulo = '';
  podcast.podcastId = '';
  podcast.cola = [];
  podcast.capitulos = [];
  podcast.pos = 0; podcast.dur = 0; podcast.desde = 0;
  podcast.conexion = 'parada';
  podcast.escuchadoEnviado = false;
  podcastSegundosPendientes = 0;
  podcastUltimoT = 0;
  player.sonando = false;
  state.playing = null;

  /* La pista de música que quedó en la cola se recarga en pausa, como al salir
   * de radio: sin esto el play no tendría src ni ficha. */
  const t = actual();
  if (t && activo) {
    if (recargar) {
      const url = audioUrl(t.p);
      activo.src = url;
      activo.dataset.url = url;
      aplicarVolumen();
      player.dur = t.d ? t.d / 1000 : 0;
      if (activo.readyState >= 1) { try { activo.currentTime = player.t; } catch { } }
      else situarAlCargar(activo, player.t);
      state.playing = t;
      emit('pl-pista');
      ponerFicha(t);
    } else {
      // Lo cargará quien llama en el acto; al menos no queda la ficha del episodio.
      limpiarFichaSistema();
    }
  } else {
    state.playing = null;
    limpiarFichaSistema();
  }
  emit('pl-podcast');
  emit('pl-estado');
  emit('pl-tiempo');
}

// Para de sonar dentro del podcast sin salir del modo (queda cargado y en pausa).
export function pararPodcast() {
  if (!podcast.activa) return;
  guardarPosicionPodcast();
  if (activo) activo.pause();
  podcast.sonando = false;
  podcast.conexion = 'parada';
  estadoSistema('paused');
  emit('pl-podcast');
  emit('pl-estado');
}

function alternarPodcast() {
  if (!podcast.activa || !activo) return;
  if (activo.paused) {
    if (ctxAudio && ctxAudio.state === 'suspended') ctxAudio.resume().catch(() => { });
    activo.play().catch(avisarBloqueo);
  } else {
    activo.pause();
  }
}

/* Salta ±s segundos sin salirse del episodio y apunta la posición nueva. */
export function saltar(delta) {
  if (!podcast.activa) return;
  const desde = activo ? (activo.currentTime || podcast.pos) : podcast.pos;
  buscar(calcularSalto(desde, delta, podcast.dur));
  guardarPosicionPronto();
}

// Velocidad del episodio (0,8×–2×) sin cambiar el tono de la voz.
export function ponerVelocidad(v) {
  podcast.velocidad = Number(v) || 1;
  aplicarVelocidad();
  emit('pl-podcast');
}

// Enciende o apaga el realce de voz (Web Audio).
export function alternarRealce() {
  if (!podcast.activa) return;
  podcast.realce = !podcast.realce;
  aplicarRealce();
  emit('pl-podcast');
}

// Salta al capítulo `i` de la lista (anterior / siguiente / clic en la lista).
export function irACapitulo(i) {
  if (!podcast.activa) return;
  const cap = podcast.capitulos[Number(i)];
  if (!cap) return;
  buscar(Math.max(0, Number(cap.t) || 0));
  guardarPosicionPronto();
  emit('pl-podcast');
}

// El capítulo en el que va el episodio ahora mismo, o -1 si aún no hay ninguno.
function capituloIndiceActual() {
  const t = activo ? (activo.currentTime || podcast.pos) : podcast.pos;
  let idx = -1;
  podcast.capitulos.forEach((c, i) => { if ((Number(c.t) || 0) <= t) idx = i; });
  return idx;
}

/* Siguiente/«anterior» del episodio o del capítulo: si hay capítulos, mueve
 * entre ellos; si no, al episodio de la cola. Lo usan los botones de la barra y
 * Media Session. */
function siguientePodcast() {
  const i = capituloIndiceActual();
  if (podcast.capitulos.length && i >= 0 && i + 1 < podcast.capitulos.length) { irACapitulo(i + 1); return; }
  siguienteEpisodio();
}

// El episodio siguiente de la cola, o parar si era el último.
function siguienteEpisodio() {
  const ep = podcast.episodio;
  const next = ep ? siguienteDeCola(podcast.cola, ep.id) : null;
  if (next) ponerEpisodio(next, { cola: podcast.cola });
  else pararPodcast();
}

function anteriorPodcast() {
  const t = activo ? (activo.currentTime || podcast.pos) : podcast.pos;
  if (t > 3) { buscar(0); return; }
  const i = capituloIndiceActual();
  if (podcast.capitulos.length) { irACapitulo(Math.max(0, i - 1)); return; }
  const ep = podcast.episodio;
  const idx = ep ? podcast.cola.indexOf(ep.id) : -1;
  if (idx > 0) ponerEpisodio(podcast.cola[idx - 1], { cola: podcast.cola });
  else buscar(0);
}

/* Al acabar el episodio: con temporizador 'fin' se apaga; si no, cuenta como
 * escuchado y pasa al de la cola, o para si era el último. */
function terminarEpisodio() {
  if (temporizador.modo === 'fin') { apagarTemporizador(); return; }
  const ep = podcast.episodio;
  if (ep && !podcast.escuchadoEnviado) {
    podcast.escuchadoEnviado = true;
    podcastApi.estado([ep.id], 'escuchado').catch(avisarFalloPodcast);
  }
  const next = ep ? siguienteDeCola(podcast.cola, ep.id) : null;
  if (next) ponerEpisodio(next, { cola: podcast.cola });
  else pararPodcast();
}

/* Al cruzar el 95 % se marca escuchado y, si hay siguiente, se pasa a él sin
 * esperar al final. Devuelve si acaba de cruzar el umbral. */
function marcarEscuchadoSiToca() {
  const ep = podcast.episodio;
  if (!ep || podcast.escuchadoEnviado) return false;
  if (!esEscuchado(podcast.pos, podcast.dur)) return false;
  podcast.escuchadoEnviado = true;
  podcastApi.estado([ep.id], 'escuchado').catch(avisarFalloPodcast);
  return true;
}

function refrescarTiempoPodcast() {
  if (!activo) return;
  const t = activo.currentTime || 0;
  const delta = t - podcastUltimoT;
  if (delta > 0 && delta <= 2) podcastSegundosPendientes += delta;
  podcastUltimoT = t;
  podcast.pos = t;
  if (activo.duration && isFinite(activo.duration)) podcast.dur = activo.duration;
  emit('pl-tiempo');
  posicionSistema();
  // Con temporizador 'fin' no se adelanta: terminarEpisodio apaga al acabar.
  if (podcast.sonando && marcarEscuchadoSiToca() && temporizador.modo !== 'fin') {
    const ep = podcast.episodio;
    const next = ep ? siguienteDeCola(podcast.cola, ep.id) : null;
    if (next) ponerEpisodio(next, { cola: podcast.cola });
  }
}

/* La posición del podcast al servidor: cada 15 s mientras suena, al pausar, al
 * saltar y al salir (arquitectura). El servidor la guarda para otro aparato. */
function guardarPosicionPodcast() {
  const ep = podcast.episodio;
  if (!ep || !podcast.activa) return;
  if (activo) podcast.pos = activo.currentTime || podcast.pos;
  podcastApi.estado([ep.id], undefined, Math.floor(podcast.pos)).catch(avisarFalloPodcast);
}

/* Saltos seguidos (J/L con la tecla pulsada) guardan una sola vez, cuando
 * paran: un PUT por pulsación saturaría el servidor. */
function guardarPosicionPronto() {
  clearTimeout(podcastGuardarTimer);
  podcastGuardarTimer = setTimeout(guardarPosicionPodcast, ESPERA_GUARDAR_SALTO_MS);
}

// Un fallo al guardar el estado del podcast no corta la escucha, pero se apunta.
function avisarFalloPodcast(err) {
  console.warn('[podcasts] no se pudo guardar en el servidor:', err && err.message ? err.message : err);
}

// El tiempo escuchado se manda a /tiempo cada 60 s de audio (laudstats, P16).
function enviarTiempoPodcast() {
  const ep = podcast.episodio;
  if (!ep || !podcast.podcastId) return;
  const segundos = Math.round(podcastSegundosPendientes);
  podcastSegundosPendientes = 0;
  if (segundos > 0) podcastApi.sumarTiempo(podcast.podcastId, segundos).catch(avisarFalloPodcast);
}

function arrancarRelojesPodcast() {
  pararRelojesPodcast();
  podcastPosTimer = setInterval(() => {
    if (podcast.activa && activo && !activo.paused) guardarPosicionPodcast();
  }, INTERVALO_POSICION_MS);
  podcastTiempoTimer = setInterval(() => {
    if (podcast.activa && activo && !activo.paused) enviarTiempoPodcast();
  }, INTERVALO_TIEMPO_MS);
}
function pararRelojesPodcast() {
  if (podcastPosTimer) { clearInterval(podcastPosTimer); podcastPosTimer = 0; }
  if (podcastTiempoTimer) { clearInterval(podcastTiempoTimer); podcastTiempoTimer = 0; }
}

// Velocidad de reproducción sin cambiar el tono (preservesPitch).
function aplicarVelocidad() {
  if (!activo) return;
  try {
    const v = Number(podcast.velocidad) || 1;
    // defaultPlaybackRate sobrevive a load(), que devuelve playbackRate a 1.
    activo.defaultPlaybackRate = v;
    activo.playbackRate = v;
    activo.preservesPitch = true;
  } catch { }
}

/* El realce de voz: MediaElementAudioSource → paso alto 80 Hz → pico +3 dB en
 * 3 kHz → compresor suave → salida. Se crea al activarlo por primera vez (un
 * elemento solo admite un MediaElementSource) y no toca el modo música: al
 * apagarlo, la fuente vuelve directa a la salida. */
function asegurarAudio() {
  if (ctxAudio || !activo) return;
  const Ctx = window.AudioContext || window.webkitAudioContext;
  if (!Ctx) return;
  try {
    ctxAudio = new Ctx();
    nodoFuente = ctxAudio.createMediaElementSource(activo);
    const pasoAlto = ctxAudio.createBiquadFilter();
    pasoAlto.type = 'highpass';
    pasoAlto.frequency.value = 80;
    const pico = ctxAudio.createBiquadFilter();
    pico.type = 'peaking';
    pico.frequency.value = 3000;
    pico.gain.value = 3;
    pico.Q.value = 1;
    const compresor = ctxAudio.createDynamicsCompressor();
    nodoRealce = { pasoAlto, pico, compresor };
    nodoFuente.connect(pasoAlto);
    pasoAlto.connect(pico);
    pico.connect(compresor);
    compresor.connect(ctxAudio.destination);
  } catch {
    ctxAudio = null; nodoFuente = null; nodoRealce = null;
  }
}

function aplicarRealce() {
  if (!podcast.activa || !activo) return;
  asegurarAudio();
  if (!nodoFuente || !nodoRealce) return;
  try {
    nodoFuente.disconnect();
    if (podcast.realce) nodoFuente.connect(nodoRealce.pasoAlto);
    else nodoFuente.connect(ctxAudio.destination);
  } catch { }
  if (ctxAudio.state === 'suspended') ctxAudio.resume().catch(() => { });
}

function desmontarRealce() {
  if (!nodoFuente || !ctxAudio) return;
  try { nodoFuente.disconnect(); nodoFuente.connect(ctxAudio.destination); } catch { }
}

/* Ficha del episodio en el centro multimedia: título, podcast y portada. */
function ponerFichaPodcast() {
  if (!('mediaSession' in navigator) || !window.MediaMetadata) return;
  const ep = podcast.episodio;
  if (!ep) return;
  const imagen = ep.imagen || (podcast.podcastId ? urlPortada(podcast.podcastId) : '');
  try {
    navigator.mediaSession.metadata = new MediaMetadata({
      title: ep.titulo || '',
      artist: podcast.podcastTitulo || '',
      album: 'lauds podcasts',
      artwork: imagen ? [{ src: imagen }] : [],
    });
  } catch { }
}

/* El temporizador de apagado, compartido por música y radio. */
export function ponerTemporizador(minutos) {
  const estado = calcularFinTemporizador(Date.now(), minutos);
  temporizador.fin = estado.fin;
  temporizador.modo = estado.modo;
  clearInterval(temporizadorTimer); temporizadorTimer = 0;
  clearTimeout(finRadioTimer);
  restaurarVolumen();
  if (temporizador.modo) temporizadorTimer = setInterval(revisarTemporizador, 1000);
  if (temporizador.modo === 'fin' && radio.activa) {
    finRadioTimer = setTimeout(apagarTemporizador, FIN_RADIO_MS);
  }
  emit('pl-temporizador');
}

function revisarTemporizador() {
  const rev = revisionDeTemporizador(temporizador.modo, temporizador.fin, Date.now());
  if (rev.apagar) { apagarTemporizador(); return; }
  if (rev.factor < 1) desvanecerVolumen(rev.factor);
}

function desvanecerVolumen(factor) {
  const base = player.silencio ? 0 : (radio.activa ? volumenEmisora(radio.emisora) : player.volumen);
  if (activo) activo.volume = base * factor;
}

function restaurarVolumen() { aplicarVolumen(); }

function apagarTemporizador() {
  clearInterval(temporizadorTimer); temporizadorTimer = 0;
  clearTimeout(finRadioTimer); finRadioTimer = 0;
  // Solo se pausa de verdad la radio si estaba sonando; si ya estaba en pausa,
  // volver a pausarla reiniciaría el reloj del búfer sin motivo.
  if (radio.activa) { if (radio.sonando) pausarRadio(); }
  else if (activo && !activo.paused) activo.pause();
  temporizador.fin = 0; temporizador.modo = null;
  restaurarVolumen();
  toast(texto('player.dormirHecho'));
  emit('pl-temporizador');
  emit('pl-estado');
}

// ------------------------------------------------------------------ interior

/* El recorrido Y la posición desde la que arranca (`pos`), porque dependen la
 * una de la otra y dejarlo a medias era el fallo: al pulsar una pista que no
 * era la primera, el recorrido la ponía delante y, al acabar, sonaba la primera
 * de la lista en vez de la siguiente.
 *
 * `pedida` es el índice en la cola de la pista que se quiere oír. Sin aleatorio
 * el recorrido es natural, 0..n-1, y `pos` apunta a `pedida`. Con aleatorio
 * `pedida` va delante, el resto se baraja con Fisher-Yates —barajar de verdad,
 * no ordenar por un número al azar, que sesga el resultado— y `pos` empieza
 * en 0. */
function rehacerOrden(pedida) {
  const n = player.cola.length;
  if (!player.aleatorio) {
    player.orden = [];
    for (let i = 0; i < n; i++) player.orden.push(i);
    player.pos = pedida;
    return;
  }
  const resto = [];
  for (let i = 0; i < n; i++) if (i !== pedida) resto.push(i);
  for (let i = resto.length - 1; i > 0; i--) {
    const j = Math.floor(Math.random() * (i + 1));
    [resto[i], resto[j]] = [resto[j], resto[i]];
  }
  player.orden = [pedida, ...resto];
  player.pos = 0;
}

function cargarYSonar() {
  const t = actual();
  if (!t) return;
  // Sonar de nuevo desde el principio invalida cualquier segundo pendiente.
  quitarSituar();
  colaRestaurada = false;
  const url = audioUrl(t.p);
  // Si el inactivo ya tiene cargada justo esta, se cambia de papeles: eso es
  // lo que hace que el salto sea instantáneo y sin corte. Una precarga fallida
  // no sirve: su error ya pasó, nadie lo vio (alFallar solo mira al activo) y
  // cambiar a ese elemento dejaría silencio; se vuelve a cargar en el activo,
  // y si sigue sin poder, su error sí llega a alFallar y avisa.
  const otro = activo === a ? b : a;
  if (precargado === player.pos && otro.dataset.url === url && !otro.error) {
    activo.pause();
    activo = otro;
  } else if (activo.dataset.url !== url || activo.error) {
    activo.src = url;
    activo.dataset.url = url;
  }
  aplicarVolumen();
  activo.currentTime = 0;
  // Cambio de pista: el reloj del tiempo oído empieza en la posición de
  // arranque, no en el segundo donde acabó la anterior.
  musicaUltimoT = 0;
  musicaUltimoEnvio = Date.now();
  // Cargar y sonar es una pasada nueva: volver a poner la misma pista desde
  // la cola tiene que contar otra vez, aunque la anterior ya hubiera contado.
  registro.descartar();
  activo.play().catch(avisarBloqueo);
  player.t = 0;
  player.dur = t.d ? t.d / 1000 : 0;
  precargado = -1;
  state.playing = t;
  guardar();
  emit('pl-pista');
  emit('pl-cola');
  ponerFicha(t);
  latir();
  precargarSiguiente();
}

/* Precarga: se le da al elemento inactivo la URL de la siguiente para que el
 * navegador vaya trayendo el búfer. No se llama a play(), solo se carga. */
function precargarSiguiente() {
  const i = siguienteIdx();
  if (i < 0 || i === player.pos) return;
  const t = player.cola[player.orden[i]];
  if (!t || !t.p) return;
  const otro = activo === a ? b : a;
  const url = audioUrl(t.p);
  if (otro.dataset.url === url && !otro.error) { precargado = i; return; }
  otro.pause();
  otro.src = url;
  otro.dataset.url = url;
  otro.load();
  precargado = i;
}

function alTerminar(e) {
  if (e.target !== activo) return;
  if (radio.activa) { reconectarRadio(); return; }
  if (podcast.activa) { terminarEpisodio(); return; }
  registro.terminar();
  if (temporizador.modo === 'fin') { apagarTemporizador(); return; }
  if (player.repetir === 'una') { activo.currentTime = 0; activo.play().catch(() => { }); return; }
  siguiente(false);
}

/* Tope de pistas seguidas que fallan antes de dejar de intentarlo: con el
 * servidor caído, cada pista de una cola larga daría su aviso. */
const MAX_FALLOS_SEGUIDOS = 5;
let fallosSeguidos = 0;
// La pista la puso `restaurarCola` al abrir y aún no ha llegado a sonar.
let colaRestaurada = false;

/* Qué hacer cuando falla una pista: 'seguir' a la siguiente, 'parar' o
 * 'quedarse'. Sin tope, repetir todo con una cola muerta no acabaría nunca
 * (siempre hay siguiente). Una pista restaurada se queda: abrir la pestaña no
 * es pedir música, y saltar pisaría la posición guardada. */
export function pasoTrasFallo({ fallos, tamCola, haySiguiente: hay, restaurada }) {
  if (restaurada) return 'quedarse';
  if (!hay || fallos >= Math.min(MAX_FALLOS_SEGUIDOS, tamCola)) return 'parar';
  return 'seguir';
}

function alFallar(e) {
  if (e.target !== activo) return;
  if (radio.activa) {
    // Sin src (al cortar el flujo a propósito) no es un fallo de verdad.
    if (activo.getAttribute('src')) reconectarRadio();
    return;
  }
  if (podcast.activa) {
    if (activo.getAttribute('src')) {
      const ep = podcast.episodio;
      toast(texto('podcasts.audioNoDisponible', { titulo: ep ? ep.titulo || '' : '' }), { error: true });
      siguienteEpisodio();
    }
    return;
  }
  const t = actual();
  toast(texto('motor.errorReproducir', { titulo: t ? t.t : '' }), { error: true });
  fallosSeguidos += 1;
  const hay = haySiguiente();
  const paso = pasoTrasFallo({ fallos: fallosSeguidos, tamCola: player.orden.length, haySiguiente: hay, restaurada: colaRestaurada });
  if (paso === 'seguir') { siguiente(false); return; }
  if (paso === 'quedarse') return;
  if (hay) toast(texto('motor.demasiadosFallos', { n: fallosSeguidos }), { error: true });
  fallosSeguidos = 0;
  parar();
}

function avisarBloqueo(err) {
  // Los navegadores exigen un gesto del usuario antes de sonar.
  if (err && err.name === 'NotAllowedError') toast(texto('motor.pulsaPlay'));
}

function marcar(v) {
  player.sonando = v;
  estadoSistema(v ? 'playing' : 'paused');
  emit('pl-estado');
  if (v) latir();
}

/* El estado del centro multimedia sin tocar `player`: en radio el play/pause lo
 * cambia el flujo, no la pista de música. */
function estadoSistema(estado) {
  if ('mediaSession' in navigator) navigator.mediaSession.playbackState = estado;
}

function aplicarVolumen() {
  // En radio manda el volumen de la emisora; el silencio global se respeta.
  const base = radio.activa ? volumenEmisora(radio.emisora) : player.volumen;
  const v = player.silencio ? 0 : base;
  if (a) a.volume = v;
  if (b) b.volume = v;
}

/* Radio: repinta el tiempo escuchado solo al cambiar el segundo entero, para
 * que avance cada segundo sin emitir en cada latido del rAF. */
function refrescarTiempoRadio() {
  const segundo = Math.floor(tiempoEscuchado() / 1000);
  if (segundo === radioSegundoEmitido) return;
  radioSegundoEmitido = segundo;
  emit('pl-tiempo');
}

/* Manda lo pendiente del tiempo de música, redondeado, y descuenta lo enviado.
 * La llaman el intervalo de 60 s, la pausa y el cierre de la pestaña. Si el
 * aviso no llega, esos segundos vuelven a pendientes para el siguiente. */
function enviarTiempoMusica() {
  musicaUltimoEnvio = Date.now();
  const segundos = Math.round(musicaSegundosPendientes);
  if (segundos > 0) {
    musicaSegundosPendientes -= segundos;
    avisarTiempoEscucha(segundos).then((bien) => {
      if (!bien) musicaSegundosPendientes = Math.min(musicaSegundosPendientes + segundos, TOPE_TIEMPO_MUSICA_S);
    });
  }
}

/* Acumula el tiempo oído entre dos timeupdate del audio activo. Un salto (un
 * delta que no cae en (0, 2]) no suma: es una búsqueda o un cambio de pista.
 * `ultimoT` se pone siempre al segundo actual. Es pura para poder probarla. */
export function acumularTiempo(pendiente, ultimoT, t) {
  const delta = t - ultimoT;
  if (delta > 0 && delta <= 2) pendiente += delta;
  return { pendiente, ultimoT: t };
}

/* Actualiza el reloj. La llaman dos sitios: el evento timeupdate del audio
 * (siempre, también de fondo) y el rAF (solo con la pestaña visible, para que
 * la aguja se mueva fina en vez de a saltos de cuarto de segundo).
 * Con la radio solo repinta al cambiar el segundo (refrescarTiempoRadio). */
function refrescarTiempo() {
  if (!activo) return;
  if (radio.activa) { refrescarTiempoRadio(); return; }
  if (podcast.activa) { refrescarTiempoPodcast(); return; }
  const t = activo.currentTime || 0;
  const acumulado = acumularTiempo(musicaSegundosPendientes, musicaUltimoT, t);
  musicaSegundosPendientes = acumulado.pendiente;
  musicaUltimoT = acumulado.ultimoT;
  if (Date.now() - musicaUltimoEnvio >= INTERVALO_TIEMPO_MUSICA_MS) enviarTiempoMusica();
  registro.avanzar(t);
  if (Math.abs(t - player.t) < 0.03) return;
  player.t = t;
  if (activo.duration && isFinite(activo.duration)) player.dur = activo.duration;
  emit('pl-tiempo');
  posicionSistema();
  // A cinco segundos del final se asegura de que la siguiente ya está cargada.
  if (player.dur && player.dur - t < 5 && precargado < 0) precargarSiguiente();
  // El segundo se apunta cada cinco, no en cada latido: si se perdiera la
  // pestaña de golpe, lo peor que pasa es volver cinco segundos atrás.
  if (Date.now() - ultimoGuardado > 5000) guardar();
}

function latir() {
  cancelAnimationFrame(tickRaf);
  if (document.hidden) return;          // de fondo manda timeupdate
  const paso = () => {
    if (!activo || activo.paused) return;
    refrescarTiempo();
    tickRaf = requestAnimationFrame(paso);
  };
  tickRaf = requestAnimationFrame(paso);
}

// ------------------------------------------------- integración con el sistema

function registrarSistema() {
  if (!('mediaSession' in navigator)) return;
  const acciones = [
    ['play', () => {
      if (radio.activa) { if (!radio.sonando) alternarRadio(); return; }
      if (podcast.activa) { if (!podcast.sonando) alternarPodcast(); return; }
      if (activo) activo.play().catch(() => { });
    }],
    ['pause', () => {
      if (radio.activa) { if (radio.sonando) alternarRadio(); return; }
      if (podcast.activa) { if (podcast.sonando) alternarPodcast(); return; }
      if (activo) activo.pause();
    }],
    ['previoustrack', () => anterior()],
    ['nexttrack', () => siguiente()],
    ['seekbackward', (d) => {
      // Atrás en el tiempo es MÁS retraso; parte del efectivo (crece en pausa).
      if (radio.activa) { moverRetraso(retrasoEfectivo() + PASO_RETRASO); return; }
      if (podcast.activa) { saltar(-SALTO_ATRAS); return; }
      buscar(player.t - (d.seekOffset || 10));
    }],
    ['seekforward', (d) => {
      // Hacia el directo es MENOS retraso.
      if (radio.activa) { moverRetraso(retrasoEfectivo() - PASO_RETRASO); return; }
      if (podcast.activa) { saltar(SALTO_ADELANTE); return; }
      buscar(player.t + (d.seekOffset || 10));
    }],
    ['seekto', (d) => {
      if (radio.activa || d.seekTime == null) return;
      buscar(d.seekTime);
    }],
    ['stop', () => parar(true)],
  ];
  // No todas las acciones existen en todas las plataformas: cada una por su
  // cuenta, para que una no soportada no tumbe a las demás.
  for (const [nombre, fn] of acciones) {
    try { navigator.mediaSession.setActionHandler(nombre, fn); } catch { }
  }
}

function ponerFicha(t) {
  if (!('mediaSession' in navigator) || !window.MediaMetadata) return;
  const arte = t.th ? [96, 192, 384, 512].map(n => ({
    src: imgUrl(t.th, n), sizes: `${n}x${n}`, type: 'image/jpeg',
  })) : [];
  try {
    navigator.mediaSession.metadata = new MediaMetadata({
      title: t.t || '', artist: artistLabel(t), album: t.b || '', artwork: arte,
    });
  } catch { }
}

/* Ficha de la emisora en el centro multimedia: título ICY, emisora y logo. */
function ponerFichaRadio() {
  if (!('mediaSession' in navigator) || !window.MediaMetadata) return;
  const em = radio.emisora;
  if (!em) return;
  const logo = urlLogo(em);
  try {
    navigator.mediaSession.metadata = new MediaMetadata({
      title: radio.titulo || em.nombre || '',
      artist: em.nombre || '',
      album: 'lauds radio',
      artwork: logo ? [{ src: logo }] : [],
    });
  } catch { }
}

/* La radio no tiene posición que anunciar: se limpia la de la música. */
function limpiarPosicionSistema() {
  if (!('mediaSession' in navigator) || !navigator.mediaSession.setPositionState) return;
  try { navigator.mediaSession.setPositionState(); } catch { }
}

function posicionSistema() {
  if (!('mediaSession' in navigator) || !navigator.mediaSession.setPositionState) return;
  const dur = podcast.activa ? podcast.dur : player.dur;
  const pos = podcast.activa ? podcast.pos : player.t;
  if (!dur || !isFinite(dur)) return;
  try {
    navigator.mediaSession.setPositionState({
      duration: dur,
      playbackRate: activo ? activo.playbackRate : 1,
      position: Math.min(pos, dur),
    });
  } catch { }
}
