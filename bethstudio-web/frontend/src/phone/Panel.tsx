import { createContext, useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { AgentState } from "@/lib/agents";
import type { PaneInfo } from "@/lib/types";
import { groupCounts, stateText, stateTone } from "@/lib/agentGroups";
import { AI_TOOL_NAME, windowPct, windowRenew } from "@/lib/aiAccounts";
import { limitLevel } from "@/lib/usageLimits";
import {
  agentRows,
  agentSections,
  balanceText,
  PANEL_TABS,
  panelError,
  panelEvery,
  readText,
  sharePct,
  topProcsText,
  sizeText,
  type PanelAccount,
  type PanelAccountsView,
  type PanelAgentsView,
  type PanelGroupsView,
  type PanelPCView,
  type PanelTab,
  type PanelViews,
} from "@/lib/phonePanel";
import { shortCwd } from "@/lib/panes";
import { AgentChip } from "./AgentChip";
import { waitedFor } from "./text";

// Painel: agentes, grupos, contas e PC, só consulta (phone_panel.go). Só a aba aberta pergunta ao
// PC, e só com a página na tela.

/** Abre o Painel de qualquer menu da página (Studio.tsx). */
export const PanelContext = createContext<(() => void) | null>(null);

interface Kept<T> {
  data: T;
  /** quando chegou, no relógio deste celular (ms) */
  got: number;
}

// A aba e a última resposta sobrevivem a abrir um terminal e voltar.
let keptTab: PanelTab = "agentes";
const kept: { [K in PanelTab]?: Kept<PanelViews[K]> } = {};

function usePanel<K extends PanelTab>(conn: Connection, tab: K) {
  const [res, setRes] = useState(() => kept[tab] as Kept<PanelViews[K]> | undefined);
  const [error, setError] = useState("");
  const again = useRef<() => void>(() => undefined);
  useEffect(() => {
    let off = false;
    let busy = false;
    let timer = 0;
    const abort = new AbortController();
    const load = () => {
      window.clearTimeout(timer);
      if (off || busy || document.visibilityState !== "visible") return;
      busy = true;
      void conn
        .api<PanelViews[K]>(`/api/phone/painel/${tab}`, undefined, abort.signal)
        .then((data) => {
          if (typeof data?.now !== "number") throw new Error("resposta desconhecida");
          const next = { data, got: Date.now() };
          (kept as Record<string, unknown>)[tab] = next;
          if (off) return;
          setRes(next);
          setError("");
        })
        .catch((e: unknown) => !off && setError(panelError(e)))
        .finally(() => {
          busy = false;
          if (!off) timer = window.setTimeout(load, panelEvery(tab, kept[tab]?.data));
        });
    };
    again.current = load;
    load();
    document.addEventListener("visibilitychange", load);
    return () => {
      off = true;
      abort.abort();
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", load);
    };
  }, [conn, tab]);
  return { data: res?.data, now: res ? res.data.now + (Date.now() - res.got) / 1000 : 0, error, retry: useCallback(() => again.current(), []) };
}

/** Carregando, erro sem nada para mostrar, ou o conteúdo (com o erro da última tentativa em cima). */
function Load<K extends PanelTab>({ conn, tab, children }: { conn: Connection; tab: K; children: (data: PanelViews[K], now: number) => ReactNode }) {
  const { data, now, error, retry } = usePanel(conn, tab);
  if (!data && error)
    return (
      <div className="p-empty" role="alert">
        <strong>Não deu para mostrar</strong>
        {error}
        <div>
          <button type="button" className="p-link p-link--touch" onClick={retry}>
            Tentar de novo
          </button>
        </div>
      </div>
    );
  if (!data)
    return (
      <div className="p-empty" aria-busy="true">
        <strong>Carregando…</strong>
      </div>
    );
  return (
    <>
      {error && (
        <p className="p-note p-note--err" role="alert">
          {error} O que está abaixo é da última resposta.
        </p>
      )}
      {children(data, now)}
    </>
  );
}

interface Props {
  conn: Connection;
  panes: PaneInfo[] | null;
  agents: AgentState;
  nameOf: (p: PaneInfo) => string;
  banner: ReactNode;
  onOpen: (id: number) => void;
  onBack: () => void;
}

export function Panel({ conn, panes, agents, nameOf, banner, onOpen, onBack }: Props) {
  const [tab, setTabState] = useState(keptTab);
  const setTab = (t: PanelTab) => {
    keptTab = t;
    setTabState(t);
  };
  const live = new Set(panes?.map((p) => p.pane_id));
  return (
    <>
      <header className="p-top p-top--chat">
        <button type="button" className="p-icon-btn" aria-label="Voltar" onClick={onBack}>
          <ChevronLeft size={26} />
        </button>
        <div className="p-top__main">
          <div className="p-title">Painel</div>
        </div>
      </header>
      {banner}
      <div className="p-tabs" role="tablist" aria-label="Painel">
        {PANEL_TABS.map((t) => (
          <button key={t.id} type="button" role="tab" id={`p-tab-${t.id}`} aria-selected={tab === t.id} aria-controls="p-panel" onClick={() => setTab(t.id)}>
            {t.label}
          </button>
        ))}
      </div>
      <div className="p-scroll" role="tabpanel" id="p-panel" aria-labelledby={`p-tab-${tab}`} key={tab}>
        {tab === "agentes" && (
          <Load conn={conn} tab="agentes">
            {(v) => <Agents view={v} panes={panes} agents={agents} nameOf={nameOf} onOpen={onOpen} />}
          </Load>
        )}
        {tab === "grupos" && (
          <Load conn={conn} tab="grupos">
            {(v) => <Groups view={v} live={live} onOpen={onOpen} />}
          </Load>
        )}
        {tab === "contas" && (
          <Load conn={conn} tab="contas">
            {(v, now) => <Accounts view={v} now={now} />}
          </Load>
        )}
        {tab === "pc" && (
          <Load conn={conn} tab="pc">
            {(v, now) => <PC view={v} now={now} />}
          </Load>
        )}
      </div>
    </>
  );
}

function Agents({ view, panes, agents, nameOf, onOpen }: { view: PanelAgentsView; panes: PaneInfo[] | null } & Pick<Props, "agents" | "nameOf" | "onOpen">) {
  if (!panes)
    return (
      <div className="p-empty" aria-busy="true">
        <strong>Buscando os terminais…</strong>
      </div>
    );
  const sections = agentSections(agentRows(panes, agents, view));
  if (!sections.length)
    return (
      <div className="p-empty">
        <strong>Nenhum agente aberto</strong>
        Abra um agente no PC ou pelo botão + da lista e ele aparece aqui.
      </div>
    );
  return (
    <>
      {sections.map((s) => (
        <section key={s.state}>
          <h2 className={s.state === "esperando" ? "p-group p-group--wait" : "p-group"}>
            {s.title} ({s.rows.length})
          </h2>
          {s.rows.map(({ pane, since }) => (
            <button key={pane.pane_id} type="button" className={s.state === "esperando" ? "p-item p-item--wait" : "p-item"} onClick={() => onOpen(pane.pane_id)}>
              <span className={`p-state p-state--${stateTone(s.state)}`} aria-hidden="true" />
              <span className="p-item__body">
                <span className="p-item__name p-block">
                  <AgentChip name={pane.agent_name} />
                  {nameOf(pane)}
                </span>
                <span className="p-item__meta p-block">{[pane.kind_label, shortCwd(pane.cwd, 4)].filter(Boolean).join(" · ")}</span>
              </span>
              {since > 0 && <span className={s.state === "esperando" ? "p-item__when" : "p-item__when p-item__when--quiet"}>{waitedFor(since, Date.now())}</span>}
            </button>
          ))}
        </section>
      ))}
    </>
  );
}

function Groups({ view, live, onOpen }: { view: PanelGroupsView; live: Set<number>; onOpen: (id: number) => void }) {
  if (!view.groups.length)
    return (
      <div className="p-empty">
        <strong>Nenhum grupo de agentes</strong>
        Crie os grupos no Beth Studio do PC, em Grupos de agentes.
      </div>
    );
  return (
    <>
      {view.groups.map((g) => (
        <section key={g.id} className="p-box">
          <h2 className="p-box__title">{g.name}</h2>
          <p className="p-box__sub">{groupCounts(g).map((c) => c.text).join(" · ") || "Nenhum agente neste grupo"}</p>
          {g.members.map((m) => {
            const body = (
              <>
                <span className={`p-state p-state--${stateTone(m.state)}`} aria-hidden="true" />
                <span className="p-item__body">
                  <span className="p-item__name p-block">{m.name}</span>
                  <span className="p-item__meta p-block p-wrap">
                    {[stateText(m.state), m.where, m.lead && `coordenado por ${m.lead}`].filter(Boolean).join(" · ")}
                  </span>
                  {m.note && <span className="p-item__meta p-block p-wrap">{m.note}</span>}
                </span>
              </>
            );
            return m.pane >= 0 && live.has(m.pane) ? (
              <button key={m.id} type="button" className="p-item" onClick={() => onOpen(m.pane)}>
                {body}
                <ChevronRight size={18} className="p-go" aria-hidden="true" />
              </button>
            ) : (
              <div key={m.id} className="p-item p-item--still">
                {body}
              </div>
            );
          })}
        </section>
      ))}
    </>
  );
}

/** Uma medida: nome, valor e barra. pct null = sem leitura, sem barra. */
function Meter({ name, pct, value, detail }: { name: string; pct: number | null; value?: string; detail?: string }) {
  return (
    <div className="p-meter">
      <div className="p-meter__row">
        <span>{name}</span>
        <strong>{value ?? (pct === null ? "—" : `${pct}%`)}</strong>
      </div>
      {pct !== null && (
        <div className="p-meter__bar" role="meter" aria-label={name} aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
          <span className={`p-meter__fill p-meter__fill--${limitLevel(pct)}`} style={{ width: `${pct}%` }} />
        </div>
      )}
      {detail && <div className="p-meter__detail">{detail}</div>}
    </div>
  );
}

const toolName = (tool: string) => (AI_TOOL_NAME as Record<string, string>)[tool] ?? tool;

function Account({ a, now }: { a: PanelAccount; now: number }) {
  const has = !!a.windows?.length;
  return (
    <section className="p-box p-box--pad">
      <h3 className="p-box__title p-box__title--long">{a.label}</h3>
      <p className="p-box__sub">{[toolName(a.tool), a.plan, a.profile && `perfil ${a.profile}`, a.where, a.active && "em uso"].filter(Boolean).join(" · ")}</p>
      {a.status === "exhausted" && <p className="p-box__alert">Cota esgotada</p>}
      {a.windows?.map((w, i) => {
        const pct = windowPct(w);
        return <Meter key={`${w.key}-${i}`} name={w.label} pct={pct} value={pct === null ? undefined : `${pct}% usado`} detail={windowRenew(w, now)} />;
      })}
      {!has && <p className="p-box__sub">{a.pending ? "Lendo a cota…" : `Cota sem dados${a.error ? `: ${a.error}` : ""}`}</p>}
      {has && a.error && <p className="p-box__alert">Última tentativa: {a.error}</p>}
      {has && a.at && <p className="p-box__foot">{readText(a.at, now)}</p>}
    </section>
  );
}

function Accounts({ view, now }: { view: PanelAccountsView; now: number }) {
  const shown = view.accounts.filter((a) => !a.no_login);
  const noLogin = view.accounts.filter((a) => a.no_login);
  return (
    <>
      {view.reading && (
        <p className="p-note" role="status">
          O PC está lendo as contas…
        </p>
      )}
      <h2 className="p-group">Cotas das contas</h2>
      {shown.map((a, i) => (
        <Account key={i} a={a} now={now} />
      ))}
      {!shown.length && !view.reading && <p className="p-note">Nenhuma conta de IA encontrada neste PC.</p>}
      {noLogin.length > 0 && (
        <details className="p-more">
          <summary>{noLogin.length === 1 ? "1 perfil sem login" : `${noLogin.length} perfis sem login`}</summary>
          {noLogin.map((a, i) => (
            <p key={i}>{[toolName(a.tool), a.label, a.where].filter(Boolean).join(" · ")}</p>
          ))}
        </details>
      )}
      <h2 className="p-group">Saldo dos provedores por API</h2>
      {view.balances_error && <p className="p-note p-note--err">{view.balances_error}</p>}
      {!view.balances.length && !view.balances_error && <p className="p-note">Nenhum provedor cadastrado no Claude Studio.</p>}
      {view.balances.length > 0 && (
        <section className="p-box p-box--pad">
          {view.balances.map((b, i) => (
            <div key={i} className="p-balance">
              <div className="p-balance__name">{b.name}</div>
              <div className={b.text ? "p-balance__value" : "p-balance__value p-balance__value--none"}>{balanceText(b)}</div>
              {(b.note || b.at) && <div className="p-meter__detail">{[b.note && b.note[0].toUpperCase() + b.note.slice(1), readText(b.at, now)].filter(Boolean).join(". ")}</div>}
            </div>
          ))}
        </section>
      )}
    </>
  );
}

const OS_NAME: Record<string, string> = { windows: "Windows", darwin: "Mac", linux: "Linux" };

function PC({ view, now }: { view: PanelPCView; now: number }) {
  const { disk, wsl } = view;
  const cpu = view.cpu == null ? null : Math.round(view.cpu);
  const on = !!wsl?.running && wsl.measured && wsl.total > 0;
  return (
    <>
      <section className="p-box p-box--pad">
        <h2 className="p-box__title">{OS_NAME[view.os] ?? "Computador"}</h2>
        <Meter name="CPU" pct={cpu} detail={cpu === null ? "Ainda sem medida" : undefined} />
        <Meter
          name="Memória RAM"
          pct={sharePct(view.ram_used, view.ram_total)}
          detail={view.ram_total ? `${sizeText(view.ram_used ?? 0)} em uso de ${sizeText(view.ram_total)}` : "Não consegui medir"}
        />
        {disk && <Meter name={disk.name === "/" ? "Disco" : `Disco ${disk.name}`} pct={sharePct(disk.total - disk.free, disk.total)} detail={`${sizeText(disk.free)} livres de ${sizeText(disk.total)}`} />}
        <p className="p-box__foot">{readText(view.now, now)}</p>
      </section>
      {wsl && (
        <section className="p-box p-box--pad">
          <h2 className="p-box__title">WSL2</h2>
          {on ? (
            <>
              <p className="p-box__sub">{wsl.distros?.join(", ")}</p>
              <Meter name="Memória" pct={sharePct(wsl.used, wsl.total)} detail={`${sizeText(wsl.used)} em uso de ${sizeText(wsl.total)}`} />
              <Meter name="CPU" pct={wsl.cpu == null ? null : Math.round(wsl.cpu)} detail={wsl.cpu == null ? "Ainda sem medida" : "Do processador inteiro do PC"} />
              {!!wsl.top_cpu?.length && <p className="p-box__sub">Mais CPU agora: {topProcsText(wsl.top_cpu, "cpu")}</p>}
              {!!wsl.top_mem?.length && <p className="p-box__sub">Mais memória agora: {topProcsText(wsl.top_mem, "mem")}</p>}
              <p className="p-box__foot">{readText(wsl.at, now)}</p>
            </>
          ) : (
            <p className="p-box__sub">{wsl.running ? "Ligado, medindo a memória…" : wsl.measured ? "Parado" : "Ainda sem leitura"}</p>
          )}
        </section>
      )}
    </>
  );
}
