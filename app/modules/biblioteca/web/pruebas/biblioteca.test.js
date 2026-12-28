import test from 'node:test';
import assert from 'node:assert/strict';
import { montarBiblioteca } from '../js/vistas/biblioteca.js';
import {
	NodoFalso,
	buscarEnArbol,
	conEntornoFalso,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['biblioteca'] });

function filasDe(total, lib) {
	const filas = [];
	for (let i = 0; i < total; i++) {
		filas.push({
			id: `item:${i}`,
			kind: 'movie',
			title: `Título ${i}`,
			sort: `titulo ${i}`,
			parent: '',
			index: i,
			year: 2000 + (i % 10),
			added: 1700000000 + i,
			size: 1000 + i,
			dur: 60000,
			vcodec: 'h264',
			height: 1080,
			img: `img${i}`,
			color: '#123456',
			nchild: 0,
			nleaf: 0,
			lib,
		});
	}
	return filas;
}

function crearAlmacenFalso(filas, biblioteca) {
	let actuales = filas.slice();
	const suscriptores = new Set();
	const miniaturaLlamadas = [];
	return {
		miniaturaLlamadas,
		bibliotecas: () => [{ ...biblioteca, total: actuales.length }],
		elementos: () => actuales,
		miniatura(fila, ancho) {
			miniaturaLlamadas.push({ id: fila.id, ancho });
			return `/api/biblioteca/img/${ancho}/${fila.img}.jpg`;
		},
		elemento: (id) => actuales.find((fila) => fila.id === id) || null,
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		cambiarFilas(nuevas) {
			actuales = nuevas.slice();
		},
		emitir(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
}

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 100000 });
	vista.scrollTop = 0;
	return vista;
}

function montar(almacen, id, vista, contenido, opciones = {}) {
	return montarBiblioteca({
		ctx: ctxEspanol,
		almacen,
		ruta: {
			nombre: 'biblioteca',
			id,
			vista: opciones.vista || 'rejilla',
			orden: 'titulo',
			desc: false,
		},
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		esPop: opciones.esPop ?? false,
		scrollHistorial: opciones.scrollHistorial ?? null,
		tamano: 158,
	});
}

test('biblioteca: al volver con scroll guardado pinta solo las filas visibles en un render', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const filas = filasDe(1000, 'lib-grid');
		const almacen = crearAlmacenFalso(filas, {
			id: 'lib-grid',
			nombre: 'Pelis',
			tipo: 'movie',
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');

		const primera = montar(almacen, 'lib-grid', vista, contenido);
		vista.scrollTop = 3300;
		primera.desmontar();
		vista.scrollTop = 0;
		almacen.miniaturaLlamadas.length = 0;

		const segunda = montar(almacen, 'lib-grid', vista, contenido);
		assert.equal(vista.scrollTop, 3300);
		const indices = almacen.miniaturaLlamadas.map(({ id }) => Number(id.split(':')[1]));
		assert.equal(indices.length, 54);
		assert.ok(indices.every((indice) => indice >= 42 && indice <= 95));
		segunda.desmontar();
	});
});

test('biblioteca: la actualización en caliente conserva el ancla y el foco', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const filas = filasDe(100, 'lib-list');
		const almacen = crearAlmacenFalso(filas, {
			id: 'lib-list',
			nombre: 'Pelis',
			tipo: 'movie',
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, 'lib-list', vista, contenido, {
			vista: 'lista',
			esPop: true,
			scrollHistorial: 500,
		});
		assert.equal(vista.scrollTop, 500);
		const nodo = buscarEnArbol(contenido, (n) => n.dataset && n.dataset.elemento === 'item:11');
		assert.ok(nodo);
		nodo.focus();
		assert.equal(documento.activeElement, nodo);

		const nuevas = [0, 1, 2].map((i) => ({
			...filas[0],
			id: `nuevo:${i}`,
			title: `Nuevo ${i}`,
			img: `nuevo${i}`,
		})).concat(filas);
		almacen.cambiarFilas(nuevas);
		almacen.emitir({
			bibliotecas: new Set(['lib-list']),
			ids: new Set(),
		});

		assert.equal(vista.scrollTop, 608);
		assert.equal(documento.activeElement, nodo);
		assert.equal(nodo.dataset.indice, '14');
		assert.equal(nodo.style.top, `${14 * 36}px`);
		assert.equal(buscarEnArbol(contenido, (n) => n === nodo), nodo);
		montada.desmontar();
	});
});
