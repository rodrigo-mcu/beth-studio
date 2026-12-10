import { useEffect, useState } from "react";
import { NotebookPen, X } from "lucide-react";
import type { Connection } from "@/lib/connection";

// Nota de progresso do agente (.beth/notas.md na pasta do terminal, papeis.go).
// Relida a cada 3 s enquanto o painel está aberto.

interface NoteView {
  enabled: boolean;
  exists: boolean;
  text: string;
  mtime?: number;
  path?: string;
  truncated?: boolean;
  error?: string;
}

export function AgentNotePanel({ conn, paneId, onClose }: { conn: Connection; paneId: number; onClose: () => void }) {
  const [v, setV] = useState<NoteView | null>(null);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    let alive = true;
    const load = () =>
      conn
        .api<NoteView>(`/api/papeis/nota?pane=${paneId}`)
        .then((r) => {
          if (!alive) return;
          setV(r);
          setErr(null);
        })
        .catch((e: Error) => alive && setErr(e.message));
    void load();
    const t = window.setInterval(() => void load(), 3000);
    return () => {
      alive = false;
      window.clearInterval(t);
    };
  }, [conn, paneId]);

  const when = v?.mtime ? new Date(v.mtime).toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" }) : null;

  return (
    <div className="absolute bottom-3 right-3 top-2 z-30 flex w-[min(380px,70%)] flex-col rounded bg-bg-card/97 text-[12px] text-text-1 shadow-lg ring-1 ring-border">
      <div className="flex items-center gap-2 border-b border-border px-3 py-1.5">
        <NotebookPen size={13} className="text-accent-text" />
        <span className="font-semibold">Nota do agente</span>
        {when && <span className="text-text-3">atualizada às {when}</span>}
        <div className="flex-1" />
        <button className="rounded p-0.5 text-text-3 hover:text-text-1" title="Fechar a nota" onClick={onClose}>
          <X size={13} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto px-3 py-2">
        {err && <div className="text-status-err">{err}</div>}
        {!err && !v && <div className="text-text-3">Lendo a nota…</div>}
        {v && v.error && <div className="text-text-3">{v.error}</div>}
        {v && !v.error && !v.exists && (
          <div className="text-text-3">
            O agente ainda não escreveu a nota. Ela aparece aqui quando existir{v.path ? <> em <code className="font-mono">{v.path}</code></> : null}.
          </div>
        )}
        {v && v.exists && <pre className="whitespace-pre-wrap break-words font-mono text-[12px] leading-snug">{v.text}</pre>}
        {v?.truncated && <div className="mt-2 text-text-3">(mostrando só o começo: a nota passa de 256 KB)</div>}
      </div>
    </div>
  );
}
