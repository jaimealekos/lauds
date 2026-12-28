import test from 'node:test';
import assert from 'node:assert/strict';
import { montarFicha } from '../js/vistas/ficha.js';
import { Armazon } from '/js/armazon.js';
import {
	analizarRuta,
	rutaBorrados,
	rutaDuplicado,
	rutaSalud,
} from '../js/rutas.js';
import {
	NodoFalso,
	buscarEnArbol,
	conEntornoFalso,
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

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

function crearVista() {
	const vista = new NodoFalso('div');
	vista.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	vista.scrollTop = 0;
	return vista;
}

function filaPelicula() {
	return {
		id: 'plex:item:1',
		kind: 'movie',
		title: 'El árbol de la vida',
		year: 2011,
		dur: 6720000,
		size: 12345678900,
		height: 2160,
		vcodec: 'hevc',
		img: 'abc',
		color: '#334455',
		parent: '',
		index: null,
		added: 1700000000,
		nchild: 0,
		nleaf: 0,
		lib: 'plex:library:1',
	};
}

function detallePelicula() {
	return {
		id: 'plex:item:1',
		summary: 'Una sinopsis.',
		tagline: '',
		genres: ['Drama'],
		people: [],
		rating: 7.8,
		content_rating: 'PG-13',
		studio: 'Estudio',
		release: '2011-05-01',
		media: [
			[3840, 2160, 'hevc', 'mkv', 18200, ['Español'], ['Inglés'], 12345678900, '/media/peli.mkv', 1],
		],
	};
}

function crearAlmacenFicha(opciones = {}) {
	const fila = filaPelicula();
	const suscriptores = new Set();
	const estado = { red: 'conectado', version: 'v1', error: '' };
	const almacen = {
		estado,
		bibliotecas: () => [{ id: 'plex:library:1', nombre: 'Películas', tipo: 'movie', total: 1 }],
		elemento: (id) => (id === fila.id ? fila : null),
		ficha: (id) => (id === fila.id ? detallePelicula() : null),
		cargarFicha: async () => detallePelicula(),
		hallazgosDe: (id) => (id === fila.id ? (opciones.hallazgos ?? []) : []),
		cargarSalud: opciones.cargarSalud || (async () => {}),
		salud: () => ({ comprobado: new Date(), disco: 'ok', error: '', cuentas: {}, total: 0, cargada: true }),
		miniatura: (f, ancho) => (f.img ? `/api/biblioteca/img/${ancho}/${f.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		alEstado: () => () => {},
		emitir(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
	return { almacen, fila };
}

function montarFichaSalud(almacen, vista, contenido) {
	return montarFicha({
		ctx: ctxEspanol,
		almacen,
		ruta: { nombre: 'elemento', id: 'plex:item:1' },
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		api: null,
		dpr: 1,
		tostar: () => {},
	});
}

test('ficha: con hallazgos pinta etiqueta en el héroe y bloque Problemas tras Versiones', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const hallazgos = [
			{
				check: 'idioma',
				reason: 'sin_espanol',
				item: 'plex:item:1',
				library: 'plex:library:1',
				detail: 'Sin audio ni subtítulos en español',
				paths: ['/media/peli.mkv'],
				group: null,
			},
			{
				check: 'duplicado',
				reason: 'mismo_id',
				item: 'plex:item:1',
				library: 'plex:library:1',
				detail: 'Mismo id en 2 fichas',
				paths: ['/media/peli.mkv'],
				group: { id: 'imdb:tt123', versions: [], keep: '' },
			},
		];
		const { almacen } = crearAlmacenFicha({ hallazgos });
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarFichaSalud(almacen, vista, contenido);
		await tick();
		const etiqueta = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('etiqueta-problemas'));
		assert.ok(etiqueta);
		assert.equal(etiqueta.hidden, false);
		assert.equal(etiqueta.textContent, '2 problemas');
		assert.equal(etiqueta.classList.contains('grave'), true);
		assert.equal(etiqueta.getAttribute('href'), '#problemas');
		const seccion = buscarEnArbol(contenido, (n) => n.id === 'problemas');
		assert.ok(seccion);
		assert.match(seccion.textContent, /Problemas/);
		assert.match(seccion.textContent, /Sin español/);
		assert.match(seccion.textContent, /Sin audio ni subtítulos en español/);
		const enlaces = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'A' && nodo.href && String(nodo.href).startsWith('/salud')) enlaces.push(nodo.href);
			for (const hijo of nodo.children) recorrer(hijo);
		})(seccion);
		assert.ok(enlaces.includes('/salud/idioma?foco=plex%3Aitem%3A1') || enlaces.includes('/salud/idioma?foco=plex:item:1'));
		assert.ok(enlaces.includes('/salud/duplicado/imdb:tt123'));
		const secciones = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'SECTION' && nodo.className && String(nodo.className).includes('ficha-seccion')) secciones.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		const iVersiones = secciones.findIndex((s) => String(s.className).includes('ficha-versiones'));
		const iProblemas = secciones.findIndex((s) => s.id === 'problemas');
		assert.ok(iVersiones >= 0 && iProblemas > iVersiones);
		montada.desmontar();
	});
});

test('ficha: sin hallazgos no hay bloque ni etiqueta Problemas', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { almacen } = crearAlmacenFicha({ hallazgos: [] });
		const contenido = new NodoFalso('div');
		const montada = montarFichaSalud(almacen, crearVista(), contenido);
		await tick();
		assert.equal(buscarEnArbol(contenido, (n) => n.id === 'problemas'), null);
		const etiqueta = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('etiqueta-problemas'));
		assert.ok(etiqueta);
		assert.equal(etiqueta.hidden, true);
		montada.desmontar();
	});
});

test('ficha: con hallazgosDe null reserva hueco fijo y al cargar aparece sin mover el scroll', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		let estado = null;
		const promesa = new Promise((resolve) => {
			resolver = resolve;
		});
		const hallazgos = [{
			check: 'roto',
			reason: 'vacio',
			item: 'plex:item:1',
			library: 'plex:library:1',
			detail: 'El fichero está vacío',
			paths: ['/media/peli.mkv'],
			group: null,
		}];
		const { almacen } = crearAlmacenFicha();
		almacen.hallazgosDe = () => estado;
		almacen.cargarSalud = () => promesa;
		const vista = crearVista();
		vista.scrollTop = 55;
		const contenido = new NodoFalso('div');
		const montada = montarFichaSalud(almacen, vista, contenido);
		await tick();
		const hueco = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('ficha-problemas-carga'));
		assert.ok(hueco);
		assert.equal(hueco.style.height, '120px');
		assert.equal(buscarEnArbol(contenido, (n) => n.id === 'problemas'), null);
		estado = hallazgos;
		resolver();
		await tick();
		await tick();
		assert.ok(buscarEnArbol(contenido, (n) => n.id === 'problemas'));
		assert.equal(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('ficha-problemas-carga')), null);
		assert.equal(vista.scrollTop, 55);
		montada.desmontar();
	});
});

test('rutas: salud reconoce portada, lista con filtros, duplicado y borrados', () => {
	assert.deepEqual(analizarRuta('/salud'), { nombre: 'salud' });
	assert.deepEqual(analizarRuta('/salud/idioma', '?motivo=sin_marcar&biblioteca=lib1&foco=plex%3Aitem%3A1'), {
		nombre: 'salud',
		check: 'idioma',
		motivo: 'sin_marcar',
		biblioteca: 'lib1',
		foco: 'plex:item:1',
	});
	assert.deepEqual(analizarRuta('/salud/duplicado'), {
		nombre: 'salud',
		check: 'duplicado',
		motivo: '',
		biblioteca: '',
		foco: '',
	});
	assert.deepEqual(analizarRuta('/salud/duplicado/imdb%3Att123'), {
		nombre: 'duplicado',
		grupo: 'imdb:tt123',
	});
	assert.deepEqual(analizarRuta('/salud/borrados'), { nombre: 'borrados' });
	assert.equal(rutaSalud('idioma', { motivo: 'sin_marcar', biblioteca: 'lib1' }), '/salud/idioma?motivo=sin_marcar&biblioteca=lib1');
	assert.equal(rutaDuplicado('imdb:tt123'), '/salud/duplicado/imdb:tt123');
	assert.equal(rutaBorrados(), '/salud/borrados');
});

test('armazón: la entrada Salud muestra los graves, el estado del disco y se activa en sus rutas', () => {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const documento = crearDocumento({ ids: { rail, 'controles-vista': controles } });
	conEntornoFalso(documento, () => {
		let salud = {
			comprobado: new Date(),
			disco: 'ok',
			error: '',
			cuentas: {
				perdido: 1, roto: 2, duplicado: 3, dudosa: 4,
				sin_identificar: 10, titulo_distinto: 20, ficha_incompleta: 10,
				baja_resolucion: 10, idioma: 10, huerfano: 10,
			},
			total: 60,
			cargada: true,
		};
		const almacen = {
			bibliotecas: () => [],
			elemento: () => null,
			salud: () => salud,
		};
		const contexto = ctxPrueba();
		const armazon = new Armazon({
			almacen,
			rutas: { puedeAtras: () => false, puedeAdelante: () => false },
			ctx: contexto,
			t: contexto.t,
		});
		armazon.pintarRail();
		const filaSalud = buscarEnArbol(rail, (n) => n.className && String(n.className).includes('rail-salud'));
		assert.ok(filaSalud);
		const numero = buscarEnArbol(filaSalud, (n) => n.className && String(n.className).includes('rail-fila-num'));
		assert.equal(numero.textContent, '10');
		assert.match(filaSalud.getAttribute('aria-label'), /Salud: 10 hallazgos/);
		assert.equal(filaSalud.title, filaSalud.getAttribute('aria-label'));
		const estado = buscarEnArbol(filaSalud, (n) => n.className && String(n.className).includes('rail-salud-estado'));
		assert.equal(estado.hidden, true);

		salud = { ...salud, disco: 'pendiente' };
		armazon.pintarRail();
		assert.equal(estado.hidden, false);
		assert.equal(filaSalud.getAttribute('aria-label'), 'Salud: 10 hallazgos, comprobando el disco');

		salud = { ...salud, disco: 'error' };
		armazon.pintarRail();
		assert.equal(filaSalud.getAttribute('aria-label'), 'Salud: 10 hallazgos, no se pudo comprobar el disco');

		armazon.marcarRuta({ nombre: 'salud', check: 'idioma' });
		assert.equal(filaSalud.classList.contains('on'), true);
		armazon.marcarRuta({ nombre: 'duplicado', grupo: 'g1' });
		assert.equal(filaSalud.classList.contains('on'), true);
		armazon.marcarRuta({ nombre: 'borrados' });
		assert.equal(filaSalud.classList.contains('on'), true);
		armazon.marcarRuta({ nombre: 'estado' });
		assert.equal(filaSalud.classList.contains('on'), false);

		salud = null;
		armazon.pintarRail();
		assert.equal(numero.textContent, '');
		assert.equal(filaSalud.getAttribute('aria-label'), 'Salud: aún sin comprobar');
	});
});

test('css: la portada de ficha mide 144x216 entre 900 y 1099 px (regla de vistas.css)', async () => {
	const { readFileSync } = await import('node:fs');
	const { fileURLToPath } = await import('node:url');
	const ruta = fileURLToPath(new URL('../../../../core/web/css/vistas.css', import.meta.url));
	const css = readFileSync(ruta, 'utf8');
	const bloque = css.match(/@media\s*\(max-width:\s*1099px\)\s*\{([\s\S]*?)\n\}/);
	assert.ok(bloque, 'falta el bloque @media (max-width: 1099px)');
	const regla = bloque[1].match(/\.ficha:not\(\.ficha-musica\)\s+\.ficha-portada\s*\{([^}]*)\}/);
	assert.ok(regla, 'falta la regla de la portada de ficha');
	assert.match(regla[1], /width:\s*144px\s*!important/);
	assert.match(regla[1], /height:\s*216px\s*!important/);
	const episodio = bloque[1].match(/\.ficha\s+\.ficha-portada\.episodio\s*\{([^}]*)\}/);
	assert.ok(episodio, 'falta la regla de la portada de episodio');
	assert.match(episodio[1], /width:\s*256px\s*!important/);
	assert.match(episodio[1], /height:\s*144px\s*!important/);
});
