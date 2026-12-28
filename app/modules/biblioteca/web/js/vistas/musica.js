// Vistas de artista, álbum y pista (que abre su álbum con la pista resaltada).
import { intentar } from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import {
	crearPortada,
	elegirAnchoMiniatura,
	pintarPortada,
} from '../portada.js';
import { rutaElemento } from '../rutas.js';
import { geometriaRejilla } from '/js/virtual.js';
import {
	crearPortadaHeroe,
	crearSeccionSinopsis,
} from './ficha.js';
import {
	crearListaVirtual,
	crearPanelCarga,
	crearVacio,
	cambioAfecta,
	formatearCodec,
	marcarVersionAplicada,
	pintarLineaMeta,
	restaurarFocoElemento,
} from '/js/vistas/comun.js';

const HUECO_COL = 18;
const HUECO_FILA = 22;
const FILA_PISTA = 40;

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function crearEnlace(documento, texto, href) {
	const a = crearElemento(documento, 'a', 'ficha-enlace', texto);
	a.href = href;
	return a;
}

class VistaMusica {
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
		this.dpr = opciones.dpr || 1;
		this.tamano = Number(opciones.tamano) > 0 ? Number(opciones.tamano) : 158;
		this.documento = globalThis.document;
		this.destruido = false;
		this.filaRuta = this.almacen.elemento(this.id);
		this.base = this.filaRuta;
		this.resaltadaId = null;
		this.avisoAlbum = '';
		this.resolverRutaPista();
		this.detalle = this.base ? this.almacen.ficha(this.base.id) : null;
		this.hijos = this.base ? this.almacen.hijos(this.base.id) : [];
		this.listaPistas = null;
		this.cargandoHijos = false;
		this.cargandoDetalle = false;
		this.detallesPedidos = new Set();
		this._alResize = () => this.alRedimensionar();
		this.crearEstructura();
	}

	resolverRutaPista() {
		if (!this.filaRuta || this.filaRuta.kind !== 'track') return;
		const album = this.almacen.elemento(this.filaRuta.parent);
		if (album && album.kind === 'album') {
			this.base = album;
			this.resaltadaId = this.filaRuta.id;
		} else {
			this.base = null;
			this.avisoAlbum = 'biblioteca.musica.album_no_encontrado';
		}
	}

	crearEstructura() {
		const documento = this.documento;
		this.raiz = crearElemento(documento, 'div', 'ficha ficha-musica');
		this.heroe = crearElemento(documento, 'header', 'ficha-heroe ficha-heroe-musica');
		const esArtista = this.base && this.base.kind === 'artist';
		this.anchoPortada = 216;
		this.altoPortada = 216;
		this.portada = crearPortadaHeroe(
			this.almacen,
			this.base || { id: this.id, title: '', color: '' },
			this.anchoPortada,
			this.altoPortada,
			this.dpr,
			{ redonda: !!esArtista },
		);
		if (!esArtista) this.portada.classList.add('album');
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
		this.aviso.textContent = this.avisoAlbum
			? this.t(this.avisoAlbum)
			: this.t('biblioteca.comun.ausente_titulo');
		this.zonaHijos.replaceChildren(
			crearVacio(this.documento, this.avisoAlbum ? this.t(this.avisoAlbum) : this.t('biblioteca.comun.ausente_titulo'), ''),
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
		if (this.base && this.base.kind === 'album') {
			const artista = this.almacen.elemento(this.base.parent);
			if (artista) tramos.push({ texto: artista.title, href: rutaElemento(artista.id) });
		}
		if (this.base) tramos.push({ texto: this.base.title || '' });
		this.armazon.fijarMigas(tramos);
	}

	pintarCabecera() {
		if (!this.base) {
			this.aviso.hidden = false;
			this.aviso.textContent = this.avisoAlbum
			? this.t(this.avisoAlbum)
			: this.t('biblioteca.comun.ausente_titulo');
			return;
		}
		this.aviso.hidden = true;
		this.aviso.textContent = '';
		this.titulo.textContent = this.base.title || '';
		this.titulo.classList.toggle('largo', Array.from(this.base.title || '').length > 28);
		if (this.base.kind === 'album') this.pintarMetaAlbum();
		else this.pintarMetaArtista();
		this.pintarPortada();
		this.fijarMigas();
	}

	pintarMetaAlbum() {
		this.rotulo.textContent = this.t('biblioteca.musica.rotulo_album');
		const partes = [];
		const artista = this.almacen.elemento(this.base.parent);
		if (artista) partes.push(crearEnlace(this.documento, artista.title, rutaElemento(artista.id)));
		if (this.base.year !== null && this.base.year !== undefined) partes.push(String(this.base.year));
		if (this.base.nchild !== null && this.base.nchild !== undefined) {
			partes.push(this.t('biblioteca.musica.n_pistas', { n: this.base.nchild }));
		}
		if (this.base.dur) partes.push(this.formato.duracion(this.base.dur));
		if (this.detalle && Array.isArray(this.detalle.genres) && this.detalle.genres.length) {
			partes.push(this.detalle.genres.join(', '));
		}
		pintarLineaMeta(this.meta, partes, this.documento);
	}

	pintarMetaArtista() {
		this.rotulo.textContent = this.t('biblioteca.musica.rotulo_artista');
		const partes = [];
		if (this.base.nchild !== null && this.base.nchild !== undefined) {
			partes.push(this.t('biblioteca.musica.n_albumes', { n: this.base.nchild }));
		}
		if (this.base.nleaf !== null && this.base.nleaf !== undefined) {
			partes.push(this.t('biblioteca.musica.n_pistas', { n: this.base.nleaf }));
		}
		if (this.detalle && Array.isArray(this.detalle.genres) && this.detalle.genres.length) {
			partes.push(this.detalle.genres.join(', '));
		}
		pintarLineaMeta(this.meta, partes, this.documento);
	}

	pintarPortada() {
		const esAlbum = this.base.kind === 'album';
		const url = this.base.img
			? this.almacen.miniatura(this.base, elegirAnchoMiniatura(this.anchoPortada, this.dpr))
			: '';
		pintarPortada(this.portada, this.base, {
			ancho: this.anchoPortada,
			alto: this.altoPortada,
			redonda: !esAlbum,
			url,
		});
		this.portada.classList.toggle('album', esAlbum);
	}

	pintarDetalle() {
		this.zonaDetalle.replaceChildren();
		const sinopsis = crearSeccionSinopsis(this.detalle, this.documento);
		if (sinopsis) this.zonaDetalle.appendChild(sinopsis);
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

	crearTarjetaAlbum(album, indice, geo) {
		const documento = this.documento;
		const col = indice % geo.columnas;
		const fila = Math.floor(indice / geo.columnas);
		const enlace = crearElemento(documento, 'a', `tarjeta${geo.bloque === 26 ? ' compacta' : ''}`);
		enlace.href = rutaElemento(album.id);
		enlace.dataset.elemento = album.id;
		enlace.style.left = `${col * (geo.ancho + HUECO_COL)}px`;
		enlace.style.top = `${fila * geo.paso}px`;
		enlace.style.width = `${geo.ancho}px`;
		enlace.style.height = `${geo.altoTarjeta}px`;
		const caja = crearPortada();
		const url = album.img
			? this.almacen.miniatura(album, elegirAnchoMiniatura(geo.ancho, this.dpr))
			: '';
		pintarPortada(caja, album, {
			ancho: geo.ancho,
			alto: geo.portada,
			redonda: false,
			url,
		});
		const nombre = crearElemento(documento, 'div', 'tarjeta-t', album.title || '');
		const inferior = album.year !== null && album.year !== undefined
			? String(album.year)
			: (album.nchild !== null && album.nchild !== undefined
				? this.t('biblioteca.musica.n_pistas', { n: album.nchild })
				: '');
		const linea = crearElemento(documento, 'div', 'tarjeta-s num', inferior);
		enlace.append(caja, nombre, linea);
		enlace.setAttribute('aria-label', `${album.title || ''}${album.year ? `, ${album.year}` : ''}`);
		return enlace;
	}

	pintarAlbumes() {
		this.zonaHijos.replaceChildren();
		const seccion = crearElemento(this.documento, 'section', 'ficha-seccion ficha-albumes');
		seccion.appendChild(crearElemento(this.documento, 'h2', 'seccion-h2', this.t('biblioteca.musica.albumes_titulo')));
		if (!this.hijos || !this.hijos.length) {
			seccion.appendChild(crearElemento(this.documento, 'p', 'ficha-vacio', this.t('biblioteca.musica.sin_albumes')));
			this.zonaHijos.appendChild(seccion);
			return;
		}
		const geo = geometriaRejilla(this.anchoUtil(), this.tamano, 1);
		const rejilla = crearElemento(this.documento, 'div', 'rejilla-simple');
		rejilla.style.height = `${Math.ceil(this.hijos.length / geo.columnas) * geo.paso - HUECO_FILA}px`;
		this.hijos.forEach((album, indice) => {
			rejilla.appendChild(this.crearTarjetaAlbum(album, indice, geo));
		});
		seccion.appendChild(rejilla);
		this.zonaHijos.appendChild(seccion);
	}

	formatoDePista(pista) {
		const detallePista = typeof this.almacen.ficha === 'function' ? this.almacen.ficha(pista.id) : null;
		const media = detallePista && Array.isArray(detallePista.media) ? detallePista.media[0] : null;
		if (Array.isArray(media)) {
			const container = media[3] ? String(media[3]).toUpperCase() : '';
			const kbps = media[4] !== null && media[4] !== undefined ? Number(media[4]) : null;
			const partes = [];
			if (container) partes.push(container);
			if (Number.isFinite(kbps) && kbps > 0) partes.push(`${this.formato.cifra(kbps)} kb/s`);
			if (partes.length) return partes.join(' · ');
		}
		if (pista.vcodec) return formatearCodec(pista.vcodec);
		return '';
	}

	pedirDetallePista(pista) {
		if (this.detallesPedidos.has(pista.id)) return;
		if (typeof this.almacen.ficha === 'function' && this.almacen.ficha(pista.id)) return;
		if (typeof this.almacen.cargarFicha !== 'function') return;
		this.detallesPedidos.add(pista.id);
		intentar(() => this.almacen.cargarFicha(pista.id))
			.then(() => {
				if (this.destruido || !this.listaPistas) return;
				this.listaPistas.refrescar();
			})
			.catch((error) => {
				console.error('No se pudo cargar la ficha de la pista:', pista.id, error);
			});
	}

	crearNodoPista() {
		const documento = this.documento;
		const enlace = crearElemento(documento, 'a', 'fila-pista');
		const numero = crearElemento(documento, 'span', 'pista-num num');
		const tituloPista = crearElemento(documento, 'span', 'pista-t');
		const formato = crearElemento(documento, 'span', 'pista-formato num');
		const duracion = crearElemento(documento, 'span', 'pista-dur num');
		const tamanoPista = crearElemento(documento, 'span', 'pista-tam num');
		enlace.append(numero, tituloPista, formato, duracion, tamanoPista);
		enlace._pista = { numero, tituloPista, formato, duracion, tamanoPista };
		return enlace;
	}

	pintarNodoPista(nodo, pista, indice) {
		nodo.href = rutaElemento(pista.id);
		nodo.dataset.elemento = pista.id;
		nodo.setAttribute('aria-label', pista.title || '');
		const campos = nodo._pista;
		campos.numero.textContent = pista.index !== null && pista.index !== undefined
			? String(pista.index)
			: String(indice + 1);
		campos.tituloPista.textContent = pista.title || '';
		const formato = this.formatoDePista(pista);
		campos.formato.textContent = formato;
		if (!formato && !(typeof this.almacen.ficha === 'function' && this.almacen.ficha(pista.id))) {
			this.pedirDetallePista(pista);
		}
		campos.duracion.textContent = pista.dur ? this.formato.duracion(pista.dur) : '';
		campos.tamanoPista.textContent = pista.size ? this.formato.tamano(pista.size) : '';
		const esResaltada = this.resaltadaId !== null && pista.id === this.resaltadaId;
		nodo.classList.toggle('sel', esResaltada);
		if (esResaltada) nodo.setAttribute('aria-current', 'true');
		else nodo.removeAttribute('aria-current');
	}

	pintarPistas() {
		if (this.listaPistas) {
			this.listaPistas.destruir();
			this.listaPistas = null;
		}
		this.zonaHijos.replaceChildren();
		const seccion = crearElemento(this.documento, 'section', 'ficha-seccion ficha-pistas');
		seccion.appendChild(crearElemento(this.documento, 'h2', 'seccion-h2', this.t('biblioteca.musica.pistas_titulo')));
		if (!this.hijos || !this.hijos.length) {
			seccion.appendChild(crearElemento(this.documento, 'p', 'ficha-vacio', this.t('biblioteca.musica.sin_pistas')));
			this.zonaHijos.appendChild(seccion);
			return;
		}
		const cuerpoLista = crearElemento(this.documento, 'div', 'pistas-cuerpo');
		seccion.appendChild(cuerpoLista);
		this.zonaHijos.appendChild(seccion);
		this.listaPistas = crearListaVirtual({
			vistaEl: this.vistaEl,
			contenedor: cuerpoLista,
			altoFila: FILA_PISTA,
			crearNodo: () => this.crearNodoPista(),
			pintarNodo: (nodo, pista, indice) => this.pintarNodoPista(nodo, pista, indice),
		});
		const indiceResaltada = this.resaltadaId === null
			? -1
			: this.hijos.findIndex((pista) => pista.id === this.resaltadaId);
		this.listaPistas.fijar(this.hijos, { indiceExtra: indiceResaltada });
	}

	pintarHijos() {
		if (!this.base) return;
		if (this.hijos === null) {
			this.pintarPlaceholderHijos();
			this.cargarHijos();
			return;
		}
		if (this.base.kind === 'album') this.pintarPistas();
		else this.pintarAlbumes();
	}

	cargarHijos() {
		if (!this.base || this.cargandoHijos || typeof this.almacen.cargarHijos !== 'function') return;
		this.cargandoHijos = true;
		intentar(() => this.almacen.cargarHijos(this.base.id))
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
		if (!this.base || this.detalle || this.cargandoDetalle || typeof this.almacen.cargarFicha !== 'function') return;
		this.cargandoDetalle = true;
		intentar(() => this.almacen.cargarFicha(this.base.id))
			.then((cargado) => {
				this.cargandoDetalle = false;
				if (this.destruido) return;
				this.detalle = cargado || this.almacen.ficha(this.base.id);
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
			const lib = this.base ? this.base.lib : (this.filaRuta ? this.filaRuta.lib : null);
			if (!cambioAfecta(evento, this.almacen, this.base ? this.base.id : this.id, lib)) return;
			const activo = this.documento.activeElement;
			const focoId = activo && activo.dataset ? activo.dataset.elemento : null;
			const scrollPrevio = this.vistaEl ? this.vistaEl.scrollTop : null;
			this.actualizarBaseTrasCambio();
			this.detalle = this.base ? this.almacen.ficha(this.base.id) : null;
			this.hijos = this.base ? this.almacen.hijos(this.base.id) : [];
			this.pintarCabecera();
			this.pintarDetalle();
			if (this.base) this.pintarHijos();
			else if (this.listaPistas) {
				this.listaPistas.destruir();
				this.listaPistas = null;
			}
			if (focoId) restaurarFocoElemento(this.raiz, focoId);
			if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
			marcarVersionAplicada();
		});
	}

	actualizarBaseTrasCambio() {
		this.filaRuta = this.almacen.elemento(this.id);
		if (this.filaRuta && this.filaRuta.kind === 'track') {
			this.resolverRutaPista();
			return;
		}
		if (this.base) {
			const actualizado = this.almacen.elemento(this.base.id);
			if (actualizado) this.base = actualizado;
			else if (!this.filaRuta) this.base = null;
		}
	}

	alRedimensionar() {
		if (!this.destruido && this.base && this.base.kind === 'artist') this.pintarAlbumes();
	}

	cambiarTamano(valor) {
		const nuevo = Number(valor);
		if (!Number.isFinite(nuevo) || nuevo <= 0) return;
		this.tamano = nuevo;
		if (this.base && this.base.kind === 'artist') this.pintarAlbumes();
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) this.desuscribir();
		if (this.listaPistas) this.listaPistas.destruir();
		if (typeof globalThis.window !== 'undefined' && typeof globalThis.window.removeEventListener === 'function') {
			globalThis.window.removeEventListener('resize', this._alResize);
		}
		this.raiz.remove();
	}
}

export function montarMusica(opciones) {
	return new VistaMusica(opciones).iniciar();
}
