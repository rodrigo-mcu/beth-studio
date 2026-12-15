import { test } from "node:test";
import assert from "node:assert/strict";
import { ponteCountsText, ponteHeadline, ponteLocalSides, ponteNeedsSetup, redeAllowedCount, redePeerLine } from "../src/lib/ponteView.ts";

test("lados que se registram pela tela, por sistema", () => {
  assert.deepEqual(ponteLocalSides("windows", ["Debian"]), ["windows", "wsl"]);
  assert.deepEqual(ponteLocalSides("windows", []), ["windows"]);
  assert.deepEqual(ponteLocalSides("darwin", []), ["mac"]);
  assert.deepEqual(ponteLocalSides("linux", []), []);
});

test("cartão de estado da ponte de agentes", () => {
  assert.equal(ponteHeadline(false, 3), "Ponte desligada");
  assert.equal(ponteHeadline(true, 0), "Ponte ligada — nenhum agente na ponte agora");
  assert.equal(ponteHeadline(true, 1), "Ponte ligada — 1 agente na ponte");
  assert.equal(ponteHeadline(true, 34), "Ponte ligada — 34 agentes na ponte");
  const agents = [
    { side: "windows" },
    { side: "wsl" },
    { side: "wsl" },
    { side: "mac" },
    { side: "rede" },
    { side: "windows", online: false },
  ];
  assert.equal(ponteCountsText(agents), "1 Windows · 2 WSL · 1 Mac · 1 de outro PC");
  assert.equal(ponteCountsText([]), "");
});

test("passo a passo só quando falta registrar", () => {
  assert.equal(ponteNeedsSetup({}, ["windows"]), false); // ainda não conferiu
  assert.equal(ponteNeedsSetup({ "reg:windows": "checking" }, ["windows"]), false);
  assert.equal(ponteNeedsSetup({ "reg:windows": "on", "reg:wsl": "stopped" }, ["windows", "wsl"]), false);
  assert.equal(ponteNeedsSetup({ "reg:windows": "on", "reg:wsl": "off" }, ["windows", "wsl"]), true);
  assert.equal(ponteNeedsSetup({ "reg:mac": "broken" }, ["mac"]), true);
  assert.equal(ponteNeedsSetup({ "reg:mac": "off" }, []), false);
});

test("resumo de cada PC pareado", () => {
  assert.equal(redeAllowedCount({ panes: [1, 2], names: ["x"], ids: [] }), 3);
  assert.equal(redeAllowedCount({}), 0);
  const base = { name: "Brian (Mac)", allow: {}, agents: [] };
  assert.deepEqual(redePeerLine({ ...base, state: "pareado" }), { online: true, text: "no ar · nenhum terminal liberado · 0 de lá" });
  assert.deepEqual(redePeerLine({ ...base, state: "pareado", err: "timeout", allow: { panes: [3] }, agents: [{ key: "a", name: "a", online: true }] }), {
    online: false,
    text: "fora do ar · 1 liberado daqui · 1 de lá",
  });
  assert.equal(redePeerLine({ ...base, state: "esperando" }).text, "falta ele digitar o código deste PC");
});
