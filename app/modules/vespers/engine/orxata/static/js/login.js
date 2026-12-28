// Login (docs/UI.md §16): pantalla completa cuando falta autenticación.

import { request } from "./api.js";

let root = null;

const icon = (name, cls = "") => `<svg class="i ${cls}" aria-hidden="true"><use href="#${name}"/></svg>`;

export function showLogin({ onSuccess } = {}) {
  if (root) return;
  root = document.createElement("div");
  root.className = "login";
  root.innerHTML =
    `<form class="login-card" novalidate>` +
    `<h1 class="sr-only">Iniciar sesión en orxata</h1>` +
    `<div class="login-brand">${icon("i-logo", "i-logo")}<span>orxata</span></div>` +
    `<div class="field"><label class="field-label" for="login-password">Contraseña</label>` +
    `<input type="password" id="login-password" autocomplete="current-password" autofocus></div>` +
    `<p class="field-error" id="login-error" hidden></p>` +
    `<button type="submit" class="btn btn-primary btn-block" id="login-submit">Entrar</button>` +
    `</form>`;
  document.body.appendChild(root);
  document.body.classList.add("login-open");

  const form = root.querySelector("form");
  const input = root.querySelector("#login-password");
  const button = root.querySelector("#login-submit");
  const error = root.querySelector("#login-error");
  input.focus();

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    error.hidden = true;
    button.disabled = true;
    button.setAttribute("aria-busy", "true");
    try {
      await request("POST", "/api/login", { password: input.value });
      hideLogin();
      onSuccess?.();
    } catch (err) {
      button.disabled = false;
      button.removeAttribute("aria-busy");
      if (err.status === 409) {
        input.disabled = true;
        button.disabled = true;
        error.textContent = err.message;
      } else if (err.status === 401) {
        error.textContent = "Contraseña incorrecta.";
        input.select();
      } else {
        error.textContent = "No hay conexión con el servidor.";
      }
      error.hidden = false;
    }
  });
}

export function hideLogin() {
  root?.remove();
  root = null;
  document.body.classList.remove("login-open");
}
