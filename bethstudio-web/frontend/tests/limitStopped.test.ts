import { test } from "node:test";
import assert from "node:assert/strict";
import { LIMIT_OLD_STUDIO, fetchLimitAuto, limitError, limitStateText, limitSummary, menuFocusStep, saveLimitAuto, splitLimit, startLimitRun } from "../src/lib/limitStopped.ts";

const api = (answer: unknown, calls: unknown[] = []) => ({
  api: async <T>(path: string, body?: unknown) => {
    calls.push([path, body]);
    return answer as T;
  },
});

test("lista: quem continua, quem fica de fora e os que não pararam", () => {
  const r = splitLimit([
    { pane: 1, name: "a", menu: true },
    { pane: 2, name: "b", menu: false, why: "há texto digitado na caixa do Claude" },
    { pane: 3, name: "c", menu: false, why: "não está parado pelo limite", none: true },
    { pane: 4, name: "d", menu: false, account: true },
  ]);
  assert.deepEqual([r.ready.map((p) => p.pane), r.out.map((p) => p.pane), r.none], [[1, 4], [2], 1]);
});

test("resumo e motivo por terminal", () => {
  const it = (pane: number, state: "espera" | "fazendo" | "ok" | "fora", why?: string) => ({ pane, name: "", state, why });
  assert.equal(limitSummary({ running: true, items: [it(1, "ok"), it(2, "fazendo"), it(3, "espera")] }), "1 de 3 prontos…");
  assert.equal(limitSummary({ running: false, items: [it(1, "ok"), it(2, "ok"), it(3, "fora", "x")] }), "2 de 3 continuaram; 1 ficou de fora.");
  assert.equal(limitSummary({ running: false, items: [it(1, "ok")] }), "1 de 1 continuou.");
  assert.equal(limitStateText(it(1, "fora", "está trabalhando")), "não continuou: está trabalhando");
});

test("Studio antigo sem a rota: aviso claro, e a opção não aparece", async () => {
  assert.equal(limitError(Object.assign(new Error("HTTP 404"), { status: 404 })), LIMIT_OLD_STUDIO);
  assert.equal(limitError(Object.assign(new Error("Já há uma"), { status: 409 })), "Já há uma");
  await assert.rejects(fetchLimitAuto(api({})));
});

test("pedidos: opção e terminais escolhidos", async () => {
  const calls: unknown[] = [];
  assert.equal(await saveLimitAuto(api({ auto_close: true }, calls), true), true);
  await startLimitRun(api({ running: true, items: [] }, calls), [3, 5]);
  assert.deepEqual(calls, [
    ["/api/limite-parados/settings", { auto_close: true }],
    ["/api/limite-parados/run", { panes: [3, 5] }],
  ]);
});

test("menu Ferramentas: setas dão a volta, Home e End, outras teclas passam", () => {
  assert.deepEqual([menuFocusStep("ArrowDown", 0, 3), menuFocusStep("ArrowDown", 2, 3), menuFocusStep("ArrowUp", 0, 3), menuFocusStep("ArrowUp", -1, 3)], [1, 0, 2, 2]);
  assert.deepEqual([menuFocusStep("Home", 2, 3), menuFocusStep("End", 0, 3), menuFocusStep("a", 0, 3), menuFocusStep("ArrowDown", 0, 0)], [0, 2, null, null]);
});
