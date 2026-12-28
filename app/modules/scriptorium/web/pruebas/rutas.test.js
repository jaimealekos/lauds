import test from 'node:test';
import assert from 'node:assert/strict';
import { analizarRuta } from '../js/rutas.js';

test('rutas de scriptorium: compresión', () => {
	assert.deepEqual(analizarRuta('/compresion'), { nombre: 'compresion' });
	assert.equal(analizarRuta('/estado'), null);
});
