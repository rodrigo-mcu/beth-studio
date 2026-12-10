import { test } from "node:test";
import assert from "node:assert/strict";
import {
  announceCaps,
  announceNativeMic,
  micMode,
  nativeMenu,
  nativeQueue,
  nativeRecording,
  openNativeServer,
  openNativeTakes,
  resetCapsForTest,
  toggleNativeMic,
} from "../src/lib/phoneNative.ts";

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

// --- uma tarja só: o menu do app no ⋮ da página

test("navegador comum: sem menu do app, nada é mandado", () => {
  resetCapsForTest();
  assert.equal(nativeMenu({}), false);
  assert.deepEqual(nativeQueue({}), { waiting: 0, failed: 0, ready: 0 });
  assert.equal(announceCaps(true, "#14203a", {}), false);
  assert.equal(openNativeTakes({}), false);
  assert.equal(openNativeServer({}), false);
});

test("app antigo (0.2.6, sem __bethAppMenu): a página não mostra os itens do app nem fala de menu", () => {
  resetCapsForTest();
  const { w, posted } = appWindow({ __bethAppMic: true });
  assert.equal(nativeMenu(w), false);
  assert.equal(announceCaps(true, "#14203a", w), false);
  assert.equal(openNativeTakes(w), false);
  assert.equal(openNativeServer(w), false);
  assert.deepEqual(posted, [], "o app antigo continua com a barra e o menu dele");
});

test("app novo: caps diz se a tela tem o ⋮, e os itens chamam as ações do app", () => {
  resetCapsForTest();
  const { w, posted } = appWindow({ __bethAppMic: true, __bethAppMenu: true });
  assert.equal(nativeMenu(w), true);
  assert.equal(announceCaps(true, "#14203a", w), true);
  assert.equal(announceCaps(false, "#14203a", w), true);
  // troca de tema: repete o último menu com a cor nova
  assert.equal(announceCaps(null, "#eef2f9", w), true);
  assert.equal(openNativeTakes(w), true);
  assert.equal(openNativeServer(w), true);
  assert.deepEqual(
    posted.map((m) => JSON.parse(m)),
    [
      { beth: "caps", menu: true, bg: "#14203a" },
      { beth: "caps", menu: false, bg: "#14203a" },
      { beth: "caps", menu: false, bg: "#eef2f9" },
      { beth: "takes" },
      { beth: "server" },
    ],
  );
});

test("troca de tema antes de a página dizer a tela: não manda nada", () => {
  resetCapsForTest();
  const { w, posted } = appWindow({ __bethAppMenu: true });
  assert.equal(announceCaps(null, "#14203a", w), false);
  assert.deepEqual(posted, []);
});

test("fila do app: só números válidos, e só com o menu do app", () => {
  const { w } = appWindow({ __bethAppMenu: true, __bethAppQueue: { waiting: 3, failed: 1, ready: 2.7 } });
  assert.deepEqual(nativeQueue(w), { waiting: 3, failed: 1, ready: 2 });
  assert.deepEqual(nativeQueue(appWindow({ __bethAppMenu: true, __bethAppQueue: { waiting: "3", failed: -1, ready: NaN } }).w), { waiting: 0, failed: 0, ready: 0 });
  assert.deepEqual(nativeQueue(appWindow({ __bethAppMenu: true, __bethAppQueue: null }).w), { waiting: 0, failed: 0, ready: 0 });
  assert.deepEqual(nativeQueue(appWindow({ __bethAppQueue: { waiting: 3 } }).w), { waiting: 0, failed: 0, ready: 0 });
  assert.equal(nativeMenu(appWindow({ __bethAppMenu: "true" }).w), false, "só o valor true");
});
