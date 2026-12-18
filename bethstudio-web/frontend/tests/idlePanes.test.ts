import { test } from "node:test";
import assert from "node:assert/strict";
import { defaultSelection, idleFor, idleText, selectionTotals, splitIdle, type IdlePane } from "../src/lib/idlePanes.ts";

const NOW = 1_800_000_000_000;
const H = 3_600_000;
const p = (pane: number, over: Partial<IdlePane>): IdlePane => ({
  pane,
  title: `t${pane}`,
  cwd: "C:\\x",
  kind: "pwsh",
  what: "PowerShell",
  state: "parado",
  since: 0,
  procs: 1,
  consoles: 0,
  mem: 0,
  hibernate: false,
  ...over,
});

const list: IdlePane[] = [
  p(1, { since: NOW - 2 * H, procs: 4, consoles: 1 }),
  p(2, { state: "trabalhando", agent: "claude", what: "Claude", since: NOW - 60_000, procs: 20 }),
  p(3, { since: NOW - 5 * H, procs: 10, consoles: 3, agent: "claude", what: "Claude", hibernate: true }),
  p(4, { since: 0, procs: 2 }),
  p(5, { state: "esperando", agent: "codex", since: NOW - 3 * H, procs: 6 }),
  p(6, { state: "hibernado", agent: "claude", since: NOW - 30 * 60_000, procs: 1 }),
];

test("ordem: parado há mais tempo primeiro, desconhecido depois, trabalhando à parte", () => {
  const { idle, working } = splitIdle(list);
  assert.deepEqual(
    idle.map((x) => x.pane),
    [3, 5, 1, 6, 4],
  );
  assert.deepEqual(
    working.map((x) => x.pane),
    [2],
  );
});

test("o que fechar os selecionados libera", () => {
  const t = selectionTotals(list, new Set([1, 3, 6]));
  assert.deepEqual(t, { count: 3, procs: 15, consoles: 4, agents: 1 });
  assert.deepEqual(selectionTotals(list, new Set()), { count: 0, procs: 0, consoles: 0, agents: 0 });
});

test("seleção inicial: parados há 1 h ou mais, nunca trabalhando nem esperando resposta", () => {
  assert.deepEqual([...defaultSelection(list, NOW)].sort(), [1, 3]);
});

test("textos de tempo", () => {
  assert.equal(idleFor(0, NOW), "");
  assert.equal(idleFor(NOW - 30_000, NOW), "agora");
  assert.equal(idleFor(NOW - 12 * 60_000, NOW), "12 min");
  assert.equal(idleFor(NOW - (2 * H + 5 * 60_000), NOW), "2 h 05");
  assert.equal(idleFor(NOW - 72 * H, NOW), "3 dias");
  assert.equal(idleText(list[0], NOW), "parado há 2 h 00");
  assert.equal(idleText({ ...list[0], at_least: true }, NOW), "parado há pelo menos 2 h 00");
  assert.equal(idleText(list[4], NOW), "esperando sua resposta há 3 h 00");
  assert.equal(idleText(list[1], NOW), "trabalhando");
  assert.equal(idleText(list[3], NOW), "parado");
});
