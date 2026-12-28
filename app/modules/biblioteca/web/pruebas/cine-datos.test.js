import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { abrirAlmacen, ErrorAlmacen } from '../js/datos/almacen.js';
import { fnv32a } from '../js/datos/normalizar.js';
import {
	COLS_CASTS,
	COLS_CREDITS,
	COLS_FULLCASTS,
	COLS_PEOPLE,
	crearAlmacenamiento,
	crearEventSourceFalso,
	crearServidor,
	construirCatalogo,
	esperarHasta,
	filaCast,
	filaCredit,
	filaFullCast,
	filaPeople,
	filaTop,
	respuestaJson,
	respuestaTexto,
} from './ayuda.js';

function unionPaquetes(...catalogos) {
	const paquetes = new Map();
	for (const catalogo of catalogos) {
		for (const [hash, cuerpo] of catalogo.paquetes) paquetes.set(hash, cuerpo);
	}
	return paquetes;
}

const PERSONAS = [
	filaPeople({
		id: 'nm0000001',
		name: 'Pedro Almodóvar',
		birth: 1949,
		professions: ['director', 'writer'],
		credits: 12,
		owned: 2,
	}),
	filaPeople({
		id: 'nm0000002',
		name: 'Penélope Cruz',
		birth: 1974,
		professions: ['actress'],
		credits: 20,
		owned: 1,
	}),
	filaPeople({
		id: 'nm0000003',
		name: 'Antonio Banderas',
		birth: 1960,
		professions: ['actor'],
		credits: 15,
		owned: 0,
	}),
];

const CASTS = [
	filaCast({ title: 'tt0000001', person: 'nm0000001', role: 'director', order: 0 }),
	filaCast({
		title: 'tt0000001', person: 'nm0000002', role: 'actor', order: 1, part: 'Hermana',
	}),
	filaCast({ title: 'tt0000001', person: 'nm0000003', role: 'actor', order: 2 }),
	filaCast({ title: 'tt0000002', person: 'nm0000001', role: 'writer', order: 0 }),
];

const CREDITOS = [
	filaCredit({
		person: 'nm0000001',
		title: 'tt0000001',
		role: 'director',
		order: 0,
		type: 'movie',
		name: 'Todo sobre mi madre',
		original: 'All About My Mother',
		year: 1999,
		runtime: 101,
		rating: 7.6,
		votes: 100000,
	}),
	filaCredit({
		person: 'nm0000001',
		title: 'tt0000003',
		role: 'writer',
		order: 1,
		type: 'movie',
		name: 'Hable con ella',
		original: 'Talk to Her',
		year: 2002,
		runtime: 112,
		rating: 7.9,
		votes: 90000,
	}),
	filaCredit({
		person: 'nm0000002',
		title: 'tt0000001',
		role: 'actor',
		order: 1,
		part: 'Hermana',
		type: 'movie',
		name: 'Todo sobre mi madre',
		original: 'All About My Mother',
		year: 1999,
		runtime: 101,
		rating: 7.6,
		votes: 100000,
	}),
	filaCredit({
		person: 'nm0000002',
		title: 'tt0000004',
		role: 'actor',
		order: 0,
		type: 'movie',
		name: 'Volver',
		original: '',
		year: 2006,
		runtime: 121,
		rating: 8.1,
		votes: 80000,
	}),
	filaCredit({
		person: 'nm0000003',
		title: 'tt0000002',
		role: 'actor',
		order: 0,
		type: 'movie',
		name: 'La ley del deseo',
		original: 'Law of Desire',
		year: 1987,
		runtime: 102,
		rating: 7.1,
		votes: 20000,
	}),
];

function catalogoCine(creditos = CREDITOS) {
	return construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [
					filaTop({ id: 'm1', title: 'Todo sobre mi madre', imdb: 'tt0000001' }),
					filaTop({ id: 'm2', title: 'Volver', imdb: 'tt0000001' }),
					filaTop({ id: 'm3', title: 'La ley del deseo', imdb: 'tt0000002' }),
					filaTop({ id: 'mSin', title: 'Sin imdb' }),
					filaTop({ id: 's1', kind: 'show', title: 'Serie', imdb: 'tt0000010' }),
				],
				children: [
					filaTop({
						id: 'e1',
						kind: 'episode',
						title: 'Episodio',
						parent: 's1',
						index: 1,
						imdb: 'tt0000002',
					}),
				],
			},
		],
		chunkRows: 2,
		cine: {
			built_at: '2026-12-19T08:30:00Z',
			source_at: '2026-12-18T09:00:00Z',
			titles: 2947914,
			people_total: 5528047,
			people: PERSONAS,
			casts: CASTS,
			credits: creditos,
		},
	});
}

test('criterio 14: cine, personas, búsqueda, reparto, imdb y carga en segundo plano', async () => {
	const catalogo = catalogoCine();
	assert.equal(catalogo.manifest.cine.people.length, 2);
	assert.equal(catalogo.manifest.cine.casts.length, 2);
	assert.equal(catalogo.manifest.cine.credits.length, 3);
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const info = almacen.cine();
		assert.ok(info);
		assert.equal(info.construida.toISOString(), '2026-12-19T08:30:00.000Z');
		assert.equal(info.fuente.toISOString(), '2026-12-18T09:00:00.000Z');
		assert.equal(info.titulos, 2947914);
		assert.equal(info.personasTotal, 5528047);
		assert.equal(info.cargada, false);
		assert.equal(almacen.persona('nm0000001'), null);
		assert.equal(almacen.reparto('m1'), null);
		assert.deepEqual(almacen.buscarPersonas('almod'), []);

		await almacen.cargarCine();
		assert.equal(almacen.cine().cargada, true);
		const persona = almacen.persona('nm0000001');
		assert.ok(persona);
		assert.ok(Object.isFrozen(persona));
		assert.equal(persona.name, 'Pedro Almodóvar');
		assert.deepEqual(Object.keys(persona).sort(), COLS_PEOPLE.slice().sort());
		assert.equal(almacen.persona('nm9999999'), null);

		const encontradas = almacen.buscarPersonas('almod');
		assert.equal(encontradas.length, 1);
		assert.equal(encontradas[0].id, 'nm0000001');
		assert.equal(almacen.buscarPersonas('pedro alm')[0].id, 'nm0000001');
		assert.equal(almacen.buscarPersonas('pedro x').length, 0);
		assert.deepEqual(almacen.buscarPersonas('   '), []);

		const reparto = almacen.reparto('m1');
		assert.ok(Object.isFrozen(reparto));
		assert.ok(Object.isFrozen(reparto[0]));
		assert.deepEqual(Object.keys(reparto[0]).sort(), COLS_CASTS.slice().sort());
		assert.deepEqual(reparto.map((fila) => fila.person), [
			'nm0000001', 'nm0000002', 'nm0000003',
		]);
		assert.deepEqual(almacen.reparto('mSin'), []);

		assert.deepEqual([...almacen.elementosPorImdb('tt0000001')], ['m1', 'm2']);
		assert.deepEqual([...almacen.elementosPorImdb('tt0000002')], ['m3']);
		await almacen.cargarHijos('s1');
		assert.deepEqual([...almacen.elementosPorImdb('tt0000002')], ['e1', 'm3']);
		assert.deepEqual([...almacen.elementosPorImdb('tt9999999')], []);
	} finally {
		almacen.cerrar();
	}
});

test('cine se carga en segundo plano después de health y antes de children', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Peli', imdb: 'tt0000001' })],
			details: [{ id: 'm1', summary: 'Resumen' }],
			children: [
				filaTop({ id: 't1', kind: 'season', title: 'Temporada', parent: 'm1', index: 1 }),
			],
		}],
		chunkRows: 1,
		health: {
			checked_at: '2026-12-19T00:00:00Z',
			files: 'ok',
			error: '',
			findings: [{
				check: 'duplicado',
				reason: 'x',
				item: 'm1',
				library: 'plex:library:1',
				detail: '',
				paths: [],
				group: null,
			}],
		},
		cine: {
			people: PERSONAS,
			casts: CASTS,
			credits: CREDITOS,
		},
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await esperarHasta(() => almacen.ficha('m1') !== null
			&& almacen.salud().cargada
			&& almacen.cine().cargada
			&& almacen.hijos('m1') !== null);
		const hashes = servidor.llamadas
			.map((llamada) => {
				const coincidencia = llamada.url.match(/\/api\/biblioteca\/sync\/chunk\/([^/?#]+)$/);
				return coincidencia ? coincidencia[1] : null;
			})
			.filter((hash) => hash !== null);
		const posicion = (hash) => hashes.indexOf(hash);
		const details = catalogo.manifest.libraries[0].details.map((r) => r.hash);
		const health = catalogo.manifest.health.chunks.map((r) => r.hash);
		const gente = [
			...catalogo.manifest.cine.people,
			...catalogo.manifest.cine.casts,
		].map((r) => r.hash);
		const children = catalogo.manifest.libraries[0].children.map((r) => r.hash);
		assert.ok(Math.max(...details.map(posicion)) < Math.min(...health.map(posicion)));
		assert.ok(Math.max(...health.map(posicion)) < Math.min(...gente.map(posicion)));
		assert.ok(Math.max(...gente.map(posicion)) < Math.min(...children.map(posicion)));
	} finally {
		almacen.cerrar();
	}
});

test('alCambiar avisa cine:true si cambia solo un paquete de cine', async () => {
	const creditosCambiados = CREDITOS.map((fila) => (
		fila.title === 'tt0000003' ? { ...fila, name: 'Hable con ella cambiada' } : fila
	));
	const v1 = catalogoCine();
	const v2 = catalogoCine(creditosCambiados);
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2),
	});
	const eventoS = crearEventSourceFalso();
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: eventoS.EventSource,
		sondeo: 60000,
	});
	try {
		await almacen.cargarCine();
		// La carga de fondo sigue pidiendo paquetes tras abrir: se espera a que
		// los pida y aplique todos para que no se cuelen en la cuenta de abajo.
		const hashesBiblioteca = v1.manifest.libraries.flatMap((b) => [...b.details, ...b.children])
			.map((ref) => ref.hash);
		await esperarHasta(() => hashesBiblioteca.every((hash) => (
			servidor.llamadas.some((l) => l.url.includes(hash))
		)));
		for (const id of ['m1', 'm2', 'm3', 'mSin', 's1']) await almacen.cargarFicha(id);
		await almacen.cargarHijos('s1');
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v2.manifest;
		servidor.llamadas.length = 0;
		eventoS.ultima().emitir('version', v2.manifest.version);
		const evento = await cambio;
		assert.equal(evento.version, v2.manifest.version);
		assert.equal(evento.cine, true);
		assert.equal(evento.salud, false);
		assert.equal(evento.bibliotecas.size, 0);
		assert.equal(evento.ids.size, 0);
		const peticiones = servidor.llamadas.filter((l) => l.url.includes('/api/biblioteca/sync/chunk/'));
		assert.equal(peticiones.length, 0);
		const filas = await almacen.filmografia('nm0000001');
		assert.equal(filas[1].name, 'Hable con ella cambiada');
	} finally {
		almacen.cerrar();
	}
});

test('criterio 15: filmografía local por cubo, caché, API y errores', async () => {
	const catalogo = catalogoCine();
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await almacen.cargarCine();
		const refsCreditos = catalogo.manifest.cine.credits;
		const id = 'nm0000002';
		const cubo = fnv32a(id) % refsCreditos.length;
		assert.notEqual(cubo, 0);
		const hashEsperado = refsCreditos[cubo].hash;
		// La carga de fondo del almacén puede pedir a la vez otros paquetes (details, children):
		// solo cuentan los de créditos.
		const hashesCreditos = new Set(refsCreditos.map((ref) => `/api/biblioteca/sync/chunk/${ref.hash}`));
		const esCredito = (l) => hashesCreditos.has(l.url);
		servidor.llamadas.length = 0;
		const filas = await almacen.filmografia(id);
		assert.equal(filas.length, 2);
		assert.ok(Object.isFrozen(filas));
		assert.ok(Object.isFrozen(filas[0]));
		assert.deepEqual(Object.keys(filas[0]).sort(), COLS_CREDITS.slice().sort());
		assert.deepEqual(filas.map((fila) => fila.title), ['tt0000001', 'tt0000004']);
		assert.ok(filas.every((fila) => fila.person === id));
		const peticiones = servidor.llamadas.filter(esCredito);
		assert.equal(peticiones.length, 1);
		assert.equal(peticiones[0].url, `/api/biblioteca/sync/chunk/${hashEsperado}`);

		servidor.llamadas.length = 0;
		const repetidas = await almacen.filmografia(id);
		assert.equal(repetidas.length, 2);
		const peticionesRepetidas = servidor.llamadas.filter(esCredito);
		assert.equal(peticionesRepetidas.length, 0);

		const id2 = 'nm0000003';
		const cubo2 = fnv32a(id2) % refsCreditos.length;
		assert.notEqual(cubo2, 0);
		servidor.llamadas.length = 0;
		const filas2 = await almacen.filmografia(id2);
		assert.equal(filas2.length, 1);
		assert.equal(filas2[0].title, 'tt0000002');
		const peticiones2 = servidor.llamadas.filter(esCredito);
		assert.equal(peticiones2.length, 1);
		assert.equal(peticiones2[0].url, `/api/biblioteca/sync/chunk/${refsCreditos[cubo2].hash}`);

		const conocido = almacen.tituloConocido('tt0000001');
		assert.deepEqual(conocido, {
			title: 'tt0000001',
			type: 'movie',
			name: 'Todo sobre mi madre',
			original: 'All About My Mother',
			year: 1999,
			runtime: 101,
			rating: 7.6,
			votes: 100000,
		});
		assert.equal(almacen.tituloConocido('tt9999999'), null);

		let pedidoRemoto = null;
		servidor.estado.interceptar = (url) => {
			if (url.endsWith('/api/vigilia/cine/people/nm0000777')) {
				pedidoRemoto = url;
				return respuestaJson({
					id: 'nm0000777',
					name: 'Persona remota',
					birth: 0,
					death: 0,
					professions: [],
					credit_count: 1,
					credits: [{
						person: 'nm0000777',
						role: 'actor',
						order: 1,
						part: 'Papel',
						title: {
							id: 'tt0000055',
							type: 'movie',
							name: 'Peli remota',
							original: 'Remote movie',
							year: 2020,
							runtime: 100,
							genres: [],
							rating: 7.5,
							votes: 123,
						},
					}],
				});
			}
			if (url.endsWith('/api/vigilia/cine/people/nm0000404')) {
				return respuestaJson({ error: 'no está en la base de cine' }, 404);
			}
			return undefined;
		};
		servidor.llamadas.length = 0;
		const remotas = await almacen.filmografia('nm0000777');
		assert.equal(pedidoRemoto, '/api/vigilia/cine/people/nm0000777');
		assert.equal(remotas.length, 1);
		assert.deepEqual({ ...remotas[0] }, {
			person: 'nm0000777',
			title: 'tt0000055',
			role: 'actor',
			order: 1,
			part: 'Papel',
			type: 'movie',
			name: 'Peli remota',
			original: 'Remote movie',
			year: 2020,
			runtime: 100,
			rating: 7.5,
			votes: 123,
		});
		await assert.rejects(
			() => almacen.filmografia('nm0000404'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'no-existe',
		);
	} finally {
		almacen.cerrar();
	}

	const servidor2 = crearServidor(catalogo);
	const almacen2 = await abrirAlmacen({
		fetch: servidor2.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await almacen2.cargarCine();
		servidor2.estado.interceptar = (url) => {
			if (url.includes('/api/biblioteca/sync/chunk/')) throw new Error('sin red');
			return undefined;
		};
		await assert.rejects(
			() => almacen2.filmografia('nm0000001'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'red',
		);
	} finally {
		almacen2.cerrar();
	}
});

test('criterio 16: cine null no falla y filmografia va a la API', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno', imdb: 'tt0000001' })],
		}],
		chunkRows: 2,
		cine: null,
	});
	assert.equal(catalogo.manifest.cine, null);
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.equal(almacen.cine(), null);
		await almacen.cargarCine();
		const reparto = almacen.reparto('m1');
		assert.ok(reparto === null || Array.isArray(reparto));
		assert.deepEqual(almacen.reparto('mSin'), []);
		assert.equal(almacen.persona('nm0000001'), null);
		assert.deepEqual(almacen.buscarPersonas('almod'), []);
		servidor.estado.interceptar = (url) => {
			if (url.endsWith('/api/vigilia/cine/people/nm0000009')) {
				return respuestaJson({
					id: 'nm0000009',
					name: 'Remota',
					credits: [{
						person: 'nm0000009',
						role: 'director',
						order: 0,
						part: '',
						title: {
							id: 'tt0000008',
							type: 'short',
							name: 'Corto',
							original: '',
							year: 2000,
							runtime: 20,
							rating: 6,
							votes: 10,
						},
					}],
				});
			}
			if (url.includes('/api/vigilia/cine/titles/tt0000008')) {
				return respuestaJson({ title: { id: 'tt0000008' }, credits: [] });
			}
			if (url.includes('/api/vigilia/cine/search')) {
				return respuestaJson({
					people: [{ id: 'nm0000009', name: 'Remota', credit_count: 1 }],
				});
			}
			return undefined;
		};
		servidor.llamadas.length = 0;
		const filas = await almacen.filmografia('nm0000009');
		assert.equal(filas.length, 1);
		assert.equal(filas[0].title, 'tt0000008');
		assert.ok(servidor.llamadas.some((l) => l.url.endsWith('/api/vigilia/cine/people/nm0000009')));
		const ficha = await almacen.fichaTitulo('tt0000008');
		assert.equal(ficha.title.id, 'tt0000008');
		const personas = await almacen.buscarPersonasRemoto('remota', 5);
		assert.equal(personas.length, 1);
		const busqueda = servidor.llamadas.find((l) => l.url.includes('/api/vigilia/cine/search'));
		assert.ok(busqueda.url.includes('q=remota'));
		assert.ok(busqueda.url.includes('limit=5'));
	} finally {
		almacen.cerrar();
	}
});

test('errores de la API de cine: red y 404', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno' })],
		}],
		chunkRows: 2,
		cine: null,
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		servidor.estado.interceptar = (url) => {
			if (url.includes('/api/vigilia/cine/')) throw new Error('sin red');
			return undefined;
		};
		await assert.rejects(
			() => almacen.buscarPersonasRemoto('x'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'red',
		);
		await assert.rejects(
			() => almacen.fichaTitulo('tt0000001'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'red',
		);
		servidor.estado.interceptar = (url) => {
			if (url.includes('/api/vigilia/cine/titles/')) {
				return respuestaTexto('{"error":"no"}', 404);
			}
			return undefined;
		};
		await assert.rejects(
			() => almacen.fichaTitulo('tt0000999'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'no-existe',
		);
	} finally {
		almacen.cerrar();
	}
});


function crearCatalogoCacheCreditos() {
	const total = 9;
	const ids = new Array(total);
	let n = 0;
	let encontrados = 0;
	while (encontrados < total) {
		const id = `nm${String(n++).padStart(7, '0')}`;
		const cubo = fnv32a(id) % total;
		if (!ids[cubo]) {
			ids[cubo] = id;
			encontrados++;
		}
	}
	const personas = ids.map((id, i) => filaPeople({
		id,
		name: `Persona ${i}`,
		credits: 1,
		owned: 0,
	}));
	const credits = ids.map((id, i) => filaCredit({
		person: id,
		title: `tt${String(i).padStart(7, '0')}`,
		role: 'actor',
		order: 0,
		type: 'movie',
		name: `Peli ${i}`,
		original: '',
		year: 2000,
		runtime: 100,
		rating: 7,
		votes: 10,
	}));
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno' })],
		}],
		chunkRows: 1,
		cine: { people: personas, casts: [], credits },
	});
	return { catalogo, ids, refs: catalogo.manifest.cine.credits };
}

function pedidosCredito(servidor, refs) {
	const hashes = new Set(refs.map((ref) => ref.hash));
	const cuenta = new Map();
	for (const llamada of servidor.llamadas) {
		const coincidencia = llamada.url.match(/\/api\/biblioteca\/sync\/chunk\/([^/?#]+)$/);
		if (!coincidencia || !hashes.has(coincidencia[1])) continue;
		const hash = coincidencia[1];
		cuenta.set(hash, (cuenta.get(hash) || 0) + 1);
	}
	return cuenta;
}

async function abrirCacheCreditos() {
	const { catalogo, ids, refs } = crearCatalogoCacheCreditos();
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	await almacen.cargarCine();
	servidor.llamadas.length = 0;
	return { almacen, servidor, ids, refs };
}

test('caché de credits: 8 paquetes, pedir 9 cubos vuelve a pedir el primero', async () => {
	const { almacen, servidor, ids, refs } = await abrirCacheCreditos();
	try {
		for (let b = 0; b < 9; b++) {
			const filas = await almacen.filmografia(ids[b]);
			assert.equal(filas.length, 1);
			assert.equal(filas[0].title, `tt${String(b).padStart(7, '0')}`);
		}
		let cuenta = pedidosCredito(servidor, refs);
		for (const ref of refs) assert.equal(cuenta.get(ref.hash), 1);
		servidor.llamadas.length = 0;
		const repetidas = await almacen.filmografia(ids[0]);
		assert.equal(repetidas.length, 1);
		cuenta = pedidosCredito(servidor, refs);
		assert.equal(cuenta.get(refs[0].hash), 1);
	} finally {
		almacen.cerrar();
	}
});

test('caché de credits: un uso intermedio lo marca como reciente', async () => {
	const { almacen, servidor, ids, refs } = await abrirCacheCreditos();
	try {
		for (let b = 0; b < 8; b++) await almacen.filmografia(ids[b]);
		servidor.llamadas.length = 0;
		await almacen.filmografia(ids[0]);
		assert.equal(pedidosCredito(servidor, refs).size, 0);
		servidor.llamadas.length = 0;
		await almacen.filmografia(ids[8]);
		let cuenta = pedidosCredito(servidor, refs);
		assert.equal(cuenta.get(refs[8].hash), 1);
		assert.equal(cuenta.get(refs[1].hash), undefined);
		servidor.llamadas.length = 0;
		await almacen.filmografia(ids[1]);
		cuenta = pedidosCredito(servidor, refs);
		assert.equal(cuenta.get(refs[1].hash), 1);
		servidor.llamadas.length = 0;
		await almacen.filmografia(ids[0]);
		assert.equal(pedidosCredito(servidor, refs).size, 0);
	} finally {
		almacen.cerrar();
	}
});

test('manifiesto de cine sin hash en una ref da un error explícito', async () => {
	for (const familia of ['people', 'casts', 'credits']) {
		const catalogo = catalogoCine();
		const manifiesto = JSON.parse(JSON.stringify(catalogo.manifest));
		manifiesto.cine[familia][0] = { rows: 1 };
		const servidor = crearServidor({ manifiesto, paquetes: catalogo.paquetes });
		await assert.rejects(
			() => abrirAlmacen({
				fetch: servidor.fetch,
				almacenamiento: crearAlmacenamiento(),
				EventSource: null,
				sondeo: 60000,
			}),
			(error) => error instanceof Error
				&& /hash/i.test(error.message)
				&& error.message.includes(familia),
		);
	}
});

test('cargarCine y filmografia rechazan con ErrorAlmacen y conservan tipo roto', async () => {
	const catalogo = catalogoCine();
	const servidorRed = crearServidor(catalogo);
	const almacenRed = await abrirAlmacen({
		fetch: servidorRed.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		servidorRed.estado.interceptar = (url) => {
			if (url.includes('/api/biblioteca/sync/chunk/')) throw new Error('sin red');
			return undefined;
		};
		await assert.rejects(
			() => almacenRed.cargarCine(),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'red',
		);
	} finally {
		almacenRed.cerrar();
	}

	const servidorRoto = crearServidor(catalogo);
	const hashPeople = catalogo.manifest.cine.people[0].hash;
	servidorRoto.estado.respuestasPaquete.set(hashPeople, respuestaTexto('{no es json', 200));
	const almacenRoto = await abrirAlmacen({
		fetch: servidorRoto.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await assert.rejects(
			() => almacenRoto.cargarCine(),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'roto',
		);
	} finally {
		almacenRoto.cerrar();
	}

	const servidorCreditoRoto = crearServidor(catalogo);
	const almacenCreditoRoto = await abrirAlmacen({
		fetch: servidorCreditoRoto.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await almacenCreditoRoto.cargarCine();
		const refs = catalogo.manifest.cine.credits;
		const id = 'nm0000002';
		const cubo = fnv32a(id) % refs.length;
		servidorCreditoRoto.estado.respuestasPaquete.set(
			refs[cubo].hash,
			respuestaTexto('{no es json', 200),
		);
		await assert.rejects(
			() => almacenCreditoRoto.filmografia(id),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'roto',
		);
	} finally {
		almacenCreditoRoto.cerrar();
	}
});

test('buscarPersonasRemoto con respuesta mal formada da ErrorAlmacen tipo red', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno' })],
		}],
		chunkRows: 2,
		cine: null,
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		servidor.estado.interceptar = (url) => {
			if (url.includes('/api/vigilia/cine/search')) return respuestaJson({ error: 'forma rara' });
			return undefined;
		};
		await assert.rejects(
			() => almacen.buscarPersonasRemoto('x'),
			(error) => error instanceof ErrorAlmacen && error.tipo === 'red',
		);
	} finally {
		almacen.cerrar();
	}
});


function manifiestoConCine(extraCine = {}, opciones = {}) {
	return construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno', imdb: 'tt0000001' })],
		}],
		chunkRows: opciones.chunkRows ?? 1,
		cine: {
			people: [
				filaPeople({ id: 'nm0000001', name: 'Ana', photo: 'tmdb-ana' }),
				filaPeople({ id: 'tm0000002', name: 'Beto', owned: 1 }),
			],
			casts: [
				filaCast({ title: 'tt0000001', person: 'nm0000001', role: 'director', order: 0, extra: false }),
				filaCast({ title: 'tt0000001', person: 'tm0000002', role: 'actor', order: 1, part: 'Extra', extra: true }),
			],
			credits: [],
			...extraCine,
		},
	});
}

function quitarColumnaDeFamilia(catalogo, familia, columna) {
	const manifiesto = JSON.parse(JSON.stringify(catalogo.manifest));
	const paquetes = new Map(catalogo.paquetes);
	for (const ref of manifiesto.cine[familia]) {
		const cuerpo = JSON.parse(paquetes.get(ref.hash));
		const indice = cuerpo.cols.indexOf(columna);
		cuerpo.cols.splice(indice, 1);
		cuerpo.rows = cuerpo.rows.map((fila) => fila.filter((_, i) => i !== indice));
		const texto = JSON.stringify(cuerpo);
		const hash = createHash('sha256').update(texto, 'utf8').digest('hex');
		paquetes.delete(ref.hash);
		paquetes.set(hash, texto);
		ref.hash = hash;
	}
	return { manifiesto, paquetes };
}

test('criterio octava: repartoCompleto pide solo el cubo del título y lo reutiliza', async () => {
	const fullcasts = [
		filaFullCast({
			title: 'tt0000001', person: 'nm0000001', name: 'Ana Directora',
			photo: 'tmdb-ana', role: 'director', order: 0, part: '', extra: false,
		}),
		filaFullCast({
			title: 'tt0000001', person: 'tm0000002', name: 'Beto Actor',
			photo: '', role: 'actor', order: 1, part: 'Protagonista', extra: false,
		}),
		filaFullCast({
			title: 'tt0000002', person: 'tm0000003', name: 'Carla Figurante',
			photo: 'tmdb-carla', role: 'actor', order: 2, part: 'Sin acreditar', extra: true,
		}),
	];
	const catalogo = manifiestoConCine({ fullcasts }, { chunkRows: 2 });
	const refs = catalogo.manifest.cine.fullcasts;
	assert.equal(refs.length, 2);
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const titleId = 'tt0000001';
		const cubo = fnv32a(titleId) % refs.length;
		const hashes = new Set(refs.map((ref) => `/api/biblioteca/sync/chunk/${ref.hash}`));
		servidor.llamadas.length = 0;
		const filas = await almacen.repartoCompleto(titleId);
		assert.ok(Object.isFrozen(filas));
		assert.equal(filas.length, 2);
		assert.ok(filas.every((fila) => Object.isFrozen(fila)));
		assert.deepEqual(filas.map((fila) => fila.person), ['nm0000001', 'tm0000002']);
		assert.deepEqual(Object.keys(filas[0]).sort(), [
			'extra', 'name', 'order', 'part', 'person', 'photo', 'role',
		]);
		assert.equal(filas[0].photo, 'tmdb-ana');
		const peticiones = servidor.llamadas.filter((llamada) => hashes.has(llamada.url));
		assert.equal(peticiones.length, 1);
		assert.equal(peticiones[0].url, `/api/biblioteca/sync/chunk/${refs[cubo].hash}`);
		servidor.llamadas.length = 0;
		const repetidas = await almacen.repartoCompleto(titleId);
		assert.equal(repetidas, filas);
		assert.equal(servidor.llamadas.filter((llamada) => hashes.has(llamada.url)).length, 0);

		if (cubo !== (fnv32a('tt0000002') % refs.length)) {
			servidor.llamadas.length = 0;
			const otras = await almacen.repartoCompleto('tt0000002');
			assert.equal(otras.length, 1);
			assert.equal(otras[0].extra, true);
			assert.equal(servidor.llamadas.filter((llamada) => hashes.has(llamada.url)).length, 1);
		}
	} finally {
		almacen.cerrar();
	}
});

test('criterio octava: sin fullcasts en el manifiesto repartoCompleto devuelve []', async () => {
	const catalogo = manifiestoConCine();
	const manifiesto = JSON.parse(JSON.stringify(catalogo.manifest));
	delete manifiesto.cine.fullcasts;
	const servidor = crearServidor({ manifiesto, paquetes: catalogo.paquetes });
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.deepEqual(await almacen.repartoCompleto('tt0000001'), []);
	} finally {
		almacen.cerrar();
	}
});

test('criterio octava: repartoCompleto falla con ErrorAlmacen de red si no puede bajar el paquete', async () => {
	const fullcasts = [
		filaFullCast({
			title: 'tt0000001', person: 'nm0000001', name: 'Ana Directora',
			role: 'director', order: 0, extra: false,
		}),
	];
	const catalogo = manifiestoConCine({ fullcasts });
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const refs = catalogo.manifest.cine.fullcasts;
		const hashes = new Set(refs.map((ref) => `/api/biblioteca/sync/chunk/${ref.hash}`));
		servidor.estado.interceptar = (url) => {
			if (hashes.has(url)) throw new Error('sin red');
			return undefined;
		};
		await assert.rejects(
			() => almacen.repartoCompleto('tt0000001'),
			(error) => error instanceof ErrorAlmacen
				&& error.tipo === 'red'
				&& /Sin red al pedir el paquete/.test(error.message),
		);
	} finally {
		almacen.cerrar();
	}
});

test('octava: people y casts leen photo y extra; versiones anteriores valen "" y false', async () => {
	const catalogo = manifiestoConCine();
	const sinPhoto = quitarColumnaDeFamilia(catalogo, 'people', 'photo');
	const sinExtra = quitarColumnaDeFamilia(
		{ manifest: sinPhoto.manifiesto, paquetes: sinPhoto.paquetes },
		'casts',
		'extra',
	);
	const servidor = crearServidor(sinExtra);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await almacen.cargarCine();
		const persona = almacen.persona('nm0000001');
		assert.ok(persona);
		assert.equal(persona.photo, '');
		assert.ok(Object.keys(persona).includes('photo'));
		const reparto = almacen.reparto('m1');
		assert.ok(Array.isArray(reparto));
		assert.equal(reparto[0].extra, false);
		assert.ok(Object.keys(reparto[0]).includes('extra'));
		assert.equal(almacen.persona('tm0000002').name, 'Beto');
		assert.equal(almacen.buscarPersonas('beto')[0].id, 'tm0000002');
	} finally {
		almacen.cerrar();
	}
});
