// Soulseek: las piezas puras de la barra y de la vista #/descargas (el grupo
// del piloto con sus tres enlaces, la ficha de estado y las filas de trabajo).
// Todo el HTML de §1–§4 del contrato soulseek-barra.md, la vista de
// soulseek-grafico.md §H, el reparto en secciones y las cuentas de tiempo; sin
// DOM ni store.js. Se apoya en soulseek-formato.js.

import { texto, plural } from './idiomas.js';
import { esc, fmtNum, PASO_ARIA } from './fmt.js';
import { I } from './icons.js';
import { lineaEstado, barraDe, textoConexion, delanteDe, puntoPiloto, resumenAnillo, resumenProcesar } from './soulseek-formato.js';
import { esActivo, esPorProcesar, PESTANAS_DESCARGAS, tonoDeTrabajo, inicialDeTrabajo } from './soulseek-utiles.js';
import { partesRelativas } from './edicion-utiles.js';
import { unir } from './rutas.js';
import { href } from './direccion.js';

const ESTADOS_TERMINADOS = ['listo', 'fallido', 'cancelado'];
const ESTADOS_CON_CANCELAR = ['en-cola', 'conectando', 'esperando', 'descargando'];
const PRIORIDAD_TERMINADA = { fallido: 0, cancelado: 0, listo: 1 };
const SEPARADOR_RUTA = ' › ';
const RUTA_BUSCAR = '#/descargas/buscar';
const RUTA_TRANSFERENCIAS = '#/descargas/transferencias';
const RUTA_PROCESAR = '#/descargas/procesar';
const RUTAS_PESTANA = { buscar: RUTA_BUSCAR, transferencias: RUTA_TRANSFERENCIAS, procesar: RUTA_PROCESAR };
const MAX_PENDIENTES = 8;

// ------------------------------------------------------------ anillo (§G.1)

/* La insignia de un botón: cifra, «!» de error o el check de terminado. La
 * cifra puede venir ya formateada (`texto`) para el «99+» de Procesar. */
export function htmlContador(contador) {
  if (!contador) return '<span class="sk-anillo-n num" aria-hidden="true"></span>';
  if (contador.tipo === 'ok') return `<span class="sk-anillo-n num ok" aria-hidden="true">${I.check}</span>`;
  if (contador.tipo === 'mal') return '<span class="sk-anillo-n num mal" aria-hidden="true">!</span>';
  const valor = contador.texto != null ? String(contador.texto) : fmtNum(contador.n);
  return `<span class="sk-anillo-n num" aria-hidden="true">${esc(valor)}</span>`;
}

/* El interior del botón #sk-anillo: el arco con su progreso, el icono de
 * descargar y el contador. El aria-label y el title los pone el módulo del DOM
 * con `resumen.etiqueta`; aquí no se repiten. */
export function htmlAnillo(resumen) {
  const r = resumen || {};
  const p = Math.max(0, Math.min(100, Math.round(r.p || 0)));
  return `<svg class="sk-anillo-svg" viewBox="0 0 24 24" aria-hidden="true"><circle class="sk-anillo-pista" cx="12" cy="12" r="9.75"/><circle class="sk-anillo-arco" cx="12" cy="12" r="9.75" pathLength="100" stroke-dasharray="${p} 100"/></svg>${I.descargar}${htmlContador(r.contador)}`;
}

// ------------------------------------------------------------- tiempo

/* El `aria-valuenow` de una barra: el porcentaje redondeado hacia abajo a
 * PASO_ARIA, para no repintar de 10 en 10. */
export function ariaValor(p) {
  const n = Number(p) || 0;
  return Math.min(100, Math.max(0, Math.floor(n / PASO_ARIA) * PASO_ARIA));
}

// ------------------------------------------------------------- reparto

/* La pestaña Transferencias en tres listas: lo que se está bajando, lo que
 * espera «Procesar» (el más viejo arriba) y lo terminado.
 * En terminadas, fallidas y canceladas primero (más nuevas arriba), después
 * las listas (también de la más nueva a la más vieja). */
export function seccionesDescargas(trabajos) {
  const lista = trabajos || [];
  const marcha = lista.filter(esActivo);
  const porProcesar = lista.filter(esPorProcesar).sort((a, b) => (a.creado || 0) - (b.creado || 0));
  const terminadas = lista
    .filter((t) => ESTADOS_TERMINADOS.includes(t.estado))
    .sort((a, b) => {
      const pa = PRIORIDAD_TERMINADA[a.estado] ?? 2;
      const pb = PRIORIDAD_TERMINADA[b.estado] ?? 2;
      if (pa !== pb) return pa - pb;
      return (b.terminado || b.creado || 0) - (a.terminado || a.creado || 0);
    });
  return { marcha, porProcesar, terminadas };
}

// ------------------------------------------------------------- anuncios

/* Los textos de los cambios de estado de un sondeo al siguiente: un trabajo
 * que pasa a listo o a fallido. Sin cambio, sin texto. */
export function anuncio(antes, ahora) {
  const previos = new Map((antes || []).map((t) => [t.id, t]));
  const salida = [];
  for (const t of (ahora || [])) {
    const previo = previos.get(t.id);
    if (!previo || previo.estado === t.estado) continue;
    if (t.estado === 'listo') salida.push(texto('soulseek.trabajo.anuncioListo', { disco: t.disco || '' }));
    else if (t.estado === 'fallido') salida.push(texto('soulseek.trabajo.anuncioFallo', { disco: t.disco || '' }));
  }
  return salida;
}

// ------------------------------------------------------------- filas

function rutaRelativa(ruta, raices) {
  return partesRelativas(ruta, raices || []).join(SEPARADOR_RUTA);
}

function rutaDe(trabajo, raices) {
  // Un trabajo suelto aún no tiene destino: se enseña la carpeta de la red.
  if (!trabajo.rutaFinal && !trabajo.destino) return (trabajo.fuente && trabajo.fuente.carpeta) || '';
  return rutaRelativa(trabajo.rutaFinal || unir(trabajo.destino || '/', trabajo.nombreCarpeta), raices);
}

function hrefTrabajo(trabajo) {
  if (trabajo.estado === 'listo' && trabajo.claveDisco) return href(`#/album/${esc(trabajo.claveDisco)}`);
  if (trabajo.estado === 'por-procesar') return href(RUTA_PROCESAR);
  if (trabajo.estado === 'fallido' || trabajo.estado === 'cancelado') return href(RUTA_TRANSFERENCIAS);
  return trabajo.rgmbid ? href(`#/descargar/disco/${esc(trabajo.rgmbid)}`) : href(RUTA_TRANSFERENCIAS);
}

function barraHtml(trabajo) {
  const b = barraDe(trabajo);
  if (!b.tipo) return '';
  const etiqueta = esc(trabajo.disco || '');
  if (b.tipo === 'progreso') {
    return `<div class="sk-barra" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="${ariaValor(b.p)}" aria-label="${etiqueta}"><i style="width:${b.p}%"></i></div>`;
  }
  if (b.tipo === 'llena') {
    return `<div class="sk-barra hecha" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="100" aria-label="${etiqueta}"><i style="width:100%"></i></div>`;
  }
  if (b.tipo === 'indeterminada') {
    return `<div class="sk-barra indeterminada" role="progressbar" aria-label="${etiqueta}"><i></i></div>`;
  }
  return `<div class="sk-barra vacia" role="progressbar" aria-valuemin="0" aria-valuemax="100" aria-valuenow="0" aria-label="${etiqueta}"><i></i></div>`;
}

/* Un botón de icono con su etiqueta (aria-label y title iguales). */
function botonIcono(accion, clave, icono, datos) {
  const etiqueta = esc(texto(clave, datos));
  return `<button class="icono-btn" data-sk="${accion}" aria-label="${etiqueta}" title="${etiqueta}">${icono}</button>`;
}

function botonQuitar() {
  return botonIcono('trabajo-quitar', 'soulseek.trabajo.quitar', I.x);
}

function accionesTrabajo(trabajo) {
  if (ESTADOS_CON_CANCELAR.includes(trabajo.estado)) {
    const etiqueta = esc(texto('soulseek.trabajo.cancelarDe', { disco: trabajo.disco || '' }));
    return `<button class="icono-btn" data-sk="trabajo-cancelar" aria-label="${etiqueta}" title="${etiqueta}">${I.x}</button>`;
  }
  if (trabajo.estado === 'listo') {
    const reproducir = trabajo.claveDisco
      ? `<button class="btn primary" data-play="album:${esc(trabajo.claveDisco)}">${I.play}<span>${esc(texto('soulseek.trabajo.reproducir'))}</span></button>`
      : `<button class="btn primary" data-sk="trabajo-play" disabled title="${esc(texto('soulseek.trabajo.sinPlex'))}">${I.play}<span>${esc(texto('soulseek.trabajo.reproducir'))}</span></button>`;
    return `${reproducir}${botonQuitar()}`;
  }
  if (trabajo.estado === 'por-procesar') {
    return `<a class="btn primary" href="${href(RUTA_PROCESAR)}">${esc(texto('soulseek.trabajo.procesar'))}</a>`;
  }
  if (trabajo.estado === 'fallido') {
    const destino = trabajo.rgmbid ? href(`#/descargar/disco/${esc(trabajo.rgmbid)}`) : href(RUTA_TRANSFERENCIAS);
    const otra = `<a class="btn" href="${destino}">${esc(texto('soulseek.trabajo.otraFuente'))}</a>`;
    return `<button class="btn" data-sk="trabajo-reintentar">${I.refrescar}<span>${esc(texto('soulseek.trabajo.reintentar'))}</span></button>${otra}${botonQuitar()}`;
  }
  if (trabajo.estado === 'cancelado') {
    return `<button class="btn" data-sk="trabajo-reintentar">${I.refrescar}<span>${esc(texto('soulseek.trabajo.reintentar'))}</span></button>${botonQuitar()}`;
  }
  return '';
}

function arteHtml(objeto) {
  return objeto.caratula ? `<img alt="" src="${esc(objeto.caratula)}">` : distintivoHtml(objeto);
}

/* K.2: el cuadro de color con la inicial de una descarga sin carátula. Mismo
 * en Transferencias y en Procesar (T22). */
export function distintivoHtml(objeto) {
  const inicial = inicialDeTrabajo(objeto);
  const contenido = inicial ? `<span>${esc(inicial)}</span>` : I.disco;
  return `<span class="sk-distintivo tono-${tonoDeTrabajo(objeto)}">${contenido}</span>`;
}

function anioHtml(objeto) {
  // El año tal cual: nada de separador de miles (2.012 no; 2012).
  return Number(objeto.anio) > 0 ? ` · <span class="num">${esc(String(objeto.anio))}</span>` : '';
}

/* §H.2: la fila <li> de un trabajo. `corto` acorta la línea de «descargando»
 * en pantallas estrechas. */
export function htmlTrabajo(trabajo, { delante = 0, raices = [], corto = false, senalada = false } = {}) {
  const t = trabajo || {};
  const estado = lineaEstado(t, { delante, corto, raices });
  const clases = ['sk-trabajo'];
  if (t.estado === 'fallido') clases.push('fallido');
  else if (t.estado === 'listo') clases.push('listo');
  else if (esActivo(t)) clases.push('activo');
  else if (t.estado === 'por-procesar') clases.push('por-procesar');
  if (senalada) clases.push('senalada');
  const id = t.id != null ? ` id="t-${esc(t.id)}"` : '';
  const href = hrefTrabajo(t);
  return `<li class="${clases.join(' ')}"${id}>
  <a class="sk-trabajo-arte" href="${href}" tabindex="-1" aria-hidden="true">${arteHtml(t)}</a>
  <div class="sk-trabajo-txt">
    <a class="sk-trabajo-t" href="${href}">${esc(t.disco || '')}</a>
    <div class="sk-sub">${esc(t.artista || '')}${anioHtml(t)}</div>
    <p class="sk-trabajo-estado">${estado.html}</p>
    ${barraHtml(t)}
    <div class="sk-ruta">${esc(texto('soulseek.trabajo.de', { usuario: (t.fuente && t.fuente.usuario) || '', carpeta: rutaDe(t, raices) }))}</div>
  </div>
  <div class="sk-trabajo-acc">${accionesTrabajo(t)}</div>
</li>`;
}

// ------------------------------------------------------------- conexión

/* El control de conexión de la cabecera de Transferencias (T26): un botón (o
 * un enlace a Configuración) con el punto de estado, el texto y el verbo. */
export function controlConexion(estado) {
  const c = textoConexion(estado);
  const atributos = `class="sk-conexion" data-sk="conexion" data-accion="${esc(c.accion)}" aria-label="${esc(c.etiqueta)}" title="${esc(c.texto)}"${c.ocupado ? ' aria-disabled="true" aria-busy="true"' : ''}`;
  const marca = c.ocupado
    ? `<i class="sk-punto va" aria-hidden="true"></i>`
    : `<i class="sk-punto${c.punto ? ` ${c.punto}` : ''}" aria-hidden="true"></i>`;
  const verbo = c.accion && !c.ocupado ? `<span class="sk-conexion-verbo">${esc(c.verbo)}</span>` : '';
  const cuerpo = `${marca}<span class="sk-conexion-estado">${esc(c.corto)}</span>${verbo}`;
  return c.enlace
    ? `<a ${atributos} href="${href('#/config/modulos')}">${cuerpo}</a>`
    : `<button ${atributos} type="button">${cuerpo}</button>`;
}

function accionConexion(estado) {
  const c = textoConexion(estado);
  return c.conectar
    ? `<button class="btn" data-sk="conectar">${esc(texto('soulseek.conexion.conectar'))}</button>`
    : `<a class="ed-enlace" href="${href('#/config/modulos')}">${esc(texto('soulseek.busca.configuracion'))}</a>`;
}

// ------------------------------------------- grupo de la barra y ficha (§3–§4)

/* La pestaña de #/descargas en la que se está, o null si no se está en
 * ninguna. La usan los enlaces del grupo y del nav de la ficha para su
 * aria-current. */
export function pestanaDeHash(hash) {
  if (typeof hash !== 'string') return null;
  const coincidencia = /^#\/descargas\/(\w+)/.exec(hash);
  return coincidencia && PESTANAS_DESCARGAS.includes(coincidencia[1]) ? coincidencia[1] : null;
}

const actual = (pestana, activa) => (pestana === activa ? ' aria-current="page"' : '');

/* El texto corto de la ficha: el usuario cuando hay conexión, el estado en
 * vuelo mientras dura una petición y el corto de siempre en el resto. */
function cortoFicha(estado, ocupada) {
  if (ocupada === 'desconectar') return texto('soulseek.conexion.desconectando');
  if (ocupada === 'conectar') return texto('soulseek.conexion.conectando');
  if (estado && estado.conexion === 'conectado') return texto('soulseek.barra.conectado');
  return textoConexion(estado).corto;
}

/* El botón de acción de la ficha según la conexión (§4.1). */
function accionFicha(estado, ocupada) {
  if (ocupada) return { tipo: 'busy', clave: `soulseek.conexion.${ocupada === 'desconectar' ? 'desconectando' : 'conectando'}` };
  const conexion = (estado && estado.conexion) || '';
  if (conexion === 'reintentando') return { tipo: 'busy', clave: 'soulseek.conexion.reintentando' };
  if (conexion === 'credenciales' || conexion === 'sin-cuenta') return { tipo: 'config' };
  if (conexion === 'conectado' || conexion === 'conectando') return { tipo: 'desconectar' };
  return { tipo: 'conectar' };
}

function htmlAccionFicha(estado, ocupada) {
  const accion = accionFicha(estado, ocupada);
  if (accion.tipo === 'busy') {
    return `<button class="btn sk-ficha-btn" type="button" disabled aria-busy="true"><span class="spinner" aria-hidden="true"></span>${esc(texto(accion.clave))}</button>`;
  }
  if (accion.tipo === 'config') {
    return `<a class="btn primary" href="${href('#/config/modulos')}">${esc(texto('soulseek.conexion.irConfig'))}</a>`;
  }
  if (accion.tipo === 'conectar') {
    return `<button class="btn primary" type="button" data-sk="conectar">${esc(texto('soulseek.conexion.conectar'))}</button>`;
  }
  return `<button class="btn sk-ficha-btn" type="button" data-sk="desconectar">${esc(texto('soulseek.conexion.desconectar'))}</button>`;
}

function enlaceFicha(seccion, pestana, dato) {
  const activo = actual(pestana, seccion);
  return `<a href="${href(RUTAS_PESTANA[seccion])}" data-sk-ir="${seccion}"${activo}>${I[seccion === 'buscar' ? 'buscar' : seccion === 'transferencias' ? 'descargar' : 'mover']}<span class="sk-ficha-ir-t">${esc(texto(`soulseek.pestana.${seccion}`))}</span>${dato ? `<span class="sk-ficha-ir-n num" aria-hidden="true">${esc(dato)}</span>` : ''}</a>`;
}

/* El interior de la ficha del piloto (§4.1). El módulo del DOM pone el
 * contenedor `.sk-ficha` con su role, su id y su `hidden`. */
export function htmlFicha(estado, { ocupada = null, pestana = null, resumen = null, procesar = null } = {}) {
  const c = textoConexion(estado);
  const r = resumen || resumenAnillo(estado, [], 0);
  const p = procesar || resumenProcesar([]);
  const accion = accionFicha(estado, ocupada);
  const punto = ocupada ? 'va' : puntoPiloto(estado);
  const modo = estado && estado.modo === 'hitrun' ? 'soulseek.cfg.modoHitrun' : 'soulseek.cfg.modoSiempre';
  const configuracion = accion.tipo === 'config'
    ? ''
    : `<a class="ed-enlace" href="${href('#/config/modulos')}">${esc(texto('soulseek.conexion.irConfig'))}</a>`;
  return `<header class="sk-ficha-cab">
    <h2 class="sk-ficha-t" id="sk-ficha-t">${esc(texto('soulseek.barra.grupo'))}</h2>
    <span class="sk-ficha-corto"><i class="sk-punto ${punto}" aria-hidden="true"></i>${esc(cortoFicha(estado, ocupada))}</span>
  </header>
  <p class="sk-ficha-texto">${esc(c.texto)}</p>
  <dl class="sk-ficha-datos">
    <dt>${esc(texto('soulseek.cfg.modo'))}</dt><dd>${esc(texto(modo))}</dd>
    <dt>${esc(texto('soulseek.barra.usuario'))}</dt><dd>${esc((estado && estado.usuario) || '—')}</dd>
  </dl>
  <div class="sk-ficha-acc">${htmlAccionFicha(estado, ocupada)}${configuracion}</div>
  <nav class="sk-ficha-ir" aria-label="${esc(texto('soulseek.panel.ir'))}">
    ${enlaceFicha('buscar', pestana, '')}
    ${enlaceFicha('transferencias', pestana, r.dato)}
    ${enlaceFicha('procesar', pestana, p.dato)}
  </nav>`;
}

/* El interior del grupo de la barra (§1): piloto, ficha y los tres enlaces.
 * `pestana` solo marca el enlace de la ruta abierta. */
export function htmlGrupo({ estado, resumen, procesar, pestana = null } = {}) {
  const r = resumen || resumenAnillo(estado, [], 0);
  const p = procesar || resumenProcesar([]);
  const c = textoConexion(estado);
  const punto = puntoPiloto(estado);
  const clasesAnillo = ['sk-anillo', ...(r.clases || [])].join(' ');
  const contadorPiloto = r.contador || p.contador;
  return `<button class="sk-piloto" id="sk-piloto" type="button" aria-haspopup="dialog" aria-expanded="false" aria-controls="sk-ficha" aria-label="${esc(texto('soulseek.barra.piloto', { estado: c.texto }))}">
    <span class="sk-semaforo ${punto}" aria-hidden="true"><i class="sk-luz rojo"></i><i class="sk-luz ambar"></i><i class="sk-luz verde"></i></span>
    <span class="sk-piloto-descarga ${clasesAnillo}" aria-hidden="true">${htmlAnillo({ ...r, contador: contadorPiloto })}</span>
  </button>
  <div class="sk-ficha" id="sk-ficha" role="dialog" aria-labelledby="sk-ficha-t" tabindex="-1" hidden>${htmlFicha(estado, { pestana, resumen: r, procesar: p })}</div>
  <a class="icono-btn sk-barra-btn" data-sk-ir="buscar" href="${href(RUTAS_PESTANA.buscar)}"${actual(pestana, 'buscar')} aria-label="${esc(texto('soulseek.barra.buscar'))}" title="${esc(texto('soulseek.barra.buscar'))}">${I.buscar}</a>
  <a class="icono-btn sk-barra-btn ${clasesAnillo}" data-sk-ir="transferencias" href="${href(RUTAS_PESTANA.transferencias)}"${actual(pestana, 'transferencias')} aria-label="${esc(r.etiqueta)}" title="${esc(r.etiqueta)}">${htmlAnillo(r)}</a>
  <a class="icono-btn sk-barra-btn" data-sk-ir="procesar" href="${href(RUTAS_PESTANA.procesar)}"${actual(pestana, 'procesar')} aria-label="${esc(p.etiqueta)}" title="${esc(p.etiqueta)}">${I.mover}${htmlContador(p.contador)}</a>
  <div class="sk-pend" id="sk-pend" role="region" aria-labelledby="sk-pend-t" hidden></div>`;
}

// ------------------------------------------- carpetas por procesar (§G.4)

/* El último tramo de una ruta, con los dos separadores (Windows y Unix). */
function ultimoTramo(ruta) {
  const partes = String(ruta || '').split(/[\\/]/).filter(Boolean);
  return partes.length ? partes[partes.length - 1] : '';
}

/* El interior de la ventanita de pendientes (§1): el recuento, hasta ocho
 * carpetas por procesar (las más viejas primero, como la pestaña) y «y N más».
 * Con cero pendientes no devuelve nada: la ventanita no llega a abrirse. */
export function htmlPendientes(trabajos) {
  const lista = (trabajos || []).filter(esPorProcesar).sort((a, b) => (a.creado || 0) - (b.creado || 0));
  if (!lista.length) return '';
  const visibles = lista.slice(0, MAX_PENDIENTES);
  const filas = visibles.map((t) => {
    const disco = t.disco || ultimoTramo(t.fuente && t.fuente.carpeta);
    const artista = t.artista ? `<span class="sk-pend-a">${esc(t.artista)}</span>` : '';
    return `<li><a href="${href(RUTA_PROCESAR)}" data-sk-proc="${esc(String(t.id))}"><span class="sk-pend-d">${esc(disco)}</span>${artista}</a></li>`;
  }).join('');
  const resto = lista.length - visibles.length;
  const mas = resto > 0
    ? `<a class="sk-pend-mas" href="${href(RUTA_PROCESAR)}">${esc(plural('soulseek.barra.pendientesMas', resto))}</a>`
    : '';
  return `<p class="sk-pend-t" id="sk-pend-t">${esc(texto('soulseek.barra.pendientesT', { n: fmtNum(lista.length) }))}</p>
  <ul class="sk-pend-lista">${filas}</ul>
  ${mas}`;
}

// ------------------------------------------------------------- pestañas

/* El rótulo de una pestaña; la de Procesar lleva el contador de pendientes
 * («Procesar · 2») cuando hay alguno. */
export function rotuloPestana(pestana, pendientes) {
  const rotulo = texto(`soulseek.pestana.${pestana}`);
  return pestana === 'procesar' && pendientes > 0 ? `${rotulo} · ${fmtNum(pendientes)}` : rotulo;
}

/* La barra de pestañas de #/descargas: tres enlaces; la activa lleva
 * aria-current. */
export function htmlPestanas({ activa, pendientes = 0 } = {}) {
  const enlaces = PESTANAS_DESCARGAS.map((p) => {
    const actual = p === activa;
    return `<a class="sk-pestana${actual ? ' activa' : ''}" data-pestana="${p}" href="${href(`#/descargas/${p}`)}"${actual ? ' aria-current="page"' : ''}>${esc(rotuloPestana(p, pendientes))}</a>`;
  }).join('');
  return `<nav class="sk-pestanas" aria-label="${esc(texto('soulseek.pestana.nav'))}">${enlaces}</nav>`;
}

// ------------------------------------------------------------- vista (§H.1)

/* La pestaña Transferencias completa: hero con recuentos y limpiar, banda de
 * sin conexión, las secciones y el vacío total. */
export function htmlVistaDescargas({ estado, trabajos, raices, senalada } = {}) {
  const lista = trabajos || [];
  const { marcha, porProcesar, terminadas } = seccionesDescargas(lista);
  const meta = [
    esc(texto('soulseek.vista.enMarcha', { n: fmtNum(marcha.length) })),
    esc(plural('soulseek.vista.terminadas', terminadas.length)),
    controlConexion(estado),
  ].join(' · ');
  const hero = `<div class="hero" style="padding:38px 0 14px">
  <div class="hero-txt">
    <div class="hero-tipo"><span class="rotulo">${esc(texto('soulseek.vista.tipo'))}</span></div>
    <h1 class="hero-h1">${esc(texto('soulseek.vista.titulo'))}</h1>
    <div class="hero-meta">${meta}</div>
  </div>
  <button class="accion sk-hero-accion" type="button" data-sk="limpiar"${terminadas.length ? '' : ' disabled'}>${I.escoba}<span>${esc(texto('soulseek.vista.limpiar'))}</span></button>
</div>`;
  const sinConexion = estado && estado.conexion !== 'conectado';
  const aviso = sinConexion && marcha.length
    ? `<div class="ed-aviso oro">${I.aviso}<span>${esc(texto('soulseek.vista.sinConexion'))}</span>${accionConexion(estado)}</div>`
    : '';
  if (!marcha.length && !porProcesar.length && !terminadas.length) {
    return `${hero}${aviso}<div class="nada"><p>${esc(texto('soulseek.vista.vacio'))}</p><p class="sk-sub">${esc(texto('soulseek.vista.vacioAyuda'))}</p><a class="accion" href="${href('#/descargar/nuevo')}">${I.mas}<span>${esc(texto('soulseek.entrar.anadirArtista'))}</span></a></div>`;
  }
  const secMarcha = marcha.length
    ? `<section class="seccion" aria-labelledby="sk-h-marcha">
  <div class="seccion-cab"><h2 class="seccion-h2" id="sk-h-marcha">${esc(texto('soulseek.vista.secMarcha'))}</h2><span class="sk-sub num">${esc(fmtNum(marcha.length))}</span></div>
  <ul class="sk-trabajos">${marcha.map((t) => htmlTrabajo(t, { delante: delanteDe(marcha, t), raices, corto: false, senalada: t.id === senalada })).join('')}</ul>
</section>`
    : '';
  const secPorProcesar = porProcesar.length
    ? `<section class="seccion" aria-labelledby="sk-h-procesar">
  <div class="seccion-cab"><h2 class="seccion-h2" id="sk-h-procesar">${esc(texto('soulseek.vista.secPorProcesar'))}</h2><span class="sk-sub num">${esc(fmtNum(porProcesar.length))}</span></div>
  <ul class="sk-trabajos">${porProcesar.map((t) => htmlTrabajo(t, { raices, corto: false, senalada: t.id === senalada })).join('')}</ul>
</section>`
    : '';
  const secTerminadas = terminadas.length
    ? `<section class="seccion" aria-labelledby="sk-h-hechas">
  <div class="seccion-cab"><h2 class="seccion-h2" id="sk-h-hechas">${esc(texto('soulseek.vista.secTerminadas'))}</h2></div>
  <ul class="sk-trabajos">${terminadas.map((t) => htmlTrabajo(t, { raices, corto: false, senalada: t.id === senalada })).join('')}</ul>
</section>`
    : '';
  return `${hero}${aviso}${secMarcha}${secPorProcesar}${secTerminadas}`;
}
