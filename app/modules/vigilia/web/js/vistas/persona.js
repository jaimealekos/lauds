// Ficha de persona: cabecera, filtros y filmografía por oficio.
import { intentar } from '/js/vistas/comun.js';
import { formatoDe } from '/js/formato.js';
import { crearRetrato } from '/biblioteca/js/publico.js';
import { rutaPersona } from '../rutas.js';
import { crearListaVirtual, pintarLineaMeta } from '/js/vistas/comun.js';
import {
	agruparCreditosPorOficio,
	aniosPersona,
	crearNodoFilaCredito,
	pintarFilaCredito,
	textoOficios,
} from './cine.js';

export const VER = ['todo', 'mios', 'faltan'];
export const TIPO = ['cine', 'todo'];

const ICONO_VISTO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M5 12.5l4.5 4.5L19 7" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const ICONO_NUBE = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><path d="M3 3l18 18M7 17h9a4 4 0 0 0 2.5-7.1A5.5 5.5 0 0 0 9 7.5M6.5 9.5A4 4 0 0 0 7 17" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>';
const ICONO_VACIO = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><rect x="3" y="5" width="18" height="14" rx="2" stroke="currentColor" stroke-width="1.6"/><path d="M8 10h8M8 14h5" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"/></svg>';
const ICONO_SPINNER = '<svg viewBox="0 0 24 24" fill="none" aria-hidden="true"><circle cx="12" cy="12" r="8" stroke="currentColor" stroke-width="2" stroke-dasharray="30 24" stroke-linecap="round"/></svg>';
const FILA_CREDITO = 48;

function crearElemento(documento, tag, clase, texto) {
	const elemento = documento.createElement(tag);
	if (clase) elemento.className = clase;
	if (texto !== undefined && texto !== null) elemento.textContent = String(texto);
	return elemento;
}

function buscarEnArbol(nodo, condicion) {
	if (!nodo) return null;
	if (condicion(nodo)) return nodo;
	for (const hijo of nodo.children || []) {
		const encontrado = buscarEnArbol(hijo, condicion);
		if (encontrado) return encontrado;
	}
	return null;
}

function mensajeDe(error) {
	if (error && typeof error.message === 'string' && error.message) return error.message;
	return String(error);
}

function crearVacio(documento, opciones) {
	const vacio = crearElemento(documento, 'div', 'vacio persona-vacio');
	if (opciones.alerta) vacio.setAttribute('role', 'alert');
	const icono = crearElemento(documento, 'div', 'vacio-icono');
	if (opciones.peligro) icono.classList.add('persona-vacio-icono');
	icono.innerHTML = opciones.peligro ? ICONO_NUBE : ICONO_VACIO;
	vacio.appendChild(icono);
	vacio.appendChild(crearElemento(documento, 'div', 'vacio-titulo', opciones.titulo));
	if (opciones.texto) vacio.appendChild(crearElemento(documento, 'div', 'vacio-texto', opciones.texto));
	if (opciones.boton) vacio.appendChild(opciones.boton);
	return vacio;
}

class VistaPersona {
	constructor(opciones) {
		this.almacen = opciones.almacen;
		this.ruta = opciones.ruta || {};
		this.id = this.ruta.id || '';
		this.ver = VER.includes(this.ruta.ver) ? this.ruta.ver : 'todo';
		this.tipo = this.ruta.tipo === 'todo' ? 'todo' : 'cine';
		this.vistaEl = opciones.vistaEl;
		this.contenidoEl = opciones.contenidoEl;
		this.armazon = opciones.armazon;
		this.ctx = opciones.ctx || null;
		this.t = this.ctx && typeof this.ctx.t === 'function' ? this.ctx.t : ((clave) => clave);
		this.formato = formatoDe(this.ctx);
		this.navegar = typeof opciones.navegar === 'function' ? opciones.navegar : () => {};
		this.dpr = opciones.dpr || 1;
		this.documento = globalThis.document;
		this.destruido = false;
		this.persona = null;
		this.nombrePersona = this.id;
		this.creditos = null;
		this.cargando = false;
		this.error = null;
		this.errorTipo = null;
		this.peticion = 0;
		this.virtuales = [];
		this.desuscribir = null;
		this.raiz = crearElemento(this.documento, 'div', 'persona');
		if (this.contenidoEl) this.contenidoEl.replaceChildren(this.raiz);
	}

	iniciar() {
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('vigilia.persona.migas') }, { texto: this.id }]);
			this.armazon.fijarControles(null);
		}
		if (this.almacen && typeof this.almacen.alCambiar === 'function') {
			this.desuscribir = this.almacen.alCambiar((evento) => {
				if (this.destruido || !evento) return;
				if (evento.cine) {
					if (!this.cargando) this.iniciarCarga();
					return;
				}
				if (evento.ids || evento.bibliotecas) this.pintar();
			});
		}
		this.iniciarCarga();
		return this;
	}

	leerPersona() {
		if (!this.almacen || typeof this.almacen.persona !== 'function') return null;
		try {
			return this.almacen.persona(this.id) || null;
		} catch (error) {
			console.error('No se pudo leer la persona del almacén:', error);
			return null;
		}
	}

	idsPorTitulo(tt) {
		if (!this.almacen || typeof this.almacen.elementosPorImdb !== 'function') return [];
		try {
			const ids = this.almacen.elementosPorImdb(tt);
			return ids && ids.length ? ids : [];
		} catch (error) {
			console.error('No se pudo consultar el id de IMDb en la biblioteca:', error);
			return [];
		}
	}

	iniciarCarga() {
		if (this.destruido) return;
		const gen = ++this.peticion;
		this.cargando = true;
		this.error = null;
		this.errorTipo = null;
		this.creditos = null;
		this.persona = this.leerPersona();
		this.pintar();
		if (!this.almacen || typeof this.almacen.filmografia !== 'function') {
			this.cargando = false;
			this.creditos = [];
			this.pintar();
			return;
		}
		intentar(() => this.almacen.filmografia(this.id))
			.then((filas) => {
				if (this.destruido || gen !== this.peticion) return;
				this.cargando = false;
				this.creditos = Array.isArray(filas) ? filas : [];
				const actual = this.leerPersona();
				if (actual) this.persona = actual;
				this.pintar();
			})
			.catch((error) => {
				if (this.destruido || gen !== this.peticion) return;
				this.cargando = false;
				this.error = mensajeDe(error);
				this.errorTipo = error && error.tipo === 'no-existe' ? 'no-existe' : 'red';
				console.error('No se pudo cargar la filmografía de la persona:', error);
				this.pintar();
			});
	}

	reintentar() {
		if (this.destruido || this.cargando) return;
		this.iniciarCarga();
	}

	cambiarFiltro(clave, valor) {
		if (this.destruido || this.cargando) return;
		if (clave === 'ver') {
			this.ver = VER.includes(valor) ? valor : 'todo';
		} else if (clave === 'tipo') {
			this.tipo = valor === 'todo' ? 'todo' : 'cine';
		}
		const url = rutaPersona(this.id, { ver: this.ver, tipo: this.tipo });
		this.navegar(url, { reemplazar: true });
	}

	quitarFiltros() {
		if (this.destruido || this.cargando) return;
		this.ver = 'todo';
		this.tipo = 'cine';
		const url = rutaPersona(this.id);
		this.navegar(url, { reemplazar: true });
	}

	actualizarRuta(ruta) {
		if (this.destruido) return;
		this.ruta = ruta || this.ruta;
		this.ver = VER.includes(this.ruta.ver) ? this.ruta.ver : 'todo';
		this.tipo = this.ruta.tipo === 'todo' ? 'todo' : 'cine';
		this.pintar();
	}

	destruirVirtuales() {
		for (const virtual of this.virtuales) virtual.destruir();
		this.virtuales.length = 0;
	}

	claveFoco() {
		const activo = this.documento.activeElement;
		if (!activo || !this.raiz.contains(activo)) return null;
		if (activo.dataset) {
			if (activo.dataset.filtro) return { tipo: 'filtro', valor: activo.dataset.filtro };
			if (activo.dataset.foco) return { tipo: 'foco', valor: activo.dataset.foco };
			if (activo.dataset.elemento) return { tipo: 'elemento', valor: activo.dataset.elemento };
		}
		return null;
	}

	restaurarFoco(clave) {
		if (!clave) return;
		const nodo = buscarEnArbol(this.raiz, (elemento) => {
			if (!elemento || !elemento.dataset) return false;
			if (clave.tipo === 'filtro') return elemento.dataset.filtro === clave.valor;
			if (clave.tipo === 'foco') return elemento.dataset.foco === clave.valor;
			return elemento.dataset.elemento === clave.valor;
		});
		if (nodo && typeof nodo.focus === 'function') nodo.focus({ preventScroll: true });
	}

	pintar() {
		if (this.destruido) return;
		this.destruirVirtuales();
		const scrollPrevio = this.vistaEl && Number.isFinite(this.vistaEl.scrollTop)
			? this.vistaEl.scrollTop
			: null;
		const focoPrevio = this.claveFoco();
		const documento = this.documento;
		const persona = this.leerPersona() || this.persona;
		if (persona) this.persona = persona;
		this.nombrePersona = persona && persona.name ? persona.name : this.id;
		if (this.armazon) {
			this.armazon.fijarMigas([{ texto: this.t('vigilia.persona.migas') }, { texto: this.nombrePersona }]);
		}

		const fragmento = documento.createDocumentFragment();
		const cargando = this.cargando || (this.creditos === null && !this.error);
		if (persona) {
			fragmento.appendChild(this.crearCabecera(persona));
		} else if (cargando) {
			fragmento.appendChild(this.crearCabeceraCarga());
		}
		if (this.error) {
			fragmento.appendChild(this.crearError());
		} else {
			fragmento.appendChild(this.crearFiltros(cargando));
			if (cargando) {
				fragmento.appendChild(this.crearCarga(persona));
			} else {
				this.crearBloques(fragmento);
			}
		}
		this.raiz.replaceChildren(fragmento);
		if (this.vistaEl && Number.isFinite(scrollPrevio)) this.vistaEl.scrollTop = scrollPrevio;
		this.restaurarFoco(focoPrevio);
	}

	contarBiblioteca(creditos) {
		const titulos = new Map();
		for (const credito of creditos || []) {
			if (!credito || titulos.has(credito.title)) continue;
			titulos.set(credito.title, this.idsPorTitulo(credito.title).length > 0);
		}
		let mios = 0;
		for (const valor of titulos.values()) if (valor) mios++;
		return { mios, total: titulos.size };
	}

	crearCabecera(persona) {
		const documento = this.documento;
		const cuenta = this.creditos !== null
			? this.contarBiblioteca(this.creditos)
			: {
				mios: Math.max(0, Number(persona.owned) || 0),
				total: Math.max(0, Number(persona.credits) || 0),
			};
		const cabecera = crearElemento(documento, 'header', 'persona-cab');
		cabecera.appendChild(crearRetrato({
			documento,
			id: persona.id,
			nombre: persona.name || persona.id || '',
			photo: persona.photo || '',
			clase: 'persona-retrato',
			ancho: 96,
			alto: 144,
			gris: cuenta.mios < 1,
			loading: 'eager',
			fetchpriority: 'high',
		}));
		const texto = crearElemento(documento, 'div', 'persona-cab-texto');
		texto.appendChild(crearElemento(documento, 'div', 'rotulo', this.t('vigilia.persona.rotulo')));
		const nombre = crearElemento(documento, 'h1', 'ficha-titulo persona-nombre', persona.name || '');
		if (Array.from(String(persona.name || '')).length > 28) nombre.classList.add('largo');
		nombre.title = persona.name || '';
		texto.appendChild(nombre);
		const meta = crearElemento(documento, 'div', 'ficha-meta');
		pintarLineaMeta(
			meta,
			[aniosPersona(persona.birth, persona.death), textoOficios(persona.professions, this.ctx)],
			documento,
		);
		texto.appendChild(meta);
		const etiqueta = crearElemento(
			documento,
			'span',
			`persona-etiqueta ${cuenta.mios >= 1 ? 'con-biblioteca' : 'sin-biblioteca'}`,
		);
		if (cuenta.mios >= 1) {
			const visto = crearElemento(documento, 'span', 'persona-etiqueta-visto');
			visto.setAttribute('aria-hidden', 'true');
			visto.innerHTML = ICONO_VISTO;
			etiqueta.appendChild(visto);
		}
		etiqueta.appendChild(crearElemento(
			documento,
			'span',
			'',
			this.t('vigilia.persona.en_biblioteca_de', {
				mios: this.formato.cifra(cuenta.mios),
				total: this.formato.cifra(cuenta.total),
			}),
		));
		texto.appendChild(etiqueta);
		cabecera.appendChild(texto);
		return cabecera;
	}

	crearFiltros(desactivados) {
		const documento = this.documento;
		const filtros = crearElemento(documento, 'div', 'persona-filtros');
		const grupos = [
			{
				etiqueta: this.t('vigilia.persona.filtro.mostrar'),
				clave: 'ver',
				actual: this.ver,
				opciones: [
					['todo', this.t('vigilia.persona.filtro.todo')],
					['mios', this.t('vigilia.persona.filtro.mios')],
					['faltan', this.t('vigilia.persona.filtro.faltan')],
				],
			},
			{
				etiqueta: this.t('vigilia.persona.filtro.tipo'),
				clave: 'tipo',
				actual: this.tipo,
				opciones: [
					['cine', this.t('vigilia.persona.filtro.cine')],
					['todo', this.t('vigilia.persona.filtro.todo')],
				],
			},
		];
		for (const grupo of grupos) {
			const caja = crearElemento(documento, 'div', 'persona-grupo');
			caja.setAttribute('role', 'group');
			caja.setAttribute('aria-label', grupo.etiqueta);
			for (const [valor, texto] of grupo.opciones) {
				const boton = crearElemento(documento, 'button', 'persona-segmento', texto);
				boton.type = 'button';
				boton.setAttribute('aria-pressed', valor === grupo.actual ? 'true' : 'false');
				boton.dataset.filtro = `${grupo.clave}:${valor}`;
				boton.disabled = !!desactivados;
				boton.addEventListener('click', () => this.cambiarFiltro(grupo.clave, valor));
				caja.appendChild(boton);
			}
			filtros.appendChild(caja);
		}
		return filtros;
	}

	crearCabeceraCarga() {
		const documento = this.documento;
		const cabecera = crearElemento(documento, 'div', 'persona-cab persona-cab-carga');
		cabecera.setAttribute('aria-hidden', 'true');
		cabecera.style.height = '204px';
		const hueco = crearElemento(documento, 'span', 'retrato persona-retrato persona-retrato-carga');
		hueco.setAttribute('aria-hidden', 'true');
		cabecera.appendChild(hueco);
		const texto = crearElemento(documento, 'div', 'persona-cab-texto');
		texto.appendChild(crearElemento(documento, 'div', 'rotulo', this.t('vigilia.persona.rotulo')));
		const barraNombre = crearElemento(documento, 'div', 'persona-barra persona-barra-nombre');
		barraNombre.style.width = '360px';
		barraNombre.style.height = '44px';
		const barraMeta = crearElemento(documento, 'div', 'persona-barra persona-barra-meta');
		barraMeta.style.width = '220px';
		barraMeta.style.height = '16px';
		texto.append(barraNombre, barraMeta);
		cabecera.appendChild(texto);
		return cabecera;
	}

	crearCarga(persona) {
		const documento = this.documento;
		const region = crearElemento(documento, 'div', 'persona-carga');
		region.setAttribute('aria-busy', 'true');
		region.setAttribute('aria-hidden', 'true');
		if (!persona) {
			region.appendChild(this.crearFilasVacias(8));
			return region;
		}
		const bloque = crearElemento(documento, 'div', 'persona-bloque persona-bloque-carga');
		const cab = crearElemento(documento, 'div', 'persona-bloque-cab');
		cab.style.height = '40px';
		bloque.appendChild(cab);
		const filas = crearElemento(documento, 'div', 'persona-filas');
		const cantidad = Math.max(0, Math.min(Number(persona.credits) || 0, 8));
		for (let i = 0; i < cantidad; i++) filas.appendChild(this.crearFilaVacia());
		bloque.appendChild(filas);
		region.appendChild(bloque);
		return region;
	}

	crearFilasVacias(cantidad) {
		const filas = crearElemento(this.documento, 'div', 'persona-filas');
		for (let i = 0; i < cantidad; i++) filas.appendChild(this.crearFilaVacia());
		return filas;
	}

	crearFilaVacia() {
		const fila = crearElemento(this.documento, 'div', 'credito-vacio');
		fila.style.height = `${FILA_CREDITO}px`;
		const barra = crearElemento(this.documento, 'div', 'credito-vacio-barra');
		barra.style.height = '44px';
		fila.appendChild(barra);
		return fila;
	}

	crearError() {
		const documento = this.documento;
		if (this.errorTipo === 'no-existe') {
			return crearVacio(documento, {
				titulo: this.t('vigilia.persona.error_imdb'),
				alerta: true,
			});
		}
		const boton = crearElemento(documento, 'button', 'btn', this.t('vigilia.comun.reintentar'));
		boton.type = 'button';
		boton.addEventListener('click', () => {
			if (this.cargando) return;
			boton.disabled = true;
			const spinner = crearElemento(documento, 'span', 'btn-spinner');
			spinner.innerHTML = ICONO_SPINNER;
			const texto = crearElemento(documento, 'span', '', this.t('vigilia.comun.reintentando'));
			boton.replaceChildren(spinner, texto);
			boton.style.minWidth = `${Math.max(110, Number(boton.offsetWidth) || 0)}px`;
			this.reintentar();
		});
		return crearVacio(documento, {
			titulo: this.t('vigilia.persona.error_sin_conexion'),
			peligro: true,
			alerta: true,
			boton,
		});
	}

	crearBloques(contenedor) {
		const documento = this.documento;
		const activo = this.ver !== 'todo' || this.tipo !== 'cine';
		const creditos = this.creditos || [];
		const grupos = agruparCreditosPorOficio(creditos, this.ctx);
		let hayFilas = false;
		for (const grupo of grupos) {
			const todas = grupo.creditos;
			const enBiblioteca = new Map();
			const filtradas = todas.filter((credito) => {
				if (this.tipo === 'cine' && credito.type !== 'movie' && credito.type !== 'tvMovie') return false;
				if (this.ver === 'todo') return true;
				if (!enBiblioteca.has(credito.title)) {
					enBiblioteca.set(credito.title, this.idsPorTitulo(credito.title).length > 0);
				}
				const verde = enBiblioteca.get(credito.title);
				if (this.ver === 'mios' && !verde) return false;
				if (this.ver === 'faltan' && verde) return false;
				return true;
			});
			if (!filtradas.length) continue;
			const ordenadas = filtradas.slice().sort((a, b) => {
				const anioA = Number(a.year) > 0 ? Number(a.year) : null;
				const anioB = Number(b.year) > 0 ? Number(b.year) : null;
				if (anioA === null && anioB === null) return 0;
				if (anioA === null) return 1;
				if (anioB === null) return -1;
				return anioB - anioA;
			});
			hayFilas = true;
			contenedor.appendChild(this.crearBloque(grupo, ordenadas, todas.length, activo));
		}
		if (hayFilas) return;
		if (activo) {
			const boton = crearElemento(documento, 'button', 'accion', this.t('vigilia.persona.quitar_filtros'));
			boton.type = 'button';
			boton.addEventListener('click', () => this.quitarFiltros());
			contenedor.appendChild(crearVacio(documento, {
				titulo: this.t('vigilia.persona.nada_filtro_titulo'),
				texto: this.t('vigilia.persona.nada_filtro_texto'),
				boton,
			}));
		} else {
			contenedor.appendChild(crearVacio(documento, {
				titulo: this.t('vigilia.persona.sin_titulos_titulo'),
				texto: this.t('vigilia.persona.sin_titulos_texto'),
			}));
		}
	}

	crearBloque(grupo, creditos, totalRol, activo) {
		const documento = this.documento;
		const bloque = crearElemento(documento, 'section', 'persona-bloque');
		bloque.dataset.oficio = grupo.rol;
		const cabecera = crearElemento(documento, 'div', 'persona-bloque-cab');
		cabecera.appendChild(crearElemento(documento, 'h2', 'seccion-h2', grupo.nombre));
		const cuenta = activo
			? this.t('vigilia.persona.de_total', {
				parte: this.formato.cifra(creditos.length),
				total: this.formato.cifra(totalRol),
			})
			: this.formato.cifra(totalRol);
		cabecera.appendChild(crearElemento(documento, 'span', 'persona-bloque-cuenta num', cuenta));
		bloque.appendChild(cabecera);
		const nombreLista = this.t('vigilia.persona.bloque_aria', { nombre: grupo.nombre, n: creditos.length });
		const contexto = { almacen: this.almacen, documento, dpr: this.dpr, formato: this.formato, ctx: this.ctx };
		if (creditos.length > 200) {
			const contenedor = crearElemento(documento, 'div', 'persona-filas creditos-virtual');
			contenedor.setAttribute('role', 'list');
			contenedor.setAttribute('aria-label', nombreLista);
			contenedor.style.height = `${creditos.length * FILA_CREDITO}px`;
			let indiceActivo = 0;
			let virtual = null;
			const enfocar = (destino) => {
				const indice = Math.max(0, Math.min(creditos.length - 1, destino));
				indiceActivo = indice;
				if (this.vistaEl && typeof contenedor.getBoundingClientRect === 'function'
					&& typeof this.vistaEl.getBoundingClientRect === 'function') {
					const rVista = this.vistaEl.getBoundingClientRect();
					const rContenedor = contenedor.getBoundingClientRect();
					const base = rContenedor.top - rVista.top + (this.vistaEl.scrollTop || 0);
					const top = base + indice * FILA_CREDITO;
					const alto = this.vistaEl.clientHeight > 0 ? this.vistaEl.clientHeight : 800;
					const scroll = this.vistaEl.scrollTop || 0;
					if (top - FILA_CREDITO < scroll) this.vistaEl.scrollTop = Math.max(0, top - FILA_CREDITO);
					else if (top + FILA_CREDITO * 2 > scroll + alto) {
						this.vistaEl.scrollTop = top + FILA_CREDITO * 2 - alto;
					}
				}
				for (const nodo of virtual.nodos.values()) {
					const fila = nodo._fila || nodo;
					fila.tabIndex = -1;
				}
				virtual.render();
				const objetivo = [...virtual.nodos.values()]
					.find((nodo) => Number(nodo.dataset.indice) === indice);
				if (objetivo) {
					const fila = objetivo._fila || objetivo;
					fila.tabIndex = 0;
					if (typeof fila.focus === 'function') fila.focus({ preventScroll: true });
				}
			};
			const teclado = (evento, indice) => {
				let destino = indice;
				if (evento.key === 'ArrowDown') destino = indice + 1;
				else if (evento.key === 'ArrowUp') destino = indice - 1;
				else if (evento.key === 'Home') destino = 0;
				else if (evento.key === 'End') destino = creditos.length - 1;
				else if (evento.key === 'PageDown') destino = indice + 10;
				else if (evento.key === 'PageUp') destino = indice - 10;
				else return;
				evento.preventDefault();
				enfocar(destino);
			};
			virtual = crearListaVirtual({
				vistaEl: this.vistaEl,
				contenedor,
				altoFila: FILA_CREDITO,
				crearNodo: () => {
					const fila = crearNodoFilaCredito(documento);
					fila.tabIndex = -1;
					const nodo = crearElemento(documento, 'div');
					nodo.setAttribute('role', 'listitem');
					nodo._fila = fila;
					nodo.appendChild(fila);
					fila.addEventListener('keydown', (evento) => {
						teclado(evento, Number(nodo.dataset.indice));
					});
					return nodo;
				},
				pintarNodo: (nodo, credito, indice) => {
					const fila = nodo._fila || nodo;
					pintarFilaCredito(fila, credito, contexto);
					fila.tabIndex = indice === indiceActivo ? 0 : -1;
				},
				claveDe: (credito, indice) => `${credito.title}|${credito.role}|${indice}`,
			});
			this.virtuales.push(virtual);
			bloque.appendChild(contenedor);
			virtual.fijar(creditos);
			return bloque;
		}
		const filas = crearElemento(documento, 'div', 'persona-filas');
		filas.setAttribute('role', 'list');
		filas.setAttribute('aria-label', nombreLista);
		const nodos = [];
		for (const credito of creditos) {
			const fila = crearNodoFilaCredito(documento);
			pintarFilaCredito(fila, credito, contexto);
			fila.tabIndex = -1;
			const nodo = crearElemento(documento, 'div');
			nodo.setAttribute('role', 'listitem');
			nodo.appendChild(fila);
			nodos.push(fila);
			filas.appendChild(nodo);
		}
		let activoFila = 0;
		const enfocarFila = (destino) => {
			if (!nodos.length) return;
			activoFila = Math.max(0, Math.min(nodos.length - 1, destino));
			nodos.forEach((nodo, indice) => {
				nodo.tabIndex = indice === activoFila ? 0 : -1;
			});
			if (typeof nodos[activoFila].focus === 'function') {
				nodos[activoFila].focus({ preventScroll: true });
			}
		};
		nodos.forEach((nodo, indice) => {
			nodo.addEventListener('keydown', (evento) => {
				let destino = indice;
				if (evento.key === 'ArrowDown') destino = indice + 1;
				else if (evento.key === 'ArrowUp') destino = indice - 1;
				else if (evento.key === 'Home') destino = 0;
				else if (evento.key === 'End') destino = nodos.length - 1;
				else if (evento.key === 'PageDown') destino = indice + 10;
				else if (evento.key === 'PageUp') destino = indice - 10;
				else return;
				evento.preventDefault();
				enfocarFila(destino);
			});
		});
		if (nodos.length) nodos[0].tabIndex = 0;
		bloque.appendChild(filas);
		return bloque;
	}

	desmontar() {
		if (this.destruido) return;
		this.destruido = true;
		if (this.desuscribir) this.desuscribir();
		this.destruirVirtuales();
		this.raiz.remove();
	}
}

export function montarPersona(opciones) {
	return new VistaPersona(opciones).iniciar();
}
