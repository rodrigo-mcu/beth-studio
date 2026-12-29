import { test } from "node:test";
import assert from "node:assert/strict";
import { diffReason, dirLabel, editStatOf, fileChanges, recordedEdits } from "../src/lib/chatFiles.ts";
import { changedFiles, fluidRows, type TurnRow } from "../src/lib/chatFluid.ts";
import { buildRows, editStat } from "../src/lib/chatView.ts";
import { diffFolder } from "../src/lib/worktree.ts";
import type { ChatBlock, ChatItem } from "../src/lib/chat.ts";

const NOW = new Date(2026, 11, 22, 15, 0, 0);
const at = (h: number, m: number) => new Date(2026, 11, 22, h, m, 0).toISOString();
let n = 0;
const user = (ts: string, text = "faz isso"): ChatItem => ({ id: `u${++n}`, seq: n, kind: "user", text, ts, rev: 1 });
const asst = (ts: string, ...blocks: ChatBlock[]): ChatItem => ({ id: `a${++n}`, seq: n, kind: "assistant", ts, blocks, done: true, rev: 1 });
const txt = (text: string): ChatBlock => ({ kind: "text", text });
const tool = (name: string, input: unknown, over: Partial<ChatBlock> = {}): ChatBlock => ({ kind: "tool", tool: name, input: typeof input === "string" ? input : JSON.stringify(input), has_result: true, result: "ok", ...over });
const edit = (path: string, from = "a", to = "b\nc", over: Partial<ChatBlock> = {}) => tool("Edit", { file_path: path, old_string: from, new_string: to }, { brief: path, ...over });
const write = (path: string, content: string, result: string) => tool("Write", { file_path: path, content }, { brief: path, result });
const turns = (items: ChatItem[], busy = false, cut = false): TurnRow[] => fluidRows(buildRows(items, NOW), { busy, cut }).filter((r): r is TurnRow => r.type === "turn");
const names = (t: TurnRow) => t.files.map((f) => [f.path, f.add, f.del]);

test("um arquivo por linha, com a soma das edições dele", () => {
  const { files } = fileChanges([edit("C:\\x\\a.ts"), edit("c:/x/a.ts"), edit("C:/x/b.ts", "a", "b", { err: true }), edit("C:/x/c.ts", "", "z")]);
  assert.deepEqual(files.map((f) => [f.path, f.add, f.del, f.edits.length]), [["C:\\x\\a.ts", 4, 2, 2], ["C:/x/c.ts", 1, 0, 1]]);
});

test("só o arquivo sem conta certa perde o +/−", () => {
  const all = tool("Edit", { file_path: "C:/x/b.ts", old_string: "a", new_string: "b", replace_all: true });
  const cut = tool("Edit", '{"file_path":"C:/x/com \\"aspas\\".ts","old_string":"aaa', { brief: "" });
  const { files } = fileChanges([edit("C:/x/a.ts"), all, cut]);
  assert.deepEqual(files.map((f) => [f.path, f.add]), [["C:/x/a.ts", 2], ["C:/x/b.ts", null], ['C:/x/com "aspas".ts', null]]);
});

test("Write só tem conta quando criou o arquivo: por cima de outro, não se sabe o que saiu", () => {
  const novo = write("/x/a", "1\n2", "File created successfully at: /x/a");
  const cima = write("/x/a", "1\n2", "The file /x/a has been updated successfully.");
  assert.deepEqual(editStatOf(novo), { add: 2, del: 0 });
  assert.equal(editStatOf(cima), null);
  assert.equal(changedFiles([cima]).add, null, "a linha recolhida segue a mesma regra");
});

test("a lista só existe com o turno concluído, e fica no último trecho dele", () => {
  const items = [user(at(10, 0)), asst(at(10, 1), edit("C:/x/a.ts")), user(at(10, 2), "olha também o b"), asst(at(10, 3), edit("C:/x/b.ts")), asst(at(10, 4), txt("pronto"))];
  const [a, b] = turns(items);
  assert.deepEqual(names(a), []);
  assert.deepEqual(names(b), [["C:/x/a.ts", 2, 1], ["C:/x/b.ts", 2, 1]]);
  assert.deepEqual(turns(items, true).flatMap(names), [], "ocupado");
});

test("turno que acabou sem resposta também mostra; turno sem edição não; começo fora da janela avisa", () => {
  assert.equal(turns([user(at(9, 0)), asst(at(9, 1), edit("C:/x/a.ts"))])[0].files.length, 1);
  assert.equal(turns([user(at(9, 0)), asst(at(9, 1), txt("oi"))])[0].files.length, 0);
  const cut = turns([asst(at(9, 1), edit("C:/x/a.ts"), txt("fim")), user(at(9, 2)), asst(at(9, 3), edit("C:/x/a.ts"), txt("fim"))], false, true);
  assert.deepEqual(cut.map((t) => t.filesPartial), [true, false]);
});

test("edição gravada: o que é igual nas pontas vira contexto", () => {
  const r = recordedEdits([edit("a", "x\nvelho\ny", "x\nnovo\nmais\ny")]);
  assert.deepEqual(r.parts, [[{ kind: "ctx", text: "x" }, { kind: "del", text: "velho" }, { kind: "add", text: "novo" }, { kind: "add", text: "mais" }, { kind: "ctx", text: "y" }]]);
  assert.equal(r.missing, 0);
});

test("a conta é a das linhas trocadas, sem o contexto que a edição repete", () => {
  assert.deepEqual(editStatOf(edit("a", "x\nvelho\ny", "x\nnovo\nmais\ny")), { add: 2, del: 1 });
  const meio = edit("a", "1\nmeio\n3", "um\nmeio\ntres");
  assert.deepEqual(editStatOf(meio), { add: 2, del: 2 }, "a linha igual no meio não conta");
  assert.deepEqual(recordedEdits([meio]).parts[0].map((l) => l.kind), ["del", "add", "ctx", "del", "add"]);
  assert.equal(editStatOf(tool("Edit", '{"file_path":"a","old')), null);
});

test("edição gravada: Write, MultiEdit e entrada cortada", () => {
  assert.deepEqual(recordedEdits([write("a", "1\n2\n", "")]).parts, [[{ kind: "add", text: "1" }, { kind: "add", text: "2" }]]);
  const multi = tool("MultiEdit", { file_path: "a", edits: [{ old_string: "1", new_string: "2" }, { old_string: "3", new_string: "" }] });
  assert.deepEqual(recordedEdits([multi]).parts, [[{ kind: "del", text: "1" }, { kind: "add", text: "2" }], [{ kind: "del", text: "3" }]]);
  assert.deepEqual(recordedEdits([tool("Edit", '{"file_path":"a","old')]), { parts: [], missing: 1 });
});

test("pasta discreta: relativa à do terminal, ou o fim do caminho", () => {
  assert.equal(dirLabel("C:\\r\\src\\lib\\a.ts", "c:\\r"), "src/lib");
  assert.equal(dirLabel("C:\\r\\a.ts", "C:\\r\\"), "");
  assert.equal(dirLabel("C:\\r2\\a.ts", "C:\\r"), "C:/r2");
  assert.equal(dirLabel("/home/r/proj/src/lib/a.ts", "/home/outro"), "…/src/lib");
  assert.equal(dirLabel("/home/R/a.ts", "/home/r"), "/home/R", "no Linux maiúscula conta");
});

test("por que não há mudança para abrir", () => {
  assert.match(diffReason(null), /sem mudança pendente/i);
  assert.match(diffReason("esta pasta não está num repositório git"), /não achou um repositório/i);
  assert.match(diffReason("arquivo fora do repositório"), /fora do repositório/i);
  assert.equal(diffReason("algo novo"), "Não consegui ler as mudanças: algo novo.");
});

test("pasta do painel: a do terminal se for do mesmo repositório, senão a raiz do arquivo", () => {
  assert.equal(diffFolder("C:\\r\\web", "C:/r"), "C:\\r\\web");
  assert.equal(diffFolder("c:\\r", "C:/r"), "c:\\r");
  assert.equal(diffFolder("C:\\r2", "C:/r"), "C:\\r");
  assert.equal(diffFolder("", "//wsl.localhost/Debian/home/r"), "\\\\wsl.localhost\\Debian\\home\\r");
  assert.equal(diffFolder("/Users/b/x", "/Users/b/r"), "/Users/b/r");
});

test("edição gravada como diff (Codex, OpenCode): conta, mostra e assume quando foi cortada", () => {
  const b = (input: unknown): ChatBlock => ({ kind: "tool", tool: "Edit", has_result: true, input: JSON.stringify(input) });
  const um = b({ file_path: "a.go", patch: "--- a/a.go\n+++ b/a.go\n@@ -1,2 +1,2 @@\n ctx\n-velho\n--- sql\n+novo\n\\ No newline at end of file\n" });
  assert.deepEqual(editStatOf(um), { add: 1, del: 2 });
  assert.deepEqual(editStat(um), { add: 1, del: 2 });
  assert.deepEqual(recordedEdits([um]).parts[0].map((l) => l.kind + l.text), ["ctxctx", "delvelho", "del-- sql", "addnovo"]);
  const cortada = b({ file_path: "a.go", patch_cut: true });
  assert.equal(editStatOf(cortada), null);
  assert.equal(recordedEdits([cortada]).missing, 1);
});
