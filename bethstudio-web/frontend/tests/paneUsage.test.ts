import { test } from "node:test";
import assert from "node:assert/strict";
import { cpuText, isHeavy, memText, usageTooltip, type PaneUsage } from "../src/lib/paneUsage.ts";

const u: PaneUsage = {
  pane: 3,
  cpu: 112.4,
  mem: 610 * 2 ** 20,
  procs: 7,
  top: [
    { name: "claude", cpu: 105, mem: 530 * 2 ** 20 },
    { name: "node", cpu: 6, mem: 60 * 2 ** 20, count: 2 },
  ],
  agent: { agent: "claude", name: "claude", pid: 9, start: 1, side: "windows", cpu: 105, mem: 530 * 2 ** 20, hot: 2, session: "abc-12345678", resume: true },
  hot_cpu: true,
};

test("textos", () => {
  assert.equal(memText(530 * 2 ** 20), "530 MB");
  assert.equal(memText(1.25 * 2 ** 30), "1,3 GB");
  assert.equal(cpuText(105.4), "105%");
});

test("tooltip com o agente e o total", () => {
  const t = usageTooltip(u, false);
  assert.ok(t.startsWith("claude.exe: 105% CPU, 530 MB · total do terminal: 112%, 610 MB (7 processos)"), t);
  assert.ok(t.includes("node.exe (2): 6%, 60 MB"), t);
  assert.ok(!t.includes("está pesado"));
  assert.ok(usageTooltip(u, true).includes("Reiniciar sessão"));
  const wsl: PaneUsage = { ...u, agent: { ...u.agent!, side: "wsl", resume: false } };
  assert.ok(usageTooltip(wsl, false).startsWith("claude: 105%"));
  assert.ok(usageTooltip(wsl, true).includes("não sabe retomar"));
});

test("pesado: CPU só com o agente ocioso; memória sempre", () => {
  assert.equal(isHeavy(u, false), true);
  assert.equal(isHeavy(u, true), false);
  assert.equal(isHeavy({ ...u, hot_cpu: false, heavy_mem: true }, true), true);
  assert.equal(isHeavy({ ...u, agent: undefined }, false), false);
  assert.equal(isHeavy(undefined, false), false);
});

test("conversa grande: texto, tooltip e handoff só com Claude de sessão conhecida", async () => {
  const { bigSessionText, canHandoff, handoffNext, isBigSession } = await import("../src/lib/paneUsage.ts");
  const big: PaneUsage = {
    ...u,
    hot_cpu: false,
    big_session: true,
    agent: { ...u.agent!, session_bytes: 1.4 * 2 ** 30, compacts: 54, compacts_known: true },
  };
  assert.equal(bigSessionText(big.agent!), "Conversa grande (1,4 GB, 54 compactações)");
  assert.equal(bigSessionText({ ...big.agent!, compacts_known: false }), "Conversa grande (1,4 GB)");
  assert.equal(bigSessionText({ ...big.agent!, compacts: 1 }), "Conversa grande (1,4 GB, 1 compactação)");
  const t = usageTooltip(big, false);
  assert.ok(t.includes("Conversa grande (1,4 GB, 54 compactações). Retomar fica pesado; prefira uma sessão nova com handoff."), t);
  assert.equal(isBigSession(big), true);
  assert.equal(isHeavy(big, false), false, "grande não é o mesmo que pesado");
  assert.equal(canHandoff(big), true);
  const codex: PaneUsage = { ...big, agent: { ...big.agent!, agent: "codex" } };
  assert.equal(canHandoff(codex), false);
  assert.equal(isBigSession(codex), false);
  assert.ok(!usageTooltip(codex, false).includes("handoff"));
  assert.equal(canHandoff({ ...big, agent: { ...big.agent!, resume: false } }), false);
  assert.equal(isBigSession({ ...big, big_session: false }), false);

  assert.equal(handoffNext({ ok: true, done: false }), "wait");
  assert.equal(handoffNext({ ok: true, done: true, checkable: true, written: true }), "continue");
  assert.equal(handoffNext({ ok: true, done: true, checkable: true, written: false }), "missing");
  assert.equal(handoffNext({ ok: true, done: true, checkable: false }), "continue");
});
