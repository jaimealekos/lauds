// Atajos de teclado globales (docs/UI.md §18).

import * as list from "./list.js";
import * as details from "./details.js";
import * as add from "./add.js";
import * as topbar from "./topbar.js";

const TYPING = ["INPUT", "TEXTAREA", "SELECT"];

let gPending = false;
let gTimer = null;

function isTyping(target) {
  return Boolean(target) && (TYPING.includes(target.tagName) || target.isContentEditable);
}

function modalOpen() {
  return Boolean(document.querySelector("dialog[open]"));
}

function focusedRow() {
  return document.activeElement?.closest?.(".row") || null;
}

function clickRowAction(action) {
  const button = focusedRow()?.querySelector(`[data-action="${action}"]`);
  button?.click();
}

function handleMenuKeys(event) {
  const menu = document.activeElement?.closest?.(".menu");
  if (!menu || menu.hidden) return false;
  const items = Array.from(menu.querySelectorAll("button:not(:disabled)"));
  if (!items.length) return false;
  const index = items.indexOf(document.activeElement);
  if (event.key === "ArrowDown") {
    event.preventDefault();
    items[(index + 1) % items.length].focus();
  } else if (event.key === "ArrowUp") {
    event.preventDefault();
    items[(index - 1 + items.length) % items.length].focus();
  } else if (event.key === "Home") {
    event.preventDefault();
    items[0].focus();
  } else if (event.key === "End") {
    event.preventDefault();
    items[items.length - 1].focus();
  } else if (event.key === "Escape") {
    event.preventDefault();
    menu.hidden = true;
  } else {
    return false;
  }
  return true;
}

function handleTabKeys(event) {
  // Alt+←/→ lo usa RSS para reordenar pestañas: no lo convierte en navegación.
  if (event.altKey) return false;
  const tab = document.activeElement?.closest?.(".tab");
  if (!tab) return false;
  const row = tab.closest(".tabs-row");
  if (!row) return false;
  const tabs = Array.from(row.querySelectorAll(".tab"));
  const index = tabs.indexOf(tab);
  let next = null;
  if (event.key === "ArrowRight") next = tabs[(index + 1) % tabs.length];
  else if (event.key === "ArrowLeft") next = tabs[(index - 1 + tabs.length) % tabs.length];
  else if (event.key === "Home") next = tabs[0];
  else if (event.key === "End") next = tabs[tabs.length - 1];
  if (!next) return false;
  event.preventDefault();
  next.focus();
  next.click();
  return true;
}

function closeTopmost() {
  for (const menu of document.querySelectorAll(".menu")) {
    if (!menu.hidden) {
      menu.hidden = true;
      return true;
    }
  }
  if (details.currentId()) {
    details.close();
    return true;
  }
  list.clearSelection();
  return false;
}

export function init() {
  document.addEventListener("keydown", (event) => {
    if ((event.ctrlKey || event.metaKey) && event.key === "Enter") return; // lo gestiona add.js
    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "a") {
      if (!isTyping(event.target) && !modalOpen()) {
        event.preventDefault();
        list.selectAll();
      }
      return;
    }
    if (event.key === "?" && !isTyping(event.target)) {
      event.preventDefault();
      document.getElementById("keys").showModal();
      return;
    }
    if (handleMenuKeys(event)) return;
    if (handleTabKeys(event)) return;
    if (event.key === "Escape") {
      if (!modalOpen()) closeTopmost();
      return;
    }
    if (modalOpen() || isTyping(event.target) || event.ctrlKey || event.metaKey || event.altKey) return;

    if (gPending) {
      gPending = false;
      clearTimeout(gTimer);
      if (event.key === "e") location.hash = "#/estadisticas";
      else if (event.key === "r") location.hash = "#/rss";
      else if (event.key === "j") location.hash = "#/ajustes";
      else if (event.key === "b") location.hash = "#/buscar";
      return;
    }

    const key = event.key;
    if (key === "a") {
      event.preventDefault();
      add.open();
    } else if (key === "/") {
      event.preventDefault();
      topbar.focusSearch();
    } else if (["1", "2", "3", "4"].includes(key)) {
      list.changeTabByIndex(Number(key) - 1);
    } else if (key === "j" || key === "ArrowDown") {
      event.preventDefault();
      list.focusRow(1);
    } else if (key === "k" || key === "ArrowUp") {
      event.preventDefault();
      list.focusRow(-1);
    } else if (key === "Enter") {
      list.openFocused();
    } else if (key === " " || key === "x") {
      if (key === " " && ["BUTTON", "A"].includes(document.activeElement?.tagName)) return;
      event.preventDefault();
      list.toggleFocused();
    } else if (key === "p") {
      if (list.activeTabId() === "descargado") list.processShortcut();
      else if (document.querySelector("#selbar:not([hidden])")) list.selectionPause();
      else clickRowAction("pause");
    } else if (key === "Delete") {
      if (document.querySelector("#selbar:not([hidden])")) list.selectionDelete();
      else clickRowAction("remove");
    } else if (key === "c") {
      list.copyFocused();
    } else if (key === "g") {
      gPending = true;
      gTimer = setTimeout(() => {
        gPending = false;
      }, 1000);
    }
  });
}
