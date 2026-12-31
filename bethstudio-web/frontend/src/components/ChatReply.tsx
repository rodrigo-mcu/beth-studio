import { createContext, useContext, useEffect, useMemo, useRef, useState, type MutableRefObject } from "react";
import { createPortal } from "react-dom";
import { Reply } from "lucide-react";
import { CHAT_DICTATE, CHAT_INSERT, parseInsert, parseSpeakRequest } from "@/lib/chatCompose";
import type { Connection } from "@/lib/connection";
import { composeReply, keepable, parseReply, plainQuote, planLine, planReply, quoteDraft, readReply, writeReply } from "@/lib/chatReply";
import { ReplyEditor, type ReplyEditorHandle } from "@/lib/ReplyEditor";
import { DICT_SEND, DictationBar, MicButton, useDictation } from "./Dictation";
import { PathText } from "./ChatText";
import { FloatingDialog } from "./settings/FloatingDialog";

// "Responder" no chat do PC: o botão de cada mensagem do agente, a janela móvel e como a resposta enviada
// aparece na conversa. A regra do que vai ao agente está em lib/chatReply.ts. Nada daqui vai a log.

const REPLY_DICTATED = "bethstudio:reply-dictated"; // ditado que ficou pronto depois de a janela fechar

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
  if (!r)
    return (
      <div className="bc-utext">
        <PathText text={text} />
      </div>
    );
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
          <div className="bc-utext">
            <PathText text={p.text} />
          </div>
        </div>
      ))}
    </>
  );
}

export function ReplyDialog({
  conn,
  to,
  agent,
  pane,
  storeKey,
  anchor,
  dictates,
  onSend,
  onClose,
}: {
  conn: Connection;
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
  const [sendNow, setSendNow] = useState(false); // o ditado acabou de entrar no texto e é para enviar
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

  // ditado aqui mesmo (Dictation); a janela fechou no meio: o texto entra na resposta guardada desta mensagem
  const dict = useDictation(`r:${storeKey}`, setProblem);
  const field = {
    key: `r:${storeKey}`,
    willSend: dict.willSend,
    insert: (msg: string, body: string, notice: string, heard: boolean) => {
      const go = dict.takeSend();
      if (notice) setD((v) => ({ ...v, notice }));
      editor.current?.dictate(body || msg);
      if (go && heard) setSendNow(true);
      else if (go) setProblem("Nenhum som foi captado, então o texto não foi enviado. Confira antes de enviar.");
    },
    whenGone: (_msg: string, body: string, notice: string) => {
      // a mesma resposta já foi aberta de novo: o texto entra nela
      if (!window.dispatchEvent(new CustomEvent(REPLY_DICTATED, { cancelable: true, detail: { key: storeKey, body, notice } }))) return;
      const had = readReply(localStorage, storeKey) ?? { text: opened };
      writeReply(localStorage, storeKey, { ...had, ...(notice && { notice }), text: `${had.text.replace(/\s+$/u, "")}\n\n${body}` }, Date.now());
    },
  };
  const insertRef = useRef(field.insert);
  insertRef.current = field.insert;
  useEffect(() => {
    const f = (e: Event) => {
      const x = (e as CustomEvent<{ key: string; body: string; notice: string }>).detail;
      if (x.key !== storeKey) return;
      e.preventDefault();
      insertRef.current(x.body, x.body, x.notice, true);
    };
    window.addEventListener(REPLY_DICTATED, f);
    return () => window.removeEventListener(REPLY_DICTATED, f);
  }, [storeKey]);
  const dictToggle = useRef(dict.toggle);
  dictToggle.current = dict.toggle;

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
    const speak = (e: Event) => {
      if (parseSpeakRequest((e as CustomEvent).detail) !== pane || !dictates.current) return;
      e.preventDefault();
      dictToggle.current();
    };
    window.addEventListener(CHAT_DICTATE, speak);
    document.addEventListener("focusin", focus);
    window.addEventListener(CHAT_INSERT, take);
    return () => {
      window.removeEventListener(CHAT_DICTATE, speak);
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

  useEffect(() => {
    if (!sendNow) return;
    setSendNow(false);
    void send();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [sendNow]);
  /** Enviar e Ctrl+Enter: durante a gravação, terminam o ditado e enviam tudo junto. */
  const submit = () => {
    if (!dict.finish()) return void send();
    editor.current?.focus();
  };

  return createPortal(
    // os eventos do portal sobem pela árvore do React até o chat, que tem os seus atalhos
    <div
      ref={box}
      onKeyDownCapture={(e) => {
        if (e.key !== "Escape" || !dict.active) return;
        e.preventDefault();
        e.stopPropagation(); // desiste do ditado, sem fechar a janela
        dict.cancel();
      }}
      onKeyDown={(e) => e.stopPropagation()}
      onClick={(e) => e.stopPropagation()}
    >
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
        <ReplyEditor ref={editor} value={d.text} onChange={(text) => setD((v) => ({ ...v, text }))} onSend={submit} />
        {dict.on && (
          <div className="bd-in-reply">
            <DictationBar conn={conn} pane={pane} label={`Resposta ao ${agent}`} field={field} ctl={dict} onNote={setProblem} />
          </div>
        )}
        {problem && (
          <div className="rp-problem" role="alert">
            {problem}
          </div>
        )}
        <div className="rp-foot">
          <MicButton conn={conn} pane={pane} ctl={dict} size={16} className="rp-mic" onNote={setProblem} />
          <span className="rp-says" role="status">
            {planLine(plan, d.text, opened)}
          </span>
          <button type="button" className="rp-btn" onClick={close}>
            Cancelar
          </button>
          <button type="button" className="rp-btn rp-btn--go" title={dict.recording ? DICT_SEND : undefined} disabled={(plan.mode === "empty" && !dict.recording) || sending || dict.sending} onClick={submit}>
            Enviar <kbd>Ctrl+Enter</kbd>
          </button>
        </div>
      </FloatingDialog>
    </div>,
    document.body,
  );
}
