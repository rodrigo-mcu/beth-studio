// GERADO por `npm run sync:shared` a partir de bethstudio-web/frontend/src/shared/pcInput.ts.
// Não edite aqui: mude a fonte (a página do celular usa o mesmo código) e rode o sync.

// A caixa de entrada do Claude Code no PC, vista do celular (claude_input.go):
// a sugestão esmaecida ou o rascunho que já está lá, para enviar com um toque.
// Puro: usado pela página do celular e pelo chat nativo do app.

export type PcInputKind = "suggestion" | "draft" | "empty";

export interface PcInput {
  kind: PcInputKind;
  text: string;
}

export interface ClaudeInputEvent {
  ev: "claude_input";
  pane_id: number;
  kind: PcInputKind;
  text: string;
}

/** O que mostrar acima do campo (null = nada). Some quando o celular já tem esse texto no campo. */
export function pcInputOffer(input: PcInput | null | undefined, phoneText = ""): PcInput | null {
  if (!input || input.kind === "empty") return null;
  const text = input.text.trim();
  if (!text) return null;
  if (phoneText.trim() === text) return null;
  return { kind: input.kind, text };
}

/** Rótulo da linha. */
export function pcInputLabel(kind: PcInputKind): string {
  return kind === "draft" ? "Na caixa do PC" : "Sugestão";
}

/** Texto longo: a linha mostra o começo; "mais" abre o resto. */
export const PC_INPUT_PREVIEW = 140;

export function pcInputPreview(text: string, open: boolean, max = PC_INPUT_PREVIEW): { text: string; cut: boolean } {
  const one = open ? text : text.replace(/\s*\n\s*/g, " ⏎ ");
  const chars = Array.from(one);
  if (open || chars.length <= max) return { text: one, cut: false };
  return { text: chars.slice(0, max).join("").trimEnd() + "…", cut: true };
}

/**
 * Teclas que apagam a caixa do Claude Code inteira, com o cursor em qualquer linha:
 * Ctrl+E Ctrl+U apaga a linha; Delete junta a de baixo, Backspace a de cima.
 * Medido num Claude Code de verdade (rascunho de 3 linhas, cursor no meio).
 * Sem Esc nem Ctrl+C: com o agente trabalhando, eles interrompem o turno.
 */
export function clearPcInputKeys(text: string): string {
  const lines = Math.max(1, text.split("\n").length);
  const line = "\x05\x15";
  return (line + "\x1b[3~").repeat(lines) + (line + "\x7f").repeat(lines) + line;
}
