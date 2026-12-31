import { createContext, memo, startTransition, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { ArrowDown, ChevronRight, Download, Info, List, MessageSquareDashed, MoreHorizontal, Pencil, Search, TerminalSquare } from "lucide-react";
import type { Connection } from "@/lib/connection";
import { queueText, screenLooksLikePrompt, type QueuePaneView, type QueueView } from "@/lib/msgQueue";
import { cn } from "@/lib/utils";
import { PermissionAsk } from "./PermissionCard";
import { usePaneMenu } from "@/lib/permission";
import { ChatPending, lastSeq, sentJustNow, useChatPending } from "./ChatPending";
import { agentLabel } from "@/shared/agentNames";
import { useCstPanes } from "@/lib/claudeStudioHook";
import {
  applyPoll,
  EMPTY_CHAT,
  needsTerminal,
  pollDelayMs,
  resendable,
  stateMessage,
  type ChatBubble,
  type ChatItem,
  type ChatMode,
  type ChatModel,
  type ChatPoll,
  type ChatSteps,
  type ChatStyle,
} from "@/lib/chat";
import { drawFrom, FIRST_DRAW, MORE_DRAW, recallChat, rememberChat } from "@/lib/chatMemory";
import { fluidRows } from "@/lib/chatFluid";
import { marginRows, type NoteRow } from "@/lib/chatMargin";
import { askedAction, replyMeta } from "@/lib/chatClean";
import { diffReason } from "@/lib/chatFiles";
import { currentMessage, drawCount, stepMessage, userMessages } from "@/lib/chatIndex";
import { eventMatches, shortcutLabel, shortcutOf } from "@/lib/shortcut";
import { diffFolder } from "@/lib/worktree";
import { buildRows, followEnd, isNearBottom, type ChatRow, type Segment } from "@/lib/chatView";
import { chatToMarkdown, exportFileName } from "@/lib/chatExport";
import { findHits, shownFor, stepHit } from "@/lib/chatSearch";
import { useChatBubble, useChatSteps, useChatStyle, useContextWindow } from "@/lib/chatPrefs";
import { downloadText } from "./DbExportButtons";
import { SearchBar, SearchCtx, useSearchMarks } from "./ChatSearch";
import { CopyBtn } from "./ChatCopy";
import { ListenPane, ListenReply } from "./Listen";
import { ReplyButton, ReplyCtx, ReplyDialog, UserText, type ReplyTo } from "./ChatReply";
import { addQuote, readReply, replyKeys, writeReply } from "@/lib/chatReply";
import { draftKey } from "@/lib/chatDraft";
import { ChatImageViewer } from "./ChatImageViewer";
import { extractUserImages, hideImageMarkdown, imageName, type ChatImage } from "@/lib/chatImages";
import { chatImageTries, viewerList } from "@/lib/chatImagePaths";
import { fileTries } from "@/lib/chatFilePaths";
import { copyText } from "@/lib/clipboard";
import { mediaBookOf, type MediaInfo } from "@/lib/chatMediaSlots";
import { localFileURL, type PaneLinkCtx } from "@/lib/localFile";
import { useChatWidth } from "@/lib/chatWidth";
import { ActionRun, Thinking } from "./ChatActions";
import { Enter, FluidCtx, TurnView, type FluidEnv } from "./ChatFluid";
import { FilesCtx, type FilesEnv } from "./ChatFiles";
import { MediaProvider, UserMedia } from "./ChatMedia";
import { MarginRow, NoteButton, NoteText } from "./ChatMargin";
import { CleanAsk, CleanCtx, CleanHeader, CleanWait } from "./ChatClean";
import { ChatIndex } from "./ChatIndex";
import { KeepCtx, keptChoices } from "./ChatKeep";
import { FoldCtx, Foldable, ImagePathCtx, Markdown } from "./ChatText";
import { ChatComposer, type ComposerHandle, type ComposerQueue } from "./ChatComposer";

// Chat do agente (chat_api.go) no estilo "Mensageiro com balões": a conversa do transcrito do
// Claude desenhada como mensagens (você à direita, o agente à esquerda). É outra visão do MESMO
// terminal: o que se digita aqui vai ao PTY como colar e Enter, igual ao celular. Só leitura do
// transcrito; pedidos de permissão e telas do agente ficam no terminal. Nada da conversa vai a log.

const PAGE = 80; // mensagens desenhadas de uma vez (o resto sob "Mostrar anteriores")
const FLUID_PAGES = 4; // no Fluido os turnos prontos são uma linha e a resposta: cabem mais mensagens por vez
/** O nome do agente deste terminal nos balões. */
const AgentName = createContext("Claude");

const reducedMotion = () => typeof window !== "undefined" && !!window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;

/** Aviso injetado pelo Claude como turno de usuário: uma linha discreta; clicar mostra o texto original. */
function NoteView({ note }: { note: { title: string; raw: string } }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="bc-noterow">
      <button type="button" className="bc-noteline" aria-expanded={open} onClick={() => setOpen(!open)} title="Mostrar o texto original">
        <Info size={12} aria-hidden />
        <span>{note.title}</span>
        <ChevronRight size={11} className={cn("bc-chev", open && "bc-chev-open")} aria-hidden />
      </button>
      {open && <pre className="bc-noteraw">{note.raw.length > 8000 ? note.raw.slice(0, 8000) + "\n…" : note.raw}</pre>}
    </div>
  );
}

/** Estilo Margem: aviso que não provocou resposta, sozinho na margem. */
function LoneNote({ note }: { note: NoteRow["note"] }) {
  const [open, setOpen] = useState(false);
  return (
    <MarginRow kind="note" log={<NoteButton note={note} open={open} onToggle={() => setOpen(!open)} />}>
      {open && <NoteText raw={note.raw} />}
    </MarginRow>
  );
}
const PROMPT_FOLD = { lines: 6, linePx: 24, more: "Ver tudo" }; // 15px x 1,6 (o CSS do estilo Margem)
const CLEAN_FOLD = { lines: 12, linePx: 24, more: "Ver mais" }; // a linha do chatClean.css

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

type ImgState = "loading" | "ok" | "fail";

/**
 * Miniatura de uma imagem local da mensagem. Baixa pelo mesmo caminho do painel de arquivos (fetch com o token
 * do Studio + cookie) em vez de um <img src> solto, que dependia só do cookie; e tenta de novo algumas vezes,
 * porque a imagem colada pode ainda estar sendo gravada quando a mensagem aparece.
 */
function UserImage({ conn, path, onState }: { conn: Connection; path: string; onState: (p: string, s: ImgState) => void }) {
  const [url, setUrl] = useState<string | null>(null);
  const [why, setWhy] = useState("");
  useEffect(() => {
    let alive = true;
    let made: string | null = null;
    let timer = 0;
    const delays = [800, 2000, 4500];
    const attempt = (n: number) => {
      conn
        .getBlob(localFileURL(path))
        .then(({ blob }) => {
          if (!alive) return;
          made = URL.createObjectURL(blob);
          setUrl(made);
          onState(path, "ok");
        })
        .catch((e: unknown) => {
          if (!alive) return;
          if (n < delays.length) {
            timer = window.setTimeout(() => attempt(n + 1), delays[n]);
            return;
          }
          setWhy(e instanceof Error ? e.message : "");
          onState(path, "fail");
        });
    };
    onState(path, "loading");
    attempt(0);
    return () => {
      alive = false;
      window.clearTimeout(timer);
      if (made) URL.revokeObjectURL(made);
    };
  }, [conn, path, onState]);
  if (url) return <img className="bc-uimg" src={url} alt={imageName(path)} title={path} data-bc-path={path} />;
  if (why) return <span className="bc-img-missing" title={`${path}
${why}`}>imagem não encontrada</span>;
  return <span className="bc-uimg-ph" aria-hidden="true" />;
}

/** Texto do balão do usuário + miniaturas. O ![..](caminho) some do texto enquanto a miniatura existe; se o arquivo faltar, o texto volta. */
function UserBody({ conn, id, text }: { conn: Connection; id: string; text: string }) {
  const paths = useMemo(() => extractUserImages(text), [text]);
  const [st, setSt] = useState<Record<string, ImgState>>({});
  const onState = useCallback((p: string, v: ImgState) => setSt((o) => (o[p] === v ? o : { ...o, [p]: v })), []);
  const shown = useMemo(() => hideImageMarkdown(text, (p) => st[p] !== "fail"), [text, st]);
  return (
    <>
      {(shown || paths.length === 0) && (
        <Foldable segKey={id} text={shown}>
          <UserText text={shown} />
        </Foldable>
      )}
      {paths.length > 0 && (
        <div className="bc-uimgs">
          {paths.map((p) => (
            <UserImage key={p} conn={conn} path={p} onState={onState} />
          ))}
        </div>
      )}
      <UserMedia text={text} />
    </>
  );
}

const GroupView = memo(GroupViewInner, sameRow);
function GroupViewInner({ row, conn, onResend, bare }: { row: Extract<ChatRow, { type: "group" }>; conn: Connection; onResend?: (t: string) => void; /** sem "Você" e hora: já estão na margem */ bare?: boolean }) {
  const agentName = useContext(AgentName);
  if (row.side === "user") {
    return (
      <div className="bc-grp" data-side="user">
        {row.items.map((it, i) => {
          const pos = row.items.length === 1 ? "one" : i === 0 ? "top" : i === row.items.length - 1 ? "bot" : "mid";
          return (
            <div key={it.id} className="bc-brow">
              <div className="bc-b" data-side="user" data-join={pos} data-seg={it.id} title={it.ts ? new Date(it.ts).toLocaleString("pt-BR") : undefined}>
                <UserBody conn={conn} id={it.id} text={it.text ?? ""} />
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
        {!bare && <div className="bc-meta">{row.time ? `Você · ${row.time}` : "Você"}</div>}
      </div>
    );
  }
  return (
    <div className="bc-grp" data-side="agent">
      {row.segments.map((s, i) =>
        s.kind === "actions" ? (
          <ActionRun key={s.key} blocks={s.blocks} />
        ) : s.kind === "thinking" ? (
          <Thinking key={s.key} text={s.text} />
        ) : (
          <div key={s.key} className="bc-brow">
            <div className="bc-b" data-side="agent" data-join={join(row.segments, i)} data-seg={s.key}>
              <Foldable segKey={s.key} text={s.text}>
                <Markdown text={s.text} conn={conn} />
              </Foldable>
            </div>
            <CopyBtn text={s.text} />
            <ReplyButton id={s.key} text={s.text} ts={row.items.find((it) => s.key.startsWith(`${it.id}:`))?.ts} />
          </div>
        ),
      )}
      <div className="bc-meta">
        {row.time ? `${agentName} · ${row.time}` : agentName}
        <ListenReply id={row.key} segments={row.segments} className="bc-listen" />
      </div>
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

/** Como o chat acha e abre um arquivo no painel Mudanças. */
export interface ChatChanges {
  /** pasta do terminal, como este PC abre */
  folder: string;
  resolve: (path: string) => string | null;
  open: (path: string, folder: string) => void;
}

const READ_LINE = 1 / 3; // altura da tela em que se considera que a pessoa está lendo
const JUMP_TOP = 44; // folga acima da mensagem escolhida: a faixa do dia fica por cima

export function ChatView({
  conn,
  pane,
  mode,
  waiting,
  agent,
  session,
  title,
  readOnly,
  onShowTerminal,
  queue,
  changes,
  paths,
  onOpenFile,
  onOpenFolder,
  shortcuts,
  bubbleOverride,
  styleOverride,
  stepsOverride,
  className,
  style,
}: {
  conn: Connection;
  pane: number;
  mode: ChatMode;
  /** o agente avisou que espera uma resposta (evento waiting) */
  waiting: boolean;
  /** codex | opencode; ausente = Claude */
  agent?: string;
  /** a sessão que o Studio diz que o terminal mostra: com ela, a conversa guardada aparece na hora ao voltar à aba */
  session?: string;
  /** nome da conversa, se o agente ou a pessoa deu um (cabeçalho do estilo Limpo) */
  title?: string;
  readOnly: boolean;
  onShowTerminal: () => void;
  /** fila de mensagens (ligada e terminal com agente): ausente = Enter sempre envia */
  queue?: { view: QueuePaneView | undefined; onView: (v: QueueView) => void; onOpen: () => void };
  /** o painel Mudanças do Studio (estilo Fluido); ausente = a edição abre na própria conversa */
  changes?: ChatChanges;
  /** sistema e pasta do terminal: caminho de arquivo ou pasta citado na conversa abre com o clique */
  paths?: PaneLinkCtx;
  /** o visualizador e editor de arquivos do Studio, o mesmo do clique no terminal */
  onOpenFile?: (path: string) => void;
  /** o painel de arquivos do Studio, nesta pasta */
  onOpenFolder?: (path: string) => void;
  /** combinações escolhidas em Configurações > Atalhos */
  shortcuts?: Record<string, string>;
  /** só a página de conferência visual: força a cor dos balões */
  bubbleOverride?: ChatBubble;
  /** só a página de conferência visual: força o estilo do chat */
  styleOverride?: ChatStyle;
  stepsOverride?: ChatSteps;
  className?: string;
  style?: CSSProperties;
}) {
  const baseFold = useContext(FoldCtx);
  const [model, setModel] = useState<ChatModel>(() => recallChat(conn, pane, session, Date.now()) ?? EMPTY_CHAT);
  const modelRef = useRef<ChatModel>(model);
  const sessionRef = useRef(session);
  sessionRef.current = session;
  const agentId = model.state ? model.agent : (agent ?? "");
  const agentName = agentLabel(agentId || "claude")?.label ?? "Agente";
  const agentRef = useRef(agentName);
  agentRef.current = agentName;
  const [screenPrompt, setScreenPrompt] = useState(false);
  const [shown, setShown] = useState(PAGE);
  const [drawn, setDrawn] = useState(FIRST_DRAW); // quantas entraram na tela até agora (lib/chatMemory.ts)
  const listRef = useRef<HTMLDivElement>(null);
  const stickRef = useRef(true);
  const untouched = useRef(true);
  const lastHeight = useRef(0);
  const lastTop = useRef(0); // scrollTop anterior: só a subida solta o fim
  const firstScroll = useRef(true);
  const [away, setAway] = useState(false);
  const awayBase = useRef(0);
  const composer = useRef<ComposerHandle>(null);
  const width = useChatWidth();
  const [viewer, setViewer] = useState<{ images: ChatImage[]; start: number } | null>(null);
  const bubblePref = useChatBubble();
  const bubble = bubbleOverride ?? bubblePref;
  const stylePref = useChatStyle();
  const styleNow = styleOverride ?? stylePref;
  const margin = styleNow === "margin";
  const clean = styleNow === "clean";
  const fluid = styleNow === "fluid" || margin || clean; // a Margem e o Limpo são o Fluido com outra disposição
  const stepsPref = useChatSteps();
  const alwaysOpen = (stepsOverride ?? stepsPref) === "open";
  const ctxWindow = useContextWindow();
  const providerWindow = useCstPanes(conn)?.panes[String(pane)]?.context;
  const [menuOpen, setMenuOpen] = useState(false);
  const [flash, setFlash] = useState("");
  const [searchOpen, setSearchOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [qDeb, setQDeb] = useState("");
  const [cur, setCur] = useState(0);
  const searchInput = useRef<HTMLInputElement>(null);

  const polledAt = useRef(0);
  const pollNow = useRef<() => void>(() => undefined);

  // consulta o servidor enquanto o chat está à vista; ao sair, o leitor é fechado
  useEffect(() => {
    let stop = false;
    let timer = 0;
    let asking = false;
    const start = recallChat(conn, pane, sessionRef.current, Date.now()) ?? EMPTY_CHAT;
    let back = start !== EMPTY_CHAT; // mostrando a conversa guardada, ainda sem resposta do Studio
    modelRef.current = start;
    const tick = async () => {
      timer = 0;
      if (stop || asking) return;
      asking = true;
      const hidden = document.visibilityState === "hidden";
      if (!hidden) {
        const m = modelRef.current;
        try {
          const poll = await conn.api<ChatPoll>("/api/chat/poll", { pane, session: m.session, epoch: m.epoch, since: m.rev });
          if (stop) return;
          if (poll.state === "ok") polledAt.current = Date.now();
          const other = back && poll.state === "ok" && poll.session !== modelRef.current.session;
          const next = applyPoll(other ? EMPTY_CHAT : modelRef.current, poll);
          // o que chegou com a aba fora da tela não entra animado
          if (back && next.state === "ok") born.current = { epoch: next.epoch, seq: next.items[next.items.length - 1]?.seq ?? 0, seen: new Set() };
          back = false;
          if (next !== modelRef.current) {
            modelRef.current = next;
            setModel(next);
          }
        } catch {
          /* o próximo ciclo tenta de novo */
        }
      }
      asking = false;
      if (stop) return;
      timer = window.setTimeout(() => void tick(), pollDelayMs(modelRef.current, hidden, sentJustNow(pane)));
    };
    pollNow.current = () => {
      if (!timer) return; // já há uma leitura em andamento
      window.clearTimeout(timer);
      void tick();
    };
    void tick();
    return () => {
      stop = true;
      window.clearTimeout(timer);
      rememberChat(conn, pane, modelRef.current, Date.now());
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
  const limit = fluid && !alwaysOpen ? shown * FLUID_PAGES : shown;
  // Janela de mensagens desenhadas. Seguindo o fim, são as últimas `limit`. Com a pessoa lendo mais acima,
  // o começo fica ancorado no mesmo item: a janela não desliza (tirar itens de cima fazia a rolagem pular).
  const anchorId = useRef<string | null>(null);
  const visible = useMemo(() => {
    const base = drawFrom(items, drawn, Math.max(0, items.length - limit));
    let start = base;
    if (!stickRef.current && anchorId.current) {
      const idx = items.findIndex((i) => i.id === anchorId.current);
      if (idx >= 0) start = Math.min(idx, base);
    }
    anchorId.current = items[start]?.id ?? null;
    return start > 0 ? items.slice(start) : items;
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items, limit, away, drawn]);
  // a tela primeiro; o resto da conversa entra em seguida, um pedaço por vez, sem prender a página
  const partly = drawn !== Infinity && items.length > 0;
  const first = visible[0]?.id;
  useEffect(() => {
    if (!partly) return;
    const t = window.setTimeout(() => {
      const start = items.findIndex((i) => i.id === first);
      startTransition(() => setDrawn(start <= Math.max(0, items.length - limit) ? Infinity : items.length - start + MORE_DRAW));
    }, 40);
    return () => window.clearTimeout(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [partly, first, limit, items.length]);
  const phaseBusy = model.phase === "busy";
  const rows = useMemo(() => buildRows(visible), [visible]);
  const cut = visible.length < items.length || model.hasOlder;
  const turns = useMemo(() => (fluid ? fluidRows(rows, { busy: phaseBusy, cut }) : null), [fluid, rows, phaseBusy, cut]);
  const pages = useMemo(() => (margin && turns ? marginRows(turns) : null), [margin, turns]);
  const lastReply = useMemo(() => (clean && turns ? replyMeta(turns, model.usage) : null), [clean, turns, model.usage]);
  // Fluido: a entrada animada é só do que chega ao vivo (seq maior que o da primeira carga), uma vez por mensagem
  const born = useRef({ epoch: -1, seq: 0, seen: new Set<string>() });
  if (model.state === "ok" && born.current.epoch !== model.epoch) {
    born.current = { epoch: model.epoch, seq: items[items.length - 1]?.seq ?? 0, seen: new Set() };
  }
  const sent = useChatPending(pane, model, polledAt, queue?.view, paths?.paneCwd);
  for (const id of sent.arrived) born.current.seen.add(id); // já estava na tela como envio: entra sem animação
  const leaveEnd = () => {
    if (stickRef.current) awayBase.current = modelRef.current.items.length;
    stickRef.current = false;
  };
  const fluidEnv = useMemo<FluidEnv>(
    () => ({
      isNew: (id, key) => !born.current.seen.has(key) && (modelRef.current.items.find((i) => i.id === id)?.seq ?? 0) > born.current.seq,
      shown: (key) => void born.current.seen.add(key),
      following: () => stickRef.current,
      revealed: () => {
        leaveEnd(); // quem abriu os passos vai ler: não puxa para o fim
        window.setTimeout(() => {
          const el = listRef.current;
          if (!el || stickRef.current) return;
          const near = isNearBottom(el.scrollHeight, el.scrollTop, el.clientHeight);
          stickRef.current = near;
          setAway(!near);
        }, 260);
      },
    }),
    [],
  );
  const { paneKind, paneWsl, paneDistro, paneCwd } = paths ?? {};
  const hasPaths = !!paths;
  const imagePaths = useMemo<PaneLinkCtx | null>(() => (hasPaths ? { paneKind, paneWsl, paneDistro, paneCwd } : null), [hasPaths, paneKind, paneWsl, paneDistro, paneCwd]);
  const changesRef = useRef(changes);
  changesRef.current = changes;
  const lastOpen = useRef(0);
  const filesEnv = useMemo<FilesEnv>(
    () => ({
      folder: changes?.folder ?? "",
      resolve: (path) => changesRef.current?.resolve(path) ?? null,
      // pergunta ao git antes: o painel nunca abre vazio nem com erro
      open: async (path) => {
        const mine = ++lastOpen.current;
        const r = await conn.api<{ root: string; binary: boolean; patch: string }>("/api/worktree/diff", { path });
        if (!r.binary && !r.patch) return diffReason(null);
        const to = changesRef.current;
        if (mine === lastOpen.current) to?.open(path, diffFolder(to.folder, r.root)); // dois cliques seguidos: vale o último
        return null;
      },
      revealed: fluidEnv.revealed,
    }),
    [conn, changes?.folder, fluidEnv],
  );
  const hits = useMemo(() => (searchOpen ? findHits(items, qDeb) : []), [searchOpen, items, qDeb]);
  const active = searchOpen && hits.length > 0 ? hits[Math.min(cur, hits.length - 1)] : null;
  const searchState = useMemo(() => ({ query: searchOpen ? qDeb : "", active }), [searchOpen, qDeb, active]);
  useEffect(() => {
    const t = window.setTimeout(() => setQDeb(query), 150);
    return () => window.clearTimeout(t);
  }, [query]);
  useEffect(() => setCur(0), [qDeb]);
  // o resultado ativo precisa estar na janela de mensagens desenhadas; parar de seguir o fim não quebra a rolagem
  useEffect(() => {
    if (!active) return;
    untouched.current = false;
    stickRef.current = false;
    setShown((n) => shownFor(items, active.itemId, n));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active?.itemId, active?.key, active?.ordinal]);
  useSearchMarks(listRef, searchOpen, qDeb, active, rows);
  const openSearch = () => {
    setDrawn(Infinity);
    setSearchOpen(true);
    setMenuOpen(false);
    setIndexOpen(false);
    window.setTimeout(() => {
      searchInput.current?.focus();
      searchInput.current?.select();
    }, 0);
  };
  const closeSearch = () => {
    setSearchOpen(false);
    setQuery("");
    setQDeb("");
    composer.current?.focus();
  };
  const exportMd = () => {
    setMenuOpen(false);
    const now = new Date();
    downloadText(exportFileName(now), chatToMarkdown(modelRef.current.items, { agent: agentRef.current, now, hasOlder: modelRef.current.hasOlder }), "text/markdown;charset=utf-8");
    setFlash("Conversa exportada: veja o download");
    window.setTimeout(() => setFlash(""), 3500);
  };
  // ---- suas mensagens: índice e atalhos (Fluido) ----
  const [indexOpen, setIndexOpen] = useState(false);
  const [indexAt, setIndexAt] = useState(-1);
  const backTo = useRef<HTMLElement | null>(null); // quem tinha o foco antes de o índice abrir
  const pinned = useRef<string | null>(null); // a escolhida, até a pessoa rolar
  const own = useMemo(() => (fluid && indexOpen ? userMessages(items) : []), [fluid, indexOpen, items]);
  const drawnOwn = () => {
    const list = listRef.current;
    if (!list) return [];
    const y0 = list.getBoundingClientRect().top;
    return [...list.querySelectorAll<HTMLElement>('.bc-b[data-side="user"][data-seg]')].map((el) => ({ id: el.dataset.seg ?? "", top: el.getBoundingClientRect().top - y0, el }));
  };
  const whereIn = (msgs: { id: string; text: string; time: string; day: string }[]) => {
    const el = listRef.current;
    const drawn = drawnOwn();
    const at = el ? currentMessage(msgs, drawn, { line: el.clientHeight * READ_LINE, atEnd: el.scrollHeight - el.scrollTop - el.clientHeight < 4, pinned: pinned.current }) : -1;
    return { at, top: drawn.find((d) => d.id === msgs[at]?.id)?.top };
  };
  const jumpTo = (id: string) => {
    setDrawn(Infinity);
    leaveEnd();
    untouched.current = false;
    pinned.current = id;
    setShown((n) => drawCount(modelRef.current.items, id, n, alwaysOpen ? 1 : FLUID_PAGES));
    let tries = 0;
    const place = () => {
      const list = listRef.current;
      const hit = drawnOwn().find((d) => d.id === id);
      if (!list || pinned.current !== id) return;
      if (!hit) {
        if (tries++ < 20) requestAnimationFrame(place); // ainda não foi desenhada
        return;
      }
      list.scrollTop += hit.top - JUMP_TOP;
      if (tries >= 100) return;
      tries = 100; // mais uma passada: o que foi desenhado acima pode ter mudado de altura
      requestAnimationFrame(place);
      hit.el.setAttribute("data-jump", "");
      window.setTimeout(() => hit.el.removeAttribute("data-jump"), 1400);
    };
    requestAnimationFrame(place);
  };
  const say = (text: string) => {
    setFlash(text);
    window.setTimeout(() => setFlash((f) => (f === text ? "" : f)), 3500);
  };
  const stepOwn = (dir: 1 | -1) => {
    const msgs = userMessages(items);
    const { at, top } = whereIn(msgs);
    const to = stepMessage(msgs.length, at, dir, pinned.current === null && top !== undefined && top < 0);
    if (typeof to === "number") jumpTo(msgs[to].id);
    else if (to === "end") {
      pinned.current = null;
      stickRef.current = true;
      setAway(false);
      toEnd(false);
    } else if (to === "start") {
      jumpTo(msgs[0].id);
      say(modelRef.current.hasOlder ? "Primeira mensagem carregada. O índice carrega mais." : "Esta é a sua primeira mensagem.");
    }
  };
  const openIndex = () => {
    if (indexOpen) return closeIndex(true);
    backTo.current = document.activeElement as HTMLElement | null;
    setMenuOpen(false);
    setIndexAt(whereIn(userMessages(items)).at);
    setIndexOpen(true);
  };
  const closeIndex = (restore: boolean) => {
    setIndexOpen(false);
    if (restore && backTo.current?.isConnected) backTo.current.focus({ preventScroll: true });
  };
  // chegou ou saiu mensagem com o índice aberto: o ponto atual é refeito
  useEffect(() => {
    if (indexOpen) setIndexAt(whereIn(own).at);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [indexOpen, own]);
  useEffect(() => {
    if (!fluid) setIndexOpen(false);
    pinned.current = null;
  }, [fluid, pane, model.session]);
  const loadOlder = () =>
    conn.api<ChatPoll>("/api/chat/older", { pane }).then((poll) => {
      const next = applyPoll(modelRef.current, poll);
      modelRef.current = next;
      setModel(next);
    });
  const prevKey = shortcutOf(shortcuts, "chat_prev_message");
  const nextKey = shortcutOf(shortcuts, "chat_next_message");
  const ownStep = (e: React.KeyboardEvent): 1 | -1 | null => (!fluid || e.nativeEvent.isComposing ? null : eventMatches(e.nativeEvent, prevKey) ? -1 : eventMatches(e.nativeEvent, nextKey) ? 1 : null);

  const onRootKey = (e: React.KeyboardEvent) => {
    const dir = ownStep(e);
    if (dir !== null && !searchOpen) {
      e.preventDefault();
      e.stopPropagation();
      if (indexOpen) closeIndex(true);
      stepOwn(dir);
      return;
    }
    if ((e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "f") {
      e.preventDefault();
      e.stopPropagation();
      openSearch();
    }
  };
  const composerQueue: ComposerQueue | undefined = queue
    ? {
        count: queue.view?.items.length ?? 0,
        add: (text) => conn.api<QueueView>("/api/msgqueue/add", { pane, text: queueText(text) }).then(queue.onView),
        open: queue.onOpen,
      }
    : undefined;
  const band = needsTerminal(waiting, screenPrompt);
  const paneMenu = usePaneMenu(conn, pane, band && !readOnly);
  const typing = phaseBusy && !band;
  const cleanEnv = useMemo(() => (clean ? { waiting: band } : null), [clean, band]);
  // no Fluido a ação em curso já pulsa na linha dela: os três pontos ficam para quando não há nenhuma
  const acting = fluid && !!items[items.length - 1]?.blocks?.some((b) => b.pending);

  const toEnd = (smooth: boolean) => {
    const el = listRef.current;
    if (!el) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 2) return; // já está no fim: nada a fazer
    lastTop.current = Math.max(0, el.scrollTop); // a descida nossa não conta como "subiu"
    el.scrollTo({ top: el.scrollHeight, behavior: smooth && !reducedMotion() ? "smooth" : "auto" });
  };

  // fica no fim, a não ser que a pessoa tenha rolado para cima; antes de pintar, senão aparecia um quadro no começo da conversa
  useLayoutEffect(() => {
    if (!stickRef.current) return;
    toEnd(false); // sem rolagem suave: ela brigava com a mão da pessoa a cada consulta
    if (items.length > 0) firstScroll.current = false;
  }, [model.rev, shown, drawn, typing, items.length, away, sent.pending, sent.others, queue?.view]);
  // a primeira parte não encheu a tela (respostas curtas): completa já, para nada se mexer depois
  useLayoutEffect(() => {
    const el = listRef.current;
    if (partly && el && el.clientHeight > 0 && el.scrollHeight <= el.clientHeight * 1.5) setDrawn(Infinity);
  }, [partly, first]);

  // Fluido: imagem que carrega depois da mensagem também empurra o fim (na busca, quem manda é o resultado). Se a altura mudou por um clique da
  // pessoa (abrir uma ação), não mexe: ela está lendo ali.
  // Nos primeiros segundos, enquanto ninguém tocou na lista, ela fica no fim: o ajuste do próprio navegador não conta como "subiu".
  const touched = useRef(-Infinity);
  useEffect(() => {
    untouched.current = true;
    const t = window.setTimeout(() => (untouched.current = false), 10_000);
    return () => window.clearTimeout(t);
  }, [pane]);
  useEffect(() => {
    const list = listRef.current;
    const col = list?.firstElementChild;
    if (!fluid || searchOpen || !list || !col || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      if (untouched.current) stickRef.current = true;
      if (stickRef.current && performance.now() - touched.current > 500) toEnd(false);
    });
    ro.observe(col);
    ro.observe(list); // o campo que cresce encolhe a lista
    return () => ro.disconnect();
  }, [fluid, searchOpen]);
  const onTouch = () => {
    touched.current = performance.now();
    untouched.current = false;
    pinned.current = null;
  };
  const onListKey = (e: React.KeyboardEvent) => {
    if (ownStep(e) === null) onTouch(); // o atalho anterior/próxima não é rolagem à mão
  };
  const onWheel = () => {
    untouched.current = false;
    pinned.current = null;
  };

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
    if (indexOpen) setIndexAt(whereIn(own).at);
  };

  // imagens da conversa (miniaturas suas, imagens e caminhos de imagem do agente), na ordem em que aparecem
  const openImageAt = (target: Element) => {
    const root = listRef.current;
    if (!root) return;
    const all: ChatImage[] = [];
    let idx = -1;
    for (const el of root.querySelectorAll<HTMLElement>(".bc-md img, .bc-uimg, .bc-shot img, .bc-md [data-bc-img]")) {
      if (el instanceof HTMLImageElement) {
        const path = el.dataset.bcPath || el.getAttribute("title") || undefined;
        if (el === target) idx = all.length;
        all.push({ src: el.currentSrc || el.src, path, name: path ? imageName(path) : el.alt || "imagem" });
        continue;
      }
      const raw = decodeURIComponent(el.dataset.bcImg ?? "");
      const tries = imagePaths ? chatImageTries(raw, imagePaths) : [];
      if (tries.length === 0) continue; // a pasta do terminal mudou
      if (el === target) idx = all.length;
      const found = (imagePaths && mediaBookOf(conn, imagePaths)?.get(raw) as MediaInfo | undefined)?.path ?? tries[0]; // o mesmo da miniatura, para não repetir
      all.push({ tries, path: found, name: imageName(found) });
    }
    if (idx >= 0) setViewer(viewerList(all, idx));
  };
  // caminho citado: só agora alguém olha o disco. O Go acha o arquivo, confere e diz como abrir (chat_files.go)
  const going = useRef(false);
  const openCited = async (el: Element) => {
    const path = decodeURIComponent(el.getAttribute("data-bc-go") ?? "");
    const tries = imagePaths ? fileTries(path, imagePaths) : [];
    if (going.current) return;
    if (tries.length === 0) return say("Não sei em que pasta fica este caminho"); // a pasta do terminal mudou
    going.current = true;
    el.setAttribute("aria-busy", "true");
    const slow = window.setTimeout(() => say("Procurando o arquivo…"), 600); // o WSL às vezes demora
    try {
      const r = await conn.api<{ action: "preview" | "folder" | "open" | "reveal"; path: string }>("/api/chat/files/go", { tries });
      if (r.action === "preview") onOpenFile?.(r.path);
      else if (r.action === "folder") onOpenFolder?.(r.path);
      else if (r.action === "reveal") say("Não abro este tipo por clique. Mostrei na pasta.");
    } catch (e) {
      say(`${imageName(path)}: ${(e as Error).message || "não foi possível abrir"}`);
    } finally {
      window.clearTimeout(slow);
      going.current = false;
      el.removeAttribute("aria-busy");
    }
  };
  const copyCited = (button: Element) => {
    void copyText(decodeURIComponent(button.getAttribute("data-bc-cp") ?? "")).then((ok) => {
      if (!ok) return say("Não foi possível copiar o caminho");
      button.setAttribute("data-state", "ok");
      window.setTimeout(() => button.removeAttribute("data-state"), 1400);
    });
  };
  const onImgClick = (e: React.MouseEvent) => {
    const t = e.target as Element;
    const copy = t.closest("[data-bc-cp]");
    if (copy) return copyCited(copy);
    const file = t.closest("[data-bc-go]");
    if (file) return window.getSelection()?.isCollapsed === false ? undefined : void openCited(file); // selecionar o caminho não abre
    const shot = t.closest(".bc-shot");
    if (shot) {
      const img = shot.querySelector("img");
      return img ? openImageAt(img) : undefined; // ainda carregando
    }
    const see = t.closest(".bc-md [data-bc-see]")?.closest(".bc-slot")?.previousElementSibling; // o caminho, logo antes do botão
    if (see) return openImageAt(see);
    if (t instanceof HTMLImageElement && t.closest(".bc-md, .bc-uimg")) return openImageAt(t);
    const cited = t.closest(".bc-md [data-bc-img]");
    if (cited && window.getSelection()?.isCollapsed !== false) openImageAt(cited); // selecionar o caminho para copiar não abre
  };
  const onImgKey = (e: React.KeyboardEvent) => {
    const t = e.target as Element;
    if (e.repeat || viewer || !t.matches(".bc-md [data-bc-img], [data-bc-go]")) return;
    // Ctrl+C com o foco no caminho e nada selecionado: copia o caminho
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "c" && window.getSelection()?.isCollapsed !== false) {
      const next = t.nextElementSibling;
      const button = next?.matches(".bc-slot") ? next.nextElementSibling : next;
      if (!button?.matches("[data-bc-cp]")) return;
      e.preventDefault();
      return copyCited(button);
    }
    if (e.key !== "Enter") return;
    e.preventDefault();
    if (t.matches("[data-bc-go]")) void openCited(t);
    else openImageAt(t);
  };
  const onImgError = (e: React.SyntheticEvent) => {
    const t = e.target as Element;
    if (!(t instanceof HTMLImageElement) || !t.closest(".bc-md, .bc-uimg") || t.closest(".bc-shot")) return; // a miniatura do ChatMedia avisa sozinha
    const span = document.createElement("span");
    span.className = "bc-img-missing";
    span.textContent = "imagem não encontrada";
    t.replaceWith(span);
  };

  const showOlder = () => {
    setDrawn(Infinity);
    if (items.length > limit) {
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
  const newCount = away ? Math.max(0, items.length - awayBase.current) : 0;
  const onResend = readOnly ? undefined : (t: string) => composer.current?.setText(t);

  // ---- Responder: a janela da mensagem, e quais mensagens têm resposta começada ----
  const replyPrefix = `${draftKey(model.session, pane)}|`;
  const [reply, setReply] = useState<{ to: ReplyTo; key: string; n: number } | null>(null);
  const replyDictates = useRef(false);
  const [replyRev, setReplyRev] = useState(0);
  const replyEnv = useMemo(
    () =>
      readOnly
        ? null
        : {
            started: replyKeys(localStorage, replyPrefix),
            open: (to: ReplyTo) => {
              const key = replyPrefix + to.id;
              const had = readReply(localStorage, key);
              // já havia resposta começada: o trecho novo entra embaixo dela
              if (had && to.picked) writeReply(localStorage, key, { ...had, text: addQuote(had.text, to.picked) }, Date.now());
              setReply((r) => ({ to, key, n: (r?.n ?? 0) + 1 }));
            },
          },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [readOnly, replyPrefix, replyRev, reply?.key],
  );
  const closeReply = (kept: boolean) => {
    setReply(null);
    setReplyRev((n) => n + 1);
    if (kept) say("Resposta guardada: abra de novo em Responder, na mesma mensagem");
    composer.current?.focus();
  };

  const bandView = band && (
    <div role="status" className="bc-band">
      <TerminalSquare size={15} aria-hidden />
      <span>O agente espera uma resposta no terminal.</span>
      <button type="button" onClick={onShowTerminal}>
        Abrir o terminal
      </button>
    </div>
  );

  // pedido de permissão: o cartão com Permitir e Negar no lugar do aviso (PermissionCard.tsx)
  const askView = (
    <PermissionAsk
      conn={conn}
      pane={pane}
      menu={paneMenu}
      clean={clean}
      onShowTerminal={onShowTerminal}
      fallback={clean ? band && <CleanAsk asked={askedAction(items)} onShowTerminal={onShowTerminal} /> : bandView}
    />
  );

  const toolbar = model.state === "ok" && items.length > 0 && (
    <div className="bc-tbar">
      {flash && <span className="bc-flash" role="status">{flash}</span>}
      {fluid && (
        <button type="button" data-chat-index aria-label="Suas mensagens" aria-haspopup="dialog" aria-expanded={indexOpen} title={`Suas mensagens (${shortcutLabel(prevKey)} anterior, ${shortcutLabel(nextKey)} próxima)`} onClick={openIndex}>
          <List size={15} />
        </button>
      )}
      <button type="button" aria-label="Buscar na conversa" title="Buscar na conversa (Ctrl+F)" onClick={openSearch}>
        <Search size={14} />
      </button>
      <div className="bc-menuwrap">
        <button type="button" aria-label="Menu do chat" aria-haspopup="menu" aria-expanded={menuOpen} title="Mais" onClick={() => setMenuOpen(!menuOpen)}>
          <MoreHorizontal size={15} />
        </button>
        {menuOpen && (
          <div className="bc-menu" role="menu" onMouseLeave={() => setMenuOpen(false)}>
            <button type="button" role="menuitem" onClick={openSearch}>
              <Search size={13} aria-hidden /> Buscar na conversa <kbd>Ctrl+F</kbd>
            </button>
            <button type="button" role="menuitem" onClick={exportMd}>
              <Download size={13} aria-hidden /> Exportar para Markdown
            </button>
          </div>
        )}
      </div>
    </div>
  );

  return (
    <div className={cn("bc-root", className)} data-own-wheel style={style} data-chat-pane={pane} data-chat-mode={mode} data-bubble={bubble} data-style={fluid ? "fluid" : undefined} data-layout={margin ? "margin" : clean ? "clean" : undefined} data-width={mode === "chat" ? width : "comfort"} onContextMenu={(e) => e.stopPropagation()} onKeyDown={onRootKey}>
      {!margin && !clean && askView}
      {clean && (
        <CleanHeader title={title || `Conversa com ${agentName}`} agent={agentName} phase={band ? "waiting" : model.state !== "ok" ? null : phaseBusy ? "busy" : "ready"}>
          {toolbar}
        </CleanHeader>
      )}
      <div className="bc-scrollwrap">
        {searchOpen ? (
          <SearchBar inputRef={searchInput} query={query} onQuery={setQuery} cur={Math.min(cur, Math.max(0, hits.length - 1))} total={hits.length} partial={model.hasOlder} onStep={(d) => setCur((c) => stepHit(c, hits.length, d))} onClose={closeSearch} />
        ) : (
          !clean && toolbar
        )}
        {indexOpen && !searchOpen && (
          <ChatIndex
            msgs={own}
            current={indexAt}
            hasOlder={model.hasOlder}
            keys={`${shortcutLabel(prevKey)} e ${shortcutLabel(nextKey)}`}
            onPick={(id) => {
              closeIndex(true);
              jumpTo(id);
            }}
            onOlder={loadOlder}
            onClose={closeIndex}
          />
        )}
        <div ref={listRef} role="log" aria-label="Conversa com o agente" tabIndex={0} className="bc-scroll" onScroll={onScroll} onPointerDownCapture={onTouch} onClickCapture={onTouch} onKeyDownCapture={onListKey} onWheelCapture={onWheel} onClick={onImgClick} onKeyDown={onImgKey} onErrorCapture={onImgError}>
          <SearchCtx.Provider value={searchState}>
          <ReplyCtx.Provider value={replyEnv}>
          <ListenPane.Provider value={pane}>
          <ImagePathCtx.Provider value={imagePaths}>
          <MediaProvider conn={conn} paths={imagePaths} rev={items.length}>
          <KeepCtx.Provider value={fluid ? keptChoices : null}>
          <AgentName.Provider value={agentName}>
          <CleanCtx.Provider value={cleanEnv}>
          <FoldCtx.Provider value={clean ? CLEAN_FOLD : baseFold}>
          <div className="bc-col">
            {model.state !== "ok" && (
              <div className="bc-empty">
                <MessageSquareDashed size={22} aria-hidden />
                <p>{stateMessage(model.state, model.agent || agent)}</p>
              </div>
            )}
            {model.state === "ok" && model.switched && <div className="bc-note-center">O terminal começou outra sessão: esta é a conversa nova.</div>}
            {model.state === "ok" && (items.length > limit || model.hasOlder) && (
              <div className="bc-older">
                <button type="button" onClick={showOlder}>
                  Mostrar anteriores
                </button>
              </div>
            )}
            {model.state === "ok" && items.length === 0 && sent.pending.length === 0 && (
              <div className="bc-empty">
                <MessageSquareDashed size={22} aria-hidden />
                <p>Nenhuma mensagem ainda.</p>
              </div>
            )}
            {pages && (
              <FluidCtx.Provider value={fluidEnv}>
                <FilesCtx.Provider value={filesEnv}>
                {pages.map(({ row: r, notes }, i) =>
                  r.type === "turn" ? (
                    <TurnView key={r.key} row={r} conn={conn} last={i === pages.length - 1} always={alwaysOpen} notes={notes} />
                  ) : r.type === "group" ? (
                    <MarginRow key={r.key} kind="you" log={<><span className="sr-only">Você</span><span className="mg-time">{r.time}</span></>}>
                      <Enter id={r.key} itemId={r.key}>
                        <FoldCtx.Provider value={PROMPT_FOLD}>
                          <GroupView row={r} conn={conn} onResend={onResend} bare />
                        </FoldCtx.Provider>
                      </Enter>
                    </MarginRow>
                  ) : r.type === "day" ? (
                    <div key={r.key} className="mg-day">{r.label}</div>
                  ) : r.type === "sep" ? (
                    <SepView key={r.key} it={r.item} />
                  ) : (
                    <LoneNote key={r.key} note={r.note} />
                  ),
                )}
                </FilesCtx.Provider>
              </FluidCtx.Provider>
            )}
            {turns && !pages && (
              <FluidCtx.Provider value={fluidEnv}>
                <FilesCtx.Provider value={filesEnv}>
                {turns.map((r, i) =>
                  r.type === "turn" ? (
                    <TurnView key={r.key} row={r} conn={conn} last={i === turns.length - 1} always={alwaysOpen} meta={lastReply?.key === r.key ? lastReply.meta : undefined} />
                  ) : r.type === "group" ? (
                    <Enter key={r.key} id={r.key} itemId={r.key}>
                      <GroupView row={r} conn={conn} onResend={onResend} />
                    </Enter>
                  ) : r.type === "day" ? (
                    <div key={r.key} className="bc-day">
                      <span>{r.label}</span>
                    </div>
                  ) : r.type === "sep" ? (
                    <SepView key={r.key} it={r.item} />
                  ) : (
                    <NoteView key={r.key} note={r.note} />
                  ),
                )}
                </FilesCtx.Provider>
              </FluidCtx.Provider>
            )}
            {!turns && rows.map((r) =>
              r.type === "day" ? (
                <div key={r.key} className="bc-day">
                  <span>{r.label}</span>
                </div>
              ) : r.type === "sep" ? (
                <SepView key={r.key} it={r.item} />
              ) : r.type === "note" ? (
                <NoteView key={r.key} note={r.note} />
              ) : (
                <GroupView key={r.key} row={r} conn={conn} onResend={onResend} />
              ),
            )}
            {clean && typing && !acting && <CleanWait />}
            {!clean && typing && !acting && (
              <div className="bc-grp" data-side="agent">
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
            <ChatPending
              conn={conn}
              pane={pane}
              p={sent}
              agent={agentName}
              cwd={paths?.paneCwd}
              margin={margin}
              queue={queue}
              renderText={(id, text) => <UserBody conn={conn} id={id} text={text} />}
              onPutBack={(t) => composer.current?.putBack(t)}
              onSendAgain={(t) => void composer.current?.deliver(t).then((why) => why && composer.current?.putBack(t))}
              onShowTerminal={onShowTerminal}
            />
          </div>
          </FoldCtx.Provider>
          </CleanCtx.Provider>
          </AgentName.Provider>
          </KeepCtx.Provider>
          </MediaProvider>
          </ImagePathCtx.Provider>
          </ListenPane.Provider>
          </ReplyCtx.Provider>
          </SearchCtx.Provider>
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
      {clean && askView}
      {margin && <div className="mg-bandrow">{askView}</div>}
      <ChatComposer
        ref={composer}
        conn={conn}
        pane={pane}
        session={model.session}
        readOnly={readOnly}
        busy={phaseBusy}
        agent={agentName}
        kind={agentId}
        fluid={fluid}
        plain={margin}
        clean={clean}
        usage={model.usage}
        ctxWindow={ctxWindow}
        providerWindow={providerWindow}
        queue={composerQueue}
        mark={() => ({ session: modelRef.current.session, seq: lastSeq(modelRef.current) })}
        cwd={paths?.paneCwd}
        title={title}
        permissionOpen={paneMenu?.kind === "permission"}
        onShowTerminal={onShowTerminal}
        dictationElsewhere={replyDictates}
        onViewImages={(images, start) => setViewer({ images, start })}
        onSent={() => {
          stickRef.current = true;
          setAway(false);
          pollNow.current();
        }}
      />
      {reply && !readOnly && (
        <ReplyDialog
          key={`${reply.key}#${reply.n}`}
          conn={conn}
          to={reply.to}
          agent={agentName}
          pane={pane}
          storeKey={reply.key}
          anchor={() => listRef.current?.closest(".bc-root")?.getBoundingClientRect()}
          dictates={replyDictates}
          onSend={(text) => composer.current?.deliver(text) ?? Promise.resolve("O campo do chat não está aberto. O texto continua aqui.")}
          onClose={closeReply}
        />
      )}
      {viewer && <ChatImageViewer conn={conn} images={viewer.images} start={viewer.start} onClose={() => setViewer(null)} />}
    </div>
  );
}
