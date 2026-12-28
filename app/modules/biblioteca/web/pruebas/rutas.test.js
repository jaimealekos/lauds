import test from 'node:test';
import assert from 'node:assert/strict';
import { guardarGaleria } from '/js/galerias.js';
import {
	analizarRuta,
	rutaBiblioteca,
	rutaBorrados,
	rutaBuscar,
	rutaDuplicado,
	rutaElemento,
	rutaSalud,
} from '../js/rutas.js';

test('rutas de biblioteca: analiza todas sus direcciones', () => {
	assert.deepEqual(analizarRuta('/biblioteca/plex:library:2'), {
		nombre: 'biblioteca',
		id: 'plex:library:2',
		vista: 'rejilla',
		orden: 'titulo',
		desc: false,
	});
	assert.deepEqual(
		analizarRuta('/biblioteca/lib%201', '?vista=lista&orden=tamano&desc=1'),
		{ nombre: 'biblioteca', id: 'lib 1', vista: 'lista', orden: 'tamano', desc: true },
	);
	assert.deepEqual(
		analizarRuta('/biblioteca/plex%3Alibrary%3A2', '?vista=otra&orden=malo&desc=quizas'),
		{ nombre: 'biblioteca', id: 'plex:library:2', vista: 'rejilla', orden: 'titulo', desc: false },
	);
	assert.deepEqual(analizarRuta('/elemento/plex:item:5'), { nombre: 'elemento', id: 'plex:item:5' });
	assert.deepEqual(analizarRuta('/buscar', '?q=%C3%A1rbol'), { nombre: 'buscar', q: 'árbol' });
	assert.deepEqual(analizarRuta('/buscar'), { nombre: 'buscar', q: '' });
	assert.deepEqual(analizarRuta('/salud'), { nombre: 'salud' });
	assert.deepEqual(analizarRuta('/salud/idioma', '?motivo=sin_marcar&biblioteca=lib1&foco=plex%3Aitem%3A1'), {
		nombre: 'salud',
		check: 'idioma',
		motivo: 'sin_marcar',
		biblioteca: 'lib1',
		foco: 'plex:item:1',
	});
	assert.deepEqual(analizarRuta('/salud/duplicado/imdb:tt123'), {
		nombre: 'duplicado',
		grupo: 'imdb:tt123',
	});
	assert.deepEqual(analizarRuta('/salud/borrados'), { nombre: 'borrados' });
	assert.equal(analizarRuta('/compresion'), null);
	assert.equal(analizarRuta('/no/existe'), null);
});

test('rutas de biblioteca: constructores de URL conservan ids y parámetros', () => {
	assert.equal(rutaBiblioteca('plex:library:2'), '/biblioteca/plex:library:2');
	assert.equal(
		rutaBiblioteca('lib 1', { vista: 'lista', orden: 'anio', desc: true }),
		'/biblioteca/lib%201?vista=lista&orden=anio&desc=1',
	);
	assert.equal(
		rutaBiblioteca('plex:library:2', { vista: 'malo', orden: 'malo', desc: 0 }),
		'/biblioteca/plex:library:2?vista=rejilla&orden=titulo&desc=0',
	);
	assert.equal(rutaElemento('plex:item:1'), '/elemento/plex:item:1');
	assert.equal(rutaBuscar('El árbol'), '/buscar?q=El%20%C3%A1rbol');
	assert.equal(rutaBuscar(''), '/buscar');
	assert.equal(rutaSalud('idioma', { motivo: 'sin_marcar', biblioteca: 'lib1' }), '/salud/idioma?motivo=sin_marcar&biblioteca=lib1');
	assert.equal(rutaDuplicado('imdb:tt123'), '/salud/duplicado/imdb:tt123');
	assert.equal(rutaBorrados(), '/salud/borrados');
});

// Almacén mínimo con la forma de localStorage.
function conAlmacen(prueba) {
	const datos = new Map();
	const anterior = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');
	Object.defineProperty(globalThis, 'localStorage', {
		configurable: true,
		value: { getItem: (k) => datos.get(k) ?? null, setItem: (k, v) => datos.set(k, String(v)) },
	});
	try {
		prueba(datos);
	} finally {
		if (anterior) Object.defineProperty(globalThis, 'localStorage', anterior);
		else delete globalThis.localStorage;
	}
}

test('rutas de biblioteca: sin orden en la dirección vale lo guardado, por biblioteca', () => conAlmacen(() => {
	guardarGaleria('lib1', { vista: 'lista', orden: 'anadido', desc: true });
	assert.deepEqual(analizarRuta('/biblioteca/lib1'),
		{ nombre: 'biblioteca', id: 'lib1', vista: 'lista', orden: 'anadido', desc: true });
	assert.deepEqual(analizarRuta('/biblioteca/lib2'),
		{ nombre: 'biblioteca', id: 'lib2', vista: 'rejilla', orden: 'titulo', desc: false });
}));

test('rutas de biblioteca: la dirección con orden manda sobre lo guardado', () => conAlmacen(() => {
	guardarGaleria('lib1', { vista: 'lista', orden: 'anadido', desc: true });
	assert.deepEqual(analizarRuta('/biblioteca/lib1', '?vista=rejilla&orden=anio&desc=0'),
		{ nombre: 'biblioteca', id: 'lib1', vista: 'rejilla', orden: 'anio', desc: false });
	assert.equal(analizarRuta('/biblioteca/lib1', '?orden=anio').desc, false);
}));

test('rutas de biblioteca: lo guardado que no se entiende cae al orden de serie', () => conAlmacen((datos) => {
	guardarGaleria('lib1', { vista: 'otra', orden: 'malo', desc: false });
	assert.equal(analizarRuta('/biblioteca/lib1').orden, 'titulo');
	assert.equal(analizarRuta('/biblioteca/lib1').vista, 'rejilla');
	for (const clave of datos.keys()) datos.set(clave, '{roto');
	assert.equal(analizarRuta('/biblioteca/lib1').orden, 'titulo');
}));
