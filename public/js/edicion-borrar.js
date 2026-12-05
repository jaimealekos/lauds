// El diálogo «Borrar» de discos y carpetas (grafico §F): confirmación con el
// foco en «Cancelar», cifras de lo que se pierde y, mientras borra, un
// diálogo que ni Esc ni el clic en el fondo cierran.

import { edicionApi } from './edicion-api.js';
import { discoPorClave, perdidaDe, nombreDe } from './edicion-utiles.js';
import { lanzarOperacion } from './edicion-operaciones.js';
import {
  MAX_LISTA_BORRAR, alcanceDisco, botonBorrar, htmlPerdida, tituloBorrar,
} from './edicion-carpetas.js';
import { navegarTras, recordarArtista } from './edicion-cambios.js';
import { state, tracksOf } from './store.js';
import { openModal } from './ui.js';
import { texto, plural } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';

/* Mientras borra, ni Esc ni el clic en el fondo cierran el diálogo (el aviso
 * de la operación sigue solo). Se engancha en `window`, antes que `openModal`;
 * devuelve la función que lo suelta. */
function impedirCierreMientras(estaBorrando) {
  const alTeclear = (e) => { if (estaBorrando() && e.key === 'Escape') e.stopPropagation(); };
  const alPulsarFondo = (e) => {
    if (estaBorrando() && e.target === document.getElementById('modal-root')) e.stopPropagation();
  };
  window.addEventListener('keydown', alTeclear, true);
  window.addEventListener('pointerdown', alPulsarFondo, true);
  return () => {
    window.removeEventListener('keydown', alTeclear, true);
    window.removeEventListener('pointerdown', alPulsarFondo, true);
  };
}

function htmlListaBorrar(rutas) {
  const nombres = rutas.slice(0, MAX_LISTA_BORRAR).map((r) => `<li>${I.carpeta}<span>${esc(nombreDe(r))}</span></li>`);
  if (rutas.length > MAX_LISTA_BORRAR) {
    nombres.push(`<li><span>${esc(texto('edicion.borrar.yMas', { n: rutas.length - MAX_LISTA_BORRAR }))}</span></li>`);
  }
  return `<ul class="ed-borrar-lista">${nombres.join('')}</ul>`;
}

function htmlDialogo({ tipo, titulo, n, perdida, lista, alcance }) {
  return `<h3>${esc(tituloBorrar({ tipo, titulo, n }))}</h3>
    <div class="ed-error" role="alert" hidden></div>
    ${htmlPerdida(perdida)}${lista}
    ${alcance ? `<p class="ed-borrar-alcance">${esc(texto(alcance))}</p>` : ''}
    <p class="ed-aviso peligro">${I.papelera}<span>${esc(texto('edicion.borrar.aviso'))}</span></p>
    <div class="modal-actions">
      <button class="btn" data-act="cancel">${esc(texto('ui.cancelar'))}</button>
      <button class="btn danger" data-act="ok">${esc(botonBorrar({ tipo, n }))}</button>
    </div>`;
}

/* El diálogo de borrar, común a discos y carpetas. `lanzar({ alResponder,
 * alFallar })` pide la operación y devuelve su promesa. Exportada para las
 * pruebas, que le dan un `lanzar` propio. */
export function dialogoBorrar({ tipo, titulo, n, perdida, lista = '', alcance = '', lanzar, inmediato = false }) {
  let borrando = false;
  const soltar = impedirCierreMientras(() => borrando);
  openModal(htmlDialogo({ tipo, titulo, n, perdida, lista, alcance }), {
    onCancel: soltar,
    onOpen(modal, cerrar) {
      modal.classList.add('ed-borrar');
      const error = modal.querySelector('.ed-error');
      const botones = modal.querySelectorAll('.modal-actions .btn');
      const [cancelar, borrar] = botones;
      const cerrarYSoltar = () => { soltar(); cerrar(); };
      cancelar.focus();
      cancelar.addEventListener('click', cerrarYSoltar);
      borrar.addEventListener('click', () => {
        borrando = true;
        error.hidden = true;
        /* Con `inmediato` el borrado sigue en segundo plano: el diálogo se va ya,
         * sin spinner ni botones deshabilitados (no hay nada que esperar), y no
         * vuelve, ni para el error (de eso avisa la tostada de la operación, que
         * sí persiste). */
        if (inmediato) {
          soltar();
          cerrar();
          lanzar({ alResponder: () => {}, alFallar: () => {} })
            .catch((fallo) => console.error('edicion-borrar: the delete failed', fallo));
          return;
        }
        for (const boton of botones) boton.disabled = true;
        borrar.setAttribute('aria-busy', 'true');
        borrar.innerHTML = `<span class="spinner"></span>${esc(texto('edicion.borrar.borrando'))}`;
        lanzar({
          alResponder: cerrarYSoltar,
          alFallar: (fallo) => {
            borrando = false;
            for (const boton of botones) boton.disabled = false;
            borrar.removeAttribute('aria-busy');
            borrar.textContent = botonBorrar({ tipo, n });
            error.innerHTML = `${I.x}<div>${esc(fallo.message)}</div>`;
            error.hidden = false;
            cancelar.focus();
          },
        }).catch((fallo) => console.error('edicion-borrar: the delete failed', fallo));
      });
    },
  });
}

export function abrirBorrarDisco(bk) {
  const disco = discoPorClave(state.albumByKey, bk);
  if (!disco) return;
  const k = disco.k;                    // clave numérica del índice, no la del dataset
  recordarArtista(k, disco.ak);
  const pistas = tracksOf(k);
  const perdida = { discos: 1, pistas: pistas.length, bytes: pistas.reduce((suma, p) => suma + (p.z || 0), 0) };
  dialogoBorrar({
    tipo: 'disco',
    titulo: disco.t,
    n: 1,
    perdida,
    alcance: alcanceDisco(state.albums, k),
    inmediato: true,
    lanzar: ({ alResponder, alFallar }) => lanzarOperacion({
      verbo: 'edicion.op.verboBorrar',
      enCurso: texto('edicion.borrar.avisoBorrando', { nombre: disco.t }),
      pedir: () => edicionApi.borrarDisco(k),
      listo: () => texto('edicion.borrar.avisoBorrado', { nombre: disco.t }),
      ocupar: { tipo: 'disco', clave: k },
      quitarIndice: k,
      enFondo: true,
      tituloEnBorrado: disco.t,
      carpetaEnBorrado: disco.f,
      alResponder: () => { alResponder(); navegarTras('borrarDisco', { antes: k, carpeta: disco.f }); },
      alFallar,
    }),
  });
}

/* Borra pistas sueltas de un disco. Si se piden todas las que tiene, es
 * exactamente borrar el disco (misma confirmación y mismo borrado). */
export function abrirBorrarPistas(bk, pistas) {
  const disco = discoPorClave(state.albumByKey, bk);
  if (!disco || !pistas || !pistas.length) return;
  const k = disco.k;
  const delDisco = tracksOf(k);
  const claves = pistas.map((p) => Number(p.k !== undefined ? p.k : p.clave)).filter((n) => !Number.isNaN(n));
  if (!claves.length) return;
  if (delDisco.length && claves.length >= delDisco.length) {
    abrirBorrarDisco(bk);
    return;
  }
  const perdida = { discos: 0, pistas: claves.length, bytes: pistas.reduce((suma, p) => suma + (p.z || 0), 0) };
  dialogoBorrar({
    tipo: 'pista',
    titulo: pistas.length === 1 ? (pistas[0].t || '') : '',
    n: claves.length,
    perdida,
    lanzar: ({ alResponder, alFallar }) => lanzarOperacion({
      verbo: 'edicion.op.verboBorrar',
      enCurso: texto('edicion.op.borrando'),
      pedir: () => edicionApi.borrarPistas(k, claves),
      listo: (respuesta) => plural('edicion.op.listoBorradasPistas', respuesta.borradas ?? claves.length),
      ocupar: { tipo: 'disco', clave: k },
      quitarPistas: { bk: k, claves },
      alResponder,
      alFallar,
    }),
  });
}

export function abrirBorrarCarpetas(rutas) {
  if (!rutas.length) return;
  dialogoBorrar({
    tipo: 'carpeta',
    titulo: nombreDe(rutas[0]),
    n: rutas.length,
    perdida: perdidaDe(rutas, state.albums, tracksOf),
    lista: rutas.length > 1 ? htmlListaBorrar(rutas) : '',
    inmediato: true,
    lanzar: ({ alResponder, alFallar }) => lanzarOperacion({
      verbo: 'edicion.op.verboBorrar',
      enCurso: texto('edicion.op.borrando'),
      pedir: () => edicionApi.borrarCarpetas(rutas),
      listo: (respuesta) => plural('edicion.op.listoBorradas', respuesta.borradas ?? rutas.length),
      ocupar: { tipo: 'carpeta', clave: rutas[0] },
      enFondo: true,
      alResponder: () => { alResponder(); navegarTras('borrarCarpetas', { antes: rutas }); },
      alFallar,
    }),
  });
}
