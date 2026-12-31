// O painel de uso de um provedor (claude_studio_spend.go): dados, textos e contas do desenho.
// Testado em tests/providerSpend.test.ts. Nenhuma chave chega aqui.
import { shortCount } from "./claudeStudio.ts";

export interface SpendRow {
  /** o dia (AAAA-MM-DD), o modelo ou a chave */
  name: string;
  requests: number;
  tokens: number;
  usd: number;
}

export interface SpendData {
  total: SpendRow;
  days: SpendRow[];
  models: SpendRow[];
  keys: SpendRow[];
}

export interface SpendView {
  id: string;
  name: string;
  days: number;
  site: string;
  keys_url: string;
  key_where: string;
  key_start: string;
  has_key: boolean;
  balance?: string;
  /** números do Router neste PC (dias daqui, sem dinheiro), e não do provedor (dias UTC) */
  measured: boolean;
  /** null = o Router ainda não mediu nada */
  data: SpendData | null;
  at: number;
  error?: string;
  code?: string;
  /** a chave recém-guardada pode mais do que ler */
  warn?: string;
}

export type SpendMetric = "usd" | "tokens" | "requests";

export const METRICS: { id: SpendMetric; label: string }[] = [
  { id: "usd", label: "Gasto" },
  { id: "tokens", label: "Tokens" },
  { id: "requests", label: "Pedidos" },
];

/**
 * A chave dentro do que foi colado: o OpenCheap copia um bloco para o agente ("set up https://…
 * My OpenCheap agent key: kl_rs_… MCP server: …"), e não só ela. Sem chave no texto, ele volta igual,
 * para o Studio dizer o que falta.
 */
export function keyIn(text: string, start: string): string {
  const at = start ? text.search(new RegExp(`(?<![A-Za-z0-9_-])${start}[A-Za-z0-9]`)) : -1;
  return at < 0 ? text.trim() : (/^[A-Za-z0-9_-]+/.exec(text.slice(at))?.[0] ?? text.trim());
}

export const spendPath = (id: string, days: number) => `/api/claude-studio/spend?${new URLSearchParams({ id, dias: String(days) })}`;
export const spendKeyPath = (days: number) => `/api/claude-studio/spend-key?dias=${days}`;

/** O provedor só tem dias inteiros em UTC: "Hoje" diz de qual dia se trata. */
export const spendPeriods = (measured: boolean) => [
  { days: 1, label: measured ? "Hoje" : "Hoje (UTC)" },
  { days: 7, label: "7 dias" },
  { days: 30, label: "30 dias" },
];

/** A que horas, no relógio daqui, começa o dia do provedor; "" quando é à meia-noite mesmo. */
export function utcNote(now = new Date()): string {
  const d = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate()));
  if (d.getHours() === 0 && d.getMinutes() === 0) return "";
  return `Os dias são em UTC, como no site deles: cada dia começa às ${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")} no seu horário.`;
}

/** "US$ 14,26"; um gasto menor que um centavo não vira zero. */
export function usdText(v: number): string {
  if (v > 0 && v < 0.01) return "menos de US$ 0,01";
  return `US$ ${v.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 2 })}`;
}

export const metricText = (m: SpendMetric, v: number): string => (m === "usd" ? usdText(v) : m === "tokens" ? shortCount(v) : v.toLocaleString("pt-BR"));

/** O número inteiro, para a dica do ponteiro. */
export const metricFull = (m: SpendMetric, v: number): string =>
  m === "usd" ? `US$ ${v.toLocaleString("pt-BR", { minimumFractionDigits: 2, maximumFractionDigits: 6 })}` : `${v.toLocaleString("pt-BR")} ${m === "tokens" ? "tokens" : v === 1 ? "pedido" : "pedidos"}`;

/** O eixo: aqui os centavos quebrados aparecem, senão duas linhas teriam o mesmo rótulo. */
export const tickText = (m: SpendMetric, v: number): string =>
  m === "usd" ? `US$ ${v.toLocaleString("pt-BR", { minimumFractionDigits: v % 1 ? 2 : 0, maximumFractionDigits: 6 })}` : metricText(m, v);

/** As linhas de uma lista, a maior primeiro; as zeradas em tudo ficam de fora. */
export const topRows = (rows: SpendRow[], m: SpendMetric): SpendRow[] =>
  rows.filter((r) => r.requests || r.tokens || r.usd).sort((a, b) => b[m] - a[m] || b.requests - a.requests || (a.name < b.name ? -1 : 1));

/** Os outros dois números do período, ao lado do escolhido. */
export function restOfTotal(t: SpendRow, m: SpendMetric, measured: boolean): string {
  return METRICS.filter((x) => x.id !== m && !(measured && x.id === "usd"))
    .map((x) => (x.id === "usd" ? usdText(t.usd) : x.id === "tokens" ? `${shortCount(t.tokens)} tokens` : `${t.requests.toLocaleString("pt-BR")} ${t.requests === 1 ? "pedido" : "pedidos"}`))
    .join(" · ");
}
