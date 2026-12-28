// Análisis de subtítulos WebVTT.
const ETIQUETA_PERMITIDA = /^<\/?[ibu]>$/i;
const ETIQUETA = /<[^>]*>/g;

function segundosDeTiempo(texto) {
	const partes = String(texto).trim().replace(',', '.').split(':');
	if (partes.length < 2 || partes.length > 3) return NaN;
	const numeros = partes.map(Number);
	if (numeros.some((valor) => !Number.isFinite(valor))) return NaN;
	if (numeros.length === 3) return numeros[0] * 3600 + numeros[1] * 60 + numeros[2];
	return numeros[0] * 60 + numeros[1];
}

function limpiarTexto(lineas) {
	return lineas
		.map((linea) => linea.replace(ETIQUETA, (etiqueta) => (
			ETIQUETA_PERMITIDA.test(etiqueta) ? etiqueta : ''
		)))
		.join('\n')
		.trim();
}

function esBloqueIgnorado(linea) {
	return /^NOTE(?:\s|$)/.test(linea) || /^STYLE(?:\s|$)/.test(linea);
}

export function analizarVtt(texto) {
	const crudo = String(texto ?? '').replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n');
	const lineas = crudo.split('\n');
	const cabecera = (lineas[0] || '').trim();
	if (!/^WEBVTT(?:\s|$)/.test(cabecera)) {
		throw new Error('El archivo de subtítulos no es WebVTT: falta la cabecera WEBVTT');
	}
	const bloques = [];
	let actual = [];
	for (let i = 1; i < lineas.length; i++) {
		const linea = lineas[i];
		if (linea.trim() === '') {
			if (actual.length) {
				bloques.push(actual);
				actual = [];
			}
		} else {
			actual.push(linea);
		}
	}
	if (actual.length) bloques.push(actual);

	const cues = [];
	for (const bloque of bloques) {
		const primera = bloque[0].trim();
		if (esBloqueIgnorado(primera)) continue;
		let indiceTiempo = -1;
		for (let i = 0; i < bloque.length; i++) {
			if (bloque[i].includes('-->')) {
				indiceTiempo = i;
				break;
			}
		}
		if (indiceTiempo === -1) continue;
		const tiempos = bloque[indiceTiempo].split('-->');
		if (tiempos.length < 2) continue;
		const inicio = segundosDeTiempo(tiempos[0]);
		const finTexto = tiempos[1].trim().split(/\s+/)[0];
		const fin = segundosDeTiempo(finTexto);
		if (!Number.isFinite(inicio) || !Number.isFinite(fin)) continue;
		const textoCue = limpiarTexto(bloque.slice(indiceTiempo + 1));
		if (!textoCue) continue;
		cues.push({ inicio, fin, texto: textoCue });
	}
	return cues;
}
