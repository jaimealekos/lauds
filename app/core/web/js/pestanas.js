// Pestañas de Salud y Ajustes: cada pestaña es una ruta y las pinta el armazón.

const GRUPOS = {
	salud: [
		{ clave: 'core.pestanas.video', ruta: '/salud' },
		{ clave: 'core.pestanas.sonido', ruta: '/lauds/revisar' },
	],
	ajustes: [
		{ clave: 'core.pestanas.general', ruta: '/ajustes' },
		{ clave: 'core.pestanas.sonido', ruta: '/lauds/config' },
	],
};

function pertenece(pathname, ruta) {
	return pathname === ruta || pathname.startsWith(`${ruta}/`);
}

// Devuelve el grupo al que pertenece la ruta y sus pestañas existentes, o null.
export function pestanasDeRuta(pathname, resuelve) {
	const ruta = String(pathname || '');
	const existe = typeof resuelve === 'function' ? resuelve : () => true;
	for (const [grupo, pestanas] of Object.entries(GRUPOS)) {
		const activa = pestanas.find((pestana) => pertenece(ruta, pestana.ruta));
		if (!activa) continue;
		const existentes = pestanas.filter((pestana) => !!existe(pestana.ruta));
		if (existentes.length < 2) return null;
		return {
			grupo,
			pestanas: pestanas.map((pestana) => ({
				clave: pestana.clave,
				ruta: pestana.ruta,
				activa: pestana === activa,
			})),
		};
	}
	return null;
}
