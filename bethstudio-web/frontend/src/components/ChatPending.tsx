import { useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import type { ChatModel } from "@/lib/chat";
import { fmtTime } from "@/lib/chatView";
import { AFTER_SEND_FOR_MS, chatDraft, chatOutbox, otherQueued, pendingLabel, pendingOf, sentFromQueue, type PendingLabel } from "@/lib/chatOutbox";
import type { Connection } from "@/lib/connection";
import type { QueueItem, QueuePaneView, QueueView } from "@/lib/msgQueue";
import { isLate, settle, wireText, type OutMsg } from "@/shared/outbox";
import { MarginRow } from "./ChatMargin";
import "@/chatInput.css";

// O fim da conversa: o que a pessoa já mandou e ainda não está nela, com o estado de cada mensagem, e a fila do
// Studio. A regra (estados, casar com a conversa) está em lib/chatOutbox.ts e shared/outbox.ts.

/** Seq da última mensagem na tela; -1 = nenhuma. */
export const lastSeq = (m: ChatModel) => (m.items.length ? m.items[m.items.length - 1].seq : -1);

/**
 * Os envios deste terminal, conferidos no mesmo desenho em que a mensagem de verdade chega: o provisório sai sem
 * piscar e sem repetir. `polledAt`: última leitura boa da conversa.
 */
export function useChatPending(pane: number, model: ChatModel, polledAt: { current: number }, queue: QueuePaneView | undefined, cwd: string | undefined) {
  const sent = useSyncExternalStore(chatOutbox.subscribe, () => chatOutbox.list(pane));
  const [beat, setBeat] = useState(0);
  const readable = model.state === "ok";
  const seen = useMemo(
    () => (readable ? settle(sent, { session: model.session, items: model.items, queued: model.queued, hasOlder: model.hasOlder }, chatOutbox.clock, Date.now()) : { gone: [], queued: new Set<string>() }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [sent, model, readable, beat],
  );
  const pending = useMemo(() => pendingOf(sent, seen), [sent, seen]);
  const others = useMemo(() => (readable ? otherQueued(model, pending) : []), [readable, model, pending]);
  // as mensagens da conversa que tomam o lugar de um envio não entram com animação: já estavam na tela
  const arrived = useMemo(() => {
    const seqs = new Set(seen.gone.map((g) => g.seq));
    return model.items.filter((i) => seqs.has(i.seq)).map((i) => i.id);
  }, [seen, model.items]);
  useEffect(() => {
    if (readable) chatOutbox.settled(pane, model.session, seen);
  }, [pane, readable, model.session, seen]);
  // a fila do Studio mandou uma: ela continua à vista, como enviada, até aparecer na conversa
  const before = useRef<QueueItem[]>(queue?.items ?? []);
  const session = model.session || undefined;
  useEffect(() => {
    const s = sentFromQueue(before.current, queue);
    before.current = queue?.items ?? [];
    // sem a última mensagem da tela: ela pode já ser esta; quem casa é a hora em que o PC mandou
    if (s) chatOutbox.adopt({ ...chatDraft(pane, s.item.text, { session: "", seq: -1 }, { cwd, command: /^\/[A-Za-z][\w:.-]*$/.test(s.item.text.trim()) }), session }, s.at);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [queue]);
  const waiting = pending.some((m) => m.state === "delivered");
  useEffect(() => {
    if (!waiting) return;
    const t = window.setInterval(() => setBeat((n) => n + 1), 2000); // para o aviso de "não apareceu"
    return () => window.clearInterval(t);
  }, [waiting]);
  return { pending, others, arrived, late: (m: OutMsg) => !seen.queued.has(m.id) && isLate(m, polledAt.current), queued: seen.queued };
}

/** Há envio recente deste terminal ainda fora da conversa? A leitura fica mais rápida só nesse meio-tempo. */
export function sentJustNow(pane: number, now = Date.now()): boolean {
  return chatOutbox.list(pane).some((m) => m.state !== "failed" && now - (m.doneAt ?? m.at) < AFTER_SEND_FOR_MS);
}

type Pending = ReturnType<typeof useChatPending>;

export function ChatPending({
  conn,
  pane,
  p,
  agent,
  cwd,
  margin,
  queue,
  renderText,
  onPutBack,
  onSendAgain,
  onShowTerminal,
}: {
  conn: Connection;
  pane: number;
  p: Pending;
  agent: string;
  cwd?: string;
  /** estilo Margem: "Você" e a hora ficam na margem */
  margin: boolean;
  queue?: { view: QueuePaneView | undefined; onView: (v: QueueView) => void };
  /** o mesmo corpo das mensagens da conversa (texto dobrável e miniaturas) */
  renderText: (id: string, text: string) => ReactNode;
  onPutBack: (text: string) => void;
  onSendAgain: (text: string) => void;
  onShowTerminal: () => void;
}) {
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  const items = queue?.view?.items ?? [];
  const call = (path: string, body: Record<string, unknown>) =>
    conn
      .api<QueueView>(`/api/msgqueue/${path}`, { pane, ...body })
      .then((v) => {
        setError("");
        queue?.onView(v);
      })
      .catch((e: Error) => setError(e.message));

  const row = (key: string, at: number | undefined, body: ReactNode, l: PendingLabel, acts?: ReactNode) => {
    const inner = (
      <div className="bc-grp bp-grp" data-side="user">
        <div className="bc-brow">
          <div className="bc-b" data-side="user" data-join="one">
            {body}
          </div>
        </div>
        <div className="bp-state" data-tone={l.tone} role={l.tone === "err" ? "alert" : "status"}>
          <span>
            {l.text}
            {l.detail && <span className="bp-why"> {l.detail}</span>}
          </span>
          {acts && <span className="bp-acts">{acts}</span>}
        </div>
      </div>
    );
    if (!margin) return <div key={key}>{inner}</div>;
    return (
      <MarginRow key={key} kind="you" log={<><span className="sr-only">Você</span>{at && <span className="mg-time">{fmtTime(new Date(at).toISOString())}</span>}</>}>
        {inner}
      </MarginRow>
    );
  };
  const act = (label: string, onClick: () => void, title?: string) => (
    <button type="button" className="bs-link" title={title} onClick={onClick}>
      {label}
    </button>
  );
  const takeText = (m: OutMsg) => {
    const t = chatOutbox.take(m.id);
    return t ? wireText(t) : null;
  };
  const back = (m: OutMsg) =>
    act("Pôr no campo", () => {
      const t = takeText(m);
      if (t !== null) onPutBack(t);
    });

  return (
    <>
      {p.pending.map((m) => {
        const late = p.late(m);
        const l = pendingLabel(m, { queued: p.queued.has(m.id), late, agent, cwd });
        const again = () => {
          const t = takeText(m);
          if (t !== null) onSendAgain(t);
        };
        return row(
          m.id,
          m.at,
          renderText(m.id, wireText(m)),
          l,
          m.state === "failed" ? (
            <>
              {act("Tentar de novo", m.held ? again : () => chatOutbox.retry(conn, m.id))}
              {back(m)}
            </>
          ) : late ? (
            <>
              {act("Ver o terminal", onShowTerminal)}
              {act("Enviar de novo", again, "Manda outra vez: se a primeira chegou, o agente lê duas")}
              {back(m)}
              {act("Dispensar", () => void chatOutbox.take(m.id))}
            </>
          ) : undefined,
        );
      })}
      {p.others.map((q) => row(q.id, undefined, renderText(q.id, q.text), { text: `Na fila do ${agent}: ele lê quando puder`, tone: "wait" }))}
      {items.map((it, i) =>
        row(
          it.id,
          it.at,
          editing?.id === it.id ? (
            <textarea
              autoFocus
              className="bp-edit"
              aria-label="Editar a mensagem na fila"
              rows={Math.min(8, editing.text.split("\n").length + 1)}
              value={editing.text}
              onFocus={(e) => e.currentTarget.setSelectionRange(e.currentTarget.value.length, e.currentTarget.value.length)}
              onChange={(e) => setEditing({ id: it.id, text: e.target.value })}
              onKeyDown={(e) => {
                e.stopPropagation();
                if (e.key === "Escape") setEditing(null);
                if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
                e.preventDefault();
                setEditing(null);
                if (editing.text.trim() && editing.text !== it.text) void call("edit", { id: it.id, text: editing.text });
              }}
            />
          ) : (
            renderText(it.id, it.text)
          ),
          { text: queue?.view?.paused ? "Na fila (pausada)" : i === 0 ? "Na fila: vai quando o agente ficar pronto" : `Na fila: ${i + 1}ª`, tone: "wait" },
          editing?.id === it.id ? (
            <span className="bp-why">Enter salva, Esc cancela</span>
          ) : (
            <>
              {act("Editar", () => setEditing({ id: it.id, text: it.text }))}
              {act("Enviar agora", () => void call("send-now", { id: it.id }), "Não espera o agente ficar pronto")}
              {act("Tirar da fila", () => void call("delete", { id: it.id }))}
            </>
          ),
        ),
      )}
      {error && (
        <div className="bp-state" data-tone="err" role="alert">
          {error}
        </div>
      )}
    </>
  );
}
