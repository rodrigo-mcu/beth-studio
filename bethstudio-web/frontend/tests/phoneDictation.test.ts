import { test } from "node:test";
import assert from "node:assert/strict";
import { EMPTY_WAVE, isThisTake, pushLevel, sheetView, waveBars, WAVE_SLOTS, withoutTitle, type SheetInput } from "../src/phone/dictation.ts";

test("onda: mostra a gravação inteira, com memória fixa", () => {
  let w = EMPTY_WAVE;
  for (let i = 0; i < 20000; i++) w = pushLevel(w, i === 0 ? 0.9 : i === 19999 ? 0.8 : 0.1);
  const bars = waveBars(w);
  assert.ok(bars.length <= WAVE_SLOTS && bars.length >= WAVE_SLOTS / 2, String(bars.length));
  assert.equal(bars[0], 0.9, "o começo da gravação continua lá");
  assert.equal(bars[bars.length - 1], 0.8, "a última medição já aparece");
  assert.equal(w.bars.length * w.per + w.count, 20000, "nenhuma medição ficou de fora");
});

test("onda: silêncio é zero e valor inválido não quebra", () => {
  const w = [0, NaN, -1, 5].reduce((a, v) => pushLevel(a, v), EMPTY_WAVE);
  assert.deepEqual(waveBars(w), [0, 0, 0, 1]);
});

const base: SheetInput = { stage: "capture", phase: "idle", native: false, nativeRec: false, voice: null, nativeError: null };

test("tela com o microfone da página", () => {
  assert.equal(sheetView({ ...base, stage: null, phase: "recording" }), null);
  assert.equal(sheetView({ ...base, phase: "starting" }), "recording");
  assert.equal(sheetView({ ...base, phase: "recording" }), "recording");
  assert.equal(sheetView({ ...base, phase: "transcribing" }), "working");
  assert.equal(sheetView({ ...base, stage: "review", phase: "correcting" }), "correcting");
  assert.equal(sheetView({ ...base, stage: "review" }), "review");
  assert.equal(sheetView({ ...base, stage: "problem" }), "problem");
});

test("tela com o microfone do app", () => {
  const n = { ...base, native: true };
  assert.equal(sheetView({ ...n, nativeRec: true, voice: { id: "a", phase: "failed" } }), "recording");
  assert.equal(sheetView(n), "working");
  assert.equal(sheetView({ ...n, voice: { id: "a", phase: "offline" } }), "working");
  assert.equal(sheetView({ ...n, voice: { id: "a", phase: "canceled" } }), "problem");
  assert.equal(sheetView({ ...n, nativeError: "sem som" }), "problem");
  assert.equal(sheetView({ ...n, nativeError: "sem som", voice: { id: "a", phase: "transcribing" } }), "working", "a notícia do áudio vale mais");
});

test("texto do app: o ditado da tela, ou um da fila antiga", () => {
  assert.equal(isThisTake({ stage: "capture", nativeRec: false, voiceId: "a", textId: "a" }), true);
  assert.equal(isThisTake({ stage: "capture", nativeRec: false, textId: "a" }), true);
  assert.equal(isThisTake({ stage: "capture", nativeRec: false, voiceId: "a", textId: "b" }), false);
  assert.equal(isThisTake({ stage: "capture", nativeRec: true, textId: "a" }), false);
  assert.equal(isThisTake({ stage: "review", nativeRec: false, textId: "a" }), false);
});

test("falha: a explicação não repete o título", () => {
  assert.equal(withoutTitle("Transcrição cancelada", "Transcrição cancelada. O áudio continua guardado."), "O áudio continua guardado.");
  assert.equal(withoutTitle("Não deu para transcrever", "Não deu para transcrever: sem saldo."), "Sem saldo.");
  assert.equal(withoutTitle("Não reconheci fala", "Não reconheci fala nesse áudio."), "Não reconheci fala nesse áudio.");
});
