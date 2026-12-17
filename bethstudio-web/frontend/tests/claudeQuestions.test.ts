import { test } from "node:test";
import assert from "node:assert/strict";
import {
  answeredCount,
  answersMessage,
  questionsBadge,
  questionsKey,
  rememberDone,
  shortQuestion,
  visibleQuestions,
  type ChatQuestions,
} from "../src/lib/claudeQuestions.ts";

const ready: ChatQuestions = {
  state: "ok",
  session: "aaaaaaaa-1111",
  id: "msg_1",
  phase: "ready",
  items: [
    { text: "Faço o push agora, sim ou não?", options: ["Sim", "Não"] },
    { text: "Qual nome prefere para o instalador?", context: "Pendências com você" },
    { text: "Apago o branch antigo?" },
  ],
};

test("perguntas só aparecem com o turno parado, sem menu nativo e ainda não tratadas", () => {
  assert.equal(visibleQuestions(ready, new Set()).length, 3);
  assert.equal(visibleQuestions({ ...ready, phase: "busy" }, new Set()).length, 0);
  assert.equal(visibleQuestions({ ...ready, asking: true }, new Set()).length, 0);
  assert.equal(visibleQuestions({ ...ready, state: "desligada" }, new Set()).length, 0);
  assert.equal(visibleQuestions(ready, new Set([questionsKey(ready)])).length, 0);
  assert.equal(visibleQuestions({ ...ready, id: "msg_2" }, new Set([questionsKey(ready)])).length, 3);
  assert.equal(visibleQuestions(null, new Set()).length, 0);
});

test("a mensagem junta só as respondidas, numeradas na ordem", () => {
  const msg = answersMessage(ready.items, { 0: "Sim", 1: "", 2: "  pode apagar  " });
  assert.equal(msg, "Respostas às suas perguntas:\n1. «Faço o push agora, sim ou não?» → Sim\n2. «Apago o branch antigo?» → pode apagar");
  assert.equal(answeredCount(ready.items, { 0: "Sim", 1: "", 2: "x" }), 2);
  assert.equal(answersMessage(ready.items, {}), "");
  assert.equal(answersMessage(ready.items, { 1: "   " }), "");
});

test("resposta em várias linhas vai numa linha só", () => {
  const msg = answersMessage([{ text: "Por quê?" }], { 0: "porque\nsim" });
  assert.equal(msg, "Respostas às suas perguntas:\n1. «Por quê?» → porque sim");
});

test("pergunta longa é resumida", () => {
  const long = "palavra ".repeat(40) + "certo?";
  const s = shortQuestion(long);
  assert.ok(Array.from(s).length <= 120 && s.endsWith("…"));
  assert.equal(shortQuestion("  curta\n e boa?  "), "curta e boa?");
});

test("selo e memória das tratadas", () => {
  assert.equal(questionsBadge(1), "1 pergunta");
  assert.equal(questionsBadge(3), "3 perguntas");
  assert.equal(questionsKey({ state: "ok", items: [] }), "");
  let done = new Set<string>();
  for (let i = 0; i < 5; i++) done = rememberDone(done, `k${i}`, 3);
  assert.deepEqual([...done], ["k2", "k3", "k4"]);
});
