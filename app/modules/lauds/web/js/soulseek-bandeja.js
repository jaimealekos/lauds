// Soulseek: el grupo de la barra superior (piloto, ficha y los tres enlaces a
// #/descargas). Mitad viva del módulo soulseek-barra; contrato:
// docs/modulos/soulseek-barra.md. Las piezas puras viven en soulseek-filas.js.
// Se monta una vez y se actualiza en el sitio: el arco del anillo necesita su
// `<circle>` vivo para la transición.

import { soulseekAhora } from './soulseek-estado.js';
import { resumenAnillo, resumenProcesar, puntoPiloto, textoConexion } from './soulseek-formato.js';
import { htmlGrupo, htmlFicha, htmlAnillo, htmlContador, htmlPendientes, pestanaDeHash } from './soulseek-filas.js';
import { conexionOcupada, soltarSiCambio, conectar as conectarSoulseek, desconectar as desconectarSoulseek } from './soulseek-conexion.js';
import { irACarpeta } from './soulseek-procesar.js';
import { texto } from './idiomas.js';
import { esc, fmtNum } from './fmt.js';
import { I } from './icons.js';
import { alCambiar, hashActual } from './direccion.js';

const MS_ABRIR = 150;
const MS_CERRAR = 300;

let grupo = null;
let montado = false;
let oyentesMontados = false;
let oyentesFicha = false;
let oyentesPend = false;
let fijada = false;
let punteroDentro = false;
let focoFicha = null;
const ultimosP = new WeakMap();
let abrirTimer = null;
let cerrarTimer = null;
let abrirPendTimer = null;
let cerrarPendTimer = null;
/* Mientras se devuelve el foco a Procesar, su `focus` no debe reabrir la
 * ventanita que se acaba de cerrar con Esc. */
let focoSilencioso = false;
/* El último resumen de Procesar pintado: dice si hay carpetas pendientes. */
let procesarResumen = null;

const ahoraHash = () => hashActual();
const pestanaActual = () => pestanaDeHash(ahoraHash());
const elPiloto = () => (grupo && grupo.querySelector ? grupo.querySelector('#sk-piloto') : null);
const elFicha = () => (grupo && grupo.querySelector ? grupo.querySelector('#sk-ficha') : null);
const elPend = () => (grupo && grupo.querySelector ? grupo.querySelector('#sk-pend') : null);
const elProcesar = () => (grupo && grupo.querySelector ? grupo.querySelector('.sk-barra-btn[data-sk-ir="procesar"]') : null);
const enGrupo = (nodo) => !!(grupo && nodo && grupo.contains && grupo.contains(nodo));

// ------------------------------------------------------------------ montaje

/* Inserta el grupo como PRIMER hijo de `.lauds-herramientas` y engancha los oyentes de
 * documento. Idempotente: llamarlo dos veces no duplica el grupo ni los
 * oyentes. */
export function montarBandeja() {
  if (!montado) {
    const contenedor = document.querySelector('.lauds-herramientas');
    if (!contenedor) return;
    const foto = soulseekAhora();
    const creado = document.createElement('div');
    creado.className = 'sk-barra-grupo';
    creado.id = 'sk-barra-grupo';
    creado.setAttribute('role', 'group');
    creado.setAttribute('aria-label', texto('soulseek.barra.grupo'));
    creado.hidden = true;
    creado.innerHTML = htmlGrupo({
      estado: foto.estado,
      resumen: resumenAnillo(foto.estado, foto.trabajos, foto.vistoHasta),
      procesar: resumenProcesar(foto.trabajos),
      pestana: pestanaActual(),
    });
    contenedor.insertBefore(creado, contenedor.firstChild);
    grupo = creado;
    montado = true;
  }
  asegurarOyentes();
  pintarBarra(soulseekAhora());
}

function asegurarOyentes() {
  if (!grupo) return;
  if (!oyentesMontados) {
    document.addEventListener('lauds:soulseek', alSoulseek);
    document.addEventListener('keydown', alTeclaDoc, true);
    document.addEventListener('pointerdown', alPunteroDoc, true);
    if (typeof window !== 'undefined' && window.addEventListener) {
      alCambiar(alHash);
    }
    grupo.addEventListener('click', alClicGrupo);
    grupo.addEventListener('focusin', alFocoDentro);
    grupo.addEventListener('focusout', alFocoFuera);
    grupo.addEventListener('pointerenter', () => { punteroDentro = true; });
    grupo.addEventListener('pointerleave', () => { punteroDentro = false; });
    oyentesMontados = true;
  }
  if (!oyentesFicha) {
    const piloto = elPiloto();
    const ficha = elFicha();
    if (piloto && ficha) {
      piloto.addEventListener('pointerenter', alEntrarPiloto);
      piloto.addEventListener('pointerleave', alSalirPiloto);
      piloto.addEventListener('keydown', alTeclaPiloto);
      ficha.addEventListener('pointerenter', alEntrarFicha);
      ficha.addEventListener('pointerleave', alSalirFicha);
      oyentesFicha = true;
    }
  }
  if (!oyentesPend) {
    const boton = elProcesar();
    const pend = elPend();
    if (boton && pend) {
      boton.addEventListener('pointerenter', alEntrarProcesar);
      boton.addEventListener('pointerleave', alSalirProcesar);
      boton.addEventListener('focus', alFocoProcesar);
      pend.addEventListener('pointerenter', alEntrarPend);
      pend.addEventListener('pointerleave', alSalirPend);
      oyentesPend = true;
    }
  }
}

// ------------------------------------------------------------------- pintura

function etiquetaPiloto(estado, resumen, procesar) {
  const estadoTexto = textoConexion(estado).texto;
  const movil = typeof matchMedia === 'function' && matchMedia('(max-width: 900px)').matches;
  if (!movil) return texto('soulseek.barra.piloto', { estado: estadoTexto });
  return texto('soulseek.barra.abrir', {
    estado: estadoTexto,
    transferencias: resumen.dato || procesar.etiqueta || texto('soulseek.barra.transferencias'),
  });
}

/* El anillo se construye una sola vez y luego se actualiza en el sitio: si se
 * recreara con innerHTML, el `<circle>` del arco sería nuevo en cada sondeo y
 * su transición de `stroke-dasharray` no correría nunca. */
function pintarAnillo(nodo, resumen, base, contador, etiquetado = true) {
  if (!nodo) return;
  const clases = (resumen.clases || []).filter(Boolean).join(' ');
  nodo.className = `${base}${clases ? ` ${clases}` : ''}`;
  if (etiquetado) {
    nodo.setAttribute('aria-label', resumen.etiqueta);
    nodo.setAttribute('title', resumen.etiqueta);
  }
  const arco = nodo.querySelector && nodo.querySelector('.sk-anillo-arco');
  if (!arco) {
    nodo.innerHTML = htmlAnillo({ ...resumen, contador });
  } else {
    /* Si el progreso global baja (un trabajo nuevo entra), el arco salta a su
     * valor sin animarse hacia atrás: un fotograma sin transición. Cada nodo
     * guarda su último progreso: Compartir uno solo falsearía el salto. */
    const ultimoP = ultimosP.get(nodo);
    if (ultimoP != null && resumen.p < ultimoP && arco.style) {
      arco.style.transition = 'none';
      const restaurar = () => { arco.style.transition = ''; };
      if (typeof requestAnimationFrame === 'function') requestAnimationFrame(restaurar);
      else restaurar();
    }
    arco.setAttribute('stroke-dasharray', `${resumen.p} 100`);
    actualizarContador(nodo, contador);
  }
  ultimosP.set(nodo, resumen.p);
}

function actualizarContador(nodo, contador) {
  const caja = nodo.querySelector && nodo.querySelector('.sk-anillo-n');
  if (!caja) return;
  const tipo = contador && contador.tipo;
  caja.className = `sk-anillo-n num${tipo === 'ok' ? ' ok' : tipo === 'mal' ? ' mal' : ''}`;
  caja.innerHTML = !contador
    ? ''
    : tipo === 'ok'
      ? I.check
      : tipo === 'mal'
        ? '!'
        : esc(contador.texto != null ? String(contador.texto) : fmtNum(contador.n));
}

function actualizarPestana() {
  if (!grupo || !grupo.querySelectorAll) return;
  const abierta = pestanaActual();
  for (const enlace of grupo.querySelectorAll('[data-sk-ir]')) {
    if (enlace.getAttribute('data-sk-ir') === abierta) enlace.setAttribute('aria-current', 'page');
    else enlace.removeAttribute('aria-current');
  }
}

function pintarBarra(foto) {
  if (!grupo) return null;
  const resumen = resumenAnillo(foto.estado, foto.trabajos, foto.vistoHasta);
  const procesar = resumenProcesar(foto.trabajos);
  procesarResumen = procesar;
  grupo.hidden = !resumen.visible;
  if (grupo.hidden) cerrarPend(false);

  const piloto = elPiloto();
  if (piloto) {
    const punto = piloto.querySelector && piloto.querySelector('.sk-semaforo');
    if (punto) punto.className = `sk-semaforo ${conexionOcupada() ? 'va' : puntoPiloto(foto.estado)}`;
    piloto.setAttribute('aria-label', etiquetaPiloto(foto.estado, resumen, procesar));
    const ficha = elFicha();
    piloto.setAttribute('aria-expanded', ficha && !ficha.hidden ? 'true' : 'false');
  }

  pintarAnillo(
    grupo.querySelector && grupo.querySelector('.sk-barra-btn[data-sk-ir="transferencias"]'),
    resumen, 'icono-btn sk-barra-btn sk-anillo', resumen.contador,
  );
  pintarAnillo(
    grupo.querySelector && grupo.querySelector('.sk-piloto-descarga'),
    resumen, 'sk-piloto-descarga sk-anillo', resumen.contador || procesar.contador, false,
  );

  const procesarBtn = elProcesar();
  if (procesarBtn) {
    procesarBtn.setAttribute('aria-label', procesar.etiqueta);
    procesarBtn.setAttribute('title', procesar.etiqueta);
    const caja = procesarBtn.querySelector && procesarBtn.querySelector('.sk-anillo-n');
    if (caja) actualizarContador(procesarBtn, procesar.contador);
    else procesarBtn.innerHTML = `${I.mover}${htmlContador(procesar.contador)}`;
  }

  actualizarPestana();
  if (elFicha() && !elFicha().hidden) pintarFicha(foto);
  if (elPend() && !elPend().hidden) pintarPend(foto);
  return resumen;
}

function marcaFoco(nodo) {
  return {
    sk: nodo.getAttribute && nodo.getAttribute('data-sk'),
    ir: nodo.getAttribute && nodo.getAttribute('data-sk-ir'),
    href: nodo.getAttribute && nodo.getAttribute('href'),
  };
}

/* Repinta la ficha en el sitio conservando el foco por `data-sk`/`data-sk-ir`
 * o, si no, por el href del enlace que lo tenía. */
function pintarFicha(foto) {
  const ficha = elFicha();
  if (!ficha || ficha.hidden) return;
  const activo = document.activeElement;
  /* Repintar con innerHTML se lleva por delante el elemento con foco y su
   * focusout; el foco se recuerda en `focoFicha` desde `focusin`. */
  const foco = (activo && ficha.contains && ficha.contains(activo))
    ? marcaFoco(activo)
    : focoFicha;
  ficha.innerHTML = htmlFicha(foto.estado, {
    ocupada: conexionOcupada(),
    pestana: pestanaActual(),
    resumen: resumenAnillo(foto.estado, foto.trabajos, foto.vistoHasta),
    procesar: resumenProcesar(foto.trabajos),
  });
  if (!foco) return;
  /* Solo se recoloca si el repintado dejó el foco en el body: si sigue en otro
   * mando del grupo (Buscar, Transferencias, Procesar), no se le roba. */
  const caido = document.activeElement;
  if (caido && caido !== document.body && caido !== document.documentElement) return;
  let objetivo = null;
  if (foco.sk) objetivo = ficha.querySelector(`[data-sk="${foco.sk}"]`);
  if (!objetivo && foco.ir) objetivo = ficha.querySelector(`[data-sk-ir="${foco.ir}"]`);
  if (!objetivo && foco.href) objetivo = ficha.querySelector(`[href="${foco.href}"]`);
  /* El botón ocupado (Conectar/Desconectar) nace `disabled` sin `data-sk`: si
   * no hay equivalente, el foco va a la ficha para que siga abierta. */
  if (!objetivo) {
    ficha.setAttribute('tabindex', '-1');
    objetivo = ficha;
  }
  if (objetivo.focus) objetivo.focus();
}

// ------------------------------------------------------------- abrir/cerrar

function abrirFicha(fijar) {
  const ficha = elFicha();
  const piloto = elPiloto();
  if (!ficha || !piloto) return;
  cerrarPend(false);
  clearTimeout(abrirTimer);
  clearTimeout(cerrarTimer);
  abrirTimer = null;
  cerrarTimer = null;
  fijada = !!fijar;
  if (ficha.hidden) {
    ficha.hidden = false;
    pintarFicha(soulseekAhora());
  }
  piloto.setAttribute('aria-expanded', 'true');
}

function cerrarFicha(devolverFoco) {
  const ficha = elFicha();
  const piloto = elPiloto();
  clearTimeout(abrirTimer);
  clearTimeout(cerrarTimer);
  abrirTimer = null;
  cerrarTimer = null;
  fijada = false;
  focoFicha = null;
  if (ficha) ficha.hidden = true;
  if (piloto) piloto.setAttribute('aria-expanded', 'false');
  if (devolverFoco && piloto && piloto.focus) piloto.focus();
}

function alternarPiloto() {
  const ficha = elFicha();
  if (!ficha) return;
  if (ficha.hidden) abrirFicha(true);
  else if (!fijada) fijada = true;
  else cerrarFicha(true);
}

// ------------------------------------------------- carpetas por procesar

/* Repinta el interior de la ventanita. Si se queda sin pendientes, la cierra:
 * no hay nada que enseñar. Devuelve si sigue habiendo filas. */
function pintarPend(foto) {
  const pend = elPend();
  if (!pend) return false;
  const html = htmlPendientes(foto.trabajos);
  if (!html) {
    cerrarPend(false);
    return false;
  }
  /* Cada sondeo llega aquí: sin cambios no se toca el DOM, y si cambia se
   * devuelve el foco a la misma fila (o a «y N más») para no cerrar la
   * ventanita por el focusout del repintado. */
  if (html === pend.dataset.html) return true;
  const activo = document.activeElement;
  const enfocada = activo && pend.contains && pend.contains(activo)
    ? (activo.getAttribute('data-sk-proc') || (activo.classList.contains('sk-pend-mas') ? 'mas' : null))
    : null;
  pend.innerHTML = html;
  pend.dataset.html = html;
  if (enfocada) {
    const objetivo = enfocada === 'mas'
      ? pend.querySelector('.sk-pend-mas')
      : pend.querySelector(`[data-sk-proc="${CSS.escape(enfocada)}"]`);
    (objetivo || elProcesar() || pend).focus();
  }
  return true;
}

/* Abre la ventanita de pendientes: solo con carpetas y con la ficha del piloto
 * cerrada (son hermanas, nunca a la vez). */
function abrirPend() {
  if (!grupo || grupo.hidden) return;
  if (!procesarResumen || !procesarResumen.n) return;
  const ficha = elFicha();
  if (ficha && !ficha.hidden) return;
  const pend = elPend();
  const boton = elProcesar();
  if (!pend || !boton) return;
  clearTimeout(abrirPendTimer);
  clearTimeout(cerrarPendTimer);
  abrirPendTimer = null;
  cerrarPendTimer = null;
  if (pend.hidden) {
    if (!pintarPend(soulseekAhora())) return;
    pend.hidden = false;
  }
  boton.setAttribute('aria-describedby', 'sk-pend-t');
}

function cerrarPend(devolverFoco) {
  const pend = elPend();
  const boton = elProcesar();
  clearTimeout(abrirPendTimer);
  clearTimeout(cerrarPendTimer);
  abrirPendTimer = null;
  cerrarPendTimer = null;
  if (pend) pend.hidden = true;
  if (boton) boton.removeAttribute('aria-describedby');
  if (devolverFoco && boton && boton.focus) {
    focoSilencioso = true;
    boton.focus();
    focoSilencioso = false;
  }
}

// ------------------------------------------------------------------ oyentes

function alSoulseek(e) {
  const foto = (e && e.detail) || soulseekAhora();
  // Antes de pintar: si no, la barra se queda «Desconectando…» hasta el
  // siguiente sondeo (30 s en reposo).
  soltarSiCambio(foto);
  const resumen = pintarBarra(foto);
  if (!resumen || !resumen.visible) cerrarFicha(false);
}

function alHash() {
  pintarBarra(soulseekAhora());
}

function alClicGrupo(e) {
  const destino = e.target;
  if (!destino || !destino.closest) return;
  /* Un enlace de pendientes (una fila o «y N más»): cierra la ventanita. Una
   * fila deja además su id para que la pestaña Procesar lleve el foco a esa
   * carpeta. El href navega solo. */
  const enPend = destino.closest('#sk-pend a[href]');
  if (enPend) {
    cerrarPend(false);
    const fila = enPend.closest('[data-sk-proc]');
    const id = fila && fila.getAttribute('data-sk-proc');
    if (id != null) irACarpeta(id);
    return;
  }
  if (destino.closest('#sk-piloto')) {
    alternarPiloto();
    return;
  }
  const marca = destino.closest('[data-sk]');
  const accion = marca && marca.getAttribute && marca.getAttribute('data-sk');
  if (accion === 'conectar') {
    /* El estado en vuelo se pinta ya: la marca es síncrona antes del primer
     * await, así que la ficha enseña el spinner sin esperar al sondeo. */
    const peticion = conectarSoulseek();
    pintarFicha(soulseekAhora());
    peticion.then(() => pintarFicha(soulseekAhora()));
    return;
  }
  if (accion === 'desconectar') {
    const peticion = desconectarSoulseek({
      alTerminar: () => setTimeout(() => pintarFicha(soulseekAhora()), 0),
    });
    pintarFicha(soulseekAhora());
    peticion.then(() => pintarFicha(soulseekAhora()));
    return;
  }
  if (destino.closest('a[href]')) cerrarFicha(false);
}

function alTeclaPiloto(e) {
  if (e.key !== 'Enter' && e.key !== ' ') return;
  if (e.preventDefault) e.preventDefault();
  abrirFicha(true);
  const ficha = elFicha();
  const objetivo = ficha && ficha.querySelector && ficha.querySelector('.sk-ficha-acc [data-sk], .sk-ficha-acc a[href]');
  if (objetivo && objetivo.focus) objetivo.focus();
}

function alTeclaDoc(e) {
  if (e.key !== 'Escape') return;
  if (!enGrupo(document.activeElement)) return;
  const ficha = elFicha();
  if (ficha && !ficha.hidden) {
    cerrarFicha(true);
    return;
  }
  const pend = elPend();
  if (pend && !pend.hidden) cerrarPend(true);
}

function alPunteroDoc(e) {
  if (!fijada) return;
  if (enGrupo(e.target)) return;
  cerrarFicha(false);
}

function alFocoDentro(e) {
  const ficha = elFicha();
  if (!ficha || ficha.hidden) return;
  focoFicha = e.target && ficha.contains && ficha.contains(e.target) ? marcaFoco(e.target) : null;
}

/* El focusout puede venir de un repintado con innerHTML (Chromium/WebView2),
 * así que la decisión se toma en el siguiente turno: si el puntero sigue en el
 * grupo o hay algo con foco dentro, la ficha se queda. */
function alFocoFuera() {
  if (typeof setTimeout !== 'function') return;
  setTimeout(() => {
    if (punteroDentro) return;
    if (enGrupo(document.activeElement)) return;
    const ficha = elFicha();
    if (ficha && !ficha.hidden) cerrarFicha(false);
    const pend = elPend();
    if (pend && !pend.hidden) cerrarPend(false);
  }, 0);
}

function alEntrarPiloto() {
  clearTimeout(cerrarTimer);
  cerrarTimer = null;
  const ficha = elFicha();
  if (!ficha || !ficha.hidden) return;
  clearTimeout(abrirTimer);
  abrirTimer = setTimeout(() => {
    abrirTimer = null;
    abrirFicha(false);
  }, MS_ABRIR);
}

function alSalirPiloto() {
  clearTimeout(abrirTimer);
  abrirTimer = null;
  programarCierre();
}

function alEntrarFicha() {
  clearTimeout(abrirTimer);
  clearTimeout(cerrarTimer);
  abrirTimer = null;
  cerrarTimer = null;
}

function alSalirFicha() {
  programarCierre();
}

function programarCierre() {
  if (fijada) return;
  clearTimeout(cerrarTimer);
  cerrarTimer = setTimeout(() => {
    cerrarTimer = null;
    cerrarFicha(false);
  }, MS_CERRAR);
}

function alEntrarProcesar() {
  clearTimeout(cerrarPendTimer);
  cerrarPendTimer = null;
  const pend = elPend();
  if (!pend || !pend.hidden) return;
  clearTimeout(abrirPendTimer);
  abrirPendTimer = setTimeout(() => {
    abrirPendTimer = null;
    abrirPend();
  }, MS_ABRIR);
}

function alSalirProcesar() {
  clearTimeout(abrirPendTimer);
  abrirPendTimer = null;
  programarCierrePend();
}

/* Al recibir el foco (tabulador), la ventanita abre sin espera. */
function alFocoProcesar() {
  if (focoSilencioso) return;
  const pend = elPend();
  if (!pend || !pend.hidden) return;
  abrirPend();
}

function alEntrarPend() {
  clearTimeout(abrirPendTimer);
  clearTimeout(cerrarPendTimer);
  abrirPendTimer = null;
  cerrarPendTimer = null;
}

function alSalirPend() {
  programarCierrePend();
}

function programarCierrePend() {
  clearTimeout(cerrarPendTimer);
  cerrarPendTimer = setTimeout(() => {
    cerrarPendTimer = null;
    cerrarPend(false);
  }, MS_CERRAR);
}
