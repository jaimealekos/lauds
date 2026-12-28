// Formato de números, tamaños, duraciones, fechas y tiempos relativos con Intl.
const UNIDADES = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
const PASO = 1024;
const LOCALE_POR_DEFECTO = 'es-ES';

function valorInvalido(nombre, valor) {
	console.error(`formato.js: ${nombre} recibió un valor no válido:`, valor);
	return '—';
}

function esNulo(valor) {
	return valor === null || valor === undefined;
}

function crearFormateadores(idioma, opciones = {}) {
	const locale = idioma || LOCALE_POR_DEFECTO;
	const numeroEntero = new Intl.NumberFormat(locale, { maximumFractionDigits: 0, useGrouping: true });
	const numeroDecimal = new Intl.NumberFormat(locale, { maximumFractionDigits: 1, useGrouping: true });
	const fechaBase = new Intl.DateTimeFormat(locale, {
		day: '2-digit',
		month: '2-digit',
		year: 'numeric',
		timeZone: 'UTC',
	});
	let relativo = null;
	try {
		relativo = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' });
	} catch {
		relativo = null;
	}

	const valorNumerico = (nombre, valor) => {
		if (esNulo(valor)) return null;
		const numero = Number(valor);
		if (!Number.isFinite(numero)) return valorInvalido(nombre, valor);
		return numero;
	};

	const cifra = (valor) => {
		const numero = valorNumerico('formatearCifra', valor);
		if (numero === null) return '';
		if (typeof numero === 'string') return numero;
		return numeroEntero.format(numero);
	};

	const tamano = (bytes) => {
		let valor = valorNumerico('formatearTamano', bytes);
		if (valor === null) return '';
		if (typeof valor === 'string') return valor;
		if (valor < 0) valor = 0;
		let unidad = 0;
		while (valor >= PASO && unidad < UNIDADES.length - 1) {
			valor /= PASO;
			unidad++;
		}
		if (unidad === 0) return `${cifra(Math.round(valor))} B`;
		return `${numeroDecimal.format(valor)} ${UNIDADES[unidad]}`;
	};

	const duracion = (ms) => {
		const milisegundos = valorNumerico('formatearDuracion', ms);
		if (milisegundos === null) return '';
		if (typeof milisegundos === 'string') return milisegundos;
		if (milisegundos < 0) return valorInvalido('formatearDuracion', ms);
		const minutos = Math.floor(milisegundos / 60000);
		const horas = Math.floor(minutos / 60);
		const resto = minutos % 60;
		if (horas === 0) return `${numeroEntero.format(resto)} min`;
		if (resto === 0) return `${numeroEntero.format(horas)} h`;
		return `${numeroEntero.format(horas)} h ${numeroEntero.format(resto)} min`;
	};

	const aFecha = (valor, nombre) => {
		if (esNulo(valor)) return null;
		if (valor instanceof Date) {
			if (Number.isNaN(valor.getTime())) return valorInvalido(nombre, valor);
			return valor;
		}
		if (typeof valor === 'number') {
			if (!Number.isFinite(valor)) return valorInvalido(nombre, valor);
			// Los segundos de Unix son la unidad habitual en el catálogo.
			const milisegundos = Math.abs(valor) < 1e12 ? valor * 1000 : valor;
			return new Date(milisegundos);
		}
		const fecha = new Date(valor);
		if (Number.isNaN(fecha.getTime())) return valorInvalido(nombre, valor);
		return fecha;
	};

	const fecha = (d, opcionesFecha) => {
		if (esNulo(d)) return '';
		const objeto = aFecha(d, 'formatearFecha');
		if (!(objeto instanceof Date)) return objeto;
		const formato = opcionesFecha
			? new Intl.DateTimeFormat(locale, { timeZone: 'UTC', ...opcionesFecha })
			: fechaBase;
		return formato.format(objeto).replaceAll('/', '-');
	};

	const numero = (n) => {
		const valor = valorNumerico('formatearNumero', n);
		if (valor === null) return '';
		if (typeof valor === 'string') return valor;
		return numeroDecimal.format(valor);
	};

	const relativa = (d, referencia = opciones.ahora) => {
		if (esNulo(d)) return '';
		const objeto = aFecha(d, 'formatearRelativa');
		if (!(objeto instanceof Date)) return objeto;
		const ahora = referencia === undefined
			? Date.now()
			: (referencia instanceof Date ? referencia.getTime() : Number(referencia));
		if (!Number.isFinite(ahora)) return valorInvalido('formatearRelativa', referencia);
		const segundos = Math.round((objeto.getTime() - ahora) / 1000);
		const abs = Math.abs(segundos);
		let unidad = 'second';
		let cantidad = segundos;
		if (abs >= 31536000) {
			unidad = 'year';
			cantidad = Math.round(segundos / 31536000);
		} else if (abs >= 2592000) {
			unidad = 'month';
			cantidad = Math.round(segundos / 2592000);
		} else if (abs >= 86400) {
			unidad = 'day';
			cantidad = Math.round(segundos / 86400);
		} else if (abs >= 3600) {
			unidad = 'hour';
			cantidad = Math.round(segundos / 3600);
		} else if (abs >= 60) {
			unidad = 'minute';
			cantidad = Math.round(segundos / 60);
		}
		if (relativo) return relativo.format(cantidad, unidad);
		return `${cantidad} ${unidad}`;
	};

	return {
		idioma: locale,
		fecha,
		numero,
		cifra,
		tamano,
		duracion,
		relativa,
		// Alias en castellano que usa el armazón.
		formatearCifra: cifra,
		formatearTamano: tamano,
		formatearDuracion: duracion,
		formatearFecha: fecha,
	};
}

export function crearFormato(idioma = LOCALE_POR_DEFECTO, opciones = {}) {
	return crearFormateadores(idioma, opciones);
}

const porDefecto = crearFormateadores(LOCALE_POR_DEFECTO);

// Devuelve el formateador del contexto de la vista; si no lo trae, lo crea
// con su idioma (y el de por defecto cuando tampoco lo hay).
export function formatoDe(ctx) {
	if (ctx && ctx.formato) return ctx.formato;
	return crearFormato(ctx && ctx.idioma);
}

function formateadorPara(formato) {
	if (!formato) return porDefecto;
	if (typeof formato === 'string') return crearFormato(formato);
	if (typeof formato.cifra === 'function') return formato;
	return crearFormato(formato.idioma);
}

export function formatearCifra(cifra, formato) {
	return formateadorPara(formato).cifra(cifra);
}

export function formatearTamano(bytes, formato) {
	return formateadorPara(formato).tamano(bytes);
}

export function formatearDuracion(ms, formato) {
	return formateadorPara(formato).duracion(ms);
}

export function formatearFecha(segundos, formato) {
	return formateadorPara(formato).fecha(segundos);
}
