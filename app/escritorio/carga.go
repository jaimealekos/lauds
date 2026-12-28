// Ventana de carga: una caja lisa sin marco, del color del modo, con la marca a cuatro veces su
// tamaño, en la que amanece tras la vidriera mientras lauds carga. Es la misma
// ventana del programa, ya en su sitio y recortada: al terminar se quita el
// recorte y la marca se posa en la cabecera. Aquí van los cálculos y el JavaScript; lo que toca Win32 está
// en carga_windows.go.
package main

import (
	_ "embed"
	"encoding/json"
	"strings"
	"time"
)

// amanecerVidriera es el dibujo animado de la vidriera: copia exacta del que
// lleva core/web/js/vidriera.js, que queda fuera de este módulo Go.
//
//go:embed amanecer.svg
var amanecerVidriera string

const (
	// nombrePuenteCarga es la función con la que la página dice cómo va la carga.
	nombrePuenteCarga = "laudsCarga"
	// eventoVentanaEntera avisa a la página de que ya se ve la ventana entera.
	eventoVentanaEntera = "lauds:ventana-entera"

	cargaPintada = "pintada" // la caja ya tiene dibujo: se puede enseñar
	cargaLista   = "lista"   // el programa está listo: la ventana se ve entera

	// La caja: la marca mide 713 × 169 a cuatro veces su tamaño, y alrededor
	// queda sitio para el resplandor y la luz que cae.
	anchoCaja = 960
	altoCaja  = 440

	// esperaCaja enseña la caja aunque la página no haya dicho nada, y
	// esperaCarga termina la carga aunque la página no responda. La página se
	// rinde antes, a los limiteCarga.
	esperaCaja  = 4 * time.Second
	limiteCarga = 20 * time.Second
	esperaCarga = 30 * time.Second
)

// cajaCentrada devuelve la caja de carga centrada en el destino, sin pasar de él.
func cajaCentrada(destino rectangulo) rectangulo {
	ancho := min(anchoCaja, destino.Derecha-destino.Izquierda)
	alto := min(altoCaja, destino.Abajo-destino.Arriba)
	x := destino.Izquierda + (destino.Derecha-destino.Izquierda-ancho)/2
	y := destino.Arriba + (destino.Abajo-destino.Arriba-alto)/2
	return rectangulo{Izquierda: x, Arriba: y, Derecha: x + ancho, Abajo: y + alto}
}

// CargaJS devuelve el JavaScript que cubre la página con la pantalla de carga.
// La sesión identifica este arranque: así una recarga posterior no la repite.
func CargaJS(origen, sesion string) string {
	datos, err := json.Marshal(map[string]any{
		"origen":  origen,
		"clave":   "lauds-carga-" + sesion,
		"marca":   marcaPaginaCaida,
		"alba":    amanecerVidriera,
		"estilo":  estiloCarga,
		"evento":  eventoVentanaEntera,
		"pintada": cargaPintada,
		"lista":   cargaLista,
		"limite":  limiteCarga.Milliseconds(),
	})
	if err != nil {
		panic(err) // solo cadenas y números: no puede fallar
	}
	return strings.NewReplacer(
		"{{DATOS}}", string(datos),
		"{{PUENTE}}", nombrePuenteCarga,
	).Replace(plantillaCargaJS)
}

// estiloCarga vive en un shadow DOM: ni la web lo toca ni él toca la web. Las
// medidas de la marca son las de core/web/css (app.css y vidriera.css).
const estiloCarga = `
:host { all: initial; position: fixed; inset: 0; z-index: 2147483647; display: block; cursor: default; --titulo: 232px; --fondo: #0a0c12;
  --marca-nombre: #e8c268; --marca-plomo: #0a0c12; --marca-junta: #0a0c12;
  --vidrio-cielo: #4a7fe0; --vidrio-alba: #c93a2e; --vidrio-horizonte: #e8792f; --vidrio-sol: #ffe9ae; --vidrio-cruz: #0a0c12; }
:host([data-modo="dia"]) { --fondo: #f2f0e9;
  --marca-nombre: #12151d; --marca-plomo: #12151d; --marca-junta: transparent;
  --vidrio-cielo: #3b6fd4; --vidrio-alba: #8f63cc; --vidrio-horizonte: #e8743b; --vidrio-sol: #f7d77a; --vidrio-cruz: #f7d77a; }
.fondo { position: absolute; inset: 0; background: var(--fondo); }
.marca { position: absolute; left: 50%; top: 50%; width: calc(var(--titulo) * 3.0725); height: calc(var(--titulo) * .728);
  margin: calc(var(--titulo) * -.364) 0 0 calc(var(--titulo) * -1.53625); transform-origin: 0 0; color: var(--marca-nombre); }
.posandose, .posandose .amanecer, .posandose .resplandor, .posandose .luz { will-change: transform, opacity; }
.marca > svg { display: block; width: 100%; height: auto; overflow: visible; }
.vidriera { position: absolute; left: 0; top: 0; width: calc(var(--titulo) * .5795); height: calc(var(--titulo) * .714); }
.resplandor { position: absolute; inset: -70%; z-index: -1; opacity: 0;
  background: radial-gradient(closest-side, rgb(255 206 120 / .42), rgb(240 130 90 / .16) 52%, transparent); }
.luz { position: absolute; left: 14%; top: 98%; width: 190%; height: 62%; opacity: 0; transform: skewX(34deg); transform-origin: 0 0; filter: blur(9px);
  background: linear-gradient(90deg, rgb(74 141 240 / .5), rgb(224 96 122 / .5) 18%, rgb(255 190 100 / .55) 32%, transparent 34%, transparent 43%, rgb(255 210 120 / .55) 45%, rgb(224 96 122 / .5) 62%, rgb(138 79 168 / .45) 76%, transparent 78%);
  -webkit-mask-image: linear-gradient(#000, transparent); mask-image: linear-gradient(#000, transparent); }
.amanecer { position: absolute; inset: 0; width: 100%; height: 100%; display: block; overflow: visible; opacity: 0; }
.am-alba, .am-dia, .am-rayos, .am-cruz, .am-destello { opacity: 0; }
.am-sol { transform: translateY(58px); }
.am-rayos, .am-halo { transform-origin: 64px 112px; }
.am-destello { stroke-dasharray: .16 1.2; stroke-dashoffset: .2; }
.am-rayos { animation: girar 48s linear infinite; }
.am-halo { animation: respirar 5s ease-in-out infinite; }
@keyframes girar { to { transform: rotate(360deg); } }
@keyframes respirar { 50% { transform: scale(1.12); } }
@media (prefers-reduced-motion: reduce) { .am-rayos, .am-halo { animation: none; } }
`

// plantillaCargaJS: el amanecer es una línea de tiempo parada cuyo avance fija la
// carga. Sube despacio hasta un tope, que depende de si la página ya está leída,
// y solo se completa cuando la web dice que está lista (data-carga en <html>).
const plantillaCargaJS = `(function () {
  var D = {{DATOS}};
  if (window !== window.top || location.origin !== D.origen) return;
  var PUENTE = window.{{PUENTE}};
  if (typeof PUENTE !== 'function') return;
  var guardado = sessionStorage.getItem(D.clave);
  if (guardado === 'hecha') return;
  // Si la página se recarga a media carga, el amanecer sigue por donde iba.
  var inicio = Number(guardado) || Date.now();
  sessionStorage.setItem(D.clave, String(inicio));

  var LARGO = 1000;
  var RITMO = 1500;
  var TOPE_LEYENDO = 0.45;
  var TOPE_CARGANDO = 0.8;
  var REMATE = 900;
  var POSARSE = 560;
  var PLAZO_DIBUJO = 400;
  var PLAZO_PRIMER_DIBUJO = 1500;
  var quieto = matchMedia('(prefers-reduced-motion: reduce)').matches;
  var anfitrion = document.createElement('div');
  anfitrion.setAttribute('aria-hidden', 'true');
  // Aún no ha corrido el guion de la página: el modo se mira igual que en core/web/index.html.
  var elegida = localStorage.getItem('lauds.apariencia');
  if (elegida === 'dia' || (elegida !== 'noche' && matchMedia('(prefers-color-scheme: light)').matches)) anfitrion.dataset.modo = 'dia';
  var raiz = anfitrion.attachShadow({ mode: 'open' });
  raiz.innerHTML = '<style>' + D.estilo + '</style><div class="fondo"></div><div class="marca">' + D.marca +
    '<div class="vidriera"><div class="resplandor"></div><div class="luz"></div>' + D.alba + '</div></div>';
  var linea = [];
  var avance = 0;

  function llamar(aviso) {
    PUENTE(aviso).catch(function (error) { console.error(error); });
  }
  function esperar(ms) {
    return new Promise(function (seguir) { setTimeout(seguir, ms); });
  }
  // Dos fotogramas aseguran que lo último cambiado ya está dibujado. Si otra ventana
  // tapa a esta no hay fotogramas: de ahí el plazo.
  function dosFotogramas() {
    var dibujados = new Promise(function (seguir) {
      requestAnimationFrame(function () { requestAnimationFrame(seguir); });
    });
    return Promise.race([dibujados, esperar(PLAZO_DIBUJO)]);
  }
  // El navegador apunta el primer dibujo cuando ya ha llegado a la pantalla: hasta
  // entonces la caja se vería vacía.
  function primerDibujo() {
    var dibujado = new Promise(function (seguir) {
      new PerformanceObserver(seguir).observe({ type: 'paint', buffered: true });
    });
    return Promise.race([dibujado, esperar(PLAZO_PRIMER_DIBUJO)]).then(dosFotogramas);
  }
  function escena(selector, fotogramas) {
    var animacion = raiz.querySelector(selector).animate(fotogramas, { duration: LARGO, fill: 'both' });
    animacion.pause();
    linea.push(animacion);
  }
  function fijarAvance(valor) {
    avance = valor;
    linea.forEach(function (animacion) { animacion.currentTime = valor * LARGO; });
  }
  function aparece(selector, desde, hasta, opacidad) {
    escena(selector, [{ opacity: 0 }, { opacity: 0, offset: desde }, { opacity: opacidad, offset: hasta }, { opacity: opacidad }]);
  }
  function montarEscenas() {
    aparece('.amanecer', 0.04, 0.16, 1);
    aparece('.am-alba', 0.12, 0.42, 1);
    aparece('.am-dia', 0.42, 0.88, 1);
    aparece('.am-rayos', 0.5, 0.92, 0.5);
    aparece('.am-cruz', 0.6, 0.95, 1);
    aparece('.resplandor', 0.35, 0.95, 1);
    aparece('.luz', 0.55, 1, 0.75);
    escena('.am-estrellas', [{ opacity: 1 }, { opacity: 1, offset: 0.2 }, { opacity: 0, offset: 0.5 }, { opacity: 0 }]);
    escena('.am-sol', [{ transform: 'translateY(58px)' }, { transform: 'translateY(58px)', offset: 0.15 }, { transform: 'none' }]);
    escena('.am-destello', [
      { opacity: 0, strokeDashoffset: 0.2 }, { opacity: 0, strokeDashoffset: 0.2, offset: 0.78 },
      { opacity: 0.85, strokeDashoffset: 0, offset: 0.84 }, { opacity: 0.85, strokeDashoffset: -1.1 }]);
  }

  function estaLista() {
    var html = document.documentElement;
    return (html && html.dataset.carga === 'lista') || Date.now() - inicio > D.limite;
  }
  function amanecer() {
    return new Promise(function (seguir) {
      function paso() {
        if (estaLista()) { seguir(); return; }
        var tope = document.readyState === 'loading' ? TOPE_LEYENDO : TOPE_CARGANDO;
        var pedido = tope * (1 - Math.exp(-(Date.now() - inicio) / RITMO));
        fijarAvance(Math.max(avance, pedido));
        setTimeout(paso, 16);
      }
      paso();
    });
  }
  function rematar() {
    var desde = avance;
    var empieza = performance.now();
    return new Promise(function (seguir) {
      function paso() {
        var t = quieto ? 1 : Math.min(1, (performance.now() - empieza) / REMATE);
        fijarAvance(desde + (1 - desde) * (1 - Math.pow(1 - t, 2)));
        if (t < 1) setTimeout(paso, 16); else seguir();
      }
      paso();
    });
  }
  // Las imágenes que se ven al abrir también cuentan como carga.
  async function imagenesListas(limite) {
    var fin = performance.now() + limite;
    while (performance.now() < fin) {
      var faltan = Array.from(document.images).some(function (imagen) {
        if (imagen.complete) return false;
        var r = imagen.getBoundingClientRect();
        return r.width > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
      });
      if (!faltan) return;
      await esperar(50);
    }
  }
  function verEntera() {
    return new Promise(function (seguir) {
      window.addEventListener(D.evento, seguir, { once: true });
      setTimeout(seguir, 2000);
      llamar(D.lista);
    });
  }
  // La marca va a su sitio de la cabecera mientras el negro deja ver el programa.
  // Todo lo que se mueve va en capas propias y los rayos se paran: así lo anima la
  // tarjeta gráfica sin volver a dibujar nada en cada fotograma.
  async function posarse() {
    var marca = raiz.querySelector('.marca');
    raiz.querySelectorAll('.am-rayos, .am-halo').forEach(function (nodo) { nodo.style.animationPlayState = 'paused'; });
    marca.classList.add('posandose');
    await dosFotogramas();
    var sitio = document.querySelector('.titulo-app > svg');
    var destino = sitio && sitio.getBoundingClientRect();
    var opciones = { duration: quieto ? 1 : POSARSE, easing: 'cubic-bezier(.6, 0, .2, 1)', fill: 'forwards' };
    var fundido = [{ opacity: 1 }, { opacity: 0 }];
    var ultima = raiz.querySelector('.fondo').animate(fundido, opciones);
    ['.amanecer', '.resplandor', '.luz'].forEach(function (selector) {
      raiz.querySelector(selector).animate([{}, { opacity: 0 }], opciones);
    });
    if (destino && destino.width > 0) {
      var origen = marca.getBoundingClientRect();
      marca.animate([{ transform: 'none' }, {
        transform: 'translate(' + (destino.left - origen.left) + 'px, ' + (destino.top - origen.top) + 'px) scale(' + destino.width / origen.width + ')',
      }], opciones);
    } else {
      marca.animate(fundido, opciones);
    }
    await ultima.finished;
  }

  // Mientras se carga, la página de debajo no recibe el ratón ni el teclado; las
  // combinaciones con Alt son de Windows (Alt+F4 cierra).
  function tapar(evento) {
    if (evento.altKey) return;
    evento.preventDefault();
    evento.stopImmediatePropagation();
  }
  var TAPADOS = ['pointerdown', 'pointerup', 'mousedown', 'mouseup', 'click', 'dblclick', 'auxclick', 'wheel', 'keydown', 'keyup'];
  function tapado(si) {
    TAPADOS.forEach(function (tipo) {
      if (si) window.addEventListener(tipo, tapar, { capture: true, passive: false });
      else window.removeEventListener(tipo, tapar, { capture: true });
    });
  }

  async function cargar() {
    document.documentElement.appendChild(anfitrion);
    tapado(true);
    try {
      montarEscenas();
      primerDibujo().then(function () { llamar(D.pintada); });
      await amanecer();
      await Promise.all([rematar(), imagenesListas(1500)]);
      await verEntera();
      await imagenesListas(700);
      await posarse();
    } finally {
      sessionStorage.setItem(D.clave, 'hecha');
      tapado(false);
      anfitrion.remove();
    }
  }
  function empezar() {
    cargar().catch(function (error) {
      console.error('La pantalla de carga falló:', error);
      llamar(D.lista);
    });
  }

  if (document.documentElement) { empezar(); return; }
  var observador = new MutationObserver(function () {
    if (!document.documentElement) return;
    observador.disconnect();
    empezar();
  });
  observador.observe(document, { childList: true });
})();
`
