import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

test('app: al ir de ver a inicio se destruye el reproductor y se quita inert de #app', async () => {
	const fuente = await readFile(new URL('../js/lauds.js', import.meta.url), 'utf8');
	const inicio = fuente.indexOf("if (ruta.nombre === 'inicio')");
	const destruir = fuente.indexOf('vistaReproductor.destruir()');
	const quitarInert = fuente.indexOf('app.inert = false');
	assert.ok(inicio >= 0);
	assert.ok(destruir >= 0);
	assert.ok(quitarInert >= 0);
	assert.ok(destruir < inicio, 'la destrucción del reproductor debe ir antes de la rama inicio');
	assert.ok(quitarInert < inicio, 'quitar inert de #app debe ir antes de la rama inicio');
});


test('app: al buscar fuera de /buscar empuja y dentro de /buscar reemplaza', async () => {
	const fuente = await readFile(new URL('../js/lauds.js', import.meta.url), 'utf8');
	const inicio = fuente.indexOf('function alBuscar');
	const fin = fuente.indexOf('function alCambiarTamano');
	const cuerpo = fuente.slice(inicio, fin);
	assert.match(
		cuerpo,
		/if \(actual && actual\.nombre === 'buscar'\) \{\s*navegarUrl\(rutaBuscar\(texto\), \{ reemplazar: true \}\);\s*\} else \{\s*navegarUrl\(rutaBuscar\(texto\)\);\s*\}/,
	);
});

test('app: mostrarErrorArranque enseña el mensaje del error bajo el texto genérico', async () => {
	const fuente = await readFile(new URL('../js/lauds.js', import.meta.url), 'utf8');
	const inicio = fuente.indexOf('function mostrarErrorArranque');
	const fin = fuente.indexOf('async function arrancar');
	const cuerpo = fuente.slice(inicio, fin);
	assert.match(cuerpo, /error\.message/);
});
