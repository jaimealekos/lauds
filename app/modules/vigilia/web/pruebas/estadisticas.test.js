import test from 'node:test';
import assert from 'node:assert/strict';
import { formatoDe } from '/js/formato.js';
import { analizarRuta, rutaEstadisticas } from '../js/rutas.js';
import { selectorDeControl, urlDe } from '../js/vistas/estadisticas.js';
import { crearPiezas } from '../js/estadisticas/piezas.js';
import { TANDA_IDEAS, filasIdea, rotuloMas } from '../js/estadisticas/ideas.js';
import { calendario, columnas, dispersion } from '../js/estadisticas/graficas.js';
import { DIMENSIONES, PERIODOS, PINTORES, SECCIONES, barraFiltros, filasVisionados, htmlPersona } from '../js/estadisticas/secciones.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctx = ctxPrueba({ modulos: ['vigilia'] });
const piezas = () => crearPiezas({ ctx, formato: formatoDe(ctx), almacen: null });
const AHORA = Date.UTC(2026, 11, 23, 12) / 1000;
const HOSTIL = '<img src=x onerror=alert(1)>';

globalThis.document ??= { documentElement: { lang: 'es' } };

const ref = (extra = {}) => ({ id: 'plex:movie:1', title: 'El sur', subtitle: '', year: 1983, kind: 'movie', ...extra });
const top = (extra = {}) => ({ key: 'Víctor Erice', id: '', plays: 3, minutes: 280, titles: 2, first: AHORA, last: AHORA, ...extra });
const estado = (extra = {}) => ({
	periodo: '365d', biblioteca: '', cuenta: '', modo: 'month', atras: 0, dimension: 'movies', anyo: 2026, anios: [2026, 2025], ideas: new Map(), ...extra,
});
const ceros = (n) => new Array(n).fill(0);

// Respuestas del servidor sin un solo dato, tal como las describe el contrato.
const VACIAS = {
	resumen: [{ hours: 0, plays: 0, plays_previous: 0, movies: 0, series: 0, episodes: 0, days: 0, best_streak: 0, last: null, peak: null, pulse: [] }],
	detalle: [{ from: AHORA, to: AHORA, plays: 0, hours: 0, movies: 0, series: 0, active_days: 0, by_day: [], clock: ceros(24), top_movies: [], top_series: [], top_directors: [], repeated: [], devices: [] }, { total: 0, rows: [] }],
	tops: [[]],
	ritmos: [{ clock: ceros(24), heat: Array.from({ length: 7 }, () => ceros(24)), calendar: [], slots: ['dawn', 'morning', 'afternoon', 'night'].map((key) => ({ key, plays: 0, genres: [] })), devices: [] }],
	sesiones: [{ count: 0, minutes_median: 0, titles_median: 0, double_bills: 0, marathons: [], doubles: [], thread: [] }],
	hallazgos: [{ new_directors_pct: 0, by_month: [], decades: [], machine: [], wait: { median_days: 0, buckets: [] }, passport: [], twins: [] }],
	biblioteca: [{ coverage: { movies: { seen: 0, total: 0 }, series: { seen: 0, total: 0 }, episodes: { seen: 0, total: 0 } }, pending_hours: 0, pending_bytes: 0, total_bytes: 0, pace_hours_year: 0, years_left: null, debt: [], quits: { total: 0, buckets: ceros(10) }, quit_list: [], intros: { hours: 0, credits_hours: 0 }, rewatched: [], forgotten: [], cold_directors: [] }],
	inspiracion: [[]],
	anyo: [{ year: 2026, plays: 0 }],
};

test('estadísticas de vídeo: cada sección tiene su ruta y lo desconocido cae en Resumen', () => {
	for (const seccion of SECCIONES) {
		assert.deepEqual(analizarRuta(rutaEstadisticas(seccion)), { nombre: 'estadisticas-video', seccion });
	}
	assert.deepEqual(analizarRuta('/estadisticas/'), { nombre: 'estadisticas-video', seccion: 'resumen' });
	assert.equal(analizarRuta('/estadisticas/nada').seccion, 'resumen');
	assert.deepEqual(Object.keys(PINTORES), SECCIONES);
});

test('estadísticas de vídeo: la petición lleva los filtros puestos y calla los vacíos', () => {
	assert.equal(urlDe('tops', estado({ cuenta: 'plex:user:1' }), { dim: 'movies' }), '/api/vigilia/stats/tops?period=365d&account=plex%3Auser%3A1&dim=movies');
	assert.equal(urlDe('detail', estado(), { mode: 'month', back: 0 }), '/api/vigilia/stats/detail?period=365d&mode=month&back=0');
});

test('estadísticas de vídeo: sin datos, ninguna sección se rompe ni enseña NaN', () => {
	for (const seccion of SECCIONES) {
		const html = PINTORES[seccion].html(piezas(), VACIAS[seccion], estado());
		assert.ok(html.length > 0, seccion);
		assert.doesNotMatch(html, /NaN|undefined|Infinity|vigilia\.stats\./, seccion);
	}
});

test('estadísticas de vídeo: los rótulos de filtros y dimensiones existen', () => {
	const p = piezas();
	const info = { libraries: [{ id: 'l1', name: HOSTIL }], accounts: [{ id: 'c1', name: 'Ana' }, { id: 'c2', name: '' }], read_at: AHORA };
	const barra = barraFiltros(p, 'resumen', estado({ cuenta: 'c1' }), info);
	for (const periodo of PERIODOS) assert.ok(barra.includes(`data-periodo="${periodo}"`));
	assert.match(barra, /value="c1" selected/);
	assert.ok(!barra.includes('<img'));
	assert.doesNotMatch(barra, /vigilia\.stats\./);
	assert.equal(barraFiltros(p, 'anyo', estado(), info), '');
	for (const dimension of DIMENSIONES) {
		assert.doesNotMatch(PINTORES.tops.html(p, [[top()]], estado({ dimension })), /vigilia\.stats\./);
	}
});

test('estadísticas de vídeo: las líneas de Hallazgos y Biblioteca llevan leyenda', () => {
	const p = piezas();
	const mes = { key: '2026-11', movies: 2, series: 1, directors: 1, pending: 3, added: 2, watched: 1 };
	const hallazgos = PINTORES.hallazgos.html(p, [{ ...VACIAS.hallazgos[0], by_month: [mes] }], estado());
	const biblioteca = PINTORES.biblioteca.html(p, [{ ...VACIAS.biblioteca[0], debt: [mes] }], estado());
	for (const html of [hallazgos, biblioteca]) assert.equal(html.match(/class="ls-leyenda"/g).length, 1);
});

test('estadísticas de vídeo: el control enfocado se reconoce tras repintar', () => {
	const nodo = (attributes) => ({ attributes: Object.entries(attributes).map(([name, value]) => ({ name, value })) });
	assert.equal(selectorDeControl(nodo({ class: 'activo', 'data-periodo': '30d' })), '[data-periodo="30d"]');
	assert.equal(selectorDeControl(nodo({ 'data-persona': 'A "B"' })), '[data-persona="A \\"B\\""]');
	assert.equal(selectorDeControl(nodo({ class: 'x' })), '');
});

test('estadísticas de vídeo: lo que viene del catálogo sale escapado', () => {
	const p = piezas();
	const malo = ref({ title: HOSTIL });
	p.cuentas.set(HOSTIL, HOSTIL);
	const trozos = [
		PINTORES.tops.html(p, [[top({ key: HOSTIL })]], estado({ dimension: 'directors' })),
		filasVisionados(p, [{ at: AHORA, ref: malo, account: HOSTIL, device: '', minutes: 90 }]).html,
		PINTORES.sesiones.html(p, [{ ...VACIAS.sesiones[0], thread: [{ ref: malo, at: AHORA, link: '' }, { ref: malo, at: AHORA, link: HOSTIL }], marathons: [{ at: AHORA, title: HOSTIL, episodes: 3, minutes: 90 }] }], estado()),
		PINTORES.hallazgos.html(p, [{ ...VACIAS.hallazgos[0], machine: [{ id: 'x', title: HOSTIL, year: 1983, at: AHORA }], passport: [{ key: HOSTIL, at: AHORA, ref: malo }], twins: [{ account: 'a', name: HOSTIL, shared: 1, theirs: 2, mine: 3 }] }], estado()),
		htmlPersona(p, { name: HOSTIL, roles: ['director'], plays: 1, hours: 2, first: AHORA, last: AHORA, by_month: [], films: [{ ref: malo, seen: false, plays: 0, rating: 8 }], seen: 0, total: 1 }),
	];
	for (const html of trozos) assert.ok(!html.includes('<img src=x'), html.slice(0, 200));
});

test('estadísticas de vídeo: un título borrado se lee, pero no enlaza', () => {
	const p = piezas();
	assert.match(p.enlace(ref()), /^<a class="ls-ir" href="/);
	assert.equal(p.enlace(ref({ id: '' })), '<span>El sur</span>');
	assert.match(p.enlace(ref({ kind: 'episode', title: 'Serie', subtitle: 'T1 · E2' })), /Serie · T1 · E2/);
});

test('estadísticas de vídeo: la tabla uno a uno separa los días y sigue donde se quedó', () => {
	const p = piezas();
	const fila = (at) => ({ at, ref: ref(), account: 'Ana', device: '', minutes: 0 });
	const primera = filasVisionados(p, [fila(AHORA), fila(AHORA - 60), fila(AHORA - 2 * 86400)]);
	assert.equal(primera.html.match(/ls-dia-sep/g).length, 2);
	const segunda = filasVisionados(p, [fila(AHORA - 2 * 86400 - 60)], primera.dia);
	assert.doesNotMatch(segunda.html, /ls-dia-sep/);
	p.cuentas.set('plex:user:1', 'Ana');
	assert.match(filasVisionados(p, [{ ...fila(AHORA), account: 'plex:user:1' }]).html, /<td>Ana<\/td>/);
});

test('estadísticas de vídeo: las ideas se pintan por tandas, con el resto a un clic', () => {
	const p = piezas();
	const items = Array.from({ length: TANDA_IDEAS + 3 }, (_, i) => ({ ref: ref({ title: `P${i}` }), key: '', n: 85, total: 0, minutes: 90, at: AHORA, detail: [] }));
	const e = estado();
	const html = PINTORES.inspiracion.html(p, [[{ type: 'gems', items }, { type: 'desconocida', items }]], e);
	assert.equal(html.match(/<li>/g).length, TANDA_IDEAS);
	assert.ok(!html.includes('desconocida'));
	assert.equal(e.ideas.get('gems').pintadas, TANDA_IDEAS);
	assert.ok(html.includes(rotuloMas(p, TANDA_IDEAS, items.length)));
	assert.equal(filasIdea(p, { type: 'gems', items }, TANDA_IDEAS, items.length).match(/<li>/g).length, 3);
});

test('estadísticas de vídeo: gráficas propias con un solo dato y sin ninguno', () => {
	const cifra = String;
	const cal = { hasta: '2026-12-23', rotulo: 'r', columnas: [], mes: () => 'dic', diaSemana: () => 'lun' };
	assert.equal(calendario([], cal).dibujo, '');
	assert.match(calendario([{ dia: '2026-12-23', valor: 2, nota: 'n' }], cal).dibujo, /<title>n<\/title>/);
	const meses = calendario([{ dia: '2026-01-02', valor: 1, nota: 'n' }], { ...cal, mes: (ms) => `m${new Date(ms).getUTCMonth()}` }).dibujo;
	assert.equal(meses.match(/>m11</g).length, 1, 'solo el diciembre del final: el del principio pisaría a enero');
	const ejes = { rotulo: 'r', columnas: [], fechaEje: cifra };
	assert.equal(dispersion([], ejes).dibujo, '');
	assert.doesNotMatch(dispersion([{ x: AHORA, y: 1983, nota: 'n' }], ejes).dibujo, /NaN/);
	assert.equal(columnas([{ nombre: 'a', valor: 0 }], { rotulo: 'r', columnas: [], cifra }).dibujo, '');
	assert.doesNotMatch(columnas([{ nombre: 'a', valor: 1 }], { rotulo: 'r', columnas: [], cifra }).dibujo, /NaN/);
});
