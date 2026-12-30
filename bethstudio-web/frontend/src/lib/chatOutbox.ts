// Mensagens enviadas pelo chat do PC que ainda não estão na conversa: aparecem na hora, com o estado.
// Quem entrega, confirma e casa com a conversa é shared/outbox.ts (a mesma regra do celular); aqui ficam a
// lista do PC, os rótulos e o que a fila do Studio mandou. Testado em tests/chatOutbox.test.ts.
import type { ChatModel } from "./chat.ts";
import type { QueueItem, QueuePaneView } from "./msgQueue.ts";
import { msgKey, Outbox, type OutDraft, type OutMsg, type Settled } from "../shared/outbox.ts";

export const chatOutbox = new Outbox({ key: "bethstudio.chatOutbox" });

/** Por quanto tempo, depois de um envio, a conversa é lida mais rápido (JUST_SENT_POLL_MS). */
export const AFTER_SEND_FOR_MS = 15_000;

export function chatDraft(pane: number, text: string, at: { session: string; seq: number }, o: { cwd?: string; command?: boolean } = {}): OutDraft {
  return { pane, images: [], body: text, edit: text, voice: false, long: false, chat: true, cwd: o.cwd, session: at.session || undefined, afterSeq: at.session ? at.seq : undefined, command: !!o.command };
}

export interface PendingLabel {
  text: string;
  tone: "wait" | "ok" | "err" | "warn";
  detail?: string;
}

export function pendingLabel(m: OutMsg, s: { queued: boolean; late: boolean; agent: string; cwd?: string }): PendingLabel {
  if (s.queued) return { text: `Na fila do ${s.agent}: ele lê quando puder`, tone: "wait" };
  if (m.state === "sending") return { text: m.held ? "Entrando na fila…" : "Enviando…", tone: "wait" };
  if (m.state === "failed") {
    const moved = !!m.cwd && !!s.cwd && m.cwd !== s.cwd;
    return { text: "Não enviada", tone: "err", detail: moved ? "A pasta deste terminal mudou: confira se é o mesmo antes de tentar de novo." : m.error };
  }
  if (s.late) return { text: "Enviada, mas ainda não apareceu na conversa", tone: "warn", detail: "Confira no terminal antes de enviar de novo: ela pode ter chegado." };
  return { text: "Enviada", tone: "ok" };
}

/** Os que ainda precisam de lugar na tela, na ordem do envio. */
export function pendingOf(msgs: OutMsg[], seen: Settled): OutMsg[] {
  if (!seen.gone.length) return msgs;
  const gone = new Set(seen.gone.map((g) => g.id));
  return msgs.filter((m) => !gone.has(m.id));
}

/** Mensagens na fila do agente que não saíram deste chat (digitadas no terminal ou no celular). */
export function otherQueued(model: Pick<ChatModel, "queued">, msgs: OutMsg[]): { id: string; text: string }[] {
  const mine = msgs.map((m) => msgKey([...m.images, m.body].join("\n")));
  return model.queued.filter((q) => {
    const i = mine.indexOf(msgKey(q.text));
    if (i >= 0) mine.splice(i, 1); // duas iguais: cada envio cobre uma só
    return i < 0;
  });
}

/** A mensagem que a fila do Studio acabou de mandar (saiu da fila e o PC diz que foi enviada, não apagada). */
export function sentFromQueue(before: QueueItem[], now: QueuePaneView | undefined): { item: QueueItem; at: number } | null {
  const sent = now?.sent;
  if (!sent || now.items.some((i) => i.id === sent.id)) return null;
  const item = before.find((i) => i.id === sent.id);
  return item ? { item, at: sent.at } : null;
}
