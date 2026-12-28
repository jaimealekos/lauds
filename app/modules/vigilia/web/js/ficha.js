// Aportaciones de vigilia a la ficha de un título: Reproducir, reparto y reparto completo.
import { formatoDe } from '/js/formato.js';
import {
	crearElemento,
	formatearCodec,
	formatearDecimal,
	intentar,
	marcarVersionAplicada,
	restaurarFocoElemento,
} from '/js/vistas/comun.js';
import { rutaVer } from './rutas.js';
import {
	agruparCreditosPorOficio,
	claveOficio,
	papelVisible,
	crearCeldaRepartoEnlazada,
	crearCeldaRepartoSinFicha,
	enlacePersona,
} from './vistas/cine.js';

const REPARTO_COMPLETO_MAX = 48;
const REPARTO_COMPLETO_INICIAL = 24;
const ID_FIGURANTES = 'reparto-figurantes';
const ICONO_CHEVRON = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="m6 9 6 6 6-6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const ICONO_SPINNER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>';

const CLAVES_PAPEL = {
	director: 'vigilia.ficha.papel.direccion',
	actor: 'vigilia.ficha.papel.reparto',
	writer: 'vigilia.ficha.papel.guion',
	producer: 'vigilia.ficha.papel.produccion',
};

function traductorDe(ctx) {
	if (typeof ctx === 'function') return ctx;
	if (ctx && typeof ctx.t === 'function') return ctx.t;
	return (clave) => clave;
}

function partesMedia(version) {
	if (Array.isArray(version)) {
		return {
			width: version[0] ?? null,
			height: version[1] ?? null,
			vcodec: version[2] ?? '',
			container: version[3] ?? '',
			bitrateKbps: version[4] ?? null,
			audio: Array.isArray(version[5]) ? version[5] : [],
			subtitulos: Array.isArray(version[6]) ? version[6] : [],
			size: version[7] ?? 0,
			path: version[8] ?? '',
			partes: version[9] ?? 0,
		};
	}
	if (version && typeof version === 'object') {
		return {
			width: version.width ?? null,
			height: version.height ?? null,
			vcodec: version.vcodec ?? version.video_codec ?? '',
			container: version.container ?? '',
			bitrateKbps: version.bitrate_kbps ?? version.bitrateKbps ?? null,
			audio: Array.isArray(version.audio) ? version.audio : [],
			subtitulos: Array.isArray(version.subtitulos) ? version.subtitulos : [],
			size: version.size ?? version.size_bytes ?? 0,
			path: version.path ?? '',
			partes: version.partes ?? version.parts ?? 0,
		};
	}
	return {
		width: null, height: null, vcodec: '', container: '', bitrateKbps: null,
		audio: [], subtitulos: [], size: 0, path: '', partes: 0,
	};
}

function etiquetaVersionMedia(version, formato) {
	const datos = partesMedia(version);
	let resolucion = '';
	const ancho = Number(datos.width);
	const alto = Number(datos.height);
	if (Number.isFinite(ancho) && ancho > 0) {
		if (ancho >= 3200) resolucion = '4K';
		else if (ancho >= 1800) resolucion = '1080p';
		else if (ancho >= 1200) resolucion = '720p';
	} else if (Number.isFinite(alto) && alto > 0) {
		resolucion = `${alto}p`;
	}
	if (!resolucion && Number.isFinite(alto) && alto > 0) resolucion = `${alto}p`;
	const codec = String(datos.vcodec || '').trim().toUpperCase();
	const bitrate = Number(datos.bitrateKbps) > 0
		? `${formatearDecimal(Number(datos.bitrateKbps) / 1000, formato)} Mb/s`
		: '';
	return [resolucion, codec, bitrate].filter(Boolean).join(' · ');
}

// ?v= es el índice entre las versiones con vídeo (en el mismo orden que /api/vigilia/play/item).
function versionesDeVideo(media) {
	if (!Array.isArray(media)) return null;
	return media.filter((version) => {
		const datos = partesMedia(version);
		return Boolean(String(datos.vcodec || '').trim());
	});
}

export function aportarAcciones(ctx, datos = {}) {
	const documento = datos.documento || ctx.documento || globalThis.document;
	const t = traductorDe(ctx);
	const formato = formatoDe(ctx);
	const base = datos.base;
	if (!base) return null;
	const detalle = datos.detalle;
	const versiones = versionesDeVideo(detalle ? detalle.media : null);
	if (versiones && !versiones.length) return null;
	const varias = Array.isArray(versiones) && versiones.length > 1;
	const navegar = datos.navegar || ctx.navegar || (() => {});
	let menuVersiones = null;
	let botonPlay = null;

	const cerrarMenuVersiones = () => {
		if (!menuVersiones) return;
		const menu = menuVersiones;
		menuVersiones = null;
		if (menu && typeof menu.remove === 'function') menu.remove();
		if (botonPlay) botonPlay.setAttribute('aria-expanded', 'false');
	};

	const abrirMenuVersiones = (boton, lista) => {
		const menu = crearElemento(documento, 'div', 'menu-orden menu-versiones');
		menu.setAttribute('role', 'menu');
		const cabecera = crearElemento(documento, 'div', 'rep-menu-cab');
		cabecera.appendChild(crearElemento(documento, 'span', 'rotulo', t('vigilia.ficha.version_rotulo')));
		menu.appendChild(cabecera);
		const items = [];
		lista.forEach((version, indice) => {
			const item = crearElemento(documento, 'button', 'menu-item');
			item.type = 'button';
			item.setAttribute('role', 'menuitem');
			item.appendChild(crearElemento(
				documento,
				'span',
				'version-etiqueta',
				etiquetaVersionMedia(version, formato),
			));
			const datosVersion = partesMedia(version);
			if (Number(datosVersion.size) > 0) {
				item.appendChild(crearElemento(
					documento,
					'span',
					'version-tamano num',
					formato.tamano(Number(datosVersion.size)),
				));
			}
			item.addEventListener('click', () => {
				cerrarMenuVersiones();
				navegar(rutaVer(datos.id, { version: String(indice) }));
			});
			items.push(item);
			menu.appendChild(item);
		});
		menu.addEventListener('keydown', (evento) => {
			if (evento.key === 'Escape') {
				evento.preventDefault();
				cerrarMenuVersiones();
				if (boton && typeof boton.focus === 'function') boton.focus();
			}
		});
		const contenedor = boton.parentNode || datos.acciones || datos.contenedorAcciones;
		if (contenedor && typeof contenedor.appendChild === 'function') contenedor.appendChild(menu);
		menuVersiones = menu;
		boton.setAttribute('aria-expanded', 'true');
		if (items[0] && typeof items[0].focus === 'function') items[0].focus();
	};

	const boton = crearElemento(documento, 'button', 'btn primary ficha-play');
	boton.type = 'button';
	boton.innerHTML = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 4.8v14.4L20 12 7 4.8Z"/></svg>';
	boton.appendChild(crearElemento(documento, 'span', '', t('vigilia.comun.reproducir')));
	if (varias) {
		boton.setAttribute('aria-haspopup', 'menu');
		boton.setAttribute('aria-expanded', 'false');
		const chevron = crearElemento(documento, 'span', 'ficha-play-chevron');
		chevron.setAttribute('aria-hidden', 'true');
		chevron.innerHTML = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="m6 9 6 6 6-6" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
		boton.appendChild(chevron);
		boton.addEventListener('click', () => {
			if (menuVersiones) cerrarMenuVersiones();
			else abrirMenuVersiones(boton, versiones);
		});
	} else {
		boton.addEventListener('click', () => {
			navegar(rutaVer(datos.id));
		});
	}
	botonPlay = boton;
	boton._desmontar = cerrarMenuVersiones;
	return boton;
}

// ---- Reparto y reparto completo ----

function crearItemReparto(documento, persona, t) {
	const item = crearElemento(documento, 'div', 'reparto-item');
	const nombre = Array.isArray(persona) ? persona[0] : '';
	const papel = Array.isArray(persona) ? persona[1] : '';
	const personaje = Array.isArray(persona) ? persona[2] : '';
	item.appendChild(crearElemento(documento, 'div', 'reparto-nombre', nombre));
	const textoPapel = personaje || (CLAVES_PAPEL[papel] ? t(CLAVES_PAPEL[papel]) : '') || papel || '';
	if (textoPapel) item.appendChild(crearElemento(documento, 'div', 'reparto-papel', textoPapel));
	return item;
}

function personaDeCine(almacen, id) {
	if (almacen && typeof almacen.persona === 'function') {
		try {
			return almacen.persona(id) || null;
		} catch (error) {
			console.error('No se pudo leer la persona del reparto:', error);
		}
	}
	return null;
}

function nombrePersonaDeCine(almacen, id) {
	const persona = personaDeCine(almacen, id);
	if (persona && persona.name) return persona.name;
	return String(id || '');
}

function crearLineaReparto(documento, secciones, almacen) {
	const conNombres = secciones
		.map((seccion) => ({
			etiqueta: seccion.etiqueta,
			personas: (seccion.personas || []).filter((persona) => persona && persona.id),
		}))
		.filter((seccion) => seccion.personas.length);
	if (!conNombres.length) return null;
	const linea = crearElemento(documento, 'p', 'reparto-direccion reparto-linea');
	conNombres.forEach((seccion, indice) => {
		if (indice > 0) {
			const punto = crearElemento(documento, 'span', 'reparto-punto');
			punto.setAttribute('aria-hidden', 'true');
			linea.appendChild(punto);
		}
		linea.appendChild(crearElemento(documento, 'span', 'reparto-etiqueta', `${seccion.etiqueta}:`));
		seccion.personas.forEach((persona, i) => {
			if (i > 0) linea.appendChild(crearElemento(documento, 'span', 'reparto-coma', ','));
			linea.appendChild(enlacePersona(
				documento,
				persona.id,
				nombrePersonaDeCine(almacen, persona.id),
				'reparto-persona',
			));
		});
	});
	return linea;
}

function crearRepartoDesdeCine(documento, reparto, almacen, t) {
	const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto');
	const conRol = (roles) => reparto
		.filter((credito) => credito && roles.includes(claveOficio(credito.role)))
		.slice()
		.sort((a, b) => (Number(a.order) || 0) - (Number(b.order) || 0))
		.map((credito) => ({ id: credito.person, papel: papelVisible(credito) }));
	const directores = conRol(['director']);
	const guionistas = conRol(['writer']);
	const linea = crearLineaReparto(documento, [
		{ etiqueta: t('vigilia.oficio.direccion'), personas: directores },
		{ etiqueta: t('vigilia.oficio.guion'), personas: guionistas },
	], almacen);
	if (linea) seccion.appendChild(linea);
	seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', t('vigilia.ficha.reparto')));
	const rejilla = crearElemento(documento, 'div', 'reparto');
	const actores = conRol(['actor']);
	const crearCelda = (credito) => {
		const persona = personaDeCine(almacen, credito.id);
		return crearCeldaRepartoEnlazada(
			documento,
			credito.id,
			nombrePersonaDeCine(almacen, credito.id),
			credito.papel,
			{ photo: persona && persona.photo ? persona.photo : '' },
		);
	};
	for (const actor of actores.slice(0, 12)) {
		rejilla.appendChild(crearCelda(actor));
	}
	seccion.appendChild(rejilla);
	if (actores.length > 12) {
		const boton = crearElemento(documento, 'button', 'accion', t('vigilia.comun.ver_los', { n: actores.length }));
		boton.type = 'button';
		boton.addEventListener('click', () => {
			for (const actor of actores.slice(12)) rejilla.appendChild(crearCelda(actor));
			boton.remove();
		});
		seccion.appendChild(boton);
	}
	const lineaEquipo = crearLineaReparto(documento, [
		{ etiqueta: t('vigilia.oficio.fotografia'), personas: conRol(['cinematographer']) },
		{ etiqueta: t('vigilia.oficio.montaje'), personas: conRol(['editor']) },
		{ etiqueta: t('vigilia.oficio.musica'), personas: conRol(['composer']) },
	], almacen);
	if (lineaEquipo) {
		lineaEquipo.classList.add('reparto-equipo');
		seccion.appendChild(lineaEquipo);
	}
	return seccion;
}

function crearRepartoEnCarga(documento, t) {
	const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto');
	const linea = crearElemento(documento, 'p', 'reparto-direccion');
	linea.style.height = '16px';
	seccion.appendChild(linea);
	seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', t('vigilia.ficha.reparto')));
	const panel = crearElemento(documento, 'div', 'reparto-carga');
	panel.style.height = '134px';
	panel.setAttribute('aria-hidden', 'true');
	seccion.appendChild(panel);
	return seccion;
}

export function crearSeccionReparto(detalle, documento, opciones = {}) {
	const t = traductorDe(opciones.t || opciones.ctx);
	const reparto = opciones.reparto;
	if (reparto === null) return crearRepartoEnCarga(documento, t);
	if (Array.isArray(reparto) && reparto.length) {
		return crearRepartoDesdeCine(documento, reparto, opciones.almacen, t);
	}
	if (!detalle || !Array.isArray(detalle.people) || !detalle.people.length) return null;
	const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto');
	const directores = detalle.people
		.filter((persona) => Array.isArray(persona) && persona[1] === 'director' && persona[0])
		.map((persona) => persona[0]);
	if (directores.length) {
		seccion.appendChild(crearElemento(
			documento,
			'p',
			'reparto-direccion',
			t('vigilia.ficha.direccion_lista', { nombres: directores.join(', ') }),
		));
	}
	seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', t('vigilia.ficha.reparto')));
	const rejilla = crearElemento(documento, 'div', 'reparto');
	for (const persona of detalle.people.slice(0, 12)) {
		rejilla.appendChild(crearItemReparto(documento, persona, t));
	}
	seccion.appendChild(rejilla);
	if (detalle.people.length > 12) {
		const boton = crearElemento(documento, 'button', 'accion', t('vigilia.comun.ver_los', { n: detalle.people.length }));
		boton.type = 'button';
		boton.addEventListener('click', () => {
			for (const persona of detalle.people.slice(12)) {
				rejilla.appendChild(crearItemReparto(documento, persona, t));
			}
			boton.remove();
		});
		seccion.appendChild(boton);
	}
	return seccion;
}

function mismoValor(a, b) {
	if (a === b) return true;
	if (a === null || b === null || typeof a !== 'object' || typeof b !== 'object') return false;
	if (Array.isArray(a) || Array.isArray(b)) {
		if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
		for (let i = 0; i < a.length; i++) {
			if (!mismoValor(a[i], b[i])) return false;
		}
		return true;
	}
	const clavesA = Object.keys(a);
	const clavesB = Object.keys(b);
	if (clavesA.length !== clavesB.length) return false;
	for (const clave of clavesA) {
		if (!Object.prototype.hasOwnProperty.call(b, clave)) return false;
		if (!mismoValor(a[clave], b[clave])) return false;
	}
	return true;
}

function mismasFilas(a, b) {
	if (a === b) return true;
	if (!Array.isArray(a) || !Array.isArray(b)) return false;
	return mismoValor(a, b);
}

function agruparRepartoCompleto(filas, ctx) {
	const grupos = agruparCreditosPorOficio(filas || [], ctx);
	return grupos.map((grupo) => {
		const ordenadas = grupo.creditos.slice().sort((a, b) => (
			(Number(a.order) || 0) - (Number(b.order) || 0)
		));
		if (grupo.rol === 'actor') {
			return {
				rol: grupo.rol,
				nombre: grupo.nombre,
				filas: ordenadas.filter((fila) => !fila.extra),
				figurantes: ordenadas.filter((fila) => !!fila.extra),
			};
		}
		return { rol: grupo.rol, nombre: grupo.nombre, filas: ordenadas, figurantes: [] };
	});
}

function crearContenidoOficiosRepartoCompleto(documento, filas, almacen, ctx) {
	const t = traductorDe(ctx);
	const contenedor = crearElemento(documento, 'div', 'titulo-oficios');
	for (const grupo of agruparRepartoCompleto(filas, ctx)) {
		if (!grupo.filas.length && !grupo.figurantes.length) continue;
		const bloque = crearElemento(documento, 'div', 'titulo-oficio');
		bloque.dataset.oficio = grupo.rol;
		const rotulo = crearElemento(documento, 'div', 'rotulo', grupo.nombre);
		rotulo.tabIndex = -1;
		bloque.appendChild(rotulo);
		const crearCelda = (fila, permitirEnlace = true) => {
			const persona = personaDeCine(almacen, fila.person);
			const nombre = fila.name || (persona && persona.name) || fila.person || '';
			const photo = fila.photo || (persona && persona.photo) || '';
			const tieneFicha = permitirEnlace && !fila.extra && Boolean(persona);
			const contenido = tieneFicha
				? crearCeldaRepartoEnlazada(
					documento,
					fila.person,
					nombre,
					fila.part || '',
					{ photo, lazy: true },
				)
				: crearCeldaRepartoSinFicha(
					documento,
					fila.person || nombre,
					nombre,
					fila.part || '',
					{ photo, lazy: true },
				);
			const celda = crearElemento(documento, 'div');
			celda.setAttribute('role', 'listitem');
			celda._enlace = tieneFicha ? contenido : null;
			celda.appendChild(contenido);
			return celda;
		};
		let rejilla = null;
		if (grupo.filas.length) {
			rejilla = crearElemento(documento, 'div', 'reparto');
			rejilla.setAttribute('role', 'list');
			const n = grupo.filas.length;
			rejilla.setAttribute('aria-label', `${grupo.nombre}: ${t('vigilia.comun.n_personas', { n })}`);
			const visibles = n > REPARTO_COMPLETO_MAX
				? grupo.filas.slice(0, REPARTO_COMPLETO_INICIAL)
				: grupo.filas;
			for (const fila of visibles) rejilla.appendChild(crearCelda(fila));
			bloque.appendChild(rejilla);
		}
		const tieneVer = grupo.filas.length > REPARTO_COMPLETO_MAX;
		const tieneFigurantes = grupo.figurantes.length > 0;
		const acciones = (tieneVer || tieneFigurantes)
			? crearElemento(documento, 'div', 'reparto-acciones')
			: null;
		if (acciones && !rejilla) acciones.classList.add('sin-rejilla');
		if (tieneVer) {
			const total = grupo.filas.length;
			const ver = crearElemento(documento, 'button', 'accion', t('vigilia.comun.ver_los', { n: total }));
			ver.type = 'button';
			ver.setAttribute('aria-label', t('vigilia.ficha.ver_personas_aria', { total, nombre: grupo.nombre }));
			ver.addEventListener('click', () => {
				const nuevas = [];
				for (const fila of grupo.filas.slice(REPARTO_COMPLETO_INICIAL)) {
					const celda = crearCelda(fila);
					rejilla.appendChild(celda);
					nuevas.push(celda);
				}
				ver.remove();
				if (!acciones.children.length) acciones.remove();
				const primera = nuevas[0];
				if (primera && primera._enlace && typeof primera._enlace.focus === 'function') {
					primera._enlace.focus({ preventScroll: true });
				} else if (typeof rotulo.focus === 'function') {
					rotulo.focus({ preventScroll: true });
				}
			});
			acciones.appendChild(ver);
		}
		let rejillaFigurantes = null;
		if (tieneFigurantes) {
			const totalFigurantes = grupo.figurantes.length;
			const boton = crearElemento(documento, 'button', 'accion figurantes');
			boton.type = 'button';
			boton.setAttribute('aria-expanded', 'false');
			boton.setAttribute('aria-controls', ID_FIGURANTES);
			boton.appendChild(crearElemento(documento, 'span', '', t('vigilia.ficha.figurantes_boton', { total: totalFigurantes })));
			const chevron = crearElemento(documento, 'span', 'figurantes-chevron');
			chevron.setAttribute('aria-hidden', 'true');
			chevron.innerHTML = ICONO_CHEVRON;
			boton.appendChild(chevron);
			rejillaFigurantes = crearElemento(documento, 'div', 'reparto reparto-figurantes');
			rejillaFigurantes.id = ID_FIGURANTES;
			rejillaFigurantes.hidden = true;
			rejillaFigurantes.setAttribute('role', 'list');
			rejillaFigurantes.setAttribute(
				'aria-label',
				t('vigilia.ficha.figurantes_aria', { n: totalFigurantes }),
			);
			let rellena = false;
			boton.addEventListener('click', () => {
				const abierto = boton.getAttribute('aria-expanded') === 'true';
				if (!rellena) {
					for (const fila of grupo.figurantes) {
						rejillaFigurantes.appendChild(crearCelda(fila, false));
					}
					rellena = true;
				}
				boton.setAttribute('aria-expanded', abierto ? 'false' : 'true');
				rejillaFigurantes.hidden = abierto;
			});
			acciones.appendChild(boton);
		}
		if (acciones) bloque.appendChild(acciones);
		if (rejillaFigurantes) bloque.appendChild(rejillaFigurantes);
		contenedor.appendChild(bloque);
	}
	return contenedor;
}

class SeccionReparto {
	constructor(ctx, datos) {
		this.ctx = ctx;
		this.t = traductorDe(ctx);
		this.formato = formatoDe(ctx);
		this.datos = datos;
		this.almacen = datos.almacen;
		this.id = datos.id;
		this.base = datos.base;
		this.detalle = datos.detalle;
		this.documento = datos.documento || globalThis.document;
		this.vistaEl = datos.vistaEl;
		this.destruido = false;
		this.seccionReparto = null;
		this.seccionRepartoCompleto = null;
		this.desuscribir = null;
		this.cinePedido = false;
		this.cineFallido = false;
		this.repartoCompletoDisponible = !!(this.almacen && typeof this.almacen.repartoCompleto === 'function');
		this.repartoCompletoEstado = this.repartoCompletoDisponible ? 'inicial' : 'listo';
		this.repartoCompletoFilas = null;
		this.repartoCompletoPedido = false;
		this.repartoCompletoPeticion = 0;
		this.raiz = crearElemento(this.documento, 'div', 'ficha-aporte-vigilia');
		this.raiz._desmontar = () => this.destruir();
		this.pintarReparto();
		this.pedirRepartoCompleto();
		this.suscribir();
	}

	leerReparto() {
		if (!this.almacen || typeof this.almacen.reparto !== 'function') return undefined;
		if (this.cineFallido) return undefined;
		try {
			const reparto = this.almacen.reparto(this.id);
			if (reparto !== null || typeof this.almacen.cine !== 'function') return reparto;
			const base = this.almacen.cine();
			return base === null || base === undefined ? undefined : reparto;
		} catch (error) {
			console.error('No se pudo leer el reparto de la base de cine:', error);
			return undefined;
		}
	}

	pedirCine() {
		if (this.cinePedido) return;
		if (!this.almacen || typeof this.almacen.cargarCine !== 'function') return;
		this.cinePedido = true;
		intentar(() => this.almacen.cargarCine())
			.then(() => {
				if (this.destruido) return;
				this.actualizarReparto();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo cargar la base de cine para el reparto:', error);
				this.cineFallido = true;
				this.actualizarReparto();
			});
	}

	pintarReparto() {
		const reparto = this.leerReparto();
		const seccion = crearSeccionReparto(this.detalle, this.documento, {
			reparto,
			almacen: this.almacen,
			ctx: this.ctx,
			t: this.t,
		});
		this.colocarReparto(seccion);
		if (reparto === null) this.pedirCine();
	}

	colocarReparto(seccion) {
		if (this.seccionReparto) {
			this.seccionReparto.remove();
			this.seccionReparto = null;
		}
		this.seccionReparto = seccion || null;
		if (!seccion) return;
		if (this.seccionRepartoCompleto && this.seccionRepartoCompleto.parentNode === this.raiz) {
			const hijos = this.raiz.children;
			if (typeof this.raiz.insertBefore === 'function') {
				this.raiz.insertBefore(seccion, this.seccionRepartoCompleto);
				return;
			}
			if (typeof this.raiz.children.indexOf === 'function') {
				const indice = hijos.indexOf(this.seccionRepartoCompleto);
				if (indice >= 0 && typeof this.raiz.children.splice === 'function') {
					this.raiz.children.splice(indice, 0, seccion);
					seccion.parentNode = this.raiz;
					return;
				}
			}
		}
		this.raiz.appendChild(seccion);
	}

	actualizarReparto() {
		if (this.destruido || !this.detalle) return;
		const scroll = this.vistaEl ? this.vistaEl.scrollTop : null;
		const activo = this.documento.activeElement;
		const focoId = activo && activo.dataset ? activo.dataset.elemento : null;
		this.pintarReparto();
		if (this.vistaEl && Number.isFinite(scroll)) this.vistaEl.scrollTop = scroll;
		if (focoId) restaurarFocoElemento(this.raiz, focoId);
	}

	crearSeccionRepartoCompleto() {
		if (!this.base || this.base.kind !== 'movie' || !this.repartoCompletoDisponible) return null;
		if (this.repartoCompletoEstado === 'listo'
			&& (!this.repartoCompletoFilas || !this.repartoCompletoFilas.length)) return null;
		const seccion = crearElemento(
			this.documento,
			'section',
			'ficha-seccion ficha-reparto-completo',
		);
		this.llenarSeccionRepartoCompleto(seccion);
		return seccion;
	}

	llenarSeccionRepartoCompleto(seccion) {
		const documento = this.documento;
		seccion.replaceChildren();
		seccion.removeAttribute('aria-busy');
		const estado = this.repartoCompletoEstado;
		if (estado === 'inicial' || estado === 'cargando') {
			seccion.setAttribute('aria-busy', 'true');
			seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.ficha.reparto_completo')));
			const panel = crearElemento(documento, 'div', 'reparto-carga');
			panel.style.height = '134px';
			panel.setAttribute('aria-hidden', 'true');
			seccion.appendChild(panel);
			return;
		}
		if (estado === 'error') {
			seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.ficha.reparto_completo')));
			const alerta = crearElemento(documento, 'div', 'reparto-completo-error');
			alerta.setAttribute('role', 'alert');
			alerta.appendChild(crearElemento(
				documento,
				'p',
				'error-accion',
				this.t('vigilia.ficha.reparto_completo_sin_conexion'),
			));
			const boton = crearElemento(documento, 'button', 'btn', this.t('vigilia.comun.reintentar'));
			boton.type = 'button';
			boton.addEventListener('click', () => {
				if (this.repartoCompletoEstado === 'cargando') return;
				boton.disabled = true;
				const spinner = crearElemento(documento, 'span', 'btn-spinner');
				spinner.innerHTML = ICONO_SPINNER;
				const texto = crearElemento(documento, 'span', '', this.t('vigilia.comun.reintentando'));
				boton.replaceChildren(spinner, texto);
				boton.style.minWidth = `${Math.max(110, Number(boton.offsetWidth) || 0)}px`;
				this.pedirRepartoCompleto(true);
			});
			alerta.appendChild(boton);
			seccion.appendChild(alerta);
			return;
		}
		const filas = this.repartoCompletoFilas || [];
		if (!filas.length) return;
		const titulo = crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.ficha.reparto_completo'));
		titulo.appendChild(crearElemento(
			documento,
			'span',
			'seccion-cuenta num',
			this.formato.cifra(filas.length),
		));
		seccion.appendChild(titulo);
		seccion.appendChild(crearContenidoOficiosRepartoCompleto(documento, filas, this.almacen, this.ctx));
	}

	actualizarSeccionRepartoCompleto() {
		if (this.destruido) return;
		const vacio = this.repartoCompletoEstado === 'listo'
			&& (!this.repartoCompletoFilas || !this.repartoCompletoFilas.length);
		const debeVerse = this.base
			&& this.base.kind === 'movie'
			&& this.base.imdb
			&& this.repartoCompletoDisponible
			&& !vacio;
		if (!debeVerse) {
			if (this.seccionRepartoCompleto) {
				this.seccionRepartoCompleto.remove();
				this.seccionRepartoCompleto = null;
			}
			return;
		}
		if (!this.seccionRepartoCompleto) {
			this.seccionRepartoCompleto = this.crearSeccionRepartoCompleto();
			if (this.seccionRepartoCompleto) this.raiz.appendChild(this.seccionRepartoCompleto);
			return;
		}
		const scroll = this.vistaEl ? this.vistaEl.scrollTop : null;
		this.llenarSeccionRepartoCompleto(this.seccionRepartoCompleto);
		if (this.vistaEl && Number.isFinite(scroll)) this.vistaEl.scrollTop = scroll;
	}

	pedirRepartoCompleto(forzar = false) {
		if (this.destruido) return;
		if (!this.base || this.base.kind !== 'movie' || !this.base.imdb || !this.repartoCompletoDisponible) return;
		if (this.repartoCompletoPedido && !forzar) return;
		const estadoPrevio = this.repartoCompletoEstado;
		const filasPrevias = this.repartoCompletoFilas;
		this.repartoCompletoPedido = true;
		const gen = ++this.repartoCompletoPeticion;
		this.repartoCompletoEstado = 'cargando';
		if (!forzar && estadoPrevio === 'inicial') this.actualizarSeccionRepartoCompleto();
		const imdb = this.base.imdb;
		intentar(() => this.almacen.repartoCompleto(imdb))
			.then((filas) => {
				if (this.destruido || gen !== this.repartoCompletoPeticion) return;
				const nuevas = Array.isArray(filas) ? filas : [];
				const cambiaron = !mismasFilas(filasPrevias, nuevas);
				this.repartoCompletoEstado = 'listo';
				this.repartoCompletoFilas = nuevas;
				if (cambiaron) this.actualizarSeccionRepartoCompleto();
			})
			.catch((error) => {
				if (this.destruido || gen !== this.repartoCompletoPeticion) return;
				console.error('No se pudo cargar el reparto completo:', error);
				if (filasPrevias && filasPrevias.length) {
					this.repartoCompletoEstado = 'listo';
					this.repartoCompletoFilas = filasPrevias;
					return;
				}
				this.repartoCompletoEstado = 'error';
				this.repartoCompletoFilas = null;
				this.actualizarSeccionRepartoCompleto();
			});
	}

	suscribir() {
		if (!this.almacen || typeof this.almacen.alCambiar !== 'function') return;
		this.desuscribir = this.almacen.alCambiar((evento) => {
			if (this.destruido || !evento || !evento.cine) return;
			const activo = this.documento.activeElement;
			const focoId = activo && activo.dataset ? activo.dataset.elemento : null;
			const scrollPrevio = this.vistaEl ? this.vistaEl.scrollTop : null;
			this.cinePedido = false;
			this.cineFallido = false;
			if (this.repartoCompletoDisponible) this.repartoCompletoPedido = false;
			this.actualizarReparto();
			this.pedirRepartoCompleto();
			if (focoId) restaurarFocoElemento(this.raiz, focoId);
			if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
			marcarVersionAplicada();
		});
	}

	destruir() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) {
			this.desuscribir();
			this.desuscribir = null;
		}
	}
}

export function aportarSeccion(ctx, datos = {}) {
	if (!datos.detalle) return null;
	const seccion = new SeccionReparto(ctx, datos);
	const vacio = !seccion.seccionReparto && !seccion.seccionRepartoCompleto
		&& !(seccion.base && seccion.base.kind === 'movie' && seccion.base.imdb && seccion.repartoCompletoDisponible);
	if (vacio) {
		seccion.destruir();
		return null;
	}
	return seccion.raiz;
}
