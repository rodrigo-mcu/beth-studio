// Sugestão de nome da aba pelo nome da sessão do agente (Claude, Codex,
// Cursor) que roda nos terminais dela. O nome vem do pane_usage
// (agent_title.go). Só sugere: a aba muda de nome só com um clique.
// Testado em tests/tabSessionName.test.ts.

import { agentTitle, type PaneUsage } from "./paneUsage.ts";

export interface SessionNameSuggestion {
  pane: number;
  /** "Claude", "Codex", "Cursor" */
  agent: string;
  title: string;
  /** "user" = a pessoa deu o nome no agente (/rename); "ai" = o agente deu */
  source: "user" | "ai";
}

const norm = (s: string) => s.trim().replace(/\s+/g, " ").toLowerCase();

/**
 * Os nomes de sessão dos agentes da aba, o do terminal em foco primeiro, sem
 * repetir e sem o nome que a aba já tem. Vazio quando nenhum agente tem nome.
 */
export function sessionNameSuggestions(
  panes: number[],
  focused: number | null | undefined,
  usage: (pane: number) => PaneUsage | undefined,
  current: string,
  max = 3,
): SessionNameSuggestion[] {
  const order = focused != null && panes.includes(focused) ? [focused, ...panes.filter((p) => p !== focused)] : panes;
  const seen = new Set<string>([norm(current)]);
  const out: SessionNameSuggestion[] = [];
  for (const pane of order) {
    const a = usage(pane)?.agent;
    const title = a?.title?.trim().replace(/\s+/g, " ");
    if (!a || !title) continue;
    const k = norm(title);
    if (seen.has(k)) continue;
    seen.add(k);
    out.push({ pane, agent: agentTitle(a.agent), title: title.slice(0, 60), source: a.title_source === "user" ? "user" : "ai" });
    if (out.length >= max) break;
  }
  return out;
}

/** Texto do item de menu: "Usar nome da sessão do Claude (BETH-STUDIO)". */
export function sessionNameLabel(s: SessionNameSuggestion): string {
  return `Usar nome da sessão do ${s.agent} (${s.title})`;
}
