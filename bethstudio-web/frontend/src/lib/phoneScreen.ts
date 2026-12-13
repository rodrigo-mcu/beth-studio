// Tela do celular no Beth Studio: texto legível da tela do terminal,
// ordem da lista e o que Enviar manda (colar + Enter).

import { sanitizePaste } from "./voice.ts";

const ansiRe =
  /\x1b\[[0-9;:?<=>!]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[()*+][0-9A-Za-z]|\x1b[@-Z\\-_=>78]/g;

/** Tira cores ANSI e espaços no fim de cada linha. O texto da ponte vem com SGR. */
export function plainScreen(sgr: string): string {
  const s = sgr.replace(ansiRe, "");
  const rows = s.replace(/\r\n/g, "\n").split("\n");
  const trimmed = rows.map((r) => r.replace(/[ \t\r]+$/g, ""));
  let n = trimmed.length;
  while (n > 0 && trimmed[n - 1] === "") n--;
  return trimmed.slice(0, n).join("\n");
}

// Ordem da lista (orderPhonePanes) fica em src/shared: o app nativo usa a mesma.
export { orderPhonePanes } from "../shared/phoneOrder.ts";

/** Texto que vai ao terminal. null = nada para enviar. O Enter vai à parte. */
export function phonePaste(text: string): string | null {
  const paste = sanitizePaste(text);
  return paste.trim() ? paste : null;
}

/**
 * Novo offset depois de um gesto. deltaLines > 0 vai para o histórico
 * (offset maior); deltaLines < 0 volta ao vivo.
 */
export function nextScrollOffset(current: number, deltaLines: number, scrollback: number): number {
  const max = scrollback > 0 ? scrollback : 0;
  return Math.max(0, Math.min(max, Math.round(current + deltaLines)));
}
