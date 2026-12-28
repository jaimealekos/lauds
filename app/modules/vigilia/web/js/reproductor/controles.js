// Barra, línea de tiempo, volumen y teclado del reproductor.
import {
	ICONO_ADELANTE,
	ICONO_ATRAS,
	ICONO_AUDIO,
	ICONO_PANTALLA,
	ICONO_PAUSA,
	ICONO_PLAY,
	ICONO_SILENCIO,
	ICONO_SPINNER,
	ICONO_SUBS,
	ICONO_VOL_ALTO,
	ICONO_VOL_BAJO,
	ICONO_VOLVER,
	crear,
	formatearHora,
} from './util.js';
import { rutaElemento } from '/biblioteca/js/publico.js';

const OCULTAR_CONTROLES_MS = 3000;
const PASO_SALTO_S = 10;
const PASO_VOLUMEN = 0.05;
const CLAVE_VOLUMEN = 'bibliotecario.volumen';
const CLAVE_SILENCIO = 'bibliotecario.silencio';
const PASO_LINEA = 0.5;

const NOMBRE_MODO = {
	direct: 'vigilia.reproductor.modo.direct',
	remux: 'vigilia.reproductor.modo.remux',
	transcode: 'vigilia.reproductor.modo.transcode',
};

export function crearControles(ctx) {
	const { documento } = ctx;
	const t = typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);
	const estado = ctx.estado;

	const raiz = crear(documento, 'div', 'reproductor');
	raiz.setAttribute('role', 'region');
	raiz.tabIndex = -1;

	const video = documento.createElement('video');
	video.className = 'rep-video';
	raiz.appendChild(video);

	const capa = crear(documento, 'div', 'rep-capa');
	const sup = crear(documento, 'div', 'rep-sup');
	const btnVolver = crear(documento, 'button', 'rep-btn rep-volver');
	btnVolver.type = 'button';
	btnVolver.setAttribute('aria-label', t('vigilia.reproductor.volver'));
	btnVolver.setAttribute('aria-keyshortcuts', 'Escape');
	btnVolver.title = t('vigilia.reproductor.volver_titulo');
	btnVolver.innerHTML = ICONO_VOLVER;
	const titulos = crear(documento, 'div', 'rep-titulos');
	const tituloEl = crear(documento, 'div', 'rep-titulo');
	const subtituloEl = crear(documento, 'div', 'rep-subtitulo');
	titulos.append(tituloEl, subtituloEl);
	const zonaModo = crear(documento, 'div', 'rep-zona-modo');
	const modoBoton = crear(documento, 'button', 'rep-modo');
	modoBoton.type = 'button';
	modoBoton.hidden = true;
	const modoEt = crear(documento, 'span', 'rep-modo-et');
	modoBoton.append(modoEt);
	zonaModo.append(modoBoton);
	sup.append(btnVolver, titulos, zonaModo);

	const centro = crear(documento, 'div', 'rep-centro');
	const carga = crear(documento, 'div', 'rep-carga');
	carga.setAttribute('aria-hidden', 'true');
	carga.innerHTML = ICONO_SPINNER;
	const grande = crear(documento, 'div', 'rep-grande');
	grande.setAttribute('aria-hidden', 'true');
	grande.innerHTML = ICONO_PLAY;
	centro.append(carga, grande);

	const inf = crear(documento, 'div', 'rep-inf');
	const lineaEl = crear(documento, 'div', 'rep-linea');
	lineaEl.setAttribute('role', 'slider');
	lineaEl.tabIndex = 0;
	lineaEl.setAttribute('aria-label', t('vigilia.reproductor.posicion'));
	lineaEl.setAttribute('aria-valuemin', '0');
	lineaEl.setAttribute('aria-valuemax', '0');
	lineaEl.setAttribute('aria-valuenow', '0');
	lineaEl.setAttribute('aria-valuetext', t('vigilia.reproductor.de_tiempo', { pos: '0:00', dur: '0:00' }));
	lineaEl.setAttribute('aria-keyshortcuts', 'ArrowLeft ArrowRight Home End PageUp PageDown');
	const via = crear(documento, 'div', 'rep-via');
	const cargado = crear(documento, 'div', 'rep-cargado');
	cargado.style.width = '0%';
	const progresoBarra = crear(documento, 'div', 'rep-progreso');
	progresoBarra.style.left = '0%';
	progresoBarra.style.width = '0%';
	const pulgar = crear(documento, 'div', 'rep-pulgar');
	pulgar.style.left = '0%';
	const ayudaHora = crear(documento, 'div', 'rep-ayuda rep-ayuda-hora');
	ayudaHora.hidden = true;
	lineaEl.append(via, cargado, progresoBarra, pulgar, ayudaHora);

	const botones = crear(documento, 'div', 'rep-botones');
	const btnPlay = crear(documento, 'button', 'rep-btn rep-play');
	btnPlay.type = 'button';
	btnPlay.setAttribute('aria-label', t('vigilia.reproductor.reproducir'));
	btnPlay.setAttribute('aria-keyshortcuts', 'k Space');
	btnPlay.title = t('vigilia.reproductor.reproducir_titulo');
	btnPlay.innerHTML = ICONO_PLAY;
	const btnAtras10 = crear(documento, 'button', 'rep-btn rep-atras10');
	btnAtras10.type = 'button';
	btnAtras10.setAttribute('aria-label', t('vigilia.reproductor.retroceder'));
	btnAtras10.setAttribute('aria-keyshortcuts', 'ArrowLeft');
	btnAtras10.title = t('vigilia.reproductor.retroceder_titulo');
	btnAtras10.innerHTML = ICONO_ATRAS;
	const btnAdelante10 = crear(documento, 'button', 'rep-btn rep-adelante10');
	btnAdelante10.type = 'button';
	btnAdelante10.setAttribute('aria-label', t('vigilia.reproductor.avanzar'));
	btnAdelante10.setAttribute('aria-keyshortcuts', 'ArrowRight');
	btnAdelante10.title = t('vigilia.reproductor.avanzar_titulo');
	btnAdelante10.innerHTML = ICONO_ADELANTE;
	const btnSilencio = crear(documento, 'button', 'rep-btn rep-silencio');
	btnSilencio.type = 'button';
	btnSilencio.setAttribute('aria-label', t('vigilia.reproductor.silenciar'));
	btnSilencio.setAttribute('aria-keyshortcuts', 'm');
	btnSilencio.title = t('vigilia.reproductor.silenciar_titulo');
	btnSilencio.innerHTML = ICONO_VOL_ALTO;
	const volumenEl = crear(documento, 'input', 'rep-volumen');
	volumenEl.type = 'range';
	volumenEl.min = '0';
	volumenEl.max = '100';
	volumenEl.step = '5';
	volumenEl.value = '100';
	volumenEl.setAttribute('aria-label', t('vigilia.reproductor.volumen'));
	volumenEl.setAttribute('aria-valuetext', '100 %');
	volumenEl.title = t('vigilia.reproductor.volumen_titulo');
	const tiempoEl = crear(documento, 'div', 'rep-tiempo num');
	tiempoEl.setAttribute('aria-hidden', 'true');
	const tiempoActual = crear(documento, 'span', '', '0:00');
	const tiempoSep = crear(documento, 'span', '', ' / ');
	const tiempoTotal = crear(documento, 'span', '', '0:00');
	tiempoEl.append(tiempoActual, tiempoSep, tiempoTotal);

	const derecha = crear(documento, 'div', 'rep-derecha');
	const btnAudio = crear(documento, 'button', 'rep-btn rep-audio');
	btnAudio.type = 'button';
	btnAudio.setAttribute('aria-label', t('vigilia.reproductor.audio'));
	btnAudio.setAttribute('aria-haspopup', 'menu');
	btnAudio.setAttribute('aria-expanded', 'false');
	btnAudio.title = t('vigilia.reproductor.audio');
	btnAudio.innerHTML = ICONO_AUDIO;
	const btnSubtitulos = crear(documento, 'button', 'rep-btn rep-subtitulos');
	btnSubtitulos.type = 'button';
	btnSubtitulos.setAttribute('aria-label', t('vigilia.reproductor.subtitulos_desactivados_aria'));
	btnSubtitulos.setAttribute('aria-haspopup', 'menu');
	btnSubtitulos.setAttribute('aria-expanded', 'false');
	btnSubtitulos.setAttribute('aria-keyshortcuts', 'c');
	btnSubtitulos.title = t('vigilia.reproductor.subtitulos_titulo');
	btnSubtitulos.innerHTML = ICONO_SUBS;
	const btnPantalla = crear(documento, 'button', 'rep-btn rep-pantalla');
	btnPantalla.type = 'button';
	btnPantalla.setAttribute('aria-label', t('vigilia.reproductor.pantalla_completa'));
	btnPantalla.setAttribute('aria-keyshortcuts', 'f');
	btnPantalla.title = t('vigilia.reproductor.pantalla_completa_titulo');
	btnPantalla.innerHTML = ICONO_PANTALLA;
	derecha.append(btnAudio, btnSubtitulos, btnPantalla);

	botones.append(
		btnPlay, btnAtras10, btnAdelante10, btnSilencio, volumenEl, tiempoEl, derecha,
	);
	inf.append(lineaEl, botones);
	capa.append(sup, centro, inf);
	raiz.appendChild(capa);

	const flotante = crear(documento, 'div', 'rep-flotante');
	raiz.appendChild(flotante);
	const anuncio = crear(documento, 'div', 'rep-anuncio');
	anuncio.setAttribute('role', 'status');
	anuncio.setAttribute('aria-live', 'polite');
	raiz.appendChild(anuncio);

	function anunciar(texto) {
		anuncio.textContent = texto;
	}

	function leerVolumen() {
		try {
			const crudo = globalThis.localStorage ? globalThis.localStorage.getItem(CLAVE_VOLUMEN) : null;
			if (crudo === null || crudo === undefined || crudo === '') return 1;
			let valor = Number(crudo);
			if (!Number.isFinite(valor)) return 1;
			if (valor > 1) valor /= 100;
			return Math.min(1, Math.max(0, valor));
		} catch {
			return 1;
		}
	}

	function leerSilencio() {
		try {
			const crudo = globalThis.localStorage ? globalThis.localStorage.getItem(CLAVE_SILENCIO) : null;
			return crudo === '1' || crudo === 'true';
		} catch {
			return false;
		}
	}

	function guardarVolumen() {
		try {
			if (globalThis.localStorage) {
				globalThis.localStorage.setItem(CLAVE_VOLUMEN, String(Math.round(estado.volumen * 100)));
			}
		} catch {
			// Sin almacenamiento local: el volumen vive solo en memoria.
		}
	}

	function guardarSilencio() {
		try {
			if (globalThis.localStorage) {
				globalThis.localStorage.setItem(CLAVE_SILENCIO, estado.silencio ? '1' : '0');
			}
		} catch {
			// Sin almacenamiento local: el silencio vive solo en memoria.
		}
	}

	function actualizarVolumenUI() {
		const porcentaje = Math.round(estado.volumen * 100);
		volumenEl.value = String(porcentaje);
		volumenEl.setAttribute('aria-valuetext', `${porcentaje} %`);
		const pintado = estado.silencio ? '0%' : `${porcentaje}%`;
		if (volumenEl.style && typeof volumenEl.style.setProperty === 'function') {
			volumenEl.style.setProperty('--v', pintado);
		}
		btnSilencio.setAttribute('aria-label', estado.silencio
			? t('vigilia.reproductor.activar_sonido')
			: t('vigilia.reproductor.silenciar'));
		btnSilencio.title = estado.silencio
			? t('vigilia.reproductor.activar_sonido_titulo')
			: t('vigilia.reproductor.silenciar_titulo');
		btnSilencio.innerHTML = estado.silencio || estado.volumen <= 0
			? ICONO_SILENCIO
			: (estado.volumen <= 0.5 ? ICONO_VOL_BAJO : ICONO_VOL_ALTO);
	}

	function aplicarVolumenVideo() {
		video.volume = estado.volumen;
		video.muted = estado.silencio;
		actualizarVolumenUI();
	}

	function ponerVolumen(valor, { anunciarCambio = true, guardar = true } = {}) {
		const numero = Number(valor);
		if (!Number.isFinite(numero)) return;
		estado.volumen = Math.min(1, Math.max(0, numero));
		aplicarVolumenVideo();
		if (guardar) guardarVolumen();
		if (anunciarCambio) anunciar(t('vigilia.reproductor.volumen_anuncio', { porcentaje: Math.round(estado.volumen * 100) }));
	}

	function alternarSilencio() {
		estado.silencio = !estado.silencio;
		aplicarVolumenVideo();
		guardarSilencio();
		anunciar(estado.silencio
			? t('vigilia.reproductor.silencio')
			: t('vigilia.reproductor.volumen_anuncio', { porcentaje: Math.round(estado.volumen * 100) }));
	}

	function duracionMs() {
		if (estado.linea && Number.isFinite(estado.linea.duracionMs) && estado.linea.duracionMs > 0) {
			return estado.linea.duracionMs;
		}
		if (estado.sesion && Number.isFinite(Number(estado.sesion.duration_ms)) && Number(estado.sesion.duration_ms) > 0) {
			return Number(estado.sesion.duration_ms);
		}
		if (estado.parte && Number.isFinite(Number(estado.parte.duration_ms)) && Number(estado.parte.duration_ms) > 0) {
			return Number(estado.parte.duration_ms);
		}
		if (estado.item && Number.isFinite(Number(estado.item.duration_ms)) && Number(estado.item.duration_ms) > 0) {
			return Number(estado.item.duration_ms);
		}
		return 0;
	}

	function ahoraMs() {
		if (estado.posicionForzadaMs !== null) return estado.posicionForzadaMs;
		if (estado.linea) {
			const actual = Number(video.currentTime);
			return estado.linea.ahora(Number.isFinite(actual) ? actual : 0);
		}
		const actual = Number(video.currentTime);
		return Number.isFinite(actual) ? actual * 1000 : 0;
	}

	function usaHoras() {
		return duracionMs() >= 3600000;
	}

	function rangosCargados() {
		const buffered = video.buffered;
		if (!buffered) return [];
		if (Array.isArray(buffered)) {
			return buffered.map((rango) => (Array.isArray(rango)
				? [Number(rango[0]), Number(rango[1])]
				: [Number(rango), Number(rango)]));
		}
		const rangos = [];
		const largo = Number(buffered.length) || 0;
		if (typeof buffered.start === 'function' && typeof buffered.end === 'function') {
			for (let i = 0; i < largo; i++) {
				const inicio = Number(buffered.start(i));
				const fin = Number(buffered.end(i));
				if (Number.isFinite(inicio) && Number.isFinite(fin)) rangos.push([inicio, fin]);
			}
		}
		return rangos;
	}

	function actualizarLinea(msForzados) {
		const duracion = duracionMs();
		let posicion = msForzados !== undefined ? msForzados : ahoraMs();
		if (!Number.isFinite(posicion)) posicion = 0;
		posicion = Math.min(Math.max(0, posicion), duracion || posicion);
		const porcentaje = duracion > 0 ? Math.min(100, Math.max(0, (posicion / duracion) * 100)) : 0;
		progresoBarra.style.left = '0%';
		progresoBarra.style.width = `${porcentaje}%`;
		pulgar.style.left = `${porcentaje}%`;
		const base = estado.linea ? estado.linea.base() : 0;
		const enVideo = (posicion - base) / 1000;
		let cargadoFin = null;
		for (const [inicio, fin] of rangosCargados()) {
			if (enVideo >= inicio && enVideo <= fin) {
				cargadoFin = base + fin * 1000;
				break;
			}
		}
		const cargadoPct = cargadoFin !== null && duracion > 0
			? Math.min(100, Math.max(0, (cargadoFin / duracion) * 100))
			: 0;
		cargado.style.width = `${cargadoPct}%`;
		const segundos = Math.max(0, Math.floor(posicion / 1000));
		const duracionSeg = Math.max(0, Math.floor(duracion / 1000));
		lineaEl.setAttribute('aria-valuemax', String(duracionSeg));
		lineaEl.setAttribute('aria-valuenow', String(segundos));
		const conHoras = usaHoras();
		const textoPos = formatearHora(posicion, conHoras);
		const textoDur = formatearHora(duracion, conHoras);
		lineaEl.setAttribute('aria-valuetext', t('vigilia.reproductor.de_tiempo', { pos: textoPos, dur: textoDur }));
		tiempoActual.textContent = textoPos;
		tiempoTotal.textContent = textoDur;
	}

	function actualizarBotonPlay() {
		const pausado = !estado.enReproduccion;
		btnPlay.setAttribute('aria-label', pausado
			? t('vigilia.reproductor.reproducir')
			: t('vigilia.reproductor.pausa'));
		btnPlay.title = pausado
			? t('vigilia.reproductor.reproducir_titulo')
			: t('vigilia.reproductor.pausa_titulo');
		btnPlay.innerHTML = pausado ? ICONO_PLAY : ICONO_PAUSA;
	}

	function mostrarCarga(mostrar) {
		carga.hidden = !mostrar;
		if (mostrar) {
			grande.hidden = true;
		} else if (!estado.enReproduccion) {
			grande.hidden = false;
		}
	}

	function limpiarTarjeta() {
		if (estado.tarjetaActual) {
			if (estado.tarjetaActual.nodo && typeof estado.tarjetaActual.nodo.remove === 'function') {
				estado.tarjetaActual.nodo.remove();
			}
			estado.tarjetaActual = null;
		}
		flotante.replaceChildren();
	}

	function cancelarOcultar() {
		if (estado.temporizadorOcultar !== null) {
			clearTimeout(estado.temporizadorOcultar);
			estado.temporizadorOcultar = null;
		}
	}

	function mostrarControles() {
		raiz.classList.remove('controles-ocultos');
		cancelarOcultar();
	}

	function programarOcultarControles() {
		if (estado.destruido) return;
		cancelarOcultar();
		if (!estado.enReproduccion || estado.menuAbierto || estado.tarjetaActual) return;
		estado.temporizadorOcultar = setTimeout(() => {
			estado.temporizadorOcultar = null;
			if (estado.destruido || !estado.enReproduccion || estado.menuAbierto || estado.tarjetaActual) return;
			raiz.classList.add('controles-ocultos');
		}, OCULTAR_CONTROLES_MS);
		if (estado.temporizadorOcultar && typeof estado.temporizadorOcultar.unref === 'function') {
			estado.temporizadorOcultar.unref();
		}
	}

	function mostrarTarjeta(nodo, tipo) {
		limpiarTarjeta();
		estado.tarjetaActual = { nodo, tipo };
		flotante.appendChild(nodo);
		inf.hidden = true;
		mostrarControles();
	}

	function estaPantallaCompleta() {
		return Boolean(documento && documento.fullscreenElement === raiz);
	}

	function actualizarBotonPantalla() {
		const completa = estaPantallaCompleta();
		btnPantalla.setAttribute('aria-label', completa
			? t('vigilia.reproductor.salir_pantalla_completa')
			: t('vigilia.reproductor.pantalla_completa'));
		btnPantalla.title = completa
			? t('vigilia.reproductor.salir_pantalla_completa_titulo')
			: t('vigilia.reproductor.pantalla_completa_titulo');
	}

	function alternarPantallaCompleta() {
		if (estaPantallaCompleta()) {
			if (typeof documento.exitFullscreen === 'function') {
				const p = documento.exitFullscreen();
				if (p && typeof p.catch === 'function') p.catch(() => {});
			}
		} else if (typeof raiz.requestFullscreen === 'function') {
			const p = raiz.requestFullscreen();
			if (p && typeof p.catch === 'function') p.catch(() => {});
		}
		actualizarBotonPantalla();
	}

	function reproducir() {
		if (estado.destruido) return;
		if (estado.tarjetaActual && estado.tarjetaActual.tipo === 'error') return;
		estado.enReproduccion = true;
		estado.enFinReinicio = false;
		if (grande) grande.innerHTML = ICONO_PLAY;
		if (typeof video.play === 'function') {
			const p = video.play();
			if (p && typeof p.catch === 'function') {
				p.catch(() => {
					if (estado.destruido) return;
					estado.enReproduccion = false;
					actualizarBotonPlay();
					mostrarCarga(false);
					grande.hidden = false;
				});
			}
		}
		actualizarBotonPlay();
		programarOcultarControles();
	}

	function pausar() {
		estado.enReproduccion = false;
		if (typeof video.pause === 'function') video.pause();
		actualizarBotonPlay();
		mostrarCarga(false);
		grande.hidden = false;
		cancelarOcultar();
		mostrarControles();
	}

	function alternarReproduccion() {
		if (estado.enReproduccion) pausar();
		else reproducir();
	}

	function volver() {
		if (estado.destruido) return;
		let hist = null;
		try {
			hist = (documento && documento.defaultView && documento.defaultView.history)
				|| globalThis.history
				|| null;
		} catch {
			hist = null;
		}
		const indice = hist && hist.state && Number.isInteger(hist.state.indice) ? hist.state.indice : 0;
		if (hist && indice > 0 && typeof hist.back === 'function') {
			hist.back();
			return;
		}
		ctx.navegar(rutaElemento((estado.item && estado.item.id) || ctx.idRuta));
	}

	function saltarA(destinoMs) {
		if (!estado.linea) return;
		const estabaReproduciendo = estado.enReproduccion;
		const resultado = estado.linea.saltar(destinoMs, rangosCargados());
		if (resultado.tipo === 'local') {
			estado.posicionForzadaMs = null;
			video.currentTime = resultado.currentTime;
			const mostrado = estado.linea.base() + resultado.currentTime * 1000;
			actualizarLinea(mostrado);
			anunciar(formatearHora(mostrado, usaHoras()));
			return;
		}
		estado.posicionForzadaMs = resultado.startMs;
		estado.inicioPendienteMs = null;
		mostrarCarga(true);
		actualizarLinea(resultado.startMs);
		if (estado.modoActual === 'remux') {
			video.src = `${estado.urlSesion}?start_ms=${resultado.startMs}`;
			if (estabaReproduciendo) reproducir();
		}
		if (estado.pistaSubtitulo) ctx.ponerCuesSubtitulo();
		anunciar(formatearHora(resultado.startMs, usaHoras()));
	}

	function posicionDePuntero(evento) {
		const duracion = duracionMs();
		if (!(duracion > 0)) return null;
		if (typeof lineaEl.getBoundingClientRect !== 'function') return null;
		const rect = lineaEl.getBoundingClientRect();
		if (!rect || !(rect.width > 0)) return null;
		const x = Number(evento && evento.clientX ? evento.clientX : 0) - Number(rect.left || 0);
		const ratio = Math.min(1, Math.max(0, x / rect.width));
		return { ratio, ms: ratio * duracion };
	}

	function mostrarAyudaHora(ratio, ms) {
		ayudaHora.hidden = false;
		ayudaHora.textContent = formatearHora(ms, usaHoras());
		const porcentaje = Math.round(Math.min(1, Math.max(0, ratio)) * 10000) / 100;
		ayudaHora.style.left = `${porcentaje}%`;
	}

	function actualizarArrastre(posicion) {
		estado.arrastreMs = posicion.ms;
		estado.arrastreRatio = posicion.ratio;
		actualizarLinea(posicion.ms);
		mostrarAyudaHora(posicion.ratio, posicion.ms);
	}

	function onPointerDownLinea(evento) {
		if (estado.destruido || !estado.linea) return;
		const posicion = posicionDePuntero(evento);
		if (!posicion) return;
		if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
		estado.arrastrando = true;
		lineaEl.classList.add('arrastrando');
		if (evento && evento.pointerId !== undefined && typeof lineaEl.setPointerCapture === 'function') {
			lineaEl.setPointerCapture(evento.pointerId);
		}
		actualizarArrastre(posicion);
	}

	function onPointerMoveLinea(evento) {
		if (estado.destruido || !estado.linea) return;
		const posicion = posicionDePuntero(evento);
		if (!posicion) return;
		if (estado.arrastrando) {
			if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
			actualizarArrastre(posicion);
		} else {
			mostrarAyudaHora(posicion.ratio, posicion.ms);
		}
	}

	function onPointerUpLinea(evento) {
		if (!estado.arrastrando) return;
		estado.arrastrando = false;
		lineaEl.classList.remove('arrastrando');
		if (evento && evento.pointerId !== undefined && typeof lineaEl.releasePointerCapture === 'function') {
			lineaEl.releasePointerCapture(evento.pointerId);
		}
		if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
		const posicion = posicionDePuntero(evento)
			|| { ratio: estado.arrastreRatio, ms: estado.arrastreMs };
		if (!posicion || !Number.isFinite(posicion.ms)) return;
		actualizarArrastre(posicion);
		saltarA(posicion.ms);
	}

	function onPointerCancelLinea(evento) {
		if (!estado.arrastrando) return;
		estado.arrastrando = false;
		lineaEl.classList.remove('arrastrando');
		if (evento && evento.pointerId !== undefined && typeof lineaEl.releasePointerCapture === 'function') {
			lineaEl.releasePointerCapture(evento.pointerId);
		}
		ayudaHora.hidden = true;
	}

	function onPointerLeaveLinea() {
		if (!estado.arrastrando) ayudaHora.hidden = true;
	}

	function onLineaKeydown(evento) {
		if (estado.destruido) return;
		if (estado.tarjetaActual && estado.tarjetaActual.tipo === 'error') return;
		if (estado.menuAbierto) {
			if (evento.key === 'Escape') {
				evento.preventDefault();
				ctx.cerrarMenu(true);
			}
			return;
		}
		const key = evento.key;
		const duracion = duracionMs();
		let destino = null;
		if (key === 'ArrowLeft') destino = ahoraMs() - PASO_SALTO_S * 1000;
		else if (key === 'ArrowRight') destino = ahoraMs() + PASO_SALTO_S * 1000;
		else if (key === 'Home') destino = 0;
		else if (key === 'End') destino = Math.max(0, duracion - 1000);
		else if (key === 'PageUp') destino = ahoraMs() + 60000;
		else if (key === 'PageDown') destino = ahoraMs() - 60000;
		if (destino === null) return;
		evento.preventDefault();
		if (typeof evento.stopPropagation === 'function') evento.stopPropagation();
		mostrarControles();
		saltarA(destino);
	}

	function manejarEscape(evento) {
		evento.preventDefault();
		if (estaPantallaCompleta()) alternarPantallaCompleta();
		else volver();
	}

	function onKeydown(evento) {
		if (estado.destruido) return;
		const key = evento.key;
		if (estado.menuAbierto) {
			if (key === 'Escape') {
				evento.preventDefault();
				ctx.cerrarMenu(true);
			}
			return;
		}
		if (estado.tarjetaActual && estado.tarjetaActual.tipo === 'error') {
			if (key === 'Escape') manejarEscape(evento);
			return;
		}
		if (estado.tarjetaActual && estado.tarjetaActual.tipo === 'dialogo') {
			if (key === 'Escape') {
				evento.preventDefault();
				volver();
			}
			return;
		}
		if (estado.tarjetaActual && estado.tarjetaActual.tipo === 'next' && key === 'Escape') {
			evento.preventDefault();
			ctx.cerrarSiguiente();
			return;
		}
		mostrarControles();
		const objetivo = evento.target;
		const esBoton = objetivo && (
			objetivo.tagName === 'BUTTON'
			|| objetivo.tagName === 'INPUT'
			|| objetivo.tagName === 'SELECT'
			|| objetivo.tagName === 'TEXTAREA'
		);
		const enVolumen = objetivo === volumenEl;
		const enLinea = objetivo === lineaEl;
		if (key === 'Escape') {
			manejarEscape(evento);
			return;
		}
		if (key === ' ' || key === 'Spacebar') {
			if (esBoton) return;
			evento.preventDefault();
			alternarReproduccion();
			return;
		}
		if (key === 'k' || key === 'K') {
			evento.preventDefault();
			alternarReproduccion();
			return;
		}
		if (key === 'ArrowLeft') {
			if (enVolumen || enLinea) return;
			evento.preventDefault();
			saltarA(ahoraMs() - PASO_SALTO_S * 1000);
			return;
		}
		if (key === 'ArrowRight') {
			if (enVolumen || enLinea) return;
			evento.preventDefault();
			saltarA(ahoraMs() + PASO_SALTO_S * 1000);
			return;
		}
		if (key === 'ArrowUp') {
			if (enVolumen || enLinea) return;
			evento.preventDefault();
			ponerVolumen(estado.volumen + PASO_VOLUMEN);
			return;
		}
		if (key === 'ArrowDown') {
			if (enVolumen || enLinea) return;
			evento.preventDefault();
			ponerVolumen(estado.volumen - PASO_VOLUMEN);
			return;
		}
		if (key === 'm' || key === 'M') {
			evento.preventDefault();
			alternarSilencio();
			return;
		}
		if (key === 'f' || key === 'F') {
			evento.preventDefault();
			alternarPantallaCompleta();
			return;
		}
		if (key === 'c' || key === 'C') {
			evento.preventDefault();
			ctx.alternarSubtitulos();
		}
	}

	function modoLabel(modo) {
		return NOMBRE_MODO[modo] ? t(NOMBRE_MODO[modo]) : String(modo || '');
	}

	function pintarModo(modo) {
		const nombre = modoLabel(modo);
		zonaModo.hidden = false;
		modoBoton.hidden = false;
		modoEt.textContent = nombre;
		modoBoton.setAttribute('aria-label', t('vigilia.reproductor.modo_aria', { nombre }));
		if (estado.modoActual !== modo) anunciar(t('vigilia.reproductor.modo_aria', { nombre }));
		estado.modoActual = modo;
		modoEt.classList.toggle('modo-direct', modo === 'direct');
		modoEt.classList.toggle('modo-remux', modo === 'remux');
		modoEt.classList.toggle('modo-plex', modo === 'transcode');
	}

	function pintarCabeceraTitulo(datos) {
		const subtitulo = String(datos.subtitle || '');
		const partes = subtitulo.split(' · ').filter(Boolean);
		const esEpisodio = Boolean(datos.next)
			|| partes.some((parte) => /^T\d+$/.test(parte));
		if (esEpisodio && partes.length) {
			const serie = partes[0];
			const temporada = partes.find((parte) => /^T\d+$/.test(parte)) || '';
			const episodio = partes.find((parte) => /^E\d+$/.test(parte)) || '';
			const tituloEp = datos.title || '';
			tituloEl.textContent = serie;
			subtituloEl.textContent = [temporada, episodio, tituloEp].filter(Boolean).join(' · ') || temporada;
		} else {
			tituloEl.textContent = datos.title || '';
			subtituloEl.textContent = subtitulo;
		}
		tituloEl.title = tituloEl.textContent;
		subtituloEl.title = subtituloEl.textContent;
		const nombreRaiz = tituloEl.textContent || datos.title || t('vigilia.reproductor.video_fallback');
		raiz.setAttribute('aria-label', t('vigilia.reproductor.reproductor_aria', { nombre: nombreRaiz }));
		if (documento) documento.title = `${nombreRaiz} · lauds`;
	}

	// Oyentes de los controles.
	ctx.oir(btnVolver, 'click', volver);
	ctx.oir(btnPlay, 'click', alternarReproduccion);
	ctx.oir(btnAtras10, 'click', () => saltarA(ahoraMs() - PASO_SALTO_S * 1000));
	ctx.oir(btnAdelante10, 'click', () => saltarA(ahoraMs() + PASO_SALTO_S * 1000));
	ctx.oir(btnSilencio, 'click', alternarSilencio);
	ctx.oir(volumenEl, 'input', (evento) => {
		const valor = evento && evento.target && evento.target.value !== undefined
			? evento.target.value
			: volumenEl.value;
		ponerVolumen(Number(valor) / 100);
	});
	ctx.oir(btnPantalla, 'click', alternarPantallaCompleta);
	ctx.oir(grande, 'click', () => {
		if (estado.enFinReinicio) {
			estado.enFinReinicio = false;
			grande.innerHTML = ICONO_PLAY;
			saltarA(0);
			reproducir();
		} else {
			reproducir();
		}
	});
	ctx.oir(lineaEl, 'keydown', onLineaKeydown);
	ctx.oir(lineaEl, 'pointerdown', onPointerDownLinea);
	ctx.oir(lineaEl, 'pointermove', onPointerMoveLinea);
	ctx.oir(lineaEl, 'pointerup', onPointerUpLinea);
	ctx.oir(lineaEl, 'pointercancel', onPointerCancelLinea);
	ctx.oir(lineaEl, 'pointerleave', onPointerLeaveLinea);
	ctx.oir(raiz, 'keydown', onKeydown);
	ctx.oir(raiz, 'mousemove', mostrarControles);
	ctx.oir(raiz, 'pointermove', mostrarControles);
	ctx.oir(documento, 'fullscreenchange', actualizarBotonPantalla);
	ctx.oir(video, 'click', () => {
		if (!estado.menuAbierto) alternarReproduccion();
	});
	ctx.oir(video, 'dblclick', alternarPantallaCompleta);

	const controles = {
		raiz,
		video,
		capa,
		sup,
		btnVolver,
		tituloEl,
		subtituloEl,
		zonaModo,
		modoBoton,
		modoEt,
		centro,
		carga,
		grande,
		inf,
		lineaEl,
		progresoBarra,
		pulgar,
		ayudaHora,
		botones,
		btnPlay,
		btnAtras10,
		btnAdelante10,
		btnSilencio,
		volumenEl,
		tiempoEl,
		tiempoActual,
		tiempoTotal,
		derecha,
		btnAudio,
		btnSubtitulos,
		btnPantalla,
		flotante,
		anuncio,
		anunciar,
		leerVolumen,
		leerSilencio,
		guardarVolumen,
		guardarSilencio,
		actualizarVolumenUI,
		aplicarVolumenVideo,
		ponerVolumen,
		alternarSilencio,
		duracionMs,
		ahoraMs,
		usaHoras,
		rangosCargados,
		actualizarLinea,
		actualizarBotonPlay,
		mostrarCarga,
		limpiarTarjeta,
		cancelarOcultar,
		mostrarControles,
		programarOcultarControles,
		mostrarTarjeta,
		estaPantallaCompleta,
		actualizarBotonPantalla,
		alternarPantallaCompleta,
		reproducir,
		pausar,
		alternarReproduccion,
		volver,
		saltarA,
		pintarModo,
		pintarCabeceraTitulo,
	};
	estado.volumen = leerVolumen();
	estado.silencio = leerSilencio();
	return controles;
}
