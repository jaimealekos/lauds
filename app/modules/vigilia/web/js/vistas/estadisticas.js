// Estadísticas de vídeo, hermana de laudstats (música): mismas nueve secciones,
// mismos filtros y misma piel. Aquí viven el estado, las peticiones y los clics;
// el marcado lo hacen los ficheros de ../estadisticas/.
import { formatoDe } from '/js/formato.js';
import { intentar } from '/js/vistas/comun.js';
import { rutaElemento } from '/biblioteca/js/publico.js';
import { crearPiezas } from '../estadisticas/piezas.js';
import { TANDA_IDEAS, filasIdea, rotuloMas } from '../estadisticas/ideas.js';
import {
	PINTORES,
	SECCIONES,
	TANDA_VISIONADOS,
	barraFiltros,
	filasVisionados,
	htmlPersona,
} from '../estadisticas/secciones.js';
import { rutaEstadisticas } from '../rutas.js';

const URL_API = '/api/vigilia/stats/';

// Los filtros duran lo que la página: volver a Estadísticas no los pierde.
const filtros = {
	periodo: '365d',
	biblioteca: '',
	cuenta: null, // null: aún sin elegir; se estrena con la cuenta dueña
	modo: 'month_current',
	atras: 0,
	dimension: 'movies',
	anyo: new Date().getFullYear(),
};

export function urlDe(punto, estado, extra = {}) {
	const query = new URLSearchParams();
	const todo = { period: estado.periodo, library: estado.biblioteca, account: estado.cuenta, ...extra };
	for (const [clave, valor] of Object.entries(todo)) {
		if (valor !== '' && valor !== null && valor !== undefined) query.set(clave, String(valor));
	}
	return `${URL_API}${punto}?${query}`;
}

// Selector que encuentra, tras repintar, el control equivalente a `nodo`.
export function selectorDeControl(nodo) {
	return [...nodo.attributes]
		.filter((a) => a.name === 'href' || a.name.startsWith('data-'))
		.map((a) => `[${a.name}="${a.value.replace(/["\\]/g, '\\$&')}"]`)
		.join('');
}

// Cambia el contenido de `caja` sin que el teclado pierda el sitio.
function repintar(caja, html) {
	const activo = document.activeElement;
	const selector = activo && activo !== caja && caja.contains(activo) ? selectorDeControl(activo) : '';
	caja.innerHTML = html;
	const nuevo = selector && caja.querySelector(selector);
	if (nuevo) nuevo.focus({ preventScroll: true });
}

class VistaEstadisticas {
	constructor(opciones) {
		this.api = opciones.api;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.navegar = opciones.navegar;
		this.ruta = opciones.ruta;
		this.ctx = opciones.ctx;
		this.p = crearPiezas({ ctx: opciones.ctx, formato: formatoDe(opciones.ctx), almacen: opciones.almacen, dpr: opciones.dpr });
		this.estado = { ...filtros, anios: [], ideas: new Map(), ultimoDia: '', pintados: 0 };
		this.info = null;
		this.turno = 0;
		this.destruido = false;
		this.cerrarDialogo = null;
	}

	iniciar() {
		this.armazon.fijarMigas([{ texto: this.p.t('titulo') }]);
		this.armazon.fijarControles(null);
		this.raiz = document.createElement('div');
		this.raiz.className = 'ls ls-video';
		this.raiz.innerHTML = `<nav class="ls-lat" aria-label="${this.p.esc(this.p.t('titulo'))}"></nav><div class="ls-cuerpo"><div class="ls-barra-filtros"></div><div class="ls-seccion"></div></div>`;
		this.lateral = this.raiz.querySelector('.ls-lat');
		this.barra = this.raiz.querySelector('.ls-barra-filtros');
		this.cuerpo = this.raiz.querySelector('.ls-seccion');
		this.raiz.addEventListener('click', (e) => this._alClic(e));
		this.raiz.addEventListener('keydown', (e) => this._alTeclear(e));
		this.raiz.addEventListener('change', (e) => this._alCambiar(e));
		this.contenidoEl.replaceChildren(this.raiz);
		this.cargar();
		return this;
	}

	actualizarRuta(ruta) {
		this.ruta = ruta;
		if (this.cerrarDialogo) this.cerrarDialogo();
		return this.cargar();
	}

	desmontar() {
		this.destruido = true;
		if (this.cerrarDialogo) this.cerrarDialogo();
	}

	_fijar(cambios) {
		Object.assign(this.estado, cambios);
		for (const clave of Object.keys(filtros)) filtros[clave] = this.estado[clave];
		return this.cargar();
	}

	_pedir(punto, extra) {
		return intentar(() => this.api.peticion(urlDe(punto, this.estado, extra)));
	}

	async _cargarInfo() {
		const info = await intentar(() => this.api.peticion(`${URL_API}status`));
		this.estado.anios = info.years;
		this.p.cuentas = new Map(info.accounts.map((c) => [c.id, c.name]));
		if (this.estado.cuenta === null) {
			const duenyo = info.accounts.some((c) => c.id === info.owner);
			this.estado.cuenta = duenyo ? info.owner : '';
			filtros.cuenta = this.estado.cuenta;
		}
		this.info = info;
	}

	async cargar() {
		const turno = ++this.turno;
		const vigente = () => !this.destruido && turno === this.turno;
		const seccion = this.ruta.seccion;
		this._pintarLateral(seccion);
		this.cuerpo.setAttribute('aria-busy', 'true');
		if (this.pintada !== seccion) this.cuerpo.innerHTML = `<p class="ls-cargando">${this.p.esc(this.p.t('cargando'))}</p>`;
		try {
			if (!this.info) await this._cargarInfo();
			if (!vigente()) return;
			repintar(this.barra, barraFiltros(this.p, seccion, this.estado, this.info));
			const pintor = PINTORES[seccion];
			const datos = await Promise.all(pintor.pedir(this.estado).map(([punto, extra]) => this._pedir(punto, extra)));
			if (!vigente()) return;
			this.p.tablas.clear();
			this.p.filas.clear();
			repintar(this.cuerpo, pintor.html(this.p, datos, this.estado));
			this.pintada = seccion;
			this._hacerPulsables();
		} catch (error) {
			if (!vigente()) return;
			console.error('No se pudieron cargar las estadísticas de vídeo:', error);
			this.pintada = '';
			this.cuerpo.innerHTML = `<div class="vacio" role="alert"><div class="vacio-titulo">${this.p.esc(this.p.t('error'))}</div>
				<div class="vacio-texto">${this.p.esc(error.message || String(error))}</div>
				<button type="button" class="btn" data-reintentar>${this.p.esc(this.ctx.t('vigilia.comun.reintentar'))}</button></div>`;
		} finally {
			if (vigente()) this.cuerpo.setAttribute('aria-busy', 'false');
		}
	}

	_pintarLateral(actual) {
		repintar(this.lateral, SECCIONES.map((s) => (
			`<a class="ls-enlace${s === actual ? ' activa' : ''}"${s === actual ? ' aria-current="page"' : ''} href="${rutaEstadisticas(s)}">${this.p.esc(this.p.t(`seccion.${s}`))}</a>`
		)).join(''));
	}

	// Las filas de un ranking con destino se alcanzan también con el teclado.
	_hacerPulsables() {
		for (const fila of this.cuerpo.querySelectorAll('[data-abrir] .ls-ranking li')) {
			const dato = this._datoDe(fila);
			if (!dato || (dato.tipo === 'titulo' && !dato.fila.id)) continue;
			fila.classList.add('ls-pulsable');
			fila.tabIndex = 0;
			fila.setAttribute('role', 'link');
			// Como imagen, la lista escondería sus enlaces a los lectores de pantalla.
			fila.parentElement.removeAttribute('role');
		}
	}

	// En la tabla alternativa, cada título lleva a su ficha.
	_enlazarTabla(caja) {
		const filas = this.p.filas.get(caja.id) || [];
		caja.querySelectorAll('.ls-tabla tbody tr').forEach((tr, i) => {
			if (!filas[i] || !filas[i].id) return;
			const enlace = document.createElement('a');
			enlace.className = 'ls-ir';
			enlace.href = rutaElemento(filas[i].id);
			enlace.append(...tr.cells[0].childNodes);
			tr.cells[0].append(enlace);
		});
	}

	_datoDe(nodo) {
		const viz = nodo.closest('[data-abrir]');
		if (!viz) return null;
		const punto = nodo.closest('.ls-punto');
		const li = nodo.closest('.ls-ranking li');
		if (!punto && !li) return null;
		const indice = punto ? Number(punto.dataset.i) : [...li.parentElement.children].indexOf(li);
		const fila = this.p.filas.get(viz.id)[indice];
		return fila ? { tipo: viz.dataset.abrir, fila } : null;
	}

	_abrir(nodo) {
		const dato = this._datoDe(nodo);
		if (!dato) return;
		if (dato.tipo === 'persona') this.abrirPersona(dato.fila.key);
		else if (dato.fila.id) this.navegar(rutaElemento(dato.fila.id));
	}

	_alTeclear(evento) {
		if ((evento.key === 'Enter' || evento.key === ' ') && evento.target.classList.contains('ls-pulsable')) {
			evento.preventDefault();
			this._abrir(evento.target);
		}
	}

	_alCambiar(evento) {
		const filtro = evento.target.dataset.filtro;
		if (filtro) this._fijar({ [filtro]: evento.target.value });
	}

	_alClic(evento) {
		const boton = evento.target.closest('button');
		if (!boton) {
			this._abrir(evento.target);
			return;
		}
		const d = boton.dataset;
		if (d.viz) this._alternarTabla(boton);
		else if (d.periodo) this._fijar({ periodo: d.periodo });
		else if (d.modo) this._fijar({ modo: d.modo, atras: 0 });
		else if (d.paso) this._fijar({ atras: Math.max(0, this.estado.atras + Number(d.paso)) });
		else if (d.dimension) this._fijar({ dimension: d.dimension });
		else if (d.anyo) this._fijar({ anyo: Number(d.anyo) });
		else if (d.persona) this.abrirPersona(d.persona);
		else if (d.masIdeas) this._masIdeas(boton);
		else if ('masVisionados' in d) this._masVisionados(boton);
		else if ('reintentar' in d) this.cargar();
	}

	_alternarTabla(boton) {
		const caja = this.cuerpo.querySelector(`#${boton.dataset.viz}`);
		const conTabla = boton.getAttribute('aria-pressed') !== 'true';
		boton.setAttribute('aria-pressed', String(conTabla));
		boton.textContent = `⊞ ${this.p.t(conTabla ? 'verGrafica' : 'verTabla')}`;
		caja.innerHTML = conTabla ? this.p.tablaDe(caja.id) : this.p.tablas.get(caja.id).dibujo;
		if (conTabla) this._enlazarTabla(caja);
		else this._hacerPulsables();
	}

	_masIdeas(boton) {
		const tanda = this.estado.ideas.get(boton.dataset.masIdeas);
		const total = tanda.idea.items.length;
		const hasta = Math.min(total, tanda.pintadas + TANDA_IDEAS);
		boton.closest('.ls-insp').querySelector('.ls-lista').insertAdjacentHTML('beforeend', filasIdea(this.p, tanda.idea, tanda.pintadas, hasta));
		tanda.pintadas = hasta;
		boton.hidden = hasta === total;
		boton.textContent = rotuloMas(this.p, hasta, total);
	}

	async _masVisionados(boton) {
		// Con otra carga en curso, los filtros ya no son los de la tabla que se ve.
		if (this.cuerpo.getAttribute('aria-busy') === 'true') return;
		const turno = this.turno;
		boton.disabled = true;
		try {
			const tanda = await this._pedir('plays', {
				mode: this.estado.modo, back: this.estado.atras, limit: TANDA_VISIONADOS, offset: this.estado.pintados,
			});
			if (this.destruido || turno !== this.turno) return;
			const { html, dia } = filasVisionados(this.p, tanda.rows, this.estado.ultimoDia);
			this.cuerpo.querySelector('#ls-v-visionados').insertAdjacentHTML('beforeend', html);
			this.estado.ultimoDia = dia;
			this.estado.pintados += tanda.rows.length;
			boton.hidden = !tanda.rows.length || this.estado.pintados >= tanda.total;
		} catch (error) {
			console.error('No se pudieron cargar más visionados:', error);
			this.ctx.tostar(this.p.t('error'), true);
		} finally {
			boton.disabled = false;
		}
	}

	async abrirPersona(nombre) {
		if (this.cerrarDialogo) this.cerrarDialogo();
		const foco = document.activeElement;
		const velo = document.createElement('div');
		velo.className = 'modal-velo';
		velo.innerHTML = `<div class="modal modal-estadisticas ls-video" role="dialog" aria-modal="true" aria-labelledby="ls-v-persona" tabindex="-1">
			<h2 class="modal-titulo" id="ls-v-persona">${this.p.esc(nombre)}</h2>
			<div class="ls-ficha"><p class="ls-cargando">${this.p.esc(this.p.t('cargando'))}</p></div>
			<div class="modal-acciones"><button type="button" class="btn" data-cerrar>${this.p.esc(this.p.t('cerrar'))}</button></div></div>`;
		const modal = velo.firstElementChild;
		const cerrar = () => {
			document.removeEventListener('keydown', alTeclear, true);
			velo.remove();
			this.cerrarDialogo = null;
			if (foco && foco.isConnected) foco.focus();
		};
		const alTeclear = (e) => {
			if (e.key === 'Escape') {
				e.stopPropagation();
				cerrar();
			} else if (e.key === 'Tab') {
				retenerFoco(e, modal);
			}
		};
		velo.addEventListener('click', (e) => {
			if (e.target === velo || e.target.closest('[data-cerrar]')) cerrar();
		});
		document.addEventListener('keydown', alTeclear, true);
		this.cerrarDialogo = cerrar;
		document.body.appendChild(velo);
		modal.focus();
		const ficha = modal.querySelector('.ls-ficha');
		try {
			ficha.innerHTML = htmlPersona(this.p, await this._pedir('person', { name: nombre }));
		} catch (error) {
			console.error('No se pudo cargar la ficha de la persona:', error);
			ficha.innerHTML = `<p class="ls-vacio" role="alert">${this.p.esc(this.p.t('error'))} ${this.p.esc(error.message || String(error))}</p>`;
		}
	}
}

function retenerFoco(evento, modal) {
	const focos = [...modal.querySelectorAll('a[href], button:not([disabled])')];
	const primero = focos[0];
	const ultimo = focos[focos.length - 1];
	const actual = document.activeElement;
	if (evento.shiftKey && (actual === primero || actual === modal)) {
		evento.preventDefault();
		ultimo.focus();
	} else if (!evento.shiftKey && actual === ultimo) {
		evento.preventDefault();
		primero.focus();
	}
}

export function montarEstadisticas(opciones) {
	return new VistaEstadisticas(opciones).iniciar();
}
