import { test } from "node:test";
import assert from "node:assert/strict";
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
