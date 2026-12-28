import test from 'node:test';
import assert from 'node:assert/strict';
import { montarVidriera } from '../js/vidriera.js';
import { validarModulo } from '../js/modulos.js';

function nodo(etiqueta) {
	return {
		etiqueta, hijos: [], atributos: {}, oyentes: {},
		setAttribute(clave, valor) { this.atributos[clave] = valor; },
		addEventListener(tipo, fn) { this.oyentes[tipo] = fn; },
		appendChild(hijo) { this.hijos.push(hijo); },
	};
}

test('vidriera: botón con nombre accesible, sin rótulo flotante, que entrega su propio nodo al pulsar', () => {
	const titulo = nodo('h1');
	const documento = { querySelector: (s) => (s === '.titulo-app' ? titulo : null), createElement: nodo };
	const pulsados = [];
	const boton = montarVidriera(documento, { etiqueta: 'Acerca de lauds', alPulsar: (b) => pulsados.push(b) });
	assert.deepEqual(titulo.hijos, [boton]);
	assert.equal(boton.atributos['aria-label'], 'Acerca de lauds');
	assert.equal(boton.title, undefined);
	assert.match(boton.innerHTML, /<svg class="amanecer"[^>]*aria-hidden="true"/);
	boton.oyentes.click();
	assert.deepEqual(pulsados, [boton]);
});

test('vidriera: sin título en la página no se monta', () => {
	assert.equal(montarVidriera({ querySelector: () => null }, { etiqueta: 'x', alPulsar() {} }), null);
});

test('modulos: acerca solo puede ser una función', () => {
	assert.throws(() => validarModulo({ id: 'x', acerca: true }, 'x'), /acerca/);
	assert.doesNotThrow(() => validarModulo({ id: 'x', acerca() {} }, 'x'));
});
