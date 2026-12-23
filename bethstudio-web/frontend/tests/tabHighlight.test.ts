import { test } from "node:test";
import assert from "node:assert/strict";
import { parseTabHighlight } from "../src/lib/tabHighlight.ts";

test("destaque da aba: sem escolha (ou valor estranho) fica Destacada", () => {
  for (const v of [null, undefined, "", "strong", "forte"]) assert.equal(parseTabHighlight(v), "strong");
  assert.equal(parseTabHighlight("soft"), "soft");
});
