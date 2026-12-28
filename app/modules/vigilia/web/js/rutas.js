// Rutas de vigilia: inicio de vídeo, estadísticas, persona, título de cine y reproductor.
import { RUTA_ESTADISTICAS_VIDEO } from '/js/modos.js';
import { codificarId, decodificarId } from '/js/rutas.js';
import { SECCIONES } from './estadisticas/secciones.js';

const [SECCION_INICIAL] = SECCIONES;

function consulta(params) {
	if (params instanceof URLSearchParams) return params;
	return new URLSearchParams(params || '');
}

export function analizarRuta(pathname, params = '') {
	const ruta = String(pathname || '/');
	const query = consulta(params);
	if (/^\/video\/?$/.test(ruta)) return { nombre: 'inicio-video' };
	let coincidencia = ruta.match(/^\/estadisticas(?:\/([^/]+))?\/?$/);
	if (coincidencia) {
		const seccion = coincidencia[1];
		return { nombre: 'estadisticas-video', seccion: SECCIONES.includes(seccion) ? seccion : SECCION_INICIAL };
	}
	coincidencia = ruta.match(/^\/persona\/([^/]+)\/?$/);
	if (coincidencia) {
		const ver = query.get('ver');
		return {
			nombre: 'persona',
			id: decodificarId(coincidencia[1]),
			ver: ver === 'mios' || ver === 'faltan' ? ver : 'todo',
			tipo: query.get('tipo') === 'todo' ? 'todo' : 'cine',
		};
	}
	coincidencia = ruta.match(/^\/titulo\/([^/]+)\/?$/);
	if (coincidencia) return { nombre: 'titulo', id: decodificarId(coincidencia[1]) };
	coincidencia = ruta.match(/^\/ver\/([^/]+)\/?$/);
	if (coincidencia) {
		return {
			nombre: 'ver',
			id: decodificarId(coincidencia[1]),
			version: query.get('v') || '',
		};
	}
	return null;
}

export function rutaEstadisticas(seccion = SECCION_INICIAL) {
	return seccion === SECCION_INICIAL ? RUTA_ESTADISTICAS_VIDEO : `${RUTA_ESTADISTICAS_VIDEO}/${seccion}`;
}

export function rutaVer(id, { version = '' } = {}) {
	const base = `/ver/${codificarId(id)}`;
	return version ? `${base}?v=${codificarId(version)}` : base;
}

export function rutaPersona(id, opciones = {}) {
	const base = `/persona/${codificarId(id)}`;
	const conVer = opciones.ver !== undefined;
	const conTipo = opciones.tipo !== undefined;
	if (!conVer && !conTipo) return base;
	const params = new URLSearchParams();
	const ver = opciones.ver === 'mios' || opciones.ver === 'faltan' ? opciones.ver : 'todo';
	const tipo = opciones.tipo === 'todo' ? 'todo' : 'cine';
	params.set('ver', ver);
	params.set('tipo', tipo);
	return `${base}?${params.toString()}`;
}

export function rutaTitulo(tt) {
	return `/titulo/${codificarId(tt)}`;
}
