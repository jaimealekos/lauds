// Primer arranque: PIN de plex.tv (+ 2FA si el servidor la admite) y elección de servidor.

import { api } from './api.js';
import { I } from './icons.js';
import { esc } from './fmt.js';
import { texto } from './idiomas.js';
import * as Ventana from './ventana.js';

/* Lo que se espera a que la cuenta acepte el PIN antes de darlo por perdido.
 * La web lo cuenta con el reloj, sin temporizador propio: solo avanza si el
 * sondeo sigue vivo (contrato pub-web-entrada, criterio 6). */
const ESPERA_PIN_MS = 15 * 60 * 1000;

/* Si un servidor viejo no manda capacidades, se comporta como siempre: todo
 * disponible. `local` no se usa aquí, pero viaja con el resto. */
const CAPACIDADES_POR_DEFECTO = {
  laudstats: true,
  fechasAlta: true,
  contrasena: true,
  local: true,
};

/* La primera tarjeta del asistente no lleva `.sin-entrada`; los repintados sí,
 * para que no vuelva a saltar la animación de entrada (interfaz gráfica §1). */
let primerPintado = true;

/* El sondeo vivo, para poder pararlo al volver a pintar el asistente. */
let procesoPin = null;

function capacidadesDe(meta) {
  return { ...CAPACIDADES_POR_DEFECTO, ...((meta && meta.capacidades) || {}) };
}

export async function show(onDone) {
  const $setup = document.getElementById('setup');
  $setup.hidden = false;
  primerPintado = true;
  pararProcesoPin();
  /* La barra de ventana de la entrada vive fuera de #setup, porque cada
   * repintado de la tarjeta borra su interior. Se quita al terminar. */
  const quitarBarra = Ventana.montarBarraEntrada();
  let terminado = false;
  const terminar = () => {
    if (terminado) return;
    terminado = true;
    quitarBarra();
    onDone();
  };

  /* El botón de carga se pinta antes de esperar a `api.meta()`, como pide el
   * estado «Cargando» de la interfaz (§2.1). */
  $setup.innerHTML = card(`
    <button class="btn primary cargando" id="entrar-plex" type="button" disabled aria-busy="true">
      <span class="spinner"></span> ${texto('setup.conectando')}
    </button>
  `);

  let meta = null;
  try {
    meta = await api.meta();
  } catch (ex) {
    renderEntrar($setup, terminar,
      { ...capacidadesDe(null), contrasena: false },
      ex.message || texto('setup.errorIniciarSesion'));
    return;
  }
  renderEntrar($setup, terminar, capacidadesDe(meta));
}

function card(inner) {
  const clase = primerPintado ? 'setup-card' : 'setup-card sin-entrada';
  primerPintado = false;
  return `<div class="${clase}">
    <div class="setup-brand">
      ${I.marca.replace('<svg ', '<svg style="width:46px;height:46px" ')}
      <span class="sb-name">lauds</span>
      <span class="sb-sub">${texto('setup.subtitulo')}</span>
    </div>
    ${inner}
  </div>`;
}

/* Entrada con «Entrar con Plex» y, solo si el servidor admite contraseña, el
 * enlace al formulario de siempre. */
function renderEntrar($setup, onDone, capacidades, mensaje = '') {
  const cap = capacidadesDe({ capacidades });
  $setup.innerHTML = card(`
    <div class="setup-err" id="entrar-err" role="alert">${esc(mensaje)}</div>
    <button class="btn primary" id="entrar-plex" type="button">${texto('setup.entrarConPlex')}</button>
    ${cap.contrasena ? `<button class="setup-back" id="entrar-contrasena" type="button">${texto('setup.entrarConContrasena')}</button>` : ''}
    <div class="setup-note">${texto('setup.notaPlex')}</div>
  `);

  const $plex = $setup.querySelector('#entrar-plex');
  $plex.addEventListener('click', () => renderPin($setup, onDone, cap));
  const $contrasena = $setup.querySelector('#entrar-contrasena');
  if ($contrasena) $contrasena.addEventListener('click', () => renderSignin($setup, onDone, {}, cap));
  $plex.focus();
}

/* Pide el PIN, abre la página de plex.tv y sondea hasta que la cuenta lo
 * acepte. Cualquier error de red se reintenta en el siguiente intervalo; solo
 * 401, 403, 410, 400 y 502 lo paran (el 400 y el 502 son los que da el
 * servidor cuando la sesión de plex.tv no vale: reintentar no los arregla). */
async function renderPin($setup, onDone, capacidades) {
  pararProcesoPin();

  $setup.innerHTML = card(`
    <div class="setup-err" id="entrar-err" role="alert"></div>
    <button class="btn primary cargando" id="entrar-plex" type="button" disabled aria-busy="true">
      <span class="spinner"></span> ${texto('setup.conectando')}
    </button>
    <div class="setup-note">${texto('setup.notaPlex')}</div>
  `);

  let datos;
  try {
    datos = await api.pinCrear();
  } catch (ex) {
    renderEntrar($setup, onDone, capacidades, ex.message || texto('setup.errorIniciarSesion'));
    return;
  }
  abrirExterno(datos.url);

  $setup.innerHTML = card(`
    <div class="setup-pin-estado" role="status"><span class="spinner" aria-hidden="true"></span><span id="pin-estado-texto">${texto('setup.pinEstado')}</span></div>
    <p class="setup-pin-texto">${texto('setup.pinEsperando')}</p>
    <p class="setup-pin-queda" id="pin-queda"></p>
    <button class="btn" id="pin-abrir" type="button">${texto('setup.pinAbrirOtraVez')}</button>
    <button class="setup-back" id="pin-cancelar" type="button">${texto('setup.pinCancelar')}</button>
  `);

  const inicio = Date.now();
  const intervalo = datos.intervaloMs > 0 ? datos.intervaloMs : 1000;
  let ultimoMinuto = null;
  const proceso = { vivo: true, timer: null, alTeclear: null };
  procesoPin = proceso;

  const $estado = $setup.querySelector('.setup-pin-estado');
  const $estadoTexto = $setup.querySelector('#pin-estado-texto');
  const $abrir = $setup.querySelector('#pin-abrir');
  const $cancelar = $setup.querySelector('#pin-cancelar');

  const parar = (mensaje) => {
    if (!proceso.vivo) return;
    proceso.vivo = false;
    clearTimeout(proceso.timer);
    if (proceso.alTeclear) document.removeEventListener('keydown', proceso.alTeclear);
    if (procesoPin === proceso) procesoPin = null;
    renderEntrar($setup, onDone, capacidades, mensaje);
  };

  const marcarSinRed = (sinRed) => {
    $estado.classList.toggle('sin-red', sinRed);
    $estadoTexto.textContent = sinRed ? texto('setup.pinSinRed') : texto('setup.pinEstado');
  };

  /* Solo se reescribe cuando cambia el minuto: nada de un temporizador propio
   * que seguiría contando con el sondeo ya parado (criterio 5). */
  const actualizarQueda = () => {
    const minutos = Math.ceil(Math.max(0, ESPERA_PIN_MS - (Date.now() - inicio)) / 60000);
    if (minutos === ultimoMinuto) return;
    ultimoMinuto = minutos;
    const $queda = $setup.querySelector('#pin-queda');
    if (!$queda) return;
    $queda.textContent = minutos <= 1
      ? texto('setup.pinQueda.uno', { n: minutos })
      : texto('setup.pinQueda.otros', { n: minutos });
  };

  const programa = () => {
    if (!proceso.vivo) return;
    proceso.timer = setTimeout(sondear, intervalo);
  };

  const sondear = async () => {
    if (!proceso.vivo) return;
    if (Date.now() - inicio >= ESPERA_PIN_MS) {
      parar(texto('setup.pinTiempo'));
      return;
    }

    let estado;
    try {
      estado = await api.pinConsultar();
    } catch (ex) {
      if (!proceso.vivo) return;
      const status = ex && ex.status;
      if (status === 401 || status === 403 || status === 410
        || status === 400 || status === 502) {
        parar(ex.message || texto('setup.errorIniciarSesion'));
        return;
      }
      marcarSinRed(true);
      programa();
      return;
    }
    if (!proceso.vivo) return;

    marcarSinRed(false);
    if (estado && estado.listo) {
      proceso.vivo = false;
      clearTimeout(proceso.timer);
      if (proceso.alTeclear) document.removeEventListener('keydown', proceso.alTeclear);
      if (procesoPin === proceso) procesoPin = null;
      renderServerPick($setup, estado, onDone, capacidades);
      return;
    }
    actualizarQueda();
    programa();
  };

  proceso.alTeclear = (e) => {
    if (e.key !== 'Escape') return;
    if (e.preventDefault) e.preventDefault();
    parar('');
  };
  document.addEventListener('keydown', proceso.alTeclear);

  $abrir.addEventListener('click', () => abrirExterno(datos.url));
  $cancelar.addEventListener('click', () => parar(''));
  $abrir.focus();
  actualizarQueda();
  programa();
}

/* Para cuando se vuelve a pintar el asistente desde fuera: el sondeo anterior
 * no puede quedar vivo. */
function pararProcesoPin() {
  if (!procesoPin) return;
  procesoPin.vivo = false;
  clearTimeout(procesoPin.timer);
  if (procesoPin.alTeclear) document.removeEventListener('keydown', procesoPin.alTeclear);
  procesoPin = null;
}

function renderSignin($setup, onDone, opts = {}, capacidades) {
  $setup.innerHTML = card(`
    <form id="signin-form">
      <div class="field">
        <label>${texto('setup.usuarioLabel')}</label>
        <input type="text" name="login" autocomplete="username" required value="${esc(opts.login || '')}">
      </div>
      <div class="field">
        <label>${texto('setup.contrasenaLabel')}</label>
        <input type="password" name="password" autocomplete="current-password" required>
      </div>
      <div class="field" id="code-field" ${opts.needs2fa ? '' : 'hidden'}>
        <label>${texto('setup.codigoLabel')}</label>
        <input type="text" name="code" inputmode="numeric" autocomplete="one-time-code" placeholder="123456">
      </div>
      <div class="setup-err" id="signin-err">${esc(opts.error || '')}</div>
      <button class="btn primary" type="submit" id="signin-btn">${texto('setup.iniciarSesion')}</button>
    </form>
    <div class="setup-note">${texto('setup.nota')}</div>
    <button class="setup-back" id="volver-entrar" type="button">${texto('setup.volverEntrar')}</button>
  `);

  const form = $setup.querySelector('#signin-form');
  const err = $setup.querySelector('#signin-err');
  const btn = $setup.querySelector('#signin-btn');

  $setup.querySelector('#volver-entrar').addEventListener('click', () => renderEntrar($setup, onDone, capacidades));

  form.addEventListener('submit', async (e) => {
    e.preventDefault();
    const login = form.login.value.trim();
    const password = form.password.value;
    const code = form.code.value.trim();
    btn.disabled = true;
    btn.innerHTML = `<span class="spinner"></span> ${texto('setup.conectando')}`;
    err.textContent = '';
    try {
      const data = await api.signin(login, password, code || undefined);
      renderServerPick($setup, data, onDone, capacidades);
    } catch (ex) {
      btn.disabled = false;
      btn.textContent = texto('setup.iniciarSesion');
      if (ex.needs2fa) {
        $setup.querySelector('#code-field').hidden = false;
        form.code.focus();
        err.textContent = texto('setup.introduceCodigo');
      } else {
        err.textContent = ex.message || texto('setup.errorIniciarSesion');
      }
    }
  });
}

function renderServerPick($setup, data, onDone, capacidades) {
  const servers = data.servers || [];
  $setup.innerHTML = card(`
    <p style="color:var(--paper-2);margin-bottom:14px">${servers.length
      ? texto('setup.holaEligeServidor', { usuario: `<b>${esc(data.user.username || '')}</b>` })
      : texto('setup.holaSinServidor', { usuario: `<b>${esc(data.user.username || '')}</b>` })}</p>
    <div id="server-list">
      ${servers.map(s => `
        <button class="server-opt" data-id="${esc(s.clientIdentifier)}">
          <span class="so-icon">${I.servidor}</span>
          <span style="flex:1;min-width:0">
            <div class="so-name">${esc(s.name)}</div>
            <div class="so-sub">${s.owned ? texto('setup.tuServidor') : texto('setup.compartidoContigo')} · ${esc(s.platform || '')}</div>
          </span>
          ${I.chevR}
        </button>`).join('')}
    </div>
    <div class="setup-err" id="pick-err"></div>
    <div id="manual-box" ${servers.length ? 'hidden' : ''}>
      <div class="field" style="margin-top:6px">
        <label>${texto('setup.urlServidorLabel')}</label>
        <input type="url" id="manual-uri" value="http://127.0.0.1:32400" spellcheck="false">
      </div>
      <button class="btn primary" id="manual-go">${texto('setup.conectarPorUrl')}</button>
    </div>
    <button class="setup-back" id="manual-toggle">${texto('setup.conectarUrlToggle')}</button>
    <button class="setup-back" id="back">${texto('setup.usarOtraCuenta')}</button>
  `);
  const err = $setup.querySelector('#pick-err');
  $setup.querySelector('#back').addEventListener('click', () => renderEntrar($setup, onDone, capacidades));

  // Salvavidas: si plex.tv no lista el servidor o ninguna conexión funciona
  // desde el NAS, se puede apuntar a mano (Plex vive en el propio NAS).
  const manualBox = $setup.querySelector('#manual-box');
  const manualToggle = $setup.querySelector('#manual-toggle');
  if (!servers.length) manualToggle.hidden = true;
  manualToggle.addEventListener('click', () => {
    manualBox.hidden = !manualBox.hidden;
    manualToggle.textContent = manualBox.hidden ? texto('setup.conectarUrlToggle') : texto('setup.ocultarConexionManual');
    if (!manualBox.hidden) $setup.querySelector('#manual-uri').focus();
  });
  const manualGo = $setup.querySelector('#manual-go');
  manualGo.addEventListener('click', async () => {
    const uri = $setup.querySelector('#manual-uri').value.trim();
    if (!uri) return;
    manualGo.disabled = true;
    manualGo.innerHTML = `<span class="spinner"></span> ${texto('setup.conectando')}`;
    err.textContent = '';
    try {
      await api.pickServer({ manualUri: uri });
      $setup.hidden = true;
      onDone();
    } catch (ex) {
      err.textContent = ex.message || texto('setup.errorConectarUrl');
      manualGo.disabled = false;
      manualGo.textContent = texto('setup.conectarPorUrl');
    }
  });
  const allBtns = [...$setup.querySelectorAll('.server-opt')];
  for (const btn of allBtns) {
    btn.addEventListener('click', async () => {
      if (allBtns.some(b => b.disabled)) return;   // ya hay una prueba en marcha
      allBtns.forEach(b => { b.disabled = true; });
      btn.querySelector('.so-sub').innerHTML = `<span class="spinner" style="width:10px;height:10px;border-width:1.5px"></span> ${texto('setup.probandoConexiones')}`;
      err.textContent = '';
      try {
        await api.pickServer({ clientIdentifier: btn.dataset.id });
        $setup.hidden = true;
        onDone();
      } catch (ex) {
        err.textContent = ex.message || texto('setup.errorConectarServidor');
        btn.querySelector('.so-sub').textContent = texto('setup.errorConexionCorto');
        allBtns.forEach(b => { b.disabled = false; });
      }
    });
  }
}

/* Abre la página de plex.tv: por el puente de la carcasa si está, y si no por
 * una pestaña nueva sin acceso a `window.opener`. */
export function abrirExterno(url) {
  if (typeof window.laudsNavegador === 'function') {
    /* El puente de la carcasa devuelve una promesa: si el navegador del
     * sistema no se puede abrir, hay que enterarse y no dejarla sin dueño. */
    try {
      Promise.resolve(window.laudsNavegador(url)).catch((error) => console.error(error));
    } catch (error) {
      console.error(error);
    }
    return;
  }
  window.open(url, '_blank', 'noopener');
}
