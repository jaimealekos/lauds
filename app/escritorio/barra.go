// Barra de ventana propia y decisiones puras de la ventana sin barra de título.
//
// La ventana de lauds no enseña la barra de título de Windows: los botones de
// minimizar, maximizar o restaurar y cerrar los pinta el JavaScript que inyecta
// BarraVentanaJS dentro de la web. Lo que toca Win32 vive en barra_windows.go;
// aquí quedan las funciones y decisiones que se pueden probar sin abrir nada.
package main

import "fmt"

// Estilos y códigos de borde de Win32 que se usan al quitar la barra de título y
// al calcular el área de cliente. Van con nombre para que no queden números
// sueltos.
const (
	wsCaption    = 0x00C00000 // barra de título y marco que la dibuja
	wsThickFrame = 0x00040000 // borde redimensionable
	wsMaximize   = 0x01000000 // ventana maximizada
	htCaption    = 2          // zona de arrastre de la barra de título
	htTop        = 12         // borde superior
	htTopLeft    = 13         // esquina superior izquierda
	htTopRight   = 14         // esquina superior derecha
)

// Nombres de acción que acepta el puente laudsVentana. Son los que manda el
// JavaScript de BarraVentanaJS.
const (
	accionMinimizar                    = "minimizar"
	accionMaximizar                    = "maximizar"
	accionCerrar                       = "cerrar"
	accionMover                        = "mover"
	accionRedimensionarArriba          = "redimensionar-arriba"
	accionRedimensionarArribaIzquierda = "redimensionar-arriba-izquierda"
	accionRedimensionarArribaDerecha   = "redimensionar-arriba-derecha"
	accionEstado                       = "estado"
)

// ventanaBarra abstrae las llamadas a la ventana que necesita el puente de la
// barra propia, para poder probar el despacho con una ventana falsa sin Win32.
type ventanaBarra interface {
	Minimizar()
	AlternarMaximizada()
	Cerrar()
	MoverConElRaton()
	RedimensionarConElRaton(borde uintptr)
	EstaMaximizada() bool
}

// ejecutarAccionVentana despacha una acción del puente a la ventana y devuelve
// si está maximizada ahora. Las acciones se reparten a su método; «estado» no
// toca la ventana y solo responde lo que diga EstaMaximizada. Una acción
// desconocida devuelve error con la lista de las válidas.
func ejecutarAccionVentana(accion string, v ventanaBarra) (bool, error) {
	switch accion {
	case accionMinimizar:
		v.Minimizar()
	case accionMaximizar:
		v.AlternarMaximizada()
	case accionCerrar:
		v.Cerrar()
	case accionMover:
		v.MoverConElRaton()
	case accionRedimensionarArriba:
		v.RedimensionarConElRaton(htTop)
	case accionRedimensionarArribaIzquierda:
		v.RedimensionarConElRaton(htTopLeft)
	case accionRedimensionarArribaDerecha:
		v.RedimensionarConElRaton(htTopRight)
	case accionEstado:
	default:
		return false, fmt.Errorf("acción de ventana desconocida «%s»: las válidas son %s, %s, %s, %s, %s, %s, %s y %s",
			accion, accionMinimizar, accionMaximizar, accionCerrar, accionMover,
			accionRedimensionarArriba, accionRedimensionarArribaIzquierda, accionRedimensionarArribaDerecha, accionEstado)
	}
	return v.EstaMaximizada(), nil
}

// quitarBarraTitulo quita solo WS_CAPTION del estilo de la ventana. Conserva
// WS_THICKFRAME, WS_MINIMIZEBOX, WS_MAXIMIZEBOX y WS_SYSMENU para no perder el
// redimensionado por los bordes, el acoplado de Windows, los botones de la
// barra de tareas y el menú de Alt+Espacio. Es pura para poder probarla sin
// pantalla.
func quitarBarraTitulo(estilo uintptr) uintptr {
	return estilo &^ uintptr(wsCaption)
}

// arribaAreaCliente decide dónde empieza el área de cliente por arriba. Con
// WS_THICKFRAME, sin WS_CAPTION y sin WS_MAXIMIZE —ventana normal ya sin barra
// de título— sube hasta arribaVentana y quita la franja que Windows reserva
// para el borde de redimensionar. En los demás casos devuelve
// arribaPorDefecto: maximizada Windows ya coloca el área de cliente en el área
// de trabajo, sin marco (pantalla completa) no hay borde que quitar y con barra
// de título el marco tiene que seguir. Es pura para poder probarla sin pantalla.
func arribaAreaCliente(arribaVentana, arribaPorDefecto int32, estilo uintptr) int32 {
	conMarco := estilo&wsThickFrame != 0
	sinBarraDeTitulo := estilo&wsCaption == 0
	sinMaximizar := estilo&wsMaximize == 0
	if conMarco && sinBarraDeTitulo && sinMaximizar {
		return arribaVentana
	}
	return arribaPorDefecto
}

// BarraVentanaJS devuelve el JavaScript que se inyecta en la página con Init:
// pone la clase ventana-propia, dibuja los tres botones de la ventana y los
// tiradores del borde de arriba, y llama al puente con los gestos. Solo actúa
// en la ventana principal y si el puente existe.
func BarraVentanaJS() string {
	return fmt.Sprintf(plantillaBarraVentanaJS,
		nombrePuenteVentana,
		accionMinimizar, accionMaximizar, accionCerrar, accionMover,
		accionRedimensionarArriba, accionRedimensionarArribaIzquierda, accionRedimensionarArribaDerecha,
		accionEstado)
}

// plantillaBarraVentanaJS lleva el nombre del puente y los de las acciones como
// marcadores, para que no haya dos listas que se puedan separar. No contiene
// comillas invertidas porque va dentro de una cadena de Go.
const plantillaBarraVentanaJS = `(function () {
  if (window !== window.top) return;
  var PUENTE = window.%s;
  if (typeof PUENTE !== 'function') return;
  var A_MINIMIZAR = '%s';
  var A_MAXIMIZAR = '%s';
  var A_CERRAR = '%s';
  var A_MOVER = '%s';
  var A_ARRIBA = '%s';
  var A_ARRIBA_IZQ = '%s';
  var A_ARRIBA_DER = '%s';
  var A_ESTADO = '%s';

  var ICONO_MINIMIZAR = '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 8h10"/></svg>';
  var ICONO_MAXIMIZAR = '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="3" y="3" width="10" height="10" rx="1.5"/></svg>';
  var ICONO_RESTAURAR = '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M5.5 5.5V4.5A1.5 1.5 0 0 1 7 3h4.5A1.5 1.5 0 0 1 13 4.5V9a1.5 1.5 0 0 1-1.5 1.5h-1"/><rect x="3" y="5.5" width="7.5" height="7.5" rx="1.2"/></svg>';
  var ICONO_CERRAR = '<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8"/></svg>';

  var ESTILO = '' +
    '.ventana-botones { position: fixed; top: 0; right: 0; z-index: 400; display: flex; }' +
    '.ventana-botones[hidden] { display: none; }' +
    '.ventana-botones button { width: 44px; height: 56px; margin: 0; padding: 0; border: 0; background: transparent; display: flex; align-items: center; justify-content: center; cursor: default; }' +
    '.ventana-botones button span { width: 32px; height: 32px; border-radius: 2px; display: flex; align-items: center; justify-content: center; color: var(--paper-3, #8b8a85); background: transparent; transition: background-color 120ms ease, color 120ms ease; }' +
    '.ventana-botones button:hover span { color: var(--paper, #f2f0e9); background: var(--ink-2, #1a1e29); }' +
    '.ventana-botones button:focus-visible { outline: none; }' +
    '.ventana-botones button:focus-visible span { outline: 2px solid var(--ember, #e8c268); outline-offset: -2px; }' +
    '.ventana-botones button.ventana-cerrar:hover span { background: var(--danger, #d9534f); }' +
    '.ventana-botones button svg { width: 16px; height: 16px; display: block; pointer-events: none; }' +
    '.ventana-tirador { position: fixed; top: 0; height: 6px; z-index: 401; background: transparent; }' +
    '.ventana-tirador[hidden] { display: none; }' +
    '.ventana-tirador.ventana-tirador-larga { left: 12px; right: 12px; cursor: ns-resize; }' +
    '.ventana-tirador.ventana-tirador-izquierda { left: 0; width: 12px; cursor: nwse-resize; }' +
    '.ventana-tirador.ventana-tirador-derecha { right: 0; width: 12px; cursor: nesw-resize; }';

  var botones = null;
  var btnMin = null;
  var btnMax = null;
  var btnCerrar = null;
  var tiradores = [];
  var maximizada = false;
  var anterior = null;

  function esIngles() {
    var idioma = (document.documentElement && document.documentElement.lang) || '';
    return /^en/i.test(idioma);
  }

  function textos() {
    if (esIngles()) {
      return { minimizar: 'Minimize', maximizar: 'Maximize', restaurar: 'Restore', cerrar: 'Close' };
    }
    return { minimizar: 'Minimizar', maximizar: 'Maximizar', restaurar: 'Restaurar', cerrar: 'Cerrar' };
  }

  function llamar(accion) {
    try {
      var resultado = PUENTE(accion);
      if (resultado && typeof resultado.catch === 'function') {
        resultado.catch(function (error) { console.error(error); });
      }
    } catch (error) {
      console.error(error);
    }
  }

  function aplicarTitulos() {
    if (!btnMin || !btnMax || !btnCerrar) return;
    var t = textos();
    var tituloMax = maximizada ? t.restaurar : t.maximizar;
    btnMin.title = t.minimizar;
    btnMin.setAttribute('aria-label', t.minimizar);
    btnMax.title = tituloMax;
    btnMax.setAttribute('aria-label', tituloMax);
    btnCerrar.title = t.cerrar;
    btnCerrar.setAttribute('aria-label', t.cerrar);
  }

  function actualizarTiradores() {
    var ocultos = !!document.fullscreenElement || maximizada;
    for (var i = 0; i < tiradores.length; i++) tiradores[i].hidden = ocultos;
  }

  function actualizarCentral() {
    if (btnMax && btnMax.firstChild) {
      btnMax.firstChild.innerHTML = maximizada ? ICONO_RESTAURAR : ICONO_MAXIMIZAR;
    }
    if (document.documentElement) {
      document.documentElement.classList.toggle('maximizada', maximizada);
    }
    aplicarTitulos();
    actualizarTiradores();
  }

  function refrescarEstado() {
    try {
      var resultado = PUENTE(A_ESTADO);
      if (!resultado || typeof resultado.then !== 'function') return;
      resultado.then(function (max) {
        maximizada = !!max;
        actualizarCentral();
      }).catch(function (error) { console.error(error); });
    } catch (error) {
      console.error(error);
    }
  }

  function crearBoton(accion, icono, clase) {
    var b = document.createElement('button');
    b.type = 'button';
    if (clase) b.className = clase;
    var pastilla = document.createElement('span');
    pastilla.innerHTML = icono;
    b.appendChild(pastilla);
    b.addEventListener('click', function () { llamar(accion); });
    b.addEventListener('pointerenter', aplicarTitulos);
    b.addEventListener('focus', aplicarTitulos);
    return b;
  }

  function crearTiradores() {
    var lista = [
      [A_ARRIBA, 'ventana-tirador-larga'],
      [A_ARRIBA_IZQ, 'ventana-tirador-izquierda'],
      [A_ARRIBA_DER, 'ventana-tirador-derecha']
    ];
    for (var i = 0; i < lista.length; i++) {
      var t = document.createElement('div');
      t.className = 'ventana-tirador ' + lista[i][1];
      t.addEventListener('pointerdown', (function (accion) {
        return function (evento) {
          if (evento.button !== 0) return;
          evento.preventDefault();
          llamar(accion);
        };
      })(lista[i][0]));
      document.body.appendChild(t);
      tiradores.push(t);
    }
  }

  var EXCLUIDOS = 'button, a, input, select, textarea, label, summary, video[controls], [contenteditable], [role="button"], [role="slider"], [role="menu"], [role="menuitem"], [role="tab"], [role="option"], [role="listbox"], .recientes, .ventana-tirador';

  function alPulsar(evento) {
    if (evento.button !== 0) return;
    var destino = evento.target && evento.target.closest ? evento.target : null;
    if (evento.clientY >= 56 && !(destino && destino.closest('.cabecera'))) return;
    if (destino && destino.closest(EXCLUIDOS)) return;
    if (document.fullscreenElement) return;
    var pulsacion = { t: evento.timeStamp, x: evento.clientX, y: evento.clientY };
    var doble = !!anterior &&
      pulsacion.t - anterior.t <= 400 &&
      Math.abs(pulsacion.x - anterior.x) <= 8 &&
      Math.abs(pulsacion.y - anterior.y) <= 8;
    anterior = doble ? null : pulsacion;
    llamar(doble ? A_MAXIMIZAR : A_MOVER);
  }

  function actualizarPantallaCompleta() {
    if (botones) botones.hidden = !!document.fullscreenElement;
    actualizarTiradores();
  }

  function montar() {
    if (botones) return;
    var estilo = document.createElement('style');
    estilo.textContent = ESTILO;
    (document.head || document.documentElement).appendChild(estilo);

    botones = document.createElement('div');
    botones.className = 'ventana-botones';
    btnMin = crearBoton(A_MINIMIZAR, ICONO_MINIMIZAR, '');
    btnMax = crearBoton(A_MAXIMIZAR, ICONO_MAXIMIZAR, '');
    btnCerrar = crearBoton(A_CERRAR, ICONO_CERRAR, 'ventana-cerrar');
    botones.appendChild(btnMin);
    botones.appendChild(btnMax);
    botones.appendChild(btnCerrar);
    document.body.appendChild(botones);

    crearTiradores();
    actualizarCentral();
    actualizarPantallaCompleta();
    refrescarEstado();

    document.addEventListener('pointerdown', alPulsar, true);
    document.addEventListener('fullscreenchange', actualizarPantallaCompleta);
    window.addEventListener('resize', function () {
      actualizarPantallaCompleta();
      refrescarEstado();
    });
  }

  function listo() {
    if (document.documentElement) {
      document.documentElement.classList.add('ventana-propia');
    }
    if (document.body) {
      montar();
      return true;
    }
    return false;
  }

  if (!listo()) {
    var observador = new MutationObserver(function () {
      if (listo()) observador.disconnect();
    });
    observador.observe(document, { childList: true, subtree: true });
  }
})();
`
