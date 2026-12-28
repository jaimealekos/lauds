// Medida de bloqueos del hilo principal para las pruebas de rendimiento.
//
// Las pausas del recolector de memoria de V8 crecen con la carga de la
// máquina (medido el 19-12 en servidor: 2 de 30 medidas pasan de 30 ms con
// load ~5, casi todas con load 11-13). Por eso cada prueba se repite hasta
// INTENTOS veces y solo falla si se pasa del límite en todas: un empeoramiento
// real del código falla siempre; el ruido de la máquina, no.
import { monitorEventLoopDelay } from 'node:perf_hooks';

export const LIMITE_MS = 30;
export const INTENTOS = 3;

export class ErrorBloqueo extends Error {}

export function esperar(milisegundos) {
	return new Promise((resolve) => setTimeout(resolve, milisegundos));
}

// Tarea síncrona más larga (ms) mientras corre la operación.
export async function medirConHistograma(operacion) {
	const histograma = monitorEventLoopDelay({ resolution: 1 });
	histograma.enable();
	await esperar(10);
	await operacion();
	await esperar(10);
	histograma.disable();
	return histograma.max / 1e6;
}

export function afirmarLimite(medido, que) {
	if (medido > LIMITE_MS) {
		throw new ErrorBloqueo(`${que}: ${medido.toFixed(1)} ms (límite ${LIMITE_MS} ms)`);
	}
}

// Envuelve el cuerpo de una prueba: lo repite solo si falla por ErrorBloqueo.
export function conReintentos(cuerpo, intentos = INTENTOS) {
	return async () => {
		const medidas = [];
		for (let intento = 1; ; intento++) {
			try {
				return await cuerpo();
			} catch (error) {
				if (!(error instanceof ErrorBloqueo)) throw error;
				medidas.push(error.message);
				if (intento >= intentos) {
					throw new ErrorBloqueo(`${intentos} intentos por encima del límite: ${medidas.join('; ')}`);
				}
			}
		}
	};
}
