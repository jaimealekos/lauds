// Cambio de menú entre vídeo y música, al compás de la pieza de modo
// (pieza-modo.js): cada fila se desencaja y se mete por el borde izquierdo de
// la columna; cuando no queda ninguna, las del otro menú salen de ahí y encajan.

const DURACION = 1300;
const SALIDA_FILA = 460;
const EMPIEZA_ENTRADA = 600;
const ENTRADA_FILA = 560;
// De la primera fila a la última: así dura lo mismo con ocho filas que con cuarenta.
const ESCALON_TOTAL = 140;
const ESCALON_MAXIMO = 24;
const ALTO_MAXIMO_FILA = 64;

// Los 24 px son el margen de la fila y su marca de activa, que asoma por la izquierda.
const FUERA = 'translateX(calc(-100% - 24px))';
const SALIDA = [
	{ offset: 0, transform: 'translateX(0)', easing: 'ease-out' },
	{ offset: .26, transform: 'translateX(7px)', easing: 'cubic-bezier(.55, 0, .9, .5)' },
	{ offset: 1, transform: FUERA },
];
const ENTRADA = [
	{ offset: 0, transform: FUERA, easing: 'cubic-bezier(.1, .6, .3, 1)' },
	{ offset: .66, transform: 'translateX(7px)', easing: 'cubic-bezier(.6, 0, .3, 1)' },
	{ offset: .88, transform: 'translateX(-2px)', easing: 'ease-out' },
	{ offset: 1, transform: 'translateX(0)' },
];

function puedeAnimar(menu) {
	if (typeof menu.animate !== 'function') return false;
	const ventana = menu.ownerDocument.defaultView;
	return !(ventana && ventana.matchMedia('(prefers-reduced-motion: reduce)').matches);
}

// Las filas a la vista, sea cual sea el módulo que las pinta: se baja por los
// contenedores hasta lo que ya tiene alto de fila.
function filasDe(nodo, limite, salida = []) {
	for (const hijo of nodo.children) {
		const { top, height } = hijo.getBoundingClientRect();
		if (!height || top >= limite) continue;
		if (height <= ALTO_MAXIMO_FILA || !hijo.children.length) salida.push(hijo);
		else filasDe(hijo, limite, salida);
	}
	return salida;
}

export class CambioMenu {
	constructor(rail, menu) {
		this.rail = rail;
		this.menu = menu;
		this._marcha = null;
	}

	// Se llama justo antes de cambiar el menú, con el que sale todavía pintado.
	empezar() {
		if (this._marcha) {
			this._invertir();
			return;
		}
		if (!puedeAnimar(this.menu) || !this.menu.offsetParent) return;
		const capa = this._crearCapa();
		const salen = this._animar(filasDe(capa, this._limite()), SALIDA, 0, SALIDA_FILA);
		if (!salen.size) {
			capa.remove();
			return;
		}
		const reloj = [...salen.values()][0];
		reloj.onfinish = () => this._terminar();
		const observador = new MutationObserver(() => this._entrar());
		this._marcha = { capas: [capa], salen, entran: new Map(), reloj, observador };
		// Al acabar esta tarea el menú nuevo ya está pintado, y aún no se ha visto. Si un
		// módulo lo repinta a mitad, sus filas nuevas se suman al movimiento.
		observador.observe(this.menu, { childList: true, subtree: true });
		queueMicrotask(() => this._entrar());
	}

	_entrar() {
		const marcha = this._marcha;
		if (!marcha || marcha.capas.length > 1) return;
		const filas = filasDe(this.menu, this._limite());
		const nuevas = this._animar(filas, ENTRADA, EMPIEZA_ENTRADA, ENTRADA_FILA, marcha.entran);
		for (const [fila, animacion] of nuevas) {
			animacion.currentTime = marcha.reloj.currentTime;
			marcha.entran.set(fila, animacion);
		}
	}

	// A mitad de un cambio, el contrario es el mismo movimiento hacia atrás. El
	// menú de verdad espera oculto: lo que se mueve son las copias de los dos.
	_invertir() {
		const marcha = this._marcha;
		if (marcha.capas.length === 1) {
			marcha.observador.disconnect();
			const capa = this._crearCapa();
			const copias = this._animar(filasDe(capa, this._limite()), ENTRADA, EMPIEZA_ENTRADA, ENTRADA_FILA);
			for (const animacion of copias.values()) animacion.currentTime = marcha.reloj.currentTime;
			for (const animacion of marcha.entran.values()) animacion.cancel();
			marcha.entran = copias;
			marcha.capas.push(capa);
			this.menu.style.visibility = 'hidden';
		}
		for (const animacion of [...marcha.salen.values(), ...marcha.entran.values()]) animacion.reverse();
	}

	_terminar() {
		const { capas, entran, observador } = this._marcha;
		this._marcha = null;
		observador.disconnect();
		for (const animacion of entran.values()) animacion.cancel();
		this.menu.style.visibility = '';
		for (const capa of capas) capa.remove();
	}

	_limite() {
		return this.rail.getBoundingClientRect().bottom;
	}

	// Todas las animaciones duran lo mismo en total: así acaban, y se invierten, a la vez.
	_animar(filas, fotogramas, retraso, duracion, yaAnimadas = new Map()) {
		const escalon = Math.min(ESCALON_MAXIMO, ESCALON_TOTAL / Math.max(1, filas.length - 1));
		const animaciones = new Map();
		filas.forEach((fila, i) => {
			if (yaAnimadas.has(fila)) return;
			const delay = retraso + i * escalon;
			animaciones.set(fila, fila.animate(fotogramas, {
				delay, duration: duracion, endDelay: DURACION - delay - duracion, fill: 'both',
			}));
		});
		return animaciones;
	}

	// Copia del menú tal como se ve, encima de él y con su mismo desplazamiento.
	_crearCapa() {
		const desplazado = this.rail.scrollTop;
		const arriba = this.menu.offsetTop;
		const capa = this.menu.ownerDocument.createElement('div');
		capa.className = 'rail-menu-copia';
		capa.setAttribute('aria-hidden', 'true');
		capa.inert = true;
		capa.style.top = `${arriba}px`;
		capa.style.height = `${Math.max(0, this.rail.clientHeight - arriba)}px`;
		const copia = this.menu.cloneNode(true);
		copia.style.visibility = '';
		copia.style.marginTop = `${-desplazado}px`;
		for (const nodo of copia.querySelectorAll('[id]')) nodo.removeAttribute('id');
		capa.appendChild(copia);
		this.rail.scrollTop = 0;
		this.rail.appendChild(capa);
		return capa;
	}
}
