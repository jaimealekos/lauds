// Utilidades compartidas entre vistas.
import { filasVisibles } from '../virtual.js';

export function intentar(fn) {
	try {
		return Promise.resolve(fn());
	} catch (error) {
		return Promise.reject(error);
	}
}

export async function copiarAlPortapapeles(texto) {
	const portapapeles = globalThis.navigator && globalThis.navigator.clipboard;
	if (!portapapeles || typeof portapapeles.writeText !== 'function') {
		throw new Error('el navegador no permite copiar al portapapeles');
	}
	await portapapeles.writeText(texto);
}

export function notificar(documento, opciones, texto, error = false) {
	if (opciones && typeof opciones.tostar === 'function') {
		opciones.tostar(texto, error);
		return;
	}
	if (!documento || typeof documento.getElementById !== 'function') return;
	const region = documento.getElementById('tostadas');
	if (!region) return;
	const tostada = documento.createElement('div');
	tostada.className = `tostada${error ? ' err' : ''}`;
	tostada.textContent = texto;
	region.appendChild(tostada);
	const temporizador = setTimeout(() => tostada.remove(), 4000);
	if (temporizador && typeof temporizador.unref === 'function') temporizador.unref();
}

async function leerCuerpo(respuesta) {
	if (!respuesta || typeof respuesta !== 'object') return respuesta;
	const tieneEstado = typeof respuesta.status === 'number' || typeof respuesta.ok === 'boolean';
	if (!tieneEstado && typeof respuesta.text !== 'function' && typeof respuesta.json !== 'function') {
		return respuesta;
	}
	let texto = '';
	let cuerpo = null;
	try {
		if (typeof respuesta.text === 'function') texto = await respuesta.text();
		else if (typeof respuesta.json === 'function') cuerpo = await respuesta.json();
	} catch (error) {
		if (!tieneEstado || (respuesta.ok !== false && !(Number(respuesta.status) >= 400))) return null;
	}
	if (cuerpo === null && texto) {
		try {
			cuerpo = JSON.parse(texto);
		} catch {
			cuerpo = null;
		}
	}
	const esOk = typeof respuesta.ok === 'boolean'
		? respuesta.ok
		: !(Number(respuesta.status) >= 400);
	if (!esOk) {
		const mensaje = cuerpo && typeof cuerpo.error === 'string' && cuerpo.error
			? cuerpo.error
			: (Number.isFinite(Number(respuesta.status))
				? `el servidor respondió ${respuesta.status}`
				: texto || 'la petición falló');
		const error = new Error(mensaje);
		if (Number.isFinite(Number(respuesta.status))) error.status = Number(respuesta.status);
		error.cuerpo = cuerpo;
		throw error;
	}
	return cuerpo;
}

export async function peticionJson(api, fetchFn, ruta, opciones = {}) {
	if (api && typeof api.peticion === 'function') {
		return api.peticion(ruta, opciones);
	}
	const traer = fetchFn
		|| (api && typeof api.fetch === 'function' ? api.fetch.bind(api) : null)
		|| (typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : null);
	if (!traer) throw new Error('El navegador no permite hacer peticiones al servidor');
	const init = {
		method: opciones.metodo || 'GET',
		headers: { Accept: 'application/json' },
	};
	if (opciones.cuerpo !== undefined) {
		init.headers['Content-Type'] = 'application/json';
		init.body = JSON.stringify(opciones.cuerpo);
	}
	const respuesta = await traer(ruta, init);
	const cuerpo = await leerCuerpo(respuesta);
	if (cuerpo === null || cuerpo === undefined) return {};
	return cuerpo;
}

// ---- Piezas comunes de pintado de fichas y personas ----

export function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

export function pintarLineaMeta(contenedor, partes, documento) {
	const limpias = (partes || []).filter((parte) => {
		if (parte === null || parte === undefined) return false;
		if (typeof parte === 'string') return parte.length > 0;
		return true;
	});
	contenedor.replaceChildren();
	limpias.forEach((parte, indice) => {
		if (indice > 0) {
			const sep = crearElemento(documento, 'span', 'meta-sep', '·');
			sep.setAttribute('aria-hidden', 'true');
			contenedor.appendChild(sep);
		}
		const item = crearElemento(documento, 'span', 'meta-item');
		if (typeof parte === 'string') item.textContent = parte;
		else item.appendChild(parte);
		contenedor.appendChild(item);
	});
	return contenedor;
}

const ICONO_VACIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';

export function crearVacio(documento, titulo, texto) {
	const vacio = crearElemento(documento, 'div', 'vacio');
	const icono = crearElemento(documento, 'div', 'vacio-icono');
	icono.innerHTML = ICONO_VACIO;
	vacio.appendChild(icono);
	vacio.appendChild(crearElemento(documento, 'div', 'vacio-titulo', titulo));
	if (texto) vacio.appendChild(crearElemento(documento, 'div', 'vacio-texto', texto));
	return vacio;
}

export function crearPanelCarga(documento, alto = 120) {
	const panel = crearElemento(documento, 'div', 'panel panel-carga');
	panel.style.height = `${alto}px`;
	return panel;
}

export function cambioAfecta(evento, almacen, id, bibliotecaId) {
	if (!evento) return false;
	if (evento.ids && evento.ids.has(id)) return true;
	if (evento.bibliotecas && evento.bibliotecas.has(bibliotecaId)) return true;
	if (evento.ids && typeof almacen.elemento === 'function') {
		for (const cambiado of evento.ids) {
			const fila = almacen.elemento(cambiado);
			if (fila && fila.lib === bibliotecaId) return true;
		}
	}
	return false;
}

export function marcarVersionAplicada() {
	if (globalThis.performance && typeof globalThis.performance.mark === 'function') {
		globalThis.performance.mark('bib:version-aplicada');
	}
}

export function restaurarFocoElemento(raiz, id) {
	if (!raiz || !id) return false;
	let encontrado = null;
	const recorrer = (nodo) => {
		if (encontrado || !nodo) return;
		if (nodo.dataset && nodo.dataset.elemento === id) {
			encontrado = nodo;
			return;
		}
		for (const hijo of nodo.children || []) recorrer(hijo);
	};
	recorrer(raiz);
	if (!encontrado || typeof encontrado.focus !== 'function') return false;
	encontrado.focus({ preventScroll: true });
	return true;
}

const IDIOMA_POR_DEFECTO = 'es-ES';
const decimalesPorIdioma = new Map();
const notasPorIdioma = new Map();

function localeDe(valor) {
	if (typeof valor === 'string' && valor) return valor;
	if (valor && typeof valor === 'object' && typeof valor.idioma === 'string' && valor.idioma) {
		return valor.idioma;
	}
	return IDIOMA_POR_DEFECTO;
}

function formateadorDecimal(locale) {
	if (!decimalesPorIdioma.has(locale)) {
		decimalesPorIdioma.set(locale, new Intl.NumberFormat(locale, {
			minimumFractionDigits: 1,
			maximumFractionDigits: 1,
		}));
	}
	return decimalesPorIdioma.get(locale);
}

function formateadorNota(locale) {
	if (!notasPorIdioma.has(locale)) {
		notasPorIdioma.set(locale, new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }));
	}
	return notasPorIdioma.get(locale);
}

export function formatearCodec(codec) {
	if (!codec) return '';
	const texto = String(codec).trim();
	if (!texto) return '';
	const bajo = texto.toLowerCase();
	if (bajo === 'h264' || bajo === 'avc' || bajo === 'avc1') return 'H.264';
	if (bajo === 'hevc' || bajo === 'h265') return 'HEVC';
	if (bajo === 'mpeg4') return 'MPEG-4';
	return texto.toUpperCase();
}

export function formatearDecimal(valor, formato) {
	const numero = Number(valor);
	if (!Number.isFinite(numero)) return '';
	return formateadorDecimal(localeDe(formato)).format(numero);
}

// ---- Oficios y datos de personas en castellano ----

const CLAVES_OFICIO = {
	director: 'core.oficio.direccion',
	writer: 'core.oficio.guion',
	actor: 'core.oficio.interpretacion',
	actress: 'core.oficio.interpretacion',
	producer: 'core.oficio.produccion',
	cinematographer: 'core.oficio.fotografia',
	editor: 'core.oficio.montaje',
	composer: 'core.oficio.musica',
	production_designer: 'core.oficio.diseno_produccion',
	casting_director: 'core.oficio.casting',
	soundtrack: 'core.oficio.musica',
	camera_department: 'core.oficio.camara',
	miscellaneous: 'core.oficio.varios',
	production_department: 'core.oficio.produccion',
	assistant_director: 'core.oficio.ayudantia_direccion',
	sound_department: 'core.oficio.sonido',
	music_department: 'core.oficio.musica',
	art_department: 'core.oficio.departamento_arte',
	editorial_department: 'core.oficio.montaje',
	archive_footage: 'core.oficio.imagenes_archivo',
	production_manager: 'core.oficio.jefatura_produccion',
	visual_effects: 'core.oficio.efectos_visuales',
	animation_department: 'core.oficio.animacion',
	art_director: 'core.oficio.direccion_arte',
	script_department: 'core.oficio.guion',
	costume_department: 'core.oficio.vestuario',
	make_up_department: 'core.oficio.maquillaje',
	location_management: 'core.oficio.localizaciones',
	stunts: 'core.oficio.especialistas',
	transportation_department: 'core.oficio.transporte',
	sound: 'core.oficio.sonido',
	actress_department: 'core.oficio.interpretacion',
};

function traductorDe(ctx) {
	return ctx && typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);
}

export function minusculaInicial(texto, idioma) {
	const cadena = String(texto || '');
	if (!cadena) return '';
	return cadena.charAt(0).toLocaleLowerCase(localeDe(idioma)) + cadena.slice(1);
}

export function capitalizaInicial(texto, idioma) {
	const cadena = String(texto || '');
	if (!cadena) return '';
	return cadena.charAt(0).toLocaleUpperCase(localeDe(idioma)) + cadena.slice(1);
}

export function nombreOficio(role, ctx) {
	if (role === null || role === undefined || role === '') return '';
	const clave = CLAVES_OFICIO[role];
	return clave ? traductorDe(ctx)(clave) : String(role);
}

export function oficiosEnCastellano(professions, ctx) {
	if (!Array.isArray(professions)) return [];
	const nombres = professions.filter((profesion) => profesion !== null && profesion !== undefined && profesion !== '')
		.map((profesion) => nombreOficio(profesion, ctx));
	return [...new Set(nombres)];
}

export function textoOficios(professions, ctx) {
	const idioma = ctx && typeof ctx === 'object' ? ctx.idioma : ctx;
	const nombres = oficiosEnCastellano(professions, ctx).map((nombre) => minusculaInicial(nombre, idioma));
	if (!nombres.length) return '';
	const primero = capitalizaInicial(nombres[0], idioma);
	return [primero, ...nombres.slice(1)].join(', ');
}

export function textoOficiosAria(professions, ctx) {
	const idioma = ctx && typeof ctx === 'object' ? ctx.idioma : ctx;
	const nombres = oficiosEnCastellano(professions, ctx).map((nombre) => minusculaInicial(nombre, idioma));
	if (!nombres.length) return '';
	if (nombres.length === 1) return nombres[0];
	const y = traductorDe(ctx)('core.comun.y');
	if (nombres.length === 2) return `${nombres[0]} ${y} ${nombres[1]}`;
	return `${nombres.slice(0, -1).join(', ')} ${y} ${nombres[nombres.length - 1]}`;
}

export function aniosPersona(birth, death) {
	const nacimiento = Number(birth);
	if (!Number.isFinite(nacimiento) || nacimiento <= 0) return '';
	const fallecimiento = Number(death);
	if (Number.isFinite(fallecimiento) && fallecimiento > 0) {
		return `${nacimiento}–${fallecimiento}`;
	}
	return `${nacimiento}–`;
}

export function formatearNota(valor, formato) {
	const numero = Number(valor);
	if (!Number.isFinite(numero)) return '';
	if (formato && typeof formato.numero === 'function') return formato.numero(numero);
	return formateadorNota(localeDe(formato)).format(numero);
}

// ---- Lista virtualizada de filas (personas, búsqueda) ----

class ListaVirtual {
	constructor(opciones) {
		this.vistaEl = opciones.vistaEl;
		this.contenedor = opciones.contenedor;
		this.altoFila = opciones.altoFila;
		this.crearNodo = opciones.crearNodo;
		this.pintarNodo = opciones.pintarNodo;
		this.claveDe = opciones.claveDe
			|| ((item, indice) => (item && item.id !== undefined ? String(item.id) : `i:${indice}`));
		this.margenArriba = opciones.margenArriba ?? 2;
		this.margenAbajo = opciones.margenAbajo ?? 3;
		this.items = [];
		this.indiceExtra = -1;
		this.destruido = false;
		this.pendiente = false;
		this.idPendiente = null;
		this.nodos = new Map();
		this.libres = [];
		this._alScroll = () => this.programar();
		if (this.vistaEl) this.vistaEl.addEventListener('scroll', this._alScroll, { passive: true });
		if (this.contenedor) this.contenedor.style.position = 'relative';
	}

	base() {
		if (!this.vistaEl || !this.contenedor) return 0;
		if (typeof this.vistaEl.getBoundingClientRect === 'function'
			&& typeof this.contenedor.getBoundingClientRect === 'function') {
			const rVista = this.vistaEl.getBoundingClientRect();
			const rContenedor = this.contenedor.getBoundingClientRect();
			return rContenedor.top - rVista.top + (this.vistaEl.scrollTop || 0);
		}
		return Number.isFinite(this.contenedor.offsetTop) ? this.contenedor.offsetTop : 0;
	}

	altoDeVista() {
		if (this.vistaEl && Number.isFinite(this.vistaEl.clientHeight) && this.vistaEl.clientHeight > 0) {
			return this.vistaEl.clientHeight;
		}
		const estiloAlto = this.vistaEl && this.vistaEl.style
			? Number.parseFloat(this.vistaEl.style.height)
			: NaN;
		return Number.isFinite(estiloAlto) && estiloAlto > 0 ? estiloAlto : 800;
	}

	indicesVisibles() {
		const scroll = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop) ? this.vistaEl.scrollTop : 0;
		const rango = filasVisibles(scroll, this.altoDeVista(), {
			base: this.base(),
			paso: this.altoFila,
			altoElemento: this.altoFila,
			total: this.items.length,
			margenArriba: this.margenArriba,
			margenAbajo: this.margenAbajo,
		});
		const indices = [];
		if (rango.hasta >= rango.desde) {
			for (let i = rango.desde; i <= rango.hasta; i++) indices.push(i);
		}
		if (this.indiceExtra >= 0 && this.indiceExtra < this.items.length && !indices.includes(this.indiceExtra)) {
			indices.push(this.indiceExtra);
		}
		return indices;
	}

	render() {
		if (this.destruido) return;
		const necesarios = new Map();
		for (const indice of this.indicesVisibles()) {
			const item = this.items[indice];
			if (item !== undefined) necesarios.set(this.claveDe(item, indice), { item, indice });
		}
		this.retirar(necesarios);
		this.colocar(necesarios);
	}

	retirar(necesarios) {
		for (const [clave, nodo] of [...this.nodos]) {
			if (necesarios.has(clave)) continue;
			this.nodos.delete(clave);
			const activo = globalThis.document && globalThis.document.activeElement;
			if (activo && nodo.contains(activo)) nodo.blur();
			nodo.remove();
			this.libres.push(nodo);
		}
	}

	colocar(necesarios) {
		for (const [clave, { item, indice }] of necesarios) {
			let nodo = this.nodos.get(clave);
			if (!nodo) {
				nodo = this.libres.pop() || this.crearNodo();
				nodo.remove();
				this.nodos.set(clave, nodo);
			}
			if (nodo.parentNode !== this.contenedor) this.contenedor.appendChild(nodo);
			nodo.style.position = 'absolute';
			nodo.style.left = '0px';
			nodo.style.width = '100%';
			nodo.style.height = `${this.altoFila}px`;
			nodo.style.top = `${indice * this.altoFila}px`;
			if (item && item.id !== undefined) nodo.dataset.elemento = item.id;
			nodo.dataset.indice = String(indice);
			this.pintarNodo(nodo, item, indice);
		}
	}

	programar() {
		if (this.destruido || this.pendiente) return;
		this.pendiente = true;
		const usarRaf = typeof globalThis.requestAnimationFrame === 'function';
		const ejecutar = () => {
			this.pendiente = false;
			this.idPendiente = null;
			if (!this.destruido) this.render();
		};
		this.idPendiente = usarRaf
			? globalThis.requestAnimationFrame(ejecutar)
			: setTimeout(ejecutar, 0);
		this._cancelarPendiente = () => {
			if (usarRaf) globalThis.cancelAnimationFrame(this.idPendiente);
			else clearTimeout(this.idPendiente);
		};
	}

	fijar(items, opciones = {}) {
		this.items = Array.isArray(items) ? items : [];
		this.indiceExtra = Number.isInteger(opciones.indiceExtra) ? opciones.indiceExtra : -1;
		if (this.contenedor) this.contenedor.style.height = `${this.items.length * this.altoFila}px`;
		this.render();
	}

	refrescar() {
		this.render();
	}

	destruir() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.pendiente && this._cancelarPendiente) this._cancelarPendiente();
		if (this.vistaEl) this.vistaEl.removeEventListener('scroll', this._alScroll);
		for (const nodo of this.nodos.values()) nodo.remove();
		this.nodos.clear();
		this.libres.length = 0;
	}
}

export function crearListaVirtual(opciones) {
	return new ListaVirtual(opciones);
}
