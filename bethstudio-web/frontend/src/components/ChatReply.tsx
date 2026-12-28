import { createContext, useContext, useEffect, useMemo, useRef, useState, type MutableRefObject } from "react";
import { createPortal } from "react-dom";
import { Mic, Reply } from "lucide-react";
import { CHAT_INSERT, parseInsert, SPEAK_REQUEST } from "@/lib/chatCompose";
import { composeReply, keepable, parseReply, plainQuote, planLine, planReply, quoteDraft, readReply, writeReply } from "@/lib/chatReply";
import { ReplyEditor, type ReplyEditorHandle } from "@/lib/ReplyEditor";
import { FloatingDialog } from "./settings/FloatingDialog";

// "Responder" no chat do PC: o botão de cada mensagem do agente, a janela móvel e como a resposta enviada
// aparece na conversa. A regra do que vai ao agente está em lib/chatReply.ts. Nada daqui vai a log.

export interface ReplyTo {
  id: string;
  /** a mensagem inteira, em markdown */
  text: string;
  ts?: string;
  /** só o trecho selecionado na tela */
  picked?: string;
}

export const ReplyCtx = createContext<{ open: (to: ReplyTo) => void; started: Set<string> } | null>(null);

/** O que está selecionado dentro desta mensagem ("" = nada, ou a seleção passa dela). */
function pickedIn(button: Element): string {
  const sel = window.getSelection();
  const box = button.closest(".bc-brow, .bc-say, .bc-turn, .mg-row");
  if (!sel || sel.isCollapsed || !box?.contains(sel.anchorNode) || !box.contains(sel.focusNode)) return "";
  return sel.toString().trim();
}

export function ReplyButton({ id, text, ts, className }: { id: string; text: string; ts?: string; className?: string }) {
  const ctx = useContext(ReplyCtx);
  if (!ctx) return null;
  const started = ctx.started.has(id);
  const label = started ? "Continuar a resposta" : "Responder";
  return (
    <button
      type="button"
      className={`bc-cbtn bc-reply ${className ?? ""}`}
      aria-label={label}
      title={started ? "Continuar a resposta que você começou" : "Responder: copia a mensagem, ou o trecho selecionado, para você responder embaixo de cada item"}
      data-state={started ? "started" : undefined}
      onMouseDown={(e) => e.preventDefault()} // não desfaz a seleção
      onClick={(e) => {
        e.stopPropagation();
        ctx.open({ id, text, ts, picked: pickedIn(e.currentTarget) || undefined });
      }}
    >
      <Reply size={13} />
    </button>
  );
}

/** Mensagem da pessoa; a que saiu do Responder mostra a citação discreta em cima de cada resposta. */
export function UserText({ text }: { text: string }) {
  const r = useMemo(() => parseReply(text), [text]);
  if (!r) return <div className="bc-utext">{text}</div>;
  return (
    <>
      {r.parts.map((p, i) => (
        <div key={i} className="bc-rpart">
          {p.quote ? (
            <div className="bc-rq" title={p.quote}>
              {plainQuote(p.quote)}
            </div>
          ) : (
            i === 0 && <div className="bc-rq">{r.when ? `Resposta à mensagem das ${r.when}` : "Resposta à mensagem do agente"}</div>
          )}
          <div className="bc-utext">{p.text}</div>
        </div>
      ))}
    </>
  );
}

export function ReplyDialog({
  to,
  agent,
  pane,
  storeKey,
  anchor,
  dictates,
  onSend,
  onClose,
}: {
  to: ReplyTo;
  agent: string;
  pane: number;
  storeKey: string;
  /** o chat: a janela abre dentro dele */
  anchor: () => DOMRect | undefined;
  /** true = o texto do Falar é desta janela; o campo do chat não o pega */
  dictates: MutableRefObject<boolean>;
  /** entrega ao agente; devolve o motivo quando não foi */
  onSend: (text: string) => Promise<string | null>;
  onClose: (kept: boolean) => void;
}) {
  const opened = useMemo(() => quoteDraft(to.picked ?? to.text), [to]);
  const [d, setD] = useState(() => readReply(localStorage, storeKey) ?? { text: opened });
  const [problem, setProblem] = useState("");
  const [sending, setSending] = useState(false);
  const now = useRef(d);
  now.current = d;
  const sent = useRef(false);
  const editor = useRef<ReplyEditorHandle>(null);
  const box = useRef<HTMLDivElement>(null);
  const plan = useMemo(() => planReply(d.text, to.text), [d.text, to.text]);
  const touched = keepable(d.text, opened);

  // o que foi escrito fica guardado nesta mensagem: fechar, trocar de aba ou recarregar não perde nada
  const save = () => (sent.current ? true : writeReply(localStorage, storeKey, keepable(now.current.text, opened) ? now.current : null, Date.now()));
  const saveRef = useRef(save);
  saveRef.current = save;
  useEffect(() => {
    const t = window.setTimeout(() => saveRef.current(), 300);
    return () => window.clearTimeout(t);
  }, [d]);
  useEffect(() => {
    const flush = () => void saveRef.current();
    window.addEventListener("pagehide", flush);
    return () => {
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, []);

  // Ditado: com o foco vindo desta janela, o texto do Falar entra aqui, e não no campo do chat.
  useEffect(() => {
    dictates.current = true;
    const focus = (e: FocusEvent) => {
      const t = e.target as Element | null;
      if (t && box.current?.contains(t)) dictates.current = true;
      else if (t?.closest?.("[data-chat-pane], .xterm")) dictates.current = false;
    };
    const take = (e: Event) => {
      const x = parseInsert((e as CustomEvent).detail);
      if (!x || x.pane !== pane || !dictates.current) return;
      e.preventDefault(); // diz ao Falar que o texto ficou aqui
      if (x.notice) setD((v) => ({ ...v, notice: x.notice }));
      editor.current?.dictate(x.body ?? x.text);
    };
    document.addEventListener("focusin", focus);
    window.addEventListener(CHAT_INSERT, take);
    return () => {
      document.removeEventListener("focusin", focus);
      window.removeEventListener(CHAT_INSERT, take);
      dictates.current = false;
    };
  }, [pane, dictates]);

  const close = () => {
    if (!saveRef.current()) {
      setProblem("Não há espaço para guardar o que você escreveu. Envie ou copie o texto antes de fechar.");
      return;
    }
    onClose(touched);
  };
  const send = async () => {
    const text = composeReply(plan, { ts: to.ts, notice: d.notice });
    if (!text || sending) return;
    setSending(true);
    setProblem("");
    const why = await onSend(text);
    setSending(false);
    if (why) return setProblem(why);
    sent.current = true;
    writeReply(localStorage, storeKey, null, Date.now());
    onClose(false);
  };

  return createPortal(
    // os eventos do portal sobem pela árvore do React até o chat, que tem os seus atalhos
    <div ref={box} onKeyDown={(e) => e.stopPropagation()} onClick={(e) => e.stopPropagation()}>
      <FloatingDialog
        title={`Responder ao ${agent}`}
        icon={<Reply size={15} aria-hidden className="text-accent-text" />}
        className="rp-dialog"
        onClose={close}
        place={(w, h) => {
          const r = anchor();
          if (!r) return { x: (window.innerWidth - w) / 2, y: 80 };
          return { x: r.left + (r.width - w) / 2, y: Math.max(r.top + 8, r.bottom - h - 24) };
        }}
      >
        <ReplyEditor ref={editor} value={d.text} onChange={(text) => setD((v) => ({ ...v, text }))} onSend={() => void send()} />
        {problem && (
          <div className="rp-problem" role="alert">
            {problem}
          </div>
        )}
        <div className="rp-foot">
          <button type="button" className="rp-mic" aria-label="Ditar por voz" title="Ditar por voz: o texto entra onde está o cursor" onClick={() => window.dispatchEvent(new CustomEvent(SPEAK_REQUEST, { detail: { pane } }))}>
            <Mic size={16} />
          </button>
          <span className="rp-says" role="status">
            {planLine(plan, d.text, opened)}
          </span>
          <button type="button" className="rp-btn" onClick={close}>
            Cancelar
          </button>
          <button type="button" className="rp-btn rp-btn--go" disabled={plan.mode === "empty" || sending} onClick={() => void send()}>
            Enviar <kbd>Ctrl+Enter</kbd>
          </button>
        </div>
      </FloatingDialog>
    </div>,
    document.body,
  );
}
