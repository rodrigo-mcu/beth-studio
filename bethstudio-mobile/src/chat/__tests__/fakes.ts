// PC, socket e relógio de mentira para os testes do chat nativo.
import type { SocketLike, Timers } from "@/phone/listClient";
import { PhoneSession } from "@/phone/session";
import type { AgentMenu } from "@/shared/agentMenu";
import type { ChatItem, ChatPoll } from "@/shared/chat";
import { Outbox } from "@/shared/outbox";
import type { HttpClient, HttpResult } from "@/voice/api";
import { ChatController } from "../controller";
import { DraftStore } from "../drafts";
import { KvWriter, type AsyncKv } from "../kv";

export const HOST = "beth.exemplo.com.br";
export const T0 = 1_800_000_000_000;
export const iso = (ms: number) => new Date(ms).toISOString();

export const flush = async () => {
  for (let i = 0; i < 80; i++) await Promise.resolve();
};

export class Clock implements Timers {
  t = T0;
  private seq = 0;
  items = new Map<number, { at: number; fn: () => void }>();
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
    await flush();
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

export class FakeSocket implements SocketLike {
  onopen: (() => void) | null = null;
  onmessage: ((e: { data: unknown }) => void) | null = null;
  onclose: (() => void) | null = null;
  onerror: (() => void) | null = null;
  sent: Record<string, unknown>[] = [];
  closed = false;
  send(d: string) {
    this.sent.push(JSON.parse(d) as Record<string, unknown>);
  }
  close() {
    this.closed = true;
  }
  receive(o: unknown) {
    this.onmessage?.({ data: JSON.stringify(o) });
  }
  ops(op: string) {
    return this.sent.filter((m) => m.op === op);
  }
}

export const user = (seq: number, text: string): ChatItem => ({ id: `u${seq}`, seq, kind: "user", text, ts: iso(T0 + seq), rev: seq });
export const agent = (seq: number, text: string): ChatItem => ({ id: `a${seq}`, seq, kind: "assistant", ts: iso(T0 + seq), blocks: [{ kind: "text", text }], rev: seq });
export const poll = (items: ChatItem[], p: Partial<ChatPoll> = {}): ChatPoll => ({
  state: "ok",
  session: "s1",
  epoch: 1,
  rev: items.length,
  reset: true,
  items,
  phase: "ready",
  has_older: false,
  stats: { lines: 0, skipped: 0, read_kb: 0 },
  ...p,
});

export const permission = (id: string, over: Partial<AgentMenu> = {}): AgentMenu => ({
  kind: "permission",
  title: "Bash command",
  question: "Do you want to proceed?",
  options: [{ label: "Yes", num: 1 }, { label: "Yes, and don't ask again", num: 2 }, { label: "No", num: 3 }],
  selected: 0,
  id,
  perm: { safe: true, tool: "Bash command", body: ["npm test"], allow: 0, deny: 2 },
  ...over,
});

export interface Call {
  path: string;
  body: Record<string, unknown>;
  cookie: string | undefined;
  signal?: AbortSignal;
}
type Reply = { status: number; body?: unknown; headers?: Record<string, string> } | Error | undefined;

export function memKv(init: Record<string, string> = {}) {
  const m = new Map(Object.entries(init));
  const log: string[] = [];
  const kv: AsyncKv & { m: Map<string, string>; log: string[]; fail: boolean } = {
    m,
    log,
    fail: false,
    getItem: async (k) => m.get(k) ?? null,
    setItem: async (k, v) => {
      if (kv.fail) throw new Error("disco cheio");
      log.push(k);
      m.set(k, v);
    },
    removeItem: async (k) => {
      if (kv.fail) throw new Error("disco cheio");
      m.delete(k);
    },
  };
  return kv;
}

/** Um PC falso inteiro: sessão, conversa, mensagens. `on` troca a resposta de uma rota (pode demorar). */
export function setup(o: { agent?: string; pane?: number; password?: string } = {}) {
  const clock = new Clock();
  const sockets: FakeSocket[] = [];
  const calls: Call[] = [];
  const pane = o.pane ?? 7;
  const pc = {
    /** cookie que vale; null = nenhum */
    valid: "c1" as string | null,
    /** 503 em tudo: o PC está desligado */
    off: false,
    logins: 0,
    poll: poll([user(1, "oi"), agent(2, "olá")]),
    /** mensagens digitadas de fato, por id: repetir o id não digita de novo */
    typed: new Map<string, string>(),
    on: {} as Record<string, (c: Call) => Reply | Promise<Reply>>,
  };
  const http: HttpClient = {
    async request(req): Promise<HttpResult> {
      const path = new URL(req.url).pathname;
      const cookie = /bethstudio_phone=([^;]+)/.exec(req.headers.Cookie ?? "")?.[1];
      const c: Call = { path, cookie, body: req.body ? (JSON.parse(req.body) as Record<string, unknown>) : {}, signal: req.signal };
      calls.push(c);
      const res = (status: number, body: unknown = {}, headers: Record<string, string> = {}): HttpResult => ({ status, body: typeof body === "string" ? body : JSON.stringify(body), headers });
      const custom = pc.on[path];
      if (custom) {
        const r = await custom(c);
        if (r instanceof Error) throw r;
        if (r) return res(r.status, r.body, r.headers);
      }
      if (pc.off) return res(503, { last_seen: iso(T0) });
      if (path === "/api/phone/login") {
        if (!o.password || c.body.password !== o.password) return res(401, { error: "senha errada" });
        pc.logins++;
        pc.valid = `novo${pc.logins}`;
        return res(200, {}, { "set-cookie": `bethstudio_phone=${pc.valid}; Path=/` });
      }
      if (cookie !== pc.valid) return res(401, "login");
      switch (path) {
        case "/api/phone/me":
          return res(200, { ok: true });
        case "/api/phone/names":
          return res(200, { [String(pane)]: "Build" });
        case "/api/voice":
          return res(200, { settings: { llm_enabled: false, prefix_enabled: true, prefix_text: "[voz]" } });
        case "/api/phone/chat/poll":
          return res(200, pc.poll);
        case "/api/phone/message": {
          const again = pc.typed.has(String(c.body.id));
          if (!again) pc.typed.set(String(c.body.id), String(c.body.text));
          return res(200, { ok: true, pasted: true, at: clock.t, again });
        }
      }
      return res(200, { ok: true });
    },
    async uploadFile(req): Promise<HttpResult> {
      const url = new URL(req.url);
      const c: Call = { path: url.pathname, cookie: /bethstudio_phone=([^;]+)/.exec(req.headers.Cookie ?? "")?.[1], body: { file: req.fileUri, type: req.headers["Content-Type"], query: url.search } };
      calls.push(c);
      if (c.cookie !== pc.valid) return { status: 401, body: "login", headers: {} };
      const r = await pc.on[c.path]?.(c);
      if (r instanceof Error) throw r;
      return { status: r?.status ?? 200, body: JSON.stringify(r?.body ?? { text: "![image](C:/colado.jpg)" }), headers: {} };
    },
  };
  let cached: string | null = "c1";
  const session = new PhoneSession({
    host: HOST,
    http,
    getPassword: async () => o.password ?? null,
    getSession: async () => null,
    getCached: async () => cached,
    setCached: async (c) => {
      cached = c;
    },
  });
  const kv = memKv();
  const writer = new KvWriter(kv);
  let n = 0;
  const outbox = new Outbox({
    key: "out",
    now: () => clock.t,
    sleep: (ms) => new Promise((r) => void clock.set(r, ms)),
    newId: () => `id-000000${++n}`,
    store: { getItem: () => null, setItem: (k, v) => writer.set(k, v) },
  });
  const drafts = new DraftStore("drafts", writer, null);
  const socket = () => {
    const s = new FakeSocket();
    sockets.push(s);
    return s;
  };
  const make = (p = pane) =>
    new ChatController({
      host: HOST,
      pane: p,
      session,
      http,
      outbox,
      drafts,
      timers: clock,
      now: () => clock.t,
      socket,
    });
  const chat = make();
  const ws = () => sockets[sockets.length - 1]!;
  const paneInfo = (id: number) => ({ pane_id: id, title: "✳ Claude", cwd: "C:\\repo", agent: true });
  return {
    clock,
    sockets,
    calls,
    pc,
    chat,
    make,
    http,
    session,
    socket,
    outbox,
    drafts,
    kv,
    writer,
    ws,
    count: (path: string) => calls.filter((c) => c.path === path).length,
    messages: () => calls.filter((c) => c.path === "/api/phone/message"),
    /** O PC aceita o socket e manda o que manda a todo celular que observa o terminal. */
    async open(menu: AgentMenu | null = null, name = o.agent ?? "claude") {
      await flush();
      const s = ws();
      s.onopen?.();
      s.receive({ ev: "status", state: "up", read_only: false });
      s.receive({ ev: "list", panes: [paneInfo(pane), paneInfo(pane + 1)] });
      s.receive({ ev: "pane_agents", agents: name ? { [String(pane)]: name, [String(pane + 1)]: name } : { "99": "claude" }, admin: [] });
      s.receive({ ev: "screen", pane_id: pane, text: "pronto" });
      if (name === "claude") s.receive({ ev: "agent_menu", pane_id: pane, menu });
      await flush();
      return s;
    },
  };
}
