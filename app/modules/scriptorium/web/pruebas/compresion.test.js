import test from 'node:test';
import assert from 'node:assert/strict';
import {
	CLAVE_SESION,
	guardarUltimoResultado,
	leerUltimoResultado,
	montarCompresion,
} from '../js/vistas/compresion.js';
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

function crearAlmacenamientoFalso(inicial = {}) {
	const datos = new Map(Object.entries(inicial));
	return {
		datos,
		getItem(llave) {
			return datos.has(llave) ? datos.get(llave) : null;
		},
		setItem(llave, valor) {
			datos.set(llave, String(valor));
		},
		removeItem(llave) {
			datos.delete(llave);
		},
	};
}

test('compresión: guarda y lee el último resultado en sessionStorage', () => {
	const almacenamiento = crearAlmacenamientoFalso();
	const resultado = { total: 1, candidates: [candidato()] };
	guardarUltimoResultado(resultado, almacenamiento);
	assert.deepEqual(leerUltimoResultado(almacenamiento), resultado);
	almacenamiento.setItem(CLAVE_SESION, '{roto');
	assert.equal(leerUltimoResultado(almacenamiento), null);
});

test('compresión: sin resultado guardado pinta 12 filas vacías y luego totales y tabla', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver = null;
		const respuesta = {
			total: 1,
			examined: 5,
			discarded: {},
			total_saving_bytes: 3400000000,
			total_encode_seconds: 7800,
			candidates: [candidato()],
		};
		const llamadas = [];
		const api = {
			candidatos: (opciones) => {
				llamadas.push(opciones);
				return new Promise((r) => {
					resolver = () => r(respuesta);
				});
			},
			trabajos: async () => [],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento: crearAlmacenamientoFalso(),
		});
		const vacias = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('fila-comp') && String(nodo.className).includes('vacia')) vacias.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(vacias.length, 12);
		await new Promise((r) => setTimeout(r, 0));
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		const texto = contenido.textContent;
		assert.match(texto, /Compresión/);
		assert.match(texto, /Película uno/);
		assert.match(texto, /3,2 GB · 41 %/);
		assert.match(texto, /2 h 10 min/);
		const enlace = buscarEnArbol(contenido, (n) => n.tagName === 'A' && n.href === '/elemento/plex:movie:1');
		assert.ok(enlace);
		assert.equal(llamadas.length, 1);
		montada.desmontar();
	});
});

test('compresión: pinta al momento el último resultado guardado y revalida detrás', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacenamiento = crearAlmacenamientoFalso();
		guardarUltimoResultado({
			total: 2,
			total_saving_bytes: 1000000000,
			total_encode_seconds: 3600,
			candidates: [candidato({ title: 'Guardada' })],
		}, almacenamiento);
		let resolver = null;
		const api = {
			candidatos: () => new Promise((r) => {
				resolver = () => r({
					total: 1,
					total_saving_bytes: 2000000000,
					total_encode_seconds: 1800,
					candidates: [candidato({ title: 'Revalidada' })],
				});
			}),
			trabajos: async () => [],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento,
		});
		assert.match(contenido.textContent, /Guardada/);
		await new Promise((r) => setTimeout(r, 0));
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /Revalidada/);
		assert.deepEqual(JSON.parse(almacenamiento.getItem(CLAVE_SESION)).candidates[0].title, 'Revalidada');
		montada.desmontar();
	});
});

test('compresión: marca los trabajos en marcha y los totales de En marcha', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const api = {
			candidatos: async () => ({
				total: 1,
				total_saving_bytes: 1000000000,
				total_encode_seconds: 3600,
				candidates: [candidato({ paths: ['/media/uno.mkv'] })],
			}),
			trabajos: async () => [
				{ id: 1, estado: 'codificando', ruta_local: '/media/uno.mkv', titulo: 'Uno' },
				{ id: 2, estado: 'pendiente', ruta_local: '/media/dos.mkv', titulo: 'Dos' },
			],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento: crearAlmacenamientoFalso(),
		});
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /1 codificando, 1 en cola/);
		const etiqueta = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('etiqueta-trabajo'));
		assert.ok(etiqueta);
		assert.match(etiqueta.textContent, /CODIFICANDO/);
		montada.desmontar();
	});
});

test('compresión: un error de carga se registra y se dice en pantalla', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const originalError = console.error;
		let registrado = false;
		console.error = () => {
			registrado = true;
		};
		try {
			const api = {
				candidatos: async () => {
					throw new Error('NAS caído');
				},
				trabajos: async () => [],
			};
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			const montada = montarCompresion({
				ctx: ctxEspanol,
				almacen: { estado: { red: 'conectado' } },
				ruta: { nombre: 'compresion' },
				vistaEl: vista,
				contenidoEl: contenido,
				armazon: null,
				navegar: () => {},
				api,
				almacenamiento: crearAlmacenamientoFalso(),
			});
			await new Promise((r) => setTimeout(r, 0));
			assert.equal(registrado, true);
			assert.match(contenido.textContent, /No se pudieron cargar los candidatos: NAS caído/);
			montada.desmontar();
		} finally {
			console.error = originalError;
		}
	});
});

test('compresión: pagina con offset hasta cargar todos los candidatos y el recuento coincide', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const todos = [candidato({ item_id: 'plex:movie:1', title: 'Uno' }),
			candidato({ item_id: 'plex:movie:2', title: 'Dos' }),
			candidato({ item_id: 'plex:movie:3', title: 'Tres' })];
		const llamadas = [];
		const api = {
			candidatos: async (opciones = {}) => {
				llamadas.push({ ...opciones });
				const offset = Number(opciones.offset) || 0;
				const pagina = todos.slice(offset, offset + 2);
				return {
					total: 3,
					total_saving_bytes: 3 * 3400000000,
					total_encode_seconds: 3 * 7800,
					candidates: pagina,
				};
			},
			trabajos: async () => [],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento: crearAlmacenamientoFalso(),
		});
		await new Promise((r) => setTimeout(r, 0));
		await new Promise((r) => setTimeout(r, 0));
		assert.equal(llamadas.length, 2);
		assert.equal(llamadas[0].limit, 1000);
		assert.equal(llamadas[1].offset, 2);
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && nodo.className && String(nodo.className).includes('fila-comp')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(filas.length, 3);
		assert.ok(filas.some((fila) => fila.textContent.includes('Tres')));
		const total = buscarEnArbol(contenido, (n) => n.className === 'total-valor num');
		assert.equal(total.textContent, '3');
		montada.desmontar();
	});
});

test('compresión: un total no numérico se muestra como error visible', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const api = {
			candidatos: async () => ({ candidates: [candidato()] }),
			trabajos: async () => [],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento: crearAlmacenamientoFalso(),
		});
		await new Promise((r) => setTimeout(r, 0));
		await new Promise((r) => setTimeout(r, 0));
		const error = buscarEnArbol(contenido, (n) => n.className === 'error-accion');
		assert.ok(error);
		assert.equal(error.hidden, false);
		assert.match(error.textContent, /no trae un total numérico/);
		montada.desmontar();
	});
});

test('compresión: al destruir la vista no se piden más páginas', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const llamadas = [];
		let resolverSegunda = null;
		const api = {
			candidatos: (opciones = {}) => {
				const offset = Number(opciones.offset) || 0;
				llamadas.push(offset);
				if (offset === 0) {
					return Promise.resolve({
						total: 3,
						candidates: [candidato({ item_id: 'plex:movie:1', title: 'Uno' })],
					});
				}
				return new Promise((r) => {
					resolverSegunda = () => r({
						total: 3,
						candidates: [candidato({ item_id: 'plex:movie:2', title: 'Dos' })],
					});
				});
			},
			trabajos: async () => [],
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarCompresion({
			ctx: ctxEspanol,
			almacen: { estado: { red: 'conectado' } },
			ruta: { nombre: 'compresion' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api,
			almacenamiento: crearAlmacenamientoFalso(),
		});
		await new Promise((r) => setTimeout(r, 0));
		await new Promise((r) => setTimeout(r, 0));
		assert.deepEqual(llamadas, [0, 1]);
		montada.desmontar();
		resolverSegunda();
		await new Promise((r) => setTimeout(r, 0));
		assert.deepEqual(llamadas, [0, 1]);
	});
});
