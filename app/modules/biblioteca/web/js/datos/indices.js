// Órdenes precalculados, índice de hijos y texto normalizado para buscar.
import { normalizar } from './normalizar.js';
import { trocear } from './troceo.js';

const BLOQUE_ORDEN = 2000;
const TROZO_FUSION = 512;

export const ORDEN_TIPOS = ['movie', 'show', 'artist', 'album', 'season', 'episode', 'track', 'video'];

function aTexto(valor) {
	return valor === null || valor === undefined ? '' : String(valor);
}

function compararTexto(a, b) {
	if (a === b) return 0;
	return a < b ? -1 : 1;
}

// Compara un valor que puede ser nulo: los nulos van siempre al final.
function compararConNulos(a, b, direccion) {
	const aNulo = a === null || a === undefined;
	const bNulo = b === null || b === undefined;
	if (aNulo || bNulo) {
		if (aNulo && bNulo) return 0;
		return aNulo ? 1 : -1;
	}
	let resultado;
	if (typeof a === 'number' && typeof b === 'number') {
		resultado = a === b ? 0 : (a < b ? -1 : 1);
	} else {
		const sa = String(a);
		const sb = String(b);
		resultado = sa === sb ? 0 : (sa < sb ? -1 : 1);
	}
	return resultado * direccion;
}

function compararNumeroAscendente(a, b) {
	return compararConNulos(a, b, 1);
}

async function fusionarIndicesPor(a, b, comparar) {
	const total = a.length + b.length;
	const salida = new Array(total);
	let i = 0;
	let j = 0;
	const trozos = new Array(Math.ceil(total / TROZO_FUSION));
	await trocear(trozos, (_, numeroTrozo) => {
		const inicio = numeroTrozo * TROZO_FUSION;
		const fin = Math.min(total, inicio + TROZO_FUSION);
		for (let k = inicio; k < fin; k++) {
			if (i < a.length && (j >= b.length || comparar(a[i], b[j]) <= 0)) {
				salida[k] = a[i++];
			} else {
				salida[k] = b[j++];
			}
		}
	});
	return salida;
}

async function ordenarIndicesPor(indices, comparar) {
	if (indices.length <= 1) return indices.slice();
	const bloques = [];
	for (let i = 0; i < indices.length; i += BLOQUE_ORDEN) {
		bloques.push(indices.slice(i, i + BLOQUE_ORDEN));
	}
	await trocear(bloques, (bloque) => {
		bloque.sort(comparar);
	});
	let actuales = bloques;
	while (actuales.length > 1) {
		const siguientes = [];
		for (let i = 0; i < actuales.length; i += 2) {
			if (i + 1 >= actuales.length) {
				siguientes.push(actuales[i]);
			} else {
				siguientes.push(await fusionarIndicesPor(actuales[i], actuales[i + 1], comparar));
			}
		}
		actuales = siguientes;
	}
	return actuales[0];
}

function crearIndices(n) {
	const indices = new Array(n);
	for (let i = 0; i < n; i++) indices[i] = i;
	return indices;
}

export async function ordenarElementosPor(elementos, comparar) {
	if (!elementos || elementos.length <= 1) return (elementos || []).slice();
	const indices = await ordenarIndicesPor(
		crearIndices(elementos.length),
		(a, b) => comparar(elementos[a], elementos[b]),
	);
	const salida = new Array(elementos.length);
	await trocear(indices, (indice, i) => {
		salida[i] = elementos[indice];
	});
	return salida;
}

async function crearRangoValores(valores, comparar) {
	const n = valores.length;
	if (!n) return { rangos: new Int32Array(0), maximo: -1, rangoNulo: -1 };
	const orden = await ordenarIndicesPor(crearIndices(n), (a, b) => comparar(valores[a], valores[b]));
	const rangos = new Int32Array(n);
	let rango = 0;
	let previo = valores[orden[0]];
	let rangoNulo = previo === null ? 0 : -1;
	rangos[orden[0]] = 0;
	for (let k = 1; k < n; k++) {
		const indice = orden[k];
		const actual = valores[indice];
		if (comparar(previo, actual) !== 0) {
			rango++;
			previo = actual;
		}
		rangos[indice] = rango;
		if (actual === null) rangoNulo = rango;
	}
	return { rangos, maximo: rango, rangoNulo };
}

function crearOrdenIds(n, rangoId) {
	if (!n) return new Int32Array(0);
	if (rangoId.maximo === n - 1) {
		const orden = new Int32Array(n);
		for (let i = 0; i < n; i++) orden[rangoId.rangos[i]] = i;
		return orden;
	}
	const inicial = new Int32Array(n);
	for (let i = 0; i < n; i++) inicial[i] = i;
	return ordenarPorCuenta(inicial, rangoId.rangos, rangoId.maximo, null);
}

function ordenarPorCuenta(orden, rangos, maximo, filas) {
	const cuentas = new Int32Array(maximo + 1);
	for (let i = 0; i < orden.length; i++) {
		cuentas[rangos[orden[i]]]++;
	}
	let suma = 0;
	for (let r = 0; r <= maximo; r++) {
		const cantidad = cuentas[r];
		cuentas[r] = suma;
		suma += cantidad;
	}
	const salida = filas ? new Array(orden.length) : new Int32Array(orden.length);
	for (let i = 0; i < orden.length; i++) {
		const indiceFila = orden[i];
		const posicion = cuentas[rangos[indiceFila]]++;
		salida[posicion] = filas ? filas[indiceFila] : indiceFila;
	}
	return salida;
}

export async function crearClavesOrden(filas) {
	const n = filas.length;
	const valoresOrden = new Array(n);
	const valoresId = new Array(n);
	const valoresAnio = new Array(n);
	const valoresAnadido = new Array(n);
	const valoresTamano = new Array(n);
	await trocear(filas, (fila, i) => {
		valoresOrden[i] = aTexto(fila.sort);
		valoresId[i] = aTexto(fila.id);
		valoresAnio[i] = fila.year === undefined ? null : fila.year;
		valoresAnadido[i] = fila.added === undefined ? null : fila.added;
		valoresTamano[i] = fila.size === undefined ? null : fila.size;
	});
	const rangoOrden = await crearRangoValores(valoresOrden, compararTexto);
	const rangoId = await crearRangoValores(valoresId, compararTexto);
	const rangoAnio = await crearRangoValores(valoresAnio, compararNumeroAscendente);
	const rangoAnadido = await crearRangoValores(valoresAnadido, compararNumeroAscendente);
	const rangoTamano = await crearRangoValores(valoresTamano, compararNumeroAscendente);
	return {
		filas,
		n,
		ordenIds: crearOrdenIds(n, rangoId),
		rangoOrden,
		rangoAnio,
		rangoAnadido,
		rangoTamano,
	};
}

function rangosPrimarios(rango, orden, desc) {
	if (!desc) return rango;
	const n = rango.rangos.length;
	const rangos = new Int32Array(n);
	if (orden === 'titulo') {
		for (let i = 0; i < n; i++) rangos[i] = rango.maximo - rango.rangos[i];
		return { rangos, maximo: rango.maximo };
	}
	const conNulos = rango.rangoNulo >= 0;
	const tope = conNulos ? rango.rangoNulo - 1 : rango.maximo;
	for (let i = 0; i < n; i++) {
		const valor = rango.rangos[i];
		rangos[i] = conNulos && valor === rango.rangoNulo ? rango.rangoNulo : tope - valor;
	}
	return { rangos, maximo: rango.maximo };
}

export function ordenarFilas(claves, orden, desc) {
	if (!claves.n) return [];
	let rangoPrimario;
	let rangoDesempate;
	switch (orden) {
		case 'anio':
			rangoPrimario = claves.rangoAnio;
			rangoDesempate = claves.rangoOrden;
			break;
		case 'anadido':
			rangoPrimario = claves.rangoAnadido;
			rangoDesempate = claves.rangoOrden;
			break;
		case 'tamano':
			rangoPrimario = claves.rangoTamano;
			rangoDesempate = claves.rangoOrden;
			break;
		case 'titulo':
		default:
			rangoPrimario = claves.rangoOrden;
			rangoDesempate = claves.rangoAnio;
			break;
	}
	const porDesempate = ordenarPorCuenta(
		claves.ordenIds,
		rangoDesempate.rangos,
		rangoDesempate.maximo,
		null,
	);
	const primario = rangosPrimarios(rangoPrimario, orden, desc);
	return ordenarPorCuenta(porDesempate, primario.rangos, primario.maximo, claves.filas);
}

function compararHijos(a, b) {
	const porIndice = compararConNulos(a.index, b.index, 1);
	if (porIndice !== 0) return porIndice;
	const porSort = compararTexto(aTexto(a.sort), aTexto(b.sort));
	if (porSort !== 0) return porSort;
	return compararTexto(aTexto(a.id), aTexto(b.id));
}

async function ordenarFilasPorTramos(filas, comparar) {
	const n = filas.length;
	if (!n) return [];
	const orden = await ordenarIndicesPor(
		crearIndices(n),
		(a, b) => comparar(filas[a], filas[b]),
	);
	const salida = new Array(n);
	await trocear(orden, (indiceFila, i) => {
		salida[i] = filas[indiceFila];
	});
	return salida;
}

export async function construirIndiceHijos(filasHijas) {
	const indice = new Map();
	await trocear(filasHijas, (fila) => {
		const padre = fila.parent === null || fila.parent === undefined ? '' : String(fila.parent);
		if (!padre) return;
		let lista = indice.get(padre);
		if (!lista) {
			lista = [];
			indice.set(padre, lista);
		}
		lista.push(fila);
	});
	const pequenas = [];
	const grandes = [];
	for (const [padre, lista] of indice) {
		if (lista.length <= TROZO_FUSION) pequenas.push([padre, lista]);
		else grandes.push([padre, lista]);
	}
	await trocear(pequenas, ([padre, lista]) => {
		lista.sort(compararHijos);
		indice.set(padre, Object.freeze(lista));
	});
	for (const [padre, lista] of grandes) {
		const ordenada = await ordenarFilasPorTramos(lista, compararHijos);
		indice.set(padre, Object.freeze(ordenada));
	}
	return indice;
}

function crearEntradaBusqueda(fila, buscarFila) {
	const tituloNorm = normalizar(fila.title);
	let texto = tituloNorm;
	const padre = fila.parent ? buscarFila(fila.parent) : null;
	if (padre) {
		const abuelo = padre.parent ? buscarFila(padre.parent) : null;
		const partes = [];
		if (abuelo && abuelo.title) partes.push(abuelo.title);
		if (padre.title) partes.push(padre.title);
		if (fila.title) partes.push(fila.title);
		texto = normalizar(partes.join(' '));
	}
	const claveOrden = fila.sort !== null && fila.sort !== undefined && fila.sort !== ''
		? String(fila.sort)
		: tituloNorm;
	return {
		fila,
		texto,
		titulo: tituloNorm,
		claveOrden,
		id: aTexto(fila.id),
		anio: typeof fila.year === 'number' ? fila.year : null,
		indice: typeof fila.index === 'number' ? fila.index : null,
		tipo: fila.kind === null || fila.kind === undefined ? '' : String(fila.kind),
	};
}

async function construirEntradasBusqueda(filas, buscarFila) {
	const entradas = new Array(filas.length);
	await trocear(filas, (fila, i) => {
		entradas[i] = crearEntradaBusqueda(fila, buscarFila);
	});
	return entradas;
}

export function compararEntradas(a, b) {
	const porOrden = compararTexto(a.claveOrden, b.claveOrden);
	if (porOrden !== 0) return porOrden;
	return compararTexto(a.id, b.id);
}

async function ordenarIndicesEntradas(entradas, indices) {
	return ordenarIndicesPor(indices, (a, b) => compararEntradas(entradas[a], entradas[b]));
}

export function crearIndiceBusquedaVacio() {
	return {
		entradas: [],
		texto: '',
		inicios: new Int32Array(0),
		porTipo: new Map(),
		porAnio: new Map(),
		porIndice: new Map(),
		marca: new Int32Array(0),
		coincide: new Int32Array(0),
		generacion: 0,
	};
}

export async function agregarFilasBusqueda(indice, filas, buscarFila) {
	if (!filas || !filas.length) return indice;
	const base = indice.entradas.length;
	const nuevasEntradas = await construirEntradasBusqueda(filas, buscarFila);
	const total = base + nuevasEntradas.length;
	const entradas = indice.entradas.length
		? indice.entradas.concat(nuevasEntradas)
		: nuevasEntradas;

	const iniciosNuevos = new Int32Array(nuevasEntradas.length);
	const partes = new Array(nuevasEntradas.length);
	let desplazamiento = indice.texto.length ? indice.texto.length + 1 : 0;
	await trocear(nuevasEntradas, (entrada, j) => {
		iniciosNuevos[j] = desplazamiento;
		partes[j] = entrada.texto;
		desplazamiento += entrada.texto.length + 1;
	});
	const texto = indice.texto
		? `${indice.texto}\n${partes.join('\n')}`
		: partes.join('\n');
	const inicios = new Int32Array(total);
	if (base) inicios.set(indice.inicios, 0);
	inicios.set(iniciosNuevos, base);

	const nuevosPorTipo = new Map();
	const nuevosPorAnio = new Map();
	const nuevosPorIndice = new Map();
	await trocear(nuevasEntradas, (entrada, j) => {
		const indiceFila = base + j;
		let lista = nuevosPorTipo.get(entrada.tipo);
		if (!lista) {
			lista = [];
			nuevosPorTipo.set(entrada.tipo, lista);
		}
		lista.push(indiceFila);
		if (entrada.anio !== null) {
			let anios = nuevosPorAnio.get(entrada.anio);
			if (!anios) {
				anios = [];
				nuevosPorAnio.set(entrada.anio, anios);
			}
			anios.push(indiceFila);
		}
		if (entrada.indice !== null) {
			let indices = nuevosPorIndice.get(entrada.indice);
			if (!indices) {
				indices = [];
				nuevosPorIndice.set(entrada.indice, indices);
			}
			indices.push(indiceFila);
		}
	});

	const porTipo = new Map(indice.porTipo);
	for (const [tipo, indicesNuevos] of nuevosPorTipo) {
		const ordenadosNuevos = await ordenarIndicesEntradas(entradas, indicesNuevos);
		const listaVieja = indice.porTipo.get(tipo);
		if (listaVieja && listaVieja.length) {
			porTipo.set(
				tipo,
				await fusionarIndicesPor(listaVieja, ordenadosNuevos, (a, b) => {
					return compararEntradas(entradas[a], entradas[b]);
				}),
			);
		} else {
			porTipo.set(tipo, ordenadosNuevos);
		}
	}

	const porAnio = new Map(indice.porAnio);
	for (const [anio, indicesNuevos] of nuevosPorAnio) {
		const viejos = porAnio.get(anio);
		porAnio.set(anio, viejos ? viejos.concat(indicesNuevos) : indicesNuevos);
	}
	const porIndice = new Map(indice.porIndice);
	for (const [indiceValor, indicesNuevos] of nuevosPorIndice) {
		const viejos = porIndice.get(indiceValor);
		porIndice.set(indiceValor, viejos ? viejos.concat(indicesNuevos) : indicesNuevos);
	}

	return {
		entradas,
		texto,
		inicios,
		porTipo,
		porAnio,
		porIndice,
		marca: new Int32Array(total),
		coincide: new Int32Array(total),
		generacion: 0,
	};
}
