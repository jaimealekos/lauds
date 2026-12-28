// Ficha gris de un título que no está en la biblioteca.
import { intentar, pintarLineaMeta } from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { iniciales, rutaElemento } from '/biblioteca/js/publico.js';
import {
	agruparCreditosPorOficio,
	crearCeldaRepartoEnlazada,
	formatearNota,
	nombreGenero,
	papelVisible,
	rotuloTipo,
} from './cine.js';

const ICONO_NUBE = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 3l18 18M7 17h9a4 4 0 0 0 2.5-7.1A5.5 5.5 0 0 0 9 7.5M6.5 9.5A4 4 0 0 0 7 17" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const ICONO_VACIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';
const ICONO_SPINNER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>';
const MAX_REPARTO_DESTACADO = 12;

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function crearVacio(documento, opciones) {
	const vacio = crearElemento(documento, 'div', 'vacio titulo-vacio');
	vacio.setAttribute('role', 'alert');
	const icono = crearElemento(documento, 'div', 'vacio-icono');
	if (opciones.peligro) icono.classList.add('titulo-vacio-icono');
	icono.innerHTML = opciones.peligro ? ICONO_NUBE : ICONO_VACIO;
	vacio.appendChild(icono);
	vacio.appendChild(crearElemento(documento, 'div', 'vacio-titulo', opciones.titulo));
	if (opciones.boton) vacio.appendChild(opciones.boton);
	return vacio;
}

class VistaTitulo {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta || {};
		this.id = this.ruta.id || '';
		this.vistaEl = opciones.vistaEl;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.navegar = typeof opciones.navegar === 'function' ? opciones.navegar : () => {};
		this.documento = globalThis.document;
		this.destruido = false;
		this.redirigido = false;
		this.tituloConocido = null;
		this.repartoExpandido = false;
		this.ficha = null;
		this.cargando = false;
		this.error = null;
		this.errorTipo = null;
		this.peticion = 0;
		this.desuscribir = null;
		this.nombreTitulo = this.id;
		this.raiz = crearElemento(this.documento, 'div', 'titulo-ficha');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		const ids = this.idsEnBiblioteca();
		if (ids.length) {
			this.redirigido = true;
			if (this.raiz.parentNode) this.raiz.remove();
			this.navegar(rutaElemento(ids[0]), { reemplazar: true });
			return this;
		}
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('vigilia.titulo.migas') }, { texto: this.id }]);
			this.armazon.fijarControles(null);
		}
		if (this.almacen && typeof this.almacen.alCambiar === 'function') {
			this.desuscribir = this.almacen.alCambiar((evento) => {
				if (this.destruido || this.redirigido || !evento) return;
				const idsAhora = this.idsEnBiblioteca();
				if (idsAhora.length) {
					this.redirigido = true;
					this.navegar(rutaElemento(idsAhora[0]), { reemplazar: true });
					return;
				}
				if (evento.cine) {
					this.tituloConocido = this.leerConocido();
					this.pintar();
				}
			});
		}
		this.tituloConocido = this.leerConocido();
		this.iniciarCarga();
		return this;
	}

	idsEnBiblioteca() {
		if (!this.almacen || typeof this.almacen.elementosPorImdb !== 'function') return [];
		try {
			const ids = this.almacen.elementosPorImdb(this.id);
			return ids && ids.length ? ids : [];
		} catch (error) {
			console.error('No se pudo consultar el id de IMDb en la biblioteca:', error);
			return [];
		}
	}

	leerConocido() {
		if (!this.almacen || typeof this.almacen.tituloConocido !== 'function') return null;
		try {
			return this.almacen.tituloConocido(this.id) || null;
		} catch (error) {
			console.error('No se pudo leer el título conocido:', error);
			return null;
		}
	}

	iniciarCarga() {
		if (this.destruido) return;
		const gen = ++this.peticion;
		this.cargando = true;
		this.error = null;
		this.errorTipo = null;
		this.ficha = null;
		this.pintar();
		if (!this.almacen || typeof this.almacen.fichaTitulo !== 'function') {
			this.cargando = false;
			this.pintar();
			return;
		}
		intentar(() => this.almacen.fichaTitulo(this.id))
			.then((ficha) => {
				if (this.destruido || gen !== this.peticion) return;
				this.cargando = false;
				this.ficha = ficha || null;
				const actual = this.leerConocido();
				if (actual) this.tituloConocido = actual;
				this.pintar();
			})
			.catch((error) => {
				if (this.destruido || gen !== this.peticion) return;
				this.cargando = false;
				this.error = mensajeDe(error);
				this.errorTipo = error && error.tipo === 'no-existe' ? 'no-existe' : 'red';
				console.error('No se pudo cargar la ficha del título:', error);
				this.pintar();
			});
	}

	reintentar() {
		if (this.destruido || this.cargando) return;
		this.iniciarCarga();
	}

	datosHeroe() {
		const fuente = this.ficha && this.ficha.title
			? this.ficha.title
			: this.tituloConocido;
		if (!fuente) return null;
		return {
			type: fuente.type || '',
			name: fuente.name || '',
			original: fuente.original || '',
			year: Number(fuente.year) > 0 ? Number(fuente.year) : 0,
			runtime: Number(fuente.runtime) > 0 ? Number(fuente.runtime) : 0,
			genres: Array.isArray(fuente.genres) ? fuente.genres : [],
			rating: Number(fuente.rating) > 0 ? Number(fuente.rating) : 0,
			votes: Number(fuente.votes) > 0 ? Number(fuente.votes) : 0,
		};
	}

	crearBotonReintentar() {
		const documento = this.documento;
		const boton = crearElemento(documento, 'button', 'btn', this.t('vigilia.comun.reintentar'));
		boton.type = 'button';
		boton.addEventListener('click', () => {
			if (this.cargando) return;
			boton.disabled = true;
			const spinner = crearElemento(documento, 'span', 'btn-spinner');
			spinner.innerHTML = ICONO_SPINNER;
			const texto = crearElemento(documento, 'span', '', this.t('vigilia.comun.reintentando'));
			boton.replaceChildren(spinner, texto);
			boton.style.minWidth = `${Math.max(110, Number(boton.offsetWidth) || 0)}px`;
			this.reintentar();
		});
		return boton;
	}

	pintar() {
		if (this.destruido || this.redirigido) return;
		const scrollPrevio = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop)
			? this.vistaEl.scrollTop
			: null;
		const documento = this.documento;
		const heroe = this.datosHeroe();
		this.nombreTitulo = heroe && heroe.name ? heroe.name : this.id;
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('vigilia.titulo.migas') }, { texto: this.nombreTitulo }]);
		}
		const fragmento = documento.createDocumentFragment();
		if (this.error) {
			if (this.errorTipo === 'no-existe') {
				if (heroe) fragmento.appendChild(this.crearHeroe(heroe));
				fragmento.appendChild(crearVacio(documento, { titulo: this.t('vigilia.titulo.error_imdb') }));
			} else if (!heroe) {
				fragmento.appendChild(crearVacio(documento, {
					titulo: this.t('vigilia.titulo.error_sin_conexion'),
					peligro: true,
					boton: this.crearBotonReintentar(),
				}));
			} else {
				fragmento.appendChild(this.crearHeroe(heroe));
				fragmento.appendChild(this.crearErrorReparto());
			}
		} else {
			fragmento.appendChild(heroe ? this.crearHeroe(heroe) : this.crearHeroeCarga());
			if (this.cargando || !this.ficha) {
				fragmento.appendChild(this.crearRepartoCarga());
			} else {
				fragmento.appendChild(this.crearReparto(this.ficha.credits));
			}
		}
		this.raiz.replaceChildren(fragmento);
		if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
	}

	crearHeroe(heroe) {
		const documento = this.documento;
		const cabecera = crearElemento(documento, 'header', 'ficha-heroe titulo-heroe');
		const placa = crearElemento(documento, 'div', 'ficha-portada titulo-placa-gris');
		placa.setAttribute('aria-hidden', 'true');
		placa.appendChild(crearElemento(documento, 'span', 'titulo-placa-iniciales', iniciales(heroe.name, this.formato.idioma)));
		cabecera.appendChild(placa);
		const texto = crearElemento(documento, 'div', 'ficha-texto');
		texto.appendChild(crearElemento(documento, 'div', 'ficha-rotulo rotulo', rotuloTipo(heroe.type, this.ctx)));
		const titulo = crearElemento(documento, 'h1', 'ficha-titulo', heroe.name || '');
		if (Array.from(String(heroe.name || '')).length > 28) titulo.classList.add('largo');
		titulo.title = heroe.name || '';
		texto.appendChild(titulo);
		if (heroe.original && heroe.original !== heroe.name) {
			const original = crearElemento(
				documento,
				'div',
				'titulo-original',
				this.t('vigilia.titulo.original', { original: heroe.original }),
			);
			original.title = heroe.original;
			texto.appendChild(original);
		}
		const meta = crearElemento(documento, 'div', 'ficha-meta');
		const partes = [];
		if (heroe.year > 0) partes.push(String(heroe.year));
		if (heroe.runtime > 0) partes.push(this.formato.duracion(heroe.runtime * 60000));
		if (heroe.genres.length) partes.push(heroe.genres.map((genero) => nombreGenero(genero, this.ctx)).join(', '));
		if (heroe.rating > 0) {
			const valoracion = crearElemento(documento, 'span', 'meta-rating num');
			const estrella = crearElemento(documento, 'span', 'estrella', '★');
			estrella.setAttribute('aria-hidden', 'true');
			valoracion.append(estrella, crearElemento(documento, 'span', '', formatearNota(heroe.rating, this.formato)));
			partes.push(valoracion);
		}
		if (heroe.votes > 0) {
			partes.push(crearElemento(
				documento,
				'span',
				'titulo-votos num',
				this.t('vigilia.titulo.votos', { n: heroe.votes, cantidad: this.formato.cifra(heroe.votes) }),
			));
		}
		pintarLineaMeta(meta, partes, documento);
		texto.appendChild(meta);
		const etiquetas = crearElemento(documento, 'div', 'ficha-etiquetas');
		const noEsta = crearElemento(documento, 'span', 'etiqueta-no-biblioteca');
		const circulo = crearElemento(documento, 'span', 'etiqueta-no-biblioteca-marca');
		circulo.setAttribute('aria-hidden', 'true');
		noEsta.append(circulo, crearElemento(documento, 'span', '', this.t('vigilia.titulo.no_en_biblioteca')));
		const imdb = crearElemento(documento, 'a', 'accion', 'IMDb ↗');
		imdb.href = `https://www.imdb.com/title/${encodeURIComponent(this.id)}/`;
		imdb.setAttribute('href', imdb.href);
		imdb.target = '_blank';
		imdb.rel = 'noopener';
		imdb.setAttribute('aria-label', this.t('vigilia.titulo.imdb_aria'));
		etiquetas.append(noEsta, imdb);
		texto.appendChild(etiquetas);
		cabecera.appendChild(texto);
		return cabecera;
	}

	crearHeroeCarga() {
		const documento = this.documento;
		const cabecera = crearElemento(documento, 'header', 'ficha-heroe titulo-heroe');
		cabecera.setAttribute('aria-hidden', 'true');
		const placa = crearElemento(documento, 'div', 'ficha-portada titulo-placa-gris titulo-placa-carga');
		cabecera.appendChild(placa);
		const texto = crearElemento(documento, 'div', 'ficha-texto');
		const rotulo = crearElemento(documento, 'div', 'titulo-barra titulo-barra-rotulo');
		rotulo.style.width = '80px';
		rotulo.style.height = '14px';
		const titulo = crearElemento(documento, 'div', 'titulo-barra titulo-barra-titulo');
		titulo.style.width = '360px';
		titulo.style.height = '44px';
		const meta = crearElemento(documento, 'div', 'titulo-barra titulo-barra-meta');
		meta.style.width = '240px';
		meta.style.height = '18px';
		texto.append(rotulo, titulo, meta);
		cabecera.appendChild(texto);
		return cabecera;
	}

	crearRepartoCarga() {
		const documento = this.documento;
		const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto-titulo');
		seccion.setAttribute('aria-busy', 'true');
		seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.titulo.reparto_y_equipo')));
		const panel = crearElemento(documento, 'div', 'reparto-carga');
		panel.style.height = '134px';
		panel.setAttribute('aria-hidden', 'true');
		seccion.appendChild(panel);
		return seccion;
	}

	crearErrorReparto() {
		const documento = this.documento;
		const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto-titulo');
		seccion.setAttribute('role', 'alert');
		seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.titulo.reparto_y_equipo')));
		seccion.appendChild(crearElemento(
			documento,
			'p',
			'error-accion',
			this.t('vigilia.titulo.error_reparto'),
		));
		seccion.appendChild(this.crearBotonReintentar());
		return seccion;
	}

	crearReparto(creditos) {
		const documento = this.documento;
		const seccion = crearElemento(documento, 'section', 'ficha-seccion ficha-reparto-titulo');
		seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t('vigilia.titulo.reparto_y_equipo')));
		const lista = crearElemento(documento, 'div', 'titulo-oficios');
		const grupos = agruparCreditosPorOficio(creditos || [], this.ctx);
		for (const grupo of grupos) {
			const bloque = crearElemento(documento, 'div', 'titulo-oficio');
			bloque.dataset.oficio = grupo.rol;
			bloque.appendChild(crearElemento(documento, 'div', 'rotulo', grupo.nombre));
			const rejilla = crearElemento(documento, 'div', 'reparto');
			const ordenadas = grupo.creditos.slice().sort((a, b) => (
				(Number(a.order) || 0) - (Number(b.order) || 0)
			));
			const esInterpretacion = grupo.rol === 'actor';
			const plegado = esInterpretacion && !this.repartoExpandido;
			const visibles = plegado
				? ordenadas.slice(0, MAX_REPARTO_DESTACADO)
				: ordenadas;
			const celda = (credito) => {
				const person = credito.person && typeof credito.person === 'object'
					? credito.person
					: { id: credito.person, name: credito.person };
				const id = person.id || '';
				if (!id) return null;
				return crearCeldaRepartoEnlazada(
					documento,
					id,
					person.name || id,
					papelVisible(credito),
					{ photo: person.photo || '' },
				);
			};
			for (const credito of visibles) {
				const nodo = celda(credito);
				if (nodo) rejilla.appendChild(nodo);
			}
			bloque.appendChild(rejilla);
			if (plegado && ordenadas.length > MAX_REPARTO_DESTACADO) {
				const boton = crearElemento(
					documento,
					'button',
					'accion',
					this.t('vigilia.comun.ver_los', { n: ordenadas.length }),
				);
				boton.type = 'button';
				boton.addEventListener('click', () => {
					this.repartoExpandido = true;
					for (const credito of ordenadas.slice(MAX_REPARTO_DESTACADO)) {
						const nodo = celda(credito);
						if (nodo) rejilla.appendChild(nodo);
					}
					boton.remove();
				});
				bloque.appendChild(boton);
			}
			lista.appendChild(bloque);
		}
		seccion.appendChild(lista);
		return seccion;
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) this.desuscribir();
		this.raiz.remove();
	}
}

export function montarTitulo(opciones) {
	return new VistaTitulo(opciones).iniciar();
}
