// Aba Início (HomeTab.tsx): tipos do GET /api/home (home_page.go) e as contas
// da tela. Funções puras, testadas em tests/home.test.ts.

import { titleLooksWaiting, titleLooksWorking } from "./agents.ts";
import type { PaneInfo } from "./types.ts";

export interface HomeTopProc {
  name: string;
  count: number;
  bytes: number;
}

export interface HomeNotice {
  at: string;
  title: string;
  text: string;
}

export interface HomeView {
  pc: {
    measured: boolean;
    at?: string;
    procs: number;
    consoles: number;
    commit_used: number;
    commit_limit: number;
    ram_avail: number;
    ram_total: number;
    top_mem: HomeTopProc[];
  };
  limits: {
    procs_warn: number;
    consoles_warn: number;
    procs_urgent: number;
    consoles_urgent: number;
    crash_procs: number;
    crash_consoles: number;
    commit_warn_pct: number;
  };
  notices: HomeNotice[];
  phone: { configured: boolean; devices: number; last_used?: string; last_name?: string; connected: number; remote?: number };
}

export type Level = "ok" | "warn" | "err";

/** Processos e consoles do Windows contra os avisos do Studio (cpu_hogs.go). */
export function procLevel(procs: number, consoles: number, l: HomeView["limits"]): Level {
  if (procs >= l.procs_urgent || consoles >= l.consoles_urgent) return "err";
  if (procs >= l.procs_warn || consoles >= l.consoles_warn) return "warn";
  return "ok";
}

/** Memória comprometida: aviso a partir de commit_warn_pct, vermelho a partir de 95%. */
export function commitLevel(used: number, limit: number, warnPct: number): Level {
  if (!limit) return "ok";
  const pct = (used * 100) / limit;
  return pct >= 95 ? "err" : pct >= warnPct ? "warn" : "ok";
}

export function gb(bytes: number): string {
  return `${(bytes / 2 ** 30).toFixed(1).replace(".", ",")} GB`;
}

export function pct(used: number, total: number): number {
  return total > 0 ? Math.round((used * 100) / total) : 0;
}

/** "agora", "há 5 min", "há 2 h", "há 3 d" (ms). */
export function agoText(iso: string | undefined, now: number): string {
  if (!iso) return "";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, Math.round((now - t) / 1000));
  if (s < 60) return "agora";
  if (s < 3600) return `há ${Math.round(s / 60)} min`;
  if (s < 86400) return `há ${Math.round(s / 3600)} h`;
  return `há ${Math.round(s / 86400)} d`;
}

export type AgentStatus = "esperando" | "trabalhando" | "hibernado" | "parado";

export interface AgentRow {
  pane: number;
  title: string;
  tool: string;
  wsl: boolean;
  status: AgentStatus;
}

const TOOL_NAME: Record<string, string> = {
  claude: "Claude",
  codex: "Codex",
  grok: "Grok",
  cursor: "Cursor",
  gemini: "Gemini",
  opencode: "OpenCode",
  muse: "Muse",
};

export function toolName(tool: string): string {
  return TOOL_NAME[tool] ?? (tool ? tool[0].toUpperCase() + tool.slice(1) : "Shell");
}

/** O agente do terminal (pelo processo, senão pela ferramenta), ou "" para shell. */
export function paneTool(p: PaneInfo): string {
  return (p.agent_name || p.tool || (p.agent ? "agente" : "")).toLowerCase();
}

function isWsl(p: PaneInfo): boolean {
  return p.kind === "wsl" || !!p.wsl;
}

/** Terminais por lugar (Windows/WSL) e por ferramenta (Claude, Codex…, Shell). */
export function terminalBreakdown(panes: PaneInfo[]): { windows: number; wsl: number; byTool: { tool: string; n: number }[] } {
  let windows = 0;
  let wsl = 0;
  const by = new Map<string, number>();
  for (const p of panes) {
    if (isWsl(p)) wsl++;
    else windows++;
    const t = paneTool(p) || "shell";
    by.set(t, (by.get(t) ?? 0) + 1);
  }
  const byTool = [...by.entries()]
    .map(([tool, n]) => ({ tool, n }))
    .sort((a, b) => (a.tool === "shell" ? 1 : b.tool === "shell" ? -1 : b.n - a.n || a.tool.localeCompare(b.tool)));
  return { windows, wsl, byTool };
}

const ORDER: Record<AgentStatus, number> = { esperando: 0, trabalhando: 1, parado: 2, hibernado: 3 };

/**
 * Os terminais com agente e o que cada um está fazendo: esperando você (o mapa
 * de agentes do host), trabalhando (título com o giro), hibernado (hibernate.go)
 * ou parado. Os que esperam primeiro.
 */
export function agentRows(
  panes: PaneInfo[],
  waiting: Record<number, unknown>,
  hib: Record<string, { state: string }>,
): AgentRow[] {
  const rows: AgentRow[] = [];
  for (const p of panes) {
    const tool = paneTool(p);
    const h = hib[String(p.pane_id)]?.state;
    if (!tool && !h) continue;
    let status: AgentStatus = "parado";
    if (waiting[p.pane_id] || titleLooksWaiting(p.title)) status = "esperando";
    else if (h === "hibernado" || h === "saindo" || h === "voltando") status = "hibernado";
    else if (titleLooksWorking(p.title)) status = "trabalhando";
    rows.push({ pane: p.pane_id, title: p.title, tool: tool || "agente", wsl: isWsl(p), status });
  }
  return rows.sort((a, b) => ORDER[a.status] - ORDER[b.status] || a.pane - b.pane);
}

export function statusCounts(rows: AgentRow[]): Record<AgentStatus, number> {
  const out: Record<AgentStatus, number> = { esperando: 0, trabalhando: 0, hibernado: 0, parado: 0 };
  for (const r of rows) out[r.status]++;
  return out;
}

/** Preferência: abrir a aba Início junto com o Studio (desligada por padrão). */
export const HOME_ON_START_KEY = "bethstudio.home.onStart";

export function homeOnStart(st: Pick<Storage, "getItem"> | undefined = globalThis.localStorage): boolean {
  try {
    return st?.getItem(HOME_ON_START_KEY) === "1";
  } catch {
    return false;
  }
}

export function setHomeOnStart(on: boolean, st: Pick<Storage, "setItem" | "removeItem"> | undefined = globalThis.localStorage): void {
  try {
    if (on) st?.setItem(HOME_ON_START_KEY, "1");
    else st?.removeItem(HOME_ON_START_KEY);
  } catch {
    /* sem localStorage: fica o padrão */
  }
}
