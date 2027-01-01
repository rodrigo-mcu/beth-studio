// Estado da lista nativa a partir dos eventos do WebSocket do PC (o mesmo /ws
// da página; veja bethstudio-web/frontend/src/lib/connection.ts). Só os
// eventos que a lista usa; o resto é ignorado. Puro e testado.

import { withAgentNames } from "@/shared/agentNames";
import { applyAgent, type AgentState } from "@/shared/agentState";
import type { PaneInfo } from "@/shared/paneInfo";

export interface ListState {
  /** null = a lista ainda não chegou */
  panes: PaneInfo[] | null;
  agents: AgentState;
  /** agente de cada terminal, pelo processo (evento pane_agents) */
  agentNames: Record<string, string>;
  admin: number[];
  /** nomes dados às abas no Studio (settings.pane_names ou /api/phone/names); null = ainda sem */
  names: Record<string, string> | null;
}

export const EMPTY_LIST: ListState = { panes: null, agents: {}, agentNames: {}, admin: [], names: null };

function isObj(v: unknown): v is Record<string, unknown> {
  return !!v && typeof v === "object" && !Array.isArray(v);
}

function stringMap(v: unknown): Record<string, string> | null {
  if (!isObj(v)) return null;
  const out: Record<string, string> = {};
  for (const [k, x] of Object.entries(v)) if (typeof x === "string") out[k] = x;
  return out;
}

function validPane(p: unknown): p is PaneInfo {
  return isObj(p) && typeof p.pane_id === "number" && Number.isFinite(p.pane_id);
}

export type ServerMessage = Record<string, unknown>;

/** Uma mensagem do PC já lida; null = lixo. */
export function parseServerMessage(raw: string): ServerMessage | null {
  try {
    const ev = JSON.parse(raw) as unknown;
    return isObj(ev) ? ev : null;
  } catch {
    return null;
  }
}

/** Aplica uma mensagem do PC. Devolve o mesmo objeto quando nada muda. */
export function applyServerMessage(state: ListState, raw: string, now: number): ListState {
  const ev = parseServerMessage(raw);
  return ev ? applyServerEvent(state, ev, now) : state;
}

export function applyServerEvent(state: ListState, ev: ServerMessage, now: number): ListState {
  switch (ev.ev) {
    case "list": {
      if (!Array.isArray(ev.panes)) return state;
      const panes = ev.panes.filter(validPane).map((p) => ({ ...p, title: typeof p.title === "string" ? p.title : "", cwd: typeof p.cwd === "string" ? p.cwd : "" }));
      return { ...state, panes: withAgentNames(panes, state.agentNames, state.admin) };
    }
    case "pane_agents": {
      const agentNames = stringMap(ev.agents) ?? {};
      const admin = Array.isArray(ev.admin) ? ev.admin.filter((n): n is number => typeof n === "number") : [];
      return { ...state, agentNames, admin, panes: withAgentNames(state.panes, agentNames, admin) };
    }
    case "agent": {
      if (typeof ev.pane_id !== "number" || typeof ev.waiting !== "boolean") return state;
      const agents = applyAgent(
        state.agents,
        { ev: "agent", pane_id: ev.pane_id, waiting: ev.waiting, reason: typeof ev.reason === "string" ? ev.reason : "", detail: typeof ev.detail === "string" ? ev.detail : undefined },
        now,
      );
      return agents === state.agents ? state : { ...state, agents };
    }
    case "pane_gone": {
      if (typeof ev.pane_id !== "number") return state;
      const id = ev.pane_id;
      return {
        ...state,
        panes: state.panes ? state.panes.filter((p) => p.pane_id !== id) : null,
        agents: applyAgent(state.agents, { ev: "agent", pane_id: id, waiting: false, reason: "gone" }, now),
      };
    }
    case "settings": {
      const names = stringMap(ev.pane_names);
      return names ? { ...state, names } : state;
    }
    default:
      return state;
  }
}

/** Socket novo: o PC reenvia o estado dos agentes logo depois de conectar (a lista fica até chegar a nova). */
export function onSocketOpen(state: ListState): ListState {
  return { ...state, agents: {} };
}
