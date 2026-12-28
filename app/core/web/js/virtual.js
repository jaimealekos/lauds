// Cálculos puros y virtualización de rejilla y lista.
export const HUECO_COL = 18;
const HUECO_FILA = 22;
const CABECERA_VISTA = 72;
const CABECERA_LISTA = 32;
const FILA_LISTA = 36;
const PIE_VISTA = 44;
const MARGEN_VISTA = 22; // --margen de css/app.css
const MARGEN_ARRIBA = 2;
const MARGEN_ABAJO = 3;

// Geometría de la rejilla según docs/diseno.md §6.2.
export function geometriaRejilla(anchoUtil, tamano, proporcion = 1.5) {
	const ancho = Math.max(0, Number(anchoUtil) || 0);
	const t = Number(tamano) > 0 ? Number(tamano) : 158;
	const columnas = Math.max(1, Math.floor((ancho + HUECO_COL) / (t + HUECO_COL)));
	const anchoTarjeta = Math.max(0, Math.floor((ancho - HUECO_COL * (columnas - 1)) / columnas));
	const portada = Math.round(anchoTarjeta * proporcion);
	const bloque = t < 124 ? 26 : 44;
	const altoTarjeta = portada + bloque;
	const paso = altoTarjeta + HUECO_FILA;
	return { columnas, ancho: anchoTarjeta, portada, bloque, altoTarjeta, paso };
}

// Alto total de una rejilla contando cabecera y pie de la vista.
export function esquemaRejilla(total, geo) {
	const filas = Math.ceil(Math.max(0, total) / geo.columnas);
	return CABECERA_VISTA + filas * geo.paso - HUECO_FILA + PIE_VISTA;
}

// Filas que hay que pintar entre el visibles reales más los márgenes.
export function filasVisibles(scrollTop, altoVista, opciones = {}) {
	const {
		base = 0,
		paso,
		altoElemento = paso,
		total,
		margenArriba = 2,
		margenAbajo = 3,
	} = opciones;
	if (!total || total <= 0 || !(paso > 0)) return { desde: 0, hasta: -1 };
	const primeraReal = Math.floor((scrollTop - base - altoElemento) / paso) + 1;
	const ultimaReal = Math.floor((scrollTop + altoVista - 1 - base) / paso);
	const primera = Math.min(total - 1, Math.max(0, primeraReal));
	const ultima = Math.min(total - 1, Math.max(0, ultimaReal));
	return {
		desde: Math.max(0, primera - margenArriba),
		hasta: Math.min(total - 1, ultima + margenAbajo),
	};
}

// Ancla del primer elemento visible: id, índice, desplazamiento y siguientes.
export function calcularAncla(ids, scrollTop, opciones = {}) {
	if (!ids || !ids.length) return null;
	const { base = 0, paso, columnas = 1, altoElemento = paso } = opciones;
	const totalFilas = Math.ceil(ids.length / columnas);
	let fila = Math.floor((scrollTop - base - altoElemento) / paso) + 1;
	if (!Number.isFinite(fila) || fila < 0) fila = 0;
	if (fila > totalFilas - 1) fila = totalFilas - 1;
	const indice = Math.min(ids.length - 1, fila * columnas);
	const posicion = base + fila * paso;
	return {
		id: ids[indice],
		indice,
		offset: posicion - scrollTop,
		siguientes: ids.slice(indice + 1),
		base,
		paso,
		columnas,
	};
}

// Nuevo scrollTop para que el ancla (o el siguiente que siga) quede en el mismo píxel.
export function scrollTopParaAncla(ancla, ids, opciones = {}) {
	if (!ancla || !ids || !ids.length) return null;
	const { base = ancla.base ?? 0, paso, columnas = 1 } = opciones;
	let indiceNuevo = ids.indexOf(ancla.id);
	let indiceViejo = ancla.indice;
	if (indiceNuevo === -1) {
		const siguientes = ancla.siguientes || [];
		for (let i = 0; i < siguientes.length; i++) {
			const encontrado = ids.indexOf(siguientes[i]);
			if (encontrado !== -1) {
				indiceNuevo = encontrado;
				indiceViejo = ancla.indice + 1 + i;
				break;
			}
		}
	}
	if (indiceNuevo === -1) return null;
	const viejoPaso = ancla.paso ?? paso;
	const viejasColumnas = ancla.columnas ?? columnas;
	const filaViejaAncla = Math.floor(ancla.indice / viejasColumnas);
	const filaViejaSuperviviente = Math.floor(indiceViejo / viejasColumnas);
	const desplazamiento = ancla.offset + (filaViejaSuperviviente - filaViejaAncla) * viejoPaso;
	const filaNueva = Math.floor(indiceNuevo / columnas);
	return base + filaNueva * paso - desplazamiento;
}

function clamp(valor, minimo, maximo) {
	return Math.min(maximo, Math.max(minimo, valor));
}

function ahoraFrame() {
	if (typeof requestAnimationFrame === 'function') {
		return { pedir: (fn) => requestAnimationFrame(fn), cancelar: (id) => cancelAnimationFrame(id) };
	}
	return {
		pedir: (fn) => setTimeout(fn, 16),
		cancelar: (id) => clearTimeout(id),
	};
}

// Controlador DOM de una rejilla o lista virtualizadas.
export class Virtual {
	constructor(opciones) {
		this.vista = opciones.vista;
		this.contenedor = opciones.contenedor;
		this.modo = opciones.modo === 'lista' ? 'lista' : 'rejilla';
		this.proporcion = opciones.proporcion || 1.5;
		this.tamano = opciones.tamano || 158;
		this.crearNodo = opciones.crearNodo;
		this.pintarNodo = opciones.pintarNodo;
		this.filas = [];
		this.geometria = null;
		this.nodos = new Map();
		this.libres = [];
		this.enfocado = 0;
		this.raf = 0;
		this.destruido = false;
		this._ignorarFocusIn = false;
		this._reloj = ahoraFrame();

		this._alScroll = () => this._programar();
		this._alKeyDown = (evento) => this._manejarTeclado(evento);
		this._alFocusIn = (evento) => this._manejarFocusIn(evento);

		this.vista.addEventListener('scroll', this._alScroll, { passive: true });
		this.contenedor.addEventListener('keydown', this._alKeyDown);
		this.contenedor.addEventListener('focusin', this._alFocusIn);
		this.contenedor.tabIndex = 0;

		if (typeof ResizeObserver === 'function') {
			this._resizeObserver = new ResizeObserver(() => {
				if (!this.destruido && this.contenedor.isConnected) this.recalcular();
			});
			this._resizeObserver.observe(this.vista);
		} else {
			this._alResize = () => {
				if (!this.destruido && this.contenedor.isConnected) this.recalcular();
			};
			window.addEventListener('resize', this._alResize);
		}
	}

	_actualizarGeometria() {
		if (this.modo === 'rejilla') {
			const anchoUtil = Math.max(0, this.vista.clientWidth - 2 * MARGEN_VISTA);
			const geo = geometriaRejilla(anchoUtil, this.tamano, this.proporcion);
			this.geometria = {
				...geo,
				base: CABECERA_VISTA,
				paso: geo.paso,
				columnas: geo.columnas,
				altoElemento: geo.altoTarjeta,
			};
			const filas = Math.ceil(this.filas.length / geo.columnas);
			this.contenedor.style.height = `${Math.max(0, filas * geo.paso - HUECO_FILA)}px`;
			this.contenedor.setAttribute('aria-rowcount', String(filas));
		} else {
			this.geometria = {
				base: CABECERA_VISTA + CABECERA_LISTA,
				paso: FILA_LISTA,
				columnas: 1,
				altoElemento: FILA_LISTA,
			};
			this.contenedor.style.height = `${this.filas.length * FILA_LISTA}px`;
			this.contenedor.setAttribute('aria-rowcount', String(this.filas.length));
		}
		this._reservarNodos();
	}

	_maximoFilasVisibles() {
		const geo = this.geometria;
		const alto = this.vista.clientHeight;
		if (!geo || !(alto > 0)) return 0;
		const reales = Math.max(1, Math.floor((alto + geo.altoElemento - 2) / geo.paso) + 1);
		return reales + MARGEN_ARRIBA + MARGEN_ABAJO;
	}

	_reservarNodos() {
		if (!this.geometria || !this.filas.length) return;
		const maximo = this._maximoFilasVisibles();
		if (!maximo) return;
		let capacidad;
		if (this.modo === 'rejilla') {
			const totalFilas = Math.ceil(this.filas.length / this.geometria.columnas);
			const filas = Math.min(totalFilas, maximo);
			capacidad = Math.min(this.filas.length, filas * this.geometria.columnas);
		} else {
			capacidad = Math.min(this.filas.length, maximo);
		}
		while (this.nodos.size + this.libres.length < capacidad) {
			this.libres.push(this.crearNodo());
		}
	}

	_ids() {
		const salida = new Array(this.filas.length);
		for (let i = 0; i < this.filas.length; i++) salida[i] = this.filas[i].id;
		return salida;
	}

	capturarAncla() {
		if (!this.filas.length || !this.geometria) return null;
		const geo = this.geometria;
		return calcularAncla(this._ids(), this.vista.scrollTop, {
			base: geo.base,
			paso: geo.paso,
			columnas: geo.columnas,
			altoElemento: geo.altoElemento,
		});
	}

	fijarFilas(filas, opciones = {}) {
		if (this.destruido) return;
		const activo = document.activeElement;
		const focoDentro = !!(activo && this.contenedor.contains(activo));
		const focoId = focoDentro && activo.dataset && activo.dataset.elemento !== undefined
			? activo.dataset.elemento
			: null;

		let ancla = opciones.ancla || null;
		if (!ancla && opciones.conservarAncla !== false && this.geometria && this.filas.length) {
			ancla = this.capturarAncla();
		}
		this.filas = filas || [];
		if (this.enfocado >= this.filas.length) this.enfocado = Math.max(0, this.filas.length - 1);
		this._actualizarGeometria();

		if (ancla) {
			const nuevoScroll = scrollTopParaAncla(ancla, this._ids(), {
				base: this.geometria.base,
				paso: this.geometria.paso,
				columnas: this.geometria.columnas,
			});
			if (nuevoScroll !== null) {
				const maxScroll = Math.max(0, this.vista.scrollHeight - this.vista.clientHeight);
				this.vista.scrollTop = clamp(nuevoScroll, 0, maxScroll);
			}
		} else if (Number.isFinite(opciones.scrollTop)) {
			const maxScroll = Math.max(0, this.vista.scrollHeight - this.vista.clientHeight);
			this.vista.scrollTop = clamp(opciones.scrollTop, 0, maxScroll);
		}

		const indiceFoco = focoId === null ? -1 : this.filas.findIndex((fila) => fila.id === focoId);
		if (indiceFoco !== -1) this.enfocado = indiceFoco;

		this._focoPerdido = focoDentro && focoId !== null && indiceFoco === -1;
		this._indiceFocoExtra = focoDentro && indiceFoco !== -1 ? indiceFoco : -1;
		this.render();
		this._indiceFocoExtra = -1;
		if (this._focoPerdido) {
			this._focoPerdido = false;
			this._ignorarFocusIn = true;
			this.contenedor.focus({ preventScroll: true });
			this._ignorarFocusIn = false;
		}
	}

	recalcular() {
		if (this.destruido) return;
		const ancla = this.filas.length && this.geometria ? this.capturarAncla() : null;
		this._actualizarGeometria();
		if (ancla) {
			const nuevoScroll = scrollTopParaAncla(ancla, this._ids(), {
				base: this.geometria.base,
				paso: this.geometria.paso,
				columnas: this.geometria.columnas,
			});
			if (nuevoScroll !== null) {
				const maxScroll = Math.max(0, this.vista.scrollHeight - this.vista.clientHeight);
				this.vista.scrollTop = clamp(nuevoScroll, 0, maxScroll);
			}
		}
		this.render();
	}

	fijarTamano(tamano) {
		if (this.destruido || this.modo !== 'rejilla') return;
		const valor = Number(tamano);
		if (!Number.isFinite(valor) || valor === this.tamano) return;
		this.tamano = valor;
		this.recalcular();
	}

	_programar() {
		if (this.destruido || this.raf || !this.contenedor.isConnected) return;
		this.raf = this._reloj.pedir(() => {
			this.raf = 0;
			if (!this.destruido) this.render();
		});
	}

	_indicesVisibles() {
		if (!this.filas.length) return [];
		const geo = this.geometria;
		const totalFilas = this.modo === 'rejilla'
			? Math.ceil(this.filas.length / geo.columnas)
			: this.filas.length;
		const rango = filasVisibles(this.vista.scrollTop, this.vista.clientHeight, {
			base: geo.base,
			paso: geo.paso,
			altoElemento: geo.altoElemento,
			total: totalFilas,
			margenArriba: MARGEN_ARRIBA,
			margenAbajo: MARGEN_ABAJO,
		});
		if (rango.hasta < rango.desde) return [];
		const indices = [];
		if (this.modo === 'rejilla') {
			const desde = rango.desde * geo.columnas;
			const hasta = Math.min(this.filas.length - 1, (rango.hasta + 1) * geo.columnas - 1);
			for (let i = desde; i <= hasta; i++) indices.push(i);
		} else {
			for (let i = rango.desde; i <= rango.hasta; i++) indices.push(i);
		}
		if (this._indiceFocoExtra >= 0 && !indices.includes(this._indiceFocoExtra)) {
			indices.push(this._indiceFocoExtra);
		}
		return indices;
	}

	render() {
		if (this.destruido) return;
		if (!this.geometria) this._actualizarGeometria();
		const geo = this.geometria;
		const indices = this._indicesVisibles();
		const necesarios = new Map();
		for (const indice of indices) {
			const fila = this.filas[indice];
			if (fila) necesarios.set(fila.id, indice);
		}

		let hayTabStop = false;
		for (const [id, nodo] of [...this.nodos]) {
			if (!necesarios.has(id)) {
				this.nodos.delete(id);
				if (nodo.contains(document.activeElement)) nodo.blur();
				nodo.remove();
				this.libres.push(nodo);
			}
		}

		for (const [id, indice] of necesarios) {
			const fila = this.filas[indice];
			let nodo = this.nodos.get(id);
			let nuevo = false;
			if (!nodo) {
				nodo = this.libres.pop();
				if (nodo) {
					nodo.remove();
				} else {
					nodo = this.crearNodo();
					nuevo = true;
				}
				this.nodos.set(id, nodo);
			}
			if (nodo.parentNode !== this.contenedor) {
				this.contenedor.appendChild(nodo);
			}
			nodo.dataset.elemento = id;
			nodo.dataset.indice = String(indice);
			if (this.modo === 'lista') {
				nodo.style.left = '0px';
				nodo.style.top = `${indice * FILA_LISTA}px`;
				nodo.style.width = '100%';
				nodo.style.height = `${FILA_LISTA}px`;
				nodo.setAttribute('aria-rowindex', String(indice + 1));
				nodo.removeAttribute('aria-colindex');
			} else {
				const col = indice % geo.columnas;
				const filaIdx = Math.floor(indice / geo.columnas);
				nodo.style.left = `${col * (geo.ancho + HUECO_COL)}px`;
				nodo.style.top = `${filaIdx * geo.paso}px`;
				nodo.style.width = `${geo.ancho}px`;
				nodo.style.height = `${geo.altoTarjeta}px`;
				nodo.setAttribute('aria-rowindex', String(filaIdx + 1));
				nodo.setAttribute('aria-colindex', String(col + 1));
			}
			const esActivo = indice === this.enfocado;
			nodo.tabIndex = esActivo ? 0 : -1;
			if (esActivo) hayTabStop = true;
			this.pintarNodo(nodo, fila, indice, geo, nuevo);
		}

		this.contenedor.tabIndex = hayTabStop ? -1 : 0;
	}

	_manejarFocusIn(evento) {
		if (this._ignorarFocusIn) return;
		if (evento.target === this.contenedor) {
			if (!this.filas.length) return;
			this._asegurarVisible(this.enfocado);
			this.render();
			const id = this.filas[this.enfocado]?.id;
			const nodo = id ? this.nodos.get(id) : null;
			if (nodo) nodo.focus({ preventScroll: true });
			return;
		}
		const objetivo = evento.target.closest?.('[data-elemento]');
		if (!objetivo || !this.contenedor.contains(objetivo)) return;
		const indice = Number(objetivo.dataset.indice);
		if (!Number.isInteger(indice)) return;
		this.enfocado = indice;
		for (const nodo of this.nodos.values()) {
			nodo.tabIndex = nodo === objetivo ? 0 : -1;
		}
		this.contenedor.tabIndex = -1;
	}

	_asegurarVisible(indice) {
		const geo = this.geometria;
		const fila = Math.floor(indice / geo.columnas);
		const top = geo.base + fila * geo.paso;
		const bottom = top + geo.altoElemento;
		const alto = this.vista.clientHeight;
		const margen = geo.paso;
		let st = this.vista.scrollTop;
		if (top < st) {
			st = Math.max(0, top - margen);
		} else if (bottom > st + alto) {
			st = bottom - alto + margen;
		}
		const maxScroll = Math.max(0, this.vista.scrollHeight - this.vista.clientHeight);
		st = clamp(st, 0, maxScroll);
		if (st !== this.vista.scrollTop) this.vista.scrollTop = st;
	}

	_manejarTeclado(evento) {
		if (this.destruido || !this.filas.length) return;
		const teclas = ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown', 'Home', 'End', 'PageUp', 'PageDown', 'Enter'];
		if (!teclas.includes(evento.key)) return;
		if (evento.altKey || evento.metaKey) return;
		if (evento.key === 'Enter') {
			if (evento.target === this.contenedor) {
				evento.preventDefault();
				const id = this.filas[this.enfocado]?.id;
				const nodo = id ? this.nodos.get(id) : null;
				if (nodo) nodo.click();
			}
			return;
		}
		const enNodo = evento.target.closest?.('[data-elemento]');
		let actual = enNodo && this.contenedor.contains(enNodo)
			? Number(enNodo.dataset.indice)
			: this.enfocado;
		if (!Number.isInteger(actual)) actual = this.enfocado;
		const total = this.filas.length;
		const columnas = this.geometria.columnas;
		const fila = Math.floor(actual / columnas);
		const filasPagina = Math.max(1, Math.floor(this.vista.clientHeight / this.geometria.paso));
		let destino = actual;
		switch (evento.key) {
			case 'ArrowLeft':
				if (this.modo === 'rejilla') destino = actual - 1;
				break;
			case 'ArrowRight':
				if (this.modo === 'rejilla') destino = actual + 1;
				break;
			case 'ArrowUp':
				destino = actual - columnas;
				break;
			case 'ArrowDown':
				destino = actual + columnas;
				break;
			case 'Home':
				if (evento.ctrlKey) destino = 0;
				else if (this.modo === 'rejilla') destino = fila * columnas;
				else destino = 0;
				break;
			case 'End':
				if (evento.ctrlKey) destino = total - 1;
				else if (this.modo === 'rejilla') destino = Math.min(total - 1, fila * columnas + columnas - 1);
				else destino = total - 1;
				break;
			case 'PageUp':
				destino = actual - filasPagina * columnas;
				break;
			case 'PageDown':
				destino = actual + filasPagina * columnas;
				break;
			default:
				break;
		}
		destino = Math.min(total - 1, Math.max(0, destino));
		evento.preventDefault();
		this.enfocado = destino;
		this._asegurarVisible(destino);
		if (this.raf) {
			this._reloj.cancelar(this.raf);
			this.raf = 0;
		}
		this.render();
		const id = this.filas[destino]?.id;
		const nodo = id ? this.nodos.get(id) : null;
		if (nodo) nodo.focus({ preventScroll: true });
	}

	destruir() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.raf) this._reloj.cancelar(this.raf);
		this.vista.removeEventListener('scroll', this._alScroll);
		this.contenedor.removeEventListener('keydown', this._alKeyDown);
		this.contenedor.removeEventListener('focusin', this._alFocusIn);
		if (this._resizeObserver) this._resizeObserver.disconnect();
		if (this._alResize) window.removeEventListener('resize', this._alResize);
		this.nodos.clear();
		this.libres = [];
		this.contenedor.replaceChildren();
	}
}
