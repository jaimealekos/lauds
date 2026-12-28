/* Configuración — los ajustes de toda la instalación, y la ayuda.
 *
 * La pantalla tiene tres secciones. «Reproductor Windows» solo sale en la
 * aplicación de Windows, que es la única que puede aplicar un «siempre
 * encima» de verdad. «Biblioteca» sale siempre, con el interruptor del mapa,
 * que se guarda en este dispositivo y no en la instalación. «Ayuda» sale
 * siempre —también en la web normal y en el móvil— con la lista de atajos de
 * teclado (ayuda.js), así que la pantalla nunca queda vacía y no hace falta
 * avisar de que no hay ajustes.
 *
 * La carcasa no habla con la API: no tiene sesión ni token. La página es el
 * único cliente con sesión y hace de puente, avisándole por
 * `window.laudsSiempreEncima(activo)` y `window.laudsBandejaSistema(activo)`
 * DESPUÉS de que el guardado vaya bien, para que lo que se ve y lo que está
 * guardado no se separen.
 *
 * El arranque con Windows no es un ajuste de la instalación: vive en el
 * registro de cada máquina y solo lo mueven `window.laudsArranqueWindows` y
 * `window.laudsArranqueWindowsEstado`, sin PUT de por medio.
 *
 * Tanto `window.laudsCarcasa` como los demás puentes los pone la carcasa. En un
 * navegador normal no existe ninguno, así que aquí no se llama a los puentes
 * sin comprobar antes que son funciones.
 */

import { api } from './api.js';
import { toast, interruptor } from './ui.js';
import { I } from './icons.js';
import { vistaAyuda } from './ayuda.js';
import { fmtNum, esc } from './fmt.js';
import { texto, plural } from './idiomas.js';
import { leerPreferencias, guardarPreferencia } from './mapa.js';
import { state, laudstatsDisponible } from './store.js';
import { tarjetaSoulseek, rellenarSoulseek, engancharSoulseek } from './soulseek-opciones.js';
import { tarjetaPodcasts, CAMPOS_PODCASTS } from './podcasts-opciones.js';
import { filaCarpetas, leerPares, engancharCarpetas, hayQueAvisar } from './edicion-carpetas-opcion.js';

// La casilla del mapa de la biblioteca: la pinta `seccionBiblioteca` y la
// reconoce el manejador de `engancharConfig`.
const ID_MAPA = 'cfg-mapa';

/* Los ajustes que se han traído una vez. `arrancarAjustes` los deja aquí al
 * arrancar la carcasa y `leerAjustes` los completa en cuanto se entra a la
 * pantalla; a partir de ahí no se vuelve a pedir, y el interruptor sabe con qué
 * valor pintarse sin esperar a la red. */
let cache = null;

/* Se llama desde boot(), sin `await`, para no retrasar la interfaz. Pide los
 * ajustes en TODAS las plataformas (no solo la carcasa) y los deja en la caché,
 * avisa al puente si lo hay y emite `lauds:ajustes`. Si el GET falla no se
 * guarda copia local y la ventana se queda como estaba. El fallo se deja en
 * `console.warn` a propósito y no se avisa en pantalla: al arrancar la carcasa
 * puede no haber sesión todavía y ese GET fallaría en cada apertura, así que un
 * aviso en pantalla sería ruido en cada arranque; la consecuencia real es solo
 * que la ventana no queda encima hasta que se abra la pantalla de
 * configuración. */
export async function arrancarAjustes() {
  try {
    cache = await api.ajustes();
  } catch (err) {
    console.warn(`No se pudieron leer los ajustes al arrancar: ${err.message}`);
    return null;
  }
  if (typeof window.laudsSiempreEncima === 'function') {
    window.laudsSiempreEncima(!!cache.siempreEncima);
  }
  if (typeof window.laudsBandejaSistema === 'function') {
    window.laudsBandejaSistema(!!cache.bandejaSistema);
  }
  if (typeof window.laudsAtajoVentana === 'function') {
    Promise.resolve()
      .then(() => window.laudsAtajoVentana(cache.atajoVentana || ''))
      .catch(console.warn);
  }
  avisarAjustes(cache);
  return cache;
}

/* La caché de ajustes, o `null` si todavía no se han leído. Síncrona: la usa el
 * menú de main.js para decidir si pinta la fila «Radio». */
export function ajustesAhora() {
  return cache;
}

/* Avisa a quien escuche —el menú de main.js— de que los ajustes han cambiado,
 * con los ajustes nuevos en `detail`. Se salta en los entornos de prueba que no
 * traen un documento de verdad. */
/* Si la carcasa no puede escribir o borrar la entrada de arranque de Windows, el
 * error llega como promesa rechazada: se enseña, no se pierde. */
function avisarErrorArranque(err) {
  const motivo = err && err.message ? err.message : String(err);
  toast(texto('config.errorArranqueWindows', { error: motivo }), { error: true });
}

/* El arranque con Windows ya no es un ajuste de la instalación: vive en el
 * registro de cada máquina y solo lo mueven los dos puentes de la carcasa. La
 * fila no se pinta sin los dos; al pintar se pregunta su estado y al cambiar se
 * pide el cambio. Cargar ajustes no toca el registro. */
function hayPuentesArranque() {
  return typeof window !== 'undefined'
    && typeof window.laudsArranqueWindows === 'function'
    && typeof window.laudsArranqueWindowsEstado === 'function';
}

export function filaArranqueWindows() {
  if (!hayPuentesArranque()) return '';
  return `
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.arranqueWindows')}</div>
        <div class="config-ayuda">${texto('config.arranqueWindowsAyuda')}</div>
      </div>
      ${interruptor('cfg-arranque-windows', { activo: false, etiqueta: texto('config.arranqueWindows') })}
    </div>`;
}

export async function rellenarArranqueWindows() {
  if (!hayPuentesArranque()) return false;
  try {
    const activo = await window.laudsArranqueWindowsEstado();
    const input = typeof document !== 'undefined' ? document.getElementById('cfg-arranque-windows') : null;
    if (input) input.checked = !!activo;
    return !!activo;
  } catch (err) {
    avisarErrorArranque(err);
    return false;
  }
}

async function guardarArranqueWindows(input) {
  if (!hayPuentesArranque()) return;
  const activo = !!input.checked;
  input.disabled = true;
  try {
    await window.laudsArranqueWindows(activo);
  } catch (err) {
    input.checked = !activo;
    avisarErrorArranque(err);
  } finally {
    input.disabled = false;
  }
}

function avisarAjustes(ajustes) {
  if (typeof document === 'undefined' || typeof document.dispatchEvent !== 'function') return;
  document.dispatchEvent(new CustomEvent('lauds:ajustes', { detail: ajustes }));
}

/* La fila «Radio» del menú, justo DETRÁS de «Explorador» y solo con el módulo
 * encendido. Pura y exportada para poder probarla sin cargar main.js. */
export function filaRadioNav(entradas, ajustes) {
  if (!ajustes || !ajustes.radioActivo) return entradas;
  const i = entradas.findIndex(([ruta]) => ruta === 'explorador');
  if (i === -1) return entradas;
  return [...entradas.slice(0, i + 1), ['radio', texto('nav.radio'), 'radio'], ...entradas.slice(i + 1)];
}

/* Decisión pura, sin DOM ni red: se busca música nueva al arrancar solo si
 * esto es la carcasa y el ajuste vale el booleano `true` exacto. La consulta
 * `main.js` con los mismos ajustes que devolvió `arrancarAjustes`, sin pedir
 * otra vez el GET. */
export function debeBuscarAlArrancar(ajustes, esCarcasa) {
  return esCarcasa === true && !!ajustes && ajustes.buscarMusicaNuevaAlArrancar === true;
}

/* La tecla de un `event.code` para el atajo de la ventana: una letra, un dígito
 * o F1-F24. Cualquier otra cosa devuelve null. Pura, como comboDeEvento. */
function teclaDeCodigo(code) {
  if (typeof code !== 'string') return null;
  let m = /^Key([A-Z])$/.exec(code);
  if (m) return m[1];
  m = /^Digit([0-9])$/.exec(code);
  if (m) return m[1];
  m = /^F([1-9]|1[0-9]|2[0-4])$/.exec(code);
  if (m) return 'F' + m[1];
  return null;
}

/* Devuelve la combinación de un evento de teclado como «Ctrl+Alt+L», o null si
 * no vale como atajo: hace falta al menos un modificador y una letra, un dígito
 * o una tecla de F1 a F24. Pura, para poder probarla en Node sin teclado. */
export function comboDeEvento(evento) {
  if (!evento) return null;
  const modificadores = [];
  if (evento.ctrlKey) modificadores.push('Ctrl');
  if (evento.altKey) modificadores.push('Alt');
  if (evento.shiftKey) modificadores.push('Shift');
  if (evento.metaKey) modificadores.push('Win');
  if (modificadores.length === 0) return null;
  const tecla = teclaDeCodigo(evento.code);
  if (!tecla) return null;
  return modificadores.concat(tecla).join('+');
}

/* Decide qué se dice al acabar una búsqueda de música nueva. Es la hermana de
 * `debeBuscarAlArrancar`: una dice si se busca al arrancar y esta qué se cuenta
 * al terminar. Pura y sin DOM, para poder probarla suelta.
 *
 * Callarse sin novedad solo vale en la búsqueda automática del arranque, donde
 * el aviso es ruido en cada apertura; pulsando el botón a mano el silencio
 * dejaría sin saber si ha funcionado, así que ahí siempre se dice algo. El
 * texto de `pistas > 0` sale igual que antes de mover esto aquí. */
export function avisoDeBusqueda({ pistas, discos, silenciosoSinNovedad }) {
  if (pistas > 0) {
    if (discos > 0) {
      return texto('config.avisoMusicaNuevaConDiscos', {
        n: fmtNum(pistas), pistaPalabra: plural('config.pistaNueva', pistas),
        m: fmtNum(discos), discoPalabra: plural('config.disco', discos),
      });
    }
    return texto('config.avisoMusicaNueva', { n: fmtNum(pistas), pistaPalabra: plural('config.pistaNueva', pistas) });
  }
  if (silenciosoSinNovedad) return null;
  return texto('config.avisoSinNovedad');
}

/* Devuelve los ajustes, pidiéndolos solo la primera vez. La pantalla la llama
 * antes de pintarse; si ya vinieron al arrancar, no cuesta ninguna petición. */
export async function leerAjustes() {
  if (!cache) cache = await api.ajustes();
  return cache;
}

/* La sección «Biblioteca»: el interruptor del mapa, con `visible` como estado,
 * el de las reproducciones de cada pista, con `repro`, y el de «Cheat codes»,
 * con `cheat`, justo debajo. Pura, para poder probarla. El del mapa es de este
 * dispositivo (localStorage); los otros dos, de la instalación (ajustes del
 * servidor). */
export function seccionBiblioteca(visible, repro, cheat = false) {
  return `
  <section class="config-seccion">
    <h2 class="config-titulo">${texto('vista.biblioteca')}</h2>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('mapa.titulo')}</div>
        <div class="config-ayuda">${texto('config.mapaAyuda')}</div>
      </div>
      ${interruptor(ID_MAPA, { activo: visible, etiqueta: texto('mapa.titulo') })}
    </div>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.mostrarRepro')}</div>
        <div class="config-ayuda">${texto('config.mostrarReproAyuda')}</div>
      </div>
      ${interruptor('cfg-mostrar-repro', { activo: !!repro, etiqueta: texto('config.mostrarRepro') })}
    </div>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.cheatCodes')}</div>
        <div class="config-ayuda">${texto('config.cheatCodesAyuda')}</div>
      </div>
      ${interruptor('cfg-cheat-codes', { activo: !!cheat, etiqueta: texto('config.cheatCodes') })}
    </div>
  </section>`;
}

/* Guarda lo que marca la casilla del mapa. Si el almacén no deja guardar,
 * devuelve la casilla a como estaba y da `false` para que quien llama avise.
 * `almacen` solo lo pasan las pruebas. */
export function aplicarOpcionMapa(input, almacen) {
  if (guardarPreferencia('visible', input.checked, almacen)) return true;
  input.checked = !input.checked;
  return false;
}

/* Las listas de los dos desplegables del módulo Radio, las mismas que valida
 * el servidor (radio-ajustes). */
const MINUTOS_DIRECTO = [5, 10, 15, 30, 45, 60, 90, 120];
const DIAS_HISTORIAL = [3, 7, 14, 30, 60, 90, 180, 365];

/* Las opciones de un desplegable, con la elegida marcada. */
function opcionesSelect(valores, elegido, claveTexto) {
  return valores.map((n) =>
    `<option value="${n}"${n === elegido ? ' selected' : ''}>${texto(claveTexto, { n })}</option>`).join('');
}

/* Las raíces de la biblioteca, para la carpeta automática de Soulseek. */
const raicesDeLaBiblioteca = () => {
  const seccion = state.indexMeta && state.indexMeta.section;
  return (seccion && seccion.locations) || [];
};

/* La sección «Módulos» de la pantalla de configuración: la tarjeta del módulo
 * Radio con su interruptor y, SOLO con el módulo encendido, sus cuatro
 * opciones. Pura, para poder probarla: las opciones no se ocultan, no se
 * pintan. */
export function seccionModulos(ajustes) {
  const a = ajustes || {};
  const activo = !!a.radioActivo;
  const hayLaudstats = laudstatsDisponible();
  const opciones = activo ? `
      <div class="modulo-opciones-in">
        <div class="modulo-opcion">
          <div class="config-texto">
            <label class="config-etiqueta" for="cfg-radio-minutos">${texto('cfg.radio.pausa')}</label>
            <div class="config-ayuda" id="cfg-radio-minutos-ayuda">${texto('cfg.radio.pausaAyuda')}</div>
          </div>
          <select class="campo-select" id="cfg-radio-minutos" aria-describedby="cfg-radio-minutos-ayuda">
            ${opcionesSelect(MINUTOS_DIRECTO, a.radioMinutosDirecto, 'cfg.radio.minutos')}
          </select>
        </div>
        <div class="modulo-opcion">
          <div class="config-texto">
            <label class="config-etiqueta" for="cfg-radio-dias">${texto('cfg.radio.historial')}</label>
            <div class="config-ayuda" id="cfg-radio-dias-ayuda">${texto('cfg.radio.historialAyuda')}</div>
          </div>
          <select class="campo-select" id="cfg-radio-dias" aria-describedby="cfg-radio-dias-ayuda">
            ${opcionesSelect(DIAS_HISTORIAL, a.radioDiasHistorial, 'cfg.radio.dias')}
          </select>
        </div>
        <div class="modulo-opcion">
          <div class="config-texto">
            <div class="config-etiqueta">${texto('cfg.radio.inicio')}</div>
            <div class="config-ayuda">${texto('cfg.radio.inicioAyuda')}</div>
          </div>
          ${interruptor('cfg-radio-inicio', { activo: !!a.radioEnInicio, etiqueta: texto('cfg.radio.inicio') })}
        </div>
        ${hayLaudstats ? `<div class="modulo-opcion">
          <div class="config-texto">
            <div class="config-etiqueta">${texto('cfg.radio.laudstats')}</div>
            <div class="config-ayuda">${texto('cfg.radio.laudstatsAyuda')}</div>
          </div>
          ${interruptor('cfg-radio-laudstats', { activo: !!a.radioTiempoEnLaudstats, etiqueta: texto('cfg.radio.laudstats') })}
        </div>` : ''}
      </div>` : '';
  return `
  <section class="config-seccion">
    <h2 class="config-titulo">${texto('cfg.modulos.titulo')}</h2>
    <div class="modulo${activo ? ' activo' : ''}" id="modulo-radio">
      <div class="config-fila modulo-cab">
        <span class="modulo-icono">${I.radio}</span>
        <div class="config-texto">
          <div class="config-etiqueta">${texto('cfg.radio.titulo')}</div>
          <div class="config-ayuda">${activo ? texto('cfg.modulos.radioAyuda') : texto('cfg.modulos.radioApagadaAyuda')}</div>
        </div>
        ${interruptor('cfg-radio-activo', { activo, etiqueta: texto('cfg.radio.titulo') })}
      </div>
      <div class="modulo-opciones" id="modulo-radio-opciones">
        ${opciones}
      </div>
    </div>
    ${tarjetaPodcasts(ajustes)}
    ${tarjetaEdicion(ajustes)}
    ${tarjetaSoulseek(ajustes, { raices: raicesDeLaBiblioteca() })}
    ${tarjetaApuntes(ajustes)}
  </section>`;
}

/* La tarjeta del módulo Edición: el interruptor y, siempre debajo, el editor de
 * pares {plex, local}. Encendida añade la línea que avisa de que se escribe en
 * los ficheros. Sin pares, el interruptor va deshabilitado con su motivo. Pura. */
export function tarjetaEdicion(ajustes) {
  const a = ajustes || {};
  const activo = !!a.edicionActivo;
  const pares = Array.isArray(a.edicionCarpetas) ? a.edicionCarpetas : [];
  const sinPares = pares.length === 0;
  const aviso = activo
    ? `\n          <div class="config-ayuda ed-modulo-aviso">${texto('edicion.modulo.aviso')}</div>` : '';
  const falta = `\n          <div class="config-ayuda ed-modulo-aviso" id="ed-carp-faltan"${sinPares ? '' : ' hidden'}>${texto('edicion.carpetas.faltan')}</div>`;
  const sugerencias = raicesDeLaBiblioteca();
  return `<div class="modulo${activo ? ' activo' : ''}" id="modulo-edicion">
      <div class="config-fila modulo-cab">
        <span class="modulo-icono">${I.lapiz}</span>
        <div class="config-texto">
          <div class="config-etiqueta">${texto('edicion.modulo.nombre')}</div>
          <div class="config-ayuda">${texto('edicion.modulo.ayuda')}</div>${aviso}${falta}
        </div>
        ${interruptor('cfg-modulo-edicion', {
          activo, etiqueta: texto('edicion.modulo.nombre'),
          deshabilitado: sinPares, descrito: sinPares ? 'ed-carp-faltan' : '',
        })}
      </div>
      ${filaCarpetas(pares, { sugerencias })}
    </div>`;
}

/* La tarjeta del módulo «Apuntes»: sin opciones, solo el interruptor. La
 * ayuda cambia según esté encendido o apagado, con las claves del módulo. Pura. */
export function tarjetaApuntes(ajustes) {
  const activo = !!(ajustes && ajustes.apuntesActivo);
  return `<div class="modulo${activo ? ' activo' : ''}" id="modulo-apuntes">
      <div class="config-fila modulo-cab">
        <span class="modulo-icono">${I.cuaderno}</span>
        <div class="config-texto">
          <div class="config-etiqueta">${texto('apuntesPl.nombre')}</div>
          <div class="config-ayuda">${texto(activo ? 'apuntesPl.ayuda' : 'apuntesPl.ayudaApagado')}</div>
        </div>
        ${interruptor('cfg-modulo-apuntes', { activo, etiqueta: texto('apuntesPl.nombre') })}
      </div>
    </div>`;
}

/* El HTML de la pantalla. La sección del reproductor solo en la carcasa, con
 * el interruptor en el valor guardado; la de la biblioteca y la de ayuda
 * siempre. En el móvil la lista de atajos empieza plegada: sin ratón ni
 * puntero fino casi nunca hay teclado, y desplegarla es un toque. */
export function vistaConfig() {
  const carcasa = window.laudsCarcasa === true;
  const buscar = !!(cache && cache.buscarMusicaNuevaAlArrancar);
  const bandeja = !!(cache && cache.bandejaSistema);
  const atajo = (cache && cache.atajoVentana) || '';
  const activo = !!(cache && cache.siempreEncima);
  const filaArranque = filaArranqueWindows();
  const windows = carcasa ? `
  <section class="config-seccion">
    <h2 class="config-titulo">${texto('config.reproductorWindows')}</h2>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.buscarAlArrancar')}</div>
        <div class="config-ayuda">${texto('config.buscarAlArrancarAyuda')}</div>
      </div>
      ${interruptor('cfg-buscar-al-arrancar', { activo: buscar, etiqueta: texto('config.buscarAlArrancar') })}
    </div>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.bandejaSistema')}</div>
        <div class="config-ayuda">${texto('config.bandejaSistemaAyuda')}</div>
      </div>
      ${interruptor('cfg-bandeja-sistema', { activo: bandeja, etiqueta: texto('config.bandejaSistema') })}
    </div>
    ${filaArranque}
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.siempreEncima')}</div>
        <div class="config-ayuda">${texto('config.siempreEncimaAyuda')}</div>
      </div>
      ${interruptor('cfg-siempre-encima', { activo, etiqueta: texto('config.siempreEncima') })}
    </div>
    <div class="config-fila">
      <div class="config-texto">
        <div class="config-etiqueta">${texto('config.atajoVentana')}</div>
        <div class="config-ayuda">${texto('config.atajoVentanaAyuda')}</div>
      </div>
      <div class="config-atajo">
        <button type="button" id="cfg-atajo-ventana">${esc(atajo || texto('config.atajoVentanaNinguno'))}</button>
        <button type="button" id="cfg-atajo-quitar"${atajo ? '' : ' disabled'}>${texto('config.atajoVentanaQuitar')}</button>
      </div>
    </div>
  </section>` : '';
  return `<div class="config">${windows}${seccionBiblioteca(leerPreferencias().visible, !!(cache && cache.mostrarReproducciones), !!(cache && cache.cheatCodes))}
  ${seccionModulos(cache)}
  <section class="config-seccion">
    <h2 class="config-titulo">${texto('config.tituloAyuda')}</h2>
    ${vistaAyuda({
      carcasa, plegada: matchMedia('(hover: none) and (pointer: coarse)').matches,
      edicion: !!(ajustesAhora() && ajustesAhora().edicionActivo),
    })}
  </section>
</div>`;
}

/* Registro delegado sobre #vista, que no se repinta nunca: el escuchador
 * atiende el interruptor aunque la pantalla se escriba después dentro de
 * `startViewTransition`. Se engancha una sola vez, desde montarEventos(). */
let enganchado = false;

/* La única lista que liga cada casilla con la clave del ajuste, salvo la del
 * mapa, que es del dispositivo: el manejador la consulta para no repetir el
 * id en dos sitios. */
const INTERRUPTORES = {
  'cfg-siempre-encima': 'siempreEncima',
  'cfg-buscar-al-arrancar': 'buscarMusicaNuevaAlArrancar',
  'cfg-bandeja-sistema': 'bandejaSistema',
  'cfg-radio-activo': 'radioActivo',
  'cfg-radio-inicio': 'radioEnInicio',
  'cfg-radio-laudstats': 'radioTiempoEnLaudstats',
  'cfg-podcasts-activo': 'podcastsActivo',
  'cfg-podcasts-inicio': 'podcastsEnInicio',
  'cfg-podcasts-cuenta-menu': 'podcastsCuentaEnMenu',
  'cfg-podcasts-laudstats': 'podcastsTiempoEnLaudstats',
  'cfg-modulo-edicion': 'edicionActivo',
  'cfg-modulo-soulseek': 'soulseekActivo',
  'cfg-modulo-apuntes': 'apuntesActivo',
  'cfg-sk-etiquetas': 'soulseekEtiquetar',
  'cfg-mostrar-repro': 'mostrarReproducciones',
  'cfg-cheat-codes': 'cheatCodes',
};

/* Los dos desplegables del módulo Radio, con la misma idea: id -> clave del
 * ajuste. Se enganchan en el mismo `change` delegado que los interruptores,
 * pero guardan un número, no un booleano. */
const SELECTS = {
  'cfg-radio-minutos': 'radioMinutosDirecto',
  'cfg-radio-dias': 'radioDiasHistorial',
  'cfg-podcasts-minutos': 'podcastsMinutosRefresco',
};

/* Los desplegables cuyo valor es texto, no número: se guardan tal cual. */
const SELECTS_TEXTO = { 'cfg-sk-calidad': 'soulseekCalidad', 'cfg-sk-modo': 'soulseekModo' };

/* El guardado compartido por los dos interruptores y Ctrl+T: manda el PUT con
 * los campos que cambian, deja la caché con el resultado y avisa al puente si
 * lo hay. Lanza si el PUT falla; quien llama decide el aviso y si toca revertir
 * la pantalla. */
async function guardarYAplicar(campos) {
  const nuevos = await api.guardarAjustes(campos);
  cache = nuevos;
  if (typeof window.laudsSiempreEncima === 'function') {
    window.laudsSiempreEncima(!!nuevos.siempreEncima);
  }
  if (typeof window.laudsBandejaSistema === 'function') {
    window.laudsBandejaSistema(!!nuevos.bandejaSistema);
  }
  if (typeof window.laudsAtajoVentana === 'function') {
    Promise.resolve()
      .then(() => window.laudsAtajoVentana(nuevos.atajoVentana || ''))
      .catch(console.warn);
  }
  avisarAjustes(nuevos);
  return nuevos;
}

// Lo usa soulseek-opciones.js para guardar el puerto y la carpeta.
export { guardarYAplicar as guardarAjustes };

/* Repinta el botón del atajo con el valor de la caché: el guardado o el
 * descarte de la captura lo dejan al día sin volver a pintar la pantalla. */
function pintaBotonAtajo() {
  if (typeof document === 'undefined') return;
  const boton = document.getElementById('cfg-atajo-ventana');
  const quitar = document.getElementById('cfg-atajo-quitar');
  const atajo = (cache && cache.atajoVentana) || '';
  if (boton) {
    boton.textContent = atajo || texto('config.atajoVentanaNinguno');
    boton.classList.remove('capturando');
  }
  if (quitar) quitar.disabled = !atajo;
}

// La función que suelta el keydown de la captura, o null si no se está grabando.
let terminarCaptura = null;

/* Entra en captura: el botón lo dice y se escucha el teclado en fase de captura
 * para que los atajos de la app no se disparen mientras se graba. Escape
 * cancela; Backspace/Delete sin modificadores quitan el atajo; cualquier otra
 * tecla válida se guarda. */
function empezarCapturaAtajo(boton) {
  if (terminarCaptura) return;
  boton.classList.add('capturando');
  boton.textContent = texto('config.atajoVentanaPulsa');
  const alPulsar = (evento) => {
    evento.preventDefault();
    evento.stopImmediatePropagation();
    if (evento.repeat) return;
    if (evento.key === 'Escape') {
      terminar();
      return;
    }
    if ((evento.key === 'Backspace' || evento.key === 'Delete')
        && !evento.ctrlKey && !evento.altKey && !evento.shiftKey && !evento.metaKey) {
      terminar();
      aplicarAtajoVentana('');
      return;
    }
    if (evento.key === 'Control' || evento.key === 'Alt' || evento.key === 'Shift' || evento.key === 'Meta') return;
    const combo = comboDeEvento(evento);
    if (!combo) return;
    terminar();
    aplicarAtajoVentana(combo);
  };
  const terminar = () => {
    window.removeEventListener('keydown', alPulsar, true);
    terminarCaptura = null;
    pintaBotonAtajo();
  };
  terminarCaptura = terminar;
  window.addEventListener('keydown', alPulsar, true);
}

/* Guarda el atajo y DESPUÉS se lo pasa a la carcasa. Si la carcasa rechaza el
 * registro (otra aplicación lo tiene), se revierte el ajuste y se avisa: lo que
 * se ve y lo que está aplicado no pueden separarse. */
async function aplicarAtajoVentana(combo) {
  const anterior = (cache && cache.atajoVentana) || '';
  try {
    await guardarYAplicar({ atajoVentana: combo });
    pintaBotonAtajo();
  } catch (err) {
    toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true });
    pintaBotonAtajo();
    return;
  }
  if (typeof window.laudsAtajoVentana === 'function') {
    try {
      await window.laudsAtajoVentana(combo);
    } catch (err) {
      try {
        await guardarYAplicar({ atajoVentana: anterior });
      } catch (err2) {
        console.warn(err2);
      }
      toast(texto('config.errorAtajoVentana', { error: err.message }), { error: true });
    }
  }
  pintaBotonAtajo();
}

/* La sección «Módulos» se rehace entera al encender o apagar el módulo: las
 * opciones solo existen con el módulo encendido (no se ocultan), así que no
 * vale con mover una clase. `idModulo` dice de qué tarjeta se parte (Radio o
 * Podcasts); da igual cuál, porque la sección es la misma.
 *
 * Repintar destruye el interruptor que se acaba de pulsar y, al devolverle el
 * foco, la vista saltaba arriba (tarea 46): el foco del interruptor nuevo caía
 * en una sección más alta. Se guarda el scroll del contenedor y se restaura al
 * repintar, y el foco vuelve sin arrastrar la vista. */
export function repintarModulos(ajustes, idModulo = 'modulo-radio') {
  const modulo = document.getElementById(idModulo);
  const seccion = modulo && modulo.closest && modulo.closest('.config-seccion');
  if (!seccion) return;
  /* Reemplazar la sección destruye el interruptor; se recuerda qué tenía el
   * foco (el propio interruptor, ya deshabilitado mientras vuela el PUT) para
   * devolvérselo al nuevo. */
  const idFoco = document.activeElement && document.activeElement.id;
  const vista = document.getElementById('vista');
  const alto = vista ? vista.scrollTop : 0;
  // El editor de carpetas no se repinta: conserva las filas a medias.
  const editor = seccion.querySelector('#ed-carpetas');
  seccion.outerHTML = seccionModulos(ajustes);
  if (editor) {
    const nuevoEditor = document.getElementById('ed-carpetas');
    if (nuevoEditor && nuevoEditor.parentNode) nuevoEditor.parentNode.replaceChild(editor, nuevoEditor);
  }
  if (vista) vista.scrollTop = alto;
  const defecto = {
    'modulo-podcasts': 'cfg-podcasts-activo',
    'modulo-edicion': 'cfg-modulo-edicion',
    'modulo-soulseek': 'cfg-modulo-soulseek',
  }[idModulo] || 'cfg-radio-activo';
  const nuevo = document.getElementById(idFoco || defecto);
  if (nuevo) nuevo.focus({ preventScroll: true });
  rellenarSoulseek();
}

export function engancharConfig() {
  if (enganchado) return;
  enganchado = true;
  engancharSoulseek();
  const vista = document.getElementById('vista');
  engancharCarpetas(vista, {
    guardados: () => (cache && cache.edicionCarpetas) || [],
    alGuardar: async (pares) => {
      const antesActiva = !!(cache && cache.edicionActivo);
      const nuevos = await guardarYAplicar({ edicionCarpetas: pares });
      if (antesActiva !== !!nuevos.edicionActivo) repintarModulos(nuevos, 'modulo-edicion');
      return nuevos;
    },
  });
  vista.addEventListener('change', async (e) => {
    const input = e.target;
    // El del mapa es de este dispositivo: se guarda en el acto en localStorage,
    // sin el PUT de los ajustes de la instalación.
    if (input && input.id === ID_MAPA) {
      if (!aplicarOpcionMapa(input)) toast(texto('config.errorGuardarMapa'), { error: true });
      return;
    }
    // El arranque con Windows no es un ajuste: lo mueve el puente de la carcasa.
    if (input && input.id === 'cfg-arranque-windows') {
      guardarArranqueWindows(input);
      return;
    }
    if (input && input.id === 'cfg-modulo-edicion' && input.checked && hayQueAvisar(leerPares(vista), true)) {
      input.checked = false;
      const falta = document.getElementById('ed-carp-faltan');
      if (falta) falta.hidden = false;
      return;
    }
    const clave = input && (INTERRUPTORES[input.id] || SELECTS[input.id] || SELECTS_TEXTO[input.id] || CAMPOS_PODCASTS[input.id]);
    if (!clave) return;
    const esSelect = !!(input && (SELECTS[input.id] || SELECTS_TEXTO[input.id] || CAMPOS_PODCASTS[input.id]));
    const esTexto = !!(input && (SELECTS_TEXTO[input.id] || CAMPOS_PODCASTS[input.id]));

    const anterior = cache ? cache[clave] : undefined;
    input.disabled = true;   // mientras vuela el PUT, que no se pulse dos veces
    try {
      const valor = esTexto ? input.value : esSelect ? +input.value : input.checked;
      const nuevos = await guardarYAplicar({ [clave]: valor });
      if (esSelect) input.value = String(nuevos[clave]);
      else input.checked = !!nuevos[clave];
      if (clave === 'radioActivo' || clave === 'edicionActivo' || clave === 'apuntesActivo' || clave === 'soulseekActivo') repintarModulos(nuevos);
      else if (clave === 'podcastsActivo') repintarModulos(nuevos, 'modulo-podcasts');
    } catch (err) {
      // Se revierte al valor anterior y NO se toca la ventana: lo que se ve y
      // lo que está guardado no pueden separarse.
      if (esSelect) { if (anterior != null) input.value = String(anterior); }
      else input.checked = anterior;
      toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true });
    } finally {
      input.disabled = false;
    }
  });
  vista.addEventListener('click', (e) => {
    const boton = e.target;
    if (!boton) return;
    if (boton.id === 'cfg-atajo-ventana') {
      empezarCapturaAtajo(boton);
      return;
    }
    if (boton.id === 'cfg-atajo-quitar') {
      if (terminarCaptura) terminarCaptura();
      aplicarAtajoVentana('');
    }
  });
}

/* El aviso del siempre encima. Es puro y vive aparte para poder probarlo: lo
 * que se enseña tiene que ser el estado que quedó guardado, no el que se pidió.
 * Solo lo usa Ctrl+T; los interruptores de la pantalla no avisan porque ahí ya
 * se ve el interruptor moverse. */
export function avisoSiempreEncima(activo) {
  return activo ? texto('config.siempreEncimaActivado') : texto('config.siempreEncimaDesactivado');
}

/* Ctrl+T dentro del .exe: alterna «siempre encima» por el mismo camino que el
 * interruptor. El valor de partida sale de `leerAjustes` (caché o GET). Si la
 * pantalla está pintada, deja el interruptor en el valor nuevo. */
export async function alternarSiempreEncima() {
  let actual;
  try {
    actual = !!(await leerAjustes()).siempreEncima;
  } catch (err) {
    toast(texto('config.errorLeerAjuste', { error: err.message }), { error: true });
    return;
  }
  let nuevos;
  try {
    nuevos = await guardarYAplicar({ siempreEncima: !actual });
  } catch (err) {
    toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true });
    return;
  }
  // El aviso sale del valor que devolvió el servidor: lo que se enseña es lo
  // que quedó guardado, no lo que se pidió.
  toast(avisoSiempreEncima(!!nuevos.siempreEncima));
  const input = document.getElementById('cfg-siempre-encima');
  if (input) input.checked = !!nuevos.siempreEncima;
}
