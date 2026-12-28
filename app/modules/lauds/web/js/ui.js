// Piezas de interfaz genéricas: toasts, modales, menús contextuales y popovers.

import { I } from './icons.js';
import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import { api } from './api.js';
import { emit } from './store.js';
import { apuntar } from './deshacer.js';

const $toasts = () => document.getElementById('toasts');
const $modalRoot = () => document.getElementById('modal-root');
const $ctxRoot = () => document.getElementById('ctx-root');

// ---------------------------------------------------------------------- toasts

export function toast(msg, { error = false, actionLabel, onAction, ms = 3200 } = {}) {
  const el = document.createElement('div');
  el.className = 'tostada' + (error ? ' err' : '');
  el.innerHTML = `<span>${esc(msg)}</span>`;
  if (actionLabel) {
    const btn = document.createElement('button');
    btn.textContent = actionLabel;
    btn.addEventListener('click', () => { dismiss(); onAction && onAction(); });
    el.appendChild(btn);
  }
  $toasts().appendChild(el);
  let dismissed = false;
  const dismiss = () => {
    if (dismissed) return;
    dismissed = true;
    el.classList.add('fuera');
    setTimeout(() => el.remove(), 220);
  };
  setTimeout(dismiss, error ? Math.max(ms, 5000) : ms);
  return dismiss;
}

/* Aviso de una operación que espera a Plex (escritura de Edición): una tostada
 * con giro que no caduca mientras la operación vive y cambia de texto con su
 * estado. Devuelve { actualizar(texto, { paso, hecho, error, accion, alPulsar,
 * acciones, ms }), cerrar(), estaCerrado() }. `paso` vacío quita la línea secundaria; `ms`
 * programa el cierre y, sin él, no caduca. `acciones` es la lista de salidas
 * que no cierran el aviso al pulsarse (para confirmar antes). */
export function avisoOperacion(msg, { paso } = {}) {
  const el = document.createElement('div');
  el.className = 'tostada ed-op';
  el.setAttribute('role', 'status');
  el.setAttribute('aria-live', 'polite');
  el.innerHTML = '<span class="giro" aria-hidden="true"></span><span class="ed-op-txt"></span>';
  const principal = el.querySelector('.ed-op-txt');
  $toasts().appendChild(el);
  let secundario = null;
  let botones = [];
  let temporizador = null;
  let cerrado = false;

  const cerrar = () => {
    if (cerrado) return;
    cerrado = true;
    clearTimeout(temporizador);
    el.classList.add('fuera');
    setTimeout(() => el.remove(), 220);
  };

  const ponerPaso = (textoPaso) => {
    if (!textoPaso) {
      if (secundario) secundario.remove();
      secundario = null;
      return;
    }
    if (!secundario) {
      secundario = document.createElement('span');
      secundario.className = 'ed-op-paso';
      principal.after(secundario);
    }
    secundario.textContent = textoPaso;
  };

  const quitarBotones = () => {
    for (const b of botones) b.remove();
    botones = [];
  };

  const ponerAccion = (accion, alPulsar) => {
    quitarBotones();
    if (!accion) return;
    const boton = document.createElement('button');
    boton.textContent = accion;
    boton.addEventListener('click', () => { cerrar(); if (alPulsar) alPulsar(); });
    el.appendChild(boton);
    botones.push(boton);
  };

  /* Varias salidas a la vez (deshacer y descartar): no cierran el aviso al
   * pulsarse, porque descartar aún pide confirmación y puede cancelarse. */
  const ponerAcciones = (acciones) => {
    quitarBotones();
    for (const { texto: rotulo, alPulsar } of acciones) {
      const boton = document.createElement('button');
      boton.textContent = rotulo;
      boton.addEventListener('click', () => { if (alPulsar) alPulsar(); });
      el.appendChild(boton);
      botones.push(boton);
    }
  };

  const actualizar = (nuevo, { paso: nuevoPaso, hecho = false, error = false, accion, alPulsar, acciones, ms } = {}) => {
    if (cerrado) return;
    clearTimeout(temporizador);
    principal.textContent = nuevo;
    ponerPaso(nuevoPaso);
    el.classList.toggle('hecho', hecho);
    el.classList.toggle('err', error);
    if (acciones && acciones.length) ponerAcciones(acciones); else ponerAccion(accion, alPulsar);
    if (ms) temporizador = setTimeout(cerrar, ms);
  };

  actualizar(msg, { paso });
  return { actualizar, cerrar, estaCerrado: () => cerrado };
}

// --------------------------------------------------------------------- modales

/* Atrapa el foco dentro de un diálogo: escucha en el documento (fase de
 * captura) mientras está abierto y devuelve la función que suelta el
 * escuchador. Con Tab en el último enfocable vuelve al primero y con Mayús+Tab
 * en el primero va al último; desde fuera del diálogo —el fondo— el foco entra
 * en el primero. Vive aquí, y no en `acerca.js`, porque también lo usa el
 * diálogo de confirmación. */
export function atraparFoco(modal) {
  const alTeclear = (evento) => {
    if (evento.key !== 'Tab') return;
    const enfocables = [...modal.querySelectorAll('button, a[href]')].filter((el) => !el.disabled);
    if (!enfocables.length) return;
    const primero = enfocables[0], ultimo = enfocables[enfocables.length - 1];
    if (!modal.contains(document.activeElement)) {
      evento.preventDefault();
      primero.focus();
    } else if (evento.shiftKey && document.activeElement === primero) {
      evento.preventDefault();
      ultimo.focus();
    } else if (!evento.shiftKey && document.activeElement === ultimo) {
      evento.preventDefault();
      primero.focus();
    }
  };
  document.addEventListener('keydown', alTeclear, true);
  return () => document.removeEventListener('keydown', alTeclear, true);
}

export function openModal(html, { onOpen, onCancel } = {}) {
  const root = $modalRoot();
  root.innerHTML = `<div class="modal">${html}</div>`;
  const modal = root.firstElementChild;
  let cerrado = false;
  /* `close` quita los DOS escuchadores —teclado y fondo— y no llama a
   * `onCancel`: es el que reciben los botones por `onOpen`, y quien resuelve la
   * promesa ya lo hace él mismo. */
  const close = () => {
    if (cerrado) return;
    cerrado = true;
    root.innerHTML = '';
    document.removeEventListener('keydown', onKey, true);
    root.removeEventListener('pointerdown', onFondo);
  };
  /* Esc y clic fuera cierran y, además, avisan por `onCancel` una sola vez: el
   * aviso es lo que resuelve la promesa de `confirmModal` y `promptModal`, que
   * antes se quedaba colgada. */
  const cancelar = () => {
    if (cerrado) return;
    close();
    if (onCancel) onCancel();
  };
  const onKey = (e) => {
    if (e.key === 'Escape') { e.stopPropagation(); cancelar(); }
  };
  const onFondo = (e) => { if (e.target === root) cancelar(); };
  document.addEventListener('keydown', onKey, true);
  root.addEventListener('pointerdown', onFondo);
  onOpen && onOpen(modal, close);
  const first = modal.querySelector('input, textarea, button.primary, button');
  if (first) setTimeout(() => first.focus(), 30);
  return close;
}

export function confirmModal({ title, message, okLabel, cancelLabel, danger = false }) {
  const rotuloOk = okLabel ?? texto('ui.aceptar');
  const rotuloCancelar = cancelLabel ?? texto('ui.cancelar');
  return new Promise((resolve) => {
    let soltarFoco = null;
    const responder = (valor) => {
      if (soltarFoco) { soltarFoco(); soltarFoco = null; }
      resolve(valor);
    };
    openModal(`
      <h3 id="confirm-titulo">${esc(title)}</h3>
      <p id="confirm-descripcion">${esc(message)}</p>
      <div class="modal-actions">
        <button class="btn" data-act="cancel">${esc(rotuloCancelar)}</button>
        <button class="btn ${danger ? 'danger' : 'primary'}" data-act="ok">${esc(rotuloOk)}</button>
      </div>
    `, {
      onOpen(modal, close) {
        modal.setAttribute('role', 'alertdialog');
        modal.setAttribute('aria-modal', 'true');
        modal.setAttribute('aria-labelledby', 'confirm-titulo');
        modal.setAttribute('aria-describedby', 'confirm-descripcion');
        soltarFoco = atraparFoco(modal);
        modal.querySelector('[data-act=cancel]').addEventListener('click', () => { close(); responder(false); });
        modal.querySelector('[data-act=ok]').addEventListener('click', () => { close(); responder(true); });
      },
      onCancel: () => responder(false),
    });
  });
}

export function promptModal({ title, label = '', value = '', okLabel, placeholder = '', permitirVacio = false }) {
  const rotuloOk = okLabel ?? texto('ui.aceptar');
  return new Promise((resolve) => {
    openModal(`
      <h3>${esc(title)}</h3>
      <div class="field">
        ${label ? `<label>${esc(label)}</label>` : ''}
        <input type="text" value="${esc(value)}" placeholder="${esc(placeholder)}">
      </div>
      <div class="modal-actions">
        <button class="btn" data-act="cancel">${texto('ui.cancelar')}</button>
        <button class="btn primary" data-act="ok">${esc(rotuloOk)}</button>
      </div>
    `, {
      onOpen(modal, close) {
        const input = modal.querySelector('input');
        input.select();
        const ok = () => { const v = input.value.trim(); close(); resolve(permitirVacio ? v : (v || null)); };
        modal.querySelector('[data-act=cancel]').addEventListener('click', () => { close(); resolve(null); });
        modal.querySelector('[data-act=ok]').addEventListener('click', ok);
        input.addEventListener('keydown', (e) => { if (e.key === 'Enter') ok(); });
      },
      onCancel: () => resolve(null),
    });
  });
}

/* Interruptor de encendido/apagado. Lleva un `input[type=checkbox]` de verdad
 * para que el teclado y los lectores de pantalla funcionen solos; la caja que
 * se ve es un `<span>` que el CSS pinta según `input:checked`, así que el
 * estado visual no lo toca el JavaScript. La `etiqueta`, si se pasa, va en el
 * `aria-label` del input y no duplica texto visible. */
export function interruptor(id, { activo = false, etiqueta = '', deshabilitado = false, descrito = '' } = {}) {
  const aria = etiqueta ? ` aria-label="${esc(etiqueta)}"` : '';
  const desc = descrito ? ` aria-describedby="${esc(descrito)}"` : '';
  return `<label class="interruptor">
    <input type="checkbox" id="${esc(id)}"${activo ? ' checked' : ''}${deshabilitado ? ' disabled' : ''}${aria}${desc}>
    <span class="interruptor-caja"></span>
  </label>`;
}

// ------------------------------------------------------- menús contextuales

/* items: [{label, icon, danger, sub, disabled, id, clase, action} | {sep:true} | {label, header:true}]
 *
 * `id`, si se pone, queda en el botón (`data-mi-id`) para que algo de fuera
 * pueda alcanzarlo una vez el menú ya está abierto y pintado: ver
 * `apagarItemMenu`, un poco más abajo, y por qué hace falta. `clase` añade una
 * clase suelta al `.menu-item` (el módulo Apuntes marca así sus entradas). */
export function openMenu(items, x, y, { minWidth } = {}) {
  const root = $ctxRoot();
  const menu = document.createElement('div');
  menu.className = 'menu';
  if (minWidth) menu.style.minWidth = minWidth + 'px';
  for (const it of items) {
    if (it.sep) { menu.insertAdjacentHTML('beforeend', '<div class="menu-sep"></div>'); continue; }
    if (it.header) { menu.insertAdjacentHTML('beforeend', `<div class="menu-label">${esc(it.label)}</div>`); continue; }
    const btn = document.createElement('button');
    btn.className = 'menu-item' + (it.danger ? ' danger' : '') + (it.clase ? ' ' + it.clase : '');
    btn.disabled = !!it.disabled;
    if (it.id != null) btn.dataset.miId = it.id;
    btn.innerHTML = `${it.icon ? I[it.icon] : ''}<span>${esc(it.label)}</span>${it.sub ? `<span class="mi-sub">${esc(it.sub)}</span>` : ''}`;
    btn.addEventListener('click', () => { closeCtx(); it.action && it.action(); });
    menu.appendChild(btn);
  }
  root.innerHTML = '';
  root.appendChild(menu);
  positionFixed(menu, x, y);
  bindCtxClose(root);
  return closeCtx;
}

/* Apagar UN item de un menú que ya está abierto y pintado, para los casos en
 * que hace falta enseñar algo que tarda en saberse -hoy, si una playlist o una
 * colección ya trae dentro lo que se le quiere añadir- sin que el menú tenga
 * que esperar a la red para salir (ver `menuPlaylists` y `menuColecciones`, en
 * main.js). No toca lo que devuelve `openMenu`: eso ya lo usan otros sitios
 * para cerrar el menú, y añadir un segundo canal de salida ahí lo haría más
 * confuso, no menos.
 *
 * Por eso el enganche es por fuera, buscando en el documento el botón con el
 * `id` que se le puso al item al construirlo. Y por eso el `id` tiene que
 * fabricarse de usar una vez -quien llama le mete un contador que cambia cada
 * vez que se abre el menú-: el menú se puede cerrar y volver a abrir mientras
 * una petición vuela, y si el identificador fuera solo la clave de la lista,
 * una respuesta vieja encontraría el botón del menú NUEVO -misma clave, menú
 * distinto- y apagaría algo que no le corresponde. Con el contador puesto, el
 * botón del menú viejo ya no existe -`openMenu` limpia el `ctx-root` antes de
 * pintar el suyo- y `querySelector` no encuentra nada: no hace falta comprobar
 * aparte si el menú sigue abierto, eso ya lo dice el propio buscador. */
export function apagarItemMenu(id, sub) {
  const btn = document.querySelector(`.menu-item[data-mi-id="${id}"]`);
  if (!btn) return;
  btn.disabled = true;
  const s = btn.querySelector('.mi-sub');
  if (s) s.textContent = sub;
}

// Popover anclado a un elemento (para filtros).
export function openPopover(anchor, build) {
  const root = $ctxRoot();
  const pop = document.createElement('div');
  pop.className = 'popover';
  root.innerHTML = '';
  root.appendChild(pop);
  build(pop, closeCtx);
  const r = anchor.getBoundingClientRect();
  positionFixed(pop, r.left, r.bottom + 6);
  bindCtxClose(root);
  const input = pop.querySelector('input');
  if (input) setTimeout(() => input.focus(), 20);
  return closeCtx;
}

export function closeCtx() {
  const root = $ctxRoot();
  root.innerHTML = '';
  document.removeEventListener('keydown', ctxKey, true);
}

function ctxKey(e) {
  if (e.key === 'Escape') { e.stopPropagation(); closeCtx(); }
}

function bindCtxClose(root) {
  root.addEventListener('pointerdown', (e) => { if (e.target === root) closeCtx(); });
  document.addEventListener('keydown', ctxKey, true);
}

function positionFixed(el, x, y) {
  el.style.left = '0px'; el.style.top = '0px';
  el.style.visibility = 'hidden';
  requestAnimationFrame(() => {
    const w = el.offsetWidth, h = el.offsetHeight;
    const vw = window.innerWidth, vh = window.innerHeight;
    let left = Math.min(x, vw - w - 10);
    let top = Math.min(y, vh - h - 10);
    if (left < 10) left = 10;
    if (top < 10) top = 10;
    el.style.left = left + 'px';
    el.style.top = top + 'px';
    el.style.visibility = '';
  });
}

/* Estrellas de valoración. Plex puntúa de 0 a 10 y aquí se enseñan cinco, así
 * que cada estrella vale dos puntos. Con `editable` salen botones en vez de
 * texto: hacen falta para el teclado y para que en el móvil haya algo que
 * pulsar de verdad.
 *
 * Es el ÚNICO sitio donde se pintan estrellas —la barra, la pantalla completa
 * y cada fila de pista llaman aquí—, y van en SVG y no con el carácter «★» a
 * propósito: el glifo lo
 * dibuja cada sistema a su manera, y el relleno a medias (la mitad de la
 * gracia de unas estrellas) no se puede hacer con tipografía. */
export function starsHtml(rating, { editable = false } = {}) {
  const r = Math.round((rating || 0) / 2);
  const cls = `stars${editable ? ' editable' : ''}`;
  let out = `<span class="${cls}" role="${editable ? 'radiogroup' : 'img'}"` +
    ` aria-label="${texto('ui.puntuacion', { r })}">`;
  for (let i = 1; i <= 5; i++) {
    const dada = i <= r;
    const marca = `class="estrella${dada ? ' f' : ''}" data-star="${i}"`;
    out += editable
      ? `<button type="button" ${marca} role="radio" aria-checked="${i === r}"
          title="${i === r ? texto('ui.quitarPuntuacion') : texto('ui.puntuarCon', { i })}"
          aria-label="${i === r ? texto('ui.quitarPuntuacion') : texto('ui.puntuarConDe5', { i })}">${I.estrella}</button>`
      : `<span ${marca}>${I.estrella}</span>`;
  }
  return out + '</span>';
}

/* La nota en puntos de Plex (0 a 10) que deja pulsar `estrella` sobre una nota
 * `antes`. Solo devuelve null —quitar la nota— si esa estrella es EXACTAMENTE
 * la puesta: una media estrella (nota impar) no coincide con ninguna entera, así
 * que pulsar la entera correspondiente la sube o la baja en vez de borrarla. */
export function notaAlPulsar(antes, estrella) {
  return antes === estrella * 2 ? null : estrella * 2;
}

/* Poner nota a una pista. Vive aquí, y no en la barra, porque desde que se
 * puntúa también desde las filas hay dos sitios que hacen exactamente esto y
 * uno solo puede ser el bueno: la nota es un dato de la pista, no de quien la
 * enseña.
 *
 * Pulsar la estrella que ya está puesta quita la nota: sin eso no habría forma
 * de desvalorar una pista sin un menú aparte. Y solo la quita si es
 * EXACTAMENTE la puesta: con una media estrella puesta fuera de lauds —nota
 * impar en Plex—, pulsar la estrella entera la sube en vez de borrarla.
 *
 * Se pinta ANTES de que conteste el servidor. Valorar es un gesto de paso —se
 * hace mientras suena la canción o mientras se recorre un disco— y esperar
 * 200 ms a Plex para ver la estrella encenderse lo convierte en un trámite. Si
 * falla, se deshace y se avisa.
 *
 * El evento `nota` lo escucha todo el que enseñe esa pista: la barra, la
 * pantalla completa y cualquier fila que la tenga puesta. Sin él, puntuar en
 * un sitio dejaría a los otros enseñando lo de antes, que es un fallo visible
 * en cuanto se abre la pantalla grande. */
export function valorar(t, estrella, { apuntable = true } = {}) {
  if (!t) return;
  const antes = t.r;
  const nueva = notaAlPulsar(antes, estrella);

  /* Primero la llamada al servidor y luego el aviso a la interfaz: al revés, un
   * escuchador de `nota` que lance (o que falle) impediría que la nota llegara a
   * Plex. La promesa se guarda para colgar de ella el deshacer. */
  const guardado = api.rate(t.k, nueva);

  const rtAntes = t.rt;
  fijarNota(t, nueva);
  emit('nota', t);

  /* La nota anterior solo se sabe AQUÍ, un instante antes de pisarla, así que
   * la vuelta atrás se apunta ahora aunque nadie vaya a pedirla nunca. El
   * `apuntable` es para que deshacer una nota no apunte a su vez otra vuelta
   * atrás y la pila se haga infinita. */
  if (apuntable) {
    apuntar(texto('ui.deshacerNota', { titulo: t.t }), () => ponerNota(t, antes));
  }

  guardado.catch(() => {
    t.r = antes;
    t.rt = rtAntes;
    emit('nota', t);
    toast(texto('ui.errorPuntuacion'), { error: true });
  });
}

/* Poner una nota concreta, en puntos de Plex (0 a 10) y sin pasar por el juego
 * de «pulsar la que ya está puesta la quita». Es lo que hace falta para volver
 * atrás, y también lo que evita traducir dos veces entre estrellas y puntos. */
async function ponerNota(t, valor) {
  // Primero el servidor y luego el aviso, como en valorar: un escuchador que
  // lance no puede impedir que la nota se guarde. Aquí sí se espera.
  const guardado = api.rate(t.k, valor == null ? null : valor);
  fijarNota(t, valor);
  emit('nota', t);
  await guardado;
}

/* La nota y su fecha, como las deja el servidor (servidor/modelo/notas.go):
 * poner nota estrena `rt` con este instante y quitarla no la toca. Sin la
 * fecha, una favorita recién puesta caería al fondo de «El diario completo»,
 * que ordena por ella, hasta que el índice se rehiciera. */
function fijarNota(t, valor) {
  t.r = valor == null ? undefined : valor;
  if (valor != null) t.rt = Math.floor(Date.now() / 1000);
}

/* El botón que se va a la Wikipedia, al final de la barra de acciones de un
 * artista. Va a la BÚSQUEDA y no directo al artículo, que es la decisión que
 * importa aquí: un artículo montado a mano con el nombre del artista acierta
 * con Aphex Twin y se estrella con la mitad de esta biblioteca -los que no
 * tienen artículo, los que lo tienen con desambiguación («Ozric Tentacles
 * (banda)»), y los que solo lo tienen en otro idioma-. La búsqueda, en cambio,
 * salta sola al artículo cuando el nombre coincide y, cuando no, deja al
 * usuario en una lista de resultados desde la que seguir. Nunca en un 404.
 *
 * En castellano porque el programa lo está; desde ahí se llega al resto de
 * idiomas. Y con `rel="noopener"`, que es obligatorio en cualquier enlace a
 * otra pestaña: sin él la página de destino puede tocar la nuestra. */
export function enlaceWikipedia(nombre) {
  if (!nombre) return '';
  const url = 'https://es.wikipedia.org/w/index.php?search=' + encodeURIComponent(nombre);
  return `<a class="accion icono" href="${esc(url)}" target="_blank" rel="noopener noreferrer"
    title="${texto('ui.buscarWikipedia')}">${I.wikipedia}</a>`;
}
