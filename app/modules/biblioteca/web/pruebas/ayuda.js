// Utilidades de las pruebas: catálogo sintético, fetch falso, localStorage y EventSource.
import { createHash } from 'node:crypto';
import { fnv32a, normalizar } from '../js/datos/normalizar.js';

export const COLS_TOP = [
	'id', 'kind', 'title', 'sort', 'parent', 'index', 'year', 'added',
	'size', 'dur', 'vcodec', 'height', 'img', 'color', 'nchild', 'nleaf', 'imdb',
];

export const COLS_DETAILS = [
	'id', 'summary', 'tagline', 'genres', 'people', 'rating',
	'content_rating', 'studio', 'release', 'media',
];

export const COLS_HEALTH = [
	'check', 'reason', 'item', 'library', 'detail', 'paths', 'group',
];

export const COLS_PEOPLE = [
	'id', 'name', 'birth', 'death', 'professions', 'credits', 'owned', 'photo',
];

export const COLS_CASTS = ['title', 'person', 'role', 'order', 'part', 'extra'];

export const COLS_CREDITS = [
	'person', 'title', 'role', 'order', 'part', 'type', 'name', 'original',
	'year', 'runtime', 'rating', 'votes',
];

export const COLS_FULLCASTS = [
	'title', 'person', 'name', 'photo', 'role', 'order', 'part', 'extra',
];

export function filaTop(datos = {}) {
	const fila = {
		id: '',
		kind: 'movie',
		title: '',
		parent: '',
		index: null,
		year: null,
		added: null,
		size: 0,
		dur: null,
		vcodec: '',
		height: null,
		img: '',
		color: '',
		nchild: 0,
		nleaf: 0,
		imdb: '',
		...datos,
	};
	if (datos.sort === undefined) fila.sort = normalizar(fila.title);
	return fila;
}

export function filaDetails(datos = {}) {
	return {
		id: '',
		summary: '',
		tagline: '',
		genres: [],
		people: [],
		rating: null,
		content_rating: '',
		studio: '',
		release: '',
		media: [],
		...datos,
	};
}

export function filaHealth(datos = {}) {
	return {
		check: 'duplicado',
		reason: '',
		item: '',
		library: '',
		detail: '',
		paths: [],
		group: null,
		...datos,
	};
}

export function filaPeople(datos = {}) {
	return {
		id: '',
		name: '',
		birth: 0,
		death: 0,
		professions: [],
		credits: 0,
		owned: 0,
		photo: '',
		...datos,
	};
}

export function filaCast(datos = {}) {
	return {
		title: '',
		person: '',
		role: '',
		order: 0,
		part: '',
		extra: false,
		...datos,
	};
}

export function filaCredit(datos = {}) {
	return {
		person: '',
		title: '',
		role: '',
		order: 0,
		part: '',
		type: '',
		name: '',
		original: '',
		year: 0,
		runtime: 0,
		rating: 0,
		votes: 0,
		...datos,
	};
}

export function filaFullCast(datos = {}) {
	return {
		title: '',
		person: '',
		name: '',
		photo: '',
		role: '',
		order: 0,
		part: '',
		extra: false,
		...datos,
	};
}

function sha256(texto) {
	return createHash('sha256').update(texto, 'utf8').digest('hex');
}

function empaquetar(family, registros, cols, library, chunkRows, paquetes) {
	if (!registros.length) return [];
	const n = Math.max(1, Math.ceil(registros.length / chunkRows));
	const cubos = Array.from({ length: n }, () => []);
	for (const registro of registros) {
		const cubo = fnv32a(registro.root) % n;
		cubos[cubo].push(registro.row);
	}
	const refs = [];
	for (let k = 0; k < n; k++) {
		const filas = cubos[k].sort((a, b) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
		const rows = filas.map((fila) => cols.map((col) => {
			const valor = fila[col];
			return valor === undefined ? null : valor;
		}));
		const cuerpo = { family, library, bucket: k, cols, rows };
		const texto = JSON.stringify(cuerpo);
		const hash = sha256(texto);
		paquetes.set(hash, texto);
		refs.push({ hash, rows: rows.length });
	}
	return refs;
}

function empaquetarGlobal(family, filas, cols, clave, comparar, chunkRows, paquetes) {
	const n = Math.max(1, Math.ceil(filas.length / chunkRows));
	const cubos = Array.from({ length: n }, () => []);
	for (const fila of filas) {
		const cubo = fnv32a(String(clave(fila))) % n;
		cubos[cubo].push(fila);
	}
	const refs = [];
	for (let k = 0; k < n; k++) {
		const orden = cubos[k].slice().sort(comparar);
		const rows = orden.map((fila) => cols.map((col) => {
			const valor = fila[col];
			return valor === undefined ? null : valor;
		}));
		const cuerpo = { family, library: '', bucket: k, cols, rows };
		const texto = JSON.stringify(cuerpo);
		const hash = sha256(texto);
		paquetes.set(hash, texto);
		refs.push({ hash, rows: rows.length });
	}
	return refs;
}

function compararCineBool(a, b) {
	if (a === b) return 0;
	if (typeof a === 'number' && typeof b === 'number') return a - b;
	const sa = String(a ?? '');
	const sb = String(b ?? '');
	return sa < sb ? -1 : sa > sb ? 1 : 0;
}

export function construirCatalogo({
	bibliotecas,
	widths = [240, 480],
	chunkRows = 4000,
	health,
	cine,
}) {
	const paquetes = new Map();
	const hashes = [];
	const libraries = [];
	for (const b of bibliotecas) {
		const top = (b.top || []).map(filaTop);
		const children = (b.children || []).map(filaTop);
		const details = (b.details || []).map(filaDetails);
		const padres = new Map();
		for (const fila of top) padres.set(fila.id, fila.parent);
		for (const fila of children) padres.set(fila.id, fila.parent);
		const raiz = (id) => {
			let actual = id;
			const vistos = new Set();
			while (!vistos.has(actual)) {
				vistos.add(actual);
				const padre = padres.get(actual);
				if (!padre || !padres.has(padre)) break;
				actual = padre;
			}
			return actual;
		};
		const registrosTop = top.map((row) => ({ row, root: row.id }));
		const registrosChildren = children.map((row) => ({ row, root: raiz(row.id) }));
		const registrosDetails = details.map((row) => ({ row, root: raiz(row.id) }));
		const refsTop = empaquetar('top', registrosTop, COLS_TOP, b.id, chunkRows, paquetes);
		hashes.push(...refsTop.map((ref) => ref.hash));
		const refsChildren = empaquetar('children', registrosChildren, COLS_TOP, b.id, chunkRows, paquetes);
		hashes.push(...refsChildren.map((ref) => ref.hash));
		const refsDetails = empaquetar('details', registrosDetails, COLS_DETAILS, b.id, chunkRows, paquetes);
		hashes.push(...refsDetails.map((ref) => ref.hash));
		const cuentas = b.counts || {};
		if (!b.counts) {
			for (const fila of top) cuentas[fila.kind] = (cuentas[fila.kind] || 0) + 1;
			for (const fila of children) cuentas[fila.kind] = (cuentas[fila.kind] || 0) + 1;
		}
		libraries.push({
			id: b.id,
			name: b.name || b.id,
			kind: b.kind || 'movie',
			counts: { ...cuentas },
			size: b.size || 0,
			top: refsTop,
			children: refsChildren,
			details: refsDetails,
		});
	}
	let manifestHealth;
	if (health !== undefined && health !== null) {
		const hallazgos = (health.findings || []).map(filaHealth);
		const refs = [];
		if (hallazgos.length) {
			const n = Math.max(1, Math.ceil(hallazgos.length / chunkRows));
			const cubos = Array.from({ length: n }, () => []);
			for (const fila of hallazgos) {
				const clave = fila.item !== '' && fila.item !== null && fila.item !== undefined
					? String(fila.item)
					: String((fila.paths && fila.paths[0]) || '');
				const cubo = fnv32a(clave) % n;
				cubos[cubo].push(fila);
			}
			for (let k = 0; k < n; k++) {
				const rows = cubos[k].map((fila) => COLS_HEALTH.map((col) => {
					const valor = fila[col];
					return valor === undefined ? null : valor;
				}));
				const cuerpo = { family: 'health', library: '', bucket: k, cols: COLS_HEALTH, rows };
				const texto = JSON.stringify(cuerpo);
				const hash = sha256(texto);
				paquetes.set(hash, texto);
				refs.push({ hash, rows: rows.length });
			}
		}
		const counts = health.counts ? { ...health.counts } : {};
		if (!health.counts) {
			for (const fila of hallazgos) counts[fila.check] = (counts[fila.check] || 0) + 1;
		}
		manifestHealth = {
			checked_at: health.checked_at || '2026-12-18T00:00:00Z',
			files: health.files ?? 'ok',
			error: health.error ?? '',
			counts,
			chunks: refs,
		};
	}
	let manifestCine = null;
	if (cine !== undefined && cine !== null) {
		const peopleRows = (cine.people || []).map(filaPeople);
		const castsRows = (cine.casts || []).map(filaCast);
		const creditsRows = (cine.credits || []).map(filaCredit);
		const fullcastsRows = (cine.fullcasts || []).map(filaFullCast);
		const refsPeople = empaquetarGlobal(
			'people', peopleRows, COLS_PEOPLE,
			(fila) => fila.id, (a, b) => compararCineBool(a.id, b.id),
			chunkRows, paquetes,
		);
		const refsCasts = empaquetarGlobal(
			'casts', castsRows, COLS_CASTS,
			(fila) => fila.title,
			(a, b) => compararCineBool(a.title, b.title) || compararCineBool(a.order, b.order),
			chunkRows, paquetes,
		);
		const refsCredits = empaquetarGlobal(
			'credits', creditsRows, COLS_CREDITS,
			(fila) => fila.person, (a, b) => compararCineBool(a.person, b.person),
			chunkRows, paquetes,
		);
		const refsFullcasts = empaquetarGlobal(
			'fullcasts', fullcastsRows, COLS_FULLCASTS,
			(fila) => fila.title,
			(a, b) => compararCineBool(a.title, b.title) || compararCineBool(a.order, b.order),
			chunkRows, paquetes,
		);
		manifestCine = {
			built_at: cine.built_at || '2026-12-19T00:00:00Z',
			source_at: cine.source_at || '2026-12-18T00:00:00Z',
			titles: cine.titles ?? 0,
			people_total: cine.people_total ?? peopleRows.length,
			people: refsPeople,
			casts: refsCasts,
			credits: refsCredits,
			fullcasts: refsFullcasts,
		};
	}
	const sumador = createHash('sha256');
	for (const hash of hashes) sumador.update(hash, 'utf8');
	if (manifestHealth) {
		for (const ref of manifestHealth.chunks) sumador.update(ref.hash, 'utf8');
		sumador.update(String(manifestHealth.files), 'utf8');
		sumador.update(String(manifestHealth.error), 'utf8');
	}
	if (manifestCine) {
		for (const ref of manifestCine.people) sumador.update(ref.hash, 'utf8');
		for (const ref of manifestCine.casts) sumador.update(ref.hash, 'utf8');
		for (const ref of manifestCine.credits) sumador.update(ref.hash, 'utf8');
		for (const ref of manifestCine.fullcasts) sumador.update(ref.hash, 'utf8');
	}
	for (const ancho of widths) {
		sumador.update(String(ancho), 'utf8');
		sumador.update(',', 'utf8');
	}
	const version = sumador.digest('hex').slice(0, 16);
	const manifest = {
		version,
		read_at: '2026-12-18T00:00:00Z',
		libraries,
		widths,
	};
	if (health !== undefined) manifest.health = health === null ? null : manifestHealth;
	if (cine !== undefined) manifest.cine = cine === null ? null : manifestCine;
	return { manifest, paquetes };
}

export function respuestaJson(objeto, status = 200) {
	const texto = JSON.stringify(objeto);
	return {
		status,
		ok: status >= 200 && status < 300,
		headers: { get: () => null },
		text: async () => texto,
		json: async () => objeto,
	};
}

export function respuestaTexto(texto, status = 200) {
	return {
		status,
		ok: status >= 200 && status < 300,
		headers: { get: () => null },
		text: async () => texto,
		json: async () => JSON.parse(texto),
	};
}

export function crearServidor({ manifiesto, manifest, paquetes }) {
	const estado = {
		manifiesto: manifiesto || manifest,
		paquetes: new Map(paquetes),
		interceptar: null,
		respuestasPaquete: new Map(),
		llamadas: [],
	};
	const fetchFalso = async (url, init = {}) => {
		const direccion = String(url);
		estado.llamadas.push({ url: direccion, init, headers: init && init.headers });
		if (estado.interceptar) {
			const respuesta = await estado.interceptar(direccion, init, estado);
			if (respuesta !== undefined) return respuesta;
		}
		if (direccion.endsWith('/api/biblioteca/sync/manifest')) {
			const cabeceras = (init && init.headers) || {};
			const etag = cabeceras['If-None-Match'] || cabeceras['if-none-match'];
			const actual = estado.manifiesto;
			if (etag === `"${actual.version}"`) {
				return { status: 304, ok: false, headers: { get: () => null }, text: async () => '', json: async () => ({}) };
			}
			return respuestaJson(actual);
		}
		const coincidencia = direccion.match(/\/api\/biblioteca\/sync\/chunk\/([^/?#]+)$/);
		if (coincidencia) {
			const hash = coincidencia[1];
			if (estado.respuestasPaquete.has(hash)) {
				const respuesta = estado.respuestasPaquete.get(hash);
				return await (typeof respuesta === 'function' ? respuesta() : respuesta);
			}
			if (!estado.paquetes.has(hash)) {
				return respuestaTexto('{}', 404);
			}
			const contenido = estado.paquetes.get(hash);
			const texto = typeof contenido === 'function' ? contenido() : contenido;
			return respuestaTexto(texto, 200);
		}
		return respuestaTexto('{}', 404);
	};
	return { fetch: fetchFalso, estado, llamadas: estado.llamadas };
}

export function crearAlmacenamiento(inicial = {}) {
	const datos = new Map(Object.entries(inicial));
	return {
		getItem(clave) {
			return datos.has(clave) ? datos.get(clave) : null;
		},
		setItem(clave, valor) {
			datos.set(clave, String(valor));
		},
		removeItem(clave) {
			datos.delete(clave);
		},
		clear() {
			datos.clear();
		},
		_datos: datos,
	};
}

export function crearEventSourceFalso() {
	const instancias = [];
	class EventSourceFalso {
		static CONNECTING = 0;
		static OPEN = 1;
		static CLOSED = 2;
		constructor(url) {
			this.url = url;
			this.listeners = new Map();
			this.cerrado = false;
			this.readyState = 1;
			instancias.push(this);
		}
		addEventListener(tipo, fn) {
			if (!this.listeners.has(tipo)) this.listeners.set(tipo, []);
			this.listeners.get(tipo).push(fn);
		}
		emitir(tipo, data) {
			const evento = { type: tipo, data };
			for (const fn of this.listeners.get(tipo) || []) fn(evento);
		}
		close() {
			this.cerrado = true;
		}
	}
	return {
		EventSource: EventSourceFalso,
		instancias,
		ultima() {
			return instancias[instancias.length - 1];
		},
	};
}

export async function esperarHasta(condicion, { timeout = 3000, intervalo = 5 } = {}) {
	const inicio = Date.now();
	while (!condicion()) {
		if (Date.now() - inicio > timeout) throw new Error('Tiempo de espera agotado');
		await new Promise((resolve) => setTimeout(resolve, intervalo));
	}
}
