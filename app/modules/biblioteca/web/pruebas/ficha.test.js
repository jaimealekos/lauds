import test from 'node:test';
import assert from 'node:assert/strict';
import { montarFicha } from '../js/vistas/ficha.js';
import { crearHuecos } from '/js/huecos.js';
import { aportarAcciones, aportarSeccion as aportarReparto } from '/vigilia/js/ficha.js';
import { aportarSeccion as aportarCompresion } from '/scriptorium/js/ficha.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['biblioteca', 'vigilia', 'scriptorium'] });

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

function filaPelicula(extra = {}) {
	return {
		id: 'plex:item:1',
		kind: 'movie',
		title: 'El árbol de la vida',
		year: 2011,
		dur: 6720000,
		size: 12345678900,
		height: 2160,
		vcodec: 'hevc',
		imdb: 'tt0478304',
		img: 'abc',
		color: '#334455',
		parent: '',
		index: null,
		added: 1700000000,
		nchild: 0,
		nleaf: 0,
		lib: 'plex:library:1',
		...extra,
	};
}

function detallePelicula(extra = {}) {
	return {
		id: 'plex:item:1',
		summary: 'Una sinopsis cualquiera.',
		tagline: '',
		genres: ['Drama'],
		people: [
			['Jane Doe', 'director', ''],
			['John Roe', 'actor', 'Personaje'],
		],
		rating: 7.8,
		content_rating: 'PG-13',
		studio: 'Estudio',
		release: '2011-05-01',
		media: [
			[3840, 2160, 'hevc', 'mkv', 18200, ['Español'], ['Inglés'], 12345678900, '/media/peli.mkv', 1],
		],
		...extra,
	};
}

function crearAlmacenFalso(opciones = {}) {
	const filas = new Map();
	for (const fila of opciones.filas || []) filas.set(fila.id, fila);
	const detalles = new Map(opciones.detalles || []);
	const hijos = opciones.hijos || new Map();
	const cargadosHijos = new Set();
	const suscriptoresCambio = new Set();
	const suscriptoresEstado = new Set();
	let estado = opciones.estado || { red: 'conectado', version: 'v1', error: '' };
	const almacen = {
		estado,
		bibliotecas: () => opciones.bibliotecas || [{ id: 'plex:library:1', nombre: 'Películas', tipo: 'movie', total: filas.size }],
		elemento: (id) => filas.get(id) || null,
		ficha: (id) => (detalles.has(id) ? detalles.get(id) : null),
		hijos: (id) => (cargadosHijos.has(id) ? (hijos.get(id) || []) : null),
		cargarHijos: async (id) => {
			cargadosHijos.add(id);
			return hijos.get(id) || [];
		},
		cargarFicha: async (id) => {
			if (opciones.cargarFicha) return opciones.cargarFicha(id);
			return detalles.get(id) || null;
		},
		miniatura: (fila, ancho) => (fila.img ? `/api/biblioteca/img/${ancho}/${fila.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptoresCambio.add(fn);
			return () => suscriptoresCambio.delete(fn);
		},
		alEstado(fn) {
			suscriptoresEstado.add(fn);
			return () => suscriptoresEstado.delete(fn);
		},
		ponerFila(fila) {
			if (fila) filas.set(fila.id, fila);
		},
		quitarFila(id) {
			filas.delete(id);
		},
		ponerDetalle(detalle) {
			detalles.set(detalle.id, detalle);
		},
		emitirCambio(evento) {
			for (const fn of [...suscriptoresCambio]) fn(evento);
		},
		emitirEstado(nuevo) {
			estado = nuevo;
			almacen.estado = nuevo;
			for (const fn of [...suscriptoresEstado]) fn(nuevo);
		},
	};
	let repartoValor = opciones.reparto;
	if (opciones.reparto !== undefined) {
		almacen.reparto = () => (typeof repartoValor === 'function' ? repartoValor() : repartoValor);
		almacen.ponerReparto = (valor) => {
			repartoValor = valor;
		};
	}
	if (opciones.personas) {
		const personas = opciones.personas;
		almacen.persona = (id) => personas.get(id) || null;
	}
	if (opciones.cine !== undefined) {
		const cine = opciones.cine;
		almacen.cine = () => (typeof cine === 'function' ? cine() : cine);
	}
	if (opciones.cargarCine) almacen.cargarCine = opciones.cargarCine;
	if (opciones.repartoCompleto !== undefined) {
		let repartoCompleto = opciones.repartoCompleto;
		almacen.llamadasRepartoCompleto = 0;
		almacen.argumentosRepartoCompleto = [];
		almacen.repartoCompleto = (titleId) => {
			almacen.llamadasRepartoCompleto++;
			almacen.argumentosRepartoCompleto.push(titleId);
			return typeof repartoCompleto === 'function'
				? repartoCompleto(almacen)
				: Promise.resolve(repartoCompleto);
		};
		almacen.ponerRepartoCompleto = (valor) => {
			repartoCompleto = valor;
		};
	}
	return almacen;
}

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function montar(almacen, vista, contenido, opciones = {}) {
	const ctx = { ...ctxPrueba({ modulos: ['biblioteca', 'vigilia', 'scriptorium'] }), api: opciones.api || null };
	const huecos = crearHuecos(() => ctx);
	huecos.registrar('vigilia', {
		'ficha.acciones': aportarAcciones,
		'ficha.secciones': aportarReparto,
	});
	huecos.registrar('scriptorium', { 'ficha.secciones': aportarCompresion });
	ctx.huecos = huecos;
	return montarFicha({
		almacen,
		ruta: { nombre: 'elemento', id: opciones.id || 'plex:item:1' },
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		api: opciones.api || null,
		dpr: 1,
		tostar: () => {},
		ctx,
	});
}

const tick = () => new Promise((r) => setTimeout(r, 0));

test('ficha: pinta película con datos del nivel superior, detalle, versiones y compresión', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{
					item_id: fila.id,
					media_id: 'media-1',
					title: fila.title,
					saving_bytes: 3400000000,
					saving_ratio: 0.41,
					encode_seconds: 7800,
					score: 1600000,
				}],
			}),
			probar: async (cuerpo) => ({ id: 'sonda-1', state: 'queued', ...cuerpo }),
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();

		const texto = contenido.textContent;
		assert.match(texto, /El árbol de la vida/);
		assert.match(texto, /PELÍCULA/);
		assert.match(texto, /2011/);
		assert.match(texto, /1 h 52 min/);
		assert.match(texto, /PG-13/);
		assert.match(texto, /7,8/);
		assert.match(texto, /Drama/);
		assert.match(texto, /2160p · HEVC/);
		assert.match(texto, /Una sinopsis cualquiera/);
		assert.match(texto, /Reparto/);
		assert.match(texto, /Jane Doe/);
		assert.match(texto, /Versiones y ficheros/);
		assert.match(texto, /\/media\/peli\.mkv/);
		assert.match(texto, /3,2 GB/);
		assert.match(texto, /41 % del fichero/);
		assert.ok(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('panel-compresion')));
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
		assert.ok(boton);
		montada.desmontar();
	});
});

test('ficha: la sonda llama a la API con item_id y media_id y muestra el error si falla', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const llamadas = [];
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{ item_id: fila.id, media_id: 'media-9', saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
			}),
			probar: async (cuerpo) => {
				llamadas.push(cuerpo);
				throw new Error('el fichero no existe');
			},
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
		assert.ok(boton);
		boton.click();
		await tick();
		assert.deepEqual(llamadas, [{ item_id: fila.id, media_id: 'media-9' }]);
		assert.match(contenido.textContent, /La sonda falló: el fichero no existe\./);
		montada.desmontar();
	});
});

test('ficha: recompresar pide confirmación en modal y envía item_id y media_id', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const trabajos = [];
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{ item_id: fila.id, media_id: 'media-2', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 7800, score: 1 }],
			}),
			recomprimir: async (cuerpo) => {
				trabajos.push(cuerpo);
				return { id: 7, estado: 'pendiente' };
			},
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
		assert.ok(boton);
		boton.click();
		const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
		assert.ok(modal);
		assert.match(modal.textContent, /Recomprimir “El árbol de la vida”/);
		assert.match(modal.textContent, /2 h 10 min de CPU en el NAS/);
		const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
		confirmar.click();
		await tick();
		assert.deepEqual(trabajos, [{ item_id: fila.id, media_id: 'media-2' }]);
		montada.desmontar();
	});
});

test('ficha: actualiza en sitio al cambiar y avisa si desaparece sin redirigir', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, vista, contenido);
		await tick();
		const titulo = buscarEnArbol(contenido, (n) => n.tagName === 'H1');
		const raiz = contenido.children[0];
		assert.ok(titulo);
		almacen.ponerFila(filaPelicula({ title: 'Título nuevo' }));
		almacen.emitirCambio({
			bibliotecas: new Set(),
			ids: new Set([fila.id]),
		});
		assert.equal(titulo.textContent, 'Título nuevo');
		assert.equal(contenido.children[0], raiz);
		almacen.quitarFila(fila.id);
		almacen.emitirCambio({
			bibliotecas: new Set(),
			ids: new Set([fila.id]),
		});
		assert.match(contenido.textContent, /Este elemento ya no está en Plex/);
		montada.desmontar();
	});
});

test('ficha: sin detalle en memoria pinta paneles de alto fijo y los rellena al llegar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		let resolver = null;
		const promesa = new Promise((r) => {
			resolver = r;
		});
		const almacen = crearAlmacenFalso({
			filas: [fila],
			cargarFicha: async () => promesa,
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, vista, contenido);
		const cargas = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('panel-carga')) cargas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.ok(cargas.length >= 1);
		assert.equal(cargas[0].style.height, '120px');
		almacen.ponerDetalle(detallePelicula());
		resolver(detallePelicula());
		await promesa;
		await tick();
		assert.match(contenido.textContent, /Una sinopsis cualquiera/);
		montada.desmontar();
	});
});

test('ficha: sin conexión desactiva Sonda y Recomprimir con la razón debajo', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			estado: { red: 'conectado', version: 'v1', error: '' },
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{ item_id: fila.id, media_id: 'media-1', saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
			}),
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		almacen.emitirEstado({ red: 'sin_conexion', version: 'v1', error: '' });
		const botones = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'BUTTON' && ['Sonda', 'Recomprimir'].includes(nodo.textContent)) botones.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(botones.length, 2);
		assert.ok(botones.every((boton) => boton.disabled === true));
		assert.match(contenido.textContent, /Sin conexión con el NAS/);
		montada.desmontar();
	});
});

function instalarRelojLento() {
	const originalSetTimeout = globalThis.setTimeout;
	const originalClearTimeout = globalThis.clearTimeout;
	const pendientes = new Map();
	let siguiente = 1;
	globalThis.setTimeout = (fn, ms, ...args) => {
		if (Number(ms) >= 1000) {
			const id = siguiente++;
			const handle = {
				_id: id,
				unref() {
					return handle;
				},
			};
			pendientes.set(id, { fn, args });
			return handle;
		}
		return originalSetTimeout(fn, ms, ...args);
	};
	globalThis.clearTimeout = (timer) => {
		if (timer && timer._id && pendientes.has(timer._id)) {
			pendientes.delete(timer._id);
			return;
		}
		return originalClearTimeout(timer);
	};
	return {
		disparar() {
			const entradas = [...pendientes.values()];
			pendientes.clear();
			for (const entrada of entradas) entrada.fn(...entrada.args);
			return entradas.length;
		},
		pendientes: () => pendientes.size,
		restaurar() {
			globalThis.setTimeout = originalSetTimeout;
			globalThis.clearTimeout = originalClearTimeout;
		},
	};
}

async function esperarTurnos() {
	await tick();
	await tick();
	await tick();
}

function apiConSonda(candidato, probar, peticion) {
	return {
		candidatos: async () => ({ total: 1, candidates: [candidato] }),
		probar,
		peticion,
	};
}

test('ficha: la sonda pasa queued → running → done en tres consultas y pinta el resultado', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const reloj = instalarRelojLento();
		try {
			const fila = filaPelicula();
			const almacen = crearAlmacenFalso({
				filas: [fila],
				detalles: [[fila.id, detallePelicula()]],
			});
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			const rutasSonda = [];
			const respuestas = [
				{ id: 'sonda-abc', state: 'running', progress: { text: 'Sondando' } },
				{
					id: 'sonda-abc',
					state: 'done',
					finished_at: '2026-12-17T10:00:00Z',
					result: { rentable: true, crf: 22, vmaf: 95.1, ahorro: 0.38 },
				},
			];
			const api = apiConSonda(
				{ item_id: fila.id, media_id: 'media-3', saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 },
				async () => ({ id: 'sonda-abc', state: 'queued', created_at: '2026-12-17T09:00:00Z' }),
				async (ruta) => {
					rutasSonda.push(ruta);
					return respuestas.shift();
				},
			);
			const montada = montar(almacen, vista, contenido, { api });
			await tick();
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
			boton.click();
			await esperarTurnos();
			assert.deepEqual(rutasSonda, ['/api/scriptorium/engine/probes/sonda-abc']);
			assert.match(contenido.textContent, /Sonda · Sondando/);
			assert.equal(reloj.pendientes(), 1);
			assert.equal(reloj.disparar(), 1);
			await esperarTurnos();
			assert.equal(rutasSonda.length, 2);
			assert.match(contenido.textContent, /Sonda 17-12 · CRF 22 · VMAF 95,1 · ahorro medido 38 %/);
			assert.equal(reloj.pendientes(), 0);
			montada.desmontar();
		} finally {
			reloj.restaurar();
		}
	});
});

test('ficha: desmontar a mitad de una sonda cancela el sondeo y no hace más peticiones', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const reloj = instalarRelojLento();
		try {
			const fila = filaPelicula();
			const almacen = crearAlmacenFalso({
				filas: [fila],
				detalles: [[fila.id, detallePelicula()]],
			});
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			let peticiones = 0;
			const api = apiConSonda(
				{ item_id: fila.id, media_id: 'media-5', saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 },
				async () => ({ id: 'sonda-xyz', state: 'queued' }),
				async () => {
					peticiones++;
					return { id: 'sonda-xyz', state: 'running' };
				},
			);
			const montada = montar(almacen, vista, contenido, { api });
			await tick();
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
			boton.click();
			await esperarTurnos();
			assert.equal(peticiones, 1);
			assert.equal(reloj.pendientes(), 1);
			montada.desmontar();
			assert.equal(reloj.pendientes(), 0);
			assert.equal(reloj.disparar(), 0);
			await esperarTurnos();
			assert.equal(peticiones, 1);
		} finally {
			reloj.restaurar();
		}
	});
});

test('ficha: desmontar a mitad de una recompresión cancela el sondeo de trabajos', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const reloj = instalarRelojLento();
		try {
			const fila = filaPelicula();
			const almacen = crearAlmacenFalso({
				filas: [fila],
				detalles: [[fila.id, detallePelicula()]],
			});
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			let consultas = 0;
			const api = {
				candidatos: async () => ({
					total: 1,
					candidates: [{ item_id: fila.id, media_id: 'media-6', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
				}),
				recomprimir: async () => ({ id: 9, estado: 'pendiente' }),
				trabajos: async () => {
					consultas++;
					return [{ id: 9, estado: 'codificando', titulo: fila.title }];
				},
			};
			const montada = montar(almacen, vista, contenido, { api });
			await tick();
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			boton.click();
			const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
			const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			confirmar.click();
			await esperarTurnos();
			assert.equal(consultas, 1);
			assert.equal(reloj.pendientes(), 1);
			montada.desmontar();
			assert.equal(reloj.pendientes(), 0);
			assert.equal(reloj.disparar(), 0);
			await esperarTurnos();
			assert.equal(consultas, 1);
		} finally {
			reloj.restaurar();
		}
	});
});

test('ficha: si GET /jobs no trae lista o no aparece el trabajo, avisa y vuelve a consultar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const reloj = instalarRelojLento();
		try {
			const fila = filaPelicula();
			const almacen = crearAlmacenFalso({
				filas: [fila],
				detalles: [[fila.id, detallePelicula()]],
			});
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			const respuestas = [[], { error: 'no es lista' }];
			let consultas = 0;
			const api = {
				candidatos: async () => ({
					total: 1,
					candidates: [{ item_id: fila.id, media_id: 'media-7', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
				}),
				recomprimir: async () => ({ id: 11, estado: 'pendiente' }),
				trabajos: async () => {
					consultas++;
					return respuestas.shift();
				},
			};
			const montada = montar(almacen, vista, contenido, { api });
			await tick();
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			boton.click();
			const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
			const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			confirmar.click();
			await esperarTurnos();
			assert.equal(consultas, 1);
			assert.match(contenido.textContent, /el trabajo 11 no aparece en \/api\/scriptorium\/engine\/jobs/);
			assert.equal(reloj.pendientes(), 1);
			reloj.disparar();
			await esperarTurnos();
			assert.equal(consultas, 2);
			assert.match(contenido.textContent, /la respuesta de \/api\/scriptorium\/engine\/jobs no es una lista/);
			assert.equal(reloj.pendientes(), 1);
			montada.desmontar();
			assert.equal(reloj.pendientes(), 0);
		} finally {
			reloj.restaurar();
		}
	});
});

test('ficha: el progreso de recompresión muestra el estado real de GET /jobs sin porcentaje inventado', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{ item_id: fila.id, media_id: 'media-4', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
			}),
			recomprimir: async () => ({ id: 7, estado: 'pendiente' }),
			trabajos: async () => [{ id: 7, estado: 'codificando', titulo: fila.title }],
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
		boton.click();
		const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
		const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
		confirmar.click();
		await tick();
		await tick();
		const progreso = buscarEnArbol(contenido, (n) => n.className === 'progreso-texto num');
		assert.equal(progreso.textContent, 'Codificando');
		const via = buscarEnArbol(contenido, (n) => n.className === 'progreso-via');
		assert.equal(via.hidden, true);
		assert.doesNotMatch(contenido.textContent, /Codificando · 0 %/);
		montada.desmontar();
	});
});

test('ficha: el modal de recomprimir enfoca el botón cuando ya está en el documento', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const api = {
			candidatos: async () => ({
				total: 1,
				candidates: [{ item_id: fila.id, media_id: 'media-2', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
			}),
		};
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		const crearOriginal = documento.createElement.bind(documento);
		const focoConectado = [];
		documento.createElement = (tag) => {
			const nodo = crearOriginal(tag);
			if (String(tag).toLowerCase() === 'button') {
				const enfocar = nodo.focus.bind(nodo);
				nodo.focus = () => {
					focoConectado.push(documento.body.contains(nodo));
					enfocar();
				};
			}
			return nodo;
		};
		try {
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			boton.click();
			const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
			const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			assert.ok(focoConectado.length > 0);
			assert.ok(focoConectado.every(Boolean));
			assert.equal(documento.activeElement, confirmar);
		} finally {
			documento.createElement = crearOriginal;
			montada.desmontar();
		}
	});
});

test('ficha: recomprimir dos veces no deja dos sondeos de trabajos', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const reloj = instalarRelojLento();
		try {
			const fila = filaPelicula();
			const almacen = crearAlmacenFalso({
				filas: [fila],
				detalles: [[fila.id, detallePelicula()]],
			});
			const vista = crearVista();
			const contenido = new NodoFalso('div');
			let idTrabajo = 0;
			const api = {
				candidatos: async () => ({
					total: 1,
					candidates: [{ item_id: fila.id, media_id: 'media-8', title: fila.title, saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 }],
				}),
				recomprimir: async () => {
					idTrabajo++;
					return { id: idTrabajo, estado: 'pendiente' };
				},
				trabajos: async () => [{ id: idTrabajo, estado: 'codificando', titulo: fila.title }],
			};
			const montada = montar(almacen, vista, contenido, { api });
			await tick();
			const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
			const confirmarModal = () => {
				const modal = buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal'));
				const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
				confirmar.click();
			};
			boton.click();
			confirmarModal();
			await esperarTurnos();
			assert.equal(reloj.pendientes(), 1);
			boton.click();
			confirmarModal();
			await esperarTurnos();
			assert.equal(reloj.pendientes(), 1);
			montada.desmontar();
			assert.equal(reloj.pendientes(), 0);
		} finally {
			reloj.restaurar();
		}
	});
});

function repartoDeCine() {
	return [
		{ title: 'tt0000001', person: 'nm0000001', role: 'director', order: 0, part: '' },
		{ title: 'tt0000001', person: 'nm0000002', role: 'writer', order: 0, part: '' },
		{ title: 'tt0000001', person: 'nm0000003', role: 'actor', order: 2, part: 'Personaje B' },
		{ title: 'tt0000001', person: 'nm0000004', role: 'actor', order: 1, part: 'Personaje A' },
		{ title: 'tt0000001', person: 'nm0000005', role: 'cinematographer', order: 0, part: '' },
		{ title: 'tt0000001', person: 'nm0000006', role: 'editor', order: 0, part: '' },
		{ title: 'tt0000001', person: 'nm0000007', role: 'composer', order: 0, part: '' },
	];
}

function personasDeCine() {
	return new Map([
		['nm0000001', { id: 'nm0000001', name: 'Jane Directora' }],
		['nm0000002', { id: 'nm0000002', name: 'John Guionista' }],
		['nm0000003', { id: 'nm0000003', name: 'Actor Dos' }],
		['nm0000004', { id: 'nm0000004', name: 'Actor Uno' }],
		['nm0000005', { id: 'nm0000005', name: 'Foto Persona' }],
		['nm0000006', { id: 'nm0000006', name: 'Montaje Persona' }],
		['nm0000007', { id: 'nm0000007', name: 'Música Persona' }],
	]);
}

test('criterio 14: con reparto de cine enlaza nombres a /persona y pinta guion y equipo', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: repartoDeCine(),
			personas: personasDeCine(),
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		const texto = contenido.textContent;
		assert.match(texto, /Dirección:/);
		assert.match(texto, /Guion:/);
		assert.match(texto, /Fotografía:/);
		assert.match(texto, /Montaje:/);
		assert.match(texto, /Música:/);
		const enlaces = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && String(nodo.href || '').startsWith('/persona/')) enlaces.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		const porHref = new Map(enlaces.map((enlace) => [enlace.href, enlace]));
		for (const id of ['nm0000001', 'nm0000002', 'nm0000003', 'nm0000004', 'nm0000005', 'nm0000006', 'nm0000007']) {
			assert.ok(porHref.has(`/persona/${id}`), `falta el enlace a ${id}`);
		}
		assert.match(porHref.get('/persona/nm0000001').textContent, /Jane Directora/);
		const celdas = enlaces.filter((enlace) => enlace.classList.contains('reparto-item'));
		assert.deepEqual(celdas.map((celda) => celda.href), [
			'/persona/nm0000004',
			'/persona/nm0000003',
		]);
		assert.match(celdas[0].textContent, /Personaje A/);
		montada.desmontar();
	});
});

test('criterio 14: con reparto [] se pinta la gente de Plex sin enlaces', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: [],
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		assert.match(contenido.textContent, /Jane Doe/);
		assert.match(contenido.textContent, /John Roe/);
		const enlaces = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && String(nodo.href || '').startsWith('/persona/')) enlaces.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(enlaces.length, 0);
		montada.desmontar();
	});
});

test('criterio 14: con reparto null pinta hueco de alto fijo y lo rellena sin mover el scroll', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		const promesa = new Promise((resolve) => {
			resolver = resolve;
		});
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: null,
			personas: personasDeCine(),
			cargarCine: () => promesa,
		});
		const vista = crearVista();
		vista.scrollTop = 55;
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, vista, contenido);
		await tick();
		const hueco = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('reparto-carga'));
		assert.ok(hueco);
		assert.equal(hueco.style.height, '134px');
		assert.equal(vista.scrollTop, 55);
		almacen.ponerReparto(repartoDeCine());
		resolver();
		await tick();
		await tick();
		assert.equal(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('reparto-carga')), null);
		assert.ok(buscarEnArbol(contenido, (n) => n.tagName === 'A' && n.href === '/persona/nm0000001'));
		assert.equal(vista.scrollTop, 55);
		montada.desmontar();
	});
});

test('ficha: sin base de cine pinta el reparto de Plex sin panel gris', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		let cargasCine = 0;
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: null,
			cine: null,
			cargarCine: async () => {
				cargasCine++;
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		assert.match(contenido.textContent, /Dirección: Jane Doe/);
		assert.match(contenido.textContent, /John Roe/);
		assert.equal(
			buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')),
			null,
		);
		assert.equal(cargasCine, 0);
		assert.equal(buscarEnArbol(contenido, (n) => n.tagName === 'A' && String(n.href || '').startsWith('/persona/')), null);
		montada.desmontar();
	});
});

test('ficha: si cargarCine falla repinta con la gente de Plex sin dejar el hueco', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: null,
			cine: { titulos: 1, cargada: false },
			cargarCine: async () => {
				throw new Error('sin red');
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		assert.ok(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')));
		await tick();
		await tick();
		assert.equal(
			buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')),
			null,
		);
		assert.match(contenido.textContent, /Dirección: Jane Doe/);
		assert.match(contenido.textContent, /John Roe/);
		montada.desmontar();
	});
});


function fullcastsDePrueba() {
	return [
		{ person: 'nm0000001', name: 'Jane Directora', photo: 'tmdb-jane', role: 'director', order: 0, part: '', extra: false },
		{ person: 'nm0000004', name: 'Actor Uno', photo: 'tmdb-uno', role: 'actor', order: 1, part: 'Personaje A', extra: false },
		{ person: 'tm0000003', name: 'Figurante Uno', photo: '', role: 'actor', order: 2, part: 'Sin acreditar', extra: true },
		{ person: 'tm0000009', name: 'VFX Persona', photo: 'tmdb-vfx', role: 'visual_effects', order: 10000, part: 'Supervisor', extra: false },
		{ person: 'nm0000006', name: 'Montaje Persona', photo: '', role: 'sound_department', order: 10001, part: 'Sonido', extra: false },
	];
}

test('octava: ficha de película pinta Reparto completo por oficios con figurantes plegados', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const personas = personasDeCine();
		personas.set('tm0000003', { id: 'tm0000003', name: 'Figurante Uno', photo: '' });
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: repartoDeCine(),
			personas,
			repartoCompleto: fullcastsDePrueba(),
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		await tick();
		const seccion = buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('ficha-reparto-completo'));
		assert.ok(seccion);
		assert.deepEqual(almacen.argumentosRepartoCompleto, [fila.imdb]);
		assert.match(seccion.textContent, /Reparto completo/);
		assert.match(seccion.textContent, /5/);
		const oficios = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('titulo-oficio')) oficios.push(nodo.dataset.oficio);
			for (const hijo of nodo.children) recorrer(hijo);
		})(seccion);
		assert.deepEqual(oficios, ['director', 'actor', 'visual_effects', 'sound_department']);
		const enlace = buscarEnArbol(seccion, (n) => n.tagName === 'A' && n.href === '/persona/nm0000004');
		assert.ok(enlace);
		assert.match(enlace.textContent, /Actor Uno/);
		assert.match(enlace.textContent, /Personaje A/);
		const retrato = buscarEnArbol(enlace, (n) => n.tagName === 'IMG' && n.src === '/api/biblioteca/img/185/tmdb-uno.jpg');
		assert.ok(retrato);
		assert.equal(retrato.getAttribute('loading'), 'lazy');
		const sinFicha = buscarEnArbol(seccion, (n) => n.classList && n.classList.contains('sin-ficha') && /VFX Persona/.test(n.textContent));
		assert.ok(sinFicha);
		assert.equal(sinFicha.tagName, 'DIV');
		const botonFigurantes = buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && /Figurantes \(1\)/.test(n.textContent));
		assert.ok(botonFigurantes);
		assert.equal(botonFigurantes.getAttribute('aria-expanded'), 'false');
		const rejillaFigurantes = buscarEnArbol(seccion, (n) => n.classList && n.classList.contains('reparto-figurantes'));
		assert.ok(rejillaFigurantes);
		assert.equal(rejillaFigurantes.hidden, true);
		assert.doesNotMatch(rejillaFigurantes.textContent, /Figurante Uno/);
		botonFigurantes.click();
		assert.equal(botonFigurantes.getAttribute('aria-expanded'), 'true');
		assert.equal(rejillaFigurantes.hidden, false);
		const figurante = buscarEnArbol(rejillaFigurantes, (n) => /Figurante Uno/.test(n.textContent) && n.classList && n.classList.contains('sin-ficha'));
		assert.ok(figurante);
		assert.equal(figurante.tagName, 'DIV');
		assert.equal(buscarEnArbol(rejillaFigurantes, (n) => n.tagName === 'A'), null);
		botonFigurantes.click();
		assert.equal(botonFigurantes.getAttribute('aria-expanded'), 'false');
		assert.equal(rejillaFigurantes.hidden, true);
		montada.desmontar();
	});
});

test('octava: Reparto completo muestra hueco fijo y se rellena sin mover el scroll', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		let intentos = 0;
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			personas: personasDeCine(),
			repartoCompleto: () => {
				intentos++;
				if (intentos === 1) {
					return new Promise((resolve) => {
						resolver = resolve;
					});
				}
				const error = new Error('sin red');
				error.tipo = 'red';
				return Promise.reject(error);
			},
		});
		const vista = crearVista();
		vista.scrollTop = 55;
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, vista, contenido);
		assert.ok(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('ficha-reparto-completo')));
		assert.ok(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')));
		assert.equal(vista.scrollTop, 55);
		resolver(fullcastsDePrueba());
		await tick();
		await tick();
		assert.equal(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('ficha-reparto-completo') && n.getAttribute('aria-busy') === 'true'), null);
		assert.match(contenido.textContent, /Jane Directora/);
		assert.equal(vista.scrollTop, 55);
		montada.desmontar();
	});
});

test('octava: Reparto completo con error pinta el aviso y Reintentar vuelve a pedir', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let intentos = 0;
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			personas: personasDeCine(),
			repartoCompleto: () => {
				intentos++;
				if (intentos === 1) {
					const error = new Error('sin red');
					error.tipo = 'red';
					return Promise.reject(error);
				}
				return Promise.resolve(fullcastsDePrueba());
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		await tick();
		const alerta = buscarEnArbol(contenido, (n) => n.getAttribute && n.getAttribute('role') === 'alert' && /El reparto completo necesita conexión con el NAS/.test(n.textContent));
		assert.ok(alerta);
		const boton = buscarEnArbol(alerta, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar');
		assert.ok(boton);
		boton.click();
		await tick();
		await tick();
		assert.equal(intentos, 2);
		assert.match(contenido.textContent, /Jane Directora/);
		assert.equal(buscarEnArbol(contenido, (n) => n.getAttribute && n.getAttribute('role') === 'alert' && /El reparto completo necesita/.test(n.textContent)), null);
		montada.desmontar();
	});
});

test('octava: reparto enlazado de la ficha muestra retrato de la persona', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const personas = personasDeCine();
		personas.set('nm0000003', { id: 'nm0000003', name: 'Actor Dos', photo: 'tmdb-dos' });
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: repartoDeCine(),
			personas,
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		const celda = buscarEnArbol(contenido, (n) => n.tagName === 'A' && n.href === '/persona/nm0000003');
		assert.ok(celda);
		const img = buscarEnArbol(celda, (n) => n.tagName === 'IMG');
		assert.ok(img);
		assert.equal(img.src, '/api/biblioteca/img/185/tmdb-dos.jpg');
		const celdaSinFoto = buscarEnArbol(contenido, (n) => n.tagName === 'A' && n.href === '/persona/nm0000004');
		assert.ok(celdaSinFoto);
		assert.ok(buscarEnArbol(celdaSinFoto, (n) => n.classList && n.classList.contains('retrato-iniciales')));
		montada.desmontar();
	});
});


function fullcastsLargos(nombreActor1 = 'Actor 1') {
	const filas = [];
	for (let i = 1; i <= 49; i++) {
		filas.push({
			person: `nm7${String(i).padStart(3, '0')}`,
			name: i === 1 ? nombreActor1 : `Actor ${i}`,
			photo: '',
			role: 'actor',
			order: i,
			part: `Papel ${i}`,
			extra: false,
		});
	}
	filas.push({
		person: 'tmfig1',
		name: 'Figurante Uno',
		photo: '',
		role: 'actor',
		order: 100,
		part: 'Sin acreditar',
		extra: true,
	});
	return filas;
}

function contarClase(nodo, clase) {
	let total = nodo.classList && nodo.classList.contains(clase) ? 1 : 0;
	for (const hijo of nodo.children) total += contarClase(hijo, clase);
	return total;
}

test('interfaz 8: Reintentar el reparto completo mantiene spinner y foco hasta resolver', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let intentos = 0;
		let resolver;
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			personas: personasDeCine(),
			repartoCompleto: () => {
				intentos++;
				if (intentos === 1) {
					const error = new Error('sin red');
					error.tipo = 'red';
					return Promise.reject(error);
				}
				return new Promise((resolve) => {
					resolver = resolve;
				});
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		await tick();
		const alerta = buscarEnArbol(
			contenido,
			(n) => n.getAttribute && n.getAttribute('role') === 'alert' && /El reparto completo necesita conexión con el NAS/.test(n.textContent),
		);
		assert.ok(alerta);
		const boton = buscarEnArbol(alerta, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar');
		assert.ok(boton);
		boton.focus();
		assert.equal(documento.activeElement, boton);
		boton.click();
		assert.equal(intentos, 2);
		assert.equal(boton.disabled, true);
		assert.match(boton.textContent, /Reintentando…/);
		assert.ok(buscarEnArbol(boton, (n) => n.classList && n.classList.contains('btn-spinner')));
		assert.equal(documento.activeElement, boton);
		assert.ok(contenido.contains(boton));
		assert.equal(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')), null);
		resolver(fullcastsDePrueba());
		await tick();
		await tick();
		assert.match(contenido.textContent, /Jane Directora/);
		assert.equal(
			buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Reintentando/.test(n.textContent)),
			null,
		);
		montada.desmontar();
	});
});

test('interfaz 8: un cambio de cine conserva el reparto completo y solo lo repinta si cambian las filas', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const pendientes = [];
		let llamadas = 0;
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			personas: personasDeCine(),
			repartoCompleto: () => {
				llamadas++;
				if (llamadas === 1) return Promise.resolve(fullcastsLargos());
				return new Promise((resolve) => {
					pendientes.push(resolve);
				});
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		await tick();
		const seccion = buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('ficha-reparto-completo'));
		assert.ok(seccion);
		const ver = buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && n.textContent === 'Ver los 49');
		assert.ok(ver);
		ver.click();
		assert.equal(buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && n.textContent === 'Ver los 49'), null);
		const figurantes = buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && /Figurantes \(1\)/.test(n.textContent));
		assert.ok(figurantes);
		figurantes.click();
		assert.equal(figurantes.getAttribute('aria-expanded'), 'true');
		const rejillaFigurantes = buscarEnArbol(seccion, (n) => n.classList && n.classList.contains('reparto-figurantes'));
		assert.equal(rejillaFigurantes.hidden, false);
		const celdaAntes = buscarEnArbol(seccion, (n) => n.classList && n.classList.contains('reparto-item'));
		assert.ok(celdaAntes);
		assert.equal(contarClase(seccion, 'reparto-item'), 50);

		almacen.emitirCambio({ cine: true });
		assert.equal(llamadas, 2);
		assert.equal(buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('reparto-carga')), null);
		assert.ok(contenido.contains(seccion));
		assert.equal(seccion.contains(celdaAntes), true);
		assert.equal(contarClase(seccion, 'reparto-item'), 50);
		assert.equal(figurantes.getAttribute('aria-expanded'), 'true');
		assert.equal(rejillaFigurantes.hidden, false);
		assert.equal(buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && n.textContent === 'Ver los 49'), null);

		pendientes[0](fullcastsLargos());
		await tick();
		await tick();
		assert.equal(seccion.contains(celdaAntes), true);
		assert.equal(contarClase(seccion, 'reparto-item'), 50);
		assert.equal(figurantes.getAttribute('aria-expanded'), 'true');
		assert.equal(buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && /Figurantes \(1\)/.test(n.textContent)), figurantes);

		almacen.emitirCambio({ cine: true });
		assert.equal(llamadas, 3);
		assert.equal(seccion.contains(celdaAntes), true);
		pendientes[1](fullcastsLargos('Actor 1 bis'));
		await tick();
		await tick();
		assert.equal(seccion.contains(celdaAntes), false);
		assert.match(seccion.textContent, /Actor 1 bis/);
		const nuevaFigurantes = buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && /Figurantes \(1\)/.test(n.textContent));
		assert.ok(nuevaFigurantes);
		assert.equal(nuevaFigurantes.getAttribute('aria-expanded'), 'false');
		assert.ok(buscarEnArbol(seccion, (n) => n.tagName === 'BUTTON' && n.textContent === 'Ver los 49'));
		montada.desmontar();
	});
});

test('interfaz 8: las celdas del reparto completo envuelven el enlace en un listitem', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
			reparto: repartoDeCine(),
			personas: personasDeCine(),
			repartoCompleto: fullcastsDePrueba(),
		});
		const contenido = new NodoFalso('div');
		const montada = montar(almacen, crearVista(), contenido);
		await tick();
		await tick();
		const seccion = buscarEnArbol(contenido, (n) => n.classList && n.classList.contains('ficha-reparto-completo'));
		const enlace = buscarEnArbol(seccion, (n) => n.tagName === 'A' && n.href === '/persona/nm0000004');
		assert.ok(enlace);
		assert.equal(enlace.getAttribute('role'), null);
		const item = enlace.parentNode;
		assert.equal(item.tagName, 'DIV');
		assert.equal(item.getAttribute('role'), 'listitem');
		const sinFicha = buscarEnArbol(seccion, (n) => n.classList && n.classList.contains('sin-ficha') && /VFX Persona/.test(n.textContent));
		assert.ok(sinFicha);
		assert.equal(sinFicha.getAttribute('role'), null);
		assert.equal(sinFicha.parentNode.tagName, 'DIV');
		assert.equal(sinFicha.parentNode.getAttribute('role'), 'listitem');
		montada.desmontar();
	});
});

test('ficha: repintar el hueco del mismo elemento conserva el panel de compresión, la sonda y el modal', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = filaPelicula();
		const almacen = crearAlmacenFalso({
			filas: [fila],
			detalles: [[fila.id, detallePelicula()]],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const api = apiConSonda(
			{ item_id: fila.id, media_id: 'media-8', saving_bytes: 10, saving_ratio: 0.1, encode_seconds: 60, score: 1 },
			async () => ({ id: 'sonda-8', state: 'queued', created_at: '2026-12-17T09:00:00Z' }),
			async () => ({
				id: 'sonda-8',
				state: 'done',
				finished_at: '2026-12-17T10:00:00Z',
				result: { crf: 22, vmaf: 95.1, ahorro: 0.38 },
			}),
		);
		const montada = montar(almacen, vista, contenido, { api });
		await tick();
		const panelAntes = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('ficha-aporte-compresion'));
		assert.ok(panelAntes);
		const botonSonda = buscarEnArbol(panelAntes, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
		assert.ok(botonSonda);
		botonSonda.click();
		await tick();
		await tick();
		await tick();
		const botonRecomprimir = buscarEnArbol(panelAntes, (n) => n.tagName === 'BUTTON' && n.textContent === 'Recomprimir');
		assert.ok(botonRecomprimir);
		botonRecomprimir.click();
		assert.ok(buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal')));
		assert.match(contenido.textContent, /Sonda 17-12 · CRF 22 · VMAF 95,1 · ahorro medido 38 %/);
		almacen.emitirCambio({ ids: new Set([fila.id]) });
		await tick();
		const panelDespues = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('ficha-aporte-compresion'));
		assert.equal(panelDespues, panelAntes);
		assert.ok(buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal')));
		assert.match(contenido.textContent, /Sonda 17-12 · CRF 22 · VMAF 95,1 · ahorro medido 38 %/);
		const botonSondaDespues = buscarEnArbol(panelDespues, (n) => n.tagName === 'BUTTON' && n.textContent === 'Sonda');
		assert.equal(botonSondaDespues, botonSonda);
		montada.desmontar();
	});
});
