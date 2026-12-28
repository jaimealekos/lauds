// Service worker de la extensión: recibe enlaces del content script y del
// menú contextual, los envía a orxata y muestra avisos como notificaciones.

import {
  DEFAULTS,
  classifyLink,
  looksLikeTorrent,
  resultMessage,
} from "./lib.js";

const NOTICES_ALARM = "orxata-notices";
// Los envíos desde la extensión son descargas puntuales: se añaden al momento
// sin pasar por la vista previa de la web.
const ADD_KIND = "puntual";
const MENU_ID = "orxata-send";
const NOTICE_LEVELS = ["success", "warning", "error"];
const NOTICES_PERIOD_MINUTES = 1;
const NOTICES_PER_ALARM = 3;

function connectionError(server) {
  return `No se puede conectar con orxata en ${server}. Revisa las opciones.`;
}

async function getConfig() {
  const stored = await chrome.storage.local.get(DEFAULTS);
  return { ...DEFAULTS, ...stored };
}

async function notify(title, message) {
  await chrome.notifications.create({
    type: "basic",
    iconUrl: "icons/icon-128.png",
    title,
    message,
  });
}

function authHeaders(config) {
  return config.token ? { "X-Orxata-Token": config.token } : {};
}

async function postForm(config, path, form) {
  let response;
  try {
    response = await fetch(`${config.server}${path}`, {
      method: "POST",
      headers: authHeaders(config),
      body: form,
    });
  } catch {
    throw new Error(connectionError(config.server));
  }
  let data = null;
  try {
    data = await response.json();
  } catch {
    data = null;
  }
  if (!response.ok) {
    throw new Error(data && data.error ? data.error : connectionError(config.server));
  }
  return data;
}

async function sendMagnet(uri) {
  const config = await getConfig();
  try {
    const form = new FormData();
    form.append("magnets", uri);
    form.append("kind", ADD_KIND);
    const data = await postForm(config, "/api/add-direct", form);
    await notify("orxata", resultMessage(data.results || []));
  } catch (error) {
    await notify("orxata", error.message);
  }
}

function filenameFrom(disposition, url) {
  if (disposition) {
    const match = /filename\*?=(?:UTF-8''|")?([^";]+)/i.exec(disposition);
    if (match) {
      try {
        return decodeURIComponent(match[1].replace(/"/g, ""));
      } catch {
        return match[1].replace(/"/g, "");
      }
    }
  }
  try {
    const name = new URL(url).pathname.split("/").pop();
    return name || "torrent.torrent";
  } catch {
    return "torrent.torrent";
  }
}

async function sendTorrentUrl(url) {
  const config = await getConfig();
  let response;
  let bytes;
  try {
    response = await fetch(url, { credentials: "include" });
    bytes = new Uint8Array(await response.arrayBuffer());
  } catch {
    await notify("orxata", `No se puede descargar el .torrent de ${url}.`);
    return false;
  }
  if (!response.ok || !looksLikeTorrent(bytes)) {
    await notify(
      "orxata",
      "El enlace no devolvió un .torrent (puede que haya que iniciar sesión en la web)",
    );
    return false;
  }
  const name = filenameFrom(response.headers.get("Content-Disposition"), url);
  try {
    const form = new FormData();
    form.append("file", new Blob([bytes], { type: "application/x-bittorrent" }), name);
    form.append("kind", ADD_KIND);
    const data = await postForm(config, "/api/add-direct", form);
    await notify("orxata", resultMessage(data.results || []));
    return true;
  } catch (error) {
    await notify("orxata", error.message);
    return false;
  }
}

chrome.runtime.onMessage.addListener((message, sender) => {
  if (sender.id !== chrome.runtime.id) {
    return;
  }
  if (classifyLink(message.href) !== message.type) {
    return;
  }
  if (message.type === "magnet") {
    sendMagnet(message.href);
  } else if (message.type === "torrent") {
    sendTorrentUrl(message.href);
  }
});

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.removeAll(() => {
    chrome.contextMenus.create({
      id: MENU_ID,
      title: "Enviar a orxata",
      contexts: ["link"],
    });
  });
  chrome.alarms.create(NOTICES_ALARM, { periodInMinutes: NOTICES_PERIOD_MINUTES });
});

chrome.contextMenus.onClicked.addListener((info) => {
  if (info.menuItemId !== MENU_ID || !info.linkUrl) {
    return;
  }
  if (classifyLink(info.linkUrl) === "magnet") {
    sendMagnet(info.linkUrl);
  } else {
    sendTorrentUrl(info.linkUrl);
  }
});

chrome.downloads.onCreated.addListener((item) => {
  const url = item.finalUrl || item.url || "";
  if (/^(blob|data):/i.test(url)) {
    return;
  }
  const name = item.filename || "";
  const isTorrent =
    item.mime === "application/x-bittorrent" ||
    /\.torrent(\?|$)/i.test(url) ||
    /\.torrent$/i.test(name);
  if (!isTorrent) {
    return;
  }
  (async () => {
    try {
      const config = await getConfig();
      if (!config.interceptDownloads) {
        return;
      }
      // Solo se cancela la descarga del navegador si orxata ya tiene el
      // .torrent: si falla, el fichero se queda donde lo dejo el navegador.
      const enviado = await sendTorrentUrl(item.finalUrl || item.url);
      if (enviado) {
        chrome.downloads.cancel(item.id);
        chrome.downloads.erase({ id: item.id });
      }
    } catch (error) {
      await notify("orxata", error.message);
    }
  })();
});

async function pollNotices() {
  const config = await getConfig();
  const { lastId } = await chrome.storage.local.get("lastId");
  let data;
  try {
    const response = await fetch(
      `${config.server}/api/notifications?since=${lastId || 0}`,
      { headers: authHeaders(config) },
    );
    if (!response.ok) {
      return;
    }
    data = await response.json();
  } catch {
    return;
  }
  await chrome.storage.local.set({ lastId: data.last_id });
  if (lastId === undefined) {
    return;
  }
  const items = (data.items || []).filter((notice) => NOTICE_LEVELS.includes(notice.level));
  if (items.length === 0) {
    return;
  }
  if (items.length > NOTICES_PER_ALARM) {
    await notify("orxata", `${items.length} avisos nuevos`);
    return;
  }
  for (const notice of items) {
    await notify(notice.title, notice.message);
  }
}

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name === NOTICES_ALARM) {
    pollNotices();
  }
});

chrome.notifications.onClicked.addListener(async () => {
  const config = await getConfig();
  await chrome.tabs.create({ url: config.server });
});

chrome.action.onClicked.addListener(async () => {
  const config = await getConfig();
  await chrome.tabs.create({ url: config.server });
});
