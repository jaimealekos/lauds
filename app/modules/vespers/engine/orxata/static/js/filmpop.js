// Controlador de la ficha de película (docs/UI.md §14.7).
// Coloca la ficha flotante (ratón) o la hoja inferior (táctil), pide la ficha a
// `/api/film/{imdb}` con una sola petición por código (caché de promesas) y
// engancha los disparadores por delegación en `root`. `placeFilmCard` es pura y
// se puede probar sin DOM.

import * as api from "./api.js";
import { icon } from "./format.js";
import { filmCardHtml } from "./filmcard.js";

export const OPEN_DELAY_MS = 800;
export const CLOSE_DELAY_MS = 250;
export const SWITCH_DELAY_MS = 200;
export const WARM_MS = 500;
export const FETCH_TIMEOUT_MS = 10000;

// Modo ratón: ratón de verdad y ventana ancha (docs/UI.md §14.7.3).
const MOUSE_QUERY = "(hover: hover) and (pointer: fine) and (min-width: 640px)";
const MARGIN = 16;
const SIDE_GAP = 12;
const VERTICAL_GAP = 8;
const MIN_BELOW = 320;

// Coloca la ficha flotante (docs/UI.md §14.7.4). Pura: solo cuentas.
export function placeFilmCard(anchor, size, viewport) {
  const w = Math.min(size.w, viewport.w - 2 * MARGIN);
  const h = Math.min(size.h, viewport.h - 2 * MARGIN);
  const clamp = (value, min, max) => Math.min(Math.max(value, min), max);
  const top = clamp(anchor.top - 24, MARGIN, viewport.h - MARGIN - h);
  const maxLeft = viewport.w - MARGIN - w;

  if (anchor.right + SIDE_GAP + w <= viewport.w - MARGIN) {
    return { left: anchor.right + SIDE_GAP, top, side: "right", maxHeight: null };
  }
  if (anchor.left - SIDE_GAP - w >= MARGIN) {
    return { left: anchor.left - SIDE_GAP - w, top, side: "left", maxHeight: null };
  }

  const left = clamp(anchor.left, MARGIN, maxLeft);
  const belowTop = anchor.bottom + VERTICAL_GAP;
  const belowMax = viewport.h - MARGIN - belowTop;
  const aboveTop = Math.max(MARGIN, anchor.top - VERTICAL_GAP - h);
  const aboveMax = anchor.top - VERTICAL_GAP - MARGIN;
  if (belowMax < MIN_BELOW && aboveMax > belowMax) {
    return { left, top: aboveTop, side: "above", maxHeight: aboveMax };
  }
  return { left, top: belowTop, side: "below", maxHeight: belowMax };
}

function ensureHint() {
  if (document.getElementById("film-hint")) return;
  const hint = document.createElement("span");
  hint.id = "film-hint";
  hint.className = "sr-only";
  hint.textContent = "Tiene ficha de película: se abre al detenerse en el título. Tab entra en ella y Escape la cierra.";
  document.body.appendChild(hint);
}

// Devuelve la función que lo desengancha todo; la llama rss.js en `unmount`.
export function initFilmPop(root, getFallback = () => null) {
  if (!root || typeof document === "undefined") return () => {};
  ensureHint();

  const media = window.matchMedia(MOUSE_QUERY);
  let mode = media.matches ? "mouse" : "touch";
  const cache = new Map();
  const timers = { open: null, close: null, warm: null };
  let openImdb = null;
  let openTrigger = null;
  let openButton = null;
  let openBy = "mouse";
  let blocked = null;
  let warm = false;
  let token = 0;
  let card = null;
  let sheet = null;

  /* ------------------------- Datos: petición y caché ------------------------- */

  async function fetchFilm(imdb) {
    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, FETCH_TIMEOUT_MS);
    try {
      const data = await api.request("GET", `/api/film/${encodeURIComponent(imdb)}`, undefined, {
        signal: controller.signal,
      });
      return { state: "ready", film: data && data.film ? data.film : null };
    } catch (error) {
      if (timedOut) return { state: "unavailable", film: null };
      const status = error && error.status;
      if (status === 404) return { state: "notfound", film: null };
      if (status === 400 || status === 503) return { state: "disabled", film: null };
      return { state: "unavailable", film: null };
    } finally {
      clearTimeout(timer);
    }
  }

  function ensureFilm(imdb) {
    if (!cache.has(imdb)) {
      const promise = fetchFilm(imdb).then((result) => {
        // Los 404 y los 400/503 se recuerdan; un 502 o un fallo de red, no.
        if (result.state === "unavailable") cache.delete(imdb);
        return result;
      });
      cache.set(imdb, promise);
    }
    return cache.get(imdb);
  }

  function fallbackOf(imdb) {
    try {
      return getFallback(imdb) || null;
    } catch (error) {
      console.error("El respaldo de la fila falló al abrir la ficha:", imdb, error);
      return null;
    }
  }

  /* ------------------------------ Ficha flotante ------------------------------ */

  function ensureCard() {
    if (card) return card;
    card = document.createElement("div");
    card.id = "film-card";
    card.className = "film-card";
    card.setAttribute("role", "dialog");
    card.setAttribute("aria-modal", "false");
    card.setAttribute("aria-labelledby", "film-card-title");
    card.hidden = true;
    card.addEventListener("pointerenter", cancelClose);
    card.addEventListener("pointerleave", () => scheduleClose({ keepWarm: true }));
    card.addEventListener("click", onCardClick);
    card.addEventListener("load", onImageLoad, true);
    card.addEventListener("error", onImageError, true);
    document.body.appendChild(card);
    return card;
  }

  function setOpenClass(trigger, on) {
    trigger?.classList.toggle("is-open", on);
  }

  function openCard(trigger, by) {
    const imdb = trigger?.dataset?.imdb;
    if (!imdb) return;
    const hot = warm;
    const previous = openTrigger;
    closeSheet();
    clearTimeout(timers.close);
    openImdb = imdb;
    openTrigger = trigger;
    openBy = by;
    blocked = null;
    clearTimeout(timers.warm);
    warm = true;

    if (previous && previous !== trigger) setOpenClass(previous, false);

    const el = ensureCard();
    el.hidden = false;
    setOpenClass(trigger, true);
    el.classList.remove("film-enter");
    // En modo caliente el contenido se sustituye sin animación de entrada.
    if (!hot) {
      void el.offsetWidth;
      el.classList.add("film-enter");
    }

    const fallback = fallbackOf(imdb);
    const my = ++token;
    renderInto(el, null, fallback, "loading");
    positionCard(el, trigger);
    el.setAttribute("aria-busy", "true");

    ensureFilm(imdb).then((result) => {
      if (my !== token || openImdb !== imdb) return;
      renderInto(el, result.film, fallback, result.state);
      el.removeAttribute("aria-busy");
      positionCard(el, trigger);
    });
  }

  function closeCard({ keepWarm = false } = {}) {
    ++token;
    clearTimeout(timers.open);
    timers.open = null;
    clearTimeout(timers.close);
    setOpenClass(openTrigger, false);
    if (card) {
      card.hidden = true;
      card.innerHTML = "";
      card.classList.remove("film-enter");
      card.removeAttribute("aria-busy");
    }
    openImdb = null;
    openTrigger = null;
    openBy = "mouse";
    if (keepWarm) {
      clearTimeout(timers.warm);
      timers.warm = setTimeout(() => {
        warm = false;
      }, WARM_MS);
    } else {
      clearTimeout(timers.warm);
      warm = false;
    }
  }

  function positionCard(el, trigger) {
    const anchor = trigger.getBoundingClientRect();
    el.style.visibility = "hidden";
    // El tope de alto de la colocación anterior falsearía la medida.
    el.style.removeProperty("max-height");
    const rect = el.getBoundingClientRect();
    const out = placeFilmCard(anchor, { w: rect.width, h: rect.height }, {
      w: window.innerWidth,
      h: window.innerHeight,
    });
    el.style.left = `${Math.round(out.left)}px`;
    el.style.top = `${Math.round(out.top)}px`;
    if (out.maxHeight == null) el.style.removeProperty("max-height");
    else el.style.maxHeight = `${Math.round(out.maxHeight)}px`;
    el.dataset.side = out.side;
    el.style.visibility = "";
  }

  function openForTrigger(trigger, by) {
    if (!trigger) return;
    ensureFilm(trigger.dataset.imdb);
    clearTimeout(timers.open);
    const delay = warm ? SWITCH_DELAY_MS : OPEN_DELAY_MS;
    timers.open = setTimeout(() => openCard(trigger, by), delay);
  }

  /* --------------------------------- Modo táctil --------------------------------- */

  function ensureSheet() {
    const dialog = document.createElement("dialog");
    dialog.id = "film-sheet";
    dialog.className = "film-sheet";
    dialog.setAttribute("aria-labelledby", "film-sheet-title");
    dialog.innerHTML =
      `<div class="film-bar"><h2 id="film-sheet-title" class="film-sheet-title"></h2>` +
      `<button type="button" class="icon-btn" data-film-close aria-label="Cerrar" title="Cerrar">${icon("i-x")}</button></div>` +
      `<div class="film-sheet-body"></div>`;
    dialog.addEventListener("click", onSheetClick);
    dialog.addEventListener("cancel", (event) => {
      event.preventDefault();
      closeSheet({ restoreFocus: true });
    });
    dialog.addEventListener("close", () => {
      document.body.classList.remove("film-sheet-open");
      if (sheet === dialog) sheet = null;
      dialog.remove();
    });
    dialog.addEventListener("load", onImageLoad, true);
    dialog.addEventListener("error", onImageError, true);
    dialog.addEventListener("scroll", onSheetScroll, true);
    document.body.appendChild(dialog);
    sheet = dialog;
    return dialog;
  }

  function renderSheetContent(body, film, fallback, state) {
    renderInto(body, film, fallback, state);
    const title = sheet?.querySelector(".film-sheet-title");
    const heading = body.querySelector(".film-title");
    if (title) title.textContent = (heading && heading.textContent) || "Ficha de película";
  }

  function openSheet(button) {
    const imdb = button?.dataset?.imdb;
    if (!imdb) return;
    closeCard();
    openImdb = imdb;
    openButton = button;
    button.setAttribute("aria-expanded", "true");
    const fallback = fallbackOf(imdb);
    const dialog = ensureSheet();
    const body = dialog.querySelector(".film-sheet-body");
    const my = ++token;
    renderSheetContent(body, null, fallback, "loading");
    dialog.showModal();
    document.body.classList.add("film-sheet-open");
    dialog.querySelector("[data-film-close]")?.focus();
    ensureFilm(imdb).then((result) => {
      if (my !== token || openImdb !== imdb) return;
      renderSheetContent(body, result.film, fallback, result.state);
    });
  }

  function closeSheet({ restoreFocus = false } = {}) {
    const button = openButton;
    if (openButton) openButton.setAttribute("aria-expanded", "false");
    openButton = null;
    if (sheet && sheet.open) sheet.close();
    else if (sheet) {
      sheet.remove();
      sheet = null;
      document.body.classList.remove("film-sheet-open");
    }
    openImdb = null;
    // Al cerrar a mano, el foco vuelve al botón «Ficha» que la abrió (14.7.5).
    if (restoreFocus && button && button.isConnected) button.focus();
  }

  /* ------------------------------ Pintar y afinar ------------------------------ */

  function renderInto(box, film, fallback, state) {
    box.innerHTML = filmCardHtml(film, fallback, state);
    if (state === "ready") preloadPoster(box);
    enhance(box);
  }

  // Póster progresivo: el respaldo ya se ve; el de la ficha se cambia solo
  // cuando ha cargado (docs/UI.md §14.7.4).
  function preloadPoster(box) {
    const img = box.querySelector(".film-poster .film-img[data-next]");
    if (!img) return;
    const next = img.dataset.next;
    delete img.dataset.next;
    const loader = new Image();
    loader.decoding = "async";
    loader.src = next;
    loader
      .decode()
      .then(() => {
        if (!box.contains(img)) return;
        img.src = next;
        img.classList.add("is-loaded");
        const tint = box.querySelector(".film-tint");
        if (tint) tint.src = next;
      })
      .catch((error) => {
        console.error("No se pudo precargar el póster de la ficha:", next, error);
      });
  }

  function enhance(box) {
    const plot = box.querySelector(".film-plot");
    const more = box.querySelector(".film-more");
    if (plot && more) {
      more.hidden = plot.scrollHeight <= plot.clientHeight;
    }
  }

  function onCardClick(event) {
    if (event.target.closest(".film-more")) {
      toggleMore(event.target.closest(".film-more"));
      return;
    }
    if (event.target.closest(".film-retry")) {
      retry(event.target.closest(".film-retry").closest(".film-card, .film-sheet"));
    }
  }

  function onSheetClick(event) {
    if (event.target === sheet) closeSheet({ restoreFocus: true });
    else if (event.target.closest("[data-film-close]")) closeSheet({ restoreFocus: true });
    else onCardClick(event);
  }

  function toggleMore(button) {
    const box = button.closest(".film-card, .film-sheet");
    const plot = box?.querySelector(".film-plot");
    if (!plot) return;
    const open = button.getAttribute("aria-expanded") !== "true";
    plot.classList.toggle("is-open", open);
    button.setAttribute("aria-expanded", String(open));
    button.textContent = open ? "Ver menos" : "Ver más";
  }

  function retry(container) {
    const imdb = openImdb;
    if (!imdb) return;
    cache.delete(imdb);
    const fallback = fallbackOf(imdb);
    const my = ++token;
    if (container && container.id === "film-sheet") {
      const body = container.querySelector(".film-sheet-body");
      renderSheetContent(body, null, fallback, "loading");
      ensureFilm(imdb).then((result) => {
        if (my !== token) return;
        renderSheetContent(body, result.film, fallback, result.state);
      });
      return;
    }
    if (card && !card.hidden && openTrigger) {
      renderInto(card, null, fallback, "loading");
      card.setAttribute("aria-busy", "true");
      positionCard(card, openTrigger);
      ensureFilm(imdb).then((result) => {
        if (my !== token) return;
        renderInto(card, result.film, fallback, result.state);
        card.removeAttribute("aria-busy");
        positionCard(card, openTrigger);
      });
    }
  }

  function onImageLoad(event) {
    const img = event.target;
    if (img instanceof HTMLImageElement && img.classList.contains("film-img")) {
      img.classList.add("is-loaded");
    }
  }

  function onImageError(event) {
    const img = event.target;
    if (!(img instanceof HTMLImageElement)) return;
    if (img.classList.contains("film-tint")) {
      img.remove();
      return;
    }
    if (img.classList.contains("film-cast-photo")) {
      const span = document.createElement("span");
      span.className = "film-cast-initials";
      span.setAttribute("aria-hidden", "true");
      span.textContent = img.dataset.initials || "?";
      img.replaceWith(span);
      return;
    }
    if (!img.classList.contains("film-img")) return;
    // Póster: si fallaba el del respaldo, se intenta el de la ficha; si no,
    // queda el bloque con i-film (docs/UI.md §14.7.6).
    if (img.dataset.next) {
      img.src = img.dataset.next;
      delete img.dataset.next;
      return;
    }
    const span = document.createElement("span");
    span.className = "film-poster-empty";
    span.setAttribute("aria-hidden", "true");
    span.innerHTML = icon("i-film", "i-lg");
    img.replaceWith(span);
  }

  function onSheetScroll(event) {
    if (!(event.target instanceof Element) || !event.target.classList.contains("film-scroll")) return;
    const bar = sheet?.querySelector(".film-bar");
    if (bar) bar.classList.toggle("scrolled", event.target.scrollTop > 0);
  }

  /* -------------------------------- Interacción -------------------------------- */

  function cancelClose() {
    clearTimeout(timers.close);
  }

  function scheduleClose(options = {}) {
    clearTimeout(timers.close);
    timers.close = setTimeout(() => {
      if (openBy === "focus" && focusInside()) return;
      closeCard(options);
    }, CLOSE_DELAY_MS);
  }

  function focusInside() {
    const active = document.activeElement;
    const rowOpen = openTrigger?.closest("button.row-open");
    return Boolean((card && card.contains(active)) || (rowOpen && (active === rowOpen || rowOpen.contains(active))));
  }

  function onPointerOver(event) {
    if (mode !== "mouse") return;
    const trigger = event.target.closest?.(".film-trigger");
    if (!trigger || !root.contains(trigger)) return;
    if (event.relatedTarget && trigger.contains(event.relatedTarget)) return;
    if (blocked === trigger) return;
    if (openTrigger === trigger) {
      cancelClose();
      return;
    }
    openForTrigger(trigger, "mouse");
  }

  function onPointerOut(event) {
    if (mode !== "mouse") return;
    const trigger = event.target.closest?.(".film-trigger");
    if (!trigger) return;
    if (event.relatedTarget && trigger.contains(event.relatedTarget)) return;
    // Salir antes de que se cumpla el retardo cancela la apertura pendiente.
    clearTimeout(timers.open);
    timers.open = null;
    if (blocked === trigger) {
      blocked = null;
      return;
    }
    scheduleClose({ keepWarm: true });
  }

  // El foco que abandona el row-open antes del retardo cancela la apertura.
  function onFocusOut(event) {
    if (mode !== "mouse") return;
    const from = event.target;
    if (!from || typeof from.closest !== "function") return;
    const rowOpen = from.closest("button.row-open");
    if (!rowOpen || !root.contains(rowOpen)) return;
    const next = event.relatedTarget;
    if (next && (rowOpen.contains(next) || (card && card.contains(next)))) return;
    clearTimeout(timers.open);
    timers.open = null;
  }

  function onFocusIn(event) {
    if (mode !== "mouse") return;
    const target = event.target;
    if (card && !card.hidden) {
      const inCard = card.contains(target);
      const rowOpen = openTrigger?.closest("button.row-open");
      const inTrigger = rowOpen && (target === rowOpen || rowOpen.contains(target));
      if (!inCard && !inTrigger) {
        if (target.closest("dialog:not(#film-sheet)")) {
          closeCard();
          return;
        }
        scheduleClose();
        return;
      }
    }
    const rowOpen = target.closest?.("button.row-open");
    if (!rowOpen || !root.contains(rowOpen)) return;
    const trigger = rowOpen.querySelector(".film-trigger");
    if (!trigger) return;
    if (openTrigger === trigger) {
      cancelClose();
      return;
    }
    if (typeof target.matches === "function" && !target.matches(":focus-visible")) return;
    openForTrigger(trigger, "focus");
  }

  function nextFocusable(from) {
    const all = [...document.querySelectorAll('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])')];
    const index = all.indexOf(from);
    return index >= 0 ? all[index + 1] || null : null;
  }

  function onKeydown(event) {
    const active = document.activeElement;
    const ro = openTrigger?.closest("button.row-open");
    if (event.key === "Escape") {
      if (sheet && sheet.open) {
        event.preventDefault();
        event.stopPropagation();
        closeSheet({ restoreFocus: true });
        return;
      }
      if (card && !card.hidden) {
        const inCard = card.contains(active);
        const inTrigger = ro && (active === ro || ro.contains(active));
        closeCard();
        if (inCard || inTrigger) {
          event.preventDefault();
          event.stopPropagation();
          ro?.focus();
        }
      }
      return;
    }
    if (event.key !== "Tab" || !card || card.hidden || openBy !== "focus" || !ro) return;
    const focusables = card.querySelectorAll('a[href], button:not([disabled])');
    if (!focusables.length) return;
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    if (!event.shiftKey && active === ro) {
      event.preventDefault();
      first.focus();
    } else if (event.shiftKey && active === first) {
      event.preventDefault();
      ro.focus();
    } else if (!event.shiftKey && active === last) {
      event.preventDefault();
      const after = nextFocusable(ro);
      closeCard();
      (after || ro).focus();
    }
  }

  function onDocumentPointerDown(event) {
    if (mode !== "mouse") return;
    const target = event.target;
    if (card && !card.hidden && card.contains(target)) return;
    const trigger = target.closest?.(".film-trigger");
    if (trigger) {
      // El clic que despliega el detalle: cierra la ficha y no la reabre hasta
      // que el puntero salga y vuelva a entrar (aunque la apertura esté pendiente).
      blocked = trigger;
      closeCard();
      return;
    }
    if ((card && !card.hidden) || timers.open) closeCard();
  }

  // `scroll` y `resize` cierran la ficha flotante; la hoja táctil no se toca.
  function onScroll(event) {
    if (!card || card.hidden) return;
    if (card.contains(event.target)) return;
    closeCard();
  }

  function onResize() {
    if (card && !card.hidden) closeCard();
  }

  function onWindowBlur() {
    if (card && !card.hidden) closeCard();
  }

  function onModeChange() {
    mode = media.matches ? "mouse" : "touch";
    closeCard();
    closeSheet();
  }

  function onButtonClick(event) {
    const button = event.target.closest(".film-btn");
    if (!button) return;
    if (mode === "mouse") return;
    event.preventDefault();
    event.stopPropagation();
    if (openButton === button && sheet && sheet.open) closeSheet({ restoreFocus: true });
    else openSheet(button);
  }

  /* --------------------------------- Enganche --------------------------------- */

  // Si la fila desaparece (cambio de pestaña, filtro, refresco), la ficha se cierra.
  const observer = new MutationObserver(() => {
    if (openTrigger && !openTrigger.isConnected) closeCard();
    if (openButton && !openButton.isConnected) closeSheet();
  });
  observer.observe(root, { childList: true, subtree: true });

  root.addEventListener("pointerover", onPointerOver);
  root.addEventListener("pointerout", onPointerOut);
  root.addEventListener("focusout", onFocusOut);
  root.addEventListener("click", onButtonClick);
  document.addEventListener("pointerdown", onDocumentPointerDown, true);
  document.addEventListener("focusin", onFocusIn, true);
  document.addEventListener("keydown", onKeydown, true);
  document.addEventListener("scroll", onScroll, true);
  window.addEventListener("resize", onResize);
  window.addEventListener("blur", onWindowBlur);
  media.addEventListener("change", onModeChange);

  return function teardown() {
    ++token;
    observer.disconnect();
    clearTimeout(timers.open);
    clearTimeout(timers.close);
    clearTimeout(timers.warm);
    root.removeEventListener("pointerover", onPointerOver);
    root.removeEventListener("pointerout", onPointerOut);
    root.removeEventListener("focusout", onFocusOut);
    root.removeEventListener("click", onButtonClick);
    document.removeEventListener("pointerdown", onDocumentPointerDown, true);
    document.removeEventListener("focusin", onFocusIn, true);
    document.removeEventListener("keydown", onKeydown, true);
    document.removeEventListener("scroll", onScroll, true);
    window.removeEventListener("resize", onResize);
    window.removeEventListener("blur", onWindowBlur);
    media.removeEventListener("change", onModeChange);
    setOpenClass(openTrigger, false);
    if (card) {
      card.remove();
      card = null;
    }
    if (openButton) openButton.setAttribute("aria-expanded", "false");
    if (sheet) {
      if (sheet.open) sheet.close();
      sheet.remove();
      sheet = null;
    }
    document.body.classList.remove("film-sheet-open");
  };
}
