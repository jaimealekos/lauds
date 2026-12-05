/* Los pares {plex, local} de la tarjeta de Edición, en Configuración ›
 * Módulos (docs/modulos/pub-web-carpetas.md). El HTML es puro; el DOM y el
 * guardado se tocan solo en `engancharCarpetas`.
 *
 * El editor se ve siempre, también con el módulo apagado, para poder rellenar
 * las carpetas antes de encenderlo. El interruptor de Edición solo se habilita
 * con pares GUARDADOS: pulsarlo con lo escrito a medias lanzaría a la vez el
 * `change` de un campo y el suyo. */

import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';

const MAXIMO_PARES = 16;

// Los ids de las filas que se añaden después de pintar no pueden repetir los
// que ya hay: la lista los numera 0..n-1 al renderizar.
let siguienteId = 1000;

// Una fila del editor. `indice` solo tiene que ser único dentro de la lista.
function filaPar(par, indice) {
  const plex = par && par.plex != null ? String(par.plex) : '';
  const local = par && par.local != null ? String(par.local) : '';
  const idPlex = `ed-carp-plex-${indice}`;
  const idLocal = `ed-carp-local-${indice}`;
  return `<li class="ed-carp-fila">
      <div class="ed-carp-campo"><label for="${idPlex}">${esc(texto('edicion.carpetas.plex'))}</label><input class="sk-cfg-campo" id="${idPlex}" spellcheck="false" autocomplete="off" placeholder="/mnt/musica" value="${esc(plex)}"></div>
      <div class="ed-carp-campo"><label for="${idLocal}">${esc(texto('edicion.carpetas.local'))}</label><input class="sk-cfg-campo" id="${idLocal}" spellcheck="false" autocomplete="off" placeholder="Z:\\musica" value="${esc(local)}"></div>
      <button class="icono-btn ed-carp-quitar" type="button" title="${esc(texto('edicion.carpetas.quitar'))}" aria-label="${esc(texto('edicion.carpetas.quitar'))}" aria-describedby="${idPlex}">${I.x}</button>
    </li>`;
}

function htmlSugerencias(sugerencias) {
  if (!sugerencias.length) return '';
  const chips = sugerencias.map((ruta) =>
    `<button class="sk-chip mono" type="button" data-sugerencia="${esc(ruta)}" title="${esc(ruta)}"><span>${esc(ruta)}</span></button>`).join('');
  return `<div class="ed-carp-sug"><span class="ed-carp-sug-t">${esc(texto('edicion.carpetas.sugerencias'))}</span>${chips}</div>`;
}

/* La lista, el estado vacío, las sugerencias que aún no se usan y el pie con
 * «Añadir carpeta». Las rutas salen siempre con `esc()`. */
/* Normaliza para comparar rutas como el servidor: separadores a /, sin barra
 * final y, en unidad o UNC, sin distinguir mayúsculas. */
function normalizarRuta(ruta) {
  let valor = String(ruta == null ? '' : ruta).trim().replace(/\\/g, '/');
  if (valor.length > 1) valor = valor.replace(/\/+$/, '');
  const sinMayusculas = valor.startsWith('//') || /^[a-z]:\//i.test(valor);
  return sinMayusculas ? valor.toLowerCase() : valor;
}

export function filaCarpetas(pares, { sugerencias = [] } = {}) {
  const lista = Array.isArray(pares) ? pares : [];
  const usadas = new Set(lista.map((p) => normalizarRuta(p && p.plex)));
  const libres = (Array.isArray(sugerencias) ? sugerencias : [])
    .filter((ruta) => typeof ruta === 'string' && ruta !== '' && !usadas.has(normalizarRuta(ruta)));
  const filas = lista.map((par, i) => filaPar(par, i)).join('');
  const vacio = lista.length
    ? ''
    : `<p class="ed-carp-vacio">${esc(texto('edicion.carpetas.vacio'))}</p>`;
  const cuerpoLista = lista.length
    ? `<ul class="ed-carp-lista" aria-label="${esc(texto('edicion.carpetas.titulo'))}">${filas}</ul>`
    : vacio;
  return `<div class="ed-carp" id="ed-carpetas"><div class="config-etiqueta">${esc(texto('edicion.carpetas.titulo'))}</div><div class="config-ayuda">${esc(texto('edicion.carpetas.ayuda'))}</div>
      ${cuerpoLista}
      ${htmlSugerencias(libres)}
      <div class="ed-carp-pie"><button class="btn ed-carp-anadir" type="button"${lista.length >= MAXIMO_PARES ? ' disabled' : ''}>${I.mas} ${esc(texto('edicion.carpetas.anadir'))}</button><p class="sk-cuenta-res" id="ed-carp-res" role="status"></p></div></div>`;
}

function valorDe(fila, selector) {
  const campo = fila.querySelector(selector);
  return campo && campo.value != null ? String(campo.value).trim() : '';
}

/* Los pares del DOM. Una fila con los dos campos vacíos no existe; una a medias
 * sí, para que quien guarda pueda decir que falta la otra ruta. */
export function leerPares($raiz) {
  if (!$raiz) return [];
  return [...$raiz.querySelectorAll('.ed-carp-fila')]
    .map((fila) => ({
      plex: valorDe(fila, 'input[id^="ed-carp-plex-"]'),
      local: valorDe(fila, 'input[id^="ed-carp-local-"]'),
    }))
    .filter((par) => par.plex !== '' || par.local !== '');
}

/* Edición sin carpetas: es la condición en la que no puede encenderse. */
export function hayQueAvisar(pares, activo) {
  return !!activo && (!Array.isArray(pares) || pares.length === 0);
}

// -------------------------------------------------------------------- DOM

const enganchados = new WeakSet();
const estados = new WeakMap();

function estadoDe($raiz) {
  if (!estados.has($raiz)) {
    estados.set($raiz, { ultimoGuardado: null, guardados: null, guardando: false, pendiente: null });
  }
  return estados.get($raiz);
}

const bloqueDe = (nodo) => (nodo ? nodo.closest('.ed-carp') : null);

function ponerEstado($raiz, clase, html, alerta = false) {
  const res = $raiz && $raiz.querySelector('#ed-carp-res');
  if (!res) return;
  res.className = `sk-cuenta-res${clase ? ` ${clase}` : ''}`;
  res.innerHTML = html;
  if (alerta) res.setAttribute('role', 'alert');
  else res.setAttribute('role', 'status');
}

function guardandoHtml() {
  return `<span class="spinner" style="width:12px;height:12px"></span> ${esc(texto('edicion.carpetas.guardando'))}`;
}

/* Habilita el interruptor solo con pares GUARDADOS y enseña u oculta el motivo
 * visible de que esté deshabilitado. */
function actualizarInterruptor($raiz, pares) {
  if (!$raiz) return;
  const input = $raiz.querySelector('#cfg-modulo-edicion');
  const falta = $raiz.querySelector('#ed-carp-faltan');
  const sinPares = pares.length === 0;
  if (input) {
    input.disabled = sinPares;
    if (sinPares) input.setAttribute('aria-describedby', 'ed-carp-faltan');
    else input.removeAttribute('aria-describedby');
  }
  if (falta) falta.hidden = !sinPares;
}

function valoresEntreComillas(mensaje) {
  return [...String(mensaje || '').matchAll(/«([^»]*)»/g)].map((m) => m[1]);
}

function marcarCamposMalos($raiz, mensaje) {
  const valores = new Set(valoresEntreComillas(mensaje).map(normalizarRuta));
  for (const input of $raiz.querySelectorAll('.ed-carp-fila input')) {
    if (valores.has(normalizarRuta(input.value))) {
      input.classList.add('mal');
      input.setAttribute('aria-invalid', 'true');
    }
  }
}

function limpiarCampo(input) {
  if (!input) return;
  input.classList.remove('mal');
  input.setAttribute('aria-invalid', 'false');
}

/* Añade una fila vacía al final y deja el foco en su ruta de Plex. */
function anadirFila($raiz, bloque) {
  const filas = bloque.querySelectorAll('.ed-carp-fila');
  const botonAnadir = bloque.querySelector('.ed-carp-anadir');
  if (filas.length >= MAXIMO_PARES) {
    ponerEstado($raiz, '', esc(texto('edicion.carpetas.limite', { n: MAXIMO_PARES })));
    if (botonAnadir) botonAnadir.disabled = true;
    return;
  }
  let lista = bloque.querySelector('.ed-carp-lista');
  if (!lista) {
    const vacio = bloque.querySelector('.ed-carp-vacio');
    lista = document.createElement('ul');
    lista.className = 'ed-carp-lista';
    lista.setAttribute('aria-label', texto('edicion.carpetas.titulo'));
    if (vacio && vacio.parentNode) vacio.parentNode.replaceChild(lista, vacio);
    else bloque.insertBefore(lista, bloque.querySelector('.ed-carp-pie'));
  }
  lista.insertAdjacentHTML('beforeend', filaPar({}, siguienteId++));
  const nueva = lista.lastElementChild;
  const input = nueva && nueva.querySelector('input');
  if (input) input.focus();
  if (lista.querySelectorAll('.ed-carp-fila').length >= MAXIMO_PARES && botonAnadir) botonAnadir.disabled = true;
}

function quitarFila($raiz, fila) {
  if (!fila || !fila.parentNode) return;
  const bloque = bloqueDe(fila);
  const lista = fila.parentNode;
  const siguiente = fila.nextElementSibling;
  fila.remove();
  const botonAnadir = bloque && bloque.querySelector('.ed-carp-anadir');
  if (lista && !lista.querySelector('.ed-carp-fila')) {
    const vacio = document.createElement('p');
    vacio.className = 'ed-carp-vacio';
    vacio.textContent = texto('edicion.carpetas.vacio');
    lista.parentNode.replaceChild(vacio, lista);
    if (botonAnadir) botonAnadir.focus();
  } else if (siguiente) {
    const quitar = siguiente.querySelector('.ed-carp-quitar');
    if (quitar) quitar.focus();
  } else if (botonAnadir) {
    botonAnadir.focus();
  }
  if (botonAnadir) botonAnadir.disabled = false;
  guardarPares($raiz, { alGuardar: estadoDe($raiz).alGuardar });
}

/* Rellena el primer `plex` vacío o crea una fila. La pastilla desaparece: el
 * par ya está en la lista y se guardará al completarse. */
function usarSugerencia($raiz, boton) {
  const bloque = bloqueDe(boton);
  if (!bloque) return;
  const ruta = boton.getAttribute('data-sugerencia') || '';
  let fila = [...bloque.querySelectorAll('.ed-carp-fila')]
    .find((f) => !valorDe(f, 'input[id^="ed-carp-plex-"]'));
  if (!fila) {
    const antes = bloque.querySelectorAll('.ed-carp-fila').length;
    anadirFila($raiz, bloque);
    const todas = bloque.querySelectorAll('.ed-carp-fila');
    if (todas.length === antes) return; // el tope no admite otra fila
    fila = todas[todas.length - 1];
  }
  const plex = fila && fila.querySelector('input[id^="ed-carp-plex-"]');
  const local = fila && fila.querySelector('input[id^="ed-carp-local-"]');
  if (plex) plex.value = ruta;
  if (local) local.focus();
  boton.remove();
  // Si la ruta local ya estaba escrita, el par queda completo y se guarda.
  if (local && local.value.trim() !== '') guardarPares($raiz, { alGuardar: estadoDe($raiz).alGuardar });
}

/* Guarda lo que haya, salvo filas a medias. Los cambios que lleguen mientras
 * vuela un PUT esperan y mandan lo último. */
async function guardarPares($raiz, { alGuardar } = {}) {
  const estado = estadoDe($raiz);
  if (estado.ultimoGuardado === null) {
    const guardados = typeof estado.guardados === 'function' ? estado.guardados() : leerPares($raiz);
    estado.ultimoGuardado = JSON.stringify(Array.isArray(guardados) ? guardados : []);
  }
  const pares = leerPares($raiz);
  if (pares.some((p) => p.plex === '' || p.local === '')) {
    if (!estado.guardando) ponerEstado($raiz, '', esc(texto('edicion.carpetas.pendiente')));
    return;
  }
  if (estado.guardando) {
    estado.pendiente = pares;
    return;
  }
  if (JSON.stringify(pares) === estado.ultimoGuardado) return;
  const input = $raiz.querySelector('#cfg-modulo-edicion');
  const estabaActiva = !!(input && input.checked);
  let siguiente = pares;
  estado.guardando = true;
  try {
    while (siguiente) {
      ponerEstado($raiz, '', guardandoHtml());
      try {
        const nuevos = await alGuardar(siguiente);
        estado.ultimoGuardado = JSON.stringify(siguiente);
        ponerEstado($raiz, 'ok', esc(texto('edicion.carpetas.guardado')));
        actualizarInterruptor($raiz, siguiente);
        if (estabaActiva && siguiente.length === 0 && nuevos && nuevos.edicionActivo === false) {
          ponerEstado($raiz, 'ok', esc(texto('edicion.carpetas.apagada')));
        }
      } catch (err) {
        ponerEstado($raiz, 'mal', esc(err && err.message ? err.message : String(err)), true);
        marcarCamposMalos($raiz, err && err.message ? err.message : String(err));
      }
      const pendiente = estado.pendiente;
      estado.pendiente = null;
      siguiente = pendiente && JSON.stringify(pendiente) !== estado.ultimoGuardado ? pendiente : null;
    }
  } finally {
    estado.guardando = false;
  }
}

/* Engancha el editor una sola vez por raíz. Los oyentes son delegados sobre el
 * contenedor que no se repinta (`#vista`), así que sobreviven a los repintados
 * de la tarjeta. */
export function engancharCarpetas($raiz, { alGuardar, guardados }) {
  if (!$raiz || enganchados.has($raiz)) return;
  enganchados.add($raiz);
  const estado = estadoDe($raiz);
  estado.alGuardar = alGuardar;
  estado.guardados = guardados;

  $raiz.addEventListener('click', (e) => {
    const boton = e.target && typeof e.target.closest === 'function' ? e.target.closest('button') : null;
    if (!boton || boton.disabled) return;
    if (boton.classList.contains('ed-carp-quitar')) {
      quitarFila($raiz, boton.closest('.ed-carp-fila'));
    } else if (boton.classList.contains('ed-carp-anadir')) {
      const bloque = bloqueDe(boton);
      if (bloque) anadirFila($raiz, bloque);
    } else if (boton.hasAttribute('data-sugerencia')) {
      usarSugerencia($raiz, boton);
    }
  });

  $raiz.addEventListener('input', (e) => {
    const input = e.target;
    if (!input || !/^ed-carp-(plex|local)-/.test(input.id || '')) return;
    limpiarCampo(input);
    ponerEstado($raiz, '', '');
  });

  $raiz.addEventListener('change', (e) => {
    const input = e.target;
    if (!input || !/^ed-carp-(plex|local)-/.test(input.id || '')) return;
    const bloque = bloqueDe(input);
    if (!bloque) return;
    const pares = leerPares(bloque);
    // Una pastilla deja de ofrecerse en cuanto su ruta está en la lista.
    const usadas = new Set(pares.map((p) => normalizarRuta(p.plex)));
    for (const chip of bloque.querySelectorAll('[data-sugerencia]')) {
      if (usadas.has(normalizarRuta(chip.getAttribute('data-sugerencia')))) chip.remove();
    }
    guardarPares($raiz, { alGuardar });
  });
}
