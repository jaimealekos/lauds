// Vista de resultados de búsqueda, pintada en cada cambio del texto.
import { formatoDe } from '/js/formato.js';
import { crearPortada, crearRetrato, elegirAnchoMiniatura, pintarPortada } from '../portada.js';
import { rutaElemento } from '../rutas.js';
import { codificarId } from '/js/rutas.js';
import { normalizar } from '../datos/normalizar.js';
import { crearListaVirtual, marcarVersionAplicada, aniosPersona, textoOficios, textoOficiosAria } from '/js/vistas/comun.js';

function rutaPersona(id) {
	return `/persona/${codificarId(id)}`;
}

const ORDEN_GRUPOS = [
	{ tipo: 'movie', clave: 'biblioteca.busqueda.grupo.peliculas' },
	{ tipo: 'show', clave: 'biblioteca.busqueda.grupo.series' },
	{ tipo: 'episode', clave: 'biblioteca.busqueda.grupo.episodios' },
	{ tipo: 'artist', clave: 'biblioteca.busqueda.grupo.artistas' },
	{ tipo: 'album', clave: 'biblioteca.busqueda.grupo.albumes' },
	{ tipo: 'track', clave: 'biblioteca.busqueda.grupo.pistas' },
	{ tipo: 'video', clave: 'biblioteca.busqueda.grupo.videos' },
];

const CONTEXTO_TIPO = {
	movie: 'biblioteca.busqueda.tipo.pelicula',
	show: 'biblioteca.busqueda.tipo.serie',
	episode: 'biblioteca.busqueda.tipo.episodio',
	artist: 'biblioteca.busqueda.tipo.artista',
	album: 'biblioteca.busqueda.tipo.album',
	track: 'biblioteca.busqueda.tipo.pista',
	video: 'biblioteca.busqueda.tipo.video',
};

const FILA_RESULTADO = 48;
const MAX_SIN_EXPANDIR = 8;
const ALTO_LISTA_EXPANDIDA = 480;
const ICONO_VACIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';
const ICONO_VISTO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';

function medidasMiniatura(tipo) {
	if (tipo === 'episode' || tipo === 'video') return { ancho: 64, alto: 36, redonda: false };
	if (tipo === 'artist' || tipo === 'album' || tipo === 'track') {
		return { ancho: 40, alto: 40, redonda: tipo === 'artist' };
	}
	return { ancho: 32, alto: 48, redonda: false };
}

function crearTextoNodo(documento, texto) {
	if (typeof documento.createTextNode === 'function') return documento.createTextNode(texto);
	const span = documento.createElement('span');
	span.textContent = texto;
	return span;
}

function esDosDigitos(valor) {
	if (valor === null || valor === undefined) return '';
	return String(valor).padStart(2, '0');
}

function contextoEpisodio(almacen, fila, t) {
	const temporal = almacen.elemento ? almacen.elemento(fila.parent) : null;
	const serie = temporal && almacen.elemento ? almacen.elemento(temporal.parent) : null;
	const partes = [t('biblioteca.busqueda.contexto.episodio')];
	if (serie && serie.title) partes.push(serie.title);
	const codTemp = temporal && temporal.index !== null && temporal.index !== undefined
		? t('biblioteca.ficha.codigo_temporada', { n: temporal.index })
		: '';
	const codEp = fila.index !== null && fila.index !== undefined
		? t('biblioteca.ficha.codigo_episodio', { n: esDosDigitos(fila.index) })
		: '';
	if (codTemp || codEp) partes.push([codTemp, codEp].filter(Boolean).join(' '));
	return partes.join(' · ');
}

function contextoAlbum(almacen, fila, t) {
	const artistas = almacen.elemento ? almacen.elemento(fila.parent) : null;
	const partes = [t('biblioteca.busqueda.contexto.album')];
	if (artistas && artistas.title) partes.push(artistas.title);
	if (fila.year !== null && fila.year !== undefined) partes.push(String(fila.year));
	return partes.join(' · ');
}

function contextoTrack(almacen, fila, t) {
	const album = almacen.elemento ? almacen.elemento(fila.parent) : null;
	const artista = album && almacen.elemento ? almacen.elemento(album.parent) : null;
	const partes = [t('biblioteca.busqueda.contexto.pista')];
	if (album && album.title) partes.push(album.title);
	if (artista && artista.title) partes.push(artista.title);
	return partes.join(' · ');
}

function contextoColeccion(almacen, fila, tipo, t) {
	const partes = [CONTEXTO_TIPO[tipo] ? t(CONTEXTO_TIPO[tipo]) : ''];
	if (tipo === 'show') {
		if (fila.year !== null && fila.year !== undefined) partes.push(String(fila.year));
		if (fila.nchild !== null && fila.nchild !== undefined) {
			partes.push(t('biblioteca.busqueda.n_temporadas', { n: fila.nchild }));
		}
	} else if (tipo === 'artist') {
		if (fila.nchild !== null && fila.nchild !== undefined) {
			partes.push(t('biblioteca.busqueda.n_albumes', { n: fila.nchild }));
		}
	} else {
		if (fila.year !== null && fila.year !== undefined) partes.push(String(fila.year));
		if ((tipo === 'movie' || tipo === 'video') && fila.height) partes.push(`${fila.height}p`);
	}
	return partes.filter(Boolean).join(' · ');
}

function contextoDeFila(almacen, fila, tipo, t) {
	if (tipo === 'episode') return contextoEpisodio(almacen, fila, t);
	if (tipo === 'album') return contextoAlbum(almacen, fila, t);
	if (tipo === 'track') return contextoTrack(almacen, fila, t);
	return contextoColeccion(almacen, fila, tipo, t);
}

function intervalosDeCoincidencia(titulo, consulta) {
	const palabras = normalizar(consulta).split(/\s+/).filter(Boolean);
	if (!palabras.length) return [];
	const caracteres = Array.from(titulo || '');
	let normalizado = '';
	const mapa = [];
	for (let i = 0; i < caracteres.length; i++) {
		const trozo = normalizar(caracteres[i]);
		for (const unidad of trozo) {
			normalizado += unidad;
			mapa.push(i);
		}
	}
	const intervalos = [];
	for (const palabra of palabras) {
		let desde = 0;
		while (palabra && desde <= normalizado.length) {
			const pos = normalizado.indexOf(palabra, desde);
			if (pos === -1) break;
			const inicio = mapa[pos];
			const fin = mapa[pos + palabra.length - 1];
			if (inicio !== undefined && fin !== undefined) intervalos.push([inicio, fin]);
			desde = pos + palabra.length;
		}
	}
	intervalos.sort((a, b) => a[0] - b[0]);
	const unidos = [];
	for (const [inicio, fin] of intervalos) {
		const ultimo = unidos[unidos.length - 1];
		if (ultimo && inicio <= ultimo[1] + 1) ultimo[1] = Math.max(ultimo[1], fin);
		else unidos.push([inicio, fin]);
	}
	return unidos;
}

function pintarTituloResaltado(contenedor, titulo, consulta, documento) {
	contenedor.replaceChildren();
	const texto = String(titulo || '');
	const intervalos = intervalosDeCoincidencia(texto, consulta);
	if (!intervalos.length) {
		contenedor.textContent = texto;
		return;
	}
	const caracteres = Array.from(texto);
	let cursor = 0;
	for (const [inicio, fin] of intervalos) {
		if (inicio > cursor) {
			contenedor.appendChild(crearTextoNodo(documento, caracteres.slice(cursor, inicio).join('')));
		}
		const marca = documento.createElement('span');
		marca.className = 'coincide';
		marca.textContent = caracteres.slice(inicio, fin + 1).join('');
		contenedor.appendChild(marca);
		cursor = fin + 1;
	}
	if (cursor < caracteres.length) {
		contenedor.appendChild(crearTextoNodo(documento, caracteres.slice(cursor).join('')));
	}
}

class VistaBusqueda {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta;
		this.vistaEl = opciones.vistaEl;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.dpr = opciones.dpr || 1;
		this.documento = globalThis.document;
		this.texto = opciones.ruta.q || '';
		this.destruido = false;
		this.expandidos = new Set();
		this.listasExpandidas = new Map();
		this.generacion = 0;
		this.zonaPersonas = null;
		this.bloquePersonas = null;
		this.idsPersonas = new Set();
		this.vacioActual = null;
		this.raiz = this.documento.createElement('div');
		this.raiz.className = 'busqueda';
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('biblioteca.modulo.busqueda') }]);
			this.armazon.fijarControles(null);
		}
	}

	iniciar() {
		this.pintar();
		this.desuscribir = this.almacen.alCambiar(() => {
			if (this.destruido) return;
			this.pintar();
			marcarVersionAplicada();
		});
		this.pedirCine();
		return this;
	}

	// pedirCine carga la base de cine local si aún no está: sin ella, la búsqueda
	// de personas solo tiene la remota, que no sabe cuántas películas tienes.
	pedirCine() {
		if (typeof this.almacen.cargarCine !== 'function' || typeof this.almacen.cine !== 'function') return;
		const cine = this.almacen.cine();
		if (!cine || cine.cargada) return;
		this.almacen.cargarCine()
			.then(() => {
				if (this.destruido || !this.texto) return;
				this.pintar();
			})
			.catch((error) => {
				console.error('No se pudo cargar la base de cine para buscar personas:', error);
			});
	}

	crearNodoResultado() {
		const documento = this.documento;
		const enlace = documento.createElement('a');
		enlace.className = 'fila-res';
		const caja = documento.createElement('span');
		caja.className = 'res-mini';
		const portada = crearPortada();
		caja.appendChild(portada);
		const textoCaja = documento.createElement('span');
		textoCaja.className = 'res-texto';
		const titulo = documento.createElement('span');
		titulo.className = 'res-titulo';
		const contexto = documento.createElement('span');
		contexto.className = 'res-contexto';
		textoCaja.append(titulo, contexto);
		enlace.append(caja, textoCaja);
		enlace._portada = portada;
		enlace._cajaMini = caja;
		enlace._titulo = titulo;
		enlace._contexto = contexto;
		return enlace;
	}

	pintarNodoResultado(nodo, fila, tipo) {
		nodo.href = rutaElemento(fila.id);
		nodo.dataset.elemento = fila.id;
		const etiqueta = fila.year !== null && fila.year !== undefined
			? `${fila.title}, ${fila.year}`
			: fila.title;
		nodo.setAttribute('aria-label', etiqueta || '');
		const medidas = medidasMiniatura(tipo);
		nodo._cajaMini.style.width = `${medidas.ancho}px`;
		nodo._cajaMini.style.height = `${medidas.alto}px`;
		const url = fila.img
			? this.almacen.miniatura(fila, elegirAnchoMiniatura(medidas.ancho, this.dpr))
			: '';
		pintarPortada(nodo._portada, fila, {
			ancho: medidas.ancho,
			alto: medidas.alto,
			redonda: medidas.redonda,
			url,
		});
		pintarTituloResaltado(nodo._titulo, fila.title, this.texto, this.documento);
		nodo._contexto.textContent = contextoDeFila(this.almacen, fila, tipo, this.t);
	}

	destruirListas() {
		for (const lista of this.listasExpandidas.values()) lista.destruir();
		this.listasExpandidas.clear();
	}

	crearVacioResultados() {
		const documento = this.documento;
		const vacio = documento.createElement('div');
		vacio.className = 'vacio';
		const icono = documento.createElement('div');
		icono.className = 'vacio-icono';
		icono.innerHTML = ICONO_VACIO;
		const titulo = documento.createElement('div');
		titulo.className = 'vacio-titulo';
		titulo.textContent = this.texto
			? this.t('biblioteca.busqueda.nada_para', { texto: this.texto })
			: this.t('biblioteca.busqueda.escribe');
		const cuerpo = documento.createElement('div');
		cuerpo.className = 'vacio-texto';
		cuerpo.textContent = this.t('biblioteca.busqueda.ayuda');
		vacio.append(icono, titulo, cuerpo);
		return vacio;
	}

	pintar() {
		this.destruirListas();
		this.generacion++;
		const generacion = this.generacion;
		const resultado = this.texto && this.almacen.buscar
			? this.almacen.buscar(this.texto)
			: { total: 0, grupos: [] };
		const porTipo = new Map();
		for (const grupo of resultado.grupos || []) {
			if (grupo && Array.isArray(grupo.filas)) porTipo.set(grupo.tipo, grupo.filas);
		}
		const contenido = this.documento.createElement('div');
		contenido.className = 'busqueda-in';
		this.pintarCabecera(contenido);
		const zonaPersonas = this.documento.createElement('div');
		zonaPersonas.className = 'zona-personas';
		contenido.appendChild(zonaPersonas);
		this.zonaPersonas = zonaPersonas;
		this.bloquePersonas = null;
		this.idsPersonas = new Set();
		this.vacioActual = null;
		const locales = this.personasLocales();
		let hayPersonas = false;
		if (locales.length) {
			this.crearBloquePersonas(locales);
			hayPersonas = true;
		}
		let hayGrupos = false;
		for (const { tipo, clave } of ORDEN_GRUPOS) {
			const filas = porTipo.get(tipo);
			if (!filas || !filas.length) continue;
			hayGrupos = true;
			contenido.appendChild(this.crearGrupo(tipo, this.t(clave), filas));
		}
		if (!hayGrupos && !hayPersonas) {
			const vacio = this.crearVacioResultados();
			contenido.appendChild(vacio);
			this.vacioActual = vacio;
		}
		this.raiz.replaceChildren(contenido);
		this.completarPersonasRemotas(generacion, locales.length);
	}

	personasLocales() {
		if (!this.texto || !this.almacen || typeof this.almacen.buscarPersonas !== 'function') return [];
		try {
			const filas = this.almacen.buscarPersonas(this.texto, 8);
			return Array.isArray(filas) ? filas.slice(0, 8) : [];
		} catch (error) {
			console.error('No se pudieron buscar personas en el almacén:', error);
			return [];
		}
	}

	completarPersonasRemotas(generacion, cantidadLocal) {
		if (!this.texto || cantidadLocal >= 8) return;
		if (!this.almacen || typeof this.almacen.buscarPersonasRemoto !== 'function') return;
		const estado = this.almacen.estado;
		if (estado && estado.red === 'sin_conexion') return;
		const restantes = 8 - cantidadLocal;
		const texto = this.texto;
		let promesa;
		try {
			promesa = this.almacen.buscarPersonasRemoto(texto, restantes);
		} catch (error) {
			console.error('No se pudo buscar personas en la API de cine:', error);
			return;
		}
		if (!promesa || typeof promesa.then !== 'function') return;
		promesa
			.then((filas) => {
				if (this.destruido || generacion !== this.generacion || texto !== this.texto) return;
				if (!Array.isArray(filas) || !filas.length || !this.zonaPersonas) return;
				const nuevas = [];
				for (const fila of filas) {
					if (!fila || !fila.id || this.idsPersonas.has(fila.id)) continue;
					const local = this.almacen && typeof this.almacen.persona === 'function'
						? this.almacen.persona(fila.id)
						: null;
					nuevas.push({
						id: fila.id,
						name: fila.name || (local && local.name) || fila.id,
						birth: fila.birth ?? (local ? local.birth : 0),
						death: fila.death ?? (local ? local.death : 0),
						professions: Array.isArray(fila.professions)
							? fila.professions
							: (local && local.professions) || [],
						owned: Number(fila.owned) || (local && Number(local.owned)) || 0,
						photo: fila.photo ?? ((local && local.photo) || ''),
					});
					this.idsPersonas.add(fila.id);
					if (nuevas.length >= restantes) break;
				}
				if (!nuevas.length) return;
				if (!this.bloquePersonas) this.crearBloquePersonas([]);
				if (this.vacioActual) {
					this.vacioActual.remove();
					this.vacioActual = null;
				}
				for (const persona of nuevas) {
					const nodo = this.crearFilaPersona(persona);
					this.bloquePersonas.lista.appendChild(nodo);
					this.bloquePersonas.cantidad++;
				}
				this.bloquePersonas.cuenta.textContent = this.formato.cifra(this.bloquePersonas.cantidad);
			})
			.catch((error) => {
				console.error('No se pudo completar la búsqueda de personas:', error);
			});
	}

	crearBloquePersonas(filas) {
		const documento = this.documento;
		const grupo = documento.createElement('section');
		grupo.className = 'grupo-res grupo-personas';
		const cabecera = documento.createElement('div');
		cabecera.className = 'grupo-cab';
		const h2 = documento.createElement('h2');
		h2.className = 'seccion-h2';
		h2.textContent = this.t('biblioteca.busqueda.personas');
		const cuenta = documento.createElement('span');
		cuenta.className = 'grupo-cuenta num';
		const lista = documento.createElement('div');
		lista.className = 'grupo-filas';
		for (const persona of filas) {
			this.idsPersonas.add(persona.id);
			lista.appendChild(this.crearFilaPersona(persona));
		}
		cuenta.textContent = this.formato.cifra(filas.length);
		cabecera.append(h2, cuenta);
		grupo.append(cabecera, lista);
		this.zonaPersonas.appendChild(grupo);
		this.bloquePersonas = { grupo, cuenta, lista, cantidad: filas.length };
		return grupo;
	}

	crearFilaPersona(persona) {
		const documento = this.documento;
		const enlace = documento.createElement('a');
		enlace.className = 'fila-res fila-persona';
		enlace.href = rutaPersona(persona.id);
		enlace.setAttribute('href', enlace.href);
		const owned = Math.max(0, Number(persona.owned) || 0);
		const verde = owned >= 1;
		if (!verde) enlace.classList.add('falta');
		const mini = crearRetrato({
			documento,
			id: persona.id,
			nombre: persona.name || persona.id || '',
			photo: persona.photo || '',
			clase: 'persona-mini',
			ancho: 40,
			alto: 40,
			gris: !verde,
		});
		const textoCaja = documento.createElement('span');
		textoCaja.className = 'res-texto';
		const titulo = documento.createElement('span');
		titulo.className = `res-titulo${verde ? '' : ' falta'}`;
		pintarTituloResaltado(titulo, persona.name || persona.id || '', this.texto, documento);
		const contexto = documento.createElement('span');
		contexto.className = 'res-contexto';
		contexto.textContent = [
			textoOficios(persona.professions, this.ctx),
			aniosPersona(persona.birth, persona.death),
		].filter(Boolean).join(' · ');
		textoCaja.append(titulo, contexto);
		enlace.append(mini, textoCaja);
		if (verde) {
			const derecha = documento.createElement('span');
			derecha.className = 'persona-der';
			const visto = documento.createElement('span');
			visto.className = 'persona-der-visto';
			visto.setAttribute('aria-hidden', 'true');
			visto.innerHTML = ICONO_VISTO;
			derecha.append(
				visto,
				crearTextoNodo(documento, this.t('biblioteca.busqueda.en_biblioteca', { n: owned, cantidad: this.formato.cifra(owned) })),
			);
			enlace.appendChild(derecha);
		}
		const oficios = textoOficiosAria(persona.professions, this.ctx);
		const partes = [persona.name || persona.id || ''];
		if (oficios) partes.push(oficios);
		partes.push(verde
			? this.t('biblioteca.busqueda.en_biblioteca', { n: owned, cantidad: this.formato.cifra(owned) })
			: this.t('biblioteca.busqueda.nada_biblioteca'));
		enlace.setAttribute('aria-label', partes.filter(Boolean).join(', '));
		return enlace;
	}

	pintarCabecera(contenido) {
		const cabecera = this.documento.createElement('header');
		cabecera.className = 'bib-cab';
		const titulo = this.documento.createElement('h1');
		titulo.className = 'titulo-vista';
		titulo.textContent = this.texto
			? this.t('biblioteca.modulo.resultados', { q: this.texto })
			: this.t('biblioteca.modulo.busqueda');
		cabecera.appendChild(titulo);
		contenido.appendChild(cabecera);
	}

	crearGrupo(tipo, nombre, filas) {
		const grupo = this.documento.createElement('section');
		grupo.className = 'grupo-res';
		grupo.dataset.tipo = tipo;
		grupo.appendChild(this.crearCabeceraGrupo(tipo, nombre, filas));
		const expandido = this.expandidos.has(tipo);
		if (expandido) grupo.appendChild(this.crearListaExpandida(tipo, filas));
		else grupo.appendChild(this.crearListaResumida(tipo, filas));
		return grupo;
	}

	crearCabeceraGrupo(tipo, nombre, filas) {
		const documento = this.documento;
		const cab = documento.createElement('div');
		cab.className = 'grupo-cab';
		const h2 = documento.createElement('h2');
		h2.className = 'seccion-h2';
		h2.textContent = nombre;
		const cuenta = documento.createElement('span');
		cuenta.className = 'grupo-cuenta num';
		cuenta.textContent = this.formato.cifra(filas.length);
		cab.append(h2, cuenta);
		if (filas.length > MAX_SIN_EXPANDIR) {
			const boton = documento.createElement('button');
			boton.type = 'button';
			boton.className = 'ver-todos';
			boton.textContent = this.expandidos.has(tipo)
				? this.t('biblioteca.busqueda.ver_menos')
				: this.t('biblioteca.busqueda.ver_todos');
			boton.addEventListener('click', () => {
				if (this.expandidos.has(tipo)) this.expandidos.delete(tipo);
				else this.expandidos.add(tipo);
				this.pintar();
			});
			cab.appendChild(boton);
		}
		return cab;
	}

	crearListaExpandida(tipo, filas) {
		const documento = this.documento;
		const lista = documento.createElement('div');
		lista.className = 'grupo-lista';
		const alto = Math.min(filas.length * FILA_RESULTADO, ALTO_LISTA_EXPANDIDA);
		lista.style.height = `${alto}px`;
		lista.style.overflowY = 'auto';
		lista.scrollTop = 0;
		const interior = documento.createElement('div');
		interior.className = 'grupo-lista-in';
		lista.appendChild(interior);
		const virtual = crearListaVirtual({
			vistaEl: lista,
			contenedor: interior,
			altoFila: FILA_RESULTADO,
			crearNodo: () => this.crearNodoResultado(),
			pintarNodo: (nodo, fila) => this.pintarNodoResultado(nodo, fila, tipo),
		});
		virtual.fijar(filas);
		this.listasExpandidas.set(tipo, virtual);
		return lista;
	}

	crearListaResumida(tipo, filas) {
		const lista = this.documento.createElement('div');
		lista.className = 'grupo-filas';
		for (const fila of filas.slice(0, MAX_SIN_EXPANDIR)) {
			const nodo = this.crearNodoResultado();
			nodo.style.height = `${FILA_RESULTADO}px`;
			this.pintarNodoResultado(nodo, fila, tipo);
			lista.appendChild(nodo);
		}
		return lista;
	}

	actualizarBusqueda(nuevoTexto) {
		if (this.destruido) return;
		this.texto = nuevoTexto || '';
		if (this.expandidos.size) this.expandidos = new Set();
		this.pintar();
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		this.desuscribir();
		this.destruirListas();
		this.raiz.remove();
	}
}

export function montarBusqueda(opciones) {
	return new VistaBusqueda(opciones).iniciar();
}
