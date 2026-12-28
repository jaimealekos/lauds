// Huecos con nombre de las vistas: cada módulo aporta nodos en su orden de registro.

function limpiarNodos(nodos) {
	for (const nodo of nodos || []) {
		if (!nodo) continue;
		try {
			if (typeof nodo._desmontar === 'function') nodo._desmontar();
		} catch (error) {
			console.error('Error al desmontar una aportación:', error);
		}
	}
}

function quitarNodo(nodo, contenedor) {
	if (!nodo) return;
	if (typeof nodo.remove === 'function' && nodo.parentNode === contenedor) nodo.remove();
}

export class Huecos {
	constructor(opciones = {}) {
		this.obtenerCtx = typeof opciones === 'function'
			? opciones
			: () => opciones.ctx || {};
		this.aportaciones = [];
		this._porContenedor = new Map();
	}

	registrar(modulo, aportaciones) {
		if (!aportaciones || typeof aportaciones !== 'object') return;
		this.aportaciones.push({ modulo, aportaciones: { ...aportaciones } });
	}

	pintar(nombre, contenedor, datos = {}) {
		if (!contenedor) return;
		const ctx = this.obtenerCtx() || {};
		const previo = this._porContenedor.get(contenedor) || null;
		const idElemento = datos && datos.id !== undefined && datos.id !== null ? datos.id : null;
		const puedeActualizar = !!(previo && previo.nombre === nombre
			&& idElemento !== null
			&& previo.id === idElemento
			&& previo.nodos instanceof Map);

		if (puedeActualizar) {
			this._actualizarHueco(nombre, contenedor, datos, ctx, previo, idElemento);
			return;
		}

		this.limpiar(contenedor);
		const nodos = new Map();
		for (const { modulo, aportaciones } of this.aportaciones) {
			const fn = aportaciones[nombre];
			if (typeof fn !== 'function') continue;
			try {
				const nodo = fn(ctx, datos);
				if (!nodo) continue;
				nodos.set(modulo, nodo);
				if (typeof contenedor.appendChild === 'function') contenedor.appendChild(nodo);
			} catch (error) {
				console.error(`La aportación "${nombre}" del módulo ${modulo} falló:`, error);
			}
		}
		this._porContenedor.set(contenedor, { nombre, id: idElemento, nodos });
	}

	_actualizarHueco(nombre, contenedor, datos, ctx, previo, idElemento) {
		const nodos = new Map();
		const deseados = [];
		const desmontados = new Set();
		for (const { modulo, aportaciones } of this.aportaciones) {
			const fn = aportaciones[nombre];
			if (typeof fn !== 'function') continue;
			const anterior = previo.nodos.get(modulo) || null;
			let nodo = null;
			if (anterior && typeof anterior._actualizar === 'function') {
				try {
					anterior._actualizar(datos);
					nodo = anterior;
				} catch (error) {
					console.error(`La actualización de "${nombre}" del módulo ${modulo} falló:`, error);
				}
			}
			if (!nodo) {
				if (anterior) {
					limpiarNodos([anterior]);
					desmontados.add(anterior);
					quitarNodo(anterior, contenedor);
				}
				try {
					nodo = fn(ctx, datos);
				} catch (error) {
					console.error(`La aportación "${nombre}" del módulo ${modulo} falló:`, error);
					nodo = null;
				}
			}
			if (!nodo) continue;
			nodos.set(modulo, nodo);
			deseados.push(nodo);
		}

		const conservados = new Set(deseados);
		for (const anterior of previo.nodos.values()) {
			if (conservados.has(anterior) || desmontados.has(anterior)) continue;
			limpiarNodos([anterior]);
			quitarNodo(anterior, contenedor);
		}
		for (const hijo of [...(contenedor.children || [])]) {
			if (conservados.has(hijo)) continue;
			if (typeof hijo.remove === 'function') hijo.remove();
		}

		// Coloca los nodos en el orden de registro sin mover los que ya están bien.
		// Así un nodo actualizado (con foco dentro) no se despega del documento.
		deseados.forEach((nodo, indice) => {
			const actuales = contenedor.children || [];
			if (actuales[indice] === nodo) return;
			const referencia = actuales[indice] || null;
			if (typeof contenedor.insertBefore === 'function') {
				contenedor.insertBefore(nodo, referencia);
			} else if (typeof contenedor.appendChild === 'function') {
				contenedor.appendChild(nodo);
			}
		});

		this._porContenedor.set(contenedor, { nombre, id: idElemento, nodos });
	}

	limpiar(contenedor) {
		if (!contenedor) return;
		const registro = this._porContenedor.get(contenedor);
		const previos = registro
			? (Array.isArray(registro) ? registro : [...(registro.nodos ? registro.nodos.values() : [])])
			: [];
		limpiarNodos(previos);
		this._porContenedor.delete(contenedor);
		if (typeof contenedor.replaceChildren === 'function') {
			contenedor.replaceChildren();
		} else if (Array.isArray(contenedor.children)) {
			for (const hijo of [...contenedor.children]) {
				if (hijo && typeof hijo.remove === 'function') hijo.remove();
			}
		}
	}
}

export function crearHuecos(opciones = {}) {
	return new Huecos(opciones);
}
