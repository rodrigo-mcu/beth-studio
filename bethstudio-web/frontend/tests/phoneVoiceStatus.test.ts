import { test } from "node:test";
import assert from "node:assert/strict";
import { announceNativeVoice, nativeVoice, nativeVoiceAction, takeNativeText } from "../src/lib/phoneNative.ts";
import { nativeVoiceStatus, webVoiceStatus } from "../src/phone/voiceStatus.ts";

function appWindow(extra: Record<string, unknown> = {}) {
  const posted: string[] = [];
  return { w: { ReactNativeWebView: { postMessage: (m: string) => void posted.push(m) }, __bethAppMic: true, ...extra }, posted };
}

test("microfone da página: Transcrevendo… e depois Corrigindo…, cada um com o seu botão", () => {
  assert.deepEqual(webVoiceStatus("transcribing"), { tone: "busy", title: "Transcrevendo…", actions: ["cancel"] });
  const c = webVoiceStatus("correcting");
  assert.equal(c?.title, "Corrigindo…");
  assert.deepEqual(c?.actions, ["skip"]);
  for (const p of ["idle", "recording", "starting", "privacy"]) assert.equal(webVoiceStatus(p), null, p);
});

test("voz do app: transcrevendo (com a parte da gravação longa) e cancelar", () => {
  const t = nativeVoiceStatus({ id: "a", phase: "transcribing" }, 0);
  assert.equal(t?.title, "Transcrevendo…");
  assert.deepEqual(t?.actions, ["cancel"]);
  assert.equal(nativeVoiceStatus({ id: "a", phase: "transcribing", part: 2, parts: 3 }, 0)?.title, "Transcrevendo… (parte 2 de 3)");
});

test("voz do app sem rede: diz que o áudio ficou na fila e o que vai acontecer", () => {
  const o = nativeVoiceStatus({ id: "a", phase: "offline" }, 0);
  assert.equal(o?.tone, "wait");
  assert.match(o?.detail ?? "", /guardado na fila do app/);
  assert.match(o?.detail ?? "", /rede voltar/);
  const w = nativeVoiceStatus({ id: "a", phase: "waiting", retryAt: 10_500, attempt: 2 }, 2_000);
  assert.match(w?.detail ?? "", /em 9 s \(tentativa 3\)/);
});

test("voz do app falhou ou foi cancelada: Tentar de novo e Descartar, o áudio continua guardado", () => {
  const f = nativeVoiceStatus({ id: "a", phase: "failed", error: "Tempo esgotado ao falar com o servidor" }, 0);
  assert.equal(f?.title, "Não deu para transcrever");
  assert.equal(f?.detail, "Tempo esgotado ao falar com o servidor. O áudio continua guardado.");
  assert.deepEqual(f?.actions, ["retry", "discard"]);
  assert.deepEqual(nativeVoiceStatus({ id: "a", phase: "canceled" }, 0)?.actions, ["retry", "discard"]);
  assert.equal(nativeVoiceStatus(null, 0), null);
});

test("estado da voz do app: só campos válidos; fora do app, nada", () => {
  assert.equal(nativeVoice({ __bethAppVoice: { id: "a", phase: "transcribing" } } as never), null, "sem ReactNativeWebView");
  const { w } = appWindow({ __bethAppVoice: { id: "abc-1", phase: "waiting", retryAt: 99, attempt: 1, part: 1, parts: 1, error: "  x  " } });
  assert.deepEqual(nativeVoice(w), { id: "abc-1", phase: "waiting", retryAt: 99, attempt: 1, error: "x" });
  for (const bad of [null, "x", { id: "a", phase: "sending" }, { id: "<script>", phase: "failed" }, { phase: "failed" }]) {
    assert.equal(nativeVoice(appWindow({ __bethAppVoice: bad }).w), null, JSON.stringify(bad));
  }
});

test("página avisa o app e manda os botões com o id do áudio", () => {
  const { w, posted } = appWindow();
  announceNativeVoice(w);
  assert.equal(nativeVoiceAction("cancel", "abc", w), true);
  assert.equal(nativeVoiceAction("retry", "abc", w), true);
  assert.equal(nativeVoiceAction("discard", "a b", w), false, "id inválido não vai");
  assert.deepEqual(posted.map((m) => JSON.parse(m)), [{ beth: "voice-ui" }, { beth: "voice-cancel", id: "abc" }, { beth: "voice-retry", id: "abc" }]);
  const old = appWindow({ __bethAppMic: undefined });
  announceNativeVoice(old.w);
  assert.deepEqual(old.posted, [], "app antigo não recebe nada");
});

test("texto do app entra uma vez só, e o app fica sabendo que entrou", () => {
  const d = { id: "a", text: "  olá mundo ", taken: false };
  assert.equal(takeNativeText(d), "olá mundo");
  assert.equal(d.taken, true);
  assert.equal(takeNativeText(d), null, "segundo campo não pega o mesmo texto");
  assert.equal(takeNativeText({ id: "a", text: "   " }), null);
  assert.equal(takeNativeText(null), null);
});
