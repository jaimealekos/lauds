/* Diálogo «Añadir podcast» (docs/modulos/podcasts-navegador.md §podcasts-vista y
 * podcasts-grafico.md §H): buscar en el catálogo de Apple Podcasts al teclear
 * (300 ms de espera, 2 caracteres) o pegar la URL de un feed RSS. Se abre desde
 * la vista de podcasts; tras suscribirse llama a `alSuscribir` (su repintado) y
 * lleva a la ficha del podcast nuevo.
 */

import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import { I } from './icons.js';
import { openModal, toast } from './ui.js';
import { podcastApi } from './podcasts-api.js';

const ESPERA_BUSQUEDA = 300;
const MINIMO_BUSQUEDA = 2;
const LIMITE = 50;

const urlValida = (u) => /^https?:\/\/\S+$/i.test(String(u || '').trim());

function subtitulo(r) {
  return [r.autor || '', (Array.isArray(r.generos) ? r.generos : []).slice(0, 2).join(', ')].filter(Boolean).join(' · ');
}

// «Suscrito» con el enlace «Abrir» a la ficha, si se conoce su id local.
function anadidaHtml(idLocal) {
  const abrir = idLocal
    ? ` <a class="pod-abrir" href="#/podcasts/${esc(idLocal)}">${esc(texto('podcasts.abrir'))}</a>`
    : '';
  return `<span class="radio-anadida">${I.check}${esc(texto('podcasts.suscrito'))}${abrir}</span>`;
}

function filaHtml(r, { ya, idLocal }) {
  const id = String(r.appleId == null ? '' : r.appleId);
  const arte = r.portada
    ? `<img src="${esc(r.portada)}" alt="" loading="lazy" decoding="async">`
    : `<span class="vacia">${I.podcast}</span>`;
  const accion = ya
    ? anadidaHtml(idLocal)
    : `<button class="btn radio-anadir" type="button" data-apple="${esc(id)}">${esc(texto('podcasts.suscribirse'))}</button>`;
  return `<li class="radio-res" data-apple-fila="${esc(id)}">
    <span class="radio-res-arte">${arte}</span>
    <div class="radio-res-txt">
      <div class="radio-res-t">${esc(r.titulo || '')}</div>
      <div class="radio-res-s num">${esc(subtitulo(r))}</div>
    </div>
    ${accion}
  </li>`;
}

export function abrirAnadir({ alSuscribir } = {}) {
  let modo = 'apple';
  let resultados = [];
  let temporizador = 0;
  let peticion = 0;
  // appleId -> id local de los podcasts ya suscritos, para marcarlos al abrir y
  // poder enlazar «Abrir» a su ficha (§H).
  const suscritos = new Map();
  const listos = podcastApi.lista().then((l) => {
    for (const p of (l && l.podcasts) || []) {
      if (p && p.appleId != null) suscritos.set(String(p.appleId), String(p.id));
    }
  }).catch((err) => { console.warn('podcasts-anadir: could not read the subscription list', err); });

  openModal(`
    <h3>${esc(texto('podcasts.anadirPodcast'))}</h3>
    <div class="segmento" role="radiogroup" aria-label="${esc(texto('podcasts.anadirPodcast'))}">
      <button type="button" role="radio" data-modo="apple" aria-checked="true">${esc(texto('podcasts.buscarApple'))}</button>
      <button type="button" role="radio" data-modo="feed" aria-checked="false">${esc(texto('podcasts.pegarUrl'))}</button>
    </div>
    <div class="pod-anadir-panel" data-panel="apple">
      <div class="buscador">
        ${I.buscar}
        <input type="search" id="pa-q" autocomplete="off" aria-label="${esc(texto('podcasts.buscarPlaceholder'))}" placeholder="${esc(texto('podcasts.buscarPlaceholder'))}">
        <span class="giro" id="pa-giro" hidden></span>
      </div>
      <div class="radio-resultados" id="pa-res" aria-live="polite" aria-busy="false"></div>
    </div>
    <div class="pod-anadir-panel" data-panel="feed" hidden>
      <div class="field" id="pa-feed-field">
        <label for="pa-feed">${esc(texto('podcasts.urlFeed'))}</label>
        <input type="url" id="pa-feed" autocomplete="off" spellcheck="false" placeholder="${esc(texto('podcasts.urlPlaceholder'))}">
        <div class="config-ayuda">${esc(texto('podcasts.urlAyuda'))}</div>
        <div class="campo-error" id="pa-feed-err" hidden></div>
      </div>
    </div>
    <div class="modal-actions">
      <span class="radio-fuente">${esc(texto('podcasts.fuente'))}</span>
      <button class="btn" data-act="cancel">${esc(texto('ui.cancelar'))}</button>
      <button class="btn primary" data-act="feed-add" hidden disabled>${esc(texto('podcasts.anadir'))}</button>
    </div>
  `, {
    onCancel: () => clearTimeout(temporizador),
    onOpen(modal, close) {
      modal.classList.add('radio-modal', 'pod-anadir');
      const q = modal.querySelector('#pa-q');
      const giro = modal.querySelector('#pa-giro');
      const res = modal.querySelector('#pa-res');
      const feed = modal.querySelector('#pa-feed');
      const feedErr = modal.querySelector('#pa-feed-err');
      const feedBtn = modal.querySelector('[data-act=feed-add]');

      function cambiarModo(nuevo) {
        modo = nuevo;
        for (const b of modal.querySelectorAll('[data-modo]')) b.setAttribute('aria-checked', String(b.dataset.modo === nuevo));
        for (const p of modal.querySelectorAll('[data-panel]')) p.hidden = p.dataset.panel !== nuevo;
        feedBtn.hidden = nuevo !== 'feed';
        if (nuevo === 'apple') setTimeout(() => q.focus(), 0); else setTimeout(() => feed.focus(), 0);
      }

      async function buscar() {
        const consulta = q.value.trim();
        if (consulta.length < MINIMO_BUSQUEDA) {
          res.innerHTML = `<div class="nada">${I.buscar}<div>${esc(texto('podcasts.escribeParaBuscar'))}</div></div>`;
          return;
        }
        // Espera a la lista de suscripciones para saber qué marcar como ya suscrito.
        await listos;
        const token = ++peticion;
        giro.hidden = false;
        res.setAttribute('aria-busy', 'true');
        let lista;
        try {
          lista = await podcastApi.buscar(consulta, LIMITE);
        } catch (err) {
          if (token !== peticion) return;
          giro.hidden = true;
          res.setAttribute('aria-busy', 'false');
          res.innerHTML = `<div class="nada">${I.aviso}<div>${esc(texto('podcasts.errorApple', { error: err.message }))}</div><button class="btn" data-reintentar>${esc(texto('podcasts.reintentar'))}</button></div>`;
          return;
        }
        if (token !== peticion) return;
        giro.hidden = true;
        res.setAttribute('aria-busy', 'false');
        resultados = Array.isArray(lista) ? lista : [];
        if (!resultados.length) {
          res.innerHTML = `<div class="nada">${I.buscar}<div>${esc(texto('podcasts.nadaPara', { q: consulta }))}</div></div>`;
          return;
        }
        res.innerHTML = `<ul class="radio-res-lista">${resultados.map((r) => {
          const clave = String(r.appleId == null ? '' : r.appleId);
          return filaHtml(r, { ya: suscritos.has(clave), idLocal: suscritos.get(clave) });
        }).join('')}</ul>`;
      }

      function planificar() {
        clearTimeout(temporizador);
        temporizador = setTimeout(buscar, ESPERA_BUSQUEDA);
      }

      async function suscribirApple(appleId, fila) {
        const boton = fila && fila.querySelector('.radio-anadir');
        if (boton) boton.outerHTML = `<span class="giro"></span>`;
        try {
          const p = await podcastApi.suscribirApple(appleId);
          suscritos.set(String(appleId), String(p && p.id));
          if (fila) fila.querySelector('.giro').outerHTML = anadidaHtml(String(p && p.id));
          toast(texto('podcasts.suscritoAviso', { titulo: p && p.titulo ? p.titulo : '' }));
          if (alSuscribir) alSuscribir();
          close();
          location.hash = `#/podcasts/${p.id}`;
        } catch (err) {
          if (err.status === 409) {
            toast(texto('podcasts.yaSuscrito'));
            if (fila) fila.querySelector('.giro').outerHTML = anadidaHtml(suscritos.get(String(appleId)));
            return;
          }
          toast(texto('podcasts.errorSuscribir', { error: err.message }), { error: true });
          if (fila) fila.querySelector('.giro').outerHTML = `<button class="btn radio-anadir" type="button" data-apple="${esc(appleId)}">${esc(texto('podcasts.suscribirse'))}</button>`;
        }
      }

      async function anadirFeed() {
        const url = feed.value.trim();
        if (!urlValida(url)) return;
        feedErr.hidden = true;
        feedBtn.disabled = true;
        const original = feedBtn.textContent;
        feedBtn.innerHTML = `<span class="giro"></span>${esc(texto('podcasts.leyendoFeed'))}`;
        try {
          const p = await podcastApi.suscribirFeed(url);
          toast(texto('podcasts.suscritoAviso', { titulo: p && p.titulo ? p.titulo : '' }));
          if (alSuscribir) alSuscribir();
          close();
          location.hash = `#/podcasts/${p.id}`;
        } catch (err) {
          feedBtn.disabled = false;
          feedBtn.textContent = original;
          const mensaje = err.status === 409 ? texto('podcasts.yaSuscrito')
            : err.status === 422 ? texto('podcasts.feedInvalido')
            : texto('podcasts.errorFeed', { error: err.message });
          feedErr.textContent = mensaje;
          feedErr.hidden = false;
          modal.querySelector('#pa-feed-field').classList.add('error');
        }
      }

      modal.querySelectorAll('[data-modo]').forEach((b) => b.addEventListener('click', () => cambiarModo(b.dataset.modo)));
      q.addEventListener('input', planificar);
      q.addEventListener('keydown', (e) => { if (e.key === 'Enter') { clearTimeout(temporizador); buscar(); } });
      feed.addEventListener('input', () => { feedBtn.disabled = !urlValida(feed.value); });
      feed.addEventListener('keydown', (e) => { if (e.key === 'Enter' && urlValida(feed.value)) anadirFeed(); });
      modal.querySelector('[data-act=cancel]').addEventListener('click', () => { clearTimeout(temporizador); close(); });
      feedBtn.addEventListener('click', anadirFeed);
      res.addEventListener('click', (e) => {
        const anadir = e.target.closest('[data-apple]');
        if (anadir) { suscribirApple(anadir.dataset.apple, anadir.closest('.radio-res')); return; }
        // «Abrir» navega a la ficha: el diálogo se cierra y deja ver la página.
        if (e.target.closest('.pod-abrir')) { clearTimeout(temporizador); close(); return; }
        if (e.target.closest('[data-reintentar]')) { clearTimeout(temporizador); buscar(); }
      });
      cambiarModo('apple');
    },
  });
}
