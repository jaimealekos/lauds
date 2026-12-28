// Enrutado con History API, scroll y foco guardados en cada entrada.
const ID_SEGURO = /[A-Za-z0-9:._-]/;

export function codificarId(id) {
	const texto = String(id ?? '');
	let salida = '';
	for (const caracter of texto) {
		salida += ID_SEGURO.test(caracter) ? caracter : encodeURIComponent(caracter);
	}
	return salida;
}

export function decodificarId(segmento) {
	try {
		return decodeURIComponent(String(segmento ?? ''));
	} catch (error) {
		console.error('No se pudo decodificar el id de la ruta:', segmento, error);
		return String(segmento ?? '');
	}
}

// Recorre las rutas en orden de registro y devuelve la primera que reconoce la dirección.
export class Enrutador {
	constructor(rutas = []) {
		this.rutas = [];
		this.registrar(rutas);
	}

	registrar(rutas = []) {
		for (const ruta of rutas || []) {
			if (ruta && typeof ruta.analizar === 'function') this.rutas.push(ruta);
		}
	}

	resolver(pathname, search = '', params = null) {
		const consulta = params instanceof URLSearchParams
			? params
			: new URLSearchParams(search || '');
		for (const definicion of this.rutas) {
			let datos = null;
			try {
				datos = definicion.analizar(pathname, consulta);
			} catch (error) {
				console.error(`La ruta ${definicion.nombre || 'sin nombre'} falló al analizar ${pathname}:`, error);
				continue;
			}
			if (datos) return { definicion, ruta: datos };
		}
		return null;
	}

	// Atajo para los sitios que solo necesitan la ruta analizada.
	analizar(pathname, search = '') {
		const encontrada = this.resolver(pathname, search);
		if (encontrada) return encontrada.ruta;
		return { nombre: 'desconocida', ruta: String(pathname || '/') };
	}
}

export function resolverRuta(rutas, pathname, search = '') {
	return new Enrutador(rutas).resolver(pathname, search);
}

export class Rutas {
	constructor(opciones = {}) {
		this.ventana = opciones.ventana || window;
		this.hist = this.ventana.history;
		this.loc = this.ventana.location;
		this.alCambiar = opciones.alCambiar || (() => {});
		this.leerEstado = opciones.leerEstado || (() => ({ scroll: 0, foco: null }));
		this.analizar = opciones.analizar || ((pathname) => ({
			nombre: 'desconocida',
			ruta: String(pathname || '/'),
		}));
		this.indice = 0;
		this.maxIndice = 0;
		this.rutaActual = { nombre: 'inicio' };
		this._iniciado = false;
		this._alPop = () => this._popstate();
		this._alClick = (evento) => this._click(evento);
	}

	iniciar() {
		if (this._iniciado) return;
		this._iniciado = true;
		const estadoInicial = this.hist.state;
		if (estadoInicial && Number.isInteger(estadoInicial.indice)) {
			this.indice = estadoInicial.indice;
			this.maxIndice = Math.max(this.maxIndice, this.indice);
		} else {
			const estado = { indice: 0, scroll: 0, foco: null };
			this.hist.replaceState(estado, '', this.loc.pathname + this.loc.search + this.loc.hash);
		}
		this.ventana.addEventListener('popstate', this._alPop);
		this.ventana.document.addEventListener('click', this._alClick);
		this.rutaActual = this.analizar(this.loc.pathname, this.loc.search);
		this.alCambiar(this.rutaActual, {
			pop: false,
			inicial: true,
			estado: this.hist.state || {},
		});
	}

	destruir() {
		if (!this._iniciado) return;
		this._iniciado = false;
		this.ventana.removeEventListener('popstate', this._alPop);
		this.ventana.document.removeEventListener('click', this._alClick);
	}

	guardarEstadoActual() {
		const estadoPrevio = this.hist.state || {};
		const actual = this.leerEstado() || {};
		this.hist.replaceState({
			...estadoPrevio,
			indice: this.indice,
			scroll: actual.scroll ?? 0,
			foco: actual.foco ?? null,
		}, '', this.loc.pathname + this.loc.search + this.loc.hash);
	}

	navegar(url, opciones = {}) {
		const destino = String(url || '/');
		if (opciones.reemplazar) {
			const previo = this.hist.state || { indice: this.indice, scroll: 0, foco: null };
			const estado = { ...previo, ...(opciones.estado || {}), indice: this.indice };
			if (!('scroll' in (opciones.estado || {}))) {
				const actual = this.leerEstado() || {};
				estado.scroll = actual.scroll ?? previo.scroll ?? 0;
				estado.foco = actual.foco ?? previo.foco ?? null;
			}
			this.hist.replaceState(estado, '', destino);
			this.rutaActual = this.analizar(this.loc.pathname, this.loc.search);
			this.alCambiar(this.rutaActual, {
				pop: false,
				reemplazo: true,
				estado,
			});
			return;
		}
		this.guardarEstadoActual();
		const nuevoIndice = this.indice + 1;
		this.indice = nuevoIndice;
		this.maxIndice = nuevoIndice;
		const estado = { indice: nuevoIndice, scroll: 0, foco: null, ...(opciones.estado || {}) };
		this.hist.pushState(estado, '', destino);
		this.rutaActual = this.analizar(this.loc.pathname, this.loc.search);
		this.alCambiar(this.rutaActual, {
			pop: false,
			estado,
		});
	}

	atras() {
		if (this.puedeAtras()) this.hist.back();
	}

	adelante() {
		if (this.puedeAdelante()) this.hist.forward();
	}

	puedeAtras() {
		return this.indice > 0;
	}

	puedeAdelante() {
		return this.indice < this.maxIndice;
	}

	_popstate() {
		const estado = this.hist.state || {};
		if (Number.isInteger(estado.indice)) {
			this.indice = estado.indice;
			if (this.indice > this.maxIndice) this.maxIndice = this.indice;
		}
		this.rutaActual = this.analizar(this.loc.pathname, this.loc.search);
		this.alCambiar(this.rutaActual, {
			pop: true,
			estado,
		});
	}

	_click(evento) {
		if (evento.defaultPrevented || evento.button !== 0) return;
		if (evento.metaKey || evento.ctrlKey || evento.shiftKey || evento.altKey) return;
		const enlace = evento.target && evento.target.closest
			? evento.target.closest('a[href]')
			: null;
		if (!enlace) return;
		if (enlace.target && enlace.target !== '_self') return;
		if (enlace.hasAttribute('download')) return;
		if (enlace.hasAttribute('data-externo')) return;
		const href = enlace.getAttribute('href');
		if (!href || href.startsWith('#') || href.startsWith('javascript:')) return;
		let url;
		try {
			url = new URL(enlace.href, this.loc.href);
		} catch {
			return;
		}
		if (url.origin !== this.loc.origin) return;
		evento.preventDefault();
		this.navegar(url.pathname + url.search + url.hash);
	}
}
