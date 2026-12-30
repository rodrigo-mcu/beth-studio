import { test } from "node:test";
import assert from "node:assert/strict";
import { extractUserImages, localImagePath, stepIndex } from "../src/lib/chatImages.ts";

test("extractUserImages: markdown e caminho solto, sem repetir", () => {
  const t = "olha ![image](C:/tmp/bethstudio/clipboard-images/a.png) e C:\\x\\b.jpg ![](C:/tmp/bethstudio/clipboard-images/a.png)";
  assert.deepEqual(extractUserImages(t), ["C:/tmp/bethstudio/clipboard-images/a.png", "C:\\x\\b.jpg"]);
});
test("localImagePath: recusa remoto, relativo, .. e extensão errada", () => {
  assert.equal(localImagePath("https://x/a.png"), null);
  assert.equal(localImagePath("a/b.png"), null);
  assert.equal(localImagePath("C:/a/../b.png"), null);
  assert.equal(localImagePath("C:/a/b.txt"), null);
  assert.equal(localImagePath("/mnt/c/Users/x/p.PNG"), "C:\\Users\\x\\p.PNG");
  assert.equal(localImagePath("\\\\wsl$\\Ubuntu\\home\\p.png"), "\\\\wsl$\\Ubuntu\\home\\p.png");
});
test("stepIndex dá a volta", () => {
  assert.equal(stepIndex(0, 3, -1), 2);
  assert.equal(stepIndex(2, 3, 1), 0);
  assert.equal(stepIndex(0, 0, 1), 0);
});

import { hideImageMarkdown } from "../src/lib/chatImages.ts";

test("localImagePath: barras da unidade, file:/// e /mnt/c convertido", () => {
  assert.equal(localImagePath("C:/tmp/bethstudio/clipboard-images/clipboard-1866x885-1796418901218.png"), "C:/tmp/bethstudio/clipboard-images/clipboard-1866x885-1796418901218.png");
  assert.equal(localImagePath("<C:\\tmp\\a b.png>"), "C:\\tmp\\a b.png");
  assert.equal(localImagePath("file:///C:/tmp/a.png"), "C:/tmp/a.png");
  assert.equal(localImagePath("/mnt/c/tmp/bethstudio/clipboard-images/a.png"), "C:\\tmp\\bethstudio\\clipboard-images\\a.png");
  assert.equal(localImagePath("/mnt/data/a.png"), null);
});
test("hideImageMarkdown: tira só o ![..](imagem local) mostrada e arruma os espaços", () => {
  const t = "acho que o problema ![image](C:/tmp/x/a.png)\n![image](C:/tmp/x/b.png) fim";
  assert.equal(hideImageMarkdown(t, () => true), "acho que o problema\nfim");
  assert.equal(hideImageMarkdown(t, (p) => p.endsWith("b.png")), "acho que o problema ![image](C:/tmp/x/a.png)\nfim");
  assert.equal(hideImageMarkdown("![image](C:/tmp/x/a.png)", () => true), "");
  assert.equal(hideImageMarkdown("![x](https://a/b.png) ok", () => true), "![x](https://a/b.png) ok");
  assert.equal(hideImageMarkdown("sem imagem", () => true), "sem imagem");
});

test("hideImageMarkdown: o \"Imagem: \" que o Studio põe na frente some junto com a imagem", () => {
  const img = "![image](C:/tmp/x/a.png)";
  assert.equal(hideImageMarkdown(`Imagem: ${img}\nveja isto`, () => true), "veja isto");
  assert.equal(hideImageMarkdown(`Imagem: ${img}`, () => true), "");
  assert.equal(hideImageMarkdown(`Imagem: ${img} oi`, () => false), `Imagem: ${img} oi`);
  assert.equal(hideImageMarkdown(`Imagem: a de baixo ${img}`, () => true), "Imagem: a de baixo");
});
