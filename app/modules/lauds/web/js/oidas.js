// Editor de las oídas («cheat codes»): el número de reproducciones de una
// pista se cambia en el sitio, sin salir de la tabla.
//
// El botón de la celda se sustituye por una caja de solo dígitos con el número
// actual seleccionado. Intro guarda, Esc o perder el foco cancelan, y vacío no
// guarda. Mientras se escribe, los atajos de teclado de lauds no reciben la
// tecla. Al guardar se repintan todos los botones de esa pista y el foco vuelve
// al botón; si el servidor falla, vuelve el último número guardado y se avisa.

import { api } from './api.js';
import { state, ajusteParaOidas, fijarAjusteOidas, ponerAjustesOidas } from './store.js';
import { fmtNum } from './fmt.js';
import { texto } from './idiomas.js';
import { toast } from './ui.js';

/* Deja solo las cifras ASCII de 0 a 9. Es el filtro de lo que se teclea y de
 * lo que se pega en la caja. */
export function soloDigitos(valor) {
  return String(valor == null ? '' : valor).replace(/[^0-9]/g, '');
}

// El editor abierto, si hay uno: abrir otro cancela el primero.
let editor = null;

function pistaPorClave(k) {
  return state.byKey.get(Number(k)) || null;
}

function selectorOidas(k) {
  return `[data-oidas="${Number(k)}"]`;
}

/* Carga los ajustes de oídas del servidor en el índice. La llama main.js al
 * arrancar, antes del primer setIndex; si falla, el error sube a main.js, que
 * lo registra y deja la música funcionar con los números de Plex. */
export async function cargarAjustesOidas() {
  const datos = await api.oidas();
  ponerAjustesOidas((datos && datos.ajustes) || {});
}

/* Pinta el número de todas las celdas visibles de la pista k. */
export function pintarBotonesOidas(k) {
  const t = pistaPorClave(k);
  if (!t) return;
  const valor = fmtNum(Math.max(0, Number(t.vc) || 0));
  for (const boton of document.querySelectorAll(selectorOidas(k))) {
    if (boton.tagName === 'BUTTON') boton.textContent = valor;
  }
}

/* Los guardados van de uno en uno y en orden. De cada pista con guardados en
 * vuelo se recuerda el último ajuste que tiene el servidor (`guardado`), que es
 * al que se vuelve si falla el último. */
let cola = Promise.resolve();
const enVuelo = new Map();

function guardarAjuste(k, previo, ajuste) {
  const estado = enVuelo.get(k) || { guardado: previo, turno: 0 };
  const turno = ++estado.turno;
  enVuelo.set(k, estado);
  cola = cola.then(async () => {
    try {
      await api.guardarOidas(k, ajuste);
      estado.guardado = ajuste;
    } catch (err) {
      if (turno === estado.turno) {
        fijarAjusteOidas(k, estado.guardado);
        pintarBotonesOidas(k);
      }
      toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true });
    } finally {
      if (turno === estado.turno) enVuelo.delete(k);
    }
  });
}

/* Abre la caja de edición en el botón de oídas recibido. */
export function abrirEditorOidas(boton) {
  if (!boton || !boton.isConnected) return;
  if (editor) editor.cancelar({ enfocar: false });

  const k = boton.dataset.oidas;
  const t = pistaPorClave(k);
  if (!t) return;

  const input = document.createElement('input');
  input.setAttribute('type', 'text');
  input.setAttribute('inputmode', 'numeric');
  input.setAttribute('maxlength', '6');
  input.setAttribute('aria-label', texto('vista.editarOidas'));
  input.className = 'oidas-editar';
  input.value = String(t.vc || 0);
  boton.replaceWith(input);

  let terminado = false;

  const restaurarBoton = (enfocar) => {
    if (input.isConnected) input.replaceWith(boton);
    if (enfocar && boton.isConnected) boton.focus();
  };

  const cancelar = ({ enfocar = true } = {}) => {
    if (terminado) return;
    terminado = true;
    if (editor && editor.input === input) editor = null;
    restaurarBoton(enfocar);
  };

  const confirmar = () => {
    if (terminado) return;
    if (input.value === '') { cancelar(); return; }
    const ajuste = ajusteParaOidas(k, input.value);
    cancelar();
    if (ajuste === null) return;   // el índice cambió mientras se escribía
    const previo = fijarAjusteOidas(k, ajuste);
    pintarBotonesOidas(k);
    if (previo !== ajuste) guardarAjuste(k, previo, ajuste);
  };

  input.addEventListener('input', () => {
    const limpio = soloDigitos(input.value).slice(0, 6);
    if (input.value !== limpio) input.value = limpio;
  });
  input.addEventListener('keydown', (e) => {
    // Ningún atajo de lauds tiene que oír las teclas mientras se escribe.
    e.stopPropagation();
    if (e.key === 'Enter') {
      e.preventDefault();
      confirmar();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      cancelar({ enfocar: true });
    }
  });
  input.addEventListener('blur', () => {
    if (!terminado) cancelar({ enfocar: false });
  });

  editor = { input, cancelar };
  input.focus();
  input.select();
}
