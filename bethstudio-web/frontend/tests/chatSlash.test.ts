import { test } from "node:test";
import assert from "node:assert/strict";
import { answersInTerminal, commandSkipsQueue, enterOnSlash, matchSlash, showCompact, slashCommandOf, slashFill, slashItems, slashQuery } from "../src/lib/chatSlash.ts";
import type { AgentCommand } from "../src/lib/agentMenu.ts";

const c = (name: string, desc = "x", p: Partial<AgentCommand> = {}): AgentCommand => ({ name, desc, source: "builtin", send: "now", ...p });
const items = slashItems([
  c("/mcp"),
  c("/model", "Trocar o modelo"),
  c("/compact", "Resumir"),
  c("/clear"),
  c("/context"),
  c("/usage", "Custo da sessão"),
  c("/rename"),
  c("/code-review", "Revisar as mudanças"),
  c("/deploy", "Publica a versão", { source: "project", hint: "<ambiente>" }),
  c("/context-user", "do usuário", { source: "user" }),
]);
const get = (n: string) => items.find((i) => i.name === n)!;

test("/compact vem primeiro, com o nome em português na descrição", () => {
  assert.equal(items[0].name, "/compact");
  assert.match(items[0].desc, /^Compactar a conversa/);
  assert.deepEqual(items.slice(0, 5).map((i) => i.name), ["/compact", "/clear", "/context", "/usage", "/model"]);
});

test("a lista só abre no começo de um comando", () => {
  assert.equal(slashQuery("/"), "");
  assert.equal(slashQuery("/com"), "com");
  for (const t of ["", "oi /com", "/compact ", "/home/ana/x", "/com\n", " /com"]) assert.equal(slashQuery(t), null, t);
});

test("filtro: exato, começo, meio e descrição; sem nome parecido, nada fica marcado", () => {
  assert.deepEqual(matchSlash(items, "co").items.slice(0, 3).map((i) => i.name), ["/compact", "/context", "/usage"]); // /usage pelo apelido /cost
  assert.equal(matchSlash(items, "context").items[0].name, "/context");
  assert.equal(matchSlash(items, "cost").items[0].name, "/usage"); // apelido
  assert.equal(matchSlash(items, "review").items[0].name, "/code-review");
  const d = matchSlash(items, "versao");
  assert.deepEqual([d.items[0].name, d.start], ["/deploy", -1]);
  assert.equal(matchSlash(items, "zzz").items.length, 0);
});

test("Enter: comando completo e sem argumento envia; o resto completa no campo", () => {
  assert.equal(enterOnSlash("/comp", get("/compact")), "fill");
  assert.equal(enterOnSlash("/compact", get("/compact")), "send");
  assert.equal(enterOnSlash("/cost", get("/usage")), "send");
  assert.equal(enterOnSlash("/rename", get("/rename")), "fill");
  assert.equal(enterOnSlash("/tmp", null), "send");
  assert.equal(slashFill(get("/compact")), "/compact");
  assert.equal(slashFill(get("/rename")), "/rename ");
  assert.equal(slashFill(get("/deploy")), "/deploy ");
});

test("só é comando o que está na lista: caminho e frase de várias linhas são texto", () => {
  assert.equal(slashCommandOf(items, "/model sonnet")?.name, "/model");
  assert.equal(slashCommandOf(items, "/cost")?.name, "/usage");
  for (const t of ["/tmp/x.log deu erro", "/nada", "/compact\noutra linha", "veja /model"]) assert.equal(slashCommandOf(items, t), null, t);
});

test("aviso de tela do terminal: depende do argumento; comando da pessoa nunca", () => {
  assert.equal(answersInTerminal(get("/model"), "/model"), true);
  assert.equal(answersInTerminal(get("/model"), "/model sonnet"), false);
  assert.equal(answersInTerminal(get("/context"), "/context all"), true);
  assert.equal(answersInTerminal(get("/compact"), "/compact"), false);
  assert.equal(answersInTerminal(get("/context-user"), "/context-user"), false);
});

test("agente ocupado: o comando vai direto só se não passar na frente da fila nem de uma pergunta", () => {
  assert.equal(commandSkipsQueue({ command: true, waiting: 0, asking: false }), true);
  assert.equal(commandSkipsQueue({ command: true, waiting: 1, asking: false }), false);
  assert.equal(commandSkipsQueue({ command: true, waiting: 0, asking: true }), false);
  assert.equal(commandSkipsQueue({ command: false, waiting: 0, asking: false }), false);
});

test("botão Compactar: a partir da metade do contexto, só no Claude", () => {
  assert.equal(showCompact(49, ""), false);
  assert.equal(showCompact(56, ""), true);
  assert.equal(showCompact(80, "codex"), false);
  assert.equal(showCompact(null, ""), false);
});
