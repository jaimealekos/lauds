// Carga y puesta en pantalla de subtítulos VTT del reproductor.
import { notificar } from '/js/vistas/comun.js';
import { analizarVtt } from './vtt.js';

export function crearSubtitulos(ctx) {
	const { documento } = ctx;
	const t = typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);
	const estado = ctx.estado;
	let pistaReutilizable = null;

	function vaciarCues(track) {
		if (!track || !track.cues) return;
		if (typeof track.removeCue === 'function') {
			for (const cue of Array.from(track.cues)) track.removeCue(cue);
		}
		if (Array.isArray(track.cues)) track.cues.length = 0;
	}

	function limpiarPistaSubtitulo() {
		estado.cuesSubtitulo = [];
		estado.subtituloCargadoId = '';
		if (estado.pistaSubtitulo) {
			estado.pistaSubtitulo.mode = 'hidden';
			vaciarCues(estado.pistaSubtitulo);
			estado.pistaSubtitulo = null;
		}
	}

	function ponerCuesSubtitulo() {
		const track = estado.pistaSubtitulo;
		if (!track) return;
		vaciarCues(track);
		const baseSeg = estado.linea ? estado.linea.base() / 1000 : 0;
		for (const cue of estado.cuesSubtitulo) {
			const inicio = cue.inicio - baseSeg;
			const fin = cue.fin - baseSeg;
			if (fin <= 0) continue;
			const VCue = globalThis.VTTCue;
			const objeto = typeof VCue === 'function'
				? new VCue(inicio, fin, cue.texto)
				: { startTime: inicio, endTime: fin, text: cue.texto };
			if (typeof track.addCue === 'function') {
				track.addCue(objeto);
			} else if (Array.isArray(track.cues)) {
				track.cues.push(objeto);
			}
		}
	}

	async function traerTexto(url) {
		let traer = null;
		if (typeof ctx.fetchFn === 'function') traer = ctx.fetchFn;
		else if (ctx.api && typeof ctx.api.fetch === 'function') traer = ctx.api.fetch.bind(ctx.api);
		else if (typeof globalThis.fetch === 'function') traer = globalThis.fetch.bind(globalThis);
		if (!traer) {
			if (ctx.api && typeof ctx.api.peticion === 'function') {
				const respuesta = await ctx.api.peticion(url);
				if (typeof respuesta === 'string') return respuesta;
				if (respuesta && typeof respuesta.body === 'string') return respuesta.body;
				throw new Error('La respuesta de subtítulos no tiene texto');
			}
			throw new Error('El navegador no permite bajar los subtítulos');
		}
		const respuesta = await traer(url);
		if (typeof respuesta === 'string') return respuesta;
		if (respuesta && typeof respuesta.ok === 'boolean' && !respuesta.ok) {
			throw new Error(`No se pudieron bajar los subtítulos (${respuesta.status || 'error'})`);
		}
		if (respuesta && typeof respuesta.text === 'function') return await respuesta.text();
		if (respuesta && typeof respuesta.body === 'string') return respuesta.body;
		throw new Error('La respuesta de subtítulos no tiene texto');
	}

	async function cargarSubtitulos(url, subtitulo, gen) {
		estado.cargandoSubtitulos = true;
		if (estado.menuAbierto && estado.menuAbierto.tipo === 'subtitulos') ctx.refrescarMenuAbierto();
		try {
			const texto = await traerTexto(url);
			if (estado.destruido || gen !== estado.generacion) return;
			estado.cuesSubtitulo = analizarVtt(texto);
			estado.subtituloCargadoId = subtitulo && subtitulo.id ? subtitulo.id : '';
			let track = estado.pistaSubtitulo;
			if (!track) {
				if (!pistaReutilizable) {
					const idioma = (subtitulo && subtitulo.language) || '';
					const codigo = (subtitulo && subtitulo.id) || '';
					pistaReutilizable = ctx.video.addTextTrack('subtitles', idioma, codigo);
				}
				track = pistaReutilizable;
				estado.pistaSubtitulo = track;
			}
			track.mode = 'showing';
			ponerCuesSubtitulo();
		} catch (error) {
			if (estado.destruido || gen !== estado.generacion) return;
			console.error('No se pudieron cargar los subtítulos:', error);
			notificar(documento, {}, t('vigilia.reproductor.no_cargar_subtitulos'));
			limpiarPistaSubtitulo();
		} finally {
			if (gen === estado.generacion) {
				estado.cargandoSubtitulos = false;
				if (!estado.destruido && estado.menuAbierto && estado.menuAbierto.tipo === 'subtitulos') {
					ctx.refrescarMenuAbierto();
				}
			}
		}
	}

	return {
		limpiarPistaSubtitulo,
		ponerCuesSubtitulo,
		cargarSubtitulos,
	};
}
