// Conexão da lista nativa com o PC: o mesmo WebSocket /ws que a página usa
// (wss://<domínio>/ws, com Origin e o cookie bethstudio_phone no cabeçalho),
// pedindo só a lista ({op:"list"}). Não observa telas: nenhum terminal manda
// tela para a lista. Socket, rede e relógio entram por fora: testado sem
// aparelho (src/phone/__tests__/listClient.test.ts).
//
// Regras (as mesmas da página, lib/connection.ts):
//  - antes de abrir o socket, confere a sessão (GET /api/phone/me): o
//    WebSocket não diz o motivo de uma recusa (senha vencida x PC desligado);
//  - socket caiu: tenta de novo em 0,5 s, 1 s, 2 s... até 5 s; PC desligado:
//    de 3 em 3 s; senha recusada: para até a pessoa agir;
//  - de 20 em 20 s pergunta a lista; sem resposta em 8 s, dá o socket por
//    morto e reconecta (o celular não avisa quando o socket morre mudo);
//  - voltou ao app ou a rede voltou (wake): reconecta já ou confere.

import { urlFor } from "@/config/domain";
import type { HttpClient } from "@/voice/api";
import { applyServerEvent, EMPTY_LIST, onSocketOpen, parseServerMessage, type ListState, type ServerMessage } from "./listState";
import type { SessionCheck } from "./session";

export interface SocketLike {
  onopen: (() => void) | null;
  onmessage: ((e: { data: unknown }) => void) | null;
  onclose: (() => void) | null;
  onerror: (() => void) | null;
  send(data: string): void;
  close(): void;
}

export type SocketFactory = (url: string, headers: Record<string, string>) => SocketLike;

export interface SessionLike {
  check(): Promise<SessionCheck>;
  headers(extra?: Record<string, string>): Record<string, string>;
}

export interface Timers {
  set(fn: () => void, ms: number): unknown;
  clear(handle: unknown): void;
}

export type ConnState = "connecting" | "open" | "offline" | "auth";

export interface ListSnapshot extends ListState {
  conn: ConnState;
  /** auth: o que a pessoa precisa fazer */
  message: string | null;
  /** offline: quando o servidor viu o PC pela última vez (ISO) */
  lastSeen: string | null;
  /** puxou para atualizar e a lista ainda não voltou */
  refreshing: boolean;
}

export const PROBE_MS = 20_000;
export const PROBE_GRACE_MS = 8_000;
export const OFFLINE_RETRY_MS = 3_000;
export const REFRESH_MAX_MS = 4_000;
const BACKOFF_MIN = 500;
const BACKOFF_MAX = 5_000;

const realTimers: Timers = {
  set: (fn, ms) => setTimeout(fn, ms),
  clear: (h) => clearTimeout(h as ReturnType<typeof setTimeout>),
};

export class ListClient {
  private snap: ListSnapshot = { ...EMPTY_LIST, conn: "connecting", message: null, lastSeen: null, refreshing: false };
  private listeners = new Set<() => void>();
  private ws: SocketLike | null = null;
  private running = false;
  private connecting = false;
  private backoff = BACKOFF_MIN;
  private retry: unknown = null;
  private probeTimer: unknown = null;
  private graceTimer: unknown = null;
  private refreshTimer: unknown = null;
  private lastRx = 0;
  private probeAt = 0;

  constructor(
    private readonly o: {
      host: string;
      session: SessionLike;
      socket: SocketFactory;
      http: HttpClient;
      timers?: Timers;
      now?: () => number;
      /** terminal observado (o chat nativo, src/chat): o PC manda a tela e os pedidos dele. Sem isto, só a lista. */
      watch?: number;
      /** todo evento do PC, depois de aplicado à lista */
      onEvent?: (ev: ServerMessage) => void;
      /** socket novo aberto */
      onOpen?: () => void;
    },
  ) {}

  private get t(): Timers {
    return this.o.timers ?? realTimers;
  }

  private now(): number {
    return (this.o.now ?? Date.now)();
  }

  subscribe = (fn: () => void) => {
    this.listeners.add(fn);
    return () => {
      this.listeners.delete(fn);
    };
  };

  getSnapshot = (): ListSnapshot => this.snap;

  private patch(p: Partial<ListSnapshot>) {
    this.snap = { ...this.snap, ...p };
    this.listeners.forEach((fn) => fn());
  }

  start() {
    if (this.running) return;
    this.running = true;
    void this.connect();
  }

  stop() {
    this.running = false;
    this.clearTimers();
    this.dropSocket();
  }

  /** Puxou para atualizar: pede a lista e os nomes de novo (ou reconecta já). */
  refresh() {
    if (!this.running) return;
    this.patch({ refreshing: true });
    this.t.clear(this.refreshTimer);
    this.refreshTimer = this.t.set(() => this.patch({ refreshing: false }), REFRESH_MAX_MS);
    if (this.ws && this.snap.conn === "open") {
      this.send({ op: "list" });
      void this.loadNames();
    } else {
      this.reconnectNow();
    }
  }

  /** Voltou ao app / a rede voltou. */
  wake() {
    if (!this.running) return;
    if (this.ws && this.snap.conn === "open") this.probe();
    else this.reconnectNow();
  }

  /** O socket está aberto agora? */
  isOpen(): boolean {
    return this.ws !== null && this.snap.conn === "open";
  }

  /** Manda uma operação ao PC. false = sem conexão, nada foi. */
  op(obj: ServerMessage): boolean {
    return this.isOpen() && this.send(obj);
  }

  /** O PC não respondeu a um pedido: confere se o socket está vivo e reconecta se não estiver. */
  checkAlive() {
    if (this.running && this.ws) this.probe();
  }

  private clearTimers() {
    this.t.clear(this.retry);
    this.t.clear(this.probeTimer);
    this.t.clear(this.graceTimer);
    this.t.clear(this.refreshTimer);
    this.retry = this.probeTimer = this.graceTimer = this.refreshTimer = null;
  }

  private reconnectNow() {
    this.t.clear(this.retry);
    this.retry = null;
    this.backoff = BACKOFF_MIN;
    void this.connect();
  }

  private schedule(ms: number) {
    this.t.clear(this.retry);
    this.retry = this.t.set(() => {
      this.retry = null;
      void this.connect();
    }, ms);
  }

  private async connect() {
    if (!this.running || this.connecting || this.ws) return;
    this.connecting = true;
    if (this.snap.conn !== "offline") this.patch({ conn: "connecting", message: null });
    let check: SessionCheck;
    try {
      check = await this.o.session.check();
    } catch {
      check = { state: "network" };
    }
    this.connecting = false;
    if (!this.running) return;
    if (check.state === "auth") {
      this.patch({ conn: "auth", message: check.message, refreshing: false });
      return; // só a pessoa resolve (Trocar servidor ou senha / puxar para tentar de novo)
    }
    if (check.state === "offline") {
      this.patch({ conn: "offline", lastSeen: check.lastSeen, refreshing: false });
      this.schedule(OFFLINE_RETRY_MS);
      return;
    }
    if (check.state === "network") {
      this.patch({ conn: this.snap.conn === "offline" ? "offline" : "connecting", refreshing: false });
      this.schedule(this.nextBackoff());
      return;
    }
    this.openSocket();
  }

  private nextBackoff(): number {
    const ms = this.backoff;
    this.backoff = Math.min(this.backoff * 2, BACKOFF_MAX);
    return ms;
  }

  private openSocket() {
    const url = urlFor(this.o.host, "/ws").replace(/^https:/, "wss:");
    let ws: SocketLike;
    try {
      ws = this.o.socket(url, this.o.session.headers());
    } catch {
      this.schedule(this.nextBackoff());
      return;
    }
    this.ws = ws;
    ws.onopen = () => {
      if (this.ws !== ws) return;
      this.backoff = BACKOFF_MIN;
      this.lastRx = this.now();
      this.probeAt = 0;
      this.snap = onSocketOpen(this.snap) as ListSnapshot;
      this.patch({ conn: "open", message: null, lastSeen: null });
      this.send({ op: "list" });
      if (this.o.watch !== undefined) this.send({ op: "watch", pane_ids: [this.o.watch] });
      void this.loadNames();
      this.armProbe();
      this.o.onOpen?.();
    };
    ws.onmessage = (e) => {
      if (this.ws !== ws || typeof e.data !== "string") return;
      this.lastRx = this.now();
      const ev = parseServerMessage(e.data);
      if (!ev) return;
      const next = applyServerEvent(this.snap, ev, this.now()) as ListSnapshot;
      const isList = next.panes !== this.snap.panes && ev.ev === "list";
      if (next !== this.snap) {
        this.snap = isList && this.snap.refreshing ? { ...next, refreshing: false } : next;
        this.listeners.forEach((fn) => fn());
      }
      this.o.onEvent?.(ev);
    };
    ws.onerror = () => undefined;
    ws.onclose = () => {
      if (this.ws !== ws) return;
      this.ws = null;
      this.t.clear(this.probeTimer);
      this.t.clear(this.graceTimer);
      if (!this.running) return;
      this.patch({ conn: "connecting" });
      this.schedule(this.nextBackoff());
    };
  }

  private send(obj: unknown): boolean {
    if (!this.ws) return false;
    try {
      this.ws.send(JSON.stringify(obj));
      return true;
    } catch {
      return false;
    }
  }

  private armProbe() {
    this.t.clear(this.probeTimer);
    this.probeTimer = this.t.set(() => {
      this.probe();
      if (this.ws) this.armProbe();
    }, PROBE_MS);
  }

  /** Pergunta a lista; se nada voltar em 8 s, o socket morreu mudo: reconecta. */
  private probe() {
    const ws = this.ws;
    if (!ws) return;
    this.probeAt = this.now();
    this.send({ op: "list" });
    this.t.clear(this.graceTimer);
    this.graceTimer = this.t.set(() => {
      if (this.ws !== ws) return;
      if (this.lastRx < this.probeAt) {
        this.dropSocket();
        if (this.running) this.reconnectNow();
      }
    }, PROBE_GRACE_MS);
  }

  private dropSocket() {
    const ws = this.ws;
    this.ws = null;
    if (!ws) return;
    ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null;
    try {
      ws.close();
    } catch {
      /* já morto */
    }
    if (this.running) this.patch({ conn: "connecting" });
  }

  /** Nomes dados às abas no Studio (o evento settings só chega quando mudam). */
  private async loadNames() {
    try {
      const r = await this.o.http.request({ url: urlFor(this.o.host, "/api/phone/names"), method: "GET", headers: this.o.session.headers() });
      if (r.status !== 200) return;
      const v = JSON.parse(r.body) as unknown;
      if (!v || typeof v !== "object" || Array.isArray(v)) return;
      const names: Record<string, string> = {};
      for (const [k, x] of Object.entries(v as Record<string, unknown>)) if (typeof x === "string") names[k] = x;
      this.patch({ names });
    } catch {
      /* fica com os nomes que tinha */
    }
  }
}

export const INITIAL_SNAPSHOT: ListSnapshot = { ...EMPTY_LIST, conn: "connecting", message: null, lastSeen: null, refreshing: false };
