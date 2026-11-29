import { test } from "node:test";
import assert from "node:assert/strict";
import { changedRange, gutterDigits, lineAt, lineStarts, splitLines, topsFromHeights, visibleRange } from "../src/lib/lineNumbers.ts";

test("linhas lógicas contam a linha vazia depois do último \\n", () => {
  assert.deepEqual(splitLines(""), [""]);
  assert.deepEqual(splitLines("a\n"), ["a", ""]);
  assert.deepEqual(splitLines("a\nb"), ["a", "b"]);
  assert.deepEqual(lineStarts("ab\n\ncd"), [0, 3, 4]);
});

test("linha do cursor", () => {
  const s = lineStarts("ab\n\ncd");
  assert.equal(lineAt(s, 0), 0);
  assert.equal(lineAt(s, 2), 0); // antes do \n
  assert.equal(lineAt(s, 3), 1);
  assert.equal(lineAt(s, 4), 2);
  assert.equal(lineAt(s, 6), 2);
  assert.equal(lineAt([0], 99), 0);
});

test("trecho alterado deixa de fora prefixo e sufixo iguais", () => {
  assert.deepEqual(changedRange(["a", "b", "c"], ["a", "b", "c"]), { start: 3, endPrev: 3, endNext: 3 });
  assert.deepEqual(changedRange(["a", "b", "c"], ["a", "X", "c"]), { start: 1, endPrev: 2, endNext: 2 });
  // Enter no meio de "b": uma linha vira duas
  assert.deepEqual(changedRange(["a", "b1b2", "c"], ["a", "b1", "b2", "c"]), { start: 1, endPrev: 2, endNext: 3 });
  // apagar a linha inteira
  assert.deepEqual(changedRange(["a", "b", "c"], ["a", "c"]), { start: 1, endPrev: 2, endNext: 1 });
  // linhas repetidas não cruzam start e fim
  assert.deepEqual(changedRange(["x", "x"], ["x", "x", "x"]), { start: 2, endPrev: 2, endNext: 3 });
});

test("topos e faixa visível", () => {
  const tops = topsFromHeights([20, 40, 20, 20]); // a linha 2 quebrou em duas
  assert.deepEqual(tops, [0, 20, 60, 80]);
  assert.deepEqual(visibleRange(tops, 0, 30), [0, 2]);
  assert.deepEqual(visibleRange(tops, 30, 61), [1, 3]); // a linha 2 começa antes e aparece
  assert.deepEqual(visibleRange(tops, 85, 200), [3, 4]);
  assert.deepEqual(visibleRange([], 0, 100), [0, 0]);
});

test("largura da calha", () => {
  assert.equal(gutterDigits(1), 2);
  assert.equal(gutterDigits(99), 2);
  assert.equal(gutterDigits(100), 3);
  assert.equal(gutterDigits(12345), 5);
});
