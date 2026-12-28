import { test } from "node:test";
import assert from "node:assert/strict";
import { clampZoom, fitImage, isDoubleTap, loadTextZoom, pinchZoom, pointIn, saveTextZoom, scrollBy, stepZoom, toggleZoom, ZOOM, zoomKind } from "../src/phone/zoom.ts";

test("faixas: texto 80 a 300, imagem até 6x ou mais, PDF até 4x ou mais, padrão 100", () => {
  assert.deepEqual([ZOOM.text.min, ZOOM.text.max], [80, 300]);
  assert.ok(ZOOM.image.min === 100 && ZOOM.image.max >= 600);
  assert.ok(ZOOM.pdf.min === 100 && ZOOM.pdf.max >= 400);
  assert.equal(clampZoom(10, ZOOM.text), 80);
  assert.equal(clampZoom(999, ZOOM.text), 300);
  assert.equal(clampZoom(NaN, ZOOM.text), 100);
});

test("vídeo e áudio não têm zoom; tipo desconhecido abre como texto", () => {
  assert.equal(zoomKind("video"), null);
  assert.equal(zoomKind("audio"), null);
  assert.equal(zoomKind("image"), "image");
  assert.equal(zoomKind("pdf"), "pdf");
  assert.equal(zoomKind("text"), "text");
  assert.equal(zoomKind(undefined), "text");
});

test("botões: vão ao próximo degrau, também depois de uma pinça, e param no limite", () => {
  assert.equal(stepZoom(100, ZOOM.text, 1), 110);
  assert.equal(stepZoom(100, ZOOM.text, -1), 90);
  assert.equal(stepZoom(137, ZOOM.text, 1), 140);
  assert.equal(stepZoom(137, ZOOM.text, -1), 130);
  assert.equal(stepZoom(300, ZOOM.text, 1), 300);
  assert.equal(stepZoom(80, ZOOM.text, -1), 80);
  assert.equal(stepZoom(137, ZOOM.pdf, 1), 150);
});

test("pinça: segue a distância dos dedos, dentro da faixa", () => {
  assert.equal(pinchZoom(100, 100, 150, ZOOM.text), 150);
  assert.equal(pinchZoom(200, 200, 100, ZOOM.image), 100);
  assert.equal(pinchZoom(200, 100, 1000, ZOOM.image), ZOOM.image.max);
  assert.equal(pinchZoom(120, 0, 50, ZOOM.text), 120); // dedos no mesmo ponto
});

test("zoom em torno de um ponto: o que estava sob os dedos continua lá", () => {
  const before = { left: 0, top: -100, width: 400, height: 800 };
  const p = { x: 100, y: 300 };
  const at = pointIn(before, p);
  assert.deepEqual(at, { x: 0.25, y: 0.5 });
  const after = { left: 0, top: -100, width: 800, height: 1600 };
  const d = scrollBy(after, at, p);
  assert.deepEqual(d, { x: 100, y: 400 });
  // rolado, o ponto volta para debaixo dos dedos
  assert.equal(after.left - d.x + at.x * after.width, p.x);
  assert.equal(after.top - d.y + at.y * after.height, p.y);
});

test("elemento sem tamanho não gera NaN", () => {
  assert.deepEqual(pointIn({ left: 5, top: 5, width: 0, height: 0 }, { x: 10, y: 10 }), { x: 0, y: 0 });
});

test("imagem: em 100% cabe na tela sem crescer além do próprio tamanho", () => {
  assert.deepEqual(fitImage(3000, 1500, 300, 600, 100), { w: 300, h: 150 });
  assert.deepEqual(fitImage(100, 50, 300, 600, 100), { w: 100, h: 50 });
  assert.deepEqual(fitImage(3000, 1500, 300, 600, 600), { w: 1800, h: 900 });
  assert.equal(fitImage(0, 0, 300, 600, 100), null);
});

test("toque duplo: alterna ajustar e ampliar", () => {
  assert.equal(toggleZoom(100), 250);
  assert.equal(toggleZoom(250), 100);
  assert.equal(toggleZoom(130), 100);
  const a = { x: 50, y: 50, t: 1000 };
  assert.equal(isDoubleTap(a, { x: 60, y: 55, t: 1250 }), true);
  assert.equal(isDoubleTap(a, { x: 60, y: 55, t: 1500 }), false);
  assert.equal(isDoubleTap(a, { x: 150, y: 55, t: 1100 }), false);
  assert.equal(isDoubleTap(null, a), false);
});

test("tamanho do texto lembrado; valor estranho ou sem armazenamento volta a 100", () => {
  const m = new Map<string, string>();
  const store = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  assert.equal(loadTextZoom(store), 100);
  saveTextZoom(163.6, store);
  assert.equal(loadTextZoom(store), 164);
  for (const bad of ["", "abc", "null"]) {
    m.set([...m.keys()][0], bad);
    assert.equal(loadTextZoom(store), 100);
  }
  m.set([...m.keys()][0], "9999");
  assert.equal(loadTextZoom(store), 300);
  const broken = { getItem: () => { throw new Error(); }, setItem: () => { throw new Error(); } };
  assert.equal(loadTextZoom(broken), 100);
  assert.doesNotThrow(() => saveTextZoom(120, broken));
});
