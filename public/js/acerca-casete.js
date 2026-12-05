/* Movimiento de la casete de «Acerca de» (docs/modulos/acerca-grafico.md, §7).
 * Saca las piezas con data-caja a capas propias, mueve la pletina (carretes,
 * rodillos, cabrestantes, cinta, rollos, aguja, fieltro) y añade el cristal
 * (barrido de luz y polvo). En cada fotograma solo cambian transform y opacity;
 * los rollos y la cinta se rehacen 4 veces por segundo, y solo en su capa. */
const SVG_NS = 'http://www.w3.org/2000/svg';
const MOV = {
  velocidad: 117.5,         // cinta, unidades del viewBox por segundo
  duracionCara: 120,        // s de una cara entera (vacío → lleno)
  radioRodillo: 9,          // = RODILLOS[].r del generador
  vueltaCabrestante: 1.2,   // s por vuelta del eje del cabrestante
  temblor: 0.35,            // comba del temblor de la cinta, unidades
  periodoTemblor: 180,      // ms
  tick: 250,                // ms entre recálculos de rollos y cinta
  inicio: 980,              // ms tras abrir: la casete ha terminado de entrar
  arranque: 600, frenada: 450, quietoFin: 700, giroFlecha: 350, trasFlecha: 250,
  pausaEntra: 180, pausaSale: 350,
};
// = generador (herramientas/casete-acerca.js): rollos, rodillos y caminoCinta
const IZQ = { cx: 232, cy: 299, r: 63.6 }, DER = { cx: 448, cy: 299, r: 44.4 };
const RODILLOS = [{ cx: 138, cy: 362, r: 9 }, { cx: 542, cy: 362, r: 9 }];
const CINTA_ENTRE = [[295.1, 291.2, 408.9, 278], [295.1, 292.7, 408.9, 279.5]];
const CINTA_ENTRE_FINO = [295.1, 291.95, 408.9, 278.75];
const COMBA = 3.8;

const n1 = (v) => Math.round(v * 10) / 10;
const P = (x, y) => `${n1(x)} ${n1(y)}`;
const ux = (v) => `${(v / 6.8).toFixed(4)}%`;   // unidades del viewBox → % del ancho
const uy = (v) => `${(v / 5.2).toFixed(4)}%`;   // y del alto
function tangenteExterior(c1, r1, c2, r2, signo) {
  const dx = c2.cx - c1.cx, dy = c2.cy - c1.cy, d = Math.hypot(dx, dy);
  const a = Math.atan2(dy, dx) + signo * Math.acos((r1 - r2) / d);
  return [[c1.cx + r1 * Math.cos(a), c1.cy + r1 * Math.sin(a)], [c2.cx + r2 * Math.cos(a), c2.cy + r2 * Math.sin(a)]];
}
function caminoCinta(rIzq, rDer, temblor = 0) {
  const kI = rIzq / IZQ.r, kD = rDer / DER.r;
  const entre = ([ax0, ay0, bx0, by0]) => {
    const ax = IZQ.cx + (ax0 - IZQ.cx) * kI, ay = IZQ.cy + (ay0 - IZQ.cy) * kI;
    const bx = DER.cx + (bx0 - DER.cx) * kD, by = DER.cy + (by0 - DER.cy) * kD;
    return `M${P(ax, ay)}Q${P((ax + bx) / 2, (ay + by) / 2 + COMBA + temblor)} ${P(bx, by)}`;
  };
  const libre = ([ax, ay], [bx, by]) => {
    if (!temblor) return `M${P(ax, ay)}L${P(bx, by)}`;
    const k = 0.8 * temblor / Math.hypot(bx - ax, by - ay);
    return `M${P(ax, ay)}Q${P((ax + bx) / 2 - (by - ay) * k, (ay + by) / 2 + (bx - ax) * k)} ${P(bx, by)}`;
  };
  let d = CINTA_ENTRE.map(entre).join(''), fino = entre(CINTA_ENTRE_FINO);
  const [l, rr] = RODILLOS;
  for (const [e, grueso] of [[0, true], [1.2, false]]) {
    const [a1, b1] = tangenteExterior(IZQ, rIzq + e, l, l.r + e, 1);
    const [a2, b2] = tangenteExterior(DER, rDer + e, rr, rr.r + e, -1);
    const tramo = `${libre(a1, b1)}A${n1(l.r + e)} ${n1(l.r + e)} 0 0 0 ${P(l.cx - l.r - e, l.cy)}V381`
      + `${libre(a2, b2)}A${n1(rr.r + e)} ${n1(rr.r + e)} 0 0 1 ${P(rr.cx + rr.r + e, rr.cy)}V381`;
    if (grueso) d += tramo; else fino += tramo;
  }
  return { d, fino };
}

/* Saca una pieza a su capa: un svg del tamaño del dibujo (mismo viewBox, misma
 * caja): así cae en los mismos píxeles que el dibujo; con una caja más pequeña el
 * navegador la redondea al píxel y la pieza se corre hasta medio píxel. Copia los
 * atributos que se heredan (sin fill="none" los círculos saldrían rellenos). Gira
 * y escala sobre el centro de su data-caja. */
function sacarCapa(dibujo, pieza, contenedor) {
  const [x, y, w, h] = pieza.dataset.caja.split(' ').map(Number);
  const svg = document.createElementNS(SVG_NS, 'svg');
  svg.setAttribute('viewBox', '0 0 680 520');
  svg.setAttribute('class', `acerca-capa acerca-capa-${pieza.id}`);
  for (const a of ['fill', 'stroke-linecap', 'stroke-linejoin', 'style']) svg.setAttribute(a, dibujo.getAttribute(a));
  svg.style.transformOrigin = `${ux(x + w / 2)} ${uy(y + h / 2)}`;
  svg.append(pieza);
  contenedor.append(svg);
  if (pieza.dataset.desborde) {
    // la pieza se desliza: su recorte pasa a un marco quieto
    pieza.removeAttribute('clip-path');
    const marco = document.createElement('div');
    marco.className = 'acerca-capa-recorte';
    marco.style.clipPath = `inset(${uy(y)} ${ux(680 - x - w)} ${uy(520 - y - h)} ${ux(x)})`;
    svg.before(marco);
    marco.append(svg);
  }
  return svg;
}

const espera = (ms) => new Promise((ok) => setTimeout(ok, ms));
const suave = (t) => t * t * (3 - 2 * t);   // arranque del motor
const frena = (t) => 1 - (1 - t) ** 2;      // frenada: la inercia de los carretes

/* Decide si la casete lleva movimiento: no lo lleva si el usuario pide
 * movimiento reducido. Pura, para poder comprobarla sin navegador. */
export function animaConMovimiento(reducido) {
  return !reducido;
}

/* Pone en marcha la casete ya insertada en contenedor. Devuelve detener().
 * Con movimiento reducido no hace nada: el dibujo quieto es el estado final. */
export function animarCasete(contenedor) {
  const reducir = matchMedia('(prefers-reduced-motion: reduce)');
  if (!animaConMovimiento(reducir.matches)) return () => {};
  const dibujo = contenedor.querySelector('svg.acs-dibujo');
  if (!dibujo) return () => {};
  const capas = {};
  for (const pieza of [...dibujo.querySelectorAll('[data-caja]')]) capas[pieza.id] = sacarCapa(dibujo, pieza, contenedor);
  contenedor.insertAdjacentHTML('beforeend', '<div class="acerca-cristal"><i class="acerca-barrido"></i>'
    + '<i class="acerca-mota"></i>'.repeat(6) + '</div>');
  contenedor.classList.add('acerca-vivo');

  // rollos: el cuerpo se recorta al radio de ahora y el resto asoma
  const rollo = (lado) => {
    const g = capas[`rollo-${lado}`].firstChild, $ = (s) => g.querySelector(`#rollo-${lado}-${s}`);
    $('cuerpo').setAttribute('clip-path', `url(#acs-rollo-${lado}-cuerpo)`);
    return { cx: +g.dataset.cx, cy: +g.dataset.cy, r0: +g.dataset.r, vacio: +g.dataset.rVacio, lleno: +g.dataset.rLleno,
      limite: $('limite'), resto: $('limite-resto'), borde: $('borde'), detalle: $('detalle') };
  };
  const izq = rollo('izq'), der = rollo('der');
  const { vacio, lleno } = izq, area = lleno ** 2 - vacio ** 2;
  const radios = (p) => [Math.sqrt(lleno ** 2 - p * area), Math.sqrt(vacio ** 2 + p * area)];
  const ponerRadio = (o, r) => {
    o.limite.setAttribute('r', (r + 0.3).toFixed(2));
    o.resto.setAttribute('r', (r - 0.75).toFixed(2));
    o.borde.setAttribute('r', r.toFixed(2));
    o.detalle.setAttribute('transform', `translate(${o.cx} ${o.cy}) scale(${(r / o.r0).toFixed(4)}) translate(${-o.cx} ${-o.cy})`);
  };

  // cinta: la capa quieta y dos copias combadas a un lado y a otro que parpadean por turnos
  const copias = [1, -1].map((signo) => {
    const svg = capas['cinta-tramos'].cloneNode(true);
    svg.querySelectorAll('[id]').forEach((e) => e.removeAttribute('id'));
    svg.classList.add('acerca-capa-temblor');
    capas['cinta-tramos'].after(svg);
    return { svg, signo };
  });
  const tramar = (rI, rD) => {
    const pon = (svg, t) => { const { d, fino } = caminoCinta(rI, rD, t); const [a, b] = svg.querySelectorAll('path'); a.setAttribute('d', d); b.setAttribute('d', fino); };
    pon(capas['cinta-tramos'], 0);
    for (const c of copias) pon(c.svg, c.signo * MOV.temblor);
  };

  const vuelta = { duration: 1000, iterations: Infinity };
  const girar = (svg) => svg.animate([{ rotate: '0deg' }, { rotate: '-360deg' }], vuelta);
  const grano = capas['cinta-grano'], periodoGrano = +grano.firstChild.dataset.desborde;
  const anim = {
    carreteIzq: girar(capas['carrete-izq']),
    carreteDer: girar(capas['carrete-der']),
    rodillos: [girar(capas['rodillo-izq']), girar(capas['rodillo-der'])],
    cabrestantes: [girar(capas['cabrestante-izq']), girar(capas['cabrestante-der'])],
    grano: grano.animate([{ translate: '0 0' }, { translate: `${ux(periodoGrano)} 0` }], vuelta),
    fieltro: capas.fieltro.animate([0, -0.27, 0.17, -0.11, 0.29, 0].map((v) => ({ translate: `0 ${uy(v)}` })),
      { duration: 230, iterations: Infinity }),
    temblor: copias.map((c, i) => c.svg.animate([0, 1, 2, 3, 4].map((k) => ({ opacity: k === (i ? 3 : 1) ? 0.45 : 0 })),
      { duration: MOV.periodoTemblor, iterations: Infinity })),
    indice: capas['regla-indice'].animate([{ translate: '0 0' }, { translate: `${ux(72)} 0` }], { duration: MOV.duracionCara * 1000, fill: 'both' }),
  };
  const todas = () => [anim.carreteIzq, anim.carreteDer, ...anim.rodillos, ...anim.cabrestantes, anim.grano, anim.fieltro, ...anim.temblor, anim.indice];
  for (const a of todas()) a.playbackRate = 0;
  anim.indice.currentTime = (der.r0 ** 2 - vacio ** 2) / area * MOV.duracionCara * 1000;

  let factor = 0, sentido = 1, parado = false;
  const progreso = () => Math.min(1, Math.max(0, anim.indice.currentTime / (MOV.duracionCara * 1000)));
  function aplicar() {
    const [rI, rD] = radios(progreso()), v = MOV.velocidad * factor * sentido;
    anim.carreteIzq.updatePlaybackRate(v / (2 * Math.PI * rI));
    anim.carreteDer.updatePlaybackRate(v / (2 * Math.PI * rD));
    for (const a of anim.rodillos) a.updatePlaybackRate(v / (2 * Math.PI * MOV.radioRodillo));
    for (const a of anim.cabrestantes) a.updatePlaybackRate(factor * sentido / MOV.vueltaCabrestante);
    anim.grano.updatePlaybackRate(v / periodoGrano);
    for (const a of [anim.fieltro, ...anim.temblor]) { a.updatePlaybackRate(factor); if (!factor) a.currentTime = 0; }
    anim.indice.updatePlaybackRate(factor * sentido);
  }
  function radiosAhora() {
    const [rI, rD] = radios(progreso());
    ponerRadio(izq, rI); ponerRadio(der, rD); tramar(rI, rD);
  }

  let turno = 0;   // cada rampa nueva deja sin efecto la anterior
  function rampa(hasta, ms, curva) {
    const mio = ++turno, desde = factor, t0 = performance.now();
    if (!ms) { factor = hasta; aplicar(); return Promise.resolve(); }
    return new Promise((ok) => {
      const paso = (ahora) => {
        if (mio !== turno) return ok();
        const t = Math.min(1, (ahora - t0) / ms);
        factor = desde + (hasta - desde) * curva(t);
        aplicar();
        if (t < 1) requestAnimationFrame(paso); else ok();
      };
      requestAnimationFrame(paso);
    });
  }
  const estado = { arrancado: false, encima: false, oculto: false, invirtiendo: false };
  const quieto = () => !estado.arrancado || estado.encima || estado.oculto || estado.invirtiendo;
  const decidir = (msParar, msSeguir) => (quieto() ? rampa(0, msParar, frena) : rampa(1, msSeguir, suave));

  anim.indice.onfinish = async () => {
    estado.invirtiendo = true;
    await decidir(MOV.frenada);
    if (parado) return;
    await espera(MOV.quietoFin);
    if (parado) return;
    capas['flecha-sentido'].animate([{ scale: `${sentido} 1` }, { scale: `${-sentido} 1` }],
      { duration: MOV.giroFlecha, easing: 'cubic-bezier(.45, 0, .55, 1)', fill: 'forwards' });
    await espera(MOV.giroFlecha + MOV.trasFlecha);
    if (parado) return;
    sentido = -sentido;
    estado.invirtiendo = false;
    anim.indice.play();
    decidir(0, MOV.arranque);
  };

  const escenario = contenedor.closest('.acerca-escenario') || contenedor;
  const entrar = () => { estado.encima = true; decidir(MOV.pausaEntra); };
  const salir = () => { estado.encima = false; decidir(0, MOV.pausaSale); };
  const visibilidad = () => {
    estado.oculto = document.hidden;
    contenedor.classList.toggle('acerca-dormido', document.hidden);
    decidir(0, MOV.arranque);
  };
  if (matchMedia('(hover: hover)').matches) {
    escenario.addEventListener('pointerenter', entrar);
    escenario.addEventListener('pointerleave', salir);
  }
  document.addEventListener('visibilitychange', visibilidad);
  const alReducir = () => { if (reducir.matches) detener(); };
  reducir.addEventListener('change', alReducir);
  const reloj = setInterval(() => (contenedor.isConnected ? radiosAhora() : detener()), MOV.tick);
  const inicio = setTimeout(() => { estado.arrancado = true; decidir(0, MOV.arranque); }, MOV.inicio);

  function detener() {
    if (parado) return;
    parado = true;
    clearInterval(reloj); clearTimeout(inicio); turno++;
    anim.indice.onfinish = null;
    for (const a of todas()) a.cancel();
    capas['flecha-sentido'].getAnimations().forEach((a) => a.cancel());
    ponerRadio(izq, izq.r0); ponerRadio(der, der.r0); tramar(izq.r0, der.r0);
    contenedor.classList.remove('acerca-vivo');
    escenario.removeEventListener('pointerenter', entrar);
    escenario.removeEventListener('pointerleave', salir);
    document.removeEventListener('visibilitychange', visibilidad);
    reducir.removeEventListener('change', alReducir);
  }
  return detener;
}
