// Modo radio del motor, en lógica pura: el estado que comparten engine.js y la
// barra, los cálculos de retraso y de emisora vecina, el desvanecido del
// temporizador y su persistencia en `gb-radio`. Sin DOM, sin red y sin
// `localStorage` directo: el almacén entra por parámetro, como en busquedas.js.

// La clave de `localStorage` de la radio, con el mismo prefijo gb- que el resto.
const CLAVE = 'gb-radio';

// Por debajo de estos segundos se considera que suena en directo.
export const UMBRAL_DIRECTO = 5;

/* Minutos de pausa en directo por defecto, si el ajuste del servidor todavía no
 * se ha leído. Una sola definición: la usan engine.js y playerbar.js. */
export const MINUTOS_DIRECTO_DEFECTO = 30;

/* Volumen de una emisora: un número finito y positivo. Sin emisora o sin valor
 * válido vale 1, el mismo valor por defecto que pone el servidor al crearla:
 * una emisora sin volumen guardado nunca suena en silencio. Pura. */
export function volumenEmisora(emisora) {
  const v = emisora && emisora.volumen;
  return typeof v === 'number' && isFinite(v) && v > 0 ? v : 1;
}

// Los últimos milisegundos del temporizador en los que el volumen baja a cero.
export const DESVANECIDO_MS = 10000;

/* El estado del modo radio. Cada campo es el que fija el contrato; `lista` la
 * pone radio-vista o se pide al ponerse, y `pausadaEn` vale 0 cuando no está
 * pausada. */
export const radio = {
  activa: false,        // modo radio
  emisora: null,        // objeto Emisora del servidor
  lista: [],            // emisoras en orden (para siguiente/anterior)
  sonando: false,
  retraso: 0,           // segundos pedidos (0 = directo)
  pausadaEn: 0,         // Date.now() al pausar, 0 si no
  conexion: 'parada',   // 'conectando'|'sonando'|'reconectando'|'caida'|'parada'
  titulo: '', disponible: 0, codec: '', bitrate: 0, ultimos: [],
  desde: 0,             // Date.now() al empezar a sonar (tiempo escuchado)
};

/* El temporizador de apagado, compartido por música y radio. `fin` es el
 * Date.now() del apagado (0 con modo 'fin' o al cancelar); `modo` distingue
 * minutos de fin de pista y de cancelado. */
export const temporizador = { fin: 0, modo: null };

/* Retraso al reanudar tras una pausa: lo que ya llevaba más lo que ha durado
 * la pausa. Si el resultado se pasa del búfer disponible se vuelve al directo
 * (0), que es lo que evita quedarse esperando un trozo ya descartado. */
export function retrasoAlReanudar(retraso, pausadaEn, ahora, disponibleMax) {
  const acumulado = Number(retraso) + (Number(ahora) - Number(pausadaEn)) / 1000;
  if (acumulado > Number(disponibleMax)) return 0;
  return acumulado;
}

/* El retraso que de verdad se oye (o se oirá al reanudar): mientras suena, el
 * pedido; en pausa, el de reanudar, que crece con el reloj. Pura. */
export function retrasoEfectivo(sonando, retraso, pausadaEn, ahora, disponibleMax) {
  if (sonando) return Number(retraso) || 0;
  return retrasoAlReanudar(retraso, pausadaEn, ahora, disponibleMax);
}

/* Tiempo escuchado acumulado (ms): lo ya sumado más el tramo en curso desde
 * `desde`. Sin `desde` (en pausa) no suma. Pura. */
export function acumularEscucha(acumulado, desde, ahora) {
  const base = Number(acumulado) || 0;
  const d = Number(desde) || 0;
  if (!d) return base;
  return base + Math.max(0, Number(ahora) - d);
}

/* La emisora vecina en la lista, con vuelta por los extremos. Sin lista no hay
 * vecina; si `idActual` no está en la lista se entra por el extremo que marca
 * el paso (el primero hacia delante, el último hacia atrás). */
export function vecina(lista, idActual, paso) {
  const n = Array.isArray(lista) ? lista.length : 0;
  if (!n) return null;
  let i = lista.findIndex((e) => e && e.id === idActual);
  if (i === -1) i = Number(paso) >= 0 ? -1 : 0;
  const j = ((i + Number(paso)) % n + n) % n;
  return lista[j];
}

// ¿Suena en directo? El umbral es estricto: con el valor del umbral ya no lo es.
export function esDirecto(retraso) {
  return Number(retraso) < UMBRAL_DIRECTO;
}

/* Lectura de `gb-radio`. Nunca lanza: sin almacén que responda, JSON roto o una
 * forma que no sea la del contrato ({id, emisora, retraso}) devuelve null. */
export function leer(almacen) {
  let bruto;
  try { bruto = almacen.getItem(CLAVE); } catch { return null; }
  if (typeof bruto !== 'string') return null;
  let datos;
  try { datos = JSON.parse(bruto); } catch { return null; }
  if (!datos || typeof datos !== 'object' || Array.isArray(datos)) return null;
  if (!datos.id || !datos.emisora) return null;
  return datos;
}

/* Escritura de `gb-radio`. Con `datos` nulo se borra la clave (al salir de
 * radio); si el almacén falla —cuota o ventana privada— se traga el error y se
 * avisa por consola, como en busquedas.js. */
export function guardar(almacen, datos) {
  try {
    if (datos == null) almacen.removeItem(CLAVE);
    else almacen.setItem(CLAVE, JSON.stringify(datos));
  } catch (err) {
    console.warn('gb-radio: setItem ha fallado', err);
  }
}

/* El nuevo estado del temporizador: con minutos, el instante exacto del
 * apagado; con 'fin', sin instante (se apaga al acabar la pista); con null,
 * cancelado. */
export function calcularFinTemporizador(ahora, minutos) {
  if (minutos === 'fin') return { fin: 0, modo: 'fin' };
  if (minutos == null) return { fin: 0, modo: null };
  return { fin: Number(ahora) + Number(minutos) * 60000, modo: 'minutos' };
}

/* Multiplicador del volumen durante el desvanecido: 1 hasta que quedan los
 * últimos 10 s y baja en línea recta hasta 0 justo al apagarse. */
export function volumenDeDesvanecido(restanteMs) {
  const restante = Number(restanteMs);
  if (restante >= DESVANECIDO_MS) return 1;
  if (restante <= 0) return 0;
  return restante / DESVANECIDO_MS;
}

/* Los segundos de pausa en directo que da el ajuste de minutos del servidor. */
export function segundosDeMinutos(minutos) {
  return Number(minutos) * 60;
}

/* Plan de reconexión del flujo: esperas de 1, 2 y 4 s; al cuarto fallo se da
 * por caída. Devuelve {espera, caida}; con caida, espera es 0. */
export function planDeReintento(intento) {
  const esperas = [1000, 2000, 4000];
  if (Number(intento) >= esperas.length) return { espera: 0, caida: true };
  return { espera: esperas[Number(intento)], caida: false };
}

/* Revisión del temporizador en un instante: si toca apagar y con qué factor
 * baja el volumen (1 mientras no toca desvanecer). */
export function revisionDeTemporizador(modo, fin, ahora) {
  if (modo !== 'minutos') return { apagar: false, factor: 1 };
  const restante = Number(fin) - Number(ahora);
  if (restante <= 0) return { apagar: true, factor: 0 };
  return { apagar: false, factor: volumenDeDesvanecido(restante) };
}
