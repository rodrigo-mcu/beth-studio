// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/phoneOrder.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Ordem da lista de terminais do celular. Pura; compartilhada com o app
// nativo (bethstudio-mobile/src/shared).

import { waitingList, type AgentState } from "./agentState";

/** Agentes aguardando primeiro (o mais antigo no topo), depois o resto pelo título. */
export function orderPhonePanes<T extends { pane_id: number }>(panes: T[], agents: AgentState, label: (p: T) => string): T[] {
  const seen = new Set<number>();
  const unique: T[] = [];
  for (const p of panes) {
    if (seen.has(p.pane_id)) continue;
    seen.add(p.pane_id);
    unique.push(p);
  }
  const alive = new Set(unique.map((p) => p.pane_id));
  const rank = new Map(waitingList(agents, alive).map((a, i) => [a.pane, i]));
  return unique.sort((a, b) => {
    const aw = rank.has(a.pane_id) ? rank.get(a.pane_id)! : 1_000_000;
    const bw = rank.has(b.pane_id) ? rank.get(b.pane_id)! : 1_000_000;
    if (aw !== bw) return aw - bw;
    const byName = label(a).localeCompare(label(b), "pt");
    return byName || a.pane_id - b.pane_id;
  });
}
