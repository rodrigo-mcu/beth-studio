import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore, type ReactNode } from "react";
import { AlertTriangle, Lock, PanelLeftOpen, X } from "lucide-react";
import { onScreenThrottled } from "@/lib/typingPriority";
import { WorktreePanel } from "@/components/WorktreePanel";

import { shortCwd } from "@/lib/panes";
import { Connection } from "@/lib/connection";
import { reportDiag, setDiagSender } from "@/lib/diagReport";
import { loadCatalog } from "@/lib/appearance";
import type { PaneInfo, SettingsEvent, StatusEvent } from "@/lib/types";
import * as L from "@/lib/layout";
import { beginExternalPaneDrag, dispatchPaneDrag, dragEndedOutside, endDrag, startPaneDrag, useDrag } from "@/lib/dnd";
import { pointInPage, shouldCloseAfterDrop, toCssPoint } from "@/lib/termDrop";
import { Sidebar, type SidebarMode } from "@/components/Sidebar";
import { TerminalView } from "@/components/TerminalView";
import { IconButton } from "@/components/IconButton";
import { ListenDock } from "@/components/Listen";
import { TabBar } from "@/components/TabBar";
import { sessionNameSuggestions } from "@/lib/tabSessionName";
import { claudePaneOfTab, renameAgentSession, renameNotice, renameTooltip, sessionNameForTab } from "@/lib/sessionRename";
import { buildStudioActions } from "@/components/StudioActions";
import { SysMeter } from "@/components/SysMeter";
import { LimitMeter } from "@/components/LimitMeter";
import { limitMeterInSidebar, useLimitMeter } from "@/lib/usageLimitsPref";
import { AiAccountsPanel, AiAccountsRail } from "@/components/AiAccounts";
import { useAiAccountsPref } from "@/lib/aiAccountsPref";
import { HostBanner } from "@/components/HostBanner";
import { ConfigNoticeBanner } from "@/components/ConfigNoticeBanner";
import { hostBanner } from "@/lib/hostBanner";
import { RestoreBanner } from "@/components/RestoreBanner";
import { createLayoutSaver } from "@/lib/layoutSave";
import { ResumeBanner } from "@/components/ResumeBanner";
import { AgentProcsBell } from "@/components/AgentProcsBanner";
import { PonteRegBanner } from "@/components/PonteRegBanner";
import { CpuHogsBell } from "@/components/CpuHogsBell";
import { InboxBell } from "@/components/InboxBell";
import { CpuLimitButton } from "@/components/CpuLimitButton";
import { RamLimitButton } from "@/components/RamLimitButton";
import { restoreBanner } from "@/lib/restoreBanner";
import { GoneLeaf, SplitView } from "@/components/SplitView";
import { PaneMenu, type PaneMenuActions } from "@/components/PaneMenu";
import { SearchPalette } from "@/components/SearchPalette";
import { TerminalGrid } from "@/components/TerminalGrid";
import type { ResultActions } from "@/components/SearchResults";
import { useSearch } from "@/lib/useSearch";
import { SettingsDialog } from "@/components/SettingsDialog";
import { CHAT_STATE_EVENT } from "@/lib/chatPrefs";
import { OPEN_CLAUDE_STUDIO } from "@/lib/claudeStudioHook";
import type { SettingsSection } from "@/lib/settingsSection";
import { startSettingsRelay } from "@/lib/settingsRelay";
import { chooseCstTab } from "@/lib/claudeRouter";
import { OPEN_ROUTER_STATS, STATS_WINDOW_FAILED, loadSettingsWindow, onSettingsMessage, parseSettingsEvent, saveSettingsWindow, settingsChannel, type SettingsMessage } from "@/lib/settingsWindow";
import { TaskManager } from "@/components/TaskManager";
import { IdleTerminals } from "@/components/IdleTerminals";
import { LimitStoppedDialog } from "@/components/LimitStoppedDialog";
import { PonteMensagens } from "@/components/PonteMensagens";
import { ToolsMenu } from "@/components/ToolsMenu";
import { RouterStatsDialog } from "@/components/RouterStatsPage";
import { AgentGroups } from "@/components/AgentGroups";
import { SessionSearch } from "@/components/SessionSearch";
import { ToolBoundary } from "@/components/ToolBoundary";
import { ProcsAlertBell } from "@/components/ProcsAlertBell";
import { NewTerminalDialog } from "@/components/NewTerminalDialog";
import { GitTasksDialog } from "@/components/GitTasksDialog";
import { GitShipDialog } from "@/components/GitShipDialog";
import { useGitTasksEnabled } from "@/lib/useGitTasks";
import { EmptyTabBoard } from "@/components/EmptyTabBoard";
import { StartPage } from "@/components/StartPage";
import { HomeTab } from "@/components/HomeTab";
import { homeOnStart } from "@/lib/home";
import { applyStartTabsRequest, layoutIsEmpty, type StartView } from "@/lib/startPage";
import { SplitShellMenu } from "@/components/SplitShellMenu";
import { FilePreviewPanel } from "@/components/FilePreviewPanel";
import { GitDiffPanel } from "@/components/GitDiffPanel";
import { FolderBrowser, type FolderBrowserMode } from "@/components/FolderBrowser";
import { UNTITLED_PATH } from "@/lib/folderBrowser";
import { StartupOverlay } from "@/components/StartupOverlay";
import { folderKey, paneFolder } from "@/lib/worktree";
import { glassPlateFields, nativeGlassPlates, toggleFolderPanel } from "@/lib/sidebarFrame";
import { shellVibrancyOn } from "@/lib/appearanceTune";
import { installLinkGuard } from "@/lib/links";
import { SshScreen, type ToolKind } from "@/components/SshScreen";
import { TopResizeEdges } from "@/components/WindowControls";
import { AppTitle } from "@/components/AppTitle";
import { TooltipLayer } from "@/components/TooltipLayer";
import { dragMacWindow, isFrameless, isMacOS, isMacTitlebar, isWinAcrylicHost, useWindowState, winCommand, zoomMacWindow } from "@/lib/windowFrame";
import { isRemote, openRemoteTab } from "@/lib/remote";
import { applyTypingMeter, flushTypingMeter, readTypingMeterPref, TYPING_METER_KEY } from "@/lib/typingMeter";
import { RemoteConnectedBadge } from "@/components/RemoteStudioSection";
import { returnFocus, withTabFocus } from "@/lib/termFocus";
import { sameShellId, splitAround, splitSpawn, type SplitZone } from "@/lib/splitSpawn";
import { restartPane } from "@/lib/restartPane";
import { watchBackground, watchSet } from "@/lib/watchSet";
import { setOriginalStyle, useOriginalStyle } from "@/lib/uiStyle";
import { Loader2 } from "lucide-react";
import { KillDialog, type KillMode } from "@/components/KillDialog";
import { SeparateDialog } from "@/components/SeparateDialog";
import { SpeakDialog } from "@/components/SpeakDialog";
import { CHAT_DICTATE, parseSpeakRequest, SPEAK_REQUEST } from "@/lib/chatCompose";
import { MIC_TAKEN, micOwner } from "@/lib/speakSession";
import { OPEN_SETTINGS } from "@/components/Dictation";
import { placeOf, speakTarget, type Place } from "@/lib/speakTarget";
import { ZoomBadge } from "@/components/ZoomBadge";
import { useAgentAlerts, useNotifyPrefs, useQuotaStopAlerts } from "@/lib/notify";
import { useAgentInbox } from "@/lib/useInbox";
import { inboxList, unreadCount } from "@/lib/inbox";
import { onScreenPanes } from "@/lib/termGrid";
import { useQuotaResume } from "@/lib/quotaResumeHook";
import { aloneInHostTab } from "@/lib/hostFit";
import { paneLabel } from "@/lib/panes";
import { pausaActive, pausaPanes, type PausaView } from "@/lib/pausa";
import { PausaDialog } from "@/components/PausaDialog";
import { queuePhase, queueReports, type QueueView } from "@/lib/msgQueue";
import { HIB_EMPTY, hibReports, type HibView } from "@/lib/hibernate";
import { agentHookFor, noteAgentHooks } from "@/lib/agentPhase";
import { effectiveMode, EMPTY_CHAT_STATE, toggleMode, type ChatMode, type ChatState } from "@/lib/chat";
import { displayName, paneIdentity } from "@/lib/paneIdentity";
import { AGENT_COMMAND, agentFolder, screenLooksWorking, spawnCwd } from "@/lib/agents";
import { cn } from "@/lib/utils";
import { eventMatches, shortcutOf } from "@/lib/shortcut";
import { useCatalog } from "@/lib/appearance";
import { papelCommand, usePapeis } from "@/lib/usePapeis";
import { applyUI, savedUIColors, uiCSSPayload, type UIColors } from "@/lib/uiTheme";

// Um socket por pagina (fora do React: o StrictMode monta duas vezes).
const conn = new Connection();
setDiagSender((b) => conn.api("/api/log/event", b));
// Qualquer link http(s) da propria UI (inclusive futuros paineis) abre so'
// no navegador padrao do sistema, nunca dentro da janela do app (caminho
// unico, ver lib/links.ts).
installLinkGuard(conn);
// Temas, fontes, configuracoes e organizacao salvas (web-settings.json).
void loadCatalog(conn);
const requestShells = () => conn.requestShells();

const OLD_VIEWS_KEY = "bethstudio-web.views"; // organizacao antiga (so' migracao)
const MODE_KEY = "bethstudio-web.sidebar";

/** Tira o open= da URL depois do primeiro uso: um F5 não deve repetir o pedido. */
function clearOpenParam() {
  try {
    const u = new URL(window.location.href);
    if (!u.searchParams.has("open")) return;
    u.searchParams.delete("open");
    window.history.replaceState(null, "", u.pathname + u.search + u.hash);
  } catch {
    /* sem history: o open= só se repetiria no próximo F5 */
  }
}

/** Quem pediu a próxima mudança de layout (para o registro de terminal que muda de aba). */
let moveWhy = "";
const why = (s: string) => {
  moveWhy = s;
};

/** Diagnóstico: uma linha "layout: …" no log do Studio (e no host-life.log nas versões novas). */
function logLayout(conn: Connection, text: string) {
  const msg = `layout: ${text}`;
  console.info(msg);
  void conn.api("/api/log", { msg }).catch(() => undefined);
}

/** Diagnóstico (vai para o host-life.log): terminal que saiu de uma aba para outra, e por quê. */
function logMoves(conn: Connection, prev: L.Layout, next: L.Layout) {
  const reason = moveWhy || "não identificada";
  moveWhy = "";
  for (const m of L.movedPanes(prev, next)) {
    logLayout(conn, `terminal ${m.pane} saiu da aba “${m.from}” para “${m.to}”${m.fromEmpty ? " (a aba de origem ficou vazia)" : ""}; origem: ${reason}`);
  }
}

function openParam(): number[] {
  return L.parseOpenParam(new URLSearchParams(window.location.search).get("open"));
}

function oldViews(): number[] {
  try {
    const ids = JSON.parse(localStorage.getItem(OLD_VIEWS_KEY) ?? "[]");
    return Array.isArray(ids) ? ids.filter((n) => Number.isInteger(n) && n >= 0) : [];
  } catch {
    return [];
  }
}

/**
 * Organizacao do web: estado local + gravacao no Go (/api/layout).
 * Mudancas locais valem na hora; o que vem do servidor so' substitui o
 * local quando nao ha' gravacao pendente (evita "voltar" uma mudanca).
 */
function useWebLayout(settings: SettingsEvent | null, panes: PaneInfo[] | null, onError: (m: string) => void, onNotice: (m: string) => void) {
  const [layout, setLayout] = useState<L.Layout | null>(null);
  const localJSON = useRef("");
  const pending = useRef(0);
  const localOnly = useRef(false); // mudanca local ainda nao enviada (arrastando divisoria)
  const timer = useRef<number | undefined>(undefined);
  const openedParam = useRef(false);
  const repairedDups = useRef("");

  const lastSaved = useRef(""); // resumo do último layout gravado (registro de diagnóstico)
  const loadLogged = useRef(false);
  const serverJSON = useRef(""); // a organização que o servidor tem agora
  serverJSON.current = settings?.layout ? JSON.stringify(settings.layout) : "";
  // Em erro de rede tenta de novo (1 s, 3 s, 10 s), sempre com a organização
  // mais recente; o aviso só aparece se todas falharem (lib/layoutSave.ts).
  const onErrorRef = useRef(onError);
  onErrorRef.current = onError;
  const saver = useMemo(
    () =>
      createLayoutSaver<L.Layout, SettingsEvent>({
        send: (body) => conn.api<SettingsEvent>("/api/layout", { layout: body }),
        onSaved: (s, last) => {
          if (!last) return;
          pending.current = 0;
          conn.setSettings(s);
        },
        onError: (m) => {
          pending.current = saverRef.current?.busy() ? 1 : 0;
          onErrorRef.current(m);
        },
        onSettled: () => {
          pending.current = 0;
        },
      }),
    [conn],
  );
  const saverRef = useRef(saver);
  saverRef.current = saver;
  useEffect(() => () => saver.dispose(), [saver]);
  const save = useCallback(
    (l: L.Layout) => {
      const body = L.stripPlaceholders(l);
      // igual ao que o servidor já tem: nada a gravar
      if (serverJSON.current && JSON.stringify(body) === serverJSON.current && !saver.busy()) {
        localOnly.current = false;
        return;
      }
      const sum = L.layoutSummary(body);
      if (sum !== lastSaved.current) {
        lastSaved.current = sum;
        logLayout(conn, `gravado: ${sum}`);
      }
      localOnly.current = false;
      pending.current = 1;
      saver.save(body);
    },
    [saver, conn],
  );

  /** delay: 0 = grava ja'; >0 = agrupa (arrastar divisoria); -1 = so' local */
  const current = useRef<L.Layout | null>(null);
  current.current = layout;
  const commit = useCallback(
    (l: L.Layout, delay = 0) => {
      if (current.current) logMoves(conn, current.current, l);
      moveWhy = "";
      // compara com o que o servidor devolve (sem os marcadores "abrindo…")
      localJSON.current = JSON.stringify(L.stripPlaceholders(l));
      current.current = l;
      setLayout(l);
      window.clearTimeout(timer.current);
      if (delay < 0) {
        localOnly.current = true;
        return;
      }
      if (delay === 0) save(l);
      else timer.current = window.setTimeout(() => save(l), delay);
    },
    [save, conn],
  );

  useEffect(() => {
    if (!settings || !panes) return;
    const dups: L.DuplicatePane[] = [];
    const server = settings.layout ? L.sanitize(settings.layout, dups) : null;
    if (!server) {
      if (layout) return;
      // Primeira vez (ou arquivo da versao anterior): monta a aba
      // "Principal" com o que estava aberto antes.
      let l = L.emptyLayout();
      const alive = new Set(panes.map((p) => p.pane_id));
      const ids = openParam().length ? openParam() : oldViews();
      for (const id of ids) if (alive.has(id)) l = L.movePaneToTab(l, id, l.active);
      openedParam.current = true;
      clearOpenParam();
      commit(l);
      return;
    }
    if (!loadLogged.current) {
      loadLogged.current = true;
      // o endereço (sem o token) mostra se a página abriu com open=; o resumo, o que o servidor tinha guardado
      const where = `${window.location.pathname}${window.location.search.replace(/([?&])t=[^&]*/, "$1t=…")}`;
      logLayout(conn, `carregado do servidor: ${L.layoutSummary(server)}; endereço: ${where}; open=[${openParam().join(",")}]`);
    }
    let next = server;
    const dupKey = dups.map((d) => `${d.pane}:${d.kept}`).join(",");
    if (dups.length && pending.current === 0 && repairedDups.current !== dupKey) {
      repairedDups.current = dupKey; // uma vez por defeito, mesmo que a gravação falhe
      // O arquivo trazia terminal em duas abas. Conserta e grava; sem isso o
      // terminal sumia de uma das abas sem aviso.
      const nameOf = (id: string) => {
        const i = server.tabs.findIndex((t) => t.id === id);
        return i < 0 ? "" : server.tabs[i].name.trim() || `Aba ${i + 1}`;
      };
      const d = dups[0];
      const titleOf = panes.find((p) => p.pane_id === d.pane);
      const what = titleOf ? `“${paneLabel(titleOf)}”` : `#${d.pane}`;
      onNotice(
        dups.length === 1
          ? `O terminal ${what} estava em duas abas; ficou só em “${nameOf(d.kept)}”`
          : `${dups.length} terminais estavam em mais de uma aba; cada um ficou numa só`,
      );
      commit(server);
      return;
    }
    if (!openedParam.current) {
      openedParam.current = true;
      const alive = new Set(panes.map((p) => p.pane_id));
      next = L.applyOpenParam(next, openParam(), alive);
      clearOpenParam();
      if (next !== server) {
        why("open= da URL");
        current.current ??= server; // carga da página: ainda não há layout em memória para comparar
        commit(next);
        return;
      }
    }
    const js = JSON.stringify(server);
    if (pending.current === 0 && !localOnly.current && js !== localJSON.current) {
      localJSON.current = js;
      if (current.current) {
        why("layout vindo do servidor (outra cópia da interface, ou outra janela)");
        logMoves(conn, current.current, server);
      }
      setLayout(server);
    }
  }, [settings, panes, layout, commit, onNotice, conn]);

  const getLayout = useCallback(() => current.current, []);
  return { layout, commit, getLayout };
}

export function App() {
  const snap = useSyncExternalStore(conn.subscribe, conn.getSnapshot);
  const drag = useDrag();
  const [error, setError] = useState<string | null>(null);
  const onError = useCallback((m: string) => setError(m), []);
  // o aviso curto (notice) é declarado mais abaixo; a ref liga os dois
  const noticeRef = useRef<(m: string) => void>(() => undefined);
  const onNotice = useCallback((m: string) => noticeRef.current(m), []);
  const { layout, commit: rawCommit, getLayout } = useWebLayout(snap.settings, snap.panes, onError, onNotice);
  // Toda mudanca de organizacao: terminal que foi para uma aba sai dos
  // grupos fechados (e grupo vazio some).
  const commit = useCallback((l: L.Layout, delay?: number) => rawCommit(L.pruneClosed(l), delay), [rawCommit]);
  // `bethstudio-tool restaurar abas` (restore_ctl.go): monta as abas como a página de início e responde
  const panesRef = useRef(snap.panes);
  panesRef.current = snap.panes;
  useEffect(
    () =>
      conn.onStartTabs((ev) => {
        const done = (r: { tabs: number; panes: number; skipped: number; error?: string }) =>
          void conn.api("/api/start/tabs-done", { req: ev.req, tabs: r.tabs, panes: r.panes, skipped: r.skipped, error: r.error ?? "" }).catch(() => undefined);
        const cur = getLayout();
        if (!cur) return done({ tabs: 0, panes: 0, skipped: 0, error: "a organização das abas ainda não carregou" });
        void conn
          .api<StartView>("/api/start")
          .then((v) => {
            const alive = new Set((panesRef.current ?? []).map((p) => p.pane_id));
            const r = applyStartTabsRequest(getLayout() ?? cur, v, ev.layout, ev.tabs, alive);
            if (r.layout) commit(r.layout);
            done(r);
          })
          .catch((e: unknown) => done({ tabs: 0, panes: 0, skipped: 0, error: e instanceof Error ? e.message : String(e) }));
      }),
    [conn, getLayout, commit],
  );
  const [focus, setFocus] = useState<Record<string, number>>({}); // aba -> pane em foco
  const [menu, setMenu] = useState<{
    pane: number;
    x: number;
    y: number;
    view?: "tabs";
  } | null>(null);
  const [splitMenu, setSplitMenu] = useState<{
    pane: number;
    x: number;
    y: number;
    zone?: SplitZone;
  } | null>(null);
  const [palette, setPalette] = useState(false);
  const [termGrid, setTermGrid] = useState(false);
  const [taskManager, setTaskManager] = useState(false);
  // "Terminais parados" (idle_panes.go): o clique no aviso de processos demais abre aqui
  const [idleOpen, setIdleOpen] = useState(false);
  // "Continuar agentes parados pelo limite" (limit_continue.go) e o menu Ferramentas da lateral
  const [limitOpen, setLimitOpen] = useState(false);
  const [bridgeMsgs, setBridgeMsgs] = useState(false);
  // "Buscar nas sessões" (session_search.go): procurar um texto nas sessões abertas
  const [sessSearchOpen, setSessSearchOpen] = useState(false);
  const [groupsOpen, setGroupsOpen] = useState<boolean | string>(false); // Grupos de agentes; texto = abre no mapa do grupo
  const [toolsMenu, setToolsMenu] = useState<{ x: number; y: number } | null>(null);
  const toolsClosedAt = useRef(0);
  const toolsButton = useRef<HTMLElement | null>(null);
  // Aba Início (HomeTab): aberta pelo atalho, por "Nova aba" ou pelo menu da aba; fora do layout.
  // Abrir junto com o Studio é opção (Configurações → Atalhos), desligada por padrão.
  const [homeOpen, setHomeOpen] = useState(() => homeOnStart());
  const [homeActive, setHomeActive] = useState(() => homeOnStart());
  const homeActiveRef = useRef(homeActive);
  homeActiveRef.current = homeActive;
  const openHome = () => {
    setHomeOpen(true);
    setHomeActive(true);
    setStartOpen(false);
  };
  // "Reiniciar com pausa combinada" (bandeja ou Configurações; volta sozinha se o Studio reabriu no meio)
  const [pausaOpen, setPausaOpen] = useState(false);
  const openDatabase = () => {
    if (isRemote()) {
      openRemoteTab("mode=db");
      return;
    }
    void conn.api<{ ok: boolean }>("/api/db/window", {}).catch((e: unknown) => {
      setNotice(e instanceof Error ? e.message : "não foi possível abrir o banco de dados");
    });
  };
  const [filePreviewPath, setFilePreviewPath] = useState<string | null>(null);
  const [gitDiff, setGitDiff] = useState<{ path: string; folder: string } | null>(null);
  // arquivo recém-criado: o painel já abre em "Editar"
  const [editPath, setEditPath] = useState<string | null>(null);
  const [browser, setBrowser] = useState<{ mode: FolderBrowserMode; initial: string; content?: string } | null>(null);
  // "Novo arquivo": editor em branco ("Sem título"); a pasta é a sugestão ao salvar
  const [untitledDir, setUntitledDir] = useState("");
  // troca o painel inteiro quando o "Sem título" vira arquivo salvo
  const [panelKey, setPanelKey] = useState(0);
  const newScratch = (dir: string) => {
    setUntitledDir(dir);
    setEditPath(null);
    setFilePreviewPath(UNTITLED_PATH);
  };
  const winState = useWindowState();
  const [toolScreen, setToolScreen] = useState<ToolKind | null>(null);
  /** SSH/serial aberto a partir de "Novo terminal à direita/…": o pane nasce nesse split. */
  const [splitTool, setSplitTool] = useState<{ pane: number; zone: SplitZone } | null>(null);
  const [killTarget, setKillTarget] = useState<{ pane: number; mode: KillMode } | null>(null);
  const [separateTarget, setSeparateTarget] = useState<number | null>(null);
  const [speakPane, setSpeakPane] = useState<number | null>(null);
  const [speakAsked, setSpeakAsked] = useState<"any" | "chat">("any"); // "chat": pelo microfone do próprio chat
  const [speakSettings, setSpeakSettings] = useState(false); // abre no histórico e nos ajustes, sem gravar
  const openSpeak = (p: number) => {
    if (micOwner() === "field") return setNotice(MIC_TAKEN.field);
    setSpeakAsked("any");
    setSpeakSettings(false);
    setSpeakPane(p);
  };
  /** O "Falar" geral: com o foco no chat, grava no próprio campo; senão abre a janela. */
  const speakHere = (p: number) => {
    const inChat = !isRemote() && speakTarget({ mode: effectiveMode(chatStRef.current, p), asked: "any", last: lastPlace[p] }) === "chat";
    if (inChat && !window.dispatchEvent(new CustomEvent(CHAT_DICTATE, { cancelable: true, detail: { pane: p } }))) return;
    openSpeak(p);
  };
  // onde o foco esteve por último em cada terminal (chat ou tela): em "Os dois" o ditado vai para lá
  const [lastPlace, setLastPlace] = useState<Record<number, Place>>({});
  useEffect(() => {
    const f = (e: FocusEvent) => {
      const at = e.target instanceof Element ? placeOf(e.target) : null;
      if (at) setLastPlace((m) => (m[at.pane] === at.place ? m : { ...m, [at.pane]: at.place }));
    };
    document.addEventListener("focusin", f);
    return () => document.removeEventListener("focusin", f);
  }, []);
  const [general, setGeneral] = useState(false);
  const [generalSection, setGeneralSection] = useState<SettingsSection>("aparencia");
  const paneName = (p: number) => {
    const info = paneById.get(p);
    return info ? paneLabel(info) : `Terminal ${p}`;
  };
  const [generalAt, setGeneralAt] = useState(0);
  const openSettingsBox = (sec: SettingsSection) => {
    setGeneralSection(sec);
    setGeneralAt((n) => n + 1);
    setGeneral(true);
  };
  // Janela separada do Windows (settings_window.go): só no Studio em janela própria.
  const canDetachSettings = isFrameless() && !isRemote();
  const settingsWindowFailed = (sec: SettingsSection, why: string) => {
    saveSettingsWindow(() => localStorage, false);
    openSettingsBox(sec);
    setNotice(why);
  };
  const openSettingsWindow = (sec: SettingsSection) =>
    void conn
      .api("/api/settings/window", { action: "open", section: sec })
      .then(() => {
        saveSettingsWindow(() => localStorage, true);
        setUIPreview(null);
        setGeneral(false);
      })
      .catch((e: Error) => settingsWindowFailed(sec, e.message));
  /** A caixa dentro do Studio ou, para quem escolheu, a janela separada. */
  const openSettings = (sec: SettingsSection) => {
    if (canDetachSettings && loadSettingsWindow(() => localStorage)) openSettingsWindow(sec);
    else openSettingsBox(sec);
  };
  // Estatísticas do Router fora das Configurações: janela própria no Windows; sem ela, caixa solta.
  const [routerStats, setRouterStats] = useState(false);
  const openRouterStats = () => {
    const box = () => {
      setUIPreview(null);
      setGeneral(false); // a caixa das Configurações ficaria na frente
      setRouterStats(true);
    };
    if (!canDetachSettings) return box();
    conn
      .api("/api/settings/window", { action: "stats" })
      .then(() => setRouterStats(false))
      .catch(box);
  };
  useEffect(() => {
    if (isRemote()) return;
    window.addEventListener(OPEN_ROUTER_STATS, openRouterStats);
    const off = conn.onUiOpen((what) => what === STATS_WINDOW_FAILED && setRouterStats(true));
    return () => {
      window.removeEventListener(OPEN_ROUTER_STATS, openRouterStats);
      off();
    };
  }, []);
  const openSettingsRef = useRef(openSettings);
  openSettingsRef.current = openSettings;
  // o ditado dentro do chat pede as configurações de voz por evento
  useEffect(() => {
    const f = (e: Event) => openSettingsRef.current((e as CustomEvent<{ section: SettingsSection }>).detail.section);
    window.addEventListener(OPEN_SETTINGS, f);
    return () => window.removeEventListener(OPEN_SETTINGS, f);
  }, []);
  useEffect(() => {
    if (!canDetachSettings) return;
    const offRelay = startSettingsRelay();
    const offOpen = conn.onUiOpen((what) => {
      const e = parseSettingsEvent(what);
      if (e?.kind === "box") openSettingsBox(e.section);
      else if (e?.kind === "open") openSettingsRef.current(e.section);
      else if (e?.kind === "failed") settingsWindowFailed(e.section, "A janela separada não abriu; as Configurações continuam aqui");
      if (e?.kind === "closed" || e?.kind === "failed") setUIPreview(null);
    });
    const offMsg = onSettingsMessage(settingsChannel(), (m) => {
      if (m.t === "preview") setUIPreview(m.colors);
      else if (m.t === "reload") window.location.reload();
      else if (m.t === "flush")
        void flushTypingMeter((path, body) => conn.api(path, body))
          .then((text) => settingsChannel()?.postMessage({ t: "flushed", text } satisfies SettingsMessage))
          .catch(() => undefined);
    });
    return () => {
      offRelay();
      offOpen();
      offMsg();
    };
  }, []);
  useEffect(() => {
    const open = () => openSettings("claude-studio");
    window.addEventListener(OPEN_CLAUDE_STUDIO, open);
    return () => window.removeEventListener(OPEN_CLAUDE_STUDIO, open);
  }, []);
  const [newTab, setNewTab] = useState(false);
  // Tarefas isoladas (git worktree): opção desligada por padrão.
  const gitTasksOn = useGitTasksEnabled(conn);
  const [gitTasksOpen, setGitTasksOpen] = useState(false);
  const [shipTarget, setShipTarget] = useState<{ id?: string; path?: string } | null>(null);
  const [pendingSpawn, setPendingSpawn] = useState<{
    pane: number;
    name: string;
    at: number;
    detach?: boolean;
    agentCmd?: string;
    /** a aba nasce sem tomar o lugar da que está na tela (mapa do grupo) */
    quiet?: boolean;
  } | null>(null);
  const [notifyPrefs, setNotifyPrefs] = useNotifyPrefs();
  const aiAccounts = useAiAccountsPref();
  // com as Contas de IA na lateral o medidor antigo some (mesma cota duas vezes)
  const limitMeter = limitMeterInSidebar(useLimitMeter(), aiAccounts);
  useAgentAlerts(snap.agents, snap.panes, notifyPrefs);
  const [uiPreview, setUIPreview] = useState<UIColors | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  noticeRef.current = setNotice;
  const catalog = useCatalog();
  // "Tema padrao dos terminais" escolhido pelo usuario ("" = nenhum). Nao
  // usa effectiveFor: ele ja' cai no tema da interface, e o modo "follow"
  // da interface le' daqui.
  const defaultThemeId = snap.settings?.default?.theme ?? "";
  const uiColors = useMemo(() => savedUIColors(snap.settings, catalog.themeById), [snap.settings, catalog]);
  useEffect(() => applyUI(uiPreview ?? uiColors), [uiPreview, uiColors]);
  // Guarda no Go as cores aplicadas, para o proximo abrir ja' sair certo.
  const lastCSS = useRef("");
  useEffect(() => {
    if (!snap.settings) return; // ainda nao sabemos o tema salvo
    const payload = uiCSSPayload(uiColors);
    const js = JSON.stringify(payload);
    if (js === lastCSS.current) return;
    lastCSS.current = js;
    const t = window.setTimeout(() => void conn.api("/api/settings/ui-css", payload).catch(() => undefined), 800);
    return () => window.clearTimeout(t);
  }, [uiColors, snap.settings]);
  // Soltar um arquivo fora de um terminal nao pode navegar o WebView para ele.
  useEffect(() => {
    const block = (e: DragEvent) => {
      if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
    };
    window.addEventListener("dragover", block);
    window.addEventListener("drop", block);
    return () => {
      window.removeEventListener("dragover", block);
      window.removeEventListener("drop", block);
    };
  }, []);
  useEffect(() => {
    if (!notice) return;
    const t = window.setTimeout(() => setNotice(null), 2600);
    return () => window.clearTimeout(t);
  }, [notice]);
  const [flash, setFlash] = useState<{ pane: number; n: number } | null>(null);
  const searchState = useSearch(conn, snap.panes, layout, true);
  const [modeLocal, setModeState] = useState<SidebarMode>(() => {
    try {
      return localStorage.getItem(MODE_KEY) === "host" ? "host" : "web";
    } catch {
      return "web";
    }
  });
  const setMode = (m: SidebarMode) => {
    setModeState(m);
    try {
      localStorage.setItem(MODE_KEY, m);
    } catch {
      /* ignora */
    }
  };

  const readOnly = snap.status?.read_only ?? false;
  // Papéis de agentes (papeis.go): desligado por padrão.
  const papeis = usePapeis(conn, readOnly);
  // o menu do microfone do chat pede a janela "Falar" com o histórico e os ajustes (o texto volta por evento, sem passar por props)
  useEffect(() => {
    const f = (e: Event) => {
      const p = parseSpeakRequest((e as CustomEvent).detail);
      if (p === null || readOnly) return;
      setSpeakAsked("chat");
      setSpeakSettings(true);
      setSpeakPane(p);
    };
    window.addEventListener(SPEAK_REQUEST, f);
    return () => window.removeEventListener(SPEAK_REQUEST, f);
  }, [readOnly]);
  const paneById = useMemo(() => {
    const m = new Map<number, PaneInfo>();
    snap.panes?.forEach((p) => m.set(p.pane_id, p));
    return m;
  }, [snap.panes]);

  const activeTab = layout ? L.tabById(layout, layout.active) : undefined;
  const activeLeaves = useMemo(() => L.leaves(activeTab?.root ?? null), [activeTab]);
  const focusedPane = (() => {
    if (!activeTab) return null;
    const f = focus[activeTab.id];
    const live = activeLeaves.filter((l) => !l.leaf.gone && !L.isPlaceholder(l.leaf.pane));
    return live.some((l) => l.leaf.pane === f) ? f : (live[0]?.leaf.pane ?? null);
  })();

  // Visíveis na aba ativa + panes com agente (pra fase rodando/pronto na lista
  // lateral, mesmo com o terminal noutra aba — lê "ctrl+c to stop" na tela).
  const agentPaneIds = useMemo(
    () =>
      (snap.panes ?? [])
        .filter((p) => p.agent_name || p.agent)
        .map((p) => p.pane_id)
        .sort((a, b) => a - b),
    [snap.panes],
  );
  // Agente parou por limite de cota (opt-in em Configurações → Avisos de agente).
  useQuotaStopAlerts(conn, agentPaneIds, snap.panes, notifyPrefs, onNotice);
  // Continuar quando o limite renova (opt-in, mesmo lugar em Configurações).
  useQuotaResume(conn, agentPaneIds, snap.panes, snap.agents, onNotice);
  const [agentScreenRev, setAgentScreenRev] = useState(0);
  const agentWorkingRef = useRef<Record<number, boolean>>({});
  /** Última cauda de tela por pane — evita regex a cada poll se o texto não mudou. */
  const agentTailRef = useRef<Record<number, string>>({});
  useEffect(() => {
    const visible = activeLeaves.filter((l) => !l.leaf.gone && paneById.has(l.leaf.pane)).map((l) => l.leaf.pane);
    // visíveis primeiro: o Go corta acima de MAX_WATCH (ver lib/watchSet).
    // Os agentes de outras abas vão em segundo plano: a ponte os consulta um
    // por vez e a tecla do terminal visível não espera por eles.
    const ids = watchSet(visible, agentPaneIds);
    conn.setWatched(ids, watchBackground(ids, visible));
  }, [activeLeaves, paneById, agentPaneIds]);
  useEffect(() => {
    let t = 0;
    const stops = agentPaneIds.map((id) =>
      onScreenThrottled(conn, id, (s) => {
        const text = s.text ?? "";
        const tail = text.length > 2400 ? text.slice(-2400) : text;
        if (agentTailRef.current[id] === tail) return;
        agentTailRef.current[id] = tail;
        const working = screenLooksWorking(text);
        if (agentWorkingRef.current[id] === working) return;
        agentWorkingRef.current[id] = working;
        window.clearTimeout(t);
        t = window.setTimeout(() => setAgentScreenRev((n) => n + 1), 100);
      }),
    );
    return () => {
      window.clearTimeout(t);
      stops.forEach((stop) => stop());
    };
  }, [agentPaneIds, conn]);
  void agentScreenRev; // redesenha a Sidebar quando a fase rodando muda na tela

  // Medição da digitação (Configurações › Terminais › Desempenho), se ligada.
  useEffect(() => {
    if (isRemote()) return;
    const apply = () => applyTypingMeter(readTypingMeterPref(), (b) => conn.api("/api/typing-meter", b));
    if (readTypingMeterPref()) apply();
    // ligada ou desligada na janela separada de Configurações
    const f = (e: StorageEvent) => {
      if (e.key === TYPING_METER_KEY) apply();
    };
    window.addEventListener("storage", f);
    return () => window.removeEventListener("storage", f);
  }, []);

  // Escondido na bandeja ou minimizado por mais de 3 s: para de observar (a
  // ponte deixa de consultar as telas a cada 30 ms). Voltou: observa de novo.
  useEffect(() => {
    let t: number | undefined;
    const apply = () => {
      window.clearTimeout(t);
      if (document.visibilityState === "hidden") t = window.setTimeout(() => conn.setWatchPaused(true), 3000);
      else conn.setWatchPaused(false);
    };
    document.addEventListener("visibilitychange", apply);
    apply();
    return () => {
      window.clearTimeout(t);
      document.removeEventListener("visibilitychange", apply);
    };
  }, []);

  // --- acoes -----------------------------------------------------------
  // pasta do terminal em foco, como caminho do Windows (\\wsl.localhost\... no WSL)
  const focusedFolder = () => {
    const p = focusedPane !== null ? paneById.get(focusedPane) : undefined;
    return p?.cwd
      ? paneFolder(p.cwd, { paneKind: p.kind, paneWsl: p.wsl, paneDistro: p.wsl_distro || p.distro, paneCwd: p.cwd }, !/Windows/.test(navigator.userAgent))
      : "";
  };
  // o chat abre um arquivo que o agente alterou no painel Mudanças (o mesmo lugar do clique na aba Mudanças)
  const chatChanges = (pane: number) => {
    const p = paneById.get(pane);
    const at = (path: string) =>
      paneFolder(path, { paneKind: p?.kind, paneWsl: p?.wsl, paneDistro: p?.wsl_distro || p?.distro, paneCwd: p?.cwd }, !/Windows/.test(navigator.userAgent));
    return {
      folder: p?.cwd ? at(p.cwd) : "",
      resolve: (path: string) => at(path) || null,
      open: (path: string, folder: string) => {
        setFilePreviewPath(null);
        setGitDiff({ path, folder });
      },
    };
  };
  // terminais com agente numa pasta (Enviar ao agente, Pedir revisão)
  const folderAgents = (folder: string) =>
    (snap.panes ?? [])
      .filter((p) => (p.agent_name || p.agent) && p.cwd && folder && folderKey(paneFolder(p.cwd, { paneKind: p.kind, paneWsl: p.wsl, paneDistro: p.wsl_distro || p.distro, paneCwd: p.cwd }, !/Windows/.test(navigator.userAgent))) === folderKey(folder))
      .map((p) => {
        const id = paneIdentity({ title: p.title, kind_label: p.kind_label, tool: p.tool, agent: p.agent_name, screen: conn.lastScreenText(p.pane_id) }, paneLabel(p));
        return {
          pane: p.pane_id,
          label: id.name,
          tool: id.tool || (p.agent_name ?? ""),
          phase: queuePhase({ agentName: (p.agent_name ?? p.tool ?? "").toLowerCase(), title: p.title, screen: conn.lastScreenText(p.pane_id), waiting: !!snap.agents[p.pane_id], hook: agentHookFor(p.pane_id) }),
        };
      });
  // events.log: qual terminal está ativo (só o número)
  useEffect(() => {
    if (focusedPane === null) return;
    const t = window.setTimeout(() => reportDiag({ kind: "ativo", pane: focusedPane }), 400);
    return () => window.clearTimeout(t);
  }, [focusedPane]);
  const focusPane = (tabId: string, pane: number) => setFocus((f) => withTabFocus(f, tabId, pane));

  // "Novo terminal à direita/abaixo/…": aba nova NA MESMA JANELA do host
  // (nunca split no host); no web entra ao lado do terminal clicado.
  // untilListed: o split só é gravado depois que o pane está na lista.
  // Gravar antes faz o servidor marcar a folha como "terminal encerrado".
  const untilListed = (paneId: number) =>
    new Promise<void>((resolve, reject) => {
      const start = Date.now();
      const tick = () => {
        if (conn.getSnapshot().panes?.some((p) => p.pane_id === paneId)) {
          resolve();
          return;
        }
        if (Date.now() - start > 8000) {
          reject(new Error("o terminal foi criado, mas ainda não apareceu na lista do Beth Studio"));
          return;
        }
        window.setTimeout(tick, 40);
      };
      tick();
    });
  const agentFolderRequests = useRef(new Set<number>());
  const openAgentFolder = (paneId: number, dest: string): boolean => {
    const info = paneById.get(paneId);
    if (!info) return false;
    const tool = paneIdentity({ title: info.title, tool: info.tool, agent: info.agent_name, screen: conn.lastScreenText(paneId) }, "").tool;
    if (!tool) return false;
    if (agentFolderRequests.current.has(paneId)) return true;
    agentFolderRequests.current.add(paneId);
    void (async () => {
      if (info.kind === "ssh" || info.kind === "serial") throw new Error("esta ação requer um terminal local");
      const shells = await conn.ensureShells();
      const localShell = shells.find((s) => ["login", "zsh", "bash", "sh"].includes(s.id))?.id;
      const wsl = info.wsl || info.kind === "wsl";
      const sameShell = sameShellId(wsl ? { kind: "wsl", distro: info.wsl_distro ?? info.distro } : info, shells);
      const shell = sameShell ?? (wsl ? null : localShell ?? shells.find((s) => ["pwsh", "powershell", "cmd"].includes(s.id))?.id);
      if (!shell) throw new Error("nenhum shell compatível disponível");
      const cwd = agentFolder(dest, info.cwd, shell);
      if (!cwd) throw new Error("o caminho informado não é válido para este shell");
      const r = await conn.spawn({ shell_id: shell, window_id: info.window_id, cwd });
      return { pane_id: r.pane_id, cwd, shell };
    })().then(async ({ pane_id, cwd, shell }) => {
        await untilListed(pane_id);
        const latest = getLayout();
        if (!latest) throw new Error("a organização das abas não está disponível");
        const next = L.addTab(latest, displayName(tool), pane_id);
        commit(next);
        focusPane(next.active, pane_id);
        const cmd = papeis?.enabled ? await papelCommand(conn, AGENT_COMMAND[tool], "", cwd, shell) : AGENT_COMMAND[tool];
        if (!conn.send(pane_id, cmd + "\r")) throw new Error("sem conexão com o terminal novo");
      })
      .catch((e: Error) => setError(`Não foi possível abrir ${displayName(tool)} na nova pasta: ${e.message}`))
      .finally(() => agentFolderRequests.current.delete(paneId));
    return true;
  };
  const newSplit = (target: number, zone: SplitZone, shellId: string, label: string) => {
    const info = paneById.get(target);
    if (!info) return;
    void splitSpawn({ spawn: (o) => conn.spawn(o), getLayout, commit, onError, untilListed }, info, zone, shellId, label).then((pane) => {
      const l = getLayout();
      const at = pane !== null && l ? L.findPane(l, pane) : null;
      if (at && pane !== null) focusPane(at.tabId, pane);
    });
  };

  // Nome de aba dado pelo usuario, guardado por pane (web-settings.json).
  const paneNamesRef = useRef<Record<string, string>>({});
  paneNamesRef.current = snap.settings?.pane_names ?? {};
  const storedName = (pane: number) => paneNamesRef.current[String(pane)] ?? "";
  /** Renomear aba: o nome vale tambem para cada terminal dela (reabrir => mesmo nome). */
  const renameTabAndPanes = (id: string, name: string) => {
    if (!layout) return;
    const panes = L.tabPanes(L.tabById(layout, id));
    commit(L.renameTab(layout, id, name));
    if (panes.length)
      void conn
        .api<SettingsEvent>("/api/settings/pane-names", { pane_ids: panes, name: name.trim() })
        .then((s) => conn.setSettings(s))
        .catch((e: Error) => onError(`Não foi possível guardar o nome: ${e.message}`));
  };
  // Abas fechadas ficam guardadas no layout (web-settings.json): clicar num
  // terminal delas, "Reabrir aba" na barra lateral ou "Reabrir aba fechada".
  const alivePanes = () => new Set((snap.panes ?? []).map((x) => x.pane_id));
  const closeTabKeep = (id: string) => {
    if (!layout) return;
    commit(L.closeTab(layout, id));
  };
  // Menu da aba: "Matar terminal…" e "Reiniciar este terminal…" agem no terminal em foco da aba.
  const tabFocusedPane = (tabId: string): number | null => {
    const t = layout ? L.tabById(layout, tabId) : undefined;
    const live = L.leaves(t?.root ?? null).filter((l) => !l.leaf.gone && !L.isPlaceholder(l.leaf.pane) && paneById.has(l.leaf.pane));
    const f = focus[tabId];
    return live.some((l) => l.leaf.pane === f) ? f : (live[0]?.leaf.pane ?? null);
  };
  const tabTerminal = readOnly
    ? undefined
    : (tabId: string) => {
        const pane = tabFocusedPane(tabId);
        if (pane === null) return null;
        const shell = sameShellId(paneById.get(pane), snap.shells);
        return {
          onKill: () => setKillTarget({ pane, mode: "matar" }),
          onRestart: shell ? () => setKillTarget({ pane, mode: "reiniciar" }) : undefined,
          restartBlocked: shell
            ? undefined
            : /Mac/.test(navigator.platform)
              ? "Só dá para reiniciar o shell de login, zsh, bash e Apple Container"
              : "Só dá para reiniciar PowerShell, pwsh, cmd, WSL, Git Bash e MobaXterm",
        };
      };
  // Clique no ícone do Claude da aba: o Studio digita /rename <nome da aba> na sessão
  // (só com o Claude parado e a caixa vazia; session_names.go) e guarda o nome para a
  // retomada.
  const tabClaudePane = (t: L.WebTab) => claudePaneOfTab(L.tabPanes(t), tabFocusedPane(t.id), (p) => conn.paneUsage(p));
  const renameClaudeFromTab = (t: L.WebTab, label: string) => {
    const pane = tabClaudePane(t);
    if (pane === null) {
      setNotice("Não achei o Claude nesta aba (a leitura é a cada 15 s)");
      return;
    }
    const name = sessionNameForTab(t.name, storedName(pane), conn.paneUsage(pane)?.agent?.lost_name, label);
    if (!name) {
      setNotice("Dê um nome à aba primeiro (duplo clique no nome)");
      return;
    }
    void renameAgentSession(conn, pane, name)
      .then((r) => setNotice(renameNotice(r)))
      .catch((e: Error) => setNotice(e.message));
  };
  const claudeIconTitle = (t: L.WebTab) => {
    const pane = tabClaudePane(t);
    return renameTooltip(pane === null ? undefined : conn.paneUsage(pane)?.agent?.lost_name);
  };
  // Nome da sessão do agente de cada terminal da aba (pane_usage), para
  // sugerir no "Renomear" e no menu da aba. Só sugere.
  const tabSessionNames = (tabId: string) => {
    const t = layout ? L.tabById(layout, tabId) : undefined;
    if (!t) return [];
    return sessionNameSuggestions(L.tabPanes(t), tabFocusedPane(tabId), (p) => conn.paneUsage(p), t.name ?? "");
  };
  const matarDone = (pane: number) => {
    const l = getLayout();
    if (l) commit(L.detachPaneClosingEmpty(l, pane));
  };
  const restartTerminal = (pane: number, end: (pane: number) => boolean) => {
    const info = paneById.get(pane);
    const shell = sameShellId(info, snap.shells);
    if (!info || !shell) return;
    const name = storedName(pane);
    void restartPane({ spawn: (o) => conn.spawn(o), untilListed, getLayout, commit, end: (p) => void end(p) }, info, shell)
      .then((np) => {
        const l = getLayout();
        const at = l ? L.findPane(l, np) : null;
        if (at) focusPane(at.tabId, np);
        if (name)
          void conn
            .api<SettingsEvent>("/api/settings/pane-names", { pane_ids: [np], name })
            .then((s) => conn.setSettings(s))
            .catch(() => undefined);
      })
      .catch((e: Error) => onError(`Não foi possível reiniciar o terminal (ele continua como estava): ${e.message}`));
  };
  const reopenClosedAt = (index: number) => {
    if (!layout) return;
    const r = L.restoreClosed(layout, index, alivePanes());
    commit(r.layout);
    if (!r.tabId) setNotice("Os terminais daquela aba já estão em outras abas ou foram encerrados");
  };
  const reopenClosed = () => reopenClosedAt(0);

  const act = useMemo(() => {
    if (!layout) return null;
    const ensureIn = (l: L.Layout, pane: number) => (L.findPane(l, pane) ? l : L.movePaneToTab(l, pane, l.active));
    const open = (what: string, l: L.Layout) => {
      why(what);
      commit(l);
    };
    const a = {
      open(pane: number) {
        setHomeActive(false);
        // Em janela destacada: so' traz a janela para a frente.
        if (conn.getSnapshot().termWindows.includes(pane)) {
          void conn.api("/api/term/focus", { pane_id: pane }).catch(() => undefined);
          return;
        }
        // Ja' organizado: vai ate' a aba dele. Senao: aba NOVA so' com ele
        // (nunca substitui o terminal em foco).
        const r = L.openPaneInTab(layout, pane, storedName(pane), alivePanes());
        commit(r.layout);
        focusPane(r.tabId, pane);
      },
      openBeside(pane: number) {
        const next = focusedPane !== null ? L.dropOnPane(layout, pane, focusedPane, "right") : L.movePaneToTab(layout, pane, layout.active);
        open("Abrir ao lado", next);
        focusPane(layout.active, pane);
      },
      moveToTab(pane: number, tabId: string) {
        open("menu: mover para a aba", L.movePaneToTab(layout, pane, tabId));
      },
      moveToNewTab(pane: number) {
        open("menu: mover para nova aba", L.addTab(layout, storedName(pane), pane));
      },
      splitWith(target: number, other: number, zone: Exclude<L.Zone, "center">) {
        const l = ensureIn(layout, target);
        open("dividir com outro terminal", L.dropOnPane(l, other, target, zone));
      },
      unorganize(pane: number) {
        commit(L.detachPane(layout, pane));
      },
      /** Janela nativa: sai das abas e o Go abre o processo da janela. */
      detach(pane: number) {
        commit(L.detachPaneClosingEmpty(layout, pane));
        conn.api("/api/term/detach", { pane_id: pane }).catch((e: unknown) => {
          commit(layout); // nao abriu: volta para onde estava
          setNotice(e instanceof Error ? e.message : "não foi possível abrir a janela");
        });
      },
      dropOnPane(pane: number, target: number, zone: L.Zone) {
        open("arrastar para dentro de um terminal", L.dropOnPane(layout, pane, target, zone));
        const at = L.findPane(layout, target);
        if (at) focusPane(at.tabId, pane);
      },
      dropOnTab(pane: number, tabId: string | null) {
        if (tabId === null) open("arrastar para o +", L.addTab(layout, "", pane));
        else open("arrastar para a aba", L.movePaneToTab(layout, pane, tabId));
      },
      /** Arrastou guia/pane para fora da janela → janela(s) destacada(s). */
      tearOffPanes(panes: number[]) {
        const uniq = [...new Set(panes.filter((p) => p >= 0))];
        if (!uniq.length || readOnly || isRemote()) return;
        let next = layout;
        for (const pane of uniq) next = L.detachPaneClosingEmpty(next, pane);
        why("arrastar para fora → janela");
        commit(next);
        for (const pane of uniq) {
          void conn.api("/api/term/detach", { pane_id: pane }).catch((e: unknown) => {
            setNotice(e instanceof Error ? e.message : "não foi possível abrir a janela");
          });
        }
      },
      tearOffTab(tabId: string) {
        const t = L.tabById(layout, tabId);
        if (!t) return;
        const panes = L.leaves(t.root)
          .filter((l) => !l.leaf.gone && !L.isPlaceholder(l.leaf.pane))
          .map((l) => l.leaf.pane);
        a.tearOffPanes(panes);
      },
    };
    return a;
  }, [layout, commit, focusedPane, readOnly, conn]);

  // Terminal destacado: o Go manda onde esta' o cursor enquanto a janela nativa
  // e' arrastada; aqui o arrasto vira eventos de drag da pagina, e as zonas de
  // soltar (paineis, abas, "+") funcionam como no arrasto da lista.
  // A bandeja do Studio pede o gerenciador de tarefas ("Sistema").
  useEffect(() => conn.onUiOpen((what) => what === "tasks" && setTaskManager(true)), []);
  useEffect(() => conn.onUiOpen((what) => what === "pausa" && setPausaOpen(true)), []);
  useEffect(() => conn.onUiOpen((what) => what === "parados" && setIdleOpen(true)), []);
  useEffect(() => conn.onUiOpen((what) => what === "limite" && setLimitOpen(true)), []);
  // "Ir ao terminal" de um aviso (Beth Studio Router)
  const actRef = useRef(act);
  actRef.current = act;
  useEffect(
    () =>
      conn.onUiOpen((what) => {
        const pane = what.startsWith("terminal:") ? Number(what.slice(9)) : NaN;
        if (isRemote() || !panesRef.current?.some((p) => p.pane_id === pane)) return;
        setUIPreview(null);
        setGeneral(false);
        actRef.current?.open(pane);
      }),
    [],
  );
  useEffect(() => {
    if (isRemote()) return;
    conn
      .api<PausaView>("/api/pausa")
      .then((v) => pausaActive(v.stage) && setPausaOpen(true))
      .catch(() => undefined);
  }, [conn]);
  const termDragLast = useRef<Element | null>(null);
  useEffect(
    () =>
      conn.onTermDrag((e) => {
        const closeWindow = () => void conn.api("/api/term/close", { pane_id: e.pane }).catch(() => undefined);
        const l = getLayout();
        if (e.attach) {
          // botao "Encaixar" da janela: vai para a aba ativa
          if (!l) return;
          why("Encaixar janela destacada");
          commit(L.movePaneToTab(l, e.pane, l.active));
          focusPane(l.active, e.pane);
          closeWindow();
          return;
        }
        const pt = toCssPoint(e.x, e.y, window.devicePixelRatio || 1);
        // Abas OU zonas de split nos painéis: preview e reencaixe.
        const hit = pointInPage(pt, window.innerWidth, window.innerHeight) ? document.elementFromPoint(pt.x, pt.y) : null;
        const el = hit?.closest('[data-term-drop="tabs"], [data-term-drop="pane"]') ?? null;
        const prev = termDragLast.current;
        if (prev && prev !== el) dispatchPaneDrag(prev, "dragleave", e.pane, pt);
        termDragLast.current = el as Element | null;
        if (!e.end) {
          if (el) {
            beginExternalPaneDrag(e.pane);
            dispatchPaneDrag(el, "dragover", e.pane, pt);
          } else endDrag();
          return;
        }
        if (el) dispatchPaneDrag(el, "drop", e.pane, pt);
        termDragLast.current = null;
        const overDrop = !!el;
        const overTabs = !!el?.closest?.('[data-term-drop="tabs"]');
        window.setTimeout(() => {
          let now = getLayout();
          // Soltou na barra (sem aba sob o cursor): vira aba nova.
          if (overTabs && now && !L.findPane(now, e.pane)) {
            commit(L.addTab(now, "", e.pane));
            now = getLayout();
          }
          if (shouldCloseAfterDrop(!!now && !!L.findPane(now, e.pane))) closeWindow();
          else if (!overDrop) endDrag();
          else endDrag();
        }, 80);
      }),
    [getLayout, commit],
  );

  const tabTitleOf = (t: L.WebTab) =>
    layout ? L.tabDisplayName(t, layout.tabs.indexOf(t), (p) => {
        const info = paneById.get(p);
        return info ? paneLabel(info) : undefined;
      }, focus[t.id] ?? null) : t.name;
  const where = (pane: number) => {
    if (!layout) return "";
    const at = L.findPane(layout, pane);
    const t = at ? layout.tabs.find((tt) => tt.id === at.tabId) : undefined;
    return t ? `Aba “${tabTitleOf(t)}”` : "Não organizados";
  };
  const resultActions: ResultActions | null =
    act && layout
      ? {
          go: (r) => {
            if (r.entry.gone) {
              const t = layout.tabs.find((tt) => L.leaves(tt.root).some((l) => l.leaf.gone && l.leaf.pane === r.entry.pane));
              if (t) commit(L.setActive(layout, t.id));
              return;
            }
            act.open(r.entry.pane);
            setFlash((f) => ({ pane: r.entry.pane, n: (f?.n ?? 0) + 1 }));
          },
          openBeside: (pane) => {
            act.openBeside(pane);
            setFlash((f) => ({ pane, n: (f?.n ?? 0) + 1 }));
          },
          moveMenu: (pane, x, y) => setMenu({ pane, x, y, view: "tabs" }),
        }
      : null;

  const menuActions: PaneMenuActions | null = act
    ? {
        moveToTab: act.moveToTab,
        moveToNewTab: act.moveToNewTab,
        splitWith: act.splitWith,
        unorganize: act.unorganize,
        detach: readOnly || isRemote() ? undefined : act.detach,
        askKill: readOnly ? undefined : (pane: number) => setKillTarget({ pane, mode: "encerrar" }),
        askSeparate: readOnly ? undefined : (pane: number) => setSeparateTarget(pane),
        inHostSplit: (pane: number) => !aloneInHostTab(snap.panes, pane) && paneById.has(pane),
        newSplit: readOnly ? undefined : (pane: number, zone: SplitZone, x: number, y: number) => setSplitMenu({ pane, x, y, zone }),
      }
    : null;

  // LED da conexao: na faixa do titulo da barra lateral (na barra de abas so' com a lateral recolhida).
  const connLed = (
    <ConnLed
      socket={snap.socket}
      status={snap.status}
      readOnly={readOnly}
      onClick={() => (snap.socket === "open" ? conn.refreshList() : conn.reconnectNow())}
    />
  );
  // Botoes de ferramenta: na barra lateral (na barra de abas so' com a lateral recolhida).
  // Restauracao dos terminais depois de uma queda do host: faixa com o progresso e, no fim, o resumo.
  const [restoreDismissed, setRestoreDismissed] = useState(false);
  // página de início (nenhuma aba com terminal): "Terminal novo" mostra o quadro de nova aba
  const [startHidden, setStartHidden] = useState(false);
  // aberta de propósito com abas já abertas ("Página de início / restaurar abas")
  const [startOpen, setStartOpen] = useState(false);
  const noTerminalsInTabs = !!layout && layoutIsEmpty(layout);
  useEffect(() => {
    if (!noTerminalsInTabs) setStartHidden(false);
  }, [noTerminalsInTabs]);
  // Caixa de não lidos (opcional; Configurações › Avisos de agente). "Na tela" = aba ativa com
  // o palco visível, mais os terminais em janela própria.
  const stageHidden = homeActive || startOpen || (!activeTab?.root && noTerminalsInTabs && !startHidden);
  // outra aba escolhida (clique, atalho, terminal aberto pela lateral): a aba Início sai da frente
  const layoutActive = layout?.active;
  const prevLayoutActive = useRef(layoutActive);
  useEffect(() => {
    const prev = prevLayoutActive.current;
    prevLayoutActive.current = layoutActive;
    if (prev !== undefined && prev !== layoutActive) setHomeActive(false);
  }, [layoutActive]);
  const inboxOnScreen = useMemo(() => {
    const set = layout ? onScreenPanes(layout, stageHidden) : new Set<number>();
    for (const p of snap.termWindows) set.add(p);
    return set;
  }, [layout, stageHidden, snap.termWindows]);
  const inbox = useAgentInbox(conn, snap.panes, snap.agents, inboxOnScreen, notifyPrefs.inbox, agentScreenRev);
  const [, restoreTick] = useState(0);
  useEffect(() => {
    setRestoreDismissed(false);
    if (snap.restoreFinishedAt === 0) return;
    const t = window.setTimeout(() => restoreTick((n) => n + 1), 8200); // o resumo "tudo certo" some sozinho
    return () => window.clearTimeout(t);
  }, [snap.restore]);
  const restoreInfo = restoreBanner(snap.restore, Date.now(), snap.restoreFinishedAt);
  const studioActions = buildStudioActions({
    onSearch: () => setPalette(true),
    onGeneral: () => openSettings("aparencia"),
    onTaskManager: () => setTaskManager(true),
    onDatabase: openDatabase,
    onTools: () => setToolScreen("ssh"),
    onNewFile: () => newScratch(focusedFolder()),
    onSpeak: readOnly || focusedPane === null ? undefined : () => speakHere(focusedPane),
    onToolsMenu:
      readOnly || isRemote()
        ? undefined
        : (e) => {
            // o mesmo clique acabou de fechar o menu aberto: não abre de novo
            if (!e || Date.now() - toolsClosedAt.current < 350) return;
            const b = e.currentTarget as HTMLElement;
            const r = b.getBoundingClientRect();
            toolsButton.current = b;
            setToolsMenu({ x: r.left, y: r.bottom + 4 });
          },
  });

  const bridgeDown = snap.socket === "open" && snap.status && snap.status.state !== "up";
  const shortcuts = snap.settings?.shortcuts;
  const searchShortcut = shortcutOf(shortcuts, "search");

  // Chat nativo do agente (chat_api.go): quais terminais têm conversa gravada e a visão de cada um.
  // Padrão "Só terminal": sem escolha, nada é lido. Só no Studio local (o celular fica com a tela).
  const [chatSt, setChatSt] = useState<ChatState>(EMPTY_CHAT_STATE);
  const speakTo: Place =
    speakPane === null || isRemote() ? "terminal" : speakTarget({ mode: effectiveMode(chatSt, speakPane), asked: speakAsked, last: lastPlace[speakPane] });
  const chatStRef = useRef(chatSt);
  chatStRef.current = chatSt;
  useEffect(() => {
    if (isRemote()) return;
    let stop = false;
    const load = () => {
      if (document.visibilityState === "hidden") return;
      conn
        .api<ChatState>("/api/chat")
        .then((v) => !stop && setChatSt((old) => (JSON.stringify(old) === JSON.stringify(v) ? old : v)))
        .catch(() => undefined);
    };
    load();
    const t = window.setInterval(load, 4000);
    window.addEventListener(CHAT_STATE_EVENT, load); // mudou nas Configurações: aplica já, atrás da janela
    return () => {
      stop = true;
      window.clearInterval(t);
      window.removeEventListener(CHAT_STATE_EVENT, load);
    };
  }, [conn]);
  const setChatMode = useCallback(
    (pane: number, mode: ChatMode) => {
      setChatSt((old) => {
        const p = old.panes[String(pane)];
        return p ? { ...old, panes: { ...old.panes, [String(pane)]: { ...p, view: mode } } } : old;
      });
      conn
        .api<ChatState>("/api/chat/view", { pane, mode })
        .then(setChatSt)
        .catch((e: Error) => setError(e.message));
    },
    [conn],
  );
  // Atalhos de aba/config: teclado e CustomEvent nativo (⌘T no macOS).
  // ⌘T: com terminal em foco, nova aba na mesma pasta; sem terminal, diálogo padrão.
  useEffect(() => {
    const spawnSameFolder = () => {
      const info = focusedPane !== null ? paneById.get(focusedPane) : undefined;
      if (!info || readOnly) {
        setNewTab(true);
        return;
      }
      void (async () => {
        const shells = await conn.ensureShells();
        const shell =
          sameShellId(info, shells) ??
          shells.find((s) => ["login", "zsh", "bash", "sh"].includes(s.id))?.id ??
          shells[0]?.id;
        if (!shell) {
          setNewTab(true);
          return;
        }
        const cwd = spawnCwd(info.cwd, shell) || undefined;
        const ev = await conn.spawn({ shell_id: shell, window_id: info.window_id, cwd });
        setPendingSpawn({ pane: ev.pane_id, name: "", at: Date.now() });
      })().catch((e: Error) => setError(`Não foi possível abrir a aba: ${e.message}`));
    };
    const newTab = () => {
      if (!layout) return;
      const info = focusedPane !== null ? paneById.get(focusedPane) : undefined;
      if (info) spawnSameFolder();
      else setNewTab(true);
    };
    const onNative = (e: Event) => {
      if ((e as CustomEvent).detail === "new_tab") newTab();
    };
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      const typing = tag === "INPUT" || tag === "TEXTAREA" || (e.target as HTMLElement | null)?.isContentEditable;
      const hit = (id: string) => eventMatches(e, shortcutOf(shortcuts, id));
      if (hit("search") && (!typing || (e.target as HTMLElement).id === "beth-search")) {
        e.preventDefault();
        document.getElementById("beth-search")?.focus();
        return;
      }
      // alternar terminal e chat do agente: antes do "typing", porque o foco costuma estar no terminal
      const cp = focusedPane !== null && !readOnly && !isRemote() ? focusedPane : null;
      if (cp !== null && hit("chat_toggle") && chatStRef.current.panes[String(cp)]) {
        e.preventDefault();
        e.stopPropagation();
        setChatMode(cp, toggleMode(effectiveMode(chatStRef.current, cp)));
        return;
      }
      // aba Início: também com o foco no terminal (o xterm usa um textarea)
      if (hit("home")) {
        e.preventDefault();
        e.stopPropagation();
        openHome();
        return;
      }
      if (typing) return;
      if (hit("settings")) {
        e.preventDefault();
        openSettings("atalhos");
        return;
      }
      if (!layout) return;
      if (hit("new_tab")) {
        e.preventDefault();
        newTab();
        return;
      }
      if (hit("close_tab")) {
        e.preventDefault();
        // com a aba Início na frente, fecha ela (não a aba escondida atrás)
        if (homeActiveRef.current) {
          setHomeOpen(false);
          setHomeActive(false);
          return;
        }
        commit(L.closeTab(layout, layout.active));
        return;
      }
      if (hit("next_tab") || hit("prev_tab")) {
        e.preventDefault();
        const ids = layout.tabs.map((t) => t.id);
        const i = ids.indexOf(layout.active);
        if (i < 0 || ids.length < 2) return;
        const step = hit("next_tab") ? 1 : -1;
        const next = ids[(i + step + ids.length) % ids.length];
        commit(L.setActive(layout, next));
      }
    };
    window.addEventListener("beth-shortcut", onNative);
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("beth-shortcut", onNative);
      window.removeEventListener("keydown", onKey, true);
    };
  }, [searchShortcut, shortcuts, layout, focusedPane, paneById, readOnly, conn, setChatMode]);

  const waitingTabs = useMemo(() => {
    const s = new Set<string>();
    if (layout) for (const t of layout.tabs) if (L.leaves(t.root).some((l) => !l.leaf.gone && snap.agents[l.leaf.pane])) s.add(t.id);
    return s;
  }, [layout, snap.agents]);
  // Barra lateral: recolhida/largura em web-settings.json.
  type SidebarPrefs = {
    collapsed: boolean;
    width: number;
    view?: string;
    kinds?: string[];
    kind_order?: string[];
    split_by_kind?: boolean;
    files_width?: number;
    look?: "flush" | "card";
    editor?: "window" | "separate" | "docked";
  };
  const [sidebarLocal, setSidebarLocal] = useState<SidebarPrefs | null>(null);
  // Pasta da guia: gravada no layout (web-settings.json), não no localStorage.
  // O WebView do macOS não guarda o localStorage entre aberturas.
  // Aberto nesta sessão. O layout gravado também vale, mas o botão não
  // pode depender só dele: um servidor antigo descarta files_open.
  const [filesNow, setFilesNow] = useState<Record<string, boolean>>({});
  // Mantém a pasta montada até a animação de fechar terminar; filesExpand
  // sobe no frame seguinte para a largura animar de 0 → aberta.
  const [filesKeep, setFilesKeep] = useState(false);
  const [filesExpand, setFilesExpand] = useState(false);
  const filesOpen = activeTab ? (filesNow[activeTab.id] ?? activeTab.files_open === true) : false;
  const setFilesOpen = (open: boolean) => {
    if (!activeTab) return;
    if (open) setFilesKeep(true);
    setFilesNow((cur) => ({ ...cur, [activeTab.id]: open }));
    if (layout) commit(L.setTabFilesOpen(layout, activeTab.id, open));
  };
  // Pasta citada no chat: o painel de arquivos mostra essa pasta enquanto o foco está no mesmo terminal.
  const [citedFolder, setCitedFolder] = useState<{ pane: number; path: string } | null>(null);
  const cited = citedFolder && citedFolder.pane === focusedPane ? citedFolder.path : null;
  const filesFolder = () => cited ?? focusedFolder();
  // Só anima depois do 1º quadro — senão a abertura da janela “desliza”.
  const [sideAnim, setSideAnim] = useState(false);
  useEffect(() => {
    const id = window.requestAnimationFrame(() => setSideAnim(true));
    return () => window.cancelAnimationFrame(id);
  }, []);
  // Editor de arquivos (Configurações > Aparência): sem escolha, janela solta
  // no Windows (como na 0.4.1) e painel lateral no Mac.
  const editorPref = (sidebarLocal ?? snap.settings?.sidebar)?.editor;
  const editorDocked = editorPref ? editorPref === "docked" : isMacTitlebar();
  // Janela separada (só no Windows, no PC): arquivo de verdade abre noutro
  // processo; "Sem título" e notas continuam na janela solta do Studio.
  const editorSeparate =
    editorPref === "separate" && !isRemote() && !isMacOS() && !!filePreviewPath && filePreviewPath !== UNTITLED_PATH;
  useEffect(() => {
    if (!editorSeparate || !filePreviewPath) return;
    const path = filePreviewPath;
    conn
      .api("/api/editor/window", { path, edit: editPath === path })
      .then(() => setFilePreviewPath((cur) => (cur === path ? null : cur)))
      .catch((e: Error) => {
        setError(`Não foi possível abrir a janela do editor: ${e.message}`);
        setFilePreviewPath((cur) => (cur === path ? null : cur));
      });
  }, [editorSeparate, filePreviewPath, editPath, conn]);
  // Diff/preview no slot da pasta: mesma altura do terminal, empurra o layout.
  const rightOverlay = !!(gitDiff || (editorDocked && filePreviewPath));
  useEffect(() => {
    if (filesOpen || rightOverlay) {
      setFilesKeep(true);
      // Antes de sideAnim: abre na hora. Depois: um frame em 0 px e anima.
      if (!sideAnim) {
        setFilesExpand(true);
        return;
      }
      const id = window.requestAnimationFrame(() => setFilesExpand(true));
      return () => window.cancelAnimationFrame(id);
    }
    setFilesExpand(false);
  }, [filesOpen, rightOverlay, sideAnim]);
  const sidebarPrefs: SidebarPrefs = sidebarLocal ?? snap.settings?.sidebar ?? { collapsed: false, width: 288 };
  // Depois que /api/settings chegou, campo ausente é desligado. O
  // localStorage só cobre o instante anterior à resposta; senão um "1"
  // antigo religa o material quando o JSON omite false.
  const materialOn = shellVibrancyOn(
    snap.settings?.ui_theme,
    snap.settings != null,
    typeof localStorage !== "undefined" && localStorage.getItem("bethstudio-vibrancy") === "1",
  );
  // macOS: Vibrancy + liquid glass. Windows: Acrylic só na sidebar (sem glass).
  const vibrancy = isMacTitlebar() && materialOn;
  const acrylic = isWinAcrylicHost() && materialOn;
  const sideMaterial = vibrancy || acrylic;
  const [paneTools, setPaneTools] = useState<Record<number, string>>({});
  useEffect(() => {
    if (!layout) return;
    const ids = layout.tabs.flatMap((t) => L.leaves(t.root).map((l) => l.leaf.pane));
    const missing = ids.filter((id) => !paneTools[id] && !conn.lastScreenText(id));
    if (missing.length === 0) return;
    const stops = missing.map((id) =>
      conn.peekScreen(id, (text) => setPaneTools((m) => (m[id] === text ? m : { ...m, [id]: text }))),
    );
    return () => stops.forEach((s) => s());
  }, [layout, conn, paneTools]);
  // Fila de mensagens ao agente (msg_queue.go): a janela repete a fase de cada agente a cada 1,5 s e o
  // Studio manda a próxima mensagem quando ele fica pronto. Desligada por padrão: sem fila, só pergunta.
  const [mq, setMq] = useState<QueueView>({ enabled: false, views: {} });
  const [, bumpHooks] = useState(0);
  const mqSnapRef = useRef(snap);
  mqSnapRef.current = snap;
  useEffect(() => {
    if (isRemote() || readOnly) return;
    let stop = false;
    const tick = () => {
      const s = mqSnapRef.current;
      const report = () => {
        const panes = queueReports(s.panes ?? [], (pane) => !!s.agents[pane], (pane) => conn.lastScreenText(pane));
        conn
          .api<QueueView>("/api/msgqueue/report", { panes })
          .then((v) => !stop && setMq((old) => (JSON.stringify(old) === JSON.stringify(v) ? old : v)))
          .catch(() => undefined);
      };
      conn
        .api<{ phases: Record<string, { phase: "running" | "waiting" | "ready"; at: number }> }>("/api/agent-phase")
        .then((v) => {
          if (stop) return;
          if (noteAgentHooks(v.phases)) bumpHooks((n) => n + 1);
        })
        .catch(() => undefined)
        .finally(report);
    };
    tick();
    const t = window.setInterval(tick, 1500);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn, readOnly]);
  // Hibernar agentes parados (hibernate.go): a mesma fase, com a tela confirmando o prompt
  // vazio, a cada 1,5 s. Desligado por padrão: o Studio só decide com a opção ligada.
  const [hib, setHib] = useState<HibView>(HIB_EMPTY);
  const hibOnRef = useRef(false);
  hibOnRef.current = !!hib.settings.on || Object.keys(hib.panes).length > 0;
  useEffect(() => {
    if (isRemote() || readOnly) return;
    let stop = false;
    const tick = () => {
      const s = mqSnapRef.current;
      // desligada: só pergunta o estado (lista vazia), sem ler as telas
      const panes = hibOnRef.current ? hibReports(s.panes ?? [], (pane) => conn.lastScreenText(pane)) : [];
      conn
        .api<HibView>("/api/hibernate/report", { panes })
        .then((v) => !stop && setHib((old) => (JSON.stringify(old) === JSON.stringify(v) ? old : v)))
        .catch(() => undefined);
    };
    tick();
    const t = window.setInterval(tick, 1500);
    return () => {
      stop = true;
      window.clearInterval(t);
    };
  }, [conn, readOnly]);
  const hibAct = (path: string, body: Record<string, unknown>) =>
    conn
      .api<HibView>(`/api/hibernate/${path}`, body)
      .then((v) => setHib(v))
      .catch((e: Error) => setNotice(e.message));
  const sidebarCollapsed = sidebarPrefs.collapsed;
  // Estilo da interface (Configurações > Aparência): sem escolha, Original no Windows e Mac no Mac.
  const sideCard = sidebarPrefs.look === "card";
  // Estilo "Original" (sem cartões): o terminal também fica colado (index.css, bt-style-original).
  useEffect(() => setOriginalStyle(!sideCard), [sideCard]);
  const origStyle = useOriginalStyle();
  const [dragWidth, setSidebarWidth] = useState<number | null>(null);
  const [dragFiles, setFilesWidth] = useState<number | null>(null);
  const sidebarWidth = dragWidth ?? sidebarPrefs.width ?? 288;
  const filesWidth = dragFiles ?? sidebarPrefs.files_width ?? 308;
  // Evita reenviar vibrancy/sidebar/gutter a cada re-render (status de
  // agente etc.): o nativo reaplicava máscara e travava a UI no Mac.
  const lastNativeShell = useRef({ vib: "", tune: "", side: "", gutter: "" });
  useEffect(() => {
    document.documentElement.classList.toggle("bt-vibrancy", vibrancy);
    document.documentElement.classList.toggle("bt-acrylic", acrylic);
    document.documentElement.style.setProperty("--bt-side", `${sidebarCollapsed ? 48 : sidebarWidth}px`);
    const dark = document.documentElement.classList.contains("dark");
    const topbarRgb = dark ? "19 19 19" : "236 236 236";
    document.documentElement.style.setProperty("--bt-topbar-rgb", topbarRgb);
    document.documentElement.style.setProperty("--bt-topbar", `rgb(${topbarRgb})`);
    // O vão tem de ser opaco. Transparente deixa o material nativo aparecer.
    document.body.style.background = sideMaterial ? "transparent" : "";

    if (isWinAcrylicHost()) {
      winCommand(acrylic ? "acrylic:1" : "acrylic:0");
      return;
    }
    if (!isMacTitlebar()) return;
    const w = window as unknown as {
      webkit?: { messageHandlers?: { bethVibrancy?: { postMessage: (v: string) => void }; bethSidebar?: { postMessage: (v: string) => void } } };
    };
    const vib = vibrancy ? "1" : "0";
    if (lastNativeShell.current.vib !== vib) {
      lastNativeShell.current.vib = vib;
      w.webkit?.messageHandlers?.bethVibrancy?.postMessage(vib);
    }
    const power = (snap.settings?.ui_theme?.glass || 55) / 100;
    const alpha = (snap.settings?.ui_theme?.glass_alpha || 70) / 100;
    document.documentElement.style.setProperty("--bt-preview-vibrancy-opacity", String(0.34 + alpha * 0.32));
    // Véu do liquid glass (Ver selecionado / chat): cor = accent do tema.
    const accentParts = getComputedStyle(document.documentElement).getPropertyValue("--bt-accent").trim().split(/\s+/).map(Number);
    const [ar, ag, ab] = accentParts.length >= 3 && accentParts.every((n) => Number.isFinite(n)) ? accentParts : [0, 120, 212];
    // Último campo: 1 = tema escuro (véu/texto do vidro), 0 = claro.
    const tune = `${power},${alpha},${Math.round(ar)},${Math.round(ag)},${Math.round(ab)},${dark ? 1 : 0}`;
    if (lastNativeShell.current.tune !== tune) {
      lastNativeShell.current.tune = tune;
      (w.webkit?.messageHandlers as { bethGlassTune?: { postMessage: (v: string) => void } } | undefined)?.bethGlassTune?.postMessage(tune);
    }
    const width = !vibrancy ? 0 : sidebarCollapsed ? 48 : sidebarWidth;
    const side = String(width);
    if (lastNativeShell.current.side !== side) {
      lastNativeShell.current.side = side;
      w.webkit?.messageHandlers?.bethSidebar?.postMessage(side);
    }
    // Cor explícita com vírgulas: o vão nativo tem de bater com a topbar.
    // Probe + rgb sem vírgula falhava e o AppKit caía no default quase preto.
    const gutter = dark ? "rgb(19, 19, 19)" : "rgb(236, 236, 236)";
    if (lastNativeShell.current.gutter !== gutter) {
      lastNativeShell.current.gutter = gutter;
      (w.webkit?.messageHandlers as { bethGutter?: { postMessage: (v: string) => void } } | undefined)?.bethGutter?.postMessage(gutter);
    }
  }, [vibrancy, acrylic, sideMaterial, sidebarCollapsed, sidebarWidth, snap.settings?.ui_theme?.glass, snap.settings?.ui_theme?.glass_alpha, uiColors, uiPreview]);
  const previewOpen = !!filePreviewPath;
  useEffect(() => {
    if (!isMacTitlebar() || !vibrancy || previewOpen) {
      const off = window as unknown as { webkit?: { messageHandlers?: { bethGlass?: { postMessage: (v: string) => void } } } };
      off.webkit?.messageHandlers?.bethGlass?.postMessage("[]");
      return;
    }
    // Silhueta branca (só alfa). O AppKit pinta com bethGlassInk — no tema
    // claro a guia inativa fica escura; selecionado/accent fica branco.
    const SILHOUETTE: [number, number, number] = [255, 255, 255];
    type IconShot = { p: string; mono: boolean };
    const pngCache = new Map<string, IconShot>();
    const toPng = (src: string, key: string, recolor: [number, number, number] | null, mono: boolean): Promise<IconShot> => {
      const hit = pngCache.get(key);
      if (hit) return Promise.resolve(hit);
      return new Promise((resolve) => {
        const img = new Image();
        img.onload = () => {
          const c = document.createElement("canvas");
          c.width = 64;
          c.height = 64;
          const ctx = c.getContext("2d");
          if (!ctx) return resolve({ p: "", mono });
          ctx.drawImage(img, 0, 0, 64, 64);
          if (recolor) {
            const [ir, ig, ib] = recolor;
            const px = ctx.getImageData(0, 0, 64, 64);
            for (let i = 0; i < px.data.length; i += 4) {
              if (px.data[i + 3] < 8) continue;
              px.data[i] = ir;
              px.data[i + 1] = ig;
              px.data[i + 2] = ib;
            }
            ctx.putImageData(px, 0, 0);
          }
          const data = c.toDataURL("image/png").split(",")[1] || "";
          const shot = { p: data, mono };
          if (data) pngCache.set(key, shot);
          resolve(shot);
        };
        img.onerror = () => resolve({ p: "", mono });
        img.src = src;
      });
    };
    /** Ícone da ferramenta — nunca o SVG do X de fechar a aba. */
    const toolSvg = (el: Element): SVGElement | null => {
      for (const s of el.querySelectorAll("svg")) {
        if (s.closest(".bt-tab-close")) continue;
        return s as SVGElement;
      }
      return null;
    };
    const toolImg = (el: Element): HTMLImageElement | null =>
      (el.querySelector("img.bt-tool-icon") as HTMLImageElement | null) || null;
    const toolMask = (el: Element): HTMLElement | null =>
      (el.querySelector("span.bt-tool-icon") as HTMLElement | null) || null;
    const maskUrl = (el: HTMLElement): string => {
      const st = getComputedStyle(el);
      return (st.webkitMaskImage || st.maskImage || "").match(/url\(["']?([^"')]+)/)?.[1] || "";
    };
    /** SVG só com currentColor / preto / branco → silhueta; senão (Gemini) mantém cor. */
    const svgIsMono = (svg: SVGElement): boolean => {
      for (const n of svg.querySelectorAll("*")) {
        for (const v of [n.getAttribute("fill"), n.getAttribute("stroke")]) {
          if (!v || v === "none" || v === "currentColor") continue;
          const low = v.toLowerCase();
          if (low === "#fff" || low === "#ffffff" || low === "#000" || low === "#000000" || low === "#0a0a0a") continue;
          if (low.startsWith("#") || low.startsWith("rgb")) return false;
        }
      }
      return true;
    };
    const glassOn = (el: Element) =>
      el.classList.contains("bt-glass-on") || el.classList.contains("bt-tab-tool-over");
    const iconPng = (el: Element): Promise<IconShot> => {
      const imgEl = toolImg(el);
      if (imgEl?.src) return toPng(imgEl.src, `img:${imgEl.src}`, null, false);
      const mask = toolMask(el);
      if (mask) {
        const url = maskUrl(mask);
        if (url) return toPng(url, `mask:${url}`, SILHOUETTE, true);
      }
      const svg = toolSvg(el);
      if (!svg) return Promise.resolve({ p: "", mono: true });
      const mono = svgIsMono(svg);
      const key = `svg:${svg.outerHTML}:${mono ? "m" : "c"}`;
      const clone = svg.cloneNode(true) as SVGElement;
      if (!clone.getAttribute("xmlns")) clone.setAttribute("xmlns", "http://www.w3.org/2000/svg");
      clone.setAttribute("width", "32");
      clone.setAttribute("height", "32");
      if (mono) {
        clone.setAttribute("color", "#ffffff");
        clone.querySelectorAll("*").forEach((n) => {
          const stroke = n.getAttribute("stroke");
          const fill = n.getAttribute("fill");
          if (stroke === "currentColor" || stroke == null) n.setAttribute("stroke", "#ffffff");
          if (fill === "currentColor") n.setAttribute("fill", "#ffffff");
        });
      }
      const xml = new XMLSerializer().serializeToString(clone);
      const src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(xml);
      return toPng(src, key, mono ? SILHOUETTE : null, mono);
    };
    const w = window as unknown as { webkit?: { messageHandlers?: { bethGlass?: { postMessage: (v: string) => void } } } };
    let last = "";
    let disposed = false;
    let request = 0;
    let delivered = 0;
    const lastIcon = new Map<string, IconShot>();
    const iconCacheKey = (el: Element): string => {
      const imgEl = toolImg(el);
      if (imgEl?.src) return `img:${imgEl.src}`;
      const mask = toolMask(el);
      if (mask) {
        const url = maskUrl(mask);
        if (url) return `mask:${url}`;
      }
      const svg = toolSvg(el);
      if (!svg) return "";
      return `svg:${svg.outerHTML}:${svgIsMono(svg) ? "m" : "c"}`;
    };
    const cachedShot = (el: Element): IconShot => {
      const key = iconCacheKey(el);
      if (!key) return { p: "", mono: true };
      return pngCache.get(key) || lastIcon.get(key) || { p: "", mono: true };
    };
    const collect = () => {
      const modal = !!document.querySelector(".bt-modal");
      const found = modal
        ? [...document.querySelectorAll(".bt-glass-sample")]
        : [
            ...document.querySelectorAll(
              ".bt-tab:not(.bt-tab-active), .bt-tab-tool, .bt-sidebar .bt-glass, .bt-sidebar .bt-search, .bt-sidebar .bt-chip.bt-glass-on, .bt-sidebar .bt-chat.bt-glass-on",
            ),
          ];
      return nativeGlassPlates(true, found);
    };
    const post = (nodes: Element[], shots: IconShot[]) => {
      const rects: { x: number; y: number; w: number; h: number; r: number; p: string; t: string; sub: string; hov: number; f: number; on: number; ph: number; tip: number; side: string; ax: number; wrap: number; row: number; mono: number }[] = [];
      nodes.forEach((el, i) => {
        const b = el.getBoundingClientRect();
        const chat = el.classList.contains("bt-chat");
        // Chat selecionado é mais alto (cwd + na aba + fase).
        if (b.width < 8 || b.height < 4 || b.width > 420 || b.height > (chat ? 200 : 110)) return;
        if (b.bottom < 0 || b.top > window.innerHeight) return;
        const rad = parseFloat(getComputedStyle(el).borderTopLeftRadius) || 8;
        const field = el.classList.contains("bt-search");
        const tip = el.classList.contains("bt-tip");
        const input = el.querySelector("input");
        const typed = input?.value || "";
        const name = field
          ? typed || input?.placeholder || "Buscar terminal ou pasta"
          : tip
            ? (el.querySelector(".font-medium")?.textContent || "").trim()
            : (el.textContent || "").replace(/\s+/g, " ").trim();
        const sub = tip ? (el.querySelector(".text-white\\/70")?.textContent || "").trim() : "";
        const ikey = iconCacheKey(el);
        let shot = field || chat ? { p: "", mono: true } : shots[i] || { p: "", mono: true };
        // Sem ícone no cache (Claude PNG ainda carregando) não posta vazio —
        // senão o vidro some o Claude e sobra só o X de fechar da página.
        if (!field && !chat && !shot.p && ikey) shot = lastIcon.get(ikey) || shot;
        if (!field && !chat && shot.p && ikey) lastIcon.set(ikey, shot);
        const fields = glassPlateFields(el.className, name);
        rects.push({
          x: Math.round(b.x),
          y: Math.round(b.y),
          w: Math.round(b.width),
          h: Math.round(b.height),
          r: field ? 16 : Math.round(rad),
          // Chat: placa só material; nome/na aba/badge ficam no HTML por cima.
          p: chat ? "" : shot.p,
          t: chat ? "" : name.slice(0, 48),
          sub: chat ? "" : sub.slice(0, 48),
          hov: el.matches(":hover") ? 1 : 0,
          f: field ? 1 : 0,
          tip: tip ? 1 : 0,
          side: tip ? el.getAttribute("data-tip-side") || "below" : "",
          ax: tip ? Number(el.getAttribute("data-tip-arrow") || 0) : 0,
          on: glassOn(el) ? 1 : 0,
          ph: field && !typed ? 1 : 0,
          wrap: el.classList.contains("bt-mode") ? 1 : 0,
          row: fields?.row ?? 0,
          mono: shot.mono ? 1 : 0,
        });
      });
      rects.sort((a, b) => a.tip - b.tip);
      const json = JSON.stringify(rects);
      if (json === last) return;
      last = json;
      w.webkit?.messageHandlers?.bethGlass?.postMessage(json);
    };
    // Posição no mesmo frame (cache de ícone). Sem esperar PNG no resize.
    const sendFast = () => {
      if (disposed) return;
      const nodes = collect();
      post(nodes, nodes.map(cachedShot));
    };
    // Completa ícones que ainda não estão no cache.
    const sendFull = () => {
      const sequence = ++request;
      const nodes = collect();
      post(nodes, nodes.map(cachedShot));
      void Promise.all(nodes.map(iconPng)).then((shots) => {
        if (disposed || sequence < delivered) return;
        delivered = sequence;
        post(nodes, shots);
      });
    };
    let frame = 0;
    const kick = () => {
      if (frame) return;
      frame = window.requestAnimationFrame(() => {
        frame = 0;
        sendFull();
      });
    };
    // Enquanto redimensiona, posta a cada frame — senão o vidro atrasa ~120 ms.
    let resizeLive = 0;
    let resizeIdle = 0;
    const onResize = () => {
      if (!resizeLive) {
        const tick = () => {
          sendFast();
          resizeLive = window.requestAnimationFrame(tick);
        };
        resizeLive = window.requestAnimationFrame(tick);
      }
      window.clearTimeout(resizeIdle);
      resizeIdle = window.setTimeout(() => {
        if (resizeLive) window.cancelAnimationFrame(resizeLive);
        resizeLive = 0;
        sendFull();
      }, 90);
    };
    kick();
    // Rede de segurança: mutações/hover cobrem o normal. 200 ms + mouseover
    // no document inteiro (xterm) rebentava o WebKit e a main thread.
    const timer = window.setInterval(kick, 1000);
    window.addEventListener("resize", onResize);
    window.visualViewport?.addEventListener("resize", onResize);
    // Hover/input: só rAF (kick), e só na sidebar/abas — mouse sobre o
    // terminal não deve reconstruir liquid glass.
    const onGlassHover = (e: Event) => {
      const t = e.target;
      if (!(t instanceof Element)) return;
      if (!t.closest(".bt-sidebar, .bt-tabstrip, .bt-tip, .bt-modal")) return;
      kick();
    };
    document.addEventListener("mouseover", onGlassHover);
    document.addEventListener("mouseout", onGlassHover);
    document.addEventListener("input", kick);
    document.addEventListener("transitionrun", kick);
    // Largura da sidebar (arraste) muda style a cada pixel — posta na hora,
    // sem reiniciar este efeito (sidebarWidth não entra nas deps).
    // Classe de agente (rodando/pronto) muda muitas vezes: agrupa em 80 ms.
    // Nunca observar document.body: o xterm muda o DOM a cada paint do
    // agente e reconstruía o liquid glass sem parar (UI congelava no Mac).
    let mutTimer = 0;
    const watch = new MutationObserver(() => {
      if (mutTimer) return;
      mutTimer = window.setTimeout(() => {
        mutTimer = 0;
        sendFast();
        kick();
      }, 80);
    });
    const glassRoots = () =>
      [document.querySelector(".bt-sidebar"), document.querySelector(".bt-tabstrip")].filter(
        (n): n is Element => !!n,
      );
    for (const root of glassRoots()) {
      watch.observe(root, { childList: true, subtree: true, attributes: true, attributeFilter: ["class", "style"] });
    }
    watch.observe(document.documentElement, { attributes: true, attributeFilter: ["style", "class"] });
    return () => {
      disposed = true;
      window.clearInterval(timer);
      window.clearTimeout(resizeIdle);
      window.clearTimeout(mutTimer);
      if (frame) window.cancelAnimationFrame(frame);
      if (resizeLive) window.cancelAnimationFrame(resizeLive);
      window.removeEventListener("resize", onResize);
      window.visualViewport?.removeEventListener("resize", onResize);
      document.removeEventListener("mouseover", kick);
      document.removeEventListener("mouseout", kick);
      document.removeEventListener("input", kick);
      document.removeEventListener("transitionrun", kick);
      watch.disconnect();
    };
  }, [vibrancy, previewOpen]);
  const saveSidebar = (patch: Partial<SidebarPrefs>) => {
    const next = { ...sidebarPrefs, ...patch };
    setSidebarLocal(next);
    setSidebarWidth(null);
    conn
      .api<SettingsEvent>("/api/settings/sidebar", next)
      .then((s) => {
        conn.setSettings(s);
        setSidebarLocal(null);
      })
      .catch((e: Error) => setError(`Não foi possível salvar a barra lateral: ${e.message}`));
  };
  const waitingNow = Object.values(snap.agents).filter((a) => paneById.has(a.pane));
  const waitingCount = waitingNow.length;
  const firstWaiting = waitingNow.sort((a, b) => a.since - b.since)[0]?.pane;

  const goPane = (pane: number) => {
    act?.open(pane);
    setFlash((f) => ({ pane, n: (f?.n ?? 0) + 1 }));
  };

  // Terminal criado no host: espera o pane aparecer na lista e cria a aba
  // (ou destaca em janela nova). Se pediu agente, digita o comando.
  useEffect(() => {
    if (!pendingSpawn || !layout || !snap.panes) return;
    if (snap.panes.some((p) => p.pane_id === pendingSpawn.pane)) {
      const pane = pendingSpawn.pane;
      const agentCmd = pendingSpawn.agentCmd;
      if (pendingSpawn.detach) {
        void conn
          .api("/api/term/detach", { pane_id: pane })
          .catch((e: Error) => setError(`Não foi possível abrir a janela nova: ${e.message}`));
      } else {
        const l = L.addTab(layout, pendingSpawn.name, pane);
        if (pendingSpawn.quiet && layout.active) commit({ ...l, active: layout.active });
        else {
          commit(l);
          focusPane(l.active, pane);
        }
      }
      if (agentCmd) {
        window.setTimeout(() => {
          if (!conn.send(pane, agentCmd + "\r")) setError("Terminal criado, mas o agente não recebeu o comando.");
        }, 400);
      }
      setPendingSpawn(null);
      return;
    }
    const t = window.setTimeout(
      () => {
        setPendingSpawn(null);
        setError("O terminal foi criado, mas ainda não apareceu na lista do BethStudio. Procure em Não organizados.");
      },
      Math.max(0, 8000 - (Date.now() - pendingSpawn.at)),
    );
    return () => window.clearTimeout(t);
  }, [pendingSpawn, layout, snap.panes, commit, conn]);

  return (
    <div className={cn("flex h-full flex-col text-text-1", sideMaterial ? "" : "bg-bg-body")}>
      <TopResizeEdges state={winState} />
      <TooltipLayer />
      {/* Avisos */}
      {snap.socket === "closed" && (
        <Banner tone="err">
          Sem conexão com o bethstudio-web. Tentando reconectar…
          <button className="ml-3 rounded bg-white/10 px-2 py-0.5 hover:bg-white/20" onClick={() => conn.reconnectNow()}>
            Reconectar agora
          </button>
        </Banner>
      )}
      {bridgeDown && (
        <Banner tone="warn">{snap.status?.message || "Ponte com o Beth Studio indisponível."}</Banner>
      )}
      {snap.lastError && (
        <Banner tone="warn" onClose={() => conn.clearError()}>
          {snap.lastError}
        </Banner>
      )}
      {error && (
        <Banner tone="warn" onClose={() => setError(null)}>
          {error}
        </Banner>
      )}

      <div className="flex min-h-0 flex-1">
        <div
          className={cn(
            "bt-side-col relative h-full shrink-0 self-stretch overflow-hidden",
            sideAnim && "bt-side-anim",
            dragWidth != null && "bt-side--dragging",
          )}
          style={{ width: sidebarCollapsed ? 48 : sidebarWidth, background: sideMaterial ? "transparent" : "var(--bt-topbar)" }}
        >
        {/* Faixa dos botões de janela do Mac; no Windows a barra lateral vai até o topo. */}
        {isMacTitlebar() && <div
          className="bt-mac-gutter absolute inset-x-0 top-0 z-30 h-10"
          style={{ background: "var(--bt-topbar)" }}
          title="Arraste para mover a janela"
          onMouseDown={(e) => {
            if (!isMacTitlebar() || e.button !== 0 || e.detail > 1) return;
            e.preventDefault();
            dragMacWindow();
          }}
          onDoubleClick={() => isMacTitlebar() && zoomMacWindow()}
        />}
        <div
          className="bt-side-slot bt-side-slot-left absolute inset-x-0"
          style={{
            // Mac: a faixa de 40 px é dos botões da janela; no Windows a barra vai até o topo.
            top: isMacTitlebar() ? 40 : sideCard ? 8 : 0,
            bottom: sideCard ? 8 : 0,
            height: "auto",
            padding: sideCard ? "0 8px" : 0,
            background: sideMaterial ? "transparent" : undefined,
          }}
        >
        <aside
          className={cn(
            "bt-sidebar relative h-full overflow-hidden",
            sideMaterial ? "bg-transparent" : "bg-bg-panel",
            sideCard ? "bt-side-card" : "border-r border-border",
            sidebarCollapsed && "flex flex-col items-center gap-1 overflow-y-auto overflow-x-hidden pb-2 [scrollbar-width:none]",
          )}
          style={{ width: "100%" }}
        >
        {sidebarCollapsed ? (
          <>
            {!isMacTitlebar() && <AppTitle compact />}
            <IconButton label="Mostrar a barra lateral" onClick={() => saveSidebar({ collapsed: false })}>
              <PanelLeftOpen size={16} />
            </IconButton>
            <div className="my-0.5 w-6 shrink-0 border-t border-border" />
            {studioActions.map((a) => (
              <IconButton key={a.id} label={a.title} onClick={a.onClick}>
                {a.icon}
              </IconButton>
            ))}
            {waitingCount > 0 && (
              <button
                className="mt-1 flex h-7 min-w-7 items-center justify-center gap-1 rounded-full bg-status-warn/20 px-1.5 text-[11px] font-bold text-status-warn ring-1 ring-status-warn/50 hover:bg-status-warn/30"
                title={`${waitingCount} agente(s) aguardando — clique para ir até o primeiro`}
                onClick={() => goPane(firstWaiting!)}
              >
                <span className="h-2 w-2 animate-pulse rounded-full bg-status-warn" />
                {waitingCount}
              </button>
            )}
            {!isRemote() && (limitMeter || aiAccounts) ? (
              <div className="mt-auto flex flex-col items-center">
                {aiAccounts && <AiAccountsRail conn={conn} />}
                {limitMeter && <LimitMeter conn={conn} notify={notifyPrefs} />}
                <SysMeter conn={conn} onOpen={() => setTaskManager(true)} />
              </div>
            ) : (
              !isRemote() && <SysMeter conn={conn} onOpen={() => setTaskManager(true)} />
            )}
          </>
        ) : (
          <div className="h-full">
            <div
              className="absolute -right-1 top-10 z-20 h-[calc(100%-2.5rem)] w-2 cursor-col-resize hover:bg-accent/40"
              title="Arraste para mudar a largura"
              onMouseDown={(e) => {
                e.preventDefault();
                const x0 = e.clientX;
                const w0 = sidebarWidth;
                let w = w0;
                const move = (ev: MouseEvent) => {
                  w = Math.max(200, Math.min(640, w0 + ev.clientX - x0));
                  setSidebarWidth(w);
                };
                const up = () => {
                  window.removeEventListener("mousemove", move);
                  window.removeEventListener("mouseup", up);
                  document.body.style.cursor = "";
                  saveSidebar({ width: w });
                };
                document.body.style.cursor = "col-resize";
                window.addEventListener("mousemove", move);
                window.addEventListener("mouseup", up);
              }}
              onDoubleClick={() => {
                setSidebarWidth(288);
                saveSidebar({ width: 288 });
              }}
            />
            {layout && act && (
              <Sidebar
                mode={(snap.settings?.sidebar?.view as SidebarMode) || modeLocal}
                onMode={(m) => {
                  setMode(m);
                  saveSidebar({ view: m });
                }}
                kindFilter={sidebarPrefs.kinds ?? []}
                tabTitle={(t) => L.tabDisplayName(t, layout.tabs.indexOf(t), (p) => {
                  const info = paneById.get(p);
                  return info ? paneIdentity({ title: info.title, kind_label: info.kind_label, tool: info.tool, agent: info.agent_name, stored: L.leaves(t.root).find((l) => l.leaf.pane === p)?.leaf.tool, screen: paneTools[p] ?? conn.lastScreenText(p) }, paneLabel(info)).name : undefined;
                }, focus[t.id] ?? null)}
                onKindFilter={(kinds) => saveSidebar({ kinds })}
                kindOrder={sidebarPrefs.kind_order}
                splitByKind={sidebarPrefs.split_by_kind !== false}
                onSplitByKind={(on) => saveSidebar({ split_by_kind: on })}
                onReopenClosed={reopenClosedAt}
                paneScreen={(pane) => paneTools[pane] ?? conn.lastScreenText(pane)}
                panes={snap.panes}
                layout={layout}
                focusedPane={focusedPane}
                onOpen={act.open}
                onOpenBeside={act.openBeside}
                onClosePane={act.unorganize}
                onActivateTab={(id) => commit(L.setActive(layout, id))}
                onDropToTab={(pane, id) => act.dropOnTab(pane, id)}
                onRemoveGone={(tabId, path) => commit(L.removeLeafAt(layout, tabId, path))}
                onMenu={(pane, x, y) => {
                  setSplitMenu(null);
                  setMenu({ pane, x, y });
                }}
                agents={snap.agents}
                onGoAgent={goPane}
                onDismissAgent={(pane) => conn.dismissAgent(pane)}
                onCollapse={() => saveSidebar({ collapsed: true })}
                actions={studioActions}
                status={undefined}
                search={searchState}
                where={where}
                resultActions={resultActions!}
                notify={notifyPrefs}
                onNotify={setNotifyPrefs}
                footer={!isRemote() && aiAccounts ? <AiAccountsPanel conn={conn} /> : undefined}
              />
            )}
          </div>
        )}
        </aside>
        </div>
        </div>

        <main className={cn(origStyle ? "flex min-w-0 flex-1 flex-col" : "bt-main flex min-w-0 flex-1 flex-col", isMacTitlebar() && "bt-main-mac")}>
          {layout && act && (
            <TabBar
              layout={layout}
              onActivate={(id) => {
                setHomeActive(false);
                commit(L.setActive(layout, id));
              }}
              home={{
                open: homeOpen,
                active: homeActive,
                onActivate: () => setHomeActive(true),
                onClose: () => {
                  setHomeOpen(false);
                  setHomeActive(false);
                },
                onOpen: openHome,
              }}
              onAdd={() => commit(L.addTab(layout, ""))}
              tabTitle={(t, i) => L.tabDisplayName(t, i, (p) => {
                const info = paneById.get(p);
                return info ? paneIdentity({ title: info.title, kind_label: info.kind_label, tool: info.tool, agent: info.agent_name, stored: L.leaves(t.root).find((l) => l.leaf.pane === p)?.leaf.tool, screen: paneTools[p] ?? conn.lastScreenText(p) }, paneLabel(info)).name : undefined;
              }, focus[t.id] ?? null)}
              paneScreen={(pane) => paneTools[pane] ?? conn.lastScreenText(pane)}
              onTool={(tabId, tool) => commit(L.setTabTool(getLayout() ?? layout, tabId, tool))}
              tabIdentity={(t) => {
                const ls = L.leaves(t.root).filter((l) => !l.leaf.gone);
                const pick = ls.find((l) => l.leaf.pane === focus[t.id]) ?? ls[0];
                const info = pick ? paneById.get(pick.leaf.pane) : undefined;
                if (!info) return { name: "" };
                return paneIdentity({ title: info.title, kind_label: info.kind_label, tool: info.tool, agent: info.agent_name, stored: pick.leaf.tool, screen: paneTools[pick.leaf.pane] ?? conn.lastScreenText(pick.leaf.pane) }, paneLabel(info));
              }}
              onRename={renameTabAndPanes}
              onClose={closeTabKeep}
              onReopenClosed={layout.closed?.length ? reopenClosed : undefined}
              onMoveTab={(id, to) => commit(L.moveTab(layout, id, to))}
              onDropPane={act.dropOnTab}
              onTearOffTab={readOnly || isRemote() ? undefined : (id) => act.tearOffTab(id)}
              onSearch={() => setPalette(true)}
              onGrid={() => setTermGrid(true)}
              filesOpen={filesOpen}
              onToggleFiles={() => {
                if (!activeTab) return;
                const flipped = toggleFolderPanel(filesNow, activeTab.id, activeTab.files_open === true);
                if (flipped.open) setFilesKeep(true);
                setFilesNow(flipped.next);
                if (layout) commit(L.setTabFilesOpen(layout, activeTab.id, flipped.open));
              }}
              onGeneral={() => openSettings("aparencia")}
              onTaskManager={() => setTaskManager(true)}
              onDatabase={openDatabase}
              onTools={() => setToolScreen("ssh")}
              onNewFile={() => newScratch(focusedFolder())}
              onSpeak={readOnly || focusedPane === null ? undefined : () => speakHere(focusedPane)}
              hideActions
              waitingTabs={waitingTabs}
              sidebarCollapsed={sidebarCollapsed}
              onToggleSidebar={() => saveSidebar({ collapsed: !sidebarCollapsed })}
              alerts={
                <>
                  <CpuLimitButton conn={conn} limit={snap.cpuLimit} />
                  <RamLimitButton conn={conn} limit={snap.ramLimit} />
                  <AgentProcsBell conn={conn} items={snap.agentProcs} />
                  <CpuHogsBell conn={conn} items={snap.cpuHogs} />
                  {!isRemote() && <ProcsAlertBell alert={snap.procsAlert} onOpen={() => setIdleOpen(true)} />}
                  {notifyPrefs.inbox && act && (
                    <InboxBell
                      items={inboxList(inbox.state)}
                      unread={unreadCount(inbox.state)}
                      panes={snap.panes ?? []}
                      onMarkAll={inbox.markAllRead}
                      onOpen={(pane) => {
                        inbox.markRead(pane);
                        act.open(pane);
                        setFlash((f) => ({ pane, n: (f?.n ?? 0) + 1 }));
                      }}
                    />
                  )}
                </>
              }
              status={sidebarCollapsed ? connLed : undefined}
              onNewTab={() => setNewTab(true)}
              tabTerminal={tabTerminal}
              tabSessionNames={readOnly ? undefined : tabSessionNames}
              onClaudeIcon={readOnly ? undefined : renameClaudeFromTab}
              claudeIconTitle={claudeIconTitle}
            />
          )}
          <ConfigNoticeBanner conn={conn} onOpen={() => openSettings("copias")} />
          {!readOnly && <PonteRegBanner conn={conn} onOpen={() => openSettings("ponte")} />}
          {!restoreDismissed && restoreInfo && <RestoreBanner conn={conn} info={restoreInfo} onDismiss={() => setRestoreDismissed(true)} onShowPane={(p) => act?.open(p)} />}
          {snap.resumeOffers.length > 0 && <ResumeBanner conn={conn} offers={snap.resumeOffers} nameOf={(id) => storedName(id) || undefined} />}
          <div className={cn("bt-stage flex min-h-0 flex-1", (filesOpen || filesKeep || rightOverlay) && "bt-stage-files")}>
          <div className={origStyle ? "flex min-h-0 min-w-0 flex-1 flex-col p-2" : "bt-term-frame flex min-h-0 min-w-0 flex-1 flex-col bg-bg-term"}>
            {hostBanner(snap.host, isMacTitlebar() ? "mac" : "windows") && (
              <HostBanner conn={conn} info={hostBanner(snap.host, "windows")!} />
            )}
            {!layout || !act ? (
              <div className="flex flex-1 items-center justify-center text-text-2">Carregando…</div>
            ) : homeActive && !startOpen ? (
              <HomeTab
                conn={conn}
                panes={snap.panes}
                agents={snap.agents}
                hib={hib}
                agentProcs={snap.agentProcs}
                cpuHogs={snap.cpuHogs}
                restoreInfo={restoreInfo}
                restoreFinishedAt={snap.restoreFinishedAt}
                restoreHidden={restoreDismissed}
                onShowRestore={() => setRestoreDismissed(false)}
                readOnly={readOnly}
                onOpenPane={(pane) => {
                  setHomeActive(false);
                  act.open(pane);
                }}
                onOpenStart={() => {
                  setHomeActive(false);
                  setStartOpen(true);
                }}
                onOpenSettings={(sec) => openSettings(sec)}
                onTaskManager={() => setTaskManager(true)}
                onClose={() => {
                  setHomeOpen(false);
                  setHomeActive(false);
                }}
              />
            ) : startOpen || (!activeTab?.root && noTerminalsInTabs && !startHidden) ? (
              <StartPage
                conn={conn}
                layout={layout}
                commit={(l) => commit(l)}
                panes={snap.panes}
                agents={snap.agents}
                restore={snap.restore}
                restoreFinishedAt={snap.restoreFinishedAt}
                readOnly={readOnly}
                onNewTerminal={() => setStartHidden(true)}
                onClose={startOpen ? () => setStartOpen(false) : undefined}
              />
            ) : !activeTab?.root ? (
              <EmptyTabBoard
                conn={conn}
                shells={snap.shells}
                panes={snap.panes}
                readOnly={readOnly}
                dragging={drag?.kind === "pane"}
                onDrop={(pane) => act.dropOnTab(pane, layout.active)}
                onOpen={(pane) => act.dropOnTab(pane, layout.active)}
                onSpawn={(shell) => {
                  const tab = layout.active;
                  conn
                    .spawn({ shell_id: shell.id })
                    .then((ev) => {
                      commit(L.movePaneToTab(layout, ev.pane_id, tab));
                      focusPane(tab, ev.pane_id);
                    })
                    .catch((e: Error) => setError(e.message));
                }}
                onOpenTools={(kind) => setToolScreen(kind)}
              />
            ) : (
              <SplitView
                node={activeTab.root}
                onSizes={(path, sizes, done) => commit(L.setSizes(layout, activeTab.id, path, sizes), done ? 0 : -1)}
                onDropPane={act.dropOnPane}
                renderGone={(pane, path, title, cwd) => (
                  <GoneLeaf key={`g${pane}`} title={title} cwd={cwd} onRemove={() => commit(L.removeLeafAt(layout, activeTab.id, path))} />
                )}
                renderLeaf={(pane, path, overlay) =>
                  L.isPlaceholder(pane) ? (
                    <OpeningLeaf key={pane} title={(L.nodeAt(activeTab.root, path) as L.LeafNode | null)?.title} />
                  ) : (
                    <TerminalView
                      key={pane}
                      conn={conn}
                      paneId={pane}
                      pane={paneById.get(pane)}
                      listLoaded={snap.panes !== null}
                      readOnly={readOnly}
                      settings={snap.settings}
                      focused={activeLeaves.length > 1 && pane === focusedPane}
                      canClose
                      onFocus={() => focusPane(activeTab.id, pane)}
                      onClose={() => act.unorganize(pane)}
                      onHeaderDragStart={(e) => startPaneDrag(e, pane)}
                      onHeaderDragEnd={(e) => {
                        const outside = dragEndedOutside(e);
                        endDrag();
                        if (outside && !readOnly && !isRemote()) act.tearOffPanes([pane]);
                      }}
                      onOrganize={(x, y) => {
                        setSplitMenu(null);
                        setMenu({ pane, x, y });
                      }}
                      onAskKill={readOnly ? undefined : () => setKillTarget({ pane, mode: "encerrar" })}
                      onDetach={readOnly || isRemote() ? undefined : () => act.detach(pane)}
                      onAskSeparate={readOnly ? undefined : () => setSeparateTarget(pane)}
                      onSpeak={readOnly ? undefined : () => openSpeak(pane)}
                      onSolo={activeLeaves.length > 1 ? () => act.moveToNewTab(pane) : undefined}
                      overlay={overlay}
                      flashKey={flash?.pane === pane ? flash.n : undefined}
                      agent={snap.agents[pane]}
                      chat={
                        !isRemote() && chatSt.panes[String(pane)]
                          ? { mode: effectiveMode(chatSt, pane), onMode: (m: ChatMode) => setChatMode(pane, m), waiting: !!snap.agents[pane], agent: chatSt.panes[String(pane)].agent, session: chatSt.panes[String(pane)].session, changes: chatChanges(pane) }
                          : undefined
                      }
                      listen={!isRemote() && !!chatSt.panes[String(pane)]}
                      msgQueue={mq.enabled && (paneById.get(pane)?.agent_name || paneById.get(pane)?.agent) ? { view: mq.views[String(pane)], onView: setMq } : undefined}
                      questions={!isRemote() && !readOnly && !!chatSt.questions && !!chatSt.panes[String(pane)] && !chatSt.panes[String(pane)].agent}
                      agentNote={!!(papeis?.enabled && papeis.note && (paneById.get(pane)?.agent_name || paneById.get(pane)?.agent || paneById.get(pane)?.tool))}
                      hibernate={
                        hib.settings.on || hib.panes[String(pane)]
                          ? {
                              view: hib.panes[String(pane)],
                              never: hib.never.includes(pane),
                              onNever: (v: boolean) => void hibAct("never", { pane, never: v }),
                              onDismiss: () => void hibAct("dismiss", { pane }),
                              onWake: () => void hibAct("wake", { pane }),
                            }
                          : undefined
                      }
                      aloneInHost={aloneInHostTab(snap.panes, pane)}
                      onDismissAgent={() => conn.dismissAgent(pane)}
                      onNewSplit={readOnly ? undefined : (zone, x, y) => {
                        setMenu(null);
                        setSplitMenu({ pane, x, y, zone });
                      }}
                      onOpenFile={(path) => {
                        setGitDiff(null);
                        setFilePreviewPath(path);
                      }}
                      onOpenFolder={(path) => {
                        setGitDiff(null);
                        if (editorDocked) setFilePreviewPath(null); // o editor lateral ocupa o lugar do painel
                        if (activeTab) focusPane(activeTab.id, pane);
                        setCitedFolder({ pane, path });
                        setFilesOpen(true);
                      }}
                      onAgentFolder={readOnly ? undefined : (dest) => openAgentFolder(pane, dest)}
                    />
                  )
                }
              />
            )}
          </div>
          {activeTab && (filesOpen || filesKeep || rightOverlay) && (
            <div
              className={cn(
                "bt-side-slot bt-side-slot-right relative h-full min-h-0 shrink-0 self-stretch overflow-hidden",
                sideAnim && "bt-side-anim",
                dragFiles != null && "bt-side--dragging",
                !filesExpand && !rightOverlay && "pointer-events-none",
              )}
              style={{
                width: filesExpand || rightOverlay ? Math.max(filesWidth, rightOverlay ? 480 : 0) + 16 : 0,
                background: "var(--bt-topbar)",
              }}
              aria-hidden={!filesExpand && !rightOverlay}
              onTransitionEnd={(e) => {
                if (e.propertyName !== "width" || filesExpand || rightOverlay) return;
                setFilesKeep(false);
              }}
            >
              {/* Largura = filesWidth: o slot já tem 8 px de padding nos lados;
                  filesWidth+16 aqui comia o vão/radius da direita (overflow). */}
              <div
                className="relative h-full w-full"
                style={{ width: Math.max(filesWidth, rightOverlay ? 480 : 0) }}
              >
                <div
                  className="absolute -left-1 top-2 z-20 h-[calc(100%-1rem)] w-2 cursor-col-resize hover:bg-accent/40"
                  title="Arraste para mudar a largura da pasta"
                  onMouseDown={(e) => {
                    e.preventDefault();
                    const x0 = e.clientX;
                    const w0 = Math.max(filesWidth, rightOverlay ? 480 : 0);
                    let w = w0;
                    const move = (ev: MouseEvent) => {
                      w = Math.max(200, Math.min(720, w0 - (ev.clientX - x0)));
                      setFilesWidth(w);
                    };
                    const up = () => {
                      window.removeEventListener("mousemove", move);
                      window.removeEventListener("mouseup", up);
                      document.body.style.cursor = "";
                      saveSidebar({ files_width: w });
                    };
                    document.body.style.cursor = "col-resize";
                    window.addEventListener("mousemove", move);
                    window.addEventListener("mouseup", up);
                  }}
                  onDoubleClick={() => {
                    setFilesWidth(rightOverlay ? 520 : 308);
                    saveSidebar({ files_width: rightOverlay ? 520 : 308 });
                  }}
                />
                {gitDiff ? (
                  <GitDiffPanel
                    key={`diff:${gitDiff.path}`}
                    conn={conn}
                    path={gitDiff.path}
                    folder={gitDiff.folder}
                    onClose={() => setGitDiff(null)}
                    queueEnabled={mq.enabled}
                    readOnly={readOnly}
                    agents={folderAgents(gitDiff.folder)}
                  />
                ) : editorDocked && filePreviewPath ? (
                  <FilePreviewPanel
                    key={panelKey}
                    conn={conn}
                    path={filePreviewPath}
                    editOnOpen={editPath}
                    docked
                    onClose={() => setFilePreviewPath(null)}
                    onOpen={setFilePreviewPath}
                    onNewFile={newScratch}
                    onSaveUntitled={(content) => setBrowser({ mode: "new-file", initial: untitledDir, content })}
                  />
                ) : (
                  <div key={`files:${activeTab.id}`} className="bt-side-panel-slide h-full min-h-0">
                    <WorktreePanel
                      conn={conn}
                      folder={filesFolder()}
                      folderLabel={cited === null && focusedPane !== null ? shortCwd(paneById.get(focusedPane)?.cwd ?? "", 2) : ""}
                      onHome={cited === null ? undefined : () => setCitedFolder(null)}
                      onClose={() => {
                        setFilesOpen(false);
                        setCitedFolder(null);
                      }}
                      onOpenFile={(path) => {
                        setGitDiff(null);
                        setFilePreviewPath(path);
                      }}
                      onOpenDiff={(path) => {
                        setFilePreviewPath(null);
                        setGitDiff({ path, folder: filesFolder() });
                      }}
                      onShip={gitTasksOn && !readOnly ? (path) => setShipTarget({ path }) : undefined}
                      agents={folderAgents(filesFolder())}
                      readOnly={readOnly}
                    />
                  </div>
                )}
              </div>
            </div>
          )}
          </div>
        </main>
      </div>

      <StartupOverlay
        conn={conn}
        socket={snap.socket}
        paneCount={snap.panes ? snap.panes.length : null}
        layoutReady={!!layout && !!act}
        allPanes={(snap.panes ?? []).map((x) => ({ id: x.pane_id, label: paneLabel(x) }))}
        activePanes={activeLeaves.filter((l) => !l.leaf.gone && !L.isPlaceholder(l.leaf.pane) && paneById.has(l.leaf.pane)).map((l) => l.leaf.pane)}
      />
      <ZoomBadge />
      {speakPane !== null && (
        <SpeakDialog
          conn={conn}
          pane={speakPane}
          info={paneById.get(speakPane)}
          target={speakTo}
          settings={speakSettings}
          onClose={() => {
            const target = speakPane;
            setSpeakPane(null);
            if (speakTo === "chat") {
              act?.open(target); // em outra aba, o chat abre com o texto; o campo pega o foco sozinho
              return;
            }
            // foco de volta ao terminal (aba ativada, fim da tela) para o Enter
            returnFocus(target, () => act?.open(target));
          }}
          onOpenSettings={(section) => {
            setSpeakPane(null);
            openSettings(section ?? "ditado");
          }}
          onSent={setNotice}
        />
      )}
      {separateTarget !== null && (
        <SeparateDialog
          conn={conn}
          pane={separateTarget}
          info={paneById.get(separateTarget)}
          onClose={() => setSeparateTarget(null)}
          onDone={setNotice}
        />
      )}
      {!editorDocked && !editorSeparate && filePreviewPath && (
        <FilePreviewPanel
          key={panelKey}
          conn={conn}
          path={filePreviewPath}
          editOnOpen={editPath}
          onClose={() => setFilePreviewPath(null)}
          onOpen={setFilePreviewPath}
          onNewFile={newScratch}
          onSaveUntitled={(content) => setBrowser({ mode: "new-file", initial: untitledDir, content })}
        />
      )}
      {browser && (
        <FolderBrowser
          conn={conn}
          mode={browser.mode}
          initial={browser.initial}
          content={browser.content}
          onClose={() => setBrowser(null)}
          onPick={(p) => {
            if (browser.mode === "new-file") {
              // salvo: reabre o painel com o arquivo, ainda editando
              setPanelKey((k) => k + 1);
              setEditPath(p);
              setNotice(`Salvo em ${p}`);
            } else {
              setEditPath(null);
            }
            setFilePreviewPath(p);
            setBrowser(null);
          }}
        />
      )}
      {toolScreen && (
        <SshScreen
          conn={conn}
          readOnly={readOnly}
          initialTab={toolScreen}
          onConnect={async (kind, id, name) => {
            const pending = splitTool;
            if (pending) {
              const info = paneById.get(pending.pane);
              if (!info) throw new Error("o terminal de origem não está mais aberto");
              const pane = await splitAround(
                {
                  start: () => conn.spawnTool({ kind, id, window_id: info.window_id }),
                  getLayout,
                  commit,
                  untilListed,
                },
                info,
                pending.zone,
                name,
              );
              const at = getLayout() ? L.findPane(getLayout()!, pane) : null;
              if (at) focusPane(at.tabId, pane);
              setSplitTool(null);
              return;
            }
            const ev = await conn.spawnTool({ kind, id });
            setPendingSpawn({ pane: ev.pane_id, name, at: Date.now() }); // mesma aba nova do "Novo terminal"
          }}
          onClose={() => {
            setSplitTool(null);
            setToolScreen(null);
          }}
        />
      )}
      {killTarget !== null && (
        <KillDialog
          conn={conn}
          pane={killTarget.pane}
          info={paneById.get(killTarget.pane)}
          agent={snap.agents[killTarget.pane]}
          mode={killTarget.mode}
          onKilled={killTarget.mode === "matar" ? () => matarDone(killTarget.pane) : undefined}
          onRestart={killTarget.mode === "reiniciar" ? (end) => restartTerminal(killTarget.pane, end) : undefined}
          onClose={() => setKillTarget(null)}
        />
      )}
      {newTab && layout && (
        <NewTerminalDialog
          conn={conn}
          shells={snap.shells}
          focused={focusedPane !== null ? paneById.get(focusedPane) : undefined}
          readOnly={readOnly}
          onEmptyTab={() => commit(L.addTab(layout, ""))}
          onStartPage={() => setStartOpen(true)}
          onHome={openHome}
          onCreated={(pane, name, opts) =>
            setPendingSpawn({
              pane,
              name,
              at: Date.now(),
              detach: opts?.detach,
              agentCmd: opts?.agentCmd,
            })
          }
          onOpenTools={(kind) => {
            setNewTab(false);
            setSplitTool(null);
            setToolScreen(kind);
          }}
          onOpenGitTasks={gitTasksOn ? () => setGitTasksOpen(true) : undefined}
          onClose={() => setNewTab(false)}
        />
      )}
      {gitTasksOpen && (
        <GitTasksDialog
          conn={conn}
          onClose={() => setGitTasksOpen(false)}
          onCreated={(pane, name) => setPendingSpawn({ pane, name, at: Date.now() })}
          onGoToPane={(pane) => {
            setGitTasksOpen(false);
            goPane(pane);
          }}
          onShip={(id) => setShipTarget({ id })}
          onOpenSettings={() => {
            setGitTasksOpen(false);
            openSettings("retomar");
          }}
          onMessage={setNotice}
        />
      )}
      {shipTarget && <GitShipDialog conn={conn} target={shipTarget} onClose={() => setShipTarget(null)} onMessage={setNotice} />}
      {taskManager && (
        <TaskManager
          conn={conn}
          onClose={() => setTaskManager(false)}
          onGoToPane={(id) => {
            setTaskManager(false);
            goPane(id);
          }}
          onIdle={
            isRemote()
              ? undefined
              : () => {
                  setTaskManager(false);
                  setIdleOpen(true);
                }
          }
        />
      )}
      {toolsMenu && (
        <ToolsMenu
          x={toolsMenu.x}
          y={toolsMenu.y}
          conn={conn}
          onLimit={() => setLimitOpen(true)}
          onBridge={() => setBridgeMsgs(true)}
          onGroups={!readOnly && !isRemote() ? () => setGroupsOpen(true) : undefined}
          onSearchSessions={!isRemote() ? () => setSessSearchOpen(true) : undefined}
          onRouterStats={
            !readOnly && !isRemote()
              ? () => {
                  openRouterStats();
                }
              : undefined
          }
          onClose={(byKey) => {
            toolsClosedAt.current = byKey ? 0 : Date.now();
            setToolsMenu(null);
            if (byKey) toolsButton.current?.focus();
          }}
        />
      )}
      {routerStats && !readOnly && !isRemote() && (
        <ToolBoundary name="Estatísticas do Router" onClose={() => setRouterStats(false)}>
          <RouterStatsDialog
            conn={conn}
            onMessage={setNotice}
            onOpenModels={() => {
              setRouterStats(false);
              chooseCstTab("modelos");
              openSettings("claude-studio");
            }}
            onClose={() => setRouterStats(false)}
          />
        </ToolBoundary>
      )}
      {bridgeMsgs && !readOnly && !isRemote() && <PonteMensagens conn={conn} onClose={() => setBridgeMsgs(false)} />}
      {limitOpen && !readOnly && !isRemote() && (
        <LimitStoppedDialog
          conn={conn}
          labelOf={(pane) => {
            const info = paneById.get(pane);
            return storedName(pane) || (info ? paneLabel(info) : "");
          }}
          onClose={() => setLimitOpen(false)}
        />
      )}
      {groupsOpen && !readOnly && !isRemote() && (
        <ToolBoundary name="Grupos de agentes" onClose={() => setGroupsOpen(false)}>
          <AgentGroups
            conn={conn}
            initialMap={typeof groupsOpen === "string" ? groupsOpen : undefined}
            hasChat={(pane) => !!chatSt.panes[String(pane)]}
            onGoToPane={(pane, view) => {
              setGroupsOpen(false);
              // a visão vale só para este terminal (o mesmo caminho do "Só terminal | Chat | Os dois")
              if (view && chatSt.panes[String(pane)] && effectiveMode(chatSt, pane) !== view) setChatMode(pane, view);
              goPane(pane);
            }}
            onKill={(pane) => setKillTarget({ pane, mode: "encerrar" })}
            onOpened={(pane, name) => setPendingSpawn({ pane, name, at: Date.now(), quiet: true })}
            onClose={() => setGroupsOpen(false)}
          />
        </ToolBoundary>
      )}
      {sessSearchOpen && !isRemote() && (
        <ToolBoundary name="Buscar nas sessões" onClose={() => setSessSearchOpen(false)}>
          <SessionSearch
            conn={conn}
            labelOf={(pane) => {
              const info = paneById.get(pane);
              return storedName(pane) || (info ? paneLabel(info) : "");
            }}
            onGoToPane={goPane}
            onClose={() => setSessSearchOpen(false)}
          />
        </ToolBoundary>
      )}
      {idleOpen && (
        <IdleTerminals
          conn={conn}
          labelOf={(pane) => {
            const info = paneById.get(pane);
            return storedName(pane) || (info ? paneLabel(info) : "");
          }}
          onClosed={matarDone}
          onGoToPane={(id) => {
            setIdleOpen(false);
            goPane(id);
          }}
          onClose={() => setIdleOpen(false)}
        />
      )}
      {general && (
        <SettingsDialog
          conn={conn}
          catalog={catalog}
          settings={snap.settings}
          panes={snap.panes}
          defaultThemeId={defaultThemeId}
          onPreviewUI={setUIPreview}
          onClose={() => {
            setUIPreview(null);
            setGeneral(false);
          }}
          onMessage={setNotice}
          notify={notifyPrefs}
          onNotify={setNotifyPrefs}
          sidebar={sidebarPrefs}
          saveSidebar={saveSidebar}
          onDetach={canDetachSettings ? openSettingsWindow : undefined}
          initialSection={generalSection}
          openedAt={generalAt}
          onIdle={
            isRemote()
              ? undefined
              : () => {
                  setGeneral(false);
                  setIdleOpen(true);
                }
          }
          onPausa={() => {
            setGeneral(false);
            setPausaOpen(true);
          }}
        />
      )}
      {!isRemote() && <ListenDock conn={conn} panes={snap.panes} label={paneName} onOpenVoice={() => openSettings("ouvir")} />}
      {!isRemote() && <RemoteConnectedBadge conn={conn} onOpen={() => openSettings("celular")} />}
      {pausaOpen && !isRemote() && (
        <PausaDialog
          conn={conn}
          panes={() =>
            pausaPanes(
              snap.panes ?? [],
              (pane) => !!snap.agents[pane],
              (pane) => paneTools[pane] ?? conn.lastScreenText(pane),
              (p) => (p.agent_name ? `${paneLabel(p)} · ${p.agent_name}` : paneLabel(p)),
            )
          }
          onClose={() => setPausaOpen(false)}
        />
      )}
      {notice && (
        <div className="pointer-events-none fixed bottom-4 left-1/2 z-[60] -translate-x-1/2 rounded bg-bg-card px-3 py-1.5 text-text-1 shadow-lg ring-1 ring-border">
          {notice}
        </div>
      )}
      {termGrid && layout && act && (
        <TerminalGrid
          conn={conn}
          panes={snap.panes ?? []}
          layout={layout}
          kindOrder={sidebarPrefs.kind_order}
          stageHidden={stageHidden}
          onClose={() => setTermGrid(false)}
          onMap={
            readOnly || isRemote()
              ? undefined
              : (id) => {
                  setTermGrid(false);
                  setGroupsOpen(id);
                }
          }
          onLimit={
            readOnly || isRemote()
              ? undefined
              : () => {
                  setTermGrid(false);
                  setLimitOpen(true);
                }
          }
          onOpen={(c) => {
            setTermGrid(false);
            if (c.state === "gone") {
              if (c.tabId) commit(L.setActive(layout, c.tabId));
              return;
            }
            act.open(c.pane);
            setFlash((f) => ({ pane: c.pane, n: (f?.n ?? 0) + 1 }));
          }}
          onOpenBeside={(c) => {
            setTermGrid(false);
            act.openBeside(c.pane);
            setFlash((f) => ({ pane: c.pane, n: (f?.n ?? 0) + 1 }));
          }}
        />
      )}
      {palette && resultActions && (
        <SearchPalette s={searchState} panes={snap.panes ?? []} where={where} actions={resultActions} onClose={() => setPalette(false)} />
      )}
      {splitMenu && !readOnly && (
        <SplitShellMenu
          pane={paneById.get(splitMenu.pane)}
          x={splitMenu.x}
          y={splitMenu.y}
          zone={splitMenu.zone}
          shells={snap.shells}
          requestShells={requestShells}
          onPick={(zone, id, label) => newSplit(splitMenu.pane, zone, id, label)}
          onOpenTool={(zone, kind) => {
            setSplitTool({ pane: splitMenu.pane, zone });
            setToolScreen(kind);
            setSplitMenu(null);
          }}
          onClose={() => setSplitMenu(null)}
        />
      )}
      {menu && layout && menuActions && (
        <PaneMenu
          pane={menu.pane}
          x={menu.x}
          y={menu.y}
          layout={layout}
          panes={snap.panes ?? []}
          actions={menuActions}
          onClose={() => setMenu(null)}
          initialView={menu.view}
          tabTitle={tabTitleOf}
        />
      )}
    </div>
  );
}

/** Lugar do terminal que o Beth Studio esta' criando ("abrindo…"). */
function OpeningLeaf({ title }: { title?: string }) {
  return (
    <section className="flex min-w-0 flex-1 flex-col items-center justify-center gap-2 overflow-hidden rounded-md border border-dashed border-border-strong bg-bg-panel text-text-2">
      <Loader2 size={20} className="animate-spin text-accent-text" />
      <div className="text-[13px]">Abrindo {title || "terminal"}…</div>
    </section>
  );
}

function Banner({ tone, children, onClose }: { tone: "err" | "warn"; children: ReactNode; onClose?: () => void }) {
  return (
    <div
      className={cn(
        "flex shrink-0 items-center gap-2 border-b px-3 py-1.5 text-[12px]",
        false && "mt-7",
        tone === "err" ? "border-status-err/30 bg-status-err/10 text-status-err" : "border-status-warn/30 bg-status-warn/10 text-status-warn",
      )}
      onMouseDown={(e) => {
        if (!isMacTitlebar() || e.button !== 0) return;
        if ((e.target as Element).closest("button")) return;
        dragMacWindow();
      }}
    >
      <AlertTriangle size={14} className="shrink-0" />
      <div className="flex-1">{children}</div>
      {onClose && (
        <button className="rounded p-0.5 hover:bg-white/10" onClick={onClose} title="Fechar aviso">
          <X size={14} />
        </button>
      )}
    </div>
  );
}

/** Ponto de 8 px com o estado da conexao (substitui a barra do topo). */
function ConnLed({ socket, status, readOnly, onClick }: { socket: string; status: StatusEvent | null; readOnly: boolean; onClick: () => void }) {
  const up = socket === "open" && status?.state === "up";
  const busy = socket === "connecting" || (socket === "open" && (!status || status.state === "starting"));
  const tip = up
    ? "Conectado ao Beth Studio — clique para atualizar a lista"
    : busy
      ? "Conectando ao Beth Studio…"
      : `${socket !== "open" ? "Sem conexão com o bethstudio-web" : status?.message || "Beth Studio indisponível"} — clique para reconectar`;
  return (
    <button
      className="fixed right-3 top-3 z-40 flex h-6 w-6 items-center justify-center rounded-full hover:bg-bg-hover"
      title={tip + (readOnly ? " · somente leitura" : "")}
      onClick={onClick}
    >
      <span className={`h-2 w-2 rounded-full ${up ? "bg-status-ok" : busy ? "animate-pulse bg-status-busy" : "bg-status-err"}`} />
      {readOnly && <Lock size={12} className="text-status-warn" />}
    </button>
  );
}
