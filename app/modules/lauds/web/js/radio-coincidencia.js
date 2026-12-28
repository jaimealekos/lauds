// «La tengo»: decide si el título que suena en la radio está en la biblioteca.
// Lógica pura, sin DOM ni red: recibe las pistas ya cargadas y devuelve una
// pista o null.

/* «Artista - Canción» por el PRIMER guion rodeado de espacios (normal, en o
 * em). Sin separador, o con una parte vacía, no hay nada que buscar. */
export function partirTitulo(titulo) {
  if (!titulo) return null;
  const m = String(titulo).match(/^(.*?)\s+[-–—]\s+(.*)$/);
  if (!m) return null;
  const artista = m[1].trim();
  const cancion = m[2].trim();
  if (!artista || !cancion) return null;
  return { artista, cancion };
}

/* Forma canónica para comparar: minúsculas, sin tildes, sin el contenido entre
 * paréntesis ni corchetes, sin «feat.» y lo que le sigue, & por «and» y solo
 * letras, cifras y espacios simples. */
export function normalizar(texto) {
  if (!texto) return '';
  let s = String(texto).toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '');
  s = s.replace(/\([^)]*\)/g, ' ').replace(/\[[^\]]*\]/g, ' ');
  s = s.replace(/\b(?:feat\.?|ft\.?|featuring)(?=\s|$).*$/, ' ');
  s = s.replace(/&/g, ' and ');
  s = s.replace(/[^\p{L}\p{N}\s]/gu, ' ');
  return s.replace(/\s+/g, ' ').trim();
}

/* Índice de la biblioteca por título normalizado, en UNA pasada sobre las
 * pistas (36.000 con la biblioteca llena). `buscar` solo toca las listas de la
 * clave que pide, nunca todas las pistas. */
export function crearBuscador(pistas) {
  const indice = new Map();
  for (const p of pistas || []) {
    const clave = normalizar(p && p.t);
    if (!clave) continue;
    const lista = indice.get(clave);
    if (lista) lista.push(p);
    else indice.set(clave, [p]);
  }

  return {
    buscar(titulo) {
      const partes = partirTitulo(titulo);
      if (!partes) return null;
      const artista = normalizar(partes.artista);
      const cancion = normalizar(partes.cancion);
      // Primero tal cual y después intercambiados: hay emisoras que dan
      // «canción - artista» en vez de «artista - canción».
      for (const [quien, tema] of [[artista, cancion], [cancion, artista]]) {
        const candidatas = indice.get(tema);
        if (!candidatas || !quien) continue;
        const validas = candidatas.filter((p) => coincideArtista(p, quien));
        if (validas.length) return mejor(validas);
      }
      return null;
    },
  };
}

/* El artista de la pista o el del álbum, normalizados. */
function artistasDe(p) {
  const out = [];
  if (p && p.oa) out.push(normalizar(p.oa));
  if (p && p.a) out.push(normalizar(p.a));
  return out.filter(Boolean);
}

// Iguales, o uno contiene al otro cuando los dos tienen al menos 4 caracteres
// (por debajo, «The» cabría dentro de casi todo y daría falsos positivos).
function coincideArtista(p, artista) {
  return artistasDe(p).some((c) => c === artista ||
    (c.length >= 4 && artista.length >= 4 && (c.includes(artista) || artista.includes(c))));
}

// Con varias candidatas gana la de más escuchas; a igualdad, la primera.
function mejor(lista) {
  let elegida = lista[0];
  for (const p of lista) if ((p.vc || 0) > (elegida.vc || 0)) elegida = p;
  return elegida;
}
