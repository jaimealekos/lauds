// Paridad de los paquetes de idioma y claves usadas por la web.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const RAIZ = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');

function leerJson(ruta) {
	return JSON.parse(fs.readFileSync(ruta, 'utf8'));
}

function carpetasIdioma() {
	const salida = [];
	const core = path.join(RAIZ, 'core/web/i18n');
	if (fs.existsSync(core)) salida.push({ id: 'core', carpeta: core });
	const modulos = path.join(RAIZ, 'modules');
	if (fs.existsSync(modulos)) {
		for (const entrada of fs.readdirSync(modulos, { withFileTypes: true })) {
			if (!entrada.isDirectory()) continue;
			const carpeta = path.join(modulos, entrada.name, 'web', 'i18n');
			if (fs.existsSync(carpeta)) salida.push({ id: entrada.name, carpeta });
		}
	}
	return salida;
}

function marcadores(valor) {
	const salida = new Set();
	const textos = typeof valor === 'string'
		? [valor]
		: Object.values(valor || {}).filter((item) => typeof item === 'string');
	for (const texto of textos) {
		for (const coincidencia of texto.matchAll(/\{([A-Za-z0-9_]+)\}/g)) salida.add(coincidencia[1]);
	}
	return [...salida].sort();
}

function comprobarPar(catalogo, id, es, en) {
	const clavesEs = Object.keys(es).sort();
	const clavesEn = Object.keys(en).sort();
	assert.deepEqual(clavesEn, clavesEs, `${id}: las claves de en no coinciden con es`);
	for (const clave of clavesEs) {
		assert.ok(clave.startsWith(`${id}.`), `${id}: la clave ${clave} no empieza por el id del módulo`);
		const vEs = es[clave];
		const vEn = en[clave];
		for (const [lado, valor] of [['es', vEs], ['en', vEn]]) {
			if (typeof valor === 'string') continue;
			assert.ok(valor && typeof valor === 'object' && !Array.isArray(valor),
				`${id}: ${clave} en ${lado} no es texto ni objeto de plurales`);
			assert.equal(typeof valor.other, 'string', `${id}: ${clave} en ${lado} no tiene forma other`);
			for (const [forma, texto] of Object.entries(valor)) {
				assert.equal(typeof texto, 'string', `${id}: ${clave}.${forma} en ${lado} no es texto`);
			}
		}
		assert.equal(typeof vEs, typeof vEn, `${id}: ${clave} tiene tipos distintos en es y en`);
		assert.deepEqual(marcadores(vEn), marcadores(vEs), `${id}: ${clave} tiene marcadores distintos en es y en`);
	}
}

test('i18n: paridad de claves, marcadores y plurales entre es y en por módulo', () => {
	const carpetas = carpetasIdioma();
	assert.ok(carpetas.some((item) => item.id === 'core'), 'falta el paquete de core');
	for (const { id, carpeta } of carpetas) {
		const es = leerJson(path.join(carpeta, 'es.json'));
		const en = leerJson(path.join(carpeta, 'en.json'));
		comprobarPar(carpeta, id, es, en);
	}
});

function archivosWeb(directorio, salida = []) {
	if (!fs.existsSync(directorio)) return salida;
	for (const entrada of fs.readdirSync(directorio, { withFileTypes: true })) {
		if (entrada.name === 'node_modules' || entrada.name === 'pruebas' || entrada.name === 'vendor') continue;
		const completo = path.join(directorio, entrada.name);
		if (entrada.isDirectory()) archivosWeb(completo, salida);
		else if (entrada.isFile() && (entrada.name.endsWith('.js') || entrada.name.endsWith('.html'))) salida.push(completo);
	}
	return salida;
}

test('i18n: toda clave usada en la web existe en el es.json de su módulo', () => {
	const catalogos = new Map();
	for (const { id, carpeta } of carpetasIdioma()) {
		catalogos.set(id, leerJson(path.join(carpeta, 'es.json')));
	}
	const raices = [path.join(RAIZ, 'core/web')];
	for (const nombre of ['biblioteca', 'vigilia', 'scriptorium', 'vespers']) {
		raices.push(path.join(RAIZ, 'modules', nombre, 'web'));
	}
	const patron = /['"`]((?:core|biblioteca|vigilia|scriptorium|vespers)\.[A-Za-z0-9_.]+)['"`]/g;
	const fallos = [];
	for (const raiz of raices) {
		for (const archivo of archivosWeb(raiz)) {
			const texto = fs.readFileSync(archivo, 'utf8');
			for (const coincidencia of texto.matchAll(patron)) {
				const clave = coincidencia[1];
				const id = clave.split('.')[0];
				const catalogo = catalogos.get(id);
				if (!catalogo || !Object.prototype.hasOwnProperty.call(catalogo, clave)) {
					fallos.push(`${path.relative(RAIZ, archivo)}: ${clave}`);
				}
			}
		}
	}
	assert.deepEqual([...new Set(fallos)], []);
});
