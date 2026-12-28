import test from 'node:test';
import assert from 'node:assert/strict';
import { medirCapacidades } from '../js/reproductor/capacidades.js';

test('capacidades: con MediaSource falso solo entran los tipos aceptados', () => {
	const ms = {
		isTypeSupported(tipo) {
			return tipo.includes('avc1') || tipo.includes('mp4a.40.2');
		},
	};
	assert.deepEqual(medirCapacidades(ms, null), { video: ['h264'], audio: ['aac'] });
});

test('capacidades: sin MediaSource usa video.canPlayType === probably', () => {
	const aceptados = new Set(['video/mp4; codecs="hvc1.1.6.L120.90"', 'audio/mp4; codecs="ec-3"', 'audio/mpeg']);
	const video = {
		canPlayType(tipo) {
			if (aceptados.has(tipo)) return 'probably';
			if (tipo.includes('avc1')) return 'maybe';
			return '';
		},
	};
	assert.deepEqual(medirCapacidades(null, video), { video: ['hevc'], audio: ['mp3', 'eac3'] });
});
