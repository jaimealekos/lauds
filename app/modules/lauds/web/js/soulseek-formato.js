// Textos puros del módulo Soulseek: conexión, línea de estado de un trabajo,
// datos de una fuente, anillo de la barra y novedades entre dos sondeos. Todo
// sale traducido con texto()/plural(). Sin DOM ni store.js.

import { texto, plural } from './idiomas.js';
import { esc, fmtNum, fmtSize, fmtDur, fmtDurLong } from './fmt.js';
import { partesRelativas } from './edicion-utiles.js';
import { unir } from './rutas.js';
import { I } from './icons.js';
import { esActivo, esPorProcesar } from './soulseek-utiles.js';

const BYTES_POR_MIB = 1024 * 1024;
const VELOCIDAD_RAPIDA = BYTES_POR_MIB;
const SEPARADOR = ' · ';
const SEPARADOR_RUTA = ' › ';
const SIN_DATO = '—';
// Marcas privadas que envuelven las cifras mientras se arma un texto, para
// sacar de una sola traducción el texto plano y el HTML con `.num`.
const INICIO_CIFRA = '\u0001';
const FIN_CIFRA = '\u0002';
const RX_MARCA = /[\u0001\u0002]/g;
const MS_POR_MINUTO = 60 * 1000;
// Detalle de espera que manda el servidor -> clave del texto.
const ESPERAS = {
  conectando: 'conectando',
  indirecta: 'indirecta',
  desconectado: 'desconectado',
  'sin-respuesta': 'sinRespuesta',
  cola: 'cola',
  rechazada: 'rechazada',
};
const RX_MARCADOR = /\{(\w+)\}/g;
const RX_CIFRA = /\u0001([^\u0002]*)\u0002/g;

const ESTADOS_SIN_BYTES = ['en-cola', 'conectando', 'esperando'];
const CONEXIONES_CAIDAS = ['reintentando', 'caido', 'expulsado'];
// Clase del semáforo del piloto (soulseek-piloto §2).
const PUNTO_PILOTO = {
  conectado: 'ok',
  conectando: 'va',
  reintentando: 'va',
  desconectado: 'fuera',
  'sin-cuenta': 'fuera',
  caido: 'mal error',
  expulsado: 'mal error',
  credenciales: 'mal error',
};

const CONEXION = {
  apagado: { clave: 'apagado', punto: '', accion: 'config' },
  'sin-cuenta': { clave: 'sinCuenta', punto: 'fuera', accion: 'config' },
  conectando: { clave: 'conectando', punto: 'va', ocupado: true, desconectar: true },
  conectado: { clave: 'conectado', punto: 'ok', accion: 'desconectar' },
  desconectado: { clave: 'desconectado', punto: 'fuera', accion: 'conectar' },
  reintentando: { clave: 'reintentando', punto: 'va', ocupado: true },
  expulsado: { clave: 'expulsado', corta: 'corto.expulsado', punto: 'mal', accion: 'conectar' },
  credenciales: { clave: 'credenciales', corta: 'corto.credenciales', punto: 'mal', accion: 'config' },
  caido: { clave: 'caido', corta: 'corto.caido', punto: 'mal', accion: 'conectar' },
};
// Una conexión desconocida se lee como apagada: no hay nada que hacer con ella.
const CONEXION_POR_DEFECTO = 'apagado';
// El verbo del control de conexión del panel (K.1.5).
const VERBO_CONEXION = {
  conectar: 'soulseek.conexion.conectar',
  desconectar: 'soulseek.conexion.desconectar',
  config: 'soulseek.conexion.irConfig',
};

/* El estado de conexión en dos piezas: el texto largo (el del aviso de la
 * vista) y el control del panel (K.1.5), con su texto corto, su verbo y la
 * acción que toca. */
export function textoConexion(estado) {
  // Hit&Run en reposo: ni conectado ni caído, esperando a que se pida algo.
  if (estado && estado.modo === 'hitrun' && estado.conexion === 'desconectado') {
    const larga = texto('soulseek.conexion.espera');
    const verbo = texto('soulseek.conexion.conectar');
    return {
      punto: 'reposo',
      texto: larga,
      corto: texto('soulseek.conexion.corto.espera'),
      verbo,
      accion: 'conectar',
      enlace: false,
      ocupado: false,
      etiqueta: texto('soulseek.conexion.etiqueta', { estado: larga, verbo }),
      conectar: true,
      desconectar: false,
      aConfig: false,
    };
  }
  const nombre = estado && CONEXION[estado.conexion] ? estado.conexion : CONEXION_POR_DEFECTO;
  const datos = CONEXION[nombre];
  const usuario = (estado && estado.usuario) || '';
  const larga = texto(`soulseek.conexion.${datos.clave}`, { usuario });
  const ocupado = !!datos.ocupado;
  const accion = datos.accion || '';
  const verbo = accion ? texto(VERBO_CONEXION[accion]) : '';
  const corto = nombre === 'conectado' ? usuario : texto(`soulseek.conexion.${datos.corta || datos.clave}`);
  const etiqueta = ocupado
    ? larga
    : accion === 'config'
      ? texto('soulseek.conexion.etiquetaConfig', { estado: larga })
      : texto('soulseek.conexion.etiqueta', { estado: larga, verbo });
  return {
    punto: datos.punto,
    texto: larga,
    corto,
    verbo,
    accion,
    enlace: accion === 'config',
    ocupado,
    etiqueta,
    conectar: accion === 'conectar',
    desconectar: !!datos.desconectar || accion === 'desconectar',
    aConfig: accion === 'config',
  };
}

/* La clase del semáforo del piloto: verde conectado, latido mientras hay una
 * conexión en vuelo, aro verde en reposo de Hit&Run, hueco rojo sin sesión y
 * rojo con halo en los errores (§2). Sin conexión conocida (o el módulo
 * apagado) no hay semáforo. */
export function puntoPiloto(estado) {
  const conexion = (estado && estado.conexion) || '';
  if (conexion === 'desconectado' && estado.modo === 'hitrun') return 'reposo';
  return PUNTO_PILOTO[conexion] || '';
}

// --------------------------------------------------------------- trabajos

const cifra = (valor) => `${INICIO_CIFRA}${valor}${FIN_CIFRA}`;
const planoDe = (marcado) => marcado.replace(RX_MARCA, '');
const htmlDe = (marcado) => esc(marcado).replace(RX_CIFRA, '<span class="num">$1</span>');
const porcentaje = (progreso) => Math.max(0, Math.min(100, Math.round((progreso || 0) * 100)));
const velocidadTexto = (bytesPorSegundo) => `${fmtSize(bytesPorSegundo)}/s`;
const rutaRelativa = (ruta, raices) => partesRelativas(ruta, raices).join(SEPARADOR_RUTA);

export function quedanMs(trabajo) {
  if (!trabajo.velocidad) return null;
  return Math.max(0, Math.round(((trabajo.total - trabajo.bytes) / trabajo.velocidad) * 1000));
}

export function delanteDe(trabajos, trabajo) {
  const procesando = !!trabajo.procesando;
  return trabajos.filter((t) => t.estado === 'en-cola' && !!t.procesando === procesando && t.creado < trabajo.creado).length;
}

/* «Descargando · 45 % · 366 MB de 812 MB» (o «45 %» en corto): la plantilla
 * cortada antes del cuarto (o segundo) separador, con sus marcadores puestos. */
function descargandoSinVelocidad(corto, datos) {
  const plantilla = texto(corto ? 'soulseek.estado.descargandoCorto' : 'soulseek.estado.descargando');
  return plantilla
    .split(SEPARADOR)
    .slice(0, corto ? 1 : 3)
    .join(SEPARADOR)
    .replace(RX_MARCADOR, (marcador, nombre) => (nombre in datos ? datos[nombre] : marcador));
}

/* «hace 4 min» a partir de un instante unix en segundos. */
function haceTexto(desde, ahoraMs) {
  const ms = ahoraMs - desde * 1000;
  return ms < MS_POR_MINUTO
    ? texto('soulseek.espera.haceMomento')
    : texto('soulseek.espera.hace', { t: cifra(fmtDurLong(ms)) });
}

/* El porqué de la espera de un trabajo («esperando»): qué pasa con el par y
 * cuánto lleva. Cadena vacía si el servidor no manda detalle. */
export function detalleEspera(trabajo, ahoraMs = Date.now()) {
  const espera = trabajo && trabajo.espera;
  if (!espera || !ESPERAS[espera.detalle]) return '';
  const usuario = (trabajo.fuente && trabajo.fuente.usuario) || '';
  const hace = espera.desde ? haceTexto(espera.desde, ahoraMs) : '';
  // Con puesto conocido la línea de estado ya dice «En la cola de X: puesto N»: solo falta el tiempo.
  if (espera.detalle === 'cola' && espera.puesto != null) return hace;
  let clave = `soulseek.espera.${ESPERAS[espera.detalle]}`;
  if (espera.detalle === 'cola') clave += 'SinPuesto';
  const marcado = texto(clave, { usuario, motivo: espera.motivo || '' });
  return hace ? marcado + SEPARADOR + hace : marcado;
}

function estadoDescargando(trabajo, corto) {
  const datos = {
    p: cifra(porcentaje(trabajo.progreso)),
    bytes: cifra(fmtSize(trabajo.bytes)),
    total: cifra(fmtSize(trabajo.total)),
  };
  if (!trabajo.velocidad) return descargandoSinVelocidad(corto, datos);
  const clave = corto ? 'soulseek.estado.descargandoCorto' : 'soulseek.estado.descargando';
  return texto(clave, { ...datos, velocidad: cifra(velocidadTexto(trabajo.velocidad)), t: cifra(fmtDur(quedanMs(trabajo))) });
}

function marcadoDeEstado(trabajo, { delante, corto, raices }) {
  const usuario = (trabajo.fuente && trabajo.fuente.usuario) || '';
  // Hit&Run desconectó con el trabajo pendiente: se vuelve a pedir al conectar
  // (tarea 100), así que su puesto viejo ya no dice nada.
  if (trabajo.esperaRed) return texto('soulseek.estado.esperaRed', { usuario });
  switch (trabajo.estado) {
    case 'en-cola':
      // Un procesado esperando turno ya tiene el disco bajado: no se lee como
      // una descarga en espera (T85).
      if (trabajo.procesando) {
        return delante > 0
          ? texto('soulseek.estado.enColaProcesarDelante', { n: cifra(fmtNum(delante)) })
          : texto('soulseek.estado.enColaProcesar');
      }
      return texto('soulseek.estado.enCola', { n: cifra(fmtNum(delante)) });
    case 'conectando': return texto('soulseek.estado.conectando', { usuario });
    case 'esperando':
      return trabajo.posicionCola
        ? texto('soulseek.estado.esperandoPuesto', { usuario, n: cifra(fmtNum(trabajo.posicionCola)) })
        : texto('soulseek.estado.esperando', { usuario });
    case 'descargando': return estadoDescargando(trabajo, corto);
    case 'verificando': return texto('soulseek.estado.verificando');
    case 'moviendo': return texto('soulseek.estado.moviendo', { destino: rutaRelativa(trabajo.destino, raices) });
    case 'etiquetando': return texto('soulseek.estado.etiquetando');
    case 'escaneando': return texto('soulseek.estado.escaneando');
    case 'por-procesar': return texto('soulseek.estado.porProcesar');
    case 'listo': {
      const ruta = trabajo.rutaFinal || unir(trabajo.destino || '/', trabajo.nombreCarpeta);
      return texto('soulseek.estado.listo', { ruta: rutaRelativa(ruta, raices) });
    }
    case 'fallido': return texto('soulseek.estado.fallido', { error: trabajo.error || '' });
    default: return texto('soulseek.estado.cancelado');
  }
}

/* La línea de estado de una fila de trabajo, en texto plano y en HTML (cada
 * cifra en `<span class="num">`, el resto escapado). */
export function lineaEstado(trabajo, { delante = 0, corto = false, raices = [], ahora = Date.now() } = {}) {
  let marcado = marcadoDeEstado(trabajo, { delante, corto, raices });
  const detalle = !corto && trabajo.estado === 'esperando' ? detalleEspera(trabajo, ahora) : '';
  if (detalle) marcado += SEPARADOR + detalle;
  if (trabajo.intento > 1) marcado += SEPARADOR + texto('soulseek.estado.intento', { n: cifra(trabajo.intento) });
  return { texto: planoDe(marcado), html: htmlDe(marcado) };
}

const BARRA = {
  'en-cola': 'vacia',
  conectando: 'indeterminada',
  esperando: 'indeterminada',
  descargando: 'progreso',
  verificando: 'indeterminada',
  moviendo: 'llena',
  etiquetando: 'llena',
  escaneando: 'llena',
};

export function barraDe(trabajo) {
  // Un procesado en cola ya tiene el disco bajado: la barra sale llena, nunca
  // vacía ni a medias (T85).
  if (trabajo.estado === 'en-cola' && trabajo.procesando) return { tipo: 'llena', p: 100 };
  const tipo = BARRA[trabajo.estado] || null;
  if (tipo === 'progreso') return { tipo, p: porcentaje(trabajo.progreso) };
  return { tipo, p: tipo === 'llena' ? 100 : 0 };
}

// -------------------------------------- botón de descarga de Buscar (T38)

/* El texto del botón «Descargar carpeta» de la pestaña Buscar mientras baja
 * (K.3.2): «47 % · 1,2 MB/s», con las dos cifras en `.num` (Geist Mono) y los
 * anchos fijos `.sk-lite-pc` / `.sk-lite-vel`; sin velocidad, «Descargando
 * 47 %». `p` es el porcentaje ya redondeado (0-100) y `bytesPorSegundo` la
 * velocidad. Devuelve el texto plano y el HTML. */
export function textoDescarga(p, bytesPorSegundo) {
  const cifraP = String(p);
  if (!bytesPorSegundo) {
    const [antes, despues] = texto('soulseek.lite.fase.descargando').split('{p}');
    return {
      texto: `${antes}${cifraP}${despues}`,
      html: `${esc(antes)}<span class="num">${cifraP}</span>${esc(despues)}`,
    };
  }
  const [partePc, parteVel] = texto('soulseek.lite.fase.velocidad').split(SEPARADOR);
  const pc = partePc.replace('{p}', cifraP);
  const velocidad = parteVel.replace('{velocidad}', velocidadTexto(bytesPorSegundo));
  return {
    texto: `${pc}${SEPARADOR}${velocidad}`,
    html: `<span class="num sk-lite-pc">${esc(pc)}</span>${SEPARADOR}<span class="num sk-lite-vel">${esc(velocidad)}</span>`,
  };
}

// ---------------------------------------------------------------- insignias

const INSIGNIAS = {
  tengo: { clave: 'tengo', icono: 'check' },
  cola: { clave: 'cola' },
  bajando: { clave: 'bajando' },
  falla: { clave: 'falla', icono: 'x' },
};

/* La insignia de la portada de un disco (§5.1). En `bajando`, la palabra va en
 * `.largo` para que el CSS la quite en pantallas estrechas; con `corta` no sale.
 * El texto completo va siempre en `aria-label`. */
export function insigniaHtml(estadoDisco, { corta = false } = {}) {
  const datos = estadoDisco && INSIGNIAS[estadoDisco.tipo];
  if (!datos) return '';
  const completo = texto(`soulseek.insignia.${datos.clave}`, { p: estadoDisco.p });
  let contenido = esc(completo);
  if (estadoDisco.tipo === 'bajando') {
    const marcado = texto('soulseek.insignia.bajando', { p: INICIO_CIFRA });
    const corte = marcado.indexOf(INICIO_CIFRA);
    const palabra = esc(marcado.slice(0, corte));
    const cifras = `<span class="num">${esc(estadoDisco.p)}${esc(marcado.slice(corte + 1))}</span>`;
    contenido = corta ? cifras : `<span class="largo">${palabra}</span>${cifras}`;
  }
  const icono = datos.icono ? I[datos.icono] : '';
  return `<span class="sk-insignia ${estadoDisco.tipo}" aria-label="${esc(completo)}">${icono}${contenido}</span>`;
}

// ------------------------------------------------------------------ fuentes

const AVISOS_FUENTE = {
  'transcodificado?': { clave: 'transcodificado', mal: false },
  'muestra?': { clave: 'muestra', mal: false },
  incompleto: { clave: 'incompleto', mal: true },
};

function tituloDePistas(fuente, faltan) {
  const partes = [];
  if (fuente.esperadas > 0 && !faltan.length) {
    partes.push(texto('soulseek.fuente.tieneTodas', { n: fuente.esperadas }));
  } else if (faltan.length) {
    partes.push(faltan.join(', '));
  }
  if (fuente.sobran > 0) partes.push(plural('soulseek.fuente.sobran', fuente.sobran));
  return partes.join(' ');
}

function datosDeVelocidad(fuente) {
  return fuente.velocidad > 0 ? velocidadTexto(fuente.velocidad) : SIN_DATO;
}

export function datosFuente(fuente) {
  const faltan = fuente.faltan || [];
  const pistas = fuente.esperadas > 0
    ? `${fuente.pistas}/${fuente.esperadas}`
    : plural('soulseek.fuente.pistasSin', fuente.pistas);
  const calidad = fuente.calidad || (fuente.formato === 'mixto' ? texto('soulseek.fuente.mixto') : '');
  const tamano = fmtSize(fuente.tamano);
  const velocidad = datosDeVelocidad(fuente);
  const cola = fuente.libre ? texto('soulseek.fuente.libre') : texto('soulseek.fuente.cola', { n: fuente.cola });
  const avisos = (fuente.avisos || [])
    .filter((aviso) => AVISOS_FUENTE[aviso])
    .map((aviso) => ({ texto: texto(`soulseek.fuente.${AVISOS_FUENTE[aviso].clave}`), mal: AVISOS_FUENTE[aviso].mal }));
  return {
    calidad,
    flac: fuente.formato === 'flac',
    pistas,
    completa: fuente.esperadas > 0 && !faltan.length,
    faltan: faltan.length ? plural('soulseek.fuente.faltan', faltan.length) : '',
    sobran: fuente.sobran || 0,
    tamano,
    velocidad,
    cola,
    libre: !!fuente.libre,
    avisos,
    etiqueta: texto('soulseek.fuente.etiqueta', {
      usuario: fuente.usuario, calidad, p: fuente.pistas, e: fuente.esperadas || fuente.pistas, tamano, velocidad, cola,
    }),
    titulo: tituloDePistas(fuente, faltan),
  };
}

/* «Completa · FLAC · sin cola · rápida»: por qué es la mejor opción. */
export function porqueMejor(fuente) {
  const faltan = fuente.faltan || [];
  const partes = [];
  if (fuente.esperadas > 0) {
    partes.push(faltan.length ? plural('soulseek.mejor.leFaltan', faltan.length) : texto('soulseek.mejor.completa'));
  }
  partes.push(fuente.formato === 'flac' ? 'FLAC' : fuente.calidad);
  partes.push(fuente.libre || !fuente.cola ? texto('soulseek.mejor.sinCola') : texto('soulseek.mejor.colaDe', { n: fuente.cola }));
  if (fuente.velocidad >= VELOCIDAD_RAPIDA) partes.push(texto('soulseek.mejor.rapida'));
  return partes.filter(Boolean).join(SEPARADOR);
}

// ------------------------------------------------------------------- anillo

const ANILLO_OCULTO = { visible: false, clases: [], contador: null, etiqueta: '', p: 0 };

function sinVer(trabajos, estadoFinal, vistoHasta) {
  return trabajos.filter((t) => t.estado === estadoFinal && (t.terminado || 0) > (vistoHasta || 0));
}

/* El dato de la derecha de una fila del nav de la ficha (≤ 900 px): la misma
 * etiqueta del botón sin su rótulo delante («2 en marcha · 47 %»). La coma del
 * texto se cambia por el separador de la casa, que es el mismo de las cifras. */
function datoDe(etiqueta, rotulo) {
  const prefijo = `${texto(rotulo)}: `;
  const dato = etiqueta.startsWith(prefijo) ? etiqueta.slice(prefijo.length) : etiqueta;
  return dato.replace(', ', SEPARADOR);
}

/* El botón de Transferencias: con el módulo encendido siempre está. El
 * contador manda en este orden: activos, fallidos sin ver y terminados sin
 * ver. Lo de Procesar lleva su propia insignia aparte (`resumenProcesar`). */
export function resumenAnillo(estado, trabajos, vistoHasta) {
  if (!estado || !estado.activo) {
    return { ...ANILLO_OCULTO, etiqueta: texto('soulseek.barra.transferencias'), dato: '' };
  }
  const lista = trabajos || [];
  const activos = lista.filter(esActivo);
  const fallidos = sinVer(lista, 'fallido', vistoHasta).length;
  const listos = sinVer(lista, 'listo', vistoHasta).length;
  const p = porcentaje(estado.progreso);
  if (activos.length) {
    const indeterminado = activos.every((t) => ESTADOS_SIN_BYTES.includes(t.estado));
    const desconectado = CONEXIONES_CAIDAS.includes(estado.conexion);
    const clases = ['activo'];
    if (indeterminado) clases.push('indeterminado');
    if (desconectado) clases.push('desconectado');
    let etiqueta = texto('soulseek.barra.activas', { n: activos.length, p });
    if (desconectado) etiqueta = texto('soulseek.barra.pausa');
    else if (indeterminado) etiqueta = texto('soulseek.barra.espera', { n: activos.length });
    return {
      visible: true, clases, contador: { tipo: 'n', n: activos.length }, etiqueta,
      dato: datoDe(etiqueta, 'soulseek.barra.transferencias'), p,
    };
  }
  if (fallidos) {
    const etiqueta = texto('soulseek.barra.errores', { n: fallidos });
    return { visible: true, clases: [], contador: { tipo: 'mal', n: fallidos }, etiqueta, dato: datoDe(etiqueta, 'soulseek.barra.transferencias'), p: 0 };
  }
  if (listos) {
    const etiqueta = texto('soulseek.barra.nuevas', { n: listos });
    return { visible: true, clases: [], contador: { tipo: 'ok', n: listos }, etiqueta, dato: datoDe(etiqueta, 'soulseek.barra.transferencias'), p: 0 };
  }
  return { visible: true, clases: [], contador: null, etiqueta: texto('soulseek.barra.transferencias'), dato: '', p: 0 };
}

/* La insignia y la etiqueta de Procesar: solo con pendientes, y «99+» desde
 * cien. `texto` es la cifra ya formateada para la insignia. */
export function resumenProcesar(trabajos) {
  const n = (trabajos || []).filter(esPorProcesar).length;
  if (!n) {
    return { visible: false, n: 0, contador: null, etiqueta: texto('soulseek.barra.procesar'), dato: '' };
  }
  const cifra = n >= 100 ? '99+' : fmtNum(n);
  return {
    visible: true,
    n,
    contador: { tipo: 'n', n, texto: cifra },
    etiqueta: plural('soulseek.barra.porProcesar', n),
    dato: cifra,
  };
}

/* Trabajos que han terminado entre dos sondeos. El primer sondeo (`antes`
 * vacío) no avisa de lo que ya estaba hecho al abrir lauds. */
export function novedades(antes, ahora) {
  const resultado = { listos: [], fallidos: [] };
  if (!antes.length) return resultado;
  const previos = new Map(antes.map((t) => [t.id, t]));
  for (const trabajo of ahora) {
    const previo = previos.get(trabajo.id);
    if (previo && !esActivo(previo)) continue;
    if (trabajo.estado === 'listo') resultado.listos.push(trabajo);
    else if (trabajo.estado === 'fallido') resultado.fallidos.push(trabajo);
  }
  return resultado;
}
