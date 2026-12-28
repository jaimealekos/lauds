// Comparación de copias duplicadas y diálogo de borrado en dos pasos.
import {
	copiarAlPortapapeles,
	intentar,
	notificar,
	peticionJson,
	crearPanelCarga,
	crearVacio,
	formatearDecimal,
} from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { rutaElemento } from '../rutas.js';

const ICONOS = {
	copiar: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="8" y="8" width="11" height="12" rx="1.5" stroke="currentColor" stroke-width="1.8"/><path d="M5 16V5a1 1 0 0 1 1-1h9" stroke="currentColor" stroke-width="1.8" stroke-linecap="round"/></svg>',
	papelera: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	visto: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	spinner: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>',
};

const IDIOMAS = {
	spa: 'biblioteca.idioma.es',
	es: 'biblioteca.idioma.es',
	'es-es': 'biblioteca.idioma.es',
	'es-419': 'biblioteca.idioma.es',
	'es-mx': 'biblioteca.idioma.es',
	spanish: 'biblioteca.idioma.es',
	'español': 'biblioteca.idioma.es',
	espanol: 'biblioteca.idioma.es',
	castellano: 'biblioteca.idioma.es',
	eng: 'biblioteca.idioma.en',
	en: 'biblioteca.idioma.en',
	english: 'biblioteca.idioma.en',
	fre: 'biblioteca.idioma.fr',
	fra: 'biblioteca.idioma.fr',
	fr: 'biblioteca.idioma.fr',
	french: 'biblioteca.idioma.fr',
	ger: 'biblioteca.idioma.de',
	deu: 'biblioteca.idioma.de',
	de: 'biblioteca.idioma.de',
	german: 'biblioteca.idioma.de',
	ita: 'biblioteca.idioma.it',
	it: 'biblioteca.idioma.it',
	por: 'biblioteca.idioma.pt',
	pt: 'biblioteca.idioma.pt',
	jpn: 'biblioteca.idioma.ja',
	ja: 'biblioteca.idioma.ja',
	kor: 'biblioteca.idioma.ko',
	ko: 'biblioteca.idioma.ko',
	chi: 'biblioteca.idioma.zh',
	zho: 'biblioteca.idioma.zh',
	zh: 'biblioteca.idioma.zh',
	rus: 'biblioteca.idioma.ru',
	ru: 'biblioteca.idioma.ru',
	ara: 'biblioteca.idioma.ar',
	ar: 'biblioteca.idioma.ar',
	cat: 'biblioteca.idioma.ca',
	ca: 'biblioteca.idioma.ca',
	eus: 'biblioteca.idioma.eu',
	baq: 'biblioteca.idioma.eu',
	glg: 'biblioteca.idioma.gl',
	gl: 'biblioteca.idioma.gl',
	swe: 'biblioteca.idioma.sv',
	sv: 'biblioteca.idioma.sv',
	nor: 'biblioteca.idioma.no',
	no: 'biblioteca.idioma.no',
	dan: 'biblioteca.idioma.da',
	da: 'biblioteca.idioma.da',
	fin: 'biblioteca.idioma.fi',
	fi: 'biblioteca.idioma.fi',
	pol: 'biblioteca.idioma.pl',
	pl: 'biblioteca.idioma.pl',
	nld: 'biblioteca.idioma.nl',
	dut: 'biblioteca.idioma.nl',
	nl: 'biblioteca.idioma.nl',
	tur: 'biblioteca.idioma.tr',
	tr: 'biblioteca.idioma.tr',
	hin: 'biblioteca.idioma.hi',
	hi: 'biblioteca.idioma.hi',
	ces: 'biblioteca.idioma.cs',
	cze: 'biblioteca.idioma.cs',
	cs: 'biblioteca.idioma.cs',
	ell: 'biblioteca.idioma.el',
	gre: 'biblioteca.idioma.el',
	el: 'biblioteca.idioma.el',
	hun: 'biblioteca.idioma.hu',
	hu: 'biblioteca.idioma.hu',
	ron: 'biblioteca.idioma.ro',
	rum: 'biblioteca.idioma.ro',
	ro: 'biblioteca.idioma.ro',
	bul: 'biblioteca.idioma.bg',
	bg: 'biblioteca.idioma.bg',
	ukr: 'biblioteca.idioma.uk',
	uk: 'biblioteca.idioma.uk',
	vie: 'biblioteca.idioma.vi',
	vi: 'biblioteca.idioma.vi',
	tha: 'biblioteca.idioma.th',
	th: 'biblioteca.idioma.th',
	heb: 'biblioteca.idioma.he',
	he: 'biblioteca.idioma.he',
	fas: 'biblioteca.idioma.fa',
	per: 'biblioteca.idioma.fa',
	fa: 'biblioteca.idioma.fa',
	ind: 'biblioteca.idioma.id',
	id: 'biblioteca.idioma.id',
	msa: 'biblioteca.idioma.ms',
	may: 'biblioteca.idioma.ms',
	ms: 'biblioteca.idioma.ms',
};

let borradoEnCurso = false;

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function nombreIdioma(codigo, t) {
	const texto = String(codigo || '').trim();
	if (!texto) return t('biblioteca.duplicado.sin_marcar');
	const bajo = texto.toLowerCase();
	return IDIOMAS[bajo] ? t(IDIOMAS[bajo]) : texto;
}

function nombresIdiomas(lista, t) {
	if (!Array.isArray(lista) || !lista.length) return t('biblioteca.duplicado.ninguno');
	const nombres = [];
	for (const codigo of lista) {
		const nombre = nombreIdioma(codigo, t);
		if (nombre && !nombres.includes(nombre)) nombres.push(nombre);
	}
	return nombres.length ? nombres.join(', ') : t('biblioteca.duplicado.ninguno');
}

function formatearCodec(codec) {
	if (!codec) return '';
	const texto = String(codec).trim();
	if (!texto) return '';
	const bajo = texto.toLowerCase();
	if (bajo === 'h264' || bajo === 'avc' || bajo === 'avc1') return 'H.264';
	if (bajo === 'hevc' || bajo === 'h265') return 'HEVC';
	if (bajo === 'mpeg4') return 'MPEG-4';
	return texto.toUpperCase();
}

function textoResolucion(version) {
	const ancho = Number(version.width) || 0;
	const alto = Number(version.height) || 0;
	const partes = [];
	if (ancho && alto) partes.push(`${ancho}×${alto}`);
	else if (ancho) partes.push(`${ancho}`);
	if (alto) partes.push(`${alto}p`);
	return partes.length ? partes.join(' · ') : '—';
}

function eficiente(codec) {
	const texto = String(codec || '').toLowerCase();
	return texto === 'hevc' || texto === 'h265' || texto === 'av1' || texto === 'vp9';
}

const CLAVE_RAZON = {
	espanol: 'biblioteca.duplicado.razon.espanol',
	resolucion: 'biblioteca.duplicado.razon.resolucion',
	codec: 'biblioteca.duplicado.razon.codec',
	bitrate: 'biblioteca.duplicado.razon.bitrate',
	tamano: 'biblioteca.duplicado.razon.tamano',
	empate: 'biblioteca.duplicado.razon.empate',
};

function razonRecomendada(versions, t) {
	const a = versions[0];
	const b = versions[1];
	if (!a || !b) return t(CLAVE_RAZON.empate);
	if (!!a.spanish !== !!b.spanish) return t(CLAVE_RAZON.espanol);
	if (Number(a.height || 0) !== Number(b.height || 0)) return t(CLAVE_RAZON.resolucion);
	if (eficiente(a.codec) !== eficiente(b.codec)) return t(CLAVE_RAZON.codec);
	if (Number(a.bitrate || 0) !== Number(b.bitrate || 0)) return t(CLAVE_RAZON.bitrate);
	if (Number(a.size_bytes || 0) !== Number(b.size_bytes || 0)) return t(CLAVE_RAZON.tamano);
	return t(CLAVE_RAZON.empate);
}

function minutosDesde(fecha) {
	if (!(fecha instanceof Date) || Number.isNaN(fecha.getTime())) return null;
	return Math.max(0, Math.floor((Date.now() - fecha.getTime()) / 60000));
}

function versionesDe(group) {
	if (!group || !Array.isArray(group.versions)) return [];
	return group.versions.filter((version) => version && typeof version === 'object');
}

function indiceRecomendada(versions, keep) {
	if (!versions.length) return -1;
	const porKeep = keep !== undefined && keep !== null
		? versions.findIndex((version) => version.media_id === keep)
		: -1;
	return porKeep >= 0 ? porKeep : 0;
}

function repartirVersiones(versions, keep) {
	const indice = indiceRecomendada(versions, keep);
	if (indice <= 0) return versions.slice();
	const copia = versions.slice();
	const [recomendada] = copia.splice(indice, 1);
	return [recomendada, ...copia];
}

function textoCabeceraGrupo(fila, group, versions, t) {
	const motivo = fila && fila.reason ? String(fila.reason) : '';
	const id = group && group.id ? String(group.id) : '';
	if (motivo === 'versiones' || id.startsWith('versiones:')) {
		return t('biblioteca.duplicado.una_ficha_versiones', { n: versions.length });
	}
	const prefijo = id.includes(':') ? id.slice(0, id.indexOf(':')) : '';
	const valor = id.includes(':') ? id.slice(id.indexOf(':') + 1) : id;
	const servicio = prefijo === 'tmdb' ? 'TMDb' : (prefijo === 'imdb' ? 'IMDb' : prefijo);
	const fichas = new Set(versions.map((version) => version.item_id).filter(Boolean)).size;
	if (servicio && valor) {
		const nomFichas = t('biblioteca.duplicado.n_fichas', { n: fichas });
		const nomCopias = t('biblioteca.duplicado.n_copias', { n: versions.length });
		return t('biblioteca.duplicado.mismo_id', {
			servicio,
			valor,
			fichas: nomFichas,
			copias: nomCopias,
		});
	}
	return fila && fila.detail ? String(fila.detail) : '';
}

class VistaDuplicado {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta || {};
		this.grupoId = String(this.ruta.grupo ?? this.ruta.id ?? '');
		this.contenidoEl = opciones.contenidoEl;
		this.vistaEl = opciones.vistaEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.api = opciones.api;
		this.fetch = opciones.fetch;
		this.tostar = opciones.tostar;
		this.documento = globalThis.document;
		this.destruido = false;
		this.cargandoSalud = false;
		this.errorSalud = null;
		this.filaActual = null;
		this.group = null;
		this.versions = [];
		this.tarjetas = new Map();
		this.botones = [];
		this.borradas = new Set();
		this.dialogo = null;
		this.raiz = crearElemento(this.documento, 'div', 'duplicado');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		if (this.armazon) this.armazon.fijarControles(null);
		this.pintar();
		if (this.almacen && typeof this.almacen.alCambiar === 'function') {
			this.desuscribirCambio = this.almacen.alCambiar((evento) => {
				if (this.destruido || this.dialogo) return;
				if (!evento || evento.salud || evento.ids || evento.bibliotecas) this.pintar();
			});
		}
		if (this.almacen && typeof this.almacen.alEstado === 'function') {
			this.desuscribirEstado = this.almacen.alEstado(() => {
				if (!this.destruido) this.aplicarConexion();
			});
		}
		return this;
	}

	pedirSalud() {
		if (this.cargandoSalud || !this.almacen || typeof this.almacen.cargarSalud !== 'function') return;
		this.cargandoSalud = true;
		this.errorSalud = null;
		intentar(() => this.almacen.cargarSalud())
			.then(
				() => {
					this.cargandoSalud = false;
					this.errorSalud = null;
					if (!this.destruido) this.pintar();
				},
				(error) => {
					this.cargandoSalud = false;
					this.errorSalud = mensajeDe(error);
					console.error('No se pudieron cargar los duplicados:', error);
					if (!this.destruido) this.pintar();
				},
			);
	}

	reintentarSalud() {
		if (this.cargandoSalud) return;
		this.errorSalud = null;
		this.pintar();
		if (!this.cargandoSalud) this.pedirSalud();
	}

	estaCargado() {
		if (!this.almacen) return true;
		if (typeof this.almacen.hallazgos === 'function') {
			return this.almacen.hallazgos('duplicado') !== null;
		}
		if (typeof this.almacen.salud === 'function') {
			const salud = this.almacen.salud();
			if (salud && salud.cargada === false) return false;
		}
		return true;
	}

	nombreBiblioteca(id) {
		if (!id || !this.almacen || typeof this.almacen.bibliotecas !== 'function') return id || '';
		const lista = this.almacen.bibliotecas() || [];
		const encontrada = lista.find((biblioteca) => biblioteca && biblioteca.id === id);
		return encontrada ? (encontrada.nombre || id) : id;
	}

	datosItem(itemId) {
		if (!itemId || !this.almacen) return null;
		return (typeof this.almacen.elemento === 'function' && this.almacen.elemento(itemId))
			|| (typeof this.almacen.ficha === 'function' && this.almacen.ficha(itemId))
			|| null;
	}

	tituloConAnio(itemId) {
		const item = this.datosItem(itemId);
		const titulo = item && item.title ? item.title : String(itemId || '');
		if (item && item.year !== null && item.year !== undefined) return `${titulo} (${item.year})`;
		return titulo;
	}

	pintar() {
		if (this.destruido) return;
		const scrollPrevio = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop)
			? this.vistaEl.scrollTop
			: null;
		this.tarjetas = new Map();
		this.botones = [];
		const documento = this.documento;

		if (!this.estaCargado()) {
			const caja = crearElemento(documento, 'div', 'duplicado-cargando');
			if (this.errorSalud) {
				const vacio = crearVacio(
					documento,
					this.t('biblioteca.duplicado.error_cargar_titulo'),
					this.t('biblioteca.duplicado.error_cargar_texto', { error: this.errorSalud }),
				);
				const boton = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.reintentar'));
				boton.type = 'button';
				boton.addEventListener('click', () => this.reintentarSalud());
				vacio.appendChild(boton);
				caja.appendChild(vacio);
			} else {
				caja.appendChild(crearPanelCarga(documento, 300));
			}
			this.raiz.replaceChildren(caja);
			if (this.armazon) {
				this.armazon.fijarMigas([
					{ texto: this.t('biblioteca.salud.migas'), href: '/salud' },
					{ texto: this.t('biblioteca.duplicado.migas'), href: '/salud/duplicado' },
				]);
			}
			if (!this.errorSalud) this.pedirSalud();
			return;
		}

		const fila = this.almacen && typeof this.almacen.grupo === 'function'
			? this.almacen.grupo(this.grupoId)
			: null;
		const group = fila && fila.group
			? fila.group
			: (fila && Array.isArray(fila.versions) ? fila : null);
		this.filaActual = fila;
		this.group = group;
		this.versions = repartirVersiones(versionesDe(group), group ? group.keep : null);

		if (!fila || !group || !this.versions.length) {
			this.pintarAusente();
			return;
		}

		const recomendada = this.versions[0];
		const titulo = this.tituloConAnio(recomendada.item_id);
		const cabecera = crearElemento(documento, 'header', 'duplicado-cab');
		const lineaTitulo = crearElemento(documento, 'div', 'duplicado-titulo-linea');
		lineaTitulo.appendChild(crearElemento(documento, 'h1', 'titulo-vista', titulo));
		cabecera.appendChild(lineaTitulo);
		cabecera.appendChild(crearElemento(
			documento,
			'p',
			'duplicado-frase',
			textoCabeceraGrupo(fila, group, this.versions, this.t),
		));

		const copias = crearElemento(documento, 'div', 'duplicado-copias');
		this.versions.forEach((version, indice) => {
			const tarjeta = this.crearTarjeta(version, indice, {
				recomendada: indice === 0,
				group,
				versiones: this.versions,
			});
			copias.appendChild(tarjeta);
		});

		this.raiz.replaceChildren(cabecera, copias);
		if (this.armazon) {
			this.armazon.fijarMigas([
				{ texto: this.t('biblioteca.salud.migas'), href: '/salud' },
				{ texto: this.t('biblioteca.duplicado.migas'), href: '/salud/duplicado' },
				{ texto: titulo },
			]);
		}
		this.aplicarConexion();
		if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
	}

	pintarAusente() {
		const documento = this.documento;
		const salud = this.almacen && typeof this.almacen.salud === 'function'
			? this.almacen.salud()
			: null;
		const minutos = salud ? minutosDesde(salud.comprobado) : null;
		const texto = minutos === null
			? this.t('biblioteca.duplicado.ya_no_cuenta')
			: this.t('biblioteca.duplicado.ya_no_cuenta_hace', { minutos });
		const vacio = crearVacio(documento, this.t('biblioteca.duplicado.grupo_ausente'), texto);
		const enlace = crearElemento(documento, 'a', 'accion', this.t('biblioteca.duplicado.volver'));
		enlace.href = '/salud/duplicado';
		vacio.appendChild(enlace);
		this.raiz.replaceChildren(vacio);
		if (this.armazon) {
			this.armazon.fijarMigas([
				{ texto: this.t('biblioteca.salud.migas'), href: '/salud' },
				{ texto: this.t('biblioteca.duplicado.migas'), href: '/salud/duplicado' },
				{ texto: this.t('biblioteca.duplicado.no_disponible') },
			]);
		}
	}

	crearCampo(etiqueta, valor) {
		const campo = crearElemento(this.documento, 'div', 'campo');
		campo.appendChild(crearElemento(this.documento, 'dt', 'campo-etiqueta', etiqueta));
		const dd = crearElemento(this.documento, 'dd', 'campo-valor', valor);
		dd.title = valor;
		campo.appendChild(dd);
		return campo;
	}

	crearTarjeta(version, indice, contexto) {
		const documento = this.documento;
		const { recomendada, versiones } = contexto;
		const item = this.datosItem(version.item_id);
		const titulo = item && item.title ? item.title : String(version.item_id || '');
		const bibId = item && item.lib ? item.lib : (this.filaActual && this.filaActual.library ? this.filaActual.library : '');
		const bibNombre = this.nombreBiblioteca(bibId);
		const borrada = this.borradas.has(version.media_id);
		const tarjeta = crearElemento(documento, 'article', `copia${recomendada ? ' recomendada' : ''}${borrada ? ' borrada' : ''}`);
		tarjeta.tabIndex = -1;
		tarjeta.setAttribute('tabindex', '-1');

		const cabecera = crearElemento(documento, 'div', 'copia-cab');
		let etiqueta;
		if (recomendada) {
			etiqueta = crearElemento(documento, 'span', 'etiqueta-estado exito');
			const visto = crearElemento(documento, 'span', 'copia-visto');
			visto.innerHTML = ICONOS.visto;
			etiqueta.append(visto, crearElemento(documento, 'span', '', this.t('biblioteca.duplicado.se_queda')));
		} else {
			etiqueta = crearElemento(
				documento,
				'span',
				'etiqueta-motivo',
				borrada ? this.t('biblioteca.duplicado.borrada') : this.t('biblioteca.duplicado.copia_num', { n: indice + 1 }),
			);
		}
		etiqueta.id = `copia-etiqueta-${indice}`;
		cabecera.appendChild(etiqueta);
		cabecera.appendChild(crearElemento(
			documento,
			'span',
			'copia-tamano num',
			version.size_bytes ? this.formato.tamano(version.size_bytes) : '',
		));
		tarjeta.appendChild(cabecera);

		const enlaceTitulo = crearElemento(documento, 'a', 'copia-titulo', titulo);
		enlaceTitulo.id = `copia-titulo-${indice}`;
		enlaceTitulo.href = rutaElemento(version.item_id || '');
		enlaceTitulo.setAttribute('href', rutaElemento(version.item_id || ''));
		tarjeta.appendChild(enlaceTitulo);
		tarjeta.appendChild(crearElemento(documento, 'div', 'copia-biblioteca', bibNombre));

		const campos = crearElemento(documento, 'dl', 'copia-campos');
		campos.appendChild(this.crearCampo(this.t('biblioteca.campo.resolucion'), textoResolucion(version)));
		campos.appendChild(this.crearCampo(
			this.t('biblioteca.campo.codec'),
			formatearCodec(version.codec) || '—',
		));
		campos.appendChild(this.crearCampo(
			this.t('biblioteca.campo.bitrate'),
			// El bitrate de los grupos de salud viene en bits por segundo.
			Number(version.bitrate) > 0 ? `${formatearDecimal(Number(version.bitrate) / 1e6, this.formato)} Mb/s` : '—',
		));
		campos.appendChild(this.crearCampo(
			this.t('biblioteca.campo.tamano'),
			version.size_bytes ? this.formato.tamano(version.size_bytes) : '—',
		));
		campos.appendChild(this.crearCampo(
			this.t('biblioteca.campo.espanol'),
			version.spanish ? this.t('biblioteca.comun.si') : this.t('biblioteca.comun.no'),
		));
		campos.appendChild(this.crearCampo(this.t('biblioteca.campo.audio'), nombresIdiomas(version.audio, this.t)));
		campos.appendChild(this.crearCampo(this.t('biblioteca.campo.subtitulos'), nombresIdiomas(version.subs, this.t)));
		tarjeta.appendChild(campos);

		const ficheros = crearElemento(documento, 'div', 'copia-ficheros');
		ficheros.appendChild(crearElemento(documento, 'div', 'rotulo', this.t('biblioteca.duplicado.ficheros')));
		const paths = Array.isArray(version.paths) ? version.paths : [];
		let rutaId = '';
		paths.forEach((ruta, i) => {
			const linea = crearElemento(documento, 'div', 'copia-fichero');
			const elementoRuta = crearElemento(documento, 'span', 'ruta-fichero', ruta);
			if (i === 0) {
				rutaId = `copia-ruta-${indice}`;
				elementoRuta.id = rutaId;
			}
			const copiar = crearElemento(documento, 'button', 'btn-icono');
			copiar.type = 'button';
			copiar.setAttribute('aria-label', this.t('biblioteca.comun.copiar_ruta'));
			copiar.title = this.t('biblioteca.comun.copiar_ruta');
			copiar.innerHTML = ICONOS.copiar;
			copiar.addEventListener('click', async () => {
				try {
					await copiarAlPortapapeles(ruta);
					notificar(documento, { tostar: this.tostar }, this.t('biblioteca.comun.ruta_copiada'));
				} catch (error) {
					notificar(
						documento,
						{ tostar: this.tostar },
						this.t('biblioteca.comun.error_copiar_ruta', { motivo: mensajeDe(error) }),
						true,
					);
				}
			});
			linea.append(elementoRuta, copiar);
			ficheros.appendChild(linea);
		});
		tarjeta.appendChild(ficheros);

		const pie = crearElemento(documento, 'footer', 'copia-pie');
		const refs = { etiqueta, pie, boton: null, razon: null };
		if (recomendada) {
			pie.appendChild(crearElemento(
				documento,
				'div',
				'copia-razon',
				this.t('biblioteca.duplicado.se_queda_por', { razon: razonRecomendada(versiones, this.t) }),
			));
		} else if (borrada) {
			this.pintarPieBorrada(pie);
		} else {
			const boton = crearElemento(documento, 'button', 'btn peligro');
			boton.type = 'button';
			const icono = crearElemento(documento, 'span', 'copia-icono-boton');
			icono.innerHTML = ICONOS.papelera;
			boton.append(icono, crearElemento(documento, 'span', '', this.t('biblioteca.duplicado.borrar_copia')));
			const descrito = [etiqueta.id, enlaceTitulo.id, rutaId].filter(Boolean).join(' ');
			boton.setAttribute('aria-describedby', descrito);
			boton.addEventListener('click', () => {
				this.abrirDialogo(version, tarjeta, boton);
			});
			pie.appendChild(boton);
			refs.boton = boton;
			const razon = crearElemento(documento, 'div', 'razon-desactivado');
			razon.hidden = true;
			const contenedor = crearElemento(documento, 'div', 'copia-pie-contenido');
			contenedor.append(pie);
			tarjeta.appendChild(contenedor);
			refs.razon = razon;
			refs.contenedor = contenedor;
			refs.pie = pie;
		}
		if (!refs.contenedor) tarjeta.appendChild(pie);
		else refs.contenedor.appendChild(refs.razon);
		tarjeta._refs = refs;
		const registro = { version, tarjeta, refs, indice, recomendada };
		this.tarjetas.set(version.media_id, registro);
		if (refs.boton) this.botones.push(registro);
		return tarjeta;
	}

	pintarPieBorrada(pie) {
		const documento = this.documento;
		const estado = crearElemento(documento, 'span', 'copia-borrada-estado');
		const visto = crearElemento(documento, 'span', 'copia-visto-ok');
		visto.innerHTML = ICONOS.visto;
		estado.append(visto, crearElemento(documento, 'span', '', this.t('biblioteca.comun.borrado_plex')));
		pie.replaceChildren(estado);
	}

	aplicarConexion() {
		const offline = !!(this.almacen && this.almacen.estado && this.almacen.estado.red === 'sin_conexion');
		for (const registro of this.botones) {
			const { refs } = registro;
			if (!refs || !refs.boton) continue;
			if (this.borradas.has(registro.version.media_id)) continue;
			const desactivado = offline || borradoEnCurso;
			refs.boton.disabled = desactivado;
			if (refs.razon) {
				if (offline) {
					refs.razon.textContent = this.t('biblioteca.comun.sin_conexion_nas');
					refs.razon.hidden = false;
				} else if (borradoEnCurso) {
					refs.razon.textContent = this.t('biblioteca.duplicado.borrado_en_curso');
					refs.razon.hidden = false;
				} else {
					refs.razon.textContent = '';
					refs.razon.hidden = true;
				}
			}
		}
	}

	esCopiaQueSeQueda(version) {
		const recomendada = this.versions && this.versions[0];
		if (!recomendada || !version) return true;
		return recomendada === version
			|| (recomendada.media_id !== undefined && recomendada.media_id === version.media_id);
	}

	abrirDialogo(version, tarjeta, boton) {
		if (this.esCopiaQueSeQueda(version)) return;
		if (this.dialogo || borradoEnCurso) return;
		const documento = this.documento;
		const velo = crearElemento(documento, 'div', 'modal-velo');
		const modal = crearElemento(documento, 'div', 'modal modal-borrado');
		modal.setAttribute('role', 'alertdialog');
		modal.setAttribute('aria-modal', 'true');
		velo.appendChild(modal);
		const cuerpoDocumento = documento.body || documento.documentElement;
		cuerpoDocumento.appendChild(velo);
		const estado = {
			velo,
			modal,
			version,
			tarjeta,
			boton,
			group: this.group,
			versions: this.versions,
			paso: 1,
			borrando: false,
			confirmarDesactivado: false,
			focos: [],
		};
		this.dialogo = estado;
		velo.addEventListener('click', (evento) => {
			if (evento && evento.target === velo && !estado.borrando) this.cerrarDialogo(true);
		});
		modal.addEventListener('keydown', (evento) => this.tecladoDialogo(evento));
		this.pintarPaso1(estado);
	}

	tecladoDialogo(evento) {
		const estado = this.dialogo;
		if (!estado) return;
		if (evento.key === 'Escape') {
			if (typeof evento.preventDefault === 'function') evento.preventDefault();
			if (!estado.borrando) this.cerrarDialogo(true);
			return;
		}
		if (evento.key !== 'Tab') return;
		const focos = (estado.focos || []).filter((nodo) => nodo && !nodo.disabled);
		if (!focos.length) return;
		if (typeof evento.preventDefault === 'function') evento.preventDefault();
		const actual = this.documento.activeElement;
		let indice = focos.indexOf(actual);
		if (indice === -1) indice = evento.shiftKey ? 0 : -1;
		const siguiente = evento.shiftKey
			? (indice - 1 + focos.length) % focos.length
			: (indice + 1) % focos.length;
		focos[siguiente].focus();
	}

	crearCajaBorrado(version, rotulo, clase, documento) {
		const caja = crearElemento(documento, 'div', `borrado-caja ${clase}`);
		const etiqueta = crearElemento(documento, 'div', `rotulo borrado-caja-rotulo ${clase}`, rotulo);
		caja.appendChild(etiqueta);
		const item = this.datosItem(version.item_id);
		const titulo = item && item.title ? item.title : String(version.item_id || '');
		const anio = item && item.year !== null && item.year !== undefined ? ` (${item.year})` : '';
		caja.appendChild(crearElemento(documento, 'div', 'borrado-caja-titulo', `${titulo}${anio}`));
		const tecnica = [
			version.height ? `${version.height}p` : '',
			formatearCodec(version.codec),
			version.size_bytes ? this.formato.tamano(version.size_bytes) : '',
		].filter(Boolean).join(' · ');
		caja.appendChild(crearElemento(documento, 'div', 'borrado-tecnica num', tecnica));
		const paths = Array.isArray(version.paths) ? version.paths : [];
		for (const ruta of paths) {
			caja.appendChild(crearElemento(documento, 'div', 'ruta-fichero borrado-ruta', ruta));
		}
		return caja;
	}

	pintarPaso1(estado) {
		const documento = this.documento;
		const { modal, version, versions } = estado;
		estado.paso = 1;
		const titulo = crearElemento(documento, 'h2', 'modal-titulo', this.t('biblioteca.duplicado.dialogo_titulo'));
		titulo.id = 'borrado-titulo';
		const texto = crearElemento(
			documento,
			'p',
			'modal-texto borrado-texto',
			this.t('biblioteca.duplicado.dialogo_texto'),
		);
		texto.id = 'borrado-texto';
		const cajas = crearElemento(documento, 'div', 'borrado-cajas');
		cajas.append(
			this.crearCajaBorrado(version, this.t('biblioteca.duplicado.se_borra'), 'izquierda', documento),
			this.crearCajaBorrado(versions[0], this.t('biblioteca.duplicado.se_queda_mayus'), 'derecha', documento),
		);
		const nota = crearElemento(
			documento,
			'p',
			'borrado-nota',
			this.t('biblioteca.duplicado.dialogo_nota'),
		);
		const acciones = crearElemento(documento, 'div', 'modal-acciones');
		const cancelar = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.cancelar'));
		cancelar.type = 'button';
		const continuar = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.continuar'));
		continuar.type = 'button';
		cancelar.addEventListener('click', () => this.cerrarDialogo(true));
		continuar.addEventListener('click', () => this.pintarPaso2(estado));
		acciones.append(cancelar, continuar);
		modal.replaceChildren(titulo, texto, cajas, nota, acciones);
		modal.setAttribute('aria-labelledby', titulo.id);
		modal.setAttribute('aria-describedby', texto.id);
		estado.focos = [cancelar, continuar];
		cancelar.focus();
	}

	pintarPaso2(estado) {
		const documento = this.documento;
		const { modal, version } = estado;
		estado.paso = 2;
		const titulo = crearElemento(documento, 'h2', 'modal-titulo', this.t('biblioteca.duplicado.borrar_definitivamente'));
		titulo.id = 'borrado-titulo';
		const aviso = crearElemento(documento, 'div', 'borrado-aviso');
		aviso.id = 'borrado-texto';
		const paths = Array.isArray(version.paths) ? version.paths : [];
		const item = this.datosItem(version.item_id);
		const nombreItem = item && item.title ? item.title : String(version.item_id || '');
		const anio = item && item.year !== null && item.year !== undefined ? ` (${item.year})` : '';
		const tamano = version.size_bytes ? this.formato.tamano(version.size_bytes) : '0 B';
		aviso.appendChild(crearElemento(
			documento,
			'span',
			'',
			this.t('biblioteca.duplicado.confirmar_borrado', {
				n: paths.length,
				tamano,
				nombre: `${nombreItem}${anio}`,
			}),
		));
		const rutas = crearElemento(documento, 'div', 'borrado-rutas');
		for (const ruta of paths) rutas.appendChild(crearElemento(documento, 'div', 'ruta-fichero', ruta));
		const error = crearElemento(documento, 'p', 'error-accion borrado-error');
		error.hidden = true;
		const acciones = crearElemento(documento, 'div', 'modal-acciones');
		const cancelar = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.cancelar'));
		cancelar.type = 'button';
		const confirmar = crearElemento(documento, 'button', 'btn peligro-fuerte', this.t('biblioteca.duplicado.borrar_definitivamente'));
		confirmar.type = 'button';
		cancelar.addEventListener('click', () => {
			if (!estado.borrando) this.cerrarDialogo(true);
		});
		confirmar.addEventListener('click', () => this.confirmarBorrado(estado));
		acciones.append(cancelar, confirmar);
		modal.replaceChildren(titulo, aviso, rutas, error, acciones);
		modal.setAttribute('aria-labelledby', titulo.id);
		modal.setAttribute('aria-describedby', aviso.id);
		estado.focos = [cancelar, confirmar];
		estado.cancelar = cancelar;
		estado.confirmar = confirmar;
		estado.error = error;
		estado.confirmarDesactivado = false;
		cancelar.focus();
	}

	peticionBorrado(cuerpo) {
		return peticionJson(this.api, this.fetch, '/api/biblioteca/health/delete', {
			metodo: 'POST',
			cuerpo,
		});
	}

	confirmarBorrado(estado) {
		if (!estado || estado.borrando || estado.confirmarDesactivado) return;
		if (this.esCopiaQueSeQueda(estado.version)) return;
		const version = estado.version;
		const paths = Array.isArray(version.paths) ? version.paths : [];
		const group = estado.group || this.group || {};
		const cuerpo = {
			group_id: String(group.id ?? this.grupoId),
			media_id: version.media_id,
			paths,
		};
		estado.borrando = true;
		estado.confirmarDesactivado = true;
		borradoEnCurso = true;
		const confirmar = estado.confirmar;
		const cancelar = estado.cancelar;
		if (confirmar) {
			let ancho = 0;
			if (typeof confirmar.getBoundingClientRect === 'function') {
				const rect = confirmar.getBoundingClientRect();
				if (rect && Number(rect.width) > 0) ancho = rect.width;
			}
			if (!ancho) {
				const texto = confirmar.textContent || this.t('biblioteca.duplicado.borrar_definitivamente');
				ancho = Math.max(120, Math.round(texto.length * 7.2 + 34));
			}
			confirmar.style.minWidth = `${ancho}px`;
			confirmar.disabled = true;
			const spinner = crearElemento(this.documento, 'span', 'btn-spinner');
			spinner.innerHTML = ICONOS.spinner;
			confirmar.textContent = '';
			confirmar.replaceChildren(spinner, crearElemento(this.documento, 'span', '', this.t('biblioteca.duplicado.borrando')));
		}
		if (cancelar) cancelar.disabled = true;
		estado.modal.setAttribute('aria-busy', 'true');
		this.aplicarConexion();
		intentar(() => this.peticionBorrado(cuerpo))
			.then(
				() => {
					if (!this.destruido) {
						try {
							this.marcarBorrada(version.media_id);
						} catch (error) {
							console.error('No se pudo marcar la copia como borrada:', error);
						}
						try {
							this.cerrarDialogo(true);
						} catch (error) {
							console.error('No se pudo cerrar el diálogo de borrado:', error);
						}
					}
					try {
						notificar(
							this.documento,
							{ tostar: this.tostar },
							this.t('biblioteca.comun.borrado_plex'),
						);
					} catch (error) {
						console.error('No se pudo avisar del borrado:', error);
					}
				},
				(error) => {
					const mensaje = mensajeDe(error);
					const entries = error && error.cuerpo && Array.isArray(error.cuerpo.entries)
						? error.cuerpo.entries
						: (error && Array.isArray(error.entries) ? error.entries : []);
					const hechos = entries.filter((entrada) => entrada
						&& typeof entrada.result === 'string'
						&& entrada.result.startsWith('borrado')).length;
					const texto = hechos > 0
						? this.t('biblioteca.duplicado.borrado_parcial', { hechos, total: paths.length, mensaje })
						: this.t('biblioteca.duplicado.no_borrado', { mensaje });
					if (this.destruido) {
						try {
							notificar(this.documento, { tostar: this.tostar }, texto, true);
						} catch (errorAviso) {
							console.error('No se pudo avisar del fallo de borrado:', errorAviso);
						}
						return;
					}
					estado.borrando = false;
					estado.confirmarDesactivado = true;
					estado.modal.removeAttribute('aria-busy');
					if (estado.error) {
						estado.error.textContent = texto;
						estado.error.hidden = false;
					}
					if (confirmar) {
						confirmar.disabled = true;
						confirmar.textContent = '';
						confirmar.replaceChildren(crearElemento(this.documento, 'span', '', this.t('biblioteca.duplicado.borrar_definitivamente')));
					}
					if (cancelar) cancelar.disabled = false;
					estado.focos = [cancelar, confirmar].filter(Boolean);
					if (cancelar) cancelar.focus();
				},
			)
			.finally(() => {
				estado.borrando = false;
				borradoEnCurso = false;
				if (!this.destruido) {
					try {
						this.aplicarConexion();
					} catch (error) {
						console.error('No se pudo actualizar la conexión de los botones:', error);
					}
				}
			});
	}

	marcarBorrada(mediaId) {
		this.borradas.add(mediaId);
		const registro = this.tarjetas.get(mediaId);
		if (!registro) return;
		const { refs, tarjeta } = registro;
		tarjeta.classList.add('borrada');
		if (refs.etiqueta) {
			refs.etiqueta.className = 'etiqueta-motivo';
			refs.etiqueta.textContent = this.t('biblioteca.duplicado.borrada');
		}
		if (refs.razon) {
			refs.razon.hidden = true;
			refs.razon.textContent = '';
		}
		if (refs.boton) {
			refs.boton.disabled = true;
			refs.boton.remove();
			refs.boton = null;
		}
		if (refs.pie) this.pintarPieBorrada(refs.pie);
		this.botones = this.botones.filter((entrada) => entrada.version.media_id !== mediaId);
	}

	cerrarDialogo(devolverFoco) {
		const estado = this.dialogo;
		if (!estado) return;
		this.dialogo = null;
		estado.velo.remove();
		if (devolverFoco) {
			const boton = estado.boton && estado.boton.parentNode ? estado.boton : null;
			const destino = boton || estado.tarjeta;
			if (destino && typeof destino.focus === 'function') destino.focus();
		}
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.dialogo) this.cerrarDialogo(false);
		if (this.desuscribirCambio) this.desuscribirCambio();
		if (this.desuscribirEstado) this.desuscribirEstado();
		this.raiz.remove();
	}
}

export function montarDuplicado(opciones) {
	return new VistaDuplicado(opciones).iniciar();
}
