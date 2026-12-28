// Salud de la biblioteca: portada de las diez comprobaciones y lista de un check.
import {
	copiarAlPortapapeles,
	intentar,
	notificar,
} from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { crearPortada, elegirAnchoMiniatura, pintarPortada } from '../portada.js';
import { rutaDuplicado, rutaElemento, rutaSalud } from '../rutas.js';
import { Virtual } from '/js/virtual.js';

function traductorDe(ctx) {
	if (typeof ctx === 'function') return ctx;
	if (ctx && typeof ctx.t === 'function') return ctx.t;
	return (clave) => clave;
}

export const GRUPOS_SALUD = [
	{ id: 'graves', titulo: 'biblioteca.salud.grupo.graves', checks: ['perdido', 'roto', 'duplicado', 'dudosa'], graves: true },
	{ id: 'identificacion', titulo: 'biblioteca.salud.grupo.identificacion', checks: ['sin_identificar', 'titulo_distinto', 'ficha_incompleta'], graves: false },
	{ id: 'calidad', titulo: 'biblioteca.salud.grupo.calidad', checks: ['baja_resolucion', 'idioma', 'huerfano'], graves: false },
];

export const CHECKS_SALUD = [
	{
		check: 'perdido',
		nombre: 'biblioteca.salud.check.perdido.nombre',
		frase: 'biblioteca.salud.check.perdido.frase',
		grupo: 'graves',
	},
	{
		check: 'roto',
		nombre: 'biblioteca.salud.check.roto.nombre',
		frase: 'biblioteca.salud.check.roto.frase',
		grupo: 'graves',
	},
	{
		check: 'duplicado',
		nombre: 'biblioteca.salud.check.duplicado.nombre',
		frase: 'biblioteca.salud.check.duplicado.frase',
		grupo: 'graves',
	},
	{
		check: 'dudosa',
		nombre: 'biblioteca.salud.check.dudosa.nombre',
		frase: 'biblioteca.salud.check.dudosa.frase',
		grupo: 'graves',
	},
	{
		check: 'sin_identificar',
		nombre: 'biblioteca.salud.check.sin_identificar.nombre',
		frase: 'biblioteca.salud.check.sin_identificar.frase',
		grupo: 'identificacion',
	},
	{
		check: 'titulo_distinto',
		nombre: 'biblioteca.salud.check.titulo_distinto.nombre',
		frase: 'biblioteca.salud.check.titulo_distinto.frase',
		grupo: 'identificacion',
	},
	{
		check: 'ficha_incompleta',
		nombre: 'biblioteca.salud.check.ficha_incompleta.nombre',
		frase: 'biblioteca.salud.check.ficha_incompleta.frase',
		grupo: 'identificacion',
	},
	{
		check: 'baja_resolucion',
		nombre: 'biblioteca.salud.check.baja_resolucion.nombre',
		frase: 'biblioteca.salud.check.baja_resolucion.frase',
		grupo: 'calidad',
	},
	{
		check: 'idioma',
		nombre: 'biblioteca.salud.check.idioma.nombre',
		frase: 'biblioteca.salud.check.idioma.frase',
		grupo: 'calidad',
	},
	{
		check: 'huerfano',
		nombre: 'biblioteca.salud.check.huerfano.nombre',
		frase: 'biblioteca.salud.check.huerfano.frase',
		grupo: 'calidad',
	},
];

export const NOMBRES_CHECKS = Object.fromEntries(
	CHECKS_SALUD.map((entrada) => [entrada.check, entrada.nombre]),
);

export const FRASES_CHECKS = Object.fromEntries(
	CHECKS_SALUD.map((entrada) => [entrada.check, entrada.frase]),
);

export const GRUPO_DE_CHECK = Object.fromEntries(
	CHECKS_SALUD.map((entrada) => [entrada.check, entrada.grupo]),
);

export const NOMBRES_MOTIVOS = {
	agente_nulo: 'biblioteca.salud.motivo.agente_nulo',
	sin_id: 'biblioteca.salud.motivo.sin_id',
	id: 'biblioteca.salud.motivo.id',
	anio: 'biblioteca.salud.motivo.anio',
	titulo: 'biblioteca.salud.motivo.titulo',
	no_existe: 'biblioteca.salud.motivo.no_existe',
	sin_ficha: 'biblioteca.salud.motivo.sin_ficha',
	sin_video: 'biblioteca.salud.motivo.sin_video',
	sin_duracion: 'biblioteca.salud.motivo.sin_duracion',
	vacio: 'biblioteca.salud.motivo.vacio',
	tamano: 'biblioteca.salud.motivo.tamano',
	mismo_id: 'biblioteca.salud.motivo.mismo_id',
	versiones: 'biblioteca.salud.motivo.versiones',
	sd: 'biblioteca.salud.motivo.sd',
	episodios: 'biblioteca.salud.motivo.episodios',
	sin_marcar: 'biblioteca.salud.motivo.sin_marcar',
	sin_espanol: 'biblioteca.salud.motivo.sin_espanol',
	episodios_sin_espanol: 'biblioteca.salud.motivo.episodios_sin_espanol',
	episodios_sin_marcar: 'biblioteca.salud.motivo.episodios_sin_marcar',
	incompleta: 'biblioteca.salud.motivo.incompleta',
};

export const CHECKS_GRAVES = new Set(['perdido', 'roto', 'duplicado', 'dudosa']);
export const CHECKS_UN_MOTIVO = new Set(['perdido', 'huerfano', 'ficha_incompleta']);
const CHECKS_DISCO = new Set(['perdido', 'huerfano', 'roto']);

export function nombreCheck(check, ctx) {
	const clave = NOMBRES_CHECKS[check];
	return clave ? traductorDe(ctx)(clave) : String(check || '');
}

export function fraseCheck(check, ctx) {
	const clave = FRASES_CHECKS[check];
	return clave ? traductorDe(ctx)(clave) : '';
}

export function nombreMotivo(reason, ctx) {
	if (reason === null || reason === undefined || reason === '') return '';
	const clave = NOMBRES_MOTIVOS[reason];
	return clave ? traductorDe(ctx)(clave) : String(reason);
}

export function esCheckGrave(check) {
	return CHECKS_GRAVES.has(check);
}

export function totalGraves(salud) {
	if (!salud || !salud.cuentas || typeof salud.cuentas !== 'object') return 0;
	let total = 0;
	for (const check of CHECKS_GRAVES) {
		const valor = Number(salud.cuentas[check]);
		if (Number.isFinite(valor) && valor > 0) total += valor;
	}
	return total;
}

const FORMATO_DEFECTO = formatoDe(null);

export function cuentaHallazgos(cantidad, formato, ctx) {
	const n = Number(cantidad);
	const valor = Number.isFinite(n) ? Math.max(0, n) : 0;
	const fmt = formato || FORMATO_DEFECTO;
	return traductorDe(ctx)('biblioteca.salud.n_hallazgos', {
		n: valor,
		cantidad: fmt.cifra(valor),
	});
}

const ICONOS = {
	ok: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="1.9"/><path d="M8.5 12.5l2.2 2.2 4.8-5" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	visto: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	sync: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M20 12a8 8 0 0 1-14.3 4.9M4 12a8 8 0 0 1 14.3-4.9" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/><path d="M4 17v-4h4M20 7v4h-4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	archivo: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M6 3h8l4 4v14H6z" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/><path d="M14 3v4h4" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round"/></svg>',
	error: '!',
	vacio: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>',
};

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function crearIcono(documento, nombre, clase = '') {
	const span = crearElemento(documento, 'span', clase);
	if (nombre === 'error') span.textContent = '!';
	else span.innerHTML = ICONOS[nombre] || '';
	return span;
}

function crearVacio(documento, titulo, texto, icono = 'vacio') {
	const vacio = crearElemento(documento, 'div', 'vacio');
	const caja = crearElemento(documento, 'div', 'vacio-icono');
	if (icono === 'error') {
		caja.classList.add('salud-vacio-error');
		caja.textContent = '!';
	} else {
		caja.classList.add(`salud-vacio-${icono}`);
		caja.innerHTML = ICONOS[icono] || ICONOS.vacio;
	}
	vacio.appendChild(caja);
	vacio.appendChild(crearElemento(documento, 'div', 'vacio-titulo', titulo));
	if (texto) vacio.appendChild(crearElemento(documento, 'div', 'vacio-texto', texto));
	return vacio;
}

function minutosDesde(fecha) {
	if (!(fecha instanceof Date) || Number.isNaN(fecha.getTime())) return null;
	return Math.max(0, Math.floor((Date.now() - fecha.getTime()) / 60000));
}

function textoComprobado(salud, t) {
	const minutos = salud ? minutosDesde(salud.comprobado) : null;
	return minutos === null
		? t('biblioteca.salud.comprobado')
		: t('biblioteca.salud.comprobado_hace', { minutos });
}

function nombreBiblioteca(bibliotecas, id) {
	if (!id) return '';
	for (const biblioteca of bibliotecas || []) {
		if (biblioteca && biblioteca.id === id) return biblioteca.nombre || id;
	}
	return String(id);
}

function nombreDeRuta(ruta) {
	const texto = String(ruta || '');
	const limpio = texto.replace(/\/+$/, '');
	const partes = limpio.split('/');
	return partes[partes.length - 1] || texto;
}

function claveFila(fila, vistos) {
	const grupo = fila.group && typeof fila.group === 'object' && fila.group.id ? fila.group.id : '';
	const base = [
		fila.check || '',
		grupo,
		fila.item || '',
		fila.reason || '',
		fila.paths && fila.paths[0] ? fila.paths[0] : '',
	].join('|');
	const n = vistos.get(base) || 0;
	vistos.set(base, n + 1);
	return `${base}|${n}`;
}

function abrirCopia(ruta, documento, opciones, t) {
	const texto = String(ruta || '');
	return copiarAlPortapapeles(texto)
		.then(() => notificar(documento, opciones, t('biblioteca.comun.ruta_copiada')))
		.catch((error) => {
			const motivo = error && error.message ? error.message : String(error);
			notificar(documento, opciones, t('biblioteca.comun.error_copiar_ruta', { motivo }), true);
		});
}

class VistaPortadaSalud {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.documento = globalThis.document;
		this.destruido = false;
		this.saludActual = null;
		this.lineaEstado = null;
		this.intervalo = null;
		this.raiz = crearElemento(this.documento, 'div', 'salud salud-portada');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('biblioteca.salud.migas') }]);
			this.armazon.fijarControles(null);
		}
		this.pintar();
		this.desuscribir = this.almacen.alCambiar((evento) => {
			if (this.destruido) return;
			if (evento && evento.salud) this.pintar();
		});
		this.intervalo = setInterval(() => {
			if (!this.destruido) this.actualizarTiempo();
		}, 30000);
		if (this.intervalo && typeof this.intervalo.unref === 'function') this.intervalo.unref();
		return this;
	}

	pintar() {
		const documento = this.documento;
		const salud = this.almacen && typeof this.almacen.salud === 'function'
			? this.almacen.salud()
			: null;
		this.saludActual = salud;
		const cabecera = crearElemento(documento, 'header', 'bib-cab salud-cab');
		cabecera.appendChild(crearElemento(documento, 'h1', 'titulo-vista', this.t('biblioteca.salud.titulo')));
		let total = 0;
		if (salud) {
			if (salud.total !== null && salud.total !== undefined && Number.isFinite(Number(salud.total))) {
				total = Number(salud.total);
			}
			else if (salud.cuentas && typeof salud.cuentas === 'object') {
				for (const valor of Object.values(salud.cuentas)) {
					const numero = Number(valor);
					if (Number.isFinite(numero)) total += numero;
				}
			}
		}
		const cuenta = crearElemento(
			documento,
			'span',
			'bib-cuenta num salud-cab-cuenta',
			salud ? cuentaHallazgos(total, this.formato, this.t) : '',
		);
		cabecera.appendChild(cuenta);

		const contenido = documento.createDocumentFragment();
		contenido.appendChild(cabecera);
		contenido.appendChild(this.crearLineaEstado(salud));

		if (!salud) {
			contenido.appendChild(crearVacio(
				documento,
				this.t('biblioteca.salud.sin_comprobacion_titulo'),
				this.t('biblioteca.salud.sin_comprobacion_texto'),
			));
			this.raiz.replaceChildren(contenido);
			return;
		}

		for (const grupo of GRUPOS_SALUD) {
			contenido.appendChild(this.crearGrupo(salud, grupo));
		}
		this.raiz.replaceChildren(contenido);
	}

	crearLineaEstado(salud) {
		const documento = this.documento;
		const linea = crearElemento(documento, 'div', 'salud-estado-linea');
		linea.setAttribute('role', 'status');
		if (!salud) {
			linea.appendChild(crearElemento(documento, 'span', 'salud-estado-texto', this.t('biblioteca.salud.aun_sin_comprobar')));
		} else {
			const disco = salud.disco;
			if (disco === 'ok') {
				const icono = crearIcono(documento, 'ok', 'salud-estado-icono ok');
				icono.innerHTML = ICONOS.ok;
				linea.appendChild(icono);
				const texto = crearElemento(
					documento,
					'span',
					'salud-estado-texto',
					this.t('biblioteca.salud.disco_revisado', { texto: textoComprobado(salud, this.t) }),
				);
				linea.appendChild(texto);
				this.textoTiempo = texto;
			} else if (disco === 'error') {
				const icono = crearIcono(documento, 'error', 'salud-estado-icono danger');
				linea.appendChild(icono);
				const texto = crearElemento(documento, 'span', 'salud-estado-texto');
				const prefijo = crearElemento(
					documento,
					'span',
					'',
					this.t('biblioteca.salud.texto_prefijo', { texto: textoComprobado(salud, this.t) }),
				);
				const error = crearElemento(
					documento,
					'span',
					'salud-estado-error',
					this.t('biblioteca.salud.error_disco', { error: salud.error || this.t('biblioteca.salud.error_desconocido') }),
				);
				texto.append(prefijo, error);
				linea.appendChild(texto);
				this.textoTiempo = prefijo;
			} else {
				const icono = crearIcono(documento, 'sync', 'salud-estado-icono ember');
				icono.innerHTML = ICONOS.sync;
				linea.appendChild(icono);
				const texto = crearElemento(
					documento,
					'span',
					'salud-estado-texto',
					this.t('biblioteca.salud.comprobando_largo', { texto: textoComprobado(salud, this.t) }),
				);
				linea.appendChild(texto);
				this.textoTiempo = texto;
			}
		}
		const enlace = crearElemento(documento, 'a', 'accion salud-registro', this.t('biblioteca.salud.registro'));
		enlace.href = '/salud/borrados';
		enlace.setAttribute('href', '/salud/borrados');
		linea.appendChild(enlace);
		this.lineaEstado = linea;
		return linea;
	}

	actualizarTiempo() {
		if (!this.saludActual) return;
		const texto = textoComprobado(this.saludActual, this.t);
		if (this.saludActual.disco === 'ok') {
			if (this.textoTiempo) this.textoTiempo.textContent = this.t('biblioteca.salud.disco_revisado', { texto });
		} else if (this.saludActual.disco === 'error') {
			if (this.textoTiempo) this.textoTiempo.textContent = this.t('biblioteca.salud.texto_prefijo', { texto });
		} else if (this.textoTiempo) {
			this.textoTiempo.textContent = this.t('biblioteca.salud.comprobando_largo', { texto });
		}
	}

	crearGrupo(salud, grupo) {
		const documento = this.documento;
		const seccion = crearElemento(documento, 'section', 'salud-grupo');
		seccion.dataset.grupo = grupo.id;
		const cabecera = crearElemento(documento, 'div', 'salud-grupo-cab');
		cabecera.appendChild(crearElemento(documento, 'h2', 'seccion-h2', this.t(grupo.titulo)));
		let cantidadGrupo = 0;
		for (const check of grupo.checks) {
			const valor = salud.cuentas ? Number(salud.cuentas[check]) : 0;
			if (Number.isFinite(valor) && valor > 0) cantidadGrupo += valor;
		}
		cabecera.appendChild(crearElemento(documento, 'span', 'salud-grupo-cuenta num', cuentaHallazgos(cantidadGrupo, this.formato, this.t)));
		seccion.appendChild(cabecera);
		const rejilla = crearElemento(documento, 'div', 'salud-rejilla');
		for (const check of grupo.checks) {
			rejilla.appendChild(this.crearTarjeta(salud, check, grupo));
		}
		seccion.appendChild(rejilla);
		return seccion;
	}

	crearTarjeta(salud, check, grupo) {
		const documento = this.documento;
		const datosCheck = CHECKS_SALUD.find((entrada) => entrada.check === check) || {
			check,
			nombre: '',
			frase: '',
		};
		const nombreCheckActual = datosCheck.nombre ? this.t(datosCheck.nombre) : String(check);
		const fraseCheckActual = datosCheck.frase ? this.t(datosCheck.frase) : '';
		const cantidad = salud.cuentas ? Number(salud.cuentas[check]) : 0;
		const cuenta = Number.isFinite(cantidad) ? Math.max(0, cantidad) : 0;
		const discoPendiente = salud.disco === 'pendiente';
		const discoError = salud.disco === 'error';
		const afectadoPorDisco = CHECKS_DISCO.has(check);
		const mostrarPendiente = discoPendiente && afectadoPorDisco;
		const mostrarIncompleto = discoError && afectadoPorDisco;
		const pendienteSinDato = discoPendiente && (check === 'perdido' || check === 'huerfano');
		let textoCifra;
		let cero = false;
		let etiqueta = null;
		if (pendienteSinDato) {
			textoCifra = '—';
		} else {
			textoCifra = this.formato.cifra(cuenta);
			cero = cuenta === 0 && !mostrarPendiente && !mostrarIncompleto;
			if (cuenta === 0 && (mostrarPendiente || mostrarIncompleto)) textoCifra = '0';
		}
		if (mostrarPendiente) etiqueta = { texto: this.t('biblioteca.salud.comprobando'), clase: 'en-curso' };
		else if (mostrarIncompleto) etiqueta = { texto: this.t('biblioteca.salud.incompleto'), clase: 'error' };

		const tarjeta = documento.createElement('a');
		tarjeta.className = `salud-tarjeta${grupo.graves ? ' grave' : ''}${cuenta > 0 ? ' con-hallazgos' : ''}`;
		tarjeta.href = check === 'duplicado' ? '/salud/duplicado' : rutaSalud(check);
		tarjeta.setAttribute('href', tarjeta.href);
		tarjeta.dataset.check = check;
		let etiquetaAccesible;
		if (pendienteSinDato && mostrarPendiente) etiquetaAccesible = this.t('biblioteca.salud.aria.comprobando', { nombre: nombreCheckActual });
		else if (cero) etiquetaAccesible = this.t('biblioteca.salud.aria.ninguno', { nombre: nombreCheckActual });
		else {
			etiquetaAccesible = this.t('biblioteca.salud.aria.cuenta', { nombre: nombreCheckActual, cuenta: cuentaHallazgos(cuenta, this.formato, this.t) });
			if (mostrarPendiente) etiquetaAccesible = this.t('biblioteca.salud.aria.pendiente', { base: etiquetaAccesible });
			else if (mostrarIncompleto) etiquetaAccesible = this.t('biblioteca.salud.aria.incompleto', { base: etiquetaAccesible });
		}
		tarjeta.setAttribute('aria-label', etiquetaAccesible);
		const fraseId = `salud-frase-${check}`;
		tarjeta.setAttribute('aria-describedby', fraseId);

		const fila = crearElemento(documento, 'div', 'salud-tarjeta-fila1');
		fila.appendChild(crearElemento(documento, 'span', 'salud-tarjeta-nombre', nombreCheckActual));
		if (etiqueta) {
			fila.appendChild(crearElemento(
				documento,
				'span',
				`etiqueta-estado ${etiqueta.clase}`,
				etiqueta.texto,
			));
		}
		const cifra = crearElemento(documento, 'span', `salud-tarjeta-cifra num${cero ? ' cero' : ''}`);
		if (cero) {
			const visto = crearIcono(documento, 'visto', 'salud-tarjeta-visto');
			cifra.appendChild(visto);
		}
		cifra.appendChild(crearElemento(documento, 'span', '', textoCifra));
		fila.appendChild(cifra);

		const frase = crearElemento(documento, 'div', 'salud-tarjeta-frase', fraseCheckActual);
		frase.id = fraseId;
		tarjeta.append(fila, frase);
		return tarjeta;
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) this.desuscribir();
		if (this.intervalo) clearInterval(this.intervalo);
		this.raiz.remove();
	}
}

class VistaListaSalud {
	constructor(opciones) {
		if (!opciones || typeof opciones.navegar !== 'function') {
			throw new TypeError('La vista de salud necesita una función navegar');
		}
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta || {};
		this.check = this.ruta.check || '';
		this.motivo = this.ruta.motivo || '';
		this.biblioteca = this.ruta.biblioteca || '';
		this.foco = this.ruta.foco || '';
		this.contenidoEl = opciones.contenidoEl;
		this.vistaEl = opciones.vistaEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.navegar = opciones.navegar;
		this.dpr = opciones.dpr || 1;
		this.tostar = opciones.tostar;
		this.documento = globalThis.document;
		this.destruido = false;
		this.virtual = null;
		this.cargandoSalud = false;
		this.errorSalud = null;
		this.menuAbierto = null;
		this.focoAplicado = false;
		this.raiz = crearElemento(this.documento, 'div', 'salud salud-lista');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([
				{ texto: this.t('biblioteca.salud.migas'), href: '/salud' },
				{ texto: nombreCheck(this.check, this.t) },
			]);
			this.armazon.fijarControles(null);
		}
		this.pintar();
		this.desuscribir = this.almacen.alCambiar((evento) => {
			if (this.destruido) return;
			if (evento && (evento.salud || evento.ids || evento.bibliotecas)) {
				if (evento.salud) this.errorSalud = null;
				this.pintar();
			}
		});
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
					this.errorSalud = error && error.message ? error.message : String(error);
					console.error('No se pudieron cargar los hallazgos de salud:', error);
					if (!this.destruido) this.pintar();
				},
			);
	}

	reintentarSalud() {
		if (this.cargandoSalud) return;
		this.errorSalud = null;
		if (!this.destruido) this.pintar();
		if (!this.cargandoSalud) this.pedirSalud();
	}

	irConFiltros() {
		const url = rutaSalud(this.check, {
			motivo: this.motivo,
			biblioteca: this.biblioteca,
			foco: this.foco,
		});
		this.navegar(url, { reemplazar: true });
	}

	cambiarFiltro(clave, valor) {
		if (clave === 'motivo') this.motivo = valor || '';
		else if (clave === 'biblioteca') this.biblioteca = valor || '';
		this.menuAbierto = null;
		this.foco = '';
		this.focoAplicado = false;
		this.irConFiltros();
		if (!this.destruido) this.pintar({ scrollTop: 0 });
	}

	quitarFiltros() {
		this.motivo = '';
		this.biblioteca = '';
		this.menuAbierto = null;
		this.irConFiltros();
		if (!this.destruido) this.pintar({ scrollTop: 0 });
	}

	pintar(opciones = {}) {
		if (this.destruido) return;
		const documento = this.documento;
		const scrollPrevio = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop)
			? this.vistaEl.scrollTop
			: null;
		const activo = documento.activeElement;
		const focoActivo = activo && activo._original && activo._original.item
			? activo._original.item
			: null;
		if (this.virtual) {
			this.virtual.destruir();
			this.virtual = null;
		}
		const salud = this.almacen && typeof this.almacen.salud === 'function'
			? this.almacen.salud()
			: null;
		const todas = this.almacen && typeof this.almacen.hallazgos === 'function'
			? this.almacen.hallazgos(this.check)
			: [];
		const cargado = todas !== null;
		const bibliotecas = this.almacen && typeof this.almacen.bibliotecas === 'function'
			? this.almacen.bibliotecas() || []
			: [];
		const filtradas = cargado
			? todas.filter((fila) => {
				if (this.motivo && fila.reason !== this.motivo) return false;
				if (this.biblioteca && fila.library !== this.biblioteca) return false;
				return true;
			})
			: [];

		const contenido = documento.createDocumentFragment();
		contenido.appendChild(this.crearCabecera({
			salud,
			todas,
			cargado,
			filtradas,
			bibliotecas,
		}));

		if (!cargado) {
			if (this.errorSalud) {
				const vacio = crearVacio(
					documento,
					this.t('biblioteca.salud.error_cargar_titulo'),
					this.t('biblioteca.salud.error_cargar_texto', { error: this.errorSalud }),
				);
				const boton = crearElemento(documento, 'button', 'btn', this.t('biblioteca.comun.reintentar'));
				boton.type = 'button';
				boton.addEventListener('click', () => this.reintentarSalud());
				vacio.appendChild(boton);
				contenido.appendChild(vacio);
				this.raiz.replaceChildren(contenido);
				return;
			}
			this.pintarEsqueleto(contenido);
			this.raiz.replaceChildren(contenido);
			this.pedirSalud();
			return;
		}

		const total = todas.length;
		if (!filtradas.length) {
			contenido.appendChild(this.crearVacioLista(salud, total));
			this.raiz.replaceChildren(contenido);
			if (this.vistaEl) this.vistaEl.scrollTop = 0;
			return;
		}

		const tabla = crearElemento(documento, 'div', 'salud-tabla');
		const cabeceraTabla = crearElemento(documento, 'div', 'salud-cab-tabla');
		const columnas = ['', this.t('biblioteca.salud.col.titulo'), this.t('biblioteca.salud.col.anio'), this.t('biblioteca.salud.col.biblioteca'), this.t('biblioteca.salud.col.motivo')];
		for (const columna of columnas) {
			const celda = crearElemento(documento, 'span', `rotulo${columna === columnas[2] ? ' col-der' : ''}`, columna);
			cabeceraTabla.appendChild(celda);
		}
		tabla.appendChild(cabeceraTabla);
		const cuerpo = crearElemento(documento, 'div', 'salud-cuerpo');
		tabla.appendChild(cuerpo);
		contenido.appendChild(tabla);
		this.raiz.replaceChildren(contenido);

		const vistos = new Map();
		const filas = filtradas.map((fila, indice) => ({
			...fila,
			id: claveFila(fila, vistos),
			__original: fila,
			__indice: indice,
		}));
		this.filas = filas;
		this.bibliotecasPorId = new Map();
		for (const biblioteca of bibliotecas) {
			if (biblioteca && biblioteca.id !== undefined) this.bibliotecasPorId.set(biblioteca.id, biblioteca.nombre || biblioteca.id);
		}
		this.cuerpo = cuerpo;
		this.nodoSinEnlace = !filtradas.some((fila) => fila.item);
		this.virtual = new Virtual({
			vista: this.vistaEl,
			contenedor: cuerpo,
			modo: 'lista',
			crearNodo: () => this.crearNodoFila(),
			pintarNodo: (nodo, fila) => this.pintarNodoFila(nodo, fila),
		});
		this.virtual.fijarFilas(filas);
		if (this.vistaEl) {
			let destino = Number.isFinite(opciones.scrollTop) ? opciones.scrollTop : scrollPrevio;
			if (!this.focoAplicado && this.foco) {
				const indice = filas.findIndex((fila) => fila.__original.item === this.foco);
				if (indice >= 0) {
					destino = Math.max(0, (indice - 1) * 48);
					this.virtual.enfocado = indice;
				}
				this.focoAplicado = true;
			}
			if (Number.isFinite(destino) && destino !== null) this.vistaEl.scrollTop = destino;
			this.virtual.render();
			if (focoActivo && !this.foco) {
				const nodoActivo = [...this.virtual.nodos.values()].find((nodo) => (
					nodo._original && String(nodo._original.item) === String(focoActivo)
				));
				if (nodoActivo && typeof nodoActivo.focus === 'function') {
					nodoActivo.focus({ preventScroll: true });
				}
			}
		}
	}

	pintarEsqueleto(contenido) {
		const documento = this.documento;
		const tabla = crearElemento(documento, 'div', 'salud-tabla');
		const cabecera = crearElemento(documento, 'div', 'salud-cab-tabla');
		const columnas = ['', this.t('biblioteca.salud.col.titulo'), this.t('biblioteca.salud.col.anio'), this.t('biblioteca.salud.col.biblioteca'), this.t('biblioteca.salud.col.motivo')];
		for (const columna of columnas) {
			cabecera.appendChild(crearElemento(documento, 'span', 'rotulo', columna));
		}
		tabla.appendChild(cabecera);
		const cuerpo = crearElemento(documento, 'div', 'salud-cuerpo');
		cuerpo.style.height = `${8 * 48}px`;
		for (let i = 0; i < 8; i++) {
			const fila = crearElemento(documento, 'div', 'fila-salud vacia');
			fila.style.position = 'absolute';
			fila.style.top = `${i * 48}px`;
			fila.style.height = '48px';
			cuerpo.appendChild(fila);
		}
		tabla.appendChild(cuerpo);
		contenido.appendChild(tabla);
	}

	crearCabecera({ salud, todas, cargado, filtradas, bibliotecas }) {
		const documento = this.documento;
		const cabecera = crearElemento(documento, 'header', 'salud-lista-cab');
		const filaTitulo = crearElemento(documento, 'div', 'salud-lista-titulo');
		filaTitulo.appendChild(crearElemento(documento, 'h1', 'titulo-vista', nombreCheck(this.check, this.t)));
		let cuentaTexto = '';
		const activo = !!(this.motivo || this.biblioteca);
		if (cargado) {
			cuentaTexto = activo
				? this.t('biblioteca.salud.de_total', { parte: this.formato.cifra(filtradas.length), total: this.formato.cifra(todas.length) })
				: cuentaHallazgos(todas.length, this.formato, this.t);
		} else if (salud && salud.cuentas) {
			const totalMeta = Number(salud.cuentas[this.check]) || 0;
			cuentaTexto = activo
				? this.t('biblioteca.salud.de_total', { parte: this.formato.cifra(0), total: this.formato.cifra(totalMeta) })
				: cuentaHallazgos(totalMeta, this.formato, this.t);
		}
		filaTitulo.appendChild(crearElemento(documento, 'span', 'salud-lista-cuenta num', cuentaTexto));
		cabecera.appendChild(filaTitulo);
		cabecera.appendChild(crearElemento(documento, 'p', 'salud-lista-frase', fraseCheck(this.check, this.t)));
		if (cargado) {
			const filtros = crearElemento(documento, 'div', 'salud-filtros');
			if (!CHECKS_UN_MOTIVO.has(this.check)) {
				const motivos = new Map();
				for (const fila of todas) {
					const clave = fila.reason || '';
					motivos.set(clave, (motivos.get(clave) || 0) + 1);
				}
				const opciones = [{ valor: '', nombre: this.t('biblioteca.salud.todos'), cuenta: todas.length }];
				for (const [valor, cuenta] of [...motivos.entries()].sort((a, b) => (
					nombreMotivo(a[0], this.t).localeCompare(nombreMotivo(b[0], this.t), this.ctx && this.ctx.idioma ? this.ctx.idioma : 'es')
				))) {
					opciones.push({ valor, nombre: nombreMotivo(valor, this.t), cuenta });
				}
				filtros.appendChild(this.crearFiltro({
					clave: 'motivo',
					etiqueta: this.t('biblioteca.salud.col.motivo'),
					actual: this.motivo,
					nombreActual: this.motivo ? nombreMotivo(this.motivo, this.t) : this.t('biblioteca.salud.todos'),
					opciones,
				}));
			}
			const idsBibliotecas = new Set(todas.map((fila) => fila.library).filter(Boolean));
			if (idsBibliotecas.size > 1) {
				const cuentas = new Map();
				for (const fila of todas) {
					const id = fila.library || '';
					cuentas.set(id, (cuentas.get(id) || 0) + 1);
				}
				const opciones = [{ valor: '', nombre: this.t('biblioteca.salud.todas'), cuenta: todas.length }];
				for (const [valor, cuenta] of [...cuentas.entries()].sort((a, b) => (
					nombreBiblioteca(bibliotecas, a[0]).localeCompare(nombreBiblioteca(bibliotecas, b[0]), this.ctx && this.ctx.idioma ? this.ctx.idioma : 'es')
				))) {
					opciones.push({ valor, nombre: nombreBiblioteca(bibliotecas, valor), cuenta });
				}
				filtros.appendChild(this.crearFiltro({
					clave: 'biblioteca',
					etiqueta: this.t('biblioteca.salud.col.biblioteca'),
					actual: this.biblioteca,
					nombreActual: this.biblioteca ? nombreBiblioteca(bibliotecas, this.biblioteca) : this.t('biblioteca.salud.todas'),
					opciones,
				}));
			}
			cabecera.appendChild(filtros);
		}
		return cabecera;
	}

	crearFiltro({ clave, etiqueta, actual, nombreActual, opciones }) {
		const documento = this.documento;
		const envoltorio = crearElemento(documento, 'div', 'salud-filtro');
		const boton = crearElemento(documento, 'button', 'accion', `${etiqueta}: ${nombreActual}`);
		boton.type = 'button';
		boton.setAttribute('aria-haspopup', 'menu');
		boton.setAttribute('aria-expanded', 'false');
		boton.setAttribute('aria-label', this.t('biblioteca.salud.filtrar_por', { etiqueta: etiqueta.toLocaleLowerCase(this.ctx && this.ctx.idioma), nombre: nombreActual }));
		const menu = crearElemento(documento, 'div', 'menu-orden salud-menu');
		menu.hidden = true;
		menu.setAttribute('role', 'menu');
		for (const opcion of opciones) {
			const item = crearElemento(documento, 'button', 'menu-item');
			item.type = 'button';
			item.setAttribute('role', 'menuitemradio');
			item.setAttribute('aria-checked', opcion.valor === actual ? 'true' : 'false');
			item.dataset.valor = opcion.valor;
			if (clave === 'motivo') item.dataset.motivo = opcion.valor;
			else item.dataset.biblioteca = opcion.valor;
			const nombre = crearElemento(documento, 'span', '', opcion.nombre);
			const cuenta = crearElemento(documento, 'span', 'menu-cuenta num', this.formato.cifra(opcion.cuenta));
			const check = crearIcono(documento, 'visto', 'menu-check');
			item.append(nombre, cuenta, check);
			item.addEventListener('click', (evento) => {
				if (evento && typeof evento.stopPropagation === 'function') evento.stopPropagation();
				this.cambiarFiltro(clave, opcion.valor);
			});
			menu.appendChild(item);
		}
		menu.addEventListener('click', (evento) => { if (evento && typeof evento.stopPropagation === 'function') evento.stopPropagation(); });
		boton.addEventListener('click', (evento) => {
			if (evento && typeof evento.stopPropagation === 'function') evento.stopPropagation();
			const estabaAbierto = !menu.hidden;
			this.cerrarMenus();
			if (estabaAbierto) return;
			menu.hidden = false;
			boton.setAttribute('aria-expanded', 'true');
			this.menuAbierto = () => {
				menu.hidden = true;
				boton.setAttribute('aria-expanded', 'false');
			};
		});
		envoltorio.append(boton, menu);
		return envoltorio;
	}

	cerrarMenus() {
		if (this.menuAbierto) {
			const cerrar = this.menuAbierto;
			this.menuAbierto = null;
			cerrar();
		}
	}

	crearVacioLista(salud, total) {
		const documento = this.documento;
		const activo = !!(this.motivo || this.biblioteca);
		const comprobando = !activo
			&& salud && salud.disco === 'pendiente'
			&& (this.check === 'perdido' || this.check === 'huerfano');
		let vacio;
		if (activo) {
			vacio = crearVacio(documento, this.t('biblioteca.salud.nada_filtro_titulo'), this.t('biblioteca.salud.nada_filtro_texto'));
			const boton = crearElemento(documento, 'button', 'accion', this.t('biblioteca.salud.quitar_filtros'));
			boton.type = 'button';
			boton.addEventListener('click', () => this.quitarFiltros());
			vacio.appendChild(boton);
		} else if (comprobando) {
			vacio = crearVacio(
				documento,
				this.t('biblioteca.salud.comprobando_disco_titulo'),
				this.t('biblioteca.salud.comprobando_disco_texto'),
				'sync',
			);
		} else {
			const minutos = salud ? minutosDesde(salud.comprobado) : null;
			const texto = minutos === null
				? this.t('biblioteca.salud.ninguna_ultima')
				: this.t('biblioteca.salud.ninguna_hace', { minutos });
			vacio = crearVacio(documento, this.t('biblioteca.salud.todo_orden'), texto, 'ok');
		}
		return vacio;
	}

	crearNodoFila() {
		const documento = this.documento;
		const nodo = documento.createElement(this.nodoSinEnlace ? 'div' : 'a');
		nodo.className = 'fila-salud';
		const mini = crearElemento(documento, 'span', 'salud-mini');
		const portada = crearPortada();
		const placeholder = crearElemento(documento, 'span', 'salud-mini-vacia');
		placeholder.innerHTML = ICONOS.archivo;
		placeholder.hidden = true;
		mini.append(portada, placeholder);
		const texto = crearElemento(documento, 'span', 'fila-salud-texto');
		const titulo = crearElemento(documento, 'span', 'fila-salud-titulo');
		const detalle = crearElemento(documento, 'span', 'fila-salud-detalle');
		texto.append(titulo, detalle);
		const anio = crearElemento(documento, 'span', 'fila-salud-anio num');
		const bib = crearElemento(documento, 'span', 'fila-salud-bib');
		const motivo = crearElemento(documento, 'span', 'fila-salud-motivo');
		const etiqueta = crearElemento(documento, 'span', 'etiqueta-motivo');
		motivo.appendChild(etiqueta);
		nodo.append(mini, texto, anio, bib, motivo);
		nodo._campos = { portada, placeholder, titulo, detalle, anio, bib, etiqueta };
		const activarCopia = () => {
			const original = nodo._original;
			if (!original || original.item) return;
			const ruta = original.paths && original.paths[0] ? original.paths[0] : '';
			if (!ruta) return;
			abrirCopia(ruta, documento, { tostar: this.tostar }, this.t);
		};
		nodo.addEventListener('click', (evento) => {
			const original = nodo._original;
			if (!original || original.item) return;
			if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
			activarCopia();
		});
		nodo.addEventListener('keydown', (evento) => {
			const original = nodo._original;
			if (!original || original.item) return;
			if (evento.key === 'Enter' || evento.key === ' ') {
				if (typeof evento.preventDefault === 'function') evento.preventDefault();
				activarCopia();
			}
		});
		return nodo;
	}

	pintarNodoFila(nodo, fila) {
		const documento = this.documento;
		const original = fila.__original;
		nodo._original = original;
		const campos = nodo._campos;
		const itemId = original.item ? String(original.item) : '';
		const item = itemId
			? ((this.almacen.elemento && this.almacen.elemento(itemId))
				|| (this.almacen.ficha && this.almacen.ficha(itemId))
				|| null)
			: null;
		const esDuplicado = original.check === 'duplicado' || this.check === 'duplicado';
		const grupoId = original.group && original.group.id ? original.group.id : '';
		let destino = null;
		if (itemId) {
			destino = esDuplicado && grupoId
				? rutaDuplicado(grupoId)
				: rutaElemento(itemId);
		}
		if (destino) {
			nodo.href = destino;
			nodo.setAttribute('href', destino);
			nodo.dataset.elemento = itemId;
		} else {
			delete nodo.href;
			nodo.removeAttribute('href');
		}
		const esFoco = !!(this.foco && original.item === this.foco);
		nodo.className = `fila-salud${esFoco ? ' sel' : ''}${itemId ? '' : ' huerfano'}`;
		let titulo;
		let detalle;
		let anio = '';
		if (itemId) {
			campos.placeholder.hidden = true;
			campos.portada.hidden = false;
			const kind = item ? item.kind : '';
			const ancho = kind === 'video' || kind === 'episode' ? 48 : 32;
			const alto = kind === 'video' || kind === 'episode' ? 27 : 48;
			const url = item && item.img && typeof this.almacen.miniatura === 'function'
				? this.almacen.miniatura(item, elegirAnchoMiniatura(ancho, this.dpr))
				: '';
			pintarPortada(campos.portada, item || { id: itemId, title: '', color: '' }, {
				ancho,
				alto,
				redonda: false,
				url,
			});
			titulo = item && item.title ? item.title : itemId;
			if (item && item.year !== null && item.year !== undefined) anio = String(item.year);
			if (original.detail && String(original.detail).trim()) {
				detalle = String(original.detail);
				campos.detalle.classList.remove('num');
			} else {
				detalle = original.paths && original.paths.length ? String(original.paths[0]) : '';
				campos.detalle.classList.add('num');
			}
			nodo.setAttribute('aria-label', [titulo, anio, detalle].filter(Boolean).join(' · '));
		} else {
			campos.portada.hidden = true;
			campos.placeholder.hidden = false;
			const ruta = original.paths && original.paths.length ? String(original.paths[0]) : '';
			titulo = ruta ? nombreDeRuta(ruta) : (original.detail || this.t('biblioteca.salud.huerfano'));
			detalle = ruta || original.detail || '';
			campos.detalle.classList.add('num');
			nodo.setAttribute('aria-label', ruta || titulo);
		}
		campos.titulo.textContent = titulo || '';
		campos.detalle.textContent = detalle || '';
		campos.anio.textContent = anio;
		campos.bib.textContent = original.library
			? (this.bibliotecasPorId && this.bibliotecasPorId.get(original.library))
				|| nombreBiblioteca([], original.library)
			: '';
		campos.etiqueta.textContent = nombreMotivo(original.reason, this.t);
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		this.cerrarMenus();
		if (this.desuscribir) this.desuscribir();
		if (this.virtual) this.virtual.destruir();
		this.raiz.remove();
	}
}

export function montarSalud(opciones) {
	const ruta = opciones && opciones.ruta ? opciones.ruta : {};
	if (ruta.check) return new VistaListaSalud(opciones).iniciar();
	return new VistaPortadaSalud(opciones).iniciar();
}
