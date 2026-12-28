// Apariencia de la interfaz: Sistema, Día o Noche. La elección se guarda en el navegador y el
// modo resultante va en data-mode de <html>. El guion de cabecera de index.html hace lo mismo
// antes de pintar, para que no se vea un destello del otro modo: si cambia algo aquí, cambia allí.

export const CLAVE_APARIENCIA = 'lauds.apariencia';
export const APARIENCIAS = ['sistema', 'dia', 'noche'];
export const EVENTO_APARIENCIA = 'lauds:apariencia';
export const FONDOS = { day: '#f2f0e9', night: '#0a0c12' };

const CONSULTA_DIA = '(prefers-color-scheme: light)';

export function leerApariencia(ventana = globalThis) {
	const guardada = ventana.localStorage.getItem(CLAVE_APARIENCIA);
	return APARIENCIAS.includes(guardada) ? guardada : 'sistema';
}

export function modoDe(apariencia, ventana = globalThis) {
	if (apariencia === 'dia') return 'day';
	if (apariencia === 'noche') return 'night';
	return ventana.matchMedia(CONSULTA_DIA).matches ? 'day' : 'night';
}

function avisar(modo, ventana) {
	ventana.dispatchEvent(new ventana.CustomEvent(EVENTO_APARIENCIA, { detail: { modo } }));
}

// Aplica la apariencia guardada y avisa si el modo cambia: quien pinta en un lienzo se repinta.
export function aplicarApariencia(ventana = globalThis) {
	const documento = ventana.document;
	const modo = modoDe(leerApariencia(ventana), ventana);
	if (documento.documentElement.dataset.mode === modo) return modo;
	documento.documentElement.dataset.mode = modo;
	const color = documento.querySelector('meta[name="theme-color"]');
	if (color) color.setAttribute('content', FONDOS[modo]);
	avisar(modo, ventana);
	return modo;
}

export function elegirApariencia(apariencia, ventana = globalThis) {
	if (!APARIENCIAS.includes(apariencia)) throw new Error(`Apariencia desconocida: «${apariencia}»; usa ${APARIENCIAS.join(', ')}`);
	const previo = ventana.document.documentElement.dataset.mode;
	ventana.localStorage.setItem(CLAVE_APARIENCIA, apariencia);
	const modo = aplicarApariencia(ventana);
	// La app de escritorio guarda la elección aunque el modo siga igual (de Sistema a Día, ya de día).
	if (modo === previo) avisar(modo, ventana);
	return modo;
}

// Sigue al sistema y a los cambios hechos en otra pestaña.
export function vigilarApariencia(ventana = globalThis) {
	ventana.matchMedia(CONSULTA_DIA).addEventListener('change', () => aplicarApariencia(ventana));
	ventana.addEventListener('storage', (evento) => {
		if (evento.key === CLAVE_APARIENCIA || evento.key === null) aplicarApariencia(ventana);
	});
	aplicarApariencia(ventana);
}
