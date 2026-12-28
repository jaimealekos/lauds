// Lo elegido en cada galería de vídeo (vista, orden y sentido), guardado por biblioteca.
// Es de este dispositivo; una dirección con el orden escrito manda sobre lo guardado.

const PREFIJO = 'lauds.galeria.';

function almacenLocal() {
	try {
		return globalThis.localStorage ?? null;
	} catch {
		return null; // El navegador no deja usar el almacenamiento.
	}
}

export function leerGaleria(id, almacen = almacenLocal()) {
	if (!almacen) return null;
	try {
		const guardada = JSON.parse(almacen.getItem(PREFIJO + id));
		if (!guardada || typeof guardada !== 'object') return null;
		return { vista: guardada.vista, orden: guardada.orden, desc: guardada.desc === true };
	} catch (error) {
		console.warn(`Orden guardado ilegible en la biblioteca ${id}; se usa el de serie:`, error);
		return null;
	}
}

export function guardarGaleria(id, { vista, orden, desc }, almacen = almacenLocal()) {
	if (!almacen) return;
	try {
		almacen.setItem(PREFIJO + id, JSON.stringify({ vista, orden, desc: !!desc }));
	} catch (error) {
		console.warn(`No se pudo guardar el orden de la biblioteca ${id}:`, error);
	}
}
