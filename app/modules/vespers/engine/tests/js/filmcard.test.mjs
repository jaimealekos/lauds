// Pruebas de la ficha de película (filmcard.js y placeFilmCard de filmpop.js,
// docs/UI.md §14.7). Sin DOM y sin red.

import { test } from "node:test";
import assert from "node:assert/strict";

import { filmCardHtml } from "../../orxata/static/js/filmcard.js";
import {
  placeFilmCard,
  OPEN_DELAY_MS,
  CLOSE_DELAY_MS,
  SWITCH_DELAY_MS,
  WARM_MS,
} from "../../orxata/static/js/filmpop.js";

const NARROW = "\u202f";

const CAST = [
  { name: "Tim Robbins", character: "Andy Dufresne", photo: "https://x.test/1.jpg" },
  { name: "Morgan Freeman", character: "Ellis Boyd 'Red' Redding", photo: "https://x.test/2.jpg" },
  { name: "Bob Gunton", character: "Warden Norton", photo: null },
  { name: "William Sadler", character: "Heywood", photo: "https://x.test/4.jpg" },
  { name: "Clancy Brown", character: "Capitán Hadley", photo: "https://x.test/5.jpg" },
  { name: "Gil Bellows", character: "Tommy", photo: null },
  { name: "James Whitmore", character: "Brooks Hatlen", photo: "https://x.test/7.jpg" },
  { name: "Mark Rolston", character: "Bogs Diamond", photo: "https://x.test/8.jpg" },
  { name: "Noveno Actor", character: "Extra", photo: "https://x.test/9.jpg" },
];

const FILM = {
  imdb: "tt0111161",
  url: "https://www.imdb.com/title/tt0111161/",
  title: "Cadena perpetua",
  original_title: "The Shawshank Redemption",
  year: 1994,
  certificate: "13",
  runtime_min: 142,
  countries: ["Estados Unidos"],
  genres: ["Drama", "Crimen"],
  rating: 9.3,
  votes: 3250750,
  metascore: 82,
  plot: "Andy Dufresne es encarcelado por el asesinato de su esposa.",
  poster: "https://x.test/poster.jpg",
  directors: ["Frank Darabont"],
  writers: ["Stephen King", "Frank Darabont"],
  cast: CAST,
};

const META = {
  imdb: "tt0111161",
  title: "Cadena perpetua (1994) [1080p] [BluRay]",
  imdb_title: "Cadena perpetua",
  imdb_year: 1994,
  image: "https://x.test/small.jpg",
  mpa_rating: "13",
  runtime: "142",
  language: "en",
  genres: ["Drama", "Crimen"],
  rating: 9.3,
  synopsis: "Sinopsis de respaldo.",
  trailer: "https://www.youtube.com/watch?v=x",
};

test("ficha completa: título, original, créditos, reparto, nota, votos y enlaces", () => {
  const html = filmCardHtml(FILM, null, "ready");
  assert.match(html, /id="film-card-title"[^>]*>Cadena perpetua</);
  assert.match(html, /The Shawshank Redemption · 1994/);
  assert.match(html, /class="num film-score">9,3</);
  assert.match(html, /Póster de Cadena perpetua/);
  assert.match(html, /href="https:\/\/www\.imdb\.com\/title\/tt0111161\/"/);
  assert.match(html, /Dirección/);
  assert.match(html, /Frank Darabont/);
  assert.match(html, /Guion/);
  assert.match(html, /Stephen King, Frank Darabont/);
  assert.match(html, /Reparto/);
  for (const member of CAST.slice(0, 8)) {
    assert.ok(html.includes(member.name), `falta ${member.name}`);
  }
  // Solo los 8 primeros.
  assert.equal(html.includes("Noveno Actor"), false);
  assert.match(html, /Andy Dufresne es encarcelado/);
  assert.match(html, /film-meta-hi[^>]*>82</);
  assert.match(html, /Metascore/);
  assert.match(html, /2 h 22 min/);
});

test("título original solo si difiere; los países se recortan a 3 + resto", () => {
  const same = filmCardHtml({ ...FILM, original_title: null }, null, "ready");
  assert.equal(same.includes("The Shawshank Redemption"), false);
  assert.match(same, /film-original">1994</);

  const many = filmCardHtml(
    { ...FILM, original_title: null, countries: ["Estados Unidos", "Reino Unido", "Francia", "Italia", "Alemania"] },
    null,
    "ready",
  );
  assert.match(many, /Estados Unidos, Reino Unido, Francia \+2/);
  assert.match(many, /title="Estados Unidos, Reino Unido, Francia, Italia, Alemania"/);
});

test("respaldo con film null: cada estado pinta lo suyo", () => {
  const notfound = filmCardHtml(null, META, "notfound");
  assert.match(notfound, /Cadena perpetua/);
  assert.match(notfound, /Sin ficha de IMDb/);
  assert.match(notfound, /2 h 22 min/);
  assert.match(notfound, /inglés/);
  assert.match(notfound, /film-genre">Drama</);
  assert.equal(notfound.includes("Dirección"), false);
  assert.equal(notfound.includes("Reparto"), false);
  assert.equal(notfound.includes("film-votes"), false);
  assert.equal(notfound.includes("film-metascore"), false);
  assert.match(notfound, /href="https:\/\/www\.imdb\.com\/title\/tt0111161\/"/);
  assert.match(notfound, /https:\/\/www\.youtube\.com\/watch\?v=x/);

  const unavailable = filmCardHtml(null, META, "unavailable");
  assert.match(unavailable, /IMDb no responde/);
  assert.match(unavailable, /data-film-retry/);

  const disabled = filmCardHtml(null, META, "disabled");
  assert.match(disabled, /Ficha no disponible/);
});

test("estado de carga: título real, esqueleto en el resto y pie activo", () => {
  const html = filmCardHtml(null, META, "loading");
  assert.match(html, /id="film-card-title"[^>]*>Cadena perpetua</);
  assert.match(html, /film-original">1994</);
  assert.match(html, /film-skel/);
  assert.match(html, /src="https:\/\/x\.test\/small\.jpg"/);
  assert.match(html, /href="https:\/\/www\.imdb\.com\/title\/tt0111161\/"/);
});

test("sin respaldo: mínimo digno con aviso y pie", () => {
  const html = filmCardHtml(null, { imdb: "tt0111161" }, "notfound");
  assert.match(html, /No hay más datos de esta película\./);
  assert.match(html, /href="#i-film"/);
  assert.match(html, /Sin ficha de IMDb/);
});

test("el title de los votos exactos agrupa siempre los millares", () => {
  const html = filmCardHtml({ ...FILM, votes: 5287 }, null, "ready");
  assert.match(html, /class="film-votes" title="5\.287 votos">5\.287 votos</);
});

test("el esqueleto de sinopsis pinta 6 barras; la hoja muestra las seis por CSS", () => {
  const html = filmCardHtml(null, META, "loading");
  const bars = html.match(/film-skel-plot/g) || [];
  assert.equal(bars.length, 6);
});

test("escapa todos los textos y descarta las URLs no http(s)", () => {
  const html = filmCardHtml(
    {
      title: "<b>x</b>",
      original_title: "<i>o</i>",
      plot: "<script>p</script>",
      directors: ["<img>"],
      writers: ['a"b'],
      genres: ["<x>"],
      cast: [{ name: "<b>N</b>", character: "<i>c</i>", photo: "javascript:alert(1)" }],
      poster: "javascript:alert(1)",
      url: "javascript:alert(1)",
    },
    { imdb: "tt0111161", image: "javascript:x", trailer: "javascript:y" },
    "ready",
  );
  assert.equal(html.includes("<script>"), false);
  assert.equal(html.includes("<b>"), false);
  assert.equal(html.includes("<img>"), false);
  assert.equal(html.includes("javascript:"), false);
  assert.match(html, /&lt;b&gt;x&lt;\/b&gt;/);
  assert.match(html, /&lt;script&gt;p&lt;\/script&gt;/);
  assert.match(html, /film-cast-initials/);
  assert.match(html, /href="https:\/\/www\.imdb\.com\/title\/tt0111161\/"/);
});

// --- Retardos de la ficha (docs/UI.md §14.7.4) ---

test("los retardos doblan apertura y cambio; cierre y modo caliente no cambian", () => {
  assert.equal(OPEN_DELAY_MS, 800);
  assert.equal(SWITCH_DELAY_MS, 200);
  assert.equal(CLOSE_DELAY_MS, 250);
  assert.equal(WARM_MS, 500);
});

// --- placeFilmCard (docs/UI.md §14.7.4) ---

const VIEWPORT = { w: 1400, h: 900 };
const SIZE = { w: 640, h: 400 };

test("placeFilmCard prefiere la derecha y ancla el borde superior 24px arriba", () => {
  const out = placeFilmCard({ top: 100, right: 200, bottom: 120, left: 100 }, SIZE, VIEWPORT);
  assert.equal(out.side, "right");
  assert.equal(out.left, 212);
  assert.equal(out.top, 76);
});

test("placeFilmCard cae a la izquierda si no cabe a la derecha", () => {
  const out = placeFilmCard({ top: 100, right: 1200, bottom: 120, left: 1100 }, SIZE, VIEWPORT);
  assert.equal(out.side, "left");
  assert.equal(out.left, 448);
  assert.equal(out.top, 76);
});

test("placeFilmCard cae debajo y limita el alto al hueco", () => {
  const out = placeFilmCard({ top: 400, right: 900, bottom: 420, left: 300 }, SIZE, VIEWPORT);
  assert.equal(out.side, "below");
  assert.equal(out.left, 300);
  assert.equal(out.top, 428);
  assert.equal(out.maxHeight, 456);
});

test("placeFilmCard sube encima si debajo no hay 320px y arriba hay más sitio", () => {
  const out = placeFilmCard({ top: 800, right: 900, bottom: 820, left: 300 }, SIZE, VIEWPORT);
  assert.equal(out.side, "above");
  assert.equal(out.top, 392);
  assert.equal(out.maxHeight, 776);
});

test("placeFilmCard ajusta al borde por arriba y por la izquierda", () => {
  const topEdge = placeFilmCard({ top: 10, right: 200, bottom: 30, left: 100 }, SIZE, VIEWPORT);
  assert.equal(topEdge.top, 16);

  const leftEdge = placeFilmCard({ top: 400, right: 1000, bottom: 420, left: 5 }, SIZE, VIEWPORT);
  assert.equal(leftEdge.side, "below");
  assert.equal(leftEdge.left, 16);
});
