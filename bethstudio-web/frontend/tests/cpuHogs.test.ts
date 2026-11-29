import { test } from "node:test";
import assert from "node:assert/strict";
import { coresText, hogWhere, type CpuHog } from "../src/lib/cpuHogs.ts";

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
