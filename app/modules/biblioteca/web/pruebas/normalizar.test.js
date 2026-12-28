import test from 'node:test';
import assert from 'node:assert/strict';
import { fnv32a, normalizar } from '../js/datos/normalizar.js';

test('normalizar pasa a minúsculas, quita diacríticos y colapsa espacios', () => {
	assert.equal(normalizar('  El   ÁRBOL\tNiño  '), 'el arbol nino');
	assert.equal(normalizar('Café—Über'), 'cafe—uber');
	assert.equal(normalizar(null), '');
	assert.equal(normalizar(undefined), '');
});

test('fnv32a coincide con Go en los valores fijados', () => {
	assert.equal(fnv32a('plex:item:1'), 938097184);
	assert.equal(fnv32a('Árbol'), 1560379978);
	assert.equal(fnv32a(''), 2166136261);
	const grande = fnv32a('un texto más largo para probar el desbordamiento');
	assert.ok(grande >= 0 && grande <= 0xffffffff);
});
