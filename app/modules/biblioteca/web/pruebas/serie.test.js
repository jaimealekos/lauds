import test from 'node:test';
import assert from 'node:assert/strict';
import { montarSerie } from '../js/vistas/serie.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['biblioteca'] });

async function conDocumento(documento, fn) {
	const documentoAnterior = globalThis.document;
	const ventanaAnterior = globalThis.window;
	globalThis.document = documento;
	globalThis.window = { addEventListener() {}, removeEventListener() {} };
	try {
		return await fn();
	} finally {
		if (documentoAnterior === undefined) delete globalThis.document;
		else globalThis.document = documentoAnterior;
		if (ventanaAnterior === undefined) delete globalThis.window;
		else globalThis.window = ventanaAnterior;
	}
}

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function crearAlmacen({ filas = [], detalles = [], hijos = new Map(), cargarHijos } = {}) {
	const mapaFilas = new Map(filas.map((fila) => [fila.id, fila]));
	const mapaDetalles = new Map(detalles.map((detalle) => [detalle.id, detalle]));
	const hijosCargados = new Map(hijos);
	const suscriptores = new Set();
	const suscriptoresEstado = new Set();
	const almacen = {
		estado: { red: 'conectado', version: 'v1', error: '' },
		bibliotecas: () => [{ id: 'plex:library:2', nombre: 'Series', tipo: 'show', total: filas.length }],
		elemento: (id) => mapaFilas.get(id) || null,
		ficha: (id) => mapaDetalles.get(id) || null,
		hijos: (id) => (hijosCargados.has(id) ? hijosCargados.get(id) : null),
		cargarHijos: async (id) => {
			if (cargarHijos) {
				const resultado = await cargarHijos(id);
				hijosCargados.set(id, resultado);
				return resultado;
			}
			const resultado = hijosCargados.get(id) || [];
			hijosCargados.set(id, resultado);
			return resultado;
		},
		cargarFicha: async (id) => mapaDetalles.get(id) || null,
		miniatura: (fila, ancho) => (fila.img ? `/api/biblioteca/img/${ancho}/${fila.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		alEstado(fn) {
			suscriptoresEstado.add(fn);
			return () => suscriptoresEstado.delete(fn);
		},
		ponerFila(fila) {
			mapaFilas.set(fila.id, fila);
		},
		quitarFila(id) {
			mapaFilas.delete(id);
		},
		emitirCambio(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
	return almacen;
}

function serieBase() {
	return {
		id: 'plex:show:1',
		kind: 'show',
		title: 'Los Soprano',
		year: 1999,
		dur: null,
		size: 0,
		height: null,
		vcodec: '',
		img: 'show1',
		color: '#223344',
		parent: '',
		index: null,
		added: 1700000000,
		nchild: 2,
		nleaf: 12,
		lib: 'plex:library:2',
	};
}

function temporada(id, index, nchild = 6) {
	return {
		id,
		kind: 'season',
		title: `Temporada ${index}`,
		year: 1999,
		dur: null,
		size: 0,
		height: null,
		vcodec: '',
		img: id.replaceAll(':', '_'),
		color: '#445566',
		parent: 'plex:show:1',
		index,
		added: 1700000000,
		nchild,
		nleaf: nchild,
		lib: 'plex:library:2',
	};
}

function episodio(id, index, extra = {}) {
	return {
		id,
		kind: 'episode',
		title: `Episodio ${index}`,
		year: 1999,
		dur: 3300000,
		size: 1200000000,
		height: 1080,
		vcodec: 'h264',
		img: `ep${index}`,
		color: '#556677',
		parent: 'plex:season:1',
		index,
		added: 1700000000,
		nchild: 0,
		nleaf: 0,
		lib: 'plex:library:2',
		...extra,
	};
}

test('serie: pinta héroe de serie y rejilla de temporadas con enlaces', () => {
	const documento = crearDocumento();
	return conDocumento(documento, () => {
		const show = serieBase();
		const t1 = temporada('plex:season:1', 1);
		const t2 = temporada('plex:season:2', 2, 10);
		const almacen = crearAlmacen({
			filas: [show, t1, t2],
			detalles: [{
				id: show.id,
				summary: 'Una familia mafiosa.',
				genres: ['Drama'],
				studio: 'HBO',
				people: [],
				media: [],
			}],
			hijos: new Map([[show.id, [t1, t2]]]),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarSerie({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: show.id },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const texto = contenido.textContent;
		assert.match(texto, /Los Soprano/);
		assert.match(texto, /SERIE/);
		assert.match(texto, /2 temporadas/);
		assert.match(texto, /12 episodios/);
		assert.match(texto, /HBO/);
		assert.match(texto, /Una familia mafiosa/);
		assert.match(texto, /Temporada 1/);
		assert.match(texto, /6 episodios/);
		assert.match(texto, /Temporada 2/);
		assert.match(texto, /10 episodios/);
		const enlaces = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && nodo.className && String(nodo.className).includes('tarjeta')) enlaces.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(enlaces.length, 2);
		assert.equal(enlaces[0].href, '/elemento/plex:season:1');
		montada.desmontar();
	});
});

test('serie: si los hijos no están en memoria pinta un panel fijo y los carga', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const show = serieBase();
		const t1 = temporada('plex:season:1', 1);
		let resolver = null;
		const almacen = crearAlmacen({
			filas: [show, t1],
			hijos: new Map(),
			cargarHijos: () => new Promise((r) => {
				resolver = () => r([t1]);
			}),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarSerie({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: show.id },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.ok(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('panel-carga')));
		await new Promise((r) => setTimeout(r, 0));
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /Temporada 1/);
		montada.desmontar();
	});
});

test('serie: al redimensionar o cambiar tamaño mientras cargan los hijos no pinta «Sin temporadas»', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const show = serieBase();
		const t1 = temporada('plex:season:1', 1);
		let resolver = null;
		const almacen = crearAlmacen({
			filas: [show, t1],
			hijos: new Map(),
			cargarHijos: () => new Promise((r) => {
				resolver = () => r([t1]);
			}),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarSerie({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: show.id },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await new Promise((r) => setTimeout(r, 0));
		montada.alRedimensionar();
		montada.cambiarTamano(200);
		assert.doesNotMatch(contenido.textContent, /Sin temporadas/);
		assert.ok(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('panel-carga')));
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /Temporada 1/);
		montada.desmontar();
	});
});

test('temporada: lista virtualizada de episodios de 70 px con solo lo visible', () => {
	const documento = crearDocumento();
	return conDocumento(documento, () => {
		const show = serieBase();
		const season = temporada('plex:season:1', 1, 100);
		const episodios = [];
		for (let i = 1; i <= 100; i++) episodios.push(episodio(`plex:episode:${i}`, i));
		const almacen = crearAlmacen({
			filas: [show, season, ...episodios],
			detalles: episodios.map((ep) => ({
				id: ep.id,
				summary: `Sinopsis de ${ep.title}`,
				genres: [],
				people: [],
				media: [],
			})),
			hijos: new Map([[season.id, episodios]]),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarSerie({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: season.id },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('fila-episodio')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.ok(filas.length > 0 && filas.length < 20);
		assert.ok(filas.some((fila) => fila.textContent.includes('Episodio 1')));
		assert.ok(filas.every((fila) => !fila.style.height));
		assert.ok(!filas.some((fila) => fila.textContent.includes('Episodio 90')));
		almacen.quitarFila(season.id);
		almacen.emitirCambio({ bibliotecas: new Set(), ids: new Set([season.id]) });
		assert.match(contenido.textContent, /Este elemento ya no está en Plex/);
		montada.desmontar();
	});
});
