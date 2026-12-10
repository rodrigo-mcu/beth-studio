import { test } from "node:test";
import assert from "node:assert/strict";
import { papeisDraftError, papelTool, showPapelPicker, onPapeis, setPapeisCached, papeisCached } from "../src/lib/papeis.ts";

test("papelTool: só Claude e Codex, com caminho e .exe", () => {
  assert.equal(papelTool("claude"), "claude");
  assert.equal(papelTool("  codex --full-auto"), "codex");
  assert.equal(papelTool("C:\\bin\\Codex.exe"), "codex");
  assert.equal(papelTool("/usr/bin/claude --resume x"), "claude");
  assert.equal(papelTool("cursor-agent"), null);
  assert.equal(papelTool(""), null);
});

test("escolha de papel só com a chave ligada e agente que aceita", () => {
  const v = { enabled: true, note: false, papeis: [{ id: "revisor", name: "Revisor", instructions: "x" }], repos: [] };
  assert.equal(showPapelPicker(v, "claude"), true);
  assert.equal(showPapelPicker(v, "gemini"), false);
  assert.equal(showPapelPicker({ ...v, enabled: false }, "claude"), false);
  assert.equal(showPapelPicker({ ...v, papeis: [] }, "claude"), false);
  assert.equal(showPapelPicker(null, "claude"), false);
});

test("validação do formulário", () => {
  assert.equal(papeisDraftError({ papeis: [{ id: "a", name: "A", instructions: "x" }], repos: [{ path: "", text: "" }] }), null);
  assert.match(papeisDraftError({ papeis: [{ id: "a", name: "", instructions: "x" }], repos: [] }) ?? "", /falta o nome/);
  assert.match(papeisDraftError({ papeis: [{ id: "a", name: "A", instructions: " " }], repos: [] }) ?? "", /instruções/);
  assert.match(papeisDraftError({ papeis: [], repos: [{ path: "repo", text: "t" }] }) ?? "", /caminho completo/);
  assert.equal(papeisDraftError({ papeis: [], repos: [{ path: "C:\\mcu", text: "t" }, { path: "/home/u", text: "t" }] }), null);
});

test("cache avisa quem escuta", () => {
  let got: unknown = undefined;
  const off = onPapeis((v) => (got = v));
  const v = { enabled: true, note: true, papeis: [], repos: [] };
  setPapeisCached(v);
  assert.equal(got, v);
  assert.equal(papeisCached(), v);
  off();
  setPapeisCached(null);
  assert.equal(got, v);
});
