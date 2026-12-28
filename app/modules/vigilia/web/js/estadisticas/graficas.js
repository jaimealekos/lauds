// Gráficas propias de las estadísticas de vídeo, con el trazo de las del núcleo
// (/js/graficas.js): cada una devuelve { dibujo, tabla }, y sin datos, dibujo ''.
import { ACENTO, VACIO, acentoAl, esc, pasoBonito } from '/js/graficas.js';

const DIA_MS = 86400000;
const ANCHO = 720;
// Las columnas van en tarjetas de media fila: más estrechas, para que la letra se lea.
const ANCHO_COLUMNAS = 460;
// Un mes que asoma menos de estas semanas no lleva rótulo: pisaría el siguiente.
const SEMANAS_ROTULO = 3;

const hueco = (columnas) => ({ dibujo: '', tabla: { columnas, filas: [] } });
const fechaUtc = (dia) => Date.parse(`${dia}T00:00:00Z`);
const diaDe = (ms) => new Date(ms).toISOString().slice(0, 10);
const lunesDe = (ms) => ms - ((new Date(ms).getUTCDay() + 6) % 7) * DIA_MS;

// Un cuadro por día, semanas en columnas y lunes arriba. `dias`: [{dia, valor, nota}].
export function calendario(dias, { hasta, rotulo, columnas, mes, diaSemana }) {
	if (!dias.length) return hueco(columnas);
	const porDia = new Map(dias.map((d) => [d.dia, d]));
	const fin = fechaUtc(hasta);
	const inicio = lunesDe(Math.max(fechaUtc(dias[0].dia), fin - 364 * DIA_MS));
	const semanas = Math.floor((fin - inicio) / (7 * DIA_MS)) + 1;
	const margen = { izq: 34, arriba: 18 };
	const paso = Math.min(20, (ANCHO - margen.izq) / semanas);
	const tope = Math.max(...dias.map((d) => d.valor)) || 1;
	let cuadros = '';
	let ejes = '';
	let mesPrevio = -1;
	for (let s = 0; s < semanas; s++) {
		const lunes = inicio + s * 7 * DIA_MS;
		const numeroMes = new Date(lunes).getUTCMonth();
		const x = margen.izq + s * paso;
		if (numeroMes !== mesPrevio && x < ANCHO - 24) {
			const siguiente = new Date(lunes + (SEMANAS_ROTULO - 1) * 7 * DIA_MS).getUTCMonth();
			if (siguiente === numeroMes) ejes += `<text x="${x}" y="10" class="ls-eje">${esc(mes(lunes))}</text>`;
			mesPrevio = numeroMes;
		}
		for (let d = 0; d < 7; d++) {
			const ms = lunes + d * DIA_MS;
			if (ms > fin) break;
			const dato = porDia.get(diaDe(ms));
			const relleno = dato && dato.valor
				? acentoAl(0.18 + 0.8 * (dato.valor / tope) ** 0.6)
				: `fill="${VACIO}"`;
			cuadros += `<rect x="${(x + 1).toFixed(1)}" y="${(margen.arriba + d * paso + 1).toFixed(1)}" width="${(paso - 2).toFixed(1)}" height="${(paso - 2).toFixed(1)}" rx="2" ${relleno}>`
				+ `${dato ? `<title>${esc(dato.nota)}</title>` : ''}</rect>`;
		}
	}
	for (const d of [0, 2, 4, 6]) {
		ejes += `<text x="${margen.izq - 7}" y="${(margen.arriba + (d + 0.5) * paso + 3).toFixed(1)}" text-anchor="end" class="ls-eje">${esc(diaSemana(d))}</text>`;
	}
	return {
		dibujo: `<svg viewBox="0 0 ${ANCHO} ${Math.ceil(margen.arriba + 7 * paso + 4)}" role="img" aria-label="${esc(rotulo)}">${ejes}${cuadros}</svg>`,
		tabla: { columnas, filas: dias.map((d) => [d.dia, d.nota]) },
	};
}

// La máquina del tiempo: cuándo se vio (horizontal) frente al año de la película (vertical).
// `puntos`: [{x: segundos, y: año, nota}].
export function dispersion(puntos, { rotulo, columnas, fechaEje }) {
	if (!puntos.length) return hueco(columnas);
	const alto = 300;
	const m = { t: 12, r: 14, b: 26, l: 40 };
	const xs = puntos.map((p) => p.x);
	const ys = puntos.map((p) => p.y);
	const x0 = Math.min(...xs);
	const x1 = Math.max(...xs);
	const y0 = Math.floor(Math.min(...ys) / 10) * 10;
	const y1 = Math.max(y0 + 10, Math.ceil(Math.max(...ys) / 10) * 10);
	const px = (x) => (x1 === x0 ? ANCHO / 2 : m.l + ((ANCHO - m.l - m.r) * (x - x0)) / (x1 - x0));
	const py = (y) => m.t + (alto - m.t - m.b) * (1 - (y - y0) / (y1 - y0));
	const salto = Math.max(10, Math.ceil((y1 - y0) / 60) * 10);
	let ejes = '';
	for (let y = y0; y <= y1; y += salto) {
		ejes += `<line x1="${m.l}" x2="${ANCHO - m.r}" y1="${py(y).toFixed(1)}" y2="${py(y).toFixed(1)}" class="ls-eje"/>`
			+ `<text x="${m.l - 6}" y="${(py(y) + 3).toFixed(1)}" text-anchor="end" class="ls-eje">${y}</text>`;
	}
	const marcas = x1 === x0 ? 0 : 5;
	for (let i = 0; i <= marcas; i++) {
		const x = marcas ? x0 + ((x1 - x0) * i) / marcas : x0;
		const ancla = i === 0 && marcas ? 'start' : i === marcas && marcas ? 'end' : 'middle';
		ejes += `<text x="${px(x).toFixed(1)}" y="${alto - 8}" text-anchor="${ancla}" class="ls-eje">${esc(fechaEje(x))}</text>`;
	}
	const marcasPuntos = puntos.map((p, i) => (
		`<circle class="ls-punto" data-i="${i}" cx="${px(p.x).toFixed(1)}" cy="${py(p.y).toFixed(1)}" r="4" fill="${ACENTO}"><title>${esc(p.nota)}</title></circle>`
	)).join('');
	return {
		dibujo: `<svg viewBox="0 0 ${ANCHO} ${alto}" role="img" aria-label="${esc(rotulo)}">${ejes}${marcasPuntos}</svg>`,
		tabla: { columnas, filas: puntos.map((p) => [p.nota, String(p.y)]) },
	};
}

// Columnas verticales con su cifra encima. `filas`: [{nombre, valor}].
export function columnas(filas, { rotulo, columnas: cabecera, cifra }) {
	if (!filas.some((f) => f.valor > 0)) return hueco(cabecera);
	const alto = 210;
	const m = { t: 22, r: 6, b: 26, l: 6 };
	const paso = (ANCHO_COLUMNAS - m.l - m.r) / filas.length;
	const maximo = Math.max(...filas.map((f) => f.valor));
	const techo = Math.ceil(maximo / pasoBonito(maximo)) * pasoBonito(maximo);
	const suelo = alto - m.b;
	const dibujos = filas.map((f, i) => {
		const h = Math.max(f.valor ? 3 : 1, ((suelo - m.t) * f.valor) / techo);
		const x = m.l + i * paso;
		const centro = (x + paso / 2).toFixed(1);
		return `<rect x="${(x + paso * 0.14).toFixed(1)}" y="${(suelo - h).toFixed(1)}" width="${(paso * 0.72).toFixed(1)}" height="${h.toFixed(1)}" rx="2" fill="${f.valor ? ACENTO : VACIO}" opacity="0.88"/>`
			+ (f.valor ? `<text x="${centro}" y="${(suelo - h - 6).toFixed(1)}" text-anchor="middle" class="ls-eje">${esc(cifra(f.valor))}</text>` : '')
			+ `<text x="${centro}" y="${alto - 8}" text-anchor="middle" class="ls-eje">${esc(f.nombre)}</text>`;
	}).join('');
	return {
		dibujo: `<svg viewBox="0 0 ${ANCHO_COLUMNAS} ${alto}" role="img" aria-label="${esc(rotulo)}">${dibujos}</svg>`,
		tabla: { columnas: cabecera, filas: filas.map((f) => [f.nombre, cifra(f.valor)]) },
	};
}
