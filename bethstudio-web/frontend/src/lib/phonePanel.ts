// O Painel da página do celular (phone_panel.go): tipos, textos e a navegação. Sem React,
// testado em tests/phonePanel.test.ts.

import { titleLooksWaiting, titleLooksWorking } from "./agents.ts";
import type { AgentState as GroupState } from "./agentGroups.ts";
import type { AiWindow } from "./aiAccounts.ts";
import { ageText } from "./usageLimits.ts";
import type { WSLLite } from "./wslMeter.ts";
import type { AgentState as WaitingAgents } from "../shared/agentState.ts";

export type PanelTab = "agentes" | "grupos" | "contas" | "pc";

export const PANEL_TABS: { id: PanelTab; label: string }[] = [
  { id: "agentes", label: "Agentes" },
  { id: "grupos", label: "Grupos" },
  { id: "contas", label: "Contas" },
  { id: "pc", label: "PC" },
];

export interface PanelAgentsView {
  now: number;
  read_at?: number;
  panes: Record<string, { state: GroupState; since?: number }>;
}

export interface PanelMember {
  id: string;
  name: string;
  where?: string;
  /** nome de quem o coordena */
  lead?: string;
  state: GroupState;
  note?: string;
  /** -1 = sem terminal */
  pane: number;
}

export interface PanelGroupsView {
  now: number;
  groups: { id: string; name: string; members: PanelMember[] }[];
}

export interface PanelAccount {
  tool: string;
  label: string;
  profile?: string;
  where?: string;
  plan?: string;
  active?: boolean;
  windows?: AiWindow[];
  at?: number;
  error?: string;
  status?: string;
  pending?: boolean;
  no_login?: boolean;
}

export interface PanelBalance {
  name: string;
  text?: string;
  note?: string;
  at?: number;
}

export interface PanelAccountsView {
  now: number;
  at?: number;
  reading?: boolean;
  accounts: PanelAccount[];
  balances: PanelBalance[];
  balances_error?: string;
}

/** Um processo do WSL2; cpu em % do PC inteiro, ausente = ainda não medida. */
export interface PanelProc {
  name: string;
  cpu?: number;
  mem: number;
}

export interface PanelPCView {
  now: number;
  os: string;
  /** ausente = não medido */
  cpu?: number;
  ram_used?: number;
  ram_total?: number;
  disk?: { name: string; total: number; free: number };
  /** top_cpu e top_mem: os 3 maiores; ausentes num Studio mais antigo */
  wsl?: WSLLite & { cpu?: number; at?: number; top_cpu?: PanelProc[]; top_mem?: PanelProc[] };
}

export interface PanelViews {
  agentes: PanelAgentsView;
  grupos: PanelGroupsView;
  contas: PanelAccountsView;
  pc: PanelPCView;
}

/** De quanto em quanto tempo a aba aberta pergunta ao PC. O PC responde com o que já leu. */
export function panelEvery(tab: PanelTab, data: unknown): number {
  if (tab !== "contas") return 5000;
  return (data as PanelAccountsView | undefined)?.reading ? 3000 : 60_000;
}

/** O erro de uma consulta, em palavras. */
export function panelError(e: unknown): string {
  const status = (e as { status?: number } | null)?.status;
  if (status === 404 || status === 405) return "O Beth Studio deste PC ainda não tem o Painel. Atualize o Beth Studio no PC.";
  if (status === 401) return "A entrada deste celular venceu. Volte à lista e entre de novo.";
  const own = (e as { data?: { error?: string } } | null)?.data?.error;
  return own || "Não consegui falar com o PC. Tento de novo sozinho.";
}

// --- agentes ----------------------------------------------------------------------

export interface PanelPane {
  pane_id: number;
  title: string;
  agent?: boolean;
  agent_name?: string;
}

export interface AgentRow<T> {
  pane: T;
  state: GroupState;
  /** ms; 0 = não se sabe */
  since: number;
}

/** Os agentes abertos. Quem a lista do celular mostra esperando também espera aqui. */
export function agentRows<T extends PanelPane>(panes: T[], waiting: WaitingAgents, view: PanelAgentsView): AgentRow<T>[] {
  const rows: AgentRow<T>[] = [];
  for (const pane of panes) {
    const known = view.panes[String(pane.pane_id)];
    const flag = waiting[pane.pane_id];
    if (!known && !flag && !pane.agent && !pane.agent_name) continue;
    if (flag) rows.push({ pane, state: "esperando", since: flag.since });
    else if (known && known.state !== "aberto") rows.push({ pane, state: known.state, since: known.since ?? 0 });
    // o PC não sabe: o título do terminal pode dizer (✳ é o Claude parado, não trabalhando)
    else if (titleLooksWaiting(pane.title)) rows.push({ pane, state: "esperando", since: 0 });
    else if (titleLooksWorking(pane.title) && !/^\s*✳/u.test(pane.title)) rows.push({ pane, state: "trabalhando", since: 0 });
    else rows.push({ pane, state: "aberto", since: 0 });
  }
  return rows;
}

const SECTIONS: { state: GroupState; title: string }[] = [
  { state: "esperando", title: "Esperando você" },
  { state: "trabalhando", title: "Trabalhando" },
  { state: "parado", title: "Parados" },
  { state: "hibernado", title: "Hibernados" },
  { state: "aberto", title: "Abertos, sem informação" },
];

/** As seções da aba Agentes; quem espera há mais tempo primeiro. */
export function agentSections<T extends PanelPane>(rows: AgentRow<T>[]): { state: GroupState; title: string; rows: AgentRow<T>[] }[] {
  return SECTIONS.flatMap((s) => {
    const mine = rows.filter((r) => r.state === s.state);
    if (s.state === "esperando") mine.sort((a, b) => (a.since || Infinity) - (b.since || Infinity) || a.pane.pane_id - b.pane.pane_id);
    return mine.length ? [{ ...s, rows: mine }] : [];
  });
}

// --- contas e PC ------------------------------------------------------------------

/** "Lido há 5 min, às 18:20" (hora deste celular). */
export function readText(at: number | undefined, now: number): string {
  if (!at) return "";
  const d = new Date(at * 1000);
  const two = (n: number) => String(n).padStart(2, "0");
  const day = now - at > 86_400 ? ` de ${two(d.getDate())}/${two(d.getMonth() + 1)}` : "";
  return `Lido ${ageText(Math.round(at), Math.round(now))}, às ${two(d.getHours())}:${two(d.getMinutes())}${day}`;
}

/** O saldo que o provedor informou. Sem leitura, nunca um zero. */
export function balanceText(b: PanelBalance): string {
  const t = b.text?.trim();
  return t ? t[0].toUpperCase() + t.slice(1) : "Sem saldo informado";
}

/** "18,2 GB", "1,8 TB". */
export function sizeText(bytes: number): string {
  const gb = bytes / 1024 ** 3;
  const [n, unit] = gb >= 1000 ? [gb / 1024, "TB"] : [gb, "GB"];
  return `${n.toLocaleString("pt-BR", { minimumFractionDigits: 1, maximumFractionDigits: 1 })} ${unit}`;
}

/** "node 12,5%, claude 3,0%": os processos que mais pesam; "" = nada a mostrar. */
export function topProcsText(list: PanelProc[] | undefined, by: "cpu" | "mem"): string {
  const one = { minimumFractionDigits: 1, maximumFractionDigits: 1 };
  return (list ?? []).map((p) => `${p.name} ${by === "mem" ? sizeText(p.mem) : `${(p.cpu ?? 0).toLocaleString("pt-BR", one)}%`}`).join(", ");
}

/** Porcentagem inteira de 0 a 100; null = não dá para calcular. */
export function sharePct(used: number | undefined, total: number | undefined): number | null {
  if (used == null || !total) return null;
  return Math.round(Math.max(0, Math.min(1, used / total)) * 100);
}

// --- navegação --------------------------------------------------------------------
//
// Cada tela é uma entrada do histórico, para o voltar do aparelho e o da página darem no mesmo
// lugar: {pane} = terminal aberto; {panel} = Painel; {under} = a primeira entrada, quando o app
// abriu a página já num terminal e o Painel foi aberto por cima; {base} = o Painel é a primeira.

export interface PhonePlace {
  pane: number | null;
  panel: boolean;
}

interface Entry {
  pane?: unknown;
  panel?: unknown;
  under?: unknown;
  base?: unknown;
}

const entry = (state: unknown): Entry => (state && typeof state === "object" ? (state as Entry) : {});
const paneIn = (v: unknown) => (typeof v === "number" ? v : null);

/** A tela de uma entrada do histórico. */
export function placeOf(state: unknown): PhonePlace {
  const s = entry(state);
  if (s.panel === true) return { pane: null, panel: true };
  return { pane: paneIn(s.pane) ?? paneIn(s.under), panel: false };
}

/** A entrada de agora, antes de abrir o Painel por cima: guarda o terminal para o voltar. */
export function leavingFor(state: unknown, pane: number | null): object | null {
  if (pane == null) return null;
  return paneIn(entry(state).pane) != null ? { pane } : { under: pane };
}

/** O Painel é a primeira tela: não há para onde voltar no histórico. */
export const panelIsBase = (state: unknown) => entry(state).base === true;

/** O terminal foi aberto por uma tela da página (e não pelo app, na primeira entrada). */
export const paneWasPushed = (state: unknown) => paneIn(entry(state).pane) != null;
