// Módulo web de biblioteca: catálogo, búsqueda, salud y fichas.
import { abrirAlmacen } from './js/datos/almacen.js';
import { analizarRuta, rutaElemento } from './js/rutas.js';
import { montarBiblioteca } from './js/vistas/biblioteca.js';
import { montarBusqueda } from './js/vistas/busqueda.js';
import { montarFicha } from './js/vistas/ficha.js';
import { montarSerie } from './js/vistas/serie.js';
import { montarMusica } from './js/vistas/musica.js';
import { montarSalud, nombreCheck } from './js/vistas/salud.js';
import { montarDuplicado } from './js/vistas/duplicado.js';
import { montarBorrados } from './js/vistas/borrados.js';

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

function montarElementoAusente(contenedor, documento, ctx) {
	const raiz = documento.createElement('div');
	raiz.className = 'vacio';
	const titulo = documento.createElement('div');
	titulo.className = 'vacio-titulo';
	titulo.textContent = ctx.t('biblioteca.comun.ausente_titulo');
	const texto = documento.createElement('div');
	texto.className = 'vacio-texto';
	texto.textContent = ctx.t('biblioteca.comun.ausente_texto');
	raiz.append(titulo, texto);
	if (contenedor) contenedor.replaceChildren(raiz);
	return {
		desmontar() {
			raiz.remove();
		},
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

function nombreBiblioteca(ctx, id) {
	const almacen = ctx.almacen;
	const biblioteca = almacen && typeof almacen.bibliotecas === 'function'
		? almacen.bibliotecas().find((b) => b.id === id)
		: null;
	return biblioteca ? biblioteca.nombre : id;
}

export default {
	id: 'biblioteca',

	async arrancar(ctx) {
		if (!ctx.almacen) {
			// Comparte con el armazón la conexión a /api/biblioteca/sync/events (ver fuente-compartida.js).
			ctx.almacen = await abrirAlmacen(ctx.FuenteEventos ? { EventSource: ctx.FuenteEventos } : {});
		}
	},

	rutas: [
		{
			nombre: 'biblioteca',
			...rutaDe('biblioteca'),
			montar(contenedor, ruta, ctx) {
				const vista = montarBiblioteca(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return nombreBiblioteca(ctx, ruta.id);
			},
		},
		{
			nombre: 'elemento',
			...rutaDe('elemento'),
			montar(contenedor, ruta, ctx) {
				const documento = ctx.documento || globalThis.document;
				const fila = ctx.almacen ? ctx.almacen.elemento(ruta.id) : null;
				const base = opcionesDeVista(contenedor, ruta, ctx);
				if (!fila) return envolver(montarElementoAusente(contenedor, documento, ctx));
				if (fila.kind === 'show' || fila.kind === 'season') {
					return envolver(montarSerie(base));
				}
				if (fila.kind === 'artist' || fila.kind === 'album' || fila.kind === 'track') {
					return envolver(montarMusica(base));
				}
				if (fila.kind === 'movie' || fila.kind === 'video' || fila.kind === 'episode') {
					return envolver(montarFicha(base));
				}
				return envolver(montarElementoAusente(contenedor, documento, ctx));
			},
			titulo(ruta, ctx) {
				const fila = ctx.almacen ? ctx.almacen.elemento(ruta.id) : null;
				return fila && fila.title ? fila.title : ctx.t('biblioteca.modulo.elemento');
			},
		},
		{
			nombre: 'buscar',
			...rutaDe('buscar'),
			montar(contenedor, ruta, ctx) {
				const vista = montarBusqueda(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return ruta.q
					? ctx.t('biblioteca.modulo.resultados', { q: ruta.q })
					: ctx.t('biblioteca.modulo.busqueda');
			},
		},
		{
			nombre: 'salud',
			...rutaDe('salud'),
			montar(contenedor, ruta, ctx) {
				const vista = montarSalud(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return ruta.check ? nombreCheck(ruta.check, ctx) : ctx.t('biblioteca.modulo.salud');
			},
		},
		{
			nombre: 'duplicado',
			...rutaDe('duplicado'),
			montar(contenedor, ruta, ctx) {
				const vista = montarDuplicado(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return ctx.t('biblioteca.modulo.duplicado');
			},
		},
		{
			nombre: 'borrados',
			...rutaDe('borrados'),
			montar(contenedor, ruta, ctx) {
				const vista = montarBorrados(opcionesDeVista(contenedor, ruta, ctx));
				return envolver(vista);
			},
			titulo(ruta, ctx) {
				return ctx.t('biblioteca.modulo.borrados');
			},
		},
	],

	menu: [
		{ clave: 'biblioteca.menu.salud', ruta: '/salud', icono: 'salud', orden: 20 },
	],

	aportaciones: {},
};
