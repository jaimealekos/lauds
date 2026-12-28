/* Reordenar los grupos del Inicio arrastrando su título.
 *
 * Un solo oyente `pointerdown` delegado en `#vista-in`, montado una vez desde
 * main.js; el resto del gesto se escucha en `document`, como el arrastre de
 * Radio. La decisión de qué orden queda es de inicio-orden.js (puro); aquí solo
 * se mueven los envoltorios del DOM y se guarda en los ajustes.
 */

import { apuntar } from './deshacer.js';
import { ajustesAhora, guardarAjustes } from './config.js';
import { texto } from './idiomas.js';
import { toast } from './ui.js';
import { ordenCompleto, ordenTrasSoltar } from './inicio-orden.js';
import { hashActual } from './direccion.js';

const UMBRAL_ARRASTRE = 5;

let arr = null; // { grupo, x0, y0, puntero, activo, linea, antesDe }

function enInicio() {
  return (hashActual().slice(2).split('/')[0] || 'inicio') === 'inicio';
}

function gruposVisibles() {
  return [...document.querySelectorAll('#inicio-grupos .grupo-inicio')]
    .filter((g) => g.querySelector('.seccion'));
}

function alPunteroAbajo(e) {
  if (e.button !== 0 || e.pointerType === 'touch') return;
  if (!enInicio()) return;
  const titulo = e.target.closest('.grupo-inicio .seccion-h2');
  if (!titulo || e.target.closest('a, button')) return;
  const grupo = titulo.closest('.grupo-inicio');
  if (!grupo || !grupo.querySelector('.seccion')) return;
  arr = {
    grupo,
    x0: e.clientX,
    y0: e.clientY,
    puntero: e.pointerId,
    activo: false,
    linea: null,
    antesDe: null,
  };
}

function activar(e) {
  arr.activo = true;
  arr.grupo.classList.add('inicio-arrastrando');
  document.body.classList.add('inicio-ordenando');
  arr.linea = document.createElement('div');
  arr.linea.className = 'inicio-hueco';
  try { arr.grupo.setPointerCapture(e.pointerId); } catch { }
}

function colocarLinea(y) {
  const cont = document.getElementById('inicio-grupos');
  if (!cont || !arr.linea) return;
  const otros = gruposVisibles().filter((g) => g !== arr.grupo);
  let referencia = null;
  for (const g of otros) {
    const r = g.getBoundingClientRect();
    if (y < r.top + r.height / 2) { referencia = g; break; }
  }
  if (referencia) cont.insertBefore(arr.linea, referencia);
  else cont.appendChild(arr.linea);
  arr.antesDe = referencia ? referencia.dataset.grupo : null;
}

function alPunteroMueve(e) {
  if (!arr || e.pointerId !== arr.puntero) return;
  if (!arr.activo && e.buttons === 0) { arr = null; return; }
  if (!arr.activo) {
    if (Math.hypot(e.clientX - arr.x0, e.clientY - arr.y0) < UMBRAL_ARRASTRE) return;
    activar(e);
  }
  colocarLinea(e.clientY);
}

function dentroDeGrupos(e) {
  const cont = document.getElementById('inicio-grupos');
  if (!cont || !e) return false;
  const r = cont.getBoundingClientRect();
  return e.clientX >= r.left && e.clientX <= r.right
    && e.clientY >= r.top && e.clientY <= r.bottom;
}

function limpiar(a) {
  a.grupo.classList.remove('inicio-arrastrando');
  document.body.classList.remove('inicio-ordenando');
  if (a.linea) a.linea.remove();
  if (a.grupo.hasPointerCapture && a.grupo.hasPointerCapture(a.puntero)) {
    try { a.grupo.releasePointerCapture(a.puntero); } catch { }
  }
}

function reordenarDom(orden) {
  const cont = document.getElementById('inicio-grupos');
  if (!cont) return;
  for (const id of orden) {
    const grupo = [...cont.querySelectorAll('.grupo-inicio')]
      .find((g) => g.dataset.grupo === id);
    if (grupo) cont.appendChild(grupo);
  }
}

function mismoOrden(a, b) {
  return a.length === b.length && a.every((v, i) => v === b[i]);
}

async function soltar(id, antesDe) {
  const completo = ordenCompleto(ajustesAhora()?.ordenInicio);
  const visibles = gruposVisibles().map((g) => g.dataset.grupo);
  const nuevo = ordenTrasSoltar(completo, visibles, id, antesDe);
  if (mismoOrden(completo, nuevo)) return;

  reordenarDom(nuevo);
  try {
    await guardarAjustes({ ordenInicio: nuevo });
  } catch {
    reordenarDom(completo);
    toast(texto('inicio.errorOrden'), { error: true });
    return;
  }
  apuntar(texto('inicio.deshacerOrden'), async () => {
    if (document.getElementById('inicio-grupos')) reordenarDom(completo);
    await guardarAjustes({ ordenInicio: completo });
  });
}

function alPunteroArriba(e) {
  if (!arr) return;
  if (e && e.pointerId != null && e.pointerId !== arr.puntero) return;
  const a = arr;
  arr = null;
  if (!a.activo) return;
  const dentro = dentroDeGrupos(e);
  const antesDe = a.antesDe;
  limpiar(a);
  if (!dentro) return;
  soltar(a.grupo.dataset.grupo, antesDe);
}

function alPunteroCancelado(e) {
  if (!arr) return;
  if (e && e.pointerId != null && e.pointerId !== arr.puntero) return;
  const a = arr;
  arr = null;
  if (a.activo) limpiar(a);
}

function alArrastreTecla(e) {
  if (e.key !== 'Escape' || !arr) return;
  const a = arr;
  arr = null;
  if (a.activo) limpiar(a);
}

export function montarOrdenInicio(raiz) {
  if (!raiz) return;
  raiz.addEventListener('pointerdown', alPunteroAbajo);
  document.addEventListener('pointermove', alPunteroMueve);
  document.addEventListener('pointerup', alPunteroArriba);
  document.addEventListener('pointercancel', alPunteroCancelado);
  document.addEventListener('keydown', alArrastreTecla);
}
