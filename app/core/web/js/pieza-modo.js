// La pieza de modo: un único botón junto al nombre con la bobina (vídeo) o el
// vinilo (música). Al cambiar, la que está se desenrosca y cae tras la línea
// base del nombre; la otra sube, gira y encaja.

const DURACION = 1300;
const FUERA = 'translateY(125%)';

// Colores en variables (--pieza-*): grafito, para que el ámbar sea solo del nombre.
const PIEZAS = {
	video: '<svg viewBox="0 0 40 40" aria-hidden="true"><path fill="var(--pieza)" fill-rule="evenodd" d="M0 20a20 20 0 1 0 40 0a20 20 0 1 0 -40 0zM15.1 8.8a4.9 4.9 0 1 0 9.8 0a4.9 4.9 0 1 0 -9.8 0zM25.75 16.54a4.9 4.9 0 1 0 9.8 0a4.9 4.9 0 1 0 -9.8 0zM21.68 29.06a4.9 4.9 0 1 0 9.8 0a4.9 4.9 0 1 0 -9.8 0zM8.52 29.06a4.9 4.9 0 1 0 9.8 0a4.9 4.9 0 1 0 -9.8 0zM4.45 16.54a4.9 4.9 0 1 0 9.8 0a4.9 4.9 0 1 0 -9.8 0z"/><circle cx="20" cy="20" r="4.6" fill="var(--pieza-centro)"/><circle cx="20" cy="20" r="1.7" fill="var(--ink-0)"/></svg>',
	musica: '<svg viewBox="0 0 40 40" aria-hidden="true"><circle cx="20" cy="20" r="20" fill="var(--pieza)"/><path d="M20 4.2A15.8 15.8 0 0 1 35.8 20M20 8A12 12 0 0 1 32 20M20 35.8A15.8 15.8 0 0 1 4.2 20M20 32A12 12 0 0 1 8 20" fill="none" stroke="var(--ink-0)" stroke-width="1.5" stroke-linecap="round"/><circle cx="20" cy="20" r="8.6" fill="var(--ink-0)"/><circle cx="20" cy="20" r="6.8" fill="var(--pieza-centro)"/><circle cx="20" cy="20" r="1.7" fill="var(--ink-0)"/></svg>',
};

const SALIDA = [
	{ offset: 0, transform: 'translateY(0) rotate(0deg) scale(1)', easing: 'ease-out' },
	{ offset: .07, transform: 'translateY(0) rotate(12deg) scale(.93)', easing: 'cubic-bezier(.5, 0, .2, 1)' },
	{ offset: .28, transform: 'translateY(-3%) rotate(-96deg) scale(1.08)', easing: 'cubic-bezier(.55, 0, .9, .5)' },
	{ offset: .52, transform: `${FUERA} rotate(-250deg) scale(1.08)` },
	{ offset: 1, transform: `${FUERA} rotate(-250deg) scale(1.08)` },
];

const ENTRADA = [
	{ offset: 0, transform: `${FUERA} rotate(250deg) scale(1.08)` },
	{ offset: .52, transform: `${FUERA} rotate(250deg) scale(1.08)`, easing: 'cubic-bezier(.1, .6, .3, 1)' },
	{ offset: .77, transform: 'translateY(-3%) rotate(96deg) scale(1.08)', easing: 'cubic-bezier(.6, 0, .3, 1)' },
	{ offset: .93, transform: 'translateY(0) rotate(-12deg) scale(.95)', easing: 'ease-out' },
	{ offset: 1, transform: 'translateY(0) rotate(0deg) scale(1)' },
];

export class PiezaModo {
	constructor(documento, { modo, alPulsar }) {
		this.documento = documento;
		this._animaciones = [];
		this.boton = documento.createElement('button');
		this.boton.type = 'button';
		this.boton.className = 'modo';
		this.boton.dataset.modo = modo;
		const ventana = documento.createElement('span');
		ventana.className = 'modo-ventana';
		this._piezas = {};
		for (const clave of Object.keys(PIEZAS)) {
			const pieza = documento.createElement('span');
			pieza.className = `modo-pieza modo-pieza-${clave}`;
			pieza.innerHTML = PIEZAS[clave];
			this._piezas[clave] = pieza;
			ventana.appendChild(pieza);
		}
		this.boton.appendChild(ventana);
		this.boton.addEventListener('click', alPulsar);
	}

	rotular(texto) {
		this.boton.setAttribute('aria-label', texto);
	}

	cambiar(modo) {
		const anterior = this.boton.dataset.modo;
		if (anterior === modo) return;
		this.boton.dataset.modo = modo;
		// A mitad de un cambio, el contrario es el mismo movimiento hacia atrás.
		if (this._animaciones.length) {
			for (const animacion of this._animaciones) animacion.reverse();
			return;
		}
		if (!this._puedeAnimar()) return;
		const opciones = { duration: DURACION, fill: 'both' };
		const sale = this._piezas[anterior].animate(SALIDA, opciones);
		const entra = this._piezas[modo].animate(ENTRADA, opciones);
		this._animaciones = [sale, entra];
		entra.onfinish = () => {
			this._animaciones = [];
			sale.cancel();
			entra.cancel();
		};
	}

	_puedeAnimar() {
		if (typeof this._piezas.video.animate !== 'function') return false;
		const ventana = this.documento.defaultView;
		return !(ventana && ventana.matchMedia('(prefers-reduced-motion: reduce)').matches);
	}
}
