/* Cambiar la carátula de una playlist soltando una imagen encima de su vista
 * (tarea 43), sin pasar por el editor.
 *
 * La pregunta que decide si la vista reacciona —¿este arrastre trae una
 * imagen?— es PURA y se prueba sin navegador. El cambio de la carátula recorre
 * el MISMO camino que el editor: se decodifica el fichero, si es cuadrado se
 * sube tal cual y si no se abre el paso «Encuadre» (encuadre.js), y al final se
 * sube por la ruta de siempre y se refresca la carátula en cabecera y carril
 * (tarea 30). Las piezas compartidas con editor.js viven aquí: así el arrastre
 * de pistas de dentro de la lista no entra, porque no trae `Files`.
 */

import { uploadPoster, api } from './api.js';
import { openModal, toast } from './ui.js';
import { texto } from './idiomas.js';
import * as R from './recorte.js';
import { montarEncuadre } from './encuadre.js';
import { versionCaratula } from './playlists.js';

/* ¿El arrastre trae ficheros? Es lo que separa un fichero del escritorio de un
 * arrastre de pistas o de un enlace, que no pasan por aquí. */
export function esArrastreDeFicheros(types) {
  return Array.from(types || []).includes('Files');
}

/* ¿El primer fichero del arrastre es una imagen? Un tipo vacío (algunos
 * navegadores no lo dicen hasta soltar) cuenta como posible imagen y se decide
 * al soltar; un tipo de no-imagen, no. Sin items todavía, no se descarta: es un
 * arrastre de ficheros y se sabrá al soltar. */
export function esImagenArrastrada(items) {
  const it = (items || [])[0];
  if (!it) return true;
  if (it.kind && it.kind !== 'file') return false;
  return !it.type || it.type.startsWith('image/');
}

/* La pregunta de la vista: ¿esto es un arrastre de imagen? */
export function esArrastreDeImagen(types, items) {
  return esArrastreDeFicheros(types) && esImagenArrastrada(items);
}

/* Decodifica un fichero de imagen y devuelve sus medidas y su URL de objeto
 * —que quien llama revoca—. Lanza si no es una imagen legible. */
export async function decodificarImagen(fichero) {
  const url = URL.createObjectURL(fichero);
  const imagen = new Image();
  imagen.src = url;
  try {
    await imagen.decode();
  } catch (err) {
    URL.revokeObjectURL(url);
    throw err;
  }
  const w = imagen.naturalWidth;
  const h = imagen.naturalHeight;
  if (!w || !h) { URL.revokeObjectURL(url); throw new Error('medidas'); }
  const png = /image\/png/i.test(fichero.type) || /\.png$/i.test(fichero.name || '');
  return { imagen, url, png, w, h };
}

/* Sube la carátula de una lista, con la URL local latiendo en cabecera y carril
 * hasta que el servidor contesta, y al terminar vuelve a pedir la lista para
 * coger su `thumb` y su versión nuevos (tarea 30). Compartida con el editor. */
export async function subirCaratulaLista(item, fichero, { tipo, section, alCambiar }) {
  const url = URL.createObjectURL(fichero);
  item.subiendo = url;
  alCambiar && alCambiar();
  try {
    await uploadPoster(item.key, fichero, tipo);
    await refrescarCaratulaLista(item, tipo, section);
  } finally {
    /* También si la subida falla: la cabecera no puede quedarse con la URL ya
     * revocada (imagen rota y latiendo). */
    item.subiendo = null;
    URL.revokeObjectURL(url);
    alCambiar && alCambiar();
  }
}

/* Tras subir la carátula, Plex ya devuelve otra: se vuelve a pedir la lista y
 * se copian su `thumb` y su `updatedAt`, que es la versión persistente de la
 * URL (tarea 30). Que falle el repaso no puede tumbar una subida que ya ha ido
 * bien: es best-effort. */
async function refrescarCaratulaLista(item, tipo, section) {
  try {
    const lista = tipo === 'playlist'
      ? (await api.playlists()).playlists
      : (await api.collections(section)).collections;
    const fresco = (lista || []).find((x) => x.key === item.key);
    if (!fresco) return;
    item.thumb = fresco.thumb;
    item.updatedAt = fresco.updatedAt;
    item.artV = versionCaratula(fresco);
  } catch (err) {
    console.warn(`No se pudo refrescar la carátula de la lista: ${err.message}`);
  }
}

/* ¿Hay que pasar por «Encuadre» antes de subir? Solo si no es cuadrada. */
export function necesitaEncuadre(w, h) {
  return !R.esCuadrada(w, h);
}

/* Un fichero soltado sobre la vista de una playlist: lo decodifica y, si es
 * cuadrado, lo sube; si no, abre el paso «Encuadre» en un diálogo propio. */
export async function cambiarCaratulaDeLista(fichero, { tipo = 'playlist', item, section, alCambiar }) {
  if (!item) return;
  let media;
  try {
    media = await decodificarImagen(fichero);
  } catch (err) {
    toast(texto('editor.soloImagenes'), { error: true });
    return;
  }
  if (!necesitaEncuadre(media.w, media.h)) {
    URL.revokeObjectURL(media.url);
    await subirYavisar(item, fichero, { tipo, section, alCambiar });
    return;
  }
  abrirEncuadreDeLista(media, {
    item,
    alBlob: async (blob) => {
      URL.revokeObjectURL(media.url);
      await subirYavisar(item, blob, { tipo, section, alCambiar });
    },
    alCancelar: () => URL.revokeObjectURL(media.url),
  });
}

/* Sube y avisa; un fallo de subida no puede quedar en silencio. */
async function subirYavisar(item, fichero, opciones) {
  try {
    await subirCaratulaLista(item, fichero, opciones);
    toast(texto('editor.avisoCaratula'));
  } catch (err) {
    toast(texto('editor.errorSubir', { error: err.message }), { error: true, ms: 8000 });
  }
}

/* Recodifica una imagen cuadrada a JPEG (o PNG si era PNG), sin abrir el paso
 * «Encuadre»: para los formatos que el servidor no acepta (T65). */
export function recodificarCuadrada(media) {
  return R.recortar(media.imagen, R.encuadreInicial(media.w, media.h), { png: media.png });
}

/* El paso «Encuadre» como diálogo suelto (no dentro del editor), para una
 * imagen no cuadrada soltada en la vista. Lo comparten las listas (tarea 43) y
 * la portada propia de Procesar (T65). */
export function abrirEncuadreDeLista(media, { item, alBlob, alCancelar }) {
  let enc = null;
  openModal('<div class="editor-paso-recorte"></div>', {
    onOpen(modal, close) {
      modal.classList.add('editor-paso-recorte');
      const contenedor = modal.firstElementChild;
      const cerrar = () => { enc && enc.cerrar(); close(); };
      enc = montarEncuadre(contenedor, {
        media, item,
        alUsar: (blob) => { cerrar(); alBlob(blob); },
        alSalir: () => { cerrar(); alCancelar(); },
      });
      /* El foco del cuadro, por delante del que `openModal` pone en el primer
       * botón a los 30 ms. */
      setTimeout(() => {
        const cuadro = contenedor.querySelector('.recorte-cuadro');
        if (cuadro) cuadro.focus();
      }, 60);
    },
    onCancel: () => { if (enc) enc.cerrar(); alCancelar(); },
  });
}
