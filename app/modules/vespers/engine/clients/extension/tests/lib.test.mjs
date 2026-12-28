// Pruebas de las funciones puras de la extensión (lib.js) y del manifiesto.

import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import vm from "node:vm";

import {
  DEFAULTS,
  classifyLink,
  normalizeServer,
  looksLikeTorrent,
  resultMessage,
} from "../lib.js";

const here = dirname(fileURLToPath(import.meta.url));

const LINK_CASES = [
  "magnet:?xt=urn:btih:x",
  "MAGNET:?xt=urn:btih:x",
  "https://a/b/file.TORRENT",
  "https://a/dl.php?f=x.torrent",
  "http://a/x.torrent",
  "https://a/b.html",
  "::",
  "ftp://a/x.torrent",
  "",
];

// Extrae la copia de classifyLink de content.js (content scripts no importan
// módulos) para comprobar que no se ha desincronizado de lib.js.
function extractClassifyLink(source) {
  const start = source.indexOf("function classifyLink(href)");
  assert.notEqual(start, -1, "content.js debe definir classifyLink");
  let depth = 0;
  let end = source.indexOf("{", start);
  for (let i = end; i < source.length; i += 1) {
    if (source[i] === "{") {
      depth += 1;
    } else if (source[i] === "}") {
      depth -= 1;
      if (depth === 0) {
        end = i;
        break;
      }
    }
  }
  return new Function(`${source.slice(start, end + 1)}; return classifyLink;`)();
}

test("classifyLink copiada en content.js coincide con lib.js", () => {
  const source = readFileSync(join(here, "..", "content.js"), "utf8");
  const contentClassify = extractClassifyLink(source);
  for (const href of LINK_CASES) {
    assert.equal(contentClassify(href), classifyLink(href), `difiere en «${href}»`);
  }
});

const CONTENT_SOURCE = readFileSync(join(here, "..", "content.js"), "utf8");

// Reloj base realista: content.js usa 0 como «sin clic previo».
const BASE_NOW = 1700000000000;

// Carga content.js en un contexto aislado con un reloj y un entorno mínimos.
// `runtime` sustituye campos del stub de chrome.runtime (para simular un
// script huérfano o un sendMessage que lanza).
function loadContent(referrer = "https://web/ejemplo", runtime = {}) {
  const sent = [];
  const logged = [];
  let now = BASE_NOW;
  let listener = null;

  class Element {
    constructor(href) {
      this.href = href;
    }

    closest(selector) {
      if (selector !== "a[href]" || !this.href) {
        return null;
      }
      return { href: this.href };
    }
  }

  vm.runInNewContext(CONTENT_SOURCE, {
    window: {
      addEventListener(type, handler) {
        if (type === "click") {
          listener = handler;
        }
      },
    },
    Element,
    URL,
    Date: { now: () => now },
    location: { href: referrer },
    console: { error: (...args) => logged.push(args) },
    chrome: {
      runtime: {
        id: "test-extension",
        sendMessage: (message) => {
          sent.push(message);
          return Promise.resolve();
        },
        ...runtime,
      },
    },
  });

  return {
    sent,
    logged,
    setNow(elapsed) {
      now = BASE_NOW + elapsed;
    },
    // Copia al reino del test: los mensajes nacen dentro del contexto vm.
    messages() {
      return sent.map((message) => ({
        type: message.type,
        href: message.href,
        referrer: message.referrer,
      }));
    },
    click({ trusted, href }) {
      const event = {
        isTrusted: trusted,
        button: 0,
        altKey: false,
        ctrlKey: false,
        metaKey: false,
        shiftKey: false,
        target: new Element(href),
        preventDefault() {
          this.defaultPrevented = true;
        },
        stopPropagation() {
          this.propagationStopped = true;
        },
      };
      listener(event);
      return event;
    },
  };
}

test("content.js envía un clic confiable en magnet", () => {
  const page = loadContent();
  const event = page.click({ trusted: true, href: "magnet:?xt=urn:btih:x" });
  assert.deepEqual(page.messages(), [
    { type: "magnet", href: "magnet:?xt=urn:btih:x", referrer: "https://web/ejemplo" },
  ]);
  assert.equal(event.defaultPrevented, true);
});

test("content.js descarta un sintético sin clic confiable previo", () => {
  const page = loadContent();
  page.setNow(500);
  page.click({ trusted: false, href: "magnet:?xt=urn:btih:x" });
  assert.deepEqual(page.messages(), []);
});

test("content.js acepta un sintético en magnet 500 ms después de un clic confiable", () => {
  const page = loadContent();
  page.click({ trusted: true, href: null });
  page.setNow(500);
  page.click({ trusted: false, href: "magnet:?xt=urn:btih:x" });
  assert.equal(page.sent.length, 1);
  assert.equal(page.sent[0].type, "magnet");
});

test("content.js consume el gesto: un segundo sintético no envía", () => {
  const page = loadContent();
  page.click({ trusted: true, href: null });
  page.setNow(500);
  page.click({ trusted: false, href: "magnet:?xt=urn:btih:x" });
  page.setNow(520);
  page.click({ trusted: false, href: "magnet:?xt=urn:btih:y" });
  assert.equal(page.sent.length, 1);
});

test("content.js descarta un sintético 1500 ms después del clic confiable", () => {
  const page = loadContent();
  page.click({ trusted: true, href: null });
  page.setNow(1500);
  page.click({ trusted: false, href: "magnet:?xt=urn:btih:x" });
  assert.deepEqual(page.messages(), []);
});

test("content.js sin runtime.id deja el clic en magnet al navegador", () => {
  const page = loadContent("https://web/ejemplo", { id: undefined });
  const event = page.click({ trusted: true, href: "magnet:?xt=urn:btih:x" });
  assert.deepEqual(page.messages(), []);
  assert.equal(event.defaultPrevented, undefined);
  assert.equal(event.propagationStopped, undefined);
});

test("content.js con runtime.id intercepta el clic en magnet", () => {
  const page = loadContent();
  const event = page.click({ trusted: true, href: "magnet:?xt=urn:btih:x" });
  assert.equal(page.sent.length, 1);
  assert.equal(event.defaultPrevented, true);
});

test("content.js avisa si sendMessage lanza y no silencia el error", async () => {
  const page = loadContent("https://web/ejemplo", {
    sendMessage() {
      throw new Error("Extension context invalidated");
    },
  });
  const event = page.click({ trusted: true, href: "magnet:?xt=urn:btih:x" });
  assert.equal(event.defaultPrevented, true);
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(page.logged.length, 1);
  assert.match(page.logged[0][0], /no se pudo enviar el enlace/);
});

test("content.js avisa si la promesa de sendMessage se rechaza", async () => {
  const page = loadContent("https://web/ejemplo", {
    sendMessage: () =>
      Promise.reject(new Error("Receiving end does not exist")),
  });
  page.click({ trusted: true, href: "magnet:?xt=urn:btih:x" });
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(page.logged.length, 1);
  assert.match(page.logged[0][0], /no se pudo enviar el enlace/);
});

test("DEFAULTS tiene los valores del contrato", () => {
  assert.deepEqual(DEFAULTS, {
    server: "http://nas:8096",
    token: "",
    interceptDownloads: true,
  });
});

test("classifyLink reconoce los magnet sin distinguir mayúsculas", () => {
  assert.equal(classifyLink("magnet:?xt=urn:btih:x"), "magnet");
  assert.equal(classifyLink("MAGNET:?xt=urn:btih:x"), "magnet");
});

test("classifyLink reconoce .torrent en el path o en la query", () => {
  assert.equal(classifyLink("https://a/b/file.TORRENT"), "torrent");
  assert.equal(classifyLink("https://a/dl.php?f=x.torrent"), "torrent");
  assert.equal(classifyLink("http://a/x.torrent"), "torrent");
});

test("classifyLink devuelve null para lo demás", () => {
  assert.equal(classifyLink("https://a/b.html"), null);
  assert.equal(classifyLink("::"), null);
  assert.equal(classifyLink("ftp://a/x.torrent"), null);
  assert.equal(classifyLink(""), null);
});

test("normalizeServer quita la barra final y añade esquema si falta", () => {
  assert.equal(normalizeServer("nas:8096/"), "http://nas:8096");
  assert.equal(normalizeServer("http://x/"), "http://x");
});

test("normalizeServer lanza con una URL no válida", () => {
  assert.throws(() => normalizeServer("http://"), Error);
});

test("looksLikeTorrent distingue bencode de HTML", () => {
  assert.equal(looksLikeTorrent(new TextEncoder().encode("d8:announce4:infoxxx")), true);
  assert.equal(looksLikeTorrent(new TextEncoder().encode("<html>")), false);
});

test("resultMessage con un único resultado", () => {
  assert.equal(resultMessage([{ status: "added", name: "A" }]), "Añadido: A");
  assert.equal(resultMessage([{ status: "merged", name: "A" }]), "Ya estaba: A");
  assert.equal(
    resultMessage([{ status: "error", name: "A", message: "sin metadatos" }]),
    "Error: sin metadatos",
  );
});

test("resultMessage resume una mezcla de resultados", () => {
  const results = [
    { status: "added", name: "A" },
    { status: "merged", name: "B" },
    { status: "error", name: "C", message: "boom" },
  ];
  assert.equal(resultMessage(results), "1 añadidos, 1 ya estaban, 1 con error");
});

test("manifest.json es JSON válido de Manifest V3 con la interfaz del contrato", () => {
  const manifest = JSON.parse(readFileSync(join(here, "..", "manifest.json"), "utf8"));
  assert.equal(manifest.manifest_version, 3);
  assert.equal(manifest.name, "orxata");
  assert.equal(manifest.version, "0.3.0");
  assert.deepEqual(manifest.permissions, [
    "contextMenus",
    "storage",
    "notifications",
    "alarms",
    "downloads",
  ]);
  assert.deepEqual(manifest.host_permissions, ["<all_urls>"]);
  assert.deepEqual(manifest.background, { service_worker: "background.js", type: "module" });
  assert.deepEqual(manifest.content_scripts, [
    { matches: ["<all_urls>"], js: ["content.js"], run_at: "document_start", all_frames: true },
  ]);
  assert.deepEqual(manifest.options_ui, { page: "options.html", open_in_tab: true });
  assert.deepEqual(manifest.action, { default_title: "orxata" });
  assert.equal(manifest.icons["16"], "icons/icon-16.png");
  assert.equal(manifest.icons["48"], "icons/icon-48.png");
  assert.equal(manifest.icons["128"], "icons/icon-128.png");
});

// Recorta el cuerpo de una función para inspeccionarlo como texto.
function functionSource(source, startMarker, endMarker) {
  const start = source.indexOf(startMarker);
  const end = source.indexOf(endMarker, start + 1);
  assert.notEqual(start, -1, `falta ${startMarker}`);
  assert.notEqual(end, -1, `falta ${endMarker}`);
  return source.slice(start, end);
}

test("background.js envía siempre directo con kind puntual", () => {
  const source = readFileSync(join(here, "..", "background.js"), "utf8");
  assert.doesNotMatch(source, /buildDialogUrl/);
  assert.doesNotMatch(source, /openDialog/);
  assert.doesNotMatch(source, /dialogo/);
  assert.equal(source.match(/form\.append\("kind", ADD_KIND\)/g)?.length, 2);

  // chrome.tabs.create sigue en los clics del icono y de las notificaciones
  // (abren la web), pero el envío de enlaces no debe abrir pestañas.
  const sendMagnet = functionSource(source, "async function sendMagnet", "function filenameFrom");
  const sendTorrent = functionSource(
    source,
    "async function sendTorrentUrl",
    "chrome.runtime.onMessage",
  );
  assert.doesNotMatch(sendMagnet, /chrome\.tabs\.create/);
  assert.doesNotMatch(sendTorrent, /chrome\.tabs\.create/);
});

test("background.js solo borra la descarga si orxata aceptó el .torrent", () => {
  const source = readFileSync(join(here, "..", "background.js"), "utf8");
  const sendTorrent = functionSource(
    source,
    "async function sendTorrentUrl",
    "chrome.runtime.onMessage",
  );
  assert.match(sendTorrent, /return false;/);
  assert.match(sendTorrent, /return true;/);
  const onCreated = functionSource(
    source,
    "chrome.downloads.onCreated",
    "async function pollNotices",
  );
  const espera = onCreated.indexOf("await sendTorrentUrl");
  const cancela = onCreated.indexOf("chrome.downloads.cancel");
  assert.notEqual(espera, -1);
  assert.notEqual(cancela, -1);
  assert.ok(espera < cancela, "no debe cancelar antes de enviar");
  assert.match(onCreated, /if \(enviado\) \{\s*chrome\.downloads\.cancel/);
});
