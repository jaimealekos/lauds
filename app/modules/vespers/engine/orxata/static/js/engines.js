// Motores de búsqueda: sección de Ajustes (docs/UI.md §15.7).
// Añade, edita y quita los plugins nova2 desde #/ajustes/motores.

import * as api from "./api.js";
import { toast } from "./toast.js";

const FILENAME_HINT = "mi_motor.py";
const IDENTIFIER = /^[A-Za-z_][A-Za-z0-9_]*$/;

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;
const esc = (value) =>
  String(value ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

export function validateNewEngine({ filename = "", source = "" } = {}) {
  const name = String(filename).trim();
  if (!name) return "Escribe el nombre del fichero.";
  if (!name.endsWith(".py")) return "El nombre debe terminar en .py.";
  if (!IDENTIFIER.test(name.slice(0, -3))) {
    return "El nombre debe ser un identificador de Python (letras, números y _).";
  }
  if (!String(source).trim()) return "El código no puede estar vacío.";
  return null;
}

export function pluginRowHtml(plugin) {
  const name = plugin?.name || "";
  const label = plugin?.display_name || name;
  const version = plugin?.version ? `v${esc(plugin.version)} · ` : "";
  const url = plugin?.url || plugin?.source_url || "";
  return (
    `<div class="plugin-row" data-plugin="${esc(name)}">` +
    `<div class="plugin-info"><span class="plugin-name">${esc(label)}</span>` +
    `<span class="plugin-meta">${version}${esc((plugin?.categories || []).join(", "))}</span>` +
    `<span class="plugin-url mono">${esc(url)}</span>` +
    (plugin?.error ? `<span class="field-error">${esc(plugin.error)}</span>` : "") +
    `</div>` +
    `<button type="button" class="switch" role="switch" aria-checked="${plugin?.enabled ? "true" : "false"}" data-toggle="${esc(name)}" aria-label="Activar ${esc(label)}"></button>` +
    `<button type="button" class="icon-btn" data-edit="${esc(name)}" aria-label="Editar" title="Editar">${icon("i-edit")}</button>` +
    `<button type="button" class="icon-btn danger-hover" data-remove="${esc(name)}" aria-label="Quitar" title="Quitar">${icon("i-trash")}</button>` +
    `</div>`
  );
}

export function enginesHtml() {
  return (
    `<div class="field"><span class="field-label">URL del plugin</span><div class="field-row">` +
    `<input type="url" id="engine-url" placeholder="https://…/plugin.py" aria-label="URL del plugin">` +
    `<button type="button" class="btn btn-secondary" id="engine-install-url">Instalar desde URL</button></div></div>` +
    `<div class="field-row engine-actions">` +
    `<button type="button" class="btn btn-secondary" id="engine-upload">${icon("i-file", "i-sm")}<span>Subir fichero .py</span></button>` +
    `<input type="file" id="engine-file" accept=".py" hidden>` +
    `<button type="button" class="btn btn-secondary" id="engine-paste">${icon("i-plus", "i-sm")}<span>Pegar código…</span></button>` +
    `<button type="button" class="btn btn-secondary" id="engines-update">${icon("i-refresh", "i-sm")}<span>Actualizar todos</span></button>` +
    `</div>` +
    `<div id="engine-rows"></div>`
  );
}

export async function mountEngines(container) {
  const rows = container.querySelector("#engine-rows");
  if (!rows) return () => {};

  const state = { plugins: [], editing: null };
  let dialog = null;
  let active = true;

  function renderRows() {
    rows.innerHTML = state.plugins.length
      ? state.plugins.map(pluginRowHtml).join("")
      : `<div class="empty">${icon("i-search", "empty-icon")}<h2>No hay motores de búsqueda</h2><p>Añade un plugin de qBittorrent para buscar.</p></div>`;
  }

  async function reload() {
    try {
      const data = await api.request("GET", "/api/search/plugins");
      if (!active) return;
      state.plugins = data?.plugins || [];
      renderRows();
    } catch (error) {
      if (!active) return;
      toast({ level: "error", title: "No se pudieron leer los motores", message: error.message });
    }
  }

  function showError(message) {
    const errorEl = dialog?.querySelector("#engine-error");
    if (!errorEl) return;
    errorEl.textContent = message || "";
    errorEl.hidden = !message;
  }

  function editorDialog() {
    if (dialog) return dialog;
    dialog = document.createElement("dialog");
    dialog.id = "engine-editor";
    dialog.className = "dialog dialog-engine";
    dialog.setAttribute("aria-labelledby", "engine-editor-title");
    dialog.innerHTML =
      `<form id="engine-form">` +
      `<header class="dialog-head"><h2 id="engine-editor-title">Nuevo motor</h2></header>` +
      `<div class="dialog-body">` +
      `<div class="field" data-engine-filename><span class="field-label">Nombre de fichero</span>` +
      `<input type="text" id="engine-filename" class="mono" placeholder="${FILENAME_HINT}"></div>` +
      `<div class="field"><span class="field-label">URL de origen</span>` +
      `<input type="url" id="engine-source-url" placeholder="https://…/plugin.py"></div>` +
      `<div class="field"><span class="field-label">Código</span>` +
      `<textarea id="engine-source" rows="18" spellcheck="false" class="mono"></textarea>` +
      `<p class="field-error" id="engine-error" hidden></p></div>` +
      `</div>` +
      `<footer class="dialog-foot"><span class="spacer"></span>` +
      `<button type="button" class="btn btn-secondary" data-engine-cancel>Cancelar</button>` +
      `<button type="submit" class="btn btn-primary" data-engine-save>Guardar</button></footer>` +
      `</form>`;
    document.body.appendChild(dialog);
    dialog.querySelector("#engine-form").addEventListener("submit", (event) => {
      event.preventDefault();
      saveEditor();
    });
    dialog.querySelector("[data-engine-cancel]").addEventListener("click", () => dialog.close());
    dialog.querySelector("#engine-source").addEventListener("keydown", insertTab);
    return dialog;
  }

  // Tab inserta 4 espacios en vez de mover el foco.
  function insertTab(event) {
    if (event.key !== "Tab") return;
    event.preventDefault();
    const area = event.target;
    const start = area.selectionStart ?? 0;
    const end = area.selectionEnd ?? start;
    area.setRangeText("    ", start, end, "end");
  }

  async function openEditor(plugin) {
    const el = editorDialog();
    state.editing = plugin ? plugin.name : null;
    el.querySelector("#engine-editor-title").textContent = plugin
      ? `Editar ${plugin.display_name || plugin.name}`
      : "Nuevo motor";
    el.querySelector("[data-engine-filename]").hidden = Boolean(plugin);
    el.querySelector("#engine-filename").value = "";
    el.querySelector("#engine-source-url").value = plugin?.source_url || "";
    el.querySelector("#engine-source").value = "";
    const save = el.querySelector("[data-engine-save]");
    save.disabled = Boolean(plugin);
    showError("");
    el.showModal();
    if (!plugin) {
      el.querySelector("#engine-filename").focus();
      return;
    }
    try {
      const data = await api.request(
        "GET",
        `/api/search/plugins/${encodeURIComponent(plugin.name)}/source`,
      );
      if (!active || state.editing !== plugin.name) return;
      el.querySelector("#engine-source").value = data?.source || "";
      save.disabled = false;
    } catch (error) {
      if (!active) return;
      showError(error.message);
    }
  }

  async function saveEditor() {
    if (!dialog || dialog.querySelector("[data-engine-save]").disabled) return;
    const source = dialog.querySelector("#engine-source").value;
    const sourceUrl = dialog.querySelector("#engine-source-url").value.trim();
    const filename = dialog.querySelector("#engine-filename").value.trim();
    let request;
    if (state.editing === null) {
      const message = validateNewEngine({ filename, source });
      if (message) {
        showError(message);
        return;
      }
      request = api.request("POST", "/api/search/plugins", { filename, source });
    } else {
      request = api.request(
        "PUT",
        `/api/search/plugins/${encodeURIComponent(state.editing)}`,
        { source, source_url: sourceUrl },
      );
    }
    showError("");
    try {
      await request;
      if (!active) return;
      dialog.close();
      toast({ level: "success", title: "Motor guardado" });
      await reload();
    } catch (error) {
      if (!active) return;
      showError(error.message);
    }
  }

  async function updateAll() {
    try {
      const data = await api.request("POST", "/api/search/plugins/update");
      const updated = data?.updated || [];
      const errors = data?.errors || [];
      toast({
        level: updated.length ? "success" : "info",
        title: updated.length ? `Actualizados: ${updated.join(", ")}` : "Sin cambios",
      });
      for (const item of errors) {
        toast({ level: "error", title: `Falló ${item.name}`, message: item.message });
      }
      await reload();
    } catch (error) {
      toast({ level: "error", title: "No se pudo actualizar", message: error.message });
    }
  }

  const onClick = async (event) => {
    if (event.target.closest("#engine-install-url")) {
      const url = container.querySelector("#engine-url").value.trim();
      if (!url) return;
      try {
        await api.request("POST", "/api/search/plugins", { url });
        toast({ level: "success", title: "Motor instalado" });
        container.querySelector("#engine-url").value = "";
        await reload();
      } catch (error) {
        toast({ level: "error", title: "No se pudo instalar", message: error.message });
      }
      return;
    }
    if (event.target.closest("#engine-upload")) {
      container.querySelector("#engine-file").click();
      return;
    }
    if (event.target.closest("#engine-paste")) {
      openEditor(null);
      return;
    }
    if (event.target.closest("#engines-update")) {
      await updateAll();
      return;
    }
    const edit = event.target.closest("[data-edit]");
    if (edit) {
      const plugin = state.plugins.find((item) => item.name === edit.dataset.edit);
      if (plugin) openEditor(plugin);
      return;
    }
    const toggle = event.target.closest("[data-toggle]");
    if (toggle) {
      const name = toggle.dataset.toggle;
      const enabled = toggle.getAttribute("aria-checked") !== "true";
      try {
        await api.request("POST", `/api/search/plugins/${encodeURIComponent(name)}`, { enabled });
        toggle.setAttribute("aria-checked", String(enabled));
        const plugin = state.plugins.find((item) => item.name === name);
        if (plugin) plugin.enabled = enabled;
      } catch (error) {
        toast({ level: "error", title: "No se pudo cambiar", message: error.message });
      }
      return;
    }
    const remove = event.target.closest("[data-remove]");
    if (remove) {
      const name = remove.dataset.remove;
      if (!window.confirm(`¿Quitar el motor «${name}»?`)) return;
      try {
        await api.request("DELETE", `/api/search/plugins/${encodeURIComponent(name)}`);
        await reload();
      } catch (error) {
        toast({ level: "error", title: "No se pudo quitar", message: error.message });
      }
    }
  };

  const onChange = async (event) => {
    if (event.target.id !== "engine-file") return;
    const file = event.target.files[0];
    event.target.value = "";
    if (!file) return;
    const form = new FormData();
    form.append("file", file, file.name);
    try {
      await api.upload("/api/search/plugins", form);
      toast({ level: "success", title: "Motor instalado" });
      await reload();
    } catch (error) {
      toast({ level: "error", title: "No se pudo instalar", message: error.message });
    }
  };

  container.addEventListener("click", onClick);
  container.addEventListener("change", onChange);
  await reload();

  return () => {
    active = false;
    container.removeEventListener("click", onClick);
    container.removeEventListener("change", onChange);
    if (dialog) {
      dialog.close();
      dialog.remove();
      dialog = null;
    }
  };
}
