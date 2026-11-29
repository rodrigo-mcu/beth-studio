import { test } from "node:test";
import assert from "node:assert/strict";
import { MAX_WATCH, watchBackground, watchSet } from "../src/lib/watchSet.ts";

test("watchSet: o terminal visível nunca fica de fora, mesmo com muitos agentes", () => {
  const agents = Array.from({ length: 20 }, (_, i) => i);
  const got = watchSet([24], agents);
  assert.equal(got.length, MAX_WATCH);
  assert.ok(got.includes(24));
});

test("watchSet: sem repetir e na ordem visíveis, depois agentes", () => {
  assert.deepEqual(watchSet([5, 3], [3, 1, 2], 4), [5, 3, 1, 2]);
  assert.deepEqual(watchSet([], [], 16), []);
});

test("watchBackground: só os observados que não estão na tela", () => {
  const ids = watchSet([7, 2], [2, 9, 11]);
  assert.deepEqual(watchBackground(ids, [7, 2]), [9, 11]);
  assert.deepEqual(watchBackground([4], [4]), []);
});
