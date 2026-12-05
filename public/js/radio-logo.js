/* El logo propio de una emisora (docs/modulos/radio-logo-propio.md §2): el
 * menú del clic derecho sobre la tarjeta, la subida de un fichero con su paso
 * «Encuadre» cuando no es cuadrado y el diálogo de candidatas de internet.
 *
 * Las decisiones puras —subir tal cual, encuadrar o rechazar por peso, y las
 * entradas del menú según `logoManual`— se prueban sin navegador. El resto
 * habla con `radioApi` y pinta con las piezas de la casa: `openMenu`,
 * `openModal`, `htmlPanelCaratulas` y el encuadre de las playlists.
 */

import { radioApi, urlLogo } from './radio-api.js';
import { openMenu, openModal, toast } from './ui.js';
import { texto } from './idiomas.js';
import { conDecimales, esc } from './fmt.js';
import { I } from './icons.js';
import { monogramaHtml } from './radio-monograma.js';
import { htmlPanelCaratulas, medidaCandidata, mismaCandidata } from './caratulas-internet.js';
import { abrirEncuadreDeLista, decodificarImagen } from './caratula-lista.js';
import { esCuadrada } from './recorte.js';

/* El tope del servidor (`logos.TopeBytes`): una imagen mayor no entra. */
export const LIMITE_LOGO_BYTES = 2 * 1024 * 1024;

/* Las claves del panel de candidatas para el logo, no las de las carátulas. */
const CLAVES_LOGO = {
  buscando: 'radio.logoBuscando',
  vacio: 'radio.logoVacio',
  error: 'radio.logoErrorBuscar',
};

/* ¿Se sube tal cual, se abre «Encuadre» o se rechaza por peso? Solo se rechaza
 * una imagen cuadrada que ya pasa del tope: la no cuadrada se recorta, y el
 * recorte suele bajar el peso por debajo del límite. */
export function decisionLogo(w, h, bytes, { maxBytes = LIMITE_LOGO_BYTES } = {}) {
  if (esCuadrada(w, h)) return bytes > maxBytes ? 'pesada' : 'directa';
  return 'encuadre';
}

/* Las entradas de `openMenu` para el menú del logo. La tercera —volver al
 * automático— solo tiene sentido si hay un logo propio que descartar. */
export function entradasMenuLogo(emisora, { subir, buscar, automatico }) {
  const items = [
    { label: texto('radio.logoMenuSubir'), icon: 'subir', action: subir },
    { label: texto('radio.logoMenuBuscar'), icon: 'buscar', action: buscar },
  ];
  if (emisora && emisora.logoManual) {
    items.push({ sep: true });
    items.push({ label: texto('radio.logoMenuAutomatico'), icon: 'deshacer', action: automatico });
  }
  return items;
}

/* Abre el menú del logo en unas coordenadas (el clic derecho o la tecla Menú).
 * Lo usan también el menú ⋯ de la emisora y el teclado de la vista. */
export function menuLogo(emisora, x, y, { alCambiar } = {}) {
  openMenu(entradasMenuLogo(emisora, {
    subir: () => subirLogoPropio(emisora, { alCambiar }),
    buscar: () => buscarLogoInternet(emisora, { alCambiar }),
    automatico: () => volverLogoAutomatico(emisora, { alCambiar }),
  }), x, y);
}

/* Un megabyte con un decimal, para el aviso de peso. */
function megas(bytes) {
  return conDecimales(bytes / (1024 * 1024), 1);
}

/* La tarjeta se repinta al cambiar el logo: el foco vuelve a su botón buscado
 * otra vez, no al que había. */
function devolverFoco(emisora) {
  const id = String(emisora && emisora.id);
  const tarjeta = [...document.querySelectorAll('.radio-tarjeta')]
    .find((t) => t.dataset.id === id);
  const tocar = tarjeta && tarjeta.querySelector('.radio-tocar');
  if (tocar) tocar.focus();
}

// ------------------------------------------------------------------ subir

/* Pide un fichero del disco y lo sube. Si no es cuadrado, pasa antes por el
 * mismo paso «Encuadre» de las playlists y sube el recorte. */
export function subirLogoPropio(emisora, { alCambiar } = {}) {
  const entrada = document.createElement('input');
  entrada.type = 'file';
  entrada.accept = 'image/*';
  entrada.addEventListener('change', async () => {
    const fichero = entrada.files && entrada.files[0];
    if (!fichero) return;
    let media;
    try {
      media = await decodificarImagen(fichero);
    } catch {
      toast(texto('radio.logoNoImagen'), { error: true });
      devolverFoco(emisora);
      return;
    }
    const decision = decisionLogo(media.w, media.h, fichero.size);
    if (decision === 'pesada') {
      URL.revokeObjectURL(media.url);
      toast(texto('radio.logoPesado', {
        n: megas(fichero.size),
        max: megas(LIMITE_LOGO_BYTES),
      }), { error: true });
      devolverFoco(emisora);
      return;
    }
    if (decision === 'directa') {
      URL.revokeObjectURL(media.url);
      await subirYavisar(emisora, fichero, { alCambiar });
      return;
    }
    abrirEncuadreDeLista(media, {
      item: { title: emisora.nombre || '', subtitulo: texto('radio.logoEnTarjeta') },
      alBlob: async (blob) => {
        URL.revokeObjectURL(media.url);
        await subirYavisar(emisora, blob, { alCambiar });
      },
      alCancelar: () => {
        URL.revokeObjectURL(media.url);
        devolverFoco(emisora);
      },
    });
  });
  entrada.click();
}

async function subirYavisar(emisora, fichero, { alCambiar } = {}) {
  try {
    await radioApi.subirLogo(emisora.id, fichero);
    await alCambiar?.();
    toast(texto('radio.logoCambiado'));
  } catch (err) {
    toast(err.message, { error: true });
  } finally {
    devolverFoco(emisora);
  }
}

// -------------------------------------------------------------- automático

/* Vuelve al logo automático (DELETE), con su aviso propio. */
export async function volverLogoAutomatico(emisora, { alCambiar } = {}) {
  try {
    await radioApi.quitarLogo(emisora.id);
    await alCambiar?.();
    toast(texto('radio.logoVueltoAutomatico'));
  } catch (err) {
    toast(err.message, { error: true });
  } finally {
    devolverFoco(emisora);
  }
}

// ------------------------------------------------------------------ buscar

function htmlDialogo(emisora) {
  const url = urlLogo(emisora);
  const actual = url
    ? `<img class="radio-logo" src="${esc(url)}" alt="${esc(texto('radio.logoActualAlt'))}">`
    : monogramaHtml(emisora.nombre || '');
  const sinLogo = url ? '' : ` · ${esc(texto('radio.logoSin'))}`;
  return `<h3>${esc(texto('radio.logoBuscarTitulo', { nombre: emisora.nombre || '' }))}</h3>
    <div class="ed-error" role="alert" hidden></div>
    <div class="ed-car-par">
      <figure class="ed-car"><div class="ed-car-img">${actual}</div>
        <figcaption>${esc(texto('radio.logoAhora'))}${sinLogo}</figcaption></figure>
      <span class="ed-car-flecha" aria-hidden="true">→</span>
      <figure class="ed-car nueva"></figure>
    </div>
    <div class="ed-car-internet" data-logo-panel></div>
    <div class="modal-actions">
      <button class="btn" type="button" data-logo-accion="cancelar">${esc(texto('ui.cancelar'))}</button>
      <button class="btn primary" type="button" data-logo-accion="usar" disabled>${esc(texto('radio.logoUsar'))}</button>
    </div>`;
}

function htmlNueva(candidata) {
  if (!candidata) {
    return `<div class="ed-car-img ed-car-hueco">${I.imagen}<span>${esc(texto('radio.logoElige'))}</span></div>
      <figcaption>${esc(texto('radio.logoNuevo'))}</figcaption>`;
  }
  return `<div class="ed-car-img"><img src="${esc(candidata.miniatura)}" alt="${esc(texto('radio.logoNuevoAlt'))}"></div>
    <figcaption>${esc(texto('radio.logoNuevo'))} <span class="num ed-car-dim">${esc(medidaCandidata(candidata))}</span></figcaption>`;
}

/* Abre «Logo de {nombre}»: el logo de ahora y el nuevo lado a lado, la rejilla
 * de candidatas debajo y «Cancelar» / «Usar logo». La búsqueda sale al abrir. */
export function buscarLogoInternet(emisora, { alCambiar } = {}) {
  if (document.querySelector('.modal.radio-logo-dlg')) return;
  const estado = { resultado: { estado: 'cargando' }, busqueda: '', elegida: null, ocupado: false };
  openModal(htmlDialogo(emisora), {
    onOpen(modal, close) {
      modal.classList.add('ed-caratula-dlg', 'radio-logo-dlg');
      const panel = modal.querySelector('[data-logo-panel]');
      const error = modal.querySelector('.ed-error');
      const usar = modal.querySelector('[data-logo-accion="usar"]');
      const cancelar = modal.querySelector('[data-logo-accion="cancelar"]');

      const cerrar = () => {
        close();
        devolverFoco(emisora);
      };

      const pintarNueva = () => {
        const figura = modal.querySelector('.ed-car.nueva');
        if (figura) figura.innerHTML = htmlNueva(estado.elegida);
      };

      const pintarPanel = () => {
        panel.innerHTML = htmlPanelCaratulas(estado.resultado, estado.elegida, CLAVES_LOGO);
        for (const imagen of panel.querySelectorAll('.car-op img')) {
          imagen.addEventListener('error', () => {
            imagen.closest('li')?.remove();
            /* Si no queda ninguna, no es una lista con huecos: es un vacío. */
            if (!panel.querySelector('.car-op')) {
              estado.resultado = { estado: 'vacio' };
              estado.elegida = null;
              error.hidden = true;
              pintarNueva();
              pintarPanel();
            }
          });
        }
        if (estado.ocupado) {
          for (const opcion of panel.querySelectorAll('.car-op')) opcion.disabled = true;
        }
        usar.disabled = estado.ocupado || !estado.elegida;
      };

      const buscar = async () => {
        estado.resultado = { estado: 'cargando' };
        estado.busqueda = '';
        estado.elegida = null;
        error.hidden = true;
        pintarNueva();
        pintarPanel();
        try {
          const respuesta = await radioApi.candidatasLogo(emisora.id);
          const lista = (respuesta && respuesta.candidatas) || [];
          estado.busqueda = (respuesta && respuesta.busqueda) || '';
          estado.resultado = lista.length
            ? { estado: 'listo', lista, avisos: (respuesta && respuesta.avisos) || [] }
            : { estado: 'vacio' };
        } catch (err) {
          estado.resultado = { estado: 'error', error: err.message };
        }
        if (!modal.isConnected) return;
        pintarPanel();
        if (estado.resultado.estado === 'listo' && document.activeElement === cancelar) {
          const primera = panel.querySelector('.car-op');
          if (primera) primera.focus();
        }
      };

      const elegir = (indice) => {
        if (estado.ocupado || !estado.resultado.lista) return;
        const candidata = estado.resultado.lista[indice];
        if (!candidata) return;
        /* Volver a pulsar la elegida no la suelta: sigue marcada. */
        if (!mismaCandidata(estado.elegida, candidata)) estado.elegida = candidata;
        error.hidden = true;
        pintarNueva();
        pintarPanel();
      };

      const aplicar = async () => {
        if (!estado.elegida || estado.ocupado) return;
        estado.ocupado = true;
        error.hidden = true;
        cancelar.disabled = true;
        usar.disabled = true;
        usar.innerHTML = `<span class="spinner"></span>${esc(texto('radio.guardando'))}`;
        pintarPanel();
        try {
          await radioApi.logoDesdeCandidata(emisora.id, estado.busqueda, estado.elegida.n);
        } catch (err) {
          estado.ocupado = false;
          if (!modal.isConnected) {
            toast(err.message, { error: true });
            return;
          }
          cancelar.disabled = false;
          usar.textContent = texto('radio.logoUsar');
          if (err.status === 404) {
            estado.resultado = { estado: 'error', error: err.message };
            estado.busqueda = '';
            estado.elegida = null;
            pintarNueva();
            pintarPanel();
            const reintentar = panel.querySelector('[data-car-reintentar]');
            if (reintentar) reintentar.focus();
            return;
          }
          pintarPanel();
          error.innerHTML = `${I.x}<div>${esc(err.message)}</div>`;
          error.hidden = false;
          return;
        }
        /* Esc puede haberlo cerrado mientras la petición volaba: se aplica
         * igual y su toast sale; solo se devuelve el foco si seguía abierto. */
        const abierto = modal.isConnected;
        if (abierto) close();
        await alCambiar?.();
        if (abierto) devolverFoco(emisora);
        toast(texto('radio.logoCambiado'));
      };

      panel.addEventListener('click', (e) => {
        if (e.target.closest('[data-car-reintentar]')) { buscar(); return; }
        const opcion = e.target.closest('[data-car-idx]');
        if (opcion && !opcion.disabled) elegir(Number(opcion.dataset.carIdx));
      });
      cancelar.addEventListener('click', cerrar);
      usar.addEventListener('click', aplicar);

      buscar();
    },
    onCancel() {
      devolverFoco(emisora);
    },
  });
}
