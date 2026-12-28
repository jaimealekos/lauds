// Modelo de tiempo del fichero frente al tiempo del elemento <video>.
const MARGEN_FINAL_MS = 1000;

export class Linea {
	constructor({ duracionMs, seek }) {
		this.duracionMs = Number(duracionMs) || 0;
		this.seek = seek === 'restart' ? 'restart' : 'native';
		this._base = 0;
	}

	base() {
		return this._base;
	}

	ahora(currentTimeSeg) {
		const segundos = Number(currentTimeSeg);
		return this._base + (Number.isFinite(segundos) ? segundos * 1000 : 0);
	}

	saltar(destinoMs, bufferedRangos) {
		const maximo = Math.max(0, this.duracionMs - MARGEN_FINAL_MS);
		const destino = Math.min(Math.max(0, Number(destinoMs) || 0), maximo);
		if (this.seek === 'native') {
			return { tipo: 'local', currentTime: destino / 1000 };
		}
		const enVideoSeg = (destino - this._base) / 1000;
		const rangos = Array.isArray(bufferedRangos) ? bufferedRangos : [];
		for (const rango of rangos) {
			if (!Array.isArray(rango)) continue;
			const inicio = Number(rango[0]);
			const fin = Number(rango[1]);
			if (!Number.isFinite(inicio) || !Number.isFinite(fin)) continue;
			if (enVideoSeg >= inicio && enVideoSeg <= fin) {
				return { tipo: 'local', currentTime: enVideoSeg };
			}
		}
		// El núcleo solo admite milisegundos enteros en start_ms.
		const inicioMs = Math.round(destino);
		this._base = inicioMs;
		return { tipo: 'reinicio', startMs: inicioMs };
	}
}
