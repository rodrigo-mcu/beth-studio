// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/permission.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Pedido de permissão do agente (agent_permission.go): o que o cartão mostra e os prazos. Puras.
import type { AgentMenu, AgentMenuOption } from "./agentMenu";

/** Um cartão novo não aceita clique antes disto: o segundo toque de um clique duplo cai nele. */
export const PERM_ARM_MS = 600;
/** Quanto o motivo de uma resposta que não valeu fica na tela depois que o pedido some. */
export const PERM_NOTE_MS = 9000;
export const AFTER_SENT_MS = 2500;

export type PermissionKind = "allow" | "deny" | "option";

export interface PermissionView {
  id: string;
  /** "Do you want to proceed?" */
  question: string;
  /** "Bash command" */
  tool: string;
  /** o que será permitido, como está na tela do agente */
  body: string;
  /** as outras opções, com o texto do agente ("Yes, and don't ask again…") */
  others: AgentMenuOption[];
  answered: boolean;
}

/** O cartão, ou null quando o pedido não foi reconhecido com segurança (só o aviso, sem botões). */
export function permissionView(menu: AgentMenu | null | undefined): PermissionView | null {
  const p = menu?.perm;
  if (!menu || menu.kind !== "permission" || !menu.id || !p?.safe || !p.body?.length || !menu.options[p.allow]) return null;
  return {
    id: menu.id,
    question: menu.question || menu.title,
    tool: p.tool || menu.title,
    body: p.body.join("\n"),
    others: menu.options.filter((_, i) => i !== p.allow && i !== p.deny),
    answered: !!menu.answered,
  };
}

export const optionText = (o: AgentMenuOption) => (o.detail ? `${o.label} ${o.detail}` : o.label);
