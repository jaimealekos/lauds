// Módulo web de scriptorium: vista de compresión y aportación de compresión a la ficha.
import { analizarRuta } from './js/rutas.js';
import { montarCompresion } from './js/vistas/compresion.js';
import { aportarSeccion } from './js/ficha.js';
import { aportarComputo } from './js/computo.js';

function envolver(vista) {
	const desmontar = () => {
		if (vista && typeof vista.desmontar === 'function') vista.desmontar();
	};
	desmontar.vista = vista;
	return desmontar;
}

export default {
	id: 'scriptorium',

	rutas: [
		{
			nombre: 'compresion',
			analizar(pathname, params) {
				return analizarRuta(pathname, params);
			},
			montar(contenedor, ruta, ctx) {
				const vista = montarCompresion({
					almacen: ctx.almacen,
					ruta,
					vistaEl: ctx.vistaEl,
					contenidoEl: contenedor,
					armazon: ctx.armazon,
					navegar: (url, opciones) => ctx.navegar(url, opciones),
					api: ctx.api,
					tostar: (texto, error) => ctx.tostar(texto, error),
					almacenamiento: ctx.almacenamiento,
					ctx,
				});
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return ctx.t('scriptorium.menu');
			},
		},
	],

	menu: [
		{ clave: 'scriptorium.menu', ruta: '/compresion', icono: 'compresion', orden: 30 },
	],

	aportaciones: {
		'ficha.secciones': aportarSeccion,
		'ajustes.secciones': aportarComputo,
	},
};
