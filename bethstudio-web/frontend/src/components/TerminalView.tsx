import { download, downloadName, isRemote } from "@/lib/remote";
import { ownsWheel, wheelGoesToApp } from "@/lib/termWheel";
import { pinTermBoxScroll, shouldForceScrollResend } from "@/lib/termScroll";
import { useCallback, useEffect, useMemo, useRef, useState, type DragEvent as RDragEvent, type ReactNode } from "react";
import { Terminal } from "@xterm/xterm";
import { Unicode11Addon } from "@xterm/addon-unicode11";
import {
  ArrowDownToLine,
  Camera,
  AppWindow,
  ClipboardPaste,
  Copy,
  Eraser,
  ExternalLink,
  FileText,
  FolderOpen,
  Grid2x2,
  GripVertical,
  LayoutGrid,
  Maximize2,
  MessagesSquare,
  Mic,
  Moon,
  Monitor,
  Palette,
  PanelTopOpen,
  Power,
  RefreshCw,
  RotateCw,
  Save,
  ScrollText,
  TextSelect,
  X,
  NotebookPen,
} from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo, ScreenEvent, ScreenImage, SettingsEvent } from "@/lib/types";
import { withVisibleCursor } from "@/lib/uiTheme";
import { DEFAULT_TERM_THEME, colorsFor, cssFamily, effectiveFor, fontAvailable, resolveFamily, setPane, useCatalog } from "@/lib/appearance";

const DIAG = new URLSearchParams(window.location.search).get("diag") === "1";
const REMOTE = isRemote();
import { AppearancePanel, type Preview } from "./AppearancePanel";
import { cwdPath, paneLabel, shortCwd } from "@/lib/panes";
import { applyTabComplete, expandHome, joinDirName, pathSep, splitDirPrefix } from "@/lib/pathComplete";
import { copyText, readClipboard } from "@/lib/clipboard";
import { cn } from "@/lib/utils";
import { useOriginalStyle } from "@/lib/uiStyle";
import { dragMacWindow, zoomMacWindow } from "@/lib/windowFrame";
import { PasteDialog } from "./PasteDialog";
import { ImagePastePreview, type PendingPasteImage } from "./ImagePastePreview";
import { ScrollBar } from "./ScrollBar";
import { createScreenWriter } from "@/lib/screen";
import { typingMeter } from "@/lib/typingMeter";
import { othersWait, TYPING_HERE_MS, typingElsewhere } from "@/lib/typingPriority";
import { attachRenderer, preloadRenderer, type RendererHandle } from "@/lib/termWebgl";
import { readIncrementalWrite } from "@/lib/termRenderer";
import { openExternal } from "@/lib/links";
import { MOUSE_OFF, MOUSE_ON, parseSgrMouse, wantMouse } from "@/lib/termMouse";
import { type PaneLinkCtx } from "@/lib/localFile";
import { markScreen } from "@/lib/startup";
import { fallbackLinksTouching, linkHoverHint, routeActions, routeSelection, routeTermLink, shouldActivateLink, suppressAppMouseDown, type CellLike, type LinkRoute, type LinkRow } from "@/lib/termLinks";
import { firstExisting, upPaths } from "@/lib/upPaths";
import { reasonLabel, screenLooksWorking, type AgentInfo } from "@/lib/agents";
import { agentTitle, canHandoff, clearHistory, isHeavy, type PaneUsage } from "@/lib/paneUsage";
import { PaneUsageBadge, RestartSessionDialog } from "./PaneUsageBadge";
import { HandoffDialog } from "./HandoffDialog";
import { IMAGE_TYPES, MAX_PENDING_IMAGES, filesFromTransfer, isImageFile, planUpload, uploadURL } from "@/lib/pasteMedia";
import { PANE_MIME } from "@/lib/dnd";
import { fixedFontFor, fontSizeLabel, nextFontSize, smallGridHint } from "@/lib/fontStep";
import { FitGovernor, effectiveSizeMode, fontForWidth, gridFor, resizeRefusedPane } from "@/lib/hostFit";
import { KindIcon } from "./KindIcon";
import { GlassMenu, MenuItem, MenuRule } from "./GlassMenu";
import { ClaudeStudioChip } from "./ClaudeStudioChip";
import { sftpApi } from "@/lib/sshApi";
import { registerTerm } from "@/lib/termFocus";
import { ZONE_ICON } from "./SplitShellMenu";
import { MsgQueueStrip } from "./MsgQueueStrip";
import { QuestionsChip, QuestionsPanel, useClaudeQuestions } from "./ClaudeQuestions";
import { ListenButton, ListenOverlay, stopListeningTo } from "./Listen";
import { QuotaResumeChip } from "./QuotaResumeChip";
import { HibernateStrip, type HibernateProps } from "./HibernateStrip";
import { ChatView, type ChatChanges } from "./ChatView";
import { AgentNotePanel } from "./AgentNotePanel";
import { ChatModeSwitch, useChatSplit } from "./ChatModeSwitch";
import { MODE_LABEL, type ChatMode } from "@/lib/chat";
import { isQueueShortcut, type QueuePaneView, type QueueView } from "@/lib/msgQueue";
import { SPLIT_ZONES, ZONE_LABEL, type SplitZone } from "@/lib/splitSpawn";

// addon WebGL já carregado quando o primeiro terminal abrir (e nas trocas de aba)
preloadRenderer();

// Teclado so' e' repassado se houve uma tecla de verdade ha' pouco: assim
// nenhuma resposta automatica do xterm.js vira entrada no pane do host.
const USER_INPUT_WINDOW_MS = 1500;

// so' o primeiro clique num hyperlink OSC 8 vai para o log (ver linkHandler)
let osc8Logged = false;

interface Props {
  conn: Connection;
  paneId: number;
  pane: PaneInfo | undefined;
  listLoaded: boolean;
  readOnly: boolean;
  settings: SettingsEvent | null;
  focused: boolean;
  canClose: boolean;
  onFocus: () => void;
  onClose: () => void;
  /** arrastar pelo cabecalho (organizacao do web) */
  onHeaderDragStart?: (e: RDragEvent) => void;
  onHeaderDragEnd?: (e: React.DragEvent<HTMLElement>) => void;
  /** menu "Organizar" (mover para aba, dividir...) */
  onOrganize?: (x: number, y: number) => void;
  /** abre a confirmacao "Encerrar este terminal?" */
  onAskKill?: () => void;
  /** destaca este terminal numa janela nativa (ausente = remoto/somente leitura) */
  onDetach?: () => void;
  /** janela destacada: encaixa de volta no Studio */
  onAttach?: () => void;
  /** macOS --term: a barra deste terminal é a titlebar (espaço para os semáforos) */
  macWindowChrome?: boolean;
  /** abre a confirmacao "Separar no Beth Studio?" (pane em split no host) */
  onAskSeparate?: () => void;
  /** "Novo terminal à direita/abaixo/…" (zone ausente = escolher a direcao) */
  onNewSplit?: (zone: SplitZone | undefined, x: number, y: number) => void;
  /** abre o popup "Falar" (microfone) para este terminal */
  onSpeak?: () => void;
  /** abrir este terminal sozinho numa aba (quando nao cabe) */
  onSolo?: () => void;
  /** muda => realce rapido (chegou aqui pela busca) */
  flashKey?: number;
  /** pane sozinho na aba do host (so' assim o web pode redimensiona-lo) */
  aloneInHost?: boolean;
  /** agente aguardando neste terminal (patch 0175) */
  agent?: AgentInfo;
  onDismissAgent?: () => void;
  /** conteudo extra por cima da area (zonas de soltar) */
  overlay?: ReactNode;
  /** clique num caminho de arquivo local (OSC 8 ou solto) na saída do terminal: abre o painel de preview */
  onOpenFile?: (path: string) => void;
  /** clique numa pasta citada no chat: mostra no painel de arquivos do Studio */
  onOpenFolder?: (path: string) => void;
  /** true quando a troca foi encaminhada para abrir um agente em outra aba. */
  onAgentFolder?: (dest: string) => boolean;
  /** fila de mensagens ao agente (msg_queue.go): ausente = desligada ou terminal sem agente */
  msgQueue?: { view: QueuePaneView | undefined; onView: (v: QueueView) => void };
  /** chat nativo do agente (chat_api.go): ausente = terminal sem conversa gravada (ou remoto) */
  chat?: { mode: ChatMode; onMode: (m: ChatMode) => void; waiting: boolean; agent?: string; session?: string; changes?: ChatChanges };
  /** "Ouvir a última resposta do agente": só em terminal cuja conversa o Studio sabe ler */
  listen?: boolean;
  /** hibernar agentes parados (hibernate.go): ausente = opção desligada */
  hibernate?: HibernateProps;
  /** nota de progresso do agente (papeis.go): ausente = desligada ou terminal sem agente */
  agentNote?: boolean;
  /** "Perguntas do Claude em painel" (claude_questions_api.go): ausente = desligada ou terminal sem sessão do Claude */
  questions?: boolean;
}

// Fora do TerminalView de propósito: um componente declarado lá dentro ganha
// outro tipo a cada render e o campo de pasta desmonta no clique.
function LocationBar({
  conn,
  cwd,
  shown,
  onGo,
}: {
  conn: Connection;
  cwd: string;
  shown: string;
  onGo: (dest: string) => void;
}) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState(cwd);
  const [matches, setMatches] = useState<string[]>([]);
  const [home, setHome] = useState("");
  const inputRef = useRef<HTMLInputElement>(null);
  const stop = (e: { stopPropagation: () => void }) => e.stopPropagation();

  const close = () => {
    setEditing(false);
    setMatches([]);
  };

  const commit = (raw: string) => {
    const dest = raw.trim().replace(/[\\/]+$/, "") || raw.trim();
    close();
    if (dest && dest !== cwd) onGo(dest);
  };

  const listDir = async (dir: string) => {
    const r = await conn.api<{ path: string; entries: { name: string; is_dir: boolean }[]; home?: string }>("/api/local-fs/list", {
      path: dir === "." ? cwd : dir,
    });
    if (r.home) setHome(r.home);
    return r;
  };

  const complete = async () => {
    try {
      const expanded = expandHome(value, home);
      const sep = pathSep(expanded);
      const { dir } = splitDirPrefix(expanded, sep);
      const r = await listDir(dir);
      const names = r.entries.filter((e) => e.is_dir).map((e) => e.name);
      const got = applyTabComplete(value, names, { home: home || r.home || "" });
      if (!got) {
        setMatches([]);
        return;
      }
      setValue(got.next);
      setMatches(got.matches.length > 1 ? got.matches.slice(0, 8) : []);
      requestAnimationFrame(() => {
        const el = inputRef.current;
        if (!el) return;
        el.focus();
        const n = got.next.length;
        el.setSelectionRange(n, n);
      });
    } catch {
      setMatches([]);
    }
  };

  const pickMatch = (name: string) => {
    const expanded = expandHome(value, home);
    const sep = pathSep(expanded);
    const { dir } = splitDirPrefix(expanded, sep);
    let next = joinDirName(dir, name, sep, true);
    if (value.startsWith("~") && home) {
      const h = home.replace(/[\\/]+$/, "");
      if (next === h || next.startsWith(h + "/") || next.startsWith(h + "\\")) {
        next = "~" + next.slice(h.length);
      }
    }
    setValue(next);
    setMatches([]);
    inputRef.current?.focus();
  };

  if (!editing) {
    return (
      <button
        type="button"
        data-no-drag
        draggable={false}
        className="group ml-1.5 hidden h-7 min-w-0 max-w-[min(46%,28rem)] shrink items-center gap-1.5 rounded-lg border border-border/70 bg-bg-hover/40 px-2 text-left text-text-2 transition-colors hover:border-border-strong hover:bg-bg-hover hover:text-text-1 xl:flex"
        title="Clique para ir a outra pasta"
        onMouseDown={stop}
        onClick={(e) => {
          stop(e);
          setValue(cwd);
          setMatches([]);
          setEditing(true);
          void listDir(cwd).catch(() => undefined);
        }}
      >
        <FolderOpen size={13} className="shrink-0 text-text-3 group-hover:text-accent" aria-hidden />
        <span className="min-w-0 truncate font-mono text-[12px] tracking-tight">{shown}</span>
      </button>
    );
  }

  return (
    <div className="relative ml-1.5 hidden min-w-[12rem] max-w-[min(52%,36rem)] flex-1 xl:block" data-no-drag onMouseDown={stop}>
      <div className="flex h-7 items-center gap-1.5 rounded-lg border border-accent/70 bg-bg-card px-2 shadow-[0_0_0_3px_rgb(var(--bt-accent)/0.18)]">
        <FolderOpen size={13} className="shrink-0 text-accent" aria-hidden />
        <input
          ref={inputRef}
          data-no-drag
          draggable={false}
          autoFocus
          spellCheck={false}
          autoComplete="off"
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setMatches([]);
          }}
          onMouseDown={stop}
          onKeyDown={(e) => {
            stop(e);
            if (e.key === "Escape") {
              e.preventDefault();
              close();
              return;
            }
            if (e.key === "Tab") {
              e.preventDefault();
              void complete();
              return;
            }
            if (e.key === "Enter") {
              e.preventDefault();
              commit(value);
            }
          }}
          onBlur={() => {
            // Clique numa sugestão: o mousedown preventDefault evita o blur.
            window.setTimeout(() => {
              if (document.activeElement !== inputRef.current) close();
            }, 120);
          }}
          className="min-w-0 flex-1 select-text bg-transparent font-mono text-[12px] text-text-1 outline-none placeholder:text-text-3"
          style={{ userSelect: "text" }}
          placeholder="Pasta…"
          title="Tab completa a pasta · Enter vai · Esc cancela"
          aria-label="Pasta do terminal"
          aria-autocomplete="list"
          aria-expanded={matches.length > 1}
        />
        <kbd className="hidden shrink-0 rounded border border-border/80 bg-bg-hover/80 px-1 font-sans text-[9px] font-medium uppercase tracking-wide text-text-3 sm:inline">
          tab
        </kbd>
      </div>
      {matches.length > 1 && (
        <ul
          role="listbox"
          className="absolute left-0 right-0 top-[calc(100%+4px)] z-40 max-h-48 overflow-auto rounded-lg border border-border bg-bg-card py-1 shadow-lg"
        >
          {matches.map((name) => (
            <li key={name} role="option">
              <button
                type="button"
                className="flex w-full items-center gap-2 px-2.5 py-1 text-left font-mono text-[12px] text-text-1 hover:bg-bg-hover"
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => pickMatch(name)}
              >
                <FolderOpen size={12} className="shrink-0 text-text-3" aria-hidden />
                {name}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function TerminalView({
  conn,
  paneId,
  pane,
  listLoaded,
  readOnly,
  settings,
  focused,
  canClose,
  onFocus,
  onClose,
  onHeaderDragStart,
  onHeaderDragEnd,
  onOrganize,
  onAskKill,
  onDetach,
  onAttach,
  macWindowChrome = false,
  onAskSeparate,
  onNewSplit,
  onSpeak,
  onSolo,
  flashKey,
  agent,
  onDismissAgent,
  aloneInHost = false,
  overlay,
  onOpenFile,
  onOpenFolder,
  onAgentFolder,
  msgQueue,
  chat,
  listen,
  hibernate,
  agentNote,
  questions,
}: Props) {
  const [noteOpen, setNoteOpen] = useState(false);
  const cq = useClaudeQuestions(conn, paneId, !!questions && !readOnly);
  const [qOpen, setQOpen] = useState(false);
  const [flashing, setFlashing] = useState(false);
  useEffect(() => {
    if (!flashKey) return;
    setFlashing(true);
    const t = window.setTimeout(() => setFlashing(false), 1300);
    return () => window.clearTimeout(t);
  }, [flashKey]);
  const catalog = useCatalog();
  const origStyle = useOriginalStyle();
  const [showLook, setShowLook] = useState(false);
  const [preview, setPreview] = useState<Preview | null>(null);
  const eff = effectiveFor(settings, paneId);
  const themeId = preview?.themeId ?? eff.themeId;
  // familia escolhida, trocada pela padrao se nao existir no WebView2
  const family = resolveFamily(preview?.family ?? eff.family).used;
  const colors = colorsFor(catalog, themeId);
  const autoFitRef = useRef(true);
  // Modo de tamanho: "fit" ajusta o pane do host a' area; "host" espelha.
  const sizeMode0 = effectiveSizeMode(settings?.panes?.[String(paneId)]?.size_mode || settings?.default?.size_mode, aloneInHost);
  const sizeModeRef = useRef(sizeMode0);
  const governorRef = useRef(new FitGovernor());
  const hostFitRef = useRef<(reason: "area" | "font" | "open" | "manual" | "auto") => void>(() => {});
  const [divergent, setDivergent] = useState(false);
  const [fighting, setFighting] = useState(false);
  const scrollBoxRef = useRef<HTMLDivElement>(null);
  const preferredFontRef = useRef(14);
  // A ponte recusou o resize (o pane divide a aba do host): cai para "Manter tamanho do terminal".
  const [refused, setRefused] = useState(false);
  useEffect(() => setRefused(false), [aloneInHost]);
  // tamanho fixo que vale neste pane agora (0 = automatico); ver fixedFontFor
  const paneFont = settings?.panes?.[String(paneId)]?.font_size ?? 0;
  const fixedSizeRef = useRef(0);
  // Studio remoto: nunca muda o tamanho no host (o servidor também recusa).
  const sizeMode = refused || REMOTE ? "host" : sizeMode0;
  sizeModeRef.current = sizeMode;
  const fixedFont = fixedFontFor(sizeMode, paneFont, settings?.default?.font_size ?? 0);
  fixedSizeRef.current = fixedFont;
  useEffect(
    () =>
      conn.onBridgeError((msg) => {
        if (resizeRefusedPane(msg) === paneId) setRefused(true);
      }),
    [conn, paneId],
  );
  const areaRef = useRef<HTMLDivElement>(null);
  const split = useChatSplit(!!chat && chat.mode === "both");
  const termElRef = useRef<HTMLDivElement>(null);
  const repairViewRef = useRef<() => void>(() => {});
  const termRef = useRef<Terminal | null>(null);
  const [queueFocusN, setQueueFocusN] = useState(0);
  const queueOnRef = useRef(false);
  queueOnRef.current = !!msgQueue && !readOnly;
  const queueFocusRef = useRef(() => {});
  queueFocusRef.current = () => setQueueFocusN((n) => n + 1);
  const rendererRef = useRef<RendererHandle | null>(null);
  const covered = chat?.mode === "chat"; // o chat ocupa a área toda do terminal
  // Com o chat por cima, o xterm (contexto WebGL, shaders, atlas de letras) é criado logo DEPOIS de o chat aparecer:
  // criado antes, ele segurava o primeiro quadro da troca de aba, e ninguém o vê.
  const [termGo, setTermGo] = useState(!covered);
  useEffect(() => {
    if (termGo) return;
    if (!covered) return setTermGo(true);
    const t = window.setTimeout(() => setTermGo(true), 200);
    return () => window.clearTimeout(t);
  }, [termGo, covered]);
  const lastUserInput = useRef(0);
  const readOnlyRef = useRef(readOnly);
  readOnlyRef.current = readOnly;
  const fitRef = useRef<() => void>(() => {});
  // Contexto do pane (kind/distro/cwd) para resolver link de arquivo local
  // clicado no terminal (OSC 8 ou solto) — ver lib/localFile.ts.
  const paneCtxRef = useRef<PaneLinkCtx>({});
  paneCtxRef.current = { paneKind: pane?.kind, paneWsl: pane?.wsl, paneDistro: pane?.wsl_distro || pane?.distro, paneCwd: pane?.cwd };
  const onOpenFileRef = useRef(onOpenFile);
  onOpenFileRef.current = onOpenFile;
  // texto cru (com escapes, inclui OSC 8) da última tela recebida, por linha
  // (mesma ordem de screenWrite) — só assim dá pra achar link no terminal,
  // ja' que o xterm nao expõe "esta célula é um link OSC 8" pela API pública.
  const rawRowsRef = useRef<string[]>([]);

  const [size, setSize] = useState<{ cols: number; rows: number } | null>(() => (pane ? { cols: pane.size.cols, rows: pane.size.rows } : null));
  const [hasSelection, setHasSelection] = useState(false);
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);
  // o que a seleção é, se for link, pasta ou arquivo (calculado ao abrir o menu)
  const [menuRoute, setMenuRoute] = useState<LinkRoute | null>(null);
  const [pasteOpen, setPasteOpen] = useState(false);
  const [pendingImages, setPendingImages] = useState<PendingPasteImage[]>([]);
  const [pasteBusy, setPasteBusy] = useState(false);
  // Ausente / true = pré-visualiza (padrão); só false cola na hora.
  const pastePreviewOn = settings?.paste_image_preview === true;
  const pastePreviewRef = useRef(pastePreviewOn);
  pastePreviewRef.current = pastePreviewOn;
  const pendingImagesRef = useRef(pendingImages);
  pendingImagesRef.current = pendingImages;
  const [toast, setToast] = useState<string | null>(null);
  const [gotScreen, setGotScreen] = useState(false);
  /** Imagens Kitty/iTerm no viewport (overlay sobre o xterm). */
  const [termImages, setTermImages] = useState<ScreenImage[]>([]);
  const [cellPx, setCellPx] = useState({ w: 8, h: 17 });
  const [noFit, setNoFitState] = useState<{
    cols: number;
    rows: number;
  } | null>(null);
  const [noFitHidden, setNoFitHidden] = useState(false);
  const [fileOver, setFileOver] = useState(false);
  const [smallGrid, setSmallGrid] = useState(false);
  const setNoFit = (v: { cols: number; rows: number } | null) => setNoFitState((o) => (o?.cols === v?.cols && o?.rows === v?.rows ? o : v));
  // Rolagem (patch 0171): o que a ponte mostra e quanto historico existe.
  const [scroll, setScroll] = useState({ offset: 0, scrollback: 0, rows: 24 });
  const scrollToRef = useRef<(offset: number) => void>(() => {});
  /** true quando o grid cabe na area (fonte/escala). Evita forcar scrollLeft=0. */
  const fitsRef = useRef(true);
  const termScaleRef = useRef(1);
  // "Falar" e outros popups devolvem o foco a este terminal (lib/termFocus)
  useEffect(
    () =>
      registerTerm(paneId, {
        focus: () => termRef.current?.focus(),
        toEnd: () => scrollToRef.current(0),
      }),
    [paneId],
  );

  const flash = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => setToast((t) => (t === msg ? null : t)), 1400);
  }, []);

  const flashLong = useCallback((msg: string) => {
    setToast(msg);
    window.setTimeout(() => setToast((t) => (t === msg ? null : t)), 8000);
  }, []);

  // CPU e memória do terminal (pane_usage.go, a cada 15 s)
  const [usage, setUsage] = useState<PaneUsage | undefined>(() => conn.paneUsage(paneId));
  useEffect(() => {
    let last = "";
    const read = () => {
      const u = conn.paneUsage(paneId);
      const sig = JSON.stringify(u ?? null);
      if (sig === last) return;
      last = sig;
      setUsage(u);
    };
    read();
    return conn.onPaneUsage(read);
  }, [conn, paneId]);
  // trabalhando (tela): com a resposta em andamento, CPU alta é normal
  const usageWorking = useMemo(() => (usage?.agent ? screenLooksWorking(conn.lastScreenText(paneId)) : false), [usage, conn, paneId]);
  const usageHeavy = isHeavy(usage, usageWorking);
  const [restartOpen, setRestartOpen] = useState(false);
  const [handoffOpen, setHandoffOpen] = useState(false);
  const doClearHistory = useCallback(async () => {
    try {
      const r = await clearHistory(conn, paneId);
      flash(r.ok ? "Histórico limpo" : `Não limpei: ${r.error ?? "erro"}`);
    } catch (e) {
      flash(`Não limpei: ${(e as Error).message}`);
    }
  }, [conn, paneId, flash]);

  // A- / A+: grava so' a fonte DESTE terminal (o padrao geral nao muda).
  const stepFont = useCallback(
    (delta: number) => {
      const next = nextFontSize(fixedSizeRef.current, termRef.current?.options.fontSize ?? 14, delta);
      if (next === fixedSizeRef.current) return;
      fixedSizeRef.current = next;
      setPane(conn, paneId, { font_size: next }).catch((e: Error) => flash(`Erro: ${e.message}`));
    },
    [conn, paneId, flash],
  );
  const stepFontRef = useRef(stepFont);
  stepFontRef.current = stepFont;

  const doCopy = useCallback(async () => {
    const sel = termRef.current?.getSelection() ?? "";
    if (!sel) return;
    flash((await copyText(sel)) ? "Copiado" : "Não foi possível copiar");
  }, [flash]);

  /** Relativo que não existe na pasta do terminal: usa o que existir nas pastas de cima. */
  const locate = useCallback(
    async <R extends LinkRoute>(r: R, raw: string): Promise<R> => {
      if (r.kind === "http") return r;
      const up = upPaths(raw, r.path, paneCtxRef.current);
      if (up.length === 0) return r;
      const list = (path: string) =>
        conn.api<{ entries: { name: string }[] | null }>("/api/local-fs/list", { path }).then((x) => (x.entries ?? []).map((e) => e.name));
      // o WSL visto pelo Windows às vezes trava alguns segundos
      const slow = window.setTimeout(() => flash("Procurando o arquivo…"), 600);
      const path = await firstExisting([r.path, ...up], list).finally(() => window.clearTimeout(slow));
      return path ? { ...r, path } : r;
    },
    [conn, flash],
  );
  const locateRef = useRef(locate);
  locateRef.current = locate;

  /** Item do menu do botão direito sobre um link, pasta ou arquivo selecionado. */
  const runMenuLink = async (route: LinkRoute, action: string, raw: string) => {
    const r = await locate(route, raw);
    const note = (m: string) => void conn.api("/api/log", { msg: `menu: ${m}` }).catch(() => undefined);
    note(`clique ${action} ${r.kind}`);
    const fail = (e: Error) => {
      note(`erro ${action}: ${e.name}`);
      flash(e.message);
    };
    if (action === "folder") flash("Abrindo a pasta no Explorer…");
    if (r.kind === "http") return void openExternal(conn, r.url);
    if (action === "file") return onOpenFileRef.current?.(r.path);
    if (action === "folder") return void conn.api("/api/local-fs/reveal", { path: r.path, open_folder: true }).catch(fail);
    if (action === "default") return void conn.api("/api/local-file/open-default", { path: r.path }).catch(fail);
    void conn.api("/api/local-file/reveal", { path: r.path }).catch(fail);
  };

  const sendPaste = useCallback(
    (text: string) => {
      if (readOnlyRef.current || !text) return;
      if (!conn.paste(paneId, text)) flash("Sem conexão: texto não enviado");
    },
    [conn, paneId, flash],
  );

  /** Imagem/arquivo: o Go salva (como a GUI) e cola o caminho no pane. */
  const sendFile = useCallback(
    async (file: File) => {
      if (readOnlyRef.current) return;
      const plan = planUpload(file);
      if ("error" in plan) {
        flash(plan.error);
        return;
      }
      try {
        const r = await conn.upload<{ path: string; text: string }>(uploadURL(plan, paneId), file, plan.contentType);
        flash(plan.endpoint === "/api/paste-image" ? `Imagem colada: ${r.path}` : `Cópia salva e colada: ${r.path}`);
      } catch (e) {
        flash(`Não foi possível colar: ${(e as Error).message}`);
      }
    },
    [conn, paneId, flash],
  );
  const sendFileRef = useRef(sendFile);
  sendFileRef.current = sendFile;

  const clearPendingImages = useCallback(() => {
    for (const img of pendingImagesRef.current) URL.revokeObjectURL(img.url);
    setPendingImages([]);
    termRef.current?.focus();
  }, []);

  const queueImages = useCallback(
    (files: File[]) => {
      const imgs = files.filter(isImageFile);
      if (!imgs.length) return;
      // Foco vai pro diálogo; Enter confirma em vez de ir pro agente.
      termRef.current?.blur();
      setPendingImages((prev) => {
        const room = Math.max(0, MAX_PENDING_IMAGES - prev.length);
        if (room === 0) {
          flash(`Já tem ${MAX_PENDING_IMAGES} imagens na fila`);
          return prev;
        }
        const next = [...prev];
        const add = imgs.slice(0, room);
        if (add.length < imgs.length) flash(`Fila cheia: só mais ${room} imagem(ns)`);
        for (const file of add) {
          next.push({ id: `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`, file, url: URL.createObjectURL(file) });
        }
        return next;
      });
    },
    [flash],
  );

  /** Imagens: pré-visualiza (se ligado) ou cola na hora. Outros arquivos vão direto. */
  const offerOrSendFiles = useCallback(
    async (files: File[]) => {
      if (readOnlyRef.current || !files.length) return;
      const images = files.filter(isImageFile);
      const others = files.filter((f) => !isImageFile(f));
      for (const f of others) await sendFile(f);
      if (!images.length) return;
      if (pastePreviewRef.current) queueImages(images);
      else for (const f of images) await sendFile(f);
    },
    [sendFile, queueImages],
  );
  const offerOrSendFilesRef = useRef(offerOrSendFiles);
  offerOrSendFilesRef.current = offerOrSendFiles;

  const confirmPendingImages = useCallback(async () => {
    const batch = pendingImagesRef.current;
    if (!batch.length || pasteBusy) return;
    setPasteBusy(true);
    try {
      for (const img of batch) await sendFile(img.file);
      clearPendingImages();
    } finally {
      setPasteBusy(false);
      termRef.current?.focus();
    }
  }, [sendFile, clearPendingImages, pasteBusy]);

  const removePendingImage = useCallback((id: string) => {
    setPendingImages((prev) => {
      const gone = prev.find((p) => p.id === id);
      if (gone) URL.revokeObjectURL(gone.url);
      const next = prev.filter((p) => p.id !== id);
      if (!next.length) queueMicrotask(() => termRef.current?.focus());
      return next;
    });
  }, []);

  /** Arquivo copiado no Explorer: copia para tmp e cola o caminho. "empty" = nao havia arquivo. */
  const pasteExplorer = useCallback(async (): Promise<"pasted" | "empty" | "error"> => {
    if (REMOTE || readOnlyRef.current) return "empty";
    try {
      const r = await conn.api<{ empty?: boolean; paths?: string[]; note?: string }>(`/api/paste-clipboard?pane_id=${paneId}`, {});
      if (r.empty || !r.paths?.length) return "empty";
      const label = r.paths.length === 1 ? r.paths[0] : r.paths.join(" · ");
      flash(r.note ? `${r.note} ${label}` : `Cópia salva e colada: ${label}`);
      return "pasted";
    } catch (e) {
      const status = (e as { status?: number }).status;
      if (status === 400) {
        flash(`Não foi possível colar: ${(e as Error).message}`);
        return "error";
      }
      return "empty";
    }
  }, [conn, paneId, flash]);
  const pasteExplorerRef = useRef(pasteExplorer);
  pasteExplorerRef.current = pasteExplorer;

  useEffect(() => () => {
    for (const img of pendingImagesRef.current) URL.revokeObjectURL(img.url);
  }, []);

  const doPaste = useCallback(async () => {
    if (readOnlyRef.current) return;
    const hit = await pasteExplorer();
    if (hit !== "empty") {
      termRef.current?.focus();
      return;
    }
    // Imagem na area de transferencia (Print Screen, "copiar imagem")?
    try {
      const items = await navigator.clipboard.read();
      const imgs: File[] = [];
      for (const it of items) {
        const t = it.types.find((x) => IMAGE_TYPES.includes(x));
        if (t) {
          const blob = await it.getType(t);
          imgs.push(new File([blob], "clipboard", { type: t }));
        }
      }
      if (imgs.length) {
        await offerOrSendFiles(imgs);
        // Com pré-visualização o diálogo toma o foco; sem ela, volta ao terminal.
        if (!pastePreviewRef.current) termRef.current?.focus();
        return;
      }
    } catch {
      /* sem permissao para ler imagens: tenta texto */
    }
    const text = await readClipboard();
    if (text === null) setPasteOpen(true);
    else if (text) sendPaste(text);
    else flash("A área de transferência está vazia");
    termRef.current?.focus();
  }, [sendPaste, offerOrSendFiles, flash, pasteExplorer]);

  const doCopyHistory = useCallback(async () => {
    try {
      const r = await conn.api<{ text: string }>("/api/pane/scrollback", { pane_id: paneId });
      flash((await copyText(r.text ?? "")) ? "Histórico copiado" : "Não foi possível copiar");
    } catch (e) {
      flash(`Histórico: ${(e as Error).message}`);
    }
  }, [conn, paneId, flash]);

  const doSaveHistory = useCallback(async () => {
    if (REMOTE) {
      try {
        const r = await conn.api<{ text: string }>("/api/pane/scrollback", { pane_id: paneId });
        const url = URL.createObjectURL(new Blob([r.text ?? ""], { type: "text/plain;charset=utf-8" }));
        download(downloadName(pane ? paneLabel(pane) : `pane-${paneId}`, ".txt"), url);
        window.setTimeout(() => URL.revokeObjectURL(url), 10_000);
        flash("Histórico baixado");
      } catch (e) {
        flash(`Salvar histórico: ${(e as Error).message}`);
      }
      return;
    }
    try {
      const r = await conn.api<{ saved?: string; cancelled?: boolean }>("/api/pane/scrollback/save", {
        pane_id: paneId,
        title: pane ? paneLabel(pane) : `pane-${paneId}`,
      });
      if (r.cancelled) flash("Salvar cancelado");
      else if (r.saved) flash(`Histórico salvo: ${r.saved}`);
    } catch (e) {
      flash(`Salvar histórico: ${(e as Error).message}`);
    }
  }, [conn, paneId, pane, flash]);

  const captureTermPng = useCallback((): string | null => {
    const term = termRef.current;
    const el = termElRef.current;
    if (!term || !el) return null;
    const r = el.getBoundingClientRect();
    const dpr = window.devicePixelRatio || 1;
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.floor(r.width * dpr));
    canvas.height = Math.max(1, Math.floor(r.height * dpr));
    const ctx = canvas.getContext("2d");
    if (!ctx) return null;
    ctx.scale(dpr, dpr);
    const bg = (term.options.theme as { background?: string } | undefined)?.background || "#0c0c0c";
    const fg = (term.options.theme as { foreground?: string } | undefined)?.foreground || "#cccccc";
    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, r.width, r.height);
    const fontSize = term.options.fontSize || 14;
    ctx.font = `${fontSize}px ${term.options.fontFamily || "monospace"}`;
    ctx.textBaseline = "top";
    ctx.fillStyle = fg;
    const cellH = r.height / Math.max(1, term.rows);
    const buf = term.buffer.active;
    for (let y = 0; y < term.rows; y++) {
      const line = buf.getLine(buf.viewportY + y);
      let s = "";
      if (line) {
        for (let col = 0; col < term.cols; col++) s += line.getCell(col)?.getChars() || " ";
      }
      ctx.fillText(s.replace(/\s+$/, ""), 2, y * cellH + 1);
    }
    return canvas.toDataURL("image/png");
  }, []);

  const doCopyShot = useCallback(async () => {
    const dataUrl = captureTermPng();
    if (!dataUrl) return flash("Não foi possível capturar");
    try {
      const blob = await (await fetch(dataUrl)).blob();
      await navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]);
      flash("Imagem copiada");
    } catch {
      flash("Não foi possível copiar a imagem");
    }
  }, [captureTermPng, flash]);

  const doSaveShot = useCallback(async () => {
    const dataUrl = captureTermPng();
    if (!dataUrl) return flash("Não foi possível capturar");
    if (REMOTE) {
      download(downloadName(pane ? paneLabel(pane) : `pane-${paneId}`, ".png"), dataUrl);
      flash("Imagem baixada");
      return;
    }
    try {
      const r = await conn.api<{ saved?: string; cancelled?: boolean }>("/api/pane/screenshot/save", {
        png_base64: dataUrl,
        title: pane ? paneLabel(pane) : `pane-${paneId}`,
      });
      if (r.cancelled) flash("Salvar cancelado");
      else if (r.saved) flash(`Imagem salva: ${r.saved}`);
    } catch (e) {
      flash(`Salvar imagem: ${(e as Error).message}`);
    }
  }, [captureTermPng, conn, pane, paneId, flash]);

  const openSftp = useCallback(async () => {
    const id = pane?.ssh_host_id;
    if (!id) {
      flash("Este SSH não está ligado a um host salvo — salve o host em SSH e Serial para abrir o SFTP");
      return;
    }
    try {
      await sftpApi.openWindow(conn, id);
      flash("Janela SFTP aberta");
    } catch (e) {
      flash(`SFTP: ${(e as Error).message}`);
    }
  }, [pane?.ssh_host_id, conn, flash]);

  // Cria o xterm para este pane.
  useEffect(() => {
    if (!termGo) return;
    const el = termElRef.current!;
    const term = new Terminal({
      cols: pane?.size.cols ?? 80,
      rows: pane?.size.rows ?? 24,
      scrollback: 0,
      fontFamily: '"Cascadia Mono", Consolas, "Courier New", monospace',
      fontSize: 14,
      lineHeight: 1,
      theme: withVisibleCursor(DEFAULT_TERM_THEME),
      // Cor sem contraste com o fundo e' escurecida/clareada pelo xterm. Ex.:
      // o Claude Code manda negrito como SGR 97 (branco brilhante) mesmo com
      // tema claro, e no fundo branco o texto sumia.
      minimumContrastRatio: 3,
      cursorBlink: true,
      allowProposedApi: true,
      rightClickSelectsWord: false,
      // Hyperlink OSC 8 de verdade (o xterm ja' reconhece nativamente): o
      // alvo REAL manda, nao o texto exibido (ver termLinks.ts / lib/links.ts).
      linkHandler: {
        // sem isso o xterm ignora alvos que nao sao http(s) (file://, caminho
        // do WSL...) — routeTermLink decide o que e' clicavel de verdade
        allowNonHttpProtocols: true,
        activate: (event, uri) => void followLink(event, uri, true),
        hover: (event, uri) => showLinkTip(event, uri),
        leave: () => hideLinkTip(),
      },
    });
    termRef.current = term;
    term.loadAddon(new Unicode11Addon());
    term.unicode.activeVersion = "11";
    term.open(el);
    // WebGL quando a GPU permite (muito mais leve que o DOM em PC fraco); cai
    // para DOM sozinho se falhar. Ver lib/termRenderer.ts.
    rendererRef.current = attachRenderer(term, () => {
      // a célula mudou de tamanho: refaz o ajuste da fonte e do grid
      fitRef.current();
      hostFitRef.current("font");
    });
    const screenWriter = createScreenWriter(readIncrementalWrite());
    // Patch 0204: o xterm local esta' gerando relatos de mouse para o programa?
    let appliedMouse = false;
    let linkTip: HTMLDivElement | null = null;
    const hideLinkTip = () => {
      linkTip?.remove();
      linkTip = null;
    };
    const trackingOn = () => term.modes.mouseTrackingMode !== "none";
    const showLinkTip = (event: MouseEvent, uri: string) => {
      const r = routeTermLink(uri, paneCtxRef.current);
      if (!r || !term.element) {
        hideLinkTip();
        return;
      }
      if (!linkTip) {
        linkTip = document.createElement("div");
        linkTip.className = "xterm-hover";
        linkTip.style.position = "absolute";
        linkTip.style.zIndex = "30";
        linkTip.style.maxWidth = "280px";
        linkTip.style.padding = "3px 6px";
        linkTip.style.borderRadius = "4px";
        linkTip.style.font = "12px/1.3 sans-serif";
        linkTip.style.pointerEvents = "none";
        linkTip.style.boxShadow = "0 2px 8px rgba(0,0,0,.35)";
        term.element.appendChild(linkTip);
      }
      const theme = term.options.theme;
      linkTip.style.background = theme?.background || "#111";
      linkTip.style.color = theme?.foreground || "#eee";
      linkTip.style.border = `1px solid ${theme?.foreground || "#888"}`;
      linkTip.textContent = linkHoverHint(trackingOn(), r.kind);
      const box = term.element.getBoundingClientRect();
      linkTip.style.left = `${Math.max(4, event.clientX - box.left + 12)}px`;
      linkTip.style.top = `${Math.max(4, event.clientY - box.top + 16)}px`;
    };
    const followLink = async (event: MouseEvent, uri: string, log = false) => {
      if (!shouldActivateLink(trackingOn(), { ctrl: event.ctrlKey, meta: event.metaKey, shift: event.shiftKey })) return;
      const route = routeTermLink(uri, paneCtxRef.current);
      // o tipo do primeiro clique num OSC 8 (e todos com ?diag=1) vai para o log, sem o alvo
      if (log && (DIAG || !osc8Logged)) {
        osc8Logged = true;
        const c = paneCtxRef.current;
        void conn
          .api("/api/log", {
            msg: `link osc8: kind=${c.paneKind ?? ""} wsl=${!!c.paneWsl} -> ${route ? route.kind : "não clicável"}`,
          })
          .catch(() => undefined);
      }
      if (!route) return;
      const r = await locateRef.current(route, uri);
      if (r.kind === "http") {
        void openExternal(conn, r.url);
        return;
      }
      if (r.kind === "file") {
        onOpenFileRef.current?.(r.path);
        return;
      }
      if (r.kind === "folder") {
        void conn.api("/api/local-fs/reveal", { path: r.path, open_folder: true }).catch((e: Error) => flash(e.message));
        return;
      }
      const req =
        r.kind === "open"
          ? conn.api("/api/local-file/open-default", { path: r.path })
          : conn.api("/api/local-file/reveal", { path: r.path }).then(() => {
              flash("Não abro este arquivo por clique, porque pode ser um programa. Mostrei na pasta.");
            });
      void req.catch((e: Error) => flash(e.message));
    };
    // Fallback (sem OSC 8): URL solta (com/sem esquema) ou caminho de
    // arquivo local solto no texto cru da linha — nunca pisa num intervalo
    // ja' coberto por um hyperlink OSC 8 real. Linha isWrapped entra no
    // mesmo caminho, para a quebra não cortar o arquivo no meio.
    const linkProvider = term.registerLinkProvider({
      provideLinks(y, callback) {
        const buf = term.buffer.active;
        const n = Math.max(buf.length, rawRowsRef.current.length);
        const rows: LinkRow[] = [];
        for (let i = 0; i < n; i++) {
          const line = buf.getLine(i);
          const cells: CellLike[] = [];
          if (line) {
            for (let x = 0; x < line.length; x++) {
              const c = line.getCell(x);
              if (!c) break;
              cells.push({ chars: c.getChars(), width: c.getWidth() });
            }
          }
          rows.push({ cells, wrapped: !!line?.isWrapped, raw: rawRowsRef.current[i] });
        }
        const links = fallbackLinksTouching(rows, y).flatMap((s) => {
          const r = routeTermLink(s.uri, paneCtxRef.current);
          if (!r) return [];
          return [
            {
              range: { start: { x: s.x1, y: s.y1 }, end: { x: s.x2, y: s.y2 } },
              text: s.uri,
              activate: (event: MouseEvent) => void followLink(event, s.uri, false),
              hover: (event: MouseEvent) => showLinkTip(event, s.uri),
              leave: () => hideLinkTip(),
            },
          ];
        });
        callback(links.length ? links : undefined);
      },
    });
    // Com rastreamento, o xterm manda o clique ao programa. Ctrl+clique para
    // no screen (não sobe até o handler do xterm) e o link abre. O clique
    // puro continua indo ao programa — e o onData só repassa se houve
    // entrada de verdade agora.
    const screenEl = el.querySelector(".xterm-screen");
    const onLinkMouseDown = (ev: Event) => {
      if (!(ev instanceof MouseEvent) || ev.button !== 0) return;
      const tracking = trackingOn();
      if (tracking) lastUserInput.current = Date.now();
      if (suppressAppMouseDown(tracking, { ctrl: ev.ctrlKey, meta: ev.metaKey, shift: ev.shiftKey })) ev.stopPropagation();
    };
    const markMouse = () => {
      if (trackingOn()) lastUserInput.current = Date.now();
    };
    screenEl?.addEventListener("mousedown", onLinkMouseDown);
    screenEl?.addEventListener("mouseup", markMouse);
    screenEl?.addEventListener("mousemove", markMouse);
    setSize({ cols: term.cols, rows: term.rows });

    term.attachCustomKeyEventHandler((ev) => {
      if (ev.type !== "keydown") return true;
      typingMeter.keydown(paneId, ev.timeStamp);
      const k = ev.key.toLowerCase();
      // Colar: deixa o navegador gerar o evento "paste" (tratado abaixo).
      if ((ev.ctrlKey && !ev.altKey && k === "v") || (ev.shiftKey && ev.key === "Insert")) return false;
      // Copiar: Ctrl+C com selecao, ou Ctrl+Shift+C.
      if (ev.ctrlKey && k === "c" && (ev.shiftKey || term.hasSelection())) {
        void copyText(term.getSelection()).then((ok) => ok && flash("Copiado"));
        term.clearSelection();
        ev.preventDefault();
        return false;
      }
      // Fila de mensagens ao agente: Alt+Enter leva o foco para a caixa da fila.
      if (queueOnRef.current && isQueueShortcut(ev)) {
        ev.preventDefault();
        queueFocusRef.current();
        return false;
      }
      lastUserInput.current = Date.now();
      return true;
    });

    const markInput = () => {
      lastUserInput.current = Date.now();
    };
    // Texto que chega sem keydown (ditado do Windows, teclado de toque, seletor
    // de emoji, alguns métodos de entrada) vem como beforeinput/input do
    // textarea do xterm. É entrada do usuário (as respostas automáticas do
    // xterm não passam por aí), então também abre a janela do onData.
    const markTrustedInput = (e: Event) => {
      if (e.isTrusted) markInput();
    };
    const onPaste = (e: ClipboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      // ATENCAO: o clipboardData e' esvaziado pelo navegador assim que este
      // handler sincrono retorna. Ler texto e arquivos AQUI, antes de qualquer
      // await; depois do await getData() devolve "" e o Ctrl+V nao cola nada
      // (regressao de 2026-10-01, commit abcf4db).
      const data = e.clipboardData;
      const files = data ? filesFromTransfer(data).slice(0, MAX_PENDING_IMAGES) : [];
      const text = data?.getData("text/plain") ?? "";
      void (async () => {
        const hit = await pasteExplorerRef.current();
        if (hit !== "empty") return;
        if (files.length) {
          await offerOrSendFilesRef.current(files);
          return;
        }
        sendPaste(text);
      })();
    };
    el.addEventListener("compositionend", markInput, true);
    el.addEventListener("beforeinput", markTrustedInput, true);
    el.addEventListener("input", markTrustedInput, true);
    el.addEventListener("paste", onPaste, true);

    // --- rolagem -----------------------------------------------------
    // A roda pede `scroll` a ponte (3 linhas por "clique", deltas
    // acumulados, no maximo 1 envio a cada 30 ms). Vale tambem para apps
    // com mouse reporting / tela alternativa: sempre rola o historico.
    const cur = { offset: 0, scrollback: 0, rows: term.rows };
    let desired: number | null = null; // pedido ainda nao confirmado
    let lastSent = -1;
    let lastSentAt = 0;
    let timer: number | undefined;
    let wheelAcc = 0;
    const flush = () => {
      timer = undefined;
      if (desired === null || desired === lastSent) return;
      lastSent = desired;
      lastSentAt = Date.now();
      conn.scroll(paneId, desired);
    };
    const scrollTo = (o: number) => {
      const max = cur.scrollback > 0 ? cur.scrollback : 1_000_000;
      const next = Math.max(0, Math.min(max, Math.round(o)));
      desired = next;
      // "Voltar ao fim" (e re-cliques) depois de um scroll 0 perdido: o flush
      // antigo descartava porque desired === lastSent === 0.
      if (shouldForceScrollResend(next, lastSent, cur.offset)) lastSent = -1;
      // Ir ao vivo: manda na hora (sem esperar o throttle de 30 ms) e some o
      // botão enquanto a ponte confirma.
      if (next === 0) {
        window.clearTimeout(timer);
        timer = undefined;
        if (cur.offset !== 0) {
          cur.offset = 0;
          setScroll((s) => (s.offset === 0 ? s : { ...s, offset: 0 }));
        }
        flush();
        return;
      }
      if (timer === undefined) timer = window.setTimeout(flush, Math.max(0, 30 - (Date.now() - lastSentAt)));
    };
    scrollToRef.current = scrollTo;
    const LINE_PX = 100 / 3; // um "clique" da roda (100 px) = 3 linhas
    let zoomAt = 0;
    const onWheel = (e: WheelEvent) => {
      // Listas do painel Aparencia rolam normalmente.
      if (ownsWheel(e.target as Element | null)) return;
      // Programa em tela cheia com mouse ligado e sem historico: a roda e' dele.
      // O xterm gera o relato de mouse; so' falta contar como entrada de verdade.
      if (!e.ctrlKey && wheelGoesToApp({ tracking: trackingOn(), scrollback: cur.scrollback })) {
        lastUserInput.current = Date.now();
        return;
      }
      e.preventDefault();
      e.stopPropagation();
      // Ctrl + roda = tamanho da fonte deste terminal (no maximo ~8 passos/s).
      if (e.ctrlKey) {
        if (e.deltaY !== 0 && Date.now() - zoomAt > 120) {
          zoomAt = Date.now();
          stepFontRef.current(e.deltaY < 0 ? +1 : -1);
        }
        return;
      }
      const px = e.deltaMode === 1 ? e.deltaY * LINE_PX : e.deltaMode === 2 ? e.deltaY * cur.rows * LINE_PX : e.deltaY;
      wheelAcc += px;
      const lines = Math.trunc(wheelAcc / LINE_PX);
      if (!lines) return;
      wheelAcc -= lines * LINE_PX;
      scrollTo((desired ?? cur.offset) - lines);
    };
    const area = areaRef.current!;
    area.addEventListener("wheel", onWheel, { capture: true, passive: false });

    const dataSub = term.onData((d) => {
      if (readOnlyRef.current) return;
      if (Date.now() - lastUserInput.current > USER_INPUT_WINDOW_MS) return;
      // Relato de mouse gerado pelo xterm (patch 0204): vai como evento, e o
      // host codifica no formato que o programa pediu.
      const reports = appliedMouse ? parseSgrMouse(d) : null;
      if (reports) {
        for (const r of reports) conn.mouse(paneId, r);
        return;
      }
      // Digitar volta ao fim (a ponte faz isso sozinha no send).
      desired = null;
      lastSent = 0;
      conn.send(paneId, d);
    });
    const selSub = term.onSelectionChange(() => setHasSelection(term.hasSelection()));

    // Ajuste da fonte ao grid cols x rows do host. Converge medindo o
    // .xterm-screen real; se passar da area, reduz mais 0,5 px (e nao volta
    // a crescer nesta rodada). No minimo (5 px) e ainda sem caber: escala
    // CSS o terminal para caber (sem cortar a direita) e libera scroll.
    const MIN_FONT = 5;
    const MAX_FONT = 28;
    let raf = 0;
    let steps = 0;
    let shrunk = false;
    const step = () => {
      raf = 0;
      const area = areaRef.current;
      const screen = el.querySelector(".xterm-screen") as HTMLElement | null;
      if (!area || !screen) return;
      const aw = area.clientWidth - 12;
      const ah = area.clientHeight - 12;
      // Mede o tamanho natural (sem escala CSS).
      const prevScale = termScaleRef.current;
      if (prevScale !== 1) {
        el.style.transform = "";
        termScaleRef.current = 1;
      }
      const sw = screen.offsetWidth;
      const sh = screen.offsetHeight;
      if (aw <= 0 || ah <= 0 || !sw || !sh) return;
      const cur = term.options.fontSize ?? 14;
      let fits = sw <= aw && sh <= ah;
      if (!autoFitRef.current && steps < 24) {
        // Fonte fixa / "Ajustar": nunca um grid mais largo que a area. Se o
        // tamanho do host nao cabe (a GUI mudou, ou fonte fixa grande),
        // reduz a fonte so' enquanto nao cabe; volta a' preferida depois.
        const next = fontForWidth(preferredFontRef.current, cur, sw, aw);
        if (next !== cur) {
          steps++;
          term.options.fontSize = next;
          raf = requestAnimationFrame(step);
          return;
        }
      }
      if (autoFitRef.current && steps < 24) {
        let next = Math.floor(cur * Math.min(aw / sw, ah / sh) * 2) / 2;
        if (!fits && next >= cur) next = cur - 0.5;
        if (fits && shrunk && next > cur) next = cur;
        next = Math.max(MIN_FONT, Math.min(MAX_FONT, next));
        if (next !== cur) {
          if (next < cur) shrunk = true;
          steps++;
          term.options.fontSize = next;
          raf = requestAnimationFrame(step);
          return;
        }
      }
      // Fonte no minimo e ainda nao cabe: escala o xterm para a area.
      let scale = 1;
      const sw2 = screen.offsetWidth;
      const sh2 = screen.offsetHeight;
      fits = sw2 <= aw && sh2 <= ah;
      if (!fits && sw2 > 0 && sh2 > 0) {
        scale = Math.min(aw / sw2, ah / sh2, 1);
        if (scale < 0.99) {
          el.style.transform = `scale(${scale})`;
          el.style.transformOrigin = "left top";
          termScaleRef.current = scale;
          fits = true; // cabe apos escala; nao precisa scroll horizontal
        } else {
          el.style.transform = "";
          termScaleRef.current = 1;
        }
      } else {
        el.style.transform = "";
        termScaleRef.current = 1;
      }
      fitsRef.current = fits || scale < 1;
      setNoFit(!fits && scale >= 1 ? { cols: term.cols, rows: term.rows } : null);
      setSmallGrid(smallGridHint(autoFitRef.current ? 0 : preferredFontRef.current, sw2, sh2, aw, ah));
    };
    const fit = () => {
      steps = 0;
      shrunk = false;
      if (!raf) raf = requestAnimationFrame(step);
    };
    fitRef.current = fit;

    // "Ajustar a' janela": cols x rows = area / celula real do xterm.
    const PAD = 6;
    let hostTimer: number | undefined;
    const hostFitNow = (reason: "area" | "font" | "open" | "manual" | "auto") => {
      if (sizeModeRef.current !== "fit" || readOnlyRef.current) return;
      const areaEl = areaRef.current;
      const scr = el.querySelector(".xterm-screen") as HTMLElement | null;
      if (!areaEl || !scr || !term.cols || !term.rows || !scr.offsetWidth) return;
      const want = gridFor(
        areaEl.clientWidth - 2 * PAD - 14, // 14 = barra de rolagem do historico
        areaEl.clientHeight - 2 * PAD,
        // celula na fonte PREFERIDA (a atual pode estar reduzida so' para caber)
        ((scr.offsetWidth / term.cols) * preferredFontRef.current) / (term.options.fontSize ?? preferredFontRef.current),
        ((scr.offsetHeight / term.rows) * preferredFontRef.current) / (term.options.fontSize ?? preferredFontRef.current),
      );
      if (!want) return;
      const send = governorRef.current.request(want, { cols: term.cols, rows: term.rows }, reason, Date.now());
      if (send) conn.resize(paneId, send.cols, send.rows);
      setDivergent(governorRef.current.divergent);
    };
    const hostFit = (reason: "area" | "font" | "open" | "manual" | "auto") => {
      window.clearTimeout(hostTimer);
      hostTimer = window.setTimeout(() => requestAnimationFrame(() => hostFitNow(reason)), reason === "manual" ? 0 : 150);
    };
    hostFitRef.current = hostFit;
    let opened = false;

    const ro = new ResizeObserver(() => {
      fit();
      hostFit("area");
    });
    ro.observe(areaRef.current!);
    fit();

    // Full-screen apps can produce frames faster than xterm.js parses them.
    // Keep only the newest complete snapshot while one write is in flight,
    // and schedule paints on rAF so agent TUIs (Cursor, Claude) stay ≤ display
    // refresh instead of flooding the main thread at the bridge poll rate.
    //
    // Prioridade da digitação: a tela de um terminal em que se acabou de
    // digitar é escrita na hora (sem esperar o próximo quadro). Enquanto o
    // usuário digita em qualquer terminal, os outros escrevem no máximo a
    // cada OTHERS_WHILE_TYPING_MS, para não disputar o thread principal.
    // O trabalho por tela (tamanho, rolagem, imagens, medir a célula) roda só
    // para a tela que vai ser escrita, não para cada uma que chega.
    let latestScreen: ScreenEvent | null = null;
    let lastScreen: ScreenEvent | null = null;
    let writing = false;
    let repairPending = false;
    let disposed = false;
    let screenRaf = 0;
    let screenTimer: number | undefined;
    let lastWriteAt = 0;
    let divergentNow = false;
    let fightingNow = false;
    let gotScreenOnce = false;
    let lastImgSig = "";
    let lastCellW = 0;
    let lastCellH = 0;
    const typingHere = () => Date.now() - lastUserInput.current < TYPING_HERE_MS;
    const pumpScreen = () => {
      if (disposed || writing) return;
      if (repairPending) {
        term.reset();
        screenWriter.reset();
        repairPending = false;
        appliedMouse = false; // o reset desliga o modo de mouse do xterm
      }
      const next = latestScreen;
      if (!next) return;
      latestScreen = null;
      applyScreen(next);
      writing = true;
      lastWriteAt = performance.now();
      const want = wantMouse(next);
      const mode = want === appliedMouse ? "" : want ? MOUSE_ON : MOUSE_OFF;
      appliedMouse = want;
      // So' as linhas que mudaram (o xterm refaz menos; ver lib/screen.ts)
      term.write(mode + screenWriter.write(next), () => {
        writing = false;
        // medição da digitação: o quadro em que esta tela aparece
        if (typingMeter.on) requestAnimationFrame(() => typingMeter.painted(paneId, next));
        if (latestScreen) scheduleScreen();
      });
    };
    const scheduleScreen = () => {
      if (disposed) return;
      if (typingHere()) {
        // eco da tecla: já (o xterm desenha no próximo quadro)
        if (screenRaf) cancelAnimationFrame(screenRaf);
        screenRaf = 0;
        window.clearTimeout(screenTimer);
        screenTimer = undefined;
        if (!writing) pumpScreen();
        return;
      }
      if (screenRaf || screenTimer !== undefined) return;
      const wait = othersWait(typingElsewhere(Date.now()), performance.now() - lastWriteAt);
      if (wait > 0) {
        screenTimer = window.setTimeout(() => {
          screenTimer = undefined;
          scheduleScreen();
        }, wait);
        return;
      }
      screenRaf = requestAnimationFrame(() => {
        screenRaf = 0;
        pumpScreen();
      });
    };
    repairViewRef.current = () => {
      if (!lastScreen) return;
      repairPending = true;
      latestScreen = lastScreen;
      scheduleScreen();
      conn.refreshScreen(paneId);
    };

    const unsubClip = conn.onClipboard(paneId, (text) => {
      void copyText(text).then((ok) => flash(ok ? "Copiado pelo programa" : "O programa pediu para copiar, mas a cópia falhou"));
    });
    const applyScreen = (ev: ScreenEvent) => {
      if (term.cols !== ev.cols || term.rows !== ev.rows) {
        term.resize(ev.cols, ev.rows);
        setSize({ cols: ev.cols, rows: ev.rows });
        fit();
      }
      // O host mudou o tamanho por conta propria? Nao reenvia (anti-briga).
      const gov = governorRef.current;
      gov.hostSize({ cols: ev.cols, rows: ev.rows }, Date.now());
      // Com o web em foco, reajusta sozinho (1x a cada 3 s; 3x em 30 s = briga
      // com a GUI: para e mostra o botao).
      if (sizeModeRef.current === "fit" && gov.divergent && gov.autoRefit(Date.now(), document.hasFocus())) hostFit("auto");
      const nextDiv = sizeModeRef.current === "fit" && gov.divergent;
      if (nextDiv !== divergentNow) {
        divergentNow = nextDiv;
        setDivergent(nextDiv);
      }
      if (gov.fighting !== fightingNow) {
        fightingNow = gov.fighting;
        setFighting(gov.fighting);
      }
      if (!opened) {
        opened = true;
        hostFit("open");
      }
      const off = ev.offset ?? 0;
      const sb = ev.scrollback ?? 0;
      if (desired !== null && desired === off && timer === undefined) desired = null;
      if (off !== cur.offset || sb !== cur.scrollback || ev.rows !== cur.rows) {
        cur.offset = off;
        cur.scrollback = sb;
        cur.rows = ev.rows;
        setScroll({ offset: off, scrollback: sb, rows: ev.rows });
      }
      rawRowsRef.current = ev.text.split("\r\n");
      // Só redesenha o overlay quando placement/payload muda (evita re-render a cada poll).
      const imgs = ev.images?.length ? ev.images : [];
      const imgSig = imgs
        .map((im) => `${im.hash ?? ""}:${im.row},${im.col},${im.cols}x${im.rows},${im.z ?? 0},${im.mime},${im.data?.length ?? 0}`)
        .join("|");
      if (imgSig !== lastImgSig) {
        lastImgSig = imgSig;
        setTermImages(imgs);
      }
      // Mede a célula atual para posicionar o overlay das imagens.
      const scr = termElRef.current?.querySelector(".xterm-screen") as HTMLElement | null;
      if (scr && ev.cols > 0 && ev.rows > 0) {
        const cw = scr.offsetWidth / ev.cols;
        const ch = scr.offsetHeight / ev.rows;
        if (cw > 0 && ch > 0 && (Math.abs(cw - lastCellW) > 0.05 || Math.abs(ch - lastCellH) > 0.05)) {
          lastCellW = cw;
          lastCellH = ch;
          setCellPx({ w: cw, h: ch });
        }
      }
      // Histórico vertical = host. O xterm (Cursor) faz scrollIntoView no
      // textarea a cada frame; sem pin a caixa DOM sobe/desce sozinha.
      const box = scrollBoxRef.current;
      if (box) {
        const next = pinTermBoxScroll(box, fitsRef.current);
        if (box.scrollTop !== next.scrollTop) box.scrollTop = next.scrollTop;
        if (box.scrollLeft !== next.scrollLeft) box.scrollLeft = next.scrollLeft;
      }
      if (!gotScreenOnce) {
        gotScreenOnce = true;
        setGotScreen(true);
        markScreen(paneId); // tela de abertura: este terminal já apareceu
      }
    };
    const unsub = conn.onScreen(paneId, (ev) => {
      lastScreen = ev;
      if (latestScreen) typingMeter.skip();
      latestScreen = ev;
      scheduleScreen();
    });

    return () => {
      disposed = true;
      repairViewRef.current = () => {};
      unsub();
      unsubClip();
      window.clearTimeout(timer);
      window.clearTimeout(hostTimer);
      area.removeEventListener("wheel", onWheel, true);
      ro.disconnect();
      if (screenRaf) cancelAnimationFrame(screenRaf);
      window.clearTimeout(screenTimer);
      if (raf) cancelAnimationFrame(raf);
      el.removeEventListener("compositionend", markInput, true);
      el.removeEventListener("beforeinput", markTrustedInput, true);
      el.removeEventListener("input", markTrustedInput, true);
      el.removeEventListener("paste", onPaste, true);
      dataSub.dispose();
      selSub.dispose();
      linkProvider.dispose();
      screenEl?.removeEventListener("mousedown", onLinkMouseDown);
      screenEl?.removeEventListener("mouseup", markMouse);
      screenEl?.removeEventListener("mousemove", markMouse);
      hideLinkTip();
      rendererRef.current?.dispose();
      rendererRef.current = null;
      term.dispose();
      termRef.current = null;
    };
    // pane muda a cada `list`; so' o id recria o terminal.
  }, [conn, paneId, termGo]);

  // Tema / fonte / tamanho (configuracao salva ou pre-visualizacao).
  useEffect(() => {
    const term = termRef.current;
    if (!term) return;
    term.options.theme = withVisibleCursor(colors);
    term.options.fontFamily = cssFamily(family);
    // peso: a GUI usa font_bold do default-theme.json; o web herda (ou o do pane)
    term.options.fontWeight = eff.bold ? "bold" : "normal";
    term.options.fontWeightBold = eff.bold ? "800" : "bold";
    // Garante a fonte carregada e remede a celula (senao o xterm pode medir
    // com a reserva e ficar com ela).
    let alive = true;
    void document.fonts
      .load(`${term.options.fontSize ?? 14}px "${family.replace(/"/g, "")}"`)
      .then(() => {
        if (!alive || termRef.current !== term) return;
        const css = cssFamily(family);
        term.options.fontFamily = "monospace";
        term.options.fontFamily = css;
        rendererRef.current?.refreshAtlas();
        term.refresh(0, term.rows - 1);
        fitRef.current();
        // O renderizador mede a célula da fonte nova um pouco depois: sem
        // repetir, o grid ficava com as colunas da medida antiga e sobrava
        // uma faixa vazia à direita até trocar de aba (2026-11-29, 15px).
        requestAnimationFrame(() => alive && termRef.current === term && fitRef.current());
        for (const ms of [250, 1000]) {
          window.setTimeout(() => alive && termRef.current === term && fitRef.current(), ms);
        }
      })
      .catch(() => undefined);
    if (sizeMode === "fit") {
      // o grid se ajusta a' fonte (e nao o contrario)
      autoFitRef.current = false;
      preferredFontRef.current = fixedFont;
      term.options.fontSize = preferredFontRef.current;
    } else if (fixedFont > 0) {
      autoFitRef.current = false;
      preferredFontRef.current = fixedFont;
      term.options.fontSize = fixedFont;
    } else {
      autoFitRef.current = true;
    }
    fitRef.current();
    hostFitRef.current("font");
    if (DIAG) {
      const t = window.setTimeout(() => {
        const el = termElRef.current;
        const rows = el?.querySelector(".xterm-rows") as HTMLElement | null;
        const scr = el?.querySelector(".xterm-screen") as HTMLElement | null;
        const cs = rows ? getComputedStyle(rows) : null;
        const ctx = document.createElement("canvas").getContext("2d");
        const mw = (f: string) => {
          if (!ctx) return 0;
          ctx.font = f;
          return Math.round(ctx.measureText("rl0g@iIl1WWmm").width * 100) / 100;
        };
        void conn
          .api("/api/diag", {
            pane: paneId,
            chosen: eff.family,
            used: family,
            optionFontFamily: term.options.fontFamily,
            fontSize: term.options.fontSize,
            fontWeight: term.options.fontWeight,
            bold: eff.bold,
            computedFamily: cs?.fontFamily,
            computedWeight: cs?.fontWeight,
            domRenderer: !!rows,
            canvases: el?.querySelectorAll("canvas").length,
            check_jb: document.fonts.check('17px "JetBrains Mono"'),
            avail_jb: fontAvailable("JetBrains Mono"),
            avail_casc: fontAvailable("Cascadia Mono"),
            avail_fake: fontAvailable("Fonte Que Nao Existe"),
            w_jb: mw('32px "JetBrains Mono"'),
            w_casc: mw('32px "Cascadia Mono"'),
            w_consolas: mw("32px Consolas"),
            w_monospace: mw("32px monospace"),
            cell: scr && term.cols ? Math.round((scr.offsetWidth / term.cols) * 100) / 100 : 0,
          })
          .catch(() => undefined);
      }, 1500);
      return () => {
        alive = false;
        window.clearTimeout(t);
      };
    }
    return () => {
      alive = false;
    };
  }, [colors, family, fixedFont, paneId, sizeMode, eff.bold, termGo]);

  // Fechar o menu: só o GlassMenu (clique fora / Esc / item). Não ouvir
  // blur/mousedown aqui — no Mac o NSPopover do menu tira o foco do WebView
  // e o menu abria e sumia no mesmo instante.

  const gone = listLoaded && !pane;

  const title = pane ? paneLabel(pane) : `Terminal ${paneId}`;
  const cwd = pane ? shortCwd(pane.cwd, 4) : "";

  return (
    <section
      className={cn(
        origStyle
          ? cn("flex min-w-0 flex-1 flex-col overflow-hidden rounded-md border bg-bg-panel", focused ? "border-accent" : "border-border")
          : cn("flex min-w-0 flex-1 flex-col overflow-hidden bg-bg-term", focused && "rounded-b-md"),
        flashing && "animate-bt-flash",
      )}
      onMouseDownCapture={(e) => {
        if ((e.target as HTMLElement).closest("[data-no-drag]")) return;
        onFocus();
      }}
      onFocusCapture={onFocus}
      data-term-pane={paneId}
    >
      <header
        className={cn(
          "flex shrink-0 items-center gap-2 border-b border-border px-2",
          macWindowChrome ? "h-10 pl-[78px]" : "h-9",
        )}
        onMouseDown={(e) => {
          if (!macWindowChrome || e.button !== 0) return;
          if ((e.target as HTMLElement).closest("button,input,[data-no-drag]")) return;
          dragMacWindow();
        }}
        onDoubleClick={(e) => {
          if (!macWindowChrome) return;
          if ((e.target as HTMLElement).closest("button,input,[data-no-drag]")) return;
          zoomMacWindow();
        }}
        onContextMenu={(e) => {
          if (!onOrganize) return;
          e.preventDefault();
          onOrganize(e.clientX, e.clientY);
        }}
      >
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <div
            className={cn("flex min-w-0 shrink items-center gap-1.5", onHeaderDragStart && "cursor-grab active:cursor-grabbing")}
            draggable={!!onHeaderDragStart}
            onDragStart={onHeaderDragStart}
            onDragEnd={onHeaderDragEnd}
            title={
              onHeaderDragStart
                ? `${title}
Arraste para outra aba ou para a borda de outro terminal`
                : title
            }
          >
            {onHeaderDragStart && <GripVertical size={14} className="shrink-0 text-text-3" />}
            {pane && <KindIcon pane={pane} />}
            <div className="min-w-0 max-w-[16rem] truncate text-[13px] font-semibold text-text-1">{title}</div>
          </div>
          {pane?.cwd && !readOnly && (
            <LocationBar
              conn={conn}
              cwd={cwdPath(pane.cwd).path}
              shown={cwd}
              onGo={(dest) => {
                if (onAgentFolder?.(dest)) return;
                const q = dest.includes(" ") || dest.includes('"') ? `"${dest.replace(/"/g, "")}"` : dest;
                if (!conn.send(paneId, `cd ${q}\r`)) flash("Sem conexão com o terminal");
              }}
            />
          )}
        </div>
        {agent && (
          <span
            className="flex shrink-0 items-center gap-1.5 rounded-full bg-status-warn/15 py-0.5 pl-2 pr-0.5 text-[11px] font-semibold text-status-warn ring-1 ring-status-warn/40"
            title={`Agente aguardando resposta (${reasonLabel(agent)}). Digitar no terminal limpa o aviso.`}
          >
            <span className="relative inline-flex h-2 w-2">
              <span className="absolute inset-0 animate-ping rounded-full bg-status-warn opacity-60" />
              <span className="relative inline-flex h-2 w-2 rounded-full bg-status-warn" />
            </span>
            aguardando
            {onDismissAgent && (
              <button className="rounded-full p-0.5 hover:bg-status-warn/20" title="Dispensar aviso" onClick={onDismissAgent}>
                <X size={11} />
              </button>
            )}
          </span>
        )}
        {cq.items.length > 0 && <QuestionsChip count={cq.items.length} open={qOpen} onClick={() => setQOpen(!qOpen)} />}
        <QuotaResumeChip pane={paneId} />
        {!REMOTE && <ClaudeStudioChip conn={conn} pane={paneId} readOnly={readOnly} onMessage={flashLong} />}
        {usage && (
          <PaneUsageBadge
            usage={usage}
            heavy={usageHeavy}
            readOnly={readOnly}
            onRestart={() => setRestartOpen(true)}
            onHandoff={() => setHandoffOpen(true)}
          />
        )}
        <div className="bt-termbar">
        {size && (
          <span
            className="px-2 font-mono text-[11px] text-text-3"
            title="Tamanho do pane no Beth Studio (colunas × linhas)"
          >
            {size.cols}×{size.rows}
          </span>
        )}
        <button
            className="text-[11px] font-semibold"
            title="Diminuir a fonte (A−)"
            onClick={() => stepFont(-1)}
          >
            A−
          </button>
          <button
            className={cn(
              "min-w-[38px] font-mono text-[11px]",
              fixedFont ? "text-text-1" : "text-text-3",
            )}
            title={
              sizeMode === "fit"
                ? "Tamanho da fonte (o terminal se ajusta à janela)"
                : fixedFont
                  ? "Tamanho fixo — clique para voltar ao automático (ajustar à área)"
                  : "Automático (ajusta à área)"
            }
            onClick={() => paneFont > 0 && setPane(conn, paneId, { font_size: 0 }).catch((e: Error) => flash(`Erro: ${e.message}`))}
          >
            {fontSizeLabel(fixedFont)}
          </button>
          <button
            className="text-[11px] font-semibold"
            title="Aumentar a fonte (A+)"
            onClick={() => stepFont(+1)}
          >
            A+
          </button>
        {!REMOTE && (
          <>
          <button
            className={cn("disabled:cursor-not-allowed", sizeMode === "fit" && "bt-on")}
            disabled={readOnly || (!aloneInHost && !onAskSeparate)}
            title={
              !aloneInHost
                ? "Este terminal está num split no BethStudio. Clique para separá-lo numa aba própria (na mesma janela) e então ajustar à janela."
                : readOnly
                  ? "Ajustar à janela: indisponível em somente leitura"
                  : "Ajustar à janela: o terminal (também no Beth Studio) muda de colunas×linhas para caber aqui"
            }
            onClick={() =>
              !aloneInHost ? onAskSeparate?.() : setPane(conn, paneId, { size_mode: "fit" }).catch((e: Error) => flash(`Erro: ${e.message}`))
            }
          >
            <Maximize2 size={13} />
          </button>
          <button
            className={cn(sizeMode === "host" && "bt-on")}
            title="Manter tamanho do terminal: mantém as colunas × linhas atuais; a fonte se ajusta ao painel"
            onClick={() => aloneInHost && setPane(conn, paneId, { size_mode: "host" }).catch((e: Error) => flash(`Erro: ${e.message}`))}
          >
            <Monitor size={13} />
          </button>
          </>
        )}
        {onNewSplit && !readOnly && (
          <button
            title="Dividir: abrir mais um terminal à direita, abaixo, acima ou à esquerda"
            onClick={(e) => {
              const r = e.currentTarget.getBoundingClientRect();
              onNewSplit(undefined, r.left, r.bottom + 2);
            }}
          >
            <Grid2x2 size={14} />
          </button>
        )}
        {chat && <ChatModeSwitch mode={chat.mode} onMode={chat.onMode} />}
        {agentNote && (
          <button title="Nota do agente: progresso, decisões e próximos passos (.beth/notas.md)" className={cn(noteOpen && "bt-on")} onClick={() => setNoteOpen(!noteOpen)}>
            <NotebookPen size={14} />
          </button>
        )}
        {onSpeak && !readOnly && (
          <button title="Falar (microfone): ditar um texto para este terminal" onClick={onSpeak}>
            <Mic size={14} />
          </button>
        )}
        {listen && <ListenButton pane={paneId} chatOpen={!!chat && chat.mode !== "terminal"} />}
        {pane?.kind === "ssh" && (
          <button
            title={
              pane.ssh_host_id
                ? "Abrir transferência de arquivos (SFTP) numa janela separada"
                : "SFTP: este terminal SSH não está ligado a um host salvo"
            }
            onClick={() => void openSftp()}
            disabled={!pane.ssh_host_id}
          >
            <FolderOpen size={14} />
          </button>
        )}
        <button title="Aparência: tema, fonte e tamanho" className={cn(showLook && "bt-on")} onClick={() => {
            // fechar pelo botao tambem descarta a pre-visualizacao (senao o
            // tema so' de passar o mouse ficava na tela ate' trocar de aba)
            if (showLook) setPreview(null);
            setShowLook(!showLook);
          }}
        >
          <Palette size={14} />
        </button>
        <button
          title="Reparar visualização: reconstrói só a tela deste painel, sem interromper o aplicativo"
          onClick={() => repairViewRef.current()}
          disabled={!gotScreen}
        >
          <RefreshCw size={14} />
        </button>
        <button title="Copiar seleção" onClick={doCopy} disabled={!hasSelection}>
          <Copy size={14} />
        </button>
        <button title={readOnly ? "Colar (desabilitado: somente leitura)" : "Colar no terminal"} onClick={doPaste} disabled={readOnly || gone}>
          <ClipboardPaste size={14} />
        </button>
        {onDetach && (
          <button title="Destacar em janela (o terminal continua rodando)" onClick={onDetach}>
            <AppWindow size={14} />
          </button>
        )}
        {onAttach && (
          <button title="Encaixar de volta no Beth Studio" onClick={onAttach}>
            <PanelTopOpen size={14} />
          </button>
        )}
        {canClose && (
          <button title="Fechar visualização (o terminal continua rodando)" onClick={() => {
              stopListeningTo(paneId);
              onClose();
            }}
          >
            <X size={14} />
          </button>
        )}
        </div>
      </header>

      <div ref={split.boxRef} className={cn("flex min-h-0 flex-1", chat?.mode === "both" && split.stacked && "flex-col")}>
      <div
        ref={areaRef}
        className={cn("relative min-h-0 min-w-0 flex-1 overflow-hidden", chat?.mode === "both" && split.stacked && "min-h-[120px]")}
        style={{ background: colors.background }}
        onContextMenu={(e) => {
          e.preventDefault();
          const selText = termRef.current?.getSelection() ?? "";
          const route = routeSelection(selText, paneCtxRef.current);
          setMenuRoute(route);
          if (selText.trim()) {
            // diagnóstico: o que o menu entendeu (nunca o texto selecionado)
            void conn
              .api("/api/log", { msg: `menu: ${selText.length} caracteres selecionados -> ${route ? route.kind : "nada"}` })
              .catch(() => undefined);
          }
          setMenu({ x: e.clientX, y: e.clientY });
        }}
        onMouseDown={() => {
          // clique no terminal (fora do painel, que para o evento) fecha temas
          if (showLook) {
            setPreview(null);
            setShowLook(false);
          }
        }}
        onDragOver={(e) => {
          // arquivo/imagem vindo do Explorer (nao um terminal arrastado)
          if (!e.dataTransfer.types.includes("Files") || e.dataTransfer.types.includes(PANE_MIME) || readOnly) return;
          e.preventDefault();
          e.dataTransfer.dropEffect = "copy";
          setFileOver(true);
        }}
        onDragLeave={() => setFileOver(false)}
        onDrop={(e) => {
          if (!e.dataTransfer.types.includes("Files") || e.dataTransfer.types.includes(PANE_MIME)) return;
          e.preventDefault();
          setFileOver(false);
          const files = Array.from(e.dataTransfer.files).slice(0, MAX_PENDING_IMAGES);
          void offerOrSendFiles(files);
        }}
      >
        {fileOver && (
          <div className="pointer-events-none absolute inset-2 z-30 flex items-center justify-center rounded-md border-2 border-dashed border-accent bg-accent/20">
            <span className="rounded bg-bg-card px-3 py-1.5 text-[12px] text-text-1 shadow">
              Solte para colar: imagem entra na pré-visualização (várias); outro arquivo vira cópia — o caminho vai ao terminal
            </span>
          </div>
        )}
        {pendingImages.length > 0 && (
          <ImagePastePreview
            images={pendingImages}
            busy={pasteBusy}
            onRemove={removePendingImage}
            onCancel={clearPendingImages}
            onSend={() => void confirmPendingImages()}
            onAddFiles={(files) => void offerOrSendFiles(files)}
            onSendAndDisable={
              readOnly
                ? undefined
                : () => {
                    void conn.api("/api/settings/paste-image-preview", { enabled: false }).catch(() => undefined);
                    void confirmPendingImages();
                  }
            }
          />
        )}
        <div
          ref={scrollBoxRef}
          className="absolute inset-0 flex overflow-x-auto overflow-y-hidden"
          onScroll={(e) => {
            const el = e.currentTarget;
            const next = pinTermBoxScroll(el, fitsRef.current);
            if (el.scrollTop !== next.scrollTop) el.scrollTop = next.scrollTop;
            if (el.scrollLeft !== next.scrollLeft) el.scrollLeft = next.scrollLeft;
          }}
        >
          <div className="relative shrink-0">
            <div ref={termElRef} className="select-text p-1.5" />
            {/* Kitty / iTerm2: imagens no terminal (como no Ghostty). */}
            {termImages.length > 0 && (
              <div className="pointer-events-none absolute inset-0 z-[5] overflow-hidden p-1.5" aria-hidden>
                {termImages.map((im, i) => {
                  // WebView2 (Windows) e WKWebView (Mac): data URL com mime explícito.
                  const mime = im.mime && im.mime.startsWith("image/") ? im.mime : "image/png";
                  if (!im.data) return null;
                  return (
                    <img
                      key={im.hash || `${im.row}-${im.col}-${im.cols}x${im.rows}-${i}`}
                      src={`data:${mime};base64,${im.data}`}
                      alt=""
                      draggable={false}
                      className="absolute max-w-none"
                      style={{
                        left: im.col * cellPx.w,
                        top: im.row * cellPx.h,
                        width: Math.max(1, im.cols) * cellPx.w,
                        height: Math.max(1, im.rows) * cellPx.h,
                        zIndex: 5 + (im.z ?? 0),
                        objectFit: "fill",
                      }}
                    />
                  );
                })}
              </div>
            )}
          </div>
        </div>
        {!gotScreen && !gone && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center text-text-2">Carregando a tela do terminal…</div>
        )}
        {gone && (
          <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-bg-body/80 text-text-1">
            <div>Este terminal não existe mais no BethStudio.</div>
            {canClose && (
              <button className="rounded bg-accent px-3 py-1.5 text-white hover:bg-accent-hover" onClick={onClose}>
                Remover daqui
              </button>
            )}
          </div>
        )}
        {scroll.scrollback > 0 && (
          <ScrollBar offset={scroll.offset} scrollback={scroll.scrollback} rows={scroll.rows} onScrollTo={(o) => scrollToRef.current(o)} />
        )}
        {scroll.offset > 0 && (
          <button
            type="button"
            className="absolute bottom-3 right-6 z-30 flex items-center gap-1.5 rounded-full bg-accent px-3 py-1.5 text-[12px] text-white shadow-lg hover:bg-accent-hover"
            onClick={() => scrollToRef.current(0)}
            title="Voltar para a tela ao vivo"
          >
            <ArrowDownToLine size={14} />
            Voltar ao fim
            <span className="opacity-75">({scroll.offset} linhas acima)</span>
          </button>
        )}
        {scroll.offset > 0 && gotScreen && (
          <div
            className="pointer-events-none absolute left-3 top-2 z-20 max-w-[min(420px,70%)] rounded bg-bg-card/95 px-2 py-1 text-[11px] text-text-2 shadow ring-1 ring-border"
            title="Apps em tela cheia (Claude Code etc.) redesenham a tela; o histórico pode parecer misturado. A vista fica fixa enquanto você rola."
          >
            Histórico de tela cheia pode parecer misturado — use Voltar ao fim para a tela ao vivo
          </div>
        )}
        {showLook && (
          <AppearancePanel
            conn={conn}
            paneId={paneId}
            catalog={catalog}
            settings={settings}
            eff={eff}
            onPreview={setPreview}
            onClose={() => {
              setPreview(null);
              setShowLook(false);
            }}
            onMessage={flash}
          />
        )}
        {smallGrid && gotScreen && paneFont > 0 && sizeMode === "host" && (
          <button
            className="absolute bottom-3 left-3 z-20 rounded bg-bg-card/95 px-2 py-0.5 text-[11px] text-text-2 shadow ring-1 ring-border hover:text-text-1"
            onClick={() => setPane(conn, paneId, { font_size: 0 }).catch((e: Error) => flash(`Erro: ${e.message}`))}
            title="A fonte fixa deixa o terminal pequeno nesta área"
          >
            Clique em {paneFont}px para ajustar à janela
          </button>
        )}
        {divergent && sizeMode === "fit" && gotScreen && (
          <button
            className="absolute right-6 top-2 z-20 rounded bg-bg-card/95 px-2 py-0.5 text-[11px] text-text-1 shadow ring-1 ring-border hover:bg-bg-hover"
            title={
              fighting
                ? "A GUI também está mudando o tamanho deste terminal. Clique para ajustar de novo a esta janela."
                : "O tamanho foi mudado no Beth Studio; clique para ajustar de novo a esta janela"
            }
            onClick={() => hostFitRef.current("manual")}
          >
            Reajustar a esta janela
          </button>
        )}
        {noFit && gotScreen && !noFitHidden && sizeMode === "host" && scroll.offset === 0 && (
          <div className="absolute left-2 top-2 z-20 flex items-center gap-1.5 whitespace-nowrap rounded bg-bg-card/95 py-0.5 pl-2 pr-0.5 text-[11px] text-status-warn shadow ring-1 ring-border">
            <span
              title={`${noFit.cols} colunas × ${noFit.rows} linhas não cabem nesta área${
                autoFitRef.current ? " nem com a fonte mínima" : " com o tamanho de fonte fixo escolhido"
              }. Role horizontalmente para ver o resto, ou ajuste à janela.`}
            >
              Não cabe ({noFit.cols}×{noFit.rows})
            </span>
            {aloneInHost && (
              <button
                className="rounded bg-accent px-1.5 py-0.5 text-white hover:bg-accent-hover"
                onClick={() => setPane(conn, paneId, { size_mode: "fit" }).catch((e: Error) => flash(`Erro: ${e.message}`))}
                title="Redimensiona o terminal no host para caber nesta área"
              >
                Ajustar à janela
              </button>
            )}
            {onSolo && (
              <button
                className="rounded bg-accent px-1.5 py-0.5 text-white hover:bg-accent-hover"
                onClick={onSolo}
                title="Abrir este terminal sozinho numa aba nova"
              >
                Abrir sozinho
              </button>
            )}
            <button className="rounded p-0.5 text-text-3 hover:text-text-1" title="Esconder aviso" onClick={() => setNoFitHidden(true)}>
              <X size={12} />
            </button>
          </div>
        )}
        {agentNote && noteOpen && <AgentNotePanel conn={conn} paneId={paneId} onClose={() => setNoteOpen(false)} />}
        {qOpen && cq.items.length > 0 && (
          <QuestionsPanel
            conn={conn}
            pane={paneId}
            title={pane?.title}
            items={cq.items}
            qkey={cq.key}
            onClose={() => setQOpen(false)}
            onSent={flash}
          />
        )}
        {overlay}
        {listen && <ListenOverlay pane={paneId} chat={chat?.mode === "chat"} />}
        {chat && chat.mode === "chat" && (
          <ChatView
            conn={conn}
            pane={paneId}
            mode="chat"
            waiting={chat.waiting}
            agent={chat.agent} session={chat.session} title={usage?.agent?.title}
            changes={chat.changes}
            paths={paneCtxRef.current}
            onOpenFile={onOpenFile}
            onOpenFolder={onOpenFolder}
            shortcuts={settings?.shortcuts}
            readOnly={readOnly}
            queue={msgQueue && !readOnly ? { view: msgQueue.view, onView: msgQueue.onView, onOpen: () => queueFocusRef.current() } : undefined}
            onShowTerminal={() => {
              chat.onMode("terminal");
              window.setTimeout(() => termRef.current?.focus(), 50);
            }}
            className="absolute inset-0 z-[35]"
          />
        )}
        {toast && (
          <div className="pointer-events-none absolute bottom-3 left-1/2 -translate-x-1/2 rounded bg-bg-card px-3 py-1.5 text-text-1 shadow-lg ring-1 ring-border">
            {toast}
          </div>
        )}
      </div>
      {chat && chat.mode === "both" && (
        <>
          <div {...split.dividerProps} />
          <ChatView
            conn={conn}
            pane={paneId}
            mode="both"
            waiting={chat.waiting}
            agent={chat.agent} session={chat.session} title={usage?.agent?.title}
            changes={chat.changes}
            paths={paneCtxRef.current}
            onOpenFile={onOpenFile}
            onOpenFolder={onOpenFolder}
            shortcuts={settings?.shortcuts}
            readOnly={readOnly}
            queue={msgQueue && !readOnly ? { view: msgQueue.view, onView: msgQueue.onView, onOpen: () => queueFocusRef.current() } : undefined}
            onShowTerminal={() => termRef.current?.focus()}
            className={cn("shrink-0", split.stacked ? "min-h-[180px]" : "min-w-[260px]")}
            style={split.stacked ? { height: `${split.pct}%` } : { width: `${split.pct}%` }}
          />
        </>
      )}
      </div>

      {hibernate && !readOnly && <HibernateStrip hib={hibernate} />}

      {msgQueue && !readOnly && (
        <MsgQueueStrip
          conn={conn}
          pane={paneId}
          view={msgQueue.view}
          onView={msgQueue.onView}
          focusSignal={queueFocusN}
          onFocusTerm={() => termRef.current?.focus()}
          onError={flash}
        />
      )}

      {menu && (
        <GlassMenu x={menu.x} y={menu.y} onClose={() => setMenu(null)} className="min-w-[230px]">
          {onNewSplit && !readOnly && (
            <>
              {SPLIT_ZONES.map((z) => (
                <MenuItem
                  key={z}
                  icon={ZONE_ICON[z]}
                  symbol={z === "right" || z === "left" ? "panel-right" : "panel-bottom"}
                  label={`${ZONE_LABEL[z]}…`}
                  onClick={() => {
                    const m = menu;
                    setMenu(null);
                    onNewSplit(z, m.x, m.y);
                  }}
                />
              ))}
              <MenuRule />
            </>
          )}
          {menuRoute && (
            <>
              {routeActions(menuRoute).map((a) => (
                <MenuItem
                  key={a.action}
                  icon={a.action === "link" ? <ExternalLink size={14} /> : a.action === "file" || a.action === "default" ? <FileText size={14} /> : <FolderOpen size={14} />}
                  symbol={a.action === "link" ? "link" : "folder-input"}
                  label={a.label}
                  onClick={() => {
                    const r = menuRoute;
                    setMenu(null);
                    void runMenuLink(r, a.action, termRef.current?.getSelection() ?? "");
                  }}
                />
              ))}
              <MenuRule />
            </>
          )}
          {chat && (
            <>
              {(["terminal", "chat", "both"] as ChatMode[]).map((m) => (
                <MenuItem
                  key={m}
                  icon={<MessagesSquare size={14} />}
                  label={`Visão: ${MODE_LABEL[m]}${chat.mode === m ? " (atual)" : ""}`}
                  onClick={() => {
                    setMenu(null);
                    chat.onMode(m);
                  }}
                />
              ))}
              <MenuRule />
            </>
          )}
          <MenuItem
            icon={<Copy size={14} />}
            symbol="copy"
            label="Copiar"
            disabled={!hasSelection}
            onClick={() => {
              setMenu(null);
              void doCopy();
            }}
          />
          <MenuItem
            icon={<ClipboardPaste size={14} />}
            symbol="paste"
            label="Colar"
            disabled={readOnly || gone}
            onClick={() => {
              setMenu(null);
              void doPaste();
            }}
          />
          <MenuItem
            icon={<TextSelect size={14} />}
            symbol="text-select"
            label="Selecionar tudo"
            onClick={() => {
              setMenu(null);
              termRef.current?.selectAll();
            }}
          />
          <MenuRule />
          <MenuItem
            icon={<ScrollText size={14} />}
            symbol="copy"
            label="Copiar histórico"
            onClick={() => {
              setMenu(null);
              void doCopyHistory();
            }}
          />
          <MenuItem
            icon={<Save size={14} />}
            symbol="save"
            label="Salvar histórico…"
            onClick={() => {
              setMenu(null);
              void doSaveHistory();
            }}
          />
          <MenuItem
            icon={<Camera size={14} />}
            symbol="copy"
            label="Copiar print do terminal"
            onClick={() => {
              setMenu(null);
              void doCopyShot();
            }}
          />
          <MenuItem
            icon={<Camera size={14} />}
            symbol="save"
            label="Salvar print…"
            onClick={() => {
              setMenu(null);
              void doSaveShot();
            }}
          />
          {!readOnly && (
            <>
              <MenuRule />
              <MenuItem
                icon={<Eraser size={14} />}
                symbol="trash"
                label="Limpar histórico"
                title="Apaga o histórico (o que rolou para cima) deste terminal no Beth Studio. A tela visível fica; para limpá-la, cls ou clear no shell."
                onClick={() => {
                  setMenu(null);
                  void doClearHistory();
                }}
              />
              {usage?.agent?.resume && (
                <MenuItem
                  icon={<RotateCw size={14} />}
                  symbol="rotate-cw"
                  label={`Reiniciar sessão do ${agentTitle(usage.agent.agent)}…`}
                  onClick={() => {
                    setMenu(null);
                    setRestartOpen(true);
                  }}
                />
              )}
              {hibernate && (
                <MenuItem
                  icon={<Moon size={14} />}
                  symbol="moon"
                  label={hibernate.never ? "Permitir hibernar este terminal" : "Nunca hibernar este terminal"}
                  title="Hibernar agentes parados (Configurações > Sessões e processos): este terminal fica de fora"
                  onClick={() => {
                    setMenu(null);
                    hibernate.onNever(!hibernate.never);
                  }}
                />
              )}
              {canHandoff(usage) && (
                <MenuItem
                  icon={<FileText size={14} />}
                  symbol="file-text"
                  label="Nova sessão com handoff…"
                  title="Pede ao Claude um arquivo HANDOFF com onde parou, digita /clear e continua numa sessão nova a partir do arquivo"
                  onClick={() => {
                    setMenu(null);
                    setHandoffOpen(true);
                  }}
                />
              )}
            </>
          )}
          {onAskSeparate && !aloneInHost && (
            <MenuItem
              icon={<Maximize2 size={14} />}
              symbol="app-window"
              label="Separar no Beth Studio para ajustar à janela…"
              onClick={() => {
                setMenu(null);
                onAskSeparate();
              }}
            />
          )}
          {onAskKill && (
            <>
              <MenuRule />
              <MenuItem
                icon={<Power size={14} />}
                symbol="power"
                label="Encerrar terminal…"
                danger
                onClick={() => {
                  setMenu(null);
                  onAskKill();
                }}
              />
            </>
          )}
          {onOrganize && (
            <MenuItem
              icon={<LayoutGrid size={14} />}
              symbol="layout-grid"
              label="Organizar este terminal…"
              onClick={() => {
                const m = menu;
                setMenu(null);
                onOrganize(m.x, m.y);
              }}
            />
          )}
        </GlassMenu>
      )}

      {restartOpen && (
        <RestartSessionDialog
          conn={conn}
          pane={paneId}
          usage={usage}
          working={usageWorking}
          onDone={(msg) => flash(msg)}
          onClose={() => {
            setRestartOpen(false);
            termRef.current?.focus();
          }}
        />
      )}

      {handoffOpen && (
        <HandoffDialog
          conn={conn}
          pane={paneId}
          usage={usage}
          working={usageWorking}
          onDone={(msg) => flash(msg)}
          onClose={() => {
            setHandoffOpen(false);
            termRef.current?.focus();
          }}
        />
      )}

      {pasteOpen && (
        <PasteDialog
          onCancel={() => setPasteOpen(false)}
          onSend={(text) => {
            setPasteOpen(false);
            sendPaste(text);
            termRef.current?.focus();
          }}
        />
      )}
    </section>
  );
}
