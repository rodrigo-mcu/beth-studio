// Cartão de permissão (Permitir / Negar) com os componentes de verdade num DOM de mentira: o do Studio,
// o do celular e o campo de mensagem dos dois. O PC é falso: guarda o que foi pedido e responde quando o teste manda.
import { after, afterEach, before, test } from "node:test";
import assert from "node:assert/strict";
import { Window } from "happy-dom";
import { createServer, type ViteDevServer } from "vite";
import { menuKey, type AgentMenu } from "../src/lib/agentMenu.ts";
import { optionText, permissionView, PERM_ARM_MS } from "../src/lib/permission.ts";

const ALWAYS = "Yes, and don't ask again for npm test commands";
const menu = (id: string, over: Partial<AgentMenu> = {}): AgentMenu => ({
  kind: "permission",
  title: "Bash command",
  question: "Do you want to proceed?",
  options: [{ label: "Yes", num: 1 }, { label: ALWAYS, num: 2 }, { label: "No", num: 3 }],
  selected: 0,
  id,
  perm: { safe: true, tool: "Bash command", body: ["Roda os testes", "npm test <img src=x onerror=alert(1)>", ...Array.from({ length: 60 }, (_, i) => `linha ${i}`)], allow: 0, deny: 2 },
  ...over,
});
const unsure = (id: string) => menu(id, { perm: { safe: false, allow: -1, deny: -1 } });

test("permissionView: só com o pedido reconhecido por inteiro e com id", () => {
  const v = permissionView(menu("a"))!;
  assert.equal(v.id, "a");
  assert.ok(v.body.endsWith("linha 59"));
  assert.deepEqual(v.others.map(optionText), [ALWAYS]);
  assert.equal(permissionView(unsure("a")), null);
  assert.equal(permissionView(menu("")), null);
  assert.equal(permissionView(menu("a", { kind: "menu" })), null);
  assert.equal(permissionView(menu("a", { perm: { safe: true, body: [], allow: 0, deny: 2 } })), null);
  assert.equal(permissionView(menu("a", { perm: undefined })), null); // exe antigo
  assert.equal(permissionView(null), null);
  // sem "No": as outras opções continuam todas à vista
  assert.equal(permissionView(menu("a", { perm: { safe: true, body: ["x"], allow: 0, deny: -1 } }))!.others.length, 2);
  assert.notEqual(menuKey(menu("a")), menuKey(menu("b")));
});

const win = new Window({ url: "http://127.0.0.1/" });
const put = (k: string, v: unknown) => Object.defineProperty(globalThis, k, { value: v, configurable: true, writable: true });
let vite: ViteDevServer;
let React: typeof import("react");
let client: typeof import("react-dom/client");
type C = React.ComponentType<Record<string, unknown>>;
let Pc: C, Phone: C, PhoneComposer: C, PcComposer: C;

before(async () => {
  for (const k of ["window", "document", "localStorage", "HTMLElement", "Element", "Node", "Event", "CustomEvent", "KeyboardEvent", "MouseEvent", "DOMException", "MutationObserver", "getComputedStyle"])
    put(k, k === "window" ? win : (win as unknown as Record<string, unknown>)[k]);
  put("navigator", { userAgent: "teste", platform: "Win32", language: "pt-BR", mediaDevices: { enumerateDevices: async () => [], addEventListener() {}, removeEventListener() {} } });
  put("requestAnimationFrame", (fn: (t: number) => void) => setTimeout(() => fn(performance.now()), 16));
  put("cancelAnimationFrame", clearTimeout);
  put("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  put("IS_REACT_ACT_ENVIRONMENT", false);
  (win as unknown as Record<string, unknown>).matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} });
  vite = await createServer({ configFile: false, logLevel: "error", appType: "custom", esbuild: { jsx: "automatic" }, optimizeDeps: { noDiscovery: true }, server: { middlewareMode: true, hmr: false, watch: null }, css: { postcss: {} }, resolve: { alias: { "@": new URL("../src", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1") } } });
  React = await import("react");
  client = await import("react-dom/client");
  Pc = (await vite.ssrLoadModule("/src/components/PermissionCard.tsx")).PermissionAsk;
  Phone = (await vite.ssrLoadModule("/src/phone/PermissionCard.tsx")).PermissionCard;
  PhoneComposer = (await vite.ssrLoadModule("/src/phone/Composer.tsx")).Composer;
  PcComposer = (await vite.ssrLoadModule("/src/components/ChatComposer.tsx")).ChatComposer;
});
let unmount = () => {};
afterEach(() => unmount());
after(async () => {
  unmount();
  await vite?.close();
  await win.happyDOM.close();
});

const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));
async function until(ok: () => unknown, what: string) {
  for (let i = 0; i < 200; i++) {
    if (ok()) return;
    await wait(10);
  }
  assert.fail(`não aconteceu: ${what}`);
}

interface Pick { kind: string; id: string; label: string }
function fakePC() {
  const picks: Pick[] = [];
  const typed: string[] = [];
  const subs = new Set<(r: Record<string, unknown>) => void>();
  return {
    picks,
    typed,
    reply: (r: Record<string, unknown>) => subs.forEach((f) => f({ ev: "menu_pick", pane_id: 1, ...r })),
    menuAnswer: (_p: number, kind: string, id: string, label: string) => (picks.push({ kind, id, label }), true),
    onMenuPick: (_p: number, f: (r: Record<string, unknown>) => void) => (subs.add(f), () => void subs.delete(f)),
    checkAlive() {},
    subscribe: () => () => undefined,
    getSnapshot: snapshot,
    api: async (path: string) => (path === "/api/voice" ? { settings: { privacy_ack: true }, providers: [] } : { ok: true, panes: {}, items: [] }),
    send: (_p: number, d: string) => (typed.push(d), true),
    paste: (_p: number, d: string) => (typed.push(d), true),
    scroll() {},
    lastScreenText: () => "Do you want to proceed?",
    onScreen: () => () => undefined,
    on: () => () => undefined,
  };
}
const snap = { socket: "open" };
const snapshot = () => snap;

function mount(comp: C, props: Record<string, unknown>) {
  unmount();
  const box = win.document.createElement("div");
  win.document.body.appendChild(box);
  const root = client.createRoot(box as unknown as Element);
  const el = box as unknown as HTMLElement;
  const render = (over: Record<string, unknown> = {}) => root.render(React.createElement(comp, { ...props, ...over }));
  render();
  unmount = () => {
    root.unmount();
    box.remove();
    unmount = () => {};
  };
  return { el, render, btn: (t: string) => [...el.querySelectorAll("button")].find((b) => b.textContent === t) as HTMLButtonElement | undefined };
}
const ready = (b: () => HTMLButtonElement | undefined) => until(() => b() && !b()!.disabled, "botões ligados");

for (const where of ["PC", "celular"] as const) {
  const show = (pc: ReturnType<typeof fakePC>, m: AgentMenu | null) =>
    where === "PC"
      ? mount(Pc, { conn: pc, pane: 1, menu: m, onShowTerminal() {}, fallback: React.createElement("i", null, "aviso") })
      : mount(Phone, { conn: pc, paneId: 1, menu: m });

  test(`${where}: mostra o texto inteiro como texto, sem foco em botão, e Permitir só manda allow`, async () => {
    const pc = fakePC();
    const v = show(pc, menu("a"));
    await until(() => v.btn("Permitir"), "cartão");
    assert.equal(v.el.querySelector("pre")!.textContent, menu("a").perm!.body!.join("\n"));
    assert.equal(v.el.querySelector("img"), null);
    assert.ok(v.btn(ALWAYS), "a outra opção com o texto do agente");
    assert.notEqual(win.document.activeElement?.tagName, "BUTTON");
    // cartão recém-chegado não aceita o segundo toque de um clique duplo
    v.btn("Permitir")!.click();
    await wait(20);
    assert.equal(pc.picks.length, 0);
    await ready(() => v.btn("Permitir"));
    const b = v.btn("Permitir")!;
    b.click();
    b.click();
    v.btn("Negar")!.click();
    await wait(20);
    assert.deepEqual(pc.picks, [{ kind: "allow", id: "a", label: "" }]);
    pc.reply({ ok: true, done: true, id: "a" });
    await until(() => v.el.textContent!.includes("Respondido"), "respondido");
    assert.ok(v.btn("Permitir")!.disabled);
  });

  test(`${where}: Negar e a opção secundária mandam o que dizem`, async () => {
    for (const [text, kind, label] of [["Negar", "deny", ""], [ALWAYS, "option", ALWAYS]]) {
      const pc = fakePC();
      const v = show(pc, menu("a"));
      await ready(() => v.btn(text));
      v.btn(text)!.click();
      await wait(20);
      assert.deepEqual(pc.picks, [{ kind, id: "a", label }]);
    }
  });

  test(`${where}: o pedido seguinte começa travado e a resposta velha não mexe nele`, async () => {
    const pc = fakePC();
    const v = show(pc, menu("a"));
    await ready(() => v.btn("Permitir"));
    v.btn("Permitir")!.click();
    v.render({ menu: menu("b") });
    await until(() => v.el.querySelector('[data-permission="b"]'), "segundo pedido");
    assert.ok(v.btn("Permitir")!.disabled);
    v.btn("Permitir")!.click();
    pc.reply({ ok: true, done: true, id: "a" });
    await wait(PERM_ARM_MS + 60);
    assert.equal(pc.picks.length, 1);
    assert.ok(!v.el.textContent!.includes("Respondido"));
    assert.ok(!v.btn("Permitir")!.disabled);
  });

  test(`${where}: se o pedido mudou ou sumiu, diz isso, mesmo depois que o cartão sai`, async () => {
    const pc = fakePC();
    const v = show(pc, menu("a"));
    await ready(() => v.btn("Permitir"));
    v.btn("Permitir")!.click();
    v.render({ menu: null });
    await wait(20);
    pc.reply({ ok: false, done: true, id: "a", error: "O pedido não está mais na tela. Nada foi respondido." });
    await until(() => v.el.querySelector('[role="alert"]')?.textContent?.includes("Nada foi respondido"), "motivo");
  });

  test(`${where}: sem reconhecimento seguro não há botões`, async () => {
    const v = show(fakePC(), unsure("a"));
    await wait(30);
    assert.equal(v.el.querySelectorAll("button").length, 0);
    if (where === "PC") assert.equal(v.el.textContent, "aviso");
  });
}

test("celular: no chat, permissão não reconhecida não vira lista; na tela do terminal, vira", async () => {
  const props = { conn: fakePC(), paneId: 1, readOnly: false, bubbles: true, agentKind: "claude", menu: unsure("a") };
  const v = mount(PhoneComposer, { ...props, chatView: true });
  await until(() => v.el.querySelector("textarea"), "campo");
  assert.equal(v.el.querySelector(".p-amenu"), null);
  v.render({ chatView: false });
  await until(() => v.el.querySelector(".p-amenu"), "opções na tela do terminal");
});

const type = (el: HTMLTextAreaElement, text: string) => {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(el), "value")!.set!.call(el, text);
  el.dispatchEvent(new (win as unknown as { Event: typeof Event }).Event("input", { bubbles: true }));
};

test("campo de mensagem: com o pedido na tela, enviar não digita nada no terminal", async () => {
  const pc = fakePC();
  const v = mount(PhoneComposer, { conn: pc, paneId: 1, readOnly: false, bubbles: true, agentKind: "claude", menu: menu("a"), chatView: true });
  await until(() => v.el.querySelector("textarea.p-field"), "campo");
  type(v.el.querySelector("textarea.p-field")!, "oi");
  await until(() => v.el.querySelector('button[aria-label="Enviar"]'), "enviar");
  (v.el.querySelector('button[aria-label="Enviar"]') as HTMLButtonElement).click();
  await until(() => v.el.textContent!.includes("Responda primeiro"), "motivo no celular");
  assert.deepEqual([pc.typed, pc.picks], [[], []]);

  const pc2 = fakePC();
  const w = mount(PcComposer, { conn: pc2, pane: 1, session: "s", readOnly: false, permissionOpen: true, busy: false, agent: "Claude", mark: () => ({ session: "s", seq: 0 }), onShowTerminal() {}, onSent() {} });
  await until(() => w.el.querySelector("textarea"), "campo do PC");
  const box = w.el.querySelector("textarea")!;
  type(box, "oi");
  await wait(30);
  box.dispatchEvent(new (win as unknown as { KeyboardEvent: typeof KeyboardEvent }).KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
  await until(() => w.el.textContent!.includes("O agente espera uma escolha"), "motivo no PC");
  assert.deepEqual([pc2.typed, pc2.picks], [[], []]);
});
