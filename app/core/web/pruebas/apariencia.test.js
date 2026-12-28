// Apariencia: qué modo sale de cada elección, cuándo se avisa y qué se rechaza.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { CLAVE_APARIENCIA, EVENTO_APARIENCIA, FONDOS, aplicarApariencia, elegirApariencia, leerApariencia, modoDe, vigilarApariencia } from '../js/apariencia.js';

function crearVentana({ guardada = null, sistemaDeDia = false } = {}) {
	const ventana = new EventTarget();
	const almacen = new Map(guardada ? [[CLAVE_APARIENCIA, guardada]] : []);
	const consulta = Object.assign(new EventTarget(), { matches: sistemaDeDia });
	const color = { valor: '', setAttribute(_, valor) { this.valor = valor; } };
	ventana.localStorage = { getItem: (clave) => almacen.get(clave) ?? null, setItem: (clave, valor) => almacen.set(clave, valor) };
	ventana.matchMedia = () => consulta;
	ventana.CustomEvent = CustomEvent;
	ventana.document = { documentElement: { dataset: {} }, querySelector: () => color };
	const avisos = [];
	ventana.addEventListener(EVENTO_APARIENCIA, (evento) => avisos.push(evento.detail.modo));
	return { ventana, consulta, color, avisos, modo: () => ventana.document.documentElement.dataset.mode };
}

test('de serie sigue al sistema, y un valor guardado que no vale cuenta como sistema', () => {
	assert.equal(leerApariencia(crearVentana().ventana), 'sistema');
	assert.equal(leerApariencia(crearVentana({ guardada: 'malva' }).ventana), 'sistema');
	assert.equal(modoDe('sistema', crearVentana({ sistemaDeDia: true }).ventana), 'day');
	assert.equal(modoDe('sistema', crearVentana().ventana), 'night');
});

test('Día y Noche mandan sobre el sistema', () => {
	assert.equal(modoDe('dia', crearVentana().ventana), 'day');
	assert.equal(modoDe('noche', crearVentana({ sistemaDeDia: true }).ventana), 'night');
});

test('elegir guarda, aplica el modo y el color de la barra, y avisa aunque el modo no cambie', () => {
	const { ventana, color, avisos, modo } = crearVentana();
	aplicarApariencia(ventana);
	elegirApariencia('noche', ventana);
	elegirApariencia('dia', ventana);
	assert.equal(leerApariencia(ventana), 'dia');
	assert.equal(modo(), 'day');
	assert.equal(color.valor, FONDOS.day);
	assert.deepEqual(avisos, ['night', 'night', 'day']);
	assert.throws(() => elegirApariencia('malva', ventana), /desconocida/);
});

test('sigue al sistema en vivo y a otra pestaña', () => {
	const { ventana, consulta, modo } = crearVentana();
	vigilarApariencia(ventana);
	consulta.matches = true;
	consulta.dispatchEvent(new Event('change'));
	assert.equal(modo(), 'day');
	ventana.localStorage.setItem(CLAVE_APARIENCIA, 'noche');
	ventana.dispatchEvent(Object.assign(new Event('storage'), { key: CLAVE_APARIENCIA }));
	assert.equal(modo(), 'night');
});

test('el guion de cabecera usa la misma clave y los mismos fondos', () => {
	const pagina = readFileSync(new URL('../index.html', import.meta.url), 'utf8');
	for (const dato of [CLAVE_APARIENCIA, FONDOS.day, FONDOS.night]) assert.ok(pagina.includes(dato), dato);
});

test('el reproductor de vídeo declara la paleta de noche, para seguir a oscuras de día', () => {
	const hoja = readFileSync(new URL('../css/app.css', import.meta.url), 'utf8');
	const [, paleta] = hoja.match(/:root, \.reproductor \{([^}]*)\}/);
	for (const color of ['color-scheme: dark', '--paper:', '--ink-0:', '--ember:', '--ok-texto:', '--hover:']) assert.ok(paleta.includes(color), color);
});
