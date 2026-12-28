import test from 'node:test';
import assert from 'node:assert/strict';
import { analizarVtt } from '../js/reproductor/vtt.js';

test('vtt: cabecera, horas y sin horas, NOTE y STYLE saltados y etiquetas filtradas', () => {
	const texto = `WEBVTT

NOTE esto no es un subtítulo
no debe salir

STYLE
::cue { color: red; }

1
00:00:01.000 --> 00:00:03.500 align:start
<i>Hola</i> <c.x>mundo</c.x>

00:01.500 --> 00:03.000
<b>Otra</b> <u>línea</u>
`;
	assert.deepEqual(analizarVtt(texto), [
		{ inicio: 1, fin: 3.5, texto: '<i>Hola</i> mundo' },
		{ inicio: 1.5, fin: 3, texto: '<b>Otra</b> <u>línea</u>' },
	]);
});

test('vtt: sin cabecera WEBVTT lanza error', () => {
	assert.throws(() => analizarVtt('00:00:01.000 --> 00:00:02.000\nHola'), /WEBVTT/);
});
