import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { AUTO_OPTIONS, FIT_OPTIONS, LOOP_OPTIONS, askText, restText, restsOf, setAuto, untilText, whyNobody, askable, choosable, failText, nobodyText, listText, move, pickRoute, sideText, statusText, type RouterModel } from "../src/lib/claudeRouter.ts";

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
  assert.equal(listText({ at: 1, models: [{ id: "a" }] }, () => "há 5 min"), "1 modelo · lida há 5 min");
  assert.equal(listText({ no_key: true, models: null }, () => ""), "sem chave");
  assert.equal(listText(undefined, () => ""), "ainda não lida");
});

test("Router: cada lado diz se está passando por ele", () => {
  const now = 100_000;
  assert.equal(sideText({ on: true, last_at: now - 60 }, now), "Passando pelo Router, último pedido há 60 s");
  assert.equal(sideText({ on: true }, now), "Ligado, nenhum pedido ainda");
  assert.match(sideText({ on: true, old: true }, now), /desde a atualização/);
  assert.equal(sideText({ on: true, error: "Falta permitir", last_at: now }, now), "Falta permitir");
  assert.equal(sideText({ on: false }, now), "Preparando…");
  assert.match(sideText({ on: true, last_at: now - 600, shared: "wsl" }, now), /do WSL há 10 min, sem dizer de qual distro/);
  assert.match(sideText({ on: true, last_at: now, shared: "windows+wsl" }, now), /rede espelhada/);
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

test("Router: opções da troca automática iguais às do Go, com o padrão primeiro", () => {
  const go = read("../../claude_router_auto.go");
  const consts = new Map([...go.matchAll(/^\t(rtr\w+)\s*= "([a-z]+)"/gm)].map((m) => [m[1], m[2]]));
  const field = { credit: "Credit", limit: "Limit", nobody: "Nobody", back: "Back" };
  const defaults = go.match(/a := rtrAuto\{(.*)\}/)![1];
  for (const o of AUTO_OPTIONS) {
    const def = defaults.match(new RegExp(`${field[o.key]}: (\\w+)`))![1];
    assert.equal(o.choices[0].value, consts.get(def), o.key);
    const ok = go.match(new RegExp(`\\{a\\.${field[o.key]}, \\[\\]string\\{"", ([^}]*)\\}`))![1].split(", ").map((x) => consts.get(x));
    assert.deepEqual(o.choices.map((c) => c.value).sort(), ok.sort(), o.key);
  }
  assert.deepEqual(setAuto({ nobody: "outro", other: "x", credit: "parar" }, "nobody", "parar"), { nobody: "parar", credit: "parar" });
  assert.deepEqual(setAuto({}, "other", "x"), { nobody: "outro", other: "x" });
  assert.deepEqual(setAuto({ credit: "parar" }, "credit", ""), {});
});

test("Router: conversa grande demais com as opções do Go, o padrão primeiro", () => {
  const go = read("../../claude_router_fit.go");
  assert.deepEqual(FIT_OPTIONS.map((o) => o.value), [...go.matchAll(/^\trtrFit(?:Compact|Off)\s*= "([a-z]+)"/gm)].map((m) => m[1]));
  assert.equal(failText("nao_cabe"), "conversa grande demais");
  assert.match(read("../src/components/ClaudeStudioRouter.tsx"), /call\("fit", \{ fit:/);
});

test("Router: quem está em descanso, por quê e até quando", () => {
  const at = (d: number, h: number, min: number) => new Date(2026, 11, d, h, min).getTime() / 1000;
  const now = at(29, 10, 0);
  assert.equal(untilText(at(29, 14, 5), now), "às 14:05");
  assert.equal(untilText(at(31, 14, 5), now), "em 31/12 às 14:05");
  const r = { provider: "s", model: "", models: ["m"], why: "sem_credito", since: 0, until: at(29, 14, 5) };
  assert.equal(restText(r, now), "sem crédito ou sem cota · nova tentativa às 14:05");
  const m: RouterModel = { id: "m", name: "Flash", now: "", routes: [{ provider: "s", model: "x" }] };
  const v = { lists: { s: { models: [] } }, rests: [r], models: [m] };
  assert.equal(restsOf(v, "outro").length, 0);
  assert.equal(whyNobody(m, v, () => "Silk", now), "Ninguém atende agora: Silk sem crédito ou sem cota · nova tentativa às 14:05.");
  assert.match(whyNobody(m, { ...v, rests: undefined }, () => "Silk", now), /falta a chave/);
  assert.equal(askText({ model: "m", from: "s", why: "sem_credito", options: ["b"] }, v, () => "Silk"), "Silk está sem crédito ou sem cota. Quem continua com Flash?");
  // todo motivo que põe em descanso tem texto na tela
  const out = [...read("../../claude_router_auto.go").matchAll(/v\.Why, v\.Out(?:, v\.Account)? = "([a-z_]+)"/g)].map((x) => x[1]);
  assert.ok(out.length >= 5);
  for (const why of [...out, "rede"]) assert.doesNotMatch(restText({ ...r, why }, now), /não atendeu/, why);
});

test("Router: agente repetindo a mesma chamada, opções iguais às do Go e o padrão primeiro", () => {
  const go = read("../../claude_router_loop.go");
  assert.deepEqual(LOOP_OPTIONS.map((o) => o.value), [...go.matchAll(/^\trtrLoop(?:Pause|Tell|Off)\s*= "([a-z]+)"/gm)].map((m) => m[1]));
  const ui = read("../src/components/ClaudeStudioRouter.tsx");
  assert.ok(ui.includes(`na ${go.match(/rtrLoopWarn = (\d+)/)![1]}ª vez`) && ui.includes(`na ${go.match(/rtrLoopStop = (\d+)/)![1]}ª.`));
});
