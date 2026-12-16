import { test } from "node:test";
import assert from "node:assert/strict";
import { limitMeterInSidebar } from "../src/lib/usageLimitsPref.ts";

test("Medidor de limites some da lateral enquanto as Contas de IA estão nela", () => {
  assert.equal(limitMeterInSidebar(true, false), true);
  assert.equal(limitMeterInSidebar(true, true), false);
  // desligando as Contas de IA, volta conforme a opção do medidor
  assert.equal(limitMeterInSidebar(false, false), false);
  assert.equal(limitMeterInSidebar(false, true), false);
});
