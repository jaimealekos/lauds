// Instantánea de arranque: se guarda solo desde arriba, sin id duplicados y con límite de tamaño.
import test from 'node:test';
import assert from 'node:assert/strict';
import {
	CLAVE_INSTANTANEA,
	TAMANO_MAXIMO_INSTANTANEA,
	guardarInstantanea,
	quitarIds,
} from '../js/instantanea.js';

function almacenamientoFalso() {
	const datos = new Map();
	return {
		datos,
		setItem(clave, valor) { datos.set(clave, String(valor)); },
	};
}

test('quitarIds renombra id a data-iid sin tocar otros atributos', () => {
	assert.equal(
		quitarIds('<div id="vista" data-id="x"><input id="q" aria-label="id="></div>'),
		'<div data-iid="vista" data-id="x"><input data-iid="q" aria-label="id="></div>',
	);
});

test('guarda ruta, tamaño y HTML sin id cuando la vista está arriba', () => {
	const almacenamiento = almacenamientoFalso();
	const guardada = guardarInstantanea({
		appEl: { innerHTML: '<main id="vista"></main>' },
		vistaEl: { scrollTop: 0 },
		ruta: '/biblioteca/plex:library:2',
		tamano: 158,
		almacenamiento,
	});
	assert.equal(guardada, true);
	assert.deepEqual(JSON.parse(almacenamiento.datos.get(CLAVE_INSTANTANEA)), {
		ruta: '/biblioteca/plex:library:2',
		tamano: 158,
		html: '<main data-iid="vista"></main>',
	});
});

test('no guarda si la vista no está arriba del todo', () => {
	const almacenamiento = almacenamientoFalso();
	assert.equal(guardarInstantanea({
		appEl: { innerHTML: '<p></p>' }, vistaEl: { scrollTop: 40 }, ruta: '/', tamano: 158, almacenamiento,
	}), false);
	assert.equal(almacenamiento.datos.size, 0);
});

test('no guarda una instantánea demasiado grande', (t) => {
	t.mock.method(console, 'warn', () => {});
	const almacenamiento = almacenamientoFalso();
	assert.equal(guardarInstantanea({
		appEl: { innerHTML: 'x'.repeat(TAMANO_MAXIMO_INSTANTANEA + 1) },
		vistaEl: { scrollTop: 0 }, ruta: '/', tamano: 158, almacenamiento,
	}), false);
	assert.equal(almacenamiento.datos.size, 0);
});

test('si el almacenamiento falla, avisa y devuelve false', (t) => {
	const aviso = t.mock.method(console, 'warn', () => {});
	const guardada = guardarInstantanea({
		appEl: { innerHTML: '<p></p>' }, vistaEl: { scrollTop: 0 }, ruta: '/', tamano: 158,
		almacenamiento: { setItem() { throw new Error('cuota'); } },
	});
	assert.equal(guardada, false);
	assert.equal(aviso.mock.callCount(), 1);
});
