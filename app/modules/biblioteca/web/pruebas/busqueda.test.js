import test from 'node:test';
import assert from 'node:assert/strict';
import { montarBusqueda } from '../js/vistas/busqueda.js';
import { colorPlaca } from '../js/portada.js';
import {
	NodoFalso,
	buscarEnArbol,
	conEntornoFalso,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['biblioteca'] });

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function crearAlmacen(resultado) {
	const suscriptores = new Set();
	const almacen = {
		estado: { red: 'conectado', version: 'v1', error: '' },
		buscar(texto) {
			almacen.llamadasBuscar.push(texto);
			return typeof resultado === 'function' ? resultado(texto) : resultado;
		},
		llamadasBuscar: [],
		elemento: (id) => (almacen.filas && almacen.filas[id]) || null,
		miniatura: (fila, ancho) => (fila.img ? `/api/biblioteca/img/${ancho}/${fila.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		alEstado() {
			return () => {};
		},
		emitirCambio(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
	return almacen;
}

function fila(id, kind, title, extra = {}) {
	return {
		id,
		kind,
		title,
		sort: title.toLowerCase(),
		parent: '',
		index: null,
		year: null,
		added: null,
		size: 0,
		dur: null,
		vcodec: '',
		height: null,
		img: '',
		color: '',
		nchild: 0,
		nleaf: 0,
		lib: 'plex:library:1',
		...extra,
	};
}

test('búsqueda: grupos en orden fijo, hasta 8 filas y «Ver todos» despliega lista virtualizada', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const peliculas = [];
		for (let i = 1; i <= 20; i++) peliculas.push(fila(`plex:movie:${i}`, 'movie', `Película ${i}`, { year: 2000 + i, height: 1080 }));
		const serie = fila('plex:show:1', 'show', 'Serie X', { year: 2008 });
		const episodio = fila('plex:episode:1', 'episode', 'Piloto', {
			parent: 'plex:season:1',
			index: 5,
			height: 1080,
		});
		const resultado = {
			total: 22,
			grupos: [
				{ tipo: 'movie', filas: peliculas },
				{ tipo: 'episode', filas: [episodio] },
				{ tipo: 'show', filas: [serie] },
			],
		};
		const almacen = crearAlmacen(resultado);
		almacen.filas = {
			'plex:season:1': fila('plex:season:1', 'season', 'Temporada 2', {
				parent: 'plex:show:1',
				index: 2,
			}),
			'plex:show:1': serie,
		};
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'piloto' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.match(contenido.textContent, /Resultados para “piloto”/);
		const titulosGrupo = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'H2') titulosGrupo.push(nodo.textContent);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.deepEqual(titulosGrupo.slice(0, 3), ['Películas', 'Series', 'Episodios']);
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('fila-res')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		const dePeliculas = filas.filter((nodo) => nodo.href.includes('plex:movie:'));
		assert.equal(dePeliculas.length, 8);
		const contextoEpisodio = filas.find((nodo) => nodo.href.includes('plex:episode:1'));
		assert.match(contextoEpisodio.textContent, /Episodio · Serie X · T2 E05/);

		const verTodos = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'BUTTON' && nodo.textContent === 'Ver todos') verTodos.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(verTodos.length, 1);
		verTodos[0].click();
		const expandidas = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('fila-res') && nodo.href.includes('plex:movie:')) expandidas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.ok(expandidas.length <= 16);
		assert.ok(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('grupo-lista')));
		montada.desmontar();
	});
});

test('búsqueda: resalta las coincidencias ignorando tildes y mayúsculas', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen({
			total: 1,
			grupos: [{
				tipo: 'movie',
				filas: [fila('plex:movie:1', 'movie', 'El árbol', { year: 1999, height: 1080 })],
			}],
		});
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'arbol' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const coincide = buscarEnArbol(contenido, (n) => n.className === 'coincide');
		assert.ok(coincide);
		assert.equal(coincide.textContent, 'árbol');
		assert.match(contenido.textContent, /Película · 1999 · 1080p/);
		montada.desmontar();
	});
});

test('búsqueda: sin resultados muestra el mensaje y se repite al cambiar el almacén conservando el texto', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const q = new NodoFalso('input');
		q.id = 'q';
		q.value = 'xyz';
		q.selectionStart = 1;
		q.selectionEnd = 2;
		documento.registrar('q', q);
		q.focus();
		let resultado = { total: 0, grupos: [] };
		const almacen = crearAlmacen(() => resultado);
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'xyz' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.match(contenido.textContent, /Nada para “xyz”/);
		assert.match(contenido.textContent, /Busca por título, persona o nombre de fichero/);
		resultado = {
			total: 1,
			grupos: [{ tipo: 'movie', filas: [fila('plex:movie:9', 'movie', 'xyz total')] }],
		};
		almacen.emitirCambio({ bibliotecas: new Set(), ids: new Set(['plex:movie:9']) });
		assert.match(contenido.textContent, /xyz total/);
		assert.equal(documento.activeElement, q);
		assert.equal(q.value, 'xyz');
		assert.equal(q.selectionStart, 1);
		assert.equal(q.selectionEnd, 2);
		assert.equal(almacen.llamadasBuscar.at(-1), 'xyz');
		montada.actualizarBusqueda('otra');
		assert.equal(q.value, 'xyz');
		assert.equal(almacen.llamadasBuscar.at(-1), 'otra');
		montada.desmontar();
	});
});

test('criterio 15: /buscar?q=almod muestra el bloque Personas con Pedro Almodóvar enlazado', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen({
			total: 1,
			grupos: [{
				tipo: 'movie',
				filas: [fila('plex:movie:1', 'movie', 'Película de Almodóvar', { year: 1999 })],
			}],
		});
		almacen.buscarPersonas = (texto, limite) => {
			almacen.llamadasPersonas = [{ texto, limite }];
			return [{
				id: 'nm0000001',
				name: 'Pedro Almodóvar',
				birth: 1949,
				death: 0,
				professions: ['director', 'writer'],
				credits: 23,
				owned: 5,
			}];
		};
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'almod' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.deepEqual(almacen.llamadasPersonas, [{ texto: 'almod', limite: 8 }]);
		const titulos = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'H2') titulos.push(nodo.textContent);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(titulos[0], 'Personas');
		assert.ok(titulos.includes('Películas'));
		const enlace = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && nodo.href === '/persona/nm0000001');
		assert.ok(enlace);
		assert.match(enlace.textContent, /Pedro Almodóvar/);
		assert.match(enlace.textContent, /Dirección, guion · 1949–/);
		assert.match(enlace.textContent, /5 en tu biblioteca/);
		assert.equal(enlace.getAttribute('aria-label'), 'Pedro Almodóvar, dirección y guion, 5 en tu biblioteca');
		assert.ok(buscarEnArbol(enlace, (nodo) => nodo.className === 'coincide' && nodo.textContent === 'Almod'));
		montada.desmontar();
	});
});

test('búsqueda: sin la base de cine cargada la pide y repinta con las personas locales', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const almacen = crearAlmacen({ total: 0, grupos: [] });
		let cargada = false;
		let pedidas = 0;
		almacen.cine = () => ({ cargada });
		almacen.cargarCine = async () => {
			pedidas++;
			cargada = true;
		};
		almacen.buscarPersonas = () => (cargada
			? [{ id: 'nm0000001', name: 'Pedro Almodóvar', professions: ['director'], owned: 5 }]
			: []);
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'almod' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		assert.equal(pedidas, 1);
		await new Promise((resolver) => setTimeout(resolver, 0));
		const enlace = buscarEnArbol(contenido, (nodo) => nodo.tagName === 'A' && nodo.href === '/persona/nm0000001');
		assert.ok(enlace, 'tras cargar la base debía salir la persona local');
		assert.match(enlace.textContent, /5 en tu biblioteca/);
		montada.desmontar();
	});
});


test('octava: búsqueda pinta el retrato de la persona en el bloque Personas', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen({ total: 0, grupos: [] });
		almacen.buscarPersonas = () => [{
			id: 'nm0000001',
			name: 'Pedro Almodóvar',
			professions: ['director'],
			owned: 2,
			photo: 'tmdb-pedro',
		}];
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'almod' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const mini = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-mini'));
		assert.ok(mini);
		const img = buscarEnArbol(mini, (nodo) => nodo.tagName === 'IMG');
		assert.ok(img);
		assert.equal(img.src, '/api/biblioteca/img/185/tmdb-pedro.jpg');
		assert.equal(mini.textContent, '');
		img.dispatch('error', {});
		assert.equal(buscarEnArbol(mini, (nodo) => nodo.tagName === 'IMG'), null);
		assert.equal(mini.textContent, 'PA');
		montada.desmontar();
	});
});


test('interfaz 8: el retrato de búsqueda carga en --ink-2 y la placa de color solo sale en el respaldo', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = crearAlmacen({ total: 0, grupos: [] });
		almacen.buscarPersonas = () => [{
			id: 'nm0000001',
			name: 'Pedro Almodóvar',
			professions: ['director'],
			owned: 2,
			photo: 'tmdb-pedro',
		}];
		const contenido = new NodoFalso('div');
		const montada = montarBusqueda({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'buscar', q: 'almod' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			dpr: 1,
		});
		const mini = buscarEnArbol(contenido, (nodo) => nodo.classList && nodo.classList.contains('persona-mini'));
		assert.ok(mini);
		assert.ok(mini.classList.contains('retrato'));
		assert.ok(!mini.style.backgroundColor);
		const img = buscarEnArbol(mini, (nodo) => nodo.tagName === 'IMG');
		assert.ok(img);
		assert.equal(img.src, '/api/biblioteca/img/185/tmdb-pedro.jpg');
		img.dispatch('error', {});
		assert.equal(buscarEnArbol(mini, (nodo) => nodo.tagName === 'IMG'), null);
		assert.equal(mini.style.backgroundColor, colorPlaca('nm0000001'));
		assert.equal(mini.textContent, 'PA');
		montada.desmontar();
	});
});
