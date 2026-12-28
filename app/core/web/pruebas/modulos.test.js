import test from 'node:test';
import assert from 'node:assert/strict';
import {
	cargarModulos,
	normalizarModulos,
	seleccionarModulosWeb,
	validarModulo,
} from '../js/modulos.js';

function rutaValida(nombre) {
	return {
		nombre,
		analizar: () => null,
		montar: () => {},
		titulo: () => nombre,
	};
}

test('módulos: normaliza el JSON del núcleo y reconoce los módulos con web', () => {
	const lista = normalizarModulos({
		modules: [
			{ info: { ID: 'biblioteca', Name: 'Biblioteca' }, status: { module: 'biblioteca', phase: 'active' } },
			{ info: { ID: 'lauds', Name: 'lauds', HasWeb: true }, status: { module: 'lauds', phase: 'active' } },
			{ info: { ID: 'vespers', Name: 'Vespers', HasWeb: true }, status: { module: 'vespers', phase: 'active' } },
		],
		engines: [],
	});
	assert.equal(lista.length, 3);
	assert.equal(lista[0].id, 'biblioteca');
	assert.equal(lista[0].hasWeb, true);
	assert.equal(lista[1].id, 'lauds');
	const web = seleccionarModulosWeb(lista);
	assert.deepEqual(web.map((m) => m.id), ['biblioteca', 'lauds', 'vespers']);
});

test('módulos: un módulo que falla al importar queda fuera con aviso y los demás siguen', async (t) => {
	const error = t.mock.method(console, 'error', () => {});
	const cargados = [];
	const ctx = {};
	const modulos = {
		biblioteca: {
			id: 'biblioteca',
			async arrancar(c) { c.almacen = 'abierto'; },
			rutas: [rutaValida('biblioteca')],
			menu: [{ clave: 'biblioteca.menu.salud', ruta: '/salud', orden: 20 }],
			aportaciones: { 'ficha.acciones': () => null },
		},
		vigilia: {
			id: 'vigilia',
			rutas: [rutaValida('persona')],
			menu: [{ clave: 'vigilia.menu', ruta: '/ver', orden: 10 }],
		},
	};
	const resultado = await cargarModulos({
		lista: [{ id: 'biblioteca' }, { id: 'roto' }, { id: 'vigilia' }],
		ctx,
		importar: async (url) => {
			const id = url.split('/')[1];
			if (id === 'roto') throw new Error('404');
			return { default: modulos[id] };
		},
		cargarTextos: async (id) => { cargados.push(id); },
	});
	assert.equal(ctx.almacen, 'abierto');
	assert.deepEqual(cargados, ['biblioteca', 'vigilia']);
	assert.deepEqual(resultado.modulos.map((m) => m.id), ['biblioteca', 'vigilia']);
	assert.deepEqual(resultado.rutas.map((r) => r.nombre), ['biblioteca', 'persona']);
	assert.deepEqual(resultado.menus.map((m) => m.clave), ['vigilia.menu', 'biblioteca.menu.salud']);
	assert.equal(resultado.aportaciones.length, 1);
	assert.equal(resultado.avisos.length, 1);
	assert.equal(resultado.avisos[0].id, 'roto');
	assert.match(resultado.avisos[0].mensaje, /roto/);
	assert.match(String(error.mock.calls[0].arguments[0]), /roto/);
});

test('módulos: un modulo.js al que le falta algo queda fuera con console.error claro', async (t) => {
	const error = t.mock.method(console, 'error', () => {});
	const resultado = await cargarModulos({
		lista: [{ id: 'incompleto' }, { id: 'sinruta' }],
		ctx: {},
		importar: async (url) => {
			const id = url.split('/')[1];
			if (id === 'incompleto') return { default: { rutas: [] } };
			return { default: { id: 'sinruta', rutas: [{ nombre: 'x', analizar: () => null }] } };
		},
	});
	assert.equal(resultado.modulos.length, 0);
	assert.equal(resultado.avisos.length, 2);
	assert.equal(error.mock.callCount(), 2);
	assert.match(resultado.avisos[0].mensaje, /id/);
	assert.match(resultado.avisos[1].mensaje, /montar/);
	assert.throws(() => validarModulo({ id: 'x', aportaciones: { a: 1 } }, 'x'), /aportación/);
});

test('modulos: sin lista del núcleo se cargan los módulos con web conocidos', () => {
	for (const vacia of [[], null, undefined]) {
		const web = seleccionarModulosWeb(vacia);
		assert.deepEqual(web.map((m) => m.id), ['biblioteca', 'vigilia', 'scriptorium', 'vespers', 'lauds']);
	}
});
