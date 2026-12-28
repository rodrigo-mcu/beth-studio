import type { ReactNode } from "react";
import { ChevronRight, Info } from "lucide-react";
import type { WorkSummary } from "@/lib/chatFluid";
import { workParts, type NoteRow } from "@/lib/chatMargin";
import { cn } from "@/lib/utils";

// Peças do estilo "Margem" do chat (opcional; o padrão é Balões): cada linha da conversa tem o registro à
// esquerda e o conteúdo na coluna. Em painel estreito o registro vira uma linha acima do bloco (CSS).

export function MarginRow({ kind, log, live, last, children }: { kind: "you" | "agent" | "note"; log: ReactNode; live?: boolean; last?: boolean; children?: ReactNode }) {
  return (
    <div className="mg-row" data-kind={kind} data-live={live || undefined} data-last={last || undefined}>
      <div className="mg-log">{log}</div>
      <div className="mg-main">{children}</div>
    </div>
  );
}

/** Aviso interno na margem; aberto, o texto original aparece na coluna (NoteText). */
export function NoteButton({ note, open, onToggle }: { note: NoteRow["note"]; open: boolean; onToggle: () => void }) {
  return (
    <button type="button" className="mg-note" aria-expanded={open} title={`${note.title}\nMostrar o texto original`} onClick={onToggle}>
      <Info size={11} aria-hidden />
      <span>{note.title}</span>
    </button>
  );
}

export function NoteText({ raw }: { raw: string }) {
  return <pre className="bc-noteraw">{raw.length > 8000 ? raw.slice(0, 8000) + "\n…" : raw}</pre>;
}

export function WorkRecord({ work, live, open, onToggle }: { work: WorkSummary; live: boolean; open: boolean; onToggle: () => void }) {
  const p = workParts(work, live);
  return (
    <button type="button" className="mg-work" aria-expanded={open} title={work.files.length ? `Arquivos alterados:\n${work.files.join("\n")}` : open ? "Recolher os passos" : "Ver os passos"} onClick={onToggle}>
      <span className="mg-work-head">
        <ChevronRight size={12} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
        {p.head}
      </span>
      <span>{p.count}</span>
      {p.errors && <span className="mg-err">{p.errors}</span>}
    </button>
  );
}
