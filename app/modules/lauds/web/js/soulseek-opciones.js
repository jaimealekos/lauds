/* Tarjeta «Soulseek» de la pantalla de configuración (sección «Módulos»):
 * interruptor, estado de la conexión, cuenta y las cuatro opciones
 *. El HTML y las validaciones son puros;
 * el DOM se toca solo en `rellenarSoulseek` y `engancharSoulseek`.
 *
 * La contraseña nunca se pinta ni se guarda en el navegador: el campo se
 * vacía tras guardar y el servidor conserva la suya si no se manda otra. */

import { soulseekApi } from './soulseek-api.js';
import { textoConexion } from './soulseek-formato.js';
import { carpetaAutomatica } from './soulseek-utiles.js';
import { soulseekAhora, refrescarSoulseek, mirando, soltarMirando } from './soulseek-estado.js';
import { ajustesAhora, guardarAjustes, repintarModulos } from './config.js';
import { interruptor, toast, confirmModal } from './ui.js';
import { texto, plural } from './idiomas.js';
import { I } from './icons.js';
import { esc } from './fmt.js';
import { alCambiar, hashActual, href } from './direccion.js';

export const PUERTO_MINIMO = 1024;
export const PUERTO_MAXIMO = 65535;
export const MINUTOS_MINIMO = 1;
export const MINUTOS_MAXIMO = 120;
export const SEGUNDOS_MINIMO = 5;
export const SEGUNDOS_MAXIMO = 120;

const PUERTO_POR_DEFECTO = 2234;
const MODO_POR_DEFECTO = 'siempre';
const MINUTOS_POR_DEFECTO = 5;
const SEGUNDOS_POR_DEFECTO = 20;
const MODOS = [
  ['siempre', 'soulseek.cfg.modoSiempre'],
  ['hitrun', 'soulseek.cfg.modoHitrun'],
];
const CALIDAD_POR_DEFECTO = 'flacPreferido';
const CALIDADES = [
  ['flac', 'soulseek.cfg.calidadFlac'],
  ['flacPreferido', 'soulseek.cfg.calidadPreferido'],
  ['cualquiera', 'soulseek.cfg.calidadCualquiera'],
];
const RX_CONTRASENA = /contraseña|password/i;
const RX_CONTROL = /[\u0000-\u001f\u007f]/;

/* El aviso de responsabilidad solo sale al pasar de apagado a encendido: al
 * apagar, o al entrar en la pantalla, no se vuelve a pedir. */
export function pideAvisoSoulseek(anterior, siguiente) {
  return siguiente === true && anterior !== true;
}

export function avisoSoulseek() {
  return {
    title: texto('soulseek.aviso.titulo'),
    message: texto('soulseek.aviso.cuerpo'),
    okLabel: texto('soulseek.aviso.aceptar'),
  };
}

function confirmarSoulseek() {
  return confirmModal(avisoSoulseek());
}

/* Enciende o apaga el módulo. Encender pide confirmación; cancelar devuelve el
 * interruptor a apagado y no llama al servidor. Los errores del PUT se avisan
 * con la tostada de siempre y el interruptor vuelve a lo que estaba guardado.
 * Exportada para poder probarla con dobles, sin modal ni red. */
export async function cambiarSoulseek(input, {
  anterior,
  confirmar = confirmarSoulseek,
  guardar = guardarAjustes,
  alGuardar = (nuevos) => repintarModulos(nuevos, 'modulo-soulseek'),
  alFallar = (err) => toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true }),
} = {}) {
  const antes = anterior === undefined
    ? !!(ajustesAhora() && ajustesAhora().soulseekActivo)
    : !!anterior;
  const activo = !!input.checked;
  if (pideAvisoSoulseek(antes, activo)) {
    const aceptado = await confirmar();
    if (!aceptado) {
      input.checked = false;
      if (input.focus) input.focus();
      return { guardado: false, cancelado: true };
    }
  }
  input.disabled = true;
  try {
    const nuevos = await guardar({ soulseekActivo: activo });
    if (alGuardar) alGuardar(nuevos);
    return { guardado: true, ajustes: nuevos };
  } catch (err) {
    input.checked = !activo;
    if (input.focus) input.focus();
    if (alFallar) alFallar(err);
    return { guardado: false, error: err };
  } finally {
    input.disabled = false;
  }
}

// Campo de texto -> ajuste que guarda, validación y clave del texto de error.
const CAMPOS = {
  'cfg-sk-puerto': { ajuste: 'soulseekPuerto', error: (v) => errorDePuerto(v), valor: (v) => Number(v) },
  'cfg-sk-minutos': { ajuste: 'soulseekMinutosInactividad', error: (v) => errorDeMinutos(v), valor: (v) => Number(v) },
  'cfg-sk-segundos': { ajuste: 'soulseekSegundosBusqueda', error: (v) => errorDeSegundos(v), valor: (v) => Number(v) },
  'cfg-sk-carpeta': { ajuste: 'soulseekCarpetaDescargas', error: (v) => errorDeCarpeta(v), valor: (v) => v.trim() },
};

// ------------------------------------------------------------------- puro

export function errorDePuerto(valor) {
  const t = String(valor == null ? '' : valor).trim();
  const n = Number(t);
  return /^\d+$/.test(t) && n >= PUERTO_MINIMO && n <= PUERTO_MAXIMO ? null : 'soulseek.cfg.puertoError';
}

export function errorDeCarpeta(valor) {
  const t = String(valor == null ? '' : valor).trim();
  return t === '' || (t.startsWith('/') && !RX_CONTROL.test(t)) ? null : 'soulseek.cfg.carpetaError';
}

export function errorDeMinutos(valor) {
  const t = String(valor == null ? '' : valor).trim();
  const n = Number(t);
  return /^\d+$/.test(t) && n >= MINUTOS_MINIMO && n <= MINUTOS_MAXIMO ? null : 'soulseek.cfg.minutosError';
}

export function errorDeSegundos(valor) {
  const t = String(valor == null ? '' : valor).trim();
  const n = Number(t);
  return /^\d+$/.test(t) && n >= SEGUNDOS_MINIMO && n <= SEGUNDOS_MAXIMO ? null : 'soulseek.cfg.segundosError';
}

/* Interior de `.sk-cfg-estado`. Sin estado todavía, «Conectando…». */
export function pintarEstadoCfg(estado) {
  const datos = textoConexion(estado || { conexion: 'conectando' });
  const activos = (estado && estado.activos) || 0;
  const enlace = activos > 0
    ? `<a class="ed-enlace" href="${href('#/descargas/transferencias')}">${esc(plural('soulseek.cfg.enCurso', activos))}</a>` : '';
  const conectar = datos.conectar
    ? `<button class="btn sk-conectar" type="button">${esc(texto('soulseek.conexion.conectar'))}</button>` : '';
  const desconectar = datos.desconectar
    ? `<button class="btn sk-desconectar" type="button">${esc(texto('soulseek.conexion.desconectar'))}</button>` : '';
  return `<span class="sk-estado"><span class="sk-punto ${datos.punto}"></span>${esc(datos.texto)}</span>${enlace}${conectar}${desconectar}`;
}

function filaOpcion(claveEtiqueta, claveAyuda, control, id, extra = '') {
  const etiqueta = id
    ? `<label class="config-etiqueta" for="${id}">${esc(texto(claveEtiqueta))}</label>`
    : `<div class="config-etiqueta">${esc(texto(claveEtiqueta))}</div>`;
  return `
        <div class="modulo-opcion"${extra}>
          <div class="config-texto">
            ${etiqueta}
            <div class="config-ayuda">${esc(texto(claveAyuda))}</div>
          </div>
          ${control}
        </div>`;
}

function campoTexto(id, clase, valor, extra) {
  return `<div class="field sk-cfg-valor"><input type="text" class="sk-cfg-campo ${clase}" id="${id}" value="${esc(valor)}" spellcheck="false" aria-invalid="false" aria-describedby="${id}-error" ${extra}><div class="campo-error" id="${id}-error" role="alert" hidden></div></div>`;
}

/* El campo de minutos: un número y el «min» detrás, con su aviso debajo. */
function campoMinutos(valor) {
  return `<div class="field sk-cfg-valor sk-cfg-min"><span class="sk-cfg-min-fila"><input type="number" class="sk-cfg-campo num" id="cfg-sk-minutos" min="${MINUTOS_MINIMO}" max="${MINUTOS_MAXIMO}" step="1" value="${esc(valor)}" inputmode="numeric" aria-invalid="false" aria-describedby="cfg-sk-minutos-error"><span class="sk-cfg-unidad">${esc(texto('soulseek.cfg.minutosUnidad'))}</span></span><div class="campo-error" id="cfg-sk-minutos-error" role="alert" hidden></div></div>`;
}

/* El campo de segundos de búsqueda: mismo aspecto que el de minutos. */
function campoSegundos(valor) {
  return `<div class="field sk-cfg-valor sk-cfg-min"><span class="sk-cfg-min-fila"><input type="number" class="sk-cfg-campo num" id="cfg-sk-segundos" min="${SEGUNDOS_MINIMO}" max="${SEGUNDOS_MAXIMO}" step="1" value="${esc(valor)}" inputmode="numeric" aria-invalid="false" aria-describedby="cfg-sk-segundos-error"><span class="sk-cfg-unidad">${esc(texto('soulseek.cfg.segundosUnidad'))}</span></span><div class="campo-error" id="cfg-sk-segundos-error" role="alert" hidden></div></div>`;
}

function opcionesCuenta() {
  return `
        <div class="modulo-opcion sk-cfg-estado" aria-live="polite">${pintarEstadoCfg(null)}</div>
        <div class="modulo-opcion sk-cfg-cuenta">
          <div class="config-texto">
            <div class="config-etiqueta">${esc(texto('soulseek.cfg.cuenta'))}</div>
            <div class="config-ayuda">${esc(texto('soulseek.cfg.cuentaAyuda'))}</div>
          </div>
          <div class="sk-cuenta">
            <div class="field"><label for="cfg-sk-usuario">${esc(texto('soulseek.cfg.usuario'))}</label><input type="text" id="cfg-sk-usuario" autocomplete="off" spellcheck="false"></div>
            <div class="field"><label for="cfg-sk-clave">${esc(texto('soulseek.cfg.contrasena'))}</label><input type="password" id="cfg-sk-clave" autocomplete="new-password" aria-describedby="cfg-sk-clave-error" aria-invalid="false"><div class="campo-error" id="cfg-sk-clave-error" role="alert" hidden></div></div>
            <div class="sk-cuenta-botones">
              <button class="btn" type="button" data-sk="probar">${esc(texto('soulseek.cfg.probar'))}</button>
              <button class="btn primary" type="button" data-sk="guardar" disabled>${esc(texto('soulseek.cfg.guardar'))}</button>
            </div>
            <p class="sk-cuenta-res" role="status"></p>
          </div>
        </div>`;
}

/* Cuenta y las cuatro opciones; solo con el módulo encendido. */
function opcionesTarjeta(a, raices) {
  const calidad = a.soulseekCalidad || CALIDAD_POR_DEFECTO;
  const select = `<select class="campo-select" id="cfg-sk-calidad">${CALIDADES.map(([valor, clave]) =>
    `<option value="${valor}"${valor === calidad ? ' selected' : ''}>${esc(texto(clave))}</option>`).join('')}</select>`;
  const modo = a.soulseekModo || MODO_POR_DEFECTO;
  const selectModo = `<select class="campo-select" id="cfg-sk-modo">${MODOS.map(([valor, clave]) =>
    `<option value="${valor}"${valor === modo ? ' selected' : ''}>${esc(texto(clave))}</option>`).join('')}</select>`;
  const minutos = campoMinutos(a.soulseekMinutosInactividad || MINUTOS_POR_DEFECTO);
  const segundos = campoSegundos(a.soulseekSegundosBusqueda || SEGUNDOS_POR_DEFECTO);
  const oculto = modo === 'hitrun' ? '' : ' hidden';
  const etiquetar = interruptor('cfg-sk-etiquetas', { activo: a.soulseekEtiquetar !== false, etiqueta: texto('soulseek.cfg.etiquetas') });
  const puerto = `<div class="sk-puerto">${campoTexto('cfg-sk-puerto', 'num', a.soulseekPuerto || PUERTO_POR_DEFECTO, 'inputmode="numeric"')}<button class="btn" type="button" data-sk="puerto">${esc(texto('soulseek.cfg.puertoComprobar'))}</button><p class="sk-puerto-res" role="status"></p></div>`;
  const carpeta = campoTexto('cfg-sk-carpeta', 'ruta', a.soulseekCarpetaDescargas || '',
    `placeholder="${esc(carpetaAutomatica(raices))}"`);
  return `
      <div class="modulo-opciones-in">${opcionesCuenta()}${filaOpcion('soulseek.cfg.modo', 'soulseek.cfg.modoAyuda', selectModo, 'cfg-sk-modo')}${filaOpcion('soulseek.cfg.minutos', 'soulseek.cfg.minutosAyuda', minutos, 'cfg-sk-minutos', ` id="fila-cfg-sk-minutos"${oculto}`)}${filaOpcion('soulseek.cfg.calidad', 'soulseek.cfg.calidadAyuda', select, 'cfg-sk-calidad')}${filaOpcion('soulseek.cfg.segundos', 'soulseek.cfg.segundosAyuda', segundos, 'cfg-sk-segundos')}${filaOpcion('soulseek.cfg.etiquetas', 'soulseek.cfg.etiquetasAyuda', etiquetar)}${filaOpcion('soulseek.cfg.puerto', 'soulseek.cfg.puertoAyuda', puerto, 'cfg-sk-puerto')}${filaOpcion('soulseek.cfg.carpeta', 'soulseek.cfg.carpetaAyuda', carpeta, 'cfg-sk-carpeta')}
      </div>`;
}

/* La tarjeta entera. Apagada, sin opciones (no se ocultan, no se pintan). */
export function tarjetaSoulseek(ajustes, { raices = [] } = {}) {
  const a = ajustes || {};
  const activo = !!a.soulseekActivo;
  const opciones = activo ? opcionesTarjeta(a, raices) : '';
  return `<div class="modulo${activo ? ' activo' : ''}" id="modulo-soulseek">
      <div class="config-fila modulo-cab">
        <span class="modulo-icono">${I.descargar}</span>
        <div class="config-texto">
          <div class="config-etiqueta">${esc(texto('soulseek.modulo.nombre'))}</div>
          <div class="config-ayuda">${esc(texto('soulseek.modulo.ayuda'))}</div>
        </div>
        ${interruptor('cfg-modulo-soulseek', { activo, etiqueta: texto('soulseek.modulo.nombre') })}
      </div>
      <div class="modulo-opciones" id="modulo-soulseek-opciones">${opciones}
      </div>
    </div>`;
}

// -------------------------------------------------------------------- DOM

const porId = (id) => document.getElementById(id);

// Último HTML escrito en cada caja de estado: el sondeo llega cada pocos
// segundos y repintar igual destruiría el botón «Conectar» (foco y spinner).
const htmlPintado = new WeakMap();

function pintarEstadoEnPantalla(estado, forzar = false) {
  const caja = document.querySelector('.sk-cfg-estado');
  if (!caja) return;
  const html = pintarEstadoCfg(estado);
  if (!forzar && htmlPintado.get(caja) === html) return;
  htmlPintado.set(caja, html);
  caja.innerHTML = html;
}

function resultado(clase, html) {
  const p = document.querySelector('.sk-cuenta-res');
  if (!p) return;
  p.className = `sk-cuenta-res${clase ? ` ${clase}` : ''}`;
  p.innerHTML = html;
}

/* Tras guardar la cuenta, el resultado sigue al estado real: conectado en
 * verde; login rechazado o expulsión, el motivo en rojo. */
function actualizarResultadoCuenta(estado) {
  const conexion = estado && estado.conexion;
  if (conexion === 'conectando' || conexion === 'reintentando') {
    huboCambio = true;
    // Ya es un estado posterior al guardado: el motivo en curso, mientras llega el final.
    resultado('ok', `${I.check} ${esc(textoConexion(estado).texto)}`);
  } else if (conexion === 'conectado') {
    // Un «conectado» anterior al guardado (misma sesión vieja) no termina la espera.
    if (!huboCambio) return;
    esperandoCuenta = false;
    resultado('ok', `${I.check} ${esc(textoConexion(estado).texto)}`);
  } else if (conexion === 'credenciales' || conexion === 'expulsado' || conexion === 'caido') {
    esperandoCuenta = false;
    resultado('mal', esc(textoConexion(estado).texto));
  }
}

const botonProbar = () => document.querySelector('[data-sk="probar"]');
const botonGuardar = () => document.querySelector('[data-sk="guardar"]');

// Lo último que el servidor confirmó como cuenta guardada (para exigir
// contraseña cuando el usuario escrito cambia) y si se está esperando a que el
// estado real cuente cómo fue el login.
let usuarioGuardado = '';
let esperandoCuenta = false;
let huboCambio = false;

/* Con un usuario escrito distinto del guardado la contraseña deja de ser
 * opcional: la marca y devuelve false mientras falte. */
function revisarContrasena() {
  const usuario = porId('cfg-sk-usuario');
  const clave = porId('cfg-sk-clave');
  if (!usuario || !clave) return true;
  const campo = clave.closest('.field');
  const aviso = campo && campo.querySelector('.campo-error');
  const mensaje = texto('soulseek.cfg.usuarioCambiado');
  const falta = !!usuarioGuardado && usuario.value.trim() !== usuarioGuardado && clave.value === '';
  if (falta) {
    if (campo) campo.classList.add('error');
    if (aviso) { aviso.hidden = false; aviso.textContent = mensaje; }
  } else if (aviso && aviso.textContent === mensaje) {
    // Solo retira este aviso; un fallo de prueba en el mismo campo se conserva.
    if (campo) campo.classList.remove('error');
    aviso.hidden = true;
    aviso.textContent = '';
  }
  clave.setAttribute('aria-invalid', falta ? 'true' : 'false');
  return !falta;
}

function ajustarGuardar() {
  const usuario = porId('cfg-sk-usuario');
  const boton = botonGuardar();
  const probar = botonProbar();
  const puede = revisarContrasena();
  const vacio = !usuario || usuario.value.trim() === '';
  if (boton) boton.disabled = vacio || !puede;
  if (probar) probar.disabled = !puede;
}

function ponerContrasenaGuardada(guardada) {
  const clave = porId('cfg-sk-clave');
  if (!clave) return;
  clave.value = '';
  if (guardada) clave.placeholder = texto('soulseek.cfg.guardada');
  else clave.removeAttribute('placeholder');
}

/* Rellena la cuenta y el estado de la tarjeta. Sin la tarjeta encendida no hace nada. */
export async function rellenarSoulseek() {
  const usuario = porId('cfg-sk-usuario');
  if (!usuario) { soltarMirando('config'); return; }
  mirando('config');
  pintarEstadoEnPantalla(soulseekAhora().estado);
  refrescarSoulseek();
  try {
    const cuenta = await soulseekApi.cuenta();
    usuarioGuardado = cuenta.usuario || '';
    if (!usuario.value) usuario.value = cuenta.usuario || '';
    ponerContrasenaGuardada(!!cuenta.hayContrasena);
  } catch (err) {
    resultado('mal', esc(err.message));
  }
  ajustarGuardar();
}

async function probar() {
  const boton = botonProbar();
  const guardar = botonGuardar();
  const clave = porId('cfg-sk-clave');
  const original = boton.innerHTML;
  boton.disabled = true;
  guardar.disabled = true;
  boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.cfg.probando'))}`;
  clave.closest('.field').classList.remove('error');
  esperandoCuenta = false;
  resultado('', '');
  try {
    const res = await soulseekApi.probar(porId('cfg-sk-usuario').value.trim(), clave.value);
    if (res.ok) resultado('ok', `${I.check} ${esc(texto('soulseek.cfg.pruebaBien'))}`);
    else falloDePrueba(res.error, clave);
  } catch (err) {
    falloDePrueba(err.message, clave);
  } finally {
    boton.innerHTML = original;
    boton.disabled = false;
    ajustarGuardar();
    boton.focus();
  }
}

function falloDePrueba(mensaje, clave) {
  resultado('mal', esc(texto('soulseek.cfg.pruebaMal', { error: mensaje })));
  if (RX_CONTRASENA.test(mensaje || '')) clave.closest('.field').classList.add('error');
}

/* Pinta el resultado de la comprobación de puerto en `.sk-puerto-res`. */
function puertoResultado(clase, html) {
  const res = document.querySelector('.sk-puerto-res');
  if (!res) return;
  res.className = `sk-puerto-res ${clase}`;
  res.innerHTML = html;
}

/* Comprueba desde fuera si el puerto de escucha acepta conexiones. El servicio
 * puede tardar hasta 30 s: el botón queda deshabilitado con el aviso puesto. */
async function comprobarPuerto(boton) {
  const original = boton.innerHTML;
  boton.disabled = true;
  boton.innerHTML = esc(texto('soulseek.cfg.puertoComprobando'));
  puertoResultado('', '');
  try {
    const r = await soulseekApi.comprobarPuerto();
    const datos = { ip: r.ip, puerto: r.puerto };
    if (r.abierto && r.ajeno) {
      puertoResultado('mal', esc(texto('soulseek.cfg.puertoAjeno', datos)));
    } else {
      puertoResultado(r.abierto ? 'ok' : 'mal',
        esc(texto(r.abierto ? 'soulseek.cfg.puertoAbierto' : 'soulseek.cfg.puertoCerrado', datos)));
    }
  } catch (err) {
    puertoResultado('mal', esc(err.message));
  } finally {
    boton.innerHTML = original;
    boton.disabled = false;
  }
}

async function guardarCuenta() {
  const boton = botonGuardar();
  const clave = porId('cfg-sk-clave');
  const original = boton.innerHTML;
  boton.disabled = true;
  boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.cfg.guardando'))}`;
  try {
    const guardado = porId('cfg-sk-usuario').value.trim();
    const cuenta = await soulseekApi.guardarCuenta(guardado, clave.value);
    usuarioGuardado = guardado;
    esperandoCuenta = true;
    // Si ya estaba conectado antes de guardar, hay que ver la reconexión para
    // aceptar un «conectado» (el de la sesión vieja no vale).
    huboCambio = !(soulseekAhora().estado && soulseekAhora().estado.conexion === 'conectado');
    resultado('ok', `${I.check} ${esc(texto('soulseek.cfg.guardada2'))}`);
    ponerContrasenaGuardada(cuenta && cuenta.hayContrasena !== false);
    clave.closest('.field').classList.remove('error');
    ajustarGuardar();
    refrescarSoulseek();
  } catch (err) {
    resultado('mal', esc(err.message));
  } finally {
    boton.innerHTML = original;
    ajustarGuardar();
    boton.focus();
  }
}

async function conectar(boton) {
  const original = boton.innerHTML;
  boton.disabled = true;
  boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.conexion.conectar'))}`;
  try {
    pintarEstadoEnPantalla(await soulseekApi.conectar(), true);
    refrescarSoulseek();
  } catch (err) {
    toast(err.message, { error: true });
    boton.innerHTML = original;
    boton.disabled = false;
    boton.focus();
  }
}

async function desconectar(boton) {
  const original = boton.innerHTML;
  boton.disabled = true;
  boton.innerHTML = `<span class="spinner"></span>${esc(texto('soulseek.conexion.desconectar'))}`;
  try {
    pintarEstadoEnPantalla(await soulseekApi.desconectar(), true);
    refrescarSoulseek();
  } catch (err) {
    toast(err.message, { error: true });
    boton.innerHTML = original;
    boton.disabled = false;
    boton.focus();
  }
}

/* Valida al vuelo: marca el campo y enseña el texto del error. Da el error o null. */
function validarCampo(input) {
  const clave = CAMPOS[input.id].error(input.value);
  const campo = input.closest('.field');
  const aviso = campo.querySelector('.campo-error');
  campo.classList.toggle('error', !!clave);
  input.setAttribute('aria-invalid', clave ? 'true' : 'false');
  aviso.hidden = !clave;
  aviso.textContent = clave ? texto(clave) : '';
  return clave;
}

async function guardarCampo(input) {
  const { ajuste, valor } = CAMPOS[input.id];
  if (validarCampo(input)) return;
  const anterior = ajustesAhora() ? ajustesAhora()[ajuste] : undefined;
  try {
    const nuevos = await guardarAjustes({ [ajuste]: valor(input.value) });
    input.value = nuevos[ajuste] === 0 || nuevos[ajuste] == null ? '' : String(nuevos[ajuste]);
  } catch (err) {
    input.value = anterior == null ? '' : String(anterior);
    validarCampo(input);
    toast(texto('config.errorGuardarAjuste', { error: err.message }), { error: true });
  }
}

let enganchado = false;

/* Oyentes delegados sobre #vista (que no se repinta) y el sondeo. Idempotente. */
export function engancharSoulseek() {
  if (enganchado) return;
  enganchado = true;
  const vista = porId('vista');
  vista.addEventListener('click', (e) => {
    const boton = e.target && e.target.closest && e.target.closest('button');
    if (!boton || boton.disabled) return;
    if (boton.dataset.sk === 'probar') probar();
    else if (boton.dataset.sk === 'puerto') comprobarPuerto(boton);
    else if (boton.dataset.sk === 'guardar') guardarCuenta();
    else if (boton.classList.contains('sk-conectar')) conectar(boton);
    else if (boton.classList.contains('sk-desconectar')) desconectar(boton);
  });
  vista.addEventListener('input', (e) => {
    const id = e.target && e.target.id;
    if (id === 'cfg-sk-usuario' || id === 'cfg-sk-clave') ajustarGuardar();
    else if (CAMPOS[id]) validarCampo(e.target);
  });
  vista.addEventListener('change', (e) => {
    /* El interruptor del módulo es de este archivo: se confirma aquí y no se
     * deja que el `change` genérico de config.js lo guarde sin preguntar. */
    if (e.target && e.target.id === 'cfg-modulo-soulseek') {
      if (e.stopImmediatePropagation) e.stopImmediatePropagation();
      cambiarSoulseek(e.target);
      return;
    }
    if (e.target && e.target.id === 'cfg-sk-modo') {
      const fila = porId('fila-cfg-sk-minutos');
      if (fila) fila.hidden = e.target.value !== 'hitrun';
      return;
    }
    if (e.target && CAMPOS[e.target.id]) guardarCampo(e.target);
  });
  document.addEventListener('lauds:soulseek', (e) => {
    const estado = e.detail && e.detail.estado;
    pintarEstadoEnPantalla(estado);
    if (esperandoCuenta) actualizarResultadoCuenta(estado);
  });
  // Al salir de Configuración se suelta el sondeo rápido que pide abrir la tarjeta.
  alCambiar(() => {
    if (!/^#\/config(\/|$)/.test(hashActual())) soltarMirando('config');
  });
}
