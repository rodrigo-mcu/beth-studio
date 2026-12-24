import assert from "node:assert/strict";
import test from "node:test";
import type { AgentMenu } from "../src/lib/agentMenu.ts";
import type { ChatItem } from "../src/lib/chat.ts";
import { afterLastAction, lastReply, menuChunks, menuSignature, speechChunks, splitSentences } from "../src/lib/speakText.ts";

test("tira a marcação e separa em frases", () => {
  assert.deepEqual(speechChunks("## Pronto\n\nO **host** continua. Veja o [guia](https://x.y/z).\n- Um item\n- Outro *item*"), [
    "Pronto",
    "O host continua.",
    "Veja o guia.",
    "Um item",
    "Outro item",
  ]);
});

test("código e tabela viram resumo", () => {
  const md = "Rode:\n```sh\nnpm test\n```\nFim.\n\n| a | b |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\nDepois.";
  assert.deepEqual(speechChunks(md), ["Rode:", "Trecho de código.", "Fim.", "Tabela com 2 linhas.", "Depois."]);
  // código sem fechamento (resposta cortada) não lê o código
  assert.deepEqual(speechChunks("Oi.\n```\nx = 1"), ["Oi.", "Trecho de código."]);
});

test("caminho vira nome do arquivo; data, barra comum e menu ficam legíveis", () => {
  assert.deepEqual(speechChunks("Mudei `C:\\mcu\\web\\server.go:42` e /tmp/bt/run.sh."), ["Mudei server.go e run.sh."]);
  assert.deepEqual(speechChunks("Em 24/12, sim e/ou não: `npm test`."), ["Em 24/12, sim e/ou não: npm test."]);
  assert.deepEqual(speechChunks("Abra Configurações > Aparência. Veja https://a.b/c?d=1 ✅"), ["Abra Configurações, Aparência.", "Veja link"]);
});

test("frases: abreviação não corta, frase longa quebra na vírgula, só símbolo não é lido", () => {
  assert.deepEqual(splitSentences("Versão 2.1.358 ok. Etc. e tal? Sim!"), ["Versão 2.1.358 ok.", "Etc.", "e tal?", "Sim!"]);
  const long = splitSentences("uma parte da frase, ".repeat(30));
  assert.ok(long.length > 1 && long.every((s) => s.length <= 220));
  assert.equal(long.join(" ").replace(/\s+/g, " "), "uma parte da frase, ".repeat(30).trim());
  assert.deepEqual(splitSentences("---"), []);
  assert.ok(splitSentences("x".repeat(500)).every((s) => s.length <= 220));
});

const item = (id: string, kind: ChatItem["kind"], blocks?: ChatItem["blocks"]): ChatItem => ({ id, seq: 0, rev: 0, kind, blocks });

test("última resposta: só o texto depois da última ação", () => {
  const items = [
    item("u1", "user"),
    item("a1", "assistant", [{ kind: "text", text: "Vou olhar." }, { kind: "tool", tool: "Read" }]),
    item("a2", "assistant", [{ kind: "text", text: "Achei." }, { kind: "text", text: "É isto." }]),
  ];
  assert.deepEqual(lastReply(items), { id: "a2", text: "Achei.\n\nÉ isto." });
  // pergunta nova sem resposta ainda: a anterior
  assert.equal(lastReply([...items, item("u2", "user")])?.id, "a2");
  // terminou numa ação: o texto antes dela
  assert.equal(lastReply(items.slice(0, 2))?.text, "Vou olhar.");
  assert.equal(lastReply([item("u1", "user")]), null);
});

test("resposta do chat: depois da última ação, ou tudo se terminou numa ação", () => {
  const a = { kind: "actions" };
  const t = (text: string) => ({ kind: "text", text });
  assert.equal(afterLastAction([t("Vou."), a, t("Fiz."), t("Fim.")]), "Fiz.\n\nFim.");
  assert.equal(afterLastAction([t("Vou."), a]), "Vou.");
});

test("pergunta com opções; marcar uma caixa não é pergunta nova", () => {
  const menu: AgentMenu = {
    kind: "menu",
    title: "Ask  Testes",
    question: "Quais testes rodo?",
    selected: 0,
    options: [{ num: 1, label: "[✔] Unitários" }, { num: 2, label: "[ ] Visual" }, { num: 3, label: "[ ] Type something else" }],
  };
  assert.deepEqual(menuChunks(menu), ["Quais testes rodo?", "Opção 1: Unitários, marcada.", "Opção 2: Visual.", "Ou escreva outra resposta."]);
  const marked = { ...menu, selected: 1, title: "Ask  Testes ✔", options: menu.options.map((o) => ({ ...o, label: o.label.replace("[ ]", "[✔]") })) };
  assert.equal(menuSignature({ ...menu, title: "Ask  Testes " }), menuSignature(marked));
  assert.equal(menuSignature(null), "");
});
