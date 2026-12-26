import { test } from "node:test";
import assert from "node:assert/strict";
import type { CpuHog } from "../src/lib/cpuHogs.ts";
import { HIDE_MS, hideAlerts, isHidden, parseAlertPref, phoneHogs } from "../src/lib/hiddenAlerts.ts";

const hog = (o: Partial<CpuHog>): CpuHog => ({ id: "x", side: "wsl", distro: "Debian", pid: 1, name: "asan", cpu: 0, since: 0, mem: 0, started: 1, kind: "storm", ...o });
const none = parseAlertPref(null);

test("esconde o mesmo programa por 12 h, mesmo com outras cópias", () => {
  const p = hideAlerts(none, [hog({})], 1000);
  assert.deepEqual(isHidden(p, hog({ id: "y", pid: 99, count: 40 }), 1000 + HIDE_MS - 1), true);
  assert.deepEqual(isHidden(p, hog({}), 1000 + HIDE_MS), false);
});
test("outro programa, outro tipo e outra fuga de memória continuam avisando", () => {
  const p = hideAlerts(none, [hog({}), hog({ kind: "mem", name: "node", pid: 5 })], 0);
  assert.deepEqual(isHidden(p, hog({ name: "tsan" }), 1), false);
  assert.deepEqual(isHidden(p, hog({ kind: "orphans" }), 1), false);
  assert.deepEqual(isHidden(p, hog({ kind: "mem", name: "node", pid: 5 }), 1), true);
  assert.deepEqual(isHidden(p, hog({ kind: "mem", name: "node", pid: 6 }), 1), false);
});
test("desligado no menu esconde todos", () => {
  assert.deepEqual(isHidden({ off: true, until: {} }, hog({ name: "novo" }), 1), true);
});
test("lê o que foi salvo, descarta lixo e limpa os vencidos", () => {
  const p = hideAlerts(none, [hog({})], 0);
  assert.deepEqual(parseAlertPref(JSON.stringify(p)), p);
  assert.deepEqual(parseAlertPref("{quebrado"), none);
  assert.deepEqual(parseAlertPref('{"until":{"a":"x"}}'), none);
  assert.equal(Object.keys(hideAlerts(p, [hog({ name: "tsan" })], HIDE_MS + 1).until).length, 1);
});
test("não mostra consumo de CPU nem o próprio Studio", () => {
  assert.equal(phoneHogs([hog({ kind: undefined }), hog({ name: "bethstudio-web.exe" }), hog({})]).length, 1);
});
