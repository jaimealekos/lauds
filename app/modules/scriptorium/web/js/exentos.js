// Diálogo de exentos del análisis de compresión.
function esObjeto(valor) {
	return valor !== null && typeof valor === 'object' && !Array.isArray(valor);
}

function listasSeguras(valor) {
	return Array.isArray(valor) ? valor.filter((item) => typeof item === 'string') : [];
}

export function normalizarExentos(valor) {
	const datos = esObjeto(valor) ? valor : {};
	return {
		libraries: listasSeguras(datos.libraries),
		folders: listasSeguras(datos.folders),
		names: listasSeguras(datos.names),
	};
}

export function esBibliotecaDeVideo(tipo) {
	return ['movies', 'shows', 'videos', 'movie', 'show', 'video'].includes(String(tipo || ''));
}

function carpetasDeCandidatos(candidatos) {
	const vistas = new Set();
	const salida = [];
	for (const candidate of Array.isArray(candidatos) ? candidatos : []) {
		if (!candidate || !Array.isArray(candidate.paths)) continue;
		for (const ruta of candidate.paths) {
			if (typeof ruta !== 'string' || !ruta.startsWith('/')) continue;
			const corte = ruta.lastIndexOf('/');
			if (corte <= 0) continue;
			let carpeta = ruta.slice(0, corte);
			while (carpeta.length > 1) {
				if (!vistas.has(carpeta)) {
					vistas.add(carpeta);
					salida.push(carpeta);
				}
				const anterior = carpeta.lastIndexOf('/');
				if (anterior <= 0) break;
				carpeta = carpeta.slice(0, anterior);
			}
		}
	}
	return salida;
}

function crearElemento(documento, tag, clase, texto) {
	const nodo = documento.createElement(tag);
	if (clase) nodo.className = clase;
	if (texto !== undefined) nodo.textContent = texto;
	return nodo;
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function prevenir(evento) {
	if (evento && typeof evento.preventDefault === 'function') evento.preventDefault();
}

function estaOculto(nodo) {
	if (nodo.hidden === true) return true;
	if (typeof nodo.getAttribute === 'function') {
		const oculto = nodo.getAttribute('hidden');
		if (oculto !== null && oculto !== undefined && oculto !== 'false') return true;
	}
	return false;
}

function controlesEnfocables(raiz) {
	const salida = [];
	(function recorrer(nodo) {
		if (!nodo) return;
		const tag = String(nodo.tagName || '').toUpperCase();
		const enfocable = ['INPUT', 'BUTTON', 'SELECT', 'TEXTAREA'].includes(tag);
		if (enfocable && !nodo.disabled && !estaOculto(nodo) && nodo.type !== 'hidden') {
			salida.push(nodo);
		}
		for (const hijo of nodo.children || []) recorrer(hijo);
	})(raiz);
	return salida;
}

function botonesEn(raiz) {
	const salida = [];
	(function recorrer(nodo) {
		if (!nodo) return;
		if (String(nodo.tagName || '').toUpperCase() === 'BUTTON') salida.push(nodo);
		for (const hijo of nodo.children || []) recorrer(hijo);
	})(raiz);
	return salida;
}

export function abrirDialogoExentos(opciones = {}) {
	const documento = opciones.documento || globalThis.document;
	if (!documento) return null;
	const t = typeof opciones.t === 'function' ? opciones.t : (clave) => clave;
	const estado = normalizarExentos(opciones.exentos);

	const velo = crearElemento(documento, 'div', 'modal-velo');
	const modal = crearElemento(documento, 'div', 'modal modal-exentos');
	modal.setAttribute('role', 'dialog');
	modal.setAttribute('aria-modal', 'true');
	modal.setAttribute('tabindex', '-1');
	const tituloId = 'exentos-titulo';
	modal.setAttribute('aria-labelledby', tituloId);

	const titulo = crearElemento(documento, 'h2', 'modal-titulo', t('scriptorium.exentos.titulo'));
	titulo.setAttribute('id', tituloId);
	const cuerpo = crearElemento(documento, 'div', 'modal-exentos-cuerpo');
	const descripcion = crearElemento(documento, 'p', 'modal-texto', t('scriptorium.exentos.descripcion'));
	cuerpo.appendChild(descripcion);

	// Bibliotecas: una casilla por biblioteca de vídeo; los ids guardados que ya
	// no existen se conservan y se pintan con el propio id.
	const seccionBibliotecas = crearElemento(documento, 'section', 'exentos-seccion');
	seccionBibliotecas.appendChild(crearElemento(documento, 'h3', 'rotulo', t('scriptorium.exentos.bibliotecas')));
	const rejillaBibliotecas = crearElemento(documento, 'div', 'exentos-bibliotecas');
	const entradas = [];
	const conocidas = new Set();
	for (const biblioteca of Array.isArray(opciones.bibliotecas) ? opciones.bibliotecas : []) {
		if (!biblioteca || !esBibliotecaDeVideo(biblioteca.tipo)) continue;
		const id = String(biblioteca.id);
		if (conocidas.has(id)) continue;
		conocidas.add(id);
		entradas.push({ id, nombre: biblioteca.nombre ? String(biblioteca.nombre) : id });
	}
	for (const id of estado.libraries) {
		if (conocidas.has(id)) continue;
		conocidas.add(id);
		entradas.push({ id, nombre: id });
	}
	for (const entrada of entradas) {
		const etiqueta = crearElemento(documento, 'label', 'exentos-casilla');
		const casilla = crearElemento(documento, 'input', '');
		casilla.type = 'checkbox';
		casilla.value = entrada.id;
		casilla.checked = estado.libraries.includes(entrada.id);
		casilla.addEventListener('change', () => {
			if (casilla.checked) {
				if (!estado.libraries.includes(entrada.id)) estado.libraries.push(entrada.id);
			} else {
				estado.libraries = estado.libraries.filter((id) => id !== entrada.id);
			}
		});
		etiqueta.append(casilla, crearElemento(documento, 'span', '', entrada.nombre));
		rejillaBibliotecas.appendChild(etiqueta);
	}
	seccionBibliotecas.appendChild(rejillaBibliotecas);
	cuerpo.appendChild(seccionBibliotecas);

	// Carpetas: campo con sugerencias, Añadir y filas con Quitar.
	const seccionCarpetas = crearElemento(documento, 'section', 'exentos-seccion');
	seccionCarpetas.appendChild(crearElemento(documento, 'h3', 'rotulo', t('scriptorium.exentos.carpetas')));
	const filaCarpeta = crearElemento(documento, 'div', 'exentos-campo');
	const inputCarpeta = crearElemento(documento, 'input', 'exentos-entrada ajustes-selector');
	inputCarpeta.type = 'text';
	inputCarpeta.setAttribute('aria-label', t('scriptorium.exentos.carpeta_campo'));
	const idSugerencias = 'exentos-carpetas-sugerencias';
	inputCarpeta.setAttribute('list', idSugerencias);
	const datalist = crearElemento(documento, 'datalist', '');
	datalist.setAttribute('id', idSugerencias);
	const botonAnadirCarpeta = crearElemento(documento, 'button', 'btn', t('scriptorium.exentos.anadir'));
	botonAnadirCarpeta.type = 'button';
	filaCarpeta.append(inputCarpeta, botonAnadirCarpeta);
	const listaCarpetas = crearElemento(documento, 'div', 'exentos-lista');
	const carpetasSugeridas = carpetasDeCandidatos(opciones.candidatos);

	function actualizarSugerencias() {
		const texto = String(inputCarpeta.value || '').trim();
		const sugerencias = carpetasSugeridas
			.filter((carpeta) => texto === '' || carpeta.includes(texto))
			.slice(0, 50);
		const nodos = sugerencias.map((carpeta) => {
			const opcion = crearElemento(documento, 'option', '');
			opcion.value = carpeta;
			return opcion;
		});
		datalist.replaceChildren(...nodos);
	}

	function pintarCarpetas() {
		const filas = estado.folders.map((carpeta) => {
			const fila = crearElemento(documento, 'div', 'exentos-fila');
			fila.appendChild(crearElemento(documento, 'span', 'exentos-fila-texto', carpeta));
			const quitar = crearElemento(documento, 'button', 'btn', t('scriptorium.exentos.quitar'));
			quitar.type = 'button';
			quitar.setAttribute('aria-label', t('scriptorium.exentos.quitar_etiqueta', { nombre: carpeta }));
			quitar.addEventListener('click', () => {
				estado.folders = estado.folders.filter((item) => item !== carpeta);
				pintarCarpetas();
				inputCarpeta.focus();
			});
			fila.appendChild(quitar);
			return fila;
		});
		listaCarpetas.replaceChildren(...filas);
	}

	function anadirCarpeta() {
		const valor = String(inputCarpeta.value || '').trim();
		if (!valor) return;
		if (!estado.folders.includes(valor)) estado.folders.push(valor);
		inputCarpeta.value = '';
		pintarCarpetas();
		actualizarSugerencias();
	}

	botonAnadirCarpeta.addEventListener('click', anadirCarpeta);
	inputCarpeta.addEventListener('keydown', (evento) => {
		if (evento && evento.key === 'Enter') {
			prevenir(evento);
			anadirCarpeta();
		}
	});
	inputCarpeta.addEventListener('input', actualizarSugerencias);
	actualizarSugerencias();
	pintarCarpetas();
	seccionCarpetas.append(filaCarpeta, datalist, listaCarpetas);
	cuerpo.appendChild(seccionCarpetas);

	// Nombres: igual que carpetas, sin sugerencias y con ayuda.
	const seccionNombres = crearElemento(documento, 'section', 'exentos-seccion');
	seccionNombres.appendChild(crearElemento(documento, 'h3', 'rotulo', t('scriptorium.exentos.nombres')));
	const filaNombre = crearElemento(documento, 'div', 'exentos-campo');
	const inputNombre = crearElemento(documento, 'input', 'exentos-entrada ajustes-selector');
	inputNombre.type = 'text';
	inputNombre.setAttribute('aria-label', t('scriptorium.exentos.nombre_campo'));
	const botonAnadirNombre = crearElemento(documento, 'button', 'btn', t('scriptorium.exentos.anadir'));
	botonAnadirNombre.type = 'button';
	filaNombre.append(inputNombre, botonAnadirNombre);
	const ayudaNombre = crearElemento(documento, 'p', 'exentos-ayuda', t('scriptorium.exentos.nombres_ayuda'));
	const listaNombres = crearElemento(documento, 'div', 'exentos-lista');

	function pintarNombres() {
		const filas = estado.names.map((nombre) => {
			const fila = crearElemento(documento, 'div', 'exentos-fila');
			fila.appendChild(crearElemento(documento, 'span', 'exentos-fila-texto', nombre));
			const quitar = crearElemento(documento, 'button', 'btn', t('scriptorium.exentos.quitar'));
			quitar.type = 'button';
			quitar.setAttribute('aria-label', t('scriptorium.exentos.quitar_etiqueta', { nombre }));
			quitar.addEventListener('click', () => {
				estado.names = estado.names.filter((item) => item !== nombre);
				pintarNombres();
				inputNombre.focus();
			});
			fila.appendChild(quitar);
			return fila;
		});
		listaNombres.replaceChildren(...filas);
	}

	function anadirNombre() {
		const valor = String(inputNombre.value || '').trim();
		if (!valor) return;
		if (!estado.names.includes(valor)) estado.names.push(valor);
		inputNombre.value = '';
		pintarNombres();
	}

	botonAnadirNombre.addEventListener('click', anadirNombre);
	inputNombre.addEventListener('keydown', (evento) => {
		if (evento && evento.key === 'Enter') {
			prevenir(evento);
			anadirNombre();
		}
	});
	pintarNombres();
	seccionNombres.append(filaNombre, ayudaNombre, listaNombres);
	cuerpo.appendChild(seccionNombres);

	const errorEl = crearElemento(documento, 'p', 'error-accion', '');
	errorEl.hidden = true;
	cuerpo.appendChild(errorEl);

	const acciones = crearElemento(documento, 'div', 'modal-acciones');
	const cancelar = crearElemento(documento, 'button', 'btn', t('scriptorium.exentos.cancelar'));
	cancelar.type = 'button';
	const guardar = crearElemento(documento, 'button', 'btn primary', t('scriptorium.exentos.guardar'));
	guardar.type = 'button';
	acciones.append(cancelar, guardar);

	modal.append(titulo, cuerpo, acciones);
	velo.appendChild(modal);

	let cerrado = false;
	let guardando = false;
	const cerrar = () => {
		if (cerrado) return;
		cerrado = true;
		velo.remove();
		if (typeof opciones.alCerrar === 'function') opciones.alCerrar();
	};

	function ponerBotones(desactivados) {
		for (const boton of botonesEn(modal)) boton.disabled = desactivados;
	}

	cancelar.addEventListener('click', () => {
		if (!guardando) cerrar();
	});
	velo.addEventListener('click', (evento) => {
		if (evento && evento.target === velo && !guardando) cerrar();
	});
	modal.addEventListener('keydown', (evento) => {
		if (!evento) return;
		if (evento.key === 'Escape') {
			if (guardando) return;
			prevenir(evento);
			cerrar();
			return;
		}
		if (evento.key === 'Tab') {
			const controles = controlesEnfocables(modal);
			if (!controles.length) return;
			prevenir(evento);
			const actual = documento.activeElement;
			const indice = controles.indexOf(actual);
			let siguiente;
			if (evento.shiftKey) {
				siguiente = controles[indice <= 0 ? controles.length - 1 : indice - 1];
			} else {
				siguiente = controles[(indice + 1 + controles.length) % controles.length];
			}
			if (siguiente && typeof siguiente.focus === 'function') siguiente.focus();
		}
	});

	guardar.addEventListener('click', async () => {
		if (guardando) return;
		const carpetas = estado.folders.slice();
		const carpetaPendiente = String(inputCarpeta.value || '').trim();
		if (carpetaPendiente && !carpetas.includes(carpetaPendiente)) carpetas.push(carpetaPendiente);
		const nombres = estado.names.slice();
		const nombrePendiente = String(inputNombre.value || '').trim();
		if (nombrePendiente && !nombres.includes(nombrePendiente)) nombres.push(nombrePendiente);

		guardando = true;
		errorEl.hidden = true;
		errorEl.textContent = '';
		ponerBotones(true);
		// Un botón desactivado pierde el foco; el diálogo lo conserva para Escape y Tab.
		modal.focus();
		try {
			const respuesta = await opciones.api.peticion('/api/scriptorium/exclusions', {
				metodo: 'PUT',
				cuerpo: {
					libraries: estado.libraries.slice(),
					folders: carpetas,
					names: nombres,
				},
			});
			guardando = false;
			const limpias = normalizarExentos(respuesta);
			cerrar();
			if (typeof opciones.alGuardado === 'function') opciones.alGuardado(limpias);
		} catch (error) {
			guardando = false;
			console.error('No se pudieron guardar los exentos:', error);
			if (!cerrado) {
				errorEl.textContent = mensajeDe(error);
				errorEl.hidden = false;
				ponerBotones(false);
				guardar.focus();
			}
		}
	});

	(documento.body || documento.documentElement).appendChild(velo);
	const controles = controlesEnfocables(modal);
	if (controles.length > 0 && typeof controles[0].focus === 'function') controles[0].focus();
	return cerrar;
}
