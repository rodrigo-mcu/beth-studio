import { test } from "node:test";
import assert from "node:assert/strict";
import { claudeIconClickable, claudePaneOfTab, cleanSessionName, renameNotice, renameTooltip, sessionNameForTab, RENAME_TIP } from "../src/lib/sessionRename.ts";
import type { PaneUsage } from "../src/lib/paneUsage.ts";

const u = (agent?: string): PaneUsage => ({
  pane: 0,
  cpu: 0,
  mem: 0,
  procs: 1,
  agent: agent ? { agent, name: agent, pid: 1, start: 1, side: "windows", cpu: 0, mem: 0, hot: 0 } : undefined,
});

test("sem o símbolo de atividade do título", () => {
  assert.equal(cleanSessionName("✳ BETH-STUDIO"), "BETH-STUDIO");
  assert.equal(cleanSessionName("◐  MOBI   SERVER "), "MOBI SERVER");
  assert.equal(cleanSessionName("x".repeat(80)).length, 60);
});

test("nome da aba primeiro, depois o do terminal, o perdido e o rótulo", () => {
  assert.equal(sessionNameForTab("BETH-STUDIO", "outro", "perdido", "✳ rótulo"), "BETH-STUDIO");
  assert.equal(sessionNameForTab("", "PESSOAL", "ATENDIMENTO-PESSOAL", "✳ x"), "PESSOAL");
  assert.equal(sessionNameForTab(undefined, "", "ATENDIMENTO-PESSOAL", "✳ x"), "ATENDIMENTO-PESSOAL");
  assert.equal(sessionNameForTab("", "", undefined, "◑ RXPPRO"), "RXPPRO");
});

test("o terminal com Claude, o em foco primeiro", () => {
  const usage: Record<number, PaneUsage> = { 1: u("codex"), 2: u("claude"), 3: u("claude"), 4: u() };
  const get = (p: number) => usage[p];
  assert.equal(claudePaneOfTab([1, 2, 3], null, get), 2);
  assert.equal(claudePaneOfTab([1, 2, 3], 3, get), 3);
  assert.equal(claudePaneOfTab([1, 4], 1, get), null);
});

test("ícone do Claude só renomeia na aba ativa; na inativa o clique troca de aba", () => {
  assert.equal(claudeIconClickable(true, "claude", true), true);
  assert.equal(claudeIconClickable(false, "claude", true), false);
  assert.equal(claudeIconClickable(true, "codex", true), false);
  assert.equal(claudeIconClickable(true, "claude", false), false);
});

test("dica e aviso", () => {
  assert.equal(renameTooltip(), RENAME_TIP);
  assert.match(renameTooltip("BETH-STUDIO"), /perdeu o nome "BETH-STUDIO"/);
  assert.equal(renameNotice({ ok: false, busy: true }), "O Claude está ocupado — tente quando ele parar");
  assert.equal(renameNotice({ ok: true, name: "ERP" }), 'Sessão do Claude renomeada para "ERP"');
  assert.equal(renameNotice({ ok: false, error: "x" }), "x");
});
