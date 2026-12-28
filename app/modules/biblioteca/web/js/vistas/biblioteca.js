// Vista de biblioteca: rejilla y lista virtualizadas, orden y actualización en caliente.
import { Virtual } from '/js/virtual.js';
import {
	crearPortada,
	elegirAnchoMiniatura,
	pintarPortada,
} from '../portada.js';
import { formatoDe } from '/js/formato.js';
import { guardarGaleria } from '/js/galerias.js';
import { rutaBiblioteca, rutaElemento } from '../rutas.js';

const MAX_VISTAS = 6;
const cache = new Map();
let contadorUso = 0;

const ICONO_VACIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';

const CLAVES_TIPO = {
	movie: 'biblioteca.biblioteca.tipo.pelicula',
	show: 'biblioteca.biblioteca.tipo.serie',
	artist: 'biblioteca.biblioteca.tipo.artista',
	video: 'biblioteca.biblioteca.tipo.video',
	album: 'biblioteca.biblioteca.tipo.album',
	track: 'biblioteca.biblioteca.tipo.pista',
};

function etiquetaTipo(tipo, total, t) {
	const clave = CLAVES_TIPO[tipo] || 'biblioteca.biblioteca.tipo.elemento';
	return t(clave, { n: total });
}

function formatearCodec(codec) {
	if (!codec) return '';
	const texto = String(codec).trim();
	if (!texto) return '';
	const bajo = texto.toLowerCase();
	if (bajo === 'h264' || bajo === 'avc' || bajo === 'avc1') return 'H.264';
	if (bajo === 'hevc' || bajo === 'h265') return 'HEVC';
	if (bajo === 'mpeg4') return 'MPEG-4';
	return texto.toUpperCase();
}

function lineaInferior(fila, t) {
	if (fila.kind === 'show') {
		const partes = [];
		if (fila.year !== null && fila.year !== undefined) partes.push(String(fila.year));
		if (Number.isFinite(Number(fila.nchild)) && fila.nchild !== null && fila.nchild !== undefined) {
			partes.push(t('biblioteca.biblioteca.temporadas_cortas', { n: Number(fila.nchild) }));
		}
		return partes.join(' · ');
	}
	if (fila.kind === 'artist') {
		if (fila.nchild === null || fila.nchild === undefined) return '';
		return t('biblioteca.biblioteca.n_albumes', { n: Number(fila.nchild) });
	}
	if (fila.year === null || fila.year === undefined) return '';
	return String(fila.year);
}

function crearNodoRejilla() {
	const enlace = document.createElement('a');
	enlace.className = 'tarjeta';
	enlace.setAttribute('role', 'gridcell');
	const portada = crearPortada();
	const titulo = document.createElement('div');
	titulo.className = 'tarjeta-t';
	const sub = document.createElement('div');
	sub.className = 'tarjeta-s num';
	enlace.append(portada, titulo, sub);
	enlace._portada = portada;
	enlace._titulo = titulo;
	enlace._sub = sub;
	return enlace;
}

function pintarNodoRejilla(nodo, fila, indice, geo, almacen, opciones) {
	const { redonda, dpr } = opciones;
	nodo.href = rutaElemento(fila.id);
	const etiqueta = fila.year !== null && fila.year !== undefined
		? `${fila.title}, ${fila.year}`
		: fila.title;
	nodo.setAttribute('aria-label', etiqueta);
	nodo.classList.toggle('redonda', !!redonda);
	nodo.classList.toggle('compacta', geo.bloque === 26);
	const url = fila.img
		? almacen.miniatura(fila, elegirAnchoMiniatura(geo.ancho, dpr))
		: '';
	pintarPortada(nodo._portada, fila, {
		ancho: geo.ancho,
		alto: geo.portada,
		redonda,
		url,
	});
	nodo._titulo.textContent = fila.title;
	nodo._sub.textContent = lineaInferior(fila, opciones.t);
}

function crearNodoLista() {
	const enlace = document.createElement('a');
	enlace.className = 'fila-bib';
	enlace.setAttribute('role', 'gridcell');
	const campos = [
		['titulo', 'fila-t'],
		['anio', 'fila-anio num'],
		['resolucion', 'fila-res num'],
		['codec', 'fila-codec num'],
		['tamano', 'fila-tam num'],
		['anadido', 'fila-add num'],
	];
	enlace._campos = {};
	for (const [clave, clase] of campos) {
		const celda = document.createElement('span');
		celda.className = clase;
		enlace.appendChild(celda);
		enlace._campos[clave] = celda;
	}
	return enlace;
}

function pintarNodoLista(nodo, fila, formato) {
	nodo.href = rutaElemento(fila.id);
	nodo.setAttribute('aria-label', fila.title);
	nodo._campos.titulo.textContent = fila.title;
	nodo._campos.anio.textContent = fila.year === null || fila.year === undefined ? '' : String(fila.year);
	nodo._campos.resolucion.textContent = fila.height ? `${fila.height}p` : '';
	nodo._campos.codec.textContent = formatearCodec(fila.vcodec);
	nodo._campos.tamano.textContent = fila.size === null || fila.size === undefined
		? ''
		: formato.tamano(fila.size);
	nodo._campos.anadido.textContent = fila.added === null || fila.added === undefined
		? ''
		: formato.fecha(fila.added);
}

function crearCabeceraLista(estado, id, navegar, t) {
	const cabecera = document.createElement('div');
	cabecera.className = 'lista-cab';
	cabecera.setAttribute('role', 'row');
	const columnas = [
		{ texto: t('biblioteca.biblioteca.col.titulo'), orden: 'titulo', clase: 'col-t' },
		{ texto: t('biblioteca.biblioteca.col.anio'), orden: 'anio', clase: 'col-anio' },
		{ texto: t('biblioteca.biblioteca.col.resolucion'), orden: null, clase: 'col-res' },
		{ texto: t('biblioteca.biblioteca.col.codec'), orden: null, clase: 'col-codec' },
		{ texto: t('biblioteca.biblioteca.col.tamano'), orden: 'tamano', clase: 'col-tam' },
		{ texto: t('biblioteca.biblioteca.col.anadido'), orden: 'anadido', clase: 'col-add' },
	];
	for (const columna of columnas) {
		let celda;
		if (columna.orden) {
			celda = document.createElement('button');
			celda.type = 'button';
			celda.className = `rotulo ${columna.clase}`;
			celda.addEventListener('click', () => {
				const desc = estado.orden === columna.orden ? !estado.desc : false;
				const elegida = { vista: 'lista', orden: columna.orden, desc };
				guardarGaleria(id, elegida);
				navegar(rutaBiblioteca(id, elegida));
			});
		} else {
			celda = document.createElement('span');
			celda.className = `rotulo ${columna.clase}`;
		}
		celda.textContent = columna.texto;
		if (columna.orden && estado.orden === columna.orden) {
			const flecha = document.createElement('span');
			flecha.className = 'flecha-orden';
			flecha.textContent = estado.desc ? '↓' : '↑';
			celda.appendChild(flecha);
		}
		cabecera.appendChild(celda);
	}
	return cabecera;
}

function bibliotecaInfo(almacen, id) {
	return almacen.bibliotecas().find((biblioteca) => biblioteca.id === id) || null;
}

function construirRaiz(entrada, estado, almacen, navegar, nombre, t) {
	const raiz = document.createElement('div');
	raiz.className = 'bib';
	const cabecera = document.createElement('header');
	cabecera.className = 'bib-cab';
	const titulo = document.createElement('h1');
	titulo.className = 'titulo-vista';
	titulo.textContent = nombre;
	const cuenta = document.createElement('span');
	cuenta.className = 'bib-cuenta num';
	cabecera.append(titulo, cuenta);
	raiz.appendChild(cabecera);

	let contenedor;
	let cabeceraLista = null;
	if (estado.vista === 'lista') {
		const envase = document.createElement('div');
		envase.className = 'bib-lista';
		cabeceraLista = crearCabeceraLista(estado, entrada.id, navegar, t);
		contenedor = document.createElement('div');
		contenedor.className = 'bib-virtual lista-virtual';
		contenedor.setAttribute('role', 'grid');
		contenedor.setAttribute('aria-label', t('biblioteca.biblioteca.aria_lista', { nombre }));
		envase.append(cabeceraLista, contenedor);
		raiz.appendChild(envase);
	} else {
		contenedor = document.createElement('div');
		contenedor.className = 'bib-virtual rejilla-virtual';
		contenedor.setAttribute('role', 'grid');
		contenedor.setAttribute('aria-label', t('biblioteca.biblioteca.aria_rejilla', { nombre }));
		raiz.appendChild(contenedor);
	}

	const vacio = document.createElement('div');
	vacio.className = 'vacio';
	vacio.hidden = true;
	const vacioIcono = document.createElement('div');
	vacioIcono.className = 'vacio-icono';
	vacioIcono.innerHTML = ICONO_VACIO;
	const vacioTitulo = document.createElement('div');
	vacioTitulo.className = 'vacio-titulo';
	vacioTitulo.textContent = t('biblioteca.biblioteca.vacia_titulo');
	const vacioTexto = document.createElement('div');
	vacioTexto.className = 'vacio-texto';
	vacioTexto.textContent = t('biblioteca.biblioteca.vacia_texto', { nombre });
	vacio.append(vacioIcono, vacioTitulo, vacioTexto);
	raiz.appendChild(vacio);

	entrada.raiz = raiz;
	entrada.titulo = titulo;
	entrada.cuenta = cuenta;
	entrada.contenedor = contenedor;
	entrada.cabeceraLista = cabeceraLista;
	entrada.vacio = vacio;
}

function crearVirtual(entrada, opciones) {
	const { almacen, vistaEl, estado, tipo, dpr, t } = opciones;
	const redonda = tipo === 'artist';
	const proporcion = tipo === 'artist' || tipo === 'album' ? 1 : 1.5;
	if (!vistaEl) return null;
	if (estado.vista === 'lista') {
		return new Virtual({
			vista: vistaEl,
			contenedor: entrada.contenedor,
			modo: 'lista',
			tamano: estado.tamano,
			crearNodo: crearNodoLista,
			pintarNodo: (nodo, fila) => pintarNodoLista(nodo, fila, entrada.formato),
		});
	}
	return new Virtual({
		vista: vistaEl,
		contenedor: entrada.contenedor,
		modo: 'rejilla',
		proporcion,
		tamano: estado.tamano,
		crearNodo: crearNodoRejilla,
		pintarNodo: (nodo, fila, indice, geo) => pintarNodoRejilla(
			nodo,
			fila,
			indice,
			geo,
			almacen,
			{ redonda, dpr, t },
		),
	});
}

function aplicarFilas(entrada, opciones) {
	const { almacen, estado, tipo, hot = false, scrollTop = null, t } = opciones;
	const filas = almacen.elementos(entrada.id, estado.orden, estado.desc);
	entrada.biblioteca = bibliotecaInfo(almacen, entrada.id);
	const nombre = entrada.biblioteca ? entrada.biblioteca.nombre : entrada.id;
	entrada.titulo.textContent = nombre;
	entrada.cuenta.textContent = `${entrada.formato.cifra(filas.length)} ${etiquetaTipo(tipo, filas.length, t)}`;
	const vacio = filas.length === 0;
	entrada.vacio.hidden = !vacio;
	entrada.contenedor.hidden = vacio;
	if (entrada.virtual) {
		entrada.virtual.fijarFilas(filas, { conservarAncla: hot, scrollTop });
	}
	entrada.filas = filas;
	if (hot && globalThis.performance && typeof globalThis.performance.mark === 'function') {
		globalThis.performance.mark('bib:version-aplicada');
	}
}

function evictar() {
	while (cache.size > MAX_VISTAS) {
		let claveVieja = null;
		let usoViejo = Infinity;
		for (const [clave, entrada] of cache) {
			if (entrada.usado < usoViejo) {
				usoViejo = entrada.usado;
				claveVieja = clave;
			}
		}
		if (claveVieja === null) break;
		const entrada = cache.get(claveVieja);
		if (entrada.virtual) entrada.virtual.destruir();
		if (entrada.raiz) entrada.raiz.remove();
		cache.delete(claveVieja);
	}
}

export function montarBiblioteca(opciones) {
	const {
		almacen,
		ruta,
		vistaEl,
		contenidoEl,
		armazon,
		navegar,
		esPop = false,
		scrollHistorial = null,
		tamano = 158,
	} = opciones;
	const ctx = opciones.ctx || null;
	const t = ctx && typeof ctx.t === 'function' ? ctx.t : ((clave) => clave);
	const idioma = ctx && ctx.idioma ? ctx.idioma : '';
	const id = ruta.id;
	const estado = {
		vista: ruta.vista === 'lista' ? 'lista' : 'rejilla',
		orden: ruta.orden || 'titulo',
		desc: !!ruta.desc,
		tamano: Number(tamano) || 158,
	};
	let entrada = cache.get(id);
	if (!entrada) {
		entrada = { id, usado: 0, scrollTop: 0, estado: null, virtual: null, raiz: null };
		cache.set(id, entrada);
	}
	entrada.formato = formatoDe(opciones.ctx);
	entrada.usado = ++contadorUso;
	evictar();

	const biblioteca = bibliotecaInfo(almacen, id);
	const tipo = biblioteca ? biblioteca.tipo : 'movie';
	const nombre = biblioteca ? biblioteca.nombre : id;
	const cambioEstado = !entrada.estado
		|| entrada.estado.vista !== estado.vista
		|| entrada.estado.orden !== estado.orden
		|| entrada.estado.desc !== estado.desc
		|| entrada.estado.tipo !== tipo
		|| entrada.idioma !== idioma;
	const tamanoCambio = !cambioEstado && entrada.virtual && entrada.estado
		&& entrada.estado.tamano !== estado.tamano;
	if (cambioEstado) {
		if (entrada.virtual) {
			entrada.virtual.destruir();
			entrada.virtual = null;
		}
		if (entrada.raiz) entrada.raiz.remove();
		entrada.estado = { ...estado, tipo };
		entrada.idioma = idioma;
		construirRaiz(entrada, entrada.estado, almacen, navegar, nombre, t);
	} else {
		entrada.estado = { ...estado, tipo };
	}
	entrada.id = id;
	if (contenidoEl) {
		if (entrada.raiz.parentNode !== contenidoEl) contenidoEl.replaceChildren(entrada.raiz);
	}
	const dpr = globalThis.devicePixelRatio && globalThis.devicePixelRatio > 0
		? globalThis.devicePixelRatio
		: 1;
	if (!entrada.virtual) {
		entrada.virtual = crearVirtual(entrada, {
			almacen,
			vistaEl,
			estado: entrada.estado,
			tipo,
			dpr,
			t,
		});
	} else if (tamanoCambio) {
		entrada.virtual.tamano = entrada.estado.tamano;
	}
	const scrollObjetivo = esPop && Number.isFinite(scrollHistorial)
		? scrollHistorial
		: (!cambioEstado && Number.isFinite(entrada.scrollTop) ? entrada.scrollTop : 0);
	aplicarFilas(entrada, {
		almacen,
		estado: entrada.estado,
		tipo,
		hot: false,
		scrollTop: Math.max(0, scrollObjetivo),
		t,
	});

	if (armazon) {
		armazon.fijarMigas([{ texto: nombre }]);
		armazon.fijarControles({
			vista: entrada.estado.vista,
			orden: entrada.estado.orden,
			desc: entrada.estado.desc,
		});
	}

	let desuscribirCambio = null;
	const montada = () => entrada.raiz && entrada.raiz.isConnected;
	desuscribirCambio = almacen.alCambiar((evento) => {
		if (!montada()) return;
		let afecta = evento.bibliotecas && evento.bibliotecas.has(id);
		if (!afecta && evento.ids) {
			for (const cambiado of evento.ids) {
				const fila = almacen.elemento(cambiado);
				if (fila && fila.lib === id) {
					afecta = true;
					break;
				}
			}
		}
		if (!afecta) return;
		const bibAhora = bibliotecaInfo(almacen, id);
		const nombreAhora = bibAhora ? bibAhora.nombre : nombre;
		if (entrada.titulo) entrada.titulo.textContent = nombreAhora;
		if (armazon) armazon.fijarMigas([{ texto: nombreAhora }]);
		aplicarFilas(entrada, { almacen, estado: entrada.estado, tipo: bibAhora ? bibAhora.tipo : tipo, hot: true, t });
	});
	entrada.desuscribir = desuscribirCambio;

	return {
		desmontar() {
			if (desuscribirCambio) {
				desuscribirCambio();
				desuscribirCambio = null;
			}
			if (vistaEl) entrada.scrollTop = vistaEl.scrollTop;
			if (entrada.raiz && entrada.raiz.parentNode) entrada.raiz.remove();
			entrada.desuscribir = null;
		},
		cambiarTamano(valor) {
			const nuevo = Number(valor);
			if (!Number.isFinite(nuevo)) return;
			entrada.estado.tamano = nuevo;
			if (entrada.virtual) entrada.virtual.fijarTamano(nuevo);
		},
	};
}
