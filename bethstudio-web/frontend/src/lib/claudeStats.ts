// Painel de estatísticas do Beth Studio Router (claude_router_board.go): os dados, os textos e as
// contas do desenho. Testado em tests/claudeStats.test.ts.
import { failText, restText, type RouterModel } from "./claudeRouter.ts";
import { formatTokens } from "./chatContext.ts";
import { ageText } from "./usageLimits.ts";

/** Um valor e quantos pedidos o mediram. ok = há amostra para comparar. */
export interface Stat {
  v: number;
  lo: number;
  hi: number;
  n: number;
  ok: boolean;
}

export interface StatPoint {
  r: number;
  f: number;
  fn: number;
  t: number;
  tn: number;
}

export interface StatProvider {
  id: string;
  requests: number;
  failures: number;
  cancelled: number;
  why: Record<string, number>;
  first: Stat;
  worst: Stat;
  tps: Stat;
  in: number;
  cached: number;
  out: number;
  points: StatPoint[];
}

export interface StatMove {
  from: string;
  to: string;
  why: string;
  other?: string;
  n: number;
  last: number;
}

export type Measure = "first" | "worst" | "tps" | "fails";

export interface StatModel {
  id: string;
  name: string;
  asked: number;
  instead: number;
  nobody: number;
  providers: StatProvider[];
  moves: StatMove[];
  /** o id do melhor em cada medida, ou poucos | igual | unico */
  best: Record<Measure, string>;
}

export interface StatsView {
  on: boolean;
  now: number;
  days: number;
  since?: string;
  times: string[];
  models: StatModel[];
  providers: Record<string, string>;
  all_models: { id: string; name: string }[];
  all_sides: { id: string; name: string }[];
}

export const PERIODS = [
  { days: 1, label: "Hoje" },
  { days: 7, label: "7 dias" },
  { days: 30, label: "30 dias" },
];

export function statsPath(days: number, model: string, side: string): string {
  const q = new URLSearchParams({ dias: String(days) });
  if (model) q.set("model", model);
  if (side) q.set("side", side);
  return `/api/claude-studio/router/stats?${q}`;
}

type NameOf = (id: string) => string;

// --- quem atende agora (claude_router_live.go) --------------------------------------------------

export const LIVE_PATH = "/api/claude-studio/router/live";

/** Um pedido em andamento. at em ms. */
export interface LiveFlight {
  at: number;
  provider: string;
  model: string;
  /** o modelo que responde no lugar do pedido */
  other?: string;
  side?: string;
  /** neste pedido a conversa saiu deste provedor, por este motivo */
  from?: string;
  why?: string;
}

/** Para onde vai o próximo pedido de uma conversa nova. */
export interface LiveModel {
  id: string;
  /** "" = ninguém pode receber */
  provider: string;
  other?: string;
  /** ele está em descanso por este motivo, até until (s) */
  rest?: string;
  until?: number;
  /** recebe mesmo em descanso: não há outro livre, ou a pessoa pediu para não trocar */
  only?: boolean;
  ask?: boolean;
  stop?: boolean;
  last?: { provider: string; at: number };
}

export interface LiveSwitch {
  model: string;
  from: string;
  to: string;
  why: string;
  other?: string;
  n: number;
  at: number;
}

export interface LiveView {
  on: boolean;
  running: boolean;
  now: number;
  active: number;
  /** null = o Router em uso é de uma versão que não diz quem atende cada pedido */
  flights: LiveFlight[] | null;
  models: LiveModel[];
  switches: LiveSwitch[];
}

export interface FlightGroup {
  provider: string;
  model: string;
  other?: string;
  from?: string;
  why?: string;
  n: number;
  /** o mais antigo, em s */
  since: number;
}

/** Os pedidos em andamento iguais numa linha só, os maiores grupos primeiro. */
export function flightGroups(flights: LiveFlight[]): FlightGroup[] {
  const by = new Map<string, FlightGroup>();
  for (const f of flights) {
    const k = JSON.stringify([f.provider, f.model, f.other, f.from, f.why]);
    const g = by.get(k);
    const since = Math.floor(f.at / 1000);
    if (g) {
      g.n++;
      g.since = Math.min(g.since, since);
    } else by.set(k, { provider: f.provider, model: f.model, other: f.other, from: f.from, why: f.why, n: 1, since });
  }
  return [...by.values()].sort((a, b) => b.n - a.n || a.since - b.since);
}

/** Por que a conversa mudou de provedor. */
export const switchWhy = (why: string) => (why === "voltou" ? "o preferido voltou a funcionar" : why === "escolha" ? "a ordem de prioridade mudou" : failText(why));

/** "há 40 s" · "2 pedidos, o mais antigo há 40 s" */
export function flightText(g: Pick<FlightGroup, "n" | "since">, now: number): string {
  const age = ageText(g.since, now);
  return g.n === 1 ? `1 pedido, começou ${age}` : `${num(g.n)} pedidos, o mais antigo começou ${age}`;
}

/** Quantos pedidos de um modelo estão com este provedor agora. */
export const flightsAt = (v: LiveView | null, model: string, provider: string) => (v?.flights ?? []).filter((f) => f.model === model && f.provider === provider).length;

export interface NowLine {
  label: string;
  /** os provedores, o que tem mais pedidos primeiro */
  who: string[];
  text: string;
  /** o que merece atenção: em descanso, esperando escolha */
  warn: string;
}

/** A frase do cartão de um modelo: quem atende agora. null = não dá para dizer. */
export function nowLine(id: string, v: LiveView | null, nameOf: NameOf, modelName: NameOf): NowLine | null {
  if (!v?.on || !v.running) return null;
  const groups = flightGroups((v.flights ?? []).filter((f) => f.model === id).map((f) => ({ ...f, from: undefined, why: undefined })));
  const m = v.models.find((x) => x.id === id);
  if (!m && !groups.length) return null;
  const instead = (other?: string) => (other ? ` com ${modelName(other)} no lugar` : "");
  let warn = "";
  if (m?.provider && m.rest) {
    const why = m.ask ? "O Router espera você escolher quem continua." : m.stop ? "Você pediu para não trocar neste caso." : m.only ? "Continua recebendo os pedidos porque nenhum outro provedor pode atender agora." : "";
    warn = `${nameOf(m.provider)} ${restText({ why: m.rest, until: m.until ?? 0 }, v.now)}.${why ? ` ${why}` : ""}`;
  }
  if (groups.length) {
    const who = [...new Set(groups.map((g) => g.provider))];
    const n = groups.reduce((t, g) => t + g.n, 0);
    const parts = [`${countText(n, "pedido", "pedidos")} em andamento${groups.length === 1 ? instead(groups[0].other) : ""}`];
    if (m?.provider && !who.includes(m.provider)) parts.push(`conversas novas vão para ${nameOf(m.provider)}${instead(m.other)}`);
    return { label: "Atendendo agora:", who, text: parts.join(" · "), warn };
  }
  if (!m!.provider) return { label: "Ninguém atende agora", who: [], text: "", warn: "Falta a chave ou o provedor está desligado neste modelo." };
  const last = m!.last && `última resposta ${m!.last.provider === m!.provider ? "" : `de ${nameOf(m!.last.provider)} `}${ageText(m!.last.at, v.now)}`;
  return { label: "Atende agora:", who: [m!.provider], text: [instead(m!.other).trim(), v.flights && "nenhum pedido em andamento", last].filter(Boolean).join(" · "), warn };
}

/** "OpenCheap → Compute Cheap", "DeepSeek Flash, há 5 min: limite atingido (3 vezes)" */
export function switchLine(s: LiveSwitch, nameOf: NameOf, modelName: NameOf, now: number): { route: string; text: string } {
  return {
    route: s.from === s.to ? nameOf(s.to) : `${nameOf(s.from)} → ${nameOf(s.to)}`,
    text: `${modelName(s.model)}${s.other ? `, com ${modelName(s.other)} no lugar` : ""}, ${ageText(s.at, now)}: ${switchWhy(s.why)}${s.n > 1 ? ` (${num(s.n)} vezes em 24 h)` : ""}`,
  };
}

const num = (n: number, d = 0) => n.toLocaleString("pt-BR", { maximumFractionDigits: d });
/** "1,4 s", "12 s" */
export const secText = (ms: number) => `${num(ms / 1000, ms < 10_000 ? 1 : 0)} s`;
export const countText = (n: number, one: string, many: string) => `${num(n)} ${n === 1 ? one : many}`;
export const failRate = (p: Pick<StatProvider, "requests" | "failures">) => (p.requests ? p.failures / p.requests : 0);
/** "0%", "0,4%", "12%": uma falha em muitos pedidos não vira 0%. */
export function rateText(r: number): string {
  if (r > 0 && r < 0.001) return "menos de 0,1%";
  return `${num(r * 100, r < 0.1 ? 1 : 0)}%`;
}

/** "limite atingido (12), sem conexão (3)", o mais comum primeiro. */
export function whyText(why: Record<string, number>, max = 9): string {
  return Object.entries(why)
    .sort((a, b) => b[1] - a[1] || (a[0] < b[0] ? -1 : 1))
    .slice(0, max)
    .map(([w, n]) => `${failText(w)} (${num(n)})`)
    .join(", ");
}

const GOOD: Record<Measure, string> = {
  first: "começou a responder antes",
  tps: "gerou texto mais rápido",
  fails: "falhou menos",
  worst: "teve as piores esperas mais curtas",
};
const TOPIC: Record<Measure, string> = { first: "início da resposta", tps: "velocidade", fails: "falhas", worst: "piores esperas" };
// a pior espera só entra na frase quando a típica não aponta o mesmo provedor
const ORDER: Measure[] = ["first", "tps", "fails"];

const joinE = (xs: string[]) => (xs.length < 2 ? (xs[0] ?? "") : `${xs.slice(0, -1).join(", ")} e ${xs[xs.length - 1]}`);

export interface Verdict {
  /** quem foi melhor, e em quê */
  wins: { id: string; text: string }[];
  /** o que não deu para decidir */
  rest: string;
}

/** A leitura de cinco segundos: quem foi melhor em quê, e só com amostra para dizer. */
export function verdict(m: Pick<StatModel, "best" | "providers">, nameOf: NameOf): Verdict {
  const live = m.providers.filter((p) => p.requests > 0);
  if (live.length === 0) return { wins: [], rest: "Nenhuma resposta neste período." };
  if (ORDER.every((k) => m.best[k] === "unico")) {
    return { wins: [], rest: live.length === 1 ? `Só ${nameOf(live[0].id)} atendeu este modelo neste período: não há com quem comparar.` : "Só um dos provedores atuais atendeu este modelo neste período." };
  }
  const keys: Measure[] = m.best.worst !== m.best.first ? ["first", "worst", "tps", "fails"] : ORDER;
  const by = new Map<string, string[]>();
  const same: string[] = [];
  const few: string[] = [];
  for (const k of keys) {
    const b = m.best[k];
    if (b === "igual") {
      if (k !== "worst") same.push(TOPIC[k]);
    } else if (b === "poucos") {
      if (k !== "worst") few.push(TOPIC[k]);
    } else if (b !== "unico") by.set(b, [...(by.get(b) ?? []), GOOD[k]]);
  }
  const wins = [...by].map(([id, xs]) => ({ id, text: joinE(xs) }));
  if (few.length === ORDER.length) return { wins: [], rest: "Poucos pedidos para comparar." };
  const rest = [same.length ? `Sem diferença clara em ${joinE(same)}.` : "", few.length ? `Poucos pedidos para comparar ${joinE(few)}.` : ""].filter(Boolean).join(" ");
  return { wins, rest };
}

/** Uma linha da comparação: quem está na lista de prioridade, na ordem, e quem mais respondeu. */
export interface StatRow {
  id: string;
  /** 1 = o preferido; 0 = fora da lista */
  rank: number;
  off: boolean;
  data?: StatProvider;
}

export function rowsOf(m: StatModel, model: RouterModel | undefined): StatRow[] {
  const data = new Map(m.providers.map((p) => [p.id, p]));
  const routes = model?.routes ?? [];
  let rank = 0;
  const rows: StatRow[] = routes.map((r) => ({ id: r.provider, rank: r.off ? 0 : ++rank, off: !!r.off, data: data.get(r.provider) }));
  for (const p of m.providers) if (!routes.some((r) => r.provider === p.id)) rows.push({ id: p.id, rank: 0, off: false, data: p });
  return rows.filter((r) => r.data || !r.off);
}

/** O maior valor de cada medida no modelo: a régua das barras é a mesma para todos os provedores. */
export function scales(rows: StatRow[]): { first: number; tps: number; fails: number } {
  const max = (f: (p: StatProvider) => number) => Math.max(0, ...rows.map((r) => (r.data ? f(r.data) : 0)));
  // taxa de falha: a régua não passa de 100% nem faz 0,2% parecer muito
  return { first: max((p) => Math.max(p.first.v, showWorst(p) ? p.worst.v : 0)), tps: max((p) => p.tps.v), fails: Math.max(0.1, max(failRate)) };
}

/** Com menos de 20 medidas, "a pior de cada 20" não existe. */
export const showWorst = (p: Pick<StatProvider, "worst">) => p.worst.n >= 20;

export const pct = (v: number, max: number) => (max > 0 ? Math.max(0, Math.min(100, (v / max) * 100)) : 0);

/** Uma linha por caminho: "OpenCheap → Compute Cheap", "limite atingido (12), sem conexão (3), última há 5 h". */
export function moveLines(moves: StatMove[], nameOf: NameOf, modelName: NameOf, now: number): { route: string; why: string }[] {
  const by = new Map<string, StatMove[]>();
  for (const m of moves) {
    const k = [m.from, m.to, m.other ?? "", m.why === "voltou"].join("|");
    by.set(k, [...(by.get(k) ?? []), m]);
  }
  return [...by.values()].map((ms) => {
    const { from, to, other, why } = ms[0];
    const n = ms.reduce((t, m) => t + m.n, 0);
    const what = why === "voltou" ? `o preferido voltou a funcionar (${num(n)})` : whyText(Object.fromEntries(ms.map((m) => [m.why, m.n])));
    return {
      route: from === to ? nameOf(to) : `${nameOf(from)} → ${nameOf(to)}`,
      why: `${what}${other ? `, com ${modelName(other)} no lugar` : ""}, ${n === 1 ? "" : "a última "}${ageText(Math.max(...ms.map((m) => m.last)), now)}`,
    };
  });
}

export const autoMoves = (m: Pick<StatModel, "moves">) => m.moves.filter((x) => x.why !== "voltou").reduce((n, x) => n + x.n, 0);

/** "29/12" ou "14h" */
export function timeText(t: string): string {
  const h = t.split("T")[1];
  return h ? `${Number(h)}h` : t.slice(5).split("-").reverse().join("/");
}

/** Até quando as medidas guardadas vão, se não cobrem o período pedido. */
export function sinceText(v: Pick<StatsView, "since" | "days" | "now">): string {
  if (!v.since || v.days === 1) return "";
  const d = new Date(v.now * 1000);
  d.setDate(d.getDate() - v.days + 1);
  const from = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
  return v.since > from ? `As medidas começam em ${timeText(v.since)}.` : "";
}

export function emptyText(v: Pick<StatsView, "on" | "since">, filtered: boolean): string {
  if (!v.since) return v.on ? "Nenhum pedido passou pelo Router ainda. Faça uma pergunta no claude-studio e os números aparecem aqui." : "O Beth Studio Router está desligado e ainda não mediu nada. Com ele ligado, cada pedido é medido e comparado aqui.";
  return filtered ? "Nenhum pedido com estes filtros neste período." : "Nenhum pedido neste período.";
}

// --- evolução no tempo ------------------------------------------------------------------------

/** Menos do que isto numa hora ou num dia é acaso: o ponto não é desenhado. */
export const MIN_POINT = 3;

export interface Trend {
  key: "r" | "f" | "t";
  title: string;
  fmt: (v: number) => string;
  pick: (p: StatPoint) => number | null;
}

export const TRENDS: Trend[] = [
  { key: "f", title: "Início da resposta", fmt: secText, pick: (p) => (p.fn >= MIN_POINT ? p.f : null) },
  { key: "t", title: "Tokens por segundo", fmt: (v) => num(v, v < 10 ? 1 : 0), pick: (p) => (p.tn >= MIN_POINT ? p.t : null) },
  { key: "r", title: "Pedidos", fmt: (v) => num(v), pick: (p) => p.r },
];

/** Uma régua de 0 ao primeiro número redondo que cabe tudo, com até 4 divisões. */
export function ticks(max: number): number[] {
  if (!(max > 0)) return [0, 1];
  const raw = max / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((k) => k * p).find((s) => s >= raw * 0.999) ?? 10 * p;
  const n = Math.ceil(max / step - 1e-9);
  return Array.from({ length: n + 1 }, (_, i) => i * step);
}

/** O caminho de uma linha; um vazio a interrompe. dots = os pontos sem vizinho, que não formam linha. */
export function linePath(vals: (number | null)[], x: (i: number) => number, y: (v: number) => number): { d: string; dots: number[] } {
  let d = "";
  const dots: number[] = [];
  vals.forEach((v, i) => {
    if (v === null) return;
    const before = i > 0 && vals[i - 1] !== null;
    d += `${before ? "L" : "M"}${x(i).toFixed(1)} ${y(v).toFixed(1)}`;
    if (!before && (i === vals.length - 1 || vals[i + 1] === null)) dots.push(i);
  });
  return { d, dots };
}

/** As posições com rótulo no eixo do tempo: igualmente espaçadas, até n, sempre com a última. */
export function labelsAt(count: number, n: number): number[] {
  const step = Math.max(1, Math.ceil((count - 1) / (n - 1)));
  const out: number[] = [];
  for (let i = count - 1; i >= 0; i -= step) out.unshift(i);
  return out;
}

export const tokensText = (n: number) =>
  n < 999_950_000 ? formatTokens(n) : `${num(n / 1e9, 1)} ${n < 1.95e9 ? "bilhão" : "bilhões"}`;

/** A cor é do provedor, pela posição no cadastro: um filtro não a troca. 0 = sem cor própria. */
export function colorSlot(id: string, providers: { id: string }[]): number {
  const i = providers.findIndex((p) => p.id === id);
  return i >= 0 && i < 8 ? i + 1 : 0;
}
