import { test } from "node:test";
import assert from "node:assert/strict";
import { chatImageURL, imageFilesFrom, imageProblem, insertAtSelection, pruneChips, removeChip, type ChatChip } from "../src/lib/chatAttach.ts";

const file = (type: string, name = "x") => ({ type, name, size: 3 }) as unknown as File;
const item = (kind: string, type: string, f: File | null) => ({ kind, type, getAsFile: () => f });

test("imagem colada vira arquivo; texto puro não", () => {
  const png = file("image/png", "image.png");
  assert.deepEqual(imageFilesFrom({ items: [item("file", "image/png", png)] }), [png]);
  assert.deepEqual(imageFilesFrom({ items: [item("string", "text/plain", null)] }), []);
  assert.deepEqual(imageFilesFrom({ items: [item("file", "application/pdf", file("application/pdf", "a.pdf"))] }), []);
  assert.equal(imageFilesFrom({ files: [file("", "foto.JPG")] }).length, 1); // soltar: só a extensão
});

test("recusa imagem vazia ou grande", () => {
  assert.match(imageProblem({ size: 0, name: "a.png" })!, /vazia/);
  assert.match(imageProblem({ size: 26 * 1024 * 1024 })!, /25 MB/);
  assert.equal(imageProblem({ size: 10 }), null);
});

test("a URL do chat não cola no terminal", () => {
  assert.equal(chatImageURL(4), "/api/paste-image?pane_id=4&nopaste=1");
});

const T = "![image](C:/tmp/bethstudio/clipboard-images/clipboard-2x2-1.png)";
const W = "![image](/mnt/c/tmp/bethstudio/clipboard-images/clipboard-2x2-1.png)";

test("insere no cursor com espaços; WSL mantém o caminho /mnt devolvido", () => {
  assert.deepEqual(insertAtSelection("", 0, 0, T), { value: T + " ", cursor: T.length + 1 });
  const r = insertAtSelection("olhe isto", 9, 9, T);
  assert.equal(r.value, `olhe isto ${T} `);
  const m = insertAtSelection("ab cd", 2, 2, W);
  assert.equal(m.value, `ab ${W} cd`);
  assert.equal(m.value.slice(m.cursor), "cd");
  assert.equal(insertAtSelection("abXYcd", 2, 4, T).value, `ab ${T} cd`); // troca a seleção
});

test("tirar o chip remove o texto dele do campo", () => {
  const chips: ChatChip[] = [
    { id: 1, text: T, thumb: "blob:1", name: "a" },
    { id: 2, text: W, thumb: "blob:2", name: "b" },
  ];
  const draft = `veja ${T} e ${W} ok`;
  const r = removeChip(chips, draft, 1);
  assert.equal(r.draft, `veja e ${W} ok`);
  assert.deepEqual(r.chips.map((c) => c.id), [2]);
  assert.equal(removeChip(r.chips, r.draft, 2).draft, "veja e ok");
  assert.deepEqual(removeChip(chips, draft, 99), { chips, draft });
});

test("apagar o texto à mão tira o chip", () => {
  const chips: ChatChip[] = [{ id: 1, text: T, thumb: "b", name: "a" }];
  assert.equal(pruneChips(chips, `x ${T}`), chips);
  assert.deepEqual(pruneChips(chips, "x"), []);
});
