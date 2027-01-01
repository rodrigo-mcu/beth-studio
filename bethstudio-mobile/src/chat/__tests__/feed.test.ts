import type { ChatPoll } from "@/shared/chat";
import { ChatFeed, FEED_TIMEOUT_MS } from "../feed";
import { agent, Clock, flush, poll, user } from "./fakes";

interface Req {
  path: string;
  body: Record<string, unknown>;
  signal?: AbortSignal;
  ok: (p: unknown) => Promise<void>;
  fail: (e: Error) => Promise<void>;
}

function setup() {
  const clock = new Clock();
  const reqs: Req[] = [];
  const api = <T>(path: string, body?: unknown, signal?: AbortSignal) =>
    new Promise<T>((resolve, reject) => {
      signal?.addEventListener("abort", () => reject(new Error("cancelado")));
      reqs.push({
        path: path.split("/").pop()!,
        body: body as Record<string, unknown>,
        signal,
        ok: async (p) => {
          resolve(p as T);
          await flush();
        },
        fail: async (e) => {
          reject(e);
          await flush();
        },
      });
    });
  const feed = new ChatFeed({ pane: 7, api, timers: clock, now: () => clock.t, onChange: () => undefined });
  const ids = () => feed.get().model.items.map((i) => i.id);
  return { clock, reqs, feed, ids };
}
const more = (p: Partial<ChatPoll> = {}) => poll([agent(3, "c")], { reset: false, rev: 3, ...p });

describe("leitura da conversa", () => {
  it("um pedido por vez; o seguinte pede só o que mudou", async () => {
    const t = setup();
    t.feed.start();
    await flush();
    t.feed.kick();
    await flush();
    expect(t.reqs).toHaveLength(1);
    await t.reqs[0]!.ok(poll([user(1, "a"), agent(2, "b")], { phase: "busy" }));
    await t.clock.advance(700);
    expect(t.reqs[1]!.body).toEqual({ pane: 7, session: "s1", epoch: 1, since: 2 });
    await t.reqs[1]!.ok(more());
    expect(t.ids()).toEqual(["u1", "a2", "a3"]);
  });

  it("mostrar anteriores espera a leitura em andamento: respostas fora de ordem não se cruzam", async () => {
    const t = setup();
    t.feed.start();
    await flush();
    await t.reqs[0]!.ok(poll([user(10, "a")], { has_older: true }));
    await t.clock.advance(2000);
    t.feed.older();
    t.feed.older(); // dois toques, um pedido
    await flush();
    expect(t.reqs.map((r) => r.path)).toEqual(["poll", "poll"]);
    expect(t.feed.get().loadingOlder).toBe(true);
    await t.reqs[1]!.ok(poll([agent(11, "b")], { reset: false, rev: 2, has_older: true }));
    expect(t.reqs.map((r) => r.path)).toEqual(["poll", "poll", "older"]);
    await t.reqs[2]!.ok(poll([user(1, "x"), user(10, "a"), agent(11, "b")], { rev: 2 }));
    expect(t.ids()).toEqual(["u1", "u10", "a11"]);
    expect(t.feed.get()).toMatchObject({ loadingOlder: false });
    t.feed.older(); // não há mais
    await flush();
    expect(t.reqs.filter((r) => r.path === "older")).toHaveLength(1);
  });

  it("o PC soltou o leitor: mostrar anteriores não apaga a conversa da tela", async () => {
    const t = setup();
    t.feed.start();
    await flush();
    await t.reqs[0]!.ok(poll([user(10, "a")], { has_older: true }));
    t.feed.older();
    await flush();
    await t.reqs[1]!.ok(poll([], { state: "sem_sessao", session: "" }));
    expect(t.ids()).toEqual(["u10"]);
    expect(t.feed.get().model.state).toBe("ok");
  });

  it("resposta de antes do segundo plano é ignorada", async () => {
    const t = setup();
    t.feed.start();
    await flush();
    t.feed.stop(false);
    expect(t.reqs[0]!.signal?.aborted).toBe(true);
    t.feed.start();
    await flush();
    await t.reqs[1]!.ok(poll([user(1, "novo")]));
    await t.reqs[0]!.ok(poll([user(9, "velho")]));
    expect(t.ids()).toEqual(["u1"]);
  });

  it("sem resposta em 15 s, desiste e tenta de novo; falha não apaga a conversa", async () => {
    const t = setup();
    t.feed.start();
    await flush();
    await t.reqs[0]!.ok(poll([user(1, "a")]));
    await t.clock.advance(2000);
    await t.clock.advance(FEED_TIMEOUT_MS + 3000);
    expect(t.reqs).toHaveLength(3);
    await t.reqs[2]!.fail(new TypeError("rede"));
    expect(t.ids()).toEqual(["u1"]);
    await t.clock.advance(3000);
    await t.reqs[3]!.ok("<html>proxy</html>");
    expect(t.ids()).toEqual(["u1"]);
  });
});
