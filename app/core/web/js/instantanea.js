// Instantánea de la última biblioteca pintada arriba del todo.
// El guion en línea de index.html la muestra al abrir, antes de que carguen los módulos;
// app.js la quita en cuanto pinta la pantalla de verdad, que es la misma.

export const CLAVE_INSTANTANEA = 'bibliotecario.instantanea';
// Por encima de esto no se guarda: leerla y pintarla dejaría de ser instantáneo.
export const TAMANO_MAXIMO_INSTANTANEA = 400_000;

// Los id se renombran a data-iid para que la copia no choque con el #app real.
export function quitarIds(html) {
	return String(html).replace(/(\s)id="/g, '$1data-iid="');
}

export function guardarInstantanea({ appEl, vistaEl, ruta, tamano, almacenamiento }) {
	if (!appEl || !vistaEl || vistaEl.scrollTop !== 0) return false;
	const html = quitarIds(appEl.innerHTML);
	if (html.length > TAMANO_MAXIMO_INSTANTANEA) {
		console.warn(`Instantánea de ${html.length} caracteres: no se guarda (máximo ${TAMANO_MAXIMO_INSTANTANEA})`);
		return false;
	}
	try {
		almacenamiento.setItem(CLAVE_INSTANTANEA, JSON.stringify({ ruta, tamano, html }));
		return true;
	} catch (error) {
		console.warn('No se pudo guardar la instantánea:', error && error.message ? error.message : error);
		return false;
	}
}

export function quitarInstantanea(documento) {
	const copia = documento.getElementById('instantanea');
	if (copia) copia.remove();
}
