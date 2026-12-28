// Textos de la interfaz: claves por idioma, marcadores, plurales y respaldo.

// Sustituye los marcadores {nombre} del texto con los parámetros recibidos.
function sustituir(texto, parametros) {
	if (!parametros || typeof parametros !== 'object') return texto;
	return String(texto).replace(/\{([A-Za-z0-9_]+)\}/g, (completo, nombre) => {
		if (!Object.prototype.hasOwnProperty.call(parametros, nombre)) return completo;
		const valor = parametros[nombre];
		return valor === null || valor === undefined ? '' : String(valor);
	});
}

// Elige la forma del plural con Intl.PluralRules; si falta esa forma, usa «other».
function elegirPlural(valor, numero, idioma) {
	if (!valor || typeof valor !== 'object' || Array.isArray(valor)) return valor;
	let forma = 'other';
	try {
		forma = new Intl.PluralRules(idioma).select(numero);
	} catch {
		forma = 'other';
	}
	if (typeof valor[forma] === 'string') return valor[forma];
	if (typeof valor.other === 'string') return valor.other;
	return '';
}

export class Textos {
	constructor(opciones = {}) {
		this.idioma = opciones.idioma || 'es';
		this.textos = opciones.textos || {};
		this.ingles = opciones.ingles || {};
		this.avisar = opciones.avisar || ((...argumentos) => console.warn(...argumentos));
		this._avisadas = new Set();
	}

	fijarIdioma(idioma, { textos, ingles } = {}) {
		if (idioma) this.idioma = idioma;
		if (textos) this.textos = textos;
		if (ingles) this.ingles = ingles;
	}

	fijarTextos({ textos, ingles } = {}) {
		if (textos) this.textos = textos;
		if (ingles) this.ingles = ingles;
	}

	tiene(clave) {
		const nombre = String(clave);
		return Boolean(
			(this.textos && Object.prototype.hasOwnProperty.call(this.textos, nombre))
			|| (this.ingles && Object.prototype.hasOwnProperty.call(this.ingles, nombre)),
		);
	}

	_textoDe(mapa, clave, parametros) {
		const valor = mapa ? mapa[clave] : undefined;
		if (valor === null || valor === undefined) return undefined;
		const conNumero = parametros && typeof parametros.n === 'number';
		const texto = conNumero ? elegirPlural(valor, parametros.n, this.idioma) : valor;
		if (typeof texto !== 'string') return undefined;
		return sustituir(texto, parametros);
	}

	t(clave, parametros = {}) {
		const nombre = String(clave);
		const propio = this._textoDe(this.textos, nombre, parametros);
		if (propio !== undefined) return propio;
		if (!this._avisadas.has(nombre)) {
			this._avisadas.add(nombre);
			this.avisar(`Falta el texto de la clave "${nombre}" en el idioma "${this.idioma}".`);
		}
		if (this.idioma !== 'en') {
			const ingles = this._textoDe(this.ingles, nombre, parametros);
			if (ingles !== undefined) return ingles;
		}
		return nombre;
	}
}

export function crearTextos(opciones = {}) {
	return new Textos(opciones);
}
