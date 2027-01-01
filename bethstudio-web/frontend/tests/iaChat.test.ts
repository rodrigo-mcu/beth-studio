// Limite da conversa com IA (Configurações → Celular).
import { test } from "node:test";
import assert from "node:assert/strict";
import { parseLimit } from "../src/lib/iaChat.ts";

test("limite: aceita vírgula ou ponto e recusa o que não é valor", () => {
  assert.equal(parseLimit("5"), 5);
  assert.equal(parseLimit(" 7,50 "), 7.5);
  assert.equal(parseLimit("0"), 0);
  for (const s of ["", "-1", "1001", "1.000,00", "cinco", "1e3", "NaN"]) assert.equal(parseLimit(s), null);
});
