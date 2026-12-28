// Aportación de scriptorium a la ficha: estado de compresión, sonda y recompresión.
import { formatoDe } from '/js/formato.js';
import {
	crearElemento,
	formatearCodec,
	formatearDecimal,
	intentar,
} from '/js/vistas/comun.js';
import { leerUltimoResultado } from './vistas/compresion.js';

const INTERVALO_SONDA = 2000;
const INTERVALO_TRABAJO = 2000;
const ESTADOS_TERMINALES = new Set(['aprobado', 'rechazado', 'no_rentable', 'error']);
const ETIQUETAS_TRABAJO = {
	pendiente: 'scriptorium.ficha.estado.pendiente',
	sondando: 'scriptorium.ficha.estado.sondando',
	codificando: 'scriptorium.ficha.estado.codificando',
	verificando: 'scriptorium.ficha.estado.verificando',
	subtitulos: 'scriptorium.ficha.estado.subtitulos',
	revision: 'scriptorium.ficha.estado.revision',
	aprobado: 'scriptorium.ficha.estado.aprobado',
	rechazado: 'scriptorium.ficha.estado.rechazado',
	no_rentable: 'scriptorium.ficha.estado.no_rentable',
	error: 'scriptorium.ficha.estado.error',
};
const ICONO_SPINNER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>';

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function costeDesdeSegundos(segundos, formato) {
	const valor = Number(segundos);
	if (!Number.isFinite(valor) || valor <= 0) return '';
	return formato.duracion(valor * 1000);
}

function fechaSonda(probe) {
	if (!probe) return '';
	const fecha = probe.finished_at || probe.started_at || probe.created_at || '';
	if (!fecha) return '';
	const partes = String(fecha).match(/^(\d{4})-(\d{2})-(\d{2})/);
	return partes ? `${partes[3]}-${partes[2]}` : String(fecha);
}

function resultadoSonda(probe) {
	if (!probe) return {};
	return probe.result || probe;
}

function textoResultadoSonda(probe, formato, t) {
	const resultado = resultadoSonda(probe);
	const trozos = [];
	if (resultado.crf !== undefined && resultado.crf !== null) trozos.push(`CRF ${resultado.crf}`);
	if (resultado.vmaf !== undefined && resultado.vmaf !== null) {
		trozos.push(`VMAF ${formatearDecimal(resultado.vmaf, formato)}`);
	}
	let ahorro = resultado.ahorro;
	if ((ahorro === null || ahorro === undefined)
		&& resultado.ahorro_bytes !== undefined && resultado.ahorro_bytes !== null
		&& Number(resultado.tamano_original) > 0) {
		ahorro = Number(resultado.ahorro_bytes) / Number(resultado.tamano_original);
	}
	if (ahorro !== null && ahorro !== undefined && Number.isFinite(Number(ahorro))) {
		trozos.push(t('scriptorium.ficha.ahorro_medido', { porcentaje: Math.round(Number(ahorro) * 100) }));
	}
	return trozos.join(' · ');
}

function lineaSonda(probe, formato, t) {
	if (!probe) return '';
	const fecha = fechaSonda(probe);
	const prefijo = fecha
		? t('scriptorium.ficha.sonda_fecha', { fecha })
		: t('scriptorium.ficha.sonda');
	if (probe.state === 'done') {
		const texto = textoResultadoSonda(probe, formato, t);
		return texto ? `${prefijo} · ${texto}` : prefijo;
	}
	if (probe.state === 'error' || probe.state === 'cancelled') return prefijo;
	if (probe.state === 'queued') return `${prefijo} · ${t('scriptorium.ficha.en_cola')}`;
	if (probe.state === 'running') {
		const texto = probe.progress && probe.progress.text
			? probe.progress.text
			: t('scriptorium.ficha.sondeando');
		return `${prefijo} · ${texto}`;
	}
	const directo = textoResultadoSonda(probe, formato, t);
	return directo ? `${prefijo} · ${directo}` : prefijo;
}


class PanelCompresion {
	constructor(ctx, datos) {
		this.ctx = ctx || {};
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.datos = datos;
		this.api = this.ctx.api || datos.api || null;
		this.almacen = datos.almacen;
		this.id = datos.id;
		this.base = datos.base;
		this.documento = datos.documento || this.ctx.documento || globalThis.document;
		this.vistaEl = datos.vistaEl;
		this.etiquetaCandidata = datos.etiquetaCandidata || null;
		this.candidato = null;
		this.sonda = null;
		this.peticionCandidatoHecha = false;
		this.compresionRemonta = null;
		this.modalAbierto = null;
		this.botonesCompresion = null;
		this.lineaSondaEl = null;
		this.errorCompresionEl = null;
		this.razonCompresionEl = null;
		this.progresoEl = null;
		this.errorSondaEl = null;
		this.botonSonda = null;
		this.botonRecomprimir = null;
		this.peticionEnCurso = false;
		this.recompresionEnCurso = false;
		this.temporizadorSonda = null;
		this.idSonda = null;
		this.temporizadorTrabajo = null;
		this.idTrabajo = null;
		this.desuscribirEstado = null;
		this.destruido = false;
		this.raiz = crearElemento(this.documento, 'div', 'ficha-aporte-compresion');
		this.raiz._desmontar = () => this.destruir();
		this.raiz._actualizar = (nuevosDatos) => this.actualizar(nuevosDatos);
		if (this.almacen && typeof this.almacen.alEstado === 'function') {
			this.desuscribirEstado = this.almacen.alEstado(() => {
				if (!this.destruido) this.aplicarConexion();
			});
		}
		if (this.base) this.cargarCompresion();
	}

	// Repinta con los datos nuevos de la ficha sin perder la sonda, el trabajo
	// en marcha ni el modal de recomprimir ya abierto.
	actualizar(datos = {}) {
		if (this.destruido) return;
		const nuevos = datos && typeof datos === 'object' ? datos : {};
		this.datos = nuevos;
		this.formato = formatoDe(this.ctx);
		if (nuevos.api !== undefined || this.ctx.api) {
			this.api = this.ctx.api || nuevos.api || this.api;
		}
		if (nuevos.almacen) this.almacen = nuevos.almacen;
		if (nuevos.id !== undefined) this.id = nuevos.id;
		if (nuevos.base) this.base = nuevos.base;
		if (nuevos.documento) this.documento = nuevos.documento;
		if (nuevos.vistaEl !== undefined) this.vistaEl = nuevos.vistaEl;
		if (nuevos.etiquetaCandidata !== undefined) {
			this.etiquetaCandidata = nuevos.etiquetaCandidata || null;
		}
		if (this.etiquetaCandidata) this.pintarEtiquetaCandidata();
		this.aplicarConexion();
	}

	crearPanelCompresion() {
		const documento = this.documento;
		const panel = crearElemento(documento, 'section', 'panel panel-compresion');
		panel.id = 'ficha-compresion';
		panel.appendChild(crearElemento(documento, 'h3', 'panel-titulo', this.t('scriptorium.menu')));
		panel.appendChild(this.crearCifrasCompresion());
		this.lineaSondaEl = crearElemento(documento, 'p', 'sonda-linea num', '');
		this.lineaSondaEl.hidden = true;
		panel.appendChild(this.lineaSondaEl);
		panel.appendChild(this.crearAccionesCompresion());
		this.botonesCompresion = { panel, botonSonda: this.botonSonda, botonRecomprimir: this.botonRecomprimir };
		this.aplicarConexion();
		return panel;
	}

	crearCifrasCompresion() {
		const documento = this.documento;
		const cifras = crearElemento(documento, 'div', 'compresion-cifras');
		const coste = costeDesdeSegundos(this.candidato.encode_seconds, this.formato) || '—';
		const puntuacion = Number.isFinite(Number(this.candidato.score))
			? formatearDecimal(Number(this.candidato.score) / 1000000, this.formato)
			: '—';
		const bloques = [
			[this.formato.tamano(this.candidato.saving_bytes || 0), this.t('scriptorium.ficha.porcentaje_fichero', { porcentaje: Math.round(Number(this.candidato.saving_ratio || 0) * 100) }), true],
			[coste, this.t('scriptorium.ficha.cpu_nas'), false],
			[puntuacion, this.t('scriptorium.ficha.mb_por_segundo'), false],
		];
		for (const [valor, etiqueta, destacado] of bloques) {
			const bloque = crearElemento(documento, 'div', 'cifra-bloque');
			bloque.appendChild(crearElemento(documento, 'div', `cifra-grande num${destacado ? ' ember' : ''}`, valor));
			bloque.appendChild(crearElemento(documento, 'div', 'cifra-sub', etiqueta));
			cifras.appendChild(bloque);
		}
		return cifras;
	}

	crearAccionesCompresion() {
		const documento = this.documento;
		const acciones = crearElemento(documento, 'div', 'compresion-acciones');
		this.botonSonda = crearElemento(documento, 'button', 'btn', this.t('scriptorium.ficha.sonda'));
		this.botonSonda.type = 'button';
		this.botonRecomprimir = crearElemento(documento, 'button', 'btn primary', this.t('scriptorium.ficha.recomprimir'));
		this.botonRecomprimir.type = 'button';
		acciones.append(this.botonSonda, this.botonRecomprimir);
		this.botonSonda.addEventListener('click', () => this.lanzarSonda());
		this.botonRecomprimir.addEventListener('click', () => this.abrirModalRecomprimir());
		this.errorSondaEl = crearElemento(documento, 'p', 'error-accion');
		this.errorSondaEl.hidden = true;
		this.errorCompresionEl = crearElemento(documento, 'p', 'error-accion');
		this.errorCompresionEl.hidden = true;
		this.razonCompresionEl = crearElemento(documento, 'p', 'razon-desactivado', this.t('scriptorium.comun.sin_conexion_nas'));
		this.razonCompresionEl.hidden = true;
		this.progresoEl = this.crearProgreso();
		const contenedor = crearElemento(documento, 'div', 'compresion-acciones-contenedor');
		contenedor.append(
			acciones,
			this.errorSondaEl,
			this.errorCompresionEl,
			this.razonCompresionEl,
			this.progresoEl,
		);
		return contenedor;
	}

	crearProgreso() {
		const documento = this.documento;
		const progreso = crearElemento(documento, 'div', 'progreso');
		progreso.hidden = true;
		const via = crearElemento(documento, 'div', 'progreso-via');
		const relleno = crearElemento(documento, 'div', 'progreso-relleno');
		relleno.style.width = '0%';
		via.appendChild(relleno);
		const texto = crearElemento(documento, 'div', 'progreso-texto num', '');
		progreso.append(via, texto);
		progreso._via = via;
		progreso._relleno = relleno;
		progreso._texto = texto;
		return progreso;
	}

	pintarEtiquetaCandidata() {
		if (!this.etiquetaCandidata) return;
		if (!this.candidato) {
			this.etiquetaCandidata.hidden = true;
			this.etiquetaCandidata.textContent = '';
			return;
		}
		this.etiquetaCandidata.hidden = false;
		this.etiquetaCandidata.textContent = this.t('scriptorium.ficha.candidata_ahorra', { tamano: this.formato.tamano(this.candidato.saving_bytes) });
	}

	pintarCompresion() {
		if (this.compresionRemonta) {
			this.compresionRemonta.remove();
			this.compresionRemonta = null;
		}
		this.botonesCompresion = null;
		this.botonSonda = null;
		this.botonRecomprimir = null;
		this.pintarEtiquetaCandidata();
		if (!this.candidato) return;
		this.compresionRemonta = this.crearPanelCompresion();
		this.raiz.appendChild(this.compresionRemonta);
		if (this.sonda) {
			this.lineaSondaEl.textContent = lineaSonda(this.sonda, this.formato, this.t);
			this.lineaSondaEl.hidden = !this.lineaSondaEl.textContent;
		}
	}

	modoSinConexion() {
		return !!(this.almacen.estado && this.almacen.estado.red === 'sin_conexion');
	}

	aplicarConexion() {
		if (!this.botonSonda || !this.botonRecomprimir) return;
		const sinConexion = this.modoSinConexion();
		this.botonSonda.disabled = sinConexion || this.peticionEnCurso;
		this.botonRecomprimir.disabled = sinConexion || this.recompresionEnCurso;
		this.razonCompresionEl.hidden = !sinConexion;
	}

	cargarCompresion() {
		const guardado = leerUltimoResultado();
		if (guardado && Array.isArray(guardado.candidates)) {
			this.candidato = guardado.candidates.find((c) => c && c.item_id === this.id) || null;
			this.pintarCompresion();
			return;
		}
		if (!this.api || typeof this.api.candidatos !== 'function' || this.peticionCandidatoHecha) return;
		this.peticionCandidatoHecha = true;
		intentar(() => this.api.candidatos({ item: this.id }))
			.then((respuesta) => {
				if (this.destruido) return;
				const lista = respuesta && Array.isArray(respuesta.candidates) ? respuesta.candidates : [];
				this.candidato = lista.find((c) => c && c.item_id === this.id) || null;
				this.pintarCompresion();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo consultar la compresión del elemento:', error);
			});
	}

	mostrarErrorSonda(texto) {
		if (!this.errorSondaEl) return;
		this.errorSondaEl.textContent = texto;
		this.errorSondaEl.hidden = false;
	}

	lanzarSonda() {
		if (!this.candidato || this.peticionEnCurso) return;
		this.detenerSondeo();
		this.errorSondaEl.hidden = true;
		this.errorSondaEl.textContent = '';
		this.peticionEnCurso = true;
		this.botonSonda.textContent = this.t('scriptorium.ficha.sondeando_espera');
		this.aplicarConexion();
		intentar(() => this.api.probar({ item_id: this.id, media_id: this.candidato.media_id }))
			.then((respuesta) => {
				if (this.destruido) return;
				this.sonda = respuesta || null;
				this.aplicarSonda();
				this.iniciarSondeo();
			})
			.catch((error) => {
				if (this.destruido) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('La sonda falló:', error);
				this.mostrarErrorSonda(this.t('scriptorium.ficha.error_sonda', { motivo }));
			})
			.finally(() => {
				this.peticionEnCurso = false;
				if (this.destruido) return;
				this.botonSonda.textContent = this.t('scriptorium.ficha.sonda');
				this.aplicarConexion();
			});
	}

	aplicarSonda() {
		const probe = this.sonda;
		if (!probe) return;
		if (this.lineaSondaEl) {
			const texto = lineaSonda(probe, this.formato, this.t);
			this.lineaSondaEl.textContent = texto;
			this.lineaSondaEl.hidden = !texto;
		}
		if (probe.state === 'error') {
			const motivo = probe.error || 'error';
			this.mostrarErrorSonda(this.t('scriptorium.ficha.error_sonda', { motivo }));
		}
	}

	iniciarSondeo() {
		if (!this.sonda || !this.sonda.id || !['queued', 'running'].includes(this.sonda.state)) return;
		this.idSonda = this.sonda.id;
		this.consultarSonda();
	}

	clienteSonda(id) {
		if (this.api && typeof this.api.sonda === 'function') return () => this.api.sonda(id);
		if (this.api && typeof this.api.peticion === 'function') {
			return () => this.api.peticion(`/api/scriptorium/engine/probes/${encodeURIComponent(id)}`);
		}
		return null;
	}

	consultarSonda() {
		const id = this.idSonda;
		if (this.destruido || !id) return;
		const cliente = this.clienteSonda(id);
		if (!cliente) {
			console.error('No hay cliente para consultar el estado de la sonda');
			return;
		}
		intentar(cliente)
			.then((respuesta) => {
				if (this.destruido || this.idSonda !== id || !respuesta) return;
				this.sonda = respuesta;
				this.aplicarSonda();
				if (respuesta.state === 'done' || respuesta.state === 'error' || respuesta.state === 'cancelled') {
					this.detenerSondeo();
				} else {
					this.programarSondeo();
				}
			})
			.catch((error) => {
				if (this.destruido || this.idSonda !== id) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudo consultar la sonda:', error);
				this.mostrarErrorSonda(this.t('scriptorium.ficha.error_sonda', { motivo }));
				this.detenerSondeo();
			});
	}

	programarSondeo() {
		if (this.destruido) return;
		this.temporizadorSonda = setTimeout(() => {
			this.temporizadorSonda = null;
			this.consultarSonda();
		}, INTERVALO_SONDA);
		if (this.temporizadorSonda && typeof this.temporizadorSonda.unref === 'function') {
			this.temporizadorSonda.unref();
		}
	}

	detenerSondeo() {
		if (this.temporizadorSonda) clearTimeout(this.temporizadorSonda);
		this.temporizadorSonda = null;
		this.idSonda = null;
	}

	abrirModalRecomprimir() {
		if (!this.candidato || this.modalAbierto) return;
		const enfocadoPrevio = this.documento.activeElement;
		const velo = crearElemento(this.documento, 'div', 'modal-velo');
		const { modal, confirmar } = this.crearModal();
		velo.appendChild(modal);
		(this.documento.body || this.documento.documentElement).appendChild(velo);
		if (typeof confirmar.focus === 'function') confirmar.focus();
		const cerrar = (devolverFoco = true) => {
			if (!this.modalAbierto) return;
			this.modalAbierto = null;
			velo.remove();
			if (devolverFoco && enfocadoPrevio && typeof enfocadoPrevio.focus === 'function') {
				enfocadoPrevio.focus({ preventScroll: true });
			}
		};
		this.modalAbierto = { cerrar, velo };
		velo.addEventListener('click', (evento) => {
			if (evento.target === velo) cerrar(true);
		});
	}

	crearModal() {
		const documento = this.documento;
		const modal = crearElemento(documento, 'div', 'modal');
		modal.setAttribute('role', 'dialog');
		modal.setAttribute('aria-modal', 'true');
		modal.appendChild(crearElemento(documento, 'h2', 'modal-titulo', this.t('scriptorium.ficha.recomprimir')));
		const coste = costeDesdeSegundos(this.candidato.encode_seconds, this.formato);
		const titulo = this.base ? this.base.title : this.candidato.title || '';
		modal.appendChild(crearElemento(
			documento,
			'p',
			'modal-texto',
			this.t('scriptorium.ficha.modal_texto', {
				titulo,
				coste: coste || this.t('scriptorium.ficha.varias'),
			}),
		));
		const acciones = crearElemento(documento, 'div', 'modal-acciones');
		const cancelar = crearElemento(documento, 'button', 'btn', this.t('scriptorium.comun.cancelar'));
		cancelar.type = 'button';
		const confirmar = crearElemento(documento, 'button', 'btn primary', this.t('scriptorium.ficha.recomprimir'));
		confirmar.type = 'button';
		cancelar.addEventListener('click', () => {
			if (this.modalAbierto) this.modalAbierto.cerrar(true);
		});
		confirmar.addEventListener('click', () => {
			const cuerpo = { item_id: this.id, media_id: this.candidato.media_id };
			if (this.modalAbierto) this.modalAbierto.cerrar(true);
			this.confirmarRecompresion(cuerpo);
		});
		acciones.append(cancelar, confirmar);
		modal.appendChild(acciones);
		modal.addEventListener('keydown', (evento) => {
			if (evento.key === 'Escape') {
				evento.preventDefault();
				if (this.modalAbierto) this.modalAbierto.cerrar(true);
			}
		});
		return { modal, confirmar };
	}

	confirmarRecompresion(cuerpo) {
		this.detenerTrabajo();
		this.recompresionEnCurso = true;
		this.errorCompresionEl.hidden = true;
		this.errorCompresionEl.textContent = '';
		this.aplicarConexion();
		intentar(() => this.api.recomprimir(cuerpo))
			.then((respuesta) => {
				if (this.destruido) return;
				this.idTrabajo = respuesta && respuesta.id !== undefined ? respuesta.id : null;
				this.aplicarTrabajo(respuesta);
				this.iniciarTrabajo();
			})
			.catch((error) => {
				if (this.destruido) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudo recomprimir:', error);
				this.errorCompresionEl.textContent = this.t('scriptorium.ficha.error_recomprimir', { motivo });
				this.errorCompresionEl.hidden = false;
			})
			.finally(() => {
				this.recompresionEnCurso = false;
				if (!this.destruido) this.aplicarConexion();
			});
	}

	etiquetaTrabajo(trabajo) {
		if (!trabajo) return '';
		const clave = ETIQUETAS_TRABAJO[trabajo.estado];
		return clave ? this.t(clave) : (trabajo.estado || '');
	}

	aplicarTrabajo(trabajo) {
		if (!trabajo || !this.progresoEl) return;
		this.progresoEl.hidden = false;
		this.progresoEl._via.hidden = true;
		this.progresoEl._texto.textContent = this.etiquetaTrabajo(trabajo);
	}

	iniciarTrabajo() {
		if (!this.idTrabajo || this.destruido) return;
		const obtener = this.obtenerTrabajos();
		if (!obtener) return;
		this.consultarTrabajo();
	}

	obtenerTrabajos() {
		if (this.api && typeof this.api.trabajos === 'function') return () => this.api.trabajos();
		if (this.api && typeof this.api.peticion === 'function') {
			return () => this.api.peticion('/api/scriptorium/engine/jobs');
		}
		return null;
	}

	consultarTrabajo() {
		const id = this.idTrabajo;
		if (this.destruido || !id) return;
		const obtener = this.obtenerTrabajos();
		if (!obtener) return;
		intentar(obtener)
			.then((respuesta) => {
				if (this.destruido || this.idTrabajo !== id) return;
				if (!Array.isArray(respuesta)) {
					this.mostrarErrorTrabajo('la respuesta de /api/scriptorium/engine/jobs no es una lista');
					this.programarTrabajo();
					return;
				}
				const trabajo = respuesta.find((item) => item && item.id === id);
				if (!trabajo) {
					this.mostrarErrorTrabajo(`el trabajo ${id} no aparece en /api/scriptorium/engine/jobs`);
					this.programarTrabajo();
					return;
				}
				this.aplicarTrabajo(trabajo);
				if (ESTADOS_TERMINALES.has(trabajo.estado)) this.detenerTrabajo();
				else this.programarTrabajo();
			})
			.catch((error) => {
				if (this.destruido || this.idTrabajo !== id) return;
				const motivo = error && error.message ? error.message : String(error);
				console.error('No se pudo consultar el trabajo de recompresión:', error);
				this.errorCompresionEl.textContent = this.t('scriptorium.ficha.error_consultar', { detalle: motivo });
				this.errorCompresionEl.hidden = false;
				this.detenerTrabajo();
			});
	}

	mostrarErrorTrabajo(detalle) {
		this.errorCompresionEl.textContent = this.t('scriptorium.ficha.error_consultar', { detalle });
		this.errorCompresionEl.hidden = false;
	}

	programarTrabajo() {
		if (this.destruido) return;
		this.temporizadorTrabajo = setTimeout(() => {
			this.temporizadorTrabajo = null;
			this.consultarTrabajo();
		}, INTERVALO_TRABAJO);
		if (this.temporizadorTrabajo && typeof this.temporizadorTrabajo.unref === 'function') {
			this.temporizadorTrabajo.unref();
		}
	}

	detenerTrabajo() {
		if (this.temporizadorTrabajo) clearTimeout(this.temporizadorTrabajo);
		this.temporizadorTrabajo = null;
		this.idTrabajo = null;
	}


	destruir() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribirEstado) {
			this.desuscribirEstado();
			this.desuscribirEstado = null;
		}
		this.detenerSondeo();
		this.detenerTrabajo();
		if (this.modalAbierto) this.modalAbierto.cerrar(false);
		if (this.etiquetaCandidata) this.etiquetaCandidata.hidden = true;
	}
}

export function aportarSeccion(ctx, datos = {}) {
	if (!datos.base) return null;
	return new PanelCompresion(ctx, datos).raiz;
}
