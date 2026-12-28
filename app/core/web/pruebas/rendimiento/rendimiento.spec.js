// Pruebas de rendimiento del frontend con Chromium sin ventana contra el
// núcleo y el espejo local. Miden los siete objetivos de ARQUITECTURA y los
// puntos 4-6 de frontend-vistas; fallan si alguno no se cumple.
import { expect, test } from '@playwright/test';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';

import {
	abrirPagina,
	CAPTURAS,
	comprobarSinEfectosVisuales,
	crearContexto,
	dormir,
	esperarRedTranquila,
	leerEstado,
	medirClickSelector,
	navegarSPA,
	observarVersionNucleo,
	pedirJSON,
	percentil,
	leerVigiaPortadas,
	portadasPrimeraPantallaPintadas,
	vigilarPortadas,
	vigilarRed,
} from './apoyo.js';

const estado = leerEstado();
const SQLITE = path.join(estado.raiz, 'build', 'bin', 'sqlite3');
const LIB_PELIS = 'plex:library:2';
const LIB_DOCUS = 'plex:library:5';
const LIB_SERIES = 'plex:library:3';
const LIB_MUSICA = 'plex:library:18';

async function conContexto(browser, fn) {
	const contexto = await crearContexto(browser);
	try {
		return await fn(contexto);
	} finally {
		await contexto.close();
	}
}

async function calentarNavegador(contexto, url, conPortadas = false) {
	const page = await abrirPagina(contexto, url, '.tarjeta');
	await page.waitForFunction(() => {
		const texto = localStorage.getItem('bibliotecario.manifiesto');
		if (!texto) return false;
		try {
			return !!JSON.parse(texto).version;
		} catch {
			return false;
		}
	});
	if (conPortadas) await portadasPrimeraPantallaPintadas(page, 5000);
	await page.waitForFunction(() => !!localStorage.getItem('bibliotecario.instantanea'), null, { timeout: 10_000 });
	await page.close();
}

function selectorRailBiblioteca(id) {
	return `#rail a[href="/biblioteca/${id}"]`;
}

function medirP95(valores, limite, etiqueta) {
	const p95 = percentil(valores, 95);
	console.log(`[medido] ${etiqueta}: p95 ${p95.toFixed(1)} ms (${valores.length} muestras; límite ${limite} ms)`);
	expect(p95, `${etiqueta}: p95 ${p95.toFixed(1)} ms`).toBeLessThanOrEqual(limite);
	return p95;
}

async function prepararCopiaActualizada() {
	const destino = path.join(estado.trabajo, 'plex-actualizado.db');
	fs.copyFileSync(path.join(estado.raiz, 'tmp', 'plex.db'), destino);
	const nuevo = estado.newTitle.replaceAll("'", "''");
	// La copia conserva índices y disparadores FTS de Plex que usan la
	// intercalación ICU (o el tokenizador collating, también ICU) que sqlite3
	// no trae aquí; se quitan solo en la copia para poder cambiar el título.
	const sql = `drop index if exists index_title_sort_icu;
drop trigger if exists fts4_metadata_titles_before_update_icu;
drop trigger if exists fts4_metadata_titles_after_update_icu;
update metadata_items set title = '${nuevo}', title_sort = '${nuevo}' where id = ${estado.movieRowId}`;
	const resultado = spawnSync(SQLITE, [destino, sql], { encoding: 'utf8' });
	if (resultado.error) throw resultado.error;
	if (resultado.status !== 0) throw new Error(`sqlite3 falló: ${resultado.stderr}`);
	fs.renameSync(destino, path.join(estado.trabajo, 'plex.db'));
}

test('objetivo 1: arranque con caché local (rejilla en 200 ms o menos)', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const url = `${estado.mirrorURL}/`;
		await calentarNavegador(contexto, url);
		const page = await contexto.newPage();
		await page.goto(url, { waitUntil: 'load' });
		await page.waitForFunction(
			() => performance.getEntriesByName('bib:ruta-pintada').length > 0
				&& document.querySelectorAll('.tarjeta').length > 0,
			null,
			{ timeout: 10_000 },
		);
		// La primera rejilla visible es la instantánea (js/instantanea.js) si la hay; la real la sustituye sin cambios.
		// La instantánea cuenta desde que el navegador la pinta de verdad (primer pintado con contenido), no desde que entra en el DOM.
		const { ms, instantanea, real } = await page.evaluate(() => {
			const primera = (nombre) => {
				const marcas = performance.getEntriesByName(nombre);
				return marcas.length ? Math.min(...marcas.map((marca) => marca.startTime)) : null;
			};
			const fcp = primera('first-contentful-paint');
			const marcaInstantanea = primera('bib:instantanea-pintada');
			const instantanea = marcaInstantanea === null ? null : Math.max(marcaInstantanea, fcp ?? Infinity);
			const real = primera('bib:ruta-pintada');
			return { ms: instantanea === null ? real : Math.min(instantanea, real), instantanea, real };
		});
		console.log(`[medido] objetivo 1: ${ms.toFixed(1)} ms desde el inicio de la navegación (límite 200 ms); instantánea ${instantanea === null ? 'no usada' : `${instantanea.toFixed(1)} ms`}, pantalla real ${real.toFixed(1)} ms`);
		expect(instantanea, 'el arranque con caché local debe pintar la instantánea').not.toBeNull();
		expect(ms, `primera rejilla pintada en ${ms.toFixed(1)} ms`).toBeLessThanOrEqual(200);
	});
});

test('objetivo 6: portadas de la primera pantalla de Películas (300 ms tras el primer pintado)', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const url = `${estado.mirrorURL}/`;
		await calentarNavegador(contexto, url, true);
		const page = await contexto.newPage();
		await vigilarPortadas(page);
		await page.goto(url, { waitUntil: 'load' });
		const cubiertas = await leerVigiaPortadas(page, 5000);
		const pintados = await page.evaluate(() => {
			const entries = window.__paint.length
				? window.__paint
				: performance.getEntriesByType('paint').map((e) => ({ name: e.name, startTime: e.startTime }));
			return entries;
		});
		if (!pintados.length) throw new Error('no hay entradas de paint para medir el primer pintado');
		const primerPintado = Math.min(...pintados.map((e) => e.startTime));
		// Cargadas antes del primer pintado = pintadas en él: diferencia 0.
		const delta = Math.max(0, cubiertas.tiempo - primerPintado);
		const origen = cubiertas.deInstantanea ? 'instantánea' : 'pantalla real';
		console.log(`[medido] objetivo 6: portadas de ${cubiertas.tarjetas} tarjetas (${origen}) pintadas a ${cubiertas.tiempo.toFixed(1)} ms; primer pintado ${primerPintado.toFixed(1)} ms; diferencia ${delta.toFixed(1)} ms (límite 300 ms); ${cubiertas.cambio === null ? 'sin instantánea' : `cambio a pantalla real a ${cubiertas.cambio.toFixed(1)} ms con ${cubiertas.faltanEnCambio} portadas sin cargar`}`);
		expect(delta, `portadas pintadas ${delta.toFixed(1)} ms tras el primer pintado`).toBeLessThanOrEqual(300);
		// Al quitar la instantánea, las portadas reales ya están: no se vuelve al color de fondo.
		expect(cubiertas.faltanEnCambio, 'portadas sin cargar en el fotograma del cambio a la pantalla real').toBe(0);
	});
});

test('objetivo 2: cambiar de biblioteca, abrir ficha y volver atrás (p95 50 ms o menos)', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		await page.waitForSelector(selectorRailBiblioteca(LIB_DOCUS));
		await page.waitForSelector(selectorRailBiblioteca(LIB_PELIS));
		const bibliotecas = [];
		const fichas = [];
		const atras = [];
		let actual = LIB_PELIS;
		for (let i = 0; i < 20; i++) {
			const destino = actual === LIB_PELIS ? LIB_DOCUS : LIB_PELIS;
			bibliotecas.push(await medirClickSelector(page, selectorRailBiblioteca(destino)));
			await page.waitForSelector('#vista-in .tarjeta');
			fichas.push(await medirClickSelector(page, '#vista-in .tarjeta'));
			await page.waitForFunction(() => !document.getElementById('atras').disabled);
			atras.push(await medirClickSelector(page, '#atras'));
			await page.waitForSelector('#vista-in .tarjeta');
			actual = destino;
		}
		const p95Bibliotecas = medirP95(bibliotecas, 50, 'objetivo 2 cambiar de biblioteca');
		const p95Fichas = medirP95(fichas, 50, 'objetivo 2 abrir ficha');
		const p95Atras = medirP95(atras, 50, 'objetivo 2 volver atrás');
		console.log(`[medido] objetivo 2: biblioteca ${p95Bibliotecas.toFixed(1)} ms, ficha ${p95Fichas.toFixed(1)} ms, atrás ${p95Atras.toFixed(1)} ms (p95 de 20 cada uno; límite 50 ms)`);
	});
});

test('objetivo 3: búsqueda en todo el catálogo (p95 50 ms o menos de la tecla al pintado)', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		await page.evaluate(() => {
			window.__medidasBusqueda = [];
			window.__inicioBusqueda = null;
			document.addEventListener('keydown', (evento) => {
				if (evento.target && evento.target.id === 'q' && evento.key && evento.key.length === 1) {
					window.__inicioBusqueda = performance.now();
				}
			}, true);
			const q = document.getElementById('q');
			q.addEventListener('input', () => {
				if (window.__inicioBusqueda === null) return;
				const marcas = performance.getEntriesByName('bib:ruta-pintada');
				window.__medidasBusqueda.push(marcas.length
					? marcas[marcas.length - 1].startTime - window.__inicioBusqueda
					: NaN);
				window.__inicioBusqueda = null;
			});
		});
		const letras = ['a', 'e', 'o', 's', 'r', 'n', 'l', 'c', 'd', 't', 'm', 'p', 'u', 'i', 'b', 'g', 'v', 'f', 'h', 'z'];
		for (let i = 0; i < letras.length; i++) {
			await page.locator('#q').fill('');
			await page.locator('#q').focus();
			await page.evaluate(() => { window.__inicioBusqueda = null; });
			await page.keyboard.press(letras[i]);
			await page.waitForFunction((esperadas) => window.__medidasBusqueda.length >= esperadas, i + 1, { timeout: 3000 });
		}
		const medidas = await page.evaluate(() => window.__medidasBusqueda);
		if (medidas.some((v) => !Number.isFinite(v))) {
			throw new Error(`medidas de búsqueda inválidas: ${JSON.stringify(medidas)}`);
		}
		const p95 = medirP95(medidas, 50, 'objetivo 3 búsqueda (tecla a pintado)');
		console.log(`[medido] objetivo 3: p95 ${p95.toFixed(1)} ms de la tecla al pintado (20 teclas; límite 50 ms)`);
	});
});

test('objetivo 4: scroll por las 6.460 películas sin tareas largas de más de 50 ms', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		const cuenta = await page.locator('.bib-cuenta').textContent();
		console.log(`[medido] objetivo 4: biblioteca ${cuenta}`);
		await page.evaluate(() => { window.__longtasks = []; });
		const recorrido = await page.evaluate(async () => {
			const vista = document.getElementById('vista');
			const paso = Math.max(600, Math.floor(vista.clientHeight * 1.2));
			let maxIndice = -1;
			let vueltas = 0;
			const mirar = () => {
				for (const tarjeta of document.querySelectorAll('.tarjeta[data-indice]')) {
					const indice = Number(tarjeta.dataset.indice);
					if (Number.isFinite(indice) && indice > maxIndice) maxIndice = indice;
				}
			};
			vista.scrollTop = 0;
			await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
			mirar();
			while (vista.scrollTop < vista.scrollHeight - vista.clientHeight - 1) {
				vista.scrollTop = Math.min(vista.scrollHeight - vista.clientHeight, vista.scrollTop + paso);
				await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
				mirar();
				vueltas++;
				if (vueltas > 5000) throw new Error('demasiadas vueltas al recorrer el scroll');
			}
			return {
				maxIndice,
				vueltas,
				alto: vista.scrollHeight,
				filas: document.querySelector('.bib-virtual')?.getAttribute('aria-rowcount') || '',
			};
		});
		const tareas = await page.evaluate(() => window.__longtasks.filter((tarea) => tarea.duration > 50));
		const maxima = tareas.reduce((max, tarea) => Math.max(max, tarea.duration), 0);
		console.log(`[medido] objetivo 4: ${recorrido.vueltas} pasos, maxIndice ${recorrido.maxIndice}, tareas largas >50 ms: ${tareas.length}, máxima ${maxima.toFixed(1)} ms`);
		expect(recorrido.maxIndice, 'no se recorrió hasta la última película').toBeGreaterThanOrEqual(6459);
		expect(tareas, `tareas largas durante el scroll: ${JSON.stringify(tareas)}`).toEqual([]);
	});
});

test('criterio 4: navegación con teclado de la rejilla conserva foco y scroll', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		await page.locator('#vista-in .tarjeta').first().focus();
		await page.keyboard.press('ArrowRight');
		await page.keyboard.press('ArrowDown');
		await page.keyboard.press('ArrowDown');
		const antes = await page.evaluate(() => {
			const activo = document.activeElement;
			return {
				id: activo && activo.dataset ? activo.dataset.elemento : null,
				scroll: document.getElementById('vista').scrollTop,
			};
		});
		expect(antes.id, 'no hay tarjeta enfocada tras mover el teclado').toBeTruthy();
		await page.keyboard.press('Enter');
		await page.waitForFunction(() => location.pathname.startsWith('/elemento/'), null, { timeout: 15_000 });
		await page.waitForSelector('.ficha', { timeout: 15_000 });
		await page.keyboard.press('Alt+ArrowLeft');
		await page.waitForFunction(() => location.pathname.startsWith('/biblioteca/'), null, { timeout: 15_000 });
		await page.waitForSelector('#vista-in .tarjeta', { timeout: 15_000 });
		await dormir(100);
		const despues = await page.evaluate(() => {
			const activo = document.activeElement;
			return {
				id: activo && activo.dataset ? activo.dataset.elemento : null,
				scroll: document.getElementById('vista').scrollTop,
			};
		});
		console.log(`[medido] criterio 4: foco ${antes.id} → ${despues.id}, scroll ${antes.scroll} → ${despues.scroll}`);
		expect(despues.id).toBe(antes.id);
		expect(Math.abs(despues.scroll - antes.scroll), `scroll cambió de ${antes.scroll} a ${despues.scroll}`).toBeLessThanOrEqual(1);
	});
});

test('criterios 5 y 6: estilos sin efectos prohibidos y capturas de todas las vistas', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		fs.mkdirSync(CAPTURAS, { recursive: true });
		const peliculas = await pedirJSON(`${estado.coreURL}/api/biblioteca/items?library=${LIB_PELIS}&kind=movie&sort=title&limit=1`);
		const movieId = peliculas.items && peliculas.items[0] && peliculas.items[0].id;
		if (!movieId) throw new Error('no se encontró una película para la captura');
		const series = await pedirJSON(`${estado.coreURL}/api/biblioteca/items?library=${LIB_SERIES}&kind=show&sort=title&limit=1`);
		const showId = series.items && series.items[0] && series.items[0].id;
		if (!showId) throw new Error('no se encontró una serie para la captura');
		const detalleSerie = await pedirJSON(`${estado.coreURL}/api/biblioteca/items/${showId}`);
		const temporada = (detalleSerie.children || []).find((h) => h.child_count > 0) || (detalleSerie.children || [])[0];
		if (!temporada) throw new Error(`la serie ${showId} no tiene temporadas`);
		const discos = await pedirJSON(`${estado.coreURL}/api/biblioteca/items?library=${LIB_MUSICA}&kind=album&limit=20`);
		const album = ((discos.items || []).find((a) => a.child_count > 0)) || ((discos.items || [])[0]);
		if (!album) throw new Error('no se encontró un álbum para la captura');

		const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		const vistaActual = await page.evaluate(() => location.pathname + location.search);
		if (vistaActual !== `/biblioteca/${LIB_PELIS}`) {
			await navegarSPA(page, `/biblioteca/${LIB_PELIS}`);
		}
		const vistas = [
			{
				nombre: 'biblioteca-rejilla',
				ruta: `/biblioteca/${LIB_PELIS}`,
				espera: '.bib-virtual .tarjeta',
				listo: () => document.querySelectorAll('.bib-virtual .tarjeta').length > 0,
			},
			{
				nombre: 'biblioteca-lista',
				ruta: `/biblioteca/${LIB_PELIS}?vista=lista`,
				espera: '.bib-virtual .fila-bib',
				listo: () => document.querySelectorAll('.bib-virtual .fila-bib').length > 0,
			},
			{
				nombre: 'ficha-pelicula',
				ruta: `/elemento/${movieId}`,
				espera: '.ficha .ficha-titulo',
				listo: () => document.querySelector('.ficha .ficha-titulo')?.textContent.trim().length > 0
					&& !document.querySelector('.ficha .panel-carga'),
			},
			{
				nombre: 'serie',
				ruta: `/elemento/${showId}`,
				espera: '.ficha-serie .ficha-titulo',
				listo: () => document.querySelector('.ficha-serie .ficha-titulo')?.textContent.trim().length > 0,
			},
			{
				nombre: 'temporada',
				ruta: `/elemento/${temporada.id}`,
				espera: '.ficha-serie .ficha-titulo',
				listo: () => document.querySelector('.ficha-serie .ficha-episodios, .ficha-serie .ficha-vacio') !== null,
			},
			{
				nombre: 'album',
				ruta: `/elemento/${album.id}`,
				espera: '.ficha-musica .ficha-titulo',
				listo: () => document.querySelector('.ficha-musica .ficha-pistas, .ficha-musica .ficha-vacio') !== null,
			},
			{
				nombre: 'busqueda',
				ruta: '/buscar?q=la',
				espera: '.busqueda',
				listo: () => document.querySelectorAll('.busqueda .fila-res').length > 0 || document.querySelector('.busqueda .vacio') !== null,
			},
			{
				nombre: 'compresion',
				ruta: '/compresion',
				espera: '.compresion',
				listo: () => document.querySelectorAll('.compresion .fila-comp:not(.vacia)').length > 0,
			},
			{
				nombre: 'estado',
				ruta: '/estado',
				espera: '.estado',
				listo: () => [...document.querySelectorAll('.estado .estado-valor')].some((el) => el.textContent.trim() && el.textContent.trim() !== '—'),
			},
		];
		const infracciones = [];
		for (const vista of vistas) {
			const pendientes = vigilarRed(page);
			await navegarSPA(page, vista.ruta);
			await page.waitForSelector(vista.espera, { state: 'attached', timeout: 15_000 });
			await page.waitForFunction(vista.listo, null, { timeout: 15_000 }).catch(() => {});
			await esperarRedTranquila(pendientes, 150, 3000);
			await page.evaluate(() => document.fonts.ready);
			await dormir(80);
			const fallos = await comprobarSinEfectosVisuales(page);
			for (const fallo of fallos) infracciones.push(`${vista.nombre}: ${fallo}`);
			await page.screenshot({ path: path.join(CAPTURAS, `${vista.nombre}.png`) });
			console.log(`[medido] criterio 6: captura ${vista.nombre}.png`);
		}
		console.log(`[medido] criterio 5: infractores de estilos ${infracciones.length}`);
		expect(infracciones, `efectos prohibidos en nodos pintados: ${infracciones.slice(0, 10).join(' | ')}`).toEqual([]);
	});
});

test('objetivo 5: actualización mientras se navega (versión en 5 s, ancla, foco, búsqueda y sin tareas largas)', async ({ browser }) => {
	await conContexto(browser, async (contexto) => {
		const pageA = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		const pageB = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
		await pageB.locator('#q').fill('la');
		await pageB.waitForFunction(
			() => location.pathname === '/buscar' && (document.querySelectorAll('.busqueda .fila-res').length > 0 || document.querySelector('.busqueda .vacio') !== null),
			null,
			{ timeout: 10_000 },
		);
		const ancla = await pageA.evaluate(async () => {
			const vista = document.getElementById('vista');
			vista.scrollTop = 120000;
			await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
			const vr = vista.getBoundingClientRect();
			const tarjetas = [...document.querySelectorAll('.tarjeta[data-elemento]')].filter((tarjeta) => {
				const r = tarjeta.getBoundingClientRect();
				return r.top >= vr.top && r.top < vr.bottom;
			});
			if (!tarjetas.length) throw new Error('no hay tarjeta visible en el punto de scroll del ancla');
			const elegida = tarjetas[0];
			elegida.focus({ preventScroll: true });
			return {
				id: elegida.dataset.elemento,
				top: elegida.getBoundingClientRect().top,
				scrollTop: vista.scrollTop,
				focoId: document.activeElement && document.activeElement.dataset
					? document.activeElement.dataset.elemento
					: null,
			};
		});
		expect(ancla.focoId, 'no se pudo enfocar la tarjeta ancla').toBe(ancla.id);
		const busqueda = await pageB.evaluate(() => {
			const q = document.getElementById('q');
			q.focus();
			if (typeof q.setSelectionRange === 'function') q.setSelectionRange(1, 2);
			return {
				texto: q.value,
				focoId: document.activeElement ? document.activeElement.id : null,
				seleccion: [q.selectionStart, q.selectionEnd],
			};
		});
		expect(busqueda.texto).toBe('la');
		expect(busqueda.focoId).toBe('q');

		const estadoAntes = await pedirJSON(`${estado.coreURL}/api/core/status`);
		const versionVieja = estadoAntes.sync.version;
		await Promise.all([pageA.evaluate(() => {
			performance.clearMarks('bib:version-aplicada');
			window.__longtasks = [];
		}), pageB.evaluate(() => {
			performance.clearMarks('bib:version-aplicada');
			window.__longtasks = [];
		})]);

		prepararCopiaActualizada();
		const observador = await observarVersionNucleo(`${estado.coreURL}/api/biblioteca/sync/events`, versionVieja, 120_000);
		const inicioPost = Date.now();
		const respuesta = await fetch(`${estado.coreURL}/api/biblioteca/refresh`, { method: 'POST' });
		expect(respuesta.status, 'POST /api/biblioteca/refresh').toBe(202);
		let versionNueva;
		let tiempoNucleo;
		try {
			const anuncio = await observador.promesa;
			versionNueva = anuncio.version;
			tiempoNucleo = anuncio.tiempo;
		} finally {
			observador.cerrar();
		}
		await Promise.all([
			pageA.waitForFunction(() => performance.getEntriesByName('bib:version-aplicada').length > 0, null, { timeout: 15_000 }),
			pageB.waitForFunction(() => performance.getEntriesByName('bib:version-aplicada').length > 0, null, { timeout: 15_000 }),
		]);
		const tiempoAplicado = Date.now();
		const msNucleoAUi = Math.max(0, tiempoAplicado - tiempoNucleo);
		const msPostAUi = tiempoAplicado - inicioPost;
		console.log(`[medido] objetivo 5: versión nueva anunciada por el núcleo tras ${tiempoNucleo - inicioPost} ms; núcleo → interfaz ${msNucleoAUi} ms (límite 5000 ms); POST → interfaz ${msPostAUi} ms`);
		expect(msNucleoAUi, `la versión nueva tardó ${msNucleoAUi} ms en llegar a la interfaz`).toBeLessThanOrEqual(5000);

		await dormir(100);
		const despuesA = await pageA.evaluate((id) => {
			const vista = document.getElementById('vista');
			const activo = document.activeElement;
			const tarjeta = [...document.querySelectorAll('.tarjeta[data-elemento]')]
				.find((nodo) => nodo.dataset.elemento === id) || null;
			return {
				encontrada: !!tarjeta,
				top: tarjeta ? tarjeta.getBoundingClientRect().top : null,
				scrollTop: vista.scrollTop,
				focoId: activo && activo.dataset ? (activo.dataset.elemento ?? null) : null,
				activo: activo ? (activo.id || activo.tagName) : null,
				version: (() => {
					try { return JSON.parse(localStorage.getItem('bibliotecario.manifiesto')).version; } catch { return ''; }
				})(),
			};
		}, ancla.id);
		const despuesB = await pageB.evaluate(() => {
			const q = document.getElementById('q');
			const activo = document.activeElement;
			return {
				texto: q.value,
				focoId: activo ? activo.id : null,
				seleccion: [q.selectionStart, q.selectionEnd],
				version: (() => {
					try { return JSON.parse(localStorage.getItem('bibliotecario.manifiesto')).version; } catch { return ''; }
				})(),
			};
		});
		console.log(`[medido] objetivo 5: ancla ${ancla.id} top ${ancla.top.toFixed(1)} → ${despuesA.top === null ? 'ausente' : despuesA.top.toFixed(1)} px; foco A ${ancla.focoId} → ${despuesA.focoId}; foco B ${busqueda.focoId} → ${despuesB.focoId}; texto “${busqueda.texto}” → “${despuesB.texto}”`);
		expect(despuesA.encontrada, 'la tarjeta ancla desapareció tras la actualización').toBe(true);
		expect(Math.abs(despuesA.top - ancla.top), `el ancla se movió ${(despuesA.top - ancla.top).toFixed(1)} px`).toBeLessThanOrEqual(1);
		expect(despuesA.focoId).toBe(ancla.focoId);
		expect(despuesB.texto).toBe(busqueda.texto);
		expect(despuesB.focoId).toBe('q');
		expect(despuesB.seleccion).toEqual(busqueda.seleccion);
		expect(despuesA.version).toBe(versionNueva);
		expect(despuesB.version).toBe(versionNueva);

		const tareasA = await pageA.evaluate(() => window.__longtasks.filter((tarea) => tarea.duration > 50));
		const tareasB = await pageB.evaluate(() => window.__longtasks.filter((tarea) => tarea.duration > 50));
		const todas = [...tareasA, ...tareasB];
		const maxima = todas.reduce((max, tarea) => Math.max(max, tarea.duration), 0);
		console.log(`[medido] objetivo 5: tareas largas >50 ms: ${todas.length}, máxima ${maxima.toFixed(1)} ms`);
		expect(todas, `tareas largas durante la actualización: ${JSON.stringify(todas)}`).toEqual([]);

		await pageA.locator('#q').fill(estado.newTitle);
		await pageA.waitForFunction(
			(titulo) => [...document.querySelectorAll('.res-titulo')].some((el) => el.textContent.includes(titulo)),
			estado.newTitle,
			{ timeout: 5000 },
		);
		console.log(`[medido] objetivo 5: título actualizado visible en la búsqueda: “${estado.newTitle}”`);
	});
});

test('objetivo 7: con el núcleo caído arranca y navega desde el espejo', async ({ browser }) => {
	let coreCaido = false;
	try {
		if (Number.isInteger(estado.corePid)) {
			try {
				process.kill(estado.corePid, 'SIGTERM');
			} catch {
				// Ya estaba caído.
			}
		}
		const finNucleo = Date.now() + 10_000;
		while (Date.now() < finNucleo) {
			try {
				await fetch(`${estado.coreURL}/api/core/status`);
				await dormir(100);
			} catch {
				coreCaido = true;
				break;
			}
		}
		expect(coreCaido, 'el núcleo no se detuvo').toBe(true);
		let espejoSinConexion = false;
		const finEspejo = Date.now() + 15_000;
		while (Date.now() < finEspejo) {
			try {
				const mirror = await pedirJSON(`${estado.mirrorURL}/api/local/status`);
				if (mirror.nas === 'sin_conexion') {
					espejoSinConexion = true;
					break;
				}
			} catch {
				// El espejo aún no responde.
			}
			await dormir(250);
		}
		expect(espejoSinConexion, 'el espejo no reflejó la caída del núcleo').toBe(true);

		await conContexto(browser, async (contexto) => {
			const page = await abrirPagina(contexto, `${estado.mirrorURL}/`, '.tarjeta');
			await page.waitForFunction(
				() => document.querySelectorAll('.tarjeta').length > 0
					&& document.querySelector('.estado-texto')?.textContent.includes('Sin conexión con el NAS'),
				null,
				{ timeout: 10_000 },
			);
			const indicador = await page.locator('.estado-texto').textContent();
			expect(indicador).toContain('Sin conexión con el NAS');
			const tituloPelis = await page.locator('.titulo-vista').textContent();
			expect(tituloPelis).toContain('PELIS');
			await page.locator(selectorRailBiblioteca(LIB_SERIES)).click();
			await page.waitForFunction(
				() => document.querySelector('.titulo-vista')?.textContent.includes('SERIES')
					&& document.querySelectorAll('.tarjeta').length > 0,
				null,
				{ timeout: 10_000 },
			);
			await page.locator('#vista-in .tarjeta').first().click();
			await page.waitForSelector('.ficha .ficha-titulo');
			const tituloFicha = await page.locator('.ficha .ficha-titulo').first().textContent();
			expect(tituloFicha.trim().length).toBeGreaterThan(0);
			await page.locator(`#atras`).click();
			await page.waitForSelector('#vista-in .tarjeta');
			await page.locator('#q').fill('the');
			await page.waitForFunction(
				() => document.querySelectorAll('.busqueda .fila-res').length > 0 || document.querySelector('.busqueda .vacio') !== null,
				null,
				{ timeout: 10_000 },
			);
			console.log(`[medido] objetivo 7: indicador “${indicador}”; biblioteca y ficha desde el espejo; búsqueda con resultados`);
		});
	} finally {
		// El núcleo se queda caído para el resto de la ejecución (la prueba va al final).
		if (!coreCaido) {
			try { process.kill(estado.corePid, 'SIGTERM'); } catch { /* ya está */ }
		}
	}
});
