import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import * as sp from "../src/lib/providerSpend.ts";

const read = (p: string) => readFileSync(new URL(p, import.meta.url), "utf8");
const row = (name: string, requests: number, tokens: number, usd: number): sp.SpendRow => ({ name, requests, tokens, usd });
const nbsp = (s: string) => s.replace(/\u00a0/g, " ");

test("Uso do provedor: o período diz quando o dia é em UTC", () => {
  assert.deepEqual(sp.spendPeriods(false).map((p) => p.label), ["Hoje (UTC)", "7 dias", "30 dias"]);
  assert.equal(sp.spendPeriods(true)[0].label, "Hoje");
  const off = new Date().getTimezoneOffset();
  assert.equal(sp.utcNote() === "", off === 0);
  if (off === 180) assert.match(sp.utcNote(), /às 21:00 no seu horário/);
});

test("Uso do provedor: valores curtos na tela e inteiros na dica", () => {
  assert.equal(nbsp(sp.usdText(14.264)), "US$ 14,26");
  assert.equal(sp.usdText(0), "US$ 0,00");
  assert.equal(sp.usdText(0.004), "menos de US$ 0,01");
  assert.equal(sp.metricText("tokens", 12_345_678), "12,3 mi");
  assert.equal(sp.metricText("requests", 1234), "1.234");
  assert.equal(sp.metricFull("tokens", 12_345_678), "12.345.678 tokens");
  assert.equal(sp.metricFull("requests", 1), "1 pedido");
  assert.equal(sp.metricFull("usd", 0.00425), "US$ 0,00425");
  assert.deepEqual([0, 5, 2.5, 0.002].map((v) => sp.tickText("usd", v)), ["US$ 0", "US$ 5", "US$ 2,50", "US$ 0,002"]);
});

test("Uso do provedor: a lista segue a medida escolhida e tira o que está zerado", () => {
  const rows = [row("a", 5, 10, 1), row("b", 1, 90, 2), row("zero", 0, 0, 0)];
  assert.deepEqual(sp.topRows(rows, "usd").map((r) => r.name), ["b", "a"]);
  assert.deepEqual(sp.topRows(rows, "requests").map((r) => r.name), ["a", "b"]);
  assert.equal(rows[0].name, "a"); // não mexe na lista recebida
});

test("Uso do provedor: medido aqui não fala em dinheiro", () => {
  const t = row("", 1, 3400, 1.5);
  assert.equal(sp.restOfTotal(t, "usd", false), "3,4 mil tokens · 1 pedido");
  assert.equal(sp.restOfTotal(t, "requests", false), "US$ 1,50 · 3,4 mil tokens");
  assert.equal(sp.restOfTotal(t, "tokens", true), "1 pedido");
});

test("Uso do provedor: o nome abre o painel em todo lugar, e a chave não fica na página", () => {
  for (const f of ["ClaudeStudioStats", "ClaudeStudioSection", "AiAccountsStudio"]) assert.match(read(`../src/components/${f}.tsx`), /<SpendName id=/, f);
  for (const f of ["RouterStatsPage", "ClaudeStudioSection", "AiAccountsStudio"]) assert.match(read(`../src/components/${f}.tsx`), /<SpendHost conn=/, f);
  const ui = read("../src/components/ProviderSpend.tsx");
  assert.match(ui, /type="password"/);
  assert.doesNotMatch(ui, /localStorage|sessionStorage|console\./);
});

test("Uso do provedor: o texto inteiro que o site copia vira só a chave", () => {
  const key = "kl_rs_falsa0000chave1111";
  const block = `set up https://opencheap.si/SKILL.md\nMy OpenCheap agent key: ${key}\nMCP server: https://opencheap.si/api/v1/mcp`;
  for (const t of [key, `  ${key}\n`, block, block.replace(/\n/g, "\r\n"), `"${key}"`, `Bearer ${key}`]) assert.equal(sp.keyIn(t, "kl_rs_"), key);
  for (const t of ["kl_live_falsa", "kl_rs_", "qualquer coisa", "xkl_rs_falsa"]) assert.equal(sp.keyIn(t, "kl_rs_"), t);
  assert.equal(sp.keyIn(" abc ", ""), "abc");
  const ui = read("../src/components/ProviderSpend.tsx");
  assert.match(ui, /onPaste=/);
  assert.match(ui, /save\(sp\.keyIn\(key, view\.key_start\)\)/);
});
