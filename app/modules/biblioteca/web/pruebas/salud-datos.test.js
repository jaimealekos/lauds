import test from 'node:test';
import assert from 'node:assert/strict';
import { abrirAlmacen } from '../js/datos/almacen.js';
import {
	crearAlmacenamiento,
	crearEventSourceFalso,
	crearServidor,
	construirCatalogo,
	esperarHasta,
	filaDetails,
	filaTop,
	respuestaTexto,
} from './ayuda.js';

function unionPaquetes(...catalogos) {
	const paquetes = new Map();
	for (const catalogo of catalogos) {
		for (const [hash, cuerpo] of catalogo.paquetes) paquetes.set(hash, cuerpo);
	}
	return paquetes;
}

function esperar(milisegundos) {
	return new Promise((resolve) => setTimeout(resolve, milisegundos));
}

const HALLAZGOS_BASE = [
	{
		check: 'sin_identificar',
		reason: 'sin_datos',
		item: '',
		library: 'plex:library:1',
		detail: '',
		paths: ['/x.mkv'],
		group: null,
	},
	{
		check: 'duplicado',
		reason: 'mismo_hash',
		item: 'm1',
		library: 'plex:library:1',
		detail: 'uno',
		paths: ['/a.mkv'],
		group: { id: 'g1' },
	},
	{
		check: 'duplicado',
		reason: 'mismo_hash',
		item: 'm1',
		library: 'plex:library:1',
		detail: 'dos',
		paths: ['/b.mkv'],
		group: { id: 'g2' },
	},
];

function catalogoConSalud(titulo, hallazgos = HALLAZGOS_BASE, extras = {}) {
	return construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [filaTop({ id: 'm1', title: titulo })],
		}],
		chunkRows: 2,
		health: {
			checked_at: extras.checked_at || '2026-12-18T10:00:00Z',
			files: extras.files || 'ok',
			error: extras.error || '',
			findings: hallazgos,
		},
	});
}

test('criterio 11: salud, hallazgos, hallazgosDe, grupo y cambio solo de salud', async () => {
	const cambiados = HALLAZGOS_BASE.map((fila) => (
		fila.detail === 'dos' ? { ...fila, detail: 'dos cambiado' } : fila
	));
	const v1 = catalogoConSalud('Uno');
	const v2 = catalogoConSalud('Uno', cambiados, { checked_at: '2026-12-18T11:00:00Z' });
	assert.equal(v1.manifest.health.chunks.length, 2);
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
		const inicial = almacen.salud();
		assert.ok(inicial);
		assert.equal(inicial.comprobado instanceof Date, true);
		assert.equal(inicial.comprobado.toISOString(), '2026-12-18T10:00:00.000Z');
		assert.equal(inicial.disco, 'ok');
		assert.equal(inicial.error, '');
		assert.deepEqual(inicial.cuentas, { sin_identificar: 1, duplicado: 2 });
		assert.equal(inicial.total, 3);
		assert.equal(inicial.cargada, false);
		assert.equal(almacen.hallazgos('duplicado'), null);
		assert.equal(almacen.hallazgosDe('m1'), null);
		assert.equal(almacen.grupo('g1'), null);

		await almacen.cargarSalud();
		assert.equal(almacen.salud().cargada, true);
		const duplicados = almacen.hallazgos('duplicado');
		assert.ok(Object.isFrozen(duplicados));
		assert.deepEqual(duplicados.map((fila) => fila.detail), ['uno', 'dos']);
		assert.ok(Object.isFrozen(duplicados[0]));
		assert.deepEqual(Object.keys(duplicados[0]).sort(), [
			'check', 'detail', 'group', 'item', 'library', 'paths', 'reason',
		]);
		assert.equal('lib' in duplicados[0], false);
		const deItem = almacen.hallazgosDe('m1');
		assert.ok(Object.isFrozen(deItem));
		assert.deepEqual(deItem.map((fila) => fila.detail), ['uno', 'dos']);
		assert.deepEqual(almacen.hallazgosDe('desconocido'), []);
		assert.equal(almacen.grupo('g1').detail, 'uno');
		assert.equal(almacen.grupo('g2').detail, 'dos');
		assert.equal(almacen.grupo('no-existe'), null);
		assert.deepEqual(almacen.hallazgos('no-existe'), []);
		assert.ok(Object.isFrozen(almacen.hallazgos('no-existe')));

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
		assert.equal(evento.salud, true);
		assert.equal(evento.bibliotecas.size, 0);
		assert.equal(evento.ids.size, 0);
		const peticiones = servidor.llamadas.filter((l) => l.url.includes('/api/biblioteca/sync/chunk/'));
		const refs1 = v1.manifest.health.chunks;
		const refs2 = v2.manifest.health.chunks;
		const cambiadas = refs2.filter((ref, i) => ref.hash !== refs1[i].hash);
		assert.equal(cambiadas.length, 1);
		assert.equal(peticiones.length, 1);
		assert.ok(peticiones[0].url.endsWith(`/api/biblioteca/sync/chunk/${cambiadas[0].hash}`));
		assert.equal(almacen.grupo('g2').detail, 'dos cambiado');
		assert.equal(almacen.salud().comprobado.toISOString(), '2026-12-18T11:00:00.000Z');
		assert.equal(almacen.elemento('m1').title, 'Uno');
	} finally {
		almacen.cerrar();
	}
});

test('criterio 12: manifiesto con health null o ausente no falla', async () => {
	for (const conNull of [true, false]) {
		const opciones = {
			bibliotecas: [{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [filaTop({ id: 'm1', title: 'Uno' })],
			}],
		};
		if (conNull) opciones.health = null;
		const catalogo = construirCatalogo(opciones);
		const servidor = crearServidor(catalogo);
		const almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
		try {
			assert.equal(almacen.salud(), null);
			assert.equal(almacen.hallazgos('duplicado'), null);
			assert.equal(almacen.hallazgosDe('m1'), null);
			assert.equal(almacen.grupo('g1'), null);
			await almacen.cargarSalud();
			await esperar(10);
			assert.equal(almacen.salud(), null);
			assert.equal(almacen.estado.error, '');
			assert.equal(almacen.elemento('m1').title, 'Uno');
		} finally {
			almacen.cerrar();
		}
	}
});

test('health sin cargar no bloquea ni aborta la actualización de versión', async () => {
	const cambiados = HALLAZGOS_BASE.map((fila) => (
		fila.detail === 'dos' ? { ...fila, detail: 'dos nuevo' } : fila
	));
	const v1 = catalogoConSalud('Uno');
	const v2 = catalogoConSalud('Uno', cambiados, { checked_at: '2026-12-18T12:00:00Z' });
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
		assert.equal(almacen.salud().cargada, false);
		for (const ref of v2.manifest.health.chunks) {
			servidor.estado.respuestasPaquete.set(ref.hash, () => respuestaTexto('error', 500));
		}
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		const evento = await Promise.race([
			cambio,
			esperar(500).then(() => {
				throw new Error('la actualización esperó a los paquetes health');
			}),
		]);
		assert.equal(evento.version, v2.manifest.version);
		assert.equal(evento.salud, true);
		assert.equal(almacen.version, v2.manifest.version);
		assert.equal(almacen.salud().comprobado.toISOString(), '2026-12-18T12:00:00.000Z');
		await esperarHasta(() => almacen.estado.error !== '');
		assert.equal(almacen.version, v2.manifest.version);
		assert.equal(almacen.salud().cargada, false);
	} finally {
		almacen.cerrar();
	}
});

test('alCambiar avisa salud:true si solo cambian checked_at, files o error con los mismos paquetes', async () => {
	const base = catalogoConSalud('Uno');
	const conFiles = catalogoConSalud('Uno', HALLAZGOS_BASE, { files: 'error' });
	const conError = catalogoConSalud('Uno', HALLAZGOS_BASE, { error: 'disco lleno' });
	const variantes = [
		{
			nombre: 'checked_at',
			manifiesto: {
				...base.manifest,
				version: 'fedcba9876543210',
				health: {
					...base.manifest.health,
					checked_at: '2026-12-18T13:00:00Z',
				},
			},
		},
		{ nombre: 'files', manifiesto: conFiles.manifest },
		{ nombre: 'error', manifiesto: conError.manifest },
	];
	for (const { nombre, manifiesto } of variantes) {
		assert.notEqual(manifiesto.version, base.manifest.version, nombre);
		const servidor = crearServidor({
			manifiesto: base.manifest,
			paquetes: base.paquetes,
		});
		const eventoS = crearEventSourceFalso();
		const almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: eventoS.EventSource,
			sondeo: 60000,
		});
		try {
			await almacen.cargarSalud();
			let aplicar;
			const cambio = new Promise((resolve) => {
				aplicar = resolve;
			});
			almacen.alCambiar((evento) => aplicar(evento));
			servidor.estado.manifiesto = manifiesto;
			servidor.llamadas.length = 0;
			eventoS.ultima().emitir('version', manifiesto.version);
			const evento = await cambio;
			assert.equal(evento.version, manifiesto.version, nombre);
			assert.equal(evento.salud, true, nombre);
			assert.equal(evento.bibliotecas.size, 0, nombre);
			assert.equal(evento.ids.size, 0, nombre);
			const peticiones = servidor.llamadas.filter((l) => l.url.includes('/api/biblioteca/sync/chunk/'));
			assert.equal(peticiones.length, 0, nombre);
			if (nombre === 'checked_at') {
				assert.equal(almacen.salud().comprobado.toISOString(), '2026-12-18T13:00:00.000Z');
			} else if (nombre === 'files') {
				assert.equal(almacen.salud().disco, 'error');
			} else {
				assert.equal(almacen.salud().error, 'disco lleno');
			}
		} finally {
			almacen.cerrar();
		}
	}
});

test('carga en segundo plano en orden: details, health y children', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [filaTop({ id: 'm1', title: 'Peli' })],
				details: [filaDetails({ id: 'm1', summary: 'Resumen' })],
			},
			{
				id: 'plex:library:2',
				name: 'SERIES',
				kind: 'show',
				top: [filaTop({ id: 's1', kind: 'show', title: 'Serie' })],
				children: [
					filaTop({ id: 't1', kind: 'season', title: 'Temporada 1', parent: 's1', index: 1 }),
				],
				details: [filaDetails({ id: 's1', summary: 'Serie' })],
			},
		],
		chunkRows: 1,
		health: {
			checked_at: '2026-12-18T10:00:00Z',
			files: 'ok',
			error: '',
			findings: HALLAZGOS_BASE,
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
			&& almacen.ficha('s1') !== null
			&& almacen.hijos('s1') !== null
			&& almacen.salud().cargada);
		const hashesCargados = servidor.llamadas
			.map((llamada) => {
				const coincidencia = llamada.url.match(/\/api\/biblioteca\/sync\/chunk\/([^/?#]+)$/);
				return coincidencia ? coincidencia[1] : null;
			})
			.filter((hash) => hash !== null);
		const posicion = (hash) => hashesCargados.indexOf(hash);
		const details = catalogo.manifest.libraries.flatMap((l) => l.details.map((r) => r.hash));
		const health = catalogo.manifest.health.chunks.map((r) => r.hash);
		const children = catalogo.manifest.libraries.flatMap((l) => l.children.map((r) => r.hash));
		assert.ok(details.length && health.length && children.length);
		const posDetails = details.map(posicion);
		const posHealth = health.map(posicion);
		const posChildren = children.map(posicion);
		assert.ok(posDetails.every((p) => p >= 0));
		assert.ok(posHealth.every((p) => p >= 0));
		assert.ok(posChildren.every((p) => p >= 0));
		assert.ok(Math.max(...posDetails) < Math.min(...posHealth));
		assert.ok(Math.max(...posHealth) < Math.min(...posChildren));
	} finally {
		almacen.cerrar();
	}
});
