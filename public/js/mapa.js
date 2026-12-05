/* El mapa de la biblioteca: una columna por disco, bajo la barra de orden.
 *
 * Este módulo decide y no pinta: columnas y colores, grupos y etiquetas del
 * eje, ventana de zoom, rango visible de la retícula, cursor y teclado,
 * bocadillo, resumen y las posiciones intermedias de las animaciones. No toca
 * el DOM ni el lienzo, así que `herramientas/pruebas.js` lo carga en Node y lo
 * prueba entero. Pinta `mapa-lienzo` y lo conecta con el DOM `mapa-vista`.
 *
 * Unidades: las posiciones y las ventanas van en discos (números reales); las
 * x, en píxeles del lienzo. Contrato: `docs/modulos/mapa-modelo.md`.
 *
 * No se reutiliza `espectro()` de `favoritos.js`, aunque tengan la misma forma:
 * aquel pinta columnas de DOM con `flex: 1 0 44px` y un enlace por columna,
 * pensado para diez o quince décadas. Aquí son 2.468 columnas de menos de un
 * píxel. Son dos problemas distintos y forzar el parecido saldría más caro que
 * escribirlo aparte.
 */

import { ajustar, paletaDe } from './color.js';
import { fmtNum, fmtDurLong, fmtMesAnio } from './fmt.js';
import { texto, plural, idiomaActual } from './idiomas.js';
import { artistLabel } from './store.js';

// --- configuración ---------------------------------------------------------

// Cuántas pistas hacen una columna de altura máxima.
export const TOPE_PISTAS = 40;
// Píxeles por disco desde los que las columnas se separan con 1 px de aire.
export const PX_BARRAS = 3;
// Píxeles por disco desde los que salen las portadas al pie, y opacas del todo.
export const PX_PORTADAS = 18;
export const PX_PORTADAS_OPACAS = 28;
// Zoom máximo: más allá, un disco ya se lee entero y acercar no aporta nada.
export const PX_MAXIMO = 72;
// Aire mínimo entre dos etiquetas del eje, y antes de una marca menor, en px.
export const SEPARACION_ETIQUETAS = 8;
export const SEPARACION_MARCAS = 4;
// Tramos del eje de «Duración»: 15 minutos en grueso y 5 en fino.
export const TRAMO_GRUESO_MS = 900000;
export const TRAMO_FINO_MS = 300000;
// Lo que acerca o aleja un «+» o un «−».
export const FACTOR_BOTON = 2;
// Rueda: zoom por píxel, píxeles de una «línea» y tope de un solo evento.
export const SENSIBILIDAD_RUEDA = 0.002;
export const PX_POR_LINEA = 16;
export const FACTOR_RUEDA_MAX = 2;
// Bocadillo: aire con los bordes de la banda y distancia mínima de la flecha
// a sus esquinas, en px.
export const MARGEN_BOCADILLO = 8;
export const FLECHA_MIN = 16;
// Ancho mínimo del tirador de la pista de zoom, en px.
export const TIRADOR_MIN = 24;
// Holgura al comparar tramos y posiciones, en discos.
export const TOLERANCIA = 1e-6;
// Animaciones, en ms: cada columna al reordenar, escalonado entre la primera y
// la última en arrancar, fundido de modo y zoom con botón o tecla.
export const DURACION_REORDEN = 520;
export const ESCALONADO_REORDEN = 180;
export const DURACION_MODO = 240;
export const DURACION_ZOOM = 180;
// Claves de `localStorage`.
export const CLAVE_VISIBLE = 'gb-mapa';
export const CLAVE_MODO = 'gb-mapa-modo';

export const MODOS = ['color', 'olvido'];
export const ORDENES = ['nuevo', 'az', 'artista', 'anio', 'largo'];
export const NIVELES = ['grueso', 'fino'];
export const ACCIONES = [
  'anterior', 'siguiente', 'marcaAnterior', 'marcaSiguiente', 'primero', 'ultimo',
  'paginaAnterior', 'paginaSiguiente', 'acercar', 'alejar', 'todo', 'ir',
];
// Los valores de `--mapa-sin-sonar` y `--mapa-sonado`: un lienzo no lee
// variables CSS, así que si cambian en `app.css`, cambian aquí.
export const PALETA_POR_DEFECTO = { sinSonar: '#e8c268', sonado: 'rgba(242, 240, 233, .2)' };

const NOMBRES_DE_PREFERENCIA = ['visible', 'modo'];
const MODOS_DE_RUEDA = [0, 1, 2];
const FORMATOS_DE_COLOR = ['#rgb', '#rrggbb', 'rgb(r, g, b)', 'rgba(r, g, b, a)'];
// El alfa de `mezclarColor` sale con tres decimales como mucho (10³).
const DECIMALES_ALFA = 1000;

/* Todo lo que lanza este módulo es un fallo de programación (un valor fuera de
 * su lista), nunca algo que haga quien usa lauds: el mensaje dice qué llegó y
 * qué vale. */
function errorDeValor(parametro, valor, validos) {
  return new Error(`mapa.js: ${parametro} «${valor}» no vale; los válidos son: ${validos.join(', ')}`);
}

const clamp = (v, min, max) => Math.min(max, Math.max(min, v));

// --- preferencias ----------------------------------------------------------

/* `localStorage` se lee DENTRO del `try` y no como valor por defecto del
 * parámetro: en Chrome, con los datos del sitio bloqueados, solo nombrarlo ya
 * lanza, y un valor por defecto se evalúa antes del cuerpo. */
export function leerPreferencias(almacen) {
  try {
    const a = almacen ?? globalThis.localStorage;
    if (!a) return { visible: true, modo: 'color' };
    const modo = a.getItem(CLAVE_MODO);
    return { visible: a.getItem(CLAVE_VISIBLE) !== '0', modo: MODOS.includes(modo) ? modo : 'color' };
  } catch {
    // No es silenciar un error: sin almacenamiento (ventana privada, datos
    // bloqueados) el mapa funciona igual, solo que sin recordar nada.
    return { visible: true, modo: 'color' };
  }
}

export function guardarPreferencia(nombre, valor, almacen) {
  if (!NOMBRES_DE_PREFERENCIA.includes(nombre)) throw errorDeValor('nombre', nombre, NOMBRES_DE_PREFERENCIA);
  if (nombre === 'modo' && !MODOS.includes(valor)) throw errorDeValor('modo', valor, MODOS);
  try {
    const a = almacen ?? globalThis.localStorage;
    if (!a) return false;
    if (nombre === 'visible') a.setItem(CLAVE_VISIBLE, valor ? '1' : '0');
    else a.setItem(CLAVE_MODO, valor);
    return true;
  } catch {
    // Igual que al leer: sin almacenamiento el mapa sigue, y quien llama sabe
    // por el `false` que la preferencia no se recordará.
    return false;
  }
}

// --- columnas y leyenda ----------------------------------------------------

/* El color de cada disco, memoizado por su cadena `bl`. `ajustar` busca la
 * luminancia a tientas —veinte pasos de bisección—, y 2.468 columnas salen a
 * unos 14 ms. Se vuelve a dibujar al cambiar de orden y al redimensionar la
 * ventana, y ahí ya no cuesta nada. El color de un disco no cambia mientras
 * dure el índice, así que el memo no puede quedarse rancio. */
const colorPorBl = new Map();

function colorDePortada(bl) {
  const clave = bl || '';
  if (!colorPorBl.has(clave)) {
    // Subido a 0,16 de luminancia porque los colores que da Plex son de
    // penumbra y sobre esta noche no se distinguirían del fondo.
    colorPorBl.set(clave, ajustar(paletaDe(clave)[0], 0.16));
  }
  return colorPorBl.get(clave);
}

export function columnas(lista, modo, paleta = PALETA_POR_DEFECTO) {
  if (!MODOS.includes(modo)) throw errorDeValor('modo', modo, MODOS);
  return lista.map((disco) => ({
    k: disco.k,
    // Un disco de 40 pistas y uno de 90 llegan los dos arriba: lo que cuenta
    // es la silueta del conjunto, no la escala exacta de cada uno.
    alto: Math.min(1, (disco._nt || 0) / TOPE_PISTAS),
    color: modo === 'olvido'
      ? (disco.vc > 0 ? paleta.sonado : paleta.sinSonar)
      : colorDePortada(disco.bl),
  }));
}

export function cuentaSinSonar(lista) {
  const sinSonar = lista.filter((disco) => !(disco.vc > 0)).length;
  const porcentaje = lista.length ? Math.round((100 * sinSonar) / lista.length) : 0;
  return { sinSonar, sonados: lista.length - sinSonar, porcentaje };
}

// --- eje -------------------------------------------------------------------

// La inicial de un nombre normalizado: la primera letra en mayúscula, o '#'
// si empieza por cifra o símbolo.
function inicial(s) {
  const [c] = s || '';
  return c && /\p{L}/u.test(c) ? c.toUpperCase() : '#';
}

function dosPrimeras(s) {
  const primera = inicial(s);
  if (primera === '#') return primera;
  const segunda = [...s][1];
  return segunda && /[\p{L}\p{N}]/u.test(segunda) ? primera + segunda.toLowerCase() : primera;
}

const fechaDeAlta = (disco) => new Date(disco.ad * 1000);
const tramoDeDuracion = (ms) => ({
  clave: (disco) => Math.floor((disco.d || 0) / ms),
  // El límite de ARRIBA del tramo: la marca cae donde las duraciones bajan
  // de ese valor, como en una regla («1 h» donde empiezan los de menos de una
  // hora). Con el de abajo, «45 min» caería sobre discos de 59.
  etiqueta: (clave) => fmtDurLong((clave + 1) * ms),
});

/* Para cada orden y nivel, la clave que agrupa los discos y la etiqueta del
 * grupo, que se saca de la clave y del primer disco del grupo. */
const CLAVES_DEL_EJE = {
  anio: {
    grueso: {
      clave: (disco) => (disco.y ? disco._dec || 0 : 0),
      etiqueta: (clave) => (clave ? String(clave) : texto('mapa.sinAnio')),
    },
    fino: {
      clave: (disco) => disco.y || 0,
      etiqueta: (clave) => (clave ? String(clave) : texto('mapa.sinAnio')),
    },
  },
  nuevo: {
    grueso: {
      clave: (disco) => (disco.ad ? fechaDeAlta(disco).getFullYear() : 0),
      etiqueta: (clave) => (clave ? String(clave) : texto('mapa.sinFecha')),
    },
    fino: {
      clave: (disco) => {
        if (!disco.ad) return 0;
        const fecha = fechaDeAlta(disco);
        return fecha.getFullYear() * 12 + fecha.getMonth();
      },
      etiqueta: (clave, disco) => (clave ? fmtMesAnio(disco.ad) : texto('mapa.sinFecha')),
    },
  },
  az: {
    grueso: { clave: (disco) => inicial(disco._st), etiqueta: (clave) => clave },
    fino: { clave: (disco) => dosPrimeras(disco._st), etiqueta: (clave) => clave },
  },
  artista: {
    grueso: { clave: (disco) => inicial(disco._sa), etiqueta: (clave) => clave },
    fino: { clave: (disco) => disco._sa || '', etiqueta: (clave, disco) => artistLabel(disco) },
  },
  largo: { grueso: tramoDeDuracion(TRAMO_GRUESO_MS), fino: tramoDeDuracion(TRAMO_FINO_MS) },
};

/* La vista pide los grupos en cada fotograma de zoom: memoria por lista y,
 * dentro, por orden, nivel e idioma. Sin el idioma en la clave, la misma lista
 * pedida en inglés recibiría las etiquetas que se calcularon en castellano. */
const gruposPorLista = new WeakMap();

export function gruposDelEje(lista, orden, nivel) {
  if (!ORDENES.includes(orden)) throw errorDeValor('orden', orden, ORDENES);
  if (!NIVELES.includes(nivel)) throw errorDeValor('nivel', nivel, NIVELES);

  let memoria = gruposPorLista.get(lista);
  if (!memoria) {
    memoria = new Map();
    gruposPorLista.set(lista, memoria);
  }
  const clave = `${orden}|${nivel}|${idiomaActual()}`;
  if (!memoria.has(clave)) memoria.set(clave, calcularGrupos(lista, CLAVES_DEL_EJE[orden][nivel]));
  return memoria.get(clave);
}

// Tramos CONSECUTIVOS con la misma clave: si un orden repitiera una clave más
// adelante, salen dos grupos con la misma etiqueta, y es correcto.
function calcularGrupos(lista, { clave, etiqueta }) {
  const grupos = [];
  let anterior;
  lista.forEach((disco, i) => {
    const actual = clave(disco);
    if (i > 0 && actual === anterior) {
      grupos[grupos.length - 1].hasta = i + 1;
      return;
    }
    grupos.push({ desde: i, hasta: i + 1, etiqueta: etiqueta(actual, disco) });
    anterior = actual;
  });
  return grupos;
}

export function esOrdenDeNombres(orden) {
  return orden === 'az' || orden === 'artista';
}

/* Coloca las etiquetas de un nivel: candidatas a la vista, sitio de cada una
 * y voraz por peso (los discos del grupo dentro de la ventana). */
function colocarNivel({ lista, orden, nivel, ventana, ancho, medir, separacion }) {
  const grupos = gruposDelEje(lista, orden, nivel);
  const centrada = esOrdenDeNombres(orden);
  const candidatas = [];
  for (const grupo of grupos) {
    const xIni = xDeDisco(grupo.desde, ventana, ancho);
    const xFin = xDeDisco(grupo.hasta, ventana, ancho);
    if (xFin <= 0 || xIni >= ancho) continue;
    const w = medir(grupo.etiqueta);
    const izquierda = Math.max(xIni, 0);
    const derecha = Math.min(xFin, ancho);
    const x = clamp(centrada ? (izquierda + derecha - w) / 2 : izquierda, 0, ancho - w);
    const peso = Math.min(grupo.hasta, ventana.fin) - Math.max(grupo.desde, ventana.inicio);
    candidatas.push({ grupo, x, w, peso, cabe: w <= ancho });
  }

  const porPeso = [...candidatas].sort((a, b) => (
    Math.abs(b.peso - a.peso) > TOLERANCIA ? b.peso - a.peso : a.x - b.x
  ));
  const aceptadas = [];
  for (const c of porPeso) {
    if (!c.cabe) continue;
    const libre = aceptadas.every((a) => c.x >= a.x + a.w + separacion || c.x + c.w + separacion <= a.x);
    if (libre) aceptadas.push(c);
  }
  return { grupos, candidatas, aceptadas };
}

export function colocarEje({ lista, orden, ventana, ancho, medir, separacion = SEPARACION_ETIQUETAS }) {
  const datos = { lista, orden, ventana, ancho, medir, separacion };
  const fino = colocarNivel({ ...datos, nivel: 'fino' });
  let elegido = fino;
  let nivel = 'fino';
  if (fino.aceptadas.length < fino.candidatas.length) {
    const grueso = colocarNivel({ ...datos, nivel: 'grueso' });
    if (grueso.aceptadas.length >= 2) {
      elegido = grueso;
      nivel = 'grueso';
    }
  }

  const conEtiqueta = new Set(elegido.aceptadas.map((c) => c.grupo));
  const etiquetas = elegido.aceptadas
    .map((c) => ({ x: c.x, texto: c.grupo.etiqueta }))
    .sort((a, b) => a.x - b.x);
  return { nivel, etiquetas, marcas: marcasDelEje(elegido.grupos, conEtiqueta, ventana, ancho), inicios: elegido.grupos.map((g) => g.desde) };
}

// Una marca por grupo que empieza a la vista; las menores (sin etiqueta) se
// aclaran de izquierda a derecha, las mayores no se quitan nunca.
function marcasDelEje(grupos, conEtiqueta, ventana, ancho) {
  const marcas = [];
  for (const grupo of grupos) {
    const x = xDeDisco(grupo.desde, ventana, ancho);
    if (x < 0 || x > ancho) continue;
    const menor = !conEtiqueta.has(grupo);
    const ultima = marcas[marcas.length - 1];
    if (menor && ultima && x - ultima.x < SEPARACION_MARCAS) continue;
    marcas.push({ x, menor });
  }
  return marcas;
}

// --- ventana y zoom --------------------------------------------------------

const tramoDe = (ventana) => ventana.fin - ventana.inicio;
const sinZoom = (ventana, total) => tramoDe(ventana) >= total - TOLERANCIA;
const sinMedidas = (total, ancho) => !(total > 0) || !(ancho > 0);

export function ventanaCompleta(total) {
  return { inicio: 0, fin: total };
}

// El tramo recortado a lo permitido: entre 72 px por disco y la biblioteca.
function tramoPermitido(tramo, total, ancho) {
  return clamp(tramo, Math.min(total, ancho / PX_MAXIMO), total);
}

// La ventana con ese tramo desplazada, sin cambiarlo, hasta caer en [0, total].
function meterEn(inicio, tramo, total) {
  const t = Math.min(tramo, total);
  const i = clamp(inicio, 0, total - t);
  return { inicio: i, fin: i + t };
}

export function limitarVentana(ventana, total, ancho) {
  if (sinMedidas(total, ancho)) return ventanaCompleta(total);
  const tramo = tramoPermitido(tramoDe(ventana), total, ancho);
  const centro = (ventana.inicio + ventana.fin) / 2;
  return meterEn(centro - tramo / 2, tramo, total);
}

/* Los tres pasos del zoom, en este orden: tramo recortado, `ancla` en la
 * fracción `fraccion` de la ventana nueva y, solo entonces, desplazar hasta
 * caer en la biblioteca. No pasa por `limitarVentana`: recortar conservando el
 * centro movería el ancla en cada tope y la ventana resbalaría. */
function zoomAlrededor(tramo, ancla, fraccion, total, ancho) {
  const nuevo = tramoPermitido(tramo, total, ancho);
  return meterEn(ancla - fraccion * nuevo, nuevo, total);
}

export function acercar(ventana, factor, ancla, total, ancho) {
  if (sinMedidas(total, ancho)) return ventanaCompleta(total);
  const tramo = tramoDe(ventana);
  return zoomAlrededor(tramo / factor, ancla, (ancla - ventana.inicio) / tramo, total, ancho);
}

export function desplazar(ventana, delta, total) {
  return meterEn(ventana.inicio + delta, tramoDe(ventana), total);
}

export function centrarEn(ventana, posicion, total) {
  const tramo = tramoDe(ventana);
  return meterEn(posicion - tramo / 2, tramo, total);
}

// Devuelve EL MISMO objeto si no hay que moverse: la vista compara por
// identidad para no repintar.
export function seguir(ventana, rango, total) {
  if (rango.hasta <= rango.desde) return ventana;
  const centro = (rango.desde + rango.hasta) / 2;
  if (centro >= ventana.inicio && centro <= ventana.fin) return ventana;
  return centrarEn(ventana, centro, total);
}

export function pxPorDisco(ventana, ancho) {
  const tramo = tramoDe(ventana);
  return tramo > 0 ? ancho / tramo : 0;
}

export function xDeDisco(posicion, ventana, ancho) {
  const tramo = tramoDe(ventana);
  return tramo > 0 ? ((posicion - ventana.inicio) * ancho) / tramo : 0;
}

export function posicionEnX(x, ventana, ancho) {
  return ancho > 0 ? ventana.inicio + (x * tramoDe(ventana)) / ancho : ventana.inicio;
}

export function discoEnX(x, ventana, ancho, total) {
  if (!(total > 0)) return -1;
  return clamp(Math.floor(posicionEnX(x, ventana, ancho)), 0, total - 1);
}

// El ancla de «+» y «−» con el ratón: lo que se ve en la retícula si cae
// dentro de la ventana; si no, el centro de la ventana.
export function anclaDeBotones(ventana, rango) {
  if (rango.hasta > rango.desde) {
    const centro = (rango.desde + rango.hasta) / 2;
    if (centro >= ventana.inicio && centro <= ventana.fin) return centro;
  }
  return (ventana.inicio + ventana.fin) / 2;
}

export function detalle(px) {
  return {
    barras: px >= PX_BARRAS,
    portadas: px >= PX_PORTADAS,
    alfa: clamp((px - PX_PORTADAS) / (PX_PORTADAS_OPACAS - PX_PORTADAS), 0, 1),
  };
}

export function zoomPosible(ventana, total, ancho) {
  if (sinMedidas(total, ancho)) return { acercar: false, alejar: false };
  return {
    acercar: pxPorDisco(ventana, ancho) < PX_MAXIMO - TOLERANCIA,
    alejar: !sinZoom(ventana, total),
  };
}

export function pixelesDeRueda(delta, deltaMode, ancho) {
  if (deltaMode === 0) return delta;
  if (deltaMode === 1) return delta * PX_POR_LINEA;
  if (deltaMode === 2) return delta * ancho;
  throw errorDeValor('deltaMode', deltaMode, MODOS_DE_RUEDA);
}

// Rueda hacia arriba (deltaY < 0) acerca. El pellizco del trackpad llega como
// rueda con `ctrlKey` y pasa también por aquí.
export function factorDeRueda(deltaY, deltaMode, ancho) {
  const px = pixelesDeRueda(deltaY, deltaMode, ancho);
  return clamp(Math.exp(-px * SENSIBILIDAD_RUEDA), 1 / FACTOR_RUEDA_MAX, FACTOR_RUEDA_MAX);
}

// Un píxel de rueda, un píxel de mapa.
export function desplazamientoDeRueda(delta, deltaMode, ventana, ancho) {
  const px = pixelesDeRueda(delta, deltaMode, ancho);
  if (!(ancho > 0)) return 0;
  return (px * tramoDe(ventana)) / ancho;
}

/* `ventana`, la del principio del gesto; `x0` y `d0`, punto medio y distancia
 * de los dedos al principio; `x1` y `d1`, ahora. El disco que estaba bajo
 * `x0` queda bajo `x1`. Una distancia nula (dos dedos en el mismo píxel) no
 * cambia el tramo: dividir por ella daría una ventana sin sentido. */
export function pellizco({ ventana, total, ancho, x0, x1, d0, d1 }) {
  if (sinMedidas(total, ancho)) return ventanaCompleta(total);
  const factor = d0 > 0 && d1 > 0 ? d1 / d0 : 1;
  return zoomAlrededor(tramoDe(ventana) / factor, posicionEnX(x0, ventana, ancho), x1 / ancho, total, ancho);
}

function anchoDeTirador(tramo, total, anchoPista) {
  return Math.min(anchoPista, Math.max(TIRADOR_MIN, (anchoPista * tramo) / total));
}

export function tirador(ventana, total, anchoPista) {
  if (!(total > 0)) return { left: 0, width: anchoPista };
  const tramo = tramoDe(ventana);
  const width = anchoDeTirador(tramo, total, anchoPista);
  const holgura = total - tramo;
  return { left: holgura > TOLERANCIA ? ((anchoPista - width) * ventana.inicio) / holgura : 0, width };
}

export function ventanaDesdeTirador(left, anchoPista, ventana, total) {
  if (!(total > 0)) return ventanaCompleta(total);
  const tramo = tramoDe(ventana);
  const recorrido = anchoPista - anchoDeTirador(tramo, total, anchoPista);
  if (!(recorrido > 0)) return meterEn(ventana.inicio, tramo, total);
  return meterEn((clamp(left, 0, recorrido) / recorrido) * (total - tramo), tramo, total);
}

/* El tramo se interpola en logaritmo y la posición alrededor del punto fijo
 * del zoom: así el disco bajo el ancla no se mueve durante la animación y
 * ninguna ventana intermedia se sale. Con tramos iguales (desplazamiento puro)
 * el punto fijo no existe y todo va lineal. */
export function interpolarVentana(a, b, t) {
  const sa = tramoDe(a);
  const sb = tramoDe(b);
  if (Math.abs(sa - sb) <= TOLERANCIA) {
    return { inicio: a.inicio + (b.inicio - a.inicio) * t, fin: a.fin + (b.fin - a.fin) * t };
  }
  const s = sa * (sb / sa) ** t;
  const p = (b.inicio * sa - a.inicio * sb) / (sa - sb);
  const inicio = p - ((p - a.inicio) * s) / sa;
  return { inicio, fin: inicio + s };
}

// --- retícula --------------------------------------------------------------

// El menor i de [desde, hasta) que cumple, suponiendo que a partir de uno que
// cumple cumplen todos; `hasta` si ninguno.
function primeroQue(desde, hasta, cumple) {
  let bajo = desde;
  let alto = hasta;
  while (bajo < alto) {
    const medio = (bajo + alto) >> 1;
    if (cumple(medio)) alto = medio;
    else bajo = medio + 1;
  }
  return bajo;
}

/* Las filas no miden todas lo mismo (el año solo sale en los discos que lo
 * tienen), así que no vale un paso fijo: dos búsquedas binarias, porque en el
 * orden del DOM los `top` y los bordes de abajo nunca bajan. */
export function rangoVisible({ arriba, abajo, pintadas, topDe, altoDe }) {
  if (!(pintadas > 0) || abajo <= arriba) return { desde: 0, hasta: 0 };
  const desde = primeroQue(0, pintadas, (i) => topDe(i) + altoDe(i) > arriba);
  const hasta = primeroQue(desde, pintadas, (i) => topDe(i) >= abajo);
  return { desde, hasta };
}

export function desplazamientoPara({ yTarjeta, altoTarjeta, altoVista, tapado }) {
  return Math.max(0, Math.round(yTarjeta + altoTarjeta / 2 - (tapado + (altoVista - tapado) / 2)));
}

// --- cursor y teclado ------------------------------------------------------

// El disco de partida: el cursor; si no hay, el primero que se ve en la
// retícula; y si tampoco, el primero de la ventana.
function cursorDePartida(cursor, rango, ventana) {
  if (cursor >= 0) return cursor;
  if (rango.hasta > rango.desde) return rango.desde;
  return Math.floor(ventana.inicio);
}

function marcaAnterior(inicios, c) {
  let mejor = 0;
  for (const i of inicios) if (i < c && i > mejor) mejor = i;
  return mejor;
}

function marcaSiguiente(inicios, c, total) {
  let mejor = total - 1;
  for (const i of inicios) if (i > c && i < mejor) mejor = i;
  return mejor;
}

// Lo que hace cada acción con el cursor de partida `c`.
function efectoDe(accion, c, { ventana, total, ancho, inicios }) {
  const pagina = Math.max(1, Math.round(tramoDe(ventana)));
  switch (accion) {
    case 'anterior': return { cursor: c - 1 };
    case 'siguiente': return { cursor: c + 1 };
    case 'primero': return { cursor: 0 };
    case 'ultimo': return { cursor: total - 1 };
    case 'marcaAnterior': return { cursor: marcaAnterior(inicios, c) };
    case 'marcaSiguiente': return { cursor: marcaSiguiente(inicios, c, total) };
    case 'paginaAnterior': return { cursor: c - pagina };
    case 'paginaSiguiente': return { cursor: c + pagina };
    case 'acercar': return { cursor: c, ventana: acercar(ventana, FACTOR_BOTON, c + 0.5, total, ancho), animar: true };
    case 'alejar': return { cursor: c, ventana: acercar(ventana, 1 / FACTOR_BOTON, c + 0.5, total, ancho), animar: true };
    case 'todo': return { cursor: c, ventana: ventanaCompleta(total), animar: true };
    default: return { cursor: c, ir: true };
  }
}

export function aplicarAccion(accion, { cursor, ventana, rango, total, ancho, inicios }) {
  if (!ACCIONES.includes(accion)) throw errorDeValor('accion', accion, ACCIONES);
  const c = cursorDePartida(cursor, rango, ventana);
  const efecto = efectoDe(accion, c, { ventana, total, ancho, inicios });
  const resultado = { cursor: efecto.cursor, ventana: efecto.ventana || ventana, ir: !!efecto.ir, animar: !!efecto.animar };
  if (!(total > 0)) return { ...resultado, cursor: -1 };

  resultado.cursor = clamp(resultado.cursor, 0, total - 1);
  const v = resultado.ventana;
  const dentro = resultado.cursor + 1 > v.inicio + TOLERANCIA && resultado.cursor < v.fin - TOLERANCIA;
  if (!dentro) {
    resultado.ventana = centrarEn(v, resultado.cursor + 0.5, total);
    resultado.animar = false;
  }
  return resultado;
}

// --- bocadillo, resumen y lector de pantalla -------------------------------

export function datosBocadillo(disco) {
  const datos = [];
  if (disco.y) datos.push(String(disco.y));
  if (disco._nt) datos.push(`${fmtNum(disco._nt)} ${plural('vista.pistas', disco._nt)}`);
  if (disco.d > 0) datos.push(fmtDurLong(disco.d));
  return {
    titulo: disco.t,
    artista: artistLabel(disco),
    datos,
    // `stats.escuchasTotal` y no `stats.escuchas`: `plural` machaca `{n}` con
    // el número sin formatear, y «1234 escuchas» saldría sin punto de millar.
    escuchas: disco.vc > 0 ? plural('stats.escuchasTotal', disco.vc, { total: fmtNum(disco.vc) }) : null,
    portada: disco.th || '',
  };
}

/* Con `dedo` y `abajo` a la vez (banda pegada, dedo encima) el bocadillo iría
 * debajo de la mano: se arrima al lado contrario del dedo y va sin flecha,
 * porque el cursor del lienzo ya señala la columna. */
export function posicionBocadillo({ xColumna, anchoBocadillo, anchoBanda, abajo, dedo }) {
  const pegadoDerecha = anchoBanda - MARGEN_BOCADILLO - anchoBocadillo;
  if (dedo && abajo) {
    const left = xColumna >= anchoBanda / 2 ? MARGEN_BOCADILLO : Math.max(MARGEN_BOCADILLO, pegadoDerecha);
    return { left, flechaX: null };
  }
  const left = pegadoDerecha < MARGEN_BOCADILLO
    ? MARGEN_BOCADILLO
    : clamp(xColumna - anchoBocadillo / 2, MARGEN_BOCADILLO, pegadoDerecha);
  return { left, flechaX: clamp(xColumna - left, FLECHA_MIN, anchoBocadillo - FLECHA_MIN) };
}

export function resumenVentana(lista, orden, ventana) {
  const total = lista.length;
  if (sinZoom(ventana, total)) return null;
  const desde = Math.floor(ventana.inicio) + 1;
  const hasta = Math.min(total, Math.ceil(ventana.fin));
  return { desde, hasta, total, anios: orden === 'anio' ? aniosDe(lista, desde - 1, hasta) : null };
}

// [menor, mayor] de los años distintos de 0 entre `desde` y `hasta` (excluido).
function aniosDe(lista, desde, hasta) {
  let menor = Infinity;
  let mayor = -Infinity;
  for (let i = desde; i < hasta; i++) {
    const y = lista[i].y;
    if (!y) continue;
    menor = Math.min(menor, y);
    mayor = Math.max(mayor, y);
  }
  return menor === Infinity ? null : [menor, mayor];
}

export function valorAria(disco) {
  return `${disco.t} — ${artistLabel(disco)}${disco.y ? `, ${disco.y}` : ''}`;
}

// --- animación -------------------------------------------------------------

const recortarT = (t) => clamp(t, 0, 1);

export function curvaReorden(t) {
  const x = recortarT(t);
  return x < 0.5 ? 4 * x ** 3 : 1 - (-2 * x + 2) ** 3 / 2;
}

export function curvaModo(t) {
  return (1 - Math.cos(Math.PI * recortarT(t))) / 2;
}

export function curvaZoom(t) {
  return 1 - (1 - recortarT(t)) ** 3;
}

export function planReorden(clavesViejas, lista) {
  const viejo = new Map(clavesViejas.map((k, i) => [k, i]));
  const plan = new Int32Array(lista.length);
  lista.forEach((disco, j) => { plan[j] = viejo.has(disco.k) ? viejo.get(disco.k) : j; });
  return plan;
}

export function posicionEnReorden(origen, j, total, ms) {
  const retraso = total > 1 ? (ESCALONADO_REORDEN * j) / (total - 1) : 0;
  const avance = curvaReorden((ms - retraso) / DURACION_REORDEN);
  return origen[j] + (j - origen[j]) * avance;
}

// Canales r, g, b y alfa de un color en uno de FORMATOS_DE_COLOR.
function leerColor(color) {
  const s = String(color).trim();
  let m = /^#([0-9a-f])([0-9a-f])([0-9a-f])$/i.exec(s);
  if (m) return [...m.slice(1).map((c) => parseInt(c + c, 16)), 1];
  m = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i.exec(s);
  if (m) return [...m.slice(1).map((c) => parseInt(c, 16)), 1];
  const numero = '\\s*(\\d*\\.?\\d+)\\s*';
  m = new RegExp(`^rgb\\(${numero},${numero},${numero}\\)$`, 'i').exec(s);
  if (m) return [...m.slice(1).map(Number), 1];
  m = new RegExp(`^rgba\\(${numero},${numero},${numero},${numero}\\)$`, 'i').exec(s);
  if (m) return m.slice(1).map(Number);
  throw errorDeValor('color', color, FORMATOS_DE_COLOR);
}

export function mezclarColor(a, b, t) {
  const ca = leerColor(a);
  const cb = leerColor(b);
  const [r, g, bl, alfa] = ca.map((v, i) => v + (cb[i] - v) * t);
  const canal = (v) => Math.round(v);
  return `rgba(${canal(r)}, ${canal(g)}, ${canal(bl)}, ${Math.round(alfa * DECIMALES_ALFA) / DECIMALES_ALFA})`;
}
