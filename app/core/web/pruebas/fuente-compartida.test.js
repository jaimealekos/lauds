// FuenteCompartida: una conexión real por URL, repartida entre quienes la piden.
import test from 'node:test';
import assert from 'node:assert/strict';
import { FuenteCompartida } from '../js/fuente-compartida.js';

class EventSourceFalso {
	static creadas = [];

	constructor(url) {
		this.url = url;
		this.readyState = FuenteCompartida.CONNECTING;
		this.escuchas = new Map();
		this.cerrada = false;
		EventSourceFalso.creadas.push(this);
	}

	addEventListener(tipo, fn) {
		if (!this.escuchas.has(tipo)) this.escuchas.set(tipo, new Set());
		this.escuchas.get(tipo).add(fn);
	}

	removeEventListener(tipo, fn) {
		this.escuchas.get(tipo)?.delete(fn);
	}

	emitir(tipo, data) {
		for (const fn of this.escuchas.get(tipo) || []) fn({ data });
	}

	close() {
		this.cerrada = true;
		this.readyState = FuenteCompartida.CLOSED;
	}
}

function conFalso(fn) {
	return () => {
		const anterior = globalThis.EventSource;
		EventSourceFalso.creadas = [];
		globalThis.EventSource = EventSourceFalso;
		try {
			fn();
		} finally {
			globalThis.EventSource = anterior;
		}
	};
}

test('dos usuarios de la misma URL comparten una sola conexión', conFalso(() => {
	const a = new FuenteCompartida('/api/biblioteca/sync/events-1');
	const b = new FuenteCompartida('/api/biblioteca/sync/events-1');
	assert.equal(EventSourceFalso.creadas.length, 1);
	const recibidos = [];
	a.addEventListener('version', (e) => recibidos.push(`a:${e.data}`));
	b.addEventListener('version', (e) => recibidos.push(`b:${e.data}`));
	EventSourceFalso.creadas[0].emitir('version', '7');
	assert.deepEqual(recibidos, ['a:7', 'b:7']);
	a.close();
	b.close();
}));

test('URLs distintas abren conexiones distintas', conFalso(() => {
	const a = new FuenteCompartida('/api/biblioteca/sync/events-2a');
	const b = new FuenteCompartida('/api/biblioteca/sync/events-2b');
	assert.equal(EventSourceFalso.creadas.length, 2);
	a.close();
	b.close();
}));

test('cerrar uno quita sus escuchas y deja viva la conexión del otro', conFalso(() => {
	const a = new FuenteCompartida('/api/biblioteca/sync/events-3');
	const b = new FuenteCompartida('/api/biblioteca/sync/events-3');
	const recibidos = [];
	a.addEventListener('web', () => recibidos.push('a'));
	b.addEventListener('web', () => recibidos.push('b'));
	a.close();
	const real = EventSourceFalso.creadas[0];
	assert.equal(real.cerrada, false);
	assert.equal(a.readyState, FuenteCompartida.CLOSED);
	real.emitir('web', 'x');
	assert.deepEqual(recibidos, ['b']);
	b.close();
	assert.equal(real.cerrada, true);
}));

test('cerrar dos veces no descuenta dos usos', conFalso(() => {
	const a = new FuenteCompartida('/api/biblioteca/sync/events-4');
	const b = new FuenteCompartida('/api/biblioteca/sync/events-4');
	a.close();
	a.close();
	assert.equal(EventSourceFalso.creadas[0].cerrada, false);
	b.close();
	assert.equal(EventSourceFalso.creadas[0].cerrada, true);
}));

test('tras cerrar el último, la siguiente petición abre una conexión nueva', conFalso(() => {
	new FuenteCompartida('/api/biblioteca/sync/events-5').close();
	const otra = new FuenteCompartida('/api/biblioteca/sync/events-5');
	assert.equal(EventSourceFalso.creadas.length, 2);
	otra.close();
}));

test('una conexión que el navegador dio por cerrada se sustituye', conFalso(() => {
	const a = new FuenteCompartida('/api/biblioteca/sync/events-6');
	EventSourceFalso.creadas[0].close();
	const b = new FuenteCompartida('/api/biblioteca/sync/events-6');
	assert.equal(EventSourceFalso.creadas.length, 2);
	assert.equal(b.readyState, FuenteCompartida.CONNECTING);
	a.close();
	b.close();
	assert.equal(EventSourceFalso.creadas[1].cerrada, true);
}));

test('sin EventSource en el navegador lanza un error que lo dice', () => {
	const anterior = globalThis.EventSource;
	globalThis.EventSource = undefined;
	try {
		assert.throws(() => new FuenteCompartida('/api/biblioteca/sync/events-7'), /no tiene EventSource/);
	} finally {
		globalThis.EventSource = anterior;
	}
});
