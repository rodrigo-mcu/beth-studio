import { test } from "node:test";
import assert from "node:assert/strict";
import { announceNativeMic, micMode, nativeRecording, toggleNativeMic } from "../src/lib/phoneNative.ts";

function appWindow(extra: Record<string, unknown> = {}) {
  const posted: string[] = [];
  return { w: { ReactNativeWebView: { postMessage: (m: string) => void posted.push(m) }, ...extra }, posted };
}

test("navegador comum: o microfone é o da página", () => {
  assert.equal(micMode({}), "web");
  assert.equal(micMode(null), "web");
  const w = {};
  announceNativeMic(w);
  assert.equal(nativeRecording(w), false);
});

test("app antigo (microfone na barra de cima): a página esconde o seu, um microfone só", () => {
  const { w, posted } = appWindow();
  assert.equal(micMode(w), "none");
  announceNativeMic(w);
  assert.deepEqual(posted, [], "não pede ao app antigo para tirar o microfone dele");
});

test("app novo: o botão da página grava pelo app e o app tira o de cima", () => {
  const { w, posted } = appWindow({ __bethAppMic: true });
  assert.equal(micMode(w), "native");
  announceNativeMic(w);
  assert.equal(toggleNativeMic(w), true);
  assert.deepEqual(posted.map((m) => JSON.parse(m)), [{ beth: "mic-ready" }, { beth: "mic" }]);
  assert.equal(nativeRecording(w), false);
  (w as Record<string, unknown>).__bethAppRec = true;
  assert.equal(nativeRecording(w), true);
});

test("só o valor true liga o modo do app", () => {
  assert.equal(micMode(appWindow({ __bethAppMic: "true" }).w), "none");
  assert.equal(micMode({ ReactNativeWebView: {} as never, __bethAppMic: true }), "web");
});
