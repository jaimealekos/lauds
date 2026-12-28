import test from 'node:test';
import assert from 'node:assert/strict';
import { Virtual } from '../js/virtual.js';

class NodoFalso {
	constructor(tag = 'div') {
		this.tagName = String(tag).toUpperCase();
		this.children = [];
		this.parentNode = null;
		this.dataset = {};
		this.style = {};
		this.attributes = {};
		this.listeners = new Map();
		this.tabIndex = -1;
		this.hidden = false;
		const clases = new Set();
		this.classList = {
			add: (...nombres) => nombres.forEach((nombre) => clases.add(nombre)),
			remove: (...nombres) => nombres.forEach((nombre) => clases.delete(nombre)),
			toggle: (nombre, forzar) => {
				const activo = forzar === undefined ? !clases.has(nombre) : !!forzar;
				if (activo) clases.add(nombre);
				else clases.delete(nombre);
				return activo;
			},
			contains: (nombre) => clases.has(nombre),
		};
	}
	get isConnected() {
		return true;
	}
	addEventListener(tipo, fn) {
		if (!this.listeners.has(tipo)) this.listeners.set(tipo, new Set());
		this.listeners.get(tipo).add(fn);
	}
	removeEventListener(tipo, fn) {
		if (this.listeners.has(tipo)) this.listeners.get(tipo).delete(fn);
	}
	setAttribute(nombre, valor) {
		this.attributes[nombre] = String(valor);
	}
	removeAttribute(nombre) {
		delete this.attributes[nombre];
	}
	appendChild(hijo) {
		if (hijo.parentNode) hijo.remove();
		hijo.parentNode = this;
		this.children.push(hijo);
		return hijo;
	}
	remove() {
		if (!this.parentNode) return;
		const posicion = this.parentNode.children.indexOf(this);
		if (posicion !== -1) this.parentNode.children.splice(posicion, 1);
		this.parentNode = null;
	}
	replaceChildren(...hijos) {
		for (const hijo of this.children) hijo.parentNode = null;
		this.children = [];
		for (const hijo of hijos) this.appendChild(hijo);
	}
	contains(nodo) {
		let actual = nodo;
		while (actual) {
			if (actual === this) return true;
			actual = actual.parentNode;
		}
		return false;
	}
	focus() {
		if (globalThis.document) globalThis.document.activeElement = this;
		const evento = { target: this };
		for (const fn of [...(this.listeners.get('focusin') || [])]) fn(evento);
	}
	blur() {
		if (globalThis.document && globalThis.document.activeElement === this) {
			globalThis.document.activeElement = null;
		}
	}
}

function conDomFalso(fn) {
	const documentoAnterior = globalThis.document;
	const ventanaAnterior = globalThis.window;
	const documento = { activeElement: null };
	const ventana = {
		addEventListener() {},
		removeEventListener() {},
	};
	globalThis.document = documento;
	globalThis.window = ventana;
	try {
		return fn(documento);
	} finally {
		if (documentoAnterior === undefined) delete globalThis.document;
		else globalThis.document = documentoAnterior;
		if (ventanaAnterior === undefined) delete globalThis.window;
		else globalThis.window = ventanaAnterior;
	}
}

function crearVirtual(modo, filas, opciones = {}) {
	const vista = new NodoFalso('div');
	vista.clientWidth = opciones.clientWidth ?? 1193;
	vista.clientHeight = opciones.clientHeight ?? 800;
	vista.scrollTop = opciones.scrollTop ?? 0;
	vista.scrollHeight = 100000;
	const contenedor = new NodoFalso('div');
	const creados = [];
	let pintados = 0;
	const virtual = new Virtual({
		vista,
		contenedor,
		modo,
		tamano: 158,
		proporcion: 1.5,
		crearNodo: () => {
			const nodo = new NodoFalso('a');
			nodo.texto = {};
			creados.push(nodo);
			return nodo;
		},
		pintarNodo: (nodo, fila) => {
			pintados++;
			nodo.texto.id = fila.id;
		},
	});
	return { virtual, vista, contenedor, creados, contarPintados: () => pintados };
}

function filasDe(total, prefijo = 'item') {
	const filas = [];
	for (let i = 0; i < total; i++) filas.push({ id: `${prefijo}:${i}` });
	return filas;
}

test('virtualización: la rejilla solo dibuja las filas visibles con margen 2/3', () => {
	conDomFalso(() => {
		const filas = filasDe(10000);
		const { virtual, contenedor, creados } = crearVirtual('rejilla', filas);
		virtual.fijarFilas(filas);

		assert.equal(virtual.geometria.columnas, 6);
		assert.equal(virtual.geometria.paso, 330);
		assert.equal(contenedor.attributes['aria-rowcount'], String(Math.ceil(10000 / 6)));
		assert.equal(contenedor.style.height, `${Math.ceil(10000 / 6) * 330 - 22}px`);

		const hijos = contenedor.children;
		assert.equal(hijos.length, 36);
		assert.equal(creados.length, 54);
		for (let i = 0; i < hijos.length; i++) {
			assert.equal(hijos[i].dataset.elemento, `item:${i}`);
			assert.equal(hijos[i].dataset.indice, String(i));
			assert.equal(hijos[i].texto.id, `item:${i}`);
		}
		const septimo = hijos[7];
		assert.equal(septimo.style.left, `${176 + 18}px`);
		assert.equal(septimo.style.top, '330px');
		assert.equal(septimo.style.width, '176px');
		assert.equal(septimo.style.height, '308px');
		assert.equal(septimo.attributes['aria-rowindex'], '2');
		assert.equal(septimo.attributes['aria-colindex'], '2');

		virtual.destruir();
	});
});

test('virtualización: al desplazarse recicla nodos sin crear más', () => {
	conDomFalso(() => {
		const filas = filasDe(10000);
		const { virtual, vista, contenedor, creados } = crearVirtual('rejilla', filas);
		virtual.fijarFilas(filas);
		const totalCreados = creados.length;
		const primerNodo = contenedor.children[0];

		vista.scrollTop = 3300;
		virtual.render();
		assert.equal(creados.length, totalCreados);
		assert.equal(contenedor.children.length, 54);
		const indices = contenedor.children.map((nodo) => Number(nodo.dataset.indice));
		assert.equal(Math.min(...indices), 42);
		assert.equal(Math.max(...indices), 95);
		assert.ok(contenedor.children.includes(primerNodo));

		vista.scrollTop = 0;
		virtual.render();
		assert.equal(creados.length, totalCreados);
		assert.equal(contenedor.children.length, 36);
		assert.ok(contenedor.children.includes(primerNodo));
		assert.equal(contenedor.children[0].dataset.elemento, 'item:0');

		virtual.destruir();
	});
});

test('virtualización: actualización en caliente conserva el ancla y el foco', () => {
	conDomFalso((documento) => {
		const filas = filasDe(100);
		const { virtual, vista, contenedor } = crearVirtual('lista', filas, {
			scrollTop: 500,
			clientHeight: 800,
		});
		virtual.fijarFilas(filas, { conservarAncla: false });
		assert.equal(virtual.geometria.base, 104);
		const anclaVieja = virtual.capturarAncla();
		assert.equal(anclaVieja.id, 'item:11');

		const nodoAncla = contenedor.children.find((nodo) => nodo.dataset.elemento === 'item:11');
		assert.ok(nodoAncla);
		nodoAncla.focus();
		assert.equal(documento.activeElement, nodoAncla);

		const nuevas = [
			{ id: 'nuevo:0' },
			{ id: 'nuevo:1' },
			{ id: 'nuevo:2' },
			...filas,
		];
		virtual.fijarFilas(nuevas, { conservarAncla: true });

		assert.equal(vista.scrollTop, 608);
		const indiceAncla = nuevas.findIndex((fila) => fila.id === 'item:11');
		assert.equal(indiceAncla, 14);
		assert.equal(nodoAncla.style.top, `${14 * 36}px`);
		const posicion = 104 + Number(nodoAncla.style.top.replace('px', ''));
		assert.equal(posicion - vista.scrollTop, anclaVieja.offset);
		assert.equal(contenedor.children.includes(nodoAncla), true);
		assert.equal(documento.activeElement, nodoAncla);

		virtual.destruir();
	});
});

test('virtualización: si el ancla desaparece usa la siguiente', () => {
	conDomFalso(() => {
		const filas = filasDe(100);
		const { virtual, vista } = crearVirtual('lista', filas, {
			scrollTop: 500,
			clientHeight: 800,
		});
		virtual.fijarFilas(filas, { conservarAncla: false });
		const ancla = virtual.capturarAncla();
		assert.equal(ancla.id, 'item:11');

		const nuevas = filas.filter((fila) => fila.id !== 'item:11');
		virtual.fijarFilas(nuevas, { conservarAncla: true });
		assert.equal(vista.scrollTop, 464);
		const nodoSiguiente = virtual.nodos.get('item:12');
		assert.ok(nodoSiguiente);
		assert.equal(nodoSiguiente.dataset.indice, String(11));
		assert.equal(nodoSiguiente.style.top, `${11 * 36}px`);
		assert.equal(104 + 11 * 36 - vista.scrollTop, 36);

		virtual.destruir();
	});
});

test('virtualización: si el elemento enfocado desaparece el foco queda en el contenedor', () => {
	conDomFalso((documento) => {
		const filas = filasDe(20);
		const { virtual, contenedor } = crearVirtual('lista', filas, {
			scrollTop: 0,
			clientHeight: 800,
		});
		virtual.fijarFilas(filas, { conservarAncla: false });
		const nodoEnfocado = contenedor.children.find((nodo) => nodo.dataset.elemento === 'item:3');
		assert.ok(nodoEnfocado);
		nodoEnfocado.focus();
		assert.equal(documento.activeElement, nodoEnfocado);

		const nuevas = filas.filter((fila) => fila.id !== 'item:3');
		virtual.fijarFilas(nuevas, { conservarAncla: true });
		assert.equal(documento.activeElement, contenedor);

		virtual.destruir();
	});
});
