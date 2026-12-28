import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { analizarRuta, rutaVer } from '../js/rutas.js';
import { Progreso } from '../js/reproductor/progreso.js';
import { crearSubtitulos } from '../js/reproductor/subtitulos.js';
import { montarReproductor } from '../js/vistas/reproductor.js';
import { montarFicha } from '/biblioteca/js/vistas/ficha.js';
import { montarSerie } from '/biblioteca/js/vistas/serie.js';
import { crearHuecos } from '/js/huecos.js';
import { aportarAcciones, aportarSeccion as aportarReparto } from '../js/ficha.js';
import { aportarSeccion as aportarCompresion } from '/scriptorium/js/ficha.js';
import { ctxPrueba } from '../../../../core/web/pruebas/textos-prueba.js';

function contextoFicha(api = null) {
	const ctx = { ...ctxPrueba({ modulos: ['biblioteca', 'vigilia', 'scriptorium'] }), api };
	const huecos = crearHuecos(() => ctx);
	huecos.registrar('vigilia', {
		'ficha.acciones': aportarAcciones,
		'ficha.secciones': aportarReparto,
	});
	huecos.registrar('scriptorium', { 'ficha.secciones': aportarCompresion });
	ctx.huecos = huecos;
	return ctx;
}
import {
	NodoFalso,
	buscarEnArbol,
	crearDocumento,
} from '../../../../core/web/pruebas/ayuda-dom.js';

const tick = () => new Promise((resolve) => setTimeout(resolve, 0));
async function esperar() {
	for (let i = 0; i < 30; i++) await Promise.resolve();
}

function crearAlmacenLocal() {
	const datos = new Map();
	return {
		getItem(clave) { return datos.has(clave) ? datos.get(clave) : null; },
		setItem(clave, valor) { datos.set(clave, String(valor)); },
		removeItem(clave) { datos.delete(clave); },
	};
}

async function conDocumento(documento, fn) {
	const docAnt = globalThis.document;
	const winAnt = globalThis.window;
	const lsAnt = globalThis.localStorage;
	const oyentesVentana = new Map();
	const ventana = {
		addEventListener(tipo, fn) {
			if (!oyentesVentana.has(tipo)) oyentesVentana.set(tipo, []);
			oyentesVentana.get(tipo).push(fn);
		},
		removeEventListener(tipo, fn) {
			const lista = oyentesVentana.get(tipo);
			if (!lista) return;
			const indice = lista.indexOf(fn);
			if (indice >= 0) lista.splice(indice, 1);
		},
		dispatch(tipo, evento) {
			for (const fn of [...(oyentesVentana.get(tipo) || [])]) fn(evento);
		},
	};
	if (documento) documento.defaultView = ventana;
	globalThis.document = documento;
	globalThis.window = ventana;
	globalThis.localStorage = crearAlmacenLocal();
	try {
		return await fn();
	} finally {
		if (docAnt === undefined) delete globalThis.document;
		else globalThis.document = docAnt;
		if (winAnt === undefined) delete globalThis.window;
		else globalThis.window = winAnt;
		if (lsAnt === undefined) delete globalThis.localStorage;
		else globalThis.localStorage = lsAnt;
	}
}

function crearVideoFalso() {
	const video = new NodoFalso('video');
	video.paused = true;
	video.currentTime = 0;
	video.volume = 1;
	video.muted = false;
	video.error = null;
	video.playCount = 0;
	video.pauseCount = 0;
	video.loadCount = 0;
	video.textTracks = [];
	video.play = () => { video.paused = false; video.playCount++; };
	video.pause = () => { video.paused = true; video.pauseCount++; };
	video.load = () => { video.loadCount++; };
	video.canPlayType = () => '';
	video.addTextTrack = (tipo, idioma, codigo) => {
		const pista = {
			kind: tipo,
			language: idioma,
			id: codigo,
			mode: 'disabled',
			cues: [],
			addCue(cue) { this.cues.push(cue); },
			removeCue(cue) {
				const indice = this.cues.indexOf(cue);
				if (indice >= 0) this.cues.splice(indice, 1);
			},
		};
		video.textTracks.push(pista);
		return pista;
	};
	video.buffered = { length: 0, start() { return 0; }, end() { return 0; } };
	let srcActual = '';
	Object.defineProperty(video, 'src', {
		configurable: true,
		get() { return srcActual; },
		set(valor) {
			srcActual = valor === null || valor === undefined ? '' : String(valor);
			video.attributes.src = srcActual;
			video.srcAsignaciones++;
			video.paused = true;
		},
	});
	const removeAttributeBase = video.removeAttribute.bind(video);
	video.removeAttribute = (nombre) => {
		if (nombre === 'src') srcActual = '';
		removeAttributeBase(nombre);
	};
	return video;
}

function crearDocumentoConVideo() {
	const documento = crearDocumento();
	const videos = [];
	documento.createElement = (tag) => {
		if (String(tag).toLowerCase() === 'video') {
			const video = crearVideoFalso();
			videos.push(video);
			return video;
		}
		return new NodoFalso(tag);
	};
	documento.videos = videos;
	return documento;
}

function crearPromesaDiferida() {
	let resolver;
	let rechazar;
	const promesa = new Promise((res, rej) => { resolver = res; rechazar = rej; });
	return { promesa, resolver, rechazar };
}

function respuestaJson(cuerpo, status = 200) {
	return {
		ok: status < 400,
		status,
		text: async () => JSON.stringify(cuerpo),
	};
}

function respuestaTexto(texto) {
	return { ok: true, status: 200, text: async () => texto };
}

function crearFetchFalso(config) {
	const llamadas = [];
	const colaStart = Array.isArray(config.start) ? [...config.start] : null;
	const fetchFn = async (url, init = {}) => {
		const metodo = init.method || 'GET';
		const cuerpo = init.body ? JSON.parse(init.body) : null;
		const llamada = { url, metodo, cuerpo };
		llamadas.push(llamada);
		if (url.startsWith('/api/vigilia/play/item/')) {
			let cfg = typeof config.item === 'function' ? config.item(llamada) : config.item;
			if (cfg && typeof cfg.then === 'function') cfg = await cfg;
			if (cfg && cfg.__red) throw new TypeError('fetch failed');
			if (cfg && cfg.__error) return respuestaJson({ error: cfg.__error }, cfg.__status || 500);
			return respuestaJson(cfg);
		}
		if (url === '/api/vigilia/play/start') {
			let cfg;
			if (colaStart) cfg = colaStart.length > 1 ? colaStart.shift() : (colaStart[0] || null);
			else cfg = typeof config.start === 'function' ? config.start(llamada) : config.start;
			if (cfg && typeof cfg.then === 'function') cfg = await cfg;
			if (cfg && cfg.__red) throw new TypeError('fetch failed');
			if (cfg && cfg.__error) return respuestaJson({ error: cfg.__error }, cfg.__status || 500);
			return respuestaJson(cfg);
		}
		if (url.startsWith('/api/vigilia/play/progress/')) {
			return respuestaJson({ saved: false, watched: false });
		}
		if (url.startsWith('/api/vigilia/play/subtitle/')) {
			const texto = typeof config.subtitles === 'function' ? config.subtitles(llamada) : config.subtitles;
			return respuestaTexto(texto || '');
		}
		throw new Error(`URL no esperada: ${url}`);
	};
	fetchFn.llamadas = llamadas;
	return fetchFn;
}

function audio(id, extra = {}) {
	return { id, language: 'spa', codec: 'dca', channels: 6, default: false, ...extra };
}

function subtitulo(id, extra = {}) {
	return { id, language: 'spa', codec: 'srt', forced: false, default: false, kind: 'text', ...extra };
}

function itemBase(extra = {}) {
	return {
		id: 'plex:item:1441',
		title: 'Mientras dure la guerra',
		subtitle: '2019',
		duration_ms: 6432032,
		resume_ms: 0,
		watched: false,
		plex: 'ok',
		next: '',
		versions: [{
			id: 'plex:media:2516',
			label: '1080p · HEVC 10 bits · 15,7 Mb/s',
			container: 'mkv',
			parts: [{
				id: 'plex:part:74523',
				duration_ms: 6432032,
				audio: [audio('plex:stream:1', { default: true })],
				subtitles: [],
			}],
		}],
		...extra,
	};
}

function sesionRespuesta(extra = {}) {
	return {
		session: 's1',
		mode: 'direct',
		reason: 'MP4 compatible',
		url: '/api/vigilia/play/direct/s1',
		seek: 'native',
		subtitle_url: '',
		duration_ms: 6432032,
		...extra,
	};
}

function buscarPorClase(raiz, clase, tag) {
	return buscarEnArbol(raiz, (nodo) => (
		String(nodo.className || '').split(/\s+/).includes(clase)
		&& (!tag || nodo.tagName === tag)
	));
}

function botonPorTexto(raiz, texto) {
	return buscarEnArbol(raiz, (nodo) => nodo.tagName === 'BUTTON' && nodo.textContent.includes(texto));
}

function montarVista({ documento, fetchFn, item, ruta, almacen, navegar, crearHls }) {
	const contenedor = new NodoFalso('div');
	const vista = montarReproductor({
		contenedor,
		api: null,
		fetchFn,
		almacen: almacen || { elemento: () => null },
		ruta: ruta || { nombre: 'ver', id: (item && item.id) || 'plex:item:1441', version: '' },
		navegar: navegar || (() => {}),
		documento,
		crearHls,
		ctx: ctxPrueba({ modulos: ['vigilia'] }),
	});
	return { contenedor, vista, raiz: contenedor.children[0], video: documento.videos[0] };
}

// Criterio 1: rutas /ver/{id} con versión.
test('criterio 1: analizarRuta y rutaVer hacen ida y vuelta con ids con dos puntos y versión', () => {
	assert.deepEqual(
		analizarRuta('/ver/plex%3Aitem%3A1441', '?v=plex%3Amedia%3A2516'),
		{ nombre: 'ver', id: 'plex:item:1441', version: 'plex:media:2516' },
	);
	const conVersion = new URL(rutaVer('plex:item:1441', { version: 'plex:media:2516' }), 'http://x');
	assert.deepEqual(
		analizarRuta(conVersion.pathname, conVersion.search),
		{ nombre: 'ver', id: 'plex:item:1441', version: 'plex:media:2516' },
	);
	const sinVersion = new URL(rutaVer('plex:item:1441'), 'http://x');
	assert.equal(analizarRuta(sinVersion.pathname, sinVersion.search).version, '');
});

// Criterio 5: Progreso con reloj falso.
function crearRelojFalso() {
	let siguiente = 1;
	const pendientes = new Map();
	return {
		setTimeout(fn, ms) {
			const id = siguiente++;
			pendientes.set(id, { fn, ms });
			return { id, unref() { return this; } };
		},
		clearTimeout(timer) {
			if (timer && timer.id) pendientes.delete(timer.id);
		},
		disparar() {
			const entradas = [...pendientes.values()];
			pendientes.clear();
			for (const entrada of entradas) entrada.fn();
			return entradas.length;
		},
		pendientes: () => pendientes.size,
	};
}

test('criterio 5: Progreso envía playing y repite a los 10 s; paused para el intervalo', () => {
	const reloj = crearRelojFalso();
	const envios = [];
	const progreso = new Progreso({
		enviar: (cuerpo) => { envios.push(cuerpo); return Promise.resolve(); },
		intervaloMs: 10000,
		reloj,
	});
	progreso.reproduciendo(1200);
	assert.deepEqual(envios, [{ time_ms: 1200, state: 'playing' }]);
	assert.equal(reloj.pendientes(), 1);
	reloj.disparar();
	assert.deepEqual(envios[1], { time_ms: 1200, state: 'playing' });
	assert.equal(reloj.pendientes(), 1);
	progreso.pausado(5000);
	assert.deepEqual(envios[2], { time_ms: 5000, state: 'paused' });
	assert.equal(reloj.pendientes(), 0);
	progreso.destruir();
});

test('criterio 5: un enviar que rechaza no rompe el siguiente', async () => {
	let llamadas = 0;
	const progreso = new Progreso({
		enviar: () => { llamadas++; return Promise.reject(new Error('sin red')); },
		reloj: crearRelojFalso(),
	});
	progreso.reproduciendo(0);
	progreso.pausado(100);
	await Promise.resolve();
	await Promise.resolve();
	assert.equal(llamadas, 2);
	progreso.destruir();
});

// Criterio 6: directo.
test('criterio 6: vista directa asigna src, fija currentTime en loadedmetadata y pinta Directo con motivo', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase();
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ reason: 'El MP4 lo lee el navegador' }),
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		assert.equal(video.src, '/api/vigilia/play/direct/s1');
		const llamadaItem = fetchFn.llamadas.find((l) => l.url.startsWith('/api/vigilia/play/item/'));
		assert.ok(llamadaItem);
		const start = fetchFn.llamadas.find((l) => l.url === '/api/vigilia/play/start');
		assert.equal(start.cuerpo.item, item.id);
		assert.equal(start.cuerpo.version, 'plex:media:2516');
		assert.equal(start.cuerpo.part, 'plex:part:74523');
		assert.equal(start.cuerpo.audio, 'plex:stream:1');
		assert.equal(start.cuerpo.subtitle, '');
		video.dispatch('loadedmetadata', { target: video });
		assert.equal(video.currentTime, 0);
		const modo = buscarPorClase(raiz, 'rep-modo', 'BUTTON');
		assert.ok(modo);
		assert.equal(buscarPorClase(raiz, 'rep-modo-et').textContent, 'Directo');
		assert.equal(modo.title || '', '', 'el distintivo no enseña rótulo al pasar el ratón');
		assert.equal(buscarPorClase(raiz, 'rep-ayuda-modo'), null);
		vista.destruir();
	});
});

// Criterio 7: reanudar.
test('criterio 7: resume_ms muestra diálogo y «Desde el principio» pide start y empieza en 0', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ resume_ms: 3723000, duration_ms: 8045000 });
		item.versions[0].parts[0].duration_ms = 8045000;
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ url: '/api/vigilia/play/direct/s1' }),
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 0);
		const dialogo = buscarPorClase(raiz, 'rep-dialogo');
		assert.ok(dialogo);
		assert.match(dialogo.textContent, /1:02:03/);
		const seguir = botonPorTexto(dialogo, 'Seguir desde 1:02:03');
		assert.ok(seguir);
		const principio = botonPorTexto(dialogo, 'Desde el principio');
		assert.ok(principio);
		principio.click();
		await esperar();
		const starts = fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start');
		assert.equal(starts.length, 1);
		assert.equal(video.src, '/api/vigilia/play/direct/s1');
		video.dispatch('loadedmetadata', { target: video });
		assert.equal(video.currentTime, 0);
		vista.destruir();
	});
});

// Criterio 8: remux con subtítulos y reinicio.
test('criterio 8: remux usa start_ms, reinicia al saltar fuera de lo cargado y recoloca subtítulos', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		item.versions[0].parts[0].subtitles = [subtitulo('plex:stream:s', { forced: true })];
		const vtt = 'WEBVTT\n\n00:05.000 --> 00:07.000\nViejo\n\n00:30.000 --> 00:35.000\nNuevo\n';
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({
				session: 's2',
				mode: 'remux',
				url: '/api/vigilia/play/remux/s2',
				seek: 'restart',
				subtitle_url: '/api/vigilia/play/subtitle/s2',
				duration_ms: 600000,
			}),
			subtitles: vtt,
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		assert.equal(video.src, '/api/vigilia/play/remux/s2?start_ms=0');
		assert.equal(video.textTracks.length, 1);
		assert.equal(video.textTracks[0].cues.length, 2);
		assert.equal(video.textTracks[0].cues[0].startTime, 5);
		video.currentTime = 15;
		video.buffered = { length: 1, start: () => 0, end: () => 20 };
		raiz.dispatch('keydown', { key: 'ArrowRight', target: raiz, preventDefault() {} });
		await esperar();
		assert.equal(video.src, '/api/vigilia/play/remux/s2?start_ms=25000');
		assert.equal(video.textTracks[0].cues.length, 1);
		assert.equal(video.textTracks[0].cues[0].startTime, 5);
		assert.equal(video.textTracks[0].cues[0].endTime, 10);
		vista.destruir();
	});
});

// Criterio 9: transcode con hls falso.
test('criterio 9: transcode crea hls con startPosition, loadSource y attachMedia; destruir llama destroy', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ resume_ms: 120000, duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const opcionesHls = [];
		const hlsFalso = {
			// Como en hls.js: solo de lectura; asignarla lanza TypeError.
			get startPosition() { return opcionesHls[0].startPosition; },
			loadSource(url) { this.url = url; },
			attachMedia(medio) { this.medio = medio; },
			on(tipo, fn) { this.oyente = { tipo, fn }; },
			destroy() { this.destruido = true; },
		};
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({
				session: 's3',
				mode: 'transcode',
				url: '/api/vigilia/play/plex/s3/start.m3u8',
				seek: 'native',
				duration_ms: 600000,
			}),
		});
		const { vista, raiz, video } = montarVista({
			documento,
			fetchFn,
			item,
			crearHls: (config) => { opcionesHls.push(config); return hlsFalso; },
		});
		await esperar();
		const seguir = botonPorTexto(buscarPorClase(raiz, 'rep-dialogo'), 'Seguir desde 2:00');
		seguir.click();
		await esperar();
		assert.equal(opcionesHls.length, 1);
		assert.equal(opcionesHls[0].startPosition, 120);
		assert.equal(opcionesHls[0].maxBufferLength, 30);
		assert.equal(hlsFalso.url, '/api/vigilia/play/plex/s3/start.m3u8');
		assert.equal(hlsFalso.medio, video);
		vista.destruir();
		assert.equal(hlsFalso.destruido, true);
	});
});

// Criterio 10: cambiar audio con sesión nueva desde la posición.
test('criterio 10: cambiar audio manda stopped de la sesión vieja y start con la posición y el audio nuevo', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		item.versions[0].parts[0].audio = [
			audio('plex:stream:spa', { default: true }),
			audio('plex:stream:eng', { language: 'eng', codec: 'ac3', channels: 2 }),
		];
		const fetchFn = crearFetchFalso({
			item,
			start: [
				sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
				sesionRespuesta({ session: 's1b', url: '/api/vigilia/play/direct/s1b', duration_ms: 600000 }),
			],
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		video.dispatch('loadedmetadata', { target: video });
		video.currentTime = 12.5;
		const btnAudio = buscarPorClase(raiz, 'rep-audio', 'BUTTON');
		btnAudio.click();
		const menu = buscarPorClase(raiz, 'rep-menu');
		assert.ok(menu);
		const itemIngles = buscarEnArbol(menu, (n) => n.tagName === 'BUTTON' && n.textContent.includes('Inglés'));
		assert.ok(itemIngles);
		itemIngles.click();
		await esperar();
		const parada = fetchFn.llamadas.find((l) => l.url.includes('/api/vigilia/play/progress/s1'));
		assert.ok(parada);
		assert.equal(parada.cuerpo.state, 'stopped');
		assert.equal(parada.cuerpo.time_ms, 12500);
		const starts = fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start');
		assert.equal(starts.length, 2);
		assert.equal(starts[1].cuerpo.audio, 'plex:stream:eng');
		assert.equal(video.src, '/api/vigilia/play/direct/s1b');
		video.dispatch('loadedmetadata', { target: video });
		assert.equal(video.currentTime, 12.5);
		vista.destruir();
	});
});

// Criterio 11: errores de start y de vídeo con conversión forzada.
test('criterio 11: error 503 de start pinta el mensaje del núcleo y Reintentar repite start', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: [
				{ __error: 'Plex no responde y este vídeo necesita conversión', __status: 503 },
				sesionRespuesta({ duration_ms: 600000 }),
			],
		});
		const { vista, raiz } = montarVista({ documento, fetchFn, item });
		await esperar();
		const error = buscarPorClase(raiz, 'rep-error');
		assert.ok(error);
		assert.match(error.textContent, /Plex no responde y este vídeo necesita conversión/);
		const reintentar = botonPorTexto(error, 'Reintentar');
		assert.ok(reintentar);
		reintentar.click();
		await esperar();
		const starts = fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start');
		assert.equal(starts.length, 2);
		vista.destruir();
	});
});

test('criterio 11: video error en directo con Plex ok ofrece Probar con conversión con caps vacías', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ plex: 'ok', duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: [
				sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
				sesionRespuesta({ session: 's2', mode: 'direct', url: '/api/vigilia/play/direct/s2', duration_ms: 600000 }),
			],
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		video.dispatch('error', { target: video });
		const error = buscarPorClase(raiz, 'rep-error');
		assert.ok(error);
		assert.match(error.textContent, /El navegador no ha podido reproducir el vídeo/);
		const probar = botonPorTexto(error, 'Probar con conversión de Plex');
		assert.ok(probar);
		probar.click();
		await esperar();
		const starts = fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start');
		assert.equal(starts.length, 2);
		assert.deepEqual(starts[1].cuerpo.caps, { video: [], audio: [] });
		vista.destruir();
	});
});

// Criterio 12: fin de episodio y de película.
test('criterio 12: fin de episodio con next muestra tarjeta y Reproducir navega a /ver/<next>', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ id: 'plex:item:ep1', next: 'plex:item:ep2', duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const navegaciones = [];
		const almacen = {
			elemento: (id) => (id === 'plex:item:ep2' ? { id, title: 'Capítulo siguiente', parent: '', index: 2 } : null),
		};
		const fetchFn = crearFetchFalso({ item, start: sesionRespuesta({ duration_ms: 600000 }) });
		const { vista, raiz, video } = montarVista({
			documento, fetchFn, item, almacen, navegar: (url) => navegaciones.push(url),
		});
		await esperar();
		video.currentTime = 600;
		video.dispatch('ended', { target: video });
		const tarjeta = buscarPorClase(raiz, 'rep-siguiente');
		assert.ok(tarjeta);
		assert.match(tarjeta.textContent, /Capítulo siguiente/);
		const reproducir = botonPorTexto(tarjeta, 'Reproducir');
		reproducir.click();
		assert.deepEqual(navegaciones, ['/ver/plex:item:ep2']);
		const parada = fetchFn.llamadas.find((l) => l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo.state === 'stopped');
		assert.ok(parada);
		assert.equal(parada.cuerpo.time_ms, 600000);
		vista.destruir();
	});
});

test('criterio 12: fin de película sin next navega a la ficha', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ next: '', duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const navegaciones = [];
		const fetchFn = crearFetchFalso({ item, start: sesionRespuesta({ duration_ms: 600000 }) });
		const { vista, video } = montarVista({
			documento, fetchFn, item, navegar: (url) => navegaciones.push(url),
		});
		await esperar();
		video.currentTime = 600;
		video.dispatch('ended', { target: video });
		assert.deepEqual(navegaciones, ['/elemento/plex:item:1441']);
		vista.destruir();
	});
});

// Criterio 13: teclado.
test('criterio 13: espacio, flecha, f, c y m actúan sobre el reproductor', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		item.versions[0].parts[0].subtitles = [subtitulo('plex:stream:sub1')];
		const fetchFn = crearFetchFalso({
			item,
			start: [
				sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
				sesionRespuesta({
					session: 's2', url: '/api/vigilia/play/direct/s2', duration_ms: 600000,
					subtitle_url: '/api/vigilia/play/subtitle/s2',
				}),
			],
			subtitles: 'WEBVTT\n\n00:01.000 --> 00:03.000\nHola\n',
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		const key = (k) => raiz.dispatch('keydown', { key: k, target: raiz, preventDefault() {} });
		const playsAntes = video.playCount;
		key(' ');
		assert.equal(video.paused, true);
		key(' ');
		assert.ok(video.playCount > playsAntes);
		video.currentTime = 0;
		key('ArrowRight');
		assert.equal(video.currentTime, 10);
		let pantalla = 0;
		raiz.requestFullscreen = () => {
			pantalla++;
			documento.fullscreenElement = raiz;
		};
		key('f');
		assert.equal(pantalla, 1);
		key('c');
		await esperar();
		const starts = fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start');
		assert.equal(starts.length, 2);
		assert.equal(starts[1].cuerpo.subtitle, 'plex:stream:sub1');
		assert.ok(video.textTracks.length >= 1);
		const pista = video.textTracks[video.textTracks.length - 1];
		assert.equal(pista.mode, 'showing');
		key('c');
		assert.equal(pista.mode, 'hidden');
		const estabaSilenciado = video.muted;
		key('m');
		assert.equal(video.muted, !estabaSilenciado);
		vista.destruir();
	});
});

// Criterio 14: botones en ficha y serie.
test('criterio 14: ficha con dos versiones abre menú con dos etiquetas y navega con la versión', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = {
			id: 'plex:item:1', kind: 'movie', title: 'Película', year: 2011, dur: 600000,
			size: 1000, height: 2160, vcodec: 'hevc', img: '', color: '', parent: '',
			index: null, added: 0, nchild: 0, nleaf: 0, lib: 'plex:library:1',
		};
		const detalle = {
			id: fila.id, summary: '', tagline: '', genres: [], people: [], rating: null,
			content_rating: '', studio: '', release: '',
			media: [
				[3840, 2160, 'hevc', 'mkv', 15700, ['spa'], [], 1000, '/a.mkv', 1],
				[1920, 1080, 'hevc', 'mkv', 8000, ['spa'], [], 500, '/b.mkv', 1],
			],
		};
		const almacen = {
			estado: { red: 'conectado', version: 'v1', error: '' },
			bibliotecas: () => [{ id: 'plex:library:1', nombre: 'Películas', tipo: 'movie' }],
			elemento: (id) => (id === fila.id ? fila : null),
			ficha: (id) => (id === fila.id ? detalle : null),
			hijos: () => [],
			miniatura: () => '',
			alCambiar: () => () => {},
			alEstado: () => () => {},
			cargarFicha: async () => detalle,
		};
		const navegaciones = [];
		const vistaEl = new NodoFalso('div');
		vistaEl.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
		const contenido = new NodoFalso('div');
		const montada = montarFicha({
			almacen,
			ruta: { nombre: 'elemento', id: fila.id },
			vistaEl,
			contenidoEl: contenido,
			armazon: null,
			navegar: (url) => navegaciones.push(url),
			api: null,
			dpr: 1,
			ctx: contextoFicha(null),
		});
		await esperar();
		const boton = buscarPorClase(contenido, 'ficha-play', 'BUTTON');
		assert.ok(boton);
		assert.match(boton.textContent, /Reproducir/);
		boton.click();
		const menu = buscarPorClase(contenido, 'menu-versiones');
		assert.ok(menu);
		const items = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'BUTTON' && String(nodo.className).includes('menu-item')) items.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(menu);
		assert.equal(items.length, 2);
		assert.match(items[0].textContent, /HEVC/);
		assert.match(items[0].textContent, /15,7 Mb\/s/);
		assert.match(items[1].textContent, /1080p/);
		assert.match(items[1].textContent, /8,0 Mb\/s/);
		items[1].click();
		assert.equal(navegaciones[0], rutaVer(fila.id, { version: '1' }));
		montada.desmontar();
	});
});

test('criterio 14: ficha sin versión con vídeo no tiene botón Reproducir', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, () => {
		const fila = {
			id: 'plex:item:2', kind: 'movie', title: 'Sin vídeo', year: 2000, dur: 60000,
			size: 0, height: null, vcodec: '', img: '', color: '', parent: '',
			index: null, added: 0, nchild: 0, nleaf: 0, lib: 'plex:library:1',
		};
		const detalle = {
			id: fila.id, summary: '', tagline: '', genres: [], people: [], rating: null,
			content_rating: '', studio: '', release: '', media: [],
		};
		const almacen = {
			estado: { red: 'conectado', version: 'v1', error: '' },
			bibliotecas: () => [{ id: 'plex:library:1', nombre: 'Películas', tipo: 'movie' }],
			elemento: (id) => (id === fila.id ? fila : null),
			ficha: (id) => (id === fila.id ? detalle : null),
			hijos: () => [],
			miniatura: () => '',
			alCambiar: () => () => {},
			alEstado: () => () => {},
			cargarFicha: async () => detalle,
		};
		const vistaEl = new NodoFalso('div');
		vistaEl.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
		const contenido = new NodoFalso('div');
		const montada = montarFicha({
			almacen,
			ruta: { nombre: 'elemento', id: fila.id },
			vistaEl,
			contenidoEl: contenido,
			armazon: null,
			navegar: () => {},
			api: null,
			dpr: 1,
			ctx: contextoFicha(null),
		});
		assert.equal(buscarPorClase(contenido, 'ficha-play'), null);
		montada.desmontar();
	});
});

test('criterio 14: fila de episodio con botón de play navega a /ver/<episodio>', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, () => {
		const season = {
			id: 'plex:season:1', kind: 'season', title: 'Temporada 1', year: 1999, dur: null,
			size: 0, height: null, vcodec: '', img: '', color: '', parent: 'plex:show:1',
			index: 1, added: 0, nchild: 1, nleaf: 1, lib: 'plex:library:2',
		};
		const episodio = {
			id: 'plex:episode:7', kind: 'episode', title: 'Episodio 5', year: 1999, dur: 600000,
			size: 1000, height: 1080, vcodec: 'h264', img: '', color: '', parent: season.id,
			index: 5, added: 0, nchild: 0, nleaf: 0, lib: 'plex:library:2',
		};
		const detalle = {
			id: episodio.id, summary: 'Sinopsis', genres: [], people: [], media: [
				[1920, 1080, 'h264', 'mkv', 8000, ['spa'], [], 1000, '/ep.mkv', 1],
			],
		};
		const almacen = {
			estado: { red: 'conectado', version: 'v1', error: '' },
			bibliotecas: () => [{ id: 'plex:library:2', nombre: 'Series', tipo: 'show' }],
			elemento: (id) => (id === season.id ? season : (id === episodio.id ? episodio : null)),
			ficha: (id) => (id === episodio.id ? detalle : null),
			hijos: (id) => (id === season.id ? [episodio] : []),
			miniatura: () => '',
			alCambiar: () => () => {},
			alEstado: () => () => {},
			cargarFicha: async () => detalle,
			cargarHijos: async () => [episodio],
		};
		const navegaciones = [];
		const vistaEl = new NodoFalso('div');
		vistaEl.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
		const contenido = new NodoFalso('div');
		const montada = montarSerie({
			almacen,
			ruta: { nombre: 'elemento', id: season.id },
			vistaEl,
			contenidoEl: contenido,
			armazon: null,
			navegar: (url) => navegaciones.push(url),
			dpr: 1,
			ctx: ctxPrueba({ modulos: ['biblioteca'] }),
		});
		const play = buscarPorClase(contenido, 'ep-play', 'BUTTON');
		assert.ok(play);
		assert.equal(play.hidden, false);
		play.click();
		assert.deepEqual(navegaciones, ['/ver/plex:episode:7']);
		montada.desmontar();
	});
});

// Criterio 15: destruir.
test('criterio 15: destruir manda stopped, quita src y no deja temporizadores', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const setTimeoutReal = globalThis.setTimeout;
		const clearTimeoutReal = globalThis.clearTimeout;
		const pendientes = new Map();
		let siguiente = 1;
		globalThis.setTimeout = (fn, ms) => {
			const id = siguiente++;
			pendientes.set(id, { fn, ms });
			return { id, unref() { return this; } };
		};
		globalThis.clearTimeout = (timer) => {
			if (timer && timer.id) pendientes.delete(timer.id);
		};
		try {
			const item = itemBase({ duration_ms: 600000 });
			item.versions[0].parts[0].duration_ms = 600000;
			const fetchFn = crearFetchFalso({ item, start: sesionRespuesta({ duration_ms: 600000 }) });
			const { vista, contenedor, video } = montarVista({ documento, fetchFn, item });
			await esperar();
			video.dispatch('playing', { target: video });
			await esperar();
			assert.ok(pendientes.size > 0);
			vista.destruir();
			assert.equal(pendientes.size, 0);
			const parada = fetchFn.llamadas.find((l) => (
				l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo && l.cuerpo.state === 'stopped'
			));
			assert.ok(parada);
			assert.equal(video.src, '');
			assert.ok(video.loadCount >= 1);
			assert.equal(contenedor.children.length, 0);
		} finally {
			globalThis.setTimeout = setTimeoutReal;
			globalThis.clearTimeout = clearTimeoutReal;
		}
	});
});


// Correcciones del reproductor.
test('reproductor: saltar en remux reproduce otra vez si estaba reproduciendo', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({
				session: 'sr',
				mode: 'remux',
				url: '/api/vigilia/play/remux/sr',
				seek: 'restart',
				duration_ms: 600000,
			}),
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		assert.equal(video.paused, false);
		video.currentTime = 15;
		video.buffered = { length: 1, start: () => 0, end: () => 20 };
		const playsAntes = video.playCount;
		raiz.dispatch('keydown', { key: 'ArrowRight', target: raiz, preventDefault() {} });
		assert.equal(video.src, '/api/vigilia/play/remux/sr?start_ms=25000');
		assert.equal(video.paused, false);
		assert.equal(video.playCount, playsAntes + 1);
		vista.destruir();
	});
});

test('reproductor: con tarjeta de error solo responde Esc y reproducir no arranca el vídeo', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const navegaciones = [];
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
		});
		const { vista, raiz, video } = montarVista({
			documento, fetchFn, item, navegar: (url) => navegaciones.push(url),
		});
		await esperar();
		assert.equal(video.paused, false);
		video.dispatch('error', { target: video });
		const error = buscarPorClase(raiz, 'rep-error');
		assert.ok(error);
		assert.equal(video.paused, true);
		const plays = video.playCount;
		const tiempo = video.currentTime;
		const key = (k) => raiz.dispatch('keydown', { key: k, target: raiz, preventDefault() {} });
		key(' ');
		key('ArrowRight');
		key('m');
		buscarPorClase(raiz, 'rep-grande').click();
		assert.equal(video.paused, true);
		assert.equal(video.playCount, plays);
		assert.equal(video.currentTime, tiempo);
		assert.deepEqual(navegaciones, []);
		key('Escape');
		assert.deepEqual(navegaciones, ['/elemento/plex:item:1441']);
		vista.destruir();
	});
});

test('reproductor: arrastrar la línea mueve pulgar y hora y solo salta al soltar', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		const lineaEl = buscarPorClase(raiz, 'rep-linea');
		const ayuda = buscarPorClase(raiz, 'rep-ayuda-hora');
		const pulgar = buscarPorClase(raiz, 'rep-pulgar');
		lineaEl.getBoundingClientRect = () => ({ left: 100, width: 1000 });
		const capturas = [];
		const solturas = [];
		lineaEl.setPointerCapture = (id) => capturas.push(id);
		lineaEl.releasePointerCapture = (id) => solturas.push(id);
		lineaEl.dispatch('pointermove', {
			clientX: 350, pointerId: 1, target: lineaEl, preventDefault() {},
		});
		assert.equal(ayuda.hidden, false);
		assert.equal(ayuda.textContent, '2:30');
		video.currentTime = 10;
		lineaEl.dispatch('pointerdown', {
			clientX: 350, pointerId: 7, target: lineaEl, preventDefault() {},
		});
		assert.deepEqual(capturas, [7]);
		assert.equal(lineaEl.classList.contains('arrastrando'), true);
		assert.equal(video.currentTime, 10);
		assert.equal(ayuda.hidden, false);
		assert.equal(ayuda.textContent, '2:30');
		assert.equal(Number.parseFloat(pulgar.style.left), 25);
		lineaEl.dispatch('pointermove', {
			clientX: 600, pointerId: 7, target: lineaEl, preventDefault() {},
		});
		assert.equal(video.currentTime, 10);
		assert.equal(ayuda.textContent, '5:00');
		assert.equal(Number.parseFloat(pulgar.style.left), 50);
		lineaEl.dispatch('pointerup', {
			clientX: 600, pointerId: 7, target: lineaEl, preventDefault() {},
		});
		assert.deepEqual(solturas, [7]);
		assert.equal(lineaEl.classList.contains('arrastrando'), false);
		assert.equal(video.currentTime, 300);
		vista.destruir();
	});
});

test('reproductor: la respuesta de start que llega tras destruir manda stopped de esa sesión', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const diferida = crearPromesaDiferida();
		const fetchFn = crearFetchFalso({ item, start: () => diferida.promesa });
		const { vista } = montarVista({ documento, fetchFn, item });
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 1);
		vista.destruir();
		diferida.resolver(sesionRespuesta({ session: 'sTarde', duration_ms: 600000 }));
		await esperar();
		const parada = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/sTarde') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.ok(parada);
	});
});

test('reproductor: la respuesta de start con generación vieja manda stopped antes de descartarla', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		item.versions[0].parts[0].audio = [
			audio('plex:stream:spa', { default: true }),
			audio('plex:stream:eng', { language: 'eng', codec: 'ac3', channels: 2 }),
		];
		const primera = crearPromesaDiferida();
		let llamadasStart = 0;
		const fetchFn = crearFetchFalso({
			item,
			start: () => {
				llamadasStart++;
				if (llamadasStart === 1) return primera.promesa;
				return sesionRespuesta({ session: 's2', url: '/api/vigilia/play/direct/s2', duration_ms: 600000 });
			},
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		buscarPorClase(raiz, 'rep-audio', 'BUTTON').click();
		const menu = buscarPorClase(raiz, 'rep-menu');
		const ing = buscarEnArbol(menu, (n) => n.tagName === 'BUTTON' && n.textContent.includes('Inglés'));
		ing.click();
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 2);
		assert.equal(video.src, '/api/vigilia/play/direct/s2');
		primera.resolver(sesionRespuesta({ session: 'sVieja', url: '/api/vigilia/play/direct/vieja', duration_ms: 600000 }));
		await esperar();
		const parada = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/sVieja') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.ok(parada);
		assert.equal(video.src, '/api/vigilia/play/direct/s2');
		vista.destruir();
	});
});

test('reproductor: ended antes de la duración muestra corte y Reintentar reanuda desde la posición', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000, next: 'plex:item:ep2' });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: [
				sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
				sesionRespuesta({ session: 's2', url: '/api/vigilia/play/direct/s2', duration_ms: 600000 }),
			],
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		video.currentTime = 100;
		video.dispatch('ended', { target: video });
		const error = buscarPorClase(raiz, 'rep-error');
		assert.ok(error);
		assert.match(error.textContent, /Se ha cortado la reproducción/);
		assert.equal(buscarPorClase(raiz, 'rep-siguiente'), null);
		const paradaDuracion = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/s1')
			&& l.cuerpo && l.cuerpo.state === 'stopped' && l.cuerpo.time_ms === 600000
		));
		assert.equal(paradaDuracion, undefined);
		const parada = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.ok(parada);
		assert.equal(parada.cuerpo.time_ms, 100000);
		const reintentar = botonPorTexto(error, 'Reintentar');
		assert.ok(reintentar);
		reintentar.click();
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 2);
		video.dispatch('loadedmetadata', { target: video });
		assert.equal(video.currentTime, 100);
		vista.destruir();
	});
});

test('reproductor: cambiar audio para la sesión vieja al llegar la nueva e ignora errores mientras espera', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		item.versions[0].parts[0].audio = [
			audio('plex:stream:spa', { default: true }),
			audio('plex:stream:eng', { language: 'eng', codec: 'ac3', channels: 2 }),
		];
		const segunda = crearPromesaDiferida();
		let llamadasStart = 0;
		const fetchFn = crearFetchFalso({
			item,
			start: () => {
				llamadasStart++;
				if (llamadasStart === 1) {
					return sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 });
				}
				return segunda.promesa;
			},
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		video.dispatch('loadedmetadata', { target: video });
		video.currentTime = 50;
		buscarPorClase(raiz, 'rep-audio', 'BUTTON').click();
		const menu = buscarPorClase(raiz, 'rep-menu');
		const ing = buscarEnArbol(menu, (n) => n.tagName === 'BUTTON' && n.textContent.includes('Inglés'));
		ing.click();
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 2);
		const paradaAntes = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.equal(paradaAntes, undefined);
		assert.equal(video.src, '/api/vigilia/play/direct/s1');
		video.dispatch('error', { target: video });
		await esperar();
		assert.equal(buscarPorClase(raiz, 'rep-error'), null);
		segunda.resolver(sesionRespuesta({ session: 's2', url: '/api/vigilia/play/direct/s2', duration_ms: 600000 }));
		await esperar();
		const parada = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.ok(parada);
		assert.equal(parada.cuerpo.time_ms, 50000);
		assert.equal(video.src, '/api/vigilia/play/direct/s2');
		vista.destruir();
	});
});

test('reproductor: si falla la creación de hls la tarjeta muestra el mensaje real', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const onRechazo = () => {};
		process.on('unhandledRejection', onRechazo);
		try {
			const fetchFn = crearFetchFalso({
				item,
				start: sesionRespuesta({
					session: 'st',
					mode: 'transcode',
					url: '/api/vigilia/play/plex/st/start.m3u8',
					seek: 'native',
					duration_ms: 600000,
				}),
			});
			const { vista, raiz } = montarVista({
				documento,
				fetchFn,
				item,
				crearHls: () => { throw new Error('No se pudo cargar hls.js: módulo ausente'); },
			});
			await esperar();
			await tick();
			const error = buscarPorClase(raiz, 'rep-error');
			assert.ok(error);
			assert.match(error.textContent, /No se pudo cargar hls\.js: módulo ausente/);
			vista.destruir();
		} finally {
			process.removeListener('unhandledRejection', onRechazo);
		}
	});
});

test('criterio 14: la ficha usa el índice entre las versiones con vídeo e ignora ids inexistentes', async () => {
	const documento = crearDocumento();
	await conDocumento(documento, async () => {
		const fila = {
			id: 'plex:item:1', kind: 'movie', title: 'Película', year: 2011, dur: 600000,
			size: 1000, height: 2160, vcodec: 'hevc', img: '', color: '', parent: '',
			index: null, added: 0, nchild: 0, nleaf: 0, lib: 'plex:library:1',
		};
		const detalle = {
			id: fila.id, summary: '', tagline: '', genres: [], people: [], rating: null,
			content_rating: '', studio: '', release: '',
			media: [
				{ width: 0, height: 0, vcodec: '', container: '', bitrate_kbps: 0, size: 0, path: '' },
				{ id: 'plex:media:primera', width: 1920, height: 1080, vcodec: 'hevc', container: 'mkv', bitrate_kbps: 8000, size: 1000, path: '/a.mkv' },
				{ version_id: 'no-existe', media_id: 'tampoco', width: 1280, height: 720, vcodec: 'h264', container: 'mkv', bitrate_kbps: 4000, size: 500, path: '/b.mkv' },
			],
		};
		const almacen = {
			estado: { red: 'conectado', version: 'v1', error: '' },
			bibliotecas: () => [{ id: 'plex:library:1', nombre: 'Películas', tipo: 'movie' }],
			elemento: (id) => (id === fila.id ? fila : null),
			ficha: (id) => (id === fila.id ? detalle : null),
			hijos: () => [],
			miniatura: () => '',
			alCambiar: () => () => {},
			alEstado: () => () => {},
			cargarFicha: async () => detalle,
		};
		const navegaciones = [];
		const vistaEl = new NodoFalso('div');
		vistaEl.definirMedidas({ clientWidth: 1193, clientHeight: 800, scrollHeight: 3000 });
		const contenido = new NodoFalso('div');
		const montada = montarFicha({
			almacen,
			ruta: { nombre: 'elemento', id: fila.id },
			vistaEl,
			contenidoEl: contenido,
			armazon: null,
			navegar: (url) => navegaciones.push(url),
			api: null,
			dpr: 1,
			ctx: contextoFicha(null),
		});
		await esperar();
		buscarPorClase(contenido, 'ficha-play', 'BUTTON').click();
		const menu = buscarPorClase(contenido, 'menu-versiones');
		const items = [];
		(function recorrer(nodo) {
			if (nodo.tagName === 'BUTTON' && String(nodo.className).includes('menu-item')) items.push(nodo);
			for (const hijo of nodo.children) recorrer(hijo);
		})(menu);
		assert.equal(items.length, 2);
		items[1].click();
		assert.equal(navegaciones[0], rutaVer(fila.id, { version: '1' }));
		montada.desmontar();
	});
});

test('reproductor: acepta ?v= por índice de versión', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const segunda = JSON.parse(JSON.stringify(item.versions[0]));
		segunda.id = 'plex:media:segunda';
		segunda.parts[0].id = 'plex:part:segunda';
		item.versions.push(segunda);
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
		});
		const { vista } = montarVista({
			documento, fetchFn, item, ruta: { nombre: 'ver', id: item.id, version: '1' },
		});
		await esperar();
		const start = fetchFn.llamadas.find((l) => l.url === '/api/vigilia/play/start');
		assert.equal(start.cuerpo.version, 'plex:media:segunda');
		vista.destruir();
	});
});

test('reproductor: montarReproductor está partido en piezas y sin catch de dobles', async () => {
	const base = new URL('../js/', import.meta.url);
	const piezas = [
		['reproductor/controles.js', 'crearControles'],
		['reproductor/menus.js', 'crearMenus'],
		['reproductor/subtitulos.js', 'crearSubtitulos'],
		['reproductor/sesion.js', 'crearSesion'],
	];
	let codigo = '';
	for (const [ruta, funcion] of piezas) {
		const texto = await readFile(new URL(ruta, base), 'utf8');
		assert.match(texto, new RegExp(`export function ${funcion}\\(`));
		codigo += texto;
	}
	const vista = await readFile(new URL('vistas/reproductor.js', base), 'utf8');
	for (const modulo of ['controles', 'menus', 'subtitulos', 'sesion']) {
		assert.match(vista, new RegExp(`from '\\.\\./reproductor/${modulo}\\.js'`));
	}
	assert.doesNotMatch(vista + codigo, /vídeo falso|sin pista real|foco no disponible/);
});


test('subtitulos: vacía cues que no son Array y reutiliza la pista entre cargas', async () => {
	class ListaCues {
		constructor() { this._items = []; }
		get length() { return this._items.length; }
		[Symbol.iterator]() { return this._items[Symbol.iterator](); }
	}
	const pista = {
		kind: 'subtitles',
		mode: 'disabled',
		cues: new ListaCues(),
		addCue(cue) { this.cues._items.push(cue); },
		removeCue(cue) {
			const indice = this.cues._items.indexOf(cue);
			if (indice >= 0) this.cues._items.splice(indice, 1);
		},
	};
	let creadas = 0;
	const ctx = {
		documento: {},
		estado: {
			destruido: false,
			generacion: 1,
			cuesSubtitulo: [],
			pistaSubtitulo: null,
			subtituloCargadoId: '',
			cargandoSubtitulos: false,
			menuAbierto: null,
		},
		video: {
			addTextTrack() {
				creadas++;
				return pista;
			},
		},
		linea: { base: () => 0 },
		fetchFn: async () => 'WEBVTT\n\n00:05.000 --> 00:07.000\nUno\n\n00:30.000 --> 00:35.000\nDos\n',
	};
	const subtitulos = crearSubtitulos(ctx);
	await subtitulos.cargarSubtitulos('/s', { id: 'a', language: 'spa' }, 1);
	assert.equal(pista.mode, 'showing');
	assert.equal(pista.cues.length, 2);
	subtitulos.ponerCuesSubtitulo();
	assert.equal(pista.cues.length, 2);
	ctx.estado.linea = { base: () => 25000 };
	subtitulos.ponerCuesSubtitulo();
	assert.equal(pista.cues.length, 1);
	assert.equal(pista.cues._items[0].startTime, 5);
	subtitulos.limpiarPistaSubtitulo();
	await subtitulos.cargarSubtitulos('/s', { id: 'a', language: 'spa' }, 1);
	assert.equal(creadas, 1);
});

test('reproductor: canplay tras un salto en remux en pausa quita la carga y enseña play', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({
				session: 'sr',
				mode: 'remux',
				url: '/api/vigilia/play/remux/sr',
				seek: 'restart',
				duration_ms: 600000,
			}),
		});
		const { vista, raiz, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		raiz.dispatch('keydown', { key: ' ', target: raiz, preventDefault() {} });
		video.currentTime = 15;
		video.buffered = { length: 1, start: () => 0, end: () => 20 };
		raiz.dispatch('keydown', { key: 'ArrowRight', target: raiz, preventDefault() {} });
		const carga = buscarPorClase(raiz, 'rep-carga');
		const grande = buscarPorClase(raiz, 'rep-grande');
		assert.equal(carga.hidden, false);
		assert.equal(grande.hidden, true);
		video.dispatch('canplay', { target: video });
		assert.equal(carga.hidden, true);
		assert.equal(grande.hidden, false);
		vista.destruir();
	});
});

test('reproductor: pagehide en bfcache no detiene la sesión', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: sesionRespuesta({ session: 's1', duration_ms: 600000 }),
		});
		const { vista } = montarVista({ documento, fetchFn, item });
		await esperar();
		documento.defaultView.dispatch('pagehide', { type: 'pagehide', persisted: true });
		vista.destruir();
		const parada = fetchFn.llamadas.find((l) => (
			l.url.includes('/api/vigilia/play/progress/s1') && l.cuerpo && l.cuerpo.state === 'stopped'
		));
		assert.ok(parada);
	});
});

test('reproductor: pageshow desde bfcache relanza la sesión si estaba detenida', async () => {
	const documento = crearDocumentoConVideo();
	await conDocumento(documento, async () => {
		const item = itemBase({ duration_ms: 600000 });
		item.versions[0].parts[0].duration_ms = 600000;
		const fetchFn = crearFetchFalso({
			item,
			start: [
				sesionRespuesta({ session: 's1', url: '/api/vigilia/play/direct/s1', duration_ms: 600000 }),
				sesionRespuesta({ session: 's2', url: '/api/vigilia/play/direct/s2', duration_ms: 600000 }),
			],
		});
		const { vista, video } = montarVista({ documento, fetchFn, item });
		await esperar();
		documento.defaultView.dispatch('beforeunload', { type: 'beforeunload' });
		documento.defaultView.dispatch('pageshow', { type: 'pageshow', persisted: true });
		await esperar();
		assert.equal(fetchFn.llamadas.filter((l) => l.url === '/api/vigilia/play/start').length, 2);
		assert.equal(video.src, '/api/vigilia/play/direct/s2');
		vista.destruir();
	});
});
