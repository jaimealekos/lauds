import test from 'node:test';
import assert from 'node:assert/strict';
import { montarPersona } from '../js/vistas/persona.js';
import { analizarRuta, rutaPersona } from '../js/rutas.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['vigilia'] });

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

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function filaPelicula(id, title, extra = {}) {
	return {
		id,
		kind: 'movie',
		title,
		year: 1999,
		img: `img-${id}`,
		color: '#223344',
		lib: 'plex:library:1',
		...extra,
	};
}

function personaFila(extra = {}) {
	return {
		id: 'nm0000001',
		name: 'Pedro Almodóvar',
		birth: 1949,
		death: 0,
		professions: ['director', 'writer'],
		credits: 7,
		owned: 2,
		...extra,
	};
}

function credito(extra = {}) {
	return {
		person: 'nm0000001',
		title: 'tt0000001',
		role: 'director',
		order: 0,
		part: '',
		type: 'movie',
		name: 'Todo sobre mi madre',
		original: 'All About My Mother',
		year: 1999,
		runtime: 101,
		rating: 7.6,
		votes: 100000,
		...extra,
	};
}

function crearAlmacen(opciones = {}) {
	const personas = new Map();
	if (opciones.persona) personas.set(opciones.persona.id, opciones.persona);
	const filas = new Map((opciones.filas || []).map((fila) => [fila.id, fila]));
	const imdb = new Map(Object.entries(opciones.imdb || {}));
	const suscriptores = new Set();
	const llamadas = [];
	let filmografia = opciones.filmografia;
	const almacen = {
		estado: { red: 'conectado', version: 'v1', error: '' },
		persona: (id) => personas.get(id) || null,
		filmografia: (id) => {
			llamadas.push(id);
			if (typeof filmografia === 'function') return filmografia(id, almacen);
			return Promise.resolve(filmografia || []);
		},
		elementosPorImdb: (tt) => imdb.get(tt) || [],
		elemento: (id) => filas.get(id) || null,
		miniatura: (fila, ancho) => (fila.img ? `/api/biblioteca/img/${ancho}/${fila.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		ponerPersona(persona) {
			personas.set(persona.id, persona);
		},
		llamadas,
		emitir(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
	return almacen;
}

function filasCredito(contenido) {
	const filas = [];
	(function recorrer(nodo) {
		if (nodo.classList && nodo.classList.contains('fila-credito')) filas.push(nodo);
		for (const hijo of nodo.children) recorrer(hijo);
	})(contenido);
	return filas;
}

function bloques(contenido) {
	const lista = [];
	(function recorrer(nodo) {
		if (nodo.classList && nodo.classList.contains('persona-bloque') && !nodo.classList.contains('persona-bloque-carga')) {
			lista.push(nodo);
		}
		for (const hijo of nodo.children) recorrer(hijo);
	})(contenido);
	return lista;
}

function creditosBase() {
	return [
		credito({ title: 'tt0000001', name: 'Todo sobre mi madre', year: 1999 }),
		credito({ title: 'tt0000002', name: 'Hable con ella', original: 'Talk to Her', year: 2002 }),
		credito({ title: 'tt0000003', name: 'La flor de mi secreto', year: 1995 }),
		credito({ title: 'tt0000004', name: 'La ley del deseo', year: 1987 }),
		credito({ title: 'tt0000005', name: 'Corto de prueba', year: 2000, type: 'short' }),
		credito({ title: 'tt0000001', name: 'Todo sobre mi madre', role: 'writer', order: 1, year: 1999 }),
		credito({ title: 'tt0000003', name: 'La flor de mi secreto', role: 'writer', order: 2, year: 1995 }),
	];
}

test('criterio 11: persona pinta bloques por oficio, verdes y grises, y filtra sin red', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			persona: personaFila(),
			filas: [
				filaPelicula('plex:movie:1', 'Todo sobre mi madre'),
				filaPelicula('plex:movie:2', 'Hable con ella'),
			],
			imdb: {
				tt0000001: ['plex:movie:1'],
				tt0000002: ['plex:movie:2'],
			},
			filmografia: creditosBase(),
		});
		const ruta = analizarRuta('/persona/nm0000001', '');
		assert.deepEqual(ruta, { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' });
		const llamadasNav = [];
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		let montada = null;
		montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta,
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: (url, opciones) => {
				llamadasNav.push({ url, opciones });
				const [rutaBase, consulta] = String(url).split('?');
				montada.actualizarRuta(analizarRuta(rutaBase, consulta ? `?${consulta}` : ''));
			},
			dpr: 1,
		});
		await tick();
		await tick();
		let pintadas = 0;
		const pintarOriginal = montada.pintar.bind(montada);
		montada.pintar = (...args) => {
			pintadas++;
			return pintarOriginal(...args);
		};
		const titulosBloques = bloques(contenido).map((bloque) => bloque.children[0].children[0].textContent);
		assert.deepEqual(titulosBloques.slice(0, 2), ['Dirección', 'Guion']);
		assert.match(contenido.textContent, /Pedro Almodóvar/);
		assert.match(contenido.textContent, /1949–/);
		assert.match(contenido.textContent, /Dirección, guion/);
		assert.match(contenido.textContent, /2 en tu biblioteca de 5/);

		const filas = filasCredito(contenido);
		const verdes = filas.filter((fila) => fila.href.startsWith('/elemento/'));
		const grises = filas.filter((fila) => fila.href.startsWith('/titulo/'));
		assert.equal(verdes.length, 3);
		assert.equal(grises.length, 3);
		assert.equal(filas.some((fila) => fila.href === '/titulo/tt0000005'), false);
		const verde = filas.find((fila) => fila.href === '/elemento/plex:movie:1');
		assert.ok(verde);
		assert.match(verde._campos.portada._img.src, /\/img\/240\/img-plex:movie:1\.jpg/);
		assert.equal(verde._campos.placaGris.hidden, true);
		const gris = filas.find((fila) => fila.href === '/titulo/tt0000004');
		assert.ok(gris);
		assert.equal(gris._campos.portada.hidden, true);
		assert.equal(gris._campos.placaGris.hidden, false);

		const faltan = buscarEnArbol(contenido, (nodo) => nodo.dataset && nodo.dataset.filtro === 'ver:faltan');
		assert.ok(faltan);
		faltan.click();
		assert.equal(pintadas, 1);
		assert.equal(llamadasNav.at(-1).url, '/persona/nm0000001?ver=faltan&tipo=cine');
		assert.equal(llamadasNav.at(-1).opciones.reemplazar, true);
		assert.equal(analizarRuta('/persona/nm0000001', '?ver=faltan&tipo=cine').ver, 'faltan');
		assert.equal(filasCredito(contenido).length, 3);
		assert.ok(filasCredito(contenido).every((fila) => fila.href.startsWith('/titulo/')));

		const todoTipo = buscarEnArbol(contenido, (nodo) => nodo.dataset && nodo.dataset.filtro === 'tipo:todo');
		todoTipo.click();
		assert.equal(pintadas, 2);
		assert.equal(llamadasNav.at(-1).url, '/persona/nm0000001?ver=faltan&tipo=todo');
		const filasTodo = filasCredito(contenido);
		assert.equal(filasTodo.length, 4);
		const corto = filasTodo.find((fila) => fila.href === '/titulo/tt0000005');
		assert.ok(corto);
		assert.equal(corto._campos.tipo.textContent, 'corto');
		assert.equal(rutaPersona('nm0000001', { ver: 'faltan', tipo: 'todo' }), '/persona/nm0000001?ver=faltan&tipo=todo');
		montada.desmontar();
	});
});

test('criterio 12: persona fuera de people muestra hueco fijo y se rellena al resolverse', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		const promesa = new Promise((resolve) => {
			resolver = resolve;
		});
		const almacen = crearAlmacen({
			persona: null,
			filas: [filaPelicula('plex:movie:1', 'Todo sobre mi madre')],
			imdb: { tt0000001: ['plex:movie:1'] },
			filmografia: () => promesa,
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const hueco = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-cab-carga'));
		assert.ok(hueco);
		assert.equal(hueco.style.height, '204px');
		const vacias = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('credito-vacio')) vacias.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(vacias.length, 8);
		assert.equal(vacias[0].style.height, '48px');
		const filtro = buscarEnArbol(contenido, (nodo) => nodo.dataset && nodo.dataset.filtro === 'ver:todo');
		assert.equal(filtro.disabled, true);

		almacen.ponerPersona(personaFila());
		resolver(creditosBase());
		await tick();
		await tick();
		assert.match(contenido.textContent, /Pedro Almodóvar/);
		assert.ok(buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('fila-credito')));
		assert.equal(buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-cab-carga')), null);
		montada.desmontar();
	});
});

test('criterio 12: error de red muestra el mensaje y Reintentar vuelve a pedir', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let intentos = 0;
		const almacen = crearAlmacen({
			persona: null,
			filas: [filaPelicula('plex:movie:1', 'Todo sobre mi madre')],
			imdb: { tt0000001: ['plex:movie:1'] },
			filmografia: async () => {
				intentos++;
				if (intentos === 1) {
					const error = new Error('sin red');
					error.tipo = 'red';
					throw error;
				}
				almacen.ponerPersona(personaFila());
				return creditosBase();
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		assert.match(contenido.textContent, /Sin conexión con el NAS: esta persona no está en la copia local/);
		const boton = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === 'Reintentar');
		assert.ok(boton);
		boton.click();
		await tick();
		await tick();
		assert.equal(intentos, 2);
		assert.match(contenido.textContent, /Pedro Almodóvar/);
		assert.doesNotMatch(contenido.textContent, /Sin conexión con el NAS: esta persona/);
		montada.desmontar();
	});
});

test('persona: conserva el foco en una fila gris tras repintar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			persona: personaFila(),
			filas: [],
			imdb: {},
			filmografia: [credito({ title: 'tt0000001', name: 'Todo sobre mi madre', year: 1999 })],
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const fila = filasCredito(contenido)[0];
		assert.equal(fila.href, '/titulo/tt0000001');
		fila.focus();
		assert.equal(documento.activeElement, fila);
		almacen.emitir({ ids: new Set(['plex:movie:1']) });
		const enfocada = documento.activeElement;
		assert.notEqual(enfocada, fila);
		assert.equal(enfocada.href, '/titulo/tt0000001');
		assert.equal(enfocada.dataset.foco, 'director|tt0000001');
		montada.desmontar();
	});
});


test('octava: cabecera de persona con photo pinta el retrato y si falla vuelve a iniciales', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			persona: personaFila({ photo: 'tmdb-pedro' }),
			filas: [],
			imdb: {},
			filmografia: [credito()],
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const retrato = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-retrato'));
		assert.ok(retrato);
		const img = buscarEnArbol(retrato, (nodo) => nodo.tagName === 'IMG');
		assert.ok(img);
		assert.equal(img.src, '/api/biblioteca/img/185/tmdb-pedro.jpg');
		assert.equal(img.getAttribute('loading'), 'eager');
		assert.equal(img.getAttribute('fetchpriority'), 'high');
		assert.equal(buscarEnArbol(retrato, (nodo) => nodo.classList && nodo.classList.contains('retrato-iniciales')), null);
		img.dispatch('error', {});
		assert.equal(buscarEnArbol(retrato, (nodo) => nodo.tagName === 'IMG'), null);
		const iniciales = buscarEnArbol(retrato, (nodo) => nodo.classList && nodo.classList.contains('retrato-iniciales'));
		assert.ok(iniciales);
		assert.equal(iniciales.textContent, 'PA');
		montada.desmontar();
	});
});

test('octava: persona sin owned ni photo pinta iniciales en placa gris', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			persona: personaFila({ owned: 0, credits: 0, photo: '' }),
			filas: [],
			imdb: {},
			filmografia: [],
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'cine' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const retrato = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-retrato'));
		assert.ok(retrato);
		assert.ok(retrato.classList.contains('falta'));
		assert.equal(buscarEnArbol(retrato, (nodo) => nodo.tagName === 'IMG'), null);
		montada.desmontar();
	});
});

test('octava: la filmografía pinta Efectos visuales y Sonido al final', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const creditos = [
			credito({ role: 'director', title: 'tt0000001', name: 'Una', year: 2000 }),
			credito({ role: 'sound_department', title: 'tt0000002', name: 'Dos', year: 2001 }),
			credito({ role: 'visual_effects', title: 'tt0000003', name: 'Tres', year: 2002 }),
		];
		const almacen = crearAlmacen({
			persona: personaFila(),
			filas: [],
			imdb: {},
			filmografia: creditos,
		});
		const contenido = new NodoFalso('div');
		const montada = montarPersona({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'todo' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const titulos = bloques(contenido).map((bloque) => bloque.children[0].children[0].textContent);
		assert.deepEqual(titulos, ['Dirección', 'Efectos visuales', 'Sonido']);
		montada.desmontar();
	});
});


test('interfaz 8: las filas de crédito envuelven el enlace en un listitem', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const comprobar = (contenido) => {
			const filas = filasCredito(contenido);
			assert.ok(filas.length > 0);
			for (const fila of filas) {
				assert.equal(fila.getAttribute('role'), null);
				const item = fila.parentNode;
				assert.ok(item);
				assert.equal(item.tagName, 'DIV');
				assert.equal(item.getAttribute('role'), 'listitem');
				assert.ok(item.parentNode.classList.contains('persona-filas'));
			}
		};
		const montar = (almacen) => {
			const contenido = new NodoFalso('div');
			const vista = montarPersona({
				ctx: ctxEspanol,
				almacen,
				ruta: { nombre: 'persona', id: 'nm0000001', ver: 'todo', tipo: 'todo' },
				vistaEl: crearVista(),
				contenidoEl: contenido,
				armazon: null,
				navegar: () => {},
				dpr: 1,
			});
			return { contenido, vista };
		};

		let montada = montar(crearAlmacen({
			persona: personaFila(),
			filas: [],
			imdb: {},
			filmografia: creditosBase(),
		}));
		await tick();
		await tick();
		comprobar(montada.contenido);
		montada.vista.desmontar();

		const muchos = Array.from({ length: 201 }, (_, i) => credito({
			title: `tt${String(i + 1).padStart(7, '0')}`,
			name: `Título ${i + 1}`,
			year: 2000 + (i % 20),
			role: 'director',
			order: i,
		}));
		montada = montar(crearAlmacen({
			persona: personaFila(),
			filas: [],
			imdb: {},
			filmografia: muchos,
		}));
		await tick();
		await tick();
		comprobar(montada.contenido);
		const virtual = buscarEnArbol(montada.contenido, (nodo) => nodo.classList && nodo.classList.contains('creditos-virtual'));
		assert.ok(virtual);
		assert.ok(virtual.children.length > 0);
		for (const item of virtual.children) assert.equal(item.getAttribute('role'), 'listitem');
		montada.vista.desmontar();
	});
});
