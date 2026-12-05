// Colaboraciones de un artista: los discos de la biblioteca cuyo artista lo
// nombra junto a otros («Pepito & Pepita»). Funciones puras sin DOM ni store.js:
// la ficha de artista (views.js) las usa y las pruebas las cargan en Node.
// Contrato: docs/modulos/artista-colaboraciones.md.

import { norm } from './fmt.js';
import { compararRecientesPrimero } from './store.js';

// Nexos entre participantes, ya sin acentos ni mayúsculas. Las palabras solo
// separan rodeadas de espacios; la coma, también pegada al anterior.
const RX_NEXOS = new RegExp(
  '\\s+(?:&|and|y|/|\\+|x|with|con|feat\\.|ft\\.|featuring|vs\\.?|meets)\\s+|\\s*,\\s+',
);

/* Los participantes de un nombre de artista, normalizados (sin acentos ni
 * mayúsculas, recortados) y sin vacíos: «Pepito & Pepita» → ['pepito', 'pepita']. */
export function participantes(nombre) {
  return norm(nombre).split(RX_NEXOS).map((p) => p.trim()).filter(Boolean);
}

/* Los discos de OTROS artistas en cuyo nombre `artista` es un participante
 * exacto, ordenados como los discos propios (año descendente y título). Un disco
 * cuyo artista se llama exactamente igual es suyo, no una colaboración, aunque
 * el nombre lleve «&» («Simon & Garfunkel»). `artista` = { k, t }; el artista de
 * cada disco se lee de `etiqueta(disco)`. */
export function colaboracionesDe(artista, albumes, etiqueta) {
  const propio = norm(artista.t).trim();
  if (!propio) return [];
  return albumes
    .filter((al) => {
      if (al.ak === artista.k) return false;
      const nombre = etiqueta(al);
      return norm(nombre).trim() !== propio && participantes(nombre).includes(propio);
    })
    .sort(compararRecientesPrimero);
}
