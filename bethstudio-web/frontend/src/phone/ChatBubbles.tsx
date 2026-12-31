import { createContext, Fragment, memo, useContext, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { ArrowDown, Check, ChevronRight, Copy, MessageSquareDashed, TerminalSquare } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { renderMarkdownSafe } from "@/lib/markdownSafe";
import { FileCards, FilesProvider } from "./Files";
import { applyPoll, EMPTY_CHAT, needsTerminal, pollDelayMs, stateMessage, type ChatBlock, type ChatModel, type ChatPoll } from "@/lib/chat";
import { actionsSummary, buildRows, decorateCode, followEnd, isNearBottom, shortArg, toolKind, type ChatRow } from "@/lib/chatView";
import { extractUserImages, hideImageMarkdown } from "@/lib/chatImages";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { agentLabel } from "@/shared/agentNames";
import { phoneChatRoute } from "@/lib/phoneChat";
import { canSpeak } from "@/lib/deviceVoice";
import { ListenBubble } from "./Listen";
import { OutBubble, useOutbox } from "./OutStatus";
import { isLate, outbox, settle } from "./outbox";
import { pickedIn, ReplyIcon, ReplySheet, UserText, type ReplyTo } from "./ReplySheet";
import { addQuote, readReply, replyKeys, writeReply } from "@/lib/chatReply";
import { draftKey } from "@/lib/chatDraft";

// Chat do agente no celular: a mesma conversa do Studio (lib/chat.ts, lib/chatView.ts), desenhada
// para tela estreita. Só leitura: quem manda mensagem é o campo do celular (Composer), que também
// tem microfone e imagem. Toque no lugar de mouse: Copiar sempre visível, ações tocam para abrir.
// Nada da conversa vai a log.

const PAGE = 60;

function CopyButton({ text, label }: { text: string; label: string }) {
  const [ok, setOk] = useState(false);
  const t = useRef(0);
  useEffect(() => () => window.clearTimeout(t.current), []);
  return (
    <button
      type="button"
      className="pc-copy"
      aria-label={label}
      onClick={() => {
        void copyText(text).then((done) => {
          setOk(done);
          window.clearTimeout(t.current);
          t.current = window.setTimeout(() => setOk(false), 1400);
        });
      }}
    >
      {ok ? <Check size={14} /> : <Copy size={14} />}
    </button>
  );
}

const ReplyCtx = createContext<{ open: (to: ReplyTo) => void; started: Set<string> } | null>(null);

function ReplyButton({ id, text, ts }: { id: string; text: string; ts?: string }) {
  const ctx = useContext(ReplyCtx);
  const picked = useRef("");
  if (!ctx) return null;
  const started = ctx.started.has(id);
  return (
    <button
      type="button"
      className="pc-copy pc-reply"
      aria-label={started ? "Continuar a resposta" : "Responder"}
      onPointerDown={(e) => (picked.current = pickedIn(e.currentTarget))} // o toque pode desfazer a seleção
      onClick={(e) => ctx.open({ id, text, ts, picked: pickedIn(e.currentTarget) || picked.current || undefined })}
    >
      <ReplyIcon started={started} />
    </button>
  );
}

function Md({ text }: { text: string }) {
  const html = useMemo(() => decorateCode(renderMarkdownSafe(text)), [text]);
  return (
    <div
      className="pc-md"
      onClick={(e) => {
        const t = e.target as Element;
        const copy = t.closest?.("[data-bc-copy]");
        if (copy) {
          const code = copy.closest(".bc-code")?.querySelector("pre")?.textContent ?? "";
          void copyText(code).then((ok) => {
            copy.textContent = ok ? "Copiado" : "Falhou";
            window.setTimeout(() => (copy.textContent = "Copiar"), 1400);
          });
          return;
        }
        // links do agente para arquivos do PC: quem abre é o cartão embaixo do balão (Files.tsx)
        if (t.closest?.("[data-local-href]")) e.preventDefault();
      }}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}

function Actions({ blocks }: { blocks: ChatBlock[] }) {
  const [open, setOpen] = useState(false);
  const sum = actionsSummary(blocks);
  return (
    <div className="pc-actions" data-status={sum.status}>
      <button type="button" className="pc-chip" aria-expanded={open} onClick={() => setOpen(!open)}>
        <span className="pc-dot" aria-hidden />
        <span className="pc-chip__t">{sum.text}</span>
        <ChevronRight size={14} className={open ? "pc-chev pc-chev--open" : "pc-chev"} aria-hidden />
      </button>
      {open && (
        <ul className="pc-actlist">
          {blocks.map((b, i) => {
            const k = toolKind(b.tool);
            return (
              <li key={i}>
                <b>{b.tool || "ferramenta"}</b> {shortArg(k, b.brief)}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

function Note({ title, raw }: { title: string; raw: string }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="pc-note">
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
        {title}
      </button>
      {open && <pre>{raw.length > 4000 ? raw.slice(0, 4000) + "\n…" : raw}</pre>}
    </div>
  );
}

const Group = memo(function Group({ row, agent }: { row: Extract<ChatRow, { type: "group" }>; agent: string }) {
  if (row.side === "user") {
    return (
      <div className="pc-grp" data-side="user">
        {row.items.map((it) => {
          const paths = extractUserImages(it.text ?? "");
          const text = hideImageMarkdown(it.text ?? "", () => false);
          return (
            <div className="pc-brow" key={it.id}>
              <div className="pc-b" data-side="user">
                {text || paths.length === 0 ? <UserText text={text} /> : null}
                {paths.length > 0 && <div className="pc-imgs">{paths.length === 1 ? "1 imagem" : `${paths.length} imagens`}</div>}
                {!!it.images && <div className="pc-imgs">{it.images === 1 ? "1 imagem" : `${it.images} imagens`}</div>}
              </div>
              {!!it.text && <CopyButton text={it.text} label="Copiar mensagem" />}
            </div>
          );
        })}
        <div className="pc-meta">{row.time ? `Você · ${row.time}` : "Você"}</div>
      </div>
    );
  }
  return (
    <div className="pc-grp" data-side="agent">
      {row.segments.map((s) =>
        s.kind === "actions" ? (
          <Actions key={s.key} blocks={s.blocks} />
        ) : s.kind === "thinking" ? null : (
          <Fragment key={s.key}>
            <div className="pc-brow">
              <div className="pc-b" data-side="agent">
                <Md text={s.text} />
              </div>
              <div className="pc-side" data-short={(s.text.length < 60 && !s.text.includes("\n")) || undefined}>
                <ReplyButton id={s.key} text={s.text} ts={row.items.find((it) => s.key.startsWith(`${it.id}:`))?.ts} />
                <CopyButton text={s.text} label="Copiar resposta" />
              </div>
            </div>
            <FileCards text={s.text} />
          </Fragment>
        ),
      )}
      <div className="pc-meta">
        {row.time ? `${agent} · ${row.time}` : agent}
        {canSpeak() && row.segments.some((s) => s.kind === "text") && <ListenBubble id={row.key} segments={row.segments} />}
      </div>
    </div>
  );
});

interface Props {
  conn: Connection;
  pane: number;
  /** o agente avisou que espera uma resposta (precisa do terminal) */
  waiting: boolean;
  /** o pedido de permissão já está num cartão acima do campo (PermissionCard.tsx): sem o aviso */
  asking?: boolean;
  onShowTerminal: () => void;
  /** tamanho do texto dos balões (1 = padrão), do A−/A+ do menu "Texto e tema" */
  textScale?: number;
  /** pasta do terminal agora (OutMsg.cwd) */
  cwd?: string;
  /** "Editar" numa mensagem que não foi: volta para o campo */
  onEdit: (id: string) => void;
  /** a conversa na tela e a última mensagem dela; null = sem conversa legível */
  onSeen: (seen: { session: string; seq: number } | null) => void;
  /** Responder: entrega pela fila do campo e devolve o motivo quando não foi; ausente = sem o botão */
  onReply?: (text: string) => string | null;
}

export function ChatBubbles({ conn, pane, waiting, asking, onShowTerminal, textScale = 1, cwd, onEdit, onSeen, onReply }: Props) {
  const [model, setModel] = useState<ChatModel>(EMPTY_CHAT);
  const modelRef = useRef<ChatModel>(EMPTY_CHAT);
  const [shown, setShown] = useState(PAGE);
  const [away, setAway] = useState(false);
  const [screenPrompt, setScreenPrompt] = useState(false);
  const listRef = useRef<HTMLDivElement>(null);
  const stick = useRef(true);
  const lastTop = useRef(0);
  const polledAt = useRef(0);
  const [beat, setBeat] = useState(0);

  useEffect(() => {
    let stop = false;
    let timer = 0;
    modelRef.current = EMPTY_CHAT;
    setModel(EMPTY_CHAT);
    stick.current = true;
    const tick = async () => {
      if (stop) return;
      const hidden = document.visibilityState === "hidden";
      if (!hidden) {
        const m = modelRef.current;
        try {
          const poll = await conn.api<ChatPoll>(phoneChatRoute("poll"), { pane, session: m.session, epoch: m.epoch, since: m.rev });
          if (stop) return;
          if (poll.state === "ok") polledAt.current = Date.now();
          const next = applyPoll(modelRef.current, poll);
          if (next !== modelRef.current) {
            modelRef.current = next;
            setModel(next);
          }
        } catch {
          /* sem rede agora: o próximo ciclo tenta de novo */
        }
      }
      timer = window.setTimeout(() => void tick(), pollDelayMs(modelRef.current, hidden));
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
      void conn.api(phoneChatRoute("close"), { pane }).catch(() => undefined);
    };
  }, [conn, pane]);

  useEffect(() => {
    const id = window.setInterval(() => {
      setScreenPrompt(screenLooksLikePrompt(conn.lastScreenText(pane)));
    }, 1500);
    return () => window.clearInterval(id);
  }, [conn, pane]);

  const items = model.items;
  const agentName = agentLabel(model.agent || "claude")?.label ?? "Agente";

  // Envios deste celular que ainda não estão na conversa (outbox.ts). Conferidos no mesmo desenho
  // em que a mensagem de verdade chega: o balão provisório sai sem piscar e sem repetir.
  const sent = useOutbox(pane);
  const readable = model.state === "ok";
  const seen = useMemo(
    () => settle(sent, { session: model.session, items: model.items, queued: model.queued, hasOlder: model.hasOlder }, outbox.clock, Date.now()),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [sent, model, beat],
  );
  const pending = useMemo(() => {
    const gone = new Set(seen.gone.map((g) => g.id));
    // em agente sem conversa legível a mensagem entregue não vira conversa: não fica balão esperando
    return sent.filter((m) => !gone.has(m.id) && (m.chat || m.state !== "delivered"));
  }, [sent, seen]);
  useEffect(() => {
    if (readable) outbox.settled(pane, model.session, seen);
  }, [pane, readable, model.session, seen]);
  const waitingChat = readable && pending.some((m) => m.state === "delivered");
  useEffect(() => {
    if (!waitingChat) return;
    const t = window.setInterval(() => setBeat((n) => n + 1), 2000); // para o aviso de "não apareceu"
    return () => window.clearInterval(t);
  }, [waitingChat]);
  const lastSeq = items.length ? items[items.length - 1].seq : 0;
  const seenRef = useRef(onSeen);
  seenRef.current = onSeen;
  useEffect(() => {
    seenRef.current(readable ? { session: model.session, seq: lastSeq } : null);
  }, [readable, model.session, lastSeq]);
  useEffect(() => () => seenRef.current(null), []);
  // mandou uma mensagem: desce para ela, mesmo se estava lendo mais acima
  const newest = sent.length ? sent[sent.length - 1].id : "";
  const newestRef = useRef(newest);
  if (newestRef.current !== newest) {
    if (sent.length && sent[sent.length - 1].state === "sending") stick.current = true;
    newestRef.current = newest;
  }

  const visible = useMemo(() => (items.length > shown ? items.slice(items.length - shown) : items), [items, shown]);
  const rows = useMemo(() => buildRows(visible), [visible]);
  const typing = model.phase === "busy" && !needsTerminal(waiting, screenPrompt);

  // fica no fim enquanto a pessoa não subir; o teclado abrindo (área encolhe) também mantém o fim
  useEffect(() => {
    const el = listRef.current;
    if (el && stick.current) el.scrollTop = el.scrollHeight;
  }, [model.rev, shown, typing, items.length, pending]);
  useEffect(() => {
    const el = listRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      if (stick.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const onScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const near = isNearBottom(el.scrollHeight, el.scrollTop, el.clientHeight);
    const delta = el.scrollTop - lastTop.current;
    lastTop.current = el.scrollTop;
    stick.current = followEnd(stick.current, near, delta);
    setAway(!stick.current && !near);
  };

  const replyPrefix = `${draftKey(model.session, pane)}|`;
  const [reply, setReply] = useState<{ to: ReplyTo; key: string } | null>(null);
  const canReply = !!onReply;
  const replyEnv = useMemo(
    () =>
      canReply
        ? {
            started: replyKeys(localStorage, replyPrefix),
            open: (to: ReplyTo) => {
              const key = replyPrefix + to.id;
              const had = readReply(localStorage, key);
              // já havia resposta começada: o trecho novo entra embaixo dela
              if (had && to.picked) writeReply(localStorage, key, { ...had, text: addQuote(had.text, to.picked) }, Date.now());
              setReply({ to, key });
            },
          }
        : null,
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [canReply, replyPrefix, reply],
  );

  const older = () => {
    if (items.length > shown) {
      setShown((n) => n + PAGE);
      return;
    }
    conn
      .api<ChatPoll>(phoneChatRoute("older"), { pane })
      .then((poll) => {
        const next = applyPoll(modelRef.current, poll);
        modelRef.current = next;
        setModel(next);
        setShown((n) => n + PAGE);
      })
      .catch(() => undefined);
  };

  return (
    <div className="pc-root" style={{ "--chat-scale": textScale } as CSSProperties}>
      {!asking && needsTerminal(waiting, screenPrompt) && (
        <div role="status" className="pc-band">
          <TerminalSquare size={16} aria-hidden />
          <span>O agente espera uma resposta no terminal.</span>
          <button type="button" onClick={onShowTerminal}>
            Abrir
          </button>
        </div>
      )}
      <div ref={listRef} role="log" aria-label="Conversa com o agente" className="pc-scroll" onScroll={onScroll}>
        <div className="pc-col">
          {model.state !== "ok" && (
            <div className="pc-empty">
              <MessageSquareDashed size={24} aria-hidden />
              <p>{stateMessage(model.state, model.agent)}</p>
            </div>
          )}
          {model.state === "ok" && model.switched && <div className="pc-center">O terminal começou outra sessão: esta é a conversa nova.</div>}
          {model.state === "ok" && (items.length > shown || model.hasOlder) && (
            <div className="pc-older">
              <button type="button" onClick={older}>
                Mostrar anteriores
              </button>
            </div>
          )}
          {model.state === "ok" && items.length === 0 && pending.length === 0 && (
            <div className="pc-empty">
              <p>Nenhuma mensagem ainda.</p>
            </div>
          )}
          <ReplyCtx.Provider value={replyEnv}>
          <FilesProvider conn={conn} pane={pane} rev={model.rev}>
            {rows.map((r) =>
              r.type === "day" ? (
                <div key={r.key} className="pc-day">
                  <span>{r.label}</span>
                </div>
              ) : r.type === "sep" ? (
                <div key={r.key} className="pc-center">
                  {r.item.text}
                </div>
              ) : r.type === "note" ? (
                <Note key={r.key} title={r.note.title} raw={r.note.raw} />
              ) : (
                <Group key={r.key} row={r} agent={agentName} />
              ),
            )}
          </FilesProvider>
          </ReplyCtx.Provider>
          {typing && (
            <div className="pc-grp" data-side="agent" aria-hidden>
              <div className="pc-b pc-typing" data-side="agent">
                <i />
                <i />
                <i />
              </div>
            </div>
          )}
          {readable &&
            pending.map((m) => (
              <OutBubble
                key={m.id}
                conn={conn}
                m={m}
                queued={seen.queued.has(m.id)}
                late={!seen.queued.has(m.id) && isLate(m, polledAt.current)}
                cwd={cwd}
                onEdit={onEdit}
                onShowTerminal={onShowTerminal}
              />
            ))}
        </div>
      </div>
      {reply && onReply && <ReplySheet agent={agentName} conn={conn} pane={pane} to={reply.to} storeKey={reply.key} onSend={onReply} onClose={() => setReply(null)} />}
      {away && (
        <button
          type="button"
          className="p-live"
          onClick={() => {
            stick.current = true;
            const el = listRef.current;
            if (el) el.scrollTop = el.scrollHeight;
            setAway(false);
          }}
        >
          <ArrowDown size={16} />
          Ir ao fim
        </button>
      )}
    </div>
  );
}
