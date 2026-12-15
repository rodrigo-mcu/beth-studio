import { test } from "node:test";
import assert from "node:assert/strict";
import { coresText, hogWhere, orphanText, stormText, type CpuHog } from "../src/lib/cpuHogs.ts";

const base: CpuHog = { id: "x", side: "windows", pid: 1, name: "wsl", cpu: 2, since: 0, mem: 0, started: 0 };

test("núcleos", () => {
  assert.equal(coresText(2), "2,0 núcleos");
  assert.equal(coresText(1.2), "1,2 núcleo");
});

test("de onde veio", () => {
  assert.equal(hogWhere({ ...base, pane: 3, title: "M2989-AJUSTES" }), "terminal M2989-AJUSTES");
  assert.equal(hogWhere({ ...base, pane: 3 }), "terminal 3");
  assert.equal(hogWhere({ ...base, side: "wsl", distro: "Ubuntu" }), "WSL Ubuntu");
  assert.equal(hogWhere(base), "Windows");
});

test("muitas cópias do mesmo programa", () => {
  const storm: CpuHog = { ...base, kind: "storm", pid: 0, cpu: 0, name: "chatagentes.test", count: 45, new: 30, owner: "agente claude" };
  assert.equal(stormText(storm), "45 cópias de chatagentes.test (agente claude), 30 abertas nos últimos 2 min");
  assert.equal(stormText({ ...storm, owner: undefined, side: "wsl", distro: "Ubuntu", new: undefined }), "45 cópias de chatagentes.test (WSL Ubuntu), abertas nos últimos 2 min");
});

test("órfãos do mesmo comando acumulando", () => {
  const o: CpuHog = { ...base, kind: "orphans", pid: 0, cpu: 0, name: "powershell", label: "powershell wsl-clip-image.ps1", count: 86, mem: 86 * 72 * 2 ** 20 };
  assert.equal(orphanText(o), "86 cópias órfãs de powershell wsl-clip-image.ps1 (quem abriu já saiu), 6,0 GB");
  assert.equal(orphanText({ ...o, label: undefined, count: 5, mem: 2 ** 30 }), "5 cópias órfãs de powershell (quem abriu já saiu), 1,0 GB");
});
