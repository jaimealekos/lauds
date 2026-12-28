// Sesión de reproducción: arranque, modos, progreso y fin.
import { peticionJson } from '/js/vistas/comun.js';
import { medirCapacidades } from './capacidades.js';
import { Linea } from './linea.js';
import { Progreso } from './progreso.js';
import { mensajeDeError } from './util.js';

const INTERVALO_PROGRESO_MS = 10000;
const CORTE_MINIMO_MS = 60000;

export function crearSesion(ctx) {
	const estado = ctx.estado;
	const t = typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);

	function enviarProgresoDirecto(sessionId, cuerpo) {
		const resultado = peticionJson(ctx.api, ctx.fetchFn, `/api/vigilia/play/progress/${encodeURIComponent(sessionId)}`, {
			metodo: 'POST',
			cuerpo,
		});
		if (resultado && typeof resultado.catch === 'function') resultado.catch(() => {});
	}

	function detenerProgreso(ms) {
		const posicion = Number.isFinite(ms) ? ms : ctx.ahoraMs();
		if (estado.sesionId && !estado.sesionDetenida) {
			estado.sesionDetenida = true;
			if (estado.progreso) {
				estado.progreso.parado(posicion);
				estado.progreso.destruir();
				estado.progreso = null;
			} else {
				enviarProgresoDirecto(estado.sesionId, {
					time_ms: Math.max(0, Math.round(posicion)),
					state: 'stopped',
				});
			}
		}
	}

	function limpiarMedios() {
		if (estado.hls) {
			if (typeof estado.hls.destroy === 'function') estado.hls.destroy();
			estado.hls = null;
		}
		if (estado.progreso) {
			estado.progreso.destruir();
			estado.progreso = null;
		}
		ctx.limpiarPistaSubtitulo();
		ctx.video.removeAttribute('src');
		ctx.video.load();
	}

	async function crearHlsPara(config) {
		if (typeof ctx.crearHls === 'function') {
			let instancia = ctx.crearHls(config);
			if (instancia && typeof instancia.then === 'function') instancia = await instancia;
			return instancia || null;
		}
		const modulo = await import('/js/vendor/hls.light.mjs');
		const Hls = modulo.default || modulo.Hls;
		if (!Hls || typeof Hls.isSupported !== 'function' || !Hls.isSupported()) return null;
		return new Hls(config);
	}

	async function iniciarSesion({ desdeMs = 0, caps = null } = {}) {
		if (estado.destruido || !estado.item || !estado.version || !estado.parte) return;
		const gen = ++estado.generacion;
		const inicio = Math.max(0, Number(desdeMs) || 0);
		const capsUsadas = caps || estado.capsForzadas || medirCapacidades();
		const cuerpo = {
			item: estado.item.id || ctx.idRuta,
			version: estado.version.id || '',
			part: estado.parte.id || '',
			audio: estado.audioElegido ? estado.audioElegido.id : '',
			subtitle: estado.subtituloElegido ? estado.subtituloElegido.id : '',
			caps: capsUsadas,
		};
		if (estado.sesionId && !estado.sesionDetenida) estado.sustituyendoSesion = true;
		ctx.mostrarCarga(true);
		ctx.mostrarControles();
		let respuesta;
		try {
			respuesta = await peticionJson(ctx.api, ctx.fetchFn, '/api/vigilia/play/start', {
				metodo: 'POST',
				cuerpo,
			});
		} catch (error) {
			if (estado.destruido || gen !== estado.generacion) return;
			estado.sustituyendoSesion = false;
			console.error('No se pudo iniciar la sesión de reproducción:', error);
			ctx.mostrarErrorDePeticion(error, () => {
				ctx.limpiarTarjeta();
				return iniciarSesion({ desdeMs: inicio, caps });
			});
			return;
		}
		if (estado.destruido || gen !== estado.generacion) {
			if (respuesta && respuesta.session) {
				enviarProgresoDirecto(respuesta.session, {
					time_ms: Math.max(0, Math.round(inicio)),
					state: 'stopped',
				});
			}
			return;
		}
		if (!respuesta || !respuesta.session) {
			estado.sustituyendoSesion = false;
			ctx.mostrarError(t('vigilia.reproductor.sin_sesion'), {
				reintentar: () => iniciarSesion({ desdeMs: inicio, caps }),
			});
			return;
		}
		ctx.limpiarTarjeta();
		if (estado.sesionId && !estado.sesionDetenida) detenerProgreso(inicio);
		limpiarMedios();
		estado.sesion = respuesta;
		estado.sesionId = respuesta.session;
		estado.sesionDetenida = false;
		estado.urlSesion = respuesta.url || '';
		const modo = respuesta.mode || 'direct';
		estado.subtituloDeSesionId = estado.subtituloElegido ? estado.subtituloElegido.id : '';
		const duracion = Number(respuesta.duration_ms)
			|| (estado.parte && Number(estado.parte.duration_ms))
			|| (estado.item && Number(estado.item.duration_ms))
			|| 0;
		const seekRestart = respuesta.seek === 'restart' || modo === 'remux';
		estado.linea = new Linea({ duracionMs: duracion, seek: seekRestart ? 'restart' : 'native' });
		estado.posicionForzadaMs = null;
		estado.inicioPendienteMs = null;
		ctx.pintarModo(modo);
		ctx.inf.hidden = false;
		ctx.actualizarBotonAudio();
		ctx.actualizarBotonSubtitulos();
		estado.progreso = new Progreso({
			enviar: (datos) => peticionJson(ctx.api, ctx.fetchFn, `/api/vigilia/play/progress/${encodeURIComponent(estado.sesionId)}`, {
				metodo: 'POST',
				cuerpo: datos,
			}),
			intervaloMs: INTERVALO_PROGRESO_MS,
		});
		if (modo === 'direct') {
			ctx.mostrarCarga(true);
			estado.inicioPendienteMs = inicio;
			ctx.video.src = estado.urlSesion;
		} else if (modo === 'remux') {
			ctx.mostrarCarga(true);
			const ajustado = estado.linea.saltar(inicio, []);
			const startMs = ajustado.tipo === 'reinicio' ? ajustado.startMs : inicio;
			ctx.video.src = `${estado.urlSesion}?start_ms=${startMs}`;
			ctx.actualizarLinea(startMs);
		} else if (modo === 'transcode') {
			ctx.mostrarCarga(true);
			const config = { startPosition: inicio / 1000, maxBufferLength: 30 };
			let instancia;
			try {
				instancia = await crearHlsPara(config);
			} catch (error) {
				if (estado.destruido || gen !== estado.generacion) return;
				estado.sustituyendoSesion = false;
				console.error('No se pudo cargar hls.js:', error);
				ctx.mostrarError(mensajeDeError(error), {
					reintentar: () => {
						ctx.limpiarTarjeta();
						return iniciarSesion({ desdeMs: inicio, caps });
					},
				});
				return;
			}
			if (estado.destruido || gen !== estado.generacion) {
				if (instancia && typeof instancia.destroy === 'function') instancia.destroy();
				return;
			}
			if (instancia) {
				estado.hls = instancia;
				let recuperadoMedio = false;
				if (typeof instancia.on === 'function') {
					instancia.on('hlsError', (evento, datos) => {
						if (estado.destruido || gen !== estado.generacion || estado.sustituyendoSesion) return;
						if (!datos || !datos.fatal) return;
						if (datos.type === 'mediaError' && !recuperadoMedio && typeof instancia.recoverMediaError === 'function') {
							recuperadoMedio = true;
							instancia.recoverMediaError();
							return;
						}
						ctx.mostrarErrorVideo();
					});
				}
				if (typeof instancia.loadSource === 'function') instancia.loadSource(estado.urlSesion);
				if (typeof instancia.attachMedia === 'function') instancia.attachMedia(ctx.video);
			} else if (typeof ctx.video.canPlayType === 'function'
				&& ctx.video.canPlayType('application/vnd.apple.mpegurl')) {
				estado.inicioPendienteMs = inicio;
				ctx.video.src = estado.urlSesion;
			} else {
				estado.sustituyendoSesion = false;
				ctx.mostrarError(t('vigilia.reproductor.no_convierte'), {
					reintentar: () => iniciarSesion({ desdeMs: inicio, caps }),
				});
				return;
			}
		}
		estado.sustituyendoSesion = false;
		ctx.actualizarLinea(inicio);
		if (respuesta.subtitle_url && estado.subtituloElegido) {
			ctx.cargarSubtitulos(respuesta.subtitle_url, estado.subtituloElegido, gen);
		} else {
			ctx.limpiarPistaSubtitulo();
		}
		ctx.anunciar(t('vigilia.reproductor.cargando'));
		ctx.reproducir();
	}

	function alCargarMetadatos() {
		if (estado.destruido) return;
		if (estado.inicioPendienteMs !== null && estado.linea && estado.linea.seek === 'native') {
			const segundos = Math.max(0, estado.inicioPendienteMs / 1000);
			ctx.video.currentTime = segundos;
			estado.inicioPendienteMs = null;
		}
		ctx.actualizarLinea();
	}

	function alReproducir() {
		if (estado.destruido) return;
		estado.enReproduccion = true;
		ctx.mostrarCarga(false);
		ctx.grande.hidden = true;
		ctx.actualizarBotonPlay();
		ctx.actualizarLinea();
		if (estado.progreso) estado.progreso.reproduciendo(ctx.ahoraMs());
		ctx.anunciar(t('vigilia.reproductor.reproduciendo'));
		ctx.programarOcultarControles();
	}

	function alPausar() {
		if (estado.destruido) return;
		estado.enReproduccion = false;
		ctx.actualizarBotonPlay();
		if (estado.progreso) estado.progreso.pausado(ctx.ahoraMs());
		ctx.anunciar(t('vigilia.reproductor.pausa'));
		ctx.cancelarOcultar();
		ctx.mostrarControles();
		if (!estado.tarjetaActual) {
			ctx.grande.hidden = ctx.carga.hidden ? false : true;
		}
	}

	function alActualizarTiempo() {
		if (estado.destruido) return;
		if (estado.posicionForzadaMs !== null) {
			// Mientras carga un reinicio, la línea de tiempo se queda en el destino.
			ctx.actualizarLinea(estado.posicionForzadaMs);
		} else {
			ctx.actualizarLinea();
		}
		if (estado.progreso && estado.enReproduccion) {
			estado.progreso.reproduciendo(ctx.ahoraMs());
		}
	}

	function alEsperar() {
		if (estado.destruido) return;
		ctx.mostrarCarga(true);
	}

	function alBuscar() {
		if (estado.destruido) return;
		if (estado.posicionForzadaMs !== null) {
			estado.posicionForzadaMs = null;
			ctx.actualizarLinea();
		}
	}

	function alTerminar() {
		if (estado.destruido) return;
		estado.enReproduccion = false;
		ctx.mostrarCarga(false);
		ctx.actualizarBotonPlay();
		ctx.cancelarOcultar();
		const duracion = ctx.duracionMs();
		const actual = Number(ctx.video.currentTime);
		const posicion = estado.linea
			? estado.linea.ahora(Number.isFinite(actual) ? actual : 0)
			: ctx.ahoraMs();
		if (duracion > 0 && duracion - posicion > CORTE_MINIMO_MS) {
			const posicionCorte = posicion;
			detenerProgreso(posicionCorte);
			ctx.mostrarError(t('vigilia.reproductor.cortada'), {
				reintentar: () => {
					ctx.limpiarTarjeta();
					return iniciarSesion({ desdeMs: posicionCorte });
				},
			});
			return;
		}
		detenerProgreso(duracion);
		if (estado.version && Array.isArray(estado.version.parts)
			&& estado.indiceParte < estado.version.parts.length - 1) {
			estado.indiceParte += 1;
			estado.parte = estado.version.parts[estado.indiceParte];
			const audios = Array.isArray(estado.parte.audio) ? estado.parte.audio : [];
			const subtitulos = Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
			if (estado.audioElegido) {
				estado.audioElegido = audios.find((pista) => pista.id === estado.audioElegido.id)
					|| audios.find((pista) => pista.default)
					|| audios[0]
					|| null;
			} else {
				estado.audioElegido = audios.find((pista) => pista.default) || audios[0] || null;
			}
			if (estado.subtituloElegido) {
				estado.subtituloElegido = subtitulos.find((pista) => pista.id === estado.subtituloElegido.id) || null;
			}
			ctx.actualizarBotonAudio();
			ctx.actualizarBotonSubtitulos();
			iniciarSesion({ desdeMs: 0 });
			return;
		}
		ctx.finalizarEpisodio();
	}

	function alSalirPagina(evento) {
		if (evento && evento.type === 'pagehide' && evento.persisted) return;
		if (!estado.sesionId || estado.sesionDetenida) return;
		const ms = Math.max(0, Math.round(ctx.ahoraMs()));
		const url = `/api/vigilia/play/progress/${encodeURIComponent(estado.sesionId)}`;
		const datos = JSON.stringify({ time_ms: ms, state: 'stopped' });
		const nav = globalThis.navigator || (ctx.ventana && ctx.ventana.navigator) || null;
		if (nav && typeof nav.sendBeacon === 'function') {
			nav.sendBeacon(url, datos);
		}
		estado.sesionDetenida = true;
	}

	function alVolverPagina(evento) {
		if (estado.destruido) return;
		if (!evento || !evento.persisted) return;
		if (!estado.sesionId || !estado.sesionDetenida) return;
		iniciarSesion({ desdeMs: ctx.ahoraMs() });
	}

	return {
		enviarProgresoDirecto,
		detenerProgreso,
		limpiarMedios,
		iniciarSesion,
		alCargarMetadatos,
		alReproducir,
		alPausar,
		alActualizarTiempo,
		alEsperar,
		alBuscar,
		alTerminar,
		alSalirPagina,
		alVolverPagina,
	};
}
