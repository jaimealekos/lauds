// Registro de borrados: GET /api/biblioteca/health/deletions, tabla virtualizada y caché de sesión.
import {
	copiarAlPortapapeles,
	intentar,
	notificar,
	peticionJson,
	crearVacio,
} from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { Virtual } from '/js/virtual.js';

export const CLAVE_SESION = 'bibliotecario.borrados';

const formateadoresFecha = new Map();

function formateadorFechaHora(locale) {
	if (!formateadoresFecha.has(locale)) {
		formateadoresFecha.set(locale, new Intl.DateTimeFormat(locale, {
			day: '2-digit',
			month: '2-digit',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit',
			hourCycle: 'h23',
			timeZone: 'UTC',
		}));
	}
	return formateadoresFecha.get(locale);
}

function fechaHora(valor, formato) {
	if (!valor) return '';
	const fecha = valor instanceof Date ? valor : new Date(valor);
	if (Number.isNaN(fecha.getTime())) return String(valor);
	const locale = formato && formato.idioma ? formato.idioma : 'es-ES';
	try {
		return formateadorFechaHora(locale).format(fecha)
			.replaceAll('/', '-')
			.replace(', ', ' ');
	} catch {
		return String(valor);
	}
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function entradasDe(respuesta) {
	if (Array.isArray(respuesta)) return respuesta;
	if (respuesta && Array.isArray(respuesta.entries)) return respuesta.entries;
	throw new Error('la respuesta del registro de borrados no trae entradas');
}

export function leerUltimoRegistro(almacenamiento = globalThis.sessionStorage) {
	if (!almacenamiento || typeof almacenamiento.getItem !== 'function') return null;
	let texto;
	try {
		texto = almacenamiento.getItem(CLAVE_SESION);
	} catch (error) {
		console.warn('No se pudo leer el último registro de borrados:', error);
		return null;
	}
	if (!texto) return null;
	try {
		const datos = JSON.parse(texto);
		return entradasDe(datos);
	} catch (error) {
		console.warn('Último registro de borrados corrupto; se descarta:', error);
		try {
			almacenamiento.removeItem(CLAVE_SESION);
		} catch (errorLimpieza) {
			console.warn('No se pudo borrar el registro de borrados corrupto:', errorLimpieza);
		}
		return null;
	}
}

export function guardarUltimoRegistro(entradas, almacenamiento = globalThis.sessionStorage) {
	if (!almacenamiento || typeof almacenamiento.setItem !== 'function') return false;
	try {
		almacenamiento.setItem(CLAVE_SESION, JSON.stringify({ entries: entradas }));
		return true;
	} catch (error) {
		console.warn('No se pudo guardar el último registro de borrados:', error);
		return false;
	}
}

function ordenarRecientes(entradas) {
	return entradas
		.map((entrada, indice) => ({ entrada, indice }))
		.sort((a, b) => {
			const ta = a.entrada && a.entrada.time ? Date.parse(a.entrada.time) : NaN;
			const tb = b.entrada && b.entrada.time ? Date.parse(b.entrada.time) : NaN;
			if (Number.isFinite(ta) && Number.isFinite(tb) && ta !== tb) return tb - ta;
			return a.indice - b.indice;
		})
		.map(({ entrada }) => entrada);
}

function claveFila(entrada, indice, vistos) {
	const base = `${entrada && entrada.time ? entrada.time : ''}|${entrada && entrada.path ? entrada.path : ''}|${entrada && entrada.group_id ? entrada.group_id : ''}|${entrada && entrada.media_id ? entrada.media_id : ''}`;
	const n = vistos.get(base) || 0;
	vistos.set(base, n + 1);
	return `${base}|${n}`;
}

class VistaBorrados {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.contenidoEl = opciones.contenidoEl;
		this.vistaEl = opciones.vistaEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.api = opciones.api;
		this.fetch = opciones.fetch;
		this.tostar = opciones.tostar;
		this.almacenamiento = opciones.almacenamiento === undefined
			? globalThis.sessionStorage
			: opciones.almacenamiento;
		this.documento = globalThis.document;
		this.destruido = false;
		this.entries = null;
		this.error = null;
		this.cargando = false;
		this.virtual = null;
		this.raiz = crearElemento(this.documento, 'div', 'borrados');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([
				{ texto: this.t('biblioteca.salud.migas'), href: '/salud' },
				{ texto: this.t('biblioteca.borrados.titulo') },
			]);
			this.armazon.fijarControles(null);
		}
		const guardado = leerUltimoRegistro(this.almacenamiento);
		if (guardado !== null) {
			this.entries = ordenarRecientes(guardado);
			this.pintar();
			this.cargar();
		} else {
			this.pintar();
			this.cargar();
		}
		return this;
	}

	pedirRegistro() {
		return peticionJson(this.api, this.fetch, '/api/biblioteca/health/deletions');
	}

	cargar() {
		if (this.cargando || this.destruido) return;
		this.cargando = true;
		intentar(() => this.pedirRegistro())
			.then((respuesta) => {
				this.cargando = false;
				if (this.destruido) return;
				const entradas = ordenarRecientes(entradasDe(respuesta));
				this.entries = entradas;
				this.error = null;
				guardarUltimoRegistro(entradas, this.almacenamiento);
				this.pintar();
			})
			.catch((error) => {
				this.cargando = false;
				if (this.destruido) return;
				console.error('No se pudo leer el registro de borrados:', error);
				this.error = mensajeDe(error);
				this.entries = null;
				this.pintar();
			});
	}

	reintentar() {
		if (this.cargando) return;
		this.error = null;
		this.entries = null;
		this.pintar();
		this.cargar();
	}

	pintar() {
		const documento = this.documento;
		const scrollPrevio = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop)
			? this.vistaEl.scrollTop
			: null;
		if (this.virtual) {
			this.virtual.destruir();
			this.virtual = null;
		}
		const cabecera = crearElemento(documento, 'header', 'bib-cab borrados-cab');
		cabecera.appendChild(crearElemento(documento, 'h1', 'titulo-vista', this.t('biblioteca.borrados.titulo')));
		const cuenta = crearElemento(documento, 'span', 'bib-cuenta num');
		if (this.entries) {
			const n = this.entries.length;
			cuenta.textContent = this.t('biblioteca.borrados.n_entradas', { n, cantidad: this.formato.cifra(n) });
		}
		cabecera.appendChild(cuenta);

		const contenido = documento.createDocumentFragment();
		contenido.appendChild(cabecera);

		if (this.error) {
			const vacio = crearVacio(
				documento,
				this.t('biblioteca.borrados.error_titulo'),
				this.t('biblioteca.borrados.error_texto', { error: this.error }),
			);
			const boton = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.reintentar'));
			boton.type = 'button';
			boton.addEventListener('click', () => this.reintentar());
			vacio.appendChild(boton);
			contenido.appendChild(vacio);
			this.raiz.replaceChildren(contenido);
			return;
		}

		if (this.entries === null) {
			contenido.appendChild(this.crearTablaVacia());
			this.raiz.replaceChildren(contenido);
			return;
		}

		if (!this.entries.length) {
			contenido.appendChild(crearVacio(
				documento,
				this.t('biblioteca.borrados.vacio_titulo'),
				this.t('biblioteca.borrados.vacio_texto'),
			));
			this.raiz.replaceChildren(contenido);
			if (this.vistaEl) this.vistaEl.scrollTop = 0;
			return;
		}

		const tabla = crearElemento(documento, 'div', 'borrados-tabla');
		const cabeceraTabla = crearElemento(documento, 'div', 'borrados-cab-tabla');
		const columnas = [
			{ texto: this.t('biblioteca.borrados.col.fecha'), clase: 'rotulo' },
			{ texto: this.t('biblioteca.borrados.col.elemento'), clase: 'rotulo' },
			{ texto: this.t('biblioteca.borrados.col.tamano'), clase: 'rotulo col-der' },
			{ texto: this.t('biblioteca.borrados.col.resultado'), clase: 'rotulo' },
		];
		for (const columna of columnas) {
			cabeceraTabla.appendChild(crearElemento(documento, 'span', columna.clase, columna.texto));
		}
		tabla.appendChild(cabeceraTabla);
		const cuerpo = crearElemento(documento, 'div', 'borrados-cuerpo');
		tabla.appendChild(cuerpo);
		contenido.appendChild(tabla);
		this.raiz.replaceChildren(contenido);

		const vistos = new Map();
		const filas = this.entries.map((entrada, indice) => ({
			...(entrada || {}),
			id: claveFila(entrada || {}, indice, vistos),
			__original: entrada || {},
			__indice: indice,
		}));
		this.bibliotecas = new Map();
		this.virtual = new Virtual({
			vista: this.vistaEl,
			contenedor: cuerpo,
			modo: 'lista',
			crearNodo: () => this.crearNodoFila(),
			pintarNodo: (nodo, fila) => this.pintarNodoFila(nodo, fila),
		});
		this.virtual.fijarFilas(filas);
		if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
		this.virtual.render();
	}

	crearTablaVacia() {
		const documento = this.documento;
		const tabla = crearElemento(documento, 'div', 'borrados-tabla');
		const cabeceraTabla = crearElemento(documento, 'div', 'borrados-cab-tabla');
		const columnas = [
			this.t('biblioteca.borrados.col.fecha'),
			this.t('biblioteca.borrados.col.elemento'),
			this.t('biblioteca.borrados.col.tamano'),
			this.t('biblioteca.borrados.col.resultado'),
		];
		for (const columna of columnas) {
			cabeceraTabla.appendChild(crearElemento(documento, 'span', 'rotulo', columna));
		}
		tabla.appendChild(cabeceraTabla);
		const cuerpo = crearElemento(documento, 'div', 'borrados-cuerpo');
		cuerpo.style.height = `${8 * 48}px`;
		for (let i = 0; i < 8; i++) {
			const fila = crearElemento(documento, 'div', 'fila-borrado vacia');
			fila.style.position = 'absolute';
			fila.style.top = `${i * 48}px`;
			fila.style.height = '48px';
			cuerpo.appendChild(fila);
		}
		tabla.appendChild(cuerpo);
		return tabla;
	}

	crearNodoFila() {
		const documento = this.documento;
		const nodo = documento.createElement('div');
		nodo.className = 'fila-borrado';
		const fecha = crearElemento(documento, 'span', 'borrado-fecha num');
		const elemento = crearElemento(documento, 'span', 'borrado-elemento');
		const titulo = crearElemento(documento, 'span', 'borrado-titulo');
		const ruta = crearElemento(documento, 'span', 'borrado-ruta num');
		elemento.append(titulo, ruta);
		const tamano = crearElemento(documento, 'span', 'borrado-tamano num');
		const resultado = crearElemento(documento, 'span', 'borrado-resultado');
		nodo.append(fecha, elemento, tamano, resultado);
		nodo._campos = { fecha, titulo, ruta, tamano, resultado };
		const activarCopia = () => {
			const entrada = nodo._entrada;
			if (!entrada || !entrada.path) return;
			copiarAlPortapapeles(entrada.path)
				.then(() => notificar(documento, { tostar: this.tostar }, this.t('biblioteca.comun.ruta_copiada')))
				.catch((error) => {
					notificar(
						documento,
						{ tostar: this.tostar },
						this.t('biblioteca.comun.error_copiar_ruta', { motivo: mensajeDe(error) }),
						true,
					);
				});
		};
		nodo.addEventListener('click', () => activarCopia());
		nodo.addEventListener('keydown', (evento) => {
			if (evento.key === 'Enter' || evento.key === ' ') {
				if (typeof evento.preventDefault === 'function') evento.preventDefault();
				activarCopia();
			}
		});
		return nodo;
	}

	pintarNodoFila(nodo, fila) {
		const documento = this.documento;
		const entrada = fila.__original;
		nodo._entrada = entrada;
		const campos = nodo._campos;
		const fecha = fechaHora(entrada.time, this.formato);
		const titulo = entrada.title || entrada.item_id || '';
		const resultadoTexto = String(entrada.result || '');
		const esBorrado = resultadoTexto === 'borrado' || resultadoTexto.startsWith('borrado');
		const rutaTexto = esBorrado
			? String(entrada.path || '')
			: (resultadoTexto.startsWith('error')
				? resultadoTexto
				: this.t('biblioteca.borrados.resultado_error', { texto: resultadoTexto || this.t('biblioteca.borrados.desconocido') }));
		const tamano = entrada.size_bytes ? this.formato.tamano(entrada.size_bytes) : '';
		campos.fecha.textContent = fecha;
		campos.titulo.textContent = titulo;
		campos.ruta.textContent = rutaTexto;
		campos.ruta.classList.toggle('error-ruta', !esBorrado);
		campos.tamano.textContent = tamano;
		campos.resultado.replaceChildren();
		const etiqueta = crearElemento(
			documento,
			'span',
			`etiqueta-estado ${esBorrado ? 'exito' : 'error'}`,
			esBorrado ? this.t('biblioteca.borrados.resultado_borrado') : this.t('biblioteca.borrados.resultado_error_corto'),
		);
		campos.resultado.appendChild(etiqueta);
		const aria = [fecha, titulo, entrada.path || rutaTexto, tamano, esBorrado ? this.t('biblioteca.borrados.resultado_borrado') : this.t('biblioteca.borrados.resultado_error_corto')]
			.filter(Boolean)
			.join(' · ');
		nodo.setAttribute('aria-label', aria);
		nodo.title = aria;
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.virtual) this.virtual.destruir();
		this.raiz.remove();
	}
}

export function montarBorrados(opciones) {
	return new VistaBorrados(opciones).iniciar();
}
