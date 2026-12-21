// Clique no ícone do Claude na aba: dá à sessão do Claude o nome da aba
// (/rename, digitado pelo Studio só com o Claude parado e a caixa vazia;
// session_names.go). Só vale na aba ativa: na inativa, o clique é o da aba
// (trocar de aba). Testado em tests/sessionRename.test.ts.

import type { Connection } from "./connection";
import type { PaneUsage } from "./paneUsage.ts";

export interface RenameResult {
  ok: boolean;
  busy?: boolean;
  error?: string;
  name?: string;
}

/** Sem o símbolo de atividade que o Claude põe no título ("✳ ", "◐ "). */
export function cleanSessionName(s: string): string {
  let out = s.replace(/[\u0000-\u001f\u007f]/g, " ").replace(/\s+/g, " ").trim();
  while (out && !/^[\p{L}\p{N}"'([{<#@_.\-/]/u.test(out)) out = out.slice([...out][0].length).trim();
  return [...out].slice(0, 60).join("").trim();
}

/**
 * O nome a dar à sessão: o nome da aba (dado pela pessoa), senão o do terminal,
 * senão o nome que a sessão perdeu, senão o que a aba mostra.
 */
export function sessionNameForTab(tabName: string | undefined, paneName: string | undefined, lostName: string | undefined, label: string): string {
  for (const n of [tabName, paneName, lostName, label]) {
    const c = cleanSessionName(n ?? "");
    if (c) return c;
  }
  return "";
}

/**
 * O ícone do Claude só é clicável (renomeia a sessão) na aba ativa. Na aba
 * inativa, o clique passa para a aba e só troca de aba — clicar no ícone ao
 * trocar de aba não pode renomear nem engolir o clique.
 */
export function claudeIconClickable(active: boolean, tool: string | undefined, hasHandler: boolean): boolean {
  return active && tool === "claude" && hasHandler;
}

/** O terminal da aba com Claude: o em foco primeiro. */
export function claudePaneOfTab(panes: number[], focused: number | null | undefined, usage: (pane: number) => PaneUsage | undefined): number | null {
  const order = focused != null && panes.includes(focused) ? [focused, ...panes.filter((p) => p !== focused)] : panes;
  return order.find((p) => usage(p)?.agent?.agent === "claude") ?? null;
}

export const RENAME_TIP = "Clique para dar à sessão do Claude o nome desta aba";

/** Dica do ícone; avisa quando a sessão perdeu o nome (cópia para outra conta). */
export function renameTooltip(lostName?: string): string {
  return lostName ? `${RENAME_TIP}\nA sessão perdeu o nome "${lostName}" (cópia para outra conta).` : RENAME_TIP;
}

/** O aviso curto depois do clique. */
export function renameNotice(r: RenameResult): string {
  if (r.ok) return `Sessão do Claude renomeada para "${r.name ?? ""}"`;
  if (r.busy) return "O Claude está ocupado — tente quando ele parar";
  return r.error || "Não foi possível renomear a sessão";
}

export function renameAgentSession(conn: Connection, pane: number, name: string) {
  return conn.api<RenameResult>("/api/pane/agent-rename", { pane_id: pane, name });
}
