import type { HttpClient } from "@/voice/api";
import { ListClient, OFFLINE_RETRY_MS, PROBE_GRACE_MS, PROBE_MS, type SessionLike, type SocketLike, type Timers } from "../listClient";
import type { SessionCheck } from "../session";

class FakeSocket implements SocketLike {
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  sent: unknown[] = [];
  closed = false;
  constructor(
    public url: string,
    public headers: Record<string, string>,
  ) {}
  send(d: string) {
    this.sent.push(JSON.parse(d));
  }
  close() {
    this.closed = true;
  }
  receive(o: unknown) {
    this.onmessage?.({ data: JSON.stringify(o) });
  }
}

/** Relógio de mentira: avança o tempo e roda os timers vencidos. */
class Clock implements Timers {
  t = 0;
  private seq = 0;
  private items = new Map<number, { at: number; fn: () => void }>();
  set(fn: () => void, ms: number) {
    const id = ++this.seq;
    this.items.set(id, { at: this.t + ms, fn });
    return id;
  }
  clear(h: unknown) {
    this.items.delete(h as number);
  }
  async advance(ms: number) {
    const end = this.t + ms;
    for (;;) {
      const next = [...this.items.entries()].filter(([, v]) => v.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
      if (!next) break;
      this.items.delete(next[0]);
      this.t = next[1].at;
      next[1].fn();
      await flush();
    }
    this.t = end;
    await flush();
  }
}

const flush = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
};

function setup(checks: SessionCheck[] = [{ state: "in" }]) {
  const clock = new Clock();
  const sockets: FakeSocket[] = [];
  let n = 0;
  const session: SessionLike = {
    check: async () => checks[Math.min(n++, checks.length - 1)]!,
    headers: () => ({ Origin: "https://beth.exemplo.com.br", Cookie: "bethstudio_phone=s" }),
  };
  const http: HttpClient = {
    request: async () => ({ status: 200, body: JSON.stringify({ "1": "Build" }), headers: {} }),
    uploadFile: async () => {
      throw new Error("não usado");
    },
  };
  const client = new ListClient({
    host: "beth.exemplo.com.br",
    session,
    http,
    timers: clock,
    now: () => clock.t,
    socket: (url, headers) => {
      const s = new FakeSocket(url, headers);
      sockets.push(s);
      return s;
    },
  });
  return { client, clock, sockets, checks: () => n };
}

describe("conexão da lista nativa", () => {
  it("abre wss://<domínio>/ws com Origin e cookie, pede a lista e os nomes", async () => {
    const { client, sockets } = setup();
    client.start();
    await flush();
    expect(sockets).toHaveLength(1);
    const ws = sockets[0]!;
    expect(ws.url).toBe("wss://beth.exemplo.com.br/ws");
    expect(ws.headers).toEqual({ Origin: "https://beth.exemplo.com.br", Cookie: "bethstudio_phone=s" });
    ws.onopen?.();
    await flush();
    expect(ws.sent).toEqual([{ op: "list" }]);
    expect(client.getSnapshot().conn).toBe("open");
    expect(client.getSnapshot().names).toEqual({ "1": "Build" });
    ws.receive({ ev: "list", panes: [{ pane_id: 1, title: "a", cwd: "" }] });
    expect(client.getSnapshot().panes?.map((p) => p.pane_id)).toEqual([1]);
    client.stop();
  });

  it("socket caiu: reconecta sozinho (0,5 s, depois mais devagar) e mantém a lista", async () => {
    const { client, sockets, clock } = setup();
    client.start();
    await flush();
    sockets[0]!.onopen?.();
    sockets[0]!.receive({ ev: "list", panes: [{ pane_id: 1 }] });
    sockets[0]!.onclose?.();
    expect(client.getSnapshot().conn).toBe("connecting");
    expect(client.getSnapshot().panes).toHaveLength(1);
    await clock.advance(499);
    expect(sockets).toHaveLength(1);
    await clock.advance(1);
    expect(sockets).toHaveLength(2);
    client.stop();
  });

  it("PC desligado: avisa e tenta de 3 em 3 s; quando volta, abre o socket", async () => {
    const { client, sockets, clock } = setup([{ state: "offline", lastSeen: "2026-12-13T10:00:00Z" }, { state: "offline", lastSeen: null }, { state: "in" }]);
    client.start();
    await flush();
    expect(client.getSnapshot()).toMatchObject({ conn: "offline", lastSeen: "2026-12-13T10:00:00Z" });
    expect(sockets).toHaveLength(0);
    await clock.advance(OFFLINE_RETRY_MS);
    expect(sockets).toHaveLength(0);
    await clock.advance(OFFLINE_RETRY_MS);
    expect(sockets).toHaveLength(1);
    client.stop();
  });

  it("senha recusada: para e espera a pessoa; puxar para atualizar tenta de novo", async () => {
    const { client, sockets, clock, checks } = setup([{ state: "auth", message: "Este celular foi desconectado no PC." }, { state: "in" }]);
    client.start();
    await flush();
    expect(client.getSnapshot()).toMatchObject({ conn: "auth", message: "Este celular foi desconectado no PC." });
    await clock.advance(60_000);
    expect(checks()).toBe(1);
    client.refresh();
    await flush();
    expect(sockets).toHaveLength(1);
    client.stop();
  });

  it("socket mudo: sem resposta à pergunta de 20 s em 8 s, derruba e reconecta", async () => {
    const { client, sockets, clock } = setup();
    client.start();
    await flush();
    sockets[0]!.onopen?.();
    await clock.advance(PROBE_MS);
    expect(sockets[0]!.sent).toEqual([{ op: "list" }, { op: "list" }]);
    await clock.advance(PROBE_GRACE_MS);
    expect(sockets[0]!.closed).toBe(true);
    expect(sockets).toHaveLength(2);
    client.stop();
  });

  it("socket que responde não é derrubado", async () => {
    const { client, sockets, clock } = setup();
    client.start();
    await flush();
    sockets[0]!.onopen?.();
    await clock.advance(PROBE_MS);
    sockets[0]!.receive({ ev: "list", panes: [] });
    await clock.advance(PROBE_GRACE_MS);
    expect(sockets[0]!.closed).toBe(false);
    expect(sockets).toHaveLength(1);
    client.stop();
  });

  it("puxar para atualizar: pede a lista e some o indicador quando ela chega", async () => {
    const { client, sockets } = setup();
    client.start();
    await flush();
    sockets[0]!.onopen?.();
    await flush();
    client.refresh();
    expect(client.getSnapshot().refreshing).toBe(true);
    expect(sockets[0]!.sent).toEqual([{ op: "list" }, { op: "list" }]);
    sockets[0]!.receive({ ev: "list", panes: [{ pane_id: 2 }] });
    expect(client.getSnapshot().refreshing).toBe(false);
    client.stop();
  });

  it("parar fecha o socket e não reconecta", async () => {
    const { client, sockets, clock } = setup();
    client.start();
    await flush();
    sockets[0]!.onopen?.();
    client.stop();
    expect(sockets[0]!.closed).toBe(true);
    await clock.advance(60_000);
    expect(sockets).toHaveLength(1);
  });

  it("voltou ao app com o socket caído: reconecta já, sem esperar", async () => {
    const { client, sockets, clock } = setup([{ state: "network" }, { state: "in" }]);
    client.start();
    await flush();
    expect(sockets).toHaveLength(0);
    client.wake();
    await flush();
    expect(sockets).toHaveLength(1);
    await clock.advance(1);
    client.stop();
  });
});
