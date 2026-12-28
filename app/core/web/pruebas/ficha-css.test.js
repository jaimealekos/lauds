// Vigila la regla del diseño §5/§9: entre 900 y 1099 px la portada de la ficha mide 144×216.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';

const css = readFileSync(new URL('../css/vistas.css', import.meta.url), 'utf8');

test('a 1099 px o menos la portada de la ficha mide 144×216', () => {
	const bloque = css.match(/@media \(max-width: 1099px\) \{([\s\S]*?)\n\}/);
	assert.ok(bloque, 'falta el bloque @media (max-width: 1099px) en css/vistas.css');
	const regla = bloque[1].match(/\.ficha:not\(\.ficha-musica\) \.ficha-portada \{([^}]*)\}/);
	assert.ok(regla, 'falta la regla de .ficha-portada dentro del bloque de 1099 px');
	assert.match(regla[1], /width:\s*144px/);
	assert.match(regla[1], /height:\s*216px/);
});
