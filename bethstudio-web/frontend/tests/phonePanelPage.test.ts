// O Painel na página de verdade (Studio.tsx), num DOM de mentira: as quatro abas, os erros e o voltar.
import { after, afterEach, before, test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { createServer, type ViteDevServer } from "vite";

const win = new Window({ url: "http://127.0.0.1/" });
const put = (k: string, v: unknown, on: object = globalThis) => Object.defineProperty(on, k, { value: v, configurable: true, writable: true });
const now = () => Math.floor(Date.now() / 1000);
const pane = (pane_id: number, title: string, agent_name?: string) => ({ pane_id, title, cwd: "file:///C:/exemplo/loja", kind: "cmd", kind_label: "cmd", agent: !!agent_name, agent_name });

const good: Record<string, () => unknown> = {
  agentes: () => ({ now: now(), panes: { 1: { state: "trabalhando" }, 2: { state: "parado" } } }),
  grupos: () => ({
    now: now(),
    groups: [{ id: "g", name: "Loja nova", members: [{ id: "a", name: "Líder", where: "Windows", state: "parado", pane: 2 }, { id: "b", name: "Ajudante", lead: "Líder", state: "fechado", pane: -1 }] }],
  }),
  contas: () => ({
    now: now(),
    accounts: [
      { tool: "claude", label: "pessoa@exemplo.com", plan: "Max", at: now() - 300, windows: [{ key: "5h", label: "5 horas", used_pct: 42, resets_at: now() + 3600 }] },
      { tool: "grok", label: "grok@exemplo.com", error: "o Grok não grava a cota no PC" },
    ],
    balances: [{ name: "DeepSeek", text: "saldo US$ 12,50", at: now() - 60 }, { name: "Silk", note: "o provedor não publica o saldo" }],
  }),
  pc: () => ({ now: now(), os: "windows", cpu: 23.4, ram_used: 4e9, ram_total: 16e9, disk: { name: "C:", total: 100e9, free: 5e9 }, wsl: { measured: true, running: false, used: 0, total: 0, load: 0 } }),
};
let views = good;
let asked: string[] = [];
let posted: unknown[] = [];

class FakeSocket {
  static OPEN = 1;
  readyState = 1;
  onopen?: () => void;
  onmessage?: (m: { data: string }) => void;
  constructor() {
    setTimeout(() => {
      this.onopen?.();
      const say = (ev: object) => this.onmessage?.({ data: JSON.stringify(ev) });
      say({ ev: "list", panes: [pane(1, "Loja", "claude"), pane(2, "Site", "codex"), pane(3, "Só um cmd")] });
    }, 0);
  }
  send() {}
  close() {}
}

/** Histórico como o do navegador (o do happy-dom não volta). */
const history = {
  stack: [null] as unknown[],
  get state() {
    return this.stack[this.stack.length - 1];
  },
  pushState(s: unknown) {
    this.stack.push(s);
  },
  replaceState(s: unknown, _t: string, url?: string) {
    this.stack[this.stack.length - 1] = s;
    if (url && !url.includes("#")) win.location.hash = "";
  },
  back() {
    assert.ok(this.stack.length > 1, "voltou além da primeira tela");
    this.stack.pop();
    const e = new win.Event("popstate");
    put("state", this.state, e);
    win.dispatchEvent(e);
  },
};

let vite: ViteDevServer;
let React: typeof import("react");
let client: typeof import("react-dom/client");
let Studio: React.ComponentType<Record<string, unknown>>;
let unmount = () => {};

before(async () => {
  for (const k of ["window", "document", "localStorage", "location", "HTMLElement", "Element", "Node", "Event", "CustomEvent", "MouseEvent", "DOMException", "DOMParser", "MutationObserver", "getComputedStyle"])
    put(k, k === "window" ? win : (win as unknown as Record<string, unknown>)[k]);
  put("navigator", { userAgent: "iPhone", platform: "iPhone", language: "pt-BR", onLine: true });
  put("requestAnimationFrame", (fn: (t: number) => void) => setTimeout(() => fn(performance.now()), 16));
  put("cancelAnimationFrame", clearTimeout);
  put("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  put("IS_REACT_ACT_ENVIRONMENT", false);
  put("history", history, win);
  put("WebSocket", FakeSocket);
  put("fetch", async (url: string) => {
    const path = new URL(url).pathname;
    asked.push(path);
    const view = views[path.replace("/api/phone/painel/", "")];
    const body = view ? view() : {};
    return new Response(JSON.stringify(body), { status: view || path === "/api/phone/names" ? 200 : 404 });
  });
  vite = await createServer({ configFile: false, logLevel: "error", appType: "custom", esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, hmr: false, watch: null }, css: { postcss: {} }, resolve: { alias: { "@": new URL("../src", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1") } } });
  React = await import("react");
  client = await import("react-dom/client");
  Studio = (await vite.ssrLoadModule("/src/phone/Studio.tsx")).Studio;
});
afterEach(() => unmount());
after(async () => {
  await vite?.close();
  await win.happyDOM.close();
});

const page = () => win.document.body.textContent ?? "";
async function until(ok: () => unknown, what: string) {
  for (let i = 0; i < 200; i++) {
    if (ok()) return;
    await new Promise((r) => setTimeout(r, 10));
  }
  assert.fail(`não aconteceu: ${what}\n${page()}`);
}
const buttons = () => [...win.document.querySelectorAll("button")] as unknown as HTMLButtonElement[];
const press = (name: string) => {
  const b = buttons().find((x) => x.getAttribute("aria-label") === name) ?? buttons().find((x) => x.textContent?.includes(name));
  assert.ok(b, `sem o botão ${name}: ${page()}`);
  b.click();
};

function open(hash: string, app = false) {
  unmount();
  asked = [];
  posted = [];
  history.stack = [null];
  win.location.hash = hash;
  put("ReactNativeWebView", app ? { postMessage: (m: string) => posted.push(JSON.parse(m)) } : undefined, win);
  put("__bethAppList", app, win);
  put("__bethAppMenu", app, win);
  const box = win.document.createElement("div");
  win.document.body.appendChild(box);
  const root = client.createRoot(box as unknown as Element);
  root.render(React.createElement(Studio, { local: true, onSession() {} }));
  unmount = () => {
    root.unmount();
    box.remove();
    unmount = () => {};
  };
}
const inPanel = () => !!win.document.querySelector('[role="tablist"]');
const inTerminal = (name: string) => win.document.querySelector(".p-title")?.textContent === name;

test("menu ⋮ da lista: as quatro abas, e só a aberta pergunta ao PC", async () => {
  views = good;
  open("");
  await until(() => page().includes("Loja"), "lista");
  press("Mais opções");
  await until(() => buttons().some((b) => b.textContent === "Painel"), "item do menu");
  press("Painel");
  await until(() => page().includes("Trabalhando (1)") && page().includes("Parados (1)"), "agentes");
  assert.ok(!page().includes("Só um cmd"), "terminal sem agente não entra");
  assert.ok(!asked.some((p) => /grupos|contas|painel\/pc/.test(p)));
  press("Grupos");
  await until(() => page().includes("Loja nova"), "grupos");
  assert.match(page(), /1 parado · 1 fechado/);
  assert.match(page(), /coordenado por Líder/);
  press("Contas");
  await until(() => page().includes("42% usado"), "contas");
  for (const t of [/renova em/, /Lido há 5 min, às/, /Cota sem dados: o Grok não grava/, /Saldo US\$ 12,50/, /Sem saldo informado/]) assert.match(page(), t);
  press("PC");
  await until(() => page().includes("Memória RAM"), "PC");
  for (const t of [/CPU23%/, /Disco C:95%/, /WSL2Parado/]) assert.match(page(), t);
  press("Agentes");
  await until(() => page().includes("Parados (1)"), "de novo em Agentes");
  press("Voltar");
  await until(() => !inPanel() && page().includes("Só um cmd"), "lista outra vez");
});

test("tocar no membro do grupo abre o terminal; voltar traz o Painel na mesma aba", async () => {
  open("#painel");
  await until(inPanel, "Painel pelo endereço");
  press("Grupos");
  await until(() => page().includes("Ajudante"), "membros");
  assert.ok(!buttons().some((b) => b.textContent?.includes("Ajudante")), "sem terminal não é botão");
  press("Líder");
  await until(() => inTerminal("Site"), "terminal");
  press("Voltar para a lista");
  await until(() => inPanel() && page().includes("Ajudante"), "Painel");
  press("Agentes");
  press("Voltar");
  await until(() => !inPanel() && page().includes("Só um cmd"), "no navegador, a lista");
});

test("no app: aberto pela lista nativa, o voltar é dela", async () => {
  open("#painel", true);
  await until(inPanel, "Painel");
  press("Voltar");
  assert.deepEqual(posted.at(-1), { beth: "list" });
});

test("no app sem versão nova: pelo menu do terminal aberto, e de volta a ele", async () => {
  open("#pane=1", true);
  await until(() => inTerminal("Loja"), "terminal");
  press("Texto e tema");
  await until(() => buttons().some((b) => b.textContent === "Painel"), "item no menu do terminal");
  press("Painel");
  await until(() => page().includes("Trabalhando (1)"), "Painel");
  press("Loja"); // o mesmo terminal, agora por cima do Painel
  await until(() => inTerminal("Loja"), "terminal pelo Painel");
  press("Voltar para a lista");
  await until(inPanel, "Painel outra vez");
  press("Voltar");
  await until(() => inTerminal("Loja"), "terminal do começo");
  assert.ok(!posted.some((m) => (m as { beth: string }).beth === "list"));
  press("Voltar para a lista");
  assert.deepEqual(posted.at(-1), { beth: "list" });
});

test("no app: pela grade, um item só no menu", async () => {
  open("#grid", true);
  await until(() => page().includes("Só um cmd"), "grade");
  press("Mais opções");
  await until(() => buttons().some((b) => b.textContent === "Painel"), "item");
  assert.equal(buttons().filter((b) => b.textContent === "Painel").length, 1);
});

test("PC com o WSL2 ligado: os processos que mais pesam, e nada a mais num Studio antigo", async () => {
  const pc = (more: object) => ({ now: now(), os: "windows", wsl: { measured: true, running: true, distros: ["Debian"], used: 8 * 1024 ** 3, total: 16 * 1024 ** 3, load: 50, cpu: 12, at: now(), ...more } });
  views = { ...good, pc: () => pc({ top_cpu: [{ name: "node", cpu: 8.2, mem: 1 }, { name: "java", cpu: 1, mem: 1 }], top_mem: [{ name: "java", mem: 1.5 * 1024 ** 3 }] }) };
  open("#painel");
  await until(inPanel, "Painel");
  press("PC");
  await until(() => page().includes("Mais CPU agora: node 8,2%, java 1,0%"), "os que mais gastam CPU");
  assert.match(page(), /Mais memória agora: java 1,5 GB/);
  views = { ...good, pc: () => pc({}) };
  press("Agentes");
  await until(() => page().includes("Parados (1)"), "aba Agentes");
  press("PC");
  await until(() => page().includes("Debian") && !page().includes("agora:"), "Studio antigo");
  press("Agentes");
  views = good;
});

test("vazio, e PC antigo sem a rota", async () => {
  views = { ...good, grupos: () => ({ now: now(), groups: [] }) };
  open("#painel");
  await until(inPanel, "Painel");
  press("Grupos");
  await until(() => page().includes("Nenhum grupo de agentes"), "vazio");
  views = {};
  open("#painel");
  await until(() => page().includes("Atualize o Beth Studio no PC"), "aviso");
  press("Agentes");
  views = good;
});
