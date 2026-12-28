// Toasts (docs/UI.md §10): avisos apilados abajo a la derecha.

const LEVELS = {
  info: { icon: "i-info", ms: 4000 },
  success: { icon: "i-check", ms: 4000 },
  warning: { icon: "i-shield", ms: 8000 },
  error: { icon: "i-alert", ms: 0 },
};
const MAX_VISIBLE = 3;

export function toast({ level = "info", title = "", message = "", action = null } = {}) {
  const container = document.getElementById("toasts");
  if (!container) {
    return;
  }
  const config = LEVELS[level] || LEVELS.info;
  while (container.children.length >= MAX_VISIBLE) {
    container.firstElementChild.remove();
  }

  const node = document.createElement("div");
  node.className = `toast toast-${level}`;
  if (level === "error") {
    node.setAttribute("role", "alert");
  }
  node.innerHTML =
    `<svg class="i" aria-hidden="true"><use href="#${config.icon}"/></svg>` +
    `<div class="toast-body">` +
    (title ? `<p class="toast-title"></p>` : "") +
    (message ? `<p class="toast-msg"></p>` : "") +
    `</div>`;

  if (title) {
    node.querySelector(".toast-title").textContent = title;
  }
  if (message) {
    node.querySelector(".toast-msg").textContent = message;
  }

  if (action && action.label) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "linklike toast-action";
    button.textContent = action.label;
    button.addEventListener("click", () => {
      action.onClick?.();
      dismiss();
    });
    node.appendChild(button);
  }

  const close = document.createElement("button");
  close.type = "button";
  close.className = "icon-btn toast-close";
  close.setAttribute("aria-label", "Cerrar");
  close.title = "Cerrar";
  close.innerHTML = `<svg class="i i-sm" aria-hidden="true"><use href="#i-x"/></svg>`;
  close.addEventListener("click", dismiss);
  node.appendChild(close);

  let timer = null;
  function dismiss() {
    if (timer) {
      clearTimeout(timer);
    }
    node.remove();
  }
  function start() {
    if (config.ms > 0) {
      timer = setTimeout(dismiss, config.ms);
    }
  }
  function stop() {
    if (timer) {
      clearTimeout(timer);
      timer = null;
    }
  }
  node.addEventListener("pointerenter", stop);
  node.addEventListener("pointerleave", start);
  node.addEventListener("focusin", stop);
  node.addEventListener("focusout", start);

  container.appendChild(node);
  start();
}
