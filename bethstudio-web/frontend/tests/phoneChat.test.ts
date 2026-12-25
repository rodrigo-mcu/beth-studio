import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_BASE_PX, CHAT_SCALE, fieldPx, loadViewPrefs, parseViewPrefs, saveViewPrefs, stepText, TERM_SIZE, textLimits } from "../src/lib/phoneChat.ts";
import { loadPhoneView, otherView, parseChatPanes, phoneChatRoute, savePhoneView, PHONE_CHAT_PANES_KEY } from "../src/lib/phoneChat.ts";

function memStore() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), m };
}

test("o padrão do celular continua sendo a tela do terminal", () => {
  for (const v of [null, "", "lixo", "{}", "3", '["3",null,1.5]']) assert.deepEqual(parseChatPanes(v), []);
  assert.equal(loadPhoneView(7, memStore()), "terminal");
});

test("a escolha é de cada terminal: ligar o chat em um não muda os outros", () => {
  const s = memStore();
  savePhoneView(7, otherView(loadPhoneView(7, s)), undefined, s);
  assert.equal(loadPhoneView(7, s), "chat");
  assert.equal(loadPhoneView(8, s), "terminal");
  savePhoneView(8, "chat", undefined, s);
  savePhoneView(7, otherView(loadPhoneView(7, s)), undefined, s);
  assert.equal(loadPhoneView(7, s), "terminal");
  assert.equal(loadPhoneView(8, s), "chat");
});

test("a escolha única antiga não liga o chat em todos os terminais", () => {
  const s = memStore();
  s.setItem("bethphone.chatview", "chat");
  assert.equal(loadPhoneView(7, s), "terminal");
});

test("terminais fechados saem da lista ao gravar", () => {
  const s = memStore();
  savePhoneView(7, "chat", undefined, s);
  savePhoneView(8, "chat", new Set([8, 9]), s);
  assert.deepEqual(parseChatPanes(s.m.get(PHONE_CHAT_PANES_KEY)), [8]);
});

test("sem armazenamento o celular fica no terminal e não quebra", () => {
  const broken = {
    getItem: () => {
      throw new Error("negado");
    },
    setItem: () => {
      throw new Error("negado");
    },
  };
  assert.equal(loadPhoneView(7, broken), "terminal");
  assert.doesNotThrow(() => savePhoneView(7, "chat", undefined, broken));
});

test("as rotas do celular são só de leitura e ficam em /api/phone/chat", () => {
  assert.equal(phoneChatRoute("poll"), "/api/phone/chat/poll");
  assert.equal(phoneChatRoute("older"), "/api/phone/chat/older");
  assert.equal(phoneChatRoute("close"), "/api/phone/chat/close");
});

test("tamanho do texto: os padrões não mudam (terminal 13 px, chat 100%)", () => {
  const p = parseViewPrefs(null);
  assert.deepEqual(p, { size: 13, wrap: true, chat: 100 });
  assert.equal(fieldPx(p, "terminal"), 13);
  assert.equal(fieldPx(p, "chat"), 13);
  // preferência antiga (sem "chat") continua valendo
  assert.deepEqual(parseViewPrefs(JSON.stringify({ size: 16, wrap: false })), { size: 16, wrap: false, chat: 100 });
});

test("tamanho do texto: o chat em balões cresce até 250% (~39 px)", () => {
  let p = parseViewPrefs(null);
  for (let i = 0; i < 40; i++) p = stepText(p, "chat", 1);
  assert.equal(p.chat, CHAT_SCALE.max);
  assert.ok((CHAT_BASE_PX * p.chat) / 100 >= 38);
  assert.equal(textLimits(p, "chat").canGrow, false);
  assert.equal(textLimits(p, "chat").canShrink, true);
  assert.equal(p.size, 13, "o A+ do chat não mexe no terminal");
  assert.equal(fieldPx(p, "chat"), Math.round(13 * 2.5));
  for (let i = 0; i < 40; i++) p = stepText(p, "chat", -1);
  assert.equal(p.chat, CHAT_SCALE.min);
  assert.equal(textLimits(p, "chat").canShrink, false);
});

test("tamanho do texto: a tela do terminal mantém o limite de 10 a 20 px", () => {
  let p = parseViewPrefs(null);
  for (let i = 0; i < 40; i++) p = stepText(p, "terminal", 1);
  assert.equal(p.size, TERM_SIZE.max);
  assert.equal(p.size, 20);
  assert.equal(p.chat, 100, "o A+ do terminal não mexe no chat");
  for (let i = 0; i < 40; i++) p = stepText(p, "terminal", -1);
  assert.equal(p.size, 10);
});

test("tamanho do texto: valores fora do limite ou lixo voltam para dentro", () => {
  assert.deepEqual(parseViewPrefs(JSON.stringify({ size: 99, chat: 9999 })), { size: 20, wrap: true, chat: 250 });
  assert.deepEqual(parseViewPrefs(JSON.stringify({ size: "x", chat: null })), { size: 13, wrap: true, chat: 100 });
  assert.deepEqual(parseViewPrefs("{quebrado"), { size: 13, wrap: true, chat: 100 });
  const s = memStore();
  saveViewPrefs({ size: 15, wrap: true, chat: 180 }, s);
  assert.deepEqual(loadViewPrefs(s), { size: 15, wrap: true, chat: 180 });
});
