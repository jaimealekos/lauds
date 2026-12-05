/* Diálogos del módulo Radio: «Buscar emisoras», «Añadir por URL / Editar
 * emisora» e «Importar» (docs/modulos/radio-vista.md §Buscar, §Añadir / Editar
 * e §Importar; aspecto en docs/modulos/radio-grafico.md §D y §E).
 *
 * La vista #/radio llama a las tres funciones públicas de aquí; este módulo no
 * pinta la pantalla, solo abre el modal y, tras cada cambio, llama al repintado
 * que recibe de la vista (`alRecargar`), sin importarla: era un ciclo de
 * importación entre vista y diálogos.
 *
 * El estado del diálogo vive en variables cerradas por cada apertura: abrir dos
 * veces el mismo diálogo no comparte nada. Las funciones puras de abajo (sin
 * DOM ni red) se prueban en el bloque «radio-dialogos» de pruebas.js.
 */

import { esc } from './fmt.js';
import { texto, idiomaActual } from './idiomas.js';
import { I } from './icons.js';
import { openModal, toast } from './ui.js';
import { radioApi, urlLogo, urlPrevia } from './radio-api.js';
import { monogramaHtml, paisPorDefecto } from './radio-monograma.js';
import { radio, player, alternar } from './engine.js';

// El tope de una lista importada, como el servidor (1 MB).
const TOPE_IMPORTAR = 1024 * 1024;
// Resultados que se piden de una vez al catálogo; «Ver más» suma otros tantos.
const TANDA = 50;
// Tope de resultados del catálogo (el servidor no devuelve más de 100).
const LIMITE_CATALOGO = 100;
// Quietud del campo antes de buscar solo, en milisegundos.
const ESPERA_BUSQUEDA = 400;

// --- funciones puras (se prueban en herramientas/pruebas.js) ----------------

/* ¿La URL es una dirección de emisión? Empieza por http:// o https:// y no se
 * queda solo en el prefijo. */
export function urlValida(url) {
  const u = String(url || '').trim();
  return (u.startsWith('http://') && u.length > 7) || (u.startsWith('https://') && u.length > 8);
}

/* La razón por la que una emisora del catálogo no se puede añadir, o cadena
 * vacía si sí se puede. El servidor manda `compatible`; el motivo se deduce del
 * códec porque el catálogo no lo explica. */
export function razonNoCompatible(emisora) {
  const e = emisora || {};
  if (e.compatible !== false) return '';
  const codec = String(e.codec || '').trim().toUpperCase();
  return codec ? texto('radio.razonCodec', { codec }) : texto('radio.razonNoCompatible');
}

/* El subtítulo de un resultado: país, códec en mayúsculas y bitrate, saltando
 * lo que falte. `nombrePais` es el nombre del país por su código, si se tiene. */
export function subtituloCatalogo(emisora, nombrePais = '') {
  const e = emisora || {};
  const partes = [
    nombrePais || e.pais,
    e.codec ? String(e.codec).toUpperCase() : '',
    e.bitrate ? texto('radio.kbps', { n: e.bitrate }) : '',
  ];
  return partes.filter(Boolean).join(' · ');
}

/* El aviso de una importación con sus tres cuentas y, si la respuesta lo trae,
 * cuántas se quedaron fuera por el tope de la lista. */
export function resumenImportar(resultado) {
  const r = resultado || {};
  let aviso = texto('radio.importarResumen', {
    anadidas: r.anadidas || 0, repetidas: r.repetidas || 0, invalidas: r.invalidas || 0,
  });
  if (r.tope) aviso += ' · ' + texto('radio.importarTope');
  return aviso;
}

// --- piezas compartidas -----------------------------------------------------

/* Un recuadro de giro + texto, como el `.cargando` de la casa. */
function cargando(rotulo) {
  return `<div class="cargando"><span class="giro"></span><span>${esc(rotulo)}</span></div>`;
}

/* Pausa lo que esté sonando (música o radio) sin desmontarlo: `alternar`
 * conserva la emisora y la cola, solo para el sonido. */
function pausarPrincipal() {
  const suena = radio.activa ? radio.sonando : player.sonando;
  if (suena) alternar();
}

// --- Buscar emisoras --------------------------------------------------------

/* Abre «Buscar emisoras». `alRecargar` es el repintado de radio-vista (se le
 * pasa al abrir para no importar la vista desde aquí, que era un ciclo). No
 * devuelve nada: el diálogo se pinta sobre #modal-root con las piezas de casa. */
export function abrirBuscar({ alRecargar } = {}) {
  let pais = paisPorDefecto(idiomaActual());
  let limite = TANDA;
  let resultados = [];
  let paisesPorCodigo = new Map();
  let borrador = 0;
  let peticion = 0;
  let previa = null;          // { uuid, audio }
  let res = null;             // nodo de resultados, que la previa necesita
  const anadidas = new Set(); // uuids ya añadidos en esta sesión del diálogo

  /* La previa y el nodo de resultados viven fuera de onOpen para que onCancel
   * (Esc o clic fuera) pueda pararla; si no, `pararPrevia` no existiría en ese
   * ámbito. */
  function pararPrevia() {
    if (previa) {
      // `removeAttribute('src')` + `load()` es lo que corta de verdad la
      // descarga; dejar `src = ''` apuntaba a la propia página y algunos
      // navegadores seguían tirando de la conexión.
      try { previa.audio.pause(); previa.audio.removeAttribute('src'); previa.audio.load(); } catch { }
    }
    previa = null;
    if (res) res.querySelectorAll('.radio-previa').forEach((b) => {
      b.setAttribute('aria-pressed', 'false');
      b.innerHTML = I.play;
    });
  }

  // Al cerrar: ni previa sonando, ni búsqueda diferida pendiente.
  function cerrarBuscar() {
    clearTimeout(borrador);
    pararPrevia();
  }

  openModal(`
    <h3 id="rb-h">${esc(texto('radio.buscar'))}</h3>
    <form class="radio-buscar-campos" role="search">
      <div class="field rb-nombre">
        <label for="rb-q">${esc(texto('radio.campoNombre'))}</label>
        <input type="text" id="rb-q" placeholder="${esc(texto('radio.placeholderNombre'))}" autocomplete="off">
      </div>
      <div class="field">
        <label for="rb-pais">${esc(texto('radio.campoPais'))}</label>
        <select class="campo-select" id="rb-pais"><option value="">${esc(texto('radio.paisTodos'))}</option></select>
      </div>
      <div class="field">
        <label for="rb-tag">${esc(texto('radio.campoGenero'))}</label>
        <input type="text" id="rb-tag" placeholder="${esc(texto('radio.placeholderGenero'))}" autocomplete="off">
      </div>
    </form>
    <div class="radio-resultados" id="rb-res" aria-live="polite" aria-busy="false"></div>
    <div class="modal-actions">
      <span class="radio-fuente">${esc(texto('radio.fuente'))}</span>
      <button class="btn" data-act="cerrar">${esc(texto('radio.cerrar'))}</button>
    </div>
  `, {
    onCancel: () => cerrarBuscar(),
    onOpen(modal, close) {
      modal.classList.add('radio-modal', 'radio-buscar');
      const q = modal.querySelector('#rb-q');
      const selPais = modal.querySelector('#rb-pais');
      const tag = modal.querySelector('#rb-tag');
      res = modal.querySelector('#rb-res');

      function nombrePais(codigo) {
        return paisesPorCodigo.get(codigo) || '';
      }

      async function cargarPaises() {
        try {
          const lista = await radioApi.paises();
          const paises = Array.isArray(lista) ? lista : [];
          paisesPorCodigo = new Map(paises.map((p) => [p.codigo, p.nombre]));
          selPais.insertAdjacentHTML('beforeend', paises
            .map((p) => `<option value="${esc(p.codigo)}">${esc(p.nombre)}</option>`).join(''));
          if (pais && paisesPorCodigo.has(pais)) selPais.value = pais;
        } catch { /* sin países, queda «Todos» */ }
      }

      function filaHtml(e) {
        const em = e || {};
        const uuid = String(em.uuid || '');
        const compatible = em.compatible !== false;
        const fav = em.favicon
          ? `<img class="radio-logo" src="${esc(em.favicon)}" alt="" loading="lazy" decoding="async">`
          : monogramaHtml(em.nombre || '');
        const razon = razonNoCompatible(em);
        const sub = [subtituloCatalogo(em, nombrePais(em.pais)), razon].filter(Boolean).join(' · ');
        const ya = anadidas.has(uuid);
        const accion = !compatible ? ''
          : ya ? `<span class="radio-anadida">${I.check}${esc(texto('radio.anadida'))}</span>`
          : `<button class="btn radio-anadir" type="button" data-anadir="${esc(uuid)}">${esc(texto('radio.anadir'))}</button>`;
        const previaBtn = uuid
          ? `<button class="icono-btn radio-previa" type="button" data-previa="${esc(uuid)}" data-nombre="${esc(em.nombre || '')}" aria-pressed="false" aria-label="${esc(texto('radio.escucharPrevia', { nombre: em.nombre || '' }))}">${I.play}</button>`
          : '';
        return `<li class="radio-res${compatible ? '' : ' no-compatible'}" data-uuid="${esc(uuid)}">
          <span class="radio-res-arte">${fav}</span>
          <div class="radio-res-txt">
            <div class="radio-res-t">${esc(em.nombre || '')}</div>
            <div class="radio-res-s num">${esc(sub)}</div>
          </div>
          ${previaBtn}
          ${accion}
        </li>`;
      }

      // Quedan más por pedir si la última respuesta llenó el límite y aún no se
      // ha llegado al tope del catálogo (100).
      function hayMas() {
        return resultados.length >= limite && limite < LIMITE_CATALOGO;
      }

      function botonVerMasHtml() {
        if (!hayMas()) return '';
        return `<button class="pistas-vermas" type="button" data-vermas>${esc(texto('radio.verMasResultados'))}</button>`;
      }

      function pintarResultados() {
        if (!resultados.length) {
          res.innerHTML = `<div class="nada">${I.buscar}<div>${esc(texto('radio.resultadosVacios'))}</div></div>`;
          res.setAttribute('aria-busy', 'false');
          return;
        }
        const cab = pais
          ? texto('radio.resCabeceraPais', { pais: nombrePais(pais) || pais })
          : texto('radio.resCabecera');
        res.innerHTML = `<div class="rotulo radio-res-cab">${esc(cab)}</div>
          <ul class="radio-res-lista">${resultados.map(filaHtml).join('')}</ul>
          ${botonVerMasHtml()}`;
        res.setAttribute('aria-busy', 'false');
      }

      /* «Ver más» añade solo las filas nuevas al final, sin reconstruir la
       * lista: reconstruirla mandaba el scroll arriba justo cuando el usuario
       * quería seguir mirando lo que ya tenía. */
      function anexarResultados(nuevas) {
        const ul = res.querySelector('.radio-res-lista');
        if (!ul) { pintarResultados(); return; }
        ul.insertAdjacentHTML('beforeend', nuevas.map(filaHtml).join(''));
        const viejo = res.querySelector('[data-vermas]');
        if (viejo) viejo.remove();
        if (hayMas()) res.insertAdjacentHTML('beforeend', botonVerMasHtml());
      }

      /* Tras añadir, la fila pasa a «Añadida» en su sitio, sin repintar. */
      function marcarAnadida(uuid) {
        const fila = res.querySelector(`[data-uuid="${CSS.escape(uuid)}"]`);
        const btn = fila && fila.querySelector('.radio-anadir');
        if (btn) btn.outerHTML = `<span class="radio-anadida">${I.check}${esc(texto('radio.anadida'))}</span>`;
      }

      async function buscar() {
        const token = ++peticion;
        pararPrevia();
        res.setAttribute('aria-busy', 'true');
        res.innerHTML = cargando(texto('radio.buscando'));
        let lista;
        try {
          lista = await radioApi.buscar({
            nombre: q.value.trim(), pais, etiqueta: tag.value.trim(), limite,
          });
        } catch (err) {
          if (token !== peticion) return;
          res.innerHTML = `<div class="nada">${I.buscar}<div>${esc(texto('radio.errorCatalogo', { error: err.message }))}</div>`
            + `<button class="btn" type="button" data-reintentar>${esc(texto('radio.reintentar'))}</button></div>`;
          res.setAttribute('aria-busy', 'false');
          return;
        }
        if (token !== peticion) return;
        resultados = Array.isArray(lista) ? lista : [];
        pintarResultados();
      }

      async function verMas() {
        const token = ++peticion;
        const previos = resultados.length;
        limite += TANDA;
        const btn = res.querySelector('[data-vermas]');
        if (btn) {
          btn.disabled = true;
          btn.innerHTML = `<span class="giro"></span>${esc(texto('radio.buscando'))}`;
        }
        let lista;
        try {
          lista = await radioApi.buscar({ nombre: q.value.trim(), pais, etiqueta: tag.value.trim(), limite });
        } catch (err) {
          if (token !== peticion) return;
          limite -= TANDA;
          if (btn) { btn.disabled = false; btn.textContent = texto('radio.verMasResultados'); }
          toast(texto('radio.errorCatalogo', { error: err.message }), { error: true });
          return;
        }
        if (token !== peticion) return;
        resultados = Array.isArray(lista) ? lista : [];
        anexarResultados(resultados.slice(previos));
      }

      function programarBusqueda() {
        clearTimeout(borrador);
        borrador = setTimeout(buscar, ESPERA_BUSQUEDA);
      }

      function tocarPrevia(uuid, btn) {
        if (previa && previa.uuid === uuid) { pararPrevia(); return; }
        pararPrevia();
        pausarPrincipal();
        const audio = new Audio(urlPrevia(uuid));
        previa = { uuid, audio };
        // El listener comprueba que la previa sigue siendo la suya: si ya se
        // paró o se puso otra, este `error`/`ended` es de un audio muerto y no
        // debe marcar «no responde» ni matar la previa nueva.
        audio.addEventListener('error', () => { if (previa && previa.audio === audio) marcarNoResponde(uuid); });
        audio.addEventListener('ended', () => { if (previa && previa.audio === audio) pararPrevia(); });
        audio.play().catch(() => { if (previa && previa.audio === audio) marcarNoResponde(uuid); });
        btn.setAttribute('aria-pressed', 'true');
        btn.innerHTML = I.parar;
        btn.setAttribute('aria-label', texto('radio.pararPrevia'));
      }

      function marcarNoResponde(uuid) {
        const fila = res.querySelector(`[data-uuid="${CSS.escape(uuid)}"]`);
        if (fila) {
          const sub = fila.querySelector('.radio-res-s');
          if (sub) sub.textContent = texto('radio.previaNoResponde');
        }
        pararPrevia();
      }

      async function anadir(uuid, btn) {
        btn.disabled = true;
        btn.setAttribute('aria-busy', 'true');
        btn.innerHTML = `<span class="giro"></span>${esc(texto('radio.probando'))}`;
        const em = resultados.find((x) => String(x.uuid) === uuid);
        try {
          // El servidor ya no exige pasar por Radio Browser: se manda también
          // la url del resultado para que el alta no dependa del catálogo.
          await radioApi.crear({ uuid, url: (em && em.url) || '' });
          anadidas.add(uuid);
          pararPrevia();
          marcarAnadida(uuid);
          toast(texto('radio.avisoAnadida', { nombre: (em && em.nombre) || '' }));
          await alRecargar?.();
        } catch (err) {
          btn.disabled = false;
          btn.removeAttribute('aria-busy');
          btn.textContent = texto('radio.anadir');
          const txt = res.querySelector(`[data-uuid="${CSS.escape(uuid)}"] .radio-res-txt`);
          if (txt) txt.insertAdjacentHTML('beforeend', `<div class="campo-error">${esc(err.message)}</div>`);
        }
      }

      res.addEventListener('click', (ev) => {
        const add = ev.target.closest('[data-anadir]');
        if (add && !add.disabled) { anadir(add.dataset.anadir, add); return; }
        const prev = ev.target.closest('[data-previa]');
        if (prev) { tocarPrevia(prev.dataset.previa, prev); return; }
        if (ev.target.closest('[data-vermas]')) { verMas(); return; }
        if (ev.target.closest('[data-reintentar]')) buscar();
      });

      q.addEventListener('input', programarBusqueda);
      tag.addEventListener('input', programarBusqueda);
      q.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); buscar(); } });
      tag.addEventListener('keydown', (ev) => { if (ev.key === 'Enter') { ev.preventDefault(); buscar(); } });
      selPais.addEventListener('change', () => { pais = selPais.value; buscar(); });

      modal.querySelector('[data-act=cerrar]').addEventListener('click', () => { cerrarBuscar(); close(); });

      q.focus();
      cargarPaises();
      buscar();
    },
  });
}

// --- Añadir por URL / Editar emisora ----------------------------------------

/* Abre «Añadir por URL» (con `emisora` null) o «Editar emisora» (con la
 * emisora a editar). `carpetas` es la lista que llena el combo (la pasa la
 * vista, para no pedirla ni importar radio-vista desde aquí) y `alRecargar` es
 * el repintado de la vista tras guardar. */
export function abrirEditar(emisora, { carpetas = [], alRecargar } = {}) {
  const esEdicion = !!emisora;
  const em = emisora || {};
  const nombreId = 're-nombre';
  const urlId = 're-url';
  let logoModo = 'auto';     // 'auto' | 'url' | 'subir'
  let logoUrl = '';
  let logoFichero = null;
  let logoElegido = false;   // el usuario tocó a propósito el origen del logo
  let logoObjeto = '';       // URL del fichero en vista previa, para revocarla

  // Libera la URL temporal que deja `createObjectURL` al enseñar el fichero.
  function soltarLogoObjeto() {
    if (logoObjeto) { URL.revokeObjectURL(logoObjeto); logoObjeto = ''; }
  }

  openModal(`
    <h3 id="re-h">${esc(texto(esEdicion ? 'radio.tituloEditar' : 'radio.anadirUrl'))}</h3>
    <div class="editor">
      <button class="editor-arte radio-editor-arte" type="button" aria-label="${esc(texto('radio.cambiarLogo'))}">
        <span class="editor-arte-velo">${I.imagen}${esc(texto('radio.cambiarLogo'))}</span>
      </button>
      <div class="editor-campos">
        <div class="field">
          <label for="${urlId}">${esc(texto('radio.campoUrl'))}</label>
          <input type="url" id="${urlId}" placeholder="${esc(texto('radio.placeholderUrl'))}" inputmode="url" autocomplete="off" spellcheck="false" aria-describedby="re-url-err">
          <div class="campo-error" id="re-url-err" hidden></div>
        </div>
        <div class="field">
          <label for="${nombreId}">${esc(texto('radio.campoNombre'))}</label>
          <input type="text" id="${nombreId}" aria-describedby="re-nombre-err">
          <div class="campo-error" id="re-nombre-err" hidden></div>
        </div>
      </div>
    </div>
    <div class="radio-probar">
      <button class="btn" id="re-probar" type="button">${esc(texto('radio.probar'))}</button>
      <div class="radio-prueba" id="re-prueba" role="status"></div>
    </div>
    <div class="field">
      <label for="re-carpeta">${esc(texto('radio.campoCarpeta'))}</label>
      <input type="text" id="re-carpeta" list="re-carpetas" placeholder="${esc(texto('radio.sinCarpeta'))}">
      <datalist id="re-carpetas"></datalist>
    </div>
    <div class="field">
      <span class="radio-label" id="re-logo-l">${esc(texto('radio.logo'))}</span>
      <div class="segmento" role="radiogroup" aria-labelledby="re-logo-l">
        <button type="button" role="radio" data-logo="auto" aria-checked="true">${esc(texto('radio.logoAutomatico'))}</button>
        <button type="button" role="radio" data-logo="url" aria-checked="false">${esc(texto('radio.logoDesdeUrl'))}</button>
        <button type="button" role="radio" data-logo="subir" aria-checked="false">${esc(texto('radio.logoSubir'))}</button>
      </div>
      <input type="url" class="radio-logo-url" id="re-logo-url" placeholder="${esc(texto('radio.logoUrlPlaceholder'))}" hidden>
      <div class="poster-drop" id="re-drop" tabindex="0" role="button" hidden>${esc(texto('radio.logoSoltar'))}</div>
      <input type="file" id="re-logo-fichero" accept="image/*" hidden>
      <div class="campo-error" id="re-logo-err" hidden></div>
    </div>
    <div class="modal-actions">
      <button class="btn" data-act="cancelar">${esc(texto('ui.cancelar'))}</button>
      <button class="btn primary" data-act="guardar" disabled>${esc(texto(esEdicion ? 'ui.guardar' : 'radio.anadir'))}</button>
    </div>
  `, {
    onCancel: () => soltarLogoObjeto(),
    onOpen(modal, close) {
      modal.classList.add('radio-modal', 'radio-emisora');
      const arte = modal.querySelector('.radio-editor-arte');
      const urlInput = modal.querySelector(`#${urlId}`);
      const nombreInput = modal.querySelector(`#${nombreId}`);
      const urlErr = modal.querySelector('#re-url-err');
      const nombreErr = modal.querySelector('#re-nombre-err');
      const probarBtn = modal.querySelector('#re-probar');
      const prueba = modal.querySelector('#re-prueba');
      const carpetaInput = modal.querySelector('#re-carpeta');
      const lista = modal.querySelector('#re-carpetas');
      const logoUrlInput = modal.querySelector('#re-logo-url');
      const drop = modal.querySelector('#re-drop');
      const fichero = modal.querySelector('#re-logo-fichero');
      const logoErr = modal.querySelector('#re-logo-err');
      const guardarBtn = modal.querySelector('[data-act=guardar]');

      function pintarArte(src, nombre) {
        const velo = `<span class="editor-arte-velo">${I.imagen}${esc(texto('radio.cambiarLogo'))}</span>`;
        arte.innerHTML = src
          ? `<img class="radio-logo" src="${esc(src)}" alt="">${velo}`
          : `${monogramaHtml(nombre || '')}${velo}`;
      }

      function arteAutomatico() {
        pintarArte(urlLogo(em) || '', em.nombre || '');
      }

      function estadoCampos() {
        const url = urlInput.value.trim();
        const nombre = nombreInput.value.trim();
        guardarBtn.disabled = !(nombre && urlValida(url));
        probarBtn.disabled = !urlValida(url);
      }

      function errorEn(caja, msg) {
        if (msg) { caja.textContent = msg; caja.hidden = false; } else { caja.textContent = ''; caja.hidden = true; }
      }

      function validarUrl() {
        const url = urlInput.value.trim();
        const msg = !url ? texto('radio.errorUrlVacia') : (!urlValida(url) ? texto('radio.errorUrlFormato') : '');
        errorEn(urlErr, msg);
        urlInput.setAttribute('aria-invalid', msg ? 'true' : 'false');
        estadoCampos();
        return !msg;
      }

      function validarNombre() {
        const msg = nombreInput.value.trim() ? '' : texto('radio.errorNombre');
        errorEn(nombreErr, msg);
        nombreInput.setAttribute('aria-invalid', msg ? 'true' : 'false');
        estadoCampos();
        return !msg;
      }

      function mostrarControlLogo() {
        logoUrlInput.hidden = logoModo !== 'url';
        drop.hidden = logoModo !== 'subir';
        errorEn(logoErr, '');
      }

      function cambiarLogo(modo) {
        logoElegido = true;
        logoModo = modo;
        modal.querySelectorAll('[data-logo]').forEach((b) => {
          b.setAttribute('aria-checked', b.dataset.logo === modo ? 'true' : 'false');
        });
        mostrarControlLogo();
        if (modo === 'auto') arteAutomatico();
      }

      async function probar() {
        const url = urlInput.value.trim();
        if (!urlValida(url)) { validarUrl(); return; }
        probarBtn.disabled = true;
        probarBtn.innerHTML = `<span class="giro"></span>${esc(texto('radio.probando'))}`;
        prueba.className = 'radio-prueba';
        prueba.innerHTML = `<div class="radio-prueba-cab">${esc(texto('radio.pruebaConectando'))}</div>`;
        try {
          const sonda = await radioApi.probar(url);
          const s = sonda || {};
          prueba.className = 'radio-prueba ok';
          prueba.innerHTML = `<div class="radio-prueba-cab">${I.check}${esc(texto('radio.pruebaConecta'))}</div>
            <dl class="radio-prueba-datos">
              <dt>${esc(texto('radio.pruebaCodec'))}</dt><dd class="num">${esc(s.codec || '')}</dd>
              <dt>${esc(texto('radio.pruebaBitrate'))}</dt><dd class="num">${s.bitrate ? esc(texto('radio.kbps', { n: s.bitrate })) : ''}</dd>
              <dt>${esc(texto('radio.pruebaHls'))}</dt><dd>${esc(s.hls ? texto('radio.si') : texto('radio.no'))}</dd>
              <dt>${esc(texto('radio.pruebaSuena'))}</dt><dd>${esc(s.titulo || texto('radio.pruebaSinTitulo'))}</dd>
            </dl>`;
          if (!nombreInput.value.trim() && s.nombre) { nombreInput.value = s.nombre; validarNombre(); }
        } catch (err) {
          prueba.className = 'radio-prueba mal';
          prueba.innerHTML = `<div class="radio-prueba-cab">${esc(texto('radio.pruebaNoConecta'))}</div><div>${esc(err.message)}</div>`;
        } finally {
          probarBtn.disabled = !urlValida(urlInput.value);
          probarBtn.textContent = texto('radio.probar');
        }
      }

      function usarFichero(f) {
        if (!f) return;
        soltarLogoObjeto();
        logoFichero = f;
        logoUrl = '';
        logoObjeto = URL.createObjectURL(f);
        pintarArte(logoObjeto, nombreInput.value.trim());
        arte.classList.add('cambiada');
      }

      arte.addEventListener('click', () => { cambiarLogo('subir'); fichero.click(); });
      fichero.addEventListener('change', () => usarFichero(fichero.files && fichero.files[0]));

      drop.addEventListener('click', () => fichero.click());
      drop.addEventListener('keydown', (ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); fichero.click(); } });
      drop.addEventListener('dragover', (ev) => { ev.preventDefault(); drop.classList.add('over'); });
      drop.addEventListener('dragleave', () => drop.classList.remove('over'));
      drop.addEventListener('drop', (ev) => {
        ev.preventDefault(); drop.classList.remove('over');
        usarFichero(ev.dataTransfer && ev.dataTransfer.files && ev.dataTransfer.files[0]);
      });

      logoUrlInput.addEventListener('blur', () => {
        logoUrl = logoUrlInput.value.trim();
        if (!urlValida(logoUrl)) { errorEn(logoErr, texto('radio.logoErrorCarga')); return; }
        errorEn(logoErr, '');
        const imagen = new Image();
        imagen.addEventListener('load', () => { pintarArte(logoUrl, nombreInput.value.trim()); arte.classList.add('cambiada'); });
        imagen.addEventListener('error', () => errorEn(logoErr, texto('radio.logoErrorCarga')));
        imagen.src = logoUrl;
      });

      modal.querySelectorAll('[data-logo]').forEach((b) => b.addEventListener('click', () => cambiarLogo(b.dataset.logo)));

      urlInput.addEventListener('blur', validarUrl);
      urlInput.addEventListener('input', estadoCampos);
      nombreInput.addEventListener('blur', validarNombre);
      nombreInput.addEventListener('input', estadoCampos);
      probarBtn.addEventListener('click', probar);
      modal.querySelector('[data-act=cancelar]').addEventListener('click', () => { soltarLogoObjeto(); close(); });

      guardarBtn.addEventListener('click', async () => {
        if (!validarUrl() || !validarNombre()) return;
        const nombre = nombreInput.value.trim();
        const url = urlInput.value.trim();
        const carpeta = carpetaInput.value.trim();
        const logoDesdeUrlTexto = logoUrlInput.value.trim();
        guardarBtn.disabled = true;
        guardarBtn.innerHTML = `<span class="giro"></span>${esc(texto('radio.guardando'))}`;

        // Primero, la emisora: si esto va bien, un fallo del logo no la deshace.
        let id = em.id;
        try {
          if (!esEdicion) {
            const creada = await radioApi.crear({ nombre, url, carpeta });
            id = creada && creada.id;
            toast(texto('radio.avisoAnadida', { nombre }));
          } else {
            const actualizada = await radioApi.cambiar(em.id, { nombre, url, carpeta });
            if (radio.activa && radio.emisora && String(radio.emisora.id) === String(em.id)) {
              radio.emisora = { ...radio.emisora, ...(actualizada || {}) };
            }
            toast(texto('radio.avisoGuardada', { nombre }));
          }
        } catch (err) {
          guardarBtn.disabled = false;
          guardarBtn.textContent = texto(esEdicion ? 'ui.guardar' : 'radio.anadir');
          toast(texto('ui.errorGuardar', { error: err.message }), { error: true });
          return;
        }

        // Después, el logo: si falla, la emisora ya está guardada; se recarga
        // la lista igual y solo se avisa del logo.
        let errorLogo = null;
        try {
          if (logoModo === 'url' && urlValida(logoDesdeUrlTexto)) {
            // Con una URL válida no hace falta haberla «confirmado» antes.
            await radioApi.logoDesdeUrl(id, logoDesdeUrlTexto);
          } else if (logoModo === 'subir' && logoFichero) {
            await radioApi.subirLogo(id, logoFichero);
          } else if (esEdicion && logoModo === 'auto' && logoElegido && em.logoManual) {
            // `logoElegido`: solo se quita el logo manual si el usuario eligió
            // «Automático» a propósito, no por dejarlo como venía.
            await radioApi.quitarLogo(id);
          }
        } catch (err) { errorLogo = err; }

        soltarLogoObjeto();
        close();
        await alRecargar?.();
        if (errorLogo) toast(texto('radio.avisoLogoFallo', { error: errorLogo.message }), { error: true });
      });

      if (esEdicion) {
        urlInput.value = em.url || '';
        nombreInput.value = em.nombre || '';
        carpetaInput.value = em.carpeta || '';
        arteAutomatico();
        nombreInput.focus();
      } else {
        arteAutomatico();
        urlInput.focus();
      }
      estadoCampos();

      const cs = Array.isArray(carpetas) ? carpetas : [];
      lista.innerHTML = cs.map((c) => `<option value="${esc(c)}"></option>`).join('');
    },
  });
}

// --- Importar ---------------------------------------------------------------

/* Abre «Importar»: el diálogo del `<input type=file>` que lee la lista y
 * llama a radioApi.importar(). `alRecargar` es el repintado de radio-vista. */
export function importar({ alRecargar } = {}) {
  openModal(`
    <h3 id="ri-h">${esc(texto('radio.importar'))}</h3>
    <div class="field">
      <label for="ri-fichero">${esc(texto('radio.importarFichero'))}</label>
      <input type="file" id="ri-fichero" accept=".m3u,.m3u8,.pls,.opml,.xml">
    </div>
    <div class="radio-importar-aviso" id="ri-aviso" role="status"></div>
    <div class="modal-actions">
      <button class="btn" data-act="cancelar">${esc(texto('ui.cancelar'))}</button>
      <button class="btn primary" data-act="importar" disabled>${esc(texto('radio.importar'))}</button>
    </div>
  `, {
    onOpen(modal, close) {
      modal.classList.add('radio-modal');
      const fichero = modal.querySelector('#ri-fichero');
      const aviso = modal.querySelector('#ri-aviso');
      const importarBtn = modal.querySelector('[data-act=importar]');

      modal.querySelector('[data-act=cancelar]').addEventListener('click', close);
      fichero.addEventListener('change', () => {
        importarBtn.disabled = !(fichero.files && fichero.files[0]);
        aviso.textContent = '';
      });

      importarBtn.addEventListener('click', async () => {
        const f = fichero.files && fichero.files[0];
        if (!f) return;
        if (f.size > TOPE_IMPORTAR) { aviso.textContent = texto('radio.importarErrorTamano'); return; }
        importarBtn.disabled = true;
        importarBtn.innerHTML = `<span class="giro"></span>${esc(texto('radio.guardando'))}`;
        try {
          const textoLista = await f.text();
          const resultado = await radioApi.importar(textoLista);
          aviso.textContent = resumenImportar(resultado);
          toast(resumenImportar(resultado));
          await alRecargar?.();
        } catch (err) {
          aviso.textContent = texto('radio.importarError', { error: err.message });
        } finally {
          importarBtn.disabled = false;
          importarBtn.textContent = texto('radio.importar');
        }
      });
    },
  });
}
