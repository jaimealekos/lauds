// Normalización de texto y FNV-1a de 32 bits, igual que en Go.
const DIACRITICOS = /[\u0300-\u036f]/g;

export function normalizar(texto) {
	if (texto === null || texto === undefined) return '';
	return String(texto)
		.normalize('NFD')
		.replace(DIACRITICOS, '')
		.toLowerCase()
		.replace(/\s+/g, ' ')
		.trim();
}

const codificador = new TextEncoder();

export function fnv32a(texto) {
	const bytes = codificador.encode(texto === null || texto === undefined ? '' : String(texto));
	let hash = 2166136261;
	for (let i = 0; i < bytes.length; i++) {
		hash ^= bytes[i];
		hash = Math.imul(hash, 16777619) >>> 0;
	}
	return hash >>> 0;
}
