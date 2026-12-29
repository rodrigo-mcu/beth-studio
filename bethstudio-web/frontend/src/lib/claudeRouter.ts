// Beth Studio Router (claude_router_api.go): o proxy local do Claude Studio.
// Só dados e textos; testado em tests/claudeRouter.test.ts. Nenhuma chave nem token chega aqui.

export interface RouterRoute {
  provider: string;
  model: string;
  off?: boolean;
}

export interface RouterModel {
  id: string;
  name: string;
  hidden?: boolean;
  context?: number;
  output?: number;
  routes: RouterRoute[];
  /** quem atende o próximo pedido; "" = ninguém pode */
  now: string;
}

export interface RouterSide {
  id: string;
  label: string;
  on: boolean;
  main: string;
  fast: string;
  error?: string;
  code?: "firewall" | "fora" | string;
}

export interface RouterSuggestion {
  model: string;
  provider: string;
  name: string;
}

export interface RouterList {
  at?: number;
  error?: string;
  no_key?: boolean;
  models: { id: string; name?: string; context?: number }[] | null;
}

export interface RouterSum {
  requests: number;
  failures: number;
  first_ms: number;
  first_n: number;
  tps: number;
  tps_n: number;
  last_fail?: string;
  last_at?: number;
}

export interface RouterView {
  supported: boolean;
  on: boolean;
  running: boolean;
  error?: string;
  port?: number;
  active: number;
  models: RouterModel[];
  suggestions: RouterSuggestion[];
  lists: Record<string, RouterList>;
  sides: RouterSide[];
  stats: Record<string, { today: RouterSum; week: RouterSum }>;
}

/** Quem a pessoa escolhe vai para o topo; os outros mantêm a ordem. */
export function pickRoute(m: RouterModel, provider: string): RouterModel {
  const r = m.routes.find((x) => x.provider === provider);
  return r ? { ...m, routes: [{ ...r, off: undefined }, ...m.routes.filter((x) => x !== r)] } : m;
}

export function move<T>(list: T[], from: number, by: number): T[] {
  const to = from + by;
  if (to < 0 || to >= list.length) return list;
  const out = [...list];
  [out[from], out[to]] = [out[to], out[from]];
  return out;
}

/** "3 pedidos em andamento" */
export function statusText(v: Pick<RouterView, "running" | "port" | "active" | "error">): { tone: "ok" | "bad" | "wait"; text: string } {
  if (v.running) return { tone: "ok", text: `Funcionando${v.active ? ` · ${v.active} ${v.active === 1 ? "pedido" : "pedidos"} em andamento` : ""}` };
  return v.error ? { tone: "bad", text: v.error.charAt(0).toUpperCase() + v.error.slice(1) } : { tone: "wait", text: "Iniciando…" };
}

const FAILS: Record<string, string> = {
  limite: "limite atingido",
  sem_credito: "sem crédito",
  recusada: "chave recusada",
  servidor: "erro no provedor",
  modelo: "modelo não existe",
  formato: "pedido recusado",
  rede: "sem conexão",
  cortada: "resposta cortada",
};
export const failText = (why: string) => FAILS[why] ?? "erro";

const num = (n: number) => n.toLocaleString("pt-BR", { maximumFractionDigits: 1 });

/** "0,8 s (12)": a mediana e em quantos pedidos ela foi medida. */
export function firstText(s: RouterSum): string {
  return s.first_n ? `${num(s.first_ms / 1000)} s (${num(s.first_n)})` : "–";
}
export function speedText(s: RouterSum): string {
  return s.tps_n ? `${num(s.tps)} (${num(s.tps_n)})` : "–";
}

/** Perguntar "também tem?" só de quem pode atender: provedor sem chave fica para depois. */
export const askable = (v: Pick<RouterView, "suggestions" | "lists">) => v.suggestions.filter((g) => !v.lists[g.provider]?.no_key);

/** Os modelos de uma lista de escolha: os do /model, mais o que já está escolhido. */
export const choosable = (models: RouterModel[], value: string) => models.filter((m) => !m.hidden || m.id === value);

/** Por que ninguém atende este modelo. */
export function nobodyText(m: RouterModel, lists: RouterView["lists"], nameOf: (id: string) => string): string {
  const off = m.routes.filter((r) => !r.off);
  if (off.length && off.every((r) => lists[r.provider]?.no_key)) return `Ninguém atende: falta a chave de ${off.map((r) => nameOf(r.provider)).join(" e ")}. Digite em Editar, no cartão do provedor.`;
  return "Ninguém atende: falta a chave ou o provedor está desligado neste modelo.";
}

/** Os modelos que um provedor tem e que ainda não estão neste modelo do Router. */
export function providerModels(l: RouterList | undefined): string[] {
  return (l?.models ?? []).map((m) => m.id);
}

export function listText(l: RouterList | undefined, age: (at: number) => string): string {
  if (!l) return "ainda não lida";
  if (l.no_key) return "sem chave";
  const n = l.models?.length ?? 0;
  const base = `${n} ${n === 1 ? "modelo" : "modelos"}${l.at ? ` · lida ${age(l.at)}` : ""}`;
  return l.error ? `${base} · última leitura falhou: ${l.error}` : base;
}
