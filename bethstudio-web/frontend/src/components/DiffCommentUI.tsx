import { useEffect, useRef, useState } from "react";
import { MessageSquarePlus, Pencil, Trash2 } from "lucide-react";
import { commentLabel, plural, type DiffComment } from "@/lib/diffComments";
import { cn } from "@/lib/utils";
import "@/diffComments.css";

/** Caixa de comentário (novo ou edição). Ctrl+Enter salva, Esc cancela (sem fechar o painel). */
export function CommentEditor({
  title,
  initial,
  onSave,
  onCancel,
}: {
  title: string;
  initial: string;
  onSave: (text: string) => void;
  onCancel: () => void;
}) {
  const [text, setText] = useState(initial);
  const ref = useRef<HTMLTextAreaElement | null>(null);
  useEffect(() => ref.current?.focus(), []);
  const save = () => text.trim() && onSave(text);
  return (
    <div className="bt-dc-box" data-dc-edit>
      <div className="bt-dc-head">
        <MessageSquarePlus size={12} aria-hidden />
        <span className="grow" title={title}>
          {title}
        </span>
      </div>
      <textarea
        ref={ref}
        value={text}
        placeholder="Comentário sobre estas linhas… (Ctrl+Enter salva, Esc cancela)"
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            e.stopPropagation();
            onCancel();
          } else if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
            e.preventDefault();
            save();
          }
        }}
      />
      <div className="bt-dc-actions">
        <button type="button" className="bt-dc-btn" onClick={onCancel}>
          Cancelar
        </button>
        <button type="button" className="bt-dc-btn bt-dc-btn--pri" disabled={!text.trim()} onClick={save}>
          Salvar
        </button>
      </div>
    </div>
  );
}

/** Comentário salvo, sob a linha: editar e apagar. `showQuote` para os desatualizados (sem linha onde ficar). */
export function CommentCard({
  c,
  showQuote,
  onEdit,
  onDelete,
}: {
  c: DiffComment;
  showQuote?: boolean;
  onEdit: () => void;
  onDelete: () => void;
}) {
  return (
    <div className={cn("bt-dc-box", c.stale && "bt-dc-box--stale")}>
      <div className="bt-dc-head">
        <span className="grow" title={commentLabel(c)}>
          {commentLabel(c)}
        </span>
        {c.stale && (
          <span className="bt-dc-tag" title="O trecho comentado não está mais no diff atual">
            desatualizado
          </span>
        )}
        <button type="button" className="rounded p-0.5 hover:text-text-1" title="Editar comentário" aria-label="Editar comentário" onClick={onEdit}>
          <Pencil size={12} />
        </button>
        <button type="button" className="rounded p-0.5 hover:text-status-err" title="Apagar comentário" aria-label="Apagar comentário" onClick={onDelete}>
          <Trash2 size={12} />
        </button>
      </div>
      {showQuote && <pre className="bt-dc-quote">{c.lines.map((l) => l.text).join("\n")}</pre>}
      <div className="bt-dc-text">{c.text}</div>
    </div>
  );
}

export interface AgentTarget {
  pane: number;
  label: string;
  phase: string;
}

/** Barra do painel: contador, Enviar ao agente e Limpar. */
export function CommentBar({
  count,
  hint,
  onSend,
  onClear,
  disabled,
}: {
  count: number;
  hint: string;
  onSend: () => void;
  onClear: () => void;
  disabled?: boolean;
}) {
  return (
    <div className="bt-dc-bar" data-no-drag>
      <b>{plural(count)}</b>
      {count === 0 ? <span className="min-w-0 flex-1">{hint}</span> : <span className="flex-1" />}
      {count > 0 && (
        <>
          <button type="button" className="bt-dc-btn" onClick={onClear} title="Apagar todos os comentários desta pasta">
            Limpar
          </button>
          <button type="button" className="bt-dc-btn bt-dc-btn--pri" disabled={disabled} onClick={onSend} title="Manda todos os comentários desta pasta ao agente, num prompt só">
            Enviar ao agente
          </button>
        </>
      )}
    </div>
  );
}

