import test from 'node:test';
import assert from 'node:assert/strict';
import {
	Enrutador,
	Rutas,
	codificarId,
	decodificarId,
	resolverRuta,
} from '../js/rutas.js';

function analizarPrueba(pathname, search = '') {
	const params = new URLSearchParams(search || '');
	if (pathname.startsWith('/biblioteca/')) {
		return {
			nombre: 'biblioteca',
			id: decodificarId(pathname.slice('/biblioteca/'.length)),
			vista: params.get('vista') === 'lista' ? 'lista' : 'rejilla',
			orden: params.get('orden') || 'titulo',
			desc: params.get('desc') === '1',
		};
	}
	if (pathname.startsWith('/elemento/')) {
		return { nombre: 'elemento', id: decodificarId(pathname.slice('/elemento/'.length)) };
	}
	if (pathname === '/buscar') return { nombre: 'buscar', q: params.get('q') || '' };
	if (pathname === '/compresion') return { nombre: 'compresion' };
	if (pathname === '/estado') return { nombre: 'estado' };
	return { nombre: 'desconocida', ruta: pathname };
}

function crearVentana(rutaInicial = '/') {
	const origen = 'http://localhost';
	const inicial = new URL(rutaInicial, origen);
	const loc = {
		origin: origen,
		pathname: inicial.pathname,
		search: inicial.search,
		hash: inicial.hash,
		asignadas: [],
		assign(destino) {
			this.asignadas.push(destino);
		},
	};
	Object.defineProperty(loc, 'href', {
		get() {
			return origen + loc.pathname + loc.search + loc.hash;
		},
	});
	const aplicar = (destino) => {
		const url = new URL(destino, origen);
		loc.pathname = url.pathname;
		loc.search = url.search;
		loc.hash = url.hash;
	};
	const entradas = [{ url: loc.pathname + loc.search + loc.hash, state: null }];
	let indice = 0;
	const oyentes = new Map();
	const agregar = (mapa, tipo, fn) => {
		if (!mapa.has(tipo)) mapa.set(tipo, new Set());
		mapa.get(tipo).add(fn);
	};
	const quitar = (mapa, tipo, fn) => {
		if (mapa.has(tipo)) mapa.get(tipo).delete(fn);
	};
	const lanzar = (mapa, tipo, evento) => {
		for (const fn of [...(mapa.get(tipo) || [])]) fn(evento);
	};
	const ventana = {
		history: {
			get state() {
				return entradas[indice].state;
			},
			replaceState(estado, _titulo, destino) {
				if (destino !== undefined) {
					aplicar(destino);
					entradas[indice].url = loc.pathname + loc.search + loc.hash;
				}
				entradas[indice].state = estado;
			},
			pushState(estado, _titulo, destino) {
				aplicar(destino);
				entradas.splice(indice + 1);
				entradas.push({ url: loc.pathname + loc.search + loc.hash, state: estado });
				indice = entradas.length - 1;
			},
			back() {
				if (indice <= 0) return;
				indice--;
				aplicar(entradas[indice].url);
				lanzar(oyentes, 'popstate', { state: entradas[indice].state });
			},
			forward() {
				if (indice >= entradas.length - 1) return;
				indice++;
				aplicar(entradas[indice].url);
				lanzar(oyentes, 'popstate', { state: entradas[indice].state });
			},
		},
		location: loc,
		document: {
			addEventListener(tipo, fn) {
				agregar(oyentesDocumento, tipo, fn);
			},
			removeEventListener(tipo, fn) {
				quitar(oyentesDocumento, tipo, fn);
			},
		},
		addEventListener(tipo, fn) {
			agregar(oyentes, tipo, fn);
		},
		removeEventListener(tipo, fn) {
			quitar(oyentes, tipo, fn);
		},
	};
	const oyentesDocumento = new Map();
	ventana.dispararDocumento = (tipo, evento) => lanzar(oyentesDocumento, tipo, evento);
	return ventana;
}

function crearEnlace(href, opciones = {}) {
	const absoluto = new URL(href, 'http://localhost').href;
	return {
		href: absoluto,
		target: opciones.target || '',
		dataset: {},
		getAttribute(nombre) {
			return nombre === 'href' ? href : null;
		},
		hasAttribute(nombre) {
			return nombre === 'download' ? !!opciones.download : false;
		},
		closest(selector) {
			return selector === 'a[href]' ? this : null;
		},
	};
}

function crearClick(enlace, opciones = {}) {
	const evento = {
		defaultPrevented: false,
		button: opciones.button ?? 0,
		metaKey: !!opciones.metaKey,
		ctrlKey: !!opciones.ctrlKey,
		shiftKey: !!opciones.shiftKey,
		altKey: !!opciones.altKey,
		target: enlace || { closest: () => null },
		preventDefault() {
			this.defaultPrevented = true;
		},
	};
	return evento;
}

test('rutas: codificarId solo escapa lo que no es seguro', () => {
	assert.equal(codificarId('plex:library:1'), 'plex:library:1');
	assert.equal(codificarId('a.b_c-d9'), 'a.b_c-d9');
	assert.equal(codificarId('a b/c'), 'a%20b%2Fc');
	assert.equal(codificarId('película'), 'pel%C3%ADcula');
	assert.equal(codificarId('100%'), '100%25');
	assert.equal(decodificarId('pel%C3%ADcula'), 'película');
	assert.equal(decodificarId('a%20b%2Fc'), 'a b/c');
});

test('rutas: un id corrupto se registra y no se convierte en blanco', () => {
	const errores = [];
	const original = console.error;
	console.error = (...argumentos) => errores.push(argumentos);
	try {
		assert.equal(decodificarId('%zz'), '%zz');
	} finally {
		console.error = original;
	}
	assert.equal(errores.length, 1);
	assert.match(String(errores[0][0]), /decodificar/);
});

test('enrutador: la primera ruta que analiza gana y sin ninguna no hay resultado', () => {
	const primera = { nombre: 'primera', analizar: (p) => (p === '/x' ? { nombre: 'primera' } : null) };
	const segunda = { nombre: 'segunda', analizar: () => ({ nombre: 'segunda' }) };
	const enrutador = new Enrutador([primera, segunda]);
	assert.equal(enrutador.resolver('/x').definicion, primera);
	assert.equal(enrutador.resolver('/x').ruta.nombre, 'primera');
	assert.equal(enrutador.resolver('/otra').definicion, segunda);
	const soloUno = new Enrutador([primera]);
	assert.equal(soloUno.resolver('/otra'), null);
	assert.deepEqual(soloUno.analizar('/otra'), { nombre: 'desconocida', ruta: '/otra' });
	assert.equal(resolverRuta([primera], '/x').ruta.nombre, 'primera');
	assert.equal(resolverRuta([primera], '/otra'), null);
});

test('rutas: iniciar y navegar empujan, reemplazan y guardan el estado', () => {
	const ventana = crearVentana('/biblioteca/lib1');
	const cambios = [];
	const rutas = new Rutas({
		ventana,
		analizar: analizarPrueba,
		alCambiar: (ruta, opciones) => cambios.push({ ruta, opciones }),
		leerEstado: () => ({ scroll: 120, foco: { tipo: 'id', id: 'q' } }),
	});
	rutas.iniciar();
	assert.equal(cambios.length, 1);
	assert.equal(cambios[0].ruta.nombre, 'biblioteca');
	assert.equal(cambios[0].opciones.inicial, true);
	assert.deepEqual(ventana.history.state, { indice: 0, scroll: 0, foco: null });
	assert.equal(rutas.puedeAtras(), false);
	assert.equal(rutas.puedeAdelante(), false);

	rutas.navegar('/elemento/plex:item:9');
	assert.equal(rutas.rutaActual.nombre, 'elemento');
	assert.equal(rutas.rutaActual.id, 'plex:item:9');
	assert.equal(cambios[1].opciones.pop, false);
	assert.equal(ventana.history.state.indice, 1);
	assert.deepEqual(
		{ scroll: ventana.history.state.scroll, foco: ventana.history.state.foco },
		{ scroll: 0, foco: null },
	);
	assert.equal(rutas.puedeAtras(), true);
	assert.equal(ventana.location.pathname, '/elemento/plex:item:9');

	rutas.guardarEstadoActual();
	assert.deepEqual(
		{ scroll: ventana.history.state.scroll, foco: ventana.history.state.foco },
		{ scroll: 120, foco: { tipo: 'id', id: 'q' } },
	);
	assert.equal(ventana.history.state.indice, 1);

	rutas.navegar('/buscar?q=abc', { reemplazar: true });
	assert.equal(cambios[2].opciones.reemplazo, true);
	assert.equal(ventana.history.state.indice, 1);
	assert.equal(ventana.location.pathname, '/buscar');
	assert.equal(ventana.location.search, '?q=abc');

	rutas.navegar('/compresion');
	assert.equal(ventana.history.state.indice, 2);
	assert.equal(rutas.puedeAdelante(), false);

	rutas.atras();
	assert.equal(rutas.rutaActual.nombre, 'buscar');
	assert.equal(rutas.rutaActual.q, 'abc');
	assert.equal(cambios.at(-1).opciones.pop, true);
	assert.equal(cambios.at(-1).opciones.estado.scroll, 120);

	rutas.navegar('/estado');
	assert.equal(rutas.rutaActual.nombre, 'estado');
	assert.equal(rutas.puedeAdelante(), false);
	assert.equal(rutas.puedeAtras(), true);
});

test('rutas: popstate restaura la ruta y su estado de scroll y foco', () => {
	const ventana = crearVentana('/biblioteca/lib1');
	const cambios = [];
	const rutas = new Rutas({
		ventana,
		analizar: analizarPrueba,
		alCambiar: (ruta, opciones) => cambios.push({ ruta, opciones }),
		leerEstado: () => ({ scroll: 777, foco: { tipo: 'elemento', id: 'plex:item:1' } }),
	});
	rutas.iniciar();
	rutas.navegar('/biblioteca/lib2');
	rutas.guardarEstadoActual();
	rutas.atras();
	const estado = cambios.at(-1);
	assert.equal(estado.opciones.pop, true);
	assert.equal(estado.ruta.nombre, 'biblioteca');
	assert.equal(estado.ruta.id, 'lib1');
	assert.equal(estado.opciones.estado.scroll, 777);
	assert.deepEqual(estado.opciones.estado.foco, { tipo: 'elemento', id: 'plex:item:1' });
	assert.equal(rutas.puedeAdelante(), true);
	rutas.adelante();
	assert.equal(cambios.at(-1).ruta.id, 'lib2');
});

test('rutas: intercepta clics internos sin modificadores y respeta el resto', () => {
	const ventana = crearVentana('/biblioteca/lib1');
	const rutas = new Rutas({ ventana, analizar: analizarPrueba, alCambiar: () => {} });
	rutas.iniciar();

	const interno = crearEnlace('/elemento/plex:item:7');
	const clic = crearClick(interno);
	ventana.dispararDocumento('click', clic);
	assert.equal(clic.defaultPrevented, true);
	assert.equal(rutas.rutaActual.nombre, 'elemento');
	assert.equal(rutas.rutaActual.id, 'plex:item:7');

	const conCtrl = crearClick(crearEnlace('/compresion'), { ctrlKey: true });
	ventana.dispararDocumento('click', conCtrl);
	assert.equal(conCtrl.defaultPrevented, false);
	assert.equal(rutas.rutaActual.nombre, 'elemento');

	const botonCentral = crearClick(crearEnlace('/compresion'), { button: 1 });
	ventana.dispararDocumento('click', botonCentral);
	assert.equal(botonCentral.defaultPrevented, false);

	const externo = crearClick(crearEnlace('https://example.com/ajeno'));
	ventana.dispararDocumento('click', externo);
	assert.equal(externo.defaultPrevented, false);

	const nuevaVentana = crearClick(crearEnlace('/compresion', { target: '_blank' }));
	ventana.dispararDocumento('click', nuevaVentana);
	assert.equal(nuevaVentana.defaultPrevented, false);

	const ancla = crearClick(crearEnlace('#seccion'));
	ventana.dispararDocumento('click', ancla);
	assert.equal(ancla.defaultPrevented, false);

	const descarga = crearClick(crearEnlace('/fichero', { download: true }));
	ventana.dispararDocumento('click', descarga);
	assert.equal(descarga.defaultPrevented, false);

	const preventivo = crearClick(crearEnlace('/estado'));
	preventivo.defaultPrevented = true;
	ventana.dispararDocumento('click', preventivo);
	assert.equal(rutas.rutaActual.nombre, 'elemento');

	const lauds = crearClick(crearEnlace('/lauds/album/7'));
	ventana.dispararDocumento('click', lauds);
	assert.equal(lauds.defaultPrevented, true);
	assert.equal(ventana.location.pathname, '/lauds/album/7');
	assert.equal(rutas.rutaActual.nombre, 'desconocida');
});
