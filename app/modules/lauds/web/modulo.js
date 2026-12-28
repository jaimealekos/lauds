/* Módulo web de música dentro del armazón de lauds.
 *
 * Monta una sola vez la parte persistente (motor de audio, barra de
 * reproducción, cola, escenario, menús, diálogos, avisos), aporta su bloque al
 * carril y sus herramientas a la barra superior, y declara la ruta `/lauds/...`
 * cuyas vistas pinta `main.js` en `#vista-in`. */

import { I } from './js/icons.js';
import { aHash, avisar, fijarNavegador, hashActual, traducirAlmohadilla } from './js/direccion.js';

/* `#boot`, la cabecera de listas y las herramientas nacen con `display:none` en
 * línea y es app.css quien los enseña: sin la hoja cargada saldrían sin estilo. */
const HTML_PERSISTENTE = `
<div class="barra vacia" id="barra"></div>
<aside class="panel" id="panel"></aside>
<section class="escenario" id="escenario"></section>
<div class="tostadas tostadas-lauds" id="toasts"></div>
<div class="modal-root" id="modal-root"></div>
<div class="ctx-root" id="ctx-root"></div>
<div class="drag-ghost" id="drag-ghost" hidden></div>
<div id="setup" class="setup" hidden></div>
<div id="boot" class="lauds-arranque" style="display:none">
  <div class="arranque-in">
    <svg class="arranque-icono" viewBox="0 0 128 128" fill="none"><rect x="13" y="26" width="102" height="76" rx="7" stroke="currentColor" stroke-width="3.4" fill="none"/><path d="M25 40h78M25 48.5h52" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/><rect x="26" y="56" width="76" height="29" rx="4" stroke="currentColor" stroke-width="1.7" fill="none"/><circle cx="46" cy="70.5" r="10.6" stroke="currentColor" stroke-width="1.8" fill="none"/><circle cx="82" cy="70.5" r="7.4" stroke="currentColor" stroke-width="1.8" fill="none"/><circle cx="46" cy="70.5" r="3.6" stroke="currentColor" stroke-width="1.8" fill="none"/><circle cx="82" cy="70.5" r="3.6" stroke="currentColor" stroke-width="1.8" fill="none"/><path d="M56.5 69.2 74.6 66.5" stroke="currentColor" stroke-width="1.7" stroke-linecap="round"/><rect x="37" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="1.7" fill="none"/><rect x="55" y="91" width="18" height="9" rx="1.5" stroke="currentColor" stroke-width="1.7" fill="none"/><rect x="80" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="1.7" fill="none"/></svg>
    <div class="arranque-msg" id="boot-msg" data-i18n="shell.cargando">Cargando…</div>
    <div class="arranque-riel" id="boot-bar" hidden><div class="arranque-fill" id="boot-bar-fill"></div></div>
  </div>
</div>`;

const HTML_RECIENTES = `<div class="recientes-cab" id="q-recientes-cab" data-i18n="shell.buscar.recientes">Búsquedas recientes</div>
  <ul class="recientes-lista" id="q-recientes-lista" role="listbox" aria-labelledby="q-recientes-cab"></ul>`;

let contexto = null;
let nodoCarril = null;
let nodoHerramientas = null;
let moduloMain = null;
let promesaMain = null;
let hashPendiente = null;

function asegurarEnlaces() {
  const doc = globalThis.document;
  if (!doc) return;
  const cabeza = doc.head || doc.documentElement;
  if (!cabeza || typeof doc.createElement !== 'function') return;
  const buscar = typeof doc.querySelector === 'function'
    ? (selector) => doc.querySelector(selector)
    : () => null;
  if (!buscar('link[data-modulo="lauds"]')) {
    const enlace = doc.createElement('link');
    enlace.rel = 'stylesheet';
    enlace.href = '/lauds/css/app.css';
    enlace.setAttribute('data-modulo', 'lauds');
    cabeza.appendChild(enlace);
  }
  if (!buscar('link[rel="manifest"]')) {
    const manifiesto = doc.createElement('link');
    manifiesto.rel = 'manifest';
    manifiesto.href = '/lauds/manifest.webmanifest';
    cabeza.appendChild(manifiesto);
  }
}

asegurarEnlaces();

function esRutaLauds() {
  const armazon = contexto && contexto.armazon;
  if (!armazon || typeof armazon.rutaCedida !== 'function') return false;
  const ruta = armazon.rutaCedida();
  return !!(ruta && ruta.nombre === 'lauds');
}

function marcarNavActivo(nav) {
  const hash = hashActual();
  const base = hash ? (hash.slice(2).split('/')[0] || 'inicio') : '';
  const enlaces = nav && typeof nav.querySelectorAll === 'function'
    ? [...nav.querySelectorAll('.nav-item')]
    : [];
  for (const enlace of enlaces) {
    enlace.classList.toggle('on', !!base && enlace.dataset.ruta === base);
  }
}

function aplicarDatosCarril(nodo, datos) {
  const enLauds = !!(datos && datos.modulo === 'lauds');
  const cabecera = nodo.children[1];
  const lista = nodo.children[2];
  if (cabecera) cabecera.hidden = !enLauds;
  if (lista) lista.hidden = !enLauds;
  marcarNavActivo(nodo.children[0]);
}

function crearCarril() {
  const doc = globalThis.document;
  const raiz = doc.createElement('div');
  raiz.className = 'lauds-carril';

  const nav = doc.createElement('nav');
  nav.className = 'nav';
  nav.id = 'nav';
  // Hasta que lauds arranca (y pinta aquí su menú) no hay estilos suyos: fila con los del armazón.
  nav.innerHTML = `<a class="nav-item rail-fila" data-ruta="inicio" href="/lauds/" title="Inicio" data-i18n-title="app.navInicio">
      <span class="rail-icono">${I.casa}</span>
      <span class="rail-fila-t" data-i18n="app.navInicio">Inicio</span></a>`;
  raiz.appendChild(nav);

  const cabecera = doc.createElement('div');
  cabecera.className = 'rail-cab';
  cabecera.setAttribute('style', 'display:none');
  cabecera.hidden = true;
  cabecera.innerHTML = `<div class="rail-tabs" id="rail-tabs">
      <button data-lista="playlists" class="on" data-i18n="shell.playlists">Playlists</button>
      <button data-lista="colecciones" data-i18n="shell.colecciones">Colecciones</button>
    </div>
    <button class="icono-btn" id="rail-nuevo" title="Nueva playlist" data-i18n-title="shell.nuevaPlaylist" style="width:26px;height:26px">
      <svg viewBox="0 0 24 24" fill="none"><path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>
    </button>`;
  raiz.appendChild(cabecera);

  const lista = doc.createElement('div');
  lista.className = 'rail-lista';
  lista.id = 'rail-lista';
  lista.hidden = true;
  raiz.appendChild(lista);

  raiz._actualizar = (datos) => aplicarDatosCarril(raiz, datos);
  marcarNavActivo(nav);
  nodoCarril = raiz;
  return raiz;
}

function obtenerCarril() {
  return nodoCarril || crearCarril();
}

function crearHerramientas() {
  const doc = globalThis.document;
  const raiz = doc.createElement('div');
  raiz.className = 'lauds-herramientas';
  raiz.setAttribute('style', 'display:none');
  raiz.hidden = true;

  const conmutador = doc.createElement('div');
  conmutador.id = 'section-switch';
  conmutador.className = 'rail-tabs';
  raiz.appendChild(conmutador);

  const usuario = doc.createElement('button');
  usuario.className = 'usuario';
  usuario.id = 'btn-user';
  usuario.title = 'Cuenta';
  usuario.setAttribute('data-i18n-title', 'shell.cuenta');
  raiz.appendChild(usuario);

  raiz._actualizar = (datos) => {
    raiz.hidden = !(datos && datos.modulo === 'lauds');
  };
  nodoHerramientas = raiz;
  return raiz;
}

function obtenerHerramientas() {
  return nodoHerramientas || crearHerramientas();
}

function montarMarcadoPersistente(contenedor) {
  const doc = globalThis.document;
  if (!contenedor) return;
  if (typeof contenedor.querySelector === 'function' && contenedor.querySelector('#barra')) return;
  if (typeof contenedor.insertAdjacentHTML === 'function') {
    contenedor.insertAdjacentHTML('beforeend', HTML_PERSISTENTE);
  } else {
    contenedor.innerHTML = (contenedor.innerHTML || '') + HTML_PERSISTENTE;
  }
  if (!doc) return;
  const q = doc.getElementById('q');
  if (!q || !q.parentNode) return;
  let esc = doc.getElementById('q-esc');
  if (!esc) {
    esc = doc.createElement('kbd');
    esc.className = 'q-esc';
    esc.id = 'q-esc';
    esc.hidden = true;
    esc.textContent = 'esc';
    q.parentNode.insertBefore(esc, q.nextSibling);
  }
  if (!doc.getElementById('q-recientes')) {
    const recientes = doc.createElement('div');
    recientes.className = 'recientes';
    recientes.id = 'q-recientes';
    recientes.hidden = true;
    recientes.innerHTML = HTML_RECIENTES;
    q.parentNode.insertBefore(recientes, esc.nextSibling);
  }
}

function mostrarErrorArranque(error) {
  const doc = globalThis.document;
  if (!doc) return;
  const boot = doc.getElementById('boot');
  if (!boot) return;
  boot.hidden = false;
  if (boot.classList) boot.classList.remove('fuera');
  const mensaje = doc.getElementById('boot-msg');
  if (mensaje) mensaje.textContent = error && error.message ? error.message : String(error || '');
}

function cargarMain(ctx) {
  if (promesaMain) return promesaMain;
  promesaMain = import('./js/main.js')
    .then(async (mod) => {
      moduloMain = mod;
      const pendiente = hashPendiente;
      hashPendiente = null;
      const arranque = mod.iniciar({
        t: ctx && ctx.t,
        esRutaLauds,
        fijarEstadisticas: (disponibles) => {
          const armazon = ctx && ctx.armazon;
          if (armazon && armazon.fijarEstadisticasMusica) armazon.fijarEstadisticasMusica(disponibles);
        },
      });
      if (pendiente !== null) mod.mostrar(pendiente);
      await arranque;
      return mod;
    })
    .catch((error) => {
      promesaMain = null;
      mostrarErrorArranque(error);
      console.error('lauds: no se pudo arrancar el módulo:', error);
      return null;
    });
  return promesaMain;
}

function mostrarLauds(hash) {
  if (moduloMain && typeof moduloMain.mostrar === 'function') {
    moduloMain.mostrar(hash);
    return;
  }
  hashPendiente = hash;
}

function ocultarLauds() {
  hashPendiente = null;
  if (moduloMain && typeof moduloMain.ocultar === 'function') moduloMain.ocultar();
}

function traducirAlmohadillaActual() {
  const loc = globalThis.location;
  if (!loc) return null;
  const hash = loc.hash;
  const destino = traducirAlmohadilla(loc.pathname, hash);
  if (!destino) return null;
  const historia = globalThis.history;
  if (historia && typeof historia.replaceState === 'function') {
    historia.replaceState(historia.state, '', destino);
  }
  return hash;
}

function busquedaDe(params) {
  if (!params) return '';
  if (typeof params === 'string') {
    if (!params) return '';
    return params.startsWith('?') ? params : `?${params}`;
  }
  if (typeof params.toString === 'function') {
    const cadena = params.toString();
    return cadena ? `?${cadena}` : '';
  }
  return '';
}

// El tamaño de tarjeta lo lleva el armazón: las rutas de lauds no tienen lista ni
// orden que elegir y aquí solo se aplica la clase de tarjetas compactas que usan las rejillas de lauds.
const TAM_COMPACTO = 124;

// El título lo lleva la barra de reproducción (lo que suena); sin lauds arrancado, «lauds».
function tituloDeLauds() {
  return moduloMain && typeof moduloMain.titulo === 'function' ? moduloMain.titulo() : 'lauds';
}

// lauds no usa el rótulo de la segunda fila: sin vaciarlo, queda el de la vista anterior.
function quitarMigas(ctx) {
  if (ctx && ctx.armazon && typeof ctx.armazon.fijarMigas === 'function') ctx.armazon.fijarMigas([]);
}

function controlesDeTarjeta(ctx) {
  if (!ctx || !ctx.armazon || typeof ctx.armazon.fijarControles !== 'function') return;
  const tamano = Number(ctx.tamano);
  ctx.armazon.fijarControles(null);
  if (Number.isFinite(tamano)) {
    globalThis.document.documentElement.classList.toggle('tarjetas-compactas', tamano < TAM_COMPACTO);
  }
}

let abriendoAcerca = false;

export default {
  id: 'lauds',

  persistente(contenedor, ctx) {
    contexto = ctx;
    montarMarcadoPersistente(contenedor);
    obtenerCarril();
    obtenerHerramientas();
    fijarNavegador((url, opciones) => ctx.navegar(url, {
      reemplazar: !!(opciones && opciones.reemplazar),
    }));
    cargarMain(ctx);
  },

  /* Lo espera la ventana de carga de la app; un fallo ya lo enseña cargarMain. */
  cargado() {
    return cargarMain(contexto);
  },

  retenerRecarga() {
    if (!moduloMain || typeof moduloMain.sonando !== 'function') return false;
    return !!moduloMain.sonando();
  },

  async acerca(boton) {
    /* Un segundo clic mientras carga, o con la ventana ya abierta, la apilaría. */
    if (abriendoAcerca || document.documentElement.classList.contains('lauds-acerca')) return;
    abriendoAcerca = true;
    try {
      await cargarMain(contexto);
      const { abrirAcerca } = await import('./js/acerca.js');
      const { leerAjustes } = await import('./js/config.js');
      /* La ventana enseña los módulos encendidos. Sin sesión de Plex (401) no hay
       * ajustes que leer y ella misma lo dice; cualquier otro fallo es un error. */
      let fallo = false;
      try {
        await leerAjustes();
      } catch (error) {
        fallo = error.status !== 401;
        if (fallo) console.error('Acerca de: no se pudieron leer los módulos activos:', error);
      }
      abrirAcerca(boton, { fallo });
    } finally {
      abriendoAcerca = false;
    }
  },

  rutas: [{
    nombre: 'lauds',
    analizar(pathname, params) {
      const hash = aHash(pathname, busquedaDe(params));
      return hash === null ? null : { nombre: 'lauds', hash };
    },
    montar(contenedor, ruta, ctx) {
      if (ctx) contexto = ctx;
      const antiguo = traducirAlmohadillaActual();
      mostrarLauds(antiguo !== null ? antiguo : (ruta && ruta.hash));
      quitarMigas(contexto);
      controlesDeTarjeta(contexto);
      return {
        actualizarRuta(r) {
          const corregido = traducirAlmohadillaActual();
          mostrarLauds(corregido !== null ? corregido : (r && r.hash));
          controlesDeTarjeta(contexto);
          avisar();
        },
        desmontar() { ocultarLauds(); },
      };
    },
    titulo() {
      return tituloDeLauds();
    },
    clase: 'lauds-activo',
    buscador: { placeholder: 'lauds.shell.buscar.placeholder' },
  }],

  aportaciones: {
    carril(_ctx, datos) {
      const nodo = obtenerCarril();
      nodo._actualizar(datos);
      return nodo;
    },
    'barra.herramientas'(_ctx, datos) {
      const nodo = obtenerHerramientas();
      nodo._actualizar(datos);
      return nodo;
    },
  },
};
