// Carga y validación de los módulos web que anuncia el núcleo.

export const MODULOS_CON_WEB_CONOCIDOS = ['biblioteca', 'vigilia', 'scriptorium', 'vespers', 'lauds'];

function esObjeto(valor) {
	return !!valor && typeof valor === 'object' && !Array.isArray(valor);
}

export function normalizarModulos(respuesta) {
	const lista = respuesta && Array.isArray(respuesta.modules) ? respuesta.modules : [];
	return lista.map((entrada) => {
		const info = esObjeto(entrada && entrada.info) ? entrada.info : (entrada || {});
		const status = entrada && (entrada.status || entrada.Status) ? (entrada.status || entrada.Status) : null;
		const id = info.ID || info.id || (status && status.module) || '';
		const nombre = info.Name || info.name || id;
		const web = Boolean(
			info.HasWeb ?? info.hasWeb ?? info.web
			?? (entrada && (entrada.HasWeb ?? entrada.hasWeb ?? entrada.web)),
		);
		return {
			id,
			nombre,
			hasWeb: web || MODULOS_CON_WEB_CONOCIDOS.includes(id),
			status,
		};
	}).filter((entrada) => entrada.id);
}

export function seleccionarModulosWeb(lista) {
	// Sin lista del núcleo (petición fallida o vacía) se cargan los módulos conocidos,
	// como hacía la web antes de partirse: la biblioteca debe abrirse igualmente.
	if (!Array.isArray(lista) || lista.length === 0) {
		return MODULOS_CON_WEB_CONOCIDOS.map((id) => ({ id, nombre: id, hasWeb: true, status: null }));
	}
	return lista.filter((entrada) => entrada
		&& (entrada.hasWeb || MODULOS_CON_WEB_CONOCIDOS.includes(entrada.id)));
}

export function validarModulo(definicion, idEsperado) {
	if (!esObjeto(definicion)) {
		throw new Error('el módulo no exporta por defecto un objeto');
	}
	if (typeof definicion.id !== 'string' || !definicion.id) {
		throw new Error('falta el campo id del módulo');
	}
	if (idEsperado && definicion.id !== idEsperado) {
		throw new Error(`el id declarado "${definicion.id}" no coincide con "${idEsperado}"`);
	}
	if (definicion.arrancar !== undefined && typeof definicion.arrancar !== 'function') {
		throw new Error('arrancar debe ser una función');
	}
	if (definicion.persistente !== undefined && typeof definicion.persistente !== 'function') {
		throw new Error('persistente debe ser una función');
	}
	if (definicion.retenerRecarga !== undefined && typeof definicion.retenerRecarga !== 'function') {
		throw new Error('retenerRecarga debe ser una función');
	}
	if (definicion.cargado !== undefined && typeof definicion.cargado !== 'function') {
		throw new Error('cargado debe ser una función');
	}
	if (definicion.acerca !== undefined && typeof definicion.acerca !== 'function') {
		throw new Error('acerca debe ser una función');
	}
	if (definicion.rutas !== undefined && !Array.isArray(definicion.rutas)) {
		throw new Error('rutas debe ser una lista');
	}
	for (let i = 0; i < (definicion.rutas || []).length; i++) {
		const ruta = definicion.rutas[i];
		if (!esObjeto(ruta)) throw new Error(`la ruta ${i} no es un objeto`);
		if (typeof ruta.nombre !== 'string' || !ruta.nombre) {
			throw new Error(`la ruta ${i} no tiene nombre`);
		}
		for (const campo of ['analizar', 'montar', 'titulo']) {
			if (typeof ruta[campo] !== 'function') {
				throw new Error(`la ruta "${ruta.nombre}" no tiene ${campo}`);
			}
		}
		if (ruta.clase !== undefined
			&& (typeof ruta.clase !== 'string' || !ruta.clase || /\s/.test(ruta.clase))) {
			throw new Error(`la ruta "${ruta.nombre}" tiene clase no válida`);
		}
		if (ruta.buscador !== undefined
			&& (!esObjeto(ruta.buscador) || typeof ruta.buscador.placeholder !== 'string'
				|| !ruta.buscador.placeholder)) {
			throw new Error(`la ruta "${ruta.nombre}" tiene buscador no válido`);
		}
	}
	if (definicion.menu !== undefined && !Array.isArray(definicion.menu)) {
		throw new Error('menu debe ser una lista');
	}
	for (let i = 0; i < (definicion.menu || []).length; i++) {
		const entrada = definicion.menu[i];
		if (!esObjeto(entrada) || typeof entrada.clave !== 'string' || typeof entrada.ruta !== 'string') {
			throw new Error(`la entrada de menú ${i} necesita clave y ruta`);
		}
	}
	if (definicion.aportaciones !== undefined && !esObjeto(definicion.aportaciones)) {
		throw new Error('aportaciones debe ser un objeto');
	}
	for (const [nombre, aportacion] of Object.entries(definicion.aportaciones || {})) {
		if (typeof aportacion !== 'function') {
			throw new Error(`la aportación "${nombre}" no es una función`);
		}
	}
	return definicion;
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

export async function cargarModulos(opciones = {}) {
	const lista = opciones.lista || [];
	const importar = opciones.importar || ((url) => import(url));
	const ctx = opciones.ctx || {};
	const cargarTextos = typeof opciones.cargarTextos === 'function' ? opciones.cargarTextos : null;
	const modulos = [];
	const rutas = [];
	const menus = [];
	const aportaciones = [];
	const avisos = [];

	for (const entrada of lista) {
		const id = typeof entrada === 'string' ? entrada : entrada.id;
		if (!id) continue;
		try {
			let importado;
			try {
				importado = await importar(`/${id}/modulo.js`);
			} catch (error) {
				throw new Error(`no se pudo importar /${id}/modulo.js: ${mensajeDe(error)}`);
			}
			const definicion = validarModulo(importado ? importado.default : undefined, id);
			if (cargarTextos) await cargarTextos(id);
			if (typeof definicion.arrancar === 'function') await definicion.arrancar(ctx);
			modulos.push({ id, definicion });
			for (const ruta of definicion.rutas || []) {
				rutas.push({ ...ruta, modulo: id });
			}
			for (const entradaMenu of definicion.menu || []) {
				menus.push({ ...entradaMenu, modulo: id });
			}
			if (definicion.aportaciones) {
				aportaciones.push({ modulo: id, aportaciones: { ...definicion.aportaciones } });
			}
		} catch (error) {
			const mensaje = mensajeDe(error);
			console.error(`El módulo web ${id} queda fuera: ${mensaje}`);
			avisos.push({ id, mensaje });
		}
	}
	menus.sort((a, b) => (Number(a.orden) || 1000) - (Number(b.orden) || 1000));
	return { modulos, rutas, menus, aportaciones, avisos };
}
