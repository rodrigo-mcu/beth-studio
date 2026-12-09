// "Agente parou por limite de cota": reconhece na tela do terminal a mensagem
// que o Claude Code / Codex mostram quando a cota de uso acaba, e decide
// quando avisar (uma vez por episódio). Funções puras, testadas em
// tests/quotaStop.test.ts. Só avisa; não troca de conta nem contorna limite.

export interface QuotaStop {
  /** Trecho que casou (para diagnóstico). */
  matched: string;
  /** Quando volta, como o agente escreveu ("3pm", "15:00", "2 hours"). */
  resetsAt?: string;
}

// Só as últimas linhas não vazias: a mensagem fica logo acima da caixa de
// entrada. Texto antigo (um limite de horas atrás) não conta.
const TAIL_LINES = 20;

const STOP_PATTERNS: RegExp[] = [
  // Claude Code
  /\b(?:claude\s+)?usage\s+limit\s+(?:reached|exceeded|hit)\b/i,
  /\b(?:5-hour|five-hour|weekly|session|opus|sonnet)\s+limit\s+reached\b/i,
  /\blimit\s+reached\s*[∙·•|-]\s*resets?\b/i,
  // Claude Code ("You've hit your limit") e Codex ("You've hit your usage limit")
  /\byou(?:'|’)ve\s+hit\s+your\s+(?:usage\s+)?limit\b/i,
  // Genéricas, só com "atingido/excedido" (prosa que cita "rate limit" não conta)
  /\brate[ _-]?limit\s+(?:reached|exceeded|hit)\b/i,
  /\bquota\s+exceeded\b/i,
  /\bexceeded\s+your\s+(?:current\s+)?quota\b/i,
];

// Identificadores de erro de API vêm entre aspas no JSON ("rate_limit_error"):
// valem só numa linha de erro de API (com "API Error" ou o status 429).
const API_ERROR_ID = /\b(?:rate_limit_error|insufficient_quota)\b/i;
const API_ERROR_LINE = /\bAPI\s+Error\b|\b429\b/i;

// Linha de diff ("+ x", "  12 - x", "│ 12 + x", "@@ ...").
const DIFF_LINE = /^\s*(?:[│|]\s*)?(?:\d+\s+)?[+-](?:\s|$)|^\s*@@/;
const QUOTE_BEFORE = /["'`“‘«]\s*$/;

const RESET_PATTERNS: RegExp[] = [
  /\bresets?\s+(?:at\s+)?(.+?)\s*(?:[.;]\s|[.;]?\s*$|[∙·•|])/i,
  /\btry\s+again\s+(?:at|in|after)\s+(.+?)\s*(?:[.;]\s|[.;]?\s*$|[∙·•|])/i,
];

function resetFrom(line: string): string | undefined {
  for (const re of RESET_PATTERNS) {
    const m = re.exec(line);
    const v = m?.[1]?.trim();
    if (v) return v.length > 60 ? v.slice(0, 60) + "…" : v;
  }
  return undefined;
}

/** Mensagem de limite de cota no final da tela, ou null. */
export function detectQuotaStop(screen: string | undefined): QuotaStop | null {
  if (!screen) return null;
  const tail = screen.length > 6000 ? screen.slice(-6000) : screen;
  const lines = tail.split("\n").filter((l) => l.trim() !== "").slice(-TAIL_LINES);
  for (let i = lines.length - 1; i >= 0; i--) {
    const line = lines[i];
    if (DIFF_LINE.test(line)) continue;
    for (const re of STOP_PATTERNS) {
      const m = re.exec(line);
      if (!m) continue;
      if (QUOTE_BEFORE.test(line.slice(0, m.index))) continue; // frase citada
      return { matched: m[0], resetsAt: resetFrom(line.slice(m.index)) };
    }
    const api = API_ERROR_ID.exec(line);
    if (api && API_ERROR_LINE.test(line)) return { matched: api[0], resetsAt: resetFrom(line) };
  }
  return null;
}

export interface QuotaObs {
  pane: number;
  stop: QuotaStop | null;
  /** O agente está trabalhando (título/tela). */
  working: boolean;
}

/**
 * Um passo da deduplicação. `alerted` = panes já avisados neste episódio. Avisa
 * quando um pane parado mostra o limite e ainda não foi avisado; rearma quando
 * o agente volta a trabalhar. Panes que não vieram em `obs` saem do conjunto.
 */
export function quotaStopStep(alerted: Set<number>, obs: QuotaObs[]): { alerts: { pane: number; stop: QuotaStop }[]; alerted: Set<number> } {
  const next = new Set<number>();
  const alerts: { pane: number; stop: QuotaStop }[] = [];
  for (const o of obs) {
    if (o.working) continue;
    if (alerted.has(o.pane)) {
      next.add(o.pane);
      continue;
    }
    if (o.stop) {
      alerts.push({ pane: o.pane, stop: o.stop });
      next.add(o.pane);
    }
  }
  return { alerts, alerted: next };
}

export const QUOTA_STOP_TITLE = "Agente parou: limite de uso";

export function quotaStopBody(label: string, stop: QuotaStop): string {
  return `${label} parou: acabou a cota de uso.${stop.resetsAt ? ` Volta: ${stop.resetsAt}.` : ""}`;
}
