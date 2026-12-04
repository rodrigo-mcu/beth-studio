// Mensagens longas dobram em ~12 linhas, com degradê e "Ver mais / Ver menos".
export const FOLD_LINES = 12;
/** Pré-filtro barato (antes de medir no DOM): só texto que pode passar das linhas. */
const FOLD_CHARS = FOLD_LINES * 60;

export function mayFold(text: string | undefined): boolean {
  const t = text ?? "";
  if (t.length > FOLD_CHARS) return true;
  let n = 1;
  for (let i = 0; i < t.length; i++) if (t.charCodeAt(i) === 10 && ++n > FOLD_LINES) return true;
  return false;
}

/** Depois de medir: a altura cheia passa do limite de linhas (com folga de meia linha, para não dobrar por um pouco)? */
export function overflowsFold(contentHeight: number, lineHeight: number, lines = FOLD_LINES): boolean {
  return contentHeight > (lines + 0.5) * lineHeight;
}

export function foldLabel(expanded: boolean): string {
  return expanded ? "Ver menos" : "Ver mais";
}
