import { useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Loader2, Mic, Reply, Send, Square } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { composeReply, keepable, parseReply, plainQuote, planLine, planReply, quoteDraft, readReply, writeReply } from "@/lib/chatReply";
import { micMode } from "@/lib/phoneNative";
import { ReplyEditor, type ReplyEditorHandle } from "@/lib/ReplyEditor";
import { correctStreaming, correctTimeoutMs, transcribe } from "@/lib/voicePipeline";
import { speaker } from "@/lib/deviceVoice";
import { clock } from "./audio";
import { PhoneRecorder } from "./recorder";
import { runWithRetry } from "./retry";
import { clearTake, loadTake, saveTake } from "./takeStore";

// "Responder" no celular: tela cheia com a mensagem do agente citada, para responder embaixo de cada item ou
// só no final. A regra é a mesma do PC (lib/chatReply.ts); quem envia é o campo do celular (outbox.ts).

export interface ReplyTo {
  id: string;
  text: string;
  ts?: string;
  picked?: string;
}

/** O trecho selecionado dentro desta mensagem ("" = nada). */
export function pickedIn(button: Element): string {
  const sel = window.getSelection();
  const box = button.closest(".pc-brow");
  if (!sel || sel.isCollapsed || !box?.contains(sel.anchorNode) || !box.contains(sel.focusNode)) return "";
  return sel.toString().trim();
}

/** Texto da pessoa; o que saiu do Responder mostra a citação discreta em cima de cada resposta. */
export function UserText({ text }: { text: string }) {
  const r = useMemo(() => parseReply(text), [text]);
  if (!r) return <div className="pc-utext">{text}</div>;
  return (
    <>
      {r.parts.map((p, i) => (
        <div key={i} className="pc-rpart">
          {p.quote ? <div className="pc-rq">{plainQuote(p.quote)}</div> : i === 0 && <div className="pc-rq">{r.when ? `Resposta à mensagem das ${r.when}` : "Resposta à mensagem do agente"}</div>}
          <div className="pc-utext">{p.text}</div>
        </div>
      ))}
    </>
  );
}

interface VoiceView {
  settings: { privacy_ack: boolean; llm_enabled: boolean; prefix_enabled: boolean; prefix_text: string; correct_timeout_sec?: number };
}

type Talk = "idle" | "starting" | "recording" | "working";

/** Microfone da folha: o gravador do campo, com o texto entrando no cursor. Sem ele, o teclado do aparelho dita. */
function useTalk(conn: Connection, pane: number, onText: (text: string, notice: string | undefined) => void) {
  const [talk, setTalk] = useState<Talk>("idle");
  const [ms, setMs] = useState(0);
  const [problem, setProblem] = useState("");
  const [voice, setVoice] = useState<VoiceView["settings"] | null>(null);
  const [again, setAgain] = useState<{ blob: Blob; seconds: number } | null>(null);
  const rec = useRef<PhoneRecorder | null>(null);
  const ac = useRef<AbortController | null>(null);
  const kept = useRef(false); // um áudio do campo que ainda não virou texto: gravar aqui o apagaria
  const give = useRef(onText);
  give.current = onText;
  useEffect(() => {
    let off = false;
    conn.api<VoiceView>("/api/voice").then((v) => !off && setVoice(v.settings), () => undefined);
    void loadTake(pane).then((t) => {
      kept.current = !!t;
    });
    return () => {
      off = true;
      rec.current?.cancel();
      ac.current?.abort();
    };
  }, [conn, pane]);
  useEffect(() => {
    if (talk !== "recording") return;
    const t = window.setInterval(() => setMs(rec.current?.elapsedMs ?? 0), 250);
    return () => window.clearInterval(t);
  }, [talk]);

  const start = () => {
    setProblem("");
    setAgain(null);
    setMs(0);
    speaker.stop();
    const r = new PhoneRecorder(() => undefined); // dentro do toque: o iPhone só libera o áudio assim
    rec.current = r;
    setTalk("starting");
    r.start().then(
      () => rec.current === r && setTalk("recording"),
      (e: Error) => {
        if (rec.current !== r) return;
        rec.current = null;
        setTalk("idle");
        setProblem(e.message);
      },
    );
  };
  const write = async (blob: Blob, seconds: number) => {
    const c = new AbortController();
    ac.current = c;
    setTalk("working");
    setProblem("");
    try {
      const heard = (await runWithRetry(() => transcribe(conn, blob, { signal: c.signal, audioMs: seconds * 1000, pane }), { signal: c.signal })).text.trim();
      if (c.signal.aborted) return;
      setAgain(null);
      void clearTake(pane);
      if (!heard) return setProblem("Não reconheci fala nesse áudio.");
      let text = heard;
      if (voice?.llm_enabled) {
        try {
          text = (await correctStreaming(conn, heard, { signal: c.signal, timeoutMs: correctTimeoutMs(voice.correct_timeout_sec), pane })).text.trim() || heard;
        } catch {
          /* sem a correção fica o que foi ouvido */
        }
      }
      if (!c.signal.aborted) give.current(text, voice?.prefix_enabled === false ? undefined : voice?.prefix_text);
    } catch (e) {
      if (c.signal.aborted) return;
      setAgain({ blob, seconds });
      setProblem(`Não deu para transcrever: ${(e as Error).message}. O áudio está guardado.`);
    } finally {
      if (!c.signal.aborted) setTalk("idle");
    }
  };
  const stop = async () => {
    const r = rec.current;
    if (!r) return;
    rec.current = null;
    setTalk("working");
    const take = await r.stop();
    if (take.choice === "silent" || take.choice === "empty") {
      setTalk("idle");
      setProblem("O microfone não captou som. Tente de novo.");
      return;
    }
    await saveTake({ paneId: pane, blob: take.blob, seconds: take.seconds, savedAt: Date.now() }).catch(() => undefined);
    await write(take.blob, take.seconds);
  };
  const toggle = async () => {
    if (talk === "recording") return stop();
    if (talk !== "idle") return;
    if (!voice?.privacy_ack) return setProblem(voice ? "Use o microfone do campo do chat uma vez, para aceitar o envio do áudio, e volte aqui." : "Ainda carregando a voz do PC. Tente de novo em instantes.");
    if (kept.current) return setProblem("Há um áudio guardado no campo do chat que ainda não virou texto. Resolva ele primeiro.");
    start();
  };
  return { talk, ms, problem, again: again ? () => void write(again.blob, again.seconds) : null, toggle: () => void toggle() };
}

export function ReplySheet({
  agent,
  conn,
  pane,
  to,
  storeKey,
  onSend,
  onClose,
}: {
  agent: string;
  conn: Connection;
  pane: number;
  to: ReplyTo;
  storeKey: string;
  /** entrega à fila do celular; devolve o motivo quando não foi */
  onSend: (text: string) => string | null;
  onClose: () => void;
}) {
  const opened = useMemo(() => quoteDraft(to.picked ?? to.text), [to]);
  const [d, setD] = useState(() => readReply(localStorage, storeKey) ?? { text: opened });
  const [problem, setProblem] = useState("");
  const editor = useRef<ReplyEditorHandle>(null);
  const plan = useMemo(() => planReply(d.text, to.text), [d.text, to.text]);
  const hasMic = micMode() === "web";
  const mic = useTalk(conn, pane, (text, notice) => {
    if (notice) setD((v) => ({ ...v, notice }));
    editor.current?.dictate(text);
  });
  const recording = mic.talk === "recording" || mic.talk === "starting";

  const sent = useRef(false);
  const save = () => (sent.current ? true : writeReply(localStorage, storeKey, keepable(d.text, opened) ? d : null, Date.now()));
  const saveRef = useRef(save);
  saveRef.current = save;
  useEffect(() => {
    const t = window.setTimeout(() => saveRef.current(), 300);
    return () => window.clearTimeout(t);
  }, [d]);
  useEffect(() => {
    // o iPhone fecha a página em segundo plano sem avisar depois
    const flush = () => void saveRef.current();
    window.addEventListener("pagehide", flush);
    document.addEventListener("visibilitychange", flush);
    const back = document.querySelector<HTMLElement>(".p-col");
    back?.setAttribute("inert", "");
    return () => {
      window.removeEventListener("pagehide", flush);
      document.removeEventListener("visibilitychange", flush);
      back?.removeAttribute("inert");
      flush();
    };
  }, []);

  const close = () => {
    if (saveRef.current()) onClose();
    else setProblem("Não há espaço para guardar o que você escreveu. Envie ou copie o texto antes de fechar.");
  };
  const busy = mic.talk !== "idle";
  const send = () => {
    const text = composeReply(plan, { ts: to.ts, notice: d.notice });
    if (!text || busy) return;
    const why = onSend(text);
    if (why) return setProblem(why);
    sent.current = true;
    writeReply(localStorage, storeKey, null, Date.now());
    navigator.vibrate?.(10);
    onClose();
  };

  const bad = problem || mic.problem;
  return createPortal(
    <div className="pv rp-sheet" role="dialog" aria-modal="true" aria-label={`Responder ao ${agent}`} onKeyDown={(e) => e.key === "Escape" && close()}>
      <header className="rp-head">
        <button type="button" className="rp-cancel" onClick={close}>
          Cancelar
        </button>
        <span className="rp-title">Responder</span>
        <button type="button" className="rp-send" disabled={plan.mode === "empty" || busy} onClick={send}>
          <Send size={16} aria-hidden="true" />
          Enviar
        </button>
      </header>
      <ReplyEditor ref={editor} value={d.text} onChange={(text) => setD((v) => ({ ...v, text }))} onSend={send} />
      <footer className="rp-foot">
        <span className={bad ? "rp-says rp-says--err" : "rp-says"} role={bad ? "alert" : "status"}>
          {recording ? `Gravando ${clock(mic.ms)}` : mic.talk === "working" ? "Transcrevendo…" : bad || planLine(plan, d.text, opened)}
          {mic.again && mic.talk === "idle" && (
            <button type="button" className="p-link" onClick={mic.again}>
              Tentar de novo
            </button>
          )}
        </span>
        {hasMic && (
          <button
            type="button"
            className="rp-mic"
            data-on={recording || undefined}
            disabled={mic.talk === "working" || mic.talk === "starting"}
            aria-label={recording ? "Parar e transcrever" : "Ditar por voz"}
            onPointerDown={(e) => e.preventDefault()} // o cursor e o teclado ficam onde estão
            onClick={mic.toggle}
          >
            {mic.talk === "working" ? <Loader2 size={20} className="p-spin" /> : recording ? <Square size={16} fill="currentColor" /> : <Mic size={20} />}
          </button>
        )}
      </footer>
    </div>,
    document.querySelector(".p-app") ?? document.body,
  );
}

export function ReplyIcon({ started }: { started: boolean }) {
  return <Reply size={16} data-started={started || undefined} />;
}
