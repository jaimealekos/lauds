// Vista de reproducción de vídeo (/ver/{id}): orquestación de las piezas.
import { peticionJson } from '/js/vistas/comun.js';
import { rutaElemento } from '/biblioteca/js/publico.js';
import { rutaVer } from '../rutas.js';
import { crearControles } from '../reproductor/controles.js';
import { crearMenus } from '../reproductor/menus.js';
import { crearSubtitulos } from '../reproductor/subtitulos.js';
import { crearSesion } from '../reproductor/sesion.js';
import {
	ICONO_CERRAR,
	ICONO_ERROR,
	ICONO_NUBE,
	ICONO_PLAY,
	ICONO_REINICIAR,
	ICONO_SPINNER,
	crear,
	esErrorDeRed,
	formatearHora,
	mensajeDeError,
} from '../reproductor/util.js';

export function montarReproductor(opciones = {}) {
	const {
		contenedor,
		api = null,
		fetchFn = null,
		almacen = null,
		ruta = {},
		navegar = () => {},
		crearHls = null,
	} = opciones;
	const documento = opciones.documento || globalThis.document;
	const t = opciones.ctx && typeof opciones.ctx.t === 'function' ? opciones.ctx.t : ((clave) => clave);
	const idioma = opciones.ctx && opciones.ctx.idioma ? opciones.ctx.idioma : '';
	const idRuta = ruta && ruta.id ? ruta.id : '';
	const versionRuta = ruta && ruta.version ? ruta.version : '';

	const estado = {
		destruido: false,
		generacion: 0,
		item: null,
		version: null,
		parte: null,
		indiceParte: 0,
		audioElegido: null,
		subtituloElegido: null,
		ultimoSubtituloElegido: null,
		capsForzadas: null,
		sesion: null,
		sesionId: null,
		sesionDetenida: false,
		modoActual: '',
		urlSesion: '',
		linea: null,
		hls: null,
		progreso: null,
		inicioPendienteMs: null,
		posicionForzadaMs: null,
		cuesSubtitulo: [],
		pistaSubtitulo: null,
		subtituloCargadoId: '',
		subtituloDeSesionId: '',
		cargandoSubtitulos: false,
		tarjetaActual: null,
		menuAbierto: null,
		enReproduccion: false,
		enFinReinicio: false,
		temporizadorOcultar: null,
		volumen: 1,
		silencio: false,
		sustituyendoSesion: false,
		arrastrando: false,
		arrastreMs: 0,
		arrastreRatio: 0,
	};

	const ctx = {
		contenedor,
		api,
		fetchFn,
		almacen,
		navegar,
		crearHls,
		documento,
		t,
		idioma,
		idRuta,
		versionRuta,
		estado,
		ventana: (documento && documento.defaultView) || globalThis.window || null,
		oyentes: [],
	};
	ctx.oir = (nodo, tipo, fn) => {
		if (!nodo || typeof nodo.addEventListener !== 'function') return;
		nodo.addEventListener(tipo, fn);
		ctx.oyentes.push({ nodo, tipo, fn });
	};
	ctx.quitarOyentes = () => {
		for (const { nodo, tipo, fn } of ctx.oyentes.splice(0)) {
			if (nodo && typeof nodo.removeEventListener === 'function') {
				nodo.removeEventListener(tipo, fn);
			}
		}
	};

	Object.assign(ctx, crearControles(ctx));
	Object.assign(ctx, crearSubtitulos(ctx));
	Object.assign(ctx, crearMenus(ctx));
	Object.assign(ctx, crearSesion(ctx));

	const { video } = ctx;

	function botonVolver() {
		const boton = crear(documento, 'button', 'btn', t('vigilia.reproductor.volver'));
		boton.type = 'button';
		boton.addEventListener('click', () => ctx.volver());
		return boton;
	}

	function crearBotonReintentar(alReintentar, etiquetaInicial = null) {
		const boton = crear(documento, 'button', 'btn primary', etiquetaInicial || t('vigilia.comun.reintentar'));
		boton.type = 'button';
		boton.addEventListener('click', () => {
			if (boton.disabled) return;
			const ancho = Math.max(110, Number(boton.offsetWidth) || 0);
			boton.disabled = true;
			boton.style.minWidth = `${ancho}px`;
			boton.replaceChildren();
			const spinner = crear(documento, 'span', 'btn-spinner');
			spinner.innerHTML = ICONO_SPINNER;
			boton.append(spinner, crear(documento, 'span', '', t('vigilia.comun.reintentando')));
			for (const otro of boton.parentNode ? [...boton.parentNode.children] : []) {
				if (otro !== boton && otro.tagName === 'BUTTON') otro.disabled = true;
			}
			const resultado = alReintentar();
			if (resultado && typeof resultado.catch === 'function') resultado.catch(() => {});
		});
		return boton;
	}

	function mostrarError(mensaje, opcionesError = {}) {
		if (estado.destruido) return;
		if (typeof video.pause === 'function') video.pause();
		estado.enReproduccion = false;
		ctx.mostrarCarga(false);
		ctx.actualizarBotonPlay();
		const deRed = opcionesError.red === true;
		const texto = deRed
			? t('vigilia.reproductor.sin_conexion')
			: (mensaje || t('vigilia.reproductor.error_generico'));
		const velo = crear(documento, 'div', 'rep-error-velo');
		const card = crear(documento, 'div', 'rep-error');
		card.setAttribute('role', 'alert');
		const icono = crear(documento, 'div', 'rep-error-icono');
		icono.innerHTML = deRed ? ICONO_NUBE : ICONO_ERROR;
		card.appendChild(icono);
		card.appendChild(crear(documento, 'div', 'vacio-titulo rep-error-mensaje', texto));
		if (opcionesError.detalle) {
			card.appendChild(crear(documento, 'div', 'rep-error-detalle', opcionesError.detalle));
		}
		const acciones = crear(documento, 'div', 'rep-error-acciones');
		const volverBtn = botonVolver();
		acciones.appendChild(volverBtn);
		if (opcionesError.extra) {
			const extra = crear(documento, 'button', 'btn', opcionesError.extra.texto);
			extra.type = 'button';
			extra.addEventListener('click', () => {
				if (extra.disabled) return;
				opcionesError.extra.alPulsar();
			});
			acciones.appendChild(extra);
		}
		let reintentarBtn = null;
		if (opcionesError.reintentar) {
			reintentarBtn = crearBotonReintentar(opcionesError.reintentar);
			acciones.appendChild(reintentarBtn);
		}
		card.appendChild(acciones);
		velo.appendChild(card);
		ctx.mostrarTarjeta(velo, 'error');
		const foco = reintentarBtn || volverBtn;
		foco.focus();
	}

	function mostrarErrorDePeticion(error, reintentar) {
		mostrarError(mensajeDeError(error), {
			red: esErrorDeRed(error),
			reintentar,
		});
	}

	function mostrarErrorVideo() {
		if (estado.destruido) return;
		if (estado.sustituyendoSesion) return;
		const codigo = video.error && Number.isFinite(Number(video.error.code)) ? Number(video.error.code) : null;
		const detalle = codigo !== null
			? t('vigilia.reproductor.codigo_navegador', { codigo })
			: '';
		const puedeProbarPlex = estado.item && estado.item.plex === 'ok'
			&& (estado.modoActual === 'direct' || estado.modoActual === 'remux');
		const reintentar = () => {
			const posicion = ctx.ahoraMs();
			ctx.limpiarTarjeta();
			ctx.detenerProgreso(posicion);
			return ctx.iniciarSesion({ desdeMs: posicion });
		};
		const extra = puedeProbarPlex ? {
			texto: t('vigilia.reproductor.probar_conversion'),
			alPulsar: () => {
				estado.capsForzadas = { video: [], audio: [] };
				const posicion = ctx.ahoraMs();
				ctx.limpiarTarjeta();
				ctx.detenerProgreso(posicion);
				ctx.iniciarSesion({ desdeMs: posicion, caps: estado.capsForzadas });
			},
		} : null;
		mostrarError(t('vigilia.reproductor.navegador_no_pudo'), {
			detalle,
			extra,
			reintentar,
		});
	}

	function crearTarjetaSiguiente(nextId) {
		let fila = null;
		try {
			if (almacen && typeof almacen.elemento === 'function') fila = almacen.elemento(nextId);
		} catch {
			fila = null;
		}
		const titulo = (fila && fila.title) || t('vigilia.reproductor.siguiente_episodio');
		let texto = titulo;
		if (fila) {
			let padre = null;
			try {
				if (fila.parent && almacen && typeof almacen.elemento === 'function') {
					padre = almacen.elemento(fila.parent);
				}
			} catch {
				padre = null;
			}
			const temporada = padre && padre.index !== null && padre.index !== undefined
				? t('vigilia.reproductor.codigo_temporada', { n: padre.index })
				: '';
			const episodio = fila.index !== null && fila.index !== undefined
				? t('vigilia.reproductor.codigo_episodio', { n: fila.index })
				: '';
			const prefijo = [temporada, episodio].filter(Boolean).join(' · ');
			texto = prefijo ? `${prefijo} · ${titulo}` : titulo;
		}
		const tarjeta = crear(documento, 'div', 'rep-siguiente');
		tarjeta.setAttribute('role', 'dialog');
		tarjeta.setAttribute('aria-modal', 'false');
		tarjeta.setAttribute('aria-label', t('vigilia.reproductor.siguiente_aria', { titulo }));
		const mini = crear(documento, 'div', 'rep-siguiente-mini');
		mini.setAttribute('aria-hidden', 'true');
		if (fila && fila.img && almacen && typeof almacen.miniatura === 'function') {
			const img = documento.createElement('img');
			img.alt = '';
			img.src = almacen.miniatura(fila, 240);
			mini.appendChild(img);
		}
		const columna = crear(documento, 'div', 'rep-siguiente-texto');
		const rotulo = crear(documento, 'div', 'rotulo rep-siguiente-rotulo', t('vigilia.reproductor.siguiente_rotulo'));
		const tituloEl = crear(documento, 'div', 'rep-siguiente-t', texto);
		tituloEl.title = texto;
		const btnReproducir = crear(documento, 'button', 'btn primary rep-siguiente-play');
		btnReproducir.type = 'button';
		btnReproducir.innerHTML = ICONO_PLAY;
		btnReproducir.appendChild(crear(documento, 'span', '', t('vigilia.comun.reproducir')));
		btnReproducir.addEventListener('click', () => {
			navegar(rutaVer(nextId));
		});
		columna.append(rotulo, tituloEl, btnReproducir);
		const btnCerrar = crear(documento, 'button', 'rep-btn rep-cerrar');
		btnCerrar.type = 'button';
		btnCerrar.setAttribute('aria-label', t('vigilia.comun.cerrar'));
		btnCerrar.innerHTML = ICONO_CERRAR;
		btnCerrar.addEventListener('click', () => cerrarSiguiente());
		tarjeta.append(mini, columna, btnCerrar);
		return { tarjeta, btnReproducir };
	}

	function cerrarSiguiente() {
		if (!estado.tarjetaActual || estado.tarjetaActual.tipo !== 'next') return;
		ctx.limpiarTarjeta();
		ctx.inf.hidden = false;
		estado.enFinReinicio = true;
		ctx.grande.hidden = false;
		ctx.grande.innerHTML = ICONO_REINICIAR;
		ctx.mostrarControles();
		ctx.btnPlay.focus();
	}

	function mostrarSiguiente(nextId) {
		const { tarjeta, btnReproducir } = crearTarjetaSiguiente(nextId);
		estado.enFinReinicio = false;
		ctx.mostrarCarga(false);
		ctx.grande.hidden = true;
		ctx.mostrarTarjeta(tarjeta, 'next');
		btnReproducir.focus();
	}

	function finalizarEpisodio() {
		if (estado.item && estado.item.next) {
			mostrarSiguiente(estado.item.next);
		} else {
			navegar(rutaElemento((estado.item && estado.item.id) || idRuta));
		}
	}

	function mostrarDialogoReanudar(resumeMs, duracion) {
		const conHoras = duracion >= 3600000 || resumeMs >= 3600000;
		const textoPos = formatearHora(resumeMs, conHoras);
		const textoDur = formatearHora(duracion, conHoras);
		ctx.mostrarCarga(false);
		ctx.grande.hidden = true;
		const dialogo = crear(documento, 'div', 'rep-dialogo');
		dialogo.setAttribute('role', 'dialog');
		dialogo.setAttribute('aria-modal', 'true');
		dialogo.setAttribute('aria-labelledby', 'rep-dialogo-titulo');
		dialogo.setAttribute('aria-describedby', 'rep-dialogo-texto');
		const titulo = crear(documento, 'h2', 'modal-titulo', t('vigilia.reproductor.seguir_viendo'));
		titulo.id = 'rep-dialogo-titulo';
		const texto = crear(documento, 'p', 'rep-dialogo-texto', t('vigilia.reproductor.dejaste_en', { pos: textoPos, dur: textoDur }));
		texto.id = 'rep-dialogo-texto';
		const barra = crear(documento, 'div', 'rep-dialogo-barra');
		barra.setAttribute('aria-hidden', 'true');
		const relleno = crear(documento, 'div', 'rep-dialogo-relleno');
		const pct = duracion > 0 ? Math.min(100, Math.max(0, (resumeMs / duracion) * 100)) : 0;
		relleno.style.width = `${pct}%`;
		barra.appendChild(relleno);
		const seguir = crear(documento, 'button', 'btn primary rep-dialogo-seguir');
		seguir.type = 'button';
		seguir.innerHTML = ICONO_PLAY;
		seguir.appendChild(crear(documento, 'span', '', t('vigilia.reproductor.seguir_desde', { pos: textoPos })));
		const principio = crear(documento, 'button', 'btn rep-dialogo-principio');
		principio.type = 'button';
		principio.innerHTML = ICONO_REINICIAR;
		principio.appendChild(crear(documento, 'span', '', t('vigilia.reproductor.desde_principio')));
		seguir.addEventListener('click', () => {
			ctx.limpiarTarjeta();
			ctx.iniciarSesion({ desdeMs: resumeMs });
		});
		principio.addEventListener('click', () => {
			ctx.limpiarTarjeta();
			ctx.iniciarSesion({ desdeMs: 0 });
		});
		const botonesDialogo = crear(documento, 'div', 'rep-dialogo-botones');
		botonesDialogo.append(seguir, principio);
		dialogo.append(titulo, texto, barra, botonesDialogo);
		ctx.mostrarTarjeta(dialogo, 'dialogo');
		seguir.focus();
	}

	async function cargarItem() {
		if (estado.destruido) return;
		ctx.mostrarCarga(true);
		ctx.grande.hidden = true;
		ctx.zonaModo.hidden = true;
		ctx.modoBoton.hidden = true;
		let datos;
		try {
			datos = await peticionJson(api, fetchFn, `/api/vigilia/play/item/${encodeURIComponent(idRuta)}`);
		} catch (error) {
			if (estado.destruido) return;
			console.error('No se pudo abrir el reproductor:', error);
			mostrarErrorDePeticion(error, () => {
				ctx.limpiarTarjeta();
				return cargarItem();
			});
			return;
		}
		if (estado.destruido) return;
		if (!datos || !Array.isArray(datos.versions) || !datos.versions.length) {
			mostrarError(t('vigilia.reproductor.sin_video'));
			return;
		}
		estado.item = datos;
		const versiones = datos.versions;
		let elegida = versiones.find((v) => v && v.id === versionRuta);
		if (!elegida && /^\d+$/.test(versionRuta) && versiones[Number(versionRuta)]) {
			elegida = versiones[Number(versionRuta)];
		}
		estado.version = elegida || versiones[0];
		const partes = estado.version && Array.isArray(estado.version.parts) ? estado.version.parts : [];
		if (!partes.length) {
			mostrarError(t('vigilia.reproductor.sin_video'));
			return;
		}
		estado.parte = partes[0];
		estado.indiceParte = 0;
		const audios = Array.isArray(estado.parte.audio) ? estado.parte.audio : [];
		estado.audioElegido = audios.find((pista) => pista && pista.default) || audios[0] || null;
		const subtitulos = Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
		const idiomaAudio = estado.audioElegido ? estado.audioElegido.language : null;
		estado.subtituloElegido = subtitulos.find((pista) => pista
			&& pista.forced
			&& idiomaAudio
			&& pista.language === idiomaAudio) || null;
		estado.ultimoSubtituloElegido = estado.subtituloElegido;
		ctx.pintarCabeceraTitulo(datos);
		ctx.actualizarBotonAudio();
		ctx.actualizarBotonSubtitulos();
		const resume = Number(datos.resume_ms) || 0;
		const duracion = Number(datos.duration_ms) || Number(estado.parte.duration_ms) || 0;
		const puedeReanudar = resume > 60000 && duracion > 0 && resume < duracion - 120000;
		if (puedeReanudar) {
			mostrarDialogoReanudar(resume, duracion);
			return;
		}
		ctx.iniciarSesion({ desdeMs: 0 });
	}

	function destruir() {
		if (estado.destruido) return;
		estado.destruido = true;
		ctx.cancelarOcultar();
		const posicion = ctx.ahoraMs();
		ctx.detenerProgreso(posicion);
		if (estado.progreso) {
			estado.progreso.destruir();
			estado.progreso = null;
		}
		if (estado.hls) {
			if (typeof estado.hls.destroy === 'function') estado.hls.destroy();
			estado.hls = null;
		}
		ctx.quitarOyentes();
		if (typeof video.pause === 'function') video.pause();
		video.removeAttribute('src');
		video.load();
		if (estado.menuAbierto) ctx.cerrarMenu(false);
		ctx.limpiarTarjeta();
		if (ctx.raiz && typeof ctx.raiz.remove === 'function') ctx.raiz.remove();
	}

	Object.assign(ctx, {
		mostrarError,
		mostrarErrorDePeticion,
		mostrarErrorVideo,
		crearTarjetaSiguiente,
		cerrarSiguiente,
		mostrarSiguiente,
		finalizarEpisodio,
		mostrarDialogoReanudar,
		cargarItem,
		destruir,
	});

	// Oyentes de los medios y de la página.
	ctx.oir(video, 'loadedmetadata', ctx.alCargarMetadatos);
	ctx.oir(video, 'playing', ctx.alReproducir);
	ctx.oir(video, 'pause', ctx.alPausar);
	ctx.oir(video, 'timeupdate', ctx.alActualizarTiempo);
	ctx.oir(video, 'seeked', ctx.alBuscar);
	ctx.oir(video, 'canplay', () => {
		if (estado.destruido) return;
		if (estado.posicionForzadaMs !== null) {
			estado.posicionForzadaMs = null;
			ctx.actualizarLinea();
		}
		if (!estado.enReproduccion) ctx.mostrarCarga(false);
	});
	ctx.oir(video, 'waiting', ctx.alEsperar);
	ctx.oir(video, 'ended', ctx.alTerminar);
	ctx.oir(video, 'error', ctx.mostrarErrorVideo);
	if (ctx.ventana && typeof ctx.ventana.addEventListener === 'function') {
		ctx.oir(ctx.ventana, 'beforeunload', ctx.alSalirPagina);
		ctx.oir(ctx.ventana, 'pagehide', ctx.alSalirPagina);
		ctx.oir(ctx.ventana, 'pageshow', ctx.alVolverPagina);
	}

	ctx.aplicarVolumenVideo();
	ctx.actualizarBotonPlay();
	ctx.actualizarBotonSubtitulos();
	ctx.actualizarBotonPantalla();
	ctx.mostrarCarga(true);
	ctx.grande.hidden = true;
	if (contenedor && typeof contenedor.appendChild === 'function') contenedor.appendChild(ctx.raiz);
	else if (documento && documento.body) documento.body.appendChild(ctx.raiz);
	ctx.raiz.focus();
	cargarItem();

	return { destruir };
}
