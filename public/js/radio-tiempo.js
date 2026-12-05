// radio-tiempo — la agregación pura del tiempo escuchado de radio para la
// sección «Radio» de laudstats (docs/modulos/radio-laudstats.md). Recibe las
// filas de GET /api/radio/tiempo y devuelve los totales. Sin DOM y sin red.

/* Los días que abarca cada periodo de la barra de laudstats. `all` no lleva
 * límite: el servidor devuelve todo lo que tenga. */
const DIAS_PERIODO = { '7d': 7, '30d': 30, '90d': 90, '365d': 365 };

/* Tope al rellenar días vacíos: un rango absurdo no puede dejar la función
 * dando vueltas. */
const MAX_DIAS = 4000;

const DIA_VALIDO = /^\d{4}-\d{2}-\d{2}$/;

function segundosDe(valor) {
  const n = Number(valor);
  return Number.isFinite(n) && n > 0 ? n : 0;
}

/* 'AAAA-MM-DD' más un día, sin depender de la zona horaria. */
function siguienteDia(dia) {
  const [a, m, d] = dia.split('-').map(Number);
  const t = new Date(Date.UTC(a, m - 1, d + 1));
  const aa = t.getUTCFullYear();
  const mm = String(t.getUTCMonth() + 1).padStart(2, '0');
  const dd = String(t.getUTCDate()).padStart(2, '0');
  return `${aa}-${mm}-${dd}`;
}

/* Los días con datos, ordenados y con los huecos intermedios a cero. */
function rellenarDias(mapa) {
  const dias = [...mapa.keys()].filter((d) => DIA_VALIDO.test(d)).sort();
  if (!dias.length) return [];
  const fin = dias[dias.length - 1];
  const salida = [];
  let cursor = dias[0];
  while (cursor <= fin && salida.length < MAX_DIAS) {
    salida.push({ dia: cursor, segundos: mapa.get(cursor) || 0 });
    cursor = siguienteDia(cursor);
  }
  return salida;
}

/**
 * Suma las filas de `/api/radio/tiempo` por emisora y por día. Las emisoras
 * salen de mayor a menor tiempo; los días, de más antiguo a más reciente y con
 * los huecos intermedios rellenos a cero. Pura.
 */
export function agregar(filas) {
  const porEmisora = new Map();
  const porDia = new Map();
  let total = 0;
  for (const f of filas || []) {
    if (!f || typeof f !== 'object') continue;
    const seg = segundosDe(f.segundos);
    if (!seg) continue;
    total += seg;
    const id = String(f.emisora ?? '');
    const nombre = String(f.nombre ?? '');
    const em = porEmisora.get(id);
    if (em) {
      em.segundos += seg;
      if (nombre) em.nombre = nombre;
    } else {
      porEmisora.set(id, { emisora: id, nombre, segundos: seg });
    }
    const dia = String(f.dia ?? '');
    if (DIA_VALIDO.test(dia)) porDia.set(dia, (porDia.get(dia) || 0) + seg);
  }
  return {
    porEmisora: [...porEmisora.values()].sort((a, b) => b.segundos - a.segundos),
    porDia: rellenarDias(porDia),
    total,
  };
}

/* 'AAAA-MM-DD' de una fecha local. */
function fechaLocal(d) {
  const a = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  return `${a}-${m}-${dd}`;
}

/**
 * El rango `desde`/`hasta` (fechas locales 'AAAA-MM-DD') que corresponde al
 * periodo de la barra de laudstats; `all` va sin límites. `hoy` se inyecta en
 * las pruebas. Pura.
 */
export function rangoPeriodo(periodo, hoy = new Date()) {
  const dias = DIAS_PERIODO[periodo];
  if (!dias) return { desde: '', hasta: '' };
  const desde = new Date(hoy.getFullYear(), hoy.getMonth(), hoy.getDate());
  desde.setDate(desde.getDate() - (dias - 1));
  return { desde: fechaLocal(desde), hasta: fechaLocal(hoy) };
}

/**
 * Horas y minutos de un tiempo en segundos: '1 h 30 min', '1 h', '45 min'. Los
 * minutos se redondean. Igual en las dos lenguas. Pura.
 */
export function formatoHoras(segundos) {
  const totalMin = Math.round(segundosDe(segundos) / 60);
  const h = Math.floor(totalMin / 60);
  const m = totalMin % 60;
  if (h && m) return `${h} h ${m} min`;
  if (h) return `${h} h`;
  return `${m} min`;
}
