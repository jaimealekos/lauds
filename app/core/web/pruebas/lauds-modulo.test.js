import test from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { validarModulo, cargarModulos } from '../js/modulos.js';
import { NodoFalso, crearDocumento } from './ayuda-dom.js';

const AQUI = path.dirname(fileURLToPath(import.meta.url));
const RAIZ = path.resolve(AQUI, '../../..');
const MODULO_URL = pathToFileURL(path.join(RAIZ, 'modules/lauds/web/modulo.js')).href;

let fresco = 0;
function cargarModulo() {
	return import(`${MODULO_URL}?prueba=${fresco++}`);
}

function documentoConCabeza() {
	const cabeza = new NodoFalso('head');
	const documento = crearDocumento();
	documento.head = cabeza;
	documento.querySelector = (selector) => {
		if (selector === 'link[data-modulo="lauds"]') {
			return cabeza.children.find((nodo) => nodo.getAttribute('data-modulo') === 'lauds') || null;
		}
		if (selector === 'link[rel="manifest"]') {
			return cabeza.children.find((nodo) => nodo.rel === 'manifest') || null;
		}
		return null;
	};
	return { documento, cabeza };
}

async function conDocumento(documento, fn) {
	const anterior = globalThis.document;
	globalThis.document = documento;
	try {
		return await fn();
	} finally {
		if (anterior === undefined) delete globalThis.document;
		else globalThis.document = anterior;
	}
}

test('lauds/modulo.js: añade una vez los enlaces de estilo y manifiesto al cargarse', async () => {
	const { documento, cabeza } = documentoConCabeza();
	await conDocumento(documento, async () => {
		await cargarModulo();
		const estilo = cabeza.children.find((nodo) => nodo.getAttribute('data-modulo') === 'lauds');
		const manifiesto = cabeza.children.find((nodo) => nodo.rel === 'manifest');
		assert.ok(estilo, 'falta el enlace de app.css');
		assert.equal(estilo.rel, 'stylesheet');
		assert.equal(estilo.href, '/lauds/css/app.css');
		assert.ok(manifiesto, 'falta el enlace del manifiesto');
		assert.equal(manifiesto.href, '/lauds/manifest.webmanifest');
		assert.equal(cabeza.children.filter((nodo) => nodo.getAttribute('data-modulo') === 'lauds').length, 1);
		assert.equal(cabeza.children.filter((nodo) => nodo.rel === 'manifest').length, 1);
	});

	const otro = documentoConCabeza();
	const previo = new NodoFalso('link');
	previo.rel = 'manifest';
	previo.href = '/otro.webmanifest';
	otro.cabeza.appendChild(previo);
	await conDocumento(otro.documento, async () => {
		await cargarModulo();
		assert.equal(otro.cabeza.children.filter((nodo) => nodo.rel === 'manifest').length, 1,
			'si ya hay manifiesto no se añade otro');
		assert.equal(otro.cabeza.children.filter((nodo) => nodo.getAttribute('data-modulo') === 'lauds').length, 1);
	});
});

test('lauds/modulo.js: el armazón valida y carga el módulo, y la ruta analiza /lauds', async () => {
	const { documento } = documentoConCabeza();
	await conDocumento(documento, async () => {
		const { default: modulo } = await cargarModulo();
		assert.equal(validarModulo(modulo, 'lauds'), modulo);
		assert.equal(modulo.id, 'lauds');
		assert.equal(typeof modulo.persistente, 'function');
		assert.equal(typeof modulo.retenerRecarga, 'function');
		assert.equal(modulo.retenerRecarga(), false);
		assert.deepEqual(Object.keys(modulo.aportaciones).sort(), ['barra.herramientas', 'carril']);

		assert.equal(modulo.rutas.length, 1);
		const ruta = modulo.rutas[0];
		assert.equal(ruta.nombre, 'lauds');
		assert.equal(ruta.clase, 'lauds-activo');
		assert.deepEqual(ruta.buscador, { placeholder: 'lauds.shell.buscar.placeholder' });
		assert.equal(typeof ruta.montar, 'function');
		assert.equal(typeof ruta.titulo, 'function');

		assert.deepEqual(ruta.analizar('/lauds', new URLSearchParams()), { nombre: 'lauds', hash: '#/' });
		assert.deepEqual(ruta.analizar('/lauds/', new URLSearchParams()), { nombre: 'lauds', hash: '#/' });
		assert.deepEqual(ruta.analizar('/lauds/album/7', new URLSearchParams()), { nombre: 'lauds', hash: '#/album/7' });
		assert.deepEqual(ruta.analizar('/lauds/podcasts/episodio/e1', new URLSearchParams('t=30')),
			{ nombre: 'lauds', hash: '#/podcasts/episodio/e1?t=30' });
		assert.equal(ruta.analizar('/biblioteca/1', new URLSearchParams()), null);
		assert.equal(ruta.analizar('/laudstats', new URLSearchParams()), null);

		const cargados = await cargarModulos({
			lista: [{ id: 'lauds' }],
			ctx: { t: (clave) => clave },
			importar: async (url) => {
				assert.equal(url, '/lauds/modulo.js');
				return { default: modulo };
			},
		});
		assert.equal(cargados.avisos.length, 0);
		assert.deepEqual(cargados.modulos.map((entrada) => entrada.id), ['lauds']);
		assert.equal(cargados.rutas[0].nombre, 'lauds');
		assert.equal(cargados.aportaciones[0].modulo, 'lauds');
	});
});

test('lauds/modulo.js: las aportaciones del carril y la barra se ocultan fuera de lauds', async () => {
	const { documento } = documentoConCabeza();
	await conDocumento(documento, async () => {
		const { default: modulo } = await cargarModulo();
		const carril = modulo.aportaciones.carril({}, { id: 'carril', modulo: 'lauds' });
		assert.equal(carril.className, 'lauds-carril');
		assert.equal(carril.children.length, 3);
		const [nav, cabecera, lista] = carril.children;
		assert.equal(nav.id, 'nav');
		assert.equal(cabecera.className, 'rail-cab');
		assert.equal(lista.id, 'rail-lista');
		assert.equal(cabecera.hidden, false);
		assert.equal(lista.hidden, false);
		carril._actualizar({ id: 'carril', modulo: 'biblioteca' });
		assert.equal(cabecera.hidden, true);
		assert.equal(lista.hidden, true);

		const herramientas = modulo.aportaciones['barra.herramientas']({}, { id: 'barra', modulo: 'lauds' });
		assert.equal(herramientas.className, 'lauds-herramientas');
		assert.deepEqual(herramientas.children.map((nodo) => nodo.id), ['section-switch', 'btn-user']);
		assert.equal(herramientas.hidden, false);
		herramientas._actualizar({ id: 'barra', modulo: 'biblioteca' });
		assert.equal(herramientas.hidden, true);
	});
});

test('lauds/modulo.js: el enlace antiguo con almohadilla se traduce y el título no hereda el de la ruta anterior', async () => {
	const { documento } = documentoConCabeza();
	const previaLocation = globalThis.location;
	const previoHistory = globalThis.history;
	const reemplazos = [];
	const loc = { pathname: '/lauds/', search: '', hash: '#/album/7?t=1' };
	globalThis.location = loc;
	globalThis.history = {
		state: { indice: 3 },
		replaceState(estado, _titulo, destino) {
			reemplazos.push({ estado, destino });
			const url = new URL(destino, 'http://localhost');
			loc.pathname = url.pathname;
			loc.search = url.search;
			loc.hash = url.hash;
		},
	};
	try {
		await conDocumento(documento, async () => {
			const { default: modulo } = await cargarModulo();
			const ruta = modulo.rutas[0];
			const vista = ruta.montar({}, { nombre: 'lauds', hash: '#/' }, {});
			assert.deepEqual(reemplazos, [{ estado: { indice: 3 }, destino: '/lauds/album/7?t=1' }]);
			assert.equal(loc.pathname, '/lauds/album/7');
			assert.equal(typeof vista.actualizarRuta, 'function');
			assert.equal(typeof vista.desmontar, 'function');
			vista.desmontar();

			// Sin lauds arrancado, el título no hereda el de la ruta anterior.
			documento.title = 'MUSICA · lauds';
			assert.equal(ruta.titulo({}, {}), 'lauds');
		});
	} finally {
		if (previaLocation === undefined) delete globalThis.location; else globalThis.location = previaLocation;
		if (previoHistory === undefined) delete globalThis.history; else globalThis.history = previoHistory;
	}
});
