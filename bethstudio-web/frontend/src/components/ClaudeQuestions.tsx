import { useEffect, useRef, useState } from "react";
import { MessageCircleQuestion, Send, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { cn } from "@/lib/utils";
import { chatEnterDelayMs } from "@/lib/chat";
import { agentLooksWorking } from "@/lib/agents";
import {
  answeredCount,
  answersMessage,
  loadDone,
  questionsBadge,
  questionsKey,
  rememberDone,
  saveDone,
  visibleQuestions,
  type ChatQuestions,
  type ClaudeQuestion,
  type QuestionAnswers,
} from "@/lib/claudeQuestions";

// "Perguntas do Claude em painel" (claude_questions_api.go). Opcional, desligada por padrão:
// Configurações > Sessões e processos > Perguntas do Claude em painel.
// As perguntas vêm do transcrito da sessão (nunca da tela); o painel fica ao lado do terminal,
// não bloqueia nada, e "Responder" manda UMA mensagem com as respondidas.

const POLL_MS = 3000;

// Respostas já tratadas (respondidas ou dispensadas), comuns a todos os terminais desta janela.
let doneCache: Set<string> | null = null;
const doneListeners = new Set<() => void>();
function doneSet(): Set<string> {
  if (!doneCache) doneCache = loadDone();
  return doneCache;
}
function markDone(key: string) {
  doneCache = rememberDone(doneSet(), key);
  saveDone(doneCache);
  doneListeners.forEach((fn) => fn());
}

/** Consulta as perguntas da última resposta do Claude neste terminal enquanto `on`. */
export function useClaudeQuestions(conn: Connection, pane: number, on: boolean) {
  const [data, setData] = useState<ChatQuestions | null>(null);
  const [, setTick] = useState(0);

  useEffect(() => {
    const fn = () => setTick((n) => n + 1);
    doneListeners.add(fn);
    return () => {
      doneListeners.delete(fn);
    };
  }, []);

  useEffect(() => {
    if (!on) {
      setData(null);
      return;
    }
    let stop = false;
    const load = () => {
      if (document.visibilityState === "hidden") return;
      conn
        .api<ChatQuestions>("/api/chat/questions", { pane })
        .then((v) => !stop && setData((old) => (JSON.stringify(old) === JSON.stringify(v) ? old : v)))
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, POLL_MS);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn, pane, on]);

  const items = on ? visibleQuestions(data, doneSet()) : [];
  return { data, items, key: questionsKey(data) };
}

/** Selo discreto no cabeçalho do terminal: "3 perguntas". */
export function QuestionsChip({ count, open, onClick }: { count: number; open: boolean; onClick: () => void }) {
  return (
    <button
      className={cn(
        "flex shrink-0 items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-semibold ring-1",
        open ? "bg-accent/20 text-accent-text ring-accent/50" : "bg-accent/10 text-accent-text ring-accent/30 hover:bg-accent/20",
      )}
      title="O Claude deixou perguntas na última resposta: abrir o painel para responder"
      onClick={onClick}
    >
      <MessageCircleQuestion size={12} />
      {questionsBadge(count)}
    </button>
  );
}

export function QuestionsPanel({
  conn,
  pane,
  title,
  items,
  qkey,
  onClose,
  onSent,
}: {
  conn: Connection;
  pane: number;
  /** título do terminal (o spinner do Claude diz que ele trabalha) */
  title: string | undefined;
  items: ClaudeQuestion[];
  qkey: string;
  onClose: () => void;
  onSent: (msg: string) => void;
}) {
  const [answers, setAnswers] = useState<QuestionAnswers>({});
  const [note, setNote] = useState<{ text: string; err?: boolean } | null>(null);
  const [sending, setSending] = useState(false);
  const keyRef = useRef(qkey);

  // outra resposta do Claude: começa do zero
  useEffect(() => {
    if (keyRef.current !== qkey) {
      keyRef.current = qkey;
      setAnswers({});
      setNote(null);
    }
  }, [qkey]);

  const set = (i: number, v: string) => setAnswers((a) => ({ ...a, [i]: v }));
  const unset = (i: number) =>
    setAnswers((a) => {
      const next = { ...a };
      delete next[i];
      return next;
    });
  const n = answeredCount(items, answers);

  const dismiss = () => {
    markDone(qkey);
    onClose();
  };

  const send = async () => {
    const msg = answersMessage(items, answers);
    if (!msg || sending) return;
    const screen = conn.lastScreenText(pane);
    if (agentLooksWorking(title, screen)) {
      setNote({ text: "O Claude está trabalhando. Espere ele parar; nada foi enviado.", err: true });
      return;
    }
    setSending(true);
    try {
      // confere de novo no transcrito: o turno ainda está parado (pedido de permissão e menu
      // do Claude deixam o turno aberto) e as perguntas são as mesmas
      const fresh = await conn.api<ChatQuestions>("/api/chat/questions", { pane });
      if (fresh.phase !== "ready" || questionsKey(fresh) !== qkey) {
        setNote({ text: "A conversa andou desde que as perguntas apareceram. Nada foi enviado.", err: true });
        return;
      }
      if (!conn.paste(pane, msg)) {
        setNote({ text: "Sem conexão com o terminal. Nada foi enviado.", err: true });
        return;
      }
      // como o chat: o Enter vai depois de uma pausa, para o Claude separar a colagem
      window.setTimeout(() => conn.send(pane, "\r"), chatEnterDelayMs(msg));
      markDone(qkey);
      onSent(n === 1 ? "Resposta enviada ao Claude" : `${n} respostas enviadas ao Claude`);
      onClose();
    } catch (e) {
      setNote({ text: `Não deu para conferir a conversa: ${(e as Error).message}. Nada foi enviado.`, err: true });
    } finally {
      setSending(false);
    }
  };

  return (
    <div
      data-no-drag
      className="absolute bottom-3 right-3 top-2 z-30 flex w-[min(400px,75%)] flex-col rounded bg-bg-card/97 text-[12px] text-text-1 shadow-lg ring-1 ring-border"
      onKeyDown={(e) => e.stopPropagation()}
    >
      <div className="flex items-center gap-2 border-b border-border px-3 py-1.5">
        <MessageCircleQuestion size={13} className="text-accent-text" />
        <span className="font-semibold">Perguntas do Claude</span>
        <span className="text-text-3">{questionsBadge(items.length)}</span>
        <div className="flex-1" />
        <button className="rounded px-1.5 py-0.5 text-text-3 hover:bg-bg-hover hover:text-text-1" title="Dispensar estas perguntas (somem até a próxima resposta do Claude)" onClick={dismiss}>
          Dispensar
        </button>
        <button className="rounded p-0.5 text-text-3 hover:text-text-1" title="Fechar o painel (as perguntas continuam no selo)" onClick={onClose}>
          <X size={13} />
        </button>
      </div>
      <div className="min-h-0 flex-1 space-y-2 overflow-auto px-3 py-2">
        {items.map((q, i) => {
          const a = answers[i] ?? "";
          const skipped = a === "" && answers[i] !== undefined;
          return (
            <div key={i} className={cn("rounded bg-bg-term px-2 py-1.5 ring-1 ring-border", skipped && "opacity-60")}>
              {q.context && <div className="mb-0.5 truncate text-[11px] text-text-3" title={q.context}>{q.context}</div>}
              <div className="flex gap-1.5">
                <span className="shrink-0 text-text-3">{i + 1}.</span>
                <span className="min-w-0 flex-1 whitespace-pre-wrap break-words">{q.text}</span>
              </div>
              {q.options && q.options.length > 0 && (
                <div className="mt-1.5 flex flex-wrap gap-1">
                  {q.options.map((o) => (
                    <button
                      key={o}
                      className={cn(
                        "max-w-full truncate rounded px-2 py-0.5 ring-1",
                        a === o ? "bg-accent text-white ring-accent" : "bg-bg-panel text-text-1 ring-border hover:ring-accent",
                      )}
                      title={o}
                      onClick={() => (a === o ? unset(i) : set(i, o))}
                    >
                      {o}
                    </button>
                  ))}
                </div>
              )}
              <div className="mt-1.5 flex items-center gap-1">
                <input
                  className="min-w-0 flex-1 rounded bg-bg-panel px-2 py-1 text-text-1 outline-none ring-1 ring-border focus:ring-accent"
                  placeholder={q.options?.length ? "Ou escreva a resposta" : "Sua resposta"}
                  value={q.options?.includes(a) ? "" : a}
                  onChange={(e) => set(i, e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.nativeEvent.isComposing && (e.ctrlKey || e.metaKey)) {
                      e.preventDefault();
                      void send();
                    }
                  }}
                />
                <button
                  className="shrink-0 rounded px-1.5 py-1 text-text-3 hover:bg-bg-hover hover:text-text-1"
                  title="Pular: esta pergunta não vai na resposta"
                  onClick={() => set(i, "")}
                >
                  Pular
                </button>
              </div>
            </div>
          );
        })}
      </div>
      <div className="flex items-center gap-2 border-t border-border px-3 py-1.5">
        {note ? (
          <span className={cn("min-w-0 flex-1 text-[11px]", note.err ? "text-status-err" : "text-text-3")}>{note.text}</span>
        ) : (
          <span className="min-w-0 flex-1 text-[11px] text-text-3">
            {n === 0 ? "Escolha ou escreva ao menos uma resposta." : `Vai uma mensagem com ${n === 1 ? "1 resposta" : `${n} respostas`} (Ctrl+Enter).`}
          </span>
        )}
        <button
          className="flex shrink-0 items-center gap-1 rounded bg-accent px-2.5 py-1 font-semibold text-white hover:bg-accent-hover disabled:opacity-40"
          disabled={n === 0 || sending}
          onClick={() => void send()}
          title="Manda ao terminal uma mensagem só, com as perguntas respondidas"
        >
          <Send size={12} />
          Responder
        </button>
      </div>
    </div>
  );
}
