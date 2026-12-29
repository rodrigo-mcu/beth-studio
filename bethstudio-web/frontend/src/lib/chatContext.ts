// Contexto do agente no rodapé do chat: tokens da última resposta do assistente (lidos do campo usage
// do transcrito: só contagens), modelo e, só quando a janela é conhecida, a porcentagem.
// Sem custo: o transcrito carregado é parcial e uma soma enganaria.

export interface ChatUsage {
  tokens: number;
  output?: number;
  model?: string;
  /** a janela do modelo, quando o próprio agente a informa (Codex) */
  limit?: number;
}

export type ContextWindow = "auto" | "200k" | "1m";
export const CONTEXT_WINDOW_LABEL: Record<ContextWindow, string> = { auto: "Automática", "200k": "200 mil", "1m": "1 milhão" };
export function parseContextWindow(v: string | null | undefined): ContextWindow {
  return v === "200k" || v === "1m" ? v : "auto";
}

/** "138 mil", "1,2 milhão"; abaixo de mil, o número. */
export function formatTokens(n: number): string {
  if (!Number.isFinite(n) || n < 0) return "0";
  if (n < 1000) return String(Math.round(n));
  if (n < 1_000_000) return `${Math.round(n / 1000)} mil`;
  const m = Math.round(n / 100_000) / 10;
  return `${String(m).replace(".", ",")} ${m === 1 ? "milhão" : "milhões"}`;
}

const FAMILY = /(opus|sonnet|haiku)/i;

/** Modelo conhecido (família Claude)? Só então a janela automática é suposta. */
export function knownModel(model: string | undefined): boolean {
  return !!model && /^claude/i.test(model) && FAMILY.test(model);
}

/** "claude-sonnet-5-5" -> "Sonnet 5.5"; "claude-3-5-sonnet-20241022" -> "Sonnet 3.5"; desconhecido: o nome como veio. */
export function modelLabel(model: string | undefined): string {
  if (!model) return "";
  const cap = (s: string) => s[0].toUpperCase() + s.slice(1).toLowerCase();
  let m = /^claude-(opus|sonnet|haiku)-(\d+)(?:-(\d{1,2}))?(?:-\d{8})?(?:\[.*\])?$/i.exec(model);
  if (m) return `${cap(m[1])} ${m[2]}${m[3] ? "." + m[3] : ""}`;
  m = /^claude-(\d+)(?:-(\d{1,2}))?-(opus|sonnet|haiku)(?:-\d{8})?$/i.exec(model);
  if (m) return `${cap(m[3])} ${m[1]}${m[2] ? "." + m[2] : ""}`;
  return model;
}

/** `provider`: o contexto configurado no Claude Studio, usado na automática. Tamanho da janela em tokens, ou null quando não dá para saber. Automática: família conhecida = 200 mil (1 milhão se já passou disso). */
export function windowSize(setting: ContextWindow, tokens: number, model: string | undefined, provider = 0): number | null {
  if (setting === "200k") return tokens > 200_000 ? 1_000_000 : 200_000;
  if (setting === "1m") return 1_000_000;
  if (provider > 0) return provider;
  if (!knownModel(model)) return null;
  return tokens > 200_000 ? 1_000_000 : 200_000;
}

export function contextPercent(tokens: number, win: number | null): number | null {
  if (!win || win <= 0) return null;
  return Math.min(100, Math.max(0, Math.round((tokens / win) * 100)));
}

/** A linha do rodapé; vazia sem dados. `guess` false (Codex, OpenCode): a % só sai da janela que o agente informou. */
export function contextLine(u: ChatUsage | null | undefined, setting: ContextWindow, provider = 0, guess = true): string {
  if (!u || !(u.tokens > 0)) return "";
  const pct = contextPercent(u.tokens, u.limit || (guess ? windowSize(setting, u.tokens, u.model, provider) : null));
  const base = `contexto ${formatTokens(u.tokens)} tokens${pct === null ? "" : ` (${pct}%)`}`;
  const name = modelLabel(u.model);
  return name ? `${base} · ${name}` : base;
}
