// El aviso de responsabilidad sale antes de abrir Descargas, hasta que se acepta.
import test from 'node:test';
import assert from 'node:assert/strict';

import modulo from '../modulo.js';

class Elemento {
	constructor(etiqueta) {
		this.etiqueta = etiqueta;
		this.hijos = [];
		this.oyentes = {};
	}
	append(...hijos) { this.hijos.push(...hijos); }
	replaceChildren(...hijos) { this.hijos = hijos; }
	addEventListener(tipo, fn) { this.oyentes[tipo] = fn; }
}

function preparar(t, guardado = {}) {
	const datos = { ...guardado };
	const previo = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
	Object.defineProperty(globalThis, 'localStorage', {
		configurable: true,
		value: {
			getItem: (clave) => datos[clave] ?? null,
			setItem: (clave, valor) => { datos[clave] = String(valor); },
		},
	});
	t.after(() => {
		if (previo) Object.defineProperty(globalThis, 'localStorage', previo);
		else delete globalThis.localStorage;
	});
	const contenedor = new Elemento('div');
	const ctx = { documento: { createElement: (etiqueta) => new Elemento(etiqueta) }, t: (clave) => clave };
	return { datos, contenedor, montar: () => modulo.rutas[0].montar(contenedor, { nombre: 'descargas' }, ctx) };
}

test('la primera vez sale el aviso y al aceptarlo se abre Descargas y se recuerda', (t) => {
	const { datos, contenedor, montar } = preparar(t);
	montar();
	const aviso = contenedor.hijos[0];
	assert.equal(aviso.etiqueta, 'section');
	const boton = aviso.hijos.find((hijo) => hijo.etiqueta === 'button');
	boton.oyentes.click();
	assert.equal(contenedor.hijos[0].etiqueta, 'iframe');
	assert.equal(datos['lauds.vespers.aviso'], '1');
});

test('con el aviso aceptado se abre directamente, y desmontar vacía la página', (t) => {
	const { contenedor, montar } = preparar(t, { 'lauds.vespers.aviso': '1' });
	const vista = montar();
	assert.equal(contenedor.hijos[0].etiqueta, 'iframe');
	vista.desmontar();
	assert.equal(contenedor.hijos.length, 0);
});
