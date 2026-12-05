#!/usr/bin/env node
/* El icono de lauds, en un solo sitio.
 *
 * Aquí vive LA geometría del casete —y solo aquí—, y de ella salen tanto
 * `public/icons/icon.svg` como los PNG que hacen falta porque ni la web ni iOS
 * aceptan SVG en su icono: los cuatro de la PWA y el de 1024 px del catálogo de
 * recursos de la app de iOS. Antes el dibujo estaba en el SVG y en un
 * rasterizador de usar y tirar que no se guardó: tocar el icono obligaba a
 * tocar los dos, y cuando el segundo se perdió los PNG dejaron de poder
 * rehacerse desde nada de lo que había aquí. Con esto se cambia una tabla y
 * sale todo.
 *
 *   node herramientas/iconos.js              escribe el SVG, los PNG y el ICO
 *   node herramientas/iconos.js --comprobar  no escribe: dice si algo cambiaría
 *
 * Cero dependencias, como el resto de la casa: el SVG se compone con cadenas y
 * el PNG se rasteriza aquí y se comprime con `zlib`, que viene de serie.
 */
'use strict';

const fs = require('fs');
const path = require('path');
const zlib = require('zlib');

// --- la geometría ---------------------------------------------------------
//
// En el mismo sistema de coordenadas que el SVG: un lienzo de 128×128. Cada
// grupo lleva el rótulo que se escribe como comentario en el SVG.
//
//   rect     rectángulo redondeado (r = radio de la esquina)
//   circulo  círculo
//   trazos   uno o varios segmentos sueltos, que van juntos en un mismo path
//
// Todas las formas son de TRAZO, ninguna de relleno: el único relleno es el
// fondo. Por eso cada una lleva su grosor (`g`) y nada más.

const FONDO = '#0a0c12';
const TRAZO = '#e8c268';
const LIENZO = 128;

const CABECERA = `<!-- Casete, a una línea y a un color. Con el detalle que se le mira a uno de
     verdad: los dos rollos de cinta desiguales —uno más lleno que el otro, como
     una cara a medio escuchar—, el dentado de los cubos, la cinta cruzando de
     lado a lado, los renglones de la etiqueta, los tornillos y las tres
     aberturas del canto por donde entran la cabeza y los cabrestantes.
     A tamaño pequeño la carcasa y los dos círculos ya lo cuentan; el resto
     aparece al ampliar.

     Este fichero lo escribe herramientas/iconos.js, que es donde está la
     geometría. No se edita a mano: se edita allí y se vuelve a lanzar. -->`;

const GRUPOS = [
  ['carcasa', [
    { t: 'rect', x: 13, y: 26, w: 102, h: 76, r: 7, g: 4.5 },
  ]],
  ['etiqueta', [
    { t: 'trazos', segs: [[25, 40, 103, 40]], g: 2.6 },
    { t: 'trazos', segs: [[25, 48.5, 77, 48.5]], g: 2.2 },
  ]],
  ['ventana de la cinta', [
    { t: 'rect', x: 26, y: 56, w: 76, h: 29, r: 4, g: 2.4 },
  ]],
  ['rollos de cinta: el izquierdo casi lleno, el derecho gastado', [
    { t: 'circulo', cx: 46, cy: 70.5, r: 10.6, g: 2 },
    { t: 'circulo', cx: 82, cy: 70.5, r: 7.4, g: 2 },
  ]],
  ['cubos dentados', [
    { t: 'circulo', cx: 46, cy: 70.5, r: 3.6, g: 2 },
    { t: 'circulo', cx: 82, cy: 70.5, r: 3.6, g: 2 },
    { t: 'trazos', g: 1.7, segs: [
      [46, 63.5, 46, 66.8], [46, 74.2, 46, 77.5],
      [39.2, 70.5, 42.5, 70.5], [49.5, 70.5, 52.8, 70.5],
    ] },
    { t: 'trazos', g: 1.7, segs: [
      [82, 63.5, 82, 66.8], [82, 74.2, 82, 77.5],
      [75.2, 70.5, 78.5, 70.5], [85.5, 70.5, 88.8, 70.5],
    ] },
  ]],
  ['la cinta que va de un rollo al otro', [
    { t: 'trazos', segs: [[56.5, 69.2, 74.6, 66.5]], g: 1.8 },
  ]],
  ['canto inferior: el filo y sus tres huecos (cabrestante, cabeza, cabrestante)', [
    { t: 'trazos', segs: [[25, 88.5, 103, 88.5]], g: 1.4 },
    { t: 'rect', x: 37, y: 91, w: 11, h: 9, r: 1.5, g: 1.9 },
    { t: 'rect', x: 55, y: 91, w: 18, h: 9, r: 1.5, g: 1.9 },
    { t: 'rect', x: 80, y: 91, w: 11, h: 9, r: 1.5, g: 1.9 },
  ]],
  ['tornillos', [
    { t: 'circulo', cx: 22, cy: 34, r: 2.4, g: 1.8 },
    { t: 'circulo', cx: 106, cy: 34, r: 2.4, g: 1.8 },
    { t: 'circulo', cx: 22, cy: 94, r: 2.4, g: 1.8 },
    { t: 'circulo', cx: 106, cy: 94, r: 2.4, g: 1.8 },
  ]],
];

const FORMAS = [];
for (const [, formas] of GRUPOS) FORMAS.push(...formas);

// --- el SVG ---------------------------------------------------------------

// Sumar decimales en binario deja cosas como 3.3000000000000007.
function redondear(n) {
  return Math.round(n * 1e6) / 1e6;
}

// Un segmento horizontal se escribe `h`, uno vertical `v` y el resto como un
// lineto suelto. No es capricho: es como estaba escrito el icono a mano, y es
// lo más corto y lo más legible para un dibujo que es casi todo rayas rectas.
function segmentoATexto(seg) {
  const [x1, y1, x2, y2] = seg;
  if (y1 === y2) return `M${x1} ${y1}h${redondear(x2 - x1)}`;
  if (x1 === x2) return `M${x1} ${y1}v${redondear(y2 - y1)}`;
  return `M${x1} ${y1} ${x2} ${y2}`;
}

function formaATexto(f) {
  if (f.t === 'rect') {
    return `<rect x="${f.x}" y="${f.y}" width="${f.w}" height="${f.h}" rx="${f.r}" stroke-width="${f.g}"/>`;
  }
  if (f.t === 'circulo') {
    return `<circle cx="${f.cx}" cy="${f.cy}" r="${f.r}" stroke-width="${f.g}"/>`;
  }
  return `<path d="${f.segs.map(segmentoATexto).join('')}" stroke-width="${f.g}"/>`;
}

function componerSvg() {
  const cuerpo = GRUPOS.map(([rotulo, formas]) => {
    const dibujo = formas.map((f) => `    ${formaATexto(f)}`).join('\n');
    return `    <!-- ${rotulo} -->\n${dibujo}`;
  }).join('\n\n');

  return `${CABECERA}
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${LIENZO} ${LIENZO}">
  <rect width="${LIENZO}" height="${LIENZO}" fill="${FONDO}"/>
  <g fill="none" stroke="${TRAZO}" stroke-linecap="round" stroke-linejoin="round">

${cuerpo}
  </g>
</svg>
`;
}

// --- el rasterizador ------------------------------------------------------
//
// No se dibuja pintando píxeles: se mide. Para cada forma hay una función que
// dice a qué distancia queda un punto de su contorno, y el trazo es la banda de
// anchura `g` a un lado y a otro de esa línea. Con la distancia en la mano el
// suavizado sale exacto —el píxel que queda a medio camino se pinta a medias—,
// y los extremos redondeados no hay que dibujarlos: la distancia a un segmento
// YA es redonda en las puntas, que es justo lo que significa
// `stroke-linecap="round"`. Por lo mismo no hay costuras donde dos trazos se
// juntan: se pinta el que quede más cerca, que es lo que hace `linejoin`.

function distanciaSegmento(px, py, x1, y1, x2, y2) {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const largo2 = dx * dx + dy * dy;
  let t = largo2 === 0 ? 0 : ((px - x1) * dx + (py - y1) * dy) / largo2;
  t = t < 0 ? 0 : t > 1 ? 1 : t;
  return Math.hypot(px - (x1 + t * dx), py - (y1 + t * dy));
}

// Distancia con signo a un rectángulo redondeado: negativa por dentro.
function distanciaRect(px, py, f) {
  const qx = Math.abs(px - (f.x + f.w / 2)) - (f.w / 2 - f.r);
  const qy = Math.abs(py - (f.y + f.h / 2)) - (f.h / 2 - f.r);
  const fuera = Math.hypot(Math.max(qx, 0), Math.max(qy, 0));
  const dentro = Math.min(Math.max(qx, qy), 0);
  return fuera + dentro - f.r;
}

// Cuánto se aleja un punto del TRAZO de una forma; negativo, está encima.
function distanciaTrazo(px, py, f) {
  if (f.t === 'circulo') {
    return Math.abs(Math.hypot(px - f.cx, py - f.cy) - f.r) - f.g / 2;
  }
  if (f.t === 'rect') {
    return Math.abs(distanciaRect(px, py, f)) - f.g / 2;
  }
  let d = Infinity;
  for (const seg of f.segs) {
    const s = distanciaSegmento(px, py, seg[0], seg[1], seg[2], seg[3]);
    if (s < d) d = s;
  }
  return d - f.g / 2;
}

function canales(color) {
  return [
    parseInt(color.slice(1, 3), 16),
    parseInt(color.slice(3, 5), 16),
    parseInt(color.slice(5, 7), 16),
  ];
}

// `zoom` encoge el dibujo dentro del lienzo sin recortarlo: es lo que pide el
// icono enmascarable, al que le comen las esquinas.
function rasterizar(lado, zoom) {
  const fondo = canales(FONDO);
  const trazo = canales(TRAZO);
  const escala = lado / LIENZO;          // píxeles por unidad del dibujo
  const centro = LIENZO / 2;
  const pixeles = Buffer.alloc(lado * lado * 3);

  for (let fila = 0; fila < lado; fila++) {
    for (let col = 0; col < lado; col++) {
      // Del centro del píxel a las coordenadas del dibujo.
      const x = centro + ((col + 0.5) / escala - centro) / zoom;
      const y = centro + ((fila + 0.5) / escala - centro) / zoom;

      let d = Infinity;
      for (const f of FORMAS) {
        const s = distanciaTrazo(x, y, f);
        if (s < d) d = s;
      }

      // Un píxel es un cuadrado de lado 1: con el centro medio píxel dentro
      // del trazo está cubierto entero; medio fuera, nada. La distancia se
      // pasa a píxeles antes de comparar, y por eso el zoom cuenta también.
      const cubierto = Math.min(Math.max(0.5 - d * escala * zoom, 0), 1);

      const i = (fila * lado + col) * 3;
      for (let c = 0; c < 3; c++) {
        pixeles[i + c] = Math.round(fondo[c] + (trazo[c] - fondo[c]) * cubierto);
      }
    }
  }
  return pixeles;
}

// --- el PNG ---------------------------------------------------------------
//
// Un PNG es la firma, tres trozos y poco más. Se escribe en color verdadero sin
// transparencia (tipo 2), que es lo que ya eran los PNG anteriores, y con el
// filtro 0 en cada renglón: el dibujo son manchas planas y deflate las deja
// pequeñas sin más ayuda.

const TABLA_CRC = (() => {
  const t = new Int32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c;
  }
  return t;
})();

function crc32(buf) {
  let c = -1;
  for (let i = 0; i < buf.length; i++) c = TABLA_CRC[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  return (c ^ -1) >>> 0;
}

function trozo(tipo, datos) {
  const cuerpo = Buffer.concat([Buffer.from(tipo, 'latin1'), datos]);
  const largo = Buffer.alloc(4);
  largo.writeUInt32BE(datos.length);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(cuerpo));
  return Buffer.concat([largo, cuerpo, crc]);
}

function componerPng(lado, pixeles) {
  const cabecera = Buffer.alloc(13);
  cabecera.writeUInt32BE(lado, 0);
  cabecera.writeUInt32BE(lado, 4);
  cabecera[8] = 8;   // bits por canal
  cabecera[9] = 2;   // color verdadero, sin alfa
  cabecera[10] = 0;  // comprimido con deflate
  cabecera[11] = 0;  // filtrado estándar
  cabecera[12] = 0;  // sin entrelazar

  const renglon = lado * 3;
  const crudo = Buffer.alloc((renglon + 1) * lado);
  for (let fila = 0; fila < lado; fila++) {
    const desde = fila * (renglon + 1);
    crudo[desde] = 0;  // filtro de este renglón: ninguno
    pixeles.copy(crudo, desde + 1, fila * renglon, (fila + 1) * renglon);
  }

  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    trozo('IHDR', cabecera),
    trozo('IDAT', zlib.deflateSync(crudo, { level: 9 })),
    trozo('IEND', Buffer.alloc(0)),
  ]);
}

// --- el ICO ---------------------------------------------------------------
//
// El ejecutable de Windows lleva el icono incrustado como recurso, y ese
// recurso es un ICO. Un ICO no es más que un catálogo de imágenes: una
// cabecera, una ficha por tamaño con su longitud y su posición, y detrás las
// imágenes una tras otra. Aquí dentro van como PNG, que es lo que admite el
// formato desde Vista y lo que ya sabemos componer; los tamaños son los que
// pide Windows, incluidos los intermedios de la barra de tareas, y el lado 256
// se escribe como 0 en la ficha, que es la convención para lo que no cabe en
// un byte.

const TAMANOS_ICO = [16, 32, 48, 64, 128, 256];

// Lo que mide cada estructura del formato: la cabecera (ICONDIR) y cada ficha
// (ICONDIRENTRY). Se les da nombre porque los dos números vuelven a aparecer al
// calcular dónde empiezan las imágenes.
const ICONDIR_BYTES = 6;
const ICONDIRENTRY_BYTES = 16;

function componerIco() {
  const imagenes = TAMANOS_ICO.map((lado) => componerPng(lado, rasterizar(lado, 1)));

  const cabecera = Buffer.alloc(ICONDIR_BYTES);
  cabecera.writeUInt16LE(0, 0);                 // reservado
  cabecera.writeUInt16LE(1, 2);                 // tipo: icono
  cabecera.writeUInt16LE(imagenes.length, 4);   // cuántas imágenes trae

  let desplazamiento = ICONDIR_BYTES + imagenes.length * ICONDIRENTRY_BYTES;
  const fichas = [];
  for (let i = 0; i < imagenes.length; i++) {
    const lado = TAMANOS_ICO[i];
    const png = imagenes[i];
    const ficha = Buffer.alloc(ICONDIRENTRY_BYTES);
    ficha[0] = lado === 256 ? 0 : lado;  // ancho: 0 = 256
    ficha[1] = lado === 256 ? 0 : lado;  // alto: 0 = 256
    ficha[2] = 0;                        // sin paleta
    ficha[3] = 0;                        // reservado
    ficha.writeUInt16LE(1, 4);           // planos
    ficha.writeUInt16LE(32, 6);          // bits por píxel
    ficha.writeUInt32LE(png.length, 8);
    ficha.writeUInt32LE(desplazamiento, 12);
    desplazamiento += png.length;
    fichas.push(ficha);
  }

  return Buffer.concat([cabecera, ...fichas, ...imagenes]);
}

// --- a escribir -----------------------------------------------------------

// Raíz del repositorio: cada entrada de la tabla lleva su propia ruta relativa
// a partir de aquí, porque ya no todos los PNG van al mismo sitio (el de iOS
// vive en el catálogo de recursos de la app, no en public/icons/).
const RAIZ = path.join(__dirname, '..');
const SVG_RUTA = 'public/icons/icon.svg';
const ICO_RUTA = 'windows/lauds.ico';

// El enmascarable se encoge, porque de él solo está garantizado el círculo de
// en medio —el 80 % del lienzo— y el resto se lo puede comer la máscara que
// use cada sistema. Lo que tiene que caber ahí es la DIAGONAL del casete, no su
// ancho: a tamaño natural mide 509 px de esquina a esquina sobre un lienzo de
// 512, así que al 80 % se queda a tres píxeles del filo, que no es margen. Al
// 72 % sobran cuarenta y pico y el dibujo sigue llenando el icono.
//
// El de iOS (icono-1024.png) no lleva máscara ni transparencia y el lienzo ya
// es cuadrado, así que es el mismo dibujo que los demás: sin recorte (zoom 1)
// y con el mismo rasterizador y el mismo PNG sin canal alfa que ya usan los
// cuatro de la web.
const PNG = [
  ['public/icons/icon-192.png', 192, 1],
  ['public/icons/icon-512.png', 512, 1],
  ['public/icons/apple-touch-icon.png', 180, 1],
  ['public/icons/icon-maskable.png', 512, 0.72],
  ['ios/App/Recursos/Assets.xcassets/AppIcon.appiconset/icono-1024.png', 1024, 1],
];

function main() {
  const comprobar = process.argv.includes('--comprobar');
  let cambios = 0;

  const guardar = (ruta, contenido) => {
    const destino = path.join(RAIZ, ruta);
    const nuevo = Buffer.from(contenido);
    const antes = fs.existsSync(destino) ? fs.readFileSync(destino) : null;
    if (antes && Buffer.compare(antes, nuevo) === 0) {
      console.log(`  = ${ruta}`);
      return;
    }
    cambios++;
    if (comprobar) {
      console.log(`  ! ${ruta} cambiaría`);
      return;
    }
    fs.mkdirSync(path.dirname(destino), { recursive: true });
    fs.writeFileSync(destino, nuevo);
    console.log(`  ${antes ? '~' : '+'} ${ruta}`);
  };

  guardar(SVG_RUTA, componerSvg());
  const hayIos = fs.existsSync(path.join(RAIZ, 'ios'));
  for (const [ruta, lado, zoom] of PNG) {
    // El PNG de iOS solo tiene sentido donde está la app de iOS: sin esa
    // carpeta no se genera ni se comprueba.
    if (ruta.startsWith('ios/') && !hayIos) continue;
    guardar(ruta, componerPng(lado, rasterizar(lado, zoom)));
  }
  guardar(ICO_RUTA, componerIco());

  if (comprobar && cambios) process.exitCode = 1;
}

main();
