// Botão Colar do celular: a leitura (clipPaste.ts) e o campo de verdade (Composer.tsx) num DOM de mentira.
import { after, before, beforeEach, test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { createServer, type ViteDevServer } from "vite";
import { pastePlace, pasteProblem, readPaste, uriListText } from "../src/phone/clipPaste.ts";

const item = (parts: Record<string, string | Error>) => ({
  types: Object.keys(parts),
  getType: async (t: string) => {
    const v = parts[t];
    if (v instanceof Error) throw v;
    return new Blob([v], { type: t });
  },
});
const denied = () => Object.assign(new Error("negado"), { name: "NotAllowedError" });

/** Como o WebKit do iPhone: só a primeira leitura do toque vale. */
function iphone(items: ReturnType<typeof item>[]) {
  let reads = 0;
  const once = <T,>(v: () => T) => async () => {
    if (++reads > 1) throw denied();
    return v();
  };
  return { read: once(() => items), readText: once(() => ""), reads: () => reads };
}

test("imagem no iPhone: uma leitura só, e a imagem vem", async () => {
  const c = iphone([item({ "image/png": "x" })]);
  const r = await readPaste(c);
  assert.equal(r.kind, "images");
  assert.equal(c.reads(), 1);
});

test("a leitura começa dentro do toque, sem esperar nada antes", () => {
  const c = iphone([]);
  void readPaste(c);
  assert.equal(c.reads(), 1);
});

test("texto ganha da imagem; quebra de linha do Windows vira \\n", async () => {
  assert.deepEqual(await readPaste(iphone([item({ "text/plain": "a\r\nb", "image/png": "x" })])), { kind: "text", text: "a\nb" });
});

test("link ou texto formatado sem text/plain", async () => {
  assert.deepEqual(await readPaste(iphone([item({ "text/uri-list": "# nota\r\nhttps://a.b/c" })])), { kind: "text", text: "https://a.b/c" });
  assert.deepEqual(await readPaste(iphone([item({ "text/html": "<b>oi</b>" })]), () => "oi"), { kind: "text", text: "oi" });
  assert.equal(uriListText("#x\n\nhttps://a\nhttps://b"), "https://a\nhttps://b");
});

test("um tipo que não abre não impede os outros", async () => {
  assert.deepEqual(await readPaste(iphone([item({ "text/plain": denied(), "text/uri-list": "https://a" })])), { kind: "text", text: "https://a" });
});

test("cada falha tem o seu motivo", async () => {
  assert.equal((await readPaste(undefined)).kind, "unavailable");
  assert.equal((await readPaste(iphone([]))).kind, "empty");
  assert.equal((await readPaste(iphone([item({ "text/plain": "" })]))).kind, "empty");
  // foto em JPEG no iPhone: o item vem sem nenhum tipo
  assert.equal((await readPaste(iphone([item({})]))).kind, "unsupported");
  assert.equal((await readPaste({ read: async () => Promise.reject(denied()) })).kind, "denied");
  assert.equal((await readPaste({ readText: async () => "" })).kind, "empty");
  assert.deepEqual(await readPaste({ readText: async () => "oi" }), { kind: "text", text: "oi" });
});

test("mensagem conforme o aparelho", () => {
  assert.equal(pastePlace({ userAgent: "Mozilla (iPhone; CPU)" }, true), "ios");
  assert.equal(pastePlace({ userAgent: "Mozilla (Macintosh)", maxTouchPoints: 5 }, false), "ios");
  assert.equal(pastePlace({ userAgent: "Mozilla (Macintosh)", maxTouchPoints: 0 }, false), "other");
  assert.equal(pastePlace({ userAgent: "Mozilla (Linux; Android 15)" }, true), "android-app");
  assert.equal(pastePlace({ userAgent: "Mozilla (Linux; Android 15)" }, false), "other");
  assert.match(pasteProblem("denied", "ios"), /balão/);
  assert.match(pasteProblem("denied", "android-app"), /toque e segure/);
});

// --- o campo

const win = new Window({ url: "http://127.0.0.1/" });
const put = (k: string, v: unknown) => Object.defineProperty(globalThis, k, { value: v, configurable: true, writable: true });
let vite: ViteDevServer;
let React: typeof import("react");
let client: typeof import("react-dom/client");
let Composer: React.ComponentType<Record<string, unknown>>;
const nav: Record<string, unknown> = { userAgent: "iPhone", platform: "iPhone", language: "pt-BR", onLine: true };
let unmount = () => {};

before(async () => {
  for (const k of ["window", "document", "localStorage", "HTMLElement", "Element", "Node", "Event", "CustomEvent", "MouseEvent", "DOMException", "DOMParser", "MutationObserver", "getComputedStyle"])
    put(k, k === "window" ? win : (win as unknown as Record<string, unknown>)[k]);
  put("navigator", nav);
  put("requestAnimationFrame", (fn: (t: number) => void) => setTimeout(() => fn(performance.now()), 16));
  put("cancelAnimationFrame", clearTimeout);
  put("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  put("IS_REACT_ACT_ENVIRONMENT", false);
  vite = await createServer({ configFile: false, logLevel: "error", appType: "custom", esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, hmr: false, watch: null }, css: { postcss: {} }, resolve: { alias: { "@": new URL("../src", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1") } } });
  React = await import("react");
  client = await import("react-dom/client");
  Composer = (await vite.ssrLoadModule("/src/phone/Composer.tsx")).Composer;
});
beforeEach(() => unmount());
after(async () => {
  unmount();
  await vite?.close();
  await win.happyDOM.close();
});

async function until(ok: () => unknown, what: string) {
  for (let i = 0; i < 150; i++) {
    if (ok()) return;
    await new Promise((r) => setTimeout(r, 10));
  }
  assert.fail(`não aconteceu: ${what}`);
}
const $ = (s: string) => win.document.querySelector(s) as unknown as HTMLElement | null;
const field = () => $("textarea.p-field") as unknown as HTMLTextAreaElement;
const paste = (clipboard: unknown) => {
  nav.clipboard = clipboard;
  $('button[aria-label="Colar"]')!.click();
};
const text = (t: string) => ({ read: async () => [item({ "text/plain": t })] });

async function open(paneId: number) {
  unmount();
  const box = win.document.createElement("div");
  win.document.body.appendChild(box);
  const root = client.createRoot(box as unknown as Element);
  const conn = {
    api: async () => ({ settings: { privacy_ack: true } }),
    upload: async () => ({ text: "![image](C:/x.png)" }),
    send: () => true, scroll() {}, lastScreenText: () => "",
    onScreen: () => () => undefined, subscribe: () => () => undefined, on: () => () => undefined, onMenuPick: () => () => undefined, getSnapshot: () => ({ socket: "open" }),
  };
  root.render(React.createElement(Composer, { conn, paneId, readOnly: false, bubbles: true }));
  unmount = () => {
    root.unmount();
    box.remove();
    unmount = () => {};
  };
  await until(field, "campo");
}

test("campo: cola no cursor e, num rascunho que voltou, no fim", async () => {
  await open(1);
  paste(text("abc"));
  await until(() => field().value === "abc", "texto colado");
  await open(1);
  assert.equal(field().value, "abc");
  field().setSelectionRange(0, 0);
  paste(text("def"));
  await until(() => field().value === "abcdef", "no fim");
  field().focus();
  await new Promise((r) => setTimeout(r, 20));
  field().setSelectionRange(1, 3);
  paste(text("-"));
  await until(() => field().value === "a-def", "no cursor");
});

test("campo: recusa mostra o motivo, e colar de novo limpa o aviso", async () => {
  await open(2);
  paste({ read: async () => Promise.reject(denied()) });
  await until(() => $(".p-note--err")?.textContent?.includes("balão"), "motivo");
  paste(text("ok"));
  await until(() => field().value === "ok" && !$(".p-note"), "colou e o aviso sumiu");
});

test("campo: a recusa atrasada do primeiro toque não aparece por cima do segundo, que colou", async () => {
  await open(3);
  let refuse = (_: Error) => {};
  paste({ read: () => new Promise((_, no) => (refuse = no)) });
  paste(text("segundo"));
  await until(() => field().value === "segundo", "segundo toque");
  refuse(denied());
  await new Promise((r) => setTimeout(r, 40));
  assert.equal($(".p-note"), null);
});
