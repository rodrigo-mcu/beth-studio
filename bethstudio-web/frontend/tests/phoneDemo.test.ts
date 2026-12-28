import { test } from "node:test";
import assert from "node:assert/strict";
import { DemoServer, typedText } from "../src/phone/demo/server.ts";
import { apiPath, demoLang } from "../src/phone/demo/install.ts";

function socket(server: DemoServer) {
  const evs: Record<string, unknown>[] = [];
  const emit = (ev: Record<string, unknown>) => void evs.push(ev);
  server.open(emit);
  return { evs, emit };
}

const sync = { later: (fn: () => void) => fn(), now: () => 1_700_000_000_000 };

test("demo: ao conectar manda status, lista com Claude, Codex, WSL e PowerShell e o agente esperando", () => {
  const s = new DemoServer("pt", sync);
  const { evs } = socket(s);
  assert.equal(evs[0]?.ev, "status");
  const list = evs.find((e) => e.ev === "list") as { panes: { agent_name?: string; kind: string }[] };
  assert.deepEqual(list.panes.map((p) => p.agent_name ?? p.kind), ["claude", "codex", "wsl", "powershell"]);
  assert.ok(evs.some((e) => e.ev === "agent" && e.waiting === true && e.pane_id === 1));
});

test("demo: watch devolve a tela e a sugestão do Claude", () => {
  const s = new DemoServer("en", sync);
  const { evs, emit } = socket(s);
  evs.length = 0;
  s.message(emit, JSON.stringify({ op: "watch", pane_ids: [1] }));
  const scr = evs.find((e) => e.ev === "screen") as { text: string };
  assert.match(scr.text, /Claude Code/);
  assert.ok(evs.some((e) => e.ev === "claude_input" && e.kind === "suggestion"));
});

test("demo: texto colado + Enter num shell aparece na tela com a resposta de exemplo", () => {
  const s = new DemoServer("pt", sync);
  const { evs, emit } = socket(s);
  s.message(emit, JSON.stringify({ op: "watch", pane_ids: [4] }));
  s.message(emit, JSON.stringify({ op: "paste", pane_id: 4, data: "dir" }));
  s.message(emit, JSON.stringify({ op: "send", pane_id: 4, data: "\r" }));
  const last = evs.filter((e) => e.ev === "screen").pop() as { text: string };
  assert.match(last.text, /PS C:\\demo> dir/);
  assert.match(last.text, /demonstração/);
});

test("demo: mensagem ao Claude vira balão do usuário e resposta, e ele para de esperar", () => {
  const s = new DemoServer("pt", sync);
  const { evs, emit } = socket(s);
  const first = s.poll(1, "", 0);
  assert.equal(first.reset, true);
  assert.equal(first.items.length, 2);
  s.message(emit, JSON.stringify({ op: "paste", pane_id: 1, data: "pode sim" }));
  s.message(emit, JSON.stringify({ op: "send", pane_id: 1, data: "\r" }));
  const next = s.poll(1, "demo", first.rev);
  assert.equal(next.reset, false);
  assert.deepEqual(next.items.map((i) => i.kind), ["user", "assistant"]);
  assert.ok(evs.some((e) => e.ev === "agent" && e.pane_id === 1 && e.waiting === false));
});

test("demo: API sem rede: /api/phone/me dá 404 (modo local), rota desconhecida 404, lançar abre terminal", () => {
  const s = new DemoServer("pt", sync);
  assert.equal(s.api("GET", "/api/phone/me", undefined).status, 404);
  assert.equal(s.api("POST", "/api/voice/key", {}).status, 404);
  const r = s.api("POST", "/api/phone/launch", { id: "codex", cwd: "" }).body as { ok: boolean; pane_id: number };
  assert.equal(r.ok, true);
  assert.ok(s.paneInfos().some((p) => p.pane_id === r.pane_id));
});

test("demo: teclas de controle não sujam a linha; Backspace apaga", () => {
  assert.deepEqual(typedText("", "ab\x7fc"), { text: "ac", enter: false });
  assert.deepEqual(typedText("x", "\x1b[A\x05\x15y\r"), { text: "y", enter: true });
});

test("demo: idioma e caminho da API", () => {
  assert.equal(demoLang({ __bethDemoLang: "en" }, "pt-BR"), "en");
  assert.equal(demoLang({}, "pt-BR"), "pt");
  assert.equal(demoLang({}, "de-DE"), "en");
  assert.equal(apiPath("http://localhost/studio/api/phone/me?x=1"), "/api/phone/me");
  assert.equal(apiPath("http://localhost/icons/a.png"), null);
});

test("demo: /mcp no Claude abre o menu em botões; tocar abre o submenu e Esc fecha", () => {
  const s = new DemoServer("pt", sync);
  const { evs, emit } = socket(s);
  s.message(emit, JSON.stringify({ op: "watch", pane_ids: [1] }));
  evs.length = 0;
  s.message(emit, JSON.stringify({ op: "paste", pane_id: 1, data: "/mcp" }));
  s.message(emit, JSON.stringify({ op: "send", pane_id: 1, data: "\r" }));
  const menu = evs.filter((e) => e.ev === "agent_menu").pop() as { menu: { title: string; options: { label: string }[] } | null };
  assert.equal(menu.menu?.title, "MCP servers");
  evs.length = 0;
  s.message(emit, JSON.stringify({ op: "menu_pick", pane_id: 1, data: menu.menu?.options[0]?.label }));
  assert.ok(evs.some((e) => e.ev === "menu_pick" && e.ok === true));
  const sub = evs.filter((e) => e.ev === "agent_menu").pop() as { menu: { title: string } | null };
  assert.equal(sub.menu?.title, "github");
  evs.length = 0;
  s.message(emit, JSON.stringify({ op: "send", pane_id: 1, data: "\x1b" }));
  assert.equal((evs.filter((e) => e.ev === "agent_menu").pop() as { menu: unknown }).menu, null);
  const cmds = s.api("GET", "/api/phone/commands?pane_id=1", undefined).body as { commands: { name: string }[] };
  assert.ok(cmds.commands.some((c) => c.name === "/mcp"));
});

test("demo: rota de envio confirmado digita uma vez por id e a mensagem vira balão", () => {
  const s = new DemoServer("pt", sync);
  const first = s.poll(1, "", 0);
  const body = { id: "demo-0001", pane_id: 1, text: "pode sim" };
  assert.equal((s.api("POST", "/api/phone/message", body).body as { ok: boolean }).ok, true);
  s.api("POST", "/api/phone/message", body);
  const next = s.poll(1, "demo", first.rev);
  assert.deepEqual(next.items.map((i) => i.kind), ["user", "assistant"]);
  assert.equal(next.items[0].text, "pode sim");
  assert.equal(s.api("POST", "/api/phone/message", { ...body, pane_id: 999 }).status, 410);
});
