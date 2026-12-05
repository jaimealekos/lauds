// Soulseek: la carpeta entera de una fuente, desplegable. Las piezas que
// comparten la pestaña Buscar (soulseek-lite.js) y las otras fuentes de la
// ficha de un disco (soulseek-ficha-html.js): la lista de ficheros con su
// columna de progreso por fichero (T67), el botón de bajar una pista sola y el
// contenido de la fila (cargando, los ficheros o el aviso con «Reintentar»).
// El progreso se pasa ya resuelto (`trabajos`) y el refresco de celdas solo
// toca el DOM que se le da; la petición de la carpeta al par y la bajada de una
// pista (con su POST y su aviso) también viven aquí para no copiarlas.

import { texto } from './idiomas.js';
import { esc, fmtSize } from './fmt.js';
import { I } from './icons.js';
import { soulseekApi } from './soulseek-api.js';
import { refrescarSoulseek } from './soulseek-estado.js';
import { toast } from './ui.js';
import { bajadaFicheroBloqueada, calidadDeFichero, marcarFicheros, progresoFichero } from './soulseek-utiles.js';

/* Claves (usuario + ruta) de las pistas con un POST suelto en vuelo (T74). Vive
 * en el módulo, no en el nodo: si un repintado rehace la lista justo tras el
 * clic, el botón nuevo tiene que salir ocupado igual y no aceptar otro POST. */
const pistasEnVuelo = new Set();

const clavePista = (usuario, ruta) => `${usuario}\n${ruta}`;

/* El usuario dueño de la lista de un botón, leído de su `data-usuario`. */
function usuarioDeBoton(boton) {
  const ul = boton.closest && boton.closest('.sk-lite-ficheros[data-usuario]');
  return ul ? ul.dataset.usuario : '';
}

/* La celda de progreso de un fichero de una carpeta desplegada (T67): el
 * porcentaje, el check o el puesto según los trabajos. Vacía si ese fichero no
 * está en ninguno. */
export function htmlProg(usuario, ruta, trabajos) {
  const p = progresoFichero(usuario, ruta, trabajos);
  const clase = `sk-lite-prog num${p && p.clase ? ` ${p.clase}` : ''}`;
  const attrs = p && p.title ? ` title="${esc(p.title)}" aria-label="${esc(p.title)}"` : '';
  return `<span class="${clase}"${attrs}>${p ? p.html : ''}</span>`;
}

/* La lista de ficheros de una carpeta (T49): las que casaron con la búsqueda
 * van resaltadas (`casada`, color pleno y nombre en negrita) y el resto más
 * apagadas, todas con su botón de bajar la pista sola. Antes del tamaño va la
 * columna de progreso (T67). El `data-usuario` deja a `refrescarProgreso` saber
 * de quién es cada lista sin volver a pedirlo. */
export function htmlFilasFicheros(lista, usuario, trabajos) {
  const filas = (lista || [])
    .map((f) => {
      const enVuelo = pistasEnVuelo.has(clavePista(usuario, f.ruta));
      const motivo = bajadaFicheroBloqueada(progresoFichero(usuario, f.ruta, trabajos));
      const etiqueta = esc(texto(motivo || 'soulseek.lite.bajarPista', { nombre: f.nombre }));
      const bloqueado = enVuelo ? ' aria-busy="true" aria-disabled="true"' : motivo ? ' aria-disabled="true"' : '';
      return `<li class="${f.casada ? '' : 'no-casa'}">
      <span title="${esc(f.ruta)}">${esc(f.nombre)}</span>
      ${htmlProg(usuario, f.ruta, trabajos)}
      <span class="num">${esc(fmtSize(f.tamano))}</span>
      <span class="num">${esc(calidadDeFichero(f))}</span>
      <button class="icono-btn sk-lite-bajar-uno" type="button" data-sk="lite-bajar-uno" data-ruta="${esc(f.ruta)}" data-tamano="${Number(f.tamano) >= 0 ? f.tamano : -1}"${bloqueado} aria-label="${etiqueta}" title="${etiqueta}">${I.descargar}</button>
    </li>`;
    })
    .join('');
  return `<ul class="sk-ficheros sk-lite-ficheros" data-usuario="${esc(usuario)}">${filas}</ul>`;
}

/* El contenido de una fuente desplegada: cargando, la carpeta entera con sus
 * casadas marcadas, o —si falló— las casadas de siempre y un aviso con
 * «Reintentar». `estado` es {cargando} | {ficheros} | {error}; `casadas` los
 * ficheros de la fuente. */
export function htmlContenido(estado, { usuario, casadas = [], trabajos = [] } = {}) {
  if (!estado || estado.cargando) {
    return `<p class="sk-lite-cargando"><span class="spinner" aria-hidden="true"></span>${esc(texto('soulseek.lite.carpetaCargando'))}</p>`;
  }
  if (estado.error) {
    // Al fallar no se compara la lista consigo misma: las que casaron con la
    // búsqueda se marcan todas con `casada:true` y el aviso lleva el mensaje
    // del servidor (504 «no responde» o 502 «inalcanzable»), ya traducido.
    const marcadas = (casadas || []).map((f) => ({ ...f, casada: true }));
    const aviso = estado.error || texto('soulseek.lite.carpetaError', { usuario });
    return htmlFilasFicheros(marcadas, usuario, trabajos)
      + `<div class="sk-lite-carpeta-error">${I.x}<span>${esc(aviso)}</span><button class="btn sk-lite-reintentar" type="button" data-sk="lite-reintentar">${esc(texto('soulseek.lite.reintentar'))}</button></div>`;
  }
  return htmlFilasFicheros(marcarFicheros(estado.ficheros, casadas), usuario, trabajos);
}

/* Pide al par la carpeta entera de una fuente y guarda el resultado en
 * `contenidos` (Map id → estado). Repinta con `repintar(id)` mientras carga y
 * al terminar; `vivo()` dice si la vista que pidió sigue abierta. `origen` solo
 * distingue el aviso de consola (T68). */
export async function cargarCarpeta(id, { usuario, ruta, contenidos, repintar, vivo, origen }) {
  contenidos.set(id, { cargando: true });
  repintar(id);
  let estado;
  try {
    const datos = await soulseekApi.carpeta(usuario, ruta);
    estado = { ficheros: (datos && datos.ficheros) || [] };
  } catch (error) {
    console.warn(`soulseek-carpeta: could not load the folder contents (${origen})`, error);
    estado = { error: error.message };
  }
  contenidos.set(id, estado);
  if (vivo()) repintar(id);
}

/* Baja una sola pista de la carpeta de una fuente (T49/T68): POST de trabajo
 * suelto con el fichero. La clave usuario+ruta queda en `pistasEnVuelo` hasta
 * que el POST acaba, para que ni un repintado ni un segundo clic manden otro.
 * `origen` solo distingue el aviso de consola. */
export async function bajarPistaSuelta(marca, busquedaId, fuenteId, origen) {
  const ruta = marca.dataset.ruta;
  const usuario = usuarioDeBoton(marca);
  const clave = clavePista(usuario, ruta);
  if (!ruta || busquedaId == null || pistasEnVuelo.has(clave)
      || marca.getAttribute('aria-disabled') === 'true') return;
  pistasEnVuelo.add(clave);
  marca.setAttribute('aria-busy', 'true');
  marca.setAttribute('aria-disabled', 'true');
  const nombre = ruta.split(/[\\/]/).pop();
  const tamano = Number(marca.dataset.tamano);
  let hecho = false;
  try {
    await soulseekApi.crearTrabajo({
      busqueda: busquedaId, fuente: fuenteId, suelto: true, fichero: ruta, tamano: tamano > 0 ? tamano : -1,
    });
    hecho = true;
    toast(texto('soulseek.lite.pistaAnadida', { nombre }));
    refrescarSoulseek();
  } catch (error) {
    console.warn(`soulseek-carpeta: could not queue the track (${origen})`, error);
    toast(error.message, { error: true });
  } finally {
    pistasEnVuelo.delete(clave);
  }
  // Un repintado pudo cambiar el nodo: refresca el botón que haya ahora. Al
  // acabar bien se deja marcado (el trabajo ya existe) y el sondeo lo remata.
  const boton = botonDePista(marca, usuario, ruta) || marca;
  if (boton.isConnected) {
    boton.removeAttribute('aria-busy');
    if (!hecho) boton.removeAttribute('aria-disabled');
  }
}

/* El botón que haya ahora en el DOM para una pista (pudo repintarse), o null. */
function botonDePista(marca, usuario, ruta) {
  const doc = marca.ownerDocument;
  if (!doc) return null;
  for (const b of doc.querySelectorAll('.sk-lite-bajar-uno')) {
    if (b.dataset.ruta === ruta && usuarioDeBoton(b) === usuario) return b;
  }
  return null;
}

/* Aplica a un botón de bajar una pista el estado que le toca (T74): bloqueado
 * con el motivo si el fichero ya está pedido o bajado, activo si no. Solo
 * escribe lo que cambia y no toca una pista con un POST suelto en vuelo. Sin
 * `disabled` (que sacaría el foco): el bloqueo va solo en aria-disabled. */
function refrescarBotonBajada(boton, progreso, enVuelo) {
  if (enVuelo) return;
  const motivo = bajadaFicheroBloqueada(progreso);
  const bloqueado = motivo !== null;
  const nombre = String(boton.dataset.ruta || '').split(/[\\/]/).pop();
  const etiqueta = texto(motivo || 'soulseek.lite.bajarPista', { nombre });
  if (bloqueado) {
    if (boton.getAttribute('aria-disabled') !== 'true') boton.setAttribute('aria-disabled', 'true');
  } else if (boton.getAttribute('aria-disabled') !== null) {
    boton.removeAttribute('aria-disabled');
  }
  if (boton.title !== etiqueta) boton.title = etiqueta;
  if (boton.getAttribute('aria-label') !== etiqueta) boton.setAttribute('aria-label', etiqueta);
}

/* Refresca las celdas .sk-lite-prog de las carpetas desplegadas de `ambito`
 * (T67), en cada sondeo: ni repinta la fila ni toca el scroll ni el foco, y
 * solo escribe en la celda si su clase o su contenido cambian. La identidad
 * del usuario va en el `data-usuario` de cada lista. */
export function refrescarProgreso(ambito, trabajos) {
  for (const ul of ambito.querySelectorAll('.sk-lite-ficheros[data-usuario]')) {
    const usuario = ul.dataset.usuario;
    for (const li of ul.querySelectorAll('li')) {
      const boton = li.querySelector('.sk-lite-bajar-uno');
      const celda = li.querySelector('.sk-lite-prog');
      if (!boton || !celda) continue;
      const p = progresoFichero(usuario, boton.dataset.ruta, trabajos);
      const clase = `sk-lite-prog num${p && p.clase ? ` ${p.clase}` : ''}`;
      const html = p ? p.html : '';
      const title = (p && p.title) || '';
      if (celda.className !== clase) celda.className = clase;
      if (celda.innerHTML !== html) celda.innerHTML = html;
      if (celda.title !== title) celda.title = title;
      if (title) {
        if (celda.getAttribute('aria-label') !== title) celda.setAttribute('aria-label', title);
      } else if (celda.getAttribute('aria-label') !== null) {
        celda.removeAttribute('aria-label');
      }
      refrescarBotonBajada(boton, p, pistasEnVuelo.has(clavePista(usuario, boton.dataset.ruta)));
    }
  }
}
