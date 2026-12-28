// Menús de audio y subtítulos del reproductor.
import { ICONO_CHECK, crear } from './util.js';

const IDIOMAS = {
	spa: 'vigilia.idioma.es', es: 'vigilia.idioma.es', esp: 'vigilia.idioma.es',
	eng: 'vigilia.idioma.en', en: 'vigilia.idioma.en',
	fra: 'vigilia.idioma.fr', fre: 'vigilia.idioma.fr', fr: 'vigilia.idioma.fr',
	deu: 'vigilia.idioma.de', ger: 'vigilia.idioma.de', de: 'vigilia.idioma.de',
	ita: 'vigilia.idioma.it', it: 'vigilia.idioma.it',
	por: 'vigilia.idioma.pt', pt: 'vigilia.idioma.pt',
	rus: 'vigilia.idioma.ru', ru: 'vigilia.idioma.ru',
	jpn: 'vigilia.idioma.ja', ja: 'vigilia.idioma.ja',
	zho: 'vigilia.idioma.zh', chi: 'vigilia.idioma.zh',
	kor: 'vigilia.idioma.ko', ko: 'vigilia.idioma.ko',
	ara: 'vigilia.idioma.ar', nld: 'vigilia.idioma.nl', dut: 'vigilia.idioma.nl',
	swe: 'vigilia.idioma.sv', dan: 'vigilia.idioma.da', fin: 'vigilia.idioma.fi', pol: 'vigilia.idioma.pl',
	cat: 'vigilia.idioma.ca', ell: 'vigilia.idioma.el', gre: 'vigilia.idioma.el', heb: 'vigilia.idioma.he',
	tur: 'vigilia.idioma.tr', ces: 'vigilia.idioma.cs', cze: 'vigilia.idioma.cs', hun: 'vigilia.idioma.hu',
	ron: 'vigilia.idioma.ro', rum: 'vigilia.idioma.ro',
};

const CODECS = {
	eac3: 'E-AC3', ac3: 'AC3', aac: 'AAC', dca: 'DTS', truehd: 'TrueHD',
	flac: 'FLAC', mp3: 'MP3', opus: 'OPUS', vorbis: 'VORBIS',
	srt: 'SRT', subrip: 'SRT', ass: 'ASS', ssa: 'SSA', pgs: 'PGS',
	hdmv_pgs_subtitle: 'PGS', vobsub: 'VobSub', dvd_subtitle: 'VobSub',
	mov_text: 'MOV_TEXT', webvtt: 'WebVTT',
};

function nombreIdioma(codigo, indice, t) {
	const clave = String(codigo || '').toLowerCase();
	return IDIOMAS[clave] ? t(IDIOMAS[clave]) : t('vigilia.reproductor.pista', { n: indice + 1 });
}

function nombreCodec(codec) {
	const clave = String(codec || '').toLowerCase();
	return CODECS[clave] || String(codec || '').toUpperCase();
}

function canalesTexto(canales) {
	const numero = Number(canales);
	if (!Number.isFinite(numero) || numero <= 0) return '';
	if (numero === 1) return '1.0';
	if (numero === 2) return '2.0';
	if (numero === 3) return '2.1';
	if (numero === 6) return '5.1';
	if (numero === 8) return '7.1';
	return String(numero);
}

function nombreAudio(stream, indice, t) {
	if (!stream) return t('vigilia.reproductor.sin_audio');
	let nombre = nombreIdioma(stream.language, indice, t);
	if (stream.title) nombre += ` · ${stream.title}`;
	return nombre;
}

function detalleAudio(stream) {
	if (!stream) return '';
	return [nombreCodec(stream.codec), canalesTexto(stream.channels)].filter(Boolean).join(' ');
}

function nombreSubtitulo(stream, indice, t) {
	if (!stream) return t('vigilia.reproductor.desactivados');
	let nombre = nombreIdioma(stream.language, indice, t);
	if (stream.title) nombre += ` · ${stream.title}`;
	if (stream.forced) nombre += t('vigilia.reproductor.forzados');
	return nombre;
}

function detalleSubtitulo(stream) {
	if (!stream) return { formato: '', imagen: false };
	return { formato: nombreCodec(stream.codec), imagen: stream.kind === 'image' };
}

export function crearMenus(ctx) {
	const { documento } = ctx;
	const t = typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);
	const estado = ctx.estado;

	function cerrarMenu(devolverFoco = true) {
		if (!estado.menuAbierto) return false;
		const { nodo, boton } = estado.menuAbierto;
		estado.menuAbierto = null;
		if (nodo && typeof nodo.remove === 'function') nodo.remove();
		if (boton) boton.setAttribute('aria-expanded', 'false');
		if (devolverFoco && boton && typeof boton.focus === 'function') boton.focus();
		return true;
	}

	function construirItemMenu({ texto, detalle, imagenTexto, marcado, etiqueta, alElegir }) {
		const boton = crear(documento, 'button', 'menu-item');
		boton.type = 'button';
		boton.setAttribute('role', 'menuitemradio');
		boton.setAttribute('aria-checked', marcado ? 'true' : 'false');
		boton.setAttribute('tabindex', '-1');
		const nombre = crear(documento, 'span', 'rep-menu-nombre', texto);
		boton.appendChild(nombre);
		if (detalle) boton.appendChild(crear(documento, 'span', 'rep-menu-det num', detalle));
		if (imagenTexto) boton.appendChild(crear(documento, 'span', 'rep-menu-imagen', imagenTexto));
		const check = crear(documento, 'span', 'menu-check');
		check.innerHTML = ICONO_CHECK;
		boton.appendChild(check);
		if (etiqueta) boton.setAttribute('aria-label', etiqueta);
		boton.addEventListener('click', () => {
			cerrarMenu(false);
			alElegir();
		});
		return boton;
	}

	function refrescarMenuAbierto() {
		if (!estado.menuAbierto) return;
		const tipo = estado.menuAbierto.tipo;
		if (tipo === 'audio') abrirMenuAudio();
		else if (tipo === 'subtitulos') abrirMenuSubtitulos();
	}

	function abrirMenu(tipo, boton, cabecera, items) {
		cerrarMenu(false);
		const menu = crear(documento, 'div', 'rep-menu');
		menu.setAttribute('role', 'menu');
		const cab = crear(documento, 'div', 'rep-menu-cab');
		cab.appendChild(crear(documento, 'span', 'rotulo', cabecera));
		menu.appendChild(cab);
		for (const item of items) {
			if (item === 'separador') menu.appendChild(crear(documento, 'div', 'menu-sep'));
			else menu.appendChild(item);
		}
		ctx.derecha.appendChild(menu);
		boton.setAttribute('aria-expanded', 'true');
		estado.menuAbierto = { tipo, nodo: menu, boton };
		const enfocables = items.filter((item) => item !== 'separador');
		const seleccionado = enfocables.find((item) => item.getAttribute('aria-checked') === 'true') || enfocables[0];
		if (seleccionado) {
			seleccionado.setAttribute('tabindex', '0');
			seleccionado.focus();
		}
		const mover = (indice) => {
			if (!enfocables.length) return;
			const siguiente = enfocables[(indice + enfocables.length) % enfocables.length];
			enfocables.forEach((item) => item.setAttribute('tabindex', '-1'));
			siguiente.setAttribute('tabindex', '0');
			siguiente.focus();
		};
		const indiceDe = (elemento) => Math.max(0, enfocables.indexOf(elemento));
		menu.addEventListener('keydown', (evento) => {
			const { key } = evento;
			if (key === 'Escape') {
				evento.preventDefault();
				cerrarMenu(true);
			} else if (key === 'ArrowDown') {
				evento.preventDefault();
				mover(indiceDe(evento.target) + 1);
			} else if (key === 'ArrowUp') {
				evento.preventDefault();
				mover(indiceDe(evento.target) - 1);
			} else if (key === 'Home') {
				evento.preventDefault();
				mover(0);
			} else if (key === 'End') {
				evento.preventDefault();
				mover(enfocables.length - 1);
			} else if (key === 'Enter' || key === ' ') {
				if (evento.target && typeof evento.target.click === 'function') {
					evento.preventDefault();
					evento.target.click();
				}
			}
		});
		return menu;
	}

	function abrirMenuAudio() {
		if (!estado.parte) return;
		const pistas = Array.isArray(estado.parte.audio) ? estado.parte.audio : [];
		const items = pistas.map((stream, indice) => {
			const detalle = detalleAudio(stream);
			const base = nombreAudio(stream, indice, t);
			const etiqueta = detalle ? `${base}, ${detalle}` : base;
			return construirItemMenu({
				texto: base,
				detalle,
				marcado: !!(estado.audioElegido && estado.audioElegido.id === stream.id),
				etiqueta,
				alElegir: () => {
					if (estado.audioElegido && estado.audioElegido.id === stream.id) return;
					cambiarAudio(stream);
				},
			});
		});
		abrirMenu('audio', ctx.btnAudio, t('vigilia.reproductor.menu.audio'), items);
		actualizarBotonAudio();
	}

	function abrirMenuSubtitulos() {
		if (!estado.parte) return;
		const pistas = Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
		const items = [];
		items.push(construirItemMenu({
			texto: t('vigilia.reproductor.desactivados_mayus'),
			marcado: !estado.subtituloElegido,
			alElegir: () => {
				if (!estado.subtituloElegido) return;
				cambiarSubtitulo(null);
			},
		}));
		if (estado.cargandoSubtitulos) {
			items.push(crear(documento, 'div', 'menu-item rep-menu-cargando', t('vigilia.reproductor.cargando_subtitulos')));
		}
		if (pistas.length) items.push('separador');
		pistas.forEach((stream, indice) => {
			const detalle = detalleSubtitulo(stream);
			const base = nombreSubtitulo(stream, indice, t);
			let etiqueta = base;
			if (detalle.formato) etiqueta += `, ${detalle.formato}`;
			if (detalle.imagen) etiqueta += t('vigilia.reproductor.se_convierte_aria');
			items.push(construirItemMenu({
				texto: base,
				detalle: detalle.formato,
				imagenTexto: detalle.imagen ? t('vigilia.reproductor.se_convierte') : '',
				marcado: !!(estado.subtituloElegido && estado.subtituloElegido.id === stream.id),
				etiqueta,
				alElegir: () => {
					if (estado.subtituloElegido && estado.subtituloElegido.id === stream.id) return;
					estado.ultimoSubtituloElegido = stream;
					cambiarSubtitulo(stream);
				},
			}));
		});
		abrirMenu('subtitulos', ctx.btnSubtitulos, t('vigilia.reproductor.menu.subtitulos'), items);
		actualizarBotonSubtitulos();
	}

	function actualizarBotonAudio() {
		if (!estado.parte) return;
		const pistas = Array.isArray(estado.parte.audio) ? estado.parte.audio : [];
		const indice = estado.audioElegido ? pistas.indexOf(estado.audioElegido) : -1;
		const etiqueta = estado.audioElegido
			? nombreAudio(estado.audioElegido, indice >= 0 ? indice : 0, t)
			: t('vigilia.reproductor.sin_audio');
		const detalle = detalleAudio(estado.audioElegido);
		ctx.btnAudio.setAttribute(
			'aria-label',
			detalle
				? t('vigilia.reproductor.audio_aria_detalle', { etiqueta, detalle })
				: t('vigilia.reproductor.audio_aria', { etiqueta }),
		);
		ctx.btnAudio.title = t('vigilia.reproductor.audio_aria', { etiqueta });
		ctx.btnAudio.disabled = pistas.length <= 1;
	}

	function actualizarBotonSubtitulos() {
		if (!estado.parte) return;
		const pistas = Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
		let etiqueta = t('vigilia.reproductor.desactivados_min');
		if (estado.subtituloElegido) {
			const indice = pistas.indexOf(estado.subtituloElegido);
			etiqueta = nombreSubtitulo(estado.subtituloElegido, indice >= 0 ? indice : 0, t);
		}
		ctx.btnSubtitulos.setAttribute('aria-label', t('vigilia.reproductor.subtitulos_aria', { etiqueta }));
		ctx.btnSubtitulos.title = pistas.length
			? t('vigilia.reproductor.subtitulos_titulo')
			: t('vigilia.reproductor.sin_subtitulos');
		ctx.btnSubtitulos.disabled = pistas.length === 0;
		ctx.btnSubtitulos.classList.toggle('activo', !!estado.subtituloElegido);
	}

	function anunciarSubtitulo() {
		if (!estado.subtituloElegido) {
			ctx.anunciar(t('vigilia.reproductor.subtitulos_desactivados'));
			return;
		}
		const pistas = estado.parte && Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
		const indice = pistas.indexOf(estado.subtituloElegido);
		ctx.anunciar(t('vigilia.reproductor.subtitulos_announce', {
			nombre: nombreSubtitulo(estado.subtituloElegido, indice >= 0 ? indice : 0, t),
		}));
	}

	function cambiarAudio(stream) {
		if (estado.destruido || !estado.parte) return;
		const posicion = ctx.ahoraMs();
		estado.audioElegido = stream;
		actualizarBotonAudio();
		const indice = (estado.parte.audio || []).indexOf(stream);
		ctx.anunciar(detalleAudio(stream)
			? t('vigilia.reproductor.audio_aria_detalle', {
				etiqueta: nombreAudio(stream, indice >= 0 ? indice : 0, t),
				detalle: detalleAudio(stream),
			})
			: t('vigilia.reproductor.audio_aria', {
				etiqueta: nombreAudio(stream, indice >= 0 ? indice : 0, t),
			}));
		return ctx.iniciarSesion({ desdeMs: posicion });
	}

	function cambiarSubtitulo(nuevo) {
		if (estado.destruido || !estado.parte) return;
		if (nuevo && estado.subtituloElegido && nuevo.id === estado.subtituloElegido.id) return;
		const posicion = ctx.ahoraMs();
		const puedeMostrarLocal = Boolean(
			nuevo
			&& estado.pistaSubtitulo
			&& estado.subtituloCargadoId
			&& nuevo.id === estado.subtituloCargadoId
			&& estado.subtituloDeSesionId === nuevo.id,
		);
		if (puedeMostrarLocal) {
			estado.subtituloElegido = nuevo;
			estado.pistaSubtitulo.mode = 'showing';
			actualizarBotonSubtitulos();
			anunciarSubtitulo();
			return;
		}
		const puedeOcultarLocal = Boolean(
			!nuevo
			&& estado.subtituloElegido
			&& estado.pistaSubtitulo
			&& estado.subtituloCargadoId
			&& estado.subtituloElegido.id === estado.subtituloCargadoId
			&& estado.subtituloDeSesionId === estado.subtituloElegido.id,
		);
		if (puedeOcultarLocal) {
			estado.pistaSubtitulo.mode = 'hidden';
			estado.subtituloElegido = null;
			actualizarBotonSubtitulos();
			anunciarSubtitulo();
			return;
		}
		estado.subtituloElegido = nuevo;
		if (nuevo) estado.ultimoSubtituloElegido = nuevo;
		actualizarBotonSubtitulos();
		anunciarSubtitulo();
		return ctx.iniciarSesion({ desdeMs: posicion });
	}

	function alternarSubtitulos() {
		if (!estado.parte) return;
		const pistas = Array.isArray(estado.parte.subtitles) ? estado.parte.subtitles : [];
		if (!pistas.length) {
			ctx.anunciar(t('vigilia.reproductor.sin_subtitulos'));
			return;
		}
		if (estado.subtituloElegido) {
			estado.ultimoSubtituloElegido = estado.subtituloElegido;
			cambiarSubtitulo(null);
			return;
		}
		let candidato = estado.ultimoSubtituloElegido
			? pistas.find((pista) => pista.id === estado.ultimoSubtituloElegido.id)
			: null;
		if (!candidato) {
			candidato = pistas.find((pista) => /^(spa|es|esp)$/i.test(String(pista.language || ''))) || pistas[0];
		}
		estado.ultimoSubtituloElegido = candidato;
		cambiarSubtitulo(candidato);
	}

	ctx.oir(ctx.btnAudio, 'click', () => {
		if (estado.menuAbierto && estado.menuAbierto.tipo === 'audio') cerrarMenu(true);
		else abrirMenuAudio();
	});
	ctx.oir(ctx.btnSubtitulos, 'click', () => {
		if (estado.menuAbierto && estado.menuAbierto.tipo === 'subtitulos') cerrarMenu(true);
		else abrirMenuSubtitulos();
	});
	ctx.oir(documento, 'click', (evento) => {
		if (!estado.menuAbierto) return;
		const objetivo = evento && evento.target;
		if (!objetivo) return;
		if (estado.menuAbierto.nodo && estado.menuAbierto.nodo.contains && estado.menuAbierto.nodo.contains(objetivo)) return;
		if (estado.menuAbierto.boton && estado.menuAbierto.boton.contains && estado.menuAbierto.boton.contains(objetivo)) return;
		if (objetivo === estado.menuAbierto.boton) return;
		cerrarMenu(false);
	});

	return {
		cerrarMenu,
		refrescarMenuAbierto,
		abrirMenuAudio,
		abrirMenuSubtitulos,
		actualizarBotonAudio,
		actualizarBotonSubtitulos,
		cambiarAudio,
		cambiarSubtitulo,
		alternarSubtitulos,
	};
}
