import test from 'node:test';
import assert from 'node:assert/strict';
import {
	colorPlaca,
	crearPortada,
	elegirAnchoMiniatura,
	iniciales,
	pintarPortada,
	tintaSobre,
} from '../js/portada.js';
import { conEntornoFalso, crearDocumento } from '../../../../core/web/pruebas/ayuda-dom.js';

test('portada: la letra de la placa contrasta con el color del cartel', () => {
	assert.equal(tintaSobre('#f0e0a0'), '#000');
	assert.equal(tintaSobre('#fea'), '#000');
	assert.equal(tintaSobre('#203040'), '#fff');
	assert.equal(tintaSobre('rgb(20, 30, 40)'), '#fff');
	assert.equal(tintaSobre(''), '');
	assert.equal(tintaSobre(null), '');
});

test('portada: iniciales saltan artículos y usan las dos primeras palabras', () => {
	assert.equal(iniciales('El Señor de los Anillos'), 'SD');
	assert.equal(iniciales('The Matrix'), 'M');
	assert.equal(iniciales('Los Soprano'), 'S');
	assert.equal(iniciales('  la   isla  '), 'I');
	assert.equal(iniciales(''), '?');
	assert.equal(iniciales(null), '?');
});

test('portada: miniatura de 240 o 480 según ancho y densidad', () => {
	assert.equal(elegirAnchoMiniatura(176, 1), 240);
	assert.equal(elegirAnchoMiniatura(176, 2), 480);
	assert.equal(elegirAnchoMiniatura(120, 2), 240);
	assert.equal(elegirAnchoMiniatura(121, 2), 480);
	assert.equal(elegirAnchoMiniatura(300, 1), 480);
	assert.equal(elegirAnchoMiniatura(176, 0), 240);
});

test('portada: la placa usa una de las ocho variables de color', () => {
	for (const id of ['plex:item:1', 'plex:item:2', 'otro']) {
		assert.match(colorPlaca(id), /^var\(--placa-[0-7]\)$/);
	}
	assert.equal(colorPlaca('plex:item:1'), colorPlaca('plex:item:1'));
});

test('pintarPortada pinta el color medio y deja la imagen visible sin esperar a onload', () => {
	conEntornoFalso(crearDocumento(), () => {
		const caja = crearPortada();
		pintarPortada(
			caja,
			{ id: 'plex:item:1', title: 'El árbol', color: '#123456', img: 'a' },
			{ ancho: 176, alto: 264, url: 'http://nas/img/240/a.jpg' },
		);
		const img = caja._img;
		assert.equal(caja.style.backgroundColor, '#123456');
		assert.equal(caja._iniciales.textContent, 'Á');
		assert.equal(img.hidden, false);
		assert.equal(img.onload, null);
		assert.equal(img.srcAsignaciones, 1);
		assert.equal(img.src, 'http://nas/img/240/a.jpg');
	});
});

test('pintarPortada quita la portada anterior de un nodo reciclado antes de pedir la nueva', () => {
	conEntornoFalso(crearDocumento(), () => {
		const caja = crearPortada();
		const img = caja._img;
		pintarPortada(caja, { id: 'plex:item:1', title: 'Una', color: '#111111' }, { ancho: 176, alto: 264, url: 'http://nas/img/240/a.jpg' });
		const quitadas = [];
		const quitar = img.removeAttribute.bind(img);
		img.removeAttribute = (nombre) => {
			quitadas.push([nombre, img.src]);
			quitar(nombre);
		};
		pintarPortada(caja, { id: 'plex:item:2', title: 'Otra', color: '#222222' }, { ancho: 176, alto: 264, url: 'http://nas/img/240/b.jpg' });
		assert.deepEqual(quitadas, [['src', 'http://nas/img/240/a.jpg']]);
		assert.equal(img.src, 'http://nas/img/240/b.jpg');
		assert.equal(caja.style.backgroundColor, '#222222');
	});
});

test('pintarPortada recuerda una imagen fallida y no la vuelve a pedir en el mismo elemento', () => {
	conEntornoFalso(crearDocumento(), () => {
		const caja = crearPortada();
		const fila = { id: 'plex:item:1', title: 'Una', color: '#654321', img: 'rota' };
		const url = 'http://nas/img/240/rota.jpg';
		pintarPortada(caja, fila, { ancho: 176, alto: 264, url });
		const img = caja._img;
		assert.equal(img.srcAsignaciones, 1);
		img.onerror();
		assert.equal(img.hidden, true);
		assert.equal(img.src, '');
		assert.equal(caja.style.backgroundColor, '#654321');

		pintarPortada(caja, fila, { ancho: 176, alto: 264, url });
		assert.equal(img.srcAsignaciones, 1);
		assert.equal(img.hidden, true);
		assert.equal(img.src, '');
		assert.equal(caja.style.backgroundColor, '#654321');

		pintarPortada(caja, fila, {
			ancho: 176,
			alto: 264,
			url: 'http://nas/img/240/buena.jpg',
		});
		assert.equal(img.srcAsignaciones, 2);
		assert.equal(img.src, 'http://nas/img/240/buena.jpg');
		assert.equal(img.hidden, false);
	});
});
