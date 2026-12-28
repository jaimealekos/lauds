import test from 'node:test';
import assert from 'node:assert/strict';
import { crearApi } from '../js/api.js';

test('api: el tiempo agotado se distingue por su tipo, no por el texto', async () => {
	const api = crearApi({
		fetch: () => new Promise(() => {}),
		tiempoLimite: 5,
	});
	await assert.rejects(
		api.estado(),
		(error) => error.tipo === 'tiempo_agotado' && error.message.includes('no responde'),
	);
});

test('api: un fallo de conexión se envuelve con su motivo y no expone el método genérico', async () => {
	const api = crearApi({
		fetch: () => Promise.reject(new Error('red caída')),
	});
	await assert.rejects(
		api.estado(),
		(error) => error.tipo === undefined && error.message.includes('red caída'),
	);
	assert.equal(typeof api.compresion, 'undefined');
});
