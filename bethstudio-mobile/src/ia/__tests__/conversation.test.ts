import { flush, HOST } from "@/chat/__tests__/fakes";
import { CONV, fakePc } from "./fakePc";

// eslint-disable-next-line @typescript-eslint/no-require-imports
jest.mock("@react-native-async-storage/async-storage", () => require("@react-native-async-storage/async-storage/jest/async-storage-mock"));

const draft = (text: string) => ({ text, voice: false, raw: null });
type Pc = Awaited<ReturnType<typeof fakePc>>;

async function begin(text = "olá") {
  const pc = await fakePc();
  const c = await pc.phone();
  c.start();
  await flush();
  pc.local.drafts.set(CONV, draft(text));
  return { pc, c, last: () => c.getSnapshot().conv?.mensagens.at(-1) };
}
const send = async (pc: Pc, c: Awaited<ReturnType<Pc["phone"]>>) => {
  const p = c.send("anthropic", "m1");
  await flush();
  return p;
};

it("conversa nova: envia, recebe aos poucos e termina", async () => {
  const { pc, c, last } = await begin();
  expect(c.getSnapshot()).toMatchObject({ loaded: true, conv: null });
  await send(pc, c);
  expect(pc.local.drafts.get(CONV).text).toBe("");
  expect(c.getSnapshot().reply).toBe(`${CONV}.1`);
  pc.server.say("um ");
  await flush();
  expect(last()?.texto).toBe("um ");
  pc.server.say("dois");
  await flush();
  pc.server.finish();
  await flush();
  expect(last()).toMatchObject({ texto: "um dois", estado: "pronta" });
  expect(c.getSnapshot()).toMatchObject({ reply: null, pending: null, sending: false });
  expect(pc.settled).toHaveBeenCalledTimes(1);
  // a cópia deste celular ficou inteira
  await flush();
  expect((await (await pc.reopen()).copy(CONV))?.mensagens.at(-1)?.texto).toBe("um dois");
});

it("rede cai no meio da resposta: volta do último evento, sem repetir texto nem envio", async () => {
  const { pc, c, last } = await begin();
  await send(pc, c);
  pc.server.say("antes ");
  await flush();
  pc.server.drop();
  await flush();
  expect(c.getSnapshot().offline).toBe(true);
  pc.server.say("durante ");
  await pc.clock.advance(30_000);
  pc.state.off = false;
  await pc.clock.advance(10_000);
  pc.server.say("depois");
  pc.server.finish();
  await flush();
  expect(last()).toMatchObject({ texto: "antes durante depois", estado: "pronta" });
  expect(pc.state.posts).toHaveLength(1);
});

it("PC reiniciado durante a resposta: troca pelo texto que ele guardou e não envia de novo", async () => {
  const { pc, c, last } = await begin();
  await send(pc, c);
  pc.server.say("a");
  pc.server.say("b");
  await flush();
  pc.server.restart();
  await flush();
  expect(last()).toMatchObject({ texto: "ab", estado: "interrompida", pode_ter_cobrado: true });
  expect(c.getSnapshot().reply).toBeNull();
  await pc.clock.advance(60_000);
  expect(pc.state.posts).toHaveLength(1);
});

it("a confirmação do envio se perde: repete o mesmo id, e o PC aceita um só", async () => {
  const { pc, c } = await begin();
  let lost = 2;
  pc.state.hook = (path, body) => {
    if (!path.endsWith("/mensagens") || lost-- <= 0) return undefined;
    if (!pc.state.conv) {
      pc.state.accepted.push(body as never);
      pc.server.accept(body as never);
    }
    return new TypeError("Network request failed");
  };
  const p = c.send("anthropic", "m1");
  await pc.clock.advance(3500);
  await p;
  expect(pc.state.accepted).toHaveLength(1);
  expect(new Set(pc.state.posts.map((x) => x.id)).size).toBe(1);
  expect(c.getSnapshot()).toMatchObject({ pending: null, reply: `${CONV}.1` });
  expect(c.getSnapshot().conv?.mensagens).toHaveLength(2);
});

it("PC desligado: o envio para, não sai sozinho depois, e a pessoa decide", async () => {
  const { pc, c } = await begin("guarde isto");
  pc.state.off = true;
  const p = c.send("anthropic", "m1");
  await pc.clock.advance(10_000);
  await p;
  expect(c.getSnapshot()).toMatchObject({ offline: true, sending: false, pending: { texto: "guarde isto" } });
  pc.state.off = false;
  await pc.clock.advance(120_000);
  expect(pc.state.posts).toHaveLength(0);
  const id = c.getSnapshot().pending!.id;
  await c.resend();
  await flush();
  expect(pc.state.accepted.map((x) => x.id)).toEqual([id]);
});

it("o app morre antes da confirmação: ao abrir, acha o envio no PC; se não chegou, oferece de novo", async () => {
  const { pc, c } = await begin();
  const hang = new Promise<never>(() => undefined);
  pc.state.hook = (path, body) => {
    if (path.endsWith("/mensagens")) {
      pc.state.accepted.push(body as never);
      pc.server.accept(body as never);
      return hang as never;
    }
    return undefined;
  };
  void c.send("anthropic", "m1");
  await flush();
  pc.state.hook = undefined;
  const again = await pc.phone(await pc.reopen());
  expect(again.getSnapshot().pending?.texto).toBe("olá");
  again.start();
  await flush();
  expect(again.getSnapshot()).toMatchObject({ pending: null, reply: `${CONV}.1` });

  const other = await begin("não chegou");
  other.pc.state.off = true;
  const p = other.c.send("anthropic", "m1");
  await other.pc.clock.advance(10_000);
  await p;
  other.pc.state.off = false;
  const back = await other.pc.phone(await other.pc.reopen());
  back.start();
  await flush();
  expect(back.getSnapshot()).toMatchObject({ pending: { texto: "não chegou" }, reply: null });
  expect(other.pc.state.posts).toHaveLength(0);
});

it("recusa do PC (limite, consentimento): o texto volta para o campo e nada fica pendente", async () => {
  const { pc, c } = await begin("caro");
  pc.state.hook = (path) => (path.endsWith("/mensagens") ? { status: 402, headers: {}, body: JSON.stringify({ error: "Passa do limite.", codigo: "limite" }) } : undefined);
  await send(pc, c);
  expect(c.getSnapshot()).toMatchObject({ pending: null, sending: false, reply: null, refused: { code: "limite", message: "Passa do limite." } });
  expect(pc.local.drafts.get(CONV).text).toBe("caro");
});

it("aparelho sem espaço: nada é enviado", async () => {
  const { pc, c } = await begin("x");
  pc.kv.fail = true;
  await send(pc, c);
  expect(pc.state.posts).toHaveLength(0);
  expect(c.getSnapshot().refused?.code).toBe("disco");
});

it("duas telas: a segunda vê a resposta da primeira; escrita velha é recusada e a conversa recarrega", async () => {
  const { pc, c } = await begin();
  await send(pc, c);
  const b = await pc.phone(await pc.reopen());
  b.start();
  await flush();
  pc.server.say("mesma");
  pc.server.finish();
  await flush();
  for (const x of [c, b]) expect(x.getSnapshot().conv?.mensagens.at(-1)).toMatchObject({ texto: "mesma", estado: "pronta" });
  // a primeira continua a conversa; a segunda ainda não leu
  pc.server.accept({ id: "outro-aparelho", revisao: 1, texto: "de lá", provedor: "anthropic", modelo: "m1" });
  pc.server.finish({ texto: "resposta de lá" });
  pc.local.drafts.set(CONV, draft("de cá"));
  await send(pc, c);
  expect(c.getSnapshot().refused?.code).toBe("revisao");
  expect(pc.local.drafts.get(CONV).text).toBe("de cá");
  expect(c.getSnapshot().conv?.mensagens.at(-1)?.texto).toBe("resposta de lá");
  await pc.clock.advance(7000);
  expect(pc.state.accepted).toHaveLength(1);
});

it("parar, gerar de novo e guardar a anterior", async () => {
  const { pc, c, last } = await begin();
  await send(pc, c);
  pc.server.say("meio");
  await flush();
  expect(await c.redo("anthropic", "m1")).toBe(false); // ainda respondendo
  await c.stopReply();
  await flush();
  expect(pc.state.stops).toBe(1);
  expect(last()).toMatchObject({ texto: "meio", estado: "parada" });
  await c.redo("openai", "o1");
  await flush();
  expect(pc.state.accepted[1]).toMatchObject({ refazer: `${CONV}.1`, texto: "", provedor: "openai" });
  const m = c.getSnapshot().conv!.mensagens;
  expect(m.map((x) => [x.papel, !!x.substituida])).toEqual([["pessoa", false], ["modelo", true], ["modelo", false]]);
});

it("apagada em outro aparelho: some daqui também", async () => {
  const { pc, c } = await begin();
  await send(pc, c);
  pc.server.finish({ texto: "segredo" });
  await flush();
  pc.state.deleted = true;
  await pc.clock.advance(7000);
  expect(c.getSnapshot()).toMatchObject({ gone: true, conv: null });
  await flush();
  expect([...pc.kv.m.values()].join()).not.toContain("segredo");
});

it("apagar sem o PC não finge: a conversa continua", async () => {
  const { pc, c } = await begin();
  await send(pc, c);
  pc.server.finish();
  await flush();
  pc.state.off = true;
  expect(await c.remove()).toBe(false);
  expect(c.getSnapshot().conv).not.toBeNull();
  pc.state.off = false;
  expect(await c.remove()).toBe(true);
  expect(pc.state.deleted).toBe(true);
});

it("em segundo plano não pede nada; ao voltar retoma a mesma resposta", async () => {
  const { pc, c, last } = await begin();
  await send(pc, c);
  pc.server.say("um ");
  await flush();
  c.stop();
  await flush();
  const before = pc.clock.items.size;
  pc.server.say("dois");
  pc.server.finish();
  await pc.clock.advance(60_000);
  expect(pc.clock.items.size).toBeLessThanOrEqual(before);
  c.start();
  await flush();
  expect(last()).toMatchObject({ texto: "um dois", estado: "pronta" });
});

it("PC desligado: lê a cópia deste celular; com 'não guardar', não há cópia", async () => {
  const { pc, c } = await begin();
  await send(pc, c);
  pc.server.finish({ texto: "guardada" });
  await flush();
  pc.state.off = true;
  const b = await pc.phone(await pc.reopen());
  b.start();
  await flush();
  expect(b.getSnapshot()).toMatchObject({ offline: true, loaded: true });
  expect(b.getSnapshot().conv?.mensagens.at(-1)?.texto).toBe("guardada");
  pc.local.setKeep(false);
  await flush();
  expect([...pc.kv.m.values()].join()).not.toContain("guardada");
  const d = await pc.phone(await pc.reopen());
  d.start();
  await flush();
  expect(d.getSnapshot().conv).toBeNull();
  expect(pc.kv.m.has(`bethapp.ia:${HOST}`)).toBe(true);
});

describe("ferramentas", () => {
  const ask = (id: string) => ({ tipo: "pedido" as const, pedido: { id, servidor: "meu", ferramenta: "gravar", detalhe: "x: 1" } });

  it("mostra o que está em uso e limpa quando o texto volta", async () => {
    const { pc, c, last } = await begin();
    await send(pc, c);
    expect(pc.state.posts[0]).toMatchObject({ permissoes: true });
    pc.server.emit({ tipo: "uso", uso: "Pesquisando na web…" });
    await flush();
    expect(c.getSnapshot().using).toBe("Pesquisando na web…");
    expect(last()?.texto).toBe("");
    pc.server.say("achei");
    await flush();
    expect(c.getSnapshot().using).toBe("");
    expect(last()?.texto).toBe("achei");
  });

  it("um pedido por vez, e o toque só vale depois de 600 ms e uma vez", async () => {
    const { pc, c } = await begin();
    await send(pc, c);
    pc.server.emit(ask("p1"));
    pc.server.emit(ask("p2"));
    await flush();
    expect(c.getSnapshot().perm).toMatchObject({ id: "p1", phase: "new" });
    expect(c.answer("allow", "p1")).toBe(false); // o segundo toque de um toque duplo
    await pc.clock.advance(700);
    expect(c.answer("allow", "p2")).toBe(false); // não é o da tela
    expect(c.answer("allow", "p1")).toBe(true);
    expect(c.answer("deny", "p1")).toBe(false);
    await flush();
    expect(c.getSnapshot().perm.id).toBe("p2");
    await pc.clock.advance(700);
    expect(c.answer("deny", "p2")).toBe(true);
    await flush();
    expect(pc.state.answers).toEqual([{ pedido: "p1", permitir: true }, { pedido: "p2", permitir: false }]);
    expect(c.getSnapshot().asks).toEqual([]);
    pc.server.finish();
    await flush();
    expect(c.getSnapshot()).toMatchObject({ using: "", asks: [], reply: null });
  });

  it("pedido vencido sai da tela com o motivo; sem rede, dá para tocar de novo", async () => {
    const { pc, c } = await begin();
    await send(pc, c);
    pc.server.emit(ask("p1"));
    await flush();
    await pc.clock.advance(700);
    let mode: "rede" | "vencido" = "rede";
    pc.state.hook = (path) => (!path.endsWith("/permissao") ? undefined : mode === "rede" ? new TypeError("Network request failed") : { status: 404, body: JSON.stringify({ error: "venceu", codigo: "pedido_vencido" }), headers: {} });
    expect(c.answer("allow", "p1")).toBe(true);
    await flush();
    expect(c.getSnapshot().perm).toMatchObject({ id: "p1", phase: "ready" });
    mode = "vencido";
    expect(c.answer("allow", "p1")).toBe(true);
    await flush();
    expect(c.getSnapshot()).toMatchObject({ asks: [], perm: { id: "", note: "venceu" } });
  });
});
