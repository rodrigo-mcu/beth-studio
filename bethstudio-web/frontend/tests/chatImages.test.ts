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
