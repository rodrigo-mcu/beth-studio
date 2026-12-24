import { test } from "node:test";
import assert from "node:assert/strict";
import { commandDraft, filterCommands, isWriteOption, menuHeading, menuKey, menuRows, optionCheck, type AgentCommand, type AgentMenu } from "../src/lib/agentMenu.ts";

const mcp: AgentMenu = {
  kind: "menu",
  title: "MCP servers",
  context: ["23 servers"],
  options: [
    { label: "✔ altium", detail: "504 tools", group: "User MCPs" },
    { label: "✔ beth-ponte", detail: "5 tools", group: "User MCPs" },
    { label: "✔ claude.ai Gmail", detail: "31 tools", group: "claude.ai" },
  ],
  selected: 1,
  more_below: 15,
};

test("menu: título do grupo uma vez, antes da primeira opção", () => {
  const rows = menuRows(mcp);
  assert.deepEqual(
    rows.map((r) => [r.group ?? null, r.option.label, r.index]),
    [
      ["User MCPs", "✔ altium", 0],
      [null, "✔ beth-ponte", 1],
      ["claude.ai", "✔ claude.ai Gmail", 2],
    ],
  );
});

test("menu: a pergunta vira o título, o título vira a linha de baixo", () => {
  assert.deepEqual(menuHeading(mcp), { title: "MCP servers" });
  const ask: AgentMenu = { kind: "menu", title: "Ask · Cor", question: "Qual cor você prefere?", options: [], selected: 0 };
  assert.deepEqual(menuHeading(ask), { title: "Qual cor você prefere?", sub: "Ask · Cor" });
  assert.deepEqual(menuHeading({ kind: "permission", title: "", options: [], selected: 0 }), { title: "Permissão" });
});

test("menu: a chave muda com o cursor e com as opções", () => {
  assert.equal(menuKey(null), "");
  const k = menuKey(mcp);
  assert.equal(menuKey({ ...mcp, context: ["outra"] }), k);
  assert.notEqual(menuKey({ ...mcp, selected: 2 }), k);
  assert.notEqual(menuKey({ ...mcp, options: mcp.options.slice(1) }), k);
});

test("menu: opção de escrever a resposta e caixas da múltipla escolha", () => {
  assert.ok(isWriteOption({ label: "Type something else" }));
  assert.ok(isWriteOption({ label: "[ ] Type something else" }));
  assert.ok(isWriteOption({ label: "Type something." }));
  assert.ok(!isWriteOption({ label: "Sim, só leitura" }));
  assert.deepEqual(optionCheck({ label: "[ ] Visual" }), { checked: false, label: "Visual" });
  assert.deepEqual(optionCheck({ label: "[✔] Visual" }), { checked: true, label: "Visual" });
  assert.deepEqual(optionCheck({ label: "Next" }), { label: "Next" });
});

const cmds: AgentCommand[] = [
  { name: "/mcp", desc: "Servidores MCP", source: "builtin", send: "now" },
  { name: "/model", desc: "Trocar o modelo", source: "builtin", send: "now" },
  { name: "/compact", desc: "Resumir a conversa", source: "builtin", send: "box" },
  { name: "/deploy-teste", desc: "Publica a versão de teste", source: "project", send: "box", hint: "[ambiente]" },
  { name: "/revisar-pcb", desc: "Revisa a placa", source: "user", send: "box" },
];

test("lista do /: busca pelo nome (começo primeiro), depois pela descrição, sem acento", () => {
  assert.equal(filterCommands(cmds, "").length, cmds.length);
  assert.deepEqual(
    filterCommands(cmds, "/m").map((c) => c.name),
    ["/mcp", "/model", "/compact"],
  );
  assert.deepEqual(
    filterCommands(cmds, "co").map((c) => c.name),
    ["/compact"],
  );
  assert.deepEqual(
    filterCommands(cmds, "versao").map((c) => c.name),
    ["/deploy-teste"],
  );
  assert.deepEqual(
    filterCommands(cmds, "pcb").map((c) => c.name),
    ["/revisar-pcb"],
  );
  assert.deepEqual(filterCommands(cmds, "xyz"), []);
});

test("lista do /: no campo vai o nome e um espaço", () => {
  assert.equal(commandDraft(cmds[3]), "/deploy-teste ");
});
