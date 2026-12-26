import { test } from "node:test";
import assert from "node:assert/strict";
import { citedFiles, FileBook, fileSize, type FileInfo } from "../src/lib/chatPaths.ts";

test("arquivos citados: o caso real dos vídeos", () => {
  const md = "Prontos:\n- Em pé: `A:\\mnt\\kingston\\videos\\eclusa-em-pe.mp4`\n- Deitado: `A:\\mnt\\kingston\\videos\\eclusa-deitada.mp4`";
  assert.deepEqual(citedFiles(md), ["A:\\mnt\\kingston\\videos\\eclusa-em-pe.mp4", "A:\\mnt\\kingston\\videos\\eclusa-deitada.mp4"]);
});

test("arquivos citados: formas de escrever", () => {
  assert.deepEqual(citedFiles("em /mnt/kingston/tmp/x.png, e [relatório](docs/meu%20rel.pdf)."), ["docs/meu%20rel.pdf", "/mnt/kingston/tmp/x.png"]);
  assert.deepEqual(citedFiles("[a](<C:/minha pasta/a b.pdf>)"), ["C:/minha pasta/a b.pdf"]);
  assert.deepEqual(citedFiles("```\nC:\\saida\\final.zip\n```"), ["C:\\saida\\final.zip"]);
  assert.deepEqual(citedFiles("`~/v.mp4` e **`folha.pdf`**"), ["~/v.mp4", "folha.pdf"]);
  assert.deepEqual(citedFiles("veja `/srv/a.go:12` e `docs/LEIA.md`"), ["docs/LEIA.md", "/srv/a.go"]);
});

test("arquivos citados: o que não é arquivo", () => {
  for (const s of ["https://site.com/v.mp4", "[x](https://site.com/v.mp4)", "`src/lib/a.ts`", "`README.md`", "`npm run build`", "`*.mp4`", "`../fora.pdf`", "versão 1.2.3", "`/compactar`", "e/ou.", "`rode node a.js e b.pdf`"])
    assert.deepEqual(citedFiles(s), [], s);
});

test("arquivos citados: cada item é um trecho literal da mensagem", () => {
  const md = "`C:\\a b\\v.mp4:3` (/x/y.pdf). [z](z.png)";
  for (const p of citedFiles(md)) assert.ok(md.includes(p), p);
  assert.equal(citedFiles(md).length, 3);
});

test("tamanho em português", () => {
  assert.equal(fileSize(12), "12 bytes");
  assert.equal(fileSize(8075338), "7,7 MB");
  assert.equal(fileSize(54800235), "52 MB");
});

test("pergunta ao PC em lotes, guarda e tenta de novo só o que faltou", async () => {
  let now = 0;
  const asked: string[][] = [];
  const b = new FileBook((p) => (asked.push(p), Promise.resolve(p.map((raw): FileInfo => ({ raw, state: raw === "x" ? "missing" : "ok" })))), () => now);
  b.want(["a", "x"]);
  b.want(["b"]);
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(asked, [["a", "x", "b"]]);
  b.want(["a", "x"]);
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(asked.length, 1);
  now = 31_000;
  b.want(["a", "x"]);
  await new Promise((r) => setTimeout(r, 5));
  assert.deepEqual(asked[1], ["x"]);
});

test("PC antigo (404): pergunta uma vez e para", async () => {
  let n = 0;
  const b = new FileBook(() => (n++, Promise.reject(Object.assign(new Error("HTTP 404"), { status: 404 }))));
  b.want(["a"]);
  await new Promise((r) => setTimeout(r, 5));
  b.want(["b"]);
  await new Promise((r) => setTimeout(r, 5));
  assert.equal(n, 1);
});
