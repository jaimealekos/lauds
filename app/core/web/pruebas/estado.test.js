import test from 'node:test';
import assert from 'node:assert/strict';
import { montarEstado } from '../js/vistas/estado.js';
import { ctxPrueba } from './textos-prueba.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from './ayuda-dom.js';

async function conDocumento(documento, fn) {
	const documentoAnterior = globalThis.document;
	const ventanaAnterior = globalThis.window;
	const locationAnterior = globalThis.location;
	globalThis.document = documento;
	globalThis.window = { addEventListener() {}, removeEventListener() {} };
	globalThis.location = { hostname: '127.0.0.1', host: '127.0.0.1:32519', origin: 'http://127.0.0.1:32519' };
	try {
		return await fn();
	} finally {
		if (documentoAnterior === undefined) delete globalThis.document;
		else globalThis.document = documentoAnterior;
		if (ventanaAnterior === undefined) delete globalThis.window;
		else globalThis.window = ventanaAnterior;
		if (locationAnterior === undefined) delete globalThis.location;
		else globalThis.location = locationAnterior;
	}
}

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function crearAlmacen(estado = { red: 'conectado', version: 'v1', error: '' }) {
	const suscriptoresEstado = new Set();
	const almacen = {
		estado,
		bibliotecas: () => [],
		alCambiar() {
			return () => {};
		},
		alEstado(fn) {
			suscriptoresEstado.add(fn);
			return () => suscriptoresEstado.delete(fn);
		},
		emitirEstado(nuevo) {
			almacen.estado = nuevo;
			for (const fn of [...suscriptoresEstado]) fn(nuevo);
		},
	};
	return almacen;
}

function statusNas() {
	return {
		catalog: {
			loaded: true,
			read_at: '2026-12-17T10:30:00Z',
			refreshing: false,
			last_started: '2026-12-17T10:29:00Z',
			last_finished: '2026-12-17T10:30:00Z',
			last_duration_ms: 60000,
			last_error: '',
		},
		workers: { downloads: 'ok', compression: 'ok' },
		sync: { version: 'abcd1234' },
		images: { pregenerating: false },
	};
}

test('estado: pinta sincronización, NAS y trabajador con los datos de ambas APIs', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const api = {
			estado: async () => statusNas(),
			estadoLocal: async () => ({
				nas: 'conectado',
				version: 'abcd1234',
				web: 'w1',
				ultimo_contacto: '2026-12-17T10:30:05Z',
				pendientes: 0,
				miniaturas: { hechas: 100, total: 120 },
				error: '',
			}),
			releerPlex: async () => ({ refreshing: true }),
		};
		const almacen = crearAlmacen();
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const contexto = ctxPrueba();
		const montada = montarEstado({
			almacen,
			api,
			ruta: { nombre: 'estado' },
			vistaEl: vista,
			contenidoEl: contenido,
			ctx: contexto,
			armazon: null,
			navegar: () => {},
		});
		await new Promise((r) => setTimeout(r, 0));
		const texto = contenido.textContent;
		assert.match(texto, /Estado/);
		assert.match(texto, /Sincronización/);
		assert.match(texto, /abcd1234/);
		assert.match(texto, /100 \/ 120/);
		assert.match(texto, /127\.0\.0\.1:32519/);
		assert.match(texto, /NAS/);
		assert.match(texto, /Trabajador/);
		assert.match(texto, /Compresión/);
		assert.match(texto, /en marcha/);
		assert.match(texto, /Releer Plex/);
		montada.desmontar();
	});
});

test('estado: local 404 se muestra como navegador sin espejo', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const api = {
			estado: async () => statusNas(),
			estadoLocal: async () => null,
			releerPlex: async () => ({ refreshing: true }),
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const contexto = ctxPrueba();
		const montada = montarEstado({
			almacen: crearAlmacen(),
			api,
			ruta: { nombre: 'estado' },
			vistaEl: vista,
			contenidoEl: contenido,
			ctx: contexto,
			armazon: null,
			navegar: () => {},
		});
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /navegador, sin espejo/);
		montada.desmontar();
	});
});

test('estado: Releer Plex se carga, desactiva mientras relee y muestra error explícito', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const llamadas = [];
		let resolver = null;
		const api = {
			estado: async () => statusNas(),
			estadoLocal: async () => null,
			releerPlex: () => {
				llamadas.push(Date.now());
				return new Promise((r) => {
					resolver = () => r({ refreshing: true });
				});
			},
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const contexto = ctxPrueba();
		const montada = montarEstado({
			almacen: crearAlmacen(),
			api,
			ruta: { nombre: 'estado' },
			vistaEl: vista,
			contenidoEl: contenido,
			ctx: contexto,
			armazon: null,
			navegar: () => {},
		});
		await new Promise((r) => setTimeout(r, 0));
		let boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Releer Plex');
		assert.ok(boton);
		boton.click();
		assert.equal(llamadas.length, 1);
		boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && String(n.textContent).includes('Releyendo'));
		assert.ok(boton);
		assert.equal(boton.disabled, true);
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		assert.ok(buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Releer Plex'));

		api.releerPlex = async () => {
			throw new Error('bibliotecario.service parado');
		};
		boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Releer Plex');
		boton.click();
		await new Promise((r) => setTimeout(r, 0));
		assert.match(
			contenido.textContent,
			/No se pudo releer Plex: bibliotecario\.service parado\. Comprueba que lauds\.service está en marcha en el NAS\./,
		);
		montada.desmontar();
	});
});

test('estado: sin conexión desactiva Releer Plex con la razón debajo', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const api = {
			estado: async () => statusNas(),
			estadoLocal: async () => null,
			releerPlex: async () => ({ refreshing: true }),
		};
		const almacen = crearAlmacen({ red: 'sin_conexion', version: 'v1', error: '' });
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const contexto = ctxPrueba();
		const montada = montarEstado({
			almacen,
			api,
			ruta: { nombre: 'estado' },
			vistaEl: vista,
			contenidoEl: contenido,
			ctx: contexto,
			armazon: null,
			navegar: () => {},
		});
		await new Promise((r) => setTimeout(r, 0));
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Releer Plex');
		assert.equal(boton.disabled, true);
		assert.match(contenido.textContent, /Sin conexión con el NAS/);
		montada.desmontar();
	});
});
