import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { Armazon } from '../js/armazon.js';
import { crearHuecos } from '../js/huecos.js';
import { seleccionarModulosWeb, validarModulo } from '../js/modulos.js';
import {
	aplicarClaseRuta,
	esAvisoDeMedida,
	modulosRetienenRecarga,
	montarZonasPersistentesEn,
} from '../js/lauds.js';
import { AMANECER } from '../js/vidriera.js';
import { ctxPrueba } from './textos-prueba.js';
import { NodoFalso, conEntornoFalso, crearDocumento } from './ayuda-dom.js';

const AQUI = path.dirname(fileURLToPath(import.meta.url));
const RAIZ = path.resolve(AQUI, '../../..');

function rutaValida(extra = {}) {
	return {
		nombre: 'ruta',
		analizar: () => null,
		montar: () => {},
		titulo: () => '',
		...extra,
	};
}

function crearArmazon(opciones = {}) {
	const rail = new NodoFalso('aside');
	const controles = new NodoFalso('div');
	const herramientas = new NodoFalso('div');
	const top = new NodoFalso('header');
	top.appendChild(herramientas);
	top.querySelector = (selector) => (selector === '.top-herramientas' ? herramientas : null);
	const q = new NodoFalso('input');
	q.setAttribute('placeholder', 'Buscar títulos, personas o ficheros…');
	const documento = crearDocumento({
		ids: { rail, 'controles-vista': controles, top, q },
	});
	const ctx = opciones.ctx || ctxPrueba({ modulos: ['lauds'] });
	const documentoAnterior = globalThis.document;
	globalThis.document = documento;
	let armazon;
	try {
		armazon = new Armazon({
			almacen: {
				bibliotecas: () => [],
				alCambiar: () => () => {},
				alEstado: () => () => {},
				estado: { red: 'conectado', version: 'v1' },
				salud: () => null,
			},
			rutas: { puedeAtras: () => false, puedeAdelante: () => false, atras() {}, adelante() {} },
			ctx,
			t: ctx.t,
			alBuscar: opciones.alBuscar,
		});
	} finally {
		if (documentoAnterior === undefined) delete globalThis.document;
		else globalThis.document = documentoAnterior;
	}
	return { armazon, ctx, documento, rail, herramientas, q, controles, top };
}

test('módulos: validarModulo acepta los campos nuevos y rechaza los inválidos nombrando el campo', () => {
	const valido = validarModulo({
		id: 'x',
		persistente() {},
		retenerRecarga() { return false; },
		rutas: [rutaValida({ clase: 'x-activo', buscador: { placeholder: 'x.placeholder' } })],
	}, 'x');
	assert.equal(typeof valido.persistente, 'function');
	assert.throws(
		() => validarModulo({ id: 'x', persistente: 1 }, 'x'),
		/persistente/,
	);
	assert.throws(
		() => validarModulo({ id: 'x', retenerRecarga: true }, 'x'),
		/retenerRecarga/,
	);
	assert.throws(
		() => validarModulo({ id: 'x', rutas: [rutaValida({ clase: 'a b' })] }, 'x'),
		/clase/,
	);
	assert.throws(
		() => validarModulo({ id: 'x', rutas: [rutaValida({ buscador: {} })] }, 'x'),
		/buscador/,
	);
});

test('módulos: seleccionarModulosWeb incluye lauds', () => {
	const web = seleccionarModulosWeb([
		{ id: 'biblioteca', hasWeb: true },
		{ id: 'lauds', hasWeb: false },
		{ id: 'ajeno', hasWeb: false },
	]);
	assert.deepEqual(web.map((m) => m.id), ['biblioteca', 'lauds']);
});

test('zona persistente: crea un div por módulo una vez y llama a persistente con él', () => {
	const persistente = new NodoFalso('div');
	persistente.id = 'persistente';
	persistente.className = 'persistente';
	const documento = crearDocumento({ ids: { persistente } });
	const ctx = { prueba: true };
	const llamadas = [];
	const marcador = new NodoFalso('div');
	const modulos = [
		{
			id: 'lauds',
			definicion: {
				persistente(contenedor, contexto) {
					llamadas.push({ contenedor, contexto });
					contenedor.appendChild(marcador);
				},
			},
		},
		{ id: 'otro', definicion: {} },
	];
	montarZonasPersistentesEn(persistente, modulos, ctx, documento, () => {});
	assert.equal(llamadas.length, 1);
	assert.equal(llamadas[0].contexto, ctx);
	const zona = persistente.children[0];
	assert.equal(persistente.children.length, 1);
	assert.equal(zona.className, 'zona-modulo');
	assert.equal(zona.dataset.modulo, 'lauds');
	assert.equal(zona.parentNode, persistente);
	assert.equal(zona.children[0], marcador);
	assert.equal(llamadas[0].contenedor, zona);
});

test('zona persistente: si un módulo lanza o rechaza se registra con su id y los demás siguen', async () => {
	const persistente = new NodoFalso('div');
	persistente.id = 'persistente';
	const documento = crearDocumento({ ids: { persistente } });
	const errores = [];
	const marcador = new NodoFalso('div');
	const modulos = [
		{ id: 'malo', definicion: { persistente() { throw new Error('vaya'); } } },
		{ id: 'asincrono', definicion: { persistente() { return Promise.reject(new Error('tarde')); } } },
		{ id: 'bueno', definicion: { persistente(div) { div.appendChild(marcador); } } },
	];
	montarZonasPersistentesEn(persistente, modulos, {}, documento, (mensaje) => errores.push(String(mensaje)));
	await Promise.resolve();
	await Promise.resolve();
	assert.equal(persistente.children.length, 3);
	assert.equal(errores.length, 2);
	assert.match(errores[0], /malo/);
	assert.match(errores[1], /asincrono/);
	assert.equal(persistente.children[2].children[0], marcador);
});

test('huecos carril y barra.herramientas: se pintan al montar y tras cada ruta, con el módulo dueño', () => {
	const creadosLaudsCarril = [];
	const actualizadosLaudsCarril = [];
	const creadosLaudsBarra = [];
	const actualizadosLaudsBarra = [];
	const llamadasBibliotecaCarril = [];
	const llamadasBibliotecaBarra = [];
	let nodoLaudsCarril = null;
	let nodoLaudsBarra = null;
	const { armazon, ctx, documento, rail, herramientas } = crearArmazon();
	const huecos = crearHuecos(() => ctx);
	ctx.huecos = huecos;
	huecos.registrar('lauds', {
		carril(_c, datos) {
			creadosLaudsCarril.push(datos);
			if (!nodoLaudsCarril) {
				nodoLaudsCarril = new NodoFalso('div');
				nodoLaudsCarril.className = 'bloque-lauds';
				nodoLaudsCarril._actualizar = (nuevos) => actualizadosLaudsCarril.push(nuevos);
			}
			return nodoLaudsCarril;
		},
		'barra.herramientas'(_c, datos) {
			creadosLaudsBarra.push(datos);
			if (!nodoLaudsBarra) {
				nodoLaudsBarra = new NodoFalso('div');
				nodoLaudsBarra.className = 'barra-lauds';
				nodoLaudsBarra._actualizar = (nuevos) => actualizadosLaudsBarra.push(nuevos);
			}
			return nodoLaudsBarra;
		},
	});
	huecos.registrar('biblioteca', {
		carril(_c, datos) {
			llamadasBibliotecaCarril.push(datos);
			const nodo = new NodoFalso('div');
			nodo.textContent = 'biblioteca';
			return nodo;
		},
		'barra.herramientas'(_c, datos) {
			llamadasBibliotecaBarra.push(datos);
			const nodo = new NodoFalso('div');
			nodo.textContent = 'biblioteca';
			return nodo;
		},
	});
	conEntornoFalso(documento, () => {
		armazon.montar();
		try {
			assert.ok(armazon.railModulos);
			assert.ok(armazon.topModulos);
			const menu = armazon.railModulos.parentNode;
			assert.equal(menu.parentNode, rail);
			assert.equal(armazon.topModulos.parentNode, herramientas);
			// Fila de accesos y, después, el menú del módulo.
			assert.equal(rail.children[0].classList.contains('rail-accesos'), true);
			assert.equal(rail.children.indexOf(menu), 1);
			const rotulo = menu.children.find((nodo) => nodo.classList.contains('rail-rotulo'));
			assert.ok(menu.children.indexOf(rotulo) > menu.children.indexOf(armazon.railModulos));
			assert.equal(armazon.railModulos.children[0], nodoLaudsCarril);
			assert.equal(armazon.topModulos.children[0], nodoLaudsBarra);

			armazon.marcarRuta({ nombre: 'lauds' }, {
				modulo: 'lauds',
				definicion: { nombre: 'lauds', modulo: 'lauds' },
			});
			armazon.marcarRuta({ nombre: 'biblioteca', id: '1' }, {
				modulo: 'biblioteca',
				definicion: { nombre: 'biblioteca', modulo: 'biblioteca' },
			});
			armazon.marcarRuta({ nombre: 'ajustes' }, {
				modulo: null,
				definicion: { nombre: 'ajustes' },
			});
			assert.deepEqual(
				[creadosLaudsCarril[0], ...actualizadosLaudsCarril].map((d) => d.modulo),
				[null, 'lauds', 'biblioteca', null],
			);
			assert.deepEqual(
				[creadosLaudsBarra[0], ...actualizadosLaudsBarra].map((d) => d.modulo),
				[null, 'lauds', 'biblioteca', null],
			);
			assert.deepEqual(llamadasBibliotecaCarril.map((d) => d.modulo), [null, 'lauds', 'biblioteca', null]);
			assert.deepEqual(llamadasBibliotecaBarra.map((d) => d.modulo), [null, 'lauds', 'biblioteca', null]);
			assert.equal(armazon.railModulos.children[0], nodoLaudsCarril);
			assert.equal(armazon.topModulos.children[0], nodoLaudsBarra);
			assert.equal(actualizadosLaudsCarril[0].ruta.nombre, 'lauds');
			assert.equal(actualizadosLaudsCarril[0].id, 'carril');
			assert.equal(actualizadosLaudsBarra[0].id, 'barra');

			// Cambio de idioma (refrescarTextos): el carril se reconstruye y el bloque de los módulos sigue en él.
			const bloque = armazon.railModulos;
			armazon._railConstruido = false;
			armazon.pintarRail();
			assert.equal(armazon.railModulos, bloque);
			assert.equal(bloque.parentNode.parentNode, rail);
			assert.equal(rail.children.indexOf(bloque.parentNode), 1);
			assert.equal(rail.children[0].classList.contains('rail-accesos'), true);
			assert.equal(bloque.children[0], nodoLaudsCarril);
		} finally {
			armazon.destruir();
		}
	});
});

test('buscador cedido: rutaCedida devuelve la definición con buscador y el armazón ignora #q', () => {
	const llamadas = [];
	const { armazon, ctx, documento, q } = crearArmazon({ alBuscar: (texto, opciones) => llamadas.push({ texto, opciones }) });
	const definicion = {
		nombre: 'lauds',
		modulo: 'lauds',
		buscador: { placeholder: 'lauds.shell.buscar.placeholder' },
	};
	conEntornoFalso(documento, () => {
		armazon.montar();
		try {
			armazon.marcarRuta({ nombre: 'lauds' }, { modulo: 'lauds', definicion });
			assert.equal(armazon.rutaCedida(), definicion);
			armazon.fijarPlaceholderBuscador(definicion.buscador.placeholder);
			assert.equal(q.getAttribute('placeholder'), ctx.t('lauds.shell.buscar.placeholder'));
			q.value = 'música';
			q.dispatch('input', {});
			q.dispatch('keydown', { key: 'Enter', preventDefault() {} });
			q.dispatch('keydown', { key: 'Escape', preventDefault() {} });
			q.dispatch('blur', {});
			assert.equal(llamadas.length, 0);
			assert.equal(q.value, 'música');

			const otra = { nombre: 'biblioteca', modulo: 'biblioteca' };
			armazon.marcarRuta({ nombre: 'biblioteca', id: '1' }, {
				modulo: 'biblioteca',
				definicion: otra,
			});
			assert.equal(armazon.rutaCedida(), null);
			q.dispatch('input', {});
			assert.equal(llamadas.length, 1);
			assert.equal(llamadas[0].texto, 'música');
		} finally {
			armazon.destruir();
		}
	});
});

test('clase de ruta: se añade al montar una ruta con clase y se quita al pasar a una sin clase', () => {
	const html = new NodoFalso('html');
	let actual = aplicarClaseRuta(html, '', { clase: 'lauds-activo' });
	assert.equal(actual, 'lauds-activo');
	assert.equal(html.classList.contains('lauds-activo'), true);
	actual = aplicarClaseRuta(html, actual, { nombre: 'biblioteca' });
	assert.equal(actual, '');
	assert.equal(html.classList.contains('lauds-activo'), false);
});

test('recarga retenida: cualquier módulo que devuelva true o lance la retiene y se registra', () => {
	const errores = [];
	const modulos = [
		{ id: 'uno', definicion: { retenerRecarga: () => false } },
		{ id: 'dos', definicion: { retenerRecarga: () => true } },
		{ id: 'tres', definicion: { retenerRecarga: () => { throw new Error('fallo'); } } },
	];
	assert.equal(modulosRetienenRecarga(modulos, (mensaje) => errores.push(String(mensaje))), true);
	assert.equal(errores.length, 1);
	assert.match(errores[0], /tres/);
	assert.equal(modulosRetienenRecarga([
		{ id: 'uno', definicion: { retenerRecarga: () => false } },
		{ id: 'dos', definicion: {} },
	]), false);
});

test('índice y estilos: zona persistente, móvil y icono de la app', async () => {
	const html = await fs.readFile(path.join(RAIZ, 'core/web/index.html'), 'utf8');
	assert.match(html, /<meta name="apple-mobile-web-app-capable" content="yes">/);
	assert.match(html, /<meta name="mobile-web-app-capable" content="yes">/);
	assert.match(html, /<meta name="apple-mobile-web-app-status-bar-style" content="black-translucent">/);
	assert.match(html, /<link rel="apple-touch-icon" href="\/icons\/apple-touch-icon\.png">/);
	const mainFin = html.indexOf('</main>');
	const persistente = html.indexOf('<div id="persistente" class="persistente"></div>');
	const velo = html.indexOf('<div class="velo"');
	assert.ok(mainFin >= 0 && persistente > mainFin && persistente < velo);

	const css = await fs.readFile(path.join(RAIZ, 'core/web/css/app.css'), 'utf8');
	assert.doesNotMatch(css, /body\s*\{[^}]*min-width:\s*900px/);
	assert.match(css, /\.app\s*\{[^}]*grid-template-rows:\s*1fr auto/);
	assert.match(css, /\.persistente\s*\{\s*display:\s*contents;\s*\}/);
	assert.match(css, /\.zona-modulo\s*\{\s*display:\s*contents;\s*\}/);
	assert.match(css, /@media \(max-width: 900px\) \{[\s\S]*grid-template-columns:\s*1fr/);
	assert.match(css, /@media \(max-width: 900px\) \{[\s\S]*\.rail\.abierto\s*\{\s*display:\s*flex/);
	assert.match(css, /\.rail:not\(\.abierto\) \.rail-modulos > \* > :not\(\.nav\)\s*\{\s*display:\s*none/);
});

test('marca: la cabecera y la página de caída llevan la misma copia de marca/titulo.svg', async () => {
	const leer = async (ruta) => (await fs.readFile(path.join(RAIZ, ruta), 'utf8')).replaceAll('\r\n', '\n');
	const titulo = (await leer('marca/titulo.svg')).trim();
	assert.match(titulo, /^<svg /);
	assert.ok((await leer('core/web/index.html')).includes(titulo));
	assert.equal((await leer('escritorio/titulo.svg')).trim(), titulo);
});

test('marca: la ventana de carga de la app lleva la misma copia del amanecer', async () => {
	const copia = await fs.readFile(path.join(RAIZ, 'escritorio/amanecer.svg'), 'utf8');
	assert.equal(copia.replaceAll('\r\n', '\n').trim(), AMANECER.replaceAll('\r\n', '\n'));
});

test('arranque: la web avisa de que está cargada, también si falla', async () => {
	const js = (await fs.readFile(path.join(RAIZ, 'core/web/js/lauds.js'), 'utf8')).replaceAll('\r\n', '\n');
	assert.match(js, /function mostrarErrorArranque\(error\) \{\s*avisarCargada\(\);/);
	assert.match(js, /quitarInstantanea\(documento\);\s*avisarAlCargar\(\)/);
	assert.match(js, /dataset\.carga = 'lista'/);
});

test('textos: clave nueva en es y en y sin core.menu.lauds', async () => {
	const es = JSON.parse(await fs.readFile(path.join(RAIZ, 'core/web/i18n/es.json'), 'utf8'));
	const en = JSON.parse(await fs.readFile(path.join(RAIZ, 'core/web/i18n/en.json'), 'utf8'));
	assert.equal(
		es['core.web.nueva_retenida'],
		'Hay una versión nueva de lauds: se cargará cuando recargues la página.',
	);
	assert.equal(
		en['core.web.nueva_retenida'],
		'A new version of lauds is available: it will load when you reload the page.',
	);
	assert.equal(es['core.modo.ir_video'], 'Cambiar a vídeo');
	assert.equal(es['core.modo.ir_musica'], 'Cambiar a música');
	assert.equal(en['core.modo.ir_video'], 'Switch to video');
	assert.equal(en['core.modo.ir_musica'], 'Switch to music');
	assert.equal('core.menu.lauds' in es, false);
	assert.equal('core.menu.lauds' in en, false);
});

test('lauds.js: persistente antes de la primera ruta, actualizarRuta sin remontar y sin menú fijo de lauds', async () => {
	const fuente = await fs.readFile(path.join(RAIZ, 'core/web/js/lauds.js'), 'utf8');
	assert.match(fuente, /armazon\.montar\(\);\s*montarZonasPersistentes\(\);\s*montarAcerca\(\);\s*instalarAtajos\(\);\s*rutas\.iniciar\(\);/);
	assert.match(fuente, /const CLAVE_MODO = 'lauds\.modo';/);
	assert.match(fuente, /modoInicial: modo/);
	assert.match(fuente, /alCambiarModo,/);
	assert.doesNotMatch(fuente, /core\.menu\.lauds/);
	assert.match(fuente, /vistaActual\.definicion === definicionEntrante/);
	assert.match(fuente, /typeof vistaPrevia\.actualizarRuta === 'function'/);
	assert.match(fuente, /vistaPrevia\.actualizarRuta\(ruta, opciones\)/);
	assert.match(fuente, /core\.web\.nueva_retenida/);
	assert.match(fuente, /if \(tostadaRetenidaMostrada\) return;/);
});

test('el aviso de ResizeObserver no se enseña como fallo; los errores de verdad, sí', () => {
	assert.equal(esAvisoDeMedida({ message: 'ResizeObserver loop completed with undelivered notifications.' }), true);
	assert.equal(esAvisoDeMedida({ message: 'ResizeObserver loop limit exceeded' }), true);
	assert.equal(esAvisoDeMedida({ message: 'x is not defined', error: new Error('x is not defined') }), false);
	assert.equal(esAvisoDeMedida({}), false);
});
