import { test } from "node:test";
import assert from "node:assert/strict";
import { EventBudget, errorPlace, fetchRoute, loopStall, frameStall } from "../src/lib/diagReport.ts";

const at = (ms: number, visible = true, wallSkew = 0) => ({ steady: ms, wall: 1_000_000 + ms + wallSkew, visible });

test("laço parado só conta visível, sem suspensão", () => {
  assert.equal(loopStall(at(0), at(260)), 0);
  assert.equal(loopStall(at(0), at(1100)), 0); // 850 ms de atraso
  assert.equal(loopStall(at(0), at(3250)), 3000);
  assert.equal(loopStall(at(0, false), at(9000)), 0);
  assert.equal(loopStall(at(0), at(9000, false)), 0);
  assert.equal(loopStall(at(0), at(300, true, 60_000)), 0); // o PC dormiu
  assert.equal(loopStall(at(0), at(200_000)), 0); // janela suspensa
});

test("teto por minuto", () => {
  const b = new EventBudget(3);
  assert.deepEqual([b.take(0), b.take(1), b.take(2), b.take(3)], [true, true, true, false]);
  assert.equal(b.take(60_001), true);
});

test("lugar do erro sem endereço", () => {
  assert.equal(errorPlace("Error: x\n    at f (http://127.0.0.1:5000/assets/App-a1B2.js?t=SEGREDO:12:345)"), "App-a1B2.js:12:345");
  assert.equal(errorPlace("http://127.0.0.1:5000/assets/i.js:1:2"), "i.js:1:2");
  assert.equal(errorPlace(undefined), "");
});

test("rota do pedido sem query; o próprio log fica de fora", () => {
  assert.equal(fetchRoute("http://127.0.0.1:5000/api/notes/read?f=x&t=SEGREDO"), "/api/notes/read");
  assert.equal(fetchRoute(new URL("http://h/api/settings/ui#a")), "/api/settings/ui");
  assert.equal(fetchRoute("/api/log/event"), "");
  assert.equal(fetchRoute("https://outro.example/x"), "");
  assert.equal(fetchRoute(null), "");
});

test("quadro de desenho atrasado só conta visível, sem suspensão", () => {
  assert.equal(frameStall(at(0), at(40)), 0);
  assert.equal(frameStall(at(0), at(999)), 0);
  assert.equal(frameStall(at(0), at(8500)), 8500);
  assert.equal(frameStall(at(0, false), at(8500)), 0);
  assert.equal(frameStall(at(0), at(8500, false)), 0);
  assert.equal(frameStall(at(0), at(8500, true, 60_000)), 0);
});
