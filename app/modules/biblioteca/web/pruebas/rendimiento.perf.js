import test from 'node:test';
import assert from 'node:assert/strict';
import { abrirAlmacen } from '../js/datos/almacen.js';
import {
	crearAlmacenamiento,
	crearEventSourceFalso,
	crearServidor,
	construirCatalogo,
	filaCast,
	filaPeople,
	filaTop,
} from './ayuda.js';
import {
	ErrorBloqueo,
	afirmarLimite,
	conReintentos,
	esperar,
	medirConHistograma,
} from './bloqueo.js';

const TOTAL = 70000;
// p95 máximo de una búsqueda sobre 70.000 filas (objetivo de velocidad del contrato).
const LIMITE_BUSQUEDA_P95_MS = 15;

function filasPeliculas(titulo = 'La luz del río') {
	const filas = new Array(TOTAL);
	for (let i = 0; i < TOTAL; i++) {
		const numero = String(i).padStart(5, '0');
		filas[i] = filaTop({
			id: `plex:item:${i}`,
			title: `${titulo} ${numero}`,
			sort: `${titulo.toLowerCase()} ${numero}`,
			year: 1950 + (i % 70),
			added: 1700000000 + i,
			size: 1000 + i,
		});
	}
	return filas;
}

function unionPaquetes(...catalogos) {
	const paquetes = new Map();
	for (const catalogo of catalogos) {
		for (const [hash, cuerpo] of catalogo.paquetes) paquetes.set(hash, cuerpo);
	}
	return paquetes;
}

test('rendimiento: primera lista ordenada de 70.000 filas tarda 30 ms o menos en los cuatro órdenes y ambos sentidos', conReintentos(async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: filasPeliculas(),
		}],
		chunkRows: 4000,
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		await new Promise((resolve) => setTimeout(resolve, 0));
		for (const orden of ['titulo', 'anio', 'anadido', 'tamano']) {
			for (const desc of [false, true]) {
				const inicio = performance.now();
				const lista = almacen.elementos('plex:library:1', orden, desc);
				const transcurrido = performance.now() - inicio;
				assert.equal(lista.length, TOTAL);
				afirmarLimite(transcurrido, `primera lista ${orden} (desc=${desc})`);
			}
		}
	} finally {
		almacen.cerrar();
	}
}));

test('rendimiento: abrir 70.000 filas no bloquea más de 30 ms por tarea', conReintentos(async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: filasPeliculas(),
		}],
		chunkRows: 4000,
	});
	const servidor = crearServidor(catalogo);
	let almacen;
	const maximo = await medirConHistograma(async () => {
		almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
	});
	try {
		assert.equal(almacen.elementos('plex:library:1').length, TOTAL);
		afirmarLimite(maximo, 'tarea síncrona al abrir');
	} finally {
		almacen.cerrar();
	}
}));

test('rendimiento: reconstruir índices en una actualización de 70.000 filas no bloquea más de 30 ms', conReintentos(async () => {
	const filasV1 = filasPeliculas();
	const filasV2 = filasV1.slice();
	filasV2[12345] = {
		...filasV1[12345],
		title: `${filasV1[12345].title} cambiada`,
		sort: `${filasV1[12345].sort} cambiada`,
	};
	const v1 = construirCatalogo({
		bibliotecas: [{ id: 'plex:library:1', name: 'PELIS', kind: 'movie', top: filasV1 }],
		chunkRows: 4000,
	});
	const v2 = construirCatalogo({
		bibliotecas: [{ id: 'plex:library:1', name: 'PELIS', kind: 'movie', top: filasV2 }],
		chunkRows: 4000,
	});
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
		await esperar(0);
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v2.manifest;
		const maximo = await medirConHistograma(async () => {
			eventoS.ultima().emitir('version', v2.manifest.version);
			await cambio;
		});
		assert.equal(almacen.version, v2.manifest.version);
		assert.ok(almacen.elemento('plex:item:12345').title.endsWith('cambiada'));
		afirmarLimite(maximo, 'tarea síncrona al reconstruir índices');
	} finally {
		almacen.cerrar();
	}
}));

test('rendimiento: actualización completa de 70.000 filas (todos los paquetes cambian) no bloquea más de 30 ms', conReintentos(async () => {
	const v1 = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: filasPeliculas('La luz del río'),
		}],
		chunkRows: 4000,
	});
	const v2 = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: filasPeliculas('Otra luz distinta'),
		}],
		chunkRows: 4000,
	});
	const refsV1 = v1.manifest.libraries[0].top;
	const refsV2 = v2.manifest.libraries[0].top;
	assert.equal(refsV1.length, refsV2.length);
	assert.ok(refsV1.every((ref, i) => ref.hash !== refsV2[i].hash));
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
		await esperar(0);
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v2.manifest;
		const maximo = await medirConHistograma(async () => {
			eventoS.ultima().emitir('version', v2.manifest.version);
			await cambio;
		});
		assert.equal(almacen.version, v2.manifest.version);
		assert.ok(almacen.elemento('plex:item:0').title.startsWith('Otra luz distinta'));
		afirmarLimite(maximo, 'tarea síncrona en actualización completa');
	} finally {
		almacen.cerrar();
	}
}));

test('rendimiento: cargar 70.000 hijos repartidos en cubos no bloquea más de 30 ms', conReintentos(async () => {
	const raices = 70;
	const porRaiz = 1000;
	const top = new Array(raices);
	const children = [];
	for (let r = 0; r < raices; r++) {
		const numeroRaiz = String(r).padStart(3, '0');
		top[r] = filaTop({
			id: `s${r}`,
			kind: 'show',
			title: `Serie ${numeroRaiz}`,
			sort: `serie ${numeroRaiz}`,
			year: 2000 + r,
		});
		for (let j = 0; j < porRaiz; j++) {
			const numero = String(j).padStart(5, '0');
			children.push(filaTop({
				id: `e${r}-${numero}`,
				kind: 'episode',
				title: `Episodio ${numero}`,
				sort: `episodio ${numero}`,
				parent: `s${r}`,
				index: j,
			}));
		}
	}
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:2',
			name: 'SERIES',
			kind: 'show',
			top,
			children,
		}],
		chunkRows: 4000,
	});
	assert.ok(catalogo.manifest.libraries[0].children.length > 1);
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const maximo = await medirConHistograma(async () => {
			for (let r = 0; r < raices; r++) await almacen.cargarHijos(`s${r}`);
		});
		assert.equal(almacen.hijos('s0').length, porRaiz);
		assert.equal(almacen.elemento('e69-00999').id, 'e69-00999');
		afirmarLimite(maximo, 'tarea síncrona al cargar hijos');
	} finally {
		almacen.cerrar();
	}
}));

test('criterio 13: 20.000 hallazgos cargan sin tareas de más de 30 ms', conReintentos(async () => {
	const TOTAL = 20000;
	const hallazgos = new Array(TOTAL);
	for (let i = 0; i < TOTAL; i++) {
		hallazgos[i] = {
			check: i % 2 === 0 ? 'duplicado' : 'baja_resolucion',
			reason: 'sintetico',
			item: `plex:item:${i}`,
			library: 'plex:library:1',
			detail: `detalle ${i}`,
			paths: [`/p/${i}.mkv`],
			group: i % 2 === 0 ? { id: `grupo:${i}` } : null,
		};
	}
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno' })],
		}],
		chunkRows: 4000,
		health: {
			checked_at: '2026-12-18T10:00:00Z',
			files: 'ok',
			error: '',
			findings: hallazgos,
		},
	});
	assert.equal(catalogo.manifest.health.chunks.length, 5);
	const servidor = crearServidor(catalogo);
	let almacen;
	const maximo = await medirConHistograma(async () => {
		almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
		await almacen.cargarSalud();
	});
	try {
		assert.equal(almacen.salud().total, TOTAL);
		assert.equal(almacen.salud().cargada, true);
		assert.equal(almacen.hallazgos('duplicado').length, TOTAL / 2);
		assert.equal(almacen.hallazgos('baja_resolucion').length, TOTAL / 2);
		assert.equal(almacen.hallazgosDe('plex:item:0').length, 1);
		assert.equal(almacen.hallazgosDe('plex:item:0')[0].detail, 'detalle 0');
		assert.equal(almacen.grupo('grupo:0').item, 'plex:item:0');
		afirmarLimite(maximo, 'tarea síncrona al cargar salud');
	} finally {
		if (almacen) almacen.cerrar();
	}
}));

test('criterio 17: 51.500 personas y 100.000 casts cargan sin tareas de más de 30 ms', conReintentos(async () => {
	const TOTAL_PERSONAS = 51500;
	const TOTAL_CASTS = 100000;
	const personas = new Array(TOTAL_PERSONAS);
	for (let i = 0; i < TOTAL_PERSONAS; i++) {
		personas[i] = filaPeople({
			id: `nm${String(i).padStart(7, '0')}`,
			name: `Persona ${i} Apellido`,
			birth: 1950,
			death: i % 10 === 0 ? 2020 : 0,
			professions: ['actor'],
			credits: i,
			owned: i % 3,
		});
	}
	const casts = new Array(TOTAL_CASTS);
	for (let i = 0; i < TOTAL_CASTS; i++) {
		casts[i] = filaCast({
			title: `tt${String(i % 20000).padStart(7, '0')}`,
			person: `nm${String(i % TOTAL_PERSONAS).padStart(7, '0')}`,
			role: 'actor',
			order: i,
			part: '',
		});
	}
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: 'Uno', imdb: 'tt0000001' })],
		}],
		chunkRows: 4000,
		cine: {
			people: personas,
			casts,
			credits: [],
		},
	});
	assert.equal(catalogo.manifest.cine.people.length, 13);
	assert.equal(catalogo.manifest.cine.casts.length, 25);
	const servidor = crearServidor(catalogo);
	let almacen;
	const maximo = await medirConHistograma(async () => {
		almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
		await almacen.cargarCine();
	});
	try {
		assert.equal(almacen.cine().cargada, true);
		assert.ok(almacen.persona('nm0000001'));
		assert.equal(almacen.buscarPersonas('persona 51499')[0].id, 'nm0051499');
		assert.equal(almacen.reparto('m1').length, 5);
		afirmarLimite(maximo, 'tarea síncrona al cargar cine');
		for (const consulta of ['a', 'pe']) {
			const maximoBusqueda = await medirConHistograma(() => {
				assert.equal(almacen.buscarPersonas(consulta).length, 20);
			});
			afirmarLimite(maximoBusqueda, `buscarPersonas(${JSON.stringify(consulta)})`);
		}
	} finally {
		if (almacen) almacen.cerrar();
	}
}));

test('rendimiento: búsqueda sobre 70.000 filas con títulos realistas cumple p95 ≤ 15 ms', conReintentos(async () => {
	const total = 70000;
	const top = new Array(total);
	for (let i = 0; i < total; i++) {
		const numero = String(i).padStart(5, '0');
		const conAmor = i % 3 === 0;
		const title = conAmor ? `El amor en la luz del río ${numero}` : `La luz del río ${numero}`;
		const sort = conAmor
			? `el amor en la luz del rio ${numero}`
			: `la luz del rio ${numero}`;
		top[i] = filaTop({
			id: `plex:item:${i}`,
			title,
			sort,
			year: 1950 + (i % 70),
			added: 1700000000 + i,
			size: 1000 + i,
		});
	}
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top,
		}],
		chunkRows: 4000,
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.equal(almacen.buscar('la').total, total);
		assert.equal(almacen.buscar('el amor').total, 23334);
		const anio = almacen.buscar('2010');
		assert.ok(anio.total >= 1000);
		assert.equal(anio.grupos[0].filas.length, 200);
		const consultas = ['la', 'el amor', '2010'];
		for (const consulta of consultas) {
			const tiempos = [];
			for (let k = 0; k < 20; k++) {
				const inicio = performance.now();
				almacen.buscar(consulta);
				tiempos.push(performance.now() - inicio);
			}
			tiempos.sort((a, b) => a - b);
			const p95 = tiempos[Math.ceil(tiempos.length * 0.95) - 1];
			if (p95 > LIMITE_BUSQUEDA_P95_MS) {
				throw new ErrorBloqueo(`búsqueda «${consulta}»: p95 de ${p95.toFixed(2)} ms (límite ${LIMITE_BUSQUEDA_P95_MS} ms)`);
			}
		}
		const puntual = almacen.buscar('69999');
		assert.equal(puntual.total, 1);
		assert.equal(puntual.grupos[0].filas[0].id, 'plex:item:69999');
	} finally {
		almacen.cerrar();
	}
}));
