// Montaje de las pruebas de rendimiento: compila el núcleo y el lanzador del
// espejo, prepara una copia de tmp/plex.db, portadas de prueba si no existe
// la carpeta real de Plex, arranca un trabajador falso, el núcleo y el espejo,
// y espera a que el espejo tenga la caché completa.
import { spawn, spawnSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import zlib from 'node:zlib';

import { dormir, ESTADO, pedirJSON, RAIZ, TRABAJO } from './apoyo.js';

const GO = path.join(RAIZ, 'build', 'go', 'bin', 'go');
const SQLITE = path.join(RAIZ, 'build', 'bin', 'sqlite3');
const PLEX_ORIGINAL = path.join(RAIZ, 'tmp', 'plex.db');
const PORTADAS_CACHE = path.join(RAIZ, 'build', 'pruebas-rendimiento-plexdata');
const MARCADOR_PORTADAS = 'v1';

const procesos = [];

function puertoLibre() {
	return new Promise((resolve, reject) => {
		const servidor = net.createServer();
		servidor.unref();
		servidor.on('error', reject);
		servidor.listen(0, '127.0.0.1', () => {
			const puerto = servidor.address().port;
			servidor.close(() => resolve(puerto));
		});
	});
}

function compilar(directorio, paquete, salida, extra = []) {
	const resultado = spawnSync(GO, ['build', ...extra, '-o', salida, paquete], {
		cwd: directorio,
		env: {
			...process.env,
			CGO_ENABLED: '0',
			GOCACHE: path.join(RAIZ, 'build', 'go-cache'),
		},
		encoding: 'utf8',
	});
	if (resultado.error) throw resultado.error;
	if (resultado.status !== 0) {
		throw new Error(`no se pudo compilar ${paquete}:\n${resultado.stderr || resultado.stdout}`);
	}
}

function lanzar(comando, args, opciones) {
	const proceso = spawn(comando, args, opciones);
	procesos.push(proceso);
	return proceso;
}

function detenerTodo() {
	for (const proceso of procesos) {
		if (!proceso || proceso.exitCode !== null || proceso.killed) continue;
		try {
			proceso.kill('SIGTERM');
		} catch {
			// El proceso ya no existe.
		}
	}
}

function crc32Tabla() {
	const tabla = new Uint32Array(256);
	for (let n = 0; n < 256; n++) {
		let c = n;
		for (let k = 0; k < 8; k++) {
			c = (c & 1) ? (0xedb88320 ^ (c >>> 1)) : (c >>> 1);
		}
		tabla[n] = c >>> 0;
	}
	return tabla;
}

const CRC32 = crc32Tabla();

function crc32(buffer) {
	let crc = 0xffffffff;
	for (const byte of buffer) {
		crc = CRC32[(crc ^ byte) & 0xff] ^ (crc >>> 8);
	}
	return (crc ^ 0xffffffff) >>> 0;
}

function trozoPng(tipo, datos) {
	const largo = Buffer.alloc(4);
	largo.writeUInt32BE(datos.length, 0);
	const nombre = Buffer.from(tipo, 'ascii');
	const cuerpo = Buffer.concat([nombre, datos]);
	const cabecera = Buffer.alloc(4);
	cabecera.writeUInt32BE(crc32(cuerpo), 0);
	return Buffer.concat([largo, cuerpo, cabecera]);
}

// PNG sólido pequeño (24×36, RGB) para las portadas de prueba.
function pngSolido(rojo, verde, azul, ancho = 24, alto = 36) {
	const fila = Buffer.alloc(1 + ancho * 3);
	for (let x = 0; x < ancho; x++) {
		fila[1 + x * 3] = rojo;
		fila[1 + x * 3 + 1] = verde;
		fila[1 + x * 3 + 2] = azul;
	}
	const crudo = Buffer.concat(Array.from({ length: alto }, () => fila));
	const ihdr = Buffer.alloc(13);
	ihdr.writeUInt32BE(ancho, 0);
	ihdr.writeUInt32BE(alto, 4);
	ihdr[8] = 8;
	ihdr[9] = 2;
	return Buffer.concat([
		Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
		trozoPng('IHDR', ihdr),
		trozoPng('IDAT', zlib.deflateSync(crudo)),
		trozoPng('IEND', Buffer.alloc(0)),
	]);
}

const PALETA = [
	[42, 48, 64], [44, 40, 54], [30, 36, 51], [51, 44, 58],
	[36, 53, 46], [58, 46, 36], [32, 52, 64], [58, 36, 48],
];

function consultaSQLite(sql, json = false) {
	const args = json ? ['-json', `file:${PLEX_ORIGINAL}?immutable=1`, sql] : [`file:${PLEX_ORIGINAL}?immutable=1`, sql];
	const resultado = spawnSync(SQLITE, args, { encoding: 'utf8', maxBuffer: 512 * 1024 * 1024 });
	if (resultado.error) throw resultado.error;
	if (resultado.status !== 0) throw new Error(`sqlite3 falló: ${resultado.stderr}`);
	return resultado.stdout;
}

function resolverRutasPortadas(raizPortadas) {
	const filas = JSON.parse(consultaSQLite(
		`select id, parent_id, metadata_type, guid, user_thumb_url
		 from metadata_items
		 where metadata_type in (1, 2, 3, 4, 8, 9, 10, 12)
		 order by id`,
		true,
	));
	const porId = new Map();
	for (const fila of filas) porId.set(Number(fila.id), fila);
	const rutas = new Set();

	const posterDe = (fila) => {
		if (fila.user_thumb_url) return String(fila.user_thumb_url);
		if (fila.metadata_type === 3) {
			const padre = porId.get(Number(fila.parent_id));
			return padre && padre.user_thumb_url ? String(padre.user_thumb_url) : '';
		}
		if (fila.metadata_type === 4) {
			const padre = porId.get(Number(fila.parent_id));
			if (padre && padre.user_thumb_url) return String(padre.user_thumb_url);
			const abuelo = padre ? porId.get(Number(padre.parent_id)) : null;
			return abuelo && abuelo.user_thumb_url ? String(abuelo.user_thumb_url) : '';
		}
		return '';
	};

	const carpetaYPropietario = (fila) => {
		switch (fila.metadata_type) {
			case 1: return { propietario: fila, carpeta: 'Movies' };
			case 2: return { propietario: fila, carpeta: 'TV Shows' };
			case 3: return { propietario: porId.get(Number(fila.parent_id)), carpeta: 'TV Shows' };
			case 4: {
				const padre = porId.get(Number(fila.parent_id));
				return { propietario: padre ? porId.get(Number(padre.parent_id)) : null, carpeta: 'TV Shows' };
			}
			case 8: return { propietario: fila, carpeta: 'Artists' };
			case 9: return { propietario: fila, carpeta: 'Albums' };
			case 10: return { propietario: porId.get(Number(fila.parent_id)), carpeta: 'Albums' };
			default: return { propietario: null, carpeta: '' };
		}
	};

	for (const fila of filas) {
		const ref = posterDe(fila);
		if (!ref) continue;
		if (ref.startsWith('http://') || ref.startsWith('https://')) continue;
		if (ref.startsWith('media://')) {
			const resto = ref.slice('media://'.length).replace(/^\/+/, '');
			if (!resto) continue;
			const partes = resto.split('/').filter(Boolean);
			if (partes.includes('..')) continue;
			rutas.add(path.join(raizPortadas, 'Media', 'localhost', ...partes));
			continue;
		}
		const { propietario, carpeta } = carpetaYPropietario(fila);
		if (!propietario || !carpeta || !propietario.guid) continue;
		const digest = crypto.createHash('sha1').update(String(propietario.guid)).digest('hex');
		const bundle = path.join(raizPortadas, 'Metadata', carpeta, digest.slice(0, 1), `${digest.slice(1)}.bundle`);
		if (ref.startsWith('metadata://')) {
			const resto = ref.slice('metadata://'.length);
			const corte = resto.indexOf('/');
			if (corte <= 0 || corte === resto.length - 1) continue;
			const tipo = resto.slice(0, corte);
			const nombre = resto.slice(corte + 1);
			rutas.add(path.join(bundle, 'Contents', '_combined', tipo, nombre));
		} else if (ref.startsWith('upload://')) {
			const resto = ref.slice('upload://'.length);
			const corte = resto.indexOf('/');
			if (corte <= 0 || corte === resto.length - 1) continue;
			const tipo = resto.slice(0, corte);
			const nombre = resto.slice(corte + 1);
			rutas.add(path.join(bundle, 'Uploads', tipo, nombre));
		}
	}
	return rutas;
}

function prepararPortadas(cacheDir) {
	const marcador = path.join(cacheDir, '.completo');
	if (fs.existsSync(marcador) && fs.readFileSync(marcador, 'utf8').trim() === MARCADOR_PORTADAS) {
		return cacheDir;
	}
	fs.rmSync(cacheDir, { recursive: true, force: true });
	fs.mkdirSync(cacheDir, { recursive: true });
	const pngs = PALETA.map(([r, g, b]) => pngSolido(r, g, b));
	const rutas = resolverRutasPortadas(cacheDir);
	const directorios = new Set();
	let escritas = 0;
	for (const ruta of rutas) {
		const directorio = path.dirname(ruta);
		if (!directorios.has(directorio)) {
			fs.mkdirSync(directorio, { recursive: true });
			directorios.add(directorio);
		}
		let indice = 0;
		for (let i = 0; i < ruta.length; i++) indice = (indice + ruta.charCodeAt(i)) % PALETA.length;
		fs.writeFileSync(ruta, pngs[indice]);
		escritas++;
	}
	fs.writeFileSync(marcador, `${MARCADOR_PORTADAS}\n`);
	console.log(`[rendimiento] portadas de prueba: ${escritas} ficheros en ${cacheDir}`);
	return cacheDir;
}

function esperarPuerto(puerto, timeoutMs = 5000) {
	return new Promise((resolve, reject) => {
		const inicio = Date.now();
		const probar = () => {
			const socket = net.connect({ host: '127.0.0.1', port: puerto });
			socket.once('connect', () => {
				socket.destroy();
				resolve();
			});
			socket.once('error', () => {
				socket.destroy();
				if (Date.now() - inicio >= timeoutMs) reject(new Error(`el puerto ${puerto} no abrió a tiempo`));
				else setTimeout(probar, 100);
			});
		};
		probar();
	});
}

async function esperarNucleo(coreURL, timeoutMs = 180000) {
	const inicio = Date.now();
	let ultimo = 0;
	while (Date.now() - inicio < timeoutMs) {
		try {
			const estado = await pedirJSON(`${coreURL}/api/core/status`);
			if (estado.catalog && estado.catalog.loaded) {
				if (estado.catalog.last_error) {
					throw new Error(`el núcleo cargó con error: ${estado.catalog.last_error}`);
				}
				return estado;
			}
			const ahora = Date.now();
			if (ahora - ultimo > 5000) {
				ultimo = ahora;
				console.log(`[rendimiento] esperando la primera lectura de Plex (${Math.round((ahora - inicio) / 1000)} s)`);
			}
		} catch (error) {
			if (error.message && error.message.startsWith('el núcleo cargó')) throw error;
		}
		await dormir(500);
	}
	throw new Error('el núcleo no terminó la primera lectura a tiempo');
}

async function esperarPregeneracion(coreURL, timeoutMs = 120000) {
	const inicio = Date.now();
	let ultimo = 0;
	while (Date.now() - inicio < timeoutMs) {
		try {
			const estado = await pedirJSON(`${coreURL}/api/core/status`);
			if (estado.catalog && estado.catalog.loaded && estado.images && !estado.images.pregenerating) {
				return estado;
			}
			const ahora = Date.now();
			if (ahora - ultimo > 5000) {
				ultimo = ahora;
				console.log(`[rendimiento] esperando la pregeneración de miniaturas (${Math.round((ahora - inicio) / 1000)} s)`);
			}
		} catch {
			// El núcleo aún no responde.
		}
		await dormir(500);
	}
	throw new Error('la pregeneración de miniaturas del núcleo no terminó a tiempo');
}

// Copia (por enlace duro) las miniaturas que ya generó el núcleo a la caché del
// espejo; así la precarga del espejo no vuelve a pedirlas una a una con fsync.
function copiarMiniaturasAlEspejo(imagenesDir, datosEspejo) {
	const origen = path.join(imagenesDir, '240');
	const destino = path.join(datosEspejo, 'img', '240');
	if (!fs.existsSync(origen)) return 0;
	let copiadas = 0;
	for (const entrada of fs.readdirSync(origen, { withFileTypes: true })) {
		if (!entrada.isDirectory()) continue;
		const dirOrigen = path.join(origen, entrada.name);
		const dirDestino = path.join(destino, entrada.name);
		fs.mkdirSync(dirDestino, { recursive: true });
		for (const fichero of fs.readdirSync(dirOrigen)) {
			const desde = path.join(dirOrigen, fichero);
			const hasta = path.join(dirDestino, fichero);
			try {
				fs.linkSync(desde, hasta);
			} catch {
				fs.copyFileSync(desde, hasta);
			}
			copiadas++;
		}
	}
	return copiadas;
}

async function esperarEspejo(coreURL, mirrorURL, timeoutMs = 300000) {
	const inicio = Date.now();
	let estableDesde = 0;
	let firmaPrevia = '';
	let ultimoAviso = 0;
	while (Date.now() - inicio < timeoutMs) {
		let coreStatus;
		let mirror;
		let webManifiesto;
		try {
			coreStatus = await pedirJSON(`${coreURL}/api/core/status`);
			mirror = await pedirJSON(`${mirrorURL}/api/local/status`);
			webManifiesto = await pedirJSON(`${coreURL}/web/manifest.json`);
		} catch {
			await dormir(500);
			continue;
		}
		const versionCore = coreStatus.sync ? coreStatus.sync.version : '';
		const pregenerando = !!(coreStatus.images && coreStatus.images.pregenerating);
		const miniaturas = mirror.miniaturas || { hechas: -1, total: -1 };
		const condición = !pregenerando
			&& versionCore !== ''
			&& mirror.nas === 'conectado'
			&& mirror.version === versionCore
			&& mirror.web === webManifiesto.version
			&& mirror.pendientes === 0
			&& miniaturas.total > 0
			&& miniaturas.hechas >= miniaturas.total - 200
			&& !mirror.error;
		const firma = `${versionCore}|${mirror.version}|${mirror.web}|${miniaturas.hechas}/${miniaturas.total}|${mirror.nas}|${pregenerando}`;
		if (condición && firma === firmaPrevia) {
			if (!estableDesde) estableDesde = Date.now();
			if (Date.now() - estableDesde >= 2000) return { coreStatus, mirror, webVersion: webManifiesto.version };
		} else {
			estableDesde = 0;
		}
		firmaPrevia = firma;
		const ahora = Date.now();
		if (ahora - ultimoAviso > 5000) {
			ultimoAviso = ahora;
			console.log(`[rendimiento] espejo: ${condición ? 'estable' : 'sincronizando'} ${firma}`);
		}
		await dormir(500);
	}
	throw new Error('el espejo no quedó listo a tiempo');
}

export default async function globalSetup() {
	if (!fs.existsSync(GO)) throw new Error(`falta ${GO}`);
	if (!fs.existsSync(SQLITE)) throw new Error(`falta ${SQLITE}`);
	if (!fs.existsSync(PLEX_ORIGINAL)) throw new Error(`falta ${PLEX_ORIGINAL}`);
	try {
		fs.rmSync(TRABAJO, { recursive: true, force: true });
		fs.mkdirSync(path.join(TRABAJO, 'bin'), { recursive: true });
		fs.mkdirSync(path.join(TRABAJO, 'logs'), { recursive: true });

		console.log('[rendimiento] compilando núcleo y espejo-local...');
		const binNucleo = path.join(TRABAJO, 'bin', 'lauds');
		const binEspejo = path.join(TRABAJO, 'bin', 'espejo-local');
		compilar(RAIZ, './cmd/lauds', binNucleo);
		compilar(path.join(RAIZ, 'escritorio'), './herramientas/espejo-local', binEspejo, ['-mod=vendor']);

		const copiaPlex = path.join(TRABAJO, 'plex.db');
		fs.copyFileSync(PLEX_ORIGINAL, copiaPlex);
		const portadas = prepararPortadas(PORTADAS_CACHE);
		const imagenes = path.join(TRABAJO, 'imagenes');
		const datosEspejo = path.join(TRABAJO, 'espejo');
		fs.mkdirSync(imagenes, { recursive: true });
		fs.mkdirSync(datosEspejo, { recursive: true });

		const puertoTrabajador = await puertoLibre();
		const logTrabajador = path.join(TRABAJO, 'logs', 'trabajador.log');
		lanzar(process.execPath, [path.join(RAIZ, 'core', 'web', 'pruebas', 'rendimiento', 'trabajador-falso.mjs'), String(puertoTrabajador)], {
			cwd: RAIZ,
			stdio: ['ignore', fs.openSync(logTrabajador, 'a'), fs.openSync(logTrabajador, 'a')],
		});
		await esperarPuerto(puertoTrabajador);

		const puertoNucleo = await puertoLibre();
		const coreURL = `http://127.0.0.1:${puertoNucleo}`;
		const config = {
			listen: `127.0.0.1:${puertoNucleo}`,
			trusted_networks: ['127.0.0.0/8', '::1/128'],
			plex_copy: copiaPlex,
			work_dir: TRABAJO,
			export_dir: '',
			sqlite: SQLITE,
			refresh_interval: '0s',
			downloads_url: `http://127.0.0.1:${puertoTrabajador}`,
			compression_url: `http://127.0.0.1:${puertoTrabajador}`,
			plex_data_dir: portadas,
			images_dir: imagenes,
			image_widths: [240, 480],
			web_dir: path.join(RAIZ, 'core', 'web'),
			sync_chunk_rows: 4000,
			// Las rutas de Plex son del NAS: sin comprobación de disco aquí; el
			// registro de borrados, dentro de la carpeta de trabajo.
			health: { check_files: false, removal_log: path.join(TRABAJO, 'borrados.jsonl') },
		};
		const configPath = path.join(TRABAJO, 'config.json');
		fs.writeFileSync(configPath, JSON.stringify(config, null, 2));

		const logNucleo = path.join(TRABAJO, 'logs', 'nucleo.log');
		const entorno = {
			...process.env,
			// Sin red: las portadas https de Plex fallan al instante contra un proxy local cerrado.
			HTTPS_PROXY: 'http://127.0.0.1:9',
			HTTP_PROXY: 'http://127.0.0.1:9',
			NO_PROXY: '127.0.0.1,localhost',
		};
		const procesoNucleo = lanzar(binNucleo, ['servir', '-config', configPath], {
			cwd: RAIZ,
			env: entorno,
			stdio: ['ignore', fs.openSync(logNucleo, 'a'), fs.openSync(logNucleo, 'a')],
		});

		console.log('[rendimiento] esperando a que el núcleo lea tmp/plex.db...');
		await esperarNucleo(coreURL);
		await esperarPregeneracion(coreURL);
		const miniaturasCopiadas = copiarMiniaturasAlEspejo(imagenes, datosEspejo);
		console.log(`[rendimiento] núcleo cargado con ${miniaturasCopiadas} miniaturas; arrancando el espejo...`);

		const puertoEspejo = await puertoLibre();
		const mirrorURL = `http://127.0.0.1:${puertoEspejo}`;
		const logEspejo = path.join(TRABAJO, 'logs', 'espejo.log');
		const procesoEspejo = lanzar(binEspejo, [
			'-nas', coreURL,
			'-datos', datosEspejo,
			'-escuchar', `127.0.0.1:${puertoEspejo}`,
			'-sondeo', '2s',
		], {
			cwd: RAIZ,
			env: entorno,
			stdio: ['ignore', fs.openSync(logEspejo, 'a'), fs.openSync(logEspejo, 'a')],
		});
		await esperarPuerto(puertoEspejo);
		await esperarEspejo(coreURL, mirrorURL);

		const fila = consultaSQLite(
			`select id, title from metadata_items
			 where library_section_id = 2 and metadata_type = 1
			 order by lower(title_sort) limit 1`,
		).trim().split('|');
		if (fila.length < 2) throw new Error('no se encontró una película de PELIS para la prueba de actualización');
		const movieRowId = Number(fila[0]);
		const oldTitle = fila.slice(1).join('|');

		const estado = {
			raiz: RAIZ,
			trabajo: TRABAJO,
			coreURL,
			mirrorURL,
			corePid: procesoNucleo.pid,
			mirrorPid: procesoEspejo.pid,
			workerPid: procesos[0].pid,
			movieRowId,
			movieId: `plex:item:${movieRowId}`,
			oldTitle,
			newTitle: 'ZZZZ Prueba de actualización',
			portadas,
			imagenes,
			datosEspejo,
		};
		fs.writeFileSync(ESTADO, JSON.stringify(estado, null, 2));
		console.log(`[rendimiento] listo: núcleo ${coreURL}, espejo ${mirrorURL}, película ${movieRowId} (${oldTitle})`);
	} catch (error) {
		detenerTodo();
		throw error;
	}
}
