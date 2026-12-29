import { test } from "node:test";
import assert from "node:assert/strict";
import { foldText, highlightParts, scopeLabel, searchSessions } from "../src/lib/sessionSearch.ts";

test("foldText tira acento e maiúscula", () => {
  assert.equal(foldText("Ação"), "acao");
  assert.equal(foldText("LibBlas"), "libblas");
});

test("scopeLabel traduz os escopos", () => {
  assert.equal(scopeLabel("conversa"), "Conversa");
  assert.equal(scopeLabel("memoria"), "Memória");
  assert.equal(scopeLabel("instrucoes"), "Instruções");
  assert.equal(scopeLabel("estado"), "Estado salvo");
});

test("highlightParts destaca com dobra de acento, mantendo o original", () => {
  const parts = highlightParts("antes da ação depois", { term: "acao", fold: true, word: false, regex: false });
  const hit = parts.find((p) => p.hit);
  assert.ok(hit, "devia ter um trecho destacado");
  assert.equal(hit!.text, "ação"); // o texto original, com acento
  assert.equal(parts.map((p) => p.text).join(""), "antes da ação depois");
});

test("highlightParts respeita palavra inteira", () => {
  const whole = highlightParts("a lib e a libblas", { term: "lib", fold: true, word: true, regex: false });
  assert.equal(whole.filter((p) => p.hit).length, 1);
  const any = highlightParts("a lib e a libblas", { term: "lib", fold: true, word: false, regex: false });
  assert.equal(any.filter((p) => p.hit).length, 2);
});

test("highlightParts com regex inválida não quebra", () => {
  const parts = highlightParts("texto qualquer", { term: "lib(", fold: true, word: false, regex: true });
  assert.equal(parts.length, 1);
  assert.equal(parts[0].hit, false);
});

test("searchSessions chama a rota certa com o corpo", async () => {
  const calls: unknown[] = [];
  const conn = {
    api: async <T>(path: string, body?: unknown) => {
      calls.push([path, body]);
      return { groups: [], scanned: 0, panes: 0, elapsed_ms: 1, partial: false } as T;
    },
  };
  const req = { term: "libblas", fold: true, word: false, regex: false, scopes: { conversa: true, memoria: true, instrucoes: true, estado: true } };
  await searchSessions(conn, req);
  assert.deepEqual(calls[0], ["/api/busca-sessoes", req]);
});
