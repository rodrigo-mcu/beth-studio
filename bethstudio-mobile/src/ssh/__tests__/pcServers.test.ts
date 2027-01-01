import AsyncStorage from "@react-native-async-storage/async-storage";
import { HOST, memKv } from "@/chat/__tests__/fakes";
import { ChatApi, SharedSession } from "@/chat/api";
import type { SessionCheck } from "@/phone/session";
import type { HttpResult } from "@/voice/api";
import { PcServers, wipeSsh } from "../pcServers";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

const KEY = `bethapp.ssh-pc:${HOST}`;
const web = { nome: "web", endereco: "web.exemplo.com", porta: 22, usuario: "deploy" };
const ok = (servidores: unknown[] = [web]): HttpResult => ({ status: 200, body: JSON.stringify({ versao: 1, servidores }), headers: {} });
const fail = (status: number, body: unknown = {}): HttpResult => ({ status, body: JSON.stringify(body), headers: {} });

function rig(kv = memKv()) {
  const s = { answer: ok() as HttpResult | Error | Promise<HttpResult>, session: { state: "in" } as SessionCheck, urls: [] as string[] };
  const http = {
    request: async (r: { url: string; method: string }) => {
      s.urls.push(`${r.method} ${r.url}`);
      if (s.answer instanceof Error) throw s.answer;
      return s.answer;
    },
    uploadFile: async () => fail(500),
  };
  const open = (store: typeof kv | typeof AsyncStorage = kv) =>
    new PcServers(HOST, new ChatApi({ host: HOST, http, session: new SharedSession({ headers: (h) => ({ ...h }), check: async () => s.session }) }), store, () => 5000);
  return { s, kv, open };
}

it("busca, guarda e reabre sem rede com a última lista", async () => {
  const r = rig();
  const a = r.open();
  await Promise.all([a.refresh(), a.refresh()]);
  expect(r.s.urls).toEqual([`GET https://${HOST}/api/phone/ssh/servidores`]);
  expect(a.getSnapshot()).toEqual({ servers: [web], at: 5000, status: "ok" });
  r.s.answer = new TypeError("sem rede");
  const b = r.open();
  await b.refresh();
  expect(b.getSnapshot()).toEqual({ servers: [web], at: 5000, status: "offline" });
});

it("o que saiu do PC sai da cópia, e campo estranho não é gravado", async () => {
  const r = rig();
  const a = r.open();
  await a.refresh();
  r.s.answer = ok([{ ...web, endereco: "b.exemplo.com", senha: "segredo" }]);
  await a.refresh();
  expect(r.kv.m.get(KEY)).toContain("b.exemplo.com");
  expect(r.kv.m.get(KEY)).not.toMatch(/web\.exemplo|segredo/);
});

it("desligada no PC ou celular revogado: a cópia é apagada", async () => {
  for (const [refuse, status] of [
    [(r: ReturnType<typeof rig>) => void (r.s.answer = fail(403, { codigo: "desligado", error: "x" })), "off"],
    [(r: ReturnType<typeof rig>) => void ((r.s.answer = fail(401)), (r.s.session = { state: "auth", message: "x" })), "auth"],
  ] as const) {
    const r = rig();
    await r.open().refresh();
    expect(r.kv.m.has(KEY)).toBe(true);
    refuse(r);
    const b = r.open();
    await b.refresh();
    expect(b.getSnapshot()).toEqual({ servers: [], at: 0, status });
    expect(r.kv.m.has(KEY)).toBe(false);
  }
});

it("PC antigo, formato novo, erro do PC ou página do proxy: avisa e mantém a última lista", async () => {
  for (const [answer, status] of [
    [fail(404), "old"],
    [{ ...ok(), body: JSON.stringify({ versao: 2, servidores: [] }) }, "newer"],
    [fail(500, { codigo: "leitura" }), "offline"],
    [fail(403), "offline"],
    [{ ...ok(), body: "<html>" }, "offline"],
  ] as const) {
    const r = rig();
    const a = r.open();
    await a.refresh();
    r.s.answer = answer;
    await a.refresh();
    expect(a.getSnapshot()).toEqual({ servers: [web], at: 5000, status });
    expect(r.kv.m.has(KEY)).toBe(true);
  }
});

it("cópia estragada não impede a busca", async () => {
  const r = rig(memKv({ [KEY]: "{" }));
  const a = r.open();
  await a.refresh();
  expect(a.getSnapshot().status).toBe("ok");
});

it("trocar de servidor apaga a lista, e uma busca atrasada não a traz de volta", async () => {
  const r = rig();
  await r.open(AsyncStorage).refresh();
  expect(await AsyncStorage.getItem(KEY)).toContain("web.exemplo.com");
  let arrive!: (v: HttpResult) => void;
  r.s.answer = new Promise((res) => (arrive = res));
  const late = r.open(AsyncStorage);
  const done = late.refresh();
  await wipeSsh();
  arrive(ok());
  await done;
  expect((await AsyncStorage.getAllKeys()).filter((k) => k.startsWith("bethapp.ssh"))).toEqual([]);
});
