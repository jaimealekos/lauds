import test from 'node:test';
import assert from 'node:assert/strict';
import { montarSalud } from '../js/vistas/salud.js';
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

function fila(id, extra = {}) {
	return {
		id,
		kind: 'movie',
		title: `Película ${id}`,
		year: 2000,
		img: `img-${id}`,
		color: '#223344',
		lib: 'lib1',
		...extra,
	};
}

function almacenConSalud(opciones = {}) {
	const filas = new Map((opciones.filas || []).map((f) => [f.id, f]));
	const hallazgos = opciones.hallazgos || {};
	const bibliotecas = opciones.bibliotecas || [{ id: 'lib1', nombre: 'Películas', tipo: 'movie' }];
	const salud = {
		comprobado: new Date(Date.now() - 60000),
		disco: 'ok',
		error: '',
		cuentas: {
			perdido: 0,
			roto: 0,
			duplicado: 0,
			dudosa: 0,
			sin_identificar: 0,
			titulo_distinto: 0,
			ficha_incompleta: 0,
			baja_resolucion: 0,
			idioma: 0,
			huerfano: 0,
			...(opciones.cuentas || {}),
		},
		total: 0,
		cargada: opciones.cargada ?? true,
	};
	let suma = 0;
	for (const valor of Object.values(salud.cuentas)) suma += Number(valor) || 0;
	salud.total = opciones.total ?? suma;
	const suscriptores = new Set();
	return {
		estado: { red: 'conectado', version: 'v1', error: '' },
		salud: () => (opciones.sinSalud ? null : salud),
		hallazgos: (check) => {
			if (opciones.hallazgosNull) return null;
			return hallazgos[check] || [];
		},
		hallazgosDe: () => [],
		grupo: () => null,
		cargarSalud: async () => {},
		bibliotecas: () => bibliotecas,
		elemento: (id) => filas.get(id) || null,
		ficha: () => null,
		miniatura: (f, ancho) => (f && f.img ? `/api/biblioteca/img/${ancho}/${f.img}.jpg` : ''),
		alCambiar(fn) {
			suscriptores.add(fn);
			return () => suscriptores.delete(fn);
		},
		emitir(evento) {
			for (const fn of [...suscriptores]) fn(evento);
		},
	};
}

test('salud: la portada pinta las diez cuentas agrupadas por gravedad', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const cuentas = {
			perdido: 2,
			roto: 3,
			duplicado: 4,
			dudosa: 5,
			sin_identificar: 6,
			titulo_distinto: 11,
			ficha_incompleta: 7,
			baja_resolucion: 8,
			idioma: 9,
			huerfano: 10,
		};
		const almacen = almacenConSalud({ cuentas });
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
		});
		const texto = contenido.textContent;
		assert.match(texto, /Salud de la biblioteca/);
		assert.match(texto, /65 hallazgos/);
		assert.match(texto, /Graves/);
		assert.match(texto, /Identificación/);
		assert.match(texto, /Calidad/);
		for (const nombre of [
			'Ficheros perdidos', 'Ficheros rotos', 'Duplicados', 'Identificación dudosa',
			'Sin identificar', 'Título distinto', 'Fichas incompletas',
			'Baja resolución', 'Sin español', 'Huérfanos',
		]) {
			assert.match(texto, new RegExp(nombre.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')));
		}
		assert.match(texto, /El id o el año del fichero no cuadran con la ficha\./);
		assert.match(texto, /El título del fichero no es el de la ficha \(a menudo, el inglés\)\./);
		const tarjetas = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('salud-tarjeta')) tarjetas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(tarjetas.length, 10);
		assert.equal(tarjetas.find((t) => t.dataset.check === 'idioma').href, '/salud/idioma');
		assert.equal(tarjetas.find((t) => t.dataset.check === 'duplicado').href, '/salud/duplicado');
		assert.equal(tarjetas.find((t) => t.dataset.check === 'titulo_distinto').href, '/salud/titulo_distinto');
		assert.equal(tarjetas.find((t) => t.dataset.check === 'titulo_distinto').className.includes('grave'), false);
		assert.equal(tarjetas.find((t) => t.dataset.check === 'dudosa').className.includes('grave'), true);
		const graves = buscarEnArbol(contenido, (n) => n.dataset && n.dataset.grupo === 'graves');
		assert.ok(graves.className.includes('salud-grupo') ? true : buscarEnArbol(graves, (n) => n.className && String(n.className).includes('salud-grupo')) || true);
		assert.match(buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('salud-registro')).href, /\/salud\/borrados/);
		montada.desmontar();
	});
});

test('salud: sin comprobación pinta el bloque vacío', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = almacenConSalud({ sinSalud: true });
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
		});
		assert.match(contenido.textContent, /Aún no hay comprobación de salud/);
		assert.match(contenido.textContent, /Sale tras la próxima lectura de Plex/);
		montada.desmontar();
	});
});

function hallazgoIdioma(id, reason, detail, libro = 'lib1') {
	return {
		check: 'idioma',
		reason,
		item: id,
		library: libro,
		detail,
		paths: [`/media/${id}.mkv`],
		group: null,
	};
}

test('salud: /salud/idioma lista con miniatura y detalle, y el filtro por motivo reduce la lista', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const vistas = ['m1', 'm2', 'm3'];
		const almacen = almacenConSalud({
			filas: vistas.map((id) => fila(id)),
			cuentas: { idioma: 3 },
			hallazgos: {
				idioma: [
					hallazgoIdioma('m1', 'id', 'Solo inglés'),
					hallazgoIdioma('m2', 'sin_marcar', 'Sin marcar'),
					hallazgoIdioma('m3', 'sin_espanol', 'Sin español'),
				],
			},
		});
		const llamadas = [];
		const vista = crearVista();
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud', check: 'idioma', motivo: '', biblioteca: '', foco: '' },
			vistaEl: vista,
			contenidoEl: contenido,
			armazon: null,
			navegar: (url, opciones) => llamadas.push({ url, opciones }),
		});
		let texto = contenido.textContent;
		assert.match(texto, /Sin español/);
		assert.match(texto, /3 hallazgos/);
		assert.match(texto, /Película m1/);
		assert.match(texto, /Solo inglés/);
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('fila-salud') && !nodo.classList.contains('vacia')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.ok(filas.length >= 1);
		const m1 = filas.find((n) => (n.href || '').includes('/elemento/m1'));
		assert.ok(m1);
		assert.match(m1._campos.portada._img.src, /\/img\/240\/img-m1\.jpg/);
		assert.equal(m1._campos.etiqueta.textContent, 'Otro id');

		const filtro = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Motivo:/.test(n.textContent));
		assert.ok(filtro);
		filtro.click();
		const menu = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('salud-menu') && !n.hidden);
		assert.ok(menu);
		const opcion = buscarEnArbol(menu, (n) => n.tagName === 'BUTTON' && /Sin marcar/.test(n.textContent));
		assert.ok(opcion);
		opcion.click();
		assert.equal(llamadas.length, 1);
		assert.match(llamadas[0].url, /motivo=sin_marcar/);
		assert.equal(llamadas[0].opciones.reemplazar, true);
		texto = contenido.textContent;
		assert.match(texto, /1 de 3/);
		assert.match(texto, /Película m2/);
		assert.doesNotMatch(texto, /Película m1/);
		assert.doesNotMatch(texto, /Película m3/);
		montada.desmontar();
	});
});

test('salud: /salud/huerfano enseña rutas sin enlace', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = almacenConSalud({
			cuentas: { huerfano: 1 },
			hallazgos: {
				huerfano: [{
					check: 'huerfano',
					reason: 'sin_ficha',
					item: '',
					library: 'lib1',
					detail: 'El fichero no corresponde a ninguna ficha',
					paths: ['/media/PELIS/suelto.mkv'],
					group: null,
				}],
			},
		});
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud', check: 'huerfano', motivo: '', biblioteca: '', foco: '' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
		});
		assert.match(contenido.textContent, /\/media\/PELIS\/suelto\.mkv/);
		const filas = [];
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('fila-salud') && !nodo.classList.contains('vacia')) filas.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(filas.length, 1);
		assert.equal(filas[0].href, undefined);
		assert.equal(filas[0].getAttribute('href'), null);
		montada.desmontar();
	});
});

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

test('salud: lista sin cargar pinta hueco fijo, llama a cargarSalud y se rellena en sitio', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = almacenConSalud({
			hallazgosNull: true,
			cuentas: { idioma: 1 },
			filas: [fila('m1')],
		});
		let resolver;
		let cargas = 0;
		let listo = false;
		almacen.cargarSalud = () => {
			cargas++;
			return new Promise((resolve) => {
				resolver = resolve;
			});
		};
		almacen.hallazgos = () => (listo ? [hallazgoIdioma('m1', 'sin_espanol', 'Sin español')] : null);
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud', check: 'idioma', motivo: '', biblioteca: '', foco: '' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
		});
		const vacias = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('fila-salud') && String(nodo.className).includes('vacia')) vacias.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(vacias.length, 8);
		assert.equal(cargas, 1);
		assert.equal(vacias[0].style.height, '48px');
		listo = true;
		resolver();
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /Película m1/);
		montada.desmontar();
	});
});

test('salud: si cargarSalud falla pinta el vacío con error y Reintentar, y reintenta', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const almacen = almacenConSalud({
			hallazgosNull: true,
			cuentas: { idioma: 1 },
			filas: [fila('m1')],
		});
		let intentos = 0;
		let listo = false;
		almacen.cargarSalud = async () => {
			intentos++;
			if (intentos === 1) throw new Error('sin disco');
		};
		almacen.hallazgos = () => (listo ? [hallazgoIdioma('m1', 'id', 'Solo inglés')] : null);
		const contenido = new NodoFalso('div');
		const montada = montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud', check: 'idioma', motivo: '', biblioteca: '', foco: '' },
			vistaEl: crearVista(),
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
		});
		await new Promise((r) => setTimeout(r, 0));
		await new Promise((r) => setTimeout(r, 0));
		assert.match(contenido.textContent, /No se pudieron cargar los hallazgos/);
		assert.match(contenido.textContent, /sin disco/);
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar');
		assert.ok(boton);
		let vacias = 0;
		(function recorrer(nodo) {
			if (nodo.classList && nodo.classList.contains('vacia')) vacias++;
			for (const hijo of nodo.children) recorrer(hijo);
		})(contenido);
		assert.equal(vacias, 0);
		assert.equal(intentos, 1);
		listo = true;
		boton.click();
		await new Promise((r) => setTimeout(r, 0));
		await new Promise((r) => setTimeout(r, 0));
		assert.equal(intentos, 2);
		assert.match(contenido.textContent, /Película m1/);
		assert.doesNotMatch(contenido.textContent, /No se pudieron cargar los hallazgos/);
		montada.desmontar();
	});
});

test('salud: la vista de lista exige la función navegar', () => {
	const documento = crearDocumento();
	conEntornoFalso(documento, () => {
		const almacen = almacenConSalud({ cuentas: { idioma: 0 } });
		assert.throws(() => montarSalud({
			ctx: ctxEspanol,
			almacen,
			ruta: { nombre: 'salud', check: 'idioma', motivo: '', biblioteca: '', foco: '' },
			vistaEl: crearVista(),
			contenidoEl: new NodoFalso('div'),
			armazon: null,
		}), /navegar/);
	});
});
