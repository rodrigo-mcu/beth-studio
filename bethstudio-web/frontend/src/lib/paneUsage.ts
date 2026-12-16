// CPU e memória de cada terminal (pane_usage.go) e as ações "Limpar
// histórico" / "Reiniciar sessão" (pane_clear.go). Testado em
// tests/paneUsage.test.ts.

import type { Connection } from "./connection";

export interface PaneProcUse {
  name: string;
  side?: "wsl";
  /** % de um núcleo (100 = um núcleo inteiro) */
  cpu: number;
  mem: number;
  count?: number;
}

export interface PaneAgentUse {
  agent: string;
  name: string;
  pid: number;
  start: number;
  side: "windows" | "wsl" | "mac";
  distro?: string;
  cpu: number;
  mem: number;
  /** leituras seguidas (15 s cada) com CPU >= 50% */
  hot: number;
  session?: string;
  cwd?: string;
  /** o Studio sabe retomar a sessão (Claude com id conhecido) */
  resume?: boolean;
  /** nome da sessão do agente (agent_title.go), para sugerir como nome da aba */
  title?: string;
  /** "user" = /rename no agente; "ai" = título dado pelo agente */
  title_source?: "user" | "ai";
  /** tamanho do .jsonl da sessão do Claude (session_handoff.go) */
  session_bytes?: number;
  /** compactações no .jsonl; vale só com compacts_known */
  compacts?: number;
  compacts_known?: boolean;
  /** nome que a sessão tinha e a atual não mostra (cópia para outra conta; session_names.go) */
  lost_name?: string;
}

export interface PaneUsage {
  pane: number;
  cpu: number;
  mem: number;
  procs: number;
  top?: PaneProcUse[];
  agent?: PaneAgentUse;
  heavy_mem?: boolean;
  hot_cpu?: boolean;
  /** o .jsonl da sessão do Claude passou do limite (Configurações > Retomar sessões) */
  big_session?: boolean;
}

export interface PaneUsageEvent {
  ev: "pane_usage";
  panes: Record<string, PaneUsage>;
}

/** "530 MB", "1,2 GB" */
export function memText(b: number): string {
  if (b >= 2 ** 30) return `${(b / 2 ** 30).toFixed(1).replace(".", ",")} GB`;
  return `${Math.round(b / 2 ** 20)} MB`;
}

/** "105%" */
export function cpuText(c: number): string {
  return `${Math.round(c)}%`;
}

const exe = (p: { name: string; side?: string }) => (p.side === "wsl" ? p.name : `${p.name}.exe`);

/** Nome do agente para os textos: "Claude", "Codex"… */
export function agentTitle(a: string): string {
  switch (a) {
    case "claude":
      return "Claude";
    case "codex":
      return "Codex";
    case "opencode":
      return "OpenCode";
    case "cursor":
      return "Cursor";
    case "grok":
      return "Grok";
    case "gemini":
      return "Gemini";
  }
  return a;
}

/**
 * Pesado: memória do agente >= 1 GB, ou CPU do agente >= 50% em 2 leituras
 * seguidas (30 s) com ele ocioso (trabalhando, a CPU alta é normal).
 */
export function isHeavy(u: PaneUsage | undefined, working: boolean): boolean {
  if (!u?.agent) return false;
  return !!u.heavy_mem || (!!u.hot_cpu && !working);
}

/** Conversa grande: oferece "Nova sessão com handoff" (só Claude com sessão conhecida). */
export function isBigSession(u: PaneUsage | undefined): boolean {
  return !!u?.big_session && canHandoff(u);
}

/** O Studio sabe fazer o handoff: Claude com sessão conhecida. */
export function canHandoff(u: PaneUsage | undefined): boolean {
  return u?.agent?.agent === "claude" && !!u.agent.resume;
}

/** "Conversa grande (1,4 GB, 54 compactações)" */
export function bigSessionText(a: PaneAgentUse): string {
  const parts = [memText(a.session_bytes ?? 0)];
  if (a.compacts_known) parts.push(`${a.compacts ?? 0} ${(a.compacts ?? 0) === 1 ? "compactação" : "compactações"}`);
  return `Conversa grande (${parts.join(", ")})`;
}

/** Texto do tooltip: "claude.exe: 105% CPU, 530 MB · total do terminal: 112%, 610 MB (7 processos)" */
export function usageTooltip(u: PaneUsage, heavy: boolean): string {
  const lines: string[] = [];
  const a = u.agent;
  if (a) lines.push(`${exe({ name: a.name, side: a.side === "wsl" ? "wsl" : undefined })}: ${cpuText(a.cpu)} CPU, ${memText(a.mem)}`);
  lines.push(`total do terminal: ${cpuText(u.cpu)}, ${memText(u.mem)} (${u.procs} ${u.procs === 1 ? "processo" : "processos"})`);
  const head = lines.join(" · ");
  const rest = (u.top ?? [])
    .filter((p) => !a || p.name !== a.name || (p.count ?? 1) > 1)
    .slice(0, 3)
    .map((p) => `${exe(p)}${p.count ? ` (${p.count})` : ""}: ${cpuText(p.cpu)}, ${memText(p.mem)}`);
  let out = head;
  if (rest.length) out += `\nMais pesados: ${rest.join("; ")}`;
  if (u.big_session && a && canHandoff(u)) {
    out += `
${bigSessionText(a)}. Retomar fica pesado; prefira uma sessão nova com handoff.`;
  }
  if (heavy && a) {
    out += a.resume
      ? `\nO ${agentTitle(a.agent)} está pesado. "Reiniciar sessão" sai dele, limpa o terminal e retoma a mesma conversa.`
      : `\nO ${agentTitle(a.agent)} está pesado. O Studio não sabe retomar esta sessão; saia e abra de novo, ou limpe o histórico do terminal.`;
  }
  out += "\nCPU em % de um núcleo; atualiza a cada 15 s.";
  return out;
}

export interface RestartResult {
  ok: boolean;
  stuck?: boolean;
  error?: string;
  session?: string;
  note?: string;
}

export function restartAgent(conn: Connection, pane: number, opts: { force?: boolean; interrupt?: boolean } = {}) {
  return conn.api<RestartResult>("/api/pane/agent-restart", { pane_id: pane, force: !!opts.force, interrupt: !!opts.interrupt });
}

export interface HandoffResult {
  ok: boolean;
  error?: string;
  /** o arquivo HANDOFF, no lado do agente */
  path?: string;
  /** PRONTO apareceu na tela */
  done?: boolean;
  /** o arquivo existe (mexido depois do pedido) */
  written?: boolean;
  /** o Studio consegue ver o arquivo */
  checkable?: boolean;
}

export type HandoffStep = "ask" | "check" | "continue" | "cancel";

export function agentHandoff(conn: Connection, pane: number, step: HandoffStep, opts: { interrupt?: boolean; forced?: boolean } = {}) {
  return conn.api<HandoffResult>("/api/pane/agent-handoff", { pane_id: pane, step, interrupt: !!opts.interrupt, forced: !!opts.forced });
}

/** Depois do PRONTO: seguir sozinho, ou perguntar (arquivo não apareceu). */
export function handoffNext(r: HandoffResult): "continue" | "missing" | "wait" {
  if (!r.done) return "wait";
  if (r.checkable && !r.written) return "missing";
  return "continue";
}

export function clearHistory(conn: Connection, pane: number) {
  return conn.api<{ ok: boolean; error?: string }>("/api/pane/clear", { pane_id: pane });
}
