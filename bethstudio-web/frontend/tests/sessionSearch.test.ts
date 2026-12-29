import { test } from "node:test";
import assert from "node:assert/strict";
import { coverText, deleteSession, foldText, foundText, highlightParts, scopeLabel, searchSessions } from "../src/lib/sessionSearch.ts";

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

test("searchSessions: lista nula do servidor vira lista vazia (a tela ficava branca)", async () => {
  const answer = (v: unknown) => ({ api: async <T>() => v as T });
  const req = { term: "x", fold: true, word: false, regex: false, scopes: { conversa: true, memoria: true, instrucoes: true, estado: true } };
  assert.deepEqual((await searchSessions(answer({ groups: null, scanned: 2, panes: 43, elapsed_ms: 8506, partial: true }), req)).groups, []);
  const r = await searchSessions(answer({ groups: [{ pane: 1, count: 0, note: "sem transcrito", hits: null }], scanned: 0, panes: 1, elapsed_ms: 1, partial: false }), req);
  assert.deepEqual(r.groups[0].hits, []);
});

test("foundText: busca cortada não diz que o termo não existe", () => {
  assert.equal(foundText({ groups: [], partial: false }), "Nenhuma sessão tem esse termo");
  assert.equal(foundText({ groups: [], partial: true }), "Nada encontrado no que deu tempo de ler");
  const g = (count: number) => ({ pane: 1, count, hits: [] });
  assert.equal(foundText({ groups: [g(3)], partial: false }), "1 sessão com o termo");
  // terminal que só trouxe um aviso não conta como encontrado
  assert.equal(foundText({ groups: [g(3), g(1), g(0)], partial: true }), "2 sessões com o termo");
  assert.equal(foundText({ groups: [g(0)], partial: false }), "Nenhuma sessão tem esse termo");
});

test("apagar manda só a sessão e o terminal, nunca um caminho", async () => {
  const calls: unknown[] = [];
  const conn = { api: async <T>(path: string, body?: unknown) => (calls.push([path, body]), { undo: "x" } as T) };
  await deleteSession(conn, { session: "s1", pane: 4, cwd: "/k/x" } as never);
  assert.deepEqual(calls, [["/api/busca-sessoes/apagar", { session: "s1", pane: 4 }]]);
});

test("coverText conta abertas e encerradas", () => {
  assert.equal(coverText({ panes: 43 }), "43 terminais abertos");
  assert.equal(coverText({ panes: 1, closed: 1 }), "1 terminal aberto, 1 sessão encerrada");
  assert.equal(coverText({ panes: 43, closed: 11 }), "43 terminais abertos, 11 sessões encerradas");
});
