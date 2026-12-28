// Envío periódico del progreso de reproducción al núcleo.
export class Progreso {
	constructor({ enviar, intervaloMs = 10000, reloj = globalThis }) {
		this.enviar = typeof enviar === 'function' ? enviar : () => Promise.resolve();
		this.intervaloMs = intervaloMs;
		this.reloj = reloj || globalThis;
		this.estado = null;
		this.ms = 0;
		this.temporizador = null;
		this.destruido = false;
	}

	_enviar(estado, ms) {
		this.ms = ms;
		try {
			const resultado = this.enviar({ time_ms: Math.max(0, Math.round(ms)), state: estado });
			if (resultado && typeof resultado.catch === 'function') {
				resultado.catch(() => {});
			}
		} catch {
			// Un fallo de envío no se enseña: se reintenta con el siguiente.
		}
	}

	_programar() {
		this._pararTemporizador();
		if (this.destruido) return;
		this.temporizador = this.reloj.setTimeout(() => {
			this.temporizador = null;
			if (this.destruido || this.estado !== 'playing') return;
			this._enviar('playing', this.ms);
			this._programar();
		}, this.intervaloMs);
		if (this.temporizador && typeof this.temporizador.unref === 'function') {
			this.temporizador.unref();
		}
	}

	_pararTemporizador() {
		if (this.temporizador !== null && this.temporizador !== undefined) {
			this.reloj.clearTimeout(this.temporizador);
			this.temporizador = null;
		}
	}

	reproduciendo(ms) {
		if (this.destruido) return;
		const cambio = this.estado !== 'playing';
		this.estado = 'playing';
		this.ms = ms;
		if (cambio) {
			this._enviar('playing', ms);
			this._programar();
		}
	}

	pausado(ms) {
		if (this.destruido) return;
		const cambio = this.estado !== 'paused';
		this.estado = 'paused';
		this.ms = ms;
		this._pararTemporizador();
		if (cambio) this._enviar('paused', ms);
	}

	parado(ms) {
		if (this.destruido) return;
		const cambio = this.estado !== 'stopped';
		this.estado = 'stopped';
		this.ms = ms;
		this._pararTemporizador();
		if (cambio) this._enviar('stopped', ms);
	}

	destruir() {
		if (this.destruido) return;
		this.destruido = true;
		this._pararTemporizador();
	}
}
