// Almacén en memoria del catálogo: carga, consultas síncronas y actualización en caliente.
import { fnv32a, normalizar } from './normalizar.js';
import { buscarEnBibliotecas } from './buscar.js';
import {
	agregarFilasBusqueda,
	crearClavesOrden,
	crearIndiceBusquedaVacio,
	construirIndiceHijos,
	ordenarElementosPor,
	ordenarFilas,
} from './indices.js';
import {
	borrarManifiesto,
	descodificarPaquete,
	guardarManifiesto,
	leerManifiestoGuardado,
	pedirJsonCine,
	pedirManifiesto,
	pedirPaquete,
} from './paquetes.js';
import { trocear } from './troceo.js';

const VACIO = Object.freeze([]);
const SONDEO_POR_DEFECTO = 60000;
const ANCHOS_POR_DEFECTO = Object.freeze([240, 480]);
const MAXIMO_CREDITOS_EN_MEMORIA = 8;
const MAXIMO_REPARTO_COMPLETO_EN_MEMORIA = 20;
const REINTENTAR = Symbol('reintentar');
const ABANDONAR = Symbol('abandonar');

export class ErrorAlmacen extends Error {
	constructor(mensaje, tipo = 'red', status) {
		super(mensaje);
		this.name = 'ErrorAlmacen';
		this.tipo = tipo;
		if (status !== undefined) this.status = status;
	}
}

function mensajeError(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function comoErrorAlmacen(error) {
	if (error instanceof ErrorAlmacen) return error;
	const status = error && typeof error.status === 'number' ? error.status : undefined;
	let tipo = 'red';
	if (status === 404 || (error && error.tipo === 'no-existe')) tipo = 'no-existe';
	else if (error && error.tipo === 'roto') tipo = 'roto';
	return new ErrorAlmacen(mensajeError(error), tipo, status);
}

function crearEstadoBiblioteca(meta) {
	const normalizada = {
		...meta,
		top: Array.isArray(meta.top) ? meta.top : [],
		children: Array.isArray(meta.children) ? meta.children : [],
		details: Array.isArray(meta.details) ? meta.details : [],
	};
	return {
		meta: normalizada,
		cubosTop: new Array(normalizada.top.length).fill(null),
		cubosHijos: new Array(normalizada.children.length).fill(null),
		cubosFichas: new Array(normalizada.details.length).fill(null),
		filasArriba: [],
		clavesOrden: [],
		ordenesGuardados: new Map(),
		busqueda: crearIndiceBusquedaVacio(),
	};
}

async function construirMapaFilas(filas) {
	const mapa = new Map();
	await trocear(filas, (fila) => {
		mapa.set(fila.id, fila);
	});
	return mapa;
}

async function prepararCubo(hash, filas, conHijos) {
	const porId = await construirMapaFilas(filas);
	const hijosPorPadre = conHijos ? await construirIndiceHijos(filas) : null;
	return { hash, filas, porId, hijosPorPadre };
}

// Respuesta adelantada por el guion de index.html para este paquete, o null. Se entrega una sola vez.
function tomarPrecarga(hash) {
	const precarga = globalThis.__bibPrecarga;
	if (!(precarga instanceof Map) || !precarga.has(hash)) return null;
	const respuesta = precarga.get(hash);
	precarga.delete(hash);
	return respuesta;
}

function buscarFilaEnBiblioteca(biblioteca, id) {
	for (const cubo of biblioteca.cubosTop) {
		if (!cubo) continue;
		const fila = cubo.porId.get(id);
		if (fila !== undefined) return fila;
	}
	for (const cubo of biblioteca.cubosHijos) {
		if (!cubo) continue;
		const fila = cubo.porId.get(id);
		if (fila !== undefined) return fila;
	}
	return null;
}

function crearBuscadorFilas(biblioteca) {
	return (id) => buscarFilaEnBiblioteca(biblioteca, id);
}

async function prepararDerivadosBiblioteca(biblioteca) {
	const filasArriba = [];
	for (const cubo of biblioteca.cubosTop) {
		if (!cubo) continue;
		for (const fila of cubo.filas) filasArriba.push(fila);
	}
	biblioteca.filasArriba = filasArriba;
	biblioteca.clavesOrden = await crearClavesOrden(filasArriba);
	biblioteca.ordenesGuardados.clear();
	const filasBusqueda = filasArriba.slice();
	for (const cubo of biblioteca.cubosHijos) {
		if (!cubo) continue;
		for (const fila of cubo.filas) filasBusqueda.push(fila);
	}
	biblioteca.busqueda = await agregarFilasBusqueda(
		crearIndiceBusquedaVacio(),
		filasBusqueda,
		crearBuscadorFilas(biblioteca),
	);
}

function mismasRefs(a, b) {
	const aa = Array.isArray(a) ? a : [];
	const bb = Array.isArray(b) ? b : [];
	if (aa.length !== bb.length) return false;
	for (let i = 0; i < aa.length; i++) {
		if (!aa[i] || !bb[i] || aa[i].hash !== bb[i].hash) return false;
	}
	return true;
}

function mismasCuentas(a, b) {
	const aa = a && typeof a === 'object' ? a : {};
	const bb = b && typeof b === 'object' ? b : {};
	const clavesA = Object.keys(aa);
	const clavesB = Object.keys(bb);
	if (clavesA.length !== clavesB.length) return false;
	for (const clave of clavesA) {
		if (aa[clave] !== bb[clave]) return false;
	}
	return true;
}

function mismaBiblioteca(a, b) {
	if (!a || !b) return false;
	return a.id === b.id
		&& a.name === b.name
		&& a.kind === b.kind
		&& a.size === b.size
		&& mismasCuentas(a.counts, b.counts)
		&& mismasRefs(a.top, b.top)
		&& mismasRefs(a.children, b.children)
		&& mismasRefs(a.details, b.details);
}

function valoresIguales(a, b) {
	if (a === b) return true;
	if (a === null || a === undefined || b === null || b === undefined) return false;
	if (typeof a !== typeof b) return false;
	if (typeof a === 'object') return JSON.stringify(a) === JSON.stringify(b);
	return false;
}

function filasIguales(a, b) {
	if (a === b) return true;
	if (!a || !b) return false;
	const clavesA = Object.keys(a);
	const clavesB = Object.keys(b);
	if (clavesA.length !== clavesB.length) return false;
	for (let i = 0; i < clavesA.length; i++) {
		const clave = clavesA[i];
		if (!Object.prototype.hasOwnProperty.call(b, clave)) return false;
		if (!valoresIguales(a[clave], b[clave])) return false;
	}
	return true;
}

function compararFilasCambio(viejas, nuevas, ids) {
	const anteriores = new Map();
	for (const fila of viejas || []) anteriores.set(fila.id, fila);
	for (const fila of nuevas || []) {
		const previa = anteriores.get(fila.id);
		if (!previa) {
			ids.add(fila.id);
		} else {
			if (!filasIguales(previa, fila)) ids.add(fila.id);
			anteriores.delete(fila.id);
		}
	}
	for (const id of anteriores.keys()) ids.add(id);
}

function hashesDeManifiesto(manifiesto) {
	const hashes = new Set();
	if (!manifiesto) return hashes;
	for (const biblioteca of manifiesto.libraries || []) {
		if (!biblioteca) continue;
		for (const familia of ['top', 'children', 'details']) {
			const refs = Array.isArray(biblioteca[familia]) ? biblioteca[familia] : [];
			for (const ref of refs) {
				if (ref && ref.hash) hashes.add(ref.hash);
			}
		}
	}
	const health = manifiesto.health;
	if (health && Array.isArray(health.chunks)) {
		for (const ref of health.chunks) {
			if (ref && ref.hash) hashes.add(ref.hash);
		}
	}
	const cine = manifiesto.cine;
	if (cine && typeof cine === 'object') {
		for (const familia of ['people', 'casts', 'credits', 'fullcasts']) {
			const refs = Array.isArray(cine[familia]) ? cine[familia] : [];
			for (const ref of refs) {
				if (ref && ref.hash) hashes.add(ref.hash);
			}
		}
	}
	return hashes;
}

function normalizarSaludManifiesto(manifiesto) {
	const health = manifiesto ? manifiesto.health : null;
	if (!health || typeof health !== 'object') return null;
	const counts = health.counts && typeof health.counts === 'object' ? { ...health.counts } : {};
	const chunks = Array.isArray(health.chunks)
		? health.chunks
			.filter((ref) => ref && typeof ref.hash === 'string')
			.map((ref) => ({
				hash: ref.hash,
				rows: typeof ref.rows === 'number' ? ref.rows : 0,
			}))
		: [];
	return {
		checked_at: typeof health.checked_at === 'string' ? health.checked_at : '',
		files: typeof health.files === 'string' ? health.files : null,
		error: typeof health.error === 'string' ? health.error : '',
		counts,
		chunks,
	};
}

function crearEstadoSaludInicial(meta) {
	if (!meta) return null;
	const estado = {
		meta,
		cubos: new Array(meta.chunks.length).fill(null),
		indices: null,
		cargada: false,
	};
	if (!meta.chunks.length) {
		estado.indices = {
			porCheck: new Map(),
			porItem: new Map(),
			porGrupo: new Map(),
		};
		estado.cargada = true;
	}
	return estado;
}

function mismasRefsSalud(a, b) {
	if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
	for (let i = 0; i < a.length; i++) {
		if (!a[i] || !b[i] || a[i].hash !== b[i].hash || a[i].rows !== b[i].rows) return false;
	}
	return true;
}

function mismaSaludMeta(a, b) {
	if (!a || !b) return !a && !b;
	if (a.checked_at !== b.checked_at || a.files !== b.files || a.error !== b.error) return false;
	if (!mismasCuentas(a.counts, b.counts)) return false;
	return mismasRefsSalud(a.chunks, b.chunks);
}

function unirFilasSalud(cubos) {
	const filas = [];
	for (const cubo of cubos) {
		if (!cubo) continue;
		for (const fila of cubo.filas) filas.push(fila);
	}
	return filas;
}

async function construirIndicesSalud(filas) {
	const porCheck = new Map();
	const porItem = new Map();
	const porGrupo = new Map();
	await trocear(filas, (fila) => {
		const check = fila.check === null || fila.check === undefined ? '' : String(fila.check);
		let porCheckLista = porCheck.get(check);
		if (!porCheckLista) {
			porCheckLista = [];
			porCheck.set(check, porCheckLista);
		}
		porCheckLista.push(fila);
		const item = fila.item === null || fila.item === undefined ? '' : String(fila.item);
		let porItemLista = porItem.get(item);
		if (!porItemLista) {
			porItemLista = [];
			porItem.set(item, porItemLista);
		}
		porItemLista.push(fila);
		const grupo = fila.group;
		if (grupo && typeof grupo === 'object' && grupo.id !== undefined && grupo.id !== null) {
			porGrupo.set(grupo.id, fila);
		}
	});
	await trocear([...porCheck.values()], (lista) => {
		Object.freeze(lista);
	});
	await trocear([...porItem.values()], (lista) => {
		Object.freeze(lista);
	});
	return { porCheck, porItem, porGrupo };
}

function numeroCine(valor) {
	const numero = Number(valor);
	return Number.isFinite(numero) ? numero : 0;
}

function normalizarRefsCine(refs, familia) {
	if (!Array.isArray(refs)) return [];
	return refs.map((ref, i) => {
		if (!ref || typeof ref.hash !== 'string' || !ref.hash) {
			const error = new Error(
				`Manifiesto de cine roto: falta hash en ${familia}[${i}]`,
			);
			error.tipo = 'roto';
			throw error;
		}
		return {
			hash: ref.hash,
			rows: typeof ref.rows === 'number' ? ref.rows : 0,
		};
	});
}

function normalizarCineManifiesto(manifiesto) {
	const cine = manifiesto ? manifiesto.cine : null;
	if (!cine || typeof cine !== 'object') return null;
	return {
		built_at: typeof cine.built_at === 'string' ? cine.built_at : '',
		source_at: typeof cine.source_at === 'string' ? cine.source_at : '',
		titles: numeroCine(cine.titles),
		people_total: numeroCine(cine.people_total),
		people: normalizarRefsCine(cine.people, 'people'),
		casts: normalizarRefsCine(cine.casts, 'casts'),
		credits: normalizarRefsCine(cine.credits, 'credits'),
		fullcasts: normalizarRefsCine(cine.fullcasts, 'fullcasts'),
	};
}

function mismasRefsCine(a, b) {
	if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
	for (let i = 0; i < a.length; i++) {
		if (!a[i] || !b[i] || a[i].hash !== b[i].hash || a[i].rows !== b[i].rows) return false;
	}
	return true;
}

function mismaCineMeta(a, b) {
	if (!a || !b) return !a && !b;
	if (a.built_at !== b.built_at || a.source_at !== b.source_at) return false;
	if (a.titles !== b.titles || a.people_total !== b.people_total) return false;
	return mismasRefsCine(a.people, b.people)
		&& mismasRefsCine(a.casts, b.casts)
		&& mismasRefsCine(a.credits, b.credits)
		&& mismasRefsCine(a.fullcasts, b.fullcasts);
}

function crearEstadoCineInicial(meta) {
	if (!meta) return null;
	const estado = {
		meta,
		cubosPeople: new Array(meta.people.length).fill(null),
		cubosCasts: new Array(meta.casts.length).fill(null),
		indices: null,
		cargada: false,
	};
	if (!meta.people.length && !meta.casts.length) {
		estado.indices = { porId: new Map(), palabras: [], castsPorTitle: new Map() };
		estado.cargada = true;
	}
	return estado;
}

function fechaDeCine(texto) {
	if (typeof texto !== 'string' || !texto) return null;
	const fecha = new Date(texto);
	return Number.isNaN(fecha.getTime()) ? null : fecha;
}

function compararPalabras(a, b) {
	if (a[0] === b[0]) return 0;
	return a[0] < b[0] ? -1 : 1;
}

async function construirIndicesCine(peopleRows, castsRows) {
	const porId = new Map();
	const palabras = [];
	await trocear(peopleRows, (fila) => {
		porId.set(fila.id, fila);
		const texto = normalizar(fila.name);
		if (!texto) return;
		const partes = texto.split(' ');
		for (let i = 0; i < partes.length; i++) {
			const palabra = partes[i];
			if (palabra) palabras.push([palabra, fila]);
		}
	});
	const palabrasOrdenadas = await ordenarElementosPor(palabras, compararPalabras);
	const castsPorTitle = new Map();
	const listas = [];
	await trocear(castsRows, (fila) => {
		const title = fila.title === null || fila.title === undefined ? '' : String(fila.title);
		let lista = castsPorTitle.get(title);
		if (!lista) {
			lista = [];
			castsPorTitle.set(title, lista);
			listas.push(lista);
		}
		lista.push(fila);
	});
	await trocear(listas, (lista) => {
		Object.freeze(lista);
	});
	return { porId, palabras: palabrasOrdenadas, castsPorTitle };
}

async function unirFilasCine(cubos) {
	const filas = [];
	for (const cubo of cubos) {
		if (!cubo) continue;
		await trocear(cubo.filas, (fila) => {
			filas.push(fila);
		});
	}
	return filas;
}

async function agregarImdbAIndice(indice, filas) {
	await trocear(filas, (fila) => {
		const imdb = fila.imdb;
		if (imdb === null || imdb === undefined || imdb === '') return;
		let ids = indice.get(imdb);
		if (!ids) {
			ids = [];
			indice.set(imdb, ids);
		}
		ids.push(fila.id);
	});
}

async function construirIndiceImdb(bibliotecas, ordenBibliotecas) {
	const indice = new Map();
	for (const idBiblioteca of ordenBibliotecas) {
		const biblioteca = bibliotecas.get(idBiblioteca);
		if (!biblioteca) continue;
		for (const cubo of biblioteca.cubosTop) {
			if (cubo) await agregarImdbAIndice(indice, cubo.filas);
		}
		for (const cubo of biblioteca.cubosHijos) {
			if (cubo) await agregarImdbAIndice(indice, cubo.filas);
		}
	}
	return indice;
}

async function construirAportesImdb(filas) {
	const aportes = new Map();
	await agregarImdbAIndice(aportes, filas);
	return aportes;
}

function limiteInferiorPalabras(palabras, texto) {
	let bajo = 0;
	let alto = palabras.length;
	while (bajo < alto) {
		const medio = (bajo + alto) >> 1;
		if (palabras[medio][0] < texto) bajo = medio + 1;
		else alto = medio;
	}
	return bajo;
}

function rangoPrefijoPalabras(palabras, prefijo) {
	const inicio = limiteInferiorPalabras(palabras, prefijo);
	if (inicio >= palabras.length || !palabras[inicio][0].startsWith(prefijo)) {
		return [inicio, inicio];
	}
	let bajo = inicio;
	let alto = palabras.length;
	while (bajo < alto) {
		const medio = (bajo + alto) >> 1;
		if (palabras[medio][0].startsWith(prefijo)) bajo = medio + 1;
		else alto = medio;
	}
	return [inicio, bajo];
}

function compararPersonas(a, b) {
	const porPropiedad = numeroCine(b.owned) - numeroCine(a.owned);
	if (porPropiedad !== 0) return porPropiedad;
	const porCreditos = numeroCine(b.credits) - numeroCine(a.credits);
	if (porCreditos !== 0) return porCreditos;
	const nombreA = a.name === null || a.name === undefined ? '' : String(a.name);
	const nombreB = b.name === null || b.name === undefined ? '' : String(b.name);
	if (nombreA === nombreB) return 0;
	return nombreA < nombreB ? -1 : 1;
}

function insertarEnMonticulo(heap, fila, maximo) {
	if (heap.length < maximo) {
		heap.push(fila);
		let i = heap.length - 1;
		while (i > 0) {
			const padre = (i - 1) >> 1;
			if (compararPersonas(heap[i], heap[padre]) <= 0) break;
			const temporal = heap[padre];
			heap[padre] = heap[i];
			heap[i] = temporal;
			i = padre;
		}
		return;
	}
	if (maximo === 0 || compararPersonas(fila, heap[0]) >= 0) return;
	heap[0] = fila;
	let i = 0;
	for (;;) {
		const izquierda = 2 * i + 1;
		if (izquierda >= heap.length) break;
		const derecha = izquierda + 1;
		let peor = izquierda;
		if (derecha < heap.length && compararPersonas(heap[derecha], heap[izquierda]) > 0) {
			peor = derecha;
		}
		if (compararPersonas(heap[peor], heap[i]) <= 0) break;
		const temporal = heap[i];
		heap[i] = heap[peor];
		heap[peor] = temporal;
		i = peor;
	}
}

function textoCine(valor) {
	return valor === null || valor === undefined ? '' : String(valor);
}

function filaCreditoDesdeApi(credito, idPersona) {
	const titulo = credito && credito.title && typeof credito.title === 'object'
		? credito.title
		: {};
	return Object.freeze({
		person: textoCine(credito && credito.person !== undefined ? credito.person : idPersona),
		title: textoCine(titulo.id),
		role: textoCine(credito && credito.role),
		order: numeroCine(credito && credito.order),
		part: textoCine(credito && credito.part),
		type: textoCine(titulo.type),
		name: textoCine(titulo.name),
		original: textoCine(titulo.original),
		year: numeroCine(titulo.year),
		runtime: numeroCine(titulo.runtime),
		rating: numeroCine(titulo.rating),
		votes: numeroCine(titulo.votes),
	});
}

function calcularBibliotecasAfectadas(manifiesto, viejas, ordenViejo) {
	const idsNuevos = new Set(manifiesto.libraries.map((meta) => meta.id));
	const afectadas = new Set();
	for (const id of ordenViejo) {
		if (!idsNuevos.has(id)) afectadas.add(id);
	}
	for (const meta of manifiesto.libraries) {
		const vieja = viejas.get(meta.id);
		if (!vieja || !mismaBiblioteca(vieja.meta, meta)) afectadas.add(meta.id);
	}
	return afectadas;
}

export class Almacen {
	constructor(opciones) {
		this._base = opciones.base === undefined ? '' : String(opciones.base);
		if (opciones.fetch !== undefined) this._traer = opciones.fetch;
		else this._traer = globalThis.fetch ? globalThis.fetch.bind(globalThis) : null;
		if (Object.prototype.hasOwnProperty.call(opciones, 'almacenamiento')) {
			this._almacenamiento = opciones.almacenamiento;
		} else {
			this._almacenamiento = globalThis.localStorage ?? null;
		}
		if (opciones.EventSource !== undefined) this._fuenteEventos = opciones.EventSource;
		else this._fuenteEventos = globalThis.EventSource ?? null;
		const sondeo = Number(opciones.sondeo);
		this._sondeo = Number.isFinite(sondeo) && sondeo > 0 ? sondeo : SONDEO_POR_DEFECTO;

		this.version = '';
		this.estado = { red: 'sincronizando', version: '', error: '' };
		this.anchos = ANCHOS_POR_DEFECTO.slice();

		this._manifiesto = null;
		this._salud = null;
		this._cine = null;
		this._indiceImdb = new Map();
		this._creditosCache = new Map();
		this._repartoCompletoCache = new Map();
		this._bibliotecas = new Map();
		this._ordenBibliotecas = [];
		this._paquetesGuardados = new Map();
		this._paquetesEnCurso = new Map();

		this._suscriptoresCambio = new Set();
		this._suscriptoresEstado = new Set();
		this._cola = [];
		this._procesando = false;
		this._actualizando = false;
		this._bibliotecasEnActualizacion = new Set();
		this._esperaActualizacion = null;
		this._resolverActualizacion = null;
		this._cerrado = false;
		this._avisoGuardado = false;
		this._secuenciaManifiesto = 0;
		this._cerrojo = Promise.resolve();
		this._colasBiblioteca = new Map();

		this._eventos = null;
		this._estadoNas = null;
		this._temporizadorSondeo = null;
		this._sondeando = false;
		this._temporizadorFondo = null;
		this._marcaFondo = 0;
		this._visibilidad = null;
	}

	_conCerrojo(fn) {
		const anterior = this._cerrojo;
		let liberar;
		this._cerrojo = new Promise((resolve) => {
			liberar = resolve;
		});
		return anterior.then(async () => {
			try {
				return await fn();
			} finally {
				liberar();
			}
		});
	}

	_podarPaquetesGuardados(manifiestoExtra) {
		const validos = hashesDeManifiesto(this._manifiesto);
		if (manifiestoExtra) {
			for (const hash of hashesDeManifiesto(manifiestoExtra)) validos.add(hash);
		}
		for (const hash of this._paquetesGuardados.keys()) {
			if (!validos.has(hash)) this._paquetesGuardados.delete(hash);
		}
	}

	async _iniciar() {
		const guardado = leerManifiestoGuardado(this._almacenamiento);
		if (guardado) {
			this._manifiesto = guardado;
			let cargadoGuardado = true;
			try {
				const preparado = await this._prepararInicial(guardado);
				this._confirmarInicial(preparado);
			} catch (error) {
				if (error && error.status === 404) {
					borrarManifiesto(this._almacenamiento);
					this._manifiesto = null;
					this._podarPaquetesGuardados();
					cargadoGuardado = false;
					await this._iniciarDesdeRed();
				} else {
					throw error;
				}
			}
			if (cargadoGuardado && !this._cerrado) {
				this._revalidarManifiesto().catch((fallo) => this._avisarFalloRevalidacion(fallo));
			}
		} else {
			await this._iniciarDesdeRed();
		}
		if (!this._cerrado) {
			this._iniciarVigilancia();
			this._programarFondo();
		}
	}

	async _iniciarDesdeRed() {
		let resultado;
		try {
			resultado = await pedirManifiesto(this._traer, `${this._base}/api/biblioteca/sync/manifest`, null);
		} catch (error) {
			if (error && error.tipo === 'roto') {
				throw new Error(
					`No hay catálogo guardado y el manifiesto está roto (${mensajeError(error)})`,
				);
			}
			throw new Error(
				`No hay catálogo guardado y no se puede llegar al servidor (${mensajeError(error)})`,
			);
		}
		const manifiesto = resultado.manifiesto;
		let preparado;
		try {
			preparado = await this._prepararInicial(manifiesto);
		} catch (error) {
			if (error && (error.tipo === 'roto' || error.tipo === 'paquete')) {
				throw new Error(
					`No hay catálogo guardado y el paquete está roto (${mensajeError(error)})`,
				);
			}
			throw new Error(
				`No hay catálogo guardado y no se puede llegar al servidor (${mensajeError(error)})`,
			);
		}
		this._confirmarInicial(preparado);
	}

	async _prepararInicial(manifiesto) {
		const bibliotecas = new Map();
		const tareas = [];
		for (const meta of manifiesto.libraries) {
			const estado = crearEstadoBiblioteca(meta);
			bibliotecas.set(meta.id, estado);
			for (let i = 0; i < estado.meta.top.length; i++) {
				const ref = estado.meta.top[i];
				const tarea = { estado, cubo: i, hash: ref.hash, filas: null };
				tarea.promesa = this._obtenerPaquete(ref.hash, meta.id, 'top', i).then((filas) => {
					tarea.filas = filas;
					return filas;
				});
				tareas.push(tarea);
			}
		}
		if (tareas.length) await Promise.all(tareas.map((tarea) => tarea.promesa));
		for (const tarea of tareas) {
			tarea.estado.cubosTop[tarea.cubo] = await prepararCubo(tarea.hash, tarea.filas, false);
		}
		for (const estado of bibliotecas.values()) {
			await prepararDerivadosBiblioteca(estado);
		}
		this._podarPaquetesGuardados(manifiesto);
		if (globalThis.__bibPrecarga instanceof Map) globalThis.__bibPrecarga.clear();
		const ordenBibliotecas = manifiesto.libraries.map((biblioteca) => biblioteca.id);
		const salud = crearEstadoSaludInicial(normalizarSaludManifiesto(manifiesto));
		const cine = crearEstadoCineInicial(normalizarCineManifiesto(manifiesto));
		const indiceImdb = await construirIndiceImdb(bibliotecas, ordenBibliotecas);
		return { manifiesto, bibliotecas, ordenBibliotecas, salud, cine, indiceImdb };
	}

	_confirmarInicial(preparado) {
		this._manifiesto = preparado.manifiesto;
		this.version = preparado.manifiesto.version;
		this.anchos = Array.isArray(preparado.manifiesto.widths) && preparado.manifiesto.widths.length
			? preparado.manifiesto.widths.slice()
			: ANCHOS_POR_DEFECTO.slice();
		this._bibliotecas = preparado.bibliotecas;
		this._ordenBibliotecas = preparado.ordenBibliotecas;
		this._salud = preparado.salud;
		this._cine = preparado.cine;
		this._indiceImdb = preparado.indiceImdb;
		this._podarPaquetesGuardados();
		this._guardarManifiesto();
		this._cambiarEstado({ red: 'conectado', version: this.version, error: '' });
	}

	_guardarManifiesto() {
		if (!this._manifiesto) return;
		const guardado = guardarManifiesto(this._almacenamiento, this._manifiesto);
		if (!guardado && !this._avisoGuardado) {
			this._avisoGuardado = true;
			console.warn('No se pudo guardar el manifiesto en el almacenamiento local');
		}
	}

	_cambiarEstado(cambios) {
		const siguiente = {
			red: cambios.red !== undefined ? cambios.red : this.estado.red,
			version: cambios.version !== undefined ? cambios.version : this.estado.version,
			error: cambios.error !== undefined ? cambios.error : this.estado.error,
		};
		if (siguiente.red === this.estado.red
			&& siguiente.version === this.estado.version
			&& siguiente.error === this.estado.error) return;
		this.estado = siguiente;
		for (const fn of [...this._suscriptoresEstado]) {
			try {
				fn(this.estado);
			} catch (error) {
				console.error('Error en un suscriptor de estado del almacén:', error);
			}
		}
	}

	_contactoCorrecto() {
		if (this._cerrado) return;
		if (this._actualizando) {
			if (this.estado.error) this._cambiarEstado({ error: '' });
			return;
		}
		const redBase = this._estadoNas !== null && this._estadoNas !== undefined
			? this._estadoNas
			: 'conectado';
		const red = (this._procesando || this._cola.length) ? 'sincronizando' : redBase;
		this._cambiarEstado({ red, error: '' });
	}

	_avisarFalloRevalidacion(error) {
		if (this._cerrado) return;
		console.warn('Fallo al revalidar el manifiesto:', mensajeError(error));
	}

	async _revalidarManifiesto() {
		if (this._cerrado) return;
		const secuencia = ++this._secuenciaManifiesto;
		let resultado;
		try {
			resultado = await pedirManifiesto(
				this._traer,
				`${this._base}/api/biblioteca/sync/manifest`,
				this.version || null,
			);
		} catch (error) {
			if (this._cerrado || secuencia !== this._secuenciaManifiesto) return;
			const red = (this._actualizando || this._procesando) ? 'sincronizando' : 'sin_conexion';
			this._cambiarEstado({ red, error: mensajeError(error) });
			return;
		}
		if (this._cerrado || secuencia !== this._secuenciaManifiesto) return;
		if (resultado.noModificado) {
			this._contactoCorrecto();
			return;
		}
		this._contactoCorrecto();
		if (!this._manifiesto || resultado.manifiesto.version !== this.version) {
			this._encolarManifiesto(resultado.manifiesto);
		}
	}

	_encolarManifiesto(manifiesto) {
		if (this._cerrado || !manifiesto) return;
		if (manifiesto.version === this.version) return;
		if (this._cola.some((encolado) => encolado.version === manifiesto.version)) return;
		this._cola.push(manifiesto);
		this._iniciarProcesado();
	}

	_iniciarProcesado() {
		if (this._procesando || this._cerrado || !this._cola.length) return;
		this._bucleCola().catch((error) => {
			if (this._cerrado) return;
			this._actualizando = false;
			this._procesando = false;
			this._cambiarEstado({ red: 'sin_conexion', error: mensajeError(error) });
		});
	}

	async _bucleCola() {
		if (this._procesando) return;
		this._procesando = true;
		try {
			while (!this._cerrado && this._cola.length) {
				const manifiesto = this._cola.shift();
				if (manifiesto.version === this.version) continue;
				await this._procesarManifiesto(manifiesto);
			}
		} finally {
			this._actualizando = false;
			this._procesando = false;
			if (!this._cerrado) {
				if (this.estado.red === 'sincronizando') {
					this._cambiarEstado({ red: 'conectado' });
				}
				if (!this._cola.length) this._programarFondo();
			}
		}
	}

	async _procesarManifiesto(manifiesto) {
		if (this._cerrado) return;
		this._actualizando = true;
		this._bibliotecasEnActualizacion = calcularBibliotecasAfectadas(
			manifiesto,
			this._bibliotecas,
			this._ordenBibliotecas,
		);
		let resolverEspera;
		this._esperaActualizacion = new Promise((resolve) => {
			resolverEspera = resolve;
		});
		this._resolverActualizacion = resolverEspera;
		this._marcaFondo++;
		if (this._temporizadorFondo) {
			clearTimeout(this._temporizadorFondo);
			this._temporizadorFondo = null;
		}
		this._cambiarEstado({ red: 'sincronizando' });
		try {
			const preparado = await this._prepararManifiesto(manifiesto);
			if (this._cerrado) return;
			await this._conCerrojo(async () => {
				if (this._cerrado) return;
				await this._confirmarActualizacion(preparado, this._cola.length > 0);
			});
		} catch (error) {
			if (!this._cerrado) {
				this._podarPaquetesGuardados();
				const red = 'sin_conexion';
				this._cambiarEstado({ red, error: mensajeError(error) });
			}
		} finally {
			this._actualizando = false;
			this._bibliotecasEnActualizacion = new Set();
			const resolver = this._resolverActualizacion;
			this._esperaActualizacion = null;
			this._resolverActualizacion = null;
			if (resolver) resolver();
		}
	}

	_claveCubos(familia) {
		if (familia === 'top') return 'cubosTop';
		if (familia === 'children') return 'cubosHijos';
		return 'cubosFichas';
	}

	_reunirQuitadas(manifiesto, viejas, ordenViejo, ids, bibliotecasAfectadas) {
		const idsNuevos = new Set(manifiesto.libraries.map((meta) => meta.id));
		for (const id of ordenViejo) {
			if (idsNuevos.has(id)) continue;
			const vieja = viejas.get(id);
			if (!vieja) continue;
			bibliotecasAfectadas.add(id);
			for (const clave of ['cubosTop', 'cubosHijos', 'cubosFichas']) {
				for (const cubo of vieja[clave]) {
					if (cubo) compararFilasCambio(cubo.filas, [], ids);
				}
			}
		}
	}

	_prepararCubosTop(meta, vieja, nueva, ids, lanzarTarea) {
		const refsTop = nueva.meta.top;
		for (let i = 0; i < refsTop.length; i++) {
			const ref = refsTop[i];
			const viejaEntrada = vieja && vieja.cubosTop[i] ? vieja.cubosTop[i] : null;
			const viejaRef = vieja && vieja.meta.top[i] ? vieja.meta.top[i] : null;
			if (viejaEntrada && viejaRef && viejaRef.hash === ref.hash) {
				nueva.cubosTop[i] = viejaEntrada;
			} else {
				lanzarTarea(meta.id, 'top', i, ref.hash, viejaEntrada ? viejaEntrada.filas : []);
			}
		}
		if (!vieja) return;
		for (let i = refsTop.length; i < vieja.cubosTop.length; i++) {
			const cubo = vieja.cubosTop[i];
			if (cubo) compararFilasCambio(cubo.filas, [], ids);
		}
	}

	_prepararCubosFamilia(meta, vieja, nueva, familia, ids, lanzarTarea) {
		const clave = this._claveCubos(familia);
		const nuevasRefs = nueva.meta[familia];
		const viejasRefs = vieja ? vieja.meta[familia] : [];
		const viejosCubos = vieja ? vieja[clave] : [];
		nueva[clave] = new Array(nuevasRefs.length).fill(null);
		for (let i = 0; i < nuevasRefs.length; i++) {
			const ref = nuevasRefs[i];
			const viejoCubo = viejosCubos[i] || null;
			if (!viejoCubo) continue;
			const viejaRef = viejasRefs[i];
			if (viejaRef && viejaRef.hash === ref.hash) {
				nueva[clave][i] = viejoCubo;
			} else {
				lanzarTarea(meta.id, familia, i, ref.hash, viejoCubo.filas);
			}
		}
		for (let i = nuevasRefs.length; i < viejosCubos.length; i++) {
			const cubo = viejosCubos[i];
			if (cubo) compararFilasCambio(cubo.filas, [], ids);
		}
	}

	_crearEstadosCambiados(manifiesto, viejas, ids, bibliotecasAfectadas, lanzarTarea) {
		const estados = new Map();
		for (const meta of manifiesto.libraries) {
			const vieja = viejas.get(meta.id);
			if (vieja && mismaBiblioteca(vieja.meta, meta)) continue;
			bibliotecasAfectadas.add(meta.id);
			const nueva = crearEstadoBiblioteca(meta);
			estados.set(meta.id, nueva);
			this._prepararCubosTop(meta, vieja, nueva, ids, lanzarTarea);
			this._prepararCubosFamilia(meta, vieja, nueva, 'children', ids, lanzarTarea);
			this._prepararCubosFamilia(meta, vieja, nueva, 'details', ids, lanzarTarea);
		}
		return estados;
	}

	async _completarTareas(tareas, estadosCambiados, ids) {
		if (tareas.length) await Promise.all(tareas.map((tarea) => tarea.promesa));
		for (const tarea of tareas) {
			const estado = estadosCambiados.get(tarea.idBiblioteca);
			const clave = this._claveCubos(tarea.familia);
			const cubo = await prepararCubo(tarea.hash, tarea.filas, tarea.familia === 'children');
			estado[clave][tarea.cubo] = cubo;
			compararFilasCambio(tarea.filasViejas, tarea.filas, ids);
		}
	}

	async _componerBibliotecas(manifiesto, estadosCambiados, viejas) {
		const bibliotecasNuevas = new Map();
		for (const meta of manifiesto.libraries) {
			const cambiada = estadosCambiados.get(meta.id);
			if (cambiada) {
				await prepararDerivadosBiblioteca(cambiada);
				bibliotecasNuevas.set(meta.id, cambiada);
			} else {
				bibliotecasNuevas.set(meta.id, viejas.get(meta.id));
			}
		}
		return bibliotecasNuevas;
	}

	async _prepararManifiesto(manifiesto) {
		this._podarPaquetesGuardados(manifiesto);
		const viejas = this._bibliotecas;
		const ordenViejo = this._ordenBibliotecas;
		const ids = new Set();
		const bibliotecasAfectadas = new Set();
		const tareas = [];
		const lanzarTarea = (idBiblioteca, familia, cubo, hash, filasViejas) => {
			const tarea = { idBiblioteca, familia, cubo, hash, filasViejas, filas: null };
			tarea.promesa = this._obtenerPaquete(hash, idBiblioteca, familia, cubo).then((filas) => {
				tarea.filas = filas;
				return filas;
			});
			tareas.push(tarea);
		};
		this._reunirQuitadas(
			manifiesto, viejas, ordenViejo, ids, bibliotecasAfectadas,
		);
		const estadosCambiados = this._crearEstadosCambiados(
			manifiesto, viejas, ids, bibliotecasAfectadas, lanzarTarea,
		);
		await this._completarTareas(tareas, estadosCambiados, ids);
		const bibliotecasNuevas = await this._componerBibliotecas(
			manifiesto, estadosCambiados, viejas,
		);
		const { estado: salud, cambio: saludCambiada } = await this._prepararSalud(manifiesto);
		const { estado: cine, cambio: cineCambiada } = await this._prepararCine(manifiesto);
		const ordenBibliotecas = manifiesto.libraries.map((biblioteca) => biblioteca.id);
		const indiceImdb = bibliotecasAfectadas.size
			? await construirIndiceImdb(bibliotecasNuevas, ordenBibliotecas)
			: this._indiceImdb;
		return {
			manifiesto,
			bibliotecas: bibliotecasNuevas,
			ordenBibliotecas,
			ids,
			bibliotecasAfectadas,
			salud,
			saludCambiada,
			cine,
			cineCambiada,
			indiceImdb,
		};
	}

	async _prepararSalud(manifiesto) {
		const vieja = this._salud;
		const meta = normalizarSaludManifiesto(manifiesto);
		const metaVieja = vieja ? vieja.meta : null;
		const cambio = !mismaSaludMeta(metaVieja, meta);
		if (!meta) return { estado: null, cambio };
		if (!vieja || !vieja.indices) {
			return { estado: crearEstadoSaludInicial(meta), cambio };
		}
		if (metaVieja && mismasRefsSalud(metaVieja.chunks, meta.chunks)) {
			return {
				estado: {
					meta,
					cubos: vieja.cubos.slice(),
					indices: vieja.indices,
					cargada: !!vieja.indices,
				},
				cambio,
			};
		}
		const cubos = new Array(meta.chunks.length).fill(null);
		const pendientes = [];
		for (let i = 0; i < meta.chunks.length; i++) {
			const ref = meta.chunks[i];
			const viejaRef = vieja && vieja.meta.chunks[i] ? vieja.meta.chunks[i] : null;
			const viejoCubo = vieja ? vieja.cubos[i] : null;
			if (viejaRef && viejoCubo && viejaRef.hash === ref.hash && viejoCubo.hash === ref.hash) {
				cubos[i] = viejoCubo;
			} else {
				pendientes.push({ i, ref });
			}
		}
		if (pendientes.length) {
			await Promise.all(pendientes.map(async ({ i, ref }) => {
				const filas = await this._obtenerPaquete(ref.hash, '', 'health', i);
				cubos[i] = { hash: ref.hash, filas };
			}));
		}
		const filas = unirFilasSalud(cubos);
		const indices = await construirIndicesSalud(filas);
		return {
			estado: { meta, cubos, indices, cargada: true },
			cambio,
		};
	}

	async _prepararCubosCine(familia, refs, vieja, clave) {
		const refsViejas = vieja ? vieja.meta[familia] : [];
		const cubosViejos = vieja ? vieja[clave] : [];
		const cubos = new Array(refs.length).fill(null);
		const pendientes = [];
		for (let i = 0; i < refs.length; i++) {
			const ref = refs[i];
			const viejoCubo = cubosViejos[i] || null;
			const viejaRef = refsViejas[i] || null;
			if (viejoCubo && viejaRef && viejaRef.hash === ref.hash
				&& viejoCubo.hash === ref.hash) {
				cubos[i] = viejoCubo;
			} else {
				pendientes.push({ i, ref });
			}
		}
		if (pendientes.length) {
			await Promise.all(pendientes.map(async ({ i, ref }) => {
				const filas = await this._obtenerPaquete(ref.hash, '', familia, i);
				cubos[i] = { hash: ref.hash, filas };
			}));
		}
		return cubos;
	}

	async _prepararCine(manifiesto) {
		const vieja = this._cine;
		const meta = normalizarCineManifiesto(manifiesto);
		const cambio = !mismaCineMeta(vieja ? vieja.meta : null, meta);
		if (!meta) return { estado: null, cambio };
		if (!vieja || !vieja.indices) {
			return { estado: crearEstadoCineInicial(meta), cambio };
		}
		if (vieja.meta
			&& mismasRefsCine(vieja.meta.people, meta.people)
			&& mismasRefsCine(vieja.meta.casts, meta.casts)) {
			return {
				estado: {
					meta,
					cubosPeople: vieja.cubosPeople.slice(),
					cubosCasts: vieja.cubosCasts.slice(),
					indices: vieja.indices,
					cargada: true,
				},
				cambio,
			};
		}
		const cubosPeople = await this._prepararCubosCine('people', meta.people, vieja, 'cubosPeople');
		const cubosCasts = await this._prepararCubosCine('casts', meta.casts, vieja, 'cubosCasts');
		const peopleRows = await unirFilasCine(cubosPeople);
		const castsRows = await unirFilasCine(cubosCasts);
		const indices = await construirIndicesCine(peopleRows, castsRows);
		return {
			estado: { meta, cubosPeople, cubosCasts, indices, cargada: true },
			cambio,
		};
	}

	async _confirmarActualizacion(preparado, hayMas) {
		this._manifiesto = preparado.manifiesto;
		this.version = preparado.manifiesto.version;
		this.anchos = Array.isArray(preparado.manifiesto.widths) && preparado.manifiesto.widths.length
			? preparado.manifiesto.widths.slice()
			: ANCHOS_POR_DEFECTO.slice();
		this._bibliotecas = preparado.bibliotecas;
		this._ordenBibliotecas = preparado.ordenBibliotecas;
		this._salud = preparado.salud;
		this._cine = preparado.cine;
		if (preparado.cineCambiada) this._repartoCompletoCache.clear();
		if (preparado.indiceImdb !== this._indiceImdb) {
			this._indiceImdb = await construirIndiceImdb(this._bibliotecas, this._ordenBibliotecas);
		} else {
			this._indiceImdb = preparado.indiceImdb;
		}
		this._podarPaquetesGuardados();
		this._guardarManifiesto();
		const redBase = this._estadoNas !== null && this._estadoNas !== undefined
			? this._estadoNas
			: 'conectado';
		this._cambiarEstado({
			red: hayMas ? 'sincronizando' : redBase,
			version: this.version,
			error: '',
		});
		const evento = {
			version: this.version,
			ids: preparado.ids,
			bibliotecas: preparado.bibliotecasAfectadas,
			salud: !!preparado.saludCambiada,
			cine: !!preparado.cineCambiada,
		};
		for (const fn of [...this._suscriptoresCambio]) {
			try {
				fn(evento);
			} catch (error) {
				console.error('Error en un suscriptor de cambio del almacén:', error);
			}
		}
	}

	_guardarCreditosEnMemoria(hash, filas) {
		this._creditosCache.delete(hash);
		this._creditosCache.set(hash, filas);
		while (this._creditosCache.size > MAXIMO_CREDITOS_EN_MEMORIA) {
			const primero = this._creditosCache.keys().next().value;
			this._creditosCache.delete(primero);
		}
	}

	_creditosEnMemoria(hash) {
		if (!this._creditosCache.has(hash)) return null;
		const filas = this._creditosCache.get(hash);
		this._creditosCache.delete(hash);
		this._creditosCache.set(hash, filas);
		return filas;
	}

	_repartoCompletoEnMemoria(clave) {
		if (!this._repartoCompletoCache.has(clave)) return null;
		const filas = this._repartoCompletoCache.get(clave);
		this._repartoCompletoCache.delete(clave);
		this._repartoCompletoCache.set(clave, filas);
		return filas;
	}

	_guardarRepartoCompletoEnMemoria(clave, filas) {
		this._repartoCompletoCache.delete(clave);
		this._repartoCompletoCache.set(clave, filas);
		while (this._repartoCompletoCache.size > MAXIMO_REPARTO_COMPLETO_EN_MEMORIA) {
			const primera = this._repartoCompletoCache.keys().next().value;
			this._repartoCompletoCache.delete(primera);
		}
	}

	async _obtenerPaquete(hash, idBiblioteca, familia, cubo) {
		if (familia === 'credits') {
			const guardado = this._creditosEnMemoria(hash);
			if (guardado) return guardado;
		} else if (familia !== 'fullcasts' && this._paquetesGuardados.has(hash)) {
			return this._paquetesGuardados.get(hash);
		}
		let enCurso = this._paquetesEnCurso.get(hash);
		if (!enCurso) {
			const precargada = this._base === '' ? tomarPrecarga(hash) : null;
			const traer = precargada
				? async (url) => (await precargada) || this._traer(url)
				: this._traer;
			enCurso = (async () => {
				const cuerpo = await pedirPaquete(traer, `${this._base}/api/biblioteca/sync/chunk/${hash}`);
				if (!cuerpo || cuerpo.family !== familia || cuerpo.library !== idBiblioteca
					|| (typeof cuerpo.bucket === 'number' && cuerpo.bucket !== cubo)) {
					const error = new Error(
						`Paquete ${hash} roto: inesperado, se esperaba ${familia}/${idBiblioteca}/${cubo}`,
					);
					error.tipo = 'roto';
					throw error;
				}
				let filas;
				try {
					filas = await descodificarPaquete(cuerpo, idBiblioteca);
				} catch (error) {
					const roto = new Error(`Paquete ${hash} roto: ${mensajeError(error)}`);
					roto.tipo = 'roto';
					throw roto;
				}
				if (familia === 'credits') this._guardarCreditosEnMemoria(hash, filas);
				else if (familia !== 'fullcasts') this._paquetesGuardados.set(hash, filas);
				return filas;
			})();
			this._paquetesEnCurso.set(hash, enCurso);
		}
		try {
			return await enCurso;
		} finally {
			if (this._paquetesEnCurso.get(hash) === enCurso) this._paquetesEnCurso.delete(hash);
		}
	}

	_vivo(marcaFondo) {
		if (this._cerrado) return false;
		if (marcaFondo === null || marcaFondo === undefined) return true;
		return marcaFondo === this._marcaFondo;
	}

	_bibliotecaEnActualizacion(idBiblioteca) {
		return this._actualizando && this._bibliotecasEnActualizacion.has(idBiblioteca);
	}

	async _esperarActualizacion() {
		const espera = this._esperaActualizacion;
		if (espera) await espera;
	}

	_enColaBiblioteca(idBiblioteca, fn) {
		const anterior = this._colasBiblioteca.get(idBiblioteca) || Promise.resolve();
		const resultado = anterior.then(() => fn());
		const cola = resultado.then(() => {}, () => {});
		this._colasBiblioteca.set(idBiblioteca, cola);
		cola.then(() => {
			if (this._colasBiblioteca.get(idBiblioteca) === cola) {
				this._colasBiblioteca.delete(idBiblioteca);
			}
		});
		return resultado;
	}

	async _asegurarCubo(idBiblioteca, familia, cubo, marcaFondo) {
		while (true) {
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			if (this._bibliotecaEnActualizacion(idBiblioteca)) {
				if (marcaFondo !== null && marcaFondo !== undefined) return ABANDONAR;
				await this._esperarActualizacion();
				continue;
			}
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) return REINTENTAR;
			const refs = biblioteca.meta[familia];
			const ref = refs ? refs[cubo] : null;
			if (!ref) return VACIO;
			const clave = this._claveCubos(familia);
			const existente = biblioteca[clave][cubo];
			if (existente && existente.hash === ref.hash) return existente.filas;
			const filas = await this._obtenerPaquete(ref.hash, idBiblioteca, familia, cubo);
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			const resultado = await this._enColaBiblioteca(
				idBiblioteca,
				() => this._prepararYAplicarCubo(
					idBiblioteca, familia, cubo, ref.hash, filas, marcaFondo,
				),
			);
			if (resultado === REINTENTAR) {
				if (marcaFondo !== null && marcaFondo !== undefined) return ABANDONAR;
				continue;
			}
			return resultado;
		}
	}

	async _prepararYAplicarCubo(idBiblioteca, familia, cubo, hash, filas, marcaFondo) {
		if (!this._vivo(marcaFondo)) return ABANDONAR;
		if ((marcaFondo === null || marcaFondo === undefined)
			&& this._bibliotecaEnActualizacion(idBiblioteca)) {
			return REINTENTAR;
		}
		const biblioteca = this._bibliotecas.get(idBiblioteca);
		if (!biblioteca) return REINTENTAR;
		const refs = biblioteca.meta[familia];
		const ref = refs ? refs[cubo] : null;
		if (!ref || ref.hash !== hash) return REINTENTAR;
		const clave = this._claveCubos(familia);
		const actual = biblioteca[clave][cubo];
		if (actual && actual.hash === hash) return actual.filas;
		const nuevaEntrada = await prepararCubo(hash, filas, familia === 'children');
		if (!this._vivo(marcaFondo)) return ABANDONAR;
		let nuevaBusqueda = null;
		let nuevasImdb = null;
		if (familia === 'children') {
			const buscador = (id) => {
				const enNuevo = nuevaEntrada.porId.get(id);
				if (enNuevo !== undefined) return enNuevo;
				return buscarFilaEnBiblioteca(biblioteca, id);
			};
			nuevaBusqueda = await agregarFilasBusqueda(biblioteca.busqueda, filas, buscador);
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			nuevasImdb = await construirAportesImdb(filas);
			if (!this._vivo(marcaFondo)) return ABANDONAR;
		}
		const aplicado = await this._conCerrojo(() => this._aplicarCuboPreparado(
			biblioteca, idBiblioteca, familia, cubo, hash,
			nuevaEntrada, nuevaBusqueda, nuevasImdb, marcaFondo,
		));
		if (!aplicado) return REINTENTAR;
		return filas;
	}

	_aplicarCuboPreparado(
		bibliotecaObjetivo, idBiblioteca, familia, cubo, hash,
		nuevaEntrada, nuevaBusqueda, nuevasImdb, marcaFondo,
	) {
		if (!this._vivo(marcaFondo)) return false;
		if ((marcaFondo === null || marcaFondo === undefined)
			&& this._bibliotecaEnActualizacion(idBiblioteca)) {
			return false;
		}
		const biblioteca = this._bibliotecas.get(idBiblioteca);
		if (biblioteca !== bibliotecaObjetivo) return false;
		const refs = biblioteca.meta[familia];
		const ref = refs ? refs[cubo] : null;
		if (!ref || ref.hash !== hash) return false;
		const clave = this._claveCubos(familia);
		const actual = biblioteca[clave][cubo];
		if (actual && actual.hash === hash) return true;
		biblioteca[clave][cubo] = nuevaEntrada;
		if (familia === 'children') {
			biblioteca.busqueda = nuevaBusqueda;
			if (nuevasImdb) {
				for (const [imdb, ids] of nuevasImdb) {
					let lista = this._indiceImdb.get(imdb);
					if (!lista) {
						lista = [];
						this._indiceImdb.set(imdb, lista);
					}
					for (let i = 0; i < ids.length; i++) lista.push(ids[i]);
				}
			}
		}
		return true;
	}

	async _asegurarSalud(marcaFondo) {
		while (true) {
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			if (this._actualizando) {
				if (marcaFondo !== null && marcaFondo !== undefined) return ABANDONAR;
				await this._esperarActualizacion();
				continue;
			}
			const estado = this._salud;
			if (!estado) return null;
			if (estado.indices) return estado;
			let faltante = -1;
			for (let i = 0; i < estado.meta.chunks.length; i++) {
				const ref = estado.meta.chunks[i];
				const cubo = estado.cubos[i];
				if (!cubo || !ref || cubo.hash !== ref.hash) {
					faltante = i;
					break;
				}
			}
			if (faltante === -1) {
				const filas = unirFilasSalud(estado.cubos);
				const indices = await construirIndicesSalud(filas);
				if (!this._vivo(marcaFondo)) return ABANDONAR;
				const aplicado = await this._conCerrojo(() => {
					if (!this._vivo(marcaFondo)) return false;
					if (this._actualizando) return false;
					if (this._salud !== estado) return false;
					estado.indices = indices;
					estado.cargada = true;
					return true;
				});
				if (aplicado) return estado;
				continue;
			}
			const ref = estado.meta.chunks[faltante];
			const filas = await this._obtenerPaquete(ref.hash, '', 'health', faltante);
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			await this._conCerrojo(() => {
				if (!this._vivo(marcaFondo)) return;
				if (this._actualizando) return;
				if (this._salud !== estado) return;
				const actualRef = estado.meta.chunks[faltante];
				if (!actualRef || actualRef.hash !== ref.hash) return;
				estado.cubos[faltante] = { hash: ref.hash, filas };
			});
		}
	}

	async _asegurarCine(marcaFondo) {
		while (true) {
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			if (this._actualizando) {
				if (marcaFondo !== null && marcaFondo !== undefined) return ABANDONAR;
				await this._esperarActualizacion();
				continue;
			}
			const estado = this._cine;
			if (!estado) return null;
			if (estado.indices) return estado;
			let faltante = null;
			for (let i = 0; i < estado.meta.people.length; i++) {
				const ref = estado.meta.people[i];
				const cubo = estado.cubosPeople[i];
				if (!cubo || !ref || cubo.hash !== ref.hash) {
					faltante = { familia: 'people', clave: 'cubosPeople', i, ref };
					break;
				}
			}
			if (!faltante) {
				for (let i = 0; i < estado.meta.casts.length; i++) {
					const ref = estado.meta.casts[i];
					const cubo = estado.cubosCasts[i];
					if (!cubo || !ref || cubo.hash !== ref.hash) {
						faltante = { familia: 'casts', clave: 'cubosCasts', i, ref };
						break;
					}
				}
			}
			if (!faltante) {
				const peopleRows = await unirFilasCine(estado.cubosPeople);
				const castsRows = await unirFilasCine(estado.cubosCasts);
				const indices = await construirIndicesCine(peopleRows, castsRows);
				if (!this._vivo(marcaFondo)) return ABANDONAR;
				const aplicado = await this._conCerrojo(() => {
					if (!this._vivo(marcaFondo)) return false;
					if (this._actualizando) return false;
					if (this._cine !== estado) return false;
					if (estado.indices) return false;
					estado.indices = indices;
					estado.cargada = true;
					return true;
				});
				if (aplicado) return estado;
				continue;
			}
			const filas = await this._obtenerPaquete(
				faltante.ref.hash, '', faltante.familia, faltante.i,
			);
			if (!this._vivo(marcaFondo)) return ABANDONAR;
			await this._conCerrojo(() => {
				if (!this._vivo(marcaFondo)) return;
				if (this._actualizando) return;
				if (this._cine !== estado) return;
				const refActual = estado.meta[faltante.familia][faltante.i];
				if (!refActual || refActual.hash !== faltante.ref.hash) return;
				estado[faltante.clave][faltante.i] = { hash: faltante.ref.hash, filas };
			});
		}
	}

	_ejecutarFondo(marcaFondo) {
		const ejecutar = async () => {
			const orden = this._ordenBibliotecas.slice();
			const cargarFamilia = async (familia) => {
				for (const idBiblioteca of orden) {
					if (!this._vivo(marcaFondo)) return false;
					const biblioteca = this._bibliotecas.get(idBiblioteca);
					if (!biblioteca) continue;
					for (let b = 0; b < biblioteca.meta[familia].length; b++) {
						if (!this._vivo(marcaFondo)) return false;
						try {
							const resultado = await this._asegurarCubo(
								idBiblioteca, familia, b, marcaFondo,
							);
							if (resultado === ABANDONAR) return false;
						} catch (error) {
							if (!this._vivo(marcaFondo)) return false;
							this._errorFondo(error);
						}
					}
				}
				return true;
			};
			if (!await cargarFamilia('details')) return;
			if (this._salud && !this._salud.indices) {
				try {
					const resultado = await this._asegurarSalud(marcaFondo);
					if (resultado === ABANDONAR) return;
				} catch (error) {
					if (!this._vivo(marcaFondo)) return;
					this._errorFondo(error);
				}
			}
			if (this._cine && !this._cine.indices) {
				try {
					const resultado = await this._asegurarCine(marcaFondo);
					if (resultado === ABANDONAR) return;
				} catch (error) {
					if (!this._vivo(marcaFondo)) return;
					this._errorFondo(error);
				}
			}
			if (!await cargarFamilia('children')) return;
		};
		return ejecutar();
	}

	_errorFondo(error) {
		if (this._cerrado) return;
		const red = this._procesando ? 'sincronizando' : 'sin_conexion';
		this._cambiarEstado({ red, error: mensajeError(error) });
	}

	_programarFondo() {
		if (this._cerrado) return;
		if (this._temporizadorFondo) {
			clearTimeout(this._temporizadorFondo);
			this._temporizadorFondo = null;
		}
		const marcaFondo = ++this._marcaFondo;
		this._temporizadorFondo = setTimeout(() => {
			this._temporizadorFondo = null;
			if (this._cerrado || marcaFondo !== this._marcaFondo) return;
			this._ejecutarFondo(marcaFondo).catch((error) => {
				if (this._cerrado || marcaFondo !== this._marcaFondo) return;
				this._errorFondo(error);
			});
		}, 0);
		if (this._temporizadorFondo && typeof this._temporizadorFondo.unref === 'function') {
			this._temporizadorFondo.unref();
		}
	}

	_manejarVersionRemota(version) {
		if (this._cerrado) return;
		if (!version || version === this.version) return;
		this._revalidarManifiesto().catch((error) => this._avisarFalloRevalidacion(error));
	}

	_iniciarVigilancia() {
		if (this._fuenteEventos) {
			try {
				const eventos = new this._fuenteEventos(`${this._base}/api/biblioteca/sync/events`);
				this._eventos = eventos;
				const tieneEscucha = eventos && typeof eventos.addEventListener === 'function';
				const escuchar = (tipo, fn) => {
					if (tieneEscucha) eventos.addEventListener(tipo, fn);
					else eventos[`on${tipo}`] = fn;
				};
				escuchar('version', (evento) => {
					const dato = evento && typeof evento === 'object' && 'data' in evento
						? evento.data
						: evento;
					const version = dato === null || dato === undefined ? '' : String(dato).trim();
					this._manejarVersionRemota(version);
				});
				escuchar('estado', (evento) => {
					const dato = evento && typeof evento === 'object' && 'data' in evento
						? evento.data
						: evento;
					try {
						const estado = JSON.parse(String(dato));
						if (estado && typeof estado.nas === 'string') {
							this._estadoNas = estado.nas;
							this._cambiarEstado({ red: estado.nas });
						}
					} catch (error) {
						console.warn('Evento de estado del espejo con JSON inválido');
					}
				});
				escuchar('open', () => {
					if (this._temporizadorSondeo || this._sondeando) this._detenerSondeo();
				});
				const caida = () => {
					if (this._cerrado) return;
					const fuente = this._fuenteEventos;
					const connecting = fuente && typeof fuente.CONNECTING === 'number'
						? fuente.CONNECTING
						: 0;
					if (eventos.readyState === connecting) {
						this._iniciarSondeo();
						return;
					}
					console.warn('EventSource cortado; se usará el sondeo del manifiesto');
					this._detenerEventos();
					this._iniciarSondeo();
				};
				escuchar('error', caida);
			} catch (error) {
				console.warn('No se pudo abrir EventSource; se usará el sondeo del manifiesto:', mensajeError(error));
				this._iniciarSondeo();
			}
		} else {
			this._iniciarSondeo();
		}
		if (typeof document !== 'undefined' && document
			&& typeof document.addEventListener === 'function') {
			this._visibilidad = () => {
				if (this._cerrado) return;
				if (document.visibilityState === 'hidden') return;
				this._revalidarManifiesto().catch((error) => this._avisarFalloRevalidacion(error));
			};
			document.addEventListener('visibilitychange', this._visibilidad);
		}
	}

	_detenerEventos() {
		if (this._eventos) {
			try {
				if (typeof this._eventos.close === 'function') this._eventos.close();
			} catch (error) {
				console.warn('No se pudo cerrar EventSource:', mensajeError(error));
			}
			this._eventos = null;
		}
	}

	_iniciarSondeo() {
		if (this._cerrado || this._sondeando) return;
		this._sondeando = true;
		const latido = () => {
			this._temporizadorSondeo = null;
			if (this._cerrado || !this._sondeando) return;
			const continuar = () => {
				if (this._cerrado || !this._sondeando || this._temporizadorSondeo) return;
				this._temporizadorSondeo = setTimeout(latido, this._sondeo);
				if (this._temporizadorSondeo && typeof this._temporizadorSondeo.unref === 'function') {
					this._temporizadorSondeo.unref();
				}
			};
			Promise.resolve()
				.then(() => this._revalidarManifiesto())
				.then(continuar, continuar);
		};
		this._temporizadorSondeo = setTimeout(latido, this._sondeo);
		if (this._temporizadorSondeo && typeof this._temporizadorSondeo.unref === 'function') {
			this._temporizadorSondeo.unref();
		}
	}

	_detenerSondeo() {
		if (this._temporizadorSondeo) {
			clearTimeout(this._temporizadorSondeo);
			this._temporizadorSondeo = null;
		}
		this._sondeando = false;
	}

	_infoRaiz(fila) {
		let actual = fila;
		let padreDesconocido = false;
		const vistos = new Set();
		while (actual && actual.parent !== null && actual.parent !== undefined && actual.parent !== '') {
			if (vistos.has(actual.id)) break;
			vistos.add(actual.id);
			const padre = this.elemento(actual.parent);
			if (!padre) {
				padreDesconocido = true;
				break;
			}
			actual = padre;
		}
		return { raiz: actual ? actual.id : fila.id, padreDesconocido };
	}

	async _cargarTodosHijosBiblioteca(idBiblioteca) {
		const biblioteca = this._bibliotecas.get(idBiblioteca);
		if (!biblioteca) return false;
		for (let b = 0; b < biblioteca.meta.children.length; b++) {
			if (this._cerrado) return false;
			const resultado = await this._asegurarCubo(idBiblioteca, 'children', b, null);
			if (resultado === ABANDONAR || resultado === REINTENTAR) return false;
		}
		return true;
	}

	bibliotecas() {
		if (!this._manifiesto) return [];
		const salida = [];
		for (const idBiblioteca of this._ordenBibliotecas) {
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			const meta = biblioteca ? biblioteca.meta : this._manifiesto.libraries.find((l) => l.id === idBiblioteca);
			if (!meta) continue;
			salida.push({
				id: meta.id,
				nombre: meta.name,
				tipo: meta.kind,
				cuentas: { ...(meta.counts || {}) },
				tamano: meta.size,
				total: biblioteca ? biblioteca.filasArriba.length : 0,
			});
		}
		return salida;
	}

	elementos(idBiblio, orden = 'titulo', desc = false) {
		const biblioteca = this._bibliotecas.get(idBiblio);
		if (!biblioteca) return VACIO;
		let nombreOrden = orden;
		if (nombreOrden !== 'titulo' && nombreOrden !== 'anio'
			&& nombreOrden !== 'anadido' && nombreOrden !== 'tamano') {
			nombreOrden = 'titulo';
		}
		const clave = `${nombreOrden}:${desc ? '1' : '0'}`;
		let resultado = biblioteca.ordenesGuardados.get(clave);
		if (!resultado) {
			resultado = Object.freeze(ordenarFilas(biblioteca.clavesOrden, nombreOrden, !!desc));
			biblioteca.ordenesGuardados.set(clave, resultado);
		}
		return resultado;
	}

	elemento(id) {
		if (id === null || id === undefined) return null;
		for (const idBiblioteca of this._ordenBibliotecas) {
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) continue;
			const fila = buscarFilaEnBiblioteca(biblioteca, id);
			if (fila !== null) return fila;
		}
		return null;
	}

	hijos(id) {
		if (id === null || id === undefined) return null;
		const fila = this.elemento(id);
		if (!fila) return null;
		const biblioteca = this._bibliotecas.get(fila.lib);
		if (!biblioteca) return null;
		const refs = biblioteca.meta.children;
		if (!refs.length) return VACIO;
		const info = this._infoRaiz(fila);
		const cubo = fnv32a(info.raiz) % refs.length;
		const entrada = biblioteca.cubosHijos[cubo];
		if (!entrada) return null;
		const lista = entrada.hijosPorPadre.get(id);
		return lista || VACIO;
	}

	async cargarHijos(id) {
		if (this._cerrado || id === null || id === undefined) return VACIO;
		while (!this._cerrado) {
			const fila = this.elemento(id);
			if (!fila) return VACIO;
			const idBiblioteca = fila.lib;
			if (this._bibliotecaEnActualizacion(idBiblioteca)) {
				await this._esperarActualizacion();
				continue;
			}
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) return VACIO;
			const refs = biblioteca.meta.children;
			if (!refs.length) return VACIO;
			const info = this._infoRaiz(fila);
			if (info.padreDesconocido) {
				await this._cargarTodosHijosBiblioteca(idBiblioteca);
				if (this._cerrado) return VACIO;
				const filaAhora = this.elemento(id) || fila;
				const infoAhora = this._infoRaiz(filaAhora);
				if (infoAhora.padreDesconocido) {
					if (this._bibliotecaEnActualizacion(idBiblioteca)
						|| this._bibliotecas.get(idBiblioteca) !== biblioteca) {
						continue;
					}
					return VACIO;
				}
				continue;
			}
			const cubo = fnv32a(info.raiz) % refs.length;
			const resultado = await this._asegurarCubo(idBiblioteca, 'children', cubo, null);
			if (resultado === ABANDONAR) return VACIO;
			if (resultado === REINTENTAR) continue;
			return this.hijos(id) || VACIO;
		}
		return VACIO;
	}

	ficha(id) {
		if (id === null || id === undefined) return null;
		for (const idBiblioteca of this._ordenBibliotecas) {
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) continue;
			for (const cubo of biblioteca.cubosFichas) {
				if (!cubo) continue;
				const fila = cubo.porId.get(id);
				if (fila !== undefined) return fila;
			}
		}
		return null;
	}

	_bibliotecaDeFicha(id) {
		for (const idBiblioteca of this._ordenBibliotecas) {
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) continue;
			for (const cubo of biblioteca.cubosFichas) {
				if (cubo && cubo.porId.get(id) !== undefined) return idBiblioteca;
			}
		}
		return null;
	}

	async cargarFicha(id) {
		if (this._cerrado || id === null || id === undefined) return null;
		while (!this._cerrado) {
			const existente = this.ficha(id);
			let idBiblioteca = existente ? this._bibliotecaDeFicha(id) : null;
			let fila = null;
			if (!idBiblioteca) {
				fila = this.elemento(id);
				if (!fila) return null;
				idBiblioteca = fila.lib;
			}
			if (this._bibliotecaEnActualizacion(idBiblioteca)) {
				await this._esperarActualizacion();
				continue;
			}
			if (existente) return existente;
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (!biblioteca) return null;
			const refs = biblioteca.meta.details;
			if (!refs.length) return null;
			const info = this._infoRaiz(fila);
			if (info.padreDesconocido) {
				await this._cargarTodosHijosBiblioteca(idBiblioteca);
				if (this._cerrado) return null;
				const filaAhora = this.elemento(id) || fila;
				const infoAhora = this._infoRaiz(filaAhora);
				if (infoAhora.padreDesconocido) {
					if (this._bibliotecaEnActualizacion(idBiblioteca)
						|| this._bibliotecas.get(idBiblioteca) !== biblioteca) {
						continue;
					}
					return null;
				}
				continue;
			}
			const cubo = fnv32a(info.raiz) % refs.length;
			const resultado = await this._asegurarCubo(idBiblioteca, 'details', cubo, null);
			if (resultado === ABANDONAR) return null;
			if (resultado === REINTENTAR) continue;
			return this.ficha(id) || null;
		}
		return null;
	}

	salud() {
		const estado = this._salud;
		if (!estado) return null;
		const meta = estado.meta;
		const cuentas = { ...meta.counts };
		let total = 0;
		for (const clave of Object.keys(cuentas)) {
			const valor = Number(cuentas[clave]);
			if (Number.isFinite(valor)) total += valor;
		}
		let comprobado = null;
		if (typeof meta.checked_at === 'string' && meta.checked_at) {
			const fecha = new Date(meta.checked_at);
			if (!Number.isNaN(fecha.getTime())) comprobado = fecha;
		}
		return {
			comprobado,
			disco: meta.files,
			error: meta.error,
			cuentas,
			total,
			cargada: !!estado.indices,
		};
	}

	hallazgos(check) {
		const estado = this._salud;
		if (!estado || !estado.indices) return null;
		const clave = check === null || check === undefined ? '' : String(check);
		return estado.indices.porCheck.get(clave) || VACIO;
	}

	hallazgosDe(id) {
		const estado = this._salud;
		if (!estado || !estado.indices) return null;
		if (id === null || id === undefined) return VACIO;
		return estado.indices.porItem.get(String(id)) || VACIO;
	}

	grupo(id) {
		const estado = this._salud;
		if (!estado || !estado.indices) return null;
		if (id === null || id === undefined) return null;
		return estado.indices.porGrupo.get(id) || null;
	}

	async cargarSalud() {
		if (this._cerrado) return;
		await this._asegurarSalud(null);
	}

	cine() {
		const estado = this._cine;
		if (!estado) return null;
		const meta = estado.meta;
		return {
			construida: fechaDeCine(meta.built_at),
			fuente: fechaDeCine(meta.source_at),
			titulos: meta.titles,
			personasTotal: meta.people_total,
			cargada: !!estado.indices,
		};
	}

	persona(id) {
		if (id === null || id === undefined) return null;
		const estado = this._cine;
		if (!estado || !estado.indices) return null;
		return estado.indices.porId.get(String(id)) || null;
	}

	buscarPersonas(texto, limite = 20) {
		const estado = this._cine;
		if (!estado || !estado.indices) return VACIO;
		const consulta = normalizar(texto);
		if (!consulta) return VACIO;
		const palabrasConsulta = consulta.split(' ').filter(Boolean);
		if (!palabrasConsulta.length) return VACIO;
		const maximo = Number.isFinite(limite) ? Math.max(0, Math.trunc(limite)) : 20;
		if (maximo === 0) return VACIO;
		const indice = estado.indices;
		const rangos = [];
		let base = 0;
		let longitudBase = Infinity;
		for (let j = 0; j < palabrasConsulta.length; j++) {
			const rango = rangoPrefijoPalabras(indice.palabras, palabrasConsulta[j]);
			if (rango[0] >= rango[1]) return VACIO;
			rangos.push(rango);
			const longitud = rango[1] - rango[0];
			if (longitud < longitudBase) {
				longitudBase = longitud;
				base = j;
			}
		}
		const seleccion = [];
		if (rangos.length === 1) {
			const vistos = new Set();
			const [inicio, fin] = rangos[0];
			for (let i = inicio; i < fin; i++) {
				const fila = indice.palabras[i][1];
				if (vistos.has(fila.id)) continue;
				vistos.add(fila.id);
				insertarEnMonticulo(seleccion, fila, maximo);
			}
		} else {
			const candidatos = new Map();
			const [inicioBase, finBase] = rangos[base];
			for (let i = inicioBase; i < finBase; i++) {
				const fila = indice.palabras[i][1];
				if (!candidatos.has(fila.id)) candidatos.set(fila.id, fila);
			}
			for (let r = 0; r < rangos.length; r++) {
				if (r === base) continue;
				if (!candidatos.size) return VACIO;
				const encontrados = new Set();
				const [inicio, fin] = rangos[r];
				for (let i = inicio; i < fin; i++) {
					const id = indice.palabras[i][1].id;
					if (candidatos.has(id)) encontrados.add(id);
				}
				for (const id of candidatos.keys()) {
					if (!encontrados.has(id)) candidatos.delete(id);
				}
			}
			for (const fila of candidatos.values()) {
				insertarEnMonticulo(seleccion, fila, maximo);
			}
		}
		if (!seleccion.length) return VACIO;
		seleccion.sort(compararPersonas);
		return Object.freeze(seleccion);
	}

	reparto(id) {
		if (id === null || id === undefined) return VACIO;
		const fila = this.elemento(id);
		if (!fila || !fila.imdb) return VACIO;
		const estado = this._cine;
		if (!estado || !estado.indices) return null;
		return estado.indices.castsPorTitle.get(String(fila.imdb)) || VACIO;
	}

	elementosPorImdb(tt) {
		if (tt === null || tt === undefined || tt === '') return VACIO;
		const ids = this._indiceImdb.get(String(tt));
		if (!ids || !ids.length) return VACIO;
		const copia = ids.slice().sort((a, b) => {
			const textoA = String(a);
			const textoB = String(b);
			if (textoA === textoB) return 0;
			return textoA < textoB ? -1 : 1;
		});
		return Object.freeze(copia);
	}

	async cargarCine() {
		if (this._cerrado) return;
		try {
			const resultado = await this._asegurarCine(null);
			if (resultado === ABANDONAR) {
				throw new ErrorAlmacen('La carga de cine se abandonó', 'red');
			}
		} catch (error) {
			throw comoErrorAlmacen(error);
		}
	}

	async filmografia(id) {
		if (this._cerrado) throw new ErrorAlmacen('El almacén está cerrado', 'red');
		if (this._cine && !this._cine.indices) {
			try {
				const resultado = await this._asegurarCine(null);
				if (resultado === ABANDONAR) {
					throw new ErrorAlmacen('La carga de cine se abandonó', 'red');
				}
			} catch (error) {
				throw comoErrorAlmacen(error);
			}
		}
		const fila = this.persona(id);
		if (fila) {
			const refs = this._cine.meta.credits;
			if (!refs.length) return VACIO;
			const cubo = fnv32a(textoCine(id)) % refs.length;
			const ref = refs[cubo];
			if (!ref) throw new ErrorAlmacen(`No hay paquete de créditos para ${id}`, 'no-existe');
			let filas;
			try {
				filas = await this._obtenerPaquete(ref.hash, '', 'credits', cubo);
			} catch (error) {
				throw comoErrorAlmacen(error);
			}
			const coincidencias = [];
			for (const credito of filas) {
				if (String(credito.person) === String(id)) coincidencias.push(credito);
			}
			return Object.freeze(coincidencias);
		}
		const url = `${this._base}/api/vigilia/cine/people/${encodeURIComponent(textoCine(id))}`;
		let datos;
		try {
			datos = await pedirJsonCine(this._traer, url);
		} catch (error) {
			throw comoErrorAlmacen(error);
		}
		const creditos = datos && Array.isArray(datos.credits) ? datos.credits : [];
		const salida = new Array(creditos.length);
		for (let i = 0; i < creditos.length; i++) {
			salida[i] = filaCreditoDesdeApi(creditos[i], textoCine(id));
		}
		return Object.freeze(salida);
	}

	async repartoCompleto(titleId) {
		if (this._cerrado) throw new ErrorAlmacen('El almacén está cerrado', 'red');
		const estado = this._cine;
		const refs = estado && estado.meta && Array.isArray(estado.meta.fullcasts)
			? estado.meta.fullcasts
			: [];
		if (!refs.length) return VACIO;
		const clave = textoCine(titleId);
		const guardado = this._repartoCompletoEnMemoria(clave);
		if (guardado) return guardado;
		const cubo = fnv32a(clave) % refs.length;
		const ref = refs[cubo];
		if (!ref) return VACIO;
		let paquete;
		try {
			paquete = await this._obtenerPaquete(ref.hash, '', 'fullcasts', cubo);
		} catch (error) {
			throw comoErrorAlmacen(error);
		}
		const salida = [];
		for (const fila of paquete) {
			if (String(fila.title) !== clave) continue;
			salida.push(Object.freeze({
				person: textoCine(fila.person),
				name: textoCine(fila.name),
				photo: textoCine(fila.photo),
				role: textoCine(fila.role),
				order: numeroCine(fila.order),
				part: textoCine(fila.part),
				extra: !!fila.extra,
			}));
		}
		const resultado = Object.freeze(salida);
		this._guardarRepartoCompletoEnMemoria(clave, resultado);
		return resultado;
	}

	tituloConocido(tt) {
		if (tt === null || tt === undefined || tt === '') return null;
		const buscado = String(tt);
		for (const filas of this._creditosCache.values()) {
			for (let i = 0; i < filas.length; i++) {
				const fila = filas[i];
				if (String(fila.title) !== buscado) continue;
				return Object.freeze({
					title: textoCine(fila.title),
					type: textoCine(fila.type),
					name: textoCine(fila.name),
					original: textoCine(fila.original),
					year: numeroCine(fila.year),
					runtime: numeroCine(fila.runtime),
					rating: numeroCine(fila.rating),
					votes: numeroCine(fila.votes),
				});
			}
		}
		return null;
	}

	async fichaTitulo(tt) {
		const url = `${this._base}/api/vigilia/cine/titles/${encodeURIComponent(textoCine(tt))}`;
		try {
			return await pedirJsonCine(this._traer, url);
		} catch (error) {
			throw comoErrorAlmacen(error);
		}
	}

	async buscarPersonasRemoto(texto, limite = 30) {
		const maximo = Number.isFinite(limite) ? Math.trunc(limite) : 30;
		const url = `${this._base}/api/vigilia/cine/search?q=${encodeURIComponent(textoCine(texto))}&limit=${maximo}`;
		let datos;
		try {
			datos = await pedirJsonCine(this._traer, url);
		} catch (error) {
			throw comoErrorAlmacen(error);
		}
		if (Array.isArray(datos)) return datos;
		if (datos && Array.isArray(datos.people)) return datos.people;
		throw new ErrorAlmacen(`Respuesta mal formada de la búsqueda de cine (${url})`, 'red');
	}

	buscar(texto, limite = 200) {
		const indices = [];
		for (const idBiblioteca of this._ordenBibliotecas) {
			const biblioteca = this._bibliotecas.get(idBiblioteca);
			if (biblioteca) indices.push(biblioteca.busqueda);
		}
		return buscarEnBibliotecas(indices, texto, limite);
	}

	miniatura(fila, ancho) {
		if (!fila || !fila.img) return '';
		return `${this._base}/api/biblioteca/img/${ancho}/${fila.img}.jpg`;
	}

	alCambiar(fn) {
		if (typeof fn !== 'function') throw new TypeError('alCambiar espera una función');
		this._suscriptoresCambio.add(fn);
		return () => {
			this._suscriptoresCambio.delete(fn);
		};
	}

	alEstado(fn) {
		if (typeof fn !== 'function') throw new TypeError('alEstado espera una función');
		this._suscriptoresEstado.add(fn);
		return () => {
			this._suscriptoresEstado.delete(fn);
		};
	}

	cerrar() {
		if (this._cerrado) return;
		this._cerrado = true;
		this._marcaFondo++;
		if (this._temporizadorFondo) {
			clearTimeout(this._temporizadorFondo);
			this._temporizadorFondo = null;
		}
		this._detenerSondeo();
		this._detenerEventos();
		if (this._visibilidad && typeof document !== 'undefined' && document
			&& typeof document.removeEventListener === 'function') {
			document.removeEventListener('visibilitychange', this._visibilidad);
		}
		this._visibilidad = null;
		this._suscriptoresCambio.clear();
		this._suscriptoresEstado.clear();
	}
}

export async function abrirAlmacen(opciones = {}) {
	const almacen = new Almacen(opciones || {});
	await almacen._iniciar();
	return almacen;
}
