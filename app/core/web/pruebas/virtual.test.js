import test from 'node:test';
import assert from 'node:assert/strict';
import {
	calcularAncla,
	esquemaRejilla,
	filasVisibles,
	geometriaRejilla,
	scrollTopParaAncla,
} from '../js/virtual.js';

test('criterio 2: geometría de rejilla a 1440×900 con T=158', () => {
	const geo = geometriaRejilla(1149, 158);
	assert.equal(geo.columnas, 6);
	assert.equal(geo.ancho, 176);
	assert.equal(geo.portada, 264);
	assert.equal(geo.bloque, 44);
	assert.equal(geo.altoTarjeta, 308);
	assert.equal(geo.paso, 330);
});

test('criterio 2: T=112 reduce el bloque de texto a 26', () => {
	const geo = geometriaRejilla(1149, 112);
	assert.equal(geo.columnas, 8);
	assert.equal(geo.ancho, 127);
	assert.equal(geo.portada, 191);
	assert.equal(geo.bloque, 26);
	assert.equal(geo.altoTarjeta, 217);
	assert.equal(geo.paso, 239);
});

test('criterio 2: filas visibles con margen 2 arriba y 3 abajo', () => {
	const geo = geometriaRejilla(1149, 158);
	const opciones = {
		base: 72,
		paso: geo.paso,
		altoElemento: geo.altoTarjeta,
		total: 100,
		margenArriba: 2,
		margenAbajo: 3,
	};
	assert.deepEqual(filasVisibles(0, 800, opciones), { desde: 0, hasta: 5 });
	assert.deepEqual(filasVisibles(500, 800, opciones), { desde: 0, hasta: 6 });
	assert.deepEqual(filasVisibles(3300, 800, { ...opciones, total: 10 }), { desde: 7, hasta: 9 });
});

test('criterio 2: esquema de rejilla cuenta 72 de cabecera y 44 de pie', () => {
	const geo = geometriaRejilla(1149, 158);
	assert.equal(esquemaRejilla(13, geo), 72 + Math.ceil(13 / 6) * geo.paso - 22 + 44);
});

test('criterio 3: el ancla conserva el mismo píxel al insertar antes', () => {
	const ids = ['a', 'b', 'c', 'd', 'e'];
	const ancla = calcularAncla(ids, 40, { paso: 36, columnas: 1 });
	assert.equal(ancla.id, 'b');
	assert.equal(ancla.offset, -4);

	const nuevas = ['x1', 'x2', 'x3', 'a', 'b', 'c', 'd', 'e'];
	const scrollTop = scrollTopParaAncla(ancla, nuevas, { paso: 36, columnas: 1 });
	assert.equal(scrollTop, 148);
	const posicionB = nuevas.indexOf('b') * 36;
	assert.equal(posicionB - scrollTop, ancla.offset);
});

test('criterio 3: si el ancla desaparece se usa el siguiente que siga', () => {
	const ids = ['a', 'b', 'c', 'd', 'e'];
	const ancla = calcularAncla(ids, 40, { paso: 36, columnas: 1 });
	const nuevas = ['x1', 'x2', 'x3', 'a', 'c', 'd', 'e'];
	const scrollTop = scrollTopParaAncla(ancla, nuevas, { paso: 36, columnas: 1 });
	assert.equal(scrollTop, 112);
	const posicionC = nuevas.indexOf('c') * 36;
	assert.equal(posicionC - scrollTop, 32);
});
