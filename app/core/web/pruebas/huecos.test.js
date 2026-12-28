import test from 'node:test';
import assert from 'node:assert/strict';
import { crearHuecos } from '../js/huecos.js';
import { NodoFalso } from './ayuda-dom.js';

test('huecos: pinta las aportaciones en orden de módulo', () => {
	const ctx = {};
	const huecos = crearHuecos(() => ctx);
	huecos.registrar('uno', { hueco: (c, datos) => {
		const nodo = new NodoFalso('span');
		nodo.textContent = `uno:${datos.n}`;
		return nodo;
	} });
	huecos.registrar('dos', { hueco: () => {
		const nodo = new NodoFalso('span');
		nodo.textContent = 'dos';
		return nodo;
	} });
	const contenedor = new NodoFalso('div');
	huecos.pintar('hueco', contenedor, { n: 7 });
	assert.deepEqual(contenedor.children.map((n) => n.textContent), ['uno:7', 'dos']);
});

test('huecos: una aportación que lanza no rompe las demás y se registra', (t) => {
	const error = t.mock.method(console, 'error', () => {});
	const huecos = crearHuecos(() => ({}));
	huecos.registrar('malo', { hueco: () => { throw new Error('vaya'); } });
	huecos.registrar('bueno', { hueco: () => {
		const nodo = new NodoFalso('span');
		nodo.textContent = 'sigo';
		return nodo;
	} });
	const contenedor = new NodoFalso('div');
	huecos.pintar('hueco', contenedor, {});
	assert.deepEqual(contenedor.children.map((n) => n.textContent), ['sigo']);
	assert.equal(error.mock.callCount(), 1);
	assert.match(String(error.mock.calls[0].arguments[0]), /malo/);
});

test('huecos: al repintar desmonta los nodos anteriores y limpia', (t) => {
	t.mock.method(console, 'error', () => {});
	const huecos = crearHuecos(() => ({}));
	let desmontado = 0;
	huecos.registrar('uno', { hueco: () => {
		const nodo = new NodoFalso('span');
		nodo.textContent = 'viejo';
		nodo._desmontar = () => { desmontado++; };
		return nodo;
	} });
	const contenedor = new NodoFalso('div');
	huecos.pintar('hueco', contenedor, {});
	assert.equal(contenedor.children.length, 1);
	huecos.pintar('hueco', contenedor, {});
	assert.equal(desmontado, 1);
	huecos.limpiar(contenedor);
	assert.equal(desmontado, 2);
	assert.equal(contenedor.children.length, 0);
});

test('huecos: repintar el mismo hueco con el mismo elemento actualiza sin desmontar', () => {
	const huecos = crearHuecos(() => ({}));
	let llamadas = 0;
	let desmontados = 0;
	const actualizaciones = [];
	let primerNodo = null;
	huecos.registrar('uno', { hueco: () => {
		llamadas++;
		const nodo = new NodoFalso('span');
		nodo.textContent = 'v1';
		nodo._actualizar = (datos) => {
			actualizaciones.push(datos);
			nodo.textContent = `v${datos.n}`;
		};
		nodo._desmontar = () => { desmontados++; };
		if (!primerNodo) primerNodo = nodo;
		return nodo;
	} });
	const contenedor = new NodoFalso('div');
	huecos.pintar('hueco', contenedor, { id: 'a', n: 1 });
	assert.equal(contenedor.children[0], primerNodo);
	huecos.pintar('hueco', contenedor, { id: 'a', n: 2 });
	assert.equal(llamadas, 1);
	assert.equal(desmontados, 0);
	assert.equal(contenedor.children.length, 1);
	assert.equal(contenedor.children[0], primerNodo);
	assert.equal(primerNodo.textContent, 'v2');
	assert.equal(actualizaciones.length, 1);
	assert.equal(actualizaciones[0].n, 2);
	huecos.pintar('hueco', contenedor, { id: 'b', n: 3 });
	assert.equal(llamadas, 2);
	assert.equal(desmontados, 1);
	assert.notEqual(contenedor.children[0], primerNodo);
});

test('huecos: con el mismo elemento pero sin _actualizar se desmonta y se vuelve a crear', (t) => {
	t.mock.method(console, 'error', () => {});
	const huecos = crearHuecos(() => ({}));
	let llamadas = 0;
	let desmontados = 0;
	huecos.registrar('uno', { hueco: () => {
		llamadas++;
		const nodo = new NodoFalso('span');
		nodo._desmontar = () => { desmontados++; };
		return nodo;
	} });
	const contenedor = new NodoFalso('div');
	huecos.pintar('hueco', contenedor, { id: 'a' });
	huecos.pintar('hueco', contenedor, { id: 'a' });
	assert.equal(llamadas, 2);
	assert.equal(desmontados, 1);
	assert.equal(contenedor.children.length, 1);
});
