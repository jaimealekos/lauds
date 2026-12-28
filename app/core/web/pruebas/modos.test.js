import test from 'node:test';
import assert from 'node:assert/strict';
import { destinoDeModo, paginaEnModo } from '../js/modos.js';

const bibliotecas = [
	{ id: 'plex:library:1', tipo: 'artist' },
	{ id: 'plex:library:2', tipo: 'movie' },
	{ id: 'plex:library:3', tipo: 'show' },
];

test('modos: música abre el inicio de lauds aunque la última biblioteca sea otra', () => {
	assert.equal(destinoDeModo('musica', { bibliotecas, ultima: 'plex:library:1', hayLauds: true }), '/lauds/');
	assert.equal(destinoDeModo('musica', { hayLauds: true }), '/lauds/');
});

test('modos: sin lauds, música abre su primera biblioteca', () => {
	assert.match(destinoDeModo('musica', { bibliotecas }), /library.*1$/);
});

test('modos: vídeo abre la última biblioteca de vídeo y nunca una de música', () => {
	assert.match(destinoDeModo('video', { bibliotecas, ultima: 'plex:library:3', hayLauds: true }), /3$/);
	assert.match(destinoDeModo('video', { bibliotecas, ultima: 'plex:library:1', hayLauds: true }), /2$/);
});

test('modos: con un solo tipo de biblioteca se abre la que hay, y sin ninguna no hay destino', () => {
	assert.match(destinoDeModo('video', { bibliotecas: [bibliotecas[0]] }), /1$/);
	assert.equal(destinoDeModo('video'), null);
	assert.equal(destinoDeModo('musica'), null);
});

test('modos: vídeo abre su Inicio cuando lo hay, aunque haya una última biblioteca', () => {
	assert.equal(destinoDeModo('video', { bibliotecas, ultima: 'plex:library:3', hayInicioVideo: true }), '/video');
	assert.equal(destinoDeModo('musica', { bibliotecas, hayLauds: true, hayInicioVideo: true }), '/lauds/');
});

test('modos: Salud, Ajustes y estadísticas pasan a su pareja del otro modo', () => {
	for (const [video, musica] of [['/salud', '/lauds/revisar'], ['/ajustes', '/lauds/config'], ['/estadisticas', '/lauds/laudstats']]) {
		assert.equal(paginaEnModo(video, 'musica'), musica);
		assert.equal(paginaEnModo(musica, 'video'), video);
		assert.equal(paginaEnModo(`${musica}/detalle`, 'video'), video);
	}
	assert.equal(paginaEnModo('/salud/idioma', 'video'), '/salud/idioma');
});

test('modos: Descargas y Compresión se quedan donde están', () => {
	for (const ruta of ['/descargas', '/compresion']) {
		assert.equal(paginaEnModo(ruta, 'musica'), ruta);
		assert.equal(paginaEnModo(ruta, 'video'), ruta);
	}
});

test('modos: sin pareja, Salud y Ajustes se mantienen y las estadísticas van a la entrada del modo', () => {
	const ninguna = () => false;
	assert.equal(paginaEnModo('/salud/idioma', 'musica', ninguna), '/salud/idioma');
	assert.equal(paginaEnModo('/ajustes', 'musica', ninguna), '/ajustes');
	assert.equal(paginaEnModo('/estadisticas', 'musica', ninguna), null);
});

test('modos: las demás páginas no tienen equivalente', () => {
	for (const ruta of ['/', '/video', '/lauds/', '/saludx', '/lauds/descargas/buscar']) {
		assert.equal(paginaEnModo(ruta, 'musica'), null);
		assert.equal(paginaEnModo(ruta, 'video'), null);
	}
});
