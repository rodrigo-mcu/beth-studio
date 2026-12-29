import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { askable, choosable, failText, firstText, nobodyText, listText, move, pickRoute, speedText, statusText, type RouterModel } from "../src/lib/claudeRouter.ts";

const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");

test("Router: escolher quem atende põe no topo e mantém a ordem dos outros", () => {
  const m: RouterModel = { id: "m", name: "M", now: "a", routes: [{ provider: "a", model: "1" }, { provider: "b", model: "2" }, { provider: "c", model: "3", off: true }] };
  assert.deepEqual(pickRoute(m, "c").routes.map((r) => [r.provider, !!r.off]), [["c", false], ["a", false], ["b", false]]);
  assert.equal(pickRoute(m, "x"), m);
  assert.deepEqual(m.routes.map((r) => r.provider), ["a", "b", "c"]);
  assert.deepEqual(move([1, 2, 3], 2, -1), [1, 3, 2]);
  assert.deepEqual(move([1, 2], 0, -1), [1, 2]);
});

test("Router: situação e números", () => {
  assert.equal(statusText({ running: true, active: 0 }).text, "Funcionando");
  assert.equal(statusText({ running: true, active: 2 }).text, "Funcionando · 2 pedidos em andamento");
  assert.deepEqual(statusText({ running: false, active: 0, error: "caiu" }), { tone: "bad", text: "Caiu" });
  assert.equal(statusText({ running: false, active: 0 }).tone, "wait");
  const s = { requests: 9, failures: 1, first_ms: 840, first_n: 8, tps: 61.44, tps_n: 7 };
  assert.equal(firstText(s), "0,8 s (8)");
  assert.equal(speedText(s), "61,4 (7)");
  assert.equal(speedText({ ...s, tps_n: 0 }), "–");
  assert.equal(listText({ at: 1, models: [{ id: "a" }] }, () => "há 5 min"), "1 modelo · lida há 5 min");
  assert.equal(listText({ no_key: true, models: null }, () => ""), "sem chave");
  assert.equal(listText(undefined, () => ""), "ainda não lida");
});

test("Router: todo motivo de falha do Go tem texto", () => {
  const go = read("../../claude_studio_net.go") + read("../../claude_router_stats.go");
  const codes = [...go.matchAll(/return "([a-z_]+)", (?:"|fmt)|rtrWhy\w+\s*= "([a-z]+)"/g)].map((m) => m[1] ?? m[2]).filter((c) => !["ok", "cancelada", "ninguem"].includes(c));
  assert.ok(codes.includes("sem_credito") && codes.includes("rede"));
  for (const c of codes) assert.notEqual(failText(c), "erro", c);
});

test("Router: desligado por padrão e com um só ponto de entrada na seção", () => {
  assert.equal(read("../src/components/ClaudeStudioSection.tsx").split("<ClaudeStudioRouter").length, 2);
  assert.match(read("../../claude_router.go"), /On\s+bool `json:"on"`/);
});

test("Router: tela sem ruído (sugestão sem chave, modelo escondido, por que ninguém atende)", () => {
  const lists = { a: { models: [] }, b: { models: null, no_key: true } };
  const g = (provider: string) => ({ model: "m", provider, name: "x" });
  assert.deepEqual(askable({ suggestions: [g("a"), g("b")], lists }), [g("a")]);
  const m = (id: string, hidden?: boolean): RouterModel => ({ id, name: id, hidden, now: "", routes: [{ provider: "b", model: id }] });
  assert.deepEqual(choosable([m("1"), m("2", true), m("3", true)], "3").map((x) => x.id), ["1", "3"]);
  assert.match(nobodyText(m("1"), lists, () => "Delta"), /falta a chave de Delta/);
  assert.match(nobodyText({ ...m("1"), routes: [{ provider: "a", model: "1", off: true }] }, lists, () => "A"), /desligado neste modelo/);
  assert.equal(statusText({ running: false, active: 0, error: "o Router parou" }).text, "O Router parou");
});
