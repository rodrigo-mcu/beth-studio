import test from "node:test";
import assert from "node:assert/strict";
import {
  addQuote, composeReply, dictateInto, enterEdit, keepable, lastPiece, parseReply, planLine, planReply, plainQuote, quoteDraft,
  readReply, replyBody, replyKeys, startOf, writeReply,
} from "../src/lib/chatReply.ts";
import { userMessages } from "../src/lib/chatIndex.ts";
import { findHits } from "../src/lib/chatSearch.ts";
import type { ChatItem } from "../src/lib/chat.ts";

const now = new Date(2026, 11, 28, 15, 0);
const ts = new Date(2026, 11, 28, 14, 32).toISOString();
const LIST = "Antes de seguir, preciso saber:\n\n1. Qual porta usar?\n2. Posso apagar a tabela `tmp`?\n   Ela tem 3 linhas.\n3. Publico hoje?";
const send = (draft: string, original: string, over = {}) => composeReply(planReply(draft, original), { ts, now, ...over });

test("citar: cada linha com '> ' e uma linha vazia no fim para o cursor", () => {
  assert.equal(quoteDraft("a\n\nb\n"), "> a\n>\n> b\n");
  assert.equal(quoteDraft("a\r\nb"), "> a\n> b\n");
  assert.equal(addQuote("> a\nminha\n", "c"), "> a\nminha\n> c\n");
});

test("respostas no meio: só os itens respondidos, cada um com a sua resposta", () => {
  const draft = "> Antes de seguir, preciso saber:\n>\n> 1. Qual porta usar?\n8080\n> 2. Posso apagar a tabela `tmp`?\n>    Ela tem 3 linhas.\n\nPode.\nMas faça backup.\n\n> 3. Publico hoje?\n";
  assert.equal(
    send(draft, LIST),
    "Em resposta à sua mensagem das 14:32:\n\n> 1. Qual porta usar?\n\n8080\n\n> 2. Posso apagar a tabela `tmp`?\n>    Ela tem 3 linhas.\n\nPode.\nMas faça backup.",
  );
  assert.equal(planLine(planReply(draft, LIST), draft, quoteDraft(LIST)), "Vão 2 respostas, cada uma com o trecho logo acima dela.");
});

test("resposta só no fim: o começo curto da mensagem", () => {
  const long = `${"Encontrei o problema no cache do painel. ".repeat(20)}\n\nQuer que eu corrija?`;
  const out = send(`${quoteDraft(long)}\nCorrige sim.`, long) ?? "";
  const [head, quote, , text] = [...out.split("\n\n").slice(0, 2), "", out.split("\n\n")[2]];
  assert.equal(head, "Em resposta à sua mensagem das 14:32:");
  assert.ok(quote.startsWith("> Encontrei o problema") && quote.endsWith("…") && quote.length < 210, quote);
  assert.equal(text, "Corrige sim.");
  assert.equal(send(`${quoteDraft("Pronto.")}Valeu`, "Pronto."), "Em resposta à sua mensagem das 14:32:\n\n> Pronto.\n\nValeu");
});

test("citação editada ou só o trecho selecionado: vale o que a pessoa deixou", () => {
  const piece = "x".repeat(500);
  assert.ok(send(`> ${piece}\nok`, `antes ${piece} depois`)?.includes(piece));
  assert.equal(send("> 2. apagar tmp?\nPode", LIST), "Em resposta à sua mensagem das 14:32:\n\n> 2. apagar tmp?\n\nPode");
  assert.equal(send("sem citação nenhuma", LIST), "Em resposta à sua mensagem das 14:32:\n\nsem citação nenhuma");
});

test("nada escrito: não envia, mesmo mexendo na citação", () => {
  for (const d of [quoteDraft(LIST), `${quoteDraft(LIST)}  \n\n`, "> só um\n", ""]) assert.equal(send(d, LIST), null);
  assert.match(planLine(planReply("> a 8080\n", "a"), "> a 8080\n", "> a\n"), /aperte Enter no fim/);
});

test("trecho logo acima: item com subitens, parágrafo e bloco de código", () => {
  assert.equal(lastPiece("intro\n\n1. Qual banco?\n   - Postgres\n   - SQLite"), "1. Qual banco?\n   - Postgres\n   - SQLite");
  assert.equal(lastPiece("1. Qual banco?\n\n   Hoje é SQLite."), "1. Qual banco?\n\n   Hoje é SQLite.");
  assert.equal(lastPiece("um\ndois\n\ntres\nquatro"), "tres\nquatro");
  assert.equal(lastPiece("rode isto:\n\n```sh\na\n\nb\n```"), "```sh\na\n\nb\n```");
  assert.equal(lastPiece("- a\n- b"), "- b");
  assert.equal(lastPiece("só"), "só");
});

test("começo: corta em palavra e não passa do limite", () => {
  assert.equal(startOf("um dois tres quatro cinco seis sete", 25), "um dois tres quatro cinco…");
  assert.equal(startOf("a\nb\nc", 100, 2), "a\nb …");
  assert.equal(startOf("a\n\nb", 100), "a\n\nb");
});

test("resposta com / ou ! no começo não vira comando", () => {
  for (const d of ["/clear", "!rm -rf x", "> a\n/clear", "/clear\n> a"]) assert.match(send(d, "a") ?? "", /^Em resposta à sua mensagem/);
});

test("outro dia leva a data; sem hora, só a frase; o aviso de ditado vai no fim", () => {
  assert.match(send("ok", "a", { now: new Date(2026, 11, 29) }) ?? "", /^Em resposta à sua mensagem de 28\/12 às 14:32:\n\nok$/);
  assert.equal(composeReply(planReply("ok", "a"), { now }), "Em resposta à sua mensagem:\n\nok");
  assert.equal(send("> a\nok", "a", { notice: "[ditado]" }), "Em resposta à sua mensagem das 14:32:\n\n> a\n\nok\n\n[ditado]");
});

test("mensagem enviada: separa citação e resposta de novo", () => {
  const sent = send("> 1. Qual porta usar?\n8080\n> 3. Publico hoje?\nNão\n\nsó amanhã", LIST) ?? "";
  assert.deepEqual(parseReply(sent), {
    when: "14:32",
    parts: [{ quote: "1. Qual porta usar?", text: "8080" }, { quote: "3. Publico hoje?", text: "Não\n\nsó amanhã" }],
  });
  assert.equal(parseReply("Em resposta à sua mensagem, acho que não"), null);
  assert.equal(parseReply("> citação solta\nx"), null);
  assert.equal(replyBody(sent), "8080\n\nNão\n\nsó amanhã");
  assert.equal(replyBody(`${sent}\n\n[Mensagem ditada por voz e transcrita automaticamente.]`), "8080\n\nNão\n\nsó amanhã");
  assert.equal(replyBody("oi"), "oi");
  assert.equal(plainQuote("## T\n**a** e `b`\n```\nc\n```"), "T\na e b\nc");
});

test("índice e busca usam a resposta, não a citação", () => {
  const it: ChatItem = { id: "u1", seq: 1, kind: "user", rev: 1, ts, text: send("> Qual porta usar?\n8080", "Qual porta usar?") ?? "" };
  assert.equal(userMessages([it], now)[0].text, "8080");
  assert.equal(findHits([it], "porta").length, 0);
  assert.equal(findHits([it], "8080").length, 1);
});

test("Enter numa linha citada", () => {
  const v = "> ab cd\n> ef";
  assert.equal(enterEdit(v, 7, 7), null);
  assert.deepEqual(enterEdit(v, 5, 5), { from: 5, to: 5, text: "\n\n> ", cursor: 6 });
  assert.deepEqual(enterEdit(v, 10, 10), { from: 8, to: 8, text: "\n", cursor: 8 });
  assert.equal(enterEdit("minha linha", 3, 3), null);
});

test("ditado: no cursor; numa linha citada, embaixo dela", () => {
  assert.deepEqual(dictateInto("> a\n", 4, 4, "oi"), { value: "> a\noi ", cursor: 7 });
  assert.deepEqual(dictateInto("> a\n> b", 2, 2, "oi"), { value: "> a\noi\n> b", cursor: 6 });
});

test("rascunho: citação intacta ou tudo apagado não fica guardado", () => {
  assert.equal(keepable("> a\n\n", "> a\n"), false);
  assert.equal(keepable("  \n", "> a\n"), false);
  assert.equal(keepable("> a\nok", "> a\n"), true);
});

test("rascunho por mensagem: guarda inteiro, separa por conversa, apaga e limita", () => {
  const m = new Map<string, string>();
  const st = { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
  const big = "x".repeat(50_000);
  assert.ok(writeReply(st, "s:1|a", { text: big, notice: "n" }, 1));
  assert.deepEqual(readReply(st, "s:1|a"), { text: big, notice: "n" });
  writeReply(st, "s:2|b", { text: "b" }, 2);
  assert.deepEqual([...replyKeys(st, "s:1|")], ["a"]);
  writeReply(st, "s:1|a", null, 3);
  assert.equal(readReply(st, "s:1|a"), null);
  for (let i = 0; i < 40; i++) writeReply(st, `s:3|${i}`, { text: "x" }, 10 + i);
  assert.equal(replyKeys(st, "s:3|").size, 30);
  assert.equal(writeReply({ getItem: () => null, setItem: () => { throw new Error("cheio"); } }, "k", { text: "x" }, 1), false);
});
