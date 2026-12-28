import test from 'node:test';
import assert from 'node:assert/strict';
import { CambioMenu } from '../js/cambio-menu.js';

// Nodo mínimo con medidas: una fila es una hoja de 36 px, y un contenedor mide lo que sus filas.
function crearNodo(documento, animaciones, nombre, hijos = []) {
	const nodo = {
		nombre, children: hijos, ownerDocument: documento, offsetParent: {}, offsetTop: 0, style: {},
		getBoundingClientRect: () => ({ top: 0, height: hijos.length ? 36 * hijos.length + 100 : 36 }),
		cloneNode: () => crearNodo(documento, animaciones, `copia de ${nombre}`,
			nodo.children.map((hijo) => hijo.cloneNode())),
		querySelectorAll: () => [],
		setAttribute() {},
		appendChild(hijo) { nodo.children.push(hijo); hijo.padre = nodo; },
		remove() { nodo.padre.children.splice(nodo.padre.children.indexOf(nodo), 1); },
		animate(fotogramas, tiempos) {
			const animacion = {
				nombre, fotogramas, tiempos, currentTime: 0, vueltas: 0, cancelada: false,
				reverse() { this.vueltas += 1; },
				cancel() { this.cancelada = true; },
			};
			animaciones.push(animacion);
			return animacion;
		},
	};
	return nodo;
}

function montar(t, { reducido = false } = {}) {
	const observadores = [];
	const anterior = globalThis.MutationObserver;
	globalThis.MutationObserver = class {
		constructor(aviso) { this.aviso = aviso; observadores.push(this); }
		observe() { this.activo = true; }
		disconnect() { this.activo = false; }
	};
	t.after(() => { globalThis.MutationObserver = anterior; });
	const animaciones = [];
	const documento = { defaultView: { matchMedia: () => ({ matches: reducido }) } };
	documento.createElement = () => crearNodo(documento, animaciones, 'capa');
	const fila = (nombre) => crearNodo(documento, animaciones, nombre);
	const menu = crearNodo(documento, animaciones, 'menu', [fila('pelis'), fila('series')]);
	const rail = Object.assign(crearNodo(documento, animaciones, 'rail', [menu]), {
		scrollTop: 0, clientHeight: 600, getBoundingClientRect: () => ({ top: 0, bottom: 600, height: 600 }),
	});
	const ponerMusica = () => menu.children.splice(0, 2, fila('artistas'), fila('radio'));
	return { cambio: new CambioMenu(rail, menu), rail, menu, animaciones, observadores, ponerMusica, fila };
}

const nombres = (animaciones) => animaciones.map((animacion) => animacion.nombre);

test('cambio de menú: salen todas las filas antes de que entre ninguna, y acaban a la vez', async (t) => {
	const { cambio, rail, animaciones, ponerMusica } = montar(t);
	cambio.empezar();
	ponerMusica();
	await Promise.resolve();
	assert.deepEqual(nombres(animaciones), ['copia de pelis', 'copia de series', 'artistas', 'radio']);
	const [, ultimaEnSalir, primeraEnEntrar] = animaciones;
	assert.ok(ultimaEnSalir.tiempos.delay + ultimaEnSalir.tiempos.duration <= primeraEnEntrar.tiempos.delay);
	const totales = animaciones.map(({ tiempos }) => tiempos.delay + tiempos.duration + tiempos.endDelay);
	assert.equal(new Set(totales).size, 1);
	assert.equal(rail.children.length, 2);
	animaciones[0].onfinish();
	assert.equal(rail.children.length, 1);
	assert.ok(animaciones.slice(2).every((animacion) => animacion.cancelada));
});

test('cambio de menú: las filas que un módulo pinta a mitad se suman al mismo compás', async (t) => {
	const { cambio, menu, animaciones, observadores, ponerMusica, fila } = montar(t);
	cambio.empezar();
	ponerMusica();
	await Promise.resolve();
	animaciones[0].currentTime = 300;
	menu.children.push(fila('podcasts'));
	observadores[0].aviso();
	assert.deepEqual(nombres(animaciones.slice(4)), ['podcasts']);
	assert.equal(animaciones[4].currentTime, 300);
});

test('cambio de menú: volver a pulsar a mitad lo deshace y deja el menú a la vista', async (t) => {
	const { cambio, rail, menu, animaciones, observadores, ponerMusica } = montar(t);
	cambio.empezar();
	ponerMusica();
	await Promise.resolve();
	cambio.empezar();
	assert.equal(menu.style.visibility, 'hidden');
	assert.equal(observadores[0].activo, false);
	const vivas = animaciones.filter((animacion) => !animacion.cancelada);
	assert.deepEqual(nombres(vivas), ['copia de pelis', 'copia de series', 'copia de artistas', 'copia de radio']);
	assert.ok(vivas.every((animacion) => animacion.vueltas === 1));
	animaciones[0].onfinish();
	assert.equal(menu.style.visibility, '');
	assert.equal(rail.children.length, 1);
});

test('cambio de menú: con movimiento reducido no se anima', (t) => {
	const { cambio, rail, animaciones } = montar(t, { reducido: true });
	cambio.empezar();
	assert.equal(animaciones.length, 0);
	assert.equal(rail.children.length, 1);
});
