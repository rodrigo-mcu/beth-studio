// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/composeText.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// O texto que sai do campo de mensagem: limpeza, aviso de ditado, texto longo e ditado. Puras.

export const LONG_PASTE_WORDS = 100;
export const LONG_PASTE_CHARS = 1000;
export const wordCount = (s: string) => (s.trim() ? s.trim().split(/\s+/).length : 0);
export const isLongPaste = (msg: string) => msg.length > LONG_PASTE_CHARS || wordCount(msg) > LONG_PASTE_WORDS;

/**
 * Texto que vai para o agente: prefixo "ditado por voz" (se ligado) numa
 * linha, depois o texto. Colado com `paste` (bracketed): a quebra de linha
 * nao vira Enter no agente, e NUNCA ha' Enter no fim — o usuario revisa no
 * proprio agente e aperta Enter.
 */
export function composeMessage(prefixEnabled: boolean, prefix: string, text: string): string {
  const body = sanitizePaste(text);
  const p = sanitizePaste(prefix);
  return prefixEnabled && p ? `${p}\n${body}` : body;
}

/** Sem \r, sem quebra/espaco no fim (nada de Enter final). */
export function sanitizePaste(s: string): string {
  return s.replace(/\r\n?/g, "\n").replace(/[\s ]+$/u, "").replace(/^\n+/, "");
}

/** Texto que vai ao terminal. null = nada para enviar. O Enter vai à parte. */
export function phonePaste(text: string): string | null {
  const paste = sanitizePaste(text);
  return paste.trim() ? paste : null;
}

/** Junta um ditado novo ao texto que já está no campo. */
export function appendDictation(current: string, next: string): string {
  const a = current.replace(/\s+$/u, "");
  const b = next.trim();
  if (!a) return b;
  if (!b) return a;
  return `${a} ${b}`;
}
