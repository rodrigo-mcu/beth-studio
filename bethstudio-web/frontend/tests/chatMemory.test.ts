import assert from "node:assert/strict";
import { test } from "node:test";
import { EMPTY_CHAT, type ChatItem, type ChatModel } from "../src/lib/chat.ts";
import { drawFrom, FIRST_DRAW, recallChat, rememberChat, TextCache } from "../src/lib/chatMemory.ts";

const conn = {};
const item = (i: number, kind: ChatItem["kind"] = "assistant"): ChatItem => ({ id: `i${i}`, seq: i, kind, rev: 1 });
const model = (session: string, over: Partial<ChatModel> = {}): ChatModel => ({ ...EMPTY_CHAT, state: "ok", session, items: [item(1)], ...over });

test("a conversa volta só se o terminal ainda mostra a mesma sessão", () => {
  const m = model("s1");
  rememberChat(conn, 1, m, 0);
  assert.equal(recallChat(conn, 1, "s1", 1000), m);
  assert.equal(recallChat(conn, 1, "s2", 1000), null);
  assert.equal(recallChat(conn, 1, undefined, 1000), null);
  assert.equal(recallChat({}, 1, "s1", 1000), null);
  assert.equal(recallChat(conn, 2, "s1", 1000), null);
  assert.equal(recallChat(conn, 1, "s1", 11 * 60_000), null);
});

test("o aviso de sessão trocada não volta com a aba; conversa que não abriu não é guardada", () => {
  rememberChat(conn, 1, model("s1", { switched: true }), 0);
  assert.equal(recallChat(conn, 1, "s1", 1)?.switched, false);
  rememberChat(conn, 1, model("s1", { state: "erro" }), 0);
  assert.equal(recallChat(conn, 1, "s1", 1), null);
});

test("guarda poucas conversas: sai a mais antiga", () => {
  for (let i = 0; i < 12; i++) rememberChat(conn, i, model("s"), i);
  assert.equal(recallChat(conn, 3, "s", 12), null);
  assert.ok(recallChat(conn, 4, "s", 12));
});

test("a primeira parte começa numa mensagem da pessoa e nunca antes da janela", () => {
  const items = Array.from({ length: 200 }, (_, i) => item(i, i % 15 === 0 ? "user" : "assistant"));
  const from = drawFrom(items, FIRST_DRAW, 0);
  assert.equal(items[from].kind, "user");
  assert.ok(items.length - from >= FIRST_DRAW);
  assert.equal(drawFrom(items, FIRST_DRAW, 190), 190);
  assert.equal(drawFrom(items, Infinity, 5), 5);
  assert.equal(drawFrom(items.slice(0, 10), FIRST_DRAW, 0), 0);
});

test("turno enorme: a primeira parte tem teto, e cada parte seguinte avança", () => {
  const items = Array.from({ length: 1000 }, (_, i) => item(i));
  let drawn = FIRST_DRAW;
  let last = items.length;
  for (let n = 0; n < 40 && last > 0; n++) {
    const from = drawFrom(items, drawn, 0);
    assert.ok(from < last, `parou em ${last}`);
    last = from;
    drawn = items.length - from + 60;
  }
  assert.equal(last, 0);
});

test("o resultado guardado depende do texto e do resto, e o teto vale", () => {
  const c = new TextCache(40);
  let made = 0;
  const make = (v: string) => () => (made++, v);
  assert.equal(c.get("a", "x", make("1")), "1");
  assert.equal(c.get("a", "x", make("2")), "1");
  assert.equal(c.get("a", "y", make("3")), "3");
  assert.equal(made, 2);
  c.get("b".repeat(20), "x", make("c".repeat(19)));
  assert.equal(c.get("a", "y", make("4")), "4"); // saiu pelo teto
});
