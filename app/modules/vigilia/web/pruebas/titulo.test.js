import test from 'node:test';
import assert from 'node:assert/strict';
import { montarTitulo } from '../js/vistas/titulo.js';
import { analizarRuta } from '../js/rutas.js';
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

function personasCard() {
	return [
		{
			person: {
				id: 'nm0000001',
				name: 'Pedro Almodóvar',
				birth: 1949,
				death: 0,
				professions: ['director'],
				credit_count: 12,
			},
			role: 'director',
			order: 0,
			part: '',
		},
		{
			person: {
				id: 'nm0000002',
				name: 'Carmen Maura',
				birth: 1945,
				death: 0,
				professions: ['actress'],
				credit_count: 40,
			},
			role: 'actor',
			order: 0,
			part: 'Pepa',
		},
		{
			person: {
				id: 'nm0000003',
				name: 'José Luis Alcaine',
				birth: 1938,
				death: 0,
				professions: ['cinematographer'],
				credit_count: 30,
			},
			role: 'cinematographer',
			order: 0,
			part: '',
		},
	];
}

function crearAlmacen(opciones = {}) {
	const suscriptores = new Set();
	const almacen = {
		estado: { red: 'conectado', version: 'v1', error: '' },
		elementosPorImdb: (tt) => (opciones.idsPorImdb && opciones.idsPorImdb[tt]) || [],
		tituloConocido: (tt) => (typeof opciones.conocido === 'function' ? opciones.conocido(tt) : opciones.conocido) || null,
		fichaTitulo: (tt) => (typeof opciones.fichaTitulo === 'function'
			? opciones.fichaTitulo(tt)
			: Promise.resolve(opciones.fichaTitulo)),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		emitir(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
	return almacen;
}

test('criterio 13: /titulo/{tt} de un título de la biblioteca redirige con replaceState al elemento', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			idsPorImdb: { tt0000001: ['plex:movie:1'] },
		});
		const llamadas = [];
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: analizarRuta('/titulo/tt0000001'),
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: (url, opciones) => llamadas.push({ url, opciones }),
			dpr: 1,
		});
		assert.deepEqual(llamadas, [{ url: '/elemento/plex:movie:1', opciones: { reemplazar: true } }]);
		assert.deepEqual(contenido.children, []);
		montada.desmontar();
	});
});

test('criterio 13: /titulo/{tt} que no está pinta la ficha gris con reparto enlazado', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			idsPorImdb: { tt0000009: [] },
			conocido: {
				title: 'tt0000009',
				type: 'movie',
				name: 'Mujeres al borde de un ataque de nervios',
				original: 'Women on the Verge of a Nervous Breakdown',
				year: 1988,
				runtime: 88,
				rating: 7.8,
				votes: 12000,
			},
			fichaTitulo: {
				title: {
					id: 'tt0000009',
					type: 'movie',
					name: 'Mujeres al borde de un ataque de nervios',
					original: 'Women on the Verge of a Nervous Breakdown',
					year: 1988,
					runtime: 88,
					genres: ['Comedia', 'Drama'],
					rating: 7.8,
					votes: 12000,
				},
				credits: personasCard(),
			},
		});
		const llamadas = [];
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: analizarRuta('/titulo/tt0000009'),
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: (url, opciones) => llamadas.push({ url, opciones }),
			dpr: 1,
		});
		await tick();
		await tick();
		assert.deepEqual(llamadas, []);
		const texto = contenido.textContent;
		assert.match(texto, /Mujeres al borde de un ataque de nervios/);
		assert.match(texto, /PELÍCULA/);
		assert.match(texto, /Título original: Women on the Verge/);
		assert.match(texto, /1988/);
		assert.match(texto, /1 h 28 min/);
		assert.match(texto, /Comedia, Drama/);
		assert.match(texto, /7,8/);
		assert.match(texto, /12\.000 votos/);
		assert.match(texto, /No está en tu biblioteca/);
		assert.match(texto, /Reparto y equipo/);
		const imdb = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && String(nodo.href || '').includes('imdb.com'));
		assert.ok(imdb);
		assert.equal(imdb.href, 'https://www.imdb.com/title/tt0000009/');
		assert.equal(imdb.target, '_blank');
		assert.equal(imdb.rel, 'noopener');
		assert.equal(imdb.getAttribute('aria-label'), 'Ver en IMDb (se abre en otra pestaña)');
		const enlaces = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && String(nodo.href || '').startsWith('/persona/')) enlaces.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.deepEqual(enlaces.map((enlace) => enlace.href), [
			'/persona/nm0000001',
			'/persona/nm0000002',
			'/persona/nm0000003',
		]);
		assert.ok(enlaces.some((enlace) => enlace.textContent.includes('Pedro Almodóvar')));
		assert.ok(enlaces.some((enlace) => enlace.textContent.includes('Carmen Maura')));
		montada.desmontar();
	});
});

test('ficha gris: sin título conocido pinta hueco fijo y lo rellena al llegar el fetch', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		const promesa = new Promise((resolve) => {
			resolver = resolve;
		});
		const almacen = crearAlmacen({
			idsPorImdb: {},
			conocido: null,
			fichaTitulo: () => promesa,
		});
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: analizarRuta('/titulo/tt0000009'),
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.ok(buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('titulo-placa-carga')));
		const panel = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('reparto-carga'));
		assert.ok(panel);
		assert.equal(panel.style.height, '134px');
		resolver({
			title: {
				id: 'tt0000009',
				type: 'short',
				name: 'Corto gris',
				original: '',
				year: 2001,
				runtime: 15,
				genres: ['Drama'],
				rating: 6.5,
				votes: 500,
			},
			credits: personasCard(),
		});
		await tick();
		await tick();
		assert.match(contenido.textContent, /Corto gris/);
		assert.match(contenido.textContent, /CORTO/);
		assert.match(contenido.textContent, /15 min/);
		assert.match(contenido.textContent, /500 votos/);
		assert.ok(buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && nodo.href === '/persona/nm0000001'));
		assert.equal(buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('reparto-carga')), null);
		montada.desmontar();
	});
});

test('ficha gris: codifica el id en la URL de IMDb', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = crearAlmacen({
			idsPorImdb: {},
			fichaTitulo: {
				title: { id: 'tt 0001/x', type: 'movie', name: 'Raro', year: 2000 },
				credits: [],
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'titulo', id: 'tt 0001/x' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const imdb = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && String(nodo.href || '').includes('imdb.com'));
		assert.ok(imdb);
		assert.equal(imdb.href, 'https://www.imdb.com/title/tt%200001%2Fx/');
		montada.desmontar();
	});
});

test('ficha gris: conserva desplegado «Ver los N» al repintar por un evento de cine', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const creditos = Array.from({ length: 14 }, (_, i) => ({
			person: { id: `nm${String(i).padStart(7, '0')}`, name: `Actor ${i}` },
			role: 'actor',
			order: i,
			part: `Papel ${i}`,
		}));
		const almacen = crearAlmacen({
			idsPorImdb: {},
			fichaTitulo: {
				title: { id: 'tt0000010', type: 'movie', name: 'Reparto largo', year: 2000 },
				credits: creditos,
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: analizarRuta('/titulo/tt0000010'),
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const contarItems = () => {
			let total = 0;
			(function recorrer(nodo) {
				if (nodo.classList && nodo.classList.contains('reparto-item')) total++;
				for (const hijo of nodo.children) recorrer(hijo);
			})(contenido);
			return total;
		};
		assert.equal(contarItems(), 12);
		const boton = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === 'Ver los 14');
		assert.ok(boton);
		boton.click();
		assert.equal(contarItems(), 14);
		assert.equal(buscarEnArbol(contenido, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === 'Ver los 14'), null);
		almacen.emitir({ cine: true });
		assert.equal(contarItems(), 14);
		assert.equal(buscarEnArbol(contenido, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === 'Ver los 14'), null);
		montada.desmontar();
	});
});


test('octava: ficha gris pinta retratos del reparto y oficios nuevos al final', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const creditos = personasCard().map((credito) => (
			credito.person.id === 'nm0000001'
				? { ...credito, person: { ...credito.person, photo: 'tmdb-pedro' } }
				: credito
		));
		creditos.push(
			{
				person: { id: 'tm0000010', name: 'VFX', photo: '' },
				role: 'visual_effects',
				order: 10000,
				part: 'Supervisor',
			},
			{
				person: { id: 'tm0000011', name: 'Sonido', photo: 'tmdb-sonido' },
				role: 'sound_department',
				order: 10001,
				part: 'Sonido',
			},
		);
		const almacen = crearAlmacen({
			idsPorImdb: {},
			fichaTitulo: {
				title: { id: 'tt0000012', type: 'movie', name: 'Peli', year: 2000 },
				credits: creditos,
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montarTitulo({
			ctx: ctxEspanol,
			almacen,
			ruta: analizarRuta('/titulo/tt0000012'),
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		await tick();
		await tick();
		const oficios = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('titulo-oficio')) oficios.push(nodo.dataset.oficio);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.deepEqual(oficios, ['director', 'actor', 'cinematographer', 'visual_effects', 'sound_department']);
		const enlace = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && nodo.href === '/persona/nm0000001');
		assert.ok(enlace);
		const img = buscarEnArbol(enlace, (nodo) => nodo.tagName === 'IMG');
		assert.ok(img);
		assert.equal(img.src, '/api/biblioteca/img/185/tmdb-pedro.jpg');
		const sinFoto = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && nodo.href === '/persona/tm0000010');
		assert.ok(sinFoto);
		assert.ok(buscarEnArbol(sinFoto, (nodo) => nodo.classList && nodo.classList.contains('retrato-iniciales')));
		montada.desmontar();
	});
});
