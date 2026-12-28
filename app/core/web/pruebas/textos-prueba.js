// Contexto de textos de prueba: carga los es.json de lauds y de los módulos.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { crearTextos } from '../js/textos.js';
import { crearFormato } from '../js/formato.js';

const RAIZ = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');

function leer(carpeta, idioma) {
	const ruta = path.join(RAIZ, carpeta, 'i18n', `${idioma}.json`);
	return fs.existsSync(ruta) ? JSON.parse(fs.readFileSync(ruta, 'utf8')) : {};
}

export function textosPrueba(modulos = [], idioma = 'es') {
	const textos = {};
	const fuentes = ['core/web', ...modulos.map((id) => `modules/${id}/web`)];
	for (const fuente of fuentes) Object.assign(textos, leer(fuente, idioma));
	return textos;
}

export function ctxPrueba(opciones = {}) {
	const modulos = Array.isArray(opciones.modulos) ? opciones.modulos : [];
	const idioma = opciones.idioma || 'es';
	const propios = textosPrueba(modulos, idioma);
	const ingles = idioma === 'en' ? propios : textosPrueba(modulos, 'en');
	const textos = crearTextos({ idioma, textos: propios, ingles });
	return {
		idioma,
		formato: crearFormato(idioma),
		textos,
		t: (clave, parametros) => textos.t(clave, parametros),
		...opciones,
	};
}
