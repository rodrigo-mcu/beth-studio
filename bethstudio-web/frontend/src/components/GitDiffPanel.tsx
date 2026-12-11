import { Fragment, useEffect, useMemo, useState } from "react";
import { GitCompareArrows, Loader2, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { diffStats, parseUnifiedDiff, statusLabel, statusMark, type DiffLine } from "@/lib/worktree";
import { fileBaseName } from "@/lib/filePreview";
import { cn } from "@/lib/utils";
import { IconButton } from "./IconButton";
import { FileKindIcon } from "./FileKindIcon";
import { CommentBar, CommentCard, CommentEditor, type AgentTarget } from "./DiffCommentUI";
import { ReviewAskBox } from "./ReviewAskBox";
import { useDiffComments } from "@/lib/diffCommentsStore";
import { chatEnterDelayMs } from "@/lib/chat";
import { isLongPaste } from "@/lib/voice";
import {
  MAX_PER_FOLDER,
  addComment,
  buildPrompt,
  clearFolder,
  commentsByRow,
  countFolder,
  folderComments,
  isCodeRow,
  makeComment,
  plural,
  quoteRows,
  reanchor,
  removeComment,
  replaceFile,
  selectRange,
  sendOptions,
  updateComment,
} from "@/lib/diffComments";

type DiffDoc =
  | { phase: "loading" }
  | { phase: "error"; message: string }
  | { phase: "ok"; status: string; binary: boolean; patch: string; truncated: boolean; rel: string };

/**
 * Diff git no slot da pasta da guia (mesma altura do terminal): substitui a
 * sidebar da direita; ao fechar a pasta volta. Empurra o terminal.
 */
export function GitDiffPanel({
  conn,
  path,
  folder,
  onClose,
  agents = [],
  queueEnabled = false,
  readOnly = false,
}: {
  conn: Connection;
  path: string;
  folder: string;
  onClose: () => void;
  /** terminais com agente nesta pasta (para "Enviar ao agente") */
  agents?: AgentTarget[];
  queueEnabled?: boolean;
  readOnly?: boolean;
}) {
  const [doc, setDoc] = useState<DiffDoc>({ phase: "loading" });
  const name = fileBaseName(path);

  useEffect(() => {
    let live = true;
    setDoc({ phase: "loading" });
    conn
      .api<{ status: string; binary: boolean; patch: string; truncated?: boolean; rel?: string }>("/api/worktree/diff", {
        path,
        folder: folder || undefined,
      })
      .then((r) => {
        if (!live) return;
        setDoc({
          phase: "ok",
          status: r.status || "alterado",
          binary: !!r.binary,
          patch: r.patch || "",
          truncated: !!r.truncated,
          rel: r.rel || name,
        });
      })
      .catch((e: Error) => {
        if (!live) return;
        setDoc({ phase: "error", message: e.message || "não foi possível ler o diff" });
      });
    return () => {
      live = false;
    };
  }, [conn, path, folder, name]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        if ((e.target as HTMLElement | null)?.closest?.("[data-dc-edit]")) return;
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const lines = useMemo(() => (doc.phase === "ok" && !doc.binary ? parseUnifiedDiff(doc.patch) : []), [doc]);
  const stats = useMemo(() => diffStats(lines), [lines]);

  // --- Comentar mudanças (opcional, Configurações) ---
  const dc = useDiffComments();
  const cOn = dc.enabled;
  const rel = doc.phase === "ok" ? doc.rel : name;
  const diffReady = doc.phase === "ok" && !doc.binary;
  const stored = useMemo(() => folderComments(dc.store, folder, rel), [dc.store, folder, rel]);
  const view = useMemo(() => (cOn && diffReady ? reanchor(stored, lines) : stored), [cOn, diffReady, stored, lines]);
  // grava números novos / "desatualizado" quando o diff mudou
  useEffect(() => {
    if (!cOn || !diffReady || stored.length === 0) return;
    if (JSON.stringify(view) !== JSON.stringify(stored)) dc.update((s) => replaceFile(s, folder, rel, view));
  }, [cOn, diffReady, view, stored, folder, rel, dc]);
  const placed = useMemo(() => commentsByRow(view, lines), [view, lines]);
  const total = countFolder(dc.store, folder);
  const [anchor, setAnchor] = useState<number | null>(null);
  const [draft, setDraft] = useState<{ idxs: number[]; after: number } | null>(null);
  const [editId, setEditId] = useState<string | null>(null);
  const [note, setNote] = useState("");
  const pick = (i: number, shift: boolean) => {
    if (!isCodeRow(lines[i])) return;
    if (countFolder(dc.store, folder) >= MAX_PER_FOLDER) {
      setNote(`Limite de ${MAX_PER_FOLDER} comentários por pasta: envie ou limpe antes de comentar mais.`);
      return;
    }
    const from = shift && anchor !== null ? anchor : i;
    const idxs = selectRange(lines, from, i);
    if (!idxs.length) return;
    setAnchor(from);
    setEditId(null);
    setNote("");
    setDraft({ idxs, after: idxs[idxs.length - 1] });
  };
  const saveDraft = (text: string) => {
    if (!draft) return;
    const id = Math.random().toString(36).slice(2) + Date.now().toString(36);
    const c = makeComment(rel, quoteRows(lines, draft.idxs), text, Date.now(), id);
    dc.update((s) => addComment(s, folder, c));
    setDraft(null);
  };
  const [sendOpen, setSendOpen] = useState(false);
  const [sel, setSel] = useState<number | null>(null);
  const [clearAfter, setClearAfter] = useState(false);
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState("");
  const target = agents.find((a) => a.pane === sel) ?? agents[0];
  const opts = sendOptions(target?.phase, queueEnabled);
  const doSend = async (mode: "now" | "queue") => {
    if (!target || busy) return;
    setBusy(true);
    setSent("");
    try {
      const all = folderComments(dc.store, folder);
      const { text, omitted } = buildPrompt(all);
      let out = text;
      if (isLongPaste(text)) {
        // texto grande: vai por arquivo, como o Falar (o agente recebe só a instrução de ler o arquivo)
        try {
          out = (await conn.api<{ text: string }>("/api/paste-text", { pane_id: target.pane, text, voice: false })).text || text;
        } catch {
          out = text;
        }
      }
      if (mode === "queue") {
        await conn.api("/api/msgqueue/add", { pane: target.pane, text: out });
      } else {
        if (!conn.paste(target.pane, out)) throw new Error("Sem conexão com o PC. Os comentários continuam aqui.");
        window.setTimeout(() => conn.send(target.pane, "\r"), chatEnterDelayMs(out));
      }
      const sentN = all.length - omitted;
      const clear = clearAfter && omitted === 0;
      if (clear) dc.update((s) => clearFolder(s, folder));
      setSent(
        `${mode === "queue" ? "Na fila de" : "Enviado a"} ${target.label}: ${plural(sentN)}.` +
          (omitted > 0 ? ` ${omitted} ficaram de fora por tamanho; envie de novo para mandar o resto.` : "") +
          (clear ? " Comentários apagados." : ""),
      );
    } catch (e) {
      setSent((e as Error).message || "Não consegui enviar.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <section
      className="bt-worktree bt-diff-panel bt-side-panel-slide flex h-full min-h-0 w-full flex-col overflow-hidden"
      role="dialog"
      aria-label={`Diff de ${name}`}
    >
      <header className="flex h-11 shrink-0 items-center gap-2 border-b border-border px-3">
        <GitCompareArrows size={15} className="shrink-0 text-accent-text" aria-hidden />
        <FileKindIcon name={name} size={18} />
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold text-text-1" title={path}>
            {name}
          </div>
          {doc.phase === "ok" && (
            <div className="truncate text-[10px] text-text-3" title={doc.rel}>
              {statusLabel(doc.status)} · {statusMark(doc.status)}
              {doc.rel && doc.rel !== name && <span className="ml-1.5 opacity-80">{doc.rel}</span>}
              {stats.adds + stats.dels > 0 && (
                <span className="ml-1.5 tabular-nums">
                  <span className="text-status-ok">+{stats.adds}</span>
                  <span className="mx-0.5 text-text-3">/</span>
                  <span className="text-status-err">−{stats.dels}</span>
                </span>
              )}
            </div>
          )}
        </div>
        <IconButton label="Fechar (Esc)" onClick={onClose}>
          <X size={15} />
        </IconButton>
      </header>
      {/* Pedir revisão a outro agente (só com Abrir e comandar agentes ligada) */}
      <ReviewAskBox conn={conn} folder={folder} file={doc.phase === "ok" ? doc.rel : undefined} agents={agents} readOnly={readOnly} />
      {cOn && (
        <>
          <CommentBar
            count={total}
            hint="Clique no número de uma linha para comentar (Shift: faixa)."
            disabled={readOnly}
            onClear={() => {
              if (window.confirm(`Apagar ${plural(total)} desta pasta?`)) dc.update((x) => clearFolder(x, folder));
            }}
            onSend={() => {
              setSent("");
              setSendOpen((o) => !o);
            }}
          />
          {note && <div className="bt-dc-bar text-status-err">{note}</div>}
          {sendOpen && total > 0 && (
            <div className="bt-dc-send" data-no-drag>
              {agents.length === 0 ? (
                <div className="bt-dc-note">Nenhum terminal com agente (Claude, Codex…) aberto nesta pasta.</div>
              ) : (
                <>
                  {agents.length > 1 ? (
                    <label>
                      Enviar para
                      <select
                        className="min-w-0 flex-1 rounded border border-border bg-bg-term px-1 py-0.5 text-[12px]"
                        value={target?.pane}
                        onChange={(e) => setSel(Number(e.target.value))}
                      >
                        {agents.map((a) => (
                          <option key={a.pane} value={a.pane}>
                            {a.label}
                          </option>
                        ))}
                      </select>
                    </label>
                  ) : (
                    <div>
                      Enviar para <b>{target?.label}</b>
                    </div>
                  )}
                  <div className="bt-dc-note">
                    {plural(total)} da pasta, num prompt só (cola e Enter no terminal). Agente: {target?.phase === "running" ? "ocupado" : target?.phase === "waiting" ? "aguardando você" : target?.phase === "ready" ? "pronto" : "estado desconhecido"}.
                  </div>
                  {opts.note && <div className="bt-dc-note text-status-err">{opts.note}</div>}
                  <label>
                    <input type="checkbox" checked={clearAfter} onChange={(e) => setClearAfter(e.target.checked)} />
                    Apagar os comentários depois de enviar
                  </label>
                  <div className="bt-dc-actions">
                    <button type="button" className="bt-dc-btn" onClick={() => setSendOpen(false)}>
                      Fechar
                    </button>
                    {opts.queue && (
                      <button type="button" className="bt-dc-btn" disabled={busy || readOnly} onClick={() => void doSend("queue")} title="O Studio manda quando o agente ficar pronto">
                        Colocar na fila
                      </button>
                    )}
                    <button type="button" className="bt-dc-btn bt-dc-btn--pri" disabled={busy || readOnly || !opts.now} onClick={() => void doSend("now")}>
                      Enviar agora
                    </button>
                  </div>
                </>
              )}
              {sent && <div className="bt-dc-note">{sent}</div>}
            </div>
          )}
        </>
      )}
      <div className="bt-diff min-h-0 flex-1 overflow-auto bg-bg-term">
        {doc.phase === "loading" && (
          <div className="flex items-center gap-2 p-4 font-sans text-[12px] text-text-2">
            <Loader2 size={14} className="animate-spin" /> Lendo o diff…
          </div>
        )}
        {doc.phase === "error" && <p className="p-4 font-sans text-[12px] text-status-err">{doc.message}</p>}
        {doc.phase === "ok" && doc.binary && (
          <p className="p-4 font-sans text-[12px] text-text-2">Arquivo binário (imagem ou similar) — sem diff de texto.</p>
        )}
        {doc.phase === "ok" && !doc.binary && lines.length === 0 && (
          <p className="p-4 font-sans text-[12px] text-text-2">Sem diferenças de texto vs HEAD.</p>
        )}
        {doc.phase === "ok" && !doc.binary && lines.length > 0 && (
          <div className={cn("bt-diff__grid select-text", cOn && "bt-diff--comment")} style={{ userSelect: "text" }}>
            {cOn &&
              placed.stale.map((c) =>
                editId === c.id ? (
                  <CommentEditor key={c.id} title={`${c.file} (desatualizado)`} initial={c.text} onSave={(t) => (dc.update((s) => updateComment(s, folder, c.id, t)), setEditId(null))} onCancel={() => setEditId(null)} />
                ) : (
                  <CommentCard key={c.id} c={c} showQuote onEdit={() => setEditId(c.id)} onDelete={() => dc.update((s) => removeComment(s, folder, c.id))} />
                ),
              )}
            {lines.map((l, i) => (
              <Fragment key={i}>
                <DiffRow
                  line={l}
                  cm={
                    cOn && isCodeRow(l)
                      ? { picked: !!draft?.idxs.includes(i), has: placed.rows.has(i), onPick: (shift) => pick(i, shift) }
                      : undefined
                  }
                />
                {cOn && draft?.after === i && (
                  <CommentEditor
                    title={`${rel}:${draft.idxs.length > 1 ? `${lines[draft.idxs[0]].newNo ?? lines[draft.idxs[0]].oldNo}-${lines[i].newNo ?? lines[i].oldNo}` : (lines[i].newNo ?? lines[i].oldNo)}`}
                    initial=""
                    onSave={saveDraft}
                    onCancel={() => setDraft(null)}
                  />
                )}
                {cOn &&
                  placed.rows.get(i)?.map((c) =>
                    editId === c.id ? (
                      <CommentEditor key={c.id} title={c.file} initial={c.text} onSave={(t) => (dc.update((s) => updateComment(s, folder, c.id, t)), setEditId(null))} onCancel={() => setEditId(null)} />
                    ) : (
                      <CommentCard key={c.id} c={c} onEdit={() => (setDraft(null), setEditId(c.id))} onDelete={() => dc.update((s) => removeComment(s, folder, c.id))} />
                    ),
                  )}
              </Fragment>
            ))}
          </div>
        )}
        {doc.phase === "ok" && doc.truncated && (
          <p className="sticky bottom-0 border-t border-border bg-bg-card px-3 py-2 font-sans text-[11px] text-text-3">
            Diff grande — mostrando só o início.
          </p>
        )}
      </div>
    </section>
  );
}

function DiffRow({
  line,
  cm,
}: {
  line: DiffLine;
  /** só com "Comentar mudanças" ligado */
  cm?: { picked: boolean; has: boolean; onPick: (shift: boolean) => void };
}) {
  if (line.kind === "hunk") {
    return (
      <div className="bt-diff__hunk">
        <span className="bt-diff__gutter" aria-hidden />
        <span className="bt-diff__code">{line.text}</span>
      </div>
    );
  }
  if (line.kind === "meta") {
    return (
      <div className="bt-diff__meta">
        <span className="bt-diff__gutter" aria-hidden />
        <span className="bt-diff__code">{line.text}</span>
      </div>
    );
  }
  const mark = line.kind === "add" ? "+" : line.kind === "del" ? "−" : " ";
  return (
    <div
      className={cn(
        "bt-diff__row",
        line.kind === "add" && "bt-diff__row--add",
        line.kind === "del" && "bt-diff__row--del",
        line.kind === "ctx" && "bt-diff__row--ctx",
        cm?.picked && "bt-diff__row--picked",
        cm?.has && "bt-diff__row--has",
      )}
    >
      <span
        className="bt-diff__gutter"
        aria-hidden={cm ? undefined : true}
        {...(cm
          ? {
              title: "Comentar esta linha (Shift+clique: faixa)",
              onMouseDown: (e: React.MouseEvent) => e.preventDefault(),
              onClick: (e: React.MouseEvent) => cm.onPick(e.shiftKey),
            }
          : {})}
      >
        {cm && <span className="bt-dc-plus" aria-hidden>+</span>}
        <span className="bt-diff__no">{line.oldNo ?? ""}</span>
        <span className="bt-diff__no">{line.newNo ?? ""}</span>
        <span className="bt-diff__mark">{mark}</span>
      </span>
      <span className="bt-diff__code">{line.text.length ? line.text : " "}</span>
    </div>
  );
}
