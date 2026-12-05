/* Atajos de teclado: la tabla y quien la consulta.
 *
 * Una sola lista para dos usos: `resolver` la mira para saber qué tecla hace
 * qué (main.js la llama en cada keydown) y `ayuda.js` la pinta en la pantalla
 * de configuración. Así la ayuda no puede desincronizarse de las teclas: lo
 * que no está aquí, ni funciona ni se enseña.
 *
 * Reglas para casar una tecla con una entrada (`coincide`):
 * - Con Alt pulsado no coincide nada: Alt+← es el «atrás» del navegador y
 *   AltGr, en Windows, lleva Ctrl.
 * - Ctrl vale también como ⌘ (metaKey), que es su equivalente en un Mac.
 * - Las teclas de un carácter (letras, espacio, «/») se comparan en minúscula
 *   e ignoran Shift: en el teclado español la barra es Shift+7, y exigir que
 *   Shift no esté pulsado la dejaría muda.
 * - Las teclas con nombre (flechas, Esc, Supr…) exigen que Shift esté como
 *   dice la entrada: Shift+→ y → son dos atajos distintos.
 */

export const SALTO_SEGUNDOS = 5;   // lo que avanzan y retroceden las flechas
export const PASO_VOLUMEN = 0.05;  // lo que suben y bajan ↑ y ↓
export const PASO_RETRASO = 10;    // segundos que mueven ←/→ en modo radio

/* Tope de `hace` (con las constantes ya sustituidas), para que cada fila de la
 * ayuda quepa en una línea. Lo comprueba una prueba sobre las tres tablas. */
export const MAX_TEXTO_ATAJO = 26;

export const GRUPOS = [
  { id: 'reproduccion', titulo: 'atajo.grupo.reproduccion' },
  { id: 'pantalla', titulo: 'atajo.grupo.pantalla' },
  { id: 'listas', titulo: 'atajo.grupo.listas' },
  { id: 'radio', titulo: 'radio.atajosGrupo' },
  { id: 'podcasts', titulo: 'podcasts.atajosGrupo' },
  { id: 'ventana', titulo: 'atajo.grupo.ventana' },
  { id: 'mapa', titulo: 'mapa.titulo' },
  { id: 'edicion', titulo: 'edicion.atajo.grupo' },
];

/* Cuándo actúa cada entrada. `escribiendo` es tener el cursor en un campo de
 * texto; ahí solo responde Esc. `carcasa` es ir dentro del .exe y NO mira
 * `escribiendo`: F5 tiene que funcionar aunque el cursor esté en el buscador,
 * porque si no se lo quedaría el navegador y recargaría la página, que corta
 * la música. */
export const CONDICIONES = {
  sinEscribir:    (c) => !c.escribiendo,
  siempre:        () => true,
  filaMarcada:    (c) => !c.escribiendo && c.filaMarcada,
  filaEnPlaylist: (c) => !c.escribiendo && c.filaMarcada && c.enPlaylist,
  carcasa:        (c) => c.carcasa,
  /* Los del módulo Podcasts: solo en modo podcast (J, L, [ y ]) y los que no
   * deben actuar en él (la letra, que sigue en modo música). */
  sinPodcast:     (c) => !c.escribiendo && !c.podcast,
};

/* `tecla` es el `key` del evento; las letras, en minúscula. `cuando`, si falta,
 * es `sinEscribir`. `accion` es el nombre con el que main.js ejecuta. `orden`
 * solo lo lleva el grupo Ventana, que junta entradas de esta tabla con las de
 * ATAJOS_CARCASA: fija el orden con que la ayuda las enseña. */
export const ATAJOS = [
  { grupo: 'reproduccion', accion: 'alternar',     tecla: ' ',                       hace: 'atajo.alternar' },
  { grupo: 'reproduccion', accion: 'siguiente',    tecla: 'ArrowRight', shift: true, hace: 'atajo.siguiente' },
  { grupo: 'reproduccion', accion: 'anterior',     tecla: 'ArrowLeft',  shift: true, hace: 'atajo.anterior' },
  { grupo: 'reproduccion', accion: 'siguiente',    tecla: 'ArrowRight', ctrl: true,  hace: 'atajo.siguiente' },
  { grupo: 'reproduccion', accion: 'anterior',     tecla: 'ArrowLeft',  ctrl: true,  hace: 'atajo.anterior' },
  { grupo: 'reproduccion', accion: 'avanzar',      tecla: 'ArrowRight',              hace: 'atajo.avanzar' },
  { grupo: 'reproduccion', accion: 'retroceder',   tecla: 'ArrowLeft',               hace: 'atajo.retroceder' },
  { grupo: 'reproduccion', accion: 'subirVolumen', tecla: 'ArrowUp',                 hace: 'atajo.subirVolumen' },
  { grupo: 'reproduccion', accion: 'bajarVolumen', tecla: 'ArrowDown',               hace: 'atajo.bajarVolumen' },
  { grupo: 'reproduccion', accion: 'silencio',     tecla: 'm',                       hace: 'atajo.silencio' },
  { grupo: 'reproduccion', accion: 'aleatorio',    tecla: 's',                       hace: 'atajo.aleatorio' },
  { grupo: 'reproduccion', accion: 'repetir',      tecla: 'r',                       hace: 'atajo.repetir' },
  { grupo: 'pantalla',     accion: 'buscar',       tecla: '/',                       hace: 'atajo.buscar' },
  { grupo: 'pantalla',     accion: 'cola',         tecla: 'q',                       hace: 'atajo.cola' },
  /* La letra no actúa en modo podcast: ahí la L avanza 30 s (ATAJOS_PODCAST). */
  { grupo: 'pantalla',     accion: 'letra',        tecla: 'l', cuando: 'sinPodcast', hace: 'atajo.letra' },
  { grupo: 'pantalla',     accion: 'cerrar',       tecla: 'Escape', cuando: 'siempre', hace: 'atajo.cerrar' },
  { grupo: 'listas',       accion: 'quitar',       tecla: 'Delete',    cuando: 'filaMarcada',    hace: 'atajo.quitar' },
  { grupo: 'listas',       accion: 'quitar',       tecla: 'Backspace', cuando: 'filaEnPlaylist', hace: 'atajo.quitarPlaylist' },
  { grupo: 'listas',       accion: 'deshacer',     tecla: 'z', ctrl: true,           hace: 'atajo.deshacer' },
  /* Las nueve primeras emisoras del módulo Radio. La entrada solo describe el
   * atajo para la Ayuda: los dígitos los atiende `montarTeclado` aparte. */
  { grupo: 'radio',        accion: 'escucharNumero', tecla: '1-9',                     hace: 'radio.atajoTecla' },
  /* Las dos de la ventana que resuelve la web, solo dentro del .exe: F5 es un
   * refresco suave que no recarga la página (la música no se corta) y Ctrl+T
   * alterna el siempre encima guardando el ajuste por la API. */
  { grupo: 'ventana',      accion: 'refrescar',     tecla: 'F5', cuando: 'carcasa', orden: 1, hace: 'atajo.refrescar' },
  { grupo: 'ventana',      accion: 'siempreEncima', tecla: 't', ctrl: true, cuando: 'carcasa', orden: 5, hace: 'atajo.siempreEncima' },
];

/* Los de la carcasa de Windows: los captura `AtajosJS` (windows/ventana.go),
 * no esta tabla. Aquí solo se describen, para la ayuda; `resolver` no los
 * mira. Una prueba comprueba que son los mismos que hay en el Go. */
export const ATAJOS_CARCASA = [
  { tecla: 'F5', ctrl: true, orden: 2, hace: 'carcasa.recargar' },
  { tecla: 'F11',            orden: 3, hace: 'carcasa.pantalla' },
  { tecla: 'q', ctrl: true,  orden: 4, hace: 'carcasa.salir' },
];

/* Los del mapa de la biblioteca: solo actúan con la banda enfocada, donde no
 * se puede estar escribiendo, así que no llevan `grupo` ni `cuando`; los
 * consulta `resolverMapa`, no `resolver`. Cada `accion` es una de `ACCIONES`
 * de mapa.js (una prueba lo comprueba: esta hoja no importa mapa.js). El orden
 * es el de la ayuda. */
export const ATAJOS_MAPA = [
  { accion: 'anterior',        tecla: 'ArrowLeft',               hace: 'atajo.mapa.anterior' },
  { accion: 'siguiente',       tecla: 'ArrowRight',              hace: 'atajo.mapa.siguiente' },
  { accion: 'marcaAnterior',   tecla: 'ArrowLeft',  shift: true, hace: 'atajo.mapa.marcaAnterior' },
  { accion: 'marcaSiguiente',  tecla: 'ArrowRight', shift: true, hace: 'atajo.mapa.marcaSiguiente' },
  { accion: 'primero',         tecla: 'Home',                    hace: 'atajo.mapa.primero' },
  { accion: 'ultimo',          tecla: 'End',                     hace: 'atajo.mapa.ultimo' },
  { accion: 'paginaAnterior',  tecla: 'PageUp',                  hace: 'atajo.mapa.paginaAnterior' },
  { accion: 'paginaSiguiente', tecla: 'PageDown',                hace: 'atajo.mapa.paginaSiguiente' },
  { accion: 'acercar',         tecla: '+',                       hace: 'atajo.mapa.acercar' },
  { accion: 'alejar',          tecla: '-',                       hace: 'atajo.mapa.alejar' },
  { accion: 'todo',            tecla: '0',                       hace: 'atajo.mapa.todo' },
  { accion: 'ir',              tecla: 'Enter',                   hace: 'atajo.mapa.ir' },
];

/* Los del módulo Edición: solo para la ayuda y para `resolverEdicion`, que los
 * consulta `edicion-acciones.js` (no `resolver`: F2 no choca con ATAJOS). Cada
 * `accion` es la que ese módulo ejecuta; `rellenar` y `revisar` son del editor
 * de disco, que atiende su propio teclado, y aquí solo se describen. */
export const ATAJOS_EDICION = [
  { accion: 'editar',    tecla: 'e',                hace: 'edicion.atajo.editar' },
  { accion: 'renombrar', tecla: 'F2',               hace: 'edicion.atajo.renombrar' },
  { accion: 'borrar',    tecla: 'Delete',           hace: 'edicion.atajo.borrar' },
  { accion: 'todas',     tecla: 'a', ctrl: true,     hace: 'edicion.atajo.todas' },
  { accion: 'quitarSel', tecla: 'Escape',           hace: 'edicion.atajo.quitarSel' },
  { accion: 'rellenar',  tecla: 'd', ctrl: true,     hace: 'edicion.atajo.rellenar' },
  { accion: 'revisar',   tecla: 'Enter', ctrl: true, hace: 'edicion.atajo.revisar' },
];

/* Los del módulo Podcasts en modo podcast. Van en tabla aparte —como los de
 * Edición— porque la L choca con `letra` de la tabla principal: `resolver`
 * consulta ATAJOS (donde `letra` lleva la condición `sinPodcast`) y main.js
 * consulta esta con `resolverPodcast` solo cuando suena un podcast. Cada
 * `accion` es una de las de `montarTeclado` (main.js); una prueba lo comprueba.
 * El orden es el de la ayuda. */
export const ATAJOS_PODCAST = [
  { grupo: 'podcasts', accion: 'saltarAtras',   tecla: 'j', hace: 'podcasts.atajoAtras' },
  { grupo: 'podcasts', accion: 'saltarAdelante', tecla: 'l', hace: 'podcasts.atajoAdelante' },
  { grupo: 'podcasts', accion: 'velocidadBaja', tecla: '[', hace: 'podcasts.atajoVelocidadBaja' },
  { grupo: 'podcasts', accion: 'velocidadSube', tecla: ']', hace: 'podcasts.atajoVelocidadAlta' },
];

/* Las teclas de medios del teclado, los auriculares y los mandos del sistema.
 * Las atiende MediaSession (`registrarSistema`, engine.js); `sistema` son los
 * nombres de acción que allí se registran, e `iconos` los de icons.js con
 * los que se dibuja la tecla. */
export const TECLAS_MEDIOS = [
  { sistema: ['play', 'pause'], iconos: ['play', 'pause'], nombre: 'medios.nombre.reproducir', hace: 'medios.hace.reproducir' },
  { sistema: ['previoustrack'], iconos: ['prev'],          nombre: 'medios.nombre.anterior',   hace: 'medios.hace.anterior' },
  { sistema: ['nexttrack'],     iconos: ['next'],          nombre: 'medios.nombre.siguiente',  hace: 'medios.hace.siguiente' },
  { sistema: ['stop'],          iconos: ['parar'],         nombre: 'medios.nombre.parar',      hace: 'medios.hace.parar' },
];

/* Identificador estable de una entrada, para el `data-atajo` de la ayuda y
 * los mensajes de error: «Ctrl+z», «Shift+ArrowRight», «Espacio». */
export function claveDe(atajo) {
  return [atajo.ctrl && 'Ctrl', atajo.shift && 'Shift', atajo.tecla === ' ' ? 'Espacio' : atajo.tecla]
    .filter(Boolean).join('+');
}

function coincide(atajo, evento) {
  if (evento.altKey) return false;
  if (!!atajo.ctrl !== !!(evento.ctrlKey || evento.metaKey)) return false;
  const key = evento.key || '';
  const deUnCaracter = key.length === 1;
  if ((deUnCaracter ? key.toLowerCase() : key) !== atajo.tecla) return false;
  return deUnCaracter || !!atajo.shift === !!evento.shiftKey;
}

/* La entrada que corresponde a un keydown en un contexto dado, o null. El
 * contexto lo describe main.js:
 * { hayDialogo, escribiendo, filaMarcada, enPlaylist, carcasa, podcast }.
 *
 * Con un diálogo abierto no responde ningún atajo: las teclas son del diálogo
 * (Espacio pulsa su botón, no pausa la música de detrás).
 *
 * Recorre TODA la tabla y se queda con la primera entrada que casa y cuya
 * condición se cumple: si una tecla tiene dos dueños con condiciones
 * complementarias —la L, que es «letra» en música y «+30 s» en podcast—, el que
 * no aplica deja seguir buscando, en vez de tapar al otro. */
export function resolver(evento, contexto) {
  if (contexto.hayDialogo) return null;
  for (const atajo of ATAJOS) {
    if (!coincide(atajo, evento)) continue;
    const cuando = atajo.cuando || 'sinEscribir';
    const aplica = CONDICIONES[cuando];
    if (!aplica) {
      throw new Error(`El atajo «${claveDe(atajo)}» tiene la condición «${cuando}», que no existe: usa una de ${Object.keys(CONDICIONES).join(', ')}`);
    }
    if (aplica(contexto)) return atajo;
  }
  return null;
}

/* La entrada de ATAJOS_MAPA que corresponde a un keydown con la banda del
 * mapa enfocada, o null. Con la regla de `coincide`, `+` casa en cualquier
 * teclado (las teclas de un carácter ignoran Shift) y Ctrl+`+`, Ctrl+`-`,
 * Ctrl+`0` y Ctrl+→ no casan: siguen siendo el zoom del navegador y «pista
 * siguiente». */
export function resolverMapa(evento) {
  return ATAJOS_MAPA.find((a) => coincide(a, evento)) || null;
}

/* La entrada de ATAJOS_EDICION que corresponde a un keydown, o null. Mismo
 * `coincide` que el resto: Ctrl vale como ⌘ y con Alt no casa nada. */
export function resolverEdicion(evento) {
  return ATAJOS_EDICION.find((a) => coincide(a, evento)) || null;
}

/* La entrada de ATAJOS_PODCAST que corresponde a un keydown, o null. La llama
 * main.js solo en modo podcast; `coincide` es el mismo de siempre. */
export function resolverPodcast(evento) {
  return ATAJOS_PODCAST.find((a) => coincide(a, evento)) || null;
}

/* El número de emisora de una tecla 1–9 (1–9) o 0 si no lo es. El 1–9 no es una
 * entrada de ATAJOS —el rango no cabe en la tabla—, así que la vista de radio
 * pregunta aquí en vez de que main.js compare teclas a mano; con modificadores
 * no vale, para no pisar Ctrl+1 del navegador. */
export function emisoraDe(evento) {
  if (evento.ctrlKey || evento.metaKey || evento.altKey || evento.shiftKey) return 0;
  return /^[1-9]$/.test(evento.key) ? Number(evento.key) : 0;
}
