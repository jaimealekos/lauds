/* Editar una playlist o una colección: el nombre y la carátula.
 *
 * Es UNA pantalla para las dos cosas, con el tipo como parámetro, y no dos
 * gemelas. Lo que cambia entre una y otra es de dónde salen los datos y a qué
 * ruta van; lo que se ve y lo que se hace es idéntico, y dos copias de esto se
 * habrían separado a la tercera vez que alguien tocara una sola.
 *
 * De aquí cuelga también ELIMINARLA, que en las playlists vivía antes en el
 * desplegable de puntos suspensivos. Es donde se busca —dentro de «editar
 * esto»— y, sobre todo, es donde no se pulsa sin querer: en la fila de acciones
 * habría quedado un botón destructivo a un clic, al lado de los de uso diario.
 *
 * El botón sale si quien abre esto sabe borrar, no según el tipo: preguntarle
 * al tipo obligaría a tocar aquí cada vez que algo nuevo se pueda o no borrar,
 * y quien llama ya lo sabe.
 *
 * LAS DOS COSAS QUE PREGUNTAN, y preguntan porque NO SE PUEDEN DESHACER:
 * sustituir la carátula —Plex no guarda la anterior, así que no hay a dónde
 * volver— y eliminar la playlist —recrearla no devuelve la misma—. Todo lo
 * demás de la aplicación se deshace con Ctrl+Z y por eso no pregunta. Ver
 * `deshacer.js`: la regla es que si algo pregunta es porque no hay vuelta atrás,
 * y solo se sostiene si no se le van metiendo excepciones.
 *
 * El nombre sí se deshace, y por eso no pregunta.
 */

import { api } from './api.js';
import { openModal, confirmModal, toast } from './ui.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { apuntar } from './deshacer.js';
import { texto } from './idiomas.js';
import { urlCaratulaLista } from './playlists.js';
import * as R from './recorte.js';
import { montarEncuadre } from './encuadre.js';
import {
  decodificarImagen, esArrastreDeFicheros, esImagenArrastrada, subirCaratulaLista,
} from './caratula-lista.js';

/* El aviso de error de la carátula se queda puesto este rato antes de volver a
 * la imagen. */
const ERROR_CARATULA_MS = 2400;

/* `item` es la playlist o la colección tal y como vive en `state`; `alCambiar`
 * se llama cuando algo ha cambiado de verdad, para que quien abrió esto
 * repinte lo suyo; `alBorrar` lo pasa quien sepa borrar eso, y su presencia es
 * lo que pone el botón de eliminar. */
export function abrirEditor({ tipo, item, section, alCambiar, alBorrar, apuntes }) {
  const esPlaylist = tipo === 'playlist';
  const rotulo = texto(esPlaylist ? 'editor.tipoPlaylist' : 'editor.tipoColeccion');
  const arte = urlCaratulaLista(item, 240, 240);
  const verApuntes = !!(apuntes && apuntes.activo);

  const ed = {
    tipo, item, section, alCambiar, apuntes, esPlaylist, rotulo,
    arteUrl: arte,
    urls: new Set(),
    paso: 'datos',
    ficheroNuevo: null,
    encuadreActual: null,
    ultimaImagen: null,
    encuadre: null,
    timerError: 0,
  };

  const cerrar = (close) => { limpiar(ed); close(); };

  openModal(`
    <h3 class="editor-t">${texto('editor.titulo', { tipo: rotulo })}</h3>
    <div class="editor-paso-datos">
      <div class="editor">
        <button type="button" class="editor-arte" aria-label="${texto('editor.caratulaAria')}">
          ${arte ? `<img src="${arte}" alt="">` : `<span class="editor-arte-vacia">${I.imagen}</span>`}
          <span class="editor-arte-velo">${I.subir}<span>${texto('editor.cambiarCaratula')}</span></span>
        </button>
        <div class="editor-campos">
          <div class="field">
            <label>${texto('editor.nombre')}</label>
            <input type="text" class="editor-nombre" value="${esc(item.title)}">
          </div>
          ${verApuntes ? `<label class="casilla editor-apunte"><input type="checkbox" class="editor-apunte-caja"${apuntes.marcada ? ' checked' : ''}><span class="casilla-caja" aria-hidden="true"></span><span class="casilla-txt">${texto('apuntesPl.casilla')}</span></label>` : ''}
          <p class="editor-pista">${texto('editor.pistaSoltar')}</p>
          <p class="editor-pie">${texto('editor.caratulaNoRecuperable')}</p>
        </div>
      </div>
      <span class="vh editor-anuncio" aria-live="polite"></span>
      <button type="button" class="editor-reencuadrar" data-act="reencuadrar" hidden>${texto('editor.recorte.reencuadrar')}</button>
    </div>
    <div class="editor-paso-recorte" hidden></div>
    <input type="file" class="editor-fichero" accept="image/*" hidden>
    <div class="modal-actions editor-acciones-datos">
      ${alBorrar ? `<button class="btn danger" data-act="borrar" style="margin-right:auto">${texto('editor.eliminar', { tipo: rotulo })}</button>` : ''}
      <button class="btn" data-act="cancel">${texto('ui.cancelar')}</button>
      <button class="btn primary" data-act="ok">${texto('ui.guardar')}</button>
    </div>
  `, {
    onOpen(modal, close) {
      ed.modal = modal;
      ed.$arte = modal.querySelector('.editor-arte');
      ed.$fichero = modal.querySelector('.editor-fichero');
      ed.$nombre = modal.querySelector('.editor-nombre');
      ed.$h3 = modal.querySelector('.editor-t');
      ed.$anuncio = modal.querySelector('.editor-anuncio');
      ed.$datos = modal.querySelector('.editor-paso-datos');
      ed.$recorte = modal.querySelector('.editor-paso-recorte');
      ed.$accionesDatos = modal.querySelector('.editor-acciones-datos');
      ed.$reencuadrar = modal.querySelector('.editor-reencuadrar');
      ed.$casilla = modal.querySelector('.editor-apunte-caja');

      /* Con el editor abierto, el documento entero traga el arrastre: una
       * imagen soltada fuera del diálogo, si no, la abre el navegador (y
       * WebView2) y se pierde la página. */
      ed.onDocDrag = (e) => e.preventDefault();
      ed.onDocDrop = (e) => e.preventDefault();
      document.addEventListener('dragover', ed.onDocDrag);
      document.addEventListener('drop', ed.onDocDrop);

      ed.$arte.addEventListener('click', () => ed.$fichero.click());
      ed.$fichero.addEventListener('change', () => {
        const f = ed.$fichero.files && ed.$fichero.files[0];
        ed.$fichero.value = '';
        if (f) elegirFichero(ed, f);
      });
      ed.$reencuadrar.addEventListener('click', () => {
        if (ed.ultimaImagen) abrirRecorte(ed, ed.ultimaImagen, ed.encuadreActual);
      });

      modal.addEventListener('dragenter', (e) => alArrastrarEntrar(ed, e));
      modal.addEventListener('dragover', (e) => alArrastrarSobre(ed, e));
      modal.addEventListener('dragleave', (e) => alSalirArrastre(ed, e));
      modal.addEventListener('drop', (e) => alSoltar(ed, e));

      modal.querySelector('[data-act=cancel]').addEventListener('click', () => cerrar(close));

      const borrar = modal.querySelector('[data-act=borrar]');
      if (borrar) borrar.addEventListener('click', async () => {
        cerrar(close);
        alBorrar && alBorrar();
      });

      modal.querySelector('[data-act=ok]').addEventListener('click', () => guardar(ed, cerrar, close));
    },
    onCancel: () => limpiar(ed),
  });
}

/* Las URL de objeto que se crean mientras el diálogo vive, para revocarlas al
 * cerrar (y que una foto de 20 MB no se quede colgada en memoria). */
function crearUrl(ed, blob) {
  const url = URL.createObjectURL(blob);
  ed.urls.add(url);
  return url;
}

function limpiar(ed) {
  if (ed.encuadre) { ed.encuadre.cerrar(); ed.encuadre = null; }
  document.removeEventListener('dragover', ed.onDocDrag);
  document.removeEventListener('drop', ed.onDocDrop);
  for (const u of ed.urls) URL.revokeObjectURL(u);
  ed.urls.clear();
}

/* El contenido de la carátula en reposo: su imagen (o el hueco) y el velo con
 * «Cambiar carátula», que el CSS enseña al pasar por encima o al enfocar. */
function pintarArte(ed) {
  ed.$arte.innerHTML = `${ed.arteUrl ? `<img src="${ed.arteUrl}" alt="">` : `<span class="editor-arte-vacia">${I.imagen}</span>`}<span class="editor-arte-velo">${I.subir}<span>${texto('editor.cambiarCaratula')}</span></span>`;
  ed.$arte.setAttribute('aria-busy', 'false');
}

function ponerVelo(ed, icono, mensaje) {
  const velo = ed.$arte.querySelector('.editor-arte-velo');
  if (velo) velo.innerHTML = `${I[icono]}<span>${mensaje}</span>`;
}

function anunciar(ed, mensaje) {
  if (ed.$anuncio) ed.$anuncio.textContent = mensaje;
}

/* Entre soltar y tener la imagen decodificada: el velo con el giro. */
function estadoLeyendo(ed) {
  ed.$arte.classList.add('leyendo');
  ed.$arte.setAttribute('aria-busy', 'true');
  const velo = ed.$arte.querySelector('.editor-arte-velo');
  if (velo) velo.innerHTML = `<span class="giro"></span><span></span>`;
}

/* Un fichero que no es imagen o no se puede leer: la sacudida y el aviso. */
function estadoError(ed, aviso) {
  ed.$arte.classList.remove('leyendo');
  ed.$arte.setAttribute('aria-busy', 'false');
  ed.$arte.classList.add('error');
  ponerVelo(ed, 'x', texto('editor.noImagen'));
  clearTimeout(ed.timerError);
  ed.timerError = setTimeout(() => {
    ed.$arte.classList.remove('error');
    pintarArte(ed);
  }, ERROR_CARATULA_MS);
  anunciar(ed, aviso);
  toast(aviso, { error: true });
}

/* Un fichero elegido o soltado. Se decodifica antes de nada para saber sus
 * medidas: si es cuadrada se usa tal cual; si no, se pasa al paso «Encuadre». */
async function elegirFichero(ed, f) {
  /* El fichero puede llegar de una traída de web que tardó: si el editor ya se
   * cerró, no se crea la URL de objeto, que nadie revocaría. */
  if (!ed.modal || !ed.modal.isConnected) return;
  if (!(f.type || '').startsWith('image/')) { estadoError(ed, texto('editor.soloImagenes')); return; }
  estadoLeyendo(ed);
  let media;
  try {
    media = await decodificarImagen(f);
  } catch (err) {
    estadoError(ed, texto('editor.soloImagenes'));
    return;
  }
  if (!ed.modal || !ed.modal.isConnected) { URL.revokeObjectURL(media.url); return; }
  ed.urls.add(media.url);
  ed.$arte.classList.remove('leyendo');
  ed.$arte.setAttribute('aria-busy', 'false');
  if (R.esCuadrada(media.w, media.h)) {
    ed.ficheroNuevo = f;
    ed.encuadreActual = null;
    ed.ultimaImagen = null;
    ed.arteUrl = media.url;
    ed.$reencuadrar.hidden = true;
    if (ed.paso === 'recorte') salirRecorte(ed);
    pintarArte(ed);
    ed.$arte.classList.add('cambiada');
    anunciar(ed, texto('editor.imagenElegida'));
    return;
  }
  abrirRecorte(ed, media, null);
}

/* La misma vía para una imagen de otra web: se trae como blob y sigue el camino
 * normal. Si el navegador no deja leerla (CORS), se avisa de que la guarde. */
async function traerDeWeb(ed, url) {
  estadoLeyendo(ed);
  try {
    const res = await fetch(url);
    if (!res.ok) throw new Error(String(res.status));
    const blob = await res.blob();
    if (!(blob.type || '').startsWith('image/')) throw new Error('tipo');
    ed.$arte.classList.remove('leyendo');
    await elegirFichero(ed, blob);
  } catch (err) {
    estadoError(ed, texto('editor.errorWeb'));
  }
}

// ------------------------------------------------------------------ soltar

function traeAlgo(e) {
  const dt = e.dataTransfer;
  if (!dt) return false;
  return esArrastreDeFicheros(dt.types) || Array.from(dt.types || []).includes('text/uri-list');
}

function esNoImagen(e) {
  const dt = e.dataTransfer;
  return !!(dt && esArrastreDeFicheros(dt.types) && !esImagenArrastrada(dt.items));
}

function alArrastrarEntrar(ed, e) {
  if (!traeAlgo(e)) return;
  e.preventDefault();
  const no = esNoImagen(e);
  const editor = ed.modal.querySelector('.editor');
  if (editor) { editor.classList.add('arrastrando'); editor.classList.toggle('no', no); }
  if (ed.paso === 'datos') ponerVelo(ed, no ? 'x' : 'subir', texto(no ? 'editor.noImagen' : 'editor.soltarAqui'));
}

function alArrastrarSobre(ed, e) {
  if (!traeAlgo(e)) return;
  e.preventDefault();
  const no = esNoImagen(e);
  if (e.dataTransfer) e.dataTransfer.dropEffect = no ? 'none' : 'copy';
  const encima = !!(e.target.closest && e.target.closest('.editor-arte'));
  ed.$arte.classList.toggle('encima', encima);
  if (ed.paso === 'datos') {
    const clave = no ? 'editor.noImagen' : (encima ? 'editor.soltarEncima' : 'editor.soltarAqui');
    ponerVelo(ed, no ? 'x' : 'subir', texto(clave));
  }
}

function alSalirArrastre(ed, e) {
  if (e.relatedTarget && ed.modal.contains(e.relatedTarget)) return;
  limpiarArrastre(ed);
}

function limpiarArrastre(ed) {
  const editor = ed.modal.querySelector('.editor');
  if (editor) editor.classList.remove('arrastrando', 'no');
  ed.$arte.classList.remove('encima');
  if (ed.paso === 'datos' && !ed.$arte.classList.contains('error') && !ed.$arte.classList.contains('leyendo')) pintarArte(ed);
}

function alSoltar(ed, e) {
  if (!traeAlgo(e)) return;
  e.preventDefault();
  limpiarArrastre(ed);
  const fichero = e.dataTransfer.files && e.dataTransfer.files[0];
  if (fichero) {
    if (!(fichero.type || '').startsWith('image/')) { estadoError(ed, texto('editor.soloImagenes')); return; }
    elegirFichero(ed, fichero);
    return;
  }
  const url = ((e.dataTransfer.getData && e.dataTransfer.getData('text/uri-list')) || '').split('\n')[0].trim();
  if (url) { traerDeWeb(ed, url); return; }
  estadoError(ed, texto('editor.soloImagenes'));
}

// ------------------------------------------------------------ paso «Encuadre»

/* Abre (o reabre, desde «Cambiar encuadre») el paso. El dibujo, los gestos y el
 * recorte los lleva `encuadre.js`, que comparte con la vista de la playlist
 * (tarea 43); aquí solo se cambia de paso y se recoge el resultado. `enc`, si se
 * pasa, es el último encuadre aceptado; sin él, el centrado inicial. */
function abrirRecorte(ed, media, enc) {
  if (ed.encuadre) ed.encuadre.cerrar();
  ed.paso = 'recorte';
  ed.ultimaImagen = media;
  ed.modal.classList.add('editor-paso-recorte');
  ed.$h3.hidden = true;
  ed.$datos.hidden = true;
  ed.$accionesDatos.hidden = true;
  ed.$recorte.hidden = false;
  ed.encuadre = montarEncuadre(ed.$recorte, {
    media, enc, item: ed.item,
    esApunte: !!(ed.apuntes && ed.apuntes.activo && ed.$casilla && ed.$casilla.checked),
    alUsar: (blob, encuadre, mediaUsada) => entregarRecorte(ed, blob, encuadre, mediaUsada),
    alSalir: () => salirRecorte(ed),
  });
}

function salirRecorte(ed) {
  if (ed.encuadre) { ed.encuadre.cerrar(); ed.encuadre = null; }
  ed.paso = 'datos';
  ed.modal.classList.remove('editor-paso-recorte');
  ed.$h3.hidden = false;
  ed.$datos.hidden = false;
  ed.$accionesDatos.hidden = false;
  ed.$recorte.hidden = true;
  ed.$recorte.innerHTML = '';
  setTimeout(() => {
    if (ed.modal && ed.modal.isConnected) (ed.$reencuadrar.hidden ? ed.$arte : ed.$reencuadrar).focus();
  }, 30);
}

/* El recorte ya aceptado, a la carátula del editor. El recorte puede haber
 * tardado: si el editor se cerró por el camino, no se crea la URL de objeto, que
 * ya nadie revocaría. */
function entregarRecorte(ed, blob, encuadre, media) {
  if (!ed.modal || !ed.modal.isConnected) return;
  const url = crearUrl(ed, blob);
  ed.ficheroNuevo = blob;
  ed.arteUrl = url;
  ed.encuadreActual = { ...encuadre };
  ed.ultimaImagen = { imagen: media.imagen, url: media.url, png: media.png, w: media.w, h: media.h };
  ed.$reencuadrar.hidden = false;
  salirRecorte(ed);
  pintarArte(ed);
  ed.$arte.classList.add('cambiada');
  anunciar(ed, texto('editor.imagenElegida'));
}

// ------------------------------------------------------------------ guardar

async function guardar(ed, cerrar, close) {
  const nombre = ed.$nombre.value.trim();
  const cambiaNombre = nombre && nombre !== ed.item.title;
  const marcaAntes = !!(ed.apuntes && ed.apuntes.marcada);
  const marcaNueva = !!(ed.apuntes && ed.apuntes.activo && ed.$casilla && ed.$casilla.checked);
  const cambiaMarca = !!ed.apuntes && marcaNueva !== marcaAntes;
  if (!cambiaNombre && !ed.ficheroNuevo && !cambiaMarca) { cerrar(close); return; }

  if (ed.ficheroNuevo) {
    const ok = await confirmModal({
      title: texto('editor.confirmarCaratulaTitulo'),
      message: texto('editor.confirmarCaratulaMensaje'),
      okLabel: texto('editor.confirmarCaratulaOk'),
    });
    /* Cancelar esto es volver al editor, no cerrarlo: si se limpiara aquí,
     * quedaría sin los escuchadores del documento de la tarea 31 y con la
     * imagen recién elegida revocada, con el diálogo todavía abierto. */
    if (!ok) return;
  }
  cerrar(close);

  const conArte = !!ed.ficheroNuevo;
  try {
    if (cambiaNombre) {
      const antes = ed.item.title;
      await renombrar(ed.tipo, ed.item, nombre, ed.section);
      apuntar(texto('editor.cambioDeNombre', { nombre }), () => renombrar(ed.tipo, ed.item, antes, ed.section).then(ed.alCambiar));
    }
    if (conArte) await subirCaratula(ed);
    /* Si guardar la marca falla, `marcarApunte` ya lo avisa y devuelve false:
     * no se registra un deshacer de algo que no ha pasado. */
    if (cambiaMarca && await ed.apuntes.guardar(marcaNueva)) {
      apuntar(texto(marcaNueva ? 'apuntesPl.deshacerMover' : 'apuntesPl.deshacerSacar', { nombre: ed.item.title }),
        () => ed.apuntes.guardar(marcaAntes).then(ed.alCambiar));
    }
    ed.alCambiar && ed.alCambiar();
    if (cambiaNombre || conArte) {
      toast(cambiaNombre && conArte ? texto('editor.avisoNombreYcaratula')
        : cambiaNombre ? texto('editor.avisoNombre') : texto('editor.avisoCaratula'));
    }
  } catch (err) {
    ed.ficheroNuevo = null;
    ed.alCambiar && ed.alCambiar();
    toast(texto('editor.errorSubir', { error: err.message }), { error: true, ms: 8000 });
  }
}

/* Sube la carátula por la ruta compartida con la vista de la playlist (tarea
 * 43): la enseña ya, latiendo en carril y cabecera, y al terminar pide la lista
 * para traer el `thumb` y la versión nuevos (tarea 30). */
async function subirCaratula(ed) {
  await subirCaratulaLista(ed.item, ed.ficheroNuevo, {
    tipo: ed.esPlaylist ? 'playlist' : 'collection',
    section: ed.section,
    alCambiar: ed.alCambiar,
  });
}

/* El nombre, por la ruta que toque. La colección necesita además su sección
 * —Plex edita los metadatos de una colección a través de la biblioteca a la que
 * pertenece, no de la colección misma— y la playlist no. */
async function renombrar(tipo, item, nombre, section) {
  if (tipo === 'playlist') await api.updatePlaylist(item.key, { title: nombre });
  else await api.updateCollection(item.key, { title: nombre, section });
  item.title = nombre;
}
