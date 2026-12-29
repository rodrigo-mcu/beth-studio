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
  /** quem atende a próxima conversa; "" = ninguém pode agora */
  now: string;
  /** o id do outro modelo que está respondendo no lugar deste */
  now_model?: string;
  /** as opções só deste modelo; o que falta segue as gerais */
  auto?: RouterAuto;
  /** as opções que valem para ele, já com as gerais */
  rule?: RouterAuto;
}

/** O que fazer quando um provedor não atende (claude_router_auto.go). */
export interface RouterAuto {
  credit?: "trocar" | "perguntar" | "parar";
  limit?: "trocar" | "repetir";
  nobody?: "parar" | "outro";
  /** o id do modelo usado com nobody = "outro" */
  other?: string;
  back?: "conversa" | "pedido";
}

/** Um provedor em descanso. Tempos em segundos. */
export interface RouterRest {
  provider: string;
  /** o nome do modelo nesse provedor; "" = a conta toda */
  model: string;
  /** os modelos do /model que ele deixa de atender */
  models: string[];
  why: string;
  since: number;
  until: number;
}

/** A troca que espera a escolha da pessoa. */
export interface RouterAsk {
  model: string;
  from: string;
  why: string;
  until?: number;
  options: string[];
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
  // da troca automática; um Studio anterior não os manda
  auto?: RouterAuto;
  rests?: RouterRest[];
  asks?: RouterAsk[];
  /** os últimos avisos, o mais novo primeiro */
  news?: { at: number; text: string }[];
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

// --- troca automática ---------------------------------------------------------------------

type AutoKey = "credit" | "limit" | "nobody" | "back";

/** As perguntas da tela, na ordem, com as respostas. A primeira resposta é o padrão. */
export const AUTO_OPTIONS: { key: AutoKey; label: string; choices: { value: string; label: string }[] }[] = [
  {
    key: "credit",
    label: "Quando o crédito de um provedor acabar",
    choices: [
      { value: "trocar", label: "Trocar e avisar" },
      { value: "perguntar", label: "Perguntar quem continua" },
      { value: "parar", label: "Parar e avisar" },
    ],
  },
  {
    key: "limit",
    label: "Quando ele estiver no limite, com erro ou fora do ar",
    choices: [
      { value: "trocar", label: "Trocar e avisar" },
      { value: "repetir", label: "Só tentar de novo" },
    ],
  },
  {
    key: "nobody",
    label: "Se nenhum provedor puder atender o modelo",
    choices: [
      { value: "parar", label: "Parar e avisar" },
      { value: "outro", label: "Usar outro modelo" },
    ],
  },
  {
    key: "back",
    label: "Quando o preferido voltar a funcionar",
    choices: [
      { value: "conversa", label: "Voltar na próxima conversa" },
      { value: "pedido", label: "Voltar no próximo pedido" },
    ],
  },
];

/** Muda uma opção. value "" = seguir a geral (só nas opções de um modelo). */
export function setAuto(a: RouterAuto | undefined, key: AutoKey | "other", value: string): RouterAuto {
  const out: Record<string, string | undefined> = { ...a, [key]: value || undefined };
  if (key === "nobody" && value !== "outro") out.other = undefined;
  if (key === "other") out.nobody = value ? "outro" : undefined;
  return JSON.parse(JSON.stringify(out)) as RouterAuto;
}

const RESTS: Record<string, string> = {
  sem_credito: "sem crédito ou sem cota",
  recusada: "chave recusada",
  limite: "no limite de uso",
  servidor: "com problema",
  rede: "sem resposta",
  modelo: "não tem mais este modelo",
};

/** O motivo do descanso no espaço de uma célula da tabela. */
export const restShort = (why: string) => ({ sem_credito: "Sem crédito", recusada: "Chave recusada", limite: "No limite", servidor: "Com problema", rede: "Sem resposta", modelo: "Não tem mais" })[why] ?? "Não atendeu";

/** "às 14:30" hoje; "em 16/01 às 17:15" noutro dia. */
export function untilText(until: number, now: number): string {
  const d = new Date(until * 1000);
  const two = (n: number) => String(n).padStart(2, "0");
  const hour = `às ${two(d.getHours())}:${two(d.getMinutes())}`;
  return d.toDateString() === new Date(now * 1000).toDateString() ? hour : `em ${two(d.getDate())}/${two(d.getMonth() + 1)} ${hour}`;
}

/** "sem crédito ou sem cota · nova tentativa em 16/01 às 17:15" */
export function restText(r: Pick<RouterRest, "why" | "until">, now: number): string {
  return `${RESTS[r.why] ?? "não atendeu"} · nova tentativa ${untilText(r.until, now)}`;
}

/** "Silk está sem crédito ou sem cota. Quem continua com DeepSeek Flash?" */
export function askText(a: RouterAsk, v: Pick<RouterView, "models">, nameOf: (id: string) => string): string {
  const why = a.why === "recusada" ? "recusou a chave" : "está sem crédito ou sem cota";
  return `${nameOf(a.from)} ${why}. Quem continua com ${v.models.find((m) => m.id === a.model)?.name ?? a.model}?`;
}

/** Os descansos que afetam um modelo. */
export const restsOf = (v: Pick<RouterView, "rests">, model: string) => (v.rests ?? []).filter((r) => r.models.includes(model));

/** Por que ninguém atende um modelo agora, contando os provedores em descanso. */
export function whyNobody(m: RouterModel, v: Pick<RouterView, "lists" | "rests">, nameOf: (id: string) => string, now: number): string {
  const rests = restsOf(v, m.id);
  if (rests.length === 0) return nobodyText(m, v.lists, nameOf);
  return `Ninguém atende agora: ${rests.map((r) => `${nameOf(r.provider)} ${restText(r, now)}`).join("; ")}.`;
}
