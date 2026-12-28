// Vistas de serie y temporada: héroe, temporadas en rejilla y episodios en lista.
import { intentar } from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import {
	crearPortada,
	elegirAnchoMiniatura,
	pintarPortada,
} from '../portada.js';
import { rutaElemento } from '../rutas.js';
import { codificarId } from '/js/rutas.js';
import { geometriaRejilla } from '/js/virtual.js';
import {
	crearPortadaHeroe,
	crearSeccionReparto,
	crearSeccionSinopsis,
} from './ficha.js';
import {
	crearListaVirtual,
	crearPanelCarga,
	crearVacio,
	cambioAfecta,
	marcarVersionAplicada,
	pintarLineaMeta,
	restaurarFocoElemento,
} from '/js/vistas/comun.js';

function rutaVer(id) {
	return `/ver/${codificarId(id)}`;
}

const HUECO_COL = 18;
const HUECO_FILA = 22;
const FILA_EPISODIO = 70;

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function crearEnlace(documento, texto, href, clase = 'ficha-enlace') {
	const a = crearElemento(documento, 'a', clase, texto);
	a.href = href;
	return a;
}

class VistaSerie {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta;
		this.id = opciones.ruta.id;
		this.vistaEl = opciones.vistaEl;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.navegar = typeof opciones.navegar === 'function' ? opciones.navegar : () => {};
		this.dpr = opciones.dpr || 1;
		this.tamano = Number(opciones.tamano) > 0 ? Number(opciones.tamano) : 158;
		this.documento = globalThis.document;
		this.destruido = false;
		this.base = this.almacen.elemento(this.id);
		this.detalle = this.almacen.ficha(this.id);
		this.hijos = this.base ? this.almacen.hijos(this.id) : [];
		this.listaEpisodios = null;
		this.cargandoHijos = false;
		this.cargandoDetalle = false;
		this.detallesPedidos = new Set();
		this._alResize = () => this.alRedimensionar();
		this.crearEstructura();
	}

	crearEstructura() {
		const documento = this.documento;
		this.raiz = crearElemento(documento, 'div', 'ficha ficha-serie');
		this.heroe = crearElemento(documento, 'header', 'ficha-heroe');
		this.anchoPortada = 176;
		this.altoPortada = 264;
		this.portada = crearPortadaHeroe(
			this.almacen,
			this.base || { id: this.id, title: '', color: '' },
			this.anchoPortada,
			this.altoPortada,
			this.dpr,
		);
		this.textoHeroe = crearElemento(documento, 'div', 'ficha-texto');
		this.rotulo = crearElemento(documento, 'div', 'ficha-rotulo rotulo');
		this.titulo = crearElemento(documento, 'h1', 'ficha-titulo');
		this.aviso = crearElemento(documento, 'p', 'ficha-aviso');
		this.aviso.hidden = true;
		this.meta = crearElemento(documento, 'div', 'ficha-meta');
		this.tecnica = crearElemento(documento, 'div', 'ficha-tecnica num');
		this.tecnica.hidden = true;
		this.textoHeroe.append(this.rotulo, this.titulo, this.aviso, this.meta, this.tecnica);
		this.heroe.append(this.portada, this.textoHeroe);
		this.raiz.appendChild(this.heroe);
		const cuerpo = crearElemento(documento, 'div', 'ficha-cuerpo');
		this.raiz.appendChild(cuerpo);
		this.zonaDetalle = crearElemento(documento, 'div', 'ficha-detalle');
		this.zonaHijos = crearElemento(documento, 'div', 'ficha-hijos');
		cuerpo.append(this.zonaDetalle, this.zonaHijos);
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
		if (this.armazon) this.armazon.fijarControles(null);
	}

	iniciar() {
		if (this.base) {
			this.pintarCabecera();
			this.pintarDetalle();
			this.pintarHijos();
			this.cargarDetalle();
		} else {
			this.mostrarAusente();
		}
		this.fijarMigas();
		this.suscribir();
		if (typeof globalThis.window !== 'undefined' && typeof globalThis.window.addEventListener === 'function') {
			globalThis.window.addEventListener('resize', this._alResize);
		}
		return this;
	}

	mostrarAusente() {
		this.rotulo.textContent = '';
		this.titulo.textContent = '';
		this.aviso.hidden = false;
		this.aviso.textContent = this.t('biblioteca.comun.ausente_titulo');
		this.zonaHijos.replaceChildren(
			crearVacio(
				this.documento,
				this.t('biblioteca.comun.ausente_titulo'),
				this.t('biblioteca.comun.ausente_texto'),
			),
		);
	}

	nombreBiblioteca() {
		if (!this.base || typeof this.almacen.bibliotecas !== 'function') return '';
		const biblioteca = this.almacen.bibliotecas().find((b) => b.id === this.base.lib);
		return biblioteca ? biblioteca.nombre : '';
	}

	fijarMigas() {
		if (!this.armazon) return;
		const tramos = [];
		const nombre = this.nombreBiblioteca();
		if (nombre && this.base) tramos.push({ texto: nombre, href: `/biblioteca/${this.base.lib}` });
		if (this.base && this.base.kind === 'season') {
			const serie = this.almacen.elemento(this.base.parent);
			if (serie) tramos.push({ texto: serie.title, href: rutaElemento(serie.id) });
		}
		if (this.base) tramos.push({ texto: this.base.title || '' });
		this.armazon.fijarMigas(tramos);
	}

	pintarCabecera() {
		if (!this.base) {
			this.aviso.hidden = false;
			this.aviso.textContent = this.t('biblioteca.comun.ausente_titulo');
			return;
		}
		this.aviso.hidden = true;
		this.aviso.textContent = '';
		this.titulo.textContent = this.base.title || '';
		this.titulo.classList.toggle('largo', Array.from(this.base.title || '').length > 28);
		if (this.base.kind === 'season') this.pintarMetaTemporada();
		else this.pintarMetaSerie();
		this.pintarPortada();
		this.fijarMigas();
	}

	pintarMetaTemporada() {
		this.rotulo.textContent = this.base.index !== null && this.base.index !== undefined
			? this.t('biblioteca.serie.rotulo_temporada_n', { n: this.base.index })
			: this.t('biblioteca.serie.rotulo_temporada');
		const partes = [];
		const serie = this.almacen.elemento(this.base.parent);
		if (serie) partes.push(crearEnlace(this.documento, serie.title, rutaElemento(serie.id)));
		if (this.base.year !== null && this.base.year !== undefined) partes.push(String(this.base.year));
		if (this.base.nchild !== null && this.base.nchild !== undefined) {
			partes.push(this.t('biblioteca.serie.n_episodios', { n: this.base.nchild }));
		}
		if (this.detalle && Array.isArray(this.detalle.genres) && this.detalle.genres.length) {
			partes.push(this.detalle.genres.join(', '));
		}
		pintarLineaMeta(this.meta, partes, this.documento);
	}

	pintarMetaSerie() {
		this.rotulo.textContent = this.t('biblioteca.serie.rotulo_serie');
		const partes = [];
		if (this.base.year !== null && this.base.year !== undefined) partes.push(String(this.base.year));
		if (this.base.nchild !== null && this.base.nchild !== undefined) {
			partes.push(this.t('biblioteca.serie.n_temporadas', { n: this.base.nchild }));
		}
		if (this.base.nleaf !== null && this.base.nleaf !== undefined) {
			partes.push(this.t('biblioteca.serie.n_episodios', { n: this.base.nleaf }));
		}
		if (this.detalle && this.detalle.studio) partes.push(this.detalle.studio);
		if (this.detalle && Array.isArray(this.detalle.genres) && this.detalle.genres.length) {
			partes.push(this.detalle.genres.join(', '));
		}
		pintarLineaMeta(this.meta, partes, this.documento);
	}

	pintarPortada() {
		const url = this.base.img
			? this.almacen.miniatura(this.base, elegirAnchoMiniatura(this.anchoPortada, this.dpr))
			: '';
		pintarPortada(this.portada, this.base, {
			ancho: this.anchoPortada,
			alto: this.altoPortada,
			redonda: false,
			url,
		});
	}

	pintarDetalle() {
		this.zonaDetalle.replaceChildren();
		const sinopsis = crearSeccionSinopsis(this.detalle, this.documento);
		const reparto = crearSeccionReparto(this.detalle, this.documento, this.t);
		if (sinopsis) this.zonaDetalle.appendChild(sinopsis);
		if (reparto) this.zonaDetalle.appendChild(reparto);
	}

	pintarPlaceholderHijos(mensaje) {
		this.zonaHijos.replaceChildren();
		if (mensaje) {
			this.zonaHijos.appendChild(crearElemento(this.documento, 'p', 'error-accion', mensaje));
			return;
		}
		this.zonaHijos.appendChild(crearPanelCarga(this.documento, 120));
	}

	anchoUtil() {
		const ancho = this.vistaEl && Number.isFinite(this.vistaEl.clientWidth) && this.vistaEl.clientWidth > 0
			? this.vistaEl.clientWidth
			: 1193;
		return Math.max(0, ancho - 44);
	}

	crearTarjetaTemporada(temporada, indice, geo) {
		const documento = this.documento;
		const col = indice % geo.columnas;
		const fila = Math.floor(indice / geo.columnas);
		const enlace = crearElemento(documento, 'a', `tarjeta${geo.bloque === 26 ? ' compacta' : ''}`);
		enlace.href = rutaElemento(temporada.id);
		enlace.dataset.elemento = temporada.id;
		enlace.style.left = `${col * (geo.ancho + HUECO_COL)}px`;
		enlace.style.top = `${fila * geo.paso}px`;
		enlace.style.width = `${geo.ancho}px`;
		enlace.style.height = `${geo.altoTarjeta}px`;
		const caja = crearPortada();
		const url = temporada.img
			? this.almacen.miniatura(temporada, elegirAnchoMiniatura(geo.ancho, this.dpr))
			: '';
		pintarPortada(caja, temporada, {
			ancho: geo.ancho,
			alto: geo.portada,
			redonda: false,
			url,
		});
		const nombre = crearElemento(
			documento,
			'div',
			'tarjeta-t',
			temporada.title || this.t('biblioteca.serie.temporada_n', { n: temporada.index ?? indice + 1 }),
		);
		const total = temporada.nchild ?? temporada.nleaf ?? 0;
		const linea = crearElemento(documento, 'div', 'tarjeta-s num', this.t('biblioteca.serie.n_episodios', { n: total }));
		enlace.append(caja, nombre, linea);
		enlace.setAttribute('aria-label', `${temporada.title || ''}${temporada.year ? `, ${temporada.year}` : ''}`);
		return enlace;
	}

	pintarTemporadas() {
		this.zonaHijos.replaceChildren();
		const seccion = crearElemento(this.documento, 'section', 'ficha-seccion ficha-temporadas');
		seccion.appendChild(crearElemento(this.documento, 'h2', 'seccion-h2', this.t('biblioteca.serie.temporadas')));
		if (!this.hijos || !this.hijos.length) {
			seccion.appendChild(crearElemento(this.documento, 'p', 'ficha-vacio', this.t('biblioteca.serie.sin_temporadas')));
			this.zonaHijos.appendChild(seccion);
			return;
		}
		const geo = geometriaRejilla(this.anchoUtil(), this.tamano, 1.5);
		const rejilla = crearElemento(this.documento, 'div', 'rejilla-simple');
		rejilla.style.height = `${Math.ceil(this.hijos.length / geo.columnas) * geo.paso - HUECO_FILA}px`;
		this.hijos.forEach((temporada, indice) => {
			rejilla.appendChild(this.crearTarjetaTemporada(temporada, indice, geo));
		});
		seccion.appendChild(rejilla);
		this.zonaHijos.appendChild(seccion);
	}

	crearNodoEpisodio() {
		const documento = this.documento;
		const contenedor = crearElemento(documento, 'div', 'ep-caja');
		const enlace = crearElemento(documento, 'a', 'fila-episodio');
		const numero = crearElemento(documento, 'span', 'ep-num num');
		const caja = crearElemento(documento, 'span', 'ep-mini');
		const portadaEp = crearPortada();
		caja.appendChild(portadaEp);
		const texto = crearElemento(documento, 'span', 'ep-texto');
		const tituloEp = crearElemento(documento, 'span', 'ep-titulo');
		const sinopsis = crearElemento(documento, 'span', 'ep-sinopsis');
		texto.append(tituloEp, sinopsis);
		const duracion = crearElemento(documento, 'span', 'ep-dur num');
		const tecnicaEp = crearElemento(documento, 'span', 'ep-tec num');
		enlace.append(numero, caja, texto, duracion, tecnicaEp);
		const play = crearElemento(documento, 'button', 'ep-play');
		play.type = 'button';
		play.setAttribute('aria-label', this.t('biblioteca.serie.reproducir_episodio'));
		play.innerHTML = '<svg viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M7 4.8v14.4L20 12 7 4.8Z"/></svg>';
		play.addEventListener('click', () => {
			const actual = contenedor._episodioActual;
			if (!actual) return;
			this.navegar(rutaVer(actual.id));
		});
		contenedor._enlace = enlace;
		contenedor._episodio = {
			enlace, play, numero, portadaEp, tituloEp, sinopsis, duracion, tecnicaEp,
		};
		contenedor.append(enlace, play);
		return contenedor;
	}

	pedirDetalleEpisodio(episodio) {
		if (this.detallesPedidos.has(episodio.id)) return;
		if (typeof this.almacen.ficha === 'function' && this.almacen.ficha(episodio.id)) return;
		if (typeof this.almacen.cargarFicha !== 'function') return;
		this.detallesPedidos.add(episodio.id);
		intentar(() => this.almacen.cargarFicha(episodio.id))
			.then(() => {
				if (this.destruido || !this.listaEpisodios) return;
				this.listaEpisodios.refrescar();
			})
			.catch((error) => {
				console.error('No se pudo cargar la ficha del episodio:', episodio.id, error);
			});
	}

	pintarNodoEpisodio(nodo, episodio, indice) {
		const campos = nodo._episodio;
		const enlace = campos.enlace;
		enlace.href = rutaElemento(episodio.id);
		enlace.dataset.elemento = episodio.id;
		enlace.setAttribute('aria-label', episodio.title || '');
		nodo.dataset.elemento = episodio.id;
		nodo._episodioActual = episodio;
		campos.numero.textContent = episodio.index !== null && episodio.index !== undefined
			? String(episodio.index)
			: String(indice + 1);
		const url = episodio.img
			? this.almacen.miniatura(episodio, elegirAnchoMiniatura(96, this.dpr))
			: '';
		pintarPortada(campos.portadaEp, episodio, { ancho: 96, alto: 54, redonda: false, url });
		campos.tituloEp.textContent = episodio.title || '';
		const detalleEp = typeof this.almacen.ficha === 'function' ? this.almacen.ficha(episodio.id) : null;
		if (detalleEp && detalleEp.summary) {
			campos.sinopsis.textContent = String(detalleEp.summary).split(/\n+/)[0];
		} else {
			campos.sinopsis.textContent = '';
			this.pedirDetalleEpisodio(episodio);
		}
		campos.duracion.textContent = episodio.dur ? this.formato.duracion(episodio.dur) : '';
		campos.tecnicaEp.textContent = [
			episodio.height ? `${episodio.height}p` : '',
			episodio.size ? this.formato.tamano(episodio.size) : '',
		].filter(Boolean).join(' · ');
		const temporada = this.base && this.base.index !== null && this.base.index !== undefined
			? this.t('biblioteca.ficha.codigo_temporada', { n: this.base.index })
			: '';
		const numeroEp = episodio.index !== null && episodio.index !== undefined
			? this.t('biblioteca.ficha.codigo_episodio', { n: episodio.index })
			: '';
		campos.play.setAttribute(
			'aria-label',
			[this.t('biblioteca.comun.reproducir'), temporada, numeroEp, episodio.title || ''].filter(Boolean).join(' · '),
		);
		let sinVideo = false;
		if (detalleEp && Array.isArray(detalleEp.media)) {
			sinVideo = !detalleEp.media.some((version) => {
				if (Array.isArray(version)) return Boolean(String(version[2] || '').trim());
				return Boolean(String((version && (version.vcodec || version.video_codec)) || '').trim());
			});
		}
		campos.play.hidden = sinVideo;
		campos.play.disabled = sinVideo;
	}

	pintarEpisodios() {
		if (this.listaEpisodios) {
			this.listaEpisodios.destruir();
			this.listaEpisodios = null;
		}
		this.zonaHijos.replaceChildren();
		const seccion = crearElemento(this.documento, 'section', 'ficha-seccion ficha-episodios');
		seccion.appendChild(crearElemento(this.documento, 'h2', 'seccion-h2', this.t('biblioteca.serie.episodios')));
		if (!this.hijos || !this.hijos.length) {
			seccion.appendChild(crearElemento(this.documento, 'p', 'ficha-vacio', this.t('biblioteca.serie.sin_episodios')));
			this.zonaHijos.appendChild(seccion);
			return;
		}
		const cuerpoLista = crearElemento(this.documento, 'div', 'episodios-cuerpo');
		seccion.appendChild(cuerpoLista);
		this.zonaHijos.appendChild(seccion);
		this.listaEpisodios = crearListaVirtual({
			vistaEl: this.vistaEl,
			contenedor: cuerpoLista,
			altoFila: FILA_EPISODIO,
			crearNodo: () => this.crearNodoEpisodio(),
			pintarNodo: (nodo, episodio, indice) => this.pintarNodoEpisodio(nodo, episodio, indice),
		});
		this.listaEpisodios.fijar(this.hijos);
	}

	pintarHijos() {
		if (!this.base) return;
		if (this.hijos === null) {
			this.pintarPlaceholderHijos();
			this.cargarHijos();
			return;
		}
		if (this.base.kind === 'season') this.pintarEpisodios();
		else this.pintarTemporadas();
	}

	cargarHijos() {
		if (this.cargandoHijos || typeof this.almacen.cargarHijos !== 'function') return;
		this.cargandoHijos = true;
		intentar(() => this.almacen.cargarHijos(this.id))
			.then((filas) => {
				this.cargandoHijos = false;
				if (this.destruido) return;
				this.hijos = Array.isArray(filas) ? filas : [];
				this.pintarHijos();
			})
			.catch((error) => {
				this.cargandoHijos = false;
				if (this.destruido) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudieron cargar los hijos:', error);
				this.pintarPlaceholderHijos(this.t('biblioteca.comun.error_hijos', { motivo }));
			});
	}

	cargarDetalle() {
		if (this.detalle || this.cargandoDetalle || typeof this.almacen.cargarFicha !== 'function') return;
		this.cargandoDetalle = true;
		intentar(() => this.almacen.cargarFicha(this.id))
			.then((cargado) => {
				this.cargandoDetalle = false;
				if (this.destruido) return;
				this.detalle = cargado || this.almacen.ficha(this.id);
				if (!this.detalle) return;
				this.pintarCabecera();
				this.pintarDetalle();
			})
			.catch((error) => {
				this.cargandoDetalle = false;
				if (this.destruido) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudo cargar la ficha:', error);
				this.zonaDetalle.replaceChildren(
					crearElemento(this.documento, 'p', 'error-accion', this.t('biblioteca.comun.error_ficha', { motivo })),
				);
			});
	}

	suscribir() {
		this.desuscribir = this.almacen.alCambiar((evento) => {
			if (this.destruido) return;
			const lib = this.base ? this.base.lib : null;
			if (!cambioAfecta(evento, this.almacen, this.id, lib)) return;
			const activo = this.documento.activeElement;
			const focoId = activo && activo.dataset ? activo.dataset.elemento : null;
			const scrollPrevio = this.vistaEl ? this.vistaEl.scrollTop : null;
			this.base = this.almacen.elemento(this.id);
			this.detalle = this.almacen.ficha(this.id);
			this.hijos = this.base ? this.almacen.hijos(this.id) : [];
			this.pintarCabecera();
			this.pintarDetalle();
			if (this.base) this.pintarHijos();
			else if (this.listaEpisodios) {
				this.listaEpisodios.destruir();
				this.listaEpisodios = null;
			}
			if (focoId) restaurarFocoElemento(this.raiz, focoId);
			if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
			marcarVersionAplicada();
		});
	}

	alRedimensionar() {
		if (!this.destruido && this.base && this.base.kind === 'show' && this.hijos !== null) {
			this.pintarTemporadas();
		}
	}

	cambiarTamano(valor) {
		const nuevo = Number(valor);
		if (!Number.isFinite(nuevo) || nuevo <= 0) return;
		this.tamano = nuevo;
		if (this.base && this.base.kind === 'show' && this.hijos !== null) this.pintarTemporadas();
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) this.desuscribir();
		if (this.listaEpisodios) this.listaEpisodios.destruir();
		if (typeof globalThis.window !== 'undefined' && typeof globalThis.window.removeEventListener === 'function') {
			globalThis.window.removeEventListener('resize', this._alResize);
		}
		this.raiz.remove();
	}
}

export function montarSerie(opciones) {
	return new VistaSerie(opciones).iniciar();
}
