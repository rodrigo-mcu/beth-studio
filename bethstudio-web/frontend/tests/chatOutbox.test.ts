import { test } from "node:test";
import assert from "node:assert/strict";
import { chatDraft, otherQueued, pendingLabel, pendingOf, sentFromQueue } from "../src/lib/chatOutbox.ts";
import { JUST_SENT_POLL_MS, pollDelayMs, EMPTY_CHAT, type ChatItem } from "../src/lib/chat.ts";
import { isLate, LATE_MS, Outbox, settle, SLASH_MS, wireText, type OutMsg } from "../src/shared/outbox.ts";

// Textos inventados.
const T0 = 1_800_000_000_000;
const at = { session: "s", seq: 10 };
const user = (id: string, seq: number, text: string, images = 0): ChatItem => ({ id, seq, kind: "user", text, ts: new Date(T0 + seq).toISOString(), images, rev: 1 });
const chat = (items: ChatItem[], queued: { id: string; text: string; ts?: string }[] = []) => ({ session: "s", items, queued, hasOlder: false });
const mem = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
};
const conn = (answer: (body: Record<string, unknown>) => unknown) => {
  const calls: Record<string, unknown>[] = [];
  return {
    calls,
    api: async (_: string, b: unknown) => {
      calls.push(b as Record<string, unknown>);
      const r = answer(b as Record<string, unknown>);
      if (r instanceof Error) throw r;
      return r as never;
    },
    paste: () => false,
    send: () => false,
  };
};
const http = (status: number, error: string, data = {}) => Object.assign(new Error(error), { status, data: { error, ...data } });
const settled = async () => {
  for (let i = 0; i < 30; i++) await new Promise((r) => setTimeout(r, 0));
};
const label = (m: OutMsg, p = {}) => pendingLabel(m, { queued: false, late: false, agent: "Claude", ...p });

test("envio: aparece na hora, várias em ordem, e cada uma dá lugar à sua na conversa", async () => {
  const box = new Outbox({ key: "t", store: mem(), now: () => T0, sleep: async () => undefined });
  const c = conn(() => ({ ok: true, at: T0 }));
  box.send(c, chatDraft(1, "primeira", at));
  box.send(c, chatDraft(1, "ok", at));
  box.send(c, chatDraft(1, "ok", at));
  assert.deepEqual(box.list(1).map(wireText), ["primeira", "ok", "ok"]); // antes de qualquer resposta do PC
  assert.equal(label(box.list(1)[0]).text, "Enviando…");
  await settled();
  assert.deepEqual(c.calls.map((x) => x.text), ["primeira", "ok", "ok"]);
  assert.equal(label(box.list(1)[0]).text, "Enviada");
  // só a primeira "ok" foi gravada: a segunda continua à vista
  let s = settle(box.list(1), chat([user("a", 11, "primeira"), user("b", 12, "ok")]), 0, T0);
  assert.deepEqual(pendingOf(box.list(1), s).map(wireText), ["ok"]);
  box.settled(1, "s", s);
  s = settle(box.list(1), chat([user("a", 11, "primeira"), user("b", 12, "ok")]), 0, T0);
  assert.equal(pendingOf(box.list(1), s).length, 1); // a mesma mensagem não serve para as duas
  s = settle(box.list(1), chat([user("a", 11, "primeira"), user("b", 12, "ok"), user("c", 13, "ok")]), 0, T0);
  assert.equal(pendingOf(box.list(1), s).length, 0);
});

test("texto igual a uma mensagem antiga da conversa não some antes da hora", () => {
  const m: OutMsg = { ...chatDraft(1, "sim", at), id: "x", at: T0, state: "delivered", doneAt: T0, pcAt: T0 };
  assert.equal(settle([m], chat([user("velha", 9, "sim")]), 0, T0).gone.length, 0);
  assert.equal(settle([m], chat([user("nova", 11, "sim")]), 0, T0).gone.length, 1);
});

test("anexo e texto que o agente reescreve casam com o que foi mandado", () => {
  const m = (t: string): OutMsg => ({ ...chatDraft(1, t, at), id: "x", at: T0, state: "delivered", doneAt: T0, pcAt: T0 });
  assert.equal(settle([m("olha ![image](C:/tmp/a b.png) aqui")], chat([user("a", 11, "olha [Image #1] aqui", 1)]), 0, T0).gone.length, 1);
  assert.equal(settle([m("linha 1\n\nlinha 2  ")], chat([user("a", 11, "linha 1\nlinha 2")]), 0, T0).gone.length, 1);
  assert.equal(settle([m("/compact foco nos testes")], chat([user("a", 11, "/compact foco nos testes")]), 0, T0).gone.length, 1);
});

test("comando sai da tela sozinho; um caminho que começa com / não", () => {
  const m = (t: string, command: boolean): OutMsg => ({ ...chatDraft(1, t, at, { command }), id: "x", at: T0, state: "delivered", doneAt: T0, pcAt: T0 });
  const later = T0 + SLASH_MS;
  assert.equal(settle([m("/model", true)], chat([]), 0, later).gone.length, 1);
  assert.equal(settle([m("/tmp/log.txt tem o erro", false)], chat([]), 0, later).gone.length, 0);
  assert.equal(isLate(m("/tmp/log.txt tem o erro", false), T0 + LATE_MS), true);
});

test("comando vai como teclas; texto vai como colagem", async () => {
  const box = new Outbox({ key: "t", store: mem(), now: () => T0, sleep: async () => undefined });
  const c = conn(() => ({ ok: true, at: T0 }));
  box.send(c, chatDraft(1, "/compact", at, { command: true }));
  box.send(c, chatDraft(1, "oi", at));
  await settled();
  assert.deepEqual(c.calls.map((x) => x.kind), ["command", ""]);
});

test("falha: diz o motivo, guarda o texto e só tenta de novo com um clique, com o mesmo id", async () => {
  const store = mem();
  const box = new Outbox({ key: "t", store, now: () => T0, sleep: async () => undefined });
  let ok = false;
  const c = conn(() => (ok ? { ok: true, at: T0 } : http(410, "Este terminal não está mais aberto no PC.")));
  const id = box.send(c, chatDraft(1, "não me perca", at));
  await settled();
  const l = label(box.list(1)[0]);
  assert.deepEqual([l.text, l.tone, l.detail], ["Não enviada", "err", "Este terminal não está mais aberto no PC."]);
  await settled();
  assert.equal(c.calls.length, 1); // nada sai sozinho
  // F5: continua lá
  assert.equal(new Outbox({ key: "t", store, now: () => T0 }).list(1)[0].body, "não me perca");
  assert.equal(new Outbox({ key: "outra", store, now: () => T0 }).list(1).length, 0); // o celular tem a lista dele
  ok = true;
  box.retry(c, id);
  await settled();
  assert.equal(box.list(1)[0].state, "delivered");
  assert.equal(c.calls[0].id, c.calls[1].id);
});

test("fila do Studio: some do provisório quando entra; recusada, o texto fica", async () => {
  const box = new Outbox({ key: "t", store: mem(), now: () => T0 });
  let enter!: () => void;
  const p = box.hold(chatDraft(1, "depois", at), () => new Promise<void>((r) => (enter = r)));
  assert.equal(label(box.list(1)[0]).text, "Entrando na fila…");
  enter();
  await p;
  assert.equal(box.list(1).length, 0);
  await box.hold(chatDraft(1, "depois", at), async () => {
    throw new Error("a fila deste terminal está cheia");
  });
  assert.equal(label(box.list(1)[0]).detail, "Não entrou na fila: a fila deste terminal está cheia.");
  assert.equal(box.take(box.list(1)[0].id)?.body, "depois");
});

test("fila do Studio: a que foi mandada continua à vista até a conversa; a apagada não", () => {
  const items = [{ id: "a", text: "um", at: 1 }, { id: "b", text: "dois", at: 2 }];
  const view = (left: typeof items, sent?: { id: string; at: number }) => ({ key: "k", phase: "ready", paused: false, items: left, sent });
  assert.equal(sentFromQueue(items, view([items[1]])), null); // tirada da fila
  assert.equal(sentFromQueue(items, view([items[1]], { id: "a", at: T0 }))?.item.text, "um");
  assert.equal(sentFromQueue([items[1]], view([items[1]], { id: "a", at: T0 })), null); // a mesma não conta duas vezes
  const box = new Outbox({ key: "t", store: mem(), now: () => T0 + 50 });
  box.adopt({ ...chatDraft(1, "um", { session: "", seq: -1 }), session: "s" }, T0);
  assert.equal(label(box.list(1)[0]).text, "Enviada");
  assert.equal(settle(box.list(1), chat([{ ...user("x", 11, "um"), ts: new Date(T0 + 400).toISOString() }]), null, T0 + 60).gone.length, 1);
  assert.equal(settle(box.list(1), chat([{ ...user("x", 11, "um"), ts: new Date(T0 - 60_000).toISOString() }]), null, T0 + 60).gone.length, 0);
});

test("fila do agente: a minha aparece uma vez; a de outro lugar também aparece", () => {
  const m: OutMsg = { ...chatDraft(1, "minha", at), id: "x", at: T0, state: "delivered", doneAt: T0, pcAt: T0 };
  const queued = [{ id: "q11", text: "minha" }, { id: "q12", text: "do celular" }, { id: "q13", text: "minha" }];
  assert.deepEqual(otherQueued({ queued }, [m]).map((q) => q.id), ["q12", "q13"]);
  const s = settle([m], chat([], queued), 0, T0);
  assert.ok(s.queued.has("x"));
  assert.match(label(m, { queued: true }).text, /^Na fila do Claude/);
});

test("não apareceu na conversa: avisa sem dizer que falhou", () => {
  const m: OutMsg = { ...chatDraft(1, "oi", at), id: "x", at: T0, state: "delivered", doneAt: T0, pcAt: T0 };
  assert.equal(isLate(m, T0 + LATE_MS - 1), false);
  assert.equal(isLate(m, T0 + LATE_MS), true);
  assert.equal(label(m, { late: true }).tone, "warn");
});

test("logo depois do envio a conversa é lida mais rápido; escondida, não", () => {
  assert.equal(pollDelayMs({ ...EMPTY_CHAT, state: "ok" }, false, true), JUST_SENT_POLL_MS);
  assert.equal(pollDelayMs({ ...EMPTY_CHAT, state: "ok" }, false), 2000);
  assert.equal(pollDelayMs({ ...EMPTY_CHAT, state: "ok" }, true, true), 5000);
});
