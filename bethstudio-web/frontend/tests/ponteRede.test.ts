import { test } from "node:test";
import assert from "node:assert/strict";
import { REDE_OFF, redeAllowedBy, redeCode, redeCodeOK, redeKey, redeStateText, redeToggleReqs } from "../src/lib/ponteRede.ts";

test("ponte entre PCs começa desligada e sem nada liberado", () => {
  assert.equal(REDE_OFF.on, false);
  assert.deepEqual(REDE_OFF.peers, []);
});

test("código digitado de qualquer jeito vira ABCD-EFGH", () => {
  assert.equal(redeCode("abcd efgh"), "ABCD-EFGH");
  assert.equal(redeCode("ab"), "AB");
  assert.equal(redeCodeOK("abcd-efgh"), true);
  assert.equal(redeCodeOK("abcd-efg"), false);
});

test("chave igual à do Go", () => {
  assert.equal(redeKey("MOBI-SERVER"), redeKey("mobi server"));
  assert.equal(redeKey("Ação"), "acao");
});

test("liberado por terminal, nome ou id", () => {
  const row = { id: "cc-1", name: "MOBI-SERVER", online: true, pane: 7, term: "Servidor" };
  assert.deepEqual(redeAllowedBy(row, {}), []);
  assert.deepEqual(redeAllowedBy(row, { panes: [7] }), ["pane"]);
  assert.deepEqual(redeAllowedBy(row, { names: ["servidor"] }), ["name"]);
  assert.deepEqual(redeAllowedBy(row, { names: ["mobi server"], ids: ["cc-1"] }), ["name", "id"]);
});

test("ligar usa o terminal (ou o nome); desligar tira tudo", () => {
  const row = { id: "cc-1", name: "MOBI-SERVER", online: true, pane: 7, term: "Servidor" };
  assert.deepEqual(redeToggleReqs("p", row, {}, true, false), [{ peer: "p", kind: "pane", value: "7", on: true }]);
  assert.deepEqual(redeToggleReqs("p", row, {}, true, true), [{ peer: "p", kind: "name", value: "Servidor", on: true }]);
  const semTerm = { id: "ag-2", name: "GROK", online: false };
  assert.deepEqual(redeToggleReqs("p", semTerm, {}, true, false), [{ peer: "p", kind: "id", value: "ag-2", on: true }]);
  assert.deepEqual(redeToggleReqs("p", row, { panes: [7], names: ["servidor"] }, false, false), [
    { peer: "p", kind: "pane", value: "7", on: false },
    { peer: "p", kind: "name", value: "servidor", on: false },
  ]);
});

test("estado do PC em português", () => {
  assert.match(redeStateText({ state: "digitar", name: "Brian (Mac)" }), /digitar o código que aparece no PC de Brian/);
  assert.match(redeStateText({ state: "pareado", name: "B", err: "x" }), /fora do ar/);
});
