import { test } from "node:test";
import assert from "node:assert/strict";
import {
  BLOCKED,
  isLate,
  LATE_MS,
  lineMsg,
  LINE_MS,
  MAX_PER_PANE,
  msgKey,
  OUTBOX_KEY,
  Outbox,
  outLabel,
  parseOutbox,
  settle,
  SLASH_MS,
  wireText,
  type OutDraft,
  type OutMsg,
} from "../src/phone/outbox.ts";
import type { ChatItem, ChatQueued } from "../src/lib/chat.ts";

// Textos inventados.
const T0 = 1_800_000_000_000;
const iso = (ms: number) => new Date(ms).toISOString();
const draft = (body: string, p: Partial<OutDraft> = {}): OutDraft => ({ pane: 1, images: [], body, edit: body, voice: false, long: false, chat: true, ...p });
const msg = (id: string, body: string, p: Partial<OutMsg> = {}): OutMsg => ({ ...draft(body), id, at: T0, state: "delivered", doneAt: T0, pcAt: T0, ...p });
const user = (id: string, seq: number, text: string, ts = T0 + 1000, images = 0): ChatItem => ({ id, seq, kind: "user", text, ts: iso(ts), images, rev: 1 });
const inQueue = (seq: number, text: string, ts = T0 + 500): ChatQueued => ({ id: `q${seq}`, text, ts: iso(ts) });
const chat = (items: ChatItem[], queued: ChatQueued[] = [], hasOlder = false) => ({ session: "s", items, queued, hasOlder });
const goneIds = (r: { gone: { id: string }[] }) => r.gone.map((g) => g.id);

function memStore(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init));
  return { m, getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v) };
}

type Reply = Record<string, unknown> | Error;
const http = (status: number, data: Record<string, unknown> = {}) => Object.assign(new Error((data.error as string) || `HTTP ${status}`), { status, data });

/** Conexão falsa: responde o que `answer` mandar e guarda a ordem de tudo. */
function fakeConn(answer: (path: string, body: Record<string, unknown>, n: number) => Reply | Promise<Reply>) {
  const log: string[] = [];
  let n = 0;
  return {
    log,
    calls: [] as Record<string, unknown>[],
    async api(path: string, body: unknown) {
      const b = body as Record<string, unknown>;
      log.push(`${path.split("/").pop()}:${String(b.text)}`);
      this.calls.push(b);
      const r = await answer(path, b, n++);
      if (r instanceof Error) throw r;
      return r as never;
    },
    wsUp: true,
    paste(_: number, d: string) {
      if (this.wsUp) log.push(`ws:${d}`);
      return this.wsUp;
    },
    send(_: number, d: string) {
      if (this.wsUp) log.push(`ws:${d}`);
      return this.wsUp;
    },
  };
}
const ok = () => ({ ok: true, pasted: true, at: T0 + 7000 });
const sleep = async () => undefined;
const settleAll = async () => {
  for (let i = 0; i < 60; i++) await Promise.resolve();
  await new Promise((r) => setTimeout(r, 0));
};
const box = (store = memStore()) => new Outbox({ store, now: () => T0, sleep });
const states = (o: Outbox, pane = 1) => o.list(pane).map((m) => `${m.body}:${m.state}`).join(" ");

// ---- casar -----------------------------------------------------------------------------------

test("msgKey: quebras, espaços, lembrete e marcas de imagem não contam", () => {
  assert.equal(msgKey("[voz]\r\n linha  um\nlinha dois "), msgKey("[voz]\nlinha um\n\nlinha dois"));
  assert.equal(msgKey("oi<system-reminder>x\ny</system-reminder>"), msgKey("oi"));
  assert.equal(msgKey("![image](C:/a b.png)\nveja"), msgKey("[Image #1] veja"));
  assert.equal(msgKey("![image](C:/a.png)"), msgKey("[imagem]", 1));
  assert.notEqual(msgKey("sim"), msgKey("não"));
});

test("settle: a mensagem que chegou resolve o envio; texto longo casa pela instrução digitada", () => {
  const long = msg("b", "texto enorme", { wire: "Leia o arquivo: C:/t.txt" });
  const r = settle([msg("a", "aviso de voz\noi"), long], chat([user("u1", 10, "aviso de voz\noi"), user("u2", 20, "Leia o arquivo: C:/t.txt")]), null, T0);
  assert.deepEqual(goneIds(r), ["a", "b"]);
});

test("settle: duas iguais seguidas precisam de duas mensagens", () => {
  const two = [msg("a", "sim"), msg("b", "sim", { pcAt: T0 + 100 })];
  assert.deepEqual(goneIds(settle(two, chat([user("u1", 10, "sim")]), null, T0)), ["a"]);
  assert.deepEqual(goneIds(settle(two, chat([user("u1", 10, "sim"), user("u2", 20, "sim")]), null, T0)), ["a", "b"]);
});

test("settle: igual de antes do envio não conta (pela ordem e pela hora do PC)", () => {
  const byOrder = msg("a", "sim", { session: "s", afterSeq: 10 });
  assert.deepEqual(goneIds(settle([byOrder], chat([user("u1", 10, "sim")]), null, T0)), []);
  assert.deepEqual(goneIds(settle([byOrder], chat([user("u1", 10, "sim"), user("u2", 11, "sim")]), null, T0)), ["a"]);
  assert.deepEqual(goneIds(settle([msg("a", "sim")], chat([user("u1", 10, "sim", T0 - 60_000)]), null, T0)), []);
});

test("settle: a que falhou só casa com prova; sem prova o balão fica", () => {
  const failed = msg("a", "sim", { state: "failed", doneAt: undefined, pcAt: undefined });
  const c = chat([user("u1", 10, "sim")]);
  assert.deepEqual(goneIds(settle([failed], c, null, T0)), []);
  assert.deepEqual(goneIds(settle([failed], c, 0, T0)), ["a"]); // relógio conhecido
  assert.deepEqual(goneIds(settle([{ ...failed, session: "s", afterSeq: 5 }], c, null, T0)), ["a"]);
  // uma igual que chegou não é tomada pela que falhou
  assert.deepEqual(goneIds(settle([{ ...failed, session: "s", afterSeq: 5 }, msg("b", "sim")], c, null, T0)), ["b"]);
  // texto contido em outra maior não apaga a que falhou
  assert.deepEqual(goneIds(settle([msg("a", "arrume o erro", { state: "failed", session: "s", afterSeq: 5 })], chat([user("u1", 10, "arrume o erro da tela")]), null, T0)), []);
});

test("settle: fila, uma entrada por envio, e várias juntas numa mensagem só", () => {
  const two = [msg("a", "faça isto agora"), msg("b", "faça isto agora")];
  const r = settle(two, chat([], [inQueue(5, "faça isto agora")]), null, T0);
  assert.deepEqual([...r.queued], ["a"]);
  assert.deepEqual(r.gone, []);
  const j = settle([msg("a", "primeira coisa"), msg("b", "segunda coisa")], chat([user("u1", 10, "primeira coisa\nsegunda coisa")]), null, T0);
  assert.deepEqual(goneIds(j), ["a", "b"]);
});

test("settle: comando, /clear e trecho que saiu da janela não viram aviso", () => {
  const slash = msg("a", "/model x");
  assert.deepEqual(goneIds(settle([slash], chat([]), null, T0 + SLASH_MS - 1)), []);
  assert.deepEqual(goneIds(settle([slash], chat([]), null, T0 + SLASH_MS)), ["a"]);
  assert.deepEqual(goneIds(settle([msg("a", "oi", { session: "outra", afterSeq: 1 })], chat([]), null, T0)), ["a"]);
  assert.deepEqual(goneIds(settle([msg("a", "oi")], chat([user("u9", 90, "novo", T0 + 60_000)], [], true), null, T0)), ["a"]);
  assert.deepEqual(goneIds(settle([msg("a", "oi")], chat([user("u9", 90, "novo", T0 + 60_000)], [], false), null, T0)), []);
});

test("isLate: só depois de 30 s lendo a conversa, contados da fila", () => {
  assert.equal(isLate(msg("a", "oi"), T0 + LATE_MS - 1), false);
  assert.equal(isLate(msg("a", "oi"), T0 + LATE_MS), true);
  assert.equal(isLate(msg("a", "oi", { queuedAt: T0 + 60_000 }), T0 + 61_000), false);
  assert.equal(isLate(msg("a", "oi", { state: "sending" }), T0 + LATE_MS * 9), false);
  assert.equal(isLate(msg("a", "/model"), T0 + LATE_MS), false);
});

test("outLabel: os textos de cada estado", () => {
  assert.equal(outLabel(msg("a", "x", { state: "sending" })).text, "Enviando…");
  assert.equal(outLabel(msg("a", "x"), { queued: true }).text, "Na fila: o agente lê quando puder");
  assert.equal(outLabel(msg("a", "x")).text, "Entregue ao PC");
  assert.equal(outLabel(msg("a", "x"), { late: true }).text, "Entregue ao PC, mas ainda não apareceu na conversa");
  assert.equal(outLabel(msg("a", "x", { weak: true })).text, "Enviada ao PC");
  assert.deepEqual(outLabel(msg("a", "x", { state: "failed", error: "motivo" })), { text: "Não enviada", err: true, detail: "motivo" });
  assert.match(outLabel(msg("a", "x", { state: "failed", cwd: "/a" }), { cwd: "/b" }).detail ?? "", /confira/);
});

test("lineMsg: falha primeiro, depois a que vai, depois a última entregue por alguns segundos", () => {
  const f = msg("f", "x", { state: "failed" });
  const s = msg("s", "x", { state: "sending" });
  const d = msg("d", "x");
  assert.equal(lineMsg([d, s, f], T0)?.id, "f");
  assert.equal(lineMsg([d, s], T0)?.id, "s");
  assert.equal(lineMsg([d], T0 + LINE_MS - 1)?.id, "d");
  assert.equal(lineMsg([d], T0 + LINE_MS), null);
});

// ---- entregar ----------------------------------------------------------------------------------

test("Outbox: aparece na hora como Enviando e vira Entregue com a confirmação", async () => {
  const o = box();
  const c = fakeConn(ok);
  o.send(c, draft("oi"));
  assert.equal(states(o), "oi:sending");
  await settleAll();
  assert.equal(states(o), "oi:delivered");
  assert.equal(o.list(1)[0].pcAt, T0 + 7000);
  assert.equal(o.clock, 7000);
  assert.deepEqual(c.log, ["message:oi"]);
});

test("Outbox: queda de rede repete com o MESMO id", async () => {
  const o = box();
  const c = fakeConn((_p, _b, n) => (n < 2 ? new TypeError("Failed to fetch") : { ...ok(), again: true }));
  o.send(c, draft("oi"));
  await settleAll();
  assert.equal(states(o), "oi:delivered");
  assert.equal(c.calls.length, 3);
  assert.equal(new Set(c.calls.map((x) => x.id)).size, 1);
});

test("Outbox: sem rede vira Não enviada; Tentar de novo usa o mesmo id", async () => {
  const o = box();
  let up = false;
  const c = fakeConn(() => (up ? ok() : new TypeError("x")));
  const id = o.send(c, draft("oi"));
  await settleAll();
  assert.equal(states(o), "oi:failed");
  assert.equal(o.list(1)[0].error, "Sem conexão com o PC.");
  up = true;
  o.retry(c, id);
  await settleAll();
  assert.equal(states(o), "oi:delivered");
  assert.equal(new Set(c.calls.map((x) => x.id)).size, 1);
});

test("Outbox: recusa do PC não repete", async () => {
  const o = box();
  const c = fakeConn(() => http(409, { error: "Este terminal está hibernado", pasted: false }));
  o.send(c, draft("oi"));
  await settleAll();
  assert.equal(c.calls.length, 1);
  assert.equal(o.list(1)[0].error, "Este terminal está hibernado");
});

test("Outbox: saem em ordem, uma por vez; se uma falha, as de trás esperam a pessoa", async () => {
  const o = box();
  let release: (r: Reply) => void = () => undefined;
  const c = fakeConn((_p, b) => (b.text === "um" ? new Promise<Reply>((r) => (release = r)) : ok()));
  o.send(c, draft("um"));
  o.send(c, draft("dois"));
  o.send(c, draft("outro terminal", { pane: 2 }));
  await settleAll();
  assert.deepEqual(c.log, ["message:um", "message:outro terminal"]);
  release(ok());
  await settleAll();
  assert.deepEqual(c.log.slice(2), ["message:dois"]);

  const p = box();
  const bad = fakeConn(() => http(403, { error: "somente leitura" }));
  p.send(bad, draft("um"));
  p.send(bad, draft("dois"));
  await settleAll();
  assert.equal(states(p), "um:failed dois:failed");
  assert.deepEqual(bad.log, ["message:um"]);
});

test("Outbox: Enter que falhou é dito, a repetição avisa o PC e nada novo cola por cima", async () => {
  const o = box();
  let good = false;
  const c = fakeConn(() => (good ? ok() : http(502, { error: "x", pasted: true })));
  const id = o.send(c, draft("oi"));
  await settleAll();
  assert.equal(o.list(1)[0].pasted, true);
  assert.match(o.list(1)[0].error ?? "", /Enter não foi/);
  assert.equal(c.calls[1].pasted, true);
  const before = c.calls.length;
  o.send(c, draft("nova"));
  await settleAll();
  assert.equal(c.calls.length, before);
  assert.equal(o.list(1)[1].error, BLOCKED);
  await assert.rejects(o.quick(c, 1, "command", "/x"));
  good = true;
  o.retry(c, id);
  await settleAll();
  assert.equal(states(o), "oi:delivered nova:failed");
});

test("Outbox: PC antigo (404) vai pelo WebSocket, sem dizer Entregue", async () => {
  const o = box();
  const c = fakeConn(() => http(404));
  o.send(c, draft("oi"));
  await settleAll();
  assert.deepEqual(c.log, ["message:oi", "ws:oi", "ws:\r"]);
  assert.equal(outLabel(o.list(1)[0]).text, "Enviada ao PC");
  c.wsUp = false;
  o.send(c, draft("dois"));
  await settleAll();
  assert.equal(o.list(1)[1].state, "failed");
});

test("Outbox: texto longo vira arquivo antes; imagens vão na frente; recusa cola o texto", async () => {
  const o = box();
  const c = fakeConn((p) => (p.endsWith("/text") ? { text: "Leia o arquivo: X" } : ok()));
  o.send(c, draft("enorme", { long: true, images: ["![image](a.png)"] }));
  await settleAll();
  assert.deepEqual(c.log, ["text:enorme", "message:![image](a.png)\nLeia o arquivo: X"]);
  assert.equal(wireText(o.list(1)[0]), "![image](a.png)\nLeia o arquivo: X");
  assert.equal(o.list(1)[0].body, "enorme");
  const p = box();
  const d = fakeConn((path) => (path.endsWith("/text") ? http(500) : ok()));
  p.send(d, draft("enorme", { long: true }));
  await settleAll();
  assert.deepEqual(d.log, ["text:enorme", "message:enorme"]);
});

test("Outbox: apareceu na conversa antes da confirmação: some e não derruba a seguinte", async () => {
  const o = box();
  let fail: (r: Reply) => void = () => undefined;
  const c = fakeConn((_p, b) => (b.text === "um" ? new Promise<Reply>((r) => (fail = r)) : ok()));
  const id = o.send(c, draft("um", { session: "s", afterSeq: 1 }));
  o.send(c, draft("dois"));
  await settleAll();
  o.settled(1, "s", { gone: [{ id, seq: 5 }], queued: new Set() });
  fail(http(403));
  await settleAll();
  assert.equal(states(o), "dois:delivered");
});

test("Outbox: settled marca as iguais para não casarem com a mesma mensagem", async () => {
  const o = box();
  const c = fakeConn(ok);
  o.send(c, draft("sim"));
  o.send(c, draft("sim"));
  await settleAll();
  const seen = chat([user("u1", 10, "sim", T0 + 8000)]);
  o.settled(1, "s", settle(o.list(1), seen, o.clock, T0));
  assert.equal(o.list(1).length, 1);
  assert.deepEqual(settle(o.list(1), seen, o.clock, T0).gone, []);
});

test("Outbox: quick manda comando e Enter; falha vira erro", async () => {
  const o = box();
  const c = fakeConn(ok);
  await o.quick(c, 1, "command", "/model");
  assert.equal(c.calls[0].kind, "command");
  await assert.rejects(o.quick(fakeConn(() => new TypeError("x")), 1, "enter"), /Sem conexão/);
  assert.equal(o.list(1).length, 0);
});

// ---- guardar -------------------------------------------------------------------------------------

test("guardar: recarregar transforma Enviando em Não enviada, com o mesmo id e sem enviar sozinho", async () => {
  const store = memStore();
  const o = box(store);
  const id = o.send(fakeConn(() => new Promise<Reply>(() => undefined)), draft("oi"));
  await settleAll();
  const again = box(store);
  assert.equal(states(again), "oi:failed");
  assert.equal(again.list(1)[0].id, id);
  const c = fakeConn(ok);
  await settleAll();
  assert.equal(c.calls.length, 0);
  again.retry(c, id);
  await settleAll();
  assert.equal(c.calls[0].id, id);
});

test("guardar: entregue velha sai, lixo é ignorado, armazenamento quebrado não derruba", async () => {
  assert.equal(parseOutbox(JSON.stringify([msg("a", "x", { doneAt: T0 - 2 * 3600_000 }), msg("b", "x"), { id: 1 }, null]), T0).length, 1);
  assert.deepEqual(parseOutbox("{quebrado", T0), []);
  const broken = { getItem: () => { throw new Error("x"); }, setItem: () => { throw new Error("x"); } };
  const o = new Outbox({ store: broken, now: () => T0, sleep });
  o.send(fakeConn(ok), draft("oi"));
  await settleAll();
  assert.equal(states(o), "oi:delivered");
});

test("guardar: limite por terminal e validade", async () => {
  const store = memStore();
  const o = box(store);
  const c = fakeConn(ok);
  for (let i = 0; i < MAX_PER_PANE + 5; i++) {
    o.send(c, draft(`m${i}`));
    await settleAll();
  }
  assert.equal(o.list(1).length, MAX_PER_PANE);
  assert.equal(o.list(1)[0].body, "m5");
  assert.equal(JSON.parse(store.m.get(OUTBOX_KEY) ?? "").length, MAX_PER_PANE);
  assert.equal(parseOutbox(JSON.stringify([msg("a", "x", { state: "failed", at: T0 - 8 * 24 * 3600_000 }), msg("b", "x", { state: "failed" })]), T0).length, 1);
});

test("take: devolve para o campo; a que está indo não sai", async () => {
  const o = box();
  const c = fakeConn(() => new Promise<Reply>(() => undefined));
  const id = o.send(c, draft("oi"));
  assert.equal(o.take(id), undefined);
  const p = box();
  const f = p.send(fakeConn(() => http(403)), draft("oi", { edit: "oi" }));
  await settleAll();
  assert.equal(p.take(f)?.edit, "oi");
  assert.equal(p.list(1).length, 0);
});

test("msgKey: o \"Imagem: \" que o Studio põe antes da imagem não atrapalha o casamento", () => {
  const img = "![image](C:/a b.png)";
  assert.equal(msgKey(`Imagem: ${img}\nveja`), msgKey(`${img}\nveja`));
  assert.equal(msgKey("Imagem: [Image #1] veja", 1), msgKey(`${img} veja`));
  assert.equal(msgKey(`Imagem: ${img}`), msgKey(img));
  assert.notEqual(msgKey("Imagem: boa"), msgKey("boa"));
});
