/* LOS TRES BOTONES DE VENTANA DE LA APP DE WINDOWS.
 *
 * La app de Windows quita la barra de título del sistema y deja que la barra
 * superior de lauds haga de barra de ventana. Este módulo pinta minimizar,
 * maximizar/restaurar y cerrar al final de `.top-der`, y traduce los gestos de
 * la barra a llamadas al puente que pone la carcasa: `window.laudsVentana`.
 *
 * La marca la pone el servidor (`data-app="windows"` en `<body>`), pero los
 * botones solo salen si además existe el puente: copiar la URL con
 * `?app=windows` a un navegador no pinta nada. La página no se recarga nunca
 * —el enrutado va por hash—, así que montar una vez en boot() basta.
 *
 * El gesto de mover llama al puente en el `pointerdown` y sin preventDefault:
 * a partir de ahí quien mueve es Windows y la página ya no vuelve a saber de
 * ese ratón, así que aquí no hay nada que dependa de pointerup.
 */

import { I } from './icons.js';
import { texto } from './idiomas.js';

/* La marca del servidor Y el puente: hacen falta las dos. */
export function hayBarraVentana() {
  return !!(document.body && document.body.dataset.app === 'windows'
    && typeof window.laudsVentana === 'function');
}

/* true cuando el interior de la ventana ocupa la pantalla disponible dentro
 * del margen que deja el acoplado de Windows: 24 px de ancho y 40 px de alto.
 * Es una aproximación deliberada —no hay canal de vuelta desde la carcasa y la
 * ventana también se maximiza con Win+flecha o acoplándola— para decidir qué
 * icono enseña el botón del medio. Pura, sin DOM, para poder probarla. */
export function esMaximizada(anchoInterior, altoInterior, anchoDisponible, altoDisponible) {
  return anchoDisponible - anchoInterior <= 24
    && altoDisponible - altoInterior <= 40;
}

/* Hueco máximo entre dos pulsaciones para que cuenten como un doble clic, y
 * cuánto puede moverse el ratón entre una y otra. */
const MS_DOBLE_CLIC = 400;
const PX_DOBLE_CLIC = 8;

/* Dos pulsaciones seguidas y en el mismo sitio son un doble clic. Hay que
 * contarlo a mano porque no sirve el evento `dblclick`: en cuanto se llama a
 * «mover», el ratón se lo queda el bucle nativo de Windows y la página ya no
 * recibe el `pointerup`, así que el navegador nunca llega a completar el clic.
 * Pura, sin DOM, para poder probarla. */
export function esDobleClic(pulsacion, anterior) {
  return !!anterior
    && pulsacion.t - anterior.t <= MS_DOBLE_CLIC
    && Math.abs(pulsacion.x - anterior.x) <= PX_DOBLE_CLIC
    && Math.abs(pulsacion.y - anterior.y) <= PX_DOBLE_CLIC;
}

/* La chincheta: contorno con el título de fijar cuando está quitada; cabeza
 * rellena con el título de desfijar cuando está puesta. Es pura —solo mira el
 * booleano y las tablas— para poder probarla sin DOM. */
export function pintaChincheta(activa) {
  return {
    icono: activa ? I.fijada : I.fijar,
    titulo: texto(activa ? 'ventana.desfijar' : 'ventana.fijar'),
    on: activa,
  };
}

/* El puente se llama pelado, igual que `laudsSiempreEncima` en config.js y que
 * el JavaScript de atajos que inyecta la carcasa: `hayBarraVentana` ya ha
 * comprobado que existe antes de pintar nada, y un fallo suyo es un fallo de
 * programación que tiene que verse en la consola, no taparse. */
const llamar = (accion) => window.laudsVentana(accion);

/* Tiradores del borde de arriba. Al quitar la barra de título, Windows ya no
 * detecta el redimensionado de arriba —ese borde es área de cliente y encima
 * está WebView2—, así que el gesto se pide a mano. Cuelgan de document.body,
 * fuera de la tira, para que su pointerdown no dispare «mover». Se crean una
 * sola vez y los comparten la barra normal y la de la entrada. El estilo y las
 * medidas están en `.ventana-tirador` (app.css), junto a los botones. */
let tiradores = null;
function asegurarTiradores() {
  if (tiradores) return tiradores;
  tiradores = [];
  for (const [accion, clase] of [
    ['redimensionar-arriba', 'ventana-tirador-larga'],
    ['redimensionar-arriba-izquierda', 'ventana-tirador-izquierda'],
    ['redimensionar-arriba-derecha', 'ventana-tirador-derecha'],
  ]) {
    const t = document.createElement('div');
    t.className = 'ventana-tirador ' + clase;
    t.addEventListener('pointerdown', (e) => {
      if (e.button !== 0) return;
      e.preventDefault();
      llamar(accion);
    });
    document.body.appendChild(t);
    tiradores.push(t);
  }
  return tiradores;
}

/* El trozo común de las dos barras de ventana: los tres botones en `destino`,
 * el arrastre sobre `tira` y los tiradores compartidos. Devuelve cómo quitarlo
 * (la entrada lo hace al terminar; la barra normal se queda para siempre). */
export function montarControlesVentana(tira, destino, { conChincheta = true } = {}) {
  /* Chincheta: la primera, a la izquierda de minimizar. Solo sale si la
   * carcasa trae el puente; con un .exe viejo no está y el botón ni se pinta.
   * El aria-label es fijo; el estado activo lo llevan el icono, el title, `.on`
   * y aria-pressed. Cada respuesta de la carcasa se pinta tal cual llega. */
  if (conChincheta && typeof window.laudsChincheta === 'function') {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'icono-btn ventana-btn ventana-fijar';
    b.setAttribute('aria-label', texto('ventana.fijarEtiqueta'));
    const pintar = (activa) => {
      const p = pintaChincheta(activa);
      b.innerHTML = p.icono;
      b.title = p.titulo;
      b.classList.toggle('on', p.on);
      b.setAttribute('aria-pressed', String(p.on));
    };
    window.laudsChincheta('leer').then(pintar).catch((error) => console.error(error));
    b.addEventListener('click', () => {
      window.laudsChincheta('alternar').then(pintar).catch((error) => console.error(error));
    });
    destino.appendChild(b);
  }

  let central = null;
  for (const [accion, titulo, icono] of [
    ['minimizar', texto('ventana.minimizar'), I.minimizar],
    ['maximizar', texto('ventana.maximizar'), I.maximizar],
    ['cerrar-ventana', texto('ventana.cerrar'), I.x],
  ]) {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = 'icono-btn ventana-btn' + (accion === 'cerrar-ventana' ? ' ventana-cerrar' : '');
    b.title = titulo;
    b.innerHTML = icono;
    b.addEventListener('click', () => llamar(accion));
    destino.appendChild(b);
    if (accion === 'maximizar') central = b;
  }

  const listaTiradores = asegurarTiradores();
  const refrescar = () => {
    const max = esMaximizada(window.innerWidth, window.innerHeight,
      screen.availWidth, screen.availHeight);
    central.innerHTML = max ? I.restaurar : I.maximizar;
    central.title = max ? texto('ventana.restaurar') : texto('ventana.maximizar');
    /* Maximizada o a pantalla completa no hay nada que redimensionar y el
     * borde de arriba es de los botones. */
    for (const t of listaTiradores) t.hidden = max;
  };
  refrescar();
  window.addEventListener('resize', refrescar);

  /* Mover y maximizar solo valen en el hueco de la barra: sobre un mando, un
   * enlace, un campo, las pestañas del rail, la tecla «esc» de la búsqueda o la
   * lista de búsquedas recientes manda su propio gesto. Un doble clic maximiza
   * o restaura; el «mover» de su primera pulsación no estorba, porque sin
   * arrastre el bucle de Windows se cierra donde estaba. */
  const enLosMandos = (e) => e.target.closest('button, a, input, .rail-tabs, .q-esc, .recientes');
  let anterior = null;
  const alPulsar = (e) => {
    if (e.button !== 0 || enLosMandos(e)) return;
    const pulsacion = { t: e.timeStamp, x: e.clientX, y: e.clientY };
    const doble = esDobleClic(pulsacion, anterior);
    anterior = doble ? null : pulsacion;
    llamar(doble ? 'maximizar' : 'mover');
  };
  tira.addEventListener('pointerdown', alPulsar);

  return {
    quitar() {
      window.removeEventListener('resize', refrescar);
      tira.removeEventListener('pointerdown', alPulsar);
    },
  };
}

export function montarBarraVentana() {
  if (!hayBarraVentana()) return;
  const top = document.querySelector('.top');
  const der = top && top.querySelector('.top-der');
  if (!top || !der || der.querySelector('.ventana-btn')) return;
  montarControlesVentana(top, der, { conChincheta: true });
}

/* La barra de la entrada del `.exe`: va hermana de #setup —dentro, el primer
 * repintado de la tarjeta se la llevaría por delante—, sin chincheta. Devuelve
 * la función que la quita; setup.js la llama al terminar (interfaz §2.3). */
let barraEntrada = null;
export function montarBarraEntrada() {
  if (barraEntrada) barraEntrada();
  if (!hayBarraVentana()) return () => { };

  const barra = document.createElement('div');
  barra.className = 'setup-ventana';
  document.body.appendChild(barra);
  const controles = montarControlesVentana(barra, barra, { conChincheta: false });

  let viva = true;
  const quitar = () => {
    if (!viva) return;
    viva = false;
    controles.quitar();
    barra.remove();
    if (barraEntrada === quitar) barraEntrada = null;
  };
  barraEntrada = quitar;
  return quitar;
}
