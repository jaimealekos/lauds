/* Ayuda: la sección de la pantalla de configuración.
 *
 * Hoy tiene un tema, los atajos de teclado, que se pinta desde la tabla de
 * atajos.js: aquí no se escribe ninguna tecla a mano. La lista es un sumario
 * de revista —la acción, una línea de puntos, la tecla— y las teclas son
 * teclas: se hunden cuando se pulsan de verdad (`iluminar`, que llama main.js
 * después de ejecutar el atajo).
 */

import { ATAJOS, ATAJOS_CARCASA, ATAJOS_EDICION, ATAJOS_MAPA, ATAJOS_PODCAST, TECLAS_MEDIOS, GRUPOS, SALTO_SEGUNDOS, PASO_VOLUMEN, claveDe } from './atajos.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { esc } from './fmt.js';

/* Cómo se enseña cada tecla con nombre. Las flechas y el retroceso van
 * dibujados, no con el carácter: ← y → no están en el subconjunto de Geist
 * Mono que se sirve y saldrían con la fuente de repuesto, distintos de ↑ y ↓.
 * `texto`/`nombre` son claves de traducción, no el texto en sí. */
const TECLAS = {
  ' ':          { texto: 'tecla.espacio' },
  'Escape':     { texto: 'tecla.esc' },
  'Delete':     { texto: 'tecla.supr' },
  'Home':       { texto: 'tecla.inicio' },
  'End':        { texto: 'tecla.fin' },
  'PageUp':     { texto: 'tecla.rePag' },
  'PageDown':   { texto: 'tecla.avPag' },
  'Enter':      { texto: 'tecla.intro' },
  'Backspace':  { icono: 'retroceso', nombre: 'tecla.retroceso' },
  'ArrowUp':    { icono: 'arriba',    nombre: 'tecla.arriba' },
  'ArrowDown':  { icono: 'abajo',     nombre: 'tecla.abajo' },
  'ArrowLeft':  { icono: 'izquierda', nombre: 'tecla.izquierda' },
  'ArrowRight': { icono: 'derecha',   nombre: 'tecla.derecha' },
};

/* Datos de interpolación de `atajo.avanzar`, `atajo.retroceder`,
 * `atajo.subirVolumen` y `atajo.bajarVolumen`: los mismos para todas las
 * filas, así que se calculan una sola vez. */
const DATOS_ATAJO = { n: SALTO_SEGUNDOS, p: PASO_VOLUMEN * 100 };

const DURACION_PULSADA_MS = 340;

function icono(nombre) {
  if (!I[nombre]) throw new Error(`La ayuda usa el icono «${nombre}», que no existe en icons.js: añádelo allí o corrige el nombre`);
  return I[nombre];
}

function teclaHtml(tecla) {
  const t = TECLAS[tecla];
  if (t && t.icono) return `<kbd class="tecla">${icono(t.icono)}<span class="tecla-nombre">${esc(texto(t.nombre))}</span></kbd>`;
  return `<kbd class="tecla">${esc(t ? texto(t.texto) : tecla.toUpperCase())}</kbd>`;
}

/* La combinación entera: <kbd> dentro de <kbd>, que es como el HTML dice que
 * se escribe un atajo. Con `iconos` (teclas de medios) es una sola tecla
 * dibujada, con su nombre para los lectores de pantalla. */
export function teclasHtml(entrada) {
  if (entrada.iconos) {
    return `<kbd class="atajo-teclas"><kbd class="tecla">${entrada.iconos.map(icono).join('')}<span class="tecla-nombre">${esc(texto(entrada.nombre))}</span></kbd></kbd>`;
  }
  const partes = [];
  if (entrada.ctrl) partes.push('<kbd class="tecla">Ctrl</kbd>');
  if (entrada.shift) partes.push('<kbd class="tecla">Shift</kbd>');
  partes.push(teclaHtml(entrada.tecla));
  return `<kbd class="atajo-teclas">${partes.join('<span class="atajo-mas" aria-hidden="true">+</span>')}</kbd>`;
}

/* Una fila. `indice` es su posición en la lista entera y marca el retardo de
 * su línea de puntos (--i, en el CSS). Las entradas con tecla llevan
 * `data-atajo` para que `iluminar` las encuentre, salvo con `conId` falso
 * (las del mapa, cuya clave chocaría con la de la reproducción). */
export function filaAtajo(entrada, indice, { conId = true } = {}) {
  const id = conId && entrada.tecla ? ` data-atajo="${esc(claveDe(entrada))}"` : '';
  return `<li class="atajo"${id} style="--i:${indice}"><span class="atajo-hace">${esc(texto(entrada.hace, DATOS_ATAJO))}</span>${teclasHtml(entrada)}</li>`;
}

function grupoHtml(titulo, entradas, desde, nota = '', { conId = true } = {}) {
  return `<section class="atajos-grupo">
  <h4 class="atajos-rotulo">${esc(titulo)}</h4>${nota ? `\n  <p class="atajos-nota">${esc(nota)}</p>` : ''}
  <ul class="atajos-lista">
${entradas.map((e, i) => '    ' + filaAtajo(e, desde + i, { conId })).join('\n')}
  </ul>
</section>`;
}

/* El HTML de la sección. `carcasa`: si la abre el .exe (salen sus atajos y las
 * entradas de ATAJOS con `cuando: 'carcasa'`); fuera del .exe, ni unos ni
 * otros. `plegada`: el tema empieza cerrado (en el móvil, que casi nunca tiene
 * teclado). Función pura: no toca el DOM, y por eso se puede probar. */
export function vistaAyuda({ carcasa = false, plegada = false, edicion = false } = {}) {
  const grupos = [];
  for (const g of GRUPOS) {
    /* El grupo Ventana solo existe en el .exe y junta dos orígenes: lo que
     * resuelve la web dentro de la carcasa (F5 y Ctrl+T, en ATAJOS) y lo que
     * captura la carcasa (Ctrl+F5, F11 y Ctrl+Q, en ATAJOS_CARCASA). `orden`
     * fija la sucesión de sus cinco filas. */
    if (g.id === 'ventana') {
      if (!carcasa) continue;
      const entradas = [...ATAJOS.filter((a) => a.grupo === 'ventana'), ...ATAJOS_CARCASA]
        .sort((a, b) => a.orden - b.orden);
      grupos.push([texto(g.titulo), entradas, '']);
      continue;
    }
    /* El del mapa sale con y sin carcasa, y sin `data-atajo`: `iluminar` no
     * lo buscará nunca (el mapa y la ayuda no están a la vez en pantalla) y
     * sus claves chocarían con las de la reproducción (→, ←, Shift+→). */
    if (g.id === 'mapa') {
      grupos.push([texto(g.titulo), ATAJOS_MAPA, texto('ayuda.mapaNota'), { conId: false }]);
      continue;
    }
    /* El de Edición solo sale con el módulo encendido y, como el del mapa, sin
     * `data-atajo`: sus claves (Supr, Esc, E) chocarían con las de ATAJOS. */
    if (g.id === 'edicion') {
      if (edicion) grupos.push([texto(g.titulo), ATAJOS_EDICION, '', { conId: false }]);
      continue;
    }
    /* El de Podcasts sale siempre, pero sin `data-atajo`: sus claves (L, [, ])
     * chocarían con las de ATAJOS, y la ayuda no está en pantalla mientras
     * suena un podcast. */
    if (g.id === 'podcasts') {
      grupos.push([texto(g.titulo), ATAJOS_PODCAST, '', { conId: false }]);
      continue;
    }
    grupos.push([texto(g.titulo), ATAJOS.filter((a) => a.grupo === g.id && (carcasa || a.cuando !== 'carcasa')), '']);
  }
  grupos.push([texto('ayuda.medios'), TECLAS_MEDIOS, texto('ayuda.mediosNota')]);
  let indice = 0;
  const html = grupos.map(([titulo, entradas, nota, opciones]) => {
    const h = grupoHtml(titulo, entradas, indice, nota, opciones);
    indice += entradas.length;
    return h;
  }).join('\n');
  return `<details class="ayuda-tema"${plegada ? '' : ' open'}>
  <summary class="ayuda-cab">
    <div class="config-texto">
      <h3 class="ayuda-tema-t">${texto('ayuda.titulo')}</h3>
      <div class="config-ayuda">${carcasa ? texto('ayuda.notaCarcasa') : texto('ayuda.nota')}</div>
    </div>
    <span class="ayuda-flecha" aria-hidden="true">${I.chevD}</span>
  </summary>
  <div class="atajos">
${html}
  </div>
</details>`;
}

/* Hunde la tecla de la fila correspondiente si la ayuda está en pantalla.
 * Lo llama main.js DESPUÉS de ejecutar el atajo: es un adorno y no puede
 * ponerse por delante de lo que la tecla hace. */
let apagar = 0;
export function iluminar(atajo) {
  const fila = document.querySelector(`.atajo[data-atajo="${claveDe(atajo)}"]`);
  if (!fila) return;
  for (const otra of document.querySelectorAll('.atajo.pulsado')) otra.classList.remove('pulsado');
  fila.classList.add('pulsado');
  clearTimeout(apagar);
  apagar = setTimeout(() => fila.classList.remove('pulsado'), DURACION_PULSADA_MS);
}
