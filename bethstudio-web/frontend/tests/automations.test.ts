import { test } from "node:test";
import assert from "node:assert/strict";
import { describePrecheck, describeSchedule, formatWhen, newAutomation, resultLabel, validateAutomation } from "../src/lib/automations.ts";

test("agenda em texto", () => {
  assert.equal(describeSchedule({ kind: "every", every_min: 30 }), "A cada 30 min");
  assert.equal(describeSchedule({ kind: "daily", time: "09:00" }), "Todo dia às 09:00");
  assert.equal(describeSchedule({ kind: "weekly", time: "08:30", days: [5, 1] }), "seg, sex às 08:30");
  assert.equal(describeSchedule({ kind: "cron", cron: "*/5 * * * *" }), "Cron */5 * * * *");
});

test("precheck e resultado em texto", () => {
  assert.equal(describePrecheck({ kind: "none" }), "sem checagem");
  assert.match(describePrecheck({ kind: "command", command: "git diff --quiet" }), /código 0/);
  assert.equal(resultLabel({ id: "1", auto_id: "a", name: "x", at: 0, trigger: "perdida", result: "pulada" }), "Pulada (perdida)");
  assert.equal(resultLabel({ id: "1", auto_id: "a", name: "x", at: 0, trigger: "manual", result: "ok" }), "Enviada (manual)");
});

test("data local", () => {
  assert.equal(formatWhen(0), "—");
  const d = new Date(2026, 11, 4, 9, 5);
  assert.equal(formatWhen(Math.floor(d.getTime() / 1000)), "04/12 09:05");
});

test("validação do formulário", () => {
  const a = newAutomation("pwsh");
  assert.match(validateAutomation(a) ?? "", /nome/);
  a.name = "x";
  assert.match(validateAutomation(a) ?? "", /prompt/);
  a.prompt = "oi";
  assert.equal(validateAutomation(a), null);
  a.schedule = { kind: "weekly", time: "09:00", days: [] };
  assert.match(validateAutomation(a) ?? "", /dia da semana/);
  a.schedule = { kind: "cron", cron: "1 2 3" };
  assert.match(validateAutomation(a) ?? "", /5 campos/);
  a.schedule = { kind: "every", every_min: 0 };
  assert.match(validateAutomation(a) ?? "", /minutos/);
  a.schedule = { kind: "daily", time: "09:00" };
  a.precheck = { kind: "command", command: " " };
  assert.match(validateAutomation(a) ?? "", /precheck/);
});

test("nova automação nasce com precheck vazio e sem execução perdida", () => {
  const a = newAutomation("pwsh");
  assert.equal(a.precheck.kind, "none");
  assert.equal(a.catchup_min, 0);
  assert.equal(a.id, "");
});
