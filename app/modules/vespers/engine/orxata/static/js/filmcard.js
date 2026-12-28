// Plantillas puras de la ficha de película (docs/UI.md §14.7).
// Sin DOM: devuelven cadenas para que las pruebas las lean con node:test.
// La ficha y su respaldo (`meta` de la fila) se combinan como manda §14.7.2:
// cada dato sale de la ficha y, si falta, del respaldo; si tampoco hay, no se
// pinta (nunca «—» ni etiquetas vacías).

import { esc, icon, formatVotes, metascoreTone, initials } from "./format.js";
import { splitTitle, safeUrl, imdbUrl, runtimeText, languageText } from "./rsscard.js";

const MAX_COUNTRIES = 3;
const MAX_GENRES = 4;
const MAX_CAST = 8;

function asObject(value) {
  return value && typeof value === "object" ? value : {};
}

function asText(value) {
  return typeof value === "string" && value.trim() ? value.trim() : "";
}

function asList(value) {
  return Array.isArray(value) ? value.filter((v) => typeof v === "string" && v.trim()).map((v) => v.trim()) : [];
}

function num(value) {
  return Number.isFinite(value) ? value : null;
}

// Reúne los datos que se pintan, mezclando ficha y respaldo (docs/UI.md §14.7.2).
function resolve(film, fallback) {
  const f = asObject(film);
  const b = asObject(fallback);
  const { name: splitName, year: splitYear } = splitTitle(asText(b.title));
  const filmGenres = asList(f.genres);
  const fallbackGenres = asList(b.genres);
  const genreText = asText(b.genre);
  const countries = asList(f.countries);
  const director = asList(f.directors);
  const writers = asList(f.writers);
  const cast = (Array.isArray(f.cast) ? f.cast : [])
    .filter((member) => member && typeof member === "object" && asText(member.name))
    .slice(0, MAX_CAST);
  const poster = safeUrl(f.poster) || safeUrl(b.image) || "";
  const fallbackPoster = safeUrl(b.image) || "";
  const year = num(f.year) ?? num(b.year) ?? num(b.imdb_year) ?? num(splitYear);
  return {
    title: asText(f.title) || asText(b.imdb_title) || splitName,
    original: asText(f.original_title),
    year,
    poster,
    fallbackPoster: fallbackPoster && fallbackPoster !== poster ? fallbackPoster : "",
    certificate: asText(f.certificate) || asText(b.mpa_rating),
    runtime: runtimeText(num(f.runtime_min) ?? b.runtime),
    countries,
    language: languageText(b.language),
    genres: (filmGenres.length ? filmGenres : fallbackGenres.length ? fallbackGenres : genreText ? genreText.split(",") : [])
      .map((g) => g.trim())
      .filter(Boolean)
      .slice(0, MAX_GENRES),
    rating: num(f.rating) ?? num(b.rating),
    votes: num(f.votes),
    metascore: num(f.metascore),
    directors: director,
    writers,
    plot: asText(f.plot) || asText(b.synopsis),
    cast,
    imdbHref: safeUrl(f.url) || imdbUrl(b.imdb),
    trailer: safeUrl(b.trailer),
  };
}

/* ------------------------------- Piezas ------------------------------- */

function posterHtml(data, skeleton) {
  if (skeleton) {
    return `<span class="film-poster film-poster-skel film-skel" aria-hidden="true"></span>`;
  }
  if (data.poster) {
    const alt = esc(`Póster de ${data.title}`);
    // Póster progresivo: se muestra el del respaldo y se precarga el de la
    // ficha como `data-next` (docs/UI.md §14.7.4).
    const src = data.fallbackPoster || data.poster;
    const next = data.fallbackPoster ? ` data-next="${esc(data.poster)}"` : "";
    return (
      `<span class="film-poster"><img class="film-img" src="${esc(src)}"${next} ` +
      `alt="${alt}" referrerpolicy="no-referrer" decoding="async"></span>`
    );
  }
  return `<span class="film-poster film-poster-empty" aria-hidden="true">${icon("i-film", "i-lg")}</span>`;
}

function subtitleHtml(data) {
  const parts = [];
  if (data.original && data.original !== data.title) parts.push(esc(data.original));
  if (Number.isFinite(data.year)) parts.push(String(data.year));
  return parts.length ? `<p class="film-original">${parts.join(" · ")}</p>` : "";
}

function countriesHtml(countries) {
  const shown = countries.slice(0, MAX_COUNTRIES);
  const extra = countries.length - shown.length;
  const label = shown.join(", ") + (extra > 0 ? ` +${extra}` : "");
  const title = extra > 0 ? ` title="${esc(countries.join(", "))}"` : "";
  return `<span class="film-countries"${title}>${esc(label)}</span>`;
}

function factsHtml(data) {
  if (data.skeleton) {
    return `<p class="film-facts"><span class="film-skel film-skel-facts" aria-hidden="true"></span></p>`;
  }
  const parts = [];
  if (data.certificate) {
    parts.push(
      `<span class="film-cert"><span class="sr-only">Calificación por edades: </span>${esc(data.certificate)}</span>`,
    );
  }
  if (data.runtime) parts.push(`<span>${esc(data.runtime)}</span>`);
  const place = data.countries.length ? countriesHtml(data.countries) : data.language ? esc(data.language) : "";
  if (place) parts.push(place);
  return parts.length ? `<p class="film-facts">${parts.join('<span class="film-dot"> · </span>')}</p>` : "";
}

function genresHtml(data) {
  if (data.skeleton) {
    const chips = Array.from({ length: 3 }, () => `<span class="film-skel film-skel-chip" aria-hidden="true"></span>`).join("");
    return `<div class="film-genres">${chips}</div>`;
  }
  if (!data.genres.length) return "";
  return `<div class="film-genres">${data.genres.map((g) => `<span class="film-genre">${esc(g)}</span>`).join("")}</div>`;
}

function ratingHtml(data) {
  if (data.skeleton) {
    return `<div class="film-rating"><span class="film-skel film-skel-rating" aria-hidden="true"></span></div>`;
  }
  if (!Number.isFinite(data.rating)) return "";
  const score = data.rating.toLocaleString("es-ES", { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  let votes = "";
  const votesText = formatVotes(data.votes);
  if (votesText) {
    // La cifra exacta del `title` agrupa siempre los millares (docs/UI.md §14.7.2).
    const exact = `${data.votes.toLocaleString("es-ES", { useGrouping: "always" })} ${data.votes === 1 ? "voto" : "votos"}`;
    votes = `<span class="film-dot"> · </span><span class="film-votes" title="${esc(exact)}">${esc(votesText)}</span>`;
  }
  let metascore = "";
  const tone = metascoreTone(data.metascore);
  if (tone) {
    metascore =
      `<span class="film-metascore film-meta-${tone}" title="Metascore ${esc(String(data.metascore))} de 100">` +
      `${esc(String(data.metascore))}</span><span class="film-metascore-word">Metascore</span>`;
  }
  return (
    `<div class="film-rating"><span class="sr-only">Nota IMDb </span>` +
    `${icon("i-star")}<span class="num film-score">${esc(score)}</span>` +
    `<span class="film-max">/10</span>${votes}${metascore}</div>`
  );
}

function creditsHtml(data) {
  if (data.skeleton) {
    const row =
      `<div class="film-kv-row"><span class="film-skel film-skel-dt" aria-hidden="true"></span>` +
      `<span class="film-skel film-skel-dd" aria-hidden="true"></span></div>`;
    return `<dl class="film-kv">${row}${row}</dl>`;
  }
  const rows = [];
  if (data.directors.length) rows.push(["Dirección", data.directors.join(", ")]);
  if (data.writers.length) rows.push(["Guion", data.writers.join(", ")]);
  if (!rows.length) return "";
  return (
    `<dl class="film-kv">` +
    rows
      .map(([key, value]) => `<div class="film-kv-row"><dt>${esc(key)}</dt><dd title="${esc(value)}">${esc(value)}</dd></div>`)
      .join("") +
    `</dl>`
  );
}

function castVisualHtml(member) {
  const src = safeUrl(member.photo);
  if (src) {
    return (
      `<img class="film-img film-cast-photo" src="${esc(src)}" data-initials="${esc(initials(member.name))}" ` +
      `alt="" loading="lazy" referrerpolicy="no-referrer" decoding="async">`
    );
  }
  return `<span class="film-cast-initials" aria-hidden="true">${esc(initials(member.name))}</span>`;
}

function castHtml(data) {
  if (data.skeleton) {
    const cell =
      `<div class="film-cast-cell film-cast-skel"><span class="film-skel film-skel-photo" aria-hidden="true"></span>` +
      `<span class="film-skel film-skel-actor" aria-hidden="true"></span>` +
      `<span class="film-skel film-skel-role" aria-hidden="true"></span></div>`;
    return `<section class="film-cast"><h3 class="film-cast-label">Reparto</h3><div class="film-cast-grid">${cell.repeat(6)}</div></section>`;
  }
  if (!data.cast.length) return "";
  const cells = data.cast
    .map((member) => {
      const name = asText(member.name);
      const character = asText(member.character);
      const title = character ? `${name} como ${character}` : name;
      const role = character ? `<span class="film-cast-role">${esc(character)}</span>` : "";
      return (
        `<div class="film-cast-cell" title="${esc(title)}">${castVisualHtml({ ...member, name })}` +
        `<div class="film-cast-text"><span class="film-cast-actor">${esc(name)}</span>${role}</div></div>`
      );
    })
    .join("");
  return `<section class="film-cast"><h3 class="film-cast-label">Reparto</h3><div class="film-cast-grid">${cells}</div></section>`;
}

function plotHtml(data) {
  if (data.skeleton) {
    // Se pintan 6 barras: la ficha flotante y el diálogo ocultan las dos
    // últimas y la hoja inferior las muestra (docs/UI.md §14.7.6).
    const bars = [100, 100, 100, 60, 100, 60]
      .map((width) => `<span class="film-skel film-skel-plot" style="width:${width}%" aria-hidden="true"></span>`)
      .join("");
    return `<div class="film-plot-skel">${bars}</div>`;
  }
  if (!data.plot) return "";
  return (
    `<p class="film-plot" id="film-plot">${esc(data.plot)}</p>` +
    `<button type="button" class="film-more hit" data-film-more aria-expanded="false" aria-controls="film-plot" hidden>Ver más</button>`
  );
}

function statusHtml(state) {
  if (state === "notfound") {
    return `<span class="film-status">${icon("i-info", "i-sm")}<span>Sin ficha de IMDb</span></span>`;
  }
  if (state === "disabled") {
    return `<span class="film-status">${icon("i-info", "i-sm")}<span>Ficha no disponible</span></span>`;
  }
  if (state === "unavailable") {
    return (
      `<span class="film-status">${icon("i-info", "i-sm")}<span>IMDb no responde</span>` +
      `<button type="button" class="film-retry hit" data-film-retry>Reintentar</button></span>`
    );
  }
  return "";
}

function footerHtml(data, state) {
  const links = [];
  if (data.imdbHref) {
    links.push(
      `<a class="film-link" href="${esc(data.imdbHref)}" target="_blank" rel="noopener noreferrer">IMDb${icon("i-external", "i-sm")}</a>`,
    );
  }
  if (data.trailer) {
    links.push(
      `<a class="film-link" href="${esc(data.trailer)}" target="_blank" rel="noopener noreferrer">Tráiler${icon("i-external", "i-sm")}</a>`,
    );
  }
  const status = statusHtml(state);
  if (!links.length && !status) return "";
  return `<footer class="film-foot">${links.join("")}${status}</footer>`;
}

/* ------------------------------ Plantilla ------------------------------ */

// HTML del cuerpo y el pie de la ficha (docs/UI.md §14.7). `state`:
// "loading", "ready", "notfound" (404), "unavailable" (502/red/tiempo) o
// "disabled" (400/503). `film` puede ser null: se usa el respaldo.
export function filmCardHtml(film, fallback, state) {
  const data = resolve(film, fallback);
  const loading = state === "loading";
  const error = state === "notfound" || state === "unavailable" || state === "disabled";
  const minimal = error && !data.poster && !data.plot && !data.genres.length;

  const view = { ...data, skeleton: loading && !minimal };
  const shownPoster = data.fallbackPoster || data.poster;
  const hasHead = data.title || data.original || Number.isFinite(data.year);

  const head =
    `<div class="film-head">` +
    (shownPoster && !minimal ? `<img class="film-tint" src="${esc(shownPoster)}" alt="" aria-hidden="true">` : "") +
    (minimal ? posterHtml({ poster: "" }, false) : posterHtml(data, view.skeleton && !data.poster)) +
    `<div class="film-data">` +
    (hasHead
      ? `<h2 class="film-title" id="film-card-title" title="${esc(data.title)}">${esc(data.title)}</h2>` +
        subtitleHtml(data)
      : "") +
    factsHtml(view) +
    genresHtml(view) +
    ratingHtml(view) +
    creditsHtml(view) +
    `</div></div>`;

  let plot = plotHtml(view);
  if (minimal) plot = `<p class="film-empty">No hay más datos de esta película.</p>`;

  return `<div class="film-scroll">${head}${plot}${castHtml(view)}</div>` + footerHtml(data, state);
}
