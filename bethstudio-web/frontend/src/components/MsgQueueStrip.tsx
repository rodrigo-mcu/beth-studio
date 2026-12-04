import { useEffect, useRef, useState } from "react";
import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, Pause, Pencil, Play, Send, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { isQueueShortcut, itemPreview, phaseLabel, queueSummary, queueText, type QueuePaneView, type QueueView } from "@/lib/msgQueue";

// Faixa da "Fila de mensagens ao agente" (msg_queue.go), embaixo do terminal de um agente.
// Opcional: só aparece com a opção ligada em Configurações > Retomar sessões.

export function MsgQueueStrip({
  conn,
  pane,
  view,
  onView,
  focusSignal,
  onFocusTerm,
  onError,
}: {
  conn: Connection;
  pane: number;
  view: QueuePaneView | undefined;
  onView: (v: QueueView) => void;
  /** muda => abre a faixa e leva o foco para a caixa (Alt+Enter no terminal) */
  focusSignal: number;
  onFocusTerm: () => void;
  onError: (msg: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState<{ id: string; text: string } | null>(null);
  const items = view?.items ?? [];
  const paused = !!view?.paused;
  const prevCount = useRef(items.length);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  useEffect(() => {
    if (focusSignal <= 0) return;
    setOpen(true);
    const t = window.setTimeout(() => inputRef.current?.focus(), 0);
    return () => window.clearTimeout(t);
  }, [focusSignal]);

  // abre sozinha quando chega mensagem de outro lugar (outra janela)
  useEffect(() => {
    if (items.length > prevCount.current) setOpen(true);
    prevCount.current = items.length;
  }, [items.length]);

  const call = (path: string, body: Record<string, unknown>) =>
    conn
      .api<QueueView>(`/api/msgqueue/${path}`, { pane, ...body })
      .then(onView)
      .catch((e: Error) => onError(e.message));

  const add = () => {
    const text = queueText(draft);
    if (!text.trim()) return;
    setDraft("");
    void call("add", { text });
  };

  const btn = "rounded p-1 text-text-3 hover:bg-bg-hover hover:text-text-1 disabled:opacity-30";

  return (
    <div data-no-drag className="shrink-0 border-t border-border bg-bg-card text-[12px] text-text-1">
      <div className="flex items-center gap-1.5 px-2 py-0.5">
        <button className="flex min-w-0 flex-1 items-center gap-1.5 text-left text-text-2 hover:text-text-1" onClick={() => setOpen(!open)} title="Fila de mensagens: o Studio manda a próxima quando o agente ficar pronto (Alt+Enter escreve na fila)">
          {open ? <ChevronDown size={13} /> : <ChevronUp size={13} />}
          <span className="truncate">{queueSummary(view)}</span>
          {view && <span className="shrink-0 text-text-3">· agente {phaseLabel(view.phase)}</span>}
        </button>
        {items.length > 0 && (
          <button className={btn} title={paused ? "Retomar a fila" : "Pausar a fila"} onClick={() => void call("pause", { paused: !paused })}>
            {paused ? <Play size={13} /> : <Pause size={13} />}
          </button>
        )}
      </div>
      {open && (
        <div className="space-y-1 px-2 pb-1.5">
          {items.map((it, i) => (
            <div key={it.id} className="flex items-start gap-1 rounded bg-bg-term px-1.5 py-1">
              <span className="mt-0.5 w-4 shrink-0 text-center text-text-3">{i + 1}</span>
              {editing?.id === it.id ? (
                <textarea
                  autoFocus
                  className="min-h-[34px] flex-1 resize-y rounded bg-bg-panel px-1.5 py-1 text-text-1 outline-none ring-1 ring-accent"
                  value={editing.text}
                  onChange={(e) => setEditing({ id: it.id, text: e.target.value })}
                  onKeyDown={(e) => {
                    e.stopPropagation();
                    if (e.key === "Escape") setEditing(null);
                    if (e.key === "Enter" && !e.shiftKey) {
                      e.preventDefault();
                      const text = queueText(editing.text);
                      setEditing(null);
                      if (text.trim() && text !== it.text) void call("edit", { id: it.id, text });
                    }
                  }}
                />
              ) : (
                <span className="min-w-0 flex-1 truncate pt-0.5" title={it.text}>
                  {itemPreview(it.text)}
                </span>
              )}
              <button className={btn} title="Subir" disabled={i === 0} onClick={() => void call("move", { id: it.id, dir: -1 })}>
                <ArrowUp size={12} />
              </button>
              <button className={btn} title="Descer" disabled={i === items.length - 1} onClick={() => void call("move", { id: it.id, dir: 1 })}>
                <ArrowDown size={12} />
              </button>
              <button className={btn} title="Editar (Enter salva, Esc cancela)" onClick={() => setEditing({ id: it.id, text: it.text })}>
                <Pencil size={12} />
              </button>
              <button className={cn(btn, "hover:text-accent")} title="Enviar agora (não espera o agente ficar pronto)" onClick={() => void call("send-now", { id: it.id })}>
                <Send size={12} />
              </button>
              <button className={btn} title="Tirar da fila" onClick={() => void call("delete", { id: it.id })}>
                <X size={12} />
              </button>
            </div>
          ))}
          <textarea
            ref={inputRef}
            rows={1}
            className="block max-h-24 min-h-[28px] w-full resize-y rounded bg-bg-term px-2 py-1 text-text-1 outline-none ring-1 ring-border focus:ring-accent"
            placeholder="Escreva para a fila: Enter adiciona, Shift+Enter quebra a linha, Alt+Enter ou Esc volta ao terminal"
            value={draft}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              e.stopPropagation();
              if (isQueueShortcut(e) || e.key === "Escape") {
                e.preventDefault();
                onFocusTerm();
                return;
              }
              if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
                e.preventDefault();
                add();
              }
            }}
          />
        </div>
      )}
    </div>
  );
}
