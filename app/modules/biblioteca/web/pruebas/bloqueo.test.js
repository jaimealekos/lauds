import test from 'node:test';
import assert from 'node:assert/strict';
import { afirmarLimite, conReintentos, ErrorBloqueo, LIMITE_MS } from './bloqueo.js';

test('afirmarLimite acepta el límite justo y rechaza lo que pasa de él', () => {
	afirmarLimite(LIMITE_MS, 'justo');
	assert.throws(() => afirmarLimite(LIMITE_MS + 0.1, 'pasado'), ErrorBloqueo);
});

test('conReintentos repite tras un bloqueo y da por buena la primera vez que pasa', async () => {
	let llamadas = 0;
	await conReintentos(async () => {
		llamadas++;
		if (llamadas < 3) afirmarLimite(LIMITE_MS + 5, 'ruido');
	})();
	assert.equal(llamadas, 3);
});

test('conReintentos falla si todos los intentos pasan del límite y dice cada medida', async () => {
	let llamadas = 0;
	await assert.rejects(conReintentos(async () => {
		llamadas++;
		afirmarLimite(LIMITE_MS + llamadas, 'lento');
	})(), (error) => error instanceof ErrorBloqueo && error.message.includes('3 intentos')
		&& error.message.includes(`${(LIMITE_MS + 3).toFixed(1)} ms`));
	assert.equal(llamadas, 3);
});

test('conReintentos no repite otros fallos', async () => {
	let llamadas = 0;
	await assert.rejects(conReintentos(async () => {
		llamadas++;
		assert.equal(1, 2);
	})(), { code: 'ERR_ASSERTION' });
	assert.equal(llamadas, 1);
});
