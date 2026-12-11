import { test } from "node:test";
import assert from "node:assert/strict";
import { PONTE_CMD_OFF, conflictOpLabel, defaultReviewPick, ponteCmdPath, reviewBody } from "../src/lib/ponteCmd.ts";

test("abrir e comandar agentes começa desligado", () => {
  assert.equal(PONTE_CMD_OFF.comandar, false);
  assert.equal(PONTE_CMD_OFF.qualquer, false);
  assert.equal(PONTE_CMD_OFF.encadear, false);
});

test("pedido de revisão: agente novo ou já aberto", () => {
  assert.deepEqual(reviewBody({ folder: "C:\\r", mode: "revisar", pick: "new:codex", replyTo: "claude-r", file: "a.go" }), {
    folder: "C:\\r",
    mode: "revisar",
    tool: "codex",
    reply_to: "claude-r",
    file: "a.go",
  });
  assert.deepEqual(reviewBody({ folder: "C:\\r", mode: "conflitos", pick: "pane:7", file: "a.go" }), { folder: "C:\\r", mode: "conflitos", pane: 7 });
  assert.equal(reviewBody({ folder: "C:\\r", mode: "revisar", pick: "new:rm" }), null);
  assert.equal(reviewBody({ folder: "C:\\r", mode: "revisar", pick: "pane:-1" }), null);
  assert.equal(reviewBody({ folder: "C:\\r", mode: "revisar", pick: "x" }), null);
});

test("revisor padrão: outro agente que não o da pasta", () => {
  assert.equal(defaultReviewPick(["claude"]), "new:codex");
  assert.equal(defaultReviewPick(["codex"]), "new:claude");
  assert.equal(defaultReviewPick([]), "new:codex");
});

test("caminho e rótulos", () => {
  assert.equal(ponteCmdPath(), "/api/ponte/comandar");
  assert.equal(ponteCmdPath("\\\\wsl.localhost\\Ubuntu\\home"), "/api/ponte/comandar?folder=%5C%5Cwsl.localhost%5CUbuntu%5Chome");
  assert.equal(conflictOpLabel("rebase"), "rebase");
  assert.equal(conflictOpLabel(""), "merge/rebase");
});
