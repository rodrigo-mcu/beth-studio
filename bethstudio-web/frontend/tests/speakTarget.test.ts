import test from "node:test";
import assert from "node:assert/strict";
import { deliverToChat, placeOf, speakTarget, speakTitle, takeDictated } from "../src/lib/speakTarget.ts";
import { joinDraft, readDraft, writeDraft, draftAfterKeyChange, DRAFT_MAX_CHARS, type DraftStorage } from "../src/lib/chatDraft.ts";

const mem = (): DraftStorage & { m: Map<string, string> } => {
  const m = new Map<string, string>();
  return { m, getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v) };
};

test("destino do ditado: segue a visão do terminal, não o botão que abriu o Falar", () => {
  assert.equal(speakTarget({ mode: "chat", asked: "any", last: undefined }), "chat");
  assert.equal(speakTarget({ mode: "chat", asked: "any", last: "terminal" }), "chat");
  assert.equal(speakTarget({ mode: "terminal", asked: "any", last: "chat" }), "terminal");
  // trocou para "Só terminal" durante a transcrição: o campo do chat não existe mais
  assert.equal(speakTarget({ mode: "terminal", asked: "chat", last: "chat" }), "terminal");
});

test("destino do ditado em Os dois: onde estava o foco; sem foco claro, terminal", () => {
  assert.equal(speakTarget({ mode: "both", asked: "any", last: "chat" }), "chat");
  assert.equal(speakTarget({ mode: "both", asked: "any", last: "terminal" }), "terminal");
  assert.equal(speakTarget({ mode: "both", asked: "any", last: undefined }), "terminal");
  assert.equal(speakTarget({ mode: "both", asked: "chat", last: "terminal" }), "chat"); // microfone do próprio chat
});

test("onde está o foco: chat, tela do terminal ou nenhum dos dois (botões da barra)", () => {
  const el = (hits: Record<string, string>) => ({
    closest: (s: string) => (s in hits ? { getAttribute: () => hits[s] } : null),
  });
  assert.deepEqual(placeOf(el({ "[data-chat-pane]": "7", "[data-term-pane]": "7" })), { pane: 7, place: "chat" });
  assert.deepEqual(placeOf(el({ ".xterm": "", "[data-term-pane]": "7" })), { pane: 7, place: "terminal" });
  assert.equal(placeOf(el({ "[data-term-pane]": "7" })), null);
  assert.equal(placeOf(el({})), null);
});

test("texto ditado: o campo do chat recebe; sem campo aberto, fica guardado e não se perde", () => {
  const st = mem();
  assert.equal(deliverToChat(st, 3, "bom dia", () => true, 1), "field");
  assert.equal(takeDictated(st, 3), "");
  assert.equal(deliverToChat(st, 3, "bom dia", () => false, 1), "stored");
  assert.equal(deliverToChat(st, 3, "segunda fala", () => false, 2), "stored");
  assert.equal(takeDictated(st, 4), "");
  assert.equal(takeDictated(st, 3), "bom dia\nsegunda fala");
  assert.equal(takeDictated(st, 3), ""); // só uma vez
});

test("texto ditado: sem lugar para guardar, avisa (quem chama cola no terminal)", () => {
  const full: DraftStorage = { getItem: () => null, setItem: () => { throw new Error("cheio"); } };
  assert.equal(deliverToChat(full, 3, "bom dia", () => false, 1), "failed");
  const st = mem();
  assert.equal(deliverToChat(st, 3, "x".repeat(DRAFT_MAX_CHARS + 1), () => false, 1), "failed");
  assert.equal(takeDictated(st, 3), "");
});

test("rascunho: o que entrou antes de a sessão aparecer não some quando ela já tinha rascunho", () => {
  assert.equal(draftAfterKeyChange("p:3", "ditado agora", "guardado"), "guardado\nditado agora");
  assert.equal(draftAfterKeyChange("p:3", "igual", "igual"), "igual");
  assert.equal(draftAfterKeyChange("p:3", "ditado agora", ""), "ditado agora");
  assert.equal(draftAfterKeyChange("p:3", "", "guardado"), "guardado");
  assert.equal(draftAfterKeyChange("s:abc", "de outra conversa", "guardado"), "guardado");
  const st = mem();
  writeDraft(st, "s:aaaaaaaa", "a", 1);
  assert.equal(joinDraft(readDraft(st, "s:aaaaaaaa"), "b"), "a\nb");
});

test("o Falar diz para onde o texto vai", () => {
  assert.equal(speakTitle("chat", "Claude"), "Falar para o chat de Claude");
  assert.equal(speakTitle("terminal", "Claude"), "Falar para o terminal Claude");
});
