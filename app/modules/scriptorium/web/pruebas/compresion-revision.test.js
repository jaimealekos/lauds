import test from 'node:test';
import assert from 'node:assert/strict';
import { montarCompresion } from '../js/vistas/compresion.js';
import { NodoFalso, buscarEnArbol, crearDocumento } from '../../../../core/web/pruebas/ayuda-dom.js';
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

function crearAlmacenamientoFalso() {
	const datos = new Map();
	return {
		getItem(llave) { return datos.has(llave) ? datos.get(llave) : null; },
		setItem(llave, valor) { datos.set(llave, String(valor)); },
		removeItem(llave) { datos.delete(llave); },
	};
}

async function asentar() {
	for (let i = 0; i < 4; i++) await new Promise((resolve) => setTimeout(resolve, 0));
}

function crearApi(opciones = {}) {
	const estado = {
		trabajos: Array.isArray(opciones.trabajos) ? opciones.trabajos.slice() : [],
		papelera: Array.isArray(opciones.papelera) ? opciones.papelera.slice() : [],
		llamadas: [],
		vecesTrabajos: 0,
		vecesPapelera: 0,
	};
	const api = {
		candidatos: async () => ({
			total: 0,
			total_saving_bytes: 0,
			total_encode_seconds: 0,
			candidates: [],
		}),
		trabajos: async () => {
			estado.vecesTrabajos++;
			return estado.trabajos.slice();
		},
		peticion: async (ruta, opcionesPeticion = {}) => {
			const metodo = opcionesPeticion.metodo || 'GET';
			estado.llamadas.push({ ruta, metodo, cuerpo: opcionesPeticion.cuerpo });
			if (typeof opciones.responder === 'function') {
				const respuesta = await opciones.responder(ruta, opcionesPeticion, estado);
				if (respuesta !== undefined) return respuesta;
			}
			if (ruta === '/api/scriptorium/engine/trash' && metodo === 'GET') {
				estado.vecesPapelera++;
				return estado.papelera.slice();
			}
			const aprobar = ruta.match(/\/api\/scriptorium\/engine\/jobs\/(\d+)\/approve$/);
			if (aprobar && metodo === 'POST') {
				estado.trabajos = estado.trabajos.filter((t) => t.id !== Number(aprobar[1]));
				return {};
			}
			const rechazar = ruta.match(/\/api\/scriptorium\/engine\/jobs\/(\d+)\/reject$/);
			if (rechazar && metodo === 'POST') {
				estado.trabajos = estado.trabajos.filter((t) => t.id !== Number(rechazar[1]));
				return {};
			}
			const restaurar = ruta.match(/\/api\/compression\/trash\/(\d+)\/restore$/);
			if (restaurar && metodo === 'POST') {
				estado.papelera = estado.papelera.filter((e) => e.id !== Number(restaurar[1]));
				return {};
			}
			return {};
		},
	};
	return { api, estado };
}

function montar({ ctx = ctxEspanol, api }) {
	const vista = crearVista();
	const contenido = new NodoFalso('div');
	const montada = montarCompresion({
		ctx,
		almacen: { estado: { red: 'conectado' } },
		ruta: { nombre: 'compresion' },
		vistaEl: vista,
		contenidoEl: contenido,
		armazon: null,
		navegar: () => {},
		api,
		almacenamiento: crearAlmacenamientoFalso(),
	});
	return { montada, contenido };
}

function conTostadas(ctx) {
	const tostadas = [];
	return {
		tostadas,
		ctx: {
			...ctx,
			tostar: (texto, error) => tostadas.push({ texto, error: Boolean(error) }),
		},
	};
}

function botonEn(raiz, texto) {
	return buscarEnArbol(raiz, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent === texto);
}

test('revisión: sin trabajos en revisión ni papelera la sección no aparece', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api } = crearApi();
		const { montada, contenido } = montar({ api });
		await asentar();
		const seccion = buscarEnArbol(contenido, (nodo) => nodo.className === 'comp-revision');
		assert.ok(seccion);
		assert.equal(seccion.hidden, true);
		assert.equal(seccion.textContent, '');
		assert.doesNotMatch(contenido.textContent, /Revisión y papelera/);
		montada.desmontar();
	});
});

test('revisión: un trabajo en revision se aprueba con POST y recarga trabajos y papelera', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { ctx, tostadas } = conTostadas(ctxEspanol);
		const { api, estado } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Película siete',
				tamano: 4000000000,
				tamano_nuevo: 1000000000,
			}],
		});
		const { montada, contenido } = montar({ ctx, api });
		await asentar();
		assert.match(contenido.textContent, /Revisión y papelera/);
		assert.match(contenido.textContent, /En revisión/);
		assert.match(contenido.textContent, /Película siete/);
		assert.match(contenido.textContent, /ahorra/);
		const aprobar = botonEn(contenido, 'Aprobar');
		const rechazar = botonEn(contenido, 'Rechazar');
		assert.ok(aprobar);
		assert.ok(rechazar);
		const trabajosAntes = estado.vecesTrabajos;
		const papeleraAntes = estado.vecesPapelera;
		aprobar.click();
		await asentar();
		const llamada = estado.llamadas.find((item) => item.ruta === '/api/scriptorium/engine/jobs/7/approve');
		assert.ok(llamada);
		assert.equal(llamada.metodo, 'POST');
		assert.ok(estado.vecesTrabajos > trabajosAntes);
		assert.ok(estado.vecesPapelera > papeleraAntes);
		assert.ok(tostadas.some((item) => item.texto === 'Trabajo aprobado.' && !item.error));
		montada.desmontar();
	});
});

test('revisión: rechazar confirmado envía reason y recarga', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Película siete',
				tamano: 4000000000,
				tamano_nuevo: 1000000000,
			}],
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		botonEn(contenido, 'Rechazar').click();
		const modal = buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal');
		assert.ok(modal);
		botonEn(modal, 'Rechazar').click();
		await asentar();
		const llamada = estado.llamadas.find((item) => item.ruta === '/api/scriptorium/engine/jobs/7/reject');
		assert.ok(llamada);
		assert.equal(llamada.metodo, 'POST');
		assert.deepEqual(llamada.cuerpo, { reason: 'rechazado desde la web' });
		montada.desmontar();
	});
});

test('revisión: rechazar cancelado no hace ninguna petición', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Película siete',
				tamano: 4000000000,
				tamano_nuevo: 1000000000,
			}],
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		botonEn(contenido, 'Rechazar').click();
		const modal = buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal');
		assert.ok(modal);
		botonEn(modal, 'Cancelar').click();
		await asentar();
		assert.equal(estado.llamadas.some((item) => item.ruta.endsWith('/reject')), false);
		assert.equal(buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal'), null);
		montada.desmontar();
	});
});

test('revisión: papelera muestra fecha y Deshacer llama a restore tras confirmar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const caducaEn = '2026-12-31T12:00:00+00:00';
		const { ctx, tostadas } = conTostadas(ctxEspanol);
		const { api, estado } = crearApi({
			papelera: [{
				id: 3,
				trabajo_id: 5,
				titulo: 'Película vieja',
				tamano: 3400000000,
				tamano_nuevo: 1000000000,
				movido_en: '2026-12-01T12:00:00+00:00',
				caduca_en: caducaEn,
			}],
		});
		const { montada, contenido } = montar({ ctx, api });
		await asentar();
		const fechaEsperada = new Intl.DateTimeFormat('es', {
			day: '2-digit',
			month: '2-digit',
			year: 'numeric',
		}).format(new Date(caducaEn));
		assert.match(contenido.textContent, /En la papelera/);
		assert.match(contenido.textContent, /Película vieja/);
		assert.match(contenido.textContent, /libera 3,2 GB/);
		assert.ok(contenido.textContent.includes(`se borra el ${fechaEsperada}`));
		botonEn(contenido, 'Deshacer').click();
		const modal = buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal');
		assert.ok(modal);
		assert.match(modal.textContent, /Vuelve el original y se borra el H\.265 que lo sustituyó\. Las horas de codificación se pierden\./);
		botonEn(modal, 'Deshacer').click();
		await asentar();
		const llamada = estado.llamadas.find((item) => item.ruta === '/api/scriptorium/engine/trash/3/restore');
		assert.ok(llamada);
		assert.equal(llamada.metodo, 'POST');
		assert.ok(tostadas.some((item) => item.texto === 'Original restaurado.' && !item.error));
		montada.desmontar();
	});
});

test('revisión: un 409 al deshacer se enseña tal cual en la tostada', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const originalError = console.error;
		console.error = () => {};
		try {
			const { ctx, tostadas } = conTostadas(ctxEspanol);
			const { api } = crearApi({
				papelera: [{
					id: 3,
					trabajo_id: 5,
					titulo: 'Película vieja',
					tamano: 3400000000,
					tamano_nuevo: 1000000000,
					movido_en: '2026-12-01T12:00:00+00:00',
					caduca_en: '2026-12-31T12:00:00+00:00',
				}],
				responder: (ruta) => {
					if (ruta.endsWith('/restore')) {
						const error = new Error('esa entrada ya no está en la papelera');
						error.status = 409;
						throw error;
					}
					return undefined;
				},
			});
			const { montada, contenido } = montar({ ctx, api });
			await asentar();
			botonEn(contenido, 'Deshacer').click();
			const modal = buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal');
			botonEn(modal, 'Deshacer').click();
			await asentar();
			assert.ok(tostadas.some((item) => item.texto === 'esa entrada ya no está en la papelera' && item.error));
			montada.desmontar();
		} finally {
			console.error = originalError;
		}
	});
});

test('revisión: un trabajo en sustituyendo se ve con etiqueta y sin botones', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api } = crearApi({
			trabajos: [{
				id: 9,
				estado: 'sustituyendo',
				titulo: 'Película nueve',
				tamano: 4000000000,
				tamano_nuevo: 1000000000,
			}],
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		const seccion = buscarEnArbol(contenido, (nodo) => nodo.className === 'comp-revision');
		assert.match(seccion.textContent, /Película nueve/);
		assert.match(seccion.textContent, /Sustituyendo/);
		assert.equal(botonEn(seccion, 'Aprobar'), null);
		assert.equal(botonEn(seccion, 'Rechazar'), null);
		montada.desmontar();
	});
});

test('revisión: textos en inglés con en.json', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const ctxIngles = ctxPrueba({ modulos: ['scriptorium'], idioma: 'en' });
		const { api } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Movie seven',
				tamano: 4000000000,
				tamano_nuevo: 1000000000,
			}],
			papelera: [{
				id: 3,
				trabajo_id: 5,
				titulo: 'Old movie',
				tamano: 3400000000,
				tamano_nuevo: 1000000000,
				movido_en: '2026-12-01T12:00:00+00:00',
				caduca_en: '2026-12-31T12:00:00+00:00',
			}],
		});
		const { montada, contenido } = montar({ ctx: ctxIngles, api });
		await asentar();
		assert.match(contenido.textContent, /Review and trash/);
		assert.match(contenido.textContent, /In review/);
		assert.match(contenido.textContent, /In the trash/);
		assert.ok(botonEn(contenido, 'Approve'));
		assert.ok(botonEn(contenido, 'Reject'));
		assert.ok(botonEn(contenido, 'Undo'));
		montada.desmontar();
	});
});

function contarVelos(documento) {
	return documento.body.children.filter((nodo) => nodo.className === 'modal-velo').length;
}

test('revisión: con una acción en curso el repintado deja los botones desactivados y otro clic no repite la petición', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		let resolver;
		const { api, estado } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Película siete',
				tamano_original: 4000000000,
				tamano_nuevo: 1000000000,
			}],
			responder: (ruta) => {
				if (ruta === '/api/scriptorium/engine/jobs/7/approve') {
					return new Promise((resolve) => { resolver = resolve; });
				}
				return undefined;
			},
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		botonEn(contenido, 'Aprobar').click();
		await asentar();
		assert.equal(typeof resolver, 'function');
		await montada.cargarTrabajos();
		const aprobar = botonEn(contenido, 'Aprobar');
		assert.equal(aprobar.disabled, true);
		aprobar.click();
		await asentar();
		const peticiones = estado.llamadas.filter((item) => item.ruta === '/api/scriptorium/engine/jobs/7/approve');
		assert.equal(peticiones.length, 1);
		resolver(undefined);
		await asentar();
		assert.equal(estado.llamadas.filter((item) => item.ruta === '/api/scriptorium/engine/jobs/7/approve').length, 1);
		montada.desmontar();
	});
});

test('revisión: segundo clic con la confirmación abierta no abre otro modal y al cancelar se puede reintentar', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const { api, estado } = crearApi({
			trabajos: [{
				id: 7,
				estado: 'revision',
				titulo: 'Película siete',
				tamano_original: 4000000000,
				tamano_nuevo: 1000000000,
			}],
			papelera: [{
				id: 3,
				trabajo_id: 5,
				titulo: 'Película vieja',
				tamano: 3400000000,
				tamano_nuevo: 1000000000,
				movido_en: '2026-12-01T12:00:00+00:00',
				caduca_en: '2026-12-31T12:00:00+00:00',
			}],
		});
		const { montada, contenido } = montar({ api });
		await asentar();
		botonEn(contenido, 'Rechazar').click();
		botonEn(contenido, 'Rechazar').click();
		assert.equal(contarVelos(documento), 1);
		botonEn(buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal'), 'Cancelar').click();
		await asentar();
		assert.equal(contarVelos(documento), 0);
		botonEn(contenido, 'Rechazar').click();
		assert.equal(contarVelos(documento), 1);
		botonEn(buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal'), 'Cancelar').click();
		await asentar();
		botonEn(contenido, 'Deshacer').click();
		botonEn(contenido, 'Deshacer').click();
		assert.equal(contarVelos(documento), 1);
		botonEn(buscarEnArbol(documento.body, (nodo) => nodo.className === 'modal'), 'Cancelar').click();
		await asentar();
		assert.equal(contarVelos(documento), 0);
		assert.equal(estado.llamadas.some((item) => item.metodo === 'POST'), false);
		montada.desmontar();
	});
});
