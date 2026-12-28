// Búsqueda en memoria sobre los índices de las bibliotecas cargadas.
import { normalizar } from './normalizar.js';
import { ORDEN_TIPOS, compararEntradas } from './indices.js';

const SALTOS_CERCANOS = 4;
const LIMITE_GENERACION = 2147483640;

function esNumeroEntero(texto) {
	return /^-?\d+$/.test(texto);
}

function compararTexto(a, b) {
	if (a === b) return 0;
	return a < b ? -1 : 1;
}

// Devuelve el índice de fila que contiene la posición del texto concatenado.
function filaDePosicion(inicios, longitudTexto, pos, ultima) {
	const n = inicios.length;
	if (n === 1) return 0;
	if (ultima >= 0) {
		for (let salto = 0; salto <= SALTOS_CERCANOS; salto++) {
			const fila = ultima + salto;
			if (fila >= n) break;
			const inicio = inicios[fila];
			const fin = fila + 1 < n ? inicios[fila + 1] : longitudTexto;
			if (pos >= inicio && pos < fin) return fila;
		}
	}
	let bajo = ultima >= 0 ? ultima + SALTOS_CERCANOS + 1 : 0;
	if (bajo > n - 1) bajo = n - 1;
	let alto = n - 1;
	while (bajo < alto) {
		const medio = (bajo + alto + 1) >> 1;
		if (inicios[medio] <= pos) bajo = medio;
		else alto = medio - 1;
	}
	return bajo;
}

function coincideOtrasPalabras(entrada, palabras) {
	for (let i = 0; i < palabras.length; i++) {
		const palabra = palabras[i];
		if (entrada.texto.indexOf(palabra.texto) !== -1) continue;
		if (palabra.numero !== null) {
			if (entrada.anio !== null && entrada.anio === palabra.numero) continue;
			if (entrada.indice !== null && entrada.indice === palabra.numero) continue;
		}
		return false;
	}
	return true;
}

function prepararPalabras(consulta) {
	const partes = consulta.split(' ');
	const palabras = [];
	for (let i = 0; i < partes.length; i++) {
		const texto = partes[i];
		if (!texto) continue;
		palabras.push({
			texto,
			numero: esNumeroEntero(texto) ? Number(texto) : null,
		});
	}
	return palabras;
}

function buscarEnBiblioteca(indice, guia, otras) {
	if (!indice.entradas.length) return { generacion: 0, total: 0 };
	if (indice.generacion >= LIMITE_GENERACION) {
		indice.marca.fill(0);
		indice.coincide.fill(0);
		indice.generacion = 0;
	}
	const generacion = ++indice.generacion;
	const entradas = indice.entradas;
	const marca = indice.marca;
	const coincide = indice.coincide;
	let total = 0;

	let procesarFila;
	if (otras.length === 0) {
		procesarFila = (indiceFila) => {
			if (marca[indiceFila] === generacion) return;
			marca[indiceFila] = generacion;
			coincide[indiceFila] = generacion;
			total++;
		};
	} else {
		procesarFila = (indiceFila) => {
			if (marca[indiceFila] === generacion) return;
			marca[indiceFila] = generacion;
			if (!coincideOtrasPalabras(entradas[indiceFila], otras)) return;
			coincide[indiceFila] = generacion;
			total++;
		};
	}

	const texto = indice.texto;
	const inicios = indice.inicios;
	let posicion = texto.indexOf(guia.texto);
	let ultimaFila = -1;
	let siguienteInicio = texto.length;
	while (posicion !== -1) {
		const fila = filaDePosicion(inicios, texto.length, posicion, ultimaFila);
		ultimaFila = fila;
		procesarFila(fila);
		siguienteInicio = fila + 1 < inicios.length ? inicios[fila + 1] : texto.length;
		posicion = siguienteInicio < texto.length
			? texto.indexOf(guia.texto, siguienteInicio)
			: -1;
	}

	if (guia.numero !== null) {
		const porAnio = indice.porAnio.get(guia.numero);
		if (porAnio) {
			for (let i = 0; i < porAnio.length; i++) procesarFila(porAnio[i]);
		}
		const porIndice = indice.porIndice.get(guia.numero);
		if (porIndice) {
			for (let i = 0; i < porIndice.length; i++) procesarFila(porIndice[i]);
		}
	}
	return { generacion, total };
}

function recolectarDeLista(lista, indice, generacion, tipo, consulta, maximo, prefijo, resto, estado) {
	for (let k = 0; k < lista.length; k++) {
		const indiceFila = lista[k];
		if (indice.coincide[indiceFila] !== generacion) continue;
		const entrada = indice.entradas[indiceFila];
		if (entrada.titulo.startsWith(consulta)) {
			if (prefijo.length < maximo) prefijo.push({ tipo, fila: entrada.fila });
			if (prefijo.length >= maximo) {
				estado.llenoPrefijo = true;
				return;
			}
		} else if (resto.length < maximo) {
			resto.push({ tipo, fila: entrada.fila });
		}
	}
}

function recolectarDeVarias(listas, tipo, consulta, maximo, prefijo, resto, estado) {
	while (!estado.llenoPrefijo) {
		let menor = -1;
		for (let l = 0; l < listas.length; l++) {
			const candidata = listas[l];
			if (candidata.pos >= candidata.lista.length) continue;
			if (menor === -1) {
				menor = l;
				continue;
			}
			const otra = listas[menor];
			const entradaA = candidata.indice.entradas[candidata.lista[candidata.pos]];
			const entradaB = otra.indice.entradas[otra.lista[otra.pos]];
			if (compararEntradas(entradaA, entradaB) < 0) menor = l;
		}
		if (menor === -1) return;
		const candidata = listas[menor];
		const indiceFila = candidata.lista[candidata.pos++];
		if (candidata.indice.coincide[indiceFila] !== candidata.generacion) continue;
		const entrada = candidata.indice.entradas[indiceFila];
		if (entrada.titulo.startsWith(consulta)) {
			if (prefijo.length < maximo) prefijo.push({ tipo, fila: entrada.fila });
			if (prefijo.length >= maximo) {
				estado.llenoPrefijo = true;
				return;
			}
		} else if (resto.length < maximo) {
			resto.push({ tipo, fila: entrada.fila });
		}
	}
}

export function buscarEnBibliotecas(indices, texto, limite = 200) {
	const consulta = normalizar(texto);
	if (!consulta) return { total: 0, grupos: [] };
	const palabras = prepararPalabras(consulta);
	if (!palabras.length) return { total: 0, grupos: [] };
	let posGuia = 0;
	for (let i = 1; i < palabras.length; i++) {
		if (palabras[i].texto.length > palabras[posGuia].texto.length) posGuia = i;
	}
	const guia = palabras[posGuia];
	const otras = palabras.filter((_, i) => i !== posGuia);
	const maximo = Number.isFinite(limite) ? Math.max(0, Math.trunc(limite)) : 200;

	let total = 0;
	const generaciones = new Array(indices.length);
	for (let li = 0; li < indices.length; li++) {
		const indice = indices[li];
		if (!indice) {
			generaciones[li] = 0;
			continue;
		}
		const resultado = buscarEnBiblioteca(indice, guia, otras);
		generaciones[li] = resultado.generacion;
		total += resultado.total;
	}
	if (maximo === 0) return { total, grupos: [] };

	const extras = new Set();
	for (let li = 0; li < indices.length; li++) {
		const indice = indices[li];
		if (!indice) continue;
		for (const tipo of indice.porTipo.keys()) {
			if (!ORDEN_TIPOS.includes(tipo)) extras.add(tipo);
		}
	}
	const ordenTipos = ORDEN_TIPOS.concat([...extras].sort(compararTexto));

	const prefijo = [];
	const resto = [];
	const estado = { llenoPrefijo: false };
	for (const tipo of ordenTipos) {
		if (estado.llenoPrefijo) break;
		const listas = [];
		for (let li = 0; li < indices.length; li++) {
			const indice = indices[li];
			if (!indice) continue;
			const lista = indice.porTipo.get(tipo);
			if (lista && lista.length) {
				listas.push({ indice, lista, generacion: generaciones[li], pos: 0 });
			}
		}
		if (!listas.length) continue;
		if (listas.length === 1) {
			const { indice, lista, generacion } = listas[0];
			recolectarDeLista(lista, indice, generacion, tipo, consulta, maximo, prefijo, resto, estado);
		} else {
			recolectarDeVarias(listas, tipo, consulta, maximo, prefijo, resto, estado);
		}
	}

	const ordenadas = prefijo.concat(resto);
	if (ordenadas.length > maximo) ordenadas.length = maximo;
	const porTipo = new Map();
	for (let i = 0; i < ordenadas.length; i++) {
		const entrada = ordenadas[i];
		let filas = porTipo.get(entrada.tipo);
		if (!filas) {
			filas = [];
			porTipo.set(entrada.tipo, filas);
		}
		filas.push(entrada.fila);
	}
	const grupos = [];
	for (const tipo of ordenTipos) {
		const filas = porTipo.get(tipo);
		if (!filas) continue;
		grupos.push({ tipo, filas: Object.freeze(filas) });
		porTipo.delete(tipo);
	}
	return { total, grupos };
}
