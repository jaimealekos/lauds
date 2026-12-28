import test from 'node:test';
import assert from 'node:assert/strict';
import { pestanasDeRuta } from '../js/pestanas.js';
import { Armazon } from '../js/armazon.js';
import { ctxPrueba } from './textos-prueba.js';
import {
	NodoFalso,
	buscarEnArbol,
	conEntornoFalso,
	crearDocumento,
} from './ayuda-dom.js';

const todas = () => true;

function sinMusica(ruta) {
	return ruta !== '/lauds/revisar' && ruta !== '/lauds/config';
}

test('pestañas: las cuatro rutas pertenecen a su grupo y marcan su pestaña', () => {
	assert.deepEqual(pestanasDeRuta('/salud', todas), {
		grupo: 'salud',
		pestanas: [
			{ clave: 'core.pestanas.video', ruta: '/salud', activa: true },
			{ clave: 'core.pestanas.sonido', ruta: '/lauds/revisar', activa: false },
		],
	});
	assert.deepEqual(pestanasDeRuta('/lauds/revisar', todas), {
		grupo: 'salud',
		pestanas: [
			{ clave: 'core.pestanas.video', ruta: '/salud', activa: false },
			{ clave: 'core.pestanas.sonido', ruta: '/lauds/revisar', activa: true },
		],
	});
	assert.deepEqual(pestanasDeRuta('/ajustes', todas), {
		grupo: 'ajustes',
		pestanas: [
			{ clave: 'core.pestanas.general', ruta: '/ajustes', activa: true },
			{ clave: 'core.pestanas.sonido', ruta: '/lauds/config', activa: false },
		],
	});
	assert.deepEqual(pestanasDeRuta('/lauds/config', todas), {
		grupo: 'ajustes',
		pestanas: [
			{ clave: 'core.pestanas.general', ruta: '/ajustes', activa: false },
			{ clave: 'core.pestanas.sonido', ruta: '/lauds/config', activa: true },
		],
	});
});

test('pestañas: las subrutas siguen en su pestaña y las rutas ajenas no tienen grupo', () => {
	const salud = pestanasDeRuta('/salud/idioma', todas);
	assert.equal(salud.grupo, 'salud');
	assert.equal(salud.pestanas[0].activa, true);
	assert.equal(salud.pestanas[1].activa, false);

	const duplicado = pestanasDeRuta('/salud/duplicado/imdb:tt1', todas);
	assert.equal(duplicado.grupo, 'salud');
	assert.equal(duplicado.pestanas[0].activa, true);

	const revisar = pestanasDeRuta('/lauds/revisar/extra', todas);
	assert.equal(revisar.grupo, 'salud');
	assert.equal(revisar.pestanas[1].activa, true);

	const ancla = pestanasDeRuta('/lauds/config/modulos', todas);
	assert.equal(ancla.grupo, 'ajustes');
	assert.equal(ancla.pestanas[1].activa, true);

	assert.equal(pestanasDeRuta('/lauds/configx', todas), null);
	assert.equal(pestanasDeRuta('/biblioteca/1', todas), null);
	assert.equal(pestanasDeRuta('/saludx', todas), null);
});

test('pestañas: con menos de dos pestañas existentes no hay grupo', () => {
	assert.deepEqual(pestanasDeRuta('/salud', () => true), pestanasDeRuta('/salud', todas));
	assert.equal(pestanasDeRuta('/salud', sinMusica), null, 'sin Música no hay grupo de Salud');
	assert.equal(pestanasDeRuta('/ajustes', sinMusica), null, 'sin Música no hay grupo de Ajustes');
	assert.equal(pestanasDeRuta('/salud', (ruta) => ruta === '/lauds/revisar'), null);
	assert.equal(pestanasDeRuta('/salud', (ruta) => ruta === '/salud'), null);
	assert.equal(pestanasDeRuta('/lauds/revisar', (ruta) => ruta === '/lauds/revisar'), null);
});

function montarArmazon({ modoInicial = 'video', idiomaIngles = false } = {}) {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const velo = new NodoFalso('div');
	const modos = new NodoFalso('div');
	const top = new NodoFalso('header');
	const vista = new NodoFalso('div');
	const centro = new NodoFalso('main');
	centro.appendChild(top);
	centro.appendChild(vista);
	const documento = crearDocumento({
		ids: { rail, 'controles-vista': controles, velo, modos, top, vista },
	});
	const almacen = {
		bibliotecas: () => [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
		elemento: () => null,
		alCambiar: () => () => {},
		alEstado: () => () => {},
		estado: { red: 'conectado', version: 'v1' },
		salud: () => null,
	};
	const cambiosModo = [];
	const es = ctxPrueba();
	const en = ctxPrueba({ idioma: 'en' });
	let ingles = idiomaIngles;
	const t = (clave, parametros) => (ingles ? en.t(clave, parametros) : es.t(clave, parametros));
	let armazon = null;
	conEntornoFalso(documento, () => {
		armazon = new Armazon({
			almacen,
			rutas: { puedeAtras: () => false, puedeAdelante: () => false, atras() {}, adelante() {} },
			ctx: es,
			t,
			modoInicial,
			rutaInicioVideo: '/video',
			menus: [
				{ clave: 'core.nav.salud', ruta: '/salud', icono: 'salud', orden: 20 },
				{ clave: 'core.menu.ajustes', ruta: '/ajustes', icono: 'ajustes', orden: 90 },
			],
			resuelve: todas,
			alCambiarModo: (modo) => cambiosModo.push(modo),
		});
		armazon.montar();
		if (armazon.menuOrden && typeof armazon.menuOrden.querySelectorAll !== 'function') {
			armazon.menuOrden.querySelectorAll = () => [];
		}
	});
	return {
		armazon,
		rail,
		vista,
		centro,
		documento,
		cambiosModo,
		ponerIngles(valor) { ingles = valor; },
		cerrar() {
			conEntornoFalso(documento, () => armazon.destruir());
		},
	};
}

test('armazón: pinta las pestañas entre .top y .vista, marca la activa y las oculta al salir', () => {
	const mundo = montarArmazon();
	try {
		const { armazon, centro } = mundo;
		const nav = buscarEnArbol(centro, (n) => n.tagName === 'NAV' && n.classList.contains('pestanas'));
		assert.ok(nav, 'falta el nav de pestañas en .centro');
		assert.equal(centro.children.indexOf(nav), centro.children.indexOf(mundo.vista) - 1);
		assert.ok(centro.children.indexOf(nav) > centro.children.indexOf(centro.children[0]));
		assert.equal(nav.hidden, true);

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'salud' }, { modulo: 'biblioteca', definicion: { nombre: 'salud' } });
		});
		assert.equal(nav.hidden, false);
		assert.equal(nav.getAttribute('aria-label'), 'Salud');
		assert.equal(nav.children.length, 2);
		assert.equal(nav.children[0].tagName, 'A');
		assert.equal(nav.children[0].href, '/salud');
		assert.equal(nav.children[0].textContent, 'Vídeo');
		assert.equal(nav.children[0].getAttribute('aria-current'), 'page');
		assert.equal(nav.children[1].href, '/lauds/revisar');
		assert.equal(nav.children[1].textContent, 'Sonido');
		assert.equal(nav.children[1].getAttribute('aria-current'), null);

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'lauds', hash: '#/revisar' }, {
				modulo: 'lauds',
				definicion: { nombre: 'lauds', modulo: 'lauds' },
			});
		});
		assert.equal(nav.children[0].getAttribute('aria-current'), null);
		assert.equal(nav.children[1].getAttribute('aria-current'), 'page');

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'ajustes' }, { modulo: null, definicion: { nombre: 'ajustes' } });
		});
		assert.equal(nav.getAttribute('aria-label'), 'Ajustes');
		assert.equal(nav.children[0].href, '/ajustes');
		assert.equal(nav.children[0].textContent, 'General');
		assert.equal(nav.children[1].href, '/lauds/config');
		assert.equal(nav.children[1].textContent, 'Sonido');

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'biblioteca', id: 'pelis' }, {
				modulo: 'biblioteca',
				definicion: { nombre: 'biblioteca' },
			});
		});
		assert.equal(nav.hidden, true);
		assert.equal(nav.children.length, 0);
	} finally {
		mundo.cerrar();
	}
});

test('armazón: las pestañas se repintan al cambiar de idioma', () => {
	const mundo = montarArmazon();
	try {
		const { armazon, centro } = mundo;
		const nav = buscarEnArbol(centro, (n) => n.tagName === 'NAV' && n.classList.contains('pestanas'));
		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'salud' }, { modulo: 'biblioteca', definicion: { nombre: 'salud' } });
			mundo.ponerIngles(true);
			armazon.refrescarTextos();
		});
		assert.equal(nav.getAttribute('aria-label'), 'Health');
		assert.equal(nav.children[0].textContent, 'Video');
		assert.equal(nav.children[1].textContent, 'Sound');
		assert.equal(nav.children[0].getAttribute('aria-current'), 'page');
	} finally {
		mundo.cerrar();
	}
});

test('armazón: el carril enciende Salud en /lauds/revisar y Ajustes en /lauds/config', () => {
	const mundo = montarArmazon();
	try {
		const { armazon, rail } = mundo;
		const enlaceSalud = buscarEnArbol(rail, (n) => n.href === '/salud');
		const enlaceAjustes = buscarEnArbol(rail, (n) => n.href === '/ajustes');
		assert.ok(enlaceSalud && enlaceAjustes);

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'lauds', hash: '#/revisar' }, {
				modulo: 'lauds',
				definicion: { nombre: 'lauds', modulo: 'lauds' },
			});
		});
		assert.equal(enlaceSalud.classList.contains('on'), true);
		assert.equal(enlaceAjustes.classList.contains('on'), false);

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'lauds', hash: '#/config/modulos' }, {
				modulo: 'lauds',
				definicion: { nombre: 'lauds', modulo: 'lauds' },
			});
		});
		assert.equal(enlaceSalud.classList.contains('on'), false);
		assert.equal(enlaceAjustes.classList.contains('on'), true);
	} finally {
		mundo.cerrar();
	}
});

test('armazón: ir a /lauds/config en modo vídeo no cambia el modo ni la fila de Inicio', () => {
	const mundo = montarArmazon({ modoInicial: 'video' });
	try {
		const { armazon, rail, cambiosModo } = mundo;
		const inicio = buscarEnArbol(rail, (n) => n.href === '/video');
		assert.ok(inicio, 'falta la fila de Inicio de vídeo');
		assert.equal(inicio.hidden, false);
		assert.deepEqual(armazon._modoDeRuta({ nombre: 'lauds', hash: '#/config' }, 'lauds'), {});
		assert.deepEqual(armazon._modoDeRuta({ nombre: 'lauds', hash: '#/revisar' }, 'lauds'), {});
		assert.deepEqual(armazon._modoDeRuta({ nombre: 'lauds', hash: '#/album/1' }, 'lauds'), { modo: 'musica' });

		conEntornoFalso(mundo.documento, () => {
			armazon.marcarRuta({ nombre: 'lauds', hash: '#/config' }, {
				modulo: 'lauds',
				definicion: { nombre: 'lauds', modulo: 'lauds' },
			});
		});
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(cambiosModo, []);
		assert.equal(armazon.railModulos.hidden, true);
		assert.equal(inicio.hidden, false);
		assert.equal(inicio.classList.contains('on'), false);
	} finally {
		mundo.cerrar();
	}
});
