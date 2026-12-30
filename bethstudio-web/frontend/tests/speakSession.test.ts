import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { claimMic, micOwner, park, parkedOf, releaseMic, subscribeParked, takeParked } from "../src/lib/speakSession.ts";

test("um microfone por vez: a janela e o campo não gravam juntos", () => {
  const win = {};
  const field = {};
  assert.equal(claimMic(win, "window"), true);
  assert.equal(claimMic(win, "window"), true); // reiniciar a própria gravação
  assert.equal(claimMic(field, "field"), false);
  assert.equal(micOwner(), "window");
  releaseMic(field); // quem não é dono não solta
  assert.equal(micOwner(), "window");
  releaseMic(win);
  assert.equal(claimMic(field, "field"), true);
  releaseMic(field);
  assert.equal(micOwner(), null);
});

test("ditado que ficou para trás: a falha guarda o áudio até alguém pegar, uma vez só", () => {
  let n = 0;
  const off = subscribeParked(() => n++);
  park("p:1", { state: "working" });
  assert.equal(takeParked("p:1"), undefined); // ainda transcrevendo
  const blob = new Blob(["x"]);
  park("p:1", { state: "failed", blob, audioMs: 900, error: "sem rede" });
  assert.equal(parkedOf("p:2"), undefined);
  assert.equal(takeParked("p:1")?.blob, blob);
  assert.equal(takeParked("p:1"), undefined);
  park("p:1", null);
  assert.equal(n, 3);
  off();
});

test("a janela e o chat usam a mesma gravação: nenhum dos dois abre o microfone nem chama o provedor por conta própria", () => {
  for (const f of ["SpeakDialog", "Dictation"]) {
    const src = readFileSync(`src/components/${f}.tsx`, "utf8");
    assert.match(src, /useSpeak\(\{/);
    assert.doesNotMatch(src, /getUserMedia|MediaRecorder|voice\/transcribe|transcribe\(/);
  }
});
