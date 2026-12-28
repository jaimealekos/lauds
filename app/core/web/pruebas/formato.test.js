import test from 'node:test';
import assert from 'node:assert/strict';
import {
	crearFormato,
	formatoDe,
	formatearCifra,
	formatearDuracion,
	formatearFecha,
	formatearTamano,
} from '../js/formato.js';

test('criterio 1: tamaños en es-ES', () => {
	assert.equal(formatearTamano(0), '0 B');
	assert.equal(formatearTamano(1023), '1.023 B');
	assert.equal(formatearTamano(12.4 * 1024 ** 3), '12,4 GB');
	assert.equal(formatearTamano(1.2 * 1024 ** 4), '1,2 TB');
});

test('criterio 1: duraciones en minutos y horas', () => {
	assert.equal(formatearDuracion(0), '0 min');
	assert.equal(formatearDuracion(52 * 60 * 1000), '52 min');
	assert.equal(formatearDuracion(112 * 60 * 1000), '1 h 52 min');
});

test('criterio 1: fecha de un added concreto', () => {
	const added = Math.floor(Date.UTC(2026, 11, 17, 12, 0, 0) / 1000);
	assert.equal(formatearFecha(added), '17-12-2026');
});

test('criterio 1: cifras con separador de miles', () => {
	assert.equal(formatearCifra(6460), '6.460');
});

test('formato: un dato corrupto se muestra como — y se registra', () => {
	const errores = [];
	const original = console.error;
	console.error = (...argumentos) => errores.push(argumentos);
	try {
		assert.equal(formatearCifra('no-es-numero'), '—');
		assert.equal(formatearTamano(Infinity), '—');
		assert.equal(formatearDuracion(-1), '—');
		assert.equal(formatearFecha('tampoco'), '—');
		assert.equal(formatearCifra(null), '');
		assert.equal(formatearTamano(undefined), '');
		assert.equal(formatearDuracion(null), '');
		assert.equal(formatearFecha(undefined), '');
	} finally {
		console.error = original;
	}
	assert.equal(errores.length, 4);
});


test('formato con Intl por idioma: fecha, número, tamaño, duración y relativa', () => {
	const es = crearFormato('es', { ahora: Date.UTC(2026, 11, 17, 12, 0, 0) });
	const en = crearFormato('en', { ahora: Date.UTC(2026, 11, 17, 12, 0, 0) });
	assert.equal(es.numero(1234.5), '1.234,5');
	assert.equal(en.numero(1234.5), '1,234.5');
	assert.equal(es.fecha(Date.UTC(2026, 11, 17, 12, 0, 0)), '17-12-2026');
	assert.equal(es.tamano(12.4 * 1024 ** 3), '12,4 GB');
	assert.equal(es.duracion(112 * 60 * 1000), '1 h 52 min');
	assert.match(es.relativa(Date.UTC(2026, 11, 17, 11, 0, 0)), /hace 1 hora/);
	assert.match(en.relativa(Date.UTC(2026, 11, 17, 11, 0, 0)), /1 hour ago/);
	assert.equal(es.relativa(null), '');
});

test('formato en inglés: fecha, cifra, tamaño, duración y formatoDe', () => {
	const en = crearFormato('en', { ahora: Date.UTC(2026, 11, 17, 12, 0, 0) });
	const added = Math.floor(Date.UTC(2026, 11, 17, 12, 0, 0) / 1000);
	assert.equal(en.fecha(added), '12-17-2026');
	assert.equal(en.numero(1234.5), '1,234.5');
	assert.equal(en.cifra(6460), '6,460');
	assert.equal(en.tamano(12.4 * 1024 ** 3), '12.4 GB');
	assert.equal(en.duracion(112 * 60 * 1000), '1 h 52 min');
	assert.equal(en.relativa(Date.UTC(2026, 11, 17, 11, 0, 0)), '1 hour ago');
	const ctx = { idioma: 'en', formato: en };
	assert.equal(formatoDe(ctx), en);
	assert.equal(formatoDe({ idioma: 'en' }).fecha(added), '12-17-2026');
});
