import { test } from "node:test";
import assert from "node:assert/strict";
import {
  applyPoll,
  chatEnterDelayMs,
  chatShortcutDefault,
  cycleMode,
  effectiveMode,
  EMPTY_CHAT,
  EMPTY_CHAT_STATE,
  isSlashCommand,
  needsTerminal,
  pollDelayMs,
  resendable,
  stateMessage,
  toggleMode,
  toolsSummary,
  toolTitle,
  wantsReader,
  type ChatItem,
  type ChatPoll,
  type ChatState,
} from "../src/lib/chat.ts";
import { shortcutCatalog } from "../src/lib/shortcut.ts";

const item = (id: string, seq: number, over: Partial<ChatItem> = {}): ChatItem => ({ id, seq, kind: "user", text: id, rev: 1, ...over });
const poll = (over: Partial<ChatPoll>): ChatPoll => ({
  state: "ok",
  session: "s1",
  epoch: 1,
  rev: 1,
  reset: false,
  items: [],
  has_older: false,
  stats: { lines: 0, skipped: 0, read_kb: 0 },
  ...over,
});

test("chat: o padrão é só terminal, sem escolha nem sessão", () => {
  assert.equal(EMPTY_CHAT_STATE.default, "terminal");
  assert.equal(effectiveMode(EMPTY_CHAT_STATE, 3), "terminal");
  assert.equal(wantsReader("terminal"), false);
  assert.equal(wantsReader("chat"), true);
  assert.equal(wantsReader("both"), true);
});

test("chat: visão efetiva pelo padrão e pelo override, só com sessão gravada", () => {
  const st: ChatState = { default: "chat", internal: false, max_readers: 6, panes: { "2": { session: "a", view: "" }, "4": { session: "b", view: "terminal" } } };
  assert.equal(effectiveMode(st, 2), "chat");
  assert.equal(effectiveMode(st, 4), "terminal");
  assert.equal(effectiveMode(st, 9), "terminal"); // sem sessão: nunca chat
  assert.equal(effectiveMode({ ...st, default: "lixo" }, 2), "terminal");
});

test("chat: botão cicla os três modos e o atalho alterna terminal e chat", () => {
  assert.equal(cycleMode("terminal"), "chat");
  assert.equal(cycleMode("chat"), "both");
  assert.equal(cycleMode("both"), "terminal");
  assert.equal(toggleMode("terminal"), "chat");
  assert.equal(toggleMode("chat"), "terminal");
  assert.equal(toggleMode("both"), "terminal");
});

test("chat: o atalho está no catálogo, diferente dos outros", () => {
  const cat = shortcutCatalog();
  const mine = cat.find((s) => s.id === "chat_toggle");
  assert.ok(mine);
  assert.equal(chatShortcutDefault(false), "ctrl+shift+k");
  assert.equal(chatShortcutDefault(true), "meta+shift+k");
  const defs = cat.map((s) => s.def());
  assert.equal(new Set(defs).size, defs.length);
});

test("chat: poll inicial substitui, poll seguinte junta por id e ordena por seq", () => {
  let m = applyPoll(EMPTY_CHAT, poll({ reset: true, rev: 2, items: [item("b", 20), item("a", 10)] }));
  assert.deepEqual(m.items.map((i) => i.id), ["a", "b"]);
  m = applyPoll(m, poll({ rev: 3, items: [item("b", 20, { text: "b2", rev: 3 }), item("c", 30)] }));
  assert.deepEqual(m.items.map((i) => [i.id, i.text]), [["a", "a"], ["b", "b2"], ["c", "c"]]);
  assert.equal(m.rev, 3);
  // sem novidade: a mesma lista (sem redesenhar)
  const same = applyPoll(m, poll({ rev: 3 }));
  assert.equal(same.items, m.items);
});

test("chat: páginas antigas entram antes pela ordem do seq", () => {
  let m = applyPoll(EMPTY_CHAT, poll({ reset: true, items: [item("z", 500)] }));
  m = applyPoll(m, poll({ reset: true, items: [item("x", 100), item("y", 200), item("z", 500)], has_older: true }));
  assert.deepEqual(m.items.map((i) => i.id), ["x", "y", "z"]);
  assert.equal(m.hasOlder, true);
});

test("chat: troca de sessão zera a lista e avisa", () => {
  let m = applyPoll(EMPTY_CHAT, poll({ reset: true, session: "s1", items: [item("a", 1)] }));
  assert.equal(m.switched, false);
  m = applyPoll(m, poll({ reset: true, session: "s2", items: [item("n", 1)] }));
  assert.equal(m.switched, true);
  assert.deepEqual(m.items.map((i) => i.id), ["n"]);
});

test("chat: estado diferente de ok mantém as mensagens e mostra o motivo", () => {
  let m = applyPoll(EMPTY_CHAT, poll({ reset: true, items: [item("a", 1)] }));
  m = applyPoll(m, poll({ state: "wsl_parada", items: [] }));
  assert.equal(m.state, "wsl_parada");
  assert.equal(m.items.length, 1);
  assert.match(stateMessage("wsl_parada"), /WSL/);
  assert.match(stateMessage("sem_sessao"), /Retomar/);
  assert.match(stateMessage("limite"), /6/);
});

test("chat: mensagens distinguem arquivo ainda não gravado, sessão sem terminal e sessão trocada", () => {
  const nofile = stateMessage("sem_arquivo");
  assert.match(nofile, /primeira mensagem/);
  assert.match(nofile, /Tentando de novo/);
  const semTerm = stateMessage("sem_terminal");
  assert.match(semTerm, /sem terminal|fora (deste|do) terminal|segundo plano/i);
  assert.match(semTerm, /--resume|Retomar|nova sessão/i);
  const trocada = stateMessage("sessao_trocada");
  assert.match(trocada, /outra sessão/);
  assert.match(trocada, /--resume|mensagem/);
  assert.notEqual(nofile, semTerm);
  assert.notEqual(semTerm, trocada);
  assert.notEqual(stateMessage("sem_sessao"), semTerm);
});

test("chat: ritmo da consulta (ocupado rápido, pronto devagar, oculto quase nada)", () => {
  const ok = { ...EMPTY_CHAT, state: "ok" };
  assert.equal(pollDelayMs({ ...ok, phase: "busy" }, false), 700);
  assert.equal(pollDelayMs({ ...ok, phase: "ready" }, false), 2000);
  assert.equal(pollDelayMs(ok, true), 5000);
  assert.equal(pollDelayMs({ ...ok, state: "sem_arquivo" }, false), 3000);
  assert.equal(pollDelayMs({ ...ok, state: "sessao_trocada" }, false), 3000);
});

test("chat: faixa 'espera uma resposta no terminal'", () => {
  assert.equal(needsTerminal(true, false), true);
  assert.equal(needsTerminal(false, true), true);
  assert.equal(needsTerminal(false, false), false);
});

test("chat: ferramentas, reenvio e comandos de barra", () => {
  assert.equal(toolTitle({ kind: "tool", tool: "Bash", brief: "ls -la" }), "Bash: ls -la");
  assert.equal(toolTitle({ kind: "tool" }), "ferramenta");
  assert.equal(
    toolsSummary([
      { kind: "tool", tool: "Read" },
      { kind: "text", text: "x" },
      { kind: "tool", tool: "Read" },
      { kind: "tool", tool: "Bash" },
    ]),
    "Read ×2, Bash",
  );
  assert.equal(resendable(item("a", 1, { text: "faz isso" })), true);
  assert.equal(resendable(item("a", 1, { text: "[imagem]" })), false);
  assert.equal(resendable(item("a", 1, { kind: "assistant", text: "oi" })), false);
  assert.equal(isSlashCommand("/model"), true);
  assert.equal(isSlashCommand("  /clear"), true);
  assert.equal(isSlashCommand("caminho/de/arquivo"), false);
  assert.equal(chatEnterDelayMs("curto"), 400);
  assert.equal(chatEnterDelayMs("x".repeat(100000)), 1500);
});

import { composerKeyAction, insertNewline, parseChatWidth, applyPoll as _apply, EMPTY_CHAT as _E } from "../src/lib/chat.ts";
test("composerKeyAction: Enter envia; Alt/Ctrl quebram; composição e Shift não enviam", () => {
  const k = { key: "Enter", shiftKey: false, altKey: false, ctrlKey: false };
  assert.equal(composerKeyAction(k), "send");
  assert.equal(composerKeyAction({ ...k, altKey: true }), "newline");
  assert.equal(composerKeyAction({ ...k, ctrlKey: true }), "newline");
  assert.equal(composerKeyAction({ ...k, shiftKey: true }), "none");
  assert.equal(composerKeyAction({ ...k, isComposing: true }), "none");
  assert.equal(composerKeyAction({ ...k, key: "a" }), "none");
});
test("insertNewline na posição do cursor e sobre a seleção", () => {
  assert.deepEqual(insertNewline("abcd", 2, 2), { value: "ab\ncd", cursor: 3 });
  assert.deepEqual(insertNewline("abcd", 1, 3), { value: "a\nd", cursor: 2 });
});
test("parseChatWidth: padrão larga", () => {
  assert.equal(parseChatWidth(null), "wide");
  assert.equal(parseChatWidth("full"), "full");
  assert.equal(parseChatWidth("comfort"), "comfort");
  assert.equal(parseChatWidth("x"), "wide");
});
test("applyPoll sem mudança devolve o mesmo modelo", () => {
  const m = _apply(_E, { state: "ok", session: "s", epoch: 1, rev: 3, items: [], reset: true, has_older: false, phase: "idle" } as never);
  const again = _apply(m, { state: "ok", session: "s", epoch: 1, rev: 3, items: [], has_older: false, phase: "idle" } as never);
  assert.equal(again, m);
});

test("applyPoll: a fila muda sem mudar a revisão e, igual, não redesenha", () => {
  const m = applyPoll(EMPTY_CHAT, poll({ reset: true, items: [item("a", 1)] }));
  assert.deepEqual(m.queued, []); // exe antigo: sem o campo
  const q = applyPoll(m, poll({ queued: [{ id: "q9", text: "espera" }] }));
  assert.equal(q.queued.length, 1);
  assert.equal(applyPoll(q, poll({ queued: [{ id: "q9", text: "espera" }] })), q);
  assert.deepEqual(applyPoll(q, poll({})).queued, []);
});

test("chat: Codex e OpenCode: conversa nova ou incerta tira a de antes da tela; erro passageiro não", () => {
  const cheio = applyPoll(EMPTY_CHAT, poll({ agent: "codex", session: "a", reset: true, items: [item("m1", 1)], usage: { tokens: 10, limit: 100 } }));
  assert.equal(cheio.agent, "codex");
  assert.equal(cheio.usage?.limit, 100);
  const erro = applyPoll(cheio, poll({ agent: "codex", state: "erro", session: undefined }));
  assert.equal(erro.items.length, 1);
  const nova = applyPoll(cheio, poll({ agent: "codex", state: "sem_arquivo", session: "b" }));
  assert.deepEqual([nova.items.length, nova.session, nova.rev, nova.switched, nova.usage], [0, "b", 0, true, null]);
  // o Claude segue como era
  const claude = applyPoll(applyPoll(EMPTY_CHAT, poll({ items: [item("m1", 1)] })), poll({ state: "sem_arquivo" }));
  assert.equal(claude.items.length, 1);
  assert.equal(claude.agent, "");
});

test("chat: textos de estado dizem o nome do agente e não falam do Claude", () => {
  for (const s of ["sem_sessao", "sem_arquivo", "sessao_ambigua", "erro"]) {
    assert.match(stateMessage(s, "codex"), /Codex/);
    assert.doesNotMatch(stateMessage(s, "opencode"), /Claude/);
  }
  assert.match(stateMessage("sem_arquivo"), /Claude/);
});
