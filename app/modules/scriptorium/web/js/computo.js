// Sección de Ajustes para elegir dónde se calcula la compresión.
import { crearElemento } from '/js/vistas/comun.js';

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

export function aportarComputo(ctx = {}) {
	const documento = ctx.documento || globalThis.document;
	const t = typeof ctx.t === 'function' ? ctx.t : (clave) => clave;
	const formulario = crearElemento(documento, 'form', 'ajustes-form');
	// Valida el servidor: un campo oculto no válido bloquearía el envío sin explicación.
	formulario.setAttribute('novalidate', '');

	const titulo = crearElemento(documento, 'h2', 'rotulo ajustes-titulo', t('scriptorium.computo.titulo'));
	const fieldset = crearElemento(documento, 'fieldset', 'ajustes-modo');
	const leyenda = crearElemento(documento, 'legend', null, t('scriptorium.computo.donde'));
	fieldset.appendChild(leyenda);

	const opcionServidor = crearElemento(documento, 'label', 'ajustes-opcion');
	const radioServidor = crearElemento(documento, 'input');
	radioServidor.type = 'radio';
	radioServidor.name = 'computo-modo';
	radioServidor.value = 'server';
	opcionServidor.append(
		radioServidor,
		crearElemento(documento, 'span', 'ajustes-opcion-texto', t('scriptorium.computo.servidor')),
	);
	const ayudaServidor = crearElemento(documento, 'p', 'ajustes-ayuda', t('scriptorium.computo.servidor_ayuda'));

	const opcionEstacion = crearElemento(documento, 'label', 'ajustes-opcion');
	const radioEstacion = crearElemento(documento, 'input');
	radioEstacion.type = 'radio';
	radioEstacion.name = 'computo-modo';
	radioEstacion.value = 'station';
	opcionEstacion.append(
		radioEstacion,
		crearElemento(documento, 'span', 'ajustes-opcion-texto', t('scriptorium.computo.estacion')),
	);
	const ayudaEstacion = crearElemento(documento, 'p', 'ajustes-ayuda', t('scriptorium.computo.estacion_ayuda'));
	fieldset.append(opcionServidor, ayudaServidor, opcionEstacion, ayudaEstacion);

	const camposEstacion = crearElemento(documento, 'div', 'ajustes-estacion');
	const etiquetaUrl = crearElemento(documento, 'label', 'ajustes-etiqueta', t('scriptorium.computo.direccion'));
	etiquetaUrl.setAttribute('for', 'computo-url');
	const campoUrl = crearElemento(documento, 'input', 'ajustes-campo');
	campoUrl.id = 'computo-url';
	campoUrl.type = 'url';
	campoUrl.name = 'url';
	campoUrl.setAttribute('placeholder', t('scriptorium.computo.direccion_ejemplo'));
	campoUrl.setAttribute('autocomplete', 'off');

	const etiquetaToken = crearElemento(documento, 'label', 'ajustes-etiqueta', t('scriptorium.computo.token'));
	etiquetaToken.setAttribute('for', 'computo-token');
	const campoToken = crearElemento(documento, 'input', 'ajustes-campo');
	campoToken.id = 'computo-token';
	campoToken.type = 'password';
	campoToken.name = 'token';
	campoToken.setAttribute('autocomplete', 'off');

	const accionesProbar = crearElemento(documento, 'div', 'ajustes-acciones');
	const botonProbar = crearElemento(documento, 'button', 'btn', t('scriptorium.computo.probar'));
	botonProbar.type = 'button';
	accionesProbar.appendChild(botonProbar);
	const resultado = crearElemento(documento, 'p', 'ajustes-resultado');
	resultado.setAttribute('role', 'status');
	const carpetasEstacion = crearElemento(documento, 'ul', 'ajustes-carpetas');
	carpetasEstacion.hidden = true;
	const enlaceEstacion = crearElemento(documento, 'a', 'ajustes-enlace', t('scriptorium.computo.descargar'));
	enlaceEstacion.setAttribute('target', '_blank');
	enlaceEstacion.setAttribute('rel', 'noopener noreferrer');
	camposEstacion.append(
		etiquetaUrl,
		campoUrl,
		etiquetaToken,
		campoToken,
		accionesProbar,
		resultado,
		carpetasEstacion,
	);

	const accionesGuardar = crearElemento(documento, 'div', 'ajustes-acciones');
	const botonGuardar = crearElemento(documento, 'button', 'btn primary', t('scriptorium.computo.guardar'));
	botonGuardar.type = 'submit';
	accionesGuardar.appendChild(botonGuardar);
	const estado = crearElemento(documento, 'p', 'ajustes-estado');
	const error = crearElemento(documento, 'p', 'error-accion');
	error.hidden = true;

	formulario.append(
		titulo,
		fieldset,
		camposEstacion,
		accionesGuardar,
		estado,
		error,
	);

	const controles = [
		radioServidor,
		radioEstacion,
		campoUrl,
		campoToken,
		botonProbar,
		botonGuardar,
	];
	let configuracion = { mode: 'server', url: '', has_token: false, station_url: '' };
	let cargando = true;
	let guardando = false;
	let probando = false;
	let generacionPrueba = 0;
	let destruido = false;

	function habilitar(activo) {
		formulario.disabled = !activo;
		for (const control of controles) control.disabled = !activo;
	}

	function actualizarPlaceholderToken() {
		const texto = configuracion.has_token ? t('scriptorium.computo.token_guardado') : '';
		campoToken.setAttribute('placeholder', String(texto ?? ''));
	}

	function actualizarModo() {
		camposEstacion.hidden = !radioEstacion.checked;
	}

	function urlDescargaValida(raw) {
		if (typeof raw !== 'string' || !raw.trim()) return false;
		try {
			const url = new URL(raw.trim());
			return url.protocol === 'http:' || url.protocol === 'https:';
		} catch {
			return false;
		}
	}

	function actualizarEnlace(estacionUrl) {
		const texto = typeof estacionUrl === 'string' ? estacionUrl.trim() : '';
		if (!urlDescargaValida(texto)) {
			enlaceEstacion.removeAttribute('href');
			if (enlaceEstacion.parentNode) enlaceEstacion.remove();
			return;
		}
		enlaceEstacion.setAttribute('href', texto);
		if (!enlaceEstacion.parentNode) camposEstacion.appendChild(enlaceEstacion);
	}

	function textoCarpeta(carpeta) {
		const estado = typeof carpeta.state === 'string' ? carpeta.state : 'unknown';
		if (estado === 'ok') return t('scriptorium.computo.carpeta_ok');
		if (estado === 'unreachable') {
			return carpeta.reason
				? t('scriptorium.computo.carpeta_no_ok', { motivo: String(carpeta.reason) })
				: t('scriptorium.computo.carpeta_no_ok_sin_motivo');
		}
		if (estado === 'missing') return t('scriptorium.computo.carpeta_sin_compartir');
		return t('scriptorium.computo.carpeta_desconocida');
	}

	function pintarCarpetas(lista) {
		carpetasEstacion.replaceChildren();
		const items = Array.isArray(lista) ? lista : [];
		if (items.length === 0) {
			carpetasEstacion.hidden = true;
			return;
		}
		for (const item of items) {
			const carpeta = item && typeof item === 'object' ? item : {};
			const estado = typeof carpeta.state === 'string' ? carpeta.state : 'unknown';
			const fila = crearElemento(documento, 'li');
			fila.setAttribute('data-estado', estado);
			const ruta = crearElemento(documento, 'code', null, typeof carpeta.path === 'string' ? carpeta.path : '');
			const texto = crearElemento(documento, 'span', 'ajustes-carpeta-estado', textoCarpeta({ ...carpeta, state: estado }));
			fila.append(ruta, texto);
			carpetasEstacion.appendChild(fila);
		}
		carpetasEstacion.hidden = false;
	}

	function aplicarConfiguracion(datos) {
		const valor = datos && typeof datos === 'object' ? datos : {};
		configuracion = {
			mode: valor.mode === 'station' ? 'station' : 'server',
			url: typeof valor.url === 'string' ? valor.url : '',
			has_token: Boolean(valor.has_token),
			station_url: typeof valor.station_url === 'string' ? valor.station_url : '',
		};
		radioServidor.checked = configuracion.mode === 'server';
		radioEstacion.checked = configuracion.mode === 'station';
		campoUrl.value = configuracion.url;
		campoToken.value = '';
		actualizarPlaceholderToken();
		actualizarEnlace(configuracion.station_url);
		actualizarModo();
	}

	radioServidor.addEventListener('change', actualizarModo);
	radioEstacion.addEventListener('change', actualizarModo);

	// El resultado de una prueba solo vale para la dirección y el token probados.
	const invalidarPrueba = () => {
		generacionPrueba += 1;
		resultado.textContent = '';
		carpetasEstacion.replaceChildren();
		carpetasEstacion.hidden = true;
	};
	campoUrl.addEventListener('input', invalidarPrueba);
	campoToken.addEventListener('input', invalidarPrueba);

	botonProbar.addEventListener('click', async () => {
		if (probando || cargando || destruido) return;
		probando = true;
		botonProbar.disabled = true;
		invalidarPrueba();
		const generacion = generacionPrueba;
		try {
			const respuesta = await ctx.api.peticion('/api/scriptorium/compute/test', {
				metodo: 'POST',
				cuerpo: { url: campoUrl.value, token: campoToken.value },
			});
			if (destruido || generacion !== generacionPrueba) return;
			if (respuesta && respuesta.ok) {
				const issue = typeof respuesta.issue === 'string' ? respuesta.issue : '';
				if (issue === 'no_ffmpeg') {
					const detalle = respuesta.issue_detail ? String(respuesta.issue_detail) : '';
					resultado.textContent = detalle
						? t('scriptorium.computo.responde_sin_comprimir_detalle', { detalle })
						: t('scriptorium.computo.responde_sin_comprimir');
				} else if (issue === 'no_nvenc') {
					resultado.textContent = t('scriptorium.computo.responde_sin_nvenc');
				} else if (issue === 'folders') {
					resultado.textContent = t('scriptorium.computo.responde_carpetas');
				} else if (respuesta.paused) {
					resultado.textContent = t('scriptorium.computo.conectada_pausa', {
						motivo: respuesta.reason || '',
					});
				} else if (respuesta.gpu) {
					resultado.textContent = t('scriptorium.computo.conectada', {
						gpu: respuesta.gpu,
					});
				} else {
					resultado.textContent = t('scriptorium.computo.conectada_sin_gpu');
				}
				pintarCarpetas(respuesta.folders);
			} else {
				resultado.textContent = respuesta && respuesta.error
					? String(respuesta.error)
					: t('scriptorium.computo.error_probar');
			}
		} catch (fallo) {
			if (!destruido && generacion === generacionPrueba) resultado.textContent = mensajeDe(fallo);
		} finally {
			probando = false;
			if (!destruido) botonProbar.disabled = false;
		}
	});

	const alEnviar = async (evento) => {
		if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
		if (guardando || cargando || destruido) return;
		guardando = true;
		botonGuardar.disabled = true;
		error.hidden = true;
		error.textContent = '';
		estado.textContent = t('scriptorium.computo.guardando');
		const modo = radioEstacion.checked ? 'station' : 'server';
		try {
			const respuesta = await ctx.api.peticion('/api/scriptorium/compute', {
				metodo: 'PUT',
				cuerpo: {
					mode: modo,
					url: campoUrl.value,
					token: campoToken.value,
				},
			});
			if (destruido) return;
			aplicarConfiguracion(respuesta);
			estado.textContent = t('scriptorium.computo.guardado');
			guardando = false;
			botonGuardar.disabled = false;
			if (typeof ctx.tostar === 'function') {
				ctx.tostar(t('scriptorium.computo.guardado'), false);
			}
		} catch (fallo) {
			guardando = false;
			if (destruido) return;
			botonGuardar.disabled = false;
			estado.textContent = '';
			error.textContent = t('scriptorium.computo.error', { error: mensajeDe(fallo) });
			error.hidden = false;
		}
	};
	formulario.addEventListener('submit', alEnviar);

	const cargar = async () => {
		try {
			const respuesta = await ctx.api.peticion('/api/scriptorium/compute');
			if (destruido) return;
			cargando = false;
			aplicarConfiguracion(respuesta);
			habilitar(true);
		} catch (fallo) {
			cargando = false;
			if (destruido) return;
			error.hidden = false;
			error.textContent = t('scriptorium.computo.error_carga', { error: mensajeDe(fallo) });
		}
	};

	formulario._desmontar = () => {
		destruido = true;
	};
	habilitar(false);
	cargar();
	return formulario;
}
