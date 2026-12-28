import test from 'node:test';
import assert from 'node:assert/strict';
import { montarFicha } from '/biblioteca/js/vistas/ficha.js';
import { montarBusqueda } from '/biblioteca/js/vistas/busqueda.js';
import { CLAVE_SESION, montarCompresion } from '/scriptorium/js/vistas/compresion.js';
import {
	NodoFalso,
	conEntornoFalso,
	crearDocumento,
} from './ayuda-dom.js';

const TITULO = '<img src=x onerror=alert(1)>';

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	return vista;
}

function contieneTituloYNoSeInterpreta(contenido) {
	assert.ok(contenido.textContent.includes(TITULO));
	let inyectado = false;
	(function recorrer(nodo) {
		if (nodo.getAttribute && nodo.getAttribute('src') === 'x') inyectado = true;
		if (nodo.tagName === 'IMG' && nodo.getAttribute && nodo.getAttribute('src') === 'x') inyectado = true;
		for (const hijo of nodo.children) recorrer(hijo);
	})(contenido);
	assert.equal(inyectado, false);
}

test('XSS: el título se pinta como texto en ficha, búsqueda y compresión', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const fila = {
			id: 'plex:item:1',
			kind: 'movie',
			title: TITULO,
			year: 2026,
			dur: 60000,
			size: 1000,
			height: 1080,
			vcodec: 'h264',
			img: '',
			color: '#123456',
			parent: '',
			index: null,
			added: 1700000000,
			nchild: 0,
			nleaf: 0,
			lib: 'plex:library:1',
		};
		const almacen = {
			estado: { red: 'conectado' },
			bibliotecas: () => [{ id: 'plex:library:1', nombre: 'Pelis', tipo: 'movie' }],
			elemento: (id) => (id === fila.id ? fila : null),
			ficha: () => ({
				id: fila.id,
				summary: '',
				genres: [],
				people: [],
				media: [],
			}),
			hijos: () => [],
			buscar: () => ({ total: 1, grupos: [{ tipo: 'movie', filas: [fila] }] }),
			miniatura: () => '',
			alCambiar: () => () => {},
			alEstado: () => () => {},
			cargarFicha: async () => null,
			cargarHijos: async () => [],
		};

		const contenidoFicha = new NodoFalso('div');
		const ficha = montarFicha({
			almacen,
			ruta: { nombre: 'elemento', id: fila.id },
			vistaEl: crearVista(),
			contenidoEl: contenidoFicha,
			armazon: null,
			navegar: () => {},
			api: null,
			dpr: 1,
		});
		contieneTituloYNoSeInterpreta(contenidoFicha);
		ficha.desmontar();

		const contenidoBusqueda = new NodoFalso('div');
		const busqueda = montarBusqueda({
			almacen,
			ruta: { nombre: 'buscar', q: 'img' },
			vistaEl: crearVista(),
			contenidoEl: contenidoBusqueda,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		contieneTituloYNoSeInterpreta(contenidoBusqueda);
		busqueda.desmontar();

		const resultado = {
			total: 1,
			total_saving_bytes: 1000,
			total_encode_seconds: 60,
			candidates: [{
				item_id: fila.id,
				media_id: 'm1',
				title: TITULO,
				codec: 'h264',
				height: 1080,
				size_bytes: 1000,
				saving_bytes: 100,
				saving_ratio: 0.1,
				encode_seconds: 60,
				score: 1,
			}],
		};
		const almacenamiento = {
			getItem: (clave) => (clave === CLAVE_SESION ? JSON.stringify(resultado) : null),
			setItem() {},
			removeItem() {},
		};
		const contenidoCompresion = new NodoFalso('div');
		const compresion = montarCompresion({
			almacen,
			ruta: { nombre: 'compresion' },
			vistaEl: crearVista(),
			contenidoEl: contenidoCompresion,
			armazon: null,
			navegar: () => {},
			api: { candidatos: async () => resultado, trabajos: async () => [] },
			almacenamiento,
		});
		contieneTituloYNoSeInterpreta(contenidoCompresion);
		compresion.desmontar();
	});
});
