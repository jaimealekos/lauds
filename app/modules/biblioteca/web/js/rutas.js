// Rutas del catálogo: biblioteca, elementos, búsqueda y salud.
import { leerGaleria } from '/js/galerias.js';
import { codificarId, decodificarId } from '/js/rutas.js';

const ORDENES = new Set(['titulo', 'anio', 'anadido', 'tamano']);

function consulta(params) {
	if (params instanceof URLSearchParams) return params;
	return new URLSearchParams(params || '');
}

// Lo que diga la dirección manda; lo que calle sale de lo último elegido en esa biblioteca.
function opcionesDeGaleria(id, query) {
	const guardada = leerGaleria(id) || {};
	const deRuta = query.has('orden');
	const orden = deRuta ? query.get('orden') : guardada.orden;
	const vista = query.has('vista') ? query.get('vista') : guardada.vista;
	return {
		vista: vista === 'lista' ? 'lista' : 'rejilla',
		orden: ORDENES.has(orden) ? orden : 'titulo',
		desc: deRuta || query.has('desc') ? query.get('desc') === '1' : guardada.desc === true,
	};
}

export function analizarRuta(pathname, params = '') {
	const ruta = String(pathname || '/');
	const query = consulta(params);
	if (ruta === '/buscar') return { nombre: 'buscar', q: query.get('q') || '' };
	if (ruta === '/salud' || ruta === '/salud/') return { nombre: 'salud' };
	if (ruta === '/salud/borrados' || ruta === '/salud/borrados/') return { nombre: 'borrados' };
	let coincidencia = ruta.match(/^\/salud\/duplicado\/([^/]+)\/?$/);
	if (coincidencia) return { nombre: 'duplicado', grupo: decodificarId(coincidencia[1]) };
	coincidencia = ruta.match(/^\/salud\/([^/]+)\/?$/);
	if (coincidencia) {
		return {
			nombre: 'salud',
			check: decodificarId(coincidencia[1]),
			motivo: query.get('motivo') || '',
			biblioteca: query.get('biblioteca') || '',
			foco: query.get('foco') || '',
		};
	}
	coincidencia = ruta.match(/^\/biblioteca\/([^/]+)\/?$/);
	if (coincidencia) {
		const id = decodificarId(coincidencia[1]);
		return { nombre: 'biblioteca', id, ...opcionesDeGaleria(id, query) };
	}
	coincidencia = ruta.match(/^\/elemento\/([^/]+)\/?$/);
	if (coincidencia) return { nombre: 'elemento', id: decodificarId(coincidencia[1]) };
	return null;
}

export function rutaBiblioteca(id, opciones = {}) {
	const base = `/biblioteca/${codificarId(id)}`;
	const tieneOpciones = opciones.vista !== undefined
		|| opciones.orden !== undefined
		|| opciones.desc !== undefined;
	if (!tieneOpciones) return base;
	const params = new URLSearchParams();
	params.set('vista', opciones.vista === 'lista' ? 'lista' : 'rejilla');
	params.set('orden', ORDENES.has(opciones.orden) ? opciones.orden : 'titulo');
	params.set('desc', opciones.desc ? '1' : '0');
	return `${base}?${params.toString()}`;
}

export function rutaElemento(id) {
	return `/elemento/${codificarId(id)}`;
}

export function rutaBuscar(texto) {
	if (!texto) return '/buscar';
	return `/buscar?q=${encodeURIComponent(texto)}`;
}

export function rutaSalud(check, opciones = {}) {
	const base = check ? `/salud/${codificarId(check)}` : '/salud';
	const params = new URLSearchParams();
	if (opciones.motivo) params.set('motivo', opciones.motivo);
	if (opciones.biblioteca) params.set('biblioteca', opciones.biblioteca);
	if (opciones.foco) params.set('foco', opciones.foco);
	const query = params.toString();
	return query ? `${base}?${query}` : base;
}

export function rutaDuplicado(grupo) {
	return `/salud/duplicado/${codificarId(grupo)}`;
}

export function rutaBorrados() {
	return '/salud/borrados';
}
