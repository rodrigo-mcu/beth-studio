import { test } from "node:test";
import assert from "node:assert/strict";
import { clearPcInputKeys, loadPcInputPref, pcInputLabel, pcInputOffer, pcInputPreview, savePcInputPref } from "../src/lib/pcInput.ts";

test("caixa do PC: o que aparece acima do campo", () => {
  assert.equal(pcInputOffer(null), null);
  assert.equal(pcInputOffer({ kind: "empty", text: "" }), null);
  assert.equal(pcInputOffer({ kind: "suggestion", text: "   " }), null);
  assert.deepEqual(pcInputOffer({ kind: "suggestion", text: " roda os testes " }), { kind: "suggestion", text: "roda os testes" });
  assert.deepEqual(pcInputOffer({ kind: "draft", text: "meu texto" }), { kind: "draft", text: "meu texto" });
  // já trazido para o campo do celular (Editar): some
  assert.equal(pcInputOffer({ kind: "draft", text: "meu texto" }, "meu texto "), null);
  assert.equal(pcInputLabel("draft"), "Na caixa do PC");
  assert.equal(pcInputLabel("suggestion"), "Sugestão");
});

test("caixa do PC: texto longo trunca e abre", () => {
  const long = "a".repeat(300);
  const cut = pcInputPreview(long, false);
  assert.equal(cut.cut, true);
  assert.equal(Array.from(cut.text).length, 141);
  assert.ok(cut.text.endsWith("…"));
  assert.deepEqual(pcInputPreview(long, true), { text: long, cut: false });
  assert.deepEqual(pcInputPreview("linha um\nlinha dois", false), { text: "linha um ⏎ linha dois", cut: false });
  assert.deepEqual(pcInputPreview("linha um\nlinha dois", true), { text: "linha um\nlinha dois", cut: false });
});

test("caixa do PC: apagar sem Esc nem Ctrl+C, uma volta por linha", () => {
  assert.equal(clearPcInputKeys("oi"), "\x05\x15\x1b[3~" + "\x05\x15\x7f" + "\x05\x15");
  const three = clearPcInputKeys("a\nb\nc");
  assert.equal(three, "\x05\x15\x1b[3~".repeat(3) + "\x05\x15\x7f".repeat(3) + "\x05\x15");
  assert.ok(!three.includes("\x03"));
  assert.ok(!/\x1b(?!\[3~)/.test(three));
});

test("caixa do PC: ligado por padrão, a escolha fica guardada", () => {
  const m = new Map<string, string>();
  const store = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  assert.equal(loadPcInputPref(store), true);
  savePcInputPref(false, store);
  assert.equal(loadPcInputPref(store), false);
  savePcInputPref(true, store);
  assert.equal(loadPcInputPref(store), true);
});
