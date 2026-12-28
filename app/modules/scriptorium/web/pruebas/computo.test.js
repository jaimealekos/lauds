import test from 'node:test';
import assert from 'node:assert/strict';
import { aportarComputo } from '../js/computo.js';
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxBase = ctxPrueba({ modulos: ['scriptorium'] });

function copia(valor) {
	return valor === undefined ? undefined : JSON.parse(JSON.stringify(valor));
}

async function asentar() {
	for (let i = 0; i < 6; i++) await new Promise((resolve) => setTimeout(resolve, 0));
}

function crearApi(opciones = {}) {
	const estado = {
		config: copia(opciones.config || {
			mode: 'station',
			url: 'http://192.168.1.20:8099',
			has_token: true,
		}),
		llamadas: [],
		puts: [],
		tests: [],
		errorGet: opciones.errorGet || null,
		errorPut: opciones.errorPut || null,
		errorTest: opciones.errorTest || null,
		testRespuesta: opciones.testRespuesta || {
			ok: true,
			paused: false,
			reason: '',
			gpu: 'NVIDIA GeForce RTX 3070',
		},
		diferirPut: false,
		resolverPut: null,
	};
	const api = {
		async peticion(ruta, opcionesPeticion = {}) {
			const metodo = opcionesPeticion.metodo || 'GET';
			const cuerpo = copia(opcionesPeticion.cuerpo);
			estado.llamadas.push({ ruta, metodo, cuerpo });
			if (ruta === '/api/scriptorium/compute' && metodo === 'GET') {
				if (estado.errorGet) throw estado.errorGet;
				if (opciones.peticionGet) return opciones.peticionGet();
				return copia(estado.config);
			}
			if (ruta === '/api/scriptorium/compute' && metodo === 'PUT') {
				if (estado.errorPut) throw estado.errorPut;
				estado.puts.push(cuerpo);
				const respuesta = cuerpo.mode === 'station'
					? {
						mode: 'station',
						url: cuerpo.url,
						has_token: Boolean(estado.config.has_token || cuerpo.token),
						station_url: estado.config.station_url || '',
					}
					: { ...estado.config, mode: 'server' };
				if (estado.diferirPut) {
					return new Promise((resolve) => {
						estado.resolverPut = () => resolve(copia(respuesta));
					});
				}
				estado.config = respuesta;
				return copia(respuesta);
			}
			if (ruta === '/api/scriptorium/compute/test' && metodo === 'POST') {
				if (estado.errorTest) throw estado.errorTest;
				estado.tests.push(cuerpo);
				return copia(estado.testRespuesta);
			}
			throw new Error(`ruta inesperada: ${metodo} ${ruta}`);
		},
	};
	return { api, estado };
}

function montar(api, documento) {
	const contenedor = new NodoFalso('div');
	const ctx = { ...ctxBase, documento, api, tostar: () => {} };
	const form = aportarComputo(ctx);
	contenedor.appendChild(form);
	return { form, contenedor };
}

function radio(form, valor) {
	return buscarEnArbol(form, (n) => n.tagName === 'INPUT'
		&& n.type === 'radio' && n.value === valor);
}

function campo(form, tipo) {
	return buscarEnArbol(form, (n) => n.tagName === 'INPUT' && n.type === tipo);
}

function boton(form, texto) {
	return buscarEnArbol(form, (n) => n.tagName === 'BUTTON' && n.textContent === texto);
}

function errorDe(form) {
	return buscarEnArbol(form, (n) => String(n.className).includes('error-accion'));
}

test('computo: mientras llega el GET está desactivado y luego pinta y habilita', async () => {
	const documento = crearDocumento();
	let resolver;
	const peticionGet = () => new Promise((resolve) => { resolver = resolve; });
	const { api } = crearApi({ peticionGet });
	const { form } = montar(api, documento);

	assert.equal(form.tagName, 'FORM');
	assert.ok(String(form.className).includes('ajustes-form'));
	const titulo = buscarEnArbol(form, (n) => n.tagName === 'H2');
	assert.ok(titulo);
	assert.ok(String(titulo.className).includes('rotulo'));
	assert.equal(titulo.textContent, 'Compresión');
	const legend = buscarEnArbol(form, (n) => n.tagName === 'LEGEND');
	assert.equal(legend.textContent, 'Dónde se calcula');
	assert.ok(form.textContent.includes('Usar computación del servidor'));
	assert.ok(form.textContent.includes('Comprime con el procesador de la máquina donde corre lauds.'));
	assert.ok(form.textContent.includes('Usar estación en otra máquina'));
	assert.ok(form.textContent.includes('Si la estación está en pausa o apagada, sigue el servidor.'));

	assert.equal(form.disabled, true);
	assert.equal(radio(form, 'server').disabled, true);
	assert.equal(radio(form, 'station').disabled, true);
	assert.equal(campo(form, 'url').disabled, true);
	assert.equal(campo(form, 'password').disabled, true);
	assert.equal(boton(form, 'Probar conexión').disabled, true);
	assert.equal(boton(form, 'Guardar').disabled, true);

	resolver({
		mode: 'station',
		url: 'http://192.168.1.20:8099',
		has_token: true,
	});
	await asentar();

	assert.equal(form.disabled, false);
	assert.equal(radio(form, 'station').checked, true);
	assert.equal(radio(form, 'server').checked, false);
	const url = campo(form, 'url');
	assert.equal(url.value, 'http://192.168.1.20:8099');
	assert.equal(url.getAttribute('placeholder'), 'http://192.168.1.20:8099');
	const token = campo(form, 'password');
	assert.equal(token.value, '');
	assert.equal(token.getAttribute('autocomplete'), 'off');
	assert.equal(token.getAttribute('placeholder'), 'Guardado: escribe otro para cambiarlo');
	const camposEstacion = buscarEnArbol(form, (n) => n.className === 'ajustes-estacion');
	assert.equal(camposEstacion.hidden, false);
	const estado = buscarEnArbol(form, (n) => n.getAttribute('role') === 'status');
	assert.ok(estado);
	assert.equal(boton(form, 'Probar conexión').disabled, false);
	assert.equal(boton(form, 'Guardar').disabled, false);
});

test('computo: el radio enseña u oculta los campos de estación', async () => {
	const documento = crearDocumento();
	const { api } = crearApi();
	const { form } = montar(api, documento);
	await asentar();
	const camposEstacion = buscarEnArbol(form, (n) => n.className === 'ajustes-estacion');
	assert.equal(camposEstacion.hidden, false);

	const servidor = radio(form, 'server');
	const estacion = radio(form, 'station');
	servidor.checked = true;
	estacion.checked = false;
	servidor.dispatch('change', { target: servidor });
	assert.equal(camposEstacion.hidden, true);

	estacion.checked = true;
	servidor.checked = false;
	estacion.dispatch('change', { target: estacion });
	assert.equal(camposEstacion.hidden, false);
});

test('computo: Probar manda lo escrito y enseña conectada, en pausa o el error', async () => {
	const documento = crearDocumento();
	const { api, estado } = crearApi();
	const { form } = montar(api, documento);
	await asentar();
	const url = campo(form, 'url');
	const token = campo(form, 'password');
	url.value = 'http://192.168.1.50:8099';
	token.value = 'tok-nuevo';
	const probar = boton(form, 'Probar conexión');
	const resultado = buscarEnArbol(form, (n) => n.getAttribute('role') === 'status');

	probar.click();
	await asentar();
	assert.deepEqual(estado.tests, [{
		url: 'http://192.168.1.50:8099',
		token: 'tok-nuevo',
	}]);
	assert.equal(resultado.textContent, 'Conectada: NVIDIA GeForce RTX 3070');

	estado.testRespuesta = {
		ok: true,
		paused: true,
		reason: 'Adobe Premiere Pro abierto',
		gpu: 'NVIDIA GeForce RTX 3070',
	};
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'Conectada, en pausa: Adobe Premiere Pro abierto');

	estado.testRespuesta = { ok: false, error: 'token rechazado' };
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'token rechazado');

	estado.errorTest = new Error('la estación no responde');
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'la estación no responde');
	assert.equal(probar.disabled, false);
});

test('computo: Guardar manda lo escrito, guarda estados, vacía el token y enseña el error', async () => {
	const documento = crearDocumento();
	const { api, estado } = crearApi({
		config: { mode: 'station', url: 'http://192.168.1.20:8099', has_token: false },
	});
	const { form } = montar(api, documento);
	await asentar();
	const url = campo(form, 'url');
	const token = campo(form, 'password');
	const guardar = boton(form, 'Guardar');
	const estadoEl = buscarEnArbol(form, (n) => String(n.className).includes('ajustes-estado'));
	const error = errorDe(form);

	url.value = 'http://192.168.1.60:8099';
	token.value = 'tok-guardar';
	estado.diferirPut = true;
	form.dispatch('submit', { preventDefault() {} });
	assert.equal(estadoEl.textContent, 'Guardando…');
	assert.equal(guardar.disabled, true);
	await asentar();
	assert.deepEqual(estado.puts, [{
		mode: 'station',
		url: 'http://192.168.1.60:8099',
		token: 'tok-guardar',
	}]);
	estado.resolverPut();
	await asentar();
	assert.equal(estadoEl.textContent, 'Guardado');
	assert.equal(guardar.disabled, false);
	assert.equal(token.value, '');
	assert.equal(token.getAttribute('placeholder'), 'Guardado: escribe otro para cambiarlo');
	assert.equal(error.hidden, true);

	estado.diferirPut = false;
	estado.errorPut = new Error('token rechazado');
	token.value = 'otro-malo';
	form.dispatch('submit', { preventDefault() {} });
	await asentar();
	assert.equal(error.hidden, false);
	assert.match(error.textContent, /token rechazado/);
	assert.equal(guardar.disabled, false);
	assert.equal(estadoEl.textContent, '');
});

test('computo: si falla el GET enseña el error y deja el formulario desactivado', async () => {
	const documento = crearDocumento();
	const { api } = crearApi({ errorGet: new Error('sin red') });
	const { form } = montar(api, documento);
	await asentar();
	assert.equal(form.disabled, true);
	assert.equal(radio(form, 'station').disabled, true);
	const error = errorDe(form);
	assert.equal(error.hidden, false);
	assert.match(error.textContent, /sin red/);
});

test('computo: editar la dirección descarta el resultado de la prueba, también si llega tarde', async () => {
	const documento = crearDocumento();
	const { api } = crearApi();
	let responder;
	const pedir = api.peticion;
	api.peticion = (ruta, opciones) => (ruta.endsWith('/test')
		? new Promise((resolve) => { responder = resolve; })
		: pedir(ruta, opciones));
	const { form } = montar(api, documento);
	await asentar();
	const resultado = buscarEnArbol(form, (n) => String(n.className).includes('ajustes-resultado'));
	boton(form, 'Probar conexión').click();
	campo(form, 'url').value = 'http://otra:8099';
	campo(form, 'url').dispatch('input', {});
	responder({ ok: true, paused: false, reason: '', gpu: 'RTX' });
	await asentar();
	assert.equal(resultado.textContent, '');
	assert.equal(boton(form, 'Probar conexión').disabled, false);
});

test('computo: desmontar con la carga pendiente no toca el formulario ni avisa', async () => {
	const documento = crearDocumento();
	let resolver;
	const { api } = crearApi({ peticionGet: () => new Promise((resolve) => { resolver = resolve; }) });
	const { form } = montar(api, documento);
	form._desmontar();
	resolver({ mode: 'station', url: 'http://x:1', has_token: true });
	await asentar();
	assert.equal(campo(form, 'url').value || '', '');
	assert.equal(radio(form, 'server').disabled, true);
});

test('computo: enlace de descarga solo con http o https', async () => {
	const documento = crearDocumento();
	const { api } = crearApi({
		config: {
			mode: 'station',
			url: 'http://192.168.1.20:8099',
			has_token: true,
			station_url: 'https://estacion.example/descarga',
		},
	});
	const { form } = montar(api, documento);
	await asentar();
	const enlace = buscarEnArbol(form, (n) => n.tagName === 'A' && String(n.className).includes('ajustes-enlace'));
	assert.ok(enlace);
	assert.equal(enlace.textContent, 'Descargar la estación');
	assert.equal(enlace.getAttribute('href'), 'https://estacion.example/descarga');
	assert.equal(enlace.getAttribute('target'), '_blank');
	assert.equal(enlace.getAttribute('rel'), 'noopener noreferrer');

	const documentoMalo = crearDocumento();
	const { api: apiMalo } = crearApi({
		config: {
			mode: 'station',
			url: 'http://192.168.1.20:8099',
			has_token: true,
			station_url: 'javascript:alert(1)',
		},
	});
	const { form: formMalo } = montar(apiMalo, documentoMalo);
	await asentar();
	assert.equal(buscarEnArbol(formMalo, (n) => n.tagName === 'A'), null);

	const documentoFtp = crearDocumento();
	const { api: apiFtp } = crearApi({
		config: {
			mode: 'station',
			url: 'http://192.168.1.20:8099',
			has_token: true,
			station_url: 'ftp://estacion.example/descarga',
		},
	});
	const { form: formFtp } = montar(apiFtp, documentoFtp);
	await asentar();
	assert.equal(buscarEnArbol(formFtp, (n) => n.tagName === 'A'), null);
});

test('computo: cada issue cambia el texto del resultado', async () => {
	const documento = crearDocumento();
	const { api, estado } = crearApi();
	const { form } = montar(api, documento);
	await asentar();
	const probar = boton(form, 'Probar conexión');
	const resultado = buscarEnArbol(form, (n) => n.getAttribute('role') === 'status');

	estado.testRespuesta = {
		ok: true,
		paused: false,
		reason: '',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: 'no_ffmpeg',
		issue_detail: 'ffmpeg no está instalado',
		folders: [],
	};
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'Responde, pero no puede comprimir: ffmpeg no está instalado');

	estado.testRespuesta = {
		ok: true,
		paused: false,
		reason: '',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: 'no_ffmpeg',
		issue_detail: '',
		folders: [],
	};
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'Responde, pero no puede comprimir');

	estado.testRespuesta = {
		ok: true,
		paused: false,
		reason: '',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: 'no_nvenc',
		issue_detail: '',
		folders: [],
	};
	probar.click();
	await asentar();
	assert.equal(resultado.textContent,
		'Responde, pero no encuentra una tarjeta NVIDIA con NVENC, y sin ella lauds comprime en el servidor.');

	estado.testRespuesta = {
		ok: true,
		paused: true,
		reason: 'Adobe Premiere Pro abierto',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: 'folders',
		issue_detail: '',
		folders: [{ path: '/volume1/Pelis', state: 'missing', reason: '' }],
	};
	probar.click();
	await asentar();
	assert.equal(resultado.textContent, 'Responde, pero no ve todas las carpetas que lauds necesita:');
});

test('computo: lista de carpetas con estados, oculta sin carpetas y se vacía al editar', async () => {
	const documento = crearDocumento();
	const { api, estado } = crearApi();
	const { form } = montar(api, documento);
	await asentar();
	const probar = boton(form, 'Probar conexión');
	const resultado = buscarEnArbol(form, (n) => n.getAttribute('role') === 'status');
	const lista = buscarEnArbol(form, (n) => n.tagName === 'UL' && String(n.className).includes('ajustes-carpetas'));
	assert.ok(lista);
	assert.equal(lista.hidden, true);

	estado.testRespuesta = {
		ok: true,
		paused: false,
		reason: '',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: 'folders',
		issue_detail: '',
		folders: [
			{ path: '/volume1/Pelis', state: 'ok', reason: '' },
			{ path: '/volume1/Series', state: 'unreachable', reason: 'permiso denegado' },
			{ path: '/volume1/Musica', state: 'missing', reason: '' },
			{ path: '/volume1/Otras', state: 'unknown', reason: '' },
		],
	};
	probar.click();
	await asentar();
	assert.equal(lista.hidden, false);
	assert.equal(lista.children.length, 4);
	const esperados = [
		['/volume1/Pelis', 'ok', 'la ve'],
		['/volume1/Series', 'unreachable', 'no llega: permiso denegado'],
		['/volume1/Musica', 'missing', 'sin compartir'],
		['/volume1/Otras', 'unknown', 'esta versión de la estación no lo dice'],
	];
	esperados.forEach(([ruta, valorEstado, texto], indice) => {
		const fila = lista.children[indice];
		assert.equal(fila.getAttribute('data-estado'), valorEstado);
		const code = buscarEnArbol(fila, (n) => n.tagName === 'CODE');
		assert.equal(code.textContent, ruta);
		assert.ok(fila.textContent.includes(texto));
	});

	campo(form, 'url').dispatch('input', {});
	assert.equal(lista.hidden, true);
	assert.equal(lista.children.length, 0);
	assert.equal(resultado.textContent, '');

	probar.click();
	await asentar();
	assert.equal(lista.hidden, false);
	assert.equal(lista.children.length, 4);
	campo(form, 'password').dispatch('input', {});
	assert.equal(lista.hidden, true);
	assert.equal(lista.children.length, 0);
	assert.equal(resultado.textContent, '');

	estado.testRespuesta = {
		ok: true,
		paused: false,
		reason: '',
		gpu: 'NVIDIA GeForce RTX 3070',
		issue: '',
		issue_detail: '',
		folders: [],
	};
	probar.click();
	await asentar();
	assert.equal(lista.hidden, true);
	assert.equal(lista.children.length, 0);
	assert.equal(resultado.textContent, 'Conectada: NVIDIA GeForce RTX 3070');
});
