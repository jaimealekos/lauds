import test from 'node:test';
import assert from 'node:assert/strict';
import { trocear } from '../js/datos/troceo.js';

test('trocear procesa todo y nunca trabaja más de 8 ms sin ceder', async () => {
	const rendimientoOriginal = globalThis.performance;
	const planificadorOriginal = globalThis.scheduler;
	const reloj = { ahora: 0 };
	const rendiciones = [];
	let ultimaMarca = 0;
	globalThis.performance = { now: () => reloj.ahora };
	globalThis.scheduler = {
		postTask: async () => {
			rendiciones.push(reloj.ahora - ultimaMarca);
			ultimaMarca = reloj.ahora;
		},
		yield: async () => assert.fail('no debe ceder con scheduler.yield: adelanta el trabajo a las demás tareas'),
	};
	try {
		const lista = Array.from({ length: 25 }, (_, i) => i);
		const procesados = [];
		await trocear(lista, (valor) => {
			procesados.push(valor);
			reloj.ahora += 1;
		});
		assert.deepEqual(procesados, lista);
		assert.ok(rendiciones.length >= 1);
		for (const tramo of rendiciones) assert.ok(tramo <= 8, `tramo de ${tramo} ms`);
		const ultimoTramo = reloj.ahora - ultimaMarca;
		assert.ok(ultimoTramo <= 8, `último tramo de ${ultimoTramo} ms`);
	} finally {
		globalThis.performance = rendimientoOriginal;
		if (planificadorOriginal === undefined) delete globalThis.scheduler;
		else globalThis.scheduler = planificadorOriginal;
	}
});

test('trocear cede también sin scheduler.postTask', async () => {
	const planificadorOriginal = globalThis.scheduler;
	delete globalThis.scheduler;
	try {
		const lista = [1, 2, 3];
		const vistos = [];
		await trocear(lista, (valor) => vistos.push(valor));
		assert.deepEqual(vistos, lista);
		await trocear([], () => assert.fail('no debe llamar con lista vacía'));
	} finally {
		if (planificadorOriginal !== undefined) globalThis.scheduler = planificadorOriginal;
	}
});

test('trocear reparte el tramo de 8 ms entre troceos concurrentes', async () => {
	const rendimientoOriginal = globalThis.performance;
	const planificadorOriginal = globalThis.scheduler;
	const reloj = { ahora: 0 };
	const rendiciones = [];
	let ultimaMarca = 0;
	globalThis.performance = { now: () => reloj.ahora };
	globalThis.scheduler = {
		postTask: async () => {
			rendiciones.push(reloj.ahora - ultimaMarca);
			ultimaMarca = reloj.ahora;
		},
	};
	try {
		const listaA = Array.from({ length: 15 }, (_, i) => i);
		const listaB = Array.from({ length: 15 }, (_, i) => i + 100);
		const vistosA = [];
		const vistosB = [];
		const trabajo = (vistos) => (valor) => {
			vistos.push(valor);
			reloj.ahora += 1;
		};
		await Promise.all([
			trocear(listaA, trabajo(vistosA)),
			trocear(listaB, trabajo(vistosB)),
		]);
		assert.deepEqual(vistosA, listaA);
		assert.deepEqual(vistosB, listaB);
		assert.ok(rendiciones.length >= 1);
		for (const tramo of rendiciones) assert.ok(tramo <= 8, `tramo de ${tramo} ms`);
		const ultimoTramo = reloj.ahora - ultimaMarca;
		assert.ok(ultimoTramo <= 8, `último tramo de ${ultimoTramo} ms`);
	} finally {
		globalThis.performance = rendimientoOriginal;
		if (planificadorOriginal === undefined) delete globalThis.scheduler;
		else globalThis.scheduler = planificadorOriginal;
	}
});

