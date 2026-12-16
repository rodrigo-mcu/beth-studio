import { test } from "node:test";
import assert from "node:assert/strict";
import { stats, TypingMeter } from "../src/lib/typingMeter.ts";

function meter() {
  const m = new TypingMeter();
  let t = 1000;
  m.now = () => t;
  m.wall = () => 1_765_000_000_000 + t;
  m.setOn(true);
  return { m, at: (v: number) => (t = v) };
}

test("typingMeter: desligada não mede nada", () => {
  const m = new TypingMeter();
  m.keydown(1, 5);
  m.sent(1);
  const ev = {};
  m.screen(1, 100, 10, ev);
  m.painted(1, ev);
  m.setOn(true);
  assert.equal(m.summary().keys, 0);
});

test("typingMeter: tecla → envio → eco → desenho, em partes", () => {
  const { m, at } = meter();
  m.keydown(3, 1000);
  at(1002);
  m.sent(3);
  const echo = {};
  m.screen(3, 500, 1030, echo);
  at(1046);
  m.painted(3, echo);
  const s = m.summary("webgl×1");
  assert.equal(s.keys, 1);
  assert.deepEqual(s.total, { n: 1, p50: 46, p95: 46, max: 46 });
  assert.equal(s.input.p50, 2);
  assert.equal(s.wait.p50, 28);
  assert.equal(s.draw.p50, 16);
  assert.equal(s.renderer, "webgl×1");
  assert.equal(s.worst.length, 1);
  assert.equal(s.worst[0].pane, 3);
});

test("typingMeter: tela desenhada antes do eco não fecha a medição", () => {
  const { m, at } = meter();
  const old = {};
  m.screen(3, 10, 990, old); // chegou antes da tecla
  m.keydown(3, 1000);
  m.sent(3);
  const echo = {};
  m.screen(3, 10, 1020, echo);
  at(1025);
  m.painted(3, old); // o quadro da tela antiga
  assert.equal(m.summary().total.n, 0);
});

test("typingMeter: uma tela mais nova que o eco também fecha", () => {
  const { m, at } = meter();
  m.keydown(3, 1000);
  m.sent(3);
  const echo = {};
  const newer = {};
  m.screen(3, 10, 1020, echo);
  m.screen(3, 10, 1030, newer);
  at(1040);
  m.painted(3, newer);
  const s = m.summary();
  assert.equal(s.total.n, 1);
  assert.equal(s.wait.p50, 20);
});

test("typingMeter: pior caso traz tarefas longas e quem despejava", () => {
  const { m, at } = meter();
  for (let i = 0; i < 5; i++) m.screen(7, 100_000, 900 + i * 10, {});
  m.screen(8, 2_000, 950, {});
  m.longTask(1010, 150);
  m.keydown(3, 1000);
  at(1001);
  m.sent(3);
  const echo = {};
  m.screen(3, 300, 1020, echo);
  at(1200);
  m.painted(3, echo);
  const w = m.summary().worst[0];
  assert.equal(w.total, 200);
  assert.equal(w.long_ms, 150);
  assert.equal(w.top[0].pane, 7);
  assert.equal(w.top[0].bytes, 500_000);
  assert.equal(w.top[0].screens, 5);
});

test("typingMeter: tecla sem eco em 3 s conta como sem eco; keydown velho não vale", () => {
  const { m, at } = meter();
  m.keydown(1, 0);
  at(2000);
  m.sent(1); // keydown de 2 s atrás: é ditado/IME, conta do envio
  at(6000);
  const s = m.summary();
  assert.equal(s.no_echo, 1);
  assert.equal(s.keys, 1);
});

test("typingMeter: segunda tecla antes do eco conta da primeira", () => {
  const { m, at } = meter();
  m.keydown(2, 1000);
  m.sent(2);
  at(1010);
  m.keydown(2, 1010);
  m.sent(2);
  const echo = {};
  m.screen(2, 1, 1020, echo);
  at(1030);
  m.painted(2, echo);
  const s = m.summary();
  assert.equal(s.keys, 2);
  assert.equal(s.total.max, 30);
});

test("stats: p50/p95/máx", () => {
  const v = Array.from({ length: 100 }, (_, i) => i + 1);
  assert.deepEqual(stats(v), { n: 100, p50: 51, p95: 95, max: 100 });
  assert.deepEqual(stats([]), { n: 0, p50: 0, p95: 0, max: 0 });
});
