import { test } from "node:test";
import assert from "node:assert/strict";
import { cachedScreen, prefetchIds, rememberScreen } from "../src/phone/screenCache.ts";

test("prefetchIds: esperando primeiro, depois os recentes, só terminais vivos", () => {
  const ids = prefetchIds({ panes: [1, 2, 3, 4, 5], waiting: [4, 9], recent: { 2: 100, 3: 300, 8: 999 }, max: 3 });
  assert.deepEqual(ids, [4, 3, 2]);
});

test("rememberScreen guarda a última tela e descarta as mais velhas", () => {
  for (let i = 0; i < 30; i++) rememberScreen({ ev: "screen", pane_id: i, text: `t${i}` } as never);
  assert.equal(cachedScreen(0), undefined);
  assert.equal(cachedScreen(29)?.text, "t29");
});
