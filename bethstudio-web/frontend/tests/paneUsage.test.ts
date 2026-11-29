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
