import assert from "node:assert/strict";
import test from "node:test";
import { affectedText, defaultSide, formFromCatalog, keyStatus, paneOptions, parseTokens, type CstSide } from "../src/lib/claudeStudio.ts";
import { contextLine } from "../src/lib/chatContext.ts";

const t = (ok: boolean, code: string) => ({ ok, code, msg: "", at: 1 });

test("Claude Studio: selo da chave", () => {
  assert.equal(keyStatus({ has_key: false, helper_sides: [] }, "windows").text, "sem chave");
  // o comando que o perfil do WSL já tinha não vale no Windows
  assert.equal(keyStatus({ has_key: false, helper_sides: ["wsl:U"], test: t(true, "ok") }, "windows").tone, "none");
  assert.equal(keyStatus({ has_key: false, helper_sides: ["wsl:U"], test: t(true, "ok") }, "wsl:U").text, "chave ok");
  assert.equal(keyStatus({ has_key: true, helper_sides: [] }, "windows").text, "não testada");
  assert.equal(keyStatus({ has_key: true, helper_sides: [], test: t(false, "recusada") }, "windows").text, "chave recusada");
  assert.equal(keyStatus({ has_key: true, helper_sides: [], test: t(false, "nao_verificado") }, "windows").tone, "idle");
});

test("Claude Studio: lado inicial e terminais afetados", () => {
  const s = (id: string, p: Partial<CstSide>): CstSide => ({ id, label: id, running: true, exists: true, profile: "", terminals: [], command: "", ...p });
  assert.equal(defaultSide([s("windows", {}), s("wsl:U", { terminals: [1] })]), "wsl:U");
  assert.equal(defaultSide([s("windows", {}), s("wsl:U", { running: false })]), "windows");
  assert.equal(defaultSide([]), "");
  assert.match(affectedText(0), /^Nenhum/);
  assert.match(affectedText(1), /^1 terminal aberto muda/);
  assert.match(affectedText(3), /^3 terminais abertos mudam/);
});

test("Claude Studio: seletor só nos terminais do perfil", () => {
  const v = {
    panes: { "7": { side: "windows", provider: "a", name: "A" }, "9": { side: "wsl:U", provider: "a", name: "A" } },
    providers: [
      { id: "a", name: "A", model: "m", sides: ["windows"] },
      { id: "b", name: "B", model: "m" },
      { id: "c", name: "C", model: "m", no_key: true },
    ],
  };
  assert.equal(paneOptions(v, 8), null);
  assert.equal(paneOptions(null, 7), null);
  const o = paneOptions(v, 7);
  assert.equal(o?.count, 1);
  assert.deepEqual(o?.options.map((p) => [p.usable, p.current]), [[true, true], [true, false], [false, false]]);
  assert.equal(paneOptions(v, 9)?.options[0].usable, false);
});

test("Claude Studio: formulário e contexto do provedor no rodapé", () => {
  assert.equal(formFromCatalog(undefined).base_url, "");
  assert.equal(formFromCatalog({ id: "x", name: "X", base_url: "https://x", main: "m", context: 5 }).context, 5);
  assert.equal(parseTokens("1.000.000"), 1_000_000);
  assert.equal(parseTokens(""), undefined);
  const u = { tokens: 100_000, model: "deepseek" };
  assert.doesNotMatch(contextLine(u, "auto"), /%/);
  assert.match(contextLine(u, "auto", 1_000_000), /\(10%\)/);
  assert.match(contextLine(u, "200k", 1_000_000), /\(50%\)/); // a escolha da pessoa vale mais
});
