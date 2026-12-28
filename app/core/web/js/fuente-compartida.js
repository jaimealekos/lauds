// EventSource compartido: una sola conexión por URL y pestaña.
//
// El navegador admite seis conexiones HTTP/1.1 por servidor y un EventSource
// ocupa una mientras vive. Si el armazón y el almacén abren cada uno el suyo
// contra /api/biblioteca/sync/events, tres pestañas de lauds agotan el cupo y cualquier
// otra petición al mismo puerto se queda en cola sin plazo (lauds no arranca).
// Esta clase imita la parte de EventSource que se usa (addEventListener,
// removeEventListener, close, readyState y las constantes de estado) y reparte
// una única conexión real entre todos los que piden la misma URL.

const abiertas = new Map();

export class FuenteCompartida {
	static CONNECTING = 0;
	static OPEN = 1;
	static CLOSED = 2;

	constructor(url) {
		let entrada = abiertas.get(url);
		if (!entrada || entrada.fuente.readyState === FuenteCompartida.CLOSED) {
			// El global se lee al abrir, no al cargar el fichero.
			const Nativa = globalThis.EventSource;
			if (typeof Nativa !== 'function') {
				throw new Error('Este navegador no tiene EventSource');
			}
			entrada = { fuente: new Nativa(url), usos: 0 };
			abiertas.set(url, entrada);
		}
		entrada.usos += 1;
		this._url = url;
		this._entrada = entrada;
		this._escuchas = [];
		this._cerrada = false;
	}

	get readyState() {
		return this._cerrada ? FuenteCompartida.CLOSED : this._entrada.fuente.readyState;
	}

	addEventListener(tipo, fn) {
		if (this._cerrada) return;
		this._entrada.fuente.addEventListener(tipo, fn);
		this._escuchas.push([tipo, fn]);
	}

	removeEventListener(tipo, fn) {
		this._entrada.fuente.removeEventListener(tipo, fn);
		this._escuchas = this._escuchas.filter(([t, f]) => t !== tipo || f !== fn);
	}

	// Quita solo las escuchas de quien cierra; la conexión real se cierra
	// cuando la suelta el último.
	close() {
		if (this._cerrada) return;
		this._cerrada = true;
		for (const [tipo, fn] of this._escuchas) {
			this._entrada.fuente.removeEventListener(tipo, fn);
		}
		this._escuchas = [];
		this._entrada.usos -= 1;
		if (this._entrada.usos === 0) {
			this._entrada.fuente.close();
			if (abiertas.get(this._url) === this._entrada) abiertas.delete(this._url);
		}
	}
}
