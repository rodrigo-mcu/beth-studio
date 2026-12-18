// "Terminais parados" (idle_panes.go): o destino do aviso de processos demais.
// Testado em tests/idlePanes.test.ts.

import type { Connection } from "./connection";

export type IdleState = "parado" | "esperando" | "trabalhando" | "hibernado";

export interface IdlePane {
  pane: number;
  title: string;
  cwd: string;
  kind: string;
  kind_label?: string;
  /** Claude, Codex, WSL, PowerShell... */
  what: string;
  /** claude, codex... ("" / ausente = sem agente) */
  agent?: string;
  state: IdleState;
  /** unix ms do começo do estado (0 = não sabe) */
  since: number;
  /** since é só o mínimo: o Studio não viu antes */
  at_least?: boolean;
  procs: number;
  consoles: number;
  mem: number;
  /** dá para hibernar agora (Claude); hib_why diz por que não */
  hibernate: boolean;
  hib_why?: string;
}

export interface ProcsAlert {
  title: string;
  text: string;
  urgent: boolean;
  at: number;
}

export interface IdleList {
  at: number;
  procs: number;
  consoles: number;
  panes: IdlePane[];
  alert: ProcsAlert | null;
}

export interface ProcsAlertEvent {
  ev: "procs_alert";
  alert: ProcsAlert | null;
}

export const fetchIdle = (conn: Connection) => conn.api<IdleList>("/api/parados");

export async function hibernateIdle(conn: Connection, pane: number): Promise<void> {
  const r = await conn.api<{ ok: boolean; error?: string }>("/api/parados/hibernate", { pane });
  if (!r.ok) throw new Error(r.error || "não consegui hibernar");
}

export const dismissProcsAlert = (conn: Connection) => conn.api<{ ok: boolean }>("/api/parados/dismiss", {});

/** Os que dá para sugerir fechar e os que estão trabalhando (no fim, à parte). */
export function splitIdle(list: IdlePane[]): { idle: IdlePane[]; working: IdlePane[] } {
  const idle: IdlePane[] = [];
  const working: IdlePane[] = [];
  for (const p of list) (p.state === "trabalhando" ? working : idle).push(p);
  const rank = (p: IdlePane) => (p.since > 0 ? 0 : 1);
  idle.sort((a, b) => rank(a) - rank(b) || (rank(a) === 0 ? a.since - b.since : 0) || a.pane - b.pane);
  return { idle, working };
}

/** O que fechar os selecionados libera (processos e consoles da árvore de cada um). */
export function selectionTotals(list: IdlePane[], sel: ReadonlySet<number>): { count: number; procs: number; consoles: number; agents: number } {
  let count = 0;
  let procs = 0;
  let consoles = 0;
  let agents = 0;
  for (const p of list) {
    if (!sel.has(p.pane)) continue;
    count++;
    procs += p.procs;
    consoles += p.consoles;
    if (p.agent && p.state !== "hibernado") agents++;
  }
  return { count, procs, consoles, agents };
}

/** Seleção inicial: parados há 1 h ou mais (nunca quem trabalha ou espera resposta). */
export function defaultSelection(list: IdlePane[], now: number, minMs = 60 * 60 * 1000): Set<number> {
  const out = new Set<number>();
  for (const p of list) {
    if ((p.state === "parado" || p.state === "hibernado") && p.since > 0 && now - p.since >= minMs) out.add(p.pane);
  }
  return out;
}

/** "3 min", "2 h 05", "3 dias" */
export function idleFor(since: number, now: number): string {
  if (!since) return "";
  const min = Math.max(0, Math.floor((now - since) / 60000));
  if (min < 1) return "agora";
  if (min < 60) return `${min} min`;
  const h = Math.floor(min / 60);
  if (h < 48) return `${h} h ${String(min % 60).padStart(2, "0")}`;
  return `${Math.floor(h / 24)} dias`;
}

/** "parado há 2 h 05", "esperando você há 10 min", "parado há pelo menos 30 min" */
export function idleText(p: IdlePane, now: number): string {
  const d = idleFor(p.since, now);
  const label =
    p.state === "trabalhando"
      ? "trabalhando"
      : p.state === "esperando"
        ? "esperando sua resposta"
        : p.state === "hibernado"
          ? "hibernado"
          : "parado";
  if (!d) return label;
  if (p.state === "trabalhando") return label;
  if (d === "agora") return `${label} agora`;
  return `${label} há ${p.at_least ? "pelo menos " : ""}${d}`;
}

export function memText(b: number): string {
  if (b >= 2 ** 30) return `${(b / 2 ** 30).toFixed(1).replace(".", ",")} GB`;
  return `${Math.round(b / 2 ** 20)} MB`;
}

/** "5 processos", "1 processo" */
export const procsText = (n: number) => `${n} ${n === 1 ? "processo" : "processos"}`;
export const consolesText = (n: number) => `${n} ${n === 1 ? "console" : "consoles"}`;
