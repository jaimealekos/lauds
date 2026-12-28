import test from 'node:test';
import assert from 'node:assert/strict';
import { nombreOficio, textoOficios } from '../js/vistas/cine.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

const ctx = ctxPrueba({ modulos: ['vigilia'] });

test('oficios de IMDb: traducidos y sin repetir', () => {
	assert.equal(nombreOficio('camera_department', ctx), 'Cámara');
	assert.equal(nombreOficio('assistant_director', ctx), 'Ayudantía de dirección');
	assert.equal(textoOficios(['actress', 'actor', 'editor', 'editorial_department', 'stunts'], ctx),
		'Interpretación, montaje, especialistas');
});

test('papel: solo el personaje de quien interpreta; géneros en castellano', async () => {
	const { papelVisible, nombreGenero } = await import('../js/vistas/cine.js');
	assert.equal(papelVisible({ role: 'actress', part: 'Elsa Rosado' }), 'Elsa Rosado');
	assert.equal(papelVisible({ role: 'writer', part: 'written by' }), '');
	assert.equal(papelVisible({ role: 'producer', part: 'producer' }), '');
	assert.equal(papelVisible({ role: 'actor', part: '' }), '');
	assert.equal(nombreGenero('Sci-Fi', ctx), 'Ciencia ficción');
	assert.equal(nombreGenero('Desconocido', ctx), 'Desconocido');
});
