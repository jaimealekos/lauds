/* El apunte de un álbum, un artista, una pista, una playlist o una colección.
 *
 * Dos piezas que van juntas: el bloque que se enseña entre el hero y las
 * acciones de una ficha (`bloqueApunte`) y el modal que lo edita
 * (`abrirApunte`). El bloque no guarda estado; el modal sí, y lo justo: el
 * texto con el que se abrió, para saber si al guardar ha cambiado algo.
 *
 * NO PREGUNTA AL QUITAR. Borrar el apunte se deshace con Ctrl+Z, así que cae
 * del lado de lo reversible y no pide confirmación; preguntar cada borrado es
 * lo cómodo de programar y lo incómodo de usar (ver `deshacer.js`).
 *
 * La llamada cambia según el tipo porque playlist y colección no tienen ruta de
 * apunte propia: su descripción vive en el `summary`, y de eso saben sus rutas
 * de siempre.
 */

import { api } from './api.js';
import { openModal, toast } from './ui.js';
import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { apuntar } from './deshacer.js';
import {
  limpiarApunte, hayApunte, hayQueGuardarApunte,
  rotuloDeEditar, avisoDeGuardar, rotuloDeshacer,
} from './apunte.js';

/* El bloque que va entre el hero y las acciones de una ficha. Con apunte se ve
 * el texto y un botón de lápiz suelto; sin apunte, el mismo botón invita a
 * escribirlo. `data-apunte-editar` es `<tipo>:<key>`, el identificador que lee
 * `main.js`. */
export function bloqueApunte(o) {
  const id = `${o.tipo}:${o.key}`;
  const rotulo = rotuloDeEditar(o.texto);

  if (hayApunte(o.texto)) {
    return `<div class="apunte">
      <div class="apunte-txt">${esc(limpiarApunte(o.texto))}</div>
      <button type="button" class="apunte-editar icono" data-apunte-editar="${esc(id)}"
        title="${rotulo}" aria-label="${rotulo}">${I.lapiz}</button>
    </div>`;
  }

  return `<div class="apunte vacio">
    <button type="button" class="apunte-editar" data-apunte-editar="${esc(id)}"
      title="${rotulo}">${I.lapiz}<span>${rotulo}</span></button>
  </div>`;
}

/* Abre el modal del apunte. No devuelve nada: el resultado se ve por
 * `o.alGuardar` y por los avisos. */
export function abrirApunte(o) {
  const antes = limpiarApunte(o.texto);

  openModal(`
    <h3>${texto('apunte.titulo', { titulo: esc(o.titulo) })}</h3>
    <div class="field">
      <textarea class="apunte-campo" rows="6" placeholder="${texto('apunte.placeholder')}">${esc(antes)}</textarea>
    </div>
    <p class="apunte-error" hidden></p>
    <div class="modal-actions">
      ${hayApunte(antes) ? `<button class="btn danger" data-act="quitar">${texto('apunte.quitarBoton')}</button>` : ''}
      <button class="btn" data-act="cancel">${texto('apunte.cancelar')}</button>
      <button class="btn primary" data-act="ok">${texto('apunte.guardar')}</button>
    </div>
  `, {
    onOpen(modal, close) {
      const campo = modal.querySelector('.apunte-campo');
      const error = modal.querySelector('.apunte-error');
      const quitar = modal.querySelector('[data-act=quitar]');
      const cancelar = modal.querySelector('[data-act=cancel]');
      const ok = modal.querySelector('[data-act=ok]');

      // `openModal` ya enfoca el primer campo; aquí solo se manda el cursor al final.
      campo.setSelectionRange(campo.value.length, campo.value.length);

      const bloquear = (bloqueado) => {
        campo.disabled = bloqueado;
        cancelar.disabled = bloqueado;
        ok.disabled = bloqueado;
        if (quitar) quitar.disabled = bloqueado;
        ok.textContent = bloqueado ? texto('apunte.guardando') : texto('apunte.guardar');
        if (bloqueado) error.hidden = true;
      };

      /* La vuelta atrás de Ctrl+Z: vuelve a mandar el apunte anterior y avisa
       * del cambio sin apuntar otra vuelta, para no encadenar deshaceres. */
      const volver = (texto) => llamarApi(o, texto).then(() => o.alGuardar(texto));

      const guardar = async (texto) => {
        const despues = limpiarApunte(texto ?? campo.value);
        // Mismo texto recortado: ni API ni aviso, se cierra sin más.
        if (!hayQueGuardarApunte(antes, despues)) { close(); return; }

        bloquear(true);
        try {
          await llamarApi(o, despues);
        } catch (err) {
          // El modal no se cierra y el texto escrito sigue ahí para reintentar.
          bloquear(false);
          error.hidden = false;
          error.textContent = texto('apunte.errorGuardar', { error: err.message || texto('apunte.errorDesconocido') });
          return;
        }

        close();
        o.alGuardar(despues);
        apuntar(rotuloDeshacer(o.titulo), () => volver(antes));
        toast(avisoDeGuardar(despues));
      };

      cancelar.addEventListener('click', close);
      ok.addEventListener('click', () => guardar());
      if (quitar) quitar.addEventListener('click', () => guardar(''));
    },
  });
}

/* La ruta según el tipo: playlist y colección van por su `summary`, el resto
 * por la ruta de apuntes. */
function llamarApi(o, texto) {
  if (o.tipo === 'playlist') return api.updatePlaylist(o.key, { summary: texto });
  if (o.tipo === 'coleccion') return api.updateCollection(o.key, { summary: texto, section: o.section });
  return api.apunte(o.key, texto, o.section);
}
