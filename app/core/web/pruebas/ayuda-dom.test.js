import test from 'node:test';
import assert from 'node:assert/strict';
import { NodoFalso } from './ayuda-dom.js';

test('nodo falso: las medidas de maquetación son de solo lectura y se fijan con definirMedidas', () => {
	const nodo = new NodoFalso('div');
	for (const propiedad of ['clientWidth', 'clientHeight', 'offsetHeight', 'scrollHeight']) {
		assert.throws(() => {
			nodo[propiedad] = 100;
		}, TypeError);
	}
	nodo.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
	assert.equal(nodo.clientWidth, 1193);
	assert.equal(nodo.clientHeight, 800);
	assert.equal(nodo.scrollHeight, 3000);
});
