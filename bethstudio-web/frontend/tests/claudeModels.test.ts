import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { dropLoses, filterModels, groupModels, isChat, isFree, listState, pickRequest, rulesText, seatOf, sortModels, unfitOf } from "../src/lib/claudeModels.ts";
import type { RouterList, RouterModel, RouterView } from "../src/lib/claudeRouter.ts";

const list = (...ids: string[]): RouterList => ({ at: 1, models: ids.map((id) => ({ id })) });
const model = (id: string, routes: [string, string][], more: Partial<RouterModel> = {}): RouterModel => ({ id, name: id, now: routes[0]?.[0] ?? "", routes: routes.map(([provider, m]) => ({ provider, model: m })), ...more });
const provs = [{ id: "a", name: "A" }, { id: "b", name: "B" }, { id: "c", name: "C" }];
const none = { q: "", provider: "", free: false, all: false };
const keys = (l: { key: string }[]) => l.map((g) => g.key);

test("Modelos: agrupa só o nome igual, sem diferença de maiúsculas", () => {
  const v = { models: [], lists: { a: list("GLM-5.4", "glm-5.4-air"), b: list("glm-5.4", "z/glm-5.4"), c: list("glm-5.4[1m]") } };
  const g = groupModels(v, provs);
  assert.deepEqual(g.map((x) => [x.key, x.usable]), [["glm-5.4", 3], ["glm-5.4-air", 1], ["z/glm-5.4", 1]]);
  assert.equal(g[0].name, "GLM-5.4");
  assert.deepEqual(g[0].offers.map((o) => o.name), ["GLM-5.4", "glm-5.4", "glm-5.4"]);
});

test("Modelos: quem não funciona ou está sem chave não conta", () => {
  const v = { models: [], lists: { a: { ...list("X"), unfit: { X: "só imagem" } }, b: list("x"), c: { models: [{ id: "x" }, { id: "y" }], no_key: true } } };
  const [x, y] = groupModels(v, provs);
  assert.equal(x.usable, 1);
  assert.equal(x.name, "x"); // o nome mandado ao Go é o de quem atende
  assert.deepEqual(x.offers.map((o) => o.why), ["só imagem", undefined, "sem chave"]);
  assert.equal(y.usable, 0);
  assert.equal(unfitOf(v.lists.a, "x"), "só imagem");
  assert.equal(unfitOf(v.lists.b, "x"), undefined);
});

test("Modelos: sem censura e os que não conversam, pelo nome", () => {
  for (const n of ["a-uncensored", "Q-Unrestricted-2", "x-abliterated", "x-obliterated", "x-unfiltered", "p-heretic-v2"]) assert.ok(isFree(n), n);
  for (const n of ["glm-5.4", "theretical-1"]) assert.ok(!isFree(n), n);
  const go = readFileSync(new URL("../../claude_router.go", import.meta.url), "utf8").match(/rtrFreeRe = .*?\)\(([a-z|]+)\)/)![1];
  for (const w of go.split("|")) assert.ok(isFree(`m-${w}-v1`), w);
  for (const n of ["text-embedding-3-large", "nomic-embed-text", "whisper-1", "gpt-4o-mini-tts", "gpt-image-1", "flux.1-dev", "veo-3", "bge-m3", "openai/gpt-realtime"]) assert.ok(!isChat(n), n);
  for (const n of ["deepseek-v4.1-flash", "claude-opus-5-6", "gemini-3-pro", "qwen3-vl-235b", "gpt-5"]) assert.ok(isChat(n), n);
});

test("Modelos: filtros, busca por pedaços e ordem", () => {
  const v = { models: [model("m", [["a", "whisper-1"]]), model("z", [["a", "zeta"]])], lists: { a: list("whisper-1", "tts-1", "DeepSeek-V4-Flash", "zeta"), b: list("deepseek-v4-flash", "deepseek-v4-uncensored"), c: list("alfa") } };
  const g = groupModels(v, provs);
  assert.deepEqual(keys(filterModels(g, { ...none, q: "flash deep" })), ["deepseek-v4-flash"]);
  assert.deepEqual(keys(filterModels(g, { ...none, q: "deepseekv4" })), ["deepseek-v4-flash", "deepseek-v4-uncensored"]);
  assert.deepEqual(keys(filterModels(g, { ...none, provider: "c" })), ["alfa"]);
  assert.deepEqual(keys(filterModels(g, { ...none, free: true })), ["deepseek-v4-uncensored"]);
  const shown = filterModels(g, none);
  assert.ok(keys(shown).includes("whisper-1") && !keys(shown).includes("tts-1")); // o marcado nunca some
  assert.ok(keys(filterModels(g, { ...none, all: true })).includes("tts-1"));
  assert.deepEqual(keys(sortModels(shown, new Set(["whisper-1", "zeta"]))), ["whisper-1", "zeta", "deepseek-v4-flash", "alfa", "deepseek-v4-uncensored"]);
});

test("Modelos: marcar e desmarcar viram um pedido só", () => {
  const v = { models: [model("Um", [["a", "um"]]), model("dois", [["a", "dois"]], { hidden: true, compact: 5 })], lists: { a: list("um", "dois", "tres", "quatro") } };
  const g = groupModels(v, provs);
  assert.deepEqual(g.map((x) => x.on), [true, false, false, false]);
  const r = pickRequest(g, new Map([["um", false], ["dois", true], ["tres", true], ["quatro", false]]));
  assert.deepEqual([r.add, r.remove], [["tres"], ["Um"]]);
  assert.deepEqual(r.show.map((m) => [m.id, m.hidden, m.compact]), [["dois", undefined, 5]]);
});

test("Modelos: desmarcar só pergunta quando há o que perder", () => {
  const lists = { a: list("x"), b: list("x-outro") };
  const of = (...models: RouterModel[]) => dropLoses(groupModels({ models, lists }, provs)[0]);
  assert.equal(of(model("x", [["a", "x"]])), "");
  assert.match(of(model("x", [["a", "x"]], { compact: 9 })), /opções próprias/);
  assert.match(of(model("x", [["a", "x"], ["b", "x-outro"]])), /todos os provedores/);
  assert.match(of(model("x", [["a", "x"]]), model("x@b", [["b", "X"]])), /x, x@b/);
});

test("Modelos: o estado de cada um na fila", () => {
  const m = model("m", [["a", "m"], ["b", "m"], ["c", "m"], ["d", "m"], ["e", "m"]]);
  m.now = "b";
  m.routes[4].off = true;
  const v: Pick<RouterView, "lists" | "rests"> = { lists: { a: list("m"), b: list("m"), c: { models: null, no_key: true }, d: { ...list("m"), unfit: { m: "só chat" } } }, rests: [{ provider: "a", model: "", models: ["m"], why: "sem_credito", since: 0, until: 5000 }] };
  const s = m.routes.map((r) => seatOf(v, m, r.provider, 1000));
  assert.deepEqual(s.map((x) => x.text), ["sem crédito", "atendendo", "sem chave", "não funciona", "desligado"]);
  assert.match(s[0].more!, /nova tentativa/);
  assert.equal(s[3].more, "só chat");
  assert.equal(seatOf(v, { ...m, now_model: "outro" }, "b", 1000).text, "reserva");
  const bad = { ...v, lists: { ...v.lists, b: { ...v.lists.b, error: "o provedor recusou a chave" } } };
  assert.equal(seatOf(bad, m, "b", 1000).text, "chave recusada");
});

test("Modelos: em que pé está a leitura da lista", () => {
  assert.equal(listState(undefined, true), "lendo");
  assert.equal(listState({ models: [{ id: "digitado" }] }, true), "lendo");
  assert.equal(listState({ models: null }, false), "nao_lida");
  assert.equal(listState({ models: null, error: "caiu" }, true), "erro");
  assert.equal(listState({ models: null, no_key: true }, true), "sem_chave");
  assert.equal(listState(list("x"), true), "lida");
});

test("Modelos: as regras numa linha e o contrato com o Go", () => {
  assert.equal(rulesText({}, String), "No limite ou com erro: trocar e avisar. Ninguém pode atender: parar e avisar. O preferido voltou: voltar na próxima conversa.");
  assert.match(rulesText({ nobody: "outro", other: "x" }, () => "Flash"), /usar Flash/);
  assert.match(readFileSync(new URL("../src/components/ClaudeRouterModels.tsx", import.meta.url), "utf8"), /call\("pick", \{ add: r\.add, remove: r\.remove \}\)/);
});
