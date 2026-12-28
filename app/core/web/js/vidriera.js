// La vidriera de la marca: un botón sobre el arco del título que abre «Acerca de».
// Al pasar por encima amanece tras los vanos; el movimiento está en css/vidriera.css.
// El dibujo usa las coordenadas de marca/titulo.svg (arco: 96 × 118,28 desde 16, 3,72).

const VANOS = 'M43 50.56L46.8 55.03L49.09 58.12L50.8 62.92L51.12 66.24L50.38 70.04L53.65 71.43L56.11 74.31L57 78V110H29V78L29.89 74.31L32.35 71.43L35.62 70.04L34.88 66.24L35.2 62.92L36.91 58.12L39.2 55.03Z'
	+ 'M85 50.56L88.8 55.03L91.09 58.12L92.8 62.92L93.12 66.24L92.38 70.04L95.65 71.43L98.11 74.31L99 78V110H71V78L71.89 74.31L74.35 71.43L77.62 70.04L76.88 66.24L77.2 62.92L78.91 58.12L81.2 55.03Z';
const CRUZ = 'M59 13H69V24H81V34H69V64H59V34H47V24H59Z';
const ARCO = 'M17.5 122V73A72.5 72.5 0 0 1 64 5.3A72.5 72.5 0 0 1 110.5 73V122';
const PLOMOS = 'M22 118V78A58 58 0 0 1 106 78V118M22 104.9A44 44 0 0 1 106 104.9M34 118A30 30 0 0 1 94 118';

const RAYOS = 16;

function rayos() {
	let trazo = '';
	for (let i = 0; i < RAYOS; i++) {
		const punto = (giro, radio) => {
			const angulo = ((i + giro) / RAYOS) * 2 * Math.PI;
			return `${(64 + Math.cos(angulo) * radio).toFixed(1)} ${(112 + Math.sin(angulo) * radio).toFixed(1)}`;
		};
		trazo += `M64 112L${punto(-.2, 90)}L${punto(.2, 90)}Z`;
	}
	return trazo;
}

const degradado = (id, paradas) => `<linearGradient id="${id}" x1="0" y1="0" x2="0" y2="1">${
	paradas.map(([sitio, color]) => `<stop offset="${sitio}" stop-color="${color}"/>`).join('')}</linearGradient>`;

const CIELO = 'x="22" y="44" width="84" height="74"';

// La ventana de carga de la app lleva una copia exacta en escritorio/amanecer.svg.
export const AMANECER = `<svg class="amanecer" viewBox="16 3.72 96 118.28" aria-hidden="true"><defs>
	<clipPath id="amanecer-vanos"><path d="${VANOS}"/></clipPath>
	${degradado('amanecer-noche', [[0, '#0b1230'], [.7, '#1d2358'], [1, '#3a2a6b']])}
	${degradado('amanecer-alba', [[0, '#2b3a8c'], [.45, '#8a4fa8'], [.75, '#e0607a'], [1, '#f79a5c']])}
	${degradado('amanecer-dia', [[0, '#4a8df0'], [.4, '#8fb8f2'], [.66, '#ffc98a'], [1, '#ffe39a']])}
	<radialGradient id="amanecer-halo"><stop offset="0" stop-color="#fff6d8"/><stop offset=".45" stop-color="#ffd877" stop-opacity=".75"/><stop offset="1" stop-color="#ffb24d" stop-opacity="0"/></radialGradient>
	</defs>
	<g clip-path="url(#amanecer-vanos)">
		<rect ${CIELO} fill="url(#amanecer-noche)"/>
		<rect class="am-alba" ${CIELO} fill="url(#amanecer-alba)"/>
		<rect class="am-dia" ${CIELO} fill="url(#amanecer-dia)"/>
		<g class="am-estrellas" fill="#fff"><circle cx="43" cy="60" r="1.5"/><circle cx="36" cy="80" r="1.1"/><circle cx="51" cy="88" r="1.2"/><circle cx="85" cy="63" r="1.2"/><circle cx="77" cy="82" r="1.5"/><circle cx="93" cy="90" r="1.1"/></g>
		<path class="am-rayos" fill="#fff3c9" d="${rayos()}"/>
		<g class="am-sol"><circle class="am-halo" cx="64" cy="112" r="50" fill="url(#amanecer-halo)"/><circle cx="64" cy="112" r="23" fill="#fff8e2"/></g>
		<path d="${PLOMOS}" fill="none" stroke="var(--marca-plomo)" stroke-width="2.2" stroke-opacity=".75"/>
	</g>
	<path class="am-cruz" fill="#ffefb8" d="${CRUZ}"/>
	<path class="am-destello" d="${ARCO}" pathLength="1" fill="none" stroke="#fff" stroke-width="3" stroke-linecap="round"/>
</svg>`;

export function montarVidriera(documento, { etiqueta, alPulsar }) {
	const titulo = documento.querySelector('.titulo-app');
	if (!titulo) return null;
	const boton = documento.createElement('button');
	boton.type = 'button';
	boton.className = 'vidriera';
	boton.setAttribute('aria-label', etiqueta);
	boton.setAttribute('aria-haspopup', 'dialog');
	boton.innerHTML = AMANECER;
	boton.addEventListener('click', () => alPulsar(boton));
	titulo.appendChild(boton);
	return boton;
}
