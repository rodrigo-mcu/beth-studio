import { test } from "node:test";
import assert from "node:assert/strict";
import { marginRows, workParts } from "../src/lib/chatMargin.ts";
import { fluidRows, type WorkSummary } from "../src/lib/chatFluid.ts";
import { buildRows } from "../src/lib/chatView.ts";
import { mayFold } from "../src/lib/chatFold.ts";
import { CHAT_STYLE_LABEL, parseChatStyle, type ChatBlock, type ChatItem } from "../src/lib/chat.ts";

const NOW = new Date(2026, 11, 28, 15, 0, 0);
const at = (h: number, m: number) => new Date(2026, 11, 28, h, m, 0).toISOString();
let n = 0;
const user = (ts: string, text = "faz isso"): ChatItem => ({ id: `u${++n}`, seq: n, kind: "user", text, ts, rev: 1 });
const asst = (ts: string, ...blocks: ChatBlock[]): ChatItem => ({ id: `a${++n}`, seq: n, kind: "assistant", ts, blocks, done: true, rev: 1 });
const txt = (text: string): ChatBlock => ({ kind: "text", text });
const HOOK = "<task-notification>\n<summary>Stop hook feedback</summary>\n</task-notification>";
const shape = (items: ChatItem[]) => marginRows(fluidRows(buildRows(items, NOW), { busy: false, cut: false })).map((r) => (r.notes.length ? `${r.row.type}+${r.notes.length}` : r.row.type));

test("estilo Margem: existe pelo nome e o padrão continua Balões", () => {
  assert.equal(parseChatStyle("margin"), "margin");
  assert.equal(CHAT_STYLE_LABEL.margin, "Margem");
  assert.equal(parseChatStyle(null), "bubbles");
  assert.equal(parseChatStyle("margem"), "bubbles");
});

test("aviso interno vai para a margem da resposta que ele provocou", () => {
  assert.deepEqual(shape([user(at(10, 0)), asst(at(10, 1), txt("oi")), user(at(10, 2), HOOK), asst(at(10, 3), txt("feito"))]), ["day", "group", "turn", "turn+1"]);
  assert.deepEqual(shape([user(at(10, 0)), user(at(10, 2), HOOK), user(at(10, 2), HOOK), asst(at(10, 3), txt("feito"))]), ["day", "group", "turn+2"]);
});

test("aviso sem resposta depois, antes de mensagem sua ou de interrupção fica na própria linha", () => {
  assert.deepEqual(shape([asst(at(10, 1), txt("oi")), user(at(10, 2), HOOK)]), ["day", "turn", "note"]);
  assert.deepEqual(shape([asst(at(10, 1), txt("oi")), user(at(10, 2), HOOK), user(at(10, 3))]), ["day", "turn", "note", "group"]);
  assert.deepEqual(shape([asst(at(10, 1), txt("oi")), user(at(10, 2), "[Request interrupted by user]"), asst(at(10, 3), txt("feito"))]), ["day", "turn", "note", "turn"]);
});

const work = (over: Partial<WorkSummary> = {}): WorkSummary => ({ actions: 7, errors: 0, ms: 33_000, partial: false, files: [], add: 0, del: 0, ...over });

test("registro do trabalho em linhas curtas", () => {
  assert.deepEqual(workParts(work(), false), { head: "Trabalhou 33 s", count: "7 ações", errors: "" });
  assert.deepEqual(workParts(work({ actions: 1, errors: 1, files: ["a.ts"], add: 4, del: 2 }), false), { head: "Trabalhou 33 s", count: "1 ação", errors: "1 com erro" });
  assert.deepEqual(workParts(work({ ms: null, partial: true, files: ["a", "b"], add: null, del: null }), false), { head: "Trabalhou", count: "mais de 7 ações", errors: "" });
  assert.equal(workParts(work(), true).head, "Trabalhando");
});

test("dobra com outro número de linhas", () => {
  assert.equal(mayFold("x".repeat(500)), false);
  assert.equal(mayFold("x".repeat(500), 6), true);
  assert.equal(mayFold("a\n".repeat(7), 6), true);
});
