// Leitura da conversa (/api/phone/chat/poll e older), no ritmo da página (ChatBubbles.tsx). Um pedido por vez:
// a resposta de "mostrar anteriores" nunca cruza com a da leitura. Cada start() abre uma geração nova; o que
// chega de uma geração antiga (saiu da tela, app em segundo plano, outro terminal) é ignorado.

import { applyPoll, EMPTY_CHAT, pollDelayMs, type ChatModel, type ChatPoll } from "@/shared/chat";
import { phoneChatRoute } from "@/shared/phoneChatApi";
import type { Timers } from "@/phone/listClient";

/** Sem resposta neste prazo, desiste deste pedido e tenta no próximo ciclo. */
export const FEED_TIMEOUT_MS = 15_000;
/** Depois de uma falha, espera pelo menos isto. */
export const FEED_RETRY_MS = 3_000;

export interface FeedSnapshot {
  model: ChatModel;
  /** última leitura boa da conversa */
  polledAt: number;
  /** o PC já disse como está a conversa deste terminal */
  answered: boolean;
  loadingOlder: boolean;
  /** o que o PC respondeu na última leitura que falhou (sem resposta: null) */
  error: string | null;
}

export type FeedApi = <T>(path: string, body?: unknown, signal?: AbortSignal) => Promise<T>;

export class ChatFeed {
  private snap: FeedSnapshot = { model: EMPTY_CHAT, polledAt: 0, answered: false, loadingOlder: false, error: null };
  private gen = 0;
  private running = false;
  private polling = false;
  private timer: unknown = null;
  private chain: Promise<void> = Promise.resolve();
  private abort: AbortController | null = null;

  constructor(private readonly o: { pane: number; api: FeedApi; timers: Timers; now: () => number; onChange: () => void }) {}

  get(): FeedSnapshot {
    return this.snap;
  }

  start() {
    if (this.running) return;
    this.running = true;
    this.gen++;
    this.polling = false;
    this.chain = Promise.resolve();
    this.poll();
  }

  /** `close`: avisa o PC que ninguém lê mais esta conversa (saiu da tela). */
  stop(close: boolean) {
    if (this.running) {
      this.running = false;
      this.gen++;
      this.o.timers.clear(this.timer);
      this.timer = null;
      this.abort?.abort();
      this.abort = null;
      if (this.snap.loadingOlder) this.patch({ loadingOlder: false });
    }
    if (close) void this.o.api(phoneChatRoute("close"), { pane: this.o.pane }).catch(() => undefined);
  }

  /** Lê já (voltou a conexão, acabou de enviar). */
  kick() {
    if (this.running) this.poll();
  }

  older() {
    if (!this.running || this.snap.loadingOlder || !this.snap.model.hasOlder || this.snap.model.state !== "ok") return;
    this.patch({ loadingOlder: true });
    this.enqueue(async (gen) => {
      try {
        const poll = await this.request(phoneChatRoute("older"), { pane: this.o.pane });
        if (gen !== this.gen) return;
        // o leitor do PC pode ter sido solto: a leitura comum o reabre, e a conversa da tela fica
        if (poll?.state === "ok") this.apply(poll);
      } catch {
        /* sem rede agora: a pessoa tenta de novo */
      } finally {
        if (gen === this.gen) this.patch({ loadingOlder: false });
      }
    });
  }

  private patch(p: Partial<FeedSnapshot>) {
    this.snap = { ...this.snap, ...p };
    this.o.onChange();
  }

  private enqueue(fn: (gen: number) => Promise<void>) {
    const gen = this.gen;
    this.chain = this.chain.then(() => (gen === this.gen ? fn(gen) : undefined)).catch(() => undefined);
  }

  private async request(path: string, body: unknown): Promise<ChatPoll | null> {
    const ac = new AbortController();
    this.abort = ac;
    const t = this.o.timers.set(() => ac.abort(), FEED_TIMEOUT_MS);
    try {
      const r = await this.o.api<Partial<ChatPoll> | null>(path, body, ac.signal);
      return r && typeof r.state === "string" && Array.isArray(r.items) ? (r as ChatPoll) : null;
    } finally {
      this.o.timers.clear(t);
      if (this.abort === ac) this.abort = null;
    }
  }

  private apply(poll: ChatPoll) {
    const model = applyPoll(this.snap.model, poll);
    const polledAt = poll.state === "ok" ? this.o.now() : this.snap.polledAt;
    // a hora da leitura muda sempre, mas só uma conversa diferente pede novo desenho
    if (model === this.snap.model && this.snap.answered) this.snap = { ...this.snap, polledAt };
    else this.patch({ model, polledAt, answered: true });
  }

  private poll() {
    if (this.polling) return;
    this.polling = true;
    this.o.timers.clear(this.timer);
    this.timer = null;
    this.enqueue(async (gen) => {
      let wait = 0;
      let halt = false;
      try {
        const m = this.snap.model;
        const poll = await this.request(phoneChatRoute("poll"), { pane: this.o.pane, session: m.session, epoch: m.epoch, since: m.rev });
        if (gen !== this.gen) return;
        if (this.snap.error) this.patch({ error: null });
        if (poll) this.apply(poll);
        else wait = FEED_RETRY_MS;
      } catch (e) {
        if (gen !== this.gen) return;
        wait = FEED_RETRY_MS;
        const status = (e as { status?: number }).status;
        halt = status === 401; // só volta com kick(), quando a sessão valer
        const error = status ? (e as Error).message.slice(0, 160) : null;
        if (error !== this.snap.error) this.patch({ error });
      }
      this.polling = false;
      if (halt) return;
      this.timer = this.o.timers.set(() => this.poll(), Math.max(wait, pollDelayMs(this.snap.model, false)));
    });
  }
}
