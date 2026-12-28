import test from 'node:test';
import assert from 'node:assert/strict';
import {
	CLAVE_SESION,
	guardarUltimoRegistro,
	leerUltimoRegistro,
	montarBorrados,
} from '../js/vistas/borrados.js';
import { crearFormato } from '/js/formato.js';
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

function almacenFalso() {
	return {
		estado: { red: 'conectado', version: 'v1', error: '' },
		alCambiar: () => () => {},
		alEstado: () => () => {},
	};
}

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

test('borrados: guarda y lee el último registro de sesión', () => {
	const datos = new Map();
	const almacenamiento = {
		getItem: (clave) => (datos.has(clave) ? datos.get(clave) : null),
		setItem: (clave, valor) => datos.set(clave, String(valor)),
		removeItem: (clave) => datos.delete(clave),
	};
	const entradas = [{ time: '2026-12-17T18:04:00Z', title: 'Una', path: '/a.mkv', size_bytes: 10, result: 'borrado' }];
	guardarUltimoRegistro(entradas, almacenamiento);
	assert.equal(datos.has(CLAVE_SESION), true);
	assert.deepEqual(leerUltimoRegistro(almacenamiento), entradas);
	almacenamiento.setItem(CLAVE_SESION, '{roto');
	assert.equal(leerUltimoRegistro(almacenamiento), null);
});

test('borrados: /salud/borrados pinta las entradas de un fetch falso', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const llamadas = [];
		const fetchFalso = async (url, init) => {
			llamadas.push({ url, init });
			return {
				ok: true,
				status: 200,
				text: async () => JSON.stringify({
					entries: [
						{
							time: '2026-12-17T18:04:00Z',
							group_id: 'imdb:tt123',
							item_id: 'm1',
							media_id: 'mv2',
							title: 'Película vieja',
							path: '/media/PELIS/vieja.mkv',
							size_bytes: 4200000000,
							result: 'borrado',
						},
						{
							time: '2026-12-16T09:30:00Z',
							group_id: 'imdb:tt456',
							item_id: '',
							media_id: '',
							title: '',
							path: '/media/PELIS/rota.mkv',
							size_bytes: 1000,
							result: 'error: no se pudo borrar',
						},
					],
				}),
			};
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const almacenamiento = {
			datos: new Map(),
			getItem(clave) { return this.datos.has(clave) ? this.datos.get(clave) : null; },
			setItem(clave, valor) { this.datos.set(clave, String(valor)); },
			removeItem(clave) { this.datos.delete(clave); },
		};
		const montada = montarBorrados({
			ctx: ctxEspanol,
			almacen: almacenFalso(),
			ruta: { nombre: 'borrados' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api: null,
			fetch: fetchFalso,
			almacenamiento,
			tostar: () => {},
		});
		await tick();
		await tick();
		assert.equal(llamadas.length, 1);
		assert.equal(llamadas[0].url, '/api/biblioteca/health/deletions');
		const texto = contenido.textContent;
		assert.match(texto, /Registro de borrados/);
		assert.match(texto, /2 entradas/);
		assert.match(texto, /17-12-2026 18:04/);
		assert.match(texto, /Película vieja/);
		assert.match(texto, /\/media\/PELIS\/vieja\.mkv/);
		assert.match(texto, /3,9 GB/);
		assert.match(texto, /Borrado/);
		assert.match(texto, /Error/);
		assert.match(texto, /error: no se pudo borrar/);
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).startsWith('fila-borrado')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(filas.length, 2);
		assert.equal(filas[0].tagName, 'DIV');
		assert.equal(filas[0].getAttribute('href'), null);
		assert.match(filas[0].getAttribute('aria-label'), /17-12-2026 18:04/);
		montada.desmontar();
	});
});

test('borrados: error de red pinta el vacío con Reintentar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let intentos = 0;
		const fetchFalso = async () => {
			intentos++;
			if (intentos === 1) return { ok: false, status: 500, text: async () => JSON.stringify({ error: 'caído' }) };
			return { ok: true, status: 200, text: async () => JSON.stringify({ entries: [] }) };
		};
		const contenido = new NodoFalso('div');
		const montada = montarBorrados({
			ctx: ctxEspanol,
			almacen: almacenFalso(),
			ruta: { nombre: 'borrados' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			fetch: fetchFalso,
			almacenamiento: null,
			tostar: () => {},
		});
		await tick();
		await tick();
		assert.match(contenido.textContent, /No se pudo leer el registro: caído/);
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar');
		assert.ok(boton);
		boton.click();
		await tick();
		await tick();
		assert.equal(intentos, 2);
		assert.match(contenido.textContent, /Aún no se ha borrado nada/);
		montada.desmontar();
	});
});

test('borrados: una respuesta sin entries es error, no una lista vacía', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fetchFalso = async () => ({
			ok: true,
			status: 200,
			text: async () => JSON.stringify({ nada: 1 }),
		});
		const contenido = new NodoFalso('div');
		const montada = montarBorrados({
			ctx: ctxEspanol,
			almacen: almacenFalso(),
			ruta: { nombre: 'borrados' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			fetch: fetchFalso,
			almacenamiento: null,
			tostar: () => {},
		});
		await tick();
		await tick();
		assert.match(contenido.textContent, /no trae entradas/);
		assert.doesNotMatch(contenido.textContent, /Aún no se ha borrado nada/);
		assert.ok(buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar'));
		montada.desmontar();
	});
});

test('borrados: un registro guardado sin entries se descarta', () => {
	const datos = new Map([[CLAVE_SESION, JSON.stringify({ nada: 1 })]]);
	const almacenamiento = {
		getItem: (clave) => (datos.has(clave) ? datos.get(clave) : null),
		setItem: (clave, valor) => datos.set(clave, String(valor)),
		removeItem: (clave) => datos.delete(clave),
	};
	const originalWarn = console.warn;
	console.warn = () => {};
	try {
		assert.equal(leerUltimoRegistro(almacenamiento), null);
	} finally {
		console.warn = originalWarn;
	}
	assert.equal(datos.has(CLAVE_SESION), false);
});

test('borrados: fecha, cifra y tamaño salen con el formato en inglés del contexto', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fetchFalso = async () => ({
			ok: true,
			status: 200,
			text: async () => JSON.stringify({
				entries: [{
					time: '2026-12-17T18:04:00Z',
					group_id: 'imdb:tt123',
					item_id: 'm1',
					media_id: 'mv2',
					title: 'Old movie',
					path: '/media/MOVIES/old.mkv',
					size_bytes: 4200000000,
					result: 'borrado',
				}],
			}),
		});
		const contenido = new NodoFalso('div');
		const montada = montarBorrados({
			almacen: almacenFalso(),
			ruta: { nombre: 'borrados' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api: null,
			fetch: fetchFalso,
			almacenamiento: null,
			tostar: () => {},
			ctx: { ...ctxPrueba({ modulos: ['biblioteca'], idioma: 'en' }), formato: crearFormato('en') },
		});
		await tick();
		await tick();
		assert.match(contenido.textContent, /12-17-2026 18:04/);
		assert.match(contenido.textContent, /3\.9 GB/);
		montada.desmontar();
	});
});
