import assert from "node:assert/strict";
import { test } from "node:test";
import {
  DAY,
  HOUR,
  ageText,
  bridgeError,
  confirmLines,
  conversationOf,
  conversationPath,
  eraseMessages,
  highlight,
  interruptBridge,
  heldText,
  moveBox,
  pauseBridge,
  pauseSign,
  stateText,
  summaryText,
  type BridgeAgent,
} from "../src/lib/ponteMensagens.ts";

const agent = (id: string, o: Partial<BridgeAgent> = {}): BridgeAgent => ({ id, name: id, side: "wsl", online: true, stored: 0, unread: 0, ...o });
const none = { waiting: 0, delivered: 0, old_client: 0, notices: 0, history: 0, remote: 0 };

test("resumo separa não entregue de sem leitura confirmada", () => {
  assert.equal(summaryText([agent("a", { stored: 2 }), agent("b", { stored: 1, unread: 30 })]), "3 não entregues em 2 agentes · 30 entregues sem leitura confirmada");
  assert.equal(summaryText([agent("a", { stored: 1 })]), "1 não entregue em 1 agente");
  assert.equal(summaryText([agent("a")]), "Nenhuma mensagem esperando entrega");
  assert.equal(stateText({ state: "guardada" }).text, "não entregue");
  assert.equal(stateText({ state: "entregue" }).text, "entregue, sem leitura confirmada");
  assert.equal(stateText({ state: "entregue", kind: "aviso" }).text, "aviso da ponte");
});

test("retida por um grupo com a ponte fechada", () => {
  assert.deepEqual(stateText({ state: "guardada", held: true }), { text: "retida: a ponte de um grupo está fechada", tone: "warn" });
  assert.equal(heldText(undefined), "");
  assert.match(heldText(1), /^1 mensagem retida:/);
  assert.match(heldText(2), /^2 mensagens retidas:/);
});

test("sinal de pausa no menu", () => {
  assert.equal(pauseSign(null), "");
  assert.equal(pauseSign({ paused_all: 0, agents: [agent("a")] }), "");
  assert.equal(pauseSign({ paused_all: 5, agents: [] }), "pausada");
  assert.equal(pauseSign({ paused_all: 0, agents: [agent("a", { paused: 1 }), agent("b", { paused: 1 })] }), "2 agentes pausados");
});

test("a busca vale para todos os agentes e combina com os filtros", () => {
  assert.equal(conversationPath({ agent: "cc-1" }), "/api/ponte/mensagens/conversa?id=cc-1");
  assert.equal(conversationPath({ agent: "cc-1", q: " #16674 relé ", state: "guardada", olderMs: DAY }), "/api/ponte/mensagens/conversa?q=%2316674+rel%C3%A9&state=guardada&older_ms=86400000");
  assert.equal(conversationPath({}), "/api/ponte/mensagens/conversa");
  assert.equal(conversationPath({ agent: "x", around: 7 }), "/api/ponte/mensagens/conversa?id=x&around=7");
});

test("destaque: sem acento, várias palavras, trechos que se tocam", () => {
  const hits = (t: string, q: string) =>
    highlight(t, q)
      .filter((p) => p.hit)
      .map((p) => p.text);
  assert.deepEqual(hits("A Configuração do RELÉ mudou", "rele configuracao"), ["Configuração", "RELÉ"]);
  assert.deepEqual(hits("abcdef", "abc cde"), ["abcde"]);
  assert.deepEqual(hits("nada", "xyz"), []);
  const t = "ação e reação";
  assert.equal(
    highlight(t, "acao")
      .map((p) => p.text)
      .join(""),
    t,
  );
});

test("clicar no resultado abre a conversa do destino, ou a do remetente", () => {
  const l = [agent("a"), agent("b")];
  assert.equal(conversationOf({ to_id: "b", from_id: "a" }, l), "b");
  assert.equal(conversationOf({ to_id: "sumiu", from_id: "a" }, l), "a");
  assert.equal(conversationOf({ to_id: "sumiu" }, l), "");
});

test("confirmação conta por tipo e avisa o que não dá para desfazer", () => {
  assert.deepEqual(confirmLines(none), ["Nada para apagar aqui."]);
  const l = confirmLines({ ...none, waiting: 2, delivered: 1, history: 3, old_client: 1, remote: 1 });
  assert.equal(l[0], "Apagar 6 mensagens: 2 ainda não entregues, 1 entregue sem leitura confirmada, 3 só no histórico?");
  assert.match(l[2], /pode aparecer mesmo assim/);
  assert.match(l[3], /outro PC/);
});

test("idade", () => {
  const n = 100 * DAY;
  assert.deepEqual([n, n + 5000, n - 5 * 60_000, n - HOUR, n - 47 * HOUR, n - 2 * DAY].map((a) => ageText(a, n)), ["agora", "agora", "há 5 min", "há 1 hora", "há 47 horas", "há 2 dias"]);
});

test("pedidos e Studio antigo", async () => {
  const calls: unknown[] = [];
  const c = { api: async (p: string, b?: unknown) => (calls.push([p, b]), {}) } as unknown as Parameters<typeof eraseMessages>[0];
  await eraseMessages(c, { waiting: true, agent: "a" }, true);
  await pauseBridge(c, "", true);
  await interruptBridge(c);
  await moveBox(c, "a", "b");
  assert.deepEqual(calls, [
    ["/api/ponte/mensagens/apagar", { waiting: true, agent: "a", dry: true }],
    ["/api/ponte/mensagens/pausar", { agent: "", on: true }],
    ["/api/ponte/mensagens/pausar", { on: true, interrupt: true }],
    ["/api/ponte/mensagens/mover", { agent: "a", to: "b" }],
  ]);
  assert.match(bridgeError(Object.assign(new Error("HTTP 404"), { status: 404 })), /antigo/);
});
