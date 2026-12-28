// Rutas de scriptorium: la vista de compresión.
export function analizarRuta(pathname) {
	const ruta = String(pathname || '/');
	if (ruta === '/compresion' || ruta === '/compresion/') return { nombre: 'compresion' };
	return null;
}
