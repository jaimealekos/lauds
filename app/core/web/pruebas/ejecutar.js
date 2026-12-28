// Lanza todas las pruebas web (armazón y módulos) con una sola orden.
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const AQUI = path.dirname(fileURLToPath(import.meta.url));
const RAIZ = path.resolve(AQUI, '../../..');
const CARGADOR = pathToFileURL(path.join(AQUI, 'cargador.mjs')).href;

function recorrer(directorio, salida) {
	if (!fs.existsSync(directorio)) return;
	for (const entrada of fs.readdirSync(directorio, { withFileTypes: true })) {
		if (entrada.name === 'node_modules') continue;
		const completo = path.join(directorio, entrada.name);
		if (entrada.isDirectory()) {
			recorrer(completo, salida);
		} else if (entrada.isFile() && entrada.name.endsWith('.test.js')) {
			salida.push(completo);
		}
	}
}

const pruebas = [];
recorrer(AQUI, pruebas);
const modulos = path.join(RAIZ, 'modules');
for (const id of fs.readdirSync(modulos, { withFileTypes: true })) {
	if (!id.isDirectory() || id.name === 'lauds') continue;
	recorrer(path.join(modulos, id.name, 'web', 'pruebas'), pruebas);
}
pruebas.sort();
const resultado = spawnSync(process.execPath, [
	'--import', CARGADOR,
	'--test',
	...pruebas,
], {
	cwd: RAIZ,
	stdio: 'inherit',
});
process.exit(resultado.status === null ? 1 : resultado.status);
