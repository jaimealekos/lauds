/* El paso «Encuadre» de la carátula, como pieza suelta.
 *
 * Nació dentro del editor de playlist (tarea 33) y vive aquí para que también
 * lo pueda abrir la vista de una playlist al soltarle una imagen encima
 * (tarea 43): el editor lo monta como un paso más de su diálogo y la vista, en
 * un diálogo propio. La geometría pura está en recorte.js; aquí queda el
 * dibujo, los gestos y el recorte con `canvas`.
 *
 * `montarEncuadre(contenedor, opciones)` pinta dentro de `contenedor` el título,
 * el cuadro, la vista previa y sus botones, y devuelve un mando con `cerrar()`.
 * Quien lo monta decide qué pasa al usar (`alUsar(blob, encuadre, media)`) y al
 * cancelar o pulsar Esc (`alSalir()`).
 */

import { texto, plural } from './idiomas.js';
import { esc, fmtNum } from './fmt.js';
import { I } from './icons.js';
import { toast } from './ui.js';
import * as R from './recorte.js';

/* La vista previa se anuncia a los lectores con este retardo, para no soltar
 * un mensaje por cada píxel que se arrastra. */
const ANUNCIO_RECORTE_MS = 500;
/* Al tocar el cuadro se realza este rato. */
const REALCE_CUADRO_MS = 600;
/* Y este es el salto al centrar el cuadro con un toque. */
const SALTO_CUADRO_MS = 220;
/* Por debajo de este lado (píxeles de imagen) la carátula se avisa como
 * pequeña para la cabecera. */
const LADO_MIN_CABECERA = 432;

/* El valor de `--recorte-min-css` (72; 88 con dedo), que es lo más pequeño que
 * puede verse el cuadro en pantalla. */
function minCssRecorte() {
  const v = getComputedStyle(document.documentElement).getPropertyValue('--recorte-min-css');
  return parseFloat(v) || 72;
}

/* El ancho de la caja de la imagen cuando el marco aún no se ha medido (el
 * diálogo se acaba de pintar): `--recorte-lado`. */
function ladoCss() {
  const v = getComputedStyle(document.documentElement).getPropertyValue('--recorte-lado');
  return parseFloat(v) || 360;
}

/* El subtítulo de la fila de la previa: el que traiga el item (el logo de una
 * emisora, tarea 105) o, como siempre, «N pistas». */
export function subtituloRecorte(item) {
  if (item && item.subtitulo) return String(item.subtitulo);
  const n = (item && item.leafCount) || 0;
  return `${fmtNum(n)} ${plural('vista.pistas', n)}`;
}

export function htmlEncuadre(media, item, esApunte) {
  const tactil = matchMedia('(pointer: coarse)').matches;
  return `
    <h3 class="editor-t">${texto('editor.recorte.titulo')}</h3>
    <p class="recorte-ayuda" id="recorte-ayuda">${texto(tactil ? 'editor.recorte.ayudaTactil' : 'editor.recorte.ayuda')}</p>
    <div class="recorte">
      <div class="recorte-marco">
        <div class="recorte-escena">
          <div class="recorte-imagen"><img src="${media.url}" alt="" draggable="false"><div class="recorte-velo"></div></div>
          <div class="recorte-cuadro" tabindex="0" role="group" aria-roledescription="${texto('editor.recorte.rol')}" aria-label="${texto('editor.recorte.cuadro')}" aria-describedby="recorte-ayuda recorte-teclas">
            <span class="recorte-tercios" aria-hidden="true"></span>
            <span class="recorte-tirador" data-esquina="nw" aria-hidden="true"></span>
            <span class="recorte-tirador" data-esquina="ne" aria-hidden="true"></span>
            <span class="recorte-tirador" data-esquina="sw" aria-hidden="true"></span>
            <span class="recorte-tirador" data-esquina="se" aria-hidden="true"></span>
          </div>
        </div>
      </div>
      <aside class="recorte-previa" aria-label="${texto('editor.recorte.previa')}">
        <div class="recorte-rotulo columna">${texto('editor.recorte.enColumna')}</div>
        <div class="recorte-fila${esApunte ? ' apunte' : ''}">
          <span class="recorte-mini"></span>
          <span class="recorte-fila-n"><span class="recorte-fila-t">${esc(item.title)}</span><span class="recorte-fila-s">${esc(subtituloRecorte(item))}</span></span>
        </div>
        <div class="recorte-rotulo cabecera">${texto('editor.recorte.enCabecera')}</div>
        <span class="recorte-grande"></span>
        <p class="recorte-medida num"></p>
        <p class="recorte-aviso" hidden>${I.aviso}<span>${texto('editor.recorte.pequena')}</span></p>
        <p class="recorte-teclas" id="recorte-teclas">${texto('editor.recorte.teclas')}</p>
      </aside>
    </div>
    <span class="vh" aria-live="polite" id="recorte-anuncio"></span>
    <div class="modal-actions">
      <button class="btn" data-act="recorte-cancelar">${texto('ui.cancelar')}</button>
      <button class="btn primary" data-act="recorte-usar">${texto('editor.recorte.usar')}</button>
    </div>`;
}

export function montarEncuadre(contenedor, { media, enc, item, esApunte = false, alUsar, alSalir }) {
  contenedor.innerHTML = htmlEncuadre(media, item, esApunte);

  const marco = contenedor.querySelector('.recorte-marco');
  const lado = Math.max(120, (marco.clientWidth || ladoCss()) - 32);
  const escena = R.escena(media.w, media.h, lado);
  const minCss = minCssRecorte();
  const r = {
    imagen: media.imagen, url: media.url, png: media.png,
    w: media.w, h: media.h, s: escena.s, minCss,
    enc: R.limitar(enc || R.encuadreInicial(media.w, media.h), media.w, media.h, escena.s, minCss),
    gesto: null, timerActivo: 0, anuncioTimer: 0, recortando: false, cerrado: false,
    $marco: marco,
    $escena: contenedor.querySelector('.recorte-escena'),
    $cuadro: contenedor.querySelector('.recorte-cuadro'),
    $velo: contenedor.querySelector('.recorte-velo'),
    $mini: contenedor.querySelector('.recorte-mini'),
    $grande: contenedor.querySelector('.recorte-grande'),
    $medida: contenedor.querySelector('.recorte-medida'),
    $aviso: contenedor.querySelector('.recorte-aviso'),
    $anuncio: contenedor.querySelector('#recorte-anuncio'),
  };
  r.$escena.style.width = escena.ancho + 'px';
  r.$escena.style.height = escena.alto + 'px';

  const botonUsar = contenedor.querySelector('[data-act="recorte-usar"]');

  async function usar() {
    if (r.recortando || r.cerrado) return;
    botonUsar.disabled = true;
    botonUsar.innerHTML = `<span class="spinner"></span>${texto('editor.recorte.recortando')}`;
    r.recortando = true;
    let blob;
    try {
      blob = await R.recortar(r.imagen, r.enc, { png: r.png });
    } catch (err) {
      botonUsar.disabled = false;
      botonUsar.textContent = texto('editor.recorte.usar');
      r.recortando = false;
      toast(texto('editor.recorte.errorRecortar', { error: err.message }), { error: true });
      return;
    }
    r.recortando = false;
    alUsar(blob, { ...r.enc }, { imagen: r.imagen, url: r.url, png: r.png, w: r.w, h: r.h });
  }

  contenedor.querySelector('[data-act="recorte-cancelar"]').addEventListener('click', () => alSalir());
  botonUsar.addEventListener('click', usar);

  const onKey = (e) => {
    if (r.cerrado) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      alSalir();
      return;
    }
    if (e.key === 'Enter' && !(e.target.closest && e.target.closest('button'))) {
      e.preventDefault();
      usar();
    }
  };
  window.addEventListener('keydown', onKey, true);

  montarGestos(r);
  pintar(r);
  r.$cuadro.focus();

  return {
    cerrar() {
      r.cerrado = true;
      clearTimeout(r.anuncioTimer);
      clearTimeout(r.timerActivo);
      window.removeEventListener('keydown', onKey, true);
    },
  };
}

/* El punto de pantalla, en píxeles de la imagen. */
function aImagen(r, clientX, clientY) {
  const rect = r.$escena.getBoundingClientRect();
  return { x: (clientX - rect.left) / r.s, y: (clientY - rect.top) / r.s };
}

/* Arrastrar una esquina: la opuesta queda fija y el lado es el mayor de los dos
 * catetos desde ella, acotado al mínimo y al máximo de la imagen. */
function redimensionar(esquina, base, px, py, w, h, s, minCss) {
  let c;
  if (esquina === 'se') c = Math.max(px - base.x, py - base.y);
  else if (esquina === 'nw') c = Math.max(base.x + base.c - px, base.y + base.c - py);
  else if (esquina === 'ne') c = Math.max(px - base.x, base.y + base.c - py);
  else c = Math.max(base.x + base.c - px, py - base.y);
  c = Math.min(Math.min(w, h), Math.max(R.ladoMinimo(w, h, s, minCss), Math.round(c)));
  let x, y;
  if (esquina === 'se') { x = base.x; y = base.y; }
  else if (esquina === 'nw') { x = base.x + base.c - c; y = base.y + base.c - c; }
  else if (esquina === 'ne') { x = base.x; y = base.y + base.c - c; }
  else { x = base.x + base.c - c; y = base.y; }
  return R.limitar({ x, y, c }, w, h, s, minCss);
}

function pintar(r) {
  const cx = r.enc.x * r.s;
  const cy = r.enc.y * r.s;
  const cl = r.enc.c * r.s;
  r.$cuadro.style.transform = `translate(${cx}px, ${cy}px)`;
  r.$cuadro.style.width = cl + 'px';
  r.$cuadro.style.height = cl + 'px';
  r.$velo.style.transform = `translate(${cx}px, ${cy}px)`;
  r.$velo.style.width = cl + 'px';
  r.$velo.style.height = cl + 'px';
  r.$medida.textContent = texto('editor.recorte.medida', { c: fmtNum(r.enc.c) });
  r.$aviso.hidden = r.enc.c >= LADO_MIN_CABECERA;
  pintarPrevia(r.$mini, r, r.$mini.clientWidth || 34);
  pintarPrevia(r.$grande, r, r.$grande.clientWidth || 120);
  programarAnuncio(r);
}

/* Las dos vistas previas son fondos CSS, no lienzos: siguen al cuadro a 60 fps
 * sin volver a dibujar. La ventana visible es el recorte (x, y, c) escalado a
 * `p` píxeles de lado. */
function pintarPrevia(el, r, p) {
  if (!el) return;
  el.style.backgroundImage = `url("${r.url}")`;
  el.style.backgroundSize = `${r.w * p / r.enc.c}px ${r.h * p / r.enc.c}px`;
  el.style.backgroundPosition = `${-r.enc.x * p / r.enc.c}px ${-r.enc.y * p / r.enc.c}px`;
}

function programarAnuncio(r) {
  clearTimeout(r.anuncioTimer);
  r.anuncioTimer = setTimeout(() => {
    if (r.cerrado) return;
    r.$anuncio.textContent = texto('editor.recorte.anuncio', {
      c: fmtNum(r.enc.c),
      izq: Math.round(r.enc.x / r.w * 100),
      arr: Math.round(r.enc.y / r.h * 100),
    });
  }, ANUNCIO_RECORTE_MS);
}

function activarRecorte(r) {
  r.$cuadro.classList.add('activo');
  clearTimeout(r.timerActivo);
  r.timerActivo = setTimeout(() => {
    if (!r.cerrado && r.$cuadro) r.$cuadro.classList.remove('activo');
  }, REALCE_CUADRO_MS);
}

function montarGestos(r) {
  const cuadro = r.$cuadro;
  const punteros = new Map();

  r.$marco.addEventListener('wheel', (e) => {
    if (r.cerrado) return;
    e.preventDefault();
    r.enc = R.rueda(r.enc, e.deltaY, e.deltaMode, r.w, r.h, r.s, r.minCss);
    pintar(r);
    activarRecorte(r);
  }, { passive: false });

  /* Un toque o clic en lo oscurecido centra el cuadro en ese punto. */
  r.$escena.addEventListener('pointerdown', (e) => {
    if (r.cerrado || (e.target.closest && e.target.closest('.recorte-cuadro'))) return;
    const p = aImagen(r, e.clientX, e.clientY);
    const c = r.enc.c;
    r.enc = R.limitar({ x: Math.round(p.x - c / 2), y: Math.round(p.y - c / 2), c }, r.w, r.h, r.s, r.minCss);
    r.$cuadro.classList.add('salta');
    r.$velo.classList.add('salta');
    pintar(r);
    setTimeout(() => {
      if (r.cerrado) return;
      r.$cuadro.classList.remove('salta');
      r.$velo.classList.remove('salta');
    }, SALTO_CUADRO_MS);
    r.$cuadro.focus();
  });

  cuadro.addEventListener('pointerdown', (e) => {
    if (r.cerrado) return;
    e.preventDefault();
    cuadro.focus();
    punteros.set(e.pointerId, { x: e.clientX, y: e.clientY });
    cuadro.setPointerCapture(e.pointerId);
    if (punteros.size === 2) {
      const [a, b] = [...punteros.values()];
      r.gesto = {
        tipo: 'pellizco', base: { ...r.enc }, d0: Math.hypot(a.x - b.x, a.y - b.y) || 1,
        midIni: aImagen(r, (a.x + b.x) / 2, (a.y + b.y) / 2),
      };
    } else {
      const tir = e.target.closest && e.target.closest('.recorte-tirador');
      r.gesto = tir
        ? { tipo: 'esquina', esquina: tir.dataset.esquina, base: { ...r.enc } }
        : { tipo: 'mover', base: { ...r.enc }, ini: aImagen(r, e.clientX, e.clientY) };
    }
    r.$marco.classList.add('moviendo');
    r.$cuadro.classList.add('activo');
  });

  cuadro.addEventListener('pointermove', (e) => {
    if (r.cerrado || !r.gesto) return;
    if (punteros.has(e.pointerId)) punteros.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const g = r.gesto;
    const p = aImagen(r, e.clientX, e.clientY);
    if (g.tipo === 'pellizco') {
      const [a, b] = [...punteros.values()];
      if (!a || !b) return;
      const d = Math.hypot(a.x - b.x, a.y - b.y) || 1;
      const mid = aImagen(r, (a.x + b.x) / 2, (a.y + b.y) / 2);
      const crecido = R.escalar(g.base, d / g.d0, r.w, r.h, r.s, r.minCss, g.midIni);
      r.enc = R.mover(crecido, mid.x - g.midIni.x, mid.y - g.midIni.y, r.w, r.h, r.s, r.minCss);
    } else if (g.tipo === 'esquina') {
      r.enc = redimensionar(g.esquina, g.base, p.x, p.y, r.w, r.h, r.s, r.minCss);
    } else {
      r.enc = R.mover(g.base, p.x - g.ini.x, p.y - g.ini.y, r.w, r.h, r.s, r.minCss);
    }
    pintar(r);
  });

  const soltar = (e) => {
    punteros.delete(e.pointerId);
    if (r.cerrado) return;
    r.gesto = null;
    if (punteros.size === 0) r.$marco.classList.remove('moviendo');
  };
  cuadro.addEventListener('pointerup', soltar);
  cuadro.addEventListener('pointercancel', soltar);

  cuadro.addEventListener('keydown', (e) => {
    if (r.cerrado) return;
    if (e.key.startsWith('Arrow')) {
      r.enc = R.teclaMover(r.enc, e.key, r.w, r.h, r.s, r.minCss, e.shiftKey);
    } else if (e.key === '+' || e.key === '=') {
      r.enc = R.teclaEscalar(r.enc, 1, r.w, r.h, r.s, r.minCss);
    } else if (e.key === '-' || e.key === '_') {
      r.enc = R.teclaEscalar(r.enc, -1, r.w, r.h, r.s, r.minCss);
    } else {
      return;
    }
    e.preventDefault();
    pintar(r);
    activarRecorte(r);
  });
}
