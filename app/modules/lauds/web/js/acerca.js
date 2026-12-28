/* Ventana «Acerca de»: la casete ilustrada de la marca y una ficha en forma de
 * carátula. El diseño (estructura, textos, movimiento y accesibilidad) está en
 * docs/modulos/acerca-grafico.md. Se abre desde el menú de usuario y desde la
 * vidriera del título, también en modo vídeo: sus estilos cuelgan de
 * `html.lauds-acerca`, que solo está puesta mientras la ventana está abierta. */

import { state } from './store.js';
import { texto } from './idiomas.js';
import { esc } from './fmt.js';
import { I } from './icons.js';
import { openModal, atraparFoco } from './ui.js';
import { ajustesAhora } from './config.js';
import { animarCasete } from './acerca-casete.js';
import { href, ir } from './direccion.js';

/* El enlace externo al repositorio, en su única constante. */
const URL_GITHUB = 'https://github.com/jaimealekos/lauds';

const RUTA_CASETE = '/lauds/img/acerca-casete.svg';

/* La ilustración en línea, memoizada por sesión: se pide una sola vez y se
 * guarda el texto. Si el fetch falla se deja el hueco vacío y se avisa por
 * consola; la ventana se abre igual, que la información está toda en texto. */
let caseteCache = null;
let casetePromesa = null;
function cargarCasete() {
  if (caseteCache !== null) return Promise.resolve(caseteCache);
  if (!casetePromesa) {
    casetePromesa = fetch(RUTA_CASETE)
      .then((r) => { if (!r.ok) throw new Error(`HTTP ${r.status}`); return r.text(); })
      .then((texto) => (caseteCache = texto))
      .catch((err) => {
        console.error('Acerca de: no se pudo cargar la ilustración', err);
        caseteCache = '';
        return '';
      });
  }
  return casetePromesa;
}

/* La lista de módulos activos de los ajustes, o el aviso de que no hay ninguno
 * con su enlace a Configuración. Los nombres son los mismos títulos que usa
 * #/config › Módulos. */
function htmlModulos(fallo) {
  const a = ajustesAhora();
  if (!a) return `<p class="acerca-detalle">${esc(texto(fallo ? 'acerca.modulosError' : 'acerca.modulosSinSesion'))}</p>`;
  const activos = [];
  if (a.radioActivo) activos.push(texto('nav.radio'));
  if (a.edicionActivo) activos.push(texto('edicion.modulo.nombre'));
  if (a.soulseekActivo) activos.push(texto('soulseek.modulo.nombre'));
  if (a.apuntesActivo) activos.push(texto('apuntesPl.nombre'));
  if (!activos.length) {
    return `<p class="acerca-detalle">${esc(texto('acerca.modulosNinguno'))} <a class="acerca-enlace" href="${href('#/config')}">${esc(texto('acerca.modulosIr'))}</a></p>`;
  }
  return `<ul class="acerca-modulos">${activos.map((nombre) =>
    `<li class="acerca-modulo"><span class="acerca-luz" aria-hidden="true"></span>${esc(nombre)}</li>`).join('')}</ul>`;
}

/* Abre la ventana «Acerca de». `openModal` envuelve el interior en su `.modal`;
 * aquí se le añaden la clase y los atributos de diálogo. Al cerrarse, el foco
 * vuelve al botón que la abrió. */
export function abrirAcerca(origen = document.getElementById('btn-user'), { fallo = false } = {}) {
  const devolverFoco = () => { if (origen) origen.focus(); };
  const version = (state.meta && state.meta.version) || '';
  const chapa = version ? `<span class="acerca-version">v${esc(version)}</span>` : '';

  const html = `
    <button type="button" class="accion icono acerca-cerrar" aria-label="${esc(texto('acerca.cerrar'))}">${I.x}</button>

    <div class="acerca-escenario">
      <div class="acerca-halo" aria-hidden="true"></div>
      <div class="acerca-casete" aria-hidden="true"></div>
    </div>

    <div class="acerca-cuerpo">
      <h2 id="acerca-titulo" class="acerca-cab">
        <span class="acerca-marca">lauds</span>
        ${chapa}
      </h2>

      <div class="acerca-ficha">
        <section class="acerca-col" aria-labelledby="acerca-r1">
          <h3 id="acerca-r1" class="acerca-rotulo">${esc(texto('acerca.creditos'))}</h3>
          <ul class="acerca-lista">
            <li><span class="acerca-nombre">Jaime Alekos Miralles</span><span class="acerca-detalle">${esc(texto('acerca.creditoAutor'))}</span></li>
          </ul>
        </section>
        <section class="acerca-col" aria-labelledby="acerca-r2">
          <h3 id="acerca-r2" class="acerca-rotulo">${esc(texto('acerca.modulos'))}</h3>
          ${htmlModulos(fallo)}
        </section>
      </div>

      <div class="acerca-enlaces">
        <a class="btn" href="${URL_GITHUB}" target="_blank" rel="noopener noreferrer">
          ${I.rama}<span>${esc(texto('acerca.repositorio'))}</span>${I.fuera}<span class="acerca-solo-lector">${esc(texto('acerca.otraVentana'))}</span></a>
      </div>
    </div>`;

  /* La ventana abierta guarda lo que hay que soltar al cerrar: el escuchador
   * del foco y el `detener()` de la casete (no se espera al sondeo de 250 ms). */
  let soltarFoco = null;
  let detenerCasete = null;
  const soltar = () => {
    if (detenerCasete) detenerCasete();
    if (soltarFoco) soltarFoco();
    document.documentElement.classList.remove('lauds-acerca');
  };

  document.documentElement.classList.add('lauds-acerca');
  openModal(html, {
    onOpen(modal, close) {
      modal.classList.add('acerca');
      modal.setAttribute('role', 'dialog');
      modal.setAttribute('aria-modal', 'true');
      modal.setAttribute('aria-labelledby', 'acerca-titulo');

      soltarFoco = atraparFoco(modal);
      const cerrar = () => {
        soltar();
        close();
      };
      modal.querySelector('.acerca-cerrar').addEventListener('click', () => { devolverFoco(); cerrar(); });
      const enlaceConfig = modal.querySelector('.acerca-enlace');
      if (enlaceConfig) {
        enlaceConfig.addEventListener('click', (evento) => {
          evento.preventDefault();
          devolverFoco();
          cerrar();
          ir('#/config');
        });
      }

      cargarCasete().then((svg) => {
        const casete = modal.querySelector('.acerca-casete');
        if (!casete || !casete.isConnected) return;
        if (!svg) return;
        casete.insertAdjacentHTML('beforeend', svg);
        if (version) {
          const etiqueta = casete.querySelector('#etiqueta-version');
          if (etiqueta) etiqueta.textContent = `v${version}`;
        }
        detenerCasete = animarCasete(casete);
      });
    },
    onCancel() {
      soltar();
      devolverFoco();
    },
  });
}
