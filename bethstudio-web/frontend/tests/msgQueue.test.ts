import { test } from "node:test";
import assert from "node:assert/strict";
import {
  isQueueShortcut,
  itemPreview,
  phaseLabel,
  queuePhase,
  queueReports,
  queueSummary,
  queueText,
  screenLooksLikePrompt,
} from "../src/lib/msgQueue.ts";
import type { PaneInfo } from "../src/lib/types.ts";

test("fila: pedido de permissão na tela bloqueia", () => {
  assert.equal(screenLooksLikePrompt("...\n Do you want to proceed?\n ❯ 1. Yes\n 2. No"), true);
  assert.equal(screenLooksLikePrompt("Allow this command? (y/n)"), true);
  assert.equal(screenLooksLikePrompt("tudo certo\n> "), false);
  assert.equal(screenLooksLikePrompt(undefined), false);
  // texto antigo, lá em cima, não conta
  assert.equal(screenLooksLikePrompt("Do you want to proceed?\n" + "x\n".repeat(2000)), false);
});

test("fila: fase do Claude e dos outros agentes", () => {
  assert.equal(queuePhase({ agentName: "claude", title: "⠂ Fazendo" }), "running");
  assert.equal(queuePhase({ agentName: "claude", title: "✳ Claude Code" }), "ready");
  assert.equal(queuePhase({ agentName: "claude", title: "✳ x", waiting: true }), "waiting");
  assert.equal(queuePhase({ agentName: "claude", title: "✳ x", screen: "Do you want to proceed?\n❯ 1. Yes" }), "waiting");
  assert.equal(queuePhase({ agentName: "claude", title: "✳ x", screen: "✻ Thinking… (esc to interrupt)" }), "running");
  assert.equal(queuePhase({ agentName: "claude", title: "✳ x", screen: "> " }), "ready");
  // Codex/Grok sem tela: não dá para classificar
  assert.equal(queuePhase({ agentName: "codex", title: "codex" }), "unknown");
  assert.equal(queuePhase({ agentName: "grok", title: "grok", screen: "> pergunte" }), "ready");
  assert.equal(queuePhase({ agentName: "codex", title: "x", screen: "Working (3s • esc to interrupt)" }), "running");
  const now = Date.now();
  assert.equal(queuePhase({ agentName: "codex", title: "codex", screen: "> pronto", hook: { phase: "running", at: now } }), "running");
  assert.equal(queuePhase({ agentName: "codex", title: "codex", screen: "> pronto", hook: { phase: "waiting", at: now } }), "waiting");
  assert.equal(queuePhase({ agentName: "codex", title: "codex", hook: { phase: "ready", at: now } }), "unknown");
  assert.equal(queuePhase({ agentName: "codex", title: "codex", screen: "Do you want to proceed?\n❯ 1. Yes", hook: { phase: "running", at: now } }), "waiting");
});

test("fila: só terminais com agente vão no relatório", () => {
  const p = (id: number, over: Partial<PaneInfo>) => ({ pane_id: id, title: "t", cwd: "/a", ...over }) as PaneInfo;
  const r = queueReports(
    [p(2, { agent_name: "claude", title: "✳ x", kind: "wsl", wsl_distro: "Ubuntu" }), p(1, {}), p(3, { agent: true, agent_name: "codex" })],
    (pane) => pane === 3,
    () => undefined,
  );
  assert.deepEqual(r.map((x) => [x.pane, x.phase, x.tool]), [[2, "ready", "claude"], [3, "waiting", "codex"]]);
  assert.equal(r[0].distro, "Ubuntu");
});

test("fila: atalho, textos e resumo", () => {
  const ev = { key: "Enter", altKey: true, ctrlKey: false, metaKey: false, shiftKey: false };
  assert.equal(isQueueShortcut(ev), true);
  assert.equal(isQueueShortcut({ ...ev, altKey: false }), false);
  assert.equal(isQueueShortcut({ ...ev, shiftKey: true }), false);
  assert.equal(queueText("  oi\n\n"), "  oi");
  assert.equal(queueText("   \n  "), "");
  assert.equal(queueSummary(undefined), "Fila de mensagens vazia");
  const it = { id: "a", text: "x", at: 1 };
  assert.equal(queueSummary({ key: "k", phase: "ready", paused: false, items: [it] }), "1 mensagem na fila");
  assert.equal(queueSummary({ key: "k", phase: "ready", paused: true, items: [it, it] }), "2 mensagens na fila (pausada)");
  assert.equal(phaseLabel("waiting"), "aguardando você");
  assert.equal(phaseLabel("zzz"), "estado desconhecido");
  assert.equal(itemPreview("linha 1\nlinha 2"), "linha 1 …");
  assert.equal(itemPreview("a".repeat(200), 10), "aaaaaaaaa…");
});
