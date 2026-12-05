// Cuentas de color: luminancia, contraste y la paleta de una carátula.

// Luminancia relativa WCAG de un color en hexadecimal.
// El color viene como '#rrggbb', devuelve 0..1.
export function luminancia(hex) {
  const rgb = hexARgb(hex);
  const [r, g, b] = rgb.map(c => {
    c = c / 255;
    return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

// Razón de contraste WCAG entre dos colores.
// Devuelve 1..21, siendo 1 sin contraste y 21 máximo contraste.
export function contraste(hexA, hexB) {
  const l1 = luminancia(hexA);
  const l2 = luminancia(hexB);
  const luminanciaMax = Math.max(l1, l2);
  const luminanciaMin = Math.min(l1, l2);
  return (luminanciaMax + 0.05) / (luminanciaMin + 0.05);
}

/* Aclara u oscurece hasta alcanzar la luminancia objetivo, conservando el tono.
 * `objetivo` es 0..1, en la MISMA escala que devuelve `luminancia`. Devuelve
 * '#rrggbb'.
 *
 * Se busca a tientas, y no de una cuenta directa, porque la luminancia WCAG no
 * es la L de HSL: son dos escalas distintas y confundirlas es justo el error
 * que hay que evitar aquí. Pedir 0,34 y mover la L de HSL a 0,34 devuelve un
 * color de luminancia 0,10 —un tercio de lo pedido—, y entonces `bandaDePlaca`
 * pinta con tinta OSCURA un fondo que creía claro. La L de HSL sí es monótona
 * respecto de la luminancia con el tono y la saturación fijos, así que veinte
 * pasos de bisección bastan para clavarla. */
export function ajustar(hex, objetivo) {
  objetivo = Math.max(0, Math.min(1, objetivo));
  const [h, s] = rgbAHsl(...hexARgb(hex));

  let bajo = 0, alto = 1;
  for (let i = 0; i < 20; i++) {
    const medio = (bajo + alto) / 2;
    if (luminanciaDeHsl(h, s, medio) < objetivo) bajo = medio;
    else alto = medio;
  }
  return rgbAHex(...hslARgb(h, s, (bajo + alto) / 2));
}

function luminanciaDeHsl(h, s, l) {
  return luminancia(rgbAHex(...hslARgb(h, s, l)));
}

// Los cuatro colores que Plex guarda por carátula, del campo `bl` del índice.
// Si `bl` viene vacío devuelve la penumbra neutra de :root (--art-1..4).
export function paletaDe(bl) {
  const paletaNeutra = ['#2a3040', '#2c2836', '#1e2433', '#332c3a'];

  if (!bl || typeof bl !== 'string') {
    return paletaNeutra;
  }

  const colores = bl.split(',').map(c => '#' + c.trim());

  // Si no hay cuatro colores válidos, devolver la neutral.
  if (colores.length !== 4 || !colores.every(esColorValido)) {
    return paletaNeutra;
  }

  return colores;
}

// El par de fondo y tinta de una placa, a partir de la paleta de la obra.
// Devuelve { fondo, acento, tinta }, todos '#rrggbb'.
export function bandaDePlaca(paleta) {
  const primerColor = paleta[0];
  const lum = luminancia(primerColor);

  // Decidir la banda según la luminancia del primer color.
  if (lum >= 0.20) {
    // Banda de día: fondo claro, tinta oscura.
    return {
      fondo: ajustar(primerColor, 0.34),
      acento: ajustar(paleta[1], 0.52),
      tinta: '#0a0c12',
    };
  } else {
    // Banda de noche: fondo oscuro, tinta clara.
    return {
      fondo: ajustar(primerColor, 0.05),
      acento: ajustar(paleta[1], 0.13),
      tinta: '#f2f0e9',
    };
  }
}

// Convertir #rrggbb a [r, g, b] en 0..255.
function hexARgb(hex) {
  const h = hex.replace('#', '');
  return [
    parseInt(h.substring(0, 2), 16),
    parseInt(h.substring(2, 4), 16),
    parseInt(h.substring(4, 6), 16),
  ];
}

// Convertir [r, g, b] en 0..255 a #rrggbb.
function rgbAHex(r, g, b) {
  const toHex = (x) => Math.round(x).toString(16).padStart(2, '0');
  return '#' + toHex(r) + toHex(g) + toHex(b);
}

// Convertir RGB (0..255) a HSL (h: 0..360, s: 0..1, l: 0..1).
function rgbAHsl(r, g, b) {
  r /= 255;
  g /= 255;
  b /= 255;

  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const l = (max + min) / 2;

  if (max === min) {
    return [0, 0, l];
  }

  const d = max - min;
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);

  let h = 0;
  switch (max) {
    case r: h = ((g - b) / d + (g < b ? 6 : 0)) / 6; break;
    case g: h = ((b - r) / d + 2) / 6; break;
    case b: h = ((r - g) / d + 4) / 6; break;
  }

  return [h * 360, s, l];
}

// Convertir HSL a RGB (0..255).
function hslARgb(h, s, l) {
  h = (h % 360) / 360;
  if (h < 0) h += 1;

  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;

  const hue2rgb = (p, q, t) => {
    if (t < 0) t += 1;
    if (t > 1) t -= 1;
    if (t < 1/6) return p + (q - p) * 6 * t;
    if (t < 1/2) return q;
    if (t < 2/3) return p + (q - p) * (2/3 - t) * 6;
    return p;
  };

  const r = hue2rgb(p, q, h + 1/3) * 255;
  const g = hue2rgb(p, q, h) * 255;
  const b = hue2rgb(p, q, h - 1/3) * 255;

  return [r, g, b];
}

// Verificar que un color es válido: #RRGGBB en hexadecimal.
function esColorValido(color) {
  return /^#[0-9a-fA-F]{6}$/.test(color);
}
