// Vista de compresión: candidatos paginados, totales y trabajos en marcha.
import { crearElemento, intentar, formatearDecimal } from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { rutaElemento } from '/biblioteca/js/publico.js';
import { filasVisibles } from '/js/virtual.js';
import { abrirDialogoExentos, normalizarExentos } from '../exentos.js';

export const CLAVE_SESION = 'bibliotecario.compresion.candidatos';

const FILA_COMP = 36;
const MARGEN_ARRIBA = 2;
const MARGEN_ABAJO = 3;
const INTERVALO_TRABAJOS = 10000;
const INTERVALO_SUSTITUYENDO = 2000;
const TAMANO_PAGINA = 1000;

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function numeroDe(valor) {
	if (valor === null || valor === undefined || valor === '') return null;
	const numero = Number(valor);
	return Number.isFinite(numero) ? numero : null;
}

function fechaLocalCorta(valor, idioma) {
	if (!valor) return '';
	const fecha = new Date(valor);
	if (Number.isNaN(fecha.getTime())) return String(valor);
	try {
		return new Intl.DateTimeFormat(idioma || undefined, {
			day: '2-digit',
			month: '2-digit',
			year: 'numeric',
		}).format(fecha);
	} catch {
		return fecha.toLocaleDateString();
	}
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

export function leerUltimoResultado(almacenamiento = globalThis.sessionStorage) {
	if (!almacenamiento || typeof almacenamiento.getItem !== 'function') return null;
	let texto;
	try {
		texto = almacenamiento.getItem(CLAVE_SESION);
	} catch (error) {
		console.warn('No se pudo leer el último resultado de compresión:', error);
		return null;
	}
	if (!texto) return null;
	try {
		const resultado = JSON.parse(texto);
		if (!resultado || typeof resultado !== 'object') throw new Error('no es un objeto');
		return resultado;
	} catch (error) {
		console.warn('Último resultado de compresión corrupto; se descarta:', error);
		try {
			almacenamiento.removeItem(CLAVE_SESION);
		} catch (errorLimpieza) {
			console.warn('No se pudo borrar el resultado de compresión corrupto:', errorLimpieza);
		}
		return null;
	}
}

export function guardarUltimoResultado(resultado, almacenamiento = globalThis.sessionStorage) {
	if (!almacenamiento || typeof almacenamiento.setItem !== 'function') return false;
	try {
		almacenamiento.setItem(CLAVE_SESION, JSON.stringify(resultado));
		return true;
	} catch (error) {
		console.warn('No se pudo guardar el último resultado de compresión:', error);
		return false;
	}
}

function etiquetaDeTrabajo(trabajo, t) {
	if (!trabajo) return '';
	const estado = trabajo.estado;
	if (estado === 'pendiente') return t('scriptorium.compresion.estado.en_cola');
	if (estado === 'sondando') return t('scriptorium.compresion.estado.sonda');
	if (estado === 'codificando') {
		const progreso = trabajo.progreso ?? trabajo.progress ?? trabajo.porcentaje;
		if (progreso !== null && progreso !== undefined && Number.isFinite(Number(progreso))) {
			const valor = Number(progreso);
			return `${Math.round(valor <= 1 ? valor * 100 : valor)} %`;
		}
		return t('scriptorium.compresion.estado.codificando');
	}
	if (estado === 'verificando') return t('scriptorium.compresion.estado.verificando');
	if (estado === 'subtitulos') return t('scriptorium.compresion.estado.subtitulos');
	if (estado === 'revision') return t('scriptorium.compresion.estado.revision');
	return '';
}

function textoEnMarcha(trabajos, t) {
	const lista = Array.isArray(trabajos) ? trabajos : [];
	let codificando = 0;
	let enCola = 0;
	for (const trabajo of lista) {
		if (!trabajo) continue;
		if (trabajo.estado === 'pendiente') enCola++;
		else if (['sondando', 'codificando', 'verificando', 'subtitulos'].includes(trabajo.estado)) codificando++;
	}
	if (!codificando && !enCola) return t('scriptorium.compresion.nada_en_marcha');
	return t('scriptorium.compresion.en_marcha', { codificando, enCola });
}

function totalDeCandidatos(respuesta) {
	const bruto = respuesta ? respuesta.total : undefined;
	if (bruto === null || bruto === undefined || bruto === '' || typeof bruto === 'boolean') {
		throw new Error('la respuesta de candidatos no trae un total numérico');
	}
	const total = Number(bruto);
	if (!Number.isFinite(total)) {
		throw new Error('la respuesta de candidatos no trae un total numérico');
	}
	return total;
}

async function cargarTodasLasPaginas(api, activa) {
	if (!activa()) return null;
	const primera = await api.candidatos({ limit: TAMANO_PAGINA });
	if (!activa()) return null;
	const total = totalDeCandidatos(primera);
	let candidatos = Array.isArray(primera.candidates) ? primera.candidates.slice() : [];
	while (candidatos.length < total) {
		if (!activa()) return null;
		const pagina = await api.candidatos({
			offset: candidatos.length,
			limit: TAMANO_PAGINA,
		});
		if (!activa()) return null;
		const nuevas = Array.isArray(pagina && pagina.candidates) ? pagina.candidates : [];
		if (!nuevas.length) {
			throw new Error(`faltan candidatos: se esperaban ${total} y llegaron ${candidatos.length}`);
		}
		candidatos = candidatos.concat(nuevas);
	}
	return { ...primera, candidates: candidatos };
}

class VistaCompresion {
	constructor(opciones) {
		this.api = opciones.api;
		this.almacen = opciones.almacen || null;
		this.contenidoEl = opciones.contenidoEl;
		this.vistaEl = opciones.vistaEl;
		this.armazon = opciones.armazon;
		this.almacenamiento = opciones.almacenamiento === undefined
			? globalThis.sessionStorage
			: opciones.almacenamiento;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.documento = globalThis.document;
		this.destruido = false;
		this.resultado = null;
		this.trabajos = [];
		this.papelera = [];
		this.candidatos = [];
		this.nodos = new Map();
		this.libres = [];
		this.rafPendiente = null;
		this.cancelarPendiente = null;
		this.intervaloTrabajos = null;
		this.intervaloActualTrabajos = null;
		this.abriendoExentos = false;
		this.cargaToken = 0;
		this.enCurso = new Set();
		this.cerrarModal = null;
		this.cerrarExentos = null;
		this.exenciones = { libraries: [], folders: [], names: [] };
		this._alScroll = () => this.programar();
		this.crearEstructura();
	}

	crearEstructura() {
		const documento = this.documento;
		this.raiz = documento.createElement('div');
		this.raiz.className = 'compresion';
		this.raiz.appendChild(this.crearCabecera());
		this.raiz.appendChild(this.crearTotales());
		this.errorEl = documento.createElement('p');
		this.errorEl.className = 'error-accion';
		this.errorEl.hidden = true;
		this.raiz.appendChild(this.errorEl);
		this.revisionEl = documento.createElement('section');
		this.revisionEl.className = 'comp-revision';
		this.revisionEl.hidden = true;
		this.raiz.appendChild(this.revisionEl);
		const tabla = this.crearTabla();
		this.raiz.appendChild(tabla.envoltorio);
		this.cuerpo = tabla.cuerpo;
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	crearCabecera() {
		const documento = this.documento;
		const cabecera = documento.createElement('header');
		cabecera.className = 'bib-cab comp-cab-vista';
		const titulo = documento.createElement('h1');
		titulo.className = 'titulo-vista';
		titulo.textContent = this.t('scriptorium.menu');
		const boton = documento.createElement('button');
		boton.className = 'btn comp-exentos';
		boton.type = 'button';
		boton.textContent = this.t('scriptorium.exentos.boton');
		boton.addEventListener('click', () => this.abrirExentos());
		cabecera.append(titulo, boton);
		this.btnExentos = boton;
		return cabecera;
	}

	crearTotales() {
		const documento = this.documento;
		const totales = documento.createElement('div');
		totales.className = 'comp-totales';
		this.valorCandidatos = this.crearPanelTotal(totales, this.t('scriptorium.compresion.total.candidatos'));
		this.valorAhorro = this.crearPanelTotal(totales, this.t('scriptorium.compresion.total.ahorro'));
		this.valorAhorro.classList.add('ember');
		this.valorCoste = this.crearPanelTotal(totales, this.t('scriptorium.compresion.total.coste'));
		this.valorEnMarcha = this.crearPanelTotal(totales, this.t('scriptorium.compresion.total.en_marcha'));
		return totales;
	}

	crearPanelTotal(contenedor, rotulo) {
		const documento = this.documento;
		const panel = documento.createElement('div');
		panel.className = 'total-panel';
		const etiqueta = documento.createElement('div');
		etiqueta.className = 'rotulo';
		etiqueta.textContent = rotulo;
		const valor = documento.createElement('div');
		valor.className = 'total-valor num';
		panel.append(etiqueta, valor);
		contenedor.appendChild(panel);
		return valor;
	}

	crearTabla() {
		const documento = this.documento;
		const envoltorio = documento.createElement('div');
		envoltorio.className = 'comp-tabla';
		const cabecera = documento.createElement('div');
		cabecera.className = 'fila-comp cab';
		const columnas = [
			this.t('scriptorium.compresion.col.titulo'),
			this.t('scriptorium.compresion.col.codec'),
			this.t('scriptorium.compresion.col.resolucion'),
			this.t('scriptorium.compresion.col.tamano'),
			this.t('scriptorium.compresion.col.ahorro'),
			this.t('scriptorium.compresion.col.coste'),
			this.t('scriptorium.compresion.col.puntuacion'),
		];
		for (const columna of columnas) {
			const celda = documento.createElement('span');
			celda.className = 'rotulo';
			celda.textContent = columna;
			cabecera.appendChild(celda);
		}
		envoltorio.appendChild(cabecera);
		const cuerpo = documento.createElement('div');
		cuerpo.className = 'comp-cuerpo';
		envoltorio.appendChild(cuerpo);
		return { envoltorio, cuerpo };
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('scriptorium.menu') }]);
			this.armazon.fijarControles(null);
		}
		const guardado = leerUltimoResultado(this.almacenamiento);
		if (guardado && Array.isArray(guardado.candidates)) {
			this.aplicarResultado(guardado, false);
		} else {
			this.pintarEsqueleto();
			this.actualizarTotales();
		}
		if (this.vistaEl) this.vistaEl.addEventListener('scroll', this._alScroll, { passive: true });
		this.cargarCandidatos();
		this.cargarExentos();
		this.cargarTrabajos();
		this.cargarPapelera();
		this.reprogramarTrabajos();
	}

	haySustituyendo() {
		return Array.isArray(this.trabajos)
			&& this.trabajos.some((trabajo) => trabajo && trabajo.estado === 'sustituyendo');
	}

	reprogramarTrabajos() {
		const intervalo = this.haySustituyendo() ? INTERVALO_SUSTITUYENDO : INTERVALO_TRABAJOS;
		if (this.intervaloTrabajos !== null && this.intervaloActualTrabajos === intervalo) return;
		if (this.intervaloTrabajos !== null) clearInterval(this.intervaloTrabajos);
		this.intervaloActualTrabajos = intervalo;
		this.intervaloTrabajos = setInterval(() => this.cargarTrabajos(), intervalo);
		if (this.intervaloTrabajos && typeof this.intervaloTrabajos.unref === 'function') {
			this.intervaloTrabajos.unref();
		}
	}

	baseContenedor() {
		if (!this.vistaEl || !this.cuerpo) return 0;
		if (typeof this.vistaEl.getBoundingClientRect === 'function'
			&& typeof this.cuerpo.getBoundingClientRect === 'function') {
			const rVista = this.vistaEl.getBoundingClientRect();
			const rCuerpo = this.cuerpo.getBoundingClientRect();
			return rCuerpo.top - rVista.top + (this.vistaEl.scrollTop || 0);
		}
		return Number.isFinite(this.cuerpo.offsetTop) ? this.cuerpo.offsetTop : 0;
	}

	altoVista() {
		if (this.vistaEl && Number.isFinite(this.vistaEl.clientHeight) && this.vistaEl.clientHeight > 0) {
			return this.vistaEl.clientHeight;
		}
		return 800;
	}

	candidatoTieneTrabajo(candidate) {
		if (!Array.isArray(this.trabajos) || !candidate) return null;
		const rutas = Array.isArray(candidate.paths) ? candidate.paths : [];
		for (const trabajo of this.trabajos) {
			if (!trabajo) continue;
			if (rutas.includes(trabajo.ruta_local) || rutas.includes(trabajo.ruta_remota)) return trabajo;
		}
		return null;
	}

	crearFila() {
		const documento = this.documento;
		const enlace = documento.createElement('a');
		enlace.className = 'fila-comp';
		const celdaTitulo = documento.createElement('span');
		celdaTitulo.className = 'comp-titulo-celda';
		const texto = documento.createElement('span');
		texto.className = 'comp-titulo';
		const etiqueta = documento.createElement('span');
		etiqueta.className = 'etiqueta-trabajo';
		etiqueta.hidden = true;
		celdaTitulo.append(texto, etiqueta);
		const clases = ['comp-codec', 'comp-res', 'comp-tam', 'comp-ahorro', 'comp-coste', 'comp-puntos'];
		const celdas = clases.map((clase) => {
			const celda = documento.createElement('span');
			celda.className = `${clase} num`;
			return celda;
		});
		enlace.append(celdaTitulo, ...celdas);
		enlace._campos = {
			texto,
			etiqueta,
			codec: celdas[0],
			resolucion: celdas[1],
			tamano: celdas[2],
			ahorro: celdas[3],
			coste: celdas[4],
			puntuacion: celdas[5],
		};
		return enlace;
	}

	pintarFila(nodo, candidate) {
		nodo.href = rutaElemento(candidate.item_id);
		nodo.dataset.elemento = candidate.item_id;
		const campos = nodo._campos;
		campos.texto.textContent = candidate.title || '';
		const etiqueta = etiquetaDeTrabajo(this.candidatoTieneTrabajo(candidate), this.t);
		campos.etiqueta.hidden = !etiqueta;
		campos.etiqueta.textContent = etiqueta;
		campos.codec.textContent = formatearCodec(candidate.codec);
		campos.resolucion.textContent = candidate.height ? `${candidate.height}px` : '';
		campos.tamano.textContent = this.formato.tamano(candidate.size_bytes || 0);
		campos.ahorro.textContent = [
			this.formato.tamano(candidate.saving_bytes || 0),
			`${Math.round(Number(candidate.saving_ratio || 0) * 100)} %`,
		].join(' · ');
		campos.coste.textContent = this.formato.duracion(Number(candidate.encode_seconds || 0) * 1000);
		campos.puntuacion.textContent = formatearDecimal(Number(candidate.score || 0) / 1000000, this.formato);
	}

	limpiarCuerpo() {
		this.cuerpo.replaceChildren();
		this.nodos = new Map();
		this.libres = [];
	}

	pintarEsqueleto() {
		const documento = this.documento;
		this.limpiarCuerpo();
		this.cuerpo.style.height = `${12 * FILA_COMP}px`;
		for (let i = 0; i < 12; i++) {
			const fila = documento.createElement('div');
			fila.className = 'fila-comp vacia';
			fila.style.top = `${i * FILA_COMP}px`;
			fila.style.height = `${FILA_COMP}px`;
			this.cuerpo.appendChild(fila);
		}
	}

	render() {
		if (this.destruido || this.resultado === null) return;
		const scroll = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop) ? this.vistaEl.scrollTop : 0;
		const rango = filasVisibles(scroll, this.altoVista(), {
			base: this.baseContenedor(),
			paso: FILA_COMP,
			altoElemento: FILA_COMP,
			total: this.candidatos.length,
			margenArriba: MARGEN_ARRIBA,
			margenAbajo: MARGEN_ABAJO,
		});
		const necesarios = this.candidatosNecesarios(rango);
		this.retirarNoNecesarios(necesarios);
		this.colocarNecesarios(necesarios);
	}

	candidatosNecesarios(rango) {
		const necesarios = new Map();
		if (rango.hasta < rango.desde) return necesarios;
		for (let i = rango.desde; i <= rango.hasta; i++) {
			const candidate = this.candidatos[i];
			if (candidate) necesarios.set(candidate.item_id || `i:${i}`, { candidate, indice: i });
		}
		return necesarios;
	}

	retirarNoNecesarios(necesarios) {
		for (const [clave, nodo] of [...this.nodos]) {
			if (necesarios.has(clave)) continue;
			this.nodos.delete(clave);
			if (nodo.contains(this.documento.activeElement)) nodo.blur();
			nodo.remove();
			this.libres.push(nodo);
		}
	}

	colocarNecesarios(necesarios) {
		for (const [clave, { candidate, indice }] of necesarios) {
			let nodo = this.nodos.get(clave);
			if (!nodo) {
				nodo = this.libres.pop() || this.crearFila();
				nodo.remove();
				this.nodos.set(clave, nodo);
			}
			if (nodo.parentNode !== this.cuerpo) this.cuerpo.appendChild(nodo);
			nodo.style.top = `${indice * FILA_COMP}px`;
			nodo.style.height = `${FILA_COMP}px`;
			nodo.dataset.indice = String(indice);
			this.pintarFila(nodo, candidate);
		}
	}

	programar() {
		if (this.destruido || this.rafPendiente !== null) return;
		const usarRaf = typeof globalThis.requestAnimationFrame === 'function';
		const ejecutar = () => {
			this.rafPendiente = null;
			this.render();
		};
		const id = usarRaf ? globalThis.requestAnimationFrame(ejecutar) : setTimeout(ejecutar, 0);
		this.rafPendiente = id;
		this.cancelarPendiente = () => {
			if (usarRaf) globalThis.cancelAnimationFrame(id);
			else clearTimeout(id);
		};
	}

	actualizarTotales() {
		const datos = this.resultado || {};
		this.valorCandidatos.textContent = Number.isFinite(Number(datos.total))
			? this.formato.cifra(datos.total)
			: this.formato.cifra(this.candidatos.length);
		this.valorAhorro.textContent = datos.total_saving_bytes !== undefined && datos.total_saving_bytes !== null
			? this.formato.tamano(datos.total_saving_bytes)
			: '';
		const coste = Number(datos.total_encode_seconds);
		this.valorCoste.textContent = Number.isFinite(coste) && coste > 0
			? this.t('scriptorium.compresion.cpu', { tiempo: this.formato.duracion(coste * 1000) })
			: '';
		this.valorEnMarcha.textContent = textoEnMarcha(this.trabajos, this.t);
	}

	aplicarResultado(respuesta, guardar) {
		this.resultado = respuesta && typeof respuesta === 'object' ? respuesta : { candidates: [] };
		this.candidatos = Array.isArray(this.resultado.candidates) ? this.resultado.candidates : [];
		if (guardar) guardarUltimoResultado(this.resultado, this.almacenamiento);
		this.cuerpo.style.height = `${this.candidatos.length * FILA_COMP}px`;
		this.limpiarCuerpo();
		this.actualizarTotales();
		this.render();
	}

	actualizarTrabajos() {
		this.actualizarTotales();
		this.pintarRevision();
		if (this.resultado === null) return;
		for (const nodo of this.nodos.values()) {
			const indice = Number(nodo.dataset.indice);
			const candidate = this.candidatos[indice];
			if (candidate) this.pintarFila(nodo, candidate);
		}
	}

	idioma() {
		return this.ctx && this.ctx.idioma ? this.ctx.idioma : undefined;
	}

	avisar(texto, error = false) {
		if (this.ctx && typeof this.ctx.tostar === 'function') this.ctx.tostar(texto, error);
		else console.error(texto);
	}

	recargarRevision() {
		this.cargarTrabajos();
		this.cargarPapelera();
	}

	textoTamanos(trabajo) {
		const antes = numeroDe(trabajo.tamano_original);
		const despues = numeroDe(trabajo.tamano_nuevo);
		if (antes === null && despues === null) return '';
		const ahorro = antes !== null && despues !== null ? Math.max(0, antes - despues) : null;
		return this.t('scriptorium.revision.tamanos', {
			antes: antes !== null ? this.formato.tamano(antes) : '',
			despues: despues !== null ? this.formato.tamano(despues) : '',
			ahorro: ahorro !== null ? this.formato.tamano(ahorro) : '',
		});
	}

	crearFilaRevision(trabajo) {
		const documento = this.documento;
		const fila = crearElemento(documento, 'div', 'fila-revision');
		const titulo = trabajo.titulo || '';
		fila.appendChild(crearElemento(documento, 'span', 'comp-titulo', titulo));
		const tamanos = this.textoTamanos(trabajo);
		if (tamanos) fila.appendChild(crearElemento(documento, 'span', 'comp-tam', tamanos));
		if (trabajo.estado === 'sustituyendo') {
			fila.appendChild(crearElemento(
				documento,
				'span',
				'etiqueta-trabajo',
				this.t('scriptorium.revision.estado.sustituyendo'),
			));
			return fila;
		}
		const acciones = crearElemento(documento, 'span', 'acciones-revision');
		const aprobar = crearElemento(documento, 'button', 'btn primary', this.t('scriptorium.revision.aprobar'));
		aprobar.type = 'button';
		aprobar.disabled = this.enCurso.has(`approve:${trabajo.id}`);
		const rechazar = crearElemento(documento, 'button', 'btn', this.t('scriptorium.revision.rechazar'));
		rechazar.type = 'button';
		rechazar.disabled = this.enCurso.has(`reject:${trabajo.id}`);
		aprobar.addEventListener('click', () => this.aprobarTrabajo(trabajo, [aprobar, rechazar]));
		rechazar.addEventListener('click', () => this.rechazarTrabajo(trabajo, [aprobar, rechazar]));
		acciones.append(aprobar, rechazar);
		fila.appendChild(acciones);
		return fila;
	}

	crearFilaPapelera(entrada) {
		const documento = this.documento;
		const fila = crearElemento(documento, 'div', 'fila-revision');
		fila.appendChild(crearElemento(documento, 'span', 'comp-titulo', entrada.titulo || ''));
		const tamano = numeroDe(entrada.tamano);
		if (tamano !== null) {
			fila.appendChild(crearElemento(
				documento,
				'span',
				'comp-tam',
				this.t('scriptorium.revision.libera', { tamano: this.formato.tamano(tamano) }),
			));
		}
		if (entrada.caduca_en) {
			const fecha = fechaLocalCorta(entrada.caduca_en, this.idioma());
			fila.appendChild(crearElemento(
				documento,
				'span',
				'comp-caduca',
				this.t('scriptorium.revision.se_borra', { fecha }),
			));
		}
		const deshacer = crearElemento(documento, 'button', 'btn', this.t('scriptorium.revision.deshacer'));
		deshacer.type = 'button';
		deshacer.disabled = this.enCurso.has(`restore:${entrada.id}`);
		deshacer.addEventListener('click', () => this.deshacerEntrada(entrada, [deshacer]));
		fila.appendChild(deshacer);
		return fila;
	}

	pintarRevision() {
		const revision = (Array.isArray(this.trabajos) ? this.trabajos : [])
			.filter((trabajo) => trabajo && (trabajo.estado === 'revision' || trabajo.estado === 'sustituyendo'));
		const papelera = Array.isArray(this.papelera) ? this.papelera : [];
		if (!revision.length && !papelera.length) {
			this.revisionEl.replaceChildren();
			this.revisionEl.hidden = true;
			return;
		}
		const documento = this.documento;
		this.revisionEl.hidden = false;
		const nodos = [crearElemento(documento, 'h2', 'rotulo', this.t('scriptorium.revision.titulo'))];
		if (revision.length) {
			nodos.push(crearElemento(documento, 'h3', 'rotulo', this.t('scriptorium.revision.en_revision')));
			for (const trabajo of revision) nodos.push(this.crearFilaRevision(trabajo));
		}
		if (papelera.length) {
			nodos.push(crearElemento(documento, 'h3', 'rotulo', this.t('scriptorium.revision.en_papelera')));
			for (const entrada of papelera) nodos.push(this.crearFilaPapelera(entrada));
		}
		this.revisionEl.replaceChildren(...nodos);
	}

	confirmar(texto, etiqueta) {
		if (this.ctx && typeof this.ctx.confirmar === 'function') {
			return intentar(() => this.ctx.confirmar(texto))
				.then((respuesta) => Boolean(respuesta))
				.catch((error) => {
					console.error('Falló la confirmación:', error);
					this.avisar(mensajeDe(error), true);
					return false;
				});
		}
		const documento = this.documento;
		if (!documento) return Promise.resolve(false);
		return new Promise((resolve) => {
			const velo = crearElemento(documento, 'div', 'modal-velo');
			const modal = crearElemento(documento, 'div', 'modal');
			modal.setAttribute('role', 'dialog');
			modal.setAttribute('aria-modal', 'true');
			modal.appendChild(crearElemento(documento, 'p', 'modal-texto', texto));
			const acciones = crearElemento(documento, 'div', 'modal-acciones');
			const cancelar = crearElemento(documento, 'button', 'btn', this.t('scriptorium.comun.cancelar'));
			cancelar.type = 'button';
			const aceptar = crearElemento(documento, 'button', 'btn primary', etiqueta);
			aceptar.type = 'button';
			let cerrado = false;
			const cerrar = (resultado) => {
				if (cerrado) return;
				cerrado = true;
				if (this.cerrarModal === cerrarActual) this.cerrarModal = null;
				velo.remove();
				resolve(resultado);
			};
			const cerrarActual = () => cerrar(false);
			this.cerrarModal = cerrarActual;
			cancelar.addEventListener('click', () => cerrar(false));
			aceptar.addEventListener('click', () => cerrar(true));
			velo.addEventListener('click', (evento) => {
				if (evento.target === velo) cerrar(false);
			});
			modal.addEventListener('keydown', (evento) => {
				if (evento.key === 'Escape') {
					evento.preventDefault();
					cerrar(false);
				}
			});
			acciones.append(cancelar, aceptar);
			modal.appendChild(acciones);
			velo.appendChild(modal);
			(documento.body || documento.documentElement).appendChild(velo);
			if (typeof aceptar.focus === 'function') aceptar.focus();
		});
	}

	async aprobarTrabajo(trabajo, botones = []) {
		const id = trabajo && trabajo.id;
		if (id === undefined || id === null || !this.api || typeof this.api.peticion !== 'function') return;
		const clave = `approve:${id}`;
		if (this.enCurso.has(clave)) return;
		this.enCurso.add(clave);
		for (const boton of botones) boton.disabled = true;
		try {
			await this.api.peticion(`/api/scriptorium/engine/jobs/${encodeURIComponent(id)}/approve`, { metodo: 'POST' });
			if (this.destruido) return;
			this.avisar(this.t('scriptorium.revision.aprobado'));
			this.recargarRevision();
		} catch (error) {
			if (this.destruido) return;
			console.error('No se pudo aprobar el trabajo:', error);
			this.avisar(mensajeDe(error), true);
		} finally {
			this.enCurso.delete(clave);
			if (!this.destruido) for (const boton of botones) boton.disabled = false;
		}
	}

	async rechazarTrabajo(trabajo, botones = []) {
		const id = trabajo && trabajo.id;
		if (id === undefined || id === null || !this.api || typeof this.api.peticion !== 'function') return;
		const clave = `reject:${id}`;
		if (this.enCurso.has(clave)) return;
		this.enCurso.add(clave);
		for (const boton of botones) boton.disabled = true;
		try {
			const confirmado = await this.confirmar(
				this.t('scriptorium.revision.confirmar_rechazo'),
				this.t('scriptorium.revision.rechazar'),
			);
			if (!confirmado || this.destruido) return;
			await this.api.peticion(`/api/scriptorium/engine/jobs/${encodeURIComponent(id)}/reject`, {
				metodo: 'POST',
				cuerpo: { reason: 'rechazado desde la web' },
			});
			if (this.destruido) return;
			this.avisar(this.t('scriptorium.revision.rechazado'));
			this.recargarRevision();
		} catch (error) {
			if (this.destruido) return;
			console.error('No se pudo rechazar el trabajo:', error);
			this.avisar(mensajeDe(error), true);
		} finally {
			this.enCurso.delete(clave);
			if (!this.destruido) for (const boton of botones) boton.disabled = false;
		}
	}

	async deshacerEntrada(entrada, botones = []) {
		const id = entrada && entrada.id;
		if (id === undefined || id === null || !this.api || typeof this.api.peticion !== 'function') return;
		const clave = `restore:${id}`;
		if (this.enCurso.has(clave)) return;
		this.enCurso.add(clave);
		for (const boton of botones) boton.disabled = true;
		try {
			const confirmado = await this.confirmar(
				this.t('scriptorium.revision.confirmar_deshacer'),
				this.t('scriptorium.revision.deshacer'),
			);
			if (!confirmado || this.destruido) return;
			await this.api.peticion(`/api/scriptorium/engine/trash/${encodeURIComponent(id)}/restore`, { metodo: 'POST' });
			if (this.destruido) return;
			this.avisar(this.t('scriptorium.revision.deshecho'));
			this.recargarRevision();
		} catch (error) {
			if (this.destruido) return;
			console.error('No se pudo deshacer la sustitución:', error);
			this.avisar(mensajeDe(error), true);
		} finally {
			this.enCurso.delete(clave);
			if (!this.destruido) for (const boton of botones) boton.disabled = false;
		}
	}

	actualizarBotonExentos() {
		if (!this.btnExentos) return;
		const datos = this.exenciones || {};
		let total = 0;
		for (const clave of ['libraries', 'folders', 'names']) {
			if (Array.isArray(datos[clave])) total += datos[clave].length;
		}
		this.btnExentos.textContent = total > 0
			? this.t('scriptorium.exentos.boton_numero', { n: total })
			: this.t('scriptorium.exentos.boton');
	}

	cargarExentos() {
		if (this.destruido || !this.api || typeof this.api.peticion !== 'function') return Promise.resolve();
		return intentar(() => this.api.peticion('/api/scriptorium/exclusions'))
			.then((respuesta) => {
				if (this.destruido) return;
				this.exenciones = normalizarExentos(respuesta);
				this.actualizarBotonExentos();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudieron cargar los exentos:', error);
				this.actualizarBotonExentos();
			});
	}

	// Relee los exentos antes de abrir: guardar sustituye las tres listas, así que
	// partir de una copia que no llegó borraría las del servidor.
	async abrirExentos() {
		if (this.destruido || this.cerrarExentos || this.abriendoExentos) return;
		this.abriendoExentos = true;
		try {
			this.exenciones = normalizarExentos(await this.api.peticion('/api/scriptorium/exclusions'));
		} catch (error) {
			console.error('No se pudieron cargar los exentos:', error);
			if (!this.destruido) this.avisar(mensajeDe(error), true);
			return;
		} finally {
			this.abriendoExentos = false;
		}
		if (this.destruido) return;
		this.actualizarBotonExentos();
		const bibliotecas = this.almacen && typeof this.almacen.bibliotecas === 'function'
			? this.almacen.bibliotecas()
			: [];
		this.cerrarExentos = abrirDialogoExentos({
			documento: this.documento,
			t: this.t,
			exentos: this.exenciones,
			bibliotecas,
			candidatos: this.candidatos,
			api: this.api,
			alGuardado: (limpias) => {
				if (this.destruido) return;
				this.exenciones = normalizarExentos(limpias);
				this.actualizarBotonExentos();
				this.avisar(this.t('scriptorium.exentos.guardados'));
				this.cargarCandidatos();
			},
			alCerrar: () => {
				this.cerrarExentos = null;
				if (this.btnExentos && typeof this.btnExentos.focus === 'function') this.btnExentos.focus();
			},
		});
	}

	cargarCandidatos() {
		if (this.destruido || !this.api || typeof this.api.candidatos !== 'function') return;
		const token = ++this.cargaToken;
		intentar(() => cargarTodasLasPaginas(this.api, () => !this.destruido && token === this.cargaToken))
			.then((respuesta) => {
				if (this.destruido || token !== this.cargaToken || !respuesta) return;
				this.errorEl.hidden = true;
				this.errorEl.textContent = '';
				this.aplicarResultado(respuesta, true);
			})
			.catch((error) => {
				if (this.destruido || token !== this.cargaToken) return;
				console.error('No se pudieron cargar los candidatos:', error);
				this.errorEl.textContent = this.t('scriptorium.compresion.error_cargar', { motivo: mensajeDe(error) });
				this.errorEl.hidden = false;
			});
	}

	cargarTrabajos() {
		if (this.destruido || !this.api || typeof this.api.trabajos !== 'function') return Promise.resolve();
		return intentar(() => this.api.trabajos())
			.then((respuesta) => {
				if (this.destruido) return;
				this.trabajos = Array.isArray(respuesta) ? respuesta : [];
				this.actualizarTrabajos();
				this.reprogramarTrabajos();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo consultar el trabajo de compresión:', error);
				this.errorEl.textContent = this.t('scriptorium.compresion.error_trabajo', { motivo: mensajeDe(error) });
				this.errorEl.hidden = false;
			});
	}

	cargarPapelera() {
		if (this.destruido || !this.api || typeof this.api.peticion !== 'function') return Promise.resolve();
		return intentar(() => this.api.peticion('/api/scriptorium/engine/trash'))
			.then((respuesta) => {
				if (this.destruido) return;
				this.papelera = Array.isArray(respuesta) ? respuesta : [];
				this.pintarRevision();
			})
			.catch((error) => {
				if (this.destruido) return;
				console.error('No se pudo consultar la papelera de compresión:', error);
			});
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.cerrarModal) {
			this.cerrarModal();
			this.cerrarModal = null;
		}
		if (this.cerrarExentos) {
			this.cerrarExentos();
			this.cerrarExentos = null;
		}
		if (this.intervaloTrabajos !== null) clearInterval(this.intervaloTrabajos);
		if (this.rafPendiente !== null && this.cancelarPendiente) this.cancelarPendiente();
		if (this.vistaEl) this.vistaEl.removeEventListener('scroll', this._alScroll);
		this.limpiarCuerpo();
		this.raiz.remove();
	}
}

export function montarCompresion(opciones) {
	const vista = new VistaCompresion(opciones);
	vista.iniciar();
	return vista;
}
