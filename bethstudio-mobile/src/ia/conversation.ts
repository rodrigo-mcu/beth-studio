// Uma conversa com IA, sem interface: carregar, enviar uma vez só, acompanhar a resposta e retomar. Rede,
// relógio e armazenamento entram por fora (testado em __tests__/conversation.test.ts).
//
// O envio é gravado no aparelho antes de sair e leva um id próprio. Sem confirmação, o app repete o MESMO id
// por alguns segundos (o PC não cobra duas vezes) e depois para: nada é enviado mais tarde sem a pessoa tocar.

import { HttpError } from "@/chat/api";
import type { PermissionKind } from "@/shared/permission";
import { PermissionControl, type PermissionState } from "@/chat/permission";
import type { Timers } from "@/phone/listClient";
import { codeOf, messageOf, unreachable, type IaApi } from "./api";
import type { IaLocal } from "./local";
import { running, type Ask, type Conversation, type Message, type SendRequest } from "./types";

/** Repetições do mesmo envio sem resposta do PC. */
const SEND_RETRY_MS = [1000, 2000, 4000];
const RECONNECT_MS = [1000, 2000, 4000, 8000];
/** Com a conversa parada na tela: outro aparelho pode ter escrito. */
const REFRESH_MS = 6000;

export interface Refusal {
  code: string;
  message: string;
  data: unknown;
}

export interface IaSnapshot {
  conv: Conversation | null;
  /** já houve uma resposta do PC (ou há cópia local) */
  loaded: boolean;
  /** sem falar com o PC agora */
  offline: boolean;
  /** apagada, aqui ou em outro aparelho */
  gone: boolean;
  /** resposta em andamento */
  reply: string | null;
  /** envio que o PC ainda não confirmou */
  pending: SendRequest | null;
  sending: boolean;
  refused: Refusal | null;
  /** a conversa está perto do tamanho máximo */
  nearFull: boolean;
  /** o que a resposta está usando agora ("Pesquisando na web…") */
  using: string;
  /** pedidos de permissão abertos; o primeiro é o que está na tela */
  asks: Ask[];
  perm: PermissionState;
}

const QUIET = { using: "", asks: [] as Ask[] };

export interface IaDeps {
  id: string;
  api: IaApi;
  local: IaLocal;
  timers: Timers;
  newId: () => string;
  now: () => number;
  /** uma resposta terminou: o gasto mudou */
  onSettled?: () => void;
}

export class IaConversation {
  private subs = new Set<() => void>();
  private snap: IaSnapshot;
  private on = false;
  private ac: AbortController | null = null;
  private sleeping: (() => void) | null = null;
  /** muda a cada envio: uma leitura pedida antes dele é velha */
  private gen = 0;
  /** eventos já recebidos da resposta em andamento */
  private seen = { reply: "", last: 0, text: "" };

  private readonly perm: PermissionControl;

  constructor(private readonly d: IaDeps) {
    this.perm = new PermissionControl({
      timers: d.timers,
      send: (kind, id) => {
        if (!this.snap.reply || this.snap.offline) return false;
        void this.sendAnswer(this.snap.reply, id, kind);
        return true;
      },
      checkAlive: () => this.wake(),
      onChange: () => this.set({ perm: this.perm.get() }),
    });
    this.snap = { conv: null, loaded: false, offline: false, gone: false, reply: null, pending: d.local.pending(d.id), sending: false, refused: null, nearFull: false, ...QUIET, perm: this.perm.get() };
  }

  subscribe = (fn: () => void) => {
    this.subs.add(fn);
    return () => void this.subs.delete(fn);
  };
  getSnapshot = () => this.snap;

  private set(p: Partial<IaSnapshot>) {
    const asks = this.snap.asks;
    this.snap = { ...this.snap, ...p };
    if (this.snap.asks !== asks) this.showAsk();
    this.subs.forEach((fn) => fn());
  }

  // ---------------------------------------------------------------- permissão

  private showAsk() {
    const a = this.snap.asks[0];
    this.perm.show(a ? { id: a.id, question: "", tool: "", body: "", others: [], answered: false } : null);
  }

  /** Permitir, Negar ou, com "option", Permitir nesta conversa, no cartão `id`. */
  answer = (kind: PermissionKind, id: string): boolean => this.perm.answer(kind, id);

  private async sendAnswer(reply: string, id: string, kind: PermissionKind) {
    try {
      await this.d.api.permit(reply, id, kind !== "deny", kind === "option");
      this.perm.reply({ ok: true, id });
    } catch (e) {
      const gone = codeOf(e) !== null; // o PC recusou: venceu ou já foi respondido
      this.perm.reply({ ok: false, id, done: gone, error: messageOf(e) });
      if (gone) this.set({ asks: this.snap.asks.filter((a) => a.id !== id) });
    }
  }

  // ---------------------------------------------------------------- ciclo de vida

  /** A tela está à vista. */
  start() {
    if (this.on) return;
    this.on = true;
    this.perm.start();
    const ac = new AbortController();
    this.ac = ac;
    void this.loop(ac.signal);
  }

  /** Saiu da tela ou o app foi para o segundo plano. A resposta continua no PC. */
  stop() {
    this.on = false;
    this.perm.stop();
    this.ac?.abort();
    this.ac = null;
    this.wake();
  }

  /** A rede voltou, ou há algo novo a fazer: não espera o próximo prazo. */
  wake = () => {
    this.sleeping?.();
  };

  private sleep(ms: number): Promise<void> {
    return new Promise((resolve) => {
      const done = () => {
        this.d.timers.clear(t);
        this.sleeping = null;
        resolve();
      };
      const t = this.d.timers.set(done, ms);
      this.sleeping = done;
    });
  }

  private async loop(signal: AbortSignal) {
    if (!this.snap.conv) {
      const copy = await this.d.local.copy(this.d.id);
      if (copy && !this.snap.conv) this.set({ conv: copy, loaded: true });
    }
    for (let fails = 0; !signal.aborted && !this.snap.gone; ) {
      try {
        if (this.snap.reply) await this.follow(this.snap.reply, signal);
        else if (!this.snap.sending) await this.refresh(signal);
        if (signal.aborted) return;
        fails = 0;
        if (this.snap.offline) this.set({ offline: false });
        if (!this.snap.reply) await this.sleep(REFRESH_MS);
      } catch (e) {
        if (signal.aborted) return;
        if (unreachable(e)) this.set({ offline: true });
        else if (this.snap.reply && e instanceof HttpError && (e.status === 404 || e.status === 410)) this.set({ reply: null });
        else this.refuse(e);
        await this.sleep(RECONNECT_MS[Math.min(fails++, RECONNECT_MS.length - 1)]!);
      }
    }
  }

  // ---------------------------------------------------------------- leitura

  private async refresh(signal?: AbortSignal) {
    const had = this.snap.conv;
    const gen = this.gen;
    try {
      const c = await this.d.api.get(this.d.id, had?.marca, signal);
      if (signal?.aborted || gen !== this.gen) return;
      if (!c.igual) this.accept(c);
      else this.set({ loaded: true });
    } catch (e) {
      const code = codeOf(e);
      if (code === "apagada" || (code === "nao_encontrada" && !!had)) {
        this.d.local.forget(this.d.id);
        this.set({ gone: true, conv: null, pending: null, reply: null });
        return;
      }
      if (code !== "nao_encontrada") throw e;
      this.set({ loaded: true }); // conversa nova: nasce no primeiro envio
    }
  }

  private accept(c: Conversation) {
    this.d.local.saveCopy(c);
    const last = c.mensagens[c.mensagens.length - 1];
    const p = this.snap.pending;
    const arrived = !!p && c.mensagens.some((m) => m.envio === p.id);
    if (arrived) this.d.local.setPending(this.d.id, null);
    this.set({ conv: c, loaded: true, reply: last && running(last.estado) ? last.id : null, ...(arrived ? { pending: null } : {}) });
  }

  private patch(id: string, m: Partial<Message>): Conversation | null {
    const c = this.snap.conv;
    return c ? { ...c, marca: undefined, mensagens: c.mensagens.map((x) => (x.id === id ? { ...x, ...m } : x)) } : null;
  }

  private async follow(reply: string, signal: AbortSignal) {
    if (this.seen.reply !== reply) this.seen = { reply, last: 0, text: "" };
    const s = this.seen;
    while (!signal.aborted) {
      const p = await this.d.api.events(reply, s.last, signal);
      if (signal.aborted) return;
      if (this.snap.offline) this.set({ offline: false });
      let end: Message | undefined;
      let { using, asks } = p.reinicio ? QUIET : this.snap;
      if (p.reinicio && p.resposta) {
        s.text = p.resposta.texto;
        if (p.fim) end = p.resposta;
      }
      for (const ev of p.eventos) {
        if (ev.n <= s.last) continue;
        s.text += ev.texto ?? "";
        if (ev.tipo === "fim") end = ev.resposta;
        else if (ev.tipo === "texto") using = "";
        else if (ev.tipo === "uso") using = ev.uso ?? "";
        else if (ev.tipo === "pedido" && ev.pedido) asks = [...asks, ev.pedido];
        else if (ev.tipo === "respondido") asks = asks.filter((a) => a.id !== ev.pedido?.id);
      }
      s.last = p.ultimo;
      if (end || p.fim) {
        const conv = this.patch(reply, end ?? { texto: s.text, estado: p.estado });
        if (conv) this.d.local.saveCopy(conv);
        this.set({ conv, reply: null, ...QUIET });
        this.d.onSettled?.();
        return;
      }
      if (p.eventos.length || p.reinicio) this.set({ conv: this.patch(reply, { texto: s.text, estado: p.estado }), using, asks });
    }
  }

  // ---------------------------------------------------------------- envio

  private refuse(e: unknown) {
    const code = codeOf(e);
    const status = e instanceof HttpError ? e.status : 0;
    this.set({ refused: { code: code ?? (status === 401 ? "login" : "erro"), message: messageOf(e), data: e instanceof HttpError ? e.data : null } });
  }

  dismiss = () => this.set({ refused: null });

  /** Pode enviar agora? */
  ready(): boolean {
    const s = this.snap;
    return s.loaded && !s.gone && !s.sending && !s.pending && !s.reply;
  }

  /** Envia o rascunho. false = não dá agora; o texto continua no campo. */
  async send(provedor: string, modelo: string): Promise<boolean> {
    const texto = this.d.local.drafts.get(this.d.id).text;
    if (!texto.trim() || !this.ready()) return false;
    await this.dispatch({ id: this.d.newId(), revisao: this.snap.conv?.revisao ?? 0, texto, provedor, modelo, permissoes: true }, true);
    return true;
  }

  /** Outra resposta para a última mensagem: nova chamada, nova cobrança. A anterior fica guardada. */
  async redo(provedor: string, modelo: string): Promise<boolean> {
    const c = this.snap.conv;
    const last = c?.mensagens[c.mensagens.length - 1];
    if (!c || last?.papel !== "modelo" || !this.ready()) return false;
    await this.dispatch({ id: this.d.newId(), revisao: c.revisao, texto: "", refazer: last.id, provedor, modelo, permissoes: true }, false);
    return true;
  }

  /** "Enviar de novo" de um envio sem confirmação: o mesmo id, então nunca vale por dois. */
  async resend(): Promise<void> {
    const p = this.snap.pending;
    if (p && !this.snap.sending) await this.dispatch(p, false);
  }

  /** Desiste do envio sem confirmação; o texto volta para o campo. */
  async unsend(): Promise<void> {
    const p = this.snap.pending;
    if (!p || this.snap.sending) return;
    this.giveBack(p);
  }

  private giveBack(req: SendRequest) {
    const d = this.d.local.drafts;
    const cur = d.get(this.d.id).text;
    if (req.texto) d.set(this.d.id, { text: cur.trim() ? `${req.texto}\n${cur}` : req.texto, voice: false, raw: null });
    this.d.local.setPending(this.d.id, null); // gravado depois do rascunho: sobra uma cópia, nunca falta
    this.set({ pending: null });
  }

  private async dispatch(req: SendRequest, clear: boolean) {
    const { local, api, id } = this.d;
    this.gen++;
    this.set({ sending: true, pending: req, refused: null });
    local.setPending(id, req);
    if (clear) local.drafts.set(id, { text: "", voice: false, raw: null });
    try {
      if (!(await local.flush())) {
        this.giveBack(req);
        this.set({ refused: { code: "disco", message: "Este celular não conseguiu gravar o envio. Nada foi enviado.", data: null } });
        return;
      }
      for (let i = 0; ; i++) {
        try {
          const r = await api.send(id, req);
          local.setPending(id, null);
          local.setModel(req.provedor, req.modelo);
          this.started(req, r);
          return;
        } catch (e) {
          // sem código do PC não dá para saber se chegou: só o mesmo id pode ser repetido
          const unsure = unreachable(e) || (codeOf(e) === null && e instanceof HttpError && e.status >= 500);
          if (!unsure) {
            this.giveBack(req);
            this.refuse(e);
            return;
          }
          this.set({ offline: true });
          const wait = SEND_RETRY_MS[i];
          if (wait === undefined) return; // fica "sem confirmação" até a pessoa decidir ou a conversa recarregar
          await new Promise<void>((resolve) => void this.d.timers.set(resolve, wait));
        }
      }
    } finally {
      this.set({ sending: false });
      this.wake(); // acompanha a resposta, ou relê a conversa
    }
  }

  private started(req: SendRequest, r: { resposta_id: string; revisao: number; titulo: string; quase_cheia?: boolean }) {
    const now = this.d.now();
    const old = this.snap.conv;
    const mensagens = (old?.mensagens ?? []).map((m) => (m.id === req.refazer ? { ...m, substituida: true } : m));
    const back = mensagens.find((m) => m.id === req.refazer)?.responde;
    if (!req.refazer && !mensagens.some((m) => m.id === req.id)) mensagens.push({ id: req.id, papel: "pessoa", texto: req.texto, em: now });
    if (!mensagens.some((m) => m.id === r.resposta_id))
      mensagens.push({ id: r.resposta_id, papel: "modelo", texto: "", em: now, responde: back ?? req.id, provedor: req.provedor, modelo: req.modelo, estado: "aceita", envio: req.id });
    const conv: Conversation = { id: this.d.id, titulo: r.titulo, criada: old?.criada ?? now, atualizada: now, revisao: r.revisao, provedor: req.provedor, modelo: req.modelo, mensagens };
    this.d.local.saveCopy(conv);
    this.set({ conv, pending: null, reply: r.resposta_id, ...QUIET, offline: false, nearFull: !!r.quase_cheia });
  }

  async stopReply(): Promise<void> {
    const r = this.snap.reply;
    if (!r) return;
    try {
      await this.d.api.stop(r);
    } catch (e) {
      if (unreachable(e)) this.set({ refused: { code: "rede", message: "Sem conexão com o PC: a resposta continua lá.", data: null } });
      else this.refuse(e);
    }
  }

  async rename(titulo: string): Promise<void> {
    try {
      const c = await this.d.api.rename(this.d.id, titulo);
      if (this.snap.conv) {
        const conv = { ...this.snap.conv, titulo: c.titulo, marca: undefined };
        this.d.local.saveCopy(conv);
        this.set({ conv });
      }
    } catch (e) {
      this.refuse(e);
    }
  }

  /** Apaga do PC e deste celular. false = não deu (o PC não respondeu): nada some daqui. */
  async remove(): Promise<boolean> {
    try {
      await this.d.api.remove(this.d.id);
    } catch (e) {
      if (codeOf(e) !== "apagada" && codeOf(e) !== "nao_encontrada") {
        this.refuse(e);
        return false;
      }
    }
    this.d.local.forget(this.d.id);
    this.set({ gone: true, conv: null, reply: null, pending: null });
    return true;
  }
}
