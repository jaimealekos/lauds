// DOM falso mínimo para probar pintado y vistas sin navegador.
export class EstiloFalso {
	constructor() {
		this.propiedades = {};
	}
	setProperty(nombre, valor) {
		this.propiedades[nombre] = String(valor);
		this[nombre] = String(valor);
	}
	getPropertyValue(nombre) {
		return this.propiedades[nombre] || '';
	}
	removeProperty(nombre) {
		delete this.propiedades[nombre];
		delete this[nombre];
	}
}

export class NodoFalso {
	constructor(tag = 'div') {
		this.tagName = String(tag).toUpperCase();
		this.isFragmento = tag === '#fragment';
		this.children = [];
		this.parentNode = null;
		this.dataset = {};
		this.style = new EstiloFalso();
		this.attributes = {};
		this.listeners = new Map();
		this._tabIndex = -1;
		this.hidden = false;
		this._clases = new Set();
		this._texto = '';
		this._src = '';
		this.srcAsignaciones = 0;
		this._conectado = false;
		this.innerHTML = '';
		this._medidas = {
			clientWidth: 0,
			clientHeight: 0,
			scrollHeight: 0,
			offsetHeight: 0,
			offsetWidth: 0,
			scrollWidth: 0,
			offsetTop: 0,
		};
	}
	definirMedidas(medidas = {}) {
		for (const clave of Object.keys(this._medidas)) {
			if (medidas[clave] === undefined) continue;
			const valor = Number(medidas[clave]);
			if (!Number.isFinite(valor)) {
				throw new TypeError(`NodoFalso.definirMedidas: ${clave} no es un número válido`);
			}
			this._medidas[clave] = valor;
		}
		return this;
	}
	get clientWidth() { return this._medidas.clientWidth; }
	set clientWidth(_) { throw new TypeError('NodoFalso: clientWidth es de solo lectura'); }
	get clientHeight() { return this._medidas.clientHeight; }
	set clientHeight(_) { throw new TypeError('NodoFalso: clientHeight es de solo lectura'); }
	get scrollHeight() { return this._medidas.scrollHeight; }
	set scrollHeight(_) { throw new TypeError('NodoFalso: scrollHeight es de solo lectura'); }
	get offsetHeight() { return this._medidas.offsetHeight; }
	set offsetHeight(_) { throw new TypeError('NodoFalso: offsetHeight es de solo lectura'); }
	get offsetWidth() { return this._medidas.offsetWidth; }
	set offsetWidth(_) { throw new TypeError('NodoFalso: offsetWidth es de solo lectura'); }
	get scrollWidth() { return this._medidas.scrollWidth; }
	set scrollWidth(_) { throw new TypeError('NodoFalso: scrollWidth es de solo lectura'); }
	get offsetTop() { return this._medidas.offsetTop; }
	set offsetTop(_) { throw new TypeError('NodoFalso: offsetTop es de solo lectura'); }
	get title() { return this.attributes.title || ''; }
	set title(valor) { this.attributes.title = valor === null || valor === undefined ? '' : String(valor); }
	get tabIndex() { return this._tabIndex; }
	set tabIndex(valor) {
		const numero = Number(valor);
		this._tabIndex = Number.isFinite(numero) ? numero : -1;
		this.attributes.tabindex = String(this._tabIndex);
	}
	get type() { return this.attributes.type || ''; }
	set type(valor) { this.attributes.type = String(valor ?? ''); }
	get min() { return this.attributes.min || ''; }
	set min(valor) { this.attributes.min = String(valor ?? ''); }
	get max() { return this.attributes.max || ''; }
	set max(valor) { this.attributes.max = String(valor ?? ''); }
	get step() { return this.attributes.step || ''; }
	set step(valor) { this.attributes.step = String(valor ?? ''); }
	get value() { return this._value ?? this.attributes.value ?? ''; }
	set value(valor) {
		this._value = valor === null || valor === undefined ? '' : String(valor);
		this.attributes.value = this._value;
	}
	get className() {
		return [...this._clases].join(' ');
	}
	set className(valor) {
		this._clases = new Set(String(valor || '').split(/\s+/).filter(Boolean));
	}
	get classList() {
		const clases = this._clases;
		return {
			add(...nombres) {
				nombres.forEach((nombre) => clases.add(nombre));
			},
			remove(...nombres) {
				nombres.forEach((nombre) => clases.delete(nombre));
			},
			toggle(nombre, forzar) {
				const activo = forzar === undefined ? !clases.has(nombre) : !!forzar;
				if (activo) clases.add(nombre);
				else clases.delete(nombre);
				return activo;
			},
			contains(nombre) {
				return clases.has(nombre);
			},
		};
	}
	get textContent() {
		return this._texto + this.children.map((hijo) => hijo.textContent).join('');
	}
	set textContent(valor) {
		for (const hijo of this.children) hijo.parentNode = null;
		this.children = [];
		this._texto = valor === null || valor === undefined ? '' : String(valor);
	}
	get src() {
		return this._src;
	}
	set src(valor) {
		this._src = valor === null || valor === undefined ? '' : String(valor);
		this.attributes.src = this._src;
		this.srcAsignaciones++;
	}
	get isConnected() {
		return this._conectado || this.parentNode !== null;
	}
	addEventListener(tipo, fn) {
		if (!this.listeners.has(tipo)) this.listeners.set(tipo, new Set());
		this.listeners.get(tipo).add(fn);
	}
	removeEventListener(tipo, fn) {
		if (this.listeners.has(tipo)) this.listeners.get(tipo).delete(fn);
	}
	dispatch(tipo, evento) {
		for (const fn of [...(this.listeners.get(tipo) || [])]) fn(evento);
	}
	setAttribute(nombre, valor) {
		this.attributes[nombre] = String(valor);
	}
	removeAttribute(nombre) {
		delete this.attributes[nombre];
		if (nombre === 'src') this._src = '';
	}
	getAttribute(nombre) {
		return Object.prototype.hasOwnProperty.call(this.attributes, nombre)
			? this.attributes[nombre]
			: null;
	}
	appendChild(hijo) {
		if (hijo.isFragmento) {
			const copia = [...hijo.children];
			hijo.children = [];
			for (const nodo of copia) {
				nodo.parentNode = null;
				this.appendChild(nodo);
			}
			return hijo;
		}
		if (hijo.parentNode) hijo.remove();
		hijo.parentNode = this;
		this.children.push(hijo);
		return hijo;
	}
	append(...hijos) {
		for (const hijo of hijos) this.appendChild(hijo);
	}
	insertBefore(hijo, referencia) {
		if (hijo.isFragmento) {
			const copia = [...hijo.children];
			hijo.children = [];
			for (const nodo of copia) {
				nodo.parentNode = null;
				this.insertBefore(nodo, referencia);
			}
			return hijo;
		}
		if (hijo.parentNode) hijo.remove();
		const indice = this.children.indexOf(referencia);
		hijo.parentNode = this;
		if (indice === -1) this.children.push(hijo);
		else this.children.splice(indice, 0, hijo);
		return hijo;
	}
	replaceChildren(...hijos) {
		for (const hijo of this.children) hijo.parentNode = null;
		this.children = [];
		for (const hijo of hijos) this.appendChild(hijo);
	}
	remove() {
		if (!this.parentNode) return;
		const posicion = this.parentNode.children.indexOf(this);
		if (posicion !== -1) this.parentNode.children.splice(posicion, 1);
		this.parentNode = null;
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
		this.dispatch('focusin', { target: this });
	}
	blur() {
		if (globalThis.document && globalThis.document.activeElement === this) {
			globalThis.document.activeElement = null;
		}
	}
	select() {}
	setPointerCapture(id) { this.pointerCapture = id; }
	releasePointerCapture(id) { if (this.pointerCapture === id) this.pointerCapture = null; }
	click() {
		this.dispatch('click', { target: this, preventDefault() {} });
	}
}

export function crearDocumento(opciones = {}) {
	const porId = new Map();
	const documento = {
		activeElement: null,
		documentElement: new NodoFalso('html'),
		body: new NodoFalso('body'),
		createElement(tag) {
			return new NodoFalso(tag);
		},
		createDocumentFragment() {
			return new NodoFalso('#fragment');
		},
		getElementById(id) {
			return porId.get(id) || null;
		},
		querySelectorAll() {
			return [];
		},
		addEventListener() {},
		removeEventListener() {},
		registrar(id, nodo) {
			porId.set(id, nodo);
			return nodo;
		},
	};
	for (const [id, nodo] of Object.entries(opciones.ids || {})) porId.set(id, nodo);
	return documento;
}

export function buscarEnArbol(nodo, condicion) {
	if (condicion(nodo)) return nodo;
	for (const hijo of nodo.children) {
		const encontrado = buscarEnArbol(hijo, condicion);
		if (encontrado) return encontrado;
	}
	return null;
}

export function conEntornoFalso(documento, fn) {
	const documentoAnterior = globalThis.document;
	const ventanaAnterior = globalThis.window;
	const ventana = {
		addEventListener() {},
		removeEventListener() {},
	};
	globalThis.document = documento;
	globalThis.window = ventana;
	try {
		return fn();
	} finally {
		if (documentoAnterior === undefined) delete globalThis.document;
		else globalThis.document = documentoAnterior;
		if (ventanaAnterior === undefined) delete globalThis.window;
		else globalThis.window = ventanaAnterior;
	}
}
