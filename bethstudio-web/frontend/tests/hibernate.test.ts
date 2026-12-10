import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  claudeInputText,
  HIB_EMPTY,
  hibBlockLines,
  hibIsFailure,
  hibReports,
  hibScreenIdle,
  hibScreenPlain,
  hibStripText,
} from "../src/lib/hibernate.ts";
import type { PaneInfo } from "../src/lib/types.ts";

const RULE = "─".repeat(60);
const screen = (input: string, footer = "  ? for shortcuts", above = "● Pronto, terminei.") =>
  [above, "", RULE, input, RULE, footer].join("\n");

test("hibernar: caixa vazia e rodapé calmo = parado", () => {
  assert.equal(hibScreenIdle(screen("> ")), true);
  assert.equal(hibScreenIdle(screen("❯ ")), true);
  assert.equal(hibScreenIdle(screen("> ", "  ⏵⏵ bypass permissions on (shift+tab to cycle)")), true);
  // sugestão da caixa vazia
  assert.equal(hibScreenIdle(screen('> Try "refactor foo.ts"')), true);
  // caixa antiga com bordas laterais
  assert.equal(hibScreenIdle(["ok", "╭" + "─".repeat(40) + "╮", "│ >                                      │", "╰" + "─".repeat(40) + "╯", "  ? for shortcuts"].join("\n")), true);
});

test("hibernar: texto digitado na caixa não hiberna", () => {
  assert.equal(hibScreenIdle(screen("> me explica isso")), false);
  assert.equal(claudeInputText(screen("> me explica isso"))?.text, "me explica isso");
  // continuação na linha de baixo
  const multi = ["ok", RULE, "> ", "  segunda linha", RULE, "  ? for shortcuts"].join("\n");
  assert.equal(hibScreenIdle(multi), false);
});

test("hibernar: tarefa em segundo plano, turno rodando ou pedido = não", () => {
  assert.equal(hibScreenIdle(screen("> ", "  1 background task · ? for help")), false);
  assert.equal(hibScreenIdle(screen("> ", "  2 shells running")), false);
  assert.equal(hibScreenIdle(screen("> ", "  ? for shortcuts", "✻ Thinking… (esc to interrupt)")), false);
  assert.equal(hibScreenIdle("Do you want to proceed?\n ❯ 1. Yes\n 2. No"), false);
});

test("hibernar: sem tela, sem caixa ou citação na conversa = dúvida", () => {
  assert.equal(hibScreenIdle(undefined), false);
  assert.equal(hibScreenIdle("PS C:\\proj> "), false);
  // "> citação" sem a borda em cima não é a caixa
  assert.equal(claudeInputText("texto\n> citação\nmais"), null);
  // borda de cima sem a de baixo
  assert.equal(claudeInputText(["ok", RULE, "> "].join("\n")), null);
});

test("hibernar: relatório só de terminais com Claude", () => {
  const panes = [
    { pane_id: 3, title: "✳ Claude", agent_name: "claude" },
    { pane_id: 4, title: "codex", agent_name: "codex" },
    { pane_id: 5, title: "pwsh" },
    { pane_id: 1, title: "⠋ Claude", agent_name: "claude" },
  ] as PaneInfo[];
  const screens: Record<number, string> = { 3: screen("> "), 1: screen("> ") };
  const r = hibReports(panes, (p) => screens[p]);
  assert.deepEqual(r, [
    { pane: 1, phase: "running", idle: false, screen: true },
    { pane: 3, phase: "ready", idle: true, screen: true },
  ]);
  // pedido de permissão na tela: a caixa some
  assert.equal(hibReports(panes, (p) => (p === 3 ? "Do you want to proceed?\n ❯ 1. Yes" : screens[p]))[1].idle, false);
  // sem a tela à vista: "ready" do Claude, mas sem confirmação
  assert.equal(hibReports(panes, () => undefined)[1].idle, false);
});

// Os mesmos casos valem no Go (hibernate_screen_test.go): o Studio lê sozinho a tela dos
// terminais que a janela não observa, com o mesmo critério.
test("hibernar: paridade com o Go (texto da ponte, com cores)", () => {
  const cases = JSON.parse(readFileSync(new URL("./fixtures/hib_screens.json", import.meta.url), "utf8")) as {
    name: string;
    screen: string;
    idle: boolean;
  }[];
  assert.ok(cases.length > 10);
  for (const c of cases) assert.equal(hibScreenIdle(hibScreenPlain(c.screen)), c.idle, c.name);
});

test("hibernar: relatório tira as cores e diz se tinha a tela", () => {
  const panes = [{ pane_id: 3, title: "✳ Claude", agent_name: "claude" }] as PaneInfo[];
  const colored = "\x1b[0m\x1b[38;2;1;2;3m" + screen("> ").split("\n").join("\x1b[0m\r\n\x1b[38;2;1;2;3m");
  assert.deepEqual(hibReports(panes, () => colored), [{ pane: 3, phase: "ready", idle: true, screen: true }]);
  assert.deepEqual(hibReports(panes, () => undefined), [{ pane: 3, phase: "ready", idle: false, screen: false }]);
});

test("hibernar: textos da faixa", () => {
  const now = 1_000_000_000;
  assert.equal(hibStripText(undefined), null);
  assert.equal(hibStripText({ state: "hibernado", since: now - 10_000 }, now), "Hibernado — volta ao abrir");
  assert.equal(hibStripText({ state: "hibernado", since: now - 42 * 60000 }, now), "Hibernado há 42 min — volta ao abrir");
  assert.match(hibStripText({ state: "voltando", since: now }, now) ?? "", /Voltando/);
  assert.match(hibStripText({ state: "nao_voltou", since: now, note: "x" }, now) ?? "", /não voltou: x/);
  assert.equal(hibIsFailure({ state: "nao_hibernou", since: now }), true);
  assert.equal(hibIsFailure({ state: "hibernado", since: now }), false);
});

test("hibernar: resumo dos bloqueios para Configurações", () => {
  assert.deepEqual(hibBlockLines(HIB_EMPTY), []);
  const v = {
    ...HIB_EMPTY,
    settings: { on: true },
    blocks: { "na tela": 3, "filhos ativos": 12, "a janela não relatou": 3 },
    diag: {
      terminals: 40,
      agents: 38,
      ok: 0,
      counting: 0,
      oldest_min: 0,
      in_hibernation: 0,
      report_age_s: 2,
      proc_age_s: 9,
      kids: { bash: 5, node: 8 },
      deep: { "conversa gravada há pouco": 1 },
    },
  };
  assert.deepEqual(hibBlockLines(v), [
    { reason: "filhos ativos", n: 12, detail: "node 8 · bash 5" },
    { reason: "a janela não relatou", n: 3 },
    { reason: "na tela", n: 3 },
    { reason: "conversa gravada há pouco", n: 1, detail: "na conferência da conversa gravada" },
  ]);
  // desligada: nada
  assert.deepEqual(hibBlockLines({ ...v, settings: { on: false } }), []);
});
