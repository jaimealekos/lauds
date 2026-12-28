// Página de opciones: guarda la configuración en chrome.storage.local y
// comprueba la conexión con el servidor.

import { DEFAULTS, normalizeServer } from "./lib.js";

const form = document.getElementById("options");
const serverInput = document.getElementById("server");
const tokenInput = document.getElementById("token");
const interceptInput = document.getElementById("interceptDownloads");
const status = document.getElementById("status");

function setStatus(text, kind) {
  status.textContent = text;
  status.className = kind || "";
}

async function load() {
  const config = await chrome.storage.local.get(DEFAULTS);
  serverInput.value = config.server;
  tokenInput.value = config.token;
  interceptInput.checked = Boolean(config.interceptDownloads);
}

function currentConfig() {
  return {
    server: normalizeServer(serverInput.value),
    token: tokenInput.value.trim(),
    interceptDownloads: interceptInput.checked,
  };
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  let config;
  try {
    config = currentConfig();
  } catch (error) {
    setStatus(error.message, "error");
    return;
  }
  await chrome.storage.local.set(config);
  // Los usuarios antiguos tienen guardado el modo de la extensión; ya no se usa.
  await chrome.storage.local.remove("mode");
  setStatus("Opciones guardadas.");
});

document.getElementById("test").addEventListener("click", async () => {
  let config;
  try {
    config = currentConfig();
  } catch (error) {
    setStatus(error.message, "error");
    return;
  }
  setStatus("Probando…");
  let response;
  try {
    response = await fetch(`${config.server}/api/session`, {
      headers: config.token ? { "X-Orxata-Token": config.token } : {},
    });
  } catch {
    setStatus(`No se puede conectar con orxata en ${config.server}. Revisa las opciones.`, "error");
    return;
  }
  if (response.ok) {
    setStatus("Conectado.");
  } else {
    setStatus(`El servidor respondió ${response.status}.`, "error");
  }
});

load();
