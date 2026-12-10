import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_BASE_PX, CHAT_SCALE, fieldPx, loadViewPrefs, parseViewPrefs, saveViewPrefs, stepText, TERM_SIZE, textLimits } from "../src/lib/phoneChat.ts";
import { loadPhoneView, otherView, parsePhoneView, phoneChatRoute, savePhoneView, PHONE_VIEW_KEY } from "../src/lib/phoneChat.ts";

function memStore() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), m };
}

test("o padrão do celular continua sendo a tela do terminal", () => {
  assert.equal(parsePhoneView(null), "terminal");
  assert.equal(parsePhoneView(""), "terminal");
  assert.equal(parsePhoneView("lixo"), "terminal");
  assert.equal(loadPhoneView(memStore()), "terminal");
});

test("a escolha é lembrada e o botão alterna as duas visões", () => {
  const s = memStore();
  savePhoneView(otherView(loadPhoneView(s)), s);
  assert.equal(s.m.get(PHONE_VIEW_KEY), "chat");
  assert.equal(loadPhoneView(s), "chat");
  savePhoneView(otherView(loadPhoneView(s)), s);
  assert.equal(loadPhoneView(s), "terminal");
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
  assert.equal(loadPhoneView(broken), "terminal");
  assert.doesNotThrow(() => savePhoneView("chat", broken));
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
