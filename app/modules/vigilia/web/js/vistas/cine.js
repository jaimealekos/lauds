// Piezas comunes de la base de cine: oficios, tipos, fila de crédito y enlaces.
import { crearPortada, crearRetrato, elegirAnchoMiniatura, iniciales, pintarPortada, rutaElemento } from '/biblioteca/js/publico.js';
import { formatoDe } from '/js/formato.js';
import {
	aniosPersona,
	capitalizaInicial,
	formatearNota,
	minusculaInicial,
	nombreOficio,
	oficiosEnCastellano,
	textoOficios,
	textoOficiosAria,
} from '/js/vistas/comun.js';
import { rutaPersona, rutaTitulo } from '../rutas.js';

export { aniosPersona, capitalizaInicial, formatearNota, minusculaInicial, nombreOficio, oficiosEnCastellano, textoOficios, textoOficiosAria };

function traductorDe(ctx) {
	if (typeof ctx === 'function') return ctx;
	if (ctx && typeof ctx.t === 'function') return ctx.t;
	return (clave) => clave;
}

export const ORDEN_OFICIOS = [
	'director',
	'writer',
	'actor',
	'producer',
	'cinematographer',
	'editor',
	'composer',
	'production_designer',
	'casting_director',
	'visual_effects',
	'sound_department',
];


const TIPOS = {
	movie: { nombre: 'vigilia.cine.tipo.movie.nombre', rotulo: 'vigilia.cine.tipo.movie.rotulo' },
	short: { nombre: 'vigilia.cine.tipo.short.nombre', rotulo: 'vigilia.cine.tipo.short.rotulo' },
	tvSeries: { nombre: 'vigilia.cine.tipo.tv_series.nombre', rotulo: 'vigilia.cine.tipo.tv_series.rotulo' },
	tvMovie: { nombre: 'vigilia.cine.tipo.tv_movie.nombre', rotulo: 'vigilia.cine.tipo.tv_movie.rotulo' },
	tvMiniSeries: { nombre: 'vigilia.cine.tipo.tv_miniseries.nombre', rotulo: 'vigilia.cine.tipo.tv_miniseries.rotulo' },
	tvEpisode: { nombre: 'vigilia.cine.tipo.tv_episode.nombre', rotulo: 'vigilia.cine.tipo.tv_episode.rotulo' },
	tvSpecial: { nombre: 'vigilia.cine.tipo.tv_special.nombre', rotulo: 'vigilia.cine.tipo.tv_special.rotulo' },
	tvShort: { nombre: 'vigilia.cine.tipo.tv_short.nombre', rotulo: 'vigilia.cine.tipo.tv_short.rotulo' },
	video: { nombre: 'vigilia.cine.tipo.video.nombre', rotulo: 'vigilia.cine.tipo.video.rotulo' },
	videoGame: { nombre: 'vigilia.cine.tipo.video_game.nombre', rotulo: 'vigilia.cine.tipo.video_game.rotulo' },
};

const ICONO_VISTO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';




export function claveOficio(role) {
	if (role === 'actress') return 'actor';
	return role === null || role === undefined ? '' : String(role);
}

// papelVisible da el personaje de un crédito de interpretación. En los demás
// oficios IMDb guarda la tarea en inglés («written by», «producer»), que repite
// el oficio o no aporta en una interfaz en castellano.
export function papelVisible(credito) {
	if (!credito || !credito.part || claveOficio(credito.role) !== 'actor') return '';
	return String(credito.part);
}

const CLAVES_GENERO = {
	Action: 'vigilia.cine.genero.action',
	Adult: 'vigilia.cine.genero.adult',
	Adventure: 'vigilia.cine.genero.adventure',
	Animation: 'vigilia.cine.genero.animation',
	Biography: 'vigilia.cine.genero.biography',
	Comedy: 'vigilia.cine.genero.comedy',
	Crime: 'vigilia.cine.genero.crime',
	Documentary: 'vigilia.cine.genero.documentary',
	Drama: 'vigilia.cine.genero.drama',
	Family: 'vigilia.cine.genero.family',
	Fantasy: 'vigilia.cine.genero.fantasy',
	'Film-Noir': 'vigilia.cine.genero.film_noir',
	'Game-Show': 'vigilia.cine.genero.game_show',
	History: 'vigilia.cine.genero.history',
	Horror: 'vigilia.cine.genero.horror',
	Music: 'vigilia.cine.genero.music',
	Musical: 'vigilia.cine.genero.musical',
	Mystery: 'vigilia.cine.genero.mystery',
	News: 'vigilia.cine.genero.news',
	'Reality-TV': 'vigilia.cine.genero.reality_tv',
	Romance: 'vigilia.cine.genero.romance',
	'Sci-Fi': 'vigilia.cine.genero.sci_fi',
	Short: 'vigilia.cine.genero.short',
	Sport: 'vigilia.cine.genero.sport',
	'Talk-Show': 'vigilia.cine.genero.talk_show',
	Thriller: 'vigilia.cine.genero.thriller',
	War: 'vigilia.cine.genero.war',
	Western: 'vigilia.cine.genero.western',
};

// nombreGenero traduce un género de IMDb; uno desconocido sale tal cual.
export function nombreGenero(genero, ctx) {
	const clave = CLAVES_GENERO[genero];
	return clave ? traductorDe(ctx)(clave) : String(genero);
}




export function nombreTipo(type, ctx) {
	if (type === null || type === undefined || type === '') return '';
	const datos = TIPOS[type];
	return datos ? traductorDe(ctx)(datos.nombre) : String(type);
}

export function rotuloTipo(type, ctx) {
	if (type === null || type === undefined || type === '') return '';
	const datos = TIPOS[type];
	return datos ? traductorDe(ctx)(datos.rotulo) : String(type);
}

export function tipoCredito(type, ctx) {
	if (!type || type === 'movie') return '';
	return nombreTipo(type, ctx);
}



export function agruparCreditosPorOficio(creditos, ctx) {
	const grupos = new Map();
	for (const credito of Array.isArray(creditos) ? creditos : []) {
		if (!credito) continue;
		const clave = claveOficio(credito.role);
		if (!grupos.has(clave)) grupos.set(clave, []);
		grupos.get(clave).push(credito);
	}
	const ordenadas = [];
	for (const clave of ORDEN_OFICIOS) {
		if (grupos.has(clave)) {
			ordenadas.push({ rol: clave, nombre: nombreOficio(clave, ctx), creditos: grupos.get(clave) });
			grupos.delete(clave);
		}
	}
	for (const [clave, lista] of grupos) {
		ordenadas.push({ rol: clave, nombre: nombreOficio(clave, ctx), creditos: lista });
	}
	return ordenadas;
}

export function enlacePersona(documento, id, texto, clase = '') {
	const enlace = documento.createElement('a');
	enlace.className = clase;
	enlace.href = rutaPersona(id);
	enlace.setAttribute('href', enlace.href);
	enlace.textContent = texto === null || texto === undefined ? '' : String(texto);
	return enlace;
}

export function enlaceTitulo(documento, tt, texto, clase = '') {
	const enlace = documento.createElement('a');
	enlace.className = clase;
	enlace.href = rutaTitulo(tt);
	enlace.setAttribute('href', enlace.href);
	enlace.textContent = texto === null || texto === undefined ? '' : String(texto);
	return enlace;
}

function llenarCeldaReparto(documento, celda, id, nombre, papel, opciones) {
	const textoNombre = nombre === null || nombre === undefined ? '' : String(nombre);
	const textoPapel = papel === null || papel === undefined ? '' : String(papel);
	const retrato = crearRetrato({
		documento,
		id: id === null || id === undefined ? textoNombre : id,
		nombre: textoNombre,
		photo: opciones.photo || '',
		clase: 'reparto-retrato',
		ancho: 34,
		alto: 34,
		loading: opciones.lazy ? 'lazy' : '',
	});
	celda.appendChild(retrato);
	const texto = documento.createElement('span');
	texto.className = 'reparto-texto';
	const nombreEl = documento.createElement('div');
	nombreEl.className = 'reparto-nombre';
	nombreEl.textContent = textoNombre;
	nombreEl.title = textoNombre;
	texto.appendChild(nombreEl);
	if (textoPapel) {
		const papelEl = documento.createElement('div');
		papelEl.className = 'reparto-papel';
		papelEl.textContent = textoPapel;
		papelEl.title = textoPapel;
		texto.appendChild(papelEl);
	}
	celda.appendChild(texto);
	return { textoNombre, textoPapel };
}

export function crearCeldaRepartoEnlazada(documento, id, nombre, papel, opciones = {}) {
	const enlace = documento.createElement('a');
	enlace.className = 'reparto-item';
	enlace.href = rutaPersona(id);
	enlace.setAttribute('href', enlace.href);
	const { textoNombre, textoPapel } = llenarCeldaReparto(
		documento, enlace, id, nombre, papel, opciones,
	);
	enlace.setAttribute('aria-label', textoPapel ? `${textoNombre}, ${textoPapel}` : textoNombre);
	return enlace;
}

export function crearCeldaRepartoSinFicha(documento, id, nombre, papel, opciones = {}) {
	const celda = documento.createElement('div');
	celda.className = 'reparto-item sin-ficha';
	llenarCeldaReparto(documento, celda, id, nombre, papel, opciones);
	return celda;
}

export function crearNodoFilaCredito(documento) {
	const nodo = documento.createElement('a');
	nodo.className = 'fila-credito';
	const marca = documento.createElement('span');
	marca.className = 'credito-marca';
	marca.setAttribute('aria-hidden', 'true');
	const anio = documento.createElement('span');
	anio.className = 'credito-anio num';
	const mini = documento.createElement('span');
	mini.className = 'credito-mini';
	const portada = crearPortada();
	const placaGris = documento.createElement('span');
	placaGris.className = 'credito-placa-gris';
	placaGris.setAttribute('aria-hidden', 'true');
	mini.append(portada, placaGris);
	const texto = documento.createElement('span');
	texto.className = 'credito-texto';
	const nombre = documento.createElement('span');
	nombre.className = 'credito-nombre';
	const original = documento.createElement('span');
	original.className = 'credito-original';
	texto.append(nombre, original);
	const papel = documento.createElement('span');
	papel.className = 'credito-part';
	const tipo = documento.createElement('span');
	tipo.className = 'credito-tipo';
	const nota = documento.createElement('span');
	nota.className = 'credito-nota';
	nodo.append(marca, anio, mini, texto, papel, tipo, nota);
	nodo._documento = documento;
	nodo._campos = { marca, anio, mini, portada, placaGris, nombre, original, papel, tipo, nota };
	return nodo;
}

function idsDeTitulo(almacen, tt) {
	if (!almacen || typeof almacen.elementosPorImdb !== 'function') return [];
	const ids = almacen.elementosPorImdb(tt);
	return ids && ids.length ? ids : [];
}

export function crearFilaCredito(documento, credito, opciones = {}) {
	const nodo = crearNodoFilaCredito(documento);
	pintarFilaCredito(nodo, credito, opciones);
	return nodo;
}

export function pintarFilaCredito(nodo, credito, opciones = {}) {
	const documento = nodo._documento || opciones.documento || globalThis.document;
	const formato = opciones.formato || formatoDe(opciones.ctx);
	const t = traductorDe(opciones.ctx);
	const campos = nodo._campos;
	const almacen = opciones.almacen;
	const dpr = opciones.dpr || 1;
	const ids = idsDeTitulo(almacen, credito.title);
	const idElemento = ids.length ? String(ids[0]) : '';
	const verde = !!idElemento;
	nodo.className = `fila-credito${verde ? '' : ' falta'}`;
	const destino = verde ? rutaElemento(idElemento) : rutaTitulo(credito.title);
	nodo.href = destino;
	nodo.setAttribute('href', destino);
	if (verde) nodo.dataset.elemento = idElemento;
	else delete nodo.dataset.elemento;
	nodo.dataset.foco = `${claveOficio(credito.role)}|${credito.title || ''}`;

	if (verde) {
		campos.marca.innerHTML = ICONO_VISTO;
	} else {
		const circulo = documento.createElement('span');
		circulo.className = 'credito-marca-vacia';
		campos.marca.replaceChildren(circulo);
	}

	const anio = Number(credito.year);
	campos.anio.textContent = Number.isFinite(anio) && anio > 0 ? String(anio) : '';

	if (verde) {
		const item = almacen && typeof almacen.elemento === 'function'
			? almacen.elemento(idElemento)
			: null;
		const ancho = item && (item.kind === 'video' || item.kind === 'episode') ? 48 : 32;
		const alto = ancho === 48 ? 27 : 48;
		campos.mini.classList.toggle('ancha', ancho === 48);
		campos.portada.hidden = false;
		campos.placaGris.hidden = true;
		const url = item && item.img && almacen && typeof almacen.miniatura === 'function'
			? almacen.miniatura(item, elegirAnchoMiniatura(ancho, dpr))
			: '';
		pintarPortada(
			campos.portada,
			item || { id: idElemento, title: credito.name || credito.title || '', color: '' },
			{ ancho, alto, redonda: false, url },
		);
	} else {
		campos.mini.classList.remove('ancha');
		campos.portada.hidden = true;
		campos.placaGris.hidden = false;
		campos.placaGris.textContent = iniciales(credito.name || credito.title || '', formato.idioma);
	}

	const nombre = credito.name || credito.title || '';
	campos.nombre.textContent = nombre;
	campos.nombre.title = nombre;
	const original = credito.original && credito.original !== credito.name ? credito.original : '';
	campos.original.textContent = original;
	campos.original.hidden = !original;

	const papel = papelVisible(credito);
	campos.papel.textContent = papel;
	campos.papel.title = papel;

	campos.tipo.textContent = tipoCredito(credito.type, opciones.ctx);

	const votos = Number(credito.votes);
	const nota = Number(credito.rating);
	campos.nota.replaceChildren();
	if (Number.isFinite(votos) && votos >= 100 && Number.isFinite(nota) && nota > 0) {
		const estrella = documento.createElement('span');
		estrella.className = 'credito-estrella';
		estrella.setAttribute('aria-hidden', 'true');
		estrella.textContent = '★';
		const valor = documento.createElement('span');
		valor.textContent = formatearNota(nota, formato);
		campos.nota.append(estrella, valor);
		campos.nota.title = t('vigilia.cine.n_votos', { n: votos, cantidad: formato.cifra(votos) });
	} else {
		campos.nota.removeAttribute('title');
	}

	const partes = [nombre];
	if (Number.isFinite(anio) && anio > 0) partes.push(String(anio));
	const tipo = tipoCredito(credito.type, opciones.ctx);
	if (tipo) partes.push(tipo);
	const oficio = minusculaInicial(nombreOficio(credito.role, opciones.ctx), formato.idioma);
	if (oficio) partes.push(oficio);
	partes.push(verde
		? t('vigilia.cine.en_biblioteca')
		: t('vigilia.cine.no_en_biblioteca'));
	nodo.setAttribute('aria-label', partes.filter(Boolean).join(', '));
	return nodo;
}
