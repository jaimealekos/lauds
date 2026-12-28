// Utilidades compartidas por el montaje y las pruebas de rendimiento.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const RAIZ = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../../..');
export const TRABAJO = path.join(RAIZ, 'tmp', 'rendimiento-pruebas');
export const ESTADO = path.join(TRABAJO, 'estado.json');
export const CAPTURAS = path.join(RAIZ, 'core', 'web', 'pruebas', 'capturas');

export function leerEstado() {
	if (!fs.existsSync(ESTADO)) {
		throw new Error(`falta ${ESTADO}; ejecuta las pruebas con Playwright (globalSetup lo crea)`);
	}
	return JSON.parse(fs.readFileSync(ESTADO, 'utf8'));
}

export function dormir(ms) {
	return new Promise((resolve) => setTimeout(resolve, ms));
}

export async function pedirJSON(url, opciones = {}) {
	const respuesta = await fetch(url, opciones);
	const texto = await respuesta.text();
	if (!respuesta.ok) {
		throw new Error(`${opciones.method || 'GET'} ${url} → HTTP ${respuesta.status}: ${texto.slice(0, 300)}`);
	}
	try {
		return JSON.parse(texto);
	} catch (error) {
		throw new Error(`${url} no devolvió JSON: ${error.message}`);
	}
}

export function percentil(valores, p = 95) {
	if (!valores.length) return NaN;
	const ordenados = [...valores].sort((a, b) => a - b);
	const indice = Math.max(0, Math.min(ordenados.length - 1, Math.ceil((p / 100) * ordenados.length) - 1));
	return ordenados[indice];
}

// Observadores que tienen que estar instalados antes de que arranque la app.
export const OBSERVADORES_INICIALES = () => {
	window.__longtasks = [];
	window.__paint = [];
	try {
		new PerformanceObserver((lista) => {
			for (const entrada of lista.getEntries()) {
				window.__longtasks.push({ startTime: entrada.startTime, duration: entrada.duration });
			}
		}).observe({ type: 'longtask', buffered: true });
	} catch (error) {
		console.warn('No se pudo observar longtask:', error);
	}
	try {
		new PerformanceObserver((lista) => {
			for (const entrada of lista.getEntries()) {
				window.__paint.push({ name: entrada.name, startTime: entrada.startTime });
			}
		}).observe({ type: 'paint', buffered: true });
	} catch (error) {
		console.warn('No se pudo observar paint:', error);
	}
};

export async function crearContexto(navegador) {
	const contexto = await navegador.newContext({
		viewport: { width: 1440, height: 900 },
		deviceScaleFactor: 1,
		locale: 'es-ES',
	});
	await contexto.addInitScript(OBSERVADORES_INICIALES);
	return contexto;
}

// Cuenta peticiones pendientes de una página ignorando los SSE, que siguen
// abiertos toda la sesión.
export function vigilarRed(page) {
	const pendientes = new Set();
	page.on('request', (peticion) => {
		if (/\/api\/(sync|local)\/events(?:\?|$)/.test(peticion.url())) return;
		pendientes.add(peticion);
	});
	page.on('requestfinished', (peticion) => pendientes.delete(peticion));
	page.on('requestfailed', (peticion) => pendientes.delete(peticion));
	return pendientes;
}

export async function esperarRedTranquila(pendientes, calmaMs = 250, maxMs = 5000) {
	const inicio = Date.now();
	let ultimaActividad = Date.now();
	let tamanoPrevio = pendientes.size;
	while (Date.now() - inicio < maxMs) {
		if (pendientes.size === 0) {
			if (Date.now() - ultimaActividad >= calmaMs) return;
		} else {
			ultimaActividad = Date.now();
		}
		if (pendientes.size !== tamanoPrevio) {
			tamanoPrevio = pendientes.size;
			ultimaActividad = Date.now();
		}
		await dormir(50);
	}
}

export async function abrirPagina(contexto, url, selector, opciones = {}) {
	const page = await contexto.newPage();
	const pendientes = vigilarRed(page);
	await page.goto(url, { waitUntil: 'load', timeout: opciones.timeout || 30_000 });
	if (selector) {
		await page.waitForSelector(selector, { state: 'attached', timeout: opciones.selectorTimeout || 20_000 });
	}
	if (opciones.tranquila !== false) {
		await esperarRedTranquila(pendientes, opciones.calmaMs ?? 250, opciones.maxEspera ?? 6000);
	}
	return page;
}

export async function medirClickSelector(page, selector) {
	try {
		return await page.evaluate(async (sel) => {
			const elemento = document.querySelector(sel);
			if (!elemento) throw new Error(`no existe el elemento ${sel}`);
			const antes = performance.getEntriesByName('bib:ruta-pintada').length;
			const inicio = performance.now();
			elemento.click();
			const plazo = performance.now() + 1000;
			while (performance.now() < plazo) {
				const marcas = performance.getEntriesByName('bib:ruta-pintada');
				if (marcas.length > antes) return marcas[marcas.length - 1].startTime - inicio;
				await new Promise((resolve) => setTimeout(resolve, 0));
			}
			throw new Error(`no apareció bib:ruta-pintada tras clic en ${sel}`);
		}, selector);
	} catch (error) {
		if (/Execution context was destroyed|navigat/i.test(error.message)) {
			throw new Error(`el clic en ${selector} recargó la página en lugar de navegar dentro de la aplicación`);
		}
		throw error;
	}
}

// Navega dentro de la aplicación con un clic sintético en un enlace, como
// haría cualquier enlace interno de la interfaz.
export async function navegarSPA(page, ruta) {
	try {
		await page.evaluate((destino) => {
			const actual = location.pathname + location.search;
			if (actual === destino) return;
			const enlace = document.createElement('a');
			enlace.href = destino;
			enlace.textContent = 'navegar';
			enlace.style.display = 'none';
			document.body.appendChild(enlace);
			enlace.click();
			enlace.remove();
		}, ruta);
	} catch (error) {
		if (/Execution context was destroyed|navigat/i.test(error.message)) {
			throw new Error(`navegar a ${ruta} recargó la página en lugar de hacerlo dentro de la aplicación`);
		}
		throw error;
	}
}

export async function portadasPrimeraPantallaPintadas(page, timeoutMs = 5000) {
	return page.evaluate(async (limite) => {
		const vista = document.getElementById('vista');
		if (!vista) throw new Error('no existe #vista');
		const plazo = performance.now() + limite;
		let ultimo = null;
		while (performance.now() < plazo) {
			const vr = vista.getBoundingClientRect();
			const tarjetas = [...document.querySelectorAll('.tarjeta')].filter((tarjeta) => {
				const r = tarjeta.getBoundingClientRect();
				return r.bottom > vr.top && r.top < vr.bottom && r.right > vr.left && r.left < vr.right;
			});
			const imgs = tarjetas.map((tarjeta) => tarjeta.querySelector('img'));
			if (tarjetas.length > 0 && imgs.every((img) => img && !img.hidden && img.complete && img.naturalWidth > 0)) {
				await Promise.all(imgs.map((img) => (typeof img.decode === 'function' ? img.decode().catch(() => {}) : Promise.resolve())));
				await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
				return { tiempo: performance.now(), tarjetas: tarjetas.length };
			}
			ultimo = {
				tarjetas: tarjetas.length,
				imgs: imgs.map((img) => (img ? {
					hidden: img.hidden,
					complete: img.complete,
					ancho: img.naturalWidth,
					src: img.getAttribute('src'),
				} : null)),
			};
			await new Promise((resolve) => requestAnimationFrame(resolve));
		}
		throw new Error(`las portadas de la primera pantalla no se pintaron: ${JSON.stringify(ultimo)}`);
	}, timeoutMs);
}

// Vigía de portadas desde el primer fotograma (objetivo 6). Cuenta las tarjetas
// visibles de la instantánea (#instantanea, la pinta index.html antes que los
// módulos) y de la pantalla real (#app): lo que ve el usuario es la suma. En cada
// fotograma apunta cuántas tienen la portada cargada; el cambio de instantánea a
// pantalla real queda en el primer fotograma con tarjetas reales.
export async function vigilarPortadas(page) {
	await page.addInitScript(() => {
		const fotogramas = [];
		window.__portadas = fotogramas;
		const columna = () => {
			const vista = document.querySelector('#app #vista');
			const r = vista ? vista.getBoundingClientRect() : null;
			if (r && r.height > 0) return r;
			// Sin #vista real aún: la columna de contenido a la derecha del panel lateral.
			const panel = document.querySelector('#instantanea .rail, #app .rail');
			const izquierda = panel ? panel.getBoundingClientRect().right : 0;
			return { top: 0, bottom: innerHeight, left: izquierda, right: innerWidth };
		};
		const visibles = (raiz, zona) => [...document.querySelectorAll(`${raiz} .tarjeta`)].filter((t) => {
			const r = t.getBoundingClientRect();
			return r.width > 0 && r.bottom > zona.top && r.top < zona.bottom && r.right > zona.left && r.left < zona.right;
		});
		const cargada = (t) => {
			const img = t.querySelector('img');
			return !!img && !img.hidden && img.complete && img.naturalWidth > 0;
		};
		const paso = () => {
			const zona = columna();
			const instantanea = visibles('#instantanea', zona);
			const reales = visibles('#app', zona);
			const tarjetas = instantanea.concat(reales);
			fotogramas.push({
				t: performance.now(),
				instantanea: instantanea.length,
				reales: reales.length,
				realesCargadas: reales.filter(cargada).length,
				todas: tarjetas.length > 0 && tarjetas.every(cargada),
			});
			requestAnimationFrame(paso);
		};
		requestAnimationFrame(paso);
	});
}

// Lee el vigía: primer fotograma con todas las portadas visibles cargadas (y ya
// descodificadas), y cuántas portadas reales faltaban en el fotograma del cambio
// (0 si no hubo instantánea).
export async function leerVigiaPortadas(page, timeoutMs = 5000) {
	return page.evaluate(async (limite) => {
		const plazo = performance.now() + limite;
		const fotogramas = window.__portadas;
		if (!fotogramas) throw new Error('falta el vigía de portadas: llama antes a vigilarPortadas(page)');
		while (performance.now() < plazo) {
			const lleno = fotogramas.find((f) => f.todas);
			// Sin instantánea no hay cambio que vigilar: la pantalla real es la primera.
			const conInstantanea = fotogramas.some((f) => f.instantanea > 0);
			const cambio = conInstantanea ? fotogramas.find((f) => f.reales > 0 && f.instantanea === 0) : null;
			if (lleno && (cambio || !conInstantanea)) {
				const imgs = [...document.querySelectorAll('#app .tarjeta img')];
				await Promise.all(imgs.map((img) => img.decode().catch(() => {})));
				return {
					tiempo: lleno.t,
					tarjetas: lleno.instantanea + lleno.reales,
					deInstantanea: lleno.instantanea > 0,
					cambio: cambio ? cambio.t : null,
					faltanEnCambio: cambio ? cambio.reales - cambio.realesCargadas : 0,
				};
			}
			await new Promise((resolve) => requestAnimationFrame(resolve));
		}
		throw new Error(`las portadas de la primera pantalla no se pintaron: ${JSON.stringify(fotogramas.slice(-3))}`);
	}, timeoutMs);
}

export async function comprobarSinEfectosVisuales(page) {
	return page.evaluate(() => {
		const infractores = [];
		const nodos = [document.body, ...document.querySelectorAll('#app *')];
		const revisar = (elemento, pseudo) => {
			const estilo = getComputedStyle(elemento, pseudo);
			const fallos = [];
			if (estilo.backdropFilter && estilo.backdropFilter !== 'none') {
				fallos.push(`backdrop-filter=${estilo.backdropFilter}`);
			}
			if (estilo.filter && estilo.filter !== 'none') {
				fallos.push(`filter=${estilo.filter}`);
			}
			if (estilo.animationName && estilo.animationName !== 'none') {
				fallos.push(`animation-name=${estilo.animationName}`);
			}
			if (!fallos.length) return;
			const etiqueta = elemento.tagName ? elemento.tagName.toLowerCase() : 'nodo';
			const clase = typeof elemento.className === 'string' && elemento.className ? `.${elemento.className.trim().split(/\s+/).join('.')}` : '';
			const id = elemento.id ? `#${elemento.id}` : '';
			infractores.push(`${etiqueta}${id}${clase}${pseudo}: ${fallos.join(', ')}`);
		};
		for (const nodo of nodos) {
			if (!nodo) continue;
			revisar(nodo, null);
			for (const pseudo of ['::before', '::after']) {
				const estilo = getComputedStyle(nodo, pseudo);
				if (estilo.content && estilo.content !== 'none' && estilo.content !== 'normal') {
					revisar(nodo, pseudo);
				}
			}
		}
		return infractores;
	});
}

// Espera la siguiente versión distinta de versionVieja en el SSE del núcleo.
export async function observarVersionNucleo(url, versionVieja, timeoutMs = 120000) {
	const controlador = new AbortController();
	const respuesta = await fetch(url, {
		headers: { Accept: 'text/event-stream' },
		signal: controlador.signal,
	});
	if (!respuesta.ok || !respuesta.body) {
		throw new Error(`SSE del núcleo ${url} → HTTP ${respuesta.status}`);
	}
	let resolver;
	let rechazar;
	const promesa = new Promise((resolve, reject) => {
		resolver = resolve;
		rechazar = reject;
	});
	const temporizador = setTimeout(() => {
		controlador.abort();
		rechazar(new Error(`no llegó una versión nueva por ${url} en ${timeoutMs} ms`));
	}, timeoutMs);
	(async () => {
		const lector = respuesta.body.getReader();
		const decodificador = new TextDecoder();
		let buffer = '';
		try {
			while (true) {
				const { value, done } = await lector.read();
				if (done) break;
				buffer += decodificador.decode(value, { stream: true });
				let corte;
				while ((corte = buffer.indexOf('\n\n')) >= 0) {
					const bloque = buffer.slice(0, corte);
					buffer = buffer.slice(corte + 2);
					if (!bloque.includes('event: version')) continue;
					const coincidencia = bloque.match(/^data:\s*(.+)$/m);
					if (!coincidencia) continue;
					const version = coincidencia[1].trim();
					if (version && version !== versionVieja) {
						clearTimeout(temporizador);
						resolver({ version, tiempo: Date.now() });
						controlador.abort();
						return;
					}
				}
			}
			throw new Error('el SSE del núcleo terminó antes de anunciar una versión nueva');
		} catch (error) {
			if (controlador.signal.aborted && error && error.name === 'AbortError') return;
			clearTimeout(temporizador);
			rechazar(error);
		}
	})();
	return {
		promesa,
		cerrar() {
			controlador.abort();
		},
	};
}
