import { test } from "node:test";
import assert from "node:assert/strict";
import {
  PREFS_ITEM_MAX,
  PREFS_MARK,
  fillMissing,
  pickPrefs,
  prefsProfile,
  restorePrefs,
  type PrefsStorage,
} from "../src/lib/uiPrefsSync.ts";

function mem(init: Record<string, string> = {}): PrefsStorage & { m: Map<string, string> } {
  const m = new Map(Object.entries(init));
  return {
    m,
    get length() {
      return m.size;
    },
    key: (i) => [...m.keys()][i] ?? null,
    getItem: (k) => (m.has(k) ? m.get(k)! : null),
    setItem: (k, v) => void m.set(k, v),
  };
}

function fakeFetch(res: { ok: boolean; body?: unknown } | Error) {
  const calls: string[] = [];
  const f = (async (url: string) => {
    calls.push(String(url));
    if (res instanceof Error) throw res;
    return { ok: res.ok, json: async () => res.body } as Response;
  }) as unknown as typeof fetch;
  return { f, calls };
}

test("perfil por janela", () => {
  assert.equal(prefsProfile(null), "main");
  assert.equal(prefsProfile("db"), "db");
  assert.equal(prefsProfile("term"), "term");
  assert.equal(prefsProfile("../x"), "main");
});

test("cópia deixa de fora rascunhos e textos", () => {
  const st = mem({
    "bethstudio.limitMeter": "1",
    "bethstudio.chatDrafts": '{"s:1":{"t":"segredo","at":1}}',
    "bethstudio.scratch.last": "texto",
    "bt.speak.history": "[]",
    "bethstudio-web.inbox": "[]",
    [PREFS_MARK]: "1",
    "bethstudio.big": "x".repeat(PREFS_ITEM_MAX + 1),
  });
  assert.deepEqual(pickPrefs(st), { "bethstudio.limitMeter": "1" });
});

test("recupera só o que falta", () => {
  const st = mem({ "bethstudio.chatWidth": "wide" });
  const n = fillMissing(st, {
    "bethstudio.chatWidth": "narrow",
    "bethstudio.limitMeter": "1",
    "bethstudio.chatDrafts": "{}",
    "bad": 3 as unknown as string,
  });
  assert.equal(n, 1);
  assert.equal(st.getItem("bethstudio.chatWidth"), "wide");
  assert.equal(st.getItem("bethstudio.limitMeter"), "1");
  assert.equal(st.getItem("bethstudio.chatDrafts"), null);
});

test("origem nova: busca a cópia uma vez e marca", async () => {
  const st = mem();
  const { f, calls } = fakeFetch({ ok: true, body: { items: { "bethstudio.limitMeter": "1" } } });
  const env = { storage: st, fetch: f, url: "http://127.0.0.1:1/api/ui-prefs?p=main", token: "t" };
  assert.equal(await restorePrefs(env), true);
  assert.equal(st.getItem("bethstudio.limitMeter"), "1");
  assert.notEqual(st.getItem(PREFS_MARK), null);
  assert.equal(await restorePrefs(env), true);
  assert.equal(calls.length, 1);
});

test("falha ao buscar: não marca e não deixa gravar", async () => {
  for (const res of [new Error("rede"), { ok: false }]) {
    const st = mem();
    const { f } = fakeFetch(res);
    const ok = await restorePrefs({ storage: st, fetch: f, url: "u", token: "" });
    assert.equal(ok, false);
    assert.equal(st.getItem(PREFS_MARK), null);
  }
});
