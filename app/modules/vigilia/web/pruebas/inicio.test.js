import test from 'node:test';
import assert from 'node:assert/strict';
import { claveSaludo, montarInicio, tarjetasPorEstante } from '../js/vistas/inicio.js';
import { analizarRuta } from '../js/rutas.js';
import { NodoFalso, buscarEnArbol, crearDocumento } from '../../../../core/web/pruebas/ayuda-dom.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctxEspanol = ctxPrueba({ modulos: ['vigilia'] });
const tick = () => new Promise((resolve) => setTimeout(resolve, 0));

function buscarTodos(nodo, condicion, salida = []) {
	if (condicion(nodo)) salida.push(nodo);
	for (const hijo of nodo.children || []) buscarTodos(hijo, condicion, salida);
	return salida;
}

const conClase = (nodo, clase) => buscarTodos(nodo, (n) => n.classList && n.classList.contains(clase));

function textoDe(nodo) {
	return [nodo.textContent, ...(nodo.children || []).map(textoDe)].join(' ');
}

const pelicula = (id, extra = {}) => ({ id, kind: 'movie', title: `Película ${id}`, year: 2001, added: 1500000000, img: '', color: '#223344', ...extra });

// Monta la vista con un servidor simulado y devuelve lo que hace falta para mirarla.
async function montar(t, respuesta, { filas = [] } = {}) {
	const anterior = globalThis.document;
	globalThis.document = crearDocumento();
	const contenedor = new NodoFalso('div');
	const peticiones = [];
	const destinos = [];
	const porId = new Map(filas.map((fila) => [fila.id, fila]));
	const vista = montarInicio({
		contenidoEl: contenedor,
		almacen: {
			alCambiar: () => () => {},
			bibliotecas: () => [
				{ id: 'cine', tipo: 'movies', total: 1200 },
				{ id: 'corto', tipo: 'movies', total: 34 },
				{ id: 'series', tipo: 'shows', total: 1 },
				{ id: 'discos', tipo: 'music', total: 99 },
			],
			elemento: (id) => porId.get(id) || null,
			miniatura: () => '',
		},
		api: {
			peticion: async (url) => {
				peticiones.push(url);
				const dato = typeof respuesta === 'function' ? respuesta() : respuesta;
				if (dato instanceof Error) throw dato;
				return dato;
			},
		},
		armazon: { fijarMigas() {}, fijarControles() {} },
		navegar: (url) => destinos.push(url),
		ctx: ctxEspanol,
	});
	t.after(() => {
		vista.desmontar();
		if (anterior === undefined) delete globalThis.document;
		else globalThis.document = anterior;
	});
	await tick();
	return { vista, contenedor, peticiones, destinos };
}

const datos = (extra = {}) => ({ premieres: [], resume: [], resume_source: 'plex', closet: [], ...extra });

test('inicio de vídeo: `cargada` se cumple con las estanterías ya pintadas, y también si falla', async (t) => {
	const bien = await montar(t, datos({ premieres: ['a'] }), { filas: [pelicula('a')] });
	await bien.vista.cargada;
	assert.match(textoDe(bien.contenedor), /Película a/);
	const mal = await montar(t, new Error('sin servidor'));
	await mal.vista.cargada;
	assert.match(textoDe(mal.contenedor), /sin servidor/);
});

test('inicio de vídeo: ruta propia', () => {
	assert.deepEqual(analizarRuta('/video'), { nombre: 'inicio-video' });
	assert.deepEqual(analizarRuta('/video/'), { nombre: 'inicio-video' });
	assert.equal(analizarRuta('/videoteca'), null);
});

test('inicio de vídeo: las estanterías llenan sus filas, dos como mínimo', () => {
	assert.equal(tarjetasPorEstante(1), 12);
	assert.equal(tarjetasPorEstante(5), 10);
	assert.equal(tarjetasPorEstante(8), 16);
	assert.equal(tarjetasPorEstante(17), 34);
});

test('inicio de vídeo: saludo según la hora', () => {
	assert.deepEqual([0, 5, 6, 12, 13, 20, 21].map((hora) => claveSaludo(hora).split('_').pop()),
		['noche', 'noche', 'dia', 'dia', 'tarde', 'tarde', 'noche']);
});

test('inicio de vídeo: tres estanterías en orden, con lo que falta y desde cuándo', async (t) => {
	const { contenedor } = await montar(t, datos({
		premieres: ['a'],
		resume: [{ id: 'b', position_ms: 1200000, duration_ms: 4800000 }],
		closet: ['c'],
	}), { filas: [pelicula('a'), pelicula('b'), pelicula('c')] });
	assert.deepEqual(conClase(contenedor, 'seccion-h2').map((n) => n.textContent),
		['Últimos estrenos', 'A medias', 'Películas olvidadas']);
	assert.deepEqual(conClase(contenedor, 'tarjeta-s').map((n) => n.textContent),
		['2001', 'quedan 60 min', 'sin ver · desde 2017']);
	const progreso = conClase(contenedor, 'inicio-progreso');
	assert.equal(progreso.length, 1);
	assert.equal(progreso[0].children[0].style.width, '25%');
	const cabecera = textoDe(conClase(contenedor, 'hero')[0]);
	assert.match(cabecera, /1\.234 películas · 1 serie/);
	assert.doesNotMatch(cabecera, /99/);
});

test('inicio de vídeo: sin películas que enseñar no hay estantería, y lo que no está en el catálogo se salta', async (t) => {
	const { contenedor } = await montar(t, datos({ premieres: ['fuera', 'a'], closet: ['fuera'] }), { filas: [pelicula('a')] });
	assert.deepEqual(conClase(contenedor, 'seccion-h2').map((n) => n.textContent), ['Últimos estrenos']);
	assert.equal(conClase(contenedor, 'tarjeta').length, 1);
});

test('inicio de vídeo: el botón de la tarjeta reproduce sin abrir la ficha', async (t) => {
	const { contenedor, destinos } = await montar(t, datos({ premieres: ['a'] }), { filas: [pelicula('a')] });
	let parado = 0;
	const boton = buscarEnArbol(contenedor, (n) => n.classList && n.classList.contains('tarjeta-ver'));
	boton.dispatch('click', { preventDefault: () => { parado += 1; }, stopPropagation: () => { parado += 1; } });
	assert.deepEqual(destinos, ['/ver/a']);
	assert.equal(parado, 2);
});

test('inicio de vídeo: si el servidor falla lo dice y deja reintentar', async (t) => {
	let falla = true;
	const { contenedor } = await montar(t, () => (falla ? new Error('sin conexión') : datos({ premieres: ['a'] })), { filas: [pelicula('a')] });
	assert.match(textoDe(conClase(contenedor, 'vacio')[0]), /sin conexión/);
	falla = false;
	conClase(contenedor, 'btn')[0].click();
	await tick();
	assert.equal(conClase(contenedor, 'vacio').length, 0);
	assert.equal(conClase(contenedor, 'tarjeta').length, 1);
});

test('inicio de vídeo: «Otra tirada» pide otra semilla', async (t) => {
	const { contenedor, peticiones } = await montar(t, datos({ closet: ['c'] }), { filas: [pelicula('c')] });
	buscarTodos(contenedor, (n) => n.tagName === 'BUTTON' && n.classList.contains('ver-todo'))[0].click();
	await tick();
	assert.match(peticiones.at(-1), /^\/api\/vigilia\/home\?seed=[1-9]\d*$/);
});
