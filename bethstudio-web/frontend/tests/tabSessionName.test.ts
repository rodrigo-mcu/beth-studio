import { test } from "node:test";
import assert from "node:assert/strict";
import { sessionNameLabel, sessionNameSuggestions } from "../src/lib/tabSessionName.ts";
import type { PaneUsage } from "../src/lib/paneUsage.ts";

const agent = (a: string, title?: string, source?: "user" | "ai"): PaneUsage => ({
  pane: 0,
  cpu: 0,
  mem: 0,
  procs: 1,
  agent: { agent: a, name: a, pid: 1, start: 1, side: "windows", cpu: 0, mem: 0, hot: 0, title, title_source: source },
});

const usage: Record<number, PaneUsage> = {
  1: agent("claude", "BETH-STUDIO", "user"),
  2: agent("codex", "Revisar o Studio", "ai"),
  3: agent("cursor", "  beth-studio  "),
  4: agent("claude"),
  5: { pane: 5, cpu: 0, mem: 0, procs: 1 },
};
const get = (p: number) => usage[p];

test("o terminal em foco vem primeiro, sem repetir nome", () => {
  const s = sessionNameSuggestions([1, 2, 3, 4, 5], 2, get, "Aba 1");
  assert.deepEqual(
    s.map((x) => [x.pane, x.agent, x.title, x.source]),
    [
      [2, "Codex", "Revisar o Studio", "ai"],
      [1, "Claude", "BETH-STUDIO", "user"],
    ],
  );
});

test("não sugere o nome que a aba já tem", () => {
  const s = sessionNameSuggestions([1, 2], 1, get, " beth-studio ");
  assert.deepEqual(s.map((x) => x.pane), [2]);
});

test("sem agente com nome: nada", () => {
  assert.deepEqual(sessionNameSuggestions([4, 5, 9], 4, get, ""), []);
  assert.deepEqual(sessionNameSuggestions([], null, get, ""), []);
});

test("foco fora da aba: ordem da aba", () => {
  assert.equal(sessionNameSuggestions([2, 1], 7, get, "")[0].pane, 2);
});

test("texto do menu", () => {
  const [s] = sessionNameSuggestions([1], 1, get, "");
  assert.equal(sessionNameLabel(s), "Usar nome da sessão do Claude (BETH-STUDIO)");
});
