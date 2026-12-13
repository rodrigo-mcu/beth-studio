// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/agentState.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// "Agente aguardando" (patch 0175): quem espera a pessoa e desde quando.
// Puro e sem import; compartilhado com o app nativo (bethstudio-mobile/src/shared).

export interface AgentEvent {
  ev: "agent";
  pane_id: number;
  waiting: boolean;
  reason: string; // bell | toast | user_var | input | dismissed
  detail?: string;
}

export interface AgentInfo {
  pane: number;
  reason: string;
  detail: string;
  since: number;
}

export type AgentState = Record<number, AgentInfo>;

/** Aplica um evento: waiting:true marca (mantendo o "desde"), false limpa. */
export function applyAgent(state: AgentState, ev: AgentEvent, now = Date.now()): AgentState {
  if (ev.waiting) {
    const prev = state[ev.pane_id];
    return { ...state, [ev.pane_id]: { pane: ev.pane_id, reason: ev.reason, detail: ev.detail ?? "", since: prev?.since ?? now } };
  }
  if (!(ev.pane_id in state)) return state;
  const next = { ...state };
  delete next[ev.pane_id];
  return next;
}

/** Panes aguardando que ainda existem no host, o mais antigo primeiro. */
export function waitingList(state: AgentState, alive?: Set<number>): AgentInfo[] {
  return Object.values(state)
    .filter((a) => !alive || alive.has(a.pane))
    .sort((a, b) => a.since - b.since || a.pane - b.pane);
}
