import test from 'node:test';
import assert from 'node:assert/strict';
import { montarDuplicado } from '../js/vistas/duplicado.js';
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

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

function version(itemId, mediaId, extra = {}) {
	return {
		item_id: itemId,
		media_id: mediaId,
		width: 1920,
		height: 1080,
		codec: 'h264',
		bitrate: 8412000,
		size_bytes: 4509715661,
		audio: ['spa', 'eng'],
		subs: ['spa'],
		spanish: true,
		paths: [`/media/${itemId}.mkv`],
		...extra,
	};
}

function crearAlmacen(opciones = {}) {
	const filas = new Map((opciones.filas || []).map((fila) => [fila.id, fila]));
	const grupo = {
		id: 'imdb:tt0123456',
		versions: [
			version('m1', 'mv1', { spanish: true }),
			version('m2', 'mv2', { spanish: false, codec: 'hevc', bitrate: 6000000, size_bytes: 4509715661 }),
		],
		keep: 'mv1',
	};
	const hallazgo = {
		check: 'duplicado',
		reason: 'mismo_id',
		item: 'm1',
		library: 'lib1',
		detail: 'mismo id',
		paths: ['/media/m1.mkv', '/media/m2.mkv'],
		group: grupo,
	};
	const suscriptoresCambio = new Set();
	const suscriptoresEstado = new Set();
	const estado = { red: 'conectado', version: 'v1', error: '' };
	const almacen = {
		estado,
		salud: () => ({ comprobado: new Date(Date.now() - 180000), disco: 'ok', error: '', cuentas: { duplicado: 1 }, total: 1, cargada: true }),
		hallazgos: (check) => (check === 'duplicado' ? [hallazgo] : []),
		grupo: (id) => (id === grupo.id ? hallazgo : null),
		cargarSalud: async () => {},
		bibliotecas: () => [{ id: 'lib1', nombre: 'Películas', tipo: 'movie' }],
		elemento: (id) => filas.get(id) || null,
		ficha: () => null,
		miniatura: () => '',
		alCambiar(fn) {
			suscriptoresCambio.add(fn);
			return () => suscriptoresCambio.delete(fn);
		},
		alEstado(fn) {
			suscriptoresEstado.add(fn);
			return () => suscriptoresEstado.delete(fn);
		},
	};
	return almacen;
}

function filasPorDefecto() {
	return [
		{ id: 'm1', kind: 'movie', title: 'Película buena', year: 2001, lib: 'lib1', img: '' },
		{ id: 'm2', kind: 'movie', title: 'Película mala', year: 2001, lib: 'lib1', img: '' },
	];
}

function montar(almacen, opciones = {}) {
	const vista = crearVista();
	const contenido = new NodoFalso('div');
	const tostadas = [];
	const montada = montarDuplicado({
		ctx: ctxEspanol,
		almacen,
		ruta: { nombre: 'duplicado', grupo: 'imdb:tt0123456' },
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		api: null,
		fetch: opciones.fetch,
		tostar: (texto, error) => tostadas.push({ texto, error }),
	});
	return { montada, contenido, vista, tostadas };
}

function buscarModal(documento) {
	return buscarEnArbol(documento.body, (n) => n.className && String(n.className).includes('modal-borrado'));
}

test('duplicado: pinta la comparación de copias y el diálogo de borrado en dos pasos', async () => {
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		const llamadas = [];
		const fetchFalso = async (url, init) => {
			llamadas.push({ url, init });
			return {
				ok: true,
				status: 200,
				text: async () => JSON.stringify({ entries: [] }),
			};
		};
		const { montada, contenido, tostadas } = montar(almacen, { fetch: fetchFalso });
		const texto = contenido.textContent;
		assert.match(texto, /Película buena \(2001\)/);
		assert.match(texto, /Se queda/);
		assert.match(texto, /Copia 2/);
		assert.match(texto, /1920×1080 · 1080p/);
		// Bitrate en bits por segundo → Mb/s (no «8.412.000 kb/s»).
		assert.match(texto, /8,4 Mb\/s/);
		assert.doesNotMatch(texto, /kb\/s/);
		assert.match(texto, /Español, Inglés/);
		assert.match(texto, /Se queda por: tiene español/);
		assert.match(texto, /\/media\/m1\.mkv/);
		assert.match(texto, /\/media\/m2\.mkv/);

		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		assert.ok(boton);
		boton.click();
		let modal = buscarModal(documento);
		assert.ok(modal);
		assert.equal(modal.getAttribute('role'), 'alertdialog');
		assert.match(modal.textContent, /¿Borrar esta copia\?/);
		assert.match(modal.textContent, /SE BORRA/);
		assert.match(modal.textContent, /SE QUEDA/);
		assert.match(modal.textContent, /\/media\/m1\.mkv/);
		assert.match(modal.textContent, /\/media\/m2\.mkv/);
		assert.match(modal.textContent, /4,2 GB/);
		assert.equal(documento.activeElement.textContent, 'Cancelar');

		modal.dispatch('keydown', { key: 'Escape', preventDefault() {} });
		assert.equal(buscarModal(documento), null);

		boton.click();
		modal = buscarModal(documento);
		const continuar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Continuar');
		assert.ok(continuar);
		continuar.click();
		modal = buscarModal(documento);
		assert.match(modal.textContent, /Borrar definitivamente/);
		assert.match(modal.textContent, /Se borrarán 1 fichero \(4,2 GB\) de “Película mala \(2001\)”/);
		assert.equal(documento.activeElement.textContent, 'Cancelar');
		const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente');
		assert.ok(confirmar);
		confirmar.click();
		await tick();
		await tick();
		assert.equal(llamadas.length, 1);
		assert.equal(llamadas[0].url, '/api/biblioteca/health/delete');
		assert.equal(llamadas[0].init.method, 'POST');
		assert.deepEqual(JSON.parse(llamadas[0].init.body), {
			group_id: 'imdb:tt0123456',
			media_id: 'mv2',
			paths: ['/media/m2.mkv'],
		});
		assert.equal(buscarModal(documento), null);
		assert.ok(tostadas.some((t) => /Borrado\. Plex lo quitará en su próximo escaneo/.test(t.texto)));
		const tarjeta = buscarEnArbol(contenido, (n) => n.className && String(n.className).includes('copia') && !n.className.includes('recomendada'));
		assert.match(tarjeta.textContent, /Borrada/);
		assert.match(tarjeta.textContent, /Borrado\. Plex lo quitará en su próximo escaneo/);
		montada.desmontar();
	});
});

test('duplicado: un 409 enseña el error del servidor, deja el diálogo abierto y desactiva confirmar', async () => {
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		const fetchFalso = async () => ({
			ok: false,
			status: 409,
			text: async () => JSON.stringify({ error: 'x' }),
		});
		const { montada, contenido } = montar(almacen, { fetch: fetchFalso });
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		boton.click();
		let modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Continuar').click();
		modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente').click();
		await tick();
		await tick();
		assert.ok(buscarModal(documento));
		const error = buscarEnArbol(modal, (n) => n.className && String(n.className).includes('borrado-error'));
		assert.ok(error);
		assert.equal(error.hidden, false);
		assert.match(error.textContent, /x/);
		const confirmar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente');
		assert.ok(confirmar);
		assert.equal(confirmar.disabled, true);
		const cancelar = buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Cancelar');
		assert.equal(documento.activeElement, cancelar);
		montada.desmontar();
	});
});

async function conEntornoFalsoAsync(documento, fn) {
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

test('duplicado: el diálogo muestra solo el tamaño total de la copia, no uno por ruta', async () => {
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		const base = almacen.grupo('imdb:tt0123456');
		const grupo = {
			...base.group,
			versions: [
				base.group.versions[0],
				{ ...base.group.versions[1], paths: ['/media/m2a.mkv', '/media/m2b.mkv'] },
			],
		};
		const hallazgo = { ...base, group: grupo };
		almacen.grupo = () => hallazgo;
		almacen.hallazgos = () => [hallazgo];
		const { montada, contenido } = montar(almacen);
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		boton.click();
		const modal = buscarModal(documento);
		const izquierda = buscarEnArbol(modal, (n) => (
			n.classList && n.classList.contains('borrado-caja') && n.classList.contains('izquierda')
		));
		assert.ok(izquierda);
		assert.match(izquierda.textContent, /\/media\/m2a\.mkv/);
		assert.match(izquierda.textContent, /\/media\/m2b\.mkv/);
		assert.equal((izquierda.textContent.match(/4,2 GB/g) || []).length, 1);
		const tamanosPorRuta = [];
		(function recorrer(nodo) {
			if (nodo.className && String(nodo.className).includes('borrado-ruta-tamano')) tamanosPorRuta.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(modal);
		assert.equal(tamanosPorRuta.length, 0);
		montada.desmontar();
	});
});

test('duplicado: un fallo posterior al éxito se registra y no se pinta como «No se borró»', async (t) => {
	const errores = t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		const fetchFalso = async () => ({
			ok: true,
			status: 200,
			text: async () => JSON.stringify({ entries: [] }),
		});
		const { montada, contenido, tostadas } = montar(almacen, { fetch: fetchFalso });
		montada.marcarBorrada = () => {
			throw new Error('fallo al marcar');
		};
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		boton.click();
		let modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Continuar').click();
		modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente').click();
		await tick();
		await tick();
		assert.ok(errores.mock.callCount() >= 1);
		assert.match(String(errores.mock.calls[0].arguments[0]), /No se pudo marcar/);
		assert.equal(buscarModal(documento), null);
		assert.doesNotMatch(documento.body.textContent, /No se borró/);
		assert.ok(tostadas.some((t) => /Borrado\. Plex lo quitará en su próximo escaneo/.test(t.texto)));
		montada.desmontar();
	});
});

test('duplicado: si cargarSalud falla pinta el vacío con error y Reintentar', async (t) => {
	t.mock.method(console, 'error', () => {});
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		const hallazgo = almacen.grupo('imdb:tt0123456');
		let intentos = 0;
		let listo = false;
		almacen.hallazgos = () => (listo ? [hallazgo] : null);
		almacen.cargarSalud = async () => {
			intentos++;
			if (intentos === 1) throw new Error('sin red');
		};
		const { montada, contenido } = montar(almacen);
		await tick();
		await tick();
		assert.match(contenido.textContent, /No se pudieron cargar los duplicados/);
		assert.match(contenido.textContent, /sin red/);
		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && n.textContent === 'Reintentar');
		assert.ok(boton);
		listo = true;
		boton.click();
		await tick();
		await tick();
		assert.equal(intentos, 2);
		assert.match(contenido.textContent, /Película buena/);
		assert.doesNotMatch(contenido.textContent, /No se pudieron cargar los duplicados/);
		montada.desmontar();
	});
});

test('duplicado: si se desmonta con un borrado en vuelo, avisa al acabar y no permite otro a la vez', async () => {
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		let resolver;
		const fetchFalso = () => new Promise((resolve) => {
			resolver = resolve;
		});
		const primera = montar(almacen, { fetch: fetchFalso });
		const boton1 = buscarEnArbol(primera.contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		boton1.click();
		let modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Continuar').click();
		modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente').click();
		assert.equal(typeof resolver, 'function');
		primera.montada.desmontar();
		assert.equal(buscarModal(documento), null);

		const segunda = montar(almacen, { fetch: fetchFalso });
		const boton2 = buscarEnArbol(segunda.contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		assert.ok(boton2);
		assert.equal(boton2.disabled, true);
		boton2.click();
		assert.equal(buscarModal(documento), null);

		resolver({ ok: true, status: 200, text: async () => JSON.stringify({ entries: [] }) });
		await tick();
		await tick();
		assert.ok(primera.tostadas.some((t) => /Borrado\. Plex lo quitará en su próximo escaneo/.test(t.texto)));
		segunda.montada.desmontar();
	});
});

test('duplicado: nunca se abre ni se confirma el borrado de la copia que se queda', async () => {
	const documento = crearDocumento();
	await conEntornoFalsoAsync(documento, async () => {
		const almacen = crearAlmacen({ filas: filasPorDefecto() });
		let llamadas = 0;
		const fetchFalso = async () => {
			llamadas++;
			return { ok: true, status: 200, text: async () => JSON.stringify({ entries: [] }) };
		};
		const { montada, contenido } = montar(almacen, { fetch: fetchFalso });
		const recomendada = montada.versions[0];
		assert.equal(recomendada.media_id, 'mv1');
		montada.abrirDialogo(recomendada, null, null);
		assert.equal(montada.dialogo, null);
		assert.equal(buscarModal(documento), null);

		const boton = buscarEnArbol(contenido, (n) => n.tagName === 'BUTTON' && /Borrar esta copia/.test(n.textContent));
		boton.click();
		let modal = buscarModal(documento);
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Continuar').click();
		modal = buscarModal(documento);
		montada.dialogo.version = recomendada;
		buscarEnArbol(modal, (n) => n.tagName === 'BUTTON' && n.textContent === 'Borrar definitivamente').click();
		await tick();
		await tick();
		assert.equal(llamadas, 0);
		montada.desmontar();
	});
});
