// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/screenPrompt.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// Pedido de permissão/aprovação no fim da tela (Claude, Codex, Grok, Cursor).
const PROMPT_TAIL =
  /(?:do you want to (?:proceed|make|create|run|allow|edit|apply)|would you like to (?:run|proceed|apply|make)|\(y\/n\)|\[y\/n\]|\ballow (?:this|once|always)\b|\bapprove\b|\bpermission (?:to|required|request)\b|\b1\.\s*yes\b|press enter to (?:confirm|continue|select)|esc to cancel|yes, and don't ask again)/i;

/** A tela termina num pedido de permissão ou escolha que o agente espera. */
export function screenLooksLikePrompt(screen: string | undefined): boolean {
  if (!screen) return false;
  const tail = screen.length > 1600 ? screen.slice(-1600) : screen;
  return PROMPT_TAIL.test(tail);
}
