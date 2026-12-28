import test from 'node:test';
import assert from 'node:assert/strict';
import { montarCompresion } from '../js/vistas/compresion.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['scriptorium'] });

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

function candidato(extra = {}) {
	return {
		item_id: 'plex:movie:1',
		media_id: 'm1',
		library_id: 'plex:library:1',
		kind: 'movie',
		title: 'Película uno',
		year: 2001,
		paths: ['/media/uno.mkv'],
		codec: 'h264',
		width: 1920,
		height: 1080,
		fps: 24,
		duration_s: 7200,
		size_bytes: 10000000000,
		audio_bits_per_s: 640000,
		video_bits_per_s: 10000000,
		bpp: 0.2,
		class: '1080p',
		target_bpp: 0.1,
		estimated_bytes: 6600000000,
		saving_bytes: 3400000000,
		saving_ratio: 0.41,
		encode_seconds: 7800,
		score: 1600000,
		...extra,
	};
}

function crearAlmacenamientoFalso() {
	const datos = new Map();
	return {
		getItem(llave) { return datos.has(llave) ? datos.get(llave) : null; },
		setItem(llave, valor) { datos.set(llave, String(valor)); },
		removeItem(llave) { datos.delete(llave); },
	};
}

async function asentar() {
	for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0));
}

function copia(valor) {
	return valor === undefined ? undefined : JSON.parse(JSON.stringify(valor));
}

function crearApi(opciones = {}) {
	const estado = {
		exclusions: opciones.exclusions
			? copia(opciones.exclusions)
			: { libraries: [], folders: [], names: [] },
		llamadas: [],
		puts: [],
		candidatosLlamadas: [],
		errorGet: opciones.errorGet || null,
		errorPut: opciones.errorPut || null,
		candidatos: opciones.candidatos || (() => Promise.resolve({
			total: 1,
			total_saving_bytes: 1000,
			total_encode_seconds: 60,
			candidates: [candidato()],
		})),
	};
	const api = {
		candidatos(opcionesLlamada = {}) {
			estado.candidatosLlamadas.push({ ...opcionesLlamada });
			return estado.candidatos(opcionesLlamada, estado);
		},
		trabajos: async () => [],
		peticion: async (ruta, opcionesPeticion = {}) => {
			const metodo = opcionesPeticion.metodo || 'GET';
			estado.llamadas.push({ ruta, metodo, cuerpo: opcionesPeticion.cuerpo });
			if (ruta === '/api/scriptorium/exclusions' && metodo === 'GET') {
				if (estado.errorGet) throw estado.errorGet;
				return copia(estado.exclusions);
			}
			if (ruta === '/api/scriptorium/exclusions' && metodo === 'PUT') {
				estado.puts.push(copia(opcionesPeticion.cuerpo));
				if (estado.errorPut) throw estado.errorPut;
				estado.exclusions = copia(opcionesPeticion.cuerpo);
				return copia(estado.exclusions);
			}
			if (ruta === '/api/scriptorium/engine/trash' && metodo === 'GET') return [];
			return {};
		},
	};
	return { api, estado };
}

function contextoConTostadas() {
	const tostadas = [];
	return {
		tostadas,
		ctx: {
			...ctxEspanol,
			tostar: (texto, error) => tostadas.push({ texto, error: Boolean(error) }),
		},
	};
}

function almacenCon(bibliotecas = []) {
	return {
		estado: { red: 'conectado' },
		bibliotecas: () => bibliotecas,
	};
}

function montar({ api, ctx = ctxEspanol, almacen = almacenCon() } = {}) {
	const vista = crearVista();
	const contenido = new NodoFalso('div');
	const montada = montarCompresion({
		ctx,
		almacen,
		ruta: { nombre: 'compresion' },
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		api,
		almacenamiento: crearAlmacenamientoFalso(),
	});
	return { montada, contenido };
}

function botonExentos(contenido) {
	return buscarEnArbol(contenido, (nodo) => nodo.tagName === 'BUTTON'
		&& String(nodo.className).includes('comp-exentos'));
}

function modalExentos(documento) {
	return buscarEnArbol(documento.body, (nodo) => String(nodo.className).includes('modal-exentos'));
}

function botonTexto(raiz, texto) {
	return buscarEnArbol(raiz, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === texto);
}

function campo(modal, etiqueta) {
	return buscarEnArbol(modal, (nodo) => nodo.tagName === 'INPUT' && nodo.getAttribute('aria-label') === etiqueta);
}

function casillaDe(modal, valor) {
	return buscarEnArbol(modal, (nodo) => nodo.tagName === 'INPUT'
		&& nodo.type === 'checkbox' && nodo.value === valor);
}

function textosDeFilas(modal) {
	const salida = [];
	(function recorrer(nodo) {
		if (String(nodo.className).includes('exentos-fila-texto')) salida.push(nodo.textContent);
		for (const hijo of nodo.children || []) recorrer(hijo);
	})(modal);
	return salida;
}

function opcionesDatalist(modal) {
	const datalist = buscarEnArbol(modal, (nodo) => nodo.tagName === 'DATALIST');
	if (!datalist) return [];
	return datalist.children.map((hijo) => hijo.value);
}

test('exentos: el botón enseña N y se pide GET al entrar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({
			exclusions: {
				libraries: ['lib1'],
				folders: ['/v/PELIS'],
				names: ['El Padrino', 'Cine'],
			},
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		const boton = botonExentos(contenido);
		assert.ok(boton);
		assert.equal(boton.textContent, 'Exentos (4)');
		assert.ok(estado.llamadas.some((item) => item.ruta === '/api/scriptorium/exclusions'
			&& item.metodo === 'GET'));
		montada.desmontar();
	});
});

test('exentos: si falla el GET el botón queda sin número y se registra', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const originalError = console.error;
		const errores = [];
		console.error = (...args) => errores.push(args.map(String).join(' '));
		try {
			const { api } = crearApi({ errorGet: new Error('sin red') });
			const { montada, contenido } = montar({ api });
			await asentar();
			assert.equal(botonExentos(contenido).textContent, 'Exentos');
			assert.ok(errores.some((texto) => texto.includes('No se pudieron cargar los exentos')));
			montada.desmontar();
		} finally {
			console.error = originalError;
		}
	});
});

test('exentos: el diálogo pinta bibliotecas de vídeo, foco, tabulador y sugerencias', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api } = crearApi({
			exclusions: { libraries: ['lib1', 'fantasma'], folders: [], names: [] },
			candidatos: () => Promise.resolve({
				total: 2,
				total_saving_bytes: 2000,
				total_encode_seconds: 120,
				candidates: [
					candidato({ item_id: 'm1', paths: ['/v/PELIS/a/b.mkv', '/v/PELIS/c/d.mkv'] }),
					candidato({ item_id: 'm2', paths: ['/v/OTRA/e.mkv'] }),
				],
			}),
		});
		const almacen = almacenCon([
			{ id: 'lib1', nombre: 'Películas', tipo: 'movies' },
			{ id: 'lib2', nombre: 'Series', tipo: 'shows' },
			{ id: 'lib3', nombre: 'Música', tipo: 'music' },
			{ id: 'lib4', nombre: 'Fotos', tipo: 'photos' },
			{ id: 'lib5', nombre: 'Vídeos', tipo: 'videos' },
		]);
		const { montada, contenido } = montar({ api, almacen });
		await asentar();
		botonExentos(contenido).click();
		await asentar();

		const modal = modalExentos(documento);
		assert.ok(modal);
		assert.ok(String(modal.className).includes('modal'));
		assert.equal(modal.getAttribute('role'), 'dialog');
		assert.equal(modal.getAttribute('aria-modal'), 'true');
		const tituloId = modal.getAttribute('aria-labelledby');
		assert.ok(tituloId);
		const titulo = buscarEnArbol(modal, (nodo) => nodo.getAttribute('id') === tituloId);
		assert.ok(titulo);
		assert.equal(titulo.textContent, 'Exentos del análisis');
		assert.match(modal.textContent, /Lo que añadas aquí no sale en la lista de candidatos ni cuenta en los totales\./);

		const casillas = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'INPUT' && nodo.type === 'checkbox') casillas.push(nodo);
			for (const hijo of nodo.children || []) recorrer(hijo);
		})(modal);
		assert.deepEqual(casillas.map((c) => c.value), ['lib1', 'lib2', 'lib5', 'fantasma']);
		assert.equal(casillas[0].checked, true);
		assert.equal(casillas[3].checked, true);
		assert.doesNotMatch(modal.textContent, /Música/);
		assert.doesNotMatch(modal.textContent, /Fotos/);
		assert.match(modal.textContent, /Películas/);
		assert.match(modal.textContent, /Series/);
		assert.match(modal.textContent, /Vídeos/);
		assert.match(modal.textContent, /fantasma/);

		assert.equal(documento.activeElement, casillas[0]);
		const guardar = botonTexto(modal, 'Guardar');
		const evento = { key: 'Tab', shiftKey: true, preventDefault() {} };
		modal.dispatch('keydown', evento);
		assert.equal(documento.activeElement, guardar);
		modal.dispatch('keydown', { key: 'Tab', shiftKey: false, preventDefault() {} });
		assert.equal(documento.activeElement, casillas[0]);

		const sugerencias = opcionesDatalist(modal);
		for (const esperada of ['/v/PELIS/a', '/v/PELIS/c', '/v/PELIS', '/v/OTRA', '/v']) {
			assert.ok(sugerencias.includes(esperada), `falta sugerencia ${esperada}: ${sugerencias}`);
		}
		assert.equal(sugerencias.includes('/'), false);
		assert.equal(new Set(sugerencias).size, sugerencias.length);

		const inputCarpeta = campo(modal, 'Ruta de la carpeta');
		inputCarpeta.value = '/v/PELIS';
		inputCarpeta.dispatch('input', { target: inputCarpeta });
		const filtradas = opcionesDatalist(modal);
		assert.ok(filtradas.length > 0 && filtradas.length <= 50);
		for (const valor of filtradas) assert.ok(valor.includes('/v/PELIS'));
		assert.ok(filtradas.includes('/v/PELIS/a'));

		const ayuda = buscarEnArbol(modal, (nodo) => nodo.textContent
			=== 'Palabras del título, de la serie o del fichero. Ejemplo: El Padrino.');
		assert.ok(ayuda);
		montada.desmontar();
	});
});

test('exentos: las sugerencias de carpetas no pasan de 50', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const paths = [];
		for (let i = 0; i < 60; i++) {
			paths.push(`/d${String(i).padStart(2, '0')}/f.mkv`);
		}
		const { api } = crearApi({
			candidatos: () => Promise.resolve({
				total: 1,
				total_saving_bytes: 1000,
				total_encode_seconds: 60,
				candidates: [candidato({ paths })],
			}),
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		botonExentos(contenido).click();
		await asentar();
		const modal = modalExentos(documento);
		assert.equal(opcionesDatalist(modal).length, 50);
		montada.desmontar();
	});
});

test('exentos: añadir, quitar, casilla y texto sin añadir llegan al PUT y recarga candidatos', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { ctx, tostadas } = contextoConTostadas();
		const { api, estado } = crearApi({
			exclusions: {
				libraries: ['lib1', 'fantasma'],
				folders: ['/v/VIEJA', '/v/QUITAR'],
				names: ['Cine'],
			},
		});
		const almacen = almacenCon([
			{ id: 'lib1', nombre: 'Películas', tipo: 'movies' },
			{ id: 'lib2', nombre: 'Series', tipo: 'shows' },
			{ id: 'lib5', nombre: 'Vídeos', tipo: 'videos' },
		]);
		const { montada, contenido } = montar({ api, ctx, almacen });
		await asentar();
		assert.equal(estado.candidatosLlamadas.length, 1);
		botonExentos(contenido).click();
		await asentar();
		const modal = modalExentos(documento);

		const lib2 = casillaDe(modal, 'lib2');
		lib2.checked = true;
		lib2.dispatch('change', { target: lib2 });
		const fantasma = casillaDe(modal, 'fantasma');
		fantasma.checked = false;
		fantasma.dispatch('change', { target: fantasma });

		const inputCarpeta = campo(modal, 'Ruta de la carpeta');
		const filaCarpeta = inputCarpeta.parentNode;
		const anadirCarpeta = buscarEnArbol(filaCarpeta, (n) => n.tagName === 'BUTTON');
		inputCarpeta.value = '/v/PELIS';
		anadirCarpeta.click();
		assert.ok(textosDeFilas(modal).includes('/v/PELIS'));

		const quitar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON'
			&& n.getAttribute('aria-label') === 'Quitar /v/QUITAR');
		assert.ok(quitar);
		assert.equal(quitar.textContent, 'Quitar');
		quitar.click();
		assert.equal(textosDeFilas(modal).includes('/v/QUITAR'), false);

		const inputNombre = campo(modal, 'Palabras del título, de la serie o del fichero');
		inputNombre.value = 'Serie Azul';
		let prevenido = false;
		inputNombre.dispatch('keydown', {
			key: 'Enter',
			preventDefault() { prevenido = true; },
		});
		assert.equal(prevenido, true);
		assert.ok(textosDeFilas(modal).includes('Serie Azul'));

		inputCarpeta.value = '/v/SIN_ANADIR';
		inputNombre.value = 'Extra Sin Añadir';
		const guardar = botonTexto(modal, 'Guardar');
		const cancelar = botonTexto(modal, 'Cancelar');
		guardar.click();
		assert.equal(guardar.disabled, true);
		assert.equal(cancelar.disabled, true);
		await asentar();

		assert.equal(estado.puts.length, 1);
		assert.deepEqual(estado.puts[0], {
			libraries: ['lib1', 'lib2'],
			folders: ['/v/VIEJA', '/v/PELIS', '/v/SIN_ANADIR'],
			names: ['Cine', 'Serie Azul', 'Extra Sin Añadir'],
		});
		assert.equal(modalExentos(documento), null);
		assert.equal(botonExentos(contenido).textContent, 'Exentos (8)');
		assert.ok(tostadas.some((item) => item.texto === 'Exentos guardados' && !item.error));
		assert.equal(estado.candidatosLlamadas.length, 2);
		montada.desmontar();
	});
});

test('exentos: guardar descarta una carga de candidatos anterior en marcha', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolverPrimera = null;
		let llamada = 0;
		const { api, estado } = crearApi({
			candidatos: () => {
				llamada++;
				if (llamada === 1) {
					return new Promise((resolve) => {
						resolverPrimera = resolve;
					});
				}
				return Promise.resolve({
					total: 1,
					total_saving_bytes: 1000,
					total_encode_seconds: 60,
					candidates: [candidato({ title: 'Después' })],
				});
			},
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		assert.equal(estado.candidatosLlamadas.length, 1);
		botonExentos(contenido).click();
		await asentar();
		const modal = modalExentos(documento);
		botonTexto(modal, 'Guardar').click();
		await asentar();
		assert.equal(estado.candidatosLlamadas.length, 2);
		assert.match(contenido.textContent, /Después/);
		resolverPrimera({
			total: 1,
			total_saving_bytes: 1000,
			total_encode_seconds: 60,
			candidates: [candidato({ title: 'Antes' })],
		});
		await asentar();
		assert.match(contenido.textContent, /Después/);
		assert.doesNotMatch(contenido.textContent, /Antes/);
		montada.desmontar();
	});
});

test('exentos: Escape no guarda, cierra y devuelve el foco al botón; desmontar cierra', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({ exclusions: { libraries: [], folders: [], names: [] } });
		const { montada, contenido } = montar({ api });
		await asentar();
		const boton = botonExentos(contenido);
		boton.click();
		await asentar();
		let modal = modalExentos(documento);
		assert.ok(modal);
		const inputCarpeta = campo(modal, 'Ruta de la carpeta');
		assert.equal(documento.activeElement, inputCarpeta);
		inputCarpeta.value = '/v/NUEVA';
		modal.dispatch('keydown', { key: 'Escape', preventDefault() {} });
		assert.equal(estado.puts.length, 0);
		assert.equal(modalExentos(documento), null);
		assert.equal(documento.activeElement, boton);

		boton.click();
		await asentar();
		modal = modalExentos(documento);
		assert.ok(modal);
		montada.desmontar();
		assert.equal(modalExentos(documento), null);
	});
});

test('exentos: un 400 enseña el mensaje sin cerrar y se puede corregir', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const originalError = console.error;
		console.error = () => {};
		try {
			const errorPut = new Error('carpeta "PELIS": debe ser una ruta absoluta');
			errorPut.status = 400;
			const { api, estado } = crearApi({ errorPut });
			const { montada, contenido } = montar({ api });
			await asentar();
			botonExentos(contenido).click();
			await asentar();
			const modal = modalExentos(documento);
			const inputCarpeta = campo(modal, 'Ruta de la carpeta');
			inputCarpeta.value = 'PELIS';
			const guardar = botonTexto(modal, 'Guardar');
			const cancelar = botonTexto(modal, 'Cancelar');
			guardar.click();
			await asentar();

			assert.equal(estado.puts.length, 1);
			assert.equal(modalExentos(documento), modal);
			const errorEl = buscarEnArbol(modal, (n) => String(n.className).includes('error-accion'));
			assert.ok(errorEl);
			assert.equal(errorEl.hidden, false);
			assert.equal(errorEl.textContent, 'carpeta "PELIS": debe ser una ruta absoluta');
			assert.equal(guardar.disabled, false);
			assert.equal(cancelar.disabled, false);

			estado.errorPut = null;
			inputCarpeta.value = '';
			guardar.click();
			await asentar();
			assert.equal(estado.puts.length, 2);
			assert.equal(modalExentos(documento), null);
			montada.desmontar();
		} finally {
			console.error = originalError;
		}
	});
});

test('exentos: si no se pueden leer del servidor, el diálogo no se abre y nada se guarda', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const originalError = console.error;
		console.error = () => {};
		try {
			const { api, estado } = crearApi({
				errorGet: new Error('sin red'),
				exclusions: { libraries: ['lib1'], folders: [], names: [] },
			});
			const { ctx, tostadas } = contextoConTostadas();
			const { montada, contenido } = montar({ api, ctx });
			await asentar();
			botonExentos(contenido).click();
			await asentar();
			assert.equal(modalExentos(documento), null);
			assert.deepEqual(tostadas, [{ texto: 'sin red', error: true }]);

			// Con el servidor de vuelta, abre con lo guardado y lo conserva.
			estado.errorGet = null;
			botonExentos(contenido).click();
			await asentar();
			botonTexto(modalExentos(documento), 'Guardar').click();
			await asentar();
			assert.deepEqual(estado.puts, [{ libraries: ['lib1'], folders: [], names: [] }]);
			montada.desmontar();
		} finally {
			console.error = originalError;
		}
	});
});

test('exentos: Cancelar cierra sin guardar y el foco sigue en el diálogo al quitar una fila', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({ exclusions: { libraries: [], folders: ['/v/A'], names: [] } });
		const { montada, contenido } = montar({ api });
		await asentar();
		botonExentos(contenido).click();
		await asentar();
		const modal = modalExentos(documento);
		botonTexto(modal, 'Quitar').click();
		assert.equal(documento.activeElement, campo(modal, 'Ruta de la carpeta'));
		botonTexto(modal, 'Cancelar').click();
		assert.equal(modalExentos(documento), null);
		assert.equal(estado.puts.length, 0);
		montada.desmontar();
	});
});
