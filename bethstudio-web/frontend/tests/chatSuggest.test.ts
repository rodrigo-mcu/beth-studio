import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { acceptsSuggestion, claudeSuggestion, SUGGEST_GAP, watchSuggestion } from "../src/lib/chatSuggest.ts";

const LINE = "─".repeat(40);
const GRAY = "\x1b[38:2::95:95:95m";
const box = (...lines: string[]) => ["conversa", "", LINE, ...lines, `\x1b[38:2::138:138:138m${LINE}`, "\x1b[39m  ⏵⏵ auto mode on", "", ""].join("\n");

test("sugestão: os mesmos casos reais do Go", () => {
  const cases = JSON.parse(readFileSync(new URL("../../testdata/claude_input_screens.json", import.meta.url), "utf8")) as { name: string; screen: string; kind: string; text: string }[];
  assert.ok(cases.filter((c) => c.kind === "suggestion").length >= 3);
  for (const c of cases) assert.equal(claudeSuggestion(c.screen), c.kind === "suggestion" ? c.text : "", c.name);
});

test("sugestão: como vem da ponte na 2.1.358, com \\r e espaço de cor normal no meio", () => {
  assert.equal(claudeSuggestion(box(`\x1b[39m❯\xa0${GRAY}pode seguir\r`)), "pode seguir");
  assert.equal(claudeSuggestion(box(`\x1b[39m❯\xa0${GRAY}sim para\x1b[39m ${GRAY}todas\r`)), "sim para todas");
  assert.equal(claudeSuggestion(box(`❯ ${GRAY}roda a | b`)), "roda a | b");
});

test("sugestão: em duas linhas num terminal estreito", () => {
  assert.equal(claudeSuggestion(box(`\x1b[39m❯\xa0${GRAY}quando estiver pronto`, "  instala sem matar o host")), "quando estiver pronto instala sem matar o host");
  assert.equal(claudeSuggestion(box(`\x1b[39m❯\xa0${GRAY}quando estiver pronto\x1b[39m`, `  ${GRAY}instala`)), "quando estiver pronto instala");
});

test("sugestão: texto digitado, dicas e tela sem caixa não contam", () => {
  assert.equal(claudeSuggestion(undefined), "");
  assert.equal(claudeSuggestion(box("\x1b[39m❯ meu texto")), "");
  assert.equal(claudeSuggestion(box(`\x1b[39m❯ sim${GRAY}, pode seguir`)), "");
  assert.equal(claudeSuggestion(box("\x1b[39m❯ linha um", `  ${GRAY}linha dois`)), "");
  assert.equal(claudeSuggestion(box("❯ ")), "");
  assert.equal(claudeSuggestion(box(`❯ ${GRAY}Try "fix lint errors"`)), "");
  assert.equal(claudeSuggestion(box(`❯ ${GRAY}Press up to edit queued messages, Enter to send them now`)), "");
  assert.equal(claudeSuggestion(box(`❯ ${GRAY}Message @revisor`)), "");
  // citação na conversa, sem borda em cima; e menu
  assert.equal(claudeSuggestion(`texto\n❯ ${GRAY}pode seguir\nmais`), "");
  assert.equal(claudeSuggestion(`${LINE}\n Do you want to proceed?\n ❯ 1. Yes\n   2. No`), "");
});

test("sugestão: só avisa quando muda, com espera entre leituras", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  let push: (s: { text: string; offset?: number }) => void = () => {};
  let stopped = false;
  const got: string[] = [];
  const stop = watchSuggestion({ onScreen: (_p, fn) => ((push = fn), () => void (stopped = true)) }, 7, (s) => got.push(s));
  push({ text: box(`❯ ${GRAY}um`) });
  assert.deepEqual(got, ["um"]); // a primeira, na hora
  push({ text: box(`❯ ${GRAY}dois`) });
  push({ text: box(`❯ ${GRAY}três`) });
  assert.deepEqual(got, ["um"]);
  t.mock.timers.tick(SUGGEST_GAP);
  assert.deepEqual(got, ["um", "três"]);
  push({ text: "histórico", offset: 30 });
  t.mock.timers.tick(SUGGEST_GAP * 2);
  assert.deepEqual(got, ["um", "três"]);
  push({ text: box("❯ ") });
  assert.deepEqual(got, ["um", "três", ""]);
  push({ text: box(`❯ ${GRAY}quatro`) });
  stop();
  t.mock.timers.tick(SUGGEST_GAP * 2);
  assert.equal(stopped, true);
  assert.deepEqual(got, ["um", "três", ""]);
});

test("sugestão: teclas que aceitam", () => {
  const k = (key: string, over = {}) => acceptsSuggestion({ key, shiftKey: false, ctrlKey: false, altKey: false, metaKey: false, isComposing: false, ...over });
  assert.equal(k("Tab"), true);
  assert.equal(k("ArrowRight"), true);
  assert.equal(k("Enter"), false);
  assert.equal(k("Tab", { shiftKey: true }), false);
  assert.equal(k("ArrowRight", { ctrlKey: true }), false);
  assert.equal(k("Tab", { isComposing: true }), false);
});

test("sugestão: leitura barata numa tela cheia", () => {
  const big = Array.from({ length: 60 }, () => "\x1b[38:2::95:95:95mabc\x1b[39m def ".repeat(20)).join("\n") + "\n" + box(`❯ ${GRAY}ok`);
  const t0 = performance.now();
  for (let i = 0; i < 200; i++) claudeSuggestion(big);
  const ms = (performance.now() - t0) / 200;
  assert.ok(ms < 5, `${ms} ms por leitura`);
  console.log(`leitura: ${ms.toFixed(3)} ms`);
});
