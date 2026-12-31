import { useEffect, useState, type CSSProperties, type ReactNode } from "react";
import { ChevronLeft, LayoutGrid, List, LogOut, MoreVertical, Plus, RefreshCw, Search, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { AgentState } from "@/lib/agents";
import type { PaneInfo } from "@/lib/types";
import { shortCwd } from "@/lib/panes";
import { orderPhonePanes } from "@/lib/phoneScreen";
import { Mark } from "./Mark";
import { logout } from "./session";
import { ThemePicker } from "./theme";
import { setAlertPref, useAlertPref } from "./alertPref";
import { PaneGrid } from "./PaneGrid";
import { LaunchScreen } from "./LaunchScreen";
import { AgentChip } from "./AgentChip";
import { NativeMenuItems, PanelMenuItem, QueueBadge, queueLabel, useNativeMenu } from "./nativeMenu";
import { byRecent, filterPanes, kindChips, kindText, KIND_LABELS, waitedFor, type KindFilter, type Recent } from "./text";

// Busca e filtro sobrevivem a abrir um terminal e voltar.
let keptQuery = "";
let keptKind: KindFilter = "all";

const VIEW_KEY = "bethphone.view";
type View = "list" | "grid";
function loadView(): View {
  try {
    return localStorage.getItem(VIEW_KEY) === "grid" ? "grid" : "list";
  } catch {
    return "list";
  }
}

// Tamanho do texto da lista, em % do tamanho normal; salvo no celular.
const SCALE_KEY = "bethphone.listScale";
const SCALE_MIN = 80;
const SCALE_MAX = 160;
const SCALE_STEP = 10;
function loadScale(): number {
  try {
    const v = Number(localStorage.getItem(SCALE_KEY));
    if (Number.isFinite(v) && v >= SCALE_MIN && v <= SCALE_MAX) return v;
  } catch {
    /* sem storage */
  }
  return 100;
}

interface Props {
  conn: Connection;
  panes: PaneInfo[] | null;
  agents: AgentState;
  /** quando cada terminal foi aberto neste celular */
  recent: Recent;
  /** nome da aba dado no Studio, ou o título do terminal */
  nameOf: (p: PaneInfo) => string;
  online: boolean;
  gone: boolean;
  banner: ReactNode;
  canLogout: boolean;
  /** ordem dos tipos escolhida em Configurações no Studio */
  kindOrder?: string[] | null;
  onOpen: (id: number) => void;
  onLogout: () => void;
  /** aberta pelo app com a lista nativa: começa em "Abrir agente" ou na grade */
  startLaunch?: boolean;
  startGrid?: boolean;
  /** volta para a lista nativa do app (só dentro do app; false = app sem lista nativa) */
  onAppBack?: () => boolean;
}

export function AgentList({ conn, panes, agents, recent, nameOf, online, gone, banner, canLogout, kindOrder, onOpen, onLogout, startLaunch, startGrid, onAppBack }: Props) {
  const alertPref = useAlertPref();
  const [menu, setMenu] = useState(false);
  // dentro do app novo, o menu do app vem para cá (uma tarja só)
  const app = useNativeMenu();
  // "Abrir agente" (LaunchScreen) e o terminal novo que espera aparecer na lista
  const [launching, setLaunching] = useState(!!startLaunch);
  const [waitPane, setWaitPane] = useState<number | null>(null);
  useEffect(() => {
    if (waitPane == null) return;
    if (panes?.some((p) => p.pane_id === waitPane)) {
      setWaitPane(null);
      setLaunching(false);
      onOpen(waitPane);
      return;
    }
    conn.refreshList();
    const t = window.setTimeout(() => conn.refreshList(), 1500);
    return () => window.clearTimeout(t);
  }, [waitPane, panes, conn, onOpen]);
  // não fica preso em "Abrindo…" se o terminal não aparecer
  useEffect(() => {
    if (waitPane == null) return;
    const t = window.setTimeout(() => {
      setWaitPane(null);
      setLaunching(false);
    }, 20000);
    return () => window.clearTimeout(t);
  }, [waitPane]);
  const [view, setViewState] = useState<View>(() => (startGrid ? "grid" : loadView()));
  const setView = (v: View) => {
    setViewState(v);
    try {
      localStorage.setItem(VIEW_KEY, v);
    } catch {
      /* sem storage */
    }
  };
  const [scale, setScaleState] = useState(loadScale);
  const setScale = (v: number) => {
    const n = Math.min(SCALE_MAX, Math.max(SCALE_MIN, v));
    setScaleState(n);
    try {
      localStorage.setItem(SCALE_KEY, String(n));
    } catch {
      /* sem storage */
    }
  };
  const [now, setNow] = useState(() => Date.now());
  const [query, setQueryState] = useState(keptQuery);
  const [kind, setKindState] = useState<KindFilter>(keptKind);
  const setQuery = (q: string) => {
    keptQuery = q;
    setQueryState(q);
  };
  const setKind = (k: KindFilter) => {
    keptKind = k;
    setKindState(k);
  };

  useEffect(() => {
    const t = window.setInterval(() => setNow(Date.now()), 30_000);
    return () => window.clearInterval(t);
  }, []);

  const label = nameOf;
  const all = panes ? orderPhonePanes(panes, agents, label) : null;
  const chips = all ? kindChips(all) : [];
  const activeKind = chips.includes(kind) ? kind : "all";
  const list = all ? filterPanes(all, query, activeKind, label) : null;
  const filtering = query.trim() !== "" || activeKind !== "all";
  const waiting = list?.filter((p) => agents[p.pane_id]) ?? [];
  const rest = byRecent(list?.filter((p) => !agents[p.pane_id]) ?? [], recent);

  const row = (p: PaneInfo) => {
    const a = agents[p.pane_id];
    const cwd = shortCwd(p.cwd, 4);
    const kind = kindText(p.kind_label, p.agent);
    return (
      <button key={p.pane_id} type="button" className={a ? "p-item p-item--wait" : "p-item"} onClick={() => onOpen(p.pane_id)}>
        <span className="p-item__body">
          <span className="p-item__name" style={{ display: "block" }}>
            <AgentChip name={p.agent_name} />
            {label(p)}
          </span>
          <span className="p-item__meta" style={{ display: "block" }}>
            {cwd ? `${kind} · ${cwd}` : kind}
          </span>
        </span>
        {a && <span className="p-item__when">{waitedFor(a.since, now)}</span>}
      </button>
    );
  };

  if (launching) {
    return waitPane != null ? (
      <div className="p-scroll">
        <div className="p-empty">
          <strong>Abrindo o terminal no PC…</strong>
          O agente começa em instantes.
        </div>
      </div>
    ) : (
      <LaunchScreen conn={conn} onBack={() => (startLaunch && onAppBack?.()) || setLaunching(false)} onLaunched={setWaitPane} />
    );
  }

  return (
    <>
      <header className={onAppBack ? "p-top p-top--chat" : "p-top"}>
        {onAppBack ? (
          <button type="button" className="p-icon-btn" aria-label="Voltar para a lista" onClick={() => onAppBack()}>
            <ChevronLeft size={26} />
          </button>
        ) : (
          <Mark className="p-mark" />
        )}
        <div className="p-top__main">
          <div className="p-title">Beth Studio</div>
          <div className="p-sub">
            <span className={online ? "p-dot p-dot--ok" : "p-dot"} />
            {online ? "Conectado ao PC" : "Sem conexão com o PC"}
          </div>
        </div>
        <button
          type="button"
          className="p-icon-btn"
          aria-label={view === "grid" ? "Ver como lista" : "Ver todos os terminais em grade"}
          aria-pressed={view === "grid"}
          onClick={() => setView(view === "grid" ? "list" : "grid")}
        >
          {view === "grid" ? <List size={20} /> : <LayoutGrid size={20} />}
        </button>
        <button type="button" className="p-icon-btn" aria-label="Abrir agente" disabled={!online} onClick={() => setLaunching(true)}>
          <Plus size={22} />
        </button>
        <button type="button" className="p-icon-btn" aria-label={queueLabel("Mais opções", app.queue)} aria-expanded={menu} onClick={() => setMenu((m) => !m)}>
          <MoreVertical size={20} />
          <QueueBadge queue={app.queue} />
        </button>
      </header>
      {menu && (
        <>
          <div className="p-scrim" onClick={() => setMenu(false)} />
          <div className="p-menu" role="dialog" aria-label="Opções">
            <PanelMenuItem onDone={() => setMenu(false)} />
            {app.on && <NativeMenuItems queue={app.queue} panel={false} onDone={() => setMenu(false)} />}
            {/* a lista se atualiza sozinha pelo PC; o botão fica aqui para quando a pessoa quiser */}
            <button
              type="button"
              onClick={() => {
                setMenu(false);
                conn.refreshList();
              }}
            >
              Atualizar a lista
              <RefreshCw size={18} />
            </button>
            <label>
              Tamanho do texto
              <span className="p-stepper">
                <button type="button" aria-label="Diminuir" disabled={scale <= SCALE_MIN} onClick={() => setScale(scale - SCALE_STEP)}>
                  A−
                </button>
                <button type="button" aria-label="Aumentar" disabled={scale >= SCALE_MAX} onClick={() => setScale(scale + SCALE_STEP)}>
                  A+
                </button>
              </span>
            </label>
            {scale !== 100 && (
              <button type="button" onClick={() => setScale(100)}>
                Voltar ao tamanho normal ({scale}%)
              </button>
            )}
            <label>
              Avisos de processos do PC
              <input type="checkbox" checked={!alertPref.off} onChange={(e) => setAlertPref({ off: !e.target.checked, until: {} })} />
            </label>
            {!alertPref.off && Object.values(alertPref.until).some((t) => t > Date.now()) && (
              <button type="button" onClick={() => setAlertPref({ off: false, until: {} })}>
                Voltar a mostrar os escondidos
              </button>
            )}
            <ThemePicker />
            {canLogout && (
              <button
                type="button"
                onClick={() => {
                  setMenu(false);
                  void logout().then(onLogout);
                }}
              >
                Sair deste celular
                <LogOut size={18} />
              </button>
            )}
          </div>
        </>
      )}
      {banner}
      {all && all.length > 0 && view === "list" && (
        <div className="p-find">
          <label className="p-search">
            <Search size={18} aria-hidden="true" />
            <input
              type="search"
              value={query}
              placeholder="Procurar terminal"
              aria-label="Procurar terminal"
              enterKeyHint="search"
              autoComplete="off"
              autoCorrect="off"
              spellCheck={false}
              onChange={(e) => setQuery(e.target.value)}
            />
            {query && (
              <button type="button" aria-label="Limpar a busca" onClick={() => setQuery("")}>
                <X size={18} />
              </button>
            )}
          </label>
          {chips.length > 2 && (
            <div className="p-chips" role="group" aria-label="Tipo de terminal">
              {chips.map((k) => (
                <button key={k} type="button" className="p-chip" aria-pressed={activeKind === k} onClick={() => setKind(k)}>
                  {k === "all" ? "Todos" : KIND_LABELS[k]}
                </button>
              ))}
            </div>
          )}
        </div>
      )}
      <div className="p-scroll" style={{ "--list-scale": scale / 100 } as CSSProperties}>
        {gone && <p className="p-note">Esse terminal foi encerrado no PC.</p>}
        {!list && (
          <div className="p-empty">
            <strong>Buscando os terminais</strong>
            Se demorar, o Beth Studio no PC pode estar fechado.
          </div>
        )}
        {view === "list" && list && list.length === 0 && filtering && (
          <div className="p-empty">
            <strong>Nenhum terminal com esse filtro</strong>
            <button type="button" className="p-link" onClick={() => { setQuery(""); setKind("all"); }}>
              Mostrar todos
            </button>
          </div>
        )}
        {view === "list" && list && list.length === 0 && !filtering && (
          <div className="p-empty">
            <strong>Nenhum terminal aberto</strong>
            Abra um terminal no Beth Studio do PC e ele aparece aqui.
          </div>
        )}
        {view === "grid" && all && <PaneGrid conn={conn} panes={all} kindOrder={kindOrder} agents={agents} nameOf={label} now={now} onOpen={onOpen} />}
        {view === "list" && waiting.length > 0 && (
          <>
            <div className="p-group p-group--wait">{waiting.length === 1 ? "Esperando você" : `${waiting.length} esperando você`}</div>
            {waiting.map(row)}
          </>
        )}
        {view === "list" && rest.length > 0 && (
          <>
            {waiting.length > 0 && <div className="p-group">Outros terminais</div>}
            {rest.map(row)}
          </>
        )}
      </div>
    </>
  );
}
