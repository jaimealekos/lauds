// Dónde empieza cada modo del programa: cada uno en su Inicio; sin él, en una de sus bibliotecas.
import { codificarId } from './rutas.js';

export const RUTA_LAUDS = '/lauds/';
export const RUTA_VIDEO = '/video';
export const RUTA_ESTADISTICAS_VIDEO = '/estadisticas';
export const RUTA_ESTADISTICAS_MUSICA = '/lauds/laudstats';
export const RUTA_SALUD_MUSICA = '/lauds/revisar';

// Páginas con una versión por modo.
const PAREJAS = [
	{ video: '/salud', musica: RUTA_SALUD_MUSICA },
	{ video: '/ajustes', musica: '/lauds/config' },
	{ video: RUTA_ESTADISTICAS_VIDEO, musica: RUTA_ESTADISTICAS_MUSICA },
];
// Páginas que valen para los dos modos si no hay una propia del otro.
const COMUNES = ['/salud', '/ajustes', '/descargas', '/compresion'];

const TIPOS_MUSICA = ['artist', 'album', 'track', 'music'];

export function esTipoMusica(tipo) {
	return TIPOS_MUSICA.includes(tipo);
}

function pertenece(pathname, ruta) {
	return pathname === ruta || pathname.startsWith(`${ruta}/`);
}

// Página equivalente a la actual en el otro modo (la misma si es común), o null si no la hay.
export function paginaEnModo(pathname, modo, existe = () => true) {
	const pareja = PAREJAS.find(({ video, musica }) => pertenece(pathname, video) || pertenece(pathname, musica));
	if (pareja) {
		const destino = modo === 'musica' ? pareja.musica : pareja.video;
		if (pertenece(pathname, destino)) return pathname;
		if (existe(destino)) return destino;
	}
	return COMUNES.some((ruta) => pertenece(pathname, ruta)) ? pathname : null;
}

// Devuelve la ruta de entrada del modo, o null si no hay nada que enseñar.
export function destinoDeModo(modo, { bibliotecas = [], ultima = '', hayLauds = false, hayInicioVideo = false } = {}) {
	const enMusica = modo === 'musica';
	if (enMusica && hayLauds) return RUTA_LAUDS;
	if (!enMusica && hayInicioVideo) return RUTA_VIDEO;
	const propias = bibliotecas.filter((biblioteca) => esTipoMusica(biblioteca.tipo) === enMusica);
	const elegida = propias.find((biblioteca) => biblioteca.id === ultima) || propias[0] || bibliotecas[0];
	return elegida ? `/biblioteca/${codificarId(elegida.id)}` : null;
}
