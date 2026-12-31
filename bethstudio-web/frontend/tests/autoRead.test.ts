import assert from "node:assert/strict";
import test from "node:test";
import { autoStep } from "../src/lib/autoRead.ts";
import { unlockAudio } from "../src/lib/cloudVoice.ts";

const s = (reply: string, menu = "") => ({ reply, menu });

test("leitura automática: lê a resposta nova e a pergunta nova, uma vez", () => {
  assert.deepEqual(autoStep(null, s("a"), false, false), { seen: s("a"), reply: false, menu: false });
  assert.deepEqual(autoStep(s("a"), s("b"), true, false), { seen: s("a"), reply: false, menu: false });
  assert.deepEqual(autoStep(s("a"), s("b"), false, false), { seen: s("b"), reply: true, menu: false });
  assert.deepEqual(autoStep(s("b"), s("b", "m"), true, false), { seen: s("b", "m"), reply: false, menu: true });
  assert.deepEqual(autoStep(s("b", "m"), s("b", "m"), false, false), { seen: s("b", "m"), reply: false, menu: false });
  assert.deepEqual(autoStep(s("b", "m"), s("b"), true, false), { seen: s("b"), reply: false, menu: false });
});

test("voltar para a página não lê o que terminou fora da tela", () => {
  assert.deepEqual(autoStep(s("a"), s("b", "m"), false, true), { seen: s("b", "m"), reply: false, menu: false });
  // ainda trabalhando ao voltar: lê quando terminar
  const back = autoStep(s("a"), s("b"), true, true);
  assert.deepEqual(back, { seen: s("a"), reply: false, menu: false });
  assert.equal(autoStep(back.seen, s("b"), false, false).reply, true);
});

test("liberar o áudio no toque não toca nada (tocar silêncio para o áudio de outro app)", () => {
  const calls: string[] = [];
  let playing = false;
  (globalThis as { Audio?: unknown }).Audio = class {
    get paused() {
      return !playing;
    }
    load() {
      calls.push("load");
    }
    play() {
      calls.push("play");
      return Promise.resolve();
    }
  };
  unlockAudio();
  assert.deepEqual(calls, ["load"]);
  // lendo agora: não recomeça o áudio
  playing = true;
  unlockAudio();
  assert.deepEqual(calls, ["load"]);
});
