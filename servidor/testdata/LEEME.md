# Vectores de prueba del puerto a Go

Ficheros generados a partir del servidor Node que se retiró el 2026-09-17,
ejecutándolo sobre una batería de entradas y guardando la salida real. Son la
especificación de las funciones que se portaron a Go y no se editan a mano: las
pruebas comparan contra lo que el Node hacía de verdad, incluidas sus rarezas.

- `anio.json`: `anioDeRuta`.
- `ajustes.json`: `porDefecto`, `fundir` y `desdeFichero`.
- `notas.json`: `aplicarNotas` y `podarNotas`.
- `carcasa.json`: `esAppWindows` y `marcarHtml`.
- `exportar.json`: `nombreSeguro`, `extensionDe`, `nombresDePistas`, `listaM3u8` y `disposicionAdjunto`.
- `modelo.json`: `slimTrack`, `slimAlbum`, `slimPlaylist`, `slimCollection` y `blurColors`.
- `indice.json`: `buildIndex` con las peticiones a Plex sustituidas.
- `letras.json`: `parsearLrc`, `parsearPlano`, `esInstrumental`, `respuestaDe`, `letraDePlex` y `letraDeFuera`.
- `js.json`: rarezas de JavaScript (`parseInt`, `toFixed`, `Math.round`, `trim`, `encodeURIComponent` y los espacios de `\s`).
- `LEEME.md`: este fichero.

`exportar.json` depende de la versión de Unicode del Node que lo generó: el
campo `unicode` la guarda y `descomposiciones` cambia con ella.

El generador, si ya no está en el árbol, sigue en el historial de git.
