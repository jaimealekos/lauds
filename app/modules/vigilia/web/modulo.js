// Módulo web de vigilia: inicio de vídeo, estadísticas, persona, título de cine, reproductor y aportaciones a la ficha.
import { analizarRuta } from './js/rutas.js';
import { montarInicio } from './js/vistas/inicio.js';
import { montarEstadisticas } from './js/vistas/estadisticas.js';
import { montarPersona } from './js/vistas/persona.js';
import { montarTitulo } from './js/vistas/titulo.js';
import { montarReproductor } from './js/vistas/reproductor.js';
import { aportarAcciones, aportarSeccion } from './js/ficha.js';

function envolver(vista) {
	const desmontar = () => {
		if (vista && typeof vista.desmontar === 'function') vista.desmontar();
	};
	desmontar.vista = vista;
	return desmontar;
}

function opcionesDeVista(contenedor, ruta, ctx) {
	return {
		almacen: ctx.almacen,
		ruta,
		vistaEl: ctx.vistaEl,
		contenidoEl: contenedor,
		armazon: ctx.armazon,
		navegar: (url, opciones) => ctx.navegar(url, opciones),
		api: ctx.api,
		esPop: !!ctx.esPop,
		scrollHistorial: ctx.scrollHistorial === undefined ? null : ctx.scrollHistorial,
		dpr: ctx.dpr,
		tamano: ctx.tamano,
		tostar: (texto, error) => ctx.tostar(texto, error),
		ctx,
	};
}

function rutaDe(nombre) {
	return {
		analizar(pathname, params) {
			const datos = analizarRuta(pathname, params);
			return datos && datos.nombre === nombre ? datos : null;
		},
	};
}

export default {
	id: 'vigilia',

	rutas: [
		{
			nombre: 'inicio-video',
			...rutaDe('inicio-video'),
			montar(contenedor, ruta, ctx) {
				return envolver(montarInicio(opcionesDeVista(contenedor, ruta, ctx)));
			},
			titulo(ruta, ctx) {
				return ctx.t('vigilia.inicio.rotulo');
			},
		},
		{
			nombre: 'estadisticas-video',
			...rutaDe('estadisticas-video'),
			montar(contenedor, ruta, ctx) {
				return envolver(montarEstadisticas(opcionesDeVista(contenedor, ruta, ctx)));
			},
			titulo(ruta, ctx) {
				return ctx.t('vigilia.stats.titulo');
			},
		},
		{
			nombre: 'persona',
			...rutaDe('persona'),
			montar(contenedor, ruta, ctx) {
				const vista = montarPersona(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				const persona = ctx.almacen && typeof ctx.almacen.persona === 'function'
					? ctx.almacen.persona(ruta.id)
					: null;
				return persona && persona.name ? persona.name : ruta.id;
			},
		},
		{
			nombre: 'titulo',
			...rutaDe('titulo'),
			montar(contenedor, ruta, ctx) {
				const vista = montarTitulo(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				const conocido = ctx.almacen && typeof ctx.almacen.tituloConocido === 'function'
					? ctx.almacen.tituloConocido(ruta.id)
					: null;
				return conocido && conocido.name ? conocido.name : ruta.id;
			},
		},
		{
			nombre: 'ver',
			...rutaDe('ver'),
			montar(contenedor, ruta, ctx) {
				const documento = ctx.documento || globalThis.document;
				const reproductor = montarReproductor({
					contenedor: (documento && (documento.body || documento.documentElement)) || contenedor,
					api: ctx.api,
					fetchFn: globalThis.fetch ? globalThis.fetch.bind(globalThis) : null,
					almacen: ctx.almacen,
					ruta,
					navegar: (url, opciones) => ctx.navegar(url, opciones),
					documento,
					ctx,
				});
				const desmontar = () => {
					if (reproductor && typeof reproductor.destruir === 'function') reproductor.destruir();
				};
				desmontar.destruir = desmontar;
				return desmontar;
			},
			titulo(ruta, ctx) {
				const fila = ctx.almacen ? ctx.almacen.elemento(ruta.id) : null;
				return fila && fila.title ? fila.title : ctx.t('vigilia.modulo.reproductor');
			},
		},
	],

	menu: [],

	aportaciones: {
		'ficha.acciones': aportarAcciones,
		'ficha.secciones': aportarSeccion,
	},
};
