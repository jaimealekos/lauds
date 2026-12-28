// Aviso de web nueva: decide si la página se recarga sola o espera a la siguiente navegación.

const CLAVE_RECARGADA = 'lauds.web-recargada';

// Versión de la web con la que se sirvió esta página (cabecera Server-Timing de la
// app de escritorio), o null si el servidor no la dice.
export function versionDePagina(rendimiento) {
	const [navegacion] = rendimiento.getEntriesByType('navigation');
	const medida = ((navegacion && navegacion.serverTiming) || []).find((entrada) => entrada.name === 'web');
	return (medida && medida.description) || null;
}

/**
 * Devuelve la función que atiende cada versión anunciada por el servidor. Sin versión
 * inicial, la primera anunciada cuenta como la de la página. Con una distinta llama a
 * `marcar` y, si `puedeRecargar()`, a `recargar`: una sola vez por versión en cada
 * pestaña, para que un servidor incoherente no la deje recargándose sin fin.
 */
export function crearVigilanteWeb({ version, sesion, puedeRecargar, marcar, recargar }) {
	let enUso = version;
	return (anunciada) => {
		if (enUso === null) {
			enUso = anunciada;
			return;
		}
		if (anunciada === enUso) return;
		marcar();
		if (!puedeRecargar() || sesion.getItem(CLAVE_RECARGADA) === anunciada) return;
		sesion.setItem(CLAVE_RECARGADA, anunciada);
		recargar();
	};
}
