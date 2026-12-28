import test from 'node:test';
import assert from 'node:assert/strict';
import { montarMusica } from '../js/vistas/musica.js';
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

function crearAlmacen({ filas = [], detalles = [], hijos = new Map() } = {}) {
	const mapaFilas = new Map(filas.map((fila) => [fila.id, fila]));
	const mapaDetalles = new Map(detalles.map((detalle) => [detalle.id, detalle]));
	const hijosCargados = new Map(hijos);
	const suscriptores = new Set();
	const almacen = {
		estado: { red: 'conectado', version: 'v1', error: '' },
		bibliotecas: () => [{ id: 'plex:library:3', nombre: 'Música', tipo: 'artist', total: filas.length }],
		elemento: (id) => mapaFilas.get(id) || null,
		ficha: (id) => mapaDetalles.get(id) || null,
		hijos: (id) => (hijosCargados.has(id) ? hijosCargados.get(id) : null),
		cargarHijos: async (id) => hijosCargados.get(id) || [],
		cargarFicha: async (id) => mapaDetalles.get(id) || null,
		miniatura: (fila, ancho) => (fila.img ? `/api/biblioteca/img/${ancho}/${fila.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		alEstado() {
			return () => {};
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

function artista() {
	return {
		id: 'plex:artist:1',
		kind: 'artist',
		title: 'Radiohead',
		year: null,
		dur: null,
		size: 0,
		height: null,
		vcodec: '',
		img: 'artist1',
		color: '#203040',
		parent: '',
		index: null,
		added: 1700000000,
		nchild: 2,
		nleaf: 20,
		lib: 'plex:library:3',
	};
}

function album(id, index, title) {
	return {
		id,
		kind: 'album',
		title,
		year: 1997 + index,
		dur: 3000000,
		size: 0,
		height: null,
		vcodec: '',
		img: id.replaceAll(':', '_'),
		color: '#304050',
		parent: 'plex:artist:1',
		index,
		added: 1700000000,
		nchild: 10,
		nleaf: 10,
		lib: 'plex:library:3',
	};
}

function pista(id, index, extra = {}) {
	return {
		id,
		kind: 'track',
		title: `Pista ${index}`,
		year: 1997,
		dur: 240000,
		size: 40000000,
		height: null,
		vcodec: '',
		img: 'album1',
		color: '#405060',
		parent: 'plex:album:1',
		index,
		added: 1700000000,
		nchild: 0,
		nleaf: 0,
		lib: 'plex:library:3',
		...extra,
	};
}

test('artista: pinta retrato, metadatos y rejilla de álbumes 1:1', () => {
	const documento = crearDocumento();
	return conDocumento(documento, () => {
		const art = artista();
		const a1 = album('plex:album:1', 1, 'OK Computer');
		const a2 = album('plex:album:2', 2, 'Kid A');
		const almacen = crearAlmacen({
			filas: [art, a1, a2],
			detalles: [{
				id: art.id,
				summary: '',
				genres: ['Rock alternativo'],
				people: [],
				media: [],
			}],
			hijos: new Map([[art.id, [a1, a2]]]),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarMusica({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: art.id },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const texto = contenido.textContent;
		assert.match(texto, /Radiohead/);
		assert.match(texto, /ARTISTA/);
		assert.match(texto, /2 álbumes/);
		assert.match(texto, /20 pistas/);
		assert.match(texto, /Rock alternativo/);
		assert.match(texto, /OK Computer/);
		assert.match(texto, /Kid A/);
		const portada = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('ficha-portada'));
		assert.ok(portada);
		assert.equal(portada.style.width, '216px');
		assert.ok(portada.classList.contains('redonda'));
		montada.desmontar();
	});
});

test('álbum: pinta pistas y resalta la pista de la ruta', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const art = artista();
		const alb = album('plex:album:1', 1, 'OK Computer');
		const pistas = [
			pista('plex:track:1', 1, { title: 'Airbag' }),
			pista('plex:track:2', 2, { title: 'Paranoid Android' }),
		];
		const almacen = crearAlmacen({
			filas: [art, alb, ...pistas],
			detalles: [{
				id: alb.id,
				summary: '',
				genres: [],
				people: [],
				media: [],
			}],
			hijos: new Map([[alb.id, pistas]]),
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarMusica({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'elemento', id: 'plex:track:2' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await new Promise((r) => setTimeout(r, 0));
		const texto = contenido.textContent;
		assert.match(texto, /OK Computer/);
		assert.match(texto, /Radiohead/);
		assert.match(texto, /Paranoid Android/);
		assert.match(texto, /4 min/);
		const resaltada = buscarEnArbol(contenido, (n) => n.className && String(n.className).split(/\s+/).includes('sel'));
		assert.ok(resaltada);
		assert.match(resaltada.textContent, /Paranoid Android/);
		montada.desmontar();
	});
});
