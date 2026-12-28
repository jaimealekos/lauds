// Cliente de las rutas de la API que no son navegación del catálogo.
const TIEMPO_LIMITE_POR_DEFECTO = 15000;

function mensajeDeError(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

export class ClienteApi {
	constructor(opciones = {}) {
		this.base = opciones.base === undefined ? '' : String(opciones.base);
		this.fetch = opciones.fetch || (globalThis.fetch ? globalThis.fetch.bind(globalThis) : null);
		const limite = Number(opciones.tiempoLimite);
		this.tiempoLimite = Number.isFinite(limite) && limite > 0
			? limite
			: TIEMPO_LIMITE_POR_DEFECTO;
	}

	async peticion(ruta, opciones = {}) {
		if (!this.fetch) throw new Error('El navegador no permite hacer peticiones al servidor');
		const controlador = typeof AbortController === 'function' ? new AbortController() : null;
		const limite = opciones.tiempoLimite || this.tiempoLimite;
		let temporizador = null;
		const esperar = new Promise((_, rechazar) => {
			temporizador = setTimeout(() => {
				if (controlador) controlador.abort();
				const error = new Error('El servidor no responde: se agotó el tiempo de espera');
				error.tipo = 'tiempo_agotado';
				rechazar(error);
			}, limite);
		});
		const init = {
			method: opciones.metodo || 'GET',
			headers: { Accept: 'application/json', ...(opciones.cabeceras || {}) },
		};
		if (opciones.cuerpo !== undefined) {
			init.body = JSON.stringify(opciones.cuerpo);
			init.headers['Content-Type'] = 'application/json';
		}
		if (controlador) init.signal = controlador.signal;
		let respuesta;
		let texto = '';
		try {
			respuesta = await Promise.race([
				this.fetch(`${this.base}${ruta}`, init),
				esperar,
			]);
			texto = await Promise.race([
				respuesta.text(),
				esperar,
			]);
		} catch (error) {
			if (error && error.tipo === 'tiempo_agotado') throw error;
			throw new Error(`No se pudo conectar con el servidor (${mensajeDeError(error)})`);
		} finally {
			clearTimeout(temporizador);
		}
		let cuerpo = null;
		if (texto) {
			try {
				cuerpo = JSON.parse(texto);
			} catch {
				if (respuesta.ok) throw new Error('La respuesta del servidor no es JSON válido');
				cuerpo = null;
			}
		}
		if (!respuesta.ok) {
			const motivo = cuerpo && typeof cuerpo.error === 'string' && cuerpo.error
				? cuerpo.error
				: `el servidor respondió ${respuesta.status}`;
			const error = new Error(motivo);
			error.status = respuesta.status;
			error.cuerpo = cuerpo;
			throw error;
		}
		return cuerpo;
	}

	estado() {
		return this.peticion('/api/core/status');
	}

	async estadoLocal() {
		try {
			return await this.peticion('/api/local/status');
		} catch (error) {
			if (error && error.status === 404) return null;
			throw error;
		}
	}

	releerPlex() {
		return this.peticion('/api/biblioteca/refresh', { metodo: 'POST' });
	}

	candidatos(opciones = {}) {
		const params = new URLSearchParams();
		for (const clave of ['library', 'kind', 'offset', 'limit', 'item']) {
			if (opciones[clave] !== undefined && opciones[clave] !== null) {
				params.set(clave, String(opciones[clave]));
			}
		}
		const consulta = params.toString();
		return this.peticion(`/api/scriptorium/candidates${consulta ? `?${consulta}` : ''}`);
	}

	trabajos() {
		return this.peticion('/api/scriptorium/engine/jobs');
	}

	probar(cuerpo) {
		return this.peticion('/api/scriptorium/probes', { metodo: 'POST', cuerpo });
	}

	recomprimir(cuerpo) {
		return this.peticion('/api/scriptorium/jobs', { metodo: 'POST', cuerpo });
	}
}

export function crearApi(opciones = {}) {
	return new ClienteApi(opciones);
}
