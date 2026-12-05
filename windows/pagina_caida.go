// Página propia para cuando el servidor de lauds no responde.
//
// Va dentro de la ventana con SetHtml, así que es un HTML completo y sin
// recursos externos: en ese momento no hay servidor del que traer nada. Los dos
// botones llaman a los mismos puentes que la web: reintentar y salir.
//
// Al arrancar con Windows la red (o la unidad del NAS) suele llegar tarde, así
// que la carcasa reintenta sola según esperasArranque. Mientras, la casete del
// icono se agranda y hace de reloj: la cinta pasa de una bobina a la otra al
// ritmo de la cuenta atrás y, si el intento falla, rebobina para el siguiente.
package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
)

// marcaPaginaCaida es el icono de la casete sin «class» y sin «xmlns», para
// que la página no nombre ningún http:// que no sea la URL del servidor. Los id
// son los que mueve la cuenta atrás: los dos rollos de cinta, el tramo de
// cinta entre ellos y los dos cubos, con unos radios que solo se ven mientras
// espera para que se note el giro.
const marcaPaginaCaida = `<svg viewBox="0 0 128 128" aria-hidden="true"><rect x="13" y="26" width="102" height="76" rx="7" stroke="currentColor" stroke-width="5" fill="none"/><path d="M25 40h78M25 48.5h52" stroke="currentColor" stroke-width="2.8" stroke-linecap="round"/><rect x="26" y="56" width="76" height="29" rx="4" stroke="currentColor" stroke-width="2.6" fill="none"/><circle id="rollo-i" cx="46" cy="70.5" r="10.6" stroke="currentColor" stroke-width="2.2" fill="none"/><circle id="rollo-d" cx="82" cy="70.5" r="7.4" stroke="currentColor" stroke-width="2.2" fill="none"/><g id="cubo-i"><circle cx="46" cy="70.5" r="3.6" stroke="currentColor" stroke-width="2.2" fill="none"/><path id="radios-i" d="M46 70.5v-3.6M46 70.5l3.1 1.8M46 70.5l-3.1 1.8" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></g><g id="cubo-d"><circle cx="82" cy="70.5" r="3.6" stroke="currentColor" stroke-width="2.2" fill="none"/><path id="radios-d" d="M82 70.5v-3.6M82 70.5l3.1 1.8M82 70.5l-3.1 1.8" stroke="currentColor" stroke-width="1.4" stroke-linecap="round"/></g><path id="cinta" d="M56.5 69.2 74.6 66.5" stroke="currentColor" stroke-width="2" stroke-linecap="round"/><rect x="37" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/><rect x="55" y="91" width="18" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/><rect x="80" y="91" width="11" height="9" rx="1.5" stroke="currentColor" stroke-width="2" fill="none"/></svg>`

// PaginaCaida devuelve la página de «no se puede conectar» en el idioma pedido
// («es» si no es «en»). La URL va escapada con html.EscapeString. esperas son
// los reintentos automáticos que la carcasa ha programado, contados desde que
// se enseña la página; sin ninguna, la página solo tiene el botón.
func PaginaCaida(url, idioma string, esperas []time.Duration) string {
	lang := IdiomaEspanol
	if idioma == IdiomaIngles {
		lang = IdiomaIngles
	}
	t := textosPaginaCaida(lang)

	reemplazos := strings.NewReplacer(
		"{{IDIOMA}}", lang,
		"{{TITULO}}", t.titulo,
		"{{CUERPO}}", fmt.Sprintf(t.cuerpo, "<code>"+html.EscapeString(url)+"</code>"),
		"{{MARCA}}", marcaPaginaCaida,
		"{{REINTENTAR}}", t.reintentar,
		"{{CERRAR}}", t.cerrar,
		"{{AVISO}}", t.aviso,
		"{{CUENTA}}", t.cuenta,
		"{{PROBANDO}}", t.probando,
		"{{ESPERAS}}", esperasJS(esperas),
		"{{PUENTE}}", nombrePuente,
	)
	return reemplazos.Replace(plantillaPaginaCaida)
}

// esperasJS escribe las esperas como un arreglo de JavaScript en segundos
// enteros, que es lo que enseña la cuenta atrás.
func esperasJS(esperas []time.Duration) string {
	partes := make([]string, len(esperas))
	for i, e := range esperas {
		partes[i] = strconv.Itoa(int(e / time.Second))
	}
	return "[" + strings.Join(partes, ",") + "]"
}

// textosCaida son los textos literales del contrato. No llevan comillas
// simples: cuenta, probando y aviso van dentro de cadenas de JavaScript.
type textosCaida struct {
	titulo, cuerpo, reintentar, cerrar, aviso, cuenta, probando string
}

// textosPaginaCaida devuelve los textos del idioma ya normalizado.
func textosPaginaCaida(idioma string) textosCaida {
	if idioma == IdiomaIngles {
		return textosCaida{
			titulo:     "Can't connect to lauds",
			cuerpo:     "The server %s isn't responding. Check that it's on and that you're online.",
			reintentar: "Try again",
			cerrar:     "Close",
			aviso:      "Still not responding.",
			cuenta:     "Trying again by itself in",
			probando:   "Trying again…",
		}
	}
	return textosCaida{
		titulo:     "No se puede conectar con lauds",
		cuerpo:     "El servidor %s no responde. Comprueba que está encendido y que tienes red.",
		reintentar: "Reintentar",
		cerrar:     "Cerrar",
		aviso:      "Sigue sin responder.",
		cuenta:     "Vuelve a probar solo en",
		probando:   "Probando de nuevo…",
	}
}

// plantillaPaginaCaida es el HTML completo del contrato gráfico. Se rellena con
// strings.NewReplacer y no con fmt.Sprintf porque el CSS lleva «%».
//
// La casete gira con física de cinta: la velocidad lineal es constante, así
// que cada bobina gira más deprisa cuanto menos cinta tiene, y el área de los
// dos rollos se conserva (r₁² + r₂² fijo). Probando, la cinta corre más; al
// fallar, rebobina hacia atrás y empieza la cuenta del siguiente intento.
const plantillaPaginaCaida = `<!doctype html><html lang="{{IDIOMA}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>lauds</title><style>
:root { --fondo:#0a0c12; --superficie:#12151d; --borde:#2c303a; --texto:#f2f0e9; --texto-2:#b9b7ad; --marca:#e8c268; --prim:#e8c268; --prim-h:#f3d489; --prim-t:#0a0c12; --prim-b:#e8c268; --sec:#222734; --sec-h:#434751; --sec-t:#f2f0e9; --aviso:#f0a0a0; --foco:#e8c268; }
@media (prefers-color-scheme: light) { :root { --fondo:#f2f0e9; --superficie:#fbfaf6; --borde:#d9d5c8; --texto:#12151d; --texto-2:#4f4d46; --marca:#7a5a10; --prim-b:#8f6d1c; --sec:#e6e3d8; --sec-h:#d8d4c6; --sec-t:#12151d; --aviso:#a32626; --foco:#7a5a10; } }
* { box-sizing:border-box; margin:0; padding:0; }
body { height:100vh; display:flex; overflow-y:auto; padding:48px 16px 16px; background:var(--fondo); color:var(--texto); font:14px/1.55 "Segoe UI Variable Text","Segoe UI",system-ui,sans-serif; }
.arrastre { position:fixed; top:0; left:0; right:0; height:40px; } main { margin:auto; width:420px; max-width:100%; padding:32px; background:var(--superficie); border:1px solid var(--borde); border-radius:14px; text-align:center; }
svg { display:block; width:44px; height:44px; margin:0 auto 16px; color:var(--marca); transition:width .45s ease, height .45s ease; } h1 { margin-bottom:8px; font-size:20px; font-weight:650; line-height:1.25; letter-spacing:-.01em; }
#radios-i, #radios-d { display:none; } .esperando svg { width:104px; height:104px; margin-top:-12px; margin-bottom:8px; } .esperando #radios-i, .esperando #radios-d { display:inline; }
p { color:var(--texto-2); overflow-wrap:anywhere; } code { font:13px/1.55 "Cascadia Mono",Consolas,monospace; color:var(--texto); }
#espera { display:none; align-items:baseline; justify-content:center; gap:8px; margin-top:16px; font-size:13px; color:var(--texto-2); } .esperando #espera { display:flex; }
#contador { min-width:4ch; padding:1px 7px; border:1px solid var(--borde); border-radius:5px; background:var(--fondo); font:600 13px/1.5 "Cascadia Mono",Consolas,monospace; font-variant-numeric:tabular-nums; color:var(--marca); }
.probando #contador { display:none; }
.acciones { display:flex; flex-wrap:wrap; justify-content:center; gap:10px; margin-top:20px; }
button { flex:1 1 130px; min-height:44px; padding:8px 18px; display:inline-flex; align-items:center; justify-content:center; gap:8px; border:1px solid transparent; border-radius:7px; font-family:inherit; font-size:14px; font-weight:600; line-height:1.3; cursor:pointer; }
#reintentar { background:var(--prim); border-color:var(--prim-b); color:var(--prim-t); } #reintentar:hover { background:var(--prim-h); } #cerrar { background:var(--sec); color:var(--sec-t); } #cerrar:hover { background:var(--sec-h); }
button:active { transform:scale(.98); } :focus-visible { outline:2px solid var(--foco); outline-offset:2px; }
.giro { display:none; width:14px; height:14px; flex-shrink:0; border:2px solid rgba(10,12,18,.25); border-top-color:currentColor; border-radius:50%; animation:girar .7s linear infinite; }
[aria-busy="true"] { cursor:default; } [aria-busy="true"] .giro { display:block; }
#aviso { min-height:20px; margin-top:12px; font-size:13px; font-weight:500; line-height:1.5; color:var(--aviso); }
@keyframes girar { to { transform:rotate(360deg); } } @media (prefers-reduced-motion: reduce) { .giro { animation:none; } button:active { transform:none; } svg { transition:none; } } @media (max-width: 400px) { main { padding:24px 20px; } }
</style></head><body><div class="arrastre" id="arrastre"></div>
<main>{{MARCA}}<h1>{{TITULO}}</h1><p>{{CUERPO}}</p>
<div id="espera" role="timer" aria-live="off"><span id="cuenta">{{CUENTA}}</span><span id="contador"></span></div>
<div class="acciones"><button id="reintentar" type="button"><span class="giro" aria-hidden="true"></span>{{REINTENTAR}}</button><button id="cerrar" type="button">{{CERRAR}}</button></div>
<p id="aviso" role="status"></p></main>
<script>(function () {
  var reintentar = document.getElementById('reintentar'), aviso = document.getElementById('aviso'), ocupado = false;
  function puente(accion) { return new Promise(function (hecho) { hecho(window['{{PUENTE}}'](accion)); }); }
  window.laudsFalloReintento = function () { ocupado = false; reintentar.removeAttribute('aria-busy'); aviso.textContent = '{{AVISO}}'; reintentar.focus(); };
  reintentar.addEventListener('click', function () { if (ocupado) return; ocupado = true; aviso.textContent = ''; reintentar.setAttribute('aria-busy', 'true'); puente('reintentar').catch(window.laudsFalloReintento); });
  document.getElementById('cerrar').addEventListener('click', function () { puente('salir'); });
  document.getElementById('arrastre').addEventListener('pointerdown', function (e) { if (e.button === 0) puente('mover'); });
  reintentar.focus();

  // Cuenta atrás de los reintentos automáticos. Los plazos son absolutos desde
  // que se abre la página, como los temporizadores de la carcasa.
  var pendientes = {{ESPERAS}}, inicio = Date.now(), raiz = document.documentElement;
  if (!pendientes.length) return;
  var contador = document.getElementById('contador'), cuenta = document.getElementById('cuenta');
  var rolloI = document.getElementById('rollo-i'), rolloD = document.getElementById('rollo-d'), cinta = document.getElementById('cinta');
  var cuboI = document.getElementById('cubo-i'), cuboD = document.getElementById('cubo-d');
  var quieto = window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  var LLENO = 10.6 * 10.6, VACIO = 7.4 * 7.4, TOTAL = LLENO + VACIO, REBOBINADO = 900;
  var estado = 'cuenta', desde = inicio, fraccion = 0, fraccionRebobinado = 0, giroI = 0, giroD = 0, antes = 0;

  function plazo() { return inicio + pendientes[0] * 1000; }
  function reloj(ms) { var s = Math.max(0, Math.ceil(ms / 1000)); return Math.floor(s / 60) + ':' + ('0' + s % 60).slice(-2); }
  function dibujar(f, avance) {
    var rI = Math.sqrt(LLENO - f * (LLENO - VACIO)), rD = Math.sqrt(TOTAL - rI * rI);
    rolloI.setAttribute('r', rI.toFixed(2)); rolloD.setAttribute('r', rD.toFixed(2));
    cinta.setAttribute('d', 'M' + (46 + rI).toFixed(2) + ' 69.2 ' + (82 - rD).toFixed(2) + ' 66.5');
    if (quieto) return;
    // Misma cinta por las dos bobinas: el giro de cada una es avance / radio.
    giroI += avance / rI * 57.3; giroD += avance / rD * 57.3;
    cuboI.setAttribute('transform', 'rotate(' + (giroI % 360).toFixed(1) + ' 46 70.5)');
    cuboD.setAttribute('transform', 'rotate(' + (giroD % 360).toFixed(1) + ' 82 70.5)');
  }
  function probando() { estado = 'probando'; raiz.classList.add('probando'); cuenta.textContent = '{{PROBANDO}}'; }
  function paso(ahora) {
    var dt = antes ? Math.min(ahora - antes, 100) / 1000 : 0, t = Date.now();
    antes = ahora;
    if (estado === 'cuenta') {
      fraccion = Math.min(1, (t - desde) / Math.max(1, plazo() - desde));
      contador.textContent = reloj(plazo() - t);
      if (t >= plazo()) probando();
      dibujar(fraccion, 18 * dt);
    } else if (estado === 'probando') {
      dibujar(fraccion, 60 * dt);
    } else if (estado === 'rebobinando') {
      var hecho = quieto ? 1 : Math.min(1, (t - desde) / REBOBINADO);
      fraccion = fraccionRebobinado * (1 - hecho);
      dibujar(fraccion, -160 * dt);
      if (hecho >= 1) { estado = 'cuenta'; desde = t; }
    } else {
      return;
    }
    requestAnimationFrame(paso);
  }
  window.laudsProbando = function () { if (estado === 'cuenta') probando(); };
  window.laudsFalloAutomatico = function () {
    pendientes.shift();
    raiz.classList.remove('probando');
    cuenta.textContent = '{{CUENTA}}';
    if (!pendientes.length) {
      estado = 'fin';
      raiz.classList.remove('esperando');
      dibujar(0, 0);
      aviso.textContent = '{{AVISO}}';
      return;
    }
    contador.textContent = reloj(plazo() - Date.now());
    estado = 'rebobinando'; desde = Date.now(); fraccionRebobinado = fraccion;
  };
  contador.textContent = reloj(plazo() - inicio);
  raiz.classList.add('esperando');
  requestAnimationFrame(paso);
})();</script></body></html>
`
