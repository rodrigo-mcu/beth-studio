import assert from "node:assert/strict";
import test from "node:test";
import { parseRate, Speaker, type VoiceEngine } from "../src/lib/speaker.ts";

function fake() {
  const said: string[] = [];
  let on: Parameters<VoiceEngine["speak"]>[2] | null = null;
  const engine: VoiceEngine = { speak: (t, r, cb) => (said.push(`${t}@${r}`), (on = cb), undefined), cancel: () => undefined };
  return { said, s: new Speaker(engine), last: () => on! };
}

test("lê as frases em ordem e termina parado", () => {
  const { said, s, last } = fake();
  s.play("r", ["a", "b"]);
  last().end();
  last().end();
  assert.deepEqual(said, ["a@1", "b@1"]);
  assert.equal(s.getSnapshot().status, "idle");
});

test("pausar e continuar repete a frase; aviso atrasado da frase cancelada é ignorado", () => {
  const { said, s, last } = fake();
  s.play("r", ["a", "b", "c"]);
  last().end();
  const late = last();
  s.pause();
  late.end();
  assert.deepEqual([s.getSnapshot().status, s.getSnapshot().index], ["paused", 1]);
  s.resume();
  assert.deepEqual(said, ["a@1", "b@1", "b@1"]);
});

test("velocidade nova vale na hora; automático entra no fim da fila", () => {
  const { said, s, last } = fake();
  s.play("r", ["a"]);
  s.setRate(1.5);
  s.enqueue("r", ["z"]);
  last().end();
  assert.deepEqual(said, ["a@1", "a@1.5", "z@1.5"]);
  assert.equal(parseRate("1.5"), 1.5);
  assert.equal(parseRate("9"), 1);
});

test("falha deixa pausado com o motivo; microfone em uso cala e não deixa começar", () => {
  const { said, s, last } = fake();
  s.play("r", ["a"]);
  last().fail("blocked");
  assert.deepEqual([s.getSnapshot().status, s.getSnapshot().problem], ["paused", "blocked"]);
  s.setMuted(true);
  s.enqueue("r", ["b"]);
  assert.equal(s.getSnapshot().status, "idle");
  assert.deepEqual(said, ["a@1"]);
  s.setMuted(false);
  s.enqueue("r", ["b"]);
  assert.equal(s.getSnapshot().status, "playing");
});
