import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import * as st from "../src/lib/claudeStats.ts";
import type { RouterModel } from "../src/lib/claudeRouter.ts";

const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");
const stat = (v: number, n = 200, ok = true): st.Stat => ({ v, lo: v, hi: v, n, ok });
const prov = (id: string, o: Partial<st.StatProvider> = {}): st.StatProvider => ({ id, requests: 200, failures: 0, cancelled: 0, why: {}, first: stat(1000), worst: stat(4000), tps: stat(50), in: 0, cached: 0, out: 0, points: [], ...o });
const model = (best: Partial<st.StatModel["best"]>, providers = [prov("a"), prov("b")]): st.StatModel => ({ id: "m", name: "M", asked: 1, instead: 0, nobody: 0, providers, moves: [], best: { first: "igual", worst: "igual", tps: "igual", fails: "igual", ...best } });
const up = (id: string) => id.toUpperCase();

test("Estatísticas: a frase diz quem foi melhor e em quê", () => {
  assert.deepEqual(st.verdict(model({ first: "a", tps: "b", fails: "a", worst: "a" }), up), {
    wins: [
      { id: "a", text: "começou a responder antes e falhou menos" },
      { id: "b", text: "gerou texto mais rápido" },
    ],
    rest: "",
  });
  assert.equal(st.verdict(model({ first: "a", worst: "a", tps: "a" }), up).rest, "Sem diferença clara em falhas.");
  assert.deepEqual(st.verdict(model({ worst: "b" }), up).wins, [{ id: "b", text: "teve as piores esperas mais curtas" }]);
  assert.deepEqual(st.verdict(model({ first: "a", worst: "b", tps: "a", fails: "a" }), up).wins.map((w) => w.id), ["a", "b"]);
  assert.deepEqual(st.verdict(model({ first: "poucos", tps: "poucos", fails: "poucos", worst: "poucos" }), up), { wins: [], rest: "Poucos pedidos para comparar." });
  assert.equal(st.verdict(model({ first: "a", tps: "poucos" }), up).rest, "Sem diferença clara em falhas. Poucos pedidos para comparar velocidade.");
  const only = { first: "unico", worst: "unico", tps: "unico", fails: "unico" };
  assert.match(st.verdict(model(only, [prov("a")]), up).rest, /^Só A atendeu/);
  assert.match(st.verdict(model(only, [prov("a"), prov("b")]), up).rest, /provedores atuais/);
  assert.match(st.verdict(model(only, []), up).rest, /Nenhuma resposta/);
});

test("Estatísticas: linhas na ordem de prioridade, com quem não respondeu e quem saiu da lista", () => {
  const m: RouterModel = { id: "m", name: "M", now: "b", routes: [{ provider: "b", model: "1" }, { provider: "c", model: "1", off: true }, { provider: "d", model: "1" }] };
  assert.deepEqual(st.rowsOf(model({}), m).map((r) => [r.id, r.rank, !!r.data]), [["b", 1, true], ["d", 2, false], ["a", 0, true]]);
  assert.deepEqual(st.rowsOf(model({}), undefined).map((r) => r.id), ["a", "b"]);
});

test("Estatísticas: a mesma régua para todos, e a espera rara só com 20 medidas", () => {
  const rows = st.rowsOf(model({}, [prov("a", { failures: 1 }), prov("b", { first: stat(2000), worst: stat(9000, 5), tps: stat(80) })]), undefined);
  assert.deepEqual(st.scales(rows), { first: 4000, tps: 80, fails: 0.1 }); // 0,5% não enche a barra
  assert.equal(st.pct(5, 0), 0);
  assert.equal(st.pct(9, 3), 100);
});

test("Estatísticas: números em português", () => {
  assert.equal(st.secText(1380), "1,4 s");
  assert.equal(st.secText(12_400), "12 s");
  assert.deepEqual([0, 0.0004, 0.004, 0.034, 0.123].map(st.rateText), ["0%", "menos de 0,1%", "0,4%", "3,4%", "12%"]);
  assert.equal(st.whyText({ rede: 3, limite: 12 }), "limite atingido (12), sem conexão (3)");
  assert.equal(st.whyText({ rede: 3, limite: 12 }, 1), "limite atingido (12)");
  assert.equal(st.timeText("2026-12-29T09"), "9h");
  assert.equal(st.timeText("2026-12-29"), "29/12");
  const mv = (why: string, n: number, last: number, o = {}): st.StatMove => ({ from: "a", to: "b", why, n, last, ...o });
  assert.deepEqual(st.moveLines([mv("rede", 3, 40), mv("limite", 12, 10), mv("voltou", 1, 40, { from: "b", to: "a" }), mv("sem_credito", 1, 40, { other: "x" })], up, up, 100), [
    { route: "A → B", why: "limite atingido (12), sem conexão (3), a última há 60 s" },
    { route: "B → A", why: "o preferido voltou a funcionar (1), há 60 s" },
    { route: "A → B", why: "sem crédito (1), com X no lugar, há 60 s" },
  ]);
  assert.deepEqual([1_700_000, 999_960_000, 1_053_600_000, 2_340_000_000].map(st.tokensText), ["1,7 milhões", "1 bilhão", "1,1 bilhão", "2,3 bilhões"]);
  assert.equal(st.autoMoves({ moves: [{ from: "a", to: "b", why: "rede", n: 2, last: 0 }, { from: "b", to: "a", why: "voltou", n: 1, last: 0 }] }), 2);
});

test("Estatísticas: vazio e começo das medidas em uma frase", () => {
  assert.match(st.emptyText({ on: false }, false), /desligado/);
  assert.match(st.emptyText({ on: true }, false), /Nenhum pedido passou/);
  assert.match(st.emptyText({ on: true, since: "2026-12-01" }, true), /filtros/);
  const now = new Date(2026, 11, 29, 12).getTime() / 1000;
  assert.equal(st.sinceText({ since: "2026-12-25", days: 7, now }), "As medidas começam em 25/12.");
  assert.equal(st.sinceText({ since: "2026-12-23", days: 7, now }), "");
  assert.equal(st.sinceText({ since: "2026-12-29", days: 1, now }), "");
  assert.equal(st.statsPath(7, "a/b c", "wsl:Debian"), "/api/claude-studio/router/stats?dias=7&model=a%2Fb+c&side=wsl%3ADebian");
});

test("Estatísticas: eixo, falhas na linha e cor presa ao provedor", () => {
  assert.deepEqual(st.ticks(7300), [0, 2000, 4000, 6000, 8000]);
  assert.deepEqual(st.ticks(0), [0, 1]);
  assert.ok(st.ticks(100).at(-1)! >= 100);
  const id = (v: number) => v;
  assert.deepEqual(st.linePath([1, 2, null, 3, null, 4, 5], id, id), { d: "M0.0 1.0L1.0 2.0M3.0 3.0M5.0 4.0L6.0 5.0", dots: [3] });
  assert.deepEqual(st.labelsAt(30, 5), [5, 13, 21, 29]);
  assert.deepEqual(st.labelsAt(3, 5), [0, 1, 2]);
  const ps = Array.from({ length: 10 }, (_, i) => ({ id: `p${i}` }));
  assert.deepEqual([st.colorSlot("p1", ps), st.colorSlot("p8", ps), st.colorSlot("x", ps)], [2, 0, 0]);
  assert.equal(st.TRENDS[0].pick({ r: 9, f: 100, fn: 2, t: 0, tn: 0 }), null);
});

test("Estatísticas: os avisos de amostra do Go têm frase, e nada é lido fora da aba", () => {
  const go = read("../../claude_router_board.go");
  for (const w of ["poucos", "igual", "unico"]) {
    assert.match(go, new RegExp(`return "${w}"`));
    assert.ok(read("../src/lib/claudeStats.ts").includes(`"${w}"`));
  }
  assert.match(read("../src/components/ClaudeStudioRouter.tsx"), /tab === "estatisticas" && \([\s\S]{0,60}<ClaudeStudioStats|estatisticas[\s\S]{0,120}<ClaudeStudioStats/);
  assert.equal(read("../src/components/ClaudeStudioStats.tsx").match(/\/api\//), null);
});

const live = (o: Partial<st.LiveView> = {}): st.LiveView => ({ on: true, running: true, now: 1000, active: 0, flights: [], models: [{ id: "m", provider: "a" }], switches: [], ...o });
const fl = (provider: string, o: Partial<st.LiveFlight> = {}): st.LiveFlight => ({ at: 990_000, provider, model: "m", ...o });

test("Atende agora: diz o provedor mesmo com um só, em descanso ou parado", () => {
  assert.deepEqual(st.nowLine("m", live(), up, up), { label: "Atende agora:", who: ["a"], text: "nenhum pedido em andamento", warn: "" });
  assert.equal(st.nowLine("m", live({ flights: null }), up, up)!.text, ""); // Router anterior: não sabe, não afirma
  const rest = live({ models: [{ id: "m", provider: "a", rest: "servidor", until: 1060, only: true, last: { provider: "a", at: 940 } }], flights: [fl("a")] });
  const x = st.nowLine("m", rest, up, up)!;
  assert.deepEqual([x.label, x.who, x.text], ["Atendendo agora:", ["a"], "1 pedido em andamento"]);
  assert.match(x.warn, /^A com problema · nova tentativa .+\. Continua recebendo os pedidos porque nenhum outro/);
  assert.equal(st.nowLine("m", { ...rest, flights: [] }, up, up)!.text, "nenhum pedido em andamento · última resposta há 60 s");
  assert.match(st.nowLine("m", live({ models: [{ id: "m", provider: "" }] }), up, up)!.label, /Ninguém/);
});

test("Atende agora: conversas em provedores diferentes, outro modelo no lugar e quando não dá para dizer", () => {
  const two = live({ flights: [fl("b"), fl("a"), fl("b", { from: "a", why: "limite" })] });
  assert.deepEqual(st.nowLine("m", two, up, up)!.who, ["b", "a"]);
  assert.equal(st.nowLine("m", live({ flights: [fl("b")] }), up, up)!.text, "1 pedido em andamento · conversas novas vão para A");
  assert.equal(st.nowLine("m", live({ flights: [fl("b", { other: "x" })], models: [{ id: "m", provider: "b", other: "x" }] }), up, up)!.text, "1 pedido em andamento com X no lugar");
  assert.equal(st.nowLine("m", live({ models: [{ id: "m", provider: "b", other: "x", last: { provider: "a", at: 940 } }] }), up, up)!.text, "com X no lugar · nenhum pedido em andamento · última resposta de A há 60 s");
  for (const v of [null, live({ on: false }), live({ running: false }), live({ models: [] })]) assert.equal(st.nowLine("m", v, up, up), null);
  assert.equal(st.flightsAt(two, "m", "b"), 2);
  assert.equal(st.flightsAt(live({ flights: null }), "m", "b"), 0);
});

test("Agora: pedidos iguais juntos e a última troca com origem, destino, hora e motivo", () => {
  const g = st.flightGroups([fl("a"), fl("b"), fl("b", { at: 900_000 })]);
  assert.deepEqual(g.map((x) => [x.provider, x.n]), [["b", 2], ["a", 1]]);
  assert.equal(st.flightText(g[0], 1000), "2 pedidos, o mais antigo começou há 2 min");
  assert.equal(st.flightText(g[1], 1000), "1 pedido, começou há 10 s");
  const s: st.LiveSwitch = { model: "m", from: "a", to: "b", why: "sem_credito", n: 1, at: 990 };
  assert.deepEqual(st.switchLine(s, up, up, 1000), { route: "A → B", text: "M, há 10 s: sem crédito" });
  assert.equal(st.switchLine({ ...s, to: "a", other: "x", why: "limite", n: 3 }, up, up, 1000).text, "M, com X no lugar, há 10 s: limite atingido (3 vezes em 24 h)");
  assert.equal(st.switchLine({ ...s, to: "a", why: "voltou" }, up, up, 1000).route, "A");
  assert.match(st.switchWhy("escolha"), /prioridade mudou/);
  const go = read("../../claude_router_auto.go");
  for (const w of ["voltou", "escolha"]) assert.ok(go.includes(`= "${w}"`));
});
