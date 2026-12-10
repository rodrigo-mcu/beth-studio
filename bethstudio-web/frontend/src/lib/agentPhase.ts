// Avisos de fase que o gancho gravou (agent_phase.go). A janela busca a lista
// e as funções da fila e da barra leem daqui. Vazio = vale a tela.

import type { HookPhase } from "./agents.ts";

let hooks: Record<number, HookPhase> = {};

export function noteAgentHooks(raw: Record<string, HookPhase> | null | undefined): boolean {
  const next: Record<number, HookPhase> = {};
  for (const [k, v] of Object.entries(raw ?? {})) {
    const pane = Number(k);
    if (!Number.isInteger(pane) || pane < 0 || !v) continue;
    if (v.phase !== "running" && v.phase !== "waiting" && v.phase !== "ready") continue;
    if (typeof v.at !== "number") continue;
    next[pane] = { phase: v.phase, at: v.at };
  }
  const same = JSON.stringify(next) === JSON.stringify(hooks);
  hooks = next;
  return !same;
}

export function agentHookFor(pane: number): HookPhase | undefined {
  return hooks[pane];
}
