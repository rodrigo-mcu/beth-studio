import { test } from "node:test";
import assert from "node:assert/strict";
import { gbText, wslGauge, type WSLLite } from "../src/lib/wslMeter.ts";

const GB = 1024 ** 3;

test("fora do Windows não há medidor do WSL", () => {
  assert.equal(wslGauge(undefined), null);
  assert.equal(wslGauge(null), null);
});

test("WSL ligado: percentual e tooltip com a VM", () => {
  const w: WSLLite = { measured: true, running: true, distros: ["Debian"], used: 12.3 * GB, total: 19.6 * GB, load: 62.7 };
  assert.deepEqual(wslGauge(w), { pct: 63, title: "WSL (Debian): 12,3 de 19,6 GB (63%)" });
  const two = wslGauge({ ...w, distros: ["Debian", "Ubuntu"] });
  assert.equal(two?.title, "WSL (Debian, Ubuntu): 12,3 de 19,6 GB (63%)");
});

test("WSL parado ou sem leitura: medidor apagado", () => {
  assert.deepEqual(wslGauge({ measured: true, running: false, used: 0, total: 0, load: 0 }), { pct: null, title: "WSL parado" });
  assert.equal(wslGauge({ measured: false, running: true, used: 0, total: 0, load: 0 })?.pct, null);
  assert.equal(wslGauge({ measured: false, running: false, used: 0, total: 0, load: 0 })?.pct, null);
});

test("GB com vírgula", () => {
  assert.equal(gbText(19.6 * GB), "19,6 GB");
});
