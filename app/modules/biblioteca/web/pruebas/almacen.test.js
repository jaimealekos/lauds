import test from 'node:test';
import assert from 'node:assert/strict';
import { abrirAlmacen } from '../js/datos/almacen.js';
import { pedirPaquete } from '../js/datos/paquetes.js';
import {
	crearAlmacenamiento,
	crearEventSourceFalso,
	crearServidor,
	construirCatalogo,
	esperarHasta,
	filaDetails,
	filaTop,
	respuestaJson,
	respuestaTexto,
} from './ayuda.js';

function catalogoDosBibliotecas(tituloAlfa = 'Alfa') {
	return construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				size: 1234,
				top: [
					filaTop({ id: 'm1', title: tituloAlfa, year: 2001, size: 10, img: 'img-alfa', color: '#111111' }),
					filaTop({ id: 'm2', title: 'Árbol', year: 1999, size: 20 }),
				],
				details: [
					filaDetails({ id: 'm1', summary: `Resumen ${tituloAlfa.toLowerCase()}` }),
					filaDetails({ id: 'm2', summary: 'Resumen arbol' }),
				],
			},
			{
				id: 'plex:library:2',
				name: 'SERIES',
				kind: 'show',
				size: 999,
				top: [
					filaTop({ id: 's1', kind: 'show', title: 'Serie Uno', year: 2010, img: 'show-uno' }),
					filaTop({ id: 's2', kind: 'show', title: 'Otra Serie', year: 2011 }),
				],
				children: [
					filaTop({ id: 't1', kind: 'season', title: 'Temporada 1', parent: 's1', index: 1 }),
					filaTop({ id: 'e2', kind: 'episode', title: 'Episodio Dos', parent: 't1', index: 2, sort: 'episodio dos' }),
					filaTop({ id: 'e10', kind: 'episode', title: 'Episodio Diez', parent: 't1', index: 10, sort: 'episodio diez' }),
					filaTop({ id: 'e2b', kind: 'episode', title: 'Otro dos', parent: 't1', index: 2, sort: 'otro dos' }),
				],
				details: [
					filaDetails({ id: 's1', summary: 'Serie uno' }),
					filaDetails({ id: 't1', summary: 'Temporada' }),
					filaDetails({ id: 'e2', summary: 'Ep dos' }),
				],
			},
		],
		chunkRows: 2,
	});
}

function catalogoSimple(titulo, opciones = {}) {
	return construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [
					filaTop({ id: 'm1', title: titulo, year: 2001 }),
					filaTop({ id: 'm2', title: 'Fija', year: 2002 }),
				],
			},
			{
				id: 'plex:library:2',
				name: 'OTRA',
				kind: 'movie',
				top: [
					filaTop({ id: 'b1', title: 'Biblioteca fija', year: 1990 }),
				],
			},
		],
		chunkRows: opciones.chunkRows ?? 10,
	});
}

function unionPaquetes(...catalogos) {
	const paquetes = new Map();
	for (const catalogo of catalogos) {
		for (const [hash, cuerpo] of catalogo.paquetes) paquetes.set(hash, cuerpo);
	}
	return paquetes;
}

test('criterio 1 y 3: carga inicial, consultas, fichas e hijos ordenados', async () => {
	const catalogo = catalogoDosBibliotecas();
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		base: '/espejo',
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.deepEqual(almacen.anchos, [240, 480]);
		assert.deepEqual(almacen.bibliotecas(), [
			{
				id: 'plex:library:1',
				nombre: 'PELIS',
				tipo: 'movie',
				cuentas: { movie: 2 },
				tamano: 1234,
				total: 2,
			},
			{
				id: 'plex:library:2',
				nombre: 'SERIES',
				tipo: 'show',
				cuentas: { show: 2, season: 1, episode: 3 },
				tamano: 999,
				total: 2,
			},
		]);
		const pelis = almacen.elementos('plex:library:1');
		assert.deepEqual(pelis.map((fila) => fila.id), ['m1', 'm2']);
		assert.ok(Object.isFrozen(pelis));
		assert.ok(Object.isFrozen(pelis[0]));
		assert.equal(pelis[0].lib, 'plex:library:1');
		assert.equal(pelis[0].title, 'Alfa');
		assert.equal(almacen.elemento('m1'), pelis[0]);
		assert.equal(almacen.elemento('no-existe'), null);
		assert.deepEqual(almacen.elementos('no-existe'), []);

		assert.equal(almacen.hijos('s1'), null);
		assert.equal(almacen.ficha('m1'), null);
		const ficha = await almacen.cargarFicha('m1');
		assert.equal(ficha.summary, 'Resumen alfa');
		assert.ok(Object.isFrozen(ficha));
		assert.equal('lib' in ficha, false);
		assert.equal(almacen.ficha('m1'), ficha);

		const temporadas = await almacen.cargarHijos('s1');
		assert.deepEqual(temporadas.map((fila) => fila.id), ['t1']);
		assert.equal(almacen.hijos('s1'), temporadas);
		const episodios = await almacen.cargarHijos('t1');
		assert.deepEqual(episodios.map((fila) => fila.id), ['e2', 'e2b', 'e10']);
		assert.deepEqual(almacen.hijos('t1'), episodios);

		assert.equal(almacen.miniatura(pelis[0], 240), '/espejo/api/biblioteca/img/240/img-alfa.jpg');
		assert.equal(almacen.miniatura(pelis[1], 240), '');
		assert.equal(almacen.miniatura(null, 480), '');
		assert.deepEqual(await almacen.cargarHijos('no-existe'), []);
		assert.equal(await almacen.cargarFicha('no-existe'), null);
	} finally {
		almacen.cerrar();
	}
});

test('criterio 2: los cuatro órdenes con nulos al final, desempates y caché', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [{
			id: 'plex:library:1',
			name: 'PELIS',
			kind: 'movie',
			top: [
				filaTop({ id: 'r1', title: 'R1', sort: 'b', year: 2000, added: 100, size: 50 }),
				filaTop({ id: 'r2', title: 'R2', sort: 'a', year: null, added: null, size: 100 }),
				filaTop({ id: 'r3', title: 'R3', sort: 'a', year: 2010, added: 200, size: 50 }),
				filaTop({ id: 'r4', title: 'R4', sort: 'a', year: 2010, added: 100, size: 20 }),
			],
		}],
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const ids = (orden, desc) => almacen.elementos('plex:library:1', orden, desc)
			.map((fila) => fila.id);
		assert.deepEqual(ids('titulo'), ['r3', 'r4', 'r2', 'r1']);
		assert.deepEqual(ids('titulo', true), ['r1', 'r3', 'r4', 'r2']);
		assert.deepEqual(ids('anio'), ['r1', 'r3', 'r4', 'r2']);
		assert.deepEqual(ids('anio', true), ['r3', 'r4', 'r1', 'r2']);
		assert.deepEqual(ids('anadido'), ['r4', 'r1', 'r3', 'r2']);
		assert.deepEqual(ids('anadido', true), ['r3', 'r4', 'r1', 'r2']);
		assert.deepEqual(ids('tamano'), ['r4', 'r3', 'r1', 'r2']);
		assert.deepEqual(ids('tamano', true), ['r2', 'r3', 'r1', 'r4']);
		const una = almacen.elementos('plex:library:1', 'titulo');
		const otra = almacen.elementos('plex:library:1', 'titulo');
		assert.equal(una, otra);
		assert.notEqual(una, almacen.elementos('plex:library:1', 'titulo', true));
		assert.ok(Object.isFrozen(una));
	} finally {
		almacen.cerrar();
	}
});

test('criterio 4: manifiesto guardado con red colgada y versión nueva después', async () => {
	const v1 = catalogoDosBibliotecas('Alfa');
	const v2 = catalogoDosBibliotecas('Alfa nueva');
	const almacenamiento = crearAlmacenamiento({
		'bibliotecario.manifiesto': JSON.stringify(v1.manifest),
	});
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2),
	});
	let resolverManifiesto;
	const pendiente = new Promise((resolve) => {
		resolverManifiesto = resolve;
	});
	let llamadasManifiesto = 0;
	servidor.estado.interceptar = (url) => {
		if (url.endsWith('/api/biblioteca/sync/manifest')) {
			llamadasManifiesto++;
			if (llamadasManifiesto === 1) return pendiente;
			return respuestaJson(v2.manifest);
		}
		return undefined;
	};
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento,
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.equal(almacen.version, v1.manifest.version);
		assert.equal(almacen.elemento('m1').title, 'Alfa');
		assert.equal(llamadasManifiesto, 1);
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		resolverManifiesto(respuestaJson(v2.manifest));
		await esperarHasta(() => almacen.version === v2.manifest.version);
		await cambio;
		assert.equal(almacen.elemento('m1').title, 'Alfa nueva');
		const guardado = JSON.parse(almacenamiento.getItem('bibliotecario.manifiesto'));
		assert.equal(guardado.version, v2.manifest.version);
	} finally {
		almacen.cerrar();
	}
});

test('criterio 5: manifiesto guardado con paquete 404 se descarta y se va a la red', async () => {
	const viejo = catalogoDosBibliotecas('Vieja');
	const nuevo = catalogoDosBibliotecas('Nueva');
	const almacenamiento = crearAlmacenamiento({
		'bibliotecario.manifiesto': JSON.stringify(viejo.manifest),
	});
	const servidor = crearServidor({
		manifiesto: nuevo.manifest,
		paquetes: nuevo.paquetes,
	});
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento,
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.equal(almacen.version, nuevo.manifest.version);
		assert.equal(almacen.elemento('m1').title, 'Nueva');
		const guardado = JSON.parse(almacenamiento.getItem('bibliotecario.manifiesto'));
		assert.equal(guardado.version, nuevo.manifest.version);
		const manifiestos = servidor.llamadas.filter((l) => l.url.endsWith('/api/biblioteca/sync/manifest'));
		assert.equal(manifiestos.length, 1);
	} finally {
		almacen.cerrar();
	}
});

test('criterio 6: actualización en caliente pide solo el paquete cambiado', async () => {
	const v1 = catalogoSimple('Uno', { chunkRows: 1 });
	const v2 = catalogoSimple('Uno cambiado', { chunkRows: 1 });
	assert.ok(v1.manifest.libraries[0].top.length > 1, 'la biblioteca debe tener varios cubos');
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
		const antesA = almacen.elementos('plex:library:1');
		const antesB = almacen.elementos('plex:library:2');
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
		assert.deepEqual([...evento.ids], ['m1']);
		assert.deepEqual([...evento.bibliotecas], ['plex:library:1']);
		const chunks = servidor.llamadas.filter((l) => l.url.includes('/api/biblioteca/sync/chunk/'));
		assert.equal(chunks.length, 1);
		const refsV1 = v1.manifest.libraries[0].top;
		const refsV2 = v2.manifest.libraries[0].top;
		const cambiadas = refsV2.filter((ref, i) => ref.hash !== refsV1[i].hash);
		assert.equal(cambiadas.length, 1);
		assert.ok(chunks[0].url.endsWith(`/api/biblioteca/sync/chunk/${cambiadas[0].hash}`));
		const despuesA = almacen.elementos('plex:library:1');
		const despuesB = almacen.elementos('plex:library:2');
		assert.notEqual(despuesA, antesA);
		assert.equal(despuesB, antesB);
		assert.equal(despuesA.find((fila) => fila.id === 'm1').title, 'Uno cambiado');
		assert.equal(almacen.version, v2.manifest.version);
	} finally {
		almacen.cerrar();
	}
});

test('criterio 7: dos versiones seguidas se aplican en orden sin mezclas', async () => {
	const v1 = catalogoSimple('Uno');
	const v2 = catalogoSimple('Dos');
	const v3 = catalogoSimple('Tres');
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2, v3),
	});
	const eventoS = crearEventSourceFalso();
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: eventoS.EventSource,
		sondeo: 60000,
	});
	try {
		const hashV2 = v2.manifest.libraries[0].top[0].hash;
		let resolverPaqueteV2;
		const paqueteV2Pendiente = new Promise((resolve) => {
			resolverPaqueteV2 = resolve;
		});
		let avisarPedidoV2;
		const pedidoV2 = new Promise((resolve) => {
			avisarPedidoV2 = resolve;
		});
		servidor.estado.interceptar = async (url) => {
			if (url.endsWith(`/api/biblioteca/sync/chunk/${hashV2}`)) {
				avisarPedidoV2();
				return await paqueteV2Pendiente;
			}
			return undefined;
		};
		const vistos = [];
		let resolverDos;
		const dos = new Promise((resolve) => {
			resolverDos = resolve;
		});
		almacen.alCambiar((evento) => {
			vistos.push({
				versionEvento: evento.version,
				versionAlmacen: almacen.version,
				titulo: almacen.elemento('m1').title,
				buscados: almacen.buscar('Tres').total,
			});
			if (vistos.length === 2) resolverDos();
		});

		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		await pedidoV2;
		servidor.estado.manifiesto = v3.manifest;
		eventoS.ultima().emitir('version', v3.manifest.version);
		resolverPaqueteV2(respuestaTexto(v2.paquetes.get(hashV2)));
		await dos;
		assert.equal(vistos.length, 2);
		assert.equal(vistos[0].versionEvento, v2.manifest.version);
		assert.equal(vistos[0].versionAlmacen, v2.manifest.version);
		assert.equal(vistos[0].titulo, 'Dos');
		assert.equal(vistos[0].buscados, 0);
		assert.equal(vistos[1].versionEvento, v3.manifest.version);
		assert.equal(vistos[1].versionAlmacen, v3.manifest.version);
		assert.equal(vistos[1].titulo, 'Tres');
		assert.equal(vistos[1].buscados, 1);
		assert.equal(almacen.version, v3.manifest.version);
		assert.equal(almacen.estado.version, v3.manifest.version);
		assert.equal(almacen.estado.red, 'conectado');
	} finally {
		almacen.cerrar();
	}
});

test('criterio 8: paquete roto no aplica la versión y se reintenta con el siguiente aviso', async () => {
	const v1 = catalogoSimple('Uno');
	const v2 = catalogoSimple('Dos');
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
		const hashV2 = v2.manifest.libraries[0].top[0].hash;
		servidor.estado.respuestasPaquete.set(hashV2, () => respuestaTexto('{roto', 200));
		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		await esperarHasta(() => almacen.estado.error !== '');
		assert.equal(almacen.version, v1.manifest.version);
		assert.equal(almacen.elemento('m1').title, 'Uno');

		servidor.estado.respuestasPaquete.delete(hashV2);
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		eventoS.ultima().emitir('version', v2.manifest.version);
		await cambio;
		assert.equal(almacen.version, v2.manifest.version);
		assert.equal(almacen.elemento('m1').title, 'Dos');
		assert.equal(almacen.estado.error, '');
		assert.equal(almacen.estado.red, 'conectado');
	} finally {
		almacen.cerrar();
	}
});

function diferido() {
	let resolver;
	const promesa = new Promise((resolve) => {
		resolver = resolve;
	});
	return { promesa, resolver };
}

test('manifiestos desordenados: solo se aplica el último pendiente', async () => {
	const v1 = catalogoSimple('Uno');
	const v2 = catalogoSimple('Dos');
	const v3 = catalogoSimple('Tres');
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2, v3),
	});
	const eventoS = crearEventSourceFalso();
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: eventoS.EventSource,
		sondeo: 60000,
	});
	try {
		const pendientes = [];
		servidor.estado.interceptar = (url) => {
			if (url.endsWith('/api/biblioteca/sync/manifest')) {
				const d = diferido();
				pendientes.push(d);
				return d.promesa;
			}
			return undefined;
		};
		eventoS.ultima().emitir('version', v2.manifest.version);
		await esperarHasta(() => pendientes.length === 1);
		eventoS.ultima().emitir('version', v3.manifest.version);
		await esperarHasta(() => pendientes.length === 2);
		pendientes[1].resolver(respuestaJson(v3.manifest));
		await esperarHasta(() => almacen.version === v3.manifest.version);
		pendientes[0].resolver(respuestaJson(v2.manifest));
		await new Promise((resolve) => setTimeout(resolve, 20));
		assert.equal(almacen.version, v3.manifest.version);
		assert.equal(almacen.elemento('m1').title, 'Tres');
	} finally {
		almacen.cerrar();
	}
});

test('cargarHijos y cargarFicha durante una actualización ven los datos de la versión nueva', async () => {
	const v1 = catalogoDosBibliotecas('Alfa');
	const v2 = catalogoDosBibliotecas('Alfa nueva');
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
		const refsV1 = v1.manifest.libraries[0].top;
		const refsV2 = v2.manifest.libraries[0].top;
		const cambiada = refsV2.find((ref, i) => ref.hash !== refsV1[i].hash);
		const pedido = diferido();
		let avisarPedido;
		const esperaPedido = new Promise((resolve) => {
			avisarPedido = resolve;
		});
		servidor.estado.interceptar = (url) => {
			if (url.endsWith(`/api/biblioteca/sync/chunk/${cambiada.hash}`)) {
				avisarPedido();
				return pedido.promesa;
			}
			return undefined;
		};
		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		await esperaPedido;
		const promesaHijos = almacen.cargarHijos('s1');
		const promesaFicha = almacen.cargarFicha('m1');
		pedido.resolver(respuestaTexto(v2.paquetes.get(cambiada.hash)));
		const hijos = await promesaHijos;
		const ficha = await promesaFicha;
		assert.equal(almacen.version, v2.manifest.version);
		assert.deepEqual(hijos.map((fila) => fila.id), ['t1']);
		assert.equal(almacen.hijos('s1')[0].id, 't1');
		assert.equal(almacen.elemento('t1').id, 't1');
		assert.equal(almacen.elemento('e2').id, 'e2');
		const encontrados = almacen.buscar('temporada 1', 1000);
		assert.equal(encontrados.total, 4);
		const idsEncontrados = encontrados.grupos
			.flatMap((grupo) => grupo.filas.map((fila) => fila.id))
			.sort();
		assert.deepEqual(idsEncontrados, ['e10', 'e2', 'e2b', 't1']);
		assert.equal(ficha.summary, 'Resumen alfa nueva');
		assert.equal(almacen.ficha('m1').id, 'm1');
	} finally {
		almacen.cerrar();
	}
});

test('hallazgo 4: la caché de paquetes conserva solo el manifiesto aplicado y el que se prepara', async () => {
	const v1 = catalogoSimple('Uno', { chunkRows: 1 });
	const v2 = catalogoSimple('Dos', { chunkRows: 1 });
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
		const refsV1 = v1.manifest.libraries[0].top;
		const refsV2 = v2.manifest.libraries[0].top;
		const cambiado = refsV1.find((ref, i) => ref.hash !== refsV2[i].hash);
		assert.ok(cambiado, 'la versión nueva debe cambiar algún paquete');
		servidor.estado.manifiesto = v2.manifest;
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		eventoS.ultima().emitir('version', v2.manifest.version);
		await cambio;
		assert.equal(almacen.version, v2.manifest.version);

		servidor.llamadas.length = 0;
		servidor.estado.manifiesto = v1.manifest;
		const volver = new Promise((resolve) => {
			aplicar = resolve;
		});
		eventoS.ultima().emitir('version', v1.manifest.version);
		await volver;
		assert.equal(almacen.version, v1.manifest.version);
		const chunks = servidor.llamadas.filter((l) => l.url.includes('/api/biblioteca/sync/chunk/'));
		assert.equal(chunks.length, 1);
		assert.ok(chunks[0].url.endsWith(`/api/biblioteca/sync/chunk/${cambiado.hash}`));
		assert.equal(almacen.elemento('m1').title, 'Uno');
	} finally {
		almacen.cerrar();
	}
});

test('hallazgo 7: manifiesto guardado corrupto avisa, se borra y sin red falla distinto', async () => {
	const almacenamiento = crearAlmacenamiento({
		'bibliotecario.manifiesto': '{corrupto',
	});
	const avisos = [];
	const original = console.warn;
	console.warn = (...args) => {
		avisos.push(args.map(String).join(' '));
	};
	try {
		await assert.rejects(
			abrirAlmacen({
				fetch: async () => {
					throw new Error('sin red');
				},
				almacenamiento,
				EventSource: null,
				sondeo: 60000,
			}),
			/No hay catálogo guardado y no se puede llegar al servidor/,
		);
		assert.equal(almacenamiento.getItem('bibliotecario.manifiesto'), null);
		assert.ok(avisos.some((texto) => texto.includes('Manifiesto guardado corrupto')));
	} finally {
		console.warn = original;
	}
});

test('hallazgo 7: mensaje distinto para paquete roto y para sin red', async () => {
	const catalogo = catalogoSimple('Uno');
	const servidor = crearServidor(catalogo);
	const hash = catalogo.manifest.libraries[0].top[0].hash;
	servidor.estado.respuestasPaquete.set(hash, () => respuestaTexto('{roto', 200));
	let mensajeRoto = '';
	try {
		await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
		assert.fail('debía rechazar un paquete roto');
	} catch (error) {
		mensajeRoto = error.message;
	}
	assert.match(mensajeRoto, /No hay catálogo guardado y el paquete está roto/);
	let mensajeRed = '';
	try {
		await abrirAlmacen({
			fetch: async () => {
				throw new Error('sin red');
			},
			almacenamiento: crearAlmacenamiento(),
			EventSource: null,
			sondeo: 60000,
		});
		assert.fail('debía rechazar sin red');
	} catch (error) {
		mensajeRed = error.message;
	}
	assert.match(mensajeRed, /No hay catálogo guardado y no se puede llegar al servidor/);
	assert.notEqual(mensajeRoto, mensajeRed);
});

test('hallazgo 7: EventSource que no se puede abrir avisa y sigue con el sondeo', async () => {
	const catalogo = catalogoSimple('Uno');
	const servidor = crearServidor(catalogo);
	const avisos = [];
	const original = console.warn;
	console.warn = (...args) => {
		avisos.push(args.map(String).join(' '));
	};
	try {
		class FuenteRota {
			constructor() {
				throw new Error('no soportado');
			}
		}
		const almacen = await abrirAlmacen({
			fetch: servidor.fetch,
			almacenamiento: crearAlmacenamiento(),
			EventSource: FuenteRota,
			sondeo: 60000,
		});
		try {
			assert.equal(almacen.elemento('m1').title, 'Uno');
			assert.ok(avisos.some((texto) => texto.includes('No se pudo abrir EventSource')));
		} finally {
			almacen.cerrar();
		}
	} finally {
		console.warn = original;
	}
});

test('paquete colgado no retiene el cerrojo: otra biblioteca responde y la versión siguiente se aplica', async (t) => {
	const crear = (tituloAlfa) => construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [filaTop({ id: 'm1', title: tituloAlfa, year: 2001 })],
				details: [filaDetails({ id: 'm1', summary: `Resumen ${tituloAlfa}` })],
			},
			{
				id: 'plex:library:2',
				name: 'SERIES',
				kind: 'show',
				top: [filaTop({ id: 's1', kind: 'show', title: 'Serie Uno', year: 2010 })],
				children: [filaTop({ id: 't1', kind: 'season', title: 'Temporada 1', parent: 's1', index: 1 })],
				details: [filaDetails({ id: 's1', summary: 'Serie uno' })],
			},
		],
		chunkRows: 10,
	});
	const v1 = crear('Alfa');
	const v2 = crear('Beta');
	const v3 = crear('Gamma');
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2, v3),
	});
	const eventoS = crearEventSourceFalso();
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: eventoS.EventSource,
		sondeo: 600000,
	});
	const setTimeoutReal = globalThis.setTimeout.bind(globalThis);
	const clearTimeoutReal = globalThis.clearTimeout.bind(globalThis);
	const conLimiteReal = (promesa, ms = 500) => new Promise((resolve, reject) => {
		let terminado = false;
		const temporizador = setTimeoutReal(() => {
			terminado = true;
			reject(new Error(`La operación no respondió en ${ms} ms`));
		}, ms);
		Promise.resolve(promesa).then((valor) => {
			if (terminado) return;
			clearTimeoutReal(temporizador);
			resolve(valor);
		}, (error) => {
			if (terminado) return;
			clearTimeoutReal(temporizador);
			reject(error);
		});
	});
	try {
		await esperarHasta(
			() => almacen.ficha('s1') !== null && almacen.hijos('s1') !== null,
		);
		const refsV1 = v1.manifest.libraries[0].top;
		const refsV2 = v2.manifest.libraries[0].top;
		const cambiada = refsV2.find((ref, i) => ref.hash !== refsV1[i].hash);
		assert.ok(cambiada, 'la versión nueva debe cambiar un paquete de la primera biblioteca');
		let pedidoHecho = false;
		let abortado = false;
		servidor.estado.interceptar = (url, init) => {
			if (url.endsWith(`/api/biblioteca/sync/chunk/${cambiada.hash}`)) {
				if (init && init.signal) {
					init.signal.addEventListener('abort', () => {
						abortado = true;
					});
				}
				pedidoHecho = true;
				return new Promise(() => {});
			}
			return undefined;
		};
		const avanzar = async (condicion, maximo, paso) => {
			for (let i = 0; i < maximo && !condicion(); i++) {
				t.mock.timers.tick(paso);
				await new Promise((resolve) => setImmediate(resolve));
			}
			assert.ok(condicion());
		};
		t.mock.timers.enable({ apis: ['setTimeout'] });
		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		await avanzar(() => pedidoHecho, 100, 1);

		const [fichaOtra, hijosOtra] = await conLimiteReal(Promise.all([
			almacen.cargarFicha('s1'),
			almacen.cargarHijos('s1'),
		]));
		assert.equal(fichaOtra.summary, 'Serie uno');
		assert.deepEqual(hijosOtra.map((fila) => fila.id), ['t1']);

		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v3.manifest;
		eventoS.ultima().emitir('version', v3.manifest.version);
		await avanzar(() => almacen.version === v3.manifest.version, 100, 1000);
		assert.equal(almacen.version, v3.manifest.version);
		await cambio;
		assert.equal(almacen.elemento('m1').title, 'Gamma');
		assert.equal(almacen.ficha('s1').summary, 'Serie uno');
		assert.equal(almacen.ficha('m1').summary, 'Resumen Gamma');
		assert.equal(abortado, true);
	} finally {
		almacen.cerrar();
		t.mock.timers.reset();
	}
});


test('WEB-3: el estado del NAS del espejo sobrevive a revalidaciones y actualizaciones', async () => {
	const v1 = catalogoSimple('Uno');
	const v2 = catalogoSimple('Dos');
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
		eventoS.ultima().emitir('estado', JSON.stringify({ nas: 'sin_conexion' }));
		assert.equal(almacen.estado.red, 'sin_conexion');
		await almacen._revalidarManifiesto();
		assert.equal(almacen.estado.red, 'sin_conexion');
		let aplicar;
		const cambio = new Promise((resolve) => {
			aplicar = resolve;
		});
		almacen.alCambiar((evento) => aplicar(evento));
		servidor.estado.manifiesto = v2.manifest;
		eventoS.ultima().emitir('version', v2.manifest.version);
		await cambio;
		assert.equal(almacen.version, v2.manifest.version);
		assert.equal(almacen.estado.red, 'sin_conexion');
	} finally {
		almacen.cerrar();
	}
});

test('WEB-5: un cuerpo colgado agota el tiempo límite y aborta la descarga', async () => {
	const setTimeoutReal = globalThis.setTimeout;
	let resultado;
	let abortado = false;
	try {
		globalThis.setTimeout = (fn, ms, ...args) => setTimeoutReal(
			fn,
			Math.min(Number(ms) || 0, 5),
			...args,
		);
		const traer = async (url, opciones) => {
			if (opciones && opciones.signal) {
				opciones.signal.addEventListener('abort', () => { abortado = true; });
			}
			return { status: 200, ok: true, text: () => new Promise(() => {}) };
		};
		resultado = await Promise.race([
			pedirPaquete(traer, '/paquete').then(() => 'resuelto', (error) => error),
			new Promise((resolve) => setTimeoutReal(() => resolve('colgado'), 100)),
		]);
	} finally {
		globalThis.setTimeout = setTimeoutReal;
	}
	assert.notEqual(resultado, 'colgado');
	assert.notEqual(resultado, 'resuelto');
	assert.match(resultado.message, /Sin red al pedir el paquete/);
	assert.match(resultado.message, /Tiempo límite de descarga/);
	assert.equal(abortado, true);
});

test('WEB-6: error con EventSource reconectando no lo cierra y open para el sondeo', async () => {
	const catalogo = catalogoSimple('Uno');
	const servidor = crearServidor(catalogo);
	const eventoS = crearEventSourceFalso();
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: eventoS.EventSource,
		sondeo: 15,
	});
	try {
		const fuente = eventoS.ultima();
		fuente.readyState = eventoS.EventSource.CONNECTING;
		fuente.emitir('error', '');
		assert.equal(fuente.cerrado, false);
		servidor.llamadas.length = 0;
		await esperarHasta(
			() => servidor.llamadas.some((l) => l.url.endsWith('/api/biblioteca/sync/manifest')),
			{ timeout: 500 },
		);
		fuente.readyState = eventoS.EventSource.OPEN;
		fuente.emitir('open', '');
		const consultas = servidor.llamadas.filter((l) => l.url.endsWith('/api/biblioteca/sync/manifest')).length;
		await new Promise((resolve) => setTimeout(resolve, 80));
		assert.equal(
			servidor.llamadas.filter((l) => l.url.endsWith('/api/biblioteca/sync/manifest')).length,
			consultas,
		);
	} finally {
		almacen.cerrar();
	}
});

function catalogoConImdb(tituloAlfa) {
	return construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [filaTop({ id: 'm1', title: tituloAlfa, year: 2001 })],
				details: [filaDetails({ id: 'm1', summary: tituloAlfa })],
			},
			{
				id: 'plex:library:2',
				name: 'SERIES',
				kind: 'show',
				top: [filaTop({ id: 's1', kind: 'show', title: 'Serie Uno', year: 2010, nchild: 1 })],
				children: [filaTop({
					id: 't1',
					kind: 'season',
					title: 'Temporada 1',
					parent: 's1',
					index: 1,
					imdb: 'ttIMDB1',
				})],
			},
		],
		chunkRows: 10,
	});
}

test('WEB-7: un cubo children cargado en primer plano durante una actualización conserva su imdb', async () => {
	const v1 = catalogoConImdb('Uno');
	const v2 = catalogoConImdb('Dos');
	const servidor = crearServidor({
		manifiesto: v1.manifest,
		paquetes: unionPaquetes(v1, v2),
	});
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		assert.deepEqual([...almacen.elementosPorImdb('ttIMDB1')], []);
		const preparado = await almacen._prepararManifiesto(v2.manifest);
		const hijos = await almacen.cargarHijos('s1');
		assert.deepEqual(hijos.map((fila) => fila.id), ['t1']);
		await almacen._confirmarActualizacion(preparado, false);
		assert.deepEqual([...almacen.elementosPorImdb('ttIMDB1')], ['t1']);
	} finally {
		almacen.cerrar();
	}
});
