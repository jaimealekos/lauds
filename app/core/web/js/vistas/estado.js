// Vista de estado: sincronización, NAS, trabajador y relectura de Plex.
import { intentar } from './comun.js';
import { formatoDe } from '../formato.js';

const ICONOS = {
	ok: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="1.9"/><path d="M8.5 12.5l2.2 2.2 4.8-5" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	sync: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M20 12a8 8 0 0 1-14.3 4.9M4 12a8 8 0 0 1 14.3-4.9" stroke="currentColor" stroke-width="1.9" stroke-linecap="round"/><path d="M4 17v-4h4M20 7v4h-4" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	offline: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 3l18 18M7 17h9a4 4 0 0 0 2.5-7.1A5.5 5.5 0 0 0 9 7.5M6.5 9.5A4 4 0 0 0 7 17" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>',
	spinner: '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>',
};

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function crearTextoNodo(documento, texto) {
	if (typeof documento.createTextNode === 'function') return documento.createTextNode(texto);
	const span = documento.createElement('span');
	span.textContent = texto;
	return span;
}

class VistaEstado {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.formato = formatoDe(opciones.ctx);
		this.api = opciones.api;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.documento = globalThis.document;
		this.destruido = false;
		this.estadoNas = null;
		this.estadoLocal = null;
		this.ultimoContacto = Date.now();
		this.releyendo = false;
		this.latencia = null;
		this.campos = {};
		this.desuscribirEstado = null;
		this.intervaloConexion = null;
		this.crearEstructura();
	}

	crearEstructura() {
		const documento = this.documento;
		this.raiz = crearElemento(documento, 'div', 'estado');
		const cabecera = crearElemento(documento, 'header', 'bib-cab estado-cab');
		cabecera.appendChild(crearElemento(documento, 'h1', 'titulo-vista', this.t('core.estado.titulo')));
		this.raiz.appendChild(cabecera);
		this.errorGeneral = crearElemento(documento, 'p', 'error-accion');
		this.errorGeneral.hidden = true;
		this.raiz.appendChild(this.errorGeneral);
		this.columna = crearElemento(documento, 'div', 'estado-columna');
		this.raiz.appendChild(this.columna);
		this.crearGrupos();
		this.crearAcciones();
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	crearGrupos() {
		this.crearGrupo(this.t('core.estado.grupo.sincronizacion'), [
			['version', this.t('core.estado.campo.version')],
			['lectura', this.t('core.estado.campo.lectura')],
			['paquetes', this.t('core.estado.campo.paquetes')],
			['miniaturas', this.t('core.estado.campo.miniaturas')],
			['espejo', this.t('core.estado.campo.espejo')],
			['baseCine', this.t('core.estado.campo.base_cine')],
		]);
		this.crearGrupo(this.t('core.estado.grupo.nas'), [
			['direccion', this.t('core.estado.campo.direccion')],
			['conexion', this.t('core.estado.campo.conexion')],
			['respuesta', this.t('core.estado.campo.respuesta')],
			['latencia', this.t('core.estado.campo.latencia')],
		]);
		this.crearGrupo(this.t('core.estado.grupo.trabajador'), [
			['compresion', this.t('core.estado.campo.compresion')],
			['descargas', this.t('core.estado.campo.descargas')],
		]);
	}

	crearGrupo(titulo, filas) {
		const documento = this.documento;
		const seccion = crearElemento(documento, 'section', 'estado-grupo');
		seccion.appendChild(crearElemento(documento, 'h2', 'seccion-h2', titulo));
		const lista = crearElemento(documento, 'dl', 'estado-lista');
		for (const [clave, etiqueta] of filas) {
			const fila = crearElemento(documento, 'div', 'estado-fila');
			fila.appendChild(crearElemento(documento, 'dt', 'estado-etiqueta', etiqueta));
			const valor = crearElemento(documento, 'dd', 'estado-valor', '—');
			fila.appendChild(valor);
			lista.appendChild(fila);
			this.campos[clave] = valor;
		}
		seccion.appendChild(lista);
		this.columna.appendChild(seccion);
	}

	crearAcciones() {
		const documento = this.documento;
		const acciones = crearElemento(documento, 'div', 'estado-acciones');
		this.boton = crearElemento(documento, 'button', 'btn primary', this.t('core.estado.releer'));
		this.boton.type = 'button';
		const enlace = crearElemento(documento, 'a', 'accion', this.t('core.estado.descargas'));
		enlace.href = '/descargas';
		acciones.append(this.boton, enlace);
		this.raiz.appendChild(acciones);
		this.errorAccion = crearElemento(documento, 'p', 'error-accion');
		this.errorAccion.hidden = true;
		this.raiz.appendChild(this.errorAccion);
		this.razonDesactivado = crearElemento(documento, 'p', 'razon-desactivado', this.t('core.estado.sin_conexion_razon'));
		this.razonDesactivado.hidden = true;
		this.raiz.appendChild(this.razonDesactivado);
		this.boton.addEventListener('click', () => this.releer());
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('core.estado.titulo') }]);
			this.armazon.fijarControles(null);
		}
		this.suscribir();
		this.intervaloConexion = setInterval(() => {
			if (!this.destruido) this.actualizarConexion();
		}, 30000);
		if (this.intervaloConexion && typeof this.intervaloConexion.unref === 'function') {
			this.intervaloConexion.unref();
		}
		this.pintarNas();
		this.pintarLocal();
		this.pintarBaseCine();
		this.actualizarConexion();
		this.cargar();
		return this;
	}

	estadoRed() {
		return this.almacen && this.almacen.estado
			? this.almacen.estado
			: { red: 'conectado' };
	}

	datosConexion() {
		const estado = this.estadoRed();
		if (estado.red === 'sin_conexion') {
			return { icono: 'offline', clase: 'danger', texto: this.t('core.estado.sin_conexion') };
		}
		if (estado.red === 'sincronizando') {
			return { icono: 'sync', clase: 'ember', texto: this.t('core.estado.actualizando') };
		}
		const minutos = Math.max(0, Math.floor((Date.now() - this.ultimoContacto) / 60000));
		return { icono: 'ok', clase: 'ok', texto: this.t('core.estado.al_dia', { minutos }) };
	}

	actualizarConexion() {
		const datos = this.datosConexion();
		if (this.campos.conexion) {
			const iconoEl = crearElemento(this.documento, 'span', `estado-icono ${datos.clase}`);
			iconoEl.innerHTML = ICONOS[datos.icono];
			const textoEl = crearElemento(this.documento, 'span', 'estado-conexion-texto', datos.texto);
			this.campos.conexion.textContent = '';
			this.campos.conexion.replaceChildren(iconoEl, textoEl);
		}
		const sinConexion = this.estadoRed().red === 'sin_conexion';
		this.boton.disabled = this.releyendo || sinConexion;
		this.razonDesactivado.hidden = !sinConexion;
	}

	versionCatalogo() {
		if (!this.estadoNas) return (this.almacen && this.almacen.version) || '';
		if (this.estadoNas.sync && this.estadoNas.sync.version) return this.estadoNas.sync.version;
		return this.estadoNas.version || (this.almacen && this.almacen.version) || '';
	}

	fechaHora(valor) {
		if (!valor) return '';
		const fecha = valor instanceof Date ? valor : new Date(valor);
		if (Number.isNaN(fecha.getTime())) return String(valor);
		return this.formato.fecha(fecha, {
			day: '2-digit',
			month: '2-digit',
			year: 'numeric',
			hour: '2-digit',
			minute: '2-digit',
		});
	}

	textoLectura(catalogo) {
		if (!catalogo.read_at) return '—';
		const duracion = Number(catalogo.last_duration_ms) > 0
			? ` · ${this.formato.duracion(Number(catalogo.last_duration_ms))}`
			: '';
		return `${this.fechaHora(catalogo.read_at)}${duracion}`;
	}

	pintarNas() {
		if (!this.estadoNas) return;
		this.campos.version.textContent = this.versionCatalogo() || '—';
		const catalogo = this.estadoNas.catalog || {};
		this.campos.lectura.textContent = this.textoLectura(catalogo);
		const trabajadores = this.estadoNas.workers || {};
		this.campos.compresion.textContent = trabajadores.compression === 'ok'
			? this.t('core.estado.en_marcha')
			: (trabajadores.compression ? this.t('core.estado.no_responde') : '—');
		this.campos.descargas.textContent = trabajadores.downloads === 'ok'
			? this.t('core.estado.en_marcha')
			: (trabajadores.downloads ? this.t('core.estado.no_responde') : '—');
		const direccion = globalThis.location && (globalThis.location.host || globalThis.location.origin)
			? (globalThis.location.host || globalThis.location.origin)
			: '';
		this.campos.direccion.textContent = direccion || '—';
		if (!this.estadoLocal && (catalogo.last_finished || catalogo.read_at)) {
			this.campos.respuesta.textContent = this.fechaHora(catalogo.last_finished || catalogo.read_at);
		}
		if (this.latencia !== null) this.campos.latencia.textContent = `${this.formato.cifra(this.latencia)} ms`;
	}

	textoPaquetes(local) {
		const pendientes = Number(local.pendientes);
		if (local.paquetes && Number.isFinite(Number(local.paquetes.totales))) {
			return `${this.formato.cifra(local.paquetes.locales)} / ${this.formato.cifra(local.paquetes.totales)}`;
		}
		if (!Number.isFinite(pendientes)) return '—';
		return pendientes === 0
			? this.t('core.estado.al_dia_local')
			: this.t('core.estado.pendientes', { n: pendientes, cantidad: this.formato.cifra(pendientes) });
	}

	textoMiniaturas(local) {
		if (!local.miniaturas) return '—';
		const hechas = Number(local.miniaturas.hechas);
		const total = Number(local.miniaturas.total);
		if (!Number.isFinite(hechas) || !Number.isFinite(total)) return '—';
		return `${this.formato.cifra(hechas)} / ${this.formato.cifra(total)}`;
	}

	pintarLocal() {
		if (!this.estadoLocal) {
			this.campos.paquetes.textContent = '—';
			this.campos.miniaturas.textContent = '—';
			this.campos.espejo.textContent = this.t('core.estado.navegador_sin_espejo');
			return;
		}
		this.campos.paquetes.textContent = this.textoPaquetes(this.estadoLocal);
		this.campos.miniaturas.textContent = this.textoMiniaturas(this.estadoLocal);
		this.campos.espejo.textContent = '127.0.0.1:32519';
		if (this.estadoLocal.ultimo_contacto) {
			this.campos.respuesta.textContent = this.fechaHora(this.estadoLocal.ultimo_contacto);
		}
	}

	fechaBaseCine(valor) {
		if (!(valor instanceof Date) || Number.isNaN(valor.getTime())) return '';
		return this.formato.fecha(Math.floor(valor.getTime() / 1000));
	}

	pintarBaseCine() {
		const valor = this.campos.baseCine;
		if (!valor) return;
		let cine = null;
		if (this.almacen && typeof this.almacen.cine === 'function') {
			try {
				cine = this.almacen.cine();
			} catch (error) {
				console.error('No se pudo leer el estado de la base de cine:', error);
				cine = null;
			}
		}
		valor.replaceChildren();
		valor.classList.remove('sin-base', 'base-cine');
		if (!cine) {
			valor.textContent = this.t('core.estado.sin_base');
			valor.classList.add('sin-base');
			return;
		}
		valor.classList.add('base-cine');
		const titulos = Math.max(0, Number(cine.titulos) || 0);
		const cifra = crearElemento(this.documento, 'span', '', '');
		cifra.appendChild(crearElemento(
			this.documento,
			'span',
			'num',
			this.formato.cifra(titulos),
		));
		cifra.appendChild(crearTextoNodo(this.documento, ` ${this.t('core.estado.titulos', { n: titulos })}`));
		valor.appendChild(cifra);
		const fecha = this.fechaBaseCine(cine.construida);
		if (fecha) {
			const punto = crearElemento(this.documento, 'span', 'estado-punto');
			punto.setAttribute('aria-hidden', 'true');
			valor.append(punto, crearElemento(this.documento, 'span', '', this.t('core.estado.construida', { fecha })));
		}
	}

	cargarNas() {
		if (!this.api || typeof this.api.estado !== 'function') return;
		const inicio = Date.now();
		intentar(() => this.api.estado())
			.then((respuesta) => {
				if (this.destruido) return;
				this.estadoNas = respuesta || {};
				this.latencia = Math.max(0, Date.now() - inicio);
				this.errorGeneral.hidden = true;
				this.errorGeneral.textContent = '';
				this.pintarNas();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo leer el estado del NAS:', error);
				this.errorGeneral.textContent = this.t('core.estado.error_nas', { error: mensajeDe(error) });
				this.errorGeneral.hidden = false;
			});
	}

	cargarLocal() {
		if (!this.api || typeof this.api.estadoLocal !== 'function') {
			this.estadoLocal = null;
			this.pintarLocal();
			return;
		}
		intentar(() => this.api.estadoLocal())
			.then((respuesta) => {
				if (this.destruido) return;
				this.estadoLocal = respuesta || null;
				this.pintarLocal();
			})
			.catch((error) => {
				if (this.destruido) return;
				this.estadoLocal = null;
				this.pintarLocal();
				console.error('No se pudo leer el estado local:', error);
				this.errorGeneral.textContent = this.t('core.estado.error_local', { error: mensajeDe(error) });
				this.errorGeneral.hidden = false;
			});
	}

	cargar() {
		this.cargarNas();
		this.cargarLocal();
	}

	releer() {
		if (this.releyendo || this.estadoRed().red === 'sin_conexion') return;
		if (!this.api || typeof this.api.releerPlex !== 'function') return;
		this.releyendo = true;
		this.errorAccion.hidden = true;
		this.errorAccion.textContent = '';
		this.mostrarReleyendo();
		this.actualizarConexion();
		intentar(() => this.api.releerPlex())
			.then(() => {
				if (this.destruido) return;
				this.cargar();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo releer Plex:', error);
				this.errorAccion.textContent = this.t('core.estado.error_releer', { error: mensajeDe(error) });
				this.errorAccion.hidden = false;
			})
			.finally(() => this.finalizarReleer());
	}

	mostrarReleyendo() {
		const icono = crearElemento(this.documento, 'span', 'btn-spinner');
		icono.innerHTML = ICONOS.spinner;
		const texto = crearElemento(this.documento, 'span', '', this.t('core.estado.releyendo'));
		this.boton.textContent = '';
		this.boton.replaceChildren(icono, texto);
	}

	finalizarReleer() {
		this.releyendo = false;
		if (this.destruido) return;
		this.boton.textContent = '';
		this.boton.replaceChildren(crearTextoNodo(this.documento, this.t('core.estado.releer')));
		this.actualizarConexion();
	}

	suscribir() {
		if (!this.almacen || typeof this.almacen.alEstado !== 'function') return;
		this.desuscribirEstado = this.almacen.alEstado((estado) => {
			if (this.destruido) return;
			if (estado && estado.red === 'conectado') this.ultimoContacto = Date.now();
			this.actualizarConexion();
		});
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribirEstado) this.desuscribirEstado();
		if (this.intervaloConexion !== null) clearInterval(this.intervaloConexion);
		this.raiz.remove();
	}
}

export function montarEstado(opciones) {
	return new VistaEstado(opciones).iniciar();
}
