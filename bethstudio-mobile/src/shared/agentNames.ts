// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/agentNames.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Nome e cor da etiqueta do agente de cada terminal (agent_ident.go).

import type { PaneInfo } from "./paneInfo";

export interface AgentLabel {
  label: string;
  /** cor de fundo da etiqueta (texto branco) */
  color: string;
}

export const AGENT_LABELS: Record<string, AgentLabel> = {
  claude: { label: "Claude", color: "#c96442" },
  codex: { label: "Codex", color: "#10a37f" },
  opencode: { label: "OpenCode", color: "#4b5563" },
  cursor: { label: "Cursor", color: "#2563eb" },
  grok: { label: "Grok", color: "#111827" },
  gemini: { label: "Gemini", color: "#7c3aed" },
  muse: { label: "Muse", color: "#6d28d9" },
};

export function agentLabel(name: string | undefined): AgentLabel | null {
  return (name && AGENT_LABELS[name]) || null;
}

/** Junta o agente de cada terminal na lista (o evento pane_agents vem à parte). */
export function withAgentNames(panes: PaneInfo[] | null, agents: Record<string, string>, admin: number[] = []): PaneInfo[] | null {
  if (!panes) return panes;
  let changed = false;
  const out = panes.map((p) => {
    const a = agents[String(p.pane_id)];
    const adm = admin.includes(p.pane_id) || undefined;
    if (p.agent_name === a && p.admin === adm) return p;
    changed = true;
    return { ...p, agent_name: a, admin: adm };
  });
  return changed ? out : panes;
}
