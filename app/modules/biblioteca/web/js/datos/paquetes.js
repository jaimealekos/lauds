// Descarga y descodificación de paquetes, y caché del manifiesto.
import { conPresupuesto, trocear } from './troceo.js';

export const CLAVE_MANIFIESTO = 'bibliotecario.manifiesto';
const TIEMPO_LIMITE_DESCARGA = 15000;

function traerConLimite(traer, url, opciones) {
	const controlador = new AbortController();
	let temporizador;
	const limite = new Promise((_, rechazar) => {
		temporizador = setTimeout(() => {
			controlador.abort();
			const error = new Error(`Tiempo límite de descarga (${TIEMPO_LIMITE_DESCARGA} ms) en ${url}`);
			error.tiempoLimite = true;
			rechazar(error);
		}, TIEMPO_LIMITE_DESCARGA);
	});
	limite.catch(() => {});
	const opcionesConSenal = opciones
		? { ...opciones, signal: controlador.signal }
		: { signal: controlador.signal };
	let peticion;
	try {
		peticion = Promise.resolve(traer(url, opcionesConSenal));
	} catch (error) {
		clearTimeout(temporizador);
		peticion = Promise.reject(error);
	}
	return {
		respuesta: Promise.race([peticion, limite]),
		limitar: (promesa) => Promise.race([promesa, limite]),
		terminar: () => clearTimeout(temporizador),
	};
}

function mensajeError(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function errorConEstado(mensaje, estado, tipo) {
	const error = new Error(mensaje);
	if (estado !== undefined) error.status = estado;
	if (tipo !== undefined) error.tipo = tipo;
	return error;
}

export function validarManifiesto(manifiesto) {
	if (!manifiesto || typeof manifiesto !== 'object') {
		throw new Error('Manifiesto inválido: no es un objeto');
	}
	if (typeof manifiesto.version !== 'string' || !manifiesto.version) {
		throw new Error('Manifiesto inválido: falta version');
	}
	if (!Array.isArray(manifiesto.libraries)) {
		throw new Error('Manifiesto inválido: falta libraries');
	}
	return manifiesto;
}

export function borrarManifiesto(almacenamiento) {
	if (!almacenamiento || typeof almacenamiento.removeItem !== 'function') return;
	try {
		almacenamiento.removeItem(CLAVE_MANIFIESTO);
	} catch (error) {
		console.warn('No se pudo borrar el manifiesto guardado:', mensajeError(error));
	}
}

export function leerManifiestoGuardado(almacenamiento) {
	if (!almacenamiento || typeof almacenamiento.getItem !== 'function') return null;
	let texto;
	try {
		texto = almacenamiento.getItem(CLAVE_MANIFIESTO);
	} catch (error) {
		console.warn('No se pudo leer el manifiesto guardado:', mensajeError(error));
		return null;
	}
	if (texto === null || texto === undefined) return null;
	try {
		return validarManifiesto(JSON.parse(texto));
	} catch (error) {
		console.warn('Manifiesto guardado corrupto; se descarta:', mensajeError(error));
		borrarManifiesto(almacenamiento);
		return null;
	}
}

// Devuelve true si se guardó; false si falló (por ejemplo, por cuota).
export function guardarManifiesto(almacenamiento, manifiesto) {
	if (!almacenamiento || typeof almacenamiento.setItem !== 'function') return true;
	try {
		almacenamiento.setItem(CLAVE_MANIFIESTO, JSON.stringify(manifiesto));
		return true;
	} catch (error) {
		return false;
	}
}

async function leerCuerpo(respuesta) {
	if (respuesta && typeof respuesta.text === 'function') {
		const texto = await respuesta.text();
		return await conPresupuesto(() => JSON.parse(texto));
	}
	if (respuesta && typeof respuesta.json === 'function') {
		return await conPresupuesto(() => respuesta.json());
	}
	throw new Error('Respuesta sin cuerpo legible');
}

function estadoDe(respuesta) {
	if (respuesta && typeof respuesta.status === 'number') return respuesta.status;
	if (respuesta && typeof respuesta.ok === 'boolean') return respuesta.ok ? 200 : 500;
	return 200;
}

export async function pedirManifiesto(traer, url, versionPrevia) {
	const opcionesPeticion = versionPrevia
		? { headers: { 'If-None-Match': `"${versionPrevia}"` } }
		: undefined;
	const descarga = traerConLimite(traer, url, opcionesPeticion);
	try {
		let respuesta;
		try {
			respuesta = await descarga.respuesta;
		} catch (error) {
			throw errorConEstado(
				`Sin red al pedir el manifiesto (${url}): ${mensajeError(error)}`,
				undefined,
				'red',
			);
		}
		const estado = estadoDe(respuesta);
		if (estado === 304) return { noModificado: true, manifiesto: null };
		if (estado !== 200) {
			throw errorConEstado(`HTTP ${estado} al pedir el manifiesto (${url})`, estado, 'red');
		}
		try {
			const manifiesto = validarManifiesto(await descarga.limitar(leerCuerpo(respuesta)));
			return { noModificado: false, manifiesto };
		} catch (error) {
			if (error && error.tiempoLimite) {
				throw errorConEstado(
					`Sin red al pedir el manifiesto (${url}): ${mensajeError(error)}`,
					undefined,
					'red',
				);
			}
			throw errorConEstado(
				`Manifiesto roto (${url}): ${mensajeError(error)}`,
				undefined,
				'roto',
			);
		}
	} finally {
		descarga.terminar();
	}
}

export async function pedirPaquete(traer, url) {
	const descarga = traerConLimite(traer, url);
	try {
		let respuesta;
		try {
			respuesta = await descarga.respuesta;
		} catch (error) {
			throw errorConEstado(
				`Sin red al pedir el paquete (${url}): ${mensajeError(error)}`,
				undefined,
				'red',
			);
		}
		const estado = estadoDe(respuesta);
		if (estado === 404) {
			throw errorConEstado(`No existe el paquete (${url})`, 404, 'paquete');
		}
		if (estado !== 200) {
			throw errorConEstado(`HTTP ${estado} al bajar el paquete (${url})`, estado, 'red');
		}
		try {
			return await descarga.limitar(leerCuerpo(respuesta));
		} catch (error) {
			if (error && error.tiempoLimite) {
				throw errorConEstado(
					`Sin red al pedir el paquete (${url}): ${mensajeError(error)}`,
					undefined,
					'red',
				);
			}
			throw errorConEstado(
				`Paquete roto (${url}): ${mensajeError(error)}`,
				undefined,
				'roto',
			);
		}
	} finally {
		descarga.terminar();
	}
}

const FAMILIAS_SIN_BIBLIOTECA = new Set([
	'details', 'health', 'people', 'casts', 'credits', 'fullcasts',
]);

export async function descodificarPaquete(cuerpo, bibliotecaEsperada) {
	if (!cuerpo || typeof cuerpo !== 'object') {
		throw new Error('Paquete inválido: no es un objeto');
	}
	const {
		family: familia,
		library: biblioteca,
		cols: columnas,
		rows: filasCuerpo,
	} = cuerpo;
	if (!Array.isArray(columnas) || !Array.isArray(filasCuerpo)) {
		throw new Error('Paquete inválido: faltan cols o rows');
	}
	const filas = new Array(filasCuerpo.length);
	await trocear(filasCuerpo, (valores, i) => {
		if (!Array.isArray(valores)) {
			throw new Error(`Paquete inválido: la fila ${i} no es un array`);
		}
		const fila = {};
		for (let c = 0; c < columnas.length; c++) {
			fila[columnas[c]] = valores[c];
		}
		if (familia === 'people' && (fila.photo === undefined || fila.photo === null)) {
			fila.photo = '';
		}
		if (familia === 'casts' && (fila.extra === undefined || fila.extra === null)) {
			fila.extra = false;
		}
		if (familia === 'fullcasts') {
			if (fila.photo === undefined || fila.photo === null) fila.photo = '';
			if (fila.extra === undefined || fila.extra === null) fila.extra = false;
		}
		if (!FAMILIAS_SIN_BIBLIOTECA.has(familia)) {
			fila.lib = biblioteca || bibliotecaEsperada || '';
		}
		filas[i] = Object.freeze(fila);
	});
	return filas;
}

export async function pedirJsonCine(traer, url) {
	const descarga = traerConLimite(traer, url);
	try {
		let respuesta;
		try {
			respuesta = await descarga.respuesta;
		} catch (error) {
			throw errorConEstado(
				`Sin red al pedir la API de cine (${url}): ${mensajeError(error)}`,
				undefined,
				'red',
			);
		}
		const estado = estadoDe(respuesta);
		if (estado === 404) {
			throw errorConEstado(`No existe en la base de cine (${url})`, 404, 'no-existe');
		}
		if (estado < 200 || estado >= 300) {
			throw errorConEstado(`HTTP ${estado} al pedir la API de cine (${url})`, estado, 'red');
		}
		try {
			return await descarga.limitar(leerCuerpo(respuesta));
		} catch (error) {
			if (error && error.tiempoLimite) {
				throw errorConEstado(
					`Sin red al pedir la API de cine (${url}): ${mensajeError(error)}`,
					undefined,
					'red',
				);
			}
			throw errorConEstado(
				`Respuesta rota de la API de cine (${url}): ${mensajeError(error)}`,
				undefined,
				'red',
			);
		}
	} finally {
		descarga.terminar();
	}
}
