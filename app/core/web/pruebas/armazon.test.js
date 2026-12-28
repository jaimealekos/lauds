import test from 'node:test';
import assert from 'node:assert/strict';
import { Armazon } from '../js/armazon.js';
import { ctxPrueba } from './textos-prueba.js';
import {
	NodoFalso,
	buscarEnArbol,
	conEntornoFalso,
	crearDocumento,
} from './ayuda-dom.js';

function crearAlmacen(bibliotecas) {
	let lista = bibliotecas.map((biblioteca) => ({ ...biblioteca }));
	return {
		bibliotecas: () => lista,
		cambiar(nuevas) {
			lista = nuevas.map((biblioteca) => ({ ...biblioteca }));
		},
		elemento: () => null,
	};
}

test('armazón: el rail se crea una vez y solo actualiza estado, recuentos e indicador', () => {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const documento = crearDocumento({
		ids: { rail, 'controles-vista': controles },
	});
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen([
			{ id: 'lib1', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'lib2', nombre: 'Series', tipo: 'show', total: 4 },
		]);
		const contexto = ctxPrueba();
		const armazon = new Armazon({
			almacen,
			rutas: { puedeAtras: () => false, puedeAdelante: () => false },
			ctx: contexto,
			t: contexto.t,
		});
		armazon.pintarRail();
		const accesos = rail.children[0];
		const enlace1 = buscarEnArbol(rail, (nodo) => nodo.dataset.bib === 'lib1');
		const enlace2 = buscarEnArbol(rail, (nodo) => nodo.dataset.bib === 'lib2');
		const numero1 = buscarEnArbol(enlace1, (nodo) => nodo.classList.contains('rail-fila-num'));
		assert.equal(accesos.classList.contains('rail-accesos'), true);
		assert.ok(enlace1);
		assert.ok(enlace2);
		assert.equal(numero1.textContent, '10');

		const estadoEnlace = armazon._estadoEnlace;
		const estadoTexto = armazon._estadoTexto;
		enlace1.focus();
		assert.equal(documento.activeElement, enlace1);

		armazon.marcarRuta({ nombre: 'biblioteca', id: 'lib2' });
		assert.equal(rail.children[0], accesos);
		assert.equal(buscarEnArbol(rail, (nodo) => nodo.dataset.bib === 'lib1'), enlace1);
		assert.equal(enlace1.classList.contains('on'), false);
		assert.equal(enlace2.classList.contains('on'), true);
		assert.equal(documento.activeElement, enlace1);

		almacen.cambiar([
			{ id: 'lib1', nombre: 'Pelis', tipo: 'movie', total: 99 },
			{ id: 'lib2', nombre: 'Series', tipo: 'show', total: 7 },
		]);
		armazon.pintarRail();
		assert.equal(rail.children[0], accesos);
		assert.equal(buscarEnArbol(rail, (nodo) => nodo.dataset.bib === 'lib1'), enlace1);
		assert.equal(numero1.textContent, '99');
		assert.equal(enlace1.title, 'Pelis (99)');
		assert.equal(enlace1.getAttribute('aria-label'), 'Pelis, 99');

		armazon._aplicarEstado({ red: 'conectado', version: 'v1', error: '' });
		assert.equal(armazon._estadoEnlace, estadoEnlace);
		assert.equal(armazon._estadoTexto, estadoTexto);
		assert.match(estadoTexto.textContent, /^Al día · hace 0 min$/);
		assert.equal(rail.children[0], accesos);
	});
});

function conArmazonModos({
	bibliotecas = [],
	elementos = {},
	modoInicial,
	menus,
	ctx = ctxPrueba(),
	t,
} = {}, fn) {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const velo = new NodoFalso('div');
	const modos = new NodoFalso('div');
	const documento = crearDocumento({
		ids: { rail, 'controles-vista': controles, velo, modos },
	});
	let lista = bibliotecas.map((biblioteca) => ({ ...biblioteca }));
	const callbacksCambio = [];
	const callbacksEstado = [];
	const almacen = {
		bibliotecas: () => lista,
		elemento: (id) => elementos[String(id)] || null,
		alCambiar(fnCambio) {
			callbacksCambio.push(fnCambio);
			return () => {
				const posicion = callbacksCambio.indexOf(fnCambio);
				if (posicion !== -1) callbacksCambio.splice(posicion, 1);
			};
		},
		alEstado(fnEstado) {
			callbacksEstado.push(fnEstado);
			return () => {
				const posicion = callbacksEstado.indexOf(fnEstado);
				if (posicion !== -1) callbacksEstado.splice(posicion, 1);
			};
		},
		estado: { red: 'conectado', version: 'v1' },
		salud: () => null,
	};
	const cambiosModo = [];
	const modosElegidos = [];
	return conEntornoFalso(documento, () => {
		const armazon = new Armazon({
			almacen,
			rutas: { puedeAtras: () => false, puedeAdelante: () => false, atras() {}, adelante() {} },
			ctx,
			t: t || ctx.t,
			modoInicial,
			menus,
			alCambiarModo: (modo) => cambiosModo.push(modo),
			alElegirModo: (modo) => modosElegidos.push(modo),
		});
		armazon.montar();
		if (armazon.menuOrden && typeof armazon.menuOrden.querySelectorAll !== 'function') {
			armazon.menuOrden.querySelectorAll = () => [];
		}
		try {
			return fn({
				armazon,
				rail,
				modos,
				documento,
				cambiosModo,
				modosElegidos,
				cambiarBibliotecas(nuevas) {
					lista = nuevas.map((biblioteca) => ({ ...biblioteca }));
					for (const callback of [...callbacksCambio]) callback();
				},
				cambiarEstado(estado) {
					almacen.estado = estado;
					for (const callback of [...callbacksEstado]) callback(estado);
				},
			});
		} finally {
			armazon.destruir();
		}
	});
}

function enlacesBiblioteca(rail) {
	const ids = [];
	const recorrer = (nodo) => {
		if (nodo.dataset && nodo.dataset.bib) ids.push(String(nodo.dataset.bib));
		for (const hijo of nodo.children) recorrer(hijo);
	};
	recorrer(rail);
	return ids;
}

function piezaDeModo(modos) {
	assert.equal(modos.children.length, 1);
	return modos.children[0];
}

test('armazón: la pieza alterna vídeo y música, filtra bibliotecas y avisa de cada pulsación', () => {
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
	}, ({ armazon, rail, documento, cambiosModo, modosElegidos, modos }) => {
		const pieza = piezaDeModo(modos);
		assert.equal(pieza.getAttribute('type'), 'button');
		assert.equal(pieza.className, 'modo');
		assert.equal(pieza.dataset.modo, 'video');
		assert.equal(pieza.getAttribute('aria-label'), 'Cambiar a música');
		assert.equal(pieza.title || '', '');
		assert.deepEqual(enlacesBiblioteca(rail), ['pelis']);
		assert.equal(armazon.railModulos.hidden, true);
		assert.deepEqual(cambiosModo, []);

		documento.title = 'sin cambios';
		armazon._railAbierto = true;
		rail.classList.add('abierto');
		pieza.focus();
		pieza.click();
		assert.equal(armazon.modo, 'musica');
		assert.equal(armazon.railModulos.hidden, false);
		assert.equal(rail.classList.contains('abierto'), true);
		assert.equal(documento.activeElement, pieza);
		assert.equal(documento.title, 'sin cambios');
		assert.equal(pieza.dataset.modo, 'musica');
		assert.equal(pieza.getAttribute('aria-label'), 'Cambiar a vídeo');
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);
		assert.deepEqual(cambiosModo, ['musica']);
		assert.deepEqual(modosElegidos, ['musica']);

		pieza.click();
		assert.equal(piezaDeModo(modos), pieza);
		assert.deepEqual(cambiosModo, ['musica', 'video']);
		assert.deepEqual(modosElegidos, ['musica', 'video']);
		assert.deepEqual(enlacesBiblioteca(rail), ['pelis']);
	});
});

test('armazón: el modo sigue a la ruta de lauds, biblioteca y elemento, y no cambia con ajustes', () => {
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
		elementos: { cancion: { lib: 'musica' }, pelicula: { lib: 'pelis' } },
	}, ({ armazon, rail, cambiosModo }) => {
		armazon.marcarRuta({ nombre: 'lauds' }, {
			modulo: 'lauds',
			definicion: { nombre: 'lauds', modulo: 'lauds' },
		});
		assert.equal(armazon.modo, 'musica');
		assert.equal(armazon.railModulos.hidden, false);
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);

		armazon.marcarRuta({ nombre: 'ajustes' }, { modulo: null, definicion: { nombre: 'ajustes' } });
		assert.equal(armazon.modo, 'musica');

		armazon.marcarRuta({ nombre: 'biblioteca', id: 'pelis' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'biblioteca' },
		});
		assert.equal(armazon.modo, 'video');
		assert.equal(armazon.railModulos.hidden, true);
		assert.deepEqual(enlacesBiblioteca(rail), ['pelis']);

		armazon.marcarRuta({ nombre: 'ajustes' }, { modulo: null, definicion: { nombre: 'ajustes' } });
		assert.equal(armazon.modo, 'video');

		armazon.marcarRuta({ nombre: 'elemento', id: 'cancion' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'elemento' },
		});
		assert.equal(armazon.modo, 'musica');
		armazon.marcarRuta({ nombre: 'elemento', id: 'pelicula' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'elemento' },
		});
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(cambiosModo, ['musica', 'video', 'musica', 'video']);
	});
});

test('armazón: una ruta de música sin catálogo se resuelve al llegar y la pulsación del usuario manda', () => {
	conArmazonModos({ bibliotecas: [] }, ({ armazon, rail, cambiosModo, cambiarBibliotecas, modos }) => {
		armazon.marcarRuta({ nombre: 'biblioteca', id: 'musica' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'biblioteca' },
		});
		assert.equal(armazon.modo, 'video');
		cambiarBibliotecas([{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 3 }]);
		assert.equal(armazon.modo, 'musica');
		assert.equal(armazon.railModulos.hidden, false);
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);
		assert.deepEqual(cambiosModo, ['musica']);
	});

	conArmazonModos({ bibliotecas: [], modoInicial: 'musica' }, ({ armazon, rail, documento, cambiosModo, cambiarBibliotecas, modos }) => {
		armazon.marcarRuta({ nombre: 'biblioteca', id: 'musica' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'biblioteca' },
		});
		assert.equal(armazon.modo, 'musica');
		const pieza = piezaDeModo(modos);
		pieza.focus();
		pieza.click();
		assert.equal(armazon.modo, 'video');
		assert.equal(documento.activeElement, pieza);
		cambiarBibliotecas([{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 3 }]);
		assert.equal(armazon.modo, 'video');
		assert.equal(armazon.railModulos.hidden, true);
		assert.deepEqual(enlacesBiblioteca(rail), []);
		assert.deepEqual(cambiosModo, ['video']);
		assert.equal(documento.activeElement, pieza);
	});
});

test('armazón: pulsar con el catálogo sin cargar también manda sobre la ruta', () => {
	conArmazonModos({ bibliotecas: [], modoInicial: 'musica' }, ({ armazon, cambiosModo, cambiarBibliotecas, modos }) => {
		armazon.marcarRuta({ nombre: 'biblioteca', id: 'musica' }, {
			modulo: 'biblioteca',
			definicion: { nombre: 'biblioteca' },
		});
		piezaDeModo(modos).click();
		cambiarBibliotecas([{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 3 }]);
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(cambiosModo, ['video']);
	});
});

test('armazón: pulsar un modo y repintar por almacén o estado conserva el modo pulsado', () => {
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
	}, ({ armazon, rail, cambiosModo, cambiarBibliotecas, cambiarEstado, modos }) => {
		armazon.marcarRuta({ nombre: 'lauds' }, {
			modulo: 'lauds',
			definicion: { nombre: 'lauds', modulo: 'lauds' },
		});
		assert.equal(armazon.modo, 'musica');
		const pieza = piezaDeModo(modos);
		pieza.click();
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(cambiosModo, ['musica', 'video']);

		cambiarBibliotecas([
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 11 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 5 },
		]);
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(enlacesBiblioteca(rail), ['pelis']);
		assert.equal(armazon.railModulos.hidden, true);
		assert.equal(pieza.dataset.modo, 'video');

		cambiarEstado({ red: 'sin_conexion', version: 'v1', error: 'x' });
		armazon.pintarRail();
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(cambiosModo, ['musica', 'video']);
	});
});

test('armazón: refrescarTextos cambia los textos de los botones y conserva modo y orden del carril', () => {
	const es = ctxPrueba();
	const en = ctxPrueba({ idioma: 'en' });
	let ingles = false;
	const t = (clave, parametros) => (ingles ? en.t(clave, parametros) : es.t(clave, parametros));
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
		ctx: es,
		t,
	}, ({ armazon, rail, cambiosModo, modos }) => {
		piezaDeModo(modos).click();
		assert.equal(armazon.modo, 'musica');
		ingles = true;
		armazon.refrescarTextos();
		assert.equal(armazon.modo, 'musica');
		assert.deepEqual(cambiosModo, ['musica']);
		assert.equal(piezaDeModo(modos).getAttribute('aria-label'), 'Switch to video');
		assert.equal(piezaDeModo(modos).dataset.modo, 'musica');
		assert.equal(rail.children[0].classList.contains('rail-accesos'), true);
		assert.equal(rail.children[1], armazon.railModulos.parentNode);
		assert.equal(armazon.railModulos.hidden, false);
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);
	});
});

test('armazón: modoInicial musica arranca en música y un valor desconocido en vídeo', () => {
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
		modoInicial: 'musica',
	}, ({ armazon, rail, modos }) => {
		assert.equal(armazon.modo, 'musica');
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);
		assert.equal(armazon.railModulos.hidden, false);
		assert.equal(piezaDeModo(modos).dataset.modo, 'musica');
	});
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movie', total: 10 },
			{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 },
		],
		modoInicial: 'otro',
	}, ({ armazon, rail }) => {
		assert.equal(armazon.modo, 'video');
		assert.deepEqual(enlacesBiblioteca(rail), ['pelis']);
		assert.equal(armazon.railModulos.hidden, true);
	});
});

test('armazón: rótulo y «Sin bibliotecas» dependen del modo y del catálogo total', () => {
	const rotuloDe = (rail) => buscarEnArbol(rail, (nodo) => nodo.classList.contains('rail-rotulo'));
	const vacioDe = (rail) => buscarEnArbol(rail, (nodo) => nodo.classList.contains('rail-vacio'));

	conArmazonModos({
		bibliotecas: [{ id: 'musica', nombre: 'Música', tipo: 'artist', total: 4 }],
	}, ({ rail, modos }) => {
		assert.equal(rotuloDe(rail).hidden, true);
		assert.equal(vacioDe(rail).hidden, true);
		piezaDeModo(modos).click();
		assert.equal(rotuloDe(rail).hidden, false);
		assert.equal(vacioDe(rail).hidden, true);
		assert.deepEqual(enlacesBiblioteca(rail), ['musica']);
	});

	conArmazonModos({ bibliotecas: [] }, ({ rail }) => {
		assert.equal(rotuloDe(rail).hidden, true);
		assert.equal(vacioDe(rail).hidden, false);
	});
});

test('armazón: el botón de estadísticas sigue al modo, y sin las de Música abre las de vídeo o se oculta', () => {
	const entrada = { clave: 'core.menu.estadisticas', icono: 'estadisticas', orden: 95 };
	const botonDe = (rail) => buscarEnArbol(rail, (nodo) => /estadisticas|laudstats/.test(nodo.href || ''));
	const ambas = [{ ...entrada, ruta: '/estadisticas', rutaMusica: '/lauds/laudstats' }];
	conArmazonModos({ modoInicial: 'musica', menus: ambas }, ({ armazon, rail }) => {
		armazon.pintarRail();
		assert.equal(botonDe(rail).href, '/lauds/laudstats');
		armazon.fijarEstadisticasMusica(false);
		assert.equal(botonDe(rail).href, '/estadisticas');
		assert.equal(!!botonDe(rail).hidden, false);
	});
	const soloMusica = [{ ...entrada, ruta: '/lauds/laudstats', rutaMusica: '/lauds/laudstats' }];
	conArmazonModos({ modoInicial: 'musica', menus: soloMusica }, ({ armazon, rail }) => {
		armazon.fijarEstadisticasMusica(false);
		assert.equal(botonDe(rail).hidden, true);
	});
});

test('armazón: el botón de Salud abre la pestaña del modo, o la de vídeo si no hay Música', () => {
	const botonDe = (rail) => buscarEnArbol(rail, (nodo) => nodo.classList && nodo.classList.contains('rail-salud'));
	conArmazonModos({ modoInicial: 'musica' }, ({ armazon, rail }) => {
		armazon.pintarRail();
		assert.equal(botonDe(rail).href, '/salud');
		armazon.resuelve = () => true;
		armazon.pintarRail();
		assert.equal(botonDe(rail).href, '/lauds/revisar');
	});
	conArmazonModos({ modoInicial: 'video' }, ({ armazon, rail }) => {
		armazon.resuelve = () => true;
		armazon.pintarRail();
		assert.equal(botonDe(rail).href, '/salud');
	});
});

test('armazón: el acceso de compresión lleva el recuento en el título', () => {
	conArmazonModos({ bibliotecas: [] }, ({ armazon, rail }) => {
		armazon.pintarRail();
		const enlace = buscarEnArbol(rail, (nodo) => nodo.href === '/compresion');
		const sinRecuento = enlace.title;
		armazon.fijarRecuentoCompresion(7);
		assert.notEqual(enlace.title, sinRecuento);
		assert.match(enlace.title, /7/);
		assert.equal(enlace.getAttribute('aria-label'), enlace.title);
	});
});

test('armazón: los tipos del catálogo (en plural) llevan su icono y no la carpeta', () => {
	conArmazonModos({
		bibliotecas: [
			{ id: 'pelis', nombre: 'Pelis', tipo: 'movies', total: 10 },
			{ id: 'series', nombre: 'Series', tipo: 'shows', total: 3 },
			{ id: 'futbol', nombre: 'Fútbol', tipo: 'videos', total: 2 },
			{ id: 'otra', nombre: 'Otra', tipo: 'desconocido', total: 1 },
		],
	}, ({ armazon }) => {
		const dibujos = ['pelis', 'series', 'futbol', 'otra']
			.map((id) => armazon._railBibliotecas.get(id).enlace.children[0].innerHTML);
		assert.equal(new Set(dibujos).size, 4);
	});
});

test('armazón: el tamaño se fija en el deslizador y en la rejilla, con controles de vista o sin ellos', () => {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const deslizador = new NodoFalso('input');
	const documento = crearDocumento({ ids: { rail, 'controles-vista': controles, 'tam-tarjeta': deslizador } });
	conEntornoFalso(documento, () => {
		const contexto = ctxPrueba();
		const armazon = new Armazon({
			almacen: crearAlmacen([]),
			rutas: { puedeAtras: () => false, puedeAdelante: () => false },
			ctx: contexto,
			t: contexto.t,
		});
		armazon.fijarTamano(200);
		armazon.fijarControles(null);
		assert.equal(deslizador.value, '200');
		assert.equal(deslizador.hidden, false);
		assert.equal(controles.hidden, true);
		assert.equal(documento.documentElement.style.getPropertyValue('--tam-tarjeta'), '200px');
	});
});

test('armazón: avisa al saber el modo de una biblioteca que esperaba al catálogo', () => {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const documento = crearDocumento({ ids: { rail, 'controles-vista': controles } });
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen([]);
		const contexto = ctxPrueba();
		const avisos = [];
		const armazon = new Armazon({
			almacen,
			rutas: { puedeAtras: () => false, puedeAdelante: () => false },
			ctx: contexto,
			t: contexto.t,
			alResolverModo: () => avisos.push(armazon.modo),
		});
		armazon.marcarRuta({ nombre: 'biblioteca', id: 'm1' });
		assert.deepEqual(avisos, []);
		almacen.cambiar([{ id: 'm1', nombre: 'Discos', tipo: 'artist', total: 3 }]);
		armazon.pintarRail();
		armazon.pintarRail();
		assert.deepEqual(avisos, ['musica']);
	});
});
