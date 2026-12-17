import { useEffect, useRef, useState } from "react";
import type { Connection } from "@/lib/connection";
import { chatEnterDelayMs } from "@/lib/chat";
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
  type QuestionAnswers,
} from "@/lib/claudeQuestions";

// "Perguntas do Claude em painel" no celular (claude_questions_api.go): a mesma lista do PC,
// acima do campo de mensagem. Só aparece com a opção ligada no Studio do PC (a rota responde
// "desligada" e nada é mostrado). Recolhida: um toque abre.

const ROUTE = "/api/phone/chat/questions";
const POLL_MS = 4000;

export function PhoneQuestions({ conn, paneId }: { conn: Connection; paneId: number }) {
  const [data, setData] = useState<ChatQuestions | null>(null);
  const [done, setDone] = useState(() => loadDone());
  const [open, setOpen] = useState(false);
  const [answers, setAnswers] = useState<QuestionAnswers>({});
  const [note, setNote] = useState<{ text: string; err?: boolean } | null>(null);
  const [sending, setSending] = useState(false);
  const key = questionsKey(data);
  const keyRef = useRef(key);

  useEffect(() => {
    let stop = false;
    let off = false;
    const load = () => {
      if (off || document.visibilityState === "hidden") return;
      conn
        .api<ChatQuestions>(ROUTE, { pane: paneId })
        .then((v) => {
          if (stop) return;
          if (v.state === "desligada") off = true; // opção desligada no PC: para de perguntar até reabrir o terminal
          setData((old) => (JSON.stringify(old) === JSON.stringify(v) ? old : v));
        })
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, POLL_MS);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn, paneId]);

  useEffect(() => {
    if (keyRef.current !== key) {
      keyRef.current = key;
      setAnswers({});
      setNote(null);
      setOpen(false);
    }
  }, [key]);

  const items = visibleQuestions(data, done);
  if (!items.length) return null;
  const n = answeredCount(items, answers);

  const finish = () => {
    const next = rememberDone(done, key);
    saveDone(next);
    setDone(next);
  };

  const send = async () => {
    const msg = answersMessage(items, answers);
    if (!msg || sending) return;
    setSending(true);
    try {
      const fresh = await conn.api<ChatQuestions>(ROUTE, { pane: paneId });
      if (fresh.phase !== "ready" || questionsKey(fresh) !== key) {
        setNote({ text: "A conversa andou (o Claude está trabalhando ou já respondeu). Nada foi enviado.", err: true });
        return;
      }
      if (!conn.paste(paneId, msg)) {
        setNote({ text: "Sem conexão com o PC. Nada foi enviado.", err: true });
        return;
      }
      window.setTimeout(() => conn.send(paneId, "\r"), chatEnterDelayMs(msg));
      navigator.vibrate?.(10);
      finish();
    } catch (e) {
      setNote({ text: `Não deu para conferir a conversa: ${(e as Error).message}. Nada foi enviado.`, err: true });
    } finally {
      setSending(false);
    }
  };

  return (
    <div className="p-review p-qs" role="group" aria-label="Perguntas do Claude">
      <div className="p-qs__head">
        <button type="button" className="p-link" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
          {open ? "▾" : "▸"} {questionsBadge(items.length)} do Claude
        </button>
        <button type="button" className="p-link p-qs__quiet" onClick={finish}>
          Dispensar
        </button>
      </div>
      {open && (
        <>
          {items.map((q, i) => {
            const a = answers[i] ?? "";
            return (
              <div key={i} className="p-qs__item">
                {q.context && <div className="p-qs__ctx">{q.context}</div>}
                <div className="p-qs__text">
                  {i + 1}. {q.text}
                </div>
                {q.options && q.options.length > 0 && (
                  <div className="p-chips p-chips--wrap">
                    {q.options.map((o) => (
                      <button
                        key={o}
                        type="button"
                        className="p-chip"
                        aria-pressed={a === o}
                        onClick={() =>
                          setAnswers((s) => {
                            const next = { ...s };
                            if (a === o) delete next[i];
                            else next[i] = o;
                            return next;
                          })
                        }
                      >
                        {o}
                      </button>
                    ))}
                  </div>
                )}
                <div className="p-qs__row">
                  <input
                    className="p-qs__input"
                    placeholder={q.options?.length ? "Ou escreva" : "Sua resposta"}
                    value={q.options?.includes(a) ? "" : a}
                    onChange={(e) => setAnswers((s) => ({ ...s, [i]: e.target.value }))}
                  />
                  <button type="button" className="p-link p-qs__quiet" onClick={() => setAnswers((s) => ({ ...s, [i]: "" }))}>
                    Pular
                  </button>
                </div>
              </div>
            );
          })}
          {note && <div className={note.err ? "p-qs__note p-qs__note--err" : "p-qs__note"}>{note.text}</div>}
          <div className="p-review__row">
            <button type="button" className="p-link p-link--touch" disabled={n === 0 || sending} onClick={() => void send()}>
              Responder{n > 0 ? ` (${n})` : ""}
            </button>
          </div>
        </>
      )}
    </div>
  );
}
