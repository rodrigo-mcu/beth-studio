import { test } from "node:test";
import assert from "node:assert/strict";
import {
  announceCaps,
  announceNativeMic,
  announceNativeRecUi,
  announceNativeSwitch,
  nativeDraft,
  nativeHidden,
  nativeSwitch,
  postNativeDraft,
  appStart,
  backToNativeList,
  cancelNativeMic,
  nativeList,
  setCapsTheme,
  micMode,
  nativeMenu,
  nativeQueue,
  nativeRecInfo,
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

test("lista nativa: o # da URL só vale dentro do app", () => {
  // navegador comum: nada muda, mesmo com # na URL
  assert.deepEqual(appStart("#pane=12", {}), { pane: null, launch: false, grid: false, panel: false });
  const { w } = appWindow();
  assert.deepEqual(appStart("#pane=12", w), { pane: 12, launch: false, grid: false, panel: false });
  assert.deepEqual(appStart("#launch", w), { pane: null, launch: true, grid: false, panel: false });
  assert.deepEqual(appStart("#grid", w), { pane: null, launch: false, grid: true, panel: false });
  assert.deepEqual(appStart("#pane=abc", w), { pane: null, launch: false, grid: false, panel: false });
  assert.deepEqual(appStart("#pair=xyz", w), { pane: null, launch: false, grid: false, panel: false });
  assert.deepEqual(appStart("", w), { pane: null, launch: false, grid: false, panel: false });
});

test("lista nativa: Voltar manda {beth:list} só para o app que tem a lista", () => {
  const old = appWindow({ __bethAppMenu: true });
  assert.equal(nativeList(old.w), false);
  assert.equal(backToNativeList(old.w), false, "app sem lista nativa: a página volta para a lista dela");
  assert.deepEqual(old.posted, []);
  const app = appWindow({ __bethAppMenu: true, __bethAppList: true });
  assert.equal(nativeList(app.w), true);
  assert.equal(backToNativeList(app.w), true);
  assert.deepEqual(app.posted.map((m) => JSON.parse(m)), [{ beth: "list" }]);
  assert.equal(backToNativeList({ __bethAppList: true }), false, "navegador comum");
});

test("caps leva o tema escolhido (para a lista nativa seguir), só com id válido", () => {
  resetCapsForTest();
  const { w, posted } = appWindow({ __bethAppMenu: true });
  setCapsTheme("dracula");
  announceCaps(true, "#282a36", w);
  setCapsTheme("<script>");
  announceCaps(null, "#282a36", w);
  assert.deepEqual(
    posted.map((m) => JSON.parse(m)),
    [
      { beth: "caps", menu: true, bg: "#282a36", theme: "dracula" },
      { beth: "caps", menu: true, bg: "#282a36" },
    ],
  );
  resetCapsForTest();
});

// --- gravação em tela cheia

test("gravação em tela cheia: app antigo não sabe cancelar; o novo diz início, erro e aceita cancelar", () => {
  const old = appWindow({ __bethAppMic: true, __bethAppRec: true });
  assert.equal(nativeRecInfo(old.w), null);
  assert.equal(cancelNativeMic(old.w), false);
  assert.deepEqual(old.posted, []);
  const app = appWindow({ __bethAppMic: true, __bethAppRec: true, __bethAppRecInfo: { startedAt: 1000, error: " " } });
  assert.deepEqual(nativeRecInfo(app.w), { startedAt: 1000, error: null });
  assert.equal(cancelNativeMic(app.w), true);
  assert.equal(announceNativeRecUi(true, app.w), true);
  assert.deepEqual(app.posted.map((m) => JSON.parse(m)), [{ beth: "mic-cancel" }, { beth: "rec-ui", on: true }]);
  assert.deepEqual(nativeRecInfo(appWindow({ __bethAppMic: true, __bethAppRecInfo: { startedAt: "x", error: "sem som" } }).w), { startedAt: null, error: "sem som" });
  assert.equal(nativeRecInfo({ __bethAppRecInfo: {} } as never), null, "fora do app não vale");
  assert.equal(announceNativeRecUi(true, {}), false);
});

test("seletor Chat | Terminal: só no app que o mostra; rascunho e escondida", () => {
  assert.equal(nativeSwitch({ __bethAppSwitch: true }), false);
  const old = appWindow();
  announceNativeSwitch(old.w);
  postNativeDraft(7, { text: "x", voice: false }, old.w);
  assert.deepEqual(old.posted, []);
  assert.equal(nativeDraft(7, old.w), null);

  const { w, posted } = appWindow({ __bethAppSwitch: true, __bethAppDraft: { pane: 7, text: "do chat", voice: true } });
  announceNativeSwitch(w);
  assert.deepEqual(nativeDraft(7, w), { text: "do chat", voice: true });
  assert.equal(nativeDraft(8, w), null);
  postNativeDraft(7, { text: "do terminal", voice: false }, w);
  assert.deepEqual(posted.map((p) => JSON.parse(p)), [{ beth: "side-ok" }, { beth: "draft", pane: 7, text: "do terminal", voice: false }]);
  assert.deepEqual(nativeDraft(7, w), { text: "do terminal", voice: false });
  // o texto trazido da caixa do PC leva a marca entre os lados do app
  postNativeDraft(7, { text: "do pc", voice: false, fromPc: true }, w);
  assert.deepEqual(nativeDraft(7, w), { text: "do pc", voice: false, fromPc: true });
  assert.equal(nativeHidden(w), false);
  assert.equal(nativeHidden({ ...w, __bethAppHidden: true }), true);
});
