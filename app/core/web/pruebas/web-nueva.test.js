import test from 'node:test';
import assert from 'node:assert/strict';
import { crearVigilanteWeb, versionDePagina } from '../js/web-nueva.js';

function crearSesion() {
	const datos = new Map();
	return { getItem: (clave) => datos.get(clave) ?? null, setItem: (clave, valor) => datos.set(clave, valor) };
}

function crearBanco({ version, puede = true, sesion = crearSesion() }) {
	const cuenta = { marcas: 0, recargas: 0 };
	const vigilar = crearVigilanteWeb({
		version,
		sesion,
		puedeRecargar: () => puede,
		marcar: () => { cuenta.marcas += 1; },
		recargar: () => { cuenta.recargas += 1; },
	});
	return { cuenta, vigilar };
}

test('versionDePagina: lee la medida «web» y da null si falta', () => {
	const con = (navegacion) => ({ getEntriesByType: () => navegacion });
	assert.equal(versionDePagina(con([{ serverTiming: [{ name: 'web', description: 'v1' }] }])), 'v1');
	assert.equal(versionDePagina(con([{ serverTiming: [] }])), null);
	assert.equal(versionDePagina(con([])), null);
});

test('web nueva: recarga si la página es de otra versión, aunque sea el primer aviso', () => {
	const { cuenta, vigilar } = crearBanco({ version: 'v1' });
	vigilar('v1');
	assert.deepEqual(cuenta, { marcas: 0, recargas: 0 });
	vigilar('v2');
	assert.deepEqual(cuenta, { marcas: 1, recargas: 1 });
});

test('web nueva: sin versión inicial, el primer aviso es la de la página', () => {
	const { cuenta, vigilar } = crearBanco({ version: null });
	vigilar('v1');
	assert.deepEqual(cuenta, { marcas: 0, recargas: 0 });
	vigilar('v2');
	assert.equal(cuenta.recargas, 1);
});

test('web nueva: si no se puede recargar, solo marca', () => {
	const { cuenta, vigilar } = crearBanco({ version: 'v1', puede: false });
	vigilar('v2');
	assert.deepEqual(cuenta, { marcas: 1, recargas: 0 });
});

test('web nueva: no se recarga dos veces por la misma versión', () => {
	const sesion = crearSesion();
	crearBanco({ version: 'v1', sesion }).vigilar('v2');
	const { cuenta, vigilar } = crearBanco({ version: 'v1', sesion });
	vigilar('v2');
	assert.deepEqual(cuenta, { marcas: 1, recargas: 0 });
});
