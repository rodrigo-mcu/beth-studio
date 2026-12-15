import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Activity, Bell, Bot, Cpu, History, Loader2, RefreshCw, Smartphone, Sparkles, TerminalSquare, X } from "lucide-react";
import type { Connection } from "@/lib/connection";
import type { PaneInfo } from "@/lib/types";
import type { AgentState } from "@/lib/agents";
import type { HibView } from "@/lib/hibernate";
import { actOnProc, memText, runningFor, type AgentProc } from "@/lib/agentProcs";
import { actOnHog, coresText, hogWhere, memLeakText, orphanText, stormText, type CpuHog } from "@/lib/cpuHogs";
import type { RestoreBannerInfo } from "@/lib/restoreBanner";
import { fmtUptime, fmtWhen, type StartView } from "@/lib/startPage";
import { STATE_LABEL, STATE_TONE, disksMissing, disksText, limiterText, memText as wslMemText, riskText, type WslPanelView } from "@/lib/wslPanel";
import type { WSLLite } from "@/lib/wslMeter";
import type { UsageSummary } from "@/lib/aiUsage";
import { limitLevel, providerName, resetText, type LimitsResp, type LimitWindow } from "@/lib/usageLimits";
import {
  agentRows,
  agoText,
  commitLevel,
  gb,
  pct,
  procLevel,
  statusCounts,
  terminalBreakdown,
  toolName,
  type AgentStatus,
  type HomeView,
  type Level,
} from "@/lib/home";
import { useLimitMeter } from "@/lib/usageLimitsPref";
import { ToolIcon } from "./ToolIcon";
import { PenguinIcon } from "./PenguinIcon";
import { cn } from "@/lib/utils";

const BTN = "shrink-0 rounded bg-bg-hover px-2 py-0.5 text-[12px] text-text-1 hover:bg-border disabled:opacity-50";
const BTN_KILL = "shrink-0 rounded bg-status-err/80 px-2 py-0.5 text-[12px] font-semibold text-white hover:bg-status-err disabled:opacity-50";
const LINK = "text-[12px] text-accent-text hover:underline";
const TONE: Record<Level, string> = { ok: "text-text-1", warn: "text-status-warn", err: "text-status-err" };
const FILL: Record<Level, string> = { ok: "bg-accent", warn: "bg-status-warn", err: "bg-status-err" };

type Lite = { ok: boolean; cpu: number; ram_used: number; ram_total: number; ram_load: number; wsl?: WSLLite };

interface Props {
  conn: Connection;
  panes: PaneInfo[] | null;
  agents: AgentState;
  hib: HibView;
  agentProcs: AgentProc[];
  cpuHogs: CpuHog[];
  restoreInfo: RestoreBannerInfo | null;
  restoreFinishedAt: number;
  /** a faixa da restauração foi fechada: o botão a mostra de novo */
  restoreHidden: boolean;
  onShowRestore: () => void;
  readOnly: boolean;
  onOpenPane: (pane: number) => void;
  /** "Restaurar abas e terminais…": a página de início de sempre */
  onOpenStart: () => void;
  onOpenSettings: (sec: "wsl" | "celular" | "uso" | "retomar") => void;
  onTaskManager: () => void;
  onClose: () => void;
}

/** Repete `fn` a cada `ms` enquanto a aba está aberta e a janela visível. */
function usePoll(fn: () => Promise<unknown>, ms: number) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    let stop = false;
    let t = 0;
    const tick = () => {
      if (stop) return;
      if (document.visibilityState === "hidden") {
        t = window.setTimeout(tick, ms);
        return;
      }
      void ref.current().finally(() => {
        if (!stop) t = window.setTimeout(tick, ms);
      });
    };
    tick();
    return () => {
      stop = true;
      window.clearTimeout(t);
    };
  }, [ms]);
}

/**
 * Aba Início: o PC, o WSL, os terminais e agentes, os processos pesados, os
 * avisos, a restauração, o uso de IA e o celular. Só lê o que o Studio já
 * coleta; a única consulta ao WSL (/api/wsl/panel, que roda wsl.exe) é feita ao
 * abrir a aba, quando o WSL liga ou desliga, e no botão de atualizar.
 */
export function HomeTab(p: Props) {
  const { conn } = p;
  const [lite, setLite] = useState<Lite | null>(null);
  const [home, setHome] = useState<HomeView | null>(null);
  const [wsl, setWsl] = useState<WslPanelView | null>(null);
  const [wslBusy, setWslBusy] = useState(false);
  const [start, setStart] = useState<StartView | null>(null);
  const [usage, setUsage] = useState<UsageSummary | null>(null);
  const [limits, setLimits] = useState<LimitsResp | null>(null);
  const [now, setNow] = useState(Date.now());
  // limites do Claude/Codex: só com o "Medidor de limites" ligado (opt-in, Configurações → Aparência)
  const limitsOn = useLimitMeter();
  const limitsOnRef = useRef(limitsOn);
  limitsOnRef.current = limitsOn;

  usePoll(
    () =>
      conn
        .api<Lite>("/api/sysmon/lite")
        .then((r) => setLite(r?.ok ? r : null))
        .catch(() => setLite(null))
        .finally(() => setNow(Date.now())),
    5000,
  );
  usePoll(
    () =>
      conn
        .api<HomeView>("/api/home")
        .then((r) => setHome(r && r.pc ? r : null))
        .catch(() => setHome(null)),
    15000,
  );
  usePoll(
    () =>
      Promise.all([
        conn
          .api<UsageSummary>("/api/ai-usage")
          .then((r) => setUsage(r?.today ? r : null))
          .catch(() => setUsage(null)),
        limitsOnRef.current
          ? conn
              .api<LimitsResp>("/api/usage-limits")
              .then((r) => setLimits(r && Array.isArray(r.entries) ? r : null))
              .catch(() => setLimits(null))
          : Promise.resolve(setLimits(null)),
      ]),
    60000,
  );

  const loadWsl = useCallback(() => {
    setWslBusy(true);
    return conn
      .api<WslPanelView>("/api/wsl/panel")
      .then((r) => setWsl(r && Array.isArray(r.distros) ? r : null))
      .catch(() => setWsl(null))
      .finally(() => setWslBusy(false));
  }, [conn]);
  // ao abrir e quando o WSL liga ou desliga (a varredura de 15 s já sabe; nada de wsl.exe a cada tique)
  const wslKey = lite?.wsl ? `${lite.wsl.running}:${(lite.wsl.distros ?? []).join(",")}` : "";
  useEffect(() => {
    void loadWsl();
  }, [loadWsl, wslKey]);

  const loadStart = useCallback(
    () =>
      conn
        .api<StartView>("/api/start")
        .then((v) => setStart(v && v.stats ? v : null))
        .catch(() => setStart(null)),
    [conn],
  );
  useEffect(() => {
    void loadStart();
  }, [loadStart, p.restoreFinishedAt]);

  const refreshAll = () => {
    void loadWsl();
    void loadStart();
  };

  const panes = p.panes ?? [];
  const tb = terminalBreakdown(panes);
  const rows = agentRows(panes, p.agents, p.hib.panes);
  const sc = statusCounts(rows);

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-4 text-[13px] text-text-1">
      <div className="flex items-start gap-3">
        <div className="min-w-0 flex-1">
          <div className="bt-settings-page__title text-[22px]">Início</div>
          <div className="bt-settings-page__sub">
            O que está rodando neste PC agora. Atualiza sozinho enquanto a aba está aberta, com o que o Studio já mede.
          </div>
        </div>
        <button type="button" className={BTN} onClick={refreshAll} disabled={wslBusy} title="Ler de novo o WSL e a restauração">
          {wslBusy ? <Loader2 size={14} className="animate-spin" /> : <RefreshCw size={14} />}
        </button>
        <button type="button" className={BTN} onClick={p.onClose} title="Fechar a aba Início">
          <X size={14} />
        </button>
      </div>

      <div className="grid min-h-0 gap-3 lg:grid-cols-2 2xl:grid-cols-3">
        <Section icon={<Cpu size={15} />} title="Este PC" action={<button className={LINK} onClick={p.onTaskManager}>Gerenciador de tarefas</button>}>
          <PcSummary lite={lite} home={home} />
        </Section>

        <Section icon={<PenguinIcon size={15} />} title="WSL" action={<button className={LINK} onClick={() => p.onOpenSettings("wsl")}>Configurações → WSL2</button>}>
          <WslSummary lite={lite?.wsl} panel={wsl} busy={wslBusy} />
        </Section>

        <Section icon={<TerminalSquare size={15} />} title="Terminais e agentes">
          <div className="flex flex-col gap-2">
            <div>
              <b>{panes.length}</b> {panes.length === 1 ? "terminal" : "terminais"}: {tb.windows} Windows, {tb.wsl} WSL
            </div>
            <div className="flex flex-wrap gap-1.5">
              {tb.byTool.map((t) => (
                <span key={t.tool} className="flex items-center gap-1 rounded bg-bg-hover px-1.5 py-0.5 text-[12px]">
                  {t.tool !== "shell" && t.tool !== "agente" && <ToolIcon tool={t.tool as React.ComponentProps<typeof ToolIcon>["tool"]} size={12} />}
                  {toolName(t.tool === "shell" ? "" : t.tool)} {t.n}
                </span>
              ))}
            </div>
            {rows.length > 0 && (
              <div className="text-text-2">
                Agentes: {sc.esperando} esperando você, {sc.trabalhando} trabalhando, {sc.parado} parados, {sc.hibernado} hibernados
              </div>
            )}
            <ul className="flex max-h-64 flex-col gap-0.5 overflow-auto">
              {rows.map((r) => (
                <li key={r.pane}>
                  <button
                    type="button"
                    className="flex w-full items-center gap-2 rounded px-1 py-0.5 text-left hover:bg-bg-hover"
                    title="Ir para o terminal"
                    onClick={() => p.onOpenPane(r.pane)}
                  >
                    <StatusDot s={r.status} />
                    <span className="w-16 shrink-0 text-[12px] text-text-2">{r.tool === "agente" ? "Agente" : toolName(r.tool)}</span>
                    <span className="min-w-0 flex-1 truncate">{r.title || `#${r.pane}`}</span>
                    <span className="shrink-0 text-[11px] text-text-3">
                      {STATUS_LABEL[r.status]}
                      {r.wsl ? " · WSL" : ""}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </div>
        </Section>

        <Section icon={<Activity size={15} />} title="Processos pesados">
          <HeavyProcs conn={conn} home={home} hogs={p.cpuHogs} procs={p.agentProcs} readOnly={p.readOnly} onTaskManager={p.onTaskManager} />
        </Section>

        <Section icon={<Bell size={15} />} title="Avisos recentes">
          {!home ? (
            <div className="text-text-2">Lendo…</div>
          ) : home.notices.length === 0 ? (
            <div className="text-text-2">Nenhum aviso desde que o Studio abriu.</div>
          ) : (
            <ul className="flex max-h-64 flex-col gap-1.5 overflow-auto">
              {home.notices.map((n, i) => (
                <li key={i} className="min-w-0">
                  <div className="flex items-baseline gap-2">
                    <b className="min-w-0 flex-1 truncate">{n.title}</b>
                    <span className="shrink-0 text-[11px] text-text-3" title={fmtWhen(n.at)}>
                      {agoText(n.at, now)}
                    </span>
                  </div>
                  <div className="text-[12px] text-text-2">{n.text}</div>
                </li>
              ))}
            </ul>
          )}
        </Section>

        <Section
          icon={<History size={15} />}
          title="Quedas e restaurações"
          action={
            !p.readOnly && (
              <button className={LINK} onClick={p.onOpenStart}>
                Restaurar abas e terminais…
              </button>
            )
          }
        >
          <div className="flex flex-col gap-1.5">
            {p.restoreInfo && (
              <div className="flex items-center gap-2 rounded border border-status-warn/40 bg-status-warn/10 px-2 py-1">
                <span className="min-w-0 flex-1">{p.restoreInfo.text}</span>
                {p.restoreHidden && (
                  <button className={BTN} onClick={p.onShowRestore}>
                    Mostrar a faixa
                  </button>
                )}
              </div>
            )}
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
              <Stat k="Host no ar">
                {fmtUptime(start?.stats.uptime_sec)}
                {start?.stats.host_started ? ` (desde ${fmtWhen(start.stats.host_started)})` : ""}
              </Stat>
              <Stat k="Última restauração">
                {start?.stats.last_restore
                  ? `${fmtWhen(start.stats.last_restore.at)}: ${start.stats.last_restore.recreated} de ${start.stats.last_restore.total} recriados` +
                    (start.stats.last_restore.failed ? `, ${start.stats.last_restore.failed} falharam` : "")
                  : start
                    ? "nenhuma neste host"
                    : "—"}
                {start?.stats.restoring ? " · em andamento" : ""}
              </Stat>
            </dl>
            {start && start.stats.restore_log.length > 0 && (
              <ul className="flex max-h-32 flex-col gap-0.5 overflow-auto font-mono text-[11px] text-text-2">
                {start.stats.restore_log
                  .slice(-6)
                  .reverse()
                  .map((l, i) => (
                    <li key={i} className="truncate" title={l.text}>
                      <span className="text-text-3">{fmtWhen(l.at)}</span> {l.text}
                    </li>
                  ))}
              </ul>
            )}
          </div>
        </Section>

        <Section icon={<Sparkles size={15} />} title="Uso de IA hoje" action={<button className={LINK} onClick={() => p.onOpenSettings("uso")}>Uso e custos</button>}>
          <AiToday usage={usage} limits={limits} />
        </Section>

        <Section icon={<Smartphone size={15} />} title="Celular" action={<button className={LINK} onClick={() => p.onOpenSettings("celular")}>Configurações → Celular</button>}>
          {!home ? (
            <div className="text-text-2">Lendo…</div>
          ) : !home.phone.configured && home.phone.devices === 0 ? (
            <div className="text-text-2">O acesso pelo celular não está configurado.</div>
          ) : (
            <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
              <Stat k="Pareados">{home.phone.devices === 0 ? "nenhum aparelho" : `${home.phone.devices} ${home.phone.devices === 1 ? "aparelho" : "aparelhos"}`}</Stat>
              <Stat k="Conectado agora">
                {home.phone.connected > 0 ? (
                  <span className="text-status-ok">{home.phone.connected === 1 ? "sim" : `${home.phone.connected} páginas`}</span>
                ) : (
                  "não"
                )}
                {home.phone.remote ? ` · ${home.phone.remote} pelo navegador` : ""}
              </Stat>
              {home.phone.last_used && (
                <Stat k="Último uso">
                  {agoText(home.phone.last_used, now)}
                  {home.phone.last_name ? ` (${home.phone.last_name})` : ""}
                </Stat>
              )}
            </dl>
          )}
        </Section>
      </div>
    </div>
  );
}

const STATUS_LABEL: Record<AgentStatus, string> = {
  esperando: "esperando você",
  trabalhando: "trabalhando",
  hibernado: "hibernado",
  parado: "parado",
};

function StatusDot({ s }: { s: AgentStatus }) {
  if (s === "esperando")
    return (
      <span className="relative inline-flex h-2 w-2 shrink-0">
        <span className="absolute inset-0 animate-ping rounded-full bg-status-warn opacity-60" />
        <span className="relative inline-flex h-2 w-2 rounded-full bg-status-warn" />
      </span>
    );
  return <span className={cn("inline-flex h-2 w-2 shrink-0 rounded-full", s === "trabalhando" ? "bg-status-ok" : s === "hibernado" ? "bg-accent/60" : "bg-text-3")} />;
}

function Meter({ label, value, pctV, level, hint }: { label: string; value: ReactNode; pctV: number; level: Level; hint?: string }) {
  return (
    <div className="flex flex-col gap-0.5" title={hint}>
      <div className="flex items-baseline gap-2">
        <span className="w-28 shrink-0 text-text-2">{label}</span>
        <span className={cn("min-w-0 flex-1 tabular-nums", TONE[level])}>{value}</span>
      </div>
      <span className="ml-[7.5rem] h-[4px] overflow-hidden rounded-full bg-bg-hover">
        <span className={cn("block h-full rounded-full", FILL[level])} style={{ width: `${Math.max(2, Math.min(100, pctV))}%` }} />
      </span>
    </div>
  );
}

function PcSummary({ lite, home }: { lite: Lite | null; home: HomeView | null }) {
  if (!lite && !home?.pc.measured) return <div className="text-text-2">Sem leitura (só no Windows).</div>;
  const pc = home?.pc;
  const lim = home?.limits;
  const ramLv: Level = lite ? (lite.ram_load >= 90 ? "err" : lite.ram_load >= 75 ? "warn" : "ok") : "ok";
  const cpu = lite ? Math.round(lite.cpu) : 0;
  return (
    <div className="flex flex-col gap-1.5">
      {lite && (
        <>
          <Meter label="CPU" value={`${cpu}%`} pctV={cpu} level={cpu >= 90 ? "err" : cpu >= 75 ? "warn" : "ok"} />
          <Meter
            label="RAM livre"
            value={`${gb(lite.ram_total - lite.ram_used)} de ${gb(lite.ram_total)} (${Math.round(lite.ram_load)}% em uso)`}
            pctV={lite.ram_load}
            level={ramLv}
          />
        </>
      )}
      {pc?.measured && lim && (
        <>
          {pc.commit_limit > 0 && (
            <Meter
              label="Comprometida"
              value={`${gb(pc.commit_used)} de ${gb(pc.commit_limit)} (${pct(pc.commit_used, pc.commit_limit)}%)`}
              pctV={pct(pc.commit_used, pc.commit_limit)}
              level={commitLevel(pc.commit_used, pc.commit_limit, lim.commit_warn_pct)}
              hint={`RAM + arquivo de paginação. Em 29/11 ela chegou ao limite e o PC travou com RAM física sobrando. O Studio avisa a partir de ${lim.commit_warn_pct}%.`}
            />
          )}
          <Meter
            label="Processos"
            value={
              <>
                {pc.procs} <span className="text-text-3">/ {lim.crash_procs} no travamento de 29/11</span>
              </>
            }
            pctV={pct(pc.procs, lim.crash_procs)}
            level={procLevel(pc.procs, 0, lim)}
            hint={`Atenção a partir de ${lim.procs_warn}, urgente a partir de ${lim.procs_urgent}.`}
          />
          <Meter
            label="Consoles"
            value={
              <>
                {pc.consoles} <span className="text-text-3">/ {lim.crash_consoles} no travamento de 29/11</span>
              </>
            }
            pctV={pct(pc.consoles, lim.crash_consoles)}
            level={procLevel(0, pc.consoles, lim)}
            hint={`conhost + OpenConsole. Atenção a partir de ${lim.consoles_warn}, urgente a partir de ${lim.consoles_urgent}.`}
          />
        </>
      )}
    </div>
  );
}

function WslSummary({ lite, panel, busy }: { lite: WSLLite | undefined; panel: WslPanelView | null; busy: boolean }) {
  if (panel && !panel.supported) return <div className="text-text-2">Sem WSL neste sistema.</div>;
  const live = lite?.running && lite.measured && lite.total > 0 ? lite : null;
  return (
    <div className="flex flex-col gap-2">
      {live ? (
        <Meter
          label="Memória da VM"
          value={`${gb(live.used)} de ${gb(live.total)} (${Math.round(live.load)}%)`}
          pctV={live.load}
          level={live.load >= 90 ? "err" : live.load >= 75 ? "warn" : "ok"}
        />
      ) : lite && !lite.running && lite.measured ? (
        <div className="text-text-2">O WSL está parado.</div>
      ) : null}
      {!panel ? (
        <div className="text-text-2">{busy ? "Lendo o estado do WSL…" : "Estado do WSL indisponível."}</div>
      ) : (
        <ul className="flex flex-col gap-1.5">
          {panel.distros.map((d) => {
            const risk = riskText(d);
            const lim = limiterText(d);
            return (
              <li key={d.name} className="flex flex-col gap-0.5">
                <div className="flex items-center gap-2">
                  <span className={cn("inline-flex h-2 w-2 shrink-0 rounded-full", STATE_TONE[d.state])} />
                  <b>{d.name}</b>
                  <span className="text-text-2">{STATE_LABEL[d.state]}</span>
                  <span className="ml-auto text-[11px] text-text-3">
                    {d.terminals.length} {d.terminals.length === 1 ? "terminal" : "terminais"}
                  </span>
                </div>
                {d.state === "ligado" && (
                  <div className="pl-4 text-[12px] text-text-2">
                    {wslMemText(d) && <div>{wslMemText(d)}</div>}
                    <div className={cn(disksMissing(d) && "text-status-warn")}>Discos: {disksText(d)}</div>
                    <div>limite-memoria: {lim || "não instalado"}</div>
                  </div>
                )}
                {d.error && <div className="pl-4 text-[12px] text-status-err">{d.error}</div>}
                {risk && <div className="pl-4 text-[12px] text-status-err">Risco de travar: {risk}</div>}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

function HeavyProcs({
  conn,
  home,
  hogs,
  procs,
  readOnly,
  onTaskManager,
}: {
  conn: Connection;
  home: HomeView | null;
  hogs: CpuHog[];
  procs: AgentProc[];
  readOnly: boolean;
  onTaskManager: () => void;
}) {
  // encerrar pede um segundo clique ("Confirmar")
  const [confirm, setConfirm] = useState<string | null>(null);
  const [working, setWorking] = useState<string | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const run = (key: string, fn: () => Promise<void>) => {
    if (confirm !== key) {
      setConfirm(key);
      return;
    }
    setConfirm(null);
    setWorking(key);
    setErr(null);
    fn()
      .catch((e: unknown) => setErr(e instanceof Error ? e.message : String(e)))
      .finally(() => setWorking(null));
  };
  const killBtn = (key: string, label: string, title: string, fn: () => Promise<void>) =>
    readOnly ? null : (
      <button className={confirm === key ? BTN_KILL : BTN} disabled={working === key} title={title} onClick={() => run(key, fn)}>
        {confirm === key ? "Confirmar" : label}
      </button>
    );
  const top = home?.pc.top_mem ?? [];
  return (
    <div className="flex flex-col gap-2">
      {err && <div className="text-status-err">{err}</div>}
      {top.length > 0 && (
        <div>
          <div className="mb-0.5 text-[12px] text-text-3">Mais memória (Windows, somado por programa)</div>
          <ul className="flex flex-col gap-0.5">
            {top.map((t) => (
              <li key={t.name} className="flex items-baseline gap-2">
                <span className="min-w-0 flex-1 truncate">
                  {t.name}
                  {t.count > 1 ? <span className="text-text-3"> ×{t.count}</span> : null}
                </span>
                <span className="shrink-0 tabular-nums text-text-2">{gb(t.bytes)}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {hogs.length > 0 && (
        <div>
          <div className="mb-0.5 text-[12px] text-text-3">CPU alta, fuga de memória, muitas cópias e órfãos</div>
          <ul className="flex flex-col gap-1">
            {hogs.map((h) => {
              const self = h.name.startsWith("bethstudio");
              const canKill = !self && (h.kind === "storm" || h.kind === "orphans" || h.side === "windows" || h.kind === "mem");
              const killLabel = h.kind === "storm" ? "Encerrar todas" : h.kind === "orphans" ? "Encerrar os órfãos" : "Encerrar";
              const killTitle =
                h.kind === "storm"
                  ? "Encerra todas as cópias deste programa (pede confirmação)"
                  : h.kind === "orphans"
                    ? "Encerra só as cópias órfãs deste comando (pede confirmação)"
                    : "Encerra só este processo (pede confirmação)";
              return (
                <li key={h.id} className="flex flex-wrap items-center gap-2">
                  <span className="min-w-0 flex-1 text-[12px]">
                    <b>{h.name}</b>{" "}
                    <span className="text-text-2">
                      {h.kind === "storm"
                        ? `· muitas cópias · ${stormText(h)}`
                        : h.kind === "orphans"
                          ? `· órfãos acumulando · ${orphanText(h)}`
                          : h.kind === "mem"
                          ? `· memória · ${hogWhere(h)} · ${memLeakText(h)}`
                          : `· ${hogWhere(h)} · ${coresText(h.cpu)} ${runningFor(h.since)} · ${memText(h.mem)}`}
                    </span>
                  </span>
                  {canKill &&
                    killBtn(`h:${h.id}`, killLabel, killTitle, () =>
                      actOnHog(conn, h.id, "kill"),
                    )}
                </li>
              );
            })}
          </ul>
        </div>
      )}
      {procs.length > 0 && (
        <div>
          <div className="mb-0.5 text-[12px] text-text-3">Deixados pelos agentes</div>
          <ul className="flex flex-col gap-1">
            {procs.map((x) => (
              <li key={x.id} className="flex flex-wrap items-center gap-2">
                <span className="min-w-0 flex-1 text-[12px]">
                  <b>{x.name}</b>{" "}
                  <span className="text-text-2">
                    · {x.side === "wsl" ? `WSL ${x.distro ?? ""}` : "Windows"} · PID {x.pid} · {runningFor(x.started)} · {memText(x.mem)}
                    {x.orphan ? " · o agente já saiu" : ""}
                  </span>
                </span>
                {killBtn(`p:${x.id}`, "Encerrar", "Encerra o processo e os que ele abriu (pede confirmação)", () => actOnProc(conn, x.id, "kill"))}
              </li>
            ))}
          </ul>
        </div>
      )}
      {top.length === 0 && hogs.length === 0 && procs.length === 0 && <div className="text-text-2">Nada fora do normal.</div>}
      <button className={cn(LINK, "self-start")} onClick={onTaskManager}>
        Ver todos no Gerenciador de tarefas
      </button>
    </div>
  );
}

function limitCell(w: LimitWindow | undefined, now: number): ReactNode {
  if (!w || w.expired) return <span className="text-text-3">—</span>;
  const lv = limitLevel(w.used_pct);
  const r = resetText(w.resets_at, now);
  return (
    <span className={TONE[lv]}>
      {Math.round(w.used_pct)}%{r ? <span className="text-text-3"> · {r}</span> : null}
    </span>
  );
}

function AiToday({ usage, limits }: { usage: UsageSummary | null; limits: LimitsResp | null }) {
  const usd = (v: number) => `US$ ${v.toFixed(2).replace(".", ",")}`;
  const entries = limits?.entries ?? [];
  return (
    <div className="flex flex-col gap-2">
      {usage ? (
        <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5">
          <Stat k="Hoje">
            {usd(usage.today.usd)} em {usage.today.calls} {usage.today.calls === 1 ? "chamada" : "chamadas"}
          </Stat>
          <Stat k="No mês">
            {usd(usage.month.usd)}
            {usage.limit_usd > 0 ? <span className={usage.over_limit ? "text-status-err" : "text-text-3"}> de {usd(usage.limit_usd)}</span> : null}
          </Stat>
        </dl>
      ) : (
        <div className="text-text-2">Sem registro de uso (voz, correção e assistente do banco).</div>
      )}
      {entries.length > 0 ? (
        <table className="text-[12px]">
          <thead>
            <tr className="text-left text-text-3">
              <th className="pr-3 font-normal">Conta</th>
              <th className="pr-3 font-normal">5 horas</th>
              <th className="font-normal">Semana</th>
            </tr>
          </thead>
          <tbody>
            {entries.map((e) => (
              <tr key={`${e.provider}/${e.account ?? ""}`}>
                <td className="pr-3">
                  <span className="flex items-center gap-1">
                    <Bot size={12} />
                    {providerName(e)}
                  </span>
                </td>
                <td className="pr-3">{limitCell(e.five_hour, limits!.now)}</td>
                <td>{limitCell(e.week, limits!.now)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : (
        <div className="text-[12px] text-text-3">Limites do Claude e do Codex: ligue o Medidor de limites em Configurações → Aparência.</div>
      )}
    </div>
  );
}

function Section({ icon, title, action, children }: { icon: ReactNode; title: string; action?: ReactNode; children: ReactNode }) {
  return (
    <section className="bt-settings-panel flex min-w-0 flex-col gap-2 !p-3">
      <div className="bt-settings-label flex items-center gap-1.5 !mx-0 !mb-0">
        {icon}
        <span className="min-w-0 flex-1">{title}</span>
        {action}
      </div>
      {children}
    </section>
  );
}

function Stat({ k, children }: { k: string; children: ReactNode }) {
  return (
    <>
      <dt className="text-text-2">{k}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  );
}
