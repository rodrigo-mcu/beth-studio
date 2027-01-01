// Resposta ao pedido de permissão do agente. A mesma regra da página (usePermissionAnswer, em
// bethstudio-web/frontend/src/lib/permission.ts), sem React: uma resposta por id, um cartão novo não aceita
// toque nos primeiros 600 ms, e a resposta do PC a outro pedido não mexe neste.

import type { Timers } from "@/phone/listClient";
import { MENU_REPLY_MS } from "@/shared/agentMenu";
import { PERM_ARM_MS, PERM_NOTE_MS, type PermissionKind, type PermissionView } from "@/shared/permission";

export interface PermissionState {
  /** o pedido na tela ("" = nenhum) */
  id: string;
  phase: "new" | "ready" | "sending" | "sent" | "closed";
  /** por que a resposta não valeu; fica um tempo mesmo depois que o pedido some */
  note: string;
}

export interface PickReply {
  ok: boolean;
  id?: string;
  error?: string;
  done?: boolean;
}

export class PermissionControl {
  private st: PermissionState = { id: "", phase: "new", note: "" };
  /** o último pedido respondido daqui: vale na hora do toque, antes do próximo desenho */
  private sentFor = "";
  private answered = false;
  private phaseTimer: unknown = null;
  private noteTimer: unknown = null;

  constructor(
    private readonly o: {
      timers: Timers;
      send: (kind: PermissionKind, id: string, label: string) => boolean;
      /** o PC não respondeu: confere a conexão */
      checkAlive: () => void;
      onChange: () => void;
    },
  ) {}

  get(): PermissionState {
    return this.st;
  }

  private set(p: Partial<PermissionState>) {
    this.st = { ...this.st, ...p };
    this.o.timers.clear(this.noteTimer);
    this.noteTimer = this.st.note && !this.st.id ? this.o.timers.set(() => this.set({ note: "" }), PERM_NOTE_MS) : null;
    this.o.onChange();
  }

  private arm(id: string) {
    this.o.timers.clear(this.phaseTimer);
    this.phaseTimer = this.o.timers.set(() => {
      if (this.st.id === id && this.st.phase === "new") this.set({ phase: "ready" });
    }, PERM_ARM_MS);
  }

  /** O pedido que está na tela do agente agora (null = nenhum). */
  show(view: PermissionView | null) {
    const id = view?.id ?? "";
    this.answered = !!view?.answered;
    if (id === this.st.id) return;
    this.o.timers.clear(this.phaseTimer);
    this.set({ id, phase: "new" });
    if (id) this.arm(id);
  }

  /** Toque num botão do cartão `id`. Um cartão que já não é o da tela não responde nada. */
  answer(kind: PermissionKind, id: string, label = ""): boolean {
    if (!id || id !== this.st.id || this.st.phase !== "ready" || this.answered || this.sentFor === id) return false;
    if (!this.o.send(kind, id, label)) {
      this.set({ note: "Sem conexão com o PC. Nada foi respondido." });
      return false;
    }
    this.sentFor = id;
    this.set({ phase: "sending", note: "" });
    this.o.timers.clear(this.phaseTimer);
    this.phaseTimer = this.o.timers.set(() => {
      if (this.st.id !== id || this.st.phase !== "sending") return;
      this.release("O PC não respondeu. Confira o pedido e tente de novo.");
      this.o.checkAlive();
    }, MENU_REPLY_MS);
    return true;
  }

  /** Resposta do PC (evento menu_pick). */
  reply(r: PickReply) {
    if (!r.id || r.id !== this.sentFor) return; // de outro pedido, ou de outro aparelho
    if (!r.ok && !r.done) this.sentFor = "";
    const note = r.ok ? "" : (r.error ?? "Não deu para responder.");
    // já é outro pedido na tela: só o motivo aparece
    this.set(this.st.id === r.id ? { phase: r.ok ? "sent" : r.done ? "closed" : "ready", note } : { note });
  }

  /** A conexão caiu, ou o app foi para o segundo plano, com uma resposta a caminho: a pessoa confere e toca de novo. */
  interrupted() {
    if (this.st.phase === "sending") this.release("A conexão caiu antes de o PC confirmar. Confira o pedido.");
  }

  /** Repetir é seguro: o PC aceita uma resposta só por pedido. */
  private release(note: string) {
    this.sentFor = "";
    this.set({ phase: "ready", note });
  }

  stop() {
    this.interrupted();
    this.o.timers.clear(this.phaseTimer);
    this.o.timers.clear(this.noteTimer);
    this.phaseTimer = this.noteTimer = null;
  }

  /** De volta à tela: um cartão que ainda não aceitava toque conta os 600 ms de novo. */
  start() {
    if (this.st.id && this.st.phase === "new") this.arm(this.st.id);
    else if (!this.st.id && this.st.note) this.set({ note: "" });
  }
}
