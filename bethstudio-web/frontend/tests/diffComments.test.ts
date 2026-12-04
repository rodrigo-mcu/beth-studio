import { test } from "node:test";
import assert from "node:assert/strict";
import {
  MAX_PER_FOLDER,
  MAX_QUOTE_LINES,
  MAX_RANGE_LINES,
  MAX_TEXT,
  addComment,
  buildPrompt,
  clearFolder,
  commentLabel,
  commentsByRow,
  countFolder,
  emptyStore,
  folderComments,
  locateComment,
  makeComment,
  parseStore,
  plural,
  quoteRows,
  reanchor,
  removeComment,
  selectRange,
  sendOptions,
  updateComment,
} from "../src/lib/diffComments.ts";
import { parseUnifiedDiff } from "../src/lib/worktree.ts";

const PATCH = [
  "diff --git a/a.ts b/a.ts",
  "--- a/a.ts",
  "+++ b/a.ts",
  "@@ -1,4 +1,5 @@",
  " um",
  "-dois",
  "+dois novo",
  "+dois e meio",
  " tres",
  "@@ -20,2 +21,2 @@",
  " vinte",
  "+vinte e um",
].join("\n");
const lines = parseUnifiedDiff(PATCH);
// indices: 0 hunk, 1 um, 2 -dois, 3 +dois novo, 4 +dois e meio, 5 tres, 6 hunk, 7 vinte, 8 +vinte e um

test("selectRange: pula cabecalhos, aceita sentido inverso e limita", () => {
  assert.deepEqual(selectRange(lines, 3, 5), [3, 4, 5]);
  assert.deepEqual(selectRange(lines, 5, 3), [3, 4, 5]);
  assert.deepEqual(selectRange(lines, 5, 8), [5, 7, 8]);
  assert.deepEqual(selectRange(lines, 0, 1), [1]);
  assert.deepEqual(selectRange(lines, 6, 6), []);
  const big = parseUnifiedDiff("@@ -1,99 +1,99 @@\n" + Array.from({ length: 99 }, (_, i) => "+l" + i).join("\n"));
  assert.equal(selectRange(big, 1, 99).length, MAX_RANGE_LINES);
});

test("quoteRows e rotulo: linhas novas, removidas e faixas", () => {
  const c1 = makeComment("a.ts", quoteRows(lines, [3]), "x", 1, "i1");
  assert.equal(commentLabel(c1), "a.ts:2");
  const c2 = makeComment("a.ts", quoteRows(lines, [3, 4, 5]), "x", 1, "i2");
  assert.equal(commentLabel(c2), "a.ts:2-4");
  const c3 = makeComment("a.ts", quoteRows(lines, [2]), "x", 1, "i3");
  assert.equal(commentLabel(c3), "a.ts:2 (linha removida)");
  const c4 = makeComment("a.ts", quoteRows(lines, [2, 3]), "x", 1, "i4");
  assert.equal(commentLabel(c4), "a.ts:2");
});

test("makeComment limita o texto e tira espacos das pontas", () => {
  const c = makeComment("a.ts", quoteRows(lines, [1]), "  oi  \n", 5, "k");
  assert.equal(c.text, "oi");
  const g = makeComment("a.ts", quoteRows(lines, [1]), "x".repeat(MAX_TEXT + 50), 5, "k");
  assert.equal(g.text.length, MAX_TEXT);
});

test("locateComment: acha pelo conteudo mesmo com o diff mudado", () => {
  const c = makeComment("a.ts", quoteRows(lines, [3, 4]), "t", 1, "k");
  assert.equal(locateComment(lines, c), 3);
  // diff novo: linhas deslocadas por 10
  const moved = parseUnifiedDiff(PATCH.replace("@@ -1,4 +1,5 @@", "@@ -11,4 +11,5 @@"));
  assert.equal(locateComment(moved, c), 3);
  const r = reanchor([c], moved)[0];
  assert.equal(r.stale, false);
  assert.equal(r.lines[0].no, 12);
  assert.equal(commentLabel(r), "a.ts:12-13");
});

test("locateComment: mesma linha repetida prefere a mais proxima do numero antigo", () => {
  const p = parseUnifiedDiff("@@ -1,6 +1,6 @@\n+x\n a\n b\n@@ -50,3 +50,3 @@\n+x\n a");
  const c = makeComment("f", [{ side: "new", no: 50, text: "x", kind: "add" }], "t", 1, "k");
  const idx = locateComment(p, c);
  assert.equal(p[idx].newNo, 50);
});

test("reanchor: nao acha = desatualizado, mas nao some", () => {
  const c = makeComment("a.ts", quoteRows(lines, [3]), "t", 1, "k");
  const other = parseUnifiedDiff("@@ -1,1 +1,1 @@\n+outra coisa");
  const r = reanchor([c], other);
  assert.equal(r.length, 1);
  assert.equal(r[0].stale, true);
  assert.equal(r[0].lines[0].text, "dois novo");
  // e volta a ficar valido se a linha reaparece
  assert.equal(reanchor(r, lines)[0].stale, false);
});

test("commentsByRow agrupa na ultima linha da faixa e separa os desatualizados", () => {
  const a = makeComment("a.ts", quoteRows(lines, [3, 4]), "a", 1, "a");
  const b = makeComment("a.ts", [{ side: "new", no: 9, text: "sumiu", kind: "add" }], "b", 2, "b");
  const { rows, stale } = commentsByRow(reanchor([a, b], lines), lines);
  assert.deepEqual([...rows.keys()], [4]);
  assert.equal(rows.get(4)?.[0].id, "a");
  assert.deepEqual(stale.map((c) => c.id), ["b"]);
});

test("loja: adiciona, edita, remove, conta e limpa por pasta", () => {
  let s = emptyStore();
  const a = makeComment("a.ts", quoteRows(lines, [1]), "um", 1, "a");
  const b = makeComment("b.ts", quoteRows(lines, [5]), "dois", 2, "b");
  s = addComment(s, "C:\\Proj", a);
  s = addComment(s, "C:\\Proj", b);
  s = addComment(s, "C:\\Outra", makeComment("z", quoteRows(lines, [1]), "z", 3, "z"));
  assert.equal(countFolder(s, "C:\\Proj"), 2);
  assert.equal(countFolder(s, "c:\\proj\\"), 2, "chave da pasta ignora maiusculas e barra final no Windows");
  assert.equal(folderComments(s, "C:\\Proj", "a.ts").length, 1);
  s = updateComment(s, "C:\\Proj", "a", "novo texto");
  assert.equal(folderComments(s, "C:\\Proj")[0].text, "novo texto");
  s = removeComment(s, "C:\\Proj", "b");
  assert.equal(countFolder(s, "C:\\Proj"), 1);
  s = clearFolder(s, "C:\\Proj");
  assert.equal(countFolder(s, "C:\\Proj"), 0);
  assert.equal(countFolder(s, "C:\\Outra"), 1);
});

test("loja: limite por pasta", () => {
  let s = emptyStore();
  for (let i = 0; i < MAX_PER_FOLDER + 5; i++) s = addComment(s, "/p", makeComment("f", quoteRows(lines, [1]), "t", i, "id" + i));
  assert.equal(countFolder(s, "/p"), MAX_PER_FOLDER);
});

test("parseStore: lixo vira vazio; itens ruins sao descartados", () => {
  assert.deepEqual(parseStore(null), emptyStore());
  assert.deepEqual(parseStore("{nao json"), emptyStore());
  assert.deepEqual(parseStore('{"v":1,"folders":{"/p":[{"id":"a"},{"id":"b","file":"f","text":"t","at":1,"lines":[{"side":"new","no":3,"text":"x","kind":"add"}]}]}}').folders["/p"].map((c) => c.id), ["b"]);
});

test("buildPrompt: instrucao, arquivo:linhas, citacao e comentario", () => {
  const a = makeComment("src/a.ts", quoteRows(lines, [3, 4]), "Troque por const.", 1, "a");
  const b = makeComment("src/b.ts", quoteRows(lines, [2]), "Por que apagou?", 2, "b");
  const { text, omitted } = buildPrompt([a, b]);
  assert.equal(omitted, 0);
  assert.ok(text.startsWith("Revise estes comentários sobre as mudanças atuais e corrija o que fizer sentido:\n"));
  assert.ok(text.includes("1. src/a.ts:2-3\n> dois novo\n> dois e meio\nComentário: Troque por const."));
  assert.ok(text.includes("2. src/b.ts:2 (linha removida)\n> dois\nComentário: Por que apagou?"));
});

test("buildPrompt: ordena por arquivo e linha, marca desatualizado, limita citacao", () => {
  const many = parseUnifiedDiff("@@ -1,30 +1,30 @@\n" + Array.from({ length: 30 }, (_, i) => "+linha" + i).join("\n"));
  const q = makeComment("z.ts", quoteRows(many, many.map((_, i) => i).filter((i) => i > 0 && i <= 30)), "grande", 1, "q");
  const late = makeComment("a.ts", quoteRows(lines, [8]), "tarde", 2, "late");
  const early = makeComment("a.ts", quoteRows(lines, [3]), "cedo", 3, "early");
  const stale = { ...makeComment("a.ts", [{ side: "new" as const, no: 99, text: "velha", kind: "add" as const }], "velho", 4, "st"), stale: true };
  const { text } = buildPrompt([q, late, early, stale]);
  const order = ["a.ts:2", "a.ts:22", "a.ts:99", "z.ts:1-"].map((s) => text.indexOf(s));
  assert.ok(order.every((n) => n >= 0), text);
  assert.deepEqual([...order].sort((x, y) => x - y), order);
  assert.ok(text.includes("a.ts:99 [desatualizado: o trecho mudou desde o comentário]"));
  assert.ok(text.includes(`(+${30 - MAX_QUOTE_LINES} linhas)`));
});

test("buildPrompt: corta o excesso e diz quantos ficaram de fora", () => {
  const cs = Array.from({ length: 40 }, (_, i) => makeComment("f.ts", quoteRows(lines, [3]), "c".repeat(MAX_TEXT), i, "c" + i));
  const { text, omitted } = buildPrompt(cs);
  assert.ok(omitted > 0 && omitted < 40);
  assert.ok(text.includes(`${omitted} comentário`));
  assert.ok(text.length < 70000);
});

test("sendOptions: fila so com a opcao ligada; permissao pendente bloqueia o envio direto", () => {
  assert.deepEqual(sendOptions("ready", false), { now: true, queue: false, note: "" });
  assert.deepEqual(sendOptions("running", false), { now: true, queue: false, note: "" });
  const run = sendOptions("running", true);
  assert.equal(run.now, true);
  assert.equal(run.queue, true);
  const wait = sendOptions("waiting", true);
  assert.equal(wait.now, false);
  assert.equal(wait.queue, true);
  const wait2 = sendOptions("waiting", false);
  assert.equal(wait2.now, false);
  assert.equal(wait2.queue, false);
  assert.ok(wait2.note.length > 0);
});

test("plural", () => {
  assert.equal(plural(0), "0 comentários");
  assert.equal(plural(1), "1 comentário");
  assert.equal(plural(3), "3 comentários");
});
