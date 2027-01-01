import { EMPTY_CHAT, type ChatModel } from "@/shared/chat";
import type { OutMsg } from "@/shared/outbox";
import { finishRecording, newTake, parseQueue, type Take } from "@/voice/queue";
import { applyCorrection, correct, placeTake, takeInProgress, takesFor } from "../dictation";
import { DraftStore, EMPTY_DRAFT } from "../drafts";
import { AT_END, onScroll } from "../follow";
import { KvWriter } from "../kv";
import { chatItems, pendingOut, SWITCHED } from "../rows";
import { INTERRUPTED, openStore } from "../store";
import { agent, flush, iso, memKv, T0, user } from "./fakes";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));
jest.mock("expo-crypto", () => ({ randomUUID: () => "x" }));

describe("acompanhar o fim (lista invertida: 0 é o fim)", () => {
  it("no fim acompanha; subiu um pouco, solta; só volta a acompanhar perto do fim", () => {
    let f = onScroll(AT_END, 30);
    expect(f).toMatchObject({ stick: false, away: false });
    f = onScroll(f, 400);
    expect(f).toMatchObject({ stick: false, away: true });
    f = onScroll(f, 700); // conversa cresceu embaixo: a posição de leitura é mantida
    expect(f.stick).toBe(false);
    f = onScroll(f, 300);
    expect(f.stick).toBe(false);
    f = onScroll(f, 20);
    expect(f).toMatchObject({ stick: true, away: false });
  });

  it("o elástico do iPhone no fim não solta", () => {
    const f = onScroll(onScroll(AT_END, -40), 0);
    expect(f.stick).toBe(true);
  });
});

describe("gravação em ordem", () => {
  it("o último valor de cada chave, na ordem dos pedidos", async () => {
    const kv = memKv();
    const w = new KvWriter(kv);
    w.set("rascunho", "a");
    w.set("rascunho", "ab");
    w.set("fila", "msg");
    w.set("rascunho", "");
    expect(await w.flush()).toBe(true);
    expect(kv.m.get("rascunho")).toBe("");
    expect(kv.log.indexOf("fila")).toBeLessThan(kv.log.lastIndexOf("rascunho"));
  });

  it("o aparelho recusou: avisa, e a próxima gravação leva tudo", async () => {
    const kv = memKv();
    const w = new KvWriter(kv);
    kv.fail = true;
    w.set("a", "1");
    expect(await w.flush()).toBe(false);
    kv.fail = false;
    w.set("b", "2");
    expect(await w.flush()).toBe(true);
    expect([...kv.m]).toEqual([["a", "1"], ["b", "2"]]);
  });
});

const ready = (id: string, text: string, pane?: number): Take => ({ ...newTake(id, T0), status: "ready", text, parts: [{ uri: `file:///${id}.m4a`, seconds: 3, text }], ...(pane === undefined ? {} : { pane }) });
const store = (kv = memKv()) => {
  const writer = new KvWriter(kv);
  return { kv, drafts: new DraftStore("d", writer, kv.m.get("d") ?? null) };
};

describe("ditado no campo nativo", () => {
  it("grava o rascunho e só depois apaga o áudio; o mesmo áudio não entra duas vezes", async () => {
    const t = store();
    t.drafts.set(7, { text: "antes ", voice: false, raw: null });
    const acks: string[] = [];
    const ack = (id: string) => {
      expect(t.kv.m.get("d")).toContain("antes ouvido"); // já no disco
      acks.push(id);
    };
    expect(await placeTake(ready("t1", "ouvido", 7), 7, t.drafts, ack)).toBe(true);
    expect(t.drafts.get(7)).toEqual({ text: "antes ouvido", voice: true, raw: null });
    // o app morreu antes de apagar o áudio: reabre com o rascunho do disco
    const again = store(t.kv);
    expect(again.drafts.get(7).text).toBe("antes ouvido");
    expect(await placeTake(ready("t1", "ouvido", 7), 7, again.drafts, ack)).toBe(true);
    expect(again.drafts.get(7).text).toBe("antes ouvido");
    expect(acks).toEqual(["t1", "t1"]);
  });

  it("não deu para gravar: o áudio continua na fila", async () => {
    const t = store();
    t.kv.fail = true;
    const ack = jest.fn();
    expect(await placeTake(ready("t1", "ouvido"), 7, t.drafts, ack)).toBe(false);
    expect(ack).not.toHaveBeenCalled();
  });

  it("o texto vai para o terminal em que a pessoa parou a gravação; sem dono, para o aberto", () => {
    const takes = [ready("a", "x", 7), ready("b", "y", 8), ready("c", "z")];
    expect(takesFor(takes, 7).map((t) => t.id)).toEqual(["a", "c"]);
    const sending = finishRecording({ ...newTake("s", T0), parts: [{ uri: "u", seconds: 1, text: null }], pane: 7 }, 1, T0);
    expect(takeInProgress([...takes, sending], 7)?.id).toBe("s");
    expect(takeInProgress([...takes, sending], 8)).toBeUndefined();
    expect(parseQueue(JSON.stringify([sending]))[0]?.pane).toBe(7);
  });

  it("correção: troca só o que foi ouvido e guarda o original; campo mudado fica como está", async () => {
    const api = { text: async () => '{"delta":"Ro"}\n{"done":true,"text":"Rode os testes."}' };
    expect(await correct(api, 7, "rode us testes", { signal: new AbortController().signal })).toBe("Rode os testes.");
    await expect(correct({ text: async () => '{"error":"sem chave"}' }, 7, "x", { signal: new AbortController().signal })).rejects.toThrow("sem chave");

    const { drafts } = store();
    drafts.set(7, { text: "antes rode us testes depois", voice: true, raw: null });
    expect(applyCorrection(drafts, 7, "antes rode us testes", "rode us testes", "Rode os testes.")).toBe(true);
    expect(drafts.get(7)).toEqual({ text: "antes Rode os testes. depois", voice: true, raw: "antes rode us testes depois" });
    drafts.set(7, EMPTY_DRAFT); // já enviado
    expect(applyCorrection(drafts, 7, "antes rode us testes", "rode us testes", "Rode os testes.")).toBe(false);
    expect(drafts.get(7).text).toBe("");
  });
});

describe("guardado por servidor", () => {
  it("o que ia quando o app fechou vira Não enviada, e um servidor não vê o do outro", async () => {
    const msg: OutMsg = { id: "id-00000001", pane: 7, images: [], body: "oi", edit: "oi", voice: false, long: false, chat: true, at: Date.now(), state: "sending" };
    const kv = memKv({ "bethapp.outbox:a.com": JSON.stringify([msg]), "bethapp.drafts:a.com": "lixo" });
    const a = await openStore("a.com", kv, () => "id-00000002");
    expect(a.outbox.list(7)[0]).toMatchObject({ state: "failed", error: INTERRUPTED });
    expect(a.drafts.get(7)).toBe(EMPTY_DRAFT);
    const b = await openStore("b.com", kv, () => "id-00000003");
    expect(b.outbox.list(7)).toEqual([]);
    a.drafts.set(7, { text: "x", voice: false, raw: null });
    await flush();
    expect(kv.m.get("bethapp.drafts:a.com")).toContain('"x"');
    expect(kv.m.has("bethapp.drafts:b.com")).toBe(false);
  });
});

describe("linhas da conversa", () => {
  const model = (items: ChatModel["items"], p: Partial<ChatModel> = {}): ChatModel => ({ ...EMPTY_CHAT, state: "ok", session: "s1", items, ...p });
  const list = (m: ChatModel, pending: OutMsg[] = [], typing = false) => chatItems({ model: m, agent: "Claude", pending, queued: new Set(), polledAt: T0, typing, now: new Date(T0) });

  it("balões, ações resumidas numa linha, hora e digitando; chaves únicas e estáveis", () => {
    const tools = { ...agent(3, ""), blocks: [{ kind: "tool" as const, tool: "Read", brief: "a.ts", has_result: true }, { kind: "tool" as const, tool: "Bash", brief: "ls", pending: true }, { kind: "text" as const, text: "pronto" }] };
    const a = list(model([user(1, "oi"), agent(2, "olá"), tools]), [], true);
    expect(a.map((i) => i.type)).toEqual(["day", "user", "meta", "text", "actions", "text", "meta", "typing"]);
    expect(new Set(a.map((i) => i.key)).size).toBe(a.length);
    const b = list(model([user(1, "oi"), agent(2, "olá"), tools, agent(4, "mais")]));
    expect(b.slice(0, 6).map((i) => i.key)).toEqual(a.slice(0, 6).map((i) => i.key));
  });

  it("aviso do sistema não vira balão; sessão trocada avisa; uma falha passageira não tira a conversa da tela", () => {
    expect(list(model([user(1, "<system-reminder>x</system-reminder>")])).map((i) => i.type)).toEqual(["day", "note"]);
    expect(list(model([user(1, "oi")], { switched: true }))[0]).toMatchObject({ text: SWITCHED });
    expect(list({ ...model([user(1, "oi")]), state: "erro" })).toHaveLength(3);
  });

  it("o envio sai quando a mensagem aparece na conversa, sem repetir", () => {
    const m: OutMsg = { id: "id-1", pane: 7, images: [], body: "rode", edit: "rode", voice: false, long: false, chat: true, at: T0, state: "delivered", doneAt: T0, pcAt: T0, session: "s1", afterSeq: 2 };
    const before = pendingOut([m], model([user(1, "rode"), agent(2, "ok")]), 0, T0);
    expect(before.pending).toEqual([m]); // a igual, de antes do envio, não conta
    const after = pendingOut([m], model([user(1, "rode"), agent(2, "ok"), { ...user(3, "rode"), ts: iso(T0 + 1000) }]), 0, T0);
    expect(after.pending).toEqual([]);
    expect(after.seen.gone).toEqual([{ id: "id-1", seq: 3 }]);
  });
});
