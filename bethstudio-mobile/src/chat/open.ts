// A tela nativa serve para este terminal? Quem decide é a primeira resposta do PC; sem conversa legível
// (shell comum, agente sem conversa), a tela passa para a página. Puro.

import { paneReadsChat } from "@/phone/rows";
import type { PaneInfo } from "@/shared/paneInfo";

/** Estados em que não há conversa para mostrar. "erro" e "limite" passam sozinhos e ficam na tela nativa. */
const NO_CHAT = new Set(["sem_sessao", "sem_arquivo", "sem_terminal", "sessao_trocada", "sessao_ambigua", "wsl_parada"]);

export type OpenDecision = "wait" | "native" | "page" | "gone";

export function openDecision(s: {
  /** a lista de terminais já chegou */
  listed: boolean;
  /** o PC já disse qual agente roda em cada terminal */
  agentsKnown: boolean;
  pane: PaneInfo | null;
  /** já veio uma resposta sobre a conversa */
  answered: boolean;
  state: string;
}): OpenDecision {
  if (s.listed && !s.pane) return "gone";
  if (s.agentsKnown && s.pane && (!s.pane.agent_name || !paneReadsChat(s.pane))) return "page";
  if (!s.answered) return "wait";
  if (s.state === "ok") return "native";
  return NO_CHAT.has(s.state) ? "page" : "wait";
}
