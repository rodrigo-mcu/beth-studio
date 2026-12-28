import assert from "node:assert/strict";
import test from "node:test";
import { settingsPage } from "../src/lib/settingsSection.ts";

test("Configurações: o endereço antigo \"voz\" abre Ditado; os outros não mudam", () => {
  assert.equal(settingsPage("voz"), "ditado");
  for (const id of ["ouvir", "ditado", "provedores", "chat", "aparencia"] as const) assert.equal(settingsPage(id), id);
  assert.equal(settingsPage(undefined), "aparencia");
});
