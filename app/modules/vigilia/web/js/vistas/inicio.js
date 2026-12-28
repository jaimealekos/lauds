// Inicio de vídeo, hermano del de música: saludo y tres estanterías con
// estrenos, películas a medias y el fondo del armario.
// El servidor solo da ids; lo que se pinta sale del catálogo del navegador.
import { HUECO_COL, geometriaRejilla } from '/js/virtual.js';
import { formatoDe } from '/js/formato.js';
import { intentar } from '/js/vistas/comun.js';
import {
	crearPortada,
	elegirAnchoMiniatura,
	pintarPortada,
	rutaBiblioteca,
	rutaElemento,
} from '/biblioteca/js/publico.js';
import { rutaVer } from '../rutas.js';

const URL_INICIO = '/api/vigilia/home';
const TARJETAS_POR_ESTANTE = 12;
const FILAS_MINIMAS = 2;
const TAMANO_COMPACTO = 124;
const TAMANO_POR_DEFECTO = 158;
const MS_POR_MINUTO = 60000;
const TIPO_PELICULAS = 'movies';
const TIPOS_CUENTA = { [TIPO_PELICULAS]: 'peliculas', shows: 'series', videos: 'videos' };
const ICONO_VER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M8 5.2v13.6L19 12z" fill="currentColor"/></svg>';

// Lo último que dio el servidor y la tirada elegida: volver al Inicio no parte de cero.
let ultimosDatos = null;
let semilla = 0;

// Filas completas, dos como mínimo: igual que las estanterías de música.
export function tarjetasPorEstante(columnas) {
	const filas = Math.max(FILAS_MINIMAS, Math.round(TARJETAS_POR_ESTANTE / columnas));
	return columnas * filas;
}

export function claveSaludo(hora) {
	if (hora < 6 || hora >= 21) return 'vigilia.inicio.saludo_noche';
	return hora < 13 ? 'vigilia.inicio.saludo_dia' : 'vigilia.inicio.saludo_tarde';
}

function elemento(tag, clase, texto) {
	const nodo = document.createElement(tag);
	if (clase) nodo.className = clase;
	if (texto !== undefined) nodo.textContent = texto;
	return nodo;
}

class VistaInicio {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.api = opciones.api;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.navegar = opciones.navegar;
		this.dpr = opciones.dpr || 1;
		this.tamano = Number(opciones.tamano) || TAMANO_POR_DEFECTO;
		this.ctx = opciones.ctx;
		this.t = opciones.ctx.t;
		this.formato = formatoDe(opciones.ctx);
		this.datos = ultimosDatos;
		this.error = '';
		this.peticion = 0;
		this.destruido = false;
		this.ancho = 0;
	}

	iniciar() {
		this.armazon.fijarMigas([]);
		this.armazon.fijarControles(null);
		this.raiz = elemento('div', 'inicio-video');
		this.cabecera = elemento('div', 'hero');
		this.estantes = elemento('div');
		this.raiz.append(this.cabecera, this.estantes);
		this.contenidoEl.replaceChildren(this.raiz);
		this._desuscribir = this.almacen.alCambiar(() => this.pintar());
		if (typeof globalThis.ResizeObserver === 'function') {
			this._observador = new ResizeObserver(() => {
				if (this.raiz.clientWidth !== this.ancho) this.pintar();
			});
			this._observador.observe(this.raiz);
		}
		this.pintar();
		this.cargada = this.cargar(); // la espera la ventana de carga de la app
		return this;
	}

	cambiarTamano(valor) {
		this.tamano = Number(valor) || TAMANO_POR_DEFECTO;
		this.pintar();
	}

	desmontar() {
		this.destruido = true;
		if (this._desuscribir) this._desuscribir();
		if (this._observador) this._observador.disconnect();
	}

	cargar() {
		const turno = ++this.peticion;
		const url = semilla ? `${URL_INICIO}?seed=${semilla}` : URL_INICIO;
		return intentar(() => this.api.peticion(url)).then((datos) => {
			if (this.destruido || turno !== this.peticion) return;
			ultimosDatos = datos;
			this.datos = datos;
			this.error = '';
			this.pintar();
		}, (error) => {
			if (this.destruido || turno !== this.peticion) return;
			console.error('No se pudo cargar el Inicio de vídeo:', error);
			this.error = error.message || String(error);
			this.pintar();
		});
	}

	otraTirada() {
		semilla = Math.floor(Math.random() * 1e9) + 1;
		return this.cargar();
	}

	pintar() {
		if (this.destruido) return;
		this.ancho = this.raiz.clientWidth;
		// Dos portadas por fila como mínimo: con una, en el móvil cada estantería ocuparía doce pantallas.
		const mitad = Math.floor((this.ancho - HUECO_COL) / 2);
		this.geo = geometriaRejilla(this.ancho, Math.min(this.tamano, mitad));
		this._pintarCabecera();
		const nodos = [];
		if (this.error) nodos.push(this._crearError());
		if (this.datos) nodos.push(...this._crearEstantes());
		this.estantes.replaceChildren(...nodos);
	}

	_pintarCabecera() {
		const texto = elemento('div', 'hero-txt');
		texto.append(
			elemento('div', 'hero-tipo rotulo', this.t('vigilia.inicio.rotulo')),
			elemento('h1', 'hero-h1', this.t(claveSaludo(new Date().getHours()))),
			elemento('div', 'hero-meta', this._recuento()),
		);
		this.cabecera.replaceChildren(texto);
	}

	_recuento() {
		const totales = {};
		for (const { tipo, total } of this.almacen.bibliotecas()) {
			if (TIPOS_CUENTA[tipo]) totales[tipo] = (totales[tipo] || 0) + total;
		}
		return Object.keys(TIPOS_CUENTA)
			.filter((tipo) => totales[tipo] > 0)
			.map((tipo) => this.t(`vigilia.inicio.n_${TIPOS_CUENTA[tipo]}`, {
				n: totales[tipo],
				cantidad: this.formato.cifra(totales[tipo]),
			}))
			.join(' · ');
	}

	_crearEstantes() {
		const { premieres, resume, closet } = this.datos;
		const otra = elemento('button', 'ver-todo', this.t('vigilia.inicio.otra_tirada'));
		otra.type = 'button';
		otra.title = this.t('vigilia.inicio.otra_tirada_titulo');
		otra.addEventListener('click', () => this.otraTirada());
		return [
			this._crearEstante('vigilia.inicio.estrenos', premieres.map((id) => ({ id })), this._crearVerTodo()),
			this._crearEstante('vigilia.inicio.a_medias', resume),
			this._crearEstante('vigilia.inicio.armario', closet.map((id) => ({ id, olvidada: true })), otra),
		].filter(Boolean);
	}

	// «Ver todo» lleva a la mayor biblioteca de películas, de más nueva a más antigua.
	_crearVerTodo() {
		const mayor = this.almacen.bibliotecas()
			.filter(({ tipo }) => tipo === TIPO_PELICULAS)
			.sort((a, b) => b.total - a.total)[0];
		if (!mayor) return null;
		const enlace = elemento('a', 'ver-todo', this.t('vigilia.inicio.ver_todo'));
		enlace.href = rutaBiblioteca(mayor.id, { vista: 'rejilla', orden: 'anio', desc: true });
		return enlace;
	}

	// Sin nada que enseñar no hay estantería.
	_crearEstante(clave, entradas, accion) {
		const tarjetas = [];
		const tope = tarjetasPorEstante(this.geo.columnas);
		for (const entrada of entradas) {
			if (tarjetas.length === tope) break;
			const fila = this.almacen.elemento(entrada.id);
			if (fila) tarjetas.push(this._crearTarjeta(fila, entrada));
		}
		if (!tarjetas.length) return null;
		const seccion = elemento('section', 'seccion');
		const cabecera = elemento('div', 'seccion-cab');
		cabecera.appendChild(elemento('h2', 'seccion-h2', this.t(clave)));
		if (accion) cabecera.appendChild(accion);
		const rejilla = elemento('div', 'rejilla');
		rejilla.style.gridTemplateColumns = `repeat(${this.geo.columnas}, ${this.geo.ancho}px)`;
		rejilla.append(...tarjetas);
		seccion.append(cabecera, rejilla);
		return seccion;
	}

	_crearTarjeta(fila, entrada) {
		const tarjeta = elemento('a', 'tarjeta');
		tarjeta.href = rutaElemento(fila.id);
		const { ancho, portada: alto } = this.geo;
		const portada = crearPortada();
		pintarPortada(portada, fila, {
			ancho,
			alto,
			url: this.almacen.miniatura(fila, elegirAnchoMiniatura(ancho, this.dpr)),
		});
		if (entrada.duration_ms) portada.appendChild(this._crearProgreso(entrada));
		const sub = this._subtitulo(fila, entrada);
		tarjeta.setAttribute('aria-label', sub ? `${fila.title}, ${sub}` : fila.title);
		tarjeta.append(
			portada,
			this._crearBotonVer(fila),
			elemento('div', 'tarjeta-t', fila.title),
			elemento('div', 'tarjeta-s num', sub),
		);
		tarjeta.classList.toggle('compacta', this.tamano < TAMANO_COMPACTO);
		return tarjeta;
	}

	_crearProgreso({ position_ms: posicion, duration_ms: duracion }) {
		const riel = elemento('div', 'inicio-progreso');
		const visto = elemento('div');
		visto.style.width = `${Math.min(100, (posicion / duracion) * 100)}%`;
		riel.appendChild(visto);
		return riel;
	}

	// Es un botón y no un enlace: la tarjeta entera ya es uno.
	_crearBotonVer(fila) {
		const boton = elemento('button', 'tarjeta-ver');
		boton.type = 'button';
		boton.title = this.t('vigilia.comun.reproducir');
		boton.setAttribute('aria-label', this.t('vigilia.inicio.reproducir_aria', { titulo: fila.title }));
		boton.style.top = `${this.geo.portada - 49}px`;
		boton.innerHTML = ICONO_VER;
		boton.addEventListener('click', (evento) => {
			evento.preventDefault();
			evento.stopPropagation();
			this.navegar(rutaVer(fila.id));
		});
		return boton;
	}

	_subtitulo(fila, entrada) {
		if (entrada.duration_ms) {
			const minutos = Math.max(1, Math.round((entrada.duration_ms - entrada.position_ms) / MS_POR_MINUTO));
			return this.t('vigilia.inicio.quedan', { n: minutos });
		}
		if (entrada.olvidada && fila.added) {
			return this.t('vigilia.inicio.sin_ver_desde', { anio: new Date(fila.added * 1000).getFullYear() });
		}
		return fila.year ? String(fila.year) : '';
	}

	_crearError() {
		const vacio = elemento('div', 'vacio');
		vacio.setAttribute('role', 'alert');
		const reintentar = elemento('button', 'btn', this.t('vigilia.comun.reintentar'));
		reintentar.type = 'button';
		reintentar.addEventListener('click', () => this.cargar());
		vacio.append(
			elemento('div', 'vacio-titulo', this.t('vigilia.inicio.error')),
			elemento('div', 'vacio-texto', this.error),
			reintentar,
		);
		return vacio;
	}
}

export function montarInicio(opciones) {
	return new VistaInicio(opciones).iniciar();
}
