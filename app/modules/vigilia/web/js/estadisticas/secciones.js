// Las nueve secciones de las estadísticas de vídeo, en el orden de las de música.
// Cada una dice qué pide al servidor y convierte la respuesta en HTML.
import { ACENTO, FRIO, SERIES } from '/js/graficas.js';
import { calendario, columnas, dispersion } from './graficas.js';
import { htmlIdeas } from './ideas.js';

export const SECCIONES = ['resumen', 'detalle', 'tops', 'ritmos', 'sesiones', 'hallazgos', 'biblioteca', 'inspiracion', 'anyo'];

export const PERIODOS = ['7d', '30d', '90d', '365d', 'all'];
export const MODOS = ['week_current', 'week', 'month_current', 'month', 'year_current', 'year'];
export const DIMENSIONES = ['movies', 'series', 'directors', 'actors', 'writers', 'genres', 'countries', 'studios', 'decades'];
export const TANDA_VISIONADOS = 200;

const ABRIR = { movies: 'titulo', series: 'titulo', directors: 'persona', actors: 'persona', writers: 'persona' };
const HORAS_DIA = 24;

const suma = (valores) => valores.reduce((a, b) => a + b, 0);

function delta(p, ahora, antes) {
	if (!antes) return '';
	const pct = Math.round((100 * (ahora - antes)) / antes);
	const sube = pct >= 0;
	return `<div class="ls-delta ${sube ? 'sube' : 'baja'}">${p.esc(p.t(sube ? 'deltaSube' : 'deltaBaja', { pct: Math.abs(pct) }))}</div>`;
}

function chips(p, dato, valores, activa, prefijo) {
	return `<div class="ls-grupo">${valores.map((v) => (
		`<button type="button" class="ls-chip${v === activa ? ' activa' : ''}" aria-pressed="${v === activa}" data-${dato}="${v}">${p.esc(prefijo ? p.t(`${prefijo}.${v}`) : v)}</button>`
	)).join('')}</div>`;
}

function calendarioDe(p, dias, hasta) {
	const mes = new Intl.DateTimeFormat(document.documentElement.lang || 'es', { month: 'short', timeZone: 'UTC' });
	const semana = ['lun', 'mar', 'mie', 'jue', 'vie', 'sab', 'dom'];
	return calendario(dias.map((d) => ({
		dia: d.day,
		valor: d.hours || 0,
		nota: `${p.fechaDia(p.clave(d.day))} · ${p.t('visionados', { n: d.plays })} · ${p.t('horasN', { h: p.decimal(d.hours) })}`,
	})), { hasta, rotulo: p.t('calendario'), columnas: [p.t('dia'), p.t('colVisionados')], mes: (ms) => mes.format(ms), diaSemana: (d) => p.t(`dias.${semana[d]}`) });
}

const hoyLocal = () => {
	const d = new Date();
	return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
};

// La tabla «uno a uno», con un renglón de separación por día.
export function filasVisionados(p, filas, diaPrevio = '') {
	let previo = diaPrevio;
	const html = filas.map((f) => {
		const dia = p.fechaDia(f.at);
		const corte = dia === previo ? '' : `<tr class="ls-dia-sep"><td colspan="4">${p.esc(dia)}</td></tr>`;
		previo = dia;
		return `${corte}<tr><td class="ls-cuando">${p.esc(p.hora(f.at))}</td><td>${p.enlace(f.ref)}</td><td>${p.esc(p.cuentas.get(f.account) || p.t('cuentaSinNombre'))}</td>`
			+ `<td class="ls-dur">${f.minutes ? p.esc(p.t('minutosN', { n: Math.round(f.minutes) })) : '—'}</td></tr>`;
	}).join('');
	return { html, dia: previo };
}

// Líneas por mes con su leyenda. `series`: [{nombre, color, valores}].
function lineas(p, meses, series, id) {
	const grafica = p.G.linea(meses.map((m) => p.etiqueta(m.key)), series, { id });
	const leyenda = `<p class="ls-leyenda">${series.map((s) => `<span><i style="background:${s.color}"></i>${p.esc(s.nombre)}</span>`).join('')}</p>`;
	if (grafica.dibujo) grafica.dibujo = leyenda + grafica.dibujo;
	return grafica;
}

const resumen = {
	pedir: () => [['summary']],
	html(p, [d]) {
		const pulso = d.pulse || [];
		const series = [
			{ nombre: p.t('kpiPeliculas'), valores: pulso.map((x) => x.movies) },
			{ nombre: p.t('kpiEpisodios'), valores: pulso.map((x) => x.episodes) },
			{ nombre: p.t('kpiVideos'), valores: pulso.map((x) => x.videos) },
		].filter((s, i) => i < 2 || suma(s.valores) > 0);
		const colores = [ACENTO, SERIES[0], SERIES[2]];
		series.forEach((s, i) => { s.color = colores[i]; });
		const grafica = suma(series.map((s) => suma(s.valores))) ? lineas(p, pulso, series, 'ls-deg-video') : { dibujo: '' };
		return p.malla(
			`<div class="ls-tarjeta ls-hero"><div class="ls-gran">${p.horas(d.hours)}</div>
				<div class="ls-unidad">${p.esc(p.t('horasPantalla'))}</div>
				<div class="ls-contexto">${d.hours >= HORAS_DIA ? `${p.esc(p.t('diasSeguidos', { n: Math.round(d.hours / HORAS_DIA) }))} · ` : ''}${p.esc(p.t('estimadas'))}</div></div>`,
			p.kpi('kpiVisionados', p.cifra(d.plays), { pie: delta(p, d.plays, d.plays_previous) }),
			p.kpi('kpiPeliculas', p.cifra(d.movies)),
			p.kpi('kpiSeries', p.cifra(d.series)),
			p.kpi('kpiEpisodios', p.cifra(d.episodes)),
			p.kpi('kpiDias', p.cifra(d.days)),
			p.kpi('kpiRacha', p.cifra(d.best_streak)),
			p.viz('t8', 'elPulso', 'ls-v-pulso', grafica),
			p.tarjeta('t4', 'ahoraYSiempre', `<p class="ls-rotulo">${p.esc(p.t('ultimoVisionado'))}</p>
				<p class="ls-dato-grande">${d.last ? `${p.enlace(d.last.ref)}<br><small>${p.esc(p.fecha(d.last.at))}</small>` : '—'}</p>
				<p class="ls-rotulo">${p.esc(p.t('diaRecord'))}</p>
				<p class="ls-dato-grande">${d.peak ? `${p.esc(p.fecha(p.clave(d.peak.day)))}<br><small>${p.esc(p.t('visionados', { n: d.peak.plays }))} · ${p.esc(p.t('horasN', { h: p.decimal(d.peak.hours) }))}</small>` : '—'}</p>`),
		);
	},
};

const detalle = {
	sinPeriodo: true,
	pedir: (e) => [
		['detail', { mode: e.modo, back: e.atras }],
		['plays', { mode: e.modo, back: e.atras, limit: TANDA_VISIONADOS, offset: 0 }],
	],
	html(p, [d, v], e) {
		const tabla = filasVisionados(p, v.rows);
		e.ultimoDia = tabla.dia;
		e.pintados = v.rows.length;
		const dias = d.by_day || [];
		return `${p.cabecera('seccion.detalle')}
		<div class="ls-det-barra">${chips(p, 'modo', MODOS, e.modo, 'modo')}
			<div class="ls-nav"><button type="button" class="ls-boton" data-paso="1" title="${p.esc(p.t('periodoAnterior'))}" aria-label="${p.esc(p.t('periodoAnterior'))}">‹</button>
			<span class="ls-etiqueta">${p.esc(p.fecha(d.from))} — ${p.esc(p.fecha(Math.max(d.from, d.to - 1)))}</span>
			<button type="button" class="ls-boton" data-paso="-1" title="${p.esc(p.t('periodoSiguiente'))}" aria-label="${p.esc(p.t('periodoSiguiente'))}"${e.atras ? '' : ' disabled'}>›</button></div></div>
		${p.malla(
		p.kpi('kpiVisionados', p.cifra(d.plays), { clase: 't3' }),
		p.kpi('kpiHoras', p.decimal(d.hours), { clase: 't3' }),
		p.kpi('kpiPeliculas', p.cifra(d.movies), { clase: 't3' }),
		p.kpi('kpiSeries', p.cifra(d.series), { clase: 't3' }),
		p.viz('t8', 'diaADia', 'ls-v-dias', d.plays ? p.G.linea(dias.map((x) => p.etiqueta(x.day)), [{ nombre: p.t('kpiHoras'), color: ACENTO, valores: dias.map((x) => x.hours) }], { id: 'ls-deg-dias' }) : { dibujo: '' }),
		p.reloj('t4', 'aQueHoras', 'ls-v-det-reloj', d.clock),
		p.top('t4', 'peliculasDelPeriodo', 'ls-v-det-pelis', d.top_movies, { abrir: 'titulo' }),
		p.top('t4', 'seriesDelPeriodo', 'ls-v-det-series', d.top_series, { abrir: 'titulo' }),
		p.top('t4', 'directoresDelPeriodo', 'ls-v-det-dire', d.top_directors, { abrir: 'persona' }),
		p.tarjeta('t6', 'loQueRepetiste', p.lista(d.repeated.map((r) => [p.enlace(r.ref), p.t('veces', { n: r.plays })]), 'sinRepetidos')),
		p.aparatos('t6', 'ls-v-det-donde', d.devices),
		`<div class="ls-tarjeta ancha"><h3>${p.esc(p.t('unoAUno'))}<span class="ls-apunte">${p.esc(p.t('visionados', { n: v.total }))}</span></h3>
			${v.total ? `<div class="ls-escuchas"><table class="ls-escuchas-tabla"><thead><tr><th>${p.esc(p.t('hora'))}</th><th>${p.esc(p.t('colTitulo'))}</th><th>${p.esc(p.t('colCuenta'))}</th><th>${p.esc(p.t('colDuracion'))}</th></tr></thead><tbody id="ls-v-visionados">${tabla.html}</tbody></table></div>
			<button type="button" class="ls-mas" data-mas-visionados${v.rows.length < v.total ? '' : ' hidden'}>${p.esc(p.t('cargarMas'))}</button>` : p.vacio()}</div>`,
	)}`;
	},
};

const tops = {
	pedir: (e) => [['tops', { dim: e.dimension, limit: 50 }]],
	html: (p, [filas], e) => `${p.cabecera('losQueMandan')}
		<div class="ls-det-barra">${chips(p, 'dimension', DIMENSIONES, e.dimension, 'dim')}</div>
		${p.malla(
		p.top('t8', 'ranking', 'ls-v-tops', filas.map((f) => (e.dimension === 'decades' ? { ...f, key: p.t('decada', { d: f.key }) } : f)), { abrir: ABRIR[e.dimension] || '' }),
		p.parrafo('t4', 'comoLeerlo', 'comoLeerloTexto'),
	)}`,
};

const ritmos = {
	pedir: () => [['rhythms']],
	html(p, [d]) {
		const hay = d.clock.some(Boolean);
		const total = suma(d.slots.map((s) => s.plays)) || 1;
		const franjas = d.slots.map((s) => `<div class="ls-franja"><b>${p.esc(p.t(`franja.${s.key}`))}</b>
			<span class="ls-cifra">${Math.round((100 * s.plays) / total)} %</span>
			<span class="ls-rotulo">${p.esc(s.genres.map((g) => g.key).join(' · ') || '—')}</span></div>`).join('');
		return `${p.cabecera('cuandoVes')}${p.malla(
			p.viz('ancha', 'calendario', 'ls-v-calendario', calendarioDe(p, d.calendar, hoyLocal()), { nota: p.t('calendarioNota') }),
			p.reloj('t4', 'tuReloj', 'ls-v-reloj', d.clock),
			p.viz('t8', 'mapaSemana', 'ls-v-calor', hay ? p.G.calor(d.heat) : { dibujo: '' }),
			p.tarjeta('t6', 'queVesACadaHora', hay ? `<div class="ls-franjas">${franjas}</div>` : p.vacio()),
			p.aparatos('t6', 'ls-v-donde', d.devices),
		)}`;
	},
};

const sesiones = {
	pedir: () => [['sessions']],
	html(p, [d]) {
		const hilo = d.thread.length
			? `<ol class="ls-hilo">${d.thread.map((h) => `<li>${h.link ? `<button type="button" class="ls-nudo" data-persona="${p.esc(h.link)}">${p.esc(h.link)}</button>` : ''}${p.cartel(h.ref)}</li>`).join('')}</ol>`
			: p.vacio('sinHilo');
		const dobles = d.doubles.length
			? `<ul class="ls-dobles">${d.doubles.map((x) => `<li><span class="ls-dato">${p.esc(p.fecha(x.at))}</span>${x.titles.map((r) => p.enlace(r)).join('<i>+</i>')}</li>`).join('')}</ul>`
			: p.vacio('sinDobles');
		return `${p.cabecera('comoVes')}${p.malla(
			p.kpi('kpiSesiones', p.cifra(d.count), { clase: 't3' }),
			p.kpi('kpiMinutosSesion', p.cifra(Math.round(d.minutes_median)), { clase: 't3' }),
			p.kpi('kpiTitulosSesion', p.decimal(d.titles_median), { clase: 't3' }),
			p.kpi('kpiDobles', p.cifra(d.double_bills), { clase: 't3' }),
			p.tarjeta('ancha', 'elHilo', hilo, { nota: p.t('elHiloNota') }),
			p.viz('t8', 'maratones', 'ls-v-maratones', p.G.barras(d.marathons.map((m) => ({
				nombre: `${m.title} · ${p.fecha(m.at)}`, valor: m.episodes, extra: p.t('minutosN', { n: Math.round(m.minutes) }),
			})), { unidad: p.t('unidadEpisodios'), titulo: p.t('maratones') }), { vacia: 'sinMaratones' }),
			p.parrafo('t4', 'queEsUnaSesion', 'queEsUnaSesionTexto'),
			p.tarjeta('ancha', 'programasDobles', dobles),
		)}`;
	},
};

const hallazgos = {
	pedir: () => [['findings']],
	html(p, [d]) {
		const meses = d.by_month;
		const hayMeses = meses.some((m) => m.movies + m.series + m.directors > 0);
		const claves = ['day', 'week', 'month', 'season', 'year', 'more'];
		const espera = new Map(d.wait.buckets.map((b) => [b.key, b.n]));
		const pasaporte = d.passport.length
			? `<ul class="ls-sellos">${d.passport.map((s) => `<li><b>${p.esc(s.key)}</b><small>${p.esc(p.fecha(s.at))}</small>${p.enlace(s.ref, p.esc(s.ref.title))}</li>`).join('')}</ul>`
			: p.vacio('sinPasaporte');
		return `${p.cabecera('loNuevoYLoEterno')}${p.malla(
			p.viz('ancha', 'maquinaDelTiempo', 'ls-v-maquina', dispersion(d.machine.filter((x) => x.year).map((x) => ({
				x: x.at, y: x.year, nota: `${x.title} (${x.year}) · ${p.fecha(x.at)}`,
			})), { rotulo: p.t('maquinaDelTiempo'), columnas: [p.t('colTitulo'), p.t('colAnio')], fechaEje: p.mesAnio }), { nota: p.t('maquinaNota'), filas: d.machine.filter((x) => x.year), abrir: 'punto' }),
			p.kpi('kpiNuevos', `${p.cifra(Math.round(d.new_directors_pct))} %`),
			p.viz('t8', 'primerasVeces', 'ls-v-nuevos', hayMeses ? lineas(p, meses, [
				{ nombre: p.t('dim.movies'), color: ACENTO, valores: meses.map((m) => m.movies) },
				{ nombre: p.t('dim.series'), color: SERIES[0], valores: meses.map((m) => m.series) },
				{ nombre: p.t('dim.directors'), color: SERIES[2], valores: meses.map((m) => m.directors) },
			], 'ls-deg-nuevos') : { dibujo: '' }, { nota: p.t('primerasVecesNota') }),
			p.viz('t6', 'deQueDecada', 'ls-v-decadas', columnas(d.decades.map((x) => ({ nombre: x.key, valor: x.plays })), { rotulo: p.t('deQueDecada'), columnas: [p.t('dim.decades'), p.t('colVisionados')], cifra: p.cifra })),
			p.viz('t6', 'laEspera', 'ls-v-espera', columnas(claves.map((k) => ({ nombre: p.t(`espera.${k}`), valor: espera.get(k) || 0 })), { rotulo: p.t('laEspera'), columnas: [p.t('laEspera'), p.t('dim.movies')], cifra: p.cifra }), { nota: p.t('laEsperaNota', { n: Math.round(d.wait.median_days) }) }),
			p.tarjeta('t8', 'pasaporte', pasaporte, { nota: p.t('pasaporteNota') }),
			p.tarjeta('t4', 'almasGemelas', p.lista(d.twins.map((g) => [p.esc(g.name || g.account), p.t('enComun', { n: g.shared, total: g.theirs })]), 'sinGemelas'), { nota: p.t('almasGemelasNota') }),
		)}`;
	},
};

function cobertura(p, clave, dato, id) {
	const { seen, total } = dato;
	const pct = total ? Math.round((100 * seen) / total) : 0;
	return p.viz('t4', clave, id, total ? p.G.donut([
		{ nombre: p.t('visto'), valor: seen, color: ACENTO },
		{ nombre: p.t('sinVer'), valor: total - seen, color: FRIO },
	], { centro: `${pct} %`, subcentro: `${p.cifra(seen)} / ${p.cifra(total)}` }) : { dibujo: '' });
}

const biblioteca = {
	sinPeriodo: true,
	conAviso: 'bibliotecaSinPeriodo',
	pedir: () => [['library']],
	html(p, [d]) {
		const anios = d.years_left;
		const deuda = d.debt;
		return `${p.cabecera('tuVideoteca')}${p.malla(
			`<div class="ls-tarjeta ls-hero"><div class="ls-gran">${anios === null ? '∞' : p.decimal(anios)}</div>
				<div class="ls-unidad">${p.esc(p.t('aniosParaAcabar'))}</div>
				<div class="ls-contexto">${p.esc(p.t('aniosContexto', { pendientes: p.horas(d.pending_hours), ritmo: p.horas(d.pace_hours_year) }))}</div></div>`,
			cobertura(p, 'dim.movies', d.coverage.movies, 'ls-v-cob-pelis'),
			cobertura(p, 'dim.series', d.coverage.series, 'ls-v-cob-series'),
			cobertura(p, 'kpiEpisodios', d.coverage.episodes, 'ls-v-cob-epis'),
			p.viz('t8', 'laDeuda', 'ls-v-deuda', deuda.some((m) => m.pending || m.added) ? lineas(p, deuda, [
				{ nombre: p.t('deudaPendientes'), color: ACENTO, valores: deuda.map((m) => m.pending) },
				{ nombre: p.t('deudaLlegadas'), color: SERIES[0], valores: deuda.map((m) => m.added) },
				{ nombre: p.t('deudaVistas'), color: SERIES[2], valores: deuda.map((m) => m.watched) },
			], 'ls-deg-deuda') : { dibujo: '' }, { nota: p.t('laDeudaNota') }),
			p.tarjeta('t4', 'elPeso', `<p class="ls-rotulo">${p.esc(p.t('espacioSinVer'))}</p><p class="ls-dato-grande">${p.esc(p.tamano(d.pending_bytes))} <small>${p.esc(p.t('deTotal', { total: p.tamano(d.total_bytes) }))}</small></p>
				<p class="ls-rotulo">${p.esc(p.t('enCabeceras'))}</p><p class="ls-dato-grande">${p.esc(p.t('horasN', { h: p.decimal(d.intros.hours) }))}</p>
				<p class="ls-rotulo">${p.esc(p.t('enCreditos'))}</p><p class="ls-dato-grande">${p.esc(p.t('horasN', { h: p.decimal(d.intros.credits_hours) }))}</p>
				<p class="ls-nota">${p.esc(p.t('cabecerasNota'))}</p>`),
			p.viz('t6', 'dondeLoDejas', 'ls-v-abandonos', columnas(d.quits.buckets.map((n, i) => ({ nombre: `${i * 10}–${(i + 1) * 10} %`, valor: n })), { rotulo: p.t('dondeLoDejas'), columnas: [p.t('dondeLoDejas'), p.t('colTitulos')], cifra: p.cifra }), { nota: p.t('dondeLoDejasNota', { n: d.quits.total }) }),
			p.tarjeta('t6', 'aMedioVer', p.lista(d.quit_list.map((q) => [p.enlace(q.ref), `${Math.round(q.percent)} % · ${q.at ? p.fecha(q.at) : '—'}`]))),
			p.tarjeta('t4', 'lasQueVuelven', p.lista(d.rewatched.map((r) => [p.enlace(r.ref), p.t('veces', { n: r.plays })]), 'sinRepetidos')),
			p.tarjeta('t4', 'losOlvidados', p.lista(d.forgotten.map((r) => [p.enlace(r.ref), p.t('desdeFecha', { fecha: p.mesAnio(r.added) })]))),
			p.tarjeta('t4', 'directoresSinEstrenar', p.lista(d.cold_directors.map((c) => [`<button type="button" class="ls-ir" data-persona="${p.esc(c.key)}">${p.esc(c.key)}</button>`, p.t('peliculasN', { n: c.titles })]))),
		)}`;
	},
};

const inspiracion = {
	sinPeriodo: true,
	conAviso: 'bibliotecaSinPeriodo',
	pedir: () => [['ideas']],
	html: (p, [ideas], e) => `${p.cabecera('queVerHoy')}${ideas.length ? htmlIdeas(p, ideas, e) : p.vacio()}`,
};

const anyo = {
	sinFiltros: true,
	pedir: (e) => [['year', { year: e.anyo }]],
	html(p, [d], e) {
		const anios = e.anios.length ? e.anios : [e.anyo];
		return `<div class="ls-portada"><div class="ls-anyo">${e.anyo}</div><p>${p.esc(p.t('tuAnyoEnVideo'))}</p>${chips(p, 'anyo', anios, e.anyo, '')}</div>
		${d.plays ? p.malla(
		p.kpi('kpiVisionados', p.cifra(d.plays), { clase: 't3' }),
		p.kpi('kpiHoras', p.horas(d.hours), { clase: 't3' }),
		p.kpi('kpiPeliculas', p.cifra(d.movies), { clase: 't3' }),
		p.kpi('kpiSeries', p.cifra(d.series), { clase: 't3' }),
		p.viz('ancha', 'calendario', 'ls-v-w-calendario', calendarioDe(p, d.calendar, `${e.anyo}-12-31` < hoyLocal() ? `${e.anyo}-12-31` : hoyLocal())),
		`<div class="ls-tarjeta ancha"><h3>${p.esc(p.t('losHitos'))}</h3><div class="ls-hitos">${[
			['primeroDelAnyo', d.first && { html: p.enlace(d.first.ref), pie: p.fecha(d.first.at) }],
			['ultimoDelAnyo', d.last && { html: p.enlace(d.last.ref), pie: p.fecha(d.last.at) }],
			['sesionMasLarga', d.longest && { html: p.esc(d.longest.titles.slice(0, 3).join(', ')), pie: `${p.fecha(d.longest.at)} · ${p.t('horasN', { h: p.decimal(d.longest.minutes / 60) })}` }],
			['laMasAntigua', d.oldest && { html: p.enlace(d.oldest), pie: String(d.oldest.year || '') }],
		].map(([clave, h]) => `<div><p class="ls-rotulo">${p.esc(p.t(clave))}</p><p class="ls-dato-grande">${h ? `${h.html}<br><small>${p.esc(h.pie)}</small>` : '—'}</p></div>`).join('')}</div></div>`,
		p.top('t6', 'peliculasDelAnyo', 'ls-v-w-pelis', d.top_movies, { abrir: 'titulo' }),
		p.top('t6', 'seriesDelAnyo', 'ls-v-w-series', d.top_series, { abrir: 'titulo' }),
		p.top('t6', 'directoresDelAnyo', 'ls-v-w-dire', d.top_directors, { abrir: 'persona' }),
		p.top('t6', 'actoresDelAnyo', 'ls-v-w-act', d.top_actors, { abrir: 'persona' }),
		p.top('t4', 'generosDelAnyo', 'ls-v-w-gen', d.top_genres),
		p.top('t4', 'paisesDelAnyo', 'ls-v-w-pais', d.top_countries),
		p.reloj('t4', 'tuRelojDelAnyo', 'ls-v-w-reloj', d.clock),
	) : p.vacio('anyoSinHistoria')}`;
	},
};

export const PINTORES = { resumen, detalle, tops, ritmos, sesiones, hallazgos, biblioteca, inspiracion, anyo };

// La barra de filtros, común a todas las secciones menos «Tu año».
export function barraFiltros(p, seccion, e, info) {
	const def = PINTORES[seccion];
	if (def.sinFiltros) return '';
	const opciones = (todas, filas, elegida) => `<option value="">${p.esc(p.t(todas))}</option>${filas.map((f) => (
		`<option value="${p.esc(f.id)}"${f.id === elegida ? ' selected' : ''}>${p.esc(f.name || p.t('cuentaSinNombre'))}</option>`)).join('')}`;
	const izquierda = def.conAviso ? `<span class="ls-ultimo">${p.esc(p.t(def.conAviso))}</span>`
		: def.sinPeriodo ? '' : chips(p, 'periodo', PERIODOS, e.periodo, 'periodo');
	return `<div class="ls-filtros">${izquierda}
		<div class="ls-grupo"><select data-filtro="biblioteca" aria-label="${p.esc(p.t('filtroBiblioteca'))}">${opciones('todasLasBibliotecas', info.libraries, e.biblioteca)}</select></div>
		<div class="ls-grupo"><select data-filtro="cuenta" aria-label="${p.esc(p.t('filtroCuenta'))}">${opciones('todasLasCuentas', info.accounts, e.cuenta)}</select></div>
		<div class="ls-sync"><span class="ls-ultimo">${info.read_at ? p.esc(p.t('leidoA', { hora: p.hora(info.read_at) })) : ''}</span></div></div>`;
}

// La ficha de una persona, dentro del diálogo.
export function htmlPersona(p, d) {
	const vistas = d.films.filter((f) => f.seen);
	const faltan = d.films.filter((f) => !f.seen);
	const lista = (filas, dato) => p.lista(filas.map((f) => [`${p.enlace(f.ref)}${f.ref.year ? ` <small>${f.ref.year}</small>` : ''}`, dato(f)]));
	return `<p class="ls-generos">${p.esc(d.roles.map((r) => p.t(`oficio.${r}`)).join(' · '))}</p>
		${d.first ? `<p class="ls-generos">${p.esc(p.t('primeraVez', { fecha: p.fecha(d.first) }))}</p>` : ''}
		${p.malla(
		p.kpi('kpiVisionados', p.cifra(d.plays)),
		p.kpi('kpiHoras', p.horas(d.hours)),
		p.kpi('kpiVistasDeCasa', `${p.cifra(d.seen)} / ${p.cifra(d.total)}`),
	)}
		<h5>${p.esc(p.t('porMeses'))}</h5><div class="ls-viz">${d.by_month.length > 1 ? p.G.linea(d.by_month.map((m) => p.etiqueta(m.key)), [{ nombre: p.t('kpiVisionados'), color: ACENTO, valores: d.by_month.map((m) => m.plays) }], { alto: 150, id: 'ls-deg-persona' }).dibujo : p.vacio()}</div>
		${faltan.length ? `<h5>${p.esc(p.t('teFaltan'))}</h5>${lista(faltan, (f) => (f.rating ? `★ ${p.decimal(f.rating)}` : ''))}` : ''}
		${vistas.length ? `<h5>${p.esc(p.t('yaVistas'))}</h5>${lista(vistas, (f) => (f.plays ? p.t('veces', { n: f.plays }) : ''))}` : ''}`;
}
