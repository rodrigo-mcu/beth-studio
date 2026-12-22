import { test } from "node:test";
import assert from "node:assert/strict";
import { currentMessage, drawCount, stepMessage, userMessages, type OwnMessage } from "../src/lib/chatIndex.ts";
import type { ChatItem } from "../src/lib/chat.ts";
import { eventMatches, shortcutCatalog, shortcutLabel } from "../src/lib/shortcut.ts";

const NOW = new Date(2026, 11, 22, 15, 0, 0);
const at = (d: number, h: number, m: number) => new Date(2026, 11, d, h, m, 0).toISOString();
const u = (id: string, text: string, over: Partial<ChatItem> = {}): ChatItem => ({ id, seq: 1, kind: "user", text, rev: 1, ts: at(22, 9, 5), ...over });

test("só as mensagens da pessoa, numa linha, com hora e dia", () => {
  const list = userMessages(
    [
      u("a", "  primeira\n\nlinha  ", { ts: at(21, 8, 0) }),
      { id: "x", seq: 2, kind: "assistant", rev: 1, blocks: [{ kind: "text", text: "oi" }] },
      u("n1", "<task-notification><summary>x</summary></task-notification>"),
      u("n2", "[Request interrupted by user]"),
      u("b", "de verdade <system-reminder>x</system-reminder>"),
      { id: "s", seq: 3, kind: "separator", text: "Conversa compactada", rev: 1 },
    ],
    NOW,
  );
  assert.deepEqual(list, [
    { id: "a", text: "primeira linha", time: "08:00", day: "Ontem" },
    { id: "b", text: "de verdade", time: "09:05", day: "Hoje" },
  ]);
});

test("mensagem só com imagem tem nome; texto longo é cortado", () => {
  const list = userMessages([u("a", "![image](C:/x/a.png)"), u("b", "", { images: 2 }), u("c", "olha ![image](C:/x/a.png) isto"), u("d", "x".repeat(500))], NOW);
  assert.deepEqual(list.slice(0, 3).map((m) => m.text), ["1 imagem", "2 imagens", "olha isto"]);
  assert.ok(list[3].text.length <= 200);
});

const msgs = ["a", "b", "c", "d"].map((id): OwnMessage => ({ id, text: id, time: "", day: "" }));

test("ponto atual: a última mensagem que já passou da linha de leitura", () => {
  const drawn = [{ id: "b", top: -900 }, { id: "c", top: 40 }, { id: "d", top: 700 }];
  assert.equal(currentMessage(msgs, drawn, { line: 100, atEnd: false, pinned: null }), 2);
  assert.equal(currentMessage(msgs, drawn, { line: 0, atEnd: false, pinned: null }), 1);
  assert.equal(currentMessage(msgs, drawn, { line: -1000, atEnd: false, pinned: null }), 0, "acima da primeira desenhada: a anterior a ela");
  assert.equal(currentMessage(msgs, drawn, { line: 0, atEnd: true, pinned: null }), 3, "no fim: a última");
  assert.equal(currentMessage(msgs, drawn, { line: 0, atEnd: true, pinned: "b" }), 1, "a escolhida vale até a pessoa rolar");
  assert.equal(currentMessage(msgs, [], { line: 0, atEnd: false, pinned: "sumiu" }), 3, "nada desenhado");
  assert.equal(currentMessage([], [], { line: 0, atEnd: false, pinned: null }), -1);
});

test("anterior e próxima: no meio da resposta, anterior volta ao começo dela", () => {
  assert.equal(stepMessage(4, 2, -1, false), 1);
  assert.equal(stepMessage(4, 2, -1, true), 2);
  assert.equal(stepMessage(4, 2, 1, true), 3);
  assert.equal(stepMessage(4, 0, -1, false), "start");
  assert.equal(stepMessage(4, 3, 1, false), "end");
  assert.equal(stepMessage(0, -1, -1, false), null);
});

test("quantas mensagens desenhar para alcançar uma: nunca menos que hoje, em páginas do Fluido", () => {
  const items = Array.from({ length: 1000 }, (_, i) => ({ id: `i${i}` }) as ChatItem);
  assert.equal(drawCount(items, "i990", 80, 4), 80);
  assert.equal(drawCount(items, "i200", 80, 4), 201); // 802 mensagens / 4
  assert.equal(drawCount(items, "nada", 80, 4), 80);
});

const key = (k: string, over: Partial<KeyboardEvent> = {}) => ({ key: k, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...over }) as KeyboardEvent;
test("atalhos: Alt+seta, sem repetir outro atalho nem pegar a seta pura", () => {
  const cat = shortcutCatalog();
  const prev = cat.find((s) => s.id === "chat_prev_message")!;
  const next = cat.find((s) => s.id === "chat_next_message")!;
  assert.equal(shortcutLabel(prev.def()), "Alt+↑");
  assert.equal(shortcutLabel(next.def()), "Alt+↓");
  assert.ok(eventMatches(key("ArrowUp", { altKey: true }), prev.def()));
  for (const over of [{}, { shiftKey: true }, { ctrlKey: true }, { altKey: true, shiftKey: true }]) assert.equal(eventMatches(key("ArrowUp", over), prev.def()), false);
  const defs = cat.map((s) => s.def().toLowerCase());
  assert.equal(new Set(defs).size, defs.length);
});
