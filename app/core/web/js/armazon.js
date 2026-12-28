// Armazón: rail, cabecera, controles, historial, buscador e indicador de estado.
import { PiezaModo } from './pieza-modo.js';
import { CambioMenu } from './cambio-menu.js';
import { crearFormato } from './formato.js';
import { esTipoMusica } from './modos.js';
import { codificarId } from './rutas.js';
import { RUTA_SALUD_MUSICA } from './modos.js';
import { pestanasDeRuta } from './pestanas.js';

const ICONOS = {
	// La misma casita que el menú de música (modules/lauds/web/js/icons.js, `casa`).
	casa: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3.5 11.4 12 4l8.5 7.4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/><path d="M5.6 10v9.5h4.2v-5.6h4.4v5.6h4.2V10" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	// Cámara de cine de dos bobinas.
	movie: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="7.6" cy="6.4" r="3.2" stroke="currentColor" stroke-width="1.9"/><circle cx="14.4" cy="7.1" r="2.5" stroke="currentColor" stroke-width="1.9"/><rect x="3" y="10.8" width="13" height="8.7" rx="1.7" stroke="currentColor" stroke-width="1.9"/><path d="M16 14l5-2.6v7.5L16 16.3" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	// Televisor antiguo: antena, pantalla abombada, mandos y patas.
	show: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M12 7.2L8.2 2.8M12 7.2l3.8-4.4M7.4 19l-1 2.2M16.6 19l1 2.2" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/><rect x="2.8" y="7.2" width="18.4" height="11.8" rx="2.6" stroke="currentColor" stroke-width="1.9"/><rect x="5.7" y="9.9" width="8.8" height="6.4" rx="2" stroke="currentColor" stroke-width="1.5"/><path d="M17.9 11h.01M17.9 14.6h.01" stroke="currentColor" stroke-width="2.3" stroke-linecap="round"/></svg>',
	music: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M9 18V6l10-2v12" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"/><circle cx="6.5" cy="18" r="2.5" stroke="currentColor" stroke-width="1.9"/><circle cx="16.5" cy="16" r="2.5" stroke="currentColor" stroke-width="1.9"/></svg>',
	video: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.9"/><path d="M10 9l5 3-5 3z" stroke="currentColor" stroke-width="1.9" stroke-linejoin="round"/></svg>',
	folder: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" stroke="currentColor" stroke-width="1.9"/></svg>',
	salud: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><polyline points="3 12 7 12 10 5 14 19 17 12 21 12" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	compresion: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M12 3v5m0 0L9.5 5.5M12 8l2.5-2.5M12 21v-5m0 0l-2.5 2.5M12 16l2.5 2.5" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	descargas: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M12 4v11m0 0l-4-4m4 4l4-4M5 20h14" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	estadisticas: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M12 2.6l2.3 5.9 5.9 2.3-5.9 2.3L12 19l-2.3-5.9L3.8 10.8l5.9-2.3z" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/><path d="M19 17.4l.9 2.2 2.2.9-2.2.9-.9 2.2-.9-2.2-2.2-.9 2.2-.9z" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	ok: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="1.9"/><path d="M8.5 12.5l2.2 2.2 4.8-5" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	sync: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M20 12a8 8 0 0 1-14.3 4.9M4 12a8 8 0 0 1 14.3-4.9" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/><path d="M4 17v-4h4M20 7v4h-4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	offline: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 3l18 18M7 17h9a4 4 0 0 0 2.5-7.1A5.5 5.5 0 0 0 9 7.5M6.5 9.5A4 4 0 0 0 7 17" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	menu: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 7h16M4 12h16M4 17h16" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/></svg>',
	atras: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M15 5l-7 7 7 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	adelante: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M9 5l7 7-7 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	lupa: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="11" cy="11" r="7" stroke="currentColor" stroke-width="2"/><path d="M16.5 16.5L21 21" stroke="currentColor" stroke-width="2" stroke-linecap="round"/></svg>',
	migas: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M9 6l6 6-6 6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	rejilla: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="4" y="4" width="6" height="6" rx="1" stroke="currentColor" stroke-width="1.9"/><rect x="14" y="4" width="6" height="6" rx="1" stroke="currentColor" stroke-width="1.9"/><rect x="4" y="14" width="6" height="6" rx="1" stroke="currentColor" stroke-width="1.9"/><rect x="14" y="14" width="6" height="6" rx="1" stroke="currentColor" stroke-width="1.9"/></svg>',
	lista: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 6h16M4 12h16M4 18h16" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/></svg>',
	ajustes: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="3" stroke="currentColor" stroke-width="1.9"/><path d="M12 3v2.2M12 18.8V21M3 12h2.2M18.8 12H21M5.6 5.6l1.6 1.6M16.8 16.8l1.6 1.6M18.4 5.6l-1.6 1.6M7.2 16.8l-1.6 1.6" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/></svg>',
	check: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
};

const ICONO_DISCO_PENDIENTE = '<svg viewBox="0 0 12 12" fill="none" aria-hidden="true"><circle cx="6" cy="6" r="5" stroke="currentColor" stroke-width="1.1"/><path d="M3.6 6a2.4 2.4 0 0 1 4-1.7M8.4 6a2.4 2.4 0 0 1-4 1.7" stroke="currentColor" stroke-width="1.1" stroke-linecap="round"/><path d="M7.6 3.4v1.5H6.1M4.4 8.6V7.1H6" stroke="currentColor" stroke-width="1.1" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const ICONO_DISCO_ERROR = '<svg viewBox="0 0 12 12" fill="none" aria-hidden="true"><circle cx="6" cy="6" r="5" fill="currentColor"/><path d="M6 3.2v3.4M6 8.4v.9" stroke="var(--ink-0)" stroke-width="1.4" stroke-linecap="round"/></svg>';

const CHECKS_GRAVES = ['perdido', 'roto', 'duplicado', 'dudosa'];

function totalGraves(salud) {
	if (!salud || !salud.cuentas || typeof salud.cuentas !== 'object') return 0;
	let total = 0;
	for (const check of CHECKS_GRAVES) {
		const valor = Number(salud.cuentas[check]);
		if (Number.isFinite(valor) && valor > 0) total += valor;
	}
	return total;
}

const CLAVE_ORDEN = {
	titulo: 'core.armazon.orden.titulo',
	anio: 'core.armazon.orden.anio',
	anadido: 'core.armazon.orden.anadido',
	tamano: 'core.armazon.orden.tamano',
};

function icono(nombre, clase = '') {
	const contenedor = document.createElement('span');
	if (clase) contenedor.className = clase;
	contenedor.innerHTML = ICONOS[nombre] || '';
	return contenedor;
}

function iconoBiblioteca(tipo) {
	if (tipo === 'movie' || tipo === 'movies') return 'movie';
	if (tipo === 'show' || tipo === 'shows') return 'show';
	if (esTipoMusica(tipo)) return 'music';
	if (tipo === 'video' || tipo === 'videos') return 'video';
	return 'folder';
}

export class Armazon {
	constructor(opciones = {}) {
		this.almacen = opciones.almacen;
		this.rutas = opciones.rutas;
		this.alBuscar = opciones.alBuscar || (() => {});
		this.alCambiarTamano = opciones.alCambiarTamano || (() => {});
		this.alCambiarVista = opciones.alCambiarVista || (() => {});
		this.alCambiarOrden = opciones.alCambiarOrden || (() => {});
		this.alCambiarModo = opciones.alCambiarModo || (() => {});
		this.alResolverModo = opciones.alResolverModo || (() => {});
		this.alElegirModo = opciones.alElegirModo || (() => {});
		this._hayEstadisticasMusica = true;
		this.modo = opciones.modoInicial === 'musica' ? 'musica' : 'video';
		this.rutaInicioVideo = opciones.rutaInicioVideo || '';
		this.tamanoInicial = opciones.tamanoInicial || 158;
		this.menus = Array.isArray(opciones.menus) ? opciones.menus : null;
		this.t = typeof opciones.t === 'function'
			? opciones.t
			: (opciones.ctx && typeof opciones.ctx.t === 'function' ? opciones.ctx.t : ((clave) => clave));
		this.ctx = opciones.ctx || null;
		this.formato = opciones.formato
			|| (opciones.ctx && opciones.ctx.formato)
			|| crearFormato();
		this.avisos = Array.isArray(opciones.avisos) ? opciones.avisos : [];
		this.documento = globalThis.document;
		this._rutaActual = { nombre: 'inicio' };
		this._moduloActual = null;
		this._definicionActual = null;
		this._estado = null;
		this._ultimoContacto = Date.now();
		this._recuentoCompresion = null;
		this._controles = null;
		this._menuAbierto = false;
		this._railAbierto = false;
		this._buscandoProgramatico = false;
		this._timers = [];
		this._railConstruido = false;
		this._railBibliotecas = new Map();
		this._railFirmaBibliotecas = '';
		this._navBibliotecas = null;
		this._railVacio = null;
		this._railOtros = new Map();
		this._railRotulo = null;
		this._piezaModo = null;
		this._rutaPendienteModo = null;
		this._pestanas = null;
		this.resuelve = typeof opciones.resuelve === 'function' ? opciones.resuelve : () => false;
		this.pathname = opciones.pathname || null;

		this.rail = this.documento.getElementById('rail');
		this.top = this.documento.getElementById('top');
		this.vista = this.documento.getElementById('vista');
		this.menuBtn = this.documento.getElementById('menu-movil');
		this.atrasBtn = this.documento.getElementById('atras');
		this.adelanteBtn = this.documento.getElementById('adelante');
		this.buscador = this.documento.getElementById('buscador');
		this.q = this.documento.getElementById('q');
		this.qAtajo = this.documento.getElementById('q-atajo');
		this.migas = this.documento.getElementById('migas');
		this.controles = this.documento.getElementById('controles-vista');
		this.tamSlider = this.documento.getElementById('tam-tarjeta');
		this.switchBtns = [...this.documento.querySelectorAll('#conmutador button')];
		this.ordenBtn = this.documento.getElementById('btn-orden');
		this.velo = this.documento.getElementById('velo');
		this.railModulos = null;
		this.topModulos = null;
		this._crearMenuOrden();
		this._crearPestanas();
	}

	_crearPestanas() {
		if (this._pestanas) return;
		if (!this.vista) return;
		let contenedor = this.vista.parentNode;
		if (!contenedor && typeof this.documento.querySelector === 'function') {
			contenedor = this.documento.querySelector('.centro');
		}
		if (!contenedor || typeof contenedor.insertBefore !== 'function') return;
		const nav = this.documento.createElement('nav');
		nav.className = 'pestanas';
		nav.hidden = true;
		if (this.vista.parentNode === contenedor) contenedor.insertBefore(nav, this.vista);
		else contenedor.appendChild(nav);
		this._pestanas = nav;
	}

	_pathnameActual(ruta = this._rutaActual) {
		if (typeof this.pathname === 'function') return String(this.pathname(ruta) || '');
		if (typeof this.pathname === 'string') return this.pathname;
		if (ruta && ruta.nombre === 'lauds' && typeof ruta.hash === 'string') {
			const resto = ruta.hash.startsWith('#/') ? ruta.hash.slice(2) : ruta.hash.replace(/^#/, '');
			const camino = resto.split(/[?#]/)[0];
			return `/lauds/${camino}`;
		}
		if (ruta && ruta.nombre === 'salud') return ruta.check ? `/salud/${ruta.check}` : '/salud';
		if (ruta && ruta.nombre === 'duplicado') return '/salud/duplicado';
		if (ruta && ruta.nombre === 'borrados') return '/salud/borrados';
		if (ruta && ruta.nombre === 'ajustes') return '/ajustes';
		if (ruta && ruta.nombre === 'inicio') return '/';
		if (ruta && ruta.nombre === 'desconocida' && ruta.ruta) return String(ruta.ruta);
		const loc = globalThis.location;
		return loc && typeof loc.pathname === 'string' ? loc.pathname : '/';
	}

	_esRutaDePestana(ruta) {
		if (!ruta || ruta.nombre !== 'lauds' || typeof ruta.hash !== 'string') return false;
		const pathname = this._pathnameActual(ruta);
		return pathname === '/lauds/revisar' || pathname.startsWith('/lauds/revisar/')
			|| pathname === '/lauds/config' || pathname.startsWith('/lauds/config/');
	}

	_pintarPestanas() {
		this._crearPestanas();
		const nav = this._pestanas;
		if (!nav) return;
		const datos = pestanasDeRuta(this._pathnameActual(), this.resuelve);
		if (!datos) {
			nav.hidden = true;
			if (typeof nav.replaceChildren === 'function') nav.replaceChildren();
			return;
		}
		nav.hidden = false;
		nav.setAttribute('aria-label', this.t(`core.pestanas.grupo.${datos.grupo}`));
		const enlaces = datos.pestanas.map((pestana) => {
			const enlace = this.documento.createElement('a');
			enlace.href = pestana.ruta;
			enlace.textContent = this.t(pestana.clave);
			if (pestana.activa) enlace.setAttribute('aria-current', 'page');
			return enlace;
		});
		if (typeof nav.replaceChildren === 'function') nav.replaceChildren(...enlaces);
		else {
			for (const hijo of nav.children || []) hijo.parentNode = null;
			nav.children = [];
			for (const enlace of enlaces) nav.appendChild(enlace);
		}
	}

	_formato() {
		return (this.ctx && this.ctx.formato) || this.formato;
	}

	_crearMenuOrden() {
		const menu = this.documento.createElement('div');
		menu.className = 'menu-orden';
		menu.id = 'menu-orden';
		menu.setAttribute('role', 'menu');
		menu.hidden = true;
		const grupos = [
			['titulo', 'anio', 'anadido', 'tamano'],
			['sentido-0', 'sentido-1'],
		];
		grupos.forEach((grupo, indice) => {
			if (indice > 0) {
				const sep = this.documento.createElement('div');
				sep.className = 'menu-sep';
				menu.appendChild(sep);
			}
			for (const clave of grupo) {
				const boton = this.documento.createElement('button');
				boton.type = 'button';
				boton.className = 'menu-item';
				boton.setAttribute('role', 'menuitemradio');
				boton.setAttribute('aria-checked', 'false');
				const etiqueta = this.documento.createElement('span');
				etiqueta.className = 'menu-etiqueta';
				if (clave.startsWith('sentido-')) {
					boton.dataset.sentido = clave.slice('sentido-'.length);
					etiqueta.textContent = this.t(clave === 'sentido-0'
						? 'core.armazon.orden.ascendente'
						: 'core.armazon.orden.descendente');
				} else {
					boton.dataset.orden = clave;
					etiqueta.textContent = this.t(CLAVE_ORDEN[clave]);
				}
				boton._etiqueta = etiqueta;
				boton.appendChild(etiqueta);
				const check = icono('check', 'menu-check');
				boton.appendChild(check);
				menu.appendChild(boton);
			}
		});
		this.controles.appendChild(menu);
		this.menuOrden = menu;
	}

	montar() {
		if (this.menuBtn) {
			this.menuBtn.innerHTML = ICONOS.menu;
			this.menuBtn.addEventListener('click', () => this.alternarRail());
		}
		if (this.atrasBtn) {
			this.atrasBtn.innerHTML = ICONOS.atras;
			this.atrasBtn.addEventListener('click', () => this.rutas.atras());
		}
		if (this.adelanteBtn) {
			this.adelanteBtn.innerHTML = ICONOS.adelante;
			this.adelanteBtn.addEventListener('click', () => this.rutas.adelante());
		}
		const lupa = this.buscador ? this.buscador.querySelector('.lupa') : null;
		if (lupa) lupa.innerHTML = ICONOS.lupa;
		if (this.tamSlider) {
			this.tamSlider.value = String(this.tamanoInicial);
			this.tamSlider.addEventListener('input', () => {
				const valor = Number(this.tamSlider.value);
				this.documento.documentElement.style.setProperty('--tam-tarjeta', `${valor}px`);
				this.alCambiarTamano(valor);
			});
		}
		for (const boton of this.switchBtns) {
			boton.addEventListener('click', () => {
				const vista = boton.dataset.vista;
				if (this._controles && this._controles.vista === vista) return;
				this.alCambiarVista(vista);
			});
		}
		if (this.ordenBtn) {
			this.ordenBtn.addEventListener('click', (evento) => {
				evento.stopPropagation();
				this._alternarMenuOrden();
			});
		}
		this.menuOrden.addEventListener('click', (evento) => {
			const item = evento.target.closest('.menu-item');
			if (!item) return;
			const actual = this._controles || { orden: 'titulo', desc: false };
			if (item.dataset.orden) {
				this._cerrarMenuOrden(false);
				this.alCambiarOrden(item.dataset.orden, actual.desc);
			} else if (item.dataset.sentido !== undefined) {
				const desc = item.dataset.sentido === '1';
				this._cerrarMenuOrden(false);
				this.alCambiarOrden(actual.orden, desc);
			}
		});
		this.menuOrden.addEventListener('keydown', (evento) => {
			if (evento.key === 'Escape') {
				evento.preventDefault();
				this._cerrarMenuOrden(true);
				return;
			}
			if (evento.key !== 'ArrowDown' && evento.key !== 'ArrowUp') return;
			const items = [...this.menuOrden.querySelectorAll('.menu-item')];
			const pos = items.indexOf(this.documento.activeElement);
			let siguiente = pos + (evento.key === 'ArrowDown' ? 1 : -1);
			if (siguiente < 0) siguiente = items.length - 1;
			if (siguiente >= items.length) siguiente = 0;
			evento.preventDefault();
			items[siguiente].focus();
		});
		this.documento.addEventListener('click', () => this._cerrarMenuOrden(false));
		if (this.velo) this.velo.addEventListener('click', () => this.cerrarRail());

		if (this.q) {
			this.q.addEventListener('input', () => {
				if (this.rutaCedida() || this._buscandoProgramatico) return;
				this._actualizarAtajoBuscador();
				this.alBuscar(this.q.value, { empujar: false });
			});
			this.q.addEventListener('keydown', (evento) => {
				if (this.rutaCedida()) return;
				if (evento.key === 'Escape') {
					evento.preventDefault();
					evento.stopPropagation();
					if (this.q.value) {
						this.q.value = '';
						this._actualizarAtajoBuscador();
						this.alBuscar('', { empujar: false });
					} else {
						this.vista.focus({ preventScroll: true });
					}
				} else if (evento.key === 'Enter') {
					evento.preventDefault();
					this.alBuscar(this.q.value, { empujar: true });
				}
			});
			this.q.addEventListener('blur', () => {
				if (this.rutaCedida()) return;
				if (!this._buscandoProgramatico && this.q.value) {
					this.alBuscar(this.q.value, { empujar: true });
				}
			});
		}
		if (this.vista) {
			this.vista.addEventListener('scroll', () => {
				if (this.top) this.top.classList.toggle('pegado', this.vista.scrollTop > 0);
			}, { passive: true });
		}
		this._actualizarAtajoBuscador();
		this.rail.addEventListener('click', (evento) => {
			const enlace = evento.target.closest('a');
			if (enlace) this.cerrarRail();
		});
		if (this.almacen) {
			this._desuscribirCambio = this.almacen.alCambiar(() => this.pintarRail());
			this._desuscribirEstado = this.almacen.alEstado((estado) => this._aplicarEstado(estado));
			this._aplicarEstado(this.almacen.estado);
		}
		this._timerEstado = setInterval(() => {
			if (this._estado && this._estado.red === 'conectado') this._pintarEstado();
		}, 30000);
		this._timers.push(this._timerEstado);
		this._crearPestanas();
		this.pintarRail();
		this._crearContenedoresHuecos();
		this._pintarHuecosModulos();
		this._actualizarHistorial();
	}

	refrescarTextos() {
		this._pintarPestanas();
		if (!this.rail) return;
		for (const boton of this.menuOrden.querySelectorAll('.menu-item')) {
			if (!boton._etiqueta) continue;
			if (boton.dataset.orden) boton._etiqueta.textContent = this.t(CLAVE_ORDEN[boton.dataset.orden]);
			else if (boton.dataset.sentido !== undefined) {
				boton._etiqueta.textContent = this.t(boton.dataset.sentido === '0'
					? 'core.armazon.orden.ascendente'
					: 'core.armazon.orden.descendente');
			}
		}
		this._railConstruido = false;
		this._railBibliotecas = new Map();
		this._railFirmaBibliotecas = '';
		this._navBibliotecas = null;
		this._railVacio = null;
		this._railSalud = null;
		this._railSaludEstado = null;
		this._railSaludNum = null;
		this._railCompresion = null;
		this._railCompresionNum = null;
		this._railOtros = new Map();
		this._railRotulo = null;
		this._piezaModo = null;
		this._estadoIcono = null;
		this._estadoTexto = null;
		this._estadoEnlace = null;
		this.pintarRail();
	}

	destruir() {
		if (this._desuscribirCambio) this._desuscribirCambio();
		if (this._desuscribirEstado) this._desuscribirEstado();
		for (const timer of this._timers) clearInterval(timer);
		this._timers = [];
	}

	_esVisibleEnModo(biblioteca) {
		const esMusica = iconoBiblioteca(biblioteca.tipo) === 'music';
		return this.modo === 'musica' ? esMusica : !esMusica;
	}

	_firmaBibliotecas(bibliotecas) {
		return bibliotecas
			.map((biblioteca) => `${biblioteca.id}\u0000${biblioteca.nombre}\u0000${biblioteca.tipo}`)
			.join('\u0001');
	}

	_crearNavBibliotecas(bibliotecas, total = bibliotecas.length) {
		for (const entrada of this._railBibliotecas.values()) entrada.enlace.remove();
		this._railBibliotecas.clear();
		for (const biblioteca of bibliotecas) {
			const enlace = this.documento.createElement('a');
			enlace.className = 'rail-fila';
			enlace.href = `/biblioteca/${codificarId(biblioteca.id)}`;
			enlace.dataset.bib = biblioteca.id;
			enlace.appendChild(icono(iconoBiblioteca(biblioteca.tipo), 'rail-icono'));
			const nombre = this.documento.createElement('span');
			nombre.className = 'rail-fila-t';
			nombre.textContent = biblioteca.nombre;
			enlace.appendChild(nombre);
			const numero = this.documento.createElement('span');
			numero.className = 'rail-fila-num num';
			enlace.appendChild(numero);
			this._navBibliotecas.appendChild(enlace);
			this._railBibliotecas.set(biblioteca.id, { enlace, numero });
		}
		if (this._railVacio) this._railVacio.hidden = total > 0;
	}

	_actualizarBibliotecasRail(bibliotecas, activa) {
		const visibles = bibliotecas.filter((biblioteca) => this._esVisibleEnModo(biblioteca));
		const firma = `${this.modo}\u0002${this._firmaBibliotecas(visibles)}`;
		if (firma !== this._railFirmaBibliotecas) {
			this._crearNavBibliotecas(visibles, bibliotecas.length);
			this._railFirmaBibliotecas = firma;
		}
		// El menú de vídeo empieza como el de música: casita y opciones, sin rótulo.
		const enVideo = this.modo === 'video';
		if (this._railInicio) this._railInicio.hidden = !enVideo;
		if (this._railRotulo) this._railRotulo.hidden = enVideo || visibles.length === 0;
		if (this.railModulos) this.railModulos.hidden = this.modo === 'video';
		for (const biblioteca of visibles) {
			const entrada = this._railBibliotecas.get(biblioteca.id);
			if (!entrada) continue;
			const total = this._formato().cifra(biblioteca.total);
			entrada.enlace.classList.toggle('on', biblioteca.id === activa);
			entrada.numero.textContent = total;
			entrada.enlace.title = this.t('core.nav.biblioteca_titulo', { nombre: biblioteca.nombre, total });
			entrada.enlace.setAttribute('aria-label', this.t('core.nav.biblioteca_aria', { nombre: biblioteca.nombre, total }));
		}
	}

	// La pieza de modo va junto al nombre, fuera del carril.
	_pintarModos() {
		const modos = this.documento.getElementById('modos');
		if (!modos) return;
		this._piezaModo = new PiezaModo(this.documento, {
			modo: this.modo,
			alPulsar: () => this._elegirModo(this.modo === 'musica' ? 'video' : 'musica'),
		});
		this._rotularModo();
		modos.replaceChildren(this._piezaModo.boton);
	}

	_rotularModo() {
		this._piezaModo.rotular(this.t(this.modo === 'musica' ? 'core.modo.ir_video' : 'core.modo.ir_musica'));
	}

	_actualizarModos() {
		if (!this._piezaModo) return;
		this._piezaModo.cambiar(this.modo);
		this._rotularModo();
	}

	_modoPorBiblioteca(id) {
		if (!this.almacen || typeof this.almacen.bibliotecas !== 'function') return null;
		const bibliotecas = this.almacen.bibliotecas() || [];
		const biblioteca = bibliotecas.find((entrada) => String(entrada.id) === String(id));
		if (!biblioteca) return null;
		return iconoBiblioteca(biblioteca.tipo) === 'music' ? 'musica' : 'video';
	}

	_modoPorElemento(id) {
		if (!this.almacen || typeof this.almacen.elemento !== 'function') return null;
		const fila = this.almacen.elemento(id);
		if (!fila || fila.lib === undefined || fila.lib === null) return null;
		return this._modoPorBiblioteca(fila.lib);
	}

	_modoDeRuta(ruta, modulo) {
		if (this._esRutaDePestana(ruta)) return {};
		if (modulo === 'lauds' || (ruta && ruta.nombre === 'lauds')) return { modo: 'musica' };
		if (!ruta) return {};
		if (ruta.nombre === 'inicio-video' || ruta.nombre === 'estadisticas-video') return { modo: 'video' };
		if (ruta.nombre === 'biblioteca') {
			const modo = this._modoPorBiblioteca(ruta.id);
			return modo ? { modo } : { pendiente: { nombre: 'biblioteca', id: ruta.id } };
		}
		if (ruta.nombre === 'elemento') {
			const modo = this._modoPorElemento(ruta.id);
			return modo ? { modo } : { pendiente: { nombre: 'elemento', id: ruta.id } };
		}
		return {};
	}

	_cambiarModo(modo, { guardar = false } = {}) {
		const siguiente = modo === 'musica' ? 'musica' : 'video';
		if (this.modo === siguiente) return false;
		if (this._cambioMenu) this._cambioMenu.empezar();
		this.modo = siguiente;
		this._actualizarModos();
		if (guardar) this.alCambiarModo(siguiente);
		return true;
	}

	_elegirModo(modo) {
		if (modo !== 'video' && modo !== 'musica') return;
		// Lo elegido manda: la ruta pendiente ya no lo cambia.
		this._rutaPendienteModo = null;
		if (this._cambiarModo(modo, { guardar: true })) this.pintarRail();
		this.alElegirModo(modo);
	}

	_seguirModoDeRuta(ruta, modulo) {
		const resultado = this._modoDeRuta(ruta, modulo);
		if (resultado.pendiente) {
			this._rutaPendienteModo = resultado.pendiente;
			return;
		}
		this._rutaPendienteModo = null;
		if (resultado.modo) this._cambiarModo(resultado.modo, { guardar: true });
	}

	_resolverModoPendiente() {
		const pendiente = this._rutaPendienteModo;
		if (!pendiente) return;
		const modo = pendiente.nombre === 'biblioteca'
			? this._modoPorBiblioteca(pendiente.id)
			: this._modoPorElemento(pendiente.id);
		if (!modo) return;
		this._rutaPendienteModo = null;
		if (this._cambiarModo(modo, { guardar: true })) this.alResolverModo();
	}

	_crearFilaInicio() {
		const enlace = this.documento.createElement('a');
		enlace.className = 'rail-fila';
		enlace.href = this.rutaInicioVideo;
		const texto = this.t('core.nav.inicio');
		enlace.title = texto;
		enlace.setAttribute('aria-label', texto);
		enlace.appendChild(icono('casa', 'rail-icono'));
		const etiqueta = this.documento.createElement('span');
		etiqueta.className = 'rail-fila-t';
		etiqueta.textContent = texto;
		enlace.appendChild(etiqueta);
		return enlace;
	}

	_construirRail() {
		if (this._railConstruido || !this.rail) return;
		this._piezaModo = null;
		const fragmento = this.documento.createDocumentFragment();

		this._pintarModos();
		// Accesos comunes a los dos modos: una fila de botones con el nombre en el título.
		const extras = this.documento.createElement('nav');
		extras.className = 'nav rail-accesos';
		extras.setAttribute('aria-label', this.t('core.nav.mas'));
		this._railOtros = new Map();
		this._railEstadisticas = null;
		if (this.menus) {
			const ordenados = this.menus.slice().sort((a, b) => (Number(a.orden) || 1000) - (Number(b.orden) || 1000));
			for (const entrada of ordenados) {
				const enlace = this.documento.createElement('a');
				enlace.className = 'rail-fila';
				const ruta = String(entrada.ruta || '/');
				enlace.href = ruta;
				const texto = this.t(entrada.clave || '');
				enlace.title = texto;
				enlace.setAttribute('aria-label', texto);
				if (entrada.externo) enlace.setAttribute('data-externo', '');
				if (/^https?:/i.test(ruta)) {
					enlace.target = '_blank';
					enlace.rel = 'noopener';
				}
				enlace.appendChild(icono(entrada.icono || 'folder', 'rail-icono'));
				const etiqueta = this.documento.createElement('span');
				etiqueta.className = 'rail-fila-t';
				etiqueta.textContent = texto;
				enlace.appendChild(etiqueta);
				if (ruta === '/salud') {
					enlace.className = 'rail-fila rail-salud';
					const estadoSalud = this.documento.createElement('span');
					estadoSalud.className = 'rail-salud-estado';
					estadoSalud.hidden = true;
					estadoSalud.setAttribute('aria-hidden', 'true');
					enlace.appendChild(estadoSalud);
					const numeroSalud = this.documento.createElement('span');
					numeroSalud.className = 'rail-fila-num num';
					enlace.appendChild(numeroSalud);
					this._railSalud = enlace;
					this._railSaludEstado = estadoSalud;
					this._railSaludNum = numeroSalud;
				} else if (ruta === '/compresion') {
					const numeroCompresion = this.documento.createElement('span');
					numeroCompresion.className = 'rail-fila-num num';
					enlace.appendChild(numeroCompresion);
					this._railCompresion = enlace;
					this._railCompresionNum = numeroCompresion;
				} else if (entrada.rutaMusica) {
					this._railEstadisticas = { enlace, video: ruta, musica: entrada.rutaMusica };
				} else {
					this._railOtros.set(ruta, enlace);
				}
				extras.appendChild(enlace);
			}
		} else {
			const salud = this.documento.createElement('a');
			salud.className = 'rail-fila rail-salud';
			salud.href = '/salud';
			salud.appendChild(icono('salud', 'rail-icono'));
			const textoSalud = this.documento.createElement('span');
			textoSalud.className = 'rail-fila-t';
			textoSalud.textContent = this.t('core.nav.salud');
			salud.appendChild(textoSalud);
			const estadoSalud = this.documento.createElement('span');
			estadoSalud.className = 'rail-salud-estado';
			estadoSalud.hidden = true;
			estadoSalud.setAttribute('aria-hidden', 'true');
			salud.appendChild(estadoSalud);
			const numeroSalud = this.documento.createElement('span');
			numeroSalud.className = 'rail-fila-num num';
			salud.appendChild(numeroSalud);
			this._railSalud = salud;
			this._railSaludEstado = estadoSalud;
			this._railSaludNum = numeroSalud;
			extras.appendChild(salud);
			const compresion = this.documento.createElement('a');
			compresion.className = 'rail-fila';
			compresion.href = '/compresion';
			compresion.title = this.t('core.nav.compresion');
			compresion.setAttribute('aria-label', this.t('core.nav.compresion'));
			compresion.appendChild(icono('compresion', 'rail-icono'));
			const textoCompresion = this.documento.createElement('span');
			textoCompresion.className = 'rail-fila-t';
			textoCompresion.textContent = this.t('core.nav.compresion');
			compresion.appendChild(textoCompresion);
			const numeroCompresion = this.documento.createElement('span');
			numeroCompresion.className = 'rail-fila-num num';
			compresion.appendChild(numeroCompresion);
			this._railCompresion = compresion;
			this._railCompresionNum = numeroCompresion;
			extras.appendChild(compresion);

			const descargas = this.documento.createElement('a');
			descargas.className = 'rail-fila';
			descargas.href = '/descargas';
			descargas.title = this.t('core.nav.descargas');
			descargas.setAttribute('aria-label', this.t('core.nav.descargas'));
			descargas.appendChild(icono('descargas', 'rail-icono'));
			const textoDescargas = this.documento.createElement('span');
			textoDescargas.className = 'rail-fila-t';
			textoDescargas.textContent = this.t('core.nav.descargas_enlace');
			descargas.appendChild(textoDescargas);
			extras.appendChild(descargas);
		}
		fragmento.appendChild(extras);
		this._railAccesos = extras;
		this._pintarCompresion();
		// Lo que cambia con el modo va junto, para cambiar un menú por el otro.
		const menu = this.documento.createElement('div');
		menu.className = 'rail-menu';
		if (this.railModulos) menu.appendChild(this.railModulos);

		const rotulo = this.documento.createElement('div');
		rotulo.className = 'rail-rotulo rotulo';
		rotulo.textContent = this.t('core.nav.bibliotecas');
		this._railRotulo = rotulo;
		menu.appendChild(rotulo);

		const nav = this.documento.createElement('nav');
		nav.className = 'nav';
		nav.setAttribute('aria-label', this.t('core.nav.bibliotecas'));
		this._railInicio = this.rutaInicioVideo ? this._crearFilaInicio() : null;
		if (this._railInicio) nav.appendChild(this._railInicio);
		const vacio = this.documento.createElement('div');
		vacio.className = 'rail-vacio';
		vacio.textContent = this.t('core.nav.sin_bibliotecas');
		vacio.hidden = true;
		nav.appendChild(vacio);
		this._navBibliotecas = nav;
		this._railVacio = vacio;
		menu.appendChild(nav);
		fragmento.appendChild(menu);
		this._railMenu = menu;
		this._cambioMenu = new CambioMenu(this.rail, menu);

		for (const aviso of this.avisos) {
			const nodoAviso = this.documento.createElement('div');
			nodoAviso.className = 'rail-aviso';
			nodoAviso.setAttribute('role', 'alert');
			nodoAviso.title = aviso.mensaje || '';
			nodoAviso.textContent = this.t('core.modulo.aviso', { id: aviso.id });
			fragmento.appendChild(nodoAviso);
		}

		const hueco = this.documento.createElement('div');
		hueco.className = 'rail-hueco';
		fragmento.appendChild(hueco);

		const estado = this.documento.createElement('a');
		estado.className = 'estado-indicador';
		estado.href = '/estado';
		estado.setAttribute('aria-label', this.t('core.nav.estado_catalogo'));
		const estadoIcono = this.documento.createElement('span');
		estadoIcono.className = 'estado-icono';
		estadoIcono.setAttribute('aria-hidden', 'true');
		const estadoTexto = this.documento.createElement('span');
		estadoTexto.className = 'estado-texto';
		estadoTexto.setAttribute('role', 'status');
		estadoTexto.setAttribute('aria-live', 'polite');
		estado.append(estadoIcono, estadoTexto);
		fragmento.appendChild(estado);
		this._estadoIcono = estadoIcono;
		this._estadoTexto = estadoTexto;
		this._estadoEnlace = estado;

		this.rail.replaceChildren(fragmento);
		this._railConstruido = true;
	}

	pintarRail() {
		if (!this.rail) return;
		this._construirRail();
		if (!this._railConstruido) return;
		this._resolverModoPendiente();
		const bibliotecas = this.almacen ? this.almacen.bibliotecas() : [];
		const ruta = this._rutaActual;
		const pathname = this._pathnameActual(ruta);
		const enPestana = (destino) => pathname === destino || pathname.startsWith(`${destino}/`);
		let activa = null;
		if (ruta.nombre === 'biblioteca') activa = ruta.id;
		else if (ruta.nombre === 'elemento' && this.almacen) {
			const fila = this.almacen.elemento(ruta.id);
			if (fila) activa = fila.lib;
		}
		this._actualizarBibliotecasRail(bibliotecas, activa);
		if (this._railInicio) this._railInicio.classList.toggle('on', ruta.nombre === 'inicio-video');
		if (this._railSalud) {
			const activaSalud = ruta.nombre === 'salud'
				|| ruta.nombre === 'duplicado'
				|| ruta.nombre === 'borrados'
				|| enPestana('/lauds/revisar');
			this._railSalud.classList.toggle('on', activaSalud);
			// Cada modo abre su pestaña de Salud.
			this._railSalud.href = this.modo === 'musica' && this.resuelve(RUTA_SALUD_MUSICA) ? RUTA_SALUD_MUSICA : '/salud';
			this._pintarSalud();
		}
		if (this._railCompresion) {
			this._railCompresion.classList.toggle('on', ruta.nombre === 'compresion');
		}
		if (this._railEstadisticas) {
			// Un solo botón en los dos modos: cada uno abre sus estadísticas.
			const { enlace, video, musica } = this._railEstadisticas;
			enlace.href = this.modo === 'musica' && this._hayEstadisticasMusica ? musica : video;
			enlace.hidden = !this._hayEstadisticasMusica && video === musica;
			enlace.classList.toggle('on', ruta.nombre === 'estadisticas-video' || (ruta.nombre === 'lauds' && String(ruta.hash || '').startsWith('#/laudstats')));
		}
		for (const [rutaMenu, enlace] of this._railOtros) {
			const activo = (rutaMenu === '/ajustes' && (ruta.nombre === 'ajustes' || enPestana('/lauds/config')));
			enlace.classList.toggle('on', activo);
		}
		this._pintarEstado();
	}

	_pintarSalud() {
		if (!this._railSalud) return;
		const salud = this.almacen && typeof this.almacen.salud === 'function'
			? this.almacen.salud()
			: null;
		let etiqueta = this.t('core.nav.salud_sin_comprobar');
		let numero = '';
		let estadoVisible = false;
		let estadoClase = '';
		let estadoHtml = '';
		if (salud) {
			const graves = totalGraves(salud);
			numero = graves > 0 ? this._formato().cifra(graves) : '';
			etiqueta = this.t('core.nav.salud_hallazgos', { n: graves, cantidad: this._formato().cifra(graves) });
			if (salud.disco === 'pendiente') {
				estadoVisible = true;
				estadoClase = 'pendiente';
				estadoHtml = ICONO_DISCO_PENDIENTE;
				etiqueta = this.t('core.nav.salud_pendiente', { estado: etiqueta });
			} else if (salud.disco === 'error') {
				estadoVisible = true;
				estadoClase = 'error';
				estadoHtml = ICONO_DISCO_ERROR;
				etiqueta = this.t('core.nav.salud_error', { estado: etiqueta });
			}
		}
		if (this._railSaludNum) this._railSaludNum.textContent = numero;
		if (this._railSaludEstado) {
			this._railSaludEstado.hidden = !estadoVisible;
			this._railSaludEstado.className = `rail-salud-estado${estadoVisible ? ` ${estadoClase}` : ''}`;
			if (estadoVisible) this._railSaludEstado.innerHTML = estadoHtml;
			else this._railSaludEstado.textContent = '';
		}
		this._railSalud.setAttribute('aria-label', etiqueta);
		this._railSalud.title = etiqueta;
	}

	fijarRecuentoCompresion(total) {
		this._recuentoCompresion = Number.isFinite(Number(total)) ? Number(total) : null;
		this._pintarCompresion();
	}

	_pintarCompresion() {
		if (!this._railCompresion) return;
		const nombre = this.t('core.nav.compresion');
		const total = this._recuentoCompresion === null ? '' : this._formato().cifra(this._recuentoCompresion);
		const titulo = total ? this.t('core.nav.biblioteca_titulo', { nombre, total }) : nombre;
		this._railCompresionNum.textContent = total;
		this._railCompresion.title = titulo;
		this._railCompresion.setAttribute('aria-label', titulo);
	}

	_aplicarEstado(estado) {
		const anterior = this._estado;
		this._estado = estado || { red: 'sincronizando', version: '', error: '' };
		if (this._estado.red === 'conectado') {
			if (!anterior || anterior.red !== 'conectado' || anterior.version !== this._estado.version) {
				this._ultimoContacto = Date.now();
			}
		}
		this._pintarEstado();
	}

	_pintarEstado() {
		if (!this._estadoIcono || !this._estadoTexto) return;
		const estado = this._estado || { red: 'sincronizando' };
		let iconoNombre = 'sync';
		let clase = 'ember';
		let texto = this.t('core.estado.actualizando');
		if (estado.red === 'conectado') {
			iconoNombre = 'ok';
			clase = 'ok';
			const minutos = Math.max(0, Math.floor((Date.now() - this._ultimoContacto) / 60000));
			texto = this.t('core.estado.al_dia', { minutos });
		} else if (estado.red === 'sin_conexion') {
			iconoNombre = 'offline';
			clase = 'danger';
			texto = this.t('core.estado.sin_conexion');
		}
		this._estadoIcono.innerHTML = ICONOS[iconoNombre];
		this._estadoIcono.className = `estado-icono ${clase}`;
		this._estadoTexto.textContent = texto;
		if (this._estadoEnlace) {
			this._estadoEnlace.title = estado.error ? `${texto} · ${estado.error}` : texto;
		}
	}

	_crearContenedoresHuecos() {
		if (this.rail && !this.railModulos) {
			const railModulos = this.documento.createElement('div');
			railModulos.className = 'rail-modulos';
			railModulos.hidden = this.modo === 'video';
			this._railMenu.insertBefore(railModulos, this._railMenu.children[0] || null);
			this.railModulos = railModulos;
		}
		if (!this.topModulos) {
			let herramientas = null;
			if (this.top && typeof this.top.querySelector === 'function') {
				herramientas = this.top.querySelector('.top-herramientas');
			}
			if (!herramientas && typeof this.documento.querySelector === 'function') {
				herramientas = this.documento.querySelector('.top-herramientas');
			}
			if (herramientas) {
				const topModulos = this.documento.createElement('div');
				topModulos.className = 'top-modulos';
				herramientas.appendChild(topModulos);
				this.topModulos = topModulos;
			}
		}
	}

	_pintarHuecosModulos() {
		if (!this.ctx || !this.ctx.huecos) return;
		const ruta = this._rutaActual;
		const modulo = this._moduloActual || null;
		if (this.railModulos) {
			this.ctx.huecos.pintar('carril', this.railModulos, { id: 'carril', ruta, modulo });
		}
		if (this.topModulos) {
			this.ctx.huecos.pintar('barra.herramientas', this.topModulos, { id: 'barra', ruta, modulo });
		}
	}

	rutaCedida() {
		return this._definicionActual && this._definicionActual.buscador
			? this._definicionActual
			: null;
	}

	fijarPlaceholderBuscador(clave) {
		if (!this.q) return;
		const texto = this.t(clave || 'core.index.buscador_placeholder');
		if (typeof this.q.setAttribute === 'function') this.q.setAttribute('placeholder', texto);
		else this.q.placeholder = texto;
	}

	marcarRuta(ruta, { modulo = null, definicion = null } = {}) {
		this._rutaActual = ruta || { nombre: 'inicio' };
		this._moduloActual = modulo;
		this._definicionActual = definicion;
		this._seguirModoDeRuta(this._rutaActual, modulo);
		this.cerrarRail();
		this.pintarRail();
		this._pintarPestanas();
		this._pintarHuecosModulos();
		this._actualizarHistorial();
		if (this.vista && this.top) this.top.classList.toggle('pegado', this.vista.scrollTop > 0);
	}

	// Música avisa si puede dar estadísticas; sin ellas, el botón abre las de vídeo o se oculta.
	hayEstadisticasMusica() {
		return this._hayEstadisticasMusica;
	}

	fijarEstadisticasMusica(disponibles) {
		this._hayEstadisticasMusica = !!disponibles;
		this.pintarRail();
	}

	fijarMigas(tramos = []) {
		if (!this.migas) return;
		const fragmento = this.documento.createDocumentFragment();
		tramos.forEach((tramo, indice) => {
			const ultimo = indice === tramos.length - 1;
			const elemento = tramo.href && !ultimo
				? this.documento.createElement('a')
				: this.documento.createElement('span');
			elemento.className = `miga${ultimo ? ' actual' : ''}`;
			if (elemento.tagName === 'A') elemento.href = tramo.href;
			elemento.textContent = tramo.texto;
			fragmento.appendChild(elemento);
			if (!ultimo) {
				const sep = icono('migas', 'miga-sep');
				fragmento.appendChild(sep);
			}
		});
		this.migas.replaceChildren(fragmento);
	}

	// El tamaño de las portadas es de cada modo: al cambiar, el deslizador y la rejilla lo siguen.
	fijarTamano(valor) {
		if (this.tamSlider) this.tamSlider.value = String(valor);
		this.documento.documentElement.style.setProperty('--tam-tarjeta', `${valor}px`);
	}

	// Lista y orden de la vista; el deslizador de tamaño está siempre, en la fila del buscador.
	fijarControles(info) {
		this._controles = info || null;
		if (!this.controles) return;
		if (!info) {
			this.controles.hidden = true;
			this._cerrarMenuOrden(false);
			return;
		}
		this.controles.hidden = false;
		for (const boton of this.switchBtns) {
			const activo = boton.dataset.vista === info.vista;
			boton.setAttribute('aria-pressed', activo ? 'true' : 'false');
		}
		const etiqueta = this.t(CLAVE_ORDEN[info.orden] || CLAVE_ORDEN.titulo);
		const sentido = this.t(info.desc ? 'core.armazon.orden.descendente' : 'core.armazon.orden.ascendente');
		if (this.ordenBtn) {
			this.ordenBtn.textContent = `${etiqueta} ${info.desc ? '↓' : '↑'}`;
			this.ordenBtn.setAttribute('aria-label', this.t('core.armazon.orden_boton_aria', { etiqueta, sentido }));
		}
		for (const item of this.menuOrden.querySelectorAll('.menu-item')) {
			let marcado = false;
			if (item.dataset.orden) marcado = item.dataset.orden === info.orden;
			else if (item.dataset.sentido !== undefined) {
				marcado = (item.dataset.sentido === '1') === !!info.desc;
			}
			item.setAttribute('aria-checked', marcado ? 'true' : 'false');
		}
	}

	_actualizarHistorial() {
		if (this.atrasBtn) this.atrasBtn.disabled = !this.rutas.puedeAtras();
		if (this.adelanteBtn) this.adelanteBtn.disabled = !this.rutas.puedeAdelante();
	}

	fijarBuscador(texto) {
		if (!this.q) return;
		this._buscandoProgramatico = true;
		if (this.q.value !== (texto || '')) this.q.value = texto || '';
		this._buscandoProgramatico = false;
		this._actualizarAtajoBuscador();
	}

	_actualizarAtajoBuscador() {
		if (!this.qAtajo || !this.q) return;
		this.qAtajo.textContent = this.q.value ? this.t('core.armazon.atajo_esc') : '/';
	}

	enfocarBuscador() {
		if (!this.q) return;
		this.q.focus();
		this.q.select();
	}

	_alternarMenuOrden() {
		if (this._menuAbierto) this._cerrarMenuOrden(true);
		else this._abrirMenuOrden();
	}

	_abrirMenuOrden() {
		if (!this.menuOrden) return;
		this._menuAbierto = true;
		this.menuOrden.hidden = false;
		if (this.ordenBtn) this.ordenBtn.setAttribute('aria-expanded', 'true');
		const marcado = this.menuOrden.querySelector('.menu-item[aria-checked="true"]')
			|| this.menuOrden.querySelector('.menu-item');
		if (marcado) marcado.focus();
	}

	_cerrarMenuOrden(devolverFoco) {
		if (!this._menuAbierto || !this.menuOrden) {
			if (this.menuOrden) this.menuOrden.hidden = true;
			if (this.ordenBtn) this.ordenBtn.setAttribute('aria-expanded', 'false');
			return;
		}
		this._menuAbierto = false;
		this.menuOrden.hidden = true;
		if (this.ordenBtn) {
			this.ordenBtn.setAttribute('aria-expanded', 'false');
			if (devolverFoco) this.ordenBtn.focus();
		}
	}

	alternarRail() {
		if (this._railAbierto) this.cerrarRail();
		else this.abrirRail();
	}

	abrirRail() {
		if (!this.rail || !this.velo) return;
		this._railAbierto = true;
		this.rail.classList.add('abierto');
		this.velo.hidden = false;
		this.velo.classList.add('on');
		if (this.menuBtn) this.menuBtn.setAttribute('aria-expanded', 'true');
		const primero = this.rail.querySelector('a, button');
		if (primero) primero.focus();
	}

	cerrarRail() {
		if (!this.rail || !this.velo) return;
		const estaba = this._railAbierto;
		this._railAbierto = false;
		this.rail.classList.remove('abierto');
		this.velo.classList.remove('on');
		this.velo.hidden = true;
		if (this.menuBtn) this.menuBtn.setAttribute('aria-expanded', 'false');
		if (estaba && this.menuBtn) this.menuBtn.focus();
	}

	cerrarCapas() {
		let cerrado = false;
		if (this._menuAbierto) {
			this._cerrarMenuOrden(true);
			cerrado = true;
		}
		if (this._railAbierto) {
			this.cerrarRail();
			cerrado = true;
		}
		return cerrado;
	}
}
