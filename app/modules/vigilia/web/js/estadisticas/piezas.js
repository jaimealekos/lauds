// Piezas comunes de las estadísticas de vídeo: tarjetas, cifras, enlaces y fechas.
// Todo son cadenas de HTML con el marcado y las clases `ls-*` de las de música.
import { crearGraficas, esc, tablaHtml } from '/js/graficas.js';
import { elegirAnchoMiniatura, rutaElemento } from '/biblioteca/js/publico.js';

const CAPITULOS_GRAFICA = /^stats\./;
const ANCHO_CARTEL = 92;

export function crearPiezas({ ctx, formato, almacen, dpr = 1 }) {
	const t = (clave, parametros = {}) => ctx.t(`vigilia.stats.${clave}`, {
		...(parametros.n === undefined ? {} : { cantidad: formato.cifra(parametros.n) }),
		...parametros,
	});
	const fechaCon = (opciones) => {
		const intl = new Intl.DateTimeFormat(formato.idioma, opciones);
		return (segundos) => intl.format(new Date(segundos * 1000));
	};
	const p = {
		t,
		esc,
		tablas: new Map(),
		filas: new Map(),
		cuentas: new Map(), // id de cuenta → nombre
		G: crearGraficas((clave) => esc(t(clave.replace(CAPITULOS_GRAFICA, '')))),
		cifra: formato.cifra,
		tamano: formato.tamano,
		horas: (h) => formato.cifra(Math.round(h || 0)),
		decimal: formato.numero,
		fecha: fechaCon({ day: 'numeric', month: 'short', year: 'numeric' }),
		fechaDia: fechaCon({ weekday: 'short', day: 'numeric', month: 'short', year: 'numeric' }),
		mesAnio: fechaCon({ month: 'short', year: 'numeric' }),
		hora: fechaCon({ hour: '2-digit', minute: '2-digit' }),
		// Las claves de día y mes del servidor ("2026-12-23", "2026-12") ya son hora local: se leen a mediodía.
		clave: (k) => Date.parse(`${k.length === 7 ? `${k}-15` : k}T12:00:00`) / 1000,
	};
	const corta = fechaCon({ day: 'numeric', month: 'numeric' });
	const mesCorto = fechaCon({ month: 'short', year: '2-digit' });
	p.etiqueta = (k) => (k.length === 7 ? mesCorto : corta)(p.clave(k));

	p.titulo = (ref) => (ref.kind === 'episode' && ref.subtitle ? `${ref.title} · ${ref.subtitle}` : ref.title);
	p.enlace = (ref, contenido = esc(p.titulo(ref))) => (
		ref.id ? `<a class="ls-ir" href="${esc(rutaElemento(ref.id))}">${contenido}</a>` : `<span>${contenido}</span>`
	);

	p.kpi = (clave, valor, { clase = 't4', pie = '' } = {}) => `<div class="ls-tarjeta ${clase} ls-kpi">
		<div class="ls-cifra">${esc(valor)}</div><div class="ls-rotulo">${esc(t(clave))}</div>${pie}</div>`;

	// Tarjeta con gráfica. `filas` + `abrir` hacen pulsables las filas de un ranking.
	p.viz = (clase, clave, id, grafica, { vacia = 'sinDatos', nota = '', filas = null, abrir = '' } = {}) => {
		const hay = !!grafica.dibujo;
		if (hay) p.tablas.set(id, grafica);
		if (hay && filas) p.filas.set(id, filas);
		return `<div class="ls-tarjeta ${clase}">
			<h3>${esc(t(clave))}${hay ? `<button type="button" class="ls-btn-tabla" data-viz="${id}" aria-pressed="false">⊞ ${esc(t('verTabla'))}</button>` : ''}</h3>
			${nota ? `<p class="ls-nota">${esc(nota)}</p>` : ''}
			<div class="ls-viz" id="${id}"${abrir && hay ? ` data-abrir="${abrir}"` : ''}>${hay ? grafica.dibujo : p.vacio(vacia)}</div></div>`;
	};
	p.tablaDe = (id) => tablaHtml(p.tablas.get(id).tabla);
	p.vacio = (clave = 'sinDatos') => `<p class="ls-vacio">${esc(t(clave))}</p>`;
	p.tarjeta = (clase, clave, cuerpo, { nota = '' } = {}) => `<div class="ls-tarjeta ${clase}"><h3>${esc(t(clave))}</h3>
		${nota ? `<p class="ls-nota">${esc(nota)}</p>` : ''}${cuerpo}</div>`;
	p.parrafo = (clase, clave, texto) => p.tarjeta(clase, clave, `<p class="ls-parrafo">${esc(t(texto))}</p>`);
	p.malla = (...tarjetas) => `<div class="ls-malla">${tarjetas.join('')}</div>`;
	p.cabecera = (clave) => `<h2 class="ls-titulo">${esc(t(clave))}</h2>`;
	// Lista de título y dato. `filas`: [[html, dato]].
	p.lista = (filas, vacia = 'sinDatos') => (filas.length
		? `<div class="ls-lista-caja"><ul class="ls-lista">${filas.map(([html, dato]) => `<li><span>${html}</span><span class="ls-dato">${esc(dato)}</span></li>`).join('')}</ul></div>`
		: p.vacio(vacia));

	// Ranking de TopRow: horas en la barra; visionados y fechas, al pasar el ratón.
	p.top = (clase, clave, id, filas, { abrir = '', vacia, unidad = 'h' } = {}) => {
		const grafica = p.G.barras(filas.map((f) => ({
			nombre: f.key,
			valor: unidad === 'h' ? f.minutes / 60 : f.plays,
			extra: t('topExtra', { visionados: t('visionados', { n: f.plays }), primera: p.fecha(f.first), ultima: p.fecha(f.last) }),
		})), { unidad: unidad === 'h' ? 'h' : '', titulo: t(clave) });
		return p.viz(clase, clave, id, grafica, { filas, abrir, vacia });
	};

	p.reloj = (clase, clave, id, horas) => p.viz(clase, clave, id, horas.some(Boolean) ? p.G.reloj(horas) : { dibujo: '' });

	p.aparatos = (clase, id, filas) => p.viz(clase, 'desdeDonde', id, p.G.barras(filas.map((f) => ({
		nombre: /^\d+$/.test(f.key) ? t('aparato', { id: f.key }) : f.key || t('aparatoDesconocido'),
		valor: f.plays,
		extra: t('horasN', { h: p.horas(f.hours) }),
	})), { titulo: t('desdeDonde') }));

	p.cartel = (ref, pie = '') => {
		const fila = ref.id && almacen ? almacen.elemento(ref.id) : null;
		const url = fila ? almacen.miniatura(fila, elegirAnchoMiniatura(ANCHO_CARTEL, dpr)) : '';
		return p.enlace(ref, `<span class="ls-cartel">${url ? `<img src="${esc(url)}" alt="" loading="lazy">` : ''}</span>
			<span class="ls-cartel-t">${esc(ref.title)}</span><span class="ls-cartel-s">${esc(pie || (ref.year ? String(ref.year) : ''))}</span>`);
	};
	return p;
}
