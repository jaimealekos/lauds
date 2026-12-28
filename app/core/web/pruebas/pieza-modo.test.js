import test from 'node:test';
import assert from 'node:assert/strict';
import { PiezaModo } from '../js/pieza-modo.js';
import { crearDocumento } from './ayuda-dom.js';

// Monta la pieza con piezas que anotan sus animaciones en vez de moverse.
function montar({ reducido = false } = {}) {
	const documento = crearDocumento({ ids: {} });
	documento.defaultView = { matchMedia: () => ({ matches: reducido }) };
	const pieza = new PiezaModo(documento, { modo: 'video', alPulsar() {} });
	const animaciones = [];
	for (const [clave, nodo] of Object.entries(pieza._piezas)) {
		nodo.animate = (fotogramas) => {
			const animacion = {
				clave, fotogramas, vueltas: 0, cancelada: false,
				reverse() { this.vueltas += 1; },
				cancel() { this.cancelada = true; },
			};
			animaciones.push(animacion);
			return animacion;
		};
	}
	return { pieza, animaciones };
}

test('pieza de modo: la que está sale antes de que la otra asome', () => {
	const { pieza, animaciones } = montar();
	pieza.cambiar('musica');
	assert.equal(pieza.boton.dataset.modo, 'musica');
	assert.deepEqual(animaciones.map((a) => a.clave), ['video', 'musica']);
	const [sale, entra] = animaciones;
	const fuera = (fotograma) => fotograma.transform.startsWith('translateY(125%)');
	const salida = sale.fotogramas.find(fuera).offset;
	const asomo = entra.fotogramas.filter(fuera).at(-1).offset;
	assert.ok(asomo >= salida);
	entra.onfinish();
	assert.ok(sale.cancelada && entra.cancelada);
});

test('pieza de modo: pulsar a mitad deshace el movimiento y al acabar se puede volver a cambiar', () => {
	const { pieza, animaciones } = montar();
	pieza.cambiar('musica');
	pieza.cambiar('video');
	assert.equal(animaciones.length, 2);
	assert.deepEqual(animaciones.map((a) => a.vueltas), [1, 1]);
	assert.equal(pieza.boton.dataset.modo, 'video');
	animaciones[1].onfinish();
	pieza.cambiar('musica');
	assert.equal(animaciones.length, 4);
});

test('pieza de modo: con movimiento reducido o el mismo modo no se anima', () => {
	const reducida = montar({ reducido: true });
	reducida.pieza.cambiar('musica');
	assert.equal(reducida.pieza.boton.dataset.modo, 'musica');
	assert.equal(reducida.animaciones.length, 0);
	const igual = montar();
	igual.pieza.cambiar('video');
	assert.equal(igual.animaciones.length, 0);
});
