// Portadas de tarjeta: color medio, miniatura asíncrona y placa con iniciales.
import { fnv32a, normalizar } from './datos/normalizar.js';

// Por encima, el negro contrasta más que el blanco (WCAG).
const LUMINANCIA_MEDIA = 0.179;
// Tamaños del manual de estilo; las iniciales toman el mayor que quepa.
const ESCALA_LETRA = [32, 20, 16, 14, 12];
const ARTICULOS = new Set(['el', 'la', 'los', 'las', 'un', 'una', 'the', 'a', 'an']);

export function iniciales(titulo, idioma) {
	const palabras = String(titulo ?? '').trim().split(/\s+/).filter(Boolean);
	const letras = [];
	for (const palabra of palabras) {
		if (ARTICULOS.has(normalizar(palabra))) continue;
		const caracteres = Array.from(palabra);
		if (caracteres.length) letras.push(caracteres[0].toLocaleUpperCase(idioma));
		if (letras.length === 2) break;
	}
	if (!letras.length) return '?';
	return letras.join('');
}

export function colorPlaca(id) {
	return `var(--placa-${fnv32a(id) % 8})`;
}

export function elegirAnchoMiniatura(anchoPortada, dpr = 1) {
	const ratio = Number(dpr) > 0 ? Number(dpr) : 1;
	return anchoPortada * ratio <= 240 ? 240 : 480;
}

function colorValido(color) {
	if (typeof color !== 'string') return false;
	const texto = color.trim();
	return /^#[0-9a-f]{3,8}$/i.test(texto)
		|| /^rgba?\(\s*\d{1,3}[\s,]+/i.test(texto);
}

// El color medio del cartel no cambia con el modo de día o noche: su letra
// tampoco. Se elige la que más contrasta; sin color propio, manda la hoja.
export function tintaSobre(color) {
	if (!colorValido(color)) return '';
	const texto = color.trim();
	let canales;
	if (texto.startsWith('#')) {
		const hex = texto.slice(1);
		const pares = hex.length < 6 ? Array.from(hex.slice(0, 3), (c) => c + c) : hex.match(/../g).slice(0, 3);
		canales = pares.map((par) => parseInt(par, 16));
	} else {
		canales = texto.match(/[\d.]+/g).slice(0, 3).map(Number);
	}
	const [r, g, b] = canales.map((canal) => {
		const v = canal / 255;
		return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
	});
	const luminancia = 0.2126 * r + 0.7152 * g + 0.0722 * b;
	return luminancia > LUMINANCIA_MEDIA ? '#000' : '#fff';
}

function letraIniciales(lado) {
	return `${ESCALA_LETRA.find((px) => px <= lado * 0.30) || ESCALA_LETRA.at(-1)}px`;
}

export function urlRetrato(photo) {
	if (photo === null || photo === undefined) return '';
	const texto = String(photo);
	return texto ? `/api/biblioteca/img/185/${texto}.jpg` : '';
}

// Retrato con respaldo de iniciales: la caja mantiene su tamaño con foto,
// cargando o con error (diseño §14.2).
export function crearRetrato(opciones = {}) {
	const documento = opciones.documento || globalThis.document;
	const caja = documento.createElement('span');
	caja.className = `retrato${opciones.clase ? ` ${opciones.clase}` : ''}`;
	caja.setAttribute('aria-hidden', 'true');
	const ancho = Number(opciones.ancho) || 0;
	const alto = Number(opciones.alto) || 0;
	const id = opciones.id === null || opciones.id === undefined ? '' : String(opciones.id);
	const nombre = opciones.nombre === null || opciones.nombre === undefined ? '' : String(opciones.nombre);
	const gris = !!opciones.gris;

	const pintarRespaldo = () => {
		caja.replaceChildren();
		caja.classList.toggle('falta', gris);
		if (gris) caja.style.backgroundColor = '';
		else caja.style.backgroundColor = colorPlaca(id);
		const inicialesEl = documento.createElement('span');
		inicialesEl.className = 'retrato-iniciales';
		inicialesEl.textContent = iniciales(nombre || id);
		if (ancho && alto) {
			inicialesEl.style.fontSize = letraIniciales(Math.min(ancho, alto));
		}
		caja.appendChild(inicialesEl);
	};

	const url = urlRetrato(opciones.photo);
	if (!url) {
		pintarRespaldo();
		return caja;
	}
	const img = documento.createElement('img');
	img.alt = '';
	img.decoding = 'async';
	if (ancho) img.setAttribute('width', String(ancho));
	if (alto) img.setAttribute('height', String(alto));
	if (opciones.loading) img.setAttribute('loading', opciones.loading);
	if (opciones.fetchpriority) img.setAttribute('fetchpriority', opciones.fetchpriority);
	let respaldoHecho = false;
	const alFallar = () => {
		if (respaldoHecho) return;
		respaldoHecho = true;
		if (typeof img.remove === 'function') img.remove();
		pintarRespaldo();
	};
	img.addEventListener('error', alFallar);
	caja.appendChild(img);
	img.src = url;
	return caja;
}

export function crearPortada() {
	const caja = document.createElement('div');
	caja.className = 'portada';
	const placa = document.createElement('div');
	placa.className = 'portada-placa';
	placa.setAttribute('aria-hidden', 'true');
	const inicialesEl = document.createElement('span');
	inicialesEl.className = 'portada-iniciales';
	placa.appendChild(inicialesEl);
	const img = document.createElement('img');
	img.alt = '';
	img.decoding = 'async';
	img.draggable = false;
	img.hidden = true;
	caja.append(placa, img);
	caja._placa = placa;
	caja._iniciales = inicialesEl;
	caja._img = img;
	caja._url = '';
	caja._urlFallida = '';
	caja._token = 0;
	return caja;
}

export function pintarPortada(caja, fila, opciones) {
	const { ancho, alto, redonda = false, url = '' } = opciones;
	const img = caja._img;
	const placa = caja._placa;
	const inicialesEl = caja._iniciales;
	caja.style.width = `${ancho}px`;
	caja.style.height = `${alto}px`;
	caja.classList.toggle('redonda', !!redonda);
	const fondo = colorValido(fila.color) ? fila.color.trim() : colorPlaca(fila.id);
	caja.style.backgroundColor = fondo;
	if (placa) {
		inicialesEl.textContent = iniciales(fila.title);
		inicialesEl.style.color = tintaSobre(fila.color);
		inicialesEl.style.fontSize = letraIniciales(ancho);
	}
	if (!img) return;
	img.width = ancho;
	img.height = alto;
	if (!url) {
		caja._token++;
		caja._url = '';
		caja._urlFallida = '';
		img.onload = null;
		img.onerror = null;
		img.hidden = true;
		img.removeAttribute('src');
		return;
	}
	if (caja._urlFallida === url) {
		caja._token++;
		caja._url = '';
		img.onload = null;
		img.onerror = null;
		img.hidden = true;
		img.removeAttribute('src');
		return;
	}
	if (caja._urlFallida && caja._urlFallida !== url) caja._urlFallida = '';
	if (caja._url === url) return;
	const token = ++caja._token;
	caja._url = url;
	// La imagen se ve en cuanto el navegador la decodifica, sin esperar a un
	// onload en el hilo principal (que el trabajo de fondo puede retrasar).
	// Se quita antes el src anterior para que un nodo reciclado no enseñe la
	// portada vieja mientras llega la nueva: hasta entonces se ve el color medio.
	img.removeAttribute('src');
	img.hidden = false;
	img.width = ancho;
	img.height = alto;
	img.onload = null;
	img.onerror = () => {
		if (caja._token !== token) return;
		caja._url = '';
		caja._urlFallida = url;
		img.hidden = true;
		img.removeAttribute('src');
	};
	img.src = url;
}
