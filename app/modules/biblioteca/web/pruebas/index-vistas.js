// Entrada para que `node --test pruebas/vistas/` cargue todas las pruebas del módulo.
import { readdirSync } from 'node:fs';

const directorio = new URL('./', import.meta.url);
const nombres = readdirSync(directorio)
	.filter((nombre) => nombre.endsWith('.test.js'))
	.sort();
for (const nombre of nombres) {
	await import(new URL(nombre, directorio));
}
