// Página propia para cuando el espejo local no puede escuchar en ningún puerto.
//
// Va dentro de la ventana con SetHtml, así que es un HTML completo y sin
// recursos externos: en ese momento no hay servidor del que traer nada. La
// barra de botones de la ventana la pinta el JavaScript inyectado, igual que en
// la web.
package main

import (
	_ "embed"
	"html"
	"strings"
)

// marcaPaginaCaida es la caja de título: copia exacta de marca/titulo.svg, que
// queda fuera de este módulo Go.
//
//go:embed titulo.svg
var marcaPaginaCaida string

// PaginaCaida devuelve la página de «no se puede abrir el espejo» con el
// motivo escapado, de día o de noche.
func PaginaCaida(motivo string, dia bool) string {
	modo := "night"
	if dia {
		modo = "day"
	}
	return strings.NewReplacer(
		"{{MOTIVO}}", html.EscapeString(motivo),
		"{{MARCA}}", marcaPaginaCaida,
		"{{MODO}}", modo,
	).Replace(plantillaPaginaCaida)
}

const plantillaPaginaCaida = `<!doctype html><html lang="es" data-mode="{{MODO}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>lauds</title><style>
:root { color-scheme:dark; --fondo:#0a0c12; --superficie:#12151d; --borde:#2c303a; --texto:#f2f0e9; --texto-2:#b9b7ad; --filete:rgba(255,255,255,.13); --titulo:58px; --aire:32px;
  --marca-nombre:#e8c268; --marca-plomo:#0a0c12; --marca-junta:#0a0c12; --vidrio-cielo:#4a7fe0; --vidrio-alba:#c93a2e; --vidrio-horizonte:#e8792f; --vidrio-sol:#ffe9ae; --vidrio-cruz:#0a0c12; }
:root[data-mode="day"] { color-scheme:light; --fondo:#f2f0e9; --superficie:#fbfaf6; --borde:#d9d5c8; --texto:#12151d; --texto-2:#4f4d46; --filete:rgba(18,21,29,.22);
  --marca-nombre:#12151d; --marca-plomo:#12151d; --marca-junta:transparent; --vidrio-cielo:#3b6fd4; --vidrio-alba:#8f63cc; --vidrio-horizonte:#e8743b; --vidrio-sol:#f7d77a; --vidrio-cruz:#f7d77a; }
@media (max-width: 719px) { :root { --titulo:44px; --aire:16px; } }
@media (max-width: 479px) { :root { --titulo:32px; } }
* { box-sizing:border-box; margin:0; padding:0; }
body { height:100vh; display:flex; flex-direction:column; overflow-y:auto; background:var(--fondo); color:var(--texto); font:14px/1.55 "Segoe UI Variable Text","Segoe UI",system-ui,sans-serif; }
header { flex-shrink:0; height:calc(var(--aire) + var(--titulo) * 1.024 + 1px); margin:0 24px; padding-top:var(--aire); border-bottom:1px solid var(--filete); color:var(--marca-nombre); }
header svg { display:block; width:calc(var(--titulo) * 3.0725); height:auto; overflow:visible; }
main { margin:auto; width:420px; max-width:calc(100% - 32px); padding:32px; background:var(--superficie); border:1px solid var(--borde); border-radius:4px; text-align:center; }
h2 { margin-bottom:8px; font-size:20px; font-weight:700; line-height:1.25; letter-spacing:-.01em; }
p { color:var(--texto-2); overflow-wrap:anywhere; } code { font:12px/1.55 "Cascadia Mono",Consolas,monospace; color:var(--texto); }
</style></head><body>
<header><h1>{{MARCA}}</h1></header>
<main><h2>No se puede abrir el espejo</h2><p><code>{{MOTIVO}}</code></p></main></body></html>
`
