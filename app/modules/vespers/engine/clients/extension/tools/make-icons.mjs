// Genera los iconos de la extensión (PNG con zlib y CRC32 propios, sin
// dependencias). Dibujo: círculo del color de acento con una flecha blanca
// hacia abajo. Uso: node clients/extension/tools/make-icons.mjs
//
// Los PNG resultantes se incluyen en el repositorio.

import { deflateSync } from "node:zlib";
import { mkdirSync, writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const SIZES = [16, 48, 128];
const ACCENT = [0x0a, 0x63, 0xc9];
const WHITE = [0xff, 0xff, 0xff];

const OUT_DIR = join(dirname(fileURLToPath(import.meta.url)), "..", "icons");

let crcTable = null;

function crc32(buffer) {
  if (!crcTable) {
    crcTable = new Int32Array(256);
    for (let n = 0; n < 256; n += 1) {
      let c = n;
      for (let k = 0; k < 8; k += 1) {
        c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
      }
      crcTable[n] = c;
    }
  }
  let crc = -1;
  for (const byte of buffer) {
    crc = crcTable[(crc ^ byte) & 0xff] ^ (crc >>> 8);
  }
  return (crc ^ -1) >>> 0;
}

function chunk(type, data) {
  const typeBuffer = Buffer.from(type, "ascii");
  const length = Buffer.alloc(4);
  length.writeUInt32BE(data.length, 0);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([typeBuffer, data])), 0);
  return Buffer.concat([length, typeBuffer, data, crc]);
}

function encodePng(size, pixels) {
  const raw = Buffer.alloc((size * 4 + 1) * size);
  let offset = 0;
  for (let y = 0; y < size; y += 1) {
    raw[offset] = 0;
    offset += 1;
    for (let x = 0; x < size; x += 1) {
      const i = (y * size + x) * 4;
      raw[offset] = pixels[i];
      raw[offset + 1] = pixels[i + 1];
      raw[offset + 2] = pixels[i + 2];
      raw[offset + 3] = pixels[i + 3];
      offset += 4;
    }
  }
  const header = Buffer.alloc(13);
  header.writeUInt32BE(size, 0);
  header.writeUInt32BE(size, 4);
  header[8] = 8;
  header[9] = 6;
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk("IHDR", header),
    chunk("IDAT", deflateSync(raw)),
    chunk("IEND", Buffer.alloc(0)),
  ]);
}

function inArrow(x, y, size) {
  const px = x + 0.5;
  const py = y + 0.5;
  const shaft = px >= size * 0.42 && px <= size * 0.58 && py >= size * 0.26 && py <= size * 0.58;
  if (shaft) {
    return true;
  }
  const top = size * 0.52;
  const bottom = size * 0.78;
  if (py >= top && py <= bottom) {
    const half = ((bottom - py) / (bottom - top)) * size * 0.24;
    return Math.abs(px - size / 2) <= half;
  }
  return false;
}

function drawIcon(size) {
  const pixels = Buffer.alloc(size * size * 4);
  const radius = size / 2;
  for (let y = 0; y < size; y += 1) {
    for (let x = 0; x < size; x += 1) {
      const dx = x + 0.5 - radius;
      const dy = y + 0.5 - radius;
      const inside = dx * dx + dy * dy <= radius * radius;
      const i = (y * size + x) * 4;
      if (!inside) {
        continue;
      }
      const color = inArrow(x, y, size) ? WHITE : ACCENT;
      pixels[i] = color[0];
      pixels[i + 1] = color[1];
      pixels[i + 2] = color[2];
      pixels[i + 3] = 0xff;
    }
  }
  return encodePng(size, pixels);
}

mkdirSync(OUT_DIR, { recursive: true });
for (const size of SIZES) {
  const path = join(OUT_DIR, `icon-${size}.png`);
  writeFileSync(path, drawIcon(size));
  process.stdout.write(`escrito ${path}\n`);
}
