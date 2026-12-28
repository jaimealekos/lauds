import test from 'node:test';
import assert from 'node:assert/strict';
import {
	analizarRuta,
	rutaPersona,
	rutaTitulo,
	rutaVer,
} from '../js/rutas.js';

test('rutas de vigilia: persona, título y reproductor', () => {
	assert.deepEqual(analizarRuta('/persona/nm0000001'), {
		nombre: 'persona',
		id: 'nm0000001',
		ver: 'todo',
		tipo: 'cine',
	});
	assert.deepEqual(analizarRuta('/persona/nm1', '?ver=mios&tipo=todo'), {
		nombre: 'persona',
		id: 'nm1',
		ver: 'mios',
		tipo: 'todo',
	});
	assert.deepEqual(analizarRuta('/titulo/tt0000001'), { nombre: 'titulo', id: 'tt0000001' });
	assert.deepEqual(analizarRuta('/ver/plex:item:1', '?v=2'), {
		nombre: 'ver',
		id: 'plex:item:1',
		version: '2',
	});
	assert.equal(analizarRuta('/biblioteca/x'), null);
	assert.equal(rutaPersona('nm1'), '/persona/nm1');
	assert.equal(rutaPersona('nm1', { ver: 'faltan', tipo: 'cine' }), '/persona/nm1?ver=faltan&tipo=cine');
	assert.equal(rutaTitulo('tt1'), '/titulo/tt1');
	assert.equal(rutaVer('plex:item:1'), '/ver/plex:item:1');
	assert.equal(rutaVer('plex:item:1', { version: '1' }), '/ver/plex:item:1?v=1');
});
