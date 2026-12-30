import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { actionVerb, askedAction, contextParts, groupedCount, replyMeta, tokensLabel } from "../src/lib/chatClean.ts";
import { fluidRows } from "../src/lib/chatFluid.ts";
import { buildRows } from "../src/lib/chatView.ts";
import { CHAT_STYLE_LABEL, parseChatStyle, type ChatBlock, type ChatItem } from "../src/lib/chat.ts";

let n = 0;
const ts = () => new Date(2026, 11, 30, 10, n).toISOString();
const user = (text = "faz isso"): ChatItem => ({ id: `u${++n}`, seq: n, kind: "user", text, ts: ts(), rev: 1 });
const asst = (...blocks: ChatBlock[]): ChatItem => ({ id: `a${++n}`, seq: n, kind: "assistant", ts: ts(), blocks, done: true, rev: 1 });
const txt = (text: string): ChatBlock => ({ kind: "text", text });
const tool = (t: string, over: Partial<ChatBlock> = {}): ChatBlock => ({ kind: "tool", tool: t, brief: "npm test", has_result: true, ...over });
const pend = (t: string, brief = "npm test") => tool(t, { pending: true, has_result: false, brief });
const rows = (items: ChatItem[], busy = false) => fluidRows(buildRows(items), { busy, cut: false });

test("estilo Limpo: existe pelo nome e o padrão continua Balões", () => {
  assert.equal(parseChatStyle("clean"), "clean");
  assert.equal(CHAT_STYLE_LABEL.clean, "Limpo");
  assert.equal(parseChatStyle(null), "bubbles");
  assert.equal(parseChatStyle("limpo"), "bubbles");
});

test("série longa: as primeiras se juntam e as cinco últimas ficam à vista", () => {
  assert.deepEqual([1, 5, 6, 7, 20].map(groupedCount), [0, 0, 0, 2, 15]);
});

test("verbo da ação: em curso, concluída, esperando a pessoa e interrompida", () => {
  assert.equal(actionVerb(pend("Bash"), false), "Executando");
  assert.equal(actionVerb(pend("Bash"), true), "Executar");
  assert.equal(actionVerb(tool("Read"), false), "Leu");
  assert.equal(actionVerb(tool("Bash", { err: true }), true), "Executou");
  assert.equal(actionVerb(tool("Edit", { has_result: false }), false), "Editar");
  assert.equal(actionVerb(tool("mcp__x"), false), "mcp__x");
});

test("cartão de permissão mostra o comando só quando dá para saber qual é", () => {
  assert.deepEqual(askedAction([user(), asst(txt("vou"), pend("Bash"))]), { verb: "Executar", text: "npm test" });
  assert.equal(askedAction([asst(pend("Bash"), pend("Read"))]), null);
  assert.equal(askedAction([asst(pend("Bash", ""))]), null);
  assert.equal(askedAction([asst(tool("Bash"))]), null);
  assert.equal(askedAction([]), null);
});

test("modelo e tokens só no último turno, já respondido", () => {
  const usage = { tokens: 1000, output: 1204, model: "claude-sonnet-5-5" };
  const talk = [user(), asst(txt("um")), user(), asst(tool("Read"), txt("dois"))];
  const r = replyMeta(rows(talk), usage);
  assert.equal(r?.key, talk[3].id);
  assert.deepEqual(r?.meta, { model: "Sonnet 5.5", output: 1204 });
  assert.equal(replyMeta(rows(talk, true), usage), null); // ainda trabalhando
  assert.equal(replyMeta(rows([user(), asst(tool("Read"))]), usage), null); // acabou sem resposta
  assert.equal(replyMeta(rows(talk), null), null);
  assert.equal(replyMeta(rows(talk), { tokens: 5 }), null);
});

test("contagens", () => {
  assert.equal(tokensLabel(1), "1 token");
  assert.equal(tokensLabel(1204), "1.204 tokens");
  assert.equal(tokensLabel(1234567), "1.234.567 tokens");
  assert.deepEqual(contextParts({ tokens: 138_705, model: "claude-sonnet-5-5" }, "auto"), { model: "Sonnet 5.5", count: "139 mil tokens (69%)" });
  assert.deepEqual(contextParts({ tokens: 500 }, "auto"), { model: "", count: "500 tokens" });
  assert.equal(contextParts(null, "auto"), null);
});

test("o CSS do Limpo não alcança os outros estilos", () => {
  const css = readFileSync(new URL("../src/chatClean.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "").replace(/@keyframes[^{]+\{(?:[^{}]*\{[^{}]*\})*[^{}]*\}/g, "");
  const heads = [...css.matchAll(/([^{}]+)\{/g)].map((m) => m[1].trim()).filter((s) => !s.startsWith("@"));
  assert.ok(heads.length > 80);
  for (const h of heads) assert.ok(/\[data-layout="clean"\]|\.cl-/.test(h), h);
});
