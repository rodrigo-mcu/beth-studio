import { test } from "node:test";
import assert from "node:assert/strict";
import { createLayoutSaver, isNetworkError, LAYOUT_RETRY_DELAYS } from "../src/lib/layoutSave.ts";

/** Relógio falso: os timers só rodam quando o teste manda. */
function fakeTimers() {
  const timers: { f: () => void; ms: number; id: number }[] = [];
  let next = 1;
  return {
    timers,
    setTimer: (f: () => void, ms: number) => {
      const id = next++;
      timers.push({ f, ms, id });
      return id;
    },
    clearTimer: (id: unknown) => {
      const i = timers.findIndex((t) => t.id === id);
      if (i >= 0) timers.splice(i, 1);
    },
    fire() {
      const t = timers.shift();
      assert.ok(t, "não havia nova tentativa marcada");
      t.f();
      return t.ms;
    },
  };
}

const flush = () => new Promise((r) => setTimeout(r, 0));
const netErr = () => new TypeError("Failed to fetch");
const httpErr = (msg: string, status: number) => Object.assign(new Error(msg), { status });

/** send falso: cada chamada fica esperando o teste resolver ou rejeitar. */
function fakeSend() {
  const calls: { layout: string; ok: (v: string) => void; fail: (e: unknown) => void }[] = [];
  const send = (layout: string) =>
    new Promise<string>((ok, fail) => {
      calls.push({ layout, ok, fail });
    });
  return { calls, send };
}

test("erro de rede: tenta de novo em 1 s, 3 s e 10 s e só então avisa", async () => {
  const t = fakeTimers();
  const s = fakeSend();
  const errors: string[] = [];
  const saver = createLayoutSaver<string, string>({ send: s.send, onSaved: () => undefined, onError: (m) => errors.push(m), ...t });
  saver.save("A");
  const waits: number[] = [];
  for (let i = 0; i < LAYOUT_RETRY_DELAYS.length; i++) {
    s.calls[i].fail(netErr());
    await flush();
    assert.equal(errors.length, 0, "não avisa enquanto ainda há tentativa");
    waits.push(t.fire());
  }
  assert.deepEqual(waits, [1000, 3000, 10000]);
  s.calls[3].fail(netErr());
  await flush();
  assert.equal(s.calls.length, 4);
  assert.deepEqual(errors, ["Não foi possível salvar a organização: Failed to fetch"]);
  assert.equal(saver.busy(), false);
});

test("a nova tentativa grava a organização mais recente, não a antiga", async () => {
  const t = fakeTimers();
  const s = fakeSend();
  const saved: string[] = [];
  const saver = createLayoutSaver<string, string>({ send: s.send, onSaved: (r, last) => last && saved.push(r), onError: () => assert.fail("não devia avisar"), ...t });
  saver.save("A");
  s.calls[0].fail(netErr());
  await flush();
  saver.save("B"); // mudou durante a espera: não manda já, a nova tentativa leva esta
  saver.save("C");
  assert.equal(s.calls.length, 1);
  t.fire();
  assert.equal(s.calls[1].layout, "C");
  s.calls[1].ok("ok-C");
  await flush();
  assert.deepEqual(saved, ["ok-C"]);
  assert.equal(saver.busy(), false);
});

test("erro HTTP do servidor avisa na hora, sem nova tentativa", async () => {
  const t = fakeTimers();
  const s = fakeSend();
  const errors: string[] = [];
  const saver = createLayoutSaver<string, string>({ send: s.send, onSaved: () => undefined, onError: (m) => errors.push(m), ...t });
  saver.save("A");
  s.calls[0].fail(httpErr("layout sem abas", 400));
  await flush();
  assert.deepEqual(errors, ["Não foi possível salvar a organização: layout sem abas"]);
  assert.equal(t.timers.length, 0);
});

test("uma gravação mais nova que deu certo cancela a nova tentativa da antiga", async () => {
  const t = fakeTimers();
  const s = fakeSend();
  let settled = 0;
  const saver = createLayoutSaver<string, string>({
    send: s.send,
    onSaved: () => undefined,
    onError: () => assert.fail("não devia avisar"),
    onSettled: () => settled++,
    ...t,
  });
  saver.save("A");
  saver.save("B");
  s.calls[1].ok("ok-B");
  await flush();
  s.calls[0].fail(netErr()); // a antiga falhou depois: já não importa
  await flush();
  assert.equal(t.timers.length, 0);
  assert.equal(settled, 1);
  assert.equal(saver.busy(), false);
});

test("isNetworkError separa falha de rede de resposta do servidor", () => {
  assert.equal(isNetworkError(new TypeError("Failed to fetch")), true);
  assert.equal(isNetworkError(new Error("NetworkError when attempting to fetch resource.")), true);
  assert.equal(isNetworkError(httpErr("Failed to fetch", 502)), false);
  assert.equal(isNetworkError(new Error("layout sem abas")), false);
  assert.equal(isNetworkError(null), false);
});
