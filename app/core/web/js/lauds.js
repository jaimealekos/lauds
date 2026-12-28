// Arranque de la aplicación, enrutado y atajos de teclado globales.
import { vigilarApariencia } from './apariencia.js';
import { montarVidriera } from './vidriera.js';
import { guardarGaleria } from './galerias.js';
import { guardarInstantanea, quitarInstantanea } from './instantanea.js';
import { crearApi } from './api.js';
import { FuenteCompartida } from './fuente-compartida.js';
import { crearFormato } from './formato.js';
import { crearTextos } from './textos.js';
import { crearHuecos } from './huecos.js';
import { Armazon } from './armazon.js';
import { Enrutador, Rutas, codificarId } from './rutas.js';
import { cargarModulos, normalizarModulos, seleccionarModulosWeb } from './modulos.js';
import { crearVigilanteWeb, versionDePagina } from './web-nueva.js';
import { RUTA_ESTADISTICAS_MUSICA, RUTA_ESTADISTICAS_VIDEO, RUTA_LAUDS, RUTA_VIDEO, destinoDeModo, esTipoMusica, paginaEnModo } from './modos.js';
import { montarEstado } from './vistas/estado.js';
import { montarAjustes } from './vistas/ajustes.js';

const CLAVE_ULTIMA = 'bibliotecario.ultimaBiblioteca';
const CLAVES_TAMANO = { video: 'bibliotecario.tamano', musica: 'lauds.tamano.musica' };
const CLAVE_MODO = 'lauds.modo';
const TAMANO_MIN = 112;
const TAMANO_MAX = 240;
const TAMANO_DEFECTO = 158;
// Espera tras pintar una biblioteca antes de guardar su instantánea, para que lleguen las portadas.
const RETRASO_INSTANTANEA_MS = 1000;
const IDIOMAS_POR_DEFECTO = [
	{ code: 'es', name: 'Español', dir: 'ltr' },
	{ code: 'en', name: 'English', dir: 'ltr' },
];

const documento = globalThis.document;
let almacen = null;
let api = null;
let rutas = null;
let armazon = null;
let enrutador = null;
let ultimaDefinicion = null;
let ctx = null;
let textos = null;
let formato = null;
let idiomas = IDIOMAS_POR_DEFECTO;
let idiomaActual = 'en';
let modulosCargados = [];
let vistaActual = null;
let vistaReproductor = null;
let modo = leerModo();
const tamanos = leerTamanos();
let tamano = tamanos[modo];
let marcaWebNueva = false;
let hayInteraccion = false;
let busquedaFijada = false;
let esWeb = null;
let claseRutaActual = '';
let buscadorCedidoActivo = false;
let tostadaRetenidaMostrada = false;
let navegacionWebEnCurso = false;
let atajosInstalados = false;
let temporizadorInstantanea = 0;
let rutaActual = null;
const suscriptoresIdioma = new Set();

if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
	instalarErrores();
}

// Cada modo guarda su tamaño. Antes había uno solo: la primera vez, Música parte de él
// y se guarda ya, para que luego no copie lo que se elija en vídeo.
function leerTamanos() {
	const video = leerTamano('video') ?? TAMANO_DEFECTO;
	let musica = leerTamano('musica');
	if (musica === null) {
		musica = video;
		guardarTamano('musica', musica);
	}
	return { video, musica };
}

function leerTamano(deModo) {
	try {
		const valor = Number(globalThis.localStorage.getItem(CLAVES_TAMANO[deModo]));
		if (Number.isFinite(valor) && valor >= TAMANO_MIN && valor <= TAMANO_MAX) return valor;
	} catch {
		// Sin almacenamiento local: se usa el tamaño por defecto.
	}
	return null;
}

function guardarTamano(deModo, valor) {
	try {
		globalThis.localStorage.setItem(CLAVES_TAMANO[deModo], String(valor));
	} catch {
		// Si falla la cuota se ignora; el tamaño sigue en memoria.
	}
}

function leerModo() {
	try {
		const valor = globalThis.localStorage.getItem(CLAVE_MODO);
		if (valor === 'video' || valor === 'musica') return valor;
	} catch {
		// Sin almacenamiento local: se usa el modo por defecto.
	}
	return 'video';
}

function guardarModo(valor) {
	try {
		globalThis.localStorage.setItem(CLAVE_MODO, String(valor));
	} catch {
		// Si falla la cuota se ignora; el modo sigue en memoria.
	}
}

// Guarda la pantalla actual si sigue siendo una biblioteca vista desde arriba.
function guardarInstantaneaActual() {
	if (!rutaActual || rutaActual.nombre !== 'biblioteca') return;
	guardarInstantanea({
		appEl: documento.getElementById('app'),
		vistaEl: documento.getElementById('vista'),
		ruta: globalThis.location.pathname + globalThis.location.search,
		tamano,
		almacenamiento: globalThis.localStorage,
	});
}

function programarInstantanea() {
	clearTimeout(temporizadorInstantanea);
	temporizadorInstantanea = setTimeout(guardarInstantaneaActual, RETRASO_INSTANTANEA_MS);
}

function guardarUltimaBiblioteca(id) {
	try {
		globalThis.localStorage.setItem(CLAVE_ULTIMA, id);
	} catch {
		// Sin almacenamiento local no se recuerda la última biblioteca.
	}
}

function leerUltimaBiblioteca() {
	try {
		return globalThis.localStorage.getItem(CLAVE_ULTIMA) || '';
	} catch {
		return '';
	}
}

function marca(tipo) {
	if (globalThis.performance && typeof globalThis.performance.mark === 'function') {
		globalThis.performance.mark(tipo);
	}
}

function tostar(texto, error = false) {
	const region = documento.getElementById('tostadas');
	if (!region) return;
	const tostada = documento.createElement('div');
	tostada.className = `tostada${error ? ' err' : ''}`;
	tostada.textContent = texto;
	region.appendChild(tostada);
	setTimeout(() => tostada.remove(), 4000);
}

function leerFoco() {
	const activo = documento.activeElement;
	if (!activo) return null;
	if (activo.dataset && activo.dataset.elemento) {
		return { tipo: 'elemento', id: activo.dataset.elemento };
	}
	if (activo.id) return { tipo: 'id', id: activo.id };
	return null;
}

function restaurarFoco(foco) {
	if (!foco) return false;
	const contenido = documento.getElementById('vista-in');
	let objetivo = null;
	if (foco.tipo === 'elemento' && contenido) {
		for (const nodo of contenido.querySelectorAll('[data-elemento]')) {
			if (nodo.dataset.elemento === foco.id) {
				objetivo = nodo;
				break;
			}
		}
	} else if (foco.tipo === 'id') {
		objetivo = documento.getElementById(foco.id);
	}
	if (!objetivo) return false;
	objetivo.focus({ preventScroll: true });
	return true;
}

// Entrada del modo: su Inicio; si falta el módulo que lo da, una de sus bibliotecas.
function entradaDeModo(valor) {
	return destinoDeModo(valor, {
		bibliotecas: almacen ? almacen.bibliotecas() : [],
		ultima: leerUltimaBiblioteca(),
		hayLauds: !!(enrutador && enrutador.resolver(RUTA_LAUDS)),
		hayInicioVideo: hayInicioVideo(),
	});
}

// El quinto botón: las estadísticas del modo en que se esté; las que falten, las del otro.
function menuEstadisticas() {
	const [video, musica] = [RUTA_ESTADISTICAS_VIDEO, RUTA_ESTADISTICAS_MUSICA]
		.map((ruta) => (enrutador.resolver(ruta) ? ruta : ''));
	if (!video && !musica) return [];
	return [{
		clave: 'core.menu.estadisticas',
		ruta: video || musica,
		rutaMusica: musica || video,
		icono: 'estadisticas',
		orden: 85,
	}];
}

function hayInicioVideo() {
	return !!(enrutador && enrutador.resolver(RUTA_VIDEO));
}

function rutaBiblioteca(id, opciones = {}) {
	const base = `/biblioteca/${codificarId(id)}`;
	const tieneOpciones = opciones.vista !== undefined
		|| opciones.orden !== undefined
		|| opciones.desc !== undefined;
	if (!tieneOpciones) return base;
	const params = new URLSearchParams();
	params.set('vista', opciones.vista === 'lista' ? 'lista' : 'rejilla');
	const orden = ['titulo', 'anio', 'anadido', 'tamano'].includes(opciones.orden) ? opciones.orden : 'titulo';
	params.set('orden', orden);
	params.set('desc', opciones.desc ? '1' : '0');
	return `${base}?${params.toString()}`;
}

function rutaBuscar(texto) {
	if (!texto) return '/buscar';
	return `/buscar?q=${encodeURIComponent(texto)}`;
}

export function modulosRetienenRecarga(modulos, alError) {
	const registrarError = typeof alError === 'function' ? alError : (...argumentos) => console.error(...argumentos);
	let retiene = false;
	for (const { id, definicion } of modulos || []) {
		if (!definicion || typeof definicion.retenerRecarga !== 'function') continue;
		try {
			if (definicion.retenerRecarga()) retiene = true;
		} catch (error) {
			registrarError(`El módulo ${id} falló al comprobar si retiene la recarga:`, error);
			retiene = true;
		}
	}
	return retiene;
}

function algunaRetieneRecarga() {
	return modulosRetienenRecarga(modulosCargados, (...argumentos) => console.error(...argumentos));
}

function avisarRecargaRetenida() {
	if (tostadaRetenidaMostrada) return;
	tostadaRetenidaMostrada = true;
	tostar(ctx ? ctx.t('core.web.nueva_retenida') : 'core.web.nueva_retenida');
}

// Devuelve true si hay que recargar; si algún módulo retiene, avisa y devuelve false.
function prepararRecargaWeb() {
	if (algunaRetieneRecarga()) {
		avisarRecargaRetenida();
		return false;
	}
	return true;
}

function navegarUrl(url, opciones = {}) {
	if (marcaWebNueva && !opciones.reemplazar) {
		if (prepararRecargaWeb()) {
			globalThis.location.assign(url);
			return;
		}
		navegacionWebEnCurso = true;
		try {
			rutas.navegar(url, opciones);
		} finally {
			navegacionWebEnCurso = false;
		}
		return;
	}
	rutas.navegar(url, opciones);
}

function ponerTitulo(titulo) {
	// El módulo de música sin nada sonando ya devuelve «lauds».
	if (titulo && titulo !== 'lauds') documento.title = `${titulo} · lauds`;
	else documento.title = 'lauds';
}

function tituloDeRuta(ruta) {
	if (!ultimaDefinicion && rutaActual) {
		// Al remontar se conserva la definición de la ruta actual.
		const encontrada = enrutador ? enrutador.resolver(ruta.nombre === 'desconocida' ? ruta.ruta : globalThis.location.pathname, globalThis.location.search) : null;
		if (encontrada) ultimaDefinicion = encontrada.definicion;
	}
	if (!ultimaDefinicion || typeof ultimaDefinicion.titulo !== 'function') return '';
	try {
		const valor = ultimaDefinicion.titulo(ruta, ctx);
		return valor === null || valor === undefined ? '' : String(valor);
	} catch (error) {
		console.error('No se pudo calcular el título de la ruta:', error);
		return '';
	}
}

function mensajeTraducido(error) {
	const codigo = error && error.cuerpo && error.cuerpo.code;
	if (codigo && ctx && ctx.textos && typeof ctx.textos.tiene === 'function') {
		const clave = `errores.${codigo}`;
		if (ctx.textos.tiene(clave)) return ctx.t(clave);
	}
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return ctx ? ctx.t('core.error.generico') : 'core.error.generico';
}

function traducirEstaticos() {
	if (!documento || typeof documento.querySelectorAll !== 'function' || !ctx) return;
	for (const nodo of documento.querySelectorAll('[data-i18n]')) {
		nodo.textContent = ctx.t(nodo.getAttribute('data-i18n'));
	}
	for (const nodo of documento.querySelectorAll('[data-i18n-placeholder]')) {
		nodo.setAttribute('placeholder', ctx.t(nodo.getAttribute('data-i18n-placeholder')));
	}
	for (const nodo of documento.querySelectorAll('[data-i18n-aria-label]')) {
		nodo.setAttribute('aria-label', ctx.t(nodo.getAttribute('data-i18n-aria-label')));
	}
	for (const nodo of documento.querySelectorAll('[data-i18n-title]')) {
		nodo.setAttribute('title', ctx.t(nodo.getAttribute('data-i18n-title')));
	}
}

export function aplicarClaseRuta(elemento, claseAnterior, definicion) {
	const clase = definicion && typeof definicion.clase === 'string' ? definicion.clase : '';
	if (claseAnterior && claseAnterior !== clase) elemento.classList.remove(claseAnterior);
	if (clase) elemento.classList.add(clase);
	return clase;
}

function fijarClaseRuta(definicion) {
	claseRutaActual = aplicarClaseRuta(documento.documentElement, claseRutaActual, definicion);
}

function definicionConBuscador(definicion) {
	return !!(definicion && definicion.buscador && typeof definicion.buscador.placeholder === 'string');
}

function moduloDeDefinicion(definicion) {
	return definicion && definicion.modulo ? definicion.modulo : null;
}

let definicionCedida = null;

function salirBuscadorCedido() {
	if (!buscadorCedidoActivo) return;
	buscadorCedidoActivo = false;
	definicionCedida = null;
	if (!armazon) return;
	armazon.fijarPlaceholderBuscador(null);
	armazon.fijarBuscador('');
}

function aplicarBuscadorCedido(definicion) {
	if (definicionConBuscador(definicion)) {
		// De una ruta con buscador propio a otra distinta: el texto de la anterior no vale.
		if (buscadorCedidoActivo && definicionCedida !== definicion && armazon) armazon.fijarBuscador('');
		buscadorCedidoActivo = true;
		definicionCedida = definicion;
		if (armazon) armazon.fijarPlaceholderBuscador(definicion.buscador.placeholder);
		return;
	}
	salirBuscadorCedido();
}

function vistaNoEncontrada(ruta) {
	fijarClaseRuta(null);
	const contenido = documento.getElementById('vista-in');
	const raiz = documento.createElement('div');
	raiz.className = 'vacio';
	const titulo = documento.createElement('div');
	titulo.className = 'vacio-titulo';
	titulo.textContent = ctx.t('core.no_encontrado.titulo');
	const texto = documento.createElement('div');
	texto.className = 'vacio-texto';
	texto.textContent = ctx.t('core.no_encontrado.texto');
	const enlace = documento.createElement('a');
	enlace.className = 'accion';
	enlace.href = '/';
	enlace.textContent = ctx.t('core.no_encontrado.inicio');
	raiz.append(titulo, texto, enlace);
	if (contenido) contenido.replaceChildren(raiz);
	if (armazon) {
		armazon.fijarMigas([{ texto: ctx.t('core.no_encontrado.titulo') }]);
		armazon.fijarControles(null);
	}
	vistaActual = { desmontar() {} };
	ponerTitulo(ctx.t('core.no_encontrado.titulo'));
	marca('bib:ruta-pintada');
}

function vistaError(error) {
	console.error('La vista falló al montar:', error);
	fijarClaseRuta(null);
	const contenido = documento.getElementById('vista-in');
	const raiz = documento.createElement('div');
	raiz.className = 'vacio';
	const titulo = documento.createElement('div');
	titulo.className = 'vacio-titulo';
	titulo.textContent = ctx.t('core.error.titulo');
	const texto = documento.createElement('div');
	texto.className = 'vacio-texto';
	texto.textContent = mensajeTraducido(error);
	const enlace = documento.createElement('a');
	enlace.className = 'accion';
	enlace.href = '/';
	enlace.textContent = ctx.t('core.error.inicio');
	raiz.append(titulo, texto, enlace);
	if (contenido) contenido.replaceChildren(raiz);
	if (armazon) {
		armazon.fijarMigas([{ texto: ctx.t('core.error.titulo') }]);
		armazon.fijarControles(null);
	}
	vistaActual = { desmontar() {} };
	ponerTitulo(ctx.t('core.error.titulo'));
	marca('bib:ruta-pintada');
}

function alCambiarRuta(ruta, opciones = {}) {
	rutaActual = ruta;
	if (marcaWebNueva && !opciones.inicial && !opciones.reemplazo && !navegacionWebEnCurso) {
		if (prepararRecargaWeb()) {
			globalThis.location.assign(globalThis.location.pathname + globalThis.location.search);
			return;
		}
	}
	if (vistaReproductor) {
		vistaReproductor.destruir();
		vistaReproductor = null;
		vistaActual = null;
	}
	{
		const app = documento.getElementById('app');
		if (app) {
			app.inert = false;
			app.removeAttribute('aria-hidden');
		}
	}
	if (ruta.nombre === 'inicio') {
		const entrada = entradaDeModo(modo);
		if (entrada) {
			rutas.navegar(entrada, {
				reemplazar: true,
				estado: { scroll: 0, foco: null },
			});
			return;
		}
		if (vistaActual && vistaActual.desmontar) vistaActual.desmontar();
		vistaActual = null;
		const contenido = documento.getElementById('vista-in');
		if (contenido) contenido.replaceChildren();
		fijarClaseRuta(null);
		armazon.marcarRuta(ruta, { modulo: null, definicion: null });
		aplicarBuscadorCedido(null);
		armazon.fijarBuscador('');
		armazon.fijarMigas([{ texto: ctx.t('core.nav.bibliotecas') }]);
		armazon.fijarControles(null);
		const vacio = documento.createElement('div');
		vacio.className = 'vacio';
		const titulo = documento.createElement('div');
		titulo.className = 'vacio-titulo';
		titulo.textContent = ctx.t('core.inicio.vacio_titulo');
		const texto = documento.createElement('div');
		texto.className = 'vacio-texto';
		texto.textContent = ctx.t('core.inicio.vacio_texto');
		vacio.append(titulo, texto);
		if (contenido) contenido.appendChild(vacio);
		documento.title = 'lauds';
		marca('bib:ruta-pintada');
		return;
	}

	const vistaEl = documento.getElementById('vista');
	const contenido = documento.getElementById('vista-in');
	const estado = opciones && opciones.estado ? opciones.estado : {};
	const restaurar = !!(opciones && (opciones.pop || opciones.inicial));
	const vistaPrevia = vistaActual && vistaActual.vista;
	const definicionEntrante = ultimaDefinicion
		&& enrutador && enrutador.rutas.includes(ultimaDefinicion)
		? ultimaDefinicion
		: null;

	if (!opciones.remontar
		&& ruta.nombre === 'buscar'
		&& vistaPrevia
		&& typeof vistaPrevia.actualizarBusqueda === 'function') {
		const definicion = definicionEntrante || (vistaActual && vistaActual.definicion) || null;
		fijarClaseRuta(definicion);
		armazon.marcarRuta(ruta, { modulo: moduloDeDefinicion(definicion), definicion });
		aplicarBuscadorCedido(definicion);
		if (!definicionConBuscador(definicion)) armazon.fijarBuscador(ruta.q || '');
		vistaPrevia.actualizarBusqueda(ruta.q || '');
		ponerTitulo(tituloDeRuta(ruta));
		if (restaurar && vistaEl) {
			if (Number.isFinite(estado.scroll)) vistaEl.scrollTop = estado.scroll;
			restaurarFoco(estado.foco);
		}
		if (armazon.top && vistaEl) {
			armazon.top.classList.toggle('pegado', vistaEl.scrollTop > 0);
		}
		marca('bib:ruta-pintada');
		return;
	}
	if (!opciones.remontar
		&& ruta.nombre === 'persona'
		&& vistaPrevia
		&& vistaPrevia.id === ruta.id
		&& typeof vistaPrevia.actualizarRuta === 'function') {
		const definicion = definicionEntrante || (vistaActual && vistaActual.definicion) || null;
		fijarClaseRuta(definicion);
		armazon.marcarRuta(ruta, { modulo: moduloDeDefinicion(definicion), definicion });
		aplicarBuscadorCedido(definicion);
		if (!definicionConBuscador(definicion)) armazon.fijarBuscador('');
		vistaPrevia.actualizarRuta(ruta, opciones);
		ponerTitulo(vistaPrevia.nombrePersona || ruta.id);
		if (restaurar && vistaEl) {
			if (Number.isFinite(estado.scroll)) vistaEl.scrollTop = estado.scroll;
			restaurarFoco(estado.foco);
		}
		if (armazon.top && vistaEl) {
			armazon.top.classList.toggle('pegado', vistaEl.scrollTop > 0);
		}
		marca('bib:ruta-pintada');
		return;
	}
	if (!opciones.remontar
		&& definicionEntrante
		&& vistaActual
		&& vistaActual.definicion === definicionEntrante
		&& vistaPrevia
		&& typeof vistaPrevia.actualizarRuta === 'function') {
		fijarClaseRuta(definicionEntrante);
		armazon.marcarRuta(ruta, {
			modulo: moduloDeDefinicion(definicionEntrante),
			definicion: definicionEntrante,
		});
		aplicarBuscadorCedido(definicionEntrante);
		if (!definicionConBuscador(definicionEntrante)) {
			armazon.fijarBuscador(ruta.nombre === 'buscar' ? (ruta.q || '') : '');
		}
		aplicarTamanoDeModo();
		vistaPrevia.actualizarRuta(ruta, opciones);
		ponerTitulo(tituloDeRuta(ruta));
		if (restaurar && vistaEl) {
			if (Number.isFinite(estado.scroll)) vistaEl.scrollTop = estado.scroll;
			restaurarFoco(estado.foco);
		}
		if (armazon.top && vistaEl) {
			armazon.top.classList.toggle('pegado', vistaEl.scrollTop > 0);
		}
		marca('bib:ruta-pintada');
		return;
	}

	if (vistaActual && typeof vistaActual.desmontar === 'function') vistaActual.desmontar();
	vistaActual = null;
	if (contenido) contenido.replaceChildren();

	let definicion = definicionEntrante;
	if (!definicion) {
		if (ruta.nombre !== 'desconocida') {
			const encontrada = enrutador ? enrutador.resolver(globalThis.location.pathname, globalThis.location.search) : null;
			if (encontrada) {
				ultimaDefinicion = encontrada.definicion;
				alCambiarRuta(encontrada.ruta, opciones);
				return;
			}
		}
		fijarClaseRuta(null);
		armazon.marcarRuta(ruta, { modulo: null, definicion: null });
		aplicarBuscadorCedido(null);
		armazon.fijarBuscador(ruta.nombre === 'buscar' ? (ruta.q || '') : '');
		vistaNoEncontrada(ruta);
		return;
	}
	fijarClaseRuta(definicion);
	armazon.marcarRuta(ruta, { modulo: moduloDeDefinicion(definicion), definicion });
	aplicarBuscadorCedido(definicion);
	if (!definicionConBuscador(definicion)) {
		armazon.fijarBuscador(ruta.nombre === 'buscar' ? (ruta.q || '') : '');
	}

	if (vistaEl) {
		vistaEl.scrollTop = restaurar && Number.isFinite(estado.scroll) ? estado.scroll : 0;
	}
	ctx.esPop = restaurar;
	ctx.scrollHistorial = restaurar && Number.isFinite(estado.scroll) ? estado.scroll : null;
	aplicarTamanoDeModo();
	ctx.dpr = globalThis.devicePixelRatio && globalThis.devicePixelRatio > 0
		? globalThis.devicePixelRatio
		: 1;
	ctx.api = api;
	ctx.armazon = armazon;
	ctx.vistaEl = vistaEl;
	ctx.documento = documento;
	ctx.almacen = almacen;
	if (ruta.nombre === 'ver') {
		const app = documento.getElementById('app');
		if (app) {
			app.inert = true;
			app.setAttribute('aria-hidden', 'true');
		}
	}
	let resultado;
	try {
		resultado = definicion.montar(contenido, ruta, ctx);
	} catch (error) {
		aplicarBuscadorCedido(null);
		armazon.marcarRuta(ruta, { modulo: null, definicion: null });
		vistaError(error);
		return;
	}
	if (resultado && typeof resultado.then === 'function') {
		resultado.catch((error) => {
			// Un rechazo tardío de una ruta que ya no está montada no toca la actual.
			if (rutaActual !== ruta) return;
			aplicarBuscadorCedido(null);
			armazon.marcarRuta(ruta, { modulo: null, definicion: null });
			vistaError(error);
		});
	}
	let desmontar = () => {};
	if (typeof resultado === 'function') {
		desmontar = resultado;
	} else if (resultado && typeof resultado.desmontar === 'function') {
		desmontar = () => resultado.desmontar();
	} else if (resultado && typeof resultado.destruir === 'function') {
		desmontar = () => resultado.destruir();
	}
	const vista = resultado && resultado.vista ? resultado.vista : (resultado && typeof resultado === 'object' ? resultado : null);
	vistaActual = { desmontar, vista, definicion };
	if (ruta.nombre === 'ver') {
		vistaReproductor = resultado && typeof resultado.destruir === 'function'
			? resultado
			: { destruir: desmontar };
	}
	if (ruta.nombre === 'biblioteca') {
		// La de música no se recuerda: al volver a vídeo se perdería la que se estaba viendo.
		const biblioteca = almacen.bibliotecas().find((entrada) => String(entrada.id) === String(ruta.id));
		if (!biblioteca || !esTipoMusica(biblioteca.tipo)) guardarUltimaBiblioteca(ruta.id);
		programarInstantanea();
	}
	ponerTitulo(tituloDeRuta(ruta));
	if (restaurar) restaurarFoco(estado.foco);
	if (armazon.top && vistaEl) {
		armazon.top.classList.toggle('pegado', vistaEl.scrollTop > 0);
	}
	if (ruta.nombre !== 'desconocida') marca('bib:ruta-pintada');
}

function alBuscar(texto, opciones = {}) {
	const empujar = !!(opciones && opciones.empujar);
	if (!almacen) return;
	const ruta = rutas ? rutas.rutaActual : null;
	const actual = ruta || (globalThis.location ? {
		nombre: globalThis.location.pathname === '/buscar' ? 'buscar' : '',
		q: new URLSearchParams(globalThis.location.search).get('q') || '',
	} : null);
	if (empujar) {
		if (!texto) return;
		if (busquedaFijada) return;
		if (actual && actual.nombre === 'buscar' && actual.q === texto) return;
		busquedaFijada = true;
		navegarUrl(rutaBuscar(texto));
		return;
	}
	if (actual && actual.nombre === 'buscar' && actual.q === texto) return;
	if (!texto && (!actual || actual.nombre !== 'buscar')) return;
	busquedaFijada = false;
	if (actual && actual.nombre === 'buscar') {
		navegarUrl(rutaBuscar(texto), { reemplazar: true });
	} else {
		navegarUrl(rutaBuscar(texto));
	}
}

function alCambiarTamano(valor) {
	tamano = valor;
	tamanos[modo] = valor;
	ctx.tamano = valor;
	guardarTamano(modo, valor);
	const vista = vistaActual && vistaActual.vista;
	if (vista && typeof vista.cambiarTamano === 'function') vista.cambiarTamano(valor);
}

// Se aplica al pintar la ruta, no al pulsar la pieza: la vista saliente no debe dar un salto.
function aplicarTamanoDeModo() {
	tamano = tamanos[modo];
	ctx.tamano = tamano;
	armazon.fijarTamano(tamano);
}

// La vista ya está montada: se resolvió el modo de una ruta pendiente, o se cambió sin salir de la página.
function alResolverModo() {
	aplicarTamanoDeModo();
	const vista = vistaActual && vistaActual.vista;
	if (vista && typeof vista.cambiarTamano === 'function') vista.cambiarTamano(tamano);
}

function alCambiarModo(valor) {
	if (valor !== 'video' && valor !== 'musica') return;
	modo = valor;
	guardarModo(valor);
}

function existePagina(ruta) {
	if (ruta === RUTA_ESTADISTICAS_MUSICA && !armazon.hayEstadisticasMusica()) return false;
	return !!(enrutador && enrutador.resolver(ruta));
}

// Al cambiar de modo se sigue en la misma página, o en su pareja; si no la hay, a la entrada del modo.
function alElegirModo(valor) {
	const { pathname } = globalThis.location;
	const destino = paginaEnModo(pathname, valor, existePagina) || entradaDeModo(valor);
	if (!destino) return;
	if (destino === pathname) alResolverModo();
	else navegarUrl(destino);
}

// Lo elegido en una galería se guarda para la próxima vez que se entre en ella.
function elegirGaleria(cambios) {
	if (!rutas) return;
	const ruta = rutas.rutaActual;
	if (ruta.nombre !== 'biblioteca') return;
	const elegida = { vista: ruta.vista, orden: ruta.orden, desc: ruta.desc, ...cambios };
	guardarGaleria(ruta.id, elegida);
	navegarUrl(rutaBiblioteca(ruta.id, elegida));
}

function alCambiarVista(vista) {
	elegirGaleria({ vista });
}

function alCambiarOrden(orden, desc) {
	elegirGaleria({ orden, desc });
}

// Desde que alguien toca algo, recargar solo se hace al navegar: podría perder lo que hace.
function vigilarInteraccion() {
	for (const tipo of ['pointerdown', 'keydown', 'wheel']) {
		globalThis.addEventListener(tipo, () => { hayInteraccion = true; }, { capture: true, once: true, passive: true });
	}
}

// El navegador avisa así de que deja para el fotograma siguiente una medida de
// ResizeObserver; pasa al cambiar el tamaño de la ventana y no es un fallo.
export function esAvisoDeMedida(evento) {
	return !evento.error && /^ResizeObserver loop/.test(evento.message || '');
}

function instalarErrores() {
	window.addEventListener('error', (evento) => {
		if (esAvisoDeMedida(evento)) return;
		const mensaje = evento && evento.error && evento.error.message
			? evento.error.message
			: ((evento && evento.message) || (ctx ? ctx.t('core.error.desconocido') : 'core.error.desconocido'));
		console.error('Error de interfaz:', evento.error || mensaje);
		const texto = ctx
			? ctx.t('core.error.interfaz', { mensaje })
			: 'core.error.interfaz';
		tostar(texto, true);
	});
	window.addEventListener('unhandledrejection', (evento) => {
		const razon = evento && evento.reason;
		const mensaje = razon && razon.message ? razon.message : String(razon);
		console.error('Promesa rechazada sin capturar:', razon);
		const texto = ctx
			? ctx.t('core.error.interfaz', { mensaje })
			: 'core.error.interfaz';
		tostar(texto, true);
	});
}

function instalarAtajos() {
	if (atajosInstalados) return;
	atajosInstalados = true;
	window.addEventListener('keydown', (evento) => {
		const objetivo = evento.target;
		const escribiendo = objetivo && (
			objetivo.tagName === 'INPUT'
			|| objetivo.tagName === 'TEXTAREA'
			|| objetivo.tagName === 'SELECT'
			|| objetivo.isContentEditable
		);
		if (evento.key === '/' && !escribiendo) {
			evento.preventDefault();
			if (armazon) armazon.enfocarBuscador();
			return;
		}
		if (evento.key === 'Escape') {
			if (armazon && armazon.cerrarCapas()) {
				evento.preventDefault();
				return;
			}
		}
		if (evento.altKey && !evento.ctrlKey && !evento.metaKey) {
			if (evento.key === 'ArrowLeft') {
				evento.preventDefault();
				rutas.atras();
			} else if (evento.key === 'ArrowRight') {
				evento.preventDefault();
				rutas.adelante();
			}
		}
	});
	window.addEventListener('mouseup', (evento) => {
		if (evento.button === 3) {
			evento.preventDefault();
			rutas.atras();
		} else if (evento.button === 4) {
			evento.preventDefault();
			rutas.adelante();
		}
	});
}

// La ventana de carga de la app (escritorio/carga.go) espera este aviso para dejar
// ver el programa. También vale con error: hay que poder leerlo.
function avisarCargada() {
	documento.documentElement.dataset.carga = 'lista';
}

// Se espera a la carga del módulo inicial (`cargado`, Música) y a la de su vista
// (`cargada`, el Inicio de vídeo), si las tienen.
async function avisarAlCargar() {
	const id = moduloDeDefinicion(vistaActual && vistaActual.definicion);
	const modulo = modulosCargados.find((entrada) => entrada.id === id);
	try {
		if (modulo && typeof modulo.definicion.cargado === 'function') await modulo.definicion.cargado();
		if (vistaActual && vistaActual.vista) await vistaActual.vista.cargada;
	} finally {
		avisarCargada();
	}
}

function mostrarErrorArranque(error) {
	avisarCargada();
	console.error('No se pudo abrir el almacén:', error);
	quitarInstantanea(documento);
	const arranque = documento.getElementById('arranque');
	if (!arranque) return;
	arranque.hidden = false;
	arranque.replaceChildren();
	const caja = documento.createElement('div');
	caja.className = 'arranque-in';
	const mensaje = documento.createElement('p');
	mensaje.className = 'arranque-error';
	mensaje.textContent = ctx ? ctx.t('core.error.arranque_mensaje') : 'core.error.arranque_mensaje';
	const boton = documento.createElement('button');
	boton.type = 'button';
	boton.className = 'btn primary';
	boton.textContent = ctx ? ctx.t('core.error.reintentar') : 'core.error.reintentar';
	boton.addEventListener('click', () => {
		arranque.hidden = true;
		arrancar();
	});
	const detalle = error && error.message ? String(error.message) : '';
	if (detalle) {
		const motivo = documento.createElement('p');
		motivo.className = 'arranque-error';
		motivo.textContent = detalle;
		caja.append(mensaje, motivo, boton);
	} else {
		caja.append(mensaje, boton);
	}
	arranque.appendChild(caja);
}

function elegirIdioma(preferido, disponibles) {
	const lista = Array.isArray(disponibles) ? disponibles : [];
	const normalizar = (codigo) => String(codigo || '').trim().toLowerCase();
	const buscar = (codigo) => {
		if (!codigo) return null;
		const bajo = normalizar(codigo);
		const exacto = lista.find((item) => normalizar(item.code) === bajo);
		if (exacto) return exacto.code;
		const base = bajo.split('-')[0];
		const porBase = lista.find((item) => {
			const codigoItem = normalizar(item.code);
			return codigoItem === base || codigoItem.split('-')[0] === base;
		});
		return porBase ? porBase.code : null;
	};
	if (preferido) {
		const encontrado = buscar(preferido);
		if (encontrado) return encontrado;
	}
	const navegador = globalThis.navigator || {};
	const preferencias = Array.isArray(navegador.languages) && navegador.languages.length
		? navegador.languages
		: (navegador.language ? [navegador.language] : []);
	for (const codigo of preferencias) {
		const encontrado = buscar(codigo);
		if (encontrado) return encontrado;
	}
	const ingles = lista.find((item) => normalizar(item.code) === 'en');
	return ingles ? ingles.code : 'en';
}

// estricto: un fallo que no sea 404 se lanza (para no sustituir textos buenos por vacíos).
async function pedirPaquetesDeTexto(codigo, ids, { estricto = false } = {}) {
	const salida = {};
	const tareas = ids.map(async (id) => {
		try {
			const datos = await api.peticion(`/api/core/i18n/${encodeURIComponent(codigo)}/${encodeURIComponent(id)}`);
			if (datos && typeof datos === 'object') Object.assign(salida, datos);
		} catch (error) {
			if (error && error.status === 404) return;
			if (estricto) throw error;
			console.warn(`No se pudieron leer los textos de ${codigo}/${id}:`, error);
		}
	});
	await Promise.all(tareas);
	return salida;
}

function crearContexto(idioma, listaIdiomas) {
	const contexto = {
		idioma,
		idiomas: listaIdiomas,
		t: (clave, parametros) => textos.t(clave, parametros),
		formato: crearFormato(idioma),
		api: null,
		almacen: null,
		armazon: null,
		vistaEl: null,
		documento,
		tamano,
		dpr: globalThis.devicePixelRatio && globalThis.devicePixelRatio > 0 ? globalThis.devicePixelRatio : 1,
		esPop: false,
		scrollHistorial: null,
		textos,
		navegar: (url, opciones) => navegarUrl(url, opciones),
		tostar,
		huecos: null,
		alCambiarIdioma(fn) {
			if (typeof fn !== 'function') return () => {};
			suscriptoresIdioma.add(fn);
			return () => suscriptoresIdioma.delete(fn);
		},
		cambiarIdioma: (codigo) => cambiarIdioma(codigo),
	};
	contexto.huecos = crearHuecos(() => contexto);
	return contexto;
}

function opcionesCore(contenedor, ruta) {
	return {
		almacen,
		ruta,
		vistaEl: documento.getElementById('vista'),
		contenidoEl: contenedor,
		armazon,
		navegar: (url, opciones) => navegarUrl(url, opciones),
		api,
		dpr: globalThis.devicePixelRatio && globalThis.devicePixelRatio > 0 ? globalThis.devicePixelRatio : 1,
		tamano,
		tostar,
		ctx,
	};
}

function envolverCore(vista) {
	const desmontar = () => {
		if (vista && typeof vista.desmontar === 'function') vista.desmontar();
	};
	desmontar.vista = vista;
	return desmontar;
}

function rutasDelArmazon() {
	return [
		{
			nombre: 'inicio',
			analizar(pathname) {
				const ruta = String(pathname || '/');
				return ruta === '/' || ruta === '' ? { nombre: 'inicio' } : null;
			},
			montar() {},
			titulo() {
				return ctx.t('core.nav.bibliotecas');
			},
		},
		{
			nombre: 'estado',
			analizar(pathname) {
				const ruta = String(pathname || '/');
				return ruta === '/estado' || ruta === '/estado/' ? { nombre: 'estado' } : null;
			},
			montar(contenedor, ruta) {
				return envolverCore(montarEstado(opcionesCore(contenedor, ruta)));
			},
			titulo() {
				return ctx.t('core.estado.titulo');
			},
		},
		{
			nombre: 'ajustes',
			analizar(pathname) {
				const ruta = String(pathname || '/');
				return ruta === '/ajustes' || ruta === '/ajustes/' ? { nombre: 'ajustes' } : null;
			},
			montar(contenedor, ruta) {
				if (armazon) {
					armazon.fijarMigas([{ texto: ctx.t('core.ajustes.titulo') }]);
					armazon.fijarControles(null);
				}
				const vista = montarAjustes({ contenedor, ruta, ctx });
				return envolverCore(vista);
			},
			titulo() {
				return ctx.t('core.ajustes.titulo');
			},
		},
	];
}

function analizarRutaShell(pathname, search) {
	const encontrada = enrutador ? enrutador.resolver(pathname, search || '') : null;
	if (encontrada) {
		ultimaDefinicion = encontrada.definicion;
		return encontrada.ruta;
	}
	ultimaDefinicion = null;
	return { nombre: 'desconocida', ruta: String(pathname || '/') };
}

async function cargarTextosDeIdioma(codigo) {
	const ids = ['core', ...modulosCargados.map((modulo) => modulo.id)];
	const propio = await pedirPaquetesDeTexto(codigo, ids, { estricto: true });
	if (codigo === 'en') return { propio, ingles: propio };
	const ingles = await pedirPaquetesDeTexto('en', ids, { estricto: true });
	return { propio, ingles };
}

async function cambiarIdioma(codigo) {
	const nuevo = String(codigo || '');
	if (!nuevo) return;
	const { propio, ingles } = await cargarTextosDeIdioma(nuevo);
	textos.fijarIdioma(nuevo, { textos: propio, ingles });
	idiomaActual = nuevo;
	formato = crearFormato(nuevo);
	ctx.idioma = nuevo;
	ctx.t = (clave, parametros) => textos.t(clave, parametros);
	ctx.formato = formato;
	traducirEstaticos();
	const fichaIdioma = idiomas.find((item) => item.code === nuevo);
	if (documento && documento.documentElement) {
		documento.documentElement.lang = nuevo;
		documento.documentElement.dir = (fichaIdioma && fichaIdioma.dir) || 'ltr';
	}
	const vistaEl = documento.getElementById('vista');
	const scroll = vistaEl ? vistaEl.scrollTop : 0;
	const foco = leerFoco();
	if (rutaActual) {
		alCambiarRuta(rutaActual, {
			inicial: true,
			estado: { scroll, foco },
			remontar: true,
		});
	}
	if (armazon) armazon.refrescarTextos();
	for (const fn of [...suscriptoresIdioma]) {
		try {
			fn(nuevo);
		} catch (error) {
			console.error('Un suscriptor del cambio de idioma falló:', error);
		}
	}
}

async function cargarConfiguracionInicial() {
	let ajustes = { language: '' };
	let listaIdiomas = IDIOMAS_POR_DEFECTO;
	let respuestaModulos = { modules: [] };
	try {
		ajustes = (await api.peticion('/api/core/settings')) || { language: '' };
	} catch (error) {
		console.warn('No se pudieron leer los ajustes del núcleo:', error);
	}
	try {
		const datos = await api.peticion('/api/core/i18n');
		if (Array.isArray(datos)) {
			listaIdiomas = datos.map((item) => ({
				...item,
				complete: item.complete ?? item.completo ?? item.Complete,
			}));
		}
	} catch (error) {
		console.warn('No se pudieron leer los idiomas del núcleo:', error);
		listaIdiomas = IDIOMAS_POR_DEFECTO;
	}
	try {
		respuestaModulos = (await api.peticion('/api/core/modules')) || { modules: [] };
	} catch (error) {
		console.error('No se pudieron leer los módulos del núcleo:', error);
	}
	return { ajustes, listaIdiomas, respuestaModulos };
}

export function montarZonasPersistentesEn(persistente, modulos, contexto, documentoActual, alError) {
	if (!persistente) return;
	const registrarError = typeof alError === 'function' ? alError : (...argumentos) => console.error(...argumentos);
	for (const { id, definicion } of modulos || []) {
		if (!definicion || typeof definicion.persistente !== 'function') continue;
		const contenedor = documentoActual.createElement('div');
		contenedor.className = 'zona-modulo';
		contenedor.dataset.modulo = id;
		if (typeof contenedor.setAttribute === 'function') {
			contenedor.setAttribute('data-modulo', id);
		}
		persistente.appendChild(contenedor);
		try {
			const resultado = definicion.persistente(contenedor, contexto);
			if (resultado && typeof resultado.then === 'function') {
				resultado.catch((error) => {
					registrarError(`El módulo ${id} falló al montar su zona persistente:`, error);
				});
			}
		} catch (error) {
			registrarError(`El módulo ${id} falló al montar su zona persistente:`, error);
		}
	}
}

function montarZonasPersistentes() {
	montarZonasPersistentesEn(
		documento.getElementById('persistente'),
		modulosCargados,
		ctx,
		documento,
		(...argumentos) => console.error(...argumentos),
	);
}

// La vidriera del título abre el «Acerca de» del módulo que lo traiga.
function montarAcerca() {
	const modulo = modulosCargados.find(({ definicion }) => definicion && typeof definicion.acerca === 'function');
	if (!modulo) return;
	const boton = montarVidriera(documento, {
		etiqueta: ctx.t('core.vidriera.acerca'),
		alPulsar: (boton) => {
			Promise.resolve(modulo.definicion.acerca(boton)).catch((error) => {
				console.error('No se pudo abrir «Acerca de»:', error);
			});
		},
	});
	if (boton) ctx.alCambiarIdioma(() => boton.setAttribute('aria-label', ctx.t('core.vidriera.acerca')));
}

async function arrancar() {
	vigilarApariencia();
	documento.documentElement.style.setProperty('--tam-tarjeta', `${tamano}px`);
	claseRutaActual = '';
	buscadorCedidoActivo = false;
	tostadaRetenidaMostrada = false;
	navegacionWebEnCurso = false;
	almacen = null;
	vistaActual = null;
	vistaReproductor = null;
	rutas = null;
	armazon = null;
	enrutador = null;
	modulosCargados = [];
	api = crearApi();
	const { ajustes, listaIdiomas, respuestaModulos } = await cargarConfiguracionInicial();
	idiomas = listaIdiomas;
	idiomaActual = elegirIdioma(ajustes && ajustes.language, idiomas);
	const modulosNormalizados = normalizarModulos(respuestaModulos);
	const listaWeb = seleccionarModulosWeb(modulosNormalizados);
	const idsTexto = ['core', ...listaWeb.map((entrada) => entrada.id)];
	const propio = await pedirPaquetesDeTexto(idiomaActual, idsTexto);
	const ingles = idiomaActual === 'en' ? propio : await pedirPaquetesDeTexto('en', idsTexto);
	textos = crearTextos({ idioma: idiomaActual, textos: propio, ingles });
	formato = crearFormato(idiomaActual);
	ctx = crearContexto(idiomaActual, idiomas);
	traducirEstaticos();
	ctx.api = api;
	ctx.almacen = null;
	ctx.FuenteEventos = FuenteCompartida;
	const resultado = await cargarModulos({ lista: listaWeb, ctx });
	modulosCargados = resultado.modulos;
	for (const aporte of resultado.aportaciones) {
		ctx.huecos.registrar(aporte.modulo, aporte.aportaciones);
	}
	almacen = ctx.almacen || null;
	if (!almacen) {
		const aviso = resultado.avisos.find((item) => item.id === 'biblioteca');
		mostrarErrorArranque(new Error(aviso ? aviso.mensaje : (ctx ? ctx.t('core.error.catalogo') : 'core.error.catalogo')));
		return;
	}
	const fichaIdioma = idiomas.find((item) => item.code === idiomaActual);
	if (documento && documento.documentElement) {
		documento.documentElement.lang = idiomaActual;
		documento.documentElement.dir = (fichaIdioma && fichaIdioma.dir) || 'ltr';
	}
	enrutador = new Enrutador([...rutasDelArmazon(), ...resultado.rutas]);
	const app = documento.getElementById('app');
	const arranque = documento.getElementById('arranque');
	if (arranque) arranque.hidden = true;
	if (app) app.hidden = false;
	rutas = new Rutas({
		analizar: analizarRutaShell,
		alCambiar: (ruta, opciones) => alCambiarRuta(ruta, opciones),
		leerEstado: () => ({
			scroll: documento.getElementById('vista').scrollTop,
			foco: leerFoco(),
		}),
	});
	const menus = [
		...resultado.menus,
		{ clave: 'core.menu.ajustes', ruta: '/ajustes', icono: 'ajustes', orden: 90 },
		...menuEstadisticas(),
	];
	armazon = new Armazon({
		almacen,
		rutas,
		resuelve: (ruta) => !!(enrutador && enrutador.resolver(ruta)),
		ctx,
		alBuscar,
		alCambiarTamano,
		alCambiarVista,
		alCambiarOrden,
		alCambiarModo,
		alResolverModo,
		alElegirModo,
		tamanoInicial: tamano,
		modoInicial: modo,
		rutaInicioVideo: hayInicioVideo() ? RUTA_VIDEO : '',
		menus,
		t: (clave, parametros) => ctx.t(clave, parametros),
		avisos: resultado.avisos,
	});
	ctx.armazon = armazon;
	ctx.api = api;
	ctx.almacen = almacen;
	ctx.vistaEl = documento.getElementById('vista');
	armazon.montar();
	montarZonasPersistentes();
	montarAcerca();
	instalarAtajos();
	rutas.iniciar();
	quitarInstantanea(documento);
	avisarAlCargar().catch((error) => console.error('La carga del módulo inicial falló:', error));
	globalThis.addEventListener('pagehide', guardarInstantaneaActual);
	api.candidatos({ limit: 1 })
		.then((respuesta) => {
			if (respuesta && Number.isFinite(Number(respuesta.total))) {
				armazon.fijarRecuentoCompresion(Number(respuesta.total));
			}
		})
		.catch((error) => {
			console.error('No se pudo obtener el recuento de compresión:', error);
		});
	if (globalThis.EventSource) {
		try {
			esWeb = new FuenteCompartida('/api/biblioteca/sync/events');
			const vigilarWeb = crearVigilanteWeb({
				version: versionDePagina(globalThis.performance),
				sesion: globalThis.sessionStorage,
				puedeRecargar: () => !hayInteraccion && !algunaRetieneRecarga(),
				marcar: () => { marcaWebNueva = true; },
				recargar: () => globalThis.location.reload(),
			});
			esWeb.addEventListener('web', (evento) => vigilarWeb(evento.data));
		} catch (error) {
			console.warn('No se pudo abrir el evento de la web nueva:', error);
			esWeb = null;
		}
	}
	let temporizadorGuardado = null;
	const vistaEl = documento.getElementById('vista');
	if (vistaEl) {
		vistaEl.addEventListener('scroll', () => {
			if (temporizadorGuardado) clearTimeout(temporizadorGuardado);
			temporizadorGuardado = setTimeout(() => {
				temporizadorGuardado = null;
				if (rutas) rutas.guardarEstadoActual();
			}, 150);
		}, { passive: true });
	}
}

if (typeof document !== 'undefined' && document.getElementById && document.getElementById('app')) {
	vigilarInteraccion();
	arrancar().catch(mostrarErrorArranque);
}
