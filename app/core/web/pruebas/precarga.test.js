// index.html precarga todos los módulos JS (modulepreload): si falta uno, el
// arranque vuelve a cargar los módulos en oleadas.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const web = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const raiz = path.resolve(web, '../..');

function listar(directorio, prefijo, salida = []) {
	if (!fs.existsSync(directorio)) return salida;
	for (const entrada of fs.readdirSync(directorio, { withFileTypes: true })) {
		if (entrada.name === 'pruebas' || entrada.name === 'node_modules') continue;
		const completo = path.join(directorio, entrada.name);
		const relativa = prefijo ? `${prefijo}/${entrada.name}` : entrada.name;
		if (entrada.isDirectory()) listar(completo, relativa, salida);
		else if (entrada.isFile() && entrada.name.endsWith('.js')) salida.push(`/${relativa}`);
	}
	return salida;
}

test('index.html precarga todos los módulos JS de core/web y de los módulos web', () => {
	const html = fs.readFileSync(path.join(web, 'index.html'), 'utf8');
	const precargados = [...html.matchAll(/<link rel="modulepreload" href="([^"]+)">/g)].map((m) => m[1]).sort();
	const esperados = listar(path.join(web, 'js'), 'js');
	for (const id of ['biblioteca', 'vigilia', 'scriptorium', 'vespers']) {
		listar(path.join(raiz, 'modules', id, 'web'), id, esperados);
	}
	assert.deepEqual(precargados, esperados.sort());
});
