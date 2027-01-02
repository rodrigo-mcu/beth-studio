// O chat nativo de UM terminal, sem interface: conexão, conversa, pedido de permissão e envio. Rede, socket e
// relógio entram por fora: testado sem aparelho (__tests__/controller.test.ts).
//
//  start()  a tela está à vista: socket, leitura e prazos andam
//  pause()  app em segundo plano: tudo para; volta com start()
//  hide()   escondida atrás do Terminal: como pause, e o PC é avisado; um envio em curso termina antes
//  leave()  saiu da tela: a leitura para e o PC é avisado. O socket só fica (30 s no máximo) se uma mensagem
//           ainda está saindo: tocar em Enviar e voltar para a lista não pode deixá-la para trás
//
// Segurança do envio: toda tentativa (a primeira, a repetição automática e o "Tentar de novo") passa por
// guard(). Com um pedido do agente aberto, nada vai ao terminal: o Enter da mensagem responderia a ele.

import { ListClient, type ConnState, type ListSnapshot, type SessionLike, type SocketFactory, type Timers } from "@/phone/listClient";
import type { ServerMessage } from "@/phone/listState";
import { paneName } from "@/phone/rows";
import type { AgentMenu } from "@/shared/agentMenu";
import type { ChatModel } from "@/shared/chat";
import { composeMessage, isLongPaste, phonePaste } from "@/shared/composeText";
import type { OutConn, Outbox } from "@/shared/outbox";
import type { PaneInfo } from "@/shared/paneInfo";
import { permissionView, type PermissionKind, type PermissionView } from "@/shared/permission";
import { clearPcInputKeys, type PcInput } from "@/shared/pcInput";
import { screenLooksLikePrompt } from "@/shared/screenPrompt";
import type { HttpClient } from "@/voice/api";
import { ChatApi, HttpError, SharedSession } from "./api";
import { EMPTY_DRAFT, type DraftStore } from "./drafts";
import { ChatFeed } from "./feed";
import { openDecision, type OpenDecision } from "./open";
import { PermissionControl, type PermissionState } from "./permission";
import { chatTexts } from "./texts";

/** Quanto um envio espera o PC dizer se há um pedido na tela. */
export const READY_WAIT_MS = 3000;
/** Quanto o socket fica, depois de sair da tela, para terminar um envio. */
export const LINGER_MS = 30_000;
/** Um segundo Esc logo depois abriria outra tela do Claude. */
export const STOP_LOCK_MS = 3000;
/** Quanto esperar a caixa do PC esvaziar antes de enviar o texto trazido dela. */
export const CLEAR_WAIT_MS = 2500;
const ESC = "\x1b";

export const ASK_PERMISSION = "O agente espera a resposta ao pedido de permissão. Responda primeiro; o texto continua aqui.";
export const ASK_CHOICE = "O agente espera uma escolha. Responda no Terminal primeiro; o texto continua aqui.";
export const NO_AGENT = "O agente não está mais aberto neste terminal: a mensagem iria para o shell. Veja no Terminal.";
export const READ_ONLY = "O PC está em somente leitura.";
export const LEFT = "Você saiu da conversa antes de o PC confirmar.";

export interface VoiceSettings {
  llm_enabled: boolean;
  prefix_enabled: boolean;
  prefix_text: string;
  correct_timeout_sec?: number;
}

export interface ChatSnapshot {
  conn: ConnState;
  /** sessão recusada: o que a pessoa precisa fazer */
  message: string | null;
  lastSeen: string | null;
  decision: OpenDecision;
  pane: PaneInfo | null;
  name: string;
  waitingSince: number | null;
  readOnly: boolean;
  /** o pedido de permissão reconhecido, com os botões */
  permission: PermissionView | null;
  perm: PermissionState;
  /** os botões do cartão aceitam toque */
  canAnswer: boolean;
  /** o agente espera uma resposta que só dá para dar na página */
  needsPage: boolean;
  model: ChatModel;
  /** o que o PC disse na última leitura que falhou; null = sem erro */
  error: string | null;
  loadingOlder: boolean;
  /** o agente está trabalhando e dá para interromper */
  canStop: boolean;
  /** por que nada pode ser enviado agora; null = pode */
  blocked: string | null;
  /** a caixa do Claude Code no PC (claude_input.go): sugestão ou rascunho deste terminal */
  pcInput: PcInput | null;
}

export interface ControllerDeps {
  host: string;
  pane: number;
  session: SessionLike;
  http: HttpClient;
  socket: SocketFactory;
  outbox: Outbox;
  drafts: DraftStore;
  timers?: Timers;
  now?: () => number;
}

const realTimers: Timers = { set: (fn, ms) => setTimeout(fn, ms), clear: (h) => clearTimeout(h as ReturnType<typeof setTimeout>) };

export class ChatController {
  readonly api: ChatApi;
  voice: VoiceSettings | null = null;
  private readonly client: ListClient;
  private readonly feed: ChatFeed;
  private readonly perm: PermissionControl;
  private readonly timers: Timers;
  private readonly subs = new Set<() => void>();
  private life: "idle" | "on" | "paused" | "sending" | "left" = "idle";
  private endLinger: (() => void) | null = null;
  /** onde o envio em curso deixa a conversa: saiu, ou só escondida */
  private lingerTo: "paused" | "left" = "left";
  private menu: AgentMenu | null = null;
  /** o último claude_input deste socket (o PC manda de novo a cada vez que o celular volta a olhar) */
  private pcInput: PcInput | null = null;
  private pcWaiters = new Set<() => void>();
  /** o PC já disse, neste socket, se há um menu na tela */
  private menuFresh = false;
  /** já chegou uma tela neste socket */
  private screenFresh = false;
  private agentsKnown = false;
  private screenPrompt = false;
  private readOnly = false;
  private auth: string | null = null;
  private native = false;
  private stopLock = false;
  private lockTimer: unknown = null;
  private escTimer: unknown = null;
  private waiters = new Set<() => void>();
  private wasOpen = false;
  private snap: ChatSnapshot;

  constructor(private readonly d: ControllerDeps) {
    this.timers = d.timers ?? realTimers;
    const now = d.now ?? Date.now;
    const session = new SharedSession(d.session);
    this.api = new ChatApi({
      host: d.host,
      http: d.http,
      session,
      onAuth: (m) => {
        this.auth = m;
        this.emit();
      },
    });
    this.client = new ListClient({ host: d.host, http: d.http, socket: d.socket, session, timers: this.timers, now, watch: d.pane, onOpen: this.onOpen, onEvent: this.onEvent });
    this.feed = new ChatFeed({ pane: d.pane, api: (p, b, s) => this.api.api(p, b, s), timers: this.timers, now, onChange: () => this.emit() });
    this.perm = new PermissionControl({
      timers: this.timers,
      send: (kind, id, label) => this.menuFresh && this.client.op({ op: "menu_pick", pane_id: d.pane, kind, id, data: label }),
      checkAlive: () => this.client.checkAlive(),
      onChange: () => this.emit(),
    });
    this.client.subscribe(this.onClient);
    this.snap = this.build();
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  getSnapshot = (): ChatSnapshot => this.snap;

  // ---------------------------------------------------------------- ciclo de vida

  start() {
    if (this.life === "on") return;
    this.endLinger?.();
    this.life = "on";
    this.auth = null;
    this.perm.start();
    this.client.start();
    this.feed.start();
    this.emit();
  }

  pause() {
    if (this.life === "on") this.halt("paused");
  }

  hide() {
    if (this.life !== "on") return;
    if (this.sending()) this.linger("paused");
    else {
      this.halt("paused");
      this.feed.stop(true);
    }
  }

  leave() {
    if (this.life === "sending") this.lingerTo = "left";
    if (this.life === "on") {
      if (this.sending()) this.linger();
      else this.halt("left");
    } else if (this.life === "paused") {
      this.life = "left";
      this.feed.stop(true);
    }
    this.wakeWaiters();
  }

  private sending(): boolean {
    return this.d.outbox.list(this.d.pane).some((m) => m.state === "sending");
  }

  /** Fora da tela, só para terminar o que está saindo. */
  private linger(to: "paused" | "left" = "left") {
    this.lingerTo = to;
    this.life = "sending";
    this.feed.stop(true);
    this.perm.stop();
    const end = () => {
      this.endLinger?.();
      this.halt(this.lingerTo);
      this.wakeWaiters();
    };
    const t = this.timers.set(end, LINGER_MS);
    const off = this.d.outbox.subscribe(() => {
      if (!this.sending()) end();
    });
    this.endLinger = () => {
      this.endLinger = null;
      this.timers.clear(t);
      off();
    };
  }

  private halt(to: "paused" | "left") {
    this.life = to;
    this.perm.stop();
    this.client.stop();
    this.feed.stop(to === "left");
    this.timers.clear(this.lockTimer);
    this.timers.clear(this.escTimer);
    this.stopLock = false;
    this.menuFresh = this.screenFresh = false;
    this.pcInput = null;
    this.wasOpen = false;
    this.emit();
  }

  /** A rede voltou. */
  wake() {
    if (this.life !== "on") return;
    this.client.wake();
    this.feed.kick();
  }

  /** "Tentar agora", com a sessão recusada ou o PC desligado. */
  retryConnection() {
    if (this.life !== "on") return;
    this.auth = null;
    this.client.refresh();
    // um pedido pendurado não segura o novo
    this.feed.stop(false);
    this.feed.start();
    this.emit();
  }

  // ---------------------------------------------------------------- eventos do PC

  private onOpen = () => {
    this.auth = null;
    this.menuFresh = this.screenFresh = false;
    this.pcInput = null;
    this.feed.kick();
    if (!this.voice) void this.loadVoice();
  };

  private onClient = () => {
    const open = this.client.isOpen();
    if (this.wasOpen && !open) {
      this.menuFresh = this.screenFresh = false;
      this.pcInput = null;
      this.perm.interrupted();
    }
    this.wasOpen = open;
    this.emit();
  };

  private onEvent = (ev: ServerMessage) => {
    if (ev.ev === "pane_agents") {
      this.agentsKnown = true;
      return this.emit();
    }
    if (ev.ev === "status") {
      this.readOnly = ev.read_only === true;
      return this.emit();
    }
    if (ev.pane_id !== this.d.pane) return;
    if (ev.ev === "screen") {
      if (typeof ev.text !== "string") return;
      const prompt = screenLooksLikePrompt(ev.text);
      if (prompt !== this.screenPrompt || !this.screenFresh) {
        this.screenFresh = true;
        this.screenPrompt = prompt;
        this.emit();
      }
    } else if (ev.ev === "agent_menu") {
      const m = ev.menu as AgentMenu | null | undefined;
      this.menu = m && Array.isArray(m.options) ? m : null;
      this.menuFresh = true;
      this.perm.show(permissionView(this.menu));
      this.emit();
    } else if (ev.ev === "claude_input") {
      const kind = ev.kind;
      if (kind !== "suggestion" && kind !== "draft" && kind !== "empty") return;
      this.pcInput = { kind, text: typeof ev.text === "string" ? ev.text : "" };
      this.emit();
      [...this.pcWaiters].forEach((fn) => fn());
    } else if (ev.ev === "menu_pick") {
      this.perm.reply({
        ok: ev.ok === true,
        id: typeof ev.id === "string" ? ev.id : undefined,
        error: typeof ev.error === "string" ? ev.error : undefined,
        done: ev.done === true,
      });
    }
  };

  private async loadVoice() {
    try {
      this.voice = (await this.api.api<{ settings?: VoiceSettings }>("/api/voice")).settings ?? null;
      this.emit();
    } catch {
      /* tenta de novo na próxima conexão; sem isto, o ditado vai sem o aviso de voz, como na página */
    }
  }

  // ---------------------------------------------------------------- estado

  private agent(): string {
    const s = this.client.getSnapshot();
    const byProcess = s.panes?.find((p) => p.pane_id === this.d.pane)?.agent_name;
    const m = this.feed.get().model;
    return byProcess || (m.state === "ok" ? m.agent || "claude" : "");
  }

  /** O PC já disse o bastante para saber se há um pedido aberto. Só o Claude tem detector de menus. */
  private ready(): boolean {
    const a = this.agent();
    return this.client.isOpen() && a !== "" && (a === "claude" ? this.menuFresh : this.screenFresh);
  }

  private agentGone(s: ListSnapshot): boolean {
    const p = s.panes?.find((x) => x.pane_id === this.d.pane);
    return this.agentsKnown && !!p && !p.agent_name;
  }

  private blocked(): string | null {
    if (this.readOnly) return READ_ONLY;
    if (this.agentGone(this.client.getSnapshot())) return NO_AGENT;
    if (this.menu) return this.menu.kind === "permission" ? ASK_PERMISSION : ASK_CHOICE;
    // sem detector (Codex, OpenCode) ou sem o aviso do PC: vale o que está na tela
    if (this.screenPrompt && !(this.agent() === "claude" && this.menuFresh)) return ASK_CHOICE;
    return null;
  }

  private build(): ChatSnapshot {
    const s = this.client.getSnapshot();
    const f = this.feed.get();
    const pane = s.panes?.find((p) => p.pane_id === this.d.pane) ?? null;
    const decision = this.native
      ? s.panes && !pane
        ? "gone"
        : "native"
      : openDecision({ listed: s.panes !== null, agentsKnown: this.agentsKnown, pane, answered: f.answered, state: f.model.state });
    // daqui em diante a conversa fica na tela nativa, mesmo que suma por um tempo (/clear)
    if (decision === "native" && this.agentsKnown) this.native = true;
    const view = this.readOnly ? null : permissionView(this.menu);
    const perm = this.perm.get();
    const online = this.client.isOpen();
    return {
      conn: this.auth ? "auth" : this.life === "on" ? s.conn : "connecting",
      message: this.auth ?? s.message,
      lastSeen: s.lastSeen,
      decision,
      pane,
      name: pane ? paneName(pane, s.names) : `Terminal ${this.d.pane}`,
      waitingSince: s.agents[this.d.pane]?.since ?? null,
      readOnly: this.readOnly,
      permission: view,
      perm,
      canAnswer: !!view && !view.answered && online && this.menuFresh && perm.id === view.id && perm.phase === "ready",
      needsPage: !view && (!!this.menu || this.screenPrompt),
      model: f.model,
      error: f.error,
      loadingOlder: f.loadingOlder,
      canStop: this.canStop(),
      blocked: this.blocked(),
      pcInput: online && this.agent() === "claude" && !this.agentGone(s) ? this.pcInput : null,
    };
  }

  private emit() {
    this.snap = this.build();
    if (this.ready()) this.wakeWaiters();
    this.subs.forEach((fn) => fn());
  }

  // ---------------------------------------------------------------- ações

  /** Última leitura boa da conversa (muda sem pedir novo desenho). */
  lastRead(): number {
    return this.feed.get().polledAt;
  }

  older() {
    this.feed.older();
  }

  /** Permitir, Negar ou outra opção, no cartão do pedido `id`. */
  answer(kind: PermissionKind, id: string, label = ""): boolean {
    return this.perm.answer(kind, id, label);
  }

  /** Com um pedido aberto, o Esc o recusaria: aí quem responde é o cartão. */
  private canStop(): boolean {
    const m = this.feed.get().model;
    return m.state === "ok" && m.phase === "busy" && this.ready() && !this.stopLock && this.blocked() === null;
  }

  /** Interrompe o agente: o Esc das teclas rápidas da página. */
  stopAgent(): boolean {
    if (!this.canStop()) return false;
    const esc = () => this.client.op({ op: "send", pane_id: this.d.pane, data: ESC });
    if (!esc()) return false;
    // o OpenCode pede Esc duas vezes
    if (this.agent() === "opencode") this.escTimer = this.timers.set(esc, 150);
    this.stopLock = true;
    this.lockTimer = this.timers.set(() => {
      this.stopLock = false;
      this.emit();
    }, STOP_LOCK_MS);
    this.emit();
    return true;
  }

  /** Envia o rascunho do terminal. Devolve por que não foi, ou null. O texto só sai do campo se entrou na fila de envio. */
  send(images: string[] = []): string | null {
    const { pane, drafts } = this.d;
    const draft = drafts.get(pane);
    const v = this.voice;
    const body = draft.voice && v ? phonePaste(composeMessage(v.prefix_enabled !== false, v.prefix_text ?? "", draft.text)) : phonePaste(draft.text);
    const text = !!body && !!draft.text.trim();
    if (!text && !images.length) return null;
    const why = this.blocked();
    if (why) return why;
    this.deliver(text ? body : "", {
      images,
      edit: images.length ? [...images, draft.text].join("\n") : draft.text,
      voice: draft.voice,
      long: text && isLongPaste(body),
    });
    drafts.set(pane, EMPTY_DRAFT); // gravado depois da fila de envio (kv.ts)
    return null;
  }

  /** Envia a sugestão do Claude como mensagem. O rascunho do celular não é tocado. */
  sendSuggestion(suggestion: string): string | null {
    const body = phonePaste(suggestion);
    if (!body) return null;
    const why = this.blocked();
    if (why) return why;
    this.deliver(body, { images: [], edit: suggestion, voice: false, long: false });
    return null;
  }

  /** O texto já está na caixa do PC: vai só o Enter. */
  async enterPcDraft(): Promise<void> {
    await this.d.outbox.quick(this.conn, this.d.pane, "enter");
    this.client.op({ op: "scroll", pane_id: this.d.pane, offset: 0 });
  }

  /**
   * Antes de enviar um texto trazido da caixa do PC (Editar): apaga a de lá, para não duplicar.
   * Devolve por que não deu, ou null quando a caixa já não tem rascunho.
   */
  async clearPcBox(): Promise<string | null> {
    if (this.agent() !== "claude") return null;
    const now = this.pcInput;
    if (now && now.kind !== "draft") return null;
    const why = this.blocked();
    if (why) return why;
    const failed = chatTexts().clearFailed;
    if (!now || !this.client.op({ op: "send", pane_id: this.d.pane, data: clearPcInputKeys(now.text) })) return failed;
    return new Promise((resolve) => {
      const done = (r: string | null) => {
        this.timers.clear(t);
        this.pcWaiters.delete(check);
        resolve(r);
      };
      const check = () => {
        if (this.pcInput && this.pcInput.kind !== "draft") done(null);
      };
      const t = this.timers.set(() => done(failed), CLEAR_WAIT_MS);
      this.pcWaiters.add(check);
    });
  }

  private deliver(body: string, m: { images: string[]; edit: string; voice: boolean; long: boolean }) {
    const { model } = this.feed.get();
    const ok = model.state === "ok";
    const last = model.items[model.items.length - 1];
    this.d.outbox.send(this.conn, {
      pane: this.d.pane,
      body,
      ...m,
      chat: true,
      cwd: this.snap.pane?.cwd,
      session: ok ? model.session : undefined,
      afterSeq: ok ? (last?.seq ?? 0) : undefined,
    });
    this.client.op({ op: "scroll", pane_id: this.d.pane, offset: 0 });
  }

  /** Sobe a imagem colada; devolve o link que vai junto da mensagem. */
  async uploadImage(uri: string, mime: string): Promise<string> {
    const r = await this.api.upload<{ text?: string }>(`/api/phone/image?pane_id=${this.d.pane}`, uri, mime);
    if (!r.text) throw new Error("O PC não recebeu a imagem.");
    return r.text;
  }

  retry(id: string) {
    this.d.outbox.retry(this.conn, id);
  }

  /** Mensagem que não foi volta para o campo, depois do que já estiver escrito. */
  edit(id: string): boolean {
    const m = this.d.outbox.take(id);
    if (!m) return false;
    const cur = this.d.drafts.get(this.d.pane);
    this.d.drafts.set(this.d.pane, { text: cur.text.trim() ? `${cur.text}\n${m.edit}` : m.edit, voice: cur.voice || m.voice, raw: null, fromPc: cur.fromPc });
    return true;
  }

  // ---------------------------------------------------------------- entrega

  private wakeWaiters() {
    const w = [...this.waiters];
    this.waiters.clear();
    w.forEach((fn) => fn());
  }

  private waitReady(): Promise<void> {
    return new Promise((resolve) => {
      const done = () => {
        this.timers.clear(t);
        this.waiters.delete(done);
        resolve();
      };
      const t = this.timers.set(done, READY_WAIT_MS);
      this.waiters.add(done);
    });
  }

  /** Recusa a entrega enquanto o agente espera uma resposta. Sem `status`, a entrega tenta de novo sozinha. */
  private async guard(): Promise<void> {
    if ((this.life === "on" || this.life === "sending") && !this.ready()) await this.waitReady();
    if (this.life === "left") throw new HttpError(LEFT, 409);
    if (!this.client.isOpen()) throw new TypeError("sem conexão");
    const why = this.blocked();
    if (why) throw new HttpError(why, 409);
  }

  private write(op: "paste" | "send", pane: number, data: string): boolean {
    return pane === this.d.pane && this.blocked() === null && this.client.op({ op, pane_id: pane, data });
  }

  private readonly conn: OutConn = {
    api: async <T>(path: string, body?: unknown, signal?: AbortSignal): Promise<T> => {
      await this.guard();
      return this.api.api<T>(path, body, signal);
    },
    paste: (pane, data) => this.write("paste", pane, data),
    send: (pane, data) => this.write("send", pane, data),
  };
}
