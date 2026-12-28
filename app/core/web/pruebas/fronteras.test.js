// Fronteras de los módulos web: no se importan entre sí salvo la puerta pública del catálogo.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const RAICES = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const MODULOS = fs.readdirSync(path.join(RAICES, 'modules'), { withFileTypes: true })
	.filter((entrada) => entrada.isDirectory() && fs.existsSync(path.join(RAICES, 'modules', entrada.name, 'web')))
	.map((entrada) => entrada.name);

function archivosJavaScript(directorio, salida = []) {
	if (!fs.existsSync(directorio)) return salida;
	for (const entrada of fs.readdirSync(directorio, { withFileTypes: true })) {
		if (entrada.name === 'node_modules') continue;
		const completo = path.join(directorio, entrada.name);
		if (entrada.isDirectory()) archivosJavaScript(completo, salida);
		else if (entrada.isFile() && entrada.name.endsWith('.js')) salida.push(completo);
	}
	return salida;
}

function especificaciones(texto) {
	const salida = [];
	const regex = /(?:from\s+|import\s*\(\s*)['"]([^'"]+)['"]/g;
	let coincidencia;
	while ((coincidencia = regex.exec(texto)) !== null) salida.push(coincidencia[1]);
	return salida;
}

test('fronteras: ningún módulo web importa de otro salvo /biblioteca/js/publico.js (y las pruebas usan rutas absolutas)', () => {
	const fallos = [];
	for (const id of MODULOS) {
		const raizModulo = path.join(RAICES, 'modules', id, 'web');
		for (const archivo of archivosJavaScript(raizModulo)) {
			const relativo = path.relative(raizModulo, archivo).split(path.sep).join('/');
			const esPrueba = relativo.startsWith('pruebas/');
			const texto = fs.readFileSync(archivo, 'utf8');
			for (const spec of especificaciones(texto)) {
				if (spec.startsWith('/js/')) continue;
				if (spec.startsWith('/')) {
					const m = spec.match(/^\/([a-z]+)\//);
					if (!m || !MODULOS.includes(m[1]) || m[1] === id) continue;
					if (esPrueba) continue;
					if (spec === '/biblioteca/js/publico.js') continue;
					fallos.push(`${id}/${relativo}: importa ${spec} de otro módulo`);
					continue;
				}
				if (!spec.startsWith('.')) continue;
				const destino = path.resolve(path.dirname(archivo), spec);
				const relativeRaiz = path.relative(RAICES, destino).split(path.sep);
				if (relativeRaiz[0] === 'modules' && MODULOS.includes(relativeRaiz[1]) && relativeRaiz[1] !== id) {
					fallos.push(`${id}/${relativo}: importa ${spec} de otro módulo con ruta relativa; usa /${relativeRaiz[1]}/...`);
				} else if (!esPrueba && relativeRaiz[0] === 'core') {
					fallos.push(`${id}/${relativo}: importa ${spec} del armazón con ruta relativa; usa /js/...`);
				}
			}
		}
	}
	assert.deepEqual(fallos, []);
});
