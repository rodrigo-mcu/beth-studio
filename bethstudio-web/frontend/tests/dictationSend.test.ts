// A seta de enviar durante o ditado, com os componentes de verdade num DOM de mentira: microfone, gravador e
// provedor falsos. Confere o que entra na fila de envio e o que fica no campo.
import { after, afterEach, before, mock, test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { createServer, type ViteDevServer } from "vite";

const win = new Window({ url: "http://127.0.0.1/" });
const put = (k: string, v: unknown) => Object.defineProperty(globalThis, k, { value: v, configurable: true, writable: true });
let level = 0.5; // volume do áudio "gravado"

class FakeRecorder {
  static isTypeSupported = () => true;
  state = "inactive";
  mimeType = "audio/webm";
  ondataavailable: ((e: { data: Blob }) => void) | null = null;
  onstop: (() => void) | null = null;
  start() {
    this.state = "recording";
  }
  pause() {
    this.state = "paused";
  }
  resume() {
    this.state = "recording";
  }
  stop() {
    if (this.state === "inactive") return;
    this.state = "inactive";
    setTimeout(() => {
      for (let i = 0; i < 4; i++) this.ondataavailable?.({ data: new Blob([new Uint8Array(4000)]) });
      this.onstop?.();
    }, 5);
  }
}

let vite: ViteDevServer;
let React: typeof import("react");
let client: typeof import("react-dom/client");
let Composer: React.ComponentType<Record<string, unknown>>;
let Reply: React.ComponentType<Record<string, unknown>>;
let outbox: typeof import("../src/lib/chatOutbox.ts").chatOutbox;

before(async () => {
  mock.method(console, "info", () => undefined); // o diário do microfone
  for (const k of ["window", "document", "localStorage", "HTMLElement", "Element", "Node", "Event", "CustomEvent", "KeyboardEvent", "MouseEvent", "DOMException", "MutationObserver", "getComputedStyle"])
    put(k, k === "window" ? win : (win as unknown as Record<string, unknown>)[k]);
  put("requestAnimationFrame", (fn: (t: number) => void) => setTimeout(() => fn(performance.now()), 16));
  put("cancelAnimationFrame", clearTimeout);
  put("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  const track = { kind: "audio", label: "Microfone de teste", enabled: true, muted: false, readyState: "live", stop() {} };
  put("navigator", { userAgent: "teste", platform: "Win32", language: "pt-BR", mediaDevices: { getUserMedia: async () => ({ getTracks: () => [track], getAudioTracks: () => [track] }), enumerateDevices: async () => [], addEventListener() {}, removeEventListener() {} } });
  put("MediaRecorder", FakeRecorder);
  put("OfflineAudioContext", class { decodeAudioData = async () => ({ getChannelData: () => new Float32Array(4096).fill(level) }) });
  (win as unknown as Record<string, unknown>).matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} });
  put("IS_REACT_ACT_ENVIRONMENT", false);
  vite = await createServer({ configFile: false, logLevel: "error", appType: "custom", esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, hmr: false, watch: null }, css: { postcss: {} }, resolve: { alias: { "@": new URL("../src", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1") } } });
  React = await import("react");
  client = await import("react-dom/client");
  Composer = (await vite.ssrLoadModule("/src/components/ChatComposer.tsx")).ChatComposer;
  Reply = (await vite.ssrLoadModule("/src/components/ChatReply.tsx")).ReplyDialog;
  outbox = (await vite.ssrLoadModule("/src/lib/chatOutbox.ts")).chatOutbox;
});
after(async () => {
  await vite?.close();
  await win.happyDOM.close();
});

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
async function until(ok: () => unknown, what: string) {
  for (let i = 0; i < 150; i++) {
    if (ok()) return;
    await wait(10);
  }
  assert.fail(`não aconteceu: ${what}`);
}

interface Rig {
  keys: string[];
  queued: string[];
  /** o provedor responde: texto, ou erro */
  answer: (r: string | Error) => void;
  calls: () => number;
  conn: unknown;
}
let nextPane = 100;
let unmount: (() => void) | null = null;
afterEach(async () => {
  unmount?.();
  unmount = null;
  level = 0.5;
  await wait(20);
  win.localStorage.clear();
});

function rig(): Rig {
  const keys: string[] = [];
  let calls = 0;
  let settle: ((r: string | Error) => void) | null = null;
  const settings = { stt_provider: "p", llm_enabled: false, prefix_enabled: false, prefix_text: "", privacy_ack: true, send_direct: false };
  const conn = {
    api: async (path: string) => (path === "/api/voice" ? { settings, providers: [{ id: "p", name: "Provedor" }] } : { ok: true }),
    upload: (_p: string, _b: Blob, _t: string, o?: { signal?: AbortSignal }) =>
      new Promise((res, rej) => {
        calls++;
        o?.signal?.addEventListener("abort", () => rej(Object.assign(new Error("abortado"), { name: "AbortError" })));
        settle = (r) => (r instanceof Error ? rej(r) : res({ text: r, ms: 1, ttfb_ms: 1, provider: "Provedor", cost_usd: 0 }));
      }),
    paste: () => true,
    send: (_pane: number, k: string) => (keys.push(k), true),
    lastScreenText: () => "",
    onScreen: () => () => undefined,
    subscribe: () => () => undefined,
    on: () => () => undefined,
  };
  return { keys, queued: [], answer: (r) => settle!(r), calls: () => calls, conn };
}

const $ = (s: string) => win.document.querySelector(s) as unknown as HTMLElement | null;
const area = () => $("textarea.bc-input") as unknown as HTMLTextAreaElement;
const arrow = () => $(".bc-send:not(.bc-stop)") as unknown as HTMLButtonElement;
const key = (el: HTMLElement, k: string, o = {}) => el.dispatchEvent(new win.KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true, ...o }) as unknown as Event);

/** O campo com a fila do Studio ligada: tudo o que for enviado com o agente ocupado cai em `queued`. */
function open(r: Rig, over: Record<string, unknown> = {}) {
  const pane = (over.pane as number) ?? nextPane++;
  const session = (over.session as string) ?? "s1";
  const box = win.document.createElement("div");
  win.document.body.appendChild(box);
  const root = client.createRoot(box as unknown as Element);
  const props = {
    conn: r.conn, pane, session, readOnly: false, busy: true, agent: "Claude", kind: "codex", usage: null, ctxWindow: "auto",
    queue: { count: 0, add: async (t: string) => void r.queued.push(t), open() {} },
    mark: () => ({ session, seq: 1 }), onShowTerminal() {}, onSent() {}, ...over,
  };
  const draw = (p = {}) => root.render(React.createElement(Composer, { ...props, ...p }));
  draw();
  let gone = false;
  unmount = () => {
    if (!gone) root.unmount();
    gone = true;
    box.remove();
  };
  return { pane, draw };
}
const setText = async (t: string) => {
  const ta = area();
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(ta), "value")!.set!.call(ta, t);
  ta.dispatchEvent(new win.Event("input", { bubbles: true }) as unknown as Event);
  await until(() => area().value === t && !arrow()?.disabled, "texto no campo");
};
const record = async () => {
  await until(() => $(".bc-tool[aria-haspopup]"), "microfone");
  $(".bc-tool[aria-haspopup]")!.click();
  await until(() => $('.bd-bar[data-phase="recording"]') && arrow()?.title === "Transcrever e enviar", "gravando");
};

test("agente ocupado e campo vazio: a seta fica no lugar do Parar, envia uma vez só e não interrompe o agente", async () => {
  const r = rig();
  open(r);
  await until(() => $(".bc-stop"), "Parar");
  assert.equal(arrow(), null);
  await record();
  assert.equal($(".bc-stop"), null);
  assert.equal(arrow().disabled, false);
  arrow().click();
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  await until(() => $(".bd-bar")!.textContent!.includes("envia ao terminar"), "aviso");
  assert.equal(arrow().disabled, true);
  assert.equal($(".bc-stop"), null);
  key(area(), "Enter");
  assert.deepEqual(r.queued, []);
  r.answer("oi do ditado");
  await until(() => r.queued.length, "envio");
  await until(() => !$(".bd-bar"), "barra fechada");
  assert.deepEqual(r.queued, ["oi do ditado"]);
  assert.deepEqual(r.keys, []);
  await until(() => $(".bc-stop") && !arrow(), "o Parar de volta");
  assert.equal(area().value, "");
  assert.equal(r.calls(), 1);
});

test("agente parado: sai pela lista de envios do chat, para o terminal onde se gravou", async () => {
  const r = rig();
  const { pane } = open(r, { busy: false });
  await record();
  assert.equal($(".bc-stop"), null);
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  r.answer("direto");
  await until(() => outbox.list(pane).length, "envio");
  assert.deepEqual(outbox.list(pane).map((m) => m.body), ["direto"]);
});

test("o ditado entra no cursor, junto do que já estava escrito; Enter no campo faz o mesmo que a seta", async () => {
  const r = rig();
  open(r);
  await until(area, "campo");
  await setText("antes depois");
  await record();
  area().setSelectionRange(5, 5);
  key(area(), "Enter");
  await until(() => r.calls() === 1, "transcrição");
  r.answer("no meio");
  await until(() => r.queued.length, "envio");
  assert.deepEqual(r.queued, ["antes no meio depois"]);
});

test("Transcrever continua só pondo o texto no campo", async () => {
  const r = rig();
  open(r);
  await record();
  $(".bd-btn--rec")!.click();
  await until(() => r.calls() === 1, "transcrição");
  assert.ok(!$(".bd-bar")!.textContent!.includes("envia ao terminar"));
  r.answer("para revisar");
  await until(() => area().value.includes("para revisar"), "texto no campo");
  await wait(30);
  assert.deepEqual(r.queued, []);
});

test("falhou ou veio vazio: nada é enviado, o campo e o áudio ficam; tentar de novo não envia sozinho", async () => {
  const r = rig();
  open(r);
  await until(area, "campo");
  await setText("meu texto");
  await record();
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  r.answer(new Error("sem rede"));
  await until(() => $('.bd-bar[data-phase="error"]'), "erro");
  assert.equal(area().value, "meu texto");
  const retry = () => [...win.document.querySelectorAll(".bd-btn")].find((b) => b.textContent === "Tentar novamente") as unknown as HTMLElement;
  retry().click();
  await until(() => r.calls() === 2, "nova tentativa");
  r.answer("  ");
  await until(() => $('.bd-bar[data-phase="error"]'), "vazio");
  assert.equal(area().value, "meu texto");
  retry().click();
  await until(() => r.calls() === 3, "terceira");
  r.answer("agora foi");
  await until(() => area().value.includes("agora foi"), "texto no campo");
  await wait(30);
  assert.deepEqual(r.queued, []);
});

test("sem som na gravação: o que o provedor inventar fica no campo e não é enviado", async () => {
  level = 0.0001;
  const r = rig();
  open(r);
  await record();
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  r.answer("Obrigado por assistir");
  await until(() => $(".bc-note")?.textContent?.includes("Nenhum som"), "aviso");
  assert.deepEqual(r.queued, []);
});

test("Esc e Cancelar durante a transcrição desfazem o envio", async () => {
  for (const how of ["esc", "botão"]) {
    const r = rig();
    open(r);
    await until(area, "campo");
    await setText("fica aqui");
    await record();
    arrow().click();
    await until(() => r.calls() === 1, "transcrição");
    if (how === "esc") key(area(), "Escape");
    else ([...win.document.querySelectorAll(".bd-btn")].find((b) => b.textContent === "Cancelar") as unknown as HTMLElement).click();
    await until(() => !$(".bd-bar"), "barra fechada");
    r.answer("tarde demais");
    await wait(30);
    assert.deepEqual(r.queued, [], how);
    assert.equal(area().value, "fica aqui", how);
    unmount!();
    unmount = null;
  }
});

test("Esc gravando cancela só o ditado: o agente não é interrompido e o Parar volta", async () => {
  const r = rig();
  open(r);
  await record();
  key(area(), "Escape");
  await until(() => !$(".bd-bar") && $(".bc-stop"), "Parar de volta");
  await wait(30);
  assert.deepEqual(r.keys, []);
  assert.deepEqual(r.queued, []);
  assert.equal(r.calls(), 0);
});

test("Transcrever com o agente ocupado: sem Parar até o texto entrar; no erro ele volta", async () => {
  const r = rig();
  open(r);
  await record();
  $(".bd-btn--rec")!.click();
  await until(() => r.calls() === 1, "transcrição");
  assert.equal($(".bc-stop"), null);
  assert.equal(arrow().disabled, true);
  r.answer(new Error("sem rede"));
  await until(() => $('.bd-bar[data-phase="error"]') && $(".bc-stop"), "Parar no erro");
});

test("saiu do chat no meio: nada é enviado, e o texto espera no campo do mesmo terminal, com o aviso", async () => {
  const r = rig();
  const { pane } = open(r);
  await record();
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  unmount!();
  r.answer("falei e saí");
  await wait(40);
  const other = rig();
  open(other); // outro terminal
  await until(area, "campo");
  assert.equal(area().value, "");
  unmount!();
  open(r, { pane });
  await until(() => area()?.value.includes("falei e saí"), "texto no campo");
  await until(() => $(".bc-note")?.textContent?.includes("não foi enviado"), "aviso");
  await wait(30);
  assert.deepEqual([...r.queued, ...other.queued], []);
});

test("a conversa do terminal mudou durante a transcrição: não envia", async () => {
  const r = rig();
  const { draw } = open(r);
  await record();
  arrow().click();
  await until(() => r.calls() === 1, "transcrição");
  draw({ session: "s2" });
  await wait(20);
  r.answer("era para a outra");
  await until(() => area().value.includes("era para a outra"), "texto no campo");
  await until(() => $(".bc-note")?.textContent?.includes("mudou"), "aviso");
  assert.deepEqual(r.queued, []);
});

test("Responder: Enviar durante a gravação manda a resposta com o ditado; Esc desfaz sem fechar a janela", async () => {
  const r = rig();
  const box = win.document.createElement("div");
  win.document.body.appendChild(box);
  const root = client.createRoot(box as unknown as Element);
  const sent: string[] = [];
  let closed = 0;
  root.render(React.createElement(Reply, { conn: r.conn, to: { id: "m1", text: "Posso seguir?" }, agent: "Claude", pane: 7, storeKey: "s1|m1", anchor: () => undefined, dictates: { current: false }, onSend: async (t: string) => (sent.push(t), null), onClose: () => closed++ }));
  unmount = () => (root.unmount(), box.remove());
  const go = () => $(".rp-btn--go") as unknown as HTMLButtonElement;
  const rec = async () => {
    await until(() => $(".rp-mic"), "microfone");
    $(".rp-mic")!.click();
    await until(() => $('.bd-bar[data-phase="recording"]') && !go().disabled, "gravando");
    assert.equal(go().title, "Transcrever e enviar");
  };
  await rec();
  key($(".rp-area")!, "Escape");
  await until(() => !$(".bd-bar"), "cancelado gravando");
  assert.equal(closed, 0);
  await wait(20);
  await rec();
  go().click();
  await until(() => r.calls() === 1 && go().disabled, "transcrição");
  key($(".rp-area")!, "Escape");
  await until(() => !$(".bd-bar"), "barra fechada");
  assert.equal(closed, 0);
  await wait(20);
  await rec();
  key($(".rp-area")!, "Enter", { ctrlKey: true });
  await until(() => r.calls() === 2, "transcrição");
  r.answer("pode seguir");
  await until(() => sent.length, "envio");
  await wait(30);
  assert.equal(sent.length, 1);
  assert.match(sent[0], /pode seguir/);
  assert.equal(closed, 1);
});
