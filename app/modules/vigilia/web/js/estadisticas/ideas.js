// Las tarjetas de «Inspiración»: qué ver a continuación, según lo ya visto.
export const TANDA_IDEAS = 12;

const persona = (p, nombre) => `<button type="button" class="ls-ir" data-persona="${p.esc(nombre)}">${p.esc(nombre)}</button>`;
const conFaltan = (p, html, i) => `${html}${i.detail.length ? `<small>${p.esc(i.detail.join(' · '))}</small>` : ''}`;
const nota = (p, i) => `★ ${p.decimal(i.n / 10)}`;

// Por tipo: lo que va a la izquierda (HTML) y el dato de la derecha (texto).
const FILAS = {
	director: [(p, i) => conFaltan(p, persona(p, i.key), i), (p, i) => p.t('vistasDe', { n: i.n, total: i.total })],
	actor: [(p, i) => conFaltan(p, persona(p, i.key), i), (p, i) => p.t('vistasDe', { n: i.n, total: i.total })],
	finish: [(p, i) => p.enlace(i.ref), (p, i) => p.t('faltanEpisodios', { n: i.n, h: p.decimal(i.minutes / 60) })],
	dropped: [(p, i) => p.enlace(i.ref), (p, i) => p.t('dejadaEn', { n: i.n, total: i.total, fecha: p.mesAnio(i.at) })],
	tonight: [(p, i) => p.enlace(i.ref), (p, i) => `${p.t('minutosN', { n: Math.round(i.minutes) })} · ${nota(p, i)}`],
	gems: [(p, i) => p.enlace(i.ref), nota],
	again: [(p, i) => p.enlace(i.ref), (p, i) => p.mesAnio(i.at)],
	today: [(p, i) => p.enlace(i.ref), (p, i) => p.fecha(i.at)],
	birthday: [(p, i) => p.enlace(i.ref), (p, i) => p.t('cumple', { n: i.n })],
	saga: [(p, i) => conFaltan(p, p.esc(i.key), i), (p, i) => p.t('vistasDe', { n: i.n, total: i.total })],
	blind: [(p, i) => p.esc(i.key), (p, i) => p.t('vistasDe', { n: i.n, total: i.total })],
	neighbours: [(p, i) => p.enlace(i.ref), (p, i) => i.detail.join(', ')],
};

export function filasIdea(p, idea, desde, hasta) {
	const [izquierda, derecha] = FILAS[idea.type];
	return idea.items.slice(desde, hasta).map((i) => (
		`<li><span>${izquierda(p, i)}</span><span class="ls-dato">${p.esc(derecha(p, i))}</span></li>`
	)).join('');
}

export function rotuloMas(p, pintadas, total) {
	return p.t('mostrarMas', { n: Math.min(TANDA_IDEAS, total - pintadas), pintadas: p.cifra(pintadas), total: p.cifra(total) });
}

// `e.ideas` guarda lo pintado de cada tarjeta, para que «Mostrar más» siga sin pedir nada.
export function htmlIdeas(p, ideas, e) {
	const conocidas = ideas.filter((idea) => FILAS[idea.type]);
	e.ideas = new Map(conocidas.map((idea) => [idea.type, { idea, pintadas: Math.min(TANDA_IDEAS, idea.items.length) }]));
	return `<div class="ls-inspiracion">${conocidas.map((idea) => {
		const { pintadas } = e.ideas.get(idea.type);
		const quedan = idea.items.length - pintadas;
		return `<article class="ls-insp" data-idea="${idea.type}"><h4>${p.esc(p.t(`idea.${idea.type}`))}</h4>
			<p class="ls-parrafo">${p.esc(p.t(`idea.${idea.type}Texto`))}</p>
			<div class="ls-lista-caja"><ul class="ls-lista">${filasIdea(p, idea, 0, pintadas)}</ul></div>
			${quedan > 0 ? `<button type="button" class="ls-mas" data-mas-ideas="${idea.type}">${p.esc(rotuloMas(p, pintadas, idea.items.length))}</button>` : ''}</article>`;
	}).join('')}</div>`;
}
