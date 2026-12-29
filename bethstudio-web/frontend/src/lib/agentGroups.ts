// "Grupos de agentes" (agent_groups_api.go). Testado em tests/agentGroups.test.ts.

import type { Connection } from "./connection";
import { limitError } from "./limitStopped.ts";

export type AgentState = "fechado" | "abrindo" | "falhou" | "hibernado" | "trabalhando" | "esperando" | "parado" | "aberto";

export interface GroupMember {
  id: string;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** id do agente que coordena este */
  coordinator?: string;
  state: AgentState;
  /** o que está sendo feito, ou por que não abriu */
  note?: string;
  /** falhou só pelo tamanho da conversa: "Abrir mesmo assim" */
  can_force?: boolean;
  /** -1 = sem terminal */
  pane: number;
}

export interface AgentGroup {
  id: string;
  name: string;
  members: GroupMember[];
  /** "Ponte só dentro deste grupo" (ponte_grupos.go) */
  bridge_only?: boolean;
  /** quem de fora a pessoa liberou para falar com o grupo */
  guests?: GroupGuest[];
}

export interface GroupGuest {
  id: string;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** -1 = fechado */
  pane: number;
  /** o grupo dele também é fechado e não liberou ninguém deste: ainda não se falam */
  other?: string;
}

/** Um agente aberto que pode entrar num grupo. */
export interface OpenAgent {
  pane: number;
  name: string;
  side: string;
  distro?: string;
  cwd: string;
  /** id do grupo em que já está */
  group?: string;
}

type Api = Pick<Connection, "api">;
type Answer = { ok: boolean; error?: string };

export const groupsError = limitError; // 404 = o Studio em execução ainda não tem a rota

export const fetchGroups = async (conn: Api): Promise<AgentGroup[]> => (await conn.api<{ groups: AgentGroup[] }>("/api/agent-groups")).groups;
export const fetchOpenAgents = async (conn: Api): Promise<OpenAgent[]> => (await conn.api<{ open: OpenAgent[] }>("/api/agent-groups?abertos=1")).open;

export type GroupAction = "criar" | "renomear" | "apagar" | "adicionar" | "remover" | "coordenador" | "abrir" | "ponte" | "liberar" | "bloquear";

export interface GroupRequest {
  group?: string;
  name?: string;
  panes?: number[];
  member?: string;
  members?: string[];
  coordinator?: string;
  force?: boolean;
  on?: boolean;
}

export async function groupAction(conn: Api, action: GroupAction, body: GroupRequest): Promise<void> {
  const r = await conn.api<Answer>(`/api/agent-groups/${action}`, body);
  if (!r.ok) throw new Error(r.error || "Não deu certo.");
}

/** Agente que "Abrir grupo" vai abrir. */
export const canOpen = (m: GroupMember) => m.state === "fechado" || m.state === "falhou";

/** Agentes abertos que ainda dá para liberar: nem do grupo, nem já liberados. */
export const guestChoices = (g: AgentGroup, open: OpenAgent[]) => open.filter((a) => a.group !== g.id && !g.guests?.some((x) => x.pane === a.pane));

/** A marca no cartão ("" = ponte aberta, o normal). */
export function bridgeMark(g: AgentGroup): string {
  if (!g.bridge_only) return "";
  const n = g.guests?.length ?? 0;
  return n ? `Ponte só no grupo, mais ${n} de fora` : "Ponte só no grupo";
}

export const agentsText = (n: number) => (n === 1 ? "1 agente" : `${n} agentes`);

export type StateTone = "ok" | "warn" | "err" | "busy" | "quiet" | "off";

const STATES: Record<AgentState, { one: string; many: string; tone: StateTone }> = {
  trabalhando: { one: "trabalhando", many: "trabalhando", tone: "ok" },
  esperando: { one: "esperando você", many: "esperando você", tone: "warn" },
  abrindo: { one: "abrindo", many: "abrindo", tone: "busy" },
  parado: { one: "parado", many: "parados", tone: "quiet" },
  aberto: { one: "aberto", many: "abertos", tone: "quiet" },
  hibernado: { one: "hibernado", many: "hibernados", tone: "quiet" },
  falhou: { one: "não abriu", many: "não abriram", tone: "err" },
  fechado: { one: "fechado", many: "fechados", tone: "off" },
};

export const stateText = (s: AgentState) => STATES[s]?.one ?? s;
export const stateTone = (s: AgentState): StateTone => STATES[s]?.tone ?? "quiet";

/** "2 trabalhando", "1 fechado"… só os que existem, na ordem de importância. */
export function groupCounts(g: AgentGroup): { state: AgentState; text: string }[] {
  return (Object.keys(STATES) as AgentState[]).flatMap((state) => {
    const n = g.members.filter((m) => m.state === state).length;
    return n ? [{ state, text: `${n} ${n === 1 ? STATES[state].one : STATES[state].many}` }] : [];
  });
}

export interface GroupSummary {
  /** quantos "Abrir grupo" vai abrir */
  closed: number;
  allClosed: boolean;
  opening: boolean;
  waiting: boolean;
  callout: string;
}

export function groupSummary(g: AgentGroup): GroupSummary {
  const n = g.members.length;
  const closed = g.members.filter(canOpen).length;
  const opening = g.members.filter((m) => m.state === "abrindo").length;
  const waiting = g.members.filter((m) => m.state === "esperando");
  const failed = g.members.filter((m) => m.state === "falhou").length;
  const allClosed = n > 0 && closed === n;
  let callout = "";
  if (opening) callout = `Abrindo ${agentsText(opening)}, alguns por vez.`;
  else if (failed) callout = failed === 1 ? "1 agente não abriu. O motivo está ao lado dele." : `${failed} agentes não abriram. O motivo está ao lado de cada um.`;
  else if (waiting.length) callout = waiting.length === 1 ? `${waiting[0].name} espera sua resposta.` : `${waiting.length} agentes esperam sua resposta.`;
  else if (allClosed) callout = n === 1 ? "“Abrir grupo” retoma a conversa de onde parou." : `“Abrir grupo” retoma as ${n} conversas de onde pararam.`;
  return { closed, allClosed, opening: opening > 0, waiting: waiting.length > 0, callout };
}

/** Quem pode coordenar este agente: todos, menos ele e quem está abaixo dele. */
export function coordinatorChoices(g: AgentGroup, member: string): GroupMember[] {
  const byId = new Map(g.members.map((m) => [m.id, m]));
  const below = (id: string) => {
    const seen = new Set<string>();
    for (let at: string | undefined = id; at && !seen.has(at); at = byId.get(at)?.coordinator) {
      if (at === member) return true;
      seen.add(at);
    }
    return false;
  };
  return g.members.filter((m) => !below(m.id));
}

export interface TreeNode {
  id: string;
  x: number;
  y: number;
  parent?: { x: number; y: number };
}

/** O desenho pequeno de quem coordena quem (posições de 0 a 1); vazio se ninguém coordena. */
export function groupTree(g: AgentGroup): TreeNode[] {
  const byId = new Map(g.members.map((m) => [m.id, m]));
  if (!g.members.some((m) => m.coordinator && byId.has(m.coordinator))) return [];
  const depth = (m: GroupMember) => {
    let d = 0;
    for (let at = m.coordinator; at && byId.has(at) && d < g.members.length; at = byId.get(at)?.coordinator) d++;
    return d;
  };
  const rows: GroupMember[][] = [];
  for (const m of g.members) (rows[depth(m)] ??= []).push(m);
  const pos = new Map<string, { x: number; y: number }>();
  const levels = Array.from(rows, (r) => r ?? []);
  levels.forEach((row, d) => row.forEach((m, i) => pos.set(m.id, { x: (i + 1) / (row.length + 1), y: levels.length === 1 ? 0.5 : d / (levels.length - 1) })));
  return g.members.map((m) => ({ id: m.id, ...pos.get(m.id)!, parent: m.coordinator ? pos.get(m.coordinator) : undefined }));
}

/** De quanto em quanto tempo a tela se atualiza (só enquanto está aberta). */
export const pollEvery = (groups: AgentGroup[] | null) => (groups?.some((g) => g.members.some((m) => m.state === "abrindo")) ? 1500 : 5000);
