import test from 'node:test';
import assert from 'node:assert/strict';
import { abrirAlmacen } from '../js/datos/almacen.js';
import {
	crearAlmacenamiento,
	crearServidor,
	construirCatalogo,
	filaTop,
} from './ayuda.js';

test('búsqueda: palabras, tildes, números, episodios, orden y grupos', async () => {
	const catalogo = construirCatalogo({
		bibliotecas: [
			{
				id: 'plex:library:1',
				name: 'PELIS',
				kind: 'movie',
				top: [
					filaTop({ id: 'm1', title: 'Star Wars', sort: 'star wars', year: 1977 }),
					filaTop({ id: 'm2', title: 'La Star', sort: 'la star', year: 2000 }),
					filaTop({ id: 'm3', title: 'Árbol', sort: 'arbol', year: 1999 }),
				],
			},
			{
				id: 'plex:library:2',
				name: 'SERIES',
				kind: 'show',
				top: [
					filaTop({ id: 's1', kind: 'show', title: 'Breaking Bad', sort: 'breaking bad', year: 2008 }),
					filaTop({ id: 's2', kind: 'show', title: 'Star Trek', sort: 'star trek', year: 1966 }),
				],
				children: [
					filaTop({ id: 'se1', kind: 'season', title: 'Temporada 1', sort: 'temporada 1', parent: 's1', index: 1 }),
					filaTop({ id: 'e3', kind: 'episode', title: 'Piloto', sort: 'piloto', parent: 'se1', index: 3 }),
					filaTop({ id: 'e10', kind: 'episode', title: 'Final', sort: 'final', parent: 'se1', index: 10 }),
				],
			},
		],
	});
	const servidor = crearServidor(catalogo);
	const almacen = await abrirAlmacen({
		fetch: servidor.fetch,
		almacenamiento: crearAlmacenamiento(),
		EventSource: null,
		sondeo: 60000,
	});
	try {
		const arbol = almacen.buscar('arbol');
		assert.equal(arbol.total, 1);
		assert.equal(arbol.grupos[0].filas[0].id, 'm3');

		const anio = almacen.buscar('1999');
		assert.equal(anio.total, 1);
		assert.equal(anio.grupos[0].filas[0].id, 'm3');

		const star = almacen.buscar('star');
		assert.equal(star.total, 3);
		assert.deepEqual(star.grupos.map((g) => g.tipo), ['movie', 'show']);
		assert.deepEqual(star.grupos[0].filas.map((f) => f.id), ['m1', 'm2']);
		assert.deepEqual(star.grupos[1].filas.map((f) => f.id), ['s2']);

		const limitada = almacen.buscar('star', 1);
		assert.equal(limitada.total, 3);
		assert.equal(limitada.grupos.length, 1);
		assert.equal(limitada.grupos[0].filas.length, 1);
		assert.equal(limitada.grupos[0].filas[0].id, 'm1');

		assert.equal(almacen.buscar('breaking bad 3').total, 0);
		await almacen.cargarHijos('s1');
		const episodio = almacen.buscar('breaking bad 3');
		assert.equal(episodio.total, 1);
		assert.equal(episodio.grupos[0].tipo, 'episode');
		assert.equal(episodio.grupos[0].filas[0].id, 'e3');
		assert.equal(almacen.buscar('').total, 0);
	} finally {
		almacen.cerrar();
	}
});

test('búsqueda sobre 70.000 filas con títulos realistas: totales y grupos', async () => {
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
		const puntual = almacen.buscar('69999');
		assert.equal(puntual.total, 1);
		assert.equal(puntual.grupos[0].filas[0].id, 'plex:item:69999');
	} finally {
		almacen.cerrar();
	}
});
