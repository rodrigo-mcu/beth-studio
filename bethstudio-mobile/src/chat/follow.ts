// Acompanhar o fim da conversa, com a regra da página (followEnd, em src/shared/chatView.ts), para a lista
// invertida: nela o deslocamento 0 é o fim, e subir para ler aumenta o deslocamento. Puro.

import { followEnd, isNearBottom } from "@/shared/chatView";

export interface Follow {
  /** a pessoa está no fim: mensagem nova aparece sozinha */
  stick: boolean;
  /** longe do fim: mostra "Ir ao fim" */
  away: boolean;
  offset: number;
}

export const AT_END: Follow = { stick: true, away: false, offset: 0 };

/** Rolou para `y`. O mesmo objeto quando só o deslocamento mudou não serve: ele entra na próxima conta. */
export function onScroll(f: Follow, y: number): Follow {
  const offset = Math.max(0, y); // o elástico do iPhone passa do fim
  const near = isNearBottom(offset, 0, 0);
  const stick = followEnd(f.stick, near, f.offset - offset);
  return { stick, away: !stick && !near, offset };
}
