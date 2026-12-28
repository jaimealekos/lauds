import test from 'node:test';
import assert from 'node:assert/strict';
import { Linea } from '../js/reproductor/linea.js';

test('línea en restart: base, ahora y saltos locales o con reinicio', () => {
	const linea = new Linea({ duracionMs: 600000, seek: 'restart' });
	const inicio = linea.saltar(60000, []);
	assert.deepEqual(inicio, { tipo: 'reinicio', startMs: 60000 });
	assert.equal(linea.base(), 60000);
	assert.equal(linea.ahora(5), 65000);
	assert.deepEqual(linea.saltar(70000, [[0, 20]]), { tipo: 'local', currentTime: 10 });
	assert.deepEqual(linea.saltar(200000, [[0, 20]]), { tipo: 'reinicio', startMs: 200000 });
	assert.equal(linea.base(), 200000);
	assert.deepEqual(linea.saltar(-50000, []), { tipo: 'reinicio', startMs: 0 });
	assert.equal(linea.base(), 0);
	assert.deepEqual(linea.saltar(9999999, []), { tipo: 'reinicio', startMs: 599000 });
});

test('línea en native: siempre local y acotada a la duración', () => {
	const linea = new Linea({ duracionMs: 120000, seek: 'native' });
	assert.equal(linea.base(), 0);
	assert.equal(linea.ahora(12), 12000);
	assert.deepEqual(linea.saltar(30000, []), { tipo: 'local', currentTime: 30 });
	assert.deepEqual(linea.saltar(-10, []), { tipo: 'local', currentTime: 0 });
	assert.deepEqual(linea.saltar(500000, []), { tipo: 'local', currentTime: 119 });
});

test('línea en restart: un destino con decimales se pide en milisegundos enteros', () => {
	const linea = new Linea({ duracionMs: 600000, seek: 'restart' });
	assert.deepEqual(linea.saltar(10345.678, []), { tipo: 'reinicio', startMs: 10346 });
	assert.equal(linea.base(), 10346);
});
