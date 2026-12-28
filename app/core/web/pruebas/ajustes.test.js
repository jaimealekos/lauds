import test from 'node:test';
import assert from 'node:assert/strict';
import { montarAjustes } from '../js/vistas/ajustes.js';
import { NodoFalso, buscarEnArbol, conEntornoFalso, crearDocumento } from './ayuda-dom.js';

function crearVentana(guardada = null) {
	const almacen = new Map(guardada ? [['lauds.apariencia', guardada]] : []);
	return {
		localStorage: { getItem: (clave) => almacen.get(clave) ?? null, setItem: (clave, valor) => almacen.set(clave, valor) },
	};
}

test('ajustes: muestra los idiomas, guarda con PUT y aplica el idioma en caliente', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const peticiones = [];
		const cambiados = [];
		const ctx = {
			documento,
			ventana: crearVentana(),
			idioma: 'es',
			idiomas: [
				{ code: 'es', name: 'Español', dir: 'ltr', complete: 1 },
				{ code: 'pt', name: 'Português', dir: 'ltr', complete: 0.5 },
			],
			t: (clave, parametros = {}) => {
				const textos = {
					'core.ajustes.titulo': 'Ajustes',
					'core.ajustes.idioma': 'Idioma',
					'core.ajustes.guardar': 'Guardar',
					'core.ajustes.guardando': 'Guardando…',
					'core.ajustes.guardado': 'Idioma guardado',
					'core.ajustes.incompleto': '{porcentaje} % traducido',
				};
				return String(textos[clave] || clave).replace(/\{([A-Za-z0-9_]+)\}/g, (_, n) => String(parametros[n] ?? ''));
			},
			api: {
				async peticion(ruta, opciones) {
					peticiones.push({ ruta, opciones });
					return { language: opciones.cuerpo.language };
				},
			},
			async cambiarIdioma(codigo) { cambiados.push(codigo); },
			tostar: () => {},
		};
		const contenedor = new NodoFalso('div');
		const vista = montarAjustes({ contenedor, ctx });
		const selector = buscarEnArbol(contenedor, (n) => n.tagName === 'SELECT');
		assert.ok(selector);
		const opciones = selector.children.map((n) => n.textContent);
		assert.deepEqual(opciones, ['Español', 'Português (50 % traducido)']);
		selector.value = 'pt';
		const formulario = buscarEnArbol(contenedor, (n) => n.tagName === 'FORM');
		formulario.dispatch('submit', { preventDefault() {} });
		await new Promise((r) => setTimeout(r, 0));
		assert.deepEqual(peticiones, [{
			ruta: '/api/core/settings',
			opciones: { metodo: 'PUT', cuerpo: { language: 'pt' } },
		}]);
		assert.deepEqual(cambiados, ['pt']);
		vista.desmontar();
	});
});

test('ajustes: pinta el hueco ajustes.secciones y lo limpia al desmontar', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const pintados = [];
		const limpiados = [];
		const ctx = {
			documento,
			ventana: crearVentana(),
			t: (clave) => 'core.ajustes.titulo' === clave ? 'Ajustes' : clave,
			idiomas: [],
			api: { async peticion() { return {}; } },
			huecos: {
				pintar(nombre, contenedor, datos) {
					pintados.push({ nombre, contenedor, datos });
				},
				limpiar(contenedor) {
					limpiados.push(contenedor);
				},
			},
		};
		const contenedor = new NodoFalso('div');
		const vista = montarAjustes({ contenedor, ctx });
		const modulos = buscarEnArbol(contenedor, (n) => n.tagName === 'DIV'
			&& String(n.className).includes('ajustes-modulos'));
		assert.ok(modulos);
		assert.equal(pintados.length, 1);
		assert.equal(pintados[0].nombre, 'ajustes.secciones');
		assert.equal(pintados[0].contenedor, modulos);
		assert.deepEqual(pintados[0].datos, {});
		const raiz = buscarEnArbol(contenedor, (n) => String(n.className).includes('ajustes'));
		const formulario = buscarEnArbol(contenedor, (n) => n.tagName === 'FORM');
		assert.ok(raiz.children.indexOf(modulos) > raiz.children.indexOf(formulario));
		vista.desmontar();
		assert.deepEqual(limpiados, [modulos]);
	});
});

test('ajustes: sin huecos no pinta el contenedor de módulos', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const ctx = {
			documento,
			ventana: crearVentana(),
			t: (clave) => clave,
			idiomas: [],
			api: { async peticion() { return {}; } },
		};
		const contenedor = new NodoFalso('div');
		const vista = montarAjustes({ contenedor, ctx });
		assert.equal(buscarEnArbol(contenedor, (n) => String(n.className).includes('ajustes-modulos')), null);
		vista.desmontar();
	});
});

test('ajustes: si falla el cambio de idioma muestra el error y deja guardar de nuevo', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const ctx = {
			documento,
			ventana: crearVentana(),
			idioma: 'es',
			idiomas: [
				{ code: 'es', name: 'Español', dir: 'ltr', complete: 1 },
				{ code: 'en', name: 'English', dir: 'ltr', complete: 1 },
			],
			t: (clave, parametros = {}) => (clave === 'core.ajustes.error' ? `Error: ${parametros.error}` : clave),
			api: { async peticion() { return {}; } },
			async cambiarIdioma() { throw new Error('textos no disponibles'); },
			tostar: () => {},
		};
		const contenedor = new NodoFalso('div');
		const vista = montarAjustes({ contenedor, ctx });
		buscarEnArbol(contenedor, (n) => n.tagName === 'SELECT').value = 'en';
		buscarEnArbol(contenedor, (n) => n.tagName === 'FORM').dispatch('submit', { preventDefault() {} });
		await new Promise((r) => setTimeout(r, 0));
		const error = buscarEnArbol(contenedor, (n) => n.className === 'error-accion');
		assert.equal(error.hidden, false);
		assert.match(error.textContent, /textos no disponibles/);
		const boton = buscarEnArbol(contenedor, (n) => n.tagName === 'BUTTON');
		assert.equal(boton.disabled, false);
		vista.desmontar();
	});
});

test('ajustes: el selector de apariencia marca la opción guardada', async () => {
	const documento = crearDocumento();
	await conEntornoFalso(documento, async () => {
		const contenedor = new NodoFalso('div');
		const ctx = { documento, ventana: crearVentana('dia'), t: (clave) => clave, idiomas: [], api: { async peticion() { return {}; } } };
		const vista = montarAjustes({ contenedor, ctx });
		const marcada = buscarEnArbol(contenedor, (n) => n.tagName === 'INPUT' && n.name === 'apariencia' && n.checked);
		assert.equal(marcada.value, 'dia');
		vista.desmontar();
	});
});
