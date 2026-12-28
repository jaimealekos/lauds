// Lista virtual: solo existen en el DOM las filas visibles (+overscan).
// Las filas se reciclan de un pool y se posicionan con translateY — cero layout
// thrash, scroll a 60 fps con decenas de miles de elementos.

export class VList {
  /**
   * @param {HTMLElement} scroller  contenedor con overflow:auto
   * @param {object} opts
   *   rowHeight: alto fijo de fila (px)
   *   makeRow(): crea el elemento fila (estructura interna fija)
   *   renderRow(el, index): rellena la fila para el índice dado
   *   headerHeight: alto de cabecera sticky dentro del scroller (px)
   */
  constructor(scroller, { rowHeight, makeRow, renderRow, headerHeight = 0, overscan = 6 }) {
    this.scroller = scroller;
    this.rowH = rowHeight;
    this.makeRow = makeRow;
    this.renderRow = renderRow;
    this.headerH = headerHeight;
    this.overscan = overscan;
    this.count = 0;
    this.pool = [];       // {el, idx}
    this.start = 0;
    // Posicionador de filas; durante un drag el dueño puede sustituirlo para
    // aplicar desplazamientos (shift) animados sin tocar esta clase.
    this.positionRow = (el, idx) => { el.style.transform = `translateY(${idx * this.rowH}px)`; };

    this.body = document.createElement('div');
    this.body.className = 'vt-body';
    scroller.appendChild(this.body);

    this._scheduled = false;
    this._onScroll = () => this.schedule();
    scroller.addEventListener('scroll', this._onScroll, { passive: true });
    this._ro = new ResizeObserver(() => this.schedule());
    this._ro.observe(scroller);
  }

  destroy() {
    this.scroller.removeEventListener('scroll', this._onScroll);
    this._ro.disconnect();
    this.body.remove();
  }

  setCount(n) {
    this.count = n;
    this.body.style.height = (n * this.rowH) + 'px';
    this.schedule(true);
  }

  schedule(force) {
    if (force) this._force = true;
    if (this._scheduled) return;
    this._scheduled = true;
    const run = () => {
      this._scheduled = false;
      this.update(this._force);
      this._force = false;
    };
    // rAF no corre en pestañas ocultas; ahí caemos a setTimeout.
    if (document.hidden) setTimeout(run, 16);
    else requestAnimationFrame(run);
  }

  visibleRange() {
    const top = this.scroller.scrollTop - this.headerH;
    const vh = this.scroller.clientHeight;
    let start = Math.floor(top / this.rowH) - this.overscan;
    let end = Math.ceil((top + vh) / this.rowH) + this.overscan;
    if (start < 0) start = 0;
    if (end > this.count) end = this.count;
    return [start, end];
  }

  update(force) {
    const [start, end] = this.visibleRange();
    const need = Math.max(0, end - start);

    while (this.pool.length < need) {
      const el = this.makeRow();
      el._idx = -1;
      this.body.appendChild(el);
      this.pool.push(el);
    }
    for (let i = 0; i < this.pool.length; i++) {
      const el = this.pool[i];
      if (i < need) {
        const idx = start + i;
        if (el._idx !== idx || force) {
          el._idx = idx;
          this.positionRow(el, idx);
          el.hidden = false;
          this.renderRow(el, idx);
        }
      } else if (!el.hidden) {
        el.hidden = true;
        el._idx = -1;
      }
    }
    this.start = start;
  }

  // Repinta las filas visibles sin mover el scroll (p.ej. cambió la selección).
  refresh() {
    for (const el of this.pool) {
      if (!el.hidden && el._idx >= 0 && el._idx < this.count) this.renderRow(el, el._idx);
    }
  }

  rowAt(y) {
    // y en coordenadas de viewport -> índice de fila (limitado a [0, count])
    const rect = this.scroller.getBoundingClientRect();
    const offsetY = y - rect.top + this.scroller.scrollTop - this.headerH;
    return Math.max(0, Math.min(this.count, Math.floor(offsetY / this.rowH)));
  }

  insertionIndexAt(y) {
    const rect = this.scroller.getBoundingClientRect();
    const offsetY = y - rect.top + this.scroller.scrollTop - this.headerH;
    return Math.max(0, Math.min(this.count, Math.round(offsetY / this.rowH)));
  }

  scrollToIndex(i) {
    const target = i * this.rowH + this.headerH;
    const top = this.scroller.scrollTop, vh = this.scroller.clientHeight;
    if (target < top + this.headerH) this.scroller.scrollTop = target - this.headerH;
    else if (target + this.rowH > top + vh) this.scroller.scrollTop = target + this.rowH - vh;
  }

  // Autoscroll durante drag: velocidad proporcional a la cercanía al borde.
  autoScroll(pointerY, edge = 56, maxSpeed = 18) {
    const rect = this.scroller.getBoundingClientRect();
    let dy = 0;
    if (pointerY < rect.top + edge) dy = -maxSpeed * (1 - (pointerY - rect.top) / edge);
    else if (pointerY > rect.bottom - edge) dy = maxSpeed * (1 - (rect.bottom - pointerY) / edge);
    if (dy) this.scroller.scrollTop += dy;
    return dy !== 0;
  }
}
