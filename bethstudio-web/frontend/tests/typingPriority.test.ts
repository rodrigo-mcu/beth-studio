import { test } from "node:test";
import assert from "node:assert/strict";
import {
  noteTyping,
  onScreenThrottled,
  OTHERS_WHILE_TYPING_MS,
  othersWait,
  throttleLatest,
  TYPING_ACTIVE_MS,
  typingElsewhere,
  type Clock,
} from "../src/lib/typingPriority.ts";

function fakeClock() {
  let t = 0;
  const timers: { at: number; f: () => void; id: number }[] = [];
  let seq = 0;
  const clock: Clock = {
    now: () => t,
    set: (f, ms) => {
      const id = ++seq;
      timers.push({ at: t + ms, f, id });
      return id;
    },
    clear: (h) => {
      const i = timers.findIndex((x) => x.id === h);
      if (i >= 0) timers.splice(i, 1);
    },
  };
  const advance = (ms: number) => {
    t += ms;
    for (;;) {
      timers.sort((a, b) => a.at - b.at);
      const x = timers[0];
      if (!x || x.at > t) break;
      timers.shift();
      x.f();
    }
  };
  return { clock, advance, pending: () => timers.length };
}

test("othersWait: sem digitação, nada muda; digitando, os outros esperam a vez", () => {
  assert.equal(othersWait(false, 0), 0);
  assert.equal(othersWait(true, 0), OTHERS_WHILE_TYPING_MS);
  assert.equal(othersWait(true, 40), OTHERS_WHILE_TYPING_MS - 40);
  assert.equal(othersWait(true, 500), 0);
});

test("typingElsewhere: vale por TYPING_ACTIVE_MS depois da tecla", () => {
  noteTyping(10_000);
  assert.equal(typingElsewhere(10_000 + TYPING_ACTIVE_MS - 1), true);
  assert.equal(typingElsewhere(10_000 + TYPING_ACTIVE_MS), false);
});

test("throttleLatest: o primeiro na hora, depois só o mais recente por intervalo", () => {
  const { clock, advance } = fakeClock();
  const got: number[] = [];
  const t = throttleLatest((v: number) => got.push(v), 250, clock);
  t.push(1);
  assert.deepEqual(got, [1]);
  t.push(2);
  t.push(3);
  advance(100);
  t.push(4);
  assert.deepEqual(got, [1]);
  advance(150);
  assert.deepEqual(got, [1, 4]);
  advance(1000);
  assert.deepEqual(got, [1, 4]);
  t.push(5);
  assert.deepEqual(got, [1, 4, 5]);
});

test("throttleLatest: cancel descarta o que esperava", () => {
  const { clock, advance, pending } = fakeClock();
  const got: number[] = [];
  const t = throttleLatest((v: number) => got.push(v), 250, clock);
  t.push(1);
  t.push(2);
  t.cancel();
  assert.equal(pending(), 0);
  advance(1000);
  assert.deepEqual(got, [1]);
});

test("onScreenThrottled: parar também cancela a entrega pendente", () => {
  let listener: ((s: string) => void) | null = null;
  let stopped = false;
  const src = {
    onScreen(_id: number, fn: (s: string) => void) {
      listener = fn;
      return () => {
        stopped = true;
      };
    },
  };
  const got: string[] = [];
  const stop = onScreenThrottled(src, 3, (s) => got.push(s), 10_000);
  listener!("a");
  listener!("b");
  stop();
  assert.equal(stopped, true);
  assert.deepEqual(got, ["a"]);
});
