// Ficha de película, episodio o vídeo, y piezas comunes de las fichas.
import {
	cambioAfecta,
	copiarAlPortapapeles,
	crearElemento,
	crearPanelCarga,
	formatearCodec,
	formatearDecimal,
	intentar,
	marcarVersionAplicada,
	notificar,
	pintarLineaMeta,
	restaurarFocoElemento,
} from '/js/vistas/comun.js';
import { crearPortada, elegirAnchoMiniatura, pintarPortada } from '../portada.js';
import { formatoDe } from '/js/formato.js';
import { rutaDuplicado, rutaElemento, rutaSalud } from '../rutas.js';
import { esCheckGrave, nombreCheck, nombreMotivo } from './salud.js';

export { copiarAlPortapapeles, notificar };

const ICONO_COPIA = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="8" y="8" width="11" height="12" rx="1.5" stroke="currentColor" stroke-width="1.8"/><path d="M5 16V5a1 1 0 0 1 1-1h9" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>';

function traductorDe(ctx) {
	if (typeof ctx === 'function') return ctx;
	if (ctx && typeof ctx.t === 'function') return ctx.t;
	return (clave) => clave;
}

export function crearPortadaHeroe(almacen, fila, ancho, alto, dpr = 1, opciones = {}) {
	const caja = crearPortada();
	caja.classList.add('ficha-portada');
	if (opciones.redonda) caja.classList.add('redonda');
	const url = fila && fila.img
		? almacen.miniatura(fila, elegirAnchoMiniatura(ancho, dpr))
		: '';
	pintarPortada(caja, fila || { id: '', title: '', color: '' }, {
		ancho,
		alto,
		redonda: !!opciones.redonda,
		url,
	});
	return caja;
}

export function crearSeccionSinopsis(detalle, documento) {
	if (!detalle || !detalle.summary) return null;
	const seccion = crearElemento(documento, 'section', 'ficha-seccion');
	seccion.appendChild(crearElemento(documento, 'p', 'sinopsis', detalle.summary));
	return seccion;
}

const CLAVES_PAPEL = {
	director: 'biblioteca.ficha.papel.direccion',
	actor: 'biblioteca.ficha.papel.reparto',
	writer: 'biblioteca.ficha.papel.guion',
	producer: 'biblioteca.ficha.papel.produccion',
};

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

export function crearSeccionReparto(detalle, documento, ctx) {
	const t = traductorDe(ctx);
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
			t('biblioteca.ficha.direccion_lista', { nombres: directores.join(', ') }),
		));
	}
	seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', t('biblioteca.ficha.reparto')));
	const rejilla = crearElemento(documento, 'div', 'reparto');
	for (const persona of detalle.people.slice(0, 12)) {
		rejilla.appendChild(crearItemReparto(documento, persona, t));
	}
	seccion.appendChild(rejilla);
	if (detalle.people.length > 12) {
		const boton = crearElemento(documento, 'button', 'accion', t('biblioteca.ficha.ver_los', { n: detalle.people.length }));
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

function crearFilaCampo(documento, etiqueta, valor) {
	const campo = crearElemento(documento, 'div', 'campo');
	campo.appendChild(crearElemento(documento, 'dt', 'campo-etiqueta', etiqueta));
	const dd = crearElemento(documento, 'dd', 'campo-valor');
	if (typeof valor === 'string') dd.textContent = valor;
	else if (valor) dd.appendChild(valor);
	campo.appendChild(dd);
	return campo;
}

function textoCabeceraVersion(datos, formato) {
	return [
		datos.height ? `${datos.height}p` : '',
		formatearCodec(datos.vcodec),
		datos.container ? String(datos.container).toUpperCase() : '',
		datos.bitrateKbps ? `${formatearDecimal(Number(datos.bitrateKbps) / 1000, formato)} Mb/s` : '',
	].filter(Boolean).join(' · ');
}

function crearCampoFichero(documento, datos, opciones) {
	const t = traductorDe(opciones);
	const fichero = crearElemento(documento, 'span', 'campo-fichero');
	fichero.appendChild(crearElemento(documento, 'span', 'ruta-fichero num', datos.path));
	const copiar = crearElemento(documento, 'button', 'btn-icono');
	copiar.type = 'button';
	copiar.setAttribute('aria-label', t('biblioteca.comun.copiar_ruta'));
	copiar.title = t('biblioteca.comun.copiar_ruta');
	copiar.innerHTML = ICONO_COPIA;
	copiar.addEventListener('click', async () => {
		try {
			await copiarAlPortapapeles(datos.path);
			notificar(documento, opciones, t('biblioteca.comun.ruta_copiada'));
		} catch (error) {
			const motivo = error && error.message ? error.message : String(error);
			console.error('No se pudo copiar la ruta:', error);
			notificar(documento, opciones, t('biblioteca.comun.error_copiar_ruta', { motivo }), true);
		}
	});
	fichero.appendChild(copiar);
	return crearFilaCampo(documento, t('biblioteca.campo.fichero'), fichero);
}

function crearPanelVersion(documento, version, opciones) {
	const datos = partesMedia(version);
	const t = traductorDe(opciones);
	const formato = opciones.formato || formatoDe(opciones.ctx);
	const panel = crearElemento(documento, 'div', 'panel ficha-version');
	const cabecera = crearElemento(documento, 'div', 'panel-cab');
	cabecera.appendChild(crearElemento(documento, 'span', 'version-titulo num', textoCabeceraVersion(datos, formato)));
	cabecera.appendChild(crearElemento(
		documento,
		'span',
		'version-tamano num',
		datos.size ? formato.tamano(datos.size) : '',
	));
	panel.appendChild(cabecera);
	const campos = crearElemento(documento, 'dl', 'campos');
	const video = [
		formatearCodec(datos.vcodec),
		datos.height ? `${datos.height}p` : '',
	].filter(Boolean).join(' · ');
	campos.appendChild(crearFilaCampo(documento, t('biblioteca.campo.video'), video || '—'));
	campos.appendChild(crearFilaCampo(documento, t('biblioteca.campo.audio'), datos.audio.length ? datos.audio.join(' · ') : t('biblioteca.campo.sin_audio')));
	campos.appendChild(crearFilaCampo(documento, t('biblioteca.campo.subtitulos'), datos.subtitulos.length ? datos.subtitulos.join(' · ') : t('biblioteca.campo.ninguno')));
	if (datos.path) campos.appendChild(crearCampoFichero(documento, datos, opciones));
	panel.appendChild(campos);
	return panel;
}

export function crearSeccionVersiones(detalle, opciones = {}) {
	const documento = opciones.documento || globalThis.document;
	const t = traductorDe(opciones);
	if (!detalle || !Array.isArray(detalle.media) || !detalle.media.length) return null;
	const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-versiones');
	const titulo = crearElemento(documento, 'h2', 'seccion-h2', t('biblioteca.ficha.versiones'));
	titulo.appendChild(crearElemento(documento, 'span', 'seccion-cuenta num', String(detalle.media.length)));
	seccion.appendChild(titulo);
	for (const version of detalle.media) {
		seccion.appendChild(crearPanelVersion(documento, version, opciones));
	}
	return seccion;
}

export function rutaDeHallazgo(hallazgo) {
	if (!hallazgo) return '/salud';
	if (hallazgo.check === 'duplicado') {
		const grupo = hallazgo.group && hallazgo.group.id ? hallazgo.group.id : '';
		if (grupo) return rutaDuplicado(grupo);
		return '/salud/duplicado';
	}
	const check = hallazgo.check || '';
	const opciones = hallazgo.item ? { foco: hallazgo.item } : {};
	return rutaSalud(check, opciones);
}

export function crearSeccionProblemas(documento, hallazgos, ctx) {
	const t = traductorDe(ctx);
	const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-problemas');
	seccion.id = 'problemas';
	const titulo = crearElemento(documento, 'h2', 'seccion-h2', t('biblioteca.ficha.problemas'));
	titulo.appendChild(crearElemento(documento, 'span', 'seccion-cuenta num', String(hallazgos.length)));
	seccion.appendChild(titulo);
	const panel = crearElemento(documento, 'div', 'panel ficha-problemas-panel');
	if (hallazgos.some((hallazgo) => esCheckGrave(hallazgo.check))) {
		panel.classList.add('grave');
	}
	for (const hallazgo of hallazgos) {
		const enlace = documento.createElement('a');
		enlace.className = 'fila-problema';
		enlace.href = rutaDeHallazgo(hallazgo);
		enlace.setAttribute('href', enlace.href);
		const nombre = crearElemento(documento, 'span', 'problema-nombre', nombreCheck(hallazgo.check, t));
		const motivo = crearElemento(documento, 'span', 'etiqueta-motivo', nombreMotivo(hallazgo.reason, t));
		const detalle = crearElemento(documento, 'span', 'problema-detalle', hallazgo.detail || '');
		const accion = crearElemento(
			documento,
			'span',
			'problema-accion',
			hallazgo.check === 'duplicado' ? t('biblioteca.ficha.comparar_copias') : t('biblioteca.ficha.ver_lista'),
		);
		enlace.append(nombre, motivo, detalle, accion);
		panel.appendChild(enlace);
	}
	seccion.appendChild(panel);
	return seccion;
}

function fechaEmision(texto, formato) {
	if (!texto) return '';
	const partes = String(texto).match(/^(\d{4})-(\d{2})-(\d{2})/);
	if (!partes) return String(texto);
	const fecha = new Date(Date.UTC(Number(partes[1]), Number(partes[2]) - 1, Number(partes[3])));
	return formato.fecha(fecha);
}

function crearHeroeFicha(documento, almacen, fila, opciones = {}) {
	const { esEpisodio = false, dpr = 1 } = opciones;
	const heroe = crearElemento(documento, 'header', 'ficha-heroe');
	const ancho = esEpisodio ? 320 : 176;
	const alto = esEpisodio ? 180 : 264;
	const portada = crearPortadaHeroe(almacen, fila, ancho, alto, dpr);
	if (esEpisodio) portada.classList.add('episodio');
	heroe.appendChild(portada);
	const texto = crearElemento(documento, 'div', 'ficha-texto');
	const rotulo = crearElemento(documento, 'div', 'ficha-rotulo rotulo');
	const titulo = crearElemento(documento, 'h1', 'ficha-titulo');
	const meta = crearElemento(documento, 'div', 'ficha-meta');
	const tecnica = crearElemento(documento, 'div', 'ficha-tecnica num');
	const aviso = crearElemento(documento, 'p', 'ficha-aviso');
	aviso.hidden = true;
	const etiquetas = crearElemento(documento, 'div', 'ficha-etiquetas');
	const enlaceEtiqueta = crearElemento(documento, 'a', 'etiqueta-candidata');
	enlaceEtiqueta.href = '#ficha-compresion';
	enlaceEtiqueta.hidden = true;
	const enlaceProblemas = crearElemento(documento, 'a', 'etiqueta-problemas');
	enlaceProblemas.href = '#problemas';
	enlaceProblemas.hidden = true;
	etiquetas.append(enlaceEtiqueta, enlaceProblemas);
	const acciones = crearElemento(documento, 'div', 'ficha-acciones');
	texto.append(rotulo, titulo, aviso, meta, tecnica, etiquetas, acciones);
	heroe.appendChild(texto);
	return {
		heroe, portada, rotulo, titulo, meta, tecnica, aviso, enlaceEtiqueta, enlaceProblemas,
		acciones, ancho, alto,
	};
}

function valoracionMeta(documento, rating, formato) {
	if (rating === null || rating === undefined) return null;
	const valoracion = crearElemento(documento, 'span', 'meta-rating num');
	valoracion.appendChild(crearElemento(documento, 'span', 'estrella', '★'));
	valoracion.appendChild(crearElemento(documento, 'span', '', formatearDecimal(rating, formato)));
	return valoracion;
}

function pintarMetaPelicula(documento, fila, detalle, formato) {
	const partes = [];
	if (fila.year !== null && fila.year !== undefined) partes.push(String(fila.year));
	if (fila.dur) partes.push(formato.duracion(fila.dur));
	if (detalle && detalle.content_rating) {
		partes.push(crearElemento(documento, 'span', 'clasificacion', detalle.content_rating));
	}
	if (detalle) {
		const valoracion = valoracionMeta(documento, detalle.rating, formato);
		if (valoracion) partes.push(valoracion);
		if (Array.isArray(detalle.genres) && detalle.genres.length) partes.push(detalle.genres.join(', '));
	}
	return partes;
}

function enlaceFicha(documento, texto, href) {
	const a = crearElemento(documento, 'a', 'ficha-enlace', texto);
	a.href = href;
	return a;
}

function pintarMetaEpisodio(documento, fila, detalle, padre, abuelo, formato, t) {
	const partes = [];
	if (abuelo) partes.push(enlaceFicha(documento, abuelo.title, rutaElemento(abuelo.id)));
	if (padre) {
		const nombre = padre.title || t('biblioteca.ficha.temporada_n', { n: padre.index ?? '' });
		partes.push(enlaceFicha(documento, nombre, rutaElemento(padre.id)));
	}
	if (detalle && detalle.release) partes.push(fechaEmision(detalle.release, formato));
	if (fila.dur) partes.push(formato.duracion(fila.dur));
	if (detalle && detalle.content_rating) {
		partes.push(crearElemento(documento, 'span', 'clasificacion', detalle.content_rating));
	}
	if (detalle) {
		const valoracion = valoracionMeta(documento, detalle.rating, formato);
		if (valoracion) partes.push(valoracion);
		if (Array.isArray(detalle.genres) && detalle.genres.length) partes.push(detalle.genres.join(', '));
	}
	return partes;
}

class VistaFicha {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta;
		this.id = opciones.ruta.id;
		this.vistaEl = opciones.vistaEl;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.api = opciones.api;
		this.navegar = typeof opciones.navegar === 'function' ? opciones.navegar : () => {};
		this.dpr = opciones.dpr || 1;
		this.tostar = opciones.tostar;
		this.documento = globalThis.document;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.huecos = this.ctx && this.ctx.huecos ? this.ctx.huecos : null;
		this.destruido = false;
		this.base = this.almacen.elemento(this.id);
		this.detalle = this.almacen.ficha(this.id);
		this.desuscribirCambio = null;
		this.panelesCarga = [];
		this.seccionSinopsis = null;
		this.seccionVersiones = null;
		this.seccionProblemas = null;
		this.placeholderProblemas = null;
		this.cargandoSalud = false;
		this.crearEstructura();
	}

	crearEstructura() {
		const documento = this.documento;
		this.raiz = crearElemento(documento, 'div', 'ficha');
		const heroe = crearHeroeFicha(
			documento,
			this.almacen,
			this.base || { id: this.id, title: '', color: '' },
			{ dpr: this.dpr, esEpisodio: this.base && this.base.kind === 'episode' },
		);
		this.heroe = heroe;
		this.raiz.appendChild(heroe.heroe);
		this.contenidoDetalle = crearElemento(documento, 'div', 'ficha-cuerpo');
		this.raiz.appendChild(this.contenidoDetalle);
		this.zonaSinopsis = crearElemento(documento, 'div', 'ficha-zona-sinopsis');
		this.huecoSecciones = crearElemento(documento, 'div', 'ficha-hueco-secciones');
		this.zonaVersiones = crearElemento(documento, 'div', 'ficha-zona-versiones');
		this.zonaProblemas = crearElemento(documento, 'div', 'ficha-zona-problemas');
		this.contenidoDetalle.append(
			this.zonaSinopsis,
			this.huecoSecciones,
			this.zonaVersiones,
			this.zonaProblemas,
		);
		this.seccionSinopsis = null;
		this.seccionVersiones = null;
		this.seccionProblemas = null;
		this.placeholderProblemas = null;
	}

	iniciar() {
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
		if (this.base) {
			this.pintarCabecera();
		} else {
			this.mostrarAvisoAusente();
			this.pintarHuecosAcciones();
		}
		if (this.detalle) {
			this.pintarDetalle();
		} else if (this.base) {
			this.cargarDetalle();
			this.pintarHuecosSecciones();
		}
		this.actualizarProblemas();
		this.suscribir();
		return this;
	}

	mostrarAvisoAusente() {
		this.heroe.titulo.textContent = '';
		this.heroe.rotulo.textContent = '';
		this.heroe.aviso.hidden = false;
		this.heroe.aviso.textContent = this.t('biblioteca.comun.ausente_titulo');
		if (this.heroe.acciones) this.heroe.acciones.replaceChildren();
	}

	nombreBiblioteca() {
		if (!this.base || typeof this.almacen.bibliotecas !== 'function') return '';
		const biblioteca = this.almacen.bibliotecas().find((b) => b.id === this.base.lib);
		return biblioteca ? biblioteca.nombre : '';
	}

	crearPadres() {
		if (!this.base || this.base.kind !== 'episode') return { padre: null, abuelo: null };
		const padre = this.almacen.elemento(this.base.parent);
		const abuelo = padre ? this.almacen.elemento(padre.parent) : null;
		return { padre, abuelo };
	}

	rotuloDeEpisodio() {
		const { padre } = this.crearPadres();
		const temporada = padre && padre.index !== null && padre.index !== undefined
			? this.t('biblioteca.ficha.codigo_temporada', { n: padre.index })
			: '';
		const numero = this.base.index !== null && this.base.index !== undefined
			? this.t('biblioteca.ficha.codigo_episodio', { n: String(this.base.index).padStart(2, '0') })
			: '';
		return [this.t('biblioteca.ficha.episodio_rotulo'), temporada, numero].filter(Boolean).join(' · ');
	}

	pintarCabecera() {
		if (!this.base) {
			this.mostrarAvisoAusente();
			return;
		}
		this.heroe.aviso.hidden = true;
		this.heroe.aviso.textContent = '';
		this.heroe.titulo.textContent = this.base.title || '';
		this.heroe.titulo.classList.toggle('largo', Array.from(this.base.title || '').length > 28);
		this.pintarRotuloYMeta();
		this.pintarTecnica();
		this.pintarPortada();
		this.fijarMigas();
		this.actualizarEtiquetaProblemas();
		this.pintarHuecosAcciones();
	}

	datosHueco() {
		return {
			almacen: this.almacen,
			ruta: this.ruta,
			id: this.id,
			base: this.base,
			detalle: this.detalle,
			documento: this.documento,
			vistaEl: this.vistaEl,
			navegar: this.navegar,
			tostar: this.tostar,
			api: this.api,
			etiquetaCandidata: this.heroe.enlaceEtiqueta,
			contenedorAcciones: this.heroe.acciones,
		};
	}

	pintarHuecosAcciones() {
		const acciones = this.heroe && this.heroe.acciones;
		if (!acciones) return;
		if (this.huecos) this.huecos.pintar('ficha.acciones', acciones, this.datosHueco());
		else acciones.replaceChildren();
	}

	pintarHuecosSecciones() {
		if (!this.huecoSecciones) return;
		if (this.huecos) this.huecos.pintar('ficha.secciones', this.huecoSecciones, this.datosHueco());
		else this.huecoSecciones.replaceChildren();
	}

	pintarRotuloYMeta() {
		if (this.base.kind === 'episode') {
			this.heroe.rotulo.textContent = this.rotuloDeEpisodio();
			const { padre, abuelo } = this.crearPadres();
			pintarLineaMeta(
				this.heroe.meta,
				pintarMetaEpisodio(this.documento, this.base, this.detalle, padre, abuelo, this.formato, this.t),
				this.documento,
			);
			return;
		}
		this.heroe.rotulo.textContent = this.base.kind === 'video'
			? this.t('biblioteca.ficha.tipo_video')
			: this.t('biblioteca.ficha.tipo_pelicula');
		pintarLineaMeta(
			this.heroe.meta,
			pintarMetaPelicula(this.documento, this.base, this.detalle, this.formato),
			this.documento,
		);
	}

	pintarTecnica() {
		const media = this.detalle && Array.isArray(this.detalle.media) ? this.detalle.media.length : null;
		this.heroe.tecnica.textContent = [
			this.base.height ? `${this.base.height}p` : '',
			formatearCodec(this.base.vcodec),
			this.base.size ? this.formato.tamano(this.base.size) : '',
			media !== null ? this.t('biblioteca.ficha.n_versiones', { n: media }) : '',
		].filter(Boolean).join(' · ');
	}

	pintarPortada() {
		const url = this.base.img
			? this.almacen.miniatura(this.base, elegirAnchoMiniatura(this.heroe.ancho, this.dpr))
			: '';
		pintarPortada(this.heroe.portada, this.base, {
			ancho: this.heroe.ancho,
			alto: this.heroe.alto,
			redonda: false,
			url,
		});
	}

	fijarMigas() {
		if (!this.armazon || !this.base) return;
		this.armazon.fijarMigas([
			{ texto: this.nombreBiblioteca(), href: `/biblioteca/${this.base.lib}` },
			{ texto: this.base.title || '' },
		]);
	}

	pintarDetalle() {
		if (this.seccionSinopsis) {
			this.seccionSinopsis.remove();
			this.seccionSinopsis = null;
		}
		if (this.seccionVersiones) {
			this.seccionVersiones.remove();
			this.seccionVersiones = null;
		}
		this.seccionSinopsis = crearSeccionSinopsis(this.detalle, this.documento);
		this.seccionVersiones = crearSeccionVersiones(this.detalle, {
			documento: this.documento,
			tostar: this.tostar,
			formato: this.formato,
			t: this.t,
			ctx: this.ctx,
		});
		if (this.zonaSinopsis) {
			this.zonaSinopsis.replaceChildren();
			if (this.seccionSinopsis) this.zonaSinopsis.appendChild(this.seccionSinopsis);
		}
		if (this.zonaVersiones) {
			this.zonaVersiones.replaceChildren();
			if (this.seccionVersiones) this.zonaVersiones.appendChild(this.seccionVersiones);
		}
		this.pintarHuecosAcciones();
		this.pintarHuecosSecciones();
		this.actualizarProblemas();
	}

	hallazgosProblemas() {
		if (!this.almacen || typeof this.almacen.hallazgosDe !== 'function') return [];
		const valor = this.almacen.hallazgosDe(this.id);
		if (valor === null) return null;
		return Array.isArray(valor) ? valor : [];
	}

	pedirSaludSiHaceFalta() {
		if (this.cargandoSalud || !this.almacen || typeof this.almacen.cargarSalud !== 'function') return;
		if (typeof this.almacen.hallazgosDe !== 'function') return;
		if (this.almacen.hallazgosDe(this.id) !== null) return;
		this.cargandoSalud = true;
		intentar(() => this.almacen.cargarSalud())
			.then(() => {
				this.cargandoSalud = false;
				if (!this.destruido) this.actualizarProblemas();
			})
			.catch((error) => {
				this.cargandoSalud = false;
				if (this.destruido) return;
				console.error('No se pudieron cargar los hallazgos de salud de la ficha:', error);
			});
	}

	actualizarEtiquetaProblemas() {
		const enlace = this.heroe && this.heroe.enlaceProblemas;
		if (!enlace) return;
		const hallazgos = this.hallazgosProblemas();
		if (!hallazgos || !hallazgos.length) {
			enlace.hidden = true;
			enlace.textContent = '';
			enlace.classList.remove('grave');
			return;
		}
		const n = hallazgos.length;
		enlace.hidden = false;
		enlace.textContent = this.t('biblioteca.ficha.n_problemas', { n });
		enlace.classList.toggle('grave', hallazgos.some((hallazgo) => esCheckGrave(hallazgo.check)));
		enlace.href = '#problemas';
		enlace.setAttribute('href', '#problemas');
	}

	actualizarProblemas() {
		if (this.destruido) return;
		this.actualizarEtiquetaProblemas();
		const hallazgos = this.hallazgosProblemas();
		if (hallazgos === null) this.pedirSaludSiHaceFalta();
		if (!this.zonaProblemas) return;
		const scroll = this.vistaEl ? this.vistaEl.scrollTop : null;
		if (hallazgos === null) {
			if (this.seccionProblemas) {
				this.seccionProblemas.remove();
				this.seccionProblemas = null;
			}
			if (!this.placeholderProblemas) {
				const hueco = crearPanelCarga(this.documento, 120);
				hueco.classList.add('ficha-problemas-carga');
				this.zonaProblemas.appendChild(hueco);
				this.placeholderProblemas = hueco;
			}
		} else if (!hallazgos.length) {
			if (this.placeholderProblemas) {
				this.placeholderProblemas.remove();
				this.placeholderProblemas = null;
			}
			if (this.seccionProblemas) {
				this.seccionProblemas.remove();
				this.seccionProblemas = null;
			}
		} else {
			if (this.placeholderProblemas) {
				this.placeholderProblemas.remove();
				this.placeholderProblemas = null;
			}
			if (this.seccionProblemas) this.seccionProblemas.remove();
			const seccion = crearSeccionProblemas(this.documento, hallazgos, this.t);
			this.zonaProblemas.appendChild(seccion);
			this.seccionProblemas = seccion;
		}
		if (this.vistaEl && Number.isFinite(scroll)) this.vistaEl.scrollTop = scroll;
	}

	pintarPanelesCarga() {
		for (let i = 0; i < 3; i++) {
			const panel = crearPanelCarga(this.documento, 120);
			this.panelesCarga.push(panel);
			this.zonaVersiones.appendChild(panel);
		}
	}

	quitarPanelesCarga() {
		if (!this.panelesCarga.length) return;
		const scrollPrevio = this.vistaEl ? this.vistaEl.scrollTop : null;
		for (const panel of this.panelesCarga) panel.remove();
		this.panelesCarga.length = 0;
		if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
	}

	refrescarTodo() {
		if (this.destruido) return;
		this.base = this.almacen.elemento(this.id);
		this.detalle = this.almacen.ficha(this.id);
		this.pintarCabecera();
		if (this.detalle) {
			this.quitarPanelesCarga();
			this.pintarDetalle();
		} else {
			if (!this.panelesCarga.length) this.pintarPanelesCarga();
			if (this.base) this.pintarHuecosSecciones();
		}
		this.fijarMigas();
	}

	cargarDetalle() {
		if (this.detalle) {
			this.pintarDetalle();
			return;
		}
		this.pintarPanelesCarga();
		intentar(() => this.almacen.cargarFicha(this.id))
			.then((cargado) => {
				if (this.destruido) return;
				this.detalle = cargado || this.almacen.ficha(this.id);
				if (!this.detalle) return;
				this.quitarPanelesCarga();
				this.pintarCabecera();
				this.pintarDetalle();
			})
			.catch((error) => {
				if (this.destruido) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudo cargar la ficha:', error);
				this.quitarPanelesCarga();
				this.zonaSinopsis.replaceChildren(
					crearElemento(this.documento, 'p', 'error-accion', this.t('biblioteca.comun.error_ficha', { motivo })),
				);
			});
	}

	suscribir() {
		this.desuscribirCambio = this.almacen.alCambiar((evento) => {
			if (this.destruido) return;
			const lib = this.base ? this.base.lib : null;
			const afectaFicha = cambioAfecta(evento, this.almacen, this.id, lib);
			const afectaSalud = !!(evento && evento.salud);
			if (!afectaFicha && !afectaSalud) return;
			const activo = this.documento.activeElement;
			const focoId = activo && activo.dataset ? activo.dataset.elemento : null;
			const scrollPrevio = this.vistaEl ? this.vistaEl.scrollTop : null;
			if (afectaFicha) this.refrescarTodo();
			else if (afectaSalud) this.actualizarProblemas();
			if (focoId) restaurarFocoElemento(this.raiz, focoId);
			if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
			marcarVersionAplicada();
		});
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribirCambio) {
			this.desuscribirCambio();
			this.desuscribirCambio = null;
		}
		if (this.huecos && typeof this.huecos.limpiar === 'function') {
			this.huecos.limpiar(this.heroe && this.heroe.acciones);
			this.huecos.limpiar(this.huecoSecciones);
		}
		this.raiz.remove();
	}
}

export function montarFicha(opciones) {
	return new VistaFicha(opciones).iniciar();
}
