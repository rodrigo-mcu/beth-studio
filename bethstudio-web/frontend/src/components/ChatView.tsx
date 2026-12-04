import { memo, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { ArrowDown, MessageSquareDashed, Pencil, TerminalSquare } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { copyText } from "@/lib/clipboard";
import { openExternal } from "@/lib/links";
import { renderMarkdownSafe } from "@/lib/markdownSafe";
import { screenLooksLikePrompt } from "@/lib/msgQueue";
import { cn } from "@/lib/utils";
import {
  applyPoll,
  EMPTY_CHAT,
  needsTerminal,
  pollDelayMs,
  resendable,
  stateMessage,
  type ChatItem,
  type ChatMode,
  type ChatModel,
  type ChatPoll,
} from "@/lib/chat";
import { buildRows, decorateCode, followEnd, isNearBottom, type ChatRow, type Segment } from "@/lib/chatView";
import { CopyBtn } from "./ChatCopy";
import { ChatImageViewer } from "./ChatImageViewer";
import { extractUserImages, imageName, type ChatImage } from "@/lib/chatImages";
import { localFileURL } from "@/lib/localFile";
import { useChatWidth } from "@/lib/chatWidth";
import { ActionRun, Thinking } from "./ChatActions";
import { ChatComposer, type ComposerHandle } from "./ChatComposer";

// Chat do agente (chat_api.go) no estilo "Mensageiro com balões": a conversa do transcrito do
// Claude desenhada como mensagens (você à direita, o agente à esquerda). É outra visão do MESMO
// terminal: o que se digita aqui vai ao PTY como colar e Enter, igual ao celular. Só leitura do
// transcrito; pedidos de permissão e telas do agente ficam no terminal. Nada da conversa vai a log.

const PAGE = 80; // mensagens desenhadas de uma vez (o resto sob "Mostrar anteriores")
const AGENT = "Claude"; // o transcrito lido hoje é o do Claude Code

const reducedMotion = () => typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

function Markdown({ text, conn }: { text: string; conn: Connection }) {
  const html = useMemo(() => decorateCode(renderMarkdownSafe(text)), [text]);
  return (
    <div
      className="md-view bc-md"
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
        if (t.closest?.("[data-local-href]")) {
          e.preventDefault(); // o chat não abre arquivos do disco por link do agente
          return;
        }
        const remote = t.closest?.(".md-remote-img");
        if (remote) {
          e.preventDefault();
          const u = remote.getAttribute("data-href");
          if (u) void openExternal(conn, u);
        }
      }}
      dangerouslySetInnerHTML={{ __html: html }}
    />
  );
}

/** Posição da bolha dentro do grupo: os cantos que encostam na vizinha ficam retos. */
function join(segs: Segment[], i: number): string {
  const prev = segs[i - 1];
  const next = segs[i + 1];
  const top = !!prev && prev.kind !== "actions" && segs[i].kind !== "actions";
  const bot = !!next && next.kind !== "actions" && segs[i].kind !== "actions";
  return top && bot ? "mid" : top ? "bot" : bot ? "top" : "one";
}

/** Mesmo grupo de antes (os itens e blocos são os mesmos objetos): não redesenha. */
function sameRow(
  a: { row: Extract<ChatRow, { type: "group" }>; conn: Connection; onResend?: (t: string) => void },
  b: { row: Extract<ChatRow, { type: "group" }>; conn: Connection; onResend?: (t: string) => void },
): boolean {
  if (a.conn !== b.conn || !!a.onResend !== !!b.onResend) return false;
  const x = a.row;
  const y = b.row;
  if (x.key !== y.key || x.time !== y.time || x.side !== y.side || x.items.length !== y.items.length || x.segments.length !== y.segments.length) return false;
  if (x.items.some((it, i) => it !== y.items[i])) return false;
  return x.segments.every((s, i) => {
    const t = y.segments[i];
    if (s.kind !== t.kind || s.key !== t.key) return false;
    if (s.kind === "actions" && t.kind === "actions") return s.blocks.length === t.blocks.length && s.blocks.every((bl, j) => bl === t.blocks[j]);
    return (s as { text: string }).text === (t as { text: string }).text;
  });
}

function UserImages({ text }: { text: string }) {
  const paths = useMemo(() => extractUserImages(text), [text]);
  if (paths.length === 0) return null;
  return (
    <div className="bc-uimgs">
      {paths.map((p) => (
        <img key={p} className="bc-uimg" src={localFileURL(p)} alt={imageName(p)} title={p} data-bc-path={p} loading="lazy" />
      ))}
    </div>
  );
}

function Avatar() {
  return (
    <span className="bc-avatar" aria-hidden>
      C
    </span>
  );
}

const GroupView = memo(GroupViewInner, sameRow);
function GroupViewInner({ row, conn, onResend }: { row: Extract<ChatRow, { type: "group" }>; conn: Connection; onResend?: (t: string) => void }) {
  if (row.side === "user") {
    return (
      <div className="bc-grp" data-side="user">
        {row.items.map((it, i) => {
          const pos = row.items.length === 1 ? "one" : i === 0 ? "top" : i === row.items.length - 1 ? "bot" : "mid";
          return (
            <div key={it.id} className="bc-brow">
              <div className="bc-b" data-side="user" data-join={pos} title={it.ts ? new Date(it.ts).toLocaleString("pt-BR") : undefined}>
                <div className="bc-utext">{it.text}</div>
                <UserImages text={it.text ?? ""} />
                {!!it.images && <div className="bc-imgs">{it.images === 1 ? "1 imagem" : `${it.images} imagens`}</div>}
              </div>
              {!!it.text && <CopyBtn text={it.text} />}
              {onResend && resendable(it) && (
                <button
                  type="button"
                  className="bc-resend"
                  aria-label="Reenviar daqui"
                  title="Põe esta mensagem no campo para editar e enviar de novo, como mensagem nova (não volta a conversa)"
                  onClick={() => onResend(it.text ?? "")}
                >
                  <Pencil size={12} />
                </button>
              )}
            </div>
          );
        })}
        <div className="bc-meta">{row.time ? `Você · ${row.time}` : "Você"}</div>
      </div>
    );
  }
  return (
    <div className="bc-grp" data-side="agent">
      <div className="bc-who">
        <Avatar />
        <span>{AGENT}</span>
      </div>
      {row.segments.map((s, i) =>
        s.kind === "actions" ? (
          <ActionRun key={s.key} blocks={s.blocks} />
        ) : s.kind === "thinking" ? (
          <Thinking key={s.key} text={s.text} />
        ) : (
          <div key={s.key} className="bc-brow">
            <div className="bc-b" data-side="agent" data-join={join(row.segments, i)}>
              <Markdown text={s.text} conn={conn} />
            </div>
            <CopyBtn text={s.text} />
          </div>
        ),
      )}
      {row.time && <div className="bc-meta">{row.time}</div>}
    </div>
  );
}

function SepView({ it }: { it: ChatItem }) {
  return (
    <div className="bc-sep">
      <span className="bc-sep-line" />
      <details className="bc-sep-body">
        <summary>{it.text}</summary>
        {it.detail && <div className="bc-sep-detail">{it.detail}</div>}
      </details>
      <span className="bc-sep-line" />
    </div>
  );
}

export function ChatView({
  conn,
  pane,
  mode,
  waiting,
  readOnly,
  onShowTerminal,
  className,
  style,
}: {
  conn: Connection;
  pane: number;
  mode: ChatMode;
  /** o agente avisou que espera uma resposta (evento waiting) */
  waiting: boolean;
  readOnly: boolean;
  onShowTerminal: () => void;
  className?: string;
  style?: CSSProperties;
}) {
  const [model, setModel] = useState<ChatModel>(EMPTY_CHAT);
  const modelRef = useRef<ChatModel>(EMPTY_CHAT);
  const [screenPrompt, setScreenPrompt] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const listRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);
  const lastHeight = useRef(0);
  const lastTop = useRef(0); // scrollTop anterior: só a subida solta o fim
  const firstScroll = useRef(true);
  const [away, setAway] = useState(false);
  const awayBase = useRef(0);
  const composer = useRef<ComposerHandle>(null);
  const width = useChatWidth();
  const [viewer, setViewer] = useState<{ images: ChatImage[]; start: number } | null>(null);

  // consulta o servidor enquanto o chat está à vista; ao sair, o leitor é fechado
  useEffect(() => {
    let stop = false;
    let timer = 0;
    modelRef.current = EMPTY_CHAT;
    const tick = async () => {
      if (stop) return;
      const hidden = document.visibilityState === "hidden";
      if (!hidden) {
        const m = modelRef.current;
        try {
          const poll = await conn.api<ChatPoll>("/api/chat/poll", { pane, session: m.session, epoch: m.epoch, since: m.rev });
          if (stop) return;
          const next = applyPoll(modelRef.current, poll);
          if (next !== modelRef.current) {
            modelRef.current = next;
            setModel(next);
          }
        } catch {
          /* o próximo ciclo tenta de novo */
        }
      }
      timer = window.setTimeout(() => void tick(), pollDelayMs(modelRef.current, hidden));
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
      void conn.api("/api/chat/close", { pane }).catch(() => undefined);
    };
  }, [conn, pane]);

  // em "Chat" o teclado vai para o campo do chat
  useEffect(() => {
    if (mode === "chat" && !readOnly) composer.current?.focus();
  }, [mode, readOnly]);

  // pedido de permissão na tela: o chat não responde, avisa
  useEffect(() => {
    const t = window.setInterval(() => setScreenPrompt(screenLooksLikePrompt(conn.lastScreenText(pane))), 1200);
    return () => window.clearInterval(t);
  }, [conn, pane]);

  const items = model.items;
  // Janela de mensagens desenhadas. Seguindo o fim, são as últimas `shown`. Com a pessoa lendo mais acima,
  // o começo fica ancorado no mesmo item: a janela não desliza (tirar itens de cima fazia a rolagem pular).
  const anchorId = useRef<string | null>(null);
  const visible = useMemo(() => {
    const base = Math.max(0, items.length - shown);
    let start = base;
    if (!stickRef.current && anchorId.current) {
      const idx = items.findIndex((i) => i.id === anchorId.current);
      if (idx >= 0) start = Math.min(idx, base);
    }
    anchorId.current = items[start]?.id ?? null;
    return start > 0 ? items.slice(start) : items;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items, shown, away]);
  const rows = useMemo(() => buildRows(visible), [visible]);
  const phaseBusy = model.phase === "busy";
  const band = needsTerminal(waiting, screenPrompt);
  const typing = phaseBusy && !band;

  const toEnd = (smooth: boolean) => {
    const el = listRef.current;
    if (!el) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 2) return; // já está no fim: nada a fazer
    lastTop.current = Math.max(0, el.scrollTop); // a descida nossa não conta como "subiu"
    el.scrollTo({ top: el.scrollHeight, behavior: smooth && !reducedMotion() ? "smooth" : "auto" });
  };

  // fica no fim, a não ser que a pessoa tenha rolado para cima
  useEffect(() => {
    if (!stickRef.current) return;
    toEnd(false); // sem rolagem suave: ela brigava com a mão da pessoa a cada consulta
    if (items.length > 0) firstScroll.current = false;
  }, [model.rev, shown, typing, items.length, away]);

  const onScroll = () => {
    const el = listRef.current;
    if (!el) return;
    const near = isNearBottom(el.scrollHeight, el.scrollTop, el.clientHeight);
    // se o conteúdo encolheu, o navegador reduziu o scrollTop sozinho: isso não é a pessoa subindo
    const shrank = el.scrollHeight < lastHeight.current;
    const delta = shrank ? 0 : el.scrollTop - lastTop.current;
    lastTop.current = el.scrollTop;
    lastHeight.current = el.scrollHeight;
    const was = stickRef.current;
    const stick = followEnd(was, near, delta);
    if (was && !stick) awayBase.current = items.length;
    stickRef.current = stick;
    setAway(!stick && !near);
  };

  // imagens da conversa (miniaturas suas e imagens do agente), na ordem em que aparecem
  const openImageAt = (target: Element) => {
    const root = listRef.current;
    if (!root) return;
    const els = [...root.querySelectorAll<HTMLImageElement>(".bc-md img, .bc-uimg")];
    const idx = els.indexOf(target as HTMLImageElement);
    if (idx < 0) return;
    const images = els.map((el) => {
      const path = el.dataset.bcPath || el.getAttribute("title") || undefined;
      return { src: el.currentSrc || el.src, path, name: path ? imageName(path) : el.alt || "imagem" };
    });
    setViewer({ images, start: idx });
  };
  const onImgClick = (e: React.MouseEvent) => {
    const t = e.target as Element;
    if (t instanceof HTMLImageElement && t.closest(".bc-md, .bc-uimg")) openImageAt(t);
  };
  const onImgError = (e: React.SyntheticEvent) => {
    const t = e.target as Element;
    if (!(t instanceof HTMLImageElement) || !t.closest(".bc-md, .bc-uimg")) return;
    const span = document.createElement("span");
    span.className = "bc-img-missing";
    span.textContent = "imagem não encontrada";
    t.replaceWith(span);
  };

  const showOlder = () => {
    if (items.length > shown) {
      setShown((n) => n + PAGE);
      return;
    }
    conn
      .api<ChatPoll>("/api/chat/older", { pane })
      .then((poll) => {
        const next = applyPoll(modelRef.current, poll);
        modelRef.current = next;
        setModel(next);
        setShown((n) => n + PAGE);
      })
      .catch(() => undefined);
  };

  const lastDone = [...items].reverse().find((i) => i.kind === "assistant" && i.done);
  const announce = lastDone?.blocks?.find((b) => b.kind === "text")?.text?.slice(0, 160) ?? "";
  const lastRow = rows[rows.length - 1];
  const newCount = away ? Math.max(0, items.length - awayBase.current) : 0;
  const onResend = readOnly ? undefined : (t: string) => composer.current?.setText(t);

  return (
    <div className={cn("bc-root", className)} data-own-wheel style={style} data-chat-pane={pane} data-chat-mode={mode} data-width={mode === "chat" ? width : "comfort"} onContextMenu={(e) => e.stopPropagation()}>
      {band && (
        <div role="status" className="bc-band">
          <TerminalSquare size={15} aria-hidden />
          <span>O agente espera uma resposta no terminal.</span>
          <button type="button" onClick={onShowTerminal}>
            Abrir o terminal
          </button>
        </div>
      )}
      <div className="bc-scrollwrap">
        <div ref={listRef} role="log" aria-label="Conversa com o agente" tabIndex={0} className="bc-scroll" onScroll={onScroll} onClick={onImgClick} onErrorCapture={onImgError}>
          <div className="bc-col">
            {model.state !== "ok" && (
              <div className="bc-empty">
                <MessageSquareDashed size={22} aria-hidden />
                <p>{stateMessage(model.state)}</p>
              </div>
            )}
            {model.state === "ok" && model.switched && <div className="bc-note-center">O terminal começou outra sessão: esta é a conversa nova.</div>}
            {model.state === "ok" && (items.length > shown || model.hasOlder) && (
              <div className="bc-older">
                <button type="button" onClick={showOlder}>
                  Mostrar anteriores
                </button>
              </div>
            )}
            {model.state === "ok" && items.length === 0 && (
              <div className="bc-empty">
                <MessageSquareDashed size={22} aria-hidden />
                <p>Nenhuma mensagem ainda.</p>
              </div>
            )}
            {rows.map((r) =>
              r.type === "day" ? (
                <div key={r.key} className="bc-day">
                  <span>{r.label}</span>
                </div>
              ) : r.type === "sep" ? (
                <SepView key={r.key} it={r.item} />
              ) : (
                <GroupView key={r.key} row={r} conn={conn} onResend={onResend} />
              ),
            )}
            {typing && (
              <div className="bc-grp" data-side="agent">
                {!(lastRow && lastRow.type === "group" && lastRow.side === "agent") && (
                  <div className="bc-who">
                    <Avatar />
                    <span>{AGENT}</span>
                  </div>
                )}
                <div className="bc-brow">
                  <div className="bc-b bc-typing" data-side="agent" data-join="one" aria-hidden>
                    <span className="bc-dots">
                      <i />
                      <i />
                      <i />
                    </span>
                  </div>
                </div>
              </div>
            )}
          </div>
        </div>
        {away && (
          <button
            type="button"
            className="bc-pill"
            onClick={() => {
              stickRef.current = true;
              toEnd(true);
              setAway(false);
            }}
          >
            <ArrowDown size={13} aria-hidden />
            {newCount > 0 ? (newCount === 1 ? "1 nova mensagem" : `${newCount} novas mensagens`) : "Ir ao fim"}
          </button>
        )}
        <div className="sr-only" aria-live="polite">
          {announce}
        </div>
      </div>
      <ChatComposer
        ref={composer}
        conn={conn}
        pane={pane}
        readOnly={readOnly}
        busy={phaseBusy}
        agent={AGENT}
        onViewImages={(images, start) => setViewer({ images, start })}
        onSent={() => {
          stickRef.current = true;
          setAway(false);
        }}
      />
      {viewer && <ChatImageViewer conn={conn} images={viewer.images} start={viewer.start} onClose={() => setViewer(null)} />}
    </div>
  );
}
