import test from 'node:test';
import assert from 'node:assert/strict';
import { crearTextos } from '../js/textos.js';

test('textos: sustituye marcadores y deja los que no llegan', () => {
	const textos = crearTextos({
		idioma: 'es',
		textos: { 'a.hola': 'Hola, {nombre}; faltan {otros}' },
	});
	assert.equal(textos.t('a.hola', { nombre: 'Ana' }), 'Hola, Ana; faltan {otros}');
});

test('textos: elige la forma de plural con Intl.PluralRules', () => {
	const textos = crearTextos({
		idioma: 'es',
		textos: {
			'a.titulos': { one: '{n} título', other: '{n} títulos' },
		},
	});
	assert.equal(textos.t('a.titulos', { n: 1 }), '1 título');
	assert.equal(textos.t('a.titulos', { n: 5 }), '5 títulos');
	const polaco = crearTextos({
		idioma: 'pl',
		textos: {
			'a.titulos': { one: '{n} tytuł', few: '{n} tytuły', many: '{n} tytułów', other: '{n} tytułu' },
		},
	});
	assert.equal(polaco.t('a.titulos', { n: 2 }), '2 tytuły');
});

test('textos: respaldo elegido → inglés → clave y aviso una sola vez por clave', () => {
	const avisos = [];
	const textos = crearTextos({
		idioma: 'es',
		textos: { 'a.solo_es': 'Solo español', 'a.plural': { one: '{n} cosa', other: '{n} cosas' } },
		ingles: { 'a.solo_es': 'Only Spanish', 'a.solo_en': 'Only English' },
		avisar: (mensaje) => avisos.push(mensaje),
	});
	assert.equal(textos.t('a.solo_es'), 'Solo español');
	assert.equal(textos.t('a.solo_en'), 'Only English');
	assert.equal(textos.t('a.solo_en'), 'Only English');
	assert.equal(textos.t('a.no_existe'), 'a.no_existe');
	assert.equal(textos.t('a.no_existe'), 'a.no_existe');
	assert.equal(avisos.length, 2, 'un aviso por cada clave que falta');
	assert.match(avisos[0], /a\.solo_en/);
	assert.match(avisos[1], /a\.no_existe/);
});

test('textos: al cambiar de idioma se usan los textos nuevos', () => {
	const textos = crearTextos({ idioma: 'es', textos: { a: 'Español' }, ingles: { a: 'English' } });
	textos.fijarIdioma('en', { textos: { a: 'English' }, ingles: { a: 'English' } });
	assert.equal(textos.t('a'), 'English');
	assert.equal(textos.tiene('a'), true);
	assert.equal(textos.tiene('b'), false);
});
