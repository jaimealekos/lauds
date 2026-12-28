// Ajustes del armazón: apariencia (se aplica al momento) e idioma de la interfaz.
import { APARIENCIAS, elegirApariencia, leerApariencia } from '/js/apariencia.js';
import { crearElemento } from '/js/vistas/comun.js';

function selectorApariencia(ctx, documento, ventana) {
	const grupo = crearElemento(documento, 'fieldset', 'ajustes-apariencia');
	grupo.appendChild(crearElemento(documento, 'legend', 'ajustes-etiqueta', ctx.t('core.ajustes.apariencia')));
	const actual = leerApariencia(ventana);
	for (const apariencia of APARIENCIAS) {
		const etiqueta = crearElemento(documento, 'label', 'ajustes-opcion');
		const radio = crearElemento(documento, 'input');
		radio.type = 'radio';
		radio.name = 'apariencia';
		radio.value = apariencia;
		radio.checked = apariencia === actual;
		radio.addEventListener('change', () => elegirApariencia(apariencia, ventana));
		etiqueta.append(radio, crearElemento(documento, 'span', '', ctx.t(`core.ajustes.apariencia.${apariencia}`)));
		grupo.appendChild(etiqueta);
	}
	return grupo;
}

function mensajeDe(error, ctx) {
	const codigo = error && error.cuerpo && error.cuerpo.code;
	if (codigo && ctx && typeof ctx.t === 'function') {
		const clave = `errores.${codigo}`;
		const tiene = ctx.textos && typeof ctx.textos.tiene === 'function'
			? ctx.textos.tiene(clave)
			: true;
		if (tiene) return ctx.t(clave);
	}
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function etiquetaIdioma(idioma, ctx) {
	const nombre = idioma.name || idioma.nombre || idioma.code;
	const completo = idioma.complete ?? idioma.completo ?? idioma.Complete;
	const numero = Number(completo);
	if (!Number.isFinite(numero) || numero >= 1) return nombre;
	const porcentaje = Math.round(numero * 100);
	return `${nombre} (${ctx.t('core.ajustes.incompleto', { porcentaje })})`;
}

export function montarAjustes(opciones = {}) {
	const ctx = opciones.ctx || {};
	const contenedor = opciones.contenedor;
	const documento = ctx.documento || globalThis.document;
	const raiz = crearElemento(documento, 'div', 'ajustes');
	const cabecera = crearElemento(documento, 'header', 'bib-cab');
	cabecera.appendChild(crearElemento(documento, 'h1', 'titulo-vista', ctx.t('core.ajustes.titulo')));
	raiz.appendChild(cabecera);

	raiz.appendChild(selectorApariencia(ctx, documento, ctx.ventana || globalThis));

	const formulario = crearElemento(documento, 'form', 'ajustes-form');
	const etiqueta = crearElemento(documento, 'label', 'ajustes-etiqueta', ctx.t('core.ajustes.idioma'));
	etiqueta.setAttribute('for', 'ajuste-idioma');
	const selector = crearElemento(documento, 'select', 'ajustes-selector');
	selector.id = 'ajuste-idioma';
	selector.name = 'idioma';
	const idiomas = Array.isArray(ctx.idiomas) ? ctx.idiomas : [];
	const actual = ctx.idioma || '';
	for (const idioma of idiomas) {
		if (!idioma || !idioma.code) continue;
		const opcion = documento.createElement('option');
		opcion.value = idioma.code;
		opcion.textContent = etiquetaIdioma(idioma, ctx);
		if (idioma.code === actual) opcion.selected = true;
		selector.appendChild(opcion);
	}
	const acciones = crearElemento(documento, 'div', 'ajustes-acciones');
	const guardar = crearElemento(documento, 'button', 'btn primary', ctx.t('core.ajustes.guardar'));
	guardar.type = 'submit';
	const estado = crearElemento(documento, 'p', 'ajustes-estado');
	acciones.appendChild(guardar);
	const error = crearElemento(documento, 'p', 'error-accion');
	error.hidden = true;
	formulario.append(etiqueta, selector, acciones, estado, error);
	raiz.appendChild(formulario);

	let modulos = null;
	if (ctx.huecos && typeof ctx.huecos.pintar === 'function') {
		modulos = crearElemento(documento, 'div', 'ajustes-modulos');
		raiz.appendChild(modulos);
		ctx.huecos.pintar('ajustes.secciones', modulos, {});
	}

	let guardando = false;
	const alEnviar = async (evento) => {
		if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
		if (guardando) return;
		const codigo = selector.value;
		guardando = true;
		guardar.disabled = true;
		error.hidden = true;
		error.textContent = '';
		estado.textContent = ctx.t('core.ajustes.guardando');
		try {
			await ctx.api.peticion('/api/core/settings', {
				metodo: 'PUT',
				cuerpo: { language: codigo },
			});
			if (typeof ctx.cambiarIdioma === 'function') await ctx.cambiarIdioma(codigo);
			guardando = false;
			// Tras cambiar de idioma la vista se vuelve a montar: esta raíz ya no está en la página.
			if (raiz.isConnected) {
				guardar.disabled = false;
				estado.textContent = ctx.t('core.ajustes.guardado');
			}
			if (typeof ctx.tostar === 'function') ctx.tostar(ctx.t('core.ajustes.guardado'), false);
		} catch (fallo) {
			guardando = false;
			if (!raiz.isConnected) return;
			guardar.disabled = false;
			estado.textContent = '';
			error.textContent = ctx.t('core.ajustes.error', { error: mensajeDe(fallo, ctx) });
			error.hidden = false;
		}
	};
	formulario.addEventListener('submit', alEnviar);

	if (contenedor) contenedor.replaceChildren(raiz);
	return {
		desmontar() {
			if (modulos && ctx.huecos && typeof ctx.huecos.limpiar === 'function') {
				ctx.huecos.limpiar(modulos);
			}
			raiz.remove();
		},
	};
}
