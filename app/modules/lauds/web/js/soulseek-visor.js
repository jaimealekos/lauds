/* Carátula ampliada de la pestaña Procesar de Soulseek (tarea 98): la
 * miniatura de una tarjeta es un botón y abre la imagen sola sobre el velo de
 * los modales de la casa. El diseño vive en
 * docs/modulos/soulseek-caratula-ampliada.md. Aquí quedan también las piezas
 * puras que comparten la miniatura y el visor (URL, rótulo y marcado), para
 * poder probarlas sin DOM. */

import { openModal } from './ui.js';
import { texto } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { ORIGENES_CARATULA } from './soulseek-utiles.js';
import { medidaCandidata } from './caratulas-internet.js';
import { rutaApi } from './direccion.js';

/* La talla con la que se midió la candidata de MusicBrainz (tamanoPortadaMB). */
export const TALLA_VISOR_MB = 1200;

/* Cuánto se espera antes de enseñar el cuadro de espera: por debajo de eso,
 * una imagen en caché ya está lista y no llega a verse. */
const RETARDO_ESPERA_MS = 150;

/* La query de la carátula del servidor: el rgmbid de la propuesta y una
 * versión que cambia en cada subida, para que el navegador no siga enseñando
 * la imagen vieja de la misma URL (T65). */
export function consultaCaratula(ed) {
  const q = new URLSearchParams();
  const rgmbid = String(ed.rgmbid || '').trim();
  if (rgmbid) q.set('rgmbid', rgmbid);
  if (ed.caratulaV) q.set('v', String(ed.caratulaV));
  const cadena = q.toString();
  return cadena ? `?${cadena}` : '';
}

/* La URL que abre el visor, según lo que enseñe la miniatura: la misma del
 * servidor para una carátula local, la talla grande de MusicBrainz para una
 * candidata elegida y la propia miniatura para iTunes y Deezer. Sin carátula,
 * cadena vacía (no hay visor). */
export function urlVisor(id, ed) {
  const manual = ed && ed.caratulaElegida;
  if (manual) {
    if (manual.origen === 'musicbrainz' && manual.rgmbid) {
      return rutaApi(`/musicbrainz/caratula/${encodeURIComponent(manual.rgmbid)}?t=${TALLA_VISOR_MB}`);
    }
    return manual.miniatura || '';
  }
  const caratula = ed && ed.caratula;
  if (caratula && ORIGENES_CARATULA.includes(caratula.origen)) {
    return rutaApi(`/soulseek/trabajos/${encodeURIComponent(id)}/caratula${consultaCaratula(ed)}`);
  }
  return '';
}

/* La imagen a la que se vuelve una vez si falla la grande. Solo la candidata
 * de MusicBrainz elegida tiene una talla distinta que probar. */
export function respaldoVisor(ed, url) {
  const manual = ed && ed.caratulaElegida;
  if (!manual || manual.origen !== 'musicbrainz') return '';
  const miniatura = manual.miniatura || '';
  return miniatura && miniatura !== url ? miniatura : '';
}

/* El rótulo de origen que comparten la miniatura y el pie del visor. */
export function rotuloCaratula(ed) {
  const manual = ed && ed.caratulaElegida;
  if (manual) {
    const medida = medidaCandidata(manual);
    return texto('soulseek.procesar.caratula.elegida') + (medida ? ` · ${medida}` : '');
  }
  const caratula = ed && ed.caratula;
  if (caratula && ORIGENES_CARATULA.includes(caratula.origen)) {
    const medida = caratula.ancho > 0 ? ` · ${caratula.ancho}×${caratula.alto}` : '';
    return texto(`soulseek.procesar.caratula.${caratula.origen}`) + medida;
  }
  return texto('soulseek.procesar.caratula.ausente');
}

/* El alt de la imagen ampliada: el nombre del disco, o el rótulo del visor si
 * la propuesta no trae ninguno. */
export function altVisor(ed) {
  const disco = String((ed && ed.disco) || '').trim();
  return disco ? texto('soulseek.procesar.caratula.alt', { disco }) : texto('soulseek.procesar.caratula.visor');
}

/* La miniatura como botón. Sin `src` no hay botón: así no queda un botón que
 * abra un visor vacío cuando no hay carátula. */
export function htmlAmpliar(src) {
  if (!src) return '';
  return `<button type="button" class="sk-proc-ampliar" data-sk="proc-caratula-ampliar"
      aria-haspopup="dialog" aria-label="${esc(texto('soulseek.procesar.caratula.ampliar'))}" title="${esc(texto('soulseek.procesar.caratula.ampliarAyuda'))}">
      <img alt="" src="${esc(src)}" loading="lazy">
      <span class="sk-proc-ampliar-chapa" aria-hidden="true">${I.expand}</span>
    </button>`;
}

/* El interior del visor. La imagen y el cuadro de espera empiezan ocultos: si
 * la imagen está en caché, `load` los resuelve antes de que se vea nada; si no,
 * el cuadro sale a los 150 ms sin `load`. */
function htmlVisor(src, alt, pie) {
  const rotuloCerrar = esc(`${texto('ui.cerrar')} (Esc)`);
  return `<button type="button" class="accion icono sk-visor-cerrar" aria-label="${esc(texto('ui.cerrar'))}" title="${rotuloCerrar}">${I.x}</button>
    <figure class="sk-visor-marco">
      <div class="sk-visor-espera" role="status" hidden>
        <span class="giro" aria-hidden="true"></span>
        <span>${esc(texto('soulseek.procesar.caratula.cargando'))}</span>
      </div>
      <img class="sk-visor-img" alt="${esc(alt)}" src="${esc(src)}" decoding="async" hidden>
      <figcaption class="sk-visor-pie" id="sk-visor-pie">${esc(pie)}</figcaption>
    </figure>`;
}

/* Abre la carátula de una tarjeta. `openModal` pone el velo, cierra con Esc y
 * con `pointerdown` fuera; aquí se añaden la clase y los atributos del
 * diálogo, el cierre por el hueco del marco, el foco atrapado en Cerrar y la
 * vuelta del foco a la miniatura de la tarjeta. */
export function abrirVisor(ed, { id } = {}) {
  if (document.querySelector('.modal.sk-visor')) return;
  const src = urlVisor(id, ed);
  if (!src) return;
  const pie = rotuloCaratula(ed);
  const respaldo = respaldoVisor(ed, src);
  let alCancelar = () => {};

  openModal(htmlVisor(src, altVisor(ed), pie), {
    onOpen(modal, close) {
      modal.classList.add('sk-visor');
      modal.setAttribute('role', 'dialog');
      modal.setAttribute('aria-modal', 'true');
      modal.setAttribute('aria-label', texto('soulseek.procesar.caratula.visor'));
      modal.setAttribute('aria-describedby', 'sk-visor-pie');

      const img = modal.querySelector('.sk-visor-img');
      const espera = modal.querySelector('.sk-visor-espera');
      const pieEl = modal.querySelector('.sk-visor-pie');
      const boton = modal.querySelector('.sk-visor-cerrar');
      let temporizador = null;
      let respaldoProbado = false;
      let cerrado = false;
      let soltar = () => {};

      const volverAlFoco = () => {
        if (id == null) return;
        const tarjeta = [...document.querySelectorAll('.sk-proc-tarjeta')]
          .find((el) => el.dataset.id === String(id));
        const destino = tarjeta && tarjeta.querySelector('.sk-proc-ampliar');
        if (destino && destino.focus) destino.focus();
      };

      /* El foco se devuelve en el siguiente fotograma: si se hace dentro del
       * `pointerdown` que cierra, el `mousedown` de compatibilidad posterior
       * puede volver a mandarlo al body. */
      const aplazarFoco = () => requestAnimationFrame(volverAlFoco);

      const cerrar = () => {
        if (cerrado) return;
        cerrado = true;
        soltar();
        close();
        aplazarFoco();
      };

      const alTeclear = (evento) => {
        if (!modal.isConnected) { soltar(); return; }
        if (evento.key !== 'Tab') return;
        evento.preventDefault();
        if (boton) boton.focus();
      };

      const alPulsarDentro = (evento) => {
        const objetivo = evento.target;
        if (!objetivo || !objetivo.closest) return;
        if (objetivo.closest('.sk-visor-img') || objetivo.closest('.sk-visor-cerrar')) return;
        cerrar();
      };

      soltar = () => {
        if (temporizador) { clearTimeout(temporizador); temporizador = null; }
        document.removeEventListener('keydown', alTeclear, true);
        modal.removeEventListener('pointerdown', alPulsarDentro);
      };

      alCancelar = () => {
        if (cerrado) return;
        cerrado = true;
        soltar();
        aplazarFoco();
      };

      document.addEventListener('keydown', alTeclear, true);
      modal.addEventListener('pointerdown', alPulsarDentro);
      if (boton) boton.addEventListener('click', cerrar);

      const acabarEspera = () => {
        if (temporizador) { clearTimeout(temporizador); temporizador = null; }
      };

      const alCargar = () => {
        acabarEspera();
        if (espera && espera.isConnected) espera.remove();
        img.hidden = false;
        pieEl.textContent = `${pie} · ${img.naturalWidth}×${img.naturalHeight}`;
      };

      const alFallar = () => {
        if (respaldo && !respaldoProbado) {
          respaldoProbado = true;
          img.src = respaldo;
          return;
        }
        acabarEspera();
        if (!espera || !espera.isConnected) return;
        espera.hidden = false;
        espera.classList.add('error');
        espera.innerHTML = `${I.imagen}<span>${esc(texto('soulseek.procesar.caratula.errorVisor'))}</span>`;
      };

      img.addEventListener('load', alCargar);
      img.addEventListener('error', alFallar);
      if (img.complete) {
        if (img.naturalWidth > 0) alCargar();
        else alFallar();
      } else {
        temporizador = setTimeout(() => { if (espera) espera.hidden = false; }, RETARDO_ESPERA_MS);
      }
    },
    onCancel() { alCancelar(); },
  });
}
